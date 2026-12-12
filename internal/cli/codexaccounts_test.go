package cli

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/codexacct"
)

// fakeCodexAuth is a Codex auth.json of a made-up account.
func fakeCodexAuth(t *testing.T, user string) []byte {
	t.Helper()
	claims, _ := json.Marshal(map[string]any{
		"email": user + "@example.invalid",
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": "acct-" + user, "chatgpt_user_id": "user-" + user, "chatgpt_plan_type": "plus",
		},
	})
	b, err := json.Marshal(map[string]any{
		"tokens": map[string]any{
			"id_token":      "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".sig",
			"refresh_token": "refresh-" + user, "account_id": "acct-" + user,
		},
		"last_refresh": "2026-12-01T10:00:00Z",
	})
	must(t, err)
	return b
}

// storeCodexAccount signs user in as alias in home, as a finished login
// would.
func storeCodexAccount(t *testing.T, home, alias, user string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "auth.json")
	must(t, os.WriteFile(src, fakeCodexAuth(t, user), 0o600))
	_, err := codexacct.Install(home, alias, src, false)
	must(t, err)
}

// fakeCodexLogin stands in for `codex login --device-auth`: it prints
// Codex's prompt, colors included, waits for the browser sign-in (the file
// $SIGNED_IN, holding the login the browser's account gives) and writes it
// to its Codex home.
const fakeCodexLogin = `printf '\nFollow these steps to sign in with ChatGPT using device code authorization:\n\n'
printf '1. Open this link in your browser and sign in to your account\n   \033[94mhttps://auth.example.invalid/codex/device\033[0m\n\n'
printf '2. Enter this one-time code \033[90m(expires in 15 minutes)\033[0m\n   \033[94mABCD-12345\033[0m\n\n'
while [ ! -e "$SIGNED_IN" ]; do sleep 0.02; done
if [ ! -s "$SIGNED_IN" ]; then echo 'Error: device code has expired' >&2; exit 1; fi
cp "$SIGNED_IN" "$CODEX_HOME/auth.json"
echo 'Successfully logged in'`

// fakeCodexLogins runs fakeCodexLogin for the accounts of home; writing a
// login to the returned path is the browser sign-in.
func fakeCodexLogins(t *testing.T, home string) (*loginSessions, string) {
	t.Helper()
	signedIn := filepath.Join(t.TempDir(), "signed-in")
	return &loginSessions{codexHome: home, codexCommand: func(loginHome string) *exec.Cmd {
		cmd := exec.Command("sh", "-c", fakeCodexLogin)
		cmd.Env = append(os.Environ(), "CODEX_HOME="+loginHome, "SIGNED_IN="+signedIn)
		return cmd
	}}, signedIn
}

func waitLogin(t *testing.T, l *loginSessions, id string) loginStatus {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		st, err := l.status(id)
		must(t, err)
		if st.State != "waiting" {
			return st
		}
	}
	t.Fatal("the login never ended")
	return loginStatus{}
}

func loginDirs(t *testing.T, home string) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(home, ".login-*"))
	must(t, err)
	return dirs
}

// A Codex account's login shows the link and the code, ends by itself once
// the browser sign-in is done, and stores the login as that account.
func TestCodexAccountLogin(t *testing.T) {
	home := t.TempDir()
	l, signedIn := fakeCodexLogins(t, home)
	settled := make(chan error, 1)
	l.onSettled = func(provider string, err error) {
		if provider != "codex-account:a" {
			t.Errorf("settled %q", provider)
		}
		settled <- err
	}
	st, err := l.start("codex-account:a")
	must(t, err)
	if st.Flow != "device" || st.URL != "https://auth.example.invalid/codex/device" || st.UserCode != "ABCD-12345" {
		t.Fatalf("started: %+v", st)
	}
	if status, err := l.status(st.ID); err != nil || status.State != "waiting" {
		t.Fatalf("before the sign-in: %+v, %v", status, err)
	}
	if _, err := os.Stat(filepath.Join(home, "auth.json")); err == nil {
		t.Fatal("the live login was written before the sign-in")
	}
	must(t, os.WriteFile(signedIn, fakeCodexAuth(t, "ann"), 0o600))
	status := waitLogin(t, l, st.ID)
	if status.State != "done" || !strings.Contains(status.Note, "signed in as ann@example.invalid") || !strings.Contains(status.Note, "uses now") {
		t.Fatalf("ended: %+v", status)
	}
	if err := <-settled; err != nil {
		t.Fatalf("settled with %v", err)
	}
	accounts, err := codexacct.List(home)
	must(t, err)
	if len(accounts) != 1 || accounts[0].Alias != "a" || !accounts[0].Active || accounts[0].Email != "ann@example.invalid" {
		t.Fatalf("accounts: %+v", accounts)
	}
	if left := loginDirs(t, home); len(left) != 0 {
		t.Fatalf("the login's private home was left behind: %v", left)
	}
	// Its result stays readable for the page that started it.
	if again, err := l.status(st.ID); err != nil || again.State != "done" {
		t.Fatalf("read again: %+v, %v", again, err)
	}
}

