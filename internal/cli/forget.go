package cli

// agent-desk forget (the /nohistory skill): erase a session, and every agent
// it started, from the desk, Paseo, its harness's history and the logs that
// name it.
//
// What a forget takes from this machine waits in the forget bin,
// <store>/forgotten/<tomb id>/, beside the desk's own bin: files and folders
// as they were, the lines it cut from shared logs, and the entries it cut
// from the desk's JSON state. The desk events go to the desk's bin under a
// forget tomb (internal/store/bin.go), which names them only by hashed ids.
// Both are erased bin.days after the forget, or at once with --perma, and
// both come back with `bin restore`.
//
// The planner (forgetPlan) is pure reading; forgetRun carries a plan out.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/ids"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// forgetAgent is one agent a forget erases.
type forgetAgent struct {
	Agent      string `json:"agent,omitempty"` // claude, codex, agy, opencode
	Session    string `json:"session,omitempty"`
	Paseo      string `json:"paseo,omitempty"`
	Seat       string `json:"seat,omitempty"` // its config home, when not the default
	Title      string `json:"title,omitempty"`
	Cwd        string `json:"cwd,omitempty"`
	Transcript string `json:"transcript,omitempty"`
	Record     string `json:"record,omitempty"` // its Paseo record file
	Provider   string `json:"provider,omitempty"`
	Parent     string `json:"parent,omitempty"` // the forgotten agent that started it
}

// key is how the set tells agents apart.
func (f forgetAgent) key() string {
	if f.Paseo != "" {
		return "paseo:" + f.Paseo
	}
	return "session:" + f.Session
}

// forgetPlan is everything a forget takes.
type forgetPlan struct {
	Agents []forgetAgent `json:"agents"`
	Events []string      `json:"-"` // desk event ids
	Nodes  []string      `json:"nodes"`
	Files  []string      `json:"files"`  // moved into the bin whole
	Logs   []string      `json:"logs"`   // shared files rewritten without its lines
	State  []string      `json:"state"`  // the desk's JSON state, without its entries
	Runs   []string      `json:"runs"`   // long-run-handoff run folders
	Kept   []string      `json:"kept"`   // run folders kept, and why
	Codex  []forgetAgent `json:"-"`      // sessions codex delete erases
	Agy    []agyForget   `json:"-"`      // conversations agy conversations clean erases
	Left   []string      `json:"left"`   // what it cannot reach
	EventN int           `json:"events"` // len(Events)
	// needles are the strings whose lines and entries go: the agents'
	// session and Paseo ids.
	needles []string
}

// paseoFile is a stored Paseo agent record with where it is, archived ones
// included.
type paseoFile struct {
	ident.PaseoAgent
	File string
}

func readPaseoFiles(home string) []paseoFile {
	var out []paseoFile
	for _, pat := range []string{filepath.Join(home, "agents", "*.json"), filepath.Join(home, "agents", "*", "*.json")} {
		files, _ := filepath.Glob(pat)
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			var r paseoFile
			if json.Unmarshal(b, &r.PaseoAgent) != nil || r.ID == "" {
				continue
			}
			r.File = f
			out = append(out, r)
		}
	}
	return out
}

// agentKind maps a Paseo provider id (claude-work, codex, agy-acp) to the
// harness it runs.
func agentKind(provider string) string {
	for _, k := range []string{"codex", "claude", "agy", "opencode"} {
		if strings.Contains(provider, k) {
			return k
		}
	}
	return provider
}

// agyApp is one agy app data folder (conversations, brain, history) and the
// config folder it belongs to: ~/.gemini/antigravity-cli, or an account's
// under ~/.agy-accounts/<name>.
type agyApp struct {
	Dir    string // the app data folder
	Gemini string // its --gemini_dir, "" for the default ~/.gemini
}

func (g agyApp) flags() []string {
	if g.Gemini == "" {
		return nil
	}
	return []string{"--gemini_dir=" + g.Gemini, "--app_data_dir=" + filepath.Base(g.Dir)}
}

