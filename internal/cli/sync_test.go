package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// copies makes a bare remote and, for each name, a git repository with it
// as origin and an initialised tracker with the prefix t: two copies of one
// tracker when two names are given. It returns the root holding them all.
func copies(t *testing.T, names ...string) string {
	t.Helper()
	root := isolate(t)
	gitIn(t, root, "init", "-q", "--bare", "remote.git")
	for _, name := range names {
		dir := inDir(t, root, name)
		gitIn(t, dir, "init", "-q", ".")
		gitIn(t, dir, "remote", "add", "origin", filepath.Join(root, "remote.git"))
		if r := tess(t, "init", "--prefix", "t"); r.code != 0 {
			t.Fatalf("tess init in %s: %s", name, r.stderr)
		}
	}
	return root
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// inCopy moves the test into a copy and sets the clock.
func inCopy(t *testing.T, root, name, now string) {
	t.Helper()
	t.Chdir(filepath.Join(root, name))
	t.Setenv("TESS_NOW", now)
}

// must runs tess and fails the test unless it exits 0.
func must(t *testing.T, args ...string) result {
	t.Helper()
	r := tess(t, args...)
	if r.code != 0 {
		t.Fatalf("tess %s: exit %d\n%s", strings.Join(args, " "), r.code, r.stderr)
	}
	return r
}

// titleConflict leaves copy a about to sync a title that copy b changed
// five seconds later and has already pushed. It returns the root and the ID.
func titleConflict(t *testing.T) (root, id string) {
	t.Helper()
	root = copies(t, "a", "b")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	id = created(t, "Shared")["id"].(string)
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-01T00:00:00Z")
	must(t, "sync")
	inCopy(t, root, "a", "2026-01-02T00:00:00Z")
	must(t, "update", id, "--title", "From a")
	inCopy(t, root, "b", "2026-01-02T00:00:05Z")
	must(t, "update", id, "--title", "From b")
	must(t, "sync")
	inCopy(t, root, "a", "2026-01-02T00:01:00Z")
	return root, id
}

func TestSyncWithoutARemoteIsNoRemote(t *testing.T) {
	inInitialisedRepo(t)
	wantError(t, tess(t, "sync", "--json"), "no_remote")
}

func TestSyncBeforeInitIsNotInitialized(t *testing.T) {
	inRepo(t, "repo")
	wantError(t, tess(t, "sync", "--json"), "not_initialized")
	if _, err := os.Stat(filepath.Join(".git", "tess.db")); err == nil {
		t.Error("a sync with nothing to make a database from made one")
	}
}

// freshClone is a clone of the copies' remote with no database: a new
// machine, before any tess command.
func freshClone(t *testing.T, root, name string) {
	t.Helper()
	dir := inDir(t, root, name)
	gitIn(t, dir, "init", "-q", ".")
	gitIn(t, dir, "remote", "add", "origin", filepath.Join(root, "remote.git"))
	t.Setenv("TESS_NOW", "2026-01-02T00:00:00Z")
}

func TestSyncOnAFreshCloneCreatesTheDatabaseFromTheRemote(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	id := newID(t, "Shared")
	must(t, "sync")

	freshClone(t, root, "b")
	r := must(t, "sync")
	path := filepath.Join(root, "b", ".git", "tess.db")
	if want := "initialised " + path + " with prefix t\nfetched 1 issue, pushed 0\n"; r.stdout != want || r.stderr != "" {
		t.Errorf("stdout %q, stderr %q; want stdout %q", r.stdout, r.stderr, want)
	}
	if title := ok[object](t, "show", id)["title"]; title != "Shared" {
		t.Errorf("after the sync, the issue reads %v", title)
	}
	got := ok[object](t, "sync", "--json")
	if got["initialized"] != false || got["fetched"] != 0.0 {
		t.Errorf("the second sync says %v", got)
	}
}

func TestSyncOnAFreshCloneSaysInitializedInJSON(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	created(t, "Shared")
	must(t, "sync")
	freshClone(t, root, "b")
	got := ok[object](t, "sync", "--json")
	if got["initialized"] != true || got["fetched"] != 1.0 {
		t.Errorf("sync says %v", got)
	}
}

func TestSyncWithNoRemoteSnapshotMakesNoDatabase(t *testing.T) {
	root := copies(t, "a") // a never synced: the remote has no ref
	freshClone(t, root, "b")
	wantError(t, tess(t, "sync", "--json"), "not_initialized")
	if _, err := os.Stat(filepath.Join(root, "b", ".git", "tess.db")); err == nil {
		t.Error("a sync with no snapshot to make a database from made one")
	}
}

func TestSyncNeverReplacesADatabaseItCannotOpen(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	created(t, "Shared")
	must(t, "sync")
	freshClone(t, root, "b")
	path := filepath.Join(root, "b", ".git", "tess.db")
	if err := os.Mkdir(path, 0o755); err != nil { // present, and not a database
		t.Fatal(err)
	}
	if r := tess(t, "sync", "--json"); r.code == 0 || strings.Contains(r.stderr, "not_initialized") {
		t.Errorf("exit %d, stderr %q; want a failure that is not not_initialized", r.code, r.stderr)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Error("the thing in the database's place was replaced")
	}
}

func TestSyncPushesThenIsUpToDate(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	created(t, "Shared")

	r := must(t, "sync", "--json")
	want := `{"remote":"origin","fetched":0,"pushed":1,"dry_run":false,"initialized":false,"resolved":[],"inbox":null,"inboxes":[],"remote_added":null}` + "\n"
	if r.stdout != want || r.stderr != "" {
		t.Errorf("stdout %q, stderr %q; want %q and nothing", r.stdout, r.stderr, want)
	}

	r = must(t, "sync")
	if r.stdout != "up to date\n" || r.stderr != "" {
		t.Errorf("stdout %q, stderr %q; want up to date and nothing", r.stdout, r.stderr)
	}
}

func TestSyncPrintsWhatItFetchedAndPushed(t *testing.T) {
	root := copies(t, "a", "b")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	created(t, "One")
	created(t, "Two")
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-01T00:00:00Z")
	created(t, "Three")
	r := must(t, "sync")
	if r.stdout != "fetched 2 issues, pushed 1\n" || r.stderr != "" {
		t.Errorf("stdout %q, stderr %q", r.stdout, r.stderr)
	}
}

func TestSyncPrintsAResolutionOnStderrAndTheSummaryOnStdout(t *testing.T) {
	_, id := titleConflict(t)
	r := must(t, "sync")
	want := "resolved " + id + ` title: kept "From b" (other copy, 2026-01-02T00:00:05Z), dropped "From a" (this copy, 2026-01-02T00:00:00Z)` + "\n"
	if r.stderr != want {
		t.Errorf("stderr:\n got %q\nwant %q", r.stderr, want)
	}
	if r.stdout != "fetched 1 issue, pushed 1, resolved 1\n" {
		t.Errorf("stdout %q", r.stdout)
	}
}

func TestSyncJSONCarriesTheResolutionAndNothingOnStderr(t *testing.T) {
	_, id := titleConflict(t)
	r := must(t, "sync", "--json")
	want := `{"remote":"origin","fetched":1,"pushed":1,"dry_run":false,"initialized":false,"resolved":[` +
		`{"issue":"` + id + `","field":"title","kept":"From b","dropped":"From a","won":"remote","reason":"later",` +
		`"kept_at":"2026-01-02T00:00:05Z","dropped_at":"2026-01-02T00:00:00Z"}],"inbox":null,"inboxes":[],"remote_added":null}` + "\n"
	if r.stdout != want || r.stderr != "" {
		t.Errorf("stdout:\n got %q\nwant %q\nstderr %q", r.stdout, want, r.stderr)
	}
}

func TestSyncDryRunSaysWhatItWouldMoveAndMovesNothing(t *testing.T) {
	root := copies(t, "a", "b")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	id := created(t, "From a")["id"].(string)
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-01T00:00:00Z")
	created(t, "From b")

	r := must(t, "sync", "--dry-run")
	if r.stdout != "would push 1, would fetch 1\n" || r.stderr != "" {
		t.Errorf("stdout %q, stderr %q", r.stdout, r.stderr)
	}
	r = must(t, "sync", "--dry-run", "--json")
	want := `{"remote":"origin","fetched":1,"pushed":1,"dry_run":true,"initialized":false,"resolved":[],"inbox":null,"inboxes":[],"remote_added":null}` + "\n"
	if r.stdout != want {
		t.Errorf("stdout %q, want %q", r.stdout, want)
	}
	// Nothing came in, and the real sync still has it all to do.
	if r := tess(t, "show", id, "--json"); r.code == 0 {
		t.Errorf("the dry run fetched %s into the database", id)
	}
	if r := must(t, "sync"); r.stdout != "fetched 1 issue, pushed 1\n" {
		t.Errorf("after the dry runs: stdout %q", r.stdout)
	}
}

func TestSyncRemoteNamesTheRemote(t *testing.T) {
	root := copies(t, "a")
	gitIn(t, root, "init", "-q", "--bare", "backup.git")
	gitIn(t, filepath.Join(root, "a"), "remote", "add", "backup", filepath.Join(root, "backup.git"))
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	created(t, "Shared")
	must(t, "sync")

	// origin has the issue and backup does not: only the named one is asked.
	r := must(t, "sync", "--remote", "backup", "--json")
	got := decode[map[string]any](t, r.stdout)
	if got["remote"] != "backup" {
		t.Errorf("remote = %v, want backup", got["remote"])
	}
	wantError(t, tess(t, "sync", "--remote", "nowhere", "--json"), "no_remote")
}

func TestSyncTakesNoArguments(t *testing.T) {
	inInitialisedRepo(t)
	r := tess(t, "sync", "origin")
	if r.code != 1 || !strings.Contains(r.stderr, "usage: tess sync [--remote NAME] [--dry-run]") {
		t.Errorf("exit %d, stderr %q", r.code, r.stderr)
	}
}

func TestSyncPrintsAnEditDroppedBecauseTheIssueWasRetired(t *testing.T) {
	root := copies(t, "a", "b")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	id := created(t, "To retire")["id"].(string)
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-01T00:00:00Z")
	must(t, "sync")
	inCopy(t, root, "a", "2026-01-02T00:01:00Z")
	must(t, "retire", id)
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-02T00:02:00Z")
	must(t, "update", id, "--title", "Edited after the retire", "--add-label", "late")

	r := must(t, "sync")
	want := "dropped " + id + " title: issue was retired at 2026-01-02T00:01:00Z\n" +
		"dropped " + id + " labels late: issue was retired at 2026-01-02T00:01:00Z\n"
	if r.stderr != want {
		t.Errorf("stderr:\n got %q\nwant %q", r.stderr, want)
	}
	if !strings.HasSuffix(r.stdout, ", resolved 2\n") {
		t.Errorf("stdout %q", r.stdout)
	}
}

func TestSyncPrintsALinkDroppedToAvoidALoop(t *testing.T) {
	root := copies(t, "a", "b")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	x := created(t, "X")["id"].(string)
	y := created(t, "Y")["id"].(string)
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-01T00:00:00Z")
	must(t, "sync")
	inCopy(t, root, "a", "2026-01-02T00:01:00Z")
	must(t, "link", x, "blocks", y)
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-02T00:02:00Z")
	must(t, "link", y, "blocks", x)

	// In JSON a dropped link has no kept value and no kept time.
	r := must(t, "sync", "--dry-run", "--json")
	got := decode[syncResult](t, r.stdout)
	if len(got.Resolved) != 1 {
		t.Fatalf("resolved = %s, want one", r.stdout)
	}
	res := got.Resolved[0]
	if res.Reason != "cycle" || res.Kept != nil || res.KeptAt != nil || res.Dropped != y ||
		res.DroppedAt == nil || *res.DroppedAt != "2026-01-02T00:02:00Z" {
		t.Errorf("resolution = %s", r.stdout)
	}
	if !strings.Contains(r.stdout, `"kept":null`) || !strings.Contains(r.stdout, `"kept_at":null`) {
		t.Errorf("no null kept and kept_at in %s", r.stdout)
	}

	r = must(t, "sync")
	if want := "dropped " + x + " blocked_by " + y + ": would make a dependency loop\n"; r.stderr != want {
		t.Errorf("stderr:\n got %q\nwant %q", r.stderr, want)
	}
}

func TestSyncPrintsAStatusBareAndAPriorityAsANumber(t *testing.T) {
	root := copies(t, "a", "b")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	id := created(t, "Shared")["id"].(string)
	must(t, "sync")
	inCopy(t, root, "b", "2026-01-01T00:00:00Z")
	must(t, "sync")
	inCopy(t, root, "a", "2026-01-02T00:00:00Z")
	must(t, "status", id, "in-progress")
	must(t, "update", id, "-p", "0")
	inCopy(t, root, "b", "2026-01-02T00:00:05Z")
	must(t, "status", id, "done")
	must(t, "update", id, "-p", "1")
	must(t, "sync")
	inCopy(t, root, "a", "2026-01-02T00:01:00Z")

	r := must(t, "sync")
	want := "resolved " + id + " priority: kept 1 (other copy, 2026-01-02T00:00:05Z), dropped 0 (this copy, 2026-01-02T00:00:00Z)\n" +
		"resolved " + id + " status: kept done (other copy, 2026-01-02T00:00:05Z), dropped in-progress (this copy, 2026-01-02T00:00:00Z)\n"
	if r.stderr != want {
		t.Errorf("stderr:\n got %q\nwant %q", r.stderr, want)
	}
}

func TestAFailedSyncIsARefusalWithItsCodeAndHint(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	gitIn(t, filepath.Join(root, "a"), "remote", "set-url", "origin", filepath.Join(root, "nowhere.git"))
	wantError(t, tess(t, "sync", "--json"), "remote_not_found")
	r := tess(t, "sync")
	if r.code != 1 || r.stdout != "" || !strings.HasPrefix(r.stderr, "error: ") || strings.Contains(r.stderr, "usage:") {
		t.Errorf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}

// In a cloud session (ADR-0024) a sync sends on an inbox branch named for
// the actor, says so, and another copy's sync folds it and says that.
func TestSyncInACloudSessionSendsAnInbox(t *testing.T) {
	root := copies(t, "laptop", "cloud")
	inCopy(t, root, "laptop", "2026-01-01T00:00:00Z")
	must(t, "sync")

	inCopy(t, root, "cloud", "2026-01-01T00:01:00Z")
	t.Setenv("CLAUDE_CODE_REMOTE", "true")
	t.Setenv("TESS_ACTOR", "claude:ea365d5c")
	id := newID(t, "From the cloud")
	r := must(t, "sync")
	if !regexp.MustCompile(`^fetched 0 issues, pushed 1 to inbox claude-ea365d5c-[0-9a-z]{4}\n$`).MatchString(r.stdout) || r.stderr != "" {
		t.Errorf("stdout %q, stderr %q", r.stdout, r.stderr)
	}
	// Until it is folded, the inbox carries everything since the base, so
	// a second sync sends the same issue again and counts it again.
	got := ok[object](t, "sync", "--json")
	inbox, _ := got["inbox"].(string)
	if !strings.HasPrefix(inbox, "claude-ea365d5c-") || got["pushed"] != 1.0 || len(got["inboxes"].([]any)) != 0 {
		t.Errorf("the cloud copy's second sync says %v", got)
	}
	out, err := exec.Command("git", "-C", filepath.Join(root, "remote.git"), "for-each-ref", "--format=%(refname)", "refs/heads/tess/inbox/").Output()
	if err != nil || strings.TrimSpace(string(out)) != "refs/heads/tess/inbox/"+inbox {
		t.Errorf("the remote's inbox branches: %q, %v; want %s", out, err, inbox)
	}

	inCopy(t, root, "laptop", "2026-01-01T00:02:00Z")
	t.Setenv("CLAUDE_CODE_REMOTE", "")
	t.Setenv("TESS_ACTOR", "")
	r = must(t, "sync")
	if want := "fetched 1 issue, pushed 1, folded 1 inbox\n"; r.stdout != want || r.stderr != "folded inbox "+inbox+"\n" {
		t.Errorf("stdout %q, stderr %q; want %q and the folded line", r.stdout, r.stderr, want)
	}
	if title := ok[object](t, "show", id)["title"]; title != "From the cloud" {
		t.Errorf("after the fold, the issue reads %v", title)
	}
	got = ok[object](t, "sync", "--json")
	if got["inbox"] != nil || len(got["inboxes"].([]any)) != 0 {
		t.Errorf("an unrestricted copy with nothing to fold says %v", got)
	}
	if out, _ := exec.Command("git", "-C", filepath.Join(root, "remote.git"), "for-each-ref", "refs/heads/tess/inbox/").Output(); len(out) != 0 {
		t.Errorf("the inbox branch is still there:\n%s", out)
	}
}

func TestSyncJSONCarriesTheFoldedInboxes(t *testing.T) {
	root := copies(t, "laptop", "cloud")
	inCopy(t, root, "cloud", "2026-01-01T00:01:00Z")
	t.Setenv("CLAUDE_CODE_REMOTE", "true")
	newID(t, "From the cloud")
	must(t, "sync")
	inCopy(t, root, "laptop", "2026-01-01T00:02:00Z")
	t.Setenv("CLAUDE_CODE_REMOTE", "")
	got := ok[object](t, "sync", "--json")
	folded, _ := got["inboxes"].([]any)
	if len(folded) != 1 {
		t.Fatalf("inboxes = %v", got["inboxes"])
	}
	in := folded[0].(map[string]any)
	if in["removed"] != true || !strings.HasPrefix(in["name"].(string), "tester-") {
		t.Errorf("folded = %v; want tester-XXXX, removed", in)
	}
}
