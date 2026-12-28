package cli

import (
	"encoding/json"
	"strconv"
	"testing"
)

// In a role, the view counts what is open outside it: what n would go to
// from Everything.
func TestViewCountsOpenElsewhere(t *testing.T) {
	h := newHarness(t)
	a, b := h.as(sessA), h.as(sessB)
	h.ok(a, "", "join", "r1/coord")
	h.ok(b, "", "join", "r2/coord")
	h.ok(a, "x", "ask", "--blocked", "--title", "Here")
	q := h.ok(b, "x", "ask", "--blocked", "--title", "There")
	n := h.ok(b, "x", "tell", "--title", "Notice")
	h.ok(b, "x", "deliverable", "--title", "Site", "--url", "https://example.com")
	h.ok(b, "text", "set", "status") // a status is no item n goes to
	_, hd := testServer(t, h)
	want := func(path string, n int) {
		t.Helper()
		_, raw, _ := do(t, hd, "GET", "/api/view"+path, "", nil)
		var v struct{ Elsewhere int }
		must(t, json.Unmarshal([]byte(raw), &v))
		if v.Elsewhere != n {
			t.Errorf("%s: elsewhere %s, want %s", path, strconv.Itoa(v.Elsewhere), strconv.Itoa(n))
		}
	}
	want("", 0)
	want("?path=example-proj", 0)
	want("?path=example-proj/r1/coord", 3)
	want("?path=example-proj/r2", 1)
	want("?session="+sessA, 3)
	h.ok(nil, "", "read", n)
	h.ok(nil, "", "read", q) // dismisses it
	want("?path=example-proj/r1/coord", 1)
}
