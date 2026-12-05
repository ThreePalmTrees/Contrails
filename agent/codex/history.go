// This file reads a paginated Codex rollout into the records the turn
// assembler consumes. It owns line filtering and nothing about turns.

package codex

import (
	"encoding/json"
	"errors"
)

// historyKind is the kind of record the assembler receives.
type historyKind int

const (
	historyTurnStarted historyKind = iota
	historyTurnContext
	historyItem
	historyTurnComplete
	historyTurnAborted
	historyCompacted
	historyResponseItem
)

// historyRecord is one assembler input. Fields not used by a kind stay zero.
type historyRecord struct {
	kind             historyKind
	timestamp        string
	turnID           string
	model            string
	itemType         string
	item             json.RawMessage
	errorText        string
	reason           string
	compactedMessage string
	responseType     string
	response         json.RawMessage
}

// readHistory reads path from startOrdinal up to endOrdinal (exclusive; 0
// means no end) and calls fn for each record the assembler uses. Lines below
// startOrdinal, session_meta lines, lines at or after endOrdinal and types the
// assembler ignores are skipped. It returns the number of malformed lines.
func readHistory(path string, startOrdinal, endOrdinal int, fn func(historyRecord)) (int, error) {
	return readHistoryUntil(path, startOrdinal, endOrdinal, func(record historyRecord) bool {
		fn(record)
		return true
	})
}

// readHistoryUntil is readHistory with a callback that reports whether to
// continue. Returning false stops reading at that record.
func readHistoryUntil(path string, startOrdinal, endOrdinal int, fn func(historyRecord) bool) (int, error) {
	malformed := 0
	stop := errors.New("codex: history end")
	err := readRolloutLines(path, func(line []byte) error {
		envelope, err := decodeLine(line)
		if err != nil {
			malformed++
			return nil
		}
		if envelope.Ordinal < startOrdinal {
			return nil
		}
		if endOrdinal > 0 && envelope.Ordinal >= endOrdinal {
			return stop
		}

		record, ok, recordErr := historyRecordFor(envelope)
		if recordErr != nil {
			malformed++
			return nil
		}
		if ok && !fn(record) {
			return stop
		}
		return nil
	})
	if errors.Is(err, stop) {
		err = nil
	}
	return malformed, err
}

// historyRecordFor maps one envelope to a record, or reports that the line
// type is not used by the assembler.
func historyRecordFor(line rolloutLine) (historyRecord, bool, error) {
	record := historyRecord{timestamp: line.Timestamp}

	switch line.Type {
	case "session_meta":
		return historyRecord{}, false, nil

	case "turn_context":
		var payload turnContext
		if err := json.Unmarshal(line.Payload, &payload); err != nil {
			return historyRecord{}, false, err
		}
		record.kind = historyTurnContext
		record.turnID = payload.TurnID
		record.model = payload.Model
		return record, true, nil

	case "compacted":
		var payload struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(line.Payload, &payload); err != nil {
			return historyRecord{}, false, err
		}
		record.kind = historyCompacted
		record.compactedMessage = payload.Message
		return record, true, nil

	case "event_msg":
		var payload eventMsg
		if err := json.Unmarshal(line.Payload, &payload); err != nil {
			return historyRecord{}, false, err
		}
		record.turnID = payload.TurnID
		switch payload.Type {
		case "task_started":
			record.kind = historyTurnStarted
		case "task_complete":
			record.kind = historyTurnComplete
			record.errorText = payload.errorText()
		case "turn_aborted":
			record.kind = historyTurnAborted
			record.reason = payload.Reason
		case "item_completed":
			record.kind = historyItem
			record.itemType = itemType(payload.Item)
			record.item = payload.Item
		default:
			return historyRecord{}, false, nil
		}
		return record, true, nil

	case "response_item":
		var payload struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(line.Payload, &payload); err != nil {
			return historyRecord{}, false, err
		}
		switch payload.Type {
		case "custom_tool_call", "custom_tool_call_output",
			"function_call", "function_call_output", "agent_message":
			record.kind = historyResponseItem
			record.responseType = payload.Type
			record.response = line.Payload
			return record, true, nil
		default:
			return historyRecord{}, false, nil
		}

	default:
		return historyRecord{}, false, nil
	}
}
