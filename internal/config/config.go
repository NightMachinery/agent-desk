// Package config reads ~/.config/agent-desk/config.toml, which names the
// machine-specific commands the core runs: notifications, opening items and
// delivering answers. Each command runs under sh with the event as JSON on
// stdin.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/NightMachinery/agent-desk/internal/resource"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

// Config is the parsed file. Empty commands are not run.
type Config struct {
	NotifyCommand  string `toml:"notify_command"`
	DismissCommand string `toml:"dismiss_command"`
	OpenCommand    string `toml:"open_command"`
	DeliverCommand string `toml:"deliver_command"`
	// BaseURL is the web dashboard's address; a notification's url is an
	// item page under it.
	BaseURL string `toml:"base_url"`
	// AwayCommand exits 0 when the user is away from this machine, for
	// notify.remote = "away".
	AwayCommand string `toml:"away_command"`
	// RemoteLabel names the remote channel in the dashboard ("Phone").
	RemoteLabel string `toml:"remote_label"`
	// SSHHosts maps a desk host name to an ssh destination, for pushing
	// events there at once (merge ssh:).
	SSHHosts map[string]string `toml:"ssh_hosts"`
	// Sync names the other machines' desks this one exchanges events with
	// ([sync]); Host configures `agent-desk host` ([host]).
	Sync Sync `toml:"sync"`
	Host Host `toml:"host"`
	// MediaKeepDays: attachments of items read, answered or dismissed this
	// many days ago are deleted by gc (default 30; 0 keeps them for good).
	MediaKeepDays *int `toml:"media_keep_days"`
	// Tasks configures launching deferred tasks and the quota nudge ([tasks]).
	Tasks Tasks `toml:"tasks"`
	Voice Voice `toml:"voice"`
	// Screen configures the screen lock, which an agent takes before it
	// drives this machine's GUI ([screen]).
	Screen Screen `toml:"screen"`
	// Resources are kinds of slot besides the built-in ones
	// ([resources.NAME]), for `agent-desk resource`.
	Resources map[string]Resource `toml:"resources"`
	// OnFile are commands run on files filed on the desk ([[on_file]]).
	OnFile []OnFile `toml:"on_file"`
	// Push configures Web Push to the installed dashboard ([push]).
	Push Push `toml:"push"`
	// Keeper names the optional agent-quotas socket ([keeper]).
	Keeper struct {
		Socket string `toml:"socket"`
	} `toml:"keeper"`
	// Quota configures the "Out of quota" section ([quota]).
	Quota Quota `toml:"quota"`
	// Instructions configures the prompt hook that records the user's
	// messages ([instructions]).
	Instructions Instructions `toml:"instructions"`
	// RawDefaults is the [defaults] table as written; Defaults is it checked.
	RawDefaults map[string]any    `toml:"defaults"`
	Defaults    settings.Defaults `toml:"-"`
}

// Path is ${AGENT_DESK_CONFIG}, else ${XDG_CONFIG_HOME:-~/.config}/agent-desk/config.toml.
func Path(getenv func(string) string, home string) string {
	if p := getenv("AGENT_DESK_CONFIG"); p != "" {
		return p
	}
	base := getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "agent-desk", "config.toml")
}

