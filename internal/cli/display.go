package cli

import (
	"os"
	"runtime"

	"github.com/charmbracelet/x/term"

	"github.com/plongitudes/tesserae/internal/display"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// This file is the one place a run decides how it shows issues to a person
// (display.md, "Colour on and off" and "User config"): whether to style, in
// which symbol set, and how wide. Commands render through a.view and ask
// a.width; none of them reads --color, NO_COLOR or the config file itself.

// defaultWidth is the width of a terminal whose width cannot be read
// (display.md, "Width").
const defaultWidth = 80

// defaultHeight is the height of a terminal whose height cannot be read.
const defaultHeight = 24

// plainView is the renderer before the command line has been read, and for
// --json: nothing styled, the default symbols.
func plainView() display.Renderer {
	theme := display.DefaultTheme()
	return display.Renderer{Styler: display.NewStyler(theme, display.ModeNever, display.Depth(nil)), Theme: theme, Set: display.SetUnicode}
}

// setUpDisplay builds the renderer for this run from the --color flag, the
// environment, the user config file and whether stdout is a terminal, in
// that order of precedence (display.Resolve). It runs once, before any
// command's body.
//
// A config file that is missing or cannot be used counts as absent and is
// not an error here: LoadConfig then gives the zero Config, and saying what
// is wrong with the file is doctor's work (acceptance/README.md, "Loop 3").
// Only a bad --color is refused, as the command-line error it is.
//
// --json is never styled, whatever the flag says. Its output does not go
// through the renderer at all; the plain Styler is so that nothing a later
// change routes through a.view can put an escape sequence in it either. The
// flag is still checked: a bad value is a bad value in any output mode.
func (a *app) setUpDisplay() error {
	var cfg display.Config
	theme := display.DefaultTheme()
	if path, ok := display.ConfigPath(runtime.GOOS, os.Getenv); ok {
		cfg, _ = display.LoadConfig(path)
		if cfg.Theme != "" {
			// A theme file that is missing or cannot be used is the built-in
			// theme, and a bad entry in one is the built-in look for that
			// entry; doctor says which (display.md, "Theme"; tess-sy6).
			theme, _, _ = display.LoadTheme(display.ThemePath(path, cfg.Theme))
		}
	}
	mode, err := display.Resolve(a.color, os.Getenv, string(cfg.Color), a.tty)
	if err != nil {
		return usage("%s", err)
	}
	// stderr follows the same flag, environment and file, with its own
	// terminal test: an error in a terminal is coloured while one into a
	// pipe or a log is plain, whatever stdout is (display.md, "Colour on
	// and off", 2026-12-13).
	errMode, _ := display.Resolve(a.color, os.Getenv, string(cfg.Color), isTerminal(a.stderr))
	if a.json {
		mode, errMode = display.ModeNever, display.ModeNever
	}
	set := cfg.Symbols
	if set == "" {
		set = display.SetUnicode
	}
	depth := display.Depth(os.Environ())
	a.view = display.Renderer{Styler: display.NewStyler(theme, mode, depth), Theme: theme, Set: set}
	a.errs = display.NewStyler(theme, errMode, depth)
	return nil
}

// width is the width the forms are laid out to: the terminal's when stdout
// is one, 80 when that cannot be read, and zero, which cuts nothing, when
// stdout is not a terminal (display.md, "Width"). It follows the terminal
// and not the colour: --color=always into a pipe styles whole titles.
func (a *app) width() int {
	if !a.tty {
		return 0
	}
	if a.columns > 0 {
		return a.columns
	}
	if f, ok := a.stdout.(*os.File); ok {
		// x/term is the module Lip Gloss and colorprofile read the terminal
		// through; the standard library has no way to ask for the size.
		if w, _, err := term.GetSize(f.Fd()); err == nil && w > 0 {
			return w
		}
	}
	return defaultWidth
}

// height is the terminal's height in lines when stdout is one, 24 when that
// cannot be read, and zero when stdout is not a terminal.
func (a *app) height() int {
	if !a.tty {
		return 0
	}
	if a.lines > 0 {
		return a.lines
	}
	if f, ok := a.stdout.(*os.File); ok {
		if _, h, err := term.GetSize(f.Fd()); err == nil && h > 0 {
			return h
		}
	}
	return defaultHeight
}

// shown is an issue as the forms take it. The list forms need only what a
// listed issue carries; links, texts and comments are the long form's and
// are filled in by show.
func shown(issue tracker.Issue) display.Issue {
	d := display.Issue{
		ID:        issue.ID,
		Title:     issue.Title,
		Type:      issue.Type,
		Status:    display.Status(issue.Status),
		Priority:  issue.Priority,
		Labels:    issue.Labels,
		Due:       issue.DueAt,
		Created:   issue.CreatedAt,
		CreatedBy: issue.CreatedBy,
		Updated:   issue.UpdatedAt,
	}
	if issue.StatusReason != nil {
		d.Reason = *issue.StatusReason
	}
	if issue.Assignee != nil {
		d.Assignee = *issue.Assignee
	}
	if issue.Owner != nil {
		d.Owner = *issue.Owner
	}
	d.Retired = issue.RetiredAt
	return d
}
