package cli

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/plongitudes/tesserae/internal/display"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// readyDefaultLimit is how many issues `tess ready` shows without -n where
// there is no screen to fit: off a terminal, and as JSON.
const readyDefaultLimit = 10

// screenReserve is the lines of the screen `tess ready` leaves alone when it
// fits its list to a terminal: the line of the command that asked, and the
// prompt that follows the output. A prompt is taken to be three lines, a
// blank one and two of its own, as starship and pure draw theirs; a one-line
// prompt leaves two lines unused, which costs less than a command scrolled
// out of sight (cli.md, "Output"; tess-n1f).
const screenReserve = 4

// layout is how a list command was asked to lay out its plain output.
type layout struct{ flat, tree bool }

func (l *layout) flags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&l.flat, "flat", false, "one line per issue, no headers (the default when stdout isn't a terminal)")
	cmd.Flags().BoolVarP(&l.tree, "tree", "t", false, "each issue under its ancestors (the default on a terminal)")
}

func (a *app) readyCommand() *cobra.Command {
	var l layout
	filter := tracker.Filter{Ready: true}
	cmd := &cobra.Command{
		Use:   "ready [-n N] [--flat|-t]",
		Short: "List the issues that can be worked on now, by priority",
		Long: `List the issues that can be worked on now, by priority.

An issue is listed when its status is ready, nothing blocks it, and it has no
open children. The order is priority, then age. On a terminal each issue is
shown under its ancestors; elsewhere the output is one line per issue. When
nothing is ready, a terminal gets a note on stderr and a pipeline gets nothing.`,
		Example: `  tess ready
  tess ready -n 3
  tess ready -n 0                # all of them
  tess ready --flat | head -1
  tess ready --json`,
		Args: cobra.NoArgs,
		RunE: action(func(cmd *cobra.Command, args []string) error {
			filter, fit := filter, 0
			if !cmd.Flags().Changed("limit") {
				filter.Limit = readyDefaultLimit
				if a.tty && !a.json {
					// Every ready issue, cut below to what the screen holds.
					filter.Limit, fit = 0, max(a.height()-screenReserve, 2)
				}
			}
			return a.list(cmd.Context(), filter, l, fit)
		}),
	}
	cmd.Flags().IntVarP(&filter.Limit, "limit", "n", 0, "show at most `N` issues; 0 for all (default: what fits the screen on a terminal, 10 elsewhere)")
	l.flags(cmd)
	return cmd
}

func (a *app) listCommand() *cobra.Command {
	var l layout
	var filter tracker.Filter
	cmd := &cobra.Command{
		Use:   "list [--status STATUS] [--type TYPE] [--label LABEL] [--assignee NAME] [--parent ID] [--blocked] [-s TEXT] [--all] [--retired] [-n N] [--flat|-t]",
		Short: "List issues, by priority; done, omit and retired issues are left out",
		Long: `List issues, by priority; done, omit and retired issues are left out.

The filters combine: an issue is listed when it passes all of them. --all
adds done and omit issues, and so does naming one with --status. --retired
lists the retired issues and nothing else. On a terminal each issue is shown
under its ancestors; elsewhere the output is one line per issue.`,
		Example: `  tess list
  tess list --status in-progress
  tess list --status waiting --assignee sam
  tess list --blocked                      # with what blocks each one
  tess list --parent api-7kq --all         # everything under an epic
  tess list --type bug --label auth -n 20
  tess list -s "redirect"
  tess list -s 7kq                         # -s matches IDs too
  tess list --retired
  tess list --tree | less
  tess list --all --json`,
		Args: cobra.NoArgs,
		RunE: action(func(cmd *cobra.Command, args []string) error {
			if err := checkDisplayedStatus(filter.Status); err != nil {
				return err
			}
			if filter.Type != "" {
				if err := checkType(filter.Type); err != nil {
					return err
				}
			}
			return a.list(cmd.Context(), filter, l, 0)
		}),
	}
	flags := cmd.Flags()
	flags.StringVar(&filter.Status, "status", "", "only issues with `STATUS`: "+strings.Join(tracker.DisplayedStatuses, ", "))
	flags.StringVar(&filter.Type, "type", "", "only issues of `TYPE`: "+strings.Join(tracker.IssueTypes, ", "))
	flags.StringVar(&filter.Label, "label", "", "only issues carrying `LABEL`")
	flags.StringVar(&filter.Assignee, "assignee", "", "only issues assigned to `NAME`")
	flags.StringVar(&filter.Parent, "parent", "", "only descendants of issue `ID`")
	flags.BoolVar(&filter.Blocked, "blocked", false, "only blocked issues, of any status, with their blockers")
	flags.StringVarP(&filter.Search, "search", "s", "", "only issues whose id, title, description, or notes contain `TEXT` (the id only when TEXT reaches past the prefix)")
	flags.BoolVar(&filter.All, "all", false, "include done and omit issues")
	flags.BoolVar(&filter.Retired, "retired", false, "only retired issues")
	flags.IntVarP(&filter.Limit, "limit", "n", 0, "show at most `N` issues; 0 for all")
	l.flags(cmd)
	return cmd
}

