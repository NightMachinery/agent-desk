package cli

// Quota reserve: the setting quota.reserve keeps the last share of some
// accounts' quota (10% of each window by default) for the user's own chats,
// which never run through Paseo. Once a window of such an account is used
// past its share, the account counts as spent for every Paseo agent:
//
//   - each machine's server interrupts its running agents on the account
//     (`paseo agent stop`) and holds them (<desk>/quota-reserve.json);
//   - Codex rotation takes the account for spent (codexQuotas), so with
//     codex.rotation on the active login moves to an account below its
//     reserve;
//   - agent-quotas is told the accounts past their reserve (PUT /v1/holds),
//     so its auto-continue does not resume onto one an agent stopped at
//     its limit;
//   - a held agent is resumed once the account it is on is clear again: its
//     window reset, or (Codex) agent-quotas now seats it on another account,
//     in which case its process is restarted first to load that login.
//
// An interrupted turn leaves no error in the Paseo record, so neither the
// stopped notices nor agent-quotas' auto-continue see a held agent: the
// desk resumes it, if auto-continue is on for it. One with auto-continue off
// stays held, marked waiting, until it runs again.
//
// agent-quotas reads Codex every few minutes; an account within
// reserveNear points of its line is read again every pass, so a busy agent
// overshoots the line by little.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/prompts"
	"github.com/NightMachinery/agent-desk/internal/reserve"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

const (
	reserveEvery = time.Minute
	// reserveNear: an account this many points below its line is read
	// again each pass, once its reading is reserveStale old.
	reserveNear  = 5.0
	reserveStale = 50 * time.Second
	reserveStop  = 30 * time.Second
)

// reserveReach is an account past its reserve: Why says which window, and
// Until when the last such window resets (zero when no reset is known).
type reserveReach struct {
	Why   string    `json:"why"`
	Until time.Time `json:"until"`
}

// reserveHeld is an agent the desk interrupted for a reserve: the account it
// was on then, and since when.
type reserveHeld struct {
	Paseo   string    `json:"paseo"`
	Title   string    `json:"title,omitempty"`
	Account string    `json:"account"`
	Why     string    `json:"why"`
	At      time.Time `json:"at"`
	// Waiting: its account is clear, but auto-continue is off for it, so
	// it waits for the user.
	Waiting bool `json:"waiting,omitempty"`
}

type reserveState struct {
	Held []reserveHeld `json:"held"`
}

// reserveReport is what one pass did (or, dry, would do).
type reserveReport struct {
	Specs   map[string]reserve.Spec `json:"specs"`
	Reached map[string]reserveReach `json:"reached"`
	Read    []string                `json:"read,omitempty"`
	Paused  []string                `json:"paused,omitempty"`
	Resumed []string                `json:"resumed,omitempty"`
	Dropped []string                `json:"dropped,omitempty"`
	Held    []reserveHeld           `json:"held"`
	Errors  []string                `json:"errors,omitempty"`
}

// reserveSpecs is the setting quota.reserve.
func (a *App) reserveSpecs() (map[string]reserve.Spec, error) {
	d, err := a.load()
	if err != nil {
		return nil, err
	}
	r, err := a.settings(d)
	if err != nil {
		return nil, err
	}
	v, _ := r.Resolve("quota.reserve", "", settings.Any)
	return reserve.Parse(v)
}

// reserveReached names the accounts past their reserve: some account-wide
// window used at least 100 minus its share, and not yet reset.
func reserveReached(specs map[string]reserve.Spec, accounts []keeper.Account, now time.Time) map[string]reserveReach {
	out := map[string]reserveReach{}
	for _, acc := range accounts {
		spec, ok := specs[acc.ID]
		if !ok {
			continue
		}
		var whys []string
		var until time.Time
		for _, w := range acc.Windows {
			pct := spec.Pct(w.Window)
			if w.Scope != "account" || w.UsedPercent == nil || pct <= 0 || *w.UsedPercent < 100-pct {
				continue
			}
			reset := unixOf(w.ResetsAt)
			if !reset.IsZero() && !reset.After(now) {
				continue // it has reset since the reading
			}
			whys = append(whys, fmt.Sprintf("%s at %.0f%%, past the %s%% kept", w.Window, *w.UsedPercent, trimNum(pct)))
			if reset.After(until) {
				until = reset
			}
		}
		if len(whys) > 0 {
			out[acc.ID] = reserveReach{Why: strings.Join(whys, "; "), Until: until}
		}
	}
	return out
}

