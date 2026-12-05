package codex

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	threadA  = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	threadB  = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c"
	rolloutA = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5d"
	rolloutB = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5e"
)

// writeTestFile creates path with content and an optional modification time.
func writeTestFile(t *testing.T, path, content string, mod time.Time) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if !mod.IsZero() {
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
}

// unsetEnv removes key for the test and restores it afterwards.
func unsetEnv(t *testing.T, key string) {
	t.Helper()

	value, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, value)
			return
		}
		_ = os.Unsetenv(key)
	})
}

func TestParseRolloutName(t *testing.T) {
	tests := []struct {
		name       string
		file       string
		want       rolloutName
		wantParsed bool
	}{
		{
			name:       "thread id only",
			file:       "rollout-2026-12-05T14-33-56-" + threadA + ".jsonl",
			want:       rolloutName{threadID: threadA, rolloutID: threadA},
			wantParsed: true,
		},
		{
			name:       "thread id and rollout id",
			file:       "rollout-2026-12-05T14-33-56-" + threadA + "_" + rolloutA + ".jsonl",
			want:       rolloutName{threadID: threadA, rolloutID: rolloutA},
			wantParsed: true,
		},
		{
			name:       "compressed thread id only",
			file:       "rollout-2026-12-05T14-33-56-" + threadA + ".jsonl.zst",
			want:       rolloutName{threadID: threadA, rolloutID: threadA, compressed: true},
			wantParsed: true,
		},
		{
			name:       "compressed thread id and rollout id",
			file:       "rollout-2026-12-05T14-33-56-" + threadA + "_" + rolloutA + ".jsonl.zst",
			want:       rolloutName{threadID: threadA, rolloutID: rolloutA, compressed: true},
			wantParsed: true,
		},
		{
			name: "not a rollout prefix",
			file: "session-2026-12-05T14-33-56-" + threadA + ".jsonl",
		},
		{
			name: "not a jsonl suffix",
			file: "rollout-2026-12-05T14-33-56-" + threadA + ".json",
		},
		{
			name: "invalid timestamp",
			file: "rollout-2026-13-05T14-33-56-" + threadA + ".jsonl",
		},
		{
			name: "missing timestamp separator",
			file: "rollout-2026-12-05T14-33-56" + threadA + ".jsonl",
		},
		{
			name: "invalid thread id",
			file: "rollout-2026-12-05T14-33-56-not-a-uuid.jsonl",
		},
		{
			name: "invalid rollout id",
			file: "rollout-2026-12-05T14-33-56-" + threadA + "_not-a-uuid.jsonl",
		},
		{
			name: "extra underscore",
			file: "rollout-2026-12-05T14-33-56-" + threadA + "_" + rolloutA + "_extra.jsonl",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseRolloutName(tt.file)
			if ok != tt.wantParsed {
				t.Fatalf("parseRolloutName(%q) parsed = %v, want %v", tt.file, ok, tt.wantParsed)
			}
			if got != tt.want {
				t.Errorf("parseRolloutName(%q) = %+v, want %+v", tt.file, got, tt.want)
			}
		})
	}
}

func TestStorePaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "codex-home")
	store := NewStore(root)

	if got, want := store.sessionsDir(), filepath.Join(root, "sessions"); got != want {
		t.Errorf("sessionsDir() = %q, want %q", got, want)
	}
	if got, want := store.archivedDir(), filepath.Join(root, "archived_sessions"); got != want {
		t.Errorf("archivedDir() = %q, want %q", got, want)
	}
	if got, want := store.indexFile(), filepath.Join(root, "session_index.jsonl"); got != want {
		t.Errorf("indexFile() = %q, want %q", got, want)
	}
}

func TestDefaultStore_CodexHomeSet(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)

	store, err := DefaultStore()
	if err != nil {
		t.Fatalf("DefaultStore: %v", err)
	}
	if store.root != root {
		t.Errorf("root = %q, want %q", store.root, root)
	}
}

func TestDefaultStore_CodexHomeEmpty(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	store, err := DefaultStore()
	if err != nil {
		t.Fatalf("DefaultStore: %v", err)
	}
	if want := filepath.Join(home, ".codex"); store.root != want {
		t.Errorf("root = %q, want %q", store.root, want)
	}
}

func TestDefaultStore_CodexHomeUnset(t *testing.T) {
	home := t.TempDir()
	unsetEnv(t, "CODEX_HOME")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	store, err := DefaultStore()
	if err != nil {
		t.Fatalf("DefaultStore: %v", err)
	}
	if want := filepath.Join(home, ".codex"); store.root != want {
		t.Errorf("root = %q, want %q", store.root, want)
	}
}

