package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// Secrets an agent asks the user for (a server's password, a token). The
// agent asks with `ask --secret NAME`; the user types the value into the
// question's password field, and it goes into the Keychain of the machine
// the agent runs on (keychain.go), never into the desk: the store is
// append-only and replicated, so only metadata becomes events (kind
// "secret" at _desk/secret/<host>). Asked on another machine, the value
// goes there server to server over the sync link (POST /api/sync/secret).
//
// The agent never sees the value: `secret run NAME --stdin|--env VAR --
// cmd...` hands it to the command, and the command's output is redacted.
// Only the agent that asked may use it; another agent's first use asks the
// user (a question at _desk/secret/<host> showing the full command), and
// approving lets that agent use it from then on. With "approve each use",
// every use asks, for that exact command. A secret lasts the lifetime the
// user picked (7 days by default) or until revoked; the desk server of its
// machine deletes it then.
//
// Events, by meta action:
//   give   {name, host, owner, owner_name, each, expires, request}
//   grant  {name, host, agent, agent_name, request}  another agent approved
//   allow  {name, host, request}                     one use approved
//   deny   {name, host, request}
//   use    {name, host, agent, agent_name, command, request}
//   revoke {name, host, by}                          user, agent or expired

var secretName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

const (
	secretMaxValue   = 16 << 10
	secretMaxTTL     = 366 * 24 * time.Hour
	secretPoll       = 3 * time.Second
	secretDefaultTTL = 7 * 24 * time.Hour
)

// SecretWaiting is the exit status of a secret run that asked the user and
// has no answer yet (EX_TEMPFAIL).
const SecretWaiting = 75

func secretPath(host string) string { return desk.SystemPrefix + "/secret/" + host }

// secretAgent names an agent for secrets: its Paseo agent, which outlives
// sessions, else its session.
func secretAgent(from ident.From) string {
	if from.Paseo != "" {
		return "paseo:" + strings.ToLower(from.Paseo)
	}
	if from.Session != "" {
		return "session:" + from.Session
	}
	return ""
}

func secretAgentName(from ident.From) string {
	if from.Title != "" {
		return from.Title
	}
	id := from.Paseo
	if id == "" {
		id = from.Session
	}
	return strings.TrimSpace(from.Agent + " " + short8(id))
}

// secretState is a secret as its events leave it.
type secretState struct {
	Name       string    `json:"name"`
	Host       string    `json:"host"`
	Owner      string    `json:"-"`
	OwnerName  string    `json:"owner"`
	Agents     []string  `json:"-"`
	AgentNames []string  `json:"agents,omitempty"`
	Each       bool      `json:"each,omitempty"`
	Given      time.Time `json:"given"`
	Expires    time.Time `json:"expires,omitzero"`
	Request    string    `json:"request,omitempty"` // the question it answered (display id)
	Revoked    bool      `json:"revoked,omitempty"`
	RevokedBy  string    `json:"revoked_by,omitempty"`
	Expired    bool      `json:"expired,omitempty"`
	Uses       int       `json:"uses"`
	LastUse    time.Time `json:"last_use,omitzero"`
	LastBy     string    `json:"last_by,omitempty"`
	LastCmd    string    `json:"last_command,omitempty"`
	given      string    // the give event's id
}

func (s *secretState) active(now time.Time) bool {
	return s != nil && !s.Revoked && (s.Expires.IsZero() || now.Before(s.Expires))
}

func (s *secretState) allows(agent string) bool {
	if agent == s.Owner {
		return true
	}
	for _, x := range s.Agents {
		if x == agent {
			return true
		}
	}
	return false
}

// secretKey indexes secrets by machine and name.
func secretKey(host, name string) string { return host + "\x00" + name }

