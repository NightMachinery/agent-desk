package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/config"
	"github.com/NightMachinery/agent-desk/internal/store"
)

func writeSyncConfig(t *testing.T, h *harness, body string) {
	t.Helper()
	cfg := filepath.Join(h.home, ".config", "agent-desk", "config.toml")
	must(t, os.MkdirAll(filepath.Dir(cfg), 0o755))
	must(t, os.WriteFile(cfg, []byte(body), 0o644))
}

// Two machines' desks: host-a serves (the hub), host-b syncs with it. One
// config, the same on both, names both.
func TestSyncBetweenDesks(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host = filepath.Join(t.TempDir(), "desk-b"), "host-b"

	hd := http.Handler(nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hd.ServeHTTP(w, r) }))
	defer ts.Close()
	writeSyncConfig(t, h, "[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\n"+
		"host-a = \""+ts.URL+"/\"\nhost-b = \"http://127.0.0.1:9/\"\n")
	_, hd = testServer(t, h)

	hb.ok(h.as(sessB), "", "join", "far/coord")
	q := hb.ok(h.as(sessB), "ctx", "ask", "--blocked", "--title", "Remote question?")
	h.ok(h.as(sessA), "", "join", "near/coord")
	h.ok(h.as(sessA), "body", "tell", "--title", "Local notice")

	// Not trusted yet: refused, and the reason says what to run.
	if _, errOut, code := hb.run(nil, "", "sync", "now"); code == 0 || !strings.Contains(errOut, "sync trust host-b") {
		t.Fatalf("untrusted sync: %d %q", code, errOut)
	}
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")
	out := hb.ok(nil, "", "sync", "now")
	if !strings.Contains(out, "host-a: sent 2, took in 2") {
		t.Fatalf("first sync: %q", out)
	}
	if h.ok(nil, "", "export") != hb.ok(nil, "", "export") {
		t.Fatal("desks differ after a sync")
	}
	// Nothing new: nothing moves.
	if out := hb.ok(nil, "", "sync", "now"); !strings.Contains(out, "sent 0, took in 0") {
		t.Fatalf("idle sync: %q", out)
	}

	// The hub answers the remote question. The sync is live with host-b
	// (it asked a moment ago), so no ssh merge is tried.
	_, errOut, _ := h.run(nil, "", "answer", q, "yes")
	if !strings.Contains(errOut, "the desk sync takes it there within seconds") {
		t.Fatalf("answer for a synced host: %q", errOut)
	}
	// host-b takes it in and delivers it to its own session.
	hb.run(nil, "", "sync", "now")
	if !strings.Contains(hb.ok(nil, "", "export"), `"kind":"answer"`) {
		t.Fatal("the answer did not reach host-b")
	}
	if !strings.Contains(hb.ok(nil, "", "export"), `"kind":"undelivered"`) {
		t.Fatal("host-b did not try to deliver the answer it took in")
	}
	hb.run(nil, "", "sync", "now")
	if h.ok(nil, "", "export") != hb.ok(nil, "", "export") {
		t.Fatal("desks differ after the delivery came back")
	}

	status := hb.ok(nil, "", "sync")
	if !strings.Contains(status, "Mode: hub (host-a)") || !strings.Contains(status, "host-a ("+ts.URL+"/): last exchange") {
		t.Fatalf("status on host-b: %q", status)
	}
	if !strings.Contains(h.ok(nil, "", "sync"), "is the hub") {
		t.Fatal("the hub's status does not say it is the hub")
	}
	h.fails(nil, "", "this machine is the hub", "sync", "now")

	// host-a's desk is rebuilt from nothing: a new desk id. host-b sends
	// it everything again, whatever its cursors said.
	h2 := *h
	h2.desk = filepath.Join(t.TempDir(), "desk-a2")
	_, hd = testServer(t, &h2)
	h2.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")
	hb.ok(nil, "", "sync", "now")
	if h2.ok(nil, "", "export") != hb.ok(nil, "", "export") {
		t.Fatal("a rebuilt hub was not filled again")
	}
}

