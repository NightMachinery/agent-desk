package cli

import (
	"os/exec"
	"strings"
	"testing"
)

// fakeLogin stands in for paseo provider login: it prints what paseo
// prints, then logs in when given the code "good".
const fakeLoginPaste = `printf 'Sign in to %s in a browser:\n\n  https://example.invalid/oauth?x=1\n\n' "$1" >&2
printf 'Paste the code the sign-in page shows (leave empty if the sign-in already finished):\n' >&2
read code
if [ "$code" = good ]; then echo "$1 is logged in on this host."; else echo "Error: Invalid code" >&2; exit 1; fi`

const fakeLoginDevice = `printf 'Sign in to %s in a browser:\n\n  https://example.invalid/device\n\n' "$1" >&2
printf 'Enter this code on that page: ABCD-1234\n\n' >&2
printf 'Waiting for the sign-in to finish…\n' >&2
echo "$1 is logged in on this host."`

func fakeLogins(script string) *loginSessions {
	return &loginSessions{command: func(provider string) *exec.Cmd {
		return exec.Command("sh", "-c", script, "sh", provider)
	}}
}

func TestLoginPasteCode(t *testing.T) {
	l := fakeLogins(fakeLoginPaste)
	st, err := l.start("claude")
	if err != nil {
		t.Fatal(err)
	}
	if st.URL != "https://example.invalid/oauth?x=1" || st.Flow != "paste_code" || st.Provider != "claude" || st.ID == "" {
		t.Fatalf("started: %+v", st)
	}
	note, err := l.finish(st.ID, " good\n")
	if err != nil || !strings.Contains(note, "claude is logged in") {
		t.Fatalf("finish: %q, %v", note, err)
	}
	if _, err := l.finish(st.ID, "good"); err == nil || !strings.Contains(err.Error(), "no longer open") {
		t.Fatalf("a finished login finished again: %v", err)
	}

	st, err = l.start("claude")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.finish(st.ID, "bad"); err == nil || !strings.Contains(err.Error(), "Invalid code") {
		t.Fatalf("a wrong code: %v", err)
	}
}

func TestLoginEmptyCodeRefused(t *testing.T) {
	l := fakeLogins(fakeLoginPaste)
	st, err := l.start("claude")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.finish(st.ID, "  "); err == nil {
		t.Fatal("an empty code was accepted")
	}
}

func TestLoginDevice(t *testing.T) {
	l := fakeLogins(fakeLoginDevice)
	st, err := l.start("codex")
	if err != nil {
		t.Fatal(err)
	}
	if st.Flow != "device" || st.UserCode != "ABCD-1234" || st.URL != "https://example.invalid/device" {
		t.Fatalf("started: %+v", st)
	}
	if note, err := l.finish(st.ID, ""); err != nil || !strings.Contains(note, "codex is logged in") {
		t.Fatalf("finish: %q, %v", note, err)
	}
}

func TestLoginRestartReplaces(t *testing.T) {
	l := fakeLogins(fakeLoginPaste)
	first, err := l.start("claude")
	if err != nil {
		t.Fatal(err)
	}
	second, err := l.start("claude")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.finish(first.ID, "good"); err == nil {
		t.Fatal("a replaced login still finished")
	}
	if _, err := l.finish(second.ID, "good"); err != nil {
		t.Fatal(err)
	}
}

func TestLoginFailsToStart(t *testing.T) {
	l := fakeLogins(`echo "Error: Update the Paseo host" >&2; exit 1`)
	if _, err := l.start("claude"); err == nil || !strings.Contains(err.Error(), "Update the Paseo host") {
		t.Fatalf("got %v", err)
	}
	for _, bad := range []string{"", "-x", "a b", "../x"} {
		if _, err := l.start(bad); err == nil {
			t.Errorf("provider %q accepted", bad)
		}
	}
}

func TestLoginCancel(t *testing.T) {
	l := fakeLogins(fakeLoginPaste)
	st, err := l.start("claude")
	if err != nil {
		t.Fatal(err)
	}
	l.cancel(st.ID)
	if _, err := l.finish(st.ID, "good"); err == nil {
		t.Fatal("a cancelled login finished")
	}
}
