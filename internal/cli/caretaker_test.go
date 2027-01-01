package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// careFixture is two agents out of quota (one holding a desk node, one a
// subagent of a live coordinator holding none) and a care-taker to start.
type careFixture struct {
	h                         *harness
	env                       map[string]string
	stopped                   map[string]bool // what stopped_command lists
	seats                     map[string]*keeper.Seat
	fetched                   map[string]float64 // when the keeper read each account's usage
	lead, sub, coord, keeper_ string
	keeperSess                string
}

const (
	careLeadID  = "7a777777-0000-4000-8000-000000000001"
	careSubID   = "7b777777-0000-4000-8000-000000000002"
	careCoordID = "7c777777-0000-4000-8000-000000000003"
	careTakerID = "7d777777-0000-4000-8000-000000000004"
	sessD       = "00000000-dddd-4000-8000-00000000000d"
)

func newCareFixture(t *testing.T) *careFixture {
	h := newHarness(t)
	f := &careFixture{h: h, env: map[string]string{"PASEO_HOME": h.paseo},
		stopped: map[string]bool{careLeadID: true, careSubID: true},
		seats:   map[string]*keeper.Seat{}, fetched: map[string]float64{},
		lead: careLeadID, sub: careSubID, coord: careCoordID, keeper_: careTakerID, keeperSess: sessD}
	writePaseoRecord(t, h.paseo, careLeadID, sessA, "", "Eval lead")
	writePaseoRecord(t, h.paseo, careCoordID, sessC, "", "Coordinator")
	writePaseoRecord(t, h.paseo, careSubID, sessB, careCoordID, "Plot helper")
	writePaseoRecord(t, h.paseo, careTakerID, sessD, "", "care-taker Eval lead, Plot helper")
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/agents":
			var agents []keeper.Agent
			for id, seat := range f.seats {
				agents = append(agents, keeper.Agent{ID: id, Seat: seat})
			}
			writeJSON(w, keeper.List{Enabled: true, Agents: agents})
		case "/v1/accounts":
			accounts := []keeper.Account{}
			for id, at := range f.fetched {
				accounts = append(accounts, keeper.Account{ID: id, FetchedAt: &at})
			}
			writeJSON(w, map[string]any{"accounts": accounts})
		case "/v1/reserve":
			writeJSON(w, keeper.Reserve{})
		case "/v1/pauses":
			writeJSON(w, map[string]any{"paused": []keeper.Pause{}})
		default:
			t.Errorf("unexpected keeper request: %s", r.URL)
		}
	})
	cfg, err := os.ReadFile(filepath.Join(h.home, ".config", "agent-desk", "config.toml"))
	must(t, err)
	writeConfig(t, h, string(cfg)+"[quota]\nstopped_command = 'printf STOPPED'\n[tasks]\nlaunch_command = 'printf LAUNCH'\n")
	h.respond = func(name string, args []string) (string, error) {
		switch {
		case name == "sh" && args[1] == "printf STOPPED":
			out := ""
			for id, on := range f.stopped {
				if on {
					out += id + "\n"
				}
			}
			return out, nil
		case name == "sh" && args[1] == "printf LAUNCH":
			return careTakerID + "\n", nil
		}
		return "{}", nil
	}
	return f
}

// as is the environment of a Paseo agent's session.
func (f *careFixture) as(session, paseo string) map[string]string {
	env := f.h.as(session)
	env["PASEO_AGENT_ID"], env["PASEO_HOME"] = paseo, f.h.paseo
	return env
}

func (f *careFixture) blocked(id string, in time.Duration) {
	at := float64(f.h.now.Add(in).Unix())
	f.seats[id] = &keeper.Seat{Account: "claude:work", Verdict: "blocked", AvailableAt: &at}
}

// sent returns the paseo sends to id recorded since mark, and the new mark.
func (f *careFixture) sent(id string, mark int) ([]string, int) {
	var out []string
	calls := *f.h.calls
	for _, c := range calls[mark:] {
		if strings.HasPrefix(c, "paseo send --no-wait --json "+id+" ") {
			out = append(out, strings.TrimPrefix(c, "paseo send --no-wait --json "+id+" "))
		}
	}
	return out, len(calls)
}

