package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/plongitudes/tesserae/internal/display"
	"github.com/plongitudes/tesserae/internal/sync"
)

// check is one element of doctor's JSON.
type check struct {
	Check    string            `json:"check"`
	Level    string            `json:"level"`
	Facts    map[string]string `json:"facts"`
	Problems []string          `json:"problems"`
	Fix      *string           `json:"fix"`
}

// text is everything a check says, facts and problems, for an assertion
// that looks for a word wherever the check put it.
func (c check) text() string {
	var parts []string
	for name, value := range c.Facts {
		parts = append(parts, name+": "+value)
	}
	sort.Strings(parts)
	return strings.Join(append(parts, c.Problems...), "; ")
}

// doctor runs `tess doctor --json` and returns its checks by name, with
// the names in the order printed.
func doctor(t *testing.T, wantCode int, args ...string) (map[string]check, []string) {
	t.Helper()
	r := tess(t, append([]string{"doctor", "--json"}, args...)...)
	if r.code != wantCode || r.stderr != "" {
		t.Fatalf("tess doctor: exit %d, want %d; stderr %q\n%s", r.code, wantCode, r.stderr, r.stdout)
	}
	byName := map[string]check{}
	var names []string
	for _, c := range decode[[]check](t, r.stdout) {
		byName[c.Check] = c
		names = append(names, c.Check)
	}
	return byName, names
}

func wantLevel(t *testing.T, checks map[string]check, name, level string) check {
	t.Helper()
	c, ok := checks[name]
	if !ok {
		t.Fatalf("no %s check in %v", name, checks)
	}
	if c.Level != level {
		t.Errorf("%s is %s (%s), want %s", name, c.Level, c.text(), level)
	}
	// A warn or fail says what to do; an ok has nothing to do; an info may
	// have a fix (no remote, no config file, hooks not set up).
	if hasFix := c.Fix != nil; (!hasFix && (level == "warn" || level == "fail")) || (hasFix && level == "ok") {
		t.Errorf("%s at %s: fix is %v", name, level, c.Fix)
	}
	return c
}

