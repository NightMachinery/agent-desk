package cli

// Codex rotation: when the active Codex account runs out, switch to another
// stored account that has quota (codexaccounts.go), so the agents stopped at
// the limit carry on instead of waiting for the reset. The setting
// codex.rotation turns it on; each machine's server rotates its own Codex
// home.
//
// A running Codex process keeps the account it started with, so a switch
// alone moves nobody: rotation also restarts the stopped agents' processes
// (`paseo agent reload`, same agent, same Codex thread). That makes two
// kinds of stopped agent, which the plan tells apart:
//
//   - stale: its process started before the active account was activated.
//     Its stop says nothing about that account; it is restarted.
//   - counted: its process started on the active account and its turn then
//     stopped at a usage limit (or with a login error). That is evidence the
//     account is spent, whatever agent-quotas last read of it.
//
// A restarted agent with auto-continue on is told to carry on at once: the
// restart clears its failed turn, so agent-quotas' auto-continue would never
// see it again. A subagent stopped for a while is told to check with its
// parent first, as agent-quotas would have.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/prompts"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

const (
	// rotationSpentFor is how long an account counts as spent when nothing
	// says when its quota returns; rotationLoginFor, when its login failed.
	rotationSpentFor = 30 * time.Minute
	rotationLoginFor = 24 * time.Hour
	// rotationMaxPerHour stops a run of switches that helps nobody.
	rotationMaxPerHour = 6
	// rotationResumeWithin: a restarted subagent whose turn stopped longer
	// ago than this checks with its parent before going on.
	rotationResumeWithin = 15 * time.Minute
	rotationKeepSwaps    = 20
	// rotationByHand is the reason of a switch the user made.
	rotationByHand     = "by hand"
	rotationReloadWait = 45 * time.Second
)

// rotationState is what rotation remembers on this machine
// (<desk>/codex-rotation.json).
type rotationState struct {
	// Active is the account rotation last saw or made active, and Since
	// when: a process started before then may be on an older account.
	Active string    `json:"active"`
	Since  time.Time `json:"since"`
	// Spent: the accounts to leave alone, each until a time.
	Spent map[string]rotationSpent `json:"spent,omitempty"`
	// Reloaded: when rotation last restarted each agent's process.
	Reloaded map[string]time.Time `json:"reloaded,omitempty"`
	Swaps    []rotationSwap       `json:"swaps,omitempty"` // newest last
	// Agents: what rotation did with each agent lately, and what its parent
	// was told (codexchild.go).
	Agents map[string]rotationAgent `json:"agents,omitempty"`
	// Note says what rotation waits for ("" when nothing).
	Note string `json:"note,omitempty"`
}

type rotationSpent struct {
	Until time.Time `json:"until"`
	Why   string    `json:"why"`
}

type rotationSwap struct {
	At   time.Time `json:"at"`
	From string    `json:"from"`
	To   string    `json:"to"`
	Why  string    `json:"why"`
}

// CodexRotation is the state as the dashboard shows it.
type CodexRotation struct {
	// Spent: alias -> Unix seconds until which rotation leaves it alone.
	Spent map[string]float64 `json:"spent,omitempty"`
	Why   map[string]string  `json:"why,omitempty"`
	Last  *rotationSwap      `json:"last,omitempty"`
	Note  string             `json:"note,omitempty"`
}

func (st rotationState) view(now time.Time) *CodexRotation {
	v := &CodexRotation{Note: st.Note}
	for alias, sp := range st.Spent {
		if sp.Until.After(now) {
			if v.Spent == nil {
				v.Spent, v.Why = map[string]float64{}, map[string]string{}
			}
			v.Spent[alias], v.Why[alias] = float64(sp.Until.Unix()), sp.Why
		}
	}
	if n := len(st.Swaps); n > 0 {
		last := st.Swaps[n-1]
		v.Last = &last
	}
	if v.Spent == nil && v.Last == nil && v.Note == "" {
		return nil
	}
	return v
}

