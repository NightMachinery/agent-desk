package cli

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	forgetRootPaseo  = "11111111-0000-4000-8000-0000000000aa"
	forgetChildPaseo = "22222222-0000-4000-8000-0000000000cc"
	forgetChildSess  = "019a0000-0000-7000-8000-0000000000cc"
)

func writeT(t *testing.T, path, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(path), 0o755))
	must(t, os.WriteFile(path, []byte(text), 0o644))
}

func readT(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// forgetFixture: session A (Paseo agent root) held r1/coord and r2/lead and
// started a Codex child; session B holds r1/other and stays.
func forgetFixture(t *testing.T) (*harness, map[string]string) {
	h := newHarness(t)
	envA := h.as(sessA)
	envA["PASEO_AGENT_ID"] = forgetRootPaseo
	h.ok(envA, "", "join", "r1/coord")
	h.ok(envA, "secret A body", "tell", "--title", "A's notice")
	h.ok(envA, "", "join", "r2/lead", "--project", "example-proj")
	h.ok(h.as(sessB), "", "join", "r1/other")
	h.ok(h.as(sessB), "B body", "tell", "--title", "B's notice")
	agents := filepath.Join(h.paseo, "agents", "proj")
	writeT(t, filepath.Join(agents, forgetRootPaseo+".json"),
		`{"id":"`+forgetRootPaseo+`","provider":"claude","lastStatus":"idle","title":"Root","persistence":{"nativeHandle":"`+sessA+`"}}`)
	writeT(t, filepath.Join(agents, forgetChildPaseo+".json"),
		`{"id":"`+forgetChildPaseo+`","provider":"codex","lastStatus":"idle","labels":{"paseo.parent-agent-id":"`+forgetRootPaseo+`"},"persistence":{"nativeHandle":"`+forgetChildSess+`"}}`)
	writeT(t, filepath.Join(h.home, ".claude", "projects", "-p", sessA+".jsonl"), `{"type":"user"}`+"\n")
	writeT(t, filepath.Join(h.home, ".claude", "file-history", sessA, "x"), "x")
	writeT(t, filepath.Join(h.home, ".claude", "history.jsonl"),
		`{"display":"A typed","sessionId":"`+sessA+`"}`+"\n"+`{"display":"B typed","sessionId":"`+sessB+`"}`+"\n")
	writeT(t, filepath.Join(h.home, ".codex", "sessions", "2026", "03", "04", "rollout-2026-03-04T10-00-00-"+forgetChildSess+".jsonl"), "{}\n")
	writeT(t, filepath.Join(h.paseo, "daemon.log"), "agent "+forgetRootPaseo+" started\nother line\n")
	writeT(t, filepath.Join(h.home, ".agents", "runs", "example-proj", "r1", "STATE.md"), "r1")
	writeT(t, filepath.Join(h.home, ".agents", "runs", "example-proj", "r2", "STATE.md"), "r2")
	h.respond = func(name string, args []string) (string, error) { return "", nil }
	return h, envA
}

func TestForgetUserTakesTreeIntoBinAndRestores(t *testing.T) {
	h, _ := forgetFixture(t)
	dry := h.ok(nil, "", "forget", sessA, "--dry-run")
	for _, want := range []string{forgetChildSess, "r2", "runs/example-proj/r1 (another agent holds example-proj/r1/other)"} {
		if !strings.Contains(dry, want) {
			t.Fatalf("dry run lacks %q:\n%s", want, dry)
		}
	}
	out := h.ok(nil, "", "forget", sessA)
	if !strings.Contains(out, "Forgot 2 agent(s)") {
		t.Fatalf("forget: %s", out)
	}
	calls := strings.Join(*h.calls, "\n")
	for _, want := range []string{"paseo agent delete " + forgetRootPaseo, "paseo agent delete " + forgetChildPaseo,
		"codex " + filepath.Join(h.home, ".codex") + " thread/delete " + forgetChildSess} {
		if !strings.Contains(calls, want) {
			t.Fatalf("calls lack %q:\n%s", want, calls)
		}
	}
	d := h.loadDesk()
	for _, e := range d.Events {
		if e.Kind == "bin" {
			if strings.Contains(string(e.Meta), "example-proj") || strings.Contains(string(e.Meta), sessA) || e.Title != "" {
				t.Fatalf("the tomb names what it took: %+v %s", e, e.Meta)
			}
			continue
		}
		if f := fromOf(e); f.Session == sessA || e.Title == "A's notice" {
			t.Fatalf("A's event remains: %+v", e)
		}
	}
	if !strings.Contains(h.ok(nil, "", "search", "B's notice"), "B's notice") {
		t.Fatal("B's notice went too")
	}
	if exists(filepath.Join(h.home, ".claude", "projects", "-p", sessA+".jsonl")) || exists(filepath.Join(h.home, ".claude", "file-history", sessA)) {
		t.Fatal("A's transcript or file history remains")
	}
	if got := readT(t, filepath.Join(h.home, ".claude", "history.jsonl")); strings.Contains(got, "A typed") || !strings.Contains(got, "B typed") {
		t.Fatalf("history.jsonl: %q", got)
	}
	if got := readT(t, filepath.Join(h.paseo, "daemon.log")); got != "other line\n" {
		t.Fatalf("daemon.log: %q", got)
	}
	if exists(filepath.Join(h.home, ".agents", "runs", "example-proj", "r2")) || !exists(filepath.Join(h.home, ".agents", "runs", "example-proj", "r1")) {
		t.Fatal("run folders: r2 should go, r1 (B still works there) stay")
	}

	// The bin lists it without naming it, and restores it.
	list := h.ok(nil, "", "bin")
	if !strings.Contains(list, "a forgotten session") || strings.Contains(list, "example-proj") {
		t.Fatalf("bin list: %s", list)
	}
	tomb := strings.Fields(list)[0]
	h.ok(nil, "", "bin", "restore", tomb)
	if !exists(filepath.Join(h.home, ".claude", "projects", "-p", sessA+".jsonl")) || !exists(filepath.Join(h.home, ".agents", "runs", "example-proj", "r2", "STATE.md")) {
		t.Fatal("restore did not put the files back")
	}
	if got := readT(t, filepath.Join(h.home, ".claude", "history.jsonl")); !strings.Contains(got, "A typed") {
		t.Fatalf("restore did not put the history line back: %q", got)
	}
	if !strings.Contains(h.ok(nil, "", "search", "A's notice"), "A's notice") {
		t.Fatal("restore did not bring A's notice back")
	}
}

func TestForgetPermaLeavesNothing(t *testing.T) {
	h, _ := forgetFixture(t)
	h.ok(nil, "", "forget", sessA, "--perma")
	dirs, _ := filepath.Glob(filepath.Join(h.desk, "forgotten", "*"))
	if len(dirs) != 0 {
		t.Fatalf("--perma left a bin folder: %v", dirs)
	}
	if list := h.ok(nil, "", "bin"); !strings.Contains(list, "empty") {
		t.Fatalf("bin after --perma: %s", list)
	}
}

// Codex deletes what a session started along with it, so a forget puts those
// transcripts into its bin first, and brings them back too.
func TestForgetTakesCodexWorkers(t *testing.T) {
	h, _ := forgetFixture(t)
	worker, fork := codexID(1), codexID(2)
	fw := codexRollout(t, h, worker, `{"subagent":{"other":"guardian"}}`, `"parent_thread_id":"`+forgetChildSess+`",`, 0)
	ff := codexRollout(t, h, fork, `"cli"`, `"forked_from_id":"`+forgetChildSess+`",`, 0)
	h.ok(nil, "", "forget", sessA)
	if exists(fw) || !exists(ff) {
		t.Fatalf("worker's transcript there: %v; the fork's: %v", exists(fw), exists(ff))
	}
	calls := strings.Join(*h.calls, "\n")
	if i, j := strings.Index(calls, "thread/delete "+worker), strings.Index(calls, "thread/delete "+forgetChildSess); i < 0 || j < i {
		t.Fatalf("want the worker deleted, then its session:\n%s", calls)
	}
	h.ok(nil, "", "bin", "restore", strings.Fields(h.ok(nil, "", "bin"))[0])
	if !exists(fw) {
		t.Fatal("the worker's transcript did not come back")
	}
}

// What a forget took is erased after bin.days, also when it took no desk
// events: the bin then has nothing to mark as erased but the forget's age.
func TestForgottenErasedByAge(t *testing.T) {
	for _, events := range []bool{true, false} {
		h, _ := forgetFixture(t)
		sess := sessA
		if !events {
			// A session the desk never heard from.
			sess = "33333333-0000-4000-8000-0000000000ff"
			writeT(t, filepath.Join(h.home, ".claude", "projects", "-p", sess+".jsonl"), "quiet\n")
		}
		h.ok(nil, "", "forget", sess)
		dirs := func() int {
			m, _ := filepath.Glob(filepath.Join(h.desk, "forgotten", "*"))
			return len(m)
		}
		purge := func() {
			a, _, _ := h.app(nil, "")
			d, err := a.load()
			must(t, err)
			if _, err := a.purgeDueBin(d); err != nil {
				t.Fatal(err)
			}
			a.purgeForgotten(d)
		}
		tomb := strings.Fields(h.ok(nil, "", "bin"))[0]
		h.now = h.now.Add(6 * 24 * time.Hour)
		purge()
		if dirs() != 1 {
			t.Fatalf("events %v: erased before bin.days", events)
		}
		h.now = h.now.Add(25 * time.Hour)
		purge()
		if dirs() != 0 {
			t.Fatalf("events %v: still held after bin.days", events)
		}
		if out := h.ok(nil, "", "bin"); strings.Contains(out, "a forgotten session") {
			t.Fatalf("events %v: still listed: %s", events, out)
		}
		h.fails(nil, "", "cannot come back", "bin", "restore", tomb)
	}
}

func TestForgetAgentOnlyItselfAndQueued(t *testing.T) {
	h, envA := forgetFixture(t)
	h.fails(h.as(sessB), "", "only its own session", "forget", sessA)
	h.fails(envA, "", "--perma needs your user's own", "forget", "--perma")
	out := h.ok(envA, "", "forget")
	if !strings.Contains(out, "Queued") {
		t.Fatalf("self forget: %s", out)
	}
	q, _ := filepath.Glob(filepath.Join(h.desk, "forget-queue", "*.json"))
	if len(q) != 1 {
		t.Fatalf("queue: %v", q)
	}
	// The server's loop carries it out once the session has stopped and its
	// transcript is quiet (the harness's clock is not the file system's).
	old := h.now.Add(-time.Hour)
	must(t, os.Chtimes(filepath.Join(h.home, ".claude", "projects", "-p", sessA+".jsonl"), old, old))
	a, _, _ := h.app(nil, "")
	lines := a.runForgetQueue(t.Context())
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "forgot a session") {
		t.Fatalf("queue run: %v", lines)
	}
	if exists(filepath.Join(h.home, ".claude", "projects", "-p", sessA+".jsonl")) {
		t.Fatal("the queued forget left the transcript")
	}
}

