package cli

// The dashboard's Codex page: GET api/gate shows what the settings ask
// of the gate and what it last said; POST api/gate changes one thing and
// writes the setting it belongs to.

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/codexgate"
	"github.com/NightMachinery/agent-desk/internal/reserve"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

// gateShares is the share kept free of an account's two windows; Set when an
// entry for exactly this place stands, Until when that one ends.
type gateShares struct {
	Weekly float64    `json:"weekly"`
	Short  float64    `json:"short"`
	Set    bool       `json:"set"`
	Until  *time.Time `json:"until,omitempty"`
}

func sharesOf(kept reserve.Set, id, machine, app string, now time.Time) gateShares {
	w, _ := kept.For(id, machine, app, "weekly", now)
	s, _ := kept.For(id, machine, app, "5h", now)
	out := gateShares{Weekly: w.Pct, Short: s.Pct}
	for _, e := range []reserve.Entry{w, s} {
		if e.ID == id && e.Machine == machine && e.App == app {
			out.Set = true
			if !e.Until.IsZero() {
				until := e.Until
				out.Until = &until
			}
		}
	}
	return out
}

// GatePage is GET api/gate.
type GatePage struct {
	GateView
	// Here: this machine is the hub, which keeps the gate in line and knows
	// its state; Hub names it otherwise.
	Here     bool            `json:"here"`
	Hub      string          `json:"hub,omitempty"`
	Accounts []GatePageLogin `json:"accounts"`
	// Shares: what stays free for each program (by name) of each account.
	Shares map[string]map[string]gateShares `json:"shares"`
}

// GatePageLogin is one stored account, with the share of it kept everywhere.
type GatePageLogin struct {
	Alias string     `json:"alias"`
	Plan  string     `json:"plan,omitempty"`
	Kept  gateShares `json:"kept"`
}

func (s *server) apiGate(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	d, _ := s.load(w)
	if d == nil {
		return
	}
	plan, err := app.gatePlan(d)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	m, err := app.loadGate()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := app.Now()
	page := GatePage{GateView: gateViewOf(plan, m.Memory, now), Here: true, Accounts: []GatePageLogin{}, Shares: map[string]map[string]gateShares{}}
	if c, _ := app.config(); c.Sync.Hub != "" && c.Sync.Hub != app.Host {
		page.Here, page.Hub = false, c.Sync.Hub
	}
	accounts, _ := codexacct.List(app.codexHome())
	for _, acc := range accounts {
		page.Accounts = append(page.Accounts, GatePageLogin{Alias: acc.Alias, Plan: acc.Plan, Kept: sharesOf(plan.Kept, "codex:"+acc.Alias, "", "", now)})
	}
	for _, p := range plan.Programs {
		page.Shares[p.Name] = map[string]gateShares{}
		for _, alias := range p.Accounts {
			page.Shares[p.Name][alias] = sharesOf(plan.Kept, "codex:"+alias, plan.Where.Host, p.Name, now)
		}
	}
	writeJSON(w, page)
}

// gateAct is one change on the page.
type gateAct struct {
	Host   *string `json:"host"`   // host: the gate's machine, "" for none
	Paused bool    `json:"paused"` // pause, program
	// program: its accounts in order.
	Program  string   `json:"program"`
	Accounts []string `json:"accounts"`
	Wait     bool     `json:"wait"`
	Strict   bool     `json:"strict"`
	// keep: the shares of Account kept free, for Program or everywhere; none
	// takes the entry away. Hours is how long it stands, 0 for good.
	Account string   `json:"account"`
	Weekly  *float64 `json:"weekly"`
	Short   *float64 `json:"short"`
	Hours   int      `json:"hours"`
}

