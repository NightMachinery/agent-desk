package codexgate

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/reserve"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// gate stands in for the program on the other machine. It is reached the
// real way: a stand-in for ssh runs the command, with curl, in a shell whose
// home holds the socket.
type gate struct {
	t        *testing.T
	mu       sync.Mutex // the race detector does not see an order across processes
	ssh      string
	accounts map[string]Token
	rules    Rules
	log      []string // what changed, in order
	refuse   string   // a path that is refused
	trouble  string
}

func newGate(t *testing.T) *gate {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	home, err := os.MkdirTemp("/tmp", "gate") // a socket's path must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	sock := filepath.Join(home, socket)
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	g := &gate{t: t, accounts: map[string]Token{}, ssh: filepath.Join(home, "ssh")}
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> '%s/args'\nfor last; do :; done\nHOME='%s' exec sh -c \"$last\"\n", home, home)
	if err := os.WriteFile(g.ssh, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(g.serve)}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return g
}

// run is one pass of p.
func (g *gate) run(p Pass, pl Plan, mem Memory) (Memory, error) {
	g.mu.Lock()
	g.mu.Unlock()
	mem, err := p.Run(context.Background(), pl, mem)
	g.mu.Lock()
	g.mu.Unlock()
	return mem, err
}

func (g *gate) args() string {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(g.ssh), "args"))
	return string(b)
}

func (g *gate) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	no := func(status int, text string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"error": text})
	}
	alias, isAccount := strings.CutPrefix(r.URL.Path, "/accounts/")
	body, _ := io.ReadAll(r.Body)
	strict := json.NewDecoder(strings.NewReader(string(body)))
	strict.DisallowUnknownFields()
	switch {
	case r.URL.Path == g.refuse:
		no(400, "no\x1b[31m thanks\nreally")
		return
	case r.Method == "GET" && r.URL.Path == "/state":
	case r.Method == "PUT" && r.URL.Path == "/rules":
		var rules Rules
		if err := strict.Decode(&rules); err != nil || rules.Revision <= g.rules.Revision {
			no(409, "an older revision")
			return
		}
		g.rules = rules
		g.log = append(g.log, "rules")
	case r.Method == "PUT" && isAccount:
		var tok Token
		if err := strict.Decode(&tok); err != nil || tok.Token == "" || tok.Kind != "login" {
			no(400, "bad account")
			return
		}
		if old, ok := g.accounts[alias]; ok && (old.UserID != tok.UserID || old.Expires > tok.Expires) {
			no(409, "another login")
			return
		}
		g.accounts[alias] = tok
		g.log = append(g.log, "put "+alias)
	case r.Method == "DELETE" && isAccount:
		delete(g.accounts, alias)
		g.log = append(g.log, "delete "+alias)
	default:
		no(404, "nothing here")
		return
	}
	st := map[string]any{"now": 1, "revision": g.rules.Revision, "paused": g.rules.Paused, "programs": []any{}}
	accounts := []any{map[string]any{"name": "Not A Name", "expires": 1}}
	for a, tok := range g.accounts {
		accounts = append(accounts, map[string]any{"name": a, "expires": tok.Expires, "trouble": g.trouble})
	}
	st["accounts"] = accounts
	st["refused"] = []any{map[string]any{"program": "Not A Name", "what": "x"}, map[string]any{"program": "bot", "what": "strict: unknown\x1b tool \"x\"", "times": 2, "last": 1}}
	json.NewEncoder(w).Encode(st)
}

func (g *gate) took(want ...string) {
	g.t.Helper()
	if !slices.Equal(g.log, want) {
		g.t.Errorf("the gate got %q, want %q", g.log, want)
	}
	g.log = nil
}

func jwt(claims map[string]any) string {
	b, _ := json.Marshal(claims)
	return "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig"
}