// rotationLock serializes the passes and the switches by hand. The desk
// directory may not exist yet on a machine that only uses the command.
func (a *App) rotationLock() (func(), error) {
	if err := os.MkdirAll(a.Home, 0o700); err != nil {
		return nil, err
	}
	return a.deskLock("codex-rotation.lock")
}

func (a *App) rotationPath() string { return filepath.Join(a.Home, "codex-rotation.json") }

func (a *App) loadRotation() (rotationState, error) {
	var st rotationState
	b, err := os.ReadFile(a.rotationPath())
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return rotationState{}, nil // unreadable: start over, it only costs a restart of the stopped agents
	}
	return st, nil
}

func (a *App) saveRotation(st rotationState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.rotationPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.rotationPath())
}

// rotationSwapped records that alias became the active account at now, by
// hand or by rotation.
func (a *App) rotationSwapped(from, alias string, now time.Time, why string) error {
	unlock, err := a.rotationLock()
	if err != nil {
		return err
	}
	defer unlock()
	st, err := a.loadRotation()
	if err != nil {
		return err
	}
	st.swapped(from, alias, now, why)
	return a.saveRotation(st)
}

// swapped records that the Codex home went from account from (what it held,
// "" for none of the stored ones) to alias.
func (st *rotationState) swapped(from, alias string, now time.Time, why string) {
	if from != alias {
		st.Swaps = append(st.Swaps, rotationSwap{At: now, From: from, To: alias, Why: why})
		if n := len(st.Swaps); n > rotationKeepSwaps {
			st.Swaps = st.Swaps[n-rotationKeepSwaps:]
		}
	}
	st.Active, st.Since, st.Note = alias, now, ""
	st.Reloaded = nil // every mark is of an older account now
}

// rotAgent is a stopped Codex agent, as the plan needs it.
type rotAgent struct {
	ID    string
	Title string
	// Created is when the agent was created, and Turn when its failed turn
	// began or ended (stoppedTurn); zero when the record does not say.
	Created time.Time
	Turn    time.Time
	// ParentLive: it has a Paseo parent here that is not archived.
	ParentLive bool
	// Login: it stopped with a login error, not at a usage limit.
	Login        bool
	AutoContinue bool
}

// recheck reports whether the agent, resumed now, asks its parent before
// going on: it stopped a while ago, and the parent may have moved on.
func (ag rotAgent) recheck(now time.Time) bool {
	return ag.Turn.IsZero() || now.Sub(ag.Turn) > rotationResumeWithin
}

// stoppedTurn is the time of an agent's failed turn. Paseo keeps when the
// user last prompted an agent, not when another agent did, so a child's
// record often lacks that or has an older one: the failure Paseo flags
// counts too, and the last activity stands in where neither is known.
func stoppedTurn(r ident.PaseoAgent) time.Time {
	parse := func(s string) time.Time {
		t, _ := time.Parse(time.RFC3339Nano, s)
		return t
	}
	turn := parse(r.LastUserMessageAt)
	if failed := parse(r.AttentionAt); r.AttentionReason == "error" && failed.After(turn) {
		turn = failed
	}
	if turn.IsZero() {
		turn = parse(r.LastActive)
	}
	return turn
}

// rotPlan is what one pass of rotation would do.
type rotPlan struct {
	// Active is the active account ("" when the live login is no stored
	// account's).
	Active string `json:"active"`
	// Reload: the stale agents, whose process is restarted.
	Reload []string `json:"reload,omitempty"`
	// Counted: the agents whose stop counts against the active account.
	Counted []string `json:"counted,omitempty"`
	// Spent: the active account is spent until then, for that reason.
	Spent *rotationSpent `json:"spent,omitempty"`
	// SwapTo: the account to switch to ("" for none).
	SwapTo string `json:"swap_to,omitempty"`
	// Note: why nothing is switched though the active account is spent.
	Note string `json:"note,omitempty"`
	// BackAt: when the first account has quota again, where Note says so.
	BackAt *time.Time `json:"back_at,omitempty"`
}

