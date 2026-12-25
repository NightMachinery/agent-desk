package cli

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/ids"
)

// The sweep: old sessions leave the disk. Once a day (the setting
// sweep.daily), or on `agent-desk sweep`, it moves into the sweep bin,
// <store>/swept/<id>/, the transcripts of
//
//   - workers (a session's subagents, one-off `codex exec` runs) untouched
//     for sweepWorkers;
//   - finished main sessions of Codex and Claude Code untouched for
//     sweepSessions;
//   - Antigravity conversations untouched for sweepAgy,
//
// and erases what has been in that bin for bin.days. The desk's own record
// and Paseo's stay: this is no forget (forget.go). Replaced app packages go
// too, by the media gc (replacedBuilds).
//
// What it never takes (sweepGuard): a session of a Paseo agent that is
// pinned, or whose workspace is pinned or lies under a pinned one; one of an
// agent not archived; one pinned in Codex or Antigravity; one that runs or
// whose files a program has open; and whatever such a session started, at
// any depth. When anything that says so cannot be read, the sweep takes and
// erases nothing: not knowing is no permission.
//
// Sessions go as whole trees, since deleting a Codex session deletes every
// session it spawned: one is taken only when all under it may go, and after
// them.

const (
	sweepWorkers  = 14 * 24 * time.Hour
	sweepSessions = 30 * 24 * time.Hour
	sweepAgy      = 30 * 24 * time.Hour
	sweepEvery    = 24 * time.Hour
	// sweepBudget bounds one sweep; the next goes on where it stopped.
	sweepBudget = 20 * time.Minute
	// guardFor is how long a sweep trusts what it read about pins and
	// running programs before it reads them again.
	guardFor = 30 * time.Second
	// agyBatch is how many conversations one call of agy deletes.
	agyBatch = 40
)

var uuidRE = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// sweepItem is one session the sweep looks at.
type sweepItem struct {
	Tool   string    `json:"tool"` // codex, claude, agy
	ID     string    `json:"id"`
	Worker bool      `json:"worker,omitempty"`
	Parent string    `json:"parent,omitempty"` // the nearest session above it that has a transcript
	Root   string    `json:"root,omitempty"`   // codex: the session at the top, as the transcript names it
	Title  string    `json:"title,omitempty"`
	At     time.Time `json:"at"` // last touched
	Size   int64     `json:"size"`
	Files  []string  `json:"files"`
	Home   string    `json:"home,omitempty"` // codex: its home
	Keep   string    `json:"keep,omitempty"` // why it stays; "" when it may go
	// hold: whatever it started stays too.
	hold bool
	app  agyApp
}

func (x *sweepItem) key() string { return x.Tool + ":" + x.ID }

// climb is the nearest session from id up that is there, going by above; or
// the last one known.
func climb(id string, there func(string) bool, above func(string) string) string {
	for i := 0; i < 64 && id != "" && !there(id); i++ {
		up := above(id)
		if up == "" {
			break
		}
		id = up
	}
	return id
}

func (x *sweepItem) parentKey() string {
	if x.Parent == "" {
		return ""
	}
	return x.Tool + ":" + x.Parent
}

// ---- What is protected ----

// sweepGuard is the ids no sweep may take, and why: held ones keep what they
// started too, recent ones only themselves.
type sweepGuard struct{ held, recent map[string]string }

const pinnedInPaseo = "pinned in Paseo"

// openFiles lists the files this user's programs have open; tests replace
// it.
var openFiles = func() (string, error) {
	out, err := exec.Command("lsof", "-n", "-P", "-w", "-u", strconv.Itoa(os.Getuid()), "-Fn").Output()
	// lsof exits 1 when it could not tell all about some file; what it says
	// counts, and it never says nothing: it has files open itself.
	if len(out) == 0 {
		return "", fmt.Errorf("lsof says nothing about open files: %v", err)
	}
	return string(out), nil
}

