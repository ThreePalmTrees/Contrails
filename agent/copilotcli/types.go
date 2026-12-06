// This file defines the Copilot CLI event envelope and the data of the event
// types Contrails reads. It decodes each field on its own, so one field in an
// unexpected shape stays empty and the rest of the event survives.

package copilotcli

import (
	"bytes"
	"encoding/json"
)

// eventEnvelope is one line of events.jsonl.
type eventEnvelope struct {
	Type      string
	Data      json.RawMessage
	ID        string
	ParentID  string
	Timestamp string
	AgentID   string
}

// UnmarshalJSON decodes the envelope field by field.
func (e *eventEnvelope) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	e.Type = fields.string("type")
	e.Data = fields.json("data")
	e.ID = fields.string("id")
	e.ParentID = fields.string("parentId")
	e.Timestamp = fields.string("timestamp")
	e.AgentID = fields.string("agentId")
	return nil
}

// fields is one JSON object whose values keep their raw shape.
type fields map[string]json.RawMessage

// objectFields parses raw as a JSON object. A missing, empty or non-object
// value returns nil, whose getters all return zero values.
func objectFields(raw json.RawMessage) fields {
	if len(raw) == 0 {
		return nil
	}
	var parsed fields
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	return parsed
}

// string returns the field as a string, or "" when it is absent or another
// shape.
func (f fields) string(key string) string {
	var value string
	_ = json.Unmarshal(f[key], &value)
	return value
}

// integer returns the field as an int, or 0 when it is absent or another
// shape.
func (f fields) integer(key string) int {
	var value int
	_ = json.Unmarshal(f[key], &value)
	return value
}

// boolean returns the field as a bool, or false when it is absent or another
// shape.
func (f fields) boolean(key string) bool {
	var value bool
	_ = json.Unmarshal(f[key], &value)
	return value
}

// object returns the field as an object, or nil when it is absent or another
// shape.
func (f fields) object(key string) fields {
	return objectFields(f[key])
}

// json returns the field's raw value. JSON null counts as absent.
func (f fields) json(key string) json.RawMessage {
	value := f[key]
	if len(value) == 0 || bytes.Equal(value, []byte("null")) {
		return nil
	}
	return append(json.RawMessage(nil), value...)
}

// objects parses the field as an array of objects. A non-array, or elements
// that are not objects, are left out.
func (f fields) objects(key string) []fields {
	var items []json.RawMessage
	if err := json.Unmarshal(f[key], &items); err != nil {
		return nil
	}
	parsed := make([]fields, 0, len(items))
	for _, item := range items {
		if object := objectFields(item); object != nil {
			parsed = append(parsed, object)
		}
	}
	return parsed
}

// startEventData is the session.start payload.
type startEventData struct {
	SessionID      string
	StartTime      string
	CopilotVersion string
	Version        int
	Context        startContext
}

// startContext is the working directory and git context of a session start.
type startContext struct {
	Cwd     string
	GitRoot string
	Branch  string
}

// UnmarshalJSON decodes the payload field by field.
func (d *startEventData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.SessionID = fields.string("sessionId")
	d.StartTime = fields.string("startTime")
	d.CopilotVersion = fields.string("copilotVersion")
	d.Version = fields.integer("version")
	context := fields.object("context")
	d.Context = startContext{
		Cwd:     context.string("cwd"),
		GitRoot: context.string("gitRoot"),
		Branch:  context.string("branch"),
	}
	return nil
}

// userMessageData is the user.message payload.
type userMessageData struct {
	Content string
	Source  string
}

// UnmarshalJSON decodes the payload field by field.
func (d *userMessageData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.Content = fields.string("content")
	d.Source = fields.string("source")
	return nil
}

// assistantMessageData is the assistant.message payload.
type assistantMessageData struct {
	MessageID       string
	Content         string
	Model           string
	APICallID       string
	ReasoningText   string
	ToolRequests    []toolRequest
	ReasoningBlocks *reasoningBlocks
	ChunkIndex      int
	ChunkCount      int
}

// UnmarshalJSON decodes the payload field by field. A tool request or a
// reasoning block in an unexpected shape is left out on its own.
func (d *assistantMessageData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.MessageID = fields.string("messageId")
	d.Content = fields.string("content")
	d.Model = fields.string("model")
	d.APICallID = fields.string("apiCallId")
	d.ReasoningText = fields.string("reasoningText")
	d.ToolRequests = decodeToolRequests(fields["toolRequests"])
	d.ReasoningBlocks = decodeReasoningBlocks(fields["reasoningBlocks"])
	d.ChunkIndex = fields.integer("chunkIndex")
	d.ChunkCount = fields.integer("chunkCount")
	return nil
}

// toolRequest is one entry of an assistant message's toolRequests.
type toolRequest struct {
	ToolCallID string
	Name       string
	Arguments  json.RawMessage
	ToolTitle  string
}

// decodeToolRequests parses the toolRequests array.
func decodeToolRequests(raw json.RawMessage) []toolRequest {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil
	}
	requests := make([]toolRequest, 0, len(items))
	for _, item := range items {
		fields := objectFields(item)
		if fields == nil {
			continue
		}
		requests = append(requests, toolRequest{
			ToolCallID: fields.string("toolCallId"),
			Name:       fields.string("name"),
			Arguments:  fields.json("arguments"),
			ToolTitle:  fields.string("toolTitle"),
		})
	}
	return requests
}

