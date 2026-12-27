package codexacct

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

// Renewal. Codex renews a login only shortly before its access token ends
// (it lasts about 10 days), and the token that renews it works once. When
// one machine renews every account early, the access tokens it hands to
// other machines always have days left, and no other machine ever needs the
// renewal token.

const (
	// RenewEvery is how old a login gets before Renew is due.
	RenewEvery = 3 * 24 * time.Hour

	renewURL      = "https://auth.openai.com/oauth/token"
	renewClientID = "app_EMoamEEZ73f0CkXaXp7hrann" // Codex's own
	renewTimeout  = 45 * time.Second
	renewMaxBody  = 1 << 20
)

// RenewError says why a login was not renewed. It never holds a token, nor
// anything else of OpenAI's answer than a known error code.
type RenewError struct {
	// SignIn: the login is over, only signing in again helps. Otherwise the
	// failure may pass (no network, OpenAI down), and the login is as it was.
	SignIn bool
	Reason string
}

func (e *RenewError) Error() string { return e.Reason }

// Renewed is the outcome of Renew.
type Renewed struct {
	Account Account
	// Expires is when the access token ends; zero when it does not say.
	Expires time.Time
	// Elsewhere: Codex renewed the login itself in the meantime, and that
	// login was taken over.
	Elsewhere bool
}

// RenewDue reports whether a stored login is old enough to renew.
func (a Account) RenewDue(now time.Time) bool {
	return a.Problem == "" && now.Sub(a.LastRefresh) >= RenewEvery
}

// Renewer renews stored logins. The zero value talks to OpenAI.
type Renewer struct {
	URL  string
	HTTP *http.Client
	Now  func() time.Time
}

