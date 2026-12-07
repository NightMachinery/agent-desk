package cli

// Logging a provider in again from the dashboard. A card under Stopped by an
// error marked "logged out" offers Log in…: the agent's machine runs
// `paseo provider login <provider>` (Paseo's own login, run by its daemon
// with the command and environment its agents use), the dialog shows the
// sign-in link it prints, and the code the sign-in page gives back is
// written to that process's stdin. Like Resume, both steps run on the
// agent's machine, relayed over the desk sync when it is another one.
//
// The Spend page's Alibaba Token Plan tile signs in Alibaba's CLI the same
// way (provider alibaba-cli, on the hub, whose agent-quotas reads the plan's
// usage through it): bl's OAuth login prints a sign-in link, and the page
// it ends on, a 127.0.0.1 address that fails to load away from that Mac, is
// pasted back whole (flow paste_url).
//
// The code is never put in an argv (ps shows those), stored or logged: it
// passes from the request to the process and is dropped. A login left open
// is stopped after loginTTL, or when the same provider's login starts again.

import (
	"bufio"
	"bytes"
	"context"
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
// finishes. Flow is "paste_code" (the page shows a code to paste back),
// "paste_url" (the address the page ends on is pasted back) or "device"
// (the user enters UserCode on the page, and nothing comes back).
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

// alibabaCLI is the login of Alibaba's Model Studio CLI (bl), not a Paseo
// provider: an OAuth session that also serves the console, which bl renews.
const alibabaCLI = "alibaba-cli"

func paseoLoginCommand(provider string) *exec.Cmd {
	if provider == alibabaCLI {
		return exec.Command("bl", "auth", "login", "--oauth", "--console-site", "international", "--no-browser")
	}
	cmd := exec.Command("paseo", "provider", "login", provider)
	cmd.Env = envFor("paseo", os.Environ())
	return cmd
}

// loginName is how a login's provider reads in a sentence.
func loginName(provider string) string {
	if provider == alibabaCLI {
		return "Alibaba's CLI (bl)"
	}
	return provider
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
	// Both streams are read: paseo talks on stderr, bl on stdout.
	said, talk := io.Pipe()
	cmd.Stdout, cmd.Stderr = talk, talk
	out := &lockedBuffer{}
	if err := cmd.Start(); err != nil {
		return loginStarted{}, fmt.Errorf("starting the %s login: %v", loginName(provider), err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	s := &loginSession{
		loginStarted: loginStarted{ID: hex.EncodeToString(b), Provider: provider},
		cmd:          cmd, stdin: stdin, out: out, done: make(chan struct{}), started: time.Now(),
	}

	// Read what the login tells the person logging in, until it asks for
	// the code or says it waits; the rest goes to out, for the result.
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(said)
		asked := false
		for sc.Scan() {
			line := sc.Text()
			fmt.Fprintln(out, line)
			if asked {
				continue
			}
			switch {
			case s.URL == "" && loginURLLine.MatchString(line):
				s.URL = loginURLLine.FindStringSubmatch(line)[1]
			case loginUserCode.MatchString(line):
				s.UserCode = loginUserCode.FindStringSubmatch(line)[1]
			case strings.HasPrefix(line, "Paste the code"):
				asked = true
				ready <- "paste_code"
			case strings.HasPrefix(line, "After authorizing, the browser redirects"):
				// bl's prompt for the address follows, without a newline.
				asked = true
				ready <- "paste_url"
			case strings.HasPrefix(line, "Waiting for the sign-in"):
				asked = true
				ready <- "device"
			}
		}
		if !asked {
			ready <- ""
		}
	}()
	go func() {
		s.err = cmd.Wait()
		_ = talk.Close()
		close(s.done)
	}()

	select {
	case flow := <-ready:
		if flow == "" || s.URL == "" {
			<-s.done
			return loginStarted{}, fmt.Errorf("the %s login did not start: %s", loginName(provider), loginOutput(s))
		}
		s.Flow = flow
	case <-time.After(loginStartWait):
		s.stop()
		return loginStarted{}, fmt.Errorf("the %s login printed no sign-in link within %s", loginName(provider), loginStartWait)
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
	if s.Flow == "paste_code" || s.Flow == "paste_url" {
		if code == "" {
			s.stop()
			if s.Flow == "paste_url" {
				return "", usagef("paste the address the sign-in page went to")
			}
			return "", usagef("paste the code the sign-in page showed")
		}
		if _, err := io.WriteString(s.stdin, code+"\n"); err != nil {
			s.stop()
			return "", fmt.Errorf("handing the %s login the code: %v", loginName(s.Provider), err)
		}
	}
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(loginFinishWait):
		s.stop()
		return "", fmt.Errorf("the %s login did not finish within %s", loginName(s.Provider), loginFinishWait)
	}
	if s.err != nil {
		return "", fmt.Errorf("%s is still not logged in: %s", loginName(s.Provider), loginOutput(s))
	}
	if s.Provider == alibabaCLI {
		return "Alibaba's CLI is signed in. The Token Plan tile now shows the plan's own usage.", nil
	}
	return fmt.Sprintf("%s is logged in again. Resume its agents.", s.Provider), nil
}

// providerOf is the provider of an open login, "" if none.
func (l *loginSessions) providerOf(id string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.open[id]; s != nil {
		return s.Provider
	}
	return ""
}

// refreshPlan has agent-quotas read the OpenCode seats again at once, so the
// Token Plan tile shows the plan's usage as soon as Alibaba's CLI is signed
// in, not at the next poll. It returns what to add to the login's note: ""
// when the read worked, else why the tile still shows the old reading.
func (s *server) refreshPlan() string {
	app, _, _ := s.userApp()
	client, err := app.keeperClient()
	if err == nil {
		err = client.Refresh(context.Background(), "opencode")
	}
	if err != nil {
		return " Reading the plan's usage failed for now (" + clipLine(err.Error(), 200) + "); the tile updates at agent-quotas' next read."
	}
	return ""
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

// loginOutput is the last thing the login said, for an error; not bl's
// closing "Exit code: N".
func loginOutput(s *loginSession) string {
	lines := strings.Split(strings.TrimSpace(s.out.String()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" && !strings.HasPrefix(l, "Exit code:") {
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
		provider := s.logins.providerOf(act.Login)
		note, err := s.logins.finish(act.Login, act.Code)
		if err == nil && provider == alibabaCLI {
			note += s.refreshPlan()
		}
		return note, err
	case "login-cancel":
		s.logins.cancel(act.Login)
		return "", nil
	}
	return "", usagef("no such login step: %q", act.Action)
}
