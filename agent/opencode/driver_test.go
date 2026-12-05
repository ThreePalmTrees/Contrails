package opencode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"contrails/agent"

	"github.com/fsnotify/fsnotify"
)

// testLogger is a no-op agent.Logger for tests.
type testLogger struct{}

func (testLogger) Info(string)    {}
func (testLogger) Warning(string) {}
func (testLogger) Error(string)   {}

// noopChangeHandler satisfies ChangeHandler without doing anything.
type noopChangeHandler struct{}

func (noopChangeHandler) OnSourceChanged(string) {}

// changeRecorder records database-change notifications.
type changeRecorder struct {
	changes chan struct{}
	sources chan string
}

func newChangeRecorder() *changeRecorder {
	return &changeRecorder{
		changes: make(chan struct{}, 1),
		sources: make(chan string, 8),
	}
}

func (r *changeRecorder) OnSourceChanged(source string) {
	select {
	case r.changes <- struct{}{}:
	default:
	}
	select {
	case r.sources <- source:
	default:
	}
}

// recordingLogger keeps warnings so tests can assert what was logged.
type recordingLogger struct {
	warnings []string
}

func (l *recordingLogger) Info(string)        {}
func (l *recordingLogger) Warning(msg string) { l.warnings = append(l.warnings, msg) }
func (l *recordingLogger) Error(string)       {}

func (l *recordingLogger) hasWarning(substring string) bool {
	for _, warning := range l.warnings {
		if strings.Contains(warning, substring) {
			return true
		}
	}
	return false
}

// TestWatcherStaysActiveUntilLastDeactivation registers one workspace twice,
// as two projects sharing a workspace do, and checks the watcher survives the
// first deactivation and stops on the second.
func TestWatcherStaysActiveUntilLastDeactivation(t *testing.T) {
	root := t.TempDir()
	dataHome := filepath.Join(root, "data")
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("OPENCODE_DB", "opencode.db")

	dataDirPath, err := dataDir()
	if err != nil {
		t.Fatalf("dataDir: %v", err)
	}
	if err := os.MkdirAll(dataDirPath, 0o755); err != nil {
		t.Fatalf("creating data directory: %v", err)
	}
	dbFile := filepath.Join(dataDirPath, "opencode.db")
	if err := os.WriteFile(dbFile, nil, 0o644); err != nil {
		t.Fatalf("creating opencode.db: %v", err)
	}

	recorder := newChangeRecorder()
	driver := NewDriver(recorder, testLogger{})

	workspacePath := filepath.Join(root, "workspace")
	if err := driver.Activate("", workspacePath, ""); err != nil {
		t.Fatalf("first Activate: %v", err)
	}
	defer driver.Deactivate(workspacePath, "")
	if err := driver.Activate("", workspacePath, ""); err != nil {
		t.Fatalf("second Activate: %v", err)
	}
	// The deferred Deactivate covers the second registration; the explicit
	// ones below cover the first.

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
		t.Fatal("change handler did not fire after writing to opencode.db")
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
		t.Fatalf("writing opencode.db: %v", err)
	}
}

// expectSource checks that the change notification carried the OpenCode
// source type.
func expectSource(t *testing.T, sources <-chan string) {
	t.Helper()
	select {
	case got := <-sources:
		if got != sourceType {
			t.Fatalf("OnSourceChanged source = %q, want %q", got, sourceType)
		}
	case <-time.After(time.Second):
		t.Fatal("change notification did not carry a source")
	}
}

// writeAndExpectNoChangeTo writes path and checks no notification arrives.
func writeAndExpectNoChangeTo(t *testing.T, path string, changes <-chan struct{}) {
	t.Helper()
	if err := os.WriteFile(path, []byte("write"), 0o644); err != nil {
		t.Fatalf("writing %s: %v", filepath.Base(path), err)
	}
	select {
	case <-changes:
		t.Fatalf("change handler fired after writing to %s", filepath.Base(path))
	case <-time.After(3 * time.Second):
	}
}

