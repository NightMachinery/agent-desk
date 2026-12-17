package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/media"
)

// Each machine's stopped agents reach the other machine's dashboard, and the
// buttons on another machine's agent run there: from the hub through the
// request host-b holds open, from host-b directly.
func TestStoppedAcrossMachines(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host, hb.home = filepath.Join(t.TempDir(), "desk-b"), "host-b", filepath.Join(t.TempDir(), "home-b")
	hb.paseo = filepath.Join(hb.home, ".paseo")
	const onA = "66666666-0000-4000-8000-00000000000a"
	const onB = "66666666-0000-4000-8000-00000000000b"
	writePaseoRecord(t, h.paseo, onA, sessA, "", "Hub worker")
	writePaseoRecord(t, hb.paseo, onB, sessB, "", "Far worker")
	respond := func(name string, args []string) (string, error) {
		if name == "sh" && args[1] == "printf STOPPED" {
			return onA + "\n" + onB + "\n", nil // each machine lists only those it has a record of
		}
		return "{}", nil
	}
	h.respond, hb.respond = respond, respond

	var hdA http.Handler
	tsA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdA.ServeHTTP(w, r) }))
	defer tsA.Close()
	cfg := "[quota]\nstopped_command = 'printf STOPPED'\n[tasks]\nlaunch_command = 'printf LAUNCH'\n[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\n" +
		"host-a = \"" + tsA.URL + "/\"\nhost-b = \"http://127.0.0.1:9/\"\n"
	writeSyncConfig(t, h, cfg)
	writeSyncConfig(t, &hb, cfg)
	_, hdA = testServer(t, h)
	sb, hdB := testServer(t, &hb)
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")

	type agent struct {
		Paseo, Host string
		Dismissed   bool
	}
	list := func(hd http.Handler) (string, []agent) {
		t.Helper()
		_, body, _ := do(t, hd, "GET", "/api/quota?fresh=1", "", nil)
		var v struct {
			Host   string
			Agents []agent
		}
		must(t, json.Unmarshal([]byte(body), &v))
		return v.Host, v.Agents
	}
	lists := func(hd http.Handler, id, host string) bool {
		_, as := list(hd)
		for _, a := range as {
			if a.Paseo == id && a.Host == host {
				return true
			}
		}
		return false
	}
	if host, as := list(hdA); host != "host-a" || len(as) != 1 || as[0].Paseo != onA || as[0].Host != "host-a" {
		t.Fatalf("before any exchange, the hub lists %s %+v", host, as)
	}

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
	waitFor("host-b's agent on the hub", func() bool { return lists(hdA, onB, "host-b") })
	waitFor("the hub's agent on host-b", func() bool { return lists(hdB, onA, "host-a") })

	called := func(sub string) bool {
		h.callsMu.Lock()
		defer h.callsMu.Unlock()
		for _, c := range *h.calls {
			if strings.Contains(c, sub) {
				return true
			}
		}
		return false
	}
	// Resume on host-b's agent, pressed on the hub: host-b sends it.
	code, body, _ := do(t, hdA, "POST", "/api/quota", `{"action":"resume","id":"`+onB+`","host":"host-b"}`, dashboard)
	if code != 200 || !strings.Contains(body, "Told Far worker ("+onB+") to carry on.") || !called("paseo send --no-wait --json "+onB) {
		t.Fatalf("resume relayed to host-b: %d %s", code, body)
	}
	// And the other way: host-b asks the hub directly.
	code, body, _ = do(t, hdB, "POST", "/api/quota", `{"action":"resume","id":"`+onA+`","host":"host-a"}`, dashboard)
	if code != 200 || !strings.Contains(body, "Told Hub worker ("+onA+") to carry on.") {
		t.Fatalf("resume relayed to the hub: %d %s", code, body)
	}
	// The machine named runs it, and says when the agent is not its own.
	code, body, _ = do(t, hdA, "POST", "/api/quota", `{"action":"resume","id":"`+onA+`","host":"host-b"}`, dashboard)
	if code == 200 || !strings.Contains(body, "is not a stopped agent") {
		t.Fatalf("an agent host-b does not have: %d %s", code, body)
	}
	// A machine nothing reaches fails at once, and nothing is left to run later.
	code, body, _ = do(t, hdA, "POST", "/api/quota", `{"action":"resume","id":"`+onB+`","host":"host-z"}`, dashboard)
	if code == 200 || !strings.Contains(body, "is host-z awake?") {
		t.Fatalf("an unknown machine: %d %s", code, body)
	}

	// A care-taker with a file attached, for another machine's agent, both
	// ways: the file goes along, and the brief names its path there.
	up := map[string]string{"X-Agent-Desk": "1", "Content-Type": "application/octet-stream", "Origin": "http://example.com"}
	for _, way := range []struct {
		from, to http.Handler
		home     string
		agent    string
		host     string
		png      []byte
	}{{hdA, hdB, hb.desk, onB, "host-b", tinyPNG}, {hdB, hdA, h.desk, onA, "host-a", append(append([]byte{}, tinyPNG...), 0)}} {
		code, body, _ := do(t, way.from, "POST", "/api/upload?name=shot.png", string(way.png), up)
		if code != 200 {
			t.Fatalf("upload: %d %s", code, body)
		}
		var res struct{ Ref media.Ref }
		must(t, json.Unmarshal([]byte(body), &res))
		ref, _ := json.Marshal(res.Ref)
		code, body, _ = do(t, way.from, "POST", "/api/quota", `{"action":"caretaker","targets":["`+way.agent+`"],"host":"`+way.host+`","text":"Read the shot.","media":[`+string(ref)+`]}`, dashboard)
		if code != 200 {
			t.Fatalf("care-taker on %s with a file: %d %s", way.host, code, body)
		}
		if _, err := os.Stat(res.Ref.Path(way.home)); err != nil {
			t.Fatalf("the file did not reach %s: %v", way.host, err)
		}
	}

	// Dismissing is the viewing desk's own, for another machine's agent too.
	code, body, _ = do(t, hdA, "POST", "/api/quota", `{"action":"dismiss","targets":["`+onB+`"],"quota_activity":{"`+onB+`":""}}`, dashboard)
	if code != 200 {
		t.Fatalf("dismiss host-b's agent: %d %s", code, body)
	}
	for _, a := range func() []agent { _, as := list(hdA); return as }() {
		if a.Paseo == onB && !a.Dismissed {
			t.Fatalf("host-b's agent not dismissed on the hub: %+v", a)
		}
	}
	for _, a := range func() []agent { _, as := list(hdB); return as }() {
		if a.Paseo == onB && a.Dismissed {
			t.Fatal("the hub's dismissal hid the agent on host-b too")
		}
	}

	// A machine that stops sending: its list goes once stoppedKeep passes.
	cancel()
	sa := func() *server { s, _ := testServer(t, h); return s }()
	sa.keepLists([]stoppedList{{Host: "host-b", Agents: []QuotaAgent{{Paseo: onB}}, Age: stoppedKeep.Seconds() + 1}})
	if got := sa.remoteLists(); len(got) != 0 {
		t.Fatalf("a stale list is shown: %+v", got)
	}
}