// Load reads the file; a missing file is an empty config.
func Load(path string) (Config, error) {
	var c Config
	md, err := toml.DecodeFile(path, &c)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	// The [defaults] tables are checked below, by defaults().
	for _, k := range md.Undecoded() {
		if len(k) == 0 || k[0] != "defaults" {
			return Config{}, fmt.Errorf("%s: unknown key %q", path, k.String())
		}
	}
	if err := c.Voice.check(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.Sync.check(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	for n := range c.Resources {
		if !resource.ValidName(n) {
			return Config{}, fmt.Errorf("%s: [resources.%s]: a name is lower-case letters, digits and hyphens", path, n)
		}
	}
	seen := map[string]bool{}
	for i := range c.OnFile {
		if err := c.OnFile[i].check(); err != nil {
			return Config{}, fmt.Errorf("%s: [[on_file]] %w", path, err)
		}
		if seen[c.OnFile[i].Name] {
			return Config{}, fmt.Errorf("%s: [[on_file]] %q: another one has this name", path, c.OnFile[i].Name)
		}
		seen[c.OnFile[i].Name] = true
	}
	if c.Defaults, err = defaults(c.RawDefaults); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// defaults checks the [defaults] table: setting keys with string values, and
// [defaults.class.<class>] tables of the same.
func defaults(raw map[string]any) (settings.Defaults, error) {
	d := settings.Defaults{Any: map[string]string{}, Class: map[string]map[string]string{}}
	table := func(where, class string, t map[string]any, into map[string]string) error {
		for k, v := range t {
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("%s: %q must be a string", where, k)
			}
			if err := settings.Check(k, s); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if class != settings.Any {
				if _, err := settings.CheckClass(k, class); err != nil {
					return fmt.Errorf("%s: %w", where, err)
				}
			}
			into[k] = s
		}
		return nil
	}
	rest := map[string]any{}
	for k, v := range raw {
		if k != "class" {
			rest[k] = v
		}
	}
	if err := table("[defaults]", settings.Any, rest, d.Any); err != nil {
		return d, err
	}
	if cl, ok := raw["class"]; ok {
		classes, ok := cl.(map[string]any)
		if !ok {
			return d, fmt.Errorf("[defaults]: class must be tables, [defaults.class.<class>]")
		}
		for name, t := range classes {
			where := "[defaults.class." + name + "]"
			if _, err := settings.CheckClass("", name); err != nil || name == settings.Any {
				return d, fmt.Errorf("%s: no class %q; the classes are %v", where, name, settings.Classes)
			}
			tt, ok := t.(map[string]any)
			if !ok {
				return d, fmt.Errorf("%s must be a table", where)
			}
			d.Class[name] = map[string]string{}
			if err := table(where, name, tt, d.Class[name]); err != nil {
				return d, err
			}
		}
	}
	return d, nil
}

// Exists reports whether a config file is present.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Sync is the [sync] table. Every machine keeps its own desk and writes
// there first; its desk server exchanges new events with the desks named
// here over HTTPS, so each machine works alone while the others are away
// and catches up when they are back. The same table can be written on every
// machine: a machine skips its own entry.
type Sync struct {
	// Mode is "hub" (the default) or "peers". In hub mode the machines sync
	// with Hub, and with each other only while the hub cannot be reached;
	// the hub itself only answers. In peers mode every machine syncs with
	// every other one.
	Mode string `toml:"mode"`
	Hub  string `toml:"hub"`
	// Peers maps each machine's desk host name to its dashboard's address,
	// such as https://<machine>.<tailnet>.ts.net/ctl/desk/.
	Peers map[string]string `toml:"peers"`
}

// HubMode reports whether the machines sync through a hub.
func (s Sync) HubMode() bool { return s.Mode != "peers" }

func (s Sync) check() error {
	if s.Mode != "" && s.Mode != "hub" && s.Mode != "peers" {
		return fmt.Errorf("[sync] mode %q: use \"hub\" or \"peers\"", s.Mode)
	}
	for h, u := range s.Peers {
		p, err := url.Parse(u)
		if err != nil || (p.Scheme != "https" && p.Scheme != "http") || p.Host == "" {
			return fmt.Errorf("[sync.peers] %s = %q: not an http(s) address", h, u)
		}
	}
	if len(s.Peers) > 0 && s.HubMode() {
		if s.Hub == "" {
			return fmt.Errorf("[sync] mode \"hub\" needs hub, one of the peers (or mode = \"peers\")")
		}
		if _, ok := s.Peers[s.Hub]; !ok {
			return fmt.Errorf("[sync] hub %q is not in [sync.peers]", s.Hub)
		}
	}
	return nil
}

// Host is the [host] table, for `agent-desk host`.
type Host struct {
	// Listen is where the desk server listens (default 127.0.0.1:7740).
	Listen string `toml:"listen"`
	// TailnetPort is the HTTPS port `tailscale serve` publishes it on
	// (default 7740; 0 publishes nothing).
	TailnetPort *int `toml:"tailnet_port"`
}

// Instructions is the [instructions] table.
type Instructions struct {
	// Record turns the hook off when false (default true).
	Record *bool `toml:"record"`
	// Skip are more regular expressions for prompts that are not the
	// user's, matched against the trimmed prompt.
	Skip []string `toml:"skip"`
}

// Off reports whether recording is turned off.
func (i Instructions) Off() bool { return i.Record != nil && !*i.Record }

// SkipPatterns compiles Skip.
func (i Instructions) SkipPatterns() ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for _, s := range i.Skip {
		re, err := regexp.Compile(s)
		if err != nil {
			return nil, fmt.Errorf("[instructions] skip %q: %w", s, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// Tasks is the [tasks] table.
type Tasks struct {
	// LaunchCommand starts an agent on a task: run under sh with the task
	// as JSON on stdin (its "prompt" is the rendered start-task prompt). Its
	// first line of output names the agent started.
	LaunchCommand string `toml:"launch_command"`
	// MaxLaunch caps one launch of several tasks (default 3).
	MaxLaunch *int `toml:"max_launch"`
	// QuotaCommand prints usage as {"gauges": {"<name>": {"pct": N,
	// "reset": <unix seconds>}}}, for the nudge.
	QuotaCommand string `toml:"quota_command"`
	// NudgeGauges matches the gauges worth spending before they reset
	// (default `\.7d$`, the weekly windows).
	NudgeGauges string `toml:"nudge_gauges"`
	// NudgeBelow: nudge while a gauge is at most this many percent used
	// (default 60).
	NudgeBelow *int `toml:"nudge_below"`
	// NudgeHours: nudge this many hours before the reset (default 24).
	NudgeHours *int `toml:"nudge_hours"`
}

func intOr(p *int, d int) int {
	if p == nil {
		return d
	}
	return *p
}

// Max is MaxLaunch or its default.
func (t Tasks) Max() int { return intOr(t.MaxLaunch, 3) }

// Below is NudgeBelow or its default.
func (t Tasks) Below() int { return intOr(t.NudgeBelow, 60) }

// Hours is NudgeHours or its default.
func (t Tasks) Hours() int { return intOr(t.NudgeHours, 24) }

// Gauges compiles NudgeGauges or its default.
func (t Tasks) Gauges() (*regexp.Regexp, error) {
	s := t.NudgeGauges
	if s == "" {
		s = `\.7d$`
	}
	re, err := regexp.Compile(s)
	if err != nil {
		return nil, fmt.Errorf("[tasks] nudge_gauges: %w", err)
	}
	return re, nil
}

// Screen is the [screen] table.
type Screen struct {
	// IdleMinutes: grant the screen without asking once the user has been
	// idle this long (default 30). Asking on the desk works at any time.
	IdleMinutes *int `toml:"idle_minutes"`
	// IdleCommand prints the user's idle time in seconds. Empty: macOS's
	// HID idle time from ioreg; elsewhere the screen is never granted
	// without asking.
	IdleCommand string `toml:"idle_command"`
	// BannerOn runs under sh when an agent takes the screen, with
	// AGENT_DESK_REASON (what it is doing) and AGENT_DESK_SECONDS (how long
	// it holds it) set; BannerOff when it lets go.
	BannerOn  string `toml:"banner_on"`
	BannerOff string `toml:"banner_off"`
}

// Idle is IdleMinutes or its default.
func (s Screen) Idle() int { return intOr(s.IdleMinutes, 30) }

// Resource is a [resources.NAME] table: a kind of slot.
type Resource struct {
	// Processes are globs for the programs that each use a slot, whether or
	// not one was taken for them (resource.Def).
	Processes []string `toml:"processes"`
}

// OnFile is an [[on_file]] table: a command for each matching file that an
// agent files on this machine.
type OnFile struct {
	// Name is what the item calls the step; one name, one entry.
	Name string `toml:"name"`
	// Match is a glob for the file's name, such as *.apk.
	Match string `toml:"match"`
	// Command runs under sh with the file's path as $1. The last line it
	// prints is shown on the item. Exit 0 is done, 75 is "not its turn" (it
	// is tried again), anything else failed.
	Command string `toml:"command"`
	// Resource is what the command needs a slot of (see Resources). It
	// waits for one before it runs, and Timeout does not count the wait.
	Resource string `toml:"resource"`
	// Skip are the projects, runs or nodes whose files are left alone.
	Skip []string `toml:"skip"`
	// Timeout ends the command (default 15m).
	Timeout string `toml:"timeout"`
	// Waiting and Running are what the item says while the step waits for
	// its turn and while the command runs; Busy and Failed what it says
	// when its turn never came and when the command fails, each without a
	// line of its own.
	Waiting string `toml:"waiting"`
	Running string `toml:"running"`
	Busy    string `toml:"busy"`
	Failed  string `toml:"failed"`
}

func (o OnFile) check() error {
	if strings.TrimSpace(o.Name) == "" || o.Match == "" || o.Command == "" {
		return fmt.Errorf("%q needs name, match and command", o.Name)
	}
	if _, err := filepath.Match(o.Match, "x"); err != nil {
		return fmt.Errorf("%q: match %q: %w", o.Name, o.Match, err)
	}
	if o.Resource != "" && !resource.ValidName(o.Resource) {
		return fmt.Errorf("%q: resource %q: a name is lower-case letters, digits and hyphens", o.Name, o.Resource)
	}
	if o.Timeout != "" {
		if d, err := time.ParseDuration(o.Timeout); err != nil || d <= 0 {
			return fmt.Errorf("%q: timeout %q is not a duration such as 15m", o.Name, o.Timeout)
		}
	}
	return nil
}

// Limit is Timeout or its default.
func (o OnFile) Limit() time.Duration {
	if d, err := time.ParseDuration(o.Timeout); err == nil && d > 0 {
		return d
	}
	return 15 * time.Minute
}

// For reports whether the step runs on a file called name filed at node.
func (o OnFile) For(name, node string) bool {
	if ok, _ := filepath.Match(strings.ToLower(o.Match), strings.ToLower(name)); !ok {
		return false
	}
	for _, s := range o.Skip {
		if s = strings.Trim(s, "/ "); s != "" && (node == s || strings.HasPrefix(node, s+"/")) {
			return false
		}
	}
	return true
}

// Push is the [push] table: Web Push to the browsers that subscribed in the
// dashboard's settings.
type Push struct {
	// Subject is the contact the desk gives push services (a mailto: or
	// https: URL); the default names the software, not you.
	Subject string `toml:"subject"`
	// Off stops pushing without forgetting the subscriptions.
	Off bool `toml:"off"`
}

// Quota is the [quota] table: Paseo agents stopped at a usage limit.
type Quota struct {
	// StoppedCommand prints the Paseo agent ids stopped at a usage limit,
	// one per line.
	StoppedCommand string `toml:"stopped_command"`
	// AutoContinueCommand runs under sh with "list", "on <id>" or "off
	// <id>" as $1 and $2: list prints the ids that resume themselves when
	// their quota returns; on and off register or unregister one.
	AutoContinueCommand string `toml:"auto_continue_command"`
	// Profiles are the choices the dashboard's Replace menu offers, each a
	// launch_command profile (provider[/model][@thinking]); launch_command's
	// own default is always offered first.
	Profiles []string `toml:"profiles"`
}

// Voice configures dashboard recording and transcription.
type Voice struct {
	STTBackend  string `toml:"stt_backend"`
	KeepDays    *int   `toml:"keep_days"`
	Command     string `toml:"command"`
	HandySocket string `toml:"handy_socket"`
}

func (v Voice) Backend() string {
	if v.STTBackend == "" {
		return "paseo"
	}
	return v.STTBackend
}

func (v Voice) Days() int { return intOr(v.KeepDays, 7) }

func (v Voice) check() error {
	switch v.Backend() {
	case "paseo", "handy":
	case "command":
		if v.Command == "" {
			return errors.New("[voice] command is required when stt_backend is command")
		}
	default:
		return fmt.Errorf("[voice] unknown stt_backend %q", v.STTBackend)
	}
	if v.Days() < 0 {
		return errors.New("[voice] keep_days must be 0 or greater")
	}
	return nil
}
