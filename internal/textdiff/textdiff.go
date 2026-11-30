// Package textdiff compares two bodies of prose for display: as a line
// listing for JSON, and as word-level spans for a person. The event log keeps
// content hashes for text fields (ADR-0013, ADR-0014); this is how show
// turns two hashes back into what changed (tess-yuh, 2026-11-30).
//
// The algorithm is go-udiff's Myers diff (ADR-0020, amended). It diffs
// strings, so the word diff maps each distinct token to one rune, diffs the
// rune strings, and maps the edits back; the trick diff-match-patch uses for
// its line mode.
package textdiff

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	udiff "github.com/aymanbagabas/go-udiff"
)

// Kind says what a Span is: text both sides share, text only the old side
// had, or text only the new side has.
type Kind int

const (
	Equal Kind = iota
	Removed
	Added
)

// Span is a run of one kind in a word diff. Whitespace, newlines included,
// is kept verbatim, so joining the Equal and Added spans gives the new text
// and the Equal and Removed spans the old.
type Span struct {
	Kind Kind
	Text string
}

// Unified lists the lines of old and new together, each prefixed by a
// space, "-" or "+", and newline-terminated. There are no headers: a text
// field has no file position to point at. Every line is listed, so the
// listing stands on its own.
func Unified(old, new string) string {
	old, new = terminated(old), terminated(new)
	var b strings.Builder
	write := func(prefix byte, chunk string) {
		for _, line := range strings.SplitAfter(chunk, "\n") {
			if line == "" {
				continue
			}
			b.WriteByte(prefix)
			b.WriteString(strings.TrimSuffix(line, "\n"))
			b.WriteByte('\n')
		}
	}
	pos := 0
	for _, e := range sorted(udiff.Lines(old, new)) {
		write(' ', old[pos:e.Start])
		write('-', old[e.Start:e.End])
		write('+', e.New)
		pos = e.End
	}
	write(' ', old[pos:])
	return b.String()
}

// Words diffs old and new by word, the way git --word-diff does: the texts
// are split into runs of whitespace and runs of anything else, and the runs
// are what the diff aligns. Adjacent spans of one kind are joined.
func Words(old, new string) []Span {
	var dict dictionary
	before, after := dict.encode(tokens(old)), dict.encode(tokens(new))
	var spans []Span
	add := func(kind Kind, encoded string) {
		if encoded == "" {
			return
		}
		text := dict.decode(encoded)
		if n := len(spans); n > 0 && spans[n-1].Kind == kind {
			spans[n-1].Text += text
			return
		}
		spans = append(spans, Span{kind, text})
	}
	pos := 0
	for _, e := range sorted(udiff.Strings(before, after)) {
		add(Equal, before[pos:e.Start])
		add(Removed, before[e.Start:e.End])
		add(Added, e.New)
		pos = e.End
	}
	add(Equal, before[pos:])
	return spans
}

// terminated gives a non-empty text a final newline, so the line diff sees
// whole lines. Without it, a last line with no newline differs from the same
// line with one.
func terminated(s string) string {
	if s != "" && !strings.HasSuffix(s, "\n") {
		return s + "\n"
	}
	return s
}

func sorted(edits []udiff.Edit) []udiff.Edit {
	sort.Slice(edits, func(i, j int) bool { return edits[i].Start < edits[j].Start })
	return edits
}

// tokens splits s into runs of whitespace and runs of non-whitespace.
func tokens(s string) []string {
	var out []string
	start := 0
	for i, r := range s {
		if i == 0 {
			continue
		}
		prev, _ := utf8.DecodeLastRuneInString(s[:i])
		if unicode.IsSpace(r) != unicode.IsSpace(prev) {
			out = append(out, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// dictionary gives each distinct token a rune, so a token sequence can be
// diffed as a string. Runes start above the controls and skip the surrogate
// range, which utf8 refuses to encode.
type dictionary struct {
	runes  map[string]rune
	tokens []string
}

const firstRune = 0x100

func (d *dictionary) encode(toks []string) string {
	if d.runes == nil {
		d.runes = map[string]rune{}
	}
	var b strings.Builder
	for _, tok := range toks {
		r, ok := d.runes[tok]
		if !ok {
			r = firstRune + rune(len(d.tokens))
			if r >= 0xD800 {
				r += 0x800 // skip the surrogates
			}
			d.runes[tok] = r
			d.tokens = append(d.tokens, tok)
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (d *dictionary) decode(encoded string) string {
	var b strings.Builder
	for _, r := range encoded {
		if r >= 0xE000 {
			r -= 0x800
		}
		b.WriteString(d.tokens[r-firstRune])
	}
	return b.String()
}