func unixOf(p *float64) time.Time {
	if p == nil {
		return time.Time{}
	}
	return unixTimeExact(*p)
}

// planRotation decides one pass. st.Active and st.Since must already be
// those of the active account (see normalizeRotation).
func planRotation(now time.Time, accounts []CodexAccount, agents []rotAgent, st rotationState) rotPlan {
	plan := rotPlan{}
	var active *CodexAccount
	for i := range accounts {
		if accounts[i].Active {
			active = &accounts[i]
			plan.Active = active.Alias
		}
	}
	loginOnly := true
	for _, ag := range agents {
		start := ag.Created
		if r, ok := st.Reloaded[ag.ID]; ok && r.After(start) {
			start = r
		}
		switch {
		case start.Before(st.Since):
			plan.Reload = append(plan.Reload, ag.ID)
		case ag.Turn.IsZero() || !ag.Turn.Before(start):
			plan.Counted = append(plan.Counted, ag.ID)
			loginOnly = loginOnly && ag.Login
		}
		// Otherwise it was restarted on this account and has not run
		// since: it waits to be resumed.
	}

	// Is the active account spent?
	var blockedUntil time.Time
	blocked := false
	if active != nil && active.Quota != nil && active.Quota.Verdict == "blocked" {
		blockedUntil = unixOf(active.Quota.AvailableAt)
		switch {
		case blockedUntil.After(now):
			blocked = true
		case blockedUntil.IsZero():
			// No reset time: believe it only if it was read on this
			// activation.
			blocked = unixOf(active.Quota.CheckedAt).After(st.Since)
		}
	}
	outWhy := "out of quota"
	if blocked && active.Quota.Reserve != "" {
		outWhy = "reserve reached"
	}
	switch {
	case blocked && blockedUntil.After(now):
		plan.Spent = &rotationSpent{Until: blockedUntil, Why: outWhy}
	case blocked:
		plan.Spent = &rotationSpent{Until: now.Add(rotationSpentFor), Why: outWhy}
	case len(plan.Counted) > 0 && loginOnly:
		plan.Spent = &rotationSpent{Until: now.Add(rotationLoginFor), Why: "sign in again"}
	case len(plan.Counted) > 0:
		plan.Spent = &rotationSpent{Until: now.Add(rotationSpentFor), Why: "an agent stopped at its usage limit"}
	}
	if plan.Spent == nil {
		return plan
	}
	// A guess at when it is back stands until it has passed: without this
	// a stop that stays would push it out on every pass.
	if sp, ok := st.Spent[plan.Active]; ok && !blocked && sp.Why == plan.Spent.Why && sp.Until.After(now) {
		plan.Spent = &sp
	}

	// The next account: signed in, not spent, not known to be out; one
	// known to have quota before one nobody has read; then round robin
	// from the active one.
	spentUntil := func(acc CodexAccount) time.Time {
		until := time.Time{}
		if sp, ok := st.Spent[acc.Alias]; ok {
			until = sp.Until
		}
		if acc.Alias == plan.Active && plan.Spent.Until.After(until) {
			until = plan.Spent.Until
		}
		if q := acc.Quota; q != nil && q.Verdict == "blocked" {
			if t := unixOf(q.AvailableAt); t.After(until) {
				until = t
			} else if t.IsZero() && unixOf(q.CheckedAt).Add(rotationSpentFor).After(until) {
				until = unixOf(q.CheckedAt).Add(rotationSpentFor)
			}
		}
		return until
	}
	var candidates []CodexAccount
	for _, acc := range accounts {
		if acc.Alias != plan.Active && acc.Problem == "" && !spentUntil(acc).After(now) {
			candidates = append(candidates, acc)
		}
	}
	usable := func(acc CodexAccount) bool { return acc.Quota != nil && acc.Quota.Verdict == "usable" }
	after := func(acc CodexAccount) bool { return acc.Alias > plan.Active }
	sort.SliceStable(candidates, func(i, j int) bool {
		x, y := candidates[i], candidates[j]
		if usable(x) != usable(y) {
			return usable(x)
		}
		if after(x) != after(y) {
			return after(x)
		}
		return x.Alias < y.Alias
	})
	recent := 0
	for _, sw := range st.Swaps {
		if now.Sub(sw.At) < time.Hour && sw.Why != rotationByHand {
			recent++
		}
	}
	switch {
	case len(candidates) == 0:
		first, when := "", time.Time{}
		for _, acc := range accounts {
			if acc.Problem != "" || (st.Spent[acc.Alias].Why == "sign in again" && st.Spent[acc.Alias].Until.After(now)) {
				continue
			}
			if t := spentUntil(acc); first == "" || t.Before(when) {
				first, when = acc.Alias, t
			}
		}
		plan.Note = "Every Codex account here is out of quota."
		if first != "" {
			plan.Note = fmt.Sprintf("Every Codex account here is out of quota. %s is back first, %s.", first, when.In(now.Location()).Format("Mon 15:04"))
			plan.BackAt = &when
		}
	case recent >= rotationMaxPerHour:
		plan.Note = fmt.Sprintf("Rotation paused: %d switches within an hour did not help. Check the accounts, then switch by hand.", recent)
	default:
		plan.SwapTo = candidates[0].Alias
	}
	return plan
}

