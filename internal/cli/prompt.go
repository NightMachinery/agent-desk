package cli

// `agent-desk prompt` prints a prompt another program sends. agent-quotas
// resumes the agents it paused, and asks here what to tell them (its
// setting paseo.desk_command), so the wording and the user's own copy of
// resume-agent.md stay the desk's.

import (
	"fmt"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/ident"
	"github.com/NightMachinery/agent-desk/internal/keeper"
	"github.com/NightMachinery/agent-desk/internal/prompts"
)

// cmdPrompt is `agent-desk prompt resume <paseo-id> --why user|reserve
// --since TIME [--detail TEXT] [--because TEXT]`.
func (a *App) cmdPrompt(args []string) error {
	const usage = "prompt resume <paseo-id> --why user|reserve --since TIME [--detail TEXT] [--because TEXT]"
	if len(args) == 0 || args[0] != "resume" {
		return usagef(usage)
	}
	o, err := parse(args[1:], nil, []string{"why", "since", "detail", "because"}, 1, 1)
	if err != nil {
		return err
	}
	since, err := time.Parse(time.RFC3339, o.vals["since"])
	why := o.vals["why"]
	if err != nil || why != keeper.PausedByUser && why != keeper.PausedByReserve {
		return usagef(usage)
	}
	text, err := a.pausedPrompt(o.pos[0], why, since, o.vals["detail"], o.vals["because"])
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Stdout, strings.TrimSpace(text))
	return nil
}

// pausedPrompt tells an agent paused since then to carry on. detail is the
// reserve's reason; because what ended the pause, "" when someone did.
func (a *App) pausedPrompt(id, why string, since time.Time, detail, because string) (string, error) {
	var rec ident.PaseoAgent
	for _, r := range ident.PaseoRecords(a.paseoHome()) {
		if r.ID == id {
			rec = r
		}
	}
	data := quotaPromptData{ID: id, Title: rec.Title, Cwd: rec.Cwd, Parent: rec.Parent(), Nodes: []promptNode{}}
	if data.Title == "" {
		data.Title = "untitled"
	}
	if why == keeper.PausedByReserve {
		data.Reserve = detail
		if detail == "" {
			data.Reserve = "no reason recorded"
		}
		data.Auto = because != ""
	} else {
		data.Paused, data.Ended = since.Local().Format("Mon 2 Jan 15:04"), because
	}
	data.Recheck = data.Parent != "" && a.Now().Sub(since) > rotationResumeWithin
	return prompts.Render(a.promptsDir(), "resume-agent.md", data)
}
