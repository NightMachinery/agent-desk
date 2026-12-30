// Package resource hands out slots of what a machine has only so much of,
// such as running emulators: how many holders each resource takes is the
// setting resource.slots, and who holds and who waits is a file in the desk
// (resources/state.json), one per machine. It is not kept as events, which
// would copy a machine's passing state to every other.
//
// A lease holds one slot for as long as a process lives: the command
// wrapper of `resource run`, or the agent session of `resource take`, which
// also ends by its time. Those who wait are served in the order they came,
// and a waiter whose process is gone loses its place.
//
// Not everything takes a slot first, so a resource can name the programs
// that use it (Def.Processes): one that runs without a lease of its own
// counts as a taken slot too. Nothing here ever stops a process.
package resource

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Def is a kind of resource.
type Def struct {
	// Processes are globs for the programs that each use one slot, matched
	// against the program's file name, or its whole path when the glob
	// holds a slash (where * also matches slashes).
	Processes []string
}

// BuiltIn are the resources every desk has.
var BuiltIn = map[string]Def{
	// The Android emulator, not other QEMU machines.
	"emulator": {Processes: []string{"*/emulator/qemu/*/qemu-system-*"}},
}

// DefaultSlots is the built-in value of resource.slots.
const DefaultSlots = "emulator=1"

// MaxSlots bounds a slot count, against a typing slip.
const MaxSlots = 99

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// ValidName reports whether s can name a resource.
func ValidName(s string) bool { return nameRE.MatchString(s) }

// Slots is resource.slots read: a count by "name" or "name@host".
type Slots map[string]int

// ParseSlots reads resource.slots: "emulator=1, emulator@laptop=2".
func ParseSlots(value string) (Slots, error) {
	out := Slots{}
	for _, f := range strings.Split(value, ",") {
		if f = strings.TrimSpace(f); f == "" {
			continue
		}
		key, num, ok := strings.Cut(f, "=")
		key = strings.TrimSpace(key)
		name, host, at := strings.Cut(key, "@")
		n, err := strconv.Atoi(strings.TrimSpace(num))
		if !ok || err != nil || n < 0 || n > MaxSlots || !ValidName(name) || (at && (host == "" || strings.ContainsAny(host, "@ \t"))) {
			return nil, fmt.Errorf("resource.slots: %q: write name=N or name@machine=N, with N from 0 to %d, such as emulator=1", f, MaxSlots)
		}
		if _, twice := out[key]; twice {
			return nil, fmt.Errorf("resource.slots names %s twice", key)
		}
		out[key] = n
	}
	return out, nil
}

// For is how many slots resource name has on host: 1 unless set.
func (s Slots) For(name, host string) int {
	if n, ok := s[name+"@"+host]; ok {
		return n
	}
	if n, ok := s[name]; ok {
		return n
	}
	return 1
}

