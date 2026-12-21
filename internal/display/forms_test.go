package display

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func plainRenderer() Renderer {
	return Renderer{Styler: NewStyler(DefaultTheme(), ModeNever, Depth(nil)), Theme: DefaultTheme(), Set: SetUnicode}
}

func styledRenderer() Renderer {
	return Renderer{Styler: NewStyler(DefaultTheme(), ModeAlways, Depth(nil)), Theme: DefaultTheme(), Set: SetUnicode}
}

func at(second int) time.Time { return time.Date(2026, 1, 1, 0, 0, second, 0, time.UTC) }

// The list of acceptance/README.md, "The medium row".
func contractList() []Issue {
	return []Issue{
		{ID: "t-7kq", Status: StatusReady, Priority: 1, Type: "task", Title: "Add token refresh", Labels: []string{"auth", "ui"}},
		{ID: "t-m2x", Status: StatusReady, Priority: 2, Type: "bug", Title: "Rotate signing keys"},
		{ID: "t-abc", Status: StatusWaiting, Priority: 1, Type: "epic", Title: "Auth overhaul"},
	}
}

func wantLines(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func noTrailingSpace(t *testing.T, lines []string) {
	t.Helper()
	for _, line := range lines {
		if strings.HasSuffix(ansi.Strip(line), " ") {
			t.Errorf("line ends in whitespace: %q", line)
		}
	}
}

func TestShortIsTheSymbolAndTheID(t *testing.T) {
	got := plainRenderer().Short(Ref{ID: "tess-mr0", Status: StatusReady})
	if got != "○ tess-mr0" {
		t.Errorf("got %q", got)
	}
	ascii := plainRenderer()
	ascii.Set = SetASCII
	if got := ascii.Short(Ref{ID: "tess-mr0", Status: StatusHeld}); got != "H tess-mr0" {
		t.Errorf("ascii: got %q", got)
	}
}

func TestShortNeverDimsTheSymbolOrTheID(t *testing.T) {
	got := styledRenderer().Short(Ref{ID: "tess-mr0", Status: StatusReady})
	if slices.Contains(attrs(got), "2") {
		t.Errorf("faint in a short form outside a long form: %q", got)
	}
	if !slices.Contains(attrs(got), "32") {
		t.Errorf("the symbol is not in its status colour: %q", got)
	}
}

func TestNamedIsTheShortFormAndTheTitle(t *testing.T) {
	held := Issue{ID: "tess-mr0", Status: StatusHeld, Title: "Rotate keys"}
	if got := plainRenderer().Named(held); got != "⊝ tess-mr0 Rotate keys" {
		t.Errorf("got %q", got)
	}
	// The title is in its workability role: faint when nobody can act on
	// the issue, the default foreground when someone can. The symbol and
	// the ID are as the short form has them.
	if got, want := styledRenderer().Named(held), "\x1b[34m⊝\x1b[m tess-mr0 \x1b[2mRotate keys\x1b[m"; got != want {
		t.Errorf("held: got %q, want %q", got, want)
	}
	ready := Issue{ID: "tess-mr0", Status: StatusReady, Title: "Rotate keys"}
	if got, want := styledRenderer().Named(ready), "\x1b[32m○\x1b[m tess-mr0 Rotate keys"; got != want {
		t.Errorf("ready: got %q, want %q", got, want)
	}
}

func TestMediumAlignsItsColumns(t *testing.T) {
	got := plainRenderer().Medium(contractList(), 0)
	wantLines(t, got, []string{
		"○ t-7kq  P1  task  Add token refresh    auth, ui",
		"○ t-m2x  P2  bug   Rotate signing keys",
		"◷ t-abc  P1  epic  Auth overhaul",
	})
	noTrailingSpace(t, got)
}

func TestMediumPadsColumnsToTheWidestValueInTheList(t *testing.T) {
	got := plainRenderer().Medium([]Issue{
		{ID: "t-1", Status: StatusReady, Priority: 10, Type: "feature", Title: "One"},
		{ID: "t-long", Status: StatusHeld, Priority: 2, Type: "bug", Title: "Two", Labels: []string{"x"}},
	}, 0)
	wantLines(t, got, []string{
		"○ t-1     P10  feat  One",
		"⊝ t-long  P2   bug   Two  x",
	})
}

func TestMediumStyledIsPlainPlusEscapes(t *testing.T) {
	for _, width := range []int{0, 40, 80} {
		plain := plainRenderer().Medium(contractList(), width)
		styled := styledRenderer().Medium(contractList(), width)
		for i := range styled {
			if !strings.Contains(styled[i], "\x1b[") {
				t.Errorf("width %d: no styling in %q", width, styled[i])
			}
			if ansi.Strip(styled[i]) != plain[i] {
				t.Errorf("width %d: styled minus escapes is %q, plain is %q", width, ansi.Strip(styled[i]), plain[i])
			}
		}
		noTrailingSpace(t, styled)
	}
}

func TestMediumRoles(t *testing.T) {
	r := styledRenderer()
	faint := r.Styler.Render(RoleDim, "x")
	faint = faint[:strings.Index(faint, "x")]
	rows := r.Medium([]Issue{
		{ID: "t-a", Status: StatusReady, Priority: 0, Type: "task", Title: "Workable", Labels: []string{"l"}},
		{ID: "t-b", Status: StatusWaiting, Priority: 1, Type: "task", Title: "Unworkable"},
		{ID: "t-c", Status: StatusInProgress, Priority: 1, Type: "task", Title: "Underway"},
	}, 0)
	if !strings.Contains(rows[0], r.Styler.Render(RolePriority0, "P0")) {
		t.Errorf("P0 is not in its role: %q", rows[0])
	}
	if strings.Contains(rows[0], faint+"Workable") || strings.Contains(rows[2], faint+"Underway") {
		t.Errorf("a workable title is dim: %q %q", rows[0], rows[2])
	}
	if !strings.Contains(rows[1], faint+"Unworkable") {
		t.Errorf("a title that is not workable is not dim: %q", rows[1])
	}
	for _, row := range rows {
		// Principle 3: the symbol and the ID are never dimmed.
		head := row[:strings.Index(row, "P")]
		if slices.Contains(attrs(head), "2") {
			t.Errorf("the symbol or the ID is dim: %q", row)
		}
		if !strings.Contains(row, faint+"task") {
			t.Errorf("the type is not dim: %q", row)
		}
	}
	if !strings.Contains(rows[0], faint+"l") {
		t.Errorf("the labels are not dim: %q", rows[0])
	}
}

func TestWidthZeroNeverTruncates(t *testing.T) {
	long := strings.Repeat("a very long title ", 20)
	long = strings.TrimSpace(long)
	got := plainRenderer().Medium([]Issue{
		{ID: "t-1", Status: StatusReady, Priority: 1, Type: "task", Title: long, Labels: []string{"one", "two"}},
	}, 0)
	wantLines(t, got, []string{"○ t-1  P1  task  " + long + "  one, two"})
}

func TestMediumTruncatesTheTitleToTheWidth(t *testing.T) {
	list := []Issue{
		{ID: "t-1", Status: StatusReady, Priority: 1, Type: "task", Title: strings.Repeat("abcdefghij", 6), Labels: []string{"auth"}},
		{ID: "t-2", Status: StatusReady, Priority: 1, Type: "task", Title: "Short"},
		{ID: "t-3", Status: StatusReady, Priority: 1, Type: "task", Title: strings.Repeat("0123456789", 6)},
	}
	// Fixed columns are 17 cells; labels and their gap are 6; 40 leaves 17.
	// That is under the floor, so see the next test; 50 leaves 27.
	got := plainRenderer().Medium(list, 50)
	wantLines(t, got, []string{
		"○ t-1  P1  task  abcdefghijabcdefghijabcdef…  auth",
		"○ t-2  P1  task  Short",
		// A row with no labels has the labels column's cells to itself.
		"○ t-3  P1  task  01234567890123456789012345678901…",
	})
	for _, line := range got {
		if w := ansi.StringWidth(line); w > 50 {
			t.Errorf("%d cells in a width of 50: %q", w, line)
		}
	}
}

func TestNarrowWidthDropsLabelsBeforeTheTitleGoesUnderTwentyCells(t *testing.T) {
	list := []Issue{
		{ID: "t-1", Status: StatusReady, Priority: 1, Type: "task", Title: strings.Repeat("abcdefghij", 6), Labels: []string{"auth"}},
		{ID: "t-2", Status: StatusReady, Priority: 1, Type: "task", Title: "Short", Labels: []string{"ui"}},
	}
	// 17 fixed + 20 title + 2 + 4 labels = 43: the narrowest that keeps labels.
	got := plainRenderer().Medium(list, 43)
	wantLines(t, got, []string{
		"○ t-1  P1  task  abcdefghijabcdefghi…  auth",
		"○ t-2  P1  task  Short                 ui",
	})
	// One cell less and the labels column goes; the title takes its room.
	got = plainRenderer().Medium(list, 42)
	wantLines(t, got, []string{
		"○ t-1  P1  task  abcdefghijabcdefghijabcd…",
		"○ t-2  P1  task  Short",
	})
	// The floor holds however narrow the terminal is.
	got = plainRenderer().Medium(list, 10)
	wantLines(t, got, []string{
		"○ t-1  P1  task  abcdefghijabcdefghi…",
		"○ t-2  P1  task  Short",
	})
}

func TestShortTitlesKeepTheirLabelsOnANarrowWidth(t *testing.T) {
	// The floor is 20 cells or the widest title, whichever is less: a list
	// of short titles has nothing to protect.
	got := plainRenderer().Medium(contractList(), 50)
	wantLines(t, got, plainRenderer().Medium(contractList(), 0))
}

func TestTreeHeaderKeepsTheShortShape(t *testing.T) {
	list := contractList()
	rows := []Row{
		{Issue: list[2], Header: true},
		{Issue: list[0], Depth: 1},
		{Issue: list[1], Depth: 1},
	}
	got := plainRenderer().Rows(rows, 0)
	wantLines(t, got, []string{
		"◷ t-abc Auth overhaul",
		"  ○ t-7kq  P1  task  Add token refresh    auth, ui",
		"  ○ t-m2x  P2  bug   Rotate signing keys",
	})

	styled := styledRenderer().Rows(rows, 0)
	if ansi.Strip(styled[0]) != got[0] {
		t.Errorf("styled header minus escapes is %q", ansi.Strip(styled[0]))
	}
	if !strings.Contains(styled[0], styledRenderer().Styler.Render(RoleContext, "Auth overhaul")) {
		t.Errorf("a header's title is not in the context role: %q", styled[0])
	}
	if head := styled[0][:strings.Index(styled[0], "Auth")]; slices.Contains(attrs(head[:strings.LastIndex(head, "\x1b[")]), "2") {
		t.Errorf("a header's symbol or ID is dim: %q", styled[0])
	}
}

func TestTreeRowsCountTheirIndentAgainstTheWidth(t *testing.T) {
	title := strings.Repeat("abcdefghij", 6)
	rows := []Row{
		{Issue: Issue{ID: "t-0", Status: StatusWaiting, Title: title}, Header: true},
		{Issue: Issue{ID: "t-1", Status: StatusReady, Priority: 1, Type: "task", Title: title}, Depth: 1},
	}
	got := plainRenderer().Rows(rows, 44)
	wantLines(t, got, []string{
		"◷ t-0 abcdefghijabcdefghijabcdefghijabcdefg…",
		"  ○ t-1  P1  task  abcdefghijabcdefghijabcd…",
	})
}

// The issue of acceptance/README.md, "The long form".
func contractIssue() Issue {
	return Issue{
		ID: "t-7kq", Status: StatusHeld, Reason: "waiting on legal", Priority: 1, Type: "task",
		Title:    "Add token refresh",
		Parent:   &Ref{ID: "t-abc", Status: StatusWaiting},
		Assignee: "alice",
		Labels:   []string{"auth", "ui"},
		Created:  at(2), CreatedBy: "tester", Updated: at(9),
		Description: "Body text",
	}
}

func TestLongFormIsTheContractsExample(t *testing.T) {
	got := plainRenderer().Long(contractIssue(), 0)
	wantLines(t, got, []string{
		"⊝ t-7kq  P1  task  held: waiting on legal",
		"Add token refresh",
		"",
		"status    held",
		"parent    ◷ t-abc",
		"assignee  alice",
		"labels    auth, ui",
		"created   2026-01-01T00:00:02Z by tester",
		"updated   2026-01-01T00:00:09Z",
		"",
		"Description",
		"  Body text",
	})
}

func TestLongFormPrintsEveryFieldInTheContractsOrder(t *testing.T) {
	due := at(30)
	issue := contractIssue()
	issue.Status, issue.Reason = StatusInProgress, ""
	issue.Due = &due
	issue.BlockedBy = []Ref{{ID: "t-b1", Status: StatusReady}}
	issue.Blocks = []Ref{{ID: "t-b2", Status: StatusWaiting}}
	issue.Children = []Ref{{ID: "t-c1", Status: StatusDone}, {ID: "t-c2", Status: StatusOmit}}
	issue.Related = []Ref{{ID: "t-r1", Status: StatusPendingReview}}
	issue.DiscoveredFrom = []Ref{{ID: "t-d1", Status: StatusHeld}}
	issue.Description = ""
	got := plainRenderer().Long(issue, 0)
	wantLines(t, got, []string{
		"◐ t-7kq  P1  task",
		"Add token refresh",
		"",
		"status           in-progress",
		"parent           ◷ t-abc",
		"assignee         alice",
		"labels           auth, ui",
		"due              2026-01-01T00:00:30Z",
		"blocked by       ○ t-b1",
		"blocks           ◷ t-b2",
		"children         ✓ t-c1, × t-c2",
		"related          ≈ t-r1",
		"discovered from  ⊝ t-d1",
		"created          2026-01-01T00:00:02Z by tester",
		"updated          2026-01-01T00:00:09Z",
	})
}

func TestLongFormLeavesOutWhatHasNoValue(t *testing.T) {
	got := plainRenderer().Long(Issue{
		ID: "t-1", Status: StatusReady, Priority: 0, Type: "chore", Title: "Fix README typo",
		Created: at(4), CreatedBy: "tester", Updated: at(4),
	}, 0)
	wantLines(t, got, []string{
		"○ t-1  P0  chore",
		"Fix README typo",
		"",
		"status   ready",
		"created  2026-01-01T00:00:04Z by tester",
		"updated  2026-01-01T00:00:04Z",
	})
	// A held issue with no reason has nothing to append; the status is the
	// one field that is always there (tess-85c).
	got = plainRenderer().Long(Issue{ID: "t-1", Status: StatusHeld, Priority: 2, Type: "task", Title: "T"}, 0)
	wantLines(t, got, []string{"⊝ t-1  P2  task", "T", "", "status  held"})
}

func TestLongFormSections(t *testing.T) {
	issue := Issue{
		ID: "t-1", Status: StatusWaiting, Priority: 1, Type: "epic", Title: "Auth overhaul",
		Created: at(1), CreatedBy: "tester", Updated: at(1),
		Children:    []Ref{{ID: "t-7kq", Status: StatusHeld}, {ID: "t-m2x", Status: StatusReady}},
		Description: "First line\n\nAfter a blank line\n",
		Design:      "How",
		Acceptance:  "What must pass",
		Notes:       "A note",
		Comments: []Comment{
			{At: at(5), Author: "alice", Text: "One\ntwo"},
			{At: at(6), Author: "bob", Text: "Three"},
		},
		Sections: []Section{{Heading: "History", Lines: []string{"an event", "", "another"}}},
		Tree: []Row{
			{Issue: Issue{ID: "t-7kq", Status: StatusHeld, Priority: 1, Type: "task", Title: "Add token refresh", Labels: []string{"auth", "ui"}}},
			{Issue: Issue{ID: "t-m2x", Status: StatusReady, Priority: 2, Type: "bug", Title: "Rotate signing keys"}},
		},
	}
	got := plainRenderer().Long(issue, 0)
	wantLines(t, got, []string{
		"◷ t-1  P1  epic",
		"Auth overhaul",
		"",
		"status    waiting",
		"children  ⊝ t-7kq, ○ t-m2x",
		"created   2026-01-01T00:00:01Z by tester",
		"updated   2026-01-01T00:00:01Z",
		"",
		"Description",
		"  First line",
		"",
		"  After a blank line",
		"",
		"Design",
		"  How",
		"",
		"Acceptance",
		"  What must pass",
		"",
		"Notes",
		"  A note",
		"",
		"Comments",
		"  2026-01-01T00:00:05Z alice:",
		"    One",
		"    two",
		"  2026-01-01T00:00:06Z bob:",
		"    Three",
		"",
		"History",
		"  an event",
		"",
		"  another",
		"",
		"Tree",
		"  ⊝ t-7kq  P1  task  Add token refresh    auth, ui",
		"  ○ t-m2x  P2  bug   Rotate signing keys",
	})
	noTrailingSpace(t, got)
	for _, line := range got {
		if strings.HasSuffix(line, ":") && !strings.HasPrefix(line, "  ") {
			t.Errorf("a heading with a colon: %q", line)
		}
	}
}

func TestLongFormStyledIsPlainPlusEscapes(t *testing.T) {
	issue := contractIssue()
	issue.Children = []Ref{{ID: "t-c1", Status: StatusDone}, {ID: "t-c2", Status: StatusOmit}, {ID: "t-c3", Status: StatusReady}}
	issue.Comments = []Comment{{At: at(5), Author: "alice", Text: "One\n\ntwo"}}
	issue.Tree = []Row{{Issue: Issue{ID: "t-c1", Status: StatusDone, Priority: 0, Type: "task", Title: "Child", Labels: []string{"l"}}}}
	for _, width := range []int{0, 30, 80} {
		plain := plainRenderer().Long(issue, width)
		styled := styledRenderer().Long(issue, width)
		if len(plain) != len(styled) {
			t.Fatalf("width %d: %d plain lines, %d styled", width, len(plain), len(styled))
		}
		for i := range styled {
			if ansi.Strip(styled[i]) != plain[i] {
				t.Errorf("width %d: styled minus escapes is %q, plain is %q", width, ansi.Strip(styled[i]), plain[i])
			}
		}
		noTrailingSpace(t, styled)
	}
}

func TestLongFormRoles(t *testing.T) {
	r := styledRenderer()
	lines := r.Long(contractIssue(), 0)
	bold := func(s string) bool { return slices.Contains(attrs(s), "1") }
	for i, line := range lines {
		if want := ansi.Strip(line) == "Description"; bold(line) != want {
			t.Errorf("line %d: bold is %v, want %v: %q", i, bold(line), want, line)
		}
	}
	// Principle 3: the ID is whole and full strength, in the headline and in
	// a reference alike (the prefix was dim in a reference until tess-d5i).
	if !strings.Contains(lines[0], r.Styler.Render(RoleText, "t-7kq")) {
		t.Errorf("the headline's ID is not whole in the text role: %q", lines[0])
	}
	// The status word is in its status's role, as the symbol is (tess-85c).
	if !strings.HasPrefix(lines[3], r.Styler.Render(RoleField, "status")) || !strings.HasSuffix(lines[3], r.Styler.Render(RoleStatusHeld, "held")) {
		t.Errorf("the status field is not a field key and the word in the status's role: %q", lines[3])
	}
	if !strings.Contains(lines[4], r.Styler.Render(RoleText, "t-abc")) {
		t.Errorf("a reference's ID is not whole in the text role: %q", lines[4])
	}
	if !strings.HasPrefix(lines[4], r.Styler.Render(RoleField, "parent")) {
		t.Errorf("a key is not in the field role: %q", lines[4])
	}
	// Held is not workable: the title is dim.
	if lines[1] != r.Styler.Render(RoleTitleUnworkable, "Add token refresh") {
		t.Errorf("the title is not in its workability role: %q", lines[1])
	}
}

func TestReferenceListsWrapByWholeItem(t *testing.T) {
	issue := Issue{ID: "t-1", Status: StatusReady, Priority: 1, Type: "epic", Title: "T"}
	for _, id := range []string{"t-aaa", "t-bbb", "t-ccc", "t-ddd", "t-eee"} {
		issue.Children = append(issue.Children, Ref{ID: id, Status: StatusReady})
	}
	// "children  " is 10 cells and an item is 7: 27 holds two items, the
	// space between them and the comma after each. 25 holds one to a line, even the last
	// two, which need no comma after them.
	got := plainRenderer().Long(issue, 27)
	wantLines(t, got, []string{
		"○ t-1  P1  epic",
		"T",
		"",
		"status    ready",
		"children  ○ t-aaa, ○ t-bbb,",
		"          ○ t-ccc, ○ t-ddd,",
		"          ○ t-eee",
	})
	got = plainRenderer().Long(issue, 25)
	wantLines(t, got[4:], []string{
		"children  ○ t-aaa,",
		"          ○ t-bbb,",
		"          ○ t-ccc,",
		"          ○ t-ddd,",
		"          ○ t-eee",
	})
	// Narrower than one item: an item is never split, so a symbol never
	// parts from its ID.
	for _, line := range plainRenderer().Long(issue, 5)[4:] {
		if !strings.Contains(line, "○ t-") {
			t.Errorf("a line without a whole reference: %q", line)
		}
	}
	// Off a terminal the list is one line.
	got = plainRenderer().Long(issue, 0)
	wantLines(t, got[4:], []string{"children  ○ t-aaa, ○ t-bbb, ○ t-ccc, ○ t-ddd, ○ t-eee"})
}

func TestARowsNoteFollowsTheRowInTheMetaRole(t *testing.T) {
	rows := []Row{
		{Issue: Issue{ID: "t-1", Status: StatusWaiting, Priority: 1, Type: "task", Title: "Parent", Labels: []string{"auth"}}, Note: "(blocked by t-9)"},
		{Issue: Issue{ID: "t-2", Status: StatusWaiting, Priority: 2, Type: "task", Title: "Child"}, Note: "(blocked through t-1)"},
		{Issue: Issue{ID: "t-3", Status: StatusHeld, Priority: 2, Type: "task", Title: "Other"}},
	}
	plain := plainRenderer().Rows(rows, 0)
	wantLines(t, plain, []string{
		"◷ t-1  P1  task  Parent  auth  (blocked by t-9)",
		"◷ t-2  P2  task  Child  (blocked through t-1)",
		"⊝ t-3  P2  task  Other",
	})
	styled := styledRenderer().Rows(rows, 0)
	for i, line := range styled {
		if ansi.Strip(line) != plain[i] {
			t.Errorf("styled minus escapes is %q, plain is %q", ansi.Strip(line), plain[i])
		}
	}
	if !strings.Contains(styled[0], "\x1b[2m(blocked by t-9)\x1b[m") {
		t.Errorf("the note is not faint: %q", styled[0])
	}
}

func TestNotesAreCountedAgainstTheWidth(t *testing.T) {
	long := strings.Repeat("word ", 20) + "end"
	rows := []Row{
		{Issue: Issue{ID: "t-1", Status: StatusWaiting, Priority: 1, Type: "task", Title: long}, Note: "(blocked by t-9)"},
		{Issue: Issue{ID: "t-2", Status: StatusWaiting, Priority: 1, Type: "task", Title: long}},
	}
	got := plainRenderer().Rows(rows, 60)
	for _, line := range got {
		if w := ansi.StringWidth(line); w > 60 {
			t.Errorf("%d cells in a width of 60: %q", w, line)
		}
	}
	if !strings.HasSuffix(got[0], "…  (blocked by t-9)") {
		t.Errorf("the note was lost or the title not cut: %q", got[0])
	}
	if ansi.StringWidth(got[1]) != 60 {
		t.Errorf("a row without a note may run its title through the note's cells: %q", got[1])
	}
}
