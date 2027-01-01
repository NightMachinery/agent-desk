// Package keeper talks to the local agent-quotas daemon.
package keeper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"syscall"
	"time"
)

var ErrUnavailable = errors.New("agent-quotas is not running")

const (
	readTimeout = 15 * time.Second // keeper reads can take several seconds
	// listTimeout is longer: the list is read in the background, and the
	// keeper can take several seconds to build it.
	listTimeout = 30 * time.Second
)

type Client struct {
	Socket string
	Home   string // Paseo home
}

type Agent struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Provider       string   `json:"provider"`
	Status         string   `json:"status"` // Paseo's: running, idle, error, closed
	Big            bool     `json:"big"`
	CacheExpiresAt *float64 `json:"cache_expires_at"`
	WarmUntil      *float64 `json:"warm_until"`
	Archived       bool     `json:"archived"`
	Cache          *Cache   `json:"cache"`
	LockPath       string   `json:"lock_path"`
	Seat           *Seat    `json:"seat"`
	// LastActivityAt is its last real turn (Unix seconds), not a keeper ping.
	LastActivityAt *float64      `json:"last_activity_at"`
	AutoContinue   *AutoContinue `json:"auto_continue"`
}

// AutoContinue is an agent's auto-continue registration. SetBy is who
// decided: default for a default (agent-desk's inherited setting, or the
// keeper's own), empty for no decision or an old registration, else the
// agent itself, the desk's checkbox, the CLI or the API.
type AutoContinue struct {
	Enabled bool   `json:"enabled"`
	SetBy   string `json:"set_by"`
}

// Seat is the account an agent runs on and its verdict for the agent's
// model: usable, blocked or unknown. AvailableAt (Unix seconds) is when a
// blocked one has room for that model again, where the keeper knows it per
// model (Antigravity pools); otherwise the account's BlockedUntil applies.
type Seat struct {
	Account     string   `json:"account"`
	Verdict     string   `json:"verdict"`
	AvailableAt *float64 `json:"available_at"`
}

// Account is one account's usage snapshot, as much as the desk reads.
// BlockedUntil is the latest reset among its blocking windows (Unix
// seconds), when it is blocked. FetchedAt (Unix seconds) is when the usage
// behind the verdict was read from the provider.
type Account struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Verdict        string   `json:"verdict"`
	BlockedUntil   *float64 `json:"blocked_until"`
	BlockedReasons []string `json:"blocked_reasons"`
	FetchedAt      *float64 `json:"fetched_at"`
	Windows        []Window `json:"windows"`
}

// Window is one of an account's usage windows. Scope is "account" for a
// window every request counts against, "model" for one model's.
type Window struct {
	Key           string   `json:"key"`
	Window        string   `json:"window"` // 5h, weekly, monthly
	Scope         string   `json:"scope"`
	Label         string   `json:"label"`
	UsedPercent   *float64 `json:"used_percent"`
	ResetsAt      *float64 `json:"resets_at"`
	WindowMinutes *float64 `json:"window_minutes"`
}

// Accounts reads every account's last snapshot (no refresh).
func (c Client) Accounts(ctx context.Context) ([]Account, error) {
	var result struct {
		Accounts []Account `json:"accounts"`
	}
	err := c.request(ctx, readTimeout, http.MethodGet, "/v1/accounts", nil, nil, &result)
	return result.Accounts, err
}

// Reset is an account's unused limit reset: one the provider reports, or one
// the user entered.
type Reset struct {
	Account   string   `json:"account"`
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	ExpiresAt *float64 `json:"expires_at"`
}

// Resets lists every account's unused limit resets (GET /v1/resets; none
// from an agent-quotas too old to list them).
func (c Client) Resets(ctx context.Context) ([]Reset, error) {
	var result struct {
		Unused []Reset `json:"unused"`
	}
	err := c.request(ctx, readTimeout, http.MethodGet, "/v1/resets", nil, nil, &result)
	return result.Unused, err
}

// ResetUse is how using a reset went. Used: the limits were reset.
type ResetUse struct {
	Used    bool   `json:"used"`
	Outcome string `json:"outcome"`
	Message string `json:"message"`
}

