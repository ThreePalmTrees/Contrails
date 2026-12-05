package main

import (
	"contrails/agent/claudecode"
	"contrails/agent/cursor"
	"contrails/agent/opencode"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests record what PreviewChatFile and ProcessSingleFile produce today
// for each source type. They must keep passing when both functions obtain
// their parser from the registered driver instead of a local switch.

const (
	vscodeFixture     = "testdata/fixtures/vscode/minimal.jsonl"
	claudeCodeFixture = "testdata/fixtures/claudecode/basic_session.jsonl"

	vscodeKnownMessage     = "Hi there! How can I help?"
	claudeCodeKnownMessage = "The project contains the following files:"

	cursorTitle          = "Cursor characterization session"
	cursorUserMessage    = "Cursor characterization user prompt"
	cursorAssistantReply = "Cursor characterization assistant reply"

	openCodeTitle          = "OpenCode characterization session"
	openCodeUserMessage    = "OpenCode characterization user prompt"
	openCodeAssistantReply = "OpenCode characterization assistant reply"
)

// newCharacterizationApp builds an App with the existing test helpers' VS Code
// driver plus the Claude Code, Cursor and OpenCode drivers, so a PreviewChatFile
// or ProcessSingleFile that asks the driver map for a parser finds every one.
func newCharacterizationApp(t *testing.T) *App {
	t.Helper()

	app := newTestApp(t)
	app.drivers[AgentSourceClaudeCode] = claudecode.NewDriver(nil, nil, nil, app.logger)
	app.drivers[AgentSourceCursor] = cursor.NewDriver(app, app.logger)
	app.drivers[AgentSourceOpenCode] = opencode.NewDriver(app, app.logger)
	return app
}

// cursorCharacterizationApp builds an isolated Cursor database holding one
// composer with one user turn and one assistant turn, and returns the App and
// the composer id to pass as the file path.
func cursorCharacterizationApp(t *testing.T) (*App, string) {
	t.Helper()

	app := newCharacterizationApp(t)

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)

	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspaceDir, 0755); err != nil {
		t.Fatalf("create workspace: %v", err)
	}

	const (
		composerID   = "cccccccc-0000-0000-0000-000000000001"
		userBubbleID = "dddddddd-0000-0000-0000-000000000001"
		aiBubbleID   = "dddddddd-0000-0000-0000-000000000002"
	)

	composerData, err := json.Marshal(map[string]any{
		"composerId":    composerID,
		"name":          cursorTitle,
		"createdAt":     int64(1700000000000),
		"lastUpdatedAt": int64(1700000001000),
		"modelConfig":   map[string]string{"modelName": "cursor-test-model"},
		"fullConversationHeadersOnly": []map[string]any{
			{"bubbleId": userBubbleID, "type": 1},
			{"bubbleId": aiBubbleID, "type": 2},
		},
	})
	if err != nil {
		t.Fatalf("marshal composer data: %v", err)
	}
	userBubble, err := json.Marshal(map[string]any{
		"bubbleId":  userBubbleID,
		"type":      1,
		"createdAt": "2026-01-02T03:04:05.000Z",
		"text":      cursorUserMessage,
	})
	if err != nil {
		t.Fatalf("marshal user bubble: %v", err)
	}
	aiBubble, err := json.Marshal(map[string]any{
		"bubbleId":  aiBubbleID,
		"type":      2,
		"createdAt": "2026-01-02T03:04:06.000Z",
		"text":      cursorAssistantReply,
	})
	if err != nil {
		t.Fatalf("marshal AI bubble: %v", err)
	}

	buildCursorStorage(t, cursorUserDir(home), workspaceDir,
		[]cursorComposerRow{{ComposerID: composerID, Name: cursorTitle, CreatedAt: 1700000000000, LastUpdatedAt: 1700000001000}},
		map[string]string{
			"composerData:" + composerID:                  string(composerData),
			"bubbleId:" + composerID + ":" + userBubbleID: string(userBubble),
			"bubbleId:" + composerID + ":" + aiBubbleID:   string(aiBubble),
		})

	return app, composerID
}