// normalizeRotation brings st in line with the account that is active now:
// when that is not the one rotation remembers (someone switched outside the
// desk, or this is the first pass), every running process may be on an
// older account.
func normalizeRotation(st *rotationState, active string, now time.Time) {
	if st.Active != active || st.Since.IsZero() {
		st.Active, st.Since, st.Reloaded = active, now, nil
	}
	for alias, sp := range st.Spent {
		if !sp.Until.After(now) {
			delete(st.Spent, alias)
		}
	}
	for id, at := range st.Reloaded {
		if at.Before(st.Since) {
			delete(st.Reloaded, id)
		}
	}
	for id, ag := range st.Agents {
		if now.Sub(ag.At) > rotationKeepAgents {
			delete(st.Agents, id)
		}
	}
}

// dropReadBack forgets the spent marks that came from a quota reading
// ("out of quota", "reserve reached": until the reset it gave) once a later
// reading finds the account usable: a window that reset early (a global
// reset) would otherwise stay spent until its old reset time. A mark made
// because an agent stopped at its limit stays: it is evidence agent-quotas
// may not have caught up with.
func (st *rotationState) dropReadBack(accounts []CodexAccount) {
	for _, acc := range accounts {
		sp, ok := st.Spent[acc.Alias]
		if ok && (sp.Why == "out of quota" || sp.Why == "reserve reached") && acc.Quota != nil && acc.Quota.Verdict == "usable" {
			delete(st.Spent, acc.Alias)
		}
	}
}

// codexSeat reports whether a seat is an account of the default Codex home.
func codexSeat(seat *QuotaSeat) bool {
	if seat == nil {
		return false
	}
	alias, ok := strings.CutPrefix(seat.Account, "codex:")
	return ok && !strings.Contains(alias, "/")
}

