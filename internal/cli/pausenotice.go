package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// A message to a paused agent wakes it and ends its pause (agent-quotas sees
// the message and records the pause as woken). The desk then files a notice
// at the agent's node that says so, with a button that pauses it again as it
// was. Each machine files those about its own agents; the button works from
// any of them.

// pauseNoticeEvery is how often the server looks for pauses a message ended.
// pauseNoticeMaxAge is how long after the end one is still worth a notice.
const (
	pauseNoticeEvery  = time.Minute
	pauseNoticeMaxAge = 6 * time.Hour
)

// pauseEndedMeta is such a notice's meta "pause_ended": what Pause again
// needs, and which end it is about.
type pauseEndedMeta struct {
	Paseo   string            `json:"paseo"`
	Host    string            `json:"host"`
	Title   string            `json:"title,omitempty"`
	EndedAt time.Time         `json:"ended_at"`
	Until   keeper.PauseUntil `json:"until"`
}

func pauseEndedOf(e store.Event) (pauseEndedMeta, bool) {
	if e.Kind != "tell" || !strings.Contains(string(e.Meta), `"pause_ended"`) {
		return pauseEndedMeta{}, false
	}
	var m struct {
		Ended *pauseEndedMeta `json:"pause_ended"`
	}
	if json.Unmarshal(e.Meta, &m) != nil || m.Ended == nil {
		return pauseEndedMeta{}, false
	}
	return *m.Ended, true
}

// pauseDue is when a pause was to end, zero when nobody knows.
func pauseDue(u keeper.PauseUntil) time.Time {
	switch {
	case u.At != nil:
		return *u.At
	case u.ResetsAt != nil:
		return *u.ResetsAt
	}
	return time.Time{}
}

// untilWords is what ends a pause: "until its weekly reset, Mon 2 Jan 14:00".
func untilWords(u keeper.PauseUntil) string {
	at := ""
	if due := pauseDue(u); !due.IsZero() {
		at = due.Local().Format("Mon 2 Jan 15:04")
	}
	switch {
	case u.Clear:
		return "until its account is back under its reserve"
	case u.Window != "":
		name := u.Window
		if name == "5h" {
			name = "5-hour"
		}
		return "until its " + strings.Join(nonEmpty(name+" reset", at), ", ")
	}
	return "until " + at
}

// pausedUntil looks up until when one of this machine's agents is paused,
// reading agent-quotas at most once, when first asked.
func (a *App) pausedUntil() func(string) string {
	read := sync.OnceValue(func() map[string]string {
		out := map[string]string{}
		client, err := a.keeperClient()
		if err != nil {
			return out
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		pauses, _ := client.Pauses(ctx)
		for _, p := range pauses {
			out[p.Agent] = untilWords(p.Until)
		}
		return out
	})
	return func(id string) string { return read()[id] }
}

// pauseNotices files a notice for each pause of the user's that a message
// ended early, and returns how many.
func (a *App) pauseNotices(ctx context.Context) (int, error) {
	client, err := a.keeperClient()
	if err != nil {
		return 0, nil // no agent-quotas here: no pauses
	}
	paused, ended, err := client.PauseLog(ctx)
	if err != nil {
		return 0, nil // not running, or too old: looked at again in a minute
	}
	now := a.Now()
	again := map[string]bool{}
	for _, p := range paused {
		again[p.Agent] = true
	}
	var woken []keeper.EndedPause
	for _, p := range ended {
		// One found at work when its time came is recorded as woken too, so
		// a pause whose time has come, or is not known, gets no notice.
		if p.How != keeper.PauseWoken || p.Why != keeper.PausedByUser || again[p.Agent] || now.Sub(p.EndedAt) > pauseNoticeMaxAge ||
			!pauseDue(p.Until).After(now) {
			continue
		}
		woken = append(woken, p)
	}
	if len(woken) == 0 {
		return 0, nil
	}
	d, err := a.load()
	if err != nil {
		return 0, err
	}
	told := map[string]bool{}
	key := func(id string, at time.Time) string { return id + at.UTC().Format(time.RFC3339Nano) }
	for _, e := range d.Events {
		if m, ok := pauseEndedOf(e); ok {
			told[key(m.Paseo, m.EndedAt)] = true
		}
	}
	byID := map[string]ident.PaseoAgent{}
	for _, r := range ident.PaseoRecords(a.paseoHome()) {
		byID[r.ID] = r
	}
	nodes := a.paseoHeld(d, byID)
	var evs []store.Event
	for _, p := range woken {
		if told[key(p.Agent, p.EndedAt)] {
			continue
		}
		title := byID[p.Agent].Title
		if title == "" {
			title = p.Title
		}
		path := resetNoticePath // an agent on no node: where agent-quotas' own notices go
		if n := scopesOf(p.Agent, byID, nodes); len(n) > 0 {
			path = n[0]
		}
		evs = append(evs, a.pauseNotice(d, p, title, path))
	}
	if len(evs) == 0 {
		return 0, nil
	}
	return len(evs), a.commit(evs, "-")
}

func (a *App) pauseNotice(d *desk.Desk, p keeper.EndedPause, title, path string) store.Event {
	var from ident.From
	if j, ok := nodeOwner(d, path); ok {
		from = fromOf(j)
	}
	name := title
	if name == "" {
		name = short8(p.Agent)
	}
	until := p.Until
	e := a.event("tell", path, from, "pause", map[string]any{"pause_ended": pauseEndedMeta{Paseo: p.Agent, Host: a.Host, Title: title, EndedAt: p.EndedAt, Until: until}})
	e.Title = "A message ended the pause of " + name
	e.Body = fmt.Sprintf("It was paused %s. A message woke it, so that pause is over and it can work again.\n\n**Pause again** puts it back with the same end. If it is still busy with the message, that interrupts it.", untilWords(until))
	return e
}

// pauseNoticeLoop runs pauseNotices every pauseNoticeEvery.
func (s *server) pauseNoticeLoop(ctx context.Context) {
	t := time.NewTicker(pauseNoticeEvery)
	defer t.Stop()
	for {
		app, _, _ := s.userApp()
		if _, err := app.pauseNotices(ctx); err != nil {
			fmt.Fprintf(s.logger, "agent-desk: pauses a message ended: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
