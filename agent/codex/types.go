// This file holds the JSON wire types Codex writes. It decodes only the
// fields Contrails uses and leaves item payloads raw.

package codex

import (
	"encoding/json"
	"fmt"
)

// rolloutLine is the envelope every rollout line shares.
type rolloutLine struct {
	Timestamp string          `json:"timestamp"`
	Ordinal   int             `json:"ordinal"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

// sessionMeta is the first line's payload.
type sessionMeta struct {
	ID                          string          `json:"id"`
	Timestamp                   string          `json:"timestamp"`
	Cwd                         string          `json:"cwd"`
	HistoryMode                 string          `json:"history_mode"`
	Source                      json.RawMessage `json:"source"`
	ParentThreadID              string          `json:"parent_thread_id"`
	AgentNickname               string          `json:"agent_nickname"`
	AgentRole                   string          `json:"agent_role"`
	AgentPath                   string          `json:"agent_path"`
	SubagentHistoryStartOrdinal int             `json:"subagent_history_start_ordinal"`
	ForkedFromID                string          `json:"forked_from_id"`
	ForkedFromOrdinalExclusive  int             `json:"forked_from_ordinal_exclusive"`
	HistoryBase                 *historyBase    `json:"history_base"`
}

// historyBase points at the file a fork or revert starts from. ThreadID is a
// rollout id, not a thread id.
type historyBase struct {
	ThreadID            string `json:"thread_id"`
	EndOrdinalExclusive int    `json:"end_ordinal_exclusive"`
	EndByteOffset       int64  `json:"end_byte_offset"`
}

// turnContext is the payload of a turn_context line.
type turnContext struct {
	Model  string `json:"model"`
	TurnID string `json:"turn_id"`
}

// eventMsg is the payload of an event_msg line. Item stays raw until a mapper
// decodes the item type it names.
type eventMsg struct {
	Type             string          `json:"type"`
	TurnID           string          `json:"turn_id"`
	Error            json.RawMessage `json:"error"`
	Reason           string          `json:"reason"`
	LastAgentMessage string          `json:"last_agent_message"`
	Item             json.RawMessage `json:"item"`
}

// errorText returns a task_complete error's text. Codex writes the error as
// an object with a message field; a plain string is accepted too.
func (e eventMsg) errorText() string {
	var detail struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(e.Error, &detail) == nil {
		return detail.Message
	}
	var text string
	if json.Unmarshal(e.Error, &text) == nil {
		return text
	}
	return ""
}

// decodeLine decodes one raw rollout line. A malformed line returns an error
// so the caller can count it and skip it.
func decodeLine(raw []byte) (rolloutLine, error) {
	var line rolloutLine
	if err := json.Unmarshal(raw, &line); err != nil {
		return rolloutLine{}, fmt.Errorf("codex: decode line: %w", err)
	}
	return line, nil
}

// itemType returns the item's type field, or "" when the payload is not a
// JSON object with a type string.
func itemType(raw json.RawMessage) string {
	var item struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &item); err != nil {
		return ""
	}
	return item.Type
}
