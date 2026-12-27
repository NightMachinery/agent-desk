package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
)

const (
	pickOld    = "77777777-0000-4000-8000-000000000001"
	pickNew    = "77777777-0000-4000-8000-000000000002"
	pickWorker = "77777777-0000-4000-8000-000000000004"
	pickFar    = "77777777-0000-4000-8000-00000000000b"
)

// pickPaseo answers paseo ls and paseo workspace ls.
func pickPaseo(agents, spaces string) func(string, []string) (string, error) {
	return func(name string, args []string) (string, error) {
		switch strings.Join(append([]string{name}, args...), " ") {
		case "paseo ls -g --json":
			return agents, nil
		case "paseo workspace ls --json":
			if spaces == "" {
				return `{"error":{"message":"no"}}`, errors.New("exit 1")
			}
			return spaces, nil
		}
		return "{}", nil
	}
}

func getAgents(t *testing.T, hd http.Handler, wait string) agentsResponse {
	t.Helper()
	code, body, _ := do(t, hd, "GET", "/api/agents"+wait, "", nil)
	var v agentsResponse
	if code != 200 || json.Unmarshal([]byte(body), &v) != nil {
		t.Fatalf("GET agents: %d %s", code, body)
	}
	return v
}

// The agents nobody else started, the newest first, with the workspace and
// the unfinished nodes each holds; a worker only for a node it holds.
func TestAgentsToPick(t *testing.T) {
	h := newHarness(t)
	h.respond = pickPaseo(`[
		{"id":"`+pickOld+`","name":"Kettle","provider":"claude/opus","status":"idle","cwd":"~/code/kettle","updatedAt":"2026-03-04T06:00:00.000Z","workspaceId":"w1","labels":{}},
		{"id":"`+pickNew+`","name":"`+"```"+`","provider":"codex/gpt","status":"running","cwd":"`+h.home+`","updatedAt":"2026-03-04T08:00:00.000Z","workspaceId":"w9","labels":{}},
		{"id":"`+pickWorker+`","name":"Worker","provider":"codex/gpt","status":"idle","cwd":"~/x","updatedAt":"2026-03-04T08:30:00.000Z","labels":{"paseo.parent-agent-id":"`+pickOld+`"}},
		{"id":"77777777-0000-4000-8000-000000000008","name":"Background","status":"idle","background":true,"updatedAt":"2026-03-04T08:30:00.000Z"},
		{"id":"77777777-0000-4000-8000-000000000009","name":"Archived","status":"idle","archivedAt":"2026-03-04T08:30:00.000Z","updatedAt":"2026-03-04T08:30:00.000Z"}
	]`, `[{"workspaceId":"w1","name":"Boil water","project":"kitchen"}]`)
	writePaseoRecord(t, h.paseo, pickOld, sessA, "", "Kettle")
	join := func(sess, paseo, node string) {
		h.ok(map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sess, "PASEO_AGENT_ID": paseo}, "", "join", "--project", "kitchen", node)
	}
	join(sessA, pickOld, "tea/coord")
	h.now = h.now.Add(time.Minute)
	join(sessA, pickOld, "stew/coord")
	_, hd := testServer(t, h)

	v := getAgents(t, hd, "")
	if v.Host != "host-a" || len(v.Agents) != 2 || v.Agents[0].ID != pickNew || v.Agents[1].ID != pickOld || len(v.Errors) != 0 {
		t.Fatalf("agents: %+v", v)
	}
	if a := v.Agents[0]; a.Title != "" || a.Status != "running" || a.Folder != "" || a.Provider != "codex" || a.Model != "gpt" {
		t.Fatalf("an agent without a title, in the home directory: %+v", a)
	}
	a := v.Agents[1]
	if a.Title != "Kettle" || a.Workspace != "Boil water" || a.Project != "kitchen" || a.Folder != "code/kettle" ||
		strings.Join(a.Nodes, " ") != "kitchen/stew/coord kitchen/tea/coord" {
		t.Fatalf("the node holder: %+v", a)
	}
}

