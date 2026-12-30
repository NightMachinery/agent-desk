package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/media"
)

// stepHarness has an [[on_file]] for APKs and files items with one.
func stepHarness(t *testing.T, more string) (*harness, func(node, content string) string, func(string) []desk.FileStep) {
	h := newHarness(t)
	conf := filepath.Join(h.home, "desk.toml")
	must(t, os.WriteFile(conf, []byte(`
[[on_file]]
name = "Scan"
match = "*.apk"
command = "sh `+filepath.Join(h.home, "scan.sh")+` \"$1\""
skip = ["example-proj/private"]
busy = "Another one was running."
`+more), 0o600))
	h.env["AGENT_DESK_CONFIG"] = conf
	n := 0
	file := func(node, content string) string {
		n++
		apk := filepath.Join(h.home, fmt.Sprintf("App-%d.APK", n))
		must(t, os.WriteFile(apk, []byte("PK\x03\x04 "+content), 0o644))
		env := h.as("sess-" + node)
		env["AGENT_DESK_CONFIG"] = conf
		h.ok(env, "", "join", node+"/coord")
		return strings.TrimSpace(h.ok(env, "", "deliverable", "--title", "App "+content, "--attach", apk, "--caption", "Build"))
	}
	steps := func(id string) []desk.FileStep {
		a, _, _ := h.app(nil, "")
		d, err := a.loadEvents()
		must(t, err)
		e, err := d.Resolve(id)
		must(t, err)
		return d.FileSteps(e.ID, media.Of(e)[0].SHA256)
	}
	return h, file, steps
}

func (h *harness) pass(t *testing.T, started map[fileStep]bool) {
	t.Helper()
	a, _, errs := h.app(h.env, "")
	if err := a.fileStepPass(started, true); err != nil {
		t.Fatalf("%v %s", err, errs)
	}
}

func TestFileSteps(t *testing.T) {
	h, file, steps := stepHarness(t, "")
	script := func(s string) { must(t, os.WriteFile(filepath.Join(h.home, "scan.sh"), []byte(s), 0o700)) }
	script("grep -q one \"$1\" && echo working && echo \"Google has seen $AGENT_DESK_FILE_NAME.\"")
	one := file("app1", "one")
	if len(steps(one)) != 0 {
		t.Fatal("filing ran the step itself")
	}
	started := map[fileStep]bool{}
	h.pass(t, started)
	if s := steps(one); len(s) != 1 || s[0].State != desk.StepOK || s[0].Text != "Google has seen App-1.APK." || s[0].Name != "Scan" {
		t.Fatalf("%+v", s)
	}
	// Once per file, also after a restart of the server.
	n := h.count()
	h.pass(t, map[fileStep]bool{})
	if h.count() != n {
		t.Fatal("the step ran again")
	}
	// The item says so wherever it is shown, and only there.
	if out := h.ok(nil, "", "render", "--print", "item", one); !strings.Contains(out, "Scan: Google has seen App-1.APK.") {
		t.Fatal(out)
	}
	if out := h.ok(nil, "", "show", "--format", "json"); strings.Contains(out, `"filestep"`) {
		t.Fatalf("a step shows as an item: %s", out)
	}
	for _, c := range []struct{ name, script, state, text string }{
		{"fails", "exit 3", desk.StepFailed, "It failed (exit status 3)"},
	} {
		script(c.script)
		id := file(c.name, c.name)
		h.pass(t, started)
		if s := steps(id); len(s) != 1 || s[0].State != c.state || !strings.HasPrefix(s[0].Text, c.text) {
			t.Fatalf("%s: %+v", c.name, s)
		}
	}
	// Left alone: a skipped node, another kind of file, an old item, one
	// from another machine.
	script("echo no")
	private := file("private", "private")
	h.pass(t, started)
	if len(steps(private)) != 0 {
		t.Fatal("a skipped run's file was given to the step")
	}
	old := file("old", "old")
	h.now = h.now.Add(2 * time.Hour)
	h.pass(t, started)
	if len(steps(old)) != 0 {
		t.Fatal("an old file was given to the step")
	}
	other := file("other", "other")
	h.host = "host-b"
	h.pass(t, started)
	if len(steps(other)) != 0 {
		t.Fatal("another machine ran it")
	}
	// An agent cannot start it.
	if _, _, code := h.run(h.as("sess-x"), "", "file-step", one, "Scan", "x"); code != 1 {
		t.Fatal("an agent ran file-step")
	}
}

