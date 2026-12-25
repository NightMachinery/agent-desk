package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

// Peers copy chosen settings of the hub's programs: Paseo, Codex and Claude
// Code. Each Mac has its own Paseo config.json, Codex config.toml and Claude
// Code settings.json, so a setting changed on the hub (from the desk's
// Settings or by hand) leaves the others behind. With the desk setting
// <program>.share on, the hub sends the values of that program's listed
// settings with its stopped agents list (stoppedsync.go), which every peer
// fetches each minute; a peer whose values differ sets them the program's own
// way (shareKind.write), and its next list says how that went, so the hub's
// Settings show each Mac in step or not. A peer away for a while catches up
// on its first exchange back.
//
// Only the listed settings are read, sent or written, and a peer goes by its
// own list, whatever the hub sends. They are the portable ones: how agents
// behave, not where things are or what agents may do without asking. A value
// the hub leaves unset is unset on the peer too, back to the program's
// default.

// shareKind is one program whose settings peers copy.
type shareKind struct {
	name  string // in the API and the lists
	key   string // the desk setting that turns it on
	label string
	paths []string
	file  func(a *App) string // where it keeps its settings
	parse func(b []byte) (map[string]any, error)
	// write sets the settings at paths to want's values (unset where want
	// has none) and returns what failed, by path. Whether the rest took is
	// read back from the file.
	write func(ctx context.Context, a *App, paths []string, want map[string]json.RawMessage) map[string]error
	// lists are the paths that hold a list of things with an id: the hub's
	// are added to the peer's own, or replace those of the same id, and none
	// is taken away.
	lists []string
}

var shareKinds = []*shareKind{
	{name: "paseo", key: "paseo.share", label: "Paseo", paths: paseoShared,
		file:  func(a *App) string { return filepath.Join(a.paseoHome(), "config.json") },
		parse: parseJSONSettings, write: writePaseo, lists: []string{paseoProfiles}},
	{name: "codex", key: "codex.share", label: "Codex", paths: codexShared,
		file:  func(a *App) string { return filepath.Join(a.codexHome(), "config.toml") },
		parse: parseTOMLSettings, write: writeCodex},
	{name: "claude", key: "claude.share", label: "Claude Code", paths: claudeShared,
		file:  func(a *App) string { return filepath.Join(a.claudeHome(), "settings.json") },
		parse: parseJSONSettings, write: writeClaude},
}

func shareKindOf(name string) *shareKind {
	for _, k := range shareKinds {
		if k.name == name {
			return k
		}
	}
	return nil
}

// paseoProfiles are the agent profiles. A peer takes only those whose
// provider it has: Paseo refuses a profile of an unknown one.
const paseoProfiles = "daemon.agentProfiles"

// paseoShared leaves out listen addresses, relay, CORS, host names, provider
// commands, plugins and git limits: they hold paths or suit one machine.
var paseoShared = []string{
	"agents.defaultSendBehavior",
	"agents.resumeOnStartup",
	"agents.resumePrompt",
	"agents.idleRuntimeCleanup",
	"agents.metadataGeneration",
	"agents.catalogRefreshTimeoutMs",
	"daemon.appendSystemPrompt",
	"daemon.mcp.enabled",
	"daemon.mcp.injectIntoAgents",
	"daemon.tools.enabled",
	"daemon.tools.groups.orchestration",
	"daemon.tools.groups.schedules",
	"daemon.tools.groups.changeRequests",
	"daemon.tools.groups.browser",
	"daemon.browserTools.enabled",
	"daemon.usage.enabled",
	"daemon.autoArchiveAfterMerge",
	"daemon.enableTerminalAgentHooks",
	"daemon.workspaceSplitSync",
	paseoProfiles,
}

// codexShared are top-level or dotted keys of Codex's config.toml. Left out:
// what loosens or tightens what agents may do (approvals, sandbox, web search,
// project trust), what runs programs or holds paths (hooks, notify, MCP
// servers, plugins, marketplaces, shell environment), features that change
// how agents start others, and the look of the desktop app.
var codexShared = []string{
	"model",
	"model_reasoning_effort",
	"plan_mode_reasoning_effort",
	"model_reasoning_summary",
	"model_verbosity",
	"model_context_window",
	"model_auto_compact_token_limit",
	"service_tier",
	"personality",
	"project_doc_max_bytes",
	"agents.max_concurrent_threads_per_session",
	"features.instant_interrupt",
	"features.steer",
	"features.unified_exec",
	"notice.fast_default_opt_out",
	"notice.hide_rate_limit_model_nudge",
	"tui.status_line",
	"tui.session_picker_view",
	"desktop.show-context-window-usage",
	"desktop.followUpQueueMode",
}