// reserveNearing names the accounts with a reserve within reserveNear points
// of their line, not past it, whose reading is older than reserveStale.
func reserveNearing(specs map[string]reserve.Spec, accounts []keeper.Account, reached map[string]reserveReach, now time.Time) []string {
	var out []string
	for _, acc := range accounts {
		spec, ok := specs[acc.ID]
		if !ok || reached[acc.ID].Why != "" || acc.Verdict == "blocked" {
			continue
		}
		if f := unixOf(acc.FetchedAt); !f.IsZero() && now.Sub(f) < reserveStale {
			continue
		}
		for _, w := range acc.Windows {
			pct := spec.Pct(w.Window)
			if w.Scope == "account" && w.UsedPercent != nil && pct > 0 && *w.UsedPercent >= 100-pct-reserveNear {
				out = append(out, acc.ID)
				break
			}
		}
	}
	return out
}

func trimNum(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.1f", f), "0"), ".")
}

func (a *App) reservePath() string { return filepath.Join(a.Home, "quota-reserve.json") }

func (a *App) loadReserve() reserveState {
	var st reserveState
	if b, err := os.ReadFile(a.reservePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func (a *App) saveReserve(st reserveState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.reservePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.reservePath())
}

// reserveAccounts reads the accounts, first having agent-quotas read again
// those near their line (not when dry).
func (a *App) reserveAccounts(ctx context.Context, client keeper.Client, specs map[string]reserve.Spec, dryRun bool) ([]keeper.Account, []string, error) {
	accounts, err := client.Accounts(ctx)
	if err != nil {
		return nil, nil, err
	}
	near := reserveNearing(specs, accounts, reserveReached(specs, accounts, a.Now()), a.Now())
	if len(near) == 0 || dryRun {
		return accounts, nil, nil
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := client.Refresh(rctx, near...); err != nil {
		return accounts, nil, nil // the older reading will do
	}
	if again, err := client.Accounts(ctx); err == nil {
		accounts = again
	}
	return accounts, near, nil
}

// reservePass is one pass on this machine: interrupt the running agents on
// accounts past their reserve, and resume the held ones whose account is
// clear.
func (a *App) reservePass(ctx context.Context, dryRun bool) (reserveReport, error) {
	rep := reserveReport{Reached: map[string]reserveReach{}}
	specs, err := a.reserveSpecs()
	if err != nil {
		return rep, err
	}
	rep.Specs = specs
	unlock, err := a.deskLockDir("quota-reserve.lock")
	if err != nil {
		return rep, err
	}
	defer unlock()
	st := a.loadReserve()
	rep.Held = st.Held
	if len(specs) == 0 && len(st.Held) == 0 {
		return rep, nil
	}
	client, err := a.keeperClient()
	if err != nil {
		return rep, err
	}
	accounts, read, err := a.reserveAccounts(ctx, client, specs, dryRun)
	if err != nil {
		return rep, err
	}
	rep.Read = read
	now := a.Now()
	rep.Reached = reserveReached(specs, accounts, now)
	if !dryRun {
		if err := client.SetHolds(ctx, reserveHolds(rep.Reached)); err != nil && !holdsUnsupported(err) {
			rep.Errors = append(rep.Errors, fmt.Sprintf("telling agent-quotas: %v", err))
		}
	}
	list, err := client.Agents(ctx, true)
	if err != nil {
		return rep, err
	}
	agents := map[string]keeper.Agent{}
	for _, ag := range list.Agents {
		agents[ag.ID] = ag
	}
	records := map[string]ident.PaseoAgent{}
	for _, r := range ident.PaseoRecords(a.paseoHome()) {
		records[r.ID] = r
	}
	held := map[string]int{}
	for i, h := range st.Held {
		held[h.Paseo] = i
	}

	// Interrupt the running agents on an account past its reserve.
	paused := map[string]bool{}
	for _, ag := range list.Agents {
		rec, ok := records[ag.ID]
		if !ok || ag.Archived || rec.ArchivedAt != nil || rec.LastStatus != "running" || ag.Seat == nil {
			continue
		}
		reach, past := rep.Reached[ag.Seat.Account]
		if !past {
			continue
		}
		rep.Paused = append(rep.Paused, ag.ID)
		if dryRun {
			continue
		}
		sctx, cancel := context.WithTimeout(ctx, reserveStop)
		out, err := a.runExt(sctx, nil, "paseo", "agent", "stop", ag.ID)
		cancel()
		if err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("interrupting %s: %v: %s", ag.ID, err, clipLine(out, 200)))
			continue
		}
		paused[ag.ID] = true
		h := reserveHeld{Paseo: ag.ID, Title: rec.Title, Account: ag.Seat.Account, Why: reach.Why, At: now}
		if i, ok := held[ag.ID]; ok {
			st.Held[i] = h
		} else {
			held[ag.ID] = len(st.Held)
			st.Held = append(st.Held, h)
		}
	}

	// Resume the held agents whose account is clear.
	var keep []reserveHeld
	for _, h := range st.Held {
		if paused[h.Paseo] {
			keep = append(keep, h)
			continue
		}
		ag, ok := agents[h.Paseo]
		rec, have := records[h.Paseo]
		switch {
		case !ok || !have || ag.Archived || rec.ArchivedAt != nil:
			rep.Dropped = append(rep.Dropped, h.Paseo) // gone
			continue
		case rec.LastStatus == "running" || heldPromptedSince(rec, h.At):
			rep.Dropped = append(rep.Dropped, h.Paseo) // it ran again: someone else resumed it
			continue
		case ag.Seat == nil || ag.Seat.Verdict != "usable" || rep.Reached[ag.Seat.Account].Why != "":
			keep = append(keep, h) // its account is not clear yet
			continue
		case ag.AutoContinue == nil || !ag.AutoContinue.Enabled:
			h.Waiting = true
			keep = append(keep, h)
			continue
		}
		rep.Resumed = append(rep.Resumed, h.Paseo)
		if dryRun {
			continue
		}
		if err := a.reserveResume(ctx, h, ag, rec, now); err != nil {
			rep.Errors = append(rep.Errors, fmt.Sprintf("resuming %s: %v", h.Paseo, err))
			keep = append(keep, h)
		}
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].At.Before(keep[j].At) })
	rep.Held = keep
	if dryRun {
		return rep, nil
	}
	st.Held = keep
	return rep, a.saveReserve(st)
}

