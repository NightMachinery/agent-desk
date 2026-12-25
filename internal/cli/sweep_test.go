package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/media"
)

func codexID(n int) string { return fmt.Sprintf("019b0000-0000-7000-8000-%012d", n) }

// codexRollout writes a Codex transcript last touched days ago.
func codexRollout(t *testing.T, h *harness, id, source, extra string, days int) string {
	t.Helper()
	f := filepath.Join(h.home, ".codex", "sessions", "2026", "01", "02", "rollout-2026-01-02T10-00-00-"+id+".jsonl")
	writeT(t, f, `{"type":"session_meta","payload":{"id":"`+id+`",`+extra+`"source":`+source+`}}`+"\n"+strings.Repeat("x", 1000)+"\n")
	aged(t, h, f, days)
	return f
}

func aged(t *testing.T, h *harness, path string, days int) {
	t.Helper()
	at := h.now.Add(-time.Duration(days) * 24 * time.Hour)
	must(t, filepath.WalkDir(path, func(p string, _ os.DirEntry, err error) error {
		must(t, err)
		return os.Chtimes(p, at, at)
	}))
}

// paseoAgent writes an agent's record; archived is days ago, or -1.
func paseoAgent(t *testing.T, h *harness, n int, session, workspace, parent string, archived int) string {
	t.Helper()
	id, at := fmt.Sprintf("aaaaaaaa-0000-4000-8000-%012d", n), "null"
	if archived >= 0 {
		at = `"` + h.now.Add(-time.Duration(archived)*24*time.Hour).UTC().Format(time.RFC3339) + `"`
	}
	writeT(t, filepath.Join(h.paseo, "agents", "proj", id+".json"), `{"id":"`+id+`","provider":"codex","workspaceId":"`+workspace+`","archivedAt":`+at+
		`,"labels":{"paseo.parent-agent-id":"`+parent+`"},"persistence":{"nativeHandle":"`+session+`"}}`)
	return id
}

func workspaces(t *testing.T, h *harness, text string) {
	t.Helper()
	writeT(t, filepath.Join(h.paseo, "projects", "workspaces.json"), text)
}

const twoSpaces = `[{"workspaceId":"w-pin","pinnedAt":"2026-01-01T00:00:00Z","archivedAt":"2026-01-02T00:00:00Z"},
{"workspaceId":"w-kid","pinnedAt":null,"parentWorkspaceId":"w-pin"},{"workspaceId":"w-free","pinnedAt":null}]`

func noOpenFiles(t *testing.T, text string) {
	old := openFiles
	openFiles = func() (string, error) { return "n/dev/null\n" + text, nil }
	t.Cleanup(func() { openFiles = old })
}

const guardian = `{"subagent":{"other":"guardian"}}`

func parentIs(id string) string { return `"parent_thread_id":"` + id + `",` }

