package cli

// Deleting single items: `delete --item ID...` takes the items it names and
// the marks naming them (read, pinned, a question's answer), and leaves the
// rest of their node. What hangs from an item (replies, responses, a task's
// steps) is never taken or orphaned silently: --thread takes it too, --only
// leaves it. An id must be exact, and unless every id is good nothing is
// deleted. The delete goes to the bin like a path's (bin.go).

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/ids"
	"github.com/NightMachinery/agent-desk/internal/media"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// manyItems is how many items one delete takes before it needs --force.
const manyItems = 20

// exactID is an id as the desk prints it (q-7f3a), or an event's full id.
var exactID = regexp.MustCompile(`^(?:([a-z])-)?([0-9a-z]{4,26})$`)

// parseExactID splits a token into its kind letter ("" for a full id) and
// the end of the event's id it gives. ok is false for a path, an id without
// its letter, or anything else.
func parseExactID(token string) (letter, suffix string, ok bool) {
	m := exactID.FindStringSubmatch(strings.ToLower(strings.TrimSpace(token)))
	if m == nil || (m[1] == "" && len(m[2]) != 26) {
		return "", "", false
	}
	return m[1], m[2], true
}

// itemMatches are the live events and the binned ones token names exactly.
func (a *App) itemMatches(d *desk.Desk, token string) (live, binned []store.Event, err error) {
	letter, suffix, ok := parseExactID(token)
	if !ok {
		return nil, nil, usagef("%q is not an exact item id: give it as the desk prints it (q-7f3a), or the full id", token)
	}
	for _, e := range d.Events {
		if strings.HasSuffix(e.ID, strings.ToUpper(suffix)) && (letter == "" || ids.Letter(e.Kind) == letter) {
			live = append(live, e)
		}
	}
	st, err := a.store()
	if err != nil {
		return nil, nil, err
	}
	all, err := st.BinnedLike(suffix)
	for _, e := range all {
		if letter == "" || ids.Letter(e.Kind) == letter {
			binned = append(binned, e)
		}
	}
	return live, binned, err
}

// exactItem is the one item token names. An id also borne by something in
// the bin is refused: typed again after a delete, it could name another.
func (a *App) exactItem(d *desk.Desk, token string) (store.Event, error) {
	none := store.Event{}
	live, binned, err := a.itemMatches(d, token)
	switch {
	case err != nil:
		return none, err
	case len(live) == 0 && len(binned) > 0:
		return none, fmt.Errorf("%s was deleted already (agent-desk bin lists what can be restored)", token)
	case len(live) == 0:
		return none, fmt.Errorf("no item on this desk has the id %s", token)
	case len(live)+len(binned) > 1:
		var full []string
		for _, e := range live {
			full = append(full, e.ID)
		}
		return none, fmt.Errorf("%s names more than one item, counting the bin; give the full id (on the desk: %s)", token, strings.Join(full, ", "))
	}
	e := live[0]
	switch {
	case deletable(e.Kind):
		return e, nil
	case e.Kind == "answer":
		return none, fmt.Errorf("%s is an answer; delete its question, %s, or answer that again", token, d.Display(e.Ref))
	case desk.IsSlotKind(e.Kind):
		return none, fmt.Errorf("%s is a slot; agent-desk clear %s empties it", token, desk.SlotName(e))
	}
	return none, fmt.Errorf("%s is a %s event; --item deletes questions, notices, done reports, deliverables, tasks and messages", token, e.Kind)
}

func deletable(kind string) bool {
	return desk.AgentItem(kind) || kind == "task" || kind == "reply"
}

// itemRef names an item in a plan or in the bin.
type itemRef struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

func (r itemRef) String() string {
	if r.Title == "" {
		return r.ID
	}
	return fmt.Sprintf("%s %q", r.ID, r.Title)
}

// itemTitle is an item's title, or the first line of its text.
func itemTitle(e store.Event) string {
	if e.Title == "" {
		e.Kind = "reply"
	}
	return desk.ThreadTitle(e)
}

// itemPlan is what deleting items would do.
type itemPlan struct {
	Event    store.Event
	Items    []store.Event  // the items it takes, oldest first
	Marks    map[string]int // the marks it takes with them, by kind
	Files    int            // the attachments the items have
	Left     []store.Event  // what hangs from the items and is not taken
	Refused  string         // why this may not be done, whatever the flags
	Warnings []string       // each needs --force
	Days     int
}

