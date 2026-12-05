package codex

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"contrails/agent"
)

// turnTime is an RFC 3339 rollout timestamp for the assembler tests.
func turnTime(second int) string {
	return fmt.Sprintf("2026-12-05T14:33:%02d.000Z", second)
}

// turnDisplay is the parsed-message timestamp for turnTime(second).
// turnDisplay is turnTime as a contrail shows it: in local time.
func turnDisplay(second int) string {
	return agent.FormatTimestamp(time.Date(2026, 12, 5, 14, 33, second, 0, time.UTC).UnixMilli())
}

func startedRecord(second int) historyRecord {
	return historyRecord{kind: historyTurnStarted, timestamp: turnTime(second), turnID: "turn-1"}
}

func contextRecord(second int, model string) historyRecord {
	return historyRecord{
		kind:      historyTurnContext,
		timestamp: turnTime(second),
		turnID:    "turn-1",
		model:     model,
	}
}

func itemRecord(second int, itemType, raw string) historyRecord {
	return historyRecord{
		kind:      historyItem,
		timestamp: turnTime(second),
		turnID:    "turn-1",
		itemType:  itemType,
		item:      []byte(raw),
	}
}

func completeRecord(second int, errorText string) historyRecord {
	return historyRecord{
		kind:      historyTurnComplete,
		timestamp: turnTime(second),
		turnID:    "turn-1",
		errorText: errorText,
	}
}

func abortedRecord(second int) historyRecord {
	return historyRecord{
		kind:      historyTurnAborted,
		timestamp: turnTime(second),
		turnID:    "turn-1",
		reason:    "interrupted",
	}
}

func compactedRecord(second int, message string) historyRecord {
	return historyRecord{
		kind:             historyCompacted,
		timestamp:        turnTime(second),
		compactedMessage: message,
	}
}

func userItem(text string) string {
	return `{"id":"u1","content":[{"type":"text","text":"` + text + `"}]}`
}

func agentItem(text string) string {
	return `{"id":"a1","content":[{"type":"Text","text":"` + text + `"}]}`
}

func TestTurnAssembler_NormalTurn(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(contextRecord(1, "gpt-5"))
	asm.add(itemRecord(2, "UserMessage", userItem("hello")))
	asm.add(itemRecord(3, "AgentMessage", agentItem("hi")))
	asm.add(completeRecord(4, ""))

	messages, subagents := asm.finish()
	want := []agent.ParsedMessage{
		{
			Timestamp: turnDisplay(2),
			Role:      "user",
			Content:   "hello",
		},
		{
			Timestamp: turnDisplay(0),
			Role:      "assistant",
			Model:     "gpt-5",
			Parts:     []agent.MessagePart{{Type: agent.PartText, Content: "hi"}},
		},
	}
	if !reflect.DeepEqual(messages, want) {
		t.Errorf("messages = %#v, want %#v", messages, want)
	}
	if len(subagents) != 0 {
		t.Errorf("subagents = %#v, want none", subagents)
	}
}

func TestTurnAssembler_CarriesModelAcrossTurns(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(contextRecord(1, "gpt-5"))
	asm.add(itemRecord(2, "UserMessage", userItem("first")))
	asm.add(itemRecord(3, "AgentMessage", agentItem("answer one")))
	asm.add(completeRecord(4, ""))
	asm.add(startedRecord(5))
	asm.add(itemRecord(6, "UserMessage", userItem("second")))
	asm.add(itemRecord(7, "AgentMessage", agentItem("answer two")))
	asm.add(completeRecord(8, ""))

	messages, _ := asm.finish()
	if len(messages) != 4 {
		t.Fatalf("got %d messages, want 4", len(messages))
	}
	if messages[1].Role != "assistant" || messages[1].Model != "gpt-5" {
		t.Errorf("first assistant = %#v, want model gpt-5", messages[1])
	}
	if messages[3].Role != "assistant" || messages[3].Model != "gpt-5" {
		t.Errorf("second assistant = %#v, want carried model gpt-5", messages[3])
	}
	if messages[3].Timestamp != turnDisplay(5) {
		t.Errorf("second assistant timestamp = %q, want %q", messages[3].Timestamp, turnDisplay(5))
	}
}