// What a sweep takes and what it leaves, each for its reason.
func TestSweepTakesOnlyWhatMayGo(t *testing.T) {
	h := newHarness(t)
	noOpenFiles(t, "n/x/rollout-"+codexID(60)+".jsonl\n")
	workspaces(t, h, twoSpaces)
	stay, gone := map[string]string{}, map[string]string{}
	keep := func(why string, f string) { stay[why] = f }
	// Pinned: the workspace itself (archived too), one under it, and an
	// agent whose parent agent is pinned. With all they started.
	p := paseoAgent(t, h, 1, codexID(1), "w-pin", "", 100)
	keep("pinned", codexRollout(t, h, codexID(1), `"vscode"`, "", 200))
	keep("pinned's worker", codexRollout(t, h, codexID(2), guardian, parentIs(codexID(1)), 200))
	keep("pinned's worker's worker", codexRollout(t, h, codexID(3), guardian, parentIs(codexID(2)), 200))
	keep("pinned, by the top session only", codexRollout(t, h, codexID(4), guardian, parentIs(codexID(99))+`"session_id":"`+codexID(1)+`",`, 200))
	paseoAgent(t, h, 2, codexID(5), "w-kid", "", 100)
	keep("under a pinned workspace", codexRollout(t, h, codexID(5), `"vscode"`, "", 200))
	paseoAgent(t, h, 3, codexID(6), "w-free", p, 100)
	keep("child of a pinned agent", codexRollout(t, h, codexID(6), `"vscode"`, "", 200))
	// Not archived; archived lately.
	paseoAgent(t, h, 4, codexID(10), "w-free", "", -1)
	keep("not archived", codexRollout(t, h, codexID(10), `"vscode"`, "", 200))
	paseoAgent(t, h, 5, codexID(11), "w-free", "", 5)
	keep("archived 5 days ago", codexRollout(t, h, codexID(11), `"vscode"`, "", 200))
	// Young ones, and one kept by a young worker.
	keep("main of 29 days", codexRollout(t, h, codexID(20), `"cli"`, "", 29))
	keep("worker of 13 days", codexRollout(t, h, codexID(21), `"exec"`, "", 13))
	keep("old, its worker young", codexRollout(t, h, codexID(22), `"cli"`, "", 200))
	keep("the young worker", codexRollout(t, h, codexID(23), guardian, parentIs(codexID(22)), 2))
	// Unknown parent; open in a program.
	keep("subagent naming no parent", codexRollout(t, h, codexID(30), guardian, "", 200))
	keep("open", codexRollout(t, h, codexID(60), `"cli"`, "", 200))
	keep("the open one's worker", codexRollout(t, h, codexID(61), guardian, parentIs(codexID(60)), 200))
	// These go.
	paseoAgent(t, h, 6, codexID(40), "w-free", "", 60)
	gone["archived 60 days ago"] = codexRollout(t, h, codexID(40), `"vscode"`, "", 60)
	gone["its worker"] = codexRollout(t, h, codexID(41), guardian, parentIs(codexID(40)), 60)
	gone["exec run"] = codexRollout(t, h, codexID(42), `"exec"`, "", 15)
	gone["worker of a session archived lately"] = codexRollout(t, h, codexID(43), guardian, parentIs(codexID(11)), 15)
	claude := filepath.Join(h.home, ".claude", "projects", "-p")
	old := "44444444-0000-4000-8000-000000000001"
	writeT(t, filepath.Join(claude, old+".jsonl"), "old\n")
	writeT(t, filepath.Join(claude, old, "subagents", "agent-a1.jsonl"), "sub\n")
	writeT(t, filepath.Join(h.home, ".claude", "file-history", old, "f"), "f")
	aged(t, h, filepath.Join(h.home, ".claude"), 40)
	gone["Claude Code session"], gone["its subagent"] = filepath.Join(claude, old+".jsonl"), filepath.Join(claude, old)
	gone["its file history"] = filepath.Join(h.home, ".claude", "file-history", old)

	before := map[string]string{}
	for _, f := range []string{gone["archived 60 days ago"], gone["Claude Code session"]} {
		before[f] = readT(t, f)
	}
	// An agent may look, not sweep.
	h.fails(h.as(sessA), "", "only the user", "sweep")
	h.ok(h.as(sessA), "", "sweep", "--dry-run")
	out := h.ok(nil, "", "sweep")
	for why, f := range stay {
		if !exists(f) {
			t.Errorf("took: %s", why)
		}
	}
	for why, f := range gone {
		if exists(f) {
			t.Errorf("left: %s", why)
		}
	}
	if !strings.Contains(out, "Moved 6 old session(s)") {
		t.Fatalf("report: %s", out)
	}

	// It all comes back, with what it started, and the next sweep leaves it.
	h.ok(nil, "", "sweep", "restore", codexID(40))
	h.ok(nil, "", "sweep", "restore", old)
	h.ok(nil, "", "sweep")
	for f, text := range before {
		if readT(t, f) != text {
			t.Errorf("%s did not come back whole", f)
		}
	}
	for _, why := range []string{"its worker", "its subagent", "its file history"} {
		if !exists(gone[why]) {
			t.Errorf("did not come back: %s", why)
		}
	}
	// After bin.days the rest is gone for good.
	h.now = h.now.Add(8 * 24 * time.Hour)
	if out := h.ok(nil, "", "sweep"); !strings.Contains(out, "erased 2 from the bin") {
		t.Fatalf("8 days on: %s", out)
	}
	h.fails(nil, "", "holds no session", "sweep", "restore", codexID(42))
}

// Not knowing the pins is no permission: the sweep takes and erases nothing.
func TestSweepStopsWhenPinsAreUnknown(t *testing.T) {
	for name, spoil := range map[string]func(h *harness){
		"no workspaces file": func(h *harness) { os.Remove(filepath.Join(h.paseo, "projects", "workspaces.json")) },
		"cut short":          func(h *harness) { workspaces(t, h, twoSpaces[:80]) },
		"no pinnedAt":        func(h *harness) { workspaces(t, h, `[{"workspaceId":"w-free"}]`) },
		"a bad agent record": func(h *harness) { writeT(t, filepath.Join(h.paseo, "agents", "proj", "x.json"), `{"id":`) },
		"no lsof": func(h *harness) {
			openFiles = func() (string, error) { return "", fmt.Errorf("no lsof") }
		},
		"a bad Codex index": func(h *harness) {
			writeT(t, filepath.Join(h.home, ".codex", "state_5.sqlite"), "not a database, by far")
		},
	} {
		h := newHarness(t)
		noOpenFiles(t, "")
		workspaces(t, h, twoSpaces)
		paseoAgent(t, h, 1, codexID(1), "w-free", "", 60)
		binned := codexRollout(t, h, codexID(1), `"vscode"`, "", 60)
		h.ok(nil, "", "sweep")
		if exists(binned) {
			t.Fatalf("%s: the first sweep took nothing", name)
		}
		f := codexRollout(t, h, codexID(2), `"exec"`, "", 60)
		h.now = h.now.Add(30 * 24 * time.Hour)
		spoil(h)
		if _, _, code := h.run(nil, "", "sweep"); code == 0 || !exists(f) {
			t.Errorf("%s: code %d, transcript there: %v", name, code, exists(f))
		}
		if held, _ := filepath.Glob(filepath.Join(h.desk, "swept", "*", "0*")); len(held) != 1 {
			t.Errorf("%s: the bin was emptied", name)
		}
	}
}

