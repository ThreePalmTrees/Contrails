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

	segments, parent, forked := p.collectHistory(path, meta, 0, make(map[string]bool), 0)
	messages, calls, err := p.assembleSegments(segments)
	if err != nil {
		return nil, err
	}
	attachSubagents(messages, calls, meta.threadID, p.childParts)

	titles, err := readIndex(p.store.indexFile())
	if err != nil {
		return nil, err
	}
	forkedFrom := ""
	if forked {
		forkedFrom = p.forkedFromTitle(meta.forkedFromID, parent, titles)
	}
	return p.buildSession(path, meta, messages, titles, forkedFrom)
}

// maxHistoryDepth caps a history_base chain against bad data.
const maxHistoryDepth = 32

// historySegment is one file's slice of the history, oldest first.
type historySegment struct {
	path       string
	meta       rolloutMeta
	endOrdinal int
	required   bool
}

// forkParent is the other-thread file a fork points at.
type forkParent struct {
	path string
	meta rolloutMeta
}

// collectHistory walks history_base back to the oldest same-thread file.
// Revert segments are returned oldest first; another thread's file is not
// added and is returned as the fork parent. A missing, unreadable, legacy or
// visited base stops the walk without failing the caller.
func (p *Parser) collectHistory(path string, meta rolloutMeta, endOrdinal int, visited map[string]bool, depth int) ([]historySegment, *forkParent, bool) {
	visited[meta.rolloutID] = true

	var segments []historySegment
	var parent *forkParent
	forked := meta.fork

	if meta.historyBase != nil && depth < maxHistoryDepth {
		if basePath, err := p.store.ResolveRollout(meta.historyBase.ThreadID); err == nil {
			if baseMeta, err := readMeta(basePath); err == nil && baseMeta.historyMode == historyModePaginated {
				if baseMeta.threadID == meta.threadID {
					if !visited[baseMeta.rolloutID] {
						baseSegments, baseParent, baseForked := p.collectHistory(
							basePath, baseMeta, meta.historyBase.EndOrdinalExclusive, visited, depth+1)
						segments = append(segments, baseSegments...)
						if baseParent != nil {
							parent = baseParent
						}
						forked = forked || baseForked
					}
				} else {
					parent = &forkParent{path: basePath, meta: baseMeta}
				}
			}
		}
	}

	segments = append(segments, historySegment{
		path:       path,
		meta:       meta,
		endOrdinal: endOrdinal,
		required:   depth == 0,
	})
	return segments, parent, forked
}

// assembleSegments feeds all segments through one assembler, oldest first. A
// base that cannot be read is skipped; the file's own lines still parse.
func (p *Parser) assembleSegments(segments []historySegment) ([]agent.ParsedMessage, []subagentCall, error) {
	assembler := newTurnAssembler()
	for _, segment := range segments {
		if _, err := readHistory(segment.path, segment.meta.historyStartOrdinal, segment.endOrdinal, assembler.add); err != nil {
			if segment.required {
				return nil, nil, err
			}
			continue
		}
	}
	messages, calls := assembler.finish()
	return messages, calls, nil
}

// forkedFromTitle finds the parent's title for a fork. It prefers the index,
// then the parent's first user message, then a generic label.
func (p *Parser) forkedFromTitle(parentID string, parent *forkParent, titles map[string]string) string {
	if parent != nil {
		parentID = parent.meta.threadID
	}
	if title := titles[parentID]; title != "" {
		return title
	}

	path := ""
	meta := rolloutMeta{}
	if parent != nil {
		path = parent.path
		meta = parent.meta
	} else if parentID != "" {
		if resolved, err := p.store.Resolve(parentID); err == nil {
			if parentMeta, err := readMeta(resolved); err == nil {
				path = resolved
				meta = parentMeta
			}
		}
	}
	if path != "" && meta.historyMode == historyModePaginated {
		segments, _, _ := p.collectHistory(path, meta, 0, make(map[string]bool), 0)
		if messages, _, err := p.assembleSegments(segments); err == nil {
			if title := agent.DeriveTitle(firstUserContent(messages)); title != "" {
				return title
			}
		}
	}
	return "another Codex session"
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
func (p *Parser) buildSession(path string, meta rolloutMeta, messages []agent.ParsedMessage, titles map[string]string, forkedFrom string) (*agent.ParsedSession, error) {
	session := &agent.ParsedSession{
		SessionID:   meta.threadID,
		CreatedAt:   agent.FormatTimestamp(meta.createdAt),
		CreatedAtMs: meta.createdAt,
		Agent:       "Codex",
		User:        "User",
		Model:       firstModel(messages),
		ForkedFrom:  forkedFrom,
		Messages:    messages,
	}

	lastLine, err := lastTimestamp(path)
	if err != nil {
		return nil, err
	}
	session.LastMessageAt = messageTimestamp(lastLine)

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
			session.LastMessageAt = messageTimestamp(lastLine)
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
