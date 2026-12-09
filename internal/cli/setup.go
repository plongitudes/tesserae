package cli

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/plongitudes/tesserae/internal/git"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// What `tess setup claude` keeps in a worktree (ADR-0019, items 3 to 6).
const (
	skillPath    = ".claude/skills/tess/SKILL.md"
	settingsPath = ".claude/settings.json"
	allowRule    = "Bash(tess *)"
)

// codeSetupNeeded is the code of a failed `setup claude --check`.
const codeSetupNeeded = "setup_needed"

//go:embed skill.md
var skillText []byte

// agentHook is one hook tess keeps in the settings: a group under an event
// that runs `tess hook ...`. Any hook entry whose command runs that is
// tess's, however it is wrapped (tess-gdo, 2026-12-01): two hooks running
// the same command would sync a session twice, so setup replaces a variant
// with the one current form, and says so, and --remove takes it out. A
// narrower mark (an exact command, a key in the entry) was considered: the
// first would leave a variant beside tess's own, the second is a key Claude
// Code's settings don't define and a hand copy loses.
type agentHook struct {
	event    string
	matcher  string // which sessions it runs for; none means all
	run      string // the tess command; also how tess knows the hook is its own
	installs bool   // in a cloud session without tess, install it first
	pathed   bool   // in a cloud session, put GOPATH/bin on its PATH first
}

// The two hooks. Stop, which runs when the agent finishes a turn, is the
// push point for a cloud session (ADR-0024): real sessions showed that
// neither archiving nor deleting one runs SessionEnd there, so the
// SessionEnd hook of ADR-0019 was taken out (tess-tls, 2026-12-08) and is
// in retiredHooks so that setup removes it from settings it wrote before.
var agentHooks = []agentHook{
	{event: "SessionStart", matcher: "startup|resume|compact", run: "tess hook session-start", installs: true},
	{event: "Stop", run: "tess hook stop", pathed: true},
}

// retiredHooks are hooks tess wrote once and no longer does. Setup takes
// them out and says so; doctor still reads their events for other
// trackers' hooks.
var retiredHooks = []agentHook{
	{event: "SessionEnd", run: "tess hook session-end"},
}

// hookEvents is every event tess has ever written a hook for.
func hookEvents() []agentHook {
	return append(append([]agentHook{}, agentHooks...), retiredHooks...)
}

// remoteEnv is the settings variable that carries origin's URL into a cloud
// session seeded from a bundle, which has no remote of its own (tess-jr6,
// 2026-12-08; sync.md, Hooks). It rides in `env` of the committed settings
// because nothing in such a session names the repository, and because
// Claude Code sets `env` for every command of the session, so the hooks
// and a `tess sync` typed by the agent all see it. A file of tess's own
// was the alternative; this adds nothing to the worktree.
const remoteEnv = "TESS_REMOTE"

// cloudInstall is the shell that puts tess on a Claude Code cloud session
// that lacks it (tess-4v5, 2026-12-03). The cloud image has Go, and the
// module proxy and GitHub are on its default network allowlist, but no tess;
// a SessionStart hook is the one thing in the repository that runs there
// before tess can, so the install has to be shell in the hook command and
// not a tess command. It is in the same command as the hook, not a hook of
// its own, because SessionStart hooks run in parallel and a separate one
// would race the hook that needs the binary. `go install` lands in
// $(go env GOPATH)/bin; that goes on this command's PATH for the hook that
// follows, and, through CLAUDE_ENV_FILE (Claude Code's way for a SessionStart
// hook to set the session's variables), on the PATH of every later Bash
// command. A failed install prints one fact to stdout, which the agent
// reads, and the session goes on untracked: a hook cannot and should not
// stop a session over issue tracking. The environment's setup script, which
// is cached across sessions, is the recommended route; this is the fallback
// for an environment nobody set one up for. @latest rather than a pinned
// version: the snapshot's format number refuses an incompatible pairing.
const cloudInstall = `if [ "$CLAUDE_CODE_REMOTE" = true ] && ! command -v tess >/dev/null 2>&1; then ` +
	`if go install github.com/plongitudes/tesserae/cmd/tess@latest >/dev/null 2>&1; then ` +
	`PATH="$(go env GOPATH)/bin:$PATH"; ` +
	`[ -n "$CLAUDE_ENV_FILE" ] && echo "export PATH=\"$(go env GOPATH)/bin:\$PATH\"" >>"$CLAUDE_ENV_FILE"; ` +
	`else echo "tess is not installed: go install failed, so issues are not tracked this session."; fi; fi; `

