package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func binEv(id, kind, path, ref string) Event {
	return Event{ID: id, TS: "2026-01-01T00:00:" + id[len(id)-2:] + "Z", Host: "h", Kind: kind, Path: path, Ref: ref, Meta: []byte(`{"x":1}`)}
}

func binAct(id, action, target, ref string) Event {
	m, _ := json.Marshal(BinMeta{Action: action, Target: target})
	return Event{ID: id, TS: "2026-01-01T00:00:" + id[len(id)-2:] + "Z", Host: "h", Kind: "bin", Path: BinPath, Ref: ref, Meta: m}
}

func openT(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func tableIDs(t *testing.T, s *Store, table string) []string {
	t.Helper()
	got, err := s.QueryIDs(table, "1=1")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func same(a []string, b ...string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A delete takes the path, the roles under it and the marks naming them,
// leaves a sibling with a longer name and a reply elsewhere, keeps rowids
// rising, and a restore brings everything back.
func TestBinDeleteRestore(t *testing.T) {
	s := openT(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Append(
		binEv("01A10", "join", "p/r/coord", ""),
		binEv("01A11", "tell", "p/r/coord", ""),
		binEv("01A12", "set", "p/r/coord/status", ""),
		binEv("01A13", "join", "p/r/coord/lead", ""),
		binEv("01A14", "join", "p/r/coord-2", ""),
		binEv("01A15", "read", "p/r/coord", "01A11"),
		binEv("01A16", "read", "_desk/x", "01A11"),       // a mark elsewhere naming it
		binEv("01A17", "tell", "p/other/coord", "01A11"), // content elsewhere answering it
	))
	top, _ := s.MaxSeq()
	must(s.Append(binAct("01A20", BinDelete, "p/r/coord", "")))
	if got := tableIDs(t, s, "events"); !same(got, "01A14", "01A17", "01A20") {
		t.Fatalf("events after delete: %v", got)
	}
	if got := tableIDs(t, s, "bin"); !same(got, "01A10", "01A11", "01A12", "01A13", "01A15", "01A16") {
		t.Fatalf("bin: %v", got)
	}
	// A write after the delete starts the role afresh; one older (from a
	// desk that had not caught up) goes to the bin.
	must(s.Append(binEv("01A30", "join", "p/r/coord", "")))
	if _, err := s.ImportEvents([]Event{binEv("01A18", "tell", "p/r/coord/lead", "")}); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01A14", "01A17", "01A20", "01A30") {
		t.Fatalf("events after late copies: %v", got)
	}
	if seq, _ := s.MaxSeq(); seq <= top+1 {
		t.Fatalf("rowids went back: %d after %d", seq, top)
	}
	entries, err := s.Bin()
	if err != nil || len(entries) != 1 || entries[0].Events != 7 || entries[0].Target != "p/r/coord" {
		t.Fatalf("bin entries: %+v %v", entries, err)
	}

	must(s.Append(binAct("01A40", BinRestore, "", "01A20")))
	if got := tableIDs(t, s, "bin"); len(got) != 0 {
		t.Fatalf("bin after restore: %v", got)
	}
	if got := tableIDs(t, s, "events"); len(got) != 12 {
		t.Fatalf("events after restore: %v", got)
	}
}

// A purge erases what the bin held, and a copy arriving afterwards, by
// sync or a merge of an old snapshot, is refused.
func TestBinPurgeRefusesLateCopies(t *testing.T) {
	s := openT(t)
	old := filepath.Join(t.TempDir(), "old.db")
	if err := s.Append(binEv("01A10", "tell", "p/r/coord", ""), binEv("01A11", "pin", "p/q/coord", "01A10")); err != nil {
		t.Fatal(err)
	}
	if err := s.Snapshot(old); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(binAct("01A20", BinDelete, "p/r", "")); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PurgeBin("2026-01-01T00:00:21Z"); err != nil || n != 2 {
		t.Fatalf("purge by age: %d %v", n, err)
	}
	if evs, _ := s.BinEvents(""); len(evs) != 0 {
		t.Fatalf("held after purge: %v", evs)
	}
	if added, err := s.Merge(old); err != nil || len(added) != 2 {
		t.Fatalf("merge: %v %v", added, err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01A20") {
		t.Fatalf("a purged event came back: %v", got)
	}
	if entries, _ := s.Bin(); len(entries) != 1 || !entries[0].Purged {
		t.Fatalf("entry: %+v", entries)
	}
	// A purge event (delete now) erases at once.
	if err := s.Append(binEv("01A30", "tell", "x/y/z", ""), binAct("01A31", BinDelete, "x/y", ""), binAct("01A32", BinPurge, "", "01A31")); err != nil {
		t.Fatal(err)
	}
	if evs, _ := s.BinEvents("01A31"); len(evs) != 0 {
		t.Fatalf("delete now kept: %v", evs)
	}
}

// Deleting a child and then its parent, restoring the child returns its
// events to the parent's bin, not to the views.
func TestBinNested(t *testing.T) {
	s := openT(t)
	if err := s.Append(binEv("01A10", "tell", "p/r/a", ""), binEv("01A11", "tell", "p/r/a/b", "")); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(binAct("01A20", BinDelete, "p/r/a/b", ""), binAct("01A21", BinDelete, "p/r/a", "")); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(binAct("01A22", BinRestore, "", "01A20")); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01A20", "01A21", "01A22") {
		t.Fatalf("events: %v", got)
	}
	if evs, _ := s.BinEvents("01A21"); len(evs) != 2 {
		t.Fatalf("parent's bin: %v", evs)
	}
	// Without the bin's permit, the table stays append-only.
	if _, err := s.DB.Exec("DELETE FROM events"); err == nil {
		t.Fatal("a plain DELETE went through")
	}
}

// A preview reports what a delete would take and changes nothing.
func TestBinPreview(t *testing.T) {
	s := openT(t)
	if err := s.Append(binEv("01A10", "tell", "p/r/a", ""), binEv("01A11", "tell", "p/r/a/b", "")); err != nil {
		t.Fatal(err)
	}
	evs, err := s.PreviewDelete(binAct("01A20", BinDelete, "p/r/a", ""))
	if err != nil || len(evs) != 2 || evs[0].Path != "p/r/a" || evs[1].Path != "p/r/a/b" {
		t.Fatalf("preview: %+v %v", evs, err)
	}
	if got := tableIDs(t, s, "events"); len(got) != 2 {
		t.Fatalf("preview changed the store: %v", got)
	}
}

func binForget(id string, ids ...string) Event {
	m := BinMeta{Action: BinForget}
	for _, x := range ids {
		m.Hashes = append(m.Hashes, HashID(x))
	}
	b, _ := json.Marshal(m)
	return Event{ID: id, TS: "2026-01-01T00:00:" + id[len(id)-2:] + "Z", Host: "h", Kind: "bin", Path: BinPath, Meta: b}
}

// A forget takes the events its hashes name and the marks naming them,
// wherever they are, and its bin event names no path; a late copy goes to
// the bin, a restore brings them back, and a purge keeps only their ids.
func TestBinForget(t *testing.T) {
	s := openT(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.Append(
		binEv("01B10", "join", "p/r/coord", ""),
		binEv("01B11", "tell", "p/r/coord", ""),
		binEv("01B12", "tell", "p/adhoc/x", ""),
		binEv("01B13", "read", "_desk/x", "01B11"), // a mark naming one
		binEv("01B14", "tell", "p/r/coord", ""),    // not named: stays
	))
	must(s.Append(binForget("01B20", "01B10", "01B11", "01B12")))
	if got := tableIDs(t, s, "events"); !same(got, "01B14", "01B20") {
		t.Fatalf("events after forget: %v", got)
	}
	if got := tableIDs(t, s, "bin"); !same(got, "01B10", "01B11", "01B12", "01B13") {
		t.Fatalf("bin: %v", got)
	}
	bin, err := s.Bin()
	must(err)
	if len(bin) != 1 || !bin[0].Forget || bin[0].Target != "" || bin[0].Events != 4 {
		t.Fatalf("bin entry %+v", bin)
	}
	// A copy from a desk that had not caught up goes to the bin too.
	must(s.Append(binEv("01B11", "tell", "p/r/coord", "")))
	if got := tableIDs(t, s, "events"); !same(got, "01B14", "01B20") {
		t.Fatalf("events after a late copy: %v", got)
	}
	must(s.Append(binAct("01B30", BinRestore, "", "01B20")))
	if got := tableIDs(t, s, "events"); !same(got, "01B10", "01B11", "01B12", "01B13", "01B14", "01B20", "01B30") {
		t.Fatalf("events after restore: %v", got)
	}
}

func TestBinForgetPurgeKeepsNoPath(t *testing.T) {
	s := openT(t)
	if err := s.Append(binEv("01C10", "tell", "p/secret-run/coord", ""), binForget("01C20", "01C10"),
		binAct("01C30", BinPurge, "", "01C20")); err != nil {
		t.Fatal(err)
	}
	var path string
	var purged int
	if err := s.DB.QueryRow("SELECT path, purged FROM bin WHERE id = '01C10'").Scan(&path, &purged); err != nil {
		t.Fatal(err)
	}
	if path != "" || purged != 1 {
		t.Fatalf("purged forget row keeps path %q (purged %d)", path, purged)
	}
	if err := s.Append(binEv("01C10", "tell", "p/secret-run/coord", "")); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01C20", "01C30") {
		t.Fatalf("a late copy came back: %v", got)
	}
}

func binItems(id string, thread bool, ids ...string) Event {
	b, _ := json.Marshal(BinMeta{Action: BinDelete, IDs: ids, Thread: thread})
	return Event{ID: id, TS: "2026-01-01T00:00:" + id[len(id)-2:] + "Z", Host: "h", Kind: "bin", Path: BinPath, Meta: b}
}

// A delete of single events takes them and the marks naming them, nothing
// else at the node or in the thread, and a restore brings them back.
func TestBinItems(t *testing.T) {
	s := openT(t)
	if err := s.Append(
		binEv("01D10", "join", "p/r/coord", ""),
		binEv("01D11", "ask", "p/r/coord", ""),
		binEv("01D12", "answer", "p/r/coord", "01D11"),
		binEv("01D13", "delivered", "p/r/coord", "01D12"), // a mark on a mark
		binEv("01D14", "tell", "p/r/coord", "01D12"),      // a response: stays
		binEv("01D15", "tell", "p/q/coord", ""),
		binEv("01D16", "read", "_desk/x", "01D15"),
		binEv("01D17", "tell", "p/r/coord", ""),
		binItems("01D20", false, "01D11", "01D15"),
	); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01D10", "01D14", "01D17", "01D20") {
		t.Fatalf("events: %v", got)
	}
	if got := tableIDs(t, s, "bin"); !same(got, "01D11", "01D12", "01D13", "01D15", "01D16") {
		t.Fatalf("bin: %v", got)
	}
	// A stale peer sends one again, and a mark on it made since.
	if _, err := s.ImportEvents([]Event{binEv("01D11", "ask", "p/r/coord", ""), binEv("01D25", "read", "p/r/coord", "01D15"),
		binEv("01D18", "tell", "p/r/coord", "01D11")}); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01D10", "01D14", "01D17", "01D18", "01D20") {
		t.Fatalf("events after late copies: %v", got)
	}
	if b, err := s.Bin(); err != nil || len(b) != 1 || b[0].Target != "" || !same(b[0].IDs, "01D11", "01D15") || b[0].Events != 6 {
		t.Fatalf("entry: %+v %v", b, err)
	}
	if err := s.Append(binAct("01D30", BinRestore, "", "01D20")); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); len(got) != 12 {
		t.Fatalf("events after restore: %v", got)
	}
}

