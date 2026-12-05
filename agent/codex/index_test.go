package codex

import (
	"path/filepath"
	"testing"
)

func TestReadIndex_MissingFile(t *testing.T) {
	titles, err := readIndex(filepath.Join(t.TempDir(), sessionIndexFile))
	if err != nil {
		t.Fatalf("readIndex: %v", err)
	}
	if len(titles) != 0 {
		t.Errorf("titles = %#v, want empty", titles)
	}
}

func TestReadIndex_LastEntryWinsAndClears(t *testing.T) {
	root := t.TempDir()
	writeParserIndex(t, root,
		`not json`,
		`{"id":"a","thread_name":"First","updated_at":1}`,
		`{"id":"b","thread_name":"B","updated_at":2}`,
		`{"id":"a","thread_name":"Second","updated_at":3}`,
		`{"id":"a","thread_name":"","updated_at":4}`,
	)

	titles, err := readIndex(filepath.Join(root, sessionIndexFile))
	if err != nil {
		t.Fatalf("readIndex: %v", err)
	}
	if got := titles["a"]; got != "" {
		t.Errorf("titles[a] = %q, want an empty cleared title", got)
	}
	if got := titles["b"]; got != "B" {
		t.Errorf("titles[b] = %q, want B", got)
	}
	if len(titles) != 2 {
		t.Errorf("titles = %#v, want two entries", titles)
	}
}
