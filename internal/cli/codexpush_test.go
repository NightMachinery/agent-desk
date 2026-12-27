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

	"github.com/NightMachinery/agent-desk/internal/codexacct"
)

// writeCodexLogin stores a login of user as alias in home, made at at, with
// an access token good for ten days.
func writeCodexLogin(t *testing.T, home, alias, user, name string, at time.Time) {
	t.Helper()
	var doc map[string]any
	must(t, json.Unmarshal(fakeCodexAuth(t, user), &doc))
	tokens := doc["tokens"].(map[string]any)
	tokens["access_token"] = "e30." + base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d,"n":%q}`, at.Add(240*time.Hour).Unix(), name))) + ".sig"
	tokens["refresh_token"] = "renew-" + name
	doc["last_refresh"] = at.UTC().Format(time.RFC3339)
	b, _ := json.Marshal(doc)
	must(t, os.MkdirAll(home, 0o700))
	must(t, os.WriteFile(filepath.Join(home, "auth_"+alias+".json"), b, 0o600))
}

func renewalToken(t *testing.T, path string) string {
	t.Helper()
	var doc struct{ Tokens map[string]string }
	b, err := os.ReadFile(path)
	must(t, err)
	must(t, json.Unmarshal(b, &doc))
	return doc.Tokens["refresh_token"]
}

// accessName is the name writeCodexLogin gave the login in path.
func accessName(t *testing.T, path string) string {
	t.Helper()
	var doc struct{ Tokens map[string]string }
	must(t, json.Unmarshal(mustRead(t, path), &doc))
	claims, err := base64.RawURLEncoding.DecodeString(strings.Split(doc.Tokens["access_token"], ".")[1])
	must(t, err)
	var c struct{ N string }
	must(t, json.Unmarshal(claims, &c))
	return c.N
}

// The hub renews its logins and a machine codex.push names gets their access
// tokens, over the sync; it gets its own back when it is no longer named.
func TestCodexPush(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host, hb.home = filepath.Join(t.TempDir(), "desk-b"), "host-b", filepath.Join(t.TempDir(), "home-b")
	h.fails(h.as("s1"), "", "settings are the user's", "pref", "set", "codex.push", "host-b")
	h.fails(nil, "", "codex.push is off", "pref", "set", "codex.push", "host b")
	h.fails(nil, "", "codex.push is off", "pref", "set", "codex.push", "on")

	var hdA http.Handler
	var bodies []string
	tsA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		hdA.ServeHTTP(rec, r)
		if strings.HasSuffix(r.URL.Path, "/codex-logins") {
			bodies = append(bodies, rec.Body.String())
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}))
	defer tsA.Close()
	cfg := "[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\nhost-a = \"" + tsA.URL + "/\"\nhost-b = \"http://127.0.0.1:9/\"\n"
	writeSyncConfig(t, h, cfg)
	writeSyncConfig(t, &hb, cfg)
	_, hdA = testServer(t, h)

	homeA, homeB := filepath.Join(h.home, ".codex"), filepath.Join(hb.home, ".codex")
	writeCodexLogin(t, homeA, "a", "ann", "hub-a", h.now.Add(-4*24*time.Hour)) // due
	writeCodexLogin(t, homeA, "b", "bob", "hub-b", h.now)
	writeCodexLogin(t, homeB, "a", "ann", "own-a", h.now)
	must(t, os.WriteFile(filepath.Join(homeB, "auth.json"), mustRead(t, filepath.Join(homeB, "auth_a.json")), 0o600))

	renewals := 0
	openai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]string
		_ = json.NewDecoder(r.Body).Decode(&q)
		if q["refresh_token"] != "renew-hub-a" {
			t.Errorf("renewed with %q", q["refresh_token"])
		}
		renewals++
		tmp := t.TempDir()
		writeCodexLogin(t, tmp, "a", "ann", "hub-a2", h.now)
		var doc struct{ Tokens json.RawMessage }
		must(t, json.Unmarshal(mustRead(t, filepath.Join(tmp, "auth_a.json")), &doc))
		_, _ = w.Write(doc.Tokens)
	}))
	defer openai.Close()

	hubPass := func() CodexPush {
		t.Helper()
		a, _, _ := h.app(nil, "")
		defer func() { a.st.Close() }()
		d, err := a.load()
		must(t, err)
		p, err := a.renewForPush(context.Background(), d, codexacct.Renewer{URL: openai.URL, Now: a.Now})
		must(t, err)
		return p
	}
	follow := func() (CodexPush, bool) {
		t.Helper()
		a, _, _ := hb.app(nil, "")
		a.HTTP = http.DefaultClient
		defer func() { a.st.Close() }()
		d, err := a.load()
		must(t, err)
		p, changed, err := a.followCodexLogins(context.Background(), d)
		must(t, err)
		return p, changed
	}

	// Off: the hub renews nothing for others and gives nothing away.
	if p := hubPass(); len(p.To) != 0 || renewals != 0 {
		t.Fatalf("off, the hub: %+v, %d renewals", p, renewals)
	}
	if p, changed := follow(); p.From != "" || changed || len(bodies) != 0 {
		t.Fatalf("off, the machine: %+v %v", p, changed)
	}

	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")
	hb.ok(nil, "", "pref", "set", "codex.push", "host-b")
	// The machine thinks it is named, the hub does not (yet): refused.
	if p, changed := follow(); changed || !strings.Contains(p.Error, "does not keep Codex logins for host-b") {
		t.Fatalf("not named on the hub: %+v %v", p, changed)
	}
	h.ok(nil, "", "pref", "set", "codex.push", "host-b")
	if p := hubPass(); len(p.To) != 1 || len(p.Problems) != 0 || renewals != 1 {
		t.Fatalf("the hub: %+v, %d renewals", p, renewals)
	}
	if hubPass(); renewals != 1 {
		t.Error("renewed again at once")
	}
	if p, changed := follow(); p.From != "host-a" || p.Error != "" || len(p.Problems) != 0 || !changed {
		t.Fatalf("the machine: %+v %v", p, changed)
	}
	for _, f := range []string{"auth_a.json", "auth_b.json", "auth.json"} {
		if got := renewalToken(t, filepath.Join(homeB, f)); got != "" {
			t.Errorf("%s holds a renewal token", f)
		}
	}
	if name := accessName(t, filepath.Join(homeB, "auth.json")); name != "hub-a2" {
		t.Errorf("the live login is %s, not the hub's renewed one", name)
	}
	if all := strings.Join(bodies, ""); strings.Contains(all, "renew-") || !strings.Contains(all, "access_token") {
		t.Error("the answers: a renewal token, or no access token")
	}
	if _, changed := follow(); changed {
		t.Error("the same logins changed something")
	}
	kept := string(mustRead(t, filepath.Join(hb.desk, "codex-push.json")))
	if strings.Contains(kept, "e30.") {
		t.Error("the memory holds a token")
	}
	if out := hb.ok(nil, "", "codex", "accounts"); !strings.Contains(out, "login from host-a, good until") {
		t.Errorf("codex accounts: %s", out)
	}
	if out := h.ok(nil, "", "codex", "accounts"); !strings.Contains(out, "Keeps these logins for host-b.") {
		t.Errorf("codex accounts on the hub: %s", out)
	}
	hb.fails(nil, "", "forget it on host-a", "codex", "forget", "a")

	// A stranger, and a wrong token.
	for _, hdr := range []map[string]string{{}, {"X-Agent-Desk-Host": "host-b", "Authorization": "Bearer nope"}} {
		if code, body, _ := do(t, hdA, "GET", "/api/sync/codex-logins", "", hdr); code != 401 || strings.Contains(body, "e30.") {
			t.Errorf("%v: %d", hdr, code)
		}
	}

	// The hub away: what is here stays.
	hdUp := hdA
	hdA = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) })
	if p, changed := follow(); changed || p.Error == "" || p.At.IsZero() || renewalToken(t, filepath.Join(homeB, "auth.json")) != "" {
		t.Errorf("the hub away: %+v %v", p, changed)
	}
	hdA = hdUp

	// Forgotten on the hub: the machine's own login of it comes back.
	h.ok(nil, "", "codex", "forget", "a")
	if _, changed := follow(); !changed || renewalToken(t, filepath.Join(homeB, "auth.json")) != "renew-own-a" {
		t.Error("the own login did not come back")
	}
	writeCodexLogin(t, homeA, "a", "ann", "hub-a3", h.now)
	if _, changed := follow(); !changed {
		t.Error("the hub's login did not come again")
	}
	// Off: its own again, and nothing more is asked.
	hb.ok(nil, "", "pref", "set", "codex.push", "off")
	n := len(bodies)
	if p, changed := follow(); !changed || p.From != "" || renewalToken(t, filepath.Join(homeB, "auth.json")) != "renew-own-a" || len(bodies) != n {
		t.Errorf("off: %+v %v", p, changed)
	}
	if _, err := os.Stat(filepath.Join(hb.desk, "codex-push.json")); !os.IsNotExist(err) {
		t.Error("the memory is still there")
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return b
}
