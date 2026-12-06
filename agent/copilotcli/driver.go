// This file is the Copilot CLI agent driver: it watches the CLI store, lists
// projects and sessions, and writes contrails with per-session skipping.

package copilotcli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"contrails/agent"
	"contrails/agent/fswatch"
	"contrails/agent/seen"

	"github.com/fsnotify/fsnotify"
)

// sourceType is the agent source type this driver reports to its
// ChangeHandler.
const sourceType = "copilotcli"

// Driver implements agent.AgentDriver and agent.SessionCatalog for the
// Copilot CLI.
var _ agent.AgentDriver = (*Driver)(nil)
var _ agent.SessionCatalog = (*Driver)(nil)

// processKey identifies one ProcessAll run.
type processKey struct {
	sourceDir string
	outputDir string
}

// signatureKey identifies one session's last written signature.
type signatureKey struct {
	outputDir string
	sessionID string
}

// runState is one project's running flag and its pending rerun marker.
type runState struct {
	running bool
	rerun   bool
}

// Driver is the Copilot CLI agent driver. One watcher serves every project;
// the project's watch directory only selects which sessions ProcessAll lists.
type Driver struct {
	store   Store
	parser  *Parser
	scanner *scanner

	changeHandler agent.ChangeHandler
	logger        agent.Logger
	seen          *seen.Set

	mu             sync.Mutex
	watcher        *fswatch.Watcher
	window         map[string]bool
	lastSignatures map[signatureKey]string
	runs           map[processKey]*runState
	active         map[string]int
	checkStarted   bool
	lastCheck      string

	// Test seams: the clock, timings and run hooks.
	now           func() time.Time
	debounce      time.Duration
	checkInterval time.Duration
	runStart      func()
	beforeParse   func()
}

// NewDriver creates a Copilot CLI driver. seenFile persists the session ids
// this driver wrote per output folder; an empty path keeps them in memory
// only. handler receives store-change notifications; logger is used for
// non-fatal warnings.
func NewDriver(store Store, seenFile string, handler agent.ChangeHandler, logger agent.Logger) *Driver {
	driver := &Driver{
		store:          store,
		parser:         NewParser(store),
		scanner:        newScanner(store),
		changeHandler:  handler,
		logger:         logger,
		seen:           seen.Open("Copilot CLI", seenFile, store.root, logger),
		window:         make(map[string]bool),
		lastSignatures: make(map[signatureKey]string),
		runs:           make(map[processKey]*runState),
		active:         make(map[string]int),
		now:            time.Now,
		debounce:       2 * time.Second,
		checkInterval:  time.Minute,
	}
	return driver
}

// Parser returns the shared Copilot CLI session parser.
func (d *Driver) Parser() agent.SessionParser { return d.parser }

// Setup is a no-op for the Copilot CLI.
func (d *Driver) Setup(_ string) error { return nil }

// Teardown is a no-op for the Copilot CLI.
func (d *Driver) Teardown(_ string) error { return nil }

// BrowseProjects returns one entry per working directory with sessions.
func (d *Driver) BrowseProjects() ([]ScannedProject, error) {
	return d.scanner.browseProjects()
}

// ListSessions lists the sessions whose cwd is watchDir.
func (d *Driver) ListSessions(watchDir string) ([]agent.SessionSummary, error) {
	summaries, err := d.scanner.sessionSummaries(watchDir)
	if err != nil {
		return nil, fmt.Errorf("copilotcli: listing sessions: %w", err)
	}
	return summaries, nil
}

// presentSessionIDs returns the ids of session folders that have an event
// log.
func (d *Driver) presentSessionIDs() (map[string]bool, error) {
	sessions, err := d.scanner.scan()
	if err != nil {
		return nil, err
	}
	present := make(map[string]bool, len(sessions))
	for _, session := range sessions {
		present[session.id] = true
	}
	return present, nil
}

// sweepSeen reports and drops ids this output folder wrote that the store no
// longer has. It skips the sweep when session-state/ is missing or the scan
// fails.
func (d *Driver) sweepSeen(outputDir string, onGone func(string, string)) {
	info, err := os.Stat(d.store.sessionsDir())
	if err != nil || !info.IsDir() {
		return
	}
	present, err := d.presentSessionIDs()
	if err != nil {
		return
	}
	d.seen.Sweep(d.store.root, outputDir, present, onGone)
}

