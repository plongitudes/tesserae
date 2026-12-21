package cli

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The long form of docs/design/display.md, "Forms", in the exact plain shape
// of acceptance/README.md, "The long form".

func TestPlainShowIsTheLongForm(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 1)
	epic := newID(t, "Auth overhaul", "-t", "epic", "-p", "1")
	at(t, 2)
	gate := newID(t, "Gate")
	at(t, 3)
	id := newID(t, "Add token refresh", "--parent", epic, "-b", gate, "-p", "1", "-l", "auth", "-l", "ui", "-a", "alice",
		"-d", "Body text\n\nsecond paragraph", "--notes", "A note")
	at(t, 4)
	ok[object](t, "comment", id, "Looks good\nto me")

	wantPlain(t, tess(t, "show", id),
		"◷ "+id+"  P1  task",
		"Add token refresh",
		"",
		"status      waiting",
		"parent      ◷ "+epic,
		"assignee    alice",
		"labels      auth, ui",
		"blocked by  ○ "+gate,
		"created     2026-01-01T00:00:13Z by tester",
		"updated     2026-01-01T00:00:13Z",
		"",
		"Description",
		"  Body text",
		"",
		"  second paragraph",
		"",
		"Notes",
		"  A note",
		"",
		"Comments",
		"  2026-01-01T00:00:14Z tester:",
		"    Looks good",
		"    to me",
	)
}

func TestPlainShowOfAnIssueWithNothingSetIsTheHeadlineTheTitleAndTheDates(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 1)
	id := newID(t, "Bare")
	wantPlain(t, tess(t, "show", id),
		"○ "+id+"  P2  task",
		"Bare",
		"",
		"status   ready",
		"created  2026-01-01T00:00:11Z by tester",
		"updated  2026-01-01T00:00:11Z",
	)
}

func TestPlainShowPutsAHoldsReasonInTheHeadline(t *testing.T) {
	inInitialisedRepo(t)
	id := newID(t, "Stuck")
	ok[object](t, "status", id, "held", "-r", "waiting on legal")
	r := tess(t, "show", id)
	if !strings.HasPrefix(r.stdout, "⊝ "+id+"  P2  task  held: waiting on legal\nStuck\n") {
		t.Errorf("show of a held issue:\n%s", r.stdout)
	}
}

// The children are a field of short references and, as medium rows, the
// Tree, with or without --tree.
func TestPlainShowOfAParentEndsInATreeOfItsChildren(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 1)
	epic := newID(t, "Auth overhaul", "-t", "epic")
	at(t, 2)
	first := newID(t, "Add token refresh", "--parent", epic, "-p", "1", "-l", "auth")
	at(t, 3)
	second := newID(t, "Rotate signing keys", "--parent", epic, "-t", "bug")
	at(t, 4)
	newID(t, "Under the first", "--parent", first)

	wantPlain(t, tess(t, "show", epic),
		"◷ "+epic+"  P2  epic",
		"Auth overhaul",
		"",
		"status    waiting",
		"children  ◷ "+first+", ○ "+second,
		"created   2026-01-01T00:00:11Z by tester",
		"updated   2026-01-01T00:00:11Z",
		"",
		"Tree",
		"  ◷ "+first+"  P1  task  Add token refresh    auth",
		"  ○ "+second+"  P2  bug   Rotate signing keys",
	)
}

func TestPlainShowOfSeveralIssuesIsTheirLongFormsABlankLineApart(t *testing.T) {
	inInitialisedRepo(t)
	one, two := newID(t, "One"), newID(t, "Two")
	r := tess(t, "show", one, two)
	first, second := tess(t, "show", one), tess(t, "show", two)
	if r.code != 0 || r.stdout != first.stdout+"\n"+second.stdout {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", r.code, r.stderr, r.stdout)
	}
}

// Principle 2 of display.md: plain output is styled output minus the escapes.
func TestStyledShowIsThePlainShowWithEscapes(t *testing.T) {
	inInitialisedRepo(t)
	epic := newID(t, "Epic", "-t", "epic")
	id := newID(t, "Child", "--parent", epic, "-d", "Body", "-l", "auth")
	ok[object](t, "comment", id, "Noted")
	ok[object](t, "update", id, "-d", "Body text")
	for _, args := range [][]string{{"show", id}, {"show", epic, "--tree"}, {"show", id, "--history"}} {
		plain := tess(t, append(args, "--color=never")...)
		styled := tess(t, append(args, "--color=always")...)
		if !strings.Contains(styled.stdout, "\x1b[") {
			t.Errorf("%v --color=always has no escapes:\n%s", args, styled.stdout)
		}
		if strings.Contains(plain.stdout, "\x1b") {
			t.Errorf("%v --color=never has escapes:\n%q", args, plain.stdout)
		}
		if got := ansi.Strip(styled.stdout); got != plain.stdout {
			t.Errorf("%v: styled, stripped:\n%s\nplain:\n%s", args, got, plain.stdout)
		}
	}
}

// On a terminal the Tree's titles are cut to its width; the issue's own
// title and texts never are.
func TestShowCutsOnlyTheTreeToTheTerminalsWidth(t *testing.T) {
	inInitialisedRepo(t)
	long := strings.TrimSpace(strings.Repeat("a long title ", 12))
	epic := newID(t, long, "-t", "epic", "-d", long)
	newID(t, long, "--parent", epic)

	r := onTTYOf(t, 60, "show", epic, "--color=never")
	lines := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
	if lines[1] != long || !strings.Contains(r.stdout, "\n  "+long+"\n") {
		t.Errorf("the title or the description was cut:\n%s", r.stdout)
	}
	row := lines[len(lines)-1]
	if n := len([]rune(row)); n != 60 || !strings.HasSuffix(row, "…") {
		t.Errorf("the tree's row is %d cells, want 60 and an ellipsis: %q", n, row)
	}
	if r := tess(t, "show", epic); strings.Contains(r.stdout, "…") {
		t.Errorf("off a terminal something was cut:\n%s", r.stdout)
	}
}
