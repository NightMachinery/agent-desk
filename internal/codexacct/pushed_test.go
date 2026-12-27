package codexacct

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// endingAuth is fakeAuth with an access token that ends at ends.
func endingAuth(t *testing.T, user string, at, ends time.Time, generation string) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(fakeAuth(t, user, at, generation), &doc); err != nil {
		t.Fatal(err)
	}
	doc["tokens"].(map[string]any)["access_token"] = "e30." +
		base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d,"n":%q}`, ends.Unix(), generation))) + ".sig"
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func handout(t *testing.T, hub, alias string) Handout {
	t.Helper()
	h, _, err := HandoutOf(hub, alias)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// places is where alias's login is read from.
func places(home, alias string) []string {
	return []string{snapshotPath(home, alias), filepath.Join(home, liveName), filepath.Join(HomeOf(home, alias), liveName)}
}

func TestPushedLoginComesAndGoes(t *testing.T) {
	hub, home := t.TempDir(), t.TempDir()
	day := 24 * time.Hour
	write(t, snapshotPath(hub, "a"), endingAuth(t, "ann", t0, t0.Add(10*day), "hub1"))
	// This machine's own login, active, and renewed by Codex since it was stored.
	own := endingAuth(t, "ann", t0.Add(day), t0.Add(11*day), "own2")
	write(t, snapshotPath(home, "a"), endingAuth(t, "ann", t0, t0.Add(10*day), "own1"))
	write(t, filepath.Join(home, liveName), own)
	if err := os.MkdirAll(HomeOf(home, "a"), 0o700); err != nil {
		t.Fatal(err)
	}

	h := handout(t, hub, "a")
	if b, _ := json.Marshal(h); strings.Contains(string(b), "refresh-") {
		t.Fatal("the handout holds the renewal token")
	}
	now := t0.Add(2 * day)
	if changed, err := Take(home, h, now); err != nil || !changed {
		t.Fatalf("take: %v %v", changed, err)
	}
	for _, p := range places(home, "a") {
		if got := tokensOf([]byte(read(t, p))); got.Access != h.Access || got.Refresh != "" || got.Account != "acct-ann" {
			t.Errorf("%s was not given the pushed login", p)
		}
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v", p, st.Mode())
		}
	}
	if got := read(t, ownPath(home, "a")); got != string(own) {
		t.Error("the newest own login was not kept aside")
	}
	accounts, err := List(home)
	if err != nil || len(accounts) != 1 || !accounts[0].Pushed || !accounts[0].Active || !accounts[0].Ends.Equal(t0.Add(10*day)) || accounts[0].Email != "ann@example.invalid" {
		t.Fatalf("list: %+v %v", accounts, err)
	}
	if _, _, err := HandoutOf(home, "a"); err == nil {
		t.Error("a pushed login was handed on")
	}
	// The same again writes nothing.
	if changed, err := Take(home, h, now.Add(time.Minute)); err != nil || changed {
		t.Fatalf("again: %v %v", changed, err)
	}

	// The hub renewed: the next one everywhere. The old one does not come back.
	write(t, snapshotPath(hub, "a"), endingAuth(t, "ann", t0.Add(3*day), t0.Add(13*day), "hub2"))
	next := handout(t, hub, "a")
	if changed, err := Take(home, next, now.Add(day)); err != nil || !changed {
		t.Fatalf("next: %v %v", changed, err)
	}
	if changed, err := Take(home, h, now.Add(day)); err != nil || changed {
		t.Fatalf("an older one: %v %v", changed, err)
	}
	if _, err := SyncBack(home); err != nil {
		t.Fatal(err)
	}
	for _, p := range places(home, "a") {
		if tokensOf([]byte(read(t, p))).Access != next.Access {
			t.Errorf("%s has not got the next login", p)
		}
	}

	if changed, err := GiveBack(home, "a"); err != nil || !changed {
		t.Fatalf("give back: %v %v", changed, err)
	}
	// Bringing the files in step afterwards leaves it so.
	if _, err := SyncBack(home); err != nil {
		t.Fatal(err)
	}
	for _, p := range places(home, "a") {
		if read(t, p) != string(own) {
			t.Errorf("%s: the own login is not back", p)
		}
	}
	if _, err := os.Stat(ownPath(home, "a")); !os.IsNotExist(err) {
		t.Error("the copy kept aside is still there")
	}
}

// A sign-in made here while logins are pushed is what comes back.
func TestPushedLoginKeepsANewSignIn(t *testing.T) {
	hub, home := t.TempDir(), t.TempDir()
	write(t, snapshotPath(hub, "a"), endingAuth(t, "ann", t0, t0.Add(240*time.Hour), "hub"))
	h := handout(t, hub, "a")
	if changed, err := Take(home, h, t0); err != nil || !changed {
		t.Fatalf("a machine without the account: %v %v", changed, err)
	}
	if live, ok := Live(home); !ok || live.Email != "ann@example.invalid" {
		t.Error("the first login did not become the live one")
	}
	if changed, err := GiveBack(home, "a"); err != nil || changed {
		t.Errorf("nothing to give back: %v %v", changed, err)
	}
	mine := login(t, "ann", t0.Add(time.Hour), "mine")
	if _, err := Install(home, "a", mine, false); err != nil {
		t.Fatal(err)
	}
	if changed, err := Take(home, h, t0.Add(2*time.Hour)); err != nil || !changed {
		t.Fatalf("over a new sign-in: %v %v", changed, err)
	}
	if _, err := GiveBack(home, "a"); err != nil {
		t.Fatal(err)
	}
	if got := refreshToken(t, snapshotPath(home, "a")); got != "refresh-ann-mine" {
		t.Errorf("came back: %s", got)
	}
	if err := Remove(home, "a"); err != nil {
		t.Fatal(err)
	}
}

func TestPushedLoginRefusals(t *testing.T) {
	hub, home := t.TempDir(), t.TempDir()
	ends := t0.Add(240 * time.Hour)
	write(t, snapshotPath(hub, "a"), endingAuth(t, "ann", t0, ends, "hub"))
	h := handout(t, hub, "a")
	write(t, snapshotPath(home, "a"), endingAuth(t, "bob", t0, ends, "own"))
	before := read(t, snapshotPath(home, "a"))
	for name, c := range map[string]struct {
		h    Handout
		at   time.Time
		want string
	}{
		"another account under the name": {h, t0, "holds bob@example.invalid here"},
		"ended":                          {h, ends, "has ended"},
		"no login":                       {Handout{Alias: "a", Access: "x"}, t0, "not a Codex login"},
		"a path":                         {Handout{Alias: "../a", Access: "x"}, t0, "account name"},
	} {
		if changed, err := Take(home, c.h, c.at); err == nil || changed || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v %v", name, changed, err)
		}
	}
	h.Alias = "b"
	write(t, snapshotPath(home, "c"), endingAuth(t, "ann", t0, ends, "own"))
	if _, err := Take(home, h, t0); err == nil || !strings.Contains(err.Error(), `stored here as "c"`) {
		t.Errorf("the account under another name: %v", err)
	}
	if read(t, snapshotPath(home, "a")) != before {
		t.Error("a refused login was stored")
	}
	if _, _, err := HandoutOf(hub, "gone"); err == nil {
		t.Error("handed out an account that is not there")
	}
}