func (f *careFixture) tick(t *testing.T) []string {
	t.Helper()
	out, errOut, code := f.h.run(f.env, "", "caretaker", "tick")
	if code != 0 {
		t.Fatalf("tick: %s", errOut)
	}
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func (f *careFixture) cares(t *testing.T) []Care {
	t.Helper()
	a, _, _ := f.h.app(f.env, "")
	cares, err := a.careLoad()
	must(t, err)
	return cares
}

// holder is the session holding node, "" when nobody does.
func (f *careFixture) holder(t *testing.T, node string) string {
	t.Helper()
	a, _, _ := f.h.app(f.env, "")
	d, err := a.load()
	must(t, err)
	e, ok := nodeHolder(d, node)
	if !ok {
		return ""
	}
	return sessionOf(e)
}

// The whole of a care: started for two agents, adopted, logged, a warning
// before the reset, the handback at it, and the care-taker told to go
// dormant once no ward remains.
func TestCaretaker(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	const node = "example-proj/r1/eval"
	h.ok(f.as(sessA, f.lead), "", "join", "r1/eval")
	f.blocked(f.lead, 2*time.Hour)
	f.blocked(f.sub, 5*time.Hour)

	// The prompt names both wards, the reset where the keeper knows it, the
	// desk node, the kin to tell, and the user's instructions.
	out := h.ok(f.env, "", "quota", "caretaker", f.lead, f.sub, "--note", "Only watch the jobs.", "--dry-run")
	for _, s := range []string{
		"a care-taker for 2 Paseo agents that stopped at a usage limit: your wards", "agent-desk caretaker adopt care-",
		"Eval lead (" + f.lead + ")", "Its quota returns at 12:00 (in 2h 0m)", "Desk node: " + node,
		"Plot helper (" + f.sub + ")", "It reports to Coordinator (" + f.coord + ")",
		"About 10 minutes before", "The user's instructions for this care:\n\nOnly watch the jobs.",
	} {
		if !strings.Contains(out, s) {
			t.Fatalf("prompt lacks %q:\n%s", s, out)
		}
	}
	if len(f.cares(t)) != 0 {
		t.Fatal("a dry run recorded a care")
	}
	// Only agents at a usage limit, and none covered already.
	h.fails(f.env, "", "is not a stopped agent", "quota", "caretaker", f.coord)

	out = h.ok(f.env, "", "quota", "caretaker", f.lead, f.sub, "--profile", "codex/gpt@high", "--note", "Only watch the jobs.")
	cares := f.cares(t)
	if len(cares) != 1 || len(cares[0].Wards) != 2 || cares[0].Caretaker.Paseo != f.keeper_ {
		t.Fatalf("care: %+v", cares)
	}
	care := cares[0].ID
	if !strings.Contains(out, "Started "+f.keeper_+" as care-taker for 2 agents (care "+care+")") {
		t.Fatalf("start: %s", out)
	}
	launched := false
	for _, c := range *h.calls {
		launched = launched || (strings.Contains(c, `"profile":"codex/gpt@high"`) && strings.Contains(c, `"display_id":"care-taker"`) &&
			strings.Contains(c, `"title":"Eval lead, Plot helper"`) && strings.Contains(c, "caretaker adopt "+care))
	}
	if !launched {
		t.Fatalf("launch: %v", *h.calls)
	}
	h.fails(f.env, "", "already has a care-taker", "quota", "caretaker", f.lead)
	if out := h.ok(f.env, "", "quota", "list"); !strings.Contains(out, "covered by care-taker Eval lead, Plot helper ("+f.keeper_+")") {
		t.Fatalf("list: %s", out)
	}

	// Adopt: the care-taker takes over the ward's node and can write there.
	taker := f.as(f.keeperSess, f.keeper_)
	h.fails(f.as(sessC, f.coord), "", "not a care-taker", "caretaker", "status")
	out = h.ok(taker, "", "caretaker", "adopt", care)
	if !strings.Contains(out, "You are the care-taker of "+care) || !strings.Contains(out, "nodes: "+node) || !strings.Contains(out, "Took over 1 node.") {
		t.Fatalf("adopt: %s", out)
	}
	if got := f.holder(t, node); got != f.keeperSess {
		t.Fatalf("node held by %q after adopt", got)
	}
	h.fails(f.as(sessC, f.coord), "", "the care of another session", "caretaker", "adopt", care)
	h.ok(taker, "Collected seed 4; table in results.md.", "tell", "--title", "Seed 4 done")
	h.fails(f.as(sessA, f.lead), "x", "taken over", "tell", "--title", "From the ward")

	// Notes go to each ward's own log, by id or its first characters.
	if out := h.ok(taker, "Collected seed 4.\nSeed 5 still runs (job 812).", "caretaker", "note", f.lead[:8]); !strings.Contains(out, "Noted for Eval lead (1 in its log)") {
		t.Fatalf("note: %s", out)
	}
	h.ok(taker, "", "caretaker", "note", f.sub, "Nothing", "to", "do", "yet.")
	h.fails(taker, "", "is not a ward", "caretaker", "note", f.coord, "x")
	if out := h.ok(taker, "", "caretaker", "status"); !strings.Contains(out, "Eval lead  covering, quota back at 12:00") ||
		!strings.Contains(out, "1 in its log, nodes "+node) {
		t.Fatalf("status: %s", out)
	}

	// Far from any reset, the watcher does nothing and sends nothing.
	mark := len(*h.calls)
	if lines := f.tick(t); lines != nil {
		t.Fatalf("an idle tick: %v", lines)
	}
	if msgs, _ := f.sent(f.keeper_, mark); len(msgs) != 0 {
		t.Fatalf("an idle tick sent: %v", msgs)
	}

	// Within the lead of the lead's reset: one warning to the care-taker.
	f.blocked(f.lead, 8*time.Minute)
	mark = len(*h.calls)
	f.tick(t)
	msgs, mark := f.sent(f.keeper_, mark)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "Eval lead ("+f.lead+"): its quota returns at 10:") ||
		!strings.Contains(msgs[0], "agent-desk caretaker note "+f.lead[:8]) || !strings.Contains(msgs[0], "You still cover: Eval lead") ||
		strings.Contains(msgs[0], "Plot helper ("+f.sub+"):") {
		t.Fatalf("warning: %v", msgs)
	}
	f.tick(t)
	if msgs, _ := f.sent(f.keeper_, mark); len(msgs) != 0 {
		t.Fatalf("warned twice: %v", msgs)
	}
	h.ok(taker, "", "caretaker", "note", f.lead, "Final:", "seed", "5", "finished;", "write", "the", "table", "next.")

	// Its quota is back: the node returns to its own session, the log is
	// filed as a notice there, the ward is sent the log, and the care-taker
	// is told to stop for it.
	f.seats[f.lead] = &keeper.Seat{Account: "claude:work", Verdict: "usable"}
	mark = len(*h.calls)
	lines := f.tick(t)
	if len(lines) != 1 || !strings.Contains(lines[0], "handed back to Eval lead (its quota is back)") {
		t.Fatalf("handback tick: %v", lines)
	}
	if got := f.holder(t, node); got != sessA {
		t.Fatalf("node held by %q after the handback", got)
	}
	toWard, _ := f.sent(f.lead, mark)
	if len(toWard) != 1 || !strings.Contains(toWard[0], "a care-taker agent (Paseo id "+f.keeper_+") covered") ||
		!strings.Contains(toWard[0], "Collected seed 4.\nSeed 5 still runs (job 812).") || !strings.Contains(toWard[0], "Final: seed 5 finished") ||
		!strings.Contains(toWard[0], "node "+node+" is yours again") || strings.Contains(toWard[0], "had no warning") {
		t.Fatalf("handback message: %v", toWard)
	}
	toTaker, mark := f.sent(f.keeper_, mark)
	if len(toTaker) != 1 || !strings.Contains(toTaker[0], "Eval lead ("+f.lead+") has its role back (its quota is back)") ||
		!strings.Contains(toTaker[0], "You still cover: Plot helper") || strings.Contains(toTaker[0], "no warning") {
		t.Fatalf("told the care-taker: %v", toTaker)
	}
	h.ok(f.as(sessA, f.lead), "Back.", "tell", "--title", "From the ward")
	h.fails(taker, "", "has its role back", "caretaker", "note", f.lead, "late")
	show := h.ok(nil, "", "show", "example-proj/r1", "--all")
	if !strings.Contains(show, "Care-taker covered Eval lead") {
		t.Fatalf("no care notice on the node:\n%s", show)
	}
	// Nothing is repeated at the next look.
	f.tick(t)
	if again, _ := f.sent(f.lead, mark); len(again) != 0 {
		t.Fatalf("handed back twice: %v", again)
	}

	// The second ward runs again on its own (the user resumed it): handed
	// back unwarned, and with no ward left the care-taker goes dormant.
	f.stopped[f.sub] = false
	setPaseoFailure(t, h.paseo, f.sub, "", h.now.Add(time.Minute).UTC().Format(time.RFC3339Nano), h.now.Add(time.Minute))
	mark = len(*h.calls)
	lines = f.tick(t)
	if len(lines) != 2 || !strings.Contains(lines[0], "handed back to Plot helper (it is running again)") || !strings.Contains(lines[1], "no ward remains") {
		t.Fatalf("second handback: %v", lines)
	}
	toWard, _ = f.sent(f.sub, mark)
	if len(toWard) != 1 || !strings.Contains(toWard[0], "Nothing to do yet.") || !strings.Contains(toWard[0], "had no warning") ||
		!strings.Contains(toWard[0], "paseo send "+f.keeper_) || strings.Contains(toWard[0], "yours again") {
		t.Fatalf("second handback message: %v", toWard)
	}
	toTaker, _ = f.sent(f.keeper_, mark)
	if len(toTaker) != 1 || !strings.Contains(toTaker[0], "You had no warning of this") || !strings.Contains(toTaker[0], "No ward remains: your care is over. If the user gave you other work") {
		t.Fatalf("dormant: %v", toTaker)
	}
	cares = f.cares(t)
	if cares[0].Done == "" || cares[0].Wards[0].State != careReturned || cares[0].Wards[1].State != careReturned {
		t.Fatalf("care at the end: %+v", cares[0])
	}
	if out := h.ok(f.env, "", "caretaker", "list"); !strings.Contains(out, "no care-taker is covering") {
		t.Fatalf("list at the end: %s", out)
	}
	if out := h.ok(f.env, "", "caretaker", "list", "--all"); !strings.Contains(out, care) || !strings.Contains(out, "returned (its quota is back)") {
		t.Fatalf("list --all: %s", out)
	}
}

