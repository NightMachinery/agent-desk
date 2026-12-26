package cli

// Deleting from the desk, and the recycle bin (internal/store/bin.go holds
// the mechanism). `delete PATH` takes a role with the roles nested under it,
// a run, or a project, on every desk once synced; `bin` lists what was
// deleted and restores it, or erases it at once. `delete --item ID` takes
// single items instead (binitems.go). What the bin holds is
// erased bin.days days after its delete, and from then on refused to a
// restore, erased yet or not. `bin empty` erases it all, or a part, at once.
//
// The user may delete anything; an agent only roles it holds (and the roles
// under them). A role another agent still holds goes only with --force:
// that agent's next write starts the role afresh.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/settings"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// binDays is the setting bin.days.
func (a *App) binDays(d *desk.Desk) int {
	r, err := a.settings(d)
	if err != nil {
		return 7
	}
	v, _ := r.Resolve("bin.days", "", settings.Any)
	n, err := settings.BinDays(v)
	if err != nil {
		return 7
	}
	return n
}

// deletePlan is what deleting a path would do.
type deletePlan struct {
	Target string      `json:"target"`
	Event  store.Event `json:"-"`
	Events int         `json:"events"`
	Roles  []string    `json:"roles"` // the nodes it takes
	Held   []string    `json:"held"`  // of them, those another agent still holds (a warning)
	Days   int         `json:"days"`  // how long the bin keeps them
}

// cleanTarget checks a path given to delete.
func cleanTarget(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), "/")
	if path == "" {
		return "", usagef("delete takes a path: a project, a run (project/run) or a role (project/run/role...)")
	}
	if desk.Under(path, desk.SystemPrefix) {
		return "", usagef("%s is the desk's own state, not something to delete", path)
	}
	return path, nil
}

// planDelete checks that from may delete target and reports what it takes.
func (a *App) planDelete(d *desk.Desk, from ident.From, target, why, source string) (deletePlan, error) {
	p := deletePlan{Target: target, Days: a.binDays(d)}
	found := false
	nodes := map[string]bool{}
	for _, e := range d.Events {
		if desk.Under(e.Path, target) {
			found = true
			if e.Kind == "join" {
				nodes[e.Path] = true
			}
		}
	}
	if !found {
		return p, fmt.Errorf("nothing on the desk is at or under %s", target)
	}
	if from.Agent != "" {
		mine := false
		for _, j := range a.held(d, from) {
			if desk.Under(target, j.Path) {
				mine = true
				break
			}
		}
		if !mine {
			return p, fmt.Errorf("an agent may delete only a role it holds, or one under it; %s is not. "+
				"Ask the user, who can delete anything (agent-desk delete from a terminal, or the dashboard)", target)
		}
	}
	for n := range nodes {
		p.Roles = append(p.Roles, n)
		holder, ok := nodeHolder(d, n)
		if !ok || (from.Session != "" && sessionOf(holder) == from.Session) || nodeFinished(d, n, holder.ID) {
			continue
		}
		who := ""
		if t := holderTitle(holder); t != "" {
			who = " (" + t + ")"
		}
		p.Held = append(p.Held, n+who)
	}
	sort.Strings(p.Roles)
	sort.Strings(p.Held)
	extra := map[string]any{"action": store.BinDelete, "target": target}
	if why != "" {
		extra["why"] = why
	}
	p.Event = a.event("bin", store.BinPath, from, source, extra)
	p.Event.Title = "Deleted " + target
	st, err := a.store()
	if err != nil {
		return p, err
	}
	evs, err := st.PreviewDelete(p.Event)
	p.Events = len(evs)
	return p, err
}

// nodeFinished reports whether node filed a done report after its join.
func nodeFinished(d *desk.Desk, node, joinID string) bool {
	for _, e := range d.Events {
		if e.Kind == "done" && e.Path == node && e.ID > joinID {
			return true
		}
	}
	return false
}

func holderTitle(e store.Event) string {
	var m struct {
		From ident.From `json:"from"`
	}
	_ = json.Unmarshal(e.Meta, &m)
	return m.From.Title
}

