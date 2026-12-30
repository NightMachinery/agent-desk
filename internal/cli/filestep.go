package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/NightMachinery/agent-desk/internal/config"
	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/media"
	"github.com/NightMachinery/agent-desk/internal/resource"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// File steps ([[on_file]], desk.FileStep): when an agent files an item with
// a matching file, the desk server of the machine it was filed on runs the
// step's command on it. The server starts it, not the filing command: that
// one may run in an agent's sandbox, which the step would inherit, and must
// not be held up. Each step gets a detached process of its own
// (`file-step`), so a restart of the server does not cut it short, and one
// that waits holds up no other.
//
// A step whose turn it is not, because the resource it needs is taken or its
// command says so (exit 75), waits and is tried again until fileStepWait
// after the filing. Its process holds a lock all the while, so the server
// sees when one died waiting, and starts it again.

// fileStepEvery is how often the server looks for newly filed files.
var fileStepEvery = 3 * time.Second

// fileStepMaxAge is how long ago an item may have been filed and still have
// its step started, so that a new [[on_file]] does not run on every old file
// while one filed during a restart is not missed.
const fileStepMaxAge = time.Hour

// fileStepWait is how long after the filing a step gives up on its turn.
const fileStepWait = 24 * time.Hour

// fileStepRecheck is how often a waiting step looks whether it is still
// wanted, and how long one waits after its command said "not now".
var fileStepRecheck = time.Minute

// fileStepTerm is how long a command past its limit has to stop by itself.
var fileStepTerm = 30 * time.Second

// fileStep is one step on one file of an item.
type fileStep struct {
	item, name, sha string
}

func (s fileStep) args() []string { return []string{"file-step", s.item, s.name, s.sha} }

// fileStepsOf are the steps e's files are due and have not had.
func (a *App) fileStepsOf(d *desk.Desk, c config.Config, e store.Event) []fileStep {
	switch e.Kind {
	case "ask", "tell", "done", "deliverable":
	default:
		return nil
	}
	if e.Host != a.Host || len(c.OnFile) == 0 || d.SupersededBy(e) != "" {
		return nil
	}
	var out []fileStep
	seen := map[fileStep]bool{}
	for _, r := range media.Of(e) {
		for _, rule := range c.OnFile {
			st := fileStep{e.ID, rule.Name, r.SHA256}
			if seen[st] || !rule.For(r.Name, desk.NodeOf(e)) || !r.Present(a.Home) {
				continue
			}
			seen[st] = true
			if a.fileStepState(d, st) == "" {
				out = append(out, st)
			}
		}
	}
	return out
}

// fileStepState is how far st got; empty when it never began.
func (a *App) fileStepState(d *desk.Desk, st fileStep) string {
	for _, s := range d.FileSteps(st.item, st.sha) {
		if s.Name == st.name {
			return s.State
		}
	}
	return ""
}

// fileStepLoop starts the steps of newly filed items, and looks after those
// whose process died.
func (s *server) fileStepLoop(ctx context.Context) {
	tick := time.NewTicker(fileStepEvery)
	defer tick.Stop()
	last := ""
	started := map[fileStep]bool{}
	nextStale := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		stamp, err := s.stamp()
		if err != nil {
			continue
		}
		stale := !time.Now().Before(nextStale)
		if stamp == last && !stale {
			continue
		}
		app, _, _ := s.userApp()
		if err := app.fileStepPass(started, stale); err != nil {
			fmt.Fprintf(s.logger, "agent-desk: file steps: %v\n", err)
			continue
		}
		last = stamp
		if stale {
			nextStale = time.Now().Add(time.Minute)
		}
	}
}

func (a *App) fileStepPass(started map[fileStep]bool, stale bool) error {
	c, err := a.config()
	if err != nil {
		return err
	}
	d, err := a.loadEvents()
	if err != nil {
		return err
	}
	if stale {
		if err := a.staleFileSteps(d, c); err != nil {
			return err
		}
	}
	if len(c.OnFile) == 0 {
		return nil
	}
	for i := len(d.Events) - 1; i >= 0; i-- {
		e := d.Events[i]
		if d.Now.Sub(desk.Time(e)) > fileStepMaxAge {
			if e.Host == a.Host {
				break
			}
			continue // another machine's, whose clock or sync may lag
		}
		for _, st := range a.fileStepsOf(d, c, e) {
			if started[st] {
				continue
			}
			started[st] = true
			if err := a.spawn(st.args()); err != nil {
				return err
			}
		}
	}
	return nil
}

