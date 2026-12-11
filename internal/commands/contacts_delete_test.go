package commands

import (
	"strings"
	"testing"
)

// The question `contacts delete` asks at a terminal, and what counts as yes.
// Only a plain yes removes anything: an empty line, end of input or anything
// else is no.
func TestConfirmRemoval(t *testing.T) {
	for _, tc := range []struct {
		answer string
		want   bool
	}{
		{"y\n", true},
		{"Y\n", true},
		{"yes\n", true},
		{"  YES  \n", true},
		{"y", true},
		{"n\n", false},
		{"\n", false},
		{"", false},
		{"yes please\n", false},
		{"no\n", false},
	} {
		var prompt strings.Builder
		got := confirmRemoval(strings.NewReader(tc.answer), &prompt, "Ana Souza", "ana@example.com", "Acme Agency")

		if got != tc.want {
			t.Errorf("answer %q: got %v, want %v", tc.answer, got, tc.want)
		}
		want := "This takes Ana Souza (ana@example.com) off Acme Agency's contact list.\n" +
			"Their account, deals and contracts stay. Adding them again later gives a new id and brings your notes back.\n" +
			"Remove Ana Souza? [y/N] "
		if prompt.String() != want {
			t.Errorf("prompt = %q, want %q", prompt.String(), want)
		}
	}
}

// With no email, the parenthesis is left out rather than printed empty.
func TestConfirmRemovalWithoutAnEmail(t *testing.T) {
	var prompt strings.Builder
	confirmRemoval(strings.NewReader("n\n"), &prompt, "Ana Souza", "", "Acme Agency")

	if want := "This takes Ana Souza off Acme Agency's contact list."; !strings.HasPrefix(prompt.String(), want) {
		t.Errorf("prompt = %q, want it to start %q", prompt.String(), want)
	}
}
