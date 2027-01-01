package reserve

import (
	"testing"
	"time"
)

var now = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func TestParse(t *testing.T) {
	set, err := Parse("codex:cis, claude:work=15 claude:work/weekly=20,codex:fm/5h=5")
	if err != nil {
		t.Fatal(err)
	}
	on := func(id, window string) float64 {
		e, _ := set.For(id, "mb2", "", window, now)
		return e.Pct
	}
	for _, c := range []struct {
		id, window string
		pct        float64
	}{
		{"codex:cis", "5h", Default}, {"claude:work", "5h", 15}, {"claude:work", "weekly", 20},
		{"codex:fm", "5h", 5}, {"codex:fm", "weekly", 0}, {"codex:x", "5h", 0},
	} {
		if p := on(c.id, c.window); p != c.pct {
			t.Errorf("%s %s: %v, want %v", c.id, c.window, p, c.pct)
		}
	}
	if got := Format(set); got != "claude:work/weekly=20, claude:work=15, codex:cis=10, codex:fm/5h=5" {
		t.Errorf("format %q", got)
	}
	for _, bad := range []string{"cis", "codex:cis=60", "codex:cis=x", "codex:cis=NaN", "codex:cis=-1", ":x=5", "codex:cis@=5",
		"codex:cis@vps.=5", "codex:cis@vps.Bot=5", "codex:cis/=5", "codex:cis@vps.bot=100", "codex:cis=5~soon"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if s, err := Parse("off"); err != nil || len(s) != 0 || Format(s) != "off" {
		t.Errorf("off: %v %v", s, err)
	}
}

func TestTheMostSpecificEntryCounts(t *testing.T) {
	set, err := Parse("codex:all=20 codex:all/5h=10 codex:plus=35 codex:plus@scion=30 codex:all@vps=40 " +
		"codex:plus@vps.bot=0~2026-12-26T13:00Z codex:all@vps.mac/weekly=60")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Parse(Format(set)); err != nil || Format(again) != Format(set) {
		t.Errorf("does not survive writing: %q %v", Format(set), err)
	}
	for _, c := range []struct {
		id, machine, app, window string
		at                       time.Time
		pct                      float64
	}{
		{"codex:cis", "mb2", "", "weekly", now, 20},
		{"codex:cis", "mb2", "", "5h", now, 10},
		{"codex:plus", "mb2", "", "5h", now, 35}, // the account beats a window of all
		{"codex:plus", "scion", "", "5h", now, 30},
		{"codex:plus", "vps", "relay", "5h", now, 40}, // the machine beats the account
		{"codex:plus", "vps", "bot", "5h", now, 0},
		{"codex:plus", "vps", "bot", "5h", now.Add(time.Hour), 40}, // it ended
		{"codex:cis", "vps", "mac", "weekly", now, 60},
		{"codex:cis", "vps", "mac", "5h", now, 40},
		{"claude:work", "vps", "mac", "5h", now, 0},
	} {
		if e, _ := set.For(c.id, c.machine, c.app, c.window, c.at); e.Pct != c.pct {
			t.Errorf("%+v: got %v from %s", c, e.Pct, e.Name())
		}
	}
}

// Agents lists what For picks for a machine's own agents, in the order that
// makes the first match the one that counts.
func TestAgentsIsForInOrder(t *testing.T) {
	set, err := Parse("codex:all=20 codex:all/5h=10 codex:plus=35 codex:plus@scion=30 codex:all@mb2/weekly=40 " +
		"codex:plus@mb2.bot=0 codex:plus/weekly=3~2026-12-26T13:00Z codex:cis=50~2026-12-26T11:00Z")
	if err != nil {
		t.Fatal(err)
	}
	for _, machine := range []string{"mb2", "scion"} {
		list := set.Agents(machine, now)
		for _, id := range []string{"codex:cis", "codex:plus", "claude:work"} {
			for _, window := range []string{"5h", "weekly"} {
				want, _ := set.For(id, machine, "", window, now)
				var got Entry
				for _, e := range list {
					if (e.ID == id || e.ID == "codex:all" && id != "claude:work") && (e.Window == "" || e.Window == window) {
						got = e
						break
					}
				}
				if got != want {
					t.Errorf("%s %s on %s: first match %s, want %s", id, window, machine, got, want)
				}
			}
		}
	}
}
