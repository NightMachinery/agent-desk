package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// notifyConfig writes a config whose notify and dismiss commands log their
// payloads to log; notify prints a handle, the log's line count.
func notifyConfig(t *testing.T, h *harness, log, extra string) {
	t.Helper()
	cfg := filepath.Join(h.home, ".config", "agent-desk", "config.toml")
	must(t, os.MkdirAll(filepath.Dir(cfg), 0o755))
	must(t, os.WriteFile(cfg, []byte(`notify_command = "cat >> '`+log+`'; printf 'H%s\n' $(wc -l < '`+log+`')"
dismiss_command = "cat >> '`+log+`'"
base_url = "https://desk.example.net/"
`+extra), 0o644))
}

func kinds(h *harness, kind string) []store.Event {
	var out []store.Event
	for _, e := range h.loadDesk().Events {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// Spec acceptance 7.
func TestNotifyChannelsAndTakeBack(t *testing.T) {
	h := newHarness(t)
	log := filepath.Join(t.TempDir(), "hooks.jsonl")
	notifyConfig(t, h, log, "")
	h.ok(nil, "", "pref", "set", "notify.remote", "always", "--class", "ask-blocked")
	h.ok(nil, "", "pref", "set", "notify.remote.dest", "example-chat")
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	q := h.ok(a, "ctx", "ask", "--blocked", "--title", "Which split?")

	got := readHookLog(t, log)
	if len(got) != 2 || got[0].Channel != "desktop" || got[1].Channel != "remote" || got[1].Dest != "example-chat" {
		t.Fatalf("raised: %+v", got)
	}
	if got[0].Class != "ask-blocked" || got[0].URL != "https://desk.example.net/#/p/example-proj/r1/coord?item="+q ||
		got[0].Project != "example-proj" || !strings.HasPrefix(got[0].AgentTitle, "claude ") {
		t.Fatalf("payload: %+v", got[0])
	}
	ns := kinds(h, "notified")
	if len(ns) != 2 || desk.Meta(ns[0])["handle"] != "H1" || desk.Meta(ns[1])["handle"] != "H2" ||
		desk.Meta(ns[0])["host"] != "host-a" {
		t.Fatalf("notified: %+v", ns)
	}

	h.ok(nil, "", "answer", q, "B")
	got = readHookLog(t, log)[2:]
	if len(got) != 2 || got[0].Action != "dismiss" || got[0].Handle != "H1" || got[1].Handle != "H2" ||
		got[1].Channel != "remote" || got[0].Cause == nil || got[0].Cause.Kind != "answer" {
		t.Fatalf("taken back: %+v", got)
	}
	if xs := kinds(h, "retracted"); len(xs) != 2 || xs[0].Ref != ns[0].ID || xs[1].Ref != ns[1].ID {
		t.Fatalf("retracted: %+v", xs)
	}
	// Nothing is taken back twice.
	h.ok(nil, "", "read", "example-proj")
	if n := len(readHookLog(t, log)); n != 4 {
		t.Fatalf("taken back again: %d hooks", n)
	}

	// A newer set takes back the old slot's notification.
	h.ok(a, "", "set", "findings", "first")
	old := kinds(h, "set")[0]
	n := store.Event{ID: "01ZZZZZZZZZZZZZZZZZZZZZZZZ", TS: "2026-03-04T10:00:00+01:00", Host: "host-a", Kind: "notified",
		Path: old.Path, Ref: old.ID, Meta: json.RawMessage(`{"channel":"desktop","handle":"H-slot","host":"host-a"}`)}
	st, err := store.Open(h.desk)
	must(t, err)
	must(t, st.Append(n))
	st.Close()
	h.ok(a, "", "set", "findings", "second")
	if got = readHookLog(t, log); len(got) != 5 || got[4].Handle != "H-slot" || got[4].Cause.Kind != "set" {
		t.Fatalf("slot take-back: %+v", got[4:])
	}
}

// Spec acceptance 8: two machines.
func TestNotifyAcrossMachines(t *testing.T) {
	ha, hb := newHarness(t), newHarness(t)
	hb.host = "host-b"
	logA, logB := filepath.Join(t.TempDir(), "a.jsonl"), filepath.Join(t.TempDir(), "b.jsonl")
	notifyConfig(t, ha, logA, "")
	notifyConfig(t, hb, logB, "")
	ha.ok(nil, "", "pref", "set", "notify.desktop", "all")
	ha.ok(nil, "", "pref", "set", "notify.remote", "always")
	a := ha.as(sessA)
	ha.ok(a, "", "join", "r1/coord")
	tn := ha.ok(a, "x", "tell", "--notify", "--title", "Look")
	if got := readHookLog(t, logA); len(got) != 2 {
		t.Fatalf("on A: %+v", got)
	}
	snap := func(h *harness) string {
		p := filepath.Join(t.TempDir(), "s.db")
		h.ok(nil, "", "snapshot", p)
		return p
	}

	// B raises its own desktop notification at import, once, and no remote.
	hb.ok(nil, "", "merge", snap(ha))
	hb.ok(nil, "", "merge", snap(ha))
	got := readHookLog(t, logB)
	if len(got) != 1 || got[0].Channel != "desktop" || got[0].DisplayID != tn || got[0].Local {
		t.Fatalf("on B: %+v", got)
	}

	// Read on B: B takes back its own and the remote one, not A's desktop.
	hb.ok(nil, "", "read", tn)
	got = readHookLog(t, logB)[1:]
	if len(got) != 2 || got[0].Channel != "desktop" || got[1].Channel != "remote" {
		t.Fatalf("B takes back: %+v", got)
	}
	// After the merge A takes back its desktop one only.
	ha.ok(nil, "", "merge", snap(hb))
	got = readHookLog(t, logA)[2:]
	if len(got) != 1 || got[0].Channel != "desktop" || got[0].Handle != "H1" {
		t.Fatalf("A takes back: %+v", got)
	}

	// Both read before merging: each takes back the remote one.
	t2 := ha.ok(a, "y", "tell", "--notify", "--title", "Again")
	hb.ok(nil, "", "merge", snap(ha))
	ha.ok(nil, "", "read", t2)
	hb.ok(nil, "", "read", t2)
	remote := func(log string) int {
		n := 0
		for _, p := range readHookLog(t, log) {
			if p.Action == "dismiss" && p.Channel == "remote" && p.DisplayID == t2 {
				n++
			}
		}
		return n
	}
	if remote(logA) != 1 || remote(logB) != 1 {
		t.Fatalf("remote take-backs: A %d, B %d", remote(logA), remote(logB))
	}
	ha.ok(nil, "", "merge", snap(hb))
	hb.ok(nil, "", "merge", snap(ha))
	if remote(logA) != 1 || remote(logB) != 1 {
		t.Fatal("a merge took the remote one back again")
	}
}

// Spec acceptance 9, and the old behaviour without settings.
func TestNotifyResponses(t *testing.T) {
	h := newHarness(t)
	log := filepath.Join(t.TempDir(), "hooks.jsonl")
	notifyConfig(t, h, log, "away_command = \"exit 1\"\n")
	const uuid = "22222222-0000-4000-8000-000000000011"
	writePaseoRecord(t, h.paseo, uuid, sessA, "", "Rerun coordinator")
	env := map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessA, "PASEO_AGENT_ID": uuid}
	h.ok(env, "", "join", "r1/coord")
	tl := h.ok(env, "Live.", "tell", "--title", "Deploy finished")
	h.respond = func(name string, args []string) (string, error) { return `{"status":"sent"}`, nil }
	if n := len(readHookLog(t, log)); n != 0 {
		t.Fatalf("a plain tell notified: %d", n)
	}

	m1 := h.ok(nil, "", "reply", tl, "check the feed")
	r1 := h.ok(env, "Done.", "tell", "--re", m1)
	got := readHookLog(t, log)
	// Remote is away for responses, and away_command says the user is here.
	if len(got) != 1 || got[0].Class != "response" || got[0].Channel != "desktop" || got[0].DisplayID != r1 ||
		got[0].AgentTitle != "Rerun coordinator" {
		t.Fatalf("response: %+v", got)
	}
	m2 := h.ok(nil, "", "reply", tl, "ok")
	h.ok(env, "Noted.", "tell", "--re", m2, "--quiet")
	if n := len(readHookLog(t, log)); n != 1 {
		t.Fatalf("--quiet notified: %d", n)
	}
	h.fails(nil, "", "notify.remote is off, away or always", "reply", tl, "--notify-remote", "loud", "x")
	m3 := h.ok(nil, "", "reply", tl, "--notify-desktop", "none", "--notify-remote", "always", "tell me on the phone")
	h.ok(env, "Will do.", "tell", "--re", m3)
	if got = readHookLog(t, log)[1:]; len(got) != 1 || got[0].Channel != "remote" {
		t.Fatalf("per-message override: %+v", got)
	}
}

func TestOpenURL(t *testing.T) {
	h := newHarness(t)
	notifyConfig(t, h, filepath.Join(t.TempDir(), "l"), "")
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	tl := h.ok(a, "x", "tell", "--title", "T")
	h.respond = func(name string, args []string) (string, error) { return "", nil }
	h.ok(nil, "", "open", tl)
	c := *h.calls
	if len(c) == 0 || !strings.HasSuffix(c[len(c)-1], " https://desk.example.net/#/p/example-proj/r1/coord?item="+tl) {
		t.Fatalf("open: %q", c)
	}
}

// A desktop target in ssh_hosts gets the event pushed at once.
func TestNotifyPushesToSSHHosts(t *testing.T) {
	h := newHarness(t)
	self, err := os.Executable()
	must(t, err)
	remoteHome := filepath.Join(t.TempDir(), "remote-desk")
	fake := filepath.Join(t.TempDir(), "fake-ssh")
	must(t, os.WriteFile(fake, []byte("#!/bin/sh\nshift 3\nexec sh -c \"$1\"\n"), 0o755))
	notifyConfig(t, h, filepath.Join(t.TempDir(), "l"), "[ssh_hosts]\nhost-b = \"host-b.example.net\"\n")
	agent := h.as(sessA)
	agent["AGENT_DESK_SSH"] = fake
	agent["AGENT_DESK_REMOTE_COMMAND"] = "AGENT_DESK_AS_CLI=1 AGENT_DESK_HOME='" + remoteHome +
		"' AGENT_DESK_HOST=host-b AGENT_DESK_CONFIG=/nonexistent '" + self + "'"
	h.ok(nil, "", "pref", "set", "notify.desktop", "origin,host-b", "--class", "ask-blocked")
	h.ok(agent, "", "join", "r1/coord")
	q := h.ok(agent, "ctx", "ask", "--blocked", "--title", "Which?")
	hb := *h
	hb.desk, hb.host = remoteHome, "host-b"
	if !strings.Contains(hb.ok(nil, "", "show", "--format", "md"), "Which?") {
		t.Fatalf("%s was not pushed to host-b", q)
	}
}

// A notify-run that cannot get the lock gives up after notifyLockWait and
// names the holder, instead of queueing forever behind a stuck one.
func TestNotifyLockGivesUp(t *testing.T) {
	a := &App{Home: t.TempDir()}
	unlock, err := a.lockNotify()
	must(t, err)
	defer unlock()
	old := notifyLockWait
	notifyLockWait = 300 * time.Millisecond
	defer func() { notifyLockWait = old }()
	_, err = a.lockNotify()
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("held by pid %d since ", os.Getpid())) {
		t.Fatalf("second lock: %v", err)
	}
	unlock()
	again, err := a.lockNotify()
	must(t, err)
	again()
}

