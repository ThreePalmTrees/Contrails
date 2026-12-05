// Package fswatch owns the file-watching machinery shared by the coding-agent
// drivers: it starts a folder watcher on the first registration, stops it on
// the last, keeps reference-counted folders, and debounces change notifications.
//
// One reason to change: how folders are watched and how change notifications
// are debounced.
package fswatch

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"contrails/agent"

	"github.com/bep/debounce"
	"github.com/fsnotify/fsnotify"
)

// defaultDebounce is the quiet period used when Options.Debounce is zero.
const defaultDebounce = 2 * time.Second

// Options configures a Watcher.
type Options struct {
	// Debounce is the quiet period before OnChange runs. Zero uses 2 s.
	Debounce time.Duration
	// OnChange runs after the debounce period. It runs on the debounce
	// timer's goroutine, never after the watcher has stopped.
	OnChange func()
	// Filter reports whether an fsnotify event counts as a change. It
	// receives the watcher so it can add folders from inside the event
	// loop. A nil Filter accepts every event.
	Filter func(w *Watcher, event fsnotify.Event) bool
	// Folders returns the folders to watch when the watcher starts. It is
	// called on every start, because the paths may depend on the
	// environment. It must not call methods on the watcher.
	Folders func() []string
	// Interval is the period of the optional Check. Both Interval and
	// Check must be set for the check to run.
	Interval time.Duration
	// Check reports whether the periodic check found a change. Returning
	// true triggers the same debounced OnChange.
	Check func() bool
	// Logger receives non-fatal warnings. A nil Logger discards them.
	Logger agent.Logger
	// Name prefixes log lines.
	Name string
}

// Watcher watches folders and reports debounced changes.
type Watcher struct {
	opts Options

	// mu protects the fields below.
	mu            sync.Mutex
	registrations map[string]int // key → registration count
	folders       map[string]int // dir → reference count
	active        map[string]bool
	fsWatcher     *fsnotify.Watcher
	stopCh        chan struct{}
	doneCh        chan struct{}
	debounced     func(func())
	// stopping is true while stopLocked waits with the lock released.
	stopping bool
	// generation identifies one start/stop cycle, so a debounced call
	// from a previous cycle cannot fire in the next one.
	generation uint64

	// cbMu serialises OnChange with Stop. stopped is read under cbMu by
	// fire and set by Stop.
	cbMu    sync.Mutex
	stopped atomic.Bool
}

// New creates a watcher. It does not start watching until the first
// Register.
func New(opts Options) *Watcher {
	if opts.Debounce <= 0 {
		opts.Debounce = defaultDebounce
	}
	return &Watcher{
		opts:          opts,
		registrations: make(map[string]int),
		folders:       make(map[string]int),
		active:        make(map[string]bool),
	}
}

// Register adds one registration for key. The watcher starts when the first
// key is registered.
func (w *Watcher) Register(key string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.registrations[key]++
	if w.fsWatcher == nil {
		if err := w.startLocked(); err != nil {
			w.logWarningf("failed to start watcher: %v", err)
		}
	}
}

// Unregister drops one registration for key. The watcher stops when no
// registration is left. It releases the lock while waiting for the event loop
// to exit.
func (w *Watcher) Unregister(key string) {
	w.mu.Lock()
	defer w.mu.Unlock()

	count, ok := w.registrations[key]
	if !ok {
		return
	}
	if count > 1 {
		w.registrations[key] = count - 1
		return
	}
	delete(w.registrations, key)

	if len(w.registrations) == 0 && !w.stopping {
		w.stopLocked()
	}
}

// Add watches dir and increments its reference count. It is safe to call from
// the event loop, for example from Options.Filter, and from any other
// goroutine. A folder added this way does not keep the watcher alive.
func (w *Watcher) Add(dir string) {
	if dir == "" {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.folders[dir]++
	w.watchLocked(dir)
}

// Remove drops one reference for dir and stops watching it when the last
// reference goes. It is safe to call from the event loop and from any other
// goroutine.
func (w *Watcher) Remove(dir string) {
	if dir == "" {
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	count, ok := w.folders[dir]
	if !ok {
		return
	}
	if count > 1 {
		w.folders[dir] = count - 1
		return
	}
	delete(w.folders, dir)
	w.unwatchLocked(dir)
}

// startLocked creates the fsnotify watcher, installs the initial folders, and
// starts the event and check goroutines. Must be called with w.mu held.
func (w *Watcher) startLocked() error {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("%s: creating fsnotify watcher: %w", w.name(), err)
	}

	w.fsWatcher = fw
	w.stopped.Store(false)
	w.generation++
	w.stopCh = make(chan struct{})
	w.doneCh = make(chan struct{})
	w.debounced = debounce.New(w.opts.Debounce)
	w.active = make(map[string]bool)

	if w.opts.Folders != nil {
		for _, dir := range w.opts.Folders() {
			if dir != "" {
				w.watchLocked(dir)
			}
		}
	}
	for dir := range w.folders {
		w.watchLocked(dir)
	}

	stopCh := w.stopCh
	doneCh := w.doneCh
	wg := &sync.WaitGroup{}

	wg.Add(1)
	go func() {
		defer wg.Done()
		w.runLoop(fw, stopCh)
	}()

	if w.opts.Interval > 0 && w.opts.Check != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.runCheck(stopCh)
		}()
	}

	go func() {
		wg.Wait()
		close(doneCh)
	}()

	return nil
}

