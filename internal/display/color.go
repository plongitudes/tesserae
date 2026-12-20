package display

import (
	"fmt"
	"github.com/charmbracelet/colorprofile"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// A Mode is a value of --color and of display.color: when to style.
type Mode string

const (
	// ModeAuto styles when stdout is a terminal and the environment does not
	// say otherwise. It is a setting, not an answer: Resolve turns it into
	// one of the other two.
	ModeAuto   Mode = "auto"
	ModeNever  Mode = "never"
	ModeAlways Mode = "always"
)

// Modes is the values of --color and display.color, the default first.
var Modes = []Mode{ModeAuto, ModeNever, ModeAlways}

// ParseMode reads a WHEN: auto, never or always, exactly.
func ParseMode(s string) (Mode, bool) {
	for _, m := range Modes {
		if s == string(m) {
			return m, true
		}
	}
	return "", false
}

// Resolve decides whether to style, and returns ModeNever or ModeAlways. The
// precedence is display.md's, "Colour on and off": the flag, then the
// environment, then the user config file, then the default.
//
//   - flag is the value of --color, empty when it was not given. never and
//     always are final. auto is a decision too: it sets the file's value
//     aside, as ripgrep's does. Anything else is an error.
//   - A non-empty NO_COLOR means never; otherwise a non-empty CLICOLOR_FORCE
//     means always. NO_COLOR wins when both are set, which is what
//     no-color.org and colorprofile do.
//   - fromConfig is display.color from the user config file, empty when there
//     is none. A value that is not a WHEN counts as absent, as the whole file
//     does when it cannot be used (acceptance/README.md, "Loop 3"); reporting
//     it is doctor's work, not an error on every command.
//   - Otherwise auto: style when stdout is a terminal.
//
// The environment is read here and not through colorprofile.Detect, which was
// the first plan: it parses both variables as booleans, so NO_COLOR=yes would
// not count, and under NO_COLOR it keeps bold and faint, where display.md
// says never "strips every attribute, bold and faint included". It also asks
// terminfo how many colours there are, which the sixteen palette colours
// never need to know.
func Resolve(flag string, env func(string) string, fromConfig string, stdoutIsTTY bool) (Mode, error) {
	setting := ModeAuto
	fromFlag := flag != ""
	if fromFlag {
		m, ok := ParseMode(flag)
		if !ok {
			return "", fmt.Errorf("--color %q is not one of auto, never, always", flag)
		}
		setting = m
	}
	if setting != ModeAuto {
		return setting, nil
	}

	if env != nil {
		if env("NO_COLOR") != "" {
			return ModeNever, nil
		}
		if env("CLICOLOR_FORCE") != "" {
			return ModeAlways, nil
		}
	}

	if !fromFlag {
		if m, ok := ParseMode(fromConfig); ok && m != ModeAuto {
			return m, nil
		}
	}

	if stdoutIsTTY {
		return ModeAlways, nil
	}
	return ModeNever, nil
}

// Depth is how many colours the terminal has, read from the environment
// alone (TERM, COLORTERM and their kin; colorprofile.Env) and never by
// asking the terminal, which can stall. It is at least the sixteen ANSI
// colours: whether to style at all is Resolve's decision, already made by
// the time a Styler is built, and a profile below ANSI would strip the
// names too, which --color=always into a pipe must not do (the acceptance
// scripts look for the escapes). The profile only decides what an exact
// colour from a theme file becomes (display.md, "Theme"; tess-sy6).
func Depth(environ []string) colorprofile.Profile {
	return max(colorprofile.Env(environ), colorprofile.ANSI)
}

// ansiColors is the palette: the sixteen ANSI colours by the names a theme
// uses. These are indexes into the terminal's own palette, never fixed
// colours (principle 5).
var ansiColors = map[string]color.Color{
	"black":          lipgloss.Black,
	"red":            lipgloss.Red,
	"green":          lipgloss.Green,
	"yellow":         lipgloss.Yellow,
	"blue":           lipgloss.Blue,
	"magenta":        lipgloss.Magenta,
	"cyan":           lipgloss.Cyan,
	"white":          lipgloss.White,
	"bright-black":   lipgloss.BrightBlack,
	"bright-red":     lipgloss.BrightRed,
	"bright-green":   lipgloss.BrightGreen,
	"bright-yellow":  lipgloss.BrightYellow,
	"bright-blue":    lipgloss.BrightBlue,
	"bright-magenta": lipgloss.BrightMagenta,
	"bright-cyan":    lipgloss.BrightCyan,
	"bright-white":   lipgloss.BrightWhite,
}

// A Styler turns a role and a text into what is written: the text wrapped in
// the role's escape sequences, or the text itself when styling is off. Plain
// output is styled output minus the escapes (principle 2), so a Styler never
// adds, removes or moves a character.
type Styler struct {
	// styles holds only the roles that have a look. A role that is missing
	// is the default foreground and is written as it is.
	styles map[Role]lipgloss.Style
}

// NewStyler builds the styles of a theme for a resolved mode. Under
// ModeNever every role is plain. ModeAuto is not an answer (see Resolve) and
// is treated as never: a Styler cannot see a terminal, and escape codes in a
// pipe are the worse mistake.
//
// A colour is a foreground or faint, never both: no span is both dimmed and
// coloured (docs/research/2026-12-cli-tui-shared-language.md). Bold is on the
// heading role and nowhere else, there is no italic, and no background is
// set or asked for.
//
// depth is how many colours the terminal has (Depth). An ANSI name is an
// index into the terminal's palette and passes through at any depth; an
// exact colour from a theme file is converted to the nearest the terminal
// has, so a hex value on a 256-colour terminal is a 256-colour code and not
// a 24-bit sequence the terminal would guess at (tess-sy6).
func NewStyler(theme Theme, mode Mode, depth colorprofile.Profile) Styler {
	s := Styler{styles: map[Role]lipgloss.Style{}}
	if mode != ModeAlways {
		return s
	}
	for role, c := range theme.Colors {
		// Lip Gloss turns tabs into four spaces unless told not to, which
		// would make styled and plain output different texts.
		style := lipgloss.NewStyle().TabWidth(lipgloss.NoTabConversion)
		styled := false
		if c.Name == ColorFaint {
			style, styled = style.Faint(true), true
		} else if fg, ok := ansiColors[c.Name]; ok {
			style, styled = style.Foreground(fg), true
		} else if c.Exact != "" {
			if fg := depth.Convert(lipgloss.Color(c.Exact)); fg != nil {
				style, styled = style.Foreground(fg), true
			}
		}
		if role == RoleHeading {
			style, styled = style.Bold(true), true
		}
		if styled {
			s.styles[role] = style
		}
	}
	return s
}

// Render returns text as the role looks. The result with its escape
// sequences removed is always text.
func (s Styler) Render(role Role, text string) string {
	style, ok := s.styles[role]
	if !ok || text == "" {
		return text
	}
	// Line by line: given a block, Lip Gloss pads every line with spaces to
	// the width of the longest, and those spaces would be characters the
	// plain output does not have.
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = style.Render(line)
		}
	}
	return strings.Join(lines, "\n")
}
