// Package display is how tess shows issues to a person: the roles text
// carries, the one theme that gives each role a look and each status a glyph,
// the symbol sets, and the decision whether to style at all. It implements
// docs/design/display.md; the words are GLOSSARY.md's, "Presentation".
//
// Nothing outside this package styles text. internal/cli (and later the TUI,
// principle 6) says what a piece of text is, a Role, and a Styler says how it
// looks.
package display

// A Role is what a piece of displayed text means, named independently of how
// it looks. Styling is applied to roles, never to text directly.
type Role string

// The content roles (display.md, "Roles"). Every one has a carrier that
// survives without colour (principle 1): a symbol, a word or a position.
const (
	RoleText Role = "text"
	RoleDim  Role = "dim"

	RoleStatusReady         Role = "status.ready"
	RoleStatusWaiting       Role = "status.waiting"
	RoleStatusInProgress    Role = "status.in-progress"
	RoleStatusPendingReview Role = "status.pending-review"
	RoleStatusHeld          Role = "status.held"
	RoleStatusDone          Role = "status.done"
	RoleStatusOmit          Role = "status.omit"

	// RolePriority0 is the one priority with a role: the alarm. Every other
	// P<n> token is RoleText.
	RolePriority0 Role = "priority.0"

	RoleTitleWorkable   Role = "title.workable"
	RoleTitleUnworkable Role = "title.unworkable"

	RoleType    Role = "type"
	RoleLabel   Role = "label"
	RoleHeading Role = "heading"
	RoleField   Role = "field"
	RoleBody    Role = "body"
	RoleMeta    Role = "meta"
	RoleContext Role = "context"

	// The doctor levels, and the fix: line under one.
	RoleOK   Role = "ok"
	RoleInfo Role = "info"
	RoleWarn Role = "warn"
	RoleFail Role = "fail"
	RoleFix  Role = "fix"

	// The runs of a word diff in `show --history`. They borrowed fail and ok
	// until 2026-12-13; a role names a meaning, so a theme can give a diff
	// its own colours (display.md, "Roles").
	RoleDiffRemoved Role = "diff.removed"
	RoleDiffAdded   Role = "diff.added"
)

// The chrome roles: reserved so a theme stays valid when the TUI arrives,
// unused by the CLI. Their looks are the TUI's decision (its own ADR, under
// tess-ydo); until then they are the default foreground.
const (
	RoleSelection          Role = "selection"
	RoleSelectionUnfocused Role = "selection.unfocused"
	RoleFrameFocused       Role = "frame.focused"
	RoleFrameUnfocused     Role = "frame.unfocused"
	RoleMatch              Role = "match"
	RoleHint               Role = "hint"
)

// Roles is every role, content first and then chrome, in the order of
// display.md. A theme has an entry for each.
var Roles = []Role{
	RoleText, RoleDim,
	RoleStatusReady, RoleStatusWaiting, RoleStatusInProgress, RoleStatusPendingReview,
	RoleStatusHeld, RoleStatusDone, RoleStatusOmit,
	RolePriority0,
	RoleTitleWorkable, RoleTitleUnworkable,
	RoleType, RoleLabel, RoleHeading, RoleField, RoleBody, RoleMeta, RoleContext,
	RoleOK, RoleInfo, RoleWarn, RoleFail, RoleFix, RoleDiffRemoved, RoleDiffAdded,
	RoleSelection, RoleSelectionUnfocused, RoleFrameFocused, RoleFrameUnfocused, RoleMatch, RoleHint,
}

// A Status is one of the seven statuses an issue can show. The package keeps
// its own list rather than importing the tracker's so that it stays a leaf the
// TUI can use too; a test holds the two lists equal.
type Status string

const (
	StatusReady         Status = "ready"
	StatusWaiting       Status = "waiting"
	StatusInProgress    Status = "in-progress"
	StatusPendingReview Status = "pending-review"
	StatusHeld          Status = "held"
	StatusDone          Status = "done"
	StatusOmit          Status = "omit"
)

// Statuses is the seven statuses in display order.
var Statuses = []Status{
	StatusReady, StatusWaiting, StatusInProgress, StatusPendingReview, StatusHeld, StatusDone, StatusOmit,
}

// StatusRole is the role a status's symbol (or, in the long form, its word)
// is drawn in. A status that is not one of the seven is plain text.
func StatusRole(s Status) Role {
	for _, known := range Statuses {
		if s == known {
			return Role("status." + string(s))
		}
	}
	return RoleText
}
