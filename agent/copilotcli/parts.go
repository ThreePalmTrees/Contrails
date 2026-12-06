// This file maps one Copilot CLI event type to the message parts it adds.

package copilotcli

import (
	"bytes"
	"encoding/json"
	"strings"

	"contrails/agent"
)

// draftPart is one MessagePart plus the call it belongs to, if any. The
// assembler uses the link to place tool results after their calls and to drop
// duplicate thinking.
type draftPart struct {
	part        agent.MessagePart
	toolCallID  string
	apiCallID   string
	fromMessage bool
}

// mapped is what one event contributes to the conversation.
type mapped struct {
	parts    []draftPart
	model    string
	canceled bool
	// callID names the tool call a start opens or a complete fills in.
	callID string
	// complete places parts directly after the call named by callID.
	complete bool
}

// eventMapper turns one event into parts and flags.
type eventMapper func(event eventEnvelope) mapped

// eventMappers maps an event type to its mapper. A new event type is one
// function and one entry here; a type with no entry adds nothing.
var eventMappers = map[string]eventMapper{
	"assistant.message":           mapAssistantMessage,
	"assistant.reasoning":         mapAssistantReasoning,
	"tool.execution_start":        mapToolStart,
	"tool.execution_complete":     mapToolComplete,
	"abort":                       mapAbort,
	"session.error":               mapSessionError,
	"session.compaction_complete": mapCompaction,
}

// mapAssistantMessage renders the reply text and, when it is not superseded
// by an assistant.reasoning event, the thinking of one message line.
func mapAssistantMessage(event eventEnvelope) mapped {
	var data assistantMessageData
	_ = json.Unmarshal(event.Data, &data)

	var parts []draftPart
	if thinking := messageThinking(data); thinking != "" {
		parts = append(parts, draftPart{
			part:        agent.MessagePart{Type: agent.PartThinking, Content: thinking},
			apiCallID:   data.APICallID,
			fromMessage: true,
		})
	}
	if strings.TrimSpace(data.Content) != "" {
		parts = append(parts, draftPart{
			part: agent.MessagePart{Type: agent.PartText, Content: data.Content},
		})
	}
	return mapped{parts: parts, model: data.Model}
}

// messageThinking prefers the message's reasoning text, then the summaries of
// its reasoning blocks.
func messageThinking(data assistantMessageData) string {
	if strings.TrimSpace(data.ReasoningText) != "" {
		return data.ReasoningText
	}
	if data.ReasoningBlocks == nil {
		return ""
	}
	var summaries []string
	for _, block := range data.ReasoningBlocks.Blocks {
		for _, summary := range block.Summary {
			if text := strings.TrimSpace(summary.Text); text != "" {
				summaries = append(summaries, text)
			}
		}
	}
	return strings.Join(summaries, "\n")
}

// mapAssistantReasoning renders the full thinking of one model call.
func mapAssistantReasoning(event eventEnvelope) mapped {
	var data assistantReasoningData
	_ = json.Unmarshal(event.Data, &data)
	if strings.TrimSpace(data.Content) == "" {
		return mapped{}
	}
	return mapped{parts: []draftPart{{
		part:      agent.MessagePart{Type: agent.PartThinking, Content: data.Content},
		apiCallID: data.APICallID,
	}}}
}

// mapToolStart opens a tool call part.
func mapToolStart(event eventEnvelope) mapped {
	var data toolStartData
	_ = json.Unmarshal(event.Data, &data)

	part := agent.MessagePart{
		Type:     agent.PartToolCall,
		Tool:     data.ToolName,
		Title:    data.ToolTitle,
		ToolArgs: toolArguments(data.Arguments),
	}
	if strings.EqualFold(data.ToolName, "bash") {
		if command := commandArgument(data.Arguments); command != "" {
			part.ToolDetail = &agent.ToolDetail{Kind: "terminal", Command: command}
		}
	}
	return mapped{
		parts:  []draftPart{{part: part, toolCallID: data.ToolCallID}},
		callID: data.ToolCallID,
	}
}

// mapToolComplete renders one tool result and the files the call changed.
func mapToolComplete(event eventEnvelope) mapped {
	var data toolCompleteData
	_ = json.Unmarshal(event.Data, &data)

	content := data.Result.DetailedContent
	if content == "" {
		content = data.Result.Content
	}
	if !data.Success && data.Error.Message != "" {
		content = data.Error.Message
	}

	var parts []draftPart
	if content != "" {
		parts = append(parts, draftPart{
			part:       agent.MessagePart{Type: agent.PartToolResult, Content: content},
			toolCallID: data.ToolCallID,
		})
	}
	for _, edit := range data.FileEdits {
		if edit.Path == "" {
			continue
		}
		parts = append(parts, draftPart{
			part: agent.MessagePart{
				Type:     agent.PartFileEdit,
				FilePath: edit.Path,
				IsEdit:   edit.Kind != "create",
			},
			toolCallID: data.ToolCallID,
		})
	}
	return mapped{parts: parts, callID: data.ToolCallID, complete: true}
}

// mapAbort marks the open message canceled.
func mapAbort(_ eventEnvelope) mapped {
	return mapped{canceled: true}
}

// mapSessionError appends the session's error text.
func mapSessionError(event eventEnvelope) mapped {
	var data sessionErrorData
	_ = json.Unmarshal(event.Data, &data)
	if strings.TrimSpace(data.Message) == "" {
		return mapped{}
	}
	return mapped{parts: []draftPart{{
		part: agent.MessagePart{Type: agent.PartText, Content: data.Message},
	}}}
}

// mapCompaction adds the summary of a successful compaction.
func mapCompaction(event eventEnvelope) mapped {
	var data compactionData
	_ = json.Unmarshal(event.Data, &data)
	if !data.Success || strings.TrimSpace(data.SummaryContent) == "" {
		return mapped{}
	}
	return mapped{parts: []draftPart{{
		part: agent.MessagePart{Type: agent.PartCompaction, Content: data.SummaryContent},
	}}}
}

// summaryKeys are the argument fields that best describe a tool call, most
// specific first.
var summaryKeys = []string{
	"command", "pattern", "query", "url",
	"path", "file_path", "filePath",
	"description", "name", "id",
}

// maxSummaryRunes caps the one-line argument summary.
const maxSummaryRunes = 120

// toolArguments returns the short readable form of a tool's arguments. A
// string argument (apply_patch) is shown as it is; for an object the first
// non-empty summary field is shown, otherwise its compact JSON. Any other
// shape is shown as compact JSON.
func toolArguments(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return shorten(text)
	}
	fields := objectFields(raw)
	if fields != nil {
		for _, key := range summaryKeys {
			if value := shorten(fields.string(key)); value != "" {
				return value
			}
		}
	}
	return shorten(compactJSON(raw))
}

// commandArgument returns the command of a bash call.
func commandArgument(raw json.RawMessage) string {
	return objectFields(raw).string("command")
}

// compactJSON returns raw with insignificant whitespace removed.
func compactJSON(raw json.RawMessage) string {
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, raw); err != nil {
		return ""
	}
	return buffer.String()
}

// shorten collapses to one line and caps the summary at maxSummaryRunes.
func shorten(value string) string {
	value = oneLine(value)
	if runes := []rune(value); len(runes) > maxSummaryRunes {
		value = string(runes[:maxSummaryRunes]) + "…"
	}
	return value
}

// oneLine joins whitespace-separated fields with single spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
