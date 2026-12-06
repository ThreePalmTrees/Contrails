// This file resolves the directory spellings drivers read from their stores
// into one canonical path.

package agent

import "path/filepath"

// NormalizeDirectory resolves symlinks so two spellings of one directory
// group together. Paths that no longer exist fall back to their cleaned form.
func NormalizeDirectory(directory string) string {
	if directory == "" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return filepath.Clean(directory)
	}
	return resolved
}
