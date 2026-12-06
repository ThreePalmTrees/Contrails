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

const (
	scannerThreadC = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"
	scannerThreadD = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61"
	scannerThreadE = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62"
)

// scannerPath is a live rollout path for the scanner tests.
func scannerPath(root, nameTimestamp, nameID string) string {
	return filepath.Join(root, sessionsSubdir, "2026", "12", "05",
		"rollout-"+nameTimestamp+"-"+nameID+".jsonl")
}

// scannerArchivedPath is an archived rollout path for the scanner tests.
func scannerArchivedPath(root, nameTimestamp, threadID string) string {
	return filepath.Join(root, archivedSessionsSubdir,
		"rollout-"+nameTimestamp+"-"+threadID+".jsonl")
}

// writeScannerSession writes one simple top-level session.
func writeScannerSession(t *testing.T, path, threadID, cwd string, mod time.Time, userText, extra string) {
	t.Helper()

	timestamp := parserStamp(33, 56)
	lines := []string{
		parserMetaLine(threadID, timestamp, cwd, "paginated", extra),
		parserTaskStarted(0, timestamp, "turn"),
		parserItem(1, timestamp, "turn", parserUserItem(userText)),
		parserComplete(2, timestamp, "turn"),
	}
	writeTestFile(t, path, strings.Join(lines, "\n")+"\n", mod)
}

// writeScannerLegacy writes a legacy session with only its meta line.
func writeScannerLegacy(t *testing.T, path, threadID, cwd string, mod time.Time) {
	t.Helper()

	line := parserMetaLine(threadID, parserStamp(33, 56), cwd, "legacy", "")
	writeTestFile(t, path, line+"\n", mod)
}

// scannerSubagentExtra marks a session as a child of parentID.
func scannerSubagentExtra(parentID string) string {
	return fmt.Sprintf(
		`,"source":{"subagent":{"thread_spawn":{}}},"parent_thread_id":%q`,
		parentID)
}

func TestScanner_BrowseProjects(t *testing.T) {
	root := t.TempDir()
	dirA := t.TempDir()
	dirB := t.TempDir()

	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, dirA, time.Unix(1000, 0), "a one", "")
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-34-56", threadB),
		threadB, dirA, time.Unix(3000, 0), "a two", "")
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-35-56", scannerThreadC),
		scannerThreadC, dirB, time.Unix(2000, 0), "b one", "")

	scanner := newScanner(NewStore(root))
	projects, err := scanner.browseProjects()
	if err != nil {
		t.Fatalf("browseProjects: %v", err)
	}
	if len(projects) != 2 {
		t.Fatalf("got %d projects, want 2: %#v", len(projects), projects)
	}
	wantA := agent.NormalizeDirectory(dirA)
	wantB := agent.NormalizeDirectory(dirB)
	if projects[0].Directory != wantA || projects[0].SessionCount != 2 ||
		projects[0].LastActivityAt != time.Unix(3000, 0).UnixMilli() {
		t.Errorf("first project = %#v, want %q with 2 sessions at 3000s", projects[0], wantA)
	}
	if projects[0].DisplayName != filepath.Base(wantA) {
		t.Errorf("DisplayName = %q, want %q", projects[0].DisplayName, filepath.Base(wantA))
	}
	if projects[1].Directory != wantB || projects[1].SessionCount != 1 ||
		projects[1].LastActivityAt != time.Unix(2000, 0).UnixMilli() {
		t.Errorf("second project = %#v, want %q with 1 session at 2000s", projects[1], wantB)
	}

	summaries, err := scanner.sessionSummaries(dirA)
	if err != nil {
		t.Fatalf("sessionSummaries: %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("got %d summaries, want 2", len(summaries))
	}
	if summaries[0].ID != threadB || summaries[1].ID != threadA {
		t.Errorf("summaries = %#v, want newest thread first", summaries)
	}
}

