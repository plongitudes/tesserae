package display

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The forms (display.md, "Forms"): the three shapes an issue is shown in.
// Short is the symbol and the ID, medium is one aligned row of a list, long
// is the whole issue. Each is a function from issue data and a width to
// lines; nothing here writes, opens a terminal or knows a command. The exact
// plain shapes are fixed by acceptance/README.md, "Loop 3".
//
// One rule holds the file together (principle 2): a line is laid out from
// plain text, measured as plain text, and only then given its roles, and
// padding is written outside the styled spans. So the styled line with its
// escapes removed is the plain line, to the character.

// A Ref is another issue as an issue's display refers to it: enough for the
// short form.
type Ref struct {
	ID     string
	Status Status
}

// A Comment is one comment under an issue.
type Comment struct {
	At     time.Time
	Author string
	Text   string
}

// A Section is a part of the long form the caller has laid out itself, such
// as the history: a heading and its lines, which Long indents as it does its
// own. The lines are written as they are, so a caller that styles them does
// it through the same Styler.
type Section struct {
	Heading string
	Lines   []string
}

// A Row is an issue in a list. Depth is how far in it stands when the list
// is a tree, two spaces a level. A Header is an ancestor shown as context,
// not a result: it keeps the short shape with its title and takes no part in
// the column widths.
//
// A Note is what a list has to say about a result beyond its columns, such
// as what blocks it in `list --blocked` (cli.md: "with their blockers"). It
// follows the row, a gap after whatever the row ends in, in the meta role.
// display.md's medium form has no column for it, so it is not one: it is not
// aligned and a header has none.
type Row struct {
	Issue  Issue
	Depth  int
	Header bool
	Note   string
}

// An Issue is what the forms need to know of an issue. It is this package's
// own type and not the tracker's, so the package stays a leaf (roles.go).
// The zero value of any field but ID, Status, Priority, Type and Title means
// the issue has no such value, and the long form leaves it out.
type Issue struct {
	ID    string
	Title string
	// Type is the tracker's type word; the forms print "feature" as "feat".
	Type string
	// Status is the status as displayed: waiting for an issue that is ready
	// but blocked.
	Status   Status
	Priority int
	// Reason is why the issue is held.
	Reason   string
	Labels   []string
	Owner    string
	Assignee string
	Due      *time.Time
	// Retired is when the issue was retired; nil for a live issue.
	Retired *time.Time

	Created   time.Time
	CreatedBy string
	Updated   time.Time

	Parent         *Ref
	BlockedBy      []Ref
	Blocks         []Ref
	Children       []Ref
	Related        []Ref
	DiscoveredFrom []Ref
	// Discovered is the reverse of DiscoveredFrom: the issues found while
	// working on this one.
	Discovered []Ref

	Description string
	Design      string
	Acceptance  string
	Notes       string
	Comments    []Comment

	// Sections come after Comments and before Tree.
	Sections []Section
	// Tree is the children as rows, for the long form's last section.
	Tree []Row
}

// Workable reports whether a status is one someone can act on now: ready or
// in progress (GLOSSARY.md, "Workable"). It decides the one thing luminance
// encodes (principle 3).
func Workable(s Status) bool { return s == StatusReady || s == StatusInProgress }

// A Renderer draws the forms: a Styler for the roles, and the theme and
// symbol set the status glyphs come from.
type Renderer struct {
	Styler Styler
	Theme  Theme
	Set    Set
}

// titleFloor is the fewest cells a truncated title is left with (display.md,
// "Width").
const titleFloor = 20

// ellipsis marks a title cut to the width. It is written only when a width
// is given, which is only on a terminal.
const ellipsis = "…"

// indentStep is one level of a tree, and the indent of a section's content.
const indentStep = "  "

// gap separates the columns of a medium row and the parts of a headline.
const gap = "  "

func (r Renderer) symbol(s Status) string {
	return r.Styler.Render(StatusRole(s), r.Theme.Symbol(r.Set, s))
}

// Short is the short form: the symbol and the ID, both at full strength.
func (r Renderer) Short(ref Ref) string {
	return r.symbol(ref.Status) + " " + r.Styler.Render(RoleText, ref.ID)
}

// Named is the short form with the title after it: how a command names the
// issue it has just changed, on a line of its own (`tess status`, `tess
// update`, and the issues a change unblocked). It is not a fourth form: the
// reference is the short form, and the title beside it is in its
// workability role, as it is in a medium row. There are no columns, since
// such a line stands alone or in a list of two or three.
func (r Renderer) Named(issue Issue) string {
	return r.Short(Ref{ID: issue.ID, Status: issue.Status}) + " " + r.Styler.Render(titleRole(issue.Status), issue.Title)
}

