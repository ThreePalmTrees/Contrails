package codex

import (
	"encoding/json"
	"testing"
)

func TestDecodeLine(t *testing.T) {
	raw := []byte(`{"timestamp":"2026-12-05T14:33:56.123Z","ordinal":7,"type":"response_item","payload":{"a":1}}`)

	line, err := decodeLine(raw)
	if err != nil {
		t.Fatalf("decodeLine: %v", err)
	}
	if line.Timestamp != "2026-12-05T14:33:56.123Z" {
		t.Errorf("Timestamp = %q", line.Timestamp)
	}
	if line.Ordinal != 7 {
		t.Errorf("Ordinal = %d, want 7", line.Ordinal)
	}
	if line.Type != "response_item" {
		t.Errorf("Type = %q, want response_item", line.Type)
	}
	if got, want := string(line.Payload), `{"a":1}`; got != want {
		t.Errorf("Payload = %s, want %s", got, want)
	}
}

func TestDecodeLine_Malformed(t *testing.T) {
	if _, err := decodeLine([]byte(`{"type":`)); err == nil {
		t.Fatal("decodeLine accepted a malformed line")
	}
}

func TestDecodeLine_UnknownFieldsIgnored(t *testing.T) {
	raw := []byte(`{"timestamp":"2026-12-05T14:33:56.123Z","ordinal":1,"type":"event_msg","future":true,"payload":{"type":"task_started"}}`)

	line, err := decodeLine(raw)
	if err != nil {
		t.Fatalf("decodeLine: %v", err)
	}
	if line.Type != "event_msg" {
		t.Errorf("Type = %q, want event_msg", line.Type)
	}
}

func TestItemType(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "command execution",
			raw:  `{"type":"CommandExecution","command":["bash","-lc","ls"]}`,
			want: "CommandExecution",
		},
		{
			name: "agent message",
			raw:  `{"type":"AgentMessage","message":"hello"}`,
			want: "AgentMessage",
		},
		{
			name: "empty type",
			raw:  `{"type":""}`,
		},
		{
			name: "missing type",
			raw:  `{"item":"x"}`,
		},
		{
			name: "not json",
			raw:  `{not json}`,
		},
		{
			name: "null",
			raw:  `null`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := itemType([]byte(tt.raw)); got != tt.want {
				t.Errorf("itemType(%s) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestEventMsgFields(t *testing.T) {
	raw := `{"type":"task_complete","turn_id":"turn-1","error":{"message":"boom"},"last_agent_message":"done","item":{"type":"AgentMessage"}}`

	line, err := decodeLine([]byte(`{"type":"event_msg","payload":` + raw + `}`))
	if err != nil {
		t.Fatalf("decodeLine: %v", err)
	}
	var event eventMsg
	if err := json.Unmarshal(line.Payload, &event); err != nil {
		t.Fatalf("decode event_msg: %v", err)
	}
	if event.Type != "task_complete" {
		t.Errorf("Type = %q, want task_complete", event.Type)
	}
	if event.TurnID != "turn-1" {
		t.Errorf("TurnID = %q, want turn-1", event.TurnID)
	}
	if got := event.errorText(); got != "boom" {
		t.Errorf("errorText() = %q, want boom", got)
	}
	if got := (eventMsg{Error: json.RawMessage(`"plain"`)}).errorText(); got != "plain" {
		t.Errorf("errorText() for a string = %q, want plain", got)
	}
	if got := (eventMsg{}).errorText(); got != "" {
		t.Errorf("errorText() without an error = %q, want empty", got)
	}
	if event.LastAgentMessage != "done" {
		t.Errorf("LastAgentMessage = %q, want done", event.LastAgentMessage)
	}
	if got := itemType(event.Item); got != "AgentMessage" {
		t.Errorf("item type = %q, want AgentMessage", got)
	}
}
