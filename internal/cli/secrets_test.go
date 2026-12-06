package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/store"
)

// The value is fabricated.
const secretValue = `hunter2 'x' $HOME`

func TestSecrets(t *testing.T) {
	h := newHarness(t)
	a, b := h.as(sessA), h.as(sessB)
	h.ok(a, "", "join", "--project", "ops", "harden/coord")
	user := func() *App { app, _, _ := h.app(nil, ""); return app }
	ctx := context.Background()

	q := h.ok(a, "To log in to eva over ssh and run sudo.", "ask", "--secret", "eva-sudo", "--blocked", "--title", "Password for eva (sudo)")
	h.fails(a, "x", "takes no --choices", "ask", "--secret", "x", "--choices", "c.json", "--blocked", "--title", "T")
	h.fails(a, "x", "--secret needs a name", "ask", "--secret", "Eva Sudo", "--blocked", "--title", "T")

	// Nothing given yet.
	h.fails(a, "", "no secret eva-sudo", "secret", "run", "eva-sudo", "--stdin", "--", "true")
	_, err := user().secretGive(ctx, q, "", "", false)
	if err == nil {
		t.Fatal("gave an empty secret")
	}
	res, err := user().secretGive(ctx, q, secretValue, "", false)
	must(t, err)
	if res["expires"] != "" {
		t.Fatalf("no lifetime is until revoked: %v", res)
	}
	if v, _ := h.secrets.Get("eva-sudo"); v != secretValue {
		t.Fatalf("store: %q", v)
	}
	// The value is on no event; the answer says how to use it.
	st, err := store.Open(h.desk)
	must(t, err)
	evs, err := st.All()
	must(t, err)
	st.Close()
	raw, _ := json.Marshal(evs)
	if strings.Contains(string(raw), "hunter2") {
		t.Fatal("the value is in the event store")
	}
	if item := h.ok(nil, "", "render", "--print", "item", q); !strings.Contains(item, "secret run eva-sudo") {
		t.Fatalf("the answer lacks how to use it:\n%s", item)
	}

	// The agent that asked uses it: on stdin, output redacted.
	out := h.ok(a, "", "secret", "run", "eva-sudo", "--stdin", "--", "sh", "-c", `IFS= read -r v; echo "got $v"`)
	if out != "got [secret eva-sudo]" {
		t.Fatalf("stdin: %q", out)
	}
	out = h.ok(a, "", "secret", "run", "eva-sudo", "--env", "PW", "--", "sh", "-c", `[ "$PW" = "$1" ] && echo match`, "-", secretValue)
	if !strings.HasPrefix(out, "match") {
		t.Fatalf("env: %q", out)
	}
	if _, errOut, code := h.run(a, "", "secret", "run", "eva-sudo", "--stdin", "--", "sh", "-c", "exit 7"); code != 7 || errOut != "" {
		t.Fatalf("exit status: %d %q", code, errOut)
	}
	h.fails(a, "", "exactly one of", "secret", "run", "eva-sudo", "--", "true")

	// Another agent asks the user first, showing the command; a second run
	// waits on the same request.
	n0 := h.count()
	out, _, code := h.run(b, "", "secret", "run", "eva-sudo", "--stdin", "--", "cat")
	if code != SecretWaiting || !strings.Contains(out, "Asked the user") {
		t.Fatalf("B: %d %q", code, out)
	}
	if _, _, code := h.run(b, "", "secret", "run", "eva-sudo", "--stdin", "--", "cat"); code != SecretWaiting || h.count() != n0+1 {
		t.Fatalf("B again: %d, %d events", code, h.count()-n0)
	}
	h.fails(b, "x", "already on the desk", "ask", "--secret", "eva-sudo", "--blocked", "--title", "T")
	req := strings.Fields(h.ok(nil, "", "search", "use secret eva-sudo"))[0]
	first := req
	if item := h.ok(nil, "", "render", "--print", "item", req); !strings.Contains(item, "  cat\n") {
		t.Fatalf("the request lacks the command:\n%s", item)
	}
	_, err = user().secretDecide(req, true)
	must(t, err)
	if out := h.ok(b, "", "secret", "run", "eva-sudo", "--stdin", "--", "cat"); out != "[secret eva-sudo]" {
		t.Fatalf("B approved: %q", out)
	}
	if out := h.ok(b, "", "secret", "run", "eva-sudo", "--stdin", "--", "true"); out != "" {
		t.Fatalf("B, another command: %q", out)
	}
	if out := h.ok(b, "", "secret", "list"); !strings.Contains(out, "eva-sudo (host-a, until revoked): yours") {
		t.Fatalf("list: %s", out)
	}

	// Revoked by the user: no more uses.
	_, err = user().secretRevoke(ctx, "host-a", "eva-sudo")
	must(t, err)
	if _, err := h.secrets.Get("eva-sudo"); err == nil {
		t.Fatal("revoked but kept")
	}
	h.fails(a, "", "was revoked", "secret", "run", "eva-sudo", "--stdin", "--", "true")

	// Asked again, given for a day with each use approved: the agent's own
	// runs ask too, once per approval and per command.
	q = h.ok(a, "Again.", "ask", "--secret", "eva-sudo", "--blocked", "--title", "Password for eva, again")
	_, err = user().secretGive(ctx, q, secretValue, "24h", true)
	must(t, err)
	if _, _, code := h.run(a, "", "secret", "run", "eva-sudo", "--stdin", "--", "true"); code != SecretWaiting {
		t.Fatalf("each use: %d", code)
	}
	req = strings.Fields(h.ok(nil, "", "search", "asks to run a command"))[0]
	_, err = user().secretDecide(req, true)
	must(t, err)
	h.ok(a, "", "secret", "run", "eva-sudo", "--stdin", "--", "true")
	if _, _, code := h.run(a, "", "secret", "run", "eva-sudo", "--stdin", "--", "true"); code != SecretWaiting {
		t.Fatalf("an approval served twice: %d", code)
	}
	// The grant to B ended with the old secret; B's new request is denied.
	if _, _, code := h.run(b, "", "secret", "run", "eva-sudo", "--stdin", "--", "id"); code != SecretWaiting {
		t.Fatalf("B kept its grant across a new secret: %d", code)
	}
	var breq string
	for _, f := range strings.Split(h.ok(nil, "", "search", "Let claude"), "\n") {
		if id := strings.Fields(f)[0]; id != first {
			breq = id
		}
	}
	_, err = user().secretDecide(breq, false)
	must(t, err)
	h.fails(b, "", "denied", "secret", "run", "eva-sudo", "--stdin", "--", "id")

	// A day later it has expired; the sweep deletes it and says so.
	h.now = h.now.Add(25 * time.Hour)
	h.fails(a, "", "expired", "secret", "run", "eva-sudo", "--stdin", "--", "true")
	must(t, user().secretSweep(map[string]bool{}))
	if _, err := h.secrets.Get("eva-sudo"); err == nil {
		t.Fatal("expired but kept")
	}
	if out := h.ok(a, "", "secret", "list"); out != "No secrets on the desk." {
		t.Fatalf("list after expiry: %s", out)
	}

	// Only agents run secrets; and the agent can forget its own.
	h.fails(nil, "", "only agents", "secret", "run", "eva-sudo", "--stdin", "--", "true")
	q = h.ok(a, "Once more.", "ask", "--secret", "eva-sudo", "--blocked", "--title", "T")
	_, err = user().secretGive(ctx, q, secretValue, "168h", false)
	must(t, err)
	h.fails(b, "", "not yours", "secret", "forget", "eva-sudo")
	h.ok(a, "", "secret", "forget", "eva-sudo")
	h.fails(a, "", "was revoked", "secret", "run", "eva-sudo", "--stdin", "--", "true")
}