func TestFileStepLimits(t *testing.T) {
	defer func(d time.Duration) { fileStepTerm = d }(fileStepTerm)
	fileStepTerm = 300 * time.Millisecond
	h, file, steps := stepHarness(t, "timeout = \"200ms\"\n")
	stopped := filepath.Join(h.home, "stopped")
	must(t, os.WriteFile(filepath.Join(h.home, "scan.sh"), []byte("trap 'touch "+stopped+"; exit 1' TERM\nsleep 5 & wait\n"), 0o700))
	id := file("slow", "slow")
	begin := time.Now()
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); len(s) != 1 || s[0].State != desk.StepFailed || !strings.Contains(s[0].Text, "stopped") || time.Since(begin) > 4*time.Second {
		t.Fatalf("%+v after %s", s, time.Since(begin))
	}
	if _, err := os.Stat(stopped); err != nil {
		t.Fatal("it was not asked to stop first")
	}
	// A step whose process died is closed.
	id = file("dies", "dies")
	a, _, _ := h.app(h.env, "")
	d, err := a.loadEvents()
	must(t, err)
	e, err := d.Resolve(id)
	must(t, err)
	must(t, a.fileStepSay(e, "Scan", media.Of(e)[0].SHA256, desk.StepRunning, "Running."))
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); s[0].State != desk.StepRunning {
		t.Fatalf("closed at once: %+v", s)
	}
	h.now = h.now.Add(5 * time.Minute)
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); s[0].State != desk.StepFailed || !strings.Contains(s[0].Text, "interrupted") {
		t.Fatalf("%+v", s)
	}
}

// say records what the step Scan says about item id's file.
func (h *harness) say(t *testing.T, id, state, text string) {
	t.Helper()
	a, _, _ := h.app(h.env, "")
	d, err := a.loadEvents()
	must(t, err)
	e, err := d.Resolve(id)
	must(t, err)
	must(t, a.fileStepSay(e, "Scan", media.Of(e)[0].SHA256, state, text))
}

// told are the states the steps of all items went through.
func (h *harness) told(t *testing.T) string {
	t.Helper()
	a, _, _ := h.app(h.env, "")
	d, err := a.loadEvents()
	must(t, err)
	var out []string
	for _, e := range d.Events {
		if e.Kind == "filestep" {
			out = append(out, fmt.Sprint(desk.Meta(e)["state"]))
		}
	}
	return strings.Join(out, " ")
}

func TestFileStepNotNow(t *testing.T) {
	defer func(d time.Duration) { fileStepRecheck = d }(fileStepRecheck)
	fileStepRecheck = 5 * time.Millisecond
	h, file, steps := stepHarness(t, "waiting = \"Waits.\"\n")
	// A command that says "not now" is tried again, without a word each time.
	must(t, os.WriteFile(filepath.Join(h.home, "scan.sh"), []byte(
		"echo x >> tries; test $(wc -l < tries) -lt 4 && { echo Later.; exit 75; }; echo Seen.\n"), 0o700))
	id := file("app", "app")
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); len(s) != 1 || s[0].State != desk.StepOK || s[0].Text != "Seen." {
		t.Fatalf("%+v", s)
	}
	if got := h.told(t); got != "running waiting ok" {
		t.Fatal(got)
	}
	if left, _ := os.ReadDir(filepath.Join(h.desk, "filesteps")); len(left) != 0 {
		t.Fatalf("locks left behind: %v", left)
	}
	// One whose process died waiting is started again, unless it lives.
	id = file("dies", "dies")
	h.say(t, id, desk.StepWaiting, "Waits.")
	a, _, _ := h.app(h.env, "")
	d, err := a.loadEvents()
	must(t, err)
	e, err := d.Resolve(id)
	must(t, err)
	done, free, err := a.fileStepLock(fileStep{e.ID, "Scan", media.Of(e)[0].SHA256})
	must(t, err)
	if !free {
		t.Fatal("nobody has the lock")
	}
	h.now = h.now.Add(3 * time.Hour)
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); s[0].State != desk.StepWaiting {
		t.Fatalf("started beside its own process: %+v", s)
	}
	done()
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); s[0].State != desk.StepOK {
		t.Fatalf("%+v", s)
	}
	// It gives up after a day.
	id = file("late", "late")
	h.say(t, id, desk.StepWaiting, "Waits.")
	h.now = h.now.Add(25 * time.Hour)
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); s[0].State != desk.StepBusy || s[0].Text != "Another one was running." {
		t.Fatalf("%+v", s)
	}
}

