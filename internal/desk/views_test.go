package desk

import (
	"slices"
	"testing"
	"time"

	"github.com/NightMachinery/agent-desk/internal/ids"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// Load works out slots and unread from the loaded events instead of asking
// the slot_current and unread views; it must agree with them exactly, edge
// cases included.
func TestLoadMatchesViews(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var evs []store.Event
	add := func(kind, path, ref, meta string) string {
		at := base.Add(time.Duration(len(evs)) * time.Second)
		e := store.Event{ID: ids.New(at), TS: at.Format(time.RFC3339), Host: "h", Kind: kind, Path: path, Ref: ref, Body: kind + " " + path, Meta: []byte(meta)}
		evs = append(evs, e)
		return e.ID
	}
	read := func(ref, meta string) { add("read", "p/coord", ref, meta) }

	add("tell", "p/coord", "", `{}`) // unread
	read(add("tell", "p/coord", "", `{}`), `{}`)
	t3 := add("tell", "p/coord", "", `{}`)
	read(t3, `{}`)
	read(t3, `{"cancel":true}`) // read, then marked unread again
	for _, c := range []string{`false`, `0`, `0.0`, `1`, `"0"`, `null`, `"yes"`} {
		read(add("tell", "p/coord", "", `{}`), `{"cancel":`+c+`}`)
	}
	add("done", "p/coord", "", `{}`)
	add("deliverable", "p/coord", "", `{"key":"k"}`) // superseded by the next
	add("deliverable", "p/coord", "", `{"key":"k"}`)
	add("deliverable", "q/coord", "", `{"key":"k"}`) // another project's key
	add("deliverable", "p/coord", "", `{}`)
	add("ask", "p/coord", "", `{}`)
	add("set", "p/coord/next", "", `{}`)
	add("set", "p/coord/next", "", `{}`) // the current one
	add("set", "p/coord/status", "", `{}`)
	add("set", "p/coord/STATUS", "", `{}`)
	add("set", "p/coord/statusx", "", `{}`)
	add("set", "q/coord/note", "", `{"audience":"agents"}`)
	add("set", "q/coord/esc", "", `{"\u0061udience":"agents"}`)
	add("set", "q/coord/num", "", `{"audience":5}`)
	add("set", "r/coord/gone", "", `{}`)
	add("clear", "r/coord/gone", "", `{}`)
	add("set", "u/coord/file", "", `{}`)
	add("link", "u/coord/file", "", `{}`)
	read(add("set", "v/coord/read", "", `{}`), `{}`)
	if err := st.Append(evs...); err != nil {
		t.Fatal(err)
	}

	d, err := Load(st, "h", base)
	if err != nil {
		t.Fatal(err)
	}
	viewUnread, err := st.QueryIDs("unread", "")
	if err != nil {
		t.Fatal(err)
	}
	var want, got []string
	for _, id := range viewUnread {
		if e := d.ByID[id]; e.Kind != "deliverable" || d.SupersededBy(e) == "" {
			want = append(want, id)
		}
	}
	for id := range d.unread {
		got = append(got, id)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("unread:\n got  %v\n view %v", names(d, got), names(d, want))
	}
	if len(want) < 8 {
		t.Errorf("only %d unread: the fixture no longer covers the cases", len(want))
	}

	viewSlots, err := st.QueryIDs("slot_current", "kind != 'clear'")
	if err != nil {
		t.Fatal(err)
	}
	var slots []string
	for _, e := range d.slots {
		slots = append(slots, e.ID)
	}
	if !slices.Equal(slots, viewSlots) {
		t.Errorf("slots:\n got  %v\n view %v", names(d, slots), names(d, viewSlots))
	}
}

func names(d *Desk, list []string) []string {
	var out []string
	for _, id := range list {
		out = append(out, d.ByID[id].Body+" "+string(d.ByID[id].Meta))
	}
	return out
}
