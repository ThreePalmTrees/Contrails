package codex

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"contrails/agent"
	"contrails/agent/fswatch"

	"github.com/fsnotify/fsnotify"
)

type driverTestLogger struct{}

func (driverTestLogger) Info(string)    {}
func (driverTestLogger) Warning(string) {}
func (driverTestLogger) Error(string)   {}

type driverNoopHandler struct{}

func (driverNoopHandler) OnSourceChanged(string) {}

type driverChangeRecorder struct {
	changes chan string
}

func newDriverChangeRecorder() *driverChangeRecorder {
	return &driverChangeRecorder{changes: make(chan string, 1)}
}

func (r *driverChangeRecorder) OnSourceChanged(source string) {
	select {
	case r.changes <- source:
	default:
	}
}

func newTestDriver(root string) *Driver {
	return NewDriver(NewStore(root), "", driverNoopHandler{}, driverTestLogger{})
}

func TestDriver_ProcessAllWritesAndSkips(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	pathA := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, pathA, threadA, cwd, time.Unix(1000, 0), "session A", "")
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-34-56", threadB),
		threadB, cwd, time.Unix(2000, 0), "session B", "")

	driver := newTestDriver(root)
	callbacks := agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()}
	count, err := driver.ProcessAll(cwd, outputDir, callbacks)
	if err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}
	if count != 2 {
		t.Fatalf("first ProcessAll = %d, want 2", count)
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("wrote %d files, want 2", len(entries))
	}

	count, err = driver.ProcessAll(cwd, outputDir, callbacks)
	if err != nil {
		t.Fatalf("second ProcessAll: %v", err)
	}
	if count != 0 {
		t.Errorf("unchanged ProcessAll = %d, want 0", count)
	}

	file, err := os.OpenFile(pathA, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	count, err = driver.ProcessAll(cwd, outputDir, callbacks)
	if err != nil {
		t.Fatalf("grown ProcessAll: %v", err)
	}
	if count != 1 {
		t.Errorf("grown ProcessAll = %d, want 1", count)
	}
	entries, err = os.ReadDir(outputDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("wrote %d files after rewrite, want 2", len(entries))
	}
}

func TestDriver_ProcessAfterSubagentChange(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	parentPath := scannerPath(root, "2026-12-05T14-33-56", threadA)
	childPath := scannerPath(root, "2026-12-05T14-34-56", parserChild)

	writeScannerSession(t, childPath, parserChild, cwd, time.Unix(2000, 0),
		"child text", scannerSubagentExtra(threadA))
	timestamp := parserStamp(33, 56)
	parentLines := []string{
		parserMetaLine(threadA, timestamp, cwd, "paginated", ""),
		parserTaskStarted(0, timestamp, "turn"),
		parserItem(1, timestamp, "turn", parserUserItem("parent")),
		parserItem(2, timestamp, "turn", parserSubagentItem(parserChild, "/root/child")),
		parserItem(3, timestamp, "turn", parserAgentItem("after")),
		parserComplete(4, timestamp, "turn"),
	}
	writeTestFile(t, parentPath, strings.Join(parentLines, "\n")+"\n", time.Unix(1000, 0))

	driver := newTestDriver(root)
	callbacks := agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()}
	if count, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil || count != 1 {
		t.Fatalf("first ProcessAll = %d, %v; want 1, nil", count, err)
	}

	file, err := os.OpenFile(childPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	count, err := driver.ProcessAll(cwd, outputDir, callbacks)
	if err != nil {
		t.Fatalf("ProcessAll after child change: %v", err)
	}
	if count != 1 {
		t.Errorf("ProcessAll after child change = %d, want 1", count)
	}
}

func TestDriver_ProcessAfterIndexRename(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "derived", "")

	driver := newTestDriver(root)
	callbacks := agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()}
	if count, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil || count != 1 {
		t.Fatalf("first ProcessAll = %d, %v; want 1, nil", count, err)
	}

	writeParserIndex(t, root, `{"id":"`+threadA+`","thread_name":"Renamed"}`)
	count, err := driver.ProcessAll(cwd, outputDir, callbacks)
	if err != nil {
		t.Fatalf("ProcessAll after rename: %v", err)
	}
	if count != 1 {
		t.Errorf("ProcessAll after rename = %d, want 1", count)
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("wrote %d files after rename, want 1", len(entries))
	}
}

func TestDriver_ProcessTwoOutputFolders(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outOne := t.TempDir()
	outTwo := t.TempDir()
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "one", "")

	driver := newTestDriver(root)
	callbacks := agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()}
	if count, err := driver.ProcessAll(cwd, outOne, callbacks); err != nil || count != 1 {
		t.Fatalf("first output = %d, %v; want 1, nil", count, err)
	}
	if count, err := driver.ProcessAll(cwd, outTwo, callbacks); err != nil || count != 1 {
		t.Fatalf("second output = %d, %v; want 1, nil", count, err)
	}
}

