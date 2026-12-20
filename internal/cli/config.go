package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/plongitudes/tesserae/internal/display"
	"github.com/plongitudes/tesserae/internal/tracker"
)

// codeConfigInvalid is the code when the user config file is there and
// cannot be used (acceptance/README.md, "Errors").
const codeConfigInvalid = "config_invalid"

// configValue is what `config get` prints, and one row of `config list`.
type configValue struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source string `json:"source"` // file or default
}

type configSetResult struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

type configUnsetResult struct {
	Key     string `json:"key"`
	Path    string `json:"path"`
	Removed bool   `json:"removed"`
}

// configCommand is `tess config`: the user config file without an editor
// (display.md, "User config"; tess-s6t). The verbs are git config's since
// 2.46, list, get, set and unset; edit is left out because the file has two
// keys and no sections. It runs outside a repository, since the file is the
// person's and not the repository's, and it is not in the orientation, like
// setup and version: a setup-time command.
func (a *app) configCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config list\nconfig get KEY\nconfig set KEY VALUE\nconfig unset KEY",
		Short: "Read and set your display preferences",
		Long: `Read and set your display preferences, which live in your own config file,
not the repository: $XDG_CONFIG_HOME/tess/config.json, else
~/.config/tess/config.json (%AppData%\tess\config.json on Windows).

` + keyTable() + `

get and list show what tess will do: a key the file does not set shows its
default, marked (default). They read the file alone, not --color or
NO_COLOR, which win over the file when tess runs. set creates the file on
its first write and keeps whatever else is in it; unset takes one key out.
A file that is not valid JSON is refused, not overwritten; tess doctor
says what is wrong with it.

A theme is a file under themes/ beside the config file; tess config theme
prints the one in use to start from, and checks one by name.`,
		Example: `  tess config list
  tess config get display.symbols
  tess config set display.symbols ascii
  tess config unset display.color
  tess config theme         # the theme in use, as a file to start your own from`,
		Args: func(cmd *cobra.Command, args []string) error {
			return usage("config takes what to do: list, get, set or unset")
		},
		RunE: func(cmd *cobra.Command, args []string) error { return nil },
	}
	cmd.AddCommand(a.configListCommand(), a.configGetCommand(), a.configSetCommand(), a.configUnsetCommand(), a.configThemeCommand())
	return cmd
}

// configThemeCommand is `tess config theme [NAME]`: a theme as a file. With
// no name it is the theme in use, the built-in one or the chosen file laid
// over it, which is the file a person copies to start a theme of their own;
// with a name it is that file laid over the built-in theme, and its bad
// entries on stderr, one per line, exit 1 when there are any, so the verb
// is also the lint. The output is JSON whatever --json says, because the
// thing printed is a file, and it is pretty-printed always: switching on
// whether stdout is a pipe is the auto-detection this project ruled out
// (display.md, "Theme"; tess-sy6).
func (a *app) configThemeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "theme [NAME]",
		Short: "Print a theme as a file: the one in use, or the one named",
		Long: `Print a theme as a file: the one in use, or the one named.

With no name, the theme tess is using: the built-in one, or the file
display.theme names laid over it. Send it to a file under themes/ beside
your config file, edit it, and set display.theme to the file's name.

With a name, that theme file laid over the built-in theme, and every entry
in it that tess ignores, one per line on stderr; the exit status is 1 when
there are any. A colour is an ANSI name (red, bright-blue), default, faint,
#rrggbb or 0-255; a symbol is one glyph. The output is JSON always.`,
		Example: `  tess config theme         # send it to ~/.config/tesserae/themes/mine.json to start your own
  tess config theme mine    # check a theme file: its problems, one per line`,
		Args: cobra.MaximumNArgs(1),
		RunE: action(func(cmd *cobra.Command, args []string) error {
			path, err := configPath()
			if err != nil {
				return err
			}
			name := ""
			if len(args) == 1 {
				name = args[0]
			} else {
				cfg, _ := display.LoadConfig(path)
				name = cfg.Theme
			}
			theme := display.DefaultTheme()
			var problems []string
			if name != "" {
				file := display.ThemePath(path, name)
				theme, problems, err = display.LoadTheme(file)
				switch {
				case err == nil:
				case len(args) == 0:
					// The theme in use is the built-in one when the file has
					// gone or cannot be used; doctor says so.
					problems = nil
				case os.IsNotExist(err):
					return usage("%s is not a theme: no file at %s", name, file)
				default:
					return a.configError(file, err)
				}
			}
			if _, err := a.stdout.Write(display.ThemeJSON(theme)); err != nil {
				return err
			}
			if len(problems) > 0 {
				for _, p := range problems {
					fmt.Fprintln(a.stderr, a.errWords("%s", p))
				}
				return errThemeProblems
			}
			return nil
		}),
	}
}

