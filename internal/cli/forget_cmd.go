package cli

// The forget command, its queue, and who may run it.
//
// A session cannot be erased while it runs: its harness keeps appending to
// its transcript, the reply to /nohistory included. So a forget of a
// session that is still running is queued (<store>/forget-queue/), and the
// server's forget loop carries it out once every agent it covers has
// stopped: a Paseo agent when its turn has ended (deleting it then stops its
// process), a Claude Code session when its process is gone, a Codex session
// when its transcript has been quiet for a few minutes.
//
// The user may forget any session. An agent may forget only itself (with
// the agents it started), and only into the bin: --perma from an agent
// needs the user's own /nohistory --perma as the last message they typed in
// its transcript.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/ids"
)

// forgetRequest is a queued forget.
type forgetRequest struct {
	Root  forgetAgent `json:"root"`
	Perma bool        `json:"perma,omitempty"`
	At    string      `json:"at"`
}

// forgetQuiet is how long a session with no other sign of life must leave
// its transcript untouched to count as stopped.
const forgetQuiet = 3 * time.Minute

// forgetGiveUp drops a queued forget whose session never stops.
const forgetGiveUp = 7 * 24 * time.Hour

func (a *App) forgetQueueDir() string { return filepath.Join(a.Home, "forget-queue") }

