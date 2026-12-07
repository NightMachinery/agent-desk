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
