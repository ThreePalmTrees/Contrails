// This file pins how events become messages: turns, thinking, tool calls and
// results, cancellation, compaction and ignored events.

package copilotcli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"contrails/agent"
)

// eventLine builds one events.jsonl line. agentID is left out when empty.
func eventLine(t *testing.T, eventType, agentID, timestamp string, data map[string]any) string {
	t.Helper()
	envelope := map[string]any{
		"type":      eventType,
		"data":      data,
		"id":        "evt",
		"parentId":  nil,
		"timestamp": timestamp,
	}
	if agentID != "" {
		envelope["agentId"] = agentID
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// eventsFrom decodes lines through the same reader production uses.
func eventsFrom(t *testing.T, lines ...string) []eventEnvelope {
	t.Helper()
	path := filepath.Join(t.TempDir(), eventsFileName)
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	var events []eventEnvelope
	skipped, err := readEvents(path, func(event eventEnvelope) bool {
		events = append(events, event)
		return true
	})
	if err != nil || skipped != 0 {
		t.Fatalf("readEvents = %d skipped, %v; want 0, nil", skipped, err)
	}
	return events
}

func TestUserTurnsOpenAndCloseAssistantMessages(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{"content": "Hi"}),
		eventLine(t, "user.message", "", "t3", map[string]any{"content": "Again", "source": "user"}),
		eventLine(t, "assistant.message", "", "t4", map[string]any{"content": "Second reply"}),
	))

	if len(messages) != 4 {
		t.Fatalf("messages = %d, want 4", len(messages))
	}
	if messages[0].Role != "user" || messages[0].Content != "Hello" || messages[0].Timestamp != "t1" {
		t.Errorf("first message = %#v, want the typed user turn with its timestamp", messages[0])
	}
	if messages[1].Role != "assistant" {
		t.Errorf("second message role = %q, want assistant", messages[1].Role)
	}
	if messages[2].Role != "user" || messages[2].Content != "Again" {
		t.Errorf("third message = %#v, want the second user turn", messages[2])
	}
	if messages[3].Role != "assistant" {
		t.Errorf("fourth message = %#v, want a fresh assistant message", messages[3])
	}
}

func TestUserMessageWithAnotherSourceIsNotAUserTurn(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Skill prompt", "source": "skill-1"}),
	))
	if len(messages) != 0 {
		t.Errorf("messages = %#v, want none for a message the user did not type", messages)
	}
}

func TestAssistantSideEventBeforeAUserMessageOpensAMessage(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "assistant.message", "", "t1", map[string]any{"content": "Starting up", "model": "test-model"}),
	))
	if len(messages) != 1 || messages[0].Role != "assistant" {
		t.Fatalf("messages = %#v, want one assistant message", messages)
	}
	if messages[0].Model != "test-model" {
		t.Errorf("Model = %q, want the first model seen", messages[0].Model)
	}
}

