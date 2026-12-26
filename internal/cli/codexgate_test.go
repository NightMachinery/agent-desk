package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexgate"
)

// The gate's settings are the user's; a pass sends what they say, and the
// command shows it. The gate itself is stood in for in internal/codexgate;
// here its ssh answers every request alike.
func TestCodexGate(t *testing.T) {
	h := newHarness(t)
	if out := h.ok(nil, "", "codex", "gate"); !strings.Contains(out, "No gate is set") {
		t.Fatalf("unset: %s", out)
	}
	h.fails(h.as("s1"), "", "settings are the user's", "pref", "set", "codex.gate", "vps")
	h.fails(nil, "", "codex.programs", "pref", "set", "codex.programs", "bot cis")
	h.fails(nil, "", "codex.gate is off", "pref", "set", "codex.gate", "-oProxyCommand=x")
	h.ok(nil, "", "pref", "set", "codex.gate", "vps")
	h.ok(nil, "", "pref", "set", "codex.programs", "bot: cis gone wait")
	h.ok(nil, "", "pref", "set", "quota.reserve", "codex:cis=35, codex:cis@vps.bot/5h=0")

	home := filepath.Join(h.home, ".codex")
	must(t, os.MkdirAll(home, 0o700))
	access := "e30." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, h.now.Add(200*time.Hour).Unix()))) + ".sig"
	var doc map[string]any
	must(t, json.Unmarshal(fakeCodexAuth(t, "ann"), &doc))
	doc["tokens"].(map[string]any)["access_token"] = access
	doc["last_refresh"] = h.now.UTC().Format(time.RFC3339)
	b, _ := json.Marshal(doc)
	must(t, os.WriteFile(filepath.Join(home, "auth_cis.json"), b, 0o600))

	log, ssh := filepath.Join(h.home, "log"), filepath.Join(h.home, "ssh")
	must(t, os.WriteFile(ssh, []byte(`#!/bin/sh
for last; do :; done
{ echo "$last"; case "$last" in *data-binary*) cat; echo;; esac; } >> '`+log+`'
printf '{"revision":4,"accounts":[],"programs":[]}\n200'
`), 0o700))
	apps := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"result":{"tools":[{"name":"pets.do","_meta":{"connector_name":"Pets","link_id":"implicit_link::pets"}}]}}`)
	}))
	defer apps.Close()

	pass := func() (gateMemory, bool) {
		t.Helper()
		a, _, _ := h.app(map[string]string{"AGENT_DESK_SSH": ssh}, "")
		a.GateApps = codexgate.Apps{URL: apps.URL}
		d, err := a.load()
		must(t, err)
		plan, err := a.gatePlan(d)
		must(t, err)
		m, ran, err := a.gatePass(context.Background(), plan)
		must(t, err)
		a.st.Close()
		return m, ran
	}
	if _, ran := pass(); !ran {
		t.Fatal("the first pass did not run")
	}
	got, _ := os.ReadFile(log)
	for _, want := range []string{
		`{"revision":5,"paused":false,"programs":{"bot":{"paused":false,"when_spent":"wait","accounts":[{"name":"cis","weekly":65,"short":100},{"name":"gone","weekly":100,"short":100}]}}}`,
		"-X PUT", "http://gate/accounts/cis", access,
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("the gate was not sent %s:\n%s", want, got)
		}
	}
	if strings.Contains(string(got), "refresh-ann") || strings.Contains(string(got), "example.invalid") {
		t.Error("the gate got more than a token")
	}
	kept, _ := os.ReadFile(filepath.Join(h.desk, "codex-gate.json"))
	if len(kept) == 0 || strings.Contains(string(kept), access) {
		t.Errorf("the memory: %s", kept)
	}
	// Again at once: not looked at. A change: at once.
	if _, ran := pass(); ran {
		t.Error("looked again too soon")
	}
	h.ok(nil, "", "pref", "set", "codex.gate", "vps paused")
	if _, ran := pass(); !ran {
		t.Error("the pause waited")
	}
	out := h.ok(h.as("s1"), "", "codex", "gate")
	for _, want := range []string{"Gate on vps, paused", "bot (waits when its account is spent)",
		"cis          stops at 65% (codex:cis) of the week, 100% (codex:cis@vps.bot/5h) of the 5 hours", `gone: no Codex account "gone"`} {
		if !strings.Contains(out, want) {
			t.Errorf("codex gate lacks %q:\n%s", want, out)
		}
	}
}
