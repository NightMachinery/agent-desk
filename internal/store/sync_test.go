package store

import "testing"

// Sync reads by insertion order, and an event imported late with an old id
// still comes after the ones inserted before it.
func TestEventsAfterInsertionOrder(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	e := func(id string) Event {
		return Event{ID: id, TS: "2026-01-01T00:00:00Z", Host: "h", Path: "p/r/c", Kind: "tell", Meta: []byte("{}")}
	}
	if err := s.Append(e("01H000000000000000000000B2")); err != nil {
		t.Fatal(err)
	}
	first, err := s.MaxSeq()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportEvents([]Event{e("01H000000000000000000000A1"), e("01H000000000000000000000B2")}); err != nil {
		t.Fatal(err)
	}
	got, last, err := s.EventsAfter(first, 10)
	if err != nil || len(got) != 1 || got[0].ID != "01H000000000000000000000A1" || last <= first {
		t.Fatalf("after %d: %v %d %v", first, got, last, err)
	}
	if got, again, _ := s.EventsAfter(last, 10); len(got) != 0 || again != last {
		t.Fatalf("past the end: %v %d", got, again)
	}
}

// A peer's cursors hold only for the desk they were read from.
func TestPeerCursorsFollowTheDesk(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if reset, err := s.AdoptPeerDesk("b", "d1"); err != nil || reset {
		t.Fatalf("first desk: %v %v", reset, err)
	}
	if err := s.SetPeerCursor("b", "pulled", 7, "d1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPeerCursor("b", "pushed", 9, "stale"); err != nil {
		t.Fatal(err)
	}
	p, _ := s.PeerState("b")
	if p.Pulled != 7 || p.Pushed != 0 {
		t.Fatalf("cursors: %+v", p)
	}
	if reset, err := s.AdoptPeerDesk("b", "d2"); err != nil || !reset {
		t.Fatalf("new desk: %v %v", reset, err)
	}
	if p, _ := s.PeerState("b"); p.Pulled != 0 || p.Desk != "d2" {
		t.Fatalf("after a new desk: %+v", p)
	}
	if changed, _ := s.MetaSwap("kinds", "x"); changed {
		t.Fatal("a first stamp counts as a change")
	}
	if changed, _ := s.MetaSwap("kinds", "y"); !changed {
		t.Fatal("a new stamp is not a change")
	}
}
