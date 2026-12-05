package codex

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// metaEnvelope wraps a session_meta payload in a rollout line envelope.
func metaEnvelope(payload string) string {
	return `{"timestamp":"2026-12-05T14:33:56.123Z","ordinal":0,"type":"session_meta","payload":` + payload + `}`
}

// writeMetaFile writes one first line to a rollout file under t.TempDir.
func writeMetaFile(t *testing.T, name, line string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	writeTestFile(t, path, line+"\n", time.Time{})
	return path
}

// rolloutFileName builds the ordinary rollout file name for a thread.
func rolloutFileName(threadID string) string {
	return "rollout-2026-12-05T14-33-56-" + threadID + ".jsonl"
}

// createdAtMillis is the expected Unix-millisecond time for the test envelope.
func createdAtMillis(t *testing.T) int64 {
	t.Helper()

	ts, err := time.Parse(time.RFC3339Nano, "2026-12-05T14:33:56.123Z")
	if err != nil {
		t.Fatal(err)
	}
	return ts.UnixMilli()
}

func TestReadMeta_TopLevelSession(t *testing.T) {
	payload := `{"id":"` + threadA + `","timestamp":"2026-12-05T14:33:56.123Z",` +
		`"cwd":"/work/project","history_mode":"paginated","source":"exec"}`
	path := writeMetaFile(t, rolloutFileName(threadA), metaEnvelope(payload))

	meta, err := readMeta(path)
	if err != nil {
		t.Fatalf("readMeta: %v", err)
	}
	if meta.threadID != threadA {
		t.Errorf("threadID = %q, want %q", meta.threadID, threadA)
	}
	if meta.rolloutID != threadA {
		t.Errorf("rolloutID = %q, want %q", meta.rolloutID, threadA)
	}
	if meta.cwd != "/work/project" {
		t.Errorf("cwd = %q, want /work/project", meta.cwd)
	}
	if meta.createdAt != createdAtMillis(t) {
		t.Errorf("createdAt = %d, want %d", meta.createdAt, createdAtMillis(t))
	}
	if meta.subagent {
		t.Error("subagent = true, want false")
	}
	if meta.fork {
		t.Error("fork = true, want false")
	}
	if meta.historyBase != nil {
		t.Errorf("historyBase = %+v, want nil", meta.historyBase)
	}
	if meta.historyMode != historyModePaginated {
		t.Errorf("historyMode = %v, want paginated", meta.historyMode)
	}
}

func TestReadMeta_SubagentWithForkedFromID(t *testing.T) {
	payload := `{"id":"` + threadB + `","timestamp":"2026-12-05T14:33:56.123Z",` +
		`"cwd":"/work/project","history_mode":"paginated",` +
		`"source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + threadA + `","depth":1}}},` +
		`"parent_thread_id":"` + threadA + `","agent_nickname":"Worker","agent_role":"worker",` +
		`"agent_path":"/root/worker","subagent_history_start_ordinal":19,` +
		`"forked_from_id":"` + threadA + `","forked_from_ordinal_exclusive":19}`
	path := writeMetaFile(t, rolloutFileName(threadB), metaEnvelope(payload))

	meta, err := readMeta(path)
	if err != nil {
		t.Fatalf("readMeta: %v", err)
	}
	if !meta.subagent {
		t.Error("subagent = false, want true")
	}
	if meta.fork {
		t.Error("fork = true, want false for a subagent")
	}
	if meta.parentThreadID != threadA {
		t.Errorf("parentThreadID = %q, want %q", meta.parentThreadID, threadA)
	}
	if meta.agentNickname != "Worker" {
		t.Errorf("agentNickname = %q, want Worker", meta.agentNickname)
	}
	if meta.agentRole != "worker" {
		t.Errorf("agentRole = %q, want worker", meta.agentRole)
	}
	if meta.agentPath != "/root/worker" {
		t.Errorf("agentPath = %q, want /root/worker", meta.agentPath)
	}
	if meta.historyStartOrdinal != 19 {
		t.Errorf("historyStartOrdinal = %d, want 19", meta.historyStartOrdinal)
	}
}

func TestReadMeta_SubagentWithoutForkedFromID(t *testing.T) {
	payload := `{"id":"` + threadB + `","timestamp":"2026-12-05T14:33:56.123Z",` +
		`"cwd":"/work/project","source":{"subagent":{"thread_spawn":{}}},` +
		`"parent_thread_id":"` + threadA + `","agent_nickname":"Worker"}`
	path := writeMetaFile(t, rolloutFileName(threadB), metaEnvelope(payload))

	meta, err := readMeta(path)
	if err != nil {
		t.Fatalf("readMeta: %v", err)
	}
	if !meta.subagent {
		t.Error("subagent = false, want true")
	}
	if meta.fork {
		t.Error("fork = true, want false")
	}
	if meta.parentThreadID != threadA {
		t.Errorf("parentThreadID = %q, want %q", meta.parentThreadID, threadA)
	}
}

