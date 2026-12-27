package codexgate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	callTimeout = 60 * time.Second
	maxAnswer   = 4 << 20
	// socket is the gate's owner interface, in the home directory there.
	socket = ".local/share/codex-share/admin.sock"
)

// Client reaches a gate's owner interface over ssh: this machine connects to
// the gate, never the other way round, and brings no agent or forwarding
// along. What comes back is untrusted.
type Client struct {
	Host string
	SSH  string // "ssh" when empty
}

// Error is the gate's own refusal.
type Error struct {
	Status int
	Text   string
}

func (e *Error) Error() string {
	if e.Text == "" {
		return fmt.Sprintf("the gate answered with status %d", e.Status)
	}
	return "the gate answered: " + e.Text
}

// call sends one request. path holds only names this package has checked;
// the body goes through stdin, so no token shows in a process list.
func (c Client) call(ctx context.Context, method, path string, body any) ([]byte, error) {
	if !hostRE.MatchString(c.Host) {
		return nil, fmt.Errorf("%q is not a machine's name", c.Host)
	}
	remote := `curl -sS --max-time 40 -w '\n%{http_code}' --unix-socket "$HOME/` + socket + `" -X ` + method
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, errors.New("the request could not be written")
		}
		in = bytes.NewReader(b)
		remote += ` -H 'Content-Type: application/json' --data-binary @-`
	}
	remote += ` 'http://gate` + path + `'`
	bin := c.SSH
	if bin == "" {
		bin = "ssh"
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-a", "-x", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
		"-o", "ClearAllForwardings=yes", c.Host, remote)
	cmd.Stdin = in
	cmd.WaitDelay = 2 * time.Second
	out, errOut := &capped{max: maxAnswer}, &capped{max: 4 << 10}
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() != 255 && exit.ExitCode() > 0 {
			why := clean(errOut.String(), 160)
			if why == "" {
				why = fmt.Sprintf("status %d", exit.ExitCode())
			}
			return nil, fmt.Errorf("the gate on %s does not answer (%s)", c.Host, why)
		}
		return nil, fmt.Errorf("%s could not be reached", c.Host)
	}
	if out.over {
		return nil, fmt.Errorf("the gate on %s answered with too much", c.Host)
	}
	i := bytes.LastIndexByte(out.Bytes(), '\n')
	if i < 0 {
		return nil, fmt.Errorf("the gate on %s gave an unreadable answer", c.Host)
	}
	status, err := strconv.Atoi(strings.TrimSpace(string(out.Bytes()[i+1:])))
	if err != nil {
		return nil, fmt.Errorf("the gate on %s gave an unreadable answer", c.Host)
	}
	answer := out.Bytes()[:i]
	if status < 200 || status > 299 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(answer, &e)
		return nil, &Error{Status: status, Text: clean(e.Error, 200)}
	}
	return answer, nil
}

// capped keeps the first max bytes written to it.
type capped struct {
	bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.Len(); len(p) > room {
		c.over = true
		c.Buffer.Write(p[:room])
		return len(p), nil
	}
	return c.Buffer.Write(p)
}

// clean makes text from the gate safe to print: one line, no control or
// invisible characters, at most n of them.
func clean(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = append(r[:n], '…')
	}
	return string(r)
}

// State is what the gate says of itself.
type State struct {
	Now      int64          `json:"now"`
	Revision int64          `json:"revision"`
	Paused   bool           `json:"paused"`
	Stopped  bool           `json:"stopped"` // by the gate's own switch
	Accounts []AccountState `json:"accounts"`
	Programs []ProgramState `json:"programs"`
	Refused  []Refusal      `json:"refused,omitempty"`
}

// AccountState is one account at the gate.
type AccountState struct {
	Name    string   `json:"name"`
	Expires int64    `json:"expires"`
	Pushed  int64    `json:"pushed"`
	Trouble string   `json:"trouble,omitempty"` // rejected or unreachable
	Spent   int64    `json:"spent,omitempty"`   // until when ChatGPT says nothing is left
	Windows []Window `json:"windows,omitempty"`
}

// Window is how much of a window is used, by whoever.
type Window struct {
	Minutes int     `json:"minutes"`
	Used    float64 `json:"used"`
	Resets  int64   `json:"resets"`
	Seen    int64   `json:"seen"`
}

// ProgramState is one program at the gate.
type ProgramState struct {
	Name    string `json:"name"`
	KeyMade int64  `json:"key_made"`
	KeyUsed int64  `json:"key_used"`
	Open    int    `json:"open"`
	Busy    int    `json:"busy"`
	Account string `json:"account,omitempty"`
	Blocked string `json:"blocked,omitempty"`
	Until   int64  `json:"until,omitempty"`
}

// Refusal is something the gate did not pass on, the latest first.
type Refusal struct {
	Program string `json:"program"`
	What    string `json:"what"`
	Times   int    `json:"times"`
	Last    int64  `json:"last"`
}

// readState reads a state the gate sent, dropping entries whose names are
// not names.
func readState(b []byte) (State, error) {
	var raw, st State
	if json.Unmarshal(b, &raw) != nil {
		return st, errors.New("the gate gave an unreadable state")
	}
	st = State{Now: raw.Now, Revision: raw.Revision, Paused: raw.Paused, Stopped: raw.Stopped, Accounts: []AccountState{}, Programs: []ProgramState{}}
	for _, a := range raw.Accounts {
		if nameRE.MatchString(a.Name) && len(st.Accounts) < 100 {
			a.Trouble = clean(a.Trouble, 160)
			a.Windows = a.Windows[:min(len(a.Windows), 8)]
			st.Accounts = append(st.Accounts, a)
		}
	}
	for _, p := range raw.Programs {
		if nameRE.MatchString(p.Name) && len(st.Programs) < 100 {
			p.Account, p.Blocked = clean(p.Account, 32), clean(p.Blocked, 40)
			st.Programs = append(st.Programs, p)
		}
	}
	for _, f := range raw.Refused {
		if nameRE.MatchString(f.Program) && len(st.Refused) < 50 {
			f.What = clean(f.What, 120)
			st.Refused = append(st.Refused, f)
		}
	}
	return st, nil
}

// State asks the gate for its state.
func (c Client) State(ctx context.Context) (State, error) {
	b, err := c.call(ctx, "GET", "/state?days=1", nil)
	if err != nil {
		return State{}, err
	}
	return readState(b)
}

// Token is an account's access token as the gate takes it.
type Token struct {
	AccountID string `json:"account_id"`
	UserID    string `json:"user_id"`
	Token     string `json:"token"`
	Kind      string `json:"kind"`
	Expires   int64  `json:"expires"`
	Plan      string `json:"plan"`
	Label     string `json:"label"`
}

func (c Client) putAccount(ctx context.Context, alias string, t Token) error {
	if !nameRE.MatchString(alias) {
		return fmt.Errorf("%q is not an account's name", alias)
	}
	_, err := c.call(ctx, "PUT", "/accounts/"+alias, t)
	return err
}

func (c Client) deleteAccount(ctx context.Context, alias string) error {
	if !nameRE.MatchString(alias) {
		return fmt.Errorf("%q is not an account's name", alias)
	}
	_, err := c.call(ctx, "DELETE", "/accounts/"+alias, nil)
	return err
}

func (c Client) putRules(ctx context.Context, r Rules) error {
	_, err := c.call(ctx, "PUT", "/rules", r)
	return err
}
