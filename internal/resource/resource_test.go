package resource

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 3, 4, 10, 0, 0, 500e6, time.UTC)

const qemu = "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64-headless"

type fake struct {
	now   time.Time
	procs []Proc
	err   error
}

func (f *fake) pool(t *testing.T) *Pool {
	return &Pool{Dir: t.TempDir(), Now: func() time.Time { return f.now }, Procs: func() ([]Proc, error) { return f.procs, f.err }}
}

func (f *fake) kill(pid int) {
	var out []Proc
	for _, p := range f.procs {
		if p.PID != pid {
			out = append(out, p)
		}
	}
	f.procs = out
}

func holder(id string, pid int) Holder {
	return Holder{ID: id, Resource: "emulator", Reason: "why " + id, PID: pid, Start: t0.Truncate(time.Second)}
}

func try(t *testing.T, p *Pool, slots int, h Holder, queue bool) (bool, Status) {
	t.Helper()
	ok, s, err := p.Try(BuiltIn["emulator"], slots, h, queue)
	if err != nil {
		t.Fatal(err)
	}
	return ok, s
}

func TestParseSlots(t *testing.T) {
	s, err := ParseSlots(" emulator=1, emulator@lab=2,gpu=0 ")
	if err != nil || s.For("emulator", "x") != 1 || s.For("emulator", "lab") != 2 || s.For("gpu", "x") != 0 || s.For("other", "x") != 1 {
		t.Fatalf("%v %v", s, err)
	}
	if got := strings.Join(s.Names(), " "); got != "emulator gpu" {
		t.Fatal(got)
	}
	for _, bad := range []string{"emulator", "emulator=-1", "emulator=x", "emulator=100", "Emu=1", "emulator@=1", "emulator=1,emulator=2", "a b=1"} {
		if _, err := ParseSlots(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		glob, file string
		want       bool
	}{
		{BuiltIn["emulator"].Processes[0], qemu, true},
		{BuiltIn["emulator"].Processes[0], "/Users/a b/Library/Android/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64", true},
		{BuiltIn["emulator"].Processes[0], "/opt/homebrew/bin/qemu-system-aarch64", false}, // another virtual machine
		{"train-*", "/usr/local/bin/train-big", true},
		{"train-*", "/usr/train-x/bin/other", false},
	} {
		if matches(c.glob, c.file) != c.want {
			t.Errorf("%s on %s: want %v", c.glob, c.file, c.want)
		}
	}
}

func TestQueue(t *testing.T) {
	start := t0.Truncate(time.Second)
	f := &fake{now: t0, procs: []Proc{{PID: 1001, Start: start}, {PID: 1002, Start: start}, {PID: 1003, Start: start}, {PID: 1004, Start: start}}}
	p := f.pool(t)
	if ok, _ := try(t, p, 1, holder("a", 1001), false); !ok {
		t.Fatal("a free slot was refused")
	}
	if ok, s := try(t, p, 1, holder("b", 1002), true); ok || len(s.Waiting) != 1 || !strings.Contains(s.Users(), "why a") {
		t.Fatalf("b: %v %+v", ok, s)
	}
	try(t, p, 1, holder("c", 1003), true)
	if err := p.Drop("a"); err != nil {
		t.Fatal(err)
	}
	// Free, but b came first: neither a newcomer nor c gets it.
	if ok, _ := try(t, p, 1, holder("d", 1004), false); ok {
		t.Fatal("a newcomer went before the queue")
	}
	if ok, _ := try(t, p, 1, holder("c", 1003), true); ok {
		t.Fatal("c went before b")
	}
	// b's process is gone, so its place is too.
	f.now = f.now.Add(time.Minute)
	f.kill(1002)
	if ok, _ := try(t, p, 1, holder("c", 1003), true); !ok {
		t.Fatal("c waits behind a process that is gone")
	}
	// And c's slot goes with c, even when its pid is used again.
	f.kill(1003)
	f.procs = append(f.procs, Proc{PID: 1003, Start: start.Add(time.Hour)})
	if ok, s := try(t, p, 1, holder("d", 1004), false); !ok {
		t.Fatalf("the slot of a dead process is held: %+v", s)
	}
	if ok, _ := try(t, p, 0, holder("e", 1001), false); ok {
		t.Fatal("0 slots gave one")
	}
}

func TestProcessesWithoutASlot(t *testing.T) {
	f := &fake{now: t0, procs: []Proc{{PID: 1001, Start: t0.Truncate(time.Second)}, {PID: 50, Path: qemu, Start: t0.Add(-time.Hour)}}}
	p := f.pool(t)
	ok, s := try(t, p, 1, holder("a", 1001), false)
	if ok || len(s.Others) != 1 || s.Others[0].PID != 50 || !strings.Contains(s.Users(), "without a slot") {
		t.Fatalf("an emulator without a slot does not count: %v %+v", ok, s)
	}
	if ok, _ = try(t, p, 2, holder("a", 1001), false); !ok {
		t.Fatal("two slots, one emulator: refused")
	}
	// The one a starts, in the very second it got its slot, is a's own; a
	// second is not.
	f.procs = append(f.procs, Proc{PID: 51, Path: qemu, Start: t0.Truncate(time.Second)})
	s, _ = p.Status("emulator", BuiltIn["emulator"], 2)
	if s.Taken() != 2 || len(s.Others) != 1 || s.Others[0].PID != 50 {
		t.Fatalf("a's own emulator counts twice: %+v", s)
	}
	f.procs = append(f.procs, Proc{PID: 52, Path: qemu, Start: t0.Add(5 * time.Second)})
	if s, _ = p.Status("emulator", BuiltIn["emulator"], 2); s.Taken() != 3 {
		t.Fatalf("a's second emulator does not count: %+v", s)
	}
	// Left running after a let go, it still takes a slot.
	p.Drop("a")
	f.kill(50)
	f.kill(52)
	if s, _ = p.Status("emulator", BuiltIn["emulator"], 1); s.Free() != 0 {
		t.Fatalf("a left-over emulator is not counted: %+v", s)
	}
}

func TestTakeEnds(t *testing.T) {
	f := &fake{now: t0, procs: []Proc{{PID: 1001, Start: t0.Truncate(time.Second)}}}
	p := f.pool(t)
	h := holder("a", 0)
	h.Start, h.Session, h.Until = time.Time{}, "s1", t0.Add(time.Hour)
	try(t, p, 1, h, false)
	f.now = t0.Add(50 * time.Minute)
	if ok, _ := p.Renew("emulator", "s1", f.now.Add(time.Hour), "more"); !ok {
		t.Fatal("not renewed")
	}
	if ok, _ := p.Renew("emulator", "s2", f.now.Add(time.Hour), "x"); ok {
		t.Fatal("renewed for a session that holds none")
	}
	f.now = t0.Add(100 * time.Minute)
	if s, _ := p.Status("emulator", Def{}, 1); len(s.Held) != 1 || s.Held[0].Reason != "more" {
		t.Fatalf("%+v", s)
	}
	if ok, _ := p.Release("emulator", "s2"); ok {
		t.Fatal("released another session's slot")
	}
	f.now = t0.Add(111 * time.Minute)
	if s, _ := p.Status("emulator", Def{}, 1); len(s.Held) != 0 {
		t.Fatalf("held past its time: %+v", s)
	}
	try(t, p, 1, Holder{ID: "b", Resource: "emulator", Session: "s1", Until: f.now.Add(time.Hour)}, false)
	if ok, _ := p.Release("emulator", "s1"); !ok {
		t.Fatal("not released")
	}
}

func TestWithoutTheProcessTable(t *testing.T) {
	f := &fake{now: t0, err: errors.New("no ps here")}
	p := f.pool(t)
	ok, s := try(t, p, 1, holder("a", os.Getpid()), false)
	if !ok || s.Blind == "" {
		t.Fatalf("%v %+v", ok, s)
	}
	if ok, _ := try(t, p, 1, holder("b", os.Getpid()), false); ok {
		t.Fatal("a live holder was dropped")
	}
}

func TestTable(t *testing.T) {
	cmd := exec.Command("sleep", "5")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	procs, err := Table()
	if err != nil {
		t.Skip(err) // a sandbox without ps
	}
	for _, p := range procs {
		if p.PID == cmd.Process.Pid {
			if p.PPID != os.Getpid() || !matches("sleep", p.Path) || !near(p.Start, time.Now()) {
				t.Fatalf("%+v", p)
			}
			return
		}
	}
	t.Fatal("a child is not in the table")
}

func TestTableWithoutZombies(t *testing.T) {
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	time.Sleep(200 * time.Millisecond) // it ended, and nobody waited for it
	procs, err := Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range procs {
		if p.PID == cmd.Process.Pid {
			t.Fatalf("a process that ended is listed: %+v", p)
		}
	}
}
