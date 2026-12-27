package cli

// The Codex gate: programs on another machine use this machine's Codex
// accounts through a gate there, and never see a login
// (internal/codexgate). Three settings say everything: codex.gate where it
// is, codex.programs which program may use which accounts, and
// quota.reserve how much of each stays free. The sync hub's server keeps the
// logins renewed and the gate in line.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/codexgate"
	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/reserve"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

const (
	gateTick = time.Minute
	// gateEvery is how often the gate is looked at when nothing changed here.
	gateEvery = 5 * time.Minute
	gateLimit = 5 * time.Minute
)

// gateMemory is what the hub remembers of the gate
// (<desk>/codex-gate.json); Tried is the digest the last pass went by.
type gateMemory struct {
	codexgate.Memory
	Tried string `json:"tried,omitempty"`
}

func (a *App) gatePath() string { return filepath.Join(a.Home, "codex-gate.json") }

func (a *App) loadGate() (gateMemory, error) {
	var m gateMemory
	b, err := os.ReadFile(a.gatePath())
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if json.Unmarshal(b, &m) != nil {
		return gateMemory{}, nil // unreadable: the next pass sends everything again
	}
	return m, nil
}

func (a *App) saveGate(m gateMemory) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.gatePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.gatePath())
}

// gatePlan reads the settings the gate goes by.
func (a *App) gatePlan(d *desk.Desk) (codexgate.Plan, error) {
	r, err := a.settings(d)
	if err != nil {
		return codexgate.Plan{}, err
	}
	value := func(key string) string {
		v, _ := r.Resolve(key, "", settings.Any)
		return v
	}
	kept, err := reserve.Parse(value("quota.reserve"))
	if err != nil {
		return codexgate.Plan{}, err
	}
	return codexgate.ParsePlan(value("codex.gate"), value("codex.programs"), kept)
}

// gatePass brings the gate in line when something changed or it was not
// looked at for a while. It reports whether a pass ran.
func (a *App) gatePass(ctx context.Context, plan codexgate.Plan) (gateMemory, bool, error) {
	unlock, err := a.deskLockDir("codex-gate.lock")
	if err != nil {
		return gateMemory{}, false, err
	}
	defer unlock()
	m, err := a.loadGate()
	if err != nil {
		return m, false, err
	}
	now := a.Now()
	want := plan.Digest(now)
	if m.Tried == want && now.Sub(m.At) < gateEvery {
		return m, false, nil
	}
	pass := codexgate.Pass{Client: codexgate.Client{Host: plan.Where.Host, SSH: a.Env.Getenv("AGENT_DESK_SSH")},
		Home: a.codexHome(), Now: a.Now, Renewer: codexacct.Renewer{Now: a.Now}, Apps: a.GateApps}
	m.Memory, err = pass.Run(ctx, plan, m.Memory)
	m.Tried = want
	return m, true, errors.Join(err, a.saveGate(m))
}

// gateLoop keeps the gate in line, on the sync hub.
func (s *server) gateLoop(ctx context.Context) {
	tick := time.NewTicker(gateTick)
	defer tick.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		app, _, _ := s.userApp()
		c, _ := app.config()
		if c.Sync.Hub != "" && c.Sync.Hub != app.Host {
			continue
		}
		d, _, err := s.storedDesk()
		if err != nil {
			continue
		}
		s.keepForPush(ctx, app, d)
		var said []string
		plan, err := app.gatePlan(d)
		switch {
		case err != nil:
			said = append(said, err.Error())
		case plan.Where.Host == "":
			continue
		default:
			pctx, cancel := context.WithTimeout(ctx, gateLimit)
			m, ran, err := app.gatePass(pctx, plan)
			cancel()
			if !ran && err == nil {
				continue
			}
			if err != nil {
				said = append(said, err.Error())
			}
			said = append(said, gateProblems(m.Memory)...)
		}
		if now := strings.Join(said, "; "); now != last {
			if last = now; now == "" {
				now = "in step"
			}
			fmt.Fprintf(s.logger, "agent-desk: Codex gate: %s\n", now)
		}
	}
}

// gateProblems lists what is wrong with accounts, in name order.
func gateProblems(m codexgate.Memory) []string {
	var out []string
	for alias, why := range m.Problems {
		out = append(out, alias+": "+why)
	}
	sort.Strings(out)
	return out
}

// GateView is what the settings ask of the gate and what it last said.
type GateView struct {
	Host     string           `json:"host"`
	Paused   bool             `json:"paused"`
	Programs []GateProgram    `json:"programs"`
	Gate     codexgate.Memory `json:"gate"`
}

