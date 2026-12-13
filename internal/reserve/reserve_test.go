package reserve

import "testing"

func TestParse(t *testing.T) {
	specs, err := Parse("codex:cis, claude:work=15 claude:work/weekly=20,codex:fm/5h=5")
	if err != nil {
		t.Fatal(err)
	}
	if p := specs["codex:cis"].Pct("5h"); p != Default {
		t.Errorf("cis 5h %v", p)
	}
	if w := specs["claude:work"]; w.Pct("5h") != 15 || w.Pct("weekly") != 20 {
		t.Errorf("work %+v", w)
	}
	if f := specs["codex:fm"]; f.Pct("5h") != 5 || f.Pct("weekly") != 0 {
		t.Errorf("fm %+v", f)
	}
	if got := Format(specs); got != "claude:work=15, claude:work/weekly=20, codex:cis=10, codex:fm/5h=5" {
		t.Errorf("format %q", got)
	}
	for _, bad := range []string{"cis", "codex:cis=60", "codex:cis=x", ":x=5"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if s, err := Parse("off"); err != nil || len(s) != 0 || Format(s) != "off" {
		t.Errorf("off: %v %v", s, err)
	}
}