// apiGateAct is POST api/gate: body.Action host, pause, program,
// program-remove or keep.
func (s *server) apiGateAct(app *App, body request) (any, error) {
	act := body.Gate
	if act == nil {
		return nil, usagef("the change is missing")
	}
	d, err := app.load()
	if err != nil {
		return nil, err
	}
	plan, err := app.gatePlan(d)
	if err != nil {
		return nil, err
	}
	set := func(key, value string) error {
		_, err := s.apiPref(app, request{Key: key, Value: &value})
		return err
	}
	// An entry that has ended goes with the next change.
	plan.Kept = slices.DeleteFunc(plan.Kept, func(e reserve.Entry) bool { return !e.Until.IsZero() && !app.Now().Before(e.Until) })
	at := slices.IndexFunc(plan.Programs, func(p codexgate.Program) bool { return p.Name == act.Program })
	switch body.Action {
	case "host":
		if act.Host == nil {
			return nil, usagef("name the gate's machine")
		}
		host := strings.TrimSpace(*act.Host)
		if host == "" {
			host = "off"
		}
		where, err := codexgate.ParseWhere(host)
		if err != nil {
			return nil, err
		}
		where.Paused = where.Host != "" && plan.Where.Paused
		return map[string]string{}, set("codex.gate", where.String())
	case "pause":
		if plan.Where.Host == "" {
			return nil, usagef("no gate is set")
		}
		plan.Where.Paused = act.Paused
		return map[string]string{}, set("codex.gate", plan.Where.String())
	case "program":
		p := codexgate.Program{Name: act.Program, Accounts: act.Accounts, Wait: act.Wait, Strict: act.Strict, Paused: act.Paused}
		if at >= 0 {
			plan.Programs[at] = p
		} else {
			plan.Programs = append(plan.Programs, p)
		}
		value := codexgate.FormatPrograms(plan.Programs)
		// A name that is one of the setting's words would change its meaning.
		if back, err := codexgate.ParsePrograms(value); err != nil {
			return nil, err
		} else if codexgate.FormatPrograms(back) != value || len(back) != len(plan.Programs) ||
			slices.ContainsFunc(act.Accounts, func(a string) bool { return slices.Contains(codexgate.Words, a) }) {
			return nil, usagef("%s cannot be an account's name here", strings.Join(codexgate.Words, ", "))
		}
		return map[string]string{}, set("codex.programs", value)
	case "program-remove":
		if at < 0 {
			return nil, usagef("no program %q", act.Program)
		}
		plan.Programs = slices.Delete(plan.Programs, at, at+1)
		if err := set("codex.programs", codexgate.FormatPrograms(plan.Programs)); err != nil {
			return nil, err
		}
		kept := slices.DeleteFunc(slices.Clone(plan.Kept), func(e reserve.Entry) bool {
			return e.Machine == plan.Where.Host && e.App == act.Program
		})
		if len(kept) == len(plan.Kept) {
			return map[string]string{}, nil
		}
		return map[string]string{}, set("quota.reserve", reserve.Format(kept))
	case "keep":
		if err := codexacct.ValidAlias(act.Account); err != nil {
			return nil, err
		}
		if (act.Weekly == nil) != (act.Short == nil) || act.Hours < 0 {
			return nil, usagef("give a share for both windows, or for none")
		}
		e := reserve.Entry{ID: "codex:" + act.Account}
		if act.Program != "" {
			if at < 0 {
				return nil, usagef("no program %q", act.Program)
			}
			e.Machine, e.App = plan.Where.Host, act.Program
			if e.Machine == "" {
				return nil, usagef("name the gate's machine first")
			}
		}
		if act.Hours > 0 {
			e.Until = app.Now().UTC().Add(time.Duration(act.Hours) * time.Hour).Truncate(time.Minute)
		}
		kept := slices.DeleteFunc(slices.Clone(plan.Kept), func(o reserve.Entry) bool {
			return o.ID == e.ID && o.Machine == e.Machine && o.App == e.App
		})
		if act.Weekly != nil {
			w, s := e, e
			w.Pct, s.Pct = *act.Weekly, *act.Short
			if w.Pct == s.Pct {
				kept = append(kept, w)
			} else {
				w.Window, s.Window = "weekly", "5h"
				kept = append(kept, w, s)
			}
		}
		value := reserve.Format(kept)
		if err := settings.Check("quota.reserve", value); err != nil {
			return nil, err
		}
		return map[string]string{}, set("quota.reserve", value)
	}
	return nil, usagef("action is host, pause, program, program-remove or keep, not %q", body.Action)
}
