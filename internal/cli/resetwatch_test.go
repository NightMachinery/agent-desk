package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// An unused reset gets a notice a day, three hours and an hour before it
// expires, each once and each replacing the last; one that is gone leaves no
// unread notice. With auto-use on, one is used in its last hour, one entered
// by hand never, and a failed or refused use is told once and tried again.
func TestResetsPass(t *testing.T) {
	h := newHarness(t)
	type reset struct {
		account, id string
		expires     time.Time
	}
	var unused []reset
	var uses []string
	answer := `{"used":true,"outcome":"reset","message":"back"}`
	socket := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/resets":
			var out []string
			for _, x := range unused {
				out = append(out, fmt.Sprintf(`{"account":%q,"id":%q,"title":"Full reset","expires_at":%d}`, x.account, x.id, x.expires.Unix()))
			}
			fmt.Fprintf(w, `{"unused":[%s]}`, strings.Join(out, ","))
		case "GET /v1/accounts":
			fmt.Fprint(w, `{"accounts":[{"id":"codex:a","windows":[{"window":"weekly","scope":"account","used_percent":61}]},`+
				`{"id":"claude:default","windows":[{"window":"5h","scope":"account","used_percent":24},{"window":"weekly","scope":"account","used_percent":18}]}]}`)
		case "POST /v1/resets/use":
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			uses = append(uses, b["account"]+" "+b["reset"])
			if strings.HasPrefix(answer, "error") {
				w.WriteHeader(http.StatusBadGateway)
				fmt.Fprint(w, `{"error":"no answer from Codex"}`)
				return
			}
			fmt.Fprint(w, answer)
		default:
			http.NotFound(w, r)
		}
	})
	writeConfig(t, h, fmt.Sprintf("[keeper]\nsocket = %q\n", socket))
	tried := map[string]time.Time{}
	pass := func(auto bool) {
		t.Helper()
		a, _, _ := h.app(nil, "")
		d, err := a.load()
		must(t, err)
		_, err = a.resetsPass(t.Context(), d, auto, tried)
		must(t, err)
	}
	unread := func() []string {
		out := []string{}
		d := h.loadDesk()
		for _, e := range d.Events {
			if _, ok := resetOf(e); ok && d.Unread(e.ID) {
				out = append(out, e.Title)
			}
		}
		return out
	}
	is := func(want ...string) {
		t.Helper()
		if got := unread(); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("unread notices %q, want %q", got, want)
		}
	}
	start := h.now
	at := func(left time.Duration) { h.now = start.Add(48*time.Hour - left) }

	unused = []reset{{"claude:default", "manual-1", start.Add(48 * time.Hour)}}
	pass(true)
	is()
	at(24*time.Hour - time.Minute)
	pass(true)
	pass(true)
	is("Unused limit reset on claude:default expires in 24 hours")
	at(3 * time.Hour)
	pass(true)
	is("Unused limit reset on claude:default expires in 3 hours")
	at(50 * time.Minute)
	pass(true)
	pass(true)
	is("Unused limit reset on claude:default expires in 50 minutes")
	d := h.loadDesk()
	last := d.Events[len(d.Events)-1]
	for _, e := range d.Events {
		if _, ok := resetOf(e); ok && d.Unread(e.ID) {
			last = e
		}
	}
	if !strings.Contains(last.Body, "24% of its 5h limit and 18% of its weekly limit") || !strings.Contains(last.Body, "claude.ai/settings/usage") {
		t.Fatalf("body: %s", last.Body)
	}
	if len(uses) != 0 {
		t.Fatalf("used a reset entered by hand: %v", uses)
	}
	unused = nil // used, or gone
	pass(true)
	is()
	// One that Claude lists itself can be used from the quota page.
	if how := resetHow(keeper.Reset{Account: "claude:default", ID: "holiday"}); !strings.Contains(how, "agent-quotas resets use claude:default holiday --yes") {
		t.Fatal(how)
	}

	// Codex, auto-use off: reminders only.
	start = h.now
	unused = []reset{{"codex:a", "c1", start.Add(48 * time.Hour)}}
	at(30 * time.Minute)
	pass(false)
	is("Unused limit reset on codex:a expires in 30 minutes")
	if len(uses) != 0 {
		t.Fatalf("used with auto-use off: %v", uses)
	}
	unused = nil
	pass(false)

	// Auto-use on: said a day ahead, then used once inside the last hour.
	start = h.now
	unused = []reset{{"codex:a", "c2", start.Add(48 * time.Hour)}}
	at(20 * time.Hour)
	pass(true)
	at(61 * time.Minute)
	pass(true)
	is("Unused limit reset on codex:a expires in 20 hours")
	if len(uses) != 0 {
		t.Fatalf("used early: %v", uses)
	}
	at(59 * time.Minute)
	answer = "error"
	pass(true)
	pass(true) // within the retry wait
	if strings.Join(uses, "|") != "codex:a c2" {
		t.Fatalf("uses: %v", uses)
	}
	if got := unread(); len(got) != 2 || !strings.Contains(got[1], "automatically failed") {
		t.Fatalf("after a failure: %q", got)
	}
	at(50 * time.Minute)
	answer = `{"used":true,"outcome":"reset","message":"back"}`
	pass(true)
	unused = nil
	pass(true)
	is("Used the codex:a limit reset before it expired")
	if len(uses) != 2 {
		t.Fatalf("uses: %v", uses)
	}

	// Claude's own: used the same way; one it keeps is told once.
	start, uses = h.now, nil
	unused = []reset{{"claude:default", "holiday", start.Add(48 * time.Hour)}}
	at(40 * time.Minute)
	answer = `{"used":false,"outcome":"not_limited","message":"This reset works only once the account is at a limit, so it was kept."}`
	pass(true)
	at(34 * time.Minute)
	pass(true)
	if got := unread(); len(got) != 2 || got[1] != "The claude:default limit reset could not be used yet" {
		t.Fatalf("after a refusal: %q", got)
	}
	at(28 * time.Minute)
	answer = `{"used":true,"outcome":"reset","message":"back"}`
	pass(true)
	if got := unread(); got[len(got)-1] != "Used the claude:default limit reset before it expired" || strings.Join(uses, "|") != "claude:default holiday|claude:default holiday|claude:default holiday" {
		t.Fatalf("%q %v", got, uses)
	}
}
