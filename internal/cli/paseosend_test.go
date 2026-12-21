package cli

import (
	"context"
	"strings"
	"testing"
)

func TestPaseoSendDefault(t *testing.T) {
	var calls []string
	reply := ""
	a := &App{Exec: func(_ context.Context, _ []byte, name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return reply, nil
	}}
	ctx := context.Background()

	reply = "{\n  \"source\": \"configured\",\n  \"path\": \"agents.defaultSendBehavior\",\n  \"set\": false\n}"
	if v, err := a.paseoSendDefault(ctx); err != nil || v != "" {
		t.Fatalf("unset: got %q, %v", v, err)
	}
	reply = `{"source":"configured","path":"agents.defaultSendBehavior","set":true,"value":"steer"}`
	if v, err := a.paseoSendDefault(ctx); err != nil || v != "steer" {
		t.Fatalf("set: got %q, %v", v, err)
	}

	calls = nil
	reply = `{"action":"saved","applied":true}`
	if _, err := a.setPaseoSendDefault(ctx, "steer"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.setPaseoSendDefault(ctx, "queue"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"paseo daemon config set agents.defaultSendBehavior steer --string",
		"paseo daemon config unset agents.defaultSendBehavior",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	reply = `{"action":"saved","applied":false}`
	if note, _ := a.setPaseoSendDefault(ctx, "steer"); !strings.Contains(note, "not running") {
		t.Fatalf("not running: %q", note)
	}
	calls = nil
	if _, err := a.setPaseoSendDefault(ctx, "interrupt"); err == nil || len(calls) != 0 {
		t.Fatalf("interrupt must be refused before paseo runs: %v, %v", err, calls)
	}
}
