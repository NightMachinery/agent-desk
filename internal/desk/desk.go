// Package desk reads a store into the dashboard's information design: the
// "Needs you", "New" and "Runs" views, scoped by path prefix and host.
package desk

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NightMachinery/agent-desk/internal/ids"
	"github.com/NightMachinery/agent-desk/internal/media"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// QuietAfter is how long without events makes a node quiet, when nothing
// better says whether its agent is working.
const QuietAfter = time.Hour

// States, most urgent first.
const (
	Waiting  = "waiting on you"
	Active   = "active"
	Quiet    = "quiet"
	Finished = "finished"
)

func stateRank(s string) int {
	switch s {
	case Waiting:
		return 0
	case Active:
		return 1
	case Quiet:
		return 2
	}
	return 3
}

// Desk is everything loaded from one store at one moment.
type Desk struct {
	Now        time.Time
	Host       string // this machine
	Home       string // the store's directory, where media/ is
	Events     []store.Event
	ByID       map[string]store.Event
	Table      *ids.Table
	Questions  []store.Question
	answers    map[string]string
	unread     map[string]bool
	dismissed  map[string]bool      // questions marked read: open, but out of Needs you
	marked     map[string]bool      // events whose latest read mark stands
	readAt     map[string]time.Time // when that read mark was made
	readBy     map[string]string    // the read event that made it
	pins       []string             // pin keys, most recently pinned first
	deferrals  map[string]string    // defer key -> the defer event that stands
	slotByPath map[string]string    // slot path -> its current event
	slots      []store.Event        // slot_current minus clears
	threads    threadIndex
	// latestKeyed maps a keyed item's key (supersedeKey) to the newest
	// item with that key: an older one is superseded.
	latestKeyed map[string]string
	// replacedBy maps an item a newer one of its kind named with
	// --replaces (meta.replaces) to the newest such item; replacing holds
	// the items that name any.
	replacedBy map[string]string
	replacing  map[string]bool
	// fileSteps are what [[on_file]] commands said about an item's files.
	fileSteps map[string][]FileStep

	// display maps display ids to event ids, built on first use and shared
	// by the copies a server makes per request.
	display *displayIndex
	filed   *sync.Map // resolveFiled's answers, by token

	// Live maps a Paseo agent id on this machine to its status ("running",
	// "idle", "error", or "archived"); nil when unknown. An agent node whose
	// session is one of them takes its state from it rather than from time.
	Live map[string]string
	// Paused says until when a Paseo agent is paused, "" when it is not; nil
	// where nobody looks. Asked only about a task that would read stale?.
	Paused func(paseo string) string
}

// AnswerID returns the answer that counts for the given question.
func (d *Desk) AnswerID(question string) string { return d.answers[question] }

