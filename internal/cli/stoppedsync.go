package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/media"
)

// Every machine's stopped agents, on every desk. A machine's stopped list
// (Out of quota and Stopped by an error) comes from its own Paseo daemon and
// agent-quotas, which no other machine can read, so each desk server sends
// its list to the desks it syncs with (POST /api/sync/stopped), and the
// answer brings back the lists the other side has: its own and, from a hub,
// those of its other peers. The dashboard lists them all, each agent with
// the machine it runs on.
//
// The request is held open (up to syncWait) like a sync read, and it is the
// way back as well: an action on another machine's agent (Resume, Replace,
// Archive, Ask parent, Auto-continue) is queued for the machine holding a
// request here, handed out in the answer, run there as if pressed on its
// own dashboard, and its result comes back with the next request. The
// dashboard waits for that result. A machine that holds no request here is
// reached directly (/api/sync/act) when it is one this desk syncs with, and
// through the hub otherwise. Nothing of this is written to the desk: an
// action that cannot reach its machine now fails now, rather than running
// hours later when the machine wakes.
//
// Sync peers are trusted with this: a peer may already deliver any message
// to this machine's agents, and an action reaches only this machine's
// agents, through the same code as its own dashboard's buttons.

const (
	stoppedEvery   = time.Minute     // how often a machine sends its list
	stoppedShare   = time.Minute     // the age of the own list that is still sent
	stoppedKeep    = 3 * time.Minute // how long another machine's list is shown
	stoppedActWait = 90 * time.Second
	stoppedPollFor = time.Minute // a machine counts as holding a request this long after one
)

// stoppedList is one machine's stopped agents, with what its dashboard can
// do about them.
type stoppedList struct {
	Host         string       `json:"host"`
	Agents       []QuotaAgent `json:"agents"`
	AutoContinue bool         `json:"auto_continue"`
	LaunchReady  bool         `json:"launch_ready"`
	Profiles     []string     `json:"profiles"`
	// Codex is the machine's Codex accounts (codexaccounts.go).
	Codex *CodexMachine `json:"codex,omitempty"`
	// Paused is the machine's paused agents (pauses.go).
	Paused []PausedAgent `json:"paused,omitempty"`
	// Settings are, by program, the machine's shared settings and, on a
	// peer, its last pass at copying the hub's (settingsshare.go).
	Settings map[string]*confShare `json:"settings,omitempty"`
	// Age: seconds since the answering desk received it (0 for its own).
	Age float64 `json:"age,omitempty"`
}

// stoppedMachine is what the dashboard needs per machine (api/quota
// "machines").
type stoppedMachine struct {
	AutoContinue bool          `json:"auto_continue"`
	LaunchReady  bool          `json:"launch_ready"`
	Profiles     []string      `json:"profiles"`
	Codex        *CodexMachine `json:"codex,omitempty"`
}

func (l stoppedList) machine() stoppedMachine {
	return stoppedMachine{AutoContinue: l.AutoContinue, LaunchReady: l.LaunchReady, Profiles: l.Profiles, Codex: l.Codex}
}

// stoppedAct is an action on a stopped agent of another machine.
type stoppedAct struct {
	ID      string `json:"id,omitempty"`
	Host    string `json:"host"` // the machine the agent runs on
	Action  string `json:"action"`
	Paseo   string `json:"paseo"`
	Profile string `json:"profile,omitempty"`
	// caretaker: the agents it covers, and the user's instructions for it.
	Targets []string `json:"targets,omitempty"`
	Note    string   `json:"note,omitempty"`
	// Media: files attached to Note, uploads on the asking machine. The
	// asker sends them to the desk it posts the action to; a machine handed
	// the action in a poll answer fetches them from that desk first.
	Media []media.Ref `json:"media,omitempty"`
	// login-finish, login-status and login-cancel: the login (login.go),
	// and the code its sign-in page gave. login-start logs Profile in.
	// codex-use and codex-forget: Profile is the Codex account.
	Login string `json:"login,omitempty"`
	Code  string `json:"code,omitempty"`
	// Until: when a pause of Targets ends.
	Until *keeper.PauseUntil `json:"until,omitempty"`
}

type stoppedResult struct {
	ID    string `json:"id"`
	Note  string `json:"note,omitempty"`
	Error string `json:"error,omitempty"`
}

