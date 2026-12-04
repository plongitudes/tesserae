package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/plongitudes/tesserae/internal/tracker"
)

// `tess setup shell` makes t a shorthand for tess (tess-yji, 2026-12-04;
// cli.md, Commands). An alias in the user's rc file is the one form that
// needs no second binary and no PATH entry, and the trailing comment is how
// tess finds its own line again for --check and --remove.
const (
	aliasMark         = "# tess setup shell"
	codeNameTaken     = "name_taken"
	codeNoShell       = "unsupported_shell"
	shellNamesForHint = "bash, zsh, fish, sh, csh, tcsh"
)

// shellSpec is one shell tess can write an alias for: where its rc file is
// and how it spells an alias. bash, zsh and sh take `alias t=tess`; fish,
// csh and tcsh take `alias t tess`.
type shellSpec struct {
	name string
	file func() string
	line string
}

func shellSpecs() map[string]shellSpec {
	home := os.Getenv("HOME")
	eq := "alias t=tess  " + aliasMark
	sp := "alias t tess  " + aliasMark
	return map[string]shellSpec{
		"bash": {"bash", func() string { return filepath.Join(home, ".bashrc") }, eq},
		"zsh": {"zsh", func() string {
			if d := os.Getenv("ZDOTDIR"); d != "" {
				return filepath.Join(d, ".zshrc")
			}
			return filepath.Join(home, ".zshrc")
		}, eq},
		// fish reads every file in conf.d, so tess gets a file of its own
		// there rather than a line in config.fish.
		"fish": {"fish", func() string {
			cfg := os.Getenv("XDG_CONFIG_HOME")
			if cfg == "" {
				cfg = filepath.Join(home, ".config")
			}
			return filepath.Join(cfg, "fish", "conf.d", "tess.fish")
		}, sp},
		"sh":   {"sh", func() string { return filepath.Join(home, ".profile") }, eq},
		"csh":  {"csh", func() string { return filepath.Join(home, ".cshrc") }, sp},
		"tcsh": {"tcsh", func() string { return filepath.Join(home, ".tcshrc") }, sp},
	}
}

// definesT matches a line that gives t a meaning in any of the shells: an
// alias (with zsh's -g and the like allowed), a `t()` function, or a
// `function t`. Only whole words: `alias tt=` is not t.
var definesT = []*regexp.Regexp{
	regexp.MustCompile(`^\s*alias\s+(-\w+\s+)*t(=|\s|$)`),
	regexp.MustCompile(`^\s*(function\s+)?t\s*\(\s*\)`),
	regexp.MustCompile(`^\s*function\s+t(\s|;|$)`),
}