// Load reads the store.
func Load(s *store.Store, host string, now time.Time) (*Desk, error) {
	evs, err := s.All()
	if err != nil {
		return nil, err
	}
	d := &Desk{Now: now, Host: host, Home: filepath.Dir(s.Path), Events: evs, ByID: make(map[string]store.Event, len(evs)), display: &displayIndex{}, filed: &sync.Map{}}
	all := make([]string, len(evs))
	tasks := map[string]int{}
	for i := range evs {
		switch evs[i].Kind {
		case "set":
			evs[i].Body = SlotText(evs[i].Body)
		case "task":
			tasks[evs[i].ID] = i
		case "filestep":
			d.addFileStep(evs[i])
		case "taskstate":
			// A task renamed (task title) shows its newest title everywhere.
			if j, ok := tasks[evs[i].Ref]; ok {
				if title := MetaString(evs[i], "title"); title != "" {
					evs[j].Title = title
				}
			}
		}
	}
	for i, e := range evs {
		d.ByID[e.ID] = e
		all[i] = e.ID
	}
	d.Table = ids.NewTable(all)
	d.indexThreads()
	if d.Questions, err = s.Questions(); err != nil {
		return nil, err
	}
	d.answers = make(map[string]string, len(d.Questions))
	for _, question := range d.Questions {
		d.answers[question.ID] = question.AnswerID
	}
	// An unanswered question a newer one of the same key replaced is
	// closed: Open is false, and nothing is delivered to it.
	for i := range d.Questions {
		if by := d.SupersededBy(d.Questions[i].Event); by != "" {
			d.Questions[i].SupersededBy = d.Display(by)
		}
	}
	// Slots, unread and read markers, from the events loaded above rather
	// than from the slot_current, unread and read_current views: asking
	// SQLite evaluated those views over the whole log again, a third of a
	// load. Each rule below is its view's, and TestLoadMatchesViews holds
	// them to it. Events arrive in id order, so the latest wins.
	latest := map[string]int{} // a path's latest set, clear or link (slot_current)
	last := map[string]bool{}  // an event's latest read marker, unless cancelled
	readNow := map[string]bool{}
	d.readAt = map[string]time.Time{}
	d.readBy = map[string]string{}
	for i, e := range evs {
		switch e.Kind {
		case "set", "clear", "link":
			latest[e.Path] = i
		case "read":
			cancel := metaValue(e, "cancel")
			on := cancel != true
			last[e.Ref] = on
			if on {
				d.readAt[e.Ref] = Time(e)
				d.readBy[e.Ref] = e.ID
			} else {
				delete(d.readAt, e.Ref)
				delete(d.readBy, e.Ref)
			}
			// read_current's coalesce(cancel, 0) = 0: absent, null, false or 0.
			readNow[e.Ref] = cancel == nil || cancel == false || cancel == float64(0)
		}
	}
	d.unread = map[string]bool{}
	for i, e := range evs {
		current := (e.Kind == "set" || e.Kind == "clear" || e.Kind == "link") && latest[e.Path] == i
		if current && e.Kind != "clear" {
			d.slots = append(d.slots, e)
		}
		if readNow[e.ID] {
			continue
		}
		switch {
		case e.Kind == "tell" || e.Kind == "done" || e.Kind == "deliverable":
		case e.Kind == "set" && current && !strings.HasSuffix(strings.ToLower(e.Path), "/status") &&
			MetaString(e, "audience") != "agents":
		default:
			continue
		}
		// A deliverable or done report that a newer one of the same key
		// replaced counts as read: nothing would ever clear it.
		if d.SupersededBy(e) != "" {
			continue
		}
		d.unread[e.ID] = true
	}
	// Pins: the latest pin event per key counts; a cancel unpins.
	pinAt := map[string]int{}
	for i, e := range evs {
		if e.Kind == "pin" {
			k := d.PinKey(d.ByID[e.Ref])
			if Meta(e)["cancel"] == true {
				delete(pinAt, k)
			} else {
				pinAt[k] = i
			}
		}
	}
	for k := range pinAt {
		d.pins = append(d.pins, k)
	}
	sort.Slice(d.pins, func(i, j int) bool { return pinAt[d.pins[i]] > pinAt[d.pins[j]] })
	// Deferrals, like pins: the latest defer event per key counts; a cancel
	// (undefer) ends it.
	d.slotByPath = map[string]string{}
	for _, s := range d.slots {
		d.slotByPath[s.Path] = s.ID
	}
	d.deferrals = map[string]string{}
	for _, e := range evs {
		if e.Kind == "defer" {
			k := d.DeferKey(d.ByID[e.Ref])
			if Meta(e)["cancel"] == true {
				delete(d.deferrals, k)
			} else {
				d.deferrals[k] = e.ID
			}
		}
	}
	d.dismissed = map[string]bool{}
	d.marked = map[string]bool{}
	for id, on := range last {
		if on {
			d.marked[id] = true
			if d.ByID[id].Kind == "ask" {
				d.dismissed[id] = true
			}
		}
	}
	return d, nil
}

// KindOf returns an event's kind, for ids.Table.Resolve.
func (d *Desk) KindOf(id string) string { return d.ByID[id].Kind }

// Display returns an event's display id.
func (d *Desk) Display(id string) string { return d.Table.Display(id, d.ByID[id].Kind) }

// Resolve finds the event a typed token names.
func (d *Desk) Resolve(token string) (store.Event, error) {
	id, err := d.Table.Resolve(token, d.KindOf)
	if err != nil {
		return store.Event{}, err
	}
	return d.ByID[id], nil
}

// SlotText turns the two characters \n into line breaks in a slot text that
// has no real line break: an agent that wrote set next 'a\nb' in a shell
// meant two lines. Text with real line breaks is left as it is.
func SlotText(s string) string {
	if strings.Contains(s, "\n") || !strings.Contains(s, `\n`) {
		return s
	}
	return strings.ReplaceAll(s, `\n`, "\n")
}

// Unread reports whether an event is unread.
func (d *Desk) Unread(id string) bool { return d.unread[id] }

// PinKey is what a pin on e holds on to: a slot, whatever its current text,
// or else the event itself.
func (d *Desk) PinKey(e store.Event) string {
	if IsSlotKind(e.Kind) {
		return "slot:" + e.Path
	}
	return "id:" + e.ID
}

// DeferKey is what a deferral of e holds on to, like a pin: a slot, or the
// key of an item filed with --key, or else the event itself.
func (d *Desk) DeferKey(e store.Event) string {
	if IsSlotKind(e.Kind) {
		return "slot:" + e.Path
	}
	if k := supersedeKey(e); k != "" {
		return "key:" + k
	}
	return "id:" + e.ID
}

// Deferred reports whether e is deferred: listed under its section's
// Deferred until the user undefers it. An agent's update ends it: a newer
// text of the slot, or a newer deliverable of the key, filed after the
// deferral. So does dismissing it (a question or a deliverable) after the
// deferral; taking the dismissal back puts it under Deferred again.
func (d *Desk) Deferred(e store.Event) bool {
	id, ok := d.deferrals[d.DeferKey(e)]
	if !ok {
		return false
	}
	// So does the user's answer: a question answered after it was put off
	// waits for nothing.
	if e.Kind == "ask" && d.answers[e.ID] > id {
		return false
	}
	if (e.Kind == "ask" || e.Kind == "deliverable") && d.readBy[e.ID] > id {
		return false
	}
	newest := e.ID
	switch {
	case IsSlotKind(e.Kind):
		if cur, ok := d.slotByPath[e.Path]; ok {
			newest = cur
		}
	case supersedeKey(e) != "":
		if latest := d.latestKeyed[supersedeKey(e)]; latest != "" {
			newest = latest
		}
	}
	return id > newest
}

