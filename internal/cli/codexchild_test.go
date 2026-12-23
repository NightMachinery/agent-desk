package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/ident"
)

const childParent = "66666666-0000-4000-8000-0000000000ff"

// childFixture is rotationFixture with the agent as another agent's child:
// its record has no user message, as Paseo leaves it when an agent prompts
// it, and agent-quotas does not list it, only answers for it by id.
func childFixture(t *testing.T) *rotationFixture {
	t.Helper()
	f := newRotationFixture(t)
	f.parent = childParent
	f.childRecord(f.h.now.Add(-time.Hour), f.h.now.Add(-2*time.Minute), "closed")
	f.write(map[string]any{"id": childParent, "title": "Coordinator", "provider": "claude", "lastStatus": "idle",
		"createdAt": f.h.now.Add(-72 * time.Hour).UTC().Format(time.RFC3339Nano)})
	socket := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		active, _ := codexacct.Active(f.home)
		switch r.URL.Path {
		case "/v1/refresh":
			w.Write([]byte(`{}`))
		case "/v1/accounts":
			fmt.Fprintf(w, `{"accounts":[%s,%s]}`, f.quota["a"], f.quota["b"])
		case "/v1/agents":
			w.Write([]byte(`{"keeper_enabled":true,"agents":[]}`))
		case "/v1/agents/" + f.agent:
			fmt.Fprintf(w, `{"agent":{"id":%q,"seat":{"account":"codex:%s","verdict":"blocked"},"auto_continue":{"enabled":false}}}`, f.agent, active)
		default:
			http.NotFound(w, r)
		}
	})
	writeConfig(t, f.h, fmt.Sprintf("[keeper]\nsocket = %q\n[quota]\nstopped_command = 'printf STOPPED'\nauto_continue_command = 'printf AUTO'\n", socket))
	f.h.respond = func(name string, args []string) (string, error) {
		if name == "sh" && args[1] == "printf STOPPED" {
			return f.agent + "\n", nil
		}
		if name == "sh" {
			return "", nil // nothing registered for auto-continue
		}
		return "{}", nil
	}
	return f
}

func (f *rotationFixture) write(rec map[string]any) {
	f.h.t.Helper()
	b, _ := json.Marshal(rec)
	dir := filepath.Join(f.h.paseo, "agents", "Users-example-code")
	must(f.h.t, os.MkdirAll(dir, 0o755))
	must(f.h.t, os.WriteFile(filepath.Join(dir, rec["id"].(string)+".json"), b, 0o644))
}

func (f *rotationFixture) childRecord(created, failed time.Time, status string) {
	at := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	f.write(map[string]any{"id": f.agent, "title": "Worker", "provider": "codex", "lastStatus": status,
		"labels": map[string]string{"paseo.parent-agent-id": childParent}, "createdAt": at(created),
		"attentionReason": "error", "attentionTimestamp": at(failed), "lastActivityAt": at(failed)})
}

// A child agent-quotas does not list is restarted and resumed all the same,
// without being sent back to its parent, which is told once.
func TestCodexRotateUnlistedChild(t *testing.T) {
	f := childFixture(t)
	out := f.h.ok(nil, "", "codex", "rotate")
	if !strings.Contains(out, "Switched to b.") || !strings.Contains(out, "Restarted 1 agents, resumed 1.") {
		t.Fatalf("rotate: %s", out)
	}
	if f.calls("paseo agent reload "+f.agent) != 1 || f.calls("json "+f.agent+" Continue:") != 1 || f.calls("your parent agent") != 0 {
		t.Fatalf("calls: %v", *f.h.calls)
	}
	if f.calls("json "+childParent+" [agent-desk] Your Codex child \"Worker\" ("+f.agent+")") != 1 || f.calls("told it to carry on. You need do nothing") != 1 {
		t.Fatalf("the parent was not told: %v", *f.h.calls)
	}
	f.h.ok(nil, "", "codex", "rotate")
	if n := f.calls("[agent-desk]"); n != 1 || f.calls("paseo agent reload") != 1 {
		t.Fatalf("told %d times: %v", n, *f.h.calls)
	}
}

