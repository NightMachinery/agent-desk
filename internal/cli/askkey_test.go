package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/NightMachinery/agent-desk/internal/desk"
)

// ask --key: a newer question of the same key in the same project closes
// older unanswered ones, whichever node filed them; an answered one keeps
// its answer, and another project's question of the same key stays open.
func TestAskKeySupersedes(t *testing.T) {
	h := newHarness(t)
	a, b, c := h.as(sessA), h.as(sessB), h.as(sessC)
	h.ok(a, "", "join", "--project", "yp", "merge-1/coord")
	h.ok(b, "", "join", "--project", "yp", "merge-2/coord")
	h.ok(c, "", "join", "--project", "other", "merge-1/coord")

	h.fails(a, "x", "--key needs a name", "ask", "--title", "Q", "--blocked", "--key", " ")

	answered := h.ok(a, "Merge 1 ok?", "ask", "--title", "Merge 1", "--blocked", "--key", "merge")
	h.ok(nil, "", "answer", answered, "yes")
	q1 := h.ok(a, "Merge 2 ok?", "ask", "--title", "Merge 2", "--blocked", "--key", "merge")
	elsewhere := h.ok(c, "Other merge ok?", "ask", "--title", "Other", "--blocked", "--key", "merge")
	unkeyed := h.ok(a, "Something else?", "ask", "--title", "Unkeyed", "--default", "go on")

	// A new run on a new node files the same question again: it retires q1.
	_, stderr, code := h.run(b, "Merge 3 ok?", "ask", "--title", "Merge 3", "--blocked", "--key", "merge")
	if code != 0 || !strings.Contains(stderr, "retires "+q1+" (same key merge)") || strings.Contains(stderr, answered) {
		t.Fatalf("ask --key: code %d, stderr %q", code, stderr)
	}
	d := h.loadDesk()
	q3 := ""
	for _, q := range d.Questions {
		if q.Title == "Merge 3" {
			q3 = d.Display(q.ID)
		}
	}
	open := map[string]bool{}
	for _, it := range d.OpenQuestions(desk.Filter{All: true}) {
		open[it.ID] = true
	}
	if open[q1] || !open[q3] || !open[elsewhere] || !open[unkeyed] || open[answered] {
		t.Fatalf("open questions: %v (q1 %s, q3 %s)", open, q1, q3)
	}
	e1, _ := d.Resolve(q1)
	if d.SupersededBy(e1) == "" || d.Item(e1).SupersededBy != q3 {
		t.Fatalf("q1 superseded by %q", d.Item(e1).SupersededBy)
	}
	if e3, _ := d.Resolve(q3); len(d.Replaced(e3)) != 1 || d.Display(d.Replaced(e3)[0]) != q1 {
		t.Fatalf("q3 replaces %v, want only %s (not the answered one)", d.Replaced(e3), q1)
	}
	if ea, _ := d.Resolve(answered); d.SupersededBy(ea) != "" || d.AnswerID(ea.ID) == "" {
		t.Fatal("an answered question was superseded")
	}
	for _, q := range d.Questions {
		if d.Display(q.ID) == q1 && (q.Open() || q.SupersededBy != q3) {
			t.Fatalf("store.Question of q1: open %v, superseded by %q", q.Open(), q.SupersededBy)
		}
	}
	// It leaves the counts and needs no notification any more.
	if _, closed := closer(d, e1); !closed {
		t.Fatal("a superseded question's notification is not taken back")
	}
	if app, _, _ := h.app(nil, ""); app.raisable(d, e1, false, false) {
		t.Fatal("a superseded question may still raise notifications")
	}

	// show leaves it out; written out, it says SUPERSEDED and names q3.
	if plain := h.ok(nil, "", "show", "--all"); strings.Contains(plain, q1) {
		t.Fatalf("show lists the superseded question:\n%s", plain)
	}
	it := d.Item(e1)
	for i := range d.Questions {
		if d.Questions[i].ID == e1.ID {
			it.Question = &d.Questions[i]
		}
	}
	var org strings.Builder
	(&desk.Writer{W: &org, Desk: d, Org: true}).Question(1, it)
	if !strings.Contains(org.String(), "SUPERSEDED "+q1) || !strings.Contains(org.String(), "Superseded by "+q3) {
		t.Fatalf("written out:\n%s", org.String())
	}

	// Nothing is delivered to it: answer refuses and names q3; an answer
	// given in chat is only recorded, and then it counts as answered.
	h.fails(nil, "", "superseded by "+q3, "answer", q1, "late answer")
	h.fails(nil, "", "superseded by "+q3, "reply", q1, "about the old one")
	h.ok(nil, "", "answer", q1, "--from-chat", "test")
	d = h.loadDesk()
	if e1, _ = d.Resolve(q1); d.SupersededBy(e1) != "" || d.AnswerID(e1.ID) == "" {
		t.Fatal("a question answered in chat stays superseded")
	}
}

