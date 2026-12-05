package cli

import (
	"errors"
	"slices"
	"strings"
)

// errHelp says the arguments asked for help with --help. Run answers it with
// the command's part of usage instead of an error.
var errHelp = errors.New("help requested")

// usageFor is the part of usage about one command: its entries, and the
// indented notes that name it. A command without an entry gets all of usage.
func usageFor(cmd string) string {
	type block struct {
		lines []string
		entry bool
	}
	var blocks []*block
	var cur *block
	for _, line := range strings.Split(usage, "\n") {
		indent := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case strings.HasPrefix(line, usageEntry):
			cur = &block{entry: true}
			blocks = append(blocks, cur)
		case indent == 6 && (cur == nil || cur.entry):
			cur = &block{}
			blocks = append(blocks, cur)
		case indent < 6: // a heading or a blank line
			cur = nil
		}
		if cur != nil {
			cur.lines = append(cur.lines, line)
		}
	}
	var out []string
	found := false
	for _, b := range blocks {
		if b.entry {
			if !slices.Contains(entryCommands(b.lines[0]), cmd) {
				continue
			}
			found = true
		} else if !namesCommand(strings.Join(b.lines, "\n"), cmd) {
			continue
		}
		out = append(out, b.lines...)
	}
	if !found {
		return usage
	}
	return strings.Join(out, "\n") + "\n\nEvery command: agent-desk help\n"
}

// usageEntry starts each line of usage that introduces a command.
const usageEntry = "  agent-desk "

// entryCommands lists the commands a usage entry's first line is about: the
// word after "agent-desk", and the one after each "|" outside brackets
// ("agent-desk pin <id>... | unpin <id>...").
func entryCommands(line string) []string {
	var names []string
	depth, next := 0, true
	for _, w := range strings.Fields(strings.TrimPrefix(line, usageEntry)) {
		if next {
			names = append(names, w)
			next = false
		}
		if w == "|" && depth == 0 {
			next = true
		}
		depth += strings.Count(w, "[") - strings.Count(w, "]")
	}
	return names
}

// namesCommand reports whether text has cmd as a word of its own, so "set"
// is not found in "sets" or "--on-answer" taken for "answer".
func namesCommand(text, cmd string) bool {
	part := func(b byte) bool {
		return b == '-' || b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}
	for from := 0; ; {
		i := strings.Index(text[from:], cmd)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(cmd)
		if (i == 0 || !part(text[i-1])) && (end == len(text) || !part(text[end])) {
			return true
		}
		from = i + 1
	}
}