// cloudPath puts the tess that cloudInstall installed on a later hook's PATH
// (tess-tls, 2026-12-08). CLAUDE_ENV_FILE reaches only the Bash commands the
// agent runs, never another hook event (Claude Code's hooks reference), so a
// Stop hook written as the guarded command alone ran with the image's PATH,
// found no tess, and the guard kept it quiet: two real cloud sessions pushed
// nothing from the hook while the same command typed into Bash pushed at
// once. Cloud only, so a laptop's PATH is left as it is.
const cloudPath = `if [ "$CLAUDE_CODE_REMOTE" = true ]; then PATH="$(go env GOPATH)/bin:$PATH"; fi; `

// group is the hook as it stands in the settings. The command is wrapped so
// that a machine without tess starts and ends its sessions quietly.
func (h agentHook) group() *jsonObject {
	hook := newJSONObject()
	hook.set("type", "command")
	command := "command -v tess >/dev/null 2>&1 && " + h.run + " || true"
	if h.installs {
		command = cloudInstall + command
	}
	if h.pathed {
		command = cloudPath + command
	}
	hook.set("command", command)
	group := newJSONObject()
	if h.matcher != "" {
		group.set("matcher", h.matcher)
	}
	group.set("hooks", []any{hook})
	return group
}

// isOurs reports whether one entry of a group's hooks runs this tess command.
func (h agentHook) isOurs(entry any) bool {
	hook, ok := entry.(*jsonObject)
	if !ok {
		return false
	}
	command, _ := hook.values["command"].(string)
	return strings.Contains(command, h.run)
}

// count is how many hook entries in an event's groups are this hook.
func (h agentHook) count(groups []any) int {
	n := 0
	for _, group := range groups {
		if g, ok := group.(*jsonObject); ok {
			entries, _ := g.values["hooks"].([]any)
			for _, entry := range entries {
				if h.isOurs(entry) {
					n++
				}
			}
		}
	}
	return n
}

// strip takes this hook out of an event's groups, and with it any group
// that held nothing else. Other people's hooks and groups stay.
func (h agentHook) strip(groups []any) []any {
	kept := []any{}
	for _, group := range groups {
		g, ok := group.(*jsonObject)
		if !ok {
			kept = append(kept, group)
			continue
		}
		entries, _ := g.values["hooks"].([]any)
		others := []any{}
		for _, entry := range entries {
			if !h.isOurs(entry) {
				others = append(others, entry)
			}
		}
		switch {
		case len(others) == len(entries):
			kept = append(kept, group)
		case len(others) > 0:
			g.set("hooks", others)
			kept = append(kept, group)
		}
	}
	return kept
}

// objectIn returns the object under key, or nil when there is none.
func objectIn(o *jsonObject, key string) (*jsonObject, error) {
	switch v := o.values[key].(type) {
	case nil:
		return nil, nil
	case *jsonObject:
		return v, nil
	}
	return nil, fmt.Errorf("%q is not an object", key)
}

// arrayIn returns the array under key, or nil when there is none.
func arrayIn(o *jsonObject, key string) ([]any, error) {
	switch v := o.values[key].(type) {
	case nil:
		return nil, nil
	case []any:
		return v, nil
	}
	return nil, fmt.Errorf("%q is not an array", key)
}

// objectFor is objectIn, making the object when there is none.
func objectFor(o *jsonObject, key string) (*jsonObject, error) {
	child, err := objectIn(o, key)
	if child == nil && err == nil {
		child = newJSONObject()
		o.set(key, child)
	}
	return child, err
}