func TestAssistantMessageRendersThinkingThenText(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{
			"content":       "The reply",
			"reasoningText": "The thought",
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 2 {
		t.Fatalf("parts = %#v, want thinking then text", parts)
	}
	if parts[0].Type != agent.PartThinking || parts[0].Content != "The thought" {
		t.Errorf("first part = %#v, want the reasoning text", parts[0])
	}
	if parts[1].Type != agent.PartText || parts[1].Content != "The reply" {
		t.Errorf("second part = %#v, want the reply text", parts[1])
	}
}

func TestAssistantMessageFallsBackToReasoningBlockSummaries(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{
			"content": "The reply",
			"reasoningBlocks": map[string]any{
				"provider": "test-provider",
				"blocks": []any{
					map[string]any{"type": "thinking", "summary": []any{
						map[string]any{"type": "summary_text", "text": "First thought"},
					}},
					map[string]any{"type": "thinking", "summary": []any{
						map[string]any{"type": "summary_text", "text": "Second thought"},
					}},
				},
			},
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 2 || parts[0].Type != agent.PartThinking {
		t.Fatalf("parts = %#v, want thinking then text", parts)
	}
	if want := "First thought\nSecond thought"; parts[0].Content != want {
		t.Errorf("thinking = %q, want %q", parts[0].Content, want)
	}
}

func TestEncryptedOnlyReasoningBlocksGiveNoThinkingPart(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{
			"content": "The reply",
			"reasoningBlocks": map[string]any{
				"provider": "test-provider",
				"blocks": []any{
					map[string]any{"type": "thinking", "encrypted_content": "opaque"},
				},
			},
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 1 || parts[0].Type != agent.PartText {
		t.Errorf("parts = %#v, want only the reply text", parts)
	}
}

func TestChunkedAssistantMessagesAreMappedOneByOne(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{
			"content": "First chunk", "chunkIndex": 0, "chunkCount": 2,
		}),
		eventLine(t, "assistant.message", "", "t3", map[string]any{
			"content": "Second chunk", "chunkIndex": 1, "chunkCount": 2,
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 2 {
		t.Fatalf("parts = %#v, want one part per chunk", parts)
	}
	if parts[0].Content != "First chunk" || parts[1].Content != "Second chunk" {
		t.Errorf("parts = %#v, want the chunks in order and not joined", parts)
	}
}

func TestReasoningEventReplacesMessageThinkingOnce(t *testing.T) {
	tests := []struct {
		name      string
		reasoning string
		message   string
	}{
		{
			name: "reasoning after the message",
			reasoning: eventLine(t, "assistant.reasoning", "", "t3", map[string]any{
				"content": "Full thought", "apiCallId": "call-api",
			}),
			message: eventLine(t, "assistant.message", "", "t2", map[string]any{
				"content": "The reply", "reasoningText": "Summary thought", "apiCallId": "call-api",
			}),
		},
		{
			name: "reasoning before the message",
			reasoning: eventLine(t, "assistant.reasoning", "", "t2", map[string]any{
				"content": "Full thought", "apiCallId": "call-api",
			}),
			message: eventLine(t, "assistant.message", "", "t3", map[string]any{
				"content": "The reply", "reasoningText": "Summary thought", "apiCallId": "call-api",
			}),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			messages := assembleEvents(eventsFrom(t,
				eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
				test.reasoning,
				test.message,
			))
			var thoughts []string
			for _, part := range messages[1].Parts {
				if part.Type == agent.PartThinking {
					thoughts = append(thoughts, part.Content)
				}
			}
			if len(thoughts) != 1 || thoughts[0] != "Full thought" {
				t.Errorf("thinking = %#v, want only the full reasoning once", thoughts)
			}
		})
	}
}

func TestThinkingOfDifferentCallsIsKept(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{
			"content": "First", "reasoningText": "First thought", "apiCallId": "call-one",
		}),
		eventLine(t, "assistant.message", "", "t3", map[string]any{
			"content": "Second", "reasoningText": "Second thought", "apiCallId": "call-two",
		}),
	))
	thoughts := 0
	for _, part := range messages[1].Parts {
		if part.Type == agent.PartThinking {
			thoughts++
		}
	}
	if thoughts != 2 {
		t.Errorf("thinking parts = %d, want 2 for two calls", thoughts)
	}
}

func TestToolStartRendersCallAndTerminalDetail(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{
			"toolCallId": "call-bash",
			"toolName":   "bash",
			"toolTitle":  "Run the tests",
			"arguments":  map[string]any{"command": "go test ./..."},
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 1 || parts[0].Type != agent.PartToolCall {
		t.Fatalf("parts = %#v, want one tool call", parts)
	}
	part := parts[0]
	if part.Tool != "bash" || part.Title != "Run the tests" || part.ToolArgs != "go test ./..." {
		t.Errorf("part = %#v, want the bash call shortened", part)
	}
	if part.ToolDetail == nil || part.ToolDetail.Kind != "terminal" || part.ToolDetail.Command != "go test ./..." {
		t.Errorf("ToolDetail = %#v, want the terminal command", part.ToolDetail)
	}
}

func TestStringArgumentsAreShownAsTheyAre(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{
			"toolCallId": "call-patch",
			"toolName":   "apply_patch",
			"arguments":  "*** Begin Patch\n*** End Patch",
		}),
	))
	part := messages[1].Parts[0]
	if want := "*** Begin Patch *** End Patch"; part.ToolArgs != want {
		t.Errorf("ToolArgs = %q, want %q", part.ToolArgs, want)
	}
	if part.ToolDetail != nil {
		t.Errorf("ToolDetail = %#v, want nil for a non-bash call", part.ToolDetail)
	}
}

