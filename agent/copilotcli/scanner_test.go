// This file pins how the scanner groups sessions by directory and reuses its
// first-line cache.

package copilotcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"contrails/agent"
)

// testStamp is the timestamp every test session's events carry.
const testStamp = "2026-12-05T14:33:56.000Z"

// writeStoreSession writes one session folder and sets its file times to mod.
func writeStoreSession(t *testing.T, root, id, cwd, userText, replyText string, mod time.Time) string {
	t.Helper()
	dir := filepath.Join(root, sessionStateSubdir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{eventLine(t, "session.start", "", testStamp, map[string]any{
		"sessionId": id,
		"startTime": testStamp,
		"context":   map[string]any{"cwd": cwd},
	})}
	if userText != "" {
		lines = append(lines, eventLine(t, "user.message", "", testStamp, map[string]any{"content": userText}))
	}
	if replyText != "" {
		lines = append(lines, eventLine(t, "assistant.message", "", testStamp, map[string]any{
			"content": replyText,
			"model":   "test-model",
		}))
	}
	path := filepath.Join(dir, eventsFileName)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	writeStoreWorkspace(t, root, id, "name: session\n", mod)
	return path
}

// writeStoreWorkspace writes one session's workspace file.
func writeStoreWorkspace(t *testing.T, root, id, body string, mod time.Time) {
	t.Helper()
	path := filepath.Join(root, sessionStateSubdir, id, workspaceFileName)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestScannerGroupsByCwdNewestFirst(t *testing.T) {
	root := t.TempDir()
	cwdA := t.TempDir()
	cwdB := t.TempDir()
	writeStoreSession(t, root, "session-a1", cwdA, "a one", "reply", time.UnixMilli(1000))
	writeStoreSession(t, root, "session-a2", cwdA, "a two", "reply", time.UnixMilli(3000))
	writeStoreSession(t, root, "session-b1", cwdB, "b one", "reply", time.UnixMilli(2000))

	projects, err := newScanner(NewStore(root)).browseProjects()
	if err != nil {
		t.Fatalf("browseProjects: %v", err)
	}
	if len(projects) != 2 {
		t.Fatalf("projects = %#v, want 2", projects)
	}
	wantA := agent.NormalizeDirectory(cwdA)
	if projects[0].Directory != wantA || projects[0].SessionCount != 2 || projects[0].LastActivityAt != 3000 {
		t.Errorf("first project = %#v, want %q with 2 sessions at 3000ms", projects[0], wantA)
	}
	if projects[0].DisplayName != filepath.Base(wantA) {
		t.Errorf("DisplayName = %q, want %q", projects[0].DisplayName, filepath.Base(wantA))
	}
	if projects[1].Directory != agent.NormalizeDirectory(cwdB) || projects[1].SessionCount != 1 {
		t.Errorf("second project = %#v, want %q with 1 session", projects[1], cwdB)
	}
}

func TestScannerResolvesSymlinkedCwd(t *testing.T) {
	root := t.TempDir()
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	writeStoreSession(t, root, "session-link", link, "linked", "reply", time.UnixMilli(1000))

	projects, err := newScanner(NewStore(root)).browseProjects()
	if err != nil {
		t.Fatalf("browseProjects: %v", err)
	}
	if len(projects) != 1 || projects[0].Directory != agent.NormalizeDirectory(real) {
		t.Errorf("projects = %#v, want one under the real path", projects)
	}
}

func TestScannerMatchesExactCwdOnly(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	writeStoreSession(t, root, "session-top", cwd, "top", "reply", time.UnixMilli(1000))
	writeStoreSession(t, root, "session-sub", filepath.Join(cwd, "sub"), "sub", "reply", time.UnixMilli(2000))

	sessions, err := newScanner(NewStore(root)).listSessions(cwd)
	if err != nil {
		t.Fatalf("listSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].id != "session-top" {
		t.Errorf("sessions = %#v, want only the exact cwd match", sessions)
	}
}

func TestScannerSkipsFolderWithoutEvents(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, sessionStateSubdir, "session-empty")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workspaceFileName), []byte("name: empty\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	scanner := newScanner(NewStore(root))
	sessions, err := scanner.scan()
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(sessions) != 0 {
		t.Errorf("sessions = %#v, want none without events.jsonl", sessions)
	}
}

func TestScannerCachesFirstLineData(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	writeStoreSession(t, root, "session-cached", cwd, "cached", "reply", time.UnixMilli(1000))

	scanner := newScanner(NewStore(root))
	if _, err := scanner.scan(); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	if _, err := scanner.scan(); err != nil {
		t.Fatalf("second scan: %v", err)
	}
	if scanner.fileReads != 1 {
		t.Errorf("fileReads = %d, want 1 from the cache", scanner.fileReads)
	}
}
