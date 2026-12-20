package display

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// A theme file (display.md, "Theme"; tess-sy6) is a JSON object with two
// optional sections, colors (role to colour) and symbols (set to status to
// glyph), laid over the built-in theme: what it leaves out keeps the
// built-in look. Each bad entry is a problem that costs that entry alone;
// doctor and `tess config theme NAME` list them. Only a file that is not a
// JSON object, or whose sections are not objects, cannot be used at all.

// ThemesDir is where theme files live: themes/ beside the config file.
func ThemesDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "themes")
}

// ThemePath is the file a theme name stands for.
func ThemePath(configPath, name string) string {
	return filepath.Join(ThemesDir(configPath), name+".json")
}

// LoadTheme reads the theme file at path over the built-in theme. problems
// are the entries that were ignored, one line each, in file order within a
// section; err is fs.ErrNotExist for no file, ErrConfigInvalid when the file
// cannot be used at all, or the system's error. The Theme returned with an
// error is the built-in one, so a caller may always render.
func LoadTheme(path string) (theme Theme, problems []string, err error) {
	theme = DefaultTheme()
	text, err := os.ReadFile(path)
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && !errors.Is(err, os.ErrNotExist) {
			return theme, nil, pathErr.Err
		}
		return theme, nil, err
	}
	var file map[string]json.RawMessage
	if err := json.Unmarshal(text, &file); err != nil || file == nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return theme, nil, invalidf("line %d: %s", lineAt(text, syntax.Offset), syntax.Error())
		}
		return theme, nil, invalidf("the file is not a JSON object")
	}

	if raw, ok := file["colors"]; ok {
		colors, keys, err := orderedObject(raw)
		if err != nil {
			return theme, nil, invalidf("colors is %s, not an object", shown(raw))
		}
		for _, name := range keys {
			role := Role(name)
			if !knownRole(role) {
				problems = append(problems, fmt.Sprintf("colors.%s is not a role", name))
				continue
			}
			value := stringIn(colors[name])
			c, ok := ParseColor(value)
			if !ok {
				problems = append(problems, fmt.Sprintf("colors.%s is %s, not %s", name, shown(colors[name]), colorForms))
				continue
			}
			theme.Colors[role] = c
		}
	}
	if raw, ok := file["symbols"]; ok {
		sets, setNames, err := orderedObject(raw)
		if err != nil {
			return theme, nil, invalidf("symbols is %s, not an object", shown(raw))
		}
		for _, setName := range setNames {
			set, ok := ParseSet(setName)
			if !ok {
				problems = append(problems, fmt.Sprintf("symbols.%s is not a symbol set; the sets are %s", setName, strings.Join(names(Sets), ", ")))
				continue
			}
			glyphs, statusNames, err := orderedObject(sets[setName])
			if err != nil {
				problems = append(problems, fmt.Sprintf("symbols.%s is %s, not an object", setName, shown(sets[setName])))
				continue
			}
			for _, statusName := range statusNames {
				status := Status(statusName)
				if StatusRole(status) == RoleText {
					problems = append(problems, fmt.Sprintf("symbols.%s.%s is not a status", setName, statusName))
					continue
				}
				glyph := stringIn(glyphs[statusName])
				if ansi.StringWidth(glyph) != 1 || strings.ContainsAny(glyph, "\n\r\t") {
					problems = append(problems, fmt.Sprintf("symbols.%s.%s is %s, not one glyph", setName, statusName, shown(glyphs[statusName])))
					continue
				}
				theme.Symbols[set][status] = glyph
			}
		}
	}
	return theme, problems, nil
}

// knownRole says whether a theme may colour role.
func knownRole(role Role) bool {
	for _, r := range Roles {
		if r == role {
			return true
		}
	}
	return false
}

// orderedObject reads a JSON object and the order its keys came in, which
// encoding/json's map loses; problems are listed in file order so a person
// can walk the file top to bottom.
func orderedObject(raw json.RawMessage) (map[string]json.RawMessage, []string, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, nil, errors.New("not an object")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	var keys []string
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
		case string:
			if depth == 1 {
				keys = append(keys, t)
				// Skip the value, whatever its shape.
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return object, keys, nil
				}
			}
		}
	}
	return object, keys, nil
}

// ThemeJSON is theme as a theme file: every role under colors in the order
// of display.md, every set and status under symbols, two-space indented,
// trailing newline. It is what `tess config theme` prints and what a person
// edits into a theme of their own.
func ThemeJSON(theme Theme) []byte {
	var b bytes.Buffer
	b.WriteString("{\n  \"colors\": {\n")
	for i, role := range Roles {
		fmt.Fprintf(&b, "    %s: %s", quoted(string(role)), quoted(theme.Colors[role].String()))
		if i < len(Roles)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("  },\n  \"symbols\": {\n")
	sets := make([]string, 0, len(theme.Symbols))
	for set := range theme.Symbols {
		sets = append(sets, string(set))
	}
	sort.Slice(sets, func(i, j int) bool { return setOrder(sets[i]) < setOrder(sets[j]) })
	for i, set := range sets {
		fmt.Fprintf(&b, "    %s: {\n", quoted(set))
		for j, status := range Statuses {
			fmt.Fprintf(&b, "      %s: %s", quoted(string(status)), quoted(theme.Symbols[Set(set)][status]))
			if j < len(Statuses)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString("    }")
		if i < len(sets)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("  }\n}\n")
	return b.Bytes()
}

// setOrder is a set's place in Sets, so the dump lists them as the design
// does; a set the design does not know comes last.
func setOrder(set string) int {
	for i, s := range Sets {
		if string(s) == set {
			return i
		}
	}
	return len(Sets)
}

func quoted(s string) string {
	out, _ := json.Marshal(s)
	return string(out)
}
