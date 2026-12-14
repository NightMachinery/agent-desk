package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NightMachinery/agent-desk/internal/desk"
)

func writeConfig(t *testing.T, h *harness, body string) {
	cfg := filepath.Join(h.home, ".config", "agent-desk", "config.toml")
	must(t, os.MkdirAll(filepath.Dir(cfg), 0o755))
	must(t, os.WriteFile(cfg, []byte(body), 0o644))
}

func TestTasks(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")

	// An agent's own list.
	w1 := h.ok(a, "", "task", "add", "--title", "Rerun seed 4", "--brief", "b")
	w2 := h.ok(a, "never read", "task", "add", "--title", "Write the table", "--priority", "1", "--brief", "Seeds 1-5, one row each.")
	h.ok(a, "", "task", "start", w1)
	// An agent says why it files a task and how it finished one; the user
	// at a shell (or the dashboard) need not.
	h.fails(a, "", "task add needs --brief", "task", "add", "--title", "Bare")
	h.fails(a, "", "task done needs --note", "task", "done", w2)
	h.fails(a, "", "task drop needs --note", "task", "drop", w2)
	h.ok(nil, "", "task", "add", "--title", "The user's own", "--node", "example-proj/r1/coord")
	h.ok(a, "", "task", "done", w2, "--note", "in results.md")
	stdinNote := h.ok(a, "", "task", "add", "--title", "Note from stdin", "--brief", "b")
	h.ok(a, "Checked with go test.\n", "task", "done", stdinNote, "--note", "-")
	noted := ""
	for _, tk := range h.loadDesk().Tasks(desk.Filter{All: true}) {
		if tk.ID == stdinNote {
			noted = tk.Note
		}
	}
	if noted != "Checked with go test." {
		t.Fatalf("note from stdin: %q", noted)
	}
	if p := h.ok(nil, "", "task", "prompt", w2); !strings.Contains(p, "Seeds 1-5, one row each.") {
		t.Fatalf("inline brief: %s", p)
	}
	out := h.ok(nil, "", "task", "list")
	if !strings.Contains(out, w1+"  started  Rerun seed 4") || strings.Contains(out, "Write the table") {
		t.Fatalf("list:\n%s", out)
	}
	if out := h.ok(nil, "", "task", "list", "--all"); !strings.Contains(out, "done") {
		t.Fatalf("list --all:\n%s", out)
	}

	// Tasks deferred for quota wait for quota.
	h.fails(a, "", "needs a brief", "task", "add", "--quota", "--title", "x")
	h.fails(a, "b", "--size is S, M or L", "task", "add", "--quota", "--title", "x", "--size", "XL")
	d1 := h.ok(a, "Profile the loader.", "task", "add", "--defer", "--quota", "--title", "Profile", "--size", "M", "--priority", "3")
	d2 := h.ok(a, "Port the plots to the new style.", "task", "add", "--quota", "--title", "Plots", "--profile", "codex-high", "--priority", "1")
	d3 := h.ok(nil, "Tidy the README.", "task", "add", "--quota", "--title", "README", "--node", "example-proj/r1/coord")
	if out := h.ok(nil, "", "task", "launch", "--deferred", "--dry-run", "--max", "2"); out != d2+"  Plots\n"+d3+"  README" {
		t.Fatalf("pick order:\n%s", out)
	}
	prompt := h.ok(nil, "", "task", "prompt", d2)
	if !strings.Contains(prompt, "Port the plots to the new style.") ||
		!strings.Contains(prompt, "agent-desk join r1/task-"+strings.TrimPrefix(d2, "w-")+" --project example-proj") ||
		!strings.Contains(prompt, "agent-desk task done "+d2) {
		t.Fatalf("prompt:\n%s", prompt)
	}
	h.fails(nil, "", "no launch_command", "task", "launch", d1)

	writeConfig(t, h, "[tasks]\nlaunch_command = 'my-launcher'\nmax_launch = 2\n")
	n := 0
	h.respond = func(name string, args []string) (string, error) {
		if name == "sh" && args[1] == "my-launcher" {
			n++
			return fmt.Sprintf("a warning\nagent-%d", n), nil
		}
		return "", fmt.Errorf("unexpected %s", name)
	}
	h.fails(nil, "", "max_launch is 2", "task", "launch", d1, d2, d3)
	out = h.ok(nil, "", "task", "launch", "--deferred")
	if !strings.Contains(out, d2+"  launched  agent-1") || !strings.Contains(out, d3+"  launched  agent-2") {
		t.Fatalf("launch:\n%s", out)
	}
	if !strings.Contains((*h.calls)[0], `"prompt":"This is a task`) || !strings.Contains((*h.calls)[0], `"profile":"codex-high"`) {
		t.Fatalf("payload: %s", (*h.calls)[0])
	}
	out = h.ok(nil, "", "task", "list", "--deferred")
	if out != d1+"  deferred Profile  [M p3]  example-proj/r1/coord" {
		t.Fatalf("after launch:\n%s", out)
	}
	h.fails(nil, "", "is started", "task", "launch", d2)

	// The dashboard: deferred tasks in the view, and actions.
	_, hd := testServer(t, h)
	_, body, _ := do(t, hd, "GET", "/api/view?path=example-proj/r1/coord", "", nil)
	if !strings.Contains(body, `"deferred":[{`) || !strings.Contains(body, `"launch":{"ready":true,"max":2}`) ||
		!strings.Contains(body, `"tasks":[`) {
		t.Fatalf("view: %s", body)
	}
	// The tasks go with the node panel's node, not with every node of the
	// sidebar's tree, which keeps only the status slot; the panel's node
	// has of its children only what its Inside list shows.
	h.ok(a, "", "set", "status", "Rerunning")
	h.ok(a, "", "set", "table", "a | b")
	_, body, _ = do(t, hd, "GET", "/api/view?path=example-proj/r1", "", nil)
	var rv struct {
		Node *desk.Node `json:"node"`
	}
	if err := json.Unmarshal([]byte(body), &rv); err != nil {
		t.Fatal(err)
	}
	if k := desk.Find([]*desk.Node{rv.Node}, "example-proj/r1/coord"); k == nil || k.State == "" || len(k.Tasks)+len(k.Slots) != 0 {
		t.Fatalf("panel child: %+v", k)
	}
	_, body, _ = do(t, hd, "GET", "/api/view?path=example-proj/r1/coord", "", nil)
	var vr struct {
		View struct{ Runs []*desk.Node } `json:"view"`
		Node *desk.Node                  `json:"node"`
	}
	if err := json.Unmarshal([]byte(body), &vr); err != nil {
		t.Fatal(err)
	}
	coord := desk.Find(vr.View.Runs, "example-proj/r1/coord")
	if coord == nil || len(coord.Tasks) != 0 || len(coord.Slots) != 1 || coord.Slots[0].Name != "status" || desk.Find(vr.View.Runs, "example-proj/r1") == nil {
		t.Fatalf("sidebar tree: %+v", coord)
	}
	if n := desk.Find([]*desk.Node{vr.Node}, "example-proj/r1/coord"); n == nil || len(n.Tasks) == 0 || len(n.Slots) != 2 {
		t.Fatalf("node panel: %+v", n)
	}
	// The sidebar's own fetch (part=tree) gets the tree without the lists.
	_, body, _ = do(t, hd, "GET", "/api/view?part=tree", "", nil)
	var tr struct {
		View struct {
			Runs     []*desk.Node     `json:"runs"`
			NeedsYou []map[string]any `json:"needs_you"`
			New      []map[string]any `json:"new"`
		} `json:"view"`
		Deferred []any `json:"deferred"`
	}
	if err := json.Unmarshal([]byte(body), &tr); err != nil {
		t.Fatal(err)
	}
	if desk.Find(tr.View.Runs, "example-proj/r1/coord") == nil || tr.View.NeedsYou == nil || len(tr.View.NeedsYou)+len(tr.View.New) != 0 || tr.Deferred != nil {
		t.Fatalf("part=tree: %s", body)
	}
	// An answer the page already has comes back as {same}, for the view,
	// the sidebar's tree, the tasks and an item; any change sends it whole.
	for _, u := range []string{"/api/view?path=example-proj", "/api/view?part=tree", "/api/tasks?path=example-proj", "/api/item?id=" + w1} {
		_, body, _ := do(t, hd, "GET", u, "", nil)
		var first struct{ Hash string }
		if err := json.Unmarshal([]byte(body), &first); err != nil || first.Hash == "" {
			t.Fatalf("%s: no hash: %s", u, body)
		}
		sep := "&"
		if !strings.Contains(u, "?") {
			sep = "?"
		}
		if _, body, _ := do(t, hd, "GET", u+sep+"same="+first.Hash, "", nil); !strings.Contains(body, `"same":true`) || len(body) > 200 {
			t.Fatalf("%s: unchanged: %s", u, body)
		}
		if _, body, _ := do(t, hd, "GET", u+sep+"same=other", "", nil); strings.Contains(body, `"same":true`) {
			t.Fatalf("%s: a stale hash got same: %s", u, body)
		}
	}
	// The list's Tasks section asks only for the finished ones it shows.
	finished := func(q string) (n int) {
		code, body, _ := do(t, hd, "GET", "/api/tasks?path=example-proj"+q, "", nil)
		if code != 200 {
			t.Fatalf("tasks%s: %d %s", q, code, body)
		}
		return strings.Count(body, `"state":"done"`)
	}
	if all, none, day := finished(""), finished("&finished=0"), finished("&finished=86400000"); all != 2 || none != 0 || day != 2 {
		t.Fatalf("finished: all %d, none %d, a day %d", all, none, day)
	}
	if code, _, _ := do(t, hd, "GET", "/api/tasks?finished=x", "", nil); code != 400 {
		t.Fatalf("bad finished: %d", code)
	}
	if code, body, _ := do(t, hd, "POST", "/api/task", `{"action":"drop","id":"`+d1+`"}`, dashboard); code != 200 {
		t.Fatalf("drop: %d %s", code, body)
	}
	if code, _, _ := do(t, hd, "POST", "/api/task", `{"action":"explode","id":"`+d1+`"}`, dashboard); code != 400 {
		t.Fatalf("bad action: %d", code)
	}
	if out := h.ok(nil, "", "task", "list", "--deferred"); out != "" {
		t.Fatalf("after drop: %q", out)
	}
	h.ok(nil, "", "task", "defer", "--quota", d1)

	// The nudge: a weekly window about to reset with quota unused.
	reset := h.now.Add(10*3600e9 + 1800e9).Unix()
	writeConfig(t, h, "[tasks]\nquota_command = 'quota'\n")
	h.respond = func(name string, args []string) (string, error) {
		return fmt.Sprintf(`note: partial
{"gauges": {"claude.default.7d": {"pct": 35, "reset": %d}, "claude.default.5h": {"pct": 1, "reset": %d},
 "codex.a.7d": {"pct": 90, "reset": %d}}}`, reset, reset, reset), fmt.Errorf("exit status 1")
	}
	out = h.ok(nil, "", "task", "nudge")
	if !strings.HasPrefix(out, "t-") {
		t.Fatalf("nudge: %q", out)
	}
	show := h.ok(nil, "", "show", "--format", "md")
	if !strings.Contains(show, "Quota to spare: claude.default.7d resets in 10h at 35% used") || strings.Contains(show, "codex.a.7d") ||
		!strings.Contains(show, d1+" Profile") {
		t.Fatalf("show:\n%s", show)
	}
	if out := h.ok(nil, "", "task", "nudge"); out != "no nudge due" {
		t.Fatalf("second nudge: %q", out)
	}
}

