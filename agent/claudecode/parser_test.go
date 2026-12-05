package claudecode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"contrails/agent"
)

// TestParser_ImplementsSessionParser verifies interface compliance.
// Style: Verify Interface Compliance (go-style-guide.md)
func TestParser_ImplementsSessionParser(t *testing.T) {
	var _ agent.SessionParser = (*Parser)(nil)
}

func TestParser_ParseFile_BasicSession(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "basic_session.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	if parsed.SessionID != "session-abc123" {
		t.Errorf("Expected session ID 'session-abc123', got %q", parsed.SessionID)
	}

	if parsed.Title == "" {
		t.Error("Expected a non-empty derived title")
	}

	if parsed.Model != "claude-sonnet-4-20250514" {
		t.Errorf("Expected model 'claude-sonnet-4-20250514', got %q", parsed.Model)
	}

	// Should have user and assistant messages (tool_result lines are not separate messages)
	userCount := 0
	assistantCount := 0
	for _, message := range parsed.Messages {
		switch message.Role {
		case "user":
			userCount++
		case "assistant":
			assistantCount++
		}
	}

	if userCount < 2 {
		t.Errorf("Expected at least 2 user messages, got %d", userCount)
	}
	if assistantCount < 2 {
		t.Errorf("Expected at least 2 assistant messages, got %d", assistantCount)
	}
}

func TestParser_ParseFile_ToolCallSummaries(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "basic_session.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// Look for tool call parts with summarized descriptions
	foundToolCall := false
	for _, message := range parsed.Messages {
		for _, part := range message.Parts {
			if part.Type == agent.PartToolCall {
				foundToolCall = true
				if part.Tool == "" {
					t.Error("Tool call should have a non-empty Tool name")
				}
				if part.ToolArgs == "" {
					t.Error("Tool call should have summarized ToolArgs")
				}
			}
		}
	}

	if !foundToolCall {
		t.Error("Expected at least one tool call part")
	}
}

func TestParser_ParseFile_FilesEdited(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "basic_session.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// Check that file-editing tool calls populate FilesEdited
	foundFilesEdited := false
	for _, message := range parsed.Messages {
		if len(message.FilesEdited) > 0 {
			foundFilesEdited = true
		}
	}

	if !foundFilesEdited {
		t.Error("Expected at least one message with FilesEdited populated")
	}
}

func TestParser_ParseFile_StringContent(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "string_content.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	if len(parsed.Messages) == 0 {
		t.Error("Expected at least one message from string content fixture")
	}
}

func TestParser_ParseFile_NoiseFiltering(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "with_noise.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// Noise lines (progress, queue-operation, file-history-snapshot) should be skipped
	// The file has user + assistant messages plus noise — verify only real messages appear
	for _, message := range parsed.Messages {
		if message.Role != "user" && message.Role != "assistant" {
			t.Errorf("Unexpected message role %q — noise should be filtered", message.Role)
		}
	}
}

