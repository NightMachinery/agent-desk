package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/NightMachinery/agent-desk/internal/keeper"
)

// The Spend page's Connect dialogs: an optional key (an OpenRouter
// management key, an Alibaba Cloud AccessKey) is kept in one place, the
// hub desk's agent-quotas (its Keychain), whichever desk the dialog is
// opened on. On the hub, or on a desk without a hub, the key goes from the
// browser to this server to the local agent-quotas over its owner-only
// socket. On any other desk this server forwards it to the hub in a direct
// request, authenticated with the sync token (POST /api/sync/credentials),
// and the hub hands it to its agent-quotas. If the hub cannot be reached,
// nothing is saved: never this machine's Keychain instead.
//
// agent-quotas checks the key with one read-only call before storing it.
// A secret never becomes an event (the event store is append-only and
// replicated to every machine), and no desk stores, logs or echoes one; the
// answers carry the last four characters at most.

// credentialsResponse is GET api/credentials. Host is the desk whose
// agent-quotas keeps the keys (the hub, or this one).
type credentialsResponse struct {
	Available   bool            `json:"available"`
	Message     string          `json:"message,omitempty"`
	Host        string          `json:"host"`
	Credentials json.RawMessage `json:"credentials,omitempty"`
}

// credentialRequest is POST api/credentials, and what a desk forwards to
// the hub: {name, values} to save (after agent-quotas' check) or
// {name, remove: true} to delete.
type credentialRequest struct {
	Name   string            `json:"name"`
	Values map[string]string `json:"values,omitempty"`
	Remove bool              `json:"remove,omitempty"`
}

// credentialAnswer is what POST /api/sync/credentials answers, always with
// HTTP 200 once the peer is trusted: Status is the status the dashboard
// should see, and Result agent-quotas' answer or Error its refusal.
type credentialAnswer struct {
	Status int             `json:"status"`
	Error  string          `json:"error,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Host   string          `json:"host"`
}

var credentialName = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

const credentialWait = 70 * time.Second

// credentialsHub is where the keys live: nil for this desk (it is the hub,
// or it syncs in peers mode or not at all), else the hub's sync target.
// host names that desk.
func (a *App) credentialsHub() (target *syncTarget, host string, err error) {
	c, err := a.config()
	if err != nil {
		return nil, a.Host, err
	}
	if len(c.Sync.Peers) == 0 || !c.Sync.HubMode() || c.Sync.Hub == "" || c.Sync.Hub == a.Host {
		return nil, a.Host, nil
	}
	u, ok := c.Sync.Peers[c.Sync.Hub]
	if !ok || u == "" {
		return nil, c.Sync.Hub, fmt.Errorf("keys are kept on the hub, %s, but this desk has no address for it in [sync.peers]: nothing was saved", c.Sync.Hub)
	}
	return &syncTarget{Host: c.Sync.Hub, URL: u}, c.Sync.Hub, nil
}

// localCredentials lists this desk's agent-quotas keys.
func (a *App) localCredentials(ctx context.Context) credentialsResponse {
	out := credentialsResponse{Host: a.Host}
	client, err := a.keeperClient()
	if err != nil {
		out.Message = err.Error()
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, spendTimeout)
	defer cancel()
	raw, err := client.Credentials(ctx)
	var api keeper.APIError
	switch {
	case err == nil:
		var doc struct {
			Credentials json.RawMessage `json:"credentials"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			out.Message = "agent-quotas sent an unreadable answer"
			return out
		}
		out.Available, out.Credentials = true, doc.Credentials
	case errors.As(err, &api) && api.Status == http.StatusNotFound:
		out.Message = "this agent-quotas is too old to take keys; update it"
	default:
		out.Message = err.Error()
	}
	return out
}

// localCredentialPut hands a request to this desk's agent-quotas.
func (a *App) localCredentialPut(ctx context.Context, req credentialRequest) credentialAnswer {
	out := credentialAnswer{Host: a.Host}
	client, err := a.keeperClient()
	if err != nil {
		out.Status, out.Error = http.StatusServiceUnavailable, err.Error()
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, credentialWait)
	defer cancel()
	var raw json.RawMessage
	if req.Remove {
		raw, err = client.DeleteCredential(ctx, req.Name)
	} else {
		raw, err = client.SetCredential(ctx, req.Name, req.Values)
	}
	var api keeper.APIError
	switch {
	case err == nil:
		out.Status, out.Result = http.StatusOK, raw
	case errors.Is(err, keeper.ErrUnavailable):
		out.Status, out.Error = http.StatusServiceUnavailable, err.Error()
	case errors.As(err, &api):
		out.Status, out.Error = api.Status, api.Message
		if out.Status < 400 || out.Status > 599 {
			out.Status = http.StatusBadGateway
		}
	default:
		out.Status, out.Error = http.StatusBadGateway, err.Error()
	}
	return out
}

