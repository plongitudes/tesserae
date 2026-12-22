package cli

import (
	"bytes"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// onTTY runs tess as it runs with stdout on a terminal.
func onTTY(t *testing.T, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	a := &app{stdin: strings.NewReader(""), stdout: &stdout, stderr: &stderr, tty: true}
	code := a.run(args)
	return result{code, stdout.String(), stderr.String()}
}

// at moves the clock, so issues created one after another sort that way.
func at(t *testing.T, second int) {
	t.Helper()
	t.Setenv("TESS_NOW", "2026-01-01T00:00:"+strconv.Itoa(10+second)+"Z")
}

// listed runs a list command with --json and returns the IDs in order.
func listed(t *testing.T, args ...string) []string {
	t.Helper()
	ids := []string{}
	for _, issue := range ok[[]object](t, args...) {
		ids = append(ids, issue["id"].(string))
	}
	return ids
}

func wantIDs(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func wantPlain(t *testing.T, r result, lines ...string) {
	t.Helper()
	want := strings.Join(lines, "\n") + "\n"
	if len(lines) == 0 {
		want = ""
	}
	if r.code != 0 || r.stdout != want {
		t.Errorf("exit %d, stderr %q, stdout:\n%s\nwant:\n%s", r.code, r.stderr, r.stdout, want)
	}
}

// project is an epic with two children, a child of the first child, and a
// top-level chore; `low` sorts last and `chore` between the epic's children.
type project struct{ epic, first, second, grand, chore string }

func newProject(t *testing.T) project {
	t.Helper()
	inInitialisedRepo(t)
	var p project
	at(t, 1)
	p.epic = newID(t, "Epic", "-t", "epic", "-p", "1")
	at(t, 2)
	p.first = newID(t, "First", "--parent", p.epic, "-p", "3", "-l", "auth", "-a", "alice")
	at(t, 3)
	p.second = newID(t, "Second", "--parent", p.epic, "-p", "1", "-l", "auth")
	at(t, 4)
	p.grand = newID(t, "Grand", "--parent", p.first, "-p", "0", "-d", "Mentions Tokens")
	at(t, 5)
	p.chore = newID(t, "Chore", "-t", "chore", "-p", "2")
	return p
}

func TestReadyListsOnlyReadyIssuesInListOrder(t *testing.T) {
	p := newProject(t)
	// The epic and First have open children, so they are waiting.
	wantIDs(t, "ready", listed(t, "ready"), p.grand, p.second, p.chore)
	ok[object](t, "status", p.second, "in-progress")
	wantIDs(t, "ready after a start", listed(t, "ready"), p.grand, p.chore)
}

func TestReadyShowsTenUnlessToldOtherwise(t *testing.T) {
	inInitialisedRepo(t)
	for i := range 12 {
		at(t, i)
		newID(t, "Issue "+strconv.Itoa(i))
	}
	if got := len(listed(t, "ready")); got != 10 {
		t.Errorf("ready listed %d, want 10", got)
	}
	if got := len(listed(t, "ready", "-n", "3")); got != 3 {
		t.Errorf("ready -n 3 listed %d", got)
	}
	if got := len(listed(t, "ready", "-n", "0")); got != 12 {
		t.Errorf("ready -n 0 listed %d, want all 12", got)
	}
	if got := len(listed(t, "list")); got != 12 {
		t.Errorf("list listed %d, want all 12", got)
	}
	if got := len(listed(t, "list", "-n", "5")); got != 5 {
		t.Errorf("list -n 5 listed %d", got)
	}
	wantError(t, tess(t, "list", "-n", "-1", "--json"), "invalid_argument")
	wantError(t, tess(t, "ready", "-n", "many", "--json"), "invalid_argument")
}

func TestListTakesEveryFilterOfTheCommandSurface(t *testing.T) {
	p := newProject(t)
	at(t, 6)
	finished := newID(t, "Finished", "-p", "4")
	ok[object](t, "status", finished, "done")
	at(t, 7)
	gone := newID(t, "Gone", "-p", "4")
	ok[object](t, "retire", gone)
	ok[[]any](t, "link", p.chore, "blocks", p.second)

	all := []string{p.grand, p.epic, p.second, p.chore, p.first}
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{nil, all},
		{[]string{"--all"}, append(append([]string{}, all...), finished)},
		{[]string{"--retired"}, []string{gone}},
		{[]string{"--status", "waiting"}, []string{p.epic, p.second, p.first}},
		{[]string{"--status", "done"}, []string{finished}},
		{[]string{"--type", "chore"}, []string{p.chore}},
		{[]string{"--label", "auth"}, []string{p.second, p.first}},
		{[]string{"--assignee", "alice"}, []string{p.first}},
		{[]string{"--parent", p.epic}, []string{p.grand, p.second, p.first}},
		{[]string{"--blocked"}, []string{p.second}},
		{[]string{"-s", "tokens"}, []string{p.grand}},
		{[]string{"--search", "chor"}, []string{p.chore}},
		{[]string{"--label", "auth", "--assignee", "alice"}, []string{p.first}},
	} {
		wantIDs(t, "list "+strings.Join(tc.args, " "), listed(t, append([]string{"list"}, tc.args...)...), tc.want...)
	}
	wantError(t, tess(t, "list", "--status", "nonsense", "--json"), "invalid_status")
	wantError(t, tess(t, "list", "--parent", "t-nope", "--json"), "not_found")
	wantError(t, tess(t, "list", "stray", "--json"), "invalid_argument")
}

func TestListJSONIsFlatAndCarriesTheHierarchyEvenWithTree(t *testing.T) {
	p := newProject(t)
	for _, args := range [][]string{{"list"}, {"list", "--tree"}, {"list", "--flat"}} {
		issues := ok[[]object](t, args...)
		wantIDs(t, strings.Join(args, " "), listed(t, args...), p.grand, p.epic, p.second, p.chore, p.first)
		if got := issues[0]["ancestors"]; !reflect.DeepEqual(got, []any{p.first, p.epic}) {
			t.Errorf("%v: ancestors of the grandchild are %v", args, got)
		}
		if _, has := issues[0]["links"]; has {
			t.Errorf("%v: a listed issue carries links", args)
		}
	}
}

// The rows below are the medium form (display.md, "Forms"): symbol, ID,
// priority, type, title, labels. Every ID of a test's project is the same
// length, so the columns line up without counting.

func TestPlainListsAreFlatMediumRowsOffATerminal(t *testing.T) {
	p := newProject(t)
	wantPlain(t, tess(t, "ready"),
		"○ "+p.grand+"  P0  task   Grand",
		"○ "+p.second+"  P1  task   Second  auth",
		"○ "+p.chore+"  P2  chore  Chore",
	)
	ok[object](t, "status", p.second, "in-progress")
	ok[object](t, "status", p.chore, "held", "-r", "later")
	wantPlain(t, tess(t, "list"),
		"○ "+p.grand+"  P0  task   Grand",
		"◷ "+p.epic+"  P1  epic   Epic",
		"◐ "+p.second+"  P1  task   Second  auth",
		"⊝ "+p.chore+"  P2  chore  Chore",
		"◷ "+p.first+"  P3  task   First   auth",
	)
}

func TestAnEmptyPlainListPrintsNothing(t *testing.T) {
	inInitialisedRepo(t)
	wantPlain(t, tess(t, "ready"))
	wantPlain(t, tess(t, "list", "--tree"))
}

func TestTreeShowsAncestorsAsHeadersAndIndentsResults(t *testing.T) {
	p := newProject(t)
	// The epic and First are not ready: they are context for the results,
	// in the short shape with the title. Groups sort by their best result,
	// so the epic's group (Grand, p0) comes before Chore, and inside it
	// First's group before Second.
	wantPlain(t, tess(t, "ready", "--tree"),
		"◷ "+p.epic+" Epic",
		"  ◷ "+p.first+" First",
		"    ○ "+p.grand+"  P0  task   Grand",
		"  ○ "+p.second+"  P1  task   Second  auth",
		"○ "+p.chore+"  P2  chore  Chore",
	)
}

func TestTreePutsAResultThatIsAlsoAParentInItsPlaceOnce(t *testing.T) {
	p := newProject(t)
	wantPlain(t, tess(t, "list", "--tree"),
		"◷ "+p.epic+"  P1  epic   Epic",
		"  ◷ "+p.first+"  P3  task   First   auth",
		"    ○ "+p.grand+"  P0  task   Grand",
		"  ○ "+p.second+"  P1  task   Second  auth",
		"○ "+p.chore+"  P2  chore  Chore",
	)
}

func TestTheLimitCountsResultsNotHeaders(t *testing.T) {
	p := newProject(t)
	wantPlain(t, tess(t, "ready", "--tree", "-n", "2"),
		"◷ "+p.epic+" Epic",
		"  ◷ "+p.first+" First",
		"    ○ "+p.grand+"  P0  task  Grand",
		"  ○ "+p.second+"  P1  task  Second  auth",
	)
}

func TestAHeaderCanBeAnIssueTheFilterLeavesOut(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 1)
	parent := newID(t, "Parent")
	at(t, 2)
	child := newID(t, "Child", "--parent", parent)
	ok[object](t, "status", child, "done")
	ok[object](t, "status", parent, "done")
	wantPlain(t, tess(t, "list", "--status", "done", "--type", "task", "-s", "chil", "--tree"),
		"✓ "+parent+" Parent",
		"  ✓ "+child+"  P2  task  Child",
	)
}

