// Package codexacct keeps several Codex (ChatGPT) accounts signed in beside
// one Codex home, and says which one new Codex processes use.
//
// Codex reads one login, <home>/auth.json: the live auth. Each account's
// login is also kept as a snapshot, <home>/auth_<alias>.json, the naming
// agent-quotas and codex_status.py already read as account codex:<alias>.
// The active account is the alias whose identity (the ChatGPT account and
// user of its token) is the live auth's. Use makes another one active by
// writing its snapshot over the live auth.
//
// Codex refreshes tokens in the live auth only, and a refresh token works
// once, so the live auth is the truth for the active account: SyncBack
// copies it over that alias's snapshot, before every swap and on a timer.
//
// Nothing here returns, prints or logs a token. A running Codex process
// keeps the account it started with; making another one active reaches only
// processes started afterwards.
package codexacct

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	liveName = "auth.json"
	lockName = ".agent-desk-accounts.lock"
	// strayName keeps a live auth no alias holds when a swap replaces it, so
	// a login made outside the desk is never lost without a trace.
	strayName = ".auth.json.before-agent-desk"
	// authClaim is the token claim holding the ChatGPT account details.
	authClaim = "https://api.openai.com/auth"
)

var aliasRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidAlias checks an account's name: lower-case letters, digits and
// hyphens, at most 32, so it is safe in a file name and a command.
func ValidAlias(alias string) error {
	if !aliasRE.MatchString(alias) {
		return fmt.Errorf("an account name is 1 to 32 lower-case letters, digits or hyphens, starting with a letter or digit, not %q", alias)
	}
	return nil
}

// Home is the Codex home: $CODEX_HOME, else ~/.codex.
func Home(getenv func(string) string, userHome string) string {
	if h := strings.TrimSpace(getenv("CODEX_HOME")); h != "" {
		return h
	}
	return filepath.Join(userHome, ".codex")
}

// Identity is whose login an auth file is: enough to tell two accounts
// apart and to show the user which one it is. It holds no secret.
type Identity struct {
	AccountID string `json:"account_id,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	Email     string `json:"email,omitempty"`
	Plan      string `json:"plan,omitempty"`
	// LastRefresh is when Codex last renewed the tokens (auth.json's
	// last_refresh); zero when the file does not say.
	LastRefresh time.Time `json:"last_refresh,omitzero"`
}

// Key identifies the account: its ChatGPT account and user, else its email;
// "" for a file with no ChatGPT login (an API key, or not an auth file).
func (i Identity) Key() string {
	if i.AccountID != "" || i.UserID != "" {
		return i.AccountID + "/" + i.UserID
	}
	return strings.ToLower(i.Email)
}

// Same reports whether both are logins of one account.
func (i Identity) Same(o Identity) bool {
	k := i.Key()
	return k != "" && k == o.Key()
}

// Name is how the account reads to the user: its email, else its ids.
func (i Identity) Name() string {
	if i.Email != "" {
		return i.Email
	}
	return i.Key()
}

// Account is one stored account.
type Account struct {
	Alias string `json:"alias"`
	Identity
	// Active: the live auth is this account's login.
	Active bool `json:"active"`
	// Problem says why the snapshot cannot be used ("" when it can).
	Problem string `json:"problem,omitempty"`
	// Pushed: another machine keeps this login and sent its access token,
	// which ends at Ends unless a newer one comes (pushed.go).
	Pushed bool      `json:"pushed,omitempty"`
	Ends   time.Time `json:"ends,omitzero"`
}

func snapshotPath(home, alias string) string {
	return filepath.Join(home, "auth_"+alias+".json")
}

// readIdentity reads the identity of the auth file at path and its bytes.
func readIdentity(path string) (Identity, []byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Identity{}, nil, err
	}
	id, err := identityOf(b)
	return id, b, err
}

// identityOf parses an auth.json document.
func identityOf(b []byte) (Identity, error) {
	var doc struct {
		Tokens struct {
			IDToken     string `json:"id_token"`
			AccessToken string `json:"access_token"`
			AccountID   string `json:"account_id"`
		} `json:"tokens"`
		LastRefresh string `json:"last_refresh"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return Identity{}, errors.New("not a Codex auth file (it is not JSON)")
	}
	id := Identity{AccountID: doc.Tokens.AccountID}
	if t, err := time.Parse(time.RFC3339Nano, doc.LastRefresh); err == nil {
		id.LastRefresh = t
	}
	for _, tok := range []string{doc.Tokens.IDToken, doc.Tokens.AccessToken} {
		c := jwtClaims(tok)
		if c == nil {
			continue
		}
		if s, _ := c["email"].(string); id.Email == "" {
			id.Email = s
		}
		auth, _ := c[authClaim].(map[string]any)
		if s, _ := auth["chatgpt_account_id"].(string); id.AccountID == "" {
			id.AccountID = s
		}
		if s, _ := auth["chatgpt_user_id"].(string); id.UserID == "" {
			id.UserID = s
		}
		if s, _ := auth["chatgpt_plan_type"].(string); id.Plan == "" {
			id.Plan = s
		}
	}
	if id.Key() == "" {
		return id, errors.New("no ChatGPT login in it")
	}
	return id, nil
}

