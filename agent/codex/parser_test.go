package codex

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"contrails/agent"
)

const parserChild = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5f"

// parserStamp is an RFC 3339 timestamp for parser fixtures.
func parserStamp(minute, second int) string {
	return fmt.Sprintf("2026-12-05T14:%02d:%02d.000Z", minute, second)
}

// parserDisplay is the human timestamp for parserStamp.
// parserDisplay is a 14:mm:ss UTC line time as a contrail shows it: in
// local time, like the created time.
func parserDisplay(minute, second int) string {
	return agent.FormatTimestamp(time.Date(2026, 12, 5, 14, minute, second, 0, time.UTC).UnixMilli())
}

// parserMetaLine builds the session_meta first line.
func parserMetaLine(threadID, timestamp, cwd, historyMode, extra string) string {
	mode := ""
	if historyMode != "" {
		mode = fmt.Sprintf(`,"history_mode":%q`, historyMode)
	}
	payload := fmt.Sprintf(`{"id":%q,"timestamp":%q,"cwd":%q%s%s}`,
		threadID, timestamp, cwd, mode, extra)
	return fmt.Sprintf(
		`{"timestamp":%q,"ordinal":0,"type":"session_meta","payload":%s}`,
		timestamp, payload)
}

// parserEventLine builds one event_msg line.
func parserEventLine(ordinal int, timestamp, payload string) string {
	return fmt.Sprintf(
		`{"timestamp":%q,"ordinal":%d,"type":"event_msg","payload":%s}`,
		timestamp, ordinal, payload)
}

func parserTaskStarted(ordinal int, timestamp, turn string) string {
	return parserEventLine(ordinal, timestamp,
		fmt.Sprintf(`{"type":"task_started","turn_id":%q}`, turn))
}

func parserComplete(ordinal int, timestamp, turn string) string {
	return parserEventLine(ordinal, timestamp,
		fmt.Sprintf(`{"type":"task_complete","turn_id":%q}`, turn))
}

func parserTurnContext(ordinal int, timestamp, model, turn string) string {
	payload := fmt.Sprintf(`{"model":%q,"turn_id":%q}`, model, turn)
	return fmt.Sprintf(
		`{"timestamp":%q,"ordinal":%d,"type":"turn_context","payload":%s}`,
		timestamp, ordinal, payload)
}

func parserItem(ordinal int, timestamp, turn, item string) string {
	payload := fmt.Sprintf(`{"type":"item_completed","turn_id":%q,"item":%s}`, turn, item)
	return parserEventLine(ordinal, timestamp, payload)
}

func parserUserItem(text string) string {
	return fmt.Sprintf(
		`{"type":"UserMessage","id":"u1","content":[{"type":"text","text":%q}]}`, text)
}

func parserAgentItem(text string) string {
	return fmt.Sprintf(
		`{"type":"AgentMessage","id":"a1","content":[{"type":"Text","text":%q}]}`, text)
}

func parserSubagentItem(childID, path string) string {
	return fmt.Sprintf(
		`{"type":"SubAgentActivity","id":"s1","kind":"started","agent_thread_id":%q,"agent_path":%q}`,
		childID, path)
}

// writeParserRollout writes one rollout under the store's sessions tree.
func writeParserRollout(t *testing.T, root, nameTimestamp, threadID string, lines ...string) string {
	t.Helper()

	path := filepath.Join(root, sessionsSubdir, "2026", "12", "05",
		"rollout-"+nameTimestamp+"-"+threadID+".jsonl")
	writeTestFile(t, path, strings.Join(lines, "\n")+"\n", time.Time{})
	return path
}

// writeParserIndex writes session_index.jsonl under root.
func writeParserIndex(t *testing.T, root string, lines ...string) {
	t.Helper()

	writeTestFile(t, filepath.Join(root, sessionIndexFile),
		strings.Join(lines, "\n")+"\n", time.Time{})
}

func parserSessionLines(threadID, cwd string) []string {
	return []string{
		parserMetaLine(threadID, parserStamp(33, 56), cwd, "paginated", ""),
		parserTaskStarted(1, parserStamp(33, 57), "turn-1"),
		parserItem(2, parserStamp(33, 58), "turn-1", parserUserItem("hello world")),
		parserItem(3, parserStamp(33, 59), "turn-1", parserAgentItem("answer")),
		parserComplete(4, parserStamp(33, 59), "turn-1"),
	}
}