// The escape sequences of the built-in theme, as Lip Gloss writes them.
const (
	faint  = "\x1b[2m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	red    = "\x1b[31m"
	reset  = "\x1b[m"
)

var escapes = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// unstyled is a styled output with its escape sequences taken out.
func unstyled(s string) string { return escapes.ReplaceAllString(s, "") }

func TestOnATerminalListsAreTreesWithHeadersAsContext(t *testing.T) {
	p := newProject(t)
	r := onTTY(t, "ready", "-n", "1")
	// A header's title is context; its symbol keeps its status colour and
	// its ID is never dimmed (display.md, principle 3). A result's type is
	// faint and P0 is red.
	wantPlain(t, r,
		yellow+"◷"+reset+" "+p.epic+" "+faint+"Epic"+reset,
		"  "+yellow+"◷"+reset+" "+p.first+" "+faint+"First"+reset,
		"    "+green+"○"+reset+" "+p.grand+"  "+red+"P0"+reset+"  "+faint+"task"+reset+"  Grand",
	)
}

func TestStyledOutputIsPlainOutputPlusEscapes(t *testing.T) {
	p := newProject(t)
	ok[object](t, "status", p.chore, "held", "-r", "later")
	ok[[]any](t, "link", p.chore, "blocks", p.second)
	for _, args := range [][]string{{"list", "--all"}, {"list", "--tree"}, {"ready", "--tree"}, {"list", "--blocked"}} {
		plain := tess(t, args...)
		styled := tess(t, append(args, "--color=always")...)
		if !strings.Contains(styled.stdout, "\x1b[") {
			t.Errorf("%v --color=always has no escape sequence: %q", args, styled.stdout)
		}
		if unstyled(styled.stdout) != plain.stdout {
			t.Errorf("%v: styled minus the escapes:\n%s\nplain:\n%s", args, unstyled(styled.stdout), plain.stdout)
		}
	}
}

func TestFlatForcesOneLinePerResultOnATerminal(t *testing.T) {
	p := newProject(t)
	wantPlain(t, onTTY(t, "ready", "--flat", "--color=never"),
		"○ "+p.grand+"  P0  task   Grand",
		"○ "+p.second+"  P1  task   Second  auth",
		"○ "+p.chore+"  P2  chore  Chore",
	)
}

func TestColourIsOnlyForATerminalUnlessAsked(t *testing.T) {
	p := newProject(t)
	ok[object](t, "status", p.chore, "done")
	// done has no hue: its symbol is the default foreground (tess-d5i).
	want := "✓ " + p.chore + "  P2  " + faint + "chore" + reset + "  " + faint + "Chore" + reset + "\n"
	if r := onTTY(t, "list", "--status", "done"); r.stdout != want {
		t.Errorf("on a terminal: %q, want %q", r.stdout, want)
	}
	for _, args := range [][]string{{"list", "--all"}, {"list", "--all", "--tree"}} {
		if r := tess(t, args...); strings.Contains(r.stdout, "\x1b") {
			t.Errorf("%v off a terminal has escape codes: %q", args, r.stdout)
		}
	}
	if r := onTTY(t, "list", "--all", "--json"); strings.Contains(r.stdout, "\x1b") {
		t.Errorf("--json on a terminal has escape codes: %q", r.stdout)
	}
}

// styles reports whether a run wrote an escape sequence.
func styles(r result) bool { return strings.Contains(r.stdout, "\x1b[") }

func TestTheColorFlagDecidesBeforeTheEnvironmentAndTheTerminal(t *testing.T) {
	newProject(t)
	for _, c := range []struct {
		name   string
		env    [2]string // NO_COLOR, CLICOLOR_FORCE
		tty    bool
		args   []string
		styled bool
	}{
		{name: "a pipe is plain", args: []string{"list"}},
		{name: "a terminal is styled", tty: true, args: []string{"list"}, styled: true},
		{name: "auto is the default", tty: true, args: []string{"list", "--color=auto"}, styled: true},
		{name: "auto off a terminal", args: []string{"list", "--color", "auto"}},
		{name: "always styles a pipe", args: []string{"list", "--color=always"}, styled: true},
		{name: "never on a terminal", tty: true, args: []string{"list", "--color=never"}},
		{name: "always is not for --json", args: []string{"list", "--color=always", "--json"}},
		{name: "NO_COLOR on a terminal", env: [2]string{"1", ""}, tty: true, args: []string{"list"}},
		{name: "any non-empty NO_COLOR counts", env: [2]string{"no", ""}, tty: true, args: []string{"list"}},
		{name: "always beats NO_COLOR", env: [2]string{"1", ""}, args: []string{"list", "--color=always"}, styled: true},
		{name: "CLICOLOR_FORCE styles a pipe", env: [2]string{"", "1"}, args: []string{"list"}, styled: true},
		{name: "never beats CLICOLOR_FORCE", env: [2]string{"", "1"}, args: []string{"list", "--color=never"}},
		{name: "CLICOLOR_FORCE is not for --json", env: [2]string{"", "1"}, args: []string{"list", "--json"}},
		{name: "ready takes the flag too", args: []string{"ready", "--color=always"}, styled: true},
		{name: "the flag may come first", args: []string{"--color=always", "list"}, styled: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", c.env[0])
			t.Setenv("CLICOLOR_FORCE", c.env[1])
			run := tess
			if c.tty {
				run = onTTY
			}
			r := run(t, c.args...)
			if r.code != 0 || styles(r) != c.styled {
				t.Errorf("exit %d, styled %v, want %v: %q", r.code, styles(r), c.styled, r.stdout)
			}
		})
	}
}

