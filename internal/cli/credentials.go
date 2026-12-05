package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// The Spend page's Connect dialogs: an optional key (an OpenRouter
// management key, an Alibaba Cloud AccessKey) goes from the browser to this
// server to the local agent-quotas daemon over its owner-only socket, which
// checks it with one read-only call and keeps it in the Keychain. The desk
// never stores, logs or echoes a secret; it answers with the daemon's
// status (the last four characters at most).

type credentialsResponse struct {
	Available   bool            `json:"available"`
	Message     string          `json:"message,omitempty"`
	Credentials json.RawMessage `json:"credentials,omitempty"`
}

func (s *server) apiCredentials(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	client, err := app.keeperClient()
	if err != nil {
		writeJSON(w, credentialsResponse{Message: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), spendTimeout)
	defer cancel()
	raw, err := client.Credentials(ctx)
	var api keeper.APIError
	switch {
	case err == nil:
		var doc struct {
			Credentials json.RawMessage `json:"credentials"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			writeJSON(w, credentialsResponse{Message: "agent-quotas sent an unreadable answer"})
			return
		}
		writeJSON(w, credentialsResponse{Available: true, Credentials: doc.Credentials})
	case errors.As(err, &api) && api.Status == http.StatusNotFound:
		writeJSON(w, credentialsResponse{Message: "this agent-quotas is too old to take keys; update it"})
	default:
		writeJSON(w, credentialsResponse{Message: err.Error()})
	}
}

var credentialName = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

// apiCredentialPut is POST api/credentials {name, values} to save (after
// agent-quotas' check) or {name, remove: true} to delete.
func (s *server) apiCredentialPut(w http.ResponseWriter, r *http.Request) {
	if err := s.sameOrigin(r); err != nil {
		jsonError(w, http.StatusForbidden, err.Error())
		return
	}
	var body struct {
		Name   string            `json:"name"`
		Values map[string]string `json:"values"`
		Remove bool              `json:"remove"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		// Not the decoder's message: it could quote the body.
		jsonError(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if !credentialName.MatchString(body.Name) {
		jsonError(w, http.StatusBadRequest, "bad credential name")
		return
	}
	app, _, _ := s.userApp()
	client, err := app.keeperClient()
	if err != nil {
		jsonError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 70*time.Second)
	defer cancel()
	var raw json.RawMessage
	if body.Remove {
		raw, err = client.DeleteCredential(ctx, body.Name)
	} else {
		raw, err = client.SetCredential(ctx, body.Name, body.Values)
	}
	var api keeper.APIError
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(raw)
	case errors.Is(err, keeper.ErrUnavailable):
		jsonError(w, http.StatusServiceUnavailable, err.Error())
	case errors.As(err, &api):
		code := api.Status
		if code < 400 || code > 599 {
			code = http.StatusBadGateway
		}
		jsonError(w, code, api.Message)
	default:
		jsonError(w, http.StatusBadGateway, err.Error())
	}
}