func TestAgentsWithoutPaseo(t *testing.T) {
	h := newHarness(t)
	h.respond = func(string, []string) (string, error) { return "daemon down", errors.New("exit 1") }
	writePaseoRecord(t, h.paseo, pickOld, sessA, "", "Kettle")
	h.ok(map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessA, "PASEO_AGENT_ID": pickOld}, "", "join", "--project", "kitchen", "tea/coord")
	_, hd := testServer(t, h)
	v := getAgents(t, hd, "?wait=1")
	if len(v.Agents) != 1 || v.Agents[0].ID != pickOld || v.Agents[0].Status != "" || len(v.Errors) != 1 || v.Errors[0].Host != "host-a" {
		t.Fatalf("with Paseo down the desk's nodes remain: %+v", v)
	}
}

func TestJoinAgents(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 3, 4, 10, m, 0, 0, time.UTC) }
	got := joinAgents([]AgentRow{
		{ID: "a", At: at(1)}, {ID: "b", At: at(2), Status: "running"}, {ID: "kid", At: at(3), Child: true}, {ID: "kid2", At: at(4), Child: true}, {ID: "a", At: at(9), Host: "copy"},
	}, []desk.HeldNode{
		{Path: "p/x", Paseo: "a", State: desk.Waiting}, {Path: "p/y", Paseo: "a", State: desk.Quiet},
		{Path: "p/k", Paseo: "kid", State: desk.Quiet}, {Path: "p/run", Paseo: "b", State: desk.Waiting},
		{Path: "p/gone", Paseo: "gone", State: desk.Quiet, Last: at(8)}, {Path: "p/far", Paseo: "far", Host: "h", State: desk.Active, Last: at(5)},
		{Path: "p/idle", Paseo: "idle", State: desk.Quiet, Last: at(6)},
	}, map[string]string{"idle": "closed"})
	var s []string
	for _, r := range got {
		s = append(s, r.ID+":"+r.Status+":"+strings.Join(r.Nodes, ","))
	}
	if want := "idle::p/idle|far:active:p/far|kid::p/k|b:running:p/run|a:waiting on you:p/x,p/y"; strings.Join(s, "|") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(s, "|"), want)
	}
}

func TestBelowHome(t *testing.T) {
	for in, want := range map[string]string{"~": "", "~/a/b": "a/b", "/h/me": "", "/h/me/a": "a", "/h/mean": "/h/mean", "/opt/x": "/opt/x", "": ""} {
		if got := belowHome(in, "/h/me"); got != want {
			t.Errorf("belowHome(%q) = %q, want %q", in, got, want)
		}
	}
}

// Both desks list both machines' agents: the hub asks host-b through the
// request it holds open, host-b asks the hub directly.
func TestAgentsAcrossMachines(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host, hb.home = filepath.Join(t.TempDir(), "desk-b"), "host-b", filepath.Join(t.TempDir(), "home-b")
	hb.paseo = filepath.Join(hb.home, ".paseo")
	one := func(id, title string) string {
		return `[{"id":"` + id + `","name":"` + title + `","status":"idle","cwd":"~","updatedAt":"2026-03-04T08:00:00.000Z"}]`
	}
	h.respond, hb.respond = pickPaseo(one(pickOld, "Hub agent"), ""), pickPaseo(one(pickFar, "Far agent"), "")
	var hdA http.Handler
	tsA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdA.ServeHTTP(w, r) }))
	defer tsA.Close()
	cfg := "[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\nhost-a = \"" + tsA.URL + "/\"\nhost-b = \"http://127.0.0.1:9/\"\n"
	writeSyncConfig(t, h, cfg)
	writeSyncConfig(t, &hb, cfg)
	_, hdA = testServer(t, h)
	sb, hdB := testServer(t, &hb)
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sb.syncLoop(ctx)
	for name, hd := range map[string]http.Handler{"the hub": hdA, "host-b": hdB} {
		var v agentsResponse
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if v = getAgents(t, hd, "?wait=1"); len(v.Agents) == 2 {
				break
			}
		}
		hosts := map[string]string{}
		for _, a := range v.Agents {
			hosts[a.ID] = a.Host
		}
		if hosts[pickOld] != "host-a" || hosts[pickFar] != "host-b" || v.Loading || len(v.Errors) != 0 {
			t.Fatalf("on %s: %+v", name, v)
		}
	}
}
