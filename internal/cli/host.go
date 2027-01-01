package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/NightMachinery/agent-desk/internal/config"
)

// Hosting. The first desk server on a desk claims it (serve.lock) and
// writes serving.json, so `host` and `sync status` can tell that one runs;
// only that server syncs the desk. `agent-desk host` makes this machine host
// its desk for good: a launchd agent (macOS) or a systemd user service
// (Linux) that keeps `agent-desk serve` running, published on the tailnet
// with `tailscale serve`.

const hostLabel = "com.nightmachinery.agent-desk.host"

// serving is serving.json: the desk server that claimed this desk.
type serving struct {
	PID    int    `json:"pid"`
	Listen string `json:"listen"`
	Since  string `json:"since"`
}

// claimDesk takes serve.lock for this server's life and records it in
// serving.json. It returns a release func, or nil when another server
// holds the desk already.
func (a *App) claimDesk(listen string) func() {
	f, err := os.OpenFile(filepath.Join(a.Home, "serve.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil
	}
	b, _ := json.Marshal(serving{PID: os.Getpid(), Listen: listen, Since: a.Now().Format(time.RFC3339)})
	p := filepath.Join(a.Home, "serving.json")
	_ = os.WriteFile(p, append(b, '\n'), 0o600)
	return func() {
		_ = os.Remove(p)
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
}

// deskServer returns the server that claimed this desk, if one runs.
func (a *App) deskServer() (serving, bool) {
	f, err := os.OpenFile(filepath.Join(a.Home, "serve.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return serving{}, false
	}
	defer f.Close()
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return serving{}, false
	}
	var s serving
	if b, err := os.ReadFile(filepath.Join(a.Home, "serving.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s, true
}

func hostListen(c config.Config) string {
	if c.Host.Listen != "" {
		return c.Host.Listen
	}
	return DefaultListen
}

func hostTailnetPort(c config.Config) int {
	if c.Host.TailnetPort != nil {
		return *c.Host.TailnetPort
	}
	return 7740
}

// tailscaleBin finds the tailscale command line.
func tailscaleBin() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	for _, p := range []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "/opt/homebrew/bin/tailscale", "/usr/local/bin/tailscale"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// tailnetName is this machine's name on the tailnet ("" without one).
func (a *App) tailnetName(ctx context.Context, ts string) string {
	if ts == "" {
		return ""
	}
	out, err := a.runExt(ctx, nil, ts, "status", "--json")
	if err != nil {
		return ""
	}
	var st struct {
		Self struct{ DNSName string }
	}
	if json.Unmarshal([]byte(out), &st) != nil {
		return ""
	}
	return strings.TrimSuffix(st.Self.DNSName, ".")
}

func (a *App) cmdHost(args []string) error {
	o, err := parse(args, []string{"stop", "restart"}, nil, 0, 0)
	if err != nil {
		return err
	}
	c, err := a.config()
	if err != nil {
		return err
	}
	if _, err := a.store(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	listen := hostListen(c)
	port := hostTailnetPort(c)
	ts := tailscaleBin()
	if o.bools["stop"] {
		return a.hostStop(ctx, ts, port)
	}
	if o.bools["restart"] {
		how, err := a.hostRestart(ctx, runtime.GOOS)
		if err != nil {
			return err
		}
		if !a.hostAnswers(listen) {
			return fmt.Errorf("%s restarted, but nothing answers on http://%s/ yet; see %s", how, listen, filepath.Join(a.Home, "host.log"))
		}
		fmt.Fprintf(a.Stdout, "Restarted this desk's server (%s): http://%s/\n", how, listen)
		return nil
	}
	if s, ok := a.deskServer(); ok {
		fmt.Fprintf(a.Stdout, "This desk is hosted already: a desk server (pid %d) serves it on %s.\n", s.PID, s.Listen)
		// Publishing may still be missing (tailscale refused the first
		// time) or done by hand since: check, and publish if it can.
		// s.Listen is the server's URL (http://127.0.0.1:7740/); publish
		// wants the address.
		addr := strings.TrimSuffix(strings.TrimPrefix(s.Listen, "http://"), "/")
		if dns := a.tailnetName(ctx, ts); port > 0 && dns != "" && !strings.Contains(addr, "/") && !strings.HasPrefix(addr, "unix:") {
			a.publish(ctx, ts, dns, port, addr)
		}
		return nil
	}
	if strings.HasPrefix(listen, "unix:") {
		return fmt.Errorf("[host] listen %q: host needs a TCP address, which tailscale serve can publish", listen)
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(self); err == nil {
		self = r
	}
	dns := a.tailnetName(ctx, ts)
	serveArgs := []string{"serve", "--listen", listen}
	if dns != "" {
		serveArgs = append(serveArgs, "--allow-host", dns)
	}
	how, err := a.hostInstall(ctx, self, serveArgs)
	if err != nil {
		return err
	}
	if !a.hostAnswers(listen) {
		return fmt.Errorf("%s started, but nothing answers on http://%s/api/health yet; see %s", how, listen, filepath.Join(a.Home, "host.log"))
	}
	fmt.Fprintf(a.Stdout, "Hosting this desk (%s): http://%s/\n", how, listen)
	if port <= 0 || dns == "" {
		if dns == "" && port > 0 {
			fmt.Fprintln(a.Stdout, "No tailnet here (tailscale is missing or logged out), so only this machine reaches it.")
		}
		return nil
	}
	a.publish(ctx, ts, dns, port, listen)
	return nil
}

// hostAnswers waits up to ten seconds for the server on listen to answer.
func (a *App) hostAnswers(listen string) bool {
	if a.Exec != nil { // a test: nothing was started
		return true
	}
	for range 50 {
		if resp, err := http.Get("http://" + listen + "/api/health"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

// publish makes tailscale serve https://dns:port/ from the desk server on
// listen, unless it does already, and says how it went.
func (a *App) publish(ctx context.Context, ts, dns string, port int, listen string) {
	u := "https://" + dns + "/"
	if port != 443 {
		u = "https://" + dns + ":" + strconv.Itoa(port) + "/"
	}
	target := "http://" + listen
	switch to := a.serveProxy(ctx, ts, dns, port); {
	case to == target:
		// Published already, by an earlier host or by hand (a one-time
		// sudo where tailscale refuses this user): nothing to change.
		fmt.Fprintf(a.Stdout, "On the tailnet already: %s\n", u)
	case to != "":
		fmt.Fprintf(a.Stdout, "Not published on the tailnet: tailscale serves port %d to %s already. "+
			"Set another [host] tailnet_port, or free the port: sudo tailscale serve --https=%d off\n", port, to, port)
		return
	default:
		if out, err := a.runExt(ctx, nil, ts, "serve", "--bg", "--https="+strconv.Itoa(port), target); err != nil {
			// The server runs regardless: a machine that only syncs with
			// the hub needs no address of its own.
			fmt.Fprintf(a.Stdout, "Not published on the tailnet: tailscale serve failed: %v: %s\n", err, out)
			if strings.Contains(out, "operator") || strings.Contains(out, "root") || strings.Contains(out, "denied") {
				// Not --operator: that would let every process of this
				// user reconfigure tailscale (down, exit nodes, funnel).
				fmt.Fprintf(a.Stdout, "Publish it once as root; tailscale keeps it across reboots:\n  sudo tailscale serve --bg --https=%d %s\n", port, target)
			}
			return
		}
		fmt.Fprintf(a.Stdout, "On the tailnet: %s\n", u)
	}
	fmt.Fprintf(a.Stdout, "For the other machines to sync with it, name it in [sync.peers] in their config:\n  %q = %q\n"+
		"and give each side the other's token: `agent-desk sync token` there, piped into `agent-desk sync trust <host>` here.\n",
		a.Host, u)
}

// serveProxy is where tailscale serve sends https://dns:port/ ("" when it
// serves nothing there, or cannot say). Reading it needs no privilege.
func (a *App) serveProxy(ctx context.Context, ts, dns string, port int) string {
	out, err := a.runExt(ctx, nil, ts, "serve", "status", "--json")
	if err != nil {
		return ""
	}
	var st struct {
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
	}
	if json.Unmarshal([]byte(out), &st) != nil {
		return ""
	}
	return st.Web[dns+":"+strconv.Itoa(port)].Handlers["/"].Proxy
}

// hostInstall makes the desk server run for good and returns how.
func (a *App) hostInstall(ctx context.Context, self string, serveArgs []string) (string, error) {
	logPath := filepath.Join(a.Home, "host.log")
	env := map[string]string{"PATH": os.Getenv("PATH")}
	for _, k := range []string{"AGENT_DESK_HOME", "AGENT_DESK_CONFIG", "AGENT_DESK_HOST"} {
		if v := a.Env.Getenv(k); v != "" {
			env[k] = v
		}
	}
	switch runtime.GOOS {
	case "darwin":
		dir := filepath.Join(a.Env.Home, "Library", "LaunchAgents")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		plist := filepath.Join(dir, hostLabel+".plist")
		if err := os.WriteFile(plist, []byte(launchdPlist(hostLabel, append([]string{self}, serveArgs...), env, logPath)), 0o644); err != nil {
			return "", err
		}
		if err := a.hostRegister(ctx, plist); err != nil {
			return "", err
		}
		return "launchd agent " + hostLabel, nil
	case "linux":
		dir := filepath.Join(a.Env.Home, ".config", "systemd", "user")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		unit := filepath.Join(dir, "agent-desk-host.service")
		if err := os.WriteFile(unit, []byte(systemdUnit(append([]string{self}, serveArgs...), env)), 0o644); err != nil {
			return "", err
		}
		for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "--now", "agent-desk-host.service"}} {
			if out, err := a.runExt(ctx, nil, "systemctl", args...); err != nil {
				return "", fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, out)
			}
		}
		return "systemd user service agent-desk-host", nil
	}
	return "", fmt.Errorf("host keeps the server running with launchd or systemd; on %s, run `agent-desk serve` under your own supervisor", runtime.GOOS)
}

// hostRegisterRetry is the wait between attempts to load the launch agent
// (tests shorten it).
var hostRegisterRetry = 2 * time.Second

// hostRegister loads the launch agent at plist, in place of the one loaded.
func (a *App) hostRegister(ctx context.Context, plist string) error {
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_, _ = a.runExt(ctx, nil, "launchctl", "bootout", domain+"/"+hostLabel)
	// bootout returns before launchd has let go of the job, and loading it
	// fails until then; giving up would leave the desk without a server.
	for try := 1; ; try++ {
		out, err := a.runExt(ctx, nil, "launchctl", "bootstrap", domain, plist)
		if err == nil {
			return nil
		}
		if try == 6 || ctx.Err() != nil {
			return fmt.Errorf("launchctl bootstrap: %v: %s", err, out)
		}
		time.Sleep(hostRegisterRetry)
	}
}

// hostRestart runs the installed server anew, as after an update, and returns
// how. On macOS it registers the launch agent again: launchd keeps the
// signature of the program it registered and refuses an updated one, so
// "launchctl kickstart" would leave the desk without a server.
func (a *App) hostRestart(ctx context.Context, goos string) (string, error) {
	notHosting := errors.New("this machine is not hosting its desk; run agent-desk host")
	switch goos {
	case "darwin":
		plist := filepath.Join(a.Env.Home, "Library", "LaunchAgents", hostLabel+".plist")
		if _, err := os.Stat(plist); err != nil {
			return "", notHosting
		}
		return "launchd agent " + hostLabel, a.hostRegister(ctx, plist)
	case "linux":
		if _, err := os.Stat(filepath.Join(a.Env.Home, ".config", "systemd", "user", "agent-desk-host.service")); err != nil {
			return "", notHosting
		}
		if out, err := a.runExt(ctx, nil, "systemctl", "--user", "restart", "agent-desk-host.service"); err != nil {
			return "", fmt.Errorf("systemctl --user restart: %v: %s", err, out)
		}
		return "systemd user service agent-desk-host", nil
	}
	return "", fmt.Errorf("host keeps the server running with launchd or systemd; on %s, restart `agent-desk serve` with your own supervisor", goos)
}

func (a *App) hostStop(ctx context.Context, ts string, port int) error {
	stopped := ""
	switch runtime.GOOS {
	case "darwin":
		plist := filepath.Join(a.Env.Home, "Library", "LaunchAgents", hostLabel+".plist")
		if _, err := os.Stat(plist); err == nil {
			_, _ = a.runExt(ctx, nil, "launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+hostLabel)
			if err := os.Remove(plist); err != nil {
				return err
			}
			stopped = "launchd agent " + hostLabel
		}
	case "linux":
		unit := filepath.Join(a.Env.Home, ".config", "systemd", "user", "agent-desk-host.service")
		if _, err := os.Stat(unit); err == nil {
			_, _ = a.runExt(ctx, nil, "systemctl", "--user", "disable", "--now", "agent-desk-host.service")
			if err := os.Remove(unit); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			stopped = "systemd user service agent-desk-host"
		}
	}
	if stopped == "" {
		if s, ok := a.deskServer(); ok {
			return fmt.Errorf("host did not start the desk server running here (pid %d on %s), so it leaves it alone", s.PID, s.Listen)
		}
		fmt.Fprintln(a.Stdout, "This machine is not hosting its desk.")
		return nil
	}
	fmt.Fprintf(a.Stdout, "Stopped hosting this desk (%s).\n", stopped)
	if ts != "" && port > 0 {
		if out, err := a.runExt(ctx, nil, ts, "serve", "--https="+strconv.Itoa(port), "off"); err != nil && !strings.Contains(out, "does not exist") {
			fmt.Fprintf(a.Stdout, "Its tailnet address stays (tailscale serve refused: %s); remove it as root:\n  sudo tailscale serve --https=%d off\n", strings.TrimSpace(out), port)
		}
	}
	return nil
}

// launchdPlist is a launch agent that keeps args running.
func launchdPlist(label string, args []string, env map[string]string, logPath string) string {
	var b strings.Builder
	esc := html.EscapeString
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + esc(label) + `</string>
  <key>ProgramArguments</key>
  <array>
`)
	for _, a := range args {
		b.WriteString("    <string>" + esc(a) + "</string>\n")
	}
	b.WriteString("  </array>\n  <key>EnvironmentVariables</key>\n  <dict>\n")
	for _, k := range sortedStrKeys(env) {
		b.WriteString("    <key>" + esc(k) + "</key><string>" + esc(env[k]) + "</string>\n")
	}
	b.WriteString(`  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>5</integer>
  <key>StandardOutPath</key><string>` + esc(logPath) + `</string>
  <key>StandardErrorPath</key><string>` + esc(logPath) + `</string>
</dict>
</plist>
`)
	return b.String()
}

// systemdUnit is a user service that keeps args running.
func systemdUnit(args []string, env map[string]string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = strconv.Quote(a)
	}
	var b strings.Builder
	b.WriteString("[Unit]\nDescription=agent-desk: this machine's desk server\n\n[Service]\n")
	for _, k := range sortedStrKeys(env) {
		b.WriteString("Environment=" + strconv.Quote(k+"="+env[k]) + "\n")
	}
	b.WriteString("ExecStart=" + strings.Join(q, " ") + "\nRestart=always\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n")
	return b.String()
}

func sortedStrKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
