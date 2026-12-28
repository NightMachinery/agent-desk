package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// Unused limit resets, watched so that none expires unnoticed: a provider
// gives an account a one-time reset with an expiry, says nothing before it,
// and an unused one is simply lost. agent-quotas knows them (from Codex, from
// Claude with its claude.limit_resets on, or as the user entered them); the
// desk files a notice
// a day, three hours and an hour before one expires (the class "reset",
// pushed by default), and, unless the setting resets.auto-use is off, has
// agent-quotas use it in its last hour, when waiting any longer could only
// lose it. One entered by hand cannot be used from here: it stays a reminder.
//
// The hub alone does this (or a machine with no hub): two machines signed in
// to one account would otherwise both remind and both use. What was said is
// read back from the desk's own notices, so a restart repeats nothing.

const (
	resetWatchEvery = time.Minute
	// resetAutoUse is how long before its expiry a reset is used.
	resetAutoUse = time.Hour
	// resetUseRetry is how long to wait after a use that did not go through.
	// agent-quotas repeats the same attempt, so no second reset is spent.
	resetUseRetry = 5 * time.Minute
)

// resetSteps are the times before the expiry that get a notice, by the name
// it is remembered under, nearest first.
var resetSteps = []struct {
	name string
	left time.Duration
}{{"1h", time.Hour}, {"3h", 3 * time.Hour}, {"24h", 24 * time.Hour}}

// resetMeta is a reset notice's meta "reset": which reset, and which notice
// about it (a step, "used" or "failed").
type resetMeta struct {
	Account string `json:"account"`
	ID      string `json:"id"`
	Step    string `json:"step"`
}

func resetOf(e store.Event) (resetMeta, bool) {
	var m struct {
		Reset *resetMeta `json:"reset"`
	}
	if !desk.ResetNotice(e) || json.Unmarshal(e.Meta, &m) != nil || m.Reset == nil {
		return resetMeta{}, false
	}
	return *m.Reset, true
}

const resetNoticePath = "agent-quotas/resets/watch"

// resetsPass files what is due about the unused resets, uses those in their
// last hour when auto says so, and marks read the reminders of resets that
// are gone. tried holds the last try at using each; it returns log lines.
func (a *App) resetsPass(ctx context.Context, d *desk.Desk, auto bool, tried map[string]time.Time) ([]string, error) {
	client, err := a.keeperClient()
	if err != nil {
		return nil, err
	}
	unused, err := client.Resets(ctx)
	if err != nil {
		return nil, err
	}
	var logs []string
	said := map[resetMeta]bool{}
	var reminders []store.Event // unread ones
	for _, e := range d.Events {
		if m, ok := resetOf(e); ok {
			said[m] = true
			if d.Unread(e.ID) && m.Step != "used" {
				reminders = append(reminders, e)
			}
		}
	}
	var evs []store.Event
	keep := map[string]bool{} // reminders that still say what is so
	now := a.Now()
	accounts := map[string]keeper.Account{}
	if len(unused) > 0 {
		list, err := client.Accounts(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			accounts[x.ID] = x
		}
	}
	for _, r := range unused {
		if r.ExpiresAt == nil || r.ID == "" {
			continue
		}
		expires := time.Unix(int64(*r.ExpiresAt), 0)
		left := expires.Sub(now)
		if left <= 0 {
			continue
		}
		key := r.Account + "\x00" + r.ID
		auto := auto && !byHand(r)
		acc := accounts[r.Account]
		if auto && left <= resetAutoUse {
			if at, ok := tried[key]; ok && now.Sub(at) < resetUseRetry {
				keep[key] = true
				continue
			}
			tried[key] = now
			res, err := client.UseReset(ctx, r.Account, r.ID, "agent-desk, in its last hour")
			switch {
			case err != nil:
				logs = append(logs, fmt.Sprintf("using the reset of %s: %v", r.Account, err))
				m := resetMeta{Account: r.Account, ID: r.ID, Step: "failed"}
				if !said[m] {
					evs = append(evs, a.resetNotice(m, fmt.Sprintf("Use the %s reset yourself before %s: using it automatically failed", r.Account, clock(expires, now)),
						fmt.Sprintf("The desk tried to use it and got: %s\n\nIt tries again every few minutes until the reset expires.\n\n%s", err, resetHow(r))))
				}
				keep[key] = true
			case res.Used:
				logs = append(logs, "used the reset of "+r.Account)
				evs = append(evs, a.resetNotice(resetMeta{Account: r.Account, ID: r.ID, Step: "used"},
					fmt.Sprintf("Used the %s limit reset before it expired", r.Account),
					fmt.Sprintf("It would have expired at %s. Before it, the account stood at %s.\n\nTurn this off with **Use a limit reset in its last hour** in Settings.",
						clock(expires, now), resetWindows(acc))))
			default:
				logs = append(logs, fmt.Sprintf("the reset of %s was not used: %s", r.Account, res.Message))
				keep[key] = true // nothing to reset now: try again later
				m := resetMeta{Account: r.Account, ID: r.ID, Step: "kept"}
				if !said[m] {
					evs = append(evs, a.resetNotice(m, fmt.Sprintf("The %s limit reset could not be used yet", r.Account),
						fmt.Sprintf("%s\n\nIt expires at %s, and the desk tries again every few minutes until then. The account stands at %s.", res.Message, clock(expires, now), resetWindows(acc))))
				}
			}
			continue
		}
		keep[key] = true
		for i, step := range resetSteps {
			if left > step.left {
				continue
			}
			told := false // at this step or a nearer one
			for _, s := range resetSteps[:i+1] {
				told = told || said[resetMeta{Account: r.Account, ID: r.ID, Step: s.name}]
			}
			if told || auto && step.name != "24h" {
				break
			}
			// The nearest step says it all: it replaces the earlier reminders.
			delete(keep, key)
			body := fmt.Sprintf("**Unused, it is lost at %s.** The account stands at %s.\n\n%s", clock(expires, now), resetWindows(acc), resetHow(r))
			if auto {
				body = fmt.Sprintf("The desk uses it at %s, an hour before it expires, if it is still there. The account stands at %s.\n\n%s",
					clock(expires.Add(-resetAutoUse), now), resetWindows(acc), resetHow(r))
			}
			evs = append(evs, a.resetNotice(resetMeta{Account: r.Account, ID: r.ID, Step: step.name},
				fmt.Sprintf("Unused limit reset on %s expires in %s", r.Account, roughLeft(left)), body))
			break
		}
	}
	for _, e := range reminders {
		if m, _ := resetOf(e); !keep[m.Account+"\x00"+m.ID] {
			evs = append(evs, a.readMark(e, ident.From{}, "reset"))
		}
	}
	if len(evs) == 0 {
		return logs, nil
	}
	return logs, a.commit(evs, "-")
}

