package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/ids"
	"github.com/NightMachinery/agent-desk/internal/resource"
	"github.com/NightMachinery/agent-desk/internal/settings"
)

// Resources (internal/resource): what a machine has only so much of, such as
// running emulators. `resource run` holds a slot while a command runs;
// `resource take` and `release` hold one over several commands of an agent
// session. Any agent may, workers too, and scripts outside any session may
// `run`. The user sets how many slots there are (resource.slots).

// NoSlot is the exit status when no slot was free in time (EX_TEMPFAIL).
const NoSlot = 75

const (
	takeDefault = time.Hour
	takeMax     = 8 * time.Hour
	waitDefault = time.Hour
)

// slotPoll is how often a waiting command looks again.
var slotPoll = 3 * time.Second

func (a *App) cmdResource(args []string) error {
	if len(args) == 0 {
		return usagef("resource run|take|release|status; see agent-desk help")
	}
	rest := args[1:]
	switch args[0] {
	case "run":
		return a.resourceRun(rest)
	case "take":
		return a.resourceTake(rest)
	case "release":
		return a.resourceRelease(rest)
	case "status":
		return a.resourceStatus(rest)
	}
	return usagef("unknown resource command %q: run, take, release or status", args[0])
}

func (a *App) pool() *resource.Pool {
	p := resource.Open(a.Home, a.Now)
	if a.Procs != nil {
		p.Procs = a.Procs
	}
	return p
}

// resources are the kinds of slot this desk knows, and how many of each.
func (a *App) resources() (map[string]resource.Def, resource.Slots, error) {
	c, err := a.config()
	if err != nil {
		return nil, nil, err
	}
	d, err := a.loadEvents()
	if err != nil {
		return nil, nil, err
	}
	r, err := a.settings(d)
	if err != nil {
		return nil, nil, err
	}
	v, _ := r.Resolve("resource.slots", "", settings.Any)
	slots, err := resource.ParseSlots(v)
	if err != nil {
		return nil, nil, err
	}
	defs := map[string]resource.Def{}
	for n, def := range resource.BuiltIn {
		defs[n] = def
	}
	for _, n := range slots.Names() {
		if _, ok := defs[n]; !ok {
			defs[n] = resource.Def{}
		}
	}
	for n, x := range c.Resources {
		defs[n] = resource.Def{Processes: x.Processes}
	}
	return defs, slots, nil
}

func (a *App) resourceDef(name string) (resource.Def, int, error) {
	defs, slots, err := a.resources()
	if err != nil {
		return resource.Def{}, 0, err
	}
	def, ok := defs[name]
	if !ok {
		var names []string
		for n := range defs {
			names = append(names, n)
		}
		slices.Sort(names)
		return def, 0, usagef("no resource %q; this desk has %s", name, strings.Join(names, ", "))
	}
	return def, slots.For(name, a.Host), nil
}

// slotWait reads --wait and --timeout: how long to wait for a slot.
func slotWait(o opts) (time.Duration, error) {
	if s := o.vals["timeout"]; s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < 0 {
			return 0, usagef("--timeout is a duration, such as 5m")
		}
		return d, nil
	}
	if o.bools["wait"] {
		return waitDefault, nil
	}
	return 0, nil
}

// acquire gets h a slot, waiting for it up to wait.
func (a *App) acquire(def resource.Def, slots int, h resource.Holder, wait time.Duration) (resource.Status, error) {
	p := a.pool()
	start := time.Now()
	told, lastRead := false, start
	for {
		ok, st, err := p.Try(def, slots, h, wait > 0)
		if err != nil {
			return st, err
		}
		if st.Blind != "" && !told {
			fmt.Fprintf(a.Stderr, "agent-desk: cannot see running programs (%s), so one without a slot is not counted\n", st.Blind)
		}
		if ok {
			if told {
				fmt.Fprintf(a.Stderr, "agent-desk: got the %s slot after %s\n", h.Resource, humanDur(time.Since(start)))
			}
			return st, nil
		}
		left := wait - time.Since(start)
		if left <= 0 {
			if wait > 0 {
				_ = p.Drop(h.ID)
				return st, exitError{NoSlot, fmt.Sprintf("no %s slot within %s: %s", h.Resource, humanDur(wait), st.Users())}
			}
			return st, exitError{NoSlot, fmt.Sprintf("no %s slot is free: %s. Wait your turn with --wait", h.Resource, st.Users())}
		}
		if !told {
			told = true
			fmt.Fprintf(a.Stderr, "agent-desk: waiting up to %s for a slot (%s): %s\n", humanDur(wait), h.Resource, st.Users())
		}
		time.Sleep(min(slotPoll, left))
		if time.Since(lastRead) > 30*time.Second {
			// The user may have changed how many there are.
			lastRead = time.Now()
			if d, n, err := a.resourceDef(h.Resource); err == nil {
				def, slots = d, n
			}
		}
	}
}