func TestDriver_ProcessHonoursShouldSkip(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "skip", "")

	driver := newTestDriver(root)
	callbacks := agent.ProcessCallbacks{
		Filters:    agent.DefaultContrailFilters(),
		ShouldSkip: func(id string) bool { return id == threadA },
	}
	count, err := driver.ProcessAll(cwd, outputDir, callbacks)
	if err != nil {
		t.Fatalf("ProcessAll: %v", err)
	}
	if count != 0 {
		t.Errorf("ProcessAll = %d, want 0", count)
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("wrote %d files, want 0", len(entries))
	}
}

func TestDriver_OverlappingRunMarksOneRerun(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "overlap", "")

	driver := newTestDriver(root)
	callbacks := agent.ProcessCallbacks{Filters: agent.DefaultContrailFilters()}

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
		count, err := driver.ProcessAll(cwd, outputDir, callbacks)
		done <- result{count: count, err: err}
	}()

	<-started
	count, err := driver.ProcessAll(cwd, outputDir, callbacks)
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

func TestDriver_CheckReportsChanges(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "check", "")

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

func TestDriver_WindowReconcilesWithClock(t *testing.T) {
	root := t.TempDir()
	sessionsDir := filepath.Join(root, sessionsSubdir)
	lastMonth := filepath.Join(sessionsDir, "2026", "12")
	dayThree := filepath.Join(lastMonth, "03")
	dayFour := filepath.Join(lastMonth, "04")
	dayFive := filepath.Join(lastMonth, "05")
	daySix := filepath.Join(lastMonth, "06")
	for _, dir := range []string{dayThree, dayFour, dayFive, daySix} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	fixed := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	driver := newTestDriver(root)
	driver.now = func() time.Time { return fixed }
	driver.reconcileWindow()

	if !driver.window[dayFive] || !driver.window[dayFour] {
		t.Errorf("window = %#v, want today and yesterday", driver.window)
	}
	if driver.window[dayThree] {
		t.Errorf("window contains the day before yesterday")
	}

	fixed = fixed.AddDate(0, 0, 1)
	driver.reconcileWindow()
	if driver.window[dayFour] || driver.window[dayThree] {
		t.Errorf("window kept stale days: %#v", driver.window)
	}
	if !driver.window[dayFive] || !driver.window[daySix] {
		t.Errorf("window = %#v, want today and yesterday after the move", driver.window)
	}
}

func TestDriver_FilterAddsNewDayFolder(t *testing.T) {
	root := t.TempDir()
	driver := newTestDriver(root)
	watcher := fswatch.New(fswatch.Options{})

	newDay := filepath.Join(root, sessionsSubdir, "2026", "12", "06")
	if err := os.MkdirAll(newDay, 0o755); err != nil {
		t.Fatal(err)
	}
	if !driver.filterEvent(watcher, fsnotify.Event{Name: newDay, Op: fsnotify.Create}) {
		t.Fatal("filter ignored a new day folder")
	}
	if !driver.window[newDay] {
		t.Errorf("window = %#v, want the new day folder", driver.window)
	}

	rootIndex := filepath.Join(root, sessionIndexFile)
	writeTestFile(t, rootIndex, "", time.Time{})
	if !driver.filterEvent(watcher, fsnotify.Event{Name: rootIndex, Op: fsnotify.Write}) {
		t.Error("filter ignored a root index write")
	}
	rootOther := filepath.Join(root, "other.jsonl")
	if driver.filterEvent(watcher, fsnotify.Event{Name: rootOther, Op: fsnotify.Write}) {
		t.Error("filter accepted a non-index root event")
	}
}

func TestDriver_WatcherReportsNewRollout(t *testing.T) {
	root := t.TempDir()
	day := filepath.Join(root, sessionsSubdir, "2026", "12", "05")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}

	recorder := newDriverChangeRecorder()
	driver := NewDriver(NewStore(root), "", recorder, driverTestLogger{})
	fixed := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	driver.now = func() time.Time { return fixed }
	driver.debounce = 20 * time.Millisecond
	driver.checkInterval = time.Hour

	workspace := t.TempDir()
	if err := driver.Activate("", workspace, workspace); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	defer driver.Deactivate("", workspace)

	time.Sleep(100 * time.Millisecond)
	rollout := filepath.Join(day, "rollout-2026-12-05T14-33-56-"+threadA+".jsonl")
	writeTestFile(t, rollout, "{}\n", time.Time{})

	select {
	case source := <-recorder.changes:
		if source != sourceType {
			t.Errorf("OnSourceChanged(%q), want %q", source, sourceType)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("change handler did not fire after a new rollout file")
	}
}
