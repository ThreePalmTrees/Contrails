package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const copilotWiringSession = "session-copilotcli-0001"

// setupCopilotCLIApp writes one Copilot CLI session under a temporary
// COPILOT_HOME and registers the store drivers on a fresh test App.
func setupCopilotCLIApp(t *testing.T) (*App, string, string) {
	t.Helper()

	app := newTestApp(t)
	copilotHome := t.TempDir()
	t.Setenv("COPILOT_HOME", copilotHome)
	workspace := t.TempDir()

	timestamp := "2026-12-05T14:33:56.000Z"
	lines := []string{
		fmt.Sprintf(`{"type":"session.start","data":{"sessionId":%q,"startTime":%q,"version":1,"context":{"cwd":%q}},"id":"evt-1","parentId":null,"timestamp":%q}`,
			copilotWiringSession, timestamp, workspace, timestamp),
		fmt.Sprintf(`{"type":"user.message","data":{"content":"Hello Copilot CLI"},"id":"evt-2","parentId":"evt-1","timestamp":%q}`, timestamp),
		fmt.Sprintf(`{"type":"assistant.message","data":{"messageId":"msg-1","content":"Hi from the CLI","model":"test-model"},"id":"evt-3","parentId":"evt-2","timestamp":%q}`, timestamp),
	}

	path := filepath.Join(copilotHome, "session-state", copilotWiringSession, "events.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app.registerStoreDrivers()
	if _, ok := app.drivers[AgentSourceCopilotCLI]; !ok {
		t.Fatal("registerStoreDrivers did not register the Copilot CLI driver")
	}
	return app, copilotWiringSession, workspace
}

func TestListChatFiles_CopilotCLISession(t *testing.T) {
	app, sessionID, workspace := setupCopilotCLIApp(t)
	outputDir := t.TempDir()

	if err := app.SaveProjects([]Project{{
		ID:            "project-copilotcli",
		Name:          "Copilot CLI project",
		OutputDir:     outputDir,
		Active:        true,
		WorkspacePath: workspace,
		Sources: []AgentSource{{
			Type:     AgentSourceCopilotCLI,
			WatchDir: workspace,
		}},
	}}); err != nil {
		t.Fatalf("SaveProjects: %v", err)
	}

	files, err := app.ListChatFiles("project-copilotcli")
	if err != nil {
		t.Fatalf("ListChatFiles: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d chat files, want 1: %#v", len(files), files)
	}
	if files[0].FilePath != sessionID {
		t.Errorf("FilePath = %q, want %q", files[0].FilePath, sessionID)
	}
	if files[0].SourceType != string(AgentSourceCopilotCLI) {
		t.Errorf("SourceType = %q, want copilotcli", files[0].SourceType)
	}
	if files[0].Title != "Hello Copilot CLI" {
		t.Errorf("Title = %q, want Hello Copilot CLI", files[0].Title)
	}
}

func TestPreviewChatFile_CopilotCLISession(t *testing.T) {
	app, sessionID, _ := setupCopilotCLIApp(t)

	markdown, err := app.PreviewChatFile(sessionID, string(AgentSourceCopilotCLI))
	if err != nil {
		t.Fatalf("PreviewChatFile: %v", err)
	}
	if !strings.Contains(markdown, "Hello Copilot CLI") {
		t.Errorf("preview does not contain the first message:\n%s", markdown)
	}
}

func TestBrowseCopilotCLIProjects(t *testing.T) {
	app, _, workspace := setupCopilotCLIApp(t)

	projects, err := app.BrowseCopilotCLIProjects()
	if err != nil {
		t.Fatalf("BrowseCopilotCLIProjects: %v", err)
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
	if _, err := unregistered.BrowseCopilotCLIProjects(); err == nil {
		t.Error("BrowseCopilotCLIProjects without a Copilot CLI driver returned no error")
	}
}
