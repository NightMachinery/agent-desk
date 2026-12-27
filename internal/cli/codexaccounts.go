package cli

// Several Codex (ChatGPT) accounts on one machine. Each is signed in once
// and kept as a snapshot beside the Codex home's live login
// (internal/codexacct); the active account is the one whose login is live,
// and Use makes another one active. The dashboard's Codex accounts dialog
// lists every machine's accounts, signs them in with Codex's device code
// (login.go, provider codex-account:<alias>) and switches the active one;
// `agent-desk codex` does the same from a terminal. Rotation
// (codexrotate.go) switches by itself when the active account runs out.
//
// A running Codex process keeps the account it started with, so a switch
// reaches only processes started afterwards: a Paseo agent after `paseo
// agent reload`, a terminal session after `codex resume`.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// CodexAccount is one stored account, with what agent-quotas last read of
// its quota (absent when it has not read it).
type CodexAccount struct {
	codexacct.Account
	Quota *CodexQuota `json:"quota,omitempty"`
}

// CodexQuota is an account's quota: Verdict usable, blocked or unknown;
// AvailableAt (Unix seconds) when a blocked one has room again; CheckedAt
// (Unix seconds) when agent-quotas read it.
type CodexQuota struct {
	Verdict     string   `json:"verdict"`
	AvailableAt *float64 `json:"available_at,omitempty"`
	CheckedAt   *float64 `json:"checked_at,omitempty"`
	// Reserve: the account has quota, but only the share kept for the
	// user (quota.reserve); the verdict is then blocked for agents.
	Reserve string `json:"reserve,omitempty"`
}

// CodexMachine is one machine's Codex accounts.
type CodexMachine struct {
	Accounts []CodexAccount `json:"accounts"`
	// Stray names a live login no stored account holds (one made with
	// `codex login`): signing an account in with it adopts it.
	Stray string `json:"stray,omitempty"`
	// Rotation is what rotation did and waits for here (codexrotate.go).
	Rotation *CodexRotation `json:"rotation,omitempty"`
	// Push: the hub's logins sent from or to this machine (codexpush.go).
	Push  *CodexPush `json:"push,omitempty"`
	Error string     `json:"error,omitempty"`
}

func (a *App) codexHome() string { return codexacct.Home(a.Env.Getenv, a.Env.Home) }

// codexQuotas reads agent-quotas' Codex accounts of the default Codex home
// by alias; nil where it does not answer.
func (a *App) codexQuotas(ctx context.Context) map[string]CodexQuota {
	client, err := a.keeperClient()
	if err != nil {
		return nil
	}
	accounts, err := client.Accounts(ctx)
	if err != nil {
		return nil
	}
	specs, _ := a.reserveSpecs()
	return codexQuotasOf(accounts, reserveReached(specs.On(a.Host, a.Now()), accounts, a.Now()))
}

// codexQuotasOf is each account's quota; one past its reserve (reached)
// is blocked until the window resets, so rotation leaves it.
func codexQuotasOf(accounts []keeper.Account, reached map[string]reserveReach) map[string]CodexQuota {
	out := map[string]CodexQuota{}
	for _, acc := range accounts {
		alias, ok := strings.CutPrefix(acc.ID, "codex:")
		if !ok || strings.Contains(alias, "/") {
			continue // another provider's, or a second Codex home's
		}
		q := CodexQuota{Verdict: acc.Verdict, CheckedAt: acc.FetchedAt}
		if acc.Verdict == "blocked" {
			q.AvailableAt = acc.BlockedUntil
		} else if r, ok := reached[acc.ID]; ok {
			q.Verdict, q.Reserve = "blocked", r.Why
			if !r.Until.IsZero() {
				until := float64(r.Until.Unix())
				q.AvailableAt = &until
			}
		}
		out[alias] = q
	}
	return out
}

// codexMachineOf joins the stored accounts with their quota. agent-quotas
// also reads the live login by itself (as "auth") while its bytes differ
// from every snapshot; that reading is not used: it is not tied to an
// account, so after a switch it would still be the previous account's.
func codexMachineOf(home string, quotas map[string]CodexQuota) CodexMachine {
	m := CodexMachine{Accounts: []CodexAccount{}}
	accounts, err := codexacct.List(home)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	active := false
	for _, acc := range accounts {
		row := CodexAccount{Account: acc}
		if q, ok := quotas[acc.Alias]; ok {
			row.Quota = &q
		}
		active = active || acc.Active
		m.Accounts = append(m.Accounts, row)
	}
	if live, ok := codexacct.Live(home); ok && !active {
		m.Stray = live.Name()
	}
	return m
}

// codexMachine is this machine's accounts, read now.
func (a *App) codexMachine(ctx context.Context) CodexMachine {
	return a.codexMachineWith(a.codexQuotas(ctx))
}