// A ward missing from the stopped list for a moment keeps its care: it only
// counts as running again once it was prompted since the care began.
// setLastActive sets Paseo agent id's last activity in its record.
func setLastActive(t *testing.T, home, id string, at time.Time) {
	t.Helper()
	setPaseoField(t, home, id, "lastActivityAt", at.UTC().Format(time.RFC3339Nano))
}

// setPaseoField sets one field of agent id's stored Paseo record.
func setPaseoField(t *testing.T, home, id, key string, value any) {
	t.Helper()
	path := filepath.Join(home, "agents", "Users-example-code", id+".json")
	b, err := os.ReadFile(path)
	must(t, err)
	rec := map[string]any{}
	must(t, json.Unmarshal(b, &rec))
	rec[key] = value
	b, _ = json.Marshal(rec)
	must(t, os.WriteFile(path, b, 0o644))
}

// A usable verdict from usage read before the agent stopped at its limit
// predates the limit: its quota is not back. The care starts, and the
// watcher hands back only once the keeper has read the account since.
func TestCaretakerStaleUsable(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	h.ok(f.as(sessA, f.lead), "", "join", "r1/eval")
	setLastActive(t, h.paseo, f.lead, h.now.Add(-time.Minute))
	f.seats[f.lead] = &keeper.Seat{Account: "claude:work", Verdict: "usable"}
	f.fetched["claude:work"] = float64(h.now.Add(-5 * time.Minute).Unix())
	h.ok(f.env, "", "quota", "caretaker", f.lead)
	if lines := f.tick(t); len(lines) != 0 {
		t.Fatalf("handed back on usage read before the stop: %v", lines)
	}
	if w := f.cares(t)[0].Wards[0]; w.State != careCovering {
		t.Fatalf("ward %s after a stale verdict", w.State)
	}
	f.fetched["claude:work"] = float64(h.now.Unix())
	if lines := f.tick(t); len(lines) == 0 || !strings.Contains(lines[0], "handed back to Eval lead (its quota is back)") {
		t.Fatalf("no handback on fresh usage: %v", lines)
	}
}

