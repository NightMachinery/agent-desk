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

	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/reserve"
)

func pct(f float64) *float64 { return &f }

func TestReserveReached(t *testing.T) {
	now := time.Unix(4000000000, 0)
	later, past := pct(4000003600), pct(3999999000)
	set, _ := reserve.Parse("claude:work, codex:a/weekly=20")
	specs := set.On("mb2", now)
	accounts := []keeper.Account{
		{ID: "claude:work", Windows: []keeper.Window{
			{Window: "5h", Scope: "account", UsedPercent: pct(91), ResetsAt: later},
			{Window: "weekly", Scope: "model", UsedPercent: pct(99), ResetsAt: later}, // one model's: not the account's
		}},
		{ID: "codex:a", Windows: []keeper.Window{
			{Window: "5h", Scope: "account", UsedPercent: pct(95), ResetsAt: later},    // no reserve on 5h
			{Window: "weekly", Scope: "account", UsedPercent: pct(81), ResetsAt: past}, // reset since the reading
		}},
		{ID: "claude:default", Windows: []keeper.Window{{Window: "5h", Scope: "account", UsedPercent: pct(99), ResetsAt: later}}},
	}
	got := reserveReached(specs, accounts, now)
	if len(got) != 1 || got["claude:work"].Why != "5h at 91%, past the 10% kept" || got["claude:work"].Until.Unix() != 4000003600 {
		t.Fatalf("reached: %+v", got)
	}
	accounts[0].Windows[0].UsedPercent = pct(86)
	accounts[0].FetchedAt = pct(4000000000 - 120)
	accounts[1].FetchedAt = pct(4000000000 - 10) // read just now
	if near := reserveNearing(specs, accounts, nil, now); len(near) != 1 || near[0] != "claude:work" {
		t.Fatalf("nearing: %v", near)
	}
}

// reserveFixture: the setting keeps 10% of claude:work; one agent runs on
// it, another on claude:default.
type reserveFixture struct {
	h        *harness
	used     float64 // claude:work's 5h window
	seat     map[string]string
	auto     bool
	refresh  []string
	onWork   string
	onOther  string
	statuses map[string]string
	fetched  time.Time     // when agent-quotas read the accounts
	holds    []keeper.Hold // the last holds sent
	// reserved keeps a reserve; other does not.
	reserved, other string
}

func newReserveFixture(t *testing.T) *reserveFixture {
	t.Helper()
	h := newHarness(t)
	f := &reserveFixture{h: h, used: 92, auto: true,
		onWork: "77777777-0000-4000-8000-00000000000a", onOther: "77777777-0000-4000-8000-00000000000b"}
	f.fetched, f.reserved, f.other = h.now, "claude:work", "claude:default"
	f.seat = map[string]string{f.onWork: "claude:work", f.onOther: "claude:default"}
	f.statuses = map[string]string{f.onWork: "running", f.onOther: "running"}
	f.records()
	socket := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		reset := float64(h.now.Add(2 * time.Hour).Unix())
		fetched := float64(f.fetched.Unix())
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/refresh":
			var body struct{ IDs []string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.refresh = append(f.refresh, body.IDs...)
			w.Write([]byte(`{}`))
		case r.Method == "PUT" && r.URL.Path == "/v1/holds":
			var body struct{ Holds []keeper.Hold }
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.holds = body.Holds
			w.Write([]byte(`{}`))
		case r.URL.Path == "/v1/accounts":
			fmt.Fprintf(w, `{"accounts":[{"id":%q,"verdict":"usable","fetched_at":%v,"windows":[{"window":"5h","scope":"account","used_percent":%v,"resets_at":%v}]},`+
				`{"id":%q,"verdict":"usable","fetched_at":%v,"windows":[{"window":"5h","scope":"account","used_percent":95,"resets_at":%v}]}]}`,
				f.reserved, fetched, f.used, reset, f.other, fetched, reset)
		case r.URL.Path == "/v1/agents":
			var ags []string
			for _, id := range []string{f.onWork, f.onOther} {
				ags = append(ags, fmt.Sprintf(`{"id":%q,"status":%q,"seat":{"account":%q,"verdict":"usable"},"auto_continue":{"enabled":%v}}`,
					id, f.statuses[id], f.seat[id], f.auto))
			}
			fmt.Fprintf(w, `{"keeper_enabled":true,"agents":[%s]}`, strings.Join(ags, ","))
		default:
			http.NotFound(w, r)
		}
	})
	writeConfig(t, h, fmt.Sprintf("[keeper]\nsocket = %q\n", socket))
	h.respond = func(name string, args []string) (string, error) { return "{}", nil }
	h.ok(nil, "", "pref", "set", "quota.reserve", "claude:work")
	return f
}

