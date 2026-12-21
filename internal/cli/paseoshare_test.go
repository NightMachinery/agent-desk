package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NightMachinery/agent-desk/internal/ident"
)

// A peer copies the hub's shared Paseo settings: it sets the ones that
// differ (a string literally, others as JSON), unsets those the hub leaves
// unset, never touches the rest of its config, and waits before retrying
// values that failed.
func TestFollowPaseo(t *testing.T) {
	home := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(home, ".paseo"), 0o755))
	conf := `{"daemon":{"listen":"127.0.0.1:6767","mcp":{"injectIntoAgents":false},"usage":{"enabled":true}},
		"agents":{"resumeOnStartup":true,"providers":{"claude":{"label":"x"}}}}`
	must(t, os.WriteFile(filepath.Join(home, ".paseo", "config.json"), []byte(conf), 0o644))
	var calls []string
	fail := false
	a := &App{Env: ident.Env{Home: home, Getenv: func(string) string { return "" }},
		Exec: func(_ context.Context, _ []byte, name string, args ...string) (string, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if fail {
				return "Error: unknown path", io.ErrUnexpectedEOF
			}
			return `{"applied":true}`, nil
		}}
	have, err := a.paseoSharedValues()
	must(t, err)
	if len(have) != 3 || string(have["daemon.mcp.injectIntoAgents"]) != "false" || have["daemon.listen"] != nil {
		t.Fatalf("shared values: %v", have)
	}

	s := &server{a: a, logger: io.Discard}
	hub := paseoShare{Follow: true, Values: map[string]json.RawMessage{
		"agents.defaultSendBehavior":  json.RawMessage(`"steer"`),
		"agents.resumeOnStartup":      json.RawMessage(`true`),
		"daemon.mcp.injectIntoAgents": json.RawMessage(`true`),
	}}
	lists := []stoppedList{{Host: "hub", Paseo: &hub}}
	s.followPaseo(context.Background(), a, "hub", lists)
	want := []string{
		"paseo daemon config set agents.defaultSendBehavior steer --string",
		"paseo daemon config set daemon.mcp.injectIntoAgents true",
		"paseo daemon config unset daemon.usage.enabled",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	if p := s.paseoPass; p == nil || !p.InStep || len(p.Changed) != 3 {
		t.Fatalf("pass: %+v", s.paseoPass)
	}

	// Not following: nothing runs.
	calls = nil
	off := hub
	off.Follow = false
	s.followPaseo(context.Background(), a, "hub", []stoppedList{{Host: "hub", Paseo: &off}})
	if len(calls) != 0 {
		t.Fatalf("ran without follow: %v", calls)
	}

	// A failure is reported, and the same values wait before a retry.
	fail = true
	s.followPaseo(context.Background(), a, "hub", lists)
	if p := s.paseoPass; p == nil || p.InStep || !strings.Contains(p.Error, "unknown path") {
		t.Fatalf("failed pass: %+v", s.paseoPass)
	}
	calls = nil
	s.followPaseo(context.Background(), a, "hub", lists)
	if len(calls) != 0 {
		t.Fatalf("retried at once: %v", calls)
	}
}
