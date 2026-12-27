package cli

// Codex logins pushed from the sync hub. With the setting codex.push naming
// a machine, that machine needs no Codex login of its own: the hub renews
// every account early, and the machine fetches the access tokens over the
// desk sync once a minute and stores them where Codex reads a login
// (internal/codexacct, pushed.go). What renews a login never leaves the hub.
// The machine's own logins are kept aside and come back when the setting no
// longer names it. With the hub away, the tokens it has go on working until
// they end, at least a week after the hub was last there.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

// CodexPush is what a machine knows of pushed logins (<desk>/codex-push.json).
// It holds no token.
type CodexPush struct {
	// To: on the hub, the machines it keeps logins for.
	To []string `json:"to,omitempty"`
	// From: on such a machine, the hub.
	From string `json:"from,omitempty"`
	// At is when the hub last answered.
	At time.Time `json:"at,omitzero"`
	// Error: why the last fetch failed as a whole.
	Error string `json:"error,omitempty"`
	// Problems says what is wrong with an account, by alias.
	Problems map[string]string `json:"problems,omitempty"`
	// Renewals that failed on the hub, by alias.
	Renewals map[string]codexacct.FailedRenewal `json:"renewals,omitempty"`
}

// same leaves out At, which changes every minute.
func (p CodexPush) same(o CodexPush) bool {
	return slices.Equal(p.To, o.To) && p.From == o.From && p.Error == o.Error && maps.Equal(p.Problems, o.Problems)
}

// said is what is wrong, for the log.
func (p CodexPush) said() string {
	var out []string
	if p.Error != "" {
		out = append(out, p.Error)
	}
	for _, alias := range slices.Sorted(maps.Keys(p.Problems)) {
		out = append(out, alias+": "+p.Problems[alias])
	}
	return strings.Join(out, "; ")
}

func (a *App) codexPushPath() string { return filepath.Join(a.Home, "codex-push.json") }

func (a *App) loadCodexPush() CodexPush {
	var p CodexPush
	b, err := os.ReadFile(a.codexPushPath())
	if err != nil || json.Unmarshal(b, &p) != nil {
		return CodexPush{}
	}
	return p
}

// saveCodexPush keeps p, or drops the file when there is nothing to keep.
func (a *App) saveCodexPush(p CodexPush) error {
	if p.From == "" && len(p.To) == 0 {
		if err := os.Remove(a.codexPushPath()); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.codexPushPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.codexPushPath())
}

// codexPushTo is the machines codex.push names.
func (a *App) codexPushTo(d *desk.Desk) ([]string, error) {
	r, err := a.settings(d)
	if err != nil {
		return nil, err
	}
	v, _ := r.Resolve("codex.push", "", settings.Any)
	return settings.PushTo(v)
}

// codexPushFrom is the hub this machine gets its Codex logins from, "" when
// it keeps its own.
func (a *App) codexPushFrom(d *desk.Desk) (string, error) {
	c, err := a.config()
	if err != nil {
		return "", err
	}
	if !c.Sync.HubMode() || c.Sync.Hub == "" || c.Sync.Hub == a.Host {
		return "", nil
	}
	to, err := a.codexPushTo(d)
	if err != nil || !slices.Contains(to, a.Host) {
		return "", err
	}
	return c.Sync.Hub, nil
}

