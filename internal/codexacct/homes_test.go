package codexacct

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An inactive account runs in its own home: its login, the main home's
// other entries linked, and the login kept in step both ways.
func TestAccountHome(t *testing.T) {
	home := t.TempDir()
	if _, err := Install(home, "a", login(t, "ann", t0, "1"), false); err != nil { // a is active
		t.Fatal(err)
	}
	if _, err := Install(home, "b", login(t, "bob", t0, "1"), false); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "config.toml"), []byte("model = \"x\"\n"))
	if err := os.Mkdir(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "app-server-daemon"), 0o700); err != nil {
		t.Fatal(err)
	}

	if dir, err := PrepareHome(home, "a"); err != nil || dir != "" {
		t.Fatalf("active account: %q %v", dir, err)
	}
	if _, err := PrepareHome(home, "nobody"); err == nil {
		t.Fatal("an account not signed in got a home")
	}
	dir, err := PrepareHome(home, "b")
	if err != nil || dir != HomeOf(home, "b") {
		t.Fatalf("b: %q %v", dir, err)
	}
	if got := read(t, filepath.Join(dir, "auth.json")); got != read(t, filepath.Join(home, "auth_b.json")) {
		t.Fatal("b's home lacks its login")
	}
	for _, name := range []string{"config.toml", "sessions"} {
		if target, err := os.Readlink(filepath.Join(dir, name)); err != nil || target != filepath.Join(home, name) {
			t.Fatalf("%s not linked: %q %v", name, target, err)
		}
	}
	for _, name := range []string{"auth_a.json", "auth_b.json", "app-server-daemon", homesDir} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			t.Fatalf("%s is shared", name)
		}
	}

	// Codex refreshed the tokens in b's home: they are saved back.
	write(t, filepath.Join(dir, "auth.json"), fakeAuth(t, "bob", t0.Add(time.Hour), "2"))
	if wrote, err := Reconcile(home, "b"); err != nil || !wrote {
		t.Fatalf("save back: %v %v", wrote, err)
	}
	if !strings.Contains(read(t, filepath.Join(home, "auth_b.json")), "refresh-bob-2") {
		t.Fatal("the refreshed login was not saved")
	}
	// agent-quotas refreshed the snapshot: the home follows it.
	write(t, filepath.Join(home, "auth_b.json"), fakeAuth(t, "bob", t0.Add(2*time.Hour), "3"))
	if saved, err := ReconcileAll(home); err != nil || len(saved) != 1 {
		t.Fatalf("reconcile all: %v %v", saved, err)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "auth.json")), "refresh-bob-3") {
		t.Fatal("the home kept the older login")
	}
	if wrote, _ := Reconcile(home, "b"); wrote {
		t.Fatal("wrote though both agree")
	}

	// Forgetting b drops its home, never what its links point to.
	if err := Remove(home, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("b's home stayed")
	}
	if _, err := os.Stat(filepath.Join(home, "config.toml")); err != nil {
		t.Fatal("forgetting b removed the shared config")
	}
}
