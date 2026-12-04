package tracker

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/plongitudes/tesserae/internal/store/sqlite"
)

// retireComment is where the reason for retiring an issue is kept: the text
// of a comment on it, since retired is not a status and has no reason field.
func retireComment(reason string) string { return "Retired: " + reason }

func (t *tracker) Retire(ctx context.Context, partialIDs []string, reason string, cascade bool) (Change, error) {
	if len(partialIDs) == 0 {
		return Change{}, invalid("name at least one issue", "")
	}
	var change Change
	err := t.store.Write(ctx, func(tx *sql.Tx) error {
		blockedBefore, err := sqlite.BlockedIssues(ctx, tx)
		if err != nil {
			return err
		}
		now := t.now()
		var retired []string
		for _, partial := range partialIDs {
			id, already, err := resolve(ctx, tx, partial)
			if err != nil {
				return err
			}
			// An issue named twice is retired once; one that was retired
			// before this command is refused like any other change to it.
			if slices.Contains(retired, id) {
				continue
			}
			if already {
				return retiredError(id)
			}
			// Live children would be left showing no parent while the link
			// row stays (ADR-0016): refused, or retired along, all the way
			// down. One retired earlier in this command is not live any more.
			descendants, err := sqlite.LiveDescendants(ctx, tx, id)
			if err != nil {
				return err
			}
			descendants = slices.DeleteFunc(descendants, func(d string) bool { return slices.Contains(retired, d) })
			if len(descendants) > 0 && !cascade {
				return &Error{
					Code:    CodeHasLiveChildren,
					Message: fmt.Sprintf("%s has live children: %s", id, strings.Join(descendants, ", ")),
					Hint:    fmt.Sprintf("tess retire %s --cascade retires them with it", id),
				}
			}
			for _, each := range append([]string{id}, descendants...) {
				if err := sqlite.UpdateIssue(ctx, tx, each, sqlite.Patch{RetiredAt: &now}, now, t.actor); err != nil {
					return err
				}
				if strings.TrimSpace(reason) != "" {
					if _, err := sqlite.InsertComment(ctx, tx, each, t.actor, retireComment(reason), now); err != nil {
						return err
					}
				}
				retired = append(retired, each)
			}
		}
		unblocked, err := sqlite.NewlyUnblocked(ctx, tx, blockedBefore)
		if err != nil {
			return err
		}
		if change.Updated, err = readAll(ctx, tx, retired); err != nil {
			return err
		}
		change.NewlyUnblocked, err = readAll(ctx, tx, unblocked)
		return err
	})
	if err != nil {
		return Change{}, err
	}
	return change, nil
}

func (t *tracker) Restore(ctx context.Context, id string) (Change, error) {
	var change Change
	err := t.store.Write(ctx, func(tx *sql.Tx) error {
		found, ok, err := sqlite.GetIssue(ctx, tx, id)
		if err != nil {
			return err
		}
		if !ok {
			return &Error{
				Code:    CodeNotFound,
				Message: fmt.Sprintf("no issue has the ID %q", id),
				Hint:    "restore takes the exact ID; tess list --retired shows the retired issues",
			}
		}
		// Restoring an issue that isn't retired changes nothing.
		restored := []string{id}
		if found.RetiredAt == nil {
			change.Updated, err = readAll(ctx, tx, restored)
			change.NewlyUnblocked = []Issue{}
			return err
		}
		// A live issue under a retired parent is an orphan, and tess leaves
		// none (GLOSSARY; ADR-0016, amended 2026-12-04): every retired
		// ancestor comes back too, all the way up. The merge applies the same
		// rule when two copies together make an orphan (ADR-0022), so a
		// restore here and a sync there agree. Refusing instead, as retire
		// does without --cascade, was weighed: the parent was retired for a
		// reason, but the child is the thing the user is asking for, and
		// restoring the chain is what they would do next by hand. The walk
		// reads the link rows, since an issue shows no parent while that
		// parent is retired.
		now := t.now()
		seen := map[string]bool{id: true}
		for child := id; ; {
			parent, ok, err := sqlite.ParentOf(ctx, tx, child)
			if err != nil {
				return err
			}
			if !ok || seen[parent] {
				break
			}
			seen[parent] = true
			issue, ok, err := sqlite.GetIssue(ctx, tx, parent)
			if err != nil {
				return err
			}
			if ok && issue.RetiredAt != nil {
				restored = append(restored, parent)
			}
			child = parent
		}
		for _, each := range restored {
			if err := sqlite.UpdateIssue(ctx, tx, each, sqlite.Patch{RetiredAt: &time.Time{}}, now, t.actor); err != nil {
				return err
			}
		}
		// Restoring blocks, if anything: a restored issue's links count
		// again. Nothing is newly unblocked, and the key is always present.
		change.NewlyUnblocked = []Issue{}
		change.Updated, err = readAll(ctx, tx, restored)
		return err
	})
	if err != nil {
		return Change{}, err
	}
	return change, nil
}

func (t *tracker) Comment(ctx context.Context, partialID, text string) (Comment, error) {
	if strings.TrimSpace(text) == "" {
		return Comment{}, invalid("a comment needs some text", "")
	}
	var comment Comment
	err := t.store.Write(ctx, func(tx *sql.Tx) error {
		id, err := resolveLive(ctx, tx, partialID)
		if err != nil {
			return err
		}
		comment, err = sqlite.InsertComment(ctx, tx, id, t.actor, text, t.now())
		return err
	})
	return comment, err
}
