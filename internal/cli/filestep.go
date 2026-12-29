package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/NightMachinery/agent-desk/internal/config"
	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/media"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// File steps ([[on_file]], desk.FileStep): when an agent files an item with
// a matching file, the desk server of the machine it was filed on runs the
// step's command on it. The server starts it, not the filing command: that
// one may run in an agent's sandbox, which the step would inherit, and must
// not be held up. Each item gets a detached process of its own
// (`file-step`), so a restart of the server does not cut a step short.

// fileStepEvery is how often the server looks for newly filed files.
var fileStepEvery = 3 * time.Second

// fileStepMaxAge is how long ago an item may have been filed and still have
// its step started, so that a new [[on_file]] does not run on every old file
// while one filed during a restart is not missed.
const fileStepMaxAge = time.Hour

// fileStepTerm is how long a command past its limit has to stop by itself.
var fileStepTerm = 30 * time.Second

type fileStep struct {
	rule config.OnFile
	ref  media.Ref
}

// fileStepsOf are the steps e's files are due and have not had.
func (a *App) fileStepsOf(d *desk.Desk, c config.Config, e store.Event) []fileStep {
	switch e.Kind {
	case "ask", "tell", "done", "deliverable":
	default:
		return nil
	}
	if e.Host != a.Host || len(c.OnFile) == 0 {
		return nil
	}
	var out []fileStep
	seen := map[string]bool{}
	for _, r := range media.Of(e) {
		for _, rule := range c.OnFile {
			key := rule.Name + "\x00" + r.SHA256
			if seen[key] || !rule.For(r.Name, desk.NodeOf(e)) || !r.Present(a.Home) {
				continue
			}
			seen[key] = true
			had := false
			for _, s := range d.FileSteps(e.ID, r.SHA256) {
				had = had || s.Name == rule.Name
			}
			if !had {
				out = append(out, fileStep{rule, r})
			}
		}
	}
	return out
}

// fileStepLoop starts the steps of newly filed items, and closes those whose
// process died.
func (s *server) fileStepLoop(ctx context.Context) {
	tick := time.NewTicker(fileStepEvery)
	defer tick.Stop()
	last := ""
	started := map[string]bool{}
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

func (a *App) fileStepPass(started map[string]bool, stale bool) error {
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
		if started[e.ID] || len(a.fileStepsOf(d, c, e)) == 0 {
			continue
		}
		started[e.ID] = true
		if err := a.spawn([]string{"file-step", e.ID}); err != nil {
			return err
		}
	}
	return nil
}

// staleFileSteps says so of a step that never ended: its process died, or
// the machine was restarted.
func (a *App) staleFileSteps(d *desk.Desk, c config.Config) error {
	limit := map[string]time.Duration{}
	for _, r := range c.OnFile {
		limit[r.Name] = r.Limit()
	}
	for id, steps := range d.RunningFileSteps() {
		e, ok := d.ByID[id]
		if !ok || e.Host != a.Host {
			continue
		}
		for _, s := range steps {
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

// cmdFileStep is `file-step <id>`: run the steps the item's files are due,
// one after the other. The desk server starts it.
func (a *App) cmdFileStep(args []string) error {
	o, err := parse(args, nil, nil, 1, 1)
	if err != nil {
		return err
	}
	if s := ident.Resolve(a.Env).Session; s != "" {
		return errors.New("file-step is the desk server's; it runs by itself when a file is filed")
	}
	c, err := a.config()
	if err != nil {
		return err
	}
	d, err := a.loadEvents()
	if err != nil {
		return err
	}
	e, err := d.Resolve(o.pos[0])
	if err != nil {
		return err
	}
	for _, st := range a.fileStepsOf(d, c, e) {
		if err := a.fileStepRun(d, e, st); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) fileStepRun(d *desk.Desk, e store.Event, st fileStep) error {
	r := st.rule
	say := func(state, text string) error { return a.fileStepSay(e, r.Name, st.ref.SHA256, state, text) }
	running := r.Running
	if running == "" {
		running = "Running."
	}
	if err := say(desk.StepRunning, running); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.Limit())
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", r.Command, "sh", st.ref.Path(a.Home))
	cmd.Env = append(os.Environ(), "AGENT_DESK_HOME="+a.Home,
		"AGENT_DESK_FILE_NAME="+st.ref.Name, "AGENT_DESK_ITEM="+d.Display(e.ID), "AGENT_DESK_NODE="+desk.NodeOf(e))
	cmd.Dir = a.Env.Home
	// Past its limit the command is asked to stop, so that it can clean up,
	// and killed only if it does not.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = fileStepTerm
	var out tail
	cmd.Stdout, cmd.Stderr = &out, a.Stderr
	err := cmd.Run()
	if ctx.Err() != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // what is left of its group
	}
	line := out.lastLine()
	var exit *exec.ExitError
	switch {
	case err == nil:
		if line == "" {
			line = "Done."
		}
		return say(desk.StepOK, line)
	case ctx.Err() != nil:
		fmt.Fprintf(a.Stderr, "agent-desk: %s on %s stopped after %s\n", r.Name, d.Display(e.ID), r.Limit())
		return say(desk.StepFailed, firstOf(r.Failed, fmt.Sprintf("It took longer than %s and was stopped.", humanDur(r.Limit()))))
	case errors.As(err, &exit) && exit.ExitCode() == NoSlot:
		return say(desk.StepBusy, firstOf(line, r.Busy, "It did not get its turn in time."))
	}
	fmt.Fprintf(a.Stderr, "agent-desk: %s on %s: %v\n", r.Name, d.Display(e.ID), err)
	return say(desk.StepFailed, firstOf(line, r.Failed, "It failed ("+err.Error()+"); hooks.log on "+a.Host+" has its output."))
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
