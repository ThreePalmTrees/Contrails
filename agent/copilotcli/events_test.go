// This file pins how event lines are read, including broken lines and lines
// longer than a scanner buffer.

package copilotcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixturePath returns a file inside testdata/fixtures/copilotcli/<name>.
func fixturePath(t *testing.T, name, file string) string {
	t.Helper()
	return filepath.Join("..", "..", "testdata", "fixtures", "copilotcli", name, file)
}

func TestReadEventsSkipsMalformedLines(t *testing.T) {
	var types []string
	skipped, err := readEvents(fixturePath(t, "malformed", "events.jsonl"), func(event eventEnvelope) bool {
		types = append(types, event.Type)
		return true
	})
	if err != nil {
		t.Fatalf("readEvents: %v", err)
	}
	if skipped != 2 {
		t.Errorf("skipped = %d, want 2 (a bad middle line and a half-written last line)", skipped)
	}
	want := []string{"session.start", "user.message", "assistant.message"}
	if len(types) != len(want) {
		t.Fatalf("types = %#v, want %#v", types, want)
	}
	for i := range want {
		if types[i] != want[i] {
			t.Errorf("types = %#v, want %#v", types, want)
		}
	}
}

func TestReadEventsStopsWhenCallbackReturnsFalse(t *testing.T) {
	seen := 0
	skipped, err := readEvents(fixturePath(t, "basic", "events.jsonl"), func(event eventEnvelope) bool {
		seen++
		return false
	})
	if err != nil {
		t.Fatalf("readEvents: %v", err)
	}
	if seen != 1 || skipped != 0 {
		t.Errorf("seen = %d, skipped = %d; want 1, 0", seen, skipped)
	}
}

func TestReadEventsHasNoLineLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	content := `{"type":"user.message","data":{"content":"` + strings.Repeat("x", 1<<20) + `"},"id":"e1","parentId":null,"timestamp":"2026-01-05T09:30:00.000Z"}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	var data userMessageData
	delivered := 0
	skipped, err := readEvents(path, func(event eventEnvelope) bool {
		delivered++
		_ = json.Unmarshal(event.Data, &data)
		return true
	})
	if err != nil {
		t.Fatalf("readEvents: %v", err)
	}
	if delivered != 1 || skipped != 0 {
		t.Errorf("delivered = %d, skipped = %d; want 1, 0", delivered, skipped)
	}
	if len(data.Content) != 1<<20 {
		t.Errorf("content length = %d, want %d", len(data.Content), 1<<20)
	}
}

func TestFirstLineSkipsNothing(t *testing.T) {
	line, err := firstLine(fixturePath(t, "malformed", "events.jsonl"))
	if err != nil {
		t.Fatalf("firstLine: %v", err)
	}
	if !strings.Contains(string(line), `"session.start"`) {
		t.Errorf("firstLine = %q, want the session.start line", line)
	}
}

func TestFirstLineOfEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	line, err := firstLine(path)
	if err != nil {
		t.Fatalf("firstLine: %v", err)
	}
	if line != nil {
		t.Errorf("firstLine = %q, want nil", line)
	}
}