// reference is the short form inside a long form. Until 2026-12-13 it drew
// the ID's prefix in a faint prefix role, since it repeats on every line;
// principle 3 says the ID is never dimmed, and the human sided with the
// principle (tess-d5i), so a reference is the short form and nothing more.
func (r Renderer) reference(ref Ref) string { return r.Short(ref) }

func priorityToken(p int) string { return fmt.Sprintf("P%d", p) }

func priorityRole(p int) Role {
	if p == 0 {
		return RolePriority0
	}
	return RoleText
}

// typeWord is the type as the forms print it: the tracker's word, but feat
// for feature, so the column stays narrow (display.md, "Forms").
func typeWord(t string) string {
	if t == "feature" {
		return "feat"
	}
	return t
}

func titleRole(s Status) Role {
	if Workable(s) {
		return RoleTitleWorkable
	}
	return RoleTitleUnworkable
}

func labelsText(labels []string) string { return strings.Join(labels, ", ") }

// pad is the spaces that bring a text of the given width up to a column's.
func pad(width, column int) string {
	if width >= column {
		return ""
	}
	return strings.Repeat(" ", column-width)
}

// cut shortens a title to at most limit cells, the ellipsis included.
// x/ansi counts cells by grapheme, so a wide or combining character is
// never split.
func cut(title string, limit int) string {
	if ansi.StringWidth(title) <= limit {
		return title
	}
	return ansi.Truncate(title, limit, ellipsis)
}

// Medium is a flat list in the medium form: a line for each issue, in order.
func (r Renderer) Medium(issues []Issue, width int) []string {
	rows := make([]Row, len(issues))
	for i, issue := range issues {
		rows[i] = Row{Issue: issue}
	}
	return r.Rows(rows, width)
}

// Rows is a list in the medium form, flat or a tree: a line for each row, in
// order. A result is the medium row, `<symbol> <id>  P<n>  <type>  <title>
// <labels>`; a header is `<symbol> <id> <title>`.
//
// The ID, priority and type columns are as wide as their widest value in the
// list, so nothing shifts between rows. The title is padded, to the widest
// title, only on a line where labels follow it, so no line ends in
// whitespace.
//
// width is the terminal's, or zero for no terminal, and then nothing is cut
// (display.md, "Width"). Otherwise the title column takes what the fixed
// columns and the labels leave. When that is less than the floor, 20 cells
// or the widest title if that is less, the labels column goes, for the whole
// list, and the title has its room. The floor holds even then: on a
// terminal too narrow for the fixed columns and 20 cells the line runs over
// and the terminal wraps it, which loses less than a title of three letters.
// "Dropped before the title shrinks further" could also be read as letting
// the title shrink once the labels are gone; a floor that gives way is not a
// floor, so it is not read that way here.
//
// The deepest row's indent is counted for every row, so the columns are the
// same width at every depth and a shallower row merely ends short of the
// edge. The widest note is counted the same way: its cells come out of the
// room before the title's share is worked out, so a noted row still fits.
func (r Renderer) Rows(rows []Row, width int) []string {
	var idW, priorityW, typeW, titleW, labelsW, noteW, depth int
	for _, row := range rows {
		if row.Header {
			continue
		}
		issue := row.Issue
		idW = max(idW, ansi.StringWidth(issue.ID))
		priorityW = max(priorityW, ansi.StringWidth(priorityToken(issue.Priority)))
		typeW = max(typeW, ansi.StringWidth(typeWord(issue.Type)))
		titleW = max(titleW, ansi.StringWidth(issue.Title))
		labelsW = max(labelsW, ansi.StringWidth(labelsText(issue.Labels)))
		noteW = max(noteW, ansi.StringWidth(row.Note))
		depth = max(depth, row.Depth)
	}
	noteRoom := 0
	if noteW > 0 {
		noteRoom = len(gap) + noteW
	}

	// The symbol is one cell in every set (display.md, "Theme").
	fixed := depth*len(indentStep) + 1 + 1 + idW + len(gap) + priorityW + len(gap) + typeW + len(gap)
	titleColumn, withLabels := titleW, labelsW > 0
	if width > 0 {
		floor := min(titleFloor, titleW)
		room := width - fixed - noteRoom
		if withLabels {
			if left := room - len(gap) - labelsW; left >= floor {
				titleColumn = min(titleW, left)
			} else {
				withLabels = false
			}
		}
		if !withLabels {
			titleColumn = min(titleW, max(room, floor))
		}
	}

	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		issue := row.Issue
		indent := strings.Repeat(indentStep, row.Depth)
		if row.Header {
			lines = append(lines, indent+r.header(issue, width-len(indent)))
			continue
		}
		labels := ""
		if withLabels {
			labels = labelsText(issue.Labels)
		}
		title := issue.Title
		if width > 0 {
			limit := titleColumn
			if withLabels && labels == "" {
				// No labels on this line: the title may run through the
				// cells the labels column would have taken.
				limit += len(gap) + labelsW
			}
			if row.Note == "" {
				limit += noteRoom
			}
			title = cut(title, limit)
		}

		id, priority, kind := issue.ID, priorityToken(issue.Priority), typeWord(issue.Type)
		var b strings.Builder
		b.WriteString(indent)
		b.WriteString(r.symbol(issue.Status))
		b.WriteString(" ")
		b.WriteString(r.Styler.Render(RoleText, id))
		b.WriteString(pad(ansi.StringWidth(id), idW) + gap)
		b.WriteString(r.Styler.Render(priorityRole(issue.Priority), priority))
		b.WriteString(pad(ansi.StringWidth(priority), priorityW) + gap)
		b.WriteString(r.Styler.Render(RoleType, kind))
		if title != "" || labels != "" {
			b.WriteString(pad(ansi.StringWidth(kind), typeW) + gap)
			b.WriteString(r.Styler.Render(titleRole(issue.Status), title))
		}
		if labels != "" {
			b.WriteString(pad(ansi.StringWidth(title), titleColumn) + gap)
			b.WriteString(r.Styler.Render(RoleLabel, labels))
		}
		if row.Note != "" {
			b.WriteString(gap + r.Styler.Render(RoleMeta, row.Note))
		}
		lines = append(lines, b.String())
	}
	return lines
}