func TestForgetPermaFromAgentNeedsUserTyped(t *testing.T) {
	h, envA := forgetFixture(t)
	transcript := filepath.Join(h.home, ".claude", "projects", "-p", sessA+".jsonl")
	envA["CLAUDE_CODE_TRANSCRIPT_PATH"] = transcript
	writeT(t, transcript, `{"type":"user","message":{"role":"user","content":"<command-name>/nohistory</command-name>\n<command-args>--perma</command-args>"}}`+"\n"+
		`{"type":"user","isMeta":true,"message":{"role":"user","content":"skill body"}}`+"\n"+
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"x"}]}}`+"\n")
	a, _, _ := h.app(envA, "")
	if !userAskedPerma(forgetAgent{Transcript: transcript}) {
		t.Fatal("the user's /nohistory --perma was not seen")
	}
	writeT(t, transcript, `{"type":"user","message":{"role":"user","content":"/nohistory --perma"}}`+"\n"+
		`{"type":"user","message":{"role":"user","content":"never mind"}}`+"\n")
	if userAskedPerma(forgetAgent{Transcript: transcript}) {
		t.Fatal("a later message should cancel it")
	}
	_ = a
}

func TestCutJSON(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "s.json")
	writeT(t, f, `{"cares":[{"id":"c1","caretaker":{"paseo":"P1"}},{"id":"c2"}],"P1":"x","rows":"a P1 row\nother row","keep":"P1 alone"}`)
	cut, err := cutJSON(f, []string{"P1"})
	must(t, err)
	got := readT(t, f)
	for _, gone := range []string{`"c1"`, `"P1": "x"`, "a P1 row"} {
		if strings.Contains(got, gone) {
			t.Fatalf("%q remains:\n%s", gone, got)
		}
	}
	for _, kept := range []string{`"c2"`, "other row", "P1 alone"} {
		if !strings.Contains(got, kept) {
			t.Fatalf("%q went:\n%s", kept, got)
		}
	}
	if !strings.Contains(string(cut), "a P1 row") {
		t.Fatalf("cut: %s", cut)
	}
}

func TestForgetAgyConversationAndSubagents(t *testing.T) {
	h, _ := forgetFixture(t)
	const agyPaseo = "33333333-0000-4000-8000-0000000000dd"
	const conv, sub = "7c000000-0000-4000-8000-0000000000dd", "7c000000-0000-4000-8000-0000000000ee"
	writeT(t, filepath.Join(h.paseo, "agents", "proj", agyPaseo+".json"),
		`{"id":"`+agyPaseo+`","provider":"agy-acp","lastStatus":"idle","labels":{"paseo.parent-agent-id":"`+forgetRootPaseo+`"},"persistence":{"nativeHandle":"`+conv+`"}}`)
	app := filepath.Join(h.home, ".gemini", "antigravity-cli")
	for _, c := range []string{conv, sub} {
		writeT(t, filepath.Join(app, "conversations", c+".db"), "db "+c)
		writeT(t, filepath.Join(app, "brain", c, "task.md"), "brain")
		writeT(t, filepath.Join(app, "annotations", c+".pbtxt"), "x")
	}
	writeT(t, filepath.Join(app, "conversations", "other.db"), "other")
	writeT(t, filepath.Join(app, "history.jsonl"),
		`{"display":"agy typed","conversationId":"`+conv+`"}`+"\n"+`{"display":"kept","conversationId":"other"}`+"\n")
	writeT(t, filepath.Join(app, "log", "acp-server-1.log"), "turn on "+sub+"\nother\n")
	db, err := sql.Open("sqlite", filepath.Join(app, "conversation_summaries.db"))
	must(t, err)
	_, err = db.Exec(`CREATE TABLE conversation_summaries (conversation_id text, parent_conversation_id text NOT NULL DEFAULT "")`)
	must(t, err)
	_, err = db.Exec(`INSERT INTO conversation_summaries VALUES (?, ''), (?, ?), ('other', '')`, conv, sub, conv)
	must(t, err)
	must(t, db.Close())
	// An account folder sharing the conversations through links, with its
	// own history.
	acct := filepath.Join(h.home, ".agy-accounts", "acct", "antigravity-cli")
	for _, d := range []string{"conversations", "brain", "annotations"} {
		must(t, os.MkdirAll(acct, 0o755))
		must(t, os.Symlink(filepath.Join(app, d), filepath.Join(acct, d)))
	}
	writeT(t, filepath.Join(acct, "history.jsonl"), `{"display":"acct typed","conversationId":"`+conv+`"}`+"\n")

	dry := h.ok(nil, "", "forget", sessA, "--dry-run")
	if !strings.Contains(dry, conv+".db") || !strings.Contains(dry, sub+".db") {
		t.Fatalf("dry run lacks the agy conversations:\n%s", dry)
	}
	if n := strings.Count(dry, conv+".db\n"); n != 1 {
		t.Fatalf("dry run lists the shared conversation %d times:\n%s", n, dry)
	}
	h.ok(nil, "", "forget", sessA)
	calls := strings.Join(*h.calls, "\n")
	for _, c := range []string{conv, sub} {
		if !strings.Contains(calls, "agy conversations clean --yes "+c) {
			t.Fatalf("calls lack agy clean of %s:\n%s", c, calls)
		}
		if exists(filepath.Join(app, "conversations", c+".db")) || exists(filepath.Join(app, "brain", c)) {
			t.Fatalf("agy conversation %s remains", c)
		}
	}
	if !strings.Contains(calls, "--gemini_dir="+filepath.Join(h.home, ".agy-accounts", "acct")+" --app_data_dir=antigravity-cli conversations clean --yes "+conv) {
		t.Fatalf("calls lack the account's agy clean:\n%s", calls)
	}
	if got := readT(t, filepath.Join(acct, "history.jsonl")); strings.Contains(got, "acct typed") {
		t.Fatalf("account history.jsonl: %q", got)
	}
	if !exists(filepath.Join(app, "conversations", "other.db")) {
		t.Fatal("another agy conversation went")
	}
	if got := readT(t, filepath.Join(app, "history.jsonl")); strings.Contains(got, "agy typed") || !strings.Contains(got, "kept") {
		t.Fatalf("agy history.jsonl: %q", got)
	}
	if got := readT(t, filepath.Join(app, "log", "acp-server-1.log")); got != "other\n" {
		t.Fatalf("agy log: %q", got)
	}
	tomb := strings.Fields(h.ok(nil, "", "bin"))[0]
	h.ok(nil, "", "bin", "restore", tomb)
	if readT(t, filepath.Join(app, "conversations", conv+".db")) != "db "+conv || !exists(filepath.Join(app, "brain", sub, "task.md")) {
		t.Fatal("restore did not put the agy conversations back")
	}
}