// staleFileSteps looks after the steps whose process died, or whose machine
// was restarted: one that waited is started again, and one that was running
// is said to have failed.
func (a *App) staleFileSteps(d *desk.Desk, c config.Config) error {
	limit := map[string]time.Duration{}
	for _, r := range c.OnFile {
		limit[r.Name] = r.Limit()
	}
	for id, steps := range d.UnfinishedFileSteps() {
		e, ok := d.ByID[id]
		if !ok || e.Host != a.Host {
			continue
		}
		for _, s := range steps {
			if s.State == desk.StepWaiting {
				st := fileStep{id, s.Name, s.SHA256}
				done, free, err := a.fileStepLock(st)
				if err != nil {
					return err
				}
				if free {
					done()
					if err := a.spawn(st.args()); err != nil {
						return err
					}
				}
				continue
			}
			max, known := limit[s.Name]
			if !known {
				max = 15 * time.Minute
			}
			at, err := time.Parse(time.RFC3339, s.TS)
			if err != nil || d.Now.Sub(at) < max+fileStepTerm+time.Minute {
				continue
			}
			text := "It was interrupted and did not finish."
			for _, r := range c.OnFile {
				if r.Name == s.Name && r.Failed != "" {
					text = r.Failed
				}
			}
			if err := a.fileStepSay(e, s.Name, s.SHA256, desk.StepFailed, text); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) fileStepSay(e store.Event, name, sha, state, text string) error {
	x := a.event("filestep", e.Path, ident.From{}, "filestep", map[string]any{
		"name": name, "sha256": sha, "state": state, "text": text})
	x.Ref = e.ID
	return a.commit([]store.Event{x}, "-")
}

// fileStepLock takes st's lock, which its process holds from start to end; it
// is not free while another has it. done frees it and tidies its file away.
func (a *App) fileStepLock(st fileStep) (done func(), free bool, err error) {
	dir := filepath.Join(a.Home, "filesteps")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, err
	}
	sum := sha256.Sum256([]byte(strings.Join(st.args(), "\x00")))
	name := filepath.Join(dir, hex.EncodeToString(sum[:12])+".lock")
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() {
		os.Remove(name) // while locked, so that nobody else's goes
		f.Close()
	}, true, nil
}

// cmdFileStep is `file-step <id> <name> <sha256>`: run that step on that file
// of the item, when its turn comes. The desk server starts it.
func (a *App) cmdFileStep(args []string) error {
	o, err := parse(args, nil, nil, 3, 3)
	if err != nil {
		return err
	}
	if s := ident.Resolve(a.Env).Session; s != "" {
		return errors.New("file-step is the desk server's; it runs by itself when a file is filed")
	}
	st := fileStep{o.pos[0], o.pos[1], o.pos[2]}
	done, free, err := a.fileStepLock(st)
	if err != nil || !free {
		return err
	}
	defer done()
	return (&stepRun{a: a, fileStep: st}).run()
}

// stepRun is one step's process at work.
type stepRun struct {
	a *App
	fileStep
	e       store.Event
	id      string // e as people see it
	rule    config.OnFile
	ref     media.Ref
	waiting bool             // the item says that it waits
	quiet   bool             // the command said "not now" before: the next tries are not announced
	last    string           // what it said then
	slot    *resource.Holder // held or waited for
}

func (r *stepRun) say(state, text string) error {
	r.waiting = state == desk.StepWaiting
	return r.a.fileStepSay(r.e, r.name, r.sha, state, text)
}

func (r *stepRun) wait() error {
	if r.waiting {
		return nil
	}
	return r.say(desk.StepWaiting, firstOf(r.rule.Waiting, "Waits for its turn."))
}

func (r *stepRun) freeSlot() {
	if r.slot != nil {
		if err := r.a.pool().Drop(r.slot.ID); err != nil {
			fmt.Fprintf(r.a.Stderr, "agent-desk: %s: freeing the slot: %v\n", r.name, err)
		}
		r.slot = nil
	}
}

func (r *stepRun) run() error {
	defer r.freeSlot()
	for {
		if wanted, err := r.wanted(); err != nil || !wanted {
			return err
		}
		if r.rule.Resource != "" {
			// Its place in the queue is kept from one round to the next.
			got, err := r.takeSlot()
			if err != nil {
				return err
			}
			if !got {
				continue
			}
		}
		again, err := r.command()
		r.freeSlot()
		if err != nil || !again {
			return err
		}
		if err := r.wait(); err != nil {
			return err
		}
		r.quiet = true
		time.Sleep(fileStepRecheck)
	}
}

// wanted reads the desk and the config again and reports whether the step is
// still to be done; if it waited in vain, the item says why.
func (r *stepRun) wanted() (bool, error) {
	c, err := r.a.config()
	if err != nil {
		return false, err
	}
	d, err := r.a.loadEvents()
	if err != nil {
		return false, err
	}
	e, ok := d.ByID[r.item]
	if !ok {
		return false, nil // deleted
	}
	r.e, r.id = e, d.Display(e.ID)
	switch r.a.fileStepState(d, r.fileStep) {
	case "":
	case desk.StepWaiting:
		r.waiting = true
	default:
		return false, nil // done, or cut short while it ran
	}
	never := func(text string) (bool, error) {
		if !r.waiting {
			return false, nil
		}
		return false, r.say(desk.StepBusy, text)
	}
	found := false
	for _, rule := range c.OnFile {
		if rule.Name != r.name {
			continue
		}
		for _, ref := range media.Of(e) {
			if ref.SHA256 == r.sha && rule.For(ref.Name, desk.NodeOf(e)) {
				r.rule, r.ref, found = rule, ref, true
			}
		}
	}
	switch {
	case d.SupersededBy(e) != "":
		return never("Not done: a newer version replaced this one.")
	case !found:
		return never("Not done: it is no longer set up for this file.")
	case !r.ref.Present(r.a.Home):
		return never("Not done: the file is gone.")
	case d.Now.Sub(desk.Time(e)) > fileStepWait:
		return never(firstOf(r.last, r.rule.Busy, "It did not get its turn within a day."))
	}
	return true, nil
}

// takeSlot waits up to fileStepRecheck for a slot of the step's resource, and
// says on the item that it waits if there is none at once.
func (r *stepRun) takeSlot() (bool, error) {
	a := r.a
	def, slots, err := a.resourceDef(r.rule.Resource)
	if err != nil {
		return false, errors.Join(err, r.say(desk.StepFailed, firstOf(r.rule.Failed, "It needs something this desk does not have: "+err.Error())))
	}
	if r.slot == nil {
		h, _ := a.slotHolder(r.rule.Resource, r.name+": "+r.ref.Name)
		h.Agent = "the desk"
		r.slot = &h
	}
	for begin := time.Now(); ; time.Sleep(min(slotPoll, fileStepRecheck)) {
		got, _, err := a.pool().Try(def, slots, *r.slot, true)
		if err == nil && got {
			return true, nil
		}
		if err := errors.Join(err, r.wait()); err != nil {
			return false, err // it waits: the server starts it again
		}
		if time.Since(begin) >= fileStepRecheck {
			return false, nil
		}
	}
}

// command runs the step's command once and says what came of it. again is
// set when it said that it was not its turn.
func (r *stepRun) command() (again bool, err error) {
	a, rule := r.a, r.rule
	if !r.quiet {
		if err := r.say(desk.StepRunning, firstOf(rule.Running, "Running.")); err != nil {
			return false, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), rule.Limit())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", rule.Command, "sh", r.ref.Path(a.Home))
	cmd.Env = append(os.Environ(), "AGENT_DESK_HOME="+a.Home,
		"AGENT_DESK_FILE_NAME="+r.ref.Name, "AGENT_DESK_ITEM="+r.id, "AGENT_DESK_NODE="+desk.NodeOf(r.e))
	if r.slot != nil {
		cmd.Env = append(cmd.Env, slotEnv(rule.Resource)+"="+r.slot.ID)
	}
	cmd.Dir = a.Env.Home
	// Past its limit the command is asked to stop, so that it can clean up,
	// and killed only if it does not.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = fileStepTerm
	var out tail
	cmd.Stdout, cmd.Stderr = &out, a.Stderr
	err = cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // what is left of its group
	}
	line := out.lastLine()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return false, r.say(desk.StepOK, firstOf(line, "Done."))
	case ctx.Err() != nil:
		fmt.Fprintf(a.Stderr, "agent-desk: %s on %s stopped after %s\n", rule.Name, r.id, rule.Limit())
		return false, r.say(desk.StepFailed, firstOf(rule.Failed, fmt.Sprintf("It took longer than %s and was stopped.", humanDur(rule.Limit()))))
	case errors.As(err, &exit) && exit.ExitCode() == NoSlot:
		r.last = line
		return true, nil
	}
	fmt.Fprintf(a.Stderr, "agent-desk: %s on %s: %v\n", rule.Name, r.id, err)
	return false, r.say(desk.StepFailed, firstOf(line, rule.Failed, "It failed ("+err.Error()+"); hooks.log on "+a.Host+" has its output."))
}

func firstOf(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// tail keeps the end of what is written to it.
type tail struct{ b []byte }

const tailMax = 16 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > tailMax {
		t.b = append([]byte(nil), t.b[len(t.b)-tailMax:]...)
	}
	return len(p), nil
}

// lastLine is the last line with text, as one short plain line.
func (t *tail) lastLine() string {
	lines := bytes.Split(t.b, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, strings.ToValidUTF8(string(lines[i]), "")))
		if s == "" {
			continue
		}
		if r := []rune(s); len(r) > 300 {
			s = string(r[:299]) + "…"
		}
		return s
	}
	return ""
}
