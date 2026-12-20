package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/plongitudes/tesserae/internal/display"
	"github.com/plongitudes/tesserae/internal/git"
	"github.com/plongitudes/tesserae/internal/sync"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// The levels of a doctor check (cli.md, Output). Info is a fact that is
// not a problem; only fail makes doctor exit 1.
const (
	levelOK   = "ok"
	levelInfo = "info"
	levelWarn = "warn"
	levelFail = "fail"
)

// doctorCheck is one check of `tess doctor`, and one element of its JSON
// (acceptance/README.md, "Doctor output"). A check is its facts, name and
// value, in the order they are shown; problems, one line each, when a check
// has a list of things wrong rather than one; and the fix, when there is
// one. Until tess-hmd (2026-12-20) a check was one detail string, which put
// a sync's time, count and last result in one sentence and left a theme
// file's problems nowhere to go.
type doctorCheck struct {
	Check    string   `json:"check"`
	Level    string   `json:"level"`
	Facts    facts    `json:"facts"`
	Problems []string `json:"problems,omitempty"`
	Fix      *string  `json:"fix"`
}

// A fact is one thing a check found, said as `name: value`.
type fact struct{ name, value string }

// facts are in the order they were found, and marshal as a JSON object in
// that order, which a map would not keep. Names are unique within a check;
// what repeats is a problem, not a fact.
type facts []fact

