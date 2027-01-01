package desk

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/store"
)

// Task states. A deferred task waits for quota to spare; launching it starts
// an agent on it, and the quota nudge counts it. A later task is deferred for
// any other reason ("Defer" on the dashboard): it waits for someone to reopen,
// start or launch it, and the nudge and `launch --deferred` leave it alone.
const (
	TaskOpen     = "open"
	TaskLater    = "later"
	TaskDeferred = "deferred"
	TaskStarted  = "started"
	TaskDone     = "done"
	TaskDropped  = "dropped"
)

// TaskStates are the states a taskstate event may set.
var TaskStates = []string{TaskOpen, TaskLater, TaskDeferred, TaskStarted, TaskDone, TaskDropped}

// StateLabel is how a state reads to people: later is "deferred", and
// deferred is "deferred for quota".
func StateLabel(s string) string {
	switch s {
	case TaskLater:
		return "deferred"
	case TaskDeferred:
		return "deferred for quota"
	}
	return s
}

// TaskTypes are the kinds of task, the first the default: what the
// checklist item is, so the Tasks page can filter bugs from features.
var TaskTypes = []string{"task", "bug", "feature", "idea", "chore"}

// ValidTaskType reports whether t is one of TaskTypes.
func ValidTaskType(t string) bool {
	for _, x := range TaskTypes {
		if x == t {
			return true
		}
	}
	return false
}

// TaskMeta is what a task event carries besides its title and brief.
type TaskMeta struct {
	// Type is one of TaskTypes; empty is a plain task.
	Type string `json:"type,omitempty"`
	// Parent is the full id of the task this one is a step of.
	Parent   string `json:"parent,omitempty"`
	Deferred bool   `json:"deferred,omitempty"` // filed deferred for quota
	Later    bool   `json:"later,omitempty"`    // filed deferred, not for quota
	Size     string `json:"size,omitempty"`     // S, M or L
	Profile  string `json:"profile,omitempty"`  // what to launch it with, for launch_command
	Priority int    `json:"priority,omitempty"`
	Cwd      string `json:"cwd,omitempty"`
	// Tags are free labels beside the fixed Type ("ui", "phone"), from
	// NormTags; a taskstate event with meta.tags replaces them.
	Tags []string `json:"tags,omitempty"`
	// Untitled marks a task the user filed without a title: its title is
	// the brief's first line until an agent names it (task title), which a
	// taskstate event with meta.title does, clearing this.
	Untitled bool `json:"untitled,omitempty"`
}

// MaxTags is how many tags a task may carry.
const MaxTags = 12

// NormTags cleans tags as typed ("#UI", "phone, sync"): split on commas
// and spaces, lowercased, without a leading #, each once, in order. A tag
// is a letter or digit, then up to 31 of letters, digits and . _ / -.
func NormTags(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, chunk := range in {
		for _, t := range strings.FieldsFunc(chunk, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
			t = strings.ToLower(strings.TrimPrefix(t, "#"))
			if t == "" || seen[t] {
				continue
			}
			if !validTag(t) {
				return nil, fmt.Errorf("tag %q: a letter or digit, then letters, digits, . _ / or - (at most 32)", t)
			}
			seen[t] = true
			out = append(out, t)
		}
	}
	if len(out) > MaxTags {
		return nil, fmt.Errorf("at most %d tags", MaxTags)
	}
	return out, nil
}

func validTag(t string) bool {
	if len(t) > 32 {
		return false
	}
	for i, r := range t {
		alnum := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || !strings.ContainsRune("._/-", r)) {
			return false
		}
	}
	return true
}

// Task is a task with its current state.
type Task struct {
	Event   store.Event `json:"event"`
	ID      string      `json:"display_id"`
	State   string      `json:"state"`
	Agent   string      `json:"agent,omitempty"` // what launch_command printed
	Note    string      `json:"note,omitempty"`
	Updated string      `json:"updated"`
	// ParentID is the parent task's display id, when it has one.
	ParentID string `json:"parent_display,omitempty"`
	// Stale says why a started task may no longer be worked on (shown as
	// "stale?"): its agent has finished, or nothing touched it for a day.
	Stale string `json:"stale,omitempty"`
	// Paused is until when the agent that started it is paused, in place of
	// being stale for having gone untouched.
	Paused string `json:"paused,omitempty"`
	TaskMeta
}

// StaleAfter is how long a started task goes untouched (no state change,
// message or response about it) before it is marked stale?.
const StaleAfter = 24 * time.Hour

// fromIDs reads the session and the Paseo agent an event came from.
func fromIDs(e store.Event) (session, paseo string) {
	var m struct {
		From struct {
			Session string `json:"session"`
			Paseo   string `json:"paseo"`
		} `json:"from"`
	}
	_ = json.Unmarshal(e.Meta, &m)
	return m.From.Session, m.From.Paseo
}

