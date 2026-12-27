package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/NightMachinery/agent-desk/internal/desk"
)

// The agents "@@" lists in the dashboard's text boxes, to insert the id of
// one (GET /api/agents): the Paseo agents nobody else started, on every
// machine this desk hears from, each with its workspace and the unfinished
// desk nodes it holds. A node whose agent is not among them (another agent
// started it, or its machine is away) gets a row of its own.
//
// Only a machine's own Paseo daemon knows its agents, so another machine is
// asked for its list the way an action on a stopped agent reaches it
// (stoppedsync.go). Each list is kept: the page gets the last one at once,
// and asks again (wait=1) for those being read.

const (
	agentsFresh = 5 * time.Second // a list younger than this is not read again
	agentsWait  = 8 * time.Second // how long wait=1 holds the answer
	agentsRead  = 20 * time.Second
)

// AgentRow is one agent "@@" can insert.
type AgentRow struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Project   string `json:"project,omitempty"`
	// Folder is where it runs, below the home directory (whose name would
	// match every agent).
	Folder   string `json:"folder,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Host     string `json:"host"`
	// Status is what there is to say about it: running, failed, or its
	// node's "waiting on you" or "active"; empty for an idle agent.
	Status string    `json:"status,omitempty"`
	At     time.Time `json:"at"` // last active
	// Nodes are the unfinished desk nodes it holds, the newest first.
	Nodes []string `json:"nodes,omitempty"`
	// Child: another agent started it. Listed only for the nodes it holds.
	Child bool `json:"child,omitempty"`
}

// agentList is one machine's agents, as last read.
type agentList struct {
	rows []AgentRow
	at   time.Time // zero: never read
	err  string    // why the last read failed
	// reading is closed when the read on its way ends; nil when none is.
	reading chan struct{}
}

type agentsError struct {
	Host    string `json:"host"`
	Message string `json:"message"`
}

type agentsResponse struct {
	Host   string     `json:"host"`
	Agents []AgentRow `json:"agents"`
	// Loading: a list is being read; ask again with wait=1 for it.
	Loading bool          `json:"loading,omitempty"`
	Errors  []agentsError `json:"errors,omitempty"`
}

// paseoAgents lists this machine's Paseo agents that are not archived or
// background ones: those nobody else started, and among the others those in
// holders.
func (a *App) paseoAgents(ctx context.Context, holders map[string]bool) ([]AgentRow, error) {
	var agents []struct {
		ID         string            `json:"id"`
		Name       string            `json:"name"`
		Provider   string            `json:"provider"` // provider/model
		Status     string            `json:"status"`
		Cwd        string            `json:"cwd"`
		UpdatedAt  time.Time         `json:"updatedAt"`
		ArchivedAt *string           `json:"archivedAt"`
		Background bool              `json:"background"`
		Labels     map[string]string `json:"labels"`
		Workspace  string            `json:"workspaceId"`
	}
	var spaces []struct {
		ID      string `json:"workspaceId"`
		Name    string `json:"name"`
		Project string `json:"project"`
	}
	read := func(into any, args ...string) error {
		what := "paseo " + strings.Join(args, " ")
		out, err := a.runExt(ctx, nil, "paseo", args...)
		if err != nil {
			return fmt.Errorf("%s: %v", what, paseoError(out))
		}
		if i := strings.IndexByte(out, '['); i < 0 || json.Unmarshal([]byte(out[i:]), into) != nil {
			return fmt.Errorf("%s: not a list", what)
		}
		return nil
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		// Without the workspaces the agents are listed all the same.
		_ = read(&spaces, "workspace", "ls", "--json")
	}()
	err := read(&agents, "ls", "-g", "--json")
	wg.Wait()
	if err != nil {
		return nil, err
	}
	type space struct{ name, project string }
	byID := map[string]space{}
	for _, w := range spaces {
		byID[w.ID] = space{w.Name, w.Project}
	}
	rows := []AgentRow{}
	for _, x := range agents {
		child := x.Labels["paseo.parent-agent-id"] != ""
		if x.ID == "" || x.ArchivedAt != nil || x.Background || (child && !holders[x.ID]) {
			continue
		}
		r := AgentRow{ID: x.ID, Title: x.Name, Host: a.Host, At: x.UpdatedAt, Child: child,
			Workspace: byID[x.Workspace].name, Project: byID[x.Workspace].project, Folder: belowHome(x.Cwd, a.Env.Home)}
		r.Provider, r.Model, _ = strings.Cut(x.Provider, "/")
		// An agent named after a first prompt without a word in it ("```").
		if !strings.ContainsFunc(r.Title, func(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) }) {
			r.Title = ""
		}
		switch x.Status {
		case "running":
			r.Status = "running"
		case "error":
			r.Status = "failed"
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// belowHome is dir without the home directory; other paths stay whole.
func belowHome(dir, home string) string {
	for _, h := range []string{"~", home} {
		if dir == h {
			return ""
		}
		if rest, ok := strings.CutPrefix(dir, h+"/"); ok && h != "" {
			return rest
		}
	}
	return dir
}

// refreshAgents starts reading host's list unless it is fresh or being
// read. It returns the channel that closes when the read ends, nil when
// there is nothing to wait for.
func (s *server) refreshAgents(host string, read func() ([]AgentRow, error)) <-chan struct{} {
	s.agentsMu.Lock()
	defer s.agentsMu.Unlock()
	if s.agentLists == nil {
		s.agentLists = map[string]*agentList{}
	}
	l := s.agentLists[host]
	if l == nil {
		l = &agentList{}
		s.agentLists[host] = l
	}
	if l.reading != nil {
		return l.reading
	}
	if !l.at.IsZero() && time.Since(l.at) < agentsFresh {
		return nil
	}
	done := make(chan struct{})
	l.reading = done
	go func() {
		rows, err := read()
		s.agentsMu.Lock()
		defer s.agentsMu.Unlock()
		if err != nil {
			l.err = err.Error() // the rows read before stay
		} else {
			l.rows, l.at, l.err = rows, time.Now(), ""
		}
		l.reading = nil
		close(done)
	}()
	return done
}

// refreshOwnAgents reads this machine's own agents (refreshAgents).
func (s *server) refreshOwnAgents(app *App, holders map[string]bool) <-chan struct{} {
	return s.refreshAgents(app.Host, func() ([]AgentRow, error) {
		ctx, cancel := context.WithTimeout(context.Background(), agentsRead)
		defer cancel()
		return app.paseoAgents(ctx, holders)
	})
}

// refreshRemoteAgents asks another machine for its agents (refreshAgents).
func (s *server) refreshRemoteAgents(app *App, host string) <-chan struct{} {
	return s.refreshAgents(host, func() ([]AgentRow, error) {
		note, err := s.actOn(app, stoppedAct{Host: host, Action: "agents"})
		if err != nil {
			return nil, err
		}
		var rows []AgentRow
		if err := json.Unmarshal([]byte(note), &rows); err != nil {
			return nil, fmt.Errorf("%s answered with something else than its agents", host)
		}
		for i := range rows {
			rows[i].Host = host
		}
		return rows, nil
	})
}

// agentsNote answers another machine's "agents": this machine's list, as
// JSON.
func (s *server) agentsNote(app *App) (string, error) {
	stored, _, err := s.snapshot()
	if err != nil {
		return "", err
	}
	d := *stored
	d.Now = app.Now()
	if done := s.refreshOwnAgents(app, holdersOf(d.HeldNodes())); done != nil {
		<-done
	}
	s.agentsMu.Lock()
	defer s.agentsMu.Unlock()
	l := s.agentLists[app.Host]
	if l.err != "" {
		return "", errors.New(l.err)
	}
	b, err := json.Marshal(l.rows)
	return string(b), err
}

func holdersOf(nodes []desk.HeldNode) map[string]bool {
	out := map[string]bool{}
	for _, n := range nodes {
		out[n.Paseo] = true
	}
	return out
}

// joinAgents puts the held nodes to their agents, one row for each agent,
// the most recently active first. live is this machine's agents with a
// Paseo record (desk.Desk.Live).
func joinAgents(agents []AgentRow, nodes []desk.HeldNode, live map[string]string) []AgentRow {
	rows := map[string]*AgentRow{}
	for _, r := range agents {
		if rows[r.ID] == nil {
			r.Nodes = nil
			rows[r.ID] = &r
		}
	}
	for _, n := range nodes {
		r := rows[n.Paseo]
		if r == nil {
			// An idle agent nothing here knows is gone from Paseo.
			if _, ok := live[n.Paseo]; !ok && n.State == desk.Quiet {
				continue
			}
			r = &AgentRow{ID: n.Paseo, Host: n.Host, At: n.Last, Status: n.State}
			if n.State == desk.Quiet {
				r.Status = ""
			}
			rows[n.Paseo] = r
		}
		r.Nodes = append(r.Nodes, n.Path)
		// A working agent's node is active anyway; only what waits on the
		// user adds something.
		if n.State == desk.Waiting && (r.Status == "" || r.Status == desk.Active) {
			r.Status = desk.Waiting
		}
	}
	out := make([]AgentRow, 0, len(rows))
	for _, r := range rows {
		if !r.Child || len(r.Nodes) > 0 {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// apiAgents: GET /api/agents[?wait=1] (see the top of the file). It waits
// for this machine's own list when there is none yet.
func (s *server) apiAgents(w http.ResponseWriter, r *http.Request) {
	d, _ := s.load(w)
	if d == nil {
		return
	}
	app, _, _ := s.userApp()
	nodes := d.HeldNodes()
	own := s.refreshOwnAgents(app, holdersOf(nodes))
	reads := []<-chan struct{}{own}
	awake := map[string]bool{app.Host: true}
	for _, l := range s.remoteLists() {
		awake[l.Host] = true
		reads = append(reads, s.refreshRemoteAgents(app, l.Host))
	}
	s.agentsMu.Lock()
	first := s.agentLists[app.Host].at.IsZero()
	s.agentsMu.Unlock()
	if r.URL.Query().Get("wait") == "" {
		reads = nil
		if first {
			reads = append(reads, own)
		}
	}
	timeout := time.NewTimer(agentsWait)
	defer timeout.Stop()
	for _, done := range reads {
		if done == nil {
			continue
		}
		select {
		case <-done:
			continue
		case <-timeout.C:
		case <-r.Context().Done():
			return
		}
		break
	}

	res := agentsResponse{Host: app.Host}
	var agents []AgentRow
	s.agentsMu.Lock()
	hosts := make([]string, 0, len(s.agentLists))
	for h := range s.agentLists {
		hosts = append(hosts, h)
	}
	// This machine first: it knows its own agents best.
	sort.Slice(hosts, func(i, j int) bool {
		if (hosts[i] == app.Host) != (hosts[j] == app.Host) {
			return hosts[i] == app.Host
		}
		return hosts[i] < hosts[j]
	})
	for _, h := range hosts {
		l := s.agentLists[h]
		agents = append(agents, l.rows...) // a machine now away: as last read
		res.Loading = res.Loading || l.reading != nil
		if l.err != "" && awake[h] {
			res.Errors = append(res.Errors, agentsError{Host: h, Message: l.err})
		}
	}
	s.agentsMu.Unlock()
	res.Agents = joinAgents(agents, nodes, d.Live)
	writeJSON(w, res)
}