func TestReadMeta_ForkWithHistoryBase(t *testing.T) {
	payload := `{"id":"` + threadB + `","timestamp":"2026-12-05T14:33:56.123Z",` +
		`"cwd":"/work/project","history_mode":"paginated","source":"exec",` +
		`"forked_from_id":"` + threadA + `","forked_from_ordinal_exclusive":43,` +
		`"history_base":{"thread_id":"` + rolloutA + `","end_ordinal_exclusive":43,"end_byte_offset":12345}}`
	path := writeMetaFile(t, rolloutFileName(threadB), metaEnvelope(payload))

	meta, err := readMeta(path)
	if err != nil {
		t.Fatalf("readMeta: %v", err)
	}
	if meta.subagent {
		t.Error("subagent = true, want false")
	}
	if !meta.fork {
		t.Error("fork = false, want true")
	}
	if meta.historyBase == nil {
		t.Fatal("historyBase = nil, want a base")
	}
	if meta.historyBase.ThreadID != rolloutA {
		t.Errorf("historyBase.ThreadID = %q, want %q", meta.historyBase.ThreadID, rolloutA)
	}
	if meta.historyBase.EndOrdinalExclusive != 43 {
		t.Errorf("historyBase.EndOrdinalExclusive = %d, want 43", meta.historyBase.EndOrdinalExclusive)
	}
	if meta.historyBase.EndByteOffset != 12345 {
		t.Errorf("historyBase.EndByteOffset = %d, want 12345", meta.historyBase.EndByteOffset)
	}
}

func TestReadMeta_RevertedFileName(t *testing.T) {
	payload := `{"id":"` + threadA + `","timestamp":"2026-12-05T14:33:56.123Z",` +
		`"cwd":"/work/project","history_mode":"paginated","source":"exec",` +
		`"history_base":{"thread_id":"` + rolloutB + `","end_ordinal_exclusive":20,"end_byte_offset":999}}`
	name := "rollout-2026-12-05T14-33-56-" + threadA + "_" + rolloutA + ".jsonl"
	path := writeMetaFile(t, name, metaEnvelope(payload))

	meta, err := readMeta(path)
	if err != nil {
		t.Fatalf("readMeta: %v", err)
	}
	if meta.threadID != threadA {
		t.Errorf("threadID = %q, want %q", meta.threadID, threadA)
	}
	if meta.rolloutID != rolloutA {
		t.Errorf("rolloutID = %q, want the rollout id from the name %q", meta.rolloutID, rolloutA)
	}
	if meta.fork {
		t.Error("fork = true, want false without forked_from_id")
	}
	if meta.historyBase == nil {
		t.Fatal("historyBase = nil, want the revert's base")
	}
	if meta.historyBase.ThreadID != rolloutB {
		t.Errorf("historyBase.ThreadID = %q, want %q", meta.historyBase.ThreadID, rolloutB)
	}
	if meta.historyBase.EndOrdinalExclusive != 20 {
		t.Errorf("historyBase.EndOrdinalExclusive = %d, want 20", meta.historyBase.EndOrdinalExclusive)
	}
}

func TestReadMeta_LegacyHistoryMode(t *testing.T) {
	tests := []struct {
		name    string
		history string
		want    historyMode
	}{
		{
			name:    "absent",
			history: "",
			want:    historyModeLegacy,
		},
		{
			name:    "legacy",
			history: `"history_mode":"legacy",`,
			want:    historyModeLegacy,
		},
		{
			name:    "paginated",
			history: `"history_mode":"paginated",`,
			want:    historyModePaginated,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := `{"id":"` + threadA + `","timestamp":"2026-12-05T14:33:56.123Z",` +
				`"cwd":"/work/project",` + tt.history + `"source":"exec"}`
			path := writeMetaFile(t, rolloutFileName(threadA), metaEnvelope(payload))

			meta, err := readMeta(path)
			if err != nil {
				t.Fatalf("readMeta: %v", err)
			}
			if meta.historyMode != tt.want {
				t.Errorf("historyMode = %v, want %v", meta.historyMode, tt.want)
			}
		})
	}
}

func TestReadMeta_ResolvesCwdSymlink(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "linked-work")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	want, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}

	payload := `{"id":"` + threadA + `","timestamp":"2026-12-05T14:33:56.123Z",` +
		`"cwd":"` + link + `","source":"exec"}`
	path := writeMetaFile(t, rolloutFileName(threadA), metaEnvelope(payload))

	meta, err := readMeta(path)
	if err != nil {
		t.Fatalf("readMeta: %v", err)
	}
	if meta.cwd != want {
		t.Errorf("cwd = %q, want resolved %q", meta.cwd, want)
	}
}

func TestReadMeta_MalformedFirstLine(t *testing.T) {
	path := writeMetaFile(t, rolloutFileName(threadA), `{not json}`)

	if _, err := readMeta(path); err == nil {
		t.Fatal("readMeta accepted a malformed first line")
	}
}

func TestReadMeta_FirstLineNotSessionMeta(t *testing.T) {
	line := `{"timestamp":"2026-12-05T14:33:56.123Z","ordinal":0,"type":"event_msg","payload":{"type":"task_started"}}`
	path := writeMetaFile(t, rolloutFileName(threadA), line)

	if _, err := readMeta(path); err == nil {
		t.Fatal("readMeta accepted a first line that is not session_meta")
	}
}

func TestReadMeta_UnknownFieldsIgnored(t *testing.T) {
	payload := `{"id":"` + threadA + `","timestamp":"2026-12-05T14:33:56.123Z",` +
		`"cwd":"/work/project","history_mode":"paginated","source":"exec",` +
		`"future_field":{"nested":[1,2,3]},"another":"value"}`
	line := `{"timestamp":"2026-12-05T14:33:56.123Z","ordinal":0,"type":"session_meta",` +
		`"future_envelope":true,"payload":` + payload + `}`
	path := writeMetaFile(t, rolloutFileName(threadA), line)

	meta, err := readMeta(path)
	if err != nil {
		t.Fatalf("readMeta: %v", err)
	}
	if meta.threadID != threadA {
		t.Errorf("threadID = %q, want %q", meta.threadID, threadA)
	}
	if meta.cwd != "/work/project" {
		t.Errorf("cwd = %q, want /work/project", meta.cwd)
	}
	if meta.historyMode != historyModePaginated {
		t.Errorf("historyMode = %v, want paginated", meta.historyMode)
	}
}