// reasoningBlocks is the assistant message's provider-tagged reasoning object.
type reasoningBlocks struct {
	Provider string
	Blocks   []reasoningBlock
}

// reasoningBlock is one provider-native reasoning block.
type reasoningBlock struct {
	Type             string
	ID               string
	Content          string
	EncryptedContent string
	Summary          []reasoningSummary
}

// reasoningSummary is one line of a reasoning block's summary.
type reasoningSummary struct {
	Type string
	Text string
}

// decodeReasoningBlocks parses the reasoningBlocks object. It returns nil
// when the value is absent or another shape.
func decodeReasoningBlocks(raw json.RawMessage) *reasoningBlocks {
	fields := objectFields(raw)
	if fields == nil {
		return nil
	}
	blocks := &reasoningBlocks{Provider: fields.string("provider")}
	for _, item := range fields.objects("blocks") {
		block := reasoningBlock{
			Type:             item.string("type"),
			ID:               item.string("id"),
			Content:          item.string("content"),
			EncryptedContent: item.string("encrypted_content"),
		}
		for _, summary := range item.objects("summary") {
			block.Summary = append(block.Summary, reasoningSummary{
				Type: summary.string("type"),
				Text: summary.string("text"),
			})
		}
		blocks.Blocks = append(blocks.Blocks, block)
	}
	return blocks
}

// assistantReasoningData is the assistant.reasoning payload.
type assistantReasoningData struct {
	Content   string
	APICallID string
}

// UnmarshalJSON decodes the payload field by field.
func (d *assistantReasoningData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.Content = fields.string("content")
	d.APICallID = fields.string("apiCallId")
	return nil
}

// toolStartData is the tool.execution_start payload.
type toolStartData struct {
	ToolCallID string
	ToolName   string
	ToolTitle  string
	Arguments  json.RawMessage
}

// UnmarshalJSON decodes the payload field by field.
func (d *toolStartData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.ToolCallID = fields.string("toolCallId")
	d.ToolName = fields.string("toolName")
	d.ToolTitle = fields.string("toolTitle")
	d.Arguments = fields.json("arguments")
	return nil
}

// toolCompleteData is the tool.execution_complete payload.
type toolCompleteData struct {
	ToolCallID string
	Success    bool
	Result     toolResult
	Error      toolError
	FileEdits  []fileEdit
}

// toolResult is the tool result of a completed call.
type toolResult struct {
	Content         string
	DetailedContent string
}

// fileEdit is one file a completed tool changed.
type fileEdit struct {
	Path string
	Kind string
}

// toolError is a tool failure. The CLI writes an object with a message; a
// bare string is also accepted. Any other shape leaves the message empty.
type toolError struct {
	Message string
}

// UnmarshalJSON accepts an object or a string.
func (e *toolError) UnmarshalJSON(raw []byte) error {
	var message string
	if err := json.Unmarshal(raw, &message); err == nil {
		e.Message = message
		return nil
	}
	e.Message = objectFields(raw).string("message")
	return nil
}

// UnmarshalJSON decodes the payload field by field.
func (d *toolCompleteData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.ToolCallID = fields.string("toolCallId")
	d.Success = fields.boolean("success")
	result := fields.object("result")
	d.Result.Content = result.string("content")
	d.Result.DetailedContent = result.string("detailedContent")
	_ = json.Unmarshal(fields["error"], &d.Error)
	for _, edit := range fields.objects("fileEdits") {
		d.FileEdits = append(d.FileEdits, fileEdit{
			Path: edit.string("path"),
			Kind: edit.string("kind"),
		})
	}
	return nil
}

// subagentData is the payload shared by subagent.started, subagent.completed
// and subagent.failed.
type subagentData struct {
	ToolCallID       string
	AgentName        string
	AgentDisplayName string
	Error            string
}

// UnmarshalJSON decodes the payload field by field.
func (d *subagentData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.ToolCallID = fields.string("toolCallId")
	d.AgentName = fields.string("agentName")
	d.AgentDisplayName = fields.string("agentDisplayName")
	d.Error = fields.string("error")
	return nil
}

// abortData is the abort payload.
type abortData struct {
	Reason string
}

// UnmarshalJSON decodes the payload field by field.
func (d *abortData) UnmarshalJSON(raw []byte) error {
	d.Reason = objectFields(raw).string("reason")
	return nil
}

// sessionErrorData is the session.error payload.
type sessionErrorData struct {
	Message string
}

// UnmarshalJSON decodes the payload field by field.
func (d *sessionErrorData) UnmarshalJSON(raw []byte) error {
	d.Message = objectFields(raw).string("message")
	return nil
}

// turnStartData is the assistant.turn_start payload.
type turnStartData struct {
	ParentToolCallID string
}

// UnmarshalJSON decodes the payload field by field.
func (d *turnStartData) UnmarshalJSON(raw []byte) error {
	d.ParentToolCallID = objectFields(raw).string("parentToolCallId")
	return nil
}

// compactionData is the session.compaction_complete payload.
type compactionData struct {
	Success        bool
	SummaryContent string
}

// UnmarshalJSON decodes the payload field by field.
func (d *compactionData) UnmarshalJSON(raw []byte) error {
	fields := objectFields(raw)
	d.Success = fields.boolean("success")
	d.SummaryContent = fields.string("summaryContent")
	return nil
}
