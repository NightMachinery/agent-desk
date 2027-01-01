package cli

// Quota reserve: the setting quota.reserve keeps the last share of some
// accounts' quota (10% of each window by default) for the user's own chats,
// which never run through Paseo, and the Codex gate's programs stop short of
// it too (codexgate.go). The desk only owns the setting: each machine's
// server sends agent-quotas the entries that count there (PUT /v1/reserve),
// and agent-quotas does the rest: it interrupts and pauses the running Paseo
// agents on an account past its share, keeps its auto-continue off the
// account, and resumes them once the account they are on has room, with the
// prompt `agent-desk prompt resume` prints (prompt.go). Codex rotation takes
// an account past its reserve for spent (codexQuotas).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/reserve"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

const reserveEvery = time.Minute

// reserveHeld is an agent paused for a reserve: the account it was on then,
// and since when.
type reserveHeld struct {
	Paseo   string    `json:"paseo"`
	Title   string    `json:"title,omitempty"`
	Account string    `json:"account"`
	Why     string    `json:"why"`
	At      time.Time `json:"at"`
	// Waiting: its account is clear, but auto-continue is off for it, so
	// it waits for the user.
	Waiting bool `json:"waiting,omitempty"`
}

// reserveReport is the reserve on this machine as it stands.
type reserveReport struct {
	Value   string                           `json:"value"` // the setting
	Reached map[string]keeper.ReserveReached `json:"reached"`
	Held    []reserveHeld                    `json:"held"`
	Host    string                           `json:"host"`
	Error   string                           `json:"error,omitempty"`
}

// reserveSpecs is the setting quota.reserve.
func (a *App) reserveSpecs() (reserve.Set, error) {
	d, err := a.load()
	if err != nil {
		return nil, err
	}
	r, err := a.settings(d)
	if err != nil {
		return nil, err
	}
	v, _ := r.Resolve("quota.reserve", "", settings.Any)
	return reserve.Parse(v)
}

// sendReserve hands agent-quotas the entries that count on this machine.
func (a *App) sendReserve(ctx context.Context) error {
	specs, err := a.reserveSpecs()
	if err != nil {
		return err
	}
	client, err := a.keeperClient()
	if err != nil {
		return err
	}
	entries := []keeper.ReserveEntry{}
	for _, e := range specs.Agents(a.Host, a.Now()) {
		x := keeper.ReserveEntry{Account: e.ID, Window: e.Window, Percent: e.Pct}
		if !e.Until.IsZero() {
			until := e.Until
			x.Until = &until
		}
		entries = append(entries, x)
	}
	_, err = client.SetReserve(ctx, entries)
	if reserveUnsupported(err) {
		if len(entries) == 0 {
			return nil
		}
		return errors.New("agent-quotas is too old to keep a reserve: update it")
	}
	return err
}

// reserveUnsupported: an agent-quotas from before it kept the reserve.
func reserveUnsupported(err error) bool {
	var api keeper.APIError
	return errors.As(err, &api) && (api.Status == http.StatusNotFound || api.Status == http.StatusMethodNotAllowed)
}

// reserveNow reads what stands on this machine.
func (a *App) reserveNow(ctx context.Context) reserveReport {
	rep := reserveReport{Reached: map[string]keeper.ReserveReached{}, Held: []reserveHeld{}, Host: a.Host}
	err := func() error {
		specs, err := a.reserveSpecs()
		if err != nil {
			return err
		}
		rep.Value = reserve.Format(specs)
		client, err := a.keeperClient()
		if err != nil {
			return err
		}
		kept, err := client.Reserve(ctx)
		if err != nil {
			return err
		}
		if kept.Reached != nil {
			rep.Reached = kept.Reached
		}
		pauses, err := client.Pauses(ctx)
		for _, p := range pauses {
			if p.Why == keeper.PausedByReserve {
				rep.Held = append(rep.Held, reserveHeld{Paseo: p.Agent, Title: p.Title, Account: p.Account,
					Why: strings.TrimPrefix(p.Detail, p.Account+": "), At: p.At, Waiting: p.Waiting})
			}
		}
		return err
	}()
	if err != nil {
		rep.Error = err.Error()
	}
	return rep
}

// reserveLoop sends the setting now and every minute, which also brings a
// change of it to agent-quotas.
func (s *server) reserveLoop(ctx context.Context) {
	tick := time.NewTicker(reserveEvery)
	defer tick.Stop()
	said := ""
	for {
		app, _, _ := s.userApp()
		pctx, cancel := context.WithTimeout(ctx, reserveEvery)
		err := app.sendReserve(pctx)
		cancel()
		now := ""
		if err != nil && !errors.Is(err, keeper.ErrUnavailable) && ctx.Err() == nil {
			now = err.Error()
		}
		if now != "" && now != said {
			fmt.Fprintf(s.logger, "agent-desk: quota reserve: %s\n", now)
		}
		said = now
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// apiReserve is GET api/reserve, for the Settings page.
func (s *server) apiReserve(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	writeJSON(w, app.reserveNow(ctx))
}

// cmdQuotaReserve is `agent-desk quota reserve [--format json]`: what the
// reserve keeps, which accounts are past it and whom it paused.
func (a *App) cmdQuotaReserve(args []string) error {
	o, err := parse(args, nil, []string{"format"}, 0, 0)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rep := a.reserveNow(ctx)
	if o.vals["format"] == "json" {
		return json.NewEncoder(a.Stdout).Encode(rep)
	}
	if rep.Value == "off" {
		fmt.Fprintln(a.Stdout, "No account keeps a reserve (setting quota.reserve is off).")
	} else if rep.Value != "" {
		fmt.Fprintln(a.Stdout, "Reserve:", rep.Value)
	}
	var ids []string
	for id := range rep.Reached {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := rep.Reached[id]
		back := ""
		if !r.Until.IsZero() {
			back = ", clear at " + r.Until.Local().Format("Mon 15:04")
		}
		fmt.Fprintf(a.Stdout, "%s is past its reserve: %s%s\n", id, r.Why, back)
	}
	for _, h := range rep.Held {
		state := "until its account is clear"
		if h.Waiting {
			state = "its account is clear; auto-continue is off, so it waits for you"
		}
		fmt.Fprintf(a.Stdout, "Paused: %s %s on %s since %s, %s\n", h.Paseo, h.Title, h.Account, h.At.Local().Format("15:04"), state)
	}
	if rep.Error != "" {
		return errors.New(rep.Error)
	}
	return nil
}
