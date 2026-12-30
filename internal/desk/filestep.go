package desk

import (
	"encoding/json"

	"github.com/NightMachinery/agent-desk/internal/store"
)

// File steps: a configured command ([[on_file]]) runs on a file an agent
// files, such as an app package, and says what came of it. Each word is a
// filestep event whose ref is the item: one when it has to wait for its turn,
// one when the command starts, one when it ends.

// FileStep states.
const (
	StepWaiting = "waiting" // for its turn; it is tried again
	StepRunning = "running"
	StepOK      = "ok"
	StepBusy    = "busy" // it never got its turn
	StepFailed  = "failed"
)

// FileStep is what one step last said about one file.
type FileStep struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Text   string `json:"text"`
	SHA256 string `json:"sha256"`
	TS     string `json:"ts"`
	Host   string `json:"host"`
}

func (d *Desk) addFileStep(e store.Event) {
	var s FileStep
	if json.Unmarshal(e.Meta, &s) != nil || s.Name == "" || e.Ref == "" {
		return
	}
	s.TS, s.Host = e.TS, e.Host
	if d.fileSteps == nil {
		d.fileSteps = map[string][]FileStep{}
	}
	for i, old := range d.fileSteps[e.Ref] {
		if old.Name == s.Name && old.SHA256 == s.SHA256 {
			d.fileSteps[e.Ref][i] = s
			return
		}
	}
	d.fileSteps[e.Ref] = append(d.fileSteps[e.Ref], s)
}

// FileSteps are what each step last said about the file sha of item id.
func (d *Desk) FileSteps(id, sha string) []FileStep {
	var out []FileStep
	for _, s := range d.fileSteps[id] {
		if s.SHA256 == sha {
			out = append(out, s)
		}
	}
	return out
}

// UnfinishedFileSteps are the steps under way or waiting, by item.
func (d *Desk) UnfinishedFileSteps() map[string][]FileStep {
	out := map[string][]FileStep{}
	for id, steps := range d.fileSteps {
		for _, s := range steps {
			if s.State == StepRunning || s.State == StepWaiting {
				out[id] = append(out[id], s)
			}
		}
	}
	return out
}
