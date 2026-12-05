package main

import (
	"contrails/agent"
	"contrails/agent/cursor"
	"contrails/agent/opencode"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// cursorComposerRow is one entry of the allComposers array that Cursor stores
// in a workspace's state.vscdb.
type cursorComposerRow struct {
	ComposerID    string `json:"composerId"`
	Name          string `json:"name,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
	LastUpdatedAt int64  `json:"lastUpdatedAt"`
}

// cursorUserDir returns the directory Cursor calls "User" for the current OS.
// The test sets HOME, XDG_CONFIG_HOME and APPDATA to the same temporary
// directory, so each platform's resolution lands inside it.
func cursorUserDir(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Cursor", "User")
	}
	return filepath.Join(home, "Cursor", "User")
}

// buildCursorStorage creates one Cursor workspace and the global key-value
// database under the given User directory.
func buildCursorStorage(t *testing.T, userDir, workspacePath string, composers []cursorComposerRow, globalKV map[string]string) {
	t.Helper()

	workspaceDir := filepath.Join(userDir, "workspaceStorage", "workspace-hash")
	if err := os.MkdirAll(workspaceDir, 0755); err != nil {
		t.Fatalf("create workspaceStorage: %v", err)
	}
	workspaceJSON := fmt.Sprintf(`{"folder":"file://%s"}`, workspacePath)
	if err := os.WriteFile(filepath.Join(workspaceDir, "workspace.json"), []byte(workspaceJSON), 0644); err != nil {
		t.Fatalf("write workspace.json: %v", err)
	}

	payload, err := json.Marshal(struct {
		AllComposers []cursorComposerRow `json:"allComposers"`
	}{AllComposers: composers})
	if err != nil {
		t.Fatalf("marshal composer data: %v", err)
	}

	workspaceDB, err := sql.Open("sqlite", filepath.Join(workspaceDir, "state.vscdb"))
	if err != nil {
		t.Fatalf("open workspace state.vscdb: %v", err)
	}
	defer workspaceDB.Close()
	if _, err := workspaceDB.Exec(`CREATE TABLE ItemTable (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatalf("create ItemTable: %v", err)
	}
	if _, err := workspaceDB.Exec(`INSERT INTO ItemTable (key, value) VALUES (?, ?)`,
		"composer.composerData", string(payload)); err != nil {
		t.Fatalf("insert composer data: %v", err)
	}

	globalDir := filepath.Join(userDir, "globalStorage")
	if err := os.MkdirAll(globalDir, 0755); err != nil {
		t.Fatalf("create globalStorage: %v", err)
	}
	globalDB, err := sql.Open("sqlite", filepath.Join(globalDir, "state.vscdb"))
	if err != nil {
		t.Fatalf("open global state.vscdb: %v", err)
	}
	defer globalDB.Close()
	if _, err := globalDB.Exec(`CREATE TABLE cursorDiskKV (key TEXT PRIMARY KEY, value TEXT)`); err != nil {
		t.Fatalf("create cursorDiskKV: %v", err)
	}
	for key, value := range globalKV {
		if _, err := globalDB.Exec(`INSERT INTO cursorDiskKV (key, value) VALUES (?, ?)`, key, value); err != nil {
			t.Fatalf("insert cursorDiskKV %q: %v", key, err)
		}
	}
}

// openCodeSessionRow is one session table row used by the test.
type openCodeSessionRow struct {
	ID          string
	Title       string
	Directory   string
	CreatedAt   int64
	UpdatedAt   int64
	MessageTime int64 // newest message time_updated; 0 means no messages
}

// buildOpenCodeDB creates an OpenCode database with a session table and a
// session_message table.
func buildOpenCodeDB(t *testing.T, path string, sessions []openCodeSessionRow) {
	t.Helper()

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open OpenCode db: %v", err)
	}
	defer db.Close()

	statements := []string{
		`CREATE TABLE session (
			id text PRIMARY KEY,
			parent_id text,
			directory text NOT NULL,
			title text NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			time_archived integer
		)`,
		`CREATE TABLE session_message (
			id text PRIMARY KEY,
			session_id text NOT NULL,
			type text NOT NULL,
			seq integer NOT NULL,
			time_created integer NOT NULL,
			time_updated integer NOT NULL,
			data text NOT NULL
		)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("exec %q: %v", statement, err)
		}
	}

	for i, session := range sessions {
		if _, err := db.Exec(`INSERT INTO session
			(id, parent_id, directory, title, time_created, time_updated, time_archived)
			VALUES (?, NULL, ?, ?, ?, ?, NULL)`,
			session.ID, session.Directory, session.Title, session.CreatedAt, session.UpdatedAt); err != nil {
			t.Fatalf("insert session %q: %v", session.ID, err)
		}
		if session.MessageTime == 0 {
			continue
		}
		messageID := fmt.Sprintf("%s-message-%d", session.ID, i)
		if _, err := db.Exec(`INSERT INTO session_message
			(id, session_id, type, seq, time_created, time_updated, data)
			VALUES (?, ?, 'user', 1, ?, ?, '{}')`,
			messageID, session.ID, session.MessageTime, session.MessageTime); err != nil {
			t.Fatalf("insert message for %q: %v", session.ID, err)
		}
	}
}

// writeContrail writes an output .md file whose header names the session and
// sets its modification time to mtimeUnixMilli.
func writeContrail(t *testing.T, outputDir, sessionID string, mtimeUnixMilli int64) {
	t.Helper()

	path := filepath.Join(outputDir, sessionID+".md")
	body := fmt.Sprintf("- **Session ID:** `%s`\n\nBody.\n", sessionID)
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatalf("write contrail %q: %v", sessionID, err)
	}
	mtime := time.UnixMilli(mtimeUnixMilli)
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("set mtime on %q: %v", sessionID, err)
	}
}

// TestListChatFiles_CursorAndOpenCode pins what ListChatFiles returns for a
// project with one Cursor source and one OpenCode source.
func TestListChatFiles_CursorAndOpenCode(t *testing.T) {
	app := newTestApp(t)
	app.drivers[AgentSourceCursor] = cursor.NewDriver(app, app.logger)
	app.drivers[AgentSourceOpenCode] = opencode.NewDriver(app, app.logger)

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)

	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspaceDir, 0755); err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	outputDir := filepath.Join(t.TempDir(), "output")
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		t.Fatalf("create output dir: %v", err)
	}

	const (
		cursorParsedLast   = int64(1700000009000)
		cursorPartialLast  = int64(1700000008000)
		cursorUnparsedLast = int64(1700000007000)
		cursorFallbackLast = int64(1700000006000)
		cursorUntitledLast = int64(1700000005000)
		cursorIgnoredLast  = int64(1700000004000)
		cursorCategoryLast = int64(1700000003000)
		cursorParsedMD     = int64(1700000010000)
		cursorPartialMD    = int64(1700000007000)

		openCodeParsedActivity   = int64(1700000110000)
		openCodePartialActivity  = int64(1700000109000)
		openCodeUnparsedActivity = int64(1700000108000)
		openCodeUntitledActivity = int64(1700000107000)
		openCodeIgnoredActivity  = int64(1700000106000)
		openCodeCategoryActivity = int64(1700000105000)
		openCodeParsedMD         = int64(1700000115000)
		openCodePartialMD        = int64(1700000108000)
	)

	const (
		cursorParsedID   = "aaaaaaaa-0000-0000-0000-000000000001"
		cursorPartialID  = "aaaaaaaa-0000-0000-0000-000000000002"
		cursorUnparsedID = "aaaaaaaa-0000-0000-0000-000000000003"
		cursorFallbackID = "aaaaaaaa-0000-0000-0000-000000000004"
		cursorUntitledID = "aaaaaaaa-0000-0000-0000-000000000005"
		cursorIgnoredID  = "aaaaaaaa-0000-0000-0000-000000000006"
		cursorCategoryID = "aaaaaaaa-0000-0000-0000-000000000007"

		openCodeParsedID   = "ses_parsed"
		openCodePartialID  = "ses_partial"
		openCodeUnparsedID = "ses_unparsed"
		openCodeUntitledID = "ses_untitled"
		openCodeIgnoredID  = "ses_ignored"
		openCodeCategoryID = "ses_category"
	)

	const (
		cursorFallbackBubble = "bbbbbbbb-0000-0000-0000-000000000001"
		cursorCategoryID_    = "category-1"
	)

	buildCursorStorage(t, cursorUserDir(home), workspaceDir, []cursorComposerRow{
		{ComposerID: cursorParsedID, Name: "Parsed composer", CreatedAt: 1700000000000, LastUpdatedAt: cursorParsedLast},
		{ComposerID: cursorPartialID, Name: "Partial composer", CreatedAt: 1700000001000, LastUpdatedAt: cursorPartialLast},
		{ComposerID: cursorUnparsedID, Name: "Unparsed composer", CreatedAt: 1700000002000, LastUpdatedAt: cursorUnparsedLast},
		{ComposerID: cursorFallbackID, CreatedAt: 1700000003000, LastUpdatedAt: cursorFallbackLast},
		{ComposerID: cursorUntitledID, CreatedAt: 1700000004000, LastUpdatedAt: cursorUntitledLast},
		{ComposerID: cursorIgnoredID, Name: "Ignored composer", CreatedAt: 1700000005000, LastUpdatedAt: cursorIgnoredLast},
		{ComposerID: cursorCategoryID, Name: "Categorized composer", CreatedAt: 1700000006000, LastUpdatedAt: cursorCategoryLast},
	}, map[string]string{
		"composerData:" + cursorFallbackID:                          `{"name":"","fullConversationHeadersOnly":[{"bubbleId":"` + cursorFallbackBubble + `","type":1}]}`,
		"bubbleId:" + cursorFallbackID + ":" + cursorFallbackBubble: `{"text":"Fallback title from bubble"}`,
	})

	openCodeDB := filepath.Join(t.TempDir(), "opencode.db")
	t.Setenv("OPENCODE_DB", openCodeDB)
	buildOpenCodeDB(t, openCodeDB, []openCodeSessionRow{
		{ID: openCodeParsedID, Title: "Parsed session", Directory: workspaceDir, CreatedAt: 1700000100000, UpdatedAt: 1700000100000, MessageTime: openCodeParsedActivity},
		{ID: openCodePartialID, Title: "Partial session", Directory: workspaceDir, CreatedAt: 1700000101000, UpdatedAt: 1700000101000, MessageTime: openCodePartialActivity},
		{ID: openCodeUnparsedID, Title: "Unparsed session", Directory: workspaceDir, CreatedAt: 1700000102000, UpdatedAt: 1700000102000, MessageTime: openCodeUnparsedActivity},
		{ID: openCodeUntitledID, Title: "", Directory: workspaceDir, CreatedAt: 1700000103000, UpdatedAt: openCodeUntitledActivity},
		{ID: openCodeIgnoredID, Title: "Ignored session", Directory: workspaceDir, CreatedAt: 1700000104000, UpdatedAt: 1700000104000, MessageTime: openCodeIgnoredActivity},
		{ID: openCodeCategoryID, Title: "Categorized session", Directory: workspaceDir, CreatedAt: 1700000105000, UpdatedAt: 1700000105000, MessageTime: openCodeCategoryActivity},
	})

	writeContrail(t, outputDir, cursorParsedID, cursorParsedMD)
	writeContrail(t, outputDir, cursorPartialID, cursorPartialMD)
	writeContrail(t, outputDir, openCodeParsedID, openCodeParsedMD)
	writeContrail(t, outputDir, openCodePartialID, openCodePartialMD)

	const projectID = "project-1"
	err := app.SaveProjects([]Project{{
		ID:            projectID,
		Name:          "Characterization project",
		OutputDir:     outputDir,
		Active:        true,
		WorkspacePath: workspaceDir,
		Sources: []AgentSource{
			{Type: AgentSourceCursor, WatchDir: workspaceDir},
			{Type: AgentSourceOpenCode, WatchDir: workspaceDir},
		},
		IgnoredChats: map[string]string{
			cursorIgnoredID:   "Ignored composer",
			openCodeIgnoredID: "Ignored session",
		},
		ChatCategories: map[string]string{
			cursorCategoryID:   cursorCategoryID_,
			openCodeCategoryID: cursorCategoryID_,
		},
	}})
	if err != nil {
		t.Fatalf("SaveProjects: %v", err)
	}

	got, err := app.ListChatFiles(projectID)
	if err != nil {
		t.Fatalf("ListChatFiles: %v", err)
	}

	want := []ChatFileInfo{
		{
			FileName:        cursorParsedID,
			FilePath:        cursorParsedID,
			SourceType:      string(AgentSourceCursor),
			Parsed:          true,
			PartiallyParsed: false,
			Title:           "Parsed composer",
			LastMessageAt:   agent.FormatTimestamp(cursorParsedLast),
			ProcessedAt:     cursorParsedMD,
			CreatedAt:       1700000000000,
		},
		{
			FileName:        cursorPartialID,
			FilePath:        cursorPartialID,
			SourceType:      string(AgentSourceCursor),
			Parsed:          false,
			PartiallyParsed: true,
			Title:           "Partial composer",
			LastMessageAt:   agent.FormatTimestamp(cursorPartialLast),
			ProcessedAt:     cursorPartialMD,
			CreatedAt:       1700000001000,
		},
		{
			FileName:      cursorUnparsedID,
			FilePath:      cursorUnparsedID,
			SourceType:    string(AgentSourceCursor),
			Title:         "Unparsed composer",
			LastMessageAt: agent.FormatTimestamp(cursorUnparsedLast),
			CreatedAt:     1700000002000,
		},
		{
			FileName:      cursorFallbackID,
			FilePath:      cursorFallbackID,
			SourceType:    string(AgentSourceCursor),
			Title:         "Fallback title from bubble",
			LastMessageAt: agent.FormatTimestamp(cursorFallbackLast),
			CreatedAt:     1700000003000,
		},
		{
			FileName:      cursorIgnoredID,
			FilePath:      cursorIgnoredID,
			SourceType:    string(AgentSourceCursor),
			Title:         "Ignored composer",
			LastMessageAt: agent.FormatTimestamp(cursorIgnoredLast),
			CreatedAt:     1700000005000,
			Ignored:       true,
		},
		{
			FileName:      cursorCategoryID,
			FilePath:      cursorCategoryID,
			SourceType:    string(AgentSourceCursor),
			Title:         "Categorized composer",
			LastMessageAt: agent.FormatTimestamp(cursorCategoryLast),
			CreatedAt:     1700000006000,
			CategoryID:    cursorCategoryID_,
		},
		{
			FileName:        openCodeParsedID,
			FilePath:        openCodeParsedID,
			SourceType:      string(AgentSourceOpenCode),
			Parsed:          true,
			PartiallyParsed: false,
			Title:           "Parsed session",
			LastMessageAt:   agent.FormatTimestamp(openCodeParsedActivity),
			ProcessedAt:     openCodeParsedMD,
			CreatedAt:       1700000100000,
		},
		{
			FileName:        openCodePartialID,
			FilePath:        openCodePartialID,
			SourceType:      string(AgentSourceOpenCode),
			Parsed:          false,
			PartiallyParsed: true,
			Title:           "Partial session",
			LastMessageAt:   agent.FormatTimestamp(openCodePartialActivity),
			ProcessedAt:     openCodePartialMD,
			CreatedAt:       1700000101000,
		},
		{
			FileName:      openCodeUnparsedID,
			FilePath:      openCodeUnparsedID,
			SourceType:    string(AgentSourceOpenCode),
			Title:         "Unparsed session",
			LastMessageAt: agent.FormatTimestamp(openCodeUnparsedActivity),
			CreatedAt:     1700000102000,
		},
		{
			FileName:      openCodeUntitledID,
			FilePath:      openCodeUntitledID,
			SourceType:    string(AgentSourceOpenCode),
			Title:         agent.FormatTimestamp(1700000103000),
			LastMessageAt: agent.FormatTimestamp(openCodeUntitledActivity),
			CreatedAt:     1700000103000,
		},
		{
			FileName:      openCodeIgnoredID,
			FilePath:      openCodeIgnoredID,
			SourceType:    string(AgentSourceOpenCode),
			Title:         "Ignored session",
			LastMessageAt: agent.FormatTimestamp(openCodeIgnoredActivity),
			CreatedAt:     1700000104000,
			Ignored:       true,
		},
		{
			FileName:      openCodeCategoryID,
			FilePath:      openCodeCategoryID,
			SourceType:    string(AgentSourceOpenCode),
			Title:         "Categorized session",
			LastMessageAt: agent.FormatTimestamp(openCodeCategoryActivity),
			CreatedAt:     1700000105000,
			CategoryID:    cursorCategoryID_,
		},
	}

	if !reflect.DeepEqual(got, want) {
		if len(got) != len(want) {
			t.Fatalf("len(ListChatFiles) = %d, want %d\ngot:  %+v", len(got), len(want), got)
		}
		for i := range want {
			if !reflect.DeepEqual(got[i], want[i]) {
				t.Errorf("files[%d] = %+v\nwant %+v", i, got[i], want[i])
			}
		}
	}
}