func TestTurnAssembler_AbortedTurnWithParts(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(contextRecord(1, "gpt-5"))
	asm.add(itemRecord(2, "UserMessage", userItem("hello")))
	asm.add(itemRecord(3, "AgentMessage", agentItem("partial")))
	asm.add(abortedRecord(4))

	messages, _ := asm.finish()
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	if !messages[1].Canceled {
		t.Error("assistant Canceled = false, want true")
	}
	if len(messages[1].Parts) != 1 || messages[1].Parts[0].Content != "partial" {
		t.Errorf("assistant parts = %#v, want the partial answer", messages[1].Parts)
	}
}

func TestTurnAssembler_AbortedTurnWithoutParts(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(abortedRecord(1))

	messages, _ := asm.finish()
	want := []agent.ParsedMessage{{
		Timestamp: turnDisplay(0),
		Role:      "assistant",
		Canceled:  true,
	}}
	if !reflect.DeepEqual(messages, want) {
		t.Errorf("messages = %#v, want %#v", messages, want)
	}
}

func TestTurnAssembler_TurnCompleteError(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(itemRecord(1, "UserMessage", userItem("hello")))
	asm.add(itemRecord(2, "AgentMessage", agentItem("partial")))
	asm.add(completeRecord(3, "boom"))

	messages, _ := asm.finish()
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	wantParts := []agent.MessagePart{
		{Type: agent.PartText, Content: "partial"},
		{Type: agent.PartText, Content: "Error: boom"},
	}
	if !reflect.DeepEqual(messages[1].Parts, wantParts) {
		t.Errorf("assistant parts = %#v, want %#v", messages[1].Parts, wantParts)
	}
}

func TestTurnAssembler_ItemsAfterTaskComplete(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(itemRecord(1, "UserMessage", userItem("hello")))
	asm.add(itemRecord(2, "AgentMessage", agentItem("early")))
	asm.add(completeRecord(3, ""))
	asm.add(itemRecord(4, "AgentMessage", agentItem("late")))

	messages, _ := asm.finish()
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	wantParts := []agent.MessagePart{
		{Type: agent.PartText, Content: "early"},
		{Type: agent.PartText, Content: "late"},
	}
	if !reflect.DeepEqual(messages[1].Parts, wantParts) {
		t.Errorf("assistant parts = %#v, want %#v", messages[1].Parts, wantParts)
	}
}

func TestTurnAssembler_MidTurnUserMessage(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(contextRecord(1, "gpt-5"))
	asm.add(itemRecord(2, "UserMessage", userItem("first")))
	asm.add(itemRecord(3, "AgentMessage", agentItem("answer one")))
	asm.add(itemRecord(4, "UserMessage", userItem("steer")))
	asm.add(itemRecord(5, "AgentMessage", agentItem("answer two")))
	asm.add(completeRecord(6, ""))

	messages, _ := asm.finish()
	if len(messages) != 4 {
		t.Fatalf("got %d messages, want 4", len(messages))
	}
	wantRoles := []string{"user", "assistant", "user", "assistant"}
	for i, role := range wantRoles {
		if messages[i].Role != role {
			t.Errorf("message %d role = %q, want %q", i, messages[i].Role, role)
		}
	}
	if messages[2].Content != "steer" {
		t.Errorf("mid-turn user content = %q, want steer", messages[2].Content)
	}
	if messages[3].Timestamp != turnDisplay(4) {
		t.Errorf("new assistant timestamp = %q, want %q", messages[3].Timestamp, turnDisplay(4))
	}
	if messages[3].Model != "gpt-5" {
		t.Errorf("new assistant model = %q, want gpt-5", messages[3].Model)
	}
}

