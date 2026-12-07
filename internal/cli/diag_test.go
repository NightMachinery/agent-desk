package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagRecordsTaps(t *testing.T) {
	h := newHarness(t)
	s, hd := testServer(t, h)
	body := `{"build":"abc","ua":"phone","page":"#/?item=q-1","events":[{"t":1,"type":"pointerdown","el":"button[send] \"Answer\""},{"t":2,"type":"send","outcome":"sent"}]}`
	if code, _, _ := do(t, hd, "POST", "/api/diag", body, nil); code != 403 {
		t.Fatalf("no header: %d", code)
	}
	code, out, _ := do(t, hd, "POST", "/api/diag", body, dashboard)
	if code != 200 || !strings.Contains(out, `"recorded":2`) {
		t.Fatalf("diag: %d %s", code, out)
	}
	b, err := os.ReadFile(filepath.Join(s.a.Home, "diag", "taps.jsonl"))
	if err != nil || strings.Count(string(b), "\n") != 2 || !strings.Contains(string(b), `"outcome":"sent"`) || !strings.Contains(string(b), `"build":"abc"`) {
		t.Fatalf("file: %v\n%s", err, b)
	}
}