func TestFileStepResource(t *testing.T) {
	defer func(a, b time.Duration) { fileStepRecheck, slotPoll = a, b }(fileStepRecheck, slotPoll)
	fileStepRecheck, slotPoll = 20*time.Millisecond, 5*time.Millisecond
	h, file, steps := stepHarness(t, "resource = \"emulator\"\n")
	state := filepath.Join(h.desk, "resources", "state.json")
	must(t, os.WriteFile(filepath.Join(h.home, "scan.sh"), []byte("echo \"slot $AGENT_DESK_SLOT_EMULATOR\"; grep -c 'Scan: App' "+state+"\n"), 0o700))
	// Free: it runs at once, holding the slot, and gives it back.
	id := file("one", "one")
	h.pass(t, map[fileStep]bool{})
	if s := steps(id); s[0].State != desk.StepOK || s[0].Text != "1" || h.told(t) != "running ok" {
		t.Fatalf("%+v %s", s, h.told(t))
	}
	if out := h.ok(nil, "", "resource", "status"); !strings.Contains(out, "0 of 1 in use") {
		t.Fatal(out)
	}
	// Taken: it says that it waits, through several rounds, and runs once
	// the slot is free. The wait is no part of the time limit.
	h.ok(h.as("sess-holder"), "", "resource", "take", "emulator", "--reason", "tests")
	id = file("two", "two")
	freed := make(chan struct{})
	go func() {
		defer close(freed)
		time.Sleep(150 * time.Millisecond)
		h.run(h.as("sess-holder"), "", "resource", "release", "emulator")
	}()
	h.pass(t, map[fileStep]bool{})
	<-freed
	if s := steps(id); s[0].State != desk.StepOK || h.told(t) != "running ok waiting running ok" {
		t.Fatalf("%+v %s", s, h.told(t))
	}
	// A newer version ends the wait of the one before.
	h.ok(h.as("sess-holder"), "", "resource", "take", "emulator", "--reason", "tests")
	env := h.as("sess-app")
	env["AGENT_DESK_CONFIG"] = h.env["AGENT_DESK_CONFIG"]
	h.ok(env, "", "join", "app/coord")
	version := func(n string) string {
		apk := filepath.Join(h.home, "V"+n+".apk")
		must(t, os.WriteFile(apk, []byte("PK\x03\x04 v"+n), 0o644))
		return strings.TrimSpace(h.ok(env, "", "deliverable", "--title", "V"+n, "--key", "app", "--attach", apk, "--caption", "Build"))
	}
	old := version("1")
	h.say(t, old, desk.StepWaiting, "Waits.")
	h.now = h.now.Add(2 * time.Hour) // past the start of new steps, so only the old one is looked at
	version("2")
	h.now = h.now.Add(2 * time.Hour)
	h.pass(t, map[fileStep]bool{})
	if s := steps(old); s[0].State != desk.StepBusy || !strings.Contains(s[0].Text, "newer version") {
		t.Fatalf("%+v", s)
	}
	if out := h.ok(nil, "", "resource", "status"); strings.Contains(out, "the desk") {
		t.Fatalf("it kept its place: %s", out)
	}
	// A resource the desk does not know.
	must(t, os.WriteFile(h.env["AGENT_DESK_CONFIG"], []byte("[[on_file]]\nname = \"Scan\"\nmatch = \"*.apk\"\ncommand = \"true\"\nresource = \"gpus\"\n"), 0o600))
	id = file("three", "three")
	h.tryPass()
	if s := steps(id); s[0].State != desk.StepFailed || !strings.Contains(s[0].Text, "gpus") {
		t.Fatalf("%+v", s)
	}
}

// tryPass is a pass that may fail.
func (h *harness) tryPass() {
	a, _, _ := h.app(h.env, "")
	_ = a.fileStepPass(map[fileStep]bool{}, true)
}