// stoppedExchange is what POST /api/sync/stopped takes, and stoppedReply
// what it answers.
type stoppedExchange struct {
	List    *stoppedList    `json:"list,omitempty"`
	Results []stoppedResult `json:"results,omitempty"`
}

type stoppedReply struct {
	Lists   []stoppedList `json:"lists"`
	Actions []stoppedAct  `json:"actions"`
}

// remoteStopped is another machine's list, as received here.
type remoteStopped struct {
	list stoppedList
	at   time.Time
}

// stoppedPoller is a machine holding a request here: when it last asked,
// and the actions waiting for it.
type stoppedPoller struct {
	seen  time.Time
	queue []stoppedAct
	wake  chan struct{}
}

// remoteActions are the actions the dashboard relays (dismissing is the
// viewing desk's own).
var remoteActions = map[string]bool{
	"auto-continue-on": true, "auto-continue-off": true, "auto-continue-default": true,
	"ask-parent": true, "replace": true, "resume": true, "archive": true,
	"caretaker": true, "caretaker-release": true,
	"login-start": true, "login-finish": true, "login-cancel": true, "login-status": true,
	"codex-accounts": true, "codex-use": true, "codex-forget": true,
	"agents": true,
	"pause":  true, "pause-tree": true, "unpause": true, "unpause-quiet": true,
}

// ownStopped is this machine's list, made again when it is older than
// maxAge (0: always). d may be nil; it is then loaded.
func (s *server) ownStopped(ctx context.Context, d *desk.Desk, maxAge time.Duration) (stoppedList, error) {
	s.mu.Lock()
	c, err := s.a.config()
	s.mu.Unlock()
	s.quotaMu.Lock()
	defer s.quotaMu.Unlock()
	if s.quotaOwn != nil && maxAge > 0 && time.Since(s.quotaAt) < maxAge {
		return *s.quotaOwn, nil
	}
	if err != nil {
		return stoppedList{}, err
	}
	if d == nil {
		if d, _, err = s.storedDesk(); err != nil {
			return stoppedList{}, err
		}
	}
	qs, err := s.a.quotaAgents(ctx, d, c)
	if err != nil {
		return stoppedList{}, err
	}
	seats := s.seatSnapshot()
	for i := range qs {
		if seat, ok := seatFor(seats, qs[i].Paseo, qs[i].LastActive); ok {
			qs[i].Seat = &seat
		}
	}
	profiles := c.Quota.Profiles
	if profiles == nil {
		profiles = []string{}
	}
	codex := s.a.codexMachineWith(s.codexQuotaSnapshot())
	l := stoppedList{Host: s.a.Host, Agents: qs, AutoContinue: c.Quota.AutoContinueCommand != "",
		LaunchReady: c.Tasks.LaunchCommand != "", Profiles: profiles, Codex: &codex}
	l.Settings = s.ownShares(s.a, d)
	s.quotaOwn, s.quotaAt = &l, time.Now()
	return l, nil
}

// sharedStopped is the list this machine sends: ownStopped, less the agents
// archived since it was made.
func (s *server) sharedStopped(ctx context.Context) (stoppedList, error) {
	l, err := s.ownStopped(ctx, nil, stoppedShare)
	if err != nil {
		return l, err
	}
	live := s.a.paseoLive()
	kept := make([]QuotaAgent, 0, len(l.Agents))
	for _, q := range l.Agents {
		if live[q.Paseo] != "archived" {
			kept = append(kept, q)
		}
	}
	l.Agents = kept
	l.Paused = s.ownPauses(ctx, nil)
	return l, nil
}

// remoteLists are the other machines' lists still fresh enough to show.
func (s *server) remoteLists() []stoppedList {
	s.stoppedMu.Lock()
	defer s.stoppedMu.Unlock()
	var out []stoppedList
	for h, r := range s.remote {
		if age := time.Since(r.at); h != s.a.Host && age < stoppedKeep {
			l := r.list
			l.Age = age.Seconds()
			out = append(out, l)
		}
	}
	return out
}

