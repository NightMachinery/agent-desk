package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/resource"
)

const fakeQemu = "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64"

func TestResourceRun(t *testing.T) {
	h := newHarness(t)
	defer func(d time.Duration) { slotPoll = d }(slotPoll)
	slotPoll = 10 * time.Millisecond
	run := func(cmd string, args ...string) (string, string, int) {
		return h.run(nil, "in", append(append([]string{"resource", "run", "emulator", "--reason", "test"}, args...), "--", "sh", "-c", cmd)...)
	}
	// Its input, output and status are the command's; the slot is held
	// while it runs and freed after.
	state := filepath.Join(h.desk, "resources", "state.json")
	out, _, code := run("cat; cat " + state + "; exit 7")
	if code != 7 || !strings.HasPrefix(out, "in") || !strings.Contains(out, `"reason": "test"`) {
		t.Fatalf("%d %q", code, out)
	}
	if out := h.ok(nil, "", "resource", "status"); !strings.Contains(out, "emulator: 0 of 1 in use on host-a") {
		t.Fatal(out)
	}
	// A run inside a run uses the same slot. (The test runs in one process,
	// so the variable is set by hand.)
	b, _ := json.Marshal(map[string]any{"held": []resource.Holder{{ID: "x1", Resource: "emulator", Reason: "outer", PID: os.Getpid(), Since: h.now}}})
	must(t, os.WriteFile(state, b, 0o600))
	if _, _, code := h.run(map[string]string{"AGENT_DESK_SLOT_EMULATOR": "x1"}, "", "resource", "run", "emulator", "--reason", "inner", "--", "true"); code != 0 {
		t.Fatal("a run inside a run waits for itself")
	}
	// No slot: 75, saying who has it; the command does not run.
	mark := filepath.Join(h.home, "ran")
	for _, args := range [][]string{nil, {"--timeout", "50ms"}} {
		_, errs, code := run("touch "+mark, args...)
		if code != NoSlot || !strings.Contains(errs, "outer") {
			t.Fatalf("%v: %d %q", args, code, errs)
		}
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("ran without a slot")
	}
	// The one that gave up left no place in the queue, and another desk
	// setting gives a second slot.
	h.ok(nil, "", "pref", "set", "resource.slots", "emulator=1, emulator@host-a=2")
	if out, errs, code := run("echo two"); code != 0 || strings.TrimSpace(out) != "two" {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	// An emulator nobody took a slot for takes one.
	h.procs = func() ([]resource.Proc, error) {
		return []resource.Proc{{PID: os.Getpid()}, {PID: 7, Path: fakeQemu, Start: h.now.Add(-time.Hour)}}, nil
	}
	if _, errs, code := run("true"); code != NoSlot || !strings.Contains(errs, "process 7") {
		t.Fatalf("%d %q", code, errs)
	}
	for _, bad := range [][]string{
		{"resource", "run", "emulater", "--reason", "x", "--", "true"},
		{"resource", "run", "emulator", "--", "true"},
		{"resource", "run", "emulator", "--reason", "x"},
		{"resource", "status", "gpu"},
	} {
		if _, _, code := h.run(nil, "", bad...); code != 2 {
			t.Errorf("%v: status %d", bad, code)
		}
	}
	if _, _, code := h.run(nil, "", "resource", "run", "emulator", "--reason", "x", "--", "no-such-program"); code != 1 {
		t.Errorf("a missing program: %d", code)
	}
	if _, _, code := h.run(nil, "", "pref", "set", "resource.slots", "emulator=lots"); code == 0 {
		t.Error("a bad count was accepted")
	}
}

func TestResourceTake(t *testing.T) {
	h := newHarness(t)
	a, b := h.as("sess-a"), h.as("sess-b")
	take := func(env map[string]string, args ...string) (string, string, int) {
		return h.run(env, "", append([]string{"resource", "take", "emulator", "--reason", "UI tests"}, args...)...)
	}
	if _, _, code := take(nil); code != 1 {
		t.Fatalf("outside a session: %d", code)
	}
	if out, errs, code := take(a); code != 0 || !strings.Contains(out, "release emulator") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
	if _, errs, code := take(b); code != NoSlot || !strings.Contains(errs, "UI tests") {
		t.Fatalf("%d %q", code, errs)
	}
	// Again renews; run under a taken slot says so rather than wait.
	if _, _, code := take(a, "--for", "2h"); code != 0 {
		t.Fatal("not renewed")
	}
	if _, errs, code := h.run(a, "", "resource", "run", "emulator", "--reason", "x", "--wait", "--", "true"); code != 2 || !strings.Contains(errs, "already holds") {
		t.Fatalf("%d %q", code, errs)
	}
	h.now = h.now.Add(90 * time.Minute)
	if _, _, code := take(b); code != NoSlot {
		t.Fatal("the renewed hour did not count")
	}
	if out := h.ok(b, "", "resource", "release", "emulator"); !strings.Contains(out, "held no") {
		t.Fatal(out)
	}
	h.ok(a, "", "resource", "release", "emulator")
	if _, _, code := take(b); code != 0 {
		t.Fatal("not free after release")
	}
	h.now = h.now.Add(61 * time.Minute)
	if out := h.ok(nil, "", "resource", "status", "emulator", "--format", "json"); !strings.Contains(out, `"held": []`) {
		t.Fatalf("held past its hour: %s", out)
	}
	if _, _, code := take(a, "--for", "9h"); code != 2 {
		t.Fatal("9 h accepted")
	}
}
