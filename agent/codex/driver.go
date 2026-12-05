// This file is the Codex agent driver: it watches the Codex store, lists
// projects and sessions, and writes contrails with per-session skipping.

package codex

import (
	"encoding/json"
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

	"github.com/fsnotify/fsnotify"
)

// sourceType is the agent source type this driver reports to its
// ChangeHandler.
const sourceType = "codex"

// Driver implements agent.AgentDriver and agent.SessionCatalog for Codex.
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
	threadID  string
}

// runState is one project's running flag and its pending rerun marker.
type runState struct {
	running bool
	rerun   bool
}

// Driver is the Codex agent driver. One watcher serves every project; the
// project's watch directory only selects which sessions ProcessAll lists.
type Driver struct {
	store   Store
	parser  *Parser
	scanner *scanner

	changeHandler agent.ChangeHandler
	logger        agent.Logger
	seenFile      string

	mu             sync.Mutex
	seen           map[string]map[string]map[string]bool
	seenDirty      bool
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

// NewDriver creates a Codex driver. seenFile persists the thread ids this
// driver wrote per output folder; an empty path keeps them in memory only.
// handler receives store-change notifications; logger is used for non-fatal
// warnings.
func NewDriver(store Store, seenFile string, handler agent.ChangeHandler, logger agent.Logger) *Driver {
	driver := &Driver{
		store:          store,
		parser:         NewParser(store),
		scanner:        newScanner(store),
		changeHandler:  handler,
		logger:         logger,
		seenFile:       seenFile,
		seen:           make(map[string]map[string]map[string]bool),
		window:         make(map[string]bool),
		lastSignatures: make(map[signatureKey]string),
		runs:           make(map[processKey]*runState),
		active:         make(map[string]int),
		now:            time.Now,
		debounce:       2 * time.Second,
		checkInterval:  time.Minute,
	}
	driver.loadSeen()
	return driver
}

// Parser returns the shared Codex session parser.
func (d *Driver) Parser() agent.SessionParser { return d.parser }

// Setup is a no-op for Codex.
func (d *Driver) Setup(_ string) error { return nil }

// Teardown is a no-op for Codex.
func (d *Driver) Teardown(_ string) error { return nil }

// BrowseProjects returns one entry per working directory with Codex sessions.
func (d *Driver) BrowseProjects() ([]ScannedProject, error) {
	return d.scanner.browseProjects()
}

// ListSessions lists the Codex sessions whose cwd is watchDir.
func (d *Driver) ListSessions(watchDir string) ([]agent.SessionSummary, error) {
	summaries, err := d.scanner.sessionSummaries(watchDir)
	if err != nil {
		return nil, fmt.Errorf("codex: listing sessions: %w", err)
	}
	return summaries, nil
}

// loadSeen reads the persisted seen set. The current shape is store root →
// output folder → thread ids; a legacy output folder → ids file is loaded
// under the current store root. A missing or broken file starts empty and
// logs once.
func (d *Driver) loadSeen() {
	if d.seenFile == "" {
		return
	}
	data, err := os.ReadFile(d.seenFile)
	if err != nil {
		d.logWarningf("cannot read seen-session file %s: %v (starting empty)", d.seenFile, err)
		return
	}

	var nested map[string]map[string][]string
	if err := json.Unmarshal(data, &nested); err == nil {
		for root, outputs := range nested {
			rootSet := make(map[string]map[string]bool, len(outputs))
			for outputDir, ids := range outputs {
				if set := seenIDSet(ids); len(set) > 0 {
					rootSet[outputDir] = set
				}
			}
			if len(rootSet) > 0 {
				d.seen[root] = rootSet
			}
		}
		return
	}

	var legacy map[string][]string
	if err := json.Unmarshal(data, &legacy); err != nil {
		d.logWarningf("cannot parse seen-session file %s: %v (starting empty)", d.seenFile, err)
		return
	}
	rootSet := make(map[string]map[string]bool, len(legacy))
	for outputDir, ids := range legacy {
		if set := seenIDSet(ids); len(set) > 0 {
			rootSet[outputDir] = set
		}
	}
	if len(rootSet) > 0 {
		d.seen[d.store.root] = rootSet
	}
}

// seenIDSet turns a persisted id list into a set.
func seenIDSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			set[id] = true
		}
	}
	return set
}