func TestParser_ParseFile_IgnoresStoredAPIRequestLines(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "api_request_blob.jsonl")
	cleanPath := filepath.Join(t.TempDir(), "api_request_blob_clean.jsonl")
	writeClaudeCodeFixtureWithoutTypes(t, fixturePath, cleanPath, map[string]bool{
		"api-request":       true,
		"api-request-blob":  true,
		"attachment":        true,
		"ai-title":          true,
		"data-flow-records": true,
	})

	parsed, err := (&Parser{}).ParseFile(fixturePath)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	cleanParsed, err := (&Parser{}).ParseFile(cleanPath)
	if err != nil {
		t.Fatalf("ParseFile clean fixture failed: %v", err)
	}

	if len(parsed.Messages) != 4 {
		t.Fatalf("Expected 4 messages, got %d", len(parsed.Messages))
	}
	if !reflect.DeepEqual(parsed.Messages, cleanParsed.Messages) {
		t.Errorf("Messages with stored request lines = %+v, want %+v", parsed.Messages, cleanParsed.Messages)
	}
	if parsed.Title != cleanParsed.Title {
		t.Errorf("Title = %q, want %q", parsed.Title, cleanParsed.Title)
	}
	if parsed.LastMessageAt != cleanParsed.LastMessageAt {
		t.Errorf("LastMessageAt = %q, want %q", parsed.LastMessageAt, cleanParsed.LastMessageAt)
	}
	if parsed.CreatedAt != cleanParsed.CreatedAt {
		t.Errorf("CreatedAt = %q, want %q", parsed.CreatedAt, cleanParsed.CreatedAt)
	}
	if parsed.SessionID != cleanParsed.SessionID {
		t.Errorf("SessionID = %q, want %q", parsed.SessionID, cleanParsed.SessionID)
	}

	for _, message := range parsed.Messages {
		if strings.Contains(message.Content, "<system-reminder>") {
			t.Errorf("Message content should not contain stored system reminder: %q", message.Content)
		}
		for _, part := range message.Parts {
			if strings.Contains(part.Content, "<system-reminder>") {
				t.Errorf("Message part should not contain stored system reminder: %q", part.Content)
			}
		}
	}

	lastDate, err := ExtractLastMessageDate(fixturePath)
	if err != nil {
		t.Fatalf("ExtractLastMessageDate failed: %v", err)
	}
	cleanLastDate, err := ExtractLastMessageDate(cleanPath)
	if err != nil {
		t.Fatalf("ExtractLastMessageDate clean fixture failed: %v", err)
	}
	if lastDate != cleanLastDate {
		t.Errorf("ExtractLastMessageDate = %d, want %d", lastDate, cleanLastDate)
	}

	if !HasContent(fixturePath) {
		t.Error("HasContent = false, want true")
	}
	if HasContent(fixturePath) != HasContent(cleanPath) {
		t.Error("HasContent differs from the fixture without stored request lines")
	}
	if ExtractTitle(fixturePath) != ExtractTitle(cleanPath) {
		t.Errorf("ExtractTitle = %q, want %q", ExtractTitle(fixturePath), ExtractTitle(cleanPath))
	}
}

// writeClaudeCodeFixtureWithoutTypes copies a JSONL fixture, dropping lines
// whose type is in skipTypes, so a test can compare a session with and
// without lines that must not appear as messages.
func writeClaudeCodeFixtureWithoutTypes(t *testing.T, sourcePath, destPath string, skipTypes map[string]bool) {
	t.Helper()
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("Reading fixture: %v", err)
	}

	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("Unmarshalling fixture line: %v", err)
		}
		if skipTypes[record.Type] {
			continue
		}
		kept = append(kept, line)
	}

	if err := os.WriteFile(destPath, []byte(strings.Join(kept, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("Writing clean fixture: %v", err)
	}
}

func TestParser_ParseFile_MultiTool(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "multi_tool.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// Count tool call parts across all messages
	toolCallCount := 0
	for _, message := range parsed.Messages {
		for _, part := range message.Parts {
			if part.Type == agent.PartToolCall {
				toolCallCount++
			}
		}
	}

	if toolCallCount < 2 {
		t.Errorf("Expected at least 2 tool calls in multi_tool fixture, got %d", toolCallCount)
	}
}

func TestParser_ParseFile_CommandMessagesFiltered(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "with_commands.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// <command-name> and <local-command-stdout> lines should not appear as user messages
	for _, message := range parsed.Messages {
		if message.Role == "user" {
			if strings.HasPrefix(message.Content, "<command-name>") {
				t.Error("command-name message should have been filtered out")
			}
			if strings.HasPrefix(message.Content, "<local-command-stdout>") {
				t.Error("local-command-stdout message should have been filtered out")
			}
		}
	}

	// Should still have the real user message and assistant message
	userCount := 0
	for _, message := range parsed.Messages {
		if message.Role == "user" {
			userCount++
		}
	}
	if userCount != 1 {
		t.Errorf("Expected 1 real user message, got %d", userCount)
	}
}

func TestParser_ParseFile_SlashCommandShownAsTyped(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "slash_command.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	var userContents []string
	for _, message := range parsed.Messages {
		if message.Role == "user" {
			userContents = append(userContents, message.Content)
		}
	}
	want := []string{"/vanilla this is a test of the plain mode", "/review"}
	if !reflect.DeepEqual(userContents, want) {
		t.Errorf("user messages = %q, want %q", userContents, want)
	}
	if parsed.Title != want[0] {
		t.Errorf("Title = %q, want %q", parsed.Title, want[0])
	}
}

func TestExtractTitle_SlashCommand(t *testing.T) {
	title := ExtractTitle(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "slash_command.jsonl"))
	if title != "/vanilla this is a test of the plain mode" {
		t.Errorf("ExtractTitle = %q, want the command as typed", title)
	}
}

