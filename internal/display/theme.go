package display

import (
	"regexp"
	"strconv"
	"strings"
)

// A Color is how a theme says what a role looks like: an ANSI colour name
// (ansiColors), "default" for the terminal's own foreground, or "faint".
// The terminal's palette decides what green is (principle 5).
type Color struct {
	Name string
	// Exact is a fixed colour instead: "#rrggbb" or a 0-255 index, as a
	// theme file may give (display.md, "Theme"; tess-sy6). The built-in theme
	// sets none, since a fixed colour paints over the user's palette, which
	// principle 5 rules out for tess's own look; a person's theme file is
	// that person's choice. It is downsampled to the terminal's depth when
	// styled (Depth). When Exact is set, Name is empty.
	Exact string
}

// String is the colour as a theme file writes it.
func (c Color) String() string {
	if c.Exact != "" {
		return c.Exact
	}
	return c.Name
}

// hexColor is #rrggbb, the one hex form (no shorthand, no alpha): what
// every terminal theme format and the research note's precedents write.
var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ParseColor reads a colour as a theme file writes it: an ANSI name,
// default, faint, #rrggbb, or 0-255.
func ParseColor(s string) (Color, bool) {
	if s == ColorDefault || s == ColorFaint {
		return Color{Name: s}, true
	}
	if _, ok := ansiColors[s]; ok {
		return Color{Name: s}, true
	}
	if hexColor.MatchString(s) {
		return Color{Exact: strings.ToLower(s)}, true
	}
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 255 && s == strconv.Itoa(n) {
		return Color{Exact: s}, true
	}
	return Color{}, false
}

// colorForms is how a bad colour's message names what is allowed.
const colorForms = "an ANSI colour name, default, faint, #rrggbb or 0-255"

const (
	// ColorDefault is the terminal's foreground: no attribute at all.
	ColorDefault = "default"
	// ColorFaint is SGR 2, the one dim tier (principle 3).
	ColorFaint = "faint"
)

// A Set is a symbol set: the glyphs a theme uses for the statuses.
type Set string

const (
	SetUnicode  Set = "unicode"
	SetASCII    Set = "ascii"
	SetNerdFont Set = "nerd-font"
)

// Sets is the symbol sets, the default first. They are the values of
// display.symbols in the user config file.
var Sets = []Set{SetUnicode, SetASCII, SetNerdFont}

// ParseSet reads a display.symbols value.
func ParseSet(s string) (Set, bool) {
	for _, set := range Sets {
		if s == string(set) {
			return set, true
		}
	}
	return "", false
}

// A Theme is the mapping from roles to how they look: a colour for each role
// and a glyph for each status in each symbol set. tess ships one,
// DefaultTheme. It is not a file in v1; this is the shape a theme file will
// load into.
type Theme struct {
	Colors  map[Role]Color
	Symbols map[Set]map[Status]string
}

// Symbol is the glyph for a status in a symbol set. A set the theme does not
// have falls back to unicode, so a caller holding a bad setting still prints
// a symbol; a status that is not one of the seven has none.
func (t Theme) Symbol(set Set, status Status) string {
	glyphs, ok := t.Symbols[set]
	if !ok {
		glyphs = t.Symbols[SetUnicode]
	}
	return glyphs[status]
}

