package desk

import (
	"regexp"
	"strings"
)

// Markdown in a choice's label and detail (ChoiceQ.Markdown). The dashboard
// renders it (web/app/src/lib/md.js); here a label becomes the text an answer
// quotes, and a marker that would show as written is found before filing.

var (
	mdImage  = regexp.MustCompile(`!\[([^\]]*)\]\([^)\s]*\)`)
	mdLink   = regexp.MustCompile(`\[([^\]]+)\]\([^)\s]*\)`)
	mdCut    = regexp.MustCompile(`(?s)~~(\S|\S.*?\S)~~`)
	mdStrong = regexp.MustCompile(`(?s)\*\*(\S|\S.*?\S)\*\*`)
	mdUStr   = regexp.MustCompile(`(?s)(^|[^\pL\pN_])__(\S|\S.*?\S)__($|[^\pL\pN_])`)
	mdEm     = regexp.MustCompile(`(?s)\*([^\s*]|[^\s*][^*]*[^\s*])\*`)
	mdUEm    = regexp.MustCompile(`(?s)(^|[^\pL\pN_])_([^\s_]|[^\s_][^_]*[^\s_])_($|[^\pL\pN_])`)
	spaces   = regexp.MustCompile(`[ \t]{2,}`)
	spacePt  = regexp.MustCompile(`[ \t]+([,.;:!?])`)
	paraEnd  = regexp.MustCompile(`\n[ \t]*\n`)
)

// maskBase is where masked runes start, in a private-use plane.
const maskBase = 0xF0000

// maskLiteral replaces code (spans and fences) and escaped punctuation, where
// a marker is only text, each by one private rune; restore puts them back.
func maskLiteral(s string) (masked string, restore func(string) string) {
	var b strings.Builder
	var kept []string
	keep := func(t string) {
		b.WriteRune(rune(maskBase + len(kept)))
		kept = append(kept, t)
	}
	ticks := func(i int) int {
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		return n
	}
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", s[i+1]) >= 0 {
			keep(s[i+1 : i+2])
			i += 2
			continue
		}
		if n := ticks(i); n > 0 {
			end := -1
			for j := i + n; j < len(s); {
				if m := ticks(j); m == n {
					end = j + m
					break
				} else {
					j += max(m, 1)
				}
			}
			if end < 0 { // no closing run: the backticks are text
				end = i + n
			}
			keep(s[i:end])
			i = end
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String(), func(t string) string {
		for i, k := range kept {
			t = strings.ReplaceAll(t, string(rune(maskBase+i)), k)
		}
		return t
	}
}

// unmark drops emphasis and link markup, keeping the text.
func unmark(s string) string {
	s = mdImage.ReplaceAllString(s, "$1")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdStrong.ReplaceAllString(s, "$1")
	s = mdUStr.ReplaceAllString(s, "$1$2$3")
	s = mdEm.ReplaceAllString(s, "$1")
	return mdUEm.ReplaceAllString(s, "$1$2$3")
}

// plainLabel is a Markdown label as it reads with its edits made: struck
// text gone, additions and emphasis as plain words, code as written. A label
// that is all struck keeps its words.
func plainLabel(label string) string {
	s, restore := maskLiteral(label)
	tidy := func(t string) string {
		return strings.TrimSpace(spaces.ReplaceAllString(unmark(t), " "))
	}
	out := s
	if cut := mdCut.ReplaceAllString(s, ""); cut != s {
		out = spacePt.ReplaceAllString(cut, "$1")
	}
	if out = tidy(out); out == "" {
		out = tidy(mdCut.ReplaceAllString(s, "$1"))
	}
	return restore(out)
}

// strayMark returns a ~~ or ** in text that pairs with nothing in its
// paragraph, "" when every one does.
func strayMark(text string) string {
	s, _ := maskLiteral(text)
	for _, p := range paraEnd.Split(s, -1) {
		p = mdCut.ReplaceAllString(p, "$1")
		if strings.Contains(p, "~~") {
			return "~~"
		}
		if strings.Contains(mdStrong.ReplaceAllString(p, "$1"), "**") {
			return "**"
		}
	}
	return ""
}