func TestFormatSlashCommand(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{
			name: "command with arguments",
			text: "<command-message>vanilla</command-message>\n<command-name>/vanilla</command-name>\n<command-args>this is a...</command-args>",
			want: "/vanilla this is a...",
		},
		{
			name: "command without arguments",
			text: "<command-message>review</command-message>\n<command-name>/review</command-name>\n<command-args></command-args>",
			want: "/review",
		},
		{
			name: "multi-line arguments are kept",
			text: "<command-message>haring</command-message>\n<command-name>/haring</command-name>\n<command-args>first line\nsecond line</command-args>",
			want: "/haring first line\nsecond line",
		},
		{
			name: "text after the block is kept",
			text: "<command-message>x</command-message>\n<command-name>/x</command-name>\n<command-args>a</command-args>\nmore",
			want: "/x a\nmore",
		},
		{
			name: "plain message is unchanged",
			text: "How do I build this?",
			want: "How do I build this?",
		},
		{
			name: "message that only mentions the tag is unchanged",
			text: "Why does <command-message> appear?",
			want: "Why does <command-message> appear?",
		},
		{
			name: "block without a command name is unchanged",
			text: "<command-message>x</command-message>",
			want: "<command-message>x</command-message>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatSlashCommand(tt.text); got != tt.want {
				t.Errorf("formatSlashCommand() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestExtractLastMessageDate_SkipsCommands(t *testing.T) {
	// The with_commands fixture has real messages at 10:00:00 and 10:00:05,
	// and command messages at 10:01:00. ExtractLastMessageDate should return
	// the timestamp of the last real message, not the command messages.
	ts, err := ExtractLastMessageDate(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "with_commands.jsonl"))
	if err != nil {
		t.Fatalf("ExtractLastMessageDate failed: %v", err)
	}

	// 2026-03-01T10:00:05.000Z in milliseconds
	expected := int64(1772359205000)
	if ts != expected {
		t.Errorf("Expected last message timestamp %d (10:00:05), got %d", expected, ts)
	}
}

func TestIsLocalCommandContent(t *testing.T) {
	tests := []struct {
		name     string
		content  interface{}
		expected bool
	}{
		{"command-name tag", "<command-name>/exit</command-name>", true},
		{"local-command-stdout tag", "<local-command-stdout>Bye!</local-command-stdout>", true},
		{"regular text", "Hello, how are you?", false},
		{"array content", []interface{}{}, false},
		{"nil", nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isLocalCommandContent(tc.content); got != tc.expected {
				t.Errorf("isLocalCommandContent(%v) = %v, want %v", tc.content, got, tc.expected)
			}
		})
	}
}

func TestParser_ParseFile_Malformed(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "malformed.jsonl"))
	// Malformed lines should be skipped, not cause a fatal error
	if err != nil {
		t.Fatalf("ParseFile should handle malformed lines gracefully: %v", err)
	}

	// Malformed fixture has only invalid JSON lines — should result in empty session
	if len(parsed.Messages) != 0 {
		t.Errorf("Expected 0 messages from malformed fixture, got %d", len(parsed.Messages))
	}
}

