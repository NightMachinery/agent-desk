package codexacct

// Account homes: an interactive Codex on an account that is not the active
// one runs in that account's own Codex home, <home>/.agent-desk/homes/<alias>.
// It holds the account's own auth.json and links everything else of the
// main home (config, instructions, sessions, history), so the session looks
// like any other and `codex resume` finds it.
//
// A refresh token works once, so the account's login must not fork: the
// home's auth.json and the account's snapshot are kept in step, newest
// refresh winning (Reconcile), when a run starts, when it ends, and on the
// desk server's timer while it runs.

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// homesDir holds the account homes, inside the main home so they move with it.
const homesDir = ".agent-desk"

// unlinked are the main home's entries an account home does not share: the
// logins and their locks, the account homes themselves, and the desktop
// app's server, which runs with the active login.
func unlinked(name string) bool {
	switch name {
	case homesDir, lockName, strayName, "app-server-control", "app-server-daemon", "ipc", ".tmp", "tmp":
		return true
	}
	return strings.HasPrefix(name, "auth") || strings.HasPrefix(name, ".agent-desk-auth-")
}

// HomeOf is alias's own Codex home.
func HomeOf(home, alias string) string {
	return filepath.Join(home, homesDir, "homes", alias)
}

// PrepareHome readies alias's home for a run and returns it, or "" when
// alias is the active account (a run then uses the main home, which holds
// its login already).
func PrepareHome(home, alias string) (string, error) {
	if err := ValidAlias(alias); err != nil {
		return "", err
	}
	unlock, err := lock(home)
	if err != nil {
		return "", err
	}
	defer unlock()
	if _, err := os.Stat(snapshotPath(home, alias)); err != nil {
		return "", errNoAccount(alias)
	}
	if active, err := Active(home); err != nil {
		return "", err
	} else if active == alias {
		return "", nil
	}
	dir := HomeOf(home, alias)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := linkShared(home, dir); err != nil {
		return "", err
	}
	if _, err := reconcile(home, alias); err != nil {
		return "", err
	}
	return dir, nil
}

// linkShared links into dir each entry of the main home it lacks.
func linkShared(home, dir string) error {
	entries, err := os.ReadDir(home)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if unlinked(name) {
			continue
		}
		target := filepath.Join(dir, name)
		if _, err := os.Lstat(target); err == nil {
			continue // linked already, or the account home's own
		}
		if err := os.Symlink(filepath.Join(home, name), target); err != nil && !os.IsExist(err) {
			return err
		}
	}
	return nil
}

func hasHome(home, alias string) bool {
	_, err := os.Stat(HomeOf(home, alias))
	return err == nil
}

// Reconcile brings alias's home and its snapshot in step: the login
// refreshed last wins. It returns whether it wrote anything; an alias with
// no home is left alone.
func Reconcile(home, alias string) (bool, error) {
	if err := ValidAlias(alias); err != nil {
		return false, err
	}
	if !hasHome(home, alias) {
		return false, nil
	}
	unlock, err := lock(home)
	if err != nil {
		return false, err
	}
	defer unlock()
	return reconcile(home, alias)
}

// ReconcileAll reconciles every account home; it returns the aliases it
// wrote for.
func ReconcileAll(home string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(home, homesDir, "homes"))
	if err != nil {
		return nil, nil
	}
	var out []string
	for _, e := range entries {
		if ValidAlias(e.Name()) != nil {
			continue
		}
		wrote, err := Reconcile(home, e.Name())
		if err != nil {
			return out, err
		}
		if wrote {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func reconcile(home, alias string) (bool, error) {
	snapPath := snapshotPath(home, alias)
	snap, snapBytes, err := readIdentity(snapPath)
	if err != nil {
		return false, nil // forgotten, or unreadable: nothing to keep in step
	}
	authPath := filepath.Join(HomeOf(home, alias), liveName)
	got, gotBytes, err := readIdentity(authPath)
	switch {
	case err != nil || !got.Same(snap):
		// No login yet (or another account's): the snapshot's.
		return true, writeAuth(authPath, snapBytes)
	case bytes.Equal(gotBytes, snapBytes):
		return false, nil
	case got.LastRefresh.After(snap.LastRefresh):
		// Codex refreshed the tokens in the account home.
		if err := writeAuth(snapPath, gotBytes); err != nil {
			return false, err
		}
		// The account may have become the active one meanwhile.
		if live, liveBytes, err := readIdentity(filepath.Join(home, liveName)); err == nil && live.Same(got) && !bytes.Equal(liveBytes, gotBytes) &&
			!live.LastRefresh.After(got.LastRefresh) {
			return true, writeAuth(filepath.Join(home, liveName), gotBytes)
		}
		return true, nil
	default:
		// The snapshot is newer (agent-quotas or the live login refreshed it).
		return true, writeAuth(authPath, snapBytes)
	}
}

// RemoveHome deletes alias's home: its login and the links (never what
// they point to).
func RemoveHome(home, alias string) error {
	if err := ValidAlias(alias); err != nil {
		return err
	}
	return os.RemoveAll(HomeOf(home, alias))
}

func errNoAccount(alias string) error {
	return fmt.Errorf("no Codex account %q is signed in here", alias)
}
