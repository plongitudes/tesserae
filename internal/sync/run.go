package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/plongitudes/tesserae/internal/git"
	"github.com/plongitudes/tesserae/internal/sync/gitref"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// The codes a sync fails with (sync.md, "Command surface"), beside
// CodeConflict, CodePrefixMismatch, CodeFormatUnsupported and CodeBusy.
const (
	CodeNoRemote           = gitref.CodeNoRemote
	CodeOffline            = git.CodeOffline
	CodeHostUnresolved     = git.CodeHostUnresolved
	CodeConnectionRefused  = git.CodeConnectionRefused
	CodeConnectionTimedOut = git.CodeConnectionTimedOut
	CodeNetworkUnreachable = git.CodeNetworkUnreachable
	CodeAuthFailed         = git.CodeAuthFailed
	CodeRemoteNotFound     = git.CodeRemoteNotFound
	CodePushRejected       = git.CodePushRejected
)

// pushAttempts is how many times a sync fetches, merges and pushes before
// a remote that keeps moving is push_rejected.
const pushAttempts = 3

// settings is what Run fixes and a test may not want to wait for.
type settings struct {
	lockWait time.Duration
	// fetched, if set, is called after each fetch: the moment at which
	// another copy's push makes this one's stale.
	fetched func()
}

// Run is the whole sync (sync.md, "What a sync is"): fetch, merge, push
// with retry, store, move the local ref. Nothing is written locally before
// the push succeeds, and a failed sync leaves the issues and the local ref
// as they were. Errors are *tracker.Error with the codes of sync.md.
func Run(ctx context.Context, o Options) (*Result, error) {
	return run(ctx, o, settings{lockWait: lockWait})
}

func run(ctx context.Context, o Options, s settings) (*Result, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	result, err := locked(ctx, o, s)
	if err != nil && !o.DryRun && ctx.Err() == nil {
		// Whatever code the sync failed with, the choice of remote included,
		// so the hook and doctor can say why. Not busy: waiting on another
		// sync is not a sync that failed, and the other one writes ok.
		var refusal *tracker.Error
		if errors.As(err, &refusal) && refusal.Code != tracker.CodeNotInitialized && refusal.Code != CodeBusy {
			// Best effort: the sync has already failed for its own reason.
			_ = RecordFailure(ctx, o.DBPath, refusal.Code)
		}
	}
	return result, err
}

// locked chooses the remote, creates the database when the copy has none,
// takes the lock and runs the exchange under it. The lock comes after the
// remote and the database, so a sync that is refused before either makes
// no lock file.
func locked(ctx context.Context, o Options, s settings) (*Result, error) {
	initialise, err := absent(o.DBPath)
	if err != nil {
		return nil, err
	}
	transport, err := gitref.Open(ctx, git.Repo{Dir: o.Dir, NoPrompt: o.NoPrompt}, o.Remote)
	if err != nil {
		var refusal *tracker.Error
		if initialise && errors.As(err, &refusal) && refusal.Code == CodeNoRemote {
			// With nothing to make a database from, the missing database is
			// the thing to say: `tess init` is the way forward.
			return nil, tracker.NotInitialized()
		}
		return nil, err
	}
	if initialise {
		if err := initialiseFrom(ctx, o, transport); err != nil {
			return nil, err
		}
	}
	release, err := acquire(ctx, o.DBPath, s.lockWait)
	if err != nil {
		return nil, err
	}
	defer release()
	result, err := exchange(ctx, o, s, transport)
	if result != nil {
		result.Initialized = initialise
	}
	return result, err
}

// absent reports whether the database file is not there. A file that is
// there but can't be opened is not absent: whatever is wrong with it is
// reported by the open, and it is never replaced.
func absent(dbPath string) (bool, error) {
	_, err := os.Stat(dbPath)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	return false, err
}

// initialiseFrom creates the database of a copy that has none, with the
// prefix of the remote's snapshot (sync.md, "Command surface"), so that a
// fresh clone of a tracked repository needs no `tess init`. A remote with
// no snapshot leaves nothing to make one from: not_initialized, and no
// file. --dry-run writes nothing, a database included.
func initialiseFrom(ctx context.Context, o Options, transport *gitref.Transport) error {
	if o.DryRun {
		return tracker.NotInitialized()
	}
	theirs, err := transport.Fetch(ctx)
	if err != nil {
		return err
	}
	if !theirs.Present() {
		return tracker.NotInitialized()
	}
	snap, err := FromFiles(theirs.Files)
	if err != nil {
		return fmt.Errorf("the snapshot on %s: %w", transport.Remote(), err)
	}
	if snap.Config.Format != Format {
		return formatUnsupported(snap.Config.Format)
	}
	err = tracker.Init(ctx, o.DBPath, snap.Config.Prefix)
	var refusal *tracker.Error
	if errors.As(err, &refusal) && refusal.Code == tracker.CodeAlreadyInitialized {
		return nil // another sync of this copy got here first
	}
	return err
}

