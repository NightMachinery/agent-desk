package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"sync"
	"time"
)

// The hub's account-wide figures on the other desks' Spend pages. The keys
// that unlock them live on the hub only (credentials.go), so the hub's
// agent-quotas is the one that reads OpenRouter's whole-account activity and
// the Token Plan's exact Credits. A desk that is not the hub asks the hub's
// desk server for its spend document (GET /api/sync/spend, authenticated
// with the sync token: readings only, never a key) and merges it into its
// own agent-quotas' document:
//
//   - OpenRouter rows on the UTC days the hub's activity covers (its source
//     is openrouter-activity) are the hub's: they are the whole account,
//     this machine's calls included, so this machine's own rows for those
//     days are dropped rather than added twice. Its other days (today) stay
//     this machine's.
//   - A seat's credit (the balance, and what the hub's key spent) and plan
//     quota are the hub's, replacing this machine's whole, so a tile marked
//     "from <hub>" holds the hub's figures only; a seat only the hub has is
//     added.
//     The same goes for what that credit is counted from (OpenAI's balance).
//   - Everything else (other providers' rows, this machine's OpenCode calls)
//     is per machine and stays this machine's.
//
// The hub is asked with a short timeout, alongside the local read; if it
// does not answer, the page shows this machine's own figures and says so.

// spendHub is GET api/spend's account of the hub.
type spendHub struct {
	Host string `json:"host"`
	OK   bool   `json:"ok"`
	// Message is shown when the hub's figures are not in (hub away).
	Message string `json:"message,omitempty"`
}

const spendHubTimeout = 10 * time.Second

// spendWithHub is GET api/spend: this machine's spend, with the hub's
// account-wide figures merged in on a desk that is not the hub.
func (a *App) spendWithHub(ctx context.Context, days int) spendResponse {
	hub, host, err := a.credentialsHub()
	if err != nil || hub == nil {
		return a.spend(ctx, days)
	}
	var local spendResponse
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		local = a.spend(ctx, days)
	}()
	var remote spendResponse
	rerr := a.askHubSpend(ctx, *hub, days, &remote)
	wg.Wait()
	if rerr == nil && !remote.Available {
		rerr = fmt.Errorf("%s", remote.Message)
	}
	if rerr != nil {
		local.Hub = &spendHub{Host: host, Message: fmt.Sprintf("%s unreachable, showing this Mac's own figures (%s)", host, hubReason(rerr))}
		return local
	}
	merged, err := mergeHubSpend(local, remote.Spend, host)
	if err != nil {
		local.Hub = &spendHub{Host: host, Message: fmt.Sprintf("%s sent unreadable figures, showing this Mac's own", host)}
		return local
	}
	return merged
}

// hubReason is why the hub's figures are missing, briefly: no answer, or
// the hub's own refusal.
func hubReason(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return fmt.Sprintf("no answer within %d s", int(spendHubTimeout/time.Second))
		}
		return "no answer"
	}
	return clip(err.Error(), 160)
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func (a *App) askHubSpend(ctx context.Context, t syncTarget, days int, out *spendResponse) error {
	token, err := a.syncToken()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, spendHubTimeout)
	defer cancel()
	return a.syncPeerFor(t, token).do(ctx, "GET", "/api/sync/spend", url.Values{"days": {strconv.Itoa(days)}}, nil, "", out)
}

type jsonObj = map[string]any

func objs(v any) []jsonObj {
	list, _ := v.([]any)
	out := make([]jsonObj, 0, len(list))
	for _, x := range list {
		if o, ok := x.(jsonObj); ok {
			out = append(out, o)
		}
	}
	return out
}

func str(o jsonObj, k string) string { s, _ := o[k].(string); return s }