func TestParser_HeaderFields(t *testing.T) {
	root := t.TempDir()
	store := NewStore(root)
	cwd := t.TempDir()
	writeParserIndex(t, root,
		`{"id":"`+threadA+`","thread_name":"Index title","updated_at":1}`)

	writeParserRollout(t, root, "2026-12-05T14-33-56", threadA,
		parserMetaLine(threadA, parserStamp(33, 56), cwd, "paginated", ""),
		parserTaskStarted(1, parserStamp(33, 57), "turn-1"),
		parserTurnContext(2, parserStamp(33, 57), "gpt-5", "turn-1"),
		parserItem(3, parserStamp(33, 58), "turn-1", parserUserItem("hello")),
		parserItem(4, parserStamp(33, 59), "turn-1", parserAgentItem("answer one")),
		parserComplete(5, parserStamp(33, 59), "turn-1"),
		parserTaskStarted(6, parserStamp(34, 0), "turn-2"),
		parserItem(7, parserStamp(34, 1), "turn-2", parserUserItem("second")),
		parserItem(8, parserStamp(34, 2), "turn-2", parserAgentItem("answer two")),
		parserComplete(9, parserStamp(34, 2), "turn-2"),
	)

	session, err := NewParser(store).ParseFile(threadA)
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}

	created, err := time.Parse(time.RFC3339Nano, parserStamp(33, 56))
	if err != nil {
		t.Fatal(err)
	}
	if session.SessionID != threadA {
		t.Errorf("SessionID = %q, want %q", session.SessionID, threadA)
	}
	if session.Title != "Index title" {
		t.Errorf("Title = %q, want Index title", session.Title)
	}
	if want := agent.FormatTimestamp(created.UnixMilli()); session.CreatedAt != want {
		t.Errorf("CreatedAt = %q, want %q", session.CreatedAt, want)
	}
	if session.CreatedAtMs != created.UnixMilli() {
		t.Errorf("CreatedAtMs = %d, want %d", session.CreatedAtMs, created.UnixMilli())
	}
	if session.LastMessageAt != parserDisplay(34, 2) {
		t.Errorf("LastMessageAt = %q, want %q", session.LastMessageAt, parserDisplay(34, 2))
	}
	if session.Model != "gpt-5" {
		t.Errorf("Model = %q, want gpt-5", session.Model)
	}
	if session.Agent != "Codex" {
		t.Errorf("Agent = %q, want Codex", session.Agent)
	}
	if session.User != "User" {
		t.Errorf("User = %q, want User", session.User)
	}
	if len(session.Messages) != 4 {
		t.Fatalf("got %d messages, want 4", len(session.Messages))
	}
	wantRoles := []string{"user", "assistant", "user", "assistant"}
	for i, role := range wantRoles {
		if session.Messages[i].Role != role {
			t.Errorf("message %d role = %q, want %q", i, session.Messages[i].Role, role)
		}
	}
	if session.Messages[0].Content != "hello" {
		t.Errorf("first user = %q, want hello", session.Messages[0].Content)
	}
	if len(session.Messages[3].Parts) != 1 || session.Messages[3].Parts[0].Content != "answer two" {
		t.Errorf("last assistant parts = %#v, want answer two", session.Messages[3].Parts)
	}
	if session.Messages[3].Model != "gpt-5" {
		t.Errorf("second-turn model = %q, want gpt-5", session.Messages[3].Model)
	}
}

func TestParser_Titles(t *testing.T) {
	tests := []struct {
		name  string
		index []string
		want  string
	}{
		{
			name: "last index entry wins",
			index: []string{
				`{"id":"` + threadA + `","thread_name":"First"}`,
				`{"id":"` + threadA + `","thread_name":"Second"}`,
			},
			want: "Second",
		},
		{
			name: "empty index entry clears title",
			index: []string{
				`{"id":"` + threadA + `","thread_name":"First"}`,
				`{"id":"` + threadA + `","thread_name":""}`,
			},
			want: "hello world",
		},
		{
			name: "derived without an index",
			want: "hello world",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if len(tt.index) > 0 {
				writeParserIndex(t, root, tt.index...)
			}
			path := writeParserRollout(t, root, "2026-12-05T14-33-56", threadA,
				parserSessionLines(threadA, t.TempDir())...)

			session, err := NewParser(NewStore(root)).parsePath(path)
			if err != nil {
				t.Fatalf("parsePath: %v", err)
			}
			if session.Title != tt.want {
				t.Errorf("Title = %q, want %q", session.Title, tt.want)
			}
		})
	}
}

