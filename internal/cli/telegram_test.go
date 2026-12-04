package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/NightMachinery/agent-desk/internal/store"
)

// sent is one request the fake Bot API got.
type sent struct {
	Method, Chat, Text, File string
	Size                     int
}

// fakeBotAPI records what it is sent, for the token tok.
func fakeBotAPI(t *testing.T, tok string) (*httptest.Server, func() []sent) {
	var mu sync.Mutex
	var got []sent
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, ok := strings.CutPrefix(r.URL.Path, "/bot"+tok+"/")
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"ok":false,"description":"Unauthorized"}`)
			return
		}
		s := sent{Method: method}
		switch method {
		case "sendMessage":
			var m struct {
				ChatID string `json:"chat_id"`
				Text   string `json:"text"`
			}
			json.NewDecoder(r.Body).Decode(&m)
			s.Chat, s.Text = m.ChatID, m.Text
		case "sendDocument":
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				t.Errorf("multipart: %v", err)
			}
			s.Chat, s.Text = r.FormValue("chat_id"), r.FormValue("caption")
			f, hdr, err := r.FormFile("document")
			if err != nil {
				t.Errorf("no document: %v", err)
			} else {
				b, _ := io.ReadAll(f)
				s.File, s.Size = hdr.Filename, len(b)
			}
		}
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
		io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	t.Cleanup(ts.Close)
	return ts, func() []sent {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
}

// A deliverable's files go to the user's Telegram chat: those auto_send
// names as soon as it is filed here, any of them from the dashboard's
// button or the command. One too big for the Bot API is named in a message
// instead.
func TestTelegram(t *testing.T) {
	h := newHarness(t)
	const uuid = "22222222-0000-4000-8000-0000000000f1"
	writePaseoRecord(t, h.paseo, uuid, sessA, "", "App coordinator")
	env := map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessA, "PASEO_AGENT_ID": uuid}
	h.ok(env, "", "join", "app/coord")
	file := func(name string, n int) string {
		p := filepath.Join(h.home, name)
		must(t, os.WriteFile(p, []byte("PK\x03\x04"+strings.Repeat("x", n)), 0o644))
		return p
	}
	_, hd := testServer(t, h)
	view := func() bool {
		_, body, _ := do(t, hd, "GET", "/api/view", "", nil)
		var v struct{ Telegram bool }
		must(t, json.Unmarshal([]byte(body), &v))
		return v.Telegram
	}

	// Not set up: nothing is sent, and the dashboard shows no button.
	h.fails(nil, "", "Telegram is not set up here", "telegram", "--test")
	h.ok(env, "", "deliverable", "--title", "Build 0", "--attach", file("app-0.apk", 10), "--caption", "Build 0")
	if view() {
		t.Fatal("the dashboard offers Telegram without telegram.toml")
	}

	ts, got := fakeBotAPI(t, "1:T")
	tg := filepath.Join(h.home, ".config", "agent-desk", "telegram.toml")
	must(t, os.MkdirAll(filepath.Dir(tg), 0o755))
	must(t, os.WriteFile(tg, []byte("bot_token = \"1:T\"\nchat_id = \"42\"\nauto_send = [\".apk\"]\nmax_upload_mb = 1\napi_url = \""+ts.URL+"\"\n"), 0o600))
	if !view() {
		t.Fatal("the dashboard does not offer Telegram")
	}
	if out := h.ok(nil, "", "telegram", "--test"); !strings.Contains(out, "Sent a test message") {
		t.Fatalf("test: %s", out)
	}
	if g := got(); len(g) != 1 || g[0].Method != "sendMessage" || g[0].Chat != "42" || !strings.Contains(g[0].Text, "host-a") {
		t.Fatalf("test message: %+v", g)
	}

	// An APK goes at once, with the title in its caption; a PDF does not.
	apk := h.ok(env, "Install it.", "deliverable", "--title", "Android build 1", "--attach", file("app-debug.apk", 2000), "--caption", "Debug build")
	if g := got(); len(g) != 1 || g[0].Method != "sendDocument" || g[0].File != "app-debug.apk" || g[0].Size != 2004 ||
		g[0].Chat != "42" || !strings.Contains(g[0].Text, "Android build 1\nDebug build\nexample-proj/app/coord · "+apk) {
		t.Fatalf("auto send: %+v", g)
	}
	pdf := h.ok(env, "", "deliverable", "--title", "Report", "--attach", file("report.pdf", 10), "--caption", "The report")
	if g := got(); len(g) != 0 {
		t.Fatalf("a PDF was sent on its own: %+v", g)
	}

	// The button sends it, and says so.
	code, body, _ := do(t, hd, "POST", "/api/telegram", `{"id":"`+pdf+`"}`, dashboard)
	if code != 200 || !strings.Contains(body, "Sent report.pdf") {
		t.Fatalf("button: %d %s", code, body)
	}
	if g := got(); len(g) != 1 || g[0].File != "report.pdf" {
		t.Fatalf("button sent: %+v", g)
	}
	code, body, _ = do(t, hd, "POST", "/api/telegram", `{"id":"`+pdf+`"}`, map[string]string{"Content-Type": "application/json"})
	if code != 403 {
		t.Fatalf("a request from outside the dashboard: %d %s", code, body)
	}

	// Too big for the Bot API: a message names it.
	big := h.ok(env, "", "deliverable", "--title", "Release build", "--attach", file("app-release.zip", 3<<20), "--caption", "Release build")
	if out := h.ok(nil, "", "telegram", big); !strings.Contains(out, "over Telegram's 1 MB limit") {
		t.Fatalf("too big: %s", out)
	}
	if g := got(); len(g) != 1 || g[0].Method != "sendMessage" || !strings.Contains(g[0].Text, "Release build: app-release.zip") {
		t.Fatalf("too big sent: %+v", g)
	}

	// Only a deliverable with a file; and another machine's deliverable is
	// that machine's to send.
	note := h.ok(env, "x", "tell", "--title", "A notice")
	h.fails(nil, "", "is not a deliverable", "telegram", note)
	site := h.ok(env, "", "deliverable", "--title", "Site", "--url", "https://example.org/")
	h.fails(nil, "", "has no file to send", "telegram", site)
	d := h.loadDesk()
	e, err := d.Resolve(apk)
	must(t, err)
	e.Host = "host-b"
	a, _, _ := h.app(nil, "")
	a.autoSend([]store.Event{e})
	if g := got(); len(g) != 0 {
		t.Fatalf("another machine's deliverable was sent: %+v", g)
	}

	// A file others may read is refused, since it holds the token.
	must(t, os.Chmod(tg, 0o644))
	h.fails(nil, "", "chmod 600", "telegram", "--test")
	must(t, os.Chmod(tg, 0o600))

	// A scratch store never reads the user's telegram.toml.
	scratch := map[string]string{"AGENT_DESK_HOME": filepath.Join(t.TempDir(), "scratch")}
	h.fails(scratch, "", "Telegram is not set up here", "telegram", "--test")
}