// reserveHolds is the accounts past their reserve as agent-quotas holds, so
// its auto-continue does not resume a stopped agent onto one.
func reserveHolds(reached map[string]reserveReach) []keeper.Hold {
	holds := []keeper.Hold{}
	for id, r := range reached {
		h := keeper.Hold{Account: id, Why: "quota reserve: " + r.Why}
		if !r.Until.IsZero() {
			until := r.Until
			h.Until = &until
		}
		holds = append(holds, h)
	}
	sort.Slice(holds, func(i, j int) bool { return holds[i].Account < holds[j].Account })
	return holds
}

// holdsUnsupported: an agent-quotas from before holds.
func holdsUnsupported(err error) bool {
	var api keeper.APIError
	return errors.As(err, &api) && (api.Status == http.StatusNotFound || api.Status == http.StatusMethodNotAllowed)
}

// heldPromptedSince reports whether an agent got a new turn after at.
func heldPromptedSince(rec ident.PaseoAgent, at time.Time) bool {
	t, err := time.Parse(time.RFC3339Nano, rec.LastUserMessageAt)
	return err == nil && t.After(at.Add(time.Second))
}

// reserveResume tells a held agent to carry on, restarting a Codex agent
// first when agent-quotas now seats it on another account (rotation moved
// its login), so its process loads that login.
func (a *App) reserveResume(ctx context.Context, h reserveHeld, ag keeper.Agent, rec ident.PaseoAgent, now time.Time) error {
	if strings.HasPrefix(ag.Seat.Account, "codex:") && ag.Seat.Account != h.Account {
		rctx, cancel := context.WithTimeout(ctx, rotationReloadWait)
		out, err := a.runExt(rctx, nil, "paseo", "agent", "reload", h.Paseo)
		cancel()
		if err != nil {
			return fmt.Errorf("restarting it: %v: %s", err, clipLine(out, 200))
		}
	}
	data := quotaPromptData{ID: h.Paseo, Title: rec.Title, Cwd: rec.Cwd, Parent: rec.Parent(), Nodes: []promptNode{}, Auto: true}
	if data.Title == "" {
		data.Title = "untitled"
	}
	data.Reserve = h.Account + ": " + h.Why
	data.Recheck = data.Parent != "" && now.Sub(h.At) > rotationResumeWithin
	text, err := prompts.Render(a.promptsDir(), "resume-agent.md", data)
	if err != nil {
		return err
	}
	return a.paseoSend(ctx, h.Paseo, text)
}

