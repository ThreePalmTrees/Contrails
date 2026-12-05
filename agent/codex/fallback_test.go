package codex

import (
	"reflect"
	"testing"

	"contrails/agent"
)

// responseRecord builds a response_item history record for the fallback tests.
func responseRecord(second int, responseType, raw string) historyRecord {
	return historyRecord{
		kind:         historyResponseItem,
		timestamp:    turnTime(second),
		responseType: responseType,
		response:     []byte(raw),
	}
}

func TestFallbackTracker(t *testing.T) {
	const customCall = `{"type":"custom_tool_call","id":"c1","call_id":"call-1","name":"exec","input":"tools.exec_command({cmd: \"rm -rf /tmp/x\"})","status":"completed"}`
	const rejectedList = `{"type":"custom_tool_call_output","id":"o1","call_id":"call-1","output":[` +
		`{"type":"input_text","text":"Script failed\nWall time 0.0 seconds\nOutput:\n"},` +
		`{"type":"input_text","text":"Script error:\nexec_command failed: CreateProcess { message: \"Rejected(...) rejected: rm -f style commands are not permitted...\" }"}]}`

	tests := []struct {
		name   string
		setup  []historyRecord
		record historyRecord
		want   []partDraft
	}{
		{
			name:   "rejected command found by call id",
			setup:  []historyRecord{responseRecord(0, "custom_tool_call", customCall)},
			record: responseRecord(1, "custom_tool_call_output", rejectedList),
			want: []partDraft{
				{part: agent.MessagePart{
					Type:     agent.PartToolCall,
					Tool:     "exec",
					ToolArgs: `tools.exec_command({cmd: "rm -rf /tmp/x"})`,
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "Script error:\nexec_command failed: CreateProcess { message: \"Rejected(...) rejected: rm -f style commands are not permitted...\" }",
				}},
			},
		},
		{
			name:   "rejected command with unknown call",
			record: responseRecord(0, "custom_tool_call_output", `{"type":"custom_tool_call_output","call_id":"missing","output":"Script error:\nexec_command failed: rejected"}`),
			want: []partDraft{
				{part: agent.MessagePart{
					Type: agent.PartToolCall,
					Tool: "exec",
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "Script error:\nexec_command failed: rejected",
				}},
			},
		},
		{
			name: "function call with string output",
			setup: []historyRecord{responseRecord(0, "function_call",
				`{"type":"function_call","id":"f1","call_id":"call-2","name":"exec","namespace":"tools","arguments":"{\"cmd\":\"ls\"}","status":"completed"}`)},
			record: responseRecord(1, "function_call_output",
				`{"type":"function_call_output","call_id":"call-2","output":"Script error:\nexec_command failed: rejected"}`),
			want: []partDraft{
				{part: agent.MessagePart{
					Type:     agent.PartToolCall,
					Tool:     "exec",
					ToolArgs: `{"cmd":"ls"}`,
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "Script error:\nexec_command failed: rejected",
				}},
			},
		},
		{
			name: "normal script completed output",
			setup: []historyRecord{responseRecord(0, "custom_tool_call",
				`{"type":"custom_tool_call","call_id":"call-3","name":"exec","input":"tools.exec_command({cmd: \"ls\"})"}`)},
			record: responseRecord(1, "custom_tool_call_output",
				`{"type":"custom_tool_call_output","call_id":"call-3","output":"Script completed\nWall time 0.1 seconds\nOutput:\nok"}`),
		},
		{
			name:   "rejected command without script error marker",
			record: responseRecord(0, "function_call_output", `{"type":"function_call_output","call_id":"missing","output":"exec_command failed: rejected before start"}`),
			want: []partDraft{
				{part: agent.MessagePart{
					Type: agent.PartToolCall,
					Tool: "exec",
				}},
				{part: agent.MessagePart{
					Type:    agent.PartToolResult,
					Content: "exec_command failed: rejected before start",
				}},
			},
		},
		{
			name: "final answer message",
			record: responseRecord(0, "agent_message",
				`{"type":"agent_message","id":"m1","author":"/root/probe","recipient":"/root",`+
					`"content":[{"type":"input_text","text":"Message Type: FINAL_ANSWER\nTask name: /root\nSender: /root/probe\nPayload:\nthe answer"}]}`),
			want: []partDraft{{part: agent.MessagePart{
				Type:    agent.PartText,
				Content: "Answer from /root/probe:\n\nthe answer",
			}}},
		},
		{
			name: "agent message of another type",
			record: responseRecord(0, "agent_message",
				`{"type":"agent_message","id":"m2","author":"/root/probe","content":[{"type":"input_text","text":"Message Type: PROGRESS\nPayload:\nworking"}]}`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tracker := newFallbackTracker()
			for _, record := range tt.setup {
				if got := tracker.parts(record); got != nil {
					t.Fatalf("setup record produced parts: %#v", got)
				}
			}
			got := tracker.parts(tt.record)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parts = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestTurnAssembler_PlacesRejectedCommandBetweenItems(t *testing.T) {
	const call = `{"type":"custom_tool_call","call_id":"call-1","name":"exec","input":"tools.exec_command({cmd: \"rm -rf /tmp/x\"})"}`
	const output = `{"type":"custom_tool_call_output","call_id":"call-1","output":"Script error:\nexec_command failed: rejected"}`

	asm := newTurnAssembler()
	asm.add(startedRecord(0))
	asm.add(itemRecord(1, "UserMessage", userItem("hello")))
	asm.add(itemRecord(2, "AgentMessage", agentItem("before")))
	asm.add(responseRecord(3, "custom_tool_call", call))
	asm.add(responseRecord(4, "custom_tool_call_output", output))
	asm.add(itemRecord(5, "AgentMessage", agentItem("after")))
	asm.add(completeRecord(6, ""))

	messages, _ := asm.finish()
	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	parts := messages[1].Parts
	if len(parts) != 4 {
		t.Fatalf("got %d assistant parts, want 4: %#v", len(parts), parts)
	}
	wantTypes := []agent.MessagePartType{
		agent.PartText,
		agent.PartToolCall,
		agent.PartToolResult,
		agent.PartText,
	}
	for i, want := range wantTypes {
		if parts[i].Type != want {
			t.Errorf("part %d type = %q, want %q", i, parts[i].Type, want)
		}
	}
	if parts[2].Content != "Script error:\nexec_command failed: rejected" {
		t.Errorf("tool result = %q", parts[2].Content)
	}
	if parts[3].Content != "after" {
		t.Errorf("last part = %q, want after", parts[3].Content)
	}
}
