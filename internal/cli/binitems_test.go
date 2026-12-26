package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/media"
	"github.com/NightMachinery/agent-desk/internal/store"
)

func has(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Fatalf("no %q in:\n%s", w, out)
		}
	}
}

// Several items go at once, by exact id, with a dry run first; the rest of
// their role stays, and a restore by an item's id brings them back.
func TestDeleteItems(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	one := h.ok(a, "first\n", "tell", "--title", "Seed 1")
	two := h.ok(a, "second\n", "tell", "--title", "Seed 2")
	h.ok(a, "third\n", "tell", "--title", "Seed 3")
	h.ok(nil, "", "read", one)
	before := h.count()

	out := h.ok(nil, "", "delete", "--item", one, two, "--dry-run")
	has(t, out, "Would delete 2 items", one+` "Seed 1"`, two+` "Seed 2"`, "1 read mark", "nothing was deleted")
	if h.count() != before {
		t.Fatal("the dry run wrote something")
	}
	out = h.ok(nil, "", "delete", "--item", one, two, two, "--why", "made twice")
	has(t, out, "Deleted 2 items", "agent-desk bin restore e-")
	show := h.ok(nil, "", "show", "--all")
	if strings.Contains(show, "Seed 1") || strings.Contains(show, "Seed 2") || !strings.Contains(show, "Seed 3") {
		t.Fatalf("show after the delete: %s", show)
	}
	has(t, h.ok(nil, "", "bin"), "2 items: "+one+` "Seed 1", `+two+` "Seed 2"  deleted`, "why: made twice")
	h.fails(nil, "", "was deleted already", "delete", "--item", one)
	has(t, h.ok(nil, "", "bin", "restore", two), "Restored 2 items", "3 event(s)")
	has(t, h.ok(nil, "", "show", "--all"), "Seed 1", "Seed 2")
	has(t, h.ok(nil, "", "bin", "--all"), "Seed 1", "restored")

	// Erased, the bin keeps no title.
	h.ok(nil, "", "delete", "--item", one)
	h.ok(nil, "", "bin", "purge", one)
	bin := h.ok(nil, "", "bin", "--all", "--format", "json")
	if strings.Contains(strings.Split(bin, `"restored":true`)[0], "Seed 1") {
		t.Fatalf("an erased item kept its title: %s", bin)
	}
	h.fails(nil, "", "was deleted already", "delete", "--item", one)
}

// Only exact ids of items are taken, an id is never read as a path nor a
// path as an id, and one bad id stops the whole delete.
func TestDeleteItemsExact(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	id := h.ok(a, "first\n", "tell", "--title", "Seed 1")
	h.ok(a, "", "set", "status", "Running")
	d := h.loadDesk()
	tell, err := d.Resolve(id)
	must(t, err)
	var slot, join string
	for _, e := range d.Events {
		switch e.Kind {
		case "set":
			slot = d.Display(e.ID)
		case "join":
			join = d.Display(e.ID)
		}
	}
	h.fails(nil, "", "add --item", "delete", id)
	h.fails(nil, "", "not an exact item id", "delete", "--item", "example-proj/r1")
	h.fails(nil, "", "not an exact item id", "delete", "--item", id[2:])
	h.fails(nil, "", "not an exact item id", "delete", "--item", id[:len(id)-1])
	h.fails(nil, "", "no item on this desk", "delete", "--item", "q"+id[1:])
	h.fails(nil, "", "is a slot", "delete", "--item", slot)
	h.fails(nil, "", "is a join event", "delete", "--item", join)
	h.fails(nil, "", "nothing was deleted", "delete", "--item", id, "t-0000")
	h.fails(nil, "", "takes one path", "delete", "example-proj/r1", "example-proj/r2")
	h.fails(nil, "", "go with --item", "delete", "example-proj/r1", "--thread")
	h.fails(nil, "", "exclude each other", "delete", "--item", id, "--thread", "--only")
	if _, ok := h.loadDesk().ByID[tell.ID]; !ok {
		t.Fatal("a refused delete took the item")
	}
	// Two events with the same ending: the short id is refused, the full
	// one works, and the short one stays refused with its twin in the bin.
	st, err := store.Open(h.desk)
	must(t, err)
	twin := tell
	twin.ID = "01AAAAAAAAAAAAAAAAAAAA" + tell.ID[22:]
	must(t, st.Append(twin))
	st.Close()
	h.fails(nil, "", "give the full id", "delete", "--item", id)
	h.ok(nil, "", "delete", "--item", strings.ToLower(tell.ID))
	h.fails(nil, "", "give the full id", "delete", "--item", id)
	if _, ok := h.loadDesk().ByID[twin.ID]; !ok {
		t.Fatal("the twin went too")
	}
}

