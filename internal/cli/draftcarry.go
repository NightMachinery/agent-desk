package cli

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/NightMachinery/agent-desk/internal/desk"
	"github.com/NightMachinery/agent-desk/internal/store"
)

// A question a newer one of the same key replaces (ask --key, --replaces)
// takes no answer, so what the user had typed into it, often moments
// before the agent filed the newer one, moves there: its picks and notes
// (matched question by question), its answer box and its message box. It
// moves only into empty boxes, so nothing the user typed into the newer
// question is overwritten. A draft that moved whole leaves the old
// question; one that moved in part (a pick whose option the newer question
// lacks, a note on a question it dropped) stays there, frozen
// (web/app/src/components/FrozenDraft.svelte), marked as moved to that
// question so it does not move again once the user empties the box.

// carryDevice marks the drafts the desk moved, in place of a browser's id;
// on a draft that stayed, it is followed by ">" and where it went.
const carryDevice = "desk:carried"

// carryDrafts moves the drafts of replaced, unanswered questions into the
// questions that replaced them.
func (s *server) carryDrafts(d *desk.Desk) {
	st, err := s.a.store()
	if err != nil {
		return
	}
	ids, err := st.DraftItems()
	if err != nil {
		return
	}
	for _, id := range ids {
		e, ok := d.ByDisplay(id)
		if !ok || e.Kind != "ask" {
			continue
		}
		to := newestReplacement(d, e)
		if to.ID == "" {
			continue
		}
		if moved, err := carryQuestionDrafts(st, d, e, to, s.a.Now()); err != nil {
			fmt.Fprintf(s.logger, "agent-desk: moving the draft of %s to %s: %v\n", id, d.Display(to.ID), err)
		} else if len(moved) > 0 {
			fmt.Fprintf(s.logger, "agent-desk: moved the draft of %s to %s (%s)\n", id, d.Display(to.ID), strings.Join(moved, ", "))
		}
	}
}

// newestReplacement is the unanswered question that replaced e, following
// a chain of replacements, or the zero event.
func newestReplacement(d *desk.Desk, e store.Event) store.Event {
	cur := e
	for range 50 {
		by := d.SupersededBy(cur)
		if by == "" {
			break
		}
		cur = d.ByID[by]
	}
	if cur.ID == e.ID || cur.Kind != "ask" || d.AnswerID(cur.ID) != "" || d.SupersededBy(cur) != "" {
		return store.Event{}
	}
	return cur
}

// carryQuestionDrafts moves from's drafts into to's empty boxes and
// returns the boxes moved.
func carryQuestionDrafts(st *store.Store, d *desk.Desk, from, to store.Event, now time.Time) ([]string, error) {
	fromID, toID := d.Display(from.ID), d.Display(to.ID)
	var moved []string
	for _, box := range []string{"answer:", "reply:", "choices:"} {
		src, err := st.Draft(box + fromID)
		if err != nil {
			return moved, err
		}
		if string(src.Value) == "null" {
			continue
		}
		dst, err := st.Draft(box + toID)
		if err != nil {
			return moved, err
		}
		if string(dst.Value) != "null" || src.Device == carryDevice+">"+toID {
			continue // a draft of its own there, or this one went there already
		}
		val, whole := src.Value, true
		if box == "choices:" {
			val, whole = carryChoices(src.Value, from, to)
			if val == nil {
				continue
			}
		}
		if _, err := st.PutDraft(box+toID, val, carryDevice, now); err != nil {
			return moved, err
		}
		var keep json.RawMessage // whole: drop it
		if !whole {
			keep = src.Value
		}
		if _, err := st.PutDraft(box+fromID, keep, carryDevice+">"+toID, now); err != nil {
			return moved, err
		}
		moved = append(moved, strings.TrimSuffix(box, ":"))
	}
	return moved, nil
}

// carryChoices maps picks and notes made on from's questions onto to's:
// a question by its text, else by its place when both have as many; a pick
// by its option's label. whole says everything found a place. nil: none
// did.
func carryChoices(raw json.RawMessage, from, to store.Event) (json.RawMessage, bool) {
	fc, ok1 := desk.ChoicesOf(from)
	tc, ok2 := desk.ChoicesOf(to)
	var ans []map[string]any
	if !ok1 || !ok2 || json.Unmarshal(raw, &ans) != nil || len(ans) != len(fc.Questions) {
		return nil, false
	}
	norm := func(t string) string { return strings.Join(strings.Fields(strings.ToLower(t)), " ") }
	out := make([]map[string]any, len(tc.Questions))
	for j := range out {
		out[j] = map[string]any{"picked": []string{}, "text": ""}
	}
	used := map[int]bool{}
	target := func(i int) int {
		for j, q := range tc.Questions {
			if !used[j] && norm(q.Text) == norm(fc.Questions[i].Text) {
				return j
			}
		}
		if len(fc.Questions) == len(tc.Questions) && !used[i] {
			return i
		}
		return -1
	}
	whole, some := true, false
	for i, a := range ans {
		text, _ := a["text"].(string)
		var picked []string
		if ps, ok := a["picked"].([]any); ok {
			for _, p := range ps {
				if k, ok := p.(string); ok {
					picked = append(picked, k)
				}
			}
		}
		if strings.TrimSpace(text) == "" && len(picked) == 0 {
			continue
		}
		j := target(i)
		if j < 0 {
			whole = false
			continue
		}
		used[j] = true
		var keys []string
		for _, k := range picked {
			label := ""
			for _, o := range fc.Questions[i].Options {
				if o.Key == k {
					label = o.Label
				}
			}
			found := ""
			for _, o := range tc.Questions[j].Options {
				if label != "" && norm(o.Label) == norm(label) {
					found = o.Key
				}
			}
			if found == "" {
				whole = false
				continue
			}
			keys = append(keys, found)
		}
		if !tc.Questions[j].Multi && len(keys) > 1 {
			keys, whole = keys[:1], false
		}
		if keys == nil {
			keys = []string{}
		}
		out[j] = map[string]any{"picked": keys, "text": text}
		some = true
	}
	if !some {
		return nil, false
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, false
	}
	return b, whole
}