// list is the one body of `ready` and `list`: the tracker selects and
// orders the issues, and the layout only changes the plain output. JSON is
// always the flat array.
//
// fit, when it is not zero, is the most lines the plain output may take:
// the issues are cut to the first that fit, and a last line counts what was
// left out.
func (a *app) list(ctx context.Context, filter tracker.Filter, l layout, fit int) error {
	if l.flat && l.tree {
		return usage("--flat and --tree can't both be given")
	}
	return withTracker(ctx, func(tr tracker.Tracker) error {
		issues, err := tr.List(ctx, filter)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(issues, canBeClaimed) {
			defer a.claimHint("ID")
		}
		if a.json {
			return writeJSON(a.stdout, issues)
		}
		if filter.Ready && len(issues) == 0 {
			a.noReadyIssues()
			return nil
		}
		var ls lister
		if filter.Blocked {
			if ls.blockers, err = tr.ActiveBlockers(ctx); err != nil {
				return err
			}
		}
		render := func(issues []tracker.Issue) ([]string, error) {
			var rows []display.Row
			if l.tree || (a.tty && !l.flat) {
				roots, err := grouped(ctx, tr, issues)
				if err != nil {
					return nil, err
				}
				rows = ls.rows(roots, 0)
			} else {
				for _, issue := range issues {
					rows = append(rows, ls.row(issue, 0))
				}
			}
			return a.view.Rows(rows, a.width()), nil
		}
		lines, err := render(issues)
		if err != nil {
			return err
		}
		if fit > 0 && len(lines) > fit {
			// The most issues whose lines, headers included, leave a line
			// for the count; one at least. An issue is a line or more, so
			// no more than fit-1 can fit, and the search starts there.
			n := min(len(issues), fit-1)
			for ; ; n-- {
				if lines, err = render(issues[:n]); err != nil {
					return err
				}
				if len(lines) < fit || n == 1 {
					break
				}
			}
			lines = append(lines, a.view.Styler.Render(display.RoleMeta,
				fmt.Sprintf("[ %d of %d ] ready issues shown. tess ready -n 0 for all", n, len(issues))))
		}
		for _, line := range lines {
			fmt.Fprintln(a.stdout, line)
		}
		return nil
	})
}

// claimHint tells an agent how to claim what it has just read: one line on
// stderr, in a Claude Code session only, after show, ready and list have
// printed a ready issue (cli.md, "Output"; tess-jh3). ids are what the
// command line it names takes, or "ID"; none means nothing was ready.
//
// The skill's work loop says the same, and agents were seen to pass it by:
// this is said where they already look, at the moment before work starts.
// It is stderr so that stdout, JSON included, is what it was, and the test
// is the one the actor uses (ADR-0019, item 2), not a guess from the
// terminal.
func (a *app) claimHint(ids ...string) {
	if len(ids) == 0 || os.Getenv("CLAUDECODE") != "1" {
		return
	}
	fmt.Fprintln(a.stderr, a.errs.Render(display.RoleFix, "hint:")+" "+a.errWords("claim an issue before you work on it: tess status %s in-progress", strings.Join(ids, " ")))
}

