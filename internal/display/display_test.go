package display

import (
	"github.com/charmbracelet/colorprofile"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/plongitudes/tesserae/internal/tracker"
)

// sgr matches one Select Graphic Rendition sequence and captures its
// parameters, so a test can say which attributes a role was given.
var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// attrs returns every SGR parameter in s, in order. A reset (`ESC[m`) has no
// parameters and adds nothing.
func attrs(s string) []string {
	var out []string
	for _, m := range sgr.FindAllStringSubmatch(s, -1) {
		if m[1] == "" {
			continue
		}
		out = append(out, strings.Split(m[1], ";")...)
	}
	return out
}

func TestRolesAreListedOnceAndAllThemed(t *testing.T) {
	theme := DefaultTheme()
	seen := map[Role]bool{}
	for _, r := range Roles {
		if seen[r] {
			t.Errorf("role %q is listed twice", r)
		}
		seen[r] = true
		if _, ok := theme.Colors[r]; !ok {
			t.Errorf("role %q has no entry in the theme", r)
		}
	}
	for r := range theme.Colors {
		if !seen[r] {
			t.Errorf("the theme colours %q, which is not a role", r)
		}
	}
	// display.md, "Roles": the content roles and the six reserved chrome roles.
	for _, want := range []Role{
		"text", "dim",
		"status.ready", "status.waiting", "status.in-progress", "status.pending-review", "status.held", "status.done", "status.omit",
		"priority.0", "title.workable", "title.unworkable", "type", "label", "heading", "field", "body", "meta", "context",
		"ok", "info", "warn", "fail", "fix", "diff.removed", "diff.added",
		"selection", "selection.unfocused", "frame.focused", "frame.unfocused", "match", "hint",
	} {
		if !seen[want] {
			t.Errorf("role %q of display.md is missing", want)
		}
	}
	if len(Roles) != 32 {
		t.Errorf("%d roles, display.md names 32", len(Roles))
	}
}

func TestThemeColoursAreNamesNeverHex(t *testing.T) {
	names := []string{"default", "faint", "black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
		"bright-black", "bright-red", "bright-green", "bright-yellow", "bright-blue", "bright-magenta", "bright-cyan", "bright-white"}
	for role, c := range DefaultTheme().Colors {
		if !slices.Contains(names, c.Name) {
			t.Errorf("%s: colour %q is not an ANSI name, default or faint", role, c.Name)
		}
		if c.Exact != "" {
			t.Errorf("%s: the built-in theme fixes no exact colour, got %q", role, c.Exact)
		}
	}
}

func TestBuiltInLooks(t *testing.T) {
	// The table in display.md, "Roles". status.done and status.omit are the
	// one place this differs from the table; see the comment on DefaultTheme.
	want := map[Role]string{
		RoleText: "default", RoleDim: "faint",
		RoleStatusReady: "green", RoleStatusWaiting: "yellow", RoleStatusInProgress: "cyan",
		RoleStatusPendingReview: "magenta", RoleStatusHeld: "blue",
		RoleStatusDone: "default", RoleStatusOmit: "default",
		RolePriority0: "red", RoleTitleWorkable: "default", RoleTitleUnworkable: "faint",
		RoleType: "faint", RoleLabel: "faint", RoleHeading: "default", RoleField: "faint",
		RoleBody: "default", RoleMeta: "faint", RoleContext: "faint",
		RoleOK: "green", RoleInfo: "blue", RoleWarn: "yellow", RoleFail: "red", RoleFix: "faint",
		RoleDiffRemoved: "red", RoleDiffAdded: "green",
	}
	theme := DefaultTheme()
	for role, name := range want {
		if got := theme.Colors[role].Name; got != name {
			t.Errorf("%s: colour %q, want %q", role, got, name)
		}
	}
}

