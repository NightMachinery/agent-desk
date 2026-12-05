package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCredentialsProxy(t *testing.T) {
	h := newHarness(t)
	var got []string
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/credentials":
			w.Write([]byte(`{"schema_version":1,"credentials":[{"name":"openrouter-management","present":false}]}`))
		case r.Method == "POST" && r.URL.Path == "/v1/credentials/openrouter-management":
			var body struct{ Values map[string]string }
			json.NewDecoder(r.Body).Decode(&body)
			if body.Values["key"] == "sk-or-v1-refused000" {
				w.WriteHeader(422)
				w.Write([]byte(`{"error":"Not saved: OpenRouter answered 401","code":"check_failed"}`))
				return
			}
			w.Write([]byte(`{"ok":true,"message":"Works","credential":{"present":true,"last4":"…1234"}}`))
		case r.Method == "DELETE":
			w.Write([]byte(`{"ok":true,"credential":{"present":false}}`))
		default:
			http.NotFound(w, r)
		}
	})
	_, hd := testServer(t, h)
	code, body, _ := do(t, hd, "GET", "/api/credentials", "", nil)
	if code != 200 || !strings.Contains(body, `"available":true`) || !strings.Contains(body, "openrouter-management") {
		t.Fatalf("list: %d %s", code, body)
	}
	// Writes need the dashboard's header.
	save := `{"name":"openrouter-management","values":{"key":"sk-or-v1-fake001234"}}`
	if code, _, _ := do(t, hd, "POST", "/api/credentials", save, map[string]string{"Content-Type": "application/json"}); code != 403 {
		t.Fatalf("no header: %d", code)
	}
	code, body, _ = do(t, hd, "POST", "/api/credentials", save, dashboard)
	if code != 200 || !strings.Contains(body, `"last4":"…1234"`) || strings.Contains(body, "sk-or-v1-fake001234") {
		t.Fatalf("save: %d %s", code, body)
	}
	code, body, _ = do(t, hd, "POST", "/api/credentials", `{"name":"openrouter-management","values":{"key":"sk-or-v1-refused000"}}`, dashboard)
	if code != 422 || !strings.Contains(body, "Not saved: OpenRouter answered 401") || strings.Contains(body, "refused000") {
		t.Fatalf("refused: %d %s", code, body)
	}
	code, _, _ = do(t, hd, "POST", "/api/credentials", `{"name":"openrouter-management","remove":true}`, dashboard)
	if code != 200 || got[len(got)-1] != "DELETE /v1/credentials/openrouter-management" {
		t.Fatalf("remove: %d %v", code, got)
	}
	if code, _, _ := do(t, hd, "POST", "/api/credentials", `{"name":"../x"}`, dashboard); code != 400 {
		t.Fatalf("bad name: %d", code)
	}
}

// A key entered on another machine's desk is kept by the hub's agent-quotas
// only, travels in a direct request, and never becomes an event. With the
// hub away, nothing is saved anywhere.
func TestCredentialsLiveOnTheHub(t *testing.T) {
	const secret = "sk-or-v1-hubonlysecret1234"
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host, hb.home = filepath.Join(t.TempDir(), "desk-b"), "host-b", filepath.Join(t.TempDir(), "home-b")
	hb.paseo = filepath.Join(hb.home, ".paseo")

	var mu sync.Mutex
	hubGot := map[string]string{}
	sockA := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/credentials":
			present := hubGot["openrouter-management"] != ""
			fmt.Fprintf(w, `{"credentials":[{"name":"openrouter-management","present":%t,"last4":"…1234"}]}`, present)
		case "POST /v1/credentials/openrouter-management":
			var body struct{ Values map[string]string }
			json.NewDecoder(r.Body).Decode(&body)
			hubGot["openrouter-management"] = body.Values["key"]
			w.Write([]byte(`{"ok":true,"message":"Works","credential":{"name":"openrouter-management","present":true,"last4":"…1234"}}`))
		default:
			http.NotFound(w, r)
		}
	})
	bTouched := false
	sockB := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		bTouched = true
		http.NotFound(w, r)
	})

	var hdA http.Handler
	tsA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdA.ServeHTTP(w, r) }))
	defer tsA.Close()
	syncCfg := "[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\nhost-a = \"" + tsA.URL + "/\"\nhost-b = \"http://127.0.0.1:9/\"\n"
	writeSyncConfig(t, h, fmt.Sprintf("[keeper]\nsocket = %q\n", sockA)+syncCfg)
	writeSyncConfig(t, &hb, fmt.Sprintf("[keeper]\nsocket = %q\n", sockB)+syncCfg)
	_, hdA = testServer(t, h)
	_, hdB := testServer(t, &hb)

	// Not trusted yet: the hub refuses, and host-b saves nothing of its own.
	save := `{"name":"openrouter-management","values":{"key":"` + secret + `"}}`
	code, body, _ := do(t, hdB, "POST", "/api/credentials", save, dashboard)
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "nothing was saved") || len(hubGot) != 0 || bTouched {
		t.Fatalf("untrusted: %d %s %v %v", code, body, hubGot, bTouched)
	}
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")

	code, body, _ = do(t, hdB, "POST", "/api/credentials", save, dashboard)
	if code != 200 || !strings.Contains(body, `"host":"host-a"`) || strings.Contains(body, secret) ||
		hubGot["openrouter-management"] != secret || bTouched {
		t.Fatalf("saved on the hub: %d %s %v %v", code, body, hubGot, bTouched)
	}
	_, body, _ = do(t, hdB, "GET", "/api/credentials", "", nil)
	if !strings.Contains(body, `"host":"host-a"`) || !strings.Contains(body, `"present":true`) || bTouched {
		t.Fatalf("host-b lists the hub's keys: %s", body)
	}
	// The hub's own dashboard saves locally.
	code, body, _ = do(t, hdA, "POST", "/api/credentials", save, dashboard)
	if code != 200 || !strings.Contains(body, `"host":"host-a"`) {
		t.Fatalf("on the hub: %d %s", code, body)
	}
	// Neither desk's event store ever holds the secret.
	for _, hh := range []*harness{h, &hb} {
		if out := hh.ok(nil, "", "export"); strings.Contains(out, secret) {
			t.Fatalf("the secret is in %s's events", hh.host)
		}
	}

	// The hub away: host-b says so and saves nothing.
	tsA.Close()
	hubGot = map[string]string{}
	code, body, _ = do(t, hdB, "POST", "/api/credentials", save, dashboard)
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "The hub, host-a, cannot be reached") ||
		!strings.Contains(body, "nothing was saved") || len(hubGot) != 0 || bTouched {
		t.Fatalf("hub away: %d %s", code, body)
	}
	_, body, _ = do(t, hdB, "GET", "/api/credentials", "", nil)
	if !strings.Contains(body, `"available":false`) || !strings.Contains(body, "cannot be reached") {
		t.Fatalf("list with the hub away: %s", body)
	}
}
