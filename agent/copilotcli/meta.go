// This file reads a session's id, directory and start time from its first
// event, and its title from the first typed user message.

package copilotcli

import (
	"encoding/json"
	"fmt"
	"time"

	"contrails/agent"
)

// SessionMeta is what a scanner needs to list one session.
type SessionMeta struct {
	ID        string
	Directory string
	StartedAt int64
}

// ReadMeta reads the session.start event from the first line of path. The
// directory is symlink-normalised. A file whose first line is not a
// session.start event returns an error.
func ReadMeta(path string) (SessionMeta, error) {
	line, err := firstLine(path)
	if err != nil {
		return SessionMeta{}, err
	}
	var event eventEnvelope
	if len(line) > 0 {
		_ = json.Unmarshal(line, &event)
	}
	if event.Type != "session.start" {
		return SessionMeta{}, fmt.Errorf("copilotcli: %s: no session.start event", path)
	}

	var data startEventData
	_ = json.Unmarshal(event.Data, &data)
	return SessionMeta{
		ID:        data.SessionID,
		Directory: agent.NormalizeDirectory(data.Context.Cwd),
		StartedAt: parseStartTime(data.StartTime),
	}, nil
}

// ReadTitle returns the title of the session in path: the first user.message
// that no subagent wrote and that a user typed, or the session's start time
// when there is none.
func ReadTitle(path string) (string, error) {
	meta, err := ReadMeta(path)
	if err != nil {
		return "", err
	}

	title := ""
	_, err = readEvents(path, func(event eventEnvelope) bool {
		if event.Type != "user.message" || event.AgentID != "" {
			return true
		}
		var data userMessageData
		_ = json.Unmarshal(event.Data, &data)
		if data.Source != "" && data.Source != "user" {
			return true
		}
		title = agent.DeriveTitle(data.Content)
		return title == ""
	})
	if err != nil {
		return "", err
	}
	if title == "" {
		return agent.FormatTimestamp(meta.StartedAt), nil
	}
	return title, nil
}

// parseStartTime converts the ISO 8601 start time to Unix milliseconds. A
// missing or malformed time returns 0.
func parseStartTime(value string) int64 {
	if value == "" {
		return 0
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0
	}
	return parsed.UnixMilli()
}