func (f *reserveFixture) records() {
	f.h.t.Helper()
	for id, title := range map[string]string{f.onWork: "Work agent", f.onOther: "Other agent"} {
		rec := map[string]any{"id": id, "title": title, "provider": "claude", "labels": map[string]string{},
			"lastStatus": f.statuses[id], "lastUserMessageAt": f.h.now.Add(-time.Hour).UTC().Format(time.RFC3339Nano)}
		b, _ := json.Marshal(rec)
		dir := filepath.Join(f.h.paseo, "agents", "Users-example-code")
		must(f.h.t, os.MkdirAll(dir, 0o755))
		must(f.h.t, os.WriteFile(filepath.Join(dir, id+".json"), b, 0o644))
	}
}

func (f *reserveFixture) calls(sub string) int {
	n := 0
	for _, c := range *f.h.calls {
		if strings.Contains(c, sub) {
			n++
		}
	}
	return n
}

// Past the reserve, the agent on the account is interrupted and held; the
// other is left; once the window resets, the held one is told to carry on.
func TestReservePauseAndResume(t *testing.T) {
	f := newReserveFixture(t)
	h := f.h

	out := h.ok(nil, "", "quota", "reserve", "--dry-run")
	if !strings.Contains(out, "claude:work is past its reserve: 5h at 92%, past the 10% kept") || !strings.Contains(out, "Would pause 1 agents: "+f.onWork) {
		t.Fatalf("dry run: %s", out)
	}
	if f.calls("paseo agent stop") != 0 {
		t.Fatal("a dry run interrupted an agent")
	}
	if f.holds != nil {
		t.Fatalf("a dry run sent holds: %+v", f.holds)
	}
	out = h.ok(nil, "", "quota", "reserve")
	if !strings.Contains(out, "Paused 1 agents: "+f.onWork) || f.calls("paseo agent stop "+f.onWork) != 1 || f.calls("paseo agent stop "+f.onOther) != 0 {
		t.Fatalf("pass: %s\n%v", out, *h.calls)
	}
	// agent-quotas' auto-continue is told to leave the account alone until
	// the window resets.
	if len(f.holds) != 1 || f.holds[0].Account != "claude:work" || f.holds[0].Until == nil || !f.holds[0].Until.Equal(h.now.Add(2*time.Hour).Truncate(time.Second)) {
		t.Fatalf("holds: %+v", f.holds)
	}

	// Interrupted, it is idle; the account is still past: it stays held.
	f.statuses[f.onWork] = "idle"
	f.records()
	if out = h.ok(nil, "", "quota", "reserve"); !strings.Contains(out, "Held: "+f.onWork+" Work agent on claude:work") || f.calls("paseo send") != 0 {
		t.Fatalf("still past: %s", out)
	}

	// The window reset: it resumes, told why it stopped.
	f.used = 3
	if out = h.ok(nil, "", "quota", "reserve"); !strings.Contains(out, "Resumed 1 agents: "+f.onWork) || strings.Contains(out, "Held:") {
		t.Fatalf("clear: %s", out)
	}
	if f.holds == nil || len(f.holds) != 0 {
		t.Fatalf("holds after the reset: %+v", f.holds)
	}
	if f.calls("paseo send --no-wait --json "+f.onWork+" Continue: your last turn stopped because the desk interrupted it") != 1 || f.calls("paseo agent reload") != 0 {
		t.Fatalf("calls: %v", *h.calls)
	}
}