func TestScanner_ExactFolderMatch(t *testing.T) {
	root := t.TempDir()
	base := t.TempDir()
	parent := filepath.Join(base, "a")
	child := filepath.Join(parent, "b")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, child, time.Unix(1000, 0), "child", "")

	scanner := newScanner(NewStore(root))
	parentSessions, err := scanner.listSessions(parent)
	if err != nil {
		t.Fatalf("listSessions parent: %v", err)
	}
	if len(parentSessions) != 0 {
		t.Errorf("parent got %d sessions, want none", len(parentSessions))
	}
	childSessions, err := scanner.listSessions(child)
	if err != nil {
		t.Fatalf("listSessions child: %v", err)
	}
	if len(childSessions) != 1 || childSessions[0].id != threadA {
		t.Errorf("child sessions = %#v, want the session", childSessions)
	}
}

func TestScanner_ResolvesCwdSymlink(t *testing.T) {
	root := t.TempDir()
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "linked-project")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, link, time.Unix(1000, 0), "linked", "")

	scanner := newScanner(NewStore(root))
	sessions, err := scanner.listSessions(target)
	if err != nil {
		t.Fatalf("listSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1", len(sessions))
	}
	if sessions[0].directory != agent.NormalizeDirectory(target) {
		t.Errorf("directory = %q, want %q", sessions[0].directory, agent.NormalizeDirectory(target))
	}
}

func TestScanner_RevertedThreadListedOnce(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	oldPath := scannerPath(root, "2026-12-05T14-33-56", threadA)
	newPath := scannerPath(root, "2026-12-05T14-40-00", threadA+"_"+rolloutA)
	writeScannerSession(t, oldPath, threadA, cwd, time.Unix(1000, 0), "old title", "")
	writeScannerSession(t, newPath, threadA, cwd, time.Unix(2000, 0), "new title", "")

	sessions, err := newScanner(NewStore(root)).listSessions(cwd)
	if err != nil {
		t.Fatalf("listSessions: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("got %d sessions, want 1", len(sessions))
	}
	if sessions[0].title != "new title" {
		t.Errorf("title = %q, want new title from the newest file", sessions[0].title)
	}
	if sessions[0].lastActivityAt != time.Unix(2000, 0).UnixMilli() {
		t.Errorf("lastActivityAt = %d, want the newest file", sessions[0].lastActivityAt)
	}
	if !strings.Contains(sessions[0].signature, oldPath) ||
		!strings.Contains(sessions[0].signature, newPath) {
		t.Errorf("signature = %q, want both files", sessions[0].signature)
	}
}

func TestScanner_ArchivedSessionListed(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	path := scannerArchivedPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "archived", "")

	sessions, err := newScanner(NewStore(root)).listSessions(cwd)
	if err != nil {
		t.Fatalf("listSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].id != threadA {
		t.Errorf("sessions = %#v, want the archived session", sessions)
	}
}

func TestScanner_SubagentCountsTowardParent(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	parentPath := scannerPath(root, "2026-12-05T14-33-56", threadA)
	childPath := scannerPath(root, "2026-12-05T14-34-56", parserChild)
	writeScannerSession(t, parentPath, threadA, cwd, time.Unix(1000, 0), "parent", "")
	writeScannerSession(t, childPath, parserChild, cwd, time.Unix(5000, 0), "child",
		scannerSubagentExtra(threadA))

	scanner := newScanner(NewStore(root))
	sessions, err := scanner.listSessions(cwd)
	if err != nil {
		t.Fatalf("listSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].id != threadA {
		t.Fatalf("sessions = %#v, want only the parent", sessions)
	}
	if sessions[0].lastActivityAt != time.Unix(5000, 0).UnixMilli() {
		t.Errorf("lastActivityAt = %d, want the child's time", sessions[0].lastActivityAt)
	}
	firstSignature := sessions[0].signature

	if err := os.Chtimes(childPath, time.Unix(6000, 0), time.Unix(6000, 0)); err != nil {
		t.Fatal(err)
	}
	sessions, err = scanner.listSessions(cwd)
	if err != nil {
		t.Fatalf("listSessions after child change: %v", err)
	}
	if sessions[0].lastActivityAt != time.Unix(6000, 0).UnixMilli() {
		t.Errorf("lastActivityAt = %d, want the child's new time", sessions[0].lastActivityAt)
	}
	if sessions[0].signature == firstSignature {
		t.Error("signature did not change when the child file changed")
	}
}

func TestScanner_Titles(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	writeParserIndex(t, root,
		`{"id":"`+threadA+`","thread_name":"Index title"}`)

	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "derived a", "")
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-34-56", threadB),
		threadB, cwd, time.Unix(2000, 0), "Derived title", "")
	writeScannerLegacy(t, scannerPath(root, "2026-12-05T14-35-56", scannerThreadC),
		scannerThreadC, cwd, time.Unix(3000, 0))

	sessions, err := newScanner(NewStore(root)).listSessions(cwd)
	if err != nil {
		t.Fatalf("listSessions: %v", err)
	}
	titles := make(map[string]string, len(sessions))
	for _, session := range sessions {
		titles[session.id] = session.title
	}
	if titles[threadA] != "Index title" {
		t.Errorf("index title = %q, want Index title", titles[threadA])
	}
	if titles[threadB] != "Derived title" {
		t.Errorf("derived title = %q, want Derived title", titles[threadB])
	}
	if titles[scannerThreadC] != "Older Codex format, not supported yet" {
		t.Errorf("legacy title = %q, want the unsupported marker", titles[scannerThreadC])
	}
}