func TestNeverLeavesNoAttributeAtAll(t *testing.T) {
	newProject(t)
	// Bold and faint are escape sequences too: plain means plain.
	for _, args := range [][]string{{"list", "--color=never"}, {"ready", "--color=never"}, {"list", "--tree", "--color=never"}} {
		if r := onTTY(t, args...); strings.Contains(r.stdout, "\x1b") {
			t.Errorf("%v: %q", args, r.stdout)
		}
	}
}

func TestABadColorValueIsInvalidArgumentOnEveryCommand(t *testing.T) {
	inInitialisedRepo(t)
	id := newID(t, "One")
	for _, args := range [][]string{
		{"list"}, {"ready"}, {"show", id}, {"doctor"}, {"comment", id, "Text"}, {},
	} {
		e := wantError(t, tess(t, append(args, "--color=sometimes", "--json")...), "invalid_argument")
		if message, _ := e["message"].(string); !strings.Contains(message, "sometimes") || !strings.Contains(message, "auto, never, always") {
			t.Errorf("%v: the message does not name the value and the choices: %q", args, message)
		}
	}
	r := tess(t, "list", "--color=sometimes")
	if r.code != 1 || !strings.HasPrefix(r.stderr, "error: ") || !strings.Contains(r.stderr, "usage: tess list") {
		t.Errorf("plain: exit %d, stderr %q", r.code, r.stderr)
	}
	// The command did not run: the comment above was refused, not made.
	if comments := ok[object](t, "show", id)["comments"].([]any); len(comments) != 0 {
		t.Errorf("a command with a bad --color ran: %v", comments)
	}
}

