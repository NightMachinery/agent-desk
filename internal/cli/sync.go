package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/config"
	"github.com/NightMachinery/agent-desk/internal/media"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// Desk sync. Every machine keeps its own desk and writes there first, so an
// agent never waits on the network. The desk server exchanges new events
// with the desks [sync] names: it sends what it inserted after the peer's
// cursor and reads what the peer inserted after ours (store.EventsAfter).
// A read waits on the peer for up to syncWait when there is nothing new, so
// an answer written on one machine reaches the other at once, and a send
// follows each local write within syncPushPoll. Events are append-only with
// unique ids, so every exchange is a union and can be repeated freely.
//
// Each machine has one token (sync.json in the desk directory), which it
// sends to every peer; a desk takes requests only from the machines whose
// token it was given (`sync trust`), and keeps only a hash of it.

const (
	syncBatch      = 500
	syncWait       = 25 * time.Second
	syncPushPoll   = time.Second
	syncLiveFor    = 2 * time.Minute
	syncMaxBackoff = time.Minute
	syncMediaEvery = 10 * time.Minute
)

// syncSecrets is sync.json: this machine's token and the hashes of the
// tokens it accepts, by host.
type syncSecrets struct {
	Token   string            `json:"token,omitempty"`
	Trusted map[string]string `json:"trusted,omitempty"`
}

func (a *App) syncSecretsPath() string { return filepath.Join(a.Home, "sync.json") }

func (a *App) loadSyncSecrets() (syncSecrets, error) {
	var s syncSecrets
	b, err := os.ReadFile(a.syncSecretsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("%s: %w", a.syncSecretsPath(), err)
	}
	return s, nil
}

func (a *App) saveSyncSecrets(s syncSecrets) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.Home, 0o700); err != nil {
		return err
	}
	tmp := a.syncSecretsPath() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.syncSecretsPath())
}