// TestWatcherTracksAbsoluteOpenCodeDB checks that an OPENCODE_DB outside the
// data directory is watched in its own folder, and that writes to the
// database and its WAL sidecar notify while an unrelated file does not.
func TestWatcherTracksAbsoluteOpenCodeDB(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))

	// The database lives in a folder outside the OpenCode data folder.
	dbDir := filepath.Join(root, "elsewhere")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatalf("creating database directory: %v", err)
	}
	dbFile := filepath.Join(dbDir, "my.db")
	if err := os.WriteFile(dbFile, nil, 0o644); err != nil {
		t.Fatalf("creating my.db: %v", err)
	}
	t.Setenv("OPENCODE_DB", dbFile)

	recorder := newChangeRecorder()
	driver := NewDriver(recorder, testLogger{})

	workspacePath := filepath.Join(root, "workspace")
	if err := driver.Activate("", workspacePath, ""); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	defer driver.Deactivate(workspacePath, "")

	writeAndExpectChange(t, dbFile, recorder.changes)
	expectSource(t, recorder.sources)

	writeAndExpectChange(t, dbFile+"-wal", recorder.changes)
	expectSource(t, recorder.sources)

	writeAndExpectNoChangeTo(t, filepath.Join(dbDir, "notes.txt"), recorder.changes)
}

// TestWatcherTracksRelativeOpenCodeDB checks that a relative OPENCODE_DB is
// watched where dbPath resolves it: a plain file in the data directory and a
// database in a subfolder whose WAL sidecar is written.
func TestWatcherTracksRelativeOpenCodeDB(t *testing.T) {
	cases := []struct {
		name     string
		override string
		target   string
	}{
		{"data directory", "work.db", "work.db"},
		{"subfolder wal", "sub/x.db", "sub/x.db-wal"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("HOME", filepath.Join(root, "home"))
			t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))

			dir, err := dataDir()
			if err != nil {
				t.Fatalf("dataDir: %v", err)
			}
			dbFile := filepath.Join(dir, filepath.FromSlash(tc.override))
			if err := os.MkdirAll(filepath.Dir(dbFile), 0o755); err != nil {
				t.Fatalf("creating database directory: %v", err)
			}
			if err := os.WriteFile(dbFile, nil, 0o644); err != nil {
				t.Fatalf("creating database: %v", err)
			}
			t.Setenv("OPENCODE_DB", tc.override)

			recorder := newChangeRecorder()
			driver := NewDriver(recorder, testLogger{})

			workspacePath := filepath.Join(root, "workspace")
			if err := driver.Activate("", workspacePath, ""); err != nil {
				t.Fatalf("Activate: %v", err)
			}
			defer driver.Deactivate(workspacePath, "")

			target := filepath.Join(dir, filepath.FromSlash(tc.target))
			writeAndExpectChange(t, target, recorder.changes)
			expectSource(t, recorder.sources)
		})
	}
}

// TestWatcherIgnoresMemoryDatabase checks that :memory: watches nothing and
// logs one warning.
func TestWatcherIgnoresMemoryDatabase(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("OPENCODE_DB", ":memory:")

	logger := &recordingLogger{}
	driver := NewDriver(noopChangeHandler{}, logger)

	workspacePath := filepath.Join(root, "workspace")
	if err := driver.Activate("", workspacePath, ""); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	defer driver.Deactivate(workspacePath, "")

	if len(logger.warnings) != 1 {
		t.Fatalf("logged %d warnings, want 1: %v", len(logger.warnings), logger.warnings)
	}
	if !logger.hasWarning(":memory:") {
		t.Errorf("warning does not mention :memory:: %q", logger.warnings[0])
	}
}

func TestIsOpenCodeDBEvent(t *testing.T) {
	cases := []struct {
		name string
		op   fsnotify.Op
		want bool
	}{
		{"opencode.db", fsnotify.Write, true},
		{"opencode.db", fsnotify.Create, true},
		{"opencode.db-wal", fsnotify.Write, true},
		{"opencode.db-shm", fsnotify.Write, true},
		{"opencode-dev.db", fsnotify.Write, true},
		{"opencode-dev.db-wal", fsnotify.Write, true},
		{"opencode-dev.db-shm", fsnotify.Create, true},
		{"opencode.db", fsnotify.Remove, false},
		{"opencode.db-wal", fsnotify.Chmod, false},
		{"state.vscdb", fsnotify.Write, false},
		{"other.db", fsnotify.Write, false},
		{"opencode.jsonc", fsnotify.Write, false},
	}

	for _, tc := range cases {
		event := fsnotify.Event{Name: tc.name, Op: tc.op}
		if got := isOpenCodeDBEvent(event); got != tc.want {
			t.Errorf("isOpenCodeDBEvent(%s, %v) = %v, want %v", tc.name, tc.op, got, tc.want)
		}
	}
}