// Renew exchanges alias's login for a fresh one and stores it everywhere the
// old one was: the snapshot, the live auth when the account is active, and
// the account's own home. Running Codex processes reread the file before
// they would renew, so they take the new login over.
func (r Renewer) Renew(ctx context.Context, home, alias string) (Renewed, error) {
	if err := ValidAlias(alias); err != nil {
		return Renewed{}, err
	}
	unlock, err := lock(home)
	if err != nil {
		return Renewed{}, err
	}
	defer unlock()
	// Codex may have renewed the live login or the one in the account's own
	// home: the newest renewal token is the only one that works.
	if err := gather(home, alias); err != nil {
		return Renewed{}, err
	}
	path := snapshotPath(home, alias)
	id, old, err := readIdentity(path)
	if err != nil {
		return Renewed{}, errNoAccount(alias)
	}
	// The exchange spends the old login, so be sure first that the new one
	// can be written.
	if err := writeAuth(path, old); err != nil {
		return Renewed{}, fmt.Errorf("not renewed, since the login could not be stored: %v", err)
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	fresh, err := r.exchange(ctx, old, now())
	if err != nil {
		var re *RenewError
		if errors.As(err, &re) && re.SignIn {
			if gather(home, alias) == nil {
				if got, b, rerr := readIdentity(path); rerr == nil && got.LastRefresh.After(id.LastRefresh) {
					return Renewed{Account: accountOf(home, alias, got), Expires: expiry(b), Elsewhere: true}, nil
				}
			}
		}
		return Renewed{}, err
	}
	got, err := identityOf(fresh)
	if err != nil || !got.Same(id) {
		return Renewed{}, &RenewError{SignIn: true, Reason: "OpenAI answered with another account's login; it was not stored"}
	}
	live, hasLive := Live(home)
	for try := 0; ; try++ {
		if err = writeAuth(path, fresh); err == nil {
			break
		}
		if try == 2 {
			return Renewed{}, &RenewError{SignIn: true, Reason: fmt.Sprintf("renewed, but the new login could not be stored: %v", err)}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if hasLive && live.Same(id) {
		if err := writeAuth(filepath.Join(home, liveName), fresh); err != nil {
			return Renewed{}, fmt.Errorf("renewed and stored, but not made the live login: %v", err)
		}
	}
	if err := gather(home, alias); err != nil {
		return Renewed{}, fmt.Errorf("renewed and stored, but not copied to the account's own home: %v", err)
	}
	return Renewed{Account: accountOf(home, alias, got), Expires: expiry(fresh)}, nil
}

// renewRetry is how long a renewal that failed for a passing reason waits
// before the next try.
const renewRetry = 30 * time.Minute

// FailedRenewal keeps a renewal from being tried again too soon, or at all
// when only signing in helps.
type FailedRenewal struct {
	Login  time.Time `json:"login"` // the login's last_refresh
	At     time.Time `json:"at"`
	SignIn bool      `json:"sign_in"`
	Reason string    `json:"reason"`
}

// KeepFresh renews alias's login when it is due. A failure is noted in
// failed, by alias, and tried again after a while; the login may still be
// good then. The error is only that the account cannot be read.
func (r Renewer) KeepFresh(ctx context.Context, home, alias string, failed map[string]FailedRenewal, now time.Time) (Access, error) {
	acc, err := AccessOf(home, alias)
	if err != nil {
		return acc, err
	}
	f, had := failed[alias]
	if had && !f.Login.Equal(acc.LastRefresh) {
		delete(failed, alias) // signed in again, or renewed by Codex
		had = false
	}
	if !acc.RenewDue(now) || had && (f.SignIn || now.Sub(f.At) < renewRetry) {
		return acc, nil
	}
	if _, err := r.Renew(ctx, home, alias); err != nil {
		var re *RenewError
		failed[alias] = FailedRenewal{Login: acc.LastRefresh, At: now, Reason: err.Error(), SignIn: errors.As(err, &re) && re.SignIn}
	} else {
		delete(failed, alias)
	}
	return AccessOf(home, alias)
}

func accountOf(home, alias string, id Identity) Account {
	live, ok := Live(home)
	return Account{Alias: alias, Identity: id, Active: ok && live.Same(id)}
}

// gather brings alias's snapshot, the live auth and the account's own home
// in step, the login renewed last winning.
func gather(home, alias string) error {
	if _, err := syncBack(home); err != nil {
		return err
	}
	if hasHome(home, alias) {
		if _, err := reconcile(home, alias); err != nil {
			return err
		}
	}
	return nil
}

// exchange spends the renewal token in the auth file old and returns that
// file with the new tokens; everything else in it stays.
func (r Renewer) exchange(ctx context.Context, old []byte, now time.Time) ([]byte, error) {
	var doc, tokens map[string]json.RawMessage
	var spend string
	if json.Unmarshal(old, &doc) != nil || json.Unmarshal(doc["tokens"], &tokens) != nil ||
		json.Unmarshal(tokens["refresh_token"], &spend) != nil || spend == "" {
		return nil, &RenewError{SignIn: true, Reason: "this login cannot be renewed: sign in again"}
	}
	body, err := json.Marshal(map[string]string{
		"client_id": renewClientID, "grant_type": "refresh_token", "refresh_token": spend,
	})
	if err != nil {
		return nil, err
	}
	url := r.URL
	if url == "" {
		url = renewURL
	}
	ctx, cancel := context.WithTimeout(ctx, renewTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	hc := http.Client{}
	if r.HTTP != nil {
		hc = *r.HTTP
	}
	// A redirect would carry the renewal token to another address.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Do(req)
	if err != nil {
		return nil, &RenewError{Reason: "OpenAI's sign-in could not be reached"}
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, renewMaxBody))
	if err != nil {
		return nil, &RenewError{Reason: "OpenAI's sign-in broke off its answer"}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, refusal(resp.StatusCode, b)
	}
	var got map[string]json.RawMessage
	if json.Unmarshal(b, &got) != nil {
		return nil, &RenewError{Reason: "OpenAI's sign-in gave an unreadable answer"}
	}
	for _, k := range []string{"id_token", "access_token", "refresh_token"} {
		var s string
		if json.Unmarshal(got[k], &s) == nil && s != "" {
			tokens[k] = got[k]
		} else if k == "access_token" {
			return nil, &RenewError{Reason: "OpenAI's sign-in answered without a token"}
		}
	}
	if doc["tokens"], err = json.Marshal(tokens); err != nil {
		return nil, err
	}
	if doc["last_refresh"], err = json.Marshal(now.UTC().Format(time.RFC3339Nano)); err != nil {
		return nil, err
	}
	return json.MarshalIndent(doc, "", "  ")
}

// refusal reads OpenAI's error code the way Codex does.
func refusal(status int, body []byte) *RenewError {
	var e struct {
		Error json.RawMessage `json:"error"`
		Code  string          `json:"code"`
	}
	json.Unmarshal(body, &e)
	code := e.Code
	var s string
	var o struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(e.Error, &s) == nil && s != "" {
		code = s
	} else if json.Unmarshal(e.Error, &o) == nil && o.Code != "" {
		code = o.Code
	}
	switch strings.ToLower(code) {
	case "refresh_token_expired":
		return &RenewError{SignIn: true, Reason: "the login has expired: sign in again"}
	case "refresh_token_reused":
		return &RenewError{SignIn: true, Reason: "the login was already renewed somewhere else: sign in again"}
	case "refresh_token_invalidated":
		return &RenewError{SignIn: true, Reason: "the login was revoked: sign in again"}
	case "invalid_grant":
		return &RenewError{SignIn: true, Reason: "OpenAI no longer accepts the login: sign in again"}
	}
	if status == http.StatusUnauthorized {
		return &RenewError{SignIn: true, Reason: "OpenAI rejected the login: sign in again"}
	}
	return &RenewError{Reason: fmt.Sprintf("OpenAI's sign-in answered with status %d", status)}
}

// expiry is when the access token in an auth file ends.
func expiry(b []byte) time.Time {
	var doc struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return time.Time{}
	}
	exp, _ := jwtClaims(doc.Tokens.AccessToken)["exp"].(float64)
	if exp <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(exp), 0)
}

// Access is what another machine needs to use an account until Expires. It
// cannot renew the login.
type Access struct {
	Account
	Token   string `json:"-"`
	Expires time.Time
}

// AccessOf reads alias's access token from its stored login.
func AccessOf(home, alias string) (Access, error) {
	if err := ValidAlias(alias); err != nil {
		return Access{}, err
	}
	id, b, err := readIdentity(snapshotPath(home, alias))
	if b == nil {
		return Access{}, errNoAccount(alias)
	}
	if err != nil {
		return Access{}, err
	}
	var doc struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	acc := Access{Account: accountOf(home, alias, id), Expires: expiry(b)}
	if json.Unmarshal(b, &doc) != nil || doc.Tokens.AccessToken == "" || acc.Expires.IsZero() {
		return Access{}, fmt.Errorf("account %s has no usable access token: sign in again", alias)
	}
	acc.Token = doc.Tokens.AccessToken
	return acc, nil
}
