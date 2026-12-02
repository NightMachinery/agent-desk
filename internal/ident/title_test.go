package ident

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A title with no letter or digit is read as none, so the agent shows by
// its short id; any other title is kept as it is.
func TestLetterlessTitle(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "agents", "Users-example")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{
		"77777777-0000-4000-8000-000000000001": "```",
		"77777777-0000-4000-8000-000000000002": " -- ... ",
		"77777777-0000-4000-8000-000000000003": "``` fix the build",
		"77777777-0000-4000-8000-000000000004": "42",
		"77777777-0000-4000-8000-000000000005": "Übersetzung",
	}
	want := map[string]string{
		"77777777-0000-4000-8000-000000000001": "",
		"77777777-0000-4000-8000-000000000002": "",
		"77777777-0000-4000-8000-000000000003": "``` fix the build",
		"77777777-0000-4000-8000-000000000004": "42",
		"77777777-0000-4000-8000-000000000005": "Übersetzung",
	}
	for id, title := range titles {
		b, _ := json.Marshal(map[string]string{"id": id, "title": title})
		if err := os.WriteFile(filepath.Join(dir, id+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]string{}
	for _, r := range PaseoRecords(home) {
		got[r.ID] = r.Title
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("PaseoRecords %s: title %q, want %q", id, got[id], w)
		}
		if r, ok := PaseoRecord(home, id); !ok || r.Title != w {
			t.Errorf("PaseoRecord %s: title %q, want %q", id, r.Title, w)
		}
	}
}
