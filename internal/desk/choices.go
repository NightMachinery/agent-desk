package desk

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/NightMachinery/agent-desk/internal/store"
)

// Choices are the multiple-choice questions a question carries (ask
// --choices FILE). The user picks options in each, may add a note to a pick,
// or writes their own answer instead; the answer is delivered as text, so
// any agent can read it.
type Choices struct {
	Questions []ChoiceQ `json:"questions"`
	// Markdown in a choices file marks every question; ParseChoices moves it
	// onto them, so a stored set has it on questions only.
	Markdown bool `json:"markdown,omitempty"`
}

// ChoiceQ is one question of a set.
type ChoiceQ struct {
	Text        string   `json:"text"`
	Options     []Option `json:"options"`
	Recommended string   `json:"recommended,omitempty"` // an option's key
	Multi       bool     `json:"multi,omitempty"`       // several options may be picked
	// Markdown renders the options' labels and details as Markdown, so an
	// edit reads in place: ~~cut~~ **added**. Without it they are literal
	// text, which keeps paths and globs as written.
	Markdown bool `json:"markdown,omitempty"`
}

// Option is one choice. Key is what the answer names it by (A, B, ...).
// Plain is a Markdown label as the answer writes it (plainLabel), set only
// where it differs from Label.
type Option struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Plain  string `json:"plain,omitempty"`
}

// Name is the label as an answer writes it.
func (o Option) Name() string {
	if o.Plain != "" {
		return o.Plain
	}
	return o.Label
}

// UnmarshalJSON takes an option as an object or as a bare label.
func (o *Option) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*o = Option{Label: s}
		return nil
	}
	type plain Option
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*o = Option(p)
	return nil
}

// Limits on a set of choices.
const (
	MaxChoiceQuestions = 30
	MaxChoiceOptions   = 12
	maxChoiceText      = 4000
	maxOptionText      = 12000 // label and detail: a diff holds both versions
)

// ParseChoices reads and checks a set, giving each option without a key the
// next letter, and accepting a recommendation by key or by label.
func ParseChoices(b []byte) (Choices, error) {
	var c Choices
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("choices: %w; the form is "+
			`{"questions": [{"text": "...", "options": ["...", {"key": "B", "label": "...", "detail": "..."}], "recommended": "B", "multi": false, "markdown": false}]}`, err)
	}
	if len(c.Questions) == 0 || len(c.Questions) > MaxChoiceQuestions {
		return c, fmt.Errorf("choices: give 1 to %d questions, not %d", MaxChoiceQuestions, len(c.Questions))
	}
	for i := range c.Questions {
		q := &c.Questions[i]
		q.Markdown = q.Markdown || c.Markdown
		q.Text = strings.TrimSpace(q.Text)
		if q.Text == "" || len(q.Text) > maxChoiceText {
			return c, fmt.Errorf("choices: question %d needs a text of at most %d bytes", i+1, maxChoiceText)
		}
		if len(q.Options) < 2 || len(q.Options) > MaxChoiceOptions {
			return c, fmt.Errorf("choices: question %d needs 2 to %d options", i+1, MaxChoiceOptions)
		}
		seen := map[string]bool{}
		for j := range q.Options {
			o := &q.Options[j]
			o.Label, o.Key = strings.TrimSpace(o.Label), strings.TrimSpace(o.Key)
			if o.Label == "" {
				return c, fmt.Errorf("choices: question %d, option %d needs a label", i+1, j+1)
			}
			if n := len(o.Label) + len(o.Detail); n > maxOptionText {
				return c, fmt.Errorf("choices: question %d, option %d is %d bytes; its label and detail may take %d", i+1, j+1, n, maxOptionText)
			}
			o.Plain = ""
			if q.Markdown {
				o.Detail = strings.TrimSpace(o.Detail)
				for _, t := range []string{o.Label, o.Detail} {
					if m := strayMark(t); m != "" {
						return c, fmt.Errorf("choices: question %d, option %d: a %s marks nothing and would show as written; "+
							"put the pair right against its text (~~cut~~ **added**, no space inside), both in one paragraph, "+
							"and write a literal one in `code`", i+1, j+1, m)
					}
				}
				if p := plainLabel(o.Label); p != o.Label {
					o.Plain = p
				}
			}
			if o.Key == "" {
				o.Key = string(rune('A' + j))
			}
			if seen[strings.ToLower(o.Key)] || strings.EqualFold(o.Key, "other") {
				return c, fmt.Errorf("choices: question %d: option key %q is repeated or reserved", i+1, o.Key)
			}
			seen[strings.ToLower(o.Key)] = true
		}
		if r := strings.TrimSpace(q.Recommended); r != "" {
			q.Recommended = ""
			for _, o := range q.Options {
				if strings.EqualFold(o.Key, r) || strings.EqualFold(o.Label, r) || strings.EqualFold(o.Name(), r) {
					q.Recommended = o.Key
				}
			}
			if q.Recommended == "" {
				return c, fmt.Errorf("choices: question %d recommends %q, which is not one of its options", i+1, r)
			}
		}
	}
	c.Markdown = false
	return c, nil
}