// keepLists stores lists another desk sent, the newest of each machine's.
func (s *server) keepLists(lists []stoppedList) {
	s.stoppedMu.Lock()
	defer s.stoppedMu.Unlock()
	if s.remote == nil {
		s.remote = map[string]remoteStopped{}
	}
	for _, l := range lists {
		if l.Host == "" || l.Host == s.a.Host {
			continue
		}
		at := time.Now().Add(-time.Duration(l.Age * float64(time.Second)))
		if old, ok := s.remote[l.Host]; ok && old.at.After(at) {
			continue
		}
		for i := range l.Agents {
			l.Agents[i].Host = l.Host
		}
		for i := range l.Paused {
			l.Paused[i].Host = l.Host
		}
		if l.Agents == nil {
			l.Agents = []QuotaAgent{}
		}
		l.Age = 0
		s.remote[l.Host] = remoteStopped{list: l, at: at}
	}
}

// remoteAgent finds a stopped agent in the other machines' lists.
func (s *server) remoteAgent(id string) (QuotaAgent, bool) {
	for _, l := range s.remoteLists() {
		for _, q := range l.Agents {
			if q.Paseo == id {
				return q, true
			}
		}
	}
	return QuotaAgent{}, false
}

func (s *server) poller(host string) *stoppedPoller {
	if s.pollers == nil {
		s.pollers = map[string]*stoppedPoller{}
	}
	p := s.pollers[host]
	if p == nil {
		p = &stoppedPoller{wake: make(chan struct{}, 1)}
		s.pollers[host] = p
	}
	return p
}

// runAct runs an action on one of this machine's stopped agents, as its own
// dashboard would, and says what it did.
func (s *server) runAct(app *App, act stoppedAct) (string, error) {
	switch act.Action {
	case "auto-continue-on", "auto-continue-off":
		defer s.expireQuota()
		if err := app.quotaAutoContinue(act.Paseo, act.Action == "auto-continue-on"); err != nil {
			return "", err
		}
		if act.Action == "auto-continue-on" {
			return "Auto-continue on.", nil
		}
		return "Auto-continue off.", nil
	case "auto-continue-default":
		defer s.expireQuota()
		d, err := app.load()
		if err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		def, err := app.followAutoContinueDefault(ctx, d, act.Paseo)
		state := "off"
		if def.On {
			state = "on"
		}
		return "It follows its default again: " + state + " (" + def.From() + ").", err
	case "ask-parent", "replace", "resume":
		defer s.expireQuota()
		return app.quotaAct(act.Action, act.Paseo, act.Profile, false)
	case "caretaker":
		defer s.expireQuota()
		note, err := app.caretakerBrief(act.Note, act.Media)
		if err != nil {
			return "", err
		}
		return app.caretakerStart(act.Targets, act.Profile, note, false)
	case "caretaker-release":
		defer s.expireQuota()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		// The dashboard's user ends it, whatever session the server runs in.
		return app.caretakerRelease(ctx, "", []string{act.Paseo}, ident.From{})
	case "login-start", "login-finish", "login-cancel", "login-status":
		return s.runLogin(act)
	case "codex-accounts", "codex-use", "codex-forget":
		return s.runCodexAct(app, act)
	case "agents":
		return s.agentsNote(app)
	case "pause", "pause-tree", "unpause", "unpause-quiet":
		return s.runPauseAct(app, act)
	case "archive":
		note, err := app.archiveAgent(act.Paseo)
		// Read Paseo's records again: the page reloads after this, and its
		// views and the Out of quota list then leave the agent out, without
		// making the list again (sharedStopped).
		expireLive()
		s.stoppedDirty.Store(true)
		return note, err
	}
	return "", usagef("no such action on a stopped agent: %q", act.Action)
}

