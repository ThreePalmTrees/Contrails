// This file finds Copilot CLI project folders and lists their sessions. It
// owns the first-line cache and the signature the driver uses to skip
// unchanged sessions.

package copilotcli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"contrails/agent"
)

// ScannedProject represents one working directory that has Copilot CLI
// sessions.
type ScannedProject struct {
	// Directory is the absolute, symlink-normalised working directory.
	Directory string `json:"directory"`

	// DisplayName is the last path component of Directory.
	DisplayName string `json:"displayName"`

	// SessionCount is the number of sessions in the directory.
	SessionCount int `json:"sessionCount"`

	// LastActivityAt is the newest event-log modification time across the
	// directory's sessions (Unix ms).
	LastActivityAt int64 `json:"lastActivityAt"`
}

// sessionInfo is one session folder with the fields the driver needs.
type sessionInfo struct {
	id             string
	title          string
	createdAt      int64
	lastActivityAt int64
	signature      string
	directory      string
	path           string
}

// cachedFile is one event log's first-line data, valid for one size and
// mtime.
type cachedFile struct {
	size    int64
	modTime time.Time
	meta    SessionMeta
	title   string
}

// scanner finds projects and sessions under one Copilot CLI store.
type scanner struct {
	store Store

	mu        sync.Mutex
	cache     map[string]cachedFile
	fileReads int
}

// newScanner returns a scanner with an empty cache for store.
func newScanner(store Store) *scanner {
	return &scanner{store: store, cache: make(map[string]cachedFile)}
}

// browseProjects returns one entry per distinct cwd with sessions, sorted
// newest-first and then by directory.
func (s *scanner) browseProjects() ([]ScannedProject, error) {
	sessions, err := s.scan()
	if err != nil {
		return nil, err
	}

	merged := make(map[string]*ScannedProject)
	for _, session := range sessions {
		directory := agent.NormalizeDirectory(session.directory)
		if directory == "" {
			continue
		}
		if existing, ok := merged[directory]; ok {
			existing.SessionCount++
			if session.lastActivityAt > existing.LastActivityAt {
				existing.LastActivityAt = session.lastActivityAt
			}
			continue
		}
		merged[directory] = &ScannedProject{
			Directory:      directory,
			DisplayName:    filepath.Base(directory),
			SessionCount:   1,
			LastActivityAt: session.lastActivityAt,
		}
	}

	results := make([]ScannedProject, 0, len(merged))
	for _, project := range merged {
		results = append(results, *project)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].LastActivityAt != results[j].LastActivityAt {
			return results[i].LastActivityAt > results[j].LastActivityAt
		}
		return results[i].Directory < results[j].Directory
	})
	return results, nil
}

// listSessions returns workspacePath's sessions, newest-first. Only an exact
// cwd match counts, never a sub-folder.
func (s *scanner) listSessions(workspacePath string) ([]sessionInfo, error) {
	sessions, err := s.scan()
	if err != nil {
		return nil, err
	}

	target := agent.NormalizeDirectory(workspacePath)
	var results []sessionInfo
	for _, session := range sessions {
		if agent.NormalizeDirectory(session.directory) == target {
			results = append(results, session)
		}
	}
	return results, nil
}

// sessionSummaries returns the agent.SessionSummary view of listSessions.
func (s *scanner) sessionSummaries(workspacePath string) ([]agent.SessionSummary, error) {
	sessions, err := s.listSessions(workspacePath)
	if err != nil {
		return nil, err
	}

	var summaries []agent.SessionSummary
	for _, session := range sessions {
		summaries = append(summaries, agent.SessionSummary{
			ID:             session.id,
			Title:          session.title,
			CreatedAt:      session.createdAt,
			LastActivityAt: session.lastActivityAt,
		})
	}
	return summaries, nil
}

// scan builds the current session list from the store. A folder without
// events.jsonl has no content and is skipped.
func (s *scanner) scan() ([]sessionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.store.sessionsDir())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("copilotcli: scan %s: %w", s.store.sessionsDir(), err)
	}

	var sessions []sessionInfo
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		events := s.store.eventsFile(id)
		info, err := os.Stat(events)
		if err != nil || info.IsDir() {
			continue
		}
		meta, title, ok := s.loadSession(events, info)
		if !ok {
			continue
		}
		sessions = append(sessions, sessionInfo{
			id:             id,
			title:          title,
			createdAt:      meta.StartedAt,
			lastActivityAt: info.ModTime().UnixMilli(),
			signature:      s.sessionSignature(id, events, info),
			directory:      meta.Directory,
			path:           s.store.sessionDir(id),
		})
	}

	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].lastActivityAt != sessions[j].lastActivityAt {
			return sessions[i].lastActivityAt > sessions[j].lastActivityAt
		}
		return sessions[i].id < sessions[j].id
	})
	return sessions, nil
}

// loadSession returns a session's first-line data from the cache, or reads it
// and caches it. The cache key includes size and mtime.
func (s *scanner) loadSession(path string, info fs.FileInfo) (SessionMeta, string, bool) {
	size := info.Size()
	modTime := info.ModTime()
	if cached, ok := s.cache[path]; ok && cached.size == size && cached.modTime.Equal(modTime) {
		return cached.meta, cached.title, true
	}

	s.fileReads++
	meta, err := ReadMeta(path)
	if err != nil {
		return SessionMeta{}, "", false
	}
	title, err := ReadTitle(path)
	if err != nil {
		return SessionMeta{}, "", false
	}
	s.cache[path] = cachedFile{size: size, modTime: modTime, meta: meta, title: title}
	return meta, title, true
}

// sessionSignature covers the event log and the workspace file, so a rename
// or a rewritten log both refresh the session.
func (s *scanner) sessionSignature(id, events string, info fs.FileInfo) string {
	entries := []string{signatureEntry(events, info.Size(), info.ModTime())}
	workspacePath := s.store.workspaceFile(id)
	if workspace, err := os.Stat(workspacePath); err == nil {
		entries = append(entries, signatureEntry(workspacePath, workspace.Size(), workspace.ModTime()))
	}
	sort.Strings(entries)
	return strings.Join(entries, "\n")
}
