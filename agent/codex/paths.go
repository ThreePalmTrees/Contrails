// Package codex reads OpenAI Codex CLI session rollouts.
//
// This file owns where Codex keeps session files and how a rollout file name
// is parsed.
package codex

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrNotFound reports that no rollout file matched the requested id.
	ErrNotFound = errors.New("codex: rollout file not found")

	// ErrCompressedRollout reports a .jsonl.zst file. zstd support is not
	// wired in yet; this sentinel is what the later reader will replace.
	ErrCompressedRollout = errors.New("codex: compressed rollouts are not supported yet")
)

const (
	sessionsSubdir         = "sessions"
	archivedSessionsSubdir = "archived_sessions"
	sessionIndexFile       = "session_index.jsonl"

	rolloutPrefix    = "rollout-"
	rolloutSuffix    = ".jsonl"
	compressedSuffix = ".zst"
	rolloutTime      = "2006-01-02T15-04-05"
)

// Store resolves Codex session files beneath one Codex home folder.
type Store struct {
	root string
	// beforeWalkEntry is a test seam, called before an entry's Info during a
	// directory walk. Production leaves it nil.
	beforeWalkEntry func(path string)
}

// DefaultStore resolves the Codex home folder: $CODEX_HOME when set and
// non-empty, otherwise <home>/.codex. It is the only place in this package
// that reads the environment or the home folder.
func DefaultStore() (Store, error) {
	if root := os.Getenv("CODEX_HOME"); root != "" {
		return NewStore(root), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, fmt.Errorf("codex: resolve home directory: %w", err)
	}
	return NewStore(filepath.Join(home, ".codex")), nil
}

// NewStore returns a Store rooted at root.
func NewStore(root string) Store {
	return Store{root: root}
}

// sessionsDir returns the folder holding live session day folders.
func (s Store) sessionsDir() string {
	return filepath.Join(s.root, sessionsSubdir)
}

// archivedDir returns the flat folder holding archived sessions.
func (s Store) archivedDir() string {
	return filepath.Join(s.root, archivedSessionsSubdir)
}

// indexFile returns the path of the user-given title index.
func (s Store) indexFile() string {
	return filepath.Join(s.root, sessionIndexFile)
}

// rolloutName holds the ids and compression flag encoded in a rollout file
// name.
type rolloutName struct {
	threadID   string
	rolloutID  string
	compressed bool
}

// parseRolloutName parses a rollout file name in either id form, with or
// without the .zst suffix. It reports false for every other name.
func parseRolloutName(name string) (rolloutName, bool) {
	compressed := false
	if strings.HasSuffix(name, compressedSuffix) {
		compressed = true
		name = strings.TrimSuffix(name, compressedSuffix)
	}
	if !strings.HasPrefix(name, rolloutPrefix) || !strings.HasSuffix(name, rolloutSuffix) {
		return rolloutName{}, false
	}

	core := strings.TrimSuffix(strings.TrimPrefix(name, rolloutPrefix), rolloutSuffix)
	if len(core) < len(rolloutTime)+1 || core[len(rolloutTime)] != '-' {
		return rolloutName{}, false
	}
	if _, err := time.Parse(rolloutTime, core[:len(rolloutTime)]); err != nil {
		return rolloutName{}, false
	}

	ids := core[len(rolloutTime)+1:]
	threadID, rolloutID, reverted := strings.Cut(ids, "_")
	if !reverted {
		rolloutID = threadID
	}
	if _, err := uuid.Parse(threadID); err != nil {
		return rolloutName{}, false
	}
	if _, err := uuid.Parse(rolloutID); err != nil {
		return rolloutName{}, false
	}
	return rolloutName{
		threadID:   threadID,
		rolloutID:  rolloutID,
		compressed: compressed,
	}, true
}

// Resolve returns the newest rollout file for a thread id. Live sessions are
// searched first, then archived sessions. A missing session folder is not an
// error; when nothing matches, the error wraps ErrNotFound.
func (s Store) Resolve(threadID string) (string, error) {
	path, err := s.resolve(threadID, func(name rolloutName) bool {
		return name.threadID == threadID
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

// ResolveRollout returns the rollout file whose rollout id matches. When
// nothing matches, the error wraps ErrNotFound.
func (s Store) ResolveRollout(rolloutID string) (string, error) {
	path, err := s.resolve(rolloutID, func(name rolloutName) bool {
		return name.rolloutID == rolloutID
	})
	if err != nil {
		return "", err
	}
	return path, nil
}

// resolve finds the newest file matching match, looking in the live session
// folder before the archived folder.
func (s Store) resolve(id string, match func(rolloutName) bool) (string, error) {
	for _, dir := range []string{s.sessionsDir(), s.archivedDir()} {
		path, err := s.newestRollout(dir, match)
		if err != nil {
			return "", err
		}
		if path != "" {
			return path, nil
		}
	}
	return "", fmt.Errorf("codex: resolve %s: %w", id, ErrNotFound)
}

// newestRollout returns the newest matching rollout file under dir. A missing
// dir returns "" and no error, and an entry that vanishes during the walk is
// skipped.
func (s Store) newestRollout(dir string, match func(rolloutName) bool) (string, error) {
	var newest string
	var newestMod time.Time
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name, ok := parseRolloutName(entry.Name())
		if !ok || !match(name) {
			return nil
		}
		if s.beforeWalkEntry != nil {
			s.beforeWalkEntry(path)
		}
		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		mod := info.ModTime()
		if newest == "" || mod.After(newestMod) || (mod.Equal(newestMod) && path < newest) {
			newest = path
			newestMod = mod
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("codex: scan %s: %w", dir, err)
	}
	return newest, nil
}
