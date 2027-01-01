package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// fakePauses is agent-quotas as far as pauses go: it keeps them, and refuses
// the agent named refuse.
type fakePauses struct {
	mu     sync.Mutex
	paused []keeper.Pause
	order  []string
	ended  []string
	refuse string
}

func (f *fakePauses) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, one := strings.CutPrefix(r.URL.Path, "/v1/pauses/")
	switch {
	case r.Method == "GET" && r.URL.Path == "/v1/pauses":
		writeJSON(w, map[string]any{"paused": f.paused})
	case r.Method == "POST" && r.URL.Path == "/v1/pauses":
		var p keeper.Pause
		_ = json.NewDecoder(r.Body).Decode(&p)
		f.order = append(f.order, p.Agent)
		if p.Agent == f.refuse {
			w.WriteHeader(http.StatusBadGateway)
			writeJSON(w, map[string]string{"error": "claude:api has no weekly window; pause until a time instead"})
			return
		}
		p.Stopped = true
		f.paused = append(f.paused, p)
		writeJSON(w, p)
	case r.Method == "DELETE" && one:
		for i, p := range f.paused {
			if p.Agent == id {
				f.paused = append(f.paused[:i:i], f.paused[i+1:]...)
				f.ended = append(f.ended, id+" resume="+r.URL.Query().Get("resume"))
				writeJSON(w, p)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		writeJSON(w, map[string]string{"error": "the agent is not paused"})
	case r.URL.Path == "/v1/agents":
		writeJSON(w, keeper.List{})
	case r.URL.Path == "/v1/accounts":
		writeJSON(w, map[string]any{"accounts": []keeper.Account{}})
	case r.URL.Path == "/v1/reserve":
		writeJSON(w, keeper.Reserve{})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakePauses) pausedIDs() map[string]keeper.Pause {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]keeper.Pause{}
	for _, p := range f.paused {
		out[p.Agent] = p
	}
	return out
}

const (
	pauseTop   = "77777777-0000-4000-8000-000000000001"
	pauseKid   = "77777777-0000-4000-8000-000000000002"
	pauseGrand = "77777777-0000-4000-8000-000000000003"
	pauseIdle  = "77777777-0000-4000-8000-000000000004"
	pauseGone  = "77777777-0000-4000-8000-000000000005"
)

// pauseFamily writes a coordinator with two running generations, a stopped
// one, an idle subagent and an archived one.
func pauseFamily(t *testing.T, h *harness) {
	t.Helper()
	writePaseoRecord(t, h.paseo, pauseTop, sessA, "", "Lead")
	writePaseoRecord(t, h.paseo, pauseKid, sessB, pauseTop, "Builder")
	writePaseoRecord(t, h.paseo, pauseGrand, sessC, pauseKid, "Tester")
	writePaseoRecord(t, h.paseo, pauseIdle, "", pauseTop, "Reader")
	writePaseoRecord(t, h.paseo, pauseGone, "", pauseTop, "Old")
	archivePaseoRecord(t, h.paseo, pauseGone)
	for i, id := range []string{pauseTop, pauseKid, pauseGrand, pauseIdle} {
		setPaseoField(t, h.paseo, id, "createdAt", "2026-11-0"+string(rune('1'+i))+"T00:00:00Z")
	}
	setPaseoField(t, h.paseo, pauseTop, "lastStatus", "running")
	setPaseoField(t, h.paseo, pauseKid, "lastStatus", "running")
	setPaseoField(t, h.paseo, pauseIdle, "lastStatus", "idle")
}

func TestPauseAgents(t *testing.T) {
	h := newHarness(t)
	pauseFamily(t, h)
	f := &fakePauses{}
	writeConfig(t, h, "[keeper]\nsocket = \""+fakeKeeperSocket(t, f.ServeHTTP)+"\"\n[quota]\nstopped_command = 'printf STOPPED'\n")
	h.respond = func(name string, args []string) (string, error) {
		if name == "sh" && args[1] == "printf STOPPED" {
			return pauseGrand + "\n", nil
		}
		return "{}", nil
	}
	_, hd := testServer(t, h)
	act := func(body string) (int, string) {
		t.Helper()
		code, out, _ := do(t, hd, "POST", "/api/pauses", body, dashboard)
		return code, out
	}
	tree := func() string {
		t.Helper()
		code, out := act(`{"action":"tree","id":"` + pauseTop + `"}`)
		var v struct{ Agents []PauseCandidate }
		must(t, json.Unmarshal([]byte(out), &v))
		var got []string
		for _, c := range v.Agents {
			got = append(got, strings.Repeat(">", c.Depth)+c.Title+":"+c.State)
		}
		if code != 200 {
			t.Fatalf("tree: %d %s", code, out)
		}
		return strings.Join(got, " ")
	}
	paused := func() []PausedAgent {
		t.Helper()
		_, out, _ := do(t, hd, "GET", "/api/pauses", "", nil)
		var v struct{ Paused []PausedAgent }
		must(t, json.Unmarshal([]byte(out), &v))
		return v.Paused
	}
	stopped := func() string {
		_, out, _ := do(t, hd, "GET", "/api/quota?fresh=1", "", nil)
		return out
	}

	if got, want := tree(), "Lead:running >Builder:running >>Tester:quota >Reader:idle"; got != want {
		t.Fatalf("tree %q, want %q", got, want)
	}
	if !strings.Contains(stopped(), pauseGrand) {
		t.Fatal("the stopped subagent is not in Out of quota")
	}

	// A subagent goes before its parent, and the parent is resumed first.
	code, out := act(`{"action":"pause","targets":["` + pauseTop + `","` + pauseGrand + `","` + pauseKid + `"],"until":{"window":"weekly"}}`)
	if code != 200 || !strings.Contains(out, "Paused 3 agents.") {
		t.Fatalf("pause: %d %s", code, out)
	}
	if got := strings.Join(f.order, " "); got != pauseGrand+" "+pauseKid+" "+pauseTop {
		t.Fatalf("paused in the order %s", got)
	}
	list := paused()
	if len(list) != 3 || list[0].Title != "Lead" || list[1].Title != "Builder" || list[2].Title != "Tester" ||
		list[0].Why != "user" || list[0].Until.Window != "weekly" || !list[0].Stopped || list[2].Parent == nil || list[2].Parent.Title != "Builder" {
		t.Fatalf("paused agents: %+v", list)
	}
	if strings.Contains(stopped(), pauseGrand) {
		t.Fatal("a paused agent is still in Out of quota")
	}
	if got, want := tree(), "Lead:paused >Builder:paused >>Tester:paused >Reader:idle"; got != want {
		t.Fatalf("tree %q, want %q", got, want)
	}

	// Resumed with a message, or let go without one.
	if code, out = act(`{"action":"unpause","id":"` + pauseKid + `"}`); code != 200 || !strings.Contains(out, "Told Builder") {
		t.Fatalf("unpause: %d %s", code, out)
	}
	if code, out = act(`{"action":"release","id":"` + pauseTop + `"}`); code != 200 || !strings.Contains(out, "it got no message") {
		t.Fatalf("release: %d %s", code, out)
	}
	if got := strings.Join(f.ended, ", "); got != pauseKid+" resume=1, "+pauseTop+" resume=" {
		t.Fatalf("ended: %s", got)
	}
	if code, out = act(`{"action":"unpause","id":"` + pauseKid + `"}`); code == 200 || !strings.Contains(out, "not paused") {
		t.Fatalf("unpausing one not paused: %d %s", code, out)
	}

	// What fails is named, and the rest is paused.
	f.refuse = pauseKid
	code, out = act(`{"action":"pause","targets":["` + pauseTop + `","` + pauseKid + `"],"until":{"window":"weekly"}}`)
	if code == 200 || !strings.Contains(out, "But not paused: Builder") || !strings.Contains(out, "no weekly window") {
		t.Fatalf("a partial pause: %d %s", code, out)
	}
	if _, ok := f.pausedIDs()[pauseTop]; !ok {
		t.Fatal("the other agent was not paused")
	}

	for body, want := range map[string]string{
		`{"action":"pause","targets":["` + pauseTop + `"]}`:                                                     "when the pause ends",
		`{"action":"pause","targets":["` + pauseTop + `"],"until":{"at":"2001-01-01T00:00:00Z"}}`:               "has passed",
		`{"action":"pause","targets":["` + pauseTop + `"],"until":{"clear":true}}`:                              "a pause ends at",
		`{"action":"pause","targets":["` + pauseGone + `"],"until":{"window":"weekly"}}`:                        "not a live Paseo agent",
		`{"action":"pause","targets":["` + pauseTop + `"],"until":{"window":"5h","at":"2099-01-01T00:00:00Z"}}`: "a pause ends at",
		`{"action":"nap"}`: "pause action is",
	} {
		if code, out := act(body); code == 200 || !strings.Contains(out, want) {
			t.Errorf("%s: %d %s", body, code, out)
		}
	}
}

// The other machine's paused agents are listed here, and pausing and
// resuming them runs there.
func TestPausesAcrossMachines(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host, hb.home = filepath.Join(t.TempDir(), "desk-b"), "host-b", filepath.Join(t.TempDir(), "home-b")
	hb.paseo = filepath.Join(hb.home, ".paseo")
	pauseFamily(t, &hb)
	respond := func(name string, args []string) (string, error) {
		if name == "sh" {
			return "", nil
		}
		return "{}", nil
	}
	h.respond, hb.respond = respond, respond
	fa, fb := &fakePauses{}, &fakePauses{}
	var hdA http.Handler
	tsA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdA.ServeHTTP(w, r) }))
	defer tsA.Close()
	cfg := func(f *fakePauses) string {
		return "[keeper]\nsocket = \"" + fakeKeeperSocket(t, f.ServeHTTP) + "\"\n[quota]\nstopped_command = 'true'\n[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\n" +
			"host-a = \"" + tsA.URL + "/\"\nhost-b = \"http://127.0.0.1:9/\"\n"
	}
	writeSyncConfig(t, h, cfg(fa))
	writeSyncConfig(t, &hb, cfg(fb))
	_, hdA = testServer(t, h)
	sb, _ := testServer(t, &hb)
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sb.syncLoop(ctx)
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("%s did not happen", what)
	}
	post := func(body string) (int, string) {
		code, out, _ := do(t, hdA, "POST", "/api/pauses", body, dashboard)
		return code, out
	}
	listed := func() bool {
		_, out, _ := do(t, hdA, "GET", "/api/pauses", "", nil)
		return strings.Contains(out, pauseTop) && strings.Contains(out, `"host":"host-b"`)
	}
	waitFor("the subtree from host-b", func() bool {
		code, out := post(`{"action":"tree","id":"` + pauseTop + `","host":"host-b"}`)
		return code == 200 && strings.Contains(out, "Tester")
	})
	code, out := post(`{"action":"pause","targets":["` + pauseTop + `"],"host":"host-b","until":{"window":"weekly"}}`)
	if _, ok := fb.pausedIDs()[pauseTop]; code != 200 || !ok || len(fa.pausedIDs()) != 0 {
		t.Fatalf("pause relayed to host-b: %d %s", code, out)
	}
	waitFor("host-b's paused agent on the hub", listed)
	if code, out = post(`{"action":"unpause","id":"` + pauseTop + `","host":"host-b"}`); code != 200 || len(fb.pausedIDs()) != 0 {
		t.Fatalf("unpause relayed to host-b: %d %s", code, out)
	}
	waitFor("its end on the hub", func() bool { return !listed() })
}