// mergeHubSpend merges the hub's spend document into local's (see the top
// of the file); local may be unavailable, and then the hub's account-wide
// parts are all there is.
func mergeHubSpend(local spendResponse, hubDoc json.RawMessage, host string) (spendResponse, error) {
	var hub jsonObj
	if err := json.Unmarshal(hubDoc, &hub); err != nil {
		return local, err
	}
	var doc jsonObj
	if local.Available {
		if err := json.Unmarshal(local.Spend, &doc); err != nil {
			return local, err
		}
	} else {
		doc = jsonObj{"days": hub["days"], "since": hub["since"], "timezone": hub["timezone"], "rows": []any{}, "seats": []any{}, "sources": []any{}}
	}
	rows, sources := objs(doc["rows"]), objs(doc["sources"])
	hubRows := objs(hub["rows"])
	for _, src := range objs(hub["sources"]) {
		if str(src, "source") != "openrouter-activity" {
			continue
		}
		p, from, through := str(src, "provider"), str(src, "from"), str(src, "through")
		in := func(r jsonObj) bool {
			d := str(r, "date")
			return str(r, "provider") == p && d >= from && d <= through
		}
		kept := rows[:0:0]
		for _, r := range rows {
			if !in(r) {
				kept = append(kept, r)
			}
		}
		for _, r := range hubRows {
			if in(r) {
				kept = append(kept, r)
			}
		}
		rows = kept
		src["host"] = host
		replaced := false
		for i, s := range sources {
			if str(s, "provider") == p {
				sources[i], replaced = src, true
			}
		}
		if !replaced {
			sources = append(sources, src)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if str(a, "date") != str(b, "date") {
			return str(a, "date") < str(b, "date")
		}
		if str(a, "provider") != str(b, "provider") {
			return str(a, "provider") < str(b, "provider")
		}
		return str(a, "model") < str(b, "model")
	})

	seats := objs(doc["seats"])
	for _, hs := range objs(hub["seats"]) {
		credit, _ := hs["credit"].(jsonObj)
		quota, _ := hs["quota"].(jsonObj)
		notice, _ := hs["notice"].(string)
		login, _ := hs["login"].(string)
		if credit == nil && quota == nil && notice == "" && login == "" {
			continue
		}
		// A sign-in the hub needs runs there (login.go).
		if login != "" {
			hs["login_host"] = host
		}
		var mine jsonObj
		for _, s := range seats {
			if str(s, "name") == str(hs, "name") {
				mine = s
			}
		}
		if mine == nil {
			hs["from"] = host
			seats = append(seats, hs)
			continue
		}
		if credit != nil {
			mine["credit"] = credit
		}
		// The hub's spend while it knows no balance.
		if sp, ok := hs["spend"]; ok {
			mine["spend"] = sp
		}
		// What the hub's credit is counted from, and which of its settings
		// its tile offers (the OpenAI balance, once a key is there).
		if b, ok := hs["balance"]; ok {
			mine["balance"] = b
		}
		if c, ok := hs["credentials"]; ok {
			mine["credentials"] = c
		}
		if quota != nil {
			mine["quota"] = quota
			mine["verdict"] = hs["verdict"]
			// The hub reads the plan: this machine's sign-in is not needed.
			delete(mine, "login")
		}
		if login != "" && quota == nil {
			mine["login"], mine["login_host"] = login, host
		}
		// Why the hub's key reads no more (a Personal plan), since the
		// tile says the key is connected there.
		if notice != "" {
			mine["notice"] = notice
		}
		mine["from"] = host
	}
	doc["rows"], doc["sources"], doc["seats"] = toAny(rows), toAny(sources), toAny(seats)
	raw, err := json.Marshal(doc)
	if err != nil {
		return local, err
	}
	out := spendResponse{Available: true, Spend: raw, Hub: &spendHub{Host: host, OK: true}}
	if !local.Available {
		out.Hub.Message = fmt.Sprintf("This Mac's spend is unavailable (%s): showing %s's account-wide figures only", local.Message, host)
	}
	return out, nil
}

func toAny(list []jsonObj) []any {
	out := make([]any, len(list))
	for i, o := range list {
		out[i] = o
	}
	return out
}

// apiSyncSpend: GET /api/sync/spend?days=N, a trusted desk asking this one
// for its agent-quotas' spend document: readings, never a key.
func (s *server) apiSyncSpend(w http.ResponseWriter, r *http.Request) {
	if _, err := s.syncAuth(r); err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > 120 {
		jsonError(w, http.StatusBadRequest, "days must be 1..120")
		return
	}
	app, _, _ := s.userApp()
	writeJSON(w, app.spend(r.Context(), days))
}
