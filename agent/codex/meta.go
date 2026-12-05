// This file derives what a rollout file is from its first session_meta line.
// It does not follow history_base or decide revert versus fork.

package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"
)

// historyMode says how a rollout stores its history.
type historyMode int

const (
	historyModeLegacy historyMode = iota
	historyModePaginated
)

// rolloutMeta is what the first line says about a rollout file.
type rolloutMeta struct {
	threadID            string
	rolloutID           string
	cwd                 string
	createdAt           int64
	subagent            bool
	parentThreadID      string
	agentNickname       string
	agentRole           string
	agentPath           string
	historyStartOrdinal int
	fork                bool
	forkedFromID        string
	historyBase         *historyBase
	historyMode         historyMode
}

// readMeta reads path's first line and returns what it says. It returns an
// error when the first line is malformed, is not session_meta, or the file
// name is not a rollout name.
func readMeta(path string) (rolloutMeta, error) {
	line, err := firstLine(path)
	if err != nil {
		return rolloutMeta{}, err
	}
	if len(line) == 0 {
		return rolloutMeta{}, fmt.Errorf("codex: read meta %s: empty file", path)
	}

	envelope, err := decodeLine(line)
	if err != nil {
		return rolloutMeta{}, fmt.Errorf("codex: read meta %s: %w", path, err)
	}
	if envelope.Type != "session_meta" {
		return rolloutMeta{}, fmt.Errorf(
			"codex: read meta %s: first line type %q, want session_meta", path, envelope.Type)
	}

	var payload sessionMeta
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return rolloutMeta{}, fmt.Errorf("codex: read meta %s: %w", path, err)
	}

	name, ok := parseRolloutName(filepath.Base(path))
	if !ok {
		return rolloutMeta{}, fmt.Errorf("codex: read meta %s: not a rollout file name", path)
	}

	createdAt, err := time.Parse(time.RFC3339Nano, payload.Timestamp)
	if err != nil {
		return rolloutMeta{}, fmt.Errorf("codex: read meta %s: parse timestamp: %w", path, err)
	}

	cwd := payload.Cwd
	if resolved, resolveErr := filepath.EvalSymlinks(cwd); resolveErr == nil {
		cwd = resolved
	}

	subagent := sourceIsSubagent(payload.Source)
	return rolloutMeta{
		threadID:            payload.ID,
		rolloutID:           name.rolloutID,
		cwd:                 cwd,
		createdAt:           createdAt.UnixMilli(),
		subagent:            subagent,
		parentThreadID:      payload.ParentThreadID,
		agentNickname:       payload.AgentNickname,
		agentRole:           payload.AgentRole,
		agentPath:           payload.AgentPath,
		historyStartOrdinal: payload.SubagentHistoryStartOrdinal,
		fork:                !subagent && payload.ForkedFromID != "",
		forkedFromID:        payload.ForkedFromID,
		historyBase:         payload.HistoryBase,
		historyMode:         historyModeOf(payload.HistoryMode),
	}, nil
}

// sourceIsSubagent reports whether source is an object with a subagent key.
// A string source such as "exec" is not a subagent.
func sourceIsSubagent(source json.RawMessage) bool {
	source = bytes.TrimSpace(source)
	if len(source) == 0 || source[0] != '{' {
		return false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(source, &fields); err != nil {
		return false
	}
	_, ok := fields["subagent"]
	return ok
}

// historyModeOf maps the wire value to paginated or legacy. An absent or
// unrecognised value means legacy.
func historyModeOf(mode string) historyMode {
	if mode == "paginated" {
		return historyModePaginated
	}
	return historyModeLegacy
}
