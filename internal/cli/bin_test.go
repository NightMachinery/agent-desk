package cli

import (
	"strings"
	"testing"
	"time"
)

// The user deletes a run: a role another agent holds needs --force, then
// the run is gone from show, sits in the bin, and comes back on restore.
func TestDeleteAndRestore(t *testing.T) {
	h := newHarness(t)
	a, b := h.as("s-aaa"), h.as("s-bbb")
	h.ok(a, "", "join", "r1/coord")
	h.ok(a, "the result\n", "tell", "--title", "Seed 2 diverges")
	h.ok(b, "", "join", "r1/coord/lead")
	h.ok(b, "", "join", "r2/coord", "--project", "example-proj")

	out := h.ok(nil, "", "delete", "example-proj/r1", "--dry-run")
	if !strings.Contains(out, "2 role(s): example-proj/r1/coord, example-proj/r1/coord/lead") || !strings.Contains(out, "Warning: still held") {
		t.Fatalf("dry run: %s", out)
	}
	h.fails(nil, "", "add --force", "delete", "example-proj/r1")
	out = h.ok(nil, "", "delete", "example-proj/r1", "--force", "--why", "a dead end")
	if !strings.Contains(out, "Deleted ") || !strings.Contains(out, "bin keeps them 7 day(s)") {
		t.Fatalf("delete: %s", out)
	}
	if show := h.ok(nil, "", "show", "--all"); strings.Contains(show, "Seed 2 diverges") || !strings.Contains(show, "r2") {
		t.Fatalf("show after delete: %s", show)
	}
	bin := h.ok(nil, "", "bin")
	if !strings.Contains(bin, "example-proj/r1  deleted") || !strings.Contains(bin, "by you") || !strings.Contains(bin, "why: a dead end") {
		t.Fatalf("bin: %s", bin)
	}

	// The agent that held the run writes again: its role starts afresh.
	h.ok(a, "", "join", "r1/coord")
	h.ok(nil, "", "bin", "restore", "example-proj/r1")
	if show := h.ok(nil, "", "show", "--all"); !strings.Contains(show, "Seed 2 diverges") {
		t.Fatalf("show after restore: %s", show)
	}
	if bin := h.ok(nil, "", "bin"); !strings.Contains(bin, "The bin is empty") {
		t.Fatalf("bin after restore: %s", bin)
	}
}

// An agent deletes only its own roles, restores only its own deletes, and
// never erases.
func TestDeleteByAgent(t *testing.T) {
	h := newHarness(t)
	a, b := h.as("s-aaa"), h.as("s-bbb")
	h.ok(a, "", "join", "r1/coord")
	h.ok(b, "", "join", "r2/coord")
	h.fails(a, "", "an agent may delete only a role it holds", "delete", "example-proj/r2/coord")
	h.fails(a, "", "an agent may delete only a role it holds", "delete", "example-proj")
	h.ok(a, "", "delete", "example-proj/r1/coord")
	h.fails(b, "", "only what it deleted itself", "bin", "restore", "example-proj/r1/coord")
	h.fails(a, "", "only the user erases", "bin", "purge", "example-proj/r1/coord")
	h.ok(nil, "", "bin", "purge", "example-proj/r1/coord")
	h.fails(nil, "", "nothing on the desk is at or under", "delete", "example-proj/r1/coord")
	if bin := h.ok(nil, "", "bin", "--all"); !strings.Contains(bin, "erased") {
		t.Fatalf("bin --all: %s", bin)
	}
}

// What the bin holds past bin.days is erased.
func TestBinPurgeByAge(t *testing.T) {
	h := newHarness(t)
	a := h.as("s-aaa")
	h.ok(a, "", "join", "r1/coord")
	h.ok(nil, "", "pref", "set", "bin.days", "2")
	h.ok(nil, "", "delete", "example-proj/r1", "--force")
	app, _, _ := h.app(nil, "")
	d, err := app.load()
	if err != nil {
		t.Fatal(err)
	}
	if n, err := app.purgeDueBin(d); err != nil || n != 0 {
		t.Fatalf("purged early: %d %v", n, err)
	}
	h.now = h.now.Add(49 * time.Hour)
	app, _, _ = h.app(nil, "")
	if n, err := app.purgeDueBin(d); err != nil || n == 0 {
		t.Fatalf("not purged: %d %v", n, err)
	}
	h.fails(nil, "", "cannot come back", "bin", "restore", "example-proj/r1")
}
