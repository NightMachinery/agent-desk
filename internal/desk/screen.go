package desk

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/NightMachinery/agent-desk/internal/store"
)

// The screen lock: one per machine, taken by an agent before it drives the
// GUI, so the user knows to keep off the keyboard. Its events live at
// ScreenPath(host), outside every project, so any agent session can take
// it, a worker as well as a coordinator.
//
// A `screen` event (meta.action) grants it (meta.until, meta.reason,
// meta.by "auto" or "user", meta.request: the question that asked for it),
// releases it, or denies a request. An agent that cannot have it at once
// files a question there with meta.screen; the question is the request.
//
// The user's approval never takes the screen from an agent that holds it:
// it queues the request (action "queue", meta.for: how long it may hold
// it), and the first queued request is granted when the hold ends, by its
// release or its time, before any unapproved one. A later screen event
// naming the request (its grant, a denial, or "unqueue" when its agent
// withdraws, or the user cancels) takes it off the queue.
//
// An approval for a later time (Approve at…) is a "schedule" event with
// meta.at, an action older binaries skip (they only see the request
// answered, so they never grant it early): until then the request is
// scheduled (ScreenState.Scheduled),
// holds no place and is never granted unasked; at that time it joins the
// queue, and is granted as soon as the screen is free.

// ScreenPath is where host's screen events and requests live.
func ScreenPath(host string) string { return "_desk/screen/" + host }

// ScreenHold is a standing grant.
type ScreenHold struct {
	Event   store.Event `json:"event"` // the grant
	Session string      `json:"session"`
	Reason  string      `json:"reason"`
	Until   time.Time   `json:"until"`
	By      string      `json:"by"` // auto or user
}

// ScreenQueued is a request the user approved while another agent held the
// screen: it is granted next.
type ScreenQueued struct {
	Event   store.Event   `json:"event"` // the queue event
	Request string        `json:"request"`
	Session string        `json:"session"`
	Reason  string        `json:"reason"`
	For     time.Duration `json:"for"`
	// At: approved for this time (zero: approved for as soon as it is free).
	At time.Time `json:"at,omitempty"`
}

// ScreenState is a machine's screen: who holds it, and who asks for it.
type ScreenState struct {
	Host     string         `json:"host"`
	Hold     *ScreenHold    `json:"hold,omitempty"`
	Queued   []ScreenQueued `json:"queued,omitempty"`   // approved, granted in this order once the hold ends
	// Scheduled are approved for a later time, soonest first.
	Scheduled []ScreenQueued `json:"scheduled,omitempty"`
	Requests []store.Event  `json:"requests,omitempty"` // open requests, oldest first
	// Lapsed are open requests past ScreenRequestLife: they hold no place,
	// and the next take or sweep withdraws them.
	Lapsed  []store.Event `json:"-"`
	granted map[string]bool
}

// ScreenRequestLife is how long an unanswered request for the screen keeps
// its place. An agent asks for the screen to drive it soon, and one that has
// moved on or ended never withdraws its request; without a limit, that
// request would keep every later one from the grant the user's absence
// allows. A `take --wait` whose --timeout is longer keeps it that long
// (meta.screen.wait).
const ScreenRequestLife = 2 * time.Hour

// screenRequestLapsed reports whether request q has outlived its place at now.
func screenRequestLapsed(q store.Event, now time.Time) bool {
	life := ScreenRequestLife
	if sm, ok := Meta(q)["screen"].(map[string]any); ok {
		if w, err := time.ParseDuration(fmt.Sprint(sm["wait"])); err == nil && w > life {
			life = w
		}
	}
	return !now.Before(Time(q).Add(life))
}

type screenMeta struct {
	Action  string `json:"action"`
	Until   string `json:"until"`
	Reason  string `json:"reason"`
	By      string `json:"by"`
	Request string `json:"request"`
	Holder  string `json:"holder"` // the session it is granted (or queued) to
	For     string `json:"for"`    // queue: how long it may hold the screen
	At      string `json:"at"`     // schedule: approved for this time
}

