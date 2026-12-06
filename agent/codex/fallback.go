// This file recovers what Codex's item_completed stream misses: a command
// rejected before it ran, and a subagent's plain-text answer.

package codex

import (
	"encoding/json"
	"strings"

	"contrails/agent"
)

// toolCall is one remembered response_item tool call.
type toolCall struct {
	name string
	args string
}

// fallbackTracker remembers tool calls by call id and turns response_item
// records into the parts the assembler places.
type fallbackTracker struct {
	calls map[string]toolCall
}

// newFallbackTracker returns a tracker with no remembered calls.
func newFallbackTracker() *fallbackTracker {
	return &fallbackTracker{calls: make(map[string]toolCall)}
}

// parts records a tool call or returns the parts a fallback rule finds.
func (t *fallbackTracker) parts(record historyRecord) []partDraft {
	switch record.responseType {
	case "custom_tool_call", "function_call":
		var call responseToolCall
		if err := json.Unmarshal(record.response, &call); err != nil {
			return nil
		}
		args := call.Input
		if record.responseType == "function_call" {
			args = call.Arguments
		}
		t.calls[call.CallID] = toolCall{name: call.Name, args: args}
		return nil

	case "custom_tool_call_output", "function_call_output":
		var output responseToolOutput
		if err := json.Unmarshal(record.response, &output); err != nil {
			return nil
		}
		call, known := t.calls[output.CallID]
		return rejectedCommand(call, known, responseOutputText(output.Output))

	case "agent_message":
		var message responseAgentMessage
		if err := json.Unmarshal(record.response, &message); err != nil {
			return nil
		}
		return subagentAnswer(message)
	}
	return nil
}

// responseToolCall is a custom_tool_call or function_call payload.
type responseToolCall struct {
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Input     string `json:"input"`
	Arguments string `json:"arguments"`
}

// responseToolOutput is a custom_tool_call_output or function_call_output
// payload. Output is a string or a list of input_text entries.
type responseToolOutput struct {
	CallID string          `json:"call_id"`
	Output json.RawMessage `json:"output"`
}

// responseOutputText reads an output string, or joins the texts of an output
// list.
func responseOutputText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var entries []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &entries) != nil {
		return ""
	}
	var texts []string
	for _, entry := range entries {
		texts = append(texts, entry.Text)
	}
	return strings.Join(texts, "\n")
}

// rejectedCommand shows a process that was never created. Any other output
// stays hidden because its command already appears as an item.
func rejectedCommand(call toolCall, known bool, output string) []partDraft {
	if !strings.Contains(output, "exec_command failed") {
		return nil
	}

	name := "exec"
	args := ""
	if known {
		name = call.name
		args = call.args
	}

	result := output
	if index := strings.Index(output, "Script error:"); index >= 0 {
		result = output[index:]
	}
	return []partDraft{
		{part: agent.MessagePart{
			Type:     agent.PartToolCall,
			Tool:     name,
			ToolArgs: agent.Shorten(args),
		}},
		{part: agent.MessagePart{
			Type:    agent.PartToolResult,
			Content: capOutput(result),
		}},
	}
}

// responseAgentMessage is an agent_message response payload.
type responseAgentMessage struct {
	Author  string `json:"author"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
}

// subagentAnswer turns a FINAL_ANSWER message into text. Other message types
// stay hidden.
func subagentAnswer(message responseAgentMessage) []partDraft {
	if len(message.Content) == 0 {
		return nil
	}
	text := message.Content[0].Text
	if !strings.HasPrefix(text, "Message Type: FINAL_ANSWER") {
		return nil
	}

	const marker = "Payload:\n"
	index := strings.Index(text, marker)
	if index < 0 {
		return nil
	}
	answer := text[index+len(marker):]
	return []partDraft{{part: agent.MessagePart{
		Type:    agent.PartText,
		Content: "Answer from " + message.Author + ":\n\n" + answer,
	}}}
}
