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
// The Codex accounts dialog signs in one stored Codex account (provider
// codex-account:<alias>, codexacct): Codex's own device-code login, run in
// a private, empty Codex home so the live login is untouched while the user
// signs in. It ends by itself once the browser sign-in is done; the server
// then stores the new login as that account's snapshot, and login-status
// says how far it is, so nobody has to press a button.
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
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
)

const (
	loginTTL = 10 * time.Minute
	// codexLoginTTL is how long Codex's one-time code is good for.
	codexLoginTTL = 15 * time.Minute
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
	ttl     time.Duration
	// settle runs once the process has exited, before done closes: it
	// turns the exit into the login's result (note and err). A Codex
	// account's login stores the new login there.
	settle func(exit error) (string, error)
	note   string // what settle said, once done
}

// loginStatus is how far a login is (login-status): State is waiting, done
// or failed, with what it ended with.
type loginStatus struct {
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
	Error string `json:"error,omitempty"`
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
	// codexHome is the Codex home whose accounts a codex-account login
	// signs in, and codexCommand makes that login's process, given the
	// private home it writes to; tests replace it. onSettled is told when
	// such a login has ended.
	codexHome    string
	codexCommand func(loginHome string) *exec.Cmd
	onSettled    func(provider string, err error)
}

// codexAccountLogin prefixes the login of one stored Codex account.
const codexAccountLogin = "codex-account:"

// codexLoginCommand is Codex's device-code login into loginHome. The
// credential store is forced to a file: a login kept in the Keychain could
// not be stored as an account's snapshot.
func codexLoginCommand(loginHome string) *exec.Cmd {
	cmd := exec.Command(codexBinary(), "login", "--device-auth", "-c", `cli_auth_credentials_store="file"`)
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CODEX_HOME=") && !strings.HasPrefix(kv, "CODEX_THREAD_ID=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "CODEX_HOME="+loginHome)
	return cmd
}

// codexBinary is codex on the PATH, else where its installer puts it: a
// server started by launchd may not have ~/.local/bin on its PATH.
func codexBinary() string {
	if p, err := exec.LookPath("codex"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		if p := filepath.Join(home, ".local", "bin", "codex"); isExecutable(p) {
			return p
		}
	}
	return "codex"
}

func isExecutable(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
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
	if alias, ok := strings.CutPrefix(provider, codexAccountLogin); ok {
		return "Codex account " + alias
	}
	return provider
}

var (
	loginURLLine  = regexp.MustCompile(`^\s*(https?://\S+)\s*$`)
	loginUserCode = regexp.MustCompile(`Enter this code on that page:\s*(\S+)`)
	// Codex prints its one-time code alone on the line after the one that
	// asks for it.
	codexCodeLabel = regexp.MustCompile(`(?i)one-time code`)
	codexUserCode  = regexp.MustCompile(`(?i)^\s*([A-Z0-9]{4,}(?:-[A-Z0-9]{4,})+)\s*$`)
	// Terminal escapes: OSC sequences (a hyperlink around the sign-in
	// link) end in BEL or ST; CSI covers colors.
	terminalEscape = regexp.MustCompile("\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|\x1b\\[[0-?]*[ -/]*[@-~]")
)

