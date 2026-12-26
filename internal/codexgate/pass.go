package codexgate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
)

// renewRetry is how long a renewal that failed for a passing reason waits
// before the next try.
const renewRetry = 30 * time.Minute

// appsEvery is how often an account's connected apps are looked at again.
const appsEvery = 30 * time.Minute

// Memory is what this machine remembers of the gate between passes. It holds
// no token.
type Memory struct {
	Host string `json:"host"`
	// At is when the last pass ran, Error why it failed ("" when it did not).
	At    time.Time `json:"at"`
	Error string    `json:"error,omitempty"`
	// Plan is the digest of the rules the gate last took, Revision theirs.
	Plan     string `json:"plan,omitempty"`
	Revision int64  `json:"revision,omitempty"`
	// Sent: the accounts this machine gave the gate, by alias.
	Sent map[string]Sent `json:"sent,omitempty"`
	// Problems says what is wrong with an account here, by alias.
	Problems map[string]string `json:"problems,omitempty"`
	// Renewals that failed, by alias.
	Renewals map[string]FailedRenewal `json:"renewals,omitempty"`
	// Apps: what each account had connected when last asked, by alias.
	Apps map[string]AppsSeen `json:"apps,omitempty"`
	// State is what the gate last said.
	State *State `json:"state,omitempty"`
}

// Sent is one account at the gate, as this machine sent it.
type Sent struct {
	Whose   string    `json:"whose"` // digest of the account and user
	Expires int64     `json:"expires"`
	At      time.Time `json:"at"`
}

// AppsSeen is the apps connected to one login.
type AppsSeen struct {
	Whose     string    `json:"whose"`
	At        time.Time `json:"at"`
	Connected []string  `json:"connected,omitempty"`
}

// FailedRenewal keeps a renewal from being tried again too soon, or at all
// when only signing in helps.
type FailedRenewal struct {
	Login  time.Time `json:"login"` // the login's last_refresh
	At     time.Time `json:"at"`
	SignIn bool      `json:"sign_in"`
	Reason string    `json:"reason"`
}

// Digest identifies the rules a plan asks for.
func (p Plan) Digest(now time.Time) string {
	b, _ := json.Marshal(p.Rules(now)) // maps are written in key order
	return digest(p.Where.Host + "\n" + string(b))
}

func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:12])
}

// Pass brings the gate in line with the plan: its rules first, so that access
// taken away ends at once, then fresh tokens for the accounts the rules name,
// then the removal of accounts no longer named. It returns the new memory;
// the error is also in it.
type Pass struct {
	Client  Client
	Home    string // the Codex home holding the logins
	Renewer codexacct.Renewer
	Apps    Apps
	Now     func() time.Time
}

// Run is one pass.
func (p Pass) Run(ctx context.Context, plan Plan, mem Memory) (Memory, error) {
	now := p.Now()
	if mem.Host != plan.Where.Host {
		mem = Memory{Host: plan.Where.Host, Renewals: mem.Renewals}
	}
	mem.At, mem.Error, mem.Problems = now, "", map[string]string{}
	if mem.Sent == nil {
		mem.Sent = map[string]Sent{}
	}
	if mem.Apps == nil {
		mem.Apps = map[string]AppsSeen{}
	}
	if mem.Renewals == nil {
		mem.Renewals = map[string]FailedRenewal{}
	}
	err := p.run(ctx, plan, &mem, now)
	if err != nil {
		mem.Error = err.Error()
	}
	return mem, err
}