func TestParser_ParseFile_EmptyFile(t *testing.T) {
	// Create a temporary empty file
	tmpDir := t.TempDir()
	emptyFile := filepath.Join(tmpDir, "empty.jsonl")
	if err := os.WriteFile(emptyFile, []byte(""), 0644); err != nil {
		t.Fatal(err)
	}

	parsed, err := (&Parser{}).ParseFile(emptyFile)
	if err != nil {
		t.Fatalf("ParseFile should handle empty files: %v", err)
	}

	if len(parsed.Messages) != 0 {
		t.Errorf("Expected 0 messages for empty file, got %d", len(parsed.Messages))
	}
}

func TestParser_WriteParsedSession_RoundTrip(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "basic_session.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	outputDirectory := t.TempDir()
	outputPath, err := agent.WriteParsedSession(parsed, outputDirectory)
	if err != nil {
		t.Fatalf("WriteParsedSession failed: %v", err)
	}

	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("Reading output file: %v", err)
	}

	markdown := string(content)
	if !strings.Contains(markdown, parsed.SessionID) {
		t.Error("Output should contain the session ID")
	}
	if !strings.Contains(markdown, "Assistant") {
		t.Error("Output should contain assistant messages")
	}
}

func TestParser_ParseFile_ThinkingAndResults(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "thinking_and_results.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// Session metadata should be extracted from the first non-noise line,
	// not from the file-history-snapshot that precedes it.
	if parsed.SessionID != "session-thinking" {
		t.Errorf("Expected session ID 'session-thinking', got %q", parsed.SessionID)
	}
	if parsed.CreatedAt == "" {
		t.Error("Expected non-empty CreatedAt timestamp")
	}

	// Should have 2 user messages and 2 consolidated assistant messages
	userCount := 0
	assistantCount := 0
	for _, message := range parsed.Messages {
		switch message.Role {
		case "user":
			userCount++
		case "assistant":
			assistantCount++
		}
	}
	if userCount != 2 {
		t.Errorf("Expected 2 user messages, got %d", userCount)
	}
	if assistantCount != 2 {
		t.Errorf("Expected 2 assistant messages (consolidated), got %d", assistantCount)
	}
}

func TestParser_ParseFile_ThinkingBlocks(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "thinking_and_results.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	thinkingCount := 0
	for _, message := range parsed.Messages {
		for _, part := range message.Parts {
			if part.Type == agent.PartThinking {
				thinkingCount++
				if part.Content == "" {
					t.Error("Thinking part should have non-empty content")
				}
			}
		}
	}
	if thinkingCount != 2 {
		t.Errorf("Expected 2 thinking parts (one per assistant turn), got %d", thinkingCount)
	}
}

func TestParser_ParseFile_MessageConsolidation(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "thinking_and_results.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// First assistant message should have: thinking + tool_call + tool_result + text
	// (consolidated from 3 JSONL lines with same message.id, plus a tool result)
	firstAssistant := findNthAssistantMessage(parsed.Messages, 1)
	if firstAssistant == nil {
		t.Fatal("Expected at least 1 assistant message")
	}

	partTypes := make(map[agent.MessagePartType]int)
	for _, part := range firstAssistant.Parts {
		partTypes[part.Type]++
	}

	if partTypes[agent.PartThinking] != 1 {
		t.Errorf("First assistant: expected 1 thinking part, got %d", partTypes[agent.PartThinking])
	}
	if partTypes[agent.PartToolCall] != 1 {
		t.Errorf("First assistant: expected 1 tool call part, got %d", partTypes[agent.PartToolCall])
	}
	if partTypes[agent.PartToolResult] != 1 {
		t.Errorf("First assistant: expected 1 tool result part, got %d", partTypes[agent.PartToolResult])
	}
	if partTypes[agent.PartText] != 1 {
		t.Errorf("First assistant: expected 1 text part, got %d", partTypes[agent.PartText])
	}
}

