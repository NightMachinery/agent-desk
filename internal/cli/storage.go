package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/media"
)

// What the sweep (sweep.go) shows: `agent-desk sweep`, and the dashboard's
// Storage page.

// storageKept is what stays of a kind for one reason.
type storageKept struct {
	Why   string `json:"why"`
	Count int    `json:"count"`
	Size  int64  `json:"size"`
}

// storageKind is one kind of thing that takes space: all of it, what a sweep
// would take now, and why the rest stays.
type storageKind struct {
	Key     string        `json:"key"`
	Name    string        `json:"name"`
	Rule    string        `json:"rule"`
	Count   int           `json:"count"`
	Size    int64         `json:"size"`
	Due     int           `json:"due"`
	DueSize int64         `json:"due_size"`
	Kept    []storageKept `json:"kept,omitempty"`
}

func (k *storageKind) add(size int64, keep string) {
	k.Count, k.Size = k.Count+1, k.Size+size
	if keep == "" {
		k.Due, k.DueSize = k.Due+1, k.DueSize+size
		return
	}
	for i := range k.Kept {
		if k.Kept[i].Why == keep {
			k.Kept[i].Count, k.Kept[i].Size = k.Kept[i].Count+1, k.Kept[i].Size+size
			return
		}
	}
	k.Kept = append(k.Kept, storageKept{Why: keep, Count: 1, Size: size})
}

// sweptView is one session in the sweep bin.
type sweptView struct {
	Tool   string    `json:"tool"`
	ID     string    `json:"id"`
	Title  string    `json:"title,omitempty"`
	Worker bool      `json:"worker,omitempty"`
	Size   int64     `json:"size"`
	Erases time.Time `json:"erases"`
}

// storageView is GET api/storage.
type storageView struct {
	Host    string        `json:"host"`
	At      time.Time     `json:"at"`
	Free    int64         `json:"free,omitempty"`
	Kinds   []storageKind `json:"kinds"`
	Swept   []sweptView   `json:"swept"` // main sessions first, the biggest first; at most sweptShown
	SweptN  int           `json:"swept_count"`
	SweptSz int64         `json:"swept_size"`
	Days    int           `json:"days"`
	Daily   bool          `json:"daily"`
	Running bool          `json:"running"`
	Last    *sweepReport  `json:"last,omitempty"`
	Error   string        `json:"error,omitempty"` // why a sweep would take nothing
	due     []*sweepItem
}

const sweptShown = 100

func (a *App) storage(d *desk.Desk) (storageView, error) {
	v := storageView{Host: a.Host, At: a.Now(), Days: a.binDays(d), Daily: a.prefOn(d, "sweep.daily"), Last: a.lastSweep(), Swept: []sweptView{}}
	var st syscall.Statfs_t
	if syscall.Statfs(a.Home, &st) == nil {
		v.Free = int64(st.Bavail) * int64(st.Bsize)
	}
	kinds := []*storageKind{
		{Key: "codex-workers", Name: "Codex workers", Rule: "subagents and one-off runs, 14 days after their last use"},
		{Key: "codex-sessions", Name: "Codex sessions", Rule: "finished ones, 30 days after their last use"},
		{Key: "claude-workers", Name: "Claude Code workers", Rule: "subagents, 14 days after their last use"},
		{Key: "claude-sessions", Name: "Claude Code sessions", Rule: "finished ones, 30 days after their last use"},
		{Key: "agy", Name: "Antigravity conversations", Rule: "30 days after their last use"},
		{Key: "builds", Name: "App builds on the desk", Rule: "once two newer versions exist, the first of them 3 days old"},
		{Key: "files", Name: "Other files on the desk", Rule: fmt.Sprintf("%d days after you read or answered their item", a.keepDays())},
	}
	by := map[string]*storageKind{}
	for _, k := range kinds {
		by[k.Key] = k
	}
	items, _, err := a.sweepScan()
	if err != nil {
		v.Error = err.Error()
	}
	for _, x := range items {
		k := "agy"
		if x.Tool != "agy" {
			k = x.Tool + "-sessions"
			if x.Worker {
				k = x.Tool + "-workers"
			}
		}
		by[k].add(x.Size, x.Keep)
		if x.Keep == "" {
			v.due = append(v.due, x)
		}
	}
	sort.SliceStable(v.due, func(i, j int) bool { return v.due[i].Size > v.due[j].Size })
	b := *a
	b.sweeping = true
	keep, drop := b.mediaPlan(d, a.keepDays())
	files, err := media.List(a.Home)
	if err != nil {
		return v, err
	}
	for _, f := range files {
		fi, err := os.Stat(filepath.Join(media.Dir(a.Home), f))
		if err != nil {
			continue
		}
		why := "of an item that is recent, unread or pinned"
		if _, ok := drop[f]; ok || (!keep[f] && d.Now.Sub(fi.ModTime()) >= orphanAge) {
			why = ""
		}
		k := "files"
		if filepath.Ext(f) == ".apk" {
			k = "builds"
		}
		by[k].add(fi.Size(), why)
	}
	for _, k := range kinds {
		sort.SliceStable(k.Kept, func(i, j int) bool { return k.Kept[i].Size > k.Kept[j].Size })
		v.Kinds = append(v.Kinds, *k)
	}
	batches, err := a.sweptBatches()
	if err != nil {
		return v, err
	}
	for _, b := range batches {
		for _, it := range b.Items {
			if it.Restored {
				continue
			}
			v.SweptN, v.SweptSz = v.SweptN+1, v.SweptSz+it.Size
			v.Swept = append(v.Swept, sweptView{Tool: it.Tool, ID: it.ID, Title: it.Title, Worker: it.Worker, Size: it.Size,
				Erases: b.At.Add(time.Duration(v.Days) * 24 * time.Hour)})
		}
	}
	sort.SliceStable(v.Swept, func(i, j int) bool {
		x, y := v.Swept[i], v.Swept[j]
		if x.Worker != y.Worker {
			return !x.Worker
		}
		return x.Size > y.Size
	})
	return v, nil
}

