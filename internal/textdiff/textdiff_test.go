package textdiff

import (
	"reflect"
	"testing"
)

func TestUnifiedListsEveryLine(t *testing.T) {
	cases := map[string]struct{ old, new, want string }{
		"first write":           {"", "A long description", "+A long description\n"},
		"cleared":               {"A long description", "", "-A long description\n"},
		"appended paragraph":    {"First", "First\n\nSecond", " First\n+\n+Second\n"},
		"reworded line":         {"A long description", "A longer description", "-A long description\n+A longer description\n"},
		"same":                  {"Same\n", "Same", " Same\n"},
		"middle paragraph gone": {"One\n\nTwo\n\nThree\n", "One\n\nThree\n", " One\n-\n-Two\n \n Three\n"},
	}
	for name, c := range cases {
		if got := Unified(c.old, c.new); got != c.want {
			t.Errorf("%s: Unified printed %q, want %q", name, got, c.want)
		}
	}
}

func TestWordsMarksOnlyTheWordsThatChanged(t *testing.T) {
	cases := map[string]struct {
		old, new string
		want     []Span
	}{
		"first write": {"", "A long description", []Span{{Added, "A long description"}}},
		"cleared":     {"A long description", "", []Span{{Removed, "A long description"}}},
		"one word": {"A long description", "A longer description",
			[]Span{{Equal, "A "}, {Removed, "long"}, {Added, "longer"}, {Equal, " description"}}},
		"appended paragraph": {"First", "First\n\nSecond",
			[]Span{{Equal, "First"}, {Added, "\n\nSecond"}}},
		"same": {"Same", "Same", []Span{{Equal, "Same"}}},
		"unicode": {"café au lait", "café con leche",
			[]Span{{Equal, "café "}, {Removed, "au"}, {Added, "con"}, {Equal, " "}, {Removed, "lait"}, {Added, "leche"}}},
	}
	for name, c := range cases {
		if got := Words(c.old, c.new); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Words gave %v, want %v", name, got, c.want)
		}
	}
}

// The spans reassemble both texts exactly, whitespace included.
func TestWordsKeepsEveryByte(t *testing.T) {
	old := "One two  three\n\nfour five\tsix\n"
	new := "One two three\n\nfour FIVE six seven\n"
	var gotOld, gotNew string
	for _, s := range Words(old, new) {
		if s.Kind != Added {
			gotOld += s.Text
		}
		if s.Kind != Removed {
			gotNew += s.Text
		}
	}
	if gotOld != old || gotNew != new {
		t.Errorf("spans rebuild %q and %q", gotOld, gotNew)
	}
}

// Many distinct tokens cross the surrogate range the dictionary skips.
func TestWordsSurviveThousandsOfDistinctWords(t *testing.T) {
	var old, new string
	for i := range 60000 {
		old += string(rune('a'+i%26)) + string(rune('a'+(i/26)%26)) + string(rune('a'+(i/676)%26)) + string(rune('a'+(i/17576)%26)) + " "
	}
	new = old + "end"
	spans := Words(old, new)
	if n := len(spans); n != 2 || spans[0] != (Span{Equal, old}) || spans[1] != (Span{Added, "end"}) {
		t.Errorf("got %d spans; last %q", n, spans[len(spans)-1].Text)
	}
}