// What hangs from an item is never taken or orphaned without a choice.
func TestDeleteItemThread(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	q := h.ok(a, "A or B?\n", "ask", "--blocked", "--title", "Which split?")
	h.fails(nil, "", "still waits for the user's answer", "delete", "--item", q)
	ans := h.ok(nil, "", "answer", q, "B")
	ans = strings.Fields(ans)[0]
	d := h.loadDesk()
	for _, e := range d.Events {
		if e.Kind == "answer" {
			ans = d.Display(e.ID)
		}
	}
	h.fails(nil, "", "is an answer", "delete", "--item", ans)
	r := h.ok(a, "Using B.\n", "tell", "--re", ans, "--title", "Split done")

	out := h.ok(nil, "", "delete", "--item", q, "--dry-run", "--force")
	has(t, out, "Would be refused", "--thread", "--only", r, "1 answer mark")
	h.fails(nil, "", "--only to leave it", "delete", "--item", q, "--force")
	h.fails(nil, "", "part of the thread of "+q, "delete", "--item", r, "--thread")
	h.ok(nil, "", "delete", "--item", q, "--only", "--force")
	has(t, h.ok(nil, "", "show", "--all", "example-proj"), "Split done")
	h.ok(nil, "", "bin", "restore", q)
	out = h.ok(nil, "", "delete", "--item", q, "--thread", "--force")
	has(t, out, "Deleted 2 items", "Which split?", "Split done")
	if len(h.loadDesk().Questions) != 0 {
		t.Fatal("the question is still there")
	}
	has(t, h.ok(nil, "", "bin"), "2 items (thread)")
}

// A task's steps count as hanging from it.
func TestDeleteTaskWithSteps(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	w := strings.Fields(h.ok(a, "", "task", "add", "--title", "Rerun", "--brief", "The fix changed it."))[0]
	s := strings.Fields(h.ok(a, "", "task", "add", "--title", "Seed 1", "--parent", w))[0]
	s2 := strings.Fields(h.ok(a, "", "task", "add", "--title", "Seed 2", "--parent", w))[0]
	h.ok(a, "", "task", "start", s)
	h.fails(nil, "", "2 replies or steps hang", "delete", "--item", w)
	h.ok(nil, "", "delete", "--item", s2)
	h.fails(nil, "", "is being worked on", "delete", "--item", w, "--thread")
	out := h.ok(a, "", "delete", "--item", w, "--thread")
	has(t, out, "Deleted 2 items", "Rerun", "Seed 1", "1 taskstate mark")
	h.ok(a, "", "bin", "restore", w)
	h.ok(nil, "", "delete", "--item", w, "--only")
	d := h.loadDesk()
	for _, x := range d.Tasks(desk.Filter{}) {
		if x.ParentID != "" {
			t.Fatalf("a step names a parent that is gone: %+v", x)
		}
	}
}

// Deleting the current version of a deliverable says which one comes back,
// and its attachment waits in the bin and goes with a purge.
func TestDeleteDeliverable(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	file := filepath.Join(t.TempDir(), "app.txt")
	must(t, os.WriteFile(file, []byte("build 2"), 0o600))
	old := h.ok(a, "one\n", "deliverable", "--title", "App 1", "--key", "app", "--url", "https://example.com/1")
	cur := h.ok(a, "two\n", "deliverable", "--title", "App 2", "--key", "app", "--attach", file, "--caption", "The build")
	d := h.loadDesk()
	e, err := d.Resolve(cur)
	must(t, err)
	stored := filepath.Join(media.Dir(h.desk), media.Of(e)[0].File())

	h.fails(nil, "", old+` "App 1" is an older version`, "delete", "--item", cur)
	out := h.ok(nil, "", "delete", "--item", cur, "--force")
	has(t, out, "1 attachment")
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("the bin lost the attachment: %v", err)
	}
	h.ok(nil, "", "bin", "restore", cur)
	h.ok(nil, "", "delete", "--item", old, cur)
	h.ok(nil, "", "bin", "purge", cur)
	if evs := h.eventsAt("deliverable", "example-proj/r1/coord"); len(evs) != 0 {
		t.Fatalf("left: %+v", evs)
	}
}