// claudeShared are top-level keys of Claude Code's settings.json. Left out:
// permissions and the modes that skip them, remote control, hooks, env, the
// status line, plugins, themes (they name a file) and how long transcripts
// are kept.
var claudeShared = []string{
	"model",
	"modelSettings",
	"effortLevel",
	"alwaysThinkingEnabled",
	"switchModelsOnFlag",
	"autoCompactEnabled",
	"autoCompactWindow",
	"outputStyle",
	"language",
	"editorMode",
	"preferredNotifChannel",
	"agentPushNotifEnabled",
	"inputNeededNotifEnabled",
	"skipWorkflowUsageWarning",
	"feedbackSurveyRate",
	"autoUpdatesChannel",
}

// shareRetry is how long a peer waits before trying again the same hub
// values that failed to apply.
const shareRetry = 30 * time.Minute

// confShare is what a machine's list says about one program's settings.
type confShare struct {
	// Follow: the hub asks its peers to copy Values (<program>.share is on).
	Follow bool `json:"follow,omitempty"`
	// Values are the listed settings set in its settings file.
	Values map[string]json.RawMessage `json:"values,omitempty"`
	Error  string                     `json:"error,omitempty"`
	// Link is where the settings file links to, when it is a link: something
	// else (a dotfiles repository) keeps it, so the desk never writes it.
	Link string `json:"link,omitempty"`
	// Pass is a peer's last pass at copying the hub's values.
	Pass *sharePass `json:"pass,omitempty"`
}

// sharePass is one pass at copying the hub's settings.
type sharePass struct {
	At      time.Time `json:"at"`
	From    string    `json:"from"`
	InStep  bool      `json:"in_step"`
	Changed []string  `json:"changed,omitempty"`
	Error   string    `json:"error,omitempty"`
	// Skipped are the hub's profiles whose provider this machine lacks.
	Skipped []string `json:"skipped,omitempty"`
}

// claudeHome is Claude Code's default config home.
func (a *App) claudeHome() string { return filepath.Join(a.Env.Home, ".claude") }

func parseJSONSettings(b []byte) (map[string]any, error) {
	var m map[string]any
	return m, json.Unmarshal(b, &m)
}

func parseTOMLSettings(b []byte) (map[string]any, error) {
	var m map[string]any
	err := toml.Unmarshal(b, &m)
	if err != nil {
		// The parser's message may quote the line, which can hold a secret.
		var pe toml.ParseError
		if errors.As(err, &pe) {
			err = fmt.Errorf("not valid TOML at line %d", pe.Position.Line)
		} else {
			err = errors.New("not valid TOML")
		}
	}
	return m, err
}

// sharedValues reads k's listed settings from its file: the set ones, each
// as compact JSON.
func (a *App) sharedValues(k *shareKind) (map[string]json.RawMessage, error) {
	file := k.file(a)
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	conf, err := k.parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", file, err)
	}
	out := map[string]json.RawMessage{}
	for _, p := range k.paths {
		var v any = conf
		for _, seg := range strings.Split(p, ".") {
			m, ok := v.(map[string]any)
			if !ok {
				v = nil
				break
			}
			v = m[seg]
		}
		if v == nil {
			continue
		}
		raw, err := json.Marshal(v) // map keys sorted: equal values compare equal
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %v", file, p, err)
		}
		out[p] = raw
	}
	return out, nil
}

// shareLink is where k's settings file links to, "" when it is no link.
func (a *App) shareLink(k *shareKind) string {
	file := k.file(a)
	if fi, err := os.Lstat(file); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return ""
	}
	to, err := filepath.EvalSymlinks(file)
	if err != nil {
		if to, err = os.Readlink(file); err != nil {
			return file
		}
	}
	for _, home := range []string{a.Env.Home, evalOr(a.Env.Home)} {
		if rest, ok := strings.CutPrefix(to, home+string(filepath.Separator)); ok && home != "" {
			return "~/" + rest
		}
	}
	return to
}

