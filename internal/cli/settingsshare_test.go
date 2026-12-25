package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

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
			fakePaseoConfig(t, filepath.Join(home, ".paseo", "config.json"), args)
			return `{"applied":true}`, nil
		}}
	have, err := a.sharedValues(shareKindOf("paseo"))
	must(t, err)
	if len(have) != 3 || string(have["daemon.mcp.injectIntoAgents"]) != "false" || have["daemon.listen"] != nil {
		t.Fatalf("shared values: %v", have)
	}

	s := &server{a: a, logger: io.Discard}
	hub := confShare{Follow: true, Values: map[string]json.RawMessage{
		"agents.defaultSendBehavior":  json.RawMessage(`"steer"`),
		"agents.resumeOnStartup":      json.RawMessage(`true`),
		"daemon.mcp.injectIntoAgents": json.RawMessage(`true`),
	}}
	lists := []stoppedList{{Host: "hub", Settings: map[string]*confShare{"paseo": &hub}}}
	s.followShares(context.Background(), a, "hub", lists)
	want := []string{
		"paseo daemon config set agents.defaultSendBehavior steer --string",
		"paseo daemon config set daemon.mcp.injectIntoAgents true",
		"paseo daemon config unset daemon.usage.enabled",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	if p := s.sharePass["paseo"]; p == nil || !p.InStep || len(p.Changed) != 3 {
		t.Fatalf("pass: %+v", s.sharePass["paseo"])
	}

	// Not following: nothing runs.
	calls = nil
	off := hub
	off.Follow = false
	s.followShares(context.Background(), a, "hub", []stoppedList{{Host: "hub", Settings: map[string]*confShare{"paseo": &off}}})
	if len(calls) != 0 {
		t.Fatalf("ran without follow: %v", calls)
	}

	// A failure is reported, and the same values wait before a retry.
	fail = true
	hub.Values["agents.defaultSendBehavior"] = json.RawMessage(`"queue"`)
	s.followShares(context.Background(), a, "hub", lists)
	if p := s.sharePass["paseo"]; p == nil || p.InStep || !strings.Contains(p.Error, "unknown path") {
		t.Fatalf("failed pass: %+v", s.sharePass["paseo"])
	}
	calls = nil
	s.followShares(context.Background(), a, "hub", lists)
	if len(calls) != 0 {
		t.Fatalf("retried at once: %v", calls)
	}
}

// fakePaseoConfig does what `paseo daemon config set|unset` does to file.
func fakePaseoConfig(t *testing.T, file string, args []string) {
	t.Helper()
	b, err := os.ReadFile(file)
	must(t, err)
	var conf map[string]any
	must(t, json.Unmarshal(b, &conf))
	segs := strings.Split(args[3], ".")
	m := conf
	for _, seg := range segs[:len(segs)-1] {
		next, ok := m[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[seg] = next
		}
		m = next
	}
	leaf := segs[len(segs)-1]
	if args[2] == "unset" {
		delete(m, leaf)
	} else if len(args) == 6 { // --string
		m[leaf] = args[4]
	} else {
		var v any
		must(t, json.Unmarshal([]byte(args[4]), &v))
		m[leaf] = v
	}
	b, err = json.Marshal(conf)
	must(t, err)
	must(t, os.WriteFile(file, b, 0o644))
}

func shareFixture(t *testing.T) (string, *App, *server) {
	t.Helper()
	home := t.TempDir()
	a := &App{Env: ident.Env{Home: home, Getenv: func(string) string { return "" }}}
	return home, a, &server{a: a, logger: io.Discard}
}

func followOne(s *server, a *App, kind string, vals map[string]json.RawMessage) *sharePass {
	s.followShares(context.Background(), a, "hub", []stoppedList{{Host: "hub",
		Settings: map[string]*confShare{kind: {Follow: true, Values: vals}}}})
	return s.sharePass[kind]
}

// Nothing listed may loosen what agents may do, run a program or hold a
// secret, on any machine that copies.
func TestSharedSettingsLeaveSafetyAlone(t *testing.T) {
	for _, k := range shareKinds {
		if k.name == "paseo" {
			continue
		}
		for _, p := range k.paths {
			for _, bad := range []string{"approv", "sandbox", "permission", "automode", "danger", "trust", "hook", "mcp", "env",
				"plugin", "marketplace", "notify", "command", "provider", "helper", "api", "key", "remote", "web_search"} {
				if strings.Contains(strings.ToLower(p), bad) {
					t.Errorf("%s shares %s (%s)", k.name, p, bad)
				}
			}
		}
	}
}