// Pinned reports whether e (or its slot) is pinned.
func (d *Desk) Pinned(e store.Event) bool {
	k := d.PinKey(e)
	for _, p := range d.pins {
		if p == k {
			return true
		}
	}
	return false
}

// PinnedItems are the pinned items in scope, most recently pinned first. A
// pinned slot shows its current text, and drops out while cleared.
func (d *Desk) PinnedItems(f Filter) []Item {
	cur := map[string]store.Event{}
	for _, s := range d.slots {
		cur[s.Path] = s
	}
	out := []Item{}
	for _, k := range d.pins {
		var e store.Event
		if path, ok := strings.CutPrefix(k, "slot:"); ok {
			e = cur[path]
		} else {
			e = d.ByID[strings.TrimPrefix(k, "id:")]
		}
		if e.ID == "" || !f.Keep(e) {
			continue
		}
		out = append(out, d.item(e))
	}
	return out
}

// SettledAt is when the user dealt with e: the later of its read mark and,
// for a question, its answer. ok is false when it has neither (unread, or a
// replaced deliverable, read without a mark).
func (d *Desk) SettledAt(e store.Event) (t time.Time, ok bool) {
	t, ok = d.readAt[e.ID]
	if by := d.SupersededBy(e); by != "" {
		if x, found := d.ByID[by]; found && (!ok || Time(x).After(t)) {
			t, ok = Time(x), true
		}
	}
	if a := d.answers[e.ID]; a != "" {
		if ans, found := d.ByID[a]; found && (!ok || Time(ans).After(t)) {
			t, ok = Time(ans), true
		}
	}
	return t, ok
}

// Dismissed reports whether a question has been marked read. It stays open,
// and its agent stays blocked, but it leaves Needs you until marked unread.
func (d *Desk) Dismissed(id string) bool { return d.dismissed[id] }

// IsSlotKind reports whether events of kind k carry a slot name in their path.
func IsSlotKind(k string) bool { return k == "set" || k == "clear" || k == "link" }

// NodeOf is the node an event belongs to: its path, minus the slot name for
// slot events.
func NodeOf(e store.Event) string {
	if IsSlotKind(e.Kind) {
		if i := strings.LastIndex(e.Path, "/"); i >= 0 {
			return e.Path[:i]
		}
	}
	return e.Path
}

// SlotName is the slot of a slot event.
func SlotName(e store.Event) string {
	return e.Path[strings.LastIndex(e.Path, "/")+1:]
}

// Under reports whether path is prefix or below it.
func Under(path, prefix string) bool {
	prefix = strings.Trim(prefix, "/")
	return prefix == "" || path == prefix || strings.HasPrefix(path, prefix+"/")
}

// Filter scopes a view.
type Filter struct {
	Prefix  string
	Host    string
	Session string // a native session id or a Paseo agent id
	All     bool   // show read items and hidden runs
	// Dismissed keeps dismissed questions in Needs you: an agent's own view
	// of what it is still waiting for.
	Dismissed bool
	// Linger keeps these events (full ids) in New and Responses after they
	// are read: the dashboard holds a row the user just read in place for a
	// while, instead of pulling it from under the cursor.
	Linger map[string]bool
	// AnsweredSince keeps the questions answered at or after it in Needs
	// you, as answered (show=hour: what you dealt with in the last hour,
	// answers included). Zero keeps none.
	AnsweredSince time.Time
	// Focus keeps only what is under one of these prefixes (and the desk's
	// own items): the focused project set's. Empty keeps everything.
	Focus []string
	// Deliverables is which deliverables to list: DeliverUnread (the
	// newest of each key, unread), DeliverLatest (the newest of each key,
	// read or not) or DeliverAll (every one, replaced ones too). Empty is
	// DeliverUnread, or DeliverAll with All.
	Deliverables string
}

// The ways to list deliverables (Filter.Deliverables).
const (
	DeliverUnread = "unread"
	DeliverLatest = "latest"
	DeliverAll    = "all"
)

// ValidDeliverables reports whether s is a Filter.Deliverables value.
func ValidDeliverables(s string) bool {
	return s == "" || s == DeliverUnread || s == DeliverLatest || s == DeliverAll
}

func (f Filter) Keep(e store.Event) bool {
	return Under(e.Path, f.Prefix) && (f.Host == "" || e.Host == f.Host) &&
		(f.Session == "" || IsSession(e, f.Session)) && InFocus(e.Path, f.Focus)
}

// IsSession reports whether event e was written by session id, given as its
// native session id or its Paseo agent id.
func IsSession(e store.Event, id string) bool {
	var m struct {
		From struct {
			Session string `json:"session"`
			Paseo   string `json:"paseo"`
		} `json:"from"`
	}
	if json.Unmarshal(e.Meta, &m) != nil {
		return false
	}
	return id != "" && (m.From.Session == id || m.From.Paseo == id)
}

// Meta decodes an event's meta into a map.
func Meta(e store.Event) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(e.Meta, &m)
	return m
}

