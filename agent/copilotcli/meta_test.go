// This file pins the session metadata and title read from a session log.

package copilotcli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"contrails/agent"
)

func TestReadMetaFromBasicFixture(t *testing.T) {
	meta, err := ReadMeta(fixturePath(t, "basic", "events.jsonl"))
	if err != nil {
		t.Fatalf("ReadMeta: %v", err)
	}
	if meta.ID != "session-basic-0001" {
		t.Errorf("ID = %q, want session-basic-0001", meta.ID)
	}
	if want := filepath.Clean("/Users/user/project"); meta.Directory != want {
		t.Errorf("Directory = %q, want %q", meta.Directory, want)
	}
	if want := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC).UnixMilli(); meta.StartedAt != want {
		t.Errorf("StartedAt = %d, want %d", meta.StartedAt, want)
	}
}

func TestReadMetaWithoutEventsFile(t *testing.T) {
	_, err := ReadMeta(fixturePath(t, "no-events", "events.jsonl"))
	if err == nil {
		t.Fatal("ReadMeta = nil error, want a missing-file error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want it to wrap fs.ErrNotExist", err)
	}
}

func TestReadMetaRejectsAFirstLineThatIsNotSessionStart(t *testing.T) {
	path := writeEvents(t,
		`{"type":"user.message","data":{"content":"typed"},"id":"e1","parentId":null,"timestamp":"2026-01-05T09:30:00.000Z"}`+"\n")
	if _, err := ReadMeta(path); err == nil {
		t.Fatal("ReadMeta = nil error, want an error for a missing session.start")
	}
}

func TestReadTitleFromFirstTypedUserMessage(t *testing.T) {
	title, err := ReadTitle(fixturePath(t, "basic", "events.jsonl"))
	if err != nil {
		t.Fatalf("ReadTitle: %v", err)
	}
	if want := "Add a summary line to the notes"; title != want {
		t.Errorf("title = %q, want %q", title, want)
	}
}

func TestReadTitleSkipsSubagentAndGeneratedMessages(t *testing.T) {
	path := writeEvents(t,
		`{"type":"session.start","data":{"sessionId":"session-title-0001","startTime":"2026-01-07T08:00:00.000Z","context":{"cwd":"/Users/user/project"}},"id":"e1","parentId":null,"timestamp":"2026-01-07T08:00:00.000Z"}`+"\n",
		`{"type":"user.message","agentId":"agent-0001","data":{"content":"Subagent prompt"},"id":"e2","parentId":"e1","timestamp":"2026-01-07T08:00:01.000Z"}`+"\n",
		`{"type":"user.message","data":{"content":"Skill prompt","source":"skill-0001"},"id":"e3","parentId":"e2","timestamp":"2026-01-07T08:00:02.000Z"}`+"\n",
		`{"type":"user.message","data":{"content":"Typed question","source":"user"},"id":"e4","parentId":"e3","timestamp":"2026-01-07T08:00:03.000Z"}`+"\n",
		`{"type":"user.message","data":{"content":"Second typed question"},"id":"e5","parentId":"e4","timestamp":"2026-01-07T08:00:04.000Z"}`+"\n")

	title, err := ReadTitle(path)
	if err != nil {
		t.Fatalf("ReadTitle: %v", err)
	}
	if want := "Typed question"; title != want {
		t.Errorf("title = %q, want %q", title, want)
	}
}

func TestReadTitleFallsBackToStartTime(t *testing.T) {
	started := time.Date(2026, 1, 8, 11, 45, 0, 0, time.UTC)
	path := writeEvents(t,
		`{"type":"session.start","data":{"sessionId":"session-title-0002","startTime":"`+started.Format(time.RFC3339Nano)+`","context":{"cwd":"/Users/user/project"}},"id":"e1","parentId":null,"timestamp":"2026-01-08T11:45:00.000Z"}`+"\n",
		`{"type":"assistant.message","data":{"content":"No user wrote here"},"id":"e2","parentId":"e1","timestamp":"2026-01-08T11:45:01.000Z"}`+"\n")

	title, err := ReadTitle(path)
	if err != nil {
		t.Fatalf("ReadTitle: %v", err)
	}
	if want := agent.FormatTimestamp(started.UnixMilli()); title != want {
		t.Errorf("title = %q, want the start time %q", title, want)
	}
}

func TestReadTitleWithoutEventsFile(t *testing.T) {
	if _, err := ReadTitle(fixturePath(t, "no-events", "events.jsonl")); err == nil {
		t.Fatal("ReadTitle = nil error, want a missing-file error")
	}
}

// writeEvents writes lines to a temp events.jsonl and returns its path.
func writeEvents(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), eventsFileName)
	content := ""
	for _, line := range lines {
		content += line
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