// runLoop delivers accepted fsnotify events to the debouncer.
func (w *Watcher) runLoop(fw *fsnotify.Watcher, stopCh <-chan struct{}) {
	for {
		select {
		case <-stopCh:
			return
		case event, ok := <-fw.Events:
			if !ok {
				return
			}
			if w.accepts(event) {
				w.trigger()
			}
		case err, ok := <-fw.Errors:
			if !ok {
				return
			}
			if err != nil {
				w.logWarningf("watcher error: %v", err)
			}
		}
	}
}

// runCheck runs the optional periodic check until the watcher stops.
func (w *Watcher) runCheck(stopCh <-chan struct{}) {
	ticker := time.NewTicker(w.opts.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			if w.opts.Check != nil && w.opts.Check() {
				w.trigger()
			}
		}
	}
}

// accepts asks the caller's filter whether an event counts. It runs without
// w.mu held so the filter can call Add.
func (w *Watcher) accepts(event fsnotify.Event) bool {
	if w.opts.Filter == nil {
		return true
	}
	return w.opts.Filter(w, event)
}

// trigger schedules the debounced OnChange.
func (w *Watcher) trigger() {
	w.mu.Lock()
	debounced := w.debounced
	generation := w.generation
	w.mu.Unlock()

	if debounced == nil {
		return
	}
	debounced(func() { w.fire(generation) })
}

// fire runs OnChange unless the watcher has stopped or the call belongs to an
// earlier start/stop cycle. cbMu makes Stop wait for an in-flight callback,
// so no callback runs after Stop returns.
func (w *Watcher) fire(generation uint64) {
	w.cbMu.Lock()
	defer w.cbMu.Unlock()

	if w.stopped.Load() || w.opts.OnChange == nil {
		return
	}

	w.mu.Lock()
	current := w.generation
	w.mu.Unlock()
	if generation != current {
		return
	}

	w.opts.OnChange()
}

// stopLocked stops the watcher and waits for its goroutines. Must be called
// with w.mu held; the lock is released while waiting.
func (w *Watcher) stopLocked() {
	if w.fsWatcher == nil {
		return
	}

	w.stopping = true
	w.stopped.Store(true)
	close(w.stopCh)
	_ = w.fsWatcher.Close()

	doneCh := w.doneCh
	w.mu.Unlock()

	// Wait for a callback that already passed the stopped check.
	w.cbMu.Lock()
	w.cbMu.Unlock()

	<-doneCh

	w.mu.Lock()
	w.stopping = false
	w.fsWatcher = nil
	w.stopCh = nil
	w.doneCh = nil
	w.debounced = nil
	w.active = make(map[string]bool)

	// A registration that arrived while the lock was released needs the
	// watcher started again.
	if len(w.registrations) > 0 {
		if err := w.startLocked(); err != nil {
			w.logWarningf("failed to restart watcher: %v", err)
		}
	}
}

// watchLocked adds dir to the active set and to fsnotify if it is not already
// watched. Must be called with w.mu held.
func (w *Watcher) watchLocked(dir string) {
	if w.active[dir] {
		return
	}
	if w.fsWatcher != nil {
		if err := w.fsWatcher.Add(dir); err != nil {
			w.logWarningf("failed to watch %s: %v", dir, err)
			return
		}
	}
	w.active[dir] = true
}

// unwatchLocked removes dir from fsnotify and the active set. Must be called
// with w.mu held.
func (w *Watcher) unwatchLocked(dir string) {
	if !w.active[dir] {
		return
	}
	if w.fsWatcher != nil {
		_ = w.fsWatcher.Remove(dir)
	}
	delete(w.active, dir)
}

// name returns the log prefix.
func (w *Watcher) name() string {
	if w.opts.Name == "" {
		return "fswatch"
	}
	return w.opts.Name
}

// logWarningf logs through the configured logger, if any.
func (w *Watcher) logWarningf(format string, args ...interface{}) {
	if w.opts.Logger == nil {
		return
	}
	agent.LogWarningf(w.opts.Logger, w.name()+": "+format, args...)
}
