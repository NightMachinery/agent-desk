package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/config"
	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/prompts"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// Care-takers. A care-taker is one agent the user starts to cover agents
// stopped at a usage limit until their quota returns. The agents it covers
// are its wards. It does their urgent and routine work, standing in for each
// (it takes over their desk nodes), and writes what it did into each ward's
// care log. A sleeping ward is never messaged: a message to an agent at its
// limit starts a turn that fails. The log reaches it when it wakes.
//
// The desk, not the care-taker, watches the wards (caretakerTick, run by the
// server): shortly before a ward's quota returns it tells the care-taker to
// wrap up for it, and once the quota is back (or the ward runs again) it
// hands back: the ward's nodes return to its session, the care log is filed
// as a notice on its node, and the ward is sent the log, which wakes it.
// Then it tells the care-taker to stop working for that ward, and, when no
// ward remains, to go dormant. Auto-continue is left as it is: whichever of
// its "Continue." and the handback arrives first, the ward gets the log.
//
// A care is one launch: the care-taker and its wards, kept in
// <desk>/caretakers.json; the logs are <desk>/care/<care id>/<ward id>.md.
// Both are this machine's own, like the agents they are about.

const (
	// careLead is how long before a ward's quota returns its care-taker is
	// told to wrap up for it.
	careLead = 10 * time.Minute
	// careSlack is how long after a reset the care-taker was warned of a
	// ward may stay blocked before the desk says it is still out.
	careSlack = 3 * time.Minute
	// careEvery is how often the server looks at the wards.
	careEvery = 30 * time.Second
	// careLogInline is how much of a care log the handback carries; the
	// rest stays in its file.
	careLogInline = 12 << 10
	// careKeep is how long a finished care and its logs are kept.
	careKeep = 30 * 24 * time.Hour
)

// A ward's state.
const (
	careCovering = "covering" // the care-taker works for it
	careReleased = "released" // the care-taker stopped; its log waits for it to wake
	careReturned = "returned" // it has its role back and was sent its log
	careGone     = "gone"     // archived or deleted while under care
)

// careNode is a desk node a care-taker took over from a ward, with the
// ward's own join, which the handback restores.
type careNode struct {
	Path string     `json:"path"`
	From ident.From `json:"from"`
}

// Ward is one agent under care.
type Ward struct {
	Paseo string `json:"paseo"`
	Title string `json:"title"`
	State string `json:"state"`
	Since string `json:"since"`
	// Until is when it left care; Why, the reason.
	Until string     `json:"until,omitempty"`
	Why   string     `json:"why,omitempty"`
	Nodes []careNode `json:"nodes,omitempty"`
	// WarnedFor is the quota reset (Unix seconds) its care-taker was told
	// to wrap up for; 0 when it has not been warned.
	WarnedFor float64 `json:"warned_for,omitempty"`
	// Filed: its nodes went back and its care notice was filed, so a
	// handback whose message failed does not repeat them.
	Filed bool `json:"filed,omitempty"`
}

// careEvent is something the care-taker is to be told, kept until told.
type careEvent struct {
	Kind   string `json:"kind"` // warn, returned, still, gone or ended
	Paseo  string `json:"paseo"`
	Title  string `json:"title"`
	When   string `json:"when,omitempty"` // the reset, for warn and still
	Why    string `json:"why,omitempty"`
	Warned bool   `json:"warned,omitempty"` // returned: it had a warning first
}

// Care is one care-taker and its wards.
type Care struct {
	ID      string `json:"id"`
	Created string `json:"created"`
	// Caretaker is the agent launch_command started; adopt replaces it with
	// the Paseo agent that adopted, and records its session.
	Caretaker AgentRef    `json:"caretaker"`
	Session   string      `json:"session,omitempty"`
	Profile   string      `json:"profile,omitempty"`
	Note      string      `json:"note,omitempty"` // the user's instructions
	Wards     []Ward      `json:"wards"`
	Outbox    []careEvent `json:"outbox,omitempty"`
	// Done is when its last ward left care.
	Done string `json:"done,omitempty"`
}

// is reports whether from is this care's care-taker: the session that
// adopted, or any session of its Paseo agent.
func (c Care) is(from ident.From) bool {
	return (from.Session != "" && c.Session == from.Session) || (from.Paseo != "" && c.Caretaker.Paseo == from.Paseo)
}

// active: some ward is still covered, or still owed its log.
func (c Care) active() bool {
	for _, w := range c.Wards {
		if w.State == careCovering || w.State == careReleased {
			return true
		}
	}
	return false
}

func (c Care) covering() []Ward {
	var out []Ward
	for _, w := range c.Wards {
		if w.State == careCovering {
			out = append(out, w)
		}
	}
	return out
}

// CareRef is the care an agent out of quota is under, for its card.
type CareRef struct {
	ID        string   `json:"id"`
	Caretaker AgentRef `json:"caretaker"`
	Since     string   `json:"since"`
	State     string   `json:"state"`
}

func (a *App) carePath() string { return filepath.Join(a.Home, "caretakers.json") }

func (a *App) careLock() (func(), error) { return a.deskLock("caretakers.lock") }

// careLogPath is the care log of ward in care.
func (a *App) careLogPath(care, ward string) string {
	return filepath.Join(a.Home, "care", care, ward+".md")
}