// UseReset spends an account's reset, which cannot be undone; by is
// who asked, for agent-quotas' log.
func (c Client) UseReset(ctx context.Context, account, id, by string) (ResetUse, error) {
	var out ResetUse
	err := c.request(ctx, 90*time.Second, http.MethodPost, "/v1/resets/use", nil,
		map[string]string{"account": account, "reset": id, "by": by}, &out)
	return out, err
}

// Spend reads agent-quotas' OpenCode spend document (GET /v1/spend) as it
// is: per local day, provider and model, plus each OpenCode seat's credit.
func (c Client) Spend(ctx context.Context, days int) (json.RawMessage, error) {
	var raw json.RawMessage
	q := url.Values{"days": {strconv.Itoa(days)}}
	err := c.request(ctx, readTimeout, http.MethodGet, "/v1/spend", q, nil, &raw)
	return raw, err
}

// Refresh reads these accounts afresh (POST /v1/refresh; an id or a
// provider such as "opencode"), so the next read serves the new state.
func (c Client) Refresh(ctx context.Context, ids ...string) error {
	var doc json.RawMessage
	return c.request(ctx, readTimeout, http.MethodPost, "/v1/refresh", nil, map[string]any{"ids": ids}, &doc)
}

// ReserveEntry keeps Percent of an account's window ("" for each) free for
// the user. Account may be "<provider>:all"; of a list, the first entry that
// matches counts.
type ReserveEntry struct {
	Account string     `json:"account"`
	Window  string     `json:"window,omitempty"`
	Percent float64    `json:"percent"`
	Until   *time.Time `json:"until,omitempty"`
}

// ReserveReached is an account past its reserve: which windows, and when the
// last of them resets.
type ReserveReached struct {
	Why   string    `json:"why"`
	Until time.Time `json:"until,omitzero"`
}

// Reserve is what agent-quotas knows of the quota reserve: the entries last
// sent and the accounts past them.
type Reserve struct {
	Entries []ReserveEntry            `json:"entries"`
	Reached map[string]ReserveReached `json:"reached"`
}

// Reserve reads the quota reserve (GET /v1/reserve).
func (c Client) Reserve(ctx context.Context) (Reserve, error) {
	var out Reserve
	err := c.request(ctx, readTimeout, http.MethodGet, "/v1/reserve", nil, nil, &out)
	return out, err
}

// SetReserve replaces the quota reserve (PUT /v1/reserve). agent-quotas
// keeps it for a day, and acts on a change at once. One too old for it
// answers 404 or 405 (an APIError).
func (c Client) SetReserve(ctx context.Context, entries []ReserveEntry) (Reserve, error) {
	if entries == nil {
		entries = []ReserveEntry{}
	}
	var out Reserve
	err := c.request(ctx, readTimeout, http.MethodPut, "/v1/reserve", nil, map[string]any{"entries": entries}, &out)
	return out, err
}

// Why agent-quotas paused an agent.
const (
	PausedByUser    = "user"
	PausedByReserve = "reserve"
)

// Pause is a Paseo agent agent-quotas leaves alone until something ends it.
type Pause struct {
	Agent   string     `json:"agent"`
	Title   string     `json:"title,omitempty"`
	Why     string     `json:"why"` // user or reserve
	Detail  string     `json:"detail,omitempty"`
	SetBy   string     `json:"set_by,omitempty"`
	At      time.Time  `json:"at"`
	Account string     `json:"account,omitempty"`
	Stopped bool       `json:"stopped,omitempty"` // pausing interrupted a turn
	Until   PauseUntil `json:"until"`
	// Waiting: its account has room again, but auto-continue is off for it.
	Waiting bool `json:"waiting,omitempty"`
}