func (a *App) cmdSweep(args []string) error {
	sub := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	user := func() error {
		if isAgent(ident.Resolve(a.Env)) {
			return errors.New("only the user sweeps or restores; an agent may look, with sweep --dry-run or sweep list")
		}
		return nil
	}
	switch sub {
	case "restore":
		o, err := parse(args, nil, nil, 1, 1)
		if err != nil {
			return err
		}
		if err := user(); err != nil {
			return err
		}
		n, err := a.sweepRestore(o.pos[0])
		if n > 0 {
			fmt.Fprintf(a.Stdout, "put back %d session(s)\n", n)
		}
		return err
	case "", "list":
	default:
		return usagef("sweep [--dry-run] | sweep list | sweep restore SESSION, not %q", sub)
	}
	o, err := parse(args, []string{"dry-run", "verbose"}, []string{"format"}, 0, 0)
	if err != nil {
		return err
	}
	if sub == "" && !o.bools["dry-run"] {
		if err := user(); err != nil {
			return err
		}
		rep, err := a.sweep(context.Background())
		if o.vals["format"] == "json" {
			_ = json.NewEncoder(a.Stdout).Encode(rep)
			return err
		}
		fmt.Fprintln(a.Stdout, rep.text())
		for _, e := range rep.Errors {
			fmt.Fprintf(a.Stderr, "agent-desk: sweep: %s\n", e)
		}
		return err
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	v, err := a.storage(d)
	if err != nil {
		return err
	}
	if o.vals["format"] == "json" {
		out := struct {
			storageView
			Due []*sweepItem `json:"due,omitempty"`
		}{storageView: v}
		if o.bools["verbose"] {
			out.Due = v.due
		}
		return json.NewEncoder(a.Stdout).Encode(out)
	}
	if sub == "list" {
		fmt.Fprintf(a.Stdout, "The sweep bin holds %d session(s), %s.\n", v.SweptN, media.Size(v.SweptSz))
		for _, x := range v.Swept {
			fmt.Fprintf(a.Stdout, "%s %s  %s  erased %s  %s\n", x.Tool, x.ID, media.Size(x.Size), x.Erases.Format("2006-01-02 15:04"), x.Title)
		}
		return nil
	}
	if v.Error != "" {
		fmt.Fprintf(a.Stdout, "A sweep would take no session: %s\n", v.Error)
	}
	var n int64
	for _, k := range v.Kinds {
		fmt.Fprintf(a.Stdout, "%s: %d, %s; would go: %d, %s\n", k.Name, k.Count, media.Size(k.Size), k.Due, media.Size(k.DueSize))
		n += k.DueSize
		if o.bools["verbose"] {
			for _, r := range k.Kept {
				fmt.Fprintf(a.Stdout, "    stays, %s: %d, %s\n", r.Why, r.Count, media.Size(r.Size))
			}
		}
	}
	fmt.Fprintf(a.Stdout, "In all %s would go; the sweep bin holds %s.\n", media.Size(n), media.Size(v.SweptSz))
	return nil
}

// text is the report in a sentence or two.
func (r sweepReport) text() string {
	out := fmt.Sprintf("Moved %d old session(s) to the bin (%s)", r.Sessions, media.Size(r.Bytes))
	if r.Files > 0 {
		out += fmt.Sprintf(", deleted %d file(s) of the desk (%s)", r.Files, media.Size(r.FileSize))
	}
	if r.Erased > 0 {
		out += fmt.Sprintf(", erased %d from the bin (%s)", r.Erased, media.Size(r.Freed))
	}
	out += "."
	if r.Restored > 0 {
		out += fmt.Sprintf(" Put back %d that are pinned or in use again.", r.Restored)
	}
	if r.Left > 0 {
		out += fmt.Sprintf(" %d more wait for the next cleanup.", r.Left)
	}
	if r.Failed > 0 {
		out += fmt.Sprintf(" %d problem(s).", r.Failed)
	}
	return out
}

// ---- The server ----

// sweepRun is the sweep this server runs, if any, and the last view of the
// storage: the scan reads every session, so pages share one for a minute.
type sweepRun struct {
	mu      sync.Mutex
	running bool
	view    storageView
	at      time.Time
	viewing sync.Mutex
}

// startSweep sweeps unless a sweep runs.
func (s *server) startSweep(ctx context.Context) bool {
	r := &s.sweeps
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return false
	}
	r.running = true
	go func() {
		app, _, _ := s.userApp()
		rep, err := app.sweep(ctx)
		if err != nil {
			fmt.Fprintf(s.logger, "agent-desk: sweep: %v\n", err)
		} else {
			fmt.Fprintf(s.logger, "agent-desk: sweep: %s\n", rep.text())
		}
		r.mu.Lock()
		r.running, r.at = false, time.Time{}
		r.mu.Unlock()
	}()
	return true
}