// Names are the resources the setting names.
func (s Slots) Names() []string {
	seen := map[string]bool{}
	for k := range s {
		n, _, _ := strings.Cut(k, "@")
		seen[n] = true
	}
	var out []string
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Proc is a running process.
type Proc struct {
	PID, PPID int
	Start     time.Time // to the second
	Path      string    // the program, as the process table names it
}

// Holder is who holds or waits for a slot.
type Holder struct {
	ID       string    `json:"id"`
	Resource string    `json:"resource"`
	Reason   string    `json:"reason"`
	Since    time.Time `json:"since"`
	// PID and Start name the process the slot lives with; without a PID
	// only Until ends it.
	PID     int       `json:"pid,omitempty"`
	Start   time.Time `json:"start,omitzero"`
	Until   time.Time `json:"until,omitzero"` // take: when the slot is freed at the latest
	Session string    `json:"session,omitempty"`
	Paseo   string    `json:"paseo,omitempty"`
	Agent   string    `json:"agent,omitempty"` // its title, for people
}

// Who names a holder for people.
func (h Holder) Who() string {
	if h.Agent != "" {
		return h.Agent
	}
	if h.PID > 0 {
		return fmt.Sprintf("process %d", h.PID)
	}
	return "someone"
}

type state struct {
	Held    []Holder `json:"held"`
	Waiting []Holder `json:"waiting"`
}

// Status is one resource now.
type Status struct {
	Name    string   `json:"name"`
	Slots   int      `json:"slots"`
	Held    []Holder `json:"held"`
	Waiting []Holder `json:"waiting"` // next first
	// Others are the processes that use a slot nobody took for them.
	Others []Other `json:"others"`
	// Blind is set when the process table could not be read, so Others is
	// unknown.
	Blind string `json:"blind,omitempty"`
}

// Other is a program that runs without a slot.
type Other struct {
	PID   int       `json:"pid"`
	Start time.Time `json:"start"`
	Name  string    `json:"name"`
}

// Taken is how many slots are in use.
func (s Status) Taken() int { return len(s.Held) + len(s.Others) }

// Free is how many slots a newcomer could have, not counting those waiting.
func (s Status) Free() int { return s.Slots - s.Taken() }

// Users says who has the slots, for a refusal.
func (s Status) Users() string {
	var out []string
	for _, h := range s.Held {
		out = append(out, fmt.Sprintf("%s has it since %s (%s)", h.Who(), h.Since.Local().Format("15:04"), h.Reason))
	}
	for _, p := range s.Others {
		out = append(out, fmt.Sprintf("%s runs since %s without a slot (process %d)", p.Name, p.Start.Local().Format("15:04"), p.PID))
	}
	if len(out) == 0 {
		if s.Slots == 0 {
			return "the setting resource.slots allows none"
		}
		return "others are waiting first"
	}
	return strings.Join(out, "; ")
}

// Pool is the resources of one machine's desk.
type Pool struct {
	Dir   string // <desk>/resources
	Now   func() time.Time
	Procs func() ([]Proc, error)
}

// Open is the pool of the desk at home.
func Open(home string, now func() time.Time) *Pool {
	return &Pool{Dir: filepath.Join(home, "resources"), Now: now, Procs: Table}
}

// Table reads the process table, without the processes that ended and wait
// for their parent to notice (zombies).
func Table() ([]Proc, error) {
	cmd := exec.Command("ps", "-axo", "pid=,ppid=,stat=,lstart=,comm=")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	var procs []Proc
	for _, l := range strings.Split(string(out), "\n") {
		// pid ppid S Mon Dec 29 19:00:21 2026 /the/program with spaces
		f := strings.Fields(l)
		if len(f) < 9 || strings.HasPrefix(f[2], "Z") {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		start, err3 := time.ParseInLocation("Jan 2 15:04:05 2006", strings.Join(f[4:8], " "), time.Local)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		p := Proc{PID: pid, PPID: ppid, Start: start, Path: strings.Join(f[8:], " ")}
		if runtime.GOOS == "linux" { // there comm is cut to 15 characters
			if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
				p.Path = exe
			}
		}
		procs = append(procs, p)
	}
	if len(procs) == 0 {
		return nil, errors.New("ps lists no processes")
	}
	return procs, nil
}

// matches reports whether glob names the program at file.
func matches(glob, file string) bool {
	if !strings.Contains(glob, "/") {
		ok, _ := path.Match(glob, path.Base(file))
		return ok
	}
	var re strings.Builder
	re.WriteString("^")
	for _, r := range glob {
		switch r {
		case '*':
			re.WriteString(".*")
		case '?':
			re.WriteString(".")
		default:
			re.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	re.WriteString("$")
	ok, _ := regexp.MatchString(re.String(), file)
	return ok
}

// startSlack is how far two readings of one process's start may differ: the
// table gives whole seconds.
const startSlack = 2 * time.Second

func near(a, b time.Time) bool { d := a.Sub(b); return d <= startSlack && d >= -startSlack }

// alive reports whether h's process still runs. Without a table it asks the
// system whether the pid exists.
func (h Holder) alive(procs map[int]Proc) bool {
	if h.PID <= 0 {
		return true
	}
	if procs == nil {
		err := syscall.Kill(h.PID, 0)
		return err == nil || errors.Is(err, syscall.EPERM)
	}
	p, ok := procs[h.PID]
	return ok && (h.Start.IsZero() || near(p.Start, h.Start))
}

// others are the processes def names that no holder accounts for. A holder
// accounts for one process started since it got its slot: the oldest such.
func others(def Def, held []Holder, procs []Proc) []Other {
	var ps []Proc
	for _, p := range procs {
		for _, g := range def.Processes {
			if matches(g, p.Path) {
				ps = append(ps, p)
				break
			}
		}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Start.Before(ps[j].Start) })
	used := make([]bool, len(held))
	out := []Other{}
next:
	for _, p := range ps {
		for i, h := range held {
			// The table's start is cut to the second.
			if !used[i] && !p.Start.Before(h.Since.Truncate(time.Second)) {
				used[i] = true
				continue next
			}
		}
		out = append(out, Other{PID: p.PID, Start: p.Start, Name: path.Base(p.Path)})
	}
	return out
}

// view is resource name in st.
func (st *state) view(name string, def Def, slots int, procs []Proc, blind error) Status {
	s := Status{Name: name, Slots: slots, Held: []Holder{}, Waiting: []Holder{}, Others: []Other{}}
	for _, h := range st.Held {
		if h.Resource == name {
			s.Held = append(s.Held, h)
		}
	}
	for _, h := range st.Waiting {
		if h.Resource == name {
			s.Waiting = append(s.Waiting, h)
		}
	}
	if blind != nil {
		s.Blind = blind.Error()
	} else {
		s.Others = others(def, s.Held, procs)
	}
	return s
}

// update runs fn on the state under its lock, first dropping the holders
// and waiters that are gone, and writes it back if it changed.
func (p *Pool) update(fn func(st *state, procs []Proc, blind error) error) error {
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return err
	}
	// Before the lock, so that nobody waits for it.
	procs, blind := p.Procs()
	l, err := os.OpenFile(filepath.Join(p.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := syscall.Flock(int(l.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(l.Fd()), syscall.LOCK_UN)
	file := filepath.Join(p.Dir, "state.json")
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var st state
	if len(old) > 0 {
		if err := json.Unmarshal(old, &st); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	st.prune(procs, blind, p.Now())
	ferr := fn(&st, procs, blind)
	b, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	if string(b) != string(old) {
		tmp := file + ".new"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, file); err != nil {
			return err
		}
	}
	return ferr
}

func (st *state) prune(procs []Proc, blind error, now time.Time) {
	var byPID map[int]Proc
	if blind == nil {
		byPID = make(map[int]Proc, len(procs))
		for _, p := range procs {
			byPID[p.PID] = p
		}
	}
	keep := func(hs []Holder) []Holder {
		out := []Holder{}
		for _, h := range hs {
			// The table was read before the lock: a holder newer than it
			// is not in it yet, so the system is asked instead.
			gone := !h.alive(byPID) && !(h.PID > 0 && h.alive(nil) && now.Sub(h.Since) < 10*time.Second)
			if gone || (!h.Until.IsZero() && !now.Before(h.Until)) {
				continue
			}
			out = append(out, h)
		}
		return out
	}
	st.Held, st.Waiting = keep(st.Held), keep(st.Waiting)
}

// Status is resource name now.
func (p *Pool) Status(name string, def Def, slots int) (Status, error) {
	var s Status
	err := p.update(func(st *state, procs []Proc, blind error) error {
		s = st.view(name, def, slots, procs, blind)
		return nil
	})
	return s, err
}

// Try gives h a slot if one is free and nobody waits ahead of it. If not,
// and queue is set, h waits from now on (or keeps its place). The status is
// as it was found, with h in it once it holds a slot.
func (p *Pool) Try(def Def, slots int, h Holder, queue bool) (bool, Status, error) {
	var s Status
	got := false
	err := p.update(func(st *state, procs []Proc, blind error) error {
		s = st.view(h.Resource, def, slots, procs, blind)
		ahead, waits := 0, false
		for _, w := range s.Waiting {
			if w.ID == h.ID {
				waits = true
				break
			}
			ahead++
		}
		if s.Free() > ahead {
			h.Since = p.Now()
			st.Held = append(st.Held, h)
			st.Waiting = without(st.Waiting, h.ID)
			got = true
			s = st.view(h.Resource, def, slots, procs, blind)
			return nil
		}
		if queue && !waits {
			h.Since = p.Now()
			st.Waiting = append(st.Waiting, h)
			s = st.view(h.Resource, def, slots, procs, blind)
		}
		return nil
	})
	return got, s, err
}

// Renew moves the end of the slot a session took, and says whether it holds
// one.
func (p *Pool) Renew(name, session string, until time.Time, reason string) (bool, error) {
	ok := false
	err := p.update(func(st *state, _ []Proc, _ error) error {
		for i, h := range st.Held {
			if h.Resource == name && h.Session == session && !h.Until.IsZero() {
				st.Held[i].Until, st.Held[i].Reason, ok = until, reason, true
			}
		}
		return nil
	})
	return ok, err
}

// Give makes the slot id live with another process (0: none), until a time.
func (p *Pool) Give(id string, pid int, start, until time.Time) error {
	return p.update(func(st *state, _ []Proc, _ error) error {
		for i, h := range st.Held {
			if h.ID == id {
				st.Held[i].PID, st.Held[i].Start, st.Held[i].Until = pid, start, until
			}
		}
		return nil
	})
}

// Drop frees the slot, or gives up the place, with this id.
func (p *Pool) Drop(id string) error {
	return p.update(func(st *state, _ []Proc, _ error) error {
		st.Held, st.Waiting = without(st.Held, id), without(st.Waiting, id)
		return nil
	})
}

// Release frees what a session took of a resource, and says whether it held
// any.
func (p *Pool) Release(name, session string) (bool, error) {
	ok := false
	err := p.update(func(st *state, _ []Proc, _ error) error {
		keep := []Holder{}
		for _, h := range st.Held {
			if h.Resource == name && h.Session == session && !h.Until.IsZero() {
				ok = true
				continue
			}
			keep = append(keep, h)
		}
		st.Held = keep
		return nil
	})
	return ok, err
}

func without(hs []Holder, id string) []Holder {
	out := []Holder{}
	for _, h := range hs {
		if h.ID != id {
			out = append(out, h)
		}
	}
	return out
}
