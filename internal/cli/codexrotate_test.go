package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
)

var rotNow = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

func rotAccount(alias string, active bool, verdict string, until time.Time) CodexAccount {
	acc := CodexAccount{Account: codexacct.Account{Alias: alias, Active: active}}
	if verdict != "" {
		read := float64(rotNow.Add(-time.Minute).Unix())
		acc.Quota = &CodexQuota{Verdict: verdict, CheckedAt: &read}
		if !until.IsZero() {
			u := float64(until.Unix())
			acc.Quota.AvailableAt = &u
		}
	}
	return acc
}

// The active account a was activated an hour ago.
func rotState() rotationState {
	return rotationState{Active: "a", Since: rotNow.Add(-time.Hour)}
}

func TestPlanRotationNothingToDo(t *testing.T) {
	accounts := []CodexAccount{rotAccount("a", true, "usable", time.Time{}), rotAccount("b", false, "usable", time.Time{})}
	plan := planRotation(rotNow, accounts, nil, rotState())
	if plan.Active != "a" || plan.Spent != nil || plan.SwapTo != "" || len(plan.Reload) != 0 || plan.Note != "" {
		t.Fatalf("plan: %+v", plan)
	}
}

// A reading that says the active account is out switches before any agent
// fails, to an account known to have quota rather than one nobody read.
func TestPlanRotationBlockedReading(t *testing.T) {
	back := rotNow.Add(3 * time.Hour)
	accounts := []CodexAccount{
		rotAccount("a", false, "", time.Time{}),
		rotAccount("b", true, "blocked", back),
		rotAccount("c", false, "", time.Time{}),
		rotAccount("d", false, "usable", time.Time{}),
	}
	st := rotState()
	st.Active = "b"
	plan := planRotation(rotNow, accounts, nil, st)
	if plan.Spent == nil || !plan.Spent.Until.Equal(back) || plan.SwapTo != "d" {
		t.Fatalf("plan: %+v %+v", plan, plan.Spent)
	}
	// With no account known to have quota: the next one after the active.
	accounts[3] = rotAccount("d", false, "", time.Time{})
	if plan := planRotation(rotNow, accounts, nil, st); plan.SwapTo != "c" {
		t.Fatalf("round robin: %+v", plan)
	}
	// A reset that has passed no longer counts.
	accounts[1] = rotAccount("b", true, "blocked", rotNow.Add(-time.Minute))
	if plan := planRotation(rotNow, accounts, nil, st); plan.Spent != nil || plan.SwapTo != "" {
		t.Fatalf("a passed reset switched: %+v", plan)
	}
	// Blocked with no reset time: only a reading of this activation counts.
	accounts[1] = rotAccount("b", true, "blocked", time.Time{})
	if plan := planRotation(rotNow, accounts, nil, st); plan.SwapTo != "c" || !plan.Spent.Until.Equal(rotNow.Add(rotationSpentFor)) {
		t.Fatalf("blocked, no reset: %+v", plan)
	}
	st.Since = rotNow // activated after the reading
	if plan := planRotation(rotNow, accounts, nil, st); plan.Spent != nil {
		t.Fatalf("an old reading switched: %+v", plan)
	}
}