// rotationAgents picks this machine's stopped Codex agents out of its
// stopped list: those at a usage limit, and those stopped by a login error,
// but none the user dismissed.
func (a *App) rotationAgents(stopped []QuotaAgent) ([]rotAgent, map[string]QuotaAgent) {
	recs := map[string]ident.PaseoAgent{}
	for _, r := range ident.PaseoRecords(a.paseoHome()) {
		recs[r.ID] = r
	}
	var out []rotAgent
	byID := map[string]QuotaAgent{}
	for _, q := range stopped {
		if !codexSeat(q.Seat) || !(q.Why == StoppedQuota || (q.Why == StoppedError && q.Login)) {
			continue
		}
		if q.Dismissed {
			continue // the user put it away: restarting it would bring it back
		}
		r, ok := recs[q.Paseo]
		if !ok {
			continue // archived since the list was made
		}
		_, parentLive := recs[r.Parent()]
		created, _ := time.Parse(time.RFC3339Nano, r.CreatedAt)
		out = append(out, rotAgent{ID: q.Paseo, Title: q.Title, Created: created, Turn: stoppedTurn(r), ParentLive: parentLive,
			Login: q.Why == StoppedError, AutoContinue: q.AutoContinue})
		byID[q.Paseo] = q
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, byID
}

// rotReport is what a pass did.
type rotReport struct {
	// Accounts is how many accounts are stored here: rotation needs two.
	Accounts int      `json:"accounts"`
	Plan     rotPlan  `json:"plan"`
	Swapped  bool     `json:"swapped"`
	Reloaded []string `json:"reloaded,omitempty"`
	Resumed  []string `json:"resumed,omitempty"`
	// Told: the parents sent a message about a child.
	Told   []string `json:"told,omitempty"`
	Errors []string `json:"errors,omitempty"`
}

// codexRotate runs one pass of rotation over this machine's stopped agents
// (with their seats). With dryRun it only plans.
func (a *App) codexRotate(ctx context.Context, stopped []QuotaAgent, dryRun bool) (rotReport, error) {
	home := a.codexHome()
	if _, err := codexacct.SyncBack(home); err != nil {
		return rotReport{}, fmt.Errorf("saving the live login: %v", err)
	}
	machine := codexMachineOf(home, a.codexQuotas(ctx))
	if machine.Error != "" {
		return rotReport{}, errors.New(machine.Error)
	}
	if len(machine.Accounts) < 2 {
		return rotReport{Accounts: len(machine.Accounts)}, nil // nothing to rotate between
	}
	unlock, err := a.rotationLock()
	if err != nil {
		return rotReport{}, err
	}
	defer unlock()
	st, err := a.loadRotation()
	if err != nil {
		return rotReport{}, err
	}
	now := a.Now()
	active := ""
	for _, acc := range machine.Accounts {
		if acc.Active {
			active = acc.Alias
		}
	}
	before, _ := json.Marshal(st)
	normalizeRotation(&st, active, now)
	st.dropReadBack(machine.Accounts)
	agents, byID := a.rotationAgents(stopped)
	rep := rotReport{Accounts: len(machine.Accounts), Plan: planRotation(now, machine.Accounts, agents, st)}
	if dryRun {
		return rep, nil
	}
	plan := rep.Plan
	st.Note = plan.Note
	if plan.Spent != nil && plan.Active != "" {
		if st.Spent == nil {
			st.Spent = map[string]rotationSpent{}
		}
		st.Spent[plan.Active] = *plan.Spent
	}
	reload := plan.Reload
	if plan.SwapTo != "" {
		was, err := codexacct.Use(home, plan.SwapTo)
		if err != nil {
			return rep, fmt.Errorf("switching to %s: %v", plan.SwapTo, err)
		}
		st.swapped(was, plan.SwapTo, now, plan.Spent.Why)
		rep.Swapped = true
		reload = nil
		for _, ag := range agents {
			reload = append(reload, ag.ID) // every stopped agent is stale now
		}
	}
	// The state is written before the restarts: a pass cut short repeats
	// them, which is harmless, and never the switch.
	if after, _ := json.Marshal(st); string(after) != string(before) {
		if err := a.saveRotation(st); err != nil {
			return rep, err
		}
	}
	changed := false
	for _, id := range reload {
		rctx, cancel := context.WithTimeout(ctx, rotationReloadWait)
		out, err := a.runExt(rctx, nil, "paseo", "agent", "reload", id)
		cancel()
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("restarting %s: %v: %s", id, err, clipLine(out, 200)))
			why := fmt.Sprintf("%v: %s", err, clipLine(out, 200))
			st.note(id, a.Now(), func(x *rotationAgent) { x.Error = why })
			changed = true
			continue
		}
		if st.Reloaded == nil {
			st.Reloaded = map[string]time.Time{}
		}
		st.Reloaded[id] = a.Now()
		st.note(id, a.Now(), func(x *rotationAgent) { x.Restarted, x.Resumed, x.Error = a.Now(), false, "" })
		changed = true
		rep.Reloaded = append(rep.Reloaded, id)
	}
	if changed {
		if err := a.saveRotation(st); err != nil {
			return rep, err
		}
	}
	if rep.Swapped {
		a.refreshCodexQuota(ctx)
	}
	restarted := map[string]bool{}
	for _, id := range rep.Reloaded {
		restarted[id] = true
	}
	for _, ag := range agents {
		if !rep.Swapped && plan.Spent != nil {
			break // the active account is spent and nothing took over: a resume would only fail
		}
		if !restarted[ag.ID] || !ag.AutoContinue {
			continue
		}
		data := promptData(byID[ag.ID])
		data.Login = false // nobody logged in: the account changed
		data.Auto = true
		data.Recheck = data.Parent != "" && ag.recheck(now)
		text, err := prompts.Render(a.promptsDir(), "resume-agent.md", data)
		if err == nil {
			err = a.paseoSend(ctx, ag.ID, text)
		}
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("resuming %s: %v", ag.ID, err))
			why := err.Error()
			st.note(ag.ID, a.Now(), func(x *rotationAgent) { x.Error = why })
			continue
		}
		st.note(ag.ID, a.Now(), func(x *rotationAgent) { x.Resumed = true })
		rep.Resumed = append(rep.Resumed, ag.ID)
	}
	news, errs := a.parentNewsOf(now, &st, plan, rep, agents, byID)
	rep.Errors = append(rep.Errors, errs...)
	// Saved before the messages go out: one that fails is not repeated
	// every minute.
	if len(news) > 0 || len(rep.Reloaded) > 0 {
		if err := a.saveRotation(st); err != nil {
			return rep, err
		}
	}
	for _, n := range news {
		if err := a.paseoSend(ctx, n.parent, n.text); err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("telling %s about %s: %v", n.parent, n.child, err))
			continue
		}
		rep.Told = append(rep.Told, n.parent)
	}
	return rep, nil
}