// renewForPush keeps every login here fresh while machines get them from
// this one, the hub.
func (a *App) renewForPush(ctx context.Context, d *desk.Desk, renewer codexacct.Renewer) (CodexPush, error) {
	was := a.loadCodexPush()
	to, err := a.codexPushTo(d)
	if err != nil {
		return was, err
	}
	to = slices.DeleteFunc(to, func(h string) bool { return h == a.Host })
	if len(to) == 0 && was.From == "" && len(was.To) == 0 {
		return was, nil
	}
	p := CodexPush{To: to, Problems: map[string]string{}, Renewals: was.Renewals}
	if len(to) > 0 {
		if p.Renewals == nil {
			p.Renewals = map[string]codexacct.FailedRenewal{}
		}
		accounts, err := codexacct.List(a.codexHome())
		if err != nil {
			return was, err
		}
		for _, acc := range accounts {
			if acc.Problem != "" || acc.Pushed {
				continue
			}
			if _, err := renewer.KeepFresh(ctx, a.codexHome(), acc.Alias, p.Renewals, a.Now()); err != nil {
				p.Problems[acc.Alias] = err.Error()
			} else if f, ok := p.Renewals[acc.Alias]; ok {
				p.Problems[acc.Alias] = f.Reason
			}
		}
	}
	return p, a.saveCodexPush(p)
}

// keepForPush is renewForPush on the server's timer.
func (s *server) keepForPush(ctx context.Context, app *App, d *desk.Desk) {
	was := app.loadCodexPush()
	ctx, cancel := context.WithTimeout(ctx, gateLimit)
	defer cancel()
	p, err := app.renewForPush(ctx, d, codexacct.Renewer{Now: app.Now})
	if err != nil {
		fmt.Fprintf(s.logger, "agent-desk: Codex logins for other machines: %v\n", err)
	}
	if !p.same(was) {
		fmt.Fprintf(s.logger, "agent-desk: Codex logins kept for [%s] %s\n", strings.Join(p.To, " "), p.said())
		s.expireQuota()
	}
}

// codexHandouts is the answer of GET /api/sync/codex-logins.
type codexHandouts struct {
	Logins []codexacct.Handout `json:"logins"`
	// Problems: accounts the hub has but cannot send, by alias.
	Problems map[string]string `json:"problems"`
}

