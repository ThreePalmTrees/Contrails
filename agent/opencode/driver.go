package opencode

import (
	"database/sql"
	"fmt"
	"os"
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
const sourceType = "opencode"

// Driver implements agent.AgentDriver for OpenCode.
//
// The OpenCode database is global — one file holds every project's sessions
// — so a single file watcher serves all registered projects, and
// Activate/Deactivate only count projects.
//
// Style: Verify Interface Compliance (go-style-guide.md)
var _ agent.AgentDriver = (*Driver)(nil)
var _ agent.SessionCatalog = (*Driver)(nil)

// Driver is the OpenCode agent driver.
type Driver struct {
	// mu protects lastTimestamps.
	mu sync.Mutex
	// watcher watches the global OpenCode data directory once for every
	// registered project.
	watcher *fswatch.Watcher

	// lastTimestamps tracks the lastActivityAt value (Unix ms) processed
	// for each session ID. Used to skip unchanged sessions.
	lastTimestamps map[string]int64

	changeHandler agent.ChangeHandler
	logger        agent.Logger
}

// NewDriver creates an OpenCode driver. handler receives database-change
// notifications; logger is used for non-fatal warnings.
func NewDriver(handler agent.ChangeHandler, logger agent.Logger) *Driver {
	d := &Driver{
		changeHandler:  handler,
		logger:         logger,
		lastTimestamps: make(map[string]int64),
	}
	var memoryWarn sync.Once
	d.watcher = fswatch.New(fswatch.Options{
		OnChange: func() {
			d.changeHandler.OnSourceChanged(sourceType)
		},
		Filter: func(_ *fswatch.Watcher, event fsnotify.Event) bool {
			return isOpenCodeDBEvent(event) ||
				isOpenCodeDBOverrideEvent(event, openCodeDBOverrideBase())
		},
		Folders: func() []string {
			override := os.Getenv("OPENCODE_DB")
			if override == ":memory:" {
				memoryWarn.Do(func() {
					agent.LogWarningf(logger, "OpenCode: OPENCODE_DB is :memory:, database changes are not watched")
				})
				return nil
			}
			if override != "" {
				path, err := dbPath()
				if err != nil {
					agent.LogWarningf(logger, "OpenCode: cannot resolve database path: %v", err)
					return nil
				}
				return []string{filepath.Dir(path)}
			}
			dir, err := dataDir()
			if err != nil {
				agent.LogWarningf(logger, "OpenCode: cannot resolve data directory: %v", err)
				return nil
			}
			return []string{dir}
		},
		Logger: logger,
		Name:   "OpenCode",
	})
	return d
}

// Parser returns the OpenCode session parser.
func (d *Driver) Parser() agent.SessionParser { return &Parser{} }

// Setup is a no-op for OpenCode — it has no hook system.
func (d *Driver) Setup(_ string) error { return nil }

// Teardown is a no-op for OpenCode — it has no hook system.
func (d *Driver) Teardown(_ string) error { return nil }

// Activate registers a project directory and starts the database watcher on
// the first registration. Registering the same directory again only
// increments its count. The watcher is global, so workspacePath only selects
// which directory this project reads; it is never watched itself.
func (d *Driver) Activate(_, workspacePath, _ string) error {
	if workspacePath == "" {
		return nil
	}

	d.watcher.Register(workspacePath)

	return nil
}

// Deactivate drops one registration for a project directory. When no
// projects remain the watcher is stopped entirely.
func (d *Driver) Deactivate(workspacePath, _ string) {
	if workspacePath == "" {
		return
	}

	d.watcher.Unregister(workspacePath)
}

// ListSessions lists the OpenCode sessions for the given directory. A session
// with no title falls back to its creation time.
func (d *Driver) ListSessions(watchDir string) ([]agent.SessionSummary, error) {
	sessions, err := ListSessions(watchDir)
	if err != nil {
		return nil, fmt.Errorf("opencode: listing sessions: %w", err)
	}

	summaries := make([]agent.SessionSummary, 0, len(sessions))
	for _, s := range sessions {
		title := s.Title
		if title == "" {
			title = agent.FormatTimestamp(s.CreatedAt)
		}
		summaries = append(summaries, agent.SessionSummary{
			ID:             s.ID,
			Title:          title,
			CreatedAt:      s.CreatedAt,
			LastActivityAt: s.LastActivityAt,
		})
	}
	return summaries, nil
}

// ProcessAll enumerates sessions for the given directory, parses each one,
// and writes contrail markdown files to outputDir. Sessions whose latest
// message time has not changed since the previous call are skipped.
func (d *Driver) ProcessAll(sourceDir, outputDir string, callbacks agent.ProcessCallbacks) (int, error) {
	if sourceDir == "" {
		return 0, fmt.Errorf("opencode: sourceDir (directory) must not be empty")
	}

	db, err := openDB()
	if err != nil {
		return 0, fmt.Errorf("opencode: opening database: %w", err)
	}
	defer db.Close()

	return d.processAll(db, sourceDir, outputDir, callbacks)
}

// processAll is the testable core of ProcessAll: it accepts an already-open
// *sql.DB so tests can supply an in-memory database.
func (d *Driver) processAll(db *sql.DB, sourceDir, outputDir string, callbacks agent.ProcessCallbacks) (int, error) {
	sessions, err := listSessions(db, sourceDir)
	if err != nil {
		return 0, fmt.Errorf("opencode: listing sessions: %w", err)
	}

	total := len(sessions)
	if total == 0 {
		return 0, nil
	}

	count := 0

	for i, info := range sessions {
		if callbacks.OnProgress != nil {
			callbacks.OnProgress(i+1, total)
		}

		// Skip ignored chats (the session ID is the "file path" here).
		if callbacks.ShouldSkip != nil && callbacks.ShouldSkip(info.ID) {
			continue
		}

		// Skip sessions whose latest message time hasn't changed.
		d.mu.Lock()
		prev, seen := d.lastTimestamps[info.ID]
		d.mu.Unlock()
		if seen && info.LastActivityAt <= prev {
			continue
		}

		start := time.Now()
		// parseSession is the Parser's testable core; using it directly
		// keeps this loop on one connection (ParseFile would reopen the
		// database for every session).
		session, err := parseSession(db, info.ID)
		if err != nil {
			agent.LogWarningf(d.logger, "OpenCode: error parsing session %s: %v", info.ID, err)
			continue
		}

		if len(session.Messages) == 0 {
			// Record the timestamp even for empty sessions so we don't
			// re-parse them on every tick.
			d.recordTimestamp(info.ID, info.LastActivityAt)
			continue
		}

		agent.ApplyContrailFilters(session, callbacks.Filters)

		outputPath, err := agent.WriteParsedSession(session, outputDir)
		if err != nil {
			agent.LogWarningf(d.logger, "OpenCode: error writing contrail for %s: %v", info.ID, err)
			continue
		}

		// Record the timestamp after successful write.
		d.recordTimestamp(info.ID, info.LastActivityAt)

		count++
		if callbacks.OnFileProcessed != nil {
			callbacks.OnFileProcessed(filepath.Base(outputPath), time.Since(start).Milliseconds())
		}
	}

	return count, nil
}

// recordTimestamp stores the last activity time processed for a session.
func (d *Driver) recordTimestamp(sessionID string, timestamp int64) {
	d.mu.Lock()
	d.lastTimestamps[sessionID] = timestamp
	d.mu.Unlock()
}

// isOpenCodeDBEvent reports whether an fsnotify event is a write to an
// OpenCode database file or one of its WAL sidecars. Channel-suffixed
// builds write opencode-<channel>.db{,-wal,-shm}, so matching only
// opencode.db would starve on those channels.
func isOpenCodeDBEvent(event fsnotify.Event) bool {
	if event.Op&(fsnotify.Write|fsnotify.Create) == 0 {
		return false
	}
	name := filepath.Base(event.Name)
	for _, suffix := range []string{".db", ".db-wal", ".db-shm"} {
		if strings.HasPrefix(name, "opencode") && strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// openCodeDBOverrideBase returns the base name of the database named by
// OPENCODE_DB, or "" when the override is absent or in-memory. A relative
// override is resolved through dbPath so its subfolder is included.
func openCodeDBOverrideBase() string {
	if os.Getenv("OPENCODE_DB") == "" {
		return ""
	}
	path, err := dbPath()
	if err != nil || path == ":memory:" {
		return ""
	}
	return filepath.Base(path)
}

// isOpenCodeDBOverrideEvent reports whether an fsnotify event is a write to
// the database named by OPENCODE_DB or one of its WAL sidecars. That database
// can have any name, so its base name is matched exactly rather than by the
// opencode prefix used inside the data directory.
func isOpenCodeDBOverrideEvent(event fsnotify.Event, base string) bool {
	if base == "" || event.Op&(fsnotify.Write|fsnotify.Create) == 0 {
		return false
	}
	name := filepath.Base(event.Name)
	return name == base || name == base+"-wal" || name == base+"-shm"
}