// exchange is the sync under the lock: up to pushAttempts rounds of load,
// fetch, merge and push, then the two local writes. A restricted copy
// pushes to its inbox branch instead of the sync ref, and its local ref
// follows the remote's snapshot, not its own: what it sent is not agreed
// until an unrestricted copy folds it, so until then its own changes stay
// new against the LKG and every inbox it sends carries all of them
// (ADR-0024). An unrestricted copy folds the remote's inboxes into its
// merge before pushing, and removes each once the sync is through.
func exchange(ctx context.Context, o Options, s settings, transport *gitref.Transport) (*Result, error) {
	at := o.Now()
	var inbox string
	if o.Restricted {
		copy, err := copyID(ctx, o.DBPath)
		if err != nil {
			return nil, err
		}
		inbox = gitref.InboxName(o.Actor, copy)
	}
	var again error
	for attempt := 0; attempt < pushAttempts; attempt++ {
		ours, err := Load(ctx, o.DBPath)
		if err != nil {
			return nil, err
		}
		lkgTree, err := transport.Local(ctx)
		if err != nil {
			return nil, err
		}
		theirsTree, err := transport.Fetch(ctx)
		if err != nil {
			return nil, err
		}
		if s.fetched != nil {
			s.fetched()
		}
		lkg, err := snapshotOf(lkgTree)
		if err != nil {
			return nil, fmt.Errorf("the last known good snapshot: %w", err)
		}
		theirs, err := snapshotOf(theirsTree)
		if err != nil {
			return nil, fmt.Errorf("the snapshot on %s: %w", transport.Remote(), err)
		}
		merged, resolved, err := Merge(lkg, ours, theirs)
		if err != nil {
			return nil, err
		}
		var inboxes []gitref.Inbox
		if !o.Restricted {
			if inboxes, err = transport.Inboxes(ctx); err != nil {
				return nil, err
			}
			for _, in := range inboxes {
				var more []Resolution
				if merged, more, err = fold(merged, in); err != nil {
					return nil, err
				}
				resolved = append(resolved, more...)
			}
		}

		files := merged.Files()
		result := &Result{
			Remote:   transport.Remote(),
			Fetched:  issuesChanged(ours.Files(), files),
			Pushed:   issuesChanged(theirsTree.Files, files),
			Resolved: resolved,
			DryRun:   o.DryRun,
			Prefix:   merged.Config.Prefix,
			Inbox:    inbox,
		}
		for _, in := range inboxes {
			result.Inboxes = append(result.Inboxes, Folded{Name: in.Name})
		}
		if o.DryRun {
			return result, nil
		}

		// 3. Push, unless the remote already holds exactly this.
		commit := theirsTree.Commit
		sent := theirsTree.Commit // what the remote has from a restricted copy after this
		if !theirsTree.Present() || !sameFiles(theirsTree.Files, files) {
			message := gitref.Commit{Actor: o.Actor, When: at, Message: "tess sync: " + result.Summary() + "\n"}
			if o.Restricted {
				sent, err = transport.PushInbox(ctx, inbox, theirsTree, files, message)
			} else {
				commit, err = transport.Push(ctx, lkgTree, theirsTree, files, message)
			}
			if errors.Is(err, gitref.ErrRemoteMoved) {
				again = err
				continue
			}
			if err != nil {
				return nil, err
			}
		}
		// 4. Write the database; 5. then, and only then, move the ref.
		if err := Store(ctx, o.DBPath, ours, merged, at); errors.Is(err, ErrChangedDuringSync) {
			again = err
			continue
		} else if err != nil {
			return nil, err
		}
		if o.Restricted && sent != "" {
			if err := recordSent(ctx, o.DBPath, sent); err != nil {
				return nil, err
			}
		}
		if commit != "" {
			// A restricted copy with no remote snapshot yet has nothing
			// agreed to move its ref to.
			if err := transport.Advance(ctx, lkgTree, commit); err != nil {
				return nil, err
			}
		}
		for i, in := range inboxes {
			// The sync is through; an inbox left behind is folded again
			// next time, to the same result.
			result.Inboxes[i].Removed = transport.RemoveInbox(ctx, in) == nil
		}
		return result, nil
	}
	if errors.Is(again, ErrChangedDuringSync) {
		return nil, &tracker.Error{
			Code:    CodeBusy,
			Message: fmt.Sprintf("issues kept changing while the sync ran (%v)", again),
			Hint:    "run `tess sync` again",
		}
	}
	return nil, &tracker.Error{
		Code:    CodePushRejected,
		Message: fmt.Sprintf("the remote %s moved %d times in a row while this sync tried to push", transport.Remote(), pushAttempts),
		Hint:    "other copies are syncing at the same time; run `tess sync` again",
	}
}