// apiSyncCodexLogins: GET /api/sync/codex-logins, the access tokens of the
// hub's accounts for a machine codex.push names.
func (s *server) apiSyncCodexLogins(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	host, err := s.syncAuth(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	app, _, _ := s.userApp()
	d, _, err := s.storedDesk()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	c, err := app.config()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	to, err := app.codexPushTo(d)
	if err != nil || !c.Sync.HubMode() || c.Sync.Hub != app.Host || !slices.Contains(to, host) {
		jsonError(w, http.StatusForbidden, fmt.Sprintf("%s does not keep Codex logins for %s", app.Host, host))
		return
	}
	accounts, err := codexacct.List(app.codexHome())
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := codexHandouts{Logins: []codexacct.Handout{}, Problems: map[string]string{}}
	for _, acc := range accounts {
		h, ends, err := codexacct.HandoutOf(app.codexHome(), acc.Alias)
		switch {
		case err != nil:
			out.Problems[acc.Alias] = err.Error()
		case !ends.After(app.Now()):
			out.Problems[acc.Alias] = fmt.Sprintf("its login on %s has ended: sign in again there", app.Host)
		default:
			out.Logins = append(out.Logins, h)
		}
	}
	writeJSON(w, out)
}

// followCodexLogins brings this machine's Codex logins in line with the hub's
// when codex.push names it, and gives its own back when it no longer does. It
// reports whether a login changed.
func (a *App) followCodexLogins(ctx context.Context, d *desk.Desk) (CodexPush, bool, error) {
	was := a.loadCodexPush()
	hub, err := a.codexPushFrom(d)
	if err != nil {
		return was, false, err // the settings cannot be read: change nothing
	}
	home := a.codexHome()
	if hub == "" {
		if was.From == "" {
			return was, false, nil
		}
		changed, err := a.giveBack(home, nil)
		if err != nil {
			return was, changed, err
		}
		return CodexPush{}, changed, a.saveCodexPush(CodexPush{})
	}
	p := CodexPush{From: hub, At: was.At, Problems: map[string]string{}}
	got, err := a.fetchCodexLogins(ctx, hub)
	if err != nil {
		// What is here goes on working until it ends.
		p.Error, p.Problems = fmt.Sprintf("asking %s: %v", hub, err), was.Problems
		return p, false, a.saveCodexPush(p)
	}
	p.At = a.Now()
	changed := false
	there := map[string]bool{}
	for alias, why := range got.Problems {
		there[alias], p.Problems[alias] = true, why
	}
	for _, h := range got.Logins {
		there[h.Alias] = true
		took, err := codexacct.Take(home, h, a.Now())
		if err != nil {
			p.Problems[h.Alias] = err.Error()
		}
		changed = changed || took
	}
	back, err := a.giveBack(home, there)
	if err != nil {
		p.Error = err.Error()
	}
	return p, changed || back, a.saveCodexPush(p)
}

// giveBack gives this machine's own login back for every pushed account not
// in keep.
func (a *App) giveBack(home string, keep map[string]bool) (bool, error) {
	accounts, err := codexacct.List(home)
	if err != nil {
		return false, err
	}
	changed := false
	var errs []error
	for _, acc := range accounts {
		if !acc.Pushed || keep[acc.Alias] {
			continue
		}
		back, err := codexacct.GiveBack(home, acc.Alias)
		changed = changed || back
		errs = append(errs, err)
	}
	return changed, errors.Join(errs...)
}

func (a *App) fetchCodexLogins(ctx context.Context, hub string) (codexHandouts, error) {
	var got codexHandouts
	c, err := a.config()
	if err != nil {
		return got, err
	}
	token, err := a.syncToken()
	if err != nil {
		return got, err
	}
	for _, t := range a.syncTargets(c) {
		if t.Host == hub {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			return got, a.syncPeerFor(t, token).do(ctx, "GET", "/api/sync/codex-logins", nil, nil, "", &got)
		}
	}
	return got, fmt.Errorf("this desk does not sync with it")
}

// followPush is followCodexLogins on the server's timer.
func (s *server) followPush(ctx context.Context, app *App) {
	d, _, err := s.storedDesk()
	if err != nil {
		return
	}
	was := app.loadCodexPush()
	p, changed, err := app.followCodexLogins(ctx, d)
	if err != nil {
		fmt.Fprintf(s.logger, "agent-desk: Codex logins from the hub: %v\n", err)
	}
	if was.From == "" && p.From == "" {
		return // the hub, or a machine with its own logins
	}
	if !p.same(was) {
		switch {
		case p.From == "":
			fmt.Fprintf(s.logger, "agent-desk: Codex logins: this machine uses its own again\n")
		case p.said() == "":
			fmt.Fprintf(s.logger, "agent-desk: Codex logins from %s: in step\n", p.From)
		default:
			fmt.Fprintf(s.logger, "agent-desk: Codex logins from %s: %s\n", p.From, p.said())
		}
	}
	if changed {
		_ = app.writeCodexShell()
		app.refreshCodexQuota(ctx)
	}
	if changed || !p.same(was) {
		s.expireQuota()
	}
}

// codexForget drops alias's login here. One the hub sends would be back
// within a minute, so that is refused.
func (a *App) codexForget(ctx context.Context, alias string) (string, error) {
	accounts, err := codexacct.List(a.codexHome())
	if err != nil {
		return "", err
	}
	if from := a.loadCodexPush().From; from != "" && slices.ContainsFunc(accounts, func(acc codexacct.Account) bool { return acc.Alias == alias && acc.Pushed }) {
		return "", fmt.Errorf("%s sends %s the login of %s: forget it on %s, or take %s out of the setting codex.push", from, a.Host, alias, from, a.Host)
	}
	if err := codexacct.Remove(a.codexHome(), alias); err != nil {
		return "", err
	}
	_ = a.writeCodexShell()
	a.refreshCodexQuota(ctx)
	return fmt.Sprintf("Account %s is forgotten on %s.", alias, a.Host), nil
}