// ChoicesOf returns the set an event carries, if any.
func ChoicesOf(e store.Event) (Choices, bool) {
	var m struct {
		Choices *Choices `json:"choices"`
	}
	if json.Unmarshal(e.Meta, &m) != nil || m.Choices == nil || len(m.Choices.Questions) == 0 {
		return Choices{}, false
	}
	return *m.Choices, true
}

// A line "[[choice N]]" in a question's body places question N there on the
// dashboard, beside its context (web/app/src/lib/choicemarks.js reads them
// the same way). Inside a code fence, naming no question or one already
// placed, it is text.
var (
	choiceMark  = regexp.MustCompile(`(?i)^[ \t]*\[\[choice[ \t]+(\d+)\]\][ \t]*$`)
	choiceFence = regexp.MustCompile("^[ \t]*(```|~~~)")
)

// Inline is body with each marker as a line naming its question, for a
// terminal or an org file, where the options are listed after the body.
func (c Choices) Inline(body string) string {
	lines := strings.Split(body, "\n")
	placed := map[int]bool{}
	fence := ""
	for i, line := range lines {
		if f := choiceFence.FindStringSubmatch(line); f != nil {
			switch {
			case fence == "":
				fence = f[1]
			case fence == f[1]:
				fence = ""
			}
			continue
		}
		m := choiceMark.FindStringSubmatch(line)
		if fence != "" || m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if n < 1 || n > len(c.Questions) || placed[n] {
			continue
		}
		placed[n] = true
		lines[i] = fmt.Sprintf("→ Question %d: %s", n, strings.SplitN(c.Questions[n-1].Text, "\n", 2)[0])
	}
	return strings.Join(lines, "\n")
}

// BodyText is an event's body as a terminal or an org file shows it: a
// question's choice markers name their questions.
func BodyText(e store.Event) string {
	if c, ok := ChoicesOf(e); ok {
		return c.Inline(e.Body)
	}
	return e.Body
}

// Text lists the set for a terminal or an org file.
func (c Choices) Text() string {
	var b strings.Builder
	for i, q := range c.Questions {
		if i > 0 {
			b.WriteString("\n")
		}
		pick := "one"
		if q.Multi {
			pick = "any"
		}
		if strings.Contains(q.Text, "\n") {
			fmt.Fprintf(&b, "%d. %s\n   (pick %s, or Other)\n", i+1, q.Text, pick)
		} else {
			fmt.Fprintf(&b, "%d. %s  (pick %s, or Other)\n", i+1, q.Text, pick)
		}
		for _, o := range q.Options {
			rec := ""
			if o.Key == q.Recommended {
				rec = "  (recommended)"
			}
			fmt.Fprintf(&b, "   %s. %s%s\n", o.Key, o.Label, rec)
			if o.Detail != "" {
				fmt.Fprintf(&b, "      %s\n", strings.ReplaceAll(strings.TrimSpace(o.Detail), "\n", "\n      "))
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// Recommendations is the answer that takes every recommended option, and
// whether every question has one.
func (c Choices) Recommendations() (string, bool) {
	var lines []string
	for i, q := range c.Questions {
		if q.Recommended == "" {
			return "", false
		}
		for _, o := range q.Options {
			if o.Key == q.Recommended {
				lines = append(lines, fmt.Sprintf("%d. %s: %s", i+1, o.Key, o.Name()))
			}
		}
	}
	return strings.Join(lines, "\n"), true
}
