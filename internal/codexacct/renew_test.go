package codexacct

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// signIn is a stand-in for OpenAI's sign-in: each renewal token works once.
type signIn struct {
	*httptest.Server
	t      *testing.T
	spent  map[string]bool
	calls  int
	as     string // answers with this user's login instead
	during func() // runs before it answers
	status int
	body   string
}

func newSignIn(t *testing.T) *signIn {
	s := &signIn{t: t, spent: map[string]bool{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls++
		var q map[string]string
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil || q["grant_type"] != "refresh_token" || q["client_id"] == "" {
			t.Errorf("bad request: %v %v", q, err)
		}
		if s.during != nil {
			s.during()
		}
		if s.status != 0 {
			w.Header().Set("Location", s.URL+"/elsewhere")
			w.WriteHeader(s.status)
			fmt.Fprint(w, s.body)
			return
		}
		if s.spent[q["refresh_token"]] {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"code":"refresh_token_reused","message":"secret-ish text"}}`)
			return
		}
		s.spent[q["refresh_token"]] = true
		user := strings.Split(q["refresh_token"], "-")[1]
		if s.as != "" {
			user = s.as
		}
		var doc struct{ Tokens map[string]string }
		json.Unmarshal(fakeAuth(t, user, t0, fmt.Sprintf("r%d", s.calls)), &doc)
		exp, _ := json.Marshal(map[string]any{"exp": t0.Add(240 * time.Hour).Unix()})
		doc.Tokens["access_token"] = "e30." + base64.RawURLEncoding.EncodeToString(exp) + ".sig"
		json.NewEncoder(w).Encode(doc.Tokens)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *signIn) renewer(at time.Time) Renewer {
	return Renewer{URL: s.URL, Now: func() time.Time { return at }}
}

func refreshToken(t *testing.T, path string) string {
	t.Helper()
	var doc struct{ Tokens map[string]string }
	if err := json.Unmarshal([]byte(read(t, path)), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Tokens["refresh_token"]
}

func TestRenewStoresTheNewLoginEverywhere(t *testing.T) {
	home, s := t.TempDir(), newSignIn(t)
	write(t, snapshotPath(home, "a"), fakeAuth(t, "ann", t0, "1"))
	write(t, snapshotPath(home, "b"), fakeAuth(t, "bob", t0, "1"))
	write(t, filepath.Join(home, liveName), fakeAuth(t, "ann", t0, "1"))
	own := HomeOf(home, "a")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(own, liveName), fakeAuth(t, "ann", t0, "1"))

	at := t0.Add(RenewEvery)
	got, err := s.renewer(at).Renew(context.Background(), home, "a")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Account.Active || !got.Account.LastRefresh.Equal(at) || !got.Expires.Equal(t0.Add(240*time.Hour)) || got.Elsewhere {
		t.Errorf("got %+v", got)
	}
	for _, p := range []string{snapshotPath(home, "a"), filepath.Join(home, liveName), filepath.Join(own, liveName)} {
		if r := refreshToken(t, p); r != "refresh-ann-r1" {
			t.Errorf("%s holds %q", p, r)
		}
		if info, _ := os.Stat(p); info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", p, info.Mode())
		}
	}
	if !strings.Contains(read(t, snapshotPath(home, "a")), `"OPENAI_API_KEY": null`) {
		t.Error("a field that is not a token was lost")
	}
	if r := refreshToken(t, snapshotPath(home, "b")); r != "refresh-bob-1" {
		t.Errorf("the other account changed: %q", r)
	}
	// An account that is not in use leaves the live login alone.
	if _, err := s.renewer(at).Renew(context.Background(), home, "b"); err != nil {
		t.Fatal(err)
	}
	if r := refreshToken(t, filepath.Join(home, liveName)); r != "refresh-ann-r1" {
		t.Errorf("the live login changed: %q", r)
	}
}

// The live auth can hold a newer login than the snapshot: Codex renewed it.
func TestRenewSpendsTheNewestLogin(t *testing.T) {
	home, s := t.TempDir(), newSignIn(t)
	write(t, snapshotPath(home, "a"), fakeAuth(t, "ann", t0, "1"))
	write(t, filepath.Join(home, liveName), fakeAuth(t, "ann", t0.Add(time.Hour), "2"))
	s.spent["refresh-ann-1"] = true
	if _, err := s.renewer(t0.Add(2*time.Hour)).Renew(context.Background(), home, "a"); err != nil {
		t.Fatal(err)
	}
	if !s.spent["refresh-ann-2"] {
		t.Error("the live login was not the one spent")
	}
}

func TestRenewTakesOverWhatCodexRenewedMeanwhile(t *testing.T) {
	home, s := t.TempDir(), newSignIn(t)
	live := filepath.Join(home, liveName)
	write(t, snapshotPath(home, "a"), fakeAuth(t, "ann", t0, "1"))
	write(t, live, fakeAuth(t, "ann", t0, "1"))
	s.spent["refresh-ann-1"] = true
	s.during = func() { write(t, live, fakeAuth(t, "ann", t0.Add(time.Hour), "2")) }
	got, err := s.renewer(t0.Add(time.Hour)).Renew(context.Background(), home, "a")
	if err != nil || !got.Elsewhere {
		t.Fatalf("got %+v, %v", got, err)
	}
	if r := refreshToken(t, snapshotPath(home, "a")); r != "refresh-ann-2" {
		t.Errorf("the snapshot holds %q", r)
	}
}

func TestRenewFailuresKeepTheLogin(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		as     string
		down   bool
		signIn bool
	}{
		{name: "reused", status: 401, body: `{"error":{"code":"refresh_token_reused","message":"MARK"}}`, signIn: true},
		{name: "expired", status: 400, body: `{"error":{"code":"refresh_token_expired"}}`, signIn: true},
		{name: "invalid grant", status: 400, body: `{"error":"invalid_grant","error_description":"MARK"}`, signIn: true},
		{name: "OpenAI broken", status: 503, body: `MARK`},
		{name: "too many", status: 429, body: `{"error":{"code":"MARK"}}`},
		{name: "blocked", status: 403, body: `<html>MARK</html>`},
		{name: "redirect", status: 307},
		{name: "no token", status: 200, body: `{}`},
		{name: "not JSON", status: 200, body: `MARK`},
		{name: "another account", as: "bob", signIn: true},
		{name: "unreachable", down: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, s := t.TempDir(), newSignIn(t)
			s.status, s.body, s.as = c.status, c.body, c.as
			if c.down {
				s.Close()
			}
			before := fakeAuth(t, "ann", t0, "1")
			write(t, snapshotPath(home, "a"), before)
			_, err := s.renewer(t0).Renew(context.Background(), home, "a")
			var re *RenewError
			if !errors.As(err, &re) || re.SignIn != c.signIn {
				t.Fatalf("got %#v", err)
			}
			if strings.Contains(err.Error(), "MARK") || strings.Contains(err.Error(), "refresh-ann") {
				t.Errorf("the error repeats the answer: %v", err)
			}
			if got := read(t, snapshotPath(home, "a")); got != string(before) {
				t.Errorf("the stored login changed: %s", got)
			}
			if s.calls > 1 {
				t.Errorf("%d requests", s.calls)
			}
		})
	}
}

func TestRenewNeedsAStoredAccount(t *testing.T) {
	home, s := t.TempDir(), newSignIn(t)
	if _, err := s.renewer(t0).Renew(context.Background(), home, "a"); err == nil || s.calls != 0 {
		t.Errorf("err %v, %d requests", err, s.calls)
	}
	// Nowhere to store the new login: the old one is not spent.
	write(t, snapshotPath(home, "a"), fakeAuth(t, "ann", t0, "1"))
	write(t, filepath.Join(home, lockName), nil)
	os.Chmod(home, 0o500)
	defer os.Chmod(home, 0o700)
	if _, err := s.renewer(t0).Renew(context.Background(), home, "a"); err == nil || s.calls != 0 {
		t.Errorf("err %v, %d requests", err, s.calls)
	}
}

func TestRenewDue(t *testing.T) {
	a := Account{Identity: Identity{LastRefresh: t0}}
	if a.RenewDue(t0.Add(RenewEvery-time.Minute)) || !a.RenewDue(t0.Add(RenewEvery)) {
		t.Error("due at the wrong time")
	}
	if a.Problem = "unreadable"; a.RenewDue(t0.Add(30 * 24 * time.Hour)) {
		t.Error("an unreadable login is due")
	}
}
