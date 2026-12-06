// This file assembles decoded Copilot CLI events into contrail messages. It
// owns turn boundaries, message models and where tool results sit.

package copilotcli

import (
	"encoding/json"

	"contrails/agent"
)

// assembleEvents turns one session's events, in file order, into messages.
func assembleEvents(events []eventEnvelope) []agent.ParsedMessage {
	assembler := &assembler{
		open:      -1,
		subagents: make(map[string]*subagentBuffer),
		callAgent: make(map[string]string),
		attached:  make(map[string]bool),
	}
	for _, event := range events {
		assembler.apply(event)
	}
	return assembler.finish()
}

// messageDraft is one message while it is being built. Parts keep their call
// links until the message is final.
type messageDraft struct {
	timestamp string
	role      string
	content   string
	model     string
	canceled  bool
	parts     []draftPart
}

// assembler is the state one session's events are applied to.
type assembler struct {
	messages  []*messageDraft
	open      int // index of the open assistant message, -1 when none
	subagents map[string]*subagentBuffer
	callAgent map[string]string // tool call id -> subagent id
	attached  map[string]bool
}

// apply routes one event to its subagent, to a user message, or to the open
// assistant message.
func (a *assembler) apply(event eventEnvelope) {
	if a.applySubagent(event) {
		return
	}
	if event.Type == "user.message" {
		a.applyUser(event)
		return
	}
	mapper, ok := eventMappers[event.Type]
	if !ok {
		return
	}
	if a.open < 0 {
		a.openAssistant(event.Timestamp)
	}
	message := a.messages[a.open]
	result := mapper(event)
	message.parts = addMapped(message.parts, result)
	if message.model == "" {
		message.model = result.model
	}
	if result.canceled {
		message.canceled = true
	}
}

// applyUser closes the open assistant message and adds a typed user turn.
// A message the user did not type adds nothing.
func (a *assembler) applyUser(event eventEnvelope) {
	var data userMessageData
	_ = json.Unmarshal(event.Data, &data)
	if data.Source != "" && data.Source != "user" {
		return
	}
	a.open = -1
	a.messages = append(a.messages, &messageDraft{
		timestamp: event.Timestamp,
		role:      "user",
		content:   data.Content,
	})
}

// openAssistant starts an assistant message at timestamp.
func (a *assembler) openAssistant(timestamp string) {
	a.messages = append(a.messages, &messageDraft{
		timestamp: timestamp,
		role:      "assistant",
	})
	a.open = len(a.messages) - 1
}

// addMapped places one event's parts. A completed call's parts go directly
// after its call part; a completion with no start shows its call first.
func addMapped(parts []draftPart, result mapped) []draftPart {
	if !result.complete {
		return append(parts, result.parts...)
	}
	index := callIndex(parts, result.callID)
	if index < 0 {
		parts = append(parts, draftPart{
			part:       agent.MessagePart{Type: agent.PartToolCall},
			toolCallID: result.callID,
		})
		return append(parts, result.parts...)
	}
	return insertAfter(parts, index, result.parts)
}

// callIndex returns the last call part with toolCallID, or -1.
func callIndex(parts []draftPart, toolCallID string) int {
	if toolCallID == "" {
		return -1
	}
	for index := len(parts) - 1; index >= 0; index-- {
		part := parts[index]
		if part.part.Type == agent.PartToolCall && part.toolCallID == toolCallID {
			return index
		}
	}
	return -1
}

// insertAfter inserts added directly after index.
func insertAfter(parts []draftPart, index int, added []draftPart) []draftPart {
	result := make([]draftPart, 0, len(parts)+len(added))
	result = append(result, parts[:index+1]...)
	result = append(result, added...)
	return append(result, parts[index+1:]...)
}

// finish finalizes every subagent, then every message. An assistant message
// with no parts and no cancellation is dropped, as the other drivers do.
func (a *assembler) finish() []agent.ParsedMessage {
	for agentID := range a.subagents {
		a.attach(agentID)
	}

	var messages []agent.ParsedMessage
	for _, draft := range a.messages {
		parts := finalizeParts(draft.parts)
		if draft.role == "assistant" && len(parts) == 0 && !draft.canceled {
			continue
		}
		messages = append(messages, agent.ParsedMessage{
			Timestamp:   draft.timestamp,
			Role:        draft.role,
			Content:     draft.content,
			Parts:       parts,
			FilesEdited: filesEdited(parts),
			Model:       draft.model,
			Canceled:    draft.canceled,
		})
	}
	return messages
}

// finalizeParts turns drafts into parts. Thinking from an assistant.message
// line is dropped when the same model call also has an assistant.reasoning
// event, so thinking appears once per call and the other parts keep their
// order.
func finalizeParts(records []draftPart) []agent.MessagePart {
	reasoned := make(map[string]bool)
	for _, record := range records {
		if record.part.Type == agent.PartThinking && record.apiCallID != "" && !record.fromMessage {
			reasoned[record.apiCallID] = true
		}
	}

	parts := make([]agent.MessagePart, 0, len(records))
	for _, record := range records {
		if record.part.Type == agent.PartThinking && record.fromMessage && reasoned[record.apiCallID] {
			continue
		}
		parts = append(parts, record.part)
	}
	return parts
}

// filesEdited lists each file-edit path once, in part order.
func filesEdited(parts []agent.MessagePart) []string {
	var files []string
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		if part.Type != agent.PartFileEdit || part.FilePath == "" || seen[part.FilePath] {
			continue
		}
		seen[part.FilePath] = true
		files = append(files, part.FilePath)
	}
	return files
}