func evalOr(p string) string {
	if q, err := filepath.EvalSymlinks(p); err == nil {
		return q
	}
	return p
}

// prefOn reports whether the classless on/off setting key is on.
func (a *App) prefOn(d *desk.Desk, key string) bool {
	r, err := a.settings(d)
	if err != nil {
		return false
	}
	v, _ := r.Resolve(key, "", settings.Any)
	return v == "on"
}

// ownShare is this machine's part of its list about k's settings.
func (s *server) ownShare(a *App, d *desk.Desk, k *shareKind) *confShare {
	sh := &confShare{Link: a.shareLink(k)}
	if vals, err := a.sharedValues(k); err != nil {
		sh.Error = err.Error()
	} else {
		sh.Values = vals
	}
	sh.Follow = d != nil && a.prefOn(d, k.key)
	s.shareMu.Lock()
	if p := s.sharePass[k.name]; p != nil {
		c := *p
		sh.Pass = &c
	}
	s.shareMu.Unlock()
	return sh
}

// ownShares is this machine's part of its list about every program's
// settings.
func (s *server) ownShares(a *App, d *desk.Desk) map[string]*confShare {
	out := map[string]*confShare{}
	for _, k := range shareKinds {
		out[k.name] = s.ownShare(a, d, k)
	}
	return out
}

// shareDiff lists k's settings where have differs from want, sorted.
func shareDiff(k *shareKind, want, have map[string]json.RawMessage) []string {
	var out []string
	for _, p := range k.paths {
		w, wok := want[p]
		h, hok := have[p]
		if wok != hok || (wok && string(w) != string(h)) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// mergeListed is the peer's list have with the hub's want laid over it: each
// of want replaces the one of its id, or joins at the end, unless skip says
// to leave it. A nil want leaves have as it is.
func mergeListed(want, have json.RawMessage, skip func(item map[string]any) bool) (json.RawMessage, error) {
	if want == nil {
		return have, nil
	}
	var w, h []map[string]any
	if err := json.Unmarshal(want, &w); err != nil {
		return nil, err
	}
	if have != nil {
		if err := json.Unmarshal(have, &h); err != nil {
			return nil, err
		}
	}
	for _, x := range w {
		id, _ := x["id"].(string)
		if id == "" || skip(x) {
			continue
		}
		at := slices.IndexFunc(h, func(y map[string]any) bool { return y["id"] == id })
		if at < 0 {
			h = append(h, x)
		} else {
			h[at] = x
		}
	}
	if len(h) == 0 {
		return have, nil
	}
	return json.Marshal(h)
}

func profileName(x map[string]any) string {
	if n, _ := x["name"].(string); n != "" {
		return n
	}
	n, _ := x["id"].(string)
	return n
}

// paseoProviders are the providers this machine's Paseo can run.
func (a *App) paseoProviders(ctx context.Context) (map[string]bool, error) {
	out, err := a.runExt(ctx, nil, "paseo", "provider", "ls", "--json")
	if err != nil {
		return nil, fmt.Errorf("paseo provider ls: %v: %s", err, lastLine(out))
	}
	var list []struct {
		Provider string `json:"provider"`
		Status   string `json:"status"`
		Enabled  any    `json:"enabled"`
	}
	if i := strings.IndexByte(out, '['); i < 0 || json.Unmarshal([]byte(out[i:]), &list) != nil {
		return nil, errors.New("paseo provider ls: not a list")
	}
	ok := map[string]bool{}
	for _, p := range list {
		on := p.Enabled == nil || p.Enabled == true || p.Enabled == "Enabled"
		ok[p.Provider] = on && p.Status == "available"
	}
	return ok, nil
}

// mergeLists replaces, in the hub's values, each list of k by what this
// machine should hold: its own with the hub's laid over it. It returns the
// names it left out.
func (a *App) mergeLists(ctx context.Context, k *shareKind, want, have map[string]json.RawMessage) (map[string]json.RawMessage, []string, error) {
	if len(k.lists) == 0 {
		return want, nil, nil
	}
	out := maps.Clone(want)
	var skipped []string
	for _, p := range k.lists {
		all, err := mergeListed(want[p], have[p], func(map[string]any) bool { return false })
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %v", p, err)
		}
		if string(all) != string(have[p]) {
			// Something is new: only now ask Paseo what it can run.
			ok, err := a.paseoProviders(ctx)
			if err != nil {
				return nil, nil, err
			}
			all, err = mergeListed(want[p], have[p], func(x map[string]any) bool {
				name, _ := x["provider"].(string)
				if !ok[name] {
					skipped = append(skipped, profileName(x))
				}
				return !ok[name]
			})
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %v", p, err)
			}
		}
		if all == nil {
			delete(out, p)
		} else {
			out[p] = all
		}
	}
	return out, skipped, nil
}