func TestResolve_LiveSession(t *testing.T) {
	store := NewStore(t.TempDir())
	path := filepath.Join(store.sessionsDir(), "2026", "12", "05",
		"rollout-2026-12-05T14-33-56-"+threadA+".jsonl")
	writeTestFile(t, path, "{}", time.Time{})

	got, err := store.Resolve(threadA)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != path {
		t.Errorf("Resolve = %q, want %q", got, path)
	}
}

func TestResolve_ArchivedSession(t *testing.T) {
	store := NewStore(t.TempDir())
	path := filepath.Join(store.archivedDir(),
		"rollout-2026-12-05T14-33-56-"+threadA+"_"+rolloutA+".jsonl")
	writeTestFile(t, path, "{}", time.Time{})

	got, err := store.Resolve(threadA)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != path {
		t.Errorf("Resolve = %q, want %q", got, path)
	}
}

func TestResolve_NewestFile(t *testing.T) {
	store := NewStore(t.TempDir())
	dir := filepath.Join(store.sessionsDir(), "2026", "12", "05")
	older := filepath.Join(dir,
		"rollout-2026-12-05T14-33-56-"+threadA+"_"+rolloutA+".jsonl")
	newer := filepath.Join(dir,
		"rollout-2026-12-05T15-33-56-"+threadA+"_"+rolloutB+".jsonl")
	writeTestFile(t, older, "{}", time.Unix(1000, 0))
	writeTestFile(t, newer, "{}", time.Unix(2000, 0))

	got, err := store.Resolve(threadA)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != newer {
		t.Errorf("Resolve = %q, want the newer file %q", got, newer)
	}
}

func TestResolve_CompressedFile(t *testing.T) {
	store := NewStore(t.TempDir())
	path := filepath.Join(store.sessionsDir(), "2026", "12", "05",
		"rollout-2026-12-05T14-33-56-"+threadA+".jsonl.zst")
	writeTestFile(t, path, "not zstd", time.Time{})

	got, err := store.Resolve(threadA)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != path {
		t.Errorf("Resolve = %q, want %q", got, path)
	}
}

func TestResolve_NotFound(t *testing.T) {
	store := NewStore(t.TempDir())
	writeTestFile(t, filepath.Join(store.sessionsDir(), "not-a-rollout.jsonl"), "{}", time.Time{})

	got, err := store.Resolve(threadA)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve error = %v, want ErrNotFound", err)
	}
	if got != "" {
		t.Errorf("Resolve = %q, want empty path", got)
	}
}

func TestResolveRollout(t *testing.T) {
	store := NewStore(t.TempDir())
	path := filepath.Join(store.sessionsDir(), "2026", "12", "05",
		"rollout-2026-12-05T14-33-56-"+threadA+"_"+rolloutA+".jsonl")
	writeTestFile(t, path, "{}", time.Time{})

	got, err := store.ResolveRollout(rolloutA)
	if err != nil {
		t.Fatalf("ResolveRollout: %v", err)
	}
	if got != path {
		t.Errorf("ResolveRollout = %q, want %q", got, path)
	}
}

func TestResolveRollout_NotFound(t *testing.T) {
	store := NewStore(t.TempDir())
	path := filepath.Join(store.sessionsDir(), "2026", "12", "05",
		"rollout-2026-12-05T14-33-56-"+threadA+"_"+rolloutA+".jsonl")
	writeTestFile(t, path, "{}", time.Time{})

	got, err := store.ResolveRollout(rolloutB)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("ResolveRollout error = %v, want ErrNotFound", err)
	}
	if got != "" {
		t.Errorf("ResolveRollout = %q, want empty path", got)
	}
}

func TestResolve_SkipsVanishedEntry(t *testing.T) {
	store := NewStore(t.TempDir())
	path := filepath.Join(store.sessionsDir(), "2026", "12", "05",
		"rollout-2026-12-05T14-33-56-"+threadA+".jsonl")
	writeTestFile(t, path, "{}", time.Time{})
	store.beforeWalkEntry = func(entryPath string) {
		if entryPath == path {
			_ = os.Remove(path)
		}
	}

	got, err := store.Resolve(threadA)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Resolve error = %v, want ErrNotFound after the entry vanished", err)
	}
	if got != "" {
		t.Errorf("Resolve = %q, want empty path", got)
	}
}