// installSettings puts the allow rule and the hooks into the settings and
// reports whether anything had to change. A hook that is there but not as
// tess writes it now, or there twice, is replaced by the one current group,
// and replaced names it, so a wrapper someone wrote is not lost in silence.
func installSettings(settings *jsonObject, remoteURL string) (changed bool, replaced, removed []string, err error) {
	permissions, err := objectFor(settings, "permissions")
	if err != nil {
		return false, nil, nil, err
	}
	allow, err := arrayIn(permissions, "allow")
	if err != nil {
		return false, nil, nil, err
	}
	if !containsJSON(allow, allowRule) {
		permissions.set("allow", append(allow, allowRule))
		changed = true
	}

	hooks, err := objectFor(settings, "hooks")
	if err != nil {
		return false, nil, nil, err
	}
	for _, h := range agentHooks {
		groups, err := arrayIn(hooks, h.event)
		if err != nil {
			return false, nil, nil, err
		}
		n := h.count(groups)
		if n == 1 && containsJSON(groups, h.group()) {
			continue
		}
		if n > 0 {
			replaced = append(replaced, fmt.Sprintf("a %s hook that ran %s", h.event, h.run))
		}
		hooks.set(h.event, append(h.strip(groups), h.group()))
		changed = true
	}
	for _, h := range retiredHooks {
		groups, err := arrayIn(hooks, h.event)
		if err != nil {
			return false, nil, nil, err
		}
		if h.count(groups) == 0 {
			continue
		}
		removed = append(removed, fmt.Sprintf("a %s hook that ran %s", h.event, h.run))
		setOrDrop(hooks, h.event, h.strip(groups))
		changed = true
	}
	dropIfEmpty(settings, "hooks", hooks)

	// origin's URL for cloud sessions (remoteEnv). One that names another
	// repository is replaced and said, as a hook in another form is: a
	// wrong URL fails silently in a cloud session. No origin, nothing
	// written and nothing said.
	if remoteURL != "" {
		env, err := objectFor(settings, "env")
		if err != nil {
			return false, nil, nil, err
		}
		if current, _ := env.values[remoteEnv].(string); current != remoteURL {
			if current != "" {
				replaced = append(replaced, "the "+remoteEnv+" env, "+current)
			}
			env.set(remoteEnv, remoteURL)
			changed = true
		}
	}
	return changed, replaced, removed, nil
}

