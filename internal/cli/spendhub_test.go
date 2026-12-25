package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// Fake figures only. host-b's Spend page shows the hub's account-wide
// readings: OpenRouter's activity days and balance, the plan's exact quota;
// its own OpenCode calls stay its own. With the hub away it shows its own
// figures and says so.
func TestSpendShowsTheHubsFigures(t *testing.T) {
	h := newHarness(t)
	hb := *h
	hb.desk, hb.host, hb.home = filepath.Join(t.TempDir(), "desk-b"), "host-b", filepath.Join(t.TempDir(), "home-b")
	hb.paseo = filepath.Join(hb.home, ".paseo")

	hubDoc := `{"days":7,"since":"2026-01-01","timezone":"UTC","rows":[
	  {"date":"2026-01-05","provider":"openrouter","model":"m","cost":9},
	  {"date":"2026-01-07","provider":"openrouter","model":"m","cost":1}],
	 "sources":[{"provider":"openrouter","source":"openrouter-activity","from":"2026-01-01","through":"2026-01-06"},
	            {"provider":"plan","source":"opencode-db"}],
	 "seats":[{"name":"openrouter","label":"OpenRouter","verdict":"usable","credit":{"total":40,"used":30,"remaining":10,"spent_today":5}},
	          {"name":"plan","label":"Token Plan","verdict":"blocked","quota":{"label":"Token Plan monthly Credits","used_percent":100,"source":"seat-api","text":"100 of 100 Credits used"}},
	          {"name":"other","label":"Other","verdict":"usable"},
	          {"name":"openai-api","label":"OpenAI API","verdict":"usable","credit":{"total":50,"used":12,"remaining":38},
	           "balance":{"exact":false,"entered":50,"at":1700000000},"credentials":["openai-admin","openai-balance"]}]}`
	localDoc := `{"days":7,"since":"2026-01-01","timezone":"UTC","rows":[
	  {"date":"2026-01-05","provider":"openrouter","model":"m","cost":2},
	  {"date":"2026-01-07","provider":"openrouter","model":"m","cost":3},
	  {"date":"2026-01-05","provider":"plan","model":"p","cost":0,"input_tokens":7}],
	 "sources":[{"provider":"openrouter","source":"opencode-db"},{"provider":"plan","source":"opencode-db"}],
	 "seats":[{"name":"openrouter","label":"OpenRouter","verdict":"usable","credit":{"total":40,"used":29,"remaining":11,"spent_today":2}},
	          {"name":"plan","label":"Token Plan","verdict":"usable"},
	          {"name":"openai-api","label":"OpenAI API","verdict":"unknown","credentials":["openai-admin"]}]}`
	serve := func(doc string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/spend" {
				http.NotFound(w, r)
				return
			}
			w.Write([]byte(doc))
		}
	}
	var hdA http.Handler
	tsA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdA.ServeHTTP(w, r) }))
	defer tsA.Close()
	syncCfg := "[sync]\nmode = \"hub\"\nhub = \"host-a\"\n[sync.peers]\nhost-a = \"" + tsA.URL + "/\"\nhost-b = \"http://127.0.0.1:9/\"\n"
	writeSyncConfig(t, h, fmt.Sprintf("[keeper]\nsocket = %q\n", fakeKeeperSocket(t, serve(hubDoc)))+syncCfg)
	writeSyncConfig(t, &hb, fmt.Sprintf("[keeper]\nsocket = %q\n", fakeKeeperSocket(t, serve(localDoc)))+syncCfg)
	_, hdA = testServer(t, h)
	_, hdB := testServer(t, &hb)
	h.ok(nil, hb.ok(nil, "", "sync", "token"), "sync", "trust", "host-b")

	type doc struct {
		Available bool
		Hub       *spendHub
		Spend     struct {
			Rows []struct {
				Date, Provider string
				Cost           float64
			}
			Sources []map[string]any
			Seats   []map[string]any
		}
	}
	get := func(hd http.Handler) doc {
		t.Helper()
		_, body, _ := do(t, hd, "GET", "/api/spend?days=7", "", nil)
		var d doc
		must(t, json.Unmarshal([]byte(body), &d))
		return d
	}
	// The hub shows its own document, as before.
	if d := get(hdA); d.Hub != nil || len(d.Spend.Seats) != 4 {
		t.Fatalf("the hub: %+v", d)
	}
	d := get(hdB)
	if !d.Available || d.Hub == nil || !d.Hub.OK || d.Hub.Host != "host-a" {
		t.Fatalf("hub figures: %+v", d.Hub)
	}
	got := map[string]float64{}
	for _, r := range d.Spend.Rows {
		got[r.Date+" "+r.Provider] += r.Cost
	}
	// Activity days: the hub's whole account, not added to this machine's;
	// today: this machine's calls; the plan's rows: this machine's.
	want := map[string]float64{"2026-01-05 openrouter": 9, "2026-01-07 openrouter": 3, "2026-01-05 plan": 0}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("rows %v, want %v", got, want)
	}
	if s := d.Spend.Sources[0]; s["source"] != "openrouter-activity" || s["host"] != "host-a" {
		t.Errorf("source %v", s)
	}
	seat := map[string]map[string]any{}
	for _, s := range d.Spend.Seats {
		seat[s["name"].(string)] = s
	}
	c := seat["openrouter"]["credit"].(map[string]any)
	if c["remaining"] != 10.0 || c["spent_today"] != 5.0 || seat["openrouter"]["from"] != "host-a" {
		t.Errorf("the hub's credit, whole: %v", seat["openrouter"])
	}
	if q, _ := seat["plan"]["quota"].(map[string]any); q == nil || q["source"] != "seat-api" || seat["plan"]["verdict"] != "blocked" {
		t.Errorf("plan quota from the hub: %v", seat["plan"])
	}
	// OpenAI's credit comes with what it is counted from, and its tile here
	// offers what the hub's does.
	oa := seat["openai-api"]
	if b, _ := oa["balance"].(map[string]any); b == nil || b["entered"] != 50.0 || oa["from"] != "host-a" ||
		fmt.Sprint(oa["credentials"]) != "[openai-admin openai-balance]" {
		t.Errorf("OpenAI's credit from the hub: %v", oa)
	}
	if _, ok := seat["other"]; ok {
		t.Error("a hub seat with nothing account-wide is not added")
	}

	// The hub away: this machine's own figures, said plainly, at once.
	tsA.Close()
	d = get(hdB)
	if !d.Available || d.Hub == nil || d.Hub.OK || d.Hub.Message != "host-a unreachable, showing this Mac's own figures (no answer)" ||
		len(d.Spend.Rows) != 3 || d.Spend.Seats[0]["from"] != nil {
		t.Errorf("hub away: %+v", d)
	}
}

