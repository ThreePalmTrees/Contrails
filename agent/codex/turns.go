// This file assembles Codex history records into user and assistant
// messages. It owns turn state and never reads files.

package codex

import (
	"time"

	"contrails/agent"
)

// subagentCall is one subagent part in a finished message list.
type subagentCall struct {
	messageIndex int
	partIndex    int
	childID      string
}

// turnAssembler builds messages from history records one at a time.
type turnAssembler struct {
	messages   []agent.ParsedMessage
	open       int // index of the open assistant message, or -1
	model      string
	compaction string
	subagents  []subagentCall
	fallback   *fallbackTracker
	malformed  int
}

// newTurnAssembler returns an assembler with no open message.
func newTurnAssembler() *turnAssembler {
	return &turnAssembler{open: -1, fallback: newFallbackTracker()}
}

// add feeds one record to the assembler.
func (a *turnAssembler) add(record historyRecord) {
	switch record.kind {
	case historyTurnStarted:
		a.open = -1
		a.openAssistant(record.timestamp)

	case historyTurnContext:
		if a.open >= 0 {
			a.messages[a.open].Model = record.model
		}
		a.model = record.model

	case historyItem:
		if record.itemType == "UserMessage" {
			text, attachments, err := userMessage(record.item)
			if err != nil {
				a.malformed++
				return
			}
			a.addUser(record.timestamp, text, attachments)
			return
		}
		a.addItem(record)

	case historyTurnComplete:
		if a.open >= 0 && record.errorText != "" {
			a.messages[a.open].Parts = append(a.messages[a.open].Parts, agent.MessagePart{
				Type:    agent.PartText,
				Content: "Error: " + record.errorText,
			})
		}
		a.open = -1

	case historyTurnAborted:
		target := a.open
		if target < 0 {
			target = a.lastAssistant()
		}
		if target >= 0 {
			a.messages[target].Canceled = true
		}
		a.open = -1

	case historyCompacted:
		if record.compactedMessage != "" {
			a.compaction = record.compactedMessage
		}

	case historyResponseItem:
		a.addDrafts(record, a.fallback.parts(record))
	}
}

// finish returns the messages and the subagent parts with their final
// message and part indexes.
func (a *turnAssembler) finish() ([]agent.ParsedMessage, []subagentCall) {
	var messages []agent.ParsedMessage
	indexes := make(map[int]int, len(a.messages))
	for i, message := range a.messages {
		if message.Role == "assistant" && len(message.Parts) == 0 && !message.Canceled {
			continue
		}
		message.FilesEdited = filesEdited(message.Parts)
		indexes[i] = len(messages)
		messages = append(messages, message)
	}

	var subagents []subagentCall
	for _, call := range a.subagents {
		index, ok := indexes[call.messageIndex]
		if !ok {
			continue
		}
		call.messageIndex = index
		subagents = append(subagents, call)
	}
	return messages, subagents
}

// addUser adds a user message. Inside a turn it keeps its place relative to
// the open assistant message.
func (a *turnAssembler) addUser(timestamp, text string, attachments []string) {
	if a.open < 0 {
		a.messages = append(a.messages, agent.ParsedMessage{
			Timestamp:   messageTimestamp(timestamp),
			Role:        "user",
			Content:     text,
			Attachments: attachments,
		})
		return
	}

	if len(a.messages[a.open].Parts) == 0 {
		// The user message goes before the still-empty assistant message.
		a.messages = append(a.messages, agent.ParsedMessage{})
		copy(a.messages[a.open+1:], a.messages[a.open:])
		a.messages[a.open] = agent.ParsedMessage{
			Timestamp:   messageTimestamp(timestamp),
			Role:        "user",
			Content:     text,
			Attachments: attachments,
		}
		a.open++
		return
	}

	a.open = -1
	a.messages = append(a.messages, agent.ParsedMessage{
		Timestamp:   messageTimestamp(timestamp),
		Role:        "user",
		Content:     text,
		Attachments: attachments,
	})
	a.openAssistant(timestamp)
}

// addItem appends one item's parts to the open assistant message, the last
// assistant message, or a new assistant message when there is neither.
func (a *turnAssembler) addItem(record historyRecord) {
	parts, err := itemParts(record.itemType, record.item)
	if err != nil {
		a.malformed++
		return
	}
	a.addDrafts(record, parts)
}

// addDrafts places parts exactly as an item's parts are placed.
func (a *turnAssembler) addDrafts(record historyRecord, parts []partDraft) {
	if len(parts) == 0 {
		return
	}

	target := a.open
	if target < 0 {
		target = a.lastAssistant()
	}
	if target < 0 {
		a.openAssistant(record.timestamp)
		target = a.open
	}

	for _, draft := range parts {
		part := draft.part
		if part.Type == agent.PartCompaction && part.Content == "" && a.compaction != "" {
			part.Content = a.compaction
			a.compaction = ""
		}
		a.messages[target].Parts = append(a.messages[target].Parts, part)
		if draft.childID != "" {
			a.subagents = append(a.subagents, subagentCall{
				messageIndex: target,
				partIndex:    len(a.messages[target].Parts) - 1,
				childID:      draft.childID,
			})
		}
	}
}

// openAssistant appends an open assistant message using the remembered model.
func (a *turnAssembler) openAssistant(timestamp string) {
	a.messages = append(a.messages, agent.ParsedMessage{
		Timestamp: messageTimestamp(timestamp),
		Role:      "assistant",
		Model:     a.model,
	})
	a.open = len(a.messages) - 1
}

// lastAssistant returns the index of the last assistant message, or -1.
func (a *turnAssembler) lastAssistant() int {
	for i := len(a.messages) - 1; i >= 0; i-- {
		if a.messages[i].Role == "assistant" {
			return i
		}
	}
	return -1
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

// messageTimestamp formats a rollout timestamp in local time, the same way
// the session's created time is formatted, so every time in one contrail
// uses one clock. A timestamp that does not parse is returned unchanged.
func messageTimestamp(timestamp string) string {
	if timestamp == "" {
		return "unknown"
	}
	parsed, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		return timestamp
	}
	return agent.FormatTimestamp(parsed.UnixMilli())
}