// Activate registers a project's watch directory and starts the store
// watcher on the first registration.
func (d *Driver) Activate(_, _, watchDir string) error {
	if watchDir == "" {
		return nil
	}

	d.mu.Lock()
	if d.activeCountLocked() == 0 {
		d.checkStarted = false
		d.lastCheck = ""
	}
	d.active[watchDir]++
	d.mu.Unlock()

	d.ensureWatcher().Register(watchDir)
	d.reconcileWindow()
	return nil
}

// Deactivate drops one registration for a project's watch directory.
func (d *Driver) Deactivate(_, watchDir string) {
	if watchDir == "" {
		return
	}

	d.mu.Lock()
	if count := d.active[watchDir]; count > 1 {
		d.active[watchDir] = count - 1
	} else {
		delete(d.active, watchDir)
	}
	watcher := d.watcher
	d.mu.Unlock()

	if watcher != nil {
		watcher.Unregister(watchDir)
	}
}

// ensureWatcher creates the shared watcher once.
func (d *Driver) ensureWatcher() *fswatch.Watcher {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.watcher != nil {
		return d.watcher
	}
	d.watcher = fswatch.New(fswatch.Options{
		Debounce: d.debounce,
		OnChange: func() {
			if d.changeHandler != nil {
				d.changeHandler.OnSourceChanged(sourceType)
			}
		},
		Filter: d.filterEvent,
		Folders: func() []string {
			return []string{d.store.root, d.store.sessionsDir()}
		},
		Interval: d.checkInterval,
		Check:    d.check,
		Logger:   d.logger,
		Name:     "Copilot CLI",
	})
	return d.watcher
}

// activeCountLocked returns the number of project registrations.
func (d *Driver) activeCountLocked() int {
	total := 0
	for _, count := range d.active {
		total += count
	}
	return total
}

// desiredWindow returns the session folders whose event log changed in the
// last two days.
func (d *Driver) desiredWindow(now time.Time) map[string]bool {
	cutoff := now.AddDate(0, 0, -2)
	desired := make(map[string]bool)
	entries, err := os.ReadDir(d.store.sessionsDir())
	if err != nil {
		return desired
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		info, err := os.Stat(d.store.eventsFile(entry.Name()))
		if err != nil || info.IsDir() || info.ModTime().Before(cutoff) {
			continue
		}
		desired[d.store.sessionDir(entry.Name())] = true
	}
	return desired
}

// reconcileWindow makes the watcher's counted folders match the recent
// window.
func (d *Driver) reconcileWindow() {
	now := time.Now
	if d.now != nil {
		now = d.now
	}
	desired := d.desiredWindow(now())

	watcher := d.ensureWatcher()
	d.mu.Lock()
	defer d.mu.Unlock()

	for dir := range d.window {
		if !desired[dir] {
			watcher.Remove(dir)
			delete(d.window, dir)
		}
	}
	for dir := range desired {
		if !d.window[dir] {
			d.window[dir] = true
			watcher.Add(dir)
		}
	}
}

// filterEvent accepts new session folders and writes to a session's event
// log or workspace file. Everything else, including the store's side files,
// is ignored.
func (d *Driver) filterEvent(w *fswatch.Watcher, event fsnotify.Event) bool {
	name := filepath.Clean(event.Name)
	sessionsDir := filepath.Clean(d.store.sessionsDir())

	if filepath.Dir(name) == sessionsDir {
		info, err := os.Stat(name)
		if err != nil || !info.IsDir() || event.Op&fsnotify.Create == 0 {
			return false
		}
		d.mu.Lock()
		if !d.window[name] {
			d.window[name] = true
			w.Add(name)
		}
		d.mu.Unlock()
		return true
	}

	if filepath.Dir(filepath.Dir(name)) != sessionsDir {
		return false
	}
	switch filepath.Base(name) {
	case eventsFileName, workspaceFileName:
		return true
	}
	return false
}

