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

func pct(f float64) *float64 { return &f }

// The server hands agent-quotas the entries that count on this machine, the
// most specific first, and the page shows what came of them.
func TestReserveIsSentAndShown(t *testing.T) {
	h := newHarness(t)
	var sent []keeper.ReserveEntry
	status := 200
	socket := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "PUT" && r.URL.Path == "/v1/reserve" && status != 200:
			http.Error(w, `{"error":"no"}`, status)
		case r.Method == "PUT" && r.URL.Path == "/v1/reserve":
			var body keeper.Reserve
			_ = json.NewDecoder(r.Body).Decode(&body)
			sent = body.Entries
			w.Write([]byte(`{}`))
		case r.URL.Path == "/v1/reserve":
			w.Write([]byte(`{"reached":{"claude:work":{"why":"5h at 92%, past the 15% kept","until":"2026-12-26T14:00:00Z"}}}`))
		case r.URL.Path == "/v1/pauses":
			w.Write([]byte(`{"paused":[
				{"agent":"a1","title":"Work agent","why":"reserve","account":"claude:work","detail":"claude:work: 5h at 92%, past the 15% kept","at":"2026-12-26T12:00:00Z","until":{"clear":true},"waiting":true},
				{"agent":"a2","title":"Mine","why":"user","at":"2026-12-26T12:00:00Z","until":{"window":"weekly"}}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	writeConfig(t, h, "[keeper]\nsocket = \""+socket+"\"\n")
	app := func() *App { a, _, _ := h.app(nil, ""); return a }
	host := app().Host
	h.ok(nil, "", "pref", "set", "quota.reserve", "codex:all=5, claude:work=15, claude:work/weekly=20, codex:a@"+host+"=7~2099-01-01T00:00Z, codex:a@elsewhere=9, codex:a@"+host+".bot=1, codex:b=3~2020-01-01T00:00Z")
	must(t, app().sendReserve(t.Context()))
	var got []string
	for _, e := range sent {
		x := e.Account + "/" + e.Window + "=" + trimFloat(e.Percent)
		if e.Until != nil {
			x += "~"
		}
		got = append(got, x)
	}
	if want := "codex:a/=7~ claude:work/weekly=20 claude:work/=15 codex:all/=5"; strings.Join(got, " ") != want {
		t.Fatalf("sent %q, want %q", strings.Join(got, " "), want)
	}

	out := h.ok(nil, "", "quota", "reserve")
	if !strings.Contains(out, "claude:work is past its reserve: 5h at 92%, past the 15% kept, clear at") ||
		!strings.Contains(out, "Paused: a1 Work agent on claude:work") || !strings.Contains(out, "auto-continue is off, so it waits for you") || strings.Contains(out, "a2") {
		t.Fatalf("shown: %s", out)
	}
	rep := app().reserveNow(t.Context())
	if len(rep.Held) != 1 || rep.Held[0].Why != "5h at 92%, past the 15% kept" || rep.Error != "" {
		t.Fatalf("%+v", rep)
	}

	// An agent-quotas from before it kept the reserve: said, unless there is
	// nothing to keep.
	status = 404
	if err := app().sendReserve(t.Context()); err == nil || !strings.Contains(err.Error(), "too old") {
		t.Fatal(err)
	}
	h.ok(nil, "", "pref", "set", "quota.reserve", "off")
	must(t, app().sendReserve(t.Context()))
}

func trimFloat(f float64) string { b, _ := json.Marshal(f); return string(b) }

// What agent-quotas sends an agent whose pause ends.
func TestPromptResume(t *testing.T) {
	h := newHarness(t)
	const child, lead = "77777777-0000-4000-8000-00000000000a", "77777777-0000-4000-8000-00000000000b"
	dir := filepath.Join(h.paseo, "agents", "proj")
	must(t, os.MkdirAll(dir, 0o755))
	for id, labels := range map[string]string{child: `{"paseo.parent-agent-id":"` + lead + `"}`, lead: `{}`} {
		must(t, os.WriteFile(filepath.Join(dir, id+".json"), []byte(`{"id":"`+id+`","title":"T","provider":"claude","labels":`+labels+`}`), 0o644))
	}
	ago := func(d time.Duration) string { return h.now.Add(-d).UTC().Format(time.RFC3339) }
	for _, c := range []struct {
		name        string
		args        []string
		has, hasNot []string
	}{
		{"reserve", []string{lead, "--why", "reserve", "--since", ago(time.Hour), "--detail", "claude:work: 5h at 92%", "--because", "your account has room again"},
			[]string{"kept for the user (claude:work: 5h at 92%)", "Auto-continue is on for you"}, []string{"your parent agent", "paused you"}},
		{"reserve, by hand", []string{lead, "--why", "reserve", "--since", ago(time.Hour), "--detail", "claude:work: 5h at 92%"},
			[]string{"The user asked you to resume."}, []string{"Auto-continue"}},
		{"user", []string{lead, "--why", "user", "--since", ago(time.Hour), "--because", "your account's weekly limit has reset"},
			[]string{"the user paused you on ", "that pause has ended: your account's weekly limit has reset."}, []string{"usage limit.", "Auto-continue", "your last turn stopped"}},
		{"user, by hand", []string{lead, "--why", "user", "--since", ago(time.Hour)}, []string{"and now you are resumed."}, []string{"has ended"}},
		{"a child, later", []string{child, "--why", "user", "--since", ago(time.Hour)}, []string{"your parent agent, " + lead}, nil},
		{"a child, soon", []string{child, "--why", "reserve", "--since", ago(time.Minute)}, nil, []string{"your parent agent"}},
	} {
		out := h.ok(nil, "", append([]string{"prompt", "resume"}, c.args...)...)
		if !strings.HasPrefix(out, "Continue: ") {
			t.Errorf("%s: starts %q", c.name, out)
		}
		for _, s := range c.has {
			if !strings.Contains(out, s) {
				t.Errorf("%s: no %q in %s", c.name, s, out)
			}
		}
		for _, s := range c.hasNot {
			if strings.Contains(out, s) {
				t.Errorf("%s: has %q: %s", c.name, s, out)
			}
		}
	}
	if _, _, code := h.run(nil, "", "prompt", "resume", lead, "--why", "other", "--since", ago(time.Hour)); code == 0 {
		t.Error("accepted another reason")
	}
}

// Rotation takes a Codex account past its reserve for spent.
func TestCodexQuotaReserve(t *testing.T) {
	until := time.Unix(4000003600, 0)
	q := codexQuotasOf([]keeper.Account{{ID: "codex:a", Verdict: "usable"}, {ID: "codex:b", Verdict: "usable"}},
		map[string]keeper.ReserveReached{"codex:a": {Why: "5h at 91%, past the 10% kept", Until: until}})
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
