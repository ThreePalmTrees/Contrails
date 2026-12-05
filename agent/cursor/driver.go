package cursor

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"contrails/agent"
	"contrails/agent/fswatch"

	"github.com/fsnotify/fsnotify"
)

// sourceType is the agent source type string this driver reports to its
// ChangeHandler.
const sourceType = "cursor"

// Driver implements agent.AgentDriver for Cursor.
// It opens the Cursor SQLite state database read-only, discovers composer
// sessions whose file paths fall under the registered workspace, and writes
// contrail markdown files.
//
// Style: Verify Interface Compliance (go-style-guide.md)
var _ agent.AgentDriver = (*Driver)(nil)
var _ agent.SessionCatalog = (*Driver)(nil)

// Driver is the Cursor agent driver.
type Driver struct {
	// mu protects workspaceDirs and lastTimestamps.
	mu sync.Mutex
	// workspaceDirs maps workspacePath to the folder watched for it and the
	// number of registrations holding that folder. The entry is dropped when
	// the workspace's last registration goes.
	workspaceDirs map[string]*workspaceFolder
	watcher       *fswatch.Watcher

	// lastTimestamps tracks the lastUpdatedAt value (Unix ms) we last
	// processed for each composer ID. Used to skip unchanged sessions.
	lastTimestamps map[string]int64

	changeHandler agent.ChangeHandler
	logger        agent.Logger
}

// workspaceFolder is one workspace's watch directory and registration count.
type workspaceFolder struct {
	dir   string
	count int
}

// NewDriver creates a Cursor driver. handler receives database-change
// notifications; logger is used for non-fatal warnings.
func NewDriver(handler agent.ChangeHandler, logger agent.Logger) *Driver {
	d := &Driver{
		changeHandler:  handler,
		logger:         logger,
		workspaceDirs:  make(map[string]*workspaceFolder),
		lastTimestamps: make(map[string]int64),
	}
	d.watcher = fswatch.New(fswatch.Options{
		OnChange: func() {
			d.changeHandler.OnSourceChanged(sourceType)
		},
		Filter: func(_ *fswatch.Watcher, event fsnotify.Event) bool {
			return isCursorDBEvent(event)
		},
		Folders: func() []string {
			if dir := globalStorageDir(); dir != "" {
				return []string{dir}
			}
			return nil
		},
		Logger: logger,
		Name:   "Cursor",
	})
	return d
}

// Parser returns the Cursor session parser.
func (d *Driver) Parser() agent.SessionParser { return &Parser{} }

// Setup is a no-op for Cursor — no hooks or directories need to be created.
func (d *Driver) Setup(_ string) error { return nil }

// Teardown is a no-op for Cursor — no hooks need to be removed.
func (d *Driver) Teardown(_ string) error { return nil }

// Activate registers a workspace and adds its per-workspace state.vscdb
// directory to the file watcher. Registering the same workspace again only
// increments its count.
func (d *Driver) Activate(_, workspacePath, _ string) error {
	if workspacePath == "" {
		return nil
	}

	// Resolve the per-workspace watch directory outside the lock (I/O).
	watchDir := resolveWatchDir(workspacePath)

	d.mu.Lock()
	defer d.mu.Unlock()

	folder, ok := d.workspaceDirs[workspacePath]
	if !ok {
		folder = &workspaceFolder{dir: watchDir}
		d.workspaceDirs[workspacePath] = folder
	}
	folder.count++

	d.watcher.Register(workspacePath)
	if folder.dir != "" {
		d.watcher.Add(folder.dir)
	}

	return nil
}