// secretsOf derives every machine's secrets from the desk's events.
func secretsOf(d *desk.Desk) map[string]*secretState {
	out := map[string]*secretState{}
	for _, e := range d.Events {
		if e.Kind != "secret" {
			continue
		}
		name, host := desk.MetaString(e, "name"), desk.MetaString(e, "host")
		k := secretKey(host, name)
		s := out[k]
		switch desk.MetaString(e, "action") {
		case "give":
			s = &secretState{Name: name, Host: host, Owner: desk.MetaString(e, "owner"), OwnerName: desk.MetaString(e, "owner_name"),
				Each: desk.Meta(e)["each"] == true, Given: desk.Time(e), Request: d.Display(e.Ref), given: e.ID}
			if t, err := time.Parse(time.RFC3339, desk.MetaString(e, "expires")); err == nil {
				s.Expires = t
			}
			out[k] = s
		case "grant":
			if s != nil && !s.allows(desk.MetaString(e, "agent")) {
				s.Agents = append(s.Agents, desk.MetaString(e, "agent"))
				s.AgentNames = append(s.AgentNames, desk.MetaString(e, "agent_name"))
			}
		case "use":
			if s != nil {
				s.Uses++
				s.LastUse, s.LastBy, s.LastCmd = desk.Time(e), desk.MetaString(e, "agent_name"), desk.MetaString(e, "command")
			}
		case "revoke":
			if s != nil && (e.Ref == "" || e.Ref == s.given) {
				s.Revoked, s.RevokedBy = true, desk.MetaString(e, "by")
			}
		}
	}
	return out
}

// secretList is the secrets sorted by machine, then name, with Expired set.
func secretList(d *desk.Desk, now time.Time) []*secretState {
	var out []*secretState
	for _, s := range secretsOf(d) {
		s.Expired = !s.Revoked && !s.active(now)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Host != out[j].Host {
			return out[i].Host < out[j].Host
		}
		return out[i].Name < out[j].Name
	})
	return out
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// commandLine renders argv as a command line the user can read and paste.
func commandLine(argv []string) string {
	parts := make([]string, len(argv))
	for i, s := range argv {
		if shellSafe.MatchString(s) {
			parts[i] = s
		} else {
			parts[i] = shellQuote(s)
		}
	}
	return strings.Join(parts, " ")
}

func (a *App) cmdSecret(args []string) error {
	if len(args) == 0 {
		return usagef("secret run|list|forget; run agent-desk help secret")
	}
	switch args[0] {
	case "run":
		return a.secretRun(args[1:])
	case "list":
		if _, err := parse(args[1:], nil, nil, 0, 0); err != nil {
			return err
		}
		return a.secretListCmd()
	case "forget":
		o, err := parse(args[1:], nil, nil, 1, 1)
		if err != nil {
			return err
		}
		return a.secretForget(o.pos[0])
	}
	return usagef("secret run|list|forget; run agent-desk help secret")
}

// secretAskOpt checks ask --secret NAME and records it in extra. An agent
// may ask again for a secret it holds (the value was wrong); one given to
// another agent is used, not asked for again: the first use asks the user.
func (a *App) secretAskOpt(name string, choices bool, extra map[string]any) error {
	if !secretName.MatchString(name) {
		return usagef("--secret needs a name: lowercase letters, digits, '.', '_' and '-', such as eva-sudo")
	}
	if choices {
		return usagef("--secret asks for a value: it takes no --choices")
	}
	if d, err := a.load(); err == nil {
		if s := secretsOf(d)[secretKey(a.Host, name)]; s.active(a.Now()) && !s.allows(secretAgent(ident.Resolve(a.Env))) {
			return fmt.Errorf("%s is already on the desk, given to %s: use it with agent-desk secret run %s ...; your first use asks the user to approve you", name, s.OwnerName, name)
		}
	}
	extra["secret"] = map[string]any{"name": name, "host": a.Host}
	return nil
}

// secretFor finds name on this machine, active.
func (a *App) secretFor(d *desk.Desk, name string) (*secretState, error) {
	s := secretsOf(d)[secretKey(a.Host, name)]
	switch {
	case s == nil:
		return nil, fmt.Errorf("no secret %s on %s: ask the user for it with agent-desk ask --secret %s --blocked --title '...'", name, a.Host, name)
	case s.Revoked:
		return nil, fmt.Errorf("secret %s was revoked (%s): ask the user again with ask --secret %s if you still need it", name, s.RevokedBy, name)
	case !s.active(a.Now()):
		return nil, fmt.Errorf("secret %s expired at %s: ask the user again with ask --secret %s if you still need it", name, s.Expires.Local().Format("2006-01-02 15:04"), name)
	}
	return s, nil
}