func TestRenderAlwaysEmitsSGRForEveryRoleWithALook(t *testing.T) {
	theme := DefaultTheme()
	s := NewStyler(theme, ModeAlways, Depth(nil))
	for _, role := range Roles {
		got := s.Render(role, "x")
		hasLook := theme.Colors[role].Name != "default" || role == RoleHeading
		if hasLook && !sgr.MatchString(got) {
			t.Errorf("%s: no SGR sequence in %q", role, got)
		}
		if !hasLook && got != "x" {
			t.Errorf("%s: default foreground should be the text itself, got %q", role, got)
		}
	}
}

func TestRenderAlwaysUsesThePaletteCodes(t *testing.T) {
	s := NewStyler(DefaultTheme(), ModeAlways, Depth(nil))
	for role, code := range map[Role]string{
		RoleStatusReady: "32", RoleStatusWaiting: "33", RoleStatusInProgress: "36",
		RoleStatusPendingReview: "35", RoleStatusHeld: "34", RolePriority0: "31",
		RoleOK: "32", RoleInfo: "34", RoleWarn: "33", RoleFail: "31",
		RoleDim: "2", RoleHeading: "1",
	} {
		if got := attrs(s.Render(role, "x")); !slices.Equal(got, []string{code}) {
			t.Errorf("%s: SGR parameters %v, want [%s]", role, got, code)
		}
	}
}

func TestRenderNeverEmitsNothing(t *testing.T) {
	// Auto is not a resolved mode; a Styler given it stays plain rather than
	// guess at a terminal it cannot see.
	for _, mode := range []Mode{ModeNever, ModeAuto} {
		s := NewStyler(DefaultTheme(), mode, Depth(nil))
		for _, role := range Roles {
			if got := s.Render(role, "some text"); got != "some text" {
				t.Errorf("%s under %s: %q, want the text unchanged", role, mode, got)
			}
		}
	}
}

func TestBoldOnlyOnHeading(t *testing.T) {
	s := NewStyler(DefaultTheme(), ModeAlways, Depth(nil))
	for _, role := range Roles {
		bold := slices.Contains(attrs(s.Render(role, "x")), "1")
		if bold != (role == RoleHeading) {
			t.Errorf("%s: bold is %v", role, bold)
		}
	}
}

func TestNoItalicAnywhere(t *testing.T) {
	s := NewStyler(DefaultTheme(), ModeAlways, Depth(nil))
	for _, role := range Roles {
		if slices.Contains(attrs(s.Render(role, "x")), "3") {
			t.Errorf("%s: italic", role)
		}
	}
}

func TestFaintWhereTheDesignPutsIt(t *testing.T) {
	s := NewStyler(DefaultTheme(), ModeAlways, Depth(nil))
	faint := func(r Role) bool { return slices.Contains(attrs(s.Render(r, "x")), "2") }

	for _, r := range []Role{RoleDim, RoleTitleUnworkable, RoleType, RoleLabel, RoleField, RoleMeta, RoleContext, RoleFix} {
		if !faint(r) {
			t.Errorf("%s should be faint", r)
		}
	}
	// Principle 3: the symbol and the ID are never dimmed. The symbol is
	// drawn in its status role and the ID in text.
	for _, st := range Statuses {
		if r := StatusRole(st); faint(r) {
			t.Errorf("%s is faint; a status role never is", r)
		}
	}
	for _, r := range []Role{RoleText, RoleTitleWorkable, RolePriority0, RoleBody} {
		if faint(r) {
			t.Errorf("%s is faint", r)
		}
	}
}

func TestNoSpanIsBothDimmedAndColoured(t *testing.T) {
	s := NewStyler(DefaultTheme(), ModeAlways, Depth(nil))
	for _, role := range Roles {
		if got := attrs(s.Render(role, "x")); len(got) > 1 {
			t.Errorf("%s carries more than one attribute: %v", role, got)
		}
	}
}