// Screen is host's screen now. A grant past its time no longer holds.
func (d *Desk) Screen(host string) ScreenState {
	st := ScreenState{Host: host, granted: map[string]bool{}}
	path := ScreenPath(host)
	for _, e := range d.Events {
		if e.Kind != "screen" || e.Path != path {
			continue
		}
		var m screenMeta
		_ = json.Unmarshal(e.Meta, &m)
		if m.Request != "" {
			st.granted[m.Request] = true // granted, queued or denied: no longer asking
			if m.Action != "queue" && m.Action != "schedule" {
				st.unqueue(func(x ScreenQueued) bool { return x.Request == m.Request })
			}
		}
		switch m.Action {
		case "grant":
			until, _ := time.Parse(time.RFC3339, m.Until)
			st.Hold = &ScreenHold{Event: e, Session: m.Holder, Reason: m.Reason, Until: until, By: m.By}
			st.unqueue(func(x ScreenQueued) bool { return x.Session == m.Holder })
		case "release":
			st.Hold = nil
		case "queue", "schedule":
			hold, _ := time.ParseDuration(m.For)
			x := ScreenQueued{Event: e, Request: m.Request, Session: m.Holder, Reason: m.Reason, For: hold}
			if at, err := time.Parse(time.RFC3339, m.At); err == nil {
				x.At = at
				st.Scheduled = append(st.Scheduled, x)
			} else {
				st.Queued = append(st.Queued, x)
			}
		}
	}
	if st.Hold != nil && !d.Now.Before(st.Hold.Until) {
		st.Hold = nil
	}
	// Approvals whose time has come join the queue, soonest first.
	sort.SliceStable(st.Scheduled, func(i, j int) bool { return st.Scheduled[i].At.Before(st.Scheduled[j].At) })
	for len(st.Scheduled) > 0 && !d.Now.Before(st.Scheduled[0].At) {
		st.Queued, st.Scheduled = append(st.Queued, st.Scheduled[0]), st.Scheduled[1:]
	}
	// A queued request lapses with its request (its agent may be long
	// gone); one approved for a later time, that long after its time.
	st.Queued = unqueue(st.Queued, func(x ScreenQueued) bool {
		q, ok := d.ByID[x.Request]
		return !ok || (screenRequestLapsed(q, d.Now) && (x.At.IsZero() || !d.Now.Before(x.At.Add(ScreenRequestLife))))
	})
	for _, q := range d.Questions {
		if q.Path == path && q.Open() && !st.granted[q.ID] && !d.dismissed[q.ID] {
			if screenRequestLapsed(q.Event, d.Now) {
				st.Lapsed = append(st.Lapsed, q.Event)
			} else {
				st.Requests = append(st.Requests, q.Event)
			}
		}
	}
	return st
}

// unqueue drops the queued and scheduled approvals drop matches.
func (s *ScreenState) unqueue(drop func(ScreenQueued) bool) {
	s.Queued = unqueue(s.Queued, drop)
	s.Scheduled = unqueue(s.Scheduled, drop)
}

// ScheduledFor is session's approval for a later time, if it has one.
func (s ScreenState) ScheduledFor(session string) (ScreenQueued, bool) {
	for _, x := range s.Scheduled {
		if session != "" && x.Session == session {
			return x, true
		}
	}
	return ScreenQueued{}, false
}

// unqueue is queue without the entries drop matches.
func unqueue(queue []ScreenQueued, drop func(ScreenQueued) bool) []ScreenQueued {
	out := queue[:0:0]
	for _, x := range queue {
		if !drop(x) {
			out = append(out, x)
		}
	}
	return out
}