func (a *App) secretRun(args []string) error {
	split := -1
	for i, x := range args {
		if x == "--" {
			split = i
			break
		}
	}
	if split < 0 || split == len(args)-1 {
		return usagef("secret run NAME --stdin|--env VAR -- COMMAND [ARG...]")
	}
	o, err := parse(args[:split], []string{"stdin", "wait"}, []string{"env", "timeout"}, 1, 1)
	if err != nil {
		return err
	}
	argv := args[split+1:]
	name := o.pos[0]
	if o.bools["stdin"] == o.set["env"] {
		return usagef("secret run takes exactly one of --stdin (the value on the command's stdin) or --env VAR")
	}
	envVar := o.vals["env"]
	if o.set["env"] && !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(envVar) {
		return usagef("--env needs a variable name, such as PGPASSWORD")
	}
	timeout := time.Hour
	if s := o.vals["timeout"]; s != "" {
		if timeout, err = time.ParseDuration(s); err != nil || timeout <= 0 {
			return usagef("--timeout is a duration, such as 30m")
		}
	}
	from := ident.Resolve(a.Env)
	agent := secretAgent(from)
	if agent == "" {
		return errors.New("only agents use secrets through the desk; the value is in your login Keychain (service agent-desk-secret)")
	}
	command := commandLine(argv)
	for waited := time.Duration(0); ; waited += secretPoll {
		d, err := a.load()
		if err != nil {
			return err
		}
		s, err := a.secretFor(d, name)
		if err != nil {
			return err
		}
		request := ""
		if !s.allows(agent) || s.Each {
			why := "grant"
			if s.allows(agent) {
				why = "each"
			}
			q, state, answer := secretRequestOf(d, s, agent, command, why)
			switch state {
			case "allowed":
				request = q.ID
			case "denied":
				return fmt.Errorf("the user denied %s (%s): %s", name, d.Display(q.ID), firstLine(answer))
			case "answered":
				return fmt.Errorf("the user answered %s without approving it: %s", d.Display(q.ID), firstLine(answer))
			case "":
				q = a.secretRequest(s, from, command, why)
				if err := a.commit([]store.Event{q}, "-"); err != nil {
					return err
				}
				if d, err = a.load(); err != nil {
					return err
				}
				fmt.Fprintf(a.Stdout, "Asked the user to approve this use of %s (%s).\n", name, d.Display(q.ID))
				fallthrough
			default: // waiting
				if state == "waiting" && waited == 0 {
					fmt.Fprintf(a.Stdout, "Waiting for the user to approve this use of %s (%s).\n", name, d.Display(q.ID))
				}
				if !o.bools["wait"] || waited+secretPoll > timeout {
					return exitError{SecretWaiting, "secret: not approved yet. The answer reaches you as a message; then run the same command again (or wait with --wait)."}
				}
				time.Sleep(secretPoll)
				continue
			}
		}
		return a.secretExec(s, from, agent, command, request, argv, envVar)
	}
}

// secretRequestOf finds agent's latest request to use s (for command, when
// why is "each") and says where it stands: "" (none to go by), waiting,
// allowed (an approved use not yet taken), denied, or answered (in words,
// not approved). A grant, once approved, shows in s.Agents instead; on a
// secret whose every use is approved, it also approves the command it
// showed, once, so a new agent is not asked about twice.
func secretRequestOf(d *desk.Desk, s *secretState, agent, command, why string) (store.Event, string, string) {
	var q store.Event
	for _, x := range d.Questions {
		um, ok := desk.Meta(x.Event)["secret_use"].(map[string]any)
		if !ok || um["name"] != s.Name || um["host"] != s.Host || um["agent"] != agent || desk.Time(x.Event).Before(s.Given) {
			continue
		}
		if um["why"] != why && !(why == "each" && um["why"] == "grant") {
			continue
		}
		if why == "each" && um["command"] != command {
			continue
		}
		q = x.Event
	}
	if q.ID == "" {
		return q, "", ""
	}
	decision, used := "", false
	for _, e := range d.Events {
		if e.Kind == "secret" && e.Ref == q.ID {
			switch desk.MetaString(e, "action") {
			case "grant", "allow", "deny":
				decision = desk.MetaString(e, "action")
			case "use":
				used = true
			}
		}
	}
	answer := ""
	for _, x := range d.Questions {
		if x.ID == q.ID {
			answer = x.AnswerBody
		}
	}
	switch {
	case decision == "deny":
		return q, "denied", answer
	case (decision == "allow" || (decision == "grant" && why == "each")) && !used:
		return q, "allowed", ""
	case decision != "":
		return q, "", "" // taken, or a grant now in s.Agents: ask again if needed
	case answer != "":
		return q, "answered", answer
	}
	return q, "waiting", ""
}

