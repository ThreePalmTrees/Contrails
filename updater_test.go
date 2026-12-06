package main

import "testing"

func TestSupportsNextRelease(t *testing.T) {
	tests := []struct {
		osVersion string
		want      bool
	}{
		{"10.13.6", false},
		{"11.7.10", false},
		{"12.0", true},
		{"12.7.6", true},
		{"15.1", true},
		{"26.0", true},
		{"", true},
		{"unknown", true},
	}

	for _, tt := range tests {
		if got := supportsNextRelease(tt.osVersion); got != tt.want {
			t.Errorf("supportsNextRelease(%q) = %v, want %v", tt.osVersion, got, tt.want)
		}
	}
}