// PauseUntil is what ends a pause: a window's reset ("weekly" or "5h"), a
// time, or the account being below its reserve again.
type PauseUntil struct {
	Window   string     `json:"window,omitempty"`
	ResetsAt *time.Time `json:"resets_at,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	Clear    bool       `json:"clear,omitempty"`
}

// pauseTimeout covers a pause's or a resume's paseo commands.
const pauseTimeout = 85 * time.Second

// Pause interrupts p.Agent's running turn and pauses it (POST /v1/pauses);
// one already paused gets the new end.
func (c Client) Pause(ctx context.Context, p Pause) (Pause, error) {
	var out Pause
	err := c.request(ctx, pauseTimeout, http.MethodPost, "/v1/pauses", nil, p, &out)
	return out, err
}

// Unpause ends an agent's pause (DELETE /v1/pauses/{id}); with resume it is
// sent its resume prompt first.
func (c Client) Unpause(ctx context.Context, id string, resume bool) (Pause, error) {
	q := url.Values{}
	if resume {
		q.Set("resume", "1")
	}
	var out Pause
	err := c.request(ctx, pauseTimeout, http.MethodDelete, "/v1/pauses/"+url.PathEscape(id), q, nil, &out)
	return out, err
}

// EndedPause is a pause that ended: How is resumed, released, woken (a
// person's message reached the agent, or it was at work when its time came)
// or gone.
type EndedPause struct {
	Pause
	How     string    `json:"how"`
	EndedAt time.Time `json:"ended_at"`
}

// PauseWoken is EndedPause.How for an agent a message woke.
const PauseWoken = "woken"

// PauseLog lists the paused agents, oldest first, and the pauses that ended
// lately (GET /v1/pauses).
func (c Client) PauseLog(ctx context.Context) ([]Pause, []EndedPause, error) {
	var out struct {
		Paused []Pause      `json:"paused"`
		Ended  []EndedPause `json:"ended"`
	}
	err := c.request(ctx, readTimeout, http.MethodGet, "/v1/pauses", nil, nil, &out)
	return out.Paused, out.Ended, err
}

// Pauses lists the paused agents, oldest first.
func (c Client) Pauses(ctx context.Context) ([]Pause, error) {
	paused, _, err := c.PauseLog(ctx)
	return paused, err
}

// credentialTimeout covers a credential write: the provider's check call,
// then the Keychain.
const credentialTimeout = 60 * time.Second

// Credentials lists agent-quotas' optional keys (GET /v1/credentials):
// present or not, where from, the last four characters; never a secret.
func (c Client) Credentials(ctx context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.request(ctx, readTimeout, http.MethodGet, "/v1/credentials", nil, nil, &raw)
	return raw, err
}

// SetCredential hands a pasted key to agent-quotas over its owner-only
// socket (POST /v1/credentials/{name}); it checks the key and stores it in
// the Keychain only if the check passes.
func (c Client) SetCredential(ctx context.Context, name string, values map[string]string) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.request(ctx, credentialTimeout, http.MethodPost, "/v1/credentials/"+url.PathEscape(name), nil,
		map[string]any{"values": values}, &raw)
	return raw, err
}

// DeleteCredential removes a key (DELETE /v1/credentials/{name}).
func (c Client) DeleteCredential(ctx context.Context, name string) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.request(ctx, credentialTimeout, http.MethodDelete, "/v1/credentials/"+url.PathEscape(name), nil, nil, &raw)
	return raw, err
}

func (a Agent) Cold(now time.Time) bool {
	return a.Big && a.CacheExpiresAt != nil && *a.CacheExpiresAt < float64(now.Unix())+float64(now.Nanosecond())/1e9
}

type Cache struct {
	Policy     string      `json:"policy"`
	Phase      string      `json:"phase"`
	WarmHours  float64     `json:"warm_hours"`
	Compaction *Compaction `json:"compaction"`
}

type Compaction struct {
	ID          string  `json:"id"`
	State       string  `json:"state"`
	Error       string  `json:"error"`
	RequestedAt float64 `json:"requested_at"`
}

type APIError struct {
	Status  int
	Message string
}

func (e APIError) Error() string { return "agent-quotas: " + e.Message }

type PolicyRequest struct {
	Cache     string  `json:"cache,omitempty"`
	WarmHours float64 `json:"warm_hours,omitempty"`
	SetBy     string  `json:"set_by"`
}

type List struct {
	Enabled bool    `json:"keeper_enabled"`
	Agents  []Agent `json:"agents"`
}

func (c Client) Agents(ctx context.Context, all bool) (List, error) {
	var result List
	q := url.Values{}
	if all {
		q.Set("all", "1")
	}
	err := c.request(ctx, listTimeout, http.MethodGet, "/v1/agents", q, nil, &result)
	return result, err
}

// Registration is an auto-continue registration (GET /v1/continue), with
// its current transient failure, if any.
type Registration struct {
	AgentID   string     `json:"agent_id"`
	Enabled   bool       `json:"enabled"`
	Transient *Transient `json:"transient,omitempty"`
}

// Transient is a temporary failure the keeper resumes the agent from:
// Resumes sent so far of Cap; NextAt (Unix seconds) when the next is due,
// 0 for none; Stopped once no more will be sent.
type Transient struct {
	Message string  `json:"message"`
	Resumes int     `json:"resumes"`
	Cap     int     `json:"cap"`
	NextAt  float64 `json:"next_at,omitempty"`
	Stopped bool    `json:"stopped,omitempty"`
}

// Continue lists the Paseo auto-continue registrations.
func (c Client) Continue(ctx context.Context) ([]Registration, error) {
	var result struct {
		Paseo []Registration `json:"paseo"`
	}
	err := c.request(ctx, listTimeout, http.MethodGet, "/v1/continue", nil, nil, &result)
	return result.Paseo, err
}

func (c Client) Agent(ctx context.Context, id string) (Agent, error) {
	return c.agent(ctx, readTimeout, http.MethodGet, agentPath(id), nil, nil)
}

func (c Client) Policy(ctx context.Context, id, action string, value PolicyRequest) (Agent, error) {
	return c.agent(ctx, 15*time.Second, http.MethodPost, agentPath(id)+"/"+action, nil, value)
}

// SetAutoContinue records an auto-continue decision. With setBy "default"
// it is a default, which agent-quotas writes only over no decision or an
// earlier default; reset makes it replace a decision made for the agent too.
func (c Client) SetAutoContinue(ctx context.Context, id string, enabled bool, setBy string, reset bool) (Agent, error) {
	body := map[string]any{"enabled": enabled, "set_by": setBy}
	if reset {
		body["reset"] = true
	}
	return c.agent(ctx, 15*time.Second, http.MethodPost, agentPath(id)+"/auto-continue", nil, body)
}

func (c Client) Compact(ctx context.Context, id string) (Compaction, error) {
	var result struct {
		ID    string `json:"compaction_id"`
		State string `json:"state"`
	}
	err := c.request(ctx, 30*time.Second, http.MethodPost, agentPath(id)+"/compact", nil, nil, &result)
	return Compaction{ID: result.ID, State: result.State}, err
}

func (c Client) Wait(ctx context.Context, id, compactionID string) (Agent, error) {
	q := url.Values{"wait_compaction": {compactionID}, "timeout": {"60"}}
	return c.agent(ctx, 65*time.Second, http.MethodGet, agentPath(id), q, nil)
}

func agentPath(id string) string { return "/v1/agents/" + url.PathEscape(id) }

func (c Client) agent(ctx context.Context, timeout time.Duration, method, path string, q url.Values, body any) (Agent, error) {
	var result struct {
		Agent Agent `json:"agent"`
	}
	err := c.request(ctx, timeout, method, path, q, body, &result)
	return result.Agent, err
}

func (c Client) request(ctx context.Context, timeout time.Duration, method, path string, q url.Values, body any, result any) error {
	if q == nil {
		q = url.Values{}
	}
	q.Set("home", c.Home)
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://keeper"+path+"?"+q.Encode(), reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	dialer := net.Dialer{Timeout: time.Second}
	client := http.Client{Timeout: timeout, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", c.Socket)
		},
	}}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return ErrUnavailable
		}
		return fmt.Errorf("agent-quotas request: %w", err)
	}
	defer res.Body.Close()
	data := json.NewDecoder(io.LimitReader(res.Body, 16<<20))
	if res.StatusCode != http.StatusOK {
		var failure struct {
			Error string `json:"error"`
		}
		if data.Decode(&failure) != nil || failure.Error == "" {
			failure.Error = res.Status
		}
		return APIError{Status: res.StatusCode, Message: failure.Error}
	}
	return data.Decode(result)
}