// A secret asked on another machine goes there; with no address for it,
// nothing is saved anywhere.
func TestSecretOtherMachine(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.host = "host-b"
	h.ok(a, "", "join", "--project", "ops", "harden/coord")
	q := h.ok(a, "Why.", "ask", "--secret", "eva-sudo", "--blocked", "--title", "T")
	h.host = "host-a"
	app, _, _ := h.app(nil, "")
	if _, err := app.secretGive(context.Background(), q, secretValue, "", false); err == nil || !strings.Contains(err.Error(), "no address for it") {
		t.Fatalf("give: %v", err)
	}
	if len(h.secrets.m) != 0 {
		t.Fatal("kept on the wrong machine")
	}
}

func TestRedactor(t *testing.T) {
	var out bytes.Buffer
	r := newRedactor(&out, "s3cr3t", "[x]")
	for _, p := range []string{"a s3", "cr", "3t b s3cr3", "t s3c"} {
		_, _ = r.Write([]byte(p))
	}
	r.Flush()
	if out.String() != "a [x] b [x] s3c" {
		t.Fatalf("%q", out.String())
	}
}

// Answered on host-a's dashboard for an agent on host-b: the value goes
// to host-b's store over the sync link, and the agent there uses it.
func TestSecretGivenAcrossMachines(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host, hb.secrets = filepath.Join(t.TempDir(), "desk-b"), "host-b", newMemSecrets()

	hd := http.Handler(nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hd.ServeHTTP(w, r) }))
	defer ts.Close()
	writeSyncConfig(t, h, "[sync]\nmode = \"hub\"\nhub = \"host-b\"\n[sync.peers]\n"+
		"host-b = \""+ts.URL+"/\"\nhost-a = \"http://127.0.0.1:9/\"\n")
	_, hd = testServer(t, &hb)
	hb.ok(nil, h.ok(nil, "", "sync", "token"), "sync", "trust", "host-a")

	a := h.as(sessA)
	hb.ok(a, "", "join", "--project", "ops", "harden/coord")
	q := hb.ok(a, "Why.", "ask", "--secret", "eva-sudo", "--blocked", "--title", "Password for eva")
	h.ok(nil, "", "sync", "now")

	// From host-a's dashboard.
	_, hda := testServer(t, h)
	body, _ := json.Marshal(map[string]any{"action": "give", "id": q, "value": secretValue, "ttl": "168h"})
	code, resp, _ := do(t, hda, "POST", "/api/secret", string(body), dashboard)
	if code != 200 || !strings.Contains(resp, `"host":"host-b"`) {
		t.Fatalf("give: %d %s", code, resp)
	}
	if v, _ := hb.secrets.Get("eva-sudo"); v != secretValue || len(h.secrets.m) != 0 {
		t.Fatalf("stores: b %q, a %v", v, h.secrets.m)
	}
	if strings.Contains(resp, "hunter2") {
		t.Fatal("the answer echoes the value")
	}
	h.ok(nil, "", "sync", "now")
	if out := hb.ok(a, "", "secret", "run", "eva-sudo", "--stdin", "--", "cat"); out != "[secret eva-sudo]" {
		t.Fatalf("run on host-b: %q", out)
	}

	// Without the sync token, host-b refuses.
	code, _, _ = do(t, hd, "POST", "/api/sync/secret", `{"name":"x","value":"y"}`, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("untrusted: %d", code)
	}

	// Revoked from host-a: host-b deletes it at once.
	body, _ = json.Marshal(map[string]any{"action": "revoke", "name": "eva-sudo", "host": "host-b"})
	if code, resp, _ := do(t, hda, "POST", "/api/secret", string(body), dashboard); code != 200 {
		t.Fatalf("revoke: %d %s", code, resp)
	}
	if _, err := hb.secrets.Get("eva-sudo"); err == nil {
		t.Fatal("revoked but kept on host-b")
	}
}