// agyForget is the agy conversations of one forgotten agy session in one
// app data folder: its own and its subagents'.
type agyForget struct {
	App   agyApp
	IDs   []string
	Files []string
}

// agyApps lists the agy app data folders on this machine, each once (the
// Paseo driver's folder links to the default one).
func agyApps(home string) []agyApp {
	var out []agyApp
	seen := map[string]bool{}
	cands := []string{filepath.Join(home, ".gemini")}
	more, _ := filepath.Glob(filepath.Join(home, ".agy-*", "*"))
	cands = append(cands, more...)
	for _, g := range cands {
		dir := filepath.Join(g, "antigravity-cli")
		real, err := filepath.EvalSymlinks(dir)
		if err != nil || seen[real] {
			continue
		}
		if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
			continue
		}
		seen[real] = true
		app := agyApp{Dir: dir}
		if g != filepath.Join(home, ".gemini") {
			app.Gemini = g
		}
		out = append(out, app)
	}
	return out
}

// agyConversations is conversation id and the subagent conversations it
// started, at any depth, from agy's summary index. Without the index, just
// id.
func agyConversations(dir, id string) []string {
	out := []string{id}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "conversation_summaries.db")+"?mode=ro")
	if err != nil {
		return out
	}
	defer db.Close()
	for i := 0; i < len(out) && i < 1000; i++ {
		rows, err := db.Query("SELECT conversation_id FROM conversation_summaries WHERE parent_conversation_id = ?", out[i])
		if err != nil {
			return out
		}
		for rows.Next() {
			var c string
			if rows.Scan(&c) == nil && c != "" && !contains(out, c) {
				out = append(out, c)
			}
		}
		rows.Close()
	}
	return out
}

// agyBinary is agy itself, not the shell's wrapper of the same name.
func agyBinary(home string) string {
	if b := filepath.Join(home, ".local", "bin", "agy"); isFile(b) {
		return b
	}
	return "agy"
}