// canBeClaimed is whether an issue is shown as ready: one that can be
// started now, so not a waiting one.
func canBeClaimed(issue tracker.Issue) bool {
	return display.Status(issue.Status) == display.StatusReady
}

// noReadyIssues tells a person at a terminal that `ready` found nothing and
// where to look next. It goes to stderr, and a pipeline gets nothing at all.
func (a *app) noReadyIssues() {
	if !a.tty {
		return
	}
	fmt.Fprintln(a.stderr, a.errWords("no ready issues"))
	fmt.Fprintln(a.stderr, a.errs.Render(display.RoleFix, "hint:")+" "+a.errWords("tess list shows every open issue; tess list --blocked shows what blocks them"))
}

// listNode is an issue in a hierarchical list: a result, or an ancestor of
// one shown as a header.
type listNode struct {
	issue    tracker.Issue
	result   bool
	children []*listNode
	placed   bool
}

// grouped arranges results under their ancestors. An ancestor that isn't a
// result itself is fetched to stand as a header. Results are taken in list
// order and each node is placed when its best result comes up, so siblings,
// and the top level, come out sorted by their best result with no sort.
func grouped(ctx context.Context, tr tracker.Tracker, results []tracker.Issue) ([]*listNode, error) {
	nodes := make(map[string]*listNode, len(results))
	for _, issue := range results {
		nodes[issue.ID] = &listNode{issue: issue, result: true}
	}
	var roots []*listNode
	for _, issue := range results {
		node := nodes[issue.ID]
		for _, ancestorID := range issue.Ancestors {
			parent, ok := nodes[ancestorID]
			if !ok {
				header, err := tr.Get(ctx, ancestorID)
				if err != nil {
					return nil, err
				}
				parent = &listNode{issue: header}
				nodes[ancestorID] = parent
			}
			if !node.placed {
				node.placed = true
				parent.children = append(parent.children, node)
			}
			node = parent
		}
		if !node.placed {
			node.placed = true
			roots = append(roots, node)
		}
	}
	return roots, nil
}

// whyBlocked says what blocks an issue, given every issue's active blockers
// (Tracker.ActiveBlockers): those of its own, or, with none of its own, the
// parent, since an ancestor is then blocked or held and the parent is where
// to look next. It is empty for an issue that isn't blocked.
func whyBlocked(issue tracker.Issue, blockers map[string][]string) string {
	if own := blockers[issue.ID]; len(own) > 0 {
		return "blocked by " + strings.Join(own, ", ")
	}
	if issue.Blocked && issue.Parent != nil {
		return "blocked through " + *issue.Parent
	}
	return ""
}

// lister turns results into the rows of the medium form (display.md,
// "Forms").
type lister struct {
	// blockers, when set, are named after each blocked issue: its active
	// blockers by issue ID.
	blockers map[string][]string
}

// row is a result's row, and in a list of blocked issues, what blocks it as
// the row's note.
func (l lister) row(issue tracker.Issue, depth int) display.Row {
	row := display.Row{Issue: shown(issue), Depth: depth}
	if l.blockers != nil {
		if why := whyBlocked(issue, l.blockers); why != "" {
			row.Note = "(" + why + ")"
		}
	}
	return row
}

// rows lays nodes and what is under them out as rows, one level deeper per
// generation. An ancestor that is not a result is a header: context, in the
// short shape with its title.
func (l lister) rows(nodes []*listNode, depth int) []display.Row {
	var rows []display.Row
	for _, node := range nodes {
		if node.result {
			rows = append(rows, l.row(node.issue, depth))
		} else {
			rows = append(rows, display.Row{Issue: shown(node.issue), Depth: depth, Header: true})
		}
		rows = append(rows, l.rows(node.children, depth+1)...)
	}
	return rows
}