func (p Pass) run(ctx context.Context, plan Plan, mem *Memory, now time.Time) error {
	st, err := p.Client.State(ctx)
	if err != nil {
		return err
	}
	mem.State = &st
	changed := false

	var rulesErr error
	if want := plan.Digest(now); want != mem.Plan || st.Revision != mem.Revision {
		rules := plan.Rules(now)
		rules.Revision = max(st.Revision, mem.Revision) + 1
		if rulesErr = p.Client.putRules(ctx, rules); rulesErr == nil {
			mem.Plan, mem.Revision, changed = want, rules.Revision, true
		}
	}

	there := map[string]AccountState{}
	for _, a := range st.Accounts {
		there[a.Name] = a
	}
	errs := []error{rulesErr}
	for _, alias := range plan.Accounts() {
		at, known := there[alias]
		if rulesErr != nil && !known {
			continue // the gate does not work by these rules yet
		}
		sent, err := p.account(ctx, alias, at, known, mem, now)
		if err != nil {
			errs = append(errs, err)
		}
		changed = changed || sent
	}
	if rulesErr == nil {
		wanted := plan.Accounts()
		for alias := range mem.Sent {
			if slices.Contains(wanted, alias) {
				continue
			}
			if _, known := there[alias]; known {
				if err := p.Client.deleteAccount(ctx, alias); err != nil && !gone(err) {
					errs = append(errs, err)
					continue
				}
				changed = true
			}
			delete(mem.Sent, alias)
		}
	}
	if changed {
		if st, err := p.Client.State(ctx); err == nil {
			mem.State = &st
		}
	}
	return errors.Join(errs...)
}

// account renews alias's login when it is due and sends its token when the
// gate has not got it. A problem of the login itself is noted, not returned.
func (p Pass) account(ctx context.Context, alias string, at AccountState, known bool, mem *Memory, now time.Time) (bool, error) {
	acc, err := codexacct.AccessOf(p.Home, alias)
	if err != nil {
		mem.Problems[alias] = err.Error()
		return false, nil
	}
	failed, had := mem.Renewals[alias]
	if had && !failed.Login.Equal(acc.LastRefresh) {
		delete(mem.Renewals, alias) // signed in again, or renewed by Codex
		had = false
	}
	if acc.RenewDue(now) && !(had && (failed.SignIn || now.Sub(failed.At) < renewRetry)) {
		if _, err := p.Renewer.Renew(ctx, p.Home, alias); err != nil {
			f := FailedRenewal{Login: acc.LastRefresh, At: now, Reason: err.Error()}
			var re *codexacct.RenewError
			f.SignIn = errors.As(err, &re) && re.SignIn
			mem.Renewals[alias] = f
		} else {
			delete(mem.Renewals, alias)
		}
		if acc, err = codexacct.AccessOf(p.Home, alias); err != nil {
			mem.Problems[alias] = err.Error()
			return false, nil
		}
	}
	if f, ok := mem.Renewals[alias]; ok {
		mem.Problems[alias] = f.Reason
	}
	if !acc.Expires.After(now) {
		if mem.Problems[alias] == "" {
			mem.Problems[alias] = "its login has ended: sign in again"
		}
		return false, nil
	}
	sent, whose := mem.Sent[alias], digest(acc.Key())
	seen := mem.Apps[alias]
	if seen.Whose != whose || now.Sub(seen.At) >= appsEvery {
		connected, err := p.Apps.Connected(ctx, acc)
		if err != nil {
			// What the gate has it keeps; nothing new goes there unseen.
			mem.Problems[alias] = "not sent, since its connected apps are unknown: " + err.Error()
			return false, nil
		}
		seen = AppsSeen{Whose: whose, At: now, Connected: connected}
		mem.Apps[alias] = seen
	}
	if len(seen.Connected) > 0 {
		mem.Problems[alias] = "kept off the gate: a login there could open " + strings.Join(seen.Connected, ", ")
		if known && sent.Whose != "" {
			if err := p.Client.deleteAccount(ctx, alias); err != nil && !gone(err) {
				return false, err
			}
			delete(mem.Sent, alias)
			return true, nil
		}
		return false, nil
	}
	if known && sent.Whose == whose && sent.Expires == acc.Expires.Unix() && at.Expires == sent.Expires {
		return false, nil
	}
	if known && sent.Whose != "" && sent.Whose != whose {
		// The name stands for another person's login now, which the gate
		// would refuse to put in the old one's place.
		if err := p.Client.deleteAccount(ctx, alias); err != nil && !gone(err) {
			return false, err
		}
	}
	if err := p.Client.putAccount(ctx, alias, Token{AccountID: acc.AccountID, UserID: acc.UserID, Token: acc.Token,
		Kind: "login", Expires: acc.Expires.Unix(), Plan: acc.Plan, Label: alias}); err != nil {
		mem.Problems[alias] = err.Error()
		return false, err
	}
	mem.Sent[alias] = Sent{Whose: whose, Expires: acc.Expires.Unix(), At: now}
	return true, nil
}

func gone(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == 404
}