func TestTheConfigFileSetsColourAndTheSymbolSet(t *testing.T) {
	p := newProject(t)
	userConfig(t, `{"display": {"color": "always", "symbols": "ascii"}}`)
	if r := tess(t, "list"); !styles(r) {
		t.Errorf("display.color always: no escape sequence in %q", r.stdout)
	}
	wantPlain(t, tess(t, "list", "--color=never"),
		"R "+p.grand+"  P0  task   Grand",
		"W "+p.epic+"  P1  epic   Epic",
		"R "+p.second+"  P1  task   Second  auth",
		"R "+p.chore+"  P2  chore  Chore",
		"W "+p.first+"  P3  task   First   auth",
	)
	// The flag and the environment both come before the file.
	if r := tess(t, "list", "--color=auto"); styles(r) {
		t.Errorf("--color=auto off a terminal sets the file's always aside: %q", r.stdout)
	}
	t.Setenv("NO_COLOR", "1")
	if r := tess(t, "list"); styles(r) {
		t.Errorf("NO_COLOR beats the file: %q", r.stdout)
	}
	t.Setenv("NO_COLOR", "")
	userConfig(t, `{"display": {"color": "never"}}`)
	if r := onTTY(t, "list"); styles(r) {
		t.Errorf("display.color never on a terminal: %q", r.stdout)
	}
	t.Setenv("CLICOLOR_FORCE", "1")
	if r := tess(t, "list"); !styles(r) {
		t.Errorf("CLICOLOR_FORCE beats the file: %q", r.stdout)
	}
}

