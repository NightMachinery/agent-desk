package cli

// Codex rotation as an agent's parent sees it. Paseo tells a parent at once
// that its child failed, and nothing about the desk repairing it, so parent
// and desk used to repair the same child. Two things say who does what:
//
//   - a message to the parent, once per outcome: the child was restarted, or
//     no account has quota until some time (tellParents);
//   - `agent-desk codex status AGENT`, which answers for one agent at any
//     time, with an exit status (codexStatus).

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/prompts"
)

const (
	// rotationTellWithin: a parent hears only of a stop this recent; it has
	// long dealt with an older one.
	rotationTellWithin = time.Hour
	// rotationKeepAgents is how long the state remembers an agent.
	rotationKeepAgents = 48 * time.Hour
)

// Exit statuses of `codex status`. 0 is nothing to repair.
const (
	CodexHandling  = 3 // the desk restarts it within about a minute
	CodexNoQuota   = 4 // no account has quota yet; the desk restarts it then
	CodexUnhandled = 5 // the desk will not restart it: the parent has to
)

// rotationAgent is what rotation remembers of one agent it dealt with.
type rotationAgent struct {
	Restarted time.Time `json:"restarted,omitzero"`
	// Resumed: it was told to carry on after that restart.
	Resumed bool `json:"resumed,omitempty"`
	// Error is why the last restart or resume failed.
	Error string `json:"error,omitempty"`
	// Told is the last outcome its parent was told, and At when any of
	// this last changed.
	Told string    `json:"told,omitempty"`
	At   time.Time `json:"at"`
}

func (st *rotationState) note(id string, now time.Time, change func(*rotationAgent)) {
	if st.Agents == nil {
		st.Agents = map[string]rotationAgent{}
	}
	ag := st.Agents[id]
	ag.At = now
	change(&ag)
	st.Agents[id] = ag
}

// codexChildData fills codex-child.md.
type codexChildData struct {
	ID, Title string
	// Restarted: its process was restarted; Resumed, that it was also told
	// to carry on. Otherwise no account has quota, and Note says until when.
	Restarted, Resumed bool
	Note               string
	// Waiting: it is restarted once an account has quota. Without it (and
	// without Restarted) rotation has given up until someone acts.
	Waiting bool
}

// parentNews is one message to a parent.
type parentNews struct{ parent, child, text string }

// parentNewsOf picks what to tell the parents after a pass, and records it
// in st as told. A subagent that asks its parent itself (its resume prompt's
// Recheck) needs no message, and neither does a parent that is itself
// stopped or archived.
func (a *App) parentNewsOf(now time.Time, st *rotationState, plan rotPlan, rep rotReport, agents []rotAgent, byID map[string]QuotaAgent) ([]parentNews, []string) {
	var out []parentNews
	var errs []string
	for _, ag := range agents {
		q := byID[ag.ID]
		if q.Parent == nil || q.Parent.Stopped || !ag.ParentLive || ag.Turn.IsZero() || now.Sub(ag.Turn) > rotationTellWithin {
			continue
		}
		data := codexChildData{ID: ag.ID, Title: q.Title, Note: plan.Note, Waiting: plan.BackAt != nil}
		told := ""
		switch {
		case plan.Note != "" && !rep.Swapped: // even if restarted: onto a spent account
			told = plan.Note
		case slices.Contains(rep.Reloaded, ag.ID):
			data.Restarted, data.Resumed = true, slices.Contains(rep.Resumed, ag.ID)
			if data.Resumed && ag.recheck(now) {
				continue
			}
			told = "restarted " + st.Agents[ag.ID].Restarted.Format(time.RFC3339)
		}
		if told == "" || st.Agents[ag.ID].Told == told {
			continue
		}
		text, err := prompts.Render(a.promptsDir(), "codex-child.md", data)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		st.note(ag.ID, now, func(x *rotationAgent) { x.Told = told })
		out = append(out, parentNews{q.Parent.Paseo, ag.ID, text})
	}
	return out, errs
}