func definesTLine(line string) bool {
	for _, re := range definesT {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

// shellFor picks the shell: the --shell flag, else what $SHELL ends in.
// A flag value tess doesn't know is a command-line error; a $SHELL it
// doesn't know is a refusal, since the user typed nothing wrong.
func shellFor(flag string) (shellSpec, error) {
	specs := shellSpecs()
	if runtime.GOOS == "windows" {
		return shellSpec{}, &tracker.Error{Code: codeNoShell, Message: "tess writes aliases for Unix shells only"}
	}
	if flag != "" {
		spec, ok := specs[flag]
		if !ok {
			return shellSpec{}, usage("%q is not a shell tess has an alias file for; the shells are %s", flag, shellNamesForHint)
		}
		return spec, nil
	}
	env := os.Getenv("SHELL")
	hint := "--shell NAME picks one of " + shellNamesForHint
	if env == "" {
		return shellSpec{}, &tracker.Error{Code: codeNoShell, Message: "SHELL is not set, so tess does not know which shell to write for", Hint: hint}
	}
	spec, ok := specs[filepath.Base(env)]
	if !ok {
		return shellSpec{}, &tracker.Error{Code: codeNoShell, Message: fmt.Sprintf("SHELL is %s, and tess has no alias file for %s", env, filepath.Base(env)), Hint: hint}
	}
	return spec, nil
}

// rcFile is one rc file as read: its lines, which of them is tess's, and
// the first other line that defines t.
type rcFile struct {
	path  string
	lines []string // without their newlines; a missing file has none
	ours  int      // index of tess's line, or -1
	taken string   // a line that defines t and is not tess's, or ""
}

func readRC(path string) (rcFile, error) {
	rc := rcFile{path: path, ours: -1}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return rc, nil
	}
	if err != nil {
		return rc, err
	}
	text := strings.TrimSuffix(string(data), "\n")
	if text != "" {
		rc.lines = strings.Split(text, "\n")
	}
	for i, line := range rc.lines {
		switch {
		case strings.Contains(line, aliasMark):
			if rc.ours < 0 {
				rc.ours = i
			}
		case rc.taken == "" && definesTLine(line):
			rc.taken = strings.TrimSpace(line)
		}
	}
	return rc, nil
}

// write puts lines back as the file, creating its directory, and removes a
// file left empty (fish's conf.d file is tess's alone).
func (rc rcFile) write(lines []string) error {
	if len(lines) == 0 {
		err := os.Remove(rc.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(filepath.Dir(rc.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(rc.path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// tilde shows a path under the home directory as ~/..., as a user writes it.
func tilde(path string) string {
	home := os.Getenv("HOME")
	if home != "" && strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + path[len(home):]
	}
	return path
}

// bashWarning is set when the alias in ~/.bashrc will not reach a login
// shell: bash reads the first of ~/.bash_profile, ~/.bash_login and
// ~/.profile for those, and ~/.bashrc only if that file says so. The macOS
// Terminal opens login shells, so this is the common case there.
func bashWarning() string {
	home := os.Getenv("HOME")
	profile := filepath.Join(home, ".bash_profile")
	for _, name := range []string{".bash_profile", ".bash_login", ".profile"} {
		path := filepath.Join(home, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if strings.Contains(string(data), ".bashrc") {
			return ""
		}
		profile = path
		break
	}
	return fmt.Sprintf("bash login shells, which the macOS Terminal opens, read %s and not ~/.bashrc; add \"source ~/.bashrc\" to it to have the alias there too", tilde(profile))
}

type shellResult struct {
	Shell   string  `json:"shell"`
	File    string  `json:"file"`
	Line    string  `json:"line"`
	Written bool    `json:"written"`
	Warning *string `json:"warning"`
}

type shellRemoveResult struct {
	Shell   string `json:"shell"`
	File    string `json:"file"`
	Removed bool   `json:"removed"`
}

func (a *app) setupShellCommand() *cobra.Command {
	var shell string
	var check, remove bool
	cmd := &cobra.Command{
		Use:   "shell [--shell NAME] [--check|--remove]",
		Short: "Make t a shorthand for tess in your shell",
		Long: `Make t a shorthand for tess in your shell.

It adds one line to the rc file of your shell, the one SHELL names unless
--shell picks another, and leaves the rest of the file as it was:

  bash   ~/.bashrc                         alias t=tess  # tess setup shell
  zsh    $ZDOTDIR/.zshrc, else ~/.zshrc    alias t=tess  # tess setup shell
  fish   ~/.config/fish/conf.d/tess.fish   alias t tess  # tess setup shell
  sh     ~/.profile                        alias t=tess  # tess setup shell
  csh    ~/.cshrc                          alias t tess  # tess setup shell
  tcsh   ~/.tcshrc                         alias t tess  # tess setup shell

The alias is there for every shell you open afterwards; the output says how
to get it in the one you are in. The comment is how tess finds its line
again: --check says whether it is there, and --remove takes it out and
nothing else.

An existing t is left alone. If the file already defines t, as an alias or
a function, or a command named t is on PATH, tess refuses and writes
nothing. It reads only that one file, so a t defined in a file it sources
is not seen.

For bash, when the file login shells read (~/.bash_profile, ~/.bash_login
or ~/.profile) does not read ~/.bashrc, the output warns, since the macOS
Terminal opens login shells.`,
		Example: `  tess setup shell
  tess setup shell --shell fish
  tess setup shell --check     # exit status 1 if the alias is not there
  tess setup shell --remove    # take out only the line tess added`,
		Args: cobra.NoArgs,
		RunE: action(func(cmd *cobra.Command, args []string) error {
			if check && remove {
				return usage("--check and --remove can't be used together")
			}
			spec, err := shellFor(shell)
			if err != nil {
				return err
			}
			rc, err := readRC(spec.file())
			if err != nil {
				return err
			}
			shown := tilde(rc.path)
			if remove {
				if rc.ours < 0 {
					return a.print(shellRemoveResult{spec.name, rc.path, false}, func(w io.Writer) {
						fmt.Fprintf(w, "%s: nothing to remove\n", shown)
					})
				}
				kept := slices.Delete(slices.Clone(rc.lines), rc.ours, rc.ours+1)
				if err := rc.write(kept); err != nil {
					return err
				}
				return a.print(shellRemoveResult{spec.name, rc.path, true}, func(w io.Writer) {
					fmt.Fprintf(w, "%s: tess removed\n", shown)
				})
			}
			if rc.ours < 0 {
				if rc.taken != "" {
					return &tracker.Error{Code: codeNameTaken,
						Message: fmt.Sprintf("t is already defined in %s: %s", shown, rc.taken),
						Hint:    "remove that line, or keep it and call tess by name"}
				}
				if path, err := exec.LookPath("t"); err == nil {
					return &tracker.Error{Code: codeNameTaken,
						Message: fmt.Sprintf("t is already a command: %s", path),
						Hint:    "leave it, and call tess by name"}
				}
			}
			current := rc.ours >= 0 && rc.lines[rc.ours] == spec.line
			var warning *string
			if spec.name == "bash" {
				if w := bashWarning(); w != "" {
					warning = &w
				}
			}
			result := shellResult{Shell: spec.name, File: rc.path, Line: spec.line, Written: !current, Warning: warning}
			warn := func(w io.Writer) {
				if warning != nil {
					fmt.Fprintf(w, "warning: %s\n", *warning)
				}
			}
			if check {
				if !current {
					return &tracker.Error{Code: codeSetupNeeded,
						Message: fmt.Sprintf("t is not aliased to tess in %s", shown),
						Hint:    "run tess setup shell"}
				}
				return a.print(result, func(w io.Writer) {
					fmt.Fprintf(w, "%s: current\n", shown)
					warn(w)
				})
			}
			if current {
				return a.print(result, func(w io.Writer) {
					fmt.Fprintf(w, "%s: unchanged\n", shown)
					warn(w)
				})
			}
			lines := slices.Clone(rc.lines)
			if rc.ours >= 0 {
				// tess's line in an older form is brought up to date in place.
				lines[rc.ours] = spec.line
			} else {
				lines = append(lines, spec.line)
			}
			if err := rc.write(lines); err != nil {
				return err
			}
			return a.print(result, func(w io.Writer) {
				fmt.Fprintf(w, "%s: written\n", shown)
				fmt.Fprintf(w, "%s takes effect in new %s shells; for this one, run: source %s\n", strings.TrimSuffix(spec.line, "  "+aliasMark), spec.name, shown)
				warn(w)
			})
		}),
	}
	cmd.Flags().StringVar(&shell, "shell", "", "the shell to write for, by `NAME`: "+shellNamesForHint+" (default: the one SHELL names)")
	cmd.Flags().BoolVar(&check, "check", false, "write nothing; exit status 1 if the alias is not there")
	cmd.Flags().BoolVar(&remove, "remove", false, "take out the line tess added, and leave the rest")
	return cmd
}