// slotHolder is this command as the holder of a slot, which it holds or waits
// for as long as its process lives.
func (a *App) slotHolder(name, reason string) (resource.Holder, ident.From) {
	from := ident.Resolve(a.Env)
	who := from.Title
	if who == "" && from.Session != "" {
		who = from.Agent + " " + short8(from.Session)
	}
	pid := os.Getpid()
	return resource.Holder{ID: ids.New(a.Now()), Resource: name, Reason: reason, Since: a.Now(),
		PID: pid, Start: a.processStart(pid), Session: from.Session, Paseo: from.Paseo, Agent: who}, from
}

// slotEnv names the slot a command runs under, so that a `resource run`
// inside it uses the same one instead of waiting for itself.
func slotEnv(name string) string {
	return "AGENT_DESK_SLOT_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

func (a *App) resourceRun(args []string) error {
	cut := slices.Index(args, "--")
	if cut < 0 || cut == len(args)-1 {
		return usagef("resource run NAME --reason R [--wait] [--timeout 5m] -- COMMAND [ARG...]")
	}
	argv := args[cut+1:]
	o, err := parse(args[:cut], []string{"wait"}, []string{"reason", "timeout"}, 1, 1)
	if err != nil {
		return err
	}
	name, reason := o.pos[0], strings.TrimSpace(o.vals["reason"])
	if reason == "" {
		return usagef("resource run needs --reason 'what it is for'")
	}
	wait, err := slotWait(o)
	if err != nil {
		return err
	}
	def, slots, err := a.resourceDef(name)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath(argv[0]); err != nil {
		return err
	}
	st, err := a.pool().Status(name, def, slots)
	if err != nil {
		return err
	}
	h, _ := a.slotHolder(name, reason)
	for _, x := range st.Held {
		if x.ID == a.Env.Getenv(slotEnv(name)) {
			return a.runUnder(argv, "") // inside a run that holds one
		}
		if h.Session != "" && x.Session == h.Session && !x.Until.IsZero() {
			return usagef("this session already holds the %s slot (resource take): run the command itself, or release the slot first", name)
		}
	}
	if _, err := a.acquire(def, slots, h, wait); err != nil {
		return err
	}
	defer func() {
		if err := a.pool().Drop(h.ID); err != nil {
			fmt.Fprintf(a.Stderr, "agent-desk: freeing the %s slot: %v\n", name, err)
		}
	}()
	return a.runUnder(argv, slotEnv(name)+"="+h.ID)
}

// processStart is when pid started, zero when unknown.
func (a *App) processStart(pid int) time.Time {
	procs, err := a.pool().Procs()
	if err != nil {
		return time.Time{}
	}
	for _, x := range procs {
		if x.PID == pid {
			return x.Start
		}
	}
	return time.Time{}
}

// runUnder runs argv in place of this process: its input, output and exit
// status, and the signals sent here.
func (a *App) runUnder(argv []string, env string) error {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = a.Env.Cwd
	cmd.Env = os.Environ()
	if env != "" {
		cmd.Env = append(cmd.Env, env)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = a.Stdin, a.Stdout, a.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		select {
		case s := <-sigs:
			_ = cmd.Process.Signal(s)
		case err := <-done:
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
					return exitError{128 + int(ws.Signal()), ""}
				}
				return exitError{exit.ExitCode(), ""}
			}
			return err
		}
	}
}

func (a *App) resourceTake(args []string) error {
	o, err := parse(args, []string{"wait"}, []string{"reason", "for", "timeout"}, 1, 1)
	if err != nil {
		return err
	}
	name, reason := o.pos[0], strings.TrimSpace(o.vals["reason"])
	if reason == "" {
		return usagef("resource take needs --reason 'what it is for'")
	}
	hold := takeDefault
	if s := o.vals["for"]; s != "" {
		if hold, err = time.ParseDuration(s); err != nil || hold <= 0 || hold > takeMax {
			return usagef("--for is a duration up to %s, such as 2h", humanDur(takeMax))
		}
	}
	wait, err := slotWait(o)
	if err != nil {
		return err
	}
	def, slots, err := a.resourceDef(name)
	if err != nil {
		return err
	}
	h, from := a.slotHolder(name, reason)
	if from.Session == "" {
		return errors.New("cannot tell which agent session this is; outside one, use agent-desk resource run")
	}
	until := a.Now().Add(hold)
	renewed, err := a.pool().Renew(name, from.Session, until, reason)
	if err != nil {
		return err
	}
	if !renewed {
		if _, err := a.acquire(def, slots, h, wait); err != nil {
			return err
		}
		// Granted to this command; from now on it is the session's.
		until = a.Now().Add(hold)
		h.PID, h.Start = a.sessionProcess(from.Agent)
		if err := a.pool().Give(h.ID, h.PID, h.Start, until); err != nil {
			return err
		}
	}
	fmt.Fprintf(a.Stdout, "You have the %s slot until %s. When you are done, stop what uses it, then:\n    agent-desk resource release %s\n",
		name, until.Local().Format("15:04"), name)
	return nil
}