func (p deletePlan) heldWarning() string {
	return fmt.Sprintf("still held by an agent: %s. Its next write there starts the role afresh", strings.Join(p.Held, ", "))
}

func (p deletePlan) summary() string {
	roles := "no roles"
	if len(p.Roles) > 0 {
		roles = fmt.Sprintf("%d role(s): %s", len(p.Roles), strings.Join(p.Roles, ", "))
	}
	return fmt.Sprintf("%d event(s) at or under %s, %s", p.Events, p.Target, roles)
}

func (a *App) cmdDelete(args []string) error {
	o, err := parse(args, []string{"force", "dry-run", "item", "thread", "only"}, []string{"why"}, 1, -1)
	if err != nil {
		return err
	}
	if o.bools["item"] {
		return a.deleteItems(o)
	}
	if len(o.pos) > 1 {
		return usagef("delete takes one path; for items, add --item")
	}
	if o.bools["thread"] || o.bools["only"] {
		return usagef("--thread and --only go with --item")
	}
	target, err := cleanTarget(o.pos[0])
	if err != nil {
		return err
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	// A path has no kind letter to tell it from an id, so an id is never
	// taken as one. A project so named can be given with a slash after it.
	if _, _, ok := parseExactID(target); ok && !strings.Contains(o.pos[0], "/") {
		live, binned, err := a.itemMatches(d, target)
		if err != nil {
			return err
		}
		if len(live)+len(binned) > 0 {
			return usagef("%s is an item's id, and delete takes a path; to delete the item, add --item", target)
		}
	}
	from := ident.Resolve(a.Env)
	p, err := a.planDelete(d, from, target, o.vals["why"], "cli")
	if err != nil {
		return err
	}
	if o.bools["dry-run"] {
		fmt.Fprintf(a.Stdout, "Would delete %s.\n", p.summary())
		if len(p.Held) > 0 {
			fmt.Fprintf(a.Stdout, "Warning: %s.\n", p.heldWarning())
		}
		return nil
	}
	if len(p.Held) > 0 && !o.bools["force"] {
		return fmt.Errorf("%s; add --force to delete anyway", p.heldWarning())
	}
	if err := a.commit([]store.Event{p.Event}, "-"); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Deleted %s.\nUntil %s, agent-desk bin restore %s brings them back.\n",
		p.summary(), a.restorable(p.Event, p.Days), p.Target)
	return nil
}

// restorable is until when the delete e can be restored.
func (a *App) restorable(e store.Event, days int) string {
	return desk.Time(e).Add(time.Duration(days) * 24 * time.Hour).In(a.Now().Location()).Format("2006-01-02 15:04")
}

// binEntry is one delete as `bin` and the dashboard list it.
type binEntry struct {
	store.BinEntry
	Display string `json:"display"`
	// Name is what the bin calls it: its path, or the items it took.
	Name    string    `json:"name"`
	Items   []itemRef `json:"items,omitempty"` // of an item delete, while they have names
	By      string    `json:"by"`
	Erases  string    `json:"erases,omitempty"`  // when the bin erases it (RFC 3339): a restore works until then
	Expired bool      `json:"expired,omitempty"` // that has passed; the hourly pass has yet to erase it
}

func (a *App) binEntries(d *desk.Desk) ([]binEntry, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	entries, err := st.Bin()
	if err != nil {
		return nil, err
	}
	keep := time.Duration(a.binDays(d)) * 24 * time.Hour
	out := []binEntry{}
	for _, e := range entries {
		erases := desk.Time(e.Event).Add(keep)
		// The store calls a delete erased once it has erased its events. A
		// forget that took none has nothing there to mark, so its age says it.
		if !e.Restored && e.Events == 0 && !a.Now().Before(erases) {
			e.Purged = true
		}
		b := binEntry{BinEntry: e, Display: d.Display(e.ID), By: binBy(e.Event)}
		if !e.Restored && !e.Purged {
			b.Erases = erases.Format(time.RFC3339)
			b.Expired = !a.Now().Before(erases)
		}
		switch {
		case e.Forget: // it names nothing it took
			b.Name = "a forgotten session"
		case len(e.IDs) > 0:
			b.Items = a.binnedItems(d, e)
			b.Name = itemsName(e, b.Items)
		default:
			b.Name = e.Target
		}
		out = append(out, b)
	}
	return out, nil
}