// secretRequest is the question asking the user to let an agent use s.
func (a *App) secretRequest(s *secretState, from ident.From, command, why string) store.Event {
	who := secretAgentName(from)
	um := map[string]any{"name": s.Name, "host": s.Host, "agent": secretAgent(from), "agent_name": who, "command": command, "why": why}
	q := a.event("ask", secretPath(s.Host), from, "cli", map[string]any{"secret_use": um})
	q.Level = "blocked"
	if why == "each" {
		q.Title = fmt.Sprintf("Use secret %s? %s asks to run a command with it", s.Name, who)
		q.Body = fmt.Sprintf("You asked to approve each use of `%s` on %s. %s wants to run:\n\n```\n%s\n```\n\n"+
			"The value goes to the command (%s), never to the agent. Approve lets this one run; Deny refuses it.",
			s.Name, s.Host, who, command, "on its stdin or in a variable")
		return q
	}
	q.Title = fmt.Sprintf("Let %s use secret %s?", who, s.Name)
	q.Body = fmt.Sprintf("`%s` on %s was given to %s. Another agent, %s, wants to use it, first to run:\n\n```\n%s\n```\n\n"+
		"Approve lets %s use it from now on, until it expires, without typing it again; Deny refuses.",
		s.Name, s.Host, s.OwnerName, who, command, who)
	return q
}

// secretExec runs argv with the value, logging the use first. The
// command's output is redacted, so a command that prints the value does not
// put it in the agent's transcript.
func (a *App) secretExec(s *secretState, from ident.From, agent, command, request string, argv []string, envVar string) error {
	value, err := a.secretStore().Get(s.Name)
	if errors.Is(err, errNoSecret) {
		return fmt.Errorf("the Keychain on %s has no %s any more (deleted outside the desk?): ask the user again with ask --secret %s", a.Host, s.Name, s.Name)
	}
	if err != nil {
		return err
	}
	use := a.event("secret", secretPath(s.Host), from, "cli", map[string]any{
		"action": "use", "name": s.Name, "host": s.Host, "agent": agent, "agent_name": secretAgentName(from), "command": command,
	})
	use.Ref = request
	if err := a.commit([]store.Event{use}, "-"); err != nil {
		return err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = a.Env.Cwd
	cmd.Env = os.Environ()
	if envVar != "" {
		cmd.Env = append(cmd.Env, envVar+"="+value)
		cmd.Stdin = a.Stdin
	} else {
		cmd.Stdin = strings.NewReader(value + "\n")
	}
	label := "[secret " + s.Name + "]"
	out, errw := newRedactor(a.Stdout, value, label), newRedactor(a.Stderr, value, label)
	cmd.Stdout, cmd.Stderr = out, errw
	runErr := cmd.Run()
	out.Flush()
	errw.Flush()
	var exit *exec.ExitError
	if errors.As(runErr, &exit) {
		return exitError{exit.ExitCode(), ""}
	}
	return runErr
}

// redactor replaces every occurrence of secret in what passes through,
// holding back a tail that could be the start of one split across writes.
type redactor struct {
	mu     sync.Mutex
	w      io.Writer
	secret []byte
	label  []byte
	buf    []byte
}

func newRedactor(w io.Writer, secret, label string) *redactor {
	return &redactor{w: w, secret: []byte(secret), label: []byte(label)}
}

func (r *redactor) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.secret) == 0 {
		return r.w.Write(p)
	}
	r.buf = append(r.buf, p...)
	r.buf = bytes.ReplaceAll(r.buf, r.secret, r.label)
	keep := 0
	for k := min(len(r.secret)-1, len(r.buf)); k > 0; k-- {
		if bytes.HasSuffix(r.buf, r.secret[:k]) {
			keep = k
			break
		}
	}
	if _, err := r.w.Write(r.buf[:len(r.buf)-keep]); err != nil {
		return 0, err
	}
	r.buf = append(r.buf[:0], r.buf[len(r.buf)-keep:]...)
	return len(p), nil
}

func (r *redactor) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.buf) > 0 {
		_, _ = r.w.Write(r.buf)
		r.buf = r.buf[:0]
	}
}