// forgetAgents is root and every agent it started, at any depth: Paseo
// children by their parent label, and sessions the desk saw name a
// forgotten Paseo agent as their parent.
func (a *App) forgetAgents(d *desk.Desk, root forgetAgent) []forgetAgent {
	recs := readPaseoFiles(a.paseoHome())
	byPaseo := map[string]paseoFile{}
	bySession := map[string]paseoFile{}
	for _, r := range recs {
		byPaseo[r.ID] = r
		if r.Persistence.NativeHandle != "" {
			bySession[r.Persistence.NativeHandle] = r
		}
	}
	// What the desk saw of each session: the latest from it filed.
	froms := map[string]ident.From{}
	for _, e := range d.Events {
		if f := fromOf(e); f.Session != "" {
			froms[f.Session] = f
		}
	}
	fill := func(x forgetAgent) forgetAgent {
		if x.Session == "" && x.Paseo != "" {
			x.Session = byPaseo[x.Paseo].Persistence.NativeHandle
		}
		if x.Paseo == "" && x.Session != "" {
			if r, ok := bySession[x.Session]; ok {
				x.Paseo = r.ID
			} else {
				x.Paseo = froms[x.Session].Paseo
			}
		}
		if f, ok := froms[x.Session]; ok {
			x.Agent = firstNonEmpty(x.Agent, f.Agent)
			x.Seat = firstNonEmpty(x.Seat, f.Seat)
			x.Transcript = firstNonEmpty(x.Transcript, f.Transcript)
			x.Cwd = firstNonEmpty(x.Cwd, f.Cwd)
			x.Title = firstNonEmpty(x.Title, f.Title)
		}
		if r, ok := byPaseo[x.Paseo]; ok {
			x.Record, x.Provider = r.File, r.Provider
			x.Agent = firstNonEmpty(x.Agent, agentKind(r.Provider))
			x.Cwd = firstNonEmpty(x.Cwd, r.Cwd)
			x.Title = firstNonEmpty(x.Title, r.Title)
		}
		return x
	}
	seen := map[string]bool{}
	var out []forgetAgent
	queue := []forgetAgent{fill(root)}
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		if x.Session == "" && x.Paseo == "" || seen[x.key()] {
			continue
		}
		seen[x.key()] = true
		if x.Session != "" {
			seen["session:"+x.Session] = true
		}
		out = append(out, x)
		if x.Paseo == "" {
			continue
		}
		for _, r := range recs {
			if r.Parent() == x.Paseo {
				queue = append(queue, fill(forgetAgent{Paseo: r.ID, Parent: x.key()}))
			}
		}
		for s, f := range froms {
			if f.Parent == "paseo:"+x.Paseo && !seen["session:"+s] {
				queue = append(queue, fill(forgetAgent{Session: s, Parent: x.key()}))
			}
		}
	}
	return out
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// planForget works out what forgetting agents takes. It reads only.
func (a *App) planForget(d *desk.Desk, agents []forgetAgent) forgetPlan {
	p := forgetPlan{Agents: agents}
	sessions, paseos := map[string]bool{}, map[string]bool{}
	for _, x := range agents {
		if x.Session != "" {
			sessions[x.Session] = true
			p.needles = append(p.needles, x.Session)
		}
		if x.Paseo != "" {
			paseos[x.Paseo] = true
			p.needles = append(p.needles, x.Paseo)
		}
	}
	ours := func(f ident.From) bool { return sessions[f.Session] || paseos[f.Paseo] }

	// Desk events: those its agents filed, and everything at the nodes only
	// they held (your messages to them, slots, tasks), not at a node nested
	// under one that someone else holds.
	joins := map[string]bool{} // node -> held only by its agents
	for _, e := range d.Events {
		if e.Kind != "join" {
			continue
		}
		mine := ours(fromOf(e))
		if prev, ok := joins[e.Path]; ok {
			joins[e.Path] = prev && mine
		} else {
			joins[e.Path] = mine
		}
	}
	nodeOf := func(path string) string {
		best := ""
		for n := range joins {
			if desk.Under(path, n) && len(n) > len(best) {
				best = n
			}
		}
		return best
	}
	for n, mine := range joins {
		if mine {
			p.Nodes = append(p.Nodes, n)
		}
	}
	sort.Strings(p.Nodes)
	for _, e := range d.Events {
		if e.Kind == "bin" {
			continue
		}
		if ours(fromOf(e)) {
			p.Events = append(p.Events, e.ID)
			continue
		}
		if n := nodeOf(e.Path); n != "" && joins[n] {
			p.Events = append(p.Events, e.ID)
		}
	}
	p.EventN = len(p.Events)

	home := a.Env.Home
	add := func(paths ...string) {
		for _, f := range paths {
			if _, err := os.Lstat(f); err == nil && !contains(p.Files, f) {
				p.Files = append(p.Files, f)
			}
		}
	}
	glob := func(pat string) []string {
		out, _ := filepath.Glob(pat)
		return out
	}
	homes := func(seat, base string) []string {
		var out []string
		if seat != "" {
			out = append(out, seat)
		}
		for _, h := range glob(filepath.Join(home, base+"*")) {
			if fi, err := os.Stat(h); err == nil && fi.IsDir() && !contains(out, h) {
				out = append(out, h)
			}
		}
		return out
	}
	logs := map[string]bool{}
	agySeen := map[string]bool{}
	for _, x := range agents {
		s := x.Session
		switch {
		case s == "":
		case x.Agent == "codex":
			for _, h := range homes(x.Seat, ".codex") {
				rollouts := append(glob(filepath.Join(h, "sessions", "*", "*", "*", "rollout-*"+s+".jsonl")),
					glob(filepath.Join(h, "archived_sessions", "rollout-*"+s+".jsonl"))...)
				add(rollouts...)
				if len(rollouts) > 0 {
					y := x
					y.Seat = h
					p.Codex = append(p.Codex, y)
				}
				logs[filepath.Join(h, "history.jsonl")] = true
				logs[filepath.Join(h, "session_index.jsonl")] = true
			}
		case x.Agent == "agy":
			// Accounts share the conversation, brain and annotation folders
			// through links, but each keeps its own index: list each file
			// once, and clean in every account that sees the conversation.
			apps := agyApps(home)
			var convs []string
			for _, app := range apps {
				for _, c := range agyConversations(app.Dir, s) {
					if !contains(convs, c) {
						convs = append(convs, c)
					}
				}
			}
			for _, c := range convs {
				if c != s && !contains(p.needles, c) {
					p.needles = append(p.needles, c)
				}
			}
			for _, app := range apps {
				var files []string
				found := false
				for _, c := range convs {
					db := filepath.Join(app.Dir, "conversations", c+".db")
					for _, f := range []string{db, db + "-wal", db + "-shm",
						filepath.Join(app.Dir, "brain", c), filepath.Join(app.Dir, "annotations", c+".pbtxt")} {
						if _, err := os.Lstat(f); err != nil {
							continue
						}
						found = true
						real := f
						if d, err := filepath.EvalSymlinks(filepath.Dir(f)); err == nil {
							real = filepath.Join(d, filepath.Base(f))
						}
						if !agySeen[real] {
							agySeen[real] = true
							files = append(files, f)
						}
					}
				}
				if found {
					add(files...)
					p.Agy = append(p.Agy, agyForget{App: app, IDs: convs, Files: files})
				}
				logs[filepath.Join(app.Dir, "history.jsonl")] = true
				for _, f := range glob(filepath.Join(app.Dir, "log", "*.log")) {
					logs[f] = true
				}
			}
		case x.Agent == "claude" || x.Agent == "":
			for _, h := range homes(x.Seat, ".claude") {
				add(glob(filepath.Join(h, "projects", "*", s+".jsonl"))...)
				add(glob(filepath.Join(h, "projects", "*", s))...)
				add(filepath.Join(h, "file-history", s), filepath.Join(h, "session-env", s), filepath.Join(h, "debug", s+".txt"))
				add(glob(filepath.Join(h, "todos", s+"*"))...)
				logs[filepath.Join(h, "history.jsonl")] = true
			}
		default:
			p.Left = append(p.Left, fmt.Sprintf("%s session %s: agent-desk does not know where %s keeps its history", x.Agent, s, x.Agent))
		}
		if x.Transcript != "" {
			add(x.Transcript)
		}
		if x.Paseo != "" {
			add(glob(filepath.Join(a.agentSessionsDir(), "auto-continue-paseo", "*-"+x.Paseo+".json"))...)
			add(glob(filepath.Join(a.Home, "care", "*", x.Paseo+".md"))...)
		}
	}
	a.addCodexWorkers(&p, add)

	// Files that belong to one agent each, among many: Paseo's creation and
	// request records, the agent-sessions hooks' per-pane state.
	for _, pat := range []string{
		filepath.Join(a.paseoHome(), "agent-requests", "*.json"),
		filepath.Join(a.paseoHome(), "creations", "*.json"),
		filepath.Join(a.agentSessionsDir(), "hooks", "*.json"),
	} {
		for _, f := range glob(pat) {
			if fileMentions(f, p.needles) {
				add(f)
			}
		}
	}
	// Shared logs that name it.
	for _, f := range []string{"deliver.log", "hooks.log", filepath.Join("push", "log")} {
		logs[filepath.Join(a.Home, f)] = true
	}
	for _, f := range glob(filepath.Join(a.paseoHome(), "*.log")) {
		logs[f] = true
	}
	logs[filepath.Join(a.paseoHome(), "daemon.log.txt")] = true
	logs[filepath.Join(a.stateHome(), "agent-quotas", "daemon.log")] = true
	for f := range logs {
		if fileMentions(f, p.needles) {
			p.Logs = append(p.Logs, f)
		}
	}
	sort.Strings(p.Logs)
	state := []string{}
	for _, f := range []string{"caretakers.json", "quota-dismissed.json", "dismiss-failures.json"} {
		state = append(state, filepath.Join(a.Home, f))
	}
	// Claude Code plugins keep queued rows naming sessions.
	state = append(state, glob(filepath.Join(home, ".claude*", "plugins", "store", "*.json"))...)
	for _, f := range state {
		if fileMentions(f, p.needles) {
			p.State = append(p.State, f)
		}
	}

	// long-run-handoff run folders of the runs it held nodes in, unless
	// another agent still works in the run.
	runs := map[string]bool{}
	for _, n := range p.Nodes {
		proj, run, _ := desk.Split(n)
		if proj != "" && run != "" && run != "adhoc" {
			runs[proj+"/"+run] = true
		}
	}
	recs := readPaseoFiles(a.paseoHome())
	for r := range runs {
		dir := filepath.Join(home, ".agents", "runs", filepath.FromSlash(r))
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			continue
		}
		why := ""
		for n, mine := range joins {
			if mine || !desk.Under(n, r) {
				continue
			}
			if holder, ok := nodeHolder(d, n); ok && !nodeFinished(d, n, holder.ID) {
				why = "another agent holds " + n
				break
			}
		}
		for _, rec := range recs {
			if why == "" && rec.ArchivedAt == nil && !paseos[rec.ID] && rec.Cwd != "" && (rec.Cwd == dir || strings.HasPrefix(rec.Cwd, dir+"/")) {
				why = "Paseo agent " + shortID(rec.ID) + " works in it"
			}
		}
		if why != "" {
			p.Kept = append(p.Kept, dir+" ("+why+")")
		} else {
			p.Runs = append(p.Runs, dir)
		}
	}
	sort.Strings(p.Runs)
	sort.Strings(p.Kept)
	sort.Strings(p.Files)
	p.Left = append(p.Left,
		"copies the model providers keep on their servers",
		"commits, pushes and files it edited, and memory files",
		"backups (Time Machine) and the other Mac's own files for this session, if it ran there")
	return p
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func fileMentions(path string, needles []string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, n := range needles {
		if n != "" && strings.Contains(string(b), n) {
			return true
		}
	}
	return false
}