// QueuedFor is session's place on the queue, if it has one.
func (s ScreenState) QueuedFor(session string) (ScreenQueued, bool) {
	for _, x := range s.Queued {
		if session != "" && x.Session == session {
			return x, true
		}
	}
	return ScreenQueued{}, false
}

// Request is the open request of session, if any.
func (s ScreenState) Request(session string) (store.Event, bool) {
	for _, q := range s.Requests {
		if sessionOfEvent(q) == session {
			return q, true
		}
	}
	return store.Event{}, false
}

// Holder reports whether session holds the screen.
func (s ScreenState) Holder(session string) bool {
	return s.Hold != nil && session != "" && s.Hold.Session == session
}

// Screens is every machine's screen that is held or asked for.
func (d *Desk) Screens() []ScreenState {
	seen := map[string]bool{}
	var out []ScreenState
	for _, e := range d.Events {
		if (e.Kind != "screen" && e.Kind != "ask") || len(e.Path) <= len("_desk/screen/") || e.Path[:len("_desk/screen/")] != "_desk/screen/" {
			continue
		}
		host := e.Path[len("_desk/screen/"):]
		if seen[host] {
			continue
		}
		seen[host] = true
		if s := d.Screen(host); s.Hold != nil || len(s.Requests) > 0 || len(s.Queued) > 0 || len(s.Scheduled) > 0 {
			out = append(out, s)
		}
	}
	return out
}

func sessionOfEvent(e store.Event) string {
	var m struct {
		From struct {
			Session string `json:"session"`
		} `json:"from"`
	}
	_ = json.Unmarshal(e.Meta, &m)
	return m.From.Session
}

// ScreenGrace is how long after an agent's hold runs out the machine's
// input is still taken to be the agent's: it may still be clicking as its
// time ends. After the agent releases the screen, input is the user's at
// once.
const ScreenGrace = 2 * time.Minute

// ScreenUserLast is for input seen at t on host's screen: if t falls while
// an agent held the screen (from a grant to its release or expiry, plus
// ScreenGrace when it ran out; back-to-back holds count as one), the input was the agent's,
// and userLast is when the user last touched the machine before that hold.
// An automatic grant records it (meta.away_since); an older one without it
// was given after at least idle of absence; a grant by the user is taken as
// the user's last touch.
func (d *Desk) ScreenUserLast(host string, t time.Time, idle time.Duration) (userLast time.Time, ok bool) {
	type window struct {
		start, end, user time.Time
		released         bool
	}
	var ws []window
	path := ScreenPath(host)
	grace := func(w window) time.Duration {
		if w.released {
			return 0
		}
		return ScreenGrace
	}
	for _, e := range d.Events {
		if e.Kind != "screen" || e.Path != path {
			continue
		}
		var m struct {
			screenMeta
			AwaySince string `json:"away_since"`
		}
		_ = json.Unmarshal(e.Meta, &m)
		at := Time(e)
		switch m.Action {
		case "grant":
			until, err := time.Parse(time.RFC3339, m.Until)
			if err != nil {
				continue
			}
			if n := len(ws); n > 0 && !at.After(ws[n-1].end.Add(grace(ws[n-1]))) {
				ws[n-1].end, ws[n-1].released = until, false // renewed, or handed on: one stretch of agent input
				continue
			}
			user := at
			if m.By == "auto" {
				user = at.Add(-idle)
				if s, err := time.Parse(time.RFC3339, m.AwaySince); err == nil {
					user = s
				}
			}
			ws = append(ws, window{start: at, end: until, user: user})
		case "release":
			if n := len(ws); n > 0 && at.Before(ws[n-1].end) {
				ws[n-1].end, ws[n-1].released = at, true
			}
		}
	}
	for i := len(ws) - 1; i >= 0; i-- {
		w := ws[i]
		if !t.Before(w.start) && (t.Before(w.end) || (!w.released && !t.After(w.end.Add(ScreenGrace)))) {
			return w.user, true
		}
	}
	return time.Time{}, false
}