// An agent deletes items at roles it holds, never the user's words, and
// restores only its own deletes. A dry run tells it so.
func TestDeleteItemsByAgent(t *testing.T) {
	h := newHarness(t)
	a, b := h.as(sessA), h.as(sessB)
	h.ok(a, "", "join", "r1/coord")
	h.ok(b, "", "join", "r2/coord")
	mine := h.ok(a, "x\n", "tell", "--title", "Mine")
	theirs := h.ok(b, "x\n", "tell", "--title", "Theirs")
	h.fails(a, "", "only items at a role it holds", "delete", "--item", mine, theirs, "--force")
	has(t, h.ok(a, "", "delete", "--item", theirs, "--dry-run"), `"Theirs"`, "Would be refused", "Ask the user")
	msg := strings.Fields(h.ok(nil, "", "reply", mine, "and seed 4?"))[0]
	h.fails(a, "", "what the user wrote", "delete", "--item", mine, "--thread", "--force")
	h.fails(nil, "", "has not reached its agent yet", "delete", "--item", msg)
	h.ok(nil, "", "delete", "--item", msg, "--force")
	h.fails(a, "", "only what it deleted itself", "bin", "restore", msg)
	h.ok(a, "", "delete", "--item", mine)
	h.fails(a, "", "only the user erases", "bin", "purge", mine)
	h.ok(a, "", "bin", "restore", mine)

	// An item that went with a path is not restored on its own.
	h.ok(nil, "", "delete", "example-proj/r2", "--force")
	h.fails(nil, "", "went with the delete of example-proj/r2", "bin", "restore", theirs)
}

// Many items at once need --force.
func TestDeleteManyItems(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	args := []string{"delete", "--item"}
	for i := 0; i <= manyItems; i++ {
		args = append(args, h.ok(a, "x\n", "tell", "--title", "N"))
	}
	h.fails(nil, "", "this takes 21 items", args...)
	h.ok(nil, "", append(args, "--force")...)
}

// The Bin page gets a name for each delete.
func TestBinItemsJSON(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	id := h.ok(a, "x\n", "tell", "--title", "Mine")
	h.ok(nil, "", "delete", "--item", id)
	var got []binEntry
	must(t, json.Unmarshal([]byte(h.ok(nil, "", "bin", "--format", "json")), &got))
	if len(got) != 1 || got[0].Name != id+` "Mine"` || len(got[0].Items) != 1 || got[0].Target != "" {
		t.Fatalf("bin json: %+v", got)
	}
}

// Item deletes and restores reach the other desk through the sync. A reply
// it wrote before it heard of a thread's delete goes to the bin with it, on
// both; a purge there leaves nothing for a rebuilt desk to bring back.
func TestDeleteItemsSync(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host = filepath.Join(t.TempDir(), "desk-b"), "host-b"
	hd := http.Handler(nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hd.ServeHTTP(w, r) }))
	defer ts.Close()
	writeSyncConfig(t, h, "[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\n"+
		"host-a = \""+ts.URL+"/\"\nhost-b = \"http://127.0.0.1:9/\"\n")
	_, hd = testServer(t, h)
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")
	sync := func() { t.Helper(); hb.ok(nil, "", "sync", "now") }
	same := func(when string) {
		t.Helper()
		if x, y := h.ok(nil, "", "export"), hb.ok(nil, "", "export"); x != y {
			t.Fatalf("desks differ %s:\n%s\n---\n%s", when, x, y)
		}
	}
	gone := func(when string, titles ...string) {
		t.Helper()
		for _, x := range []*harness{h, &hb} {
			out := x.ok(nil, "", "show", "--all")
			for _, title := range titles {
				if strings.Contains(out, title) {
					t.Fatalf("%s: %q is on %s: %s", when, title, x.host, out)
				}
			}
		}
	}

	b := hb.as(sessB)
	hb.ok(b, "", "join", "far/coord")
	one := hb.ok(b, "x\n", "tell", "--title", "Seed 1")
	hb.ok(b, "x\n", "tell", "--title", "Seed 2")
	two := strings.Fields(hb.ok(b, "", "task", "add", "--title", "Seed 3", "--brief", "Run it."))[0]
	sync()

	h.ok(nil, "", "delete", "--item", one)
	sync()
	same("after a delete")
	gone("after a delete", "Seed 1")
	has(t, hb.ok(nil, "", "show", "--all"), "Seed 2", "Seed 3")
	hb.ok(nil, "", "bin", "restore", one)
	sync()
	same("after a restore")
	has(t, h.ok(nil, "", "show", "--all"), "Seed 1")

	// host-b's reply is older than the delete host-a makes without it.
	hb.ok(b, "late\n", "tell", "--re", two, "--title", "Late response")
	h.now = h.now.Add(time.Minute)
	h.ok(nil, "", "delete", "--item", two, "--thread")
	hb.now = h.now
	sync()
	sync()
	same("after a thread's delete")
	gone("after a thread's delete", "Seed 3", "Late response")
	h.ok(nil, "", "bin", "purge", two)
	sync()
	same("after a purge")
	st, err := store.Open(hb.desk)
	must(t, err)
	held, err := st.BinEvents("")
	must(t, err)
	st.Close()
	if len(held) != 0 {
		t.Fatalf("host-b still holds %v", held)
	}
}