func TestOverlappingToolCallsKeepResultsNextToTheirCalls(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{"toolCallId": "call-a", "toolName": "view"}),
		eventLine(t, "tool.execution_start", "", "t3", map[string]any{"toolCallId": "call-b", "toolName": "grep"}),
		eventLine(t, "tool.execution_complete", "", "t4", map[string]any{
			"toolCallId": "call-a", "success": true, "result": map[string]any{"content": "A output"},
		}),
		eventLine(t, "tool.execution_complete", "", "t5", map[string]any{
			"toolCallId": "call-b", "success": true, "result": map[string]any{"content": "B output"},
		}),
	))
	parts := messages[1].Parts
	want := []struct {
		kind    agent.MessagePartType
		content string
	}{
		{kind: agent.PartToolCall},
		{kind: agent.PartToolResult, content: "A output"},
		{kind: agent.PartToolCall},
		{kind: agent.PartToolResult, content: "B output"},
	}
	if len(parts) != len(want) {
		t.Fatalf("parts = %#v, want %d", parts, len(want))
	}
	for i := range want {
		if parts[i].Type != want[i].kind || parts[i].Content != want[i].content {
			t.Errorf("part %d = %#v, want type %s content %q", i, parts[i], want[i].kind, want[i].content)
		}
	}
}

func TestToolCompleteWithoutStartShowsCallThenResult(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "tool.execution_complete", "", "t2", map[string]any{
			"toolCallId": "call-lone", "success": true, "result": map[string]any{"content": "Lone output"},
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 2 || parts[0].Type != agent.PartToolCall || parts[1].Type != agent.PartToolResult {
		t.Fatalf("parts = %#v, want a call then its result", parts)
	}
	if parts[1].Content != "Lone output" {
		t.Errorf("result = %q, want the output", parts[1].Content)
	}
}

func TestToolStartWithoutCompleteStaysACall(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{"toolCallId": "call-open", "toolName": "view"}),
	))
	parts := messages[1].Parts
	if len(parts) != 1 || parts[0].Type != agent.PartToolCall {
		t.Errorf("parts = %#v, want the call alone", parts)
	}
}

func TestToolCompleteUsesDetailThenContentAndError(t *testing.T) {
	tests := []struct {
		name string
		data map[string]any
		want string
	}{
		{
			name: "detailed content",
			data: map[string]any{"success": true, "result": map[string]any{
				"content": "short", "detailedContent": "the full output",
			}},
			want: "the full output",
		},
		{
			name: "content when there is no detail",
			data: map[string]any{"success": true, "result": map[string]any{"content": "the output"}},
			want: "the output",
		},
		{
			name: "error object",
			data: map[string]any{"success": false, "error": map[string]any{"message": "object failure"}},
			want: "object failure",
		},
		{
			name: "error string",
			data: map[string]any{"success": false, "error": "string failure"},
			want: "string failure",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := map[string]any{"toolCallId": "call-x"}
			for key, value := range test.data {
				data[key] = value
			}
			messages := assembleEvents(eventsFrom(t,
				eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
				eventLine(t, "tool.execution_complete", "", "t2", data),
			))
			var result string
			for _, part := range messages[1].Parts {
				if part.Type == agent.PartToolResult {
					result = part.Content
				}
			}
			if result != test.want {
				t.Errorf("result = %q, want %q", result, test.want)
			}
		})
	}
}