func TestParser_SkipsReplayedSubagentHistory(t *testing.T) {
	root := t.TempDir()
	extra := fmt.Sprintf(
		`,"source":{"subagent":{"thread_spawn":{"parent_thread_id":%q}}},"subagent_history_start_ordinal":2`,
		threadA)
	path := writeParserRollout(t, root, "2026-12-05T14-33-56", parserChild,
		parserMetaLine(parserChild, parserStamp(33, 56), t.TempDir(), "paginated", extra),
		parserTaskStarted(0, parserStamp(33, 57), "parent-turn"),
		parserItem(1, parserStamp(33, 58), "parent-turn", parserUserItem("parent replay")),
		parserTaskStarted(2, parserStamp(33, 59), "child-turn"),
		parserItem(3, parserStamp(34, 0), "child-turn", parserUserItem("child own")),
		parserItem(4, parserStamp(34, 1), "child-turn", parserAgentItem("child answer")),
		parserComplete(5, parserStamp(34, 1), "child-turn"),
	)

	session, err := NewParser(NewStore(root)).parsePath(path)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(session.Messages))
	}
	if session.Messages[0].Content != "child own" {
		t.Errorf("first user = %q, want child own", session.Messages[0].Content)
	}
	if got := session.Messages[1].Parts[0].Content; got != "child answer" {
		t.Errorf("assistant text = %q, want child answer", got)
	}
}

func TestParser_NestsSubagent(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()
	childExtra := fmt.Sprintf(
		`,"source":{"subagent":{"thread_spawn":{"parent_thread_id":%q}}}`, threadA)
	writeParserRollout(t, root, "2026-12-05T14-33-57", parserChild,
		parserMetaLine(parserChild, parserStamp(33, 57), cwd, "paginated", childExtra),
		parserTaskStarted(0, parserStamp(33, 57), "child-turn"),
		parserItem(1, parserStamp(33, 58), "child-turn", parserUserItem("child says")),
		parserItem(2, parserStamp(33, 59), "child-turn", parserAgentItem("child done")),
		parserComplete(3, parserStamp(33, 59), "child-turn"),
	)

	path := writeParserRollout(t, root, "2026-12-05T14-33-56", threadA,
		parserMetaLine(threadA, parserStamp(33, 56), cwd, "paginated", ""),
		parserTaskStarted(1, parserStamp(33, 57), "turn-1"),
		parserItem(2, parserStamp(33, 58), "turn-1", parserUserItem("parent")),
		parserItem(3, parserStamp(33, 59), "turn-1", parserSubagentItem(parserChild, "/root/worker")),
		parserItem(4, parserStamp(34, 0), "turn-1", parserAgentItem("after child")),
		parserComplete(5, parserStamp(34, 0), "turn-1"),
	)

	session, err := NewParser(NewStore(root)).parsePath(path)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(session.Messages))
	}
	parts := session.Messages[1].Parts
	if len(parts) != 2 || parts[0].Tool != "subagent" {
		t.Fatalf("assistant parts = %#v, want a subagent call then text", parts)
	}
	wantSubParts := []agent.MessagePart{
		{Type: agent.PartText, Content: "child says"},
		{Type: agent.PartText, Content: "child done"},
	}
	if !reflect.DeepEqual(parts[0].SubParts, wantSubParts) {
		t.Errorf("SubParts = %#v, want %#v", parts[0].SubParts, wantSubParts)
	}
}

