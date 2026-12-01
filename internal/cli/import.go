package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/plongitudes/tesserae/internal/tracker"
)

// importResult is import's JSON (acceptance/README.md, "Command results").
type importResult struct {
	tracker.ImportResult
	Initialized bool `json:"initialized"`
	DryRun      bool `json:"dry_run"`
}

func (a *app) importCommand() *cobra.Command {
	var prefix string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "import PATH [--prefix PREFIX] [--dry-run]",
		Short: "Bring in the issues of an old bd issues.jsonl, keeping their IDs",
		Long: `Bring in the issues of an old bd issues.jsonl, keeping their IDs.

PATH is the file, or a directory holding it: a repository with a .beads
directory, or that directory itself. Statuses and link types are mapped to the ones tess has; comments, labels and
timestamps are carried over. Either the whole file is imported or none of it:
a file with problems is refused with every problem listed, by line, so one
run finds them all. An issue whose ID is already here is skipped, so
importing a file again adds only what is new. A blocks link from an issue to
its own parent or ancestor is dropped and counted, since a parent already
waits on its open children. --dry-run does everything but keep it, and says
what would happen.

A repository with no database yet gets one first, so moving over from bd is
one command. Its prefix is --prefix, or else the one prefix every imported
ID starts with, lowercased; the imported IDs keep their case.`,
		Example: `  tess import .                 # this repository's .beads/issues.jsonl
  tess import .beads/issues.jsonl --prefix proj
  tess import ../old-checkout --json
  tess import old.jsonl --dry-run    # would it go in, and how much?`,
		Args: cobra.ExactArgs(1),
		RunE: action(func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			path, err := databasePath(ctx)
			if err != nil {
				return err
			}
			file, err := importFile(args[0])
			if err != nil {
				return err
			}
			// The file is read once and kept: it decides the prefix before
			// there is a database to import it into.
			data, err := os.ReadFile(file)
			if err != nil {
				return invalidArgument(
					fmt.Sprintf("can't read %s: %v", file, errors.Unwrap(err)),
					"import takes bd's issues.jsonl, or a directory holding .beads/issues.jsonl")
			}
			var initialised bool
			if !dryRun {
				if initialised, err = initialiseForImport(cmd, path, data, &prefix); err != nil {
					return err
				}
			} else if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
				// A dry run creates nothing: on a repository with no database
				// it checks the file against an empty, throwaway one.
				scratch, err := os.MkdirTemp("", "tess-import-")
				if err != nil {
					return err
				}
				defer os.RemoveAll(scratch)
				path = filepath.Join(scratch, "tess.db")
				if err := tracker.Init(ctx, path, "dryrun"); err != nil {
					return err
				}
			}
			return withTrackerAt(ctx, path, func(tr tracker.Tracker) error {
				result, err := tr.Import(ctx, bytes.NewReader(data), dryRun)
				if err != nil {
					return err
				}
				return a.print(importResult{ImportResult: result, Initialized: initialised, DryRun: dryRun}, func(w io.Writer) {
					if initialised {
						fmt.Fprintln(w, initialisedLine(path, prefix))
					}
					verb := "imported %d, skipped %d\n"
					if dryRun {
						verb = "would import %d, skip %d\n"
					}
					fmt.Fprintf(w, verb, result.Imported, result.Skipped)
					if n := result.DroppedLinks; n == 1 {
						fmt.Fprintln(w, "1 parent/child link also had a blocking link. The blocking link was dropped.")
					} else if n > 1 {
						fmt.Fprintf(w, "%d parent/child links also had blocking links. The blocking links were dropped.\n", n)
					}
				})
			})
		}),
	}
	cmd.Flags().StringVar(&prefix, "prefix", "", "the `PREFIX` new issue IDs start with, when the import creates the database (default: the prefix the imported IDs share)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "check the file and say what would happen, keeping nothing")
	return cmd
}

// importFile is the file an import reads for PATH: PATH itself, or for a
// directory the first of PATH/.beads/issues.jsonl and PATH/issues.jsonl
// that is there (cli.md, import). A directory with neither is refused,
// naming both.
func importFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return path, nil // a file, or nothing: the read says what is wrong
	}
	candidates := []string{filepath.Join(path, ".beads", "issues.jsonl"), filepath.Join(path, "issues.jsonl")}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", invalidArgument(
		fmt.Sprintf("%s is a directory with no bd issues: neither %s nor %s is there", path, candidates[0], candidates[1]),
		"give the path of bd's issues.jsonl, or of a repository that has a .beads directory")
}

// initialiseForImport creates the database when the repository has none
// (cli.md, import), with --prefix or the prefix the file's IDs share, and
// reports whether it did. --prefix is for creating one: on a repository
// that has a database it is refused. A file that is present but can't be
// opened is left to the open.
func initialiseForImport(cmd *cobra.Command, path string, data []byte, prefix *string) (bool, error) {
	chosen := cmd.Flags().Changed("prefix")
	if _, err := os.Stat(path); err == nil {
		if chosen {
			return false, invalidArgument(
				"this repository already has a tess database; --prefix is for creating one",
				"run `tess import PATH` without --prefix; `tess doctor` shows the prefix it has")
		}
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if !chosen {
		p, err := tracker.ImportPrefix(bytes.NewReader(data))
		if err != nil {
			return false, err
		}
		*prefix = p
	}
	if err := tracker.Init(cmd.Context(), path, *prefix); err != nil {
		return false, err
	}
	return true, nil
}
