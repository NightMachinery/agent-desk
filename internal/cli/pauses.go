package cli

// Paused agents. agent-quotas pauses a Paseo agent (interrupts its turn and
// leaves it alone) until its account's window resets, until a time, or, for
// the quota reserve, until its account is clear; and resumes it then
// (reserve.go, prompt.go). The desk lists the paused agents of every machine
// and lets the user pause an agent with any of its subagents, change when a
// pause ends, and end it. Another machine's list comes with its stopped
// agents, and an action on its agents is relayed the same way
// (stoppedsync.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// PausedAgent is a paused agent as the dashboard shows it.
type PausedAgent struct {
	Paseo    string `json:"paseo"`
	Host     string `json:"host"`
	Title    string `json:"title"`
	Provider string `json:"provider"`
	// Why: user, or reserve with the reason in Detail.
	Why    string            `json:"why"`
	Detail string            `json:"detail,omitempty"`
	At     time.Time         `json:"at"`
	Until  keeper.PauseUntil `json:"until"`
	// Stopped: pausing interrupted a turn.
	Stopped bool `json:"stopped,omitempty"`
	// Waiting: its account has room again, but auto-continue is off for it,
	// so it waits for the user.
	Waiting bool       `json:"waiting,omitempty"`
	Parent  *AgentRef  `json:"parent,omitempty"`
	Nodes   []string   `json:"nodes"`
	Scopes  []string   `json:"scopes"`
	Seat    *QuotaSeat `json:"seat,omitempty"`
	// Outside: it works outside the focus that is on.
	Outside bool `json:"outside,omitempty"`
}

// scopesOf is the desk nodes agent id works under: its own, else those of
// its nearest ancestor that holds any.
func scopesOf(id string, byID map[string]ident.PaseoAgent, nodes func(string) []string) []string {
	for x, seen := id, 0; x != "" && seen < 32; x, seen = byID[x].Parent(), seen+1 {
		if n := nodes(x); len(n) > 0 {
			return n
		}
	}
	return []string{}
}

// pausedAgents reads this machine's paused agents from agent-quotas.
func (a *App) pausedAgents(ctx context.Context, d *desk.Desk) ([]PausedAgent, error) {
	client, err := a.keeperClient()
	if err != nil {
		return nil, err
	}
	pauses, err := client.Pauses(ctx)
	if err != nil || len(pauses) == 0 {
		return nil, err
	}
	byID := map[string]ident.PaseoAgent{}
	for _, r := range ident.PaseoRecords(a.paseoHome()) {
		byID[r.ID] = r
	}
	nodes := a.paseoHeld(d, byID)
	out := []PausedAgent{}
	for _, p := range pauses {
		r := byID[p.Agent]
		x := PausedAgent{Paseo: p.Agent, Host: a.Host, Title: r.Title, Provider: r.Provider, Why: p.Why, Detail: p.Detail,
			At: p.At, Until: p.Until, Stopped: p.Stopped, Waiting: p.Waiting, Nodes: nodes(p.Agent), Scopes: scopesOf(p.Agent, byID, nodes)}
		if x.Title == "" {
			x.Title = p.Title
		}
		if x.Nodes == nil {
			x.Nodes = []string{}
		}
		if parent := r.Parent(); parent != "" {
			x.Parent = &AgentRef{Paseo: parent, Title: byID[parent].Title}
		}
		out = append(out, x)
	}
	return out, nil
}

const (
	pausesTTL = 20 * time.Second
	// pausesWait: a page never waits longer than this for agent-quotas.
	pausesWait = 5 * time.Second
)

// pauseCache is this machine's paused agents, as last read.
type pauseCache struct {
	mu   sync.Mutex
	list []PausedAgent
	at   time.Time
}

// ownPauses is this machine's paused agents, read again when older than
// pausesTTL; the last ones while agent-quotas does not answer.
func (s *server) ownPauses(ctx context.Context, d *desk.Desk) []PausedAgent {
	s.pauses.mu.Lock()
	defer s.pauses.mu.Unlock()
	if time.Since(s.pauses.at) >= pausesTTL {
		if d == nil {
			d, _, _ = s.storedDesk()
		}
		if d != nil {
			ctx, cancel := context.WithTimeout(ctx, pausesWait)
			defer cancel()
			if list, err := s.a.pausedAgents(ctx, d); err == nil {
				s.pauses.list = list
			}
			s.pauses.at = time.Now()
		}
	}
	out := append([]PausedAgent(nil), s.pauses.list...)
	seats := s.seatSnapshot()
	for i := range out {
		if seat, ok := seats[out[i].Paseo]; ok {
			out[i].Seat = &seat
		}
	}
	return out
}

func (s *server) expirePauses() {
	s.pauses.mu.Lock()
	s.pauses.at = time.Time{}
	s.pauses.mu.Unlock()
	s.expireQuota()
}