// MetaString returns one string key of meta, as Meta(e)[key] would. The
// desk and its views ask this several times of every event, so it never
// builds the map: a key that cannot be there is answered at once, and
// otherwise meta is scanned for that key alone.
func MetaString(e store.Event, key string) string {
	if !metaMayHave(e.Meta, key) {
		return ""
	}
	return metaScan(e.Meta, key)
}

// metaValue is one key of meta, decoded (nil when absent), without
// decoding meta when the key cannot be there.
func metaValue(e store.Event, key string) any {
	if !metaMayHave(e.Meta, key) {
		return nil
	}
	return Meta(e)[key]
}

// metaMayHave is false when meta cannot hold key: the quoted key is nowhere
// in it, and nothing in it is \u-escaped (an escaped name could spell the
// key without containing it).
func metaMayHave(meta []byte, key string) bool {
	if len(meta) == 0 {
		return false
	}
	for i := 0; i < len(meta); {
		j := bytes.Index(meta[i:], []byte(key))
		if j < 0 {
			break
		}
		at := i + j
		if at > 0 && meta[at-1] == '"' && at+len(key) < len(meta) && meta[at+len(key)] == '"' {
			return true
		}
		i = at + 1
	}
	return bytes.Contains(meta, []byte(`\u`))
}

// Time parses an event's timestamp.
func Time(e store.Event) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, e.TS)
	return t
}

// Age formats a duration as 45s, 10m, 5h or 3d.
func Age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// Split breaks a path into project, run and the rest.
func Split(path string) (project, run, rest string) {
	parts := strings.SplitN(path, "/", 3)
	project = parts[0]
	if len(parts) > 1 {
		run = parts[1]
	}
	if len(parts) > 2 {
		rest = parts[2]
	}
	return
}

// Item is one row of "Needs you" or "New".
type Item struct {
	Event    store.Event     `json:"event"`
	ID       string          `json:"display_id"`
	Label    string          `json:"label"` // the path below project/run
	Age      string          `json:"age"`
	Question *store.Question `json:"question,omitempty"`
	Unread   bool            `json:"unread"`
	// ReadAt is when the item was marked read (RFC 3339), for sorting by
	// read time; empty while unread, or read without a mark (a replaced
	// deliverable).
	ReadAt string `json:"read_at,omitempty"`
	// Dismissed: an open question marked read, shown only with Filter.All.
	Dismissed bool `json:"dismissed,omitempty"`
	// NoResponse: a message delivered NoResponseAfter ago with no response.
	NoResponse bool `json:"no_response,omitempty"`
	Pinned     bool `json:"pinned,omitempty"`
	// Deferred: listed under its section's Deferred, read or not, until
	// the user undefers or answers it, or its agent updates it; never read
	// by opening.
	Deferred bool `json:"deferred,omitempty"`
	// Response: an agent's response to the user; Asked is what the user
	// asked (or answered), AskedVia is message, answer or chat.
	Response bool   `json:"response,omitempty"`
	Asked    string `json:"asked,omitempty"`
	AskedVia string `json:"asked_via,omitempty"`
	// Re is the display id of the message or answer a response responds
	// to; Root and RootTitle name the item its thread hangs from, if any.
	Re        string `json:"re,omitempty"`
	Root      string `json:"root,omitempty"`
	RootTitle string `json:"root_title,omitempty"`
	// Attachments counts the images and audio files the item carries.
	Attachments int `json:"attachments,omitempty"`
	// SupersededBy: a deliverable, question or done report with a newer one
	// of the same kind and key in its project (--key), by display id.
	// Superseded deliverables leave Deliverables, superseded done reports
	// count as read, and a superseded unanswered question is closed.
	SupersededBy string `json:"superseded_by,omitempty"`
	// Draft: the user has a draft for it on the desk (an answer, a message,
	// a question's picks), which keeps it listed until sent or discarded.
	// Set by the dashboard's server, not by Build.
	Draft bool `json:"draft,omitempty"`
	// Views: how often the dashboard has opened it, on any device, for
	// auto-navigation's order. Set by the dashboard's server.
	Views int `json:"views,omitempty"`
}

// Group is the items of one project and run.
type Group struct {
	Project string `json:"project"`
	Run     string `json:"run"`
	Items   []Item `json:"items"`
}

// Item is e as a list item, with everything the views show about it.
func (d *Desk) Item(e store.Event) Item { return d.item(e) }

func (d *Desk) item(e store.Event) Item {
	_, _, rest := Split(e.Path)
	it := Item{Event: e, ID: d.Display(e.ID), Label: rest, Age: Age(d.Now.Sub(Time(e))), Unread: d.unread[e.ID],
		NoResponse: e.Kind == "reply" && d.NoResponse(e.ID), Pinned: d.Pinned(e), Deferred: d.Deferred(e), Response: IsResponse(e)}
	it.Asked, it.AskedVia = d.Asked(e)
	if t, ok := d.readAt[e.ID]; ok && !it.Unread {
		it.ReadAt = t.UTC().Format(time.RFC3339)
	}
	it.Attachments = len(media.Of(e))
	if by := d.SupersededBy(e); by != "" {
		it.SupersededBy = d.Display(by)
	}
	if it.Response && e.Ref != "" {
		it.Re = d.Display(e.Ref)
		if root, ok := d.Root(e); ok {
			it.Root, it.RootTitle = d.Display(root.ID), ThreadTitle(root)
		}
	}
	return it
}