// codexMachineWith is this machine's accounts with these quota readings,
// and what rotation remembers.
func (a *App) codexMachineWith(quotas map[string]CodexQuota) CodexMachine {
	m := codexMachineOf(a.codexHome(), quotas)
	if st, err := a.loadRotation(); err == nil {
		st.dropReadBack(m.Accounts)
		m.Rotation = st.view(a.Now())
	}
	if p := a.loadCodexPush(); p.From != "" || len(p.To) > 0 {
		p.At, p.Renewals = time.Time{}, nil // changes every minute; the problems say it
		m.Push = &p
	}
	return m
}

// codexUse makes alias the active account and tells agent-quotas to read
// Codex again. It returns what it did.
func (a *App) codexUse(ctx context.Context, alias string) (string, error) {
	home := a.codexHome()
	was, err := codexacct.Use(home, alias)
	if err != nil {
		return "", err
	}
	if err := a.rotationSwapped(was, alias, a.Now(), rotationByHand); err != nil {
		return "", err
	}
	a.refreshCodexQuota(ctx)
	switch was {
	case alias:
		return fmt.Sprintf("Codex already uses account %s.", alias), nil
	case "":
		return fmt.Sprintf("Codex now uses account %s. A Codex process that is already running keeps its account until it is restarted.", alias), nil
	}
	return fmt.Sprintf("Codex now uses account %s (it was %s). A Codex process that is already running keeps its account until it is restarted.", alias, was), nil
}

// refreshCodexQuota has agent-quotas read the Codex accounts again; it is
// fine if it does not answer.
func (a *App) refreshCodexQuota(ctx context.Context) {
	if client, err := a.keeperClient(); err == nil {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		_ = client.Refresh(ctx, "codex")
	}
}

// runCodexAct runs a Codex accounts action on this machine: codex-accounts
// (its note is the CodexMachine, as JSON), codex-use or codex-forget, with
// the account in act.Profile.
func (s *server) runCodexAct(app *App, act stoppedAct) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	switch act.Action {
	case "codex-accounts":
		b, _ := json.Marshal(app.codexMachine(ctx))
		return string(b), nil
	case "codex-use":
		defer s.expireQuota()
		return app.codexUse(ctx, act.Profile)
	case "codex-forget":
		defer s.expireQuota()
		return app.codexForget(ctx, act.Profile)
	}
	return "", usagef("no such Codex accounts action: %q", act.Action)
}

// codexLoginSettled runs when a Codex account's login has ended: the
// account list changed, so the quota and the list other machines see are
// read again.
func (s *server) codexLoginSettled(_ string, err error) {
	if err != nil {
		return
	}
	app, _, _ := s.userApp()
	app.refreshCodexQuota(context.Background())
	_ = app.writeCodexShell()
	s.expireQuota()
}

// codexEvery is how often the server looks after the Codex accounts.
const codexEvery = time.Minute

// codexLoop keeps the active account's snapshot up to date with the live
// login, which Codex rewrites when it renews the tokens, and rotates the
// accounts where the setting is on (codexrotate.go).
func (s *server) codexLoop(ctx context.Context) {
	tick := time.NewTicker(codexEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		s.codexTick(ctx)
	}
}

func (s *server) codexTick(ctx context.Context) {
	defer s.rotateCodex(ctx)
	app, _, _ := s.userApp()
	if err := app.writeCodexShell(); err != nil {
		fmt.Fprintf(s.logger, "agent-desk: Codex accounts: the shell functions: %v\n", err)
	}
	if saved, err := codexacct.ReconcileAll(app.codexHome()); err != nil {
		fmt.Fprintf(s.logger, "agent-desk: Codex accounts: keeping account homes in step: %v\n", err)
	} else if len(saved) > 0 {
		fmt.Fprintf(s.logger, "agent-desk: Codex accounts: logins kept in step for %s\n", strings.Join(saved, ", "))
	}
	if alias, err := codexacct.SyncBack(s.a.codexHome()); err != nil {
		fmt.Fprintf(s.logger, "agent-desk: Codex accounts: saving the live login: %v\n", err)
	} else if alias != "" {
		fmt.Fprintf(s.logger, "agent-desk: Codex account %s: its stored login and the live one are in step again\n", alias)
	}
	s.followPush(ctx, app)
}

