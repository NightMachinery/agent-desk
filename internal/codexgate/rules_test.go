package codexgate

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPlanBecomesTheGatesDocument(t *testing.T) {
	p := plan(t, "vps", "mac: plus wait; bot: cis, fm strict; idle: paused;",
		"codex:plus=35, codex:all/5h=20, codex:plus@vps.mac/5h=0~2026-12-01T11:00Z, codex:fm@scion=50 claude:all=40")
	b, _ := json.Marshal(p.Rules(t0))
	want := `{"revision":0,"paused":false,"programs":{` +
		`"bot":{"paused":false,"when_spent":"move","accounts":[{"name":"cis","weekly":100,"short":80},{"name":"fm","weekly":100,"short":80}],"strict":true},` +
		`"idle":{"paused":true,"when_spent":"move","accounts":[]},` +
		`"mac":{"paused":false,"when_spent":"wait","accounts":[{"name":"plus","weekly":65,"short":100}]}}}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
	if got := strings.Join(p.Accounts(), " "); got != "cis fm plus" {
		t.Errorf("accounts: %s", got)
	}
	// An entry that ends changes the rules by itself.
	if later := t0.Add(time.Hour); p.Rules(later).Programs["mac"].Accounts[0].Short != 65 || p.Digest(later) == p.Digest(t0) {
		t.Errorf("after the end: %+v", p.Rules(later).Programs["mac"])
	}
	q := plan(t, "vps paused", "mac: plus wait", "")
	if !q.Rules(t0).Paused || q.Digest(t0) == p.Digest(t0) {
		t.Error("the pause is not in the rules")
	}
}

func TestBadSettingsAreRefused(t *testing.T) {
	for _, v := range []string{"-oProxyCommand=x", "vps pause", "vps paused now", "off paused", "a;b"} {
		if _, err := ParseWhere(v); err == nil {
			t.Errorf("codex.gate took %q", v)
		}
	}
	for _, v := range []string{"mac plus", "Mac: plus", "mac: plus; mac: cis", "mac: plus plus", "mac: ../x", ": plus"} {
		if _, err := ParsePrograms(v); err == nil {
			t.Errorf("codex.programs took %q", v)
		}
	}
	for _, v := range []string{"", "off"} {
		if p, err := ParsePlan(v, v, nil); err != nil || p.Where.Host != "" || len(p.Programs) != 0 {
			t.Errorf("%q: %+v %v", v, p, err)
		}
	}
}