// A thread's delete also takes what an older reply, response or step from a
// late peer hangs on it, not what was written after it, and a purge refuses
// every copy.
func TestBinItemsThread(t *testing.T) {
	s := openT(t)
	step := func(id, parent string) Event {
		e := binEv(id, "task", "p/r/coord", "")
		e.Meta = []byte(`{"parent":"` + parent + `"}`)
		return e
	}
	evs := []Event{
		binEv("01E10", "task", "p/r/coord", ""),
		binEv("01E11", "reply", "p/r/coord", "01E10"),
		binEv("01E12", "tell", "p/r/coord", "01E11"),
		step("01E13", "01E10"),
	}
	if err := s.Append(append(append([]Event{}, evs...), binItems("01E20", true, "01E10"))...); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01E20") {
		t.Fatalf("events: %v", got)
	}
	if _, err := s.ImportEvents([]Event{binEv("01E14", "tell", "p/r/coord", "01E12"), step("01E15", "01E13"), binEv("01E25", "tell", "p/r/coord", "01E12")}); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01E20", "01E25") {
		t.Fatalf("events after late ones: %v", got)
	}
	if err := s.Append(binAct("01E30", BinPurge, "", "01E20")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportEvents(evs); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01E20", "01E25", "01E30") {
		t.Fatalf("erased events came back: %v", got)
	}
	if held, _ := s.BinEvents(""); len(held) != 0 {
		t.Fatalf("held after a purge: %v", held)
	}
	if b, _ := s.BinnedLike("e12"); len(b) != 1 || b[0].Kind != "tell" || b[0].Ref != "01E20" {
		t.Fatalf("binned: %+v", b)
	}
}

// A desk whose older version took an item delete in without acting on it
// carries it out at its next write. A delete naming bin events takes none.
func TestBinItemsCatchUp(t *testing.T) {
	s := openT(t)
	if err := s.Append(binEv("01F10", "tell", "p/r/coord", ""), binEv("01F11", "read", "p/r/coord", "01F10")); err != nil {
		t.Fatal(err)
	}
	del := binItems("01F20", false, "01F10", "01F20")
	if _, err := s.DB.Exec("INSERT INTO events (id, ts, host, kind, path, meta) VALUES (?, ?, 'h', 'bin', ?, ?)", del.ID, del.TS, BinPath, string(del.Meta)); err != nil {
		t.Fatal(err)
	}
	if err := s.Append(binEv("01F30", "tell", "p/r/coord", "")); err != nil {
		t.Fatal(err)
	}
	if got := tableIDs(t, s, "events"); !same(got, "01F20", "01F30") {
		t.Fatalf("events: %v", got)
	}
}