// A session pinned while it waits in the bin comes back, with its workers.
func TestSweepPutsBackWhatIsPinnedSince(t *testing.T) {
	h := newHarness(t)
	noOpenFiles(t, "")
	workspaces(t, h, twoSpaces)
	paseoAgent(t, h, 1, codexID(1), "w-free", "", 60)
	f, w := codexRollout(t, h, codexID(1), `"vscode"`, "", 60), codexRollout(t, h, codexID(2), guardian, parentIs(codexID(1)), 60)
	h.ok(nil, "", "sweep")
	if exists(f) || exists(w) {
		t.Fatal("not taken")
	}
	paseoAgent(t, h, 1, codexID(1), "w-pin", "", 60)
	h.now = h.now.Add(20 * 24 * time.Hour)
	if out := h.ok(nil, "", "sweep"); !strings.Contains(out, "Put back 2") || !exists(f) || !exists(w) {
		t.Fatalf("%s; there: %v %v", out, exists(f), exists(w))
	}
}

// Codex deletes what a session started with it: when a worker cannot go, the
// session above stays, and nothing is lost.
func TestSweepLeavesASessionWhoseWorkerFailed(t *testing.T) {
	h := newHarness(t)
	noOpenFiles(t, "")
	f, w := codexRollout(t, h, codexID(1), `"cli"`, "", 60), codexRollout(t, h, codexID(2), guardian, parentIs(codexID(1)), 60)
	h.codexFails = codexID(2)
	out := h.ok(nil, "", "sweep")
	if !exists(f) || !exists(w) || !strings.Contains(out, "1 problem(s)") {
		t.Fatalf("%s; there: %v %v", out, exists(f), exists(w))
	}
	if i := slices.IndexFunc(*h.calls, func(c string) bool { return strings.HasSuffix(c, "thread/delete "+codexID(1)) }); i >= 0 {
		t.Fatal("deleted the session above")
	}
}

// Of an app package's versions the two newest stay, and older ones go three
// days after they were replaced; pinned ones and other files stay.
func TestSweepDropsReplacedBuilds(t *testing.T) {
	h := newHarness(t)
	noOpenFiles(t, "")
	env := h.as(sessA)
	h.ok(env, "", "join", "r1/coord")
	add := func(name string) string {
		t.Helper()
		f := filepath.Join(h.cwd, name)
		writeT(t, f, "PK\x03\x04"+name)
		r, err := media.Add(h.desk, f, "a build")
		must(t, err)
		h.ok(env, "body", "deliverable", "--title", name, "--key", "app-"+filepath.Ext(name)[1:], "--attach", f, "--caption", "a build")
		return r.Path(h.desk)
	}
	var apks, pdfs []string
	for i := 1; i <= 4; i++ {
		apks = append(apks, add(fmt.Sprintf("v%d.apk", i)))
		pdfs = append(pdfs, add(fmt.Sprintf("v%d.pdf", i)))
		h.now = h.now.Add(24 * time.Hour)
	}
	there := func(fs []string) (out string) {
		for _, f := range fs {
			out += map[bool]string{true: "+", false: "-"}[exists(f)]
		}
		return out
	}
	h.ok(nil, "", "gc")
	if got := there(apks); got != "++++" {
		t.Fatalf("gc with sweep.daily off took builds: %s", got)
	}
	// v1 was replaced 3 days ago, v2 2 days ago.
	h.ok(nil, "", "sweep")
	if got := there(apks); got != "-+++" {
		t.Fatalf("builds: %s", got)
	}
	h.now = h.now.Add(10 * 24 * time.Hour)
	h.ok(nil, "", "pref", "set", "sweep.daily", "on")
	h.ok(nil, "", "gc")
	if got := there(apks) + there(pdfs); got != "--++++++" {
		t.Fatalf("builds, then papers: %s", got)
	}
}
