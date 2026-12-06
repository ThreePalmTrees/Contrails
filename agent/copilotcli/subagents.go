// This file buffers a subagent's events and nests the buffer under the tool
// call that started it.

package copilotcli

import (
	"encoding/json"

	"contrails/agent"
)

// subagentBuffer is the flat conversation of one subagent.
type subagentBuffer struct {
	toolCallID string
	parts      []draftPart
}

// applySubagent handles every event that links or belongs to a subagent. It
// reports whether the event was consumed here.
func (a *assembler) applySubagent(event eventEnvelope) bool {
	switch event.Type {
	case "subagent.started":
		var data subagentData
		_ = json.Unmarshal(event.Data, &data)
		a.registerSubagent(event.AgentID, data.ToolCallID)
		return true

	case "assistant.turn_start":
		if event.AgentID == "" {
			return false
		}
		var data turnStartData
		_ = json.Unmarshal(event.Data, &data)
		if a.subagents[event.AgentID] == nil && data.ParentToolCallID != "" {
			a.registerSubagent(event.AgentID, data.ParentToolCallID)
		}
		return true
	}

	if event.AgentID == "" {
		return false
	}

	buffer := a.ensureBuffer(event.AgentID)
	switch event.Type {
	case "user.message":
		var data userMessageData
		_ = json.Unmarshal(event.Data, &data)
		buffer.parts = append(buffer.parts, draftPart{
			part: agent.MessagePart{Type: agent.PartText, Content: data.Content},
		})
		return true

	case "subagent.completed", "subagent.failed":
		// A completed subagent can receive more work, so its events keep
		// buffering and finish attaches the whole buffer once.
		if event.Type == "subagent.failed" {
			var data subagentData
			_ = json.Unmarshal(event.Data, &data)
			if data.Error != "" {
				buffer.parts = append(buffer.parts, draftPart{
					part: agent.MessagePart{Type: agent.PartText, Content: data.Error},
				})
			}
		}
		return true
	}

	mapper, ok := eventMappers[event.Type]
	if !ok {
		return true
	}
	buffer.parts = addMapped(buffer.parts, mapper(event))
	return true
}

// registerSubagent links an agent id to the tool call that started it.
func (a *assembler) registerSubagent(agentID, toolCallID string) {
	if agentID == "" {
		return
	}
	buffer := a.ensureBuffer(agentID)
	if toolCallID != "" {
		buffer.toolCallID = toolCallID
		a.callAgent[toolCallID] = agentID
	}
}

// ensureBuffer returns the subagent's buffer, creating an unlinked one when
// its start was never seen.
func (a *assembler) ensureBuffer(agentID string) *subagentBuffer {
	buffer := a.subagents[agentID]
	if buffer == nil {
		buffer = &subagentBuffer{}
		a.subagents[agentID] = buffer
	}
	return buffer
}

// attach nests one subagent's parts under its call part. Nested subagents are
// attached first so their parts exist in the parent's buffer, and the visited
// set stops a cycle from recursing.
func (a *assembler) attach(agentID string) {
	if a.attached[agentID] {
		return
	}
	a.attached[agentID] = true

	buffer := a.subagents[agentID]
	if buffer == nil {
		return
	}
	for index := range buffer.parts {
		call := &buffer.parts[index]
		if call.part.Type != agent.PartToolCall || call.toolCallID == "" {
			continue
		}
		if childID := a.callAgent[call.toolCallID]; childID != "" && childID != agentID {
			a.attach(childID)
		}
	}
	if call := a.findCall(buffer.toolCallID); call != nil {
		call.part.SubParts = finalizeParts(buffer.parts)
	}
}

// findCall returns the call part with toolCallID in the main messages or in
// any subagent buffer, or nil.
func (a *assembler) findCall(toolCallID string) *draftPart {
	if toolCallID == "" {
		return nil
	}
	for _, message := range a.messages {
		for index := range message.parts {
			part := &message.parts[index]
			if part.part.Type == agent.PartToolCall && part.toolCallID == toolCallID {
				return part
			}
		}
	}
	for _, buffer := range a.subagents {
		for index := range buffer.parts {
			part := &buffer.parts[index]
			if part.part.Type == agent.PartToolCall && part.toolCallID == toolCallID {
				return part
			}
		}
	}
	return nil
}
