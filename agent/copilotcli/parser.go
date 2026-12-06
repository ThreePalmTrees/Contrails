// This file turns one Copilot CLI session folder into the agent-agnostic
// session shape. It owns the session header and nothing about event mapping.

package copilotcli

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"contrails/agent"
)

// Parser reads Copilot CLI sessions. The string given to ParseFile is a
// session folder id.
type Parser struct {
	store Store
}

// NewParser returns a Parser that resolves sessions through store.
func NewParser(store Store) *Parser {
	return &Parser{store: store}
}

// Parser implements agent.SessionParser.
var _ agent.SessionParser = (*Parser)(nil)

// ParseFile resolves sessionID to its folder and parses it.
func (p *Parser) ParseFile(sessionID string) (*agent.ParsedSession, error) {
	session, err := p.parsePath(p.store.sessionDir(sessionID))
	if err != nil {
		return nil, fmt.Errorf("copilotcli: parse %s: %w", sessionID, err)
	}
	return session, nil
}

// parsePath parses one session folder. Tests call it directly. A folder
// without events.jsonl has no content and returns an empty session.
func (p *Parser) parsePath(dir string) (*agent.ParsedSession, error) {
	folderID := filepath.Base(dir)
	path := filepath.Join(dir, eventsFileName)

	meta, err := ReadMeta(path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptySession(folderID), nil
	}
	if err != nil {
		return nil, err
	}
	title, err := ReadTitle(path)
	if err != nil {
		return nil, err
	}

	var (
		events   []eventEnvelope
		lastSeen string
	)
	if _, err := readEvents(path, func(event eventEnvelope) bool {
		events = append(events, event)
		if event.Timestamp != "" {
			lastSeen = event.Timestamp
		}
		return true
	}); err != nil {
		return nil, err
	}

	sessionID := meta.ID
	if sessionID == "" {
		sessionID = folderID
	}
	messages := assembleEvents(events)
	return &agent.ParsedSession{
		SessionID:     sessionID,
		Title:         title,
		CreatedAt:     agent.FormatTimestamp(meta.StartedAt),
		CreatedAtMs:   meta.StartedAt,
		LastMessageAt: agent.FormatTimestamp(parseStartTime(lastSeen)),
		Model:         firstAssistantModel(messages),
		Agent:         "Copilot CLI",
		User:          "User",
		Messages:      messages,
	}, nil
}

// emptySession is a session folder with no event log.
func emptySession(sessionID string) *agent.ParsedSession {
	return &agent.ParsedSession{
		SessionID: sessionID,
		Agent:     "Copilot CLI",
		User:      "User",
	}
}

// firstAssistantModel returns the first assistant message's model.
func firstAssistantModel(messages []agent.ParsedMessage) string {
	for _, message := range messages {
		if message.Role == "assistant" {
			return message.Model
		}
	}
	return ""
}