func TestParser_ParseFile_ToolResults(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "thinking_and_results.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// Check that tool results are captured
	toolResultCount := 0
	for _, message := range parsed.Messages {
		for _, part := range message.Parts {
			if part.Type == agent.PartToolResult {
				toolResultCount++
				if part.Content == "" {
					t.Error("Tool result part should have non-empty content")
				}
			}
		}
	}
	// Read and Edit tool results are excluded — only Bash results remain
	if toolResultCount < 1 {
		t.Errorf("Expected at least 1 tool result part, got %d", toolResultCount)
	}
}

func TestParser_ParseFile_SystemReminderStripped(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "thinking_and_results.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// The second assistant message has a Read tool result with a system reminder.
	// The system reminder should be stripped from the output.
	for _, message := range parsed.Messages {
		for _, part := range message.Parts {
			if part.Type == agent.PartToolResult {
				if strings.Contains(part.Content, "<system-reminder>") {
					t.Error("Tool result should not contain <system-reminder> tags")
				}
				if strings.Contains(part.Content, "Do not share secrets") {
					t.Error("Tool result should not contain system reminder content")
				}
			}
		}
	}
}

func TestParser_ParseFile_MetadataSkipsNoise(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "thinking_and_results.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// The first line is a file-history-snapshot (noise) with no sessionId.
	// Metadata should come from the first non-noise line instead.
	if parsed.SessionID == "" {
		t.Error("SessionID should not be empty — metadata extraction should skip noise lines")
	}
	if parsed.CreatedAtMs == 0 {
		t.Error("CreatedAtMs should not be zero")
	}
}

func TestParser_WriteParsedSession_ThinkingRoundTrip(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "thinking_and_results.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	outputDirectory := t.TempDir()
	outputPath, err := agent.WriteParsedSession(parsed, outputDirectory)
	if err != nil {
		t.Fatalf("WriteParsedSession failed: %v", err)
	}

	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("Reading output file: %v", err)
	}

	markdown := string(content)

	// Thinking blocks should be rendered
	if !strings.Contains(markdown, "<thinking>") {
		t.Error("Output should contain thinking blocks")
	}
	if !strings.Contains(markdown, "Let me look at the project structure first.") {
		t.Error("Output should contain thinking content")
	}

	// Tool results should be rendered
	if !strings.Contains(markdown, "main.go") {
		t.Error("Output should contain tool result content")
	}

	// Text parts should be present
	if !strings.Contains(markdown, "This is a Go project") {
		t.Error("Output should contain assistant text")
	}

	// System reminders should NOT be present
	if strings.Contains(markdown, "system-reminder") {
		t.Error("Output should not contain system reminder tags")
	}
}

func TestParser_AgentToolResult(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "with_agent.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	outputDirectory := t.TempDir()
	outputPath, err := agent.WriteParsedSession(parsed, outputDirectory)
	if err != nil {
		t.Fatalf("WriteParsedSession failed: %v", err)
	}

	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("Reading output file: %v", err)
	}

	markdown := string(content)

	// Agent tool call should show the description
	if !strings.Contains(markdown, "Agent: Analyze cursor change detection") {
		t.Error("Output should contain Agent tool call with description")
	}

	// Agent result (the analysis) should be present as rendered text
	if !strings.Contains(markdown, "timestamp-based tracking") {
		t.Error("Output should contain the Agent's analysis content")
	}

	// Markdown tables from agent result should be preserved
	if !strings.Contains(markdown, "| driver.go | Main logic |") {
		t.Error("Output should preserve markdown tables from Agent result")
	}

	// Agent metadata should be stripped
	if strings.Contains(markdown, "agentId:") {
		t.Error("Output should not contain agentId metadata")
	}
	if strings.Contains(markdown, "<usage>") {
		t.Error("Output should not contain <usage> metadata")
	}
}