// Attachments travel with the events that name them, both ways.
func TestSyncMedia(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host = filepath.Join(t.TempDir(), "desk-b"), "host-b"
	hd := http.Handler(nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hd.ServeHTTP(w, r) }))
	defer ts.Close()
	writeSyncConfig(t, h, "[sync]\nmode = \"peers\"\n[sync.peers]\nhost-a = \""+ts.URL+"/\"\nhost-b = \"http://127.0.0.1:9/\"\n")
	_, hd = testServer(t, h)
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")

	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 32)...)
	must(t, os.WriteFile(filepath.Join(h.cwd, "plot.png"), tinyPNG, 0o644))
	must(t, os.WriteFile(filepath.Join(h.cwd, "note.wav"), wav, 0o644))
	name := func(b []byte, ext string) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) + ext }
	hb.ok(h.as(sessB), "", "join", "far/coord")
	hb.ok(h.as(sessB), "x", "tell", "--title", "Far", "--attach", "note.wav", "--caption", "a voice note")
	h.ok(h.as(sessA), "", "join", "near/coord")
	h.ok(h.as(sessA), "x", "tell", "--title", "Near", "--attach", "plot.png", "--caption", "a plot")

	out := hb.ok(nil, "", "sync", "now")
	if !strings.Contains(out, "attachments: fetched 1, sent 1") {
		t.Fatalf("sync: %q", out)
	}
	for _, f := range []string{filepath.Join(h.desk, "media", name(wav, ".wav")),
		filepath.Join(hb.desk, "media", name(tinyPNG, ".png"))} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("not exchanged: %v", err)
		}
	}
	// A file is refused unless its name is its hash.
	tok := hb.ok(nil, "", "sync", "token")
	req, _ := http.NewRequest("PUT", ts.URL+"/api/sync/media/"+strings.Repeat("0", 64)+".png", strings.NewReader(string(tinyPNG)))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("X-Agent-Desk-Host", "host-b")
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("a misnamed file: %s", resp.Status)
	}
}

// A read with wait returns as soon as an event lands, not at the deadline.
func TestSyncPullWaitsForNews(t *testing.T) {
	h := newHarness(t)
	_, hd := testServer(t, h)
	ts := httptest.NewServer(hd)
	defer ts.Close()
	h.ok(nil, "tok-b", "sync", "trust", "host-b")
	h.ok(h.as(sessA), "", "join", "near/coord")
	st, err := store.Open(h.desk)
	must(t, err)
	max, err := st.MaxSeq()
	must(t, err)
	st.Close()

	get := func() (*http.Response, error) {
		req, _ := http.NewRequest("GET", ts.URL+"/api/sync/events?wait=10&after="+strconv.FormatInt(max, 10), nil)
		req.Header.Set("Authorization", "Bearer tok-b")
		req.Header.Set("X-Agent-Desk-Host", "host-b")
		return http.DefaultClient.Do(req)
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		h.ok(h.as(sessA), "body", "tell", "--title", "News")
	}()
	start := time.Now()
	resp, err := get()
	must(t, err)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if took := time.Since(start); took > 5*time.Second || !strings.Contains(string(b), `"title":"News"`) {
		t.Fatalf("after %v: %s", took, b)
	}

	// A wrong token is refused.
	req, _ := http.NewRequest("GET", ts.URL+"/api/sync/events", nil)
	req.Header.Set("Authorization", "Bearer nope")
	req.Header.Set("X-Agent-Desk-Host", "host-b")
	resp, err = http.DefaultClient.Do(req)
	must(t, err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token: %s", resp.Status)
	}
}

func TestSyncTargets(t *testing.T) {
	peers := map[string]string{"a": "https://a/", "b": "https://b/", "c": "https://c/"}
	got := func(host string, s config.Sync) string {
		var out []string
		for _, t := range (&App{Host: host}).syncTargets(config.Config{Sync: s}) {
			x := t.Host
			if t.Fallback {
				x += "?"
			}
			out = append(out, x)
		}
		return strings.Join(out, " ")
	}
	hub := config.Sync{Mode: "hub", Hub: "a", Peers: peers}
	for host, want := range map[string]string{"a": "", "b": "a c?", "c": "a b?"} {
		if g := got(host, hub); g != want {
			t.Errorf("hub mode on %s: %q, want %q", host, g, want)
		}
	}
	if g := got("b", config.Sync{Mode: "peers", Peers: peers}); g != "a c" {
		t.Errorf("peers mode: %q", g)
	}
}