func TestIsOpenCodeDBOverrideEvent(t *testing.T) {
	cases := []struct {
		name string
		op   fsnotify.Op
		base string
		want bool
	}{
		{"my.db", fsnotify.Write, "my.db", true},
		{"my.db-wal", fsnotify.Write, "my.db", true},
		{"my.db-shm", fsnotify.Create, "my.db", true},
		{"my.db", fsnotify.Remove, "my.db", false},
		{"other.db", fsnotify.Write, "my.db", false},
		{"my.db", fsnotify.Write, "", false},
	}

	for _, tc := range cases {
		event := fsnotify.Event{Name: tc.name, Op: tc.op}
		if got := isOpenCodeDBOverrideEvent(event, tc.base); got != tc.want {
			t.Errorf("isOpenCodeDBOverrideEvent(%s, %v, %q) = %v, want %v", tc.name, tc.op, tc.base, got, tc.want)
		}
	}
}

func TestProcessAll_DedupSkipsUnchangedSessions(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	directory := t.TempDir()
	outputDir := t.TempDir()

	insertScanSession(t, db, "ses_dedup", "", directory, "Dedup session", 1700000000000, 1700000000000, nil)
	insertScanMessage(t, db, "msg_dedup_1", "ses_dedup", "user", 1, 1700000001000, userMessageData("hello"))

	driver := NewDriver(noopChangeHandler{}, testLogger{})
	callbacks := agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()}

	// First run processes the unseen session and writes one contrail.
	var processedFiles int
	callbacks.OnFileProcessed = func(string, int64) { processedFiles++ }
	count, err := driver.processAll(db, directory, outputDir, callbacks)
	if err != nil {
		t.Fatalf("processAll: %v", err)
	}
	if count != 1 {
		t.Fatalf("first run processed %d sessions, want 1", count)
	}
	if processedFiles != 1 {
		t.Errorf("OnFileProcessed called %d times, want 1", processedFiles)
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("wrote %d files, want 1", len(entries))
	}

	// Second run: nothing changed, nothing processed.
	count, err = driver.processAll(db, directory, outputDir, agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()})
	if err != nil {
		t.Fatalf("processAll (unchanged): %v", err)
	}
	if count != 0 {
		t.Errorf("unchanged run processed %d sessions, want 0", count)
	}

	// A new message time is a change, and the session is processed again.
	if _, err := db.Exec(
		`UPDATE session_message SET time_updated = ? WHERE id = ?`,
		1700000002000, "msg_dedup_1",
	); err != nil {
		t.Fatal(err)
	}
	count, err = driver.processAll(db, directory, outputDir, agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()})
	if err != nil {
		t.Fatalf("processAll (bumped): %v", err)
	}
	if count != 1 {
		t.Errorf("bumped run processed %d sessions, want 1", count)
	}
}

func TestProcessAll_SkipsIgnoredSessions(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	directory := t.TempDir()
	outputDir := t.TempDir()

	insertScanSession(t, db, "ses_ignored", "", directory, "Ignored session", 1700000000000, 1700000000000, nil)
	insertScanMessage(t, db, "msg_ignored", "ses_ignored", "user", 1, 1700000001000, userMessageData("hi"))

	driver := NewDriver(noopChangeHandler{}, testLogger{})
	callbacks := agent.ProcessCallbacks{
		Filters:    agent.DefaultContrailFilters(),
		ShouldSkip: func(sessionID string) bool { return sessionID == "ses_ignored" },
	}

	count, err := driver.processAll(db, directory, outputDir, callbacks)
	if err != nil {
		t.Fatalf("processAll: %v", err)
	}
	if count != 0 {
		t.Errorf("processed %d sessions, want 0 (ShouldSkip)", count)
	}
	entries, _ := os.ReadDir(outputDir)
	if len(entries) != 0 {
		t.Errorf("wrote %d files, want 0", len(entries))
	}
}

func TestProcessAll_EmptySourceDir(t *testing.T) {
	driver := NewDriver(noopChangeHandler{}, testLogger{})
	if _, err := driver.ProcessAll("", t.TempDir(), agent.ProcessCallbacks{}); err == nil {
		t.Fatal("expected an error for an empty sourceDir, got nil")
	}
}