// hangers are the content events that hang from those in taken, and are
// not in it: replies, responses, and the steps of a task.
func hangers(d *desk.Desk, taken map[string]bool) []store.Event {
	var out []store.Event
	for _, e := range d.Events {
		if taken[e.ID] || !deletable(e.Kind) {
			continue
		}
		on := taken[e.Ref] || (e.Kind == "task" && taken[desk.MetaString(e, "parent")])
		if t, ok := d.FiledTask(e); ok && taken[t.ID] {
			on = true
		}
		if on {
			out = append(out, e)
		}
	}
	return out
}

// planItems checks the ids and reports what deleting them takes: with
// thread, all that hangs from them too.
func (a *App) planItems(d *desk.Desk, from ident.From, tokens []string, thread, only bool, why, source string) (itemPlan, error) {
	p := itemPlan{Marks: map[string]int{}, Days: a.binDays(d)}
	taken := map[string]bool{}
	var bad []string
	for _, token := range tokens {
		e, err := a.exactItem(d, token)
		if err == nil && thread {
			if root, ok := d.Root(e); ok && root.ID != e.ID {
				err = fmt.Errorf("%s is part of the thread of %s; --thread takes the id a thread starts with", token, itemRef{d.Display(root.ID), itemTitle(root)})
			}
		}
		if err != nil {
			bad = append(bad, err.Error())
			continue
		}
		taken[e.ID] = true
	}
	if len(bad) > 0 {
		return p, fmt.Errorf("nothing was deleted:\n  %s", strings.Join(bad, "\n  "))
	}

	st, err := a.store()
	if err != nil {
		return p, err
	}
	var got []store.Event
	for {
		var all []string
		for id := range taken {
			all = append(all, id)
		}
		sort.Strings(all)
		extra := map[string]any{"action": store.BinDelete, "ids": all}
		if thread {
			extra["thread"] = true
		}
		if why != "" {
			extra["why"] = why
		}
		p.Event = a.event("bin", store.BinPath, from, source, extra)
		p.Event.Title = fmt.Sprintf("Deleted %s", plural(len(all), "item"))
		// The store says what goes, marks included: an answer goes with its
		// question, and a response may hang from that answer.
		if got, err = st.PreviewDelete(p.Event); err != nil {
			return p, err
		}
		with := map[string]bool{}
		for _, e := range got {
			with[e.ID] = true
		}
		p.Left = hangers(d, with)
		if !thread {
			break
		}
		// Name everything the thread holds, so that each desk takes the
		// same events whatever order they reach it in.
		n := len(taken)
		for _, e := range append(p.Left, got...) {
			if deletable(e.Kind) {
				taken[e.ID] = true
			}
		}
		if len(taken) == n {
			break
		}
	}
	files := map[string]bool{}
	for _, e := range got {
		if store.IsMarkKind(e.Kind) {
			p.Marks[e.Kind]++
			continue
		}
		p.Items = append(p.Items, e)
		for _, r := range media.Of(e) {
			files[r.File()] = true
		}
	}
	p.Files = len(files)
	p.Refused = a.itemsRefused(d, from, p.Items, got)
	if p.Refused == "" && len(p.Left) > 0 && !thread && !only {
		p.Refused = fmt.Sprintf("%s from what this would delete: %s. Add --thread to delete that too, or --only to leave it, without what it refers to",
			hang(len(p.Left)), refList(d, p.Left, 10))
	}
	p.Warnings = a.itemWarnings(d, from, p.Items, got)
	return p, nil
}