// DefaultTheme is the built-in theme, a fresh value each call so a caller may
// change its copy.
//
// The colours are the "Built-in look" column of the table in display.md,
// "Roles", with one exception. The table gives status.done and status.omit as
// faint; principle 3 of the same document says "the symbol and the ID are
// never dimmed, so the status is the last thing a dim row loses", and the
// issue this was built under (tess-cr6) asks for faint "never on a status
// role". Faint on those two was tried on paper and ruled out by that: a done
// row's title is already dim (it is not workable), and Konsole drops SGR 2
// while kitty blends it to 0.4 opacity (docs/research/2026-12-information-
// design-for-text.md), so a faint symbol is the first thing lost on exactly
// the rows that have nothing else. They are the default foreground here; the
// ✓ and × carry the status. tess-cr6's notes flag the disagreement for a
// human to settle in the document.
//
// Heading has no colour: it is bold, and bold belongs to the role and not to
// the theme ("bold on headings only"), so it is the Styler that adds it.
func DefaultTheme() Theme {
	named := func(name string) Color { return Color{Name: name} }
	return Theme{
		Colors: map[Role]Color{
			RoleText: named(ColorDefault),
			RoleDim:  named(ColorFaint),

			RoleStatusReady:         named("green"),
			RoleStatusWaiting:       named("yellow"),
			RoleStatusInProgress:    named("cyan"),
			RoleStatusPendingReview: named("magenta"),
			RoleStatusHeld:          named("blue"),
			RoleStatusDone:          named(ColorDefault),
			RoleStatusOmit:          named(ColorDefault),

			RolePriority0: named("red"),

			RoleTitleWorkable:   named(ColorDefault),
			RoleTitleUnworkable: named(ColorFaint),

			RoleType:    named(ColorFaint),
			RoleLabel:   named(ColorFaint),
			RoleHeading: named(ColorDefault),
			RoleField:   named(ColorFaint),
			RoleBody:    named(ColorDefault),
			RoleMeta:    named(ColorFaint),
			RoleContext: named(ColorFaint),

			RoleOK:   named("green"),
			RoleInfo: named("blue"),
			RoleWarn: named("yellow"),
			RoleFail: named("red"),
			RoleFix:  named(ColorFaint),

			RoleDiffRemoved: named("red"),
			RoleDiffAdded:   named("green"),

			RoleSelection:          named(ColorDefault),
			RoleSelectionUnfocused: named(ColorDefault),
			RoleFrameFocused:       named(ColorDefault),
			RoleFrameUnfocused:     named(ColorDefault),
			RoleMatch:              named(ColorDefault),
			RoleHint:               named(ColorDefault),
		},
		Symbols: map[Set]map[Status]string{
			// None of these has the Unicode Emoji property, so no terminal
			// substitutes a colour emoji or a double cell (display.md, "Theme").
			SetUnicode: {
				StatusReady:         "○", // U+25CB
				StatusWaiting:       "◷", // U+25F7
				StatusInProgress:    "◐", // U+25D0
				StatusPendingReview: "≈", // U+2248
				StatusHeld:          "⊝", // U+229D
				StatusDone:          "✓", // U+2713
				StatusOmit:          "×", // U+00D7
			},
			// The first letter of each status, upper case (tess-hwz,
			// 2026-12-20). The first draft was punctuation, o w > ~ = x -,
			// and its pairs confused: ~ (pending-review) and - (omit) read
			// alike, and across sets = looked like ≈ (unicode pending-review)
			// while x looked like × (unicode omit), so a reader who saw both
			// sets learned two meanings for one shape. Letters share no shape
			// with the unicode glyphs and are told apart at a glance.
			SetASCII: {
				StatusReady:         "R",
				StatusWaiting:       "W",
				StatusInProgress:    "I",
				StatusPendingReview: "P",
				StatusHeld:          "H",
				StatusDone:          "D",
				StatusOmit:          "O",
			},
			// Chosen here (display.md leaves them "chosen when built"). All
			// seven are from the Font Awesome block of the Private Use Area,
			// U+F000 to U+F2E0, which Nerd Fonts has kept at the same code
			// points through v2 and v3; the Material Design block, which has
			// closer matches for some, moved in v3 and would show as tofu on
			// one side or the other. Each keeps the shape of its unicode twin
			// where Font Awesome has one. Written as escapes because most
			// editors and every diff viewer without a Nerd Font show these as
			// identical boxes.
			SetNerdFont: {
				StatusReady:         "\uf10c", // nf-fa-circle_o: an empty circle, as ○
				StatusWaiting:       "\uf017", // nf-fa-clock_o: a clock face, as ◷
				StatusInProgress:    "\uf042", // nf-fa-adjust: a half-filled circle, as ◐
				StatusPendingReview: "\uf06e", // nf-fa-eye: someone has to look
				StatusHeld:          "\uf04c", // nf-fa-pause
				StatusDone:          "\uf00c", // nf-fa-check, as ✓
				StatusOmit:          "\uf00d", // nf-fa-times, as ×
			},
		},
	}
}
