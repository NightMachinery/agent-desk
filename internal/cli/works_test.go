package cli

import (
	"fmt"
	"net/http"
	"testing"
)

// Works on a deliverable sends its message and marks the deliverable read
// in one write; a refused message leaves it unread.
func TestReplyMarksRead(t *testing.T) {
	h := newHarness(t)
	a := h.as(sessA)
	h.ok(a, "", "join", "r1/coord")
	b := h.ok(a, "Try it.", "deliverable", "--title", "Build 1", "--url", "https://example.net/build")
	_, hd := testServer(t, h)
	unread := func() bool {
		d := h.loadDesk()
		e, err := d.Resolve(b)
		must(t, err)
		return d.Unread(e.ID)
	}
	if !unread() {
		t.Fatal("a new deliverable is read")
	}
	if code, _, _ := do(t, hd, "POST", "/api/reply", fmt.Sprintf(`{"to":"nowhere/at/all","text":"This worked.","read":%q}`, b), dashboard); code == http.StatusOK || !unread() {
		t.Fatalf("a refused message: %d, unread %v", code, unread())
	}
	key := "0123456789abcdef0123456789abcdef"
	code, body, _ := do(t, hd, "POST", "/api/reply", fmt.Sprintf(`{"to":%q,"text":"This worked.","read":%q,"send_key":%q}`, b, b, key), dashboard)
	if code != http.StatusOK || unread() || len(kinds(h, "reply")) != 1 {
		t.Fatalf("Works: %d %s, unread %v, replies %d", code, body, unread(), len(kinds(h, "reply")))
	}
	reads := len(kinds(h, "read"))
	// The same send again (a retry of the queue) writes nothing new.
	if code, _, _ := do(t, hd, "POST", "/api/reply", fmt.Sprintf(`{"to":%q,"text":"This worked.","read":%q,"send_key":%q}`, b, b, key), dashboard); code != http.StatusOK || len(kinds(h, "read")) != reads || len(kinds(h, "reply")) != 1 {
		t.Fatalf("a retried Works wrote again: %d", code)
	}
}