func TestPlainIsStyledMinusTheEscapes(t *testing.T) {
	s := NewStyler(DefaultTheme(), ModeAlways, Depth(nil))
	for _, text := range []string{"x", "", "two words", "a\ttab", "  padded  ", "one\ntwo", "◐ tess-ydo", "trailing\n",
		"short\na much longer line\n\n  indented\n", "\n", "crlf\r\nline"} {
		for _, role := range Roles {
			if got := ansi.Strip(s.Render(role, text)); got != text {
				t.Errorf("%s: stripped %q, want %q", role, got, text)
			}
		}
	}
	if got := s.Render(RoleStatusReady, ""); got != "" {
		t.Errorf("empty text rendered as %q", got)
	}
}

// An exact colour from a theme file is written at the terminal's depth
// (display.md, "Theme"; tess-sy6): 24-bit where the environment says the
// terminal has it, the nearest of 256 or of 16 where it does not. A name
// is an index into the palette and is the same at every depth. With no
// environment at all the depth is the sixteen ANSI colours, never less.
func TestAnExactColourIsDownsampledToTheTerminalsDepth(t *testing.T) {
	theme := DefaultTheme()
	theme.Colors[RoleStatusReady] = Color{Exact: "#ff8000"}
	theme.Colors[RoleStatusHeld] = Color{Exact: "208"}
	truecolor := Depth([]string{"TERM=xterm-256color", "COLORTERM=truecolor"})
	cases := []struct {
		name  string
		depth colorprofile.Profile
		role  Role
		want  []string
	}{
		{"hex at truecolor", truecolor, RoleStatusReady, []string{"38", "2", "255", "128", "0"}},
		{"hex at 256", Depth([]string{"TERM=xterm-256color"}), RoleStatusReady, []string{"38", "5", "208"}},
		{"hex at 16", Depth([]string{"TERM=xterm"}), RoleStatusReady, []string{"91"}},
		{"index at truecolor", truecolor, RoleStatusHeld, []string{"38", "5", "208"}},
		{"index at 16", Depth(nil), RoleStatusHeld, []string{"91"}},
		{"a name at 16", Depth(nil), RoleStatusWaiting, []string{"33"}},
		{"a name at truecolor", truecolor, RoleStatusWaiting, []string{"33"}},
	}
	for _, c := range cases {
		got := NewStyler(theme, ModeAlways, c.depth).Render(c.role, "x")
		if !slices.Equal(attrs(got), c.want) {
			t.Errorf("%s: got %q (%v), want %v", c.name, got, attrs(got), c.want)
		}
	}
	if d := Depth([]string{"TERM=dumb"}); d != colorprofile.ANSI {
		t.Errorf("a dumb terminal's depth is %v, want ANSI: whether to style is decided elsewhere", d)
	}
}

func TestParseColorReadsTheThreeForms(t *testing.T) {
	for _, ok := range []string{"red", "bright-blue", "default", "faint", "#00FF00", "0", "255"} {
		if _, got := ParseColor(ok); !got {
			t.Errorf("%q should be a colour", ok)
		}
	}
	for _, bad := range []string{"", "chartreuse", "#0f0", "#00ff0000", "256", "-1", "07", "FF0000"} {
		if c, got := ParseColor(bad); got {
			t.Errorf("%q should not be a colour, got %+v", bad, c)
		}
	}
	if c, _ := ParseColor("#00FF00"); c.Exact != "#00ff00" || c.String() != "#00ff00" {
		t.Errorf("hex is kept lower-case, got %+v", c)
	}
}

func TestAnUnknownRoleOrColourIsPlainText(t *testing.T) {
	theme := DefaultTheme()
	theme.Colors[RoleLabel] = Color{Name: "chartreuse"}
	s := NewStyler(theme, ModeAlways, Depth(nil))
	if got := s.Render(RoleLabel, "x"); got != "x" {
		t.Errorf("unknown colour name: %q", got)
	}
	if got := s.Render(Role("no.such.role"), "x"); got != "x" {
		t.Errorf("unknown role: %q", got)
	}
}

