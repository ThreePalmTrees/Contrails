// This file nests a parsed child thread's parts into its subagent call part.
// It stays one level deep, as the writer renders it.

package codex

import (
	"strings"

	"contrails/agent"
)

// attachSubagents sets each call part's SubParts to the child's flattened
// parts. A child that is missing, cannot be parsed, is empty or is the parent
// itself is skipped.
func attachSubagents(messages []agent.ParsedMessage, calls []subagentCall, parentThreadID string, parse func(threadID string) ([]agent.MessagePart, error)) {
	for _, call := range calls {
		if call.childID == "" || call.childID == parentThreadID {
			continue
		}
		if call.messageIndex < 0 || call.messageIndex >= len(messages) {
			continue
		}
		parts := messages[call.messageIndex].Parts
		if call.partIndex < 0 || call.partIndex >= len(parts) {
			continue
		}
		if len(parts[call.partIndex].SubParts) != 0 {
			continue
		}

		subParts, err := parse(call.childID)
		if err != nil || len(subParts) == 0 {
			continue
		}
		messages[call.messageIndex].Parts[call.partIndex].SubParts = subParts
	}
}

// flattenMessages turns a child's messages into the flat part list the
// writer renders: each user message as text, then each assistant message's
// parts.
func flattenMessages(messages []agent.ParsedMessage) []agent.MessagePart {
	var parts []agent.MessagePart
	for _, message := range messages {
		switch message.Role {
		case "user":
			if strings.TrimSpace(message.Content) == "" {
				continue
			}
			parts = append(parts, agent.MessagePart{
				Type:    agent.PartText,
				Content: message.Content,
			})
		case "assistant":
			parts = append(parts, message.Parts...)
		}
	}
	return parts
}
