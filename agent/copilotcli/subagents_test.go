// This file pins how subagent events are buffered and nested under their
// parent call part.

package copilotcli

import (
	"testing"

	"contrails/agent"
)

// subagentEvents is the shared opening: a user turn and the task call that
// starts the subagent.
func subagentEvents(t *testing.T, events ...string) []eventEnvelope {
	t.Helper()
	lines := append([]string{
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Parent question"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{"toolCallId": "call-task", "toolName": "task"}),
		eventLine(t, "subagent.started", "agent-1", "t3", map[string]any{
			"toolCallId": "call-task", "agentName": "helper", "agentDisplayName": "Helper",
		}),
	}, events...)
	return eventsFrom(t, lines...)
}

func TestSubagentPromptIsItsFirstSubPartAndDoesNotLeak(t *testing.T) {
	messages := assembleEvents(subagentEvents(t,
		eventLine(t, "user.message", "agent-1", "t4", map[string]any{"content": "Child prompt"}),
		eventLine(t, "assistant.message", "agent-1", "t5", map[string]any{"content": "Child reply"}),
		eventLine(t, "subagent.completed", "agent-1", "t6", map[string]any{"toolCallId": "call-task"}),
	))

	if len(messages) != 2 {
		t.Fatalf("messages = %#v, want the parent turn and reply", messages)
	}
	parts := messages[1].Parts
	if len(parts) != 1 || parts[0].Type != agent.PartToolCall {
		t.Fatalf("parent parts = %#v, want the task call alone", parts)
	}
	subParts := parts[0].SubParts
	if len(subParts) != 2 {
		t.Fatalf("SubParts = %#v, want the prompt and the reply", subParts)
	}
	if subParts[0].Type != agent.PartText || subParts[0].Content != "Child prompt" {
		t.Errorf("first sub-part = %#v, want the subagent prompt", subParts[0])
	}
	if subParts[1].Type != agent.PartText || subParts[1].Content != "Child reply" {
		t.Errorf("second sub-part = %#v, want the subagent reply", subParts[1])
	}
}

func TestFailedSubagentAppendsItsError(t *testing.T) {
	messages := assembleEvents(subagentEvents(t,
		eventLine(t, "user.message", "agent-1", "t4", map[string]any{"content": "Child prompt"}),
		eventLine(t, "subagent.failed", "agent-1", "t5", map[string]any{
			"toolCallId": "call-task", "error": "agent crashed",
		}),
	))

	subParts := messages[1].Parts[0].SubParts
	if len(subParts) != 2 {
		t.Fatalf("SubParts = %#v, want the prompt and the error", subParts)
	}
	if subParts[1].Type != agent.PartText || subParts[1].Content != "agent crashed" {
		t.Errorf("last sub-part = %#v, want the failure text", subParts[1])
	}
}

func TestSubagentEventsAfterCompletionAreKept(t *testing.T) {
	messages := assembleEvents(subagentEvents(t,
		eventLine(t, "user.message", "agent-1", "t4", map[string]any{"content": "First prompt"}),
		eventLine(t, "assistant.message", "agent-1", "t5", map[string]any{"content": "First reply"}),
		eventLine(t, "subagent.completed", "agent-1", "t6", map[string]any{"toolCallId": "call-task"}),
		eventLine(t, "user.message", "agent-1", "t7", map[string]any{"content": "Follow-up prompt"}),
		eventLine(t, "assistant.message", "agent-1", "t8", map[string]any{"content": "Follow-up reply"}),
	))

	subParts := messages[1].Parts[0].SubParts
	want := []string{"First prompt", "First reply", "Follow-up prompt", "Follow-up reply"}
	if len(subParts) != len(want) {
		t.Fatalf("SubParts = %#v, want %d parts", subParts, len(want))
	}
	for i := range want {
		if subParts[i].Type != agent.PartText || subParts[i].Content != want[i] {
			t.Errorf("sub-part %d = %#v, want text %q", i, subParts[i], want[i])
		}
	}
}

func TestSubagentWithoutAnEndIsAttachedAtTheEnd(t *testing.T) {
	messages := assembleEvents(subagentEvents(t,
		eventLine(t, "assistant.message", "agent-1", "t4", map[string]any{"content": "Unfinished reply"}),
	))

	subParts := messages[1].Parts[0].SubParts
	if len(subParts) != 1 || subParts[0].Content != "Unfinished reply" {
		t.Errorf("SubParts = %#v, want the buffered reply at end of input", subParts)
	}
}

func TestTurnStartLinksASubagentWithoutAStartEvent(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Parent question"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{"toolCallId": "call-task", "toolName": "task"}),
		eventLine(t, "assistant.turn_start", "agent-2", "t3", map[string]any{"parentToolCallId": "call-task"}),
		eventLine(t, "assistant.message", "agent-2", "t4", map[string]any{"content": "Linked reply"}),
		eventLine(t, "subagent.completed", "agent-2", "t5", map[string]any{"toolCallId": "call-task"}),
	))

	parts := messages[1].Parts
	if len(parts) != 1 || parts[0].Type != agent.PartToolCall {
		t.Fatalf("parent parts = %#v, want the task call alone", parts)
	}
	subParts := parts[0].SubParts
	if len(subParts) != 1 || subParts[0].Content != "Linked reply" {
		t.Errorf("SubParts = %#v, want the linked reply", subParts)
	}
}

func TestNestedSubagentNestsUnderItsOwnCall(t *testing.T) {
	messages := assembleEvents(eventsFrom(t,
		eventLine(t, "user.message", "", "t1", map[string]any{"content": "Parent question"}),
		eventLine(t, "tool.execution_start", "", "t2", map[string]any{"toolCallId": "call-outer", "toolName": "task"}),
		eventLine(t, "subagent.started", "agent-child", "t3", map[string]any{"toolCallId": "call-outer"}),
		eventLine(t, "tool.execution_start", "agent-child", "t4", map[string]any{"toolCallId": "call-inner", "toolName": "task"}),
		eventLine(t, "subagent.started", "agent-grandchild", "t5", map[string]any{"toolCallId": "call-inner"}),
		eventLine(t, "user.message", "agent-grandchild", "t6", map[string]any{"content": "Grand prompt"}),
		eventLine(t, "subagent.completed", "agent-grandchild", "t7", map[string]any{"toolCallId": "call-inner"}),
		eventLine(t, "subagent.completed", "agent-child", "t8", map[string]any{"toolCallId": "call-outer"}),
	))

	outer := messages[1].Parts
	if len(outer) != 1 {
		t.Fatalf("parent parts = %#v, want the outer call alone", outer)
	}
	childParts := outer[0].SubParts
	if len(childParts) != 1 || childParts[0].Type != agent.PartToolCall {
		t.Fatalf("child parts = %#v, want the inner call", childParts)
	}
	grandParts := childParts[0].SubParts
	if len(grandParts) != 1 || grandParts[0].Content != "Grand prompt" {
		t.Errorf("grandchild parts = %#v, want the grandchild prompt", grandParts)
	}
}