// group keeps items in order and groups them by project, then run, with
// groups in order of their first item.
func group(items []Item) []Group {
	var out []Group
	idx := map[string]int{}
	for _, it := range items {
		p, r, _ := Split(it.Event.Path)
		k := p + "/" + r
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, Group{Project: p, Run: r})
		}
		out[i].Items = append(out[i].Items, it)
	}
	// Projects stay together: order groups by their project's first group.
	first := map[string]int{}
	for i, g := range out {
		if _, ok := first[g.Project]; !ok {
			first[g.Project] = i
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return first[out[a].Project] < first[out[b].Project] })
	return out
}

// OpenQuestions are the unanswered questions in scope: blocked first, then
// default, oldest first within each. Dismissed ones come only with f.All or
// f.Dismissed.
func (d *Desk) OpenQuestions(f Filter) []Item {
	var out []Item
	for i := range d.Questions {
		q := d.Questions[i]
		if !q.Open() || !f.Keep(q.Event) || (d.dismissed[q.ID] && !f.All && !f.Dismissed && !f.Linger[q.ID] && !d.Deferred(q.Event)) {
			continue
		}
		it := d.item(q.Event)
		it.Question = &q
		it.Dismissed = d.dismissed[q.ID]
		out = append(out, it)
	}
	sort.SliceStable(out, func(a, b int) bool {
		ba, bb := out[a].Event.Level == "blocked", out[b].Event.Level == "blocked"
		if ba != bb {
			return ba
		}
		return out[a].Event.ID < out[b].Event.ID
	})
	return out
}

// QuestionOpen reports whether question id has no answer yet.
func (d *Desk) QuestionOpen(id string) bool {
	for _, q := range d.Questions {
		if q.ID == id {
			return q.Open()
		}
	}
	return false
}

// NeedsYou groups the open questions by project and run, with those
// answered since f.AnsweredSince after them.
func (d *Desk) NeedsYou(f Filter) []Group {
	items := d.OpenQuestions(f)
	for i := range d.Questions {
		q := d.Questions[i]
		if q.AnswerID == "" || q.SupersededBy != "" || !f.Keep(q.Event) {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, q.AnswerTS)
		if f.AnsweredSince.IsZero() || err != nil || at.Before(f.AnsweredSince) {
			continue
		}
		it := d.item(q.Event)
		it.Question = &q
		items = append(items, it)
	}
	return group(items)
}

// New is the unread notices, done reports and changed slots, grouped by
// project then run, oldest first. With f.All it includes read ones; a
// pinned one stays when read, as it does under Pinned.
// Responses and deliverables have sections of their own.
func (d *Desk) New(f Filter) []Group {
	var items []Item
	cur := map[string]bool{}
	for _, s := range d.slots {
		cur[s.ID] = true
	}
	for _, e := range d.Events {
		if !f.Keep(e) {
			continue
		}
		switch {
		case IsResponse(e) || e.Kind == "deliverable":
			continue // in Responses or Deliverables
		case e.Kind == "tell" || e.Kind == "done":
		case e.Kind == "set" && cur[e.ID] && SlotName(e) != "status" && !ForAgents(e):
		default:
			continue
		}
		if !d.unread[e.ID] && !f.All && !f.Linger[e.ID] && !d.Deferred(e) && !d.Pinned(e) {
			continue
		}
		items = append(items, d.item(e))
	}
	return group(items)
}

// ResponseGroups are the agents' unread and pinned responses to the user
// (all of them with f.All), grouped like New. Question responses are left to NeedsYou,
// and deliverables to DeliverableGroups.
func (d *Desk) ResponseGroups(f Filter) []Group {
	var items []Item
	for _, e := range d.Events {
		// A question response is a question: it is listed in Needs you.
		if IsResponse(e) && (e.Kind == "tell" || e.Kind == "done") && f.Keep(e) && (d.unread[e.ID] || f.All || f.Linger[e.ID] || d.Deferred(e) || d.Pinned(e)) {
			items = append(items, d.item(e))
		}
	}
	return group(items)
}

// DeliverableGroups are the unread and pinned deliverables (all of them with f.All),
// grouped like New, responding or not. One superseded by a newer
// deliverable of the same key is left out unless f.All.
func (d *Desk) DeliverableGroups(f Filter) []Group {
	mode := f.Deliverables
	if mode == "" {
		mode = DeliverUnread
		if f.All {
			mode = DeliverAll
		}
	}
	var items []Item
	for _, e := range d.Events {
		if e.Kind != "deliverable" || !f.Keep(e) {
			continue
		}
		if !f.Linger[e.ID] {
			if mode == DeliverUnread && !d.unread[e.ID] && !d.Deferred(e) && !d.Pinned(e) {
				continue
			}
			if mode != DeliverAll && d.SupersededBy(e) != "" {
				continue
			}
		}
		items = append(items, d.item(e))
	}
	return group(items)
}

