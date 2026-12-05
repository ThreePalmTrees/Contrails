package codex

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// historyLine builds one rollout line for the history tests.
func historyLine(ordinal int, typ, payload string) string {
	return fmt.Sprintf(
		`{"timestamp":"2026-12-05T14:33:56.123Z","ordinal":%d,"type":%q,"payload":%s}`,
		ordinal, typ, payload)
}

// writeHistoryFile writes rollout lines under t.TempDir.
func writeHistoryFile(t *testing.T, lines ...string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "rollout-2026-12-05T14-33-56-"+threadA+".jsonl")
	writeTestFile(t, path, strings.Join(lines, "\n")+"\n", time.Time{})
	return path
}

func TestReadHistory_Records(t *testing.T) {
	const userItem = `{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"hello"}]}`
	path := writeHistoryFile(t,
		historyLine(0, "session_meta", `{"id":"`+threadA+`"}`),
		historyLine(1, "event_msg", `{"type":"task_started","turn_id":"turn-1"}`),
		historyLine(2, "turn_context", `{"model":"gpt-5","turn_id":"turn-1"}`),
		historyLine(3, "event_msg", `{"type":"item_completed","turn_id":"turn-1","item":`+userItem+`}`),
		historyLine(4, "event_msg", `{"type":"task_complete","turn_id":"turn-1","error":{"message":"boom"}}`),
		historyLine(5, "event_msg", `{"type":"turn_aborted","turn_id":"turn-1","reason":"interrupted"}`),
		historyLine(6, "compacted", `{"message":"summary text"}`),
	)

	var got []historyRecord
	malformed, err := readHistory(path, 0, 0, func(record historyRecord) {
		got = append(got, record)
	})
	if err != nil {
		t.Fatalf("readHistory: %v", err)
	}
	if malformed != 0 {
		t.Errorf("malformed = %d, want 0", malformed)
	}

	const timestamp = "2026-12-05T14:33:56.123Z"
	want := []historyRecord{
		{kind: historyTurnStarted, timestamp: timestamp, turnID: "turn-1"},
		{kind: historyTurnContext, timestamp: timestamp, turnID: "turn-1", model: "gpt-5"},
		{kind: historyItem, timestamp: timestamp, turnID: "turn-1", itemType: "UserMessage", item: json.RawMessage(userItem)},
		{kind: historyTurnComplete, timestamp: timestamp, turnID: "turn-1", errorText: "boom"},
		{kind: historyTurnAborted, timestamp: timestamp, turnID: "turn-1", reason: "interrupted"},
		{kind: historyCompacted, timestamp: timestamp, compactedMessage: "summary text"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("records = %#v, want %#v", got, want)
	}
}

func TestReadHistory_StartOrdinalSkipsReplayedMeta(t *testing.T) {
	path := writeHistoryFile(t,
		historyLine(0, "session_meta", `{"id":"`+threadA+`"}`),
		historyLine(1, "session_meta", `{"id":"`+threadA+`","replayed":true}`),
		historyLine(2, "event_msg", `{"type":"task_started","turn_id":"turn-1"}`),
		historyLine(3, "event_msg", `{"type":"item_completed","turn_id":"turn-1","item":{"type":"AgentMessage","content":[{"type":"Text","text":"own"}]}}`),
		historyLine(4, "event_msg", `{"type":"task_complete","turn_id":"turn-1"}`),
	)

	var kinds []historyKind
	malformed, err := readHistory(path, 2, 0, func(record historyRecord) {
		kinds = append(kinds, record.kind)
	})
	if err != nil {
		t.Fatalf("readHistory: %v", err)
	}
	if malformed != 0 {
		t.Errorf("malformed = %d, want 0", malformed)
	}
	want := []historyKind{historyTurnStarted, historyItem, historyTurnComplete}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("kinds = %v, want %v", kinds, want)
	}
}

func TestReadHistory_EndOrdinal(t *testing.T) {
	path := writeHistoryFile(t,
		historyLine(0, "event_msg", `{"type":"task_started","turn_id":"turn-1"}`),
		historyLine(1, "event_msg", `{"type":"item_completed","turn_id":"turn-1","item":{"type":"AgentMessage","content":[{"type":"Text","text":"one"}]}}`),
		historyLine(2, "event_msg", `{"type":"item_completed","turn_id":"turn-1","item":{"type":"AgentMessage","content":[{"type":"Text","text":"two"}]}}`),
		historyLine(3, "event_msg", `{"type":"task_complete","turn_id":"turn-1"}`),
	)

	var kinds []historyKind
	malformed, err := readHistory(path, 0, 3, func(record historyRecord) {
		kinds = append(kinds, record.kind)
	})
	if err != nil {
		t.Fatalf("readHistory: %v", err)
	}
	if malformed != 0 {
		t.Errorf("malformed = %d, want 0", malformed)
	}
	want := []historyKind{historyTurnStarted, historyItem, historyItem}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("kinds = %v, want %v", kinds, want)
	}
}

func TestReadHistory_CountsMalformed(t *testing.T) {
	path := writeHistoryFile(t,
		historyLine(0, "event_msg", `{"type":"task_started","turn_id":"turn-1"}`),
		`{not json}`,
		historyLine(1, "event_msg", `{"type":"item_completed","turn_id":"turn-1","item":{"type":"AgentMessage","content":[{"type":"Text","text":"ok"}]}}`),
	)

	var kinds []historyKind
	malformed, err := readHistory(path, 0, 0, func(record historyRecord) {
		kinds = append(kinds, record.kind)
	})
	if err != nil {
		t.Fatalf("readHistory: %v", err)
	}
	if malformed != 1 {
		t.Errorf("malformed = %d, want 1", malformed)
	}
	want := []historyKind{historyTurnStarted, historyItem}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("kinds = %v, want %v", kinds, want)
	}
}

func TestReadHistory_IgnoresUnusedTypes(t *testing.T) {
	path := writeHistoryFile(t,
		historyLine(0, "session_meta", `{"id":"`+threadA+`"}`),
		historyLine(1, "response_item", `{"type":"message"}`),
		historyLine(2, "event_msg", `{"type":"token_count"}`),
		historyLine(3, "world_state", `{}`),
		historyLine(4, "event_msg", `{"type":"thread_settings_applied"}`),
		historyLine(5, "future_type", `{}`),
	)

	var records []historyRecord
	malformed, err := readHistory(path, 0, 0, func(record historyRecord) {
		records = append(records, record)
	})
	if err != nil {
		t.Fatalf("readHistory: %v", err)
	}
	if malformed != 0 {
		t.Errorf("malformed = %d, want 0", malformed)
	}
	if len(records) != 0 {
		t.Errorf("records = %#v, want none", records)
	}
}
