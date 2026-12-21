package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

// Peers copy the hub's Paseo settings. Each Mac runs its own Paseo daemon
// with its own config.json, so a setting changed on the hub (from the desk's
// Settings or by hand) leaves the others behind. With the desk setting
// paseo.share on, the hub sends the values of paseoShared with its stopped
// agents list (stoppedsync.go), which every peer fetches each minute; a peer
// whose values differ sets them through `paseo daemon config`, which saves
// its config.json and reloads its daemon, and its next list says how that
// went, so the hub's Settings show each Mac in step or not. A peer away for
// a while catches up on its first exchange back.
//
// Only portable settings are copied: what agents do and which tools they
// get. Listen addresses, relay, CORS, hostnames, provider commands, profiles,
// plugins and git limits stay each machine's own, since they hold paths or
// suit one machine. A value the hub leaves unset is unset on the peer too,
// back to Paseo's default.
var paseoShared = []string{
	"agents.defaultSendBehavior",
	"agents.resumeOnStartup",
	"agents.resumePrompt",
	"agents.idleRuntimeCleanup",
	"agents.metadataGeneration",
	"agents.catalogRefreshTimeoutMs",
	"daemon.appendSystemPrompt",
	"daemon.mcp.enabled",
	"daemon.mcp.injectIntoAgents",
	"daemon.tools.enabled",
	"daemon.tools.groups.orchestration",
	"daemon.tools.groups.schedules",
	"daemon.tools.groups.changeRequests",
	"daemon.tools.groups.browser",
	"daemon.browserTools.enabled",
	"daemon.usage.enabled",
	"daemon.autoArchiveAfterMerge",
	"daemon.enableTerminalAgentHooks",
	"daemon.workspaceSplitSync",
}

// paseoRetry is how long a peer waits before trying again the same hub
// values that failed to apply.
const paseoRetry = 30 * time.Minute

// paseoShare is what a machine's list says about its Paseo settings.
type paseoShare struct {
	// Follow: the hub asks its peers to copy Values (paseo.share is on).
	Follow bool `json:"follow,omitempty"`
	// Values are the settings of paseoShared set in its config.json.
	Values map[string]json.RawMessage `json:"values,omitempty"`
	Error  string                     `json:"error,omitempty"`
	// Pass is a peer's last pass at copying the hub's values.
	Pass *paseoPass `json:"pass,omitempty"`
}