// newSweepGuard reads Paseo's agents, workspaces and pins. Every id a
// protected agent's record mentions is protected: its session, the ones
// before it, and more than needed rather than less.
func (a *App) newSweepGuard() (sweepGuard, error) {
	g := sweepGuard{held: map[string]string{}, recent: map[string]string{}}
	open, err := openFiles()
	if err != nil {
		return g, err
	}
	for _, id := range uuidRE.FindAllString(open, -1) {
		g.held[id] = "open in a running program"
	}
	if err := a.guardClaude(g); err != nil {
		return g, err
	}
	home := a.paseoHome()
	var files []string
	for _, pat := range []string{filepath.Join(home, "agents", "*.json"), filepath.Join(home, "agents", "*", "*.json")} {
		fs, _ := filepath.Glob(pat)
		files = append(files, fs...)
	}
	wsFile := filepath.Join(home, "projects", "workspaces.json")
	b, err := os.ReadFile(wsFile)
	if errors.Is(err, fs.ErrNotExist) && len(files) == 0 {
		return g, nil // no Paseo here
	}
	if err != nil {
		return g, fmt.Errorf("Paseo's pins cannot be read: %w", err)
	}
	var spaces []map[string]json.RawMessage
	if err := json.Unmarshal(b, &spaces); err != nil {
		return g, fmt.Errorf("Paseo's pins cannot be read: %s: %v", wsFile, err)
	}
	str := func(raw json.RawMessage) string {
		var s string
		_ = json.Unmarshal(raw, &s)
		return s
	}
	parentOf, pinned := map[string]string{}, map[string]bool{}
	pinnedAgents := map[string]bool{}
	for _, w := range spaces {
		at, known := w["pinnedAt"]
		id := str(w["workspaceId"])
		if !known || id == "" {
			return g, fmt.Errorf("Paseo's pins cannot be read: a workspace in %s has no pinnedAt or id", wsFile)
		}
		parentOf[id] = str(w["parentWorkspaceId"])
		if s := strings.TrimSpace(string(at)); s != "null" && s != `""` && s != "false" {
			pinned[id] = true
		}
		var layout struct {
			PinnedAgentIDs []string `json:"pinnedAgentIds"`
		}
		if raw, ok := w["tabLayout"]; ok {
			if err := json.Unmarshal(raw, &layout); err != nil {
				return g, fmt.Errorf("Paseo's pins cannot be read: a tabLayout in %s: %v", wsFile, err)
			}
			for _, x := range layout.PinnedAgentIDs {
				pinnedAgents[x] = true
			}
		}
	}
	underPin := func(ws string) bool {
		for i := 0; ws != "" && i < 64; i++ {
			if pinned[ws] {
				return true
			}
			ws = parentOf[ws]
		}
		return false
	}
	type rec struct {
		paseoFile
		Workspace string  `json:"workspaceId"`
		Archived  *string `json:"archivedAt"`
		Pinned    any     `json:"pinnedAt"`
		text      string
	}
	recs := map[string]*rec{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted meanwhile
		}
		var r rec
		if err == nil {
			err = json.Unmarshal(b, &r)
		}
		if err == nil {
			err = json.Unmarshal(b, &r.PaseoAgent)
		}
		if err == nil && r.ID == "" {
			err = errors.New("no id")
		}
		if err != nil {
			return g, fmt.Errorf("a Paseo agent's record cannot be read: %s: %v", f, err)
		}
		r.text = string(b)
		recs[r.ID] = &r
	}
	isPinned := func(r *rec) bool {
		return pinnedAgents[r.ID] || r.Pinned != nil || underPin(r.Workspace)
	}
	hold := func(m map[string]string, r *rec, why string) {
		for _, id := range uuidRE.FindAllString(r.text, -1) {
			if m[id] != pinnedInPaseo {
				m[id] = why
			}
		}
	}
	for _, r := range recs {
		up := r
		for i := 0; up != nil && !isPinned(up) && i < 64; i++ {
			up = recs[up.Parent()]
		}
		if up != nil {
			hold(g.held, r, pinnedInPaseo)
			continue
		}
		if r.Archived == nil || *r.Archived == "" {
			hold(g.held, r, "not archived in Paseo")
			continue
		}
		if at, err := time.Parse(time.RFC3339, *r.Archived); err != nil || a.Now().Sub(at) < sweepSessions {
			hold(g.recent, r, "archived in the last 30 days")
		}
	}
	return g, nil
}

// guardClaude holds the sessions Claude Code runs now.
func (a *App) guardClaude(g sweepGuard) error {
	live, _ := filepath.Glob(filepath.Join(a.Env.Home, ".claude*", "sessions", "*.json"))
	for _, f := range live {
		b, err := os.ReadFile(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue // it ended
		}
		var m struct {
			SessionID string `json:"sessionId"`
		}
		if err == nil {
			err = json.Unmarshal(b, &m)
		}
		if err != nil {
			return fmt.Errorf("Claude Code's running sessions cannot be read: %s: %v", f, err)
		}
		if m.SessionID != "" && claudeRunning(a.Env.Home, m.SessionID) {
			g.held[m.SessionID] = "running"
		}
	}
	return nil
}

// ---- What there is ----

// realDirs is the folders pat matches, each once however many links lead to
// it.
func realDirs(pats ...string) []string {
	var out []string
	for _, pat := range pats {
		ds, _ := filepath.Glob(pat)
		for _, d := range ds {
			real, err := filepath.EvalSymlinks(d)
			if err != nil {
				continue
			}
			if fi, err := os.Stat(real); err == nil && fi.IsDir() && !contains(out, real) {
				out = append(out, real)
			}
		}
	}
	return out
}