// A peer edits only the listed keys of Claude Code's settings, in place, and
// ignores anything else the hub sends.
func TestFollowClaude(t *testing.T) {
	home, a, s := shareFixture(t)
	file := filepath.Join(home, ".claude", "settings.json")
	must(t, os.MkdirAll(filepath.Dir(file), 0o755))
	must(t, os.WriteFile(file, []byte(`{
  "permissions": {"allow": ["Bash(ls <x> & y)"]},
  "model": "sonnet",
  "language": "de",
  "hooks": {}
}
`), 0o640))
	p := followOne(s, a, "claude", map[string]json.RawMessage{
		"model":                             json.RawMessage(`"opus[1m]"`),
		"autoCompactWindow":                 json.RawMessage(`400000`),
		"skipDangerousModePermissionPrompt": json.RawMessage(`true`),
	})
	if p == nil || !p.InStep || strings.Join(p.Changed, " ") != "autoCompactWindow language model" {
		t.Fatalf("pass: %+v", p)
	}
	want := `{
  "permissions": {
    "allow": [
      "Bash(ls <x> & y)"
    ]
  },
  "model": "opus[1m]",
  "hooks": {},
  "autoCompactWindow": 400000
}
`
	if got := readT(t, file); got != want {
		t.Fatalf("settings.json:\n%s", got)
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".claude", ".settings*")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}

	// A hub with none of them set, as when it has no settings file, asks for
	// nothing; so does one whose file could not be read.
	if followOne(s, a, "claude", nil); readT(t, file) != want {
		t.Fatal("an empty hub cleared the settings")
	}

	// A file that does not parse is reported and left as it is.
	must(t, os.WriteFile(file, []byte(`{"model": `), 0o640))
	if p := followOne(s, a, "claude", map[string]json.RawMessage{"model": json.RawMessage(`"x"`)}); p.Error == "" || readT(t, file) != `{"model": ` {
		t.Fatalf("broken file: %+v", p)
	}
}

// A settings file that is a link belongs to what it links to: it is
// compared, never written.
func TestFollowLeavesLinkedFile(t *testing.T) {
	home, a, s := shareFixture(t)
	src := filepath.Join(home, "dotfiles", "settings.json")
	writeT(t, src, `{"model":"sonnet"}`)
	must(t, os.MkdirAll(filepath.Join(home, ".claude"), 0o755))
	must(t, os.Symlink(src, filepath.Join(home, ".claude", "settings.json")))
	if p := followOne(s, a, "claude", map[string]json.RawMessage{"model": json.RawMessage(`"opus"`)}); p != nil {
		t.Fatalf("pass: %+v", p)
	}
	if got := readT(t, src); got != `{"model":"sonnet"}` {
		t.Fatalf("written through the link: %s", got)
	}
	sh := s.ownShare(a, nil, shareKindOf("claude"))
	if sh.Link != "~/dotfiles/settings.json" || string(sh.Values["model"]) != `"sonnet"` {
		t.Fatalf("share: %+v", sh)
	}
}

// fakeCodex stands in for `codex app-server`: it logs its CODEX_HOME and
// what it is asked, refuses model_verbosity, and for model edits the
// config.toml of its home.
const fakeCodex = `#!/bin/sh
echo "home $CODEX_HOME args $*" >> "$FAKE_LOG"
ls -A "$CODEX_HOME" >> "$FAKE_LOG"
while IFS= read -r line; do
  echo "$line" >> "$FAKE_LOG"
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  [ -n "$id" ] || continue
  echo '{"method":"some/notification","params":{}}'
  case "$line" in
    *'"model_verbosity"'*) printf '%s\n' "{\"id\":$id,\"error\":{\"code\":-32600,\"message\":\"Invalid configuration:\\nunknown variant\"}}" ;;
    *'"keyPath":"model"'*) printf 'model = "gpt-new"\n[hooks]\n' > "$CODEX_HOME/config.toml"; echo "{\"id\":$id,\"result\":{}}" ;;
    *) echo "{\"id\":$id,\"result\":{}}" ;;
  esac
done
`

// Codex edits its own config.toml, from a home that holds nothing else; what
// it refuses, or says it set and did not, is reported.
func TestFollowCodex(t *testing.T) {
	home, a, s := shareFixture(t)
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	must(t, os.WriteFile(filepath.Join(bin, "codex"), []byte(fakeCodex), 0o755))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("FAKE_LOG", log)
	file := filepath.Join(home, ".codex", "config.toml")
	writeT(t, file, "model = \"gpt-old\"\n[hooks]\n")
	writeT(t, filepath.Join(home, ".codex", "auth.json"), "{}")
	p := followOne(s, a, "codex", map[string]json.RawMessage{
		"model":                json.RawMessage(`"gpt-new"`),
		"model_context_window": json.RawMessage(`872000`),
		"model_verbosity":      json.RawMessage(`"loud"`),
		"sandbox_mode":         json.RawMessage(`"danger-full-access"`),
	})
	if p == nil || p.InStep || strings.Join(p.Changed, " ") != "model" ||
		p.Error != "model_context_window: it did not take; model_verbosity: Invalid configuration: unknown variant" {
		t.Fatalf("pass: %+v", p)
	}
	got := readT(t, log)
	if strings.Contains(got, "auth.json") || strings.Contains(got, "sandbox_mode") || strings.Contains(got, "home "+filepath.Join(home, ".codex")) {
		t.Fatalf("codex saw too much:\n%s", got)
	}
	if !strings.Contains(got, `"value":872000`) || !strings.Contains(got, "args app-server") {
		t.Fatalf("calls:\n%s", got)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "agent-desk-codex-*")); len(left) != 0 {
		t.Logf("other temporary homes: %v", left)
	}

	// The same values wait before a retry.
	must(t, os.Remove(log))
	if followOne(s, a, "codex", map[string]json.RawMessage{
		"model":                json.RawMessage(`"gpt-new"`),
		"model_context_window": json.RawMessage(`872000`),
		"model_verbosity":      json.RawMessage(`"loud"`),
		"sandbox_mode":         json.RawMessage(`"danger-full-access"`),
	}); exists(log) {
		t.Fatal("retried at once")
	}
}

