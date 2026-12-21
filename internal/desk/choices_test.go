package desk

import "testing"

func TestChoicesInline(t *testing.T) {
	c := Choices{Questions: []ChoiceQ{{Text: "Where in the message?"}, {Text: "Where in a thread?\nMore lines."}}}
	body := "Intro.\n[[choice 1]]\n```\n[[choice 2]]\n```\n  [[Choice 2]]  \n[[choice 2]]\n[[choice 9]]\nsee [[choice 1]] inline"
	want := "Intro.\n→ Question 1: Where in the message?\n```\n[[choice 2]]\n```\n→ Question 2: Where in a thread?\n[[choice 2]]\n[[choice 9]]\nsee [[choice 1]] inline"
	if got := c.Inline(body); got != want {
		t.Errorf("Inline:\n%s\nwant:\n%s", got, want)
	}
	if got := c.Inline("No markers."); got != "No markers." {
		t.Errorf("no markers: %q", got)
	}
}

func TestPlainLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Keep ~~five~~ **six** seeds":       "Keep six seeds",
		"Drop it~~, for now~~.":             "Drop it.",
		"Cut ~~this~~, then *stop*":         "Cut, then stop",
		"Add a comma**,** here":             "Add a comma, here",
		"~~Delete everything~~":             "Delete everything",
		"Use `a_*_~~b~~.py` and snake_case": "Use `a_*_~~b~~.py` and snake_case",
		`5 \* 3 \~~ x`:                      "5 * 3 ~~ x",
		"See [the table](https://e.org/x)":  "See the table",
		"***Both*** and __this__":           "Both and this",
	} {
		if got := plainLabel(in); got != want {
			t.Errorf("plainLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStrayMark(t *testing.T) {
	for in, want := range map[string]string{
		"~~old~~ **new**, `x ~~ y ** z`\n\n**more**": "",
		"~~old ~~**new**":            "~~",
		"~~one\n\ntwo~~":             "~~",
		"a **b":                      "**",
		"```\n2 ** 3\n```\n~~cut~~.": "",
		"~~a **b** c~~ **d ~~e~~**":  "",
	} {
		if got := strayMark(in); got != want {
			t.Errorf("strayMark(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseChoicesMarkdown(t *testing.T) {
	const opts = `"options": ["Keep *.py", {"label": "Say ~~five~~ **six**", "detail": " We ran ~~five~~ **six** seeds. "}], "recommended": "Say six"`
	c, err := ParseChoices([]byte(`{"markdown": true, "questions": [{"text": "One?", ` + opts + `}]}`))
	if err != nil {
		t.Fatal(err)
	}
	q := c.Questions[0]
	if c.Markdown || !q.Markdown || q.Options[0].Plain != "" || q.Options[1].Plain != "Say six" || q.Options[1].Detail != "We ran ~~five~~ **six** seeds." {
		t.Errorf("set: %+v", c)
	}
	if rec, ok := c.Recommendations(); !ok || rec != "1. B: Say six" {
		t.Errorf("recommendations: %q %v", rec, ok)
	}
	// Without it, everything is literal, stray markers included.
	c, err = ParseChoices([]byte(`{"questions": [{"text": "One?", "options": ["x ** y", "~~a~~"]}]}`))
	if err != nil || c.Questions[0].Options[1].Plain != "" || c.Questions[0].Options[1].Name() != "~~a~~" {
		t.Errorf("literal: %+v, %v", c, err)
	}
	if _, err = ParseChoices([]byte(`{"questions": [{"text": "One?", "markdown": true, "options": ["x", {"label": "y", "detail": "~~a ~~b"}]}]}`)); err == nil {
		t.Error("a stray ~~ was accepted")
	}
}