// paseoPass is one pass at copying the hub's settings.
type paseoPass struct {
	At      time.Time `json:"at"`
	From    string    `json:"from"`
	InStep  bool      `json:"in_step"`
	Changed []string  `json:"changed,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// paseoSharedValues reads the settings of paseoShared from config.json: the
// set ones, each as compact JSON.
func (a *App) paseoSharedValues() (map[string]json.RawMessage, error) {
	b, err := os.ReadFile(filepath.Join(a.paseoHome(), "config.json"))
	if os.IsNotExist(err) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	var conf map[string]any
	if err := json.Unmarshal(b, &conf); err != nil {
		return nil, fmt.Errorf("%s/config.json: %v", a.paseoHome(), err)
	}
	out := map[string]json.RawMessage{}
	for _, p := range paseoShared {
		var v any = conf
		for _, seg := range strings.Split(p, ".") {
			m, ok := v.(map[string]any)
			if !ok {
				v = nil
				break
			}
			v = m[seg]
		}
		if v == nil {
			continue
		}
		raw, _ := json.Marshal(v) // map keys sorted: equal values compare equal
		out[p] = raw
	}
	return out, nil
}

// prefOn reports whether the classless on/off setting key is on.
func (a *App) prefOn(d *desk.Desk, key string) bool {
	r, err := a.settings(d)
	if err != nil {
		return false
	}
	v, _ := r.Resolve(key, "", settings.Any)
	return v == "on"
}

// ownPaseoShare is this machine's part of its list.
func (s *server) ownPaseoShare(a *App, d *desk.Desk) paseoShare {
	var sh paseoShare
	if vals, err := a.paseoSharedValues(); err != nil {
		sh.Error = err.Error()
	} else {
		sh.Values = vals
	}
	sh.Follow = d != nil && a.prefOn(d, "paseo.share")
	s.paseoMu.Lock()
	if s.paseoPass != nil {
		p := *s.paseoPass
		sh.Pass = &p
	}
	s.paseoMu.Unlock()
	return sh
}

// paseoDiff lists the settings where have differs from want, sorted.
func paseoDiff(want, have map[string]json.RawMessage) []string {
	var out []string
	for _, p := range paseoShared {
		w, wok := want[p]
		h, hok := have[p]
		if wok != hok || (wok && string(w) != string(h)) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func paseoValuesKey(vals map[string]json.RawMessage) string {
	b, _ := json.Marshal(vals)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// paseoSetArgs is the `paseo daemon config` command that makes path hold
// raw (JSON; nil unsets it).
func paseoSetArgs(path string, raw json.RawMessage) []string {
	if raw == nil {
		return []string{"daemon", "config", "unset", path}
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return []string{"daemon", "config", "set", path, str, "--string"}
	}
	return []string{"daemon", "config", "set", path, string(raw)}
}

// followPaseo is a peer's pass: when the hub's list asks to be followed,
// set the shared settings that differ here.
func (s *server) followPaseo(ctx context.Context, a *App, hub string, lists []stoppedList) {
	var want *paseoShare
	for _, l := range lists {
		if l.Host == hub && l.Paseo != nil {
			want = l.Paseo
		}
	}
	if want == nil || !want.Follow || want.Error != "" || want.Values == nil {
		return
	}
	have, err := a.paseoSharedValues()
	key := paseoValuesKey(want.Values)
	pass := paseoPass{At: time.Now(), From: hub}
	var diff []string
	if err == nil {
		diff = paseoDiff(want.Values, have)
	}
	s.paseoMu.Lock()
	last, tried := s.paseoPass, s.paseoTried
	s.paseoMu.Unlock()
	switch {
	case err != nil:
		pass.Error = err.Error()
	case len(diff) == 0:
		if last != nil && last.InStep && last.From == hub {
			return // nothing new to say
		}
		pass.InStep = true
	case tried == key && last != nil && last.Error != "" && time.Since(last.At) < paseoRetry:
		return // the same values failed lately: wait before trying again
	default:
		var errs []string
		for _, p := range diff {
			out, err := a.runExt(ctx, nil, "paseo", paseoSetArgs(p, want.Values[p])...)
			if err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v: %s", p, err, lastLine(out)))
				continue
			}
			pass.Changed = append(pass.Changed, p)
		}
		pass.Error = strings.Join(errs, "; ")
		pass.InStep = len(errs) == 0
		fmt.Fprintf(s.logger, "agent-desk: Paseo settings from %s: set %s%s\n", hub,
			strings.Join(pass.Changed, ", "), map[bool]string{true: "", false: "; failed: " + pass.Error}[pass.Error == ""])
	}
	s.paseoMu.Lock()
	s.paseoPass = &pass
	if pass.Error != "" {
		s.paseoTried = key
	} else {
		s.paseoTried = ""
	}
	s.paseoMu.Unlock()
	s.quotaMu.Lock()
	s.quotaAt = time.Time{} // the next list carries the pass
	s.quotaMu.Unlock()
	s.stoppedDirty.Store(true)
}

// apiPaseoShare is GET api/paseo-share: whether peers copy this machine's
// Paseo settings, what is copied, and how each machine stands.
func (s *server) apiPaseoShare(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	out := map[string]any{"host": app.Host, "paths": paseoShared}
	d, _, err := s.storedDesk()
	if err == nil {
		own := s.ownPaseoShare(app, d)
		out["follow"] = own.Follow
		out["values"] = own.Values
		if own.Error != "" {
			out["error"] = own.Error
		}
	}
	c, _ := app.config()
	out["hub"] = c.Sync.Hub
	type machine struct {
		Host   string     `json:"host"`
		Age    float64    `json:"age"`
		Differ []string   `json:"differ,omitempty"`
		Pass   *paseoPass `json:"pass,omitempty"`
		Error  string     `json:"error,omitempty"`
	}
	own, _ := app.paseoSharedValues()
	ms := []machine{}
	for _, l := range s.remoteLists() {
		m := machine{Host: l.Host, Age: l.Age}
		if l.Paseo != nil {
			m.Pass, m.Error = l.Paseo.Pass, l.Paseo.Error
			if l.Paseo.Values != nil && own != nil {
				m.Differ = paseoDiff(own, l.Paseo.Values)
			}
		}
		ms = append(ms, m)
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].Host < ms[j].Host })
	out["machines"] = ms
	writeJSON(w, out)
}