func TestParser_SkipsMissingSubagent(t *testing.T) {
	root := t.TempDir()
	path := writeParserRollout(t, root, "2026-12-05T14-33-56", threadA,
		parserMetaLine(threadA, parserStamp(33, 56), t.TempDir(), "paginated", ""),
		parserTaskStarted(1, parserStamp(33, 57), "turn-1"),
		parserItem(2, parserStamp(33, 58), "turn-1", parserUserItem("parent")),
		parserItem(3, parserStamp(33, 59), "turn-1", parserSubagentItem(threadB, "/root/missing")),
		parserComplete(4, parserStamp(33, 59), "turn-1"),
	)

	session, err := NewParser(NewStore(root)).parsePath(path)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	parts := session.Messages[1].Parts
	if len(parts) != 1 || parts[0].Tool != "subagent" {
		t.Fatalf("assistant parts = %#v, want one subagent call", parts)
	}
	if len(parts[0].SubParts) != 0 {
		t.Errorf("SubParts = %#v, want none for a missing child", parts[0].SubParts)
	}
}

func TestParser_UnsupportedFormats(t *testing.T) {
	t.Run("legacy", func(t *testing.T) {
		root := t.TempDir()
		path := writeParserRollout(t, root, "2026-12-05T14-33-56", threadA,
			parserMetaLine(threadA, parserStamp(33, 56), t.TempDir(), "legacy", ""))

		session, err := NewParser(NewStore(root)).parsePath(path)
		if err != nil {
			t.Fatalf("parsePath: %v", err)
		}
		wantTitle := "Older Codex format, not supported yet"
		if session.Title != wantTitle {
			t.Errorf("Title = %q, want %q", session.Title, wantTitle)
		}
		if len(session.Messages) != 1 || len(session.Messages[0].Parts) != 1 {
			t.Fatalf("messages = %#v, want one assistant text part", session.Messages)
		}
		if session.Messages[0].Role != "assistant" ||
			session.Messages[0].Parts[0].Type != agent.PartText ||
			session.Messages[0].Parts[0].Content != wantTitle {
			t.Errorf("placeholder message = %#v", session.Messages[0])
		}
	})

	t.Run("compressed", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, sessionsSubdir, "2026", "12", "05",
			"rollout-2026-12-05T14-33-56-"+threadB+".jsonl.zst")
		writeTestFile(t, path, "not zstd", time.Time{})

		session, err := NewParser(NewStore(root)).parsePath(path)
		if err != nil {
			t.Fatalf("parsePath: %v", err)
		}
		wantTitle := "Compressed Codex session, not supported yet"
		if session.SessionID != threadB {
			t.Errorf("SessionID = %q, want %q", session.SessionID, threadB)
		}
		if session.Title != wantTitle {
			t.Errorf("Title = %q, want %q", session.Title, wantTitle)
		}
		if len(session.Messages) != 1 || len(session.Messages[0].Parts) != 1 {
			t.Fatalf("messages = %#v, want one assistant text part", session.Messages)
		}
		if session.Messages[0].Parts[0].Content != wantTitle {
			t.Errorf("placeholder text = %q, want %q",
				session.Messages[0].Parts[0].Content, wantTitle)
		}
	})
}

func TestParser_ParseFileUnknownID(t *testing.T) {
	parser := NewParser(NewStore(t.TempDir()))

	_, err := parser.ParseFile(threadB)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("ParseFile error = %v, want ErrNotFound", err)
	}
}

