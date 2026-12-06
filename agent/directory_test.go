// This file pins NormalizeDirectory's handling of empty, missing, and linked
// paths.

package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeDirectory(t *testing.T) {
	// t.TempDir sits under /var on macOS, which is itself a symlink; resolve
	// it so expectations compare the paths NormalizeDirectory returns.
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	missing := filepath.Join(root, "missing", "child")

	tests := []struct {
		name      string
		directory string
		want      string
	}{
		{name: "empty", directory: "", want: ""},
		{name: "trailing slash", directory: real + string(filepath.Separator), want: real},
		{name: "symlink resolves", directory: link, want: real},
		{name: "missing folder cleaned", directory: missing, want: filepath.Clean(missing)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := NormalizeDirectory(test.directory); got != test.want {
				t.Errorf("NormalizeDirectory(%q) = %q, want %q", test.directory, got, test.want)
			}
		})
	}
}