// tessOnPath puts an executable called tess on PATH, as an installed tess
// is, and returns nothing: the check only looks for it.
func tessOnPath(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", filepath.Dir(thisTess(t))+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// thisTess makes an executable called tess in a fresh directory and has
// doctor take it for the binary that is running. The directory is not on
// PATH.
func thisTess(t *testing.T) string {
	t.Helper()
	path := fakeTess(t)
	prev := executable
	executable = func() (string, error) { return path, nil }
	t.Cleanup(func() { executable = prev })
	return path
}

// fixText is a check's fix, "" when there is none.
func fixText(c check) string {
	if c.Fix == nil {
		return ""
	}
	return *c.Fix
}

// fakeTess writes an executable called tess into a fresh directory.
func fakeTess(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tess")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// onlyGitOnPath leaves PATH with git and nothing else, so no tess.
func onlyGitOnPath(t *testing.T) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

var allChecks = []string{"tess", "git", "repository", "database", "prefix", "remote", "sync", "hooks", "other_trackers", "config", "theme"}

func TestDoctorOutsideARepositoryStopsAtTheRepositoryCheck(t *testing.T) {
	inDir(t, isolate(t), "anywhere")
	checks, names := doctor(t, 1)
	if strings.Join(names, " ") != "tess git repository" {
		t.Fatalf("checks are %v, want tess, git and repository only", names)
	}
	if c := wantLevel(t, checks, "tess", "ok"); !strings.Contains(c.Facts["version"], "(go") {
		t.Errorf("tess facts are %v, want the version and the toolchain", c.Facts)
	}
	if c := wantLevel(t, checks, "git", "ok"); c.Facts["version"] == "" {
		t.Errorf("git facts are %v, want the version", c.Facts)
	}
	wantLevel(t, checks, "repository", "fail")
}

func TestDoctorWithoutADatabaseFailsWithTheFix(t *testing.T) {
	inRepo(t, "repo")
	checks, names := doctor(t, 1)
	c := wantLevel(t, checks, "database", "fail")
	if c.Fix == nil || *c.Fix != "tess init" {
		t.Errorf("fix is %v, want tess init", c.Fix)
	}
	// What needs the database is skipped; the rest is still checked.
	if got := strings.Join(names, " "); got != "tess git repository database remote hooks other_trackers config theme" {
		t.Errorf("checks are %q", got)
	}
	if exists(filepath.Join(".git", databaseName)) {
		t.Error("doctor created a database")
	}
	r := tess(t, "doctor")
	if r.code != 1 || r.stderr != "" {
		t.Fatalf("plain: exit %d, stderr %q", r.code, r.stderr)
	}
	if !regexp.MustCompile(`(?m)^fail  database        path: .*\n {22}error: no database there\n {22}fix: tess init$`).MatchString(r.stdout) {
		t.Errorf("plain output:\n%s", r.stdout)
	}
}

func TestDoctorOnAFreshDatabaseIsOkOrInfo(t *testing.T) {
	dir := inInitialisedRepo(t)
	must(t, "create", "One")
	must(t, "create", "Two")
	checks, names := doctor(t, 0)
	if strings.Join(names, " ") != strings.Join(allChecks, " ") {
		t.Fatalf("checks are %v, want %v", names, allChecks)
	}
	if c := wantLevel(t, checks, "repository", "ok"); !strings.HasSuffix(c.Facts["path"], filepath.Join(filepath.Base(dir), ".git")) {
		t.Errorf("repository facts are %v, want the common directory", c.Facts)
	}
	if c := wantLevel(t, checks, "database", "ok"); !strings.Contains(c.Facts["path"], databaseName) ||
		c.Facts["schema"] != "1" || c.Facts["issues"] != "2" {
		t.Errorf("database facts are %v, want the path, the schema version and the issue count", c.Facts)
	}
	if c := wantLevel(t, checks, "prefix", "ok"); c.Facts["prefix"] != "t" {
		t.Errorf("prefix facts are %v", c.Facts)
	}
	wantLevel(t, checks, "remote", "info")
	if c := wantLevel(t, checks, "sync", "info"); c.Facts["last"] != "never" {
		t.Errorf("sync facts are %v", c.Facts)
	}
	wantLevel(t, checks, "hooks", "info")
	wantLevel(t, checks, "other_trackers", "ok")
	wantLevel(t, checks, "config", "info")
}

func TestDoctorPlainOutputIsAlignedAsTheContractShows(t *testing.T) {
	inInitialisedRepo(t)
	r := must(t, "doctor")
	if r.stderr != "" {
		t.Errorf("stderr: %q", r.stderr)
	}
	lines := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
	// A test binary carries no VCS stamp, so the revision line is there only
	// when the build has one; the shape is checked without it.
	lines = slices.DeleteFunc(lines, func(line string) bool { return regexp.MustCompile(`^\s+revision: `).MatchString(line) })
	want := []string{
		`^ok    tess            version: \S+ \(go\S+\)$`,
		`^ok    git             version: \d`,
		`^ok    repository      path: /.*\.git$`,
		`^ok    database        path: /.*tess\.db$`,
		`^                      schema: \d+$`,
		`^                      issues: 0$`,
		`^ok    prefix          prefix: t$`,
		`^info  remote          configured: none$`,
		`^                      fix: git remote add origin URL, then tess sync$`,
		`^info  sync            last: never$`,
		`^info  hooks           settings: \.claude/settings\.json$`,
		`^                      installed: none$`,
		`^                      fix: tess setup claude$`,
		`^ok    other_trackers  found: none$`,
		`^info  config          path: /.*config\.json$`,
		`^                      file: none$`,
		`^                      fix: tess config set KEY VALUE writes one; tess config list shows the keys$`,
		`^info  theme           theme: built-in$`,
	}
	if len(lines) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(want), r.stdout)
	}
	for i, re := range want {
		if !regexp.MustCompile(re).MatchString(lines[i]) {
			t.Errorf("line %d is %q, want %s", i+1, lines[i], re)
		}
	}
}