func (a *App) cmdForget(args []string) error {
	o, err := parse(args, []string{"perma", "dry-run", "json", "now"}, nil, 0, 1)
	if err != nil {
		return err
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	from := ident.Resolve(a.Env)
	var root forgetAgent
	switch {
	case len(o.pos) == 1:
		root, err = a.forgetTarget(d, o.pos[0])
		if err != nil {
			return err
		}
	case from.Session != "" || from.Paseo != "":
		root = forgetAgent{Session: from.Session, Paseo: from.Paseo, Agent: from.Agent, Seat: from.Seat, Transcript: from.Transcript}
	default:
		return usagef("forget takes a session or Paseo id; run in a session, it forgets that session")
	}
	self := from.Agent != "" && (root.Session != "" && root.Session == from.Session || root.Paseo != "" && root.Paseo == from.Paseo)
	if from.Agent != "" && !self {
		return errors.New("an agent may forget only its own session (and the agents it started); ask the user to run agent-desk forget for another")
	}
	agents := a.forgetAgents(d, root)
	if len(agents) == 0 {
		return fmt.Errorf("found no session %s", firstNonEmpty(root.Session, root.Paseo))
	}
	if from.Agent != "" && o.bools["perma"] && !userAskedPerma(agents[0]) {
		return errors.New("an agent may forget itself only into the bin: --perma needs your user's own /nohistory --perma as the last message they typed. " +
			"Run it without --perma; the bin erases it after bin.days, and the user can erase it sooner")
	}
	p := a.planForget(d, agents)
	if o.bools["dry-run"] {
		if o.bools["json"] {
			return json.NewEncoder(a.Stdout).Encode(p)
		}
		fmt.Fprint(a.Stdout, p.report(a.binDays(d), o.bools["perma"]))
		return nil
	}
	alive := a.forgetAlive(agents)
	if self || (alive != "" && !o.bools["now"]) {
		req := forgetRequest{Root: agents[0], Perma: o.bools["perma"], At: a.Now().Format(time.RFC3339)}
		if err := a.queueForget(req); err != nil {
			return err
		}
		why := "this session is still running"
		if !self {
			why = alive + " is still running"
		}
		fmt.Fprintf(a.Stdout, "Queued: %s. Once it stops, the desk erases %d agent(s), %d desk event(s), %d file(s) and lines in %d log(s)%s.\n"+
			"Write nothing more to the desk from it: anything written before it stops goes too.\n",
			why, len(agents), p.EventN, len(p.Files)+len(p.Runs), len(p.Logs), binNote(a.binDays(d), o.bools["perma"]))
		return nil
	}
	tomb, err := a.runForget(context.Background(), p, o.bools["perma"])
	if tomb != "" {
		fmt.Fprintf(a.Stdout, "Forgot %d agent(s): %d desk event(s), %d file(s), lines in %d log(s)%s.\n",
			len(agents), p.EventN, len(p.Files)+len(p.Runs), len(p.Logs), binNote(a.binDays(d), o.bools["perma"]))
		if !o.bools["perma"] {
			fmt.Fprintf(a.Stdout, "agent-desk bin restore %s brings it back.\n", d.Display(tomb))
		}
	}
	return err
}

func binNote(days int, perma bool) string {
	if perma {
		return ", for good"
	}
	return fmt.Sprintf(", into the bin for %d day(s)", days)
}

// report is a dry run's account of the plan.
func (p forgetPlan) report(days int, perma bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Would forget%s:\n", binNote(days, perma))
	for _, x := range p.Agents {
		fmt.Fprintf(&b, "  agent %s session %s paseo %s %s\n", firstNonEmpty(x.Agent, "?"), firstNonEmpty(x.Session, "-"), firstNonEmpty(x.Paseo, "-"), x.Title)
	}
	fmt.Fprintf(&b, "  %d desk event(s) at or from %d node(s): %s\n", p.EventN, len(p.Nodes), strings.Join(p.Nodes, ", "))
	list := func(name string, xs []string) {
		if len(xs) > 0 {
			fmt.Fprintf(&b, "  %s:\n", name)
			for _, x := range xs {
				fmt.Fprintf(&b, "    %s\n", x)
			}
		}
	}
	list("files", p.Files)
	list("run folders", p.Runs)
	list("run folders kept", p.Kept)
	list("logs rewritten without its lines", p.Logs)
	list("desk state without its entries", p.State)
	list("out of reach", p.Left)
	return b.String()
}

// forgetTarget resolves a session or Paseo id (or the first 8 characters of
// one) to an agent.
func (a *App) forgetTarget(d *desk.Desk, id string) (forgetAgent, error) {
	id = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(id), "paseo:"), "session:")
	if len(id) < 8 {
		return forgetAgent{}, usagef("give at least 8 characters of a session or Paseo id")
	}
	// One agent may turn up by its Paseo id, its session id or both: merge
	// what shares either.
	var found []forgetAgent
	note := func(x forgetAgent) {
		for i, y := range found {
			if x.Paseo != "" && x.Paseo == y.Paseo || x.Session != "" && x.Session == y.Session {
				found[i].Paseo = firstNonEmpty(y.Paseo, x.Paseo)
				found[i].Session = firstNonEmpty(y.Session, x.Session)
				found[i].Agent = firstNonEmpty(y.Agent, x.Agent)
				return
			}
		}
		found = append(found, x)
	}
	for _, r := range readPaseoFiles(a.paseoHome()) {
		switch {
		case strings.HasPrefix(r.ID, id):
			note(forgetAgent{Paseo: r.ID})
		case strings.HasPrefix(r.Persistence.NativeHandle, id):
			note(forgetAgent{Paseo: r.ID, Session: r.Persistence.NativeHandle})
		}
	}
	for _, e := range d.Events {
		f := fromOf(e)
		switch {
		case f.Paseo != "" && strings.HasPrefix(f.Paseo, id):
			note(forgetAgent{Paseo: f.Paseo})
		case f.Session != "" && strings.HasPrefix(f.Session, id):
			note(forgetAgent{Session: f.Session, Paseo: f.Paseo})
		}
	}
	if len(found) == 0 {
		// A session the desk never saw: look for its transcript.
		for _, pat := range []string{".claude*/projects/*/" + id + "*.jsonl", ".codex*/sessions/*/*/*/rollout-*" + id + "*.jsonl"} {
			if m, _ := filepath.Glob(filepath.Join(a.Env.Home, pat)); len(m) == 1 {
				s := strings.TrimSuffix(filepath.Base(m[0]), ".jsonl")
				kind := "claude"
				if strings.HasPrefix(s, "rollout-") {
					kind, s = "codex", s[len(s)-36:]
				}
				note(forgetAgent{Session: s, Agent: kind})
			}
		}
	}
	switch len(found) {
	case 0:
		return forgetAgent{}, fmt.Errorf("no session or Paseo agent %s here", id)
	case 1:
		return found[0], nil
	}
	return forgetAgent{}, fmt.Errorf("%s names %d agents; give more of the id", id, len(found))
}

// forgetAlive names the first of agents still running, or "".
func (a *App) forgetAlive(agents []forgetAgent) string {
	statuses := ident.PaseoStatuses(a.paseoHome())
	for _, x := range agents {
		name := firstNonEmpty(x.Title, shortID(firstNonEmpty(x.Paseo, x.Session)))
		if x.Paseo != "" {
			if st, ok := statuses[x.Paseo]; ok {
				if st == "running" || st == "initializing" {
					return name
				}
				continue // idle: deleting it stops it
			}
		}
		if x.Session == "" {
			continue
		}
		if x.Agent == "claude" || x.Agent == "" {
			if claudeRunning(a.Env.Home, x.Session) {
				return name
			}
			continue
		}
		if x.Agent == "agy" {
			for _, app := range agyApps(a.Env.Home) {
				if fi, err := os.Stat(filepath.Join(app.Dir, "conversations", x.Session+".db")); err == nil && a.Now().Sub(fi.ModTime()) < forgetQuiet {
					return name
				}
			}
		}
		if t := x.Transcript; t != "" {
			if fi, err := os.Stat(t); err == nil && a.Now().Sub(fi.ModTime()) < forgetQuiet {
				return name
			}
		}
	}
	return ""
}

