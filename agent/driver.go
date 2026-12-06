package agent

// ProcessCallbacks carries optional callback functions that the
// application layer passes to ProcessAll for progress reporting
// and per-file event emission.
type ProcessCallbacks struct {
	// OnProgress is called with (current, total) for each file
	// before processing begins. May be nil.
	OnProgress func(current, total int)

	// OnFileProcessed is called with the output filename and
	// processing duration after each file is successfully written.
	// May be nil.
	OnFileProcessed func(outputFileName string, durationMs int64)

	// ShouldSkip returns true if the given source file path should be
	// skipped during processing (e.g. because the chat is ignored).
	// May be nil (no files skipped).
	ShouldSkip func(filePath string) bool

	// OnSessionGone is called when a session this driver wrote is no longer
	// present. outputDir identifies the contrail folder to flag.
	// May be nil.
	OnSessionGone func(sessionID, outputDir string)

	// Filters controls which kinds of parsed content (thinking blocks,
	// tool calls, sub-agent content) are written to the contrail file.
	// Drivers apply these filters between parse and write.
	Filters ContrailFilters
}

// ChangeHandler is notified when an agent's underlying data store changes.
// Each store-backed driver calls it with its own source type so the
// application layer can process the matching projects without knowing which
// agent reported the change.
type ChangeHandler interface {
	// OnSourceChanged is called (from a background goroutine) whenever a
	// write is detected on the agent's data store. sourceType is the
	// agent's source type string (e.g. "opencode", "codex"). The
	// implementation is expected to be non-blocking or to manage its own
	// goroutine lifetime.
	OnSourceChanged(sourceType string)
}

// SessionSummary is one session of an agent whose sessions are addressed by
// id. Times are Unix milliseconds.
type SessionSummary struct {
	ID             string
	Title          string
	CreatedAt      int64
	LastActivityAt int64
}

// SessionCatalog is implemented by drivers whose sessions are listed by id
// rather than by scanning a directory. The application layer uses it to list
// chat files without switching on the agent type.
type SessionCatalog interface {
	// ListSessions returns the sessions under watchDir.
	ListSessions(watchDir string) ([]SessionSummary, error)
}

// AgentDriver encapsulates agent-specific lifecycle behavior.
// Each agent type (VS Code, Claude Code, OpenCode, etc.) implements
// this interface so that the application layer can manage projects
// without agent-type-specific branching.
//
// The application uses a driver registry (map of source type → driver)
// to dispatch lifecycle calls. Adding a new agent requires implementing
// this interface and registering it — no changes to existing code.
type AgentDriver interface {
	// Setup performs one-time initialization when a source of this type
	// is added to a project (e.g., installing hooks, creating directories).
	// Called once during AddProject.
	Setup(workspacePath string) error

	// Teardown cleans up when a source of this type is removed from
	// a project (e.g., uninstalling hooks). Called once during RemoveProject.
	Teardown(workspacePath string) error

	// Activate starts watching/listening for changes for a project.
	// Called on startup for active projects, when a project is added,
	// and when a paused project is resumed.
	Activate(projectID, workspacePath, watchDir string) error

	// Deactivate stops watching/listening for a project.
	// Called when a project is paused or removed.
	Deactivate(workspacePath, watchDir string)

	// ProcessAll processes all sessions in sourceDir and writes
	// contrail markdown files to outputDir. This is the "Process All Now"
	// path. Returns the number of sessions processed.
	ProcessAll(sourceDir, outputDir string, callbacks ProcessCallbacks) (int, error)

	// Parser returns the parser that turns one of this agent's session
	// files into a ParsedSession. The application layer calls it instead
	// of switching on the agent type.
	Parser() SessionParser
}