func TestParser_FollowsRevertHistory(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()

	writeParserRollout(t, root, "2026-12-05T14-33-56", threadA,
		parserMetaLine(threadA, parserStamp(33, 56), cwd, "paginated", ""),
		parserTaskStarted(0, parserStamp(33, 56), "turn-1"),
		parserItem(1, parserStamp(33, 57), "turn-1", parserUserItem("kept user")),
		parserItem(2, parserStamp(33, 58), "turn-1", parserAgentItem("kept answer")),
		parserComplete(3, parserStamp(33, 58), "turn-1"),
		parserTaskStarted(4, parserStamp(33, 59), "turn-2"),
		parserItem(5, parserStamp(34, 0), "turn-2", parserUserItem("dropped user")),
		parserItem(6, parserStamp(34, 1), "turn-2", parserAgentItem("dropped answer")),
		parserComplete(7, parserStamp(34, 1), "turn-2"),
	)

	extra := fmt.Sprintf(
		`,"history_base":{"thread_id":%q,"end_ordinal_exclusive":4,"end_byte_offset":1}`,
		threadA)
	path := writeParserRollout(t, root, "2026-12-05T14-40-00", threadA+"_"+rolloutA,
		parserMetaLine(threadA, parserStamp(40, 0), cwd, "paginated", extra),
		parserTaskStarted(0, parserStamp(40, 0), "turn-3"),
		parserItem(1, parserStamp(40, 1), "turn-3", parserUserItem("revert user")),
		parserItem(2, parserStamp(40, 2), "turn-3", parserAgentItem("revert answer")),
		parserComplete(3, parserStamp(40, 2), "turn-3"),
	)

	session, err := NewParser(NewStore(root)).parsePath(path)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 4 {
		t.Fatalf("got %d messages, want 4: %#v", len(session.Messages), session.Messages)
	}
	want := []string{"kept user", "revert user"}
	for i, text := range want {
		if session.Messages[i*2].Content != text {
			t.Errorf("user %d = %q, want %q", i, session.Messages[i*2].Content, text)
		}
	}
	if got := session.Messages[1].Parts[0].Content; got != "kept answer" {
		t.Errorf("first answer = %q, want kept answer", got)
	}
	if got := session.Messages[3].Parts[0].Content; got != "revert answer" {
		t.Errorf("second answer = %q, want revert answer", got)
	}
	for _, message := range session.Messages {
		if message.Content == "dropped user" {
			t.Error("messages contain the turn at the history_base cut")
		}
	}
}

func TestParser_FollowsRevertOfRevert(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()

	writeParserRollout(t, root, "2026-12-05T14-33-56", threadA,
		parserMetaLine(threadA, parserStamp(33, 56), cwd, "paginated", ""),
		parserTaskStarted(0, parserStamp(33, 56), "turn-1"),
		parserItem(1, parserStamp(33, 57), "turn-1", parserUserItem("first user")),
		parserItem(2, parserStamp(33, 58), "turn-1", parserAgentItem("first answer")),
		parserComplete(3, parserStamp(33, 58), "turn-1"),
		parserTaskStarted(4, parserStamp(33, 59), "turn-2"),
		parserItem(5, parserStamp(34, 0), "turn-2", parserUserItem("first dropped")),
	)

	extra1 := fmt.Sprintf(
		`,"history_base":{"thread_id":%q,"end_ordinal_exclusive":4,"end_byte_offset":1}`,
		threadA)
	writeParserRollout(t, root, "2026-12-05T14-40-00", threadA+"_"+rolloutA,
		parserMetaLine(threadA, parserStamp(40, 0), cwd, "paginated", extra1),
		parserTaskStarted(0, parserStamp(40, 0), "turn-3"),
		parserItem(1, parserStamp(40, 1), "turn-3", parserUserItem("middle user")),
		parserItem(2, parserStamp(40, 2), "turn-3", parserAgentItem("middle answer")),
		parserComplete(3, parserStamp(40, 2), "turn-3"),
	)

	extra2 := fmt.Sprintf(
		`,"history_base":{"thread_id":%q,"end_ordinal_exclusive":4,"end_byte_offset":1}`,
		rolloutA)
	path := writeParserRollout(t, root, "2026-12-05T14-50-00", threadA+"_"+rolloutB,
		parserMetaLine(threadA, parserStamp(50, 0), cwd, "paginated", extra2),
		parserTaskStarted(0, parserStamp(50, 0), "turn-4"),
		parserItem(1, parserStamp(50, 1), "turn-4", parserUserItem("top user")),
		parserItem(2, parserStamp(50, 2), "turn-4", parserAgentItem("top answer")),
		parserComplete(3, parserStamp(50, 2), "turn-4"),
	)

	session, err := NewParser(NewStore(root)).parsePath(path)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 6 {
		t.Fatalf("got %d messages, want 6: %#v", len(session.Messages), session.Messages)
	}
	wantUsers := []string{"first user", "middle user", "top user"}
	for i, text := range wantUsers {
		if session.Messages[i*2].Content != text {
			t.Errorf("user %d = %q, want %q", i, session.Messages[i*2].Content, text)
		}
	}
	for _, message := range session.Messages {
		if message.Content == "first dropped" {
			t.Error("messages contain a line at the revert cut")
		}
	}
}