func (a *App) secretListCmd() error {
	d, err := a.load()
	if err != nil {
		return err
	}
	agent := secretAgent(ident.Resolve(a.Env))
	n := 0
	for _, s := range secretList(d, a.Now()) {
		if s.Revoked || s.Expired {
			continue
		}
		n++
		until := "until revoked"
		if !s.Expires.IsZero() {
			until = "until " + s.Expires.Local().Format("2006-01-02 15:04")
		}
		may := ""
		switch {
		case s.Host != a.Host:
			may = "on " + s.Host + ": usable only there"
		case agent == "":
		case s.allows(agent) && s.Each:
			may = "yours; each use needs the user's approval"
		case s.allows(agent):
			may = "yours"
		default:
			may = "given to " + s.OwnerName + "; your first use asks the user"
		}
		fmt.Fprintf(a.Stdout, "%s (%s, %s)", s.Name, s.Host, until)
		if may != "" {
			fmt.Fprintf(a.Stdout, ": %s", may)
		}
		fmt.Fprintln(a.Stdout)
	}
	if n == 0 {
		fmt.Fprintln(a.Stdout, "No secrets on the desk.")
	}
	return nil
}

// secretForget deletes a secret of this machine: its agent (or one
// approved to use it) when done with it, or the user.
func (a *App) secretForget(name string) error {
	d, err := a.load()
	if err != nil {
		return err
	}
	s := secretsOf(d)[secretKey(a.Host, name)]
	if s == nil || s.Revoked {
		return fmt.Errorf("no secret %s on %s", name, a.Host)
	}
	from := ident.Resolve(a.Env)
	by := "user"
	if agent := secretAgent(from); agent != "" {
		if !s.allows(agent) {
			return fmt.Errorf("%s is not yours to forget", name)
		}
		by = "agent"
	}
	if err := a.secretStore().Delete(name); err != nil {
		return err
	}
	if err := a.commit([]store.Event{a.secretRevokeEvent(s, from, by)}, "-"); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Forgot %s: deleted from the Keychain on %s.\n", name, a.Host)
	return nil
}

func (a *App) secretRevokeEvent(s *secretState, from ident.From, by string) store.Event {
	e := a.event("secret", secretPath(s.Host), from, "cli", map[string]any{"action": "revoke", "name": s.Name, "host": s.Host, "by": by})
	e.Ref = s.given
	return e
}

// --- the user's side: give, approve or deny, revoke ------------------------

// secretRequestBody is POST api/secret, and its value never leaves this
// handler but for the Keychain (or the peer that keeps it).
type secretRequestBody struct {
	Action string `json:"action"` // give, approve, deny, revoke
	ID     string `json:"id"`     // give, approve, deny: the question
	Value  string `json:"value"`  // give
	TTL    string `json:"ttl"`    // give: a duration; "" or "0" until revoked
	Each   bool   `json:"each"`   // give: ask before each use
	Name   string `json:"name"`   // revoke
	Host   string `json:"host"`   // revoke
}

// apiSecret: POST api/secret from the dashboard. Its own handler, not
// s.write: the generic request body is echoed into errors and logs.
func (s *server) apiSecret(w http.ResponseWriter, r *http.Request) {
	if err := s.sameOrigin(r); err != nil {
		jsonError(w, http.StatusForbidden, err.Error())
		return
	}
	var body secretRequestBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		jsonError(w, http.StatusBadRequest, "bad JSON")
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	app, _, _ := s.userApp()
	var res map[string]string
	var err error
	switch body.Action {
	case "give":
		res, err = app.secretGive(r.Context(), body.ID, body.Value, body.TTL, body.Each)
	case "approve", "deny":
		res, err = app.secretDecide(body.ID, body.Action == "approve")
	case "revoke":
		res, err = app.secretRevoke(r.Context(), body.Host, body.Name)
	default:
		err = usagef("secret action is give, approve, deny or revoke")
	}
	s.writes.Add(1)
	if err != nil {
		code := http.StatusUnprocessableEntity
		var u usageError
		if errors.As(err, &u) {
			code = http.StatusBadRequest
		}
		jsonError(w, code, err.Error())
		return
	}
	writeJSON(w, res)
}

// apiSecrets: GET api/secrets, every machine's secrets (no values).
func (s *server) apiSecrets(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	d, err := app.load()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	list := secretList(d, app.Now())
	if list == nil {
		list = []*secretState{}
	}
	writeJSON(w, map[string]any{"host": app.Host, "secrets": list})
}