// loginBack picks, from this machine's stopped Codex agents, those that
// stopped with a login error before the live login was last renewed: a
// sign-in made since (on the desk or in a terminal), or a renewal that shows
// the login works again. A restart fixes them, because Codex keeps the
// tokens it started with. One that fails again stopped after the renewal and
// is left alone, so a login that is still broken never loops.
func loginBack(live codexacct.Identity, agents []rotAgent) []rotAgent {
	var out []rotAgent
	if live.LastRefresh.IsZero() {
		return nil
	}
	for _, ag := range agents {
		if ag.Login && !ag.Turn.IsZero() && live.LastRefresh.After(ag.Turn) {
			out = append(out, ag)
		}
	}
	return out
}

// codexLoginBack restarts the agents loginBack picks among those with
// auto-continue on, and tells them to carry on. It runs whatever
// codex.rotation says: agent-quotas' auto-continue resumes only agents
// stopped at a usage limit, so nothing else picks up a login error once the
// user has signed in again. Agents with auto-continue off wait for the
// user's Resume, which restarts them first (quotaAct).
func (a *App) codexLoginBack(ctx context.Context, stopped []QuotaAgent, dryRun bool) (rotReport, error) {
	home := a.codexHome()
	if _, err := codexacct.SyncBack(home); err != nil {
		return rotReport{}, fmt.Errorf("saving the live login: %v", err)
	}
	live, ok := codexacct.Live(home)
	if !ok {
		return rotReport{}, nil
	}
	agents, byID := a.rotationAgents(stopped)
	rep := rotReport{}
	for _, ag := range loginBack(live, agents) {
		if !ag.AutoContinue {
			continue
		}
		rep.Plan.Reload = append(rep.Plan.Reload, ag.ID)
		if dryRun {
			continue
		}
		if err := a.paseoReload(ctx, ag.ID); err != nil {
			rep.Errors = append(rep.Errors, "restarting "+ag.ID+": "+err.Error())
			continue
		}
		rep.Reloaded = append(rep.Reloaded, ag.ID)
		data := promptData(byID[ag.ID])
		data.Auto = true
		text, err := prompts.Render(a.promptsDir(), "resume-agent.md", data)
		if err == nil {
			err = a.paseoSend(ctx, ag.ID, text)
		}
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("resuming %s: %v", ag.ID, err))
			continue
		}
		rep.Resumed = append(rep.Resumed, ag.ID)
	}
	return rep, nil
}

