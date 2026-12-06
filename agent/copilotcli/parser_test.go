// This file pins how a session folder becomes a parsed session: the header,
// the messages, and the folders with no usable log.

package copilotcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"contrails/agent"
)

func fixtureDir(t *testing.T, name string) string {
	t.Helper()
	return filepath.Dir(fixturePath(t, name, eventsFileName))
}

func TestParsePathBasicFixture(t *testing.T) {
	session, err := NewParser(NewStore("")).parsePath(fixtureDir(t, "basic"))
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}

	started := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	if session.SessionID != "session-basic-0001" {
		t.Errorf("SessionID = %q, want session-basic-0001", session.SessionID)
	}
	if session.Title != "Add a summary line to the notes" {
		t.Errorf("Title = %q, want the first typed user message", session.Title)
	}
	if session.CreatedAtMs != started.UnixMilli() || session.CreatedAt != agent.FormatTimestamp(started.UnixMilli()) {
		t.Errorf("CreatedAt = %q (%d), want the session.start time", session.CreatedAt, session.CreatedAtMs)
	}
	if session.Model != "test-model" {
		t.Errorf("Model = %q, want the first assistant model", session.Model)
	}
	if session.Agent != "Copilot CLI" || session.User != "User" {
		t.Errorf("Agent/User = %q/%q, want Copilot CLI/User", session.Agent, session.User)
	}
	if len(session.Messages) != 2 {
		t.Fatalf("Messages = %d, want 2", len(session.Messages))
	}
	if session.Messages[0].Role != "user" || session.Messages[1].Role != "assistant" {
		t.Errorf("roles = %q, %q; want user, assistant", session.Messages[0].Role, session.Messages[1].Role)
	}

	last, err := time.Parse(time.RFC3339Nano, "2026-01-05T09:30:06.000Z")
	if err != nil {
		t.Fatal(err)
	}
	if want := agent.FormatTimestamp(last.UnixMilli()); session.LastMessageAt != want {
		t.Errorf("LastMessageAt = %q, want the last event time %q", session.LastMessageAt, want)
	}
}

func TestParsePathKeepsChunkedLinesApart(t *testing.T) {
	session, err := NewParser(NewStore("")).parsePath(fixtureDir(t, "chunked"))
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 2 {
		t.Fatalf("Messages = %d, want the user turn and one assistant message", len(session.Messages))
	}
	parts := session.Messages[1].Parts
	want := []struct {
		kind    agent.MessagePartType
		content string
	}{
		{kind: agent.PartThinking, content: "First thought"},
		{kind: agent.PartText, content: "First chunk"},
		{kind: agent.PartThinking, content: "Second thought"},
		{kind: agent.PartText, content: "Second chunk"},
	}
	if len(parts) != len(want) {
		t.Fatalf("parts = %#v, want one thinking and one text per chunk", parts)
	}
	for i := range want {
		if parts[i].Type != want[i].kind || parts[i].Content != want[i].content {
			t.Errorf("part %d = %#v, want %s %q", i, parts[i], want[i].kind, want[i].content)
		}
	}
}

func TestParsePathReasoningReplacesMessageThinking(t *testing.T) {
	session, err := NewParser(NewStore("")).parsePath(fixtureDir(t, "reasoning"))
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	var thoughts []string
	var texts []string
	for _, part := range session.Messages[1].Parts {
		switch part.Type {
		case agent.PartThinking:
			thoughts = append(thoughts, part.Content)
		case agent.PartText:
			texts = append(texts, part.Content)
		}
	}
	if len(thoughts) != 1 || thoughts[0] != "The full chain of thought" {
		t.Errorf("thinking = %#v, want only the assistant.reasoning text", thoughts)
	}
	if len(texts) != 1 || texts[0] != "Because the cache is cold." {
		t.Errorf("text = %#v, want the reply text", texts)
	}
}

func TestParsePathEmptySession(t *testing.T) {
	session, err := NewParser(NewStore("")).parsePath(fixtureDir(t, "no-events"))
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 0 {
		t.Errorf("Messages = %#v, want none without an event log", session.Messages)
	}
	if session.SessionID != "no-events" {
		t.Errorf("SessionID = %q, want the folder name", session.SessionID)
	}
	if session.Agent != "Copilot CLI" || session.User != "User" {
		t.Errorf("Agent/User = %q/%q, want Copilot CLI/User", session.Agent, session.User)
	}
}

func TestParsePathRewoundLog(t *testing.T) {
	session, err := NewParser(NewStore("")).parsePath(fixtureDir(t, "rewound"))
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 4 {
		t.Fatalf("Messages = %d, want the four messages the log still holds", len(session.Messages))
	}
	if session.Messages[0].Content != "Start the task" || session.Messages[2].Content != "Continue after the rewind" {
		t.Errorf("messages = %#v, want the kept turns in order", session.Messages)
	}
}

func TestParsePathNonUserSourceIsNotAUserTurn(t *testing.T) {
	session, err := NewParser(NewStore("")).parsePath(fixtureDir(t, "non-user"))
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 2 {
		t.Fatalf("Messages = %d, want the typed turn and its reply", len(session.Messages))
	}
	if got := session.Messages[0].Content; got != "What does this function do?" {
		t.Errorf("first message = %q, want the typed question", got)
	}
}

func TestParseFileResolvesThroughStore(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, sessionStateSubdir, "session-abc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		eventLine(t, "session.start", "", "2026-01-13T12:00:00.000Z", map[string]any{
			"sessionId": "session-abc",
			"startTime": "2026-01-13T12:00:00.000Z",
			"context":   map[string]any{"cwd": "/Users/user/project"},
		}),
		eventLine(t, "user.message", "", "2026-01-13T12:00:02.000Z", map[string]any{"content": "Hello"}),
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, eventsFileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	session, err := NewParser(NewStore(root)).ParseFile("session-abc")
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if session.SessionID != "session-abc" || len(session.Messages) != 1 {
		t.Errorf("session = %#v, want the folder's session with one message", session)
	}
}

func TestParseFileWrapsErrorsWithTheSessionID(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, sessionStateSubdir, "session-bad")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := eventLine(t, "user.message", "", "2026-01-13T12:00:00.000Z", map[string]any{"content": "Hello"}) + "\n"
	if err := os.WriteFile(filepath.Join(dir, eventsFileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := NewParser(NewStore(root)).ParseFile("session-bad")
	if err == nil {
		t.Fatal("ParseFile = nil error, want a parse error")
	}
	if !strings.Contains(err.Error(), "copilotcli: parse session-bad:") {
		t.Errorf("err = %v, want it wrapped with the session id", err)
	}
}

func TestParseFileWithNoEventLogReturnsAnEmptySession(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, sessionStateSubdir, "session-empty")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workspaceFileName), []byte("name: empty\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	session, err := NewParser(NewStore(root)).ParseFile("session-empty")
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if len(session.Messages) != 0 || session.SessionID != "session-empty" {
		t.Errorf("session = %#v, want an empty session", session)
	}
}
