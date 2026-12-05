// This file finds Codex project folders and lists their sessions. It owns
// the first-line cache and the signature the driver uses to skip unchanged
// sessions.

package codex

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"contrails/agent"
)

// ScannedProject represents one working directory that has Codex sessions.
type ScannedProject struct {
	// Directory is the absolute, symlink-normalised working directory.
	Directory string `json:"directory"`

	// DisplayName is the last path component of Directory.
	DisplayName string `json:"displayName"`

	// SessionCount is the number of top-level sessions in the directory.
	SessionCount int `json:"sessionCount"`

	// LastActivityAt is the newest file modification time across the
	// directory's sessions (Unix ms).
	LastActivityAt int64 `json:"lastActivityAt"`
}

// sessionInfo is one top-level thread with the fields the driver and the
// chat-file listing need.
type sessionInfo struct {
	id             string
	title          string
	createdAt      int64
	lastActivityAt int64
	signature      string
	directory      string
	path           string
}

// cachedFile is one file's first-line data, valid for one size and mtime.
type cachedFile struct {
	size    int64
	modTime time.Time
	meta    rolloutMeta
	title   string
}

// scanner finds projects and sessions under one Codex store.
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

// scannedFile is one rollout file with its stat data and cached metadata.
type scannedFile struct {
	path     string
	size     int64
	modTime  time.Time
	archived bool
	meta     rolloutMeta
	title    string
}

// threadFiles holds one thread's own files and its subagents' files.
type threadFiles struct {
	own   []scannedFile
	files []scannedFile
}