// claudeRunning reports whether a Claude Code process runs session: its
// sessions/<pid>.json names it and the process is alive.
func claudeRunning(home, session string) bool {
	files, _ := filepath.Glob(filepath.Join(home, ".claude*", "sessions", "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || !strings.Contains(string(b), session) {
			continue
		}
		var m struct {
			PID       int    `json:"pid"`
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(b, &m) != nil || m.SessionID != session || m.PID <= 0 {
			continue
		}
		if syscall.Kill(m.PID, 0) == nil || errors.Is(syscall.Kill(m.PID, 0), syscall.EPERM) {
			return true
		}
	}
	return false
}

// userAskedPerma reports whether the last message the user typed in x's
// transcript invokes /nohistory with --perma. An agent cannot write that
// message itself.
func userAskedPerma(x forgetAgent) bool {
	t := x.Transcript
	if t == "" {
		return false
	}
	f, err := os.Open(t)
	if err != nil {
		return false
	}
	defer f.Close()
	last := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Text()
		if typedByUser(line) {
			last = line
		}
	}
	return strings.Contains(last, "nohistory") && strings.Contains(last, "--perma")
}

// typedByUser reports whether a transcript line (Claude Code or Codex) is a
// message the user typed: not a tool result, an injected skill body or a
// harness notice.
func typedByUser(line string) bool {
	var m struct {
		Type    string `json:"type"`
		IsMeta  bool   `json:"isMeta"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Payload struct {
			Type string `json:"type"`
			Role string `json:"role"`
		} `json:"payload"`
	}
	if json.Unmarshal([]byte(line), &m) != nil {
		return false
	}
	switch {
	case m.Type == "user": // Claude Code
		c := string(m.Message.Content)
		return !m.IsMeta && !strings.Contains(c, `"tool_result"`) && !strings.Contains(c, "<system-reminder>") &&
			!strings.Contains(c, "<task-notification>")
	case m.Type == "event_msg": // Codex
		return m.Payload.Type == "user_message"
	}
	return false
}

func (a *App) queueForget(req forgetRequest) error {
	dir := a.forgetQueueDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	name := filepath.Join(dir, ids.New(a.Now())+".json")
	return os.WriteFile(name, b, 0o600)
}

// runForgetQueue carries out the queued forgets whose agents have all
// stopped. It returns a line per forget done, naming nothing of it.
func (a *App) runForgetQueue(ctx context.Context) []string {
	files, _ := filepath.Glob(filepath.Join(a.forgetQueueDir(), "*.json"))
	if len(files) == 0 {
		return nil
	}
	d, err := a.load()
	if err != nil {
		return []string{"forget queue: " + err.Error()}
	}
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		var req forgetRequest
		if err != nil || json.Unmarshal(b, &req) != nil {
			_ = os.Remove(f)
			continue
		}
		agents := a.forgetAgents(d, req.Root)
		if at, err := time.Parse(time.RFC3339, req.At); err == nil && a.Now().Sub(at) > forgetGiveUp {
			_ = os.Remove(f)
			out = append(out, "forget queue: dropped a forget whose session ran on for "+strconv.Itoa(int(forgetGiveUp.Hours()/24))+" days")
			continue
		}
		if a.forgetAlive(agents) != "" {
			continue
		}
		// Its transcript must have been quiet a moment too: the turn that
		// queued it has just ended.
		if t := agents[0].Transcript; t != "" {
			if fi, err := os.Stat(t); err == nil && a.Now().Sub(fi.ModTime()) < 20*time.Second {
				continue
			}
		}
		p := a.planForget(d, agents)
		tomb, err := a.runForget(ctx, p, req.Perma)
		_ = os.Remove(f)
		switch {
		case err != nil:
			out = append(out, "forget: "+err.Error())
		default:
			out = append(out, "forgot a session into "+tomb)
		}
		if d2, err := a.load(); err == nil {
			d = d2
		}
	}
	return out
}

// forgetLoop runs the forget queue every minute.
func (s *server) forgetLoop(stop <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		for _, line := range s.a.runForgetQueue(context.Background()) {
			fmt.Fprintf(s.logger, "agent-desk: %s\n", line)
		}
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}
