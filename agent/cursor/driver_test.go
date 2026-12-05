package cursor

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// testLogger is a no-op agent.Logger for tests.
type testLogger struct{}

func (testLogger) Info(string)    {}
func (testLogger) Warning(string) {}
func (testLogger) Error(string)   {}

// changeRecorder records database-change notifications.
type changeRecorder struct {
	changes chan struct{}
}

func newChangeRecorder() *changeRecorder {
	return &changeRecorder{changes: make(chan struct{}, 1)}
}

func (r *changeRecorder) OnCursorDatabaseChanged() {
	select {
	case r.changes <- struct{}{}:
	default:
	}
}

// TestWatcherStaysActiveUntilLastDeactivation registers one workspace twice,
// as two projects sharing a workspace do, and checks the watcher survives the
// first deactivation and stops on the second.
func TestWatcherStaysActiveUntilLastDeactivation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("APPDATA", filepath.Join(root, "appdata"))

	// Cursor's global state database lives beside workspaceStorage; create it
	// so the watcher has a real directory to add.
	if err := os.MkdirAll(globalStorageDir(), 0o755); err != nil {
		t.Fatalf("creating globalStorage dir: %v", err)
	}

	workspacePath := filepath.Join(root, "workspace")
	storageDir, err := workspaceStorageDir()
	if err != nil {
		t.Fatalf("workspaceStorageDir: %v", err)
	}
	workspaceDir := filepath.Join(storageDir, "workspace-hash")
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		t.Fatalf("creating workspace storage entry: %v", err)
	}
	workspaceJSON := `{"folder":"file://` + workspacePath + `"}`
	if err := os.WriteFile(filepath.Join(workspaceDir, "workspace.json"), []byte(workspaceJSON), 0o644); err != nil {
		t.Fatalf("writing workspace.json: %v", err)
	}
	dbFile := filepath.Join(workspaceDir, "state.vscdb")
	if err := os.WriteFile(dbFile, nil, 0o644); err != nil {
		t.Fatalf("creating state.vscdb: %v", err)
	}

	recorder := newChangeRecorder()
	driver := NewDriver(recorder, testLogger{})

	if err := driver.Activate("", workspacePath, ""); err != nil {
		t.Fatalf("first Activate: %v", err)
	}
	defer driver.Deactivate(workspacePath, "")
	if err := driver.Activate("", workspacePath, ""); err != nil {
		t.Fatalf("second Activate: %v", err)
	}
	// The deferred Deactivate covers the second registration; the explicit
	// one below covers the first.

	writeAndExpectChange(t, dbFile, recorder.changes)

	driver.Deactivate(workspacePath, "")
	writeAndExpectChange(t, dbFile, recorder.changes)

	driver.Deactivate(workspacePath, "")
	writeAndExpectNoChange(t, dbFile, recorder.changes)
}

// writeAndExpectChange writes to the watched database and waits for the
// debounced change notification.
func writeAndExpectChange(t *testing.T, dbFile string, changes <-chan struct{}) {
	t.Helper()
	writeDB(t, dbFile)
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("change handler did not fire after writing to state.vscdb")
	}
}

// writeAndExpectNoChange writes to the watched database and checks no change
// notification arrives within the debounce window.
func writeAndExpectNoChange(t *testing.T, dbFile string, changes <-chan struct{}) {
	t.Helper()
	writeDB(t, dbFile)
	select {
	case <-changes:
		t.Fatal("change handler fired after the last deactivation")
	case <-time.After(3 * time.Second):
	}
}

func writeDB(t *testing.T, dbFile string) {
	t.Helper()
	if err := os.WriteFile(dbFile, []byte("write"), 0o644); err != nil {
		t.Fatalf("writing state.vscdb: %v", err)
	}
}
