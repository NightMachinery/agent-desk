// Package codexgate sends Codex logins and rules to a gate: a program on
// another machine that passes Codex requests on to ChatGPT, for programs
// that never see a login. This machine keeps the logins and renews them; the
// gate gets only access tokens, which end by themselves, and the rules that
// say which program may use which account, and how much of it.
package codexgate

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/reserve"
)

var (
	nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	hostRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
)

// Where is the gate the setting codex.gate names.
type Where struct {
	Host   string // as ssh knows it; "" when there is no gate
	Paused bool   // no program may use any account
}

// ParseWhere reads codex.gate: "off", a host, or a host and "paused".
func ParseWhere(value string) (Where, error) {
	f := strings.Fields(value)
	switch {
	case len(f) == 0 || len(f) == 1 && f[0] == "off":
		return Where{}, nil
	case len(f) > 2 || len(f) == 2 && f[1] != "paused" || !hostRE.MatchString(f[0]) || f[0] == "off":
		return Where{}, fmt.Errorf("codex.gate is off, a machine's ssh name, or that name and paused (vps paused), not %q", value)
	}
	return Where{Host: f[0], Paused: len(f) == 2}, nil
}

// Program is one program at the gate.
type Program struct {
	Name string `json:"name"`
	// Accounts it may use, by alias, the first one with room first.
	Accounts []string `json:"accounts"`
	// Wait: it stays with its first account and waits when that is spent,
	// instead of moving on to the next.
	Wait bool `json:"wait,omitempty"`
	// Strict: the gate passes on only what it knows Codex to send, instead of
	// everything but what it knows to be harmful.
	Strict bool `json:"strict,omitempty"`
	Paused bool `json:"paused,omitempty"`
}

// ParsePrograms reads codex.programs: programs separated by semicolons, each
// a name, a colon, and its accounts in order; the words wait, strict and
// paused may follow. "mac: plus wait; bot: cis fm". "off" is no program.
func ParsePrograms(value string) ([]Program, error) {
	out := []Program{}
	if v := strings.TrimSpace(value); v == "" || v == "off" {
		return out, nil
	}
	for _, part := range strings.Split(value, ";") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		name, rest, ok := strings.Cut(part, ":")
		name = strings.TrimSpace(name)
		if !ok || !nameRE.MatchString(name) {
			return nil, fmt.Errorf("codex.programs: %q: write a program as name: account account (lower-case letters, digits, hyphens)", strings.TrimSpace(part))
		}
		if slices.ContainsFunc(out, func(p Program) bool { return p.Name == name }) {
			return nil, fmt.Errorf("codex.programs names %s twice", name)
		}
		p := Program{Name: name, Accounts: []string{}}
		for _, w := range strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' }) {
			switch {
			case w == "wait":
				p.Wait = true
			case w == "strict":
				p.Strict = true
			case w == "paused":
				p.Paused = true
			case !nameRE.MatchString(w):
				return nil, fmt.Errorf("codex.programs: %s: %q is not an account's name", name, w)
			case slices.Contains(p.Accounts, w):
				return nil, fmt.Errorf("codex.programs: %s names account %s twice", name, w)
			default:
				p.Accounts = append(p.Accounts, w)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Rules is the document the gate works by. An account it does not list for a
// program is not allowed there.
type Rules struct {
	Revision int64                   `json:"revision"`
	Paused   bool                    `json:"paused"`
	Programs map[string]ProgramRules `json:"programs"`
}

// ProgramRules are one program's.
type ProgramRules struct {
	Paused    bool    `json:"paused"`
	WhenSpent string  `json:"when_spent"` // move or wait
	Accounts  []Grant `json:"accounts"`
	Strict    bool    `json:"strict,omitempty"` // only when set: an older gate refuses a field it does not know
}

// Grant lets a program use an account until that much of a window is used,
// by whoever; 100 is no limit.
type Grant struct {
	Name   string `json:"name"`
	Weekly int    `json:"weekly"`
	Short  int    `json:"short"`
}

// Plan is what the settings ask of the gate.
type Plan struct {
	Where    Where
	Programs []Program
	Kept     reserve.Set // the shares kept free, quota.reserve
}

// ParsePlan reads codex.gate and codex.programs, with the reserve.
func ParsePlan(where, programs string, kept reserve.Set) (Plan, error) {
	p := Plan{Kept: kept}
	var err error
	if p.Where, err = ParseWhere(where); err != nil {
		return p, err
	}
	p.Programs, err = ParsePrograms(programs)
	return p, err
}

// StopAt is how much of an account's window ("weekly" or "5h") may be used,
// by whoever, before a program stops, and the entry of the reserve that says
// so ("" when none does, which is 100).
func (p Plan) StopAt(program, alias, window string, now time.Time) (int, string) {
	e, ok := p.Kept.For("codex:"+alias, p.Where.Host, program, window, now)
	if !ok {
		return 100, ""
	}
	return max(1, int(100-e.Pct)), e.Name()
}

// Rules resolves the plan into the gate's document, without a revision.
func (p Plan) Rules(now time.Time) Rules {
	r := Rules{Paused: p.Where.Paused, Programs: map[string]ProgramRules{}}
	for _, prog := range p.Programs {
		pr := ProgramRules{Paused: prog.Paused, WhenSpent: "move", Accounts: []Grant{}, Strict: prog.Strict}
		if prog.Wait {
			pr.WhenSpent = "wait"
		}
		for _, acc := range prog.Accounts {
			g := Grant{Name: acc}
			g.Weekly, _ = p.StopAt(prog.Name, acc, "weekly", now)
			g.Short, _ = p.StopAt(prog.Name, acc, "5h", now)
			pr.Accounts = append(pr.Accounts, g)
		}
		r.Programs[prog.Name] = pr
	}
	return r
}

// Accounts are the aliases some program may use, in name order: the only
// ones whose tokens the gate gets.
func (p Plan) Accounts() []string {
	var out []string
	for _, prog := range p.Programs {
		out = append(out, prog.Accounts...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Words are what ParsePrograms reads as more than an account's name.
var Words = []string{"wait", "strict", "paused"}

// String writes the place in codex.gate's form.
func (w Where) String() string {
	switch {
	case w.Host == "":
		return "off"
	case w.Paused:
		return w.Host + " paused"
	}
	return w.Host
}

// FormatPrograms writes programs in codex.programs' form.
func FormatPrograms(programs []Program) string {
	if len(programs) == 0 {
		return "off"
	}
	var out []string
	for _, p := range programs {
		words := append([]string{p.Name + ":"}, p.Accounts...)
		if p.Wait {
			words = append(words, "wait")
		}
		if p.Strict {
			words = append(words, "strict")
		}
		if p.Paused {
			words = append(words, "paused")
		}
		out = append(out, strings.Join(words, " "))
	}
	return strings.Join(out, "; ")
}