// Which stops count against the active account.
func TestPlanRotationStaleCountedWaiting(t *testing.T) {
	accounts := []CodexAccount{rotAccount("a", true, "", time.Time{}), rotAccount("b", false, "", time.Time{})}
	st := rotState()
	since := st.Since
	agents := []rotAgent{
		// Created before the activation, never restarted: on an older account.
		{ID: "stale", Created: since.Add(-time.Hour), Turn: since.Add(10 * time.Minute)},
		// Restarted before the activation: stale again.
		{ID: "stale-again", Created: since.Add(-time.Hour), Turn: since.Add(10 * time.Minute)},
		// Restarted on this account, has not run since: waits.
		{ID: "waiting", Created: since.Add(-time.Hour), Turn: since.Add(-time.Minute)},
	}
	st.Reloaded = map[string]time.Time{"stale-again": since.Add(-time.Minute), "waiting": since.Add(time.Minute)}
	plan := planRotation(rotNow, accounts, agents, st)
	if strings.Join(plan.Reload, ",") != "stale,stale-again" || len(plan.Counted) != 0 || plan.Spent != nil || plan.SwapTo != "" {
		t.Fatalf("stale agents: %+v", plan)
	}
	agents = append(agents,
		// Restarted on this account, then its next turn stopped: counted.
		rotAgent{ID: "ran-again", Created: since.Add(-time.Hour), Turn: since.Add(20 * time.Minute)},
		// Created on this account: counted.
		rotAgent{ID: "new", Created: since.Add(30 * time.Minute), Turn: since.Add(30 * time.Minute)},
	)
	st.Reloaded["ran-again"] = since.Add(5 * time.Minute)
	plan = planRotation(rotNow, accounts, agents, st)
	if strings.Join(plan.Counted, ",") != "ran-again,new" || plan.SwapTo != "b" ||
		plan.Spent == nil || plan.Spent.Why != "an agent stopped at its usage limit" || !plan.Spent.Until.Equal(rotNow.Add(rotationSpentFor)) {
		t.Fatalf("counted agents: %+v %+v", plan, plan.Spent)
	}
	// Only login errors: the account's login is dead, for longer.
	plan = planRotation(rotNow, accounts, []rotAgent{{ID: "new", Created: since.Add(time.Minute), Turn: since.Add(time.Minute), Login: true}}, st)
	if plan.Spent == nil || plan.Spent.Why != "sign in again" || !plan.Spent.Until.Equal(rotNow.Add(rotationLoginFor)) || plan.SwapTo != "b" {
		t.Fatalf("login error: %+v %+v", plan, plan.Spent)
	}
}

// Accounts that cannot take over are passed by; with none left, nothing is
// switched and the note says which one is back first.
func TestPlanRotationNoCandidate(t *testing.T) {
	back := rotNow.Add(2 * time.Hour)
	broken := rotAccount("d", false, "usable", time.Time{})
	broken.Problem = "no ChatGPT login in it"
	accounts := []CodexAccount{
		rotAccount("a", true, "blocked", rotNow.Add(5*time.Hour)),
		rotAccount("b", false, "blocked", back),
		rotAccount("c", false, "usable", time.Time{}),
		broken,
	}
	st := rotState()
	st.Spent = map[string]rotationSpent{"c": {Until: rotNow.Add(3 * time.Hour), Why: "out of quota"}}
	plan := planRotation(rotNow, accounts, nil, st)
	if plan.SwapTo != "" || !strings.Contains(plan.Note, "Every Codex account here is out of quota. b is back first") {
		t.Fatalf("plan: %+v", plan)
	}
	// Once b's reset has passed it takes over.
	if plan := planRotation(back.Add(time.Minute), accounts, nil, st); plan.SwapTo != "b" {
		t.Fatalf("after b's reset: %+v", plan)
	}
}

func TestPlanRotationBrake(t *testing.T) {
	accounts := []CodexAccount{rotAccount("a", true, "blocked", rotNow.Add(time.Hour)), rotAccount("b", false, "usable", time.Time{})}
	st := rotState()
	for i := 0; i < rotationMaxPerHour; i++ {
		st.Swaps = append(st.Swaps, rotationSwap{At: rotNow.Add(-time.Duration(i) * time.Minute), From: "b", To: "a", Why: "out of quota"})
	}
	if plan := planRotation(rotNow, accounts, nil, st); plan.SwapTo != "" || !strings.Contains(plan.Note, "Rotation paused") {
		t.Fatalf("plan: %+v", plan)
	}
	// Switches by hand and old ones do not count.
	st.Swaps[0].Why, st.Swaps[1].At = rotationByHand, rotNow.Add(-2*time.Hour)
	if plan := planRotation(rotNow, accounts, nil, st); plan.SwapTo != "b" {
		t.Fatalf("plan: %+v", plan)
	}
}