// rotationOn reports whether the setting codex.rotation is on.
func (a *App) rotationOn() bool {
	d, err := a.load()
	if err != nil {
		return false
	}
	r, err := a.settings(d)
	if err != nil {
		return false
	}
	v, _ := r.Resolve("codex.rotation", "", settings.Any)
	return v == "on"
}

// rotateCodex is the server's pass: first the agents a new login fixes
// (codexLoginBack), then rotation, only with the setting on. Both act only
// where agent-quotas says which account each stopped agent is on.
func (s *server) rotateCodex(ctx context.Context) {
	app, _, _ := s.userApp()
	// The cheap check first: most machines store no Codex account.
	accounts, err := codexacct.List(app.codexHome())
	if err != nil || len(accounts) == 0 {
		return
	}
	list, err := s.ownStopped(ctx, nil, 30*time.Second)
	if err != nil {
		return // no stopped list (no stopped_command, or it failed): nothing to go by
	}
	list.Agents = app.codexSeatsOf(ctx, list.Agents)
	back, err := app.codexLoginBack(ctx, list.Agents, false)
	if err != nil {
		fmt.Fprintf(s.logger, "agent-desk: Codex login back: %v\n", err)
	}
	if len(back.Reloaded) > 0 {
		fmt.Fprintf(s.logger, "agent-desk: Codex login back: restarted %d agents stopped by a login error, resumed %d.\n", len(back.Reloaded), len(back.Resumed))
		s.expireQuota()
	}
	for _, e := range back.Errors {
		fmt.Fprintf(s.logger, "agent-desk: Codex login back: %s\n", e)
	}
	if len(accounts) < 2 || !app.rotationOn() {
		return
	}
	// Rotation must not restart again an agent just resumed.
	rest := list.Agents[:0:0]
	for _, q := range list.Agents {
		if !slices.Contains(back.Reloaded, q.Paseo) {
			rest = append(rest, q)
		}
	}
	rep, err := app.codexRotate(ctx, rest, false)
	if err != nil {
		fmt.Fprintf(s.logger, "agent-desk: Codex rotation: %v\n", err)
		return
	}
	if rep.Swapped {
		last := rep.Plan
		fmt.Fprintf(s.logger, "agent-desk: Codex rotation: %s is spent (%s); now on %s. Restarted %d agents, resumed %d.\n",
			last.Active, last.Spent.Why, last.SwapTo, len(rep.Reloaded), len(rep.Resumed))
	} else if len(rep.Reloaded) > 0 {
		fmt.Fprintf(s.logger, "agent-desk: Codex rotation: restarted %d agents that were on an older account, resumed %d.\n", len(rep.Reloaded), len(rep.Resumed))
	}
	for _, e := range rep.Errors {
		fmt.Fprintf(s.logger, "agent-desk: Codex rotation: %s\n", e)
	}
	if rep.Swapped || len(rep.Reloaded) > 0 {
		s.expireQuota()
	}
}