// codexSeatsOf fills in, for the stopped Codex agents rotation would
// otherwise pass over, what agent-quotas' listing did not say: the account,
// and whether an agent nobody decided for resumes itself (its inherited
// default). The listing is minutes old, so an agent just started is not in
// it yet. It returns a copy; qs may be shared.
func (a *App) codexSeatsOf(ctx context.Context, qs []QuotaAgent) []QuotaAgent {
	out := slices.Clone(qs)
	var client keeper.Client
	var accounts []keeper.Account
	var defaultOn func(id string) bool
	for i := range out {
		q := &out[i]
		if q.Seat != nil || q.Dismissed || !strings.Contains(q.Provider, "codex") || !(q.Why == StoppedQuota || q.Login) {
			continue
		}
		if at, err := time.Parse(time.RFC3339Nano, q.LastActive); err != nil || a.Now().Sub(at) > autoContinueRecent {
			continue
		}
		if defaultOn == nil {
			c, err := a.keeperClient()
			if err != nil {
				return out
			}
			if accounts, err = c.Accounts(ctx); err != nil {
				return out
			}
			client, defaultOn = c, a.autoContinueDefaults()
		}
		ag, err := client.Agent(ctx, q.Paseo)
		if err != nil {
			continue
		}
		if seat, ok := seatFor(seatsOf([]keeper.Agent{ag}, accounts), q.Paseo, q.LastActive); ok {
			q.Seat = &seat
		}
		if ag.AutoContinue == nil || ag.AutoContinue.SetBy == "" && !ag.AutoContinue.Enabled {
			q.AutoContinue = defaultOn(q.Paseo)
		} else {
			q.AutoContinue = ag.AutoContinue.Enabled
		}
	}
	return out
}

// autoContinueDefaults resolves agents' inherited auto-continue defaults;
// off for all where the desk cannot be read.
func (a *App) autoContinueDefaults() func(id string) bool {
	off := func(string) bool { return false }
	d, err := a.load()
	if err != nil {
		return off
	}
	r, err := a.settings(d)
	if err != nil {
		return off
	}
	byID := map[string]ident.PaseoAgent{}
	for _, rec := range ident.PaseoRecords(a.paseoHome()) {
		byID[rec.ID] = rec
	}
	nodes := a.paseoHeld(d, byID)
	return func(id string) bool { return autoContinueDefault(id, byID, nodes, r).On }
}

// CodexStatus is what the desk does about one Codex agent.
type CodexStatus struct {
	Agent string `json:"agent"`
	// State: running, fine (not stopped at a limit), restarted, handling,
	// no-quota or unhandled.
	State string `json:"state"`
	Text  string `json:"text"`
	Exit  int    `json:"exit"`
	// RestartedAt: when rotation last restarted it; Until, when the first
	// account has quota again.
	RestartedAt *time.Time `json:"restarted_at,omitempty"`
	Until       *time.Time `json:"until,omitempty"`
}