// DeliverableCount is how many deliverables f keeps, read, unread or
// replaced: whether the Deliverables section has anything to switch to.
func (d *Desk) DeliverableCount(f Filter) int {
	n := 0
	for _, e := range d.Events {
		if e.Kind == "deliverable" && f.Keep(e) {
			n++
		}
	}
	return n
}

// supersedeKey is what a newer item supersedes e by: its project, kind and
// meta.key, for the kinds filed with --key (deliverable, ask and done), or
// "" when e has no key. Matching is per project, never per node: each run
// of a recurring job may join a new node.
func supersedeKey(e store.Event) string {
	if !supersedeKind(e.Kind) {
		return ""
	}
	k := MetaString(e, "key")
	if k == "" {
		return ""
	}
	p, _, _ := Split(e.Path)
	return p + "\x00" + e.Kind + "\x00" + k
}

// KeyOf is e's meta.key when e is a kind that a newer item of the same key
// supersedes, else "".
func KeyOf(e store.Event) string {
	if supersedeKey(e) == "" {
		return ""
	}
	return MetaString(e, "key")
}

// ReplacesOf are the ids a deliverable, question or done report e names
// with --replaces (meta.replaces): items of its kind it supersedes.
func ReplacesOf(e store.Event) []string {
	if supersedeKind(e.Kind) {
		if xs, ok := metaValue(e, "replaces").([]any); ok {
			out := make([]string, 0, len(xs))
			for _, x := range xs {
				if s, ok := x.(string); ok && s != "" {
					out = append(out, s)
				}
			}
			return out
		}
	}
	return nil
}

func supersedeKind(kind string) bool {
	return kind == "deliverable" || kind == "ask" || kind == "done"
}

// indexReplaces records e's --replaces: each older item of e's kind it
// names is superseded by e, unless a newer item names it too.
func (d *Desk) indexReplaces(e store.Event) {
	for _, id := range ReplacesOf(e) {
		if x, ok := d.ByID[id]; ok && x.Kind == e.Kind && x.ID < e.ID {
			d.replacedBy[id] = e.ID
			d.replacing[e.ID] = true
		}
	}
}

// SupersededBy is the id of the item that superseded e, else "": the
// newest item with e's key in its project when that is not e, or else the
// newest one that named e with --replaces. An answered question is never
// superseded: it keeps its answer.
func (d *Desk) SupersededBy(e store.Event) string {
	if e.Kind == "ask" && d.answers[e.ID] != "" {
		return ""
	}
	if k := supersedeKey(e); k != "" {
		if by := d.latestKeyed[k]; by != "" && by != e.ID {
			return by
		}
	}
	return d.replacedBy[e.ID]
}

// Replaced are the items e superseded, by key or by --replaces, oldest
// first.
func (d *Desk) Replaced(e store.Event) []string {
	k := supersedeKey(e)
	if (k == "" || d.latestKeyed[k] != e.ID) && !d.replacing[e.ID] {
		return nil
	}
	var out []string
	for _, x := range d.Events {
		if x.ID != e.ID && x.Kind == e.Kind && d.SupersededBy(x) == e.ID {
			out = append(out, x.ID)
		}
	}
	return out
}

// Retires are the items a new item e would supersede: those of its key in
// its project that are current now (the newest, if not already replaced;
// for questions, unanswered).
func (d *Desk) Retires(e store.Event) []string {
	k := supersedeKey(e)
	if k == "" {
		return nil
	}
	var out []string
	for _, x := range d.Events {
		if x.ID != e.ID && supersedeKey(x) == k && d.SupersededBy(x) == "" &&
			!(x.Kind == "ask" && d.answers[x.ID] != "") {
			out = append(out, x.ID)
		}
	}
	return out
}

// Slot is the current content of one slot.
type Slot struct {
	Name   string      `json:"name"`
	Event  store.Event `json:"event"`
	ID     string      `json:"display_id"`
	Unread bool        `json:"unread"`
	File   string      `json:"file,omitempty"` // for link slots
	Lines  int         `json:"lines,omitempty"`
}

// Slots are the current set and link events of every slot (cleared slots
// are left out).
func (d *Desk) Slots() []store.Event { return d.slots }

// ForAgents reports whether a slot was written for agents only (set --for
// agents): run state an agent keeps for itself, never unread or notified,
// and listed apart from the slots the user reads.
func ForAgents(e store.Event) bool { return MetaString(e, "audience") == "agents" }

// Node is a project, run or agent in the tree.
type Node struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Depth    int     `json:"depth"` // 1 project, 2 run, 3+ agent
	State    string  `json:"state"`
	Age      string  `json:"age"` // since the last event beneath
	Open     int     `json:"open_questions"`
	Blocked  int     `json:"blocked"`
	UnreadN  int     `json:"unread"`
	Host     string  `json:"host,omitempty"`  // when not this machine
	Paseo    string  `json:"paseo,omitempty"` // its Paseo agent, on this machine
	Slots    []Slot  `json:"slots,omitempty"`
	Notes    []Slot  `json:"notes,omitempty"` // slots for agents only
	Tasks    []Task  `json:"tasks,omitempty"` // filed at this node
	Children []*Node `json:"children,omitempty"`
	Hidden   bool    `json:"-"`

	last     time.Time
	finished bool // this agent node has a done after its latest join
	joined   bool
	paseo    string // the Paseo agent of its latest join, on this machine
	// The Paseo agent of its latest join on any machine, and that machine.
	holder, holderHost string
}