// errThemeProblems is `config theme NAME`'s error when the file has entries
// tess ignores. They are already on stderr, so nothing more is printed.
var errThemeProblems = errors.New("the theme has entries tess ignores")

// keyTable is the keys, their values and defaults, for the help. It is
// generated from display.Keys so the help cannot say something the loader
// does not accept.
func keyTable() string {
	var b strings.Builder
	b.WriteString("Keys, the values each takes, and the default:\n\n")
	width, valuesWidth := 0, 0
	for _, key := range display.Keys {
		width = max(width, len(key.Name))
		valuesWidth = max(valuesWidth, len(takes(key)))
	}
	for _, key := range display.Keys {
		fmt.Fprintf(&b, "  %-*s  %-*s  %s\n", width, key.Name, valuesWidth, takes(key), key.Default)
	}
	return strings.TrimRight(b.String(), "\n")
}

// takes is what a key's value may be, for the help and for a bad value's
// message: the closed set, or the words for an open one.
func takes(key display.Key) string {
	if key.Values == nil {
		return key.Takes
	}
	return strings.Join(key.Values, ", ")
}

func (a *app) configListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Every key with its value, the default where the file sets none",
		Long: `Every key with its value, the default where the file sets none.

The listing is also the list of keys: every one tess knows is in it.`,
		Example: `  tess config list
  tess config list --json`,
		Args: cobra.NoArgs,
		RunE: action(func(cmd *cobra.Command, args []string) error {
			_, cfg, err := a.loadConfig()
			if err != nil {
				return err
			}
			rows := make([]configValue, len(display.Keys))
			width := 0
			for i, key := range display.Keys {
				rows[i] = valueOf(cfg, key)
				width = max(width, len(key.Name))
			}
			return a.print(rows, func(w io.Writer) {
				for _, row := range rows {
					fmt.Fprintf(w, "%-*s  %s\n", width, row.Key, row.shown())
				}
			})
		}),
	}
}

func (a *app) configGetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "get KEY",
		Short: "One key's value, the default when the file does not set it",
		Long: `One key's value, the default when the file does not set it.

The answer is what tess will do, so an unset key is a value, not an error:
plain output marks it (default), JSON says "source": "default".`,
		Example: `  tess config get display.color
  tess config get display.symbols --json`,
		Args: cobra.ExactArgs(1),
		RunE: action(func(cmd *cobra.Command, args []string) error {
			key, err := configKey(args[0])
			if err != nil {
				return err
			}
			_, cfg, err := a.loadConfig()
			if err != nil {
				return err
			}
			value := valueOf(cfg, key)
			return a.print(value, func(w io.Writer) {
				fmt.Fprintln(w, value.shown())
			})
		}),
	}
}