func TestParser_StopsHistoryCycle(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()

	extraA := fmt.Sprintf(
		`,"history_base":{"thread_id":%q,"end_ordinal_exclusive":0,"end_byte_offset":1}`,
		rolloutB)
	pathA := writeParserRollout(t, root, "2026-12-05T14-40-00", threadA+"_"+rolloutA,
		parserMetaLine(threadA, parserStamp(40, 0), cwd, "paginated", extraA),
		parserTaskStarted(0, parserStamp(40, 0), "turn-a"),
		parserItem(1, parserStamp(40, 1), "turn-a", parserUserItem("cycle A")),
		parserComplete(2, parserStamp(40, 1), "turn-a"),
	)

	extraB := fmt.Sprintf(
		`,"history_base":{"thread_id":%q,"end_ordinal_exclusive":0,"end_byte_offset":1}`,
		rolloutA)
	writeParserRollout(t, root, "2026-12-05T14-41-00", threadA+"_"+rolloutB,
		parserMetaLine(threadA, parserStamp(41, 0), cwd, "paginated", extraB),
		parserTaskStarted(0, parserStamp(41, 0), "turn-b"),
		parserItem(1, parserStamp(41, 1), "turn-b", parserUserItem("cycle B")),
		parserComplete(2, parserStamp(41, 1), "turn-b"),
	)

	session, err := NewParser(NewStore(root)).parsePath(pathA)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 2 {
		t.Fatalf("got %d messages, want 2: %#v", len(session.Messages), session.Messages)
	}
	if session.Messages[0].Content != "cycle B" || session.Messages[1].Content != "cycle A" {
		t.Errorf("cycle messages = %#v, want cycle B then cycle A", session.Messages)
	}
}

func TestParser_SkipsMissingHistoryBase(t *testing.T) {
	root := t.TempDir()
	extra := fmt.Sprintf(
		`,"history_base":{"thread_id":%q,"end_ordinal_exclusive":3,"end_byte_offset":1}`,
		rolloutB)
	path := writeParserRollout(t, root, "2026-12-05T14-40-00", threadA+"_"+rolloutA,
		parserMetaLine(threadA, parserStamp(40, 0), t.TempDir(), "paginated", extra),
		parserTaskStarted(0, parserStamp(40, 0), "turn-1"),
		parserItem(1, parserStamp(40, 1), "turn-1", parserUserItem("own user")),
		parserItem(2, parserStamp(40, 2), "turn-1", parserAgentItem("own answer")),
		parserComplete(3, parserStamp(40, 2), "turn-1"),
	)

	session, err := NewParser(NewStore(root)).parsePath(path)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if len(session.Messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(session.Messages))
	}
	if session.Messages[0].Content != "own user" {
		t.Errorf("first user = %q, want own user", session.Messages[0].Content)
	}
}

func TestParser_ForkTitle(t *testing.T) {
	tests := []struct {
		name  string
		index []string
		want  string
	}{
		{
			name:  "index title",
			index: []string{`{"id":"` + threadB + `","thread_name":"Indexed parent"}`},
			want:  "Indexed parent",
		},
		{
			name: "derived title",
			want: "parent question",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			cwd := t.TempDir()
			if len(tt.index) > 0 {
				writeParserIndex(t, root, tt.index...)
			}
			writeParserRollout(t, root, "2026-12-05T14-33-56", threadB,
				parserMetaLine(threadB, parserStamp(33, 56), cwd, "paginated", ""),
				parserTaskStarted(0, parserStamp(33, 56), "parent-turn"),
				parserItem(1, parserStamp(33, 57), "parent-turn", parserUserItem("parent question")),
				parserItem(2, parserStamp(33, 58), "parent-turn", parserAgentItem("parent answer")),
				parserComplete(3, parserStamp(33, 58), "parent-turn"),
			)

			extra := fmt.Sprintf(
				`,"forked_from_id":%q,"history_base":{"thread_id":%q,"end_ordinal_exclusive":2,"end_byte_offset":1}`,
				threadB, threadB)
			path := writeParserRollout(t, root, "2026-12-05T14-40-00", threadA,
				parserMetaLine(threadA, parserStamp(40, 0), cwd, "paginated", extra),
				parserTaskStarted(0, parserStamp(40, 0), "fork-turn"),
				parserItem(1, parserStamp(40, 1), "fork-turn", parserUserItem("fork own")),
				parserItem(2, parserStamp(40, 2), "fork-turn", parserAgentItem("fork answer")),
				parserComplete(3, parserStamp(40, 2), "fork-turn"),
			)

			session, err := NewParser(NewStore(root)).parsePath(path)
			if err != nil {
				t.Fatalf("parsePath: %v", err)
			}
			if session.ForkedFrom != tt.want {
				t.Errorf("ForkedFrom = %q, want %q", session.ForkedFrom, tt.want)
			}
			if len(session.Messages) != 2 {
				t.Fatalf("got %d messages, want only the fork's own 2", len(session.Messages))
			}
			for _, message := range session.Messages {
				if message.Content == "parent question" {
					t.Error("fork joined the parent's lines")
				}
			}

			markdown := agent.RenderMarkdown(session)
			head := markdown[:min(len(markdown), 512)]
			if strings.Contains(head, threadB) {
				t.Errorf("parent thread id appears in the first 512 bytes:\n%s", head)
			}
		})
	}
}

