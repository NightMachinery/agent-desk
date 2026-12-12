package codexacct

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAuth is a Codex auth.json for a made-up account: user names the
// account, refresh the tokens' generation.
func fakeAuth(t *testing.T, user string, refresh time.Time, generation string) []byte {
	t.Helper()
	claims, _ := json.Marshal(map[string]any{
		"email": user + "@example.invalid",
		authClaim: map[string]any{
			"chatgpt_account_id": "acct-" + user,
			"chatgpt_user_id":    "user-" + user,
			"chatgpt_plan_type":  "plus",
		},
	})
	jwt := "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".sig"
	b, err := json.Marshal(map[string]any{
		"OPENAI_API_KEY": nil,
		"tokens": map[string]any{
			"id_token": jwt, "access_token": "access-" + user + "-" + generation,
			"refresh_token": "refresh-" + user + "-" + generation, "account_id": "acct-" + user,
		},
		"last_refresh": refresh.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// login writes a fresh login of user to a file outside the home, as a
// finished `codex login` leaves it.
func login(t *testing.T, user string, at time.Time, generation string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "auth.json")
	write(t, p, fakeAuth(t, user, at, generation))
	return p
}

func TestValidAlias(t *testing.T) {
	for _, ok := range []string{"a", "plus-1", "0x", strings.Repeat("a", 32)} {
		if err := ValidAlias(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "A", "-a", "a b", "a/b", "a.b", "../x", strings.Repeat("a", 33)} {
		if ValidAlias(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestIdentity(t *testing.T) {
	id, err := identityOf(fakeAuth(t, "ann", t0, "1"))
	if err != nil {
		t.Fatal(err)
	}
	if id.Email != "ann@example.invalid" || id.AccountID != "acct-ann" || id.UserID != "user-ann" || id.Plan != "plus" || !id.LastRefresh.Equal(t0) {
		t.Fatalf("identity: %+v", id)
	}
	other, _ := identityOf(fakeAuth(t, "bob", t0, "1"))
	later, _ := identityOf(fakeAuth(t, "ann", t0.Add(time.Hour), "2"))
	if id.Same(other) || !id.Same(later) {
		t.Fatalf("same: ann/bob %v, ann/ann %v", id.Same(other), id.Same(later))
	}
	for _, bad := range []string{`not json`, `{}`, `{"OPENAI_API_KEY":"sk-x"}`} {
		if _, err := identityOf([]byte(bad)); err == nil {
			t.Errorf("%s read as a ChatGPT login", bad)
		}
	}
	if (Identity{}).Same(Identity{}) {
		t.Fatal("two files with no login are the same account")
	}
}

// The first sign-in becomes the live login; later ones of other accounts
// are stored beside it and leave it alone.
func TestInstallAndList(t *testing.T) {
	home := t.TempDir()
	res, err := Install(home, "a", login(t, "ann", t0, "1"), false)
	if err != nil || !res.Activated || res.Replaced {
		t.Fatalf("first install: %+v, %v", res, err)
	}
	res, err = Install(home, "b", login(t, "bob", t0, "1"), false)
	if err != nil || res.Activated {
		t.Fatalf("second install: %+v, %v", res, err)
	}
	accounts, err := List(home)
	if err != nil || len(accounts) != 2 {
		t.Fatalf("list: %+v, %v", accounts, err)
	}
	if a := accounts[0]; a.Alias != "a" || !a.Active || a.Email != "ann@example.invalid" || a.Plan != "plus" {
		t.Fatalf("a: %+v", a)
	}
	if b := accounts[1]; b.Alias != "b" || b.Active {
		t.Fatalf("b: %+v", b)
	}
	if active, _ := Active(home); active != "a" {
		t.Fatalf("active %q", active)
	}
	for _, name := range []string{"auth.json", "auth_a.json", "auth_b.json"} {
		st, err := os.Stat(filepath.Join(home, name))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v, %v", name, st, err)
		}
	}
	// Files of other tools are not accounts.
	write(t, filepath.Join(home, "auth_Old Backup.json"), fakeAuth(t, "cat", t0, "1"))
	write(t, filepath.Join(home, "auth.json.lock"), nil)
	if accounts, _ := List(home); len(accounts) != 2 {
		t.Fatalf("foreign files listed: %+v", accounts)
	}
}

// A sign-in made with the browser on the wrong ChatGPT account is refused.
func TestInstallRefusesWrongAccount(t *testing.T) {
	home := t.TempDir()
	if _, err := Install(home, "a", login(t, "ann", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(home, "b", login(t, "ann", t0, "2"), false); err == nil || !strings.Contains(err.Error(), `stored as "a"`) {
		t.Fatalf("the same account under a second name: %v", err)
	}
	if _, err := Install(home, "a", login(t, "bob", t0, "1"), false); err == nil || !strings.Contains(err.Error(), "ann@example.invalid") {
		t.Fatalf("another account over a: %v", err)
	}
	if strings.Contains(read(t, filepath.Join(home, "auth_a.json")), "bob") {
		t.Fatal("a refused login was stored")
	}
	res, err := Install(home, "a", login(t, "bob", t0, "1"), true)
	if err != nil || !res.Replaced || res.Activated {
		t.Fatalf("replacing a: %+v, %v", res, err)
	}
	if _, err := Install(home, "a", filepath.Join(home, "missing.json"), false); err == nil {
		t.Fatal("a missing login was stored")
	}
	if _, err := Install(home, "Bad Name", login(t, "cat", t0, "1"), false); err == nil {
		t.Fatal("a bad alias was accepted")
	}
}

// Signing the active account in again renews the live login too: that is
// how an expired one is repaired.
func TestInstallRenewsActive(t *testing.T) {
	home := t.TempDir()
	if _, err := Install(home, "a", login(t, "ann", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	res, err := Install(home, "a", login(t, "ann", t0.Add(time.Hour), "2"), false)
	if err != nil || !res.Activated || !res.Replaced {
		t.Fatalf("renewing: %+v, %v", res, err)
	}
	if live := read(t, filepath.Join(home, "auth.json")); !strings.Contains(live, "refresh-ann-2") {
		t.Fatal("the live login was not renewed")
	}
}

// Codex renews tokens in the live auth only; the snapshot follows it.
func TestSyncBack(t *testing.T) {
	home := t.TempDir()
	if _, err := Install(home, "a", login(t, "ann", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	if alias, err := SyncBack(home); alias != "" || err != nil {
		t.Fatalf("nothing to sync: %q, %v", alias, err)
	}
	renewed := fakeAuth(t, "ann", t0.Add(time.Hour), "2")
	write(t, filepath.Join(home, "auth.json"), renewed)
	if alias, err := SyncBack(home); alias != "a" || err != nil {
		t.Fatalf("sync: %q, %v", alias, err)
	}
	if read(t, filepath.Join(home, "auth_a.json")) != string(renewed) {
		t.Fatal("the snapshot did not follow the live login")
	}
	// A snapshot newer than the live login wins the other way.
	newest := fakeAuth(t, "ann", t0.Add(2*time.Hour), "3")
	write(t, filepath.Join(home, "auth_a.json"), newest)
	if alias, err := SyncBack(home); alias != "a" || err != nil {
		t.Fatalf("sync: %q, %v", alias, err)
	}
	if read(t, filepath.Join(home, "auth.json")) != string(newest) {
		t.Fatal("the live login did not follow the newer snapshot")
	}
	// A live login no alias holds is left alone, as is a home with none.
	write(t, filepath.Join(home, "auth.json"), fakeAuth(t, "zed", t0, "1"))
	if alias, err := SyncBack(home); alias != "" || err != nil {
		t.Fatalf("a stranger synced: %q, %v", alias, err)
	}
	if alias, err := SyncBack(filepath.Join(home, "none")); alias != "" || err != nil {
		t.Fatalf("no home: %q, %v", alias, err)
	}
	// A home with no stored account is left untouched.
	plain := t.TempDir()
	write(t, filepath.Join(plain, "auth.json"), fakeAuth(t, "zed", t0, "1"))
	if alias, err := SyncBack(plain); alias != "" || err != nil {
		t.Fatalf("plain home: %q, %v", alias, err)
	}
	if entries, _ := os.ReadDir(plain); len(entries) != 1 {
		t.Fatalf("a plain home was written to: %v", entries)
	}
}

// Use saves the renewed live login into its snapshot, then swaps.
func TestUse(t *testing.T) {
	home := t.TempDir()
	if _, err := Install(home, "a", login(t, "ann", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(home, "b", login(t, "bob", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "auth.json"), fakeAuth(t, "ann", t0.Add(time.Hour), "2"))
	was, err := Use(home, "b")
	if err != nil || was != "a" {
		t.Fatalf("use b: was %q, %v", was, err)
	}
	if !strings.Contains(read(t, filepath.Join(home, "auth_a.json")), "refresh-ann-2") {
		t.Fatal("a's renewed login was lost in the swap")
	}
	if live := read(t, filepath.Join(home, "auth.json")); live != read(t, filepath.Join(home, "auth_b.json")) {
		t.Fatal("the live login is not b's")
	}
	if st, _ := os.Stat(filepath.Join(home, "auth.json")); st.Mode().Perm() != 0o600 {
		t.Fatalf("live mode %v", st.Mode())
	}
	if active, _ := Active(home); active != "b" {
		t.Fatalf("active %q", active)
	}
	if was, err := Use(home, "b"); err != nil || was != "b" {
		t.Fatalf("use b again: was %q, %v", was, err)
	}
	if _, err := Use(home, "c"); err == nil || !strings.Contains(err.Error(), "no Codex account") {
		t.Fatalf("use of an unknown account: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, strayName)); err == nil {
		t.Fatal("a stored account's login was kept aside as a stray")
	}
}

// A login made outside the desk is kept aside when a swap replaces it.
func TestUseKeepsStrayLogin(t *testing.T) {
	home := t.TempDir()
	stray := fakeAuth(t, "zed", t0, "1")
	write(t, filepath.Join(home, "auth.json"), stray)
	if _, err := Install(home, "a", login(t, "ann", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(home, "auth.json")) != string(stray) {
		t.Fatal("storing an account replaced another account's live login")
	}
	was, err := Use(home, "a")
	if err != nil || was != "" {
		t.Fatalf("use a: was %q, %v", was, err)
	}
	if read(t, filepath.Join(home, strayName)) != string(stray) {
		t.Fatal("the stray login was not kept")
	}
}

func TestRemove(t *testing.T) {
	home := t.TempDir()
	if _, err := Install(home, "a", login(t, "ann", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	if err := Remove(home, "a"); err != nil {
		t.Fatal(err)
	}
	if accounts, _ := List(home); len(accounts) != 0 {
		t.Fatalf("still listed: %+v", accounts)
	}
	if _, err := os.Stat(filepath.Join(home, "auth.json")); err != nil {
		t.Fatal("removing the snapshot removed the live login")
	}
	if err := Remove(home, "a"); err == nil {
		t.Fatal("removed twice")
	}
}

func TestHome(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if h := Home(get, "/u"); h != "/u/.codex" {
		t.Fatal(h)
	}
	env["CODEX_HOME"] = "/elsewhere"
	if h := Home(get, "/u"); h != "/elsewhere" {
		t.Fatal(h)
	}
}