// jwtClaims decodes a token's payload without checking its signature: the
// file is the user's own, and the claims are only compared and displayed.
func jwtClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var c map[string]any
	if json.Unmarshal(raw, &c) != nil {
		return nil
	}
	return c
}

// Live is the identity of the live auth; ok is false when there is none or
// it holds no ChatGPT login.
func Live(home string) (Identity, bool) {
	id, _, err := readIdentity(filepath.Join(home, liveName))
	return id, err == nil
}

// List is every stored account, by alias, with the active one marked.
func List(home string) ([]Account, error) {
	entries, err := os.ReadDir(home)
	if errors.Is(err, os.ErrNotExist) {
		return []Account{}, nil
	}
	if err != nil {
		return nil, err
	}
	live, hasLive := Live(home)
	out := []Account{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "auth_") || !strings.HasSuffix(name, ".json") {
			continue
		}
		alias := strings.TrimSuffix(strings.TrimPrefix(name, "auth_"), ".json")
		if ValidAlias(alias) != nil {
			continue // another tool's snapshot: not one of ours
		}
		if info, err := e.Info(); err != nil || !info.Mode().IsRegular() {
			continue
		}
		a := Account{Alias: alias}
		id, b, err := readIdentity(filepath.Join(home, name))
		if err != nil {
			a.Problem = err.Error()
		} else if pushed(b) {
			a.Pushed, a.Ends = true, expiry(b)
		}
		a.Identity = id
		a.Active = err == nil && hasLive && id.Same(live)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias < out[j].Alias })
	return out, nil
}

// Active is the alias of the active account, "" when the live auth is no
// stored account's.
func Active(home string) (string, error) {
	accounts, err := List(home)
	if err != nil {
		return "", err
	}
	for _, a := range accounts {
		if a.Active {
			return a.Alias, nil
		}
	}
	return "", nil
}

