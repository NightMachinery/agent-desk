package cli

import (
	"strings"
	"testing"
)

// --help on a command prints that command's part of usage and runs nothing.
func TestHelpOption(t *testing.T) {
	h := newHarness(t)
	s := h.as("s1")
	h.ok(s, "", "join", "run-a/coord")
	before := h.count()
	for _, args := range [][]string{
		{"set", "--help"},
		{"set", "status", "--help"},
		{"tell", "--title", "T", "--help"},
		{"task", "add", "--title", "T", "--help"},
		{"screen", "take", "--help"},
		{"cache", "warm", "--help"},
		{"show", "--mine", "--help"},
	} {
		out, errOut, code := h.run(s, "body", args...)
		if code != 0 || errOut != "" {
			t.Fatalf("%v: exit %d: %s", args, code, errOut)
		}
		if !strings.Contains(out, "agent-desk "+args[0]+" ") {
			t.Fatalf("%v: no entry for the command in:\n%s", args, out)
		}
		if strings.Contains(out, "agent-desk serve") || !strings.HasSuffix(out, "Every command: agent-desk help") {
			t.Fatalf("%v: want only the command's part of usage, got:\n%s", args, out)
		}
	}
	if n := h.count(); n != before {
		t.Fatalf("--help wrote %d events", n-before)
	}

	// A value that reads --help is still a value.
	h.ok(s, "body", "tell", "--title", "--help")
	if n := h.count(); n != before+1 {
		t.Fatalf("tell --title --help filed %d events, want 1", n-before)
	}
	// After "--" it is text, as before.
	h.ok(s, "", "set", "status", "--", "--help")
	if got := h.ok(s, "", "get", "status"); got != "--help" {
		t.Fatalf("status = %q, want --help", got)
	}
}

func TestUsageFor(t *testing.T) {
	has := func(cmd, want string) {
		t.Helper()
		if !strings.Contains(usageFor(cmd), want) {
			t.Errorf("usageFor(%q) lacks %q:\n%s", cmd, want, usageFor(cmd))
		}
	}
	lacks := func(cmd, not string) {
		t.Helper()
		if strings.Contains(usageFor(cmd), not) {
			t.Errorf("usageFor(%q) has %q:\n%s", cmd, not, usageFor(cmd))
		}
	}
	// An entry that covers two commands serves both.
	has("unpin", "agent-desk pin <id>... | unpin <id>...")
	has("import", "agent-desk export | import")
	// A "|" inside brackets separates arguments, not commands.
	lacks("inbox", "render --print")
	// Notes that name the command come with it; a longer word does not count.
	has("tell", "--attach FILE --caption")
	has("set", "needs --node PATH")
	lacks("set", "agent-desk sets")
	if namesCommand("and --on-answer CMD", "answer") || !namesCommand("(ask, tell, set)", "set") {
		t.Errorf("namesCommand does not match whole words")
	}
	// Continuation lines stay with their entry.
	has("serve", "[--pid-file F] [--config F.json]")
	// A command without an entry gets everything.
	if usageFor("inbox-list") != usage {
		t.Errorf("usageFor of a command without an entry is not all of usage")
	}
}
