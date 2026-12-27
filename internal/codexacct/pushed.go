package codexacct

// Pushed logins. A machine need not hold a login of its own: another machine
// (the sync hub) keeps the login, renews it early and hands out what a Codex
// request needs, the access token. Here it is stored like a login, in the
// same files, but with an empty renewal token: Codex works with it, picks up
// the next one from the file, and cannot renew it, so the two machines never
// spend each other's renewal token.
//
// The login this machine had itself is kept beside it (ownPath) and comes
// back when the pushes end.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Handout is a login without the token that renews it.
type Handout struct {
	Alias     string `json:"alias"`
	AccountID string `json:"account_id"`
	IDToken   string `json:"id_token"`
	Access    string `json:"access_token"`
}

// authDoc is an auth.json as Codex writes it.
type authDoc struct {
	AuthMode string     `json:"auth_mode"`
	APIKey   *string    `json:"OPENAI_API_KEY"`
	Tokens   authTokens `json:"tokens"`
	Last     string     `json:"last_refresh"`
}

type authTokens struct {
	ID      string `json:"id_token"`
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Account string `json:"account_id"`
}

func tokensOf(b []byte) authTokens {
	var doc authDoc
	_ = json.Unmarshal(b, &doc)
	return doc.Tokens
}

// pushed reports whether an auth file holds a login that cannot renew itself.
func pushed(b []byte) bool {
	t := tokensOf(b)
	return t.Access != "" && t.Refresh == ""
}

// ownPath keeps the login a machine had before it was pushed one. The name
// is one no Codex tool reads as a login (see unlinked).
func ownPath(home, alias string) string {
	return filepath.Join(home, ".agent-desk-auth-own-"+alias+".json")
}

// HandoutOf is what another machine needs to use alias, and when it ends. It
// refuses a login this machine was itself pushed.
func HandoutOf(home, alias string) (Handout, time.Time, error) {
	if err := ValidAlias(alias); err != nil {
		return Handout{}, time.Time{}, err
	}
	id, b, err := readIdentity(snapshotPath(home, alias))
	if err != nil {
		return Handout{}, time.Time{}, errNoAccount(alias)
	}
	t, ends := tokensOf(b), expiry(b)
	switch {
	case pushed(b):
		return Handout{}, ends, fmt.Errorf("account %s was itself sent here by another machine", alias)
	case t.Access == "" || t.ID == "" || ends.IsZero() || id.Key() == "":
		return Handout{}, ends, fmt.Errorf("account %s has no usable access token: sign in again", alias)
	}
	return Handout{Alias: alias, AccountID: t.Account, IDToken: t.ID, Access: t.Access}, ends, nil
}

// Take stores a pushed login as h.Alias, in every place the account's login
// is read from: the snapshot, the live auth when the account is active, and
// the account's own home. A login of this machine's own is kept aside. It
// reports whether anything changed.
//
// It refuses a login of an account another alias holds here, and an alias
// that holds a different account, as Install does.
func Take(home string, h Handout, now time.Time) (bool, error) {
	if err := ValidAlias(h.Alias); err != nil {
		return false, err
	}
	// The time it was taken, not renewed: it is what "the newest login wins"
	// goes by here, and what tells a stopped agent its login is back.
	b, err := json.MarshalIndent(authDoc{AuthMode: "chatgpt", Last: now.UTC().Format(time.RFC3339Nano),
		Tokens: authTokens{ID: h.IDToken, Access: h.Access, Account: h.AccountID}}, "", "  ")
	if err != nil {
		return false, err
	}
	id, err := identityOf(b)
	if err != nil || h.Access == "" || id.Key() == "" {
		return false, errors.New("the login that was sent is not a Codex login")
	}
	ends := expiry(b)
	if !ends.After(now) {
		return false, errors.New("the login that was sent has ended")
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return false, err
	}
	unlock, err := lock(home)
	if err != nil {
		return false, err
	}
	defer unlock()
	if err := gather(home, h.Alias); err != nil {
		return false, err
	}
	accounts, err := List(home)
	if err != nil {
		return false, err
	}
	for _, a := range accounts {
		switch {
		case a.Problem != "":
		case a.Alias != h.Alias && a.Same(id):
			return false, fmt.Errorf("%s is stored here as %q", id.Name(), a.Alias)
		case a.Alias == h.Alias && !a.Same(id):
			return false, fmt.Errorf("%q holds %s here, but %s was sent", h.Alias, a.Name(), id.Name())
		}
	}
	if have, err := os.ReadFile(snapshotPath(home, h.Alias)); err == nil {
		switch {
		case !pushed(have):
			if tokensOf(have).Refresh != "" {
				if err := writeAuth(ownPath(home, h.Alias), have); err != nil {
					return false, fmt.Errorf("keeping this machine's own login aside: %v", err)
				}
			}
		case tokensOf(have).Access == h.Access, expiry(have).After(ends):
			// gather has brought the other places in step with it.
			return false, nil
		}
	}
	return true, spread(home, h.Alias, id, b)
}

// GiveBack ends the pushes of alias: the login this machine had itself comes
// back. Without one the pushed login stays until it ends. It reports whether
// anything changed.
func GiveBack(home, alias string) (bool, error) {
	if err := ValidAlias(alias); err != nil {
		return false, err
	}
	if _, err := os.Stat(ownPath(home, alias)); err != nil {
		return false, nil
	}
	unlock, err := lock(home)
	if err != nil {
		return false, err
	}
	defer unlock()
	if err := gather(home, alias); err != nil {
		return false, err
	}
	have, err := os.ReadFile(snapshotPath(home, alias))
	if err == nil && !pushed(have) {
		// Signed in again here meanwhile: that login is newer.
		return false, os.Remove(ownPath(home, alias))
	}
	id, own, err := readIdentity(ownPath(home, alias))
	if err != nil {
		return false, fmt.Errorf("this machine's own login of %s cannot be read: %v", alias, err)
	}
	if err := spread(home, alias, id, own); err != nil {
		return false, err
	}
	return true, os.Remove(ownPath(home, alias))
}

// spread writes alias's login b everywhere it is read from. The caller holds
// the lock.
func spread(home, alias string, id Identity, b []byte) error {
	live, hasLive := Live(home)
	_, err := os.Stat(filepath.Join(home, liveName))
	if err := writeAuth(snapshotPath(home, alias), b); err != nil {
		return err
	}
	if errors.Is(err, os.ErrNotExist) || (hasLive && live.Same(id)) {
		if err := writeAuth(filepath.Join(home, liveName), b); err != nil {
			return fmt.Errorf("stored as %q, but not made the live login: %v", alias, err)
		}
	}
	if hasHome(home, alias) {
		if err := writeAuth(filepath.Join(HomeOf(home, alias), liveName), b); err != nil {
			return fmt.Errorf("stored as %q, but not copied to the account's own home: %v", alias, err)
		}
	}
	return nil
}
