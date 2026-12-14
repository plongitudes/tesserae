package cli

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Principle 2 of display.md, "One text": plain output is styled output minus
// the escape sequences, on stdout and on stderr. Loop 3's read-through
// (tess-f82) checked this by hand over every command; this test keeps it
// true. It also keeps the attribute budget: bold (headings only), faint, and
// the colours the roles name, nothing else, and no bold on a line that is
// not a heading.
func TestPlainIsStyledMinusTheEscapes(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 1)
	epic := newID(t, "Auth overhaul", "-t", "epic", "-p", "1")
	at(t, 2)
	r1 := newID(t, "Add token refresh", "--parent", epic, "-l", "auth", "-l", "ui", "-a", "alice")
	at(t, 3)
	r2 := newID(t, "Rotate signing keys", "--parent", epic, "-t", "bug", "-p", "2")
	at(t, 4)
	top := newID(t, "Fix README typo", "-p", "0", "-t", "chore")
	tess(t, "link", r2, "blocks", top)
	tess(t, "update", r1, "-d", "Body text", "--notes", "A note", "--owner", "bob")
	tess(t, "status", r1, "held", "-r", "waiting on legal")
	tess(t, "update", r1, "--title", "Add token refresh and rotation")
	tess(t, "status", r2, "in-progress")

	commands := [][]string{
		{"list"}, {"list", "--all"}, {"list", "--tree"}, {"list", "--blocked"},
		{"ready"}, {"ready", "--tree"},
		{"show", r1}, {"show", epic, "--tree"}, {"show", r1, "--history"}, {"show", r1, epic},
		{"show", top, "--tree"},
		{"doctor"},
		// A command that changes state must change nothing the second time:
		// update to the same value names the issue both times, status would not.
		{"update", r2, "-p", "3"},
		{"show", "nope"},
		{"list", "--bogus"},
		{"ready", "-n", "0"},
	}
	sgr := regexp.MustCompile(`\x1b\[([0-9;]*)m`)
	allowed := []string{"", "0", "1", "2", "31", "32", "33", "34", "35", "36"} // "" is the bare reset, ESC [ m
	for _, args := range commands {
		styled := tess(t, append(slices.Clone(args), "--color=always")...)
		plain := tess(t, append(slices.Clone(args), "--color=never")...)
		name := strings.Join(args, " ")
		if styled.code != plain.code {
			t.Errorf("%s: exit %d styled, %d plain", name, styled.code, plain.code)
		}
		for stream, pair := range map[string][2]string{"stdout": {styled.stdout, plain.stdout}, "stderr": {styled.stderr, plain.stderr}} {
			if got := ansi.Strip(pair[0]); got != pair[1] {
				t.Errorf("%s: %s styled minus escapes differs from plain\nstyled: %q\nplain:  %q", name, stream, got, pair[1])
			}
			if strings.Contains(pair[1], "\x1b") {
				t.Errorf("%s: %s has an escape under --color=never: %q", name, stream, pair[1])
			}
			for _, line := range strings.Split(pair[0], "\n") {
				for _, m := range sgr.FindAllStringSubmatch(line, -1) {
					for _, code := range strings.Split(m[1], ";") {
						if !slices.Contains(allowed, code) {
							t.Errorf("%s: %s uses SGR %s, outside the roles' budget: %q", name, stream, code, line)
						}
						// Bold is the heading role's alone: a heading is a
						// word on a line of its own.
						if code == "1" && strings.ContainsAny(strings.TrimSpace(ansi.Strip(line)), " ") {
							t.Errorf("%s: %s bold outside a heading: %q", name, stream, line)
						}
					}
				}
			}
		}
	}
}