// GateProgram is one program with its accounts in order.
type GateProgram struct {
	Name     string        `json:"name"`
	Wait     bool          `json:"wait"`
	Strict   bool          `json:"strict"`
	Paused   bool          `json:"paused"`
	Accounts []GateAccount `json:"accounts"`
}

// GateAccount says at how many percent used the program stops on an account,
// and which entry of quota.reserve says so ("" for none).
type GateAccount struct {
	Name       string `json:"name"`
	Weekly     int    `json:"weekly"`
	WeeklyFrom string `json:"weekly_from,omitempty"`
	Short      int    `json:"short"`
	ShortFrom  string `json:"short_from,omitempty"`
}

func gateViewOf(plan codexgate.Plan, m codexgate.Memory, now time.Time) GateView {
	v := GateView{Host: plan.Where.Host, Paused: plan.Where.Paused, Programs: []GateProgram{}, Gate: m}
	for _, p := range plan.Programs {
		gp := GateProgram{Name: p.Name, Wait: p.Wait, Strict: p.Strict, Paused: p.Paused, Accounts: []GateAccount{}}
		for _, alias := range p.Accounts {
			acc := GateAccount{Name: alias}
			acc.Weekly, acc.WeeklyFrom = plan.StopAt(p.Name, alias, "weekly", now)
			acc.Short, acc.ShortFrom = plan.StopAt(p.Name, alias, "5h", now)
			gp.Accounts = append(gp.Accounts, acc)
		}
		v.Programs = append(v.Programs, gp)
	}
	return v
}

// cmdCodexGate is `agent-desk codex gate [--format json]`: it only shows.
func (a *App) cmdCodexGate(args []string) error {
	o, err := parse(args, nil, []string{"format"}, 0, 0)
	if err != nil {
		return err
	}
	d, err := a.load()
	if err != nil {
		return err
	}
	plan, err := a.gatePlan(d)
	if err != nil {
		return err
	}
	m, err := a.loadGate()
	if err != nil {
		return err
	}
	v := gateViewOf(plan, m.Memory, a.Now())
	if o.vals["format"] == "json" {
		return json.NewEncoder(a.Stdout).Encode(v)
	}
	if v.Host == "" {
		fmt.Fprintln(a.Stdout, "No gate is set (setting codex.gate is off).")
	} else {
		state := ""
		if v.Paused {
			state = ", paused"
		}
		fmt.Fprintf(a.Stdout, "Gate on %s%s\n", v.Host, state)
	}
	if len(v.Programs) == 0 {
		fmt.Fprintln(a.Stdout, "No program may use it (setting codex.programs is off).")
	}
	for _, p := range v.Programs {
		var notes []string
		if p.Wait {
			notes = append(notes, "waits when its account is spent")
		}
		if p.Strict {
			notes = append(notes, "strict: only what the gate knows")
		}
		if p.Paused {
			notes = append(notes, "paused")
		}
		if len(p.Accounts) == 0 {
			notes = append(notes, "no account")
		}
		note := ""
		if len(notes) > 0 {
			note = " (" + strings.Join(notes, ", ") + ")"
		}
		fmt.Fprintf(a.Stdout, "\n%s%s\n", p.Name, note)
		for _, acc := range p.Accounts {
			fmt.Fprintf(a.Stdout, "  %-12s stops at %s of the week, %s of the 5 hours\n", acc.Name,
				gateShare(acc.Weekly, acc.WeeklyFrom), gateShare(acc.Short, acc.ShortFrom))
		}
	}
	if m.At.IsZero() {
		return nil
	}
	fmt.Fprintf(a.Stdout, "\nLast look %s", m.At.Local().Format("Mon 15:04"))
	if m.Error != "" {
		fmt.Fprintf(a.Stdout, ": %s", m.Error)
	}
	fmt.Fprintln(a.Stdout)
	for _, p := range gateProblems(m.Memory) {
		fmt.Fprintf(a.Stdout, "  %s\n", p)
	}
	if m.State != nil {
		if m.State.Stopped {
			fmt.Fprintln(a.Stdout, "  the gate was stopped by its own switch")
		}
		for _, acc := range m.State.Accounts {
			trouble := ""
			if acc.Trouble != "" {
				trouble = ", " + acc.Trouble
			}
			fmt.Fprintf(a.Stdout, "  the gate holds %s until %s%s\n", acc.Name, time.Unix(acc.Expires, 0).Local().Format("2 Jan 15:04"), trouble)
		}
		for _, p := range m.State.Programs {
			if p.Blocked != "" {
				fmt.Fprintf(a.Stdout, "  %s is blocked: %s\n", p.Name, p.Blocked)
			}
		}
	}
	return nil
}

func gateShare(pct int, from string) string {
	if from == "" {
		return "100%"
	}
	return fmt.Sprintf("%d%% (%s)", pct, from)
}