// done --key: an earlier done report of the same key in the project counts
// as read and names the newer one.
func TestDoneKeySupersedes(t *testing.T) {
	h := newHarness(t)
	a, b := h.as(sessA), h.as(sessB)
	h.ok(a, "", "join", "--project", "yp", "merge-1/coord")
	h.ok(b, "", "join", "--project", "yp", "merge-2/coord")
	d1 := h.ok(a, "Merged.", "done", "--title", "Merge 1 done", "--key", "merge")
	plainID := h.ok(a, "Other.", "done", "--title", "Unkeyed done")
	_, stderr, code := h.run(b, "Merged again.", "done", "--title", "Merge 2 done", "--key", "merge")
	if code != 0 || !strings.Contains(stderr, "retires "+d1+" (same key merge)") {
		t.Fatalf("done --key: code %d, stderr %q", code, stderr)
	}
	d := h.loadDesk()
	e1, _ := d.Resolve(d1)
	ep, _ := d.Resolve(plainID)
	if d.Unread(e1.ID) || !d.Unread(ep.ID) || d.Item(e1).SupersededBy == "" {
		t.Fatalf("superseded done: unread %v, by %q", d.Unread(e1.ID), d.Item(e1).SupersededBy)
	}
	if _, closed := closer(d, e1); !closed {
		t.Fatal("a superseded done report's notification is not taken back")
	}
	if plain := h.ok(nil, "", "show"); strings.Contains(plain, d1) || !strings.Contains(plain, plainID) {
		t.Fatalf("show lists the superseded done report:\n%s", plain)
	}
}

// ask --replaces: the named open questions of this session's nodes close
// as with --key; another node's question is refused until taken over, an
// answered one keeps its answer, and the supersede survives a merge.
func TestAskReplaces(t *testing.T) {
	h := newHarness(t)
	a, b, c := h.as(sessA), h.as(sessB), h.as(sessC)
	h.ok(a, "", "join", "--project", "yp", "harden/coord")
	h.ok(b, "", "join", "--project", "yp", "other/coord")
	q1 := h.ok(a, "Option A or B?", "ask", "--title", "Plan", "--blocked")
	q2 := h.ok(a, "Two?", "ask", "--title", "Two", "--blocked")
	q3 := h.ok(a, "Three?", "ask", "--title", "Three", "--default", "go")
	answered := h.ok(a, "Done yet?", "ask", "--title", "Answered", "--blocked")
	h.ok(nil, "", "answer", answered, "yes")
	theirs := h.ok(b, "Theirs?", "ask", "--title", "Theirs", "--blocked")
	report := h.ok(a, "Finished.", "done", "--title", "Report")

	h.fails(a, "x", "not-an-id", "ask", "--title", "R", "--blocked", "--replaces", "not-an-id")
	h.fails(a, "x", "not a question", "ask", "--title", "R", "--blocked", "--replaces", report)
	h.fails(a, "x", "does not hold", "ask", "--title", "R", "--blocked", "--replaces", theirs)
	h.fails(a, "x", "--replaces needs", "ask", "--title", "R", "--blocked", "--replaces", " ")

	_, stderr, code := h.run(a, "Option A, B or C?", "ask", "--title", "Plan, revised", "--blocked", "--replaces", q1, "--replaces", answered)
	if code != 0 || !strings.Contains(stderr, "replaces "+q1) || !strings.Contains(stderr, answered+" is answered already") {
		t.Fatalf("ask --replaces: code %d, stderr %q", code, stderr)
	}
	_, stderr, code = h.run(a, "Both together?", "ask", "--title", "Two and three", "--blocked", "--replaces", q2+", "+q3)
	if code != 0 || !strings.Contains(stderr, "replaces "+q2+", "+q3) {
		t.Fatalf("comma list: code %d, stderr %q", code, stderr)
	}
	check := func(d *desk.Desk, old, byTitle string) {
		t.Helper()
		by := ""
		for _, q := range d.Questions {
			if q.Title == byTitle {
				by = d.Display(q.ID)
			}
		}
		e, _ := d.Resolve(old)
		if got := d.SupersededBy(e); got == "" || d.Display(got) != by {
			t.Fatalf("%s superseded by %q, want %s (%s)", old, got, by, byTitle)
		}
		eb, _ := d.Resolve(by)
		found := false
		for _, id := range d.Replaced(eb) {
			found = found || d.Display(id) == old
		}
		if !found {
			t.Fatalf("%s does not list %s as replaced", by, old)
		}
		for _, it := range d.OpenQuestions(desk.Filter{All: true}) {
			if it.ID == old {
				t.Fatalf("%s is still open", old)
			}
		}
	}
	d := h.loadDesk()
	check(d, q1, "Plan, revised")
	check(d, q2, "Two and three")
	check(d, q3, "Two and three")
	if ea, _ := d.Resolve(answered); d.SupersededBy(ea) != "" || d.AnswerID(ea.ID) == "" {
		t.Fatal("an answered question was superseded")
	}
	h.fails(nil, "", "superseded by", "answer", q1, "late")
	h.fails(nil, "", "superseded by", "reply", q2, "about the old one")

	// Taken over, the other node's question may be replaced.
	h.ok(c, "", "join", "--project", "yp", "--takeover", "other/coord")
	h.ok(c, "Theirs, revised?", "ask", "--title", "Theirs 2", "--blocked", "--replaces", theirs)
	check(h.loadDesk(), theirs, "Theirs 2")

	// done --replaces works the same way: the old report counts as read.
	h.ok(a, "Finished again.", "done", "--title", "Report 2", "--replaces", report)
	d = h.loadDesk()
	if e, _ := d.Resolve(report); d.SupersededBy(e) == "" || d.Unread(e.ID) {
		t.Fatal("done --replaces left the old report current")
	}

	// Another machine sees the same after a merge.
	other := newHarness(t)
	other.host = "host-b"
	snap := filepath.Join(t.TempDir(), "s.db")
	h.ok(nil, "", "snapshot", snap)
	other.ok(nil, "", "merge", snap)
	check(other.loadDesk(), q1, "Plan, revised")
}
