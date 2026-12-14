package cli

import (
	"fmt"
	"io"

	"github.com/plongitudes/tesserae/internal/display"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// writeLine writes an issue a command has changed as `<symbol> <id>
// <title>`: the short form and the title (display.Renderer.Named). The
// symbols were a table of this package's own until the display package had
// them (tess-ddg); that table still had the three glyphs display.md
// replaced, so a held issue was one symbol here and another in a list.
func (a *app) writeLine(w io.Writer, issue tracker.Issue) {
	fmt.Fprintln(w, a.view.Named(shown(issue)))
}

// words is a line that is only words, as the Styler writes it: a
// confirmation, a note, an error. The text role is the default foreground,
// so this adds nothing today; it is what keeps such a line the theme's to
// draw and not this package's (display.md, "Roles").
func (a *app) words(format string, args ...any) string {
	return a.view.Styler.Render(display.RoleText, fmt.Sprintf(format, args...))
}

// errWords is words for a line that goes to stderr, styled by stderr's own
// terminal (display.md, "Colour on and off").
func (a *app) errWords(format string, args ...any) string {
	return a.errs.Render(display.RoleText, fmt.Sprintf(format, args...))
}