// HeldNode is a node whose work is not finished, with the Paseo agent that
// holds it (on any machine).
type HeldNode struct {
	Path  string
	Paseo string
	Host  string
	State string
	Last  time.Time // of the last event beneath
}

// HeldNodes lists the unfinished nodes a Paseo agent holds, the one with
// the newest event first.
func (d *Desk) HeldNodes() []HeldNode {
	var out []HeldNode
	var walk func(ns []*Node)
	walk = func(ns []*Node) {
		for _, n := range ns {
			if n.holder != "" && n.State != Finished && !Under(n.Path, SystemPrefix) {
				out = append(out, HeldNode{Path: n.Path, Paseo: n.holder, Host: n.holderHost, State: n.State, Last: n.last})
			}
			walk(n.Children)
		}
	}
	walk(d.Tree(Filter{}))
	sort.SliceStable(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	return out
}

// Status is the node's status slot text, if any.
func (n *Node) Status() string {
	for _, s := range n.Slots {
		if s.Name == "status" {
			return s.Event.Body
		}
	}
	return ""
}

// Tree builds the Runs view for the filter.
func (d *Desk) Tree(f Filter) []*Node {
	root := &Node{}
	nodes := map[string]*Node{"": root}
	var get func(path string) *Node
	get = func(path string) *Node {
		if n, ok := nodes[path]; ok {
			return n
		}
		parent := ""
		name := path
		if i := strings.LastIndex(path, "/"); i >= 0 {
			parent, name = path[:i], path[i+1:]
		}
		p := get(parent)
		n := &Node{Name: name, Path: path, Depth: p.Depth + 1}
		p.Children = append(p.Children, n)
		nodes[path] = n
		return n
	}

	scope := Filter{Prefix: f.Prefix, Host: f.Host, Focus: f.Focus}
	lastJoin := map[string]string{}
	joiner := map[string]string{} // node -> session of its latest join
	hosts := map[string]string{}
	for _, e := range d.Events {
		if !scope.Keep(e) || IsMark(e.Kind) {
			continue
		}
		node := NodeOf(e)
		n := get(node)
		t := Time(e)
		for m := n; m != nil && m != root; m = nodes[parentOf(m.Path)] {
			if t.After(m.last) {
				m.last = t
			}
		}
		hosts[node] = e.Host
		switch e.Kind {
		case "join":
			lastJoin[node] = e.ID
			joiner[node] = sessionOf(e)
			n.joined = true
			n.finished = false
			n.holder, n.holderHost = paseoOf(e), e.Host
			n.paseo = ""
			if e.Host == d.Host {
				n.paseo = n.holder
			}
		case "leave":
			// The session that held the node works elsewhere now: its
			// Paseo agent no longer speaks for this node's state.
			if sessionOf(e) == joiner[node] {
				n.paseo, n.holder = "", ""
			}
		case "done":
			if e.ID > lastJoin[node] {
				n.finished = true
			}
		}
	}
	for _, s := range d.slots {
		if !scope.Keep(s) {
			continue
		}
		n := get(NodeOf(s))
		sl := Slot{Name: SlotName(s), Event: s, ID: d.Display(s.ID), Unread: d.unread[s.ID]}
		if s.Kind == "link" {
			sl.File = MetaString(s, "file")
		}
		if ForAgents(s) {
			sl.Lines = strings.Count(s.Body, "\n") + 1
			n.Notes = append(n.Notes, sl)
			continue
		}
		n.Slots = append(n.Slots, sl)
	}
	for _, t := range d.Tasks(scope) {
		n := get(t.Event.Path)
		n.Tasks = append(n.Tasks, t)
	}
	// A dismissed question no longer asks for attention, but its agent is
	// still blocked on it.
	// The counts follow the session filter too; the shape of the tree does
	// not, so the session's place in it stays visible.
	counted := Filter{Prefix: f.Prefix, Host: f.Host, Session: f.Session, Focus: f.Focus}
	for _, q := range d.Questions {
		if !q.Open() || !counted.Keep(q.Event) {
			continue
		}
		// A dismissed question stays open but no longer needs the user:
		// it counts nowhere, as it shows nowhere but Show all. A deferred
		// one is listed, under Deferred, but counts nowhere either.
		if d.dismissed[q.ID] || d.Deferred(q.Event) {
			continue
		}
		for m := get(q.Event.Path); m != nil && m != root; m = nodes[parentOf(m.Path)] {
			m.Open++
			if q.Event.Level == "blocked" {
				m.Blocked++
			}
		}
	}
	for id := range d.unread {
		e := d.ByID[id]
		if !counted.Keep(e) || d.Deferred(e) {
			continue
		}
		for m := get(NodeOf(e)); m != nil && m != root; m = nodes[parentOf(m.Path)] {
			m.UnreadN++
		}
	}
	for path, h := range hosts {
		if h != d.Host {
			nodes[path].Host = h
		}
	}

	var finish func(n *Node)
	finish = func(n *Node) {
		for _, c := range n.Children {
			finish(c)
		}
		if n != root {
			d.settle(n, f)
		}
		sortSlots(n.Slots)
		sortSlots(n.Notes)
		sortNodes(n.Children)
	}
	finish(root)
	return root.Children
}

func anyChild(n *Node, state string) bool {
	for _, c := range n.Children {
		if c.State == state {
			return true
		}
	}
	return false
}

// sessionOf is the agent session in an event's meta.from, if any.
func sessionOf(e store.Event) string {
	var m struct {
		From struct {
			Session string `json:"session"`
		} `json:"from"`
	}
	_ = json.Unmarshal(e.Meta, &m)
	return m.From.Session
}

// paseoOf is the Paseo agent id in a join's meta.from, if any.
func paseoOf(e store.Event) string {
	var m struct {
		From struct {
			Paseo string `json:"paseo"`
		} `json:"from"`
	}
	_ = json.Unmarshal(e.Meta, &m)
	return m.From.Paseo
}

func parentOf(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[:i]
	}
	return ""
}