func TestDoctorRemoteIsOkWhenConfiguredAndTestedOnlyWhenAsked(t *testing.T) {
	root := copies(t, "a")
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "remote", "ok"); c.Facts["name"] != "origin" || c.Facts["url"] == "" || c.Facts["reachable"] != "" {
		t.Errorf("remote facts are %v, want the name and URL and nothing about reaching it", c.Facts)
	}
	checks, _ = doctor(t, 0, "--remote")
	if c := wantLevel(t, checks, "remote", "ok"); c.Facts["reachable"] != "yes" {
		t.Errorf("remote facts are %v, want it to say the remote was reached", c.Facts)
	}

	gitIn(t, filepath.Join(root, "a"), "remote", "set-url", "origin", filepath.Join(root, "nowhere.git"))
	checks, _ = doctor(t, 0)
	wantLevel(t, checks, "remote", "ok") // not tested, so nothing is known against it
	checks, _ = doctor(t, 0, "--remote") // a warning, and still exit 0
	wantLevel(t, checks, "remote", "warn")
}

func TestDoctorWithSeveralRemotesAndNoOriginSaysToNameOne(t *testing.T) {
	dir := inInitialisedRepo(t)
	gitIn(t, dir, "remote", "add", "one", filepath.Join(dir, "one.git"))
	gitIn(t, dir, "remote", "add", "two", filepath.Join(dir, "two.git"))
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "remote", "warn")
	if c.Fix == nil || !strings.Contains(*c.Fix, "--remote") {
		t.Errorf("fix is %v, want it to name --remote", c.Fix)
	}
}

func TestDoctorSyncSaysWhenAndHowManyIssuesChangedSince(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	must(t, "create", "First")
	must(t, "sync")
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "sync", "ok"); c.Facts["last"] != "2026-01-01T00:00:00Z" || c.Facts["changed since"] != "none" {
		t.Errorf("sync facts are %v", c.Facts)
	}
	must(t, "create", "Second")
	checks, _ = doctor(t, 0)
	if c := wantLevel(t, checks, "sync", "ok"); c.Facts["changed since"] != "1 issue" {
		t.Errorf("sync facts are %v", c.Facts)
	}
	must(t, "create", "Third")
	checks, _ = doctor(t, 0)
	if c := wantLevel(t, checks, "sync", "ok"); c.Facts["changed since"] != "2 issues" {
		t.Errorf("sync facts are %v", c.Facts)
	}
}

func TestDoctorSyncWarnsAfterAFailedSyncAndNamesTheCode(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	must(t, "sync")
	gitIn(t, filepath.Join(root, "a"), "remote", "set-url", "origin", filepath.Join(root, "nowhere.git"))
	if r := tess(t, "sync"); r.code != 1 {
		t.Fatalf("sync to nowhere: exit %d", r.code)
	}
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "sync", "warn")
	if !strings.Contains(c.Facts["last try"], "remote_not_found") || c.Facts["last"] != "2026-01-01T00:00:00Z" {
		t.Errorf("sync facts are %v, want the code and the last sync that worked", c.Facts)
	}
}

func TestDoctorSyncWarnsWhenTheLocalRefIsGone(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	must(t, "create", "First")
	must(t, "sync")
	gitIn(t, filepath.Join(root, "a"), "update-ref", "-d", "refs/tess/sync")
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "sync", "warn")
	if c.Facts["last"] != "2026-01-01T00:00:00Z" || c.Facts["snapshot"] == "" {
		t.Errorf("sync facts are %v, want the last sync and the lost snapshot", c.Facts)
	}
}