// A care-taker that has itself stopped (Paseo records its last turn as an
// error, as at its own usage limit) finishes nothing and answers nothing:
// the handback tells the ward so, and does not suggest asking it.
func TestCaretakerStoppedItself(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	h.ok(f.as(sessA, f.lead), "", "join", "r1/eval")
	f.blocked(f.lead, time.Hour)
	h.ok(f.env, "", "quota", "caretaker", f.lead)
	h.ok(f.as(f.keeperSess, f.keeper_), "", "caretaker", "adopt", f.cares(t)[0].ID)
	setPaseoField(t, h.paseo, f.keeper_, "lastStatus", "error")
	f.stopped[f.keeper_] = true
	_, mark := f.sent(f.lead, 0)
	f.seats[f.lead] = &keeper.Seat{Account: "claude:work", Verdict: "usable"}
	f.tick(t)
	got, _ := f.sent(f.lead, mark)
	if len(got) != 1 || !strings.Contains(got[0], "The care-taker is not running now") || strings.Contains(got[0], "paseo send") {
		t.Fatalf("handback from a stopped care-taker: %q", got)
	}
	if told, _ := f.sent(f.keeper_, mark); len(told) != 0 {
		t.Fatalf("a care-taker at its limit was sent %q", told)
	}
	// One that runs is still the one to ask, when it had no warning.
	setPaseoField(t, h.paseo, f.keeper_, "lastStatus", "running")
	f.stopped[f.keeper_] = false
	h.ok(f.as(sessB, f.sub), "", "join", "r1/plot")
	f.blocked(f.sub, time.Hour)
	h.ok(f.env, "", "quota", "caretaker", f.sub)
	_, mark = f.sent(f.sub, 0)
	f.seats[f.sub] = &keeper.Seat{Account: "claude:work", Verdict: "usable"}
	f.tick(t)
	if got, _ := f.sent(f.sub, mark); len(got) != 1 || strings.Contains(got[0], "is not running now") || !strings.Contains(got[0], "paseo send") {
		t.Fatalf("handback from a running care-taker: %q", got)
	}
}

