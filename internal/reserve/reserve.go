// Package reserve reads the setting quota.reserve: the share of some
// accounts' quota kept free for the user's own chats. Past it, the desk
// treats the account as spent for its agents, and the Codex gate for the
// programs it serves. It does not matter who used the rest.
//
// The value lists entries separated by commas or spaces. "codex:cis" keeps
// the default 10% of each of the account's windows, "codex:cis=15" 15%, and
// "codex:all=5" is every Codex account. An entry can be about less:
//
//	codex:cis/weekly=20        one window ("5h", "weekly")
//	codex:cis@scion=0          one machine
//	codex:cis@vps.bot=0        one app at the Codex gate on a machine
//	codex:cis@vps.bot=0~2026-12-31T18:00Z   until then
//
// The most specific entry counts: an app's before a machine's, a machine's
// before one for everywhere; then an account's before all, then a window's.
// "off" or "none" keeps nothing.
package reserve

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Default is the share kept when an account is named without one.
const Default = 10.0

// Max is the largest share an account may keep: past it, agents would get
// less than half of the account. One app may be kept to less (MaxApp).
const (
	Max    = 50.0
	MaxApp = 99.0
)

// All is the account's name that stands for each account of a provider.
const All = "all"

const untilForm = "2006-01-02T15:04Z07:00"

var (
	machineRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	appRE     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
)

// Entry is one entry of the setting. An empty Machine, App or Window stands
// for any.
type Entry struct {
	ID      string    `json:"id"` // agent-quotas' account id, or provider:all
	Machine string    `json:"machine,omitempty"`
	App     string    `json:"app,omitempty"`
	Window  string    `json:"window,omitempty"`
	Pct     float64   `json:"pct"`
	Until   time.Time `json:"until,omitzero"`
}

// Name is the entry without its share.
func (e Entry) Name() string {
	s := e.ID
	if e.Machine != "" {
		s += "@" + e.Machine
	}
	if e.App != "" {
		s += "." + e.App
	}
	if e.Window != "" {
		s += "/" + e.Window
	}
	return s
}

// String is the entry in the setting's form.
func (e Entry) String() string {
	s := e.Name() + "=" + num(e.Pct)
	if !e.Until.IsZero() {
		s += "~" + e.Until.UTC().Format(untilForm)
	}
	return s
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func (e Entry) all() bool { return strings.HasSuffix(e.ID, ":"+All) }

// rank orders the entries that apply to one case.
func (e Entry) rank() int {
	r := 0
	for i, set := range []bool{e.Window != "", !e.all(), e.Machine != "", e.App != ""} {
		if set {
			r += 1 << i
		}
	}
	return r
}

// Set is the setting's entries.
type Set []Entry

// For is the entry that counts for an account's window, on a machine and for
// an app there ("" when it is about no app); ok is false when none does.
func (s Set) For(id, machine, app, window string, now time.Time) (Entry, bool) {
	var best Entry
	found := false
	provider, _, _ := strings.Cut(id, ":")
	is := func(set, got string) bool { return set == "" || set == got }
	for _, e := range s {
		if e.ID != id && e.ID != provider+":"+All || !is(e.Machine, machine) || !is(e.App, app) || !is(e.Window, window) ||
			!e.Until.IsZero() && !now.Before(e.Until) {
			continue
		}
		if !found || e.rank() > best.rank() {
			best, found = e, true
		}
	}
	return best, found
}

// Agents is the entries that count for a machine's own agents now, the most
// specific first: the first that matches an account's window is the one For
// picks.
func (s Set) Agents(machine string, now time.Time) []Entry {
	out := []Entry{}
	for _, e := range s {
		if e.App == "" && (e.Machine == "" || e.Machine == machine) && (e.Until.IsZero() || now.Before(e.Until)) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].rank() > out[j].rank() })
	return out
}

// Parse reads the setting's value.
func Parse(value string) (Set, error) {
	out := Set{}
	v := strings.TrimSpace(value)
	if v == "" || v == "off" || v == "none" {
		return out, nil
	}
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		bad := func(why string, args ...any) error {
			return fmt.Errorf("quota.reserve: %q: %s", f, fmt.Sprintf(why, args...))
		}
		e := Entry{Pct: Default}
		name, until, timed := strings.Cut(f, "~")
		if timed {
			t, err := time.Parse(untilForm, until)
			if err != nil {
				return nil, bad("write the end as 2026-12-31T18:00Z")
			}
			e.Until = t.UTC()
		}
		name, share, given := strings.Cut(name, "=")
		var cut bool
		if name, e.Window, cut = strings.Cut(name, "/"); cut && e.Window == "" {
			return nil, bad("name a window after the /, such as weekly or 5h")
		}
		var place string
		if e.ID, place, cut = strings.Cut(name, "@"); cut {
			var app bool
			if e.Machine, e.App, app = strings.Cut(place, "."); !machineRE.MatchString(e.Machine) || app && !appRE.MatchString(e.App) {
				return nil, bad("after the @ comes a machine, or a machine, a dot and an app there (vps.bot)")
			}
		}
		if !strings.Contains(e.ID, ":") || strings.HasPrefix(e.ID, ":") || strings.HasSuffix(e.ID, ":") {
			return nil, bad("name an account as agent-quotas does (codex:cis, claude:work)")
		}
		if given {
			most := Max
			if e.App != "" {
				most = MaxApp
			}
			p, err := strconv.ParseFloat(strings.TrimSuffix(share, "%"), 64)
			if err != nil || !(p >= 0 && p <= most) {
				return nil, bad("the share is a percent from 0 to %s", num(most))
			}
			e.Pct = p
		}
		// The last entry of a name counts, as it always did.
		if i := slices.IndexFunc(out, func(o Entry) bool { return o.Name() == e.Name() }); i >= 0 {
			out[i] = e
		} else {
			out = append(out, e)
		}
	}
	return out, nil
}

// Format writes the set as the setting's value, in name order.
func Format(s Set) string {
	if len(s) == 0 {
		return "off"
	}
	var parts []string
	for _, e := range s {
		parts = append(parts, e.String())
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}