func shareValuesKey(vals map[string]json.RawMessage) string {
	b, _ := json.Marshal(vals)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// paseoSetArgs is the `paseo daemon config` command that makes path hold
// raw (JSON; nil unsets it).
func paseoSetArgs(path string, raw json.RawMessage) []string {
	if raw == nil {
		return []string{"daemon", "config", "unset", path}
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return []string{"daemon", "config", "set", path, str, "--string"}
	}
	return []string{"daemon", "config", "set", path, string(raw)}
}

// writePaseo sets each setting through `paseo daemon config`, which saves
// config.json and reloads the daemon.
func writePaseo(ctx context.Context, a *App, paths []string, want map[string]json.RawMessage) map[string]error {
	failed := map[string]error{}
	for _, p := range paths {
		if out, err := a.runExt(ctx, nil, "paseo", paseoSetArgs(p, want[p])...); err != nil {
			failed[p] = fmt.Errorf("%v: %s", err, lastLine(out))
		}
	}
	return failed
}

// writeClaude edits settings.json in place: the keys in paths and nothing
// else, the others in their order. Claude Code reads the file again when it
// changes.
func writeClaude(_ context.Context, a *App, paths []string, want map[string]json.RawMessage) map[string]error {
	fail := func(err error) map[string]error { return map[string]error{"settings.json": err} }
	file := filepath.Join(a.claudeHome(), "settings.json")
	mode := os.FileMode(0o600)
	old, err := os.ReadFile(file)
	switch {
	case os.IsNotExist(err):
		if _, err := os.Stat(a.claudeHome()); err != nil {
			return fail(errors.New("Claude Code has no config folder here"))
		}
	case err != nil:
		return fail(err)
	default:
		if fi, err := os.Stat(file); err == nil {
			mode = fi.Mode().Perm()
		}
	}
	b := old
	if len(bytes.TrimSpace(b)) == 0 {
		b = []byte("{}")
	}
	for _, p := range paths {
		if b, err = setJSONKey(b, p, want[p]); err != nil {
			return fail(err)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".settings.json.agent-desk-*")
	if err != nil {
		return fail(err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fail(err)
	}
	// Claude Code writes the file too: leave a change it just made alone,
	// for the next pass.
	if now, err := os.ReadFile(file); (err == nil || !os.IsNotExist(err)) && !bytes.Equal(now, old) {
		return fail(errors.New("it changed while it was being edited"))
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return fail(err)
	}
	return nil
}

// setJSONKey sets key of the JSON object b to raw (nil removes it), keeping
// the order of the others; a new key goes last. The result is indented by
// two spaces, as Claude Code writes it.
func setJSONKey(b []byte, key string, raw json.RawMessage) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not a JSON object")
	}
	var out bytes.Buffer
	put := func(k string, v json.RawMessage) {
		if out.Len() > 0 {
			out.WriteByte(',')
		}
		name, _ := json.Marshal(k)
		out.Write(name)
		out.WriteByte(':')
		out.Write(v)
	}
	done := raw == nil
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if k != key {
			put(k, v)
		} else if !done {
			put(k, raw)
			done = true
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if !done {
		put(key, raw)
	}
	var res bytes.Buffer
	if err := json.Indent(&res, []byte("{"+out.String()+"}"), "", "  "); err != nil {
		return nil, err
	}
	res.WriteByte('\n')
	return res.Bytes(), nil
}

// codexWriteWait bounds a whole edit of config.toml.
const codexWriteWait = 30 * time.Second

// writeCodex has Codex edit its own config.toml (config/value/write of its
// app-server), which checks each value and keeps comments and layout. That
// server runs in an empty Codex home whose config.toml links to the real one:
// Codex writes through the link, and the server has no login to refresh and
// no sessions to open. Sessions already running keep their settings.
func writeCodex(ctx context.Context, a *App, paths []string, want map[string]json.RawMessage) map[string]error {
	fail := func(err error) map[string]error { return map[string]error{"config.toml": err} }
	file := filepath.Join(a.codexHome(), "config.toml")
	if _, err := os.Stat(a.codexHome()); err != nil {
		return fail(errors.New("Codex has no home folder here"))
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDONLY, 0o600)
	if err != nil {
		return fail(err)
	}
	f.Close()
	home, err := os.MkdirTemp("", "agent-desk-codex-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(home)
	if err := os.Symlink(file, filepath.Join(home, "config.toml")); err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, codexWriteWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "app-server")
	cmd.Dir, cmd.WaitDelay = home, 2*time.Second
	cmd.Env = append(envFor("codex", os.Environ()), "CODEX_HOME="+home)
	in, err := cmd.StdinPipe()
	if err != nil {
		return fail(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	defer func() {
		in.Close()
		cancel()
		_ = cmd.Wait()
	}()
	replies := json.NewDecoder(stdout)
	call := func(id int, method string, params any) error {
		b, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
		if err != nil {
			return err
		}
		if _, err := in.Write(append(b, '\n')); err != nil {
			return err
		}
		for {
			var r struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := replies.Decode(&r); err != nil {
				if ctx.Err() != nil {
					err = ctx.Err()
				}
				return fmt.Errorf("codex app-server: %v", err)
			}
			if r.Method != "" || string(r.ID) != strconv.Itoa(id) {
				continue // a notification
			}
			if r.Error != nil {
				return errors.New(strings.Join(strings.Fields(r.Error.Message), " "))
			}
			return nil
		}
	}
	if err := call(1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "agent-desk", "version": "1"}}); err != nil {
		return fail(err)
	}
	if _, err := in.Write([]byte(`{"method":"initialized"}` + "\n")); err != nil {
		return fail(err)
	}
	failed := map[string]error{}
	for i, p := range paths {
		var v any // null unsets
		if raw, ok := want[p]; ok {
			v = raw
		}
		if err := call(i+2, "config/value/write", map[string]any{"keyPath": p, "value": v, "mergeStrategy": "replace"}); err != nil {
			failed[p] = err
		}
	}
	return failed
}

// followShares is a peer's pass over every program's settings.
func (s *server) followShares(ctx context.Context, a *App, hub string, lists []stoppedList) {
	for _, l := range lists {
		if l.Host != hub {
			continue
		}
		for _, k := range shareKinds {
			s.followShare(ctx, a, hub, k, l.Settings[k.name])
		}
	}
}

// followShare sets k's listed settings that differ here from the hub's,
// when the hub asks to be followed.
func (s *server) followShare(ctx context.Context, a *App, hub string, k *shareKind, want *confShare) {
	if want == nil || !want.Follow || want.Error != "" || len(want.Values) == 0 || a.shareLink(k) != "" {
		return
	}
	key := shareValuesKey(want.Values)
	s.shareMu.Lock()
	last, tried := s.sharePass[k.name], s.shareTried[k.name]
	s.shareMu.Unlock()
	have, err := a.sharedValues(k)
	pass := sharePass{At: time.Now(), From: hub}
	vals := want.Values
	if err == nil {
		if last != nil && len(last.Skipped) > 0 && tried == key && time.Since(last.At) < shareRetry {
			return // the same values, some of which this machine cannot use
		}
		vals, pass.Skipped, err = a.mergeLists(ctx, k, want.Values, have)
	}
	var diff []string
	if err == nil {
		diff = shareDiff(k, vals, have)
	}
	switch {
	case len(diff) == 0 && err == nil:
		if last != nil && last.InStep && last.From == hub && len(pass.Skipped) == 0 {
			return // nothing new to say
		}
		pass.InStep = true
	case tried == key && last != nil && last.Error != "" && time.Since(last.At) < shareRetry:
		return // the same values failed lately: wait before trying again
	case err != nil:
		pass.Error = err.Error()
	default:
		failed := k.write(ctx, a, diff, vals)
		now, err := a.sharedValues(k)
		if err != nil {
			failed = map[string]error{filepath.Base(k.file(a)): err}
		}
		whole := failedWhole(failed, diff)
		errsBy := map[string]string{}
		for p, err := range failed {
			errsBy[p] = err.Error()
		}
		for _, p := range diff {
			w, wok := vals[p]
			n, nok := now[p]
			if wok == nok && string(w) == string(n) {
				pass.Changed = append(pass.Changed, p)
				delete(errsBy, p)
			} else if errsBy[p] == "" && !whole {
				errsBy[p] = "it did not take"
			}
		}
		var errs []string
		for p, e := range errsBy {
			errs = append(errs, p+": "+e)
		}
		sort.Strings(errs)
		pass.Error = strings.Join(errs, "; ")
		pass.InStep = len(errs) == 0
		fmt.Fprintf(s.logger, "agent-desk: %s settings from %s: set %s%s\n", k.label, hub,
			strings.Join(pass.Changed, ", "), map[bool]string{true: "", false: "; failed: " + pass.Error}[pass.Error == ""])
	}
	s.shareMu.Lock()
	if s.sharePass == nil {
		s.sharePass, s.shareTried = map[string]*sharePass{}, map[string]string{}
	}
	s.sharePass[k.name] = &pass
	s.shareTried[k.name] = ""
	if pass.Error != "" || len(pass.Skipped) > 0 {
		s.shareTried[k.name] = key
	}
	s.shareMu.Unlock()
	s.quotaMu.Lock()
	s.quotaAt = time.Time{} // the next list carries the pass
	s.quotaMu.Unlock()
	s.stoppedDirty.Store(true)
}

// failedWhole reports whether the write failed as a whole (its error names
// the file), which says enough for every setting.
func failedWhole(failed map[string]error, paths []string) bool {
	for p := range failed {
		if !slices.Contains(paths, p) {
			return true
		}
	}
	return false
}

// apiSettingsShare is GET api/settings-share: for each program, whether peers
// copy this machine's settings, which ones, and how each machine stands.
func (s *server) apiSettingsShare(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	d, _, err := s.storedDesk()
	if err != nil {
		d = nil
	}
	c, _ := app.config()
	type machine struct {
		Host   string     `json:"host"`
		Age    float64    `json:"age"`
		Differ []string   `json:"differ,omitempty"`
		Pass   *sharePass `json:"pass,omitempty"`
		Link   string     `json:"link,omitempty"`
		Error  string     `json:"error,omitempty"`
		// Unknown: its agent-desk sends nothing about these settings.
		Unknown bool `json:"unknown,omitempty"`
	}
	type program struct {
		Label    string    `json:"label"`
		Paths    []string  `json:"paths"`
		Follow   bool      `json:"follow"`
		Error    string    `json:"error,omitempty"`
		Machines []machine `json:"machines"`
	}
	lists := s.remoteLists()
	sort.Slice(lists, func(i, j int) bool { return lists[i].Host < lists[j].Host })
	programs := map[string]program{}
	for _, k := range shareKinds {
		own := s.ownShare(app, d, k)
		p := program{Label: k.label, Paths: k.paths, Follow: own.Follow, Error: own.Error, Machines: []machine{}}
		for _, l := range lists {
			m := machine{Host: l.Host, Age: l.Age}
			if sh := l.Settings[k.name]; sh == nil {
				m.Unknown = true
			} else {
				m.Pass, m.Link, m.Error = sh.Pass, sh.Link, sh.Error
				if sh.Error == "" && own.Error == "" {
					var skipped []string
					if sh.Pass != nil {
						skipped = sh.Pass.Skipped
					}
					want := maps.Clone(own.Values)
					for _, p := range k.lists {
						all, err := mergeListed(want[p], sh.Values[p], func(x map[string]any) bool { return slices.Contains(skipped, profileName(x)) })
						if err == nil && all != nil {
							want[p] = all
						} else if err == nil {
							delete(want, p)
						}
					}
					m.Differ = shareDiff(k, want, sh.Values)
				}
			}
			p.Machines = append(p.Machines, m)
		}
		programs[k.name] = p
	}
	writeJSON(w, map[string]any{"host": app.Host, "hub": c.Sync.Hub, "programs": programs})
}