// actOn runs act on its machine: here, or relayed (see the top of the file).
func (s *server) actOn(app *App, act stoppedAct) (string, error) {
	if act.Host == "" || act.Host == app.Host {
		return s.runAct(app, act)
	}
	if !remoteActions[act.Action] {
		return "", usagef("%s cannot be done from another machine", act.Action)
	}
	s.stoppedMu.Lock()
	p := s.pollers[act.Host]
	polling := p != nil && time.Since(p.seen) < stoppedPollFor
	s.stoppedMu.Unlock()
	if polling {
		return s.queueAct(act)
	}
	c, err := app.config()
	if err != nil {
		return "", err
	}
	token, err := app.syncToken()
	if err != nil {
		return "", err
	}
	var via *syncTarget
	for _, t := range app.syncTargets(c) {
		switch {
		case t.Host == act.Host:
			t := t
			via = &t
		case via == nil && c.Sync.HubMode() && t.Host == c.Sync.Hub:
			t := t
			via = &t
		}
	}
	if via == nil {
		return "", fmt.Errorf("%s has not been in touch with this desk lately, and it syncs with nothing that reaches it: is %s awake?", act.Host, act.Host)
	}
	body, _ := json.Marshal(act)
	var r stoppedResult
	ctx, cancel := context.WithTimeout(context.Background(), stoppedActWait+15*time.Second)
	defer cancel()
	peer := app.syncPeerFor(*via, token)
	if err := peer.sendFiles(ctx, act.Media); err != nil {
		return "", fmt.Errorf("sending the attached files to %s: %v", via.Host, err)
	}
	if err := peer.do(ctx, "POST", "/api/sync/act", nil, bytes.NewReader(body), "application/json", &r); err != nil {
		return "", fmt.Errorf("asking %s: %v", via.Host, err)
	}
	if r.Error != "" {
		return "", errors.New(r.Error)
	}
	return r.Note, nil
}

// queueAct hands act to the machine holding a request here, and waits for
// its result.
func (s *server) queueAct(act stoppedAct) (string, error) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	act.ID = hex.EncodeToString(b)
	ch := make(chan stoppedResult, 1)
	s.stoppedMu.Lock()
	p := s.poller(act.Host)
	p.queue = append(p.queue, act)
	if s.waiting == nil {
		s.waiting = map[string]chan stoppedResult{}
	}
	s.waiting[act.ID] = ch
	select {
	case p.wake <- struct{}{}:
	default:
	}
	s.stoppedMu.Unlock()
	select {
	case r := <-ch:
		if r.Error != "" {
			return "", errors.New(r.Error)
		}
		return r.Note, nil
	case <-time.After(stoppedActWait):
	case <-s.closing:
	}
	s.stoppedMu.Lock()
	defer s.stoppedMu.Unlock()
	delete(s.waiting, act.ID)
	for i, x := range p.queue {
		if x.ID == act.ID {
			p.queue = append(p.queue[:i], p.queue[i+1:]...)
			return "", fmt.Errorf("%s did not take the request: is it awake? Nothing was done", act.Host)
		}
	}
	return "", fmt.Errorf("%s took the request but did not answer within %s: look there before trying again", act.Host, stoppedActWait)
}

// apiSyncStopped: POST /api/sync/stopped?wait=S (see the top of the file).
func (s *server) apiSyncStopped(w http.ResponseWriter, r *http.Request) {
	host, err := s.syncAuth(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	var body stoppedExchange
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&body); err != nil {
		jsonError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	wait = max(0, min(wait, 30))
	if body.List != nil {
		body.List.Host, body.List.Age = host, 0
		s.keepLists([]stoppedList{*body.List})
	}
	s.stoppedMu.Lock()
	for _, res := range body.Results {
		if ch, ok := s.waiting[res.ID]; ok {
			ch <- res
			delete(s.waiting, res.ID)
		}
	}
	p := s.poller(host)
	p.seen = time.Now()
	s.stoppedMu.Unlock()

	timer := time.NewTimer(time.Duration(wait) * time.Second)
	defer timer.Stop()
	for {
		s.stoppedMu.Lock()
		n := len(p.queue)
		s.stoppedMu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-p.wake:
			continue
		case <-timer.C:
		case <-s.closing:
		case <-r.Context().Done():
			return
		}
		break
	}
	rep := stoppedReply{Lists: []stoppedList{}, Actions: []stoppedAct{}}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	if own, err := s.sharedStopped(ctx); err == nil {
		rep.Lists = append(rep.Lists, own)
	} else {
		fmt.Fprintf(s.logger, "agent-desk: stopped agents for %s: %v\n", host, err)
	}
	for _, l := range s.remoteLists() {
		if l.Host != host {
			rep.Lists = append(rep.Lists, l)
		}
	}
	s.stoppedMu.Lock()
	rep.Actions = append(rep.Actions, p.queue...)
	p.queue = nil
	p.seen = time.Now()
	s.stoppedMu.Unlock()
	writeJSON(w, rep)
}