func TestScanner_SkipsCompressedAndMalformed(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "good", "")

	compressed := scannerPath(root, "2026-12-05T14-34-56", scannerThreadD) + ".zst"
	writeTestFile(t, compressed, "not zstd", time.Unix(2000, 0))
	malformed := scannerPath(root, "2026-12-05T14-35-56", scannerThreadE)
	writeTestFile(t, malformed, "{not json}\n", time.Unix(3000, 0))

	scanner := newScanner(NewStore(root))
	sessions, err := scanner.listSessions(cwd)
	if err != nil {
		t.Fatalf("listSessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].id != threadA {
		t.Errorf("sessions = %#v, want only the good session", sessions)
	}

	projects, err := scanner.browseProjects()
	if err != nil {
		t.Fatalf("browseProjects: %v", err)
	}
	if len(projects) != 1 || projects[0].SessionCount != 1 {
		t.Errorf("projects = %#v, want one project with one session", projects)
	}
}

func TestScanner_CacheReuseAndInvalidation(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "cached", "")

	scanner := newScanner(NewStore(root))
	if _, err := scanner.listSessions(cwd); err != nil {
		t.Fatalf("first listSessions: %v", err)
	}
	firstReads := scanner.fileReads
	if _, err := scanner.listSessions(cwd); err != nil {
		t.Fatalf("second listSessions: %v", err)
	}
	if scanner.fileReads != firstReads {
		t.Errorf("fileReads = %d after unchanged scan, want %d", scanner.fileReads, firstReads)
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
	if _, err := scanner.listSessions(cwd); err != nil {
		t.Fatalf("third listSessions: %v", err)
	}
	if scanner.fileReads <= firstReads {
		t.Errorf("fileReads = %d after growth, want more than %d", scanner.fileReads, firstReads)
	}
}

func TestScanner_IndexTitleChangesSignature(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	writeScannerSession(t, scannerPath(root, "2026-12-05T14-33-56", threadA),
		threadA, cwd, time.Unix(1000, 0), "derived", "")

	scanner := newScanner(NewStore(root))
	before, err := scanner.listSessions(cwd)
	if err != nil {
		t.Fatalf("first listSessions: %v", err)
	}
	reads := scanner.fileReads

	writeParserIndex(t, root, `{"id":"`+threadA+`","thread_name":"Renamed"}`)
	after, err := scanner.listSessions(cwd)
	if err != nil {
		t.Fatalf("second listSessions: %v", err)
	}
	if after[0].title != "Renamed" {
		t.Errorf("title = %q, want Renamed", after[0].title)
	}
	if after[0].signature == before[0].signature {
		t.Error("signature did not change when the index title changed")
	}
	if scanner.fileReads != reads {
		t.Errorf("fileReads = %d after index change, want %d", scanner.fileReads, reads)
	}
}

func TestScanner_SkipsVanishedEntry(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	path := scannerPath(root, "2026-12-05T14-33-56", threadA)
	writeScannerSession(t, path, threadA, cwd, time.Unix(1000, 0), "vanishing", "")

	store := NewStore(root)
	store.beforeWalkEntry = func(entryPath string) {
		if entryPath == path {
			_ = os.Remove(path)
		}
	}
	sessions, err := newScanner(store).scan()
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(sessions) != 0 {
		t.Errorf("sessions = %#v, want none after the entry vanished", sessions)
	}
}