// Defer (state later) is not deferring for quota: the launcher and the
// nudge leave a later task alone, and either defer turns into the other.
func TestTaskDeferLater(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	state := func(id string) string {
		for _, tk := range h.loadDesk().Tasks(desk.Filter{All: true}) {
			if tk.ID == id {
				return tk.State
			}
		}
		return ""
	}
	l1 := h.ok(a, "Waits on the user's call.", "task", "add", "--defer", "--title", "Pick a colour")
	l2 := h.ok(a, "", "task", "add", "--title", "Rename the flag", "--brief", "b")
	if s := state(l1); s != desk.TaskLater {
		t.Fatalf("add --defer: %s", s)
	}
	if out := h.ok(nil, "", "task", "list"); !strings.Contains(out, l1+"  later    Pick a colour") {
		t.Fatalf("list:\n%s", out)
	}
	h.ok(nil, "", "task", "defer", l2)
	if s := state(l2); s != desk.TaskLater {
		t.Fatalf("defer: %s", s)
	}
	h.fails(nil, "", "--quota goes with task defer", "task", "done", "--quota", l2)
	h.fails(nil, "", "no tasks deferred for quota", "task", "launch", "--deferred", "--dry-run")
	if out := h.ok(nil, "", "task", "list", "--deferred"); out != "" {
		t.Fatalf("list --deferred holds later tasks: %q", out)
	}
	writeConfig(t, h, "[tasks]\nquota_command = 'quota'\n")
	h.respond = func(name string, args []string) (string, error) {
		return `{"gauges": {"claude.default.7d": {"pct": 5, "reset": 1}}}`, nil
	}
	if out := h.ok(nil, "", "task", "nudge"); out != "no deferred tasks" {
		t.Fatalf("nudge counted a later task: %q", out)
	}

	// The dashboard's two buttons.
	_, hd := testServer(t, h)
	if code, body, _ := do(t, hd, "POST", "/api/task", `{"action":"defer-quota","id":"`+l1+`"}`, dashboard); code != 200 {
		t.Fatalf("defer-quota: %d %s", code, body)
	}
	if s := state(l1); s != desk.TaskDeferred {
		t.Fatalf("after defer-quota: %s", s)
	}
	if code, body, _ := do(t, hd, "POST", "/api/task", `{"action":"defer","id":"`+l1+`"}`, dashboard); code != 200 {
		t.Fatalf("defer: %d %s", code, body)
	}
	if s := state(l1); s != desk.TaskLater {
		t.Fatalf("after defer: %s", s)
	}
}

