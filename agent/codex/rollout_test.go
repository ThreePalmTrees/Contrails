package codex

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadRolloutLines_LargeLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout-2026-12-05T14-33-56-"+threadA+".jsonl")
	first := `{"timestamp":"2026-12-05T14:33:56.123Z","type":"session_meta"}`
	huge := strings.Repeat("x", 7*1024*1024)
	writeTestFile(t, path, first+"\n"+huge+"\n", time.Time{})

	var lines [][]byte
	if err := readRolloutLines(path, func(line []byte) error {
		lines = append(lines, append([]byte(nil), line...))
		return nil
	}); err != nil {
		t.Fatalf("readRolloutLines: %v", err)
	}

	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	if !bytes.Equal(lines[0], []byte(first)) {
		t.Errorf("first line = %q, want %q", lines[0], first)
	}
	if len(lines[1]) != len(huge) {
		t.Errorf("second line length = %d, want %d", len(lines[1]), len(huge))
	}
}

func TestFirstLine(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "three lines",
			content: "one\ntwo\nthree\n",
			want:    "one",
		},
		{
			name:    "one line without newline",
			content: "only",
			want:    "only",
		},
		{
			name:    "empty file",
			content: "",
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rollout-2026-12-05T14-33-56-"+threadA+".jsonl")
			writeTestFile(t, path, tt.content, time.Time{})

			got, err := firstLine(path)
			if err != nil {
				t.Fatalf("firstLine: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("firstLine = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLastTimestamp(t *testing.T) {
	const (
		first  = `{"timestamp":"2026-12-05T14:33:56.123Z"}`
		second = `{"timestamp":"2026-12-05T14:34:56.456Z"}`
	)
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "single line",
			content: first,
			want:    "2026-12-05T14:33:56.123Z",
		},
		{
			name:    "trailing newline",
			content: first + "\n",
			want:    "2026-12-05T14:33:56.123Z",
		},
		{
			name:    "last line wins",
			content: first + "\n" + second + "\n",
			want:    "2026-12-05T14:34:56.456Z",
		},
		{
			name:    "skips malformed trailing line",
			content: first + "\n{not json}\n",
			want:    "2026-12-05T14:33:56.123Z",
		},
		{
			name:    "skips malformed trailing line without newline",
			content: first + "\n{not json}",
			want:    "2026-12-05T14:33:56.123Z",
		},
		{
			name:    "skips trailing blank lines",
			content: first + "\n\n\n",
			want:    "2026-12-05T14:33:56.123Z",
		},
		{
			name:    "skips valid json without timestamp",
			content: first + "\n" + `{"type":"event_msg"}` + "\n",
			want:    "2026-12-05T14:33:56.123Z",
		},
		{
			name:    "no timestamp anywhere",
			content: "{not json}\n",
			want:    "",
		},
		{
			name:    "empty file",
			content: "",
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "rollout-2026-12-05T14-33-56-"+threadA+".jsonl")
			writeTestFile(t, path, tt.content, time.Time{})

			got, err := lastTimestamp(path)
			if err != nil {
				t.Fatalf("lastTimestamp: %v", err)
			}
			if got != tt.want {
				t.Errorf("lastTimestamp = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCompressedRollout_ReturnsSentinel(t *testing.T) {
	path := filepath.Join(t.TempDir(),
		"rollout-2026-12-05T14-33-56-"+threadA+".jsonl.zst")
	writeTestFile(t, path, "not zstd", time.Time{})

	if err := readRolloutLines(path, func([]byte) error { return nil }); !errors.Is(err, ErrCompressedRollout) {
		t.Errorf("readRolloutLines error = %v, want ErrCompressedRollout", err)
	}
	if _, err := firstLine(path); !errors.Is(err, ErrCompressedRollout) {
		t.Errorf("firstLine error = %v, want ErrCompressedRollout", err)
	}
	if _, err := lastTimestamp(path); !errors.Is(err, ErrCompressedRollout) {
		t.Errorf("lastTimestamp error = %v, want ErrCompressedRollout", err)
	}
}