// binBy names who deleted: the user, or the agent.
func binBy(e store.Event) string {
	var m struct {
		From ident.From `json:"from"`
	}
	_ = json.Unmarshal(e.Meta, &m)
	switch {
	case m.From.Agent == "":
		return "you"
	case m.From.Title != "":
		return m.From.Agent + " (" + m.From.Title + ")"
	}
	return m.From.Agent
}

func (a *App) cmdBin(args []string) error {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list":
		return a.cmdBinList(args)
	case "empty":
		return a.cmdBinEmpty(args)
	case "restore", "purge":
		o, err := parse(args, nil, nil, 1, 1)
		if err != nil {
			return err
		}
		d, err := a.load()
		if err != nil {
			return err
		}
		msg, err := a.binAct(d, ident.Resolve(a.Env), sub, o.pos[0], "cli")
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, msg)
		return nil
	}
	return usagef("bin [list] | bin restore ID|ITEM|PATH | bin purge ID|ITEM|PATH | bin empty [PATH] --dry-run|--yes, not %q", sub)
}

func (a *App) cmdBinList(args []string) error {
	o, err := parse(args, []string{"all"}, []string{"format"}, 0, 0)
	if err != nil {
		return err
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	entries, err := a.binEntries(d)
	if err != nil {
		return err
	}
	if !o.bools["all"] {
		kept := entries[:0]
		for _, e := range entries {
			if !e.Restored && !e.Purged {
				kept = append(kept, e)
			}
		}
		entries = kept
	}
	if o.vals["format"] == "json" {
		return json.NewEncoder(a.Stdout).Encode(entries)
	}
	if len(entries) == 0 {
		fmt.Fprintln(a.Stdout, "The bin is empty.")
		return nil
	}
	for _, e := range entries {
		state := fmt.Sprintf("%d event(s), can be restored until %s", e.Events, a.until(e))
		switch {
		case e.Restored:
			state = "restored"
		case e.Purged:
			state = "erased"
		case e.Expired:
			state = fmt.Sprintf("%d event(s), expired %s, erased within the hour", e.Events, a.until(e))
		}
		fmt.Fprintf(a.Stdout, "%s  %s  deleted %s by %s; %s\n", e.Display, e.Name, e.At, e.By, state)
		if e.Why != "" {
			fmt.Fprintf(a.Stdout, "      why: %s\n", e.Why)
		}
	}
	return nil
}

// findTomb resolves a delete by its id (display or full), by the id of an
// item it took with --item, or by its target: the latest delete of that path
// still in the bin.
func (a *App) findTomb(d *desk.Desk, token string) (binEntry, error) {
	entries, err := a.binEntries(d)
	if err != nil {
		return binEntry{}, err
	}
	if e, err := d.Resolve(token); err == nil {
		for _, b := range entries {
			if b.ID == e.ID {
				return b, nil
			}
		}
	}
	if b, ok, err := a.findItemTomb(d, entries, token); ok || err != nil {
		return b, err
	}
	target := strings.Trim(token, "/")
	for _, live := range []bool{true, false} {
		for _, b := range entries { // newest first
			if b.Target != "" && b.Target == target && (!live || !b.Restored && !b.Purged) {
				return b, nil
			}
		}
	}
	return binEntry{}, fmt.Errorf("%s: %w (agent-desk bin lists what it holds)", token, store.ErrNoTomb)
}

// binAct restores or purges a delete; an agent may restore only its own,
// and only the user may erase.
func (a *App) binAct(d *desk.Desk, from ident.From, action, token, source string) (string, error) {
	b, err := a.findTomb(d, token)
	if err != nil {
		return "", err
	}
	if from.Agent != "" {
		if action == store.BinPurge {
			return "", errors.New("only the user erases from the bin; it empties itself after bin.days")
		}
		if sessionOf(b.Event) != from.Session {
			return "", errors.New("an agent may restore only what it deleted itself; ask the user")
		}
	}
	switch {
	case b.Restored:
		return "", fmt.Errorf("%s was restored already", b.Name)
	case b.Purged:
		return "", fmt.Errorf("%s was erased; it cannot come back", b.Name)
	case b.Expired && action == store.BinRestore:
		return "", fmt.Errorf("%s could be restored until %s (%d day(s) after its delete, the setting bin.days); it is about to be erased", b.Name, a.until(b), a.binDays(d))
	}
	e := a.event("bin", store.BinPath, from, source, map[string]any{"action": action})
	e.Ref = b.ID
	if err := a.commit([]store.Event{e}, "-"); err != nil {
		return "", err
	}
	if action == store.BinRestore {
		msg := fmt.Sprintf("Restored %s: %d event(s).", b.Name, b.Events)
		if b.Forget {
			n, notes := a.restoreForget(b.ID)
			msg += fmt.Sprintf(" Put back %d file(s) and log(s).", n)
			for _, x := range notes {
				msg += "\n  " + x
			}
		}
		return msg, nil
	}
	a.erased([]binEntry{b})
	return fmt.Sprintf("Erased %s: %d event(s), on every desk once synced.", b.Name, b.Events), nil
}

// until is when b's time in the bin ends, for people.
func (a *App) until(b binEntry) string {
	t, err := time.Parse(time.RFC3339, b.Erases)
	if err != nil {
		return b.Erases
	}
	return t.In(a.Now().Location()).Format("2006-01-02 15:04")
}

// erased deletes the files that went with purged deletes.
func (a *App) erased(entries []binEntry) {
	for _, b := range entries {
		if b.Forget {
			_ = os.RemoveAll(a.forgetDir(b.ID))
		}
	}
	a.collectBinMedia()
}

// binScope is what the bin holds, and with a path only the deletes that lie
// wholly at or under it. A forgotten session names no path, so it is in no
// path's scope.
func (a *App) binScope(d *desk.Desk, path string) ([]binEntry, error) {
	entries, err := a.binEntries(d)
	if err != nil {
		return nil, err
	}
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	var out []binEntry
	for _, b := range entries {
		if b.Restored || b.Purged {
			continue
		}
		in := path == "" || (b.Target != "" && desk.Under(b.Target, path))
		if !in && len(b.IDs) > 0 {
			held, err := st.BinEvents(b.ID)
			if err != nil {
				return nil, err
			}
			items := 0
			in = true
			for _, e := range held {
				if !store.IsMarkKind(e.Kind) {
					items++
					in = in && desk.Under(e.Path, path)
				}
			}
			in = in && items > 0
		}
		if in {
			out = append(out, b)
		}
	}
	return out, nil
}

// cmdBinEmpty erases for good all that the bin holds, or what of it lies
// under a path: the user only, and only with --yes.
func (a *App) cmdBinEmpty(args []string) error {
	o, err := parse(args, []string{"dry-run", "yes"}, nil, 0, 1)
	if err != nil {
		return err
	}
	path, where := "", ""
	if len(o.pos) > 0 {
		if path, err = cleanTarget(o.pos[0]); err != nil {
			return err
		}
		where = " at or under " + path
	}
	dry := o.bools["dry-run"]
	from := ident.Resolve(a.Env)
	if from.Agent != "" && !dry {
		return errors.New("only the user empties the bin (agent-desk bin empty, from a terminal); it empties itself after bin.days")
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	entries, err := a.binScope(d, path)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintf(a.Stdout, "The bin holds nothing%s.\n", where)
		return nil
	}
	sure := o.bools["yes"] && !dry
	verb := "Would erase"
	if sure {
		verb = "Erasing"
	}
	events, purges := 0, []store.Event{}
	for _, b := range entries {
		events += b.Events
		e := a.event("bin", store.BinPath, from, "cli", map[string]any{"action": store.BinPurge})
		e.Ref = b.ID
		purges = append(purges, e)
	}
	fmt.Fprintf(a.Stdout, "%s %s%s, %d event(s), for good:\n", verb, plural(len(entries), "delete"), where, events)
	for _, b := range entries {
		fmt.Fprintf(a.Stdout, "  %s  %s  (%d event(s))\n", b.Display, b.Name, b.Events)
	}
	switch {
	case dry:
		fmt.Fprintln(a.Stdout, "Dry run: nothing was erased.")
		return nil
	case !sure:
		return errors.New("nothing was erased: this cannot be undone, on any desk. Add --yes to go ahead")
	}
	if err := a.commit(purges, "-"); err != nil {
		return err
	}
	a.erased(entries)
	fmt.Fprintf(a.Stdout, "Erased %s, on every desk once synced.\n", plural(len(entries), "delete"))
	return nil
}

// purgeDueBin erases what the bin has held longer than bin.days, and the
// attachments only it named. It returns how many events it erased.
func (a *App) purgeDueBin(d *desk.Desk) (int, error) {
	st, err := a.store()
	if err != nil {
		return 0, err
	}
	cutoff := a.Now().Add(-time.Duration(a.binDays(d)) * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	n, err := st.PurgeBin(cutoff)
	if err == nil && n > 0 {
		a.collectBinMedia()
	}
	return n, err
}

// collectBinMedia deletes the stored files no event names any more, such
// as those of what the bin just erased.
func (a *App) collectBinMedia() {
	days := a.keepDays()
	if days <= 0 {
		return
	}
	if _, _, err := a.gc(days, false); err != nil {
		fmt.Fprintf(a.Stderr, "agent-desk: warning: media gc: %v\n", err)
	}
}

// binLoop erases what is due from the bin, hourly.
func (s *server) binLoop(stop <-chan struct{}) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if d, err := s.a.load(); err == nil {
			if n, err := s.a.purgeDueBin(d); err != nil {
				fmt.Fprintf(s.logger, "agent-desk: bin: %v\n", err)
			} else if n > 0 {
				fmt.Fprintf(s.logger, "agent-desk: bin: erased %d event(s) past bin.days\n", n)
			}
			// After the events, whose erasing marks a forget as erased.
			if n := s.a.purgeForgotten(d); n > 0 {
				fmt.Fprintf(s.logger, "agent-desk: bin: erased the files of %d forgotten session(s)\n", n)
			}
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

// apiBin lists the bin.
func (s *server) apiBin(w http.ResponseWriter, r *http.Request) {
	d, err := s.a.load()
	if err == nil {
		var entries []binEntry
		if entries, err = s.a.binEntries(d); err == nil {
			writeJSON(w, map[string]any{"entries": entries, "days": s.a.binDays(d)})
			return
		}
	}
	jsonError(w, http.StatusInternalServerError, err.Error())
}

// apiDelete deletes a path (body.Target, with body.Text as why) for the
// user. Without body.Force it only reports what the delete would take,
// and which roles agents still hold; the dashboard shows that and sends
// again with force.
func (s *server) apiDelete(app *App, body request) (any, error) {
	target, err := cleanTarget(body.Target)
	if err != nil {
		return nil, err
	}
	d, err := app.load()
	if err != nil {
		return nil, err
	}
	p, err := app.planDelete(d, ident.Resolve(app.Env), target, strings.TrimSpace(body.Text), "web")
	if err != nil {
		return nil, err
	}
	if body.Force {
		if err := app.commit([]store.Event{p.Event}, "-"); err != nil {
			return nil, err
		}
	}
	return map[string]any{"plan": p, "deleted": body.Force}, nil
}

// apiBinAct restores (body.Action restore) or erases (purge) the delete
// body.ID for the user.
func (s *server) apiBinAct(app *App, body request) (any, error) {
	if body.Action != store.BinRestore && body.Action != store.BinPurge {
		return nil, usagef("action is restore or purge, not %q", body.Action)
	}
	d, err := app.load()
	if err != nil {
		return nil, err
	}
	msg, err := app.binAct(d, ident.Resolve(app.Env), body.Action, body.ID, "web")
	if err != nil {
		return nil, err
	}
	return map[string]any{"message": msg}, nil
}