func TestNormalizeRotation(t *testing.T) {
	st := rotationState{Active: "a", Since: rotNow.Add(-time.Hour),
		Spent:    map[string]rotationSpent{"b": {Until: rotNow.Add(-time.Minute)}, "c": {Until: rotNow.Add(time.Minute)}},
		Reloaded: map[string]time.Time{"old": rotNow.Add(-2 * time.Hour), "new": rotNow.Add(-time.Minute)}}
	normalizeRotation(&st, "a", rotNow)
	if !st.Since.Equal(rotNow.Add(-time.Hour)) || len(st.Spent) != 1 || len(st.Reloaded) != 1 || st.Reloaded["new"].IsZero() {
		t.Fatalf("same account: %+v", st)
	}
	// Someone switched outside the desk: every process may be on an older
	// account.
	normalizeRotation(&st, "c", rotNow)
	if st.Active != "c" || !st.Since.Equal(rotNow) || len(st.Reloaded) != 0 {
		t.Fatalf("another account: %+v", st)
	}
}

// rotationFixture is a machine with accounts a (active) and b, and one
// Codex agent stopped at its usage limit a few minutes ago.
type rotationFixture struct {
	h       *harness
	home    string
	agent   string
	quota   map[string]string // alias -> the account's JSON for agent-quotas
	refresh int
	parent  string // the agent's Paseo parent, "" for none
}

func newRotationFixture(t *testing.T) *rotationFixture {
	t.Helper()
	h := newHarness(t)
	f := &rotationFixture{h: h, home: filepath.Join(h.home, ".codex"), agent: "66666666-0000-4000-8000-00000000000a"}
	must(t, os.MkdirAll(f.home, 0o700))
	storeCodexAccount(t, f.home, "a", "ann")
	storeCodexAccount(t, f.home, "b", "bob")
	f.quota = map[string]string{
		"a": `{"id":"codex:a","verdict":"blocked","blocked_until":4102444800,"fetched_at":4000000000}`,
		"b": `{"id":"codex:b","verdict":"usable","fetched_at":4000000000}`,
	}
	f.record(h.now.Add(-48*time.Hour), h.now.Add(-5*time.Minute))
	socket := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		active, _ := codexacct.Active(f.home)
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/refresh":
			f.refresh++
			w.Write([]byte(`{}`))
		case r.URL.Path == "/v1/accounts":
			fmt.Fprintf(w, `{"accounts":[%s,%s]}`, f.quota["a"], f.quota["b"])
		case r.URL.Path == "/v1/agents":
			fmt.Fprintf(w, `{"keeper_enabled":true,"agents":[{"id":%q,"seat":{"account":"codex:%s","verdict":"blocked"}}]}`, f.agent, active)
		default:
			http.NotFound(w, r)
		}
	})
	writeConfig(t, h, fmt.Sprintf("[keeper]\nsocket = %q\n[quota]\nstopped_command = 'printf STOPPED'\nauto_continue_command = 'printf AUTO'\n", socket))
	h.respond = func(name string, args []string) (string, error) {
		switch {
		case name == "sh" && args[1] == "printf STOPPED":
			return f.agent + "\n", nil
		case name == "sh" && args[1] == "printf AUTO" && args[3] == "list":
			return f.agent + "\t~/.paseo\tcodex/a\twatching\n", nil
		}
		return "{}", nil
	}
	return f
}

// record writes the agent's Paseo record: created then, and the prompt of
// its stopped turn arrived at turn.
func (f *rotationFixture) record(created, turn time.Time) {
	f.h.t.Helper()
	rec := map[string]any{
		"id": f.agent, "title": "Codex worker", "provider": "codex", "labels": map[string]string{},
		"createdAt": created.UTC().Format(time.RFC3339Nano), "lastUserMessageAt": turn.UTC().Format(time.RFC3339Nano),
		"lastActivityAt": turn.UTC().Format(time.RFC3339Nano),
	}
	if f.parent != "" {
		rec["labels"] = map[string]string{"paseo.parent-agent-id": f.parent}
	}
	b, _ := json.Marshal(rec)
	dir := filepath.Join(f.h.paseo, "agents", "Users-example-code")
	must(f.h.t, os.MkdirAll(dir, 0o755))
	must(f.h.t, os.WriteFile(filepath.Join(dir, f.agent+".json"), b, 0o644))
}