func (a *App) stateHome() string {
	if h := a.Env.Getenv("XDG_STATE_HOME"); h != "" {
		return h
	}
	return filepath.Join(a.Env.Home, ".local", "state")
}

func (a *App) agentSessionsDir() string { return filepath.Join(a.stateHome(), "agent-sessions") }

// forgetDir is the forget bin's folder for a forget.
func (a *App) forgetDir(tomb string) string { return filepath.Join(a.Home, "forgotten", tomb) }

// forgetManifest is what a forget put in its bin folder.
type forgetManifest struct {
	Tomb    string        `json:"tomb"`
	At      string        `json:"at"`
	Agents  []forgetAgent `json:"agents"`
	Entries []forgetEntry `json:"entries"`
}

// forgetEntry is one thing a forget took: a file or folder (moved whole),
// the lines cut from a log, or the entries cut from JSON state.
type forgetEntry struct {
	Kind string `json:"kind"` // file, lines, json
	From string `json:"from"`
	To   string `json:"to"` // under the bin folder
}

// addCodexWorkers adds the sessions Codex started for those in p.Codex, at
// any depth (its subagents and approval reviewers): Codex deletes them with
// the session above them, so the bin must have them first.
func (a *App) addCodexWorkers(p *forgetPlan, add func(...string)) {
	if len(p.Codex) == 0 {
		return
	}
	items, err := a.sweepCodex()
	if err != nil {
		p.Left = append(p.Left, "sessions Codex started for these: "+err.Error())
		return
	}
	want, seats := map[string]bool{}, []string{}
	for _, x := range p.Codex {
		want[x.Session] = true
		if !contains(seats, x.Seat) {
			seats = append(seats, x.Seat)
		}
	}
	for grew := true; grew; {
		grew = false
		for _, x := range items {
			// A fork is the user's own session, not a worker.
			if want[x.ID] || !x.Worker || !(want[x.Parent] || want[x.Root]) {
				continue
			}
			want[x.ID], grew = true, true
			add(x.Files...)
			p.needles = append(p.needles, x.ID)
			for _, h := range seats {
				p.Codex = append(p.Codex, forgetAgent{Agent: "codex", Session: x.ID, Seat: h})
			}
		}
	}
}

