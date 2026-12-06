// This file pins the one-line summary helpers shared by the drivers.

package agent

import (
	"strings"
	"testing"
)

func TestOneLine(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "single line kept", input: "go test ./...", want: "go test ./..."},
		{name: "newlines become spaces", input: "one\ntwo\r\nthree", want: "one two three"},
		{name: "runs of whitespace collapse", input: "  a \t b   c  ", want: "a b c"},
		{name: "tabs and form feeds collapse", input: "a\tb\fc", want: "a b c"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := OneLine(test.input); got != test.want {
				t.Errorf("OneLine(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestShorten(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "one line kept", input: "git status", want: "git status"},
		{name: "newlines collapse first", input: "a\n\nb", want: "a b"},
		{name: "exactly at the cap", input: strings.Repeat("x", MaxSummaryRunes), want: strings.Repeat("x", MaxSummaryRunes)},
		{name: "over the cap", input: strings.Repeat("x", MaxSummaryRunes+1), want: strings.Repeat("x", MaxSummaryRunes) + "…"},
		{name: "cut on rune boundary", input: strings.Repeat("é", MaxSummaryRunes+1), want: strings.Repeat("é", MaxSummaryRunes) + "…"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Shorten(test.input); got != test.want {
				t.Errorf("Shorten(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}