func (f *rotationFixture) calls(sub string) int {
	n := 0
	for _, c := range *f.h.calls {
		if strings.Contains(c, sub) {
			n++
		}
	}
	return n
}

// One pass: the spent account is left, the stopped agent's process is
// restarted so it loads the new login, and it is told to carry on.
func TestCodexRotate(t *testing.T) {
	f := newRotationFixture(t)
	h := f.h

	out := h.ok(nil, "", "codex", "rotate", "--dry-run")
	if !strings.Contains(out, "Account a is spent (out of quota). Would switch to b.") {
		t.Fatalf("dry run: %s", out)
	}
	if active, _ := codexacct.Active(f.home); active != "a" || f.calls("paseo agent reload") != 0 {
		t.Fatal("a dry run changed something")
	}

	out = h.ok(nil, "", "codex", "rotate")
	if !strings.Contains(out, "Switched to b.") || !strings.Contains(out, "Restarted 1 agents, resumed 1.") {
		t.Fatalf("rotate: %s", out)
	}
	if active, _ := codexacct.Active(f.home); active != "b" {
		t.Fatalf("active %q", active)
	}
	if f.calls("paseo agent reload "+f.agent) != 1 || f.calls("paseo send --no-wait --json "+f.agent+" Continue: your last turn stopped at your usage limit") != 1 {
		t.Fatalf("calls: %v", *h.calls)
	}
	if f.refresh == 0 {
		t.Fatal("agent-quotas was not told to read Codex again")
	}
	accounts := h.ok(nil, "", "codex", "accounts")
	if !strings.Contains(accounts, "* b") || !strings.Contains(accounts, "out of quota until") {
		t.Fatalf("accounts:\n%s", accounts)
	}

	// The agent was restarted on b and has not run since: nothing to do.
	out = h.ok(nil, "", "codex", "rotate")
	if !strings.Contains(out, "Account b is active and has not run out.") || f.calls("paseo agent reload") != 1 {
		t.Fatalf("second pass: %s\n%v", out, *h.calls)
	}

	// Its next turn stops at the limit too, though b reads as usable: that
	// counts against b, and with a still out nothing is left to switch to.
	f.record(h.now.Add(-48*time.Hour), h.now.Add(time.Minute))
	out = h.ok(nil, "", "codex", "rotate")
	if !strings.Contains(out, "Account b is spent (an agent stopped at its usage limit). Every Codex account here is out of quota. b is back first") {
		t.Fatalf("third pass: %s", out)
	}
	if active, _ := codexacct.Active(f.home); active != "b" || f.calls("paseo agent reload") != 1 {
		t.Fatalf("it switched with nowhere to go: %v", *h.calls)
	}
	accounts = h.ok(nil, "", "codex", "accounts", "--format", "json")
	var m CodexMachine
	must(t, json.Unmarshal([]byte(accounts), &m))
	if m.Rotation == nil || !strings.Contains(m.Rotation.Note, "back first") || m.Rotation.Spent["b"] == 0 || m.Rotation.Last == nil || m.Rotation.Last.To != "b" {
		t.Fatalf("rotation state: %+v", m.Rotation)
	}
}

// An agent stopped long ago is resumed too: the restart clears its failed
// turn, so agent-quotas' auto-continue would never resume it. A subagent is
// told to check with its parent first.
func TestCodexRotateResumesOldStops(t *testing.T) {
	f := newRotationFixture(t)
	f.record(f.h.now.Add(-48*time.Hour), f.h.now.Add(-2*time.Hour))
	if out := f.h.ok(nil, "", "codex", "rotate"); !strings.Contains(out, "Restarted 1 agents, resumed 1.") {
		t.Fatalf("rotate: %s", out)
	}
	if f.calls("paseo send --no-wait --json "+f.agent+" Continue:") != 1 || f.calls("your parent agent") != 0 {
		t.Fatalf("calls: %v", *f.h.calls)
	}

	g := newRotationFixture(t)
	g.parent = "66666666-0000-4000-8000-0000000000ff"
	g.record(g.h.now.Add(-48*time.Hour), g.h.now.Add(-2*time.Hour))
	if out := g.h.ok(nil, "", "codex", "rotate"); !strings.Contains(out, "Restarted 1 agents, resumed 1.") {
		t.Fatalf("rotate: %s", out)
	}
	if g.calls("your parent agent, "+g.parent) != 1 {
		t.Fatalf("calls: %v", *g.h.calls)
	}
}