func TestDoctorSyncSaysWhenASyncIsRunningNow(t *testing.T) {
	root := copies(t, "a")
	inCopy(t, root, "a", "2026-01-01T00:00:00Z")
	must(t, "sync")
	release, err := sync.Lock(context.Background(), filepath.Join(root, "a", ".git", "tess.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "sync", "ok")
	if want := fmt.Sprintf("a sync is running now (pid %d, for ", os.Getpid()); !strings.Contains(c.Facts["running"], want) {
		t.Errorf("sync facts are %v, want running to say %q", c.Facts, want)
	}
	release()
	checks, _ = doctor(t, 0)
	if c := wantLevel(t, checks, "sync", "ok"); c.Facts["running"] != "" {
		t.Errorf("sync facts still say a sync is running: %v", c.Facts)
	}
}

func TestRunningSyncNoteWarnsWhenItHasRunTooLong(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 10, 0, 0, time.UTC)
	fresh := &sync.LockHolder{PID: 4812, Since: now.Add(-45 * time.Second)}
	if note, stuck := runningNote(fresh, now); note != "a sync is running now (pid 4812, for 45s)" || stuck {
		t.Errorf("fresh: %q stuck=%v", note, stuck)
	}
	old := &sync.LockHolder{PID: 4812, Since: now.Add(-7 * time.Minute)}
	if note, stuck := runningNote(old, now); note != "a sync has been running for 7m0s (pid 4812)" || !stuck {
		t.Errorf("old: %q stuck=%v", note, stuck)
	}
	if note, stuck := runningNote(nil, now); note != "" || stuck {
		t.Errorf("none: %q stuck=%v", note, stuck)
	}
}

func TestDoctorNeverSyncedWithoutARemoteStaysInfoAfterATry(t *testing.T) {
	inInitialisedRepo(t)
	tess(t, "sync") // no_remote: the remote check already says so
	checks, _ := doctor(t, 0)
	wantLevel(t, checks, "sync", "info")
}

func TestDoctorHooksAreOkOnceSetUpAndTessIsOnPath(t *testing.T) {
	inInitialisedRepo(t)
	must(t, "setup", "claude")
	onlyGitOnPath(t)
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "hooks", "warn"); !strings.Contains(c.Facts["tess"], "PATH") {
		t.Errorf("hooks facts are %v, want tess to say it is not on PATH", c.Facts)
	}
	tessOnPath(t)
	checks, _ = doctor(t, 0)
	wantLevel(t, checks, "hooks", "ok")
}

func TestDoctorHooksNameThisBinaryDirectoryWhenNoTessIsOnPath(t *testing.T) {
	inInitialisedRepo(t)
	must(t, "setup", "claude")
	onlyGitOnPath(t)
	self := thisTess(t)
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "hooks", "warn")
	if !strings.Contains(c.Facts["tess"], "PATH") || !strings.Contains(fixText(c), filepath.Dir(self)) {
		t.Errorf("hooks = %v fix %q, want the directory of the running binary in the fix", c.Facts, fixText(c))
	}
}

func TestDoctorHooksWarnWhenPathWouldRunADifferentTess(t *testing.T) {
	inInitialisedRepo(t)
	must(t, "setup", "claude")
	onlyGitOnPath(t)
	self := thisTess(t)
	other := fakeTess(t)
	t.Setenv("PATH", filepath.Dir(other)+string(os.PathListSeparator)+os.Getenv("PATH"))
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "hooks", "warn")
	if !strings.Contains(c.Facts["tess"], other) || c.Facts["this tess"] != self {
		t.Errorf("hooks facts are %v, want both %s and %s", c.Facts, other, self)
	}
	if !strings.Contains(fixText(c), filepath.Dir(self)) {
		t.Errorf("fix is %q, want the running binary's directory", fixText(c))
	}

	// A symlink to the running binary is the same binary.
	link := filepath.Join(t.TempDir(), "tess")
	if err := os.Symlink(self, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(link)+string(os.PathListSeparator)+os.Getenv("PATH"))
	checks, _ = doctor(t, 0)
	wantLevel(t, checks, "hooks", "ok")
}