// cmdCodex is `agent-desk codex accounts | login <alias> | use <alias> |
// forget <alias> | rotate [--dry-run] | status <paseo-id> | gate`.
func (a *App) cmdCodex(args []string) error {
	usage := "codex accounts [--format json] | login <alias> | use <alias> | forget <alias> | rotate [--dry-run] | status <paseo-id> | gate [--format json]"
	if len(args) == 0 {
		return usagef("%s", usage)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	switch args[0] {
	case "accounts":
		o, err := parse(args[1:], nil, []string{"format"}, 0, 0)
		if err != nil {
			return err
		}
		m := a.codexMachine(ctx)
		if o.vals["format"] == "json" {
			return json.NewEncoder(a.Stdout).Encode(m)
		}
		if m.Error != "" {
			return errors.New(m.Error)
		}
		if len(m.Accounts) == 0 {
			fmt.Fprintln(a.Stdout, "(no Codex account is stored here; sign one in with: agent-desk codex login <alias>)")
		}
		for _, acc := range m.Accounts {
			mark := " "
			if acc.Active {
				mark = "*"
			}
			fmt.Fprintf(a.Stdout, "%s %-12s %-32s %-6s %s%s\n", mark, acc.Alias, acc.Name(), acc.Plan, codexQuotaText(acc, a.Now()), pushedText(acc, m.Push))
		}
		if m.Stray != "" {
			fmt.Fprintf(a.Stdout, "Codex is signed in as %s, which no stored account holds.\n", m.Stray)
		}
		if p := m.Push; p != nil {
			if len(p.To) > 0 {
				fmt.Fprintf(a.Stdout, "Keeps these logins for %s.\n", strings.Join(p.To, ", "))
			}
			if said := p.said(); said != "" {
				fmt.Fprintf(a.Stdout, "Pushed logins: %s\n", said)
			}
		}
		if r := m.Rotation; r != nil && r.Note != "" {
			fmt.Fprintln(a.Stdout, r.Note)
		}
		return nil
	case "login":
		o, err := parse(args[1:], nil, nil, 1, 1)
		if err != nil {
			return err
		}
		return a.codexLoginHere(o.pos[0])
	case "use":
		o, err := parse(args[1:], nil, nil, 1, 1)
		if err != nil {
			return err
		}
		note, err := a.codexUse(ctx, o.pos[0])
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, note)
		return nil
	case "rotate":
		return a.cmdCodexRotate(args[1:])
	case "status":
		return a.cmdCodexStatus(ctx, args[1:])
	case "gate":
		return a.cmdCodexGate(args[1:])
	case "home":
		return a.cmdCodexHome(args[1:])
	case "forget":
		o, err := parse(args[1:], nil, nil, 1, 1)
		if err != nil {
			return err
		}
		note, err := a.codexForget(ctx, o.pos[0])
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, note)
		return nil
	}
	return usagef("%s", usage)
}

// pushedText says where a login without a renewal of its own comes from.
func pushedText(acc CodexAccount, p *CodexPush) string {
	if !acc.Pushed {
		return ""
	}
	from := "another machine"
	if p != nil && p.From != "" {
		from = p.From
	}
	return fmt.Sprintf(" · login from %s, good until %s", from, acc.Ends.Local().Format("Mon 2 Jan 15:04"))
}

// codexQuotaText is an account's state in a few words.
func codexQuotaText(acc CodexAccount, now time.Time) string {
	if acc.Problem != "" {
		return "unusable: " + acc.Problem
	}
	q := acc.Quota
	switch {
	case q == nil || q.Verdict == "" || q.Verdict == "unknown":
		return "quota unknown"
	case q.Reserve != "" && q.AvailableAt != nil:
		return "reserve reached until " + unixTimeExact(*q.AvailableAt).In(now.Location()).Format("Mon 15:04")
	case q.Reserve != "":
		return "reserve reached"
	case q.Verdict == "blocked" && q.AvailableAt != nil:
		return "out of quota until " + unixTimeExact(*q.AvailableAt).In(now.Location()).Format("Mon 15:04")
	case q.Verdict == "blocked":
		return "out of quota"
	case q.Verdict == "usable":
		return "quota left"
	}
	return q.Verdict
}

// codexLoginHere signs alias in from a terminal: it prints the link and the
// one-time code, and waits for the browser sign-in.
func (a *App) codexLoginHere(alias string) error {
	l := &loginSessions{codexHome: a.codexHome()}
	st, err := l.start(codexAccountLogin + alias)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Sign Codex account %s in, in a browser signed in to that ChatGPT account:\n\n  %s\n\nEnter this code there: %s\n\nWaiting for the sign-in (Ctrl-C cancels)…\n", alias, st.URL, st.UserCode)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	defer signal.Stop(stop)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			l.cancel(st.ID)
			return errors.New("cancelled: nothing was stored")
		case <-tick.C:
		}
		status, err := l.status(st.ID)
		if err != nil {
			return err
		}
		switch status.State {
		case "done":
			a.refreshCodexQuota(context.Background())
			fmt.Fprintln(a.Stdout, status.Note)
			_ = a.writeCodexShell()
			return nil
		case "failed":
			return fmt.Errorf("account %s is not signed in: %s", alias, status.Error)
		}
	}
}