// login writes user's login as alias, renewed at.
func login(t *testing.T, home, alias, user string, at time.Time) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{
		"tokens": map[string]any{
			"id_token": jwt(map[string]any{"email": user + "@example.invalid", "https://api.openai.com/auth": map[string]any{
				"chatgpt_account_id": "acct", "chatgpt_user_id": "user-" + user, "chatgpt_plan_type": "plus"}}),
			"access_token":  jwt(map[string]any{"exp": at.Add(240 * time.Hour).Unix(), "who": user}),
			"refresh_token": "refresh-" + user, "account_id": "acct",
		},
		"last_refresh": at.Format(time.RFC3339Nano),
	})
	if err := os.WriteFile(filepath.Join(home, "auth_"+alias+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func plan(t *testing.T, where, programs, kept string) Plan {
	t.Helper()
	set, err := reserve.Parse(kept)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan(where, programs, set)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeApps stands in for ChatGPT's list of apps: who holds the users with
// Gmail connected; broken makes it fail.
type fakeApps struct {
	who    map[string]bool
	broken bool
	asked  int
}

func (f *fakeApps) serve(t *testing.T) Apps {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Method string
			Params struct{ Cursor string }
		}
		json.NewDecoder(r.Body).Decode(&q)
		if f.broken || r.Header.Get("ChatGPT-Account-ID") != "acct" {
			w.WriteHeader(500)
			return
		}
		tool := func(app, link string) map[string]any {
			return map[string]any{"name": strings.ToLower(app) + ".do", "_meta": map[string]string{"connector_name": app, "link_id": link}}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		result := map[string]any{}
		switch {
		case q.Method == "initialize":
			w.Header().Set("Mcp-Session-Id", "s1")
			f.asked++
		case r.Header.Get("Mcp-Session-Id") != "s1":
			t.Error("the session was not kept")
		case q.Params.Cursor == "":
			result = map[string]any{"tools": []any{tool("Pets", "implicit_link::pets")}, "nextCursor": "2"}
		default:
			raw, _ := base64.RawURLEncoding.DecodeString(strings.Split(r.Header.Get("Authorization"), ".")[1])
			var c struct{ Who string }
			json.Unmarshal(raw, &c)
			tools := []any{tool("Sites", "implicit_link::sites")}
			if f.who[c.Who] {
				tools = append(tools, tool("Gmail", "link_1"), tool("Gmail", "link_1"))
			}
			result = map[string]any{"tools": tools}
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
		fmt.Fprintf(w, "event: message\ndata: %s\n\n", b)
	}))
	t.Cleanup(srv.Close)
	return Apps{URL: srv.URL}
}

func TestPassKeepsTheGateInStep(t *testing.T) {
	home, g := t.TempDir(), newGate(t)
	login(t, home, "plus", "ann", t0)
	login(t, home, "cis", "bob", t0)
	login(t, home, "own", "eve", t0) // named by no program
	now := t0.Add(time.Hour)
	p := Pass{Client: Client{Host: "vps", SSH: g.ssh}, Home: home, Now: func() time.Time { return now }, Apps: (&fakeApps{}).serve(t)}
	run := func(pl Plan, mem Memory) Memory {
		t.Helper()
		mem, err := g.run(p, pl, mem)
		if err != nil {
			t.Fatal(err)
		}
		return mem
	}

	pl := plan(t, "vps", "mac: plus; bot: cis plus", "codex:plus=35")
	mem := run(pl, Memory{})
	g.took("rules", "put cis", "put plus")
	if g.rules.Revision != 1 || g.rules.Programs["mac"].Accounts[0].Weekly != 65 {
		t.Errorf("rules: %+v", g.rules)
	}
	if tok := g.accounts["plus"]; tok.AccountID != "acct" || tok.UserID != "user-ann" || tok.Label != "plus" ||
		tok.Expires != t0.Add(240*time.Hour).Unix() || tok.Plan != "plus" {
		t.Errorf("account: %+v", tok)
	}
	if len(mem.State.Accounts) != 2 {
		t.Errorf("the state kept a bad name: %+v", mem.State.Accounts)
	}
	if r := mem.State.Refused; len(r) != 1 || r[0].What != `strict: unknown tool "x"` || r[0].Times != 2 {
		t.Errorf("refused: %+v", r)
	}

	// Nothing secret or personal is in the arguments or the memory.
	kept, _ := json.Marshal(mem)
	for _, s := range []string{g.accounts["plus"].Token, "refresh-", "example.invalid"} {
		if strings.Contains(g.args(), s) || strings.Contains(string(kept), s) {
			t.Errorf("%q shows", s)
		}
	}
	if !strings.HasPrefix(g.args(), "-a -x -T ") {
		t.Errorf("ssh was called with %s", g.args())
	}

	// In step: nothing is sent, also after the memory went through a file.
	var again Memory
	if err := json.Unmarshal(kept, &again); err != nil {
		t.Fatal(err)
	}
	mem = run(pl, again)
	g.took()

	// The gate lost everything.
	g.accounts, g.rules = map[string]Token{}, Rules{}
	mem = run(pl, mem)
	g.took("rules", "put cis", "put plus")
	if g.rules.Revision != 2 {
		t.Errorf("revision %d", g.rules.Revision)
	}

	// An account no program names any more goes, after the rules changed. One
	// this machine did not send stays.
	g.accounts["other"] = Token{Expires: 1}
	pl = plan(t, "vps", "mac: plus", "codex:plus=35")
	mem = run(pl, mem)
	g.took("rules", "delete cis")

	// The name now stands for another person's login.
	login(t, home, "plus", "bob", t0.Add(time.Minute))
	mem = run(pl, mem)
	g.took("delete plus", "put plus")
	if g.accounts["plus"].UserID != "user-bob" {
		t.Errorf("account: %+v", g.accounts["plus"])
	}

	// Paused: the rules say so.
	run(plan(t, "vps paused", "mac: plus", "codex:plus=35"), mem)
	g.took("rules")
	if !g.rules.Paused {
		t.Error("not paused")
	}
}

func TestPassSaysWhatIsWrong(t *testing.T) {
	home, g := t.TempDir(), newGate(t)
	login(t, home, "plus", "ann", t0)
	login(t, home, "old", "bob", t0.Add(-300*time.Hour))
	now := t0.Add(time.Hour)
	p := Pass{Client: Client{Host: "vps", SSH: g.ssh}, Home: home, Now: func() time.Time { return now }, Apps: (&fakeApps{}).serve(t),
		Renewer: codexacct.Renewer{URL: "http://127.0.0.1:1"}}

	// Refused rules: no account the gate does not have yet is sent.
	g.refuse = "/rules"
	pl := plan(t, "vps", "mac: plus old gone", "")
	mem, err := g.run(p, pl, Memory{})
	if err == nil || mem.Error != "the gate answered: no[31m thanks really" {
		t.Errorf("error %q", mem.Error)
	}
	g.took()

	g.refuse = ""
	if mem, err = g.run(p, pl, mem); err != nil {
		t.Fatal(err)
	}
	g.took("rules", "put plus")
	if !strings.Contains(mem.Problems["gone"], "no Codex account") || !strings.Contains(mem.Problems["old"], "could not be reached") {
		t.Errorf("problems: %+v", mem.Problems)
	}

	// No gate there, and no machine.
	p.Client.SSH = "/usr/bin/false"
	if mem, err = g.run(p, pl, mem); err == nil || !strings.Contains(mem.Error, "does not answer") || mem.State == nil {
		t.Errorf("error %q", mem.Error)
	}
	p.Client.SSH = "/nonexistent"
	if mem, _ = g.run(p, pl, mem); mem.Error != "vps could not be reached" {
		t.Errorf("error %q", mem.Error)
	}
}

func TestPassRenewsInTime(t *testing.T) {
	home, g := t.TempDir(), newGate(t)
	login(t, home, "plus", "ann", t0)
	now := t0.Add(time.Hour)
	calls, answer := 0, ""
	openai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if answer != "" {
			w.WriteHeader(401)
			fmt.Fprint(w, answer)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"refresh_token": "refresh-new",
			"access_token": jwt(map[string]any{"exp": now.Add(240 * time.Hour).Unix()})})
	}))
	defer openai.Close()
	clock := func() time.Time { return now }
	p := Pass{Client: Client{Host: "vps", SSH: g.ssh}, Home: home, Now: clock, Apps: (&fakeApps{}).serve(t), Renewer: codexacct.Renewer{URL: openai.URL, Now: clock}}
	pl := plan(t, "vps", "mac: plus", "")
	var mem Memory
	run := func(wantCalls int, want ...string) {
		t.Helper()
		var err error
		if mem, err = g.run(p, pl, mem); err != nil {
			t.Fatal(err)
		}
		g.took(want...)
		if calls != wantCalls {
			t.Errorf("%d renewals, want %d", calls, wantCalls)
		}
	}
	run(0, "rules", "put plus")
	now = t0.Add(codexacct.RenewEvery)
	run(1, "put plus")
	run(1)

	// A login that is over is not tried again, and its token is used up.
	now = now.Add(codexacct.RenewEvery)
	answer = `{"error":{"code":"refresh_token_invalidated"}}`
	run(2)
	now = now.Add(time.Hour)
	run(2)
	if !strings.Contains(mem.Problems["plus"], "revoked") {
		t.Errorf("problems: %+v", mem.Problems)
	}
	// Signing in again clears it.
	login(t, home, "plus", "ann", now)
	run(2, "put plus")
	if len(mem.Problems)+len(mem.Renewals) != 0 {
		t.Errorf("left over: %+v", mem)
	}
}