func TestParser_RevertedFork(t *testing.T) {
	root := t.TempDir()
	cwd := t.TempDir()

	writeParserRollout(t, root, "2026-12-05T14-33-56", threadB,
		parserMetaLine(threadB, parserStamp(33, 56), cwd, "paginated", ""),
		parserTaskStarted(0, parserStamp(33, 56), "parent-turn"),
		parserItem(1, parserStamp(33, 57), "parent-turn", parserUserItem("parent question")),
		parserItem(2, parserStamp(33, 58), "parent-turn", parserAgentItem("parent answer")),
		parserComplete(3, parserStamp(33, 58), "parent-turn"),
	)

	forkExtra := fmt.Sprintf(
		`,"forked_from_id":%q,"history_base":{"thread_id":%q,"end_ordinal_exclusive":2,"end_byte_offset":1}`,
		threadB, threadB)
	writeParserRollout(t, root, "2026-12-05T14-40-00", threadA,
		parserMetaLine(threadA, parserStamp(40, 0), cwd, "paginated", forkExtra),
		parserTaskStarted(0, parserStamp(40, 0), "fork-turn"),
		parserItem(1, parserStamp(40, 1), "fork-turn", parserUserItem("fork first")),
		parserItem(2, parserStamp(40, 2), "fork-turn", parserAgentItem("fork first answer")),
		parserComplete(3, parserStamp(40, 2), "fork-turn"),
	)

	revertExtra := fmt.Sprintf(
		`,"forked_from_id":%q,"history_base":{"thread_id":%q,"end_ordinal_exclusive":4,"end_byte_offset":1}`,
		threadB, threadA)
	path := writeParserRollout(t, root, "2026-12-05T14-50-00", threadA+"_"+rolloutA,
		parserMetaLine(threadA, parserStamp(50, 0), cwd, "paginated", revertExtra),
		parserTaskStarted(0, parserStamp(50, 0), "revert-turn"),
		parserItem(1, parserStamp(50, 1), "revert-turn", parserUserItem("fork revert")),
		parserItem(2, parserStamp(50, 2), "revert-turn", parserAgentItem("fork revert answer")),
		parserComplete(3, parserStamp(50, 2), "revert-turn"),
	)

	session, err := NewParser(NewStore(root)).parsePath(path)
	if err != nil {
		t.Fatalf("parsePath: %v", err)
	}
	if session.ForkedFrom != "parent question" {
		t.Errorf("ForkedFrom = %q, want parent question", session.ForkedFrom)
	}
	if len(session.Messages) != 4 {
		t.Fatalf("got %d messages, want 4: %#v", len(session.Messages), session.Messages)
	}
	for _, message := range session.Messages {
		if message.Content == "parent question" {
			t.Error("reverted fork joined the parent's lines")
		}
	}

	markdown := agent.RenderMarkdown(session)
	head := markdown[:min(len(markdown), 512)]
	if strings.Contains(head, threadB) {
		t.Errorf("parent thread id appears in the first 512 bytes:\n%s", head)
	}
}
