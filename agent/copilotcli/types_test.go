// This file pins how the event types survive fields of an unexpected shape.

package copilotcli

import (
	"encoding/json"
	"testing"
)

func TestEventEnvelopeKeepsEventWhenAFieldChangesShape(t *testing.T) {
	line := `{"type":"user.message","agentId":42,"data":{"content":"hello"},"id":"e1","parentId":null,"timestamp":"2026-01-05T09:30:00.000Z"}`
	var event eventEnvelope
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if event.Type != "user.message" {
		t.Errorf("Type = %q, want user.message", event.Type)
	}
	if event.AgentID != "" {
		t.Errorf("AgentID = %q, want empty for a number", event.AgentID)
	}
	if event.ID != "e1" || event.Timestamp != "2026-01-05T09:30:00.000Z" {
		t.Errorf("event = %#v, want id and timestamp kept", event)
	}
	if len(event.Data) == 0 {
		t.Errorf("Data is empty, want the payload kept")
	}
}

func TestAssistantMessageLeavesBadFieldsEmpty(t *testing.T) {
	line := `{
		"messageId": "msg-1",
		"content": "kept",
		"model": "test-model",
		"reasoningBlocks": "unexpected",
		"chunkIndex": "not a number",
		"toolRequests": [
			{"toolCallId": "call-1", "name": "tool", "arguments": {"path": "/Users/user/x"}, "toolTitle": "Tool"},
			"not an object",
			{"toolCallId": 7, "name": "second"}
		]
	}`
	var data assistantMessageData
	if err := json.Unmarshal([]byte(line), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if data.Content != "kept" || data.Model != "test-model" || data.MessageID != "msg-1" {
		t.Errorf("data = %#v, want the good fields kept", data)
	}
	if data.ReasoningBlocks != nil {
		t.Errorf("ReasoningBlocks = %#v, want nil for a string", data.ReasoningBlocks)
	}
	if data.ChunkIndex != 0 {
		t.Errorf("ChunkIndex = %d, want 0 for a string", data.ChunkIndex)
	}
	if len(data.ToolRequests) != 2 {
		t.Fatalf("ToolRequests = %#v, want the two objects", data.ToolRequests)
	}
	if data.ToolRequests[0].ToolCallID != "call-1" || data.ToolRequests[0].Arguments == nil {
		t.Errorf("first request = %#v, want id and arguments kept", data.ToolRequests[0])
	}
	if data.ToolRequests[1].ToolCallID != "" || data.ToolRequests[1].Name != "second" {
		t.Errorf("second request = %#v, want the rest kept around the bad id", data.ToolRequests[1])
	}
}

func TestAssistantMessageDecodesReasoningBlocks(t *testing.T) {
	line := `{
		"reasoningBlocks": {
			"provider": "anthropic",
			"blocks": [{
				"type": "thinking",
				"id": "block-1",
				"content": "visible thinking",
				"encrypted_content": "opaque",
				"summary": [{"type": "summary_text", "text": "short thought"}]
			}]
		}
	}`
	var data assistantMessageData
	if err := json.Unmarshal([]byte(line), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	blocks := data.ReasoningBlocks
	if blocks == nil || blocks.Provider != "anthropic" || len(blocks.Blocks) != 1 {
		t.Fatalf("ReasoningBlocks = %#v, want one anthropic block", blocks)
	}
	block := blocks.Blocks[0]
	if block.Type != "thinking" || block.Content != "visible thinking" || block.EncryptedContent != "opaque" {
		t.Errorf("block = %#v, want its fields decoded", block)
	}
	if len(block.Summary) != 1 || block.Summary[0].Text != "short thought" {
		t.Errorf("Summary = %#v, want one summary line", block.Summary)
	}
}

func TestToolCompleteErrorAcceptsStringsAndObjects(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{name: "string", line: `{"error":"string failure"}`, want: "string failure"},
		{name: "object", line: `{"error":{"message":"object failure","code":"code-1"}}`, want: "object failure"},
		{name: "number", line: `{"error":7}`, want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var data toolCompleteData
			if err := json.Unmarshal([]byte(test.line), &data); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if data.Error.Message != test.want {
				t.Errorf("Error.Message = %q, want %q", data.Error.Message, test.want)
			}
		})
	}
}

func TestToolCompleteDecodesSuccessAndResult(t *testing.T) {
	var data toolCompleteData
	if err := json.Unmarshal([]byte(`{"toolCallId":"call-1","success":false,"result":{"content":"partial output"}}`), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if data.ToolCallID != "call-1" || data.Success || data.Result.Content != "partial output" {
		t.Errorf("data = %#v, want the call id, failure and content", data)
	}
}

func TestToolStartKeepsOpaqueArguments(t *testing.T) {
	var data toolStartData
	if err := json.Unmarshal([]byte(`{"toolCallId":"call-1","toolName":"shell","arguments":"not-an-object"}`), &data); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if data.ToolName != "shell" || string(data.Arguments) != `"not-an-object"` {
		t.Errorf("data = %#v, want the string arguments kept as they are", data)
	}
}