// codexLogin prepares the login of Codex account alias: a private home for
// Codex to write the new login to, the process, and what to do once it has
// ended (store the login, remove the home).
func (l *loginSessions) codexLogin(alias string) (*exec.Cmd, func(error) (string, error), error) {
	if err := codexacct.ValidAlias(alias); err != nil {
		return nil, nil, usageError{err.Error()}
	}
	l.mu.Lock()
	home, mk := l.codexHome, l.codexCommand
	l.mu.Unlock()
	if home == "" {
		return nil, nil, errors.New("no Codex home to sign the account in to")
	}
	if mk == nil {
		mk = codexLoginCommand
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp(home, ".login-"+alias+"-")
	if err != nil {
		return nil, nil, err
	}
	settle := func(exit error) (string, error) {
		defer os.RemoveAll(dir)
		if exit != nil {
			return "", exit
		}
		res, err := codexacct.Install(home, alias, filepath.Join(dir, "auth.json"), false)
		if err != nil {
			return "", err
		}
		note := fmt.Sprintf("Account %s is signed in as %s.", alias, res.Account.Name())
		if res.Activated {
			note += " It is the login Codex uses now."
		}
		return note, nil
	}
	return mk(dir), settle, nil
}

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
		if s.Provider == provider || time.Since(s.started) > s.ttl {
			s.stop()
			delete(l.open, id)
		}
	}
	mk := l.command
	l.mu.Unlock()
	if mk == nil {
		mk = paseoLoginCommand
	}

	cmd, ttl := (*exec.Cmd)(nil), loginTTL
	var settle func(error) (string, error)
	alias, codex := strings.CutPrefix(provider, codexAccountLogin)
	if codex {
		var err error
		if cmd, settle, err = l.codexLogin(alias); err != nil {
			return loginStarted{}, err
		}
		ttl = codexLoginTTL
	} else {
		cmd = mk(provider)
	}
	// abandon undoes what the login prepared when it never starts.
	abandon := func() {
		if settle != nil {
			_, _ = settle(errors.New("the login did not start"))
		}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		abandon()
		return loginStarted{}, err
	}
	// Both streams are read: paseo talks on stderr, bl on stdout.
	said, talk := io.Pipe()
	cmd.Stdout, cmd.Stderr = talk, talk
	out := &lockedBuffer{}
	if err := cmd.Start(); err != nil {
		abandon()
		return loginStarted{}, fmt.Errorf("starting the %s login: %v", loginName(provider), err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	s := &loginSession{
		loginStarted: loginStarted{ID: hex.EncodeToString(b), Provider: provider},
		cmd:          cmd, stdin: stdin, out: out, done: make(chan struct{}), started: time.Now(),
		ttl: ttl, settle: settle,
	}

	// Read what the login tells the person logging in, until it asks for
	// the code or says it waits; the rest goes to out, for the result.
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(said)
		asked, codeNext := false, false
		for sc.Scan() {
			line := terminalEscape.ReplaceAllString(sc.Text(), "")
			fmt.Fprintln(out, line)
			if asked {
				continue
			}
			switch {
			case s.URL == "" && loginURLLine.MatchString(line):
				s.URL = loginURLLine.FindStringSubmatch(line)[1]
			case codex && codexCodeLabel.MatchString(line):
				codeNext = true
			case codex && codeNext && codexUserCode.MatchString(line):
				// Codex says nothing more: it waits for the sign-in.
				s.UserCode = codexUserCode.FindStringSubmatch(line)[1]
				asked = true
				ready <- "device"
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
		if s.settle != nil {
			s.note, s.err = s.settle(s.err)
		}
		close(s.done)
		if codex {
			l.mu.Lock()
			told := l.onSettled
			l.mu.Unlock()
			if told != nil {
				told(provider, s.err)
			}
		}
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
	if s.settle != nil {
		// Its own result: what the login stored, or why it could not.
		if s.err != nil {
			return "", fmt.Errorf("%s is still not signed in: %s", loginName(s.Provider), settledError(s))
		}
		return s.note, nil
	}
	if s.err != nil {
		return "", fmt.Errorf("%s is still not logged in: %s", loginName(s.Provider), loginOutput(s))
	}
	if s.Provider == alibabaCLI {
		return "Alibaba's CLI is signed in. The Token Plan tile now shows the plan's own usage.", nil
	}
	return fmt.Sprintf("%s is logged in again. Resume its agents.", s.Provider), nil
}

// settledError is why a login with a result of its own failed: what the
// process said when it failed itself, else what storing its login said.
func settledError(s *loginSession) string {
	var exit *exec.ExitError
	if errors.As(s.err, &exit) {
		return loginOutput(s)
	}
	return s.err.Error()
}

// status says how far login id is, without ending it. A login that has
// ended stays known until its time runs out, so the page that started it
// still reads its result.
func (l *loginSessions) status(id string) (loginStatus, error) {
	l.mu.Lock()
	s := l.open[id]
	if s != nil && time.Since(s.started) > s.ttl {
		delete(l.open, id)
	}
	l.mu.Unlock()
	if s == nil {
		return loginStatus{}, errors.New("that login is no longer open (it ran out of time, or another one replaced it)")
	}
	select {
	case <-s.done:
	default:
		if time.Since(s.started) > s.ttl {
			s.stop()
			return loginStatus{State: "failed", Error: "the one-time code ran out of time: start the login again"}, nil
		}
		return loginStatus{State: "waiting"}, nil
	}
	if s.err != nil {
		msg := loginOutput(s)
		if s.settle != nil {
			msg = settledError(s)
		}
		return loginStatus{State: "failed", Error: msg}, nil
	}
	return loginStatus{State: "done", Note: s.note}, nil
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
	if s != nil && time.Since(s.started) > s.ttl {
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
// is the loginStarted, as JSON), login-status (its note is the loginStatus,
// as JSON), login-finish or login-cancel.
func (s *server) runLogin(act stoppedAct) (string, error) {
	switch act.Action {
	case "login-start":
		st, err := s.logins.start(act.Profile)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(st)
		return string(b), nil
	case "login-status":
		st, err := s.logins.status(act.Login)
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