func (a *App) careLoad() ([]Care, error) {
	b, err := os.ReadFile(a.carePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Cares []Care `json:"cares"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", a.carePath(), err)
	}
	return f.Cares, nil
}

// careSave writes the cares, dropping those finished longer than careKeep
// ago with their logs.
func (a *App) careSave(cares []Care) error {
	kept := make([]Care, 0, len(cares))
	for _, c := range cares {
		if at, err := time.Parse(time.RFC3339, c.Done); err == nil && a.Now().Sub(at) > careKeep && len(c.Outbox) == 0 {
			_ = os.RemoveAll(filepath.Join(a.Home, "care", c.ID))
			continue
		}
		kept = append(kept, c)
	}
	b, _ := json.MarshalIndent(map[string]any{"cares": kept}, "", " ")
	tmp := a.carePath() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.carePath())
}

// caretakerName names a care-taker in a list: its title and id, saying
// "care-taker" once. The launcher titles it "care-taker <its wards>", so
// the word is added only to a title without it.
func caretakerName(r AgentRef) string {
	if strings.HasPrefix(strings.ToLower(r.Title), "care-taker") {
		return r.String()
	}
	return "care-taker " + r.String()
}

// careRefs maps each agent under care to its care.
func (a *App) careRefs() map[string]CareRef {
	out := map[string]CareRef{}
	cares, _ := a.careLoad()
	for _, c := range cares {
		for _, w := range c.Wards {
			if w.State == careCovering || w.State == careReleased {
				out[w.Paseo] = CareRef{ID: c.ID, Caretaker: c.Caretaker, Since: w.Since, State: w.State}
			}
		}
	}
	return out
}

func newCareID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "care-" + hex.EncodeToString(b)
}

func (a *App) stamp() string { return a.Now().Format(time.RFC3339) }

// agentName is an agent's title, or its short id when it has none.
func agentName(title, id string) string {
	if title == "" {
		return short8(id)
	}
	return title
}

// shortDur is d as "3d 2h", "2h 14m" or "45m".
func shortDur(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m >= 24*60:
		return fmt.Sprintf("%dd %dh", m/(24*60), m%(24*60)/60)
	case m >= 60:
		return fmt.Sprintf("%dh %dm", m/60, m%60)
	}
	return fmt.Sprintf("%dm", m)
}

// clockText is t as a wall-clock time near now: "21:30", or "Mon 7 Dec
// 15:00" on another day.
func clockText(t, now time.Time) string {
	t = t.In(now.Location())
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("Mon 2 Jan 15:04")
}

// resetText says when a quota returns: "at 21:30 (in 2h 14m)".
func resetText(at, now time.Time) string {
	if d := at.Sub(now); d > 30*time.Second {
		return "at " + clockText(at, now) + " (in " + shortDur(d) + ")"
	}
	return "at " + clockText(at, now) + " (due now)"
}

func unixTime(s float64) time.Time { return time.Unix(int64(s), 0) }

// stampClock is a stored stamp as a wall-clock time near now.
func stampClock(stamp string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return stamp
	}
	return clockText(t, now)
}

// seats reads each Paseo agent's account and its verdict from the
// agent-quotas keeper. A blocked seat without a time of its own gets its
// account's.
func (a *App) seats(ctx context.Context) (map[string]QuotaSeat, error) {
	client, err := a.keeperClient()
	if err != nil {
		return nil, err
	}
	list, err := client.Agents(ctx, true)
	if err != nil {
		return nil, err
	}
	accounts, err := client.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	return seatsOf(list.Agents, accounts), nil
}

// seatsOf is the seat of each of agents that has one, with its account's
// windows and reset.
func seatsOf(agents []keeper.Agent, accounts []keeper.Account) map[string]QuotaSeat {
	until, fetched, label := map[string]*float64{}, map[string]*float64{}, map[string]string{}
	windows := map[string][]SeatWindow{}
	for _, acc := range accounts {
		until[acc.ID], fetched[acc.ID], label[acc.ID] = acc.BlockedUntil, acc.FetchedAt, acc.Label
		for _, w := range acc.Windows {
			if w.Scope == "account" && w.UsedPercent != nil {
				windows[acc.ID] = append(windows[acc.ID], SeatWindow{Window: w.Window, Used: *w.UsedPercent, ResetsAt: w.ResetsAt})
			}
		}
		sort.SliceStable(windows[acc.ID], func(i, j int) bool { return windows[acc.ID][i].Used > windows[acc.ID][j].Used })
	}
	seats := map[string]QuotaSeat{}
	for _, ag := range agents {
		if ag.Seat == nil || ag.Seat.Account == "" {
			continue
		}
		seat := QuotaSeat{Account: ag.Seat.Account, Label: label[ag.Seat.Account], Verdict: ag.Seat.Verdict, CheckedAt: fetched[ag.Seat.Account],
			Windows: windows[ag.Seat.Account]}
		if seat.Verdict == "blocked" {
			seat.AvailableAt = ag.Seat.AvailableAt
			if seat.AvailableAt == nil {
				seat.AvailableAt = until[seat.Account]
			}
		}
		seats[ag.ID] = seat
	}
	return seats
}

// --- starting one ------------------------------------------------------------

// caretakerData fills caretaker.md.
type caretakerData struct {
	Care   string // the care id
	Agents []caretakerWard
	// Note is the user's instructions; Lead, how long before a reset the
	// desk warns ("10 minutes").
	Note, Lead string
	// AnyKin: some ward has a parent or subagents to tell.
	AnyKin bool
}

// caretakerWard is one ward in caretaker.md: the fields of the other
// stopped-agent prompts, its provider, its short id (Short) and when its
// quota returns (Reset, empty when unknown).
type caretakerWard struct {
	quotaPromptData
	Provider, Short, Reset string
}

// caretakerStart starts one care-taker for the agents out of quota ids. It
// returns what it did; with dryRun, the prompt it would start it with.
func (a *App) caretakerStart(ids []string, profile, note string, dryRun bool) (string, error) {
	out, _, err := a.caretakerBegin(ids, profile, note, dryRun, false)
	return out, err
}

// caretakerSelf records a care for ids whose care-taker is this session, a
// Paseo agent the user started by hand, adopts it, and prints the brief a
// launched care-taker gets.
func (a *App) caretakerSelf(ids []string, note string) error {
	text, careID, err := a.caretakerBegin(ids, "", note, false, true)
	if err != nil {
		return err
	}
	if err := a.caretakerAdopt(careID); err != nil {
		return fmt.Errorf("recorded care %s, but could not adopt it: %v (run agent-desk caretaker adopt %s)", careID, err, careID)
	}
	fmt.Fprintf(a.Stdout, "\nThe brief a launched care-taker gets (caretaker.md); the adopt step is done:\n\n%s\n", text)
	return nil
}

// caretakerBegin records a care for ids and, unless self, starts its
// care-taker through launch_command. With self the caller's session is the
// care-taker, and the text returned is its brief.
func (a *App) caretakerBegin(ids []string, profile, note string, dryRun, self bool) (string, string, error) {
	var from ident.From
	if self {
		from = ident.Resolve(a.Env)
		if from.Paseo == "" || from.Session == "" {
			return "", "", errors.New("--self: this session is not a Paseo agent's; the desk wakes a care-taker through Paseo, so start one with agent-desk quota caretaker <ids> instead")
		}
		if slices.Contains(ids, from.Paseo) {
			return "", "", errors.New("--self: a care-taker cannot cover itself")
		}
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(s string) bool { return strings.TrimSpace(s) == "" })
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return "", "", usagef("name the agents out of quota the care-taker covers (agent-desk quota list)")
	}
	c, err := a.config()
	if err != nil {
		return "", "", err
	}
	d, err := a.load()
	if err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	qs, err := a.quotaAgents(ctx, d, c)
	if err != nil {
		return "", "", err
	}
	seats, _ := a.seats(ctx) // the reset times, where the keeper runs
	unlock, err := a.careLock()
	if err != nil {
		return "", "", err
	}
	defer unlock()
	cares, err := a.careLoad()
	if err != nil {
		return "", "", err
	}
	now := a.Now()
	care := Care{ID: newCareID(), Created: a.stamp(), Profile: profile, Note: strings.TrimSpace(note)}
	data := caretakerData{Care: care.ID, Note: care.Note, Lead: fmt.Sprintf("%d minutes", int(careLead.Minutes()))}
	var names []string
	cwd, sameCwd := "", true
	for _, id := range ids {
		var q *QuotaAgent
		for i := range qs {
			if qs[i].Paseo == id {
				q = &qs[i]
			}
		}
		switch {
		case q == nil:
			return "", "", fmt.Errorf("%s is not a stopped agent (agent-desk quota list)", id)
		case q.Why != StoppedQuota:
			return "", "", fmt.Errorf("%s stopped with an error, not at a usage limit: resume or replace it instead", id)
		case q.Care != nil && q.Care.State == careCovering:
			return "", "", fmt.Errorf("%s already has a care-taker (%s, care %s): end that care first (agent-desk caretaker release %s --care %s)",
				id, q.Care.Caretaker, q.Care.ID, id, q.Care.ID)
		}
		if seat, ok := seatFor(seats, id, q.LastActive); ok && seat.Verdict == "usable" {
			// The watcher would hand back to it at once, which wakes it.
			return "", "", fmt.Errorf("%s has quota again: resume it instead (it needs no care-taker)", agentName(q.Title, id))
		}
		w := caretakerWard{quotaPromptData: promptData(*q), Provider: q.Provider, Short: short8(id)}
		w.Title = agentName(q.Title, id)
		if seat, ok := seats[id]; ok && seat.AvailableAt != nil {
			w.Reset = resetText(unixTime(*seat.AvailableAt), now)
		}
		data.Agents = append(data.Agents, w)
		data.AnyKin = data.AnyKin || w.Parent != "" || w.Children != ""
		care.Wards = append(care.Wards, Ward{Paseo: id, Title: q.Title, State: careCovering, Since: care.Created})
		names = append(names, w.Title)
		if cwd == "" {
			cwd = q.Cwd
		}
		sameCwd = sameCwd && q.Cwd == cwd
	}
	text, err := prompts.Render(a.promptsDir(), "caretaker.md", data)
	if err != nil || dryRun {
		return text, "", err
	}
	if self {
		care.Caretaker = AgentRef{Paseo: from.Paseo, Title: "care-taker " + strings.Join(names, ", ")}
		if rec, ok := ident.PaseoRecord(a.paseoHome(), from.Paseo); ok && rec.Title != "" {
			care.Caretaker.Title = rec.Title
		}
		care.Session = from.Session
		if err := a.careSave(append(cares, care)); err != nil {
			return "", "", err
		}
		return text, care.ID, nil
	}
	if c.Tasks.LaunchCommand == "" {
		return "", "", errors.New("no launch_command in [tasks]: it starts the care-taker (see docs/usage.md)")
	}
	title := strings.Join(names[:min(len(names), 2)], ", ")
	if len(names) > 2 {
		title += fmt.Sprintf(" +%d", len(names)-2)
	}
	if !sameCwd {
		cwd = "" // wards in several directories: launch_command picks its own
	}
	p := LaunchPayload{ID: "caretaker-" + care.ID, Display: "care-taker", Title: title, Cwd: cwd, Profile: profile, Prompt: text}
	in, _ := json.Marshal(p)
	out, err := a.runExt(ctx, in, "sh", "-c", c.Tasks.LaunchCommand)
	if err != nil {
		return "", "", fmt.Errorf("launch_command: %v: %s", err, clipLine(out, 300))
	}
	care.Caretaker = AgentRef{Paseo: lastLine(out), Title: "care-taker " + title}
	if err := a.careSave(append(cares, care)); err != nil {
		return "", "", fmt.Errorf("started %s, but could not record the care: %v", care.Caretaker.Paseo, err)
	}
	agents := "1 agent"
	if len(ids) > 1 {
		agents = fmt.Sprintf("%d agents", len(ids))
	}
	return fmt.Sprintf("Started %s as care-taker for %s (care %s).", care.Caretaker.Paseo, agents, care.ID), care.ID, nil
}

// --- the care-taker's commands -----------------------------------------------

// careIndex finds the care a command acts on: the one named (its id or a
// unique prefix), else the caller's own, the active one first.
func careIndex(cares []Care, name string, from ident.From) (int, error) {
	if name != "" {
		hit := -1
		for i, c := range cares {
			if c.ID == name {
				return i, nil
			}
			if strings.HasPrefix(c.ID, name) || strings.HasPrefix(c.ID, "care-"+name) {
				if hit >= 0 {
					return -1, fmt.Errorf("%s names more than one care (agent-desk caretaker list --all)", name)
				}
				hit = i
			}
		}
		if hit < 0 {
			return -1, fmt.Errorf("no care %s (agent-desk caretaker list --all)", name)
		}
		return hit, nil
	}
	hit := -1
	for i, c := range cares {
		if !c.is(from) {
			continue
		}
		if hit < 0 || (c.active() && !cares[hit].active()) || (c.active() == cares[hit].active() && c.Created > cares[hit].Created) {
			hit = i
		}
	}
	if hit < 0 {
		return -1, errors.New("this session is not a care-taker: name a care with --care ID (agent-desk caretaker list)")
	}
	return hit, nil
}

// wardIndex finds a ward of c by its Paseo id or a unique prefix of it.
func wardIndex(c Care, arg string) (int, error) {
	arg = strings.TrimSpace(arg)
	hit := -1
	for i, w := range c.Wards {
		if w.Paseo == arg {
			return i, nil
		}
		if len(arg) >= 4 && strings.HasPrefix(w.Paseo, arg) {
			if hit >= 0 {
				return -1, fmt.Errorf("%s names more than one ward of %s: give more of the id", arg, c.ID)
			}
			hit = i
		}
	}
	if hit < 0 {
		return -1, fmt.Errorf("%s is not a ward of %s (agent-desk caretaker status)", arg, c.ID)
	}
	return hit, nil
}

func (a *App) cmdCaretaker(args []string) error {
	const use = "caretaker adopt <care-id> | note <ward> [TEXT|-] | status | release [<ward>...] | list [--all] | tick"
	if len(args) == 0 {
		return usagef(use)
	}
	switch args[0] {
	case "adopt":
		o, err := parse(args[1:], nil, nil, 1, 1)
		if err != nil {
			return err
		}
		return a.caretakerAdopt(o.pos[0])
	case "note":
		o, err := parse(args[1:], nil, []string{"care"}, 1, -1)
		if err != nil {
			return err
		}
		return a.caretakerNote(o.vals["care"], o.pos[0], o.pos[1:])
	case "status", "list":
		o, err := parse(args[1:], []string{"all"}, []string{"care", "format"}, 0, 0)
		if err != nil {
			return err
		}
		return a.caretakerStatus(args[0] == "list", o.vals["care"], o.bools["all"], o.vals["format"] == "json")
	case "release":
		o, err := parse(args[1:], nil, []string{"care"}, 0, -1)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		out, err := a.caretakerRelease(ctx, o.vals["care"], o.pos, ident.Resolve(a.Env))
		if out != "" {
			fmt.Fprintln(a.Stdout, out)
		}
		return err
	case "tick":
		if _, err := parse(args[1:], nil, nil, 0, 0); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		_, lines, err := a.caretakerTick(ctx)
		for _, l := range lines {
			fmt.Fprintln(a.Stdout, l)
		}
		return err
	}
	return usagef("unknown caretaker command %q: %s", args[0], use)
}

// caretakerAdopt makes this session the care-taker of care name: it takes
// over the desk nodes its wards hold, remembering each ward's own join for
// the handback, and prints the wards.
func (a *App) caretakerAdopt(name string) error {
	from := ident.Resolve(a.Env)
	if from.Session == "" {
		return errors.New("cannot tell which agent session this is; only the care-taker's session adopts its wards")
	}
	if from.Paseo == "" && strings.HasPrefix(from.Parent, "paseo:") {
		return fmt.Errorf("this session was started by the Paseo agent %s: the care-taker adopts its wards itself, not through a subagent",
			strings.TrimPrefix(from.Parent, "paseo:"))
	}
	unlock, err := a.careLock()
	if err != nil {
		return err
	}
	defer unlock()
	cares, err := a.careLoad()
	if err != nil {
		return err
	}
	i, err := careIndex(cares, name, ident.From{})
	if err != nil {
		return err
	}
	care := &cares[i]
	if care.Session != "" && care.Session != from.Session && (from.Paseo == "" || from.Paseo != care.Caretaker.Paseo) {
		// Another agent adopts only a care whose care-taker is gone.
		if rec, ok := ident.PaseoRecord(a.paseoHome(), care.Caretaker.Paseo); ok && rec.ArchivedAt == nil {
			return fmt.Errorf("%s is the care of another session (%s)", care.ID, care.Caretaker)
		}
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	byID := map[string]ident.PaseoAgent{}
	for _, r := range ident.PaseoRecords(a.paseoHome()) {
		byID[r.ID] = r
	}
	care.Session = from.Session
	if from.Paseo != "" {
		care.Caretaker.Paseo = from.Paseo
		if t := byID[from.Paseo].Title; t != "" {
			care.Caretaker.Title = t
		}
	}
	held := a.paseoHeld(d, byID)
	var evs []store.Event
	taken := 0
	for j := range care.Wards {
		w := &care.Wards[j]
		if w.State != careCovering || w.Paseo == from.Paseo {
			continue
		}
		for _, n := range held(w.Paseo) {
			owner, ok := nodeOwner(d, n)
			if !ok {
				continue
			}
			if !slices.ContainsFunc(w.Nodes, func(x careNode) bool { return x.Path == n }) {
				w.Nodes = append(w.Nodes, careNode{Path: n, From: fromOf(owner)})
			}
			evs = append(evs, a.event("join", n, from, "cli", map[string]any{"takeover": true, "replaces": w.Paseo, "care": care.ID}))
			taken++
		}
	}
	if len(evs) > 0 {
		if err := a.commit(evs, "-"); err != nil {
			return err
		}
	}
	if err := a.careSave(cares); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "You are the care-taker of %s. Your wards:\n", care.ID)
	for _, w := range care.Wards {
		line := fmt.Sprintf("  %s  %s  %s", w.Paseo, agentName(w.Title, w.Paseo), w.State)
		if len(w.Nodes) > 0 {
			line += "  nodes: " + strings.Join(careNodePaths(w.Nodes), " ")
		}
		fmt.Fprintln(a.Stdout, line)
	}
	switch {
	case taken > 1:
		fmt.Fprintf(a.Stdout, "Took over %d nodes: this session holds several, so name one with --node PATH on agent-desk writes (agent-desk whoami lists them).\n", taken)
	case taken == 1:
		fmt.Fprintln(a.Stdout, "Took over 1 node.")
	}
	fmt.Fprintln(a.Stdout, "Log what you do for a ward with: agent-desk caretaker note <ward id, or its first 8 characters>")
	return nil
}

func careNodePaths(ns []careNode) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Path
	}
	return out
}

// caretakerNote appends an entry to a ward's care log.
func (a *App) caretakerNote(careName, wardArg string, words []string) error {
	text := strings.TrimSpace(strings.Join(words, " "))
	if text == "" || text == "-" {
		var err error
		if text, err = a.stdinText(); err != nil {
			return err
		}
		text = strings.TrimSpace(text)
	}
	if text == "" {
		return usagef("caretaker note needs the note, as words or on stdin")
	}
	unlock, err := a.careLock()
	if err != nil {
		return err
	}
	defer unlock()
	cares, err := a.careLoad()
	if err != nil {
		return err
	}
	i, err := careIndex(cares, careName, ident.Resolve(a.Env))
	if err != nil {
		return err
	}
	j, err := wardIndex(cares[i], wardArg)
	if err != nil {
		return err
	}
	w := cares[i].Wards[j]
	name := agentName(w.Title, w.Paseo)
	switch w.State {
	case careReturned:
		return fmt.Errorf("%s has its role back since %s and was sent its log: tell it directly (paseo send %s ...)",
			name, stampClock(w.Until, a.Now()), w.Paseo)
	case careGone:
		return fmt.Errorf("%s is under care no more (%s)", name, w.Why)
	}
	path := a.careLogPath(cares[i].ID, w.Paseo)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(f, "### %s\n\n%s\n\n", a.Now().Format("2006-01-02 15:04"), text); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Noted for %s (%d in its log).\n", name, careLogEntries(a.careLog(cares[i].ID, w.Paseo)))
	return nil
}

func (a *App) careLog(care, ward string) string {
	b, _ := os.ReadFile(a.careLogPath(care, ward))
	return strings.TrimSpace(string(b))
}

func careLogEntries(log string) int {
	n := 0
	for _, l := range strings.Split(log, "\n") {
		if strings.HasPrefix(l, "### ") {
			n++
		}
	}
	return n
}

// careLogTail is the newest entries of log that fit in limit bytes, and
// whether older ones were left out.
func careLogTail(log string, limit int) (string, bool) {
	if len(log) <= limit {
		return log, false
	}
	tail := log[len(log)-limit:]
	if i := strings.Index(tail, "\n### "); i >= 0 {
		return strings.TrimSpace(tail[i+1:]), true
	}
	return strings.TrimSpace(tail), true
}

// careStatusWard is one ward as status prints it.
type careStatusWard struct {
	Ward
	Reset   string `json:"reset,omitempty"` // when its quota returns
	Entries int    `json:"log_entries"`
	Log     string `json:"log"`
}

type careStatus struct {
	ID        string           `json:"id"`
	Created   string           `json:"created"`
	Caretaker AgentRef         `json:"caretaker"`
	Done      string           `json:"done,omitempty"`
	Wards     []careStatusWard `json:"wards"`
}

// caretakerStatus prints one care (the caller's, or --care) or, as list,
// every active one (--all: finished ones too).
func (a *App) caretakerStatus(list bool, careName string, all, asJSON bool) error {
	cares, err := a.careLoad()
	if err != nil {
		return err
	}
	if !list {
		i, err := careIndex(cares, careName, ident.Resolve(a.Env))
		if err != nil {
			return err
		}
		cares, all = cares[i:i+1], true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	seats, _ := a.seats(ctx)
	now := a.Now()
	out := []careStatus{}
	for _, c := range cares {
		if !all && !c.active() {
			continue
		}
		s := careStatus{ID: c.ID, Created: c.Created, Caretaker: c.Caretaker, Done: c.Done, Wards: []careStatusWard{}}
		for _, w := range c.Wards {
			sw := careStatusWard{Ward: w, Log: a.careLogPath(c.ID, w.Paseo)}
			sw.Entries = careLogEntries(a.careLog(c.ID, w.Paseo))
			if seat, ok := seats[w.Paseo]; ok && seat.AvailableAt != nil && (w.State == careCovering || w.State == careReleased) {
				sw.Reset = resetText(unixTime(*seat.AvailableAt), now)
			}
			s.Wards = append(s.Wards, sw)
		}
		out = append(out, s)
	}
	if asJSON {
		return json.NewEncoder(a.Stdout).Encode(out)
	}
	if len(out) == 0 {
		fmt.Fprintln(a.Stdout, "(no care-taker is covering an agent)")
	}
	for _, s := range out {
		head := fmt.Sprintf("%s  %s, since %s", s.ID, caretakerName(s.Caretaker), stampClock(s.Created, now))
		if s.Done != "" {
			head += ", done " + stampClock(s.Done, now)
		}
		fmt.Fprintln(a.Stdout, head)
		for _, w := range s.Wards {
			line := fmt.Sprintf("  %s  %s  %s", w.Paseo, agentName(w.Title, w.Paseo), w.State)
			if w.Reset != "" {
				line += ", quota back " + w.Reset
			}
			if w.Why != "" {
				line += " (" + w.Why + ")"
			}
			line += fmt.Sprintf(", %d in its log", w.Entries)
			if len(w.Nodes) > 0 {
				line += ", nodes " + strings.Join(careNodePaths(w.Nodes), " ")
			}
			fmt.Fprintln(a.Stdout, line)
		}
	}
	return nil
}

// caretakerRelease ends the care of wards (all those covered, when none is
// named) before their quota returns: each gets its nodes back now, and its
// log when it wakes. With no care named it is the caller's own; a ward's
// full Paseo id finds its care. When anyone but the care-taker itself ends a
// care, the watcher tells the care-taker at its next look.
func (a *App) caretakerRelease(ctx context.Context, careName string, wardArgs []string, from ident.From) (string, error) {
	unlock, err := a.careLock()
	if err != nil {
		return "", err
	}
	defer unlock()
	cares, err := a.careLoad()
	if err != nil {
		return "", err
	}
	i := -1
	if careName == "" {
		// A ward named by its full id says which care.
		for ci, c := range cares {
			for _, w := range c.Wards {
				if len(wardArgs) > 0 && w.Paseo == wardArgs[0] && (w.State == careCovering || i < 0) {
					i = ci
				}
			}
		}
	}
	if i < 0 {
		if i, err = careIndex(cares, careName, from); err != nil {
			return "", err
		}
	}
	care := &cares[i]
	own := care.is(from)
	var picked []int
	if len(wardArgs) == 0 {
		for j, w := range care.Wards {
			if w.State == careCovering {
				picked = append(picked, j)
			}
		}
		if len(picked) == 0 {
			return "", fmt.Errorf("%s covers no ward any more", care.ID)
		}
	}
	for _, arg := range wardArgs {
		j, err := wardIndex(*care, arg)
		if err != nil {
			return "", err
		}
		if care.Wards[j].State != careCovering {
			return "", fmt.Errorf("%s is not covered any more (%s)", agentName(care.Wards[j].Title, care.Wards[j].Paseo), care.Wards[j].State)
		}
		picked = append(picked, j)
	}
	d, err := a.load()
	if err != nil {
		return "", err
	}
	why := "the user ended its care"
	if own {
		why = "its care-taker gave it back early"
	}
	var names []string
	for _, j := range picked {
		w := &care.Wards[j]
		if err := a.careHandback(ctx, d, care, w, why, false); err != nil {
			_ = a.careSave(cares)
			return "", err
		}
		names = append(names, agentName(w.Title, w.Paseo))
		if !own {
			care.Outbox = append(care.Outbox, careEvent{Kind: "ended", Paseo: w.Paseo, Title: w.Title})
		}
	}
	if err := a.careSave(cares); err != nil {
		return "", err
	}
	out := "Ended the care of " + strings.Join(names, ", ") + ": the desk nodes are back, and the care log follows when quota returns."
	if !own {
		out += " The care-taker is told at the watcher's next look."
	}
	if own {
		if rest := care.covering(); len(rest) > 0 {
			out += fmt.Sprintf(" You still cover %d.", len(rest))
		} else {
			out += " No ward remains: you are done. Go dormant (agent-desk standby, where agent-quotas runs), then end your turn."
		}
	}
	return out, nil
}

// --- the watcher -------------------------------------------------------------

// careHandbackData fills caretaker-handback.md, the message that gives a
// ward its role back.
type careHandbackData struct {
	ID, Title string
	// Caretaker names the care-taker ("title (id)"); CaretakerID is its
	// Paseo id, to message it.
	Caretaker, CaretakerID string
	Since, Until           string
	// Warned: the care-taker was told to wrap up before this. Released: it
	// had stopped covering before the ward woke. CaretakerStopped: the
	// care-taker is not running (stopped with an error such as its own
	// usage limit, or archived), so it finishes nothing and answers nothing.
	Warned, Released, CaretakerStopped bool
	Log, LogPath                       string
	Clipped                            bool // Log is only the newest entries
	Nodes                              []string
}

// caretakerStopped reports whether care's care-taker is not running: its
// Paseo record is gone or archived, or its last turn ended in an error (how
// Paseo records an agent stopped at its own usage limit).
func (a *App) caretakerStopped(care *Care) bool {
	rec, ok := ident.PaseoRecord(a.paseoHome(), care.Caretaker.Paseo)
	return !ok || rec.ArchivedAt != nil || rec.LastStatus == "error"
}

// careHandback gives ward w of care its role back: once, its desk nodes
// return to its own session and its care log is filed as a notice on its
// node; then, with wake, it is sent the log (which wakes it) and is
// returned. Without wake it is released: the message follows when it can run.
func (a *App) careHandback(ctx context.Context, d *desk.Desk, care *Care, w *Ward, why string, wake bool) error {
	now := a.Now()
	log := a.careLog(care.ID, w.Paseo)
	name := agentName(w.Title, w.Paseo)
	if !w.Filed {
		w.Until = a.stamp()
		var evs []store.Event
		var back []careNode
		var holder ident.From
		for _, n := range w.Nodes {
			// Only what the care-taker still holds goes back: a node it
			// left, or that another session took over, is not its to give.
			owner, ok := nodeHolder(d, n.Path)
			if !ok || owner.Host != a.Host || !care.is(fromOf(owner)) {
				continue
			}
			if len(back) == 0 {
				holder = fromOf(owner)
			}
			back = append(back, n)
		}
		if len(back) > 0 && log != "" {
			tail, clipped := careLogTail(log, careLogInline)
			body := fmt.Sprintf("While %s was out of quota, a care-taker agent (Paseo id `%s`) covered its urgent and routine work. Its care log:\n\n%s", name, care.Caretaker.Paseo, tail)
			if clipped {
				body += "\n\nOlder entries: `" + a.careLogPath(care.ID, w.Paseo) + "`"
			}
			e := a.event("tell", back[0].Path, holder, "caretaker", map[string]any{"care": care.ID})
			e.Level = "fyi"
			e.Title = fmt.Sprintf("Care-taker covered %s, %s to %s", name, stampClock(w.Since, now), clockText(now, now))
			e.Body = body
			evs = append(evs, e)
		}
		for _, n := range back {
			evs = append(evs, a.event("join", n.Path, n.From, "caretaker",
				map[string]any{"takeover": true, "replaces": care.Caretaker.Paseo, "handback": care.ID}))
		}
		if len(evs) > 0 {
			if err := a.commit(evs, "-"); err != nil {
				return err
			}
		}
		w.Filed = true
	}
	if w.Why == "" {
		w.Why = why // a ward released earlier keeps why its care ended
	}
	if !wake {
		w.State = careReleased
		return nil
	}
	tail, clipped := careLogTail(log, careLogInline)
	data := careHandbackData{ID: w.Paseo, Title: name, Caretaker: care.Caretaker.String(), CaretakerID: care.Caretaker.Paseo,
		Since: stampClock(w.Since, now), Until: stampClock(w.Until, now),
		Warned: w.WarnedFor != 0, Released: w.State == careReleased, CaretakerStopped: a.caretakerStopped(care),
		Log: tail, LogPath: a.careLogPath(care.ID, w.Paseo), Clipped: clipped, Nodes: careNodePaths(w.Nodes)}
	text, err := prompts.Render(a.promptsDir(), "caretaker-handback.md", data)
	if err != nil {
		return err
	}
	if err := a.paseoSend(ctx, w.Paseo, text); err != nil {
		return err
	}
	w.State = careReturned
	return nil
}

// careWakeData fills caretaker-wake.md, what the desk tells a care-taker.
type careWakeData struct {
	Care   string
	Events []careWakeEvent
	// Remaining are the wards it still covers.
	Remaining []careWakeEvent
}

// careWakeEvent is one thing to tell (Kind: warn, returned, still, gone or
// ended), or one remaining ward (ID, Short and Title only).
type careWakeEvent struct {
	Kind, ID, Short, Title, When, Why string
	Warned                            bool
}

// careFlush tells the care-taker what is in its outbox, in one message. The
// events stay for the next look when it cannot be told now: it is itself at
// its limit (atLimit), or the send fails. With no care-taker left to tell
// they are dropped.
func (a *App) careFlush(ctx context.Context, care *Care, atLimit map[string]bool) error {
	if len(care.Outbox) == 0 {
		return nil
	}
	id := care.Caretaker.Paseo
	if rec, ok := ident.PaseoRecord(a.paseoHome(), id); !ok || rec.ID != id || rec.ArchivedAt != nil {
		care.Outbox = nil
		return nil
	}
	if atLimit[id] {
		return nil
	}
	data := careWakeData{Care: care.ID}
	for _, e := range care.Outbox {
		data.Events = append(data.Events, careWakeEvent{Kind: e.Kind, ID: e.Paseo, Short: short8(e.Paseo),
			Title: agentName(e.Title, e.Paseo), When: e.When, Why: e.Why, Warned: e.Warned})
	}
	for _, w := range care.covering() {
		data.Remaining = append(data.Remaining, careWakeEvent{ID: w.Paseo, Short: short8(w.Paseo), Title: agentName(w.Title, w.Paseo)})
	}
	text, err := prompts.Render(a.promptsDir(), "caretaker-wake.md", data)
	if err != nil {
		return err
	}
	if err := a.paseoSend(ctx, id, text); err != nil {
		return err
	}
	care.Outbox = nil
	return nil
}

// caretakerTick looks at every ward once: it warns a care-taker ahead of a
// reset, hands back to a ward whose quota is back or that runs again, and
// tells the care-taker. It reports whether anything changed and what it did.
func (a *App) caretakerTick(ctx context.Context) (bool, []string, error) {
	unlock, err := a.careLock()
	if err != nil {
		return false, nil, err
	}
	defer unlock()
	cares, err := a.careLoad()
	if err != nil {
		return false, nil, err
	}
	if !slices.ContainsFunc(cares, func(c Care) bool { return c.active() || len(c.Outbox) > 0 }) {
		return false, nil, nil
	}
	c, err := a.config()
	if err != nil {
		return false, nil, err
	}
	if c.Quota.StoppedCommand == "" {
		return false, nil, errors.New("care-takers need stopped_command in [quota] of " + config.Path(a.Env.Getenv, a.Env.Home) + ": it says which agents are still at their limit")
	}
	d, err := a.load()
	if err != nil {
		return false, nil, err
	}
	qs, err := a.quotaAgents(ctx, d, c)
	if err != nil {
		return false, nil, err
	}
	atLimit := map[string]bool{}
	for _, q := range qs {
		if q.Why == StoppedQuota {
			atLimit[q.Paseo] = true
		}
	}
	seats, _ := a.seats(ctx)
	now := a.Now()
	nowU := float64(now.Unix())
	changed := false
	var lines []string
	say := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	for i := range cares {
		care := &cares[i]
		// An archived care-taker covers nobody: its wards get their nodes
		// back now, and their logs when they wake. (A record not there yet,
		// just after the launch, says nothing.)
		if rec, ok := ident.PaseoRecord(a.paseoHome(), care.Caretaker.Paseo); ok && rec.ArchivedAt != nil {
			for j := range care.Wards {
				if w := &care.Wards[j]; w.State == careCovering {
					if err := a.careHandback(ctx, d, care, w, "its care-taker was archived", false); err != nil {
						say("%s: ending the care of %s: %v (trying again)", care.ID, agentName(w.Title, w.Paseo), err)
						continue
					}
					changed = true
					say("%s: its care-taker was archived; ended the care of %s", care.ID, agentName(w.Title, w.Paseo))
				}
			}
		}
		for j := range care.Wards {
			w := &care.Wards[j]
			if w.State != careCovering && w.State != careReleased {
				continue
			}
			covering := w.State == careCovering
			name := agentName(w.Title, w.Paseo)
			rec, ok := ident.PaseoRecord(a.paseoHome(), w.Paseo)
			if !ok || rec.ID != w.Paseo || rec.ArchivedAt != nil {
				w.State, w.Until, w.Why = careGone, a.stamp(), "it was archived"
				if covering {
					care.Outbox = append(care.Outbox, careEvent{Kind: "gone", Paseo: w.Paseo, Title: w.Title})
				}
				changed = true
				say("%s: %s was archived; its care ended", care.ID, name)
				continue
			}
			seat, seated := seatFor(seats, w.Paseo, rec.LastActive)
			back := seated && seat.Verdict == "usable"
			// It runs again when it has left the stopped list and was
			// prompted since its care began: a list that merely misses
			// it (stopped_command had a bad moment) ends no care.
			ran := !atLimit[w.Paseo] && promptedSince(rec, w.Since)
			if back || ran {
				why := "its quota is back"
				if !back {
					why = "it is running again"
				}
				warned := w.WarnedFor != 0
				changed = true
				if err := a.careHandback(ctx, d, care, w, why, true); err != nil {
					say("%s: handing back to %s: %v (trying again)", care.ID, name, err)
					continue
				}
				if covering {
					care.Outbox = append(care.Outbox, careEvent{Kind: "returned", Paseo: w.Paseo, Title: w.Title, Why: why, Warned: warned})
				}
				say("%s: handed back to %s (%s)", care.ID, name, why)
				continue
			}
			if !covering {
				continue
			}
			timed := seated && seat.AvailableAt != nil
			switch {
			case timed && w.WarnedFor == 0 && *seat.AvailableAt-nowU <= careLead.Seconds():
				w.WarnedFor = *seat.AvailableAt
				care.Outbox = append(care.Outbox, careEvent{Kind: "warn", Paseo: w.Paseo, Title: w.Title, When: resetText(unixTime(*seat.AvailableAt), now)})
				changed = true
				say("%s: warned the care-taker that %s's quota returns %s", care.ID, name, resetText(unixTime(*seat.AvailableAt), now))
			case w.WarnedFor != 0 && nowU > w.WarnedFor+careSlack.Seconds() && (!timed || *seat.AvailableAt > w.WarnedFor+careSlack.Seconds()):
				// The reset it was warned of passed and the ward is still
				// blocked (another window holds it): the care goes on.
				e := careEvent{Kind: "still", Paseo: w.Paseo, Title: w.Title}
				if timed {
					e.When = resetText(unixTime(*seat.AvailableAt), now)
				}
				w.WarnedFor = 0
				care.Outbox = append(care.Outbox, e)
				changed = true
				say("%s: %s is still out of quota; told the care-taker to go on", care.ID, name)
			}
		}
		if n := len(care.Outbox); n > 0 {
			if err := a.careFlush(ctx, care, atLimit); err != nil {
				say("%s: telling %s: %v (trying again)", care.ID, caretakerName(care.Caretaker), err)
			} else if len(care.Outbox) < n {
				changed = true
			}
		}
		if care.Done == "" && !care.active() {
			care.Done = a.stamp()
			changed = true
			say("%s: no ward remains", care.ID)
		}
	}
	if changed {
		if err := a.careSave(cares); err != nil {
			return true, lines, err
		}
	}
	return changed, lines, nil
}

// promptedSince reports whether the agent of rec got a prompt after stamp.
// A record or a stamp without a readable time counts as prompted, so the
// stopped list alone decides.
func promptedSince(rec ident.PaseoAgent, stamp string) bool {
	at, err1 := time.Parse(time.RFC3339Nano, rec.LastUserMessageAt)
	since, err2 := time.Parse(time.RFC3339, stamp)
	return err1 != nil || err2 != nil || at.After(since)
}

// caretakerLoop runs caretakerTick every careEvery.
func (s *server) caretakerLoop(ctx context.Context) {
	t := time.NewTicker(careEvery)
	defer t.Stop()
	for {
		app, _, _ := s.userApp()
		cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		changed, lines, err := app.caretakerTick(cctx)
		cancel()
		for _, l := range lines {
			fmt.Fprintf(s.logger, "agent-desk: care %s\n", l)
		}
		if err != nil {
			fmt.Fprintf(s.logger, "agent-desk: care-takers: %v\n", err)
		}
		if changed {
			s.expireQuota()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