// browseProjects returns one entry per distinct cwd with top-level Codex
// sessions, sorted newest-first and then by directory.
func (s *scanner) browseProjects() ([]ScannedProject, error) {
	sessions, err := s.scan()
	if err != nil {
		return nil, err
	}

	merged := make(map[string]*ScannedProject)
	for _, session := range sessions {
		directory := normalizeDirectory(session.directory)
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

// listSessions returns workspacePath's top-level sessions, newest-first.
// Only an exact cwd match counts, never a sub-folder.
func (s *scanner) listSessions(workspacePath string) ([]sessionInfo, error) {
	sessions, err := s.scan()
	if err != nil {
		return nil, err
	}

	target := normalizeDirectory(workspacePath)
	var results []sessionInfo
	for _, session := range sessions {
		if normalizeDirectory(session.directory) == target {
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

// scan builds the current session list from both session roots.
func (s *scanner) scan() ([]sessionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	titles, err := readIndex(s.store.indexFile())
	if err != nil {
		return nil, err
	}

	groups := make(map[string]*threadFiles)
	for _, root := range []struct {
		path     string
		archived bool
	}{
		{path: s.store.sessionsDir()},
		{path: s.store.archivedDir(), archived: true},
	} {
		if err := s.walk(root.path, root.archived, groups); err != nil {
			return nil, err
		}
	}

	var sessions []sessionInfo
	for threadID, group := range groups {
		if len(group.own) == 0 {
			continue
		}
		current := currentFile(group.own)
		if current.meta.cwd == "" {
			continue
		}
		title := threadTitle(threadID, current, titles)
		activity := latestMod(group.files)
		sessions = append(sessions, sessionInfo{
			id:             threadID,
			title:          title,
			createdAt:      current.meta.createdAt,
			lastActivityAt: activity.UnixMilli(),
			signature:      fileSignature(group.files, title),
			directory:      current.meta.cwd,
			path:           current.path,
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

// walk adds rollout files under root to their thread groups.
func (s *scanner) walk(root string, archived bool, groups map[string]*threadFiles) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if _, ok := parseRolloutName(entry.Name()); !ok {
			return nil
		}
		if s.store.beforeWalkEntry != nil {
			s.store.beforeWalkEntry(path)
		}
		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		file, ok := s.loadFile(path, info, archived)
		if !ok {
			return nil
		}

		owner := file.meta.threadID
		child := false
		if file.meta.subagent {
			if file.meta.parentThreadID == "" {
				return nil
			}
			owner = file.meta.parentThreadID
			child = true
		}

		group := groups[owner]
		if group == nil {
			group = &threadFiles{}
			groups[owner] = group
		}
		group.files = append(group.files, file)
		if !child {
			group.own = append(group.own, file)
		}
		return nil
	})
}

// loadFile returns a file's data from the cache or reads its first line and
// first user message. The cache key includes size and mtime.
func (s *scanner) loadFile(path string, info fs.FileInfo, archived bool) (scannedFile, bool) {
	size := info.Size()
	modTime := info.ModTime()
	if cached, ok := s.cache[path]; ok && cached.size == size && cached.modTime.Equal(modTime) {
		return scannedFile{
			path:     path,
			size:     size,
			modTime:  modTime,
			archived: archived,
			meta:     cached.meta,
			title:    cached.title,
		}, true
	}

	s.fileReads++
	meta, err := readMeta(path)
	if err != nil {
		return scannedFile{}, false
	}
	title := ""
	if meta.historyMode == historyModePaginated {
		title = derivedFileTitle(path, meta)
	}
	s.cache[path] = cachedFile{
		size:    size,
		modTime: modTime,
		meta:    meta,
		title:   title,
	}
	return scannedFile{
		path:     path,
		size:     size,
		modTime:  modTime,
		archived: archived,
		meta:     meta,
		title:    title,
	}, true
}

// derivedFileTitle reads until the first UserMessage and derives its title.
func derivedFileTitle(path string, meta rolloutMeta) string {
	title := ""
	_, err := readHistoryUntil(path, meta.historyStartOrdinal, 0, func(record historyRecord) bool {
		if record.kind != historyItem || record.itemType != "UserMessage" {
			return true
		}
		text, _, err := userMessage(record.item)
		if err == nil {
			title = agent.DeriveTitle(text)
		}
		return false
	})
	if err != nil {
		return ""
	}
	return title
}

// threadTitle prefers the index title, then the derived title, then the
// created time. A legacy thread keeps its unsupported marker.
func threadTitle(threadID string, current scannedFile, titles map[string]string) string {
	if current.meta.historyMode == historyModeLegacy {
		return "Older Codex format, not supported yet"
	}
	if title := titles[threadID]; title != "" {
		return title
	}
	if current.title != "" {
		return current.title
	}
	return agent.FormatTimestamp(current.meta.createdAt)
}

// currentFile returns the newest live file, or the newest archived file when
// there is no live one, matching Store.Resolve.
func currentFile(own []scannedFile) scannedFile {
	var live, archived []scannedFile
	for _, file := range own {
		if file.archived {
			archived = append(archived, file)
		} else {
			live = append(live, file)
		}
	}
	if len(live) > 0 {
		return newestFile(live)
	}
	return newestFile(archived)
}

// newestFile returns the newest file, breaking ties by path like
// Store.Resolve.
func newestFile(files []scannedFile) scannedFile {
	newest := files[0]
	for _, file := range files[1:] {
		if file.modTime.After(newest.modTime) ||
			(file.modTime.Equal(newest.modTime) && file.path < newest.path) {
			newest = file
		}
	}
	return newest
}

// latestMod returns the newest modification time in files.
func latestMod(files []scannedFile) time.Time {
	var latest time.Time
	for _, file := range files {
		if file.modTime.After(latest) {
			latest = file.modTime
		}
	}
	return latest
}

// fileSignature covers every file's path, size and mtime plus the title.
func fileSignature(files []scannedFile, title string) string {
	sorted := append([]scannedFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].path < sorted[j].path
	})

	var signature strings.Builder
	for _, file := range sorted {
		fmt.Fprintf(&signature, "%s\x00%d\x00%d\x00",
			file.path, file.size, file.modTime.UnixNano())
	}
	signature.WriteString(title)
	return signature.String()
}

// normalizeDirectory resolves symlinks so two spellings of one directory
// group together. Paths that no longer exist fall back to their cleaned form.
func normalizeDirectory(directory string) string {
	if directory == "" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return filepath.Clean(directory)
	}
	return resolved
}
