package cli

import (
	"net/http"
	"strings"
	"testing"
)

func TestSpendProxiesAgentQuotas(t *testing.T) {
	h := newHarness(t)
	var asked string
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/spend" {
			http.NotFound(w, r)
			return
		}
		asked = r.URL.Query().Get("days")
		w.Write([]byte(`{"schema_version":1,"days":7,"rows":[{"date":"2026-01-02","provider":"openrouter","model":"m","cost":1.5}],"seats":[]}`))
	})
	_, hd := testServer(t, h)
	code, body, _ := do(t, hd, "GET", "/api/spend?days=7", "", nil)
	if code != http.StatusOK || asked != "7" || !strings.Contains(body, `"available":true`) || !strings.Contains(body, `"cost":1.5`) {
		t.Fatalf("spend: %d %s (asked %q)", code, body, asked)
	}
	if code, _, _ := do(t, hd, "GET", "/api/spend?days=0", "", nil); code != http.StatusBadRequest {
		t.Fatalf("days=0: %d", code)
	}
}

func TestSpendOldAgentQuotas(t *testing.T) {
	h := newHarness(t)
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`404 page not found`))
	})
	_, hd := testServer(t, h)
	_, body, _ := do(t, hd, "GET", "/api/spend", "", nil)
	if !strings.Contains(body, `"available":false`) || !strings.Contains(body, "too old") {
		t.Fatalf("old daemon: %s", body)
	}
}