// Tasks as the checklist: types, subtasks, an org rendering, and tasks the
// user files from the dashboard.
func TestTaskTypesAndOrg(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")

	ms := h.ok(a, "", "task", "add", "--title", "Ship 1.4", "--brief", "b")
	bug := h.ok(a, "", "task", "add", "--title", "Login fails on Android 15", "--type", "bug", "--parent", ms, "--priority", "1")
	h.ok(a, "", "task", "add", "--title", "Dark mode", "--type", "Feature", "--parent", ms)
	h.fails(a, "", "--type is one of", "task", "add", "--title", "x", "--type", "epic")
	h.fails(a, "", "not a task", "task", "add", "--title", "x", "--parent", h.ok(a, "y", "tell", "--title", "n"))
	h.ok(a, "", "task", "start", bug)

	if out := h.ok(nil, "", "task", "list", "--type", "bug"); !strings.Contains(out, "bug: Login fails on Android 15") ||
		strings.Contains(out, "Dark mode") || !strings.Contains(out, "under "+ms) {
		t.Fatalf("list --type bug:\n%s", out)
	}
	org := h.ok(nil, "", "task", "list", "--org")
	want := "* example-proj/r1/coord\n- [ ] Ship 1.4 (" + ms + ")\n  - [-] bug: Login fails on Android 15 (" + bug + ", started, p1)\n  - [ ] feature: Dark mode ("
	if !strings.HasPrefix(org, want) {
		t.Fatalf("org:\n%s\nwant prefix:\n%s", org, want)
	}

	// From the dashboard: at a node on the desk, with a type and a parent.
	app, _, _ := h.app(nil, "")
	id, err := app.taskAddWeb("example-proj/r1/coord", "Crash on rotate", "bug", "Seen twice.", ms, nil, nil)
	must(t, err)
	if !strings.HasPrefix(id, "w-") {
		t.Fatalf("id %q", id)
	}
	for _, bad := range [][]string{{"", "t"}, {"nowhere/x", "t"}, {"example-proj/r1/coord", ""}, {"_desk/quota/nudge", "t"}} {
		if _, err := app.taskAddWeb(bad[0], bad[1], "", "", "", nil, nil); err == nil {
			t.Fatalf("filed %v", bad)
		}
	}
	if _, err := app.taskAddWeb("example-proj", "t", "epic", "", "", nil, nil); err == nil {
		t.Fatal("filed an unknown type")
	}
	d := h.loadDesk()
	var got *desk.Task
	for _, x := range d.Tasks(desk.Filter{}) {
		if x.ID == id {
			got = &x
		}
	}
	if got == nil || got.Type != "bug" || got.ParentID != ms || got.Event.Body != "Seen twice." || desk.MetaString(got.Event, "source") != "web" {
		t.Fatalf("web task: %+v", got)
	}
}

