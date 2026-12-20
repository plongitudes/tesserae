package display

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A Config is what the user config file says about display (display.md,
// "User config"). A field is empty when the file does not set it, so the
// caller's own default applies; Color goes to Resolve as fromConfig.
type Config struct {
	Color   Mode   // display.color
	Symbols Set    // display.symbols
	Theme   string // display.theme: a theme file's name, "" for the built-in theme
}

// ConfigPath is where the user config file is, or would be:
// $XDG_CONFIG_HOME/tesserae/config.json, else %AppData%\tesserae\config.json
// on Windows, else ~/.config/tesserae/config.json. It is gh's rule, which is
// why macOS gets ~/.config and not ~/Library/Application Support: the people
// who edit this file by hand look where their other tools' files are.
// os.UserConfigDir was ruled out for that reason, and because it ignores
// XDG_CONFIG_HOME on macOS and Windows. The directory is the project's name
// and not the binary's (helix and ripgrep do the same with hx and rg),
// decided 2026-12-20 under tess-sy6; it was tess/ until then.
//
// goos is runtime.GOOS and env is os.Getenv, passed in so a test can be any
// platform. ok is false when there is no home directory to look in.
func ConfigPath(goos string, env func(string) string) (path string, ok bool) {
	const dir, file = "tesserae", "config.json"
	if xdg := env("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, dir, file), true
	}
	home := env("HOME")
	if goos == "windows" {
		if appData := env("AppData"); appData != "" {
			return filepath.Join(appData, dir, file), true
		}
		home = env("USERPROFILE")
	}
	if home == "" {
		return "", false
	}
	return filepath.Join(home, ".config", dir, file), true
}

// LoadConfig reads the user config file at path. Its error never fails a
// command: a file that cannot be used counts as absent, so the Config
// returned with an error is always the zero value, and one bad value sets
// the good ones beside it aside too (acceptance/README.md, "Loop 3"). The
// error is for `tess doctor` to show: fs.ErrNotExist when there is no file;
// ErrConfigInvalid, saying the line of a JSON error or the key and the bad
// value, when the file was read and cannot be used; and the system's error
// when it could not be read at all. Unknown keys are ignored, so a newer
// tess's file still loads.
func LoadConfig(path string) (Config, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && !errors.Is(err, os.ErrNotExist) {
			// The caller has the path and says it; "read PATH: " twice is noise.
			return Config{}, pathErr.Err
		}
		return Config{}, err
	}

	_, section, err := parseFile(text)
	if err != nil {
		return Config{}, err
	}

	var cfg Config
	for _, key := range Keys {
		raw, ok := section[key.short()]
		if !ok {
			continue
		}
		value := stringIn(raw)
		if !key.Accepts(value) {
			if key.Values == nil {
				return Config{}, invalidf("%s is %s, not a name", key.Name, shown(raw))
			}
			return Config{}, invalidf("%s is %s, not one of %s", key.Name, shown(raw), strings.Join(key.Values, ", "))
		}
		switch key.Name {
		case KeyColor:
			cfg.Color = Mode(value)
		case KeySymbols:
			cfg.Symbols = Set(value)
		case KeyTheme:
			cfg.Theme = value
		}
	}
	return cfg, nil
}

// Get is the effective value of a key: the file's when it sets one, else
// the key's default (display.md, "User config": `tess config get` answers
// "what will tess do", so an unset key is a value, not an error). set is
// false for the default.
func (c Config) Get(key Key) (value string, set bool) {
	switch key.Name {
	case KeyColor:
		if c.Color != "" {
			return string(c.Color), true
		}
	case KeySymbols:
		if c.Symbols != "" {
			return string(c.Symbols), true
		}
	case KeyTheme:
		if c.Theme != "" {
			return c.Theme, true
		}
	}
	return key.Default, false
}

// The keys of the user config file.
const (
	KeyColor   = "display.color"
	KeySymbols = "display.symbols"
	KeyTheme   = "display.theme"
)

// BuiltInTheme is what display.theme shows when the file sets none.
const BuiltInTheme = "built-in"

// A Key is one key of the user config file: its name, the values it takes
// and the one that applies when the file does not set it. Keys is the one
// list the loader, `tess config` and its help read, so what the help says
// the file accepts and what the loader accepts cannot drift apart
// (display.md, "User config"). Values is nil for a key with no closed set,
// display.theme, whose value is a file's name; Takes then says what the
// help should show in its place.
type Key struct {
	Name    string
	Values  []string
	Takes   string
	Default string
}

// Keys is every key, in the order `tess config list` shows them.
var Keys = []Key{
	{Name: KeyColor, Values: names(Modes), Default: string(ModeAuto)},
	{Name: KeySymbols, Values: names(Sets), Default: string(SetUnicode)},
	{Name: KeyTheme, Takes: "the name of a file in themes/ beside the config file", Default: BuiltInTheme},
}

// KeyNamed is the key called name, if there is one.
func KeyNamed(name string) (Key, bool) {
	for _, key := range Keys {
		if key.Name == name {
			return key, true
		}
	}
	return Key{}, false
}