func TestTurnAssembler_UserMessageOutsideTurn(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(itemRecord(0, "UserMessage", userItem("lonely")))

	messages, _ := asm.finish()
	want := []agent.ParsedMessage{{
		Timestamp: turnDisplay(0),
		Role:      "user",
		Content:   "lonely",
	}}
	if !reflect.DeepEqual(messages, want) {
		t.Errorf("messages = %#v, want %#v", messages, want)
	}
}

func TestTurnAssembler_CompactionSummary(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(compactedRecord(1, "summary text"))
	asm.add(itemRecord(2, "ContextCompaction", `{"id":"c1"}`))
	asm.add(completeRecord(3, ""))

	messages, _ := asm.finish()
	if len(messages) != 1 {
		t.Fatalf("got %d messages, want 1", len(messages))
	}
	wantParts := []agent.MessagePart{{Type: agent.PartCompaction, Content: "summary text"}}
	if !reflect.DeepEqual(messages[0].Parts, wantParts) {
		t.Errorf("assistant parts = %#v, want %#v", messages[0].Parts, wantParts)
	}
}

func TestTurnAssembler_ListsSubagentCallIndexes(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(itemRecord(1, "UserMessage", userItem("hello")))
	asm.add(itemRecord(2, "AgentMessage", agentItem("before")))
	asm.add(itemRecord(3, "SubAgentActivity",
		`{"id":"s1","kind":"started","agent_thread_id":"child-1","agent_path":"/root/worker"}`))
	asm.add(itemRecord(4, "AgentMessage", agentItem("after")))
	asm.add(completeRecord(5, ""))

	messages, subagents := asm.finish()
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	if len(subagents) != 1 {
		t.Fatalf("got %d subagent calls, want 1", len(subagents))
	}
	want := subagentCall{messageIndex: 1, partIndex: 1, childID: "child-1"}
	if subagents[0] != want {
		t.Errorf("subagent call = %#v, want %#v", subagents[0], want)
	}
	if messages[1].Parts[1].Tool != "subagent" {
		t.Errorf("part 1 tool = %q, want subagent", messages[1].Parts[1].Tool)
	}
}

func TestTurnAssembler_CountsMalformedItem(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(itemRecord(1, "UserMessage", userItem("hello")))
	asm.add(itemRecord(2, "AgentMessage", `{not json`))
	asm.add(completeRecord(3, ""))

	messages, _ := asm.finish()
	if asm.malformed != 1 {
		t.Errorf("malformed = %d, want 1", asm.malformed)
	}
	if len(messages) != 1 || messages[0].Role != "user" {
		t.Errorf("messages = %#v, want only the user message", messages)
	}
}

func TestTurnAssembler_FillsFilesEditedOnce(t *testing.T) {
	const change = `{"id":"f1","changes":{"/repo/a.txt":{"type":"add","content":"x"}},"status":"completed"}`
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(itemRecord(1, "UserMessage", userItem("hello")))
	asm.add(itemRecord(2, "FileChange", change))
	asm.add(itemRecord(3, "FileChange", change))
	asm.add(completeRecord(4, ""))

	messages, _ := asm.finish()
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	want := []string{"/repo/a.txt"}
	if !reflect.DeepEqual(messages[1].FilesEdited, want) {
		t.Errorf("FilesEdited = %#v, want %#v", messages[1].FilesEdited, want)
	}
}

func TestTurnAssembler_DropsEmptyAssistant(t *testing.T) {
	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(completeRecord(1, ""))

	messages, _ := asm.finish()
	if len(messages) != 0 {
		t.Errorf("messages = %#v, want none", messages)
	}
}

func TestMessageTimestamp_UsesLocalTime(t *testing.T) {
	const raw = "2026-12-05T14:33:56.123Z"
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := messageTimestamp(raw), parsed.Local().Format("2006-01-02 15:04:05"); got != want {
		t.Errorf("messageTimestamp(%q) = %q, want %q", raw, got, want)
	}
	if got := messageTimestamp(""); got != "unknown" {
		t.Errorf("messageTimestamp(\"\") = %q, want unknown", got)
	}
	if got := messageTimestamp("not a time"); got != "not a time" {
		t.Errorf("messageTimestamp(bad) = %q, want it unchanged", got)
	}
}