func TestParser_SubagentWebSearch(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "subagent_websearch.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	// First assistant message should contain the Agent tool call with SubParts
	assistant := findNthAssistantMessage(parsed.Messages, 1)
	if assistant == nil {
		t.Fatal("Expected at least one assistant message")
	}

	// Find the Agent tool call and verify it has SubParts
	var agentPart *agent.MessagePart
	for i, part := range assistant.Parts {
		if part.Type == agent.PartToolCall && part.Tool == "Agent" {
			agentPart = &assistant.Parts[i]
			break
		}
	}
	if agentPart == nil {
		t.Fatal("Expected Agent tool call in assistant message")
	}
	if len(agentPart.SubParts) == 0 {
		t.Fatal("Expected SubParts on Agent tool call")
	}

	// Count tool calls within SubParts
	var webSearchCount, webFetchCount, readCount int
	for _, sp := range agentPart.SubParts {
		if sp.Type == agent.PartToolCall {
			switch sp.Tool {
			case "WebSearch":
				webSearchCount++
			case "WebFetch":
				webFetchCount++
			case "Read":
				readCount++
			}
		}
	}

	if webSearchCount != 1 {
		t.Errorf("Expected 1 WebSearch in SubParts, got %d", webSearchCount)
	}
	if webFetchCount != 1 {
		t.Errorf("Expected 1 WebFetch in SubParts, got %d", webFetchCount)
	}
	// Read should now be included in SubParts (all tool calls are shown)
	if readCount != 1 {
		t.Errorf("Expected 1 Read in SubParts, got %d", readCount)
	}

	// Subagent tools should NOT appear as top-level parts
	for _, part := range assistant.Parts {
		if part.Type == agent.PartToolCall && (part.Tool == "WebSearch" || part.Tool == "WebFetch" || part.Tool == "Read") {
			t.Errorf("Subagent tool %s should not appear as top-level part", part.Tool)
		}
	}

	// Verify the markdown output includes subagent details
	outputDirectory := t.TempDir()
	outputPath, err := agent.WriteParsedSession(parsed, outputDirectory)
	if err != nil {
		t.Fatalf("WriteParsedSession failed: %v", err)
	}
	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("Reading output file: %v", err)
	}
	markdown := string(content)

	if !strings.Contains(markdown, "Subagent Activity") {
		t.Error("Output should contain Subagent Activity section")
	}
	if !strings.Contains(markdown, "Search `Sparkle macOS auto-update framework`") {
		t.Error("Output should contain WebSearch summary in subagent section")
	}
	if !strings.Contains(markdown, "Fetch `https://sparkle-project.org`") {
		t.Error("Output should contain WebFetch summary in subagent section")
	}
}