func (a *app) configSetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "set KEY VALUE",
		Short: "Set one key; creates the file the first time",
		Long: `Set one key; creates the file the first time.

The rest of the file is kept, keys tess does not know included. A value a
key does not take is refused before anything is read.`,
		Example: `  tess config set display.symbols ascii
  tess config set display.color never --json`,
		Args: cobra.ExactArgs(2),
		RunE: action(func(cmd *cobra.Command, args []string) error {
			key, err := configKey(args[0])
			if err != nil {
				return err
			}
			value := args[1]
			if !key.Accepts(value) {
				if key.Values == nil {
					return usage("%s is not a value %s takes; it takes %s", value, key.Name, key.Takes)
				}
				return usage("%s is not a value %s takes; the values are %s", value, key.Name, strings.Join(key.Values, ", "))
			}
			path, err := configPath()
			if err != nil {
				return err
			}
			if key.Name == display.KeyTheme {
				// A typo is cheapest to catch here: the name must be a file
				// now, though at run time a file that has gone means the
				// built-in theme and doctor's news (display.md, "Theme").
				if _, err := os.Stat(display.ThemePath(path, value)); err != nil {
					return usage("%s is not a theme: no file at %s", value, display.ThemePath(path, value))
				}
			}
			created, err := display.SetValue(path, key, value)
			if err != nil {
				return a.configError(path, err)
			}
			return a.print(configSetResult{key.Name, value, path, created}, func(w io.Writer) {
				fmt.Fprintf(w, "%s = %s\n", key.Name, value)
				if created {
					fmt.Fprintf(w, "created %s\n", tilde(path))
				}
			})
		}),
	}
}

func (a *app) configUnsetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "unset KEY",
		Short: "Take one key out of the file, so its default applies",
		Long: `Take one key out of the file, so its default applies.

A key that is not set changes nothing and is not an error: what you asked
for is already so.`,
		Example: `  tess config unset display.symbols
  tess config unset display.color --json`,
		Args: cobra.ExactArgs(1),
		RunE: action(func(cmd *cobra.Command, args []string) error {
			key, err := configKey(args[0])
			if err != nil {
				return err
			}
			path, err := configPath()
			if err != nil {
				return err
			}
			removed, err := display.UnsetValue(path, key)
			if err != nil {
				return a.configError(path, err)
			}
			return a.print(configUnsetResult{key.Name, path, removed}, func(w io.Writer) {
				if removed {
					fmt.Fprintf(w, "unset %s\n", key.Name)
				} else {
					fmt.Fprintf(w, "%s was not set\n", key.Name)
				}
			})
		}),
	}
}

// configKey is the key called name, or the command-line error that names
// the keys there are (display.md, "User config": a closed set).
func configKey(name string) (display.Key, error) {
	key, ok := display.KeyNamed(name)
	if !ok {
		names := make([]string, len(display.Keys))
		for i, k := range display.Keys {
			names[i] = k.Name
		}
		return display.Key{}, usage("%s is not a key; the keys are %s", name, strings.Join(names, ", "))
	}
	return key, nil
}

// configPath is where the user config file is or would be.
func configPath() (string, error) {
	path, ok := display.ConfigPath(runtime.GOOS, os.Getenv)
	if !ok {
		return "", fmt.Errorf("there is no home directory to keep a config file in; set XDG_CONFIG_HOME to a directory")
	}
	return path, nil
}

// loadConfig reads the user config file for get and list. A file that
// cannot be used is a refusal here, where every other command treats it as
// absent: a person asking what the file says must not be shown values
// tess is not using (display.md, "User config"). No file is the zero
// Config, every key at its default.
func (a *app) loadConfig() (string, display.Config, error) {
	path, err := configPath()
	if err != nil {
		return "", display.Config{}, err
	}
	cfg, err := display.LoadConfig(path)
	if err != nil && !os.IsNotExist(err) {
		return "", display.Config{}, a.configError(path, err)
	}
	return path, cfg, nil
}

// configError is the refusal for a file that is there and cannot be used,
// with doctor's words and doctor's fix.
func (a *app) configError(path string, err error) error {
	return &tracker.Error{Code: codeConfigInvalid,
		Message: fmt.Sprintf("%s: %v", path, err),
		Hint:    "correct " + path + " by hand, or delete it to use the defaults"}
}

func valueOf(cfg display.Config, key display.Key) configValue {
	value, set := cfg.Get(key)
	source := "default"
	if set {
		source = "file"
	}
	return configValue{Key: key.Name, Value: value, Source: source}
}

// shown is the value as plain output prints it: a default is marked.
func (v configValue) shown() string {
	if v.Source == "default" {
		return v.Value + " (default)"
	}
	return v.Value
}