func TestAConfigFileThatCannotBeUsedCountsAsAbsent(t *testing.T) {
	p := newProject(t)
	want := tess(t, "list")
	for _, text := range []string{
		`{"display": {"color": "always",}`,
		`{"display": {"symbols": "emoji"}}`,
		// One bad value sets the good one beside it aside too.
		`{"display": {"color": "always", "symbols": "emoji"}}`,
	} {
		userConfig(t, text)
		r := tess(t, "list")
		if r.code != 0 || r.stderr != "" || r.stdout != want.stdout {
			t.Errorf("%s: exit %d, stderr %q, stdout:\n%s\nwant:\n%s", text, r.code, r.stderr, r.stdout, want.stdout)
		}
	}
	if !strings.HasPrefix(want.stdout, "○ "+p.grand) {
		t.Errorf("the default symbols: %q", want.stdout)
	}
}

// onTTYOfHeight is onTTY on a terminal with the given number of lines.
func onTTYOfHeight(t *testing.T, lines int, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	a := &app{stdin: strings.NewReader(""), stdout: &stdout, stderr: &stderr, tty: true, lines: lines}
	code := a.run(args)
	return result{code, stdout.String(), stderr.String()}
}

// On a terminal, ready with no -n lists what fits the screen with the
// command that asked still on it, and says what it left out (cli.md,
// "Output"; tess-n1f).
func TestReadyOnATerminalListsWhatFitsTheScreen(t *testing.T) {
	inInitialisedRepo(t)
	for i := range 30 {
		at(t, i)
		newID(t, "Issue "+strconv.Itoa(i))
	}
	outputLines := func(r result) []string {
		t.Helper()
		if r.code != 0 {
			t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
		}
		return strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
	}
	// 24 lines: four are kept for the command and the next prompt, one of
	// the twenty left is the count.
	got := outputLines(onTTYOfHeight(t, 24, "ready", "--color=never"))
	if len(got) != 20 {
		t.Fatalf("%d lines on a 24-line terminal, want 20:\n%s", len(got), strings.Join(got, "\n"))
	}
	if last := got[len(got)-1]; last != "[ 19 of 30 ] ready issues shown. tess ready -n 0 for all" {
		t.Errorf("the last line: %q", last)
	}
	// Everything fits: no count.
	got = outputLines(onTTYOfHeight(t, 40, "ready", "--color=never"))
	if len(got) != 30 || strings.Contains(got[len(got)-1], "shown") {
		t.Errorf("%d lines on a 40-line terminal, want the 30 issues and no count; last: %q", len(got), got[len(got)-1])
	}
	// Exactly as many issues as lines to give: all of them, not all but
	// one and a count.
	got = outputLines(onTTYOfHeight(t, 34, "ready", "--color=never"))
	if len(got) != 30 || strings.Contains(got[len(got)-1], "shown") {
		t.Errorf("%d lines on a 34-line terminal, want the 30 issues and no count", len(got))
	}
	// -n is exact and says nothing more.
	got = outputLines(onTTYOfHeight(t, 24, "ready", "--color=never", "-n", "25"))
	if len(got) != 25 || strings.Contains(got[len(got)-1], "shown") {
		t.Errorf("-n 25: %d lines; last: %q", len(got), got[len(got)-1])
	}
	// A terminal too short for anything still gets one issue and the count.
	got = outputLines(onTTYOfHeight(t, 3, "ready", "--color=never"))
	if len(got) != 2 || !strings.HasPrefix(got[1], "[ 1 of 30 ]") {
		t.Errorf("a 3-line terminal: %q", got)
	}
	// JSON and a pipe have no screen: ten, as before.
	if got := len(listed(t, "ready")); got != 10 {
		t.Errorf("ready --json listed %d, want 10", got)
	}
	if got := outputLines(tess(t, "ready")); len(got) != 10 {
		t.Errorf("ready into a pipe printed %d lines, want 10", len(got))
	}
}

