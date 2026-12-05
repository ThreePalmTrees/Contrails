package agent

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDeriveTitle(t *testing.T) {
	tests := []struct {
		name          string
		input         string
		want          string
		checkTruncate bool
	}{
		{
			name:  "short message",
			input: "Fix the bug",
			want:  "Fix the bug",
		},
		{
			name:  "multi-line message uses first line",
			input: "First line\nSecond line\nThird line",
			want:  "First line",
		},
		{
			name:  "surrounding spaces are trimmed",
			input: "  Fix the bug  \nSecond line",
			want:  "Fix the bug",
		},
		{
			name:  "150-character ASCII line is cut to 100",
			input: strings.Repeat("a", 150),
			want:  strings.Repeat("a", 100),
		},
		{
			name:          "cut inside a multi-byte character keeps valid UTF-8",
			input:         strings.Repeat("日", 50),
			want:          strings.Repeat("日", 33),
			checkTruncate: true,
		},
		{
			name:  "empty message",
			input: "",
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DeriveTitle(tt.input)
			if got != tt.want {
				t.Errorf("DeriveTitle(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("DeriveTitle(%q) = %q, want valid UTF-8", tt.input, got)
			}
			if len(got) > 100 {
				t.Errorf("DeriveTitle(%q) has %d bytes, want at most 100", tt.input, len(got))
			}
			if tt.checkTruncate && !strings.HasPrefix(tt.input, got) {
				t.Errorf("DeriveTitle(%q) = %q, want a prefix of the input", tt.input, got)
			}
		})
	}
}