// --self: a Paseo agent the user started by hand becomes the care-taker. No
// launch_command runs; it adopts the ward's node and gets the brief.
func TestCaretakerSelf(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	const node = "example-proj/r1/eval"
	h.ok(f.as(sessA, f.lead), "", "join", "r1/eval")
	f.blocked(f.lead, 2*time.Hour)
	taker := f.as(f.keeperSess, f.keeper_)
	h.fails(taker, "", "cannot cover itself", "quota", "caretaker", "--self", f.keeper_)
	h.fails(f.env, "", "not a Paseo agent", "quota", "caretaker", "--self", f.lead)
	mark := len(*h.calls)
	out := h.ok(taker, "", "quota", "caretaker", "--self", f.lead)
	for _, c := range (*h.calls)[mark:] {
		if strings.Contains(c, "printf LAUNCH") {
			t.Fatal("--self ran launch_command")
		}
	}
	for _, s := range []string{"You are the care-taker of care-", "Took over 1 node.", "the adopt step is done", "Eval lead (" + f.lead + ")"} {
		if !strings.Contains(out, s) {
			t.Fatalf("output lacks %q:\n%s", s, out)
		}
	}
	if got := f.holder(t, node); got != f.keeperSess {
		t.Fatalf("node held by %q, want the care-taker", got)
	}
	cares := f.cares(t)
	if len(cares) != 1 || cares[0].Caretaker.Paseo != f.keeper_ || cares[0].Wards[0].State != careCovering {
		t.Fatalf("care: %+v", cares)
	}
	h.ok(taker, "", "caretaker", "note", f.lead[:8], "Watched", "the", "job.")
}