// codexStatus answers for the agent id (or a unique prefix of one). It
// changes nothing.
func (a *App) codexStatus(ctx context.Context, id string) (CodexStatus, error) {
	id, status, err := a.codexAgentID(id)
	if err != nil {
		return CodexStatus{}, err
	}
	s := CodexStatus{Agent: id}
	say := func(state string, exit int, format string, args ...any) (CodexStatus, error) {
		s.State, s.Exit, s.Text = state, exit, fmt.Sprintf(format, args...)
		return s, nil
	}
	if status == "archived" {
		return say("unhandled", CodexUnhandled, "It is archived: the desk leaves it alone.")
	}
	st, err := a.loadRotation()
	if err != nil {
		return CodexStatus{}, err
	}
	was := st.Agents[id]
	clock := func(t time.Time) string { return t.In(a.Now().Location()).Format("15:04") }
	if !was.Restarted.IsZero() {
		s.RestartedAt = &was.Restarted
	}
	if status == "running" || status == "initializing" {
		if s.RestartedAt != nil {
			return say("running", 0, "It is running. The desk restarted it at %s.", clock(was.Restarted))
		}
		return say("running", 0, "It is running.")
	}
	stopped, err := a.quotaLoad()
	if err != nil {
		return CodexStatus{}, err
	}
	i := slices.IndexFunc(stopped, func(q QuotaAgent) bool { return q.Paseo == id })
	if i < 0 || !(stopped[i].Why == StoppedQuota || stopped[i].Login) {
		switch {
		case i >= 0:
			return say("unhandled", CodexUnhandled, "It stopped with an error that is not a usage limit: %s", clipLine(stopped[i].Error, 200))
		case s.RestartedAt != nil && !was.Resumed:
			return say("unhandled", CodexUnhandled, "The desk restarted it at %s and did not tell it to carry on. Prompt it yourself.", clock(was.Restarted))
		case s.RestartedAt != nil:
			return say("restarted", 0, "The desk restarted it at %s and told it to carry on. It is not stopped at a limit now.", clock(was.Restarted))
		}
		return say("fine", 0, "It is not stopped at a usage limit.")
	}
	if stopped[i].Dismissed {
		return say("unhandled", CodexUnhandled, "The user dismissed it: the desk leaves it alone.")
	}
	if !a.rotationOn() {
		return say("unhandled", CodexUnhandled, "Codex rotation is off (the setting codex.rotation).")
	}
	if _, up := a.deskServer(); !up {
		return say("unhandled", CodexUnhandled, "The desk server is not running here, and it does the restarts.")
	}
	stopped, err = a.withSeats(ctx, stopped)
	if err != nil {
		return say("unhandled", CodexUnhandled, "agent-quotas does not answer, so the desk cannot tell which account it is on: %v", err)
	}
	switch q := stopped[i]; {
	case q.Seat == nil:
		return say("unhandled", CodexUnhandled, "The desk cannot tell which account it is on.")
	case !codexSeat(q.Seat):
		return say("unhandled", CodexUnhandled, "It runs on %s, which rotation does not cover.", q.Seat.Account)
	}
	rep, err := a.codexRotate(ctx, stopped, true)
	if err != nil {
		return CodexStatus{}, err
	}
	switch plan := rep.Plan; {
	case rep.Accounts < 2:
		return say("unhandled", CodexUnhandled, "Fewer than two Codex accounts are signed in here, so there is nothing to switch to.")
	case plan.Note != "" && plan.BackAt == nil:
		return say("unhandled", CodexUnhandled, "%s", plan.Note)
	case plan.Note != "":
		s.Until = plan.BackAt
		return say("no-quota", CodexNoQuota, "%s The desk will restart it then.", plan.Note)
	case plan.SwapTo != "" || slices.Contains(plan.Reload, id):
		if was.Error != "" {
			return say("handling", CodexHandling, "The desk will restart it within about a minute. Its last try failed: %s", was.Error)
		}
		return say("handling", CodexHandling, "The desk will restart it within about a minute.")
	case !stopped[i].AutoContinue:
		return say("unhandled", CodexUnhandled, "It is on an account with quota, but its auto-continue is off. Prompt it yourself.")
	case was.Error != "":
		return say("unhandled", CodexUnhandled, "The desk restarted it but could not tell it to carry on (%s). Prompt it yourself.", was.Error)
	}
	return say("handling", CodexHandling, "The desk restarted it and told it to carry on; its turn has not started yet.")
}

// codexAgentID completes an agent id from a unique prefix, and says its
// status.
func (a *App) codexAgentID(id string) (string, string, error) {
	statuses := ident.PaseoStatuses(a.paseoHome())
	if s, ok := statuses[id]; ok {
		return id, s, nil
	}
	found := ""
	for x := range statuses {
		if id != "" && strings.HasPrefix(x, id) {
			if found != "" {
				return "", "", fmt.Errorf("more than one Paseo agent here starts with %s", id)
			}
			found = x
		}
	}
	if found == "" {
		return "", "", fmt.Errorf("no Paseo agent %s on this machine", id)
	}
	return found, statuses[found], nil
}

// cmdCodexStatus is `agent-desk codex status AGENT [--format json]`.
func (a *App) cmdCodexStatus(ctx context.Context, args []string) error {
	o, err := parse(args, nil, []string{"format"}, 1, 1)
	if err != nil {
		return err
	}
	if _, err := codexacct.List(a.codexHome()); err != nil {
		return err
	}
	s, err := a.codexStatus(ctx, o.pos[0])
	if err != nil {
		return err
	}
	if o.vals["format"] == "json" {
		if err := json.NewEncoder(a.Stdout).Encode(s); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(a.Stdout, "%s: %s\n", s.State, s.Text)
	}
	if s.Exit != 0 {
		return exitError{s.Exit, ""}
	}
	return nil
}
