package main

import (
	"contrails/agent"
	"contrails/agent/opencode"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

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

// TestListChatFiles_OpenCode pins what ListChatFiles returns for a project
// with one OpenCode source.
func TestListChatFiles_OpenCode(t *testing.T) {
	app := newTestApp(t)
	app.drivers[AgentSourceOpenCode] = opencode.NewDriver(app, app.logger)

	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspaceDir, 0755); err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	outputDir := filepath.Join(t.TempDir(), "output")
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		t.Fatalf("create output dir: %v", err)
	}

	const (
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
		openCodeParsedID   = "ses_parsed"
		openCodePartialID  = "ses_partial"
		openCodeUnparsedID = "ses_unparsed"
		openCodeUntitledID = "ses_untitled"
		openCodeIgnoredID  = "ses_ignored"
		openCodeCategoryID = "ses_category"
	)

	const categoryID = "category-1"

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
			{Type: AgentSourceOpenCode, WatchDir: workspaceDir},
		},
		IgnoredChats: map[string]string{
			openCodeIgnoredID: "Ignored session",
		},
		ChatCategories: map[string]string{
			openCodeCategoryID: categoryID,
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
			CategoryID:    categoryID,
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
