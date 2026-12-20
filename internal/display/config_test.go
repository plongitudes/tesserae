package display

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// envOf is an environment for ConfigPath: the variables given, nothing else.
func envOf(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestConfigPathFollowsThePlatformRule(t *testing.T) {
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want string
	}{
		{"XDG_CONFIG_HOME wins on Unix", "linux",
			map[string]string{"XDG_CONFIG_HOME": "/xdg", "HOME": "/home/me"},
			filepath.Join("/xdg", "tesserae", "config.json")},
		{"XDG_CONFIG_HOME wins on macOS", "darwin",
			map[string]string{"XDG_CONFIG_HOME": "/xdg", "HOME": "/Users/me"},
			filepath.Join("/xdg", "tesserae", "config.json")},
		{"XDG_CONFIG_HOME wins on Windows", "windows",
			map[string]string{"XDG_CONFIG_HOME": "/xdg", "AppData": "/roaming", "USERPROFILE": "/users/me"},
			filepath.Join("/xdg", "tesserae", "config.json")},
		{"~/.config on Linux", "linux",
			map[string]string{"HOME": "/home/me"},
			filepath.Join("/home/me", ".config", "tesserae", "config.json")},
		{"~/.config on macOS, not Library", "darwin",
			map[string]string{"HOME": "/Users/me"},
			filepath.Join("/Users/me", ".config", "tesserae", "config.json")},
		{"an empty XDG_CONFIG_HOME is unset", "linux",
			map[string]string{"XDG_CONFIG_HOME": "", "HOME": "/home/me"},
			filepath.Join("/home/me", ".config", "tesserae", "config.json")},
		{"AppData on Windows", "windows",
			map[string]string{"AppData": "/roaming", "USERPROFILE": "/users/me"},
			filepath.Join("/roaming", "tesserae", "config.json")},
		{"AppData is not read on Unix", "linux",
			map[string]string{"AppData": "/roaming", "HOME": "/home/me"},
			filepath.Join("/home/me", ".config", "tesserae", "config.json")},
		{"Windows without AppData falls back to the profile", "windows",
			map[string]string{"USERPROFILE": "/users/me"},
			filepath.Join("/users/me", ".config", "tesserae", "config.json")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ConfigPath(tt.goos, envOf(tt.env))
			if !ok || got != tt.want {
				t.Errorf("ConfigPath = %q, %v; want %q", got, ok, tt.want)
			}
		})
	}
}

func TestConfigPathIsNotKnownWithoutAHome(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		if got, ok := ConfigPath(goos, envOf(nil)); ok || got != "" {
			t.Errorf("%s: ConfigPath = %q, %v; want none", goos, got, ok)
		}
	}
}

// configFile writes a config file and returns its path.
func configFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tesserae", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfigReadsAValidFile(t *testing.T) {
	cfg, err := LoadConfig(configFile(t, `{ "display": { "color": "always", "symbols": "nerd-font" } }`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Color != ModeAlways || cfg.Symbols != SetNerdFont {
		t.Errorf("config is %+v", cfg)
	}
}

func TestLoadConfigLeavesUnsetKeysEmpty(t *testing.T) {
	for _, text := range []string{`{}`, `{"display": {}}`, `{"display": {"symbols": "ascii"}}`} {
		cfg, err := LoadConfig(configFile(t, text))
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if cfg.Color != "" {
			t.Errorf("%s: color is %q, want unset", text, cfg.Color)
		}
	}
}

func TestLoadConfigIgnoresUnknownKeys(t *testing.T) {
	cfg, err := LoadConfig(configFile(t,
		`{"editor": "vi", "display": {"color": "never", "width": 80, "palette": {"id": "red"}}, "x": [1]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Color != ModeNever || cfg.Symbols != "" {
		t.Errorf("config is %+v", cfg)
	}
}

func TestLoadConfigWithNoFileIsNotExist(t *testing.T) {
	cfg, err := LoadConfig(filepath.Join(t.TempDir(), "tesserae", "config.json"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error is %v, want not-exist", err)
	}
	if cfg != (Config{}) {
		t.Errorf("config is %+v, want the zero value", cfg)
	}
}

func TestLoadConfigNamesTheLineOfInvalidJSON(t *testing.T) {
	cfg, err := LoadConfig(configFile(t, "{\n  \"display\": {\n    \"color\": \"always\",\n  }\n}\n"))
	if err == nil {
		t.Fatal("no error for invalid JSON")
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("invalid JSON reads as no file: %v", err)
	}
	if !errors.Is(err, ErrConfigInvalid) {
		t.Errorf("error is not ErrConfigInvalid: %v", err)
	}
	if !strings.HasPrefix(err.Error(), "line 4: ") {
		t.Errorf("error is %q, want the line it could not parse", err)
	}
	if cfg != (Config{}) {
		t.Errorf("config is %+v, want the zero value", cfg)
	}
}

func TestLoadConfigNamesTheLineOfTruncatedJSON(t *testing.T) {
	_, err := LoadConfig(configFile(t, "{\"display\": {\"color\": \"always\",}\n"))
	if err == nil || !strings.HasPrefix(err.Error(), "line 1: ") {
		t.Errorf("error is %v, want line 1", err)
	}
	_, err = LoadConfig(configFile(t, "{\n\"display\": {\n"))
	if err == nil || !strings.HasPrefix(err.Error(), "line ") {
		t.Errorf("error is %v, want a line", err)
	}
	if _, err = LoadConfig(configFile(t, "")); err == nil {
		t.Error("no error for an empty file")
	}
}

func TestLoadConfigNamesTheKeyAndTheBadValue(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{`{"display": {"symbols": "emoji"}}`, `display.symbols is "emoji", not one of unicode, ascii, nerd-font`},
		{`{"display": {"color": "yes"}}`, `display.color is "yes", not one of auto, never, always`},
		{`{"display": {"color": true}}`, `display.color is true, not one of auto, never, always`},
		{`{"display": {"color": ""}}`, `display.color is "", not one of auto, never, always`},
		{`{"display": "always"}`, `display is "always", not an object`},
		{`["display"]`, `the file is not a JSON object`},
	}
	for _, tt := range tests {
		cfg, err := LoadConfig(configFile(t, tt.text))
		if err == nil || err.Error() != tt.want {
			t.Errorf("%s: error is %v, want %q", tt.text, err, tt.want)
		}
		if !errors.Is(err, ErrConfigInvalid) {
			t.Errorf("%s: error is not ErrConfigInvalid", tt.text)
		}
		if cfg != (Config{}) {
			t.Errorf("%s: config is %+v, want the zero value", tt.text, cfg)
		}
	}
}

// One bad value sets the whole file aside, the good value beside it too
// (acceptance/README.md, "Loop 3": "counts as absent").
func TestLoadConfigWithOneBadValueUsesNothingFromTheFile(t *testing.T) {
	cfg, err := LoadConfig(configFile(t, `{"display": {"color": "always", "symbols": "emoji"}}`))
	if err == nil {
		t.Fatal("no error")
	}
	if cfg != (Config{}) {
		t.Errorf("config is %+v, want the zero value", cfg)
	}
}

func TestLoadConfigReportsAFileItCannotRead(t *testing.T) {
	// A directory where the file should be: a read error that is not
	// not-exist, on every platform and as any user.
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := LoadConfig(path)
	if err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrConfigInvalid) {
		t.Errorf("error is %v, want a read error", err)
	}
}