func (a *App) resetNotice(m resetMeta, title, body string) store.Event {
	e := a.event("tell", resetNoticePath, ident.From{}, "reset", map[string]any{"reset": m})
	e.Title, e.Body = title, body
	return e
}

// byHand: the user entered this reset, so agent-quotas cannot use it.
func byHand(r keeper.Reset) bool { return strings.HasPrefix(r.ID, "manual-") }

func resetHow(r keeper.Reset) string {
	if byHand(r) {
		return "Use it at https://claude.ai/settings/usage, signed in to that account: **Reset for free**."
	}
	return fmt.Sprintf("Use it from your quota page, or in a terminal of your own:\n\n    agent-quotas resets use %s %s --yes", r.Account, r.ID)
}

// resetWindows says how much of an account's own windows is used.
func resetWindows(x keeper.Account) string {
	var out []string
	for _, w := range x.Windows {
		if w.Scope == "account" && w.UsedPercent != nil {
			out = append(out, fmt.Sprintf("%.0f%% of its %s limit", *w.UsedPercent, w.Window))
		}
	}
	if len(out) == 0 {
		return "an unknown share of its limits"
	}
	return strings.Join(out, " and ")
}

// clock is t for people: the time, with the day when it is not now's.
func clock(t, now time.Time) string {
	t, now = t.In(now.Location()), now.In(now.Location())
	if t.Format(time.DateOnly) == now.Format(time.DateOnly) {
		return t.Format("15:04")
	}
	return t.Format("15:04 on Mon 2 Jan")
}

func roughLeft(d time.Duration) string {
	if h := int(d.Round(time.Hour) / time.Hour); h >= 2 {
		return fmt.Sprintf("%d hours", h)
	}
	if m := int(d.Round(time.Minute) / time.Minute); m != 1 {
		return fmt.Sprintf("%d minutes", m)
	}
	return "1 minute"
}

// resetWatchLoop runs resetsPass every minute, on the hub.
func (s *server) resetWatchLoop(ctx context.Context) {
	t := time.NewTicker(resetWatchEvery)
	defer t.Stop()
	tried := map[string]time.Time{}
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		app, _, stderr := s.userApp()
		c, _ := app.config()
		if c.Sync.Hub != "" && c.Sync.Hub != app.Host {
			continue
		}
		d, _, err := s.storedDesk()
		if err == nil {
			pctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			var logs []string
			logs, err = app.resetsPass(pctx, d, app.prefOn(d, "resets.auto-use"), tried)
			cancel()
			for _, l := range logs {
				fmt.Fprintf(s.logger, "agent-desk: resets: %s\n", l)
			}
		}
		if out := strings.TrimSpace(stderrText(stderr)); out != "" {
			fmt.Fprintf(s.logger, "%s\n", out)
		}
		msg := ""
		if err != nil && !errors.Is(err, keeper.ErrUnavailable) {
			msg = err.Error()
		}
		if msg != last && msg != "" {
			fmt.Fprintf(s.logger, "agent-desk: resets: %s\n", msg)
		}
		last = msg
	}
}

func stderrText(b *bytes.Buffer) string {
	if b == nil {
		return ""
	}
	return b.String()
}
