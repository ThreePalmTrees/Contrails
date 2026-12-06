package codex

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"contrails/agent"
)

type goneEvent struct {
	id        string
	outputDir string
}

func newSeenDriver(root, seenFile string) *Driver {
	return NewDriver(NewStore(root), seenFile, driverNoopHandler{}, driverTestLogger{})
}

func goneCallbacks(events *[]goneEvent) agent.ProcessCallbacks {
	return agent.ProcessCallbacks{
		Filters: agent.DefaultContrailFilters(),
		OnSessionGone: func(id, outputDir string) {
			*events = append(*events, goneEvent{id: id, outputDir: outputDir})
		},
	}
}

func TestDriver_ReportsDeletedSeenSessionOnce(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "deleted soon", "")

	driver := newSeenDriver(root, seenFile)
	var events []goneEvent
	callbacks := goneCallbacks(&events)

	if count, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil || count != 1 {
		t.Fatalf("first ProcessAll = %d, %v; want 1, nil", count, err)
	}
	if len(events) != 0 {
		t.Fatalf("events after write = %#v, want none", events)
	}
	data, err := os.ReadFile(seenFile)
	if err != nil {
		t.Fatalf("reading seen file: %v", err)
	}
	if !strings.Contains(string(data), threadA) || !strings.Contains(string(data), outputDir) {
		t.Errorf("seen file = %s, want the thread id and output folder", data)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if count, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil || count != 0 {
		t.Fatalf("second ProcessAll = %d, %v; want 0, nil", count, err)
	}
	if len(events) != 1 || events[0].id != threadA || events[0].outputDir != outputDir {
		t.Fatalf("events = %#v, want one for %s in %s", events, threadA, outputDir)
	}

	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("third ProcessAll: %v", err)
	}
	if len(events) != 1 {
		t.Errorf("events = %#v, want the deletion reported only once", events)
	}
}

func TestDriver_CompressedSessionIsNotReported(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "compress me", "")

	driver := newSeenDriver(root, seenFile)
	var events []goneEvent
	callbacks := goneCallbacks(&events)
	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".zst", []byte("not zstd"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("ProcessAll after compression: %v", err)
	}
	if len(events) != 0 {
		t.Errorf("events = %#v, want none for a compressed session", events)
	}

	data, err := os.ReadFile(seenFile)
	if err != nil {
		t.Fatalf("reading seen file: %v", err)
	}
	if !strings.Contains(string(data), threadA) {
		t.Errorf("seen file = %s, want %s kept", data, threadA)
	}
}

func TestDriver_ArchivedSessionIsNotReported(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "archive me", "")

	driver := newSeenDriver(root, seenFile)
	var events []goneEvent
	callbacks := goneCallbacks(&events)
	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}

	archivedDir := filepath.Join(root, archivedSessionsSubdir)
	if err := os.MkdirAll(archivedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(archivedDir, filepath.Base(path))); err != nil {
		t.Fatal(err)
	}

	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("ProcessAll after archive: %v", err)
	}
	if len(events) != 0 {
		t.Errorf("events = %#v, want none for an archived session", events)
	}
}