// secretAsk is question id, which must ask for a secret.
func (a *App) secretAsk(d *desk.Desk, id string) (store.Event, string, string, error) {
	q, err := d.Resolve(id)
	if err != nil {
		return q, "", "", err
	}
	sm, ok := desk.Meta(q)["secret"].(map[string]any)
	if q.Kind != "ask" || !ok {
		return q, "", "", usagef("%s does not ask for a secret", d.Display(q.ID))
	}
	name, _ := sm["name"].(string)
	host, _ := sm["host"].(string)
	if !secretName.MatchString(name) || host == "" {
		return q, "", "", usagef("%s asks for a secret it does not name", d.Display(q.ID))
	}
	return q, name, host, nil
}

// secretGive answers question id with a secret: the value goes into the
// Keychain of the agent's machine, and the answer and a give event (no
// value) onto the desk.
func (a *App) secretGive(ctx context.Context, id, value, ttl string, each bool) (map[string]string, error) {
	d, err := a.load()
	if err != nil {
		return nil, err
	}
	q, name, host, err := a.secretAsk(d, id)
	if err != nil {
		return nil, err
	}
	if value == "" {
		return nil, usagef("the secret is empty")
	}
	if len(value) > secretMaxValue {
		return nil, usagef("the secret is over %d KiB", secretMaxValue>>10)
	}
	life := time.Duration(0)
	if ttl != "" && ttl != "0" {
		if life, err = time.ParseDuration(ttl); err != nil || life <= 0 || life > secretMaxTTL {
			return nil, usagef("the lifetime is a duration up to a year, such as 168h")
		}
	}
	if host == a.Host {
		err = a.secretStore().Put(name, value)
	} else {
		err = a.secretForward(ctx, host, secretPeerBody{Name: name, Value: value})
	}
	if err != nil {
		return nil, err
	}
	owner := fromOf(q)
	expires, until := "", "until you revoke it"
	if life > 0 {
		t := a.Now().Add(life)
		expires, until = t.UTC().Format(time.RFC3339), "until "+t.Local().Format("Mon 2 Jan 15:04")
	}
	how := ""
	if each {
		how = " The user approves each use, seeing the full command."
	}
	text := fmt.Sprintf("Given: secret `%s` on %s, %s.%s You never see the value; use it with\n\n"+
		"    agent-desk secret run %s --stdin -- COMMAND ...   # or --env VAR\n\n"+
		"`agent-desk secret list` finds it again after compaction.", name, host, until, how, name)
	evs, err := a.answerEvents(d, q, text, "web", "", nil)
	if err != nil {
		return nil, err
	}
	give := a.event("secret", secretPath(host), ident.Resolve(a.Env), "web", map[string]any{
		"action": "give", "name": name, "host": host, "owner": secretAgent(owner), "owner_name": secretAgentName(owner),
		"each": each, "expires": expires, "request": q.ID,
	})
	give.Ref = q.ID
	evs = append(evs, give)
	if err := a.sendAnswer(d, q, evs, "web"); err != nil {
		return nil, err
	}
	return map[string]string{"name": name, "host": host, "expires": expires}, nil
}

// secretDecide approves or denies a request to use a secret.
func (a *App) secretDecide(id string, approve bool) (map[string]string, error) {
	d, err := a.load()
	if err != nil {
		return nil, err
	}
	q, err := d.Resolve(id)
	if err != nil {
		return nil, err
	}
	um, ok := desk.Meta(q)["secret_use"].(map[string]any)
	if q.Kind != "ask" || !ok {
		return nil, usagef("%s is not a request to use a secret", d.Display(q.ID))
	}
	name, _ := um["name"].(string)
	host, _ := um["host"].(string)
	m := map[string]any{"name": name, "host": host, "request": q.ID}
	text := "Denied."
	switch {
	case !approve:
		m["action"] = "deny"
	case um["why"] == "grant":
		m["action"], m["agent"], m["agent_name"] = "grant", um["agent"], um["agent_name"]
		text = fmt.Sprintf("Approved: you may use secret `%s` from now on. Run the same command again.", name)
	default:
		m["action"] = "allow"
		text = "Approved for this command once. Run it again now."
	}
	evs, err := a.answerEvents(d, q, text, "web", "", nil)
	if err != nil {
		return nil, err
	}
	e := a.event("secret", secretPath(host), ident.Resolve(a.Env), "web", m)
	e.Ref = q.ID
	evs = append(evs, e)
	if err := a.sendAnswer(d, q, evs, "web"); err != nil {
		return nil, err
	}
	return map[string]string{"decision": m["action"].(string)}, nil
}