func TestSyncConfigChecked(t *testing.T) {
	h := newHarness(t)
	for body, want := range map[string]string{
		"[sync]\nmode = \"mesh\"\n":                                    `mode "mesh"`,
		"[sync.peers]\na = \"https://a/\"\n":                           "needs hub",
		"[sync]\nhub = \"z\"\n[sync.peers]\na = \"https://a/\"\n":      `hub "z" is not in [sync.peers]`,
		"[sync]\nmode = \"peers\"\n[sync.peers]\na = \"ftp://a/\"\n":   "not an http(s) address",
		"[sync]\nmode = \"peers\"\n[sync.peers]\na = \"https://a/\"\n": "",
	} {
		writeSyncConfig(t, h, body)
		_, err := config.Load(filepath.Join(h.home, ".config", "agent-desk", "config.toml"))
		if (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

func TestHostServiceFiles(t *testing.T) {
	p := launchdPlist(hostLabel, []string{"/u/go/bin/agent-desk", "serve", "--listen", "127.0.0.1:7740"},
		map[string]string{"PATH": "/a&b:/bin"}, "/d/host.log")
	for _, want := range []string{"<string>/u/go/bin/agent-desk</string>", "<string>127.0.0.1:7740</string>",
		"<key>PATH</key><string>/a&amp;b:/bin</string>", "<key>KeepAlive</key><true/>"} {
		if !strings.Contains(p, want) {
			t.Errorf("plist lacks %q:\n%s", want, p)
		}
	}
	u := systemdUnit([]string{"/u/agent-desk", "serve", "--listen", "127.0.0.1:7740"}, map[string]string{"PATH": "/bin"})
	if !strings.Contains(u, `ExecStart="/u/agent-desk" "serve" "--listen" "127.0.0.1:7740"`) || !strings.Contains(u, `Environment="PATH=/bin"`) {
		t.Errorf("unit:\n%s", u)
	}
}

// A restart loads the launch agent again, as launchd refuses an updated
// program under the old registration, and retries while launchd lets go.
func TestHostRestart(t *testing.T) {
	defer func(d time.Duration) { hostRegisterRetry = d }(hostRegisterRetry)
	hostRegisterRetry = time.Millisecond
	home := t.TempDir()
	var ran []string
	fail := 0
	a := &App{Exec: func(_ context.Context, _ []byte, name string, args ...string) (string, error) {
		ran = append(ran, name+" "+strings.Join(args, " "))
		if args[0] == "bootstrap" && fail > 0 {
			fail--
			return "Bootstrap failed: 5: Input/output error", errors.New("exit status 5")
		}
		return "", nil
	}}
	a.Env.Home = home
	ctx := context.Background()
	for _, goos := range []string{"darwin", "linux"} {
		if _, err := a.hostRestart(ctx, goos); err == nil || len(ran) != 0 {
			t.Fatalf("%s: a restart without a server: %v, ran %v", goos, err, ran)
		}
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", hostLabel+".plist")
	unit := filepath.Join(home, ".config", "systemd", "user", "agent-desk-host.service")
	for _, p := range []string{plist, unit} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fail = 2
	if _, err := a.hostRestart(ctx, "darwin"); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 4 || !strings.HasPrefix(ran[0], "launchctl bootout gui/") || !strings.HasSuffix(ran[3], " "+plist) {
		t.Errorf("ran %q", ran)
	}
	fail = 99
	if _, err := a.hostRestart(ctx, "darwin"); err == nil {
		t.Error("an agent that never loads is not an error")
	}
	ran = nil
	if _, err := a.hostRestart(ctx, "linux"); err != nil || len(ran) != 1 || ran[0] != "systemctl --user restart agent-desk-host.service" {
		t.Errorf("linux: %v, ran %q", err, ran)
	}
}

// host reads tailscale's serve config before publishing, so a serve made by
// hand (a one-time sudo) counts as published rather than as a refusal.
func TestServeProxy(t *testing.T) {
	status := `{"TCP":{"7740":{"HTTPS":true}},"Web":{"m.ts.net:7740":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7740"}}},` +
		`"m.ts.net:443":{"Handlers":{"/":{"Proxy":"unix:/x/caddy.sock"}}}}}`
	var ran [][]string
	a := &App{Exec: func(_ context.Context, _ []byte, _ string, args ...string) (string, error) {
		ran = append(ran, args)
		return status, nil
	}}
	ctx := context.Background()
	if got := a.serveProxy(ctx, "tailscale", "m.ts.net", 7740); got != "http://127.0.0.1:7740" {
		t.Errorf("7740: %q", got)
	}
	if got := a.serveProxy(ctx, "tailscale", "m.ts.net", 7741); got != "" {
		t.Errorf("7741: %q", got)
	}
	if len(ran) == 0 || strings.Join(ran[0], " ") != "serve status --json" {
		t.Errorf("ran %q", ran)
	}
	a.Exec = func(context.Context, []byte, string, ...string) (string, error) {
		return "", errors.New("no tailscaled")
	}
	if got := a.serveProxy(ctx, "tailscale", "m.ts.net", 7740); got != "" {
		t.Errorf("failed status: %q", got)
	}
}

// The server's loop: host-b's server reads host-a's news as it lands (the
// read waits on host-a) and sends its own within a second.
func TestSyncServerLoop(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host = filepath.Join(t.TempDir(), "desk-b"), "host-b"
	var hdA, hdB http.Handler
	tsA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdA.ServeHTTP(w, r) }))
	defer tsA.Close()
	tsB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdB.ServeHTTP(w, r) }))
	defer tsB.Close()
	writeSyncConfig(t, h, "[sync]\nhub = \"host-a\"\n[sync.peers]\nhost-a = \""+tsA.URL+"/\"\nhost-b = \""+tsB.URL+"/\"\n")
	_, hdA = testServer(t, h)
	sb, hdB0 := testServer(t, &hb)
	hdB = hdB0
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sb.syncLoop(ctx)

	has := func(hh *harness, title string) bool {
		return strings.Contains(hh.ok(nil, "", "export"), `"title":"`+title+`"`)
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("%s did not arrive", what)
	}
	h.ok(h.as(sessA), "", "join", "near/coord")
	h.ok(h.as(sessA), "body", "tell", "--title", "From the hub")
	waitFor("the hub's notice on host-b", func() bool { return has(&hb, "From the hub") })
	hb.ok(h.as(sessB), "", "join", "far/coord")
	hb.ok(h.as(sessB), "body", "tell", "--title", "From host-b")
	waitFor("host-b's notice on the hub", func() bool { return has(h, "From host-b") })
}