// staleWhy is why the started task t may no longer be worked on, or "".
// touched is when anything last happened about it; heldAtStart says the
// agent that started it held the task's node then, and holds whether it
// holds it still.
func (d *Desk) staleWhy(t *Task, touched time.Time, heldAtStart, holds bool) string {
	if t.State != TaskStarted {
		return ""
	}
	// What started it: paseo:<id> from task start, or the bare id a
	// launch_command printed.
	if s := d.Live[strings.TrimPrefix(t.Agent, "paseo:")]; t.Agent != "" && (s == "archived" || s == "closed") {
		return "its agent is " + s
	}
	if heldAtStart && !holds {
		return "its agent no longer holds this node"
	}
	if idle := d.Now.Sub(touched); idle > StaleAfter {
		if d.Paused != nil && t.Agent != "" {
			if t.Paused = d.Paused(strings.TrimPrefix(t.Agent, "paseo:")); t.Paused != "" {
				return ""
			}
		}
		return "untouched for " + Age(idle)
	}
	return ""
}

// Kind is the task's type, task when none was given.
func (t Task) Kind() string {
	if t.Type == "" {
		return "task"
	}
	return t.Type
}

// Active reports whether the task still needs doing.
func (t Task) Active() bool { return t.State != TaskDone && t.State != TaskDropped }

func taskRank(s string) int {
	switch s {
	case TaskStarted:
		return 0
	case TaskOpen:
		return 1
	case TaskLater:
		return 2
	case TaskDeferred:
		return 3
	case TaskDone:
		return 4
	}
	return 5
}

// filedState is the state a task was filed in.
func filedState(m TaskMeta) string {
	switch {
	case m.Deferred:
		return TaskDeferred
	case m.Later:
		return TaskLater
	}
	return TaskOpen
}

// FiledState is the state the task event e was filed in.
func FiledState(e store.Event) string {
	var m TaskMeta
	_ = json.Unmarshal(e.Meta, &m)
	return filedState(m)
}

// Tasks are the tasks the filter keeps, in working order: started, open,
// later, deferred, then finished; by priority (1 first), then oldest first.
func (d *Desk) Tasks(f Filter) []Task {
	byID := map[string]*Task{}
	var order []string
	// For the stale? mark: who holds each node (the session of its latest
	// join, until it leaves), whether a started task's agent held its node
	// when it started it, and when anything last happened about each task:
	// an event about it, or about an event about it (a response to a
	// message on it).
	holder := map[string][2]string{}
	heldAtStart := map[string][2]string{}
	touched := map[string]string{}
	about := map[string]string{}
	for _, e := range d.Events {
		if task, ok := about[e.Ref]; ok && e.Ref != "" {
			about[e.ID] = task
			touched[task] = e.TS
		} else if _, ok := byID[e.Ref]; ok {
			about[e.ID] = e.Ref
			touched[e.Ref] = e.TS
		}
		switch e.Kind {
		case "join":
			sess, paseo := fromIDs(e)
			holder[e.Path] = [2]string{sess, paseo}
		case "leave":
			if sess, _ := fromIDs(e); holder[e.Path][0] == sess {
				delete(holder, e.Path)
			}
		}
		switch e.Kind {
		case "task":
			if !f.Keep(e) {
				continue
			}
			t := &Task{Event: e, ID: d.Display(e.ID), State: TaskOpen, Updated: e.TS}
			_ = json.Unmarshal(e.Meta, &t.TaskMeta)
			t.State = filedState(t.TaskMeta)
			byID[e.ID] = t
			order = append(order, e.ID)
		case "taskstate":
			t, ok := byID[e.Ref]
			if !ok {
				continue
			}
			var tagged struct {
				Tags *[]string `json:"tags"`
			}
			_ = json.Unmarshal(e.Meta, &tagged)
			titled := MetaString(e, "title") != "" // Load put the title on the task
			if tagged.Tags != nil {
				t.Tags = *tagged.Tags
			}
			if titled {
				t.Untitled = false
			}
			if (tagged.Tags != nil || titled) && MetaString(e, "state") == "" && e.Body == "" {
				t.Updated = e.TS // only the tags or the title changed: the note stays
				continue
			}
			if s := MetaString(e, "state"); s != "" {
				t.State = s
				delete(heldAtStart, e.Ref)
				if sess, paseo := fromIDs(e); s == TaskStarted && sess != "" {
					if h := holder[t.Event.Path]; h[0] == sess || (paseo != "" && h[1] == paseo) {
						heldAtStart[e.Ref] = h
					}
				}
			}
			if a := MetaString(e, "agent"); a != "" {
				t.Agent = a
			}
			t.Note = e.Body
			t.Updated = e.TS
		}
	}
	out := make([]Task, 0, len(order))
	for _, id := range order {
		t := byID[id]
		if _, ok := d.ByID[t.Parent]; ok { // gone when it alone was deleted
			t.ParentID = d.Display(t.Parent)
		}
		last := t.Event.TS
		if touched[id] > last {
			last = touched[id]
		}
		ts, _ := time.Parse(time.RFC3339Nano, last)
		h, held := heldAtStart[id]
		now := holder[t.Event.Path]
		t.Stale = d.staleWhy(t, ts, held, now == h || (h[1] != "" && now[1] == h[1]))
		out = append(out, *t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if taskRank(a.State) != taskRank(b.State) {
			return taskRank(a.State) < taskRank(b.State)
		}
		pa, pb := a.Priority, b.Priority
		if pa == 0 {
			pa = 2
		}
		if pb == 0 {
			pb = 2
		}
		if pa != pb {
			return pa < pb
		}
		return a.Event.ID < b.Event.ID
	})
	return out
}