// Accepts says whether value is one the key takes. A key with no closed set
// takes any name that could be a file's: not empty, no path separator, no
// dot-dot, so that the theme a file names stays inside the themes
// directory. Whether the file exists is the caller's to check.
func (k Key) Accepts(value string) bool {
	if k.Values == nil {
		return value != "" && !strings.ContainsAny(value, `/\`) && value != "." && value != ".."
	}
	for _, v := range k.Values {
		if v == value {
			return true
		}
	}
	return false
}

// short is the key's name inside the display object: color for
// display.color. Every key is under display; the section is the file's
// shape, not a namespace tess chooses per key.
func (k Key) short() string {
	_, short, _ := strings.Cut(k.Name, ".")
	return short
}

func names[T ~string](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// parseFile reads the file's text into its top-level object and the display
// object inside it, which is empty when the file has none. The error is
// invalid when the text is not a JSON object or display is not an object.
func parseFile(text []byte) (file, section map[string]json.RawMessage, err error) {
	if err := json.Unmarshal(text, &file); err != nil || file == nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return nil, nil, invalidf("line %d: %s", lineAt(text, syntax.Offset), syntax.Error())
		}
		return nil, nil, invalidf("the file is not a JSON object")
	}
	raw, ok := file["display"]
	if !ok {
		return file, map[string]json.RawMessage{}, nil
	}
	if err := json.Unmarshal(raw, &section); err != nil || section == nil {
		return nil, nil, invalidf("display is %s, not an object", shown(raw))
	}
	return file, section, nil
}

// SetValue writes key = value into the file at path and reports whether the
// write created the file. The file is read as raw JSON and written back
// around the one key, so keys this tess does not know survive, and a bad
// value under a known key is replaced rather than refused: the file still
// parses, and replacing it is the point of the command. A file that is not
// a JSON object, or whose display is not one, is ErrConfigInvalid and is
// left as it is (display.md, "User config"). The caller has checked value
// against the key.
func SetValue(path string, key Key, value string) (created bool, err error) {
	created, _, err = edit(path, func(section map[string]json.RawMessage) bool {
		raw, _ := json.Marshal(value)
		section[key.short()] = raw
		return true
	})
	return created, err
}

// UnsetValue takes key out of the file at path and reports whether it was
// there. A key that is not set, or no file at all, changes nothing: the
// intent, that the key not be in the file, is already true.
func UnsetValue(path string, key Key) (removed bool, err error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	_, removed, err = edit(path, func(section map[string]json.RawMessage) bool {
		if _, ok := section[key.short()]; !ok {
			return false
		}
		delete(section, key.short())
		return true
	})
	return removed, err
}

// edit applies change to the file's display object and writes the file back
// when change says it changed something; changed is what change said. A missing file starts as an empty
// object and is created, its directory with it; nothing else tess does
// creates the file. Two-space indentation and a trailing newline are what a
// person's editor would leave.
func edit(path string, change func(section map[string]json.RawMessage) bool) (created, changed bool, err error) {
	text, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		text, created = []byte("{}"), true
	case err != nil:
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			return false, false, pathErr.Err
		}
		return false, false, err
	}
	file, section, err := parseFile(text)
	if err != nil {
		return false, false, err
	}
	if !change(section) {
		return false, false, nil
	}
	raw, err := json.Marshal(section)
	if err != nil {
		return false, false, err
	}
	file["display"] = raw
	out, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return false, false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, false, err
	}
	return created, true, os.WriteFile(path, append(out, '\n'), 0o644)
}

// ErrConfigInvalid is what errors.Is finds in LoadConfig's error when the
// file was read and what it holds cannot be used.
var ErrConfigInvalid = errors.New("the config file is not valid")

// invalidConfig is such an error. Its text is the problem alone: the caller
// knows the path and says it once.
type invalidConfig string

func (e invalidConfig) Error() string        { return string(e) }
func (e invalidConfig) Is(target error) bool { return target == ErrConfigInvalid }

func invalidf(format string, args ...any) error {
	return invalidConfig(fmt.Sprintf(format, args...))
}

// stringIn is the string a JSON value is, and "" for any other kind of
// value, which is in neither set of allowed values.
func stringIn(raw json.RawMessage) string {
	var s *string
	if json.Unmarshal(raw, &s) != nil || s == nil {
		return ""
	}
	return *s
}

// shown is a JSON value as an error message quotes it: on one line, and cut
// short when it is long, since a whole nested object says no more than its
// first few characters.
func shown(raw json.RawMessage) string {
	const most = 40
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return string(raw)
	}
	if r := []rune(compact.String()); len(r) > most {
		return string(r[:most]) + "..."
	}
	return compact.String()
}

// lineAt is the 1-based line of the byte a JSON syntax error stopped at.
// offset counts the bytes read, the offending one included. When the input
// simply ended, the line is the last one with anything on it, not the empty
// one after the final newline.
func lineAt(text []byte, offset int64) int {
	end := int(offset) - 1
	if content := len(bytes.TrimRight(text, " \t\r\n")); end >= content {
		end = content - 1
	}
	if end < 0 {
		return 1
	}
	return 1 + bytes.Count(text[:end], []byte("\n"))
}