// An agent that was idle on the old account when someone switched by hand
// is only restarted and resumed: its stop says nothing about the new one.
func TestCodexRotateStaleAgentAfterManualSwitch(t *testing.T) {
	f := newRotationFixture(t)
	h := f.h
	f.quota["a"] = `{"id":"codex:a","verdict":"unknown"}`
	h.ok(nil, "", "codex", "use", "b")
	out := h.ok(nil, "", "codex", "rotate")
	if !strings.Contains(out, "Account b is active and has not run out.") || !strings.Contains(out, "Restarted 1 agents, resumed 1.") {
		t.Fatalf("rotate: %s", out)
	}
	if active, _ := codexacct.Active(f.home); active != "b" || f.calls("paseo agent reload "+f.agent) != 1 {
		t.Fatalf("calls: %v", *h.calls)
	}
}

// The server rotates only while the setting is on.
func TestCodexRotationSetting(t *testing.T) {
	f := newRotationFixture(t)
	h := f.h
	s, _ := testServer(t, h)
	s.refreshSeats() // the server reads the seats in the background
	s.rotateCodex(t.Context())
	if active, _ := codexacct.Active(f.home); active != "a" || f.calls("paseo agent reload") != 0 {
		t.Fatal("it rotated with the setting off")
	}
	h.ok(nil, "", "pref", "set", "codex.rotation", "on")
	s.rotateCodex(t.Context())
	if active, _ := codexacct.Active(f.home); active != "b" || f.calls("paseo agent reload "+f.agent) != 1 {
		t.Fatalf("it did not rotate with the setting on: %v", *h.calls)
	}
	h.fails(nil, "", "on or off", "pref", "set", "codex.rotation", "maybe")
}

// With one account there is nothing to rotate between.
func TestCodexRotateOneAccount(t *testing.T) {
	f := newRotationFixture(t)
	must(t, codexacct.Remove(f.home, "b"))
	out := f.h.ok(nil, "", "codex", "rotate")
	if f.calls("paseo agent reload") != 0 || !strings.Contains(out, "needs at least two Codex accounts signed in here; there is one") {
		t.Fatalf("rotate: %s", out)
	}
}

// loginStop rewrites the fixture's agent as stopped by a login error, its
// failed turn at turn, and drops it from the usage-limit list.
func (f *rotationFixture) loginStop(turn time.Time) {
	f.h.t.Helper()
	rec := map[string]any{
		"id": f.agent, "title": "Codex worker", "provider": "codex", "labels": map[string]string{},
		"createdAt": turn.Add(-48 * time.Hour).UTC().Format(time.RFC3339Nano), "lastUserMessageAt": turn.UTC().Format(time.RFC3339Nano),
		"lastActivityAt": turn.UTC().Format(time.RFC3339Nano),
		"lastError":      "Your access token could not be refreshed because your refresh token was already used. Please log out and sign in again.",
	}
	b, _ := json.Marshal(rec)
	must(f.h.t, os.WriteFile(filepath.Join(f.h.paseo, "agents", "Users-example-code", f.agent+".json"), b, 0o644))
	respond := f.h.respond
	f.h.respond = func(name string, args []string) (string, error) {
		if name == "sh" && args[1] == "printf STOPPED" {
			return "", nil
		}
		return respond(name, args)
	}
}