// lock takes the store's lock; every change runs under it.
func lock(home string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(home, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

// writeAuth writes an auth file whole or not at all, readable by its owner
// only: a temporary file beside it, then a rename.
func writeAuth(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agent-desk-auth-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if _, err := tmp.Write(b); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Installed is what Install did.
type Installed struct {
	Account Account
	// Activated: the new login also became the live auth, because there
	// was none or it was this account's older login.
	Activated bool
	// Replaced: the alias held a login before (of the same account, or with
	// replace, of another).
	Replaced bool
}

// Install stores the auth file at src (a fresh login) as alias's snapshot.
// It refuses a login of an account another alias holds, and, without
// replace, an alias that holds a different account: both mean the browser
// was signed in to the wrong ChatGPT account.
func Install(home, alias, src string, replace bool) (Installed, error) {
	if err := ValidAlias(alias); err != nil {
		return Installed{}, err
	}
	id, b, err := readIdentity(src)
	if err != nil {
		return Installed{}, fmt.Errorf("the new login cannot be stored: %v", err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return Installed{}, err
	}
	unlock, err := lock(home)
	if err != nil {
		return Installed{}, err
	}
	defer unlock()
	accounts, err := List(home)
	if err != nil {
		return Installed{}, err
	}
	res := Installed{Account: Account{Alias: alias, Identity: id}}
	for _, a := range accounts {
		switch {
		case a.Alias != alias && a.Problem == "" && a.Same(id):
			return Installed{}, fmt.Errorf("that sign-in is %s, the account stored as %q: sign the browser in to another ChatGPT account and try again", id.Name(), a.Alias)
		case a.Alias == alias && a.Problem == "" && !a.Same(id) && !replace:
			return Installed{}, fmt.Errorf("%q holds %s, but that sign-in is %s: sign the browser in to %s, or replace the account", alias, a.Name(), id.Name(), a.Name())
		case a.Alias == alias:
			res.Replaced = true
		}
	}
	if err := writeAuth(snapshotPath(home, alias), b); err != nil {
		return Installed{}, err
	}
	live, hasLive := Live(home)
	if _, err := os.Stat(filepath.Join(home, liveName)); errors.Is(err, os.ErrNotExist) || (hasLive && live.Same(id)) {
		if err := writeAuth(filepath.Join(home, liveName), b); err != nil {
			return res, fmt.Errorf("stored as %q, but making it the live login failed: %v", alias, err)
		}
		res.Activated = true
	}
	res.Account.Active = res.Activated
	return res, nil
}

// syncBack is SyncBack under the lock. It returns the alias it brought up
// to date, "" when nothing was copied.
func syncBack(home string) (string, error) {
	live, liveBytes, err := readIdentity(filepath.Join(home, liveName))
	if err != nil {
		// No live auth, no ChatGPT login in it, or Codex is writing it
		// right now: nothing to keep this time.
		return "", nil
	}
	accounts, err := List(home)
	if err != nil {
		return "", err
	}
	for _, a := range accounts {
		if a.Problem != "" || !a.Same(live) {
			continue
		}
		path := snapshotPath(home, a.Alias)
		snap, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if bytes.Equal(snap, liveBytes) {
			return "", nil
		}
		if a.LastRefresh.After(live.LastRefresh) {
			// The snapshot is the newer login (a sign-in made while the
			// live one was older): the live auth follows it.
			return a.Alias, writeAuth(filepath.Join(home, liveName), snap)
		}
		return a.Alias, writeAuth(path, liveBytes)
	}
	return "", nil
}

// SyncBack brings the active account's snapshot up to date with the live
// auth, which Codex rewrites when it renews the tokens. It returns the
// alias it updated, "" when both already agreed or no account is active.
func SyncBack(home string) (string, error) {
	// Nothing is touched, not even the lock file, in a home with no stored
	// account.
	if accounts, err := List(home); err != nil || len(accounts) == 0 {
		return "", err
	}
	unlock, err := lock(home)
	if err != nil {
		return "", err
	}
	defer unlock()
	return syncBack(home)
}

// Use makes alias the active account: new Codex processes use its login.
// It returns the alias that was active before ("" for none, or for a live
// auth no alias held, which is then kept beside it as a hidden file).
func Use(home, alias string) (string, error) {
	if err := ValidAlias(alias); err != nil {
		return "", err
	}
	unlock, err := lock(home)
	if err != nil {
		return "", err
	}
	defer unlock()
	if _, err := syncBack(home); err != nil {
		return "", fmt.Errorf("saving the live login first: %v", err)
	}
	id, b, err := readIdentity(snapshotPath(home, alias))
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("no Codex account %q is signed in here", alias)
	}
	if err != nil {
		return "", fmt.Errorf("account %q cannot be used: %v", alias, err)
	}
	accounts, err := List(home)
	if err != nil {
		return "", err
	}
	was := ""
	for _, a := range accounts {
		if a.Active {
			was = a.Alias
		}
	}
	livePath := filepath.Join(home, liveName)
	if liveBytes, err := os.ReadFile(livePath); err == nil && was == "" {
		if live, ok := Live(home); !ok || !live.Same(id) {
			if err := writeAuth(filepath.Join(home, strayName), liveBytes); err != nil {
				return "", fmt.Errorf("keeping the current login aside: %v", err)
			}
		}
	}
	if err := writeAuth(livePath, b); err != nil {
		return "", err
	}
	return was, nil
}

// Remove forgets alias's snapshot. The live auth stays, so an active
// account keeps working until another one is used.
func Remove(home, alias string) error {
	if err := ValidAlias(alias); err != nil {
		return err
	}
	unlock, err := lock(home)
	if err != nil {
		return err
	}
	defer unlock()
	err = os.Remove(snapshotPath(home, alias))
	if errors.Is(err, os.ErrNotExist) {
		return errNoAccount(alias)
	}
	if err != nil {
		return err
	}
	if err := os.Remove(ownPath(home, alias)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Its own home goes too: its login, and the links (not what they point to).
	return os.RemoveAll(HomeOf(home, alias))
}