func (a *App) sweepCodex() ([]*sweepItem, error) {
	var out []*sweepItem
	for _, home := range realDirs(filepath.Join(a.Env.Home, ".codex*")) {
		var files []string
		for _, sub := range []string{"sessions", "archived_sessions"} {
			root, err := filepath.EvalSymlinks(filepath.Join(home, sub))
			if err != nil {
				continue
			}
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() && strings.HasPrefix(d.Name(), "rollout-") && strings.HasSuffix(p, ".jsonl") {
					files = append(files, p)
				}
				return nil
			})
		}
		if len(files) == 0 {
			continue
		}
		index, err := readCodexIndex(home)
		if err != nil {
			return nil, err
		}
		var here []*sweepItem
		there := map[string]bool{}
		for _, f := range files {
			ids := uuidRE.FindAllString(filepath.Base(f), -1)
			fi, err := os.Stat(f)
			if err != nil || len(ids) == 0 {
				continue
			}
			x := &sweepItem{Tool: "codex", ID: ids[len(ids)-1], At: fi.ModTime(), Size: fi.Size(), Files: []string{f}, Home: home}
			worker, parent, root, ok := codexSource(f)
			x.Worker, x.Parent, x.Root = worker, parent, root
			row := index[x.ID]
			if x.Parent == "" && row.parent != "" {
				x.Parent, ok = row.parent, true
			}
			x.Title = row.title
			switch {
			case !ok:
				x.Keep = "what started it is unknown"
			case row.pinned:
				x.Keep, x.hold = "pinned in Codex", true
			}
			out = append(out, x)
			here = append(here, x)
			there[x.ID] = true
		}
		for _, x := range here {
			x.Parent = climb(x.Parent, func(id string) bool { return there[id] }, func(id string) string { return index[id].parent })
		}
	}
	return out, nil
}