// Ancestor headers are lines too: the screen is counted in lines, not in
// results.
func TestReadyOnATerminalCountsHeadersAsLines(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 0)
	epic := newID(t, "Epic", "-t", "epic")
	for i := range 10 {
		at(t, i+1)
		newID(t, "Child "+strconv.Itoa(i), "--parent", epic)
	}
	// Ten lines: six to give, one the count, one the epic's header, so four
	// of the ten children.
	r := onTTYOfHeight(t, 10, "ready", "--color=never")
	got := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
	if len(got) != 6 || got[5] != "[ 4 of 10 ] ready issues shown. tess ready -n 0 for all" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", r.code, r.stderr, r.stdout)
	}
}

// onTTYOf is onTTY on a terminal of the given width.
func onTTYOf(t *testing.T, columns int, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	a := &app{stdin: strings.NewReader(""), stdout: &stdout, stderr: &stderr, tty: true, columns: columns}
	code := a.run(args)
	return result{code, stdout.String(), stderr.String()}
}

func TestTitlesAreCutToTheTerminalsWidthAndNowhereElse(t *testing.T) {
	inInitialisedRepo(t)
	long := strings.TrimSpace(strings.Repeat("a long title ", 12))
	id := newID(t, long, "-l", "auth")

	// "○ ID  P2  task  " is what comes before the title.
	before := 2 + len(id) + 2 + 2 + 2 + 4 + 2
	r := onTTYOf(t, 60, "list", "--flat", "--color=never")
	line := strings.TrimSuffix(r.stdout, "\n")
	if cells := len([]rune(line)); cells != 60 {
		t.Errorf("%d cells on a terminal of 60: %q", cells, line)
	}
	room := 60 - before - len("  auth")
	if want := "○ " + id + "  P2  task  " + long[:room-1] + "…  auth"; line != want {
		t.Errorf("got  %q\nwant %q", line, want)
	}

	// A terminal whose width cannot be read is 80 wide.
	r = onTTY(t, "list", "--flat", "--color=never")
	if cells := len([]rune(strings.TrimSuffix(r.stdout, "\n"))); cells != 80 {
		t.Errorf("%d cells on a terminal of unknown width, want 80: %q", cells, r.stdout)
	}

	// Off a terminal nothing is cut, styled or not: the width is the
	// terminal's, not the colour's.
	want := "○ " + id + "  P2  task  " + long + "  auth\n"
	if r := tess(t, "list"); r.stdout != want {
		t.Errorf("piped: %q, want %q", r.stdout, want)
	}
	if r := tess(t, "list", "--color=always"); unstyled(r.stdout) != want {
		t.Errorf("piped and styled: %q, want %q", unstyled(r.stdout), want)
	}
}