// Free tags beside the fixed type: cleaned on add, added and removed later
// without touching the note, filtered on, and shown in both listings.
func TestTaskTags(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	id := h.ok(a, "", "task", "add", "--title", "Sync drafts", "--brief", "b", "--type", "feature", "--tag", "#UI", "--tag", "phone, sync")
	h.ok(a, "", "task", "start", id, "--note", "halfway")
	h.fails(a, "", "tag", "task", "add", "--title", "x", "--tag", "-bad")
	h.ok(a, "", "task", "tag", id, "desk", "ui")
	h.ok(a, "", "task", "untag", id, "phone")
	d := h.loadDesk()
	var got desk.Task
	for _, x := range d.Tasks(desk.Filter{}) {
		if x.ID == id {
			got = x
		}
	}
	if strings.Join(got.Tags, ",") != "ui,sync,desk" || got.Note != "halfway" || got.State != desk.TaskStarted {
		t.Fatalf("after tag and untag: %+v", got)
	}
	h.ok(a, "", "task", "add", "--title", "Other", "--brief", "b")
	if out := h.ok(nil, "", "task", "list", "--tag", "#sync"); !strings.Contains(out, "Sync drafts") || strings.Contains(out, "Other") || !strings.Contains(out, "#desk") {
		t.Fatalf("list --tag:\n%s", out)
	}
	if out := h.ok(nil, "", "task", "list", "--org"); !strings.Contains(out, "feature: Sync drafts #ui #sync #desk") {
		t.Fatalf("org:\n%s", out)
	}
}