// secretRevoke deletes a secret for the user, on any machine. If that
// machine cannot be reached, the revoke event still stops every use, and
// its desk server deletes the value when the event reaches it.
func (a *App) secretRevoke(ctx context.Context, host, name string) (map[string]string, error) {
	d, err := a.load()
	if err != nil {
		return nil, err
	}
	s := secretsOf(d)[secretKey(host, name)]
	if s == nil || s.Revoked {
		return nil, usagef("no secret %s on %s", name, host)
	}
	out := map[string]string{}
	if host == a.Host {
		err = a.secretStore().Delete(name)
	} else {
		err = a.secretForward(ctx, host, secretPeerBody{Name: name, Remove: true})
		if err != nil {
			out["note"] = fmt.Sprintf("%s could not be reached (%v): no agent can use it now, and %s deletes it once it syncs", host, err, host)
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	return out, a.commit([]store.Event{a.secretRevokeEvent(s, ident.Resolve(a.Env), "user")}, "-")
}

// --- machine to machine ----------------------------------------------------

// secretPeerBody is POST /api/sync/secret: store or delete one value.
type secretPeerBody struct {
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"`
	Remove bool   `json:"remove,omitempty"`
}

// secretForward hands a value (or its deletion) to host's desk server.
func (a *App) secretForward(ctx context.Context, host string, body secretPeerBody) error {
	c, err := a.config()
	if err != nil {
		return err
	}
	u := c.Sync.Peers[host]
	if u == "" {
		return fmt.Errorf("the agent runs on %s, and this desk has no address for it in [sync.peers]: answer on %s's own dashboard", host, host)
	}
	token, err := a.syncToken()
	if err != nil {
		return err
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := a.syncPeerFor(syncTarget{Host: host, URL: u}, token).do(ctx, "POST", "/api/sync/secret", nil, bytes.NewReader(b), "application/json", &out); err != nil {
		return fmt.Errorf("could not reach %s, so nothing was saved: %s", host, hubReason(err))
	}
	if !out.OK {
		return fmt.Errorf("%s did not keep it: %s", host, out.Error)
	}
	return nil
}

// apiSyncSecret: POST /api/sync/secret, a trusted desk handing this one a
// value for its Keychain, or its deletion.
func (s *server) apiSyncSecret(w http.ResponseWriter, r *http.Request) {
	if _, err := s.syncAuth(r); err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	var body secretPeerBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil || !secretName.MatchString(body.Name) {
		jsonError(w, http.StatusBadRequest, "bad secret request")
		return
	}
	app, _, _ := s.userApp()
	var err error
	switch {
	case body.Remove:
		err = app.secretStore().Delete(body.Name)
	case body.Value == "" || len(body.Value) > secretMaxValue:
		err = errors.New("empty or oversized value")
	default:
		err = app.secretStore().Put(body.Name, body.Value)
	}
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// --- expiry ----------------------------------------------------------------

// secretSweep deletes this machine's secrets that expired or were revoked
// (perhaps on another desk) from its Keychain, and marks expiry on the desk.
// done remembers what was deleted already, by give event.
func (a *App) secretSweep(done map[string]bool) error {
	d, err := a.load()
	if err != nil {
		return err
	}
	var evs []store.Event
	for _, s := range secretsOf(d) {
		if s.Host != a.Host || done[s.given] {
			continue
		}
		expired := !s.Revoked && !s.active(a.Now())
		if !s.Revoked && !expired {
			continue
		}
		if err := a.secretStore().Delete(s.Name); err != nil {
			return err
		}
		done[s.given] = true
		if expired {
			evs = append(evs, a.secretRevokeEvent(s, ident.From{}, "expired"))
		}
	}
	if len(evs) == 0 {
		return nil
	}
	return a.commit(evs, "-")
}

func (s *server) sweepSecrets(ctx context.Context, every time.Duration) {
	done := map[string]bool{}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		app, _, _ := s.userApp()
		s.writeMu.Lock()
		err := app.secretSweep(done)
		s.writeMu.Unlock()
		if err != nil {
			fmt.Fprintf(s.logger, "agent-desk: secret sweep: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