// settle computes a node's state and visibility once its children are done.
func (d *Desk) settle(n *Node, f Filter) {
	age := d.Now.Sub(n.last)
	n.Age = Age(age)
	live := Active
	if age > QuietAfter {
		live = Quiet
	}
	n.Paseo = n.paseo
	if s, ok := d.Live[n.paseo]; ok && n.paseo != "" {
		switch s {
		case "running":
			// Still working, even after a done report: a coordinator
			// may report a milestone with done and carry on.
			live, n.finished = Active, false
		case "archived":
			n.finished = true
		default:
			live = Quiet
		}
	}
	switch {
	case n.Blocked > 0:
		n.State = Waiting
	case n.Depth == 2:
		// A run is finished when its root coordinators are.
		roots, done := 0, 0
		for _, c := range n.Children {
			if c.joined || c.finished {
				roots++
				if c.finished {
					done++
				}
			}
		}
		switch {
		case roots > 0 && roots == done:
			n.State = Finished
		case anyChild(n, Active):
			n.State = Active
		case len(n.Children) > 0 && !anyChild(n, Waiting):
			// Its agents say whether it is working, not its age.
			n.State = Quiet
		default:
			n.State = live
		}
	case n.Depth >= 3 && n.finished:
		n.State = Finished
	case n.Depth == 1 && len(n.Children) > 0:
		// The most urgent state of its runs, with that run's age; among
		// runs in the same state, the most recent.
		var pick *Node
		for _, c := range n.Children {
			if pick == nil || stateRank(c.State) < stateRank(pick.State) ||
				(stateRank(c.State) == stateRank(pick.State) && c.last.After(pick.last)) {
				pick = c
			}
		}
		n.State, n.Age = pick.State, pick.Age
	default:
		n.State = live
		if n.State == Quiet && anyChild(n, Active) {
			n.State = Active // a subagent is working
		}
	}

	// Read slots are hidden; status shows while the node is live.
	if !f.All {
		var keep []Slot
		for _, s := range n.Slots {
			if s.Unread || (s.Name == "status" && n.State != Finished) {
				keep = append(keep, s)
			}
		}
		n.Slots = keep
	}
	if n.Depth == 2 && !f.All && n.State == Finished && n.Open == 0 && n.UnreadN == 0 {
		n.Hidden = true
	}
	if n.Depth == 1 && !f.All {
		n.Hidden = true
		for _, c := range n.Children {
			if !c.Hidden {
				n.Hidden = false
			}
		}
	}
}

func sortSlots(s []Slot) {
	order := map[string]int{"status": 0, "next": 1, "done": 2, "velocity": 3, "findings": 4, "artifacts": 5}
	sort.SliceStable(s, func(a, b int) bool {
		oa, ok := order[s[a].Name]
		if !ok {
			oa = 10
		}
		ob, ok := order[s[b].Name]
		if !ok {
			ob = 10
		}
		if oa != ob {
			return oa < ob
		}
		return s[a].Name < s[b].Name
	})
}

// sortNodes orders siblings: waiting on you, then unread, then active by
// recency, then quiet, then finished.
func sortNodes(ns []*Node) {
	rank := func(n *Node) int {
		switch {
		case n.State == Waiting:
			return 0
		case n.UnreadN > 0 || n.Open > 0:
			return 1
		}
		return 1 + stateRank(n.State)
	}
	sort.SliceStable(ns, func(a, b int) bool {
		ra, rb := rank(ns[a]), rank(ns[b])
		if ra != rb {
			return ra < rb
		}
		return ns[a].last.After(ns[b].last)
	})
}

// Visible drops hidden nodes, recursively.
func Visible(ns []*Node) []*Node {
	var out []*Node
	for _, n := range ns {
		if n.Hidden {
			continue
		}
		n.Children = Visible(n.Children)
		out = append(out, n)
	}
	return out
}

// Find returns the node at path in a tree, or nil.
func Find(ns []*Node, path string) *Node {
	for _, n := range ns {
		if n.Path == path {
			return n
		}
		if Under(path, n.Path) {
			return Find(n.Children, path)
		}
	}
	return nil
}

// Attention reports whether anything beneath the node needs the user.
func (n *Node) Attention() bool { return n.Open > 0 || n.UnreadN > 0 }
