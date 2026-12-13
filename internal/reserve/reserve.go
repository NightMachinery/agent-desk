// Package reserve reads the setting quota.reserve: the share of some
// accounts' quota kept for the user's own chats, which never run through
// Paseo. Past it, the desk treats the account as spent for its agents.
//
// The value lists accounts by agent-quotas id, separated by commas or
// spaces. "codex:cis" keeps the default 10% of each of its windows;
// "codex:cis=15" keeps 15%; "codex:cis/weekly=20" sets one window ("5h",
// "weekly") apart from the rest. "off" or "none" keeps nothing.
package reserve

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Default is the share kept when an account is named without one.
const Default = 10.0

// Max is the largest share an account may keep: past it, agents would get
// less than half of the account.
const Max = 50.0

// Spec is one account's reserve: All for every window, Window per window
// (overriding All). A window neither covers keeps nothing.
type Spec struct {
	All    float64            `json:"all,omitempty"`
	Window map[string]float64 `json:"window,omitempty"`
}

// Pct is the share kept of a window, 0 for none.
func (s Spec) Pct(window string) float64 {
	if p, ok := s.Window[window]; ok {
		return p
	}
	return s.All
}

// String writes the spec back in the setting's form, for account id.
func (s Spec) String(id string) string {
	var parts []string
	if s.All > 0 {
		parts = append(parts, id+"="+num(s.All))
	}
	var ws []string
	for w := range s.Window {
		ws = append(ws, w)
	}
	sort.Strings(ws)
	for _, w := range ws {
		parts = append(parts, id+"/"+w+"="+num(s.Window[w]))
	}
	return strings.Join(parts, ", ")
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Parse reads the setting's value into each account's spec.
func Parse(value string) (map[string]Spec, error) {
	out := map[string]Spec{}
	v := strings.TrimSpace(value)
	if v == "" || v == "off" || v == "none" {
		return out, nil
	}
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		name, pct := f, Default
		if i := strings.IndexByte(f, '='); i >= 0 {
			name = f[:i]
			p, err := strconv.ParseFloat(f[i+1:], 64)
			if err != nil || p < 0 || p > Max {
				return nil, fmt.Errorf("quota.reserve: %q: the share is a percent from 0 to %s", f, num(Max))
			}
			pct = p
		}
		id, window, _ := strings.Cut(name, "/")
		if !strings.Contains(id, ":") || strings.HasPrefix(id, ":") || strings.HasSuffix(id, ":") {
			return nil, fmt.Errorf("quota.reserve: %q: name an account as agent-quotas does (codex:cis, claude:work)", f)
		}
		s := out[id]
		if window == "" {
			s.All = pct
		} else {
			if s.Window == nil {
				s.Window = map[string]float64{}
			}
			s.Window[window] = pct
		}
		out[id] = s
	}
	return out, nil
}

// Format writes specs as the setting's value, accounts in name order.
func Format(specs map[string]Spec) string {
	var ids []string
	for id := range specs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var parts []string
	for _, id := range ids {
		if s := specs[id].String(id); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return "off"
	}
	return strings.Join(parts, ", ")
}
