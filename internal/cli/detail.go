package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/plongitudes/tesserae/internal/display"
	"github.com/plongitudes/tesserae/internal/textdiff"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// stamp is how plain output writes a time.
func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339) }

// lookup finds another issue an issue's display refers to, by its whole ID.
type lookup func(id string) (tracker.Issue, error)

// long is an issue as the long form takes it (display.md, "Forms"): what
// the list forms show, its texts, its links as references, its comments,
// and the Tree. The issues it refers to are looked up, since a reference is
// drawn with the symbol of the other issue's status and a Tree row is the
// other issue's medium row; the links themselves carry only IDs.
//
// The Tree is the children, one level, whenever there are any. With --tree
// it is everything that hangs off the issue instead: blockers, then
// children, nested, and theirs in turn (cli.md, "Output"). A blocker is a
// row like any other and says in its note what it blocks, which is the row
// it stands under; before the forms it was marked `blocked by` in front,
// where the symbol now has to be. An issue asked for with --tree and with
// nothing under it says so, as it always has: silence would not tell a
// person the flag was heard.
//
// With the history, the comments are shown in it, where they fall, and have
// no section of their own (ADR-0013).
//
// The contract's long form has no place for the owner, the retirement time,
// the issues discovered from this one, the status a hold replaced, the
// reason of an omit, or the word "blocked"; they are in --json and --field,
// and no longer in plain output (tess-eu0 asks whether they should be).
func (a *app) long(issue tracker.Issue, look lookup) (display.Issue, error) {
	d := shown(issue)
	d.Description, d.Design, d.Acceptance, d.Notes = issue.Description, issue.Design, issue.AcceptanceCriteria, issue.Notes

	// The issues a list of links names, in display order: a list's order,
	// by priority, then age, then ID (acceptance/README.md, "The long
	// form"). The links come by ID, which is the order --json keeps.
	others := func(ids []string) ([]tracker.Issue, error) {
		issues := make([]tracker.Issue, 0, len(ids))
		for _, id := range ids {
			other, err := look(id)
			if err != nil {
				return nil, err
			}
			issues = append(issues, other)
		}
		slices.SortStableFunc(issues, func(x, y tracker.Issue) int {
			return cmp.Or(cmp.Compare(x.Priority, y.Priority), x.CreatedAt.Compare(y.CreatedAt), cmp.Compare(x.ID, y.ID))
		})
		return issues, nil
	}
	refs := func(ids []string) ([]display.Ref, error) {
		issues, err := others(ids)
		var refs []display.Ref
		for _, other := range issues {
			refs = append(refs, display.Ref{ID: other.ID, Status: display.Status(other.Status)})
		}
		return refs, err
	}
	if issue.Parent != nil {
		parent, err := refs([]string{*issue.Parent})
		if err != nil {
			return d, err
		}
		d.Parent = &parent[0]
	}
	if links := issue.Links; links != nil {
		for _, list := range []struct {
			to  *[]display.Ref
			ids []string
		}{
			{&d.BlockedBy, links.BlockedBy},
			{&d.Blocks, links.Blocks},
			{&d.Children, links.Children},
			{&d.Related, links.Related},
			{&d.DiscoveredFrom, links.DiscoveredFrom},
		} {
			var err error
			if *list.to, err = refs(list.ids); err != nil {
				return d, err
			}
		}
	}

	// The tree is nil unless it was asked for.
	switch tree := issue.Tree; {
	case tree != nil:
		rows, err := treeRows(*tree, 0, look)
		if err != nil {
			return d, err
		}
		d.Tree = rows
		if len(rows) == 0 {
			d.Sections = append(d.Sections, display.Section{
				Heading: "Tree",
				Lines:   []string{a.view.Styler.Render(display.RoleMeta, "no children or blockers")},
			})
		}
	case issue.Links != nil:
		children, err := others(issue.Links.Children)
		if err != nil {
			return d, err
		}
		for _, child := range children {
			d.Tree = append(d.Tree, display.Row{Issue: shown(child)})
		}
	}

	// History is nil unless it was asked for, and empty for a new issue.
	if issue.History == nil {
		for _, c := range issue.Comments {
			d.Comments = append(d.Comments, display.Comment{At: c.CreatedAt, Author: c.Author, Text: c.Text})
		}
		return d, nil
	}
	history := display.Section{Heading: "History", Lines: a.historyLines(issue)}
	// Before a Tree that has nothing in it, as before one that has.
	d.Sections = append([]display.Section{history}, d.Sections...)
	return d, nil
}