// header is an ancestor shown as context in a tree: the short form and the
// title, one space apart. Only the title is in the context role: the symbol
// and the ID are never dimmed (principle 3), and the shape, with no priority
// or type, is what says it is not a result. The title is cut to the width
// as a row's is, with the same floor.
func (r Renderer) header(issue Issue, width int) string {
	title := issue.Title
	if width > 0 {
		title = cut(title, max(width-1-1-ansi.StringWidth(issue.ID)-1, titleFloor))
	}
	line := r.Short(Ref{ID: issue.ID, Status: issue.Status})
	if title != "" {
		line += " " + r.Styler.Render(RoleContext, title)
	}
	return line
}

// stamp is how a time is written: UTC, to the second.
func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339) }

// Long is the long form: the headline, the title, the status and the fields
// that have a value, then the sections (display.md, "Forms"; the plain shape is
// acceptance/README.md, "The long form").
//
// width is the terminal's, or zero for no terminal. It wraps the lists of
// references and cuts the titles of the Tree; the title and the texts are
// never cut, a long form being where an issue is read in full, and are left
// for the terminal to wrap.
func (r Renderer) Long(issue Issue, width int) []string {
	// The headline: the medium row's fixed columns, with nothing to align to.
	headline := r.Short(Ref{ID: issue.ID, Status: issue.Status}) + gap +
		r.Styler.Render(priorityRole(issue.Priority), priorityToken(issue.Priority)) + gap +
		r.Styler.Render(RoleType, typeWord(issue.Type))
	if issue.Reason != "" {
		// The status word of a long form is in the status's role; the reason
		// is the person's own text. Held and omit both require one
		// (ADR-0018), so both show it (tess-eu0).
		switch issue.Status {
		case StatusHeld:
			headline += gap + r.Styler.Render(RoleStatusHeld, "held:") + " " + r.Styler.Render(RoleText, issue.Reason)
		case StatusOmit:
			headline += gap + r.Styler.Render(RoleStatusOmit, "omit:") + " " + r.Styler.Render(RoleText, issue.Reason)
		}
	}
	lines := []string{headline, r.Styler.Render(titleRole(issue.Status), issue.Title)}

	// A field is a key and its value, already styled, as one or more lines.
	type field struct {
		key   string
		value []string
	}
	var fields []field
	keyW := 0
	add := func(key string, value ...string) {
		fields = append(fields, field{key, value})
		keyW = max(keyW, len(key))
	}
	text := func(key string, role Role, value string) {
		if value != "" {
			add(key, r.Styler.Render(role, value))
		}
	}
	// A list of references is laid out once the widest key is known, since
	// that is where its lines start.
	type list struct {
		at   int
		refs []Ref
	}
	var lists []list
	refs := func(key string, value []Ref) {
		if len(value) > 0 {
			lists = append(lists, list{len(fields), value})
			add(key)
		}
	}

	// The one field that is always there: the status as a word, so the
	// symbol can be learned from any issue (display.md, "Forms"; tess-85c).
	text("status", StatusRole(issue.Status), string(issue.Status))
	if issue.Parent != nil {
		refs("parent", []Ref{*issue.Parent})
	}
	// Every stored field with a value, in the order of acceptance/README.md
	// "The long form" (tess-eu0).
	text("owner", RoleText, issue.Owner)
	text("assignee", RoleText, issue.Assignee)
	text("labels", RoleLabel, labelsText(issue.Labels))
	if issue.Due != nil {
		text("due", RoleText, stamp(*issue.Due))
	}
	refs("blocked by", issue.BlockedBy)
	refs("blocks", issue.Blocks)
	refs("children", issue.Children)
	refs("related", issue.Related)
	refs("discovered from", issue.DiscoveredFrom)
	refs("discovered", issue.Discovered)
	if !issue.Created.IsZero() {
		created := stamp(issue.Created)
		if issue.CreatedBy != "" {
			created += " by " + issue.CreatedBy
		}
		text("created", RoleMeta, created)
	}
	if !issue.Updated.IsZero() {
		text("updated", RoleMeta, stamp(issue.Updated))
	}
	if issue.Retired != nil {
		text("retired", RoleMeta, stamp(*issue.Retired))
	}

	valueAt := keyW + len(gap)
	for _, l := range lists {
		room := 0
		if width > 0 {
			room = width - valueAt
		}
		fields[l.at].value = r.wrapReferences(l.refs, room)
	}
	if len(fields) > 0 {
		lines = append(lines, "")
	}
	for _, f := range fields {
		for i, value := range f.value {
			if i == 0 {
				lines = append(lines, r.Styler.Render(RoleField, f.key)+pad(len(f.key), valueAt)+value)
			} else {
				lines = append(lines, strings.Repeat(" ", valueAt)+value)
			}
		}
	}

	section := func(heading string, content []string) {
		lines = append(lines, "", r.Styler.Render(RoleHeading, heading))
		for _, line := range content {
			if ansi.Strip(line) == "" {
				// A blank line in a text stays blank: no line ends in
				// whitespace.
				lines = append(lines, "")
				continue
			}
			lines = append(lines, indentStep+line)
		}
	}
	body := func(heading, value string) {
		if value == "" {
			return
		}
		section(heading, r.bodyLines(value))
	}
	body("Description", issue.Description)
	body("Design", issue.Design)
	body("Acceptance", issue.Acceptance)
	body("Notes", issue.Notes)

	if len(issue.Comments) > 0 {
		var content []string
		for _, c := range issue.Comments {
			content = append(content, r.Styler.Render(RoleMeta, stamp(c.At)+" "+c.Author+":"))
			for _, line := range r.bodyLines(c.Text) {
				if line != "" {
					line = indentStep + line
				}
				content = append(content, line)
			}
		}
		section("Comments", content)
	}
	for _, s := range issue.Sections {
		section(s.Heading, s.Lines)
	}
	if len(issue.Tree) > 0 {
		room := 0
		if width > 0 {
			// At least a cell, so that a terminal narrower than the indent
			// still counts as a terminal.
			room = max(width-len(indentStep), 1)
		}
		section("Tree", r.Rows(issue.Tree, room))
	}
	return lines
}

// bodyLines is a text as lines in the body role, without the newlines it
// ends in.
func (r Renderer) bodyLines(text string) []string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		lines[i] = r.Styler.Render(RoleBody, strings.TrimRight(line, " \t\r"))
	}
	return lines
}

// wrapReferences lays a list of references out as lines of at most room
// cells, each reference in the short form and followed by a comma and a
// space, or by the comma alone at the end of a line. It breaks only between
// references, so a symbol never parts from its ID; a reference wider than
// the room has a line to itself and runs over. room zero is no terminal,
// and one line.
func (r Renderer) wrapReferences(refs []Ref, room int) []string {
	var lines []string
	line, lineW := "", 0
	for i, ref := range refs {
		item := r.reference(ref)
		itemW := ansi.StringWidth(item)
		comma := 0
		if i < len(refs)-1 {
			comma = 1
		}
		switch {
		case line == "":
			line, lineW = item, itemW
		case room > 0 && lineW+2+itemW+comma > room:
			lines = append(lines, line+",")
			line, lineW = item, itemW
		default:
			line, lineW = line+", "+item, lineW+2+itemW
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}