// fold merges an inbox into the snapshot merged so far: a three-way merge
// like any other, with the inbox's base, the remote snapshot its sender
// merged against, in the LKG's place (ADR-0024). Folding one twice changes
// nothing, since the inbox's events are already in the union and its units
// compare equal, which is what lets two copies fold the same inbox at once.
func fold(merged *Snapshot, in gitref.Inbox) (*Snapshot, []Resolution, error) {
	base, err := snapshotOf(in.Base)
	if err != nil {
		return nil, nil, fmt.Errorf("the base of inbox %s: %w", in.Name, err)
	}
	sent, err := snapshotOf(in.Tree)
	if err != nil {
		return nil, nil, fmt.Errorf("inbox %s: %w", in.Name, err)
	}
	if sent.Config.Format != Format {
		return nil, nil, formatUnsupported(sent.Config.Format)
	}
	return Merge(base, merged, sent)
}

// snapshotOf parses the tree a ref points at; a ref that does not exist is
// no snapshot, which Merge reads as an empty one.
func snapshotOf(tree gitref.Tree) (*Snapshot, error) {
	if !tree.Present() {
		return nil, nil
	}
	return FromFiles(tree.Files)
}

// issuesChanged counts the issues with a record (the issue itself, a
// comment or an event) in to that from lacks or holds differently, or the
// other way round: how many issues moving from one tree to the other
// touches.
func issuesChanged(from, to map[string][]byte) int {
	changed := map[string]bool{}
	note := func(a, b map[string][]byte) {
		for path, data := range a {
			if other, ok := b[path]; ok && bytes.Equal(data, other) {
				continue
			}
			if id, ok := issueOfPath(path); ok {
				changed[id] = true
			}
		}
	}
	note(to, from)
	note(from, to)
	return len(changed)
}

// issuesChangedIDs is issuesChanged with the first tree given as blob IDs
// (a ref listed with ls-tree) and the second hashed with hash: the same
// count without reading a blob.
func issuesChangedIDs(from map[string]string, to map[string][]byte, hash func([]byte) string) int {
	changed := map[string]bool{}
	seen := map[string]bool{}
	for path, data := range to {
		seen[path] = true
		if id, ok := from[path]; ok && id == hash(data) {
			continue
		}
		if id, ok := issueOfPath(path); ok {
			changed[id] = true
		}
	}
	for path := range from {
		if seen[path] {
			continue
		}
		if id, ok := issueOfPath(path); ok {
			changed[id] = true
		}
	}
	return len(changed)
}

// issueOfPath is the issue a file of the tree belongs to. Texts and the
// config belong to none.
func issueOfPath(path string) (string, bool) {
	if id, ok := strings.CutPrefix(path, issuesDir); ok {
		return strings.TrimSuffix(id, jsonSuffix), true
	}
	for _, dir := range []string{commentsDir, eventsDir} {
		if rest, ok := strings.CutPrefix(path, dir); ok {
			id, _, _ := strings.Cut(rest, "/")
			return id, true
		}
	}
	return "", false
}

func sameFiles(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for path, data := range a {
		if other, ok := b[path]; !ok || !bytes.Equal(data, other) {
			return false
		}
	}
	return true
}

// Summary is the one line that says what a sync did (acceptance/README.md,
// "Sync output"): what `tess sync` prints and what the commit message
// carries.
func (r *Result) Summary() string {
	switch {
	case r.Fetched == 0 && r.Pushed == 0 && len(r.Resolved) == 0 && len(r.Inboxes) == 0:
		return "up to date"
	case r.DryRun:
		line := fmt.Sprintf("would push %d", r.Pushed)
		if r.Inbox != "" && r.Pushed > 0 {
			line += " to inbox " + r.Inbox
		}
		if r.Fetched > 0 {
			line += fmt.Sprintf(", would fetch %d", r.Fetched)
		}
		if n := len(r.Inboxes); n == 1 {
			line += ", would fold 1 inbox"
		} else if n > 1 {
			line += fmt.Sprintf(", would fold %d inboxes", n)
		}
		return line
	}
	noun := "issues"
	if r.Fetched == 1 {
		noun = "issue"
	}
	line := fmt.Sprintf("fetched %d %s, pushed %d", r.Fetched, noun, r.Pushed)
	if r.Inbox != "" && r.Pushed > 0 {
		line += " to inbox " + r.Inbox
	}
	if n := len(r.Resolved); n > 0 {
		line += fmt.Sprintf(", resolved %d", n)
	}
	if n := len(r.Inboxes); n == 1 {
		line += ", folded 1 inbox"
	} else if n > 1 {
		line += fmt.Sprintf(", folded %d inboxes", n)
	}
	return line
}