func (f facts) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, x := range f {
		if i > 0 {
			b.WriteByte(',')
		}
		name, err := json.Marshal(x.name)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(x.value)
		if err != nil {
			return nil, err
		}
		b.Write(name)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// errChecksFailed is doctor's error when a check is at fail. The report
// has said everything, so nothing more is printed.
var errChecksFailed = errors.New("a check failed")

// report is the checks made so far, in order.
type report struct {
	checks []doctorCheck
}

// add records a check. An empty fix is none.
func (r *report) add(name, level, fix string, found ...fact) {
	r.push(doctorCheck{Check: name, Level: level, Facts: facts(found)}, fix)
}

// push records c, with fix when it is not empty.
func (r *report) push(c doctorCheck, fix string) {
	if c.Facts == nil {
		c.Facts = facts{}
	}
	if fix != "" {
		c.Fix = &fix
	}
	r.checks = append(r.checks, c)
}

// f is a fact.
func f(name, value string) fact { return fact{name, value} }

func (r *report) failed() bool {
	for _, c := range r.checks {
		if c.Level == levelFail {
			return true
		}
	}
	return false
}

// levelRoles are the roles the level words are drawn in (display.md,
// "Roles"). The word is the carrier; the colour restates it.
var levelRoles = map[string]display.Role{
	levelOK:   display.RoleOK,
	levelInfo: display.RoleInfo,
	levelWarn: display.RoleWarn,
	levelFail: display.RoleFail,
}

// write prints the report as plain text: one block per check, the level
// and the name in columns and the facts one per line, the first on the
// check's line and the rest aligned under it, then the problems, then the
// fix. The level word is in its level's role and the `fix:` prefix in the
// fix role; everything else is text. The level's column is padded outside
// the styled word, so that plain output is styled output minus the escapes
// (display.md, principle 2). The name column is as wide as the longest name
// in the report plus two: a fixed twelve overflowed on other_trackers.
func (r *report) write(w io.Writer, style display.Styler) {
	width := 0
	for _, c := range r.checks {
		width = max(width, len(c.Check)+2)
	}
	for _, c := range r.checks {
		var lines []string
		for _, x := range c.Facts {
			lines = append(lines, style.Render(display.RoleText, x.name+": "+x.value))
		}
		for _, p := range c.Problems {
			lines = append(lines, style.Render(display.RoleText, p))
		}
		if c.Fix != nil {
			lines = append(lines, style.Render(display.RoleFix, "fix:")+" "+style.Render(display.RoleText, *c.Fix))
		}
		if len(lines) == 0 {
			lines = []string{""}
		}
		pad := strings.Repeat(" ", max(0, 6-len(c.Level)))
		head := style.Render(levelRoles[c.Level], c.Level) + pad + style.Render(display.RoleText, fmt.Sprintf("%-*s", width, c.Check))
		fmt.Fprintln(w, strings.TrimRight(head+lines[0], " "))
		indent := strings.Repeat(" ", 6+width)
		for _, line := range lines[1:] {
			fmt.Fprintln(w, indent+line)
		}
	}
}

func (a *app) doctorCommand() *cobra.Command {
	var reach bool
	cmd := &cobra.Command{
		Use:   "doctor [--remote]",
		Short: "Check the setup: git, the database, the remote, sync and the hooks",
		Long: `Check the setup: git, the database, the remote, sync and the hooks.

Prints one block per check: ok, info, warn or fail, the check's name, and
what was found as "name: value" lines; a list of problems when there are
several; and a "fix:" line when there is something to do. An info is a fact
that is not a problem, such as a copy that has never synced. The exit status
is 1 only when a check is at fail.

The checks, in order: tess (this build), git, repository, database, prefix,
remote, sync (when this copy last synced, and how many issues changed
since), hooks (those of ` + "`tess setup claude`" + `), other_trackers (another
issue tracker's hooks or directory beside tess), config (your own config
file: where it is, and what is wrong with it when it cannot be used) and
theme (the theme file display.theme names, with every entry in it that tess
ignores). Nothing is changed. Only
--remote uses the network: it fetches from the remote to see that it can be
reached.`,
		Example: `  tess doctor
  tess doctor --remote
  tess doctor --json`,
		Args: cobra.NoArgs,
		RunE: action(func(cmd *cobra.Command, args []string) error {
			r := examine(cmd.Context(), reach)
			if err := a.print(r.checks, func(w io.Writer) { r.write(w, a.view.Styler) }); err != nil {
				return err
			}
			if r.failed() {
				return errChecksFailed
			}
			return nil
		}),
	}
	cmd.Flags().BoolVar(&reach, "remote", false, "also fetch from the remote, to see that it can be reached")
	return cmd
}

// examine makes the checks, in the order of sync.md, "Command surface". A
// check that the ones after it rest on stops them when it fails: without
// git or a repository there is nothing more to look at, and without a
// database there is no prefix and no sync state.
func examine(ctx context.Context, reach bool) *report {
	r := &report{checks: []doctorCheck{}}
	r.build(describe(readBuildInfo()))

	version, err := git.Version(ctx)
	if err != nil {
		r.add("git", levelFail, "install git and put it on PATH", f("error", err.Error()))
		return r
	}
	r.add("git", levelOK, "", f("version", version))

	commonDir, err := git.Repo{}.CommonDir(ctx)
	if err != nil {
		r.add("repository", levelFail, "run tess inside a repository, or `git init` here first", f("error", message(err)))
		return r
	}
	repository := facts{f("path", commonDir)}
	if format, err := (git.Repo{}).ObjectFormat(ctx); err == nil && format != "sha1" {
		repository = append(repository, f("objects", format))
	}
	r.add("repository", levelOK, "", repository...)

	path := filepath.Join(commonDir, databaseName)
	state, err := sync.ReadState(ctx, "", path)
	var refusal *tracker.Error
	switch {
	case err == nil:
		r.add("database", levelOK, "", f("path", path), f("schema", fmt.Sprint(state.Schema)), f("issues", fmt.Sprint(state.Issues)))
		r.add("prefix", levelOK, "", f("prefix", state.Prefix))
	case errors.As(err, &refusal) && refusal.Code == tracker.CodeNotInitialized:
		r.add("database", levelFail, "tess init", f("path", path), f("error", "no database there"))
	default:
		r.add("database", levelFail, "if a newer tess wrote this database, upgrade tess",
			f("path", path), f("error", fmt.Sprintf("can't read it: %v", err)))
	}

	r.remote(ctx, reach)
	if state != nil {
		r.sync(state)
	}

	root, err := git.Repo{}.WorktreeRoot(ctx)
	if err != nil {
		// A bare repository, or under .git: no settings file of its own.
		root = ""
	}
	r.hooks(root)
	r.otherTrackers(root)
	configPath, known := display.ConfigPath(runtime.GOOS, os.Getenv)
	r.config(configPath, known)
	r.theme(configPath, known)
	return r
}

// theme reports the theme file display.theme names (display.md, "Theme";
// tess-sy6): info with built-in when none is named, ok with the file's
// path when it loaded whole, and warn when the file is missing or cannot
// be used (the built-in theme applies) or has entries tess ignores (the
// built-in look applies to each; every one is listed, since a person
// fixing a theme wants the whole list at once). Never a fail: output is
// still right, only not as the person asked.
func (r *report) theme(configPath string, known bool) {
	const name = "theme"
	if !known {
		r.add(name, levelInfo, "", f("theme", display.BuiltInTheme))
		return
	}
	cfg, err := display.LoadConfig(configPath)
	if err != nil || cfg.Theme == "" {
		// A config file that cannot be used is the config check's news.
		r.add(name, levelInfo, "", f("theme", display.BuiltInTheme))
		return
	}
	path := display.ThemePath(configPath, cfg.Theme)
	_, problems, err := display.LoadTheme(path)
	found := facts{f("theme", cfg.Theme), f("path", path)}
	unset := "correct " + path + " by hand, or tess config unset display.theme to use the built-in theme"
	switch {
	case errors.Is(err, os.ErrNotExist):
		r.add(name, levelWarn, "put the file back, or tess config unset display.theme to use the built-in theme",
			append(found, f("file", "none, so the built-in theme applies"))...)
	case errors.Is(err, display.ErrConfigInvalid):
		r.add(name, levelWarn, unset, append(found, f("error", err.Error()+", so the built-in theme applies"))...)
	case err != nil:
		r.add(name, levelWarn, "make "+path+" a file you can read, or tess config unset display.theme",
			append(found, f("error", fmt.Sprintf("can't read it: %v, so the built-in theme applies", err)))...)
	case len(problems) > 0:
		r.push(doctorCheck{Check: name, Level: levelWarn, Problems: problems,
			Facts: append(found, f("ignored", fmt.Sprintf("%d entries, each at its built-in look", len(problems))))},
			"correct "+path+" by hand; tess config theme "+cfg.Theme+" checks it")
	default:
		r.add(name, levelOK, "", found...)
	}
}

// build is the first check, this binary, always ok: every other fact is
// read against the build that produced it (tess-hmd). The facts are the
// ones `tess version` prints, in its words.
func (r *report) build(b build) {
	found := facts{f("version", fmt.Sprintf("%s (%s)", b.Version, b.Go))}
	if rev := shortRevision(b.Revision); rev != "" {
		if b.Modified {
			rev += ", modified"
		}
		found = append(found, f("revision", rev))
	}
	r.add("tess", levelOK, "", found...)
}

// config reports the user config file (display.md, "User config";
// acceptance/README.md, "Loop 3"): ok with its path when it was read, info
// when there is none (with the fix that creates one), and warn with what was
// wrong when it is there and cannot be used. It is never a fail: every command treats such a file as
// absent and runs on the defaults, so nothing is broken, only ignored, and
// doctor is the one place that says so. known is false when there is no
// home directory to look in.
func (r *report) config(path string, known bool) {
	const name = "config"
	if !known {
		r.add(name, levelInfo, "", f("path", "unknown: there is no home directory to look in"))
		return
	}
	_, err := display.LoadConfig(path)
	fix := "correct " + path + " by hand, or delete it to use the defaults"
	switch {
	case err == nil:
		r.add(name, levelOK, "", f("path", path))
	case errors.Is(err, os.ErrNotExist):
		// An info with a fix, as remote without a remote is: a missing file
		// is a fact, and the fix is how to have one (acceptance/README.md,
		// "Loop 3"; tess-s6t).
		r.add(name, levelInfo, "tess config set KEY VALUE writes one; tess config list shows the keys", f("path", path), f("file", "none"))
	case errors.Is(err, display.ErrConfigInvalid):
		r.add(name, levelWarn, fix, f("path", path), f("error", err.Error()))
	default:
		r.add(name, levelWarn, "make "+path+" a file you can read, or delete it to use the defaults", f("path", path), f("error", fmt.Sprintf("can't read it: %v", err)))
	}
}

// message is an error's text without its code or hint.
func message(err error) string {
	var refusal *tracker.Error
	if errors.As(err, &refusal) {
		return refusal.Message
	}
	return err.Error()
}

// issueCount is "1 issue", "3 issues", and none for no issues at all.
func issueCount(n int, none string) string {
	switch n {
	case 0:
		return none
	case 1:
		return "1 issue"
	}
	return fmt.Sprintf("%d issues", n)
}

// remote checks that there is a remote a sync would use and, when asked,
// that it can be reached. An unreachable remote is a warning: the issues
// here are as usable as before.
func (r *report) remote(ctx context.Context, reach bool) {
	const name = "remote"
	remotes, err := git.Repo{}.Remotes(ctx)
	if err != nil {
		r.add(name, levelWarn, "see `git remote -v`", f("error", message(err)))
		return
	}
	if len(remotes) == 0 {
		r.add(name, levelInfo, "git remote add origin URL, then tess sync", f("configured", "none"))
		return
	}
	chosen, err := sync.FindRemote(ctx, "", "", reach)
	var refusal *tracker.Error
	switch {
	case err == nil:
		found := facts{f("name", chosen)}
		for _, remote := range remotes {
			if remote.Name == chosen {
				found = append(found, f("url", remote.URL))
			}
		}
		if reach {
			found = append(found, f("reachable", "yes"))
		}
		r.add(name, levelOK, "", found...)
	case errors.As(err, &refusal) && refusal.Code == sync.CodeNoRemote:
		names := make([]string, len(remotes))
		for i, remote := range remotes {
			names[i] = remote.Name
		}
		r.add(name, levelWarn, "name the one to sync with: tess sync --remote NAME",
			f("remotes", strings.Join(names, ", ")), f("error", fmt.Sprintf("%d remotes and none is origin", len(names))))
	case errors.As(err, &refusal) && git.IsUnreachable(refusal.Code):
		r.add(name, levelWarn, strings.ReplaceAll(refusal.Hint, "`", ""), f("error", fmt.Sprintf("%s (%s)", refusal.Message, refusal.Code)))
	default:
		r.add(name, levelWarn, "see `git remote -v`", f("error", message(err)))
	}
}

// stuckAfter is how long a sync may hold the lock before doctor calls it
// stuck: well past the 30 seconds a second sync waits for it.
const stuckAfter = 5 * time.Minute

// runningNote says what the lock file says about a sync holding it now:
// "" when none does. stuck is true when it has held the lock longer than
// stuckAfter, which with flock means a live process that is not finishing.
func runningNote(running *sync.LockHolder, now time.Time) (note string, stuck bool) {
	if running == nil {
		return "", false
	}
	age := now.Sub(running.Since).Round(time.Second)
	if age >= stuckAfter {
		return fmt.Sprintf("a sync has been running for %s (pid %d)", age, running.PID), true
	}
	return fmt.Sprintf("a sync is running now (pid %d, for %s)", running.PID, age), false
}

// sync reports when this copy last synced, how the last try went, how
// many issues have changed since, and whether a sync is running now.
func (r *report) sync(state *sync.State) {
	const name = "sync"
	// Having no remote is the remote check's news, not a sync that failed.
	failed := state.LastResult != "" && state.LastResult != sync.ResultOK && state.LastResult != sync.CodeNoRemote
	note, stuck := runningNote(state.Running, time.Now())
	level, fix := levelOK, ""
	var found facts
	lastTry := f("last try", fmt.Sprintf("failed (%s)", state.LastResult))
	switch {
	case state.LastAt.IsZero() && failed:
		level, fix = levelWarn, "tess sync"
		found = facts{f("last", "never"), lastTry}
	case state.LastAt.IsZero():
		level = levelInfo
		found = facts{f("last", "never")}
	case !state.HasLKG:
		level, fix = levelWarn, "tess sync"
		found = facts{f("last", state.LastAt.UTC().Format(time.RFC3339)),
			f("snapshot", "gone from git; the next sync merges without it")}
	case failed:
		level, fix = levelWarn, "tess sync"
		found = facts{f("last", state.LastAt.UTC().Format(time.RFC3339)),
			f("changed since", issueCount(state.Changed, "none")), lastTry}
	default:
		found = facts{f("last", state.LastAt.UTC().Format(time.RFC3339)),
			f("changed since", issueCount(state.Changed, "none"))}
	}
	if stuck {
		level = levelWarn
		fix = fmt.Sprintf("wait for it, or stop process %d if it is stuck", state.Running.PID)
	}
	if note != "" {
		found = append(found, f("running", note))
	}
	r.add(name, level, fix, found...)
}

// claudeSettings reads the hooks object of a Claude Code settings file. A
// file that isn't there has none; one that can't be read is an error.
func claudeSettings(file string) (hooks *jsonObject, err error) {
	text, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	settings, err := parseJSONObject(text)
	if err != nil {
		return nil, err
	}
	return objectIn(settings, "hooks")
}

// hooks checks for the hooks of `tess setup claude` in the repository's
// settings, and for a tess on PATH for them to run. root is the top of the
// worktree, or empty where there is none.
func (r *report) hooks(root string) {
	const name = "hooks"
	settings := f("settings", settingsPath)
	if root == "" {
		r.add(name, levelInfo, "", f("settings", "none: no working tree here to hold "+settingsPath))
		return
	}
	hooks, err := claudeSettings(filepath.Join(root, filepath.FromSlash(settingsPath)))
	if err != nil {
		r.add(name, levelWarn, "fix the file by hand, then tess setup claude", settings, f("error", fmt.Sprintf("can't read it: %v", err)))
		return
	}
	var present, absent []string
	for _, h := range agentHooks {
		var groups []any
		if hooks != nil {
			groups, _ = arrayIn(hooks, h.event)
		}
		if h.count(groups) > 0 {
			present = append(present, h.event)
		} else {
			absent = append(absent, h.event)
		}
	}
	installed := f("installed", strings.Join(present, ", "))
	switch {
	case len(present) == 0:
		// An info with a fix: not set up is a fact, and the fix is how to be.
		r.add(name, levelInfo, "tess setup claude", settings, f("installed", "none"))
	case len(absent) > 0:
		r.add(name, levelWarn, "tess setup claude", settings, installed, f("missing", strings.Join(absent, ", ")))
	default:
		// The hooks run whatever `tess` PATH finds. Is that this binary?
		self, selfErr := executable()
		found, lookErr := exec.LookPath("tess")
		switch {
		case lookErr != nil:
			fix := "put the tess binary in a directory on PATH"
			if selfErr == nil {
				fix = "put " + filepath.Dir(self) + " on PATH, or copy " + self + " into a directory that is"
			}
			r.add(name, levelWarn, fix, settings, installed, f("tess", "not on PATH, so the hooks do nothing"))
		case selfErr == nil && !sameFile(self, found):
			r.add(name, levelWarn, "put "+filepath.Dir(self)+" ahead of "+filepath.Dir(found)+" on PATH, or replace "+found,
				settings, installed, f("tess", found+", which the hooks will run"), f("this tess", self))
		default:
			r.add(name, levelOK, "", settings, installed, f("tess", found))
		}
	}
}

// executable is os.Executable, a variable so tests can be a tess elsewhere.
var executable = os.Executable

// sameFile reports whether two paths are one file, symlinks followed.
func sameFile(a, b string) bool {
	sa, err := os.Stat(a)
	if err != nil {
		return false
	}
	sb, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(sa, sb)
}

// userSettingsFile is the user's Claude settings file: under
// CLAUDE_CONFIG_DIR when that is set, else ~/.claude. The label is how
// doctor names it.
func userSettingsFile() (path, label string, ok bool) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		path = filepath.Join(dir, "settings.json")
		return path, path, true
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", false
	}
	return filepath.Join(home, filepath.FromSlash(settingsPath)), "~/" + settingsPath, true
}