// canonicalRemoteURL is a remote's URL as remoteEnv records it: for GitHub,
// https://github.com/OWNER/REPO whichever of the SSH, HTTPS and git forms
// origin uses, so two contributors' forms of one repository are one value
// and the cloud proxy, which rewrites SSH to HTTPS anyway, gets what it
// wants. Any other URL is kept as it is.
func canonicalRemoteURL(url string) string {
	url = strings.TrimSpace(url)
	var path string
	for _, prefix := range []string{"git@github.com:", "ssh://git@github.com/", "https://github.com/", "http://github.com/", "git://github.com/"} {
		if strings.HasPrefix(url, prefix) {
			path = strings.TrimPrefix(url, prefix)
			break
		}
	}
	if path == "" {
		return url
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	return "https://github.com/" + path
}

// originURL is the local origin's URL as remoteEnv records it, or "" when
// there is no origin.
func originURL(ctx context.Context) (string, error) {
	remotes, err := git.Repo{}.Remotes(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range remotes {
		if r.Name == "origin" {
			return canonicalRemoteURL(r.URL), nil
		}
	}
	return "", nil
}

// removeSettings takes the allow rule and the hooks out of the settings and
// reports whether anything was there. A container is dropped only when
// taking tess out of it left it empty.
func removeSettings(settings *jsonObject) (changed bool, err error) {
	permissions, err := objectIn(settings, "permissions")
	if err != nil {
		return false, err
	}
	if permissions != nil {
		allow, err := arrayIn(permissions, "allow")
		if err != nil {
			return false, err
		}
		if containsJSON(allow, allowRule) {
			others := []any{}
			for _, rule := range allow {
				if rule != allowRule {
					others = append(others, rule)
				}
			}
			setOrDrop(permissions, "allow", others)
			dropIfEmpty(settings, "permissions", permissions)
			changed = true
		}
	}

	hooks, err := objectIn(settings, "hooks")
	if err != nil {
		return false, err
	}
	if hooks != nil {
		for _, h := range hookEvents() {
			groups, err := arrayIn(hooks, h.event)
			if err != nil {
				return false, err
			}
			if h.count(groups) == 0 {
				continue
			}
			setOrDrop(hooks, h.event, h.strip(groups))
			dropIfEmpty(settings, "hooks", hooks)
			changed = true
		}
	}

	env, err := objectIn(settings, "env")
	if err != nil {
		return false, err
	}
	if env != nil {
		if _, ok := env.values[remoteEnv]; ok {
			env.delete(remoteEnv)
			dropIfEmpty(settings, "env", env)
			changed = true
		}
	}
	return changed, nil
}

func setOrDrop(o *jsonObject, key string, array []any) {
	if len(array) == 0 {
		o.delete(key)
		return
	}
	o.set(key, array)
}

func dropIfEmpty(o *jsonObject, key string, child *jsonObject) {
	if len(child.keys) == 0 {
		o.delete(key)
	}
}

func containsJSON(array []any, value any) bool {
	for _, element := range array {
		if jsonEqual(element, value) {
			return true
		}
	}
	return false
}

// fileChange is what one run of setup would do to one file.
type fileChange struct {
	path    string // relative to the top of the worktree, with slashes
	missing bool   // the file isn't there now
	changed bool   // the file is not as this run wants it
	content []byte // what to write when changed; nil to delete the file
	// replaced names hooks of tess's that were there in another form and
	// are rewritten, one per event; removed names hooks tess no longer
	// writes and takes out.
	replaced []string
	removed  []string
}

// readFile reads a file that may not be there.
func readFile(root, path string) (text []byte, missing bool, err error) {
	text, err = os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	return text, false, err
}

// skillChange plans the skill file: written whole, or deleted.
func skillChange(root string, remove bool) (fileChange, error) {
	text, missing, err := readFile(root, skillPath)
	if err != nil {
		return fileChange{}, err
	}
	change := fileChange{path: skillPath, missing: missing}
	if remove {
		change.changed = !missing
		return change, nil
	}
	change.changed = missing || !bytes.Equal(text, skillText)
	change.content = skillText
	return change, nil
}

// settingsChange plans the settings file: tess's entries merged in or taken
// out, everything else as it was. A file left with nothing in it by a
// removal is deleted.
func settingsChange(root string, remove bool, remoteURL string) (fileChange, error) {
	text, missing, err := readFile(root, settingsPath)
	if err != nil {
		return fileChange{}, err
	}
	change := fileChange{path: settingsPath, missing: missing}
	if missing && remove {
		return change, nil
	}
	settings, err := parseJSONObject(text)
	if err == nil {
		if remove {
			change.changed, err = removeSettings(settings)
		} else {
			change.changed, change.replaced, change.removed, err = installSettings(settings, remoteURL)
		}
	}
	if err != nil {
		return fileChange{}, invalidArgument(
			fmt.Sprintf("can't read %s as Claude Code settings: %v", settingsPath, err),
			"fix the file by hand, then run this again; tess has changed nothing in it")
	}
	if !remove || len(settings.keys) > 0 {
		change.content = formatJSON(settings)
	}
	return change, nil
}

// apply writes or deletes the file. A deletion also takes away the
// directories it leaves empty, up to the top of the worktree.
func (c fileChange) apply(root string) error {
	name := filepath.Join(root, filepath.FromSlash(c.path))
	if c.content != nil {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		return os.WriteFile(name, c.content, 0o644)
	}
	if err := os.Remove(name); err != nil {
		return err
	}
	for dir := filepath.Dir(name); dir != root; dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil { // not empty
			break
		}
	}
	return nil
}

// setupResult is `setup claude`'s JSON (acceptance/README.md, "Command
// results"); removeResult is the same for --remove.
type setupResult struct {
	Written   []string `json:"written"`
	Unchanged []string `json:"unchanged"`
	Replaced  []string `json:"replaced"` // hooks of tess's rewritten from another form
	Removed   []string `json:"removed"`  // hooks tess no longer writes, taken out
}

type removeResult struct {
	Removed   []string `json:"removed"`
	Unchanged []string `json:"unchanged"`
}

func (a *app) setupCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "setup claude [--check|--remove]\nsetup shell [--shell NAME] [--check|--remove]",
		Short: "Write the files that make tess easy to call: for an agent, or for you",
		Long: `Write the files that make tess easy to call: for an agent, or for you.

setup claude writes the Claude Code skill, hooks and allow rule into the
repository; setup shell makes t a shorthand for tess in your own shell. Each
has --check and --remove; see tess setup claude --help and tess setup shell --help.`,
		Example: `  tess setup claude
  tess setup claude --check
  tess setup shell
  tess setup shell --remove`,
		Args: func(cmd *cobra.Command, args []string) error {
			return usage("setup takes what to set up")
		},
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	}
	cmd.AddCommand(a.setupClaudeCommand())
	cmd.AddCommand(a.setupShellCommand())
	return cmd
}