// sessionProcess is the agent process this command runs under, which a taken
// slot lives with. 0 when it cannot be told: then only its time ends it.
func (a *App) sessionProcess(agent string) (int, time.Time) {
	procs, err := a.pool().Procs()
	if err != nil {
		return 0, time.Time{}
	}
	by := map[int]resource.Proc{}
	for _, p := range procs {
		by[p.PID] = p
	}
	for pid, n := os.Getppid(), 0; pid > 1 && n < 64; n++ {
		p, ok := by[pid]
		if !ok {
			break
		}
		if ident.AgentOfBinary(filepath.Base(p.Path)) == agent {
			return p.PID, p.Start
		}
		pid = p.PPID
	}
	return 0, time.Time{}
}

func (a *App) resourceRelease(args []string) error {
	o, err := parse(args, nil, nil, 1, 1)
	if err != nil {
		return err
	}
	name := o.pos[0]
	def, slots, err := a.resourceDef(name)
	if err != nil {
		return err
	}
	from := ident.Resolve(a.Env)
	if from.Session == "" {
		return errors.New("cannot tell which agent session this is")
	}
	had, err := a.pool().Release(name, from.Session)
	if err != nil {
		return err
	}
	if !had {
		fmt.Fprintf(a.Stdout, "You held no %s slot (its time may have run out).\n", name)
	} else {
		fmt.Fprintf(a.Stdout, "Released the %s slot.\n", name)
	}
	if st, err := a.pool().Status(name, def, slots); err == nil && len(st.Others) > 0 {
		fmt.Fprintf(a.Stdout, "Still running without a slot, and counted as taken: %s. If it is yours, stop it.\n", st.Users())
	}
	return nil
}

func (a *App) resourceStatuses(name string) ([]resource.Status, error) {
	defs, slots, err := a.resources()
	if err != nil {
		return nil, err
	}
	var names []string
	for n := range defs {
		if name == "" || n == name {
			names = append(names, n)
		}
	}
	if name != "" && len(names) == 0 {
		_, _, err := a.resourceDef(name)
		return nil, err
	}
	slices.Sort(names)
	out := []resource.Status{}
	for _, n := range names {
		st, err := a.pool().Status(n, defs[n], slots.For(n, a.Host))
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func (a *App) resourceStatus(args []string) error {
	o, err := parse(args, nil, []string{"format"}, 0, 1)
	if err != nil {
		return err
	}
	name := ""
	if len(o.pos) > 0 {
		name = o.pos[0]
	}
	all, err := a.resourceStatuses(name)
	if err != nil {
		return err
	}
	switch o.vals["format"] {
	case "json":
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(all)
	case "":
	default:
		return usagef("--format is json")
	}
	hm := func(t time.Time) string { return t.Local().Format("15:04") }
	for _, st := range all {
		fmt.Fprintf(a.Stdout, "%s: %d of %d in use on %s\n", st.Name, st.Taken(), st.Slots, a.Host)
		for _, h := range st.Held {
			until := ""
			if !h.Until.IsZero() {
				until = ", until " + hm(h.Until)
			}
			fmt.Fprintf(a.Stdout, "  %s since %s%s: %s\n", h.Who(), hm(h.Since), until, h.Reason)
		}
		for _, p := range st.Others {
			fmt.Fprintf(a.Stdout, "  %s since %s, without a slot (process %d)\n", p.Name, hm(p.Start), p.PID)
		}
		for i, h := range st.Waiting {
			fmt.Fprintf(a.Stdout, "  waiting %d: %s since %s: %s\n", i+1, h.Who(), hm(h.Since), h.Reason)
		}
		if st.Blind != "" {
			fmt.Fprintf(a.Stdout, "  cannot see running programs: %s\n", st.Blind)
		}
	}
	return nil
}

// apiResources is GET api/resources: this machine's slots, for Settings.
func (s *server) apiResources(w http.ResponseWriter, r *http.Request) {
	app, _, _ := s.userApp()
	all, err := app.resourceStatuses("")
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"host": app.Host, "resources": all})
}