// runForget carries out p: everything but the desk events goes to the
// forget bin, then the forget tomb takes the desk events. It returns the
// tomb's id.
func (a *App) runForget(ctx context.Context, p forgetPlan, perma bool) (string, error) {
	t, ts := a.ts()
	tomb := ids.New(t)
	dir := a.forgetDir(tomb)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	m := forgetManifest{Tomb: tomb, At: ts, Agents: p.Agents}
	var errs []string
	n := 0
	next := func(kind string) string {
		n++
		return fmt.Sprintf("%s-%03d", kind, n)
	}
	// Paseo agents first, so nothing runs on in them: keep a copy of the
	// record, then let Paseo delete the agent and its timeline.
	for _, x := range p.Agents {
		if x.Paseo == "" || x.Record == "" {
			continue
		}
		if b, err := os.ReadFile(x.Record); err == nil {
			to := next("record")
			if err := os.WriteFile(filepath.Join(dir, to), b, 0o600); err == nil {
				m.Entries = append(m.Entries, forgetEntry{Kind: "record", From: x.Record, To: to})
			}
		}
		if out, err := a.runExt(ctx, nil, "paseo", "agent", "delete", x.Paseo); err != nil {
			errs = append(errs, fmt.Sprintf("paseo agent delete %s: %v %s", shortID(x.Paseo), err, strings.TrimSpace(out)))
		}
	}
	// agy keeps an index and search rows of its conversations besides their
	// files, and only agy conversations clean drops those: copy the files
	// into the bin, let it delete, then remove what it left.
	agyFiles := map[string]bool{}
	for _, c := range p.Agy {
		for _, f := range c.Files {
			agyFiles[f] = true
			to := next("file")
			if err := copyTree(f, filepath.Join(dir, to)); err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					errs = append(errs, err.Error())
				}
				continue
			}
			m.Entries = append(m.Entries, forgetEntry{Kind: "file", From: f, To: to})
		}
	}
	for _, c := range p.Agy {
		for _, id := range c.IDs {
			args := append(c.App.flags(), "conversations", "clean", "--yes", id)
			if out, err := a.runExt(ctx, nil, agyBinary(a.Env.Home), args...); err != nil &&
				!strings.Contains(strings.ToLower(out), "not found") {
				errs = append(errs, fmt.Sprintf("agy conversations clean %s: %v %s", id, err, strings.TrimSpace(out)))
			}
		}
	}
	for f := range agyFiles {
		if err := os.RemoveAll(f); err != nil {
			errs = append(errs, err.Error())
		}
	}
	for _, f := range p.Files {
		if agyFiles[f] {
			continue
		}
		to := next("file")
		if err := moveAny(f, filepath.Join(dir, to)); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // gone meanwhile
			}
			errs = append(errs, err.Error())
			continue
		}
		m.Entries = append(m.Entries, forgetEntry{Kind: "file", From: f, To: to})
	}
	// Codex keeps an index of its sessions besides the rollouts. Those a
	// session started come after it in the list, and go before it.
	servers := map[string]codexCaller{}
	for i := len(p.Codex) - 1; i >= 0; i-- {
		x := p.Codex[i]
		s, err := servers[x.Seat], error(nil)
		if s == nil {
			if s, err = a.codexAt(ctx, x.Seat); err == nil {
				servers[x.Seat] = s
				defer s.close()
			}
		}
		if err == nil {
			err = deleteThread(s, x.Session)
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("Codex's index of session %s: %v", x.Session, err))
		}
	}
	for _, f := range p.Logs {
		cut, err := cutLines(f, p.needles)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if len(cut) == 0 {
			continue
		}
		to := next("lines")
		if err := os.WriteFile(filepath.Join(dir, to), cut, 0o600); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		m.Entries = append(m.Entries, forgetEntry{Kind: "lines", From: f, To: to})
	}
	for _, f := range p.State {
		cut, err := cutJSON(f, p.needles)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if cut == nil {
			continue
		}
		to := next("json")
		if err := os.WriteFile(filepath.Join(dir, to), cut, 0o600); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		m.Entries = append(m.Entries, forgetEntry{Kind: "json", From: f, To: to})
	}
	for _, r := range p.Runs {
		to := next("file")
		if err := moveAny(r, filepath.Join(dir, to)); err != nil {
			errs = append(errs, err.Error())
			continue
		}
		m.Entries = append(m.Entries, forgetEntry{Kind: "file", From: r, To: to})
	}
	b, _ := json.MarshalIndent(m, "", " ")
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o600); err != nil {
		return "", err
	}
	// The desk events, under a tomb naming them only by hashed ids, and
	// nothing else: no from, path, title or reason.
	hashes := make([]string, 0, len(p.Events))
	for _, id := range p.Events {
		hashes = append(hashes, store.HashID(id))
	}
	// A tomb even with no desk events, so the bin lists the forget and can
	// restore its files.
	evs := []store.Event{{ID: tomb, TS: ts, Host: a.Host, Kind: "bin", Path: store.BinPath,
		Meta: meta(map[string]any{"action": store.BinForget, "hashes": hashes})}}
	if perma {
		t2 := t.Add(time.Millisecond)
		evs = append(evs, store.Event{ID: ids.New(t2), TS: t2.Format(time.RFC3339Nano), Host: a.Host, Kind: "bin", Path: store.BinPath, Ref: tomb,
			Meta: meta(map[string]any{"action": store.BinPurge})})
	}
	st, err := a.store()
	if err != nil {
		return tomb, err
	}
	if err := st.Append(evs...); err != nil {
		return tomb, err
	}
	a.collectBinMedia()
	if perma {
		if err := os.RemoveAll(dir); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return tomb, fmt.Errorf("forget %s finished with problems:\n  %s", tomb, strings.Join(errs, "\n  "))
	}
	return tomb, nil
}