// With every account out the parent hears so once, and when until; the
// restart that follows is told too.
func TestCodexRotateTellsParentNoQuota(t *testing.T) {
	f := childFixture(t)
	back := f.h.now.Add(20 * time.Minute)
	f.quota["b"] = fmt.Sprintf(`{"id":"codex:b","verdict":"blocked","blocked_until":%d,"fetched_at":4000000000}`, back.Unix())
	for range 3 {
		f.h.ok(nil, "", "codex", "rotate")
	}
	if f.calls("[agent-desk]") != 1 || f.calls("b is back first") != 1 || f.calls("archive the child first") != 1 {
		t.Fatalf("calls: %v", *f.h.calls)
	}
	f.quota["b"] = `{"id":"codex:b","verdict":"usable","fetched_at":4000000000}`
	f.h.now = back.Add(time.Minute)
	f.h.ok(nil, "", "codex", "rotate")
	// It stopped over 15 minutes ago, so it asks its parent itself.
	if f.calls("[agent-desk]") != 1 || f.calls("your parent agent, ") != 1 {
		t.Fatalf("calls: %v", *f.h.calls)
	}
}

// No message for a parent that is archived.
func TestCodexRotateArchivedParent(t *testing.T) {
	f := childFixture(t)
	f.write(map[string]any{"id": childParent, "provider": "claude", "archivedAt": f.h.now.UTC().Format(time.RFC3339Nano)})
	f.h.ok(nil, "", "codex", "rotate")
	if f.calls("[agent-desk]") != 0 {
		t.Fatalf("calls: %v", *f.h.calls)
	}
}

func TestCodexStatus(t *testing.T) {
	f := childFixture(t)
	h := f.h
	want := func(code int, state, text string) {
		t.Helper()
		out, errOut, got := h.run(nil, "", "codex", "status", f.agent[:36], "--format", "json")
		var s CodexStatus
		if got != code || json.Unmarshal([]byte(out), &s) != nil || s.State != state || !strings.Contains(s.Text, text) {
			t.Fatalf("exit %d, want %d (%s %q): %s%s", got, code, state, text, out, errOut)
		}
	}
	want(CodexUnhandled, "unhandled", "rotation is off")
	h.ok(nil, "", "pref", "set", "codex.rotation", "on")
	want(CodexUnhandled, "unhandled", "desk server is not running")
	server, _, _ := h.app(nil, "")
	release := server.claimDesk("")
	if release == nil {
		t.Fatal("the desk is taken")
	}
	defer release()
	want(CodexHandling, "handling", "within about a minute")
	if f.calls("paseo") != 0 {
		t.Fatalf("status changed something: %v", *h.calls)
	}
	was := f.quota["b"]
	f.quota["b"] = `{"id":"codex:b","verdict":"blocked","blocked_until":4102444800,"fetched_at":4000000000}`
	want(CodexNoQuota, "no-quota", "back first")
	f.quota["b"] = was
	h.ok(nil, "", "codex", "rotate")
	f.childRecord(h.now.Add(-time.Hour), h.now.Add(-2*time.Minute), "running")
	want(0, "running", "The desk restarted it at")
	f.write(map[string]any{"id": f.agent, "provider": "codex", "archivedAt": h.now.UTC().Format(time.RFC3339Nano)})
	want(CodexUnhandled, "unhandled", "archived")
	h.fails(nil, "", "no Paseo agent", "codex", "status", "ffff")
}

// The failure Paseo flags dates a stop when no user message does, or only an
// older one.
func TestStoppedTurn(t *testing.T) {
	const early, late = "2026-12-23T02:00:00Z", "2026-12-23T03:00:00Z"
	for _, c := range []struct {
		rec  ident.PaseoAgent
		want string
	}{
		{ident.PaseoAgent{LastUserMessageAt: late, LastActive: early}, late},
		{ident.PaseoAgent{LastUserMessageAt: early, AttentionReason: "error", AttentionAt: late}, late},
		{ident.PaseoAgent{LastUserMessageAt: early, AttentionReason: "finished", AttentionAt: late, LastActive: late}, early},
		{ident.PaseoAgent{LastActive: late}, late},
	} {
		if got := stoppedTurn(c.rec).Format(time.RFC3339); got != c.want {
			t.Errorf("%+v: %s", c.rec, got)
		}
	}
}