// saveSeen writes the seen set when it changed.
func (d *Driver) saveSeen() {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.seenFile == "" || !d.seenDirty {
		return
	}

	stored := make(map[string]map[string][]string, len(d.seen))
	for root, outputs := range d.seen {
		rootStored := make(map[string][]string, len(outputs))
		for outputDir, set := range outputs {
			ids := make([]string, 0, len(set))
			for id := range set {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			if len(ids) > 0 {
				rootStored[outputDir] = ids
			}
		}
		if len(rootStored) > 0 {
			stored[root] = rootStored
		}
	}
	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		d.logWarningf("cannot encode seen-session file: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(d.seenFile), 0o755); err != nil {
		d.logWarningf("cannot create seen-session directory: %v", err)
		return
	}
	if err := os.WriteFile(d.seenFile, data, 0o644); err != nil {
		d.logWarningf("cannot write seen-session file %s: %v", d.seenFile, err)
		return
	}
	d.seenDirty = false
}

// recordSeen remembers that this output folder has a contrail for threadID.
func (d *Driver) recordSeen(outputDir, threadID string) {
	d.mu.Lock()
	defer d.mu.Unlock()

	rootSet := d.seen[d.store.root]
	if rootSet == nil {
		rootSet = make(map[string]map[string]bool)
		d.seen[d.store.root] = rootSet
	}
	set := rootSet[outputDir]
	if set == nil {
		set = make(map[string]bool)
		rootSet[outputDir] = set
	}
	if !set[threadID] {
		set[threadID] = true
		d.seenDirty = true
	}
}

// presentThreadIDs returns the ids in the scan plus the ids encoded in
// compressed rollout names. It does not read compressed content.
func (d *Driver) presentThreadIDs() (map[string]bool, error) {
	sessions, err := d.scanner.scan()
	if err != nil {
		return nil, err
	}
	present := make(map[string]bool, len(sessions))
	for _, session := range sessions {
		present[session.id] = true
	}

	for _, root := range []string{d.store.sessionsDir(), d.store.archivedDir()} {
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
			name, ok := parseRolloutName(entry.Name())
			if !ok || !name.compressed {
				return nil
			}
			present[name.threadID] = true
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return present, nil
}

// sweepSeen reports and drops ids this output folder wrote that the whole
// store no longer has. It skips the sweep when sessions/ is missing or the
// scan fails.
func (d *Driver) sweepSeen(outputDir string, onGone func(string, string)) {
	info, err := os.Stat(d.store.sessionsDir())
	if err != nil || !info.IsDir() {
		return
	}
	present, err := d.presentThreadIDs()
	if err != nil {
		return
	}

	d.mu.Lock()
	rootSet := d.seen[d.store.root]
	set := rootSet[outputDir]
	if len(set) == 0 {
		d.mu.Unlock()
		return
	}
	var gone []string
	for id := range set {
		if !present[id] {
			gone = append(gone, id)
		}
	}
	sort.Strings(gone)
	for _, id := range gone {
		delete(set, id)
		d.seenDirty = true
	}
	if len(set) == 0 {
		delete(rootSet, outputDir)
	}
	if len(rootSet) == 0 {
		delete(d.seen, d.store.root)
	}
	d.mu.Unlock()

	for _, id := range gone {
		if onGone != nil {
			onGone(id, outputDir)
		}
	}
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
		Name:     "Codex",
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

// desiredWindow returns the existing date folders that should be watched.
func (d *Driver) desiredWindow(now time.Time) map[string]bool {
	sessionsDir := d.store.sessionsDir()
	desired := make(map[string]bool)
	for _, day := range []time.Time{now, now.AddDate(0, 0, -1)} {
		year := filepath.Join(sessionsDir, day.Format("2006"))
		month := filepath.Join(year, day.Format("01"))
		dayDir := filepath.Join(month, day.Format("02"))
		for _, dir := range []string{year, month, dayDir} {
			if isDir(dir) {
				desired[dir] = true
			}
		}
	}
	return desired
}

// reconcileWindow makes the watcher's counted folders match the date window.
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

// filterEvent accepts root index writes, rollout files and new session
// folders. A new folder is added and its existing sub-folders are walked.
func (d *Driver) filterEvent(w *fswatch.Watcher, event fsnotify.Event) bool {
	name := filepath.Clean(event.Name)
	root := filepath.Clean(d.store.root)
	if filepath.Dir(name) == root {
		return filepath.Base(name) == sessionIndexFile
	}

	sessionsDir := filepath.Clean(d.store.sessionsDir())
	if info, err := os.Stat(name); err == nil && info.IsDir() &&
		event.Op&fsnotify.Create != 0 && isUnder(sessionsDir, name) {
		d.addTree(w, name)
		return true
	}
	if _, ok := parseRolloutName(filepath.Base(name)); ok {
		return true
	}
	return false
}

// addTree watches dir and every existing folder below it.
func (d *Driver) addTree(w *fswatch.Watcher, dir string) {
	sessionsDir := filepath.Clean(d.store.sessionsDir())
	_ = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || !entry.IsDir() {
			return nil
		}
		path = filepath.Clean(path)
		if path == sessionsDir {
			return nil
		}
		d.mu.Lock()
		if !d.window[path] {
			d.window[path] = true
			w.Add(path)
		}
		d.mu.Unlock()
		return nil
	})
}

// check reconciles the window and reports whether the store changed.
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

// storeSignature covers every rollout file and the index file.
func (d *Driver) storeSignature() (string, error) {
	var entries []string
	for _, root := range []string{d.store.sessionsDir(), d.store.archivedDir()} {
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
			if _, ok := parseRolloutName(entry.Name()); !ok {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			entries = append(entries, signatureEntry(path, info.Size(), info.ModTime()))
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("codex: signature %s: %w", root, err)
		}
	}

	index := d.store.indexFile()
	info, err := os.Stat(index)
	switch {
	case err == nil:
		entries = append(entries, signatureEntry(index, info.Size(), info.ModTime()))
	case errors.Is(err, fs.ErrNotExist):
	default:
		return "", fmt.Errorf("codex: signature %s: %w", index, err)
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
		return 0, fmt.Errorf("codex: sourceDir (workspace) must not be empty")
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
		return 0, fmt.Errorf("codex: listing sessions: %w", err)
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

		key := signatureKey{outputDir: outputDir, threadID: info.id}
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
		d.recordSeen(outputDir, info.id)
		count++
		if callbacks.OnFileProcessed != nil {
			callbacks.OnFileProcessed(filepath.Base(outputPath), time.Since(start).Milliseconds())
		}
	}

	d.sweepSeen(outputDir, callbacks.OnSessionGone)
	d.saveSeen()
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
	agent.LogWarningf(d.logger, "Codex: "+format, args...)
}

// isDir reports whether path is an existing directory.
func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// isUnder reports whether path is strictly below parent.
func isUnder(parent, path string) bool {
	relative, err := filepath.Rel(parent, path)
	if err != nil || relative == "." || relative == ".." {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}
