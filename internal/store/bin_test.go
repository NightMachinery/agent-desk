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
	n, paths, err := s.PreviewDelete(binAct("01A20", BinDelete, "p/r/a", ""))
	if err != nil || n != 2 || !same(paths, "p/r/a", "p/r/a/b") {
		t.Fatalf("preview: %d %v %v", n, paths, err)
	}
	if got := tableIDs(t, s, "events"); len(got) != 2 {
		t.Fatalf("preview changed the store: %v", got)
	}
}