// A hook that outlives hookTimeout is killed with its children, so neither
// it nor a child holding its output keeps notify-run (and its lock) waiting.
func TestHookTimeoutKillsGroup(t *testing.T) {
	a := &App{Home: t.TempDir(), Stderr: io.Discard}
	old := hookTimeout
	hookTimeout = 300 * time.Millisecond
	defer func() { hookTimeout = old }()
	pidf := filepath.Join(a.Home, "child.pid")
	t0 := time.Now()
	_, err := a.hookOutput("sleep 30 & echo $! > "+pidf+"; wait", Payload{})
	if err == nil {
		t.Fatal("a hook past its timeout reported success")
	}
	if d := time.Since(t0); d > 3*time.Second {
		t.Fatalf("hookOutput returned after %v", d)
	}
	b, err := os.ReadFile(pidf)
	must(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	must(t, err)
	time.Sleep(100 * time.Millisecond)
	if syscall.Kill(pid, 0) == nil {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Fatalf("the hook's child %d survived the timeout", pid)
	}
}

// A dismiss_command that keeps failing is given up on: after enough tries
// over an hour, or a day after its first failure, the notification is
// recorded as retracted (gave_up) and never tried again.
func TestDismissGivesUp(t *testing.T) {
	t0 := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		f    dismissFailure
		now  time.Time
		want bool
	}{
		{dismissFailure{t0, 1}, t0, false},
		{dismissFailure{t0, 50}, t0.Add(10 * time.Minute), false}, // a burst while offline
		{dismissFailure{t0, 10}, t0.Add(time.Hour), true},
		{dismissFailure{t0, 9}, t0.Add(2 * time.Hour), false},
		{dismissFailure{t0, 2}, t0.Add(24 * time.Hour), true},
	} {
		if got := dismissGiveUp(c.f, c.now); got != c.want {
			t.Errorf("dismissGiveUp(%+v, +%v) = %v", c.f, c.now.Sub(t0), got)
		}
	}

	h := newHarness(t)
	log := filepath.Join(t.TempDir(), "hooks.jsonl")
	cfg := filepath.Join(h.home, ".config", "agent-desk", "config.toml")
	must(t, os.MkdirAll(filepath.Dir(cfg), 0o755))
	must(t, os.WriteFile(cfg, []byte(`notify_command = "cat >> '`+log+`'; echo H1"
dismiss_command = "cat >> '`+log+`'; echo gone >&2; exit 1"
`), 0o644))
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	q := h.ok(a, "ctx", "ask", "--blocked", "--title", "Which split?")
	_, stderr, _ := h.run(nil, "", "answer", q, "B")
	if !strings.Contains(stderr, "dismiss command") || strings.Contains(stderr, "gave up") || len(kinds(h, "retracted")) != 0 {
		t.Fatalf("first failure: %q, retracted %d", stderr, len(kinds(h, "retracted")))
	}
	ns := kinds(h, "notified")
	path := filepath.Join(h.desk, "dismiss-failures.json")
	var m map[string]dismissFailure
	b, err := os.ReadFile(path)
	must(t, err)
	must(t, json.Unmarshal(b, &m))
	if len(ns) != 1 || m[ns[0].ID].Tries != 1 {
		t.Fatalf("failures recorded: %s", b)
	}

	// A day later the next run gives up, says so once, and stops trying.
	m[ns[0].ID] = dismissFailure{First: time.Now().Add(-25 * time.Hour), Tries: 3}
	b, _ = json.Marshal(m)
	must(t, os.WriteFile(path, b, 0o600))
	_, stderr, _ = h.run(nil, "", "notify-run")
	xs := kinds(h, "retracted")
	if !strings.Contains(stderr, "gave up after 4 tries") || len(xs) != 1 || desk.Meta(xs[0])["gave_up"] != true || xs[0].Ref != ns[0].ID {
		t.Fatalf("giving up: %q, retracted %+v", stderr, xs)
	}
	before := len(readHookLog(t, log))
	_, stderr, _ = h.run(nil, "", "notify-run")
	if strings.Contains(stderr, "dismiss command") || len(readHookLog(t, log)) != before {
		t.Fatalf("tried again after giving up: %q", stderr)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), ns[0].ID) {
		t.Fatalf("record kept after giving up: %s", b)
	}
}