func TestSeatFor(t *testing.T) {
	stop := "2026-12-04T18:07:54.681Z"
	at := func(s string) *float64 {
		tm, _ := time.Parse(time.RFC3339Nano, s)
		v := float64(tm.UnixNano()) / 1e9
		return &v
	}
	seats := map[string]QuotaSeat{
		"before":  {Verdict: "usable", CheckedAt: at("2026-12-04T18:05:00Z")},
		"after":   {Verdict: "usable", CheckedAt: at("2026-12-04T18:10:05Z")},
		"blocked": {Verdict: "blocked", CheckedAt: at("2026-12-04T18:05:00Z")},
		"untimed": {Verdict: "usable"},
	}
	for id, want := range map[string]string{"before": "unknown", "after": "usable", "blocked": "blocked", "untimed": "usable"} {
		if got, ok := seatFor(seats, id, stop); !ok || got.Verdict != want {
			t.Errorf("%s: %q, want %q", id, got.Verdict, want)
		}
	}
	if _, ok := seatFor(seats, "none", stop); ok {
		t.Error("a seat for an agent the keeper did not name")
	}
}

func TestCaretakerStoppedListGlitch(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	h.ok(f.as(sessA, f.lead), "", "join", "r1/eval")
	setPaseoFailure(t, h.paseo, f.lead, "", h.now.Add(-time.Hour).UTC().Format(time.RFC3339Nano), h.now.Add(-time.Hour))
	h.ok(f.env, "", "quota", "caretaker", f.lead)
	care := f.cares(t)[0].ID
	h.ok(f.as(f.keeperSess, f.keeper_), "", "caretaker", "adopt", care)
	f.stopped[f.lead] = false
	mark := len(*h.calls)
	if lines := f.tick(t); lines != nil {
		t.Fatalf("a missing list entry ended the care: %v", lines)
	}
	if msgs, _ := f.sent(f.lead, mark); len(msgs) != 0 || f.cares(t)[0].Wards[0].State != careCovering {
		t.Fatalf("glitch: %v %+v", msgs, f.cares(t)[0].Wards[0])
	}
}

// A reset that passes with the ward still blocked (another window holds
// it): the care-taker is told to go on, and warned again before the new one.
func TestCaretakerStillOut(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	f.blocked(f.lead, 5*time.Minute)
	h.ok(f.env, "", "quota", "caretaker", f.lead)
	mark := len(*h.calls)
	f.tick(t)
	if msgs, _ := f.sent(f.keeper_, mark); len(msgs) != 1 || !strings.Contains(msgs[0], "its quota returns at") {
		t.Fatalf("warning: %v", msgs)
	}
	h.now = h.now.Add(10 * time.Minute)
	f.blocked(f.lead, 3*time.Hour)
	mark = len(*h.calls)
	f.tick(t)
	msgs, _ := f.sent(f.keeper_, mark)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "is still out of quota after the reset you were warned of; its quota now returns at 13:") ||
		!strings.Contains(msgs[0], "Go on covering it") {
		t.Fatalf("still out: %v", msgs)
	}
	if w := f.cares(t)[0].Wards[0]; w.State != careCovering || w.WarnedFor != 0 {
		t.Fatalf("ward after a passed reset: %+v", w)
	}
}