// Deactivate drops one registration for a workspace. Its watch directory is
// removed only when the last registration goes. When no workspaces remain the
// watcher is stopped entirely.
func (d *Driver) Deactivate(workspacePath, _ string) {
	if workspacePath == "" {
		return
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	folder, ok := d.workspaceDirs[workspacePath]
	if !ok {
		return
	}

	if folder.dir != "" {
		d.watcher.Remove(folder.dir)
	}
	d.watcher.Unregister(workspacePath)

	folder.count--
	if folder.count == 0 {
		delete(d.workspaceDirs, workspacePath)
	}
}

// ListSessions lists the Cursor composers for the given workspace. A composer
// with no name falls back to a title taken from its first user bubble; one
// that still has no title is left out.
func (d *Driver) ListSessions(watchDir string) ([]agent.SessionSummary, error) {
	composers, err := ListComposers(watchDir)
	if err != nil {
		return nil, fmt.Errorf("cursor: listing composers: %w", err)
	}

	sessions := make([]agent.SessionSummary, 0, len(composers))
	for _, c := range composers {
		title := c.Name
		if title == "" {
			title = ExtractTitle(c.ID)
		}
		if title == "" {
			continue
		}
		sessions = append(sessions, agent.SessionSummary{
			ID:             c.ID,
			Title:          title,
			CreatedAt:      c.CreatedAt,
			LastActivityAt: c.LastUpdatedAt,
		})
	}
	return sessions, nil
}

// ProcessAll enumerates composer sessions for the given workspace,
// parses each one, and writes contrail markdown files to outputDir.
// Sessions whose lastUpdatedAt timestamp has not changed since the
// previous call are skipped to avoid redundant work.
func (d *Driver) ProcessAll(sourceDir, outputDir string, callbacks agent.ProcessCallbacks) (int, error) {
	if sourceDir == "" {
		return 0, fmt.Errorf("cursor: sourceDir (workspace path) must not be empty")
	}

	composers, err := ListComposers(sourceDir)
	if err != nil {
		return 0, fmt.Errorf("cursor: listing composers: %w", err)
	}

	total := len(composers)
	if total == 0 {
		return 0, nil
	}

	// Seed lastTimestamps for composers we haven't seen before.
	// Record their current timestamp so we only process future changes,
	// not replay old sessions on every app restart.
	d.mu.Lock()
	for _, c := range composers {
		if _, ok := d.lastTimestamps[c.ID]; !ok {
			d.lastTimestamps[c.ID] = c.LastUpdatedAt
		}
	}
	d.mu.Unlock()

	d.mu.Lock()
	timestamps := d.lastTimestamps
	d.mu.Unlock()

	parser := &Parser{}
	count := 0

	for i, c := range composers {
		composerID := c.ID
		if callbacks.OnProgress != nil {
			callbacks.OnProgress(i+1, total)
		}

		// Skip ignored chats (Cursor uses composer ID as filePath)
		if callbacks.ShouldSkip != nil && callbacks.ShouldSkip(composerID) {
			continue
		}

		// Skip sessions whose lastUpdatedAt hasn't changed.
		if prev, ok := timestamps[composerID]; ok && c.LastUpdatedAt <= prev {
			continue
		}

		start := time.Now()
		session, err := parser.ParseFile(composerID)
		if err != nil {
			agent.LogWarningf(d.logger, "Cursor: error parsing composer %s: %v", composerID[:8], err)
			continue
		}

		if len(session.Messages) == 0 {
			// Record the timestamp even for empty sessions so we don't
			// re-parse them on every tick.
			d.mu.Lock()
			d.lastTimestamps[composerID] = c.LastUpdatedAt
			d.mu.Unlock()
			continue
		}

		agent.ApplyContrailFilters(session, callbacks.Filters)

		outputPath, err := agent.WriteParsedSession(session, outputDir)
		if err != nil {
			agent.LogWarningf(d.logger, "Cursor: error writing contrail for %s: %v", composerID[:8], err)
			continue
		}

		// Record the timestamp after successful write.
		d.mu.Lock()
		d.lastTimestamps[composerID] = c.LastUpdatedAt
		d.mu.Unlock()

		count++
		if callbacks.OnFileProcessed != nil {
			callbacks.OnFileProcessed(filepath.Base(outputPath), time.Since(start).Milliseconds())
		}
	}

	return count, nil
}

// --- Watch folder resolution ---

// resolveWatchDir finds the workspaceStorage subdirectory for the given
// workspacePath and returns the directory containing its state.vscdb.
// Returns "" if the workspace is not found.
func resolveWatchDir(workspacePath string) string {
	entries, err := scanWorkspaceStorage()
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.workspacePath == workspacePath {
			return filepath.Dir(entry.dbPath)
		}
	}
	return ""
}

// globalStorageDir is defined in paths_darwin.go / paths_windows.go

// isCursorDBEvent reports whether an fsnotify event is a write to a
// state.vscdb file or its WAL companion.
func isCursorDBEvent(event fsnotify.Event) bool {
	if event.Op&(fsnotify.Write|fsnotify.Create) == 0 {
		return false
	}
	name := filepath.Base(event.Name)
	return strings.HasSuffix(name, "state.vscdb") ||
		strings.HasSuffix(name, "state.vscdb-wal")
}
