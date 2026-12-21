package fail_test

import (
	"testing"

	"github.com/Basa-Futura/basa-cli/internal/fail"
)

// Each want was checked by pasting it into bash and zsh and reading back
// the bytes: the value is what a copied command passes, exactly.
func TestShellArg(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"staging", "staging"},
		{"qa-2_eu.west", "qa-2_eu.west"},
		{"", "''"},
		{"qa west", "'qa west'"},
		{"bob's", `'bob'\''s'`},
		{"$HOME", "'$HOME'"},
		{"~ops", "'~ops'"},
		// zsh expands a word that starts with = to a command's path.
		{"=ls", "'=ls'"},
		{"a=b", "a=b"},
		{"qa\twest", `$'qa\twest'`},
		{"it's\nnew", `$'it\'s\nnew'`},
		{`c\d` + "\x01", `$'c\\d\x01'`},
		// C1 controls and format characters (a bidi override here) would
		// print raw and can reorder the hint or drive the terminal, so they
		// are escaped, one \xHH per UTF-8 byte: bash reads \x202e as \x20
		// followed by "2e".
		{"a\u0085b", `$'a\xc2\x85b'`},
		{"a\u202eb", `$'a\xe2\x80\xaeb'`},
		// Bytes that are not UTF-8 pass through as themselves, not as U+FFFD.
		{"a\xffb", `$'a\xffb'`},
		{"é t", "'é t'"},
	} {
		if got := fail.ShellArg(tc.in); got != tc.want {
			t.Errorf("ShellArg(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}