const (
	sweepCheck = 10 * time.Minute
	sweepRetry = time.Hour // after a sweep that failed whole
)

// sweepLoop sweeps once a day while sweep.daily is on.
func (s *server) sweepLoop(ctx context.Context) {
	t := time.NewTicker(sweepCheck)
	defer t.Stop()
	var tried time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		app, _, _ := s.userApp()
		d, _, err := s.storedDesk()
		if err != nil || !app.prefOn(d, "sweep.daily") {
			continue
		}
		if last := app.lastSweep(); last != nil && app.Now().Sub(last.At) < sweepEvery && last.Failed == 0 {
			continue
		} else if last != nil && last.Failed > 0 && last.Sessions > 0 && app.Now().Sub(last.At) < sweepEvery {
			continue // it did its work but for a few
		}
		if app.Now().Sub(tried) < sweepRetry {
			continue
		}
		tried = app.Now()
		s.startSweep(ctx)
	}
}

func (s *server) apiStorage(w http.ResponseWriter, req *http.Request) {
	app, _, _ := s.userApp()
	d, err := app.load()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	r := &s.sweeps
	r.viewing.Lock()
	defer r.viewing.Unlock()
	r.mu.Lock()
	v, at, running := r.view, r.at, r.running
	r.mu.Unlock()
	if at.IsZero() || (!running && time.Since(at) > time.Minute) {
		if v, err = app.storage(d); err != nil {
			jsonError(w, http.StatusInternalServerError, err.Error())
			return
		}
		r.mu.Lock()
		r.view, r.at = v, time.Now()
		r.mu.Unlock()
	}
	v.Running, v.Daily, v.Last = running, app.prefOn(d, "sweep.daily"), app.lastSweep()
	if len(v.Swept) > sweptShown {
		v.Swept = v.Swept[:sweptShown]
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// apiStorageAct sweeps now (body.Action sweep), or puts back the session
// body.ID (restore).
func (s *server) apiStorageAct(app *App, body request) (any, error) {
	switch body.Action {
	case "sweep":
		if !s.startSweep(context.Background()) {
			return nil, errors.New("a cleanup is running already")
		}
		return map[string]any{"message": "Cleaning up"}, nil
	case "restore":
		n, err := app.sweepRestore(body.ID)
		if err != nil {
			return nil, err
		}
		s.sweeps.mu.Lock()
		s.sweeps.at = time.Time{}
		s.sweeps.mu.Unlock()
		return map[string]any{"message": fmt.Sprintf("Put back %d session(s)", n)}, nil
	}
	return nil, usagef("action is sweep or restore, not %q", body.Action)
}