// deskLockDir takes a desk lock, making the desk directory first.
func (a *App) deskLockDir(name string) (func(), error) {
	if err := os.MkdirAll(a.Home, 0o700); err != nil {
		return nil, err
	}
	return a.deskLock(name)
}

// reserveLoop runs a pass every minute.
func (s *server) reserveLoop(ctx context.Context) {
	tick := time.NewTicker(reserveEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		app, _, _ := s.userApp()
		pctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		rep, err := app.reservePass(pctx, false)
		cancel()
		if err != nil && !errors.Is(err, keeper.ErrUnavailable) {
			fmt.Fprintf(s.logger, "agent-desk: quota reserve: %v\n", err)
			continue
		}
		for _, id := range rep.Paused {
			if acc := reserveAccountOf(rep, id); acc != "" {
				fmt.Fprintf(s.logger, "agent-desk: quota reserve: paused %s on %s (%s)\n", id, acc, rep.Reached[acc].Why)
			}
		}
		for _, id := range rep.Resumed {
			fmt.Fprintf(s.logger, "agent-desk: quota reserve: resumed %s\n", id)
		}
		for _, e := range rep.Errors {
			fmt.Fprintf(s.logger, "agent-desk: quota reserve: %s\n", e)
		}
		if len(rep.Paused)+len(rep.Resumed) > 0 {
			s.expireQuota()
		}
	}
}

// apiReserve is GET api/reserve: what a pass would do now on this machine
// (accounts past their reserve, the agents held), for the Settings page.
func (s *server) apiReserve(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	rep, err := app.reservePass(ctx, true)
	out := map[string]any{"value": reserve.Format(rep.Specs), "reached": rep.Reached, "held": rep.Held, "host": app.Host}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, out)
}

func reserveAccountOf(rep reserveReport, id string) string {
	for _, h := range rep.Held {
		if h.Paseo == id {
			return h.Account
		}
	}
	return ""
}

// cmdQuotaReserve is `agent-desk quota reserve [--dry-run] [--format json]`:
// one pass now, and what stands.
func (a *App) cmdQuotaReserve(args []string) error {
	o, err := parse(args, []string{"dry-run"}, []string{"format"}, 0, 0)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	rep, err := a.reservePass(ctx, o.bools["dry-run"])
	if err != nil {
		return err
	}
	if o.vals["format"] == "json" {
		return json.NewEncoder(a.Stdout).Encode(rep)
	}
	if len(rep.Specs) == 0 {
		fmt.Fprintln(a.Stdout, "No account keeps a reserve (setting quota.reserve is off).")
	} else {
		fmt.Fprintln(a.Stdout, "Reserve:", reserve.Format(rep.Specs))
	}
	var ids []string
	for id := range rep.Reached {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := rep.Reached[id]
		back := ""
		if !r.Until.IsZero() {
			back = ", clear at " + r.Until.Local().Format("Mon 15:04")
		}
		fmt.Fprintf(a.Stdout, "%s is past its reserve: %s%s\n", id, r.Why, back)
	}
	verb := func(done, would string) string {
		if o.bools["dry-run"] {
			return would
		}
		return done
	}
	if len(rep.Read) > 0 {
		fmt.Fprintf(a.Stdout, "Read again (near the line): %s\n", strings.Join(rep.Read, " "))
	}
	if len(rep.Paused) > 0 {
		fmt.Fprintf(a.Stdout, "%s %d agents: %s\n", verb("Paused", "Would pause"), len(rep.Paused), strings.Join(rep.Paused, " "))
	}
	if len(rep.Resumed) > 0 {
		fmt.Fprintf(a.Stdout, "%s %d agents: %s\n", verb("Resumed", "Would resume"), len(rep.Resumed), strings.Join(rep.Resumed, " "))
	}
	for _, h := range rep.Held {
		state := "until its account is clear"
		if h.Waiting {
			state = "its account is clear; auto-continue is off, so it waits for you"
		}
		fmt.Fprintf(a.Stdout, "Held: %s %s on %s since %s, %s\n", h.Paseo, h.Title, h.Account, h.At.Local().Format("15:04"), state)
	}
	for _, e := range rep.Errors {
		fmt.Fprintln(a.Stderr, e)
	}
	return nil
}