func TestStatusRole(t *testing.T) {
	for _, st := range Statuses {
		r := StatusRole(st)
		if r != Role("status."+string(st)) || !slices.Contains(Roles, r) {
			t.Errorf("StatusRole(%q) = %q", st, r)
		}
	}
	if r := StatusRole("tombstone"); r != RoleText {
		t.Errorf("an unknown status is %q, want text", r)
	}
}

func TestStatusesAreTheTrackers(t *testing.T) {
	var got []string
	for _, st := range Statuses {
		got = append(got, string(st))
	}
	if !slices.Equal(got, tracker.DisplayedStatuses) {
		t.Errorf("display statuses %v, tracker displays %v", got, tracker.DisplayedStatuses)
	}
}

func TestSymbolSetsAreComplete(t *testing.T) {
	theme := DefaultTheme()
	if !slices.Equal(Sets, []Set{SetUnicode, SetASCII, SetNerdFont}) {
		t.Fatalf("sets: %v", Sets)
	}
	for _, set := range Sets {
		seen := map[string]Status{}
		for _, st := range Statuses {
			g := theme.Symbol(set, st)
			if g == "" {
				t.Errorf("%s has no symbol for %s", set, st)
				continue
			}
			if other, dup := seen[g]; dup {
				t.Errorf("%s: %s and %s share %q", set, other, st, g)
			}
			seen[g] = st
			if n := len([]rune(g)); n != 1 {
				t.Errorf("%s/%s: %q is %d runes, want one", set, st, g, n)
			}
		}
		if len(theme.Symbols[set]) != len(Statuses) {
			t.Errorf("%s has %d symbols for %d statuses", set, len(theme.Symbols[set]), len(Statuses))
		}
	}
}

func TestSymbolTables(t *testing.T) {
	theme := DefaultTheme()
	for set, want := range map[Set]string{
		SetUnicode: "○◷◐≈⊝✓×",
		SetASCII:   "RWIPHDO",
	} {
		var got strings.Builder
		for _, st := range Statuses {
			got.WriteString(theme.Symbol(set, st))
		}
		if got.String() != want {
			t.Errorf("%s: %q, want %q", set, got.String(), want)
		}
	}
	for _, st := range Statuses {
		g := theme.Symbol(SetASCII, st)
		if g[0] > 0x7e || g[0] < 0x21 {
			t.Errorf("ascii %s: %q is not printable ASCII", st, g)
		}
		// Nerd Font glyphs live in the Private Use Area; anything else would
		// be a glyph the unicode set could have used.
		r := []rune(theme.Symbol(SetNerdFont, st))[0]
		if r < 0xe000 || r > 0xf8ff {
			t.Errorf("nerd-font %s: U+%04X is outside the Private Use Area", st, r)
		}
	}
}

func TestSymbolFallsBackToUnicode(t *testing.T) {
	theme := DefaultTheme()
	if got := theme.Symbol(Set("emoji"), StatusReady); got != "○" {
		t.Errorf("unknown set: %q", got)
	}
	if got := theme.Symbol(SetUnicode, Status("tombstone")); got != "" {
		t.Errorf("unknown status: %q", got)
	}
}

func TestParseSet(t *testing.T) {
	for _, set := range Sets {
		got, ok := ParseSet(string(set))
		if !ok || got != set {
			t.Errorf("ParseSet(%q) = %q, %v", set, got, ok)
		}
	}
	if _, ok := ParseSet("emoji"); ok {
		t.Error("emoji is not a symbol set")
	}
	if _, ok := ParseSet(""); ok {
		t.Error("the empty string is not a symbol set")
	}
}

func TestParseMode(t *testing.T) {
	for _, m := range []Mode{ModeAuto, ModeNever, ModeAlways} {
		got, ok := ParseMode(string(m))
		if !ok || got != m {
			t.Errorf("ParseMode(%q) = %q, %v", m, got, ok)
		}
	}
	for _, bad := range []string{"", "sometimes", "Always", "ansi"} {
		if _, ok := ParseMode(bad); ok {
			t.Errorf("%q is not a WHEN", bad)
		}
	}
}

