// This file pins the driver's skipping, refreshing, deletion sweep, run
// serialisation, periodic check and watch filter.

package copilotcli

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"contrails/agent"
	"contrails/agent/fswatch"

	"github.com/fsnotify/fsnotify"
)

type testHandler struct{}

func (testHandler) OnSourceChanged(string) {}

type testLogger struct{}

func (testLogger) Info(string)    {}
func (testLogger) Warning(string) {}
func (testLogger) Error(string)   {}

func newTestDriver(root string) *Driver {
	return NewDriver(NewStore(root), "", testHandler{}, testLogger{})
}

func testCallbacks() agent.ProcessCallbacks {
	return agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()}
}

func TestDriverWritesChangedSessionsOnce(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	writeStoreSession(t, root, "session-one", cwd, "write once", "reply", time.UnixMilli(1000))

	driver := newTestDriver(root)
	if count, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil || count != 1 {
		t.Fatalf("first ProcessAll = %d, %v; want 1, nil", count, err)
	}
	if count, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil || count != 0 {
		t.Errorf("second ProcessAll = %d, %v; want 0, nil", count, err)
	}
}

func TestDriverWorkspaceChangeRefreshes(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	writeStoreSession(t, root, "session-rename", cwd, "rename", "reply", time.UnixMilli(1000))

	driver := newTestDriver(root)
	if _, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}
	writeStoreWorkspace(t, root, "session-rename", "name: a new name\nuser_named: true\n", time.UnixMilli(5000))

	if count, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil || count != 1 {
		t.Errorf("ProcessAll after a rename = %d, %v; want 1, nil", count, err)
	}
}

func TestDriverShortenedLogRefreshes(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	path := writeStoreSession(t, root, "session-rewind", cwd, "before the rewind", "a reply", time.UnixMilli(1000))

	driver := newTestDriver(root)
	if _, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}

	shorter := []string{
		eventLine(t, "session.start", "", testStamp, map[string]any{
			"sessionId": "session-rewind",
			"startTime": testStamp,
			"context":   map[string]any{"cwd": cwd},
		}),
		eventLine(t, "user.message", "", testStamp, map[string]any{"content": "before the rewind"}),
	}
	rewound := time.UnixMilli(6000)
	if err := os.WriteFile(path, []byte(joinLines(shorter)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, rewound, rewound); err != nil {
		t.Fatal(err)
	}

	if count, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil || count != 1 {
		t.Errorf("ProcessAll after a rewound log = %d, %v; want 1, nil", count, err)
	}
}

func TestDriverReportsDeletedSessionOnce(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	writeStoreSession(t, root, "session-gone", cwd, "deleted soon", "reply", time.UnixMilli(1000))

	driver := newTestDriver(root)
	if _, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}

	if err := os.RemoveAll(filepath.Join(root, sessionStateSubdir, "session-gone")); err != nil {
		t.Fatal(err)
	}

	var gone []string
	callbacks := testCallbacks()
	callbacks.OnSessionGone = func(id, dir string) {
		if dir != outputDir {
			t.Errorf("onGone outputDir = %q, want %q", dir, outputDir)
		}
		gone = append(gone, id)
	}
	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("ProcessAll after deletion: %v", err)
	}
	if len(gone) != 1 || gone[0] != "session-gone" {
		t.Fatalf("gone = %#v, want the deleted session once", gone)
	}
	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("third ProcessAll: %v", err)
	}
	if len(gone) != 1 {
		t.Errorf("gone = %#v, want no second report", gone)
	}
}