// codexSource reads a rollout's first line: whether the session is a worker
// (a subagent, or an exec run), the session that started it (for a fork, the
// one it was forked from), and the session at the top of them. ok is false
// when that cannot be told.
func codexSource(file string) (worker bool, parent, root string, ok bool) {
	f, err := os.Open(file)
	if err != nil {
		return false, "", "", false
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(f, 64<<10).ReadBytes('\n')
	if err != nil && err != io.EOF {
		return false, "", "", false
	}
	var m struct {
		Type    string `json:"type"`
		Payload struct {
			ID      string          `json:"id"`
			Source  json.RawMessage `json:"source"`
			Parent  string          `json:"parent_thread_id"`
			Fork    string          `json:"forked_from_id"`
			Session string          `json:"session_id"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &m) != nil || m.Type != "session_meta" {
		return false, "", "", false
	}
	p := m.Payload
	if p.Session != p.ID {
		root = p.Session
	}
	var name string
	if json.Unmarshal(p.Source, &name) == nil {
		return name == "exec", firstNonEmpty(p.Parent, p.Fork, root), root, true
	}
	var sub struct {
		Subagent json.RawMessage `json:"subagent"`
	}
	if json.Unmarshal(p.Source, &sub) != nil || sub.Subagent == nil {
		return false, firstNonEmpty(p.Parent, p.Fork, root), root, true
	}
	var spawn struct {
		Spawn struct {
			Parent string `json:"parent_thread_id"`
		} `json:"thread_spawn"`
	}
	_ = json.Unmarshal(sub.Subagent, &spawn)
	// Every subagent has a session above it, and that decides whether it may
	// go: one that names none stays.
	parent = firstNonEmpty(spawn.Spawn.Parent, p.Parent, p.Fork, root)
	return true, parent, root, parent != ""
}

type codexRow struct {
	title, parent string
	pinned        bool
}

// readCodexIndex reads Codex's newest state database: titles, pins, and who
// spawned whom, which is what its delete follows.
func readCodexIndex(home string) (map[string]codexRow, error) {
	out := map[string]codexRow{}
	dbs, _ := filepath.Glob(filepath.Join(home, "state_*.sqlite"))
	if len(dbs) == 0 {
		return out, nil
	}
	num := func(p string) int {
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "state_"), ".sqlite"))
		return n
	}
	sort.Slice(dbs, func(i, j int) bool { return num(dbs[i]) > num(dbs[j]) })
	fail := func(err error) (map[string]codexRow, error) {
		return nil, fmt.Errorf("Codex's session index cannot be read: %s: %v", dbs[0], err)
	}
	db, err := openIndex(dbs[0])
	if err != nil {
		return fail(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT id, coalesce(name, ''), title, coalesce(is_pinned, 0) FROM threads")
	if err != nil {
		return fail(err)
	}
	for rows.Next() {
		var id, name, title string
		var pin int
		if err := rows.Scan(&id, &name, &title, &pin); err != nil {
			rows.Close()
			return fail(err)
		}
		out[id] = codexRow{title: clipLine(firstNonEmpty(name, title), 100), pinned: pin != 0}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fail(err)
	}
	if rows, err = db.Query("SELECT parent_thread_id, child_thread_id FROM thread_spawn_edges"); err != nil {
		return fail(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p, c string
		if err := rows.Scan(&p, &c); err != nil {
			return fail(err)
		}
		r := out[c]
		r.parent = p
		out[c] = r
	}
	if err := rows.Err(); err != nil {
		return fail(err)
	}
	return out, nil
}

// treeSize is what is under paths, and when any of it last changed.
func treeSize(paths ...string) (int64, time.Time) {
	var n int64
	var at time.Time
	for _, p := range paths {
		_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
				if fi.ModTime().After(at) {
					at = fi.ModTime()
				}
			}
			return nil
		})
	}
	return n, at
}

func (a *App) sweepClaude() []*sweepItem {
	var out []*sweepItem
	home := a.Env.Home
	for _, root := range realDirs(filepath.Join(home, ".claude*", "projects")) {
		mains, _ := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
		dirs, _ := filepath.Glob(filepath.Join(root, "*", "*"))
		seen := map[string]bool{}
		for _, p := range append(mains, dirs...) {
			base := strings.TrimSuffix(filepath.Base(p), ".jsonl")
			key := filepath.Join(filepath.Dir(p), base)
			if !uuidRE.MatchString(base) || len(base) != 36 || seen[key] {
				continue
			}
			seen[key] = true
			x := &sweepItem{Tool: "claude", ID: base, Home: root}
			for _, f := range []string{key + ".jsonl", key} {
				if _, err := os.Lstat(f); err == nil {
					x.Files = append(x.Files, f)
				}
			}
			side := []string{}
			for _, h := range realDirs(filepath.Join(home, ".claude*")) {
				for _, f := range []string{filepath.Join(h, "file-history", base), filepath.Join(h, "session-env", base), filepath.Join(h, "debug", base+".txt")} {
					if _, err := os.Lstat(f); err == nil && !contains(side, f) {
						side = append(side, f)
					}
				}
			}
			x.Files = append(x.Files, side...)
			x.Size, x.At = treeSize(x.Files...)
			out = append(out, x)
			subs, _ := filepath.Glob(filepath.Join(key, "subagents", "agent-*.jsonl"))
			for _, f := range subs {
				w := &sweepItem{Tool: "claude", Worker: true, Parent: base, ID: base + "/" + strings.TrimSuffix(filepath.Base(f), ".jsonl"), Home: root, Files: []string{f}}
				if m := strings.TrimSuffix(f, ".jsonl") + ".meta.json"; isFile(m) {
					w.Files = append(w.Files, m)
				}
				w.Size, w.At = treeSize(w.Files...)
				x.Size -= w.Size // counted once
				out = append(out, w)
			}
		}
	}
	return out
}

// sweepAgy lists Antigravity's conversations. Several accounts' app folders
// may link to one folder of conversations, each with its own index: one
// pinned in any of them is pinned, and deleted through the first that lists
// it.
func (a *App) sweepAgy() ([]*sweepItem, error) {
	var out []*sweepItem
	seen := map[string]*sweepItem{}
	for _, app := range agyApps(a.Env.Home) {
		file := filepath.Join(app.Dir, "conversation_summaries.db")
		convs, err := filepath.EvalSymlinks(filepath.Join(app.Dir, "conversations"))
		if !isFile(file) || err != nil {
			continue
		}
		rows, err := readAgyIndex(file)
		if err != nil {
			return nil, fmt.Errorf("Antigravity's conversation index cannot be read: %s: %v", file, err)
		}
		for _, r := range rows {
			if !uuidRE.MatchString(r.id) || len(r.id) != 36 {
				continue
			}
			x := seen[convs+r.id]
			if x == nil {
				x = &sweepItem{Tool: "agy", ID: r.id, Parent: r.parent, Title: clipLine(r.title, 100), app: app}
				seen[convs+r.id] = x
				conv := filepath.Join(convs, r.id+".db")
				for _, f := range []string{conv, conv + "-wal", conv + "-shm", filepath.Join(app.Dir, "brain", r.id), filepath.Join(app.Dir, "annotations", r.id+".pbtxt")} {
					if _, err := os.Lstat(f); err == nil {
						x.Files = append(x.Files, f)
					}
				}
				if len(x.Files) == 0 {
					continue // only the index knows it
				}
				x.Size, x.At = treeSize(x.Files...)
				out = append(out, x)
			}
			if x.Parent == "" {
				x.Parent = r.parent
			}
			if r.pinned {
				x.Keep, x.hold = "pinned in Antigravity", true
			}
		}
		for _, x := range out {
			x.Parent = climb(x.Parent, func(id string) bool { y := seen[convs+id]; return y == nil || len(y.Files) > 0 || y.hold },
				func(id string) string { return seen[convs+id].Parent })
		}
	}
	return out, nil
}

type agyRow struct {
	id, title, parent string
	pinned            bool
}

// openIndex opens a tool's SQLite index to read it. One in WAL mode that no
// program has open cannot be read the usual way without writing next to it;
// with no -wal file it is whole, and read as a file that does not change.
func openIndex(file string) (*sql.DB, error) {
	opt := "mode=ro&_pragma=busy_timeout(5000)"
	if _, err := os.Stat(file + "-wal"); errors.Is(err, fs.ErrNotExist) {
		opt = "immutable=1"
	}
	return sql.Open("sqlite", "file:"+file+"?"+opt)
}

func readAgyIndex(file string) ([]agyRow, error) {
	db, err := openIndex(file)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	// An older agy has fewer columns: with no pinned column it has no pins.
	has := map[string]bool{}
	cols, err := db.Query("SELECT name FROM pragma_table_info('conversation_summaries')")
	if err != nil {
		return nil, err
	}
	for cols.Next() {
		var c string
		if err := cols.Scan(&c); err != nil {
			cols.Close()
			return nil, err
		}
		has[c] = true
	}
	cols.Close()
	if err := cols.Err(); err != nil {
		return nil, err
	}
	col := func(name, none string) string {
		if has[name] {
			return "coalesce(" + name + ", " + none + ")"
		}
		return none
	}
	rows, err := db.Query("SELECT conversation_id, " + col("title", "''") + ", " + col("parent_conversation_id", "''") + ", " +
		col("spawner_conversation_id", "''") + ", " + col("pinned", "0") + " FROM conversation_summaries")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agyRow
	for rows.Next() {
		var r agyRow
		var spawner string
		if err := rows.Scan(&r.id, &r.title, &r.parent, &spawner, &r.pinned); err != nil {
			return nil, err
		}
		r.parent = firstNonEmpty(r.parent, spawner)
		out = append(out, r)
	}
	return out, rows.Err()
}

// sweepScan lists every session and settles which may go.
func (a *App) sweepScan() ([]*sweepItem, sweepGuard, error) {
	g, err := a.newSweepGuard()
	if err != nil {
		return nil, g, err
	}
	items, err := a.sweepCodex()
	if err != nil {
		return nil, g, err
	}
	agy, err := a.sweepAgy()
	if err != nil {
		return nil, g, err
	}
	items = append(append(items, a.sweepClaude()...), agy...)
	sweepJudge(items, g, a.Now())
	return items, g, nil
}

// heldAbove says why x is held by a session above it, or "".
func heldAbove(x *sweepItem, by map[string][]*sweepItem, g sweepGuard) string {
	queue, seen := []*sweepItem{x}, map[string]bool{x.key(): true}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		// A session above may be held and have no transcript here.
		for _, id := range []string{c.Parent, c.Root} {
			if why := g.held[id]; why != "" {
				return why
			}
		}
		for _, p := range slices.Concat(by[c.parentKey()], by[c.Tool+":"+c.Root]) {
			if p.hold {
				return p.Keep
			}
			if !seen[p.key()] {
				seen[p.key()] = true
				queue = append(queue, p)
			}
		}
	}
	return ""
}

func sweepIndex(items []*sweepItem) map[string][]*sweepItem {
	by := map[string][]*sweepItem{}
	for _, x := range items {
		by[x.key()] = append(by[x.key()], x)
	}
	return by
}

// sweepJudge sets Keep on every item that must stay.
func sweepJudge(items []*sweepItem, g sweepGuard, now time.Time) {
	by := sweepIndex(items)
	delete(g.held, "")
	for _, x := range items {
		if why := g.held[x.ID]; why != "" {
			x.Keep, x.hold = why, true
		}
	}
	for _, x := range items {
		if x.Keep != "" {
			continue
		}
		if why := heldAbove(x, by, g); why != "" {
			x.Keep = "started by a session that is " + why
			continue
		}
		if why := g.recent[x.ID]; why != "" && !x.Worker {
			x.Keep = why
			continue
		}
		need := sweepSessions
		switch {
		case x.Tool == "agy":
			need = sweepAgy
		case x.Worker:
			need = sweepWorkers
		}
		if now.Sub(x.At) < need {
			x.Keep = fmt.Sprintf("touched in the last %d days", int(need/(24*time.Hour)))
		}
	}
	// A session goes only with all it started, and with its every copy.
	for changed := true; changed; {
		changed = false
		for _, x := range items {
			if x.Keep == "" {
				continue
			}
			for _, p := range by[x.parentKey()] {
				if p.Keep == "" {
					p.Keep, changed = "a session it started stays", true
				}
			}
			for _, c := range by[x.key()] {
				if c.Keep == "" {
					c.Keep, changed = "another copy of it stays", true
				}
			}
		}
	}
}

// ---- The sweep bin ----

type sweptFile struct {
	From string `json:"from"`
	To   string `json:"to"` // in the batch's folder
}

// sweptItem is one session in the sweep bin.
type sweptItem struct {
	Tool     string      `json:"tool"`
	ID       string      `json:"id"`
	Parent   string      `json:"parent,omitempty"`
	Root     string      `json:"root,omitempty"`
	Worker   bool        `json:"worker,omitempty"`
	Title    string      `json:"title,omitempty"`
	Size     int64       `json:"size"`
	Files    []sweptFile `json:"files"`
	Restored bool        `json:"restored,omitempty"`
}

// sweptBatch is what one sweep took. Its folder's items.jsonl has a line per
// session, written before the session is deleted; a later line for the same
// session replaces it.
type sweptBatch struct {
	ID    string
	At    time.Time
	Items []sweptItem
}

func (a *App) sweptDir() string { return filepath.Join(a.Home, "swept") }

// sweptBatches lists the bin, newest first.
func (a *App) sweptBatches() ([]sweptBatch, error) {
	dirs, err := os.ReadDir(a.sweptDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []sweptBatch
	for _, d := range dirs {
		at, err := ids.Time(d.Name())
		if err != nil || !d.IsDir() {
			continue
		}
		b := sweptBatch{ID: d.Name(), At: at}
		f, err := os.Open(filepath.Join(a.sweptDir(), b.ID, "items.jsonl"))
		if err != nil {
			return nil, err
		}
		n := map[string]int{}
		dec := json.NewDecoder(f)
		for {
			var it sweptItem
			err := dec.Decode(&it)
			if err == io.EOF || errors.Is(err, io.ErrUnexpectedEOF) {
				break // a line cut short: its session was not deleted
			}
			if err != nil {
				f.Close()
				return nil, fmt.Errorf("the sweep bin cannot be read: %s: %v", f.Name(), err)
			}
			k := it.Tool + ":" + it.ID
			if len(it.Files) > 0 {
				k += ":" + it.Files[0].To
			}
			if i, ok := n[k]; ok {
				b.Items[i] = it
			} else {
				n[k] = len(b.Items)
				b.Items = append(b.Items, it)
			}
		}
		f.Close()
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// noteSwept writes items to the batch's list.
func (a *App) noteSwept(batch string, items ...sweptItem) error {
	f, err := os.OpenFile(filepath.Join(a.sweptDir(), batch, "items.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, it := range items {
		raw, err := json.Marshal(it)
		if err != nil {
			return err
		}
		if _, err := f.Write(append(raw, '\n')); err != nil {
			return err
		}
	}
	return f.Close()
}

// restoreSwept puts a session's files back where they were, as new as now,
// so the next sweep does not take them again. A folder may be there again
// (that of a session holds its subagents'), a file may not.
func (a *App) restoreSwept(batch string, it *sweptItem) error {
	var moves [][2]string
	for _, f := range it.Files {
		top := filepath.Join(a.sweptDir(), batch, f.To)
		err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(top, p)
			if err != nil {
				return err
			}
			to := filepath.Join(f.From, rel)
			if _, err := os.Lstat(to); err == nil {
				return fmt.Errorf("%s exists again", to)
			}
			moves = append(moves, [2]string{p, to})
			return nil
		})
		if err != nil {
			return fmt.Errorf("session %s stays in the sweep bin: %v", it.ID, err)
		}
	}
	now := a.Now()
	for _, m := range moves {
		if err := moveAny(m[0], m[1]); err != nil {
			return err
		}
		if fi, err := os.Lstat(m[1]); err == nil && fi.Mode().IsRegular() {
			_ = os.Chtimes(m[1], now, now)
		}
	}
	it.Restored = true
	return a.noteSwept(batch, *it)
}

// ---- Sweeping ----

// sweepReport is how a sweep went (<store>/sweep-last.json).
type sweepReport struct {
	At       time.Time `json:"at"`
	Sessions int       `json:"sessions"` // taken into the bin
	Bytes    int64     `json:"bytes"`
	Erased   int       `json:"erased"` // gone from the bin for good
	Freed    int64     `json:"freed"`
	Restored int       `json:"restored,omitempty"` // put back: pinned or in use again
	Files    int       `json:"files,omitempty"`    // files of the desk the gc deleted
	FileSize int64     `json:"file_size,omitempty"`
	Left     int       `json:"left,omitempty"` // due, but out of time
	Failed   int       `json:"failed,omitempty"`
	Errors   []string  `json:"errors,omitempty"`
}

func (r *sweepReport) fail(err error) {
	if err == nil {
		return
	}
	r.Failed++
	if len(r.Errors) < 10 {
		r.Errors = append(r.Errors, err.Error())
	}
}

// sweep takes what is due into the bin and erases what the bin has held for
// bin.days.
func (a *App) sweep(ctx context.Context) (sweepReport, error) {
	rep := sweepReport{At: a.Now()}
	unlock, err := a.deskLockDir("sweep.lock")
	if err != nil {
		return rep, err
	}
	defer unlock()
	err = a.sweepSessions(ctx, &rep)
	if err != nil {
		rep.fail(err)
	}
	if days := a.keepDays(); days > 0 {
		a.sweeping = true // replaced builds go, whatever sweep.daily says
		n, size, gcErr := a.gc(days, false)
		a.sweeping = false
		rep.Files, rep.FileSize = n, size
		rep.fail(gcErr)
	}
	raw, _ := json.Marshal(rep)
	if werr := os.WriteFile(a.sweepLastFile(), raw, 0o600); err == nil {
		err = werr
	}
	return rep, err
}

func (a *App) sweepSessions(ctx context.Context, rep *sweepReport) error {
	items, g, err := a.sweepScan()
	if err != nil {
		return err
	}
	if err := a.sweepErase(rep, items, g); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sweepBudget)
	defer cancel()
	w := &sweeper{a: a, rep: rep, g: g, read: time.Now(), servers: map[string]codexCaller{}, stay: map[string]bool{}}
	defer w.close()
	due := sweepOrder(items)
	for i := 0; i < len(due); {
		if ctx.Err() != nil {
			rep.Left = len(due) - i
			break
		}
		n := 1
		if x := due[i]; x.Tool == "agy" {
			for i+n < len(due) && n < agyBatch && due[i+n].Tool == "agy" && due[i+n].app == x.app && due[i+n].Parent != x.ID {
				n++
			}
		}
		if err := w.take(ctx, due[i:i+n]); err != nil {
			return err
		}
		i += n
	}
	return nil
}

// sweepOrder is what may go: the deepest first, a tool at a time.
func sweepOrder(items []*sweepItem) []*sweepItem {
	by := sweepIndex(items)
	depth := map[*sweepItem]int{}
	var due []*sweepItem
	for _, x := range items {
		if x.Keep != "" {
			continue
		}
		due = append(due, x)
		n := 0
		for p := by[x.parentKey()]; len(p) > 0 && n < 64; p = by[p[0].parentKey()] {
			n++
		}
		depth[x] = n
	}
	sort.SliceStable(due, func(i, j int) bool {
		if due[i].Tool != due[j].Tool {
			return due[i].Tool < due[j].Tool
		}
		if due[i].app != due[j].app {
			return due[i].app.Dir < due[j].app.Dir
		}
		return depth[due[i]] > depth[due[j]]
	})
	return due
}

// sweeper is one sweep under way.
type sweeper struct {
	a       *App
	rep     *sweepReport
	g       sweepGuard
	read    time.Time // when g was read
	batch   string
	n       int
	servers map[string]codexCaller
	stay    map[string]bool // sessions to leave: one they started is still here
}

func (w *sweeper) close() {
	for _, s := range w.servers {
		s.close()
	}
}

// leave keeps x, and so the sessions above it, for this sweep.
func (w *sweeper) leave(x *sweepItem, err error) {
	w.stay[x.key()], w.stay[x.parentKey()] = true, true
	if err != nil {
		w.rep.fail(fmt.Errorf("%s session %s: %v", x.Tool, x.ID, err))
	}
}

// take moves sessions of one tool into the bin: first a second name or a
// copy of every file, then the list, and only then the delete. An error
// means the sweep must stop.
func (w *sweeper) take(ctx context.Context, xs []*sweepItem) error {
	a := w.a
	if time.Since(w.read) > guardFor {
		g, err := a.newSweepGuard()
		if err != nil {
			return err
		}
		w.g, w.read = g, time.Now()
	}
	if w.batch == "" {
		t, _ := a.ts()
		w.batch = ids.New(t)
		if err := os.MkdirAll(filepath.Join(a.sweptDir(), w.batch), 0o700); err != nil {
			return err
		}
	}
	var held []*sweepItem
	var list []sweptItem
	for _, x := range xs {
		if w.stay[x.key()] || w.g.held[x.ID] != "" || w.g.held[x.Parent] != "" || w.g.held[x.Root] != "" {
			w.leave(x, nil)
			continue
		}
		it, err := w.stage(x)
		if err != nil {
			w.leave(x, err)
			continue
		}
		held, list = append(held, x), append(list, it)
	}
	if len(held) == 0 {
		return nil
	}
	if err := a.noteSwept(w.batch, list...); err != nil {
		return err
	}
	for i, err := range w.remove(ctx, held) {
		x, it := held[i], list[i]
		if err == nil {
			for _, f := range it.Files { // what the tool left
				err = errors.Join(err, os.RemoveAll(f.From))
			}
		}
		if err != nil {
			// The bin has it all, so nothing is lost; the next sweep tries again.
			w.leave(x, err)
			continue
		}
		w.rep.Sessions, w.rep.Bytes = w.rep.Sessions+1, w.rep.Bytes+it.Size
	}
	return nil
}

// stage puts x's files into the bin, and leaves them where they are too.
func (w *sweeper) stage(x *sweepItem) (sweptItem, error) {
	it := sweptItem{Tool: x.Tool, ID: x.ID, Parent: x.Parent, Root: x.Root, Worker: x.Worker, Title: x.Title}
	var files []string
	for _, f := range x.Files {
		if _, err := os.Lstat(f); err == nil {
			files = append(files, f)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return it, err
		}
	}
	if len(files) == 0 {
		return it, errors.New("its files are gone")
	}
	size, at := treeSize(files...)
	if at.After(x.At) {
		return it, errors.New("used since it was looked at")
	}
	it.Size = size
	dir := filepath.Join(w.a.sweptDir(), w.batch)
	w.n++
	for i, f := range files {
		to := fmt.Sprintf("%05d-%d", w.n, i)
		it.Files = append(it.Files, sweptFile{From: f, To: to})
		// agy may empty a file before it deletes it, so its files are copied.
		if err := linkTree(f, filepath.Join(dir, to), x.Tool != "agy"); err != nil {
			for _, f := range it.Files {
				_ = os.RemoveAll(filepath.Join(dir, f.To))
			}
			return it, err
		}
	}
	return it, nil
}

// linkTree makes to the same as from: with links to its files where link is
// set and the disk allows it, else with copies.
func linkTree(from, to string, link bool) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o700)
		}
		if link && d.Type().IsRegular() && os.Link(p, dst) == nil {
			return nil
		}
		return copyTree(p, dst)
	})
}

// remove has the tool delete its sessions, so that its own index forgets
// them too. It returns an error per session.
func (w *sweeper) remove(ctx context.Context, xs []*sweepItem) []error {
	errs := make([]error, len(xs))
	switch xs[0].Tool {
	case "codex":
		for i, x := range xs {
			s := w.servers[x.Home]
			if s == nil {
				if s, errs[i] = w.a.codexAt(ctx, x.Home); errs[i] != nil {
					continue
				}
				w.servers[x.Home] = s
			}
			errs[i] = deleteThread(s, x.ID)
		}
	case "agy":
		clean := func(xs ...*sweepItem) (string, error) {
			args := append(xs[0].app.flags(), "conversations", "clean", "--yes")
			for _, x := range xs {
				args = append(args, x.ID)
			}
			return w.a.runExt(ctx, nil, agyBinary(w.a.Env.Home), args...)
		}
		if _, err := clean(xs...); err == nil {
			break
		}
		for i, x := range xs { // one agy does not know may fail them all
			if out, err := clean(x); err != nil && !strings.Contains(strings.ToLower(out), "not found") {
				errs[i] = fmt.Errorf("agy conversations clean: %v %s", err, clipLine(out, 200))
			}
		}
	}
	return errs
}

// sweepErase empties the bin of batches older than bin.days. First it puts
// back whatever is pinned, unarchived or in use again, or was started by
// such a session.
func (a *App) sweepErase(rep *sweepReport, items []*sweepItem, g sweepGuard) error {
	batches, err := a.sweptBatches()
	if err != nil || len(batches) == 0 {
		return err
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	by := sweepIndex(items)
	for _, b := range batches {
		for _, it := range b.Items {
			x := &sweepItem{Tool: it.Tool, ID: it.ID, Parent: it.Parent, Root: it.Root}
			by[x.key()] = append(by[x.key()], x)
		}
	}
	keep := time.Duration(a.binDays(d)) * 24 * time.Hour
	for _, b := range batches {
		stuck := false
		for i := range b.Items {
			it := &b.Items[i]
			x := &sweepItem{Tool: it.Tool, ID: it.ID, Parent: it.Parent, Root: it.Root}
			if it.Restored || (g.held[it.ID] == "" && heldAbove(x, by, g) == "") {
				continue
			}
			if err := a.restoreSwept(b.ID, it); err != nil {
				rep.fail(err)
				stuck = true
				continue
			}
			rep.Restored++
		}
		if stuck || a.Now().Sub(b.At) < keep {
			continue
		}
		if err := os.RemoveAll(filepath.Join(a.sweptDir(), b.ID)); err != nil {
			rep.fail(err)
			continue
		}
		for _, it := range b.Items {
			if !it.Restored {
				rep.Erased, rep.Freed = rep.Erased+1, rep.Freed+it.Size
			}
		}
	}
	return nil
}

// sweepRestore puts back the sessions whose id starts with id, and what was
// taken of the sessions they started.
func (a *App) sweepRestore(id string) (int, error) {
	if len(id) < 8 {
		return 0, usagef("give at least the first 8 characters of the session's id")
	}
	unlock, err := a.deskLockDir("sweep.lock")
	if err != nil {
		return 0, err
	}
	defer unlock()
	batches, err := a.sweptBatches()
	if err != nil {
		return 0, err
	}
	want := map[string]bool{}
	for grew := true; grew; {
		grew = false
		for _, b := range batches {
			for _, it := range b.Items {
				k := it.Tool + ":" + it.ID
				if !want[k] && (strings.HasPrefix(it.ID, id) || (it.Parent != "" && want[it.Tool+":"+it.Parent])) {
					want[k], grew = true, true
				}
			}
		}
	}
	n := 0
	for _, b := range batches {
		for i := range b.Items {
			it := &b.Items[i]
			if it.Restored || !want[it.Tool+":"+it.ID] {
				continue
			}
			if err := a.restoreSwept(b.ID, it); err != nil {
				return n, err
			}
			n++
		}
	}
	if n == 0 {
		return 0, fmt.Errorf("the sweep bin holds no session %s", id)
	}
	return n, nil
}

func (a *App) sweepLastFile() string { return filepath.Join(a.Home, "sweep-last.json") }

func (a *App) lastSweep() *sweepReport {
	var r sweepReport
	raw, err := os.ReadFile(a.sweepLastFile())
	if err != nil || json.Unmarshal(raw, &r) != nil {
		return nil
	}
	return &r
}