// A message to a paused agent ends its pause: one notice at its node says
// so, with what Pause again needs.
func TestPauseEndedByAMessage(t *testing.T) {
	h := newHarness(t)
	pauseFamily(t, h)
	h.ok(map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessA, "PASEO_AGENT_ID": pauseTop}, "", "join", "r1/lead")
	now := h.now
	later, past := now.Add(48*time.Hour), now.Add(-time.Hour)
	ended := func(agent, how, why string, at time.Time, until keeper.PauseUntil) keeper.EndedPause {
		return keeper.EndedPause{Pause: keeper.Pause{Agent: agent, Why: why, At: now.Add(-5 * time.Hour), Until: until}, How: how, EndedAt: at}
	}
	weekly := keeper.PauseUntil{Window: "weekly", ResetsAt: &later}
	log := []keeper.EndedPause{
		ended(pauseGrand, "woken", "user", now.Add(-2*time.Minute), weekly),
		ended(pauseKid, "resumed", "user", now.Add(-2*time.Minute), weekly),
		ended(pauseTop, "woken", "reserve", now.Add(-2*time.Minute), keeper.PauseUntil{Clear: true}),
		ended(pauseTop, "woken", "user", now.Add(-2*time.Minute), keeper.PauseUntil{At: &past}),         // at work when its time came
		ended(pauseIdle, "woken", "user", now.Add(-2*time.Minute), keeper.PauseUntil{Window: "weekly"}), // its reset may have come
		ended(pauseIdle, "woken", "user", now.Add(-20*time.Hour), weekly),                               // long ago
	}
	var paused []keeper.Pause
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"paused": paused, "ended": log})
	})
	file := func() int {
		t.Helper()
		a, _, _ := h.app(nil, "")
		n, err := a.pauseNotices(t.Context())
		must(t, err)
		return n
	}
	paused = []keeper.Pause{{Agent: pauseGrand, Why: "user", Until: weekly}}
	if n := file(); n != 0 {
		t.Fatalf("paused again already, yet %d notices", n)
	}
	paused = nil
	if n := file(); n != 1 {
		t.Fatalf("filed %d notices, want 1", n)
	}
	if n := file(); n != 0 {
		t.Fatalf("told twice: %d", n)
	}
	a, _, _ := h.app(nil, "")
	d, err := a.load()
	must(t, err)
	for _, e := range d.Events {
		if m, ok := pauseEndedOf(e); ok {
			if m.Paseo != pauseGrand || m.Host != a.Host || m.Until.Window != "weekly" || !strings.HasSuffix(e.Path, "r1/lead") ||
				e.Title != "A message ended the pause of Tester" || !strings.Contains(e.Body, "until its weekly reset, ") {
				t.Fatalf("%+v %+v", m, e)
			}
			return
		}
	}
	t.Fatal("no notice on the desk")
}

// A started task nobody touched for a day is not stale while its agent is
// paused.
func TestTaskOfAPausedAgent(t *testing.T) {
	h := newHarness(t)
	pauseFamily(t, h)
	env := map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessA, "PASEO_AGENT_ID": pauseTop}
	h.ok(env, "", "join", "r1/lead")
	id := strings.TrimSpace(h.ok(env, "", "task", "add", "--title", "Rerun", "--brief", "b"))
	h.ok(env, "", "task", "start", id)
	h.now = h.now.Add(48 * time.Hour)
	var paused []keeper.Pause
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{"paused": paused}) })
	if out := h.ok(env, "", "task", "list"); !strings.Contains(out, "stale? untouched") {
		t.Fatalf("not stale: %s", out)
	}
	paused = []keeper.Pause{{Agent: pauseTop, Why: "user", Until: keeper.PauseUntil{Window: "weekly"}}}
	for _, args := range [][]string{{"task", "list"}, {"show", "--mine"}} {
		if out := h.ok(env, "", args...); strings.Contains(out, "stale?") || !strings.Contains(out, "its agent is paused until its weekly reset") {
			t.Fatalf("%v: %s", args, out)
		}
	}
}