func TestDriverLeavesForeignContrailAlone(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	foreign := filepath.Join(outputDir, "written-by-someone-else.md")
	if err := os.WriteFile(foreign, []byte("# not ours\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	driver := newTestDriver(root)
	if _, err := driver.ProcessAll(cwd, outputDir, testCallbacks()); err != nil {
		t.Fatalf("ProcessAll: %v", err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Errorf("foreign contrail stat = %v, want it untouched", err)
	}
}

func TestDriverDoesNotSweepWithoutStore(t *testing.T) {
	root := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "copilot-seen.json")
	content := fmt.Sprintf("{%q:{%q:[%q]}}", root, outputDir, "session-old")
	if err := os.WriteFile(seenFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	driver := NewDriver(NewStore(root), seenFile, testHandler{}, testLogger{})
	var gone []string
	callbacks := testCallbacks()
	callbacks.OnSessionGone = func(id, _ string) { gone = append(gone, id) }
	if _, err := driver.ProcessAll(t.TempDir(), outputDir, callbacks); err != nil {
		t.Fatalf("ProcessAll: %v", err)
	}
	if len(gone) != 0 {
		t.Errorf("gone = %#v, want no sweep while session-state/ is missing", gone)
	}
}

func TestDriverOverlappingRunMarksOneRerun(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	writeStoreSession(t, root, "session-overlap", cwd, "overlap", "reply", time.UnixMilli(1000))

	driver := newTestDriver(root)

	started := make(chan struct{})
	release := make(chan struct{})
	var blockOnce sync.Once
	var runs atomic.Int32
	driver.runStart = func() { runs.Add(1) }
	driver.beforeParse = func() {
		blockOnce.Do(func() {
			close(started)
			<-release
		})
	}

	type result struct {
		count int
		err   error
	}
	done := make(chan result, 1)
	go func() {
		count, err := driver.ProcessAll(cwd, outputDir, testCallbacks())
		done <- result{count: count, err: err}
	}()

	<-started
	count, err := driver.ProcessAll(cwd, outputDir, testCallbacks())
	if err != nil {
		t.Fatalf("overlapping ProcessAll: %v", err)
	}
	if count != 0 {
		t.Errorf("overlapping ProcessAll = %d, want 0", count)
	}
	close(release)

	first := <-done
	if first.err != nil {
		t.Fatalf("first ProcessAll: %v", first.err)
	}
	if first.count != 1 {
		t.Errorf("first ProcessAll = %d, want 1", first.count)
	}
	if got := runs.Load(); got != 2 {
		t.Errorf("process runs = %d, want 2 (one rerun)", got)
	}
}

func TestDriverCheckReportsChanges(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	path := writeStoreSession(t, root, "session-check", cwd, "check", "reply", time.UnixMilli(1000))

	driver := newTestDriver(root)
	if !driver.check() {
		t.Fatal("first check = false, want true")
	}
	if driver.check() {
		t.Fatal("second check = true, want false")
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if !driver.check() {
		t.Fatal("check after change = false, want true")
	}
}

func TestDriverFilterAcceptsSessionFilesOnly(t *testing.T) {
	root := t.TempDir()
	sessionsDir := filepath.Join(root, sessionStateSubdir)
	sessionDir := filepath.Join(sessionsDir, "session-filter")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	events := filepath.Join(sessionDir, eventsFileName)
	if err := os.WriteFile(events, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(sessionDir, workspaceFileName)
	if err := os.WriteFile(workspace, []byte("name: filter\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	driver := newTestDriver(root)
	watcher := fswatch.New(fswatch.Options{})
	if !driver.filterEvent(watcher, fsnotify.Event{Name: events, Op: fsnotify.Write}) {
		t.Error("filter rejected an events.jsonl write")
	}
	if !driver.filterEvent(watcher, fsnotify.Event{Name: workspace, Op: fsnotify.Remove}) {
		t.Error("filter rejected a workspace.yaml remove")
	}
	if driver.filterEvent(watcher, fsnotify.Event{Name: filepath.Join(sessionDir, "session.db"), Op: fsnotify.Write}) {
		t.Error("filter accepted session.db")
	}
	if driver.filterEvent(watcher, fsnotify.Event{Name: filepath.Join(sessionDir, "checkpoints", "state.json"), Op: fsnotify.Write}) {
		t.Error("filter accepted a checkpoints write")
	}
	if driver.filterEvent(watcher, fsnotify.Event{Name: filepath.Join(sessionsDir, "session.db"), Op: fsnotify.Write}) {
		t.Error("filter accepted a store-level file")
	}

	newFolder := filepath.Join(sessionsDir, "session-new")
	if err := os.MkdirAll(newFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if !driver.filterEvent(watcher, fsnotify.Event{Name: newFolder, Op: fsnotify.Create}) {
		t.Error("filter rejected a new session folder")
	}
	if !driver.window[newFolder] {
		t.Errorf("window = %#v, want the new session folder", driver.window)
	}
}

// joinLines joins event lines with newlines and a trailing newline.
func joinLines(lines []string) string {
	joined := ""
	for _, line := range lines {
		joined += line + "\n"
	}
	return joined
}
