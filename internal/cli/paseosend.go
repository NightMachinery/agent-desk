package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// paseoSendKey is the Paseo daemon setting for what a message one agent
// sends another does to a busy recipient when the sender names no
// behaviour: queue (Paseo's default when unset), steer or interrupt. The
// desk's deliver.behavior covers only what the desk delivers; the Settings
// page shows this one beside it, for this machine's Paseo. It is changed
// through `paseo daemon config`, which saves config.json and reloads the
// running daemon.
const paseoSendKey = "agents.defaultSendBehavior"

// paseoSendDefault reads paseoSendKey: its value, "" when unset.
func (a *App) paseoSendDefault(ctx context.Context) (string, error) {
	out, err := a.runExt(ctx, nil, "paseo", "daemon", "config", "get", paseoSendKey)
	if err != nil {
		return "", fmt.Errorf("paseo daemon config get: %v: %s", err, out)
	}
	var got struct {
		Set   bool `json:"set"`
		Value any  `json:"value"`
	}
	if i := strings.IndexByte(out, '{'); i >= 0 {
		out = out[i:]
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		return "", fmt.Errorf("paseo daemon config get: unreadable output: %s", out)
	}
	if !got.Set {
		return "", nil
	}
	s, _ := got.Value.(string)
	return s, nil
}

// setPaseoSendDefault sets paseoSendKey to steer, or unsets it for queue
// (Paseo's own default). interrupt is refused, as for deliver.behavior: it
// cancels the recipient's work in progress.
func (a *App) setPaseoSendDefault(ctx context.Context, value string) (string, error) {
	var args []string
	switch value {
	case "queue":
		args = []string{"daemon", "config", "unset", paseoSendKey}
	case "steer":
		args = []string{"daemon", "config", "set", paseoSendKey, value, "--string"}
	default:
		return "", fmt.Errorf("messages from other agents are steer or queue, not %q", value)
	}
	out, err := a.runExt(ctx, nil, "paseo", args...)
	if err != nil {
		return "", fmt.Errorf("paseo %s: %v: %s", strings.Join(args, " "), err, out)
	}
	if strings.Contains(out, `"applied": false`) || strings.Contains(out, `"applied":false`) {
		return "Saved; Paseo is not running, so it applies when it starts.", nil
	}
	return "Saved; Paseo applies it now.", nil
}

// apiPaseoSend is GET api/paseo-send: paseoSendKey on this machine.
func (s *server) apiPaseoSend(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	v, err := app.paseoSendDefault(ctx)
	out := map[string]any{"value": v, "host": app.Host}
	if v == "" {
		out["value"] = "queue"
		out["unset"] = true
	}
	if err != nil {
		out["error"] = err.Error()
	}
	writeJSON(w, out)
}

// apiPaseoSendPut is POST api/paseo-send {value}: steer or queue.
func (s *server) apiPaseoSendPut(app *App, body request) (any, error) {
	if body.Value == nil {
		return nil, fmt.Errorf("value is steer or queue")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	note, err := app.setPaseoSendDefault(ctx, *body.Value)
	if err != nil {
		return nil, err
	}
	return map[string]any{"note": note}, nil
}