// An account with a connected app never goes to the gate, and leaves it when
// it gets one.
func TestPassKeepsConnectedAppsAway(t *testing.T) {
	home, g := t.TempDir(), newGate(t)
	login(t, home, "cis", "ann", t0)
	login(t, home, "fm", "bob", t0)
	now, apps := t0.Add(time.Hour), &fakeApps{who: map[string]bool{"bob": true}}
	p := Pass{Client: Client{Host: "vps", SSH: g.ssh}, Home: home, Now: func() time.Time { return now }, Apps: apps.serve(t)}
	pl := plan(t, "vps", "mac: cis fm", "")
	var mem Memory
	run := func(want ...string) {
		t.Helper()
		var err error
		if mem, err = g.run(p, pl, mem); err != nil {
			t.Fatal(err)
		}
		g.took(want...)
	}
	run("rules", "put cis")
	if mem.Problems["fm"] != "kept off the gate: a login there could open Gmail" || mem.Problems["cis"] != "" {
		t.Errorf("problems: %+v", mem.Problems)
	}
	asked := apps.asked
	now = now.Add(5 * time.Minute)
	run()
	if apps.asked != asked {
		t.Error("asked again too soon")
	}
	now, apps.who["ann"] = now.Add(appsEvery), true
	run("delete cis")
	now, apps.who = now.Add(appsEvery), nil
	run("put cis", "put fm")
	// Also when what was sent is forgotten here (the memory's file is gone).
	apps.who, mem = map[string]bool{"ann": true}, Memory{}
	run("rules", "delete cis", "put fm")
	now, apps.who = now.Add(appsEvery), nil
	run("put cis")

	// While the apps are unknown, nothing new is sent and nothing is taken away.
	apps.broken = true
	now = now.Add(codexacct.RenewEvery - 3*time.Hour)
	login(t, home, "cis", "ann", now)
	run()
	if !strings.Contains(mem.Problems["cis"], "unknown") {
		t.Errorf("problems: %+v", mem.Problems)
	}
	apps.broken = false
	run("put cis")
}
