// This file pins where the Copilot CLI store keeps its folder and files.

package copilotcli

import (
	"path/filepath"
	"testing"
)

func TestDefaultStoreUsesCopilotHome(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COPILOT_HOME", root)

	store, err := DefaultStore()
	if err != nil {
		t.Fatalf("DefaultStore: %v", err)
	}
	sessions := filepath.Join(root, sessionStateSubdir)
	if got := store.sessionsDir(); got != sessions {
		t.Errorf("sessionsDir = %q, want %q", got, sessions)
	}
	if got, want := store.eventsFile("session-1"), filepath.Join(sessions, "session-1", eventsFileName); got != want {
		t.Errorf("eventsFile = %q, want %q", got, want)
	}
	if got, want := store.workspaceFile("session-1"), filepath.Join(sessions, "session-1", workspaceFileName); got != want {
		t.Errorf("workspaceFile = %q, want %q", got, want)
	}
}

func TestDefaultStoreFallsBackToHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COPILOT_HOME", "")
	t.Setenv("HOME", home)

	store, err := DefaultStore()
	if err != nil {
		t.Fatalf("DefaultStore: %v", err)
	}
	if got, want := store.sessionsDir(), filepath.Join(home, ".copilot", sessionStateSubdir); got != want {
		t.Errorf("sessionsDir = %q, want %q", got, want)
	}
}

func TestNewStoreUsesRoot(t *testing.T) {
	root := filepath.Join("some", "root")
	store := NewStore(root)
	if got, want := store.eventsFile("id"), filepath.Join(root, sessionStateSubdir, "id", eventsFileName); got != want {
		t.Errorf("eventsFile = %q, want %q", got, want)
	}
}