// withSeats is the stopped agents with the account each is on.
func (a *App) withSeats(ctx context.Context, stopped []QuotaAgent) ([]QuotaAgent, error) {
	seats, err := a.seats(ctx)
	if err != nil {
		return nil, err
	}
	for i := range stopped {
		if seat, ok := seatFor(seats, stopped[i].Paseo, stopped[i].LastActive); ok {
			stopped[i].Seat = &seat
		}
	}
	return a.codexSeatsOf(ctx, stopped), nil
}

// cmdCodexRotate is `agent-desk codex rotate [--dry-run] [--format json]`:
// one pass now, whatever the setting says.
func (a *App) cmdCodexRotate(args []string) error {
	o, err := parse(args, []string{"dry-run"}, []string{"format"}, 0, 0)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	stopped, err := a.quotaLoad()
	if err != nil {
		return err
	}
	if stopped, err = a.withSeats(ctx, stopped); err != nil {
		return fmt.Errorf("rotation needs agent-quotas, to know which account each stopped agent is on: %v", err)
	}
	back, err := a.codexLoginBack(ctx, stopped, o.bools["dry-run"])
	if err != nil {
		return err
	}
	rest := stopped[:0:0]
	for _, q := range stopped {
		if !slices.Contains(back.Plan.Reload, q.Paseo) {
			rest = append(rest, q)
		}
	}
	rep, err := a.codexRotate(ctx, rest, o.bools["dry-run"])
	if err != nil {
		return err
	}
	if o.vals["format"] == "json" {
		return json.NewEncoder(a.Stdout).Encode(map[string]rotReport{"login_back": back, "rotation": rep})
	}
	if n := len(back.Plan.Reload); n > 0 && o.bools["dry-run"] {
		fmt.Fprintf(a.Stdout, "Would restart and resume %d agents stopped by a login error before the last sign-in: %s\n", n, strings.Join(back.Plan.Reload, " "))
	}
	if len(back.Reloaded) > 0 {
		fmt.Fprintf(a.Stdout, "Restarted %d agents stopped by a login error, resumed %d.\n", len(back.Reloaded), len(back.Resumed))
	}
	for _, e := range back.Errors {
		fmt.Fprintln(a.Stderr, e)
	}
	plan := rep.Plan
	would := func(done, planned string) string {
		if o.bools["dry-run"] || !rep.Swapped {
			return planned
		}
		return done
	}
	switch {
	case rep.Accounts < 2:
		fmt.Fprintf(a.Stdout, "Rotation needs at least two Codex accounts signed in here; there %s.\n", map[bool]string{true: "is one", false: "are none"}[rep.Accounts == 1])
	case plan.Active == "" && plan.SwapTo == "":
		fmt.Fprintln(a.Stdout, "No stored Codex account is active, and nothing calls for a switch.")
	case plan.Spent == nil:
		fmt.Fprintf(a.Stdout, "Account %s is active and has not run out.\n", plan.Active)
	case plan.SwapTo != "":
		fmt.Fprintf(a.Stdout, "Account %s is spent (%s). %s %s.\n", plan.Active, plan.Spent.Why, would("Switched to", "Would switch to"), plan.SwapTo)
	default:
		fmt.Fprintf(a.Stdout, "Account %s is spent (%s). %s\n", plan.Active, plan.Spent.Why, plan.Note)
	}
	if n := len(plan.Reload); n > 0 && o.bools["dry-run"] {
		fmt.Fprintf(a.Stdout, "Would restart %d agents that are on an older account: %s\n", n, strings.Join(plan.Reload, " "))
	}
	if len(rep.Reloaded) > 0 {
		fmt.Fprintf(a.Stdout, "Restarted %d agents, resumed %d.\n", len(rep.Reloaded), len(rep.Resumed))
	}
	for _, e := range rep.Errors {
		fmt.Fprintln(a.Stderr, e)
	}
	return nil
}