// apiSyncAct: POST /api/sync/act, an action on a stopped agent of this
// machine, or of a machine holding a request here.
func (s *server) apiSyncAct(w http.ResponseWriter, r *http.Request) {
	from, err := s.syncAuth(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	var act stoppedAct
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&act); err != nil {
		jsonError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	var res stoppedResult
	app, _, _ := s.userApp()
	var note string
	switch {
	case !remoteActions[act.Action]:
		err = usagef("%s cannot be done from another machine", act.Action)
	case act.Host == s.a.Host:
		note, err = s.runAct(app, act)
	case act.Host != from:
		s.stoppedMu.Lock()
		p := s.pollers[act.Host]
		polling := p != nil && time.Since(p.seen) < stoppedPollFor
		s.stoppedMu.Unlock()
		if polling {
			note, err = s.queueAct(act)
		} else {
			err = fmt.Errorf("%s has not been in touch with %s lately: is it awake?", act.Host, s.a.Host)
		}
	default:
		err = fmt.Errorf("%s asked %s to act on its own agent", from, s.a.Host)
	}
	res.Note = note
	if err != nil {
		res.Error = err.Error()
	}
	writeJSON(w, res)
}

// stoppedPeerLoop sends this machine's list to one peer and runs the
// actions it hands back, until ctx ends (see the top of the file).
func (s *server) stoppedPeerLoop(ctx context.Context, t syncTarget, token, hub string) {
	var results []stoppedResult
	var sent time.Time
	backoff := time.Duration(0)
	failing := false
	// The first request after (re)connecting is answered at once, so the
	// peer's list shows here without waiting out a held request.
	held := false
	sleep := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	for ctx.Err() == nil {
		app, _, _ := s.userApp()
		if t.Fallback && hub != "" && app.syncLive(hub) {
			if !sleep(5 * time.Second) {
				return
			}
			continue
		}
		body := stoppedExchange{Results: results}
		if time.Since(sent) >= stoppedEvery || s.stoppedDirty.Swap(false) {
			if own, err := s.sharedStopped(ctx); err == nil {
				body.List = &own
			} else {
				fmt.Fprintf(s.logger, "agent-desk: stopped agents: %v\n", err)
			}
		}
		b, _ := json.Marshal(body)
		var rep stoppedReply
		wait := 0
		if held {
			wait = int(syncWait / time.Second)
		}
		rctx, cancel := context.WithTimeout(ctx, syncWait+2*time.Minute)
		err := app.syncPeerFor(t, token).do(rctx, "POST", "/api/sync/stopped",
			url.Values{"wait": {strconv.Itoa(wait)}}, bytes.NewReader(b), "application/json", &rep)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if !failing {
				fmt.Fprintf(s.logger, "agent-desk: stopped agents with %s: %v (retrying)\n", t.Host, err)
			}
			failing, held = true, false
			backoff = min(max(2*backoff, 2*time.Second), syncMaxBackoff)
			if !sleep(backoff) {
				return
			}
			continue
		}
		if failing {
			fmt.Fprintf(s.logger, "agent-desk: stopped agents with %s work again\n", t.Host)
		}
		failing, backoff, results, held = false, 0, nil, true
		if body.List != nil {
			sent = time.Now()
		}
		s.keepLists(rep.Lists)
		if hub != "" && t.Host == hub {
			s.followShares(ctx, app, hub, rep.Lists)
		}
		for _, act := range rep.Actions {
			res := stoppedResult{ID: act.ID}
			if act.Host != app.Host || !remoteActions[act.Action] {
				res.Error = fmt.Sprintf("%s does not run %q for %s", app.Host, act.Action, act.Host)
			} else if err := app.syncPeerFor(t, token).fetchFiles(ctx, act.Media); err != nil {
				res.Error = fmt.Sprintf("fetching the attached files from %s: %v", t.Host, err)
			} else {
				aapp, _, _ := s.userApp()
				note, err := s.runAct(aapp, act)
				res.Note = note
				if err != nil {
					res.Error = err.Error()
				}
				fmt.Fprintf(s.logger, "agent-desk: %s asked for %s on %s: %s\n", t.Host, act.Action, act.Paseo, strings.TrimSpace(res.Note+" "+res.Error))
			}
			results = append(results, res)
			s.stoppedDirty.Store(true) // the list the result goes with is new
		}
	}
}
