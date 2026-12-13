package cli

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The desk writes one function per account; loading the file prints
// nothing, and leaves a name another command has to it.
func TestCodexShell(t *testing.T) {
	h := newHarness(t)
	home := filepath.Join(h.home, ".codex")
	must(t, os.MkdirAll(home, 0o700))
	a, _, _ := h.app(nil, "")
	must(t, a.writeCodexShell())
	if _, err := os.Stat(a.codexShellPath()); err == nil {
		t.Fatal("a machine with no account got the file")
	}
	storeCodexAccount(t, home, "a", "ann")
	storeCodexAccount(t, home, "b", "bob")
	must(t, a.writeCodexShell())
	text, err := os.ReadFile(a.codexShellPath())
	must(t, err)
	if !strings.Contains(string(text), "agent_desk_codex_accounts=(a b)") {
		t.Fatalf("file:\n%s", text)
	}
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("no zsh")
	}
	script := `function codex-b { : mine }
source "$1"
whence -w codex-a codex-b codex-auto agent-desk-codex-run
print -r -- "skipped: ${agent_desk_codex_skipped[*]}"
print -r -- "${functions[codex-a]}"`
	out, err := exec.Command(zsh, "-f", "-c", script, "zsh", a.codexShellPath()).CombinedOutput()
	if err != nil {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	for _, want := range []string{"codex-a: function", "codex-b: function", "codex-auto: function", "skipped: codex-b", "agent-desk-codex-run a"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("zsh lacks %q:\n%s", want, out)
		}
	}
	if quiet, _ := exec.Command(zsh, "-f", "-c", `source "$1"`, "zsh", a.codexShellPath()).CombinedOutput(); len(quiet) != 0 {
		t.Fatalf("loading printed: %s", quiet)
	}
}

// codex home prints the account and its home; auto picks the account whose
// fullest window has the most room.
func TestCodexHomeAuto(t *testing.T) {
	h := newHarness(t)
	home := filepath.Join(h.home, ".codex")
	must(t, os.MkdirAll(home, 0o700))
	storeCodexAccount(t, home, "a", "ann") // active
	storeCodexAccount(t, home, "b", "bob")
	storeCodexAccount(t, home, "c", "cat")
	socket := fakeKeeperSocket(t, func(w http.ResponseWriter, r *http.Request) {
		win := func(five, week int) string {
			return fmt.Sprintf(`[{"window":"5h","scope":"account","used_percent":%d},{"window":"weekly","scope":"account","used_percent":%d}]`, five, week)
		}
		fmt.Fprintf(w, `{"accounts":[{"id":"codex:a","verdict":"usable","windows":%s},{"id":"codex:b","verdict":"usable","windows":%s},{"id":"codex:c","verdict":"blocked","windows":%s}]}`,
			win(70, 20), win(10, 40), win(0, 0))
	})
	writeConfig(t, h, fmt.Sprintf("[keeper]\nsocket = %q\n", socket))
	if out := h.ok(nil, "", "codex", "home", "a"); strings.TrimSpace(out) != "a" { // "a\t": no home of its own
		t.Fatalf("active: %q", out)
	}
	if out := h.ok(nil, "", "codex", "home", "auto"); strings.TrimSpace(out) != "b\t"+filepath.Join(home, ".agent-desk", "homes", "b") {
		t.Fatalf("auto: %q", out)
	}
}