func TestToolCompleteAddsFileEditsAfterTheResult(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{"toolCallId": "call-edit", "toolName": "edit"}),
		eventLine(t, "tool.execution_complete", "", "t3", map[string]any{
			"toolCallId": "call-edit",
			"success":    true,
			"result":     map[string]any{"content": "done"},
			"fileEdits": []any{
				map[string]any{"path": "/Users/user/project/notes.md", "kind": "edit"},
				map[string]any{"path": "/Users/user/project/new.md", "kind": "create"},
			},
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 4 {
		t.Fatalf("parts = %#v, want call, result and two edits", parts)
	}
	if parts[0].Type != agent.PartToolCall || parts[1].Type != agent.PartToolResult {
		t.Errorf("parts = %#v, want the result right after the call", parts)
	}
	if parts[2].Type != agent.PartFileEdit || parts[2].FilePath != "/Users/user/project/notes.md" || !parts[2].IsEdit {
		t.Errorf("first edit = %#v, want an edit of notes.md", parts[2])
	}
	if parts[3].Type != agent.PartFileEdit || parts[3].FilePath != "/Users/user/project/new.md" || parts[3].IsEdit {
		t.Errorf("second edit = %#v, want a create of new.md", parts[3])
	}
	if files := messages[1].FilesEdited; len(files) != 2 || files[0] != "/Users/user/project/notes.md" {
		t.Errorf("FilesEdited = %#v, want both paths once", files)
	}
}

func TestAbortMarksTheMessageCanceled(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{"content": "Starting"}),
		eventLine(t, "abort", "", "t3", map[string]any{"reason": "user-canceled"}),
	))
	if len(messages) != 2 || !messages[1].Canceled {
		t.Fatalf("messages = %#v, want the assistant message canceled", messages)
	}
}

func TestSessionErrorAppendsItsText(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.message", "", "t2", map[string]any{"content": "Working"}),
		eventLine(t, "session.error", "", "t3", map[string]any{"message": "Network unavailable"}),
	))
	parts := messages[1].Parts
	if len(parts) != 2 || parts[1].Type != agent.PartText || parts[1].Content != "Network unavailable" {
		t.Errorf("parts = %#v, want the error text last", parts)
	}
}

func TestCompactionAddsASummary(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "session.compaction_complete", "", "t2", map[string]any{
			"success": true, "summaryContent": "Earlier context summary",
		}),
	))
	parts := messages[1].Parts
	if len(parts) != 1 || parts[0].Type != agent.PartCompaction || parts[0].Content != "Earlier context summary" {
		t.Errorf("parts = %#v, want one compaction part", parts)
	}
}

func TestFailedCompactionAddsNothing(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "session.compaction_complete", "", "t2", map[string]any{
			"success": false, "summaryContent": "Not kept",
		}),
	))
	if len(messages) != 1 {
		t.Errorf("messages = %#v, want only the user turn", messages)
	}
}

func TestOtherAndUnknownEventsAddNothing(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Hello"}),
		eventLine(t, "assistant.turn_start", "", "t2", map[string]any{"turnId": "turn-1"}),
		eventLine(t, "assistant.turn_end", "", "t3", map[string]any{"turnId": "turn-1"}),
		eventLine(t, "assistant.usage", "", "t4", map[string]any{"outputTokens": 4}),
		eventLine(t, "model.change", "", "t5", map[string]any{"model": "other"}),
		eventLine(t, "permission.requested", "", "t6", map[string]any{"kind": "shell"}),
		eventLine(t, "skill.invoked", "", "t7", map[string]any{"name": "skill"}),
		eventLine(t, "session.shutdown", "", "t8", map[string]any{"reason": "done"}),
		eventLine(t, "brand.new_event", "", "t9", map[string]any{"anything": true}),
	))
	if len(messages) != 1 || messages[0].Role != "user" {
		t.Errorf("messages = %#v, want only the user turn", messages)
	}
}