// TestResolvePrecedence has a row per line of the precedence table in
// display.md, "Colour on and off": the flag, then the environment, then the
// config file, then auto's terminal check.
func TestResolvePrecedence(t *testing.T) {
	type env map[string]string
	for _, tc := range []struct {
		name   string
		flag   string
		env    env
		config string
		tty    bool
		want   Mode
	}{
		{"the default on a terminal styles", "", nil, "", true, ModeAlways},
		{"the default off a terminal does not", "", nil, "", false, ModeNever},

		{"flag never beats a terminal", "never", nil, "", true, ModeNever},
		{"flag never beats CLICOLOR_FORCE", "never", env{"CLICOLOR_FORCE": "1"}, "", true, ModeNever},
		{"flag never beats the file", "never", nil, "always", true, ModeNever},
		{"flag always beats a pipe", "always", nil, "", false, ModeAlways},
		{"flag always beats NO_COLOR", "always", env{"NO_COLOR": "1"}, "", false, ModeAlways},
		{"flag always beats the file", "always", nil, "never", false, ModeAlways},
		{"flag auto beats the file's always", "auto", nil, "always", false, ModeNever},
		{"flag auto beats the file's never", "auto", nil, "never", true, ModeAlways},
		{"flag auto still heeds NO_COLOR", "auto", env{"NO_COLOR": "1"}, "", true, ModeNever},
		{"flag auto still heeds CLICOLOR_FORCE", "auto", env{"CLICOLOR_FORCE": "1"}, "", false, ModeAlways},

		{"NO_COLOR forbids on a terminal", "", env{"NO_COLOR": "1"}, "", true, ModeNever},
		{"NO_COLOR beats the file", "", env{"NO_COLOR": "1"}, "always", true, ModeNever},
		{"NO_COLOR is any non-empty value", "", env{"NO_COLOR": "0"}, "", true, ModeNever},
		{"an empty NO_COLOR is unset", "", env{"NO_COLOR": ""}, "", true, ModeAlways},
		{"CLICOLOR_FORCE forces through a pipe", "", env{"CLICOLOR_FORCE": "1"}, "", false, ModeAlways},
		{"CLICOLOR_FORCE beats the file", "", env{"CLICOLOR_FORCE": "1"}, "never", false, ModeAlways},
		{"CLICOLOR_FORCE is any non-empty value", "", env{"CLICOLOR_FORCE": "yes"}, "", false, ModeAlways},
		{"an empty CLICOLOR_FORCE is unset", "", env{"CLICOLOR_FORCE": ""}, "", false, ModeNever},
		{"NO_COLOR beats CLICOLOR_FORCE", "", env{"NO_COLOR": "1", "CLICOLOR_FORCE": "1"}, "", true, ModeNever},

		{"the file's never beats a terminal", "", nil, "never", true, ModeNever},
		{"the file's always beats a pipe", "", nil, "always", false, ModeAlways},
		{"the file's auto is the default, on a terminal", "", nil, "auto", true, ModeAlways},
		{"the file's auto is the default, off one", "", nil, "auto", false, ModeNever},
		{"a value the file should not hold counts as absent", "", nil, "sometimes", true, ModeAlways},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.flag, func(k string) string { return tc.env[k] }, tc.config, tc.tty)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestResolveRejectsAnUnknownWhen(t *testing.T) {
	for _, bad := range []string{"sometimes", "Always", "yes", " never"} {
		got, err := Resolve(bad, func(string) string { return "" }, "", true)
		if err == nil {
			t.Errorf("--color=%s resolved to %s, want an error", bad, got)
			continue
		}
		for _, word := range []string{bad, "auto", "never", "always"} {
			if !strings.Contains(err.Error(), word) {
				t.Errorf("error %q does not mention %q", err, word)
			}
		}
	}
}

func TestResolveWithoutAnEnvironment(t *testing.T) {
	got, err := Resolve("", nil, "", true)
	if err != nil || got != ModeAlways {
		t.Errorf("got %s, %v", got, err)
	}
}