func TestParser_SubagentFullConversation(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "subagent_full.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	assistant := findNthAssistantMessage(parsed.Messages, 1)
	if assistant == nil {
		t.Fatal("Expected at least one assistant message")
	}

	// Find the Agent tool call
	var agentPart *agent.MessagePart
	for i, part := range assistant.Parts {
		if part.Type == agent.PartToolCall && part.Tool == "Agent" {
			agentPart = &assistant.Parts[i]
			break
		}
	}
	if agentPart == nil {
		t.Fatal("Expected Agent tool call")
	}

	// Verify SubParts structure
	if len(agentPart.SubParts) == 0 {
		t.Fatal("Expected SubParts on Agent tool call")
	}

	// Check that the prompt is included as the first text part
	if agentPart.SubParts[0].Type != agent.PartText {
		t.Errorf("Expected first SubPart to be text (prompt), got %s", agentPart.SubParts[0].Type)
	}
	if !strings.Contains(agentPart.SubParts[0].Content, "Research how caching works") {
		t.Error("First SubPart should contain the subagent prompt")
	}

	// Count parts by type
	var toolCalls, toolResults, texts int
	toolNames := make(map[string]int)
	for _, sp := range agentPart.SubParts {
		switch sp.Type {
		case agent.PartToolCall:
			toolCalls++
			toolNames[sp.Tool]++
		case agent.PartToolResult:
			toolResults++
		case agent.PartText:
			texts++
		}
	}

	// Should have: Read, Grep, Bash tool calls
	if toolNames["Read"] != 1 {
		t.Errorf("Expected 1 Read tool call, got %d", toolNames["Read"])
	}
	if toolNames["Grep"] != 1 {
		t.Errorf("Expected 1 Grep tool call, got %d", toolNames["Grep"])
	}
	if toolNames["Bash"] != 1 {
		t.Errorf("Expected 1 Bash tool call, got %d", toolNames["Bash"])
	}

	// Read tool result should be skipped (same as main agent)
	// Grep and Bash results should be included
	if toolResults != 2 {
		t.Errorf("Expected 2 tool results (Grep + Bash, Read skipped), got %d", toolResults)
	}

	// Text parts: prompt + "The cache uses a simple map-based approach..."
	if texts != 2 {
		t.Errorf("Expected 2 text parts (prompt + reasoning), got %d", texts)
	}

	// Verify markdown output
	outputDirectory := t.TempDir()
	outputPath, err := agent.WriteParsedSession(parsed, outputDirectory)
	if err != nil {
		t.Fatalf("WriteParsedSession failed: %v", err)
	}
	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("Reading output file: %v", err)
	}
	markdown := string(content)

	// Should have subagent section
	if !strings.Contains(markdown, "Subagent Activity (3 tool calls)") {
		t.Error("Output should contain Subagent Activity with tool count")
	}

	// Should contain prompt
	if !strings.Contains(markdown, "Research how caching works") {
		t.Error("Output should contain subagent prompt")
	}

	// Should contain all tool call summaries
	if !strings.Contains(markdown, "Grep") {
		t.Error("Output should contain Grep tool call")
	}
	if !strings.Contains(markdown, "Bash") {
		t.Error("Output should contain Bash tool call")
	}

	// Should contain Grep result content
	if !strings.Contains(markdown, "CacheEntry") {
		t.Error("Output should contain Grep result content")
	}

	// Should contain Bash result content
	if !strings.Contains(markdown, "165 total") {
		t.Error("Output should contain Bash result content")
	}
}

func TestStripSystemReminders(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "no reminders",
			input:    "Hello world",
			expected: "Hello world",
		},
		{
			name:     "reminder at end",
			input:    "content here\n\n<system-reminder>\nDo not share.\n</system-reminder>\n",
			expected: "content here",
		},
		{
			name:     "reminder in middle",
			input:    "before<system-reminder>secret</system-reminder>after",
			expected: "beforeafter",
		},
		{
			name:     "unclosed reminder",
			input:    "content\n<system-reminder>\nstuff",
			expected: "content",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			result := stripSystemReminders(testCase.input)
			if result != testCase.expected {
				t.Errorf("Expected %q, got %q", testCase.expected, result)
			}
		})
	}
}

// findNthAssistantMessage returns the nth (1-based) assistant message from a slice.
func findNthAssistantMessage(messages []agent.ParsedMessage, n int) *agent.ParsedMessage {
	count := 0
	for i := range messages {
		if messages[i].Role == "assistant" {
			count++
			if count == n {
				return &messages[i]
			}
		}
	}
	return nil
}

func TestSummarizeToolCall(t *testing.T) {
	tests := []struct {
		name     string
		toolName string
		input    map[string]interface{}
		expected string
	}{
		{
			name:     "Read",
			toolName: "Read",
			input:    map[string]interface{}{"file_path": "/src/main.go"},
			expected: "Read `/src/main.go`",
		},
		{
			name:     "Edit",
			toolName: "Edit",
			input:    map[string]interface{}{"file_path": "/src/app.go"},
			expected: "Edited `/src/app.go`",
		},
		{
			name:     "Write",
			toolName: "Write",
			input:    map[string]interface{}{"file_path": "/src/new.go"},
			expected: "Created `/src/new.go`",
		},
		{
			name:     "Bash",
			toolName: "Bash",
			input:    map[string]interface{}{"command": "go build ./..."},
			expected: "Ran `go build ./...`",
		},
		{
			name:     "Grep",
			toolName: "Grep",
			input:    map[string]interface{}{"pattern": "TODO"},
			expected: "Grep `TODO`",
		},
		{
			name:     "Glob",
			toolName: "Glob",
			input:    map[string]interface{}{"pattern": "**/*.go"},
			expected: "Glob `**/*.go`",
		},
		{
			name:     "WebSearch",
			toolName: "WebSearch",
			input:    map[string]interface{}{"query": "Go concurrency patterns"},
			expected: "Search `Go concurrency patterns`",
		},
		{
			name:     "WebFetch",
			toolName: "WebFetch",
			input:    map[string]interface{}{"url": "https://example.com"},
			expected: "Fetch `https://example.com`",
		},
		{
			name:     "Task",
			toolName: "Task",
			input:    map[string]interface{}{"description": "Refactor the module"},
			expected: "Task: Refactor the module",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			result := summarizeToolCall(testCase.toolName, testCase.input)
			if result != testCase.expected {
				t.Errorf("Expected %q, got %q", testCase.expected, result)
			}
		})
	}
}

