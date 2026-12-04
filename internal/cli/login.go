package cli

// Logging a provider in again from the dashboard. A card under Stopped by an
// error marked "logged out" offers Log in…: the agent's machine runs
// `paseo provider login <provider>` (Paseo's own login, run by its daemon
// with the command and environment its agents use), the dialog shows the
// sign-in link it prints, and the code the sign-in page gives back is
// written to that process's stdin. Like Resume, both steps run on the
// agent's machine, relayed over the desk sync when it is another one.
//
// The code is never put in an argv (ps shows those), stored or logged: it
// passes from the request to the process and is dropped. A login left open
// is stopped after loginTTL, or when the same provider's login starts again.

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	loginTTL = 10 * time.Minute
	// loginStartWait bounds how long paseo takes to print the sign-in link;
	// loginFinishWait how long a login takes to finish after the code (or,
	// for a device-code login, after the user says they signed in), within
	// the relay's stoppedActWait.
	loginStartWait  = 30 * time.Second
	loginFinishWait = 75 * time.Second
)

// loginStarted is what Log in… shows: where to sign in, and how the login
// finishes. Flow is "paste_code" (the page shows a code to paste back) or
// "device" (the user enters UserCode on the page, and nothing comes back).
type loginStarted struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	URL      string `json:"url"`
	UserCode string `json:"user_code,omitempty"`
	Flow     string `json:"flow"`
}

type loginSession struct {
	loginStarted
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	out     *lockedBuffer
	done    chan struct{} // closed when the process has exited
	err     error         // its exit error, once done
	started time.Time
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type loginSessions struct {
	mu   sync.Mutex
	open map[string]*loginSession
	// command makes the login process; tests replace it.
	command func(provider string) *exec.Cmd
}

func paseoLoginCommand(provider string) *exec.Cmd {
	cmd := exec.Command("paseo", "provider", "login", provider)
	cmd.Env = envFor("paseo", os.Environ())
	return cmd
}

var (
	loginURLLine  = regexp.MustCompile(`^\s*(https?://\S+)\s*$`)
	loginUserCode = regexp.MustCompile(`Enter this code on that page:\s*(\S+)`)
)

// start runs a login for provider and returns once paseo has printed where
// to sign in.
func (l *loginSessions) start(provider string) (loginStarted, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" || strings.HasPrefix(provider, "-") || strings.ContainsAny(provider, " \t\n/") {
		return loginStarted{}, usagef("no provider to log in: %q", provider)
	}
	l.mu.Lock()
	if l.open == nil {
		l.open = map[string]*loginSession{}
	}
	for id, s := range l.open {
		if s.Provider == provider || time.Since(s.started) > loginTTL {
			s.stop()
			delete(l.open, id)
		}
	}
	mk := l.command
	l.mu.Unlock()
	if mk == nil {
		mk = paseoLoginCommand
	}

	cmd := mk(provider)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return loginStarted{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return loginStarted{}, err
	}
	out := &lockedBuffer{}
	cmd.Stdout = out
	if err := cmd.Start(); err != nil {
		return loginStarted{}, fmt.Errorf("starting paseo provider login: %v", err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	s := &loginSession{
		loginStarted: loginStarted{ID: hex.EncodeToString(b), Provider: provider},
		cmd:          cmd, stdin: stdin, out: out, done: make(chan struct{}), started: time.Now(),
	}

	// Read what paseo tells the person logging in, until it asks for the
	// code or says it waits; the rest goes to out, for the result.
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		said := false
		for sc.Scan() {
			line := sc.Text()
			fmt.Fprintln(out, line)
			if said {
				continue
			}
			switch {
			case s.URL == "" && loginURLLine.MatchString(line):
				s.URL = loginURLLine.FindStringSubmatch(line)[1]
			case loginUserCode.MatchString(line):
				s.UserCode = loginUserCode.FindStringSubmatch(line)[1]
			case strings.HasPrefix(line, "Paste the code"):
				said = true
				ready <- "paste_code"
			case strings.HasPrefix(line, "Waiting for the sign-in"):
				said = true
				ready <- "device"
			}
		}
		if !said {
			ready <- ""
		}
	}()
	go func() {
		s.err = cmd.Wait()
		close(s.done)
	}()

	select {
	case flow := <-ready:
		if flow == "" || s.URL == "" {
			<-s.done
			return loginStarted{}, fmt.Errorf("paseo did not start the %s login: %s", provider, loginOutput(s))
		}
		s.Flow = flow
	case <-time.After(loginStartWait):
		s.stop()
		return loginStarted{}, fmt.Errorf("paseo printed no sign-in link for %s within %s", provider, loginStartWait)
	}
	l.mu.Lock()
	l.open[s.ID] = s
	l.mu.Unlock()
	return s.loginStarted, nil
}

// finish hands the login its code (none for a device-code login) and waits
// for it to end.
func (l *loginSessions) finish(id, code string) (string, error) {
	s := l.take(id)
	if s == nil {
		return "", errors.New("that login is no longer open (it ran out of time, or another one replaced it): press Log in… again")
	}
	code = strings.TrimSpace(code)
	if s.Flow == "paste_code" {
		if code == "" {
			s.stop()
			return "", usagef("paste the code the sign-in page showed")
		}
		if _, err := io.WriteString(s.stdin, code+"\n"); err != nil {
			s.stop()
			return "", fmt.Errorf("handing paseo the code: %v", err)
		}
	}
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(loginFinishWait):
		s.stop()
		return "", fmt.Errorf("the %s login did not finish within %s", s.Provider, loginFinishWait)
	}
	if s.err != nil {
		return "", fmt.Errorf("%s is still not logged in: %s", s.Provider, loginOutput(s))
	}
	return fmt.Sprintf("%s is logged in again. Resume its agents.", s.Provider), nil
}

// cancel stops an open login.
func (l *loginSessions) cancel(id string) {
	if s := l.take(id); s != nil {
		s.stop()
	}
}

func (l *loginSessions) take(id string) *loginSession {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.open[id]
	delete(l.open, id)
	if s != nil && time.Since(s.started) > loginTTL {
		s.stop()
		return nil
	}
	return s
}

// stop ends the process (paseo's daemon drops its side when the login
// expires) and waits for it.
func (s *loginSession) stop() {
	_ = s.stdin.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
	}
}

// loginOutput is the last thing paseo said, for an error.
func loginOutput(s *loginSession) string {
	lines := strings.Split(strings.TrimSpace(s.out.String()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return clipLine(l, 300)
		}
	}
	if s.err != nil {
		return s.err.Error()
	}
	return "no output"
}

// runLogin runs one step of a login on this machine: login-start (its note
// is the loginStarted, as JSON), login-finish or login-cancel.
func (s *server) runLogin(act stoppedAct) (string, error) {
	switch act.Action {
	case "login-start":
		st, err := s.logins.start(act.Profile)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(st)
		return string(b), nil
	case "login-finish":
		defer s.expireQuota()
		return s.logins.finish(act.Login, act.Code)
	case "login-cancel":
		s.logins.cancel(act.Login)
		return "", nil
	}
	return "", usagef("no such login step: %q", act.Action)
}