// syncToken is this machine's token, made on first use.
func (a *App) syncToken() (string, error) {
	s, err := a.loadSyncSecrets()
	if err != nil || s.Token != "" {
		return s.Token, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s.Token = base64.RawURLEncoding.EncodeToString(b)
	return s.Token, a.saveSyncSecrets(s)
}

func tokenHash(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

// kindsStamp names the event kinds this binary knows. A desk that learns new
// kinds (an upgrade) must read its peers again from the start, since it left
// out the events of kinds it did not know; peers compare stamps for this.
func kindsStamp() string { return tokenHash(strings.Join(store.Kinds, ","))[:8] }

// syncTarget is one peer this machine exchanges events with.
type syncTarget struct {
	Host string
	URL  string
	// Fallback: in hub mode, a peer that is not the hub, synced with only
	// while the hub cannot be reached.
	Fallback bool
}

// syncTargets are the peers this machine syncs with. In hub mode the hub
// itself syncs with nobody: the others come to it.
func (a *App) syncTargets(c config.Config) []syncTarget {
	hosts := make([]string, 0, len(c.Sync.Peers))
	for h := range c.Sync.Peers {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	var out []syncTarget
	for _, h := range hosts {
		if h == a.Host {
			continue
		}
		t := syncTarget{Host: h, URL: c.Sync.Peers[h]}
		if c.Sync.HubMode() {
			if a.Host == c.Sync.Hub {
				continue
			}
			t.Fallback = h != c.Sync.Hub
		}
		out = append(out, t)
	}
	return out
}

// syncLive reports whether events written here reach host through the sync
// within seconds: this desk exchanged with it (either side asking) within
// syncLiveFor and its last try did not fail, or, in hub mode, it is a peer
// and the hub is live. Otherwise the old ssh push is the way.
func (a *App) syncLive(host string) bool {
	c, err := a.config()
	if err != nil || len(c.Sync.Peers) == 0 || host == "" || host == a.Host {
		return false
	}
	if _, ok := c.Sync.Peers[host]; !ok {
		return false
	}
	st, err := a.store()
	if err != nil {
		return false
	}
	live := func(h string) bool {
		p, err := st.PeerState(h)
		if err != nil || p.OK == "" || p.Error != "" {
			return false
		}
		t, err := time.Parse(time.RFC3339, p.OK)
		return err == nil && a.Now().Sub(t) < syncLiveFor
	}
	if live(host) {
		return true
	}
	return c.Sync.HubMode() && a.Host != c.Sync.Hub && host != c.Sync.Hub && live(c.Sync.Hub)
}

// syncPeer talks to one peer's desk server.
type syncPeer struct {
	a     *App
	t     syncTarget
	token string
	hc    *http.Client
}

func (a *App) syncPeerFor(t syncTarget, token string) *syncPeer {
	hc := a.HTTP
	if hc == nil {
		hc = &http.Client{}
	}
	return &syncPeer{a: a, t: t, token: token, hc: hc}
}

func (p *syncPeer) do(ctx context.Context, method, path string, q url.Values, body io.Reader, ctype string, out any) error {
	u := strings.TrimRight(p.t.URL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("X-Agent-Desk-Host", p.a.Host)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := p.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		var e struct{ Error string }
		msg := strings.TrimSpace(string(b))
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return fmt.Errorf("%s: %s", resp.Status, msg)
	}
	switch o := out.(type) {
	case nil:
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	case io.Writer:
		_, err = io.Copy(o, resp.Body)
		return err
	default:
		return json.NewDecoder(resp.Body).Decode(out)
	}
}

// syncPushBody is what POST /api/sync/events takes.
type syncPushBody struct {
	Host   string        `json:"host"`
	Events []store.Event `json:"events"`
}

// syncReply is what both directions answer: who answered, and their desk.
type syncReply struct {
	Host  string `json:"host"`
	Desk  string `json:"desk"`
	Kinds string `json:"kinds"`
	Added int    `json:"added"`
	// A read's: the answering desk's newest rowid, the rowid of the last
	// event sent (the next cursor), and whether more follow.
	Max    int64         `json:"max"`
	Seq    int64         `json:"seq"`
	More   bool          `json:"more"`
	Events []store.Event `json:"events"`
}

// key is what the cursors with this peer are relative to: its desk, the
// kinds it knows, and the kinds this desk knows. When any of them changes,
// both cursors start over.
func (r syncReply) key() string { return r.Desk + "/" + r.Kinds + "/" + kindsStamp() }

// push sends the peer every event inserted here after its cursor, and
// returns how many were new to it and whether any carried attachments.
func (p *syncPeer) push(ctx context.Context) (sent int, media bool, err error) {
	st := p.a.st
	for range 10000 {
		state, err := st.PeerState(p.t.Host)
		if err != nil {
			return sent, media, err
		}
		evs, last, err := st.EventsAfter(state.Pushed, syncBatch)
		if err != nil {
			return sent, media, err
		}
		n := len(evs)
		if n == 0 && state.Desk != "" {
			return sent, media, nil
		}
		if state.Pushed > 0 {
			// Events written on the peer came from it: leave them out. A
			// first or a restarted push (cursor 0) sends everything.
			kept := evs[:0]
			for _, e := range evs {
				if e.Host != p.t.Host {
					kept = append(kept, e)
				}
			}
			evs = kept
			if len(evs) == 0 {
				if err := st.SetPeerCursor(p.t.Host, "pushed", last, state.Desk); err != nil {
					return sent, media, err
				}
				if n < syncBatch {
					return sent, media, nil
				}
				continue
			}
		}
		if evs == nil {
			evs = []store.Event{} // a first exchange still learns the peer's desk
		}
		body, err := json.Marshal(syncPushBody{Host: p.a.Host, Events: evs})
		if err != nil {
			return sent, media, err
		}
		var r syncReply
		if err := p.do(ctx, "POST", "/api/sync/events", nil, bytes.NewReader(body), "application/json", &r); err != nil {
			return sent, media, err
		}
		if reset, err := st.AdoptPeerDesk(p.t.Host, r.key()); err != nil || reset {
			if err != nil {
				return sent, media, err
			}
			continue // the peer's desk is not the one the cursor was for: start over
		}
		if err := st.SetPeerCursor(p.t.Host, "pushed", last, r.key()); err != nil {
			return sent, media, err
		}
		sent += r.Added
		for _, e := range evs {
			media = media || len(mediaRefs(e)) > 0
		}
		if n < syncBatch {
			return sent, media, nil
		}
	}
	return sent, media, nil
}

// pull takes in every event the peer inserted after this desk's cursor. With
// wait, a first read finding nothing new waits on the peer that long.
func (p *syncPeer) pull(ctx context.Context, wait time.Duration) (added []store.Event, err error) {
	st := p.a.st
	for round := range 10000 {
		state, err := st.PeerState(p.t.Host)
		if err != nil {
			return added, err
		}
		q := url.Values{"after": {strconv.FormatInt(state.Pulled, 10)}, "limit": {strconv.Itoa(syncBatch)}}
		if round == 0 && wait > 0 {
			q.Set("wait", strconv.Itoa(int(wait/time.Second)))
		}
		var r syncReply
		if err := p.do(ctx, "GET", "/api/sync/events", q, nil, "", &r); err != nil {
			return added, err
		}
		got, err := st.ImportEvents(r.Events)
		if err != nil {
			return added, err
		}
		added = append(added, got...)
		if reset, err := st.AdoptPeerDesk(p.t.Host, r.key()); err != nil || reset {
			if err != nil {
				return added, err
			}
			continue
		}
		if r.Max < state.Pulled {
			// Its desk was put back from an older copy: read it all again.
			if err := st.ResetPeer(p.t.Host); err != nil {
				return added, err
			}
			continue
		}
		if err := st.SetPeerCursor(p.t.Host, "pulled", r.Seq, r.key()); err != nil {
			return added, err
		}
		if !r.More {
			return added, nil
		}
	}
	return added, nil
}

func mediaRefs(e store.Event) []media.Ref { return media.Of(e) }

// exchangeMedia sends the peer the attachments this desk wants and it
// lacks, and fetches those it has and this desk lacks. Best effort.
func (p *syncPeer) exchangeMedia(ctx context.Context) (got, sent int, err error) {
	want, err := p.a.wanted()
	if err != nil || len(want) == 0 {
		return 0, 0, err
	}
	var list struct {
		Files []string `json:"files"`
	}
	if err := p.do(ctx, "GET", "/api/sync/media", nil, nil, "", &list); err != nil {
		return 0, 0, err
	}
	theirs := map[string]bool{}
	for _, f := range list.Files {
		theirs[f] = true
	}
	var errs []string
	for _, f := range want {
		local := filepath.Join(media.Dir(p.a.Home), f)
		_, statErr := os.Stat(local)
		have := statErr == nil
		switch {
		case have && !theirs[f]:
			src, err := os.Open(local)
			if err != nil {
				continue
			}
			err = p.do(ctx, "PUT", "/api/sync/media/"+f, nil, src, "application/octet-stream", nil)
			src.Close()
			if err != nil {
				errs = append(errs, fmt.Sprintf("sending %s: %v", f, err))
			} else {
				sent++
			}
		case !have && theirs[f]:
			var buf bytes.Buffer
			if err := p.do(ctx, "GET", "/api/sync/media/"+f, nil, nil, "", &buf); err != nil {
				errs = append(errs, fmt.Sprintf("fetching %s: %v", f, err))
				continue
			}
			if err := media.Put(p.a.Home, f, &buf); err != nil {
				errs = append(errs, fmt.Sprintf("storing %s: %v", f, err))
				continue
			}
			got++
		}
	}
	if len(errs) > 0 {
		return got, sent, errors.New(strings.Join(errs, "; "))
	}
	return got, sent, nil
}

// syncOnce exchanges once with each peer: what `sync now` runs. It returns
// the events taken in, a line per peer that worked, and an error naming
// each peer that did not.
func (a *App) syncOnce(ctx context.Context, only string) ([]store.Event, []string, error) {
	c, err := a.config()
	if err != nil {
		return nil, nil, err
	}
	st, err := a.store()
	if err != nil {
		return nil, nil, err
	}
	targets := a.syncTargets(c)
	if len(targets) == 0 {
		if len(c.Sync.Peers) > 0 && c.Sync.HubMode() && a.Host == c.Sync.Hub {
			return nil, nil, errors.New("this machine is the hub: the others sync with it, it syncs with nobody")
		}
		return nil, nil, errors.New("no peers to sync with: name them in [sync.peers] in the config")
	}
	if err := a.syncKindsCheck(); err != nil {
		return nil, nil, err
	}
	token, err := a.syncToken()
	if err != nil {
		return nil, nil, err
	}
	var all []store.Event
	var lines, failed []string
	found := false
	for _, t := range targets {
		if only != "" && t.Host != only {
			continue
		}
		found = true
		p := a.syncPeerFor(t, token)
		sent, _, err := p.push(ctx)
		var added []store.Event
		if err == nil {
			added, err = p.pull(ctx, 0)
		}
		if err == nil {
			// Again, in case the read found the peer's desk replaced, which
			// starts the sending over.
			var more int
			more, _, err = p.push(ctx)
			sent += more
		}
		now := a.Now().Format(time.RFC3339)
		if err != nil {
			_ = st.PeerResult(t.Host, now, err.Error())
			failed = append(failed, fmt.Sprintf("syncing with %s: %v", t.Host, err))
			continue
		}
		_ = st.PeerResult(t.Host, now, "")
		got, gave, merr := p.exchangeMedia(ctx)
		line := fmt.Sprintf("%s: sent %d, took in %d", t.Host, sent, len(added))
		if got+gave > 0 {
			line += fmt.Sprintf("; attachments: fetched %d, sent %d", got, gave)
		}
		if merr != nil {
			line += "; attachments: " + merr.Error()
		}
		lines = append(lines, line)
		all = append(all, added...)
	}
	if !found {
		return nil, nil, fmt.Errorf("%s is not a peer this machine syncs with", only)
	}
	if len(failed) > 0 {
		return all, lines, errors.New(strings.Join(failed, "\n"))
	}
	return all, lines, nil
}

// syncKindsCheck starts every peer over once this binary knows other kinds
// than the one that synced last, to take in the events it left out.
func (a *App) syncKindsCheck() error {
	st, err := a.store()
	if err != nil {
		return err
	}
	changed, err := st.MetaSwap("kinds", kindsStamp())
	if err != nil || !changed {
		return err
	}
	peers, err := st.Peers()
	if err != nil {
		return err
	}
	for _, p := range peers {
		if err := st.ResetPeer(p.Host); err != nil {
			return err
		}
	}
	return nil
}

// --- the server side ---------------------------------------------------------

// syncAuth names the peer a sync request comes from, or says why it is
// refused.
func (s *server) syncAuth(r *http.Request) (string, error) {
	host := r.Header.Get("X-Agent-Desk-Host")
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	sec, err := s.a.loadSyncSecrets()
	if err != nil {
		return "", err
	}
	want, ok := sec.Trusted[host]
	if host == "" || tok == "" || !ok || subtle.ConstantTimeCompare([]byte(tokenHash(tok)), []byte(want)) != 1 {
		return "", fmt.Errorf("%q is not a desk this one syncs with; on %s run `agent-desk sync trust %s` with that machine's token (`agent-desk sync token` there)",
			host, s.a.Host, host)
	}
	return host, nil
}

func (s *server) syncReplyBase() (syncReply, error) {
	desk, err := s.a.st.DeskID()
	return syncReply{Host: s.a.Host, Desk: desk, Kinds: kindsStamp()}, err
}

// apiSyncPull: GET /api/sync/events?after=N&limit=M&wait=S, the events this
// desk inserted after rowid N, waiting up to S seconds for one.
func (s *server) apiSyncPull(w http.ResponseWriter, r *http.Request) {
	host, err := s.syncAuth(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	q := r.URL.Query()
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 2000 {
		limit = syncBatch
	}
	wait, _ := strconv.Atoi(q.Get("wait"))
	wait = max(0, min(wait, 30))
	st := s.a.st
	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	_ = st.PeerResult(host, s.a.Now().Format(time.RFC3339), "")
	for {
		evs, last, err := st.EventsAfter(after, limit)
		if err != nil {
			jsonError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(evs) > 0 || !time.Now().Before(deadline) {
			rep, err := s.syncReplyBase()
			if err != nil {
				jsonError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if rep.Max, err = st.MaxSeq(); err != nil {
				jsonError(w, http.StatusInternalServerError, err.Error())
				return
			}
			rep.Seq, rep.More, rep.Events = last, rep.Max > last, evs
			if rep.Events == nil {
				rep.Events = []store.Event{}
			}
			writeJSON(w, rep)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-s.closing:
			deadline = time.Now() // answer now, with nothing
		case <-time.After(400 * time.Millisecond):
		}
	}
}

// apiSyncPush: POST /api/sync/events, events a peer sends. The ones new here
// are announced as imported (this machine's notifications for them) and
// delivered if their sessions are here.
func (s *server) apiSyncPush(w http.ResponseWriter, r *http.Request) {
	host, err := s.syncAuth(r)
	if err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	var body syncPushBody
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<20)).Decode(&body); err != nil {
		jsonError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	app, _, errb := s.userApp()
	added, err := app.st.ImportEvents(body.Events)
	if err != nil {
		jsonError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = app.st.PeerResult(host, app.Now().Format(time.RFC3339), "")
	s.syncTookIn(app, added)
	if n := strings.TrimSpace(errb.String()); n != "" {
		fmt.Fprintln(s.logger, n)
	}
	rep, err := s.syncReplyBase()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rep.Added = len(added)
	writeJSON(w, rep)
}

// syncTookIn raises this machine's notifications for events another desk
// sent, and wakes the send queue for the answers now this machine's to
// deliver.
func (s *server) syncTookIn(app *App, added []store.Event) {
	if len(added) == 0 {
		return
	}
	app.announce(added, true, false)
	s.wakeSendQueue()
}

// sendFiles stores files on the peer that it lacks (an action's
// attachments, stoppedsync.go).
func (p *syncPeer) sendFiles(ctx context.Context, files []media.Ref) error {
	for _, r := range files {
		if err := p.do(ctx, "HEAD", "/api/sync/media/"+r.File(), nil, nil, "", nil); err == nil {
			continue
		}
		src, err := os.Open(r.Path(p.a.Home))
		if err != nil {
			return fmt.Errorf("%s: %v", r.Name, err)
		}
		err = p.do(ctx, "PUT", "/api/sync/media/"+r.File(), nil, src, "application/octet-stream", nil)
		src.Close()
		if err != nil {
			return fmt.Errorf("%s: %v", r.Name, err)
		}
	}
	return nil
}

// fetchFiles copies from the peer the files this desk lacks.
func (p *syncPeer) fetchFiles(ctx context.Context, files []media.Ref) error {
	for _, r := range files {
		if !media.ValidFile(r.File()) {
			return fmt.Errorf("%q is not a media file", r.Name)
		}
		if _, err := os.Stat(r.Path(p.a.Home)); err == nil {
			continue
		}
		var buf bytes.Buffer
		if err := p.do(ctx, "GET", "/api/sync/media/"+r.File(), nil, nil, "", &buf); err != nil {
			return fmt.Errorf("%s: %v", r.Name, err)
		}
		if err := media.Put(p.a.Home, r.File(), &buf); err != nil {
			return fmt.Errorf("%s: %v", r.Name, err)
		}
	}
	return nil
}

// apiSyncMedia: GET /api/sync/media lists the attachments here; GET and PUT
// /api/sync/media/{file} read and store one (Put checks its hash).
func (s *server) apiSyncMedia(w http.ResponseWriter, r *http.Request) {
	if _, err := s.syncAuth(r); err != nil {
		jsonError(w, http.StatusUnauthorized, err.Error())
		return
	}
	file := r.PathValue("file")
	switch {
	case file == "" && r.Method == http.MethodGet:
		files, err := media.List(s.a.Home)
		if err != nil {
			jsonError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if files == nil {
			files = []string{}
		}
		writeJSON(w, map[string][]string{"files": files})
	case !media.ValidFile(file):
		jsonError(w, http.StatusBadRequest, "not a media file name")
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		f, err := os.Open(filepath.Join(media.Dir(s.a.Home), file))
		if err != nil {
			jsonError(w, http.StatusNotFound, "no such file here")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.Copy(w, f)
	case r.Method == http.MethodPut:
		if err := media.Put(s.a.Home, file, http.MaxBytesReader(w, r.Body, media.MaxAny+1)); err != nil {
			jsonError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		s.wakeSendQueue() // an answer may have waited for this file
		writeJSON(w, map[string]string{})
	default:
		jsonError(w, http.StatusMethodNotAllowed, "GET or PUT")
	}
}

// --- the server's loop -------------------------------------------------------

// syncLoop runs, for each peer, a sender and a reader until ctx ends. Only
// the server that claimed the desk (claimDesk) runs it, so a second one on
// the same desk (a test copy, a stale one) leaves the job to the first.
func (s *server) syncLoop(ctx context.Context) {
	c, err := s.a.config()
	if err != nil {
		return
	}
	targets := s.a.syncTargets(c)
	if len(targets) == 0 {
		return
	}
	if err := s.a.syncKindsCheck(); err != nil {
		fmt.Fprintf(s.logger, "agent-desk: sync: %v\n", err)
	}
	token, err := s.a.syncToken()
	if err != nil {
		fmt.Fprintf(s.logger, "agent-desk: sync: %v\n", err)
		return
	}
	hub := ""
	if c.Sync.HubMode() {
		hub = c.Sync.Hub
	}
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.Host
		go s.syncPeerLoop(ctx, t, token, hub, true)
		go s.syncPeerLoop(ctx, t, token, hub, false)
		go s.stoppedPeerLoop(ctx, t, token, hub)
	}
	fmt.Fprintf(s.logger, "agent-desk: syncing with %s\n", strings.Join(names, ", "))
	<-ctx.Done()
}

// syncPeerLoop sends (send) or reads, with one peer, until ctx ends. A
// fallback peer is left alone while the hub answers.
func (s *server) syncPeerLoop(ctx context.Context, t syncTarget, token, hub string, send bool) {
	backoff := time.Duration(0)
	lastMedia := time.Time{}
	failing := false
	sleep := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	for ctx.Err() == nil {
		app, _, errb := s.userApp()
		st := app.st
		if t.Fallback && hub != "" && app.syncLive(hub) {
			if !sleep(5 * time.Second) {
				return
			}
			continue
		}
		p := app.syncPeerFor(t, token)
		var err error
		moved, withMedia := false, false
		if send {
			var max int64
			var state store.Peer
			if max, err = st.MaxSeq(); err == nil {
				state, err = st.PeerState(t.Host)
			}
			if err == nil && (max > state.Pushed || state.Desk == "") {
				var n int
				n, withMedia, err = p.push(ctx)
				moved = n > 0
			}
		} else {
			rctx, cancel := context.WithTimeout(ctx, syncWait+30*time.Second)
			var added []store.Event
			added, err = p.pull(rctx, syncWait)
			cancel()
			moved = len(added) > 0
			for _, e := range added {
				withMedia = withMedia || len(mediaRefs(e)) > 0
			}
			s.syncTookIn(app, added)
		}
		if ctx.Err() != nil {
			return
		}
		now := app.Now()
		if err != nil {
			_ = st.PeerResult(t.Host, now.Format(time.RFC3339), err.Error())
			if !failing {
				fmt.Fprintf(s.logger, "agent-desk: sync with %s: %v (retrying)\n", t.Host, err)
			}
			failing = true
			backoff = min(max(2*backoff, 2*time.Second), syncMaxBackoff)
			if !sleep(backoff) {
				return
			}
			continue
		}
		if failing {
			fmt.Fprintf(s.logger, "agent-desk: sync with %s works again\n", t.Host)
		}
		failing, backoff = false, 0
		_ = st.PeerResult(t.Host, now.Format(time.RFC3339), "")
		if withMedia || (send && now.Sub(lastMedia) > syncMediaEvery) {
			lastMedia = now
			got, _, merr := p.exchangeMedia(ctx)
			if merr != nil {
				fmt.Fprintf(s.logger, "agent-desk: sync attachments with %s: %v\n", t.Host, merr)
			}
			if got > 0 {
				s.wakeSendQueue()
			}
		}
		if n := strings.TrimSpace(errb.String()); n != "" {
			fmt.Fprintln(s.logger, n)
		}
		if send && !moved && !sleep(syncPushPoll) {
			return
		}
	}
}

// --- the command -------------------------------------------------------------

func (a *App) cmdSync(args []string) error {
	o, err := parse(args, nil, nil, 0, 2)
	if err != nil {
		return err
	}
	sub := "status"
	if len(o.pos) > 0 {
		sub = o.pos[0]
	}
	arg := ""
	if len(o.pos) > 1 {
		arg = o.pos[1]
	}
	switch sub {
	case "status":
		return a.syncStatus()
	case "now":
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		added, lines, err := a.syncOnce(ctx, arg)
		for _, l := range lines {
			fmt.Fprintln(a.Stdout, l)
		}
		if len(added) > 0 {
			a.announce(added, true, false)
			if _, derr := a.deliver(""); derr != nil && err == nil {
				err = derr
			}
		}
		return err
	case "token":
		t, err := a.syncToken()
		if err != nil {
			return err
		}
		fmt.Fprintln(a.Stdout, t)
		return nil
	case "trust":
		if arg == "" {
			return usagef("sync trust <host>, with that machine's token on stdin")
		}
		b, err := io.ReadAll(io.LimitReader(a.Stdin, 4096))
		if err != nil {
			return err
		}
		tok := strings.TrimSpace(string(b))
		if tok == "" {
			return usagef("sync trust %s reads %s's token on stdin (`agent-desk sync token` there)", arg, arg)
		}
		s, err := a.loadSyncSecrets()
		if err != nil {
			return err
		}
		if s.Trusted == nil {
			s.Trusted = map[string]string{}
		}
		s.Trusted[arg] = tokenHash(tok)
		if err := a.saveSyncSecrets(s); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "This desk now takes sync requests from %s.\n", arg)
		return nil
	case "untrust":
		if arg == "" {
			return usagef("sync untrust <host>")
		}
		s, err := a.loadSyncSecrets()
		if err != nil {
			return err
		}
		if _, ok := s.Trusted[arg]; !ok {
			return fmt.Errorf("%s is not trusted here", arg)
		}
		delete(s.Trusted, arg)
		if err := a.saveSyncSecrets(s); err != nil {
			return err
		}
		fmt.Fprintf(a.Stdout, "This desk no longer takes sync requests from %s.\n", arg)
		return nil
	case "reset":
		st, err := a.store()
		if err != nil {
			return err
		}
		peers, err := st.Peers()
		if err != nil {
			return err
		}
		n := 0
		for _, p := range peers {
			if arg == "" || p.Host == arg {
				if err := st.ResetPeer(p.Host); err != nil {
					return err
				}
				n++
			}
		}
		if n == 0 {
			return fmt.Errorf("no sync state for %q", arg)
		}
		fmt.Fprintf(a.Stdout, "The next sync sends and reads everything again (%d peer(s)).\n", n)
		return nil
	}
	return usagef("sync [status] | sync now [<host>] | sync token | sync trust <host> | sync untrust <host> | sync reset [<host>]")
}

// syncState is how this desk syncs, with no secrets: what `sync status`
// prints and GET /api/sync returns. Both build it here, so the two cannot
// disagree.
type syncState struct {
	// Mode is off (no [sync.peers]), hub or peers.
	Mode string `json:"mode"`
	Host string `json:"host"`
	Hub  string `json:"hub,omitempty"`
	// Syncs: this machine's desk server syncs with peers itself. The hub
	// only answers the others.
	Syncs bool `json:"syncs"`
	// Config is the file that holds [sync], with the home directory as ~
	// ("" for a scratch desk, which reads no config).
	Config string `json:"config,omitempty"`
	// Server is the desk server that claimed this desk, nil when none runs.
	Server *serving `json:"server"`
	// Seq is this desk's newest event (a rowid), what Pushed counts in.
	Seq   int64           `json:"seq"`
	Now   string          `json:"now"`
	Peers []syncPeerState `json:"peers"`
}

// syncPeerState is one peer: named in [sync.peers], or known to the store
// from an exchange (a peer since removed from the config).
type syncPeerState struct {
	Host string `json:"host"`
	URL  string `json:"url,omitempty"` // "" when not in [sync.peers]
	// Role is what it is to this machine: hub (this machine syncs with
	// it), fallback (synced with only while the hub is away), peer (peers
	// mode), client (it syncs with this machine, the hub), or "" when it
	// is not in [sync.peers].
	Role string `json:"role"`
	// Trusted: this desk takes its requests (`sync trust`).
	Trusted bool `json:"trusted"`
	// State is live (an exchange within syncLiveFor, either side asking),
	// idle (an older one), failing (this machine's last try failed) or
	// never.
	State        string `json:"state"`
	LastOK       string `json:"last_ok,omitempty"`
	Error        string `json:"error,omitempty"`
	FailingSince string `json:"failing_since,omitempty"`
	// The cursors: this desk's events up to Pushed were sent to it, and
	// its events up to Pulled (its own rowids) were read.
	Pushed int64 `json:"pushed"`
	Pulled int64 `json:"pulled"`
}

func (a *App) syncState() (syncState, error) {
	c, err := a.config()
	if err != nil {
		return syncState{}, err
	}
	st, err := a.store()
	if err != nil {
		return syncState{}, err
	}
	now := a.Now()
	s := syncState{Mode: "off", Host: a.Host, Now: now.Format(time.RFC3339), Peers: []syncPeerState{}}
	if len(c.Sync.Peers) > 0 {
		s.Mode = "peers"
		if c.Sync.HubMode() {
			s.Mode, s.Hub = "hub", c.Sync.Hub
		}
	}
	targets := a.syncTargets(c)
	s.Syncs = len(targets) > 0
	if !a.foreignStore() {
		s.Config = config.Path(a.Env.Getenv, a.Env.Home)
		if home := a.Env.Home; home != "" {
			if rest, ok := strings.CutPrefix(s.Config, home+string(filepath.Separator)); ok {
				s.Config = filepath.Join("~", rest)
			}
		}
	}
	if srv, ok := a.deskServer(); ok {
		s.Server = &srv
	}
	s.Seq, _ = st.MaxSeq()
	roles := map[string]string{}
	for h := range c.Sync.Peers {
		roles[h] = "client" // on the hub; the targets below say otherwise
	}
	for _, t := range targets {
		switch {
		case s.Mode == "peers":
			roles[t.Host] = "peer"
		case t.Fallback:
			roles[t.Host] = "fallback"
		default:
			roles[t.Host] = "hub"
		}
	}
	sec, _ := a.loadSyncSecrets()
	known := map[string]store.Peer{}
	peers, _ := st.Peers()
	for _, p := range peers {
		known[p.Host] = p
	}
	hosts := make([]string, 0, len(c.Sync.Peers))
	for h := range c.Sync.Peers {
		hosts = append(hosts, h)
	}
	for h := range known {
		if _, ok := c.Sync.Peers[h]; !ok {
			hosts = append(hosts, h)
		}
	}
	sort.Strings(hosts)
	for _, h := range hosts {
		if h == a.Host {
			continue
		}
		p := known[h]
		ps := syncPeerState{Host: h, URL: c.Sync.Peers[h], Role: roles[h], LastOK: p.OK,
			Error: p.Error, FailingSince: p.Failing, Pushed: p.Pushed, Pulled: p.Pulled}
		_, ps.Trusted = sec.Trusted[h]
		switch {
		case p.Error != "":
			ps.State = "failing"
		case p.OK == "":
			ps.State = "never"
		default:
			ps.State = "idle"
			if t, err := time.Parse(time.RFC3339, p.OK); err == nil && now.Sub(t) < syncLiveFor {
				ps.State = "live"
			}
		}
		s.Peers = append(s.Peers, ps)
	}
	return s, nil
}

// syncStatus prints the mode, each peer and how syncing with it goes.
func (a *App) syncStatus() error {
	s, err := a.syncState()
	if err != nil {
		return err
	}
	switch s.Mode {
	case "off":
		fmt.Fprintln(a.Stdout, "Sync is off: no [sync.peers] in the config.")
	case "hub":
		role := "syncs with the hub, and with the other peers while the hub is away"
		if s.Host == s.Hub {
			role = "is the hub: the others sync with it"
		}
		fmt.Fprintf(a.Stdout, "Mode: hub (%s); this machine (%s) %s.\n", s.Hub, s.Host, role)
	default:
		fmt.Fprintf(a.Stdout, "Mode: peers; this machine (%s) syncs with every other.\n", s.Host)
	}
	if srv := s.Server; srv != nil {
		what := "serves this desk and syncs it"
		if s.Mode != "off" && !s.Syncs {
			what = "serves this desk and answers the others' syncs"
		}
		fmt.Fprintf(a.Stdout, "A desk server here (pid %d, %s) %s.\n", srv.PID, srv.Listen, what)
	} else if s.Syncs {
		fmt.Fprintln(a.Stdout, "No desk server runs here, so nothing syncs this desk until one does "+
			"(agent-desk host), or until agent-desk sync now.")
	}
	for _, p := range s.Peers {
		line := "  " + p.Host
		if p.URL != "" {
			line += " (" + p.URL + ")"
		} else {
			line += " (not in [sync.peers])"
		}
		switch p.State {
		case "failing":
			line += ": failing since " + a.syncWhen(p.FailingSince) + ": " + p.Error
			if p.LastOK != "" {
				line += "; last worked " + a.syncWhen(p.LastOK)
			}
		case "never":
			line += ": never synced"
		default:
			line += ": last exchange " + a.syncWhen(p.LastOK)
		}
		if !p.Trusted {
			line += "; its requests are refused here until `agent-desk sync trust " + p.Host + "`"
		}
		fmt.Fprintln(a.Stdout, line)
	}
	return nil
}

// apiSyncState: GET /api/sync, how this desk syncs (syncState), for the
// dashboard's Sync page.
func (s *server) apiSyncState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	state, err := s.a.syncState()
	s.mu.Unlock()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, state)
}

func (a *App) syncWhen(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ts
	}
	d := a.Now().Sub(t).Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%s (%ds ago)", t.Local().Format("15:04:05"), int(d.Seconds()))
	}
	return fmt.Sprintf("%s (%s ago)", t.Local().Format("01-02 15:04"), d.Round(time.Minute))
}
