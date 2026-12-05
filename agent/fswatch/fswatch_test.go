package fswatch

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

const testDebounce = 50 * time.Millisecond

// changeChan buffers OnChange notifications so a test never blocks the timer
// goroutine.
func changeChan() chan struct{} {
	return make(chan struct{}, 16)
}

// onChange sends one non-blocking notification per callback.
func onChange(ch chan struct{}) func() {
	return func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// writeOnly accepts file creations and writes, ignoring watcher bookkeeping
// events such as remove.
func writeOnly(_ *Watcher, event fsnotify.Event) bool {
	return event.Op&(fsnotify.Write|fsnotify.Create) != 0
}

// waitChange fails the test if no change arrives within a generous timeout.
func waitChange(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for OnChange")
	}
}

// expectNoChange fails the test if a change arrives within wait.
func expectNoChange(t *testing.T, ch <-chan struct{}, wait time.Duration) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("unexpected OnChange")
	case <-time.After(wait):
	}
}

// writeFile creates name under dir with a small body.
func writeFile(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestWatcherStartsOnFirstRegistrationAndStopsOnLast(t *testing.T) {
	dir := t.TempDir()
	ch := changeChan()

	w := New(Options{
		Debounce: testDebounce,
		OnChange: onChange(ch),
		Filter:   writeOnly,
		Folders:  func() []string { return []string{dir} },
	})

	w.Register("workspace")
	writeFile(t, dir, "first")
	waitChange(t, ch)

	w.Unregister("workspace")
	writeFile(t, dir, "after-stop")
	expectNoChange(t, ch, 4*testDebounce)
}

func TestWatcherNeedsOneUnregisterPerRegistration(t *testing.T) {
	dir := t.TempDir()
	ch := changeChan()

	w := New(Options{
		Debounce: testDebounce,
		OnChange: onChange(ch),
		Filter:   writeOnly,
		Folders:  func() []string { return []string{dir} },
	})

	w.Register("workspace")
	w.Register("workspace")

	writeFile(t, dir, "both-registered")
	waitChange(t, ch)

	w.Unregister("workspace")
	writeFile(t, dir, "one-registration-left")
	waitChange(t, ch)

	w.Unregister("workspace")
	writeFile(t, dir, "none-left")
	expectNoChange(t, ch, 4*testDebounce)
}

func TestWatcherBurstProducesOneChange(t *testing.T) {
	dir := t.TempDir()
	ch := changeChan()

	w := New(Options{
		Debounce: testDebounce,
		OnChange: onChange(ch),
		Filter:   writeOnly,
		Folders:  func() []string { return []string{dir} },
	})
	w.Register("workspace")
	defer w.Unregister("workspace")

	for i := 0; i < 8; i++ {
		writeFile(t, dir, "burst-"+string(rune('a'+i)))
	}

	waitChange(t, ch)
	expectNoChange(t, ch, 4*testDebounce)
}

func TestWatcherWatchesFolderAddedFromFilter(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	ch := changeChan()
	added := make(chan struct{})
	var addedOnce sync.Once

	w := New(Options{
		Debounce: testDebounce,
		OnChange: onChange(ch),
		Filter: func(watcher *Watcher, event fsnotify.Event) bool {
			if event.Op&fsnotify.Create != 0 && event.Name == sub {
				watcher.Add(sub)
				addedOnce.Do(func() { close(added) })
				return false
			}
			return writeOnly(watcher, event) &&
				strings.HasPrefix(event.Name, sub+string(os.PathSeparator))
		},
		Folders: func() []string { return []string{root} },
	})
	w.Register("workspace")
	defer w.Unregister("workspace")

	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	select {
	case <-added:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the filter to add the sub-folder")
	}

	writeFile(t, sub, "inside")
	waitChange(t, ch)
}

func TestWatcherReferenceCountedFolder(t *testing.T) {
	dir := t.TempDir()
	ch := changeChan()

	w := New(Options{
		Debounce: testDebounce,
		OnChange: onChange(ch),
		Filter:   writeOnly,
	})

	w.Add(dir)
	w.Add(dir)
	w.Register("workspace")
	defer w.Unregister("workspace")

	writeFile(t, dir, "two-refs")
	waitChange(t, ch)

	w.Remove(dir)
	writeFile(t, dir, "one-ref")
	waitChange(t, ch)

	w.Remove(dir)
	writeFile(t, dir, "no-refs")
	expectNoChange(t, ch, 4*testDebounce)
}

func TestWatcherNoChangeAfterStopWithPendingCallback(t *testing.T) {
	ch := changeChan()

	w := New(Options{
		Debounce: testDebounce,
		OnChange: onChange(ch),
	})
	w.Register("workspace")

	// Schedule a debounced callback without waiting for an fsnotify event,
	// so the stop happens while the callback is still pending.
	w.trigger()
	w.Unregister("workspace")

	expectNoChange(t, ch, 4*testDebounce)
}

func TestWatcherRegisterAndUnregisterDuringStop(t *testing.T) {
	dir := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})

	w := New(Options{
		Debounce: testDebounce,
		OnChange: func() {
			close(entered)
			<-release
		},
		Filter:  writeOnly,
		Folders: func() []string { return []string{dir} },
	})
	w.Register("a")

	writeFile(t, dir, "trigger")
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for OnChange to run")
	}

	unregistered := make(chan struct{})
	go func() {
		w.Unregister("a")
		close(unregistered)
	}()

	// Wait until stopLocked has marked the watcher stopped and is waiting
	// for the running OnChange to release cbMu.
	deadline := time.Now().Add(5 * time.Second)
	for !w.stopped.Load() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for the watcher to begin stopping")
		}
		time.Sleep(time.Millisecond)
	}

	w.Register("b")
	w.Unregister("b")

	close(release)
	select {
	case <-unregistered:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for Unregister to return")
	}

	w.mu.Lock()
	fsWatcher := w.fsWatcher
	w.mu.Unlock()
	if fsWatcher != nil {
		t.Fatal("watcher is still running after its last registration was removed")
	}
}

func TestWatcherPeriodicCheckTriggersOnlyWhenTrue(t *testing.T) {
	ch := changeChan()
	var checks atomic.Int32
	var fire atomic.Bool

	w := New(Options{
		Debounce: testDebounce,
		OnChange: onChange(ch),
		Interval: 10 * time.Millisecond,
		Check: func() bool {
			checks.Add(1)
			return fire.CompareAndSwap(true, false)
		},
	})
	w.Register("workspace")
	defer w.Unregister("workspace")

	// Let several checks run while Check returns false.
	deadline := time.After(5 * time.Second)
	for checks.Load() < 3 {
		select {
		case <-deadline:
			t.Fatal("timed out waiting for the periodic check to run")
		case <-time.After(time.Millisecond):
		}
	}
	expectNoChange(t, ch, 4*testDebounce)

	fire.Store(true)
	waitChange(t, ch)
	expectNoChange(t, ch, 4*testDebounce)
}
