package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Under lag, a GET after a write from outside the dashboard shows the last
// loaded desk at once; the live stream's stamp moves on only once the newer
// desk is loaded, and the next GET shows it. After the dashboard's own
// write, the next GET waits for the desk with that write.
func TestLagShowsLastDeskWhileLoading(t *testing.T) {
	h := newHarness(t)
	const uuid = "22222222-0000-4000-8000-0000000000f2"
	writePaseoRecord(t, h.paseo, uuid, sessA, "", "App coordinator")
	env := map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessA, "PASEO_AGENT_ID": uuid}
	h.ok(env, "", "join", "app/coord")
	h.ok(env, "First.", "tell", "--title", "First")
	s, hd := testServer(t, h)
	s.lag = true
	view := func() (string, string) {
		t.Helper()
		code, body, _ := do(t, hd, "GET", "/api/view?all=1", "", nil)
		if code != 200 {
			t.Fatalf("view: %d %s", code, body)
		}
		var v struct {
			Stamp string `json:"stamp"`
		}
		must(t, json.Unmarshal([]byte(body), &v))
		return v.Stamp, body
	}
	storeAt := func() string {
		t.Helper()
		st, err := s.stamp()
		must(t, err)
		return st + "."
	}

	before, _ := view()
	second := strings.TrimSpace(h.ok(env, "Second.", "tell", "--title", "Second"))
	stale, body := view()
	if stale != before || strings.Contains(body, "Second") {
		t.Fatalf("right after an outside write: stamp %q (before %q), shows Second: %v", stale, before, strings.Contains(body, "Second"))
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		page, err := s.pageStamp()
		must(t, err)
		if strings.HasPrefix(page, storeAt()) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the page stamp never caught up: %q, store %q", page, storeAt())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if fresh, body := view(); fresh == before || !strings.Contains(body, "Second") {
		t.Fatalf("after the announced load: stamp %q, shows Second: %v", fresh, strings.Contains(body, "Second"))
	}

	if code, body, _ := do(t, hd, "POST", "/api/pin", `{"id":"`+second+`"}`, dashboard); code != 200 {
		t.Fatalf("pin: %d %s", code, body)
	}
	if own, _ := view(); !strings.HasPrefix(own, storeAt()) {
		t.Fatalf("after the dashboard's own write: stamp %q, store %q", own, storeAt())
	}
}