func TestDoctorReadsTheUserSettingsFromClaudeConfigDir(t *testing.T) {
	inInitialisedRepo(t)
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	user := filepath.Join(dir, "settings.json")
	writeFile(t, user, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"bd prime"}]}]}}`)
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "other_trackers", "warn"); !strings.Contains(c.text(), "bd prime") || !strings.Contains(c.text(), user) {
		t.Errorf("check says %q, want the file under CLAUDE_CONFIG_DIR", c.text())
	}
	if got := fileText(t, user); !strings.Contains(got, "bd prime") {
		t.Errorf("doctor changed the user settings:\n%s", got)
	}
}

func TestDoctorReadsTheLocalSettingsToo(t *testing.T) {
	inInitialisedRepo(t)
	if err := os.Mkdir(".claude", 0o755); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(".claude", "settings.local.json")
	writeFile(t, local, `{"hooks":{"SessionEnd":[{"hooks":[{"type":"command","command":"beads sync"}]}]}}`)
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "other_trackers", "warn"); !strings.Contains(c.text(), "beads sync") || !strings.Contains(c.text(), ".claude/settings.local.json") {
		t.Errorf("check says %q, want the local file and the command", c.text())
	}
	// The local file is personal: the hooks check does not look for tess's hooks there.
	wantLevel(t, checks, "hooks", "info")
}

func TestDoctorHooksWarnWhenOnlyOneOfTheTwoIsThere(t *testing.T) {
	inInitialisedRepo(t)
	tessOnPath(t)
	if err := os.Mkdir(".claude", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, settingsFile, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"tess hook session-start"}]}]}}`)
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "hooks", "warn")
	if c.Fix == nil || *c.Fix != "tess setup claude" {
		t.Errorf("fix is %v", c.Fix)
	}
}