// askHub sends a credentials request to the hub desk: GET when req is nil.
func (a *App) askHub(ctx context.Context, t syncTarget, req *credentialRequest, out any) error {
	token, err := a.syncToken()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, credentialWait+10*time.Second)
	defer cancel()
	if req == nil {
		return a.syncPeerFor(t, token).do(ctx, "GET", "/api/sync/credentials", nil, nil, "", out)
	}
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	return a.syncPeerFor(t, token).do(ctx, "POST", "/api/sync/credentials", nil, bytes.NewReader(b), "application/json", out)
}

// apiCredentials: GET api/credentials, the keys as the hub (or this desk)
// has them.
func (s *server) apiCredentials(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	hub, host, err := app.credentialsHub()
	switch {
	case err != nil:
		writeJSON(w, credentialsResponse{Host: host, Message: err.Error()})
	case hub == nil:
		writeJSON(w, app.localCredentials(r.Context()))
	default:
		var out credentialsResponse
		if err := app.askHub(r.Context(), *hub, nil, &out); err != nil {
			writeJSON(w, credentialsResponse{Host: host,
				Message: fmt.Sprintf("Keys are kept on the hub, %s, which cannot be reached now (%s)", host, hubReason(err))})
			return
		}
		out.Host = host
		writeJSON(w, out)
	}
}

// apiCredentialPut: POST api/credentials from the dashboard.
func (s *server) apiCredentialPut(w http.ResponseWriter, r *http.Request) {
	if err := s.sameOrigin(r); err != nil {
		jsonError(w, http.StatusForbidden, err.Error())
		return
	}
	req, ok := readCredentialRequest(w, r)
	if !ok {
		return
	}
	app, _, _ := s.userApp()
	hub, host, err := app.credentialsHub()
	var ans credentialAnswer
	switch {
	case err != nil:
		ans = credentialAnswer{Status: http.StatusServiceUnavailable, Error: err.Error(), Host: host}
	case hub == nil:
		ans = app.localCredentialPut(r.Context(), req)
	default:
		if err := app.askHub(r.Context(), *hub, &req, &ans); err != nil {
			ans = credentialAnswer{Status: http.StatusServiceUnavailable, Host: host,
				Error: fmt.Sprintf("The hub, %s, cannot be reached (%s): nothing was saved", host, hubReason(err))}
		}
		ans.Host = host
	}
	writeCredentialAnswer(w, ans)
}

// readCredentialRequest decodes and checks a request; on failure it has
// answered. The decoder's message is not passed on: it could quote the body.
func readCredentialRequest(w http.ResponseWriter, r *http.Request) (credentialRequest, bool) {
	var req credentialRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "bad JSON")
		return req, false
	}
	if !credentialName.MatchString(req.Name) {
		jsonError(w, http.StatusBadRequest, "bad credential name")
		return req, false
	}
	return req, true
}

// writeCredentialAnswer answers the dashboard: agent-quotas' result with
// the desk that keeps the key, or the refusal with its status.
func writeCredentialAnswer(w http.ResponseWriter, ans credentialAnswer) {
	if ans.Status != http.StatusOK || len(ans.Result) == 0 {
		code := ans.Status
		if code < 400 || code > 599 {
			code = http.StatusBadGateway
		}
		if ans.Error == "" {
			ans.Error = "no answer"
		}
		jsonError(w, code, ans.Error)
		return
	}
	var out map[string]any
	if json.Unmarshal(ans.Result, &out) != nil {
		jsonError(w, http.StatusBadGateway, "agent-quotas sent an unreadable answer")
		return
	}
	out["host"] = ans.Host
	writeJSON(w, out)
}

// apiSyncCredentials: GET or POST /api/sync/credentials, a trusted desk
// asking the hub for its keys, or handing it one. Only the hub keeps keys,
// so a desk that is not its own keeper refuses rather than relaying.
func (s *server) apiSyncCredentials(w http.ResponseWriter, r *http.Request) {
	if _, err := s.syncAuth(r); err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	app, _, _ := s.userApp()
	if hub, host, err := app.credentialsHub(); err != nil || hub != nil {
		jsonError(w, http.StatusMisdirectedRequest, fmt.Sprintf("%s does not keep the keys; the hub, %s, does", app.Host, host))
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, app.localCredentials(r.Context()))
		return
	}
	req, ok := readCredentialRequest(w, r)
	if !ok {
		return
	}
	writeJSON(w, app.localCredentialPut(r.Context(), req))
}
