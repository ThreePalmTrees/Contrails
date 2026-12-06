// Package copilotcli reads GitHub Copilot CLI session logs.
//
// This file owns where the CLI keeps session folders and files.
package copilotcli

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	sessionStateSubdir = "session-state"
	eventsFileName     = "events.jsonl"
	workspaceFileName  = "workspace.yaml"
)

// Store resolves Copilot CLI session files beneath one Copilot home folder.
type Store struct {
	root string
}

// DefaultStore resolves the Copilot home folder: $COPILOT_HOME when set and
// non-empty, otherwise <home>/.copilot. It is the only place in this package
// that reads the environment or the home folder.
func DefaultStore() (Store, error) {
	if root := os.Getenv("COPILOT_HOME"); root != "" {
		return NewStore(root), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Store{}, fmt.Errorf("copilotcli: resolve home directory: %w", err)
	}
	return NewStore(filepath.Join(home, ".copilot")), nil
}

// NewStore returns a Store rooted at root.
func NewStore(root string) Store {
	return Store{root: root}
}

// sessionsDir returns the folder holding one folder per session.
func (s Store) sessionsDir() string {
	return filepath.Join(s.root, sessionStateSubdir)
}

// sessionDir returns the folder holding one session's files.
func (s Store) sessionDir(sessionID string) string {
	return filepath.Join(s.sessionsDir(), sessionID)
}

// eventsFile returns the event log of one session.
func (s Store) eventsFile(sessionID string) string {
	return filepath.Join(s.sessionDir(sessionID), eventsFileName)
}

// workspaceFile returns the workspace metadata of one session.
func (s Store) workspaceFile(sessionID string) string {
	return filepath.Join(s.sessionDir(sessionID), workspaceFileName)
}