// Ending a care early, by the care-taker or the user: the nodes go back at
// once, and the log follows when the ward can run. An archived ward's care
// just ends.
func TestCaretakerRelease(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	const node = "example-proj/r1/eval"
	h.ok(f.as(sessA, f.lead), "", "join", "r1/eval")
	h.ok(f.env, "", "quota", "caretaker", f.lead, f.sub)
	care := f.cares(t)[0].ID
	taker := f.as(f.keeperSess, f.keeper_)
	h.ok(taker, "", "caretaker", "adopt", care)
	h.ok(taker, "", "caretaker", "note", f.lead, "Watched job 812; still running.")

	// The care-taker gives one back: told nothing itself, still covers one.
	mark := len(*h.calls)
	out := h.ok(taker, "", "caretaker", "release", f.lead[:8])
	if !strings.Contains(out, "Ended the care of Eval lead") || !strings.Contains(out, "You still cover 1.") {
		t.Fatalf("release: %s", out)
	}
	if got := f.holder(t, node); got != sessA {
		t.Fatalf("node held by %q after the release", got)
	}
	f.tick(t)
	if msgs, _ := f.sent(f.lead, mark); len(msgs) != 0 {
		t.Fatalf("a ward still at its limit was messaged: %v", msgs)
	}
	if msgs, _ := f.sent(f.keeper_, mark); len(msgs) != 0 {
		t.Fatalf("the care-taker was told of its own release: %v", msgs)
	}
	// A released ward can get a new care-taker; its old log still reaches it.
	if out := h.ok(f.env, "", "quota", "caretaker", f.lead, "--dry-run"); !strings.Contains(out, "Eval lead") {
		t.Fatalf("a released ward refused a new care: %s", out)
	}
	f.seats[f.lead] = &keeper.Seat{Account: "claude:work", Verdict: "usable"}
	mark = len(*h.calls)
	f.tick(t)
	toWard, _ := f.sent(f.lead, mark)
	if len(toWard) != 1 || !strings.Contains(toWard[0], "Watched job 812") || !strings.Contains(toWard[0], "stopped covering you at") {
		t.Fatalf("log after a release: %v", toWard)
	}
	if msgs, _ := f.sent(f.keeper_, mark); len(msgs) != 0 {
		t.Fatalf("told of a ward it had given back: %v", msgs)
	}

	// The user ends the other from the dashboard: the care-taker is told.
	_, hd := testServer(t, h)
	if _, body, _ := do(t, hd, "GET", "/api/quota?fresh=1", "", nil); !strings.Contains(body, `"care":{"id":"`+care+`"`) || !strings.Contains(body, `"state":"covering"`) {
		t.Fatalf("api care: %s", body)
	}
	mark = len(*h.calls)
	if code, body, _ := do(t, hd, "POST", "/api/quota", `{"action":"caretaker-release","id":"`+f.sub+`"}`, dashboard); code != 200 || !strings.Contains(body, "Ended the care of Plot helper") {
		t.Fatalf("api release: %d %s", code, body)
	}
	f.tick(t)
	msgs, _ := f.sent(f.keeper_, mark)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "The user ended your care of Plot helper") || !strings.Contains(msgs[0], "No ward remains") {
		t.Fatalf("user release: %v", msgs)
	}

	// Started from the dashboard, for an agent that is then archived.
	if code, body, _ := do(t, hd, "POST", "/api/quota", `{"action":"caretaker","targets":["`+f.sub+`"],"profile":"claude/opus","text":"Be brief."}`, dashboard); code != 200 || !strings.Contains(body, "as care-taker for 1 agent") {
		t.Fatalf("api start: %d %s", code, body)
	}
	cares := f.cares(t)
	if len(cares) != 2 || cares[1].Note != "Be brief." || cares[1].Profile != "claude/opus" {
		t.Fatalf("cares: %+v", cares)
	}
	archivePaseoRecord(t, h.paseo, f.sub)
	mark = len(*h.calls)
	f.tick(t)
	msgs, _ = f.sent(f.keeper_, mark)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "Plot helper ("+f.sub+") was archived") {
		t.Fatalf("archived ward: %v", msgs)
	}
	if w := f.cares(t)[1].Wards[0]; w.State != careGone {
		t.Fatalf("archived ward state: %+v", w)
	}
}