// Signing in with the browser on another account's ChatGPT login stores
// nothing and says whose login it was.
func TestCodexAccountLoginWrongAccount(t *testing.T) {
	home := t.TempDir()
	storeCodexAccount(t, home, "a", "ann")
	l, signedIn := fakeCodexLogins(t, home)
	st, err := l.start("codex-account:b")
	must(t, err)
	must(t, os.WriteFile(signedIn, fakeCodexAuth(t, "ann"), 0o600))
	status := waitLogin(t, l, st.ID)
	if status.State != "failed" || !strings.Contains(status.Error, `stored as "a"`) {
		t.Fatalf("ended: %+v", status)
	}
	if accounts, _ := codexacct.List(home); len(accounts) != 1 {
		t.Fatalf("accounts: %+v", accounts)
	}
	if left := loginDirs(t, home); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// A login that fails or is cancelled leaves nothing behind.
func TestCodexAccountLoginFailsAndCancels(t *testing.T) {
	home := t.TempDir()
	l, signedIn := fakeCodexLogins(t, home)
	st, err := l.start("codex-account:a")
	must(t, err)
	must(t, os.WriteFile(signedIn, nil, 0o600)) // the code ran out
	status := waitLogin(t, l, st.ID)
	if status.State != "failed" || !strings.Contains(status.Error, "device code has expired") {
		t.Fatalf("ended: %+v", status)
	}
	must(t, os.Remove(signedIn))

	st, err = l.start("codex-account:a")
	must(t, err)
	if len(loginDirs(t, home)) != 1 {
		t.Fatal("no private home while the login is open")
	}
	l.cancel(st.ID)
	if left := loginDirs(t, home); len(left) != 0 {
		t.Fatalf("left behind after cancel: %v", left)
	}
	if _, err := l.status(st.ID); err == nil {
		t.Fatal("a cancelled login still has a status")
	}
	if accounts, _ := codexacct.List(home); len(accounts) != 0 {
		t.Fatalf("accounts: %+v", accounts)
	}
	for _, bad := range []string{"codex-account:", "codex-account:Bad", "codex-account:a b", "codex-account:../x"} {
		if _, err := l.start(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if left := loginDirs(t, home); len(left) != 0 {
		t.Fatalf("left behind after refusals: %v", left)
	}
}

// A login that never prints its prompt removes its private home too.
func TestCodexAccountLoginDoesNotStart(t *testing.T) {
	home := t.TempDir()
	l := &loginSessions{codexHome: home, codexCommand: func(string) *exec.Cmd {
		return exec.Command("sh", "-c", `echo "Error: no network" >&2; exit 1`)
	}}
	if _, err := l.start("codex-account:a"); err == nil || !strings.Contains(err.Error(), "no network") {
		t.Fatalf("got %v", err)
	}
	if left := loginDirs(t, home); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestCodexQuotaAndMachine(t *testing.T) {
	home := t.TempDir()
	storeCodexAccount(t, home, "a", "ann")
	storeCodexAccount(t, home, "b", "bob")
	until, read, later := 2000.0, 1000.0, 1500.0
	m := codexMachineOf(home, map[string]CodexQuota{
		"a":    {Verdict: "blocked", AvailableAt: &until, CheckedAt: &read},
		"auth": {Verdict: "usable", CheckedAt: &later},
		"b":    {Verdict: "usable", CheckedAt: &read},
	})
	if len(m.Accounts) != 2 || m.Stray != "" || m.Error != "" {
		t.Fatalf("machine: %+v", m)
	}
	// The reading of the live login by itself is no account's: after a
	// switch it would be the previous account's.
	if a := m.Accounts[0]; !a.Active || a.Quota == nil || a.Quota.Verdict != "blocked" || *a.Quota.AvailableAt != until {
		t.Fatalf("a: %+v %+v", a, a.Quota)
	}
	if b := m.Accounts[1]; b.Active || b.Quota == nil || b.Quota.Verdict != "usable" {
		t.Fatalf("b: %+v", b)
	}
	// A live login no account holds is named.
	must(t, os.WriteFile(filepath.Join(home, "auth.json"), fakeCodexAuth(t, "zed"), 0o600))
	if m := codexMachineOf(home, nil); m.Stray != "zed@example.invalid" || m.Accounts[0].Active {
		t.Fatalf("stray: %+v", m)
	}
	if m := codexMachineOf(filepath.Join(home, "none"), nil); len(m.Accounts) != 0 || m.Accounts == nil {
		t.Fatalf("no home: %+v", m)
	}
}

// Use from the terminal and from the dashboard's relay swaps the live
// login and has agent-quotas read Codex again.
func TestCodexUse(t *testing.T) {
	h := newHarness(t)
	home := filepath.Join(h.home, ".codex")
	must(t, os.MkdirAll(home, 0o700))
	storeCodexAccount(t, home, "a", "ann")
	storeCodexAccount(t, home, "b", "bob")
	var refreshed []string
	fakeKeeper(t, h, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/refresh":
			var body struct{ IDs []string }
			json.NewDecoder(r.Body).Decode(&body)
			refreshed = append(refreshed, body.IDs...)
			w.Write([]byte(`{}`))
		case r.URL.Path == "/v1/accounts":
			w.Write([]byte(`{"accounts":[{"id":"codex:a","verdict":"blocked","blocked_until":4102444800},{"id":"codex:b","verdict":"usable"},{"id":"claude:work","verdict":"usable"},{"id":"codex:other/a","verdict":"usable"}]}`))
		default:
			http.NotFound(w, r)
		}
	})
	out, errOut, code := h.run(nil, "", "codex", "accounts")
	if code != 0 {
		t.Fatalf("accounts: exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "* a") || !strings.Contains(out, "ann@example.invalid") || !strings.Contains(out, "out of quota until") || !strings.Contains(out, "quota left") {
		t.Fatalf("accounts:\n%s", out)
	}
	out, errOut, code = h.run(nil, "", "codex", "use", "b")
	if code != 0 || !strings.Contains(out, "now uses account b (it was a)") {
		t.Logf("stderr: %s", errOut)
		t.Fatalf("use: %s", out)
	}
	if active, _ := codexacct.Active(home); active != "b" {
		t.Fatalf("active %q", active)
	}
	if strings.Join(refreshed, ",") != "codex" {
		t.Fatalf("refreshed %v", refreshed)
	}
	if _, _, code := h.run(nil, "", "codex", "use", "nobody"); code == 0 {
		t.Fatal("an unknown account was used")
	}

	s, hd := testServer(t, h)
	status, body, _ := do(t, hd, "POST", "/api/quota", `{"action":"codex-use","profile":"a"}`, dashboard)
	if status != 200 || !strings.Contains(body, "now uses account a") {
		t.Fatalf("relay use: %d %s", status, body)
	}
	status, body, _ = do(t, hd, "POST", "/api/quota", `{"action":"codex-accounts"}`, dashboard)
	var m CodexMachine
	must(t, json.Unmarshal([]byte(body), &m))
	if status != 200 || len(m.Accounts) != 2 || !m.Accounts[0].Active || m.Accounts[0].Quota == nil || m.Accounts[0].Quota.Verdict != "blocked" {
		t.Fatalf("accounts: %d %s", status, body)
	}
	// A switch says which account it left, the first one too.
	if m.Rotation == nil || m.Rotation.Last == nil || m.Rotation.Last.From != "b" || m.Rotation.Last.To != "a" || m.Rotation.Last.Why != rotationByHand {
		t.Fatalf("the last switch: %s", body)
	}
	if strings.Contains(body, "refresh-") {
		t.Fatal("a token left the server")
	}
	note, err := s.runAct(s.a, stoppedAct{Action: "codex-forget", Profile: "b"})
	if err != nil || !strings.Contains(note, "forgotten") {
		t.Fatalf("forget: %q, %v", note, err)
	}
	if accounts, _ := codexacct.List(home); len(accounts) != 1 {
		t.Fatalf("accounts: %+v", accounts)
	}
}