// A task the user files without a title is titled by its brief and marked
// untitled until an agent names it with task title, which shows everywhere,
// keeps the note, and does not make the namer its worker.
func TestUntitledTask(t *testing.T) {
	h := newHarness(t)
	const pA, pB = "66666666-0000-4000-8000-0000000000a1", "66666666-0000-4000-8000-0000000000b1"
	writePaseoRecord(t, h.paseo, pA, sessA, "", "Coordinator A")
	writePaseoRecord(t, h.paseo, pB, sessB, "", "Coordinator B")
	a := map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessA, "PASEO_AGENT_ID": pA}
	b := map[string]string{"AI_AGENT": "claude-code", "CLAUDE_CODE_SESSION_ID": sessB, "PASEO_AGENT_ID": pB}
	h.ok(a, "", "join", "r1/coord")
	h.ok(b, "", "join", "r2/coord")
	_, hd := testServer(t, h)

	if code, body, _ := do(t, hd, "POST", "/api/task", `{"action":"add","to":"example-proj/r1/coord"}`, dashboard); code != 400 || !strings.Contains(body, "a title, details or a file") {
		t.Fatalf("neither title nor details: %d %s", code, body)
	}
	long := "pasting images etc in task messages needs to work, and Esc should leave insert mode first"
	code, body, _ := do(t, hd, "POST", "/api/task", `{"action":"add","to":"example-proj/r1/coord","text":"`+long+`\nmore detail"}`, dashboard)
	if code != 200 {
		t.Fatalf("untitled: %d %s", code, body)
	}
	id := strings.Split(strings.Split(body, `"id":"`)[1], `"`)[0]
	task := func() desk.Task {
		t.Helper()
		for _, x := range h.loadDesk().Tasks(desk.Filter{}) {
			if x.ID == id {
				return x
			}
		}
		t.Fatalf("no task %s", id)
		return desk.Task{}
	}
	if x := task(); !x.Untitled || x.Event.Title != clipLine(long, untitledLen) || !strings.HasSuffix(x.Event.Title, "…") {
		t.Fatalf("untitled task: %+v", x)
	}

	h.ok(a, "", "task", "start", id, "--note", "on it")
	h.fails(b, "", "wrong number of arguments", "task", "title", id)
	h.ok(b, "", "task", "title", id, "Paste", "images", "into", "task", "messages")
	x := task()
	if x.Untitled || x.Event.Title != "Paste images into task messages" || x.Note != "on it" || x.State != desk.TaskStarted {
		t.Fatalf("named: %+v", x)
	}
	if out := h.ok(nil, "", "task", "list", "--all"); !strings.Contains(out, "Paste images into task messages") {
		t.Fatalf("list shows the old title:\n%s", out)
	}
	// A file pasted into the form: kept on the task, which a file alone titles.
	up := map[string]string{"X-Agent-Desk": "1", "Content-Type": "application/octet-stream", "Origin": "http://example.com"}
	code, body, _ = do(t, hd, "POST", "/api/upload?name=shot.png", string(tinyPNG), up)
	if code != 200 {
		t.Fatalf("upload: %d %s", code, body)
	}
	var res struct {
		Ref json.RawMessage `json:"ref"`
	}
	must(t, json.Unmarshal([]byte(body), &res))
	code, body, _ = do(t, hd, "POST", "/api/task", `{"action":"add","to":"example-proj/r1/coord","media":[`+string(res.Ref)+`]}`, dashboard)
	if code != 200 {
		t.Fatalf("file only: %d %s", code, body)
	}
	pic := strings.Split(strings.Split(body, `"id":"`)[1], `"`)[0]
	code, body, _ = do(t, hd, "GET", "/api/item?id="+pic, "", nil)
	if code != 200 || !strings.Contains(body, `"Files: shot.png"`) || !strings.Contains(body, `"kind":"image"`) {
		t.Fatalf("the task with a file: %d %s", code, body)
	}
	// The Tasks page gets its files too, to show as thumbnails.
	var list struct {
		Tasks []struct {
			ID    string `json:"display_id"`
			State string `json:"state"`
			Media []struct{ Kind, URL string }
		} `json:"tasks"`
	}
	code, body, _ = do(t, hd, "GET", "/api/tasks", "", nil)
	must(t, json.Unmarshal([]byte(body), &list))
	found := false
	for _, tk := range list.Tasks {
		if tk.ID == pic {
			found = true
			if tk.State == "" || len(tk.Media) != 1 || tk.Media[0].Kind != "image" || !strings.HasPrefix(tk.Media[0].URL, "api/media/") {
				t.Fatalf("api/tasks: %+v", tk)
			}
		}
	}
	if !found {
		t.Fatalf("api/tasks lacks %s: %s", pic, body)
	}

	// B named it, but A works on it: messages about it still go to A.
	code, body, _ = do(t, hd, "GET", "/api/target?to="+id, "", nil)
	if code != 200 || !strings.Contains(body, pA) {
		t.Fatalf("target after the rename: %d %s", code, body)
	}
}

func TestOutputTailShowsTheReason(t *testing.T) {
	out := "Created workspace wks_1 - x\n\nworking...\nError: provider codex is not logged in\nhint: run codex login\n"
	if got := outputTail(out, 2, 800); got != "…\nError: provider codex is not logged in\nhint: run codex login" {
		t.Fatalf("%q", got)
	}
	if got := outputTail("", 3, 800); got != "(no output)" {
		t.Fatalf("%q", got)
	}
	if got := outputTail(strings.Repeat("x", 50), 3, 10); got != "…xxxxxxxxxx" {
		t.Fatalf("%q", got)
	}
}

// task start/done take --node like every write, and ignore it: the id
// names the task.
func TestTaskMarkTakesNode(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	id := h.ok(a, "", "task", "add", "--title", "T", "--brief", "b")
	h.ok(a, "", "task", "start", id, "--node", "r1/coord")
	h.ok(a, "", "task", "done", id, "--node", "r1/coord", "--note", "n")
}
