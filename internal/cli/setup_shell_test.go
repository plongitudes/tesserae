package cli

import "testing"

// A line defines t when it is an alias or function named exactly t, in any
// of the shells setup shell writes for; anything else in an rc file is
// left alone (tess-yji, 2026-12-04).
func TestWhichLinesDefineT(t *testing.T) {
	defines := []string{
		"alias t=tess",
		"alias t='todo.sh'",
		"  alias t tess",
		"alias -g t=tess",
		"t() {",
		"t () { todo \"$@\"; }",
		"function t {",
		"function t; tess $argv; end",
		"function t() {",
	}
	leaves := []string{
		"alias tt=tig",
		"alias tess=/usr/local/bin/tess",
		"unalias t",
		"export T=1",
		"tmux attach",
		"# t is for tess",
		"function tee_all {",
		"",
	}
	for _, line := range defines {
		if !definesTLine(line) {
			t.Errorf("%q should count as defining t", line)
		}
	}
	for _, line := range leaves {
		if definesTLine(line) {
			t.Errorf("%q should not count as defining t", line)
		}
	}
}