// treeRows is what hangs off a node as rows of the medium form: its
// blockers, each saying what it blocks, then its children, and under each
// of them its own.
func treeRows(node tracker.TreeNode, depth int, look lookup) ([]display.Row, error) {
	var rows []display.Row
	under := func(nodes []tracker.TreeNode, note string) error {
		for _, n := range nodes {
			issue, err := look(n.ID)
			if err != nil {
				return err
			}
			rows = append(rows, display.Row{Issue: shown(issue), Depth: depth, Note: note})
			deeper, err := treeRows(n, depth+1, look)
			if err != nil {
				return err
			}
			rows = append(rows, deeper...)
		}
		return nil
	}
	if err := under(node.BlockedBy, "(blocks "+node.ID+")"); err != nil {
		return nil, err
	}
	if err := under(node.Children, ""); err != nil {
		return nil, err
	}
	return rows, nil
}

// historyLines is the log, interleaved with the comments (ADR-0013), as the
// lines of the History section. Both are oldest first; at the same instant
// a change comes before a comment, as a retirement comes before the comment
// that keeps its reason.
//
// When and who are in the meta role, as they are on a comment; what changed
// is the text, and the word diff marks its runs (writeWordDiff).
func (a *app) historyLines(issue tracker.Issue) []string {
	style := a.view.Styler
	if len(issue.History) == 0 && len(issue.Comments) == 0 {
		return []string{style.Render(display.RoleMeta, "no changes since it was created")}
	}
	var lines []string
	comment := func(c tracker.Comment) {
		lines = append(lines, style.Render(display.RoleMeta, stamp(c.CreatedAt)+" "+c.Author+" commented:"))
		for _, line := range strings.Split(strings.TrimRight(c.Text, "\n"), "\n") {
			if line = strings.TrimRight(line, " \t\r"); line != "" {
				line = "  " + style.Render(display.RoleBody, line)
			}
			lines = append(lines, line)
		}
	}
	event := func(e tracker.Event, old, new string) {
		lines = append(lines, style.Render(display.RoleMeta, stamp(e.ChangedAt)+" "+e.ChangedBy+":")+" "+
			style.Render(display.RoleText, e.Attr+" "+old+" → "+new))
	}
	comments := issue.Comments
	for _, e := range issue.History {
		for len(comments) > 0 && comments[0].CreatedAt.Before(e.ChangedAt) {
			comment(comments[0])
			comments = comments[1:]
		}
		if e.OldText != nil && e.NewText != nil {
			// A text change: the sides say only whether there was text,
			// and the words that changed are marked below (tess-yuh).
			event(e, textSide(*e.OldText), textSide(*e.NewText))
			var diff strings.Builder
			writeWordDiff(&diff, textdiff.Words(*e.OldText, *e.NewText), "  ", style)
			for _, line := range strings.Split(strings.TrimRight(diff.String(), "\n"), "\n") {
				// An empty line of a text is the indent alone, and no line
				// ends in whitespace.
				lines = append(lines, strings.TrimRight(line, " "))
			}
			continue
		}
		event(e, eventValue(e.OldValue), eventValue(e.NewValue))
	}
	for _, c := range comments {
		comment(c)
	}
	return lines
}

// textSide names one side of a text change on the event line.
func textSide(body string) string {
	if body == "" {
		return "(empty)"
	}
	return "text"
}

// writeWordDiff writes a word diff the way git --word-diff does: removed
// runs as [-...-] and added runs as {+...+}, always, so the marks survive a
// pipe; in colour, removed is red and added green as well. A run may span
// lines, as it does in git; the Styler restarts the colour on each line, so
// a pager shows it right. Every line is indented.
//
// display.md has no role for a removed or an added run. They are drawn in
// fail and ok, the two roles whose looks are the red and the green a diff
// has in git and that acceptance/README.md asks for ("with colour on a
// terminal"); a role each of their own was the other choice, and would have
// been a thirty-second and thirty-third role the design does not name. The
// marks are the carrier either way (tess-ddg's notes flag it).
func writeWordDiff(w io.Writer, spans []textdiff.Span, indent string, style display.Styler) {
	var b strings.Builder
	for _, s := range spans {
		switch s.Kind {
		case textdiff.Removed:
			b.WriteString(style.Render(display.RoleFail, "[-"+s.Text+"-]"))
		case textdiff.Added:
			b.WriteString(style.Render(display.RoleOK, "{+"+s.Text+"+}"))
		default:
			b.WriteString(style.Render(display.RoleText, s.Text))
		}
	}
	for _, line := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
		fmt.Fprintf(w, "%s%s\n", indent, line)
	}
}

// eventValue writes one side of an event: none for an absent value, and
// the first 12 characters of a text's content hash (only when the text
// itself is missing; see writeDetail).
func eventValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "none"
	case string:
		if isHash(x) {
			return "text " + x[:12]
		}
		return x
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// isHash reports whether s has the shape of a text's content hash.
func isHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	return strings.Trim(s, "0123456789abcdef") == ""
}