// check reconciles the window and reports whether the store changed. The
// first check after start always reports a change.
func (d *Driver) check() bool {
	d.reconcileWindow()

	signature, err := d.storeSignature()
	if err != nil {
		d.logWarningf("store signature: %v", err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.checkStarted {
		d.checkStarted = true
		d.lastCheck = signature
		return true
	}
	if signature == d.lastCheck {
		return false
	}
	d.lastCheck = signature
	return true
}

// storeSignature covers every session's event log and workspace file.
func (d *Driver) storeSignature() (string, error) {
	root := d.store.sessionsDir()
	var entries []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		switch entry.Name() {
		case eventsFileName, workspaceFileName:
		default:
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		entries = append(entries, signatureEntry(path, info.Size(), info.ModTime()))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("copilotcli: signature %s: %w", root, err)
	}
	sort.Strings(entries)
	return strings.Join(entries, "\n"), nil
}

// signatureEntry is one file's path, size and mtime in a comparable string.
func signatureEntry(path string, size int64, modTime time.Time) string {
	return fmt.Sprintf("%s\x00%d\x00%d", path, size, modTime.UnixNano())
}

// ProcessAll writes every changed session under sourceDir to outputDir.
func (d *Driver) ProcessAll(sourceDir, outputDir string, callbacks agent.ProcessCallbacks) (int, error) {
	if sourceDir == "" {
		return 0, fmt.Errorf("copilotcli: sourceDir (workspace) must not be empty")
	}

	key := processKey{sourceDir: sourceDir, outputDir: outputDir}
	d.mu.Lock()
	state := d.runs[key]
	if state == nil {
		state = &runState{}
		d.runs[key] = state
	}
	if state.running {
		state.rerun = true
		d.mu.Unlock()
		return 0, nil
	}
	state.running = true
	d.mu.Unlock()

	total := 0
	for {
		count, err := d.processOnce(sourceDir, outputDir, callbacks)
		total += count
		if err != nil {
			d.finishRun(key)
			return total, err
		}

		d.mu.Lock()
		if state.rerun {
			state.rerun = false
			d.mu.Unlock()
			continue
		}
		delete(d.runs, key)
		d.mu.Unlock()
		return total, nil
	}
}

// finishRun clears one project's running flag.
func (d *Driver) finishRun(key processKey) {
	d.mu.Lock()
	delete(d.runs, key)
	d.mu.Unlock()
}

// processOnce lists and processes sessions one time.
func (d *Driver) processOnce(sourceDir, outputDir string, callbacks agent.ProcessCallbacks) (int, error) {
	if d.runStart != nil {
		d.runStart()
	}

	sessions, err := d.scanner.listSessions(sourceDir)
	if err != nil {
		return 0, fmt.Errorf("copilotcli: listing sessions: %w", err)
	}

	total := len(sessions)
	count := 0
	for i, info := range sessions {
		if callbacks.OnProgress != nil {
			callbacks.OnProgress(i+1, total)
		}
		if callbacks.ShouldSkip != nil && callbacks.ShouldSkip(info.id) {
			continue
		}

		key := signatureKey{outputDir: outputDir, sessionID: info.id}
		d.mu.Lock()
		previous, seen := d.lastSignatures[key]
		d.mu.Unlock()
		if seen && previous == info.signature {
			continue
		}

		if d.beforeParse != nil {
			d.beforeParse()
		}

		start := time.Now()
		session, err := d.parser.parsePath(info.path)
		if err != nil {
			d.logWarningf("error parsing session %s: %v", info.id, err)
			continue
		}
		if len(session.Messages) == 0 {
			d.recordSignature(key, info.signature)
			continue
		}

		agent.ApplyContrailFilters(session, callbacks.Filters)
		outputPath, err := agent.WriteParsedSession(session, outputDir)
		if err != nil {
			d.logWarningf("error writing contrail for %s: %v", info.id, err)
			continue
		}

		d.recordSignature(key, info.signature)
		d.seen.Record(d.store.root, outputDir, info.id)
		count++
		if callbacks.OnFileProcessed != nil {
			callbacks.OnFileProcessed(filepath.Base(outputPath), time.Since(start).Milliseconds())
		}
	}

	d.sweepSeen(outputDir, callbacks.OnSessionGone)
	d.seen.Save()
	return count, nil
}

// recordSignature stores the signature written for one output folder.
func (d *Driver) recordSignature(key signatureKey, signature string) {
	d.mu.Lock()
	d.lastSignatures[key] = signature
	d.mu.Unlock()
}

// logWarningf logs through the configured logger, if any.
func (d *Driver) logWarningf(format string, args ...interface{}) {
	if d.logger == nil {
		return
	}
	agent.LogWarningf(d.logger, "Copilot CLI: "+format, args...)
}