// With auto-continue off, a held agent whose account is clear waits for the
// user; one that ran again meanwhile is dropped.
func TestReserveWaitsAndDrops(t *testing.T) {
	f := newReserveFixture(t)
	h := f.h
	f.auto = false
	h.ok(nil, "", "quota", "reserve")
	f.statuses[f.onWork] = "idle"
	f.records()
	f.used = 3
	if out := h.ok(nil, "", "quota", "reserve"); !strings.Contains(out, "auto-continue is off, so it waits for you") || f.calls("paseo send") != 0 {
		t.Fatalf("waiting: %s", out)
	}
	f.statuses[f.onWork] = "running"
	f.records()
	if out := h.ok(nil, "", "quota", "reserve"); strings.Contains(out, "Held:") {
		t.Fatalf("not dropped: %s", out)
	}
}

// Near its line, an account is read again every pass.
func TestReserveReadsNearTheLine(t *testing.T) {
	f := newReserveFixture(t)
	f.used = 86
	f.fetched = f.h.now.Add(-2 * time.Minute)
	f.h.ok(nil, "", "quota", "reserve")
	if len(f.refresh) != 1 || f.refresh[0] != "claude:work" || f.calls("paseo agent stop") != 0 {
		t.Fatalf("refresh %v calls %v", f.refresh, *f.h.calls)
	}
}

// A Codex agent held on a and seated on b afterwards (rotation moved the
// login) is restarted, to load b's login, then resumed, though a is still
// past its reserve.
func TestReserveCodexMovedAccount(t *testing.T) {
	f := newReserveFixture(t)
	h := f.h
	f.reserved, f.other = "codex:a", "codex:b"
	f.seat[f.onWork], f.seat[f.onOther] = "codex:a", "codex:b"
	h.ok(nil, "", "pref", "set", "quota.reserve", "codex:a")
	if out := h.ok(nil, "", "quota", "reserve"); !strings.Contains(out, "Paused 1 agents: "+f.onWork) {
		t.Fatalf("pass: %s", out)
	}
	f.statuses[f.onWork] = "idle"
	f.records()
	f.seat[f.onWork] = "codex:b"
	if out := h.ok(nil, "", "quota", "reserve"); !strings.Contains(out, "Resumed 1 agents: "+f.onWork) {
		t.Fatalf("moved: %s", out)
	}
	if f.calls("paseo agent reload "+f.onWork) != 1 || f.calls("paseo send --no-wait --json "+f.onWork) != 1 {
		t.Fatalf("calls: %v", *h.calls)
	}
}

// Rotation takes a Codex account past its reserve for spent.
func TestCodexQuotaReserve(t *testing.T) {
	until := time.Unix(4000003600, 0)
	q := codexQuotasOf([]keeper.Account{{ID: "codex:a", Verdict: "usable"}, {ID: "codex:b", Verdict: "usable"}},
		map[string]reserveReach{"codex:a": {Why: "5h at 91%, past the 10% kept", Until: until}})
	if a := q["a"]; a.Verdict != "blocked" || a.Reserve == "" || *a.AvailableAt != 4000003600 || q["b"].Verdict != "usable" {
		t.Fatalf("quotas: %+v", q)
	}
	acc := CodexAccount{Quota: &CodexQuota{Verdict: "blocked", Reserve: "x", AvailableAt: pct(4000003600)}}
	if got := codexQuotaText(acc, until); !strings.HasPrefix(got, "reserve reached until ") {
		t.Fatalf("text %q", got)
	}
	accounts := []CodexAccount{rotAccount("a", true, "blocked", rotNow.Add(time.Hour)), rotAccount("b", false, "usable", time.Time{})}
	accounts[0].Quota.Reserve = "5h at 91%, past the 10% kept"
	plan := planRotation(rotNow, accounts, nil, rotState())
	if plan.SwapTo != "b" || plan.Spent == nil || plan.Spent.Why != "reserve reached" {
		t.Fatalf("plan: %+v", plan)
	}
}
