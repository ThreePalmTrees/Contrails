package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const codexWiringThread = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b01"

// setupCodexApp writes one Codex rollout under a temporary CODEX_HOME and
// registers the store drivers on a fresh test App.
func setupCodexApp(t *testing.T) (*App, string, string) {
	t.Helper()

	app := newTestApp(t)
	codexHome := t.TempDir()
	t.Setenv("CODEX_HOME", codexHome)
	workspace := t.TempDir()

	timestamp := "2026-12-05T14:33:56.000Z"
	lines := []string{
		fmt.Sprintf(`{"timestamp":%q,"ordinal":0,"type":"session_meta","payload":{"id":%q,"timestamp":%q,"cwd":%q,"history_mode":"paginated","source":"exec"}}`,
			timestamp, codexWiringThread, timestamp, workspace),
		fmt.Sprintf(`{"timestamp":%q,"ordinal":1,"type":"event_msg","payload":{"type":"task_started","turn_id":"turn-1"}}`, timestamp),
		fmt.Sprintf(`{"timestamp":%q,"ordinal":2,"type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-1","item":{"type":"UserMessage","content":[{"type":"text","text":"Hello Codex"}]}}}`, timestamp),
		fmt.Sprintf(`{"timestamp":%q,"ordinal":3,"type":"event_msg","payload":{"type":"task_complete","turn_id":"turn-1"}}`, timestamp),
	}

	path := filepath.Join(codexHome, "sessions", "2026", "12", "05",
		"rollout-2026-12-05T14-33-56-"+codexWiringThread+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app.registerStoreDrivers()
	if _, ok := app.drivers[AgentSourceCodex]; !ok {
		t.Fatal("registerStoreDrivers did not register the Codex driver")
	}
	return app, codexWiringThread, workspace
}

func TestListChatFiles_CodexSession(t *testing.T) {
	app, threadID, workspace := setupCodexApp(t)
	outputDir := t.TempDir()

	if err := app.SaveProjects([]Project{{
		ID:            "project-codex",
		Name:          "Codex project",
		OutputDir:     outputDir,
		Active:        true,
		WorkspacePath: workspace,
		Sources: []AgentSource{{
			Type:     AgentSourceCodex,
			WatchDir: workspace,
		}},
	}}); err != nil {
		t.Fatalf("SaveProjects: %v", err)
	}

	files, err := app.ListChatFiles("project-codex")
	if err != nil {
		t.Fatalf("ListChatFiles: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d chat files, want 1: %#v", len(files), files)
	}
	if files[0].FilePath != threadID {
		t.Errorf("FilePath = %q, want %q", files[0].FilePath, threadID)
	}
	if files[0].SourceType != string(AgentSourceCodex) {
		t.Errorf("SourceType = %q, want codex", files[0].SourceType)
	}
	if files[0].Title != "Hello Codex" {
		t.Errorf("Title = %q, want Hello Codex", files[0].Title)
	}
}

func TestPreviewChatFile_CodexSession(t *testing.T) {
	app, threadID, _ := setupCodexApp(t)

	markdown, err := app.PreviewChatFile(threadID, string(AgentSourceCodex))
	if err != nil {
		t.Fatalf("PreviewChatFile: %v", err)
	}
	if !strings.Contains(markdown, "Hello Codex") {
		t.Errorf("preview does not contain the first message:\n%s", markdown)
	}
}

func TestMakeProcessCallbacks_OnSessionGoneFlagsContrail(t *testing.T) {
	app := newTestApp(t)
	outputDir := t.TempDir()
	writeContrail(t, outputDir, codexWiringThread, 1700000000000)

	callbacks := app.makeProcessCallbacks("project-codex")
	if callbacks.OnSessionGone == nil {
		t.Fatal("makeProcessCallbacks did not set OnSessionGone")
	}
	callbacks.OnSessionGone(codexWiringThread, outputDir)

	content, err := os.ReadFile(filepath.Join(outputDir, codexWiringThread+".md"))
	if err != nil {
		t.Fatalf("reading contrail: %v", err)
	}
	want := "> ⚠️ **This chat session has been deleted.**"
	if !strings.HasPrefix(string(content), want) {
		t.Errorf("contrail does not start with %q:\n%s", want, content)
	}
}

func TestBrowseCodexProjects(t *testing.T) {
	app, _, workspace := setupCodexApp(t)

	projects, err := app.BrowseCodexProjects()
	if err != nil {
		t.Fatalf("BrowseCodexProjects: %v", err)
	}
	if len(projects) != 1 {
		t.Fatalf("got %d projects, want 1: %#v", len(projects), projects)
	}
	want, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if projects[0].Directory != want {
		t.Errorf("Directory = %q, want %q", projects[0].Directory, want)
	}

	unregistered := newTestApp(t)
	if _, err := unregistered.BrowseCodexProjects(); err == nil {
		t.Error("BrowseCodexProjects without a Codex driver returned no error")
	}
}