// otherTracker matches a hook command that names bd or beads.
var otherTracker = regexp.MustCompile(`\b(bd|beads)\b`)

// localSettingsPath is the personal, uncommitted settings file beside
// settingsPath. tess writes nothing there; doctor reads it for other
// trackers' hooks only.
const localSettingsPath = ".claude/settings.local.json"

// otherTrackers looks for another issue tracker working beside tess: its
// hooks on the events tess uses, in the repository's Claude settings
// (shared and local) or the user's, or its directory at the top of the
// worktree. It reads those three files and that directory's name, and
// changes nothing.
func (r *report) otherTrackers(root string) {
	const name = "other_trackers"
	type file struct{ label, path string }
	var files []file
	if root != "" {
		files = append(files,
			file{settingsPath, filepath.Join(root, filepath.FromSlash(settingsPath))},
			file{localSettingsPath, filepath.Join(root, filepath.FromSlash(localSettingsPath))})
	}
	if path, label, ok := userSettingsFile(); ok && (root == "" || path != filepath.Join(root, filepath.FromSlash(settingsPath))) {
		files = append(files, file{label, path})
	}
	var found []string
	for _, f := range files {
		hooks, err := claudeSettings(f.path)
		if err != nil {
			found = append(found, fmt.Sprintf("can't read %s to look (%v)", f.label, err))
			continue
		}
		if hooks == nil {
			continue
		}
		for _, h := range hookEvents() {
			groups, _ := arrayIn(hooks, h.event)
			for _, command := range hookCommandsIn(groups) {
				if otherTracker.MatchString(command) {
					found = append(found, fmt.Sprintf("%s %s hook: %s", f.label, h.event, command))
				}
			}
		}
	}
	if root != "" {
		if info, err := os.Stat(filepath.Join(root, ".beads")); err == nil && info.IsDir() {
			found = append(found, ".beads/ directory")
		}
	}
	if len(found) == 0 {
		r.add(name, levelOK, "", f("found", "none"))
		return
	}
	r.push(doctorCheck{Check: name, Level: levelWarn, Facts: facts{f("found", fmt.Sprint(len(found)))}, Problems: found},
		"once its issues are in tess (tess import PATH), take the other tracker's hooks and directory out by hand")
}

// hookCommandsIn lists the command of every hook in an event's groups.
func hookCommandsIn(groups []any) []string {
	var commands []string
	for _, group := range groups {
		g, ok := group.(*jsonObject)
		if !ok {
			continue
		}
		entries, _ := g.values["hooks"].([]any)
		for _, entry := range entries {
			if hook, ok := entry.(*jsonObject); ok {
				if command, _ := hook.values["command"].(string); command != "" {
					commands = append(commands, command)
				}
			}
		}
	}
	return commands
}