func TestDriver_ForeignContrailIsNotReported(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "written here", "")

	driver := newSeenDriver(root, seenFile)
	var events []goneEvent
	callbacks := goneCallbacks(&events)
	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}

	foreignPath := filepath.Join(outputDir, "foreign.md")
	if err := os.WriteFile(foreignPath,
		[]byte("- **Session ID:** `not-from-this-install`\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := driver.ProcessAll(cwd, outputDir, callbacks); err != nil {
		t.Fatalf("ProcessAll after delete: %v", err)
	}

	if len(events) != 1 || events[0].id != threadA {
		t.Fatalf("events = %#v, want only the written thread", events)
	}
	content, err := os.ReadFile(foreignPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(string(content), "> ⚠️ **This chat session has been deleted") {
		t.Error("foreign contrail was flagged")
	}
}

func TestDriver_MissingSessionsSkipsSweep(t *testing.T) {
	root := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	data := fmt.Sprintf("{\n  %q: [%q]\n}", outputDir, threadA)
	if err := os.WriteFile(seenFile, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	driver := newSeenDriver(root, seenFile)
	var events []goneEvent
	callbacks := goneCallbacks(&events)
	if _, err := driver.ProcessAll(t.TempDir(), outputDir, callbacks); err != nil {
		t.Fatalf("ProcessAll: %v", err)
	}
	if len(events) != 0 {
		t.Errorf("events = %#v, want none without a sessions folder", events)
	}
}

func TestDriver_SeenSetSurvivesNewDriver(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "persist", "")

	first := newSeenDriver(root, seenFile)
	if _, err := first.ProcessAll(cwd, outputDir, goneCallbacks(&[]goneEvent{})); err != nil {
		t.Fatalf("first ProcessAll: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	second := newSeenDriver(root, seenFile)
	var events []goneEvent
	if _, err := second.ProcessAll(cwd, outputDir, goneCallbacks(&events)); err != nil {
		t.Fatalf("second ProcessAll: %v", err)
	}
	if len(events) != 1 || events[0].id != threadA || events[0].outputDir != outputDir {
		t.Errorf("events = %#v, want the loaded deletion", events)
	}
}

func TestDriver_TwoOutputFoldersKeepSeparateSeenSets(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	outOne := t.TempDir()
	outTwo := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "two outputs", "")

	driver := newSeenDriver(root, seenFile)
	var events []goneEvent
	callbacks := goneCallbacks(&events)
	if _, err := driver.ProcessAll(cwd, outOne, callbacks); err != nil {
		t.Fatalf("first output: %v", err)
	}
	if _, err := driver.ProcessAll(cwd, outTwo, callbacks); err != nil {
		t.Fatalf("second output: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if _, err := driver.ProcessAll(cwd, outOne, callbacks); err != nil {
		t.Fatalf("first output after delete: %v", err)
	}
	if len(events) != 1 || events[0].outputDir != outOne {
		t.Fatalf("events after first output = %#v, want one for %s", events, outOne)
	}
	if _, err := driver.ProcessAll(cwd, outTwo, callbacks); err != nil {
		t.Fatalf("second output after delete: %v", err)
	}
	if len(events) != 2 || events[1].outputDir != outTwo {
		t.Errorf("events = %#v, want the second output reported separately", events)
	}
}

func TestDriver_CompressedIDKeptWithoutResolve(t *testing.T) {
	root := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	data := fmt.Sprintf("{\n  %q: {\n    %q: [%q]\n  }\n}", root, outputDir, threadA)
	if err := os.WriteFile(seenFile, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	compressed := scannerPath(root, "2026-12-05T14-33-56", threadA) + ".zst"
	writeTestFile(t, compressed, "not zstd", time.Unix(1000, 0))

	store := NewStore(root)
	walkHits := 0
	store.beforeWalkEntry = func(path string) {
		if path == compressed {
			walkHits++
		}
	}
	driver := NewDriver(store, seenFile, driverNoopHandler{}, driverTestLogger{})
	driver.sweepSeen(outputDir, nil)

	if walkHits != 1 {
		t.Errorf("compressed entry walked %d times, want 1 (scan only, no Resolve)", walkHits)
	}
	if !driver.seen.Has(root, outputDir, threadA) {
		t.Errorf("seen set = %#v, want the compressed id kept", driver.seen)
	}
}

func TestDriver_SeenSetKeyedByStoreRoot(t *testing.T) {
	rootOne := t.TempDir()
	cwd := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	writeScannerSession(t, scannerPath(rootOne, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "first root", "")

	first := newSeenDriver(rootOne, seenFile)
	if _, err := first.ProcessAll(cwd, outputDir, goneCallbacks(&[]goneEvent{})); err != nil {
		t.Fatalf("first root ProcessAll: %v", err)
	}

	rootTwo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootTwo, sessionsSubdir), 0o755); err != nil {
		t.Fatal(err)
	}
	second := newSeenDriver(rootTwo, seenFile)
	var events []goneEvent
	if _, err := second.ProcessAll(cwd, outputDir, goneCallbacks(&events)); err != nil {
		t.Fatalf("second root ProcessAll: %v", err)
	}
	if len(events) != 0 {
		t.Errorf("events = %#v, want none for another store root", events)
	}
}

func TestDriver_LoadsOldSeenShape(t *testing.T) {
	root := t.TempDir()
	outputDir := t.TempDir()
	seenFile := filepath.Join(t.TempDir(), "codex-seen.json")
	if err := os.MkdirAll(filepath.Join(root, sessionsSubdir), 0o755); err != nil {
		t.Fatal(err)
	}
	data := fmt.Sprintf("{\n  %q: [%q]\n}", outputDir, threadA)
	if err := os.WriteFile(seenFile, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}

	driver := newSeenDriver(root, seenFile)
	var events []goneEvent
	if _, err := driver.ProcessAll(t.TempDir(), outputDir, goneCallbacks(&events)); err != nil {
		t.Fatalf("ProcessAll: %v", err)
	}
	if len(events) != 1 || events[0].id != threadA || events[0].outputDir != outputDir {
		t.Errorf("events = %#v, want the old-shape id under the current root", events)
	}
}