// The installed Codex really takes these settings (skipped without it).
func TestFollowCodexReal(t *testing.T) {
	if _, err := exec.LookPath("codex"); err != nil || testing.Short() {
		t.Skip("no codex")
	}
	home, a, s := shareFixture(t)
	file := filepath.Join(home, ".codex", "config.toml")
	writeT(t, file, "# mine\nmodel = \"gpt-6.1-sol\" # old\nmodel_verbosity = \"low\"\n\n[features]\nmulti_agent = true\n\n[projects.\"/x\"]\ntrust_level = \"trusted\"\n")
	vals := map[string]json.RawMessage{
		"model":                             json.RawMessage(`"gpt-6.2-sol"`),
		"model_context_window":              json.RawMessage(`872000`),
		"features.instant_interrupt":        json.RawMessage(`false`),
		"tui.status_line":                   json.RawMessage(`["model-with-reasoning","context-remaining"]`),
		"desktop.show-context-window-usage": json.RawMessage(`true`),
	}
	if p := followOne(s, a, "codex", vals); p == nil || !p.InStep || len(p.Changed) != 6 {
		t.Fatalf("pass: %+v", p)
	}
	got := readT(t, file)
	var conf map[string]any
	if err := toml.Unmarshal([]byte(got), &conf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# mine", "# old", "multi_agent = true", `trust_level = "trusted"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("lost %q:\n%s", want, got)
		}
	}
	if conf["model_verbosity"] != nil {
		t.Fatalf("still set:\n%s", got)
	}
	if e, _ := os.ReadDir(filepath.Dir(file)); len(e) != 1 {
		t.Fatalf("codex left files in the real home: %v", e)
	}
}

// The hub's profiles join a peer's own: added or replaced by id, none taken
// away, and one whose provider the peer lacks is left out and named.
func TestFollowPaseoProfiles(t *testing.T) {
	home, a, s := shareFixture(t)
	file := filepath.Join(home, ".paseo", "config.json")
	writeT(t, file, `{"daemon":{"agentProfiles":[{"id":"own","name":"Own","provider":"opencode"},{"id":"sol","name":"Sol","provider":"codex","model":"old"}]}}`)
	asked := 0
	a.Exec = func(_ context.Context, _ []byte, name string, args ...string) (string, error) {
		if args[0] == "provider" {
			asked++
			return `[{"provider":"codex","status":"available","enabled":"Enabled"},{"provider":"claude","status":"available","enabled":"Enabled"},{"provider":"pi","status":"unavailable","enabled":"Enabled"}]`, nil
		}
		fakePaseoConfig(t, file, args)
		return "{}", nil
	}
	hub := map[string]json.RawMessage{paseoProfiles: json.RawMessage(
		`[{"id":"astra","name":"Astra","provider":"codex"},{"id":"sol","name":"Sol","provider":"codex","model":"new"},{"id":"box","name":"Box","provider":"merge-box"},{"id":"p","name":"P","provider":"pi"}]`)}
	p := followOne(s, a, "paseo", hub)
	if p == nil || !p.InStep || strings.Join(p.Skipped, " ") != "Box P" {
		t.Fatalf("pass: %+v", p)
	}
	want := `[{"id":"own","name":"Own","provider":"opencode"},{"id":"sol","model":"new","name":"Sol","provider":"codex"},{"id":"astra","name":"Astra","provider":"codex"}]`
	have, err := a.sharedValues(shareKindOf("paseo"))
	must(t, err)
	if string(have[paseoProfiles]) != want {
		t.Fatalf("profiles: %s", have[paseoProfiles])
	}
	if followOne(s, a, "paseo", hub); asked != 1 {
		t.Fatalf("asked Paseo for its providers %d times", asked)
	}

	// A hub without profiles takes none away.
	hub = map[string]json.RawMessage{"agents.resumeOnStartup": json.RawMessage(`true`)}
	followOne(s, a, "paseo", hub)
	have, _ = a.sharedValues(shareKindOf("paseo"))
	if string(have[paseoProfiles]) != want || string(have["agents.resumeOnStartup"]) != "true" {
		t.Fatalf("after a hub without profiles: %v", have)
	}
}