func hang(n int) string {
	if n == 1 {
		return "1 reply or step hangs"
	}
	return fmt.Sprintf("%d replies or steps hang", n)
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func refList(d *desk.Desk, evs []store.Event, most int) string {
	var out []string
	for i, e := range evs {
		if i == most {
			out = append(out, fmt.Sprintf("and %d more", len(evs)-i))
			break
		}
		out = append(out, itemRef{d.Display(e.ID), itemTitle(e)}.String())
	}
	return strings.Join(out, ", ")
}

// itemsRefused says why from may not delete these items, or "". The user
// may delete anything; an agent only what an agent filed at a node it holds
// or one under it, and nothing the user wrote.
func (a *App) itemsRefused(d *desk.Desk, from ident.From, items, all []store.Event) string {
	if from.Agent == "" {
		return ""
	}
	held := a.held(d, from)
	var away, users []store.Event
	for _, e := range items {
		mine := false
		for _, j := range held {
			mine = mine || desk.Under(e.Path, j.Path)
		}
		if !mine {
			away = append(away, e)
		} else if agentOfEvent(e) == "" {
			users = append(users, e)
		}
	}
	for _, e := range all {
		if e.Kind == "answer" && agentOfEvent(e) == "" {
			users = append(users, e)
		}
	}
	const ask = "Ask the user, who can delete anything (this same command, from a terminal)"
	switch {
	case len(away) > 0:
		return fmt.Sprintf("an agent may delete only items at a role it holds, or one under it, which these are not: %s. %s", refList(d, away, 10), ask)
	case len(users) > 0:
		return fmt.Sprintf("an agent may not delete what the user wrote: %s. %s", refList(d, users, 10), ask)
	}
	return ""
}

// itemWarnings are the reasons to think twice about deleting items.
func (a *App) itemWarnings(d *desk.Desk, from ident.From, items, all []store.Event) []string {
	var out []string
	warn := func(evs []store.Event, one, many string) {
		if len(evs) == 1 {
			out = append(out, refList(d, evs, 1)+" "+one)
		} else if len(evs) > 1 {
			out = append(out, refList(d, evs, 10)+" "+many)
		}
	}
	taken := map[string]bool{}
	for _, e := range all {
		taken[e.ID] = true
	}
	own := func(e store.Event) bool { return from.Session != "" && sessionOf(e) == from.Session }
	started := map[string]bool{}
	for _, t := range d.Tasks(desk.Filter{}) {
		started[t.Event.ID] = t.State == "started"
	}
	var pinned, open, working, unsent, back []store.Event
	for _, e := range all {
		if taken[e.ID] && deletable(e.Kind) && d.Pinned(e) {
			pinned = append(pinned, e)
		}
		if e.Kind == "ask" && !own(e) && isOpen(d, e.ID) && !d.Dismissed(e.ID) && d.SupersededBy(e) == "" {
			open = append(open, e)
		}
		if started[e.ID] && !own(e) {
			working = append(working, e)
		}
		if (e.Kind == "reply" || e.Kind == "answer") && desk.MetaString(e, "source") != "chat" {
			if _, sent := d.Delivery(e.ID); !sent {
				unsent = append(unsent, e)
			}
		}
		if d.SupersededBy(e) == "" {
			old := d.Replaced(e)
			for i := len(old) - 1; i >= 0; i-- {
				if !taken[old[i]] {
					back = append(back, d.ByID[old[i]])
					break
				}
			}
		}
	}
	if len(items) > manyItems {
		out = append(out, fmt.Sprintf("this takes %d items", len(items)))
	}
	warn(pinned, "is pinned", "are pinned")
	warn(open, "still waits for the user's answer", "still wait for the user's answer")
	warn(working, "is being worked on", "are being worked on")
	warn(unsent, "has not reached its agent yet, and then never will", "have not reached their agents yet, and then never will")
	warn(back, "is an older version, and becomes the current one again", "are older versions, and become the current ones again")
	return out
}

// print lists the plan: each item, then what goes with them.
func (p itemPlan) print(a *App, d *desk.Desk, verb string) {
	fmt.Fprintf(a.Stdout, "%s %s:\n", verb, plural(len(p.Items), "item"))
	for _, e := range p.Items {
		fmt.Fprintf(a.Stdout, "  %s  (%s, by %s)\n", itemRef{d.Display(e.ID), itemTitle(e)}, e.Path, binBy(e))
	}
	var with []string
	marks := make([]string, 0, len(p.Marks))
	for k := range p.Marks {
		marks = append(marks, k)
	}
	sort.Strings(marks)
	for _, k := range marks {
		with = append(with, plural(p.Marks[k], k+" mark"))
	}
	if p.Files > 0 {
		with = append(with, plural(p.Files, "attachment"))
	}
	if len(with) > 0 {
		fmt.Fprintf(a.Stdout, "With them: %s.\n", strings.Join(with, ", "))
	}
}

func (a *App) deleteItems(o opts) error {
	thread, only := o.bools["thread"], o.bools["only"]
	if thread && only {
		return usagef("--thread and --only exclude each other")
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	p, err := a.planItems(d, ident.Resolve(a.Env), o.pos, thread, only, o.vals["why"], "cli")
	if err != nil {
		return err
	}
	if o.bools["dry-run"] {
		p.print(a, d, "Would delete")
		for _, w := range p.Warnings {
			fmt.Fprintf(a.Stdout, "Warning (needs --force): %s.\n", w)
		}
		if only && len(p.Left) > 0 {
			fmt.Fprintf(a.Stdout, "Left in place: %s.\n", refList(d, p.Left, 10))
		}
		if p.Refused != "" {
			fmt.Fprintf(a.Stdout, "Would be refused: %s.\n", p.Refused)
		}
		fmt.Fprintln(a.Stdout, "Dry run: nothing was deleted.")
		return nil
	}
	if p.Refused != "" {
		return fmt.Errorf("%s", p.Refused)
	}
	if len(p.Warnings) > 0 && !o.bools["force"] {
		return fmt.Errorf("%s; add --force to delete anyway", strings.Join(p.Warnings, "; "))
	}
	if err := a.commit([]store.Event{p.Event}, "-"); err != nil {
		return err
	}
	p.print(a, d, "Deleted")
	st, err := a.store()
	if err != nil {
		return err
	}
	tomb, err := st.DisplayID(p.Event)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Until %s, agent-desk bin restore %s brings them back.\n", a.restorable(p.Event, p.Days), tomb)
	return nil
}

// binnedItems names the items an item delete took: from the bin while it
// holds them, from the desk once restored. Erased, they have no names left.
func (a *App) binnedItems(d *desk.Desk, b store.BinEntry) []itemRef {
	var out []itemRef
	if b.Restored {
		for _, id := range b.IDs {
			if e, ok := d.ByID[id]; ok {
				out = append(out, itemRef{d.Display(id), itemTitle(e)})
			}
		}
		return out
	}
	st, err := a.store()
	if err != nil {
		return nil
	}
	held, err := st.BinEvents(b.ID)
	if err != nil {
		return nil
	}
	sort.Slice(held, func(i, j int) bool { return held[i].ID < held[j].ID })
	for _, e := range held {
		if !store.IsMarkKind(e.Kind) {
			out = append(out, itemRef{ids.Letter(e.Kind) + "-" + strings.ToLower(e.ID[len(e.ID)-ids.MinSuffix:]), itemTitle(e)})
		}
	}
	return out
}

// findItemTomb is the item delete that took the item token names, or why
// there is none; ok is false when token is no item in the bin at all.
func (a *App) findItemTomb(d *desk.Desk, entries []binEntry, token string) (b binEntry, ok bool, err error) {
	if _, _, exact := parseExactID(token); !exact {
		return b, false, nil
	}
	_, binned, err := a.itemMatches(d, token)
	if err != nil || len(binned) == 0 {
		return b, false, err
	}
	if len(binned) > 1 {
		var full []string
		for _, e := range binned {
			full = append(full, e.ID)
		}
		return b, true, fmt.Errorf("%s names more than one item in the bin; give the full id: %s", token, strings.Join(full, ", "))
	}
	for _, b := range entries {
		if b.ID != binned[0].Ref {
			continue
		}
		if len(b.IDs) == 0 {
			return b, true, fmt.Errorf("%s went with the delete of %s; agent-desk bin restore %s brings back all of it", token, b.Name, b.Display)
		}
		return b, true, nil
	}
	return b, false, nil
}

// itemsName is what the bin calls an item delete.
func itemsName(b store.BinEntry, items []itemRef) string {
	what := ""
	if b.Thread {
		what = " (thread)"
	}
	if len(items) == 0 {
		return plural(len(b.IDs), "item") + what
	}
	if len(items) == 1 {
		return items[0].String() + what
	}
	var names []string
	for i, r := range items {
		if i == 3 {
			names = append(names, fmt.Sprintf("and %d more", len(items)-i))
			break
		}
		names = append(names, r.String())
	}
	return fmt.Sprintf("%s%s: %s", plural(len(items), "item"), what, strings.Join(names, ", "))
}