// GET /api/sync: what `sync status` says, as JSON, from the same function,
// and no token in it.
func TestSyncStateAPI(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host = filepath.Join(t.TempDir(), "desk-b"), "host-b"
	hd := http.Handler(nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hd.ServeHTTP(w, r) }))
	defer ts.Close()

	// Off: no peers, and the page says so.
	_, hd = testServer(t, h)
	var off syncState
	code, body, _ := do(t, hd, "GET", "/api/sync", "", nil)
	must(t, json.Unmarshal([]byte(body), &off))
	if code != http.StatusOK || off.Mode != "off" || off.Host != "host-a" || off.Peers == nil || len(off.Peers) != 0 || off.Server != nil {
		t.Fatalf("sync off: %d %s", code, body)
	}
	if !strings.HasPrefix(off.Config, filepath.Join("~", ".config")) {
		t.Errorf("config path %q: want it under ~", off.Config)
	}

	writeSyncConfig(t, h, "[sync]\nhub = \"host-a\"\n[sync.peers]\nhost-a = \""+ts.URL+"/\"\nhost-b = \"http://127.0.0.1:9/\"\n"+
		"host-c = \"http://127.0.0.1:9/\"\n")
	_, hd = testServer(t, h)
	tok := hb.ok(nil, "", "sync", "token")
	h.ok(nil, tok, "sync", "trust", "host-b")
	hb.ok(h.as(sessB), "", "join", "far/coord")
	hb.ok(nil, "", "sync", "now", "host-a")

	get := func(hd http.Handler) syncState {
		t.Helper()
		code, body, _ := do(t, hd, "GET", "/api/sync", "", nil)
		if code != http.StatusOK || strings.Contains(body, tok) || strings.Contains(body, tokenHash(tok)) {
			t.Fatalf("GET /api/sync: %d %s", code, body)
		}
		var s syncState
		must(t, json.Unmarshal([]byte(body), &s))
		return s
	}
	peer := func(s syncState, host string) syncPeerState {
		t.Helper()
		for _, p := range s.Peers {
			if p.Host == host {
				return p
			}
		}
		t.Fatalf("no peer %s in %+v", host, s.Peers)
		return syncPeerState{}
	}

	// The hub: it only answers; host-b came to it a moment ago, host-c never.
	hub := get(hd)
	if hub.Mode != "hub" || hub.Hub != "host-a" || hub.Syncs || hub.Seq == 0 {
		t.Fatalf("on the hub: %+v", hub)
	}
	if b := peer(hub, "host-b"); b.Role != "client" || !b.Trusted || b.State != "live" || b.LastOK == "" || b.URL != "http://127.0.0.1:9/" {
		t.Errorf("host-b on the hub: %+v", b)
	}
	if c := peer(hub, "host-c"); c.Role != "client" || c.Trusted || c.State != "never" {
		t.Errorf("host-c on the hub: %+v", c)
	}

	// host-b: the hub is its peer, with cursors; host-c a fallback that fails.
	hb.run(nil, "", "sync", "now", "host-c")
	_, hdB := testServer(t, &hb)
	b := get(hdB)
	if b.Mode != "hub" || b.Host != "host-b" || !b.Syncs {
		t.Fatalf("on host-b: %+v", b)
	}
	if a := peer(b, "host-a"); a.Role != "hub" || a.URL != ts.URL+"/" || a.State != "live" || a.Pushed == 0 || a.Pulled == 0 {
		t.Errorf("the hub on host-b: %+v", a)
	}
	if c := peer(b, "host-c"); c.Role != "fallback" || c.State != "failing" || c.Error == "" || c.FailingSince == "" {
		t.Errorf("host-c on host-b: %+v", c)
	}

	// The command prints the same state.
	out := hb.ok(nil, "", "sync")
	for _, want := range []string{"Mode: hub (host-a); this machine (host-b) syncs with the hub",
		"host-a (" + ts.URL + "/): last exchange", "host-c (http://127.0.0.1:9/): failing since"} {
		if !strings.Contains(out, want) {
			t.Errorf("sync status lacks %q:\n%s", want, out)
		}
	}
}