// An agent stopped by a login error before the live login was renewed is
// restarted and resumed, with rotation off; one that stopped after it is
// left alone, so a login that is still broken never loops.
func TestCodexLoginBack(t *testing.T) {
	f := newRotationFixture(t)
	h := f.h
	f.quota["a"] = `{"id":"codex:a","verdict":"usable","fetched_at":4000000000}`
	// The live login (a) was renewed 2026-12-01; the turn failed before.
	f.loginStop(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC))

	out := h.ok(nil, "", "codex", "rotate", "--dry-run")
	if !strings.Contains(out, "Would restart and resume 1 agents stopped by a login error before the last sign-in: "+f.agent) || f.calls("paseo agent reload") != 0 {
		t.Fatalf("dry run: %s\n%v", out, *h.calls)
	}
	out = h.ok(nil, "", "codex", "rotate")
	if !strings.Contains(out, "Restarted 1 agents stopped by a login error, resumed 1.") {
		t.Fatalf("pass: %s", out)
	}
	if f.calls("paseo agent reload "+f.agent) != 1 ||
		f.calls("paseo send --no-wait --json "+f.agent+" Continue: your last turn stopped with an error") != 1 ||
		f.calls("Auto-continue is on for you") != 1 {
		t.Fatalf("calls: %v", *h.calls)
	}
	// Rotation did not restart it a second time.
	if strings.Contains(out, "Restarted 1 agents, resumed") {
		t.Fatalf("rotation acted on it too: %s", out)
	}

	// It failed again after the renewal: that is rotation's business (the
	// login of a is broken), not a login that came back.
	f.loginStop(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	out = h.ok(nil, "", "codex", "rotate")
	if strings.Contains(out, "stopped by a login error") || f.calls("and the user has logged in again") != 1 {
		t.Fatalf("it looped: %s\n%v", out, *h.calls)
	}
}

// The user's Resume of a Codex agent stopped by a login error restarts its
// process first, so it reads the new login.
func TestQuotaResumeReloadsCodexLoginStop(t *testing.T) {
	f := newRotationFixture(t)
	f.loginStop(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC))
	out := f.h.ok(nil, "", "quota", "resume", f.agent)
	if !strings.Contains(out, "to carry on") || f.calls("paseo agent reload "+f.agent) != 1 || f.calls("The user asked you to resume") != 1 {
		t.Fatalf("%s\n%v", out, *f.h.calls)
	}
}

// A dismissed agent stays put, whatever the login or the account does.
func TestCodexLoginBackSkipsDismissed(t *testing.T) {
	f := newRotationFixture(t)
	f.loginStop(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC))
	f.h.ok(nil, "", "quota", "dismiss", f.agent)
	f.h.ok(nil, "", "codex", "rotate")
	if f.calls("paseo agent reload") != 0 {
		t.Fatalf("calls: %v", *f.h.calls)
	}
}

// A window that resets early (a global reset): the account read usable
// again is no longer spent until its old reset time; a mark from an agent
// stopping at its limit stays.
func TestRotationDropsReadBackMarks(t *testing.T) {
	old := rotNow.Add(55 * time.Hour)
	accounts := []CodexAccount{
		rotAccount("a", true, "usable", time.Time{}),
		rotAccount("b", false, "usable", time.Time{}),
		rotAccount("c", false, "blocked", old),
		rotAccount("d", false, "usable", time.Time{}),
	}
	st := rotState()
	st.Spent = map[string]rotationSpent{
		"a": {Until: old, Why: "out of quota"},
		"b": {Until: old, Why: "reserve reached"},
		"c": {Until: old, Why: "out of quota"},
		"d": {Until: rotNow.Add(20 * time.Minute), Why: "an agent stopped at its usage limit"},
	}
	st.dropReadBack(accounts)
	if _, ok := st.Spent["a"]; ok {
		t.Fatalf("a read usable, still spent: %+v", st.Spent)
	}
	if _, ok := st.Spent["b"]; ok {
		t.Fatalf("b read usable, still spent: %+v", st.Spent)
	}
	if _, ok := st.Spent["c"]; !ok {
		t.Fatalf("c still blocked, mark dropped: %+v", st.Spent)
	}
	if _, ok := st.Spent["d"]; !ok {
		t.Fatalf("an agent's stop dropped: %+v", st.Spent)
	}
}