// moveAny moves a file or folder, across file systems too.
func moveAny(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	} else if errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := copyTree(from, to); err != nil {
		return err
	}
	return os.RemoveAll(from)
}

func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		switch {
		case e.IsDir():
			return os.MkdirAll(dst, 0o700)
		case e.Type()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, dst)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o600)
	})
}

// cutLines rewrites path in place without the lines naming a needle, and
// returns them. In place, not by rename: a daemon appending to the file
// keeps writing to it. A line appended between the read and the write is
// lost (q-yq7k accepted this).
func cutLines(path string, needles []string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var keep, cut []byte
	for _, line := range strings.SplitAfter(string(b), "\n") {
		hit := false
		for _, n := range needles {
			if n != "" && strings.Contains(line, n) {
				hit = true
				break
			}
		}
		if hit {
			cut = append(cut, line...)
		} else {
			keep = append(keep, line...)
		}
	}
	if len(cut) == 0 {
		return nil, nil
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(keep); err != nil {
		f.Close()
		return nil, err
	}
	return cut, f.Close()
}

// cutJSON rewrites a JSON state file without the map entries keyed by a
// needle, the list items that mention one, and the lines naming one in a
// multi-line string, and returns what it cut (a JSON list), or nil when
// nothing.
func cutJSON(path string, needles []string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var cut []any
	mentions := func(x any) bool {
		s, _ := json.Marshal(x)
		for _, n := range needles {
			if n != "" && strings.Contains(string(s), n) {
				return true
			}
		}
		return false
	}
	var walk func(x any) any
	walk = func(x any) any {
		switch t := x.(type) {
		case map[string]any:
			for k, val := range t {
				if contains(needles, k) {
					cut = append(cut, map[string]any{k: val})
					delete(t, k)
					continue
				}
				t[k] = walk(val)
			}
		case []any:
			kept := t[:0]
			for _, val := range t {
				if mentions(val) {
					cut = append(cut, val)
					continue
				}
				kept = append(kept, walk(val))
			}
			return kept
		case string:
			if !strings.Contains(t, "\n") || !mentions(t) {
				return t
			}
			var keep []string
			for _, line := range strings.Split(t, "\n") {
				if mentions(line) {
					cut = append(cut, line)
				} else {
					keep = append(keep, line)
				}
			}
			return strings.Join(keep, "\n")
		}
		return x
	}
	v = walk(v)
	if len(cut) == 0 {
		return nil, nil
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, append(out, '\n'), 0o600); err != nil {
		return nil, err
	}
	return json.Marshal(cut)
}

// restoreForget puts back what a forget's bin folder holds: files and
// folders where they were (unless something is there now), and log lines at
// the end of their log. Entries cut from JSON state stay in the folder.
func (a *App) restoreForget(tomb string) (int, []string) {
	dir := a.forgetDir(tomb)
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return 0, nil
	}
	var m forgetManifest
	if json.Unmarshal(b, &m) != nil {
		return 0, []string{"its manifest is unreadable"}
	}
	n := 0
	var notes []string
	for _, e := range m.Entries {
		src := filepath.Join(dir, e.To)
		switch e.Kind {
		case "file":
			if _, err := os.Lstat(e.From); err == nil {
				notes = append(notes, e.From+" exists again; left in the bin")
				continue
			}
			if err := moveAny(src, e.From); err != nil {
				notes = append(notes, err.Error())
				continue
			}
			n++
		case "lines":
			lines, err := os.ReadFile(src)
			if err != nil {
				notes = append(notes, err.Error())
				continue
			}
			f, err := os.OpenFile(e.From, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
			if err == nil {
				_, err = f.Write(lines)
				f.Close()
			}
			if err != nil {
				notes = append(notes, err.Error())
				continue
			}
			n++
		case "json":
			notes = append(notes, "entries cut from "+e.From+" stay in "+src)
		case "record":
			// Paseo rebuilds the agent from its transcript on import.
		}
	}
	for _, x := range m.Agents {
		if x.Paseo != "" && x.Record != "" {
			notes = append(notes, fmt.Sprintf("Paseo agent %s was deleted; `paseo agent import %s` brings it back from its transcript", shortID(x.Paseo), x.Session))
		}
	}
	return n, notes
}

// purgeForgotten erases the forget bin folders of forgets erased from the
// desk's bin, and those older than bin.days; it returns how many.
func (a *App) purgeForgotten(d *desk.Desk) int {
	entries, err := a.binEntries(d)
	if err != nil {
		return 0
	}
	gone := map[string]bool{}
	live := map[string]bool{}
	for _, e := range entries {
		if e.Purged {
			gone[e.ID] = true
		} else if !e.Restored {
			live[e.ID] = true
		}
	}
	cutoff := a.Now().Add(-time.Duration(a.binDays(d)) * 24 * time.Hour)
	dirs, _ := filepath.Glob(filepath.Join(a.Home, "forgotten", "*"))
	n := 0
	for _, dir := range dirs {
		tomb := filepath.Base(dir)
		fi, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if gone[tomb] || (!live[tomb] && fi.ModTime().Before(cutoff)) {
			if os.RemoveAll(dir) == nil {
				n++
			}
		}
	}
	return n
}

func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}