func TestDecodeProjectPath(t *testing.T) {
	tests := []struct {
		encoded  string
		expected string
	}{
		{
			encoded:  "-Users-user-projects-foo",
			expected: "/Users/user/projects/foo",
		},
		{
			encoded:  "-home-user-code",
			expected: "/home/user/code",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.encoded, func(t *testing.T) {
			result := decodeProjectPath(testCase.encoded)
			if result != testCase.expected {
				t.Errorf("Expected %q, got %q", testCase.expected, result)
			}
		})
	}
}

func TestParser_UserImages(t *testing.T) {
	parsed, err := (&Parser{}).ParseFile(filepath.Join("..", "..", "testdata", "fixtures", "claudecode", "user_images.jsonl"))
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	if len(parsed.Messages) != 4 {
		t.Fatalf("Expected 4 messages, got %d", len(parsed.Messages))
	}

	// First user message: one image
	user1 := parsed.Messages[0]
	if user1.Role != "user" {
		t.Errorf("Expected user role, got %q", user1.Role)
	}
	if user1.Content != "Here is a screenshot of the error" {
		t.Errorf("Expected user text content, got %q", user1.Content)
	}
	if len(user1.Images) != 1 {
		t.Fatalf("Expected 1 image in first user message, got %d", len(user1.Images))
	}
	if user1.Images[0].MediaType != "image/png" {
		t.Errorf("Expected media type image/png, got %q", user1.Images[0].MediaType)
	}
	if user1.Images[0].Data != "iVBORw0KGgoAAAANSUhEUg==" {
		t.Errorf("Unexpected image data: %q", user1.Images[0].Data)
	}

	// Second user message: two images
	user2 := parsed.Messages[2]
	if user2.Role != "user" {
		t.Errorf("Expected user role, got %q", user2.Role)
	}
	if len(user2.Images) != 2 {
		t.Fatalf("Expected 2 images in second user message, got %d", len(user2.Images))
	}
	if user2.Images[0].MediaType != "image/png" {
		t.Errorf("Expected first image media type image/png, got %q", user2.Images[0].MediaType)
	}
	if user2.Images[1].MediaType != "image/jpeg" {
		t.Errorf("Expected second image media type image/jpeg, got %q", user2.Images[1].MediaType)
	}

	// Verify markdown rendering includes images
	md := agent.RenderMarkdown(parsed)
	if !strings.Contains(md, "{{CONTRAIL_IMAGE:image/png;base64,iVBORw0KGgoAAAANSUhEUg==}}") {
		t.Error("Expected rendered markdown to contain embedded PNG image")
	}
	if !strings.Contains(md, "{{CONTRAIL_IMAGE:image/jpeg;base64,BBBB}}") {
		t.Error("Expected rendered markdown to contain embedded JPEG image")
	}
	// Second user message has 2 images, so should have numbered labels
	if !strings.Contains(md, "**Image 1:**") {
		t.Error("Expected numbered image label for multi-image message")
	}
	if !strings.Contains(md, "**Image 2:**") {
		t.Error("Expected numbered image label for multi-image message")
	}
}
