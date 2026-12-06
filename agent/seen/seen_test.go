// This file pins the seen set's file shapes, pruning and save behaviour.

package seen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recordingLogger struct {
	warnings []string
}

func (l *recordingLogger) Info(string) {}

func (l *recordingLogger) Warning(msg string) { l.warnings = append(l.warnings, msg) }

func (l *recordingLogger) Error(string) {}

func seenFilePath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "codex-seen.json")
}

func TestOpenMissingFileStartsEmpty(t *testing.T) {
	set := Open("", seenFilePath(t), "", &recordingLogger{})
	if set.Has("root", "out", "a") {
		t.Errorf("Has = true for a missing file, want false")
	}
	var gone []string
	set.Sweep("root", "out", nil, func(id, _ string) { gone = append(gone, id) })
	if len(gone) != 0 {
		t.Errorf("Sweep reported %#v, want none", gone)
	}
}

func TestOpenCorruptFileStartsEmptyAndWarns(t *testing.T) {
	file := seenFilePath(t)
	if err := os.WriteFile(file, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	logger := &recordingLogger{}
	// "Codex" pins the exact prefix the Codex driver logs.
	set := Open("Codex", file, "", logger)

	if set.Has("root", "out", "a") {
		t.Errorf("Has = true for a corrupt file, want false")
	}
	if len(logger.warnings) != 1 || !strings.Contains(logger.warnings[0], "Codex: cannot parse seen-session file") {
		t.Errorf("warnings = %#v, want one parse warning", logger.warnings)
	}
}

func TestOpenLegacyShapeFilesUnderDefaultRoot(t *testing.T) {
	file := seenFilePath(t)
	root := t.TempDir()
	data := `{"out": ["a", ""]}`
	if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	set := Open("", file, root, &recordingLogger{})

	if !set.Has(root, "out", "a") {
		t.Errorf("Has(%q, out, a) = false, want the legacy ids under the default root", root)
	}
	if set.Has(filepath.Join(root, "other"), "out", "a") {
		t.Errorf("Has under another root = true, want false")
	}
	if set.Has(root, "out", "") {
		t.Errorf("Has(empty id) = true, want false")
	}
}

func TestRecordSaveAndReopen(t *testing.T) {
	file := seenFilePath(t)
	root := t.TempDir()
	outputDir := t.TempDir()

	set := Open("", file, root, &recordingLogger{})
	set.Record(root, outputDir, "a")
	set.Record(root, outputDir, "b")
	set.Save()

	reopened := Open("", file, root, &recordingLogger{})
	if !reopened.Has(root, outputDir, "a") || !reopened.Has(root, outputDir, "b") {
		t.Errorf("reopened set lacks recorded ids")
	}
	if reopened.Has(root, outputDir, "c") {
		t.Errorf("reopened set has an id that was never recorded")
	}
}

func TestSweepReportsMissingIDOnce(t *testing.T) {
	root := t.TempDir()
	outputDir := t.TempDir()

	set := Open("", "", root, nil)
	set.Record(root, outputDir, "a")

	var gone []string
	set.Sweep(root, outputDir, map[string]bool{}, func(id, dir string) {
		if dir != outputDir {
			t.Errorf("onGone outputDir = %q, want %q", dir, outputDir)
		}
		gone = append(gone, id)
	})
	if len(gone) != 1 || gone[0] != "a" {
		t.Fatalf("first Sweep reported %#v, want [a]", gone)
	}
	if set.Has(root, outputDir, "a") {
		t.Errorf("Has = true after Sweep, want the id dropped")
	}

	gone = nil
	set.Sweep(root, outputDir, map[string]bool{}, func(id, _ string) { gone = append(gone, id) })
	if len(gone) != 0 {
		t.Errorf("second Sweep reported %#v, want none", gone)
	}
}

func TestSweepLeavesOtherFoldersAndRootsAlone(t *testing.T) {
	root := t.TempDir()
	otherRoot := t.TempDir()
	kept := t.TempDir()
	goneDir := t.TempDir()

	set := Open("", "", root, nil)
	set.Record(root, goneDir, "gone")
	set.Record(root, kept, "kept")
	set.Record(otherRoot, goneDir, "elsewhere")

	var gone []string
	set.Sweep(root, goneDir, map[string]bool{}, func(id, _ string) { gone = append(gone, id) })
	if len(gone) != 1 || gone[0] != "gone" {
		t.Fatalf("Sweep reported %#v, want [gone]", gone)
	}
	if !set.Has(root, kept, "kept") {
		t.Errorf("other output folder lost its id")
	}
	if !set.Has(otherRoot, goneDir, "elsewhere") {
		t.Errorf("other root lost its id")
	}
}

func TestSaveWritesNothingWhenUnchanged(t *testing.T) {
	file := seenFilePath(t)
	root := t.TempDir()
	oneLine := `{"root": {"out": ["a"]}}`
	if err := os.WriteFile(file, []byte(oneLine), 0o644); err != nil {
		t.Fatal(err)
	}

	set := Open("", file, root, &recordingLogger{})
	set.Save()

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != oneLine {
		t.Errorf("file = %q, want it untouched", data)
	}
}