func TestDoctorNamesAnotherTrackersDirectoryAndHooksAndChangesNothing(t *testing.T) {
	root := filepath.Dir(inInitialisedRepo(t))
	if err := os.Mkdir(".beads", 0o755); err != nil {
		t.Fatal(err)
	}
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "other_trackers", "warn"); !strings.Contains(c.text(), ".beads") {
		t.Errorf("check says %q, want it to name .beads", c.text())
	}
	if err := os.Remove(".beads"); err != nil {
		t.Fatal(err)
	}

	const beads = `{"hooks":{"SessionEnd":[{"hooks":[{"type":"command","command":"bd sync"}]}]}}`
	if err := os.Mkdir(".claude", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, settingsFile, beads)
	checks, _ = doctor(t, 0)
	if c := wantLevel(t, checks, "other_trackers", "warn"); !strings.Contains(c.text(), "bd sync") ||
		!strings.Contains(c.text(), settingsFile) || !strings.Contains(c.text(), "SessionEnd") {
		t.Errorf("check says %q, want the file, the event and the command", c.text())
	}
	if got := fileText(t, settingsFile); got != beads {
		t.Errorf("doctor changed the settings:\n%s", got)
	}

	// The user's own settings are read too.
	writeFile(t, settingsFile, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo abducted"}]}]}}`)
	checks, _ = doctor(t, 0)
	wantLevel(t, checks, "other_trackers", "ok") // "bd" inside a word is no tracker
	home := filepath.Join(root, ".claude")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	user := filepath.Join(home, "settings.json")
	writeFile(t, user, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"/opt/beads/bin/beads prime"}]}]}}`)
	checks, _ = doctor(t, 0)
	if c := wantLevel(t, checks, "other_trackers", "warn"); !strings.Contains(c.text(), "beads prime") ||
		!strings.Contains(c.text(), "~/.claude/settings.json") {
		t.Errorf("check says %q, want the user's file and the command", c.text())
	}
}

func TestDoctorIgnoresOtherTrackersHooksOnOtherEvents(t *testing.T) {
	inInitialisedRepo(t)
	if err := os.Mkdir(".claude", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, settingsFile, `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"bd lint"}]}]}}`)
	checks, _ := doctor(t, 0)
	wantLevel(t, checks, "other_trackers", "ok")
}

func TestDoctorSaysSoWhenTheSettingsCannotBeRead(t *testing.T) {
	inInitialisedRepo(t)
	if err := os.Mkdir(".claude", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, settingsFile, `{ not json`)
	checks, _ := doctor(t, 0)
	wantLevel(t, checks, "hooks", "warn")
	if c := wantLevel(t, checks, "other_trackers", "warn"); !strings.Contains(c.text(), settingsFile) {
		t.Errorf("check says %q, want the file that can't be read", c.text())
	}
}

func TestDoctorTakesNoArguments(t *testing.T) {
	inInitialisedRepo(t)
	wantError(t, tess(t, "doctor", "origin", "--json"), "invalid_argument")
}

func TestDoctorRepositoryNamesASha256Repository(t *testing.T) {
	dir := inDir(t, isolate(t), "repo")
	if out, err := exec.Command("git", "init", "-q", "--object-format=sha256", ".").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	must(t, "init", "--prefix", "t")
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "repository", "ok")
	if !strings.Contains(c.Facts["path"], dir) || c.Facts["objects"] != "sha256" {
		t.Errorf("repository facts are %v, want the path and the object format", c.Facts)
	}
}

// userConfig points XDG_CONFIG_HOME at a fresh directory, writes text as
// the user config file there, and returns the file's path. An empty text
// writes no file.
func userConfig(t *testing.T, text string) string {
	t.Helper()
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	path := filepath.Join(xdg, "tesserae", "config.json")
	if text == "" {
		return path
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDoctorConfigIsInfoAndNamesThePathWhenThereIsNoFile(t *testing.T) {
	inInitialisedRepo(t)
	checks, _ := doctor(t, 0)
	want := filepath.Join(os.Getenv("HOME"), ".config", "tesserae", "config.json")
	if c := wantLevel(t, checks, "config", "info"); c.Facts["path"] != want || c.Facts["file"] != "none" {
		t.Errorf("config facts are %v, want path %q and no file", c.Facts, want)
	}

	path := userConfig(t, "")
	checks, _ = doctor(t, 0)
	if c := wantLevel(t, checks, "config", "info"); c.Facts["path"] != path || c.Facts["file"] != "none" {
		t.Errorf("config facts are %v, want the path under XDG_CONFIG_HOME", c.Facts)
	}
}

func TestDoctorConfigIsOkWithThePathWhenTheFileWasRead(t *testing.T) {
	inInitialisedRepo(t)
	path := userConfig(t, `{"display": {"color": "always", "symbols": "ascii"}, "later": 1}`)
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "config", "ok"); c.Facts["path"] != path {
		t.Errorf("config facts are %v, want path %q", c.Facts, path)
	}
	// The file says always, so doctor is styled by it; never is the flag's
	// to say, and shows the line as the words it is.
	r := tess(t, "doctor", "--color=never")
	if !regexp.MustCompile(`(?m)^ok    config          path: .*config\.json$`).MatchString(r.stdout) {
		t.Errorf("plain output:\n%s", r.stdout)
	}
}

func TestDoctorConfigWarnsWithTheLineOfInvalidJSON(t *testing.T) {
	inInitialisedRepo(t)
	path := userConfig(t, "{\n  \"display\": {\"color\": \"always\",}\n}\n")
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "config", "warn")
	if c.Facts["path"] != path || !strings.HasPrefix(c.Facts["error"], "line 2: ") {
		t.Errorf("config facts are %v, want the path and the line", c.Facts)
	}
	if !strings.Contains(fixText(c), path) {
		t.Errorf("fix is %q, want it to name the file", fixText(c))
	}
	r := tess(t, "doctor")
	if r.code != 0 || !regexp.MustCompile(`(?m)^warn  config          path: .*\n {22}error: line 2: .*\n {22}fix: `).MatchString(r.stdout) {
		t.Errorf("plain: exit %d\n%s", r.code, r.stdout)
	}
}

func TestDoctorConfigWarnsWithTheKeyAndTheBadValue(t *testing.T) {
	inInitialisedRepo(t)
	path := userConfig(t, `{"display": {"symbols": "emoji"}}`)
	checks, _ := doctor(t, 0)
	c := wantLevel(t, checks, "config", "warn")
	if want := `display.symbols is "emoji", not one of unicode, ascii, nerd-font`; c.Facts["error"] != want || c.Facts["path"] != path {
		t.Errorf("config facts are %v, want %q at %q", c.Facts, want, path)
	}
}

func TestDoctorConfigWarnsWhenTheFileCannotBeRead(t *testing.T) {
	inInitialisedRepo(t)
	path := userConfig(t, "")
	if err := os.MkdirAll(path, 0o755); err != nil { // a directory where the file goes
		t.Fatal(err)
	}
	checks, _ := doctor(t, 0)
	if c := wantLevel(t, checks, "config", "warn"); c.Facts["path"] != path || !strings.HasPrefix(c.Facts["error"], "can't read it: ") {
		t.Errorf("config facts are %v", c.Facts)
	}
}

// The file is the person's, not the repository's: it is checked wherever
// there is a repository to check, database or not, and never outside one,
// where the checks stop at repository (acceptance/README.md, "Doctor output").
func TestDoctorConfigIsCheckedWithoutADatabase(t *testing.T) {
	inRepo(t, "repo")
	path := userConfig(t, `{"display": {"color": "never"}}`)
	checks, _ := doctor(t, 1)
	if c := wantLevel(t, checks, "config", "ok"); c.Facts["path"] != path {
		t.Errorf("config facts are %v", c.Facts)
	}
}

// A level word is drawn in its role and the fix: prefix in the fix role
// (display.md, "Roles"); the padding, the check and the detail are not
// styled, and under never nothing is.
func TestDoctorLevelsAreStyledByRole(t *testing.T) {
	r := &report{}
	r.add("git", levelOK, "", f("version", "2.50"))
	r.add("sync", levelInfo, "", f("last", "never"))
	r.add("config", levelWarn, "mend it", f("error", "bad file"))
	r.add("database", levelFail, "tess init", f("path", "/x/tess.db"), f("error", "gone"))
	theme := display.DefaultTheme()

	var styled strings.Builder
	r.write(&styled, display.NewStyler(theme, display.ModeAlways, display.Depth(nil)))
	const blue = "\x1b[34m"
	want := green + "ok" + reset + "    git       version: 2.50\n" +
		blue + "info" + reset + "  sync      last: never\n" +
		yellow + "warn" + reset + "  config    error: bad file\n" +
		"                " + faint + "fix:" + reset + " mend it\n" +
		red + "fail" + reset + "  database  path: /x/tess.db\n" +
		"                error: gone\n" +
		"                " + faint + "fix:" + reset + " tess init\n"
	if styled.String() != want {
		t.Errorf("styled:\n%q\nwant:\n%q", styled.String(), want)
	}

	var plain strings.Builder
	r.write(&plain, display.NewStyler(theme, display.ModeNever, display.Depth(nil)))
	if strings.Contains(plain.String(), "\x1b") {
		t.Errorf("never still styles: %q", plain.String())
	}
	if plain.String() != unstyled(styled.String()) {
		t.Errorf("plain is not styled minus the escapes:\n%q\n%q", plain.String(), unstyled(styled.String()))
	}
}

// The whole of doctor, sync and an error: --color=always adds escape
// sequences and nothing else, and --color=never leaves none.
func TestDoctorUnderColorFlags(t *testing.T) {
	newProject(t)
	plain := tess(t, "doctor")
	styled := tess(t, "doctor", "--color=always")
	if !strings.Contains(styled.stdout, green+"ok"+reset) {
		t.Errorf("doctor --color=always has no green ok: %q", styled.stdout)
	}
	if unstyled(styled.stdout) != plain.stdout {
		t.Errorf("styled minus the escapes:\n%s\nplain:\n%s", unstyled(styled.stdout), plain.stdout)
	}
	if r := tess(t, "doctor", "--color=never"); strings.Contains(r.stdout, "\x1b") || r.stdout != plain.stdout {
		t.Errorf("doctor --color=never: %q", r.stdout)
	}
}