// An agent whose quota is back gets no care-taker; an archived care-taker's
// wards get their nodes back at once; and the care-taker's Paseo agent may
// adopt again from a new session.
func TestCaretakerEdges(t *testing.T) {
	f := newCareFixture(t)
	h := f.h
	const node = "example-proj/r1/eval"
	h.ok(f.as(sessA, f.lead), "", "join", "r1/eval")
	f.seats[f.sub] = &keeper.Seat{Account: "claude:work", Verdict: "usable"}
	h.fails(f.env, "", "Plot helper has quota again", "quota", "caretaker", f.lead, f.sub)
	if len(f.cares(t)) != 0 {
		t.Fatal("a refused start recorded a care")
	}
	h.ok(f.env, "", "quota", "caretaker", f.lead)
	care := f.cares(t)[0].ID
	h.ok(f.as(f.keeperSess, f.keeper_), "", "caretaker", "adopt", care)
	// The same Paseo agent in a new native session (its record names the
	// session it runs now): still the care-taker. A session it merely
	// started is not.
	const sessE = "00000000-eeee-4000-8000-00000000000e"
	again := f.as(sessE, f.keeper_)
	h.fails(again, "", "not through a subagent", "caretaker", "adopt", care)
	writePaseoRecord(t, h.paseo, careTakerID, sessE, "", "care-taker Eval lead")
	if out := h.ok(again, "", "caretaker", "adopt", care); !strings.Contains(out, "You are the care-taker of "+care) {
		t.Fatalf("adopt again: %s", out)
	}
	h.ok(again, "", "caretaker", "note", f.lead, "Still here.")

	archivePaseoRecord(t, h.paseo, f.keeper_)
	mark := len(*h.calls)
	lines := f.tick(t)
	if len(lines) != 1 || !strings.Contains(lines[0], "its care-taker was archived; ended the care of Eval lead") {
		t.Fatalf("archived care-taker: %v", lines)
	}
	if got := f.holder(t, node); got != sessA {
		t.Fatalf("node held by %q after the care-taker was archived", got)
	}
	if msgs, _ := f.sent(f.keeper_, mark); len(msgs) != 0 {
		t.Fatalf("an archived care-taker was messaged (that would revive it): %v", msgs)
	}
	if w := f.cares(t)[0].Wards[0]; w.State != careReleased || w.Why != "its care-taker was archived" {
		t.Fatalf("ward of an archived care-taker: %+v", w)
	}
	// Its log still reaches it when it runs again.
	f.seats[f.lead] = &keeper.Seat{Account: "claude:work", Verdict: "usable"}
	mark = len(*h.calls)
	f.tick(t)
	if msgs, _ := f.sent(f.lead, mark); len(msgs) != 1 || !strings.Contains(msgs[0], "Still here.") {
		t.Fatalf("log after an archived care-taker: %v", msgs)
	}
}

// The prompts fill with their editor samples, and the handback clips a long
// log to its newest entries.
func TestCaretakerPrompts(t *testing.T) {
	for _, name := range []string{"caretaker.md", "caretaker-wake.md", "caretaker-handback.md"} {
		sample, ok := reminderSamples[name]
		if !ok {
			t.Fatalf("no editor sample for %s", name)
		}
		b, _ := json.Marshal(sample)
		if len(b) < 10 {
			t.Fatalf("empty sample for %s", name)
		}
	}
	log := ""
	for i := 0; i < 400; i++ {
		log += "### 2026-12-04 10:00\n\n" + strings.Repeat("x", 60) + "\n\n"
	}
	log += "### 2026-12-04 11:00\n\nthe last one"
	tail, clipped := careLogTail(log, careLogInline)
	if !clipped || !strings.HasPrefix(tail, "### ") || !strings.HasSuffix(tail, "the last one") || len(tail) > careLogInline {
		t.Fatalf("tail: clipped=%v len=%d start=%q", clipped, len(tail), tail[:20])
	}
	if got, clipped := careLogTail("short", careLogInline); got != "short" || clipped {
		t.Fatalf("short log clipped")
	}
}