func TestFlatAndTreeTogetherAreRefused(t *testing.T) {
	inInitialisedRepo(t)
	wantError(t, tess(t, "list", "--flat", "--tree", "--json"), "invalid_argument")
	wantError(t, tess(t, "ready", "--flat", "--tree", "--json"), "invalid_argument")
}

func TestBlockedListsShowWhatBlocksEachIssue(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 1)
	gate := newID(t, "Gate")
	at(t, 2)
	other := newID(t, "Other")
	at(t, 3)
	parent := newID(t, "Parent")
	at(t, 4)
	child := newID(t, "Child", "--parent", parent)
	ok[[]any](t, "link", gate, "blocks", parent)
	ok[[]any](t, "link", other, "blocks", parent)
	ok[object](t, "status", other, "done")
	// Other is done, so only Gate is named; Child is blocked by way of
	// its parent. What blocks a row follows it as a note.
	wantPlain(t, tess(t, "list", "--blocked"),
		"◷ "+parent+"  P2  task  Parent  (blocked by "+gate+")",
		"◷ "+child+"  P2  task  Child  (blocked through "+parent+")",
	)
}

func TestAParentListedAfterItsChildStillSortsByTheChild(t *testing.T) {
	inInitialisedRepo(t)
	at(t, 1)
	alone := newID(t, "Alone", "-p", "1")
	at(t, 2)
	parent := newID(t, "Parent", "-p", "4")
	at(t, 3)
	late := newID(t, "Late child", "--parent", parent, "-p", "3")
	at(t, 4)
	early := newID(t, "Early child", "--parent", parent, "-p", "0")
	// The parent is itself a result, last in list order, but its group's
	// best result is the p0 child, so the group leads.
	wantPlain(t, tess(t, "list", "--tree"),
		"◷ "+parent+"  P4  task  Parent",
		"  ○ "+early+"  P0  task  Early child",
		"  ○ "+late+"  P3  task  Late child",
		"○ "+alone+"  P1  task  Alone",
	)
}

func TestReadyWithNothingReadySaysSoOnATerminalAndIsSilentWhenPiped(t *testing.T) {
	inInitialisedRepo(t)
	held := newID(t, "Held")
	ok[object](t, "status", held, "held", "-r", "later")

	r := onTTY(t, "ready")
	if r.code != 0 || r.stdout != "" {
		t.Errorf("on a terminal: exit %d, stdout %q, want 0 and nothing", r.code, r.stdout)
	}
	lines := strings.Split(strings.TrimSuffix(r.stderr, "\n"), "\n")
	if len(lines) != 2 || lines[0] != "no ready issues" || !strings.HasPrefix(lines[1], "hint: ") || !strings.Contains(lines[1], "tess list") {
		t.Errorf("on a terminal stderr is %q, want `no ready issues` and one hint line naming tess list", r.stderr)
	}

	if r := tess(t, "ready"); r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Errorf("piped: exit %d, stdout %q, stderr %q, want 0 and nothing", r.code, r.stdout, r.stderr)
	}
	// JSON is the result alone, terminal or not.
	if r := onTTY(t, "ready", "--json"); strings.TrimSpace(r.stdout) != "[]" || r.stderr != "" {
		t.Errorf("--json on a terminal: stdout %q, stderr %q, want [] and nothing", r.stdout, r.stderr)
	}
	// Only ready speaks up: an empty list of anything else is just empty.
	if r := onTTY(t, "list", "--status", "done"); r.stdout != "" || r.stderr != "" {
		t.Errorf("empty list on a terminal: stdout %q, stderr %q, want nothing", r.stdout, r.stderr)
	}
}

func TestReadyWithResultsSaysNothingOnStderr(t *testing.T) {
	newProject(t)
	if r := onTTY(t, "ready"); r.code != 0 || r.stderr != "" || r.stdout == "" {
		t.Errorf("exit %d, stderr %q, stdout %q", r.code, r.stderr, r.stdout)
	}
}