// openCodeCharacterizationApp builds an isolated OpenCode database holding one
// session with one user turn and one assistant turn, and returns the App and
// the session id to pass as the file path.
func openCodeCharacterizationApp(t *testing.T) (*App, string) {
	t.Helper()

	app := newCharacterizationApp(t)

	dbPath := filepath.Join(t.TempDir(), "opencode.db")
	t.Setenv("OPENCODE_DB", dbPath)

	const sessionID = "ses_characterization"
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	buildOpenCodeDB(t, dbPath, []openCodeSessionRow{{
		ID:        sessionID,
		Title:     openCodeTitle,
		Directory: workspaceDir,
		CreatedAt: 1700000100000,
		UpdatedAt: 1700000101000,
	}})

	userData, err := json.Marshal(map[string]any{
		"time": map[string]int64{"created": 1700000100000},
		"text": openCodeUserMessage,
	})
	if err != nil {
		t.Fatalf("marshal user message: %v", err)
	}
	assistantData, err := json.Marshal(map[string]any{
		"time":  map[string]int64{"created": 1700000101000},
		"model": map[string]string{"id": "opencode-test-model"},
		"content": []map[string]any{
			{"type": "text", "text": openCodeAssistantReply},
		},
	})
	if err != nil {
		t.Fatalf("marshal assistant message: %v", err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open OpenCode db: %v", err)
	}
	defer db.Close()
	// buildOpenCodeDB creates only the columns ListChatFiles reads. The parser
	// also selects the agent, model and token columns, so add them here.
	for _, statement := range []string{
		`ALTER TABLE session ADD COLUMN agent text`,
		`ALTER TABLE session ADD COLUMN model text`,
		`ALTER TABLE session ADD COLUMN cost real DEFAULT 0`,
		`ALTER TABLE session ADD COLUMN tokens_input integer DEFAULT 0`,
		`ALTER TABLE session ADD COLUMN tokens_output integer DEFAULT 0`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("alter OpenCode session table: %v", err)
		}
	}
	messages := []struct {
		id   string
		kind string
		seq  int
		at   int64
		data []byte
	}{
		{id: sessionID + "-user", kind: "user", seq: 1, at: 1700000100000, data: userData},
		{id: sessionID + "-assistant", kind: "assistant", seq: 2, at: 1700000101000, data: assistantData},
	}
	for _, message := range messages {
		if _, err := db.Exec(`INSERT INTO session_message
			(id, session_id, type, seq, time_created, time_updated, data)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			message.id, sessionID, message.kind, message.seq, message.at, message.at, string(message.data)); err != nil {
			t.Fatalf("insert %s message: %v", message.kind, err)
		}
	}

	return app, sessionID
}

func assertContains(t *testing.T, got, want, what string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("%s does not contain %q\n%s", what, want, got)
	}
}

func assertWrittenContrail(t *testing.T, outputPath, wantMessage string) {
	t.Helper()
	if outputPath == "" {
		t.Fatal("ProcessSingleFile returned an empty output path")
	}
	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read written contrail %q: %v", outputPath, err)
	}
	assertContains(t, string(content), wantMessage, "written contrail")
}

func TestPreviewChatFile_VSCode(t *testing.T) {
	app := newCharacterizationApp(t)

	preview, err := app.PreviewChatFile(vscodeFixture, "vscode")
	if err != nil {
		t.Fatalf("PreviewChatFile: %v", err)
	}
	assertContains(t, preview, vscodeKnownMessage, "VS Code preview")
	assertContains(t, preview, "- **Agent:** copilot", "VS Code preview")
}

func TestPreviewChatFile_ClaudeCode(t *testing.T) {
	app := newCharacterizationApp(t)

	preview, err := app.PreviewChatFile(claudeCodeFixture, "claudecode")
	if err != nil {
		t.Fatalf("PreviewChatFile: %v", err)
	}
	assertContains(t, preview, claudeCodeKnownMessage, "Claude Code preview")
	assertContains(t, preview, "- **Agent:** Claude Code", "Claude Code preview")
}

func TestPreviewChatFile_Cursor(t *testing.T) {
	app, composerID := cursorCharacterizationApp(t)

	preview, err := app.PreviewChatFile(composerID, "cursor")
	if err != nil {
		t.Fatalf("PreviewChatFile: %v", err)
	}
	assertContains(t, preview, cursorUserMessage, "Cursor preview")
	assertContains(t, preview, cursorAssistantReply, "Cursor preview")
	assertContains(t, preview, "- **Agent:** Cursor", "Cursor preview")
}

func TestPreviewChatFile_OpenCode(t *testing.T) {
	app, sessionID := openCodeCharacterizationApp(t)

	preview, err := app.PreviewChatFile(sessionID, "opencode")
	if err != nil {
		t.Fatalf("PreviewChatFile: %v", err)
	}
	assertContains(t, preview, openCodeUserMessage, "OpenCode preview")
	assertContains(t, preview, openCodeAssistantReply, "OpenCode preview")
	assertContains(t, preview, "- **Agent:** OpenCode", "OpenCode preview")
}

func TestPreviewChatFile_EmptySourceTypeMatchesVSCode(t *testing.T) {
	app := newCharacterizationApp(t)

	withVSCode, err := app.PreviewChatFile(vscodeFixture, "vscode")
	if err != nil {
		t.Fatalf("PreviewChatFile(vscode): %v", err)
	}
	withEmpty, err := app.PreviewChatFile(vscodeFixture, "")
	if err != nil {
		t.Fatalf("PreviewChatFile(empty): %v", err)
	}
	if withEmpty != withVSCode {
		t.Errorf("empty source type preview differs from vscode\ngot:\n%s\nwant:\n%s", withEmpty, withVSCode)
	}
	assertContains(t, withEmpty, vscodeKnownMessage, "empty source type preview")
}

func TestProcessSingleFile_VSCode(t *testing.T) {
	app := newCharacterizationApp(t)

	outputPath, err := app.ProcessSingleFile(vscodeFixture, "vscode", t.TempDir())
	if err != nil {
		t.Fatalf("ProcessSingleFile: %v", err)
	}
	assertWrittenContrail(t, outputPath, vscodeKnownMessage)
}

func TestProcessSingleFile_ClaudeCode(t *testing.T) {
	app := newCharacterizationApp(t)

	outputPath, err := app.ProcessSingleFile(claudeCodeFixture, "claudecode", t.TempDir())
	if err != nil {
		t.Fatalf("ProcessSingleFile: %v", err)
	}
	assertWrittenContrail(t, outputPath, claudeCodeKnownMessage)
}

func TestProcessSingleFile_Cursor(t *testing.T) {
	app, composerID := cursorCharacterizationApp(t)

	outputPath, err := app.ProcessSingleFile(composerID, "cursor", t.TempDir())
	if err != nil {
		t.Fatalf("ProcessSingleFile: %v", err)
	}
	assertWrittenContrail(t, outputPath, cursorUserMessage)
	assertContains(t, filepath.Base(outputPath), cursorTitle, "written contrail filename")
}

func TestProcessSingleFile_OpenCode(t *testing.T) {
	app, sessionID := openCodeCharacterizationApp(t)

	outputPath, err := app.ProcessSingleFile(sessionID, "opencode", t.TempDir())
	if err != nil {
		t.Fatalf("ProcessSingleFile: %v", err)
	}
	assertWrittenContrail(t, outputPath, openCodeUserMessage)
	assertContains(t, filepath.Base(outputPath), openCodeTitle, "written contrail filename")
}