// The hub's notice (why its key reads no Credits) reaches the tile of a seat
// that has neither credit nor quota from the hub.
func TestMergeHubSpendNotice(t *testing.T) {
	local := spendResponse{Available: true, Spend: json.RawMessage(`{"days":7,"since":"2026-12-01","rows":[],"sources":[],
		"seats":[{"id":"opencode:alibaba","name":"alibaba","label":"Token Plan","verdict":"usable","credentials":["alibaba-accesskey"]}]}`)}
	hub := json.RawMessage(`{"days":7,"since":"2026-12-01","rows":[],"sources":[],
		"seats":[{"id":"opencode:alibaba","name":"alibaba","label":"Token Plan","verdict":"usable","notice":"no Team seat"}]}`)
	out, err := mergeHubSpend(local, hub, "hubmac")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Seats []map[string]any `json:"seats"`
	}
	if err := json.Unmarshal(out.Spend, &doc); err != nil || len(doc.Seats) != 1 ||
		doc.Seats[0]["notice"] != "no Team seat" || doc.Seats[0]["from"] != "hubmac" {
		t.Fatalf("merged: %s", out.Spend)
	}
}

// A sign-in the hub's seat needs runs on the hub; one this machine's seat
// needs is dropped once the hub reads the plan itself.
func TestMergeHubSpendLogin(t *testing.T) {
	seats := func(out spendResponse) []map[string]any {
		var doc struct {
			Seats []map[string]any `json:"seats"`
		}
		must(t, json.Unmarshal(out.Spend, &doc))
		return doc.Seats
	}
	local := func() spendResponse {
		return spendResponse{Available: true, Spend: json.RawMessage(`{"days":7,"since":"2026-12-01","rows":[],"sources":[],
			"seats":[{"id":"opencode:alibaba","name":"alibaba","label":"Token Plan","verdict":"blocked","login":"alibaba-cli"}]}`)}
	}
	hub := json.RawMessage(`{"days":7,"since":"2026-12-01","rows":[],"sources":[],
		"seats":[{"id":"opencode:alibaba","name":"alibaba","label":"Token Plan","verdict":"blocked","login":"alibaba-cli"}]}`)
	out, err := mergeHubSpend(local(), hub, "hubmac")
	must(t, err)
	if s := seats(out)[0]; s["login"] != "alibaba-cli" || s["login_host"] != "hubmac" {
		t.Fatalf("hub signed out: %v", s)
	}
	hub = json.RawMessage(`{"days":7,"since":"2026-12-01","rows":[],"sources":[],
		"seats":[{"id":"opencode:alibaba","name":"alibaba","label":"Token Plan","verdict":"usable","quota":{"used_percent":40}}]}`)
	out, err = mergeHubSpend(local(), hub, "hubmac")
	must(t, err)
	if s := seats(out)[0]; s["login"] != nil || s["login_host"] != nil || s["verdict"] != "usable" {
		t.Fatalf("hub reads the plan: %v", s)
	}
}