func (a *app) setupClaudeCommand() *cobra.Command {
	var check, remove bool
	cmd := &cobra.Command{
		Use:   "claude [--check|--remove]",
		Short: "Write the Claude Code skill, hooks and allow rule for tess",
		Long: `Write the Claude Code skill, hooks and allow rule for tess.

It writes two files at the top of the worktree, meant to be committed:

  .claude/skills/tess/SKILL.md   how to work with tess, loaded when needed
  .claude/settings.json          a Bash(tess *) allow rule, and SessionStart and
                                 Stop hooks that run ` + "`tess hook ...`" + `

Both hooks do nothing on a machine without tess. The SessionStart hook has
one exception: in a Claude Code cloud session (CLAUDE_CODE_REMOTE=true),
which has Go but no tess, it first runs ` + "`go install`" + ` for the latest tess and
puts it on the session's PATH. If that fails it prints one line saying so
and the session goes on without issue tracking. Installing tess in the
environment's setup script is faster, since that is cached between sessions.

The Stop hook runs when the agent finishes a turn. In a cloud session it
syncs then, if an issue changed since the last sync, since the session's
machine is discarded with whatever was not sent; elsewhere it does nothing.
When the repository has an origin, its URL is recorded as TESS_REMOTE under
env, for GitHub as https://github.com/OWNER/REPO: a cloud session started
with ` + "`claude --cloud`" + ` from a terminal has no git remote, and there the hooks
and ` + "`tess sync`" + ` add origin from it.

Everything else in settings.json is kept. Running it again changes nothing
unless a file is missing or out of date. Any hook whose command runs
` + "`tess hook ...`" + ` counts as tess's, however it is wrapped: one in another
form, or more than one, is replaced by the one current hook, and the run
says so; one for an event tess no longer uses (SessionEnd, until 2026-12-08)
is taken out, and the run says so; --remove takes them all out.

If another issue tracker is wired into Claude Code here too, by hooks, a
skill or an MCP server, the agent may follow either one; tess does not look
for other trackers beyond what tess doctor reports. Take the other one out,
or tess, so that one tracker speaks.`,
		Example: `  tess setup claude
  tess setup claude --check     # exit status 1 if anything is missing or out of date
  tess setup claude --remove    # take out only what tess added`,
		Args: cobra.NoArgs,
		RunE: action(func(cmd *cobra.Command, args []string) error {
			if check && remove {
				return usage("--check and --remove can't be used together")
			}
			root, err := worktreeRoot(cmd.Context())
			if err != nil {
				return err
			}
			remoteURL, err := originURL(cmd.Context())
			if err != nil {
				return err
			}
			settings := func(root string, remove bool) (fileChange, error) {
				return settingsChange(root, remove, remoteURL)
			}
			// Both files are planned before either is touched, so a
			// settings file that can't be read stops the run whole.
			var changes []fileChange
			for _, plan := range []func(string, bool) (fileChange, error){skillChange, settings} {
				change, err := plan(root, remove)
				if err != nil {
					return err
				}
				changes = append(changes, change)
			}
			changed, unchanged, replaced, removed := []string{}, []string{}, []string{}, []string{}
			var problems []string
			for _, c := range changes {
				replaced = append(replaced, c.replaced...)
				removed = append(removed, c.removed...)
				switch {
				case !c.changed:
					unchanged = append(unchanged, c.path)
				case c.missing:
					changed = append(changed, c.path)
					problems = append(problems, c.path+" is missing")
				case len(c.replaced) > 0:
					changed = append(changed, c.path)
					problems = append(problems, c.path+" is out of date: "+strings.Join(c.replaced, " and ")+" is not as tess writes it")
				case len(c.removed) > 0:
					changed = append(changed, c.path)
					problems = append(problems, c.path+" is out of date: "+strings.Join(c.removed, " and ")+" is one tess no longer writes")
				default:
					changed = append(changed, c.path)
					problems = append(problems, c.path+" is out of date")
				}
			}
			if check {
				if len(problems) > 0 {
					return &tracker.Error{
						Code:    codeSetupNeeded,
						Message: strings.Join(problems, "; "),
						Hint:    "run `tess setup claude` to write what is missing or out of date",
					}
				}
				return a.print(setupResult{Written: changed, Unchanged: unchanged, Replaced: replaced, Removed: removed}, func(w io.Writer) {
					writePaths(w, "current", unchanged)
				})
			}
			for _, c := range changes {
				if c.changed {
					if err := c.apply(root); err != nil {
						return err
					}
				}
			}
			if remove {
				return a.print(removeResult{Removed: changed, Unchanged: unchanged}, func(w io.Writer) {
					writePaths(w, "tess removed", changed)
					writePaths(w, "nothing to remove", unchanged)
				})
			}
			return a.print(setupResult{Written: changed, Unchanged: unchanged, Replaced: replaced, Removed: removed}, func(w io.Writer) {
				writePaths(w, "written", changed)
				for _, r := range replaced {
					fmt.Fprintf(w, "replaced %s\n", r)
				}
				for _, r := range removed {
					fmt.Fprintf(w, "removed %s\n", r)
				}
				writePaths(w, "unchanged", unchanged)
			})
		}),
	}
	cmd.Flags().BoolVar(&check, "check", false, "write nothing; exit status 1 if anything is missing or out of date")
	cmd.Flags().BoolVar(&remove, "remove", false, "take out what tess added, and leave the rest")
	return cmd
}

func writePaths(w io.Writer, what string, paths []string) {
	for _, path := range paths {
		fmt.Fprintf(w, "%s: %s\n", path, what)
	}
}