// allPauses is every machine's paused agents, oldest first.
func (s *server) allPauses(ctx context.Context, d *desk.Desk) []PausedAgent {
	out := append([]PausedAgent{}, s.ownPauses(ctx, d)...)
	for _, l := range s.remoteLists() {
		out = append(out, l.Paused...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// apiPauses is GET api/pauses: the paused agents of every machine. Under a
// focus, those working outside it are marked: the list leaves them out, but
// an agent's own page still says that it is paused.
func (s *server) apiPauses(w http.ResponseWriter, r *http.Request) {
	d, _ := s.load(w)
	if d == nil {
		return
	}
	list := s.allPauses(r.Context(), d)
	if focus := d.FocusPrefixes(); len(focus) > 0 {
		for i, p := range list {
			list[i].Outside = !slices.ContainsFunc(p.Scopes, func(sc string) bool { return desk.InFocus(sc, focus) })
		}
	}
	writeJSON(w, map[string]any{"host": s.a.Host, "paused": list})
}

// PauseCandidate is an agent the Pause dialog offers: the one it is for, or
// one of its subagents.
type PauseCandidate struct {
	Paseo    string `json:"paseo"`
	Title    string `json:"title"`
	Provider string `json:"provider"`
	Parent   string `json:"parent,omitempty"`
	Depth    int    `json:"depth"`
	// State: running, quota (stopped at a usage limit), error, paused, or
	// idle, which leaves nothing to pause.
	State string     `json:"state"`
	Seat  *QuotaSeat `json:"seat,omitempty"`
	// Until is what ends its pause now, when it is paused.
	Until *keeper.PauseUntil `json:"until,omitempty"`
}

// pauseTree is agent id and its subagents that are not archived, each after
// its parent.
func pauseTree(id string, recs []ident.PaseoAgent, why map[string]string, paused map[string]PausedAgent, seats map[string]QuotaSeat) []PauseCandidate {
	byID, kids := map[string]ident.PaseoAgent{}, map[string][]string{}
	for _, r := range recs {
		byID[r.ID] = r
		if p := r.Parent(); p != "" && r.ArchivedAt == nil {
			kids[p] = append(kids[p], r.ID)
		}
	}
	out := []PauseCandidate{}
	seen := map[string]bool{}
	var add func(id string, depth int)
	add = func(id string, depth int) {
		r, ok := byID[id]
		if !ok || seen[id] {
			return
		}
		seen[id] = true
		c := PauseCandidate{Paseo: id, Title: r.Title, Provider: r.Provider, Depth: depth, State: "idle"}
		if depth > 0 {
			c.Parent = r.Parent()
		}
		p, isPaused := paused[id]
		switch {
		case isPaused:
			c.State, c.Until = "paused", &p.Until
		case r.LastStatus == "running" || r.LastStatus == "initializing":
			c.State = "running"
		case why[id] == StoppedQuota:
			c.State = "quota"
		case why[id] == StoppedError:
			c.State = "error"
		}
		if seat, ok := seats[id]; ok {
			c.Seat = &seat
		}
		out = append(out, c)
		sort.SliceStable(kids[id], func(i, j int) bool { return byID[kids[id][i]].CreatedAt < byID[kids[id][j]].CreatedAt })
		for _, k := range kids[id] {
			add(k, depth+1)
		}
	}
	add(id, 0)
	return out
}

// pauseTreeNote answers "pause-tree": the candidates, as JSON.
func (s *server) pauseTreeNote(app *App, id string) (string, error) {
	rec, ok := ident.PaseoRecord(app.paseoHome(), id)
	if !ok || rec.ID != id || rec.ArchivedAt != nil {
		return "", fmt.Errorf("%s is not a live Paseo agent on %s", id, app.Host)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	why := map[string]string{}
	if own, err := s.ownStopped(ctx, nil, stoppedShare); err == nil {
		for _, q := range own.Agents {
			why[q.Paseo] = q.Why
		}
	}
	paused := map[string]PausedAgent{}
	for _, p := range s.ownPauses(ctx, nil) {
		paused[p.Paseo] = p
	}
	seats, err := app.seats(ctx)
	if err != nil {
		seats = s.seatSnapshot()
	}
	b, err := json.Marshal(pauseTree(id, ident.PaseoRecords(app.paseoHome()), why, paused, seats))
	return string(b), err
}

// pauseAgents pauses agents of this machine until until. Subagents go before
// their parents, so that what their interrupted turns tell a parent does not
// start a turn there after it was stopped; the parents' pauses are dated
// first, so they are also resumed first.
func (a *App) pauseAgents(ctx context.Context, ids []string, until keeper.PauseUntil) (string, error) {
	n := 0
	for _, set := range []bool{until.Window != "", until.At != nil, until.Clear} {
		if set {
			n++
		}
	}
	if n != 1 || until.Clear {
		return "", usagef("a pause ends at a window's reset or at a time")
	}
	if until.At != nil && !until.At.After(a.Now()) {
		return "", errors.New("that time has passed: pick a later one")
	}
	client, err := a.keeperClient()
	if err != nil {
		return "", err
	}
	byID := map[string]ident.PaseoAgent{}
	for _, r := range ident.PaseoRecords(a.paseoHome()) {
		byID[r.ID] = r
	}
	levels := map[int][]string{}
	deepest := 0
	for _, id := range ids {
		r, ok := byID[id]
		if !ok || r.ArchivedAt != nil {
			return "", fmt.Errorf("%s is not a live Paseo agent on %s", id, a.Host)
		}
		depth := 0
		for x := r.Parent(); x != "" && depth < 32; x = byID[x].Parent() {
			depth++
		}
		levels[depth] = append(levels[depth], id)
		deepest = max(deepest, depth)
	}
	now := a.Now()
	var mu sync.Mutex
	var errs []error
	done := 0
	for depth := deepest; depth >= 0; depth-- {
		var wg sync.WaitGroup
		for _, id := range levels[depth] {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := client.Pause(ctx, keeper.Pause{Agent: id, Why: keeper.PausedByUser, SetBy: "desk", At: now.Add(time.Duration(depth) * time.Millisecond), Until: until})
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", AgentRef{Paseo: short8(id), Title: byID[id].Title}, pauseError(err)))
					return
				}
				done++
			}()
		}
		wg.Wait()
	}
	note := ""
	switch {
	case done == 1 && len(ids) == 1:
		note = "Paused " + AgentRef{Paseo: short8(ids[0]), Title: byID[ids[0]].Title}.String() + "."
	case done > 0:
		note = fmt.Sprintf("Paused %d agents.", done)
	}
	if len(errs) > 0 {
		sort.Slice(errs, func(i, j int) bool { return errs[i].Error() < errs[j].Error() })
		if note != "" {
			note += " But "
		}
		return "", fmt.Errorf("%snot paused: %w", note, errors.Join(errs...))
	}
	return note, nil
}

// pauseError says in the desk's words what an agent-quotas from before
// pauses answers.
func pauseError(err error) error {
	if reserveUnsupported(err) {
		return errors.New("agent-quotas is too old to pause agents: update it")
	}
	return err
}

// unpauseAgent ends an agent's pause, telling it to carry on when resume.
func (a *App) unpauseAgent(ctx context.Context, id string, resume bool) (string, error) {
	client, err := a.keeperClient()
	if err != nil {
		return "", err
	}
	p, err := client.Unpause(ctx, id, resume)
	if err != nil {
		return "", err
	}
	title := p.Title
	if r, ok := ident.PaseoRecord(a.paseoHome(), id); ok && r.Title != "" {
		title = r.Title
	}
	name := AgentRef{Paseo: short8(id), Title: title}.String()
	if resume {
		return "Told " + name + " to carry on.", nil
	}
	return "Ended the pause of " + name + "; it got no message.", nil
}

// runPauseAct runs an action about pauses on this machine.
func (s *server) runPauseAct(app *App, act stoppedAct) (string, error) {
	if act.Action == "pause-tree" {
		return s.pauseTreeNote(app, act.Paseo)
	}
	defer s.expirePauses()
	ctx, cancel := context.WithTimeout(context.Background(), stoppedActWait-5*time.Second)
	defer cancel()
	if act.Action == "pause" {
		if len(act.Targets) == 0 || act.Until == nil {
			return "", usagef("pause needs the agents and when the pause ends")
		}
		return app.pauseAgents(ctx, act.Targets, *act.Until)
	}
	return app.unpauseAgent(ctx, act.Paseo, act.Action == "unpause")
}

// apiPauseAct is POST api/pauses: tree (the agents the dialog offers for
// id), pause (targets, until), unpause (id, resuming it) or release (id,
// without a message), on the machine the agents run on (host).
func (s *server) apiPauseAct(app *App, body request) (any, error) {
	switch body.Action {
	case "tree":
		note, err := s.actOn(app, stoppedAct{Host: body.Host, Action: "pause-tree", Paseo: body.ID})
		if err != nil {
			return nil, err
		}
		var out []PauseCandidate
		if err := json.Unmarshal([]byte(note), &out); err != nil {
			return nil, fmt.Errorf("%s answered with something else than its agents: %v", body.Host, err)
		}
		return map[string]any{"agents": out}, nil
	case "pause":
		note, err := s.actOn(app, stoppedAct{Host: body.Host, Action: "pause", Targets: body.list(body.ID), Until: body.Until})
		return map[string]string{"note": note}, err
	case "unpause", "release":
		note, err := s.actOn(app, stoppedAct{Host: body.Host, Action: strings.Replace(body.Action, "release", "unpause-quiet", 1), Paseo: body.ID})
		return map[string]string{"note": note}, err
	}
	return nil, usagef("pause action is tree, pause, unpause or release")
}
