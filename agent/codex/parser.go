// This file turns one Codex thread id into the agent-agnostic session shape.
// It owns the session header and delegates lines, items and turns below it.

package codex

import (
	"errors"
	"fmt"
	"path/filepath"

	"contrails/agent"
)

// Parser reads Codex sessions. The string given to ParseFile is a thread id.
type Parser struct {
	store Store
}

// NewParser returns a Parser that resolves threads through store.
func NewParser(store Store) *Parser {
	return &Parser{store: store}
}

// Parser implements agent.SessionParser.
var _ agent.SessionParser = (*Parser)(nil)

// ParseFile resolves threadID to its rollout file and parses it.
func (p *Parser) ParseFile(threadID string) (*agent.ParsedSession, error) {
	path, err := p.store.Resolve(threadID)
	if err != nil {
		return nil, fmt.Errorf("codex: parse %s: %w", threadID, err)
	}
	return p.parsePath(path)
}

// parsePath parses one rollout file. Tests call it directly.
func (p *Parser) parsePath(path string) (*agent.ParsedSession, error) {
	threadID := ""
	if name, ok := parseRolloutName(filepath.Base(path)); ok {
		threadID = name.threadID
	}

	session, err := p.parsePathSession(path, threadID)
	if err != nil {
		return nil, fmt.Errorf("codex: parse %s: %w", threadID, err)
	}
	return session, nil
}

// parsePathSession handles a supported, legacy or compressed file.
func (p *Parser) parsePathSession(path, threadID string) (*agent.ParsedSession, error) {
	meta, err := readMeta(path)
	if errors.Is(err, ErrCompressedRollout) {
		return unsupportedSession(threadID, 0, "",
			"Compressed Codex session, not supported yet",
			"Compressed Codex session, not supported yet"), nil
	}
	if err != nil {
		return nil, err
	}
	if meta.historyMode == historyModeLegacy {
		return unsupportedSession(meta.threadID, meta.createdAt, path,
			"Older Codex format, not supported yet",
			"Older Codex format, not supported yet"), nil
	}

	messages, calls, err := p.parseMessages(path, meta)
	if err != nil {
		return nil, err
	}
	attachSubagents(messages, calls, meta.threadID, p.childParts)
	return p.buildSession(path, meta, messages)
}

// parseMessages reads one file's history and assembles its messages without
// nesting subagents.
func (p *Parser) parseMessages(path string, meta rolloutMeta) ([]agent.ParsedMessage, []subagentCall, error) {
	assembler := newTurnAssembler()
	if _, err := readHistory(path, meta.historyStartOrdinal, 0, assembler.add); err != nil {
		return nil, nil, err
	}
	messages, calls := assembler.finish()
	return messages, calls, nil
}

// childParts resolves and parses one subagent without nesting its children.
func (p *Parser) childParts(threadID string) ([]agent.MessagePart, error) {
	path, err := p.store.Resolve(threadID)
	if err != nil {
		return nil, err
	}
	meta, err := readMeta(path)
	if err != nil {
		return nil, err
	}
	if meta.historyMode == historyModeLegacy {
		return nil, fmt.Errorf("codex: child %s uses the legacy format", threadID)
	}
	messages, _, err := p.parseMessages(path, meta)
	if err != nil {
		return nil, err
	}
	return flattenMessages(messages), nil
}

// buildSession fills the session header from the meta, the index and the
// messages.
func (p *Parser) buildSession(path string, meta rolloutMeta, messages []agent.ParsedMessage) (*agent.ParsedSession, error) {
	session := &agent.ParsedSession{
		SessionID:   meta.threadID,
		CreatedAt:   agent.FormatTimestamp(meta.createdAt),
		CreatedAtMs: meta.createdAt,
		Agent:       "Codex",
		User:        "User",
		Model:       firstModel(messages),
		Messages:    messages,
	}

	lastLine, err := lastTimestamp(path)
	if err != nil {
		return nil, err
	}
	session.LastMessageAt = agent.FormatISO8601Timestamp(lastLine)

	titles, err := readIndex(p.store.indexFile())
	if err != nil {
		return nil, err
	}
	session.Title = titles[meta.threadID]
	if session.Title == "" {
		session.Title = agent.DeriveTitle(firstUserContent(messages))
	}
	if session.Title == "" {
		session.Title = "Codex session"
	}
	return session, nil
}

// unsupportedSession returns a one-message session for a format not parsed
// yet, so the thread still gets a contrail.
func unsupportedSession(threadID string, createdAtMs int64, path, title, note string) *agent.ParsedSession {
	session := &agent.ParsedSession{
		SessionID:   threadID,
		Title:       title,
		CreatedAtMs: createdAtMs,
		Agent:       "Codex",
		User:        "User",
	}
	if createdAtMs > 0 {
		session.CreatedAt = agent.FormatTimestamp(createdAtMs)
	}
	if path != "" {
		if lastLine, err := lastTimestamp(path); err == nil {
			session.LastMessageAt = agent.FormatISO8601Timestamp(lastLine)
		}
	}

	timestamp := session.CreatedAt
	if timestamp == "" {
		timestamp = "unknown"
	}
	session.Messages = []agent.ParsedMessage{{
		Timestamp: timestamp,
		Role:      "assistant",
		Parts:     []agent.MessagePart{{Type: agent.PartText, Content: note}},
	}}
	return session
}

// firstModel returns the first assistant message's model.
func firstModel(messages []agent.ParsedMessage) string {
	for _, message := range messages {
		if message.Role == "assistant" {
			return message.Model
		}
	}
	return ""
}

// firstUserContent returns the first user message's text.
func firstUserContent(messages []agent.ParsedMessage) string {
	for _, message := range messages {
		if message.Role == "user" {
			return message.Content
		}
	}
	return ""
}
