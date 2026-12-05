# Codex Support Plan

**Date:** 2026-12-05
**Checked against:**
- Codex CLI 0.172.0 (Homebrew).
- The 39 session files from November in `~/.codex/sessions/` on this machine.
- Live `codex exec` runs made for this plan: turn timing, resume, fork, archive, delete, image input, forced compaction, `CODEX_HOME`, notify.
- The Codex source on GitHub (`openai/codex`, main at `6448628`, 2026-12-05).

**Status:** Research done, implementation not started.
**Design:** `docs/codex-technical-design.md` holds the technical analysis and the code design. Where the two documents disagree, the design is newer and wins.

This plan says what has to change in Contrails to support OpenAI Codex, and why. It names files and functions but does not give code. "Checked" means seen in real files, real runs or the Codex source. "Not checked" means an expectation.

---

## 1. Summary

Codex writes one append-only JSONL file per session, so it is closer to Claude Code than to Cursor or OpenCode. The work is:

1. A new package `agent/codex/` with paths, scanner, parser and driver.
2. A driver-owned file watcher on the Codex session folders. No hook and no change to Codex's config.
3. Wiring after the Phase 0 tidy-up from the design: one constant, one driver registration, one Browse binding (section 8).
4. One entry in the frontend agent list, which gives the Add Project tab, the source card, badge and icon. Plus the icon file, website and README changes.

The parser reads the `item_completed` events, which are what the Codex UI shows. It falls back to the raw model lines for the few cases those events miss. Subagents are separate files, nested into their parent's contrail.

Two Codex features are built into 0.172 but switched off, and they will change the files under Contrails' feet when Codex turns them on: compressing old session files, and rewriting old-format files into the current format. The design below handles both from the start (section 6).

---

## 2. How Codex stores sessions (checked)

### Where

- The root is `$CODEX_HOME` if it is set and not empty, otherwise `~/.codex` on every OS. Source: `find_codex_home` in `codex-rs/utils/home-dir/src/lib.rs`. Codex requires the folder to exist and resolves symlinks in it. A live run with `CODEX_HOME` set to an empty folder wrote its session and its index database there. On Windows that is `%USERPROFILE%\.codex`, because the default comes from the home folder; this is not run on a real Windows install.
- Live sessions are in `<root>/sessions/YYYY/MM/DD/rollout-<local time>-<thread id>.jsonl`. Codex creates one folder per day.
- Archived sessions are in `<root>/archived_sessions/`, a flat folder. The folder names are the constants `SESSIONS_SUBDIR` and `ARCHIVED_SESSIONS_SUBDIR` in `codex-rs/rollout/src/lib.rs`.
- File names (`codex-rs/rollout/src/rollout_file_name.rs`):
  - Normally the name ends in `<thread id>.jsonl`, and the thread id equals `session_meta.payload.id`.
  - A reverted thread gets a new file named `<thread id>_<rollout id>.jsonl` (section 6).
  - A compressed file gets `.zst` appended (section 6).
  - Take the thread id from `session_meta`, not from the file name.

### Databases are an index, not the source

- `<root>/state_5.sqlite` has a `threads` table with `rollout_path`, `cwd`, `title` (the first user message), `name` (a title the user gave), `archived`, `archived_at` and `source`. `<root>/thread_history_1.sqlite` holds items copied from the rollout files, recorded with their byte offsets in those files.
- Do not depend on them. The `_5` and `_1` in the names are schema versions. The database runs in WAL mode, and an `immutable=1` read showed an archived and then deleted thread as still live (checked).
- User-given titles are also in `<root>/session_index.jsonl`, a plain file of `{"id", "thread_name", "updated_at"}` lines. A rename appends a line, the newest line for an id wins, and an empty name clears the title. Deleting a named thread rewrites the file without its lines, through a temporary file and a rename. The file exists only after the first rename (`codex-rs/rollout/src/session_index.rs`). A rename never touches the rollout file.

### Life cycle (checked with live runs)

- **Writing:** the file grows during a turn, one line per event, at each tool call. A turn ends with `task_complete`, or with `turn_aborted` when interrupted.
- **Resume:** `codex exec resume <id>` appends new turns to the same file, with no second `session_meta`.
- **Fork:** `codex exec fork <id>` creates a new file with a new thread id. It does not copy the parent's lines. Its `session_meta` has `forked_from_id`, `forked_from_ordinal_exclusive` and `history_base: {thread_id, end_ordinal_exclusive, end_byte_offset}`, all pointing into the parent file. Despite its name, `history_base.thread_id` is the parent file's **rollout id** (section 6), which equals the parent's thread id only when the parent file has no `_<rollout id>` suffix. Its own lines continue the parent's numbering: a fork of a 43-line parent starts at ordinal 43.
- **Compaction:** nothing is removed. Codex appends a top-level `compacted` line (`message`, `replacement_history`, window ids; the summary is encrypted) and an `item_completed` with item type `ContextCompaction`. Old lines stay in place.
- **Archive:** `codex archive` moves the file unchanged into `archived_sessions/`.
- **Delete:** `codex delete` removes the file and the database row.
- **Line length:** lines reached 6.8 MB (image data in a tool output). The first line, `session_meta`, reached 29 KB because it carries the system instructions.

### Line format

Every line is `{timestamp, ordinal, type, payload}`, sometimes with `metadata`. `ordinal` is the line's position in the thread's history. The top-level types are listed in `RolloutItem`, `codex-rs/history/src/lib.rs`:

- `session_meta`
- `dynamic_tools_updated`
- `response_item`
- `inter_agent_communication`
- `inter_agent_communication_metadata`
- `compacted`
- `turn_context`
- `token_usage_record`
- `world_state`
- `security_risk_score`
- `retained_context`
- `event_msg`
- `realtime_item`

The same conversation appears twice:

- `response_item` lines are what the model sees: `message` (roles developer, user, assistant), `reasoning`, `function_call` / `function_call_output`, `custom_tool_call` / `custom_tool_call_output`, `agent_message` and others.
- `event_msg` lines with `payload.type = item_completed` are what the Codex UI shows. The item types seen are `UserMessage`, `AgentMessage`, `Reasoning`, `CommandExecution`, `FileChange`, `SubAgentActivity`, `CollabAgentToolCall`, `Extension` and `ContextCompaction`.
- Turn markers are `event_msg` `task_started` / `task_complete` / `turn_aborted`. The model is in `turn_context`. Everything else is noise for a contrail.

In 0.172 the model calls tools through one JavaScript `exec` tool, so a shell command in `response_item` is buried in JavaScript source. In `item_completed`, the same command is a clean `CommandExecution`. That difference is why the parser reads the item stream.

---

## 3. Which lines the parser reads (checked over all 39 files)

The item stream covers almost everything:

- All 99 assistant messages and all 71 reasoning records have a matching item.
- All 13 file changes have a `FileChange` item.
- All 11 subagents started have a `SubAgentActivity` item, and each names an existing child file.
- The one web search has an `Extension` item.
- 143 of 147 shell commands have a `CommandExecution` item.

What the item stream misses, and what to do:

1. **Commands that never ran.** 4 shell commands were rejected by the sandbox or interrupted before running. They exist only as a `custom_tool_call` with a failing output. Render each as a failed tool call with its error text. Decide this from the output text, not from the missing item: about 46 of 157 `exec` calls have no item but finished normally or were still running (design D1, `fallback.go`).
2. **Subagent answers.** 14 `agent_message` lines are plain text from a subagent to its parent ("Message Type: FINAL_ANSWER … Payload: …"). Each equals one of the child's `final_answer` messages, but not always the last one, because a child can take several follow-up tasks (3 of 14). Show each where it arrives in the parent. 27 other `agent_message` lines, and the task text of every `spawn_agent` call (14 of 14), are encrypted and cannot be shown. Show the subagent's role and path instead.
3. **Turns with no UserMessage.** 15 of 48 turns have no `UserMessage`. 14 of them are subagent turns started by an incoming agent message. 1 is a replayed history. This is expected, not lost content.
4. **Extra role-user messages.** 40 role-user `response_item` messages are injected context, not user input. Reading only `UserMessage` items drops them, which is correct.

Mapping to Contrails' types (`agent/contrail.go`):

- `UserMessage` becomes a user message. Its parts:
  - `text` parts are the content.
  - `local_image` parts are a path only, with no bytes, so render them as an attachment line. The image data is only in the `response_item` copy, as a base64 `input_image`. It could fill `Images`, but those lines are large. Recommend attachment-only in v1.
  - A `skill` part becomes an attachment line.
- `AgentMessage` becomes `PartText`. Both phases are shown, `commentary` and `final_answer`.
- `Reasoning` becomes `PartThinking` from `summary_text`, skipped when empty. It is empty unless the user sets `model_reasoning_summary = "detailed"` in their Codex config, and even then it is a one-line heading per step (checked). Say this in the README.
- `CommandExecution` becomes `PartToolCall` with `ToolDetail{Kind: "terminal", Command}`. `command` is always `[shell, flag, command string]`: 142 use `-lc` and 1 uses `-c`. Take the third element. A `PartToolResult` carries `aggregated_output` and the exit code.
- `FileChange` becomes one `PartFileEdit` per path. The kinds are `add` (with `content`) and `update` (with `unified_diff` and an optional `move_path`). Expect `delete` too.
- `Extension` becomes `PartToolCall`, named by `kind`: `web.search`, `image_gen.generation` or `clock.sleep`.
- `CollabAgentToolCall` (wait, send_message, followup_task) becomes a compact `PartToolCall`.
- `SubAgentActivity` with `kind: started` becomes the place where the child's parts are inserted as `SubParts` (section 5). The other kinds, `interacted` (16) and `completed` (14), are progress markers; skip them or show them as one short line.
- `ContextCompaction` becomes `PartCompaction`. The readable summary is encrypted, so the part only marks the place.
- A turn ending in `turn_aborted` marks its assistant message `Canceled`.
- `turn_context.model` becomes the message `Model`, and the first one becomes the session `Model`.
- Session header:
  - `SessionID` is the thread id from the first `session_meta`.
  - `CreatedAt` is `session_meta.timestamp`.
  - `Agent` is "Codex".
  - The title is the newest `session_index.jsonl` name if there is one. Otherwise derive it from the first `UserMessage` with `agent.DeriveTitle`, which Phase 0 moves out of `claudecode` (design P0-5). All 28 top-level files here have a user message.
- **Only the first `session_meta` counts.** One child file had a second `session_meta` at ordinal 1: a copy of the parent's, from replayed history. Classifying the file by that later line would make a subagent look like a top-level session.

Read lines with no fixed size limit, because lines reach 6.8 MB. The Claude Code parser's 10 MB ceiling (`agent/claudecode/parser.go:47`) is too close for comfort. Skip a line that is too large or malformed, and keep the rest of the session.

---

## 4. Discovery and watching

### Grouping sessions into projects

Codex sessions are global and sorted by date. The project is `session_meta.payload.cwd`, the first line of each file.

- `BrowseProjects()` walks `sessions/` and reads only the first line of each file. It skips subagent files, which have `source.subagent` or `parent_thread_id` in the first `session_meta`. It groups by normalised cwd, with a count and the newest time. Normalise with `filepath.EvalSymlinks`: rollouts say `/tmp/x` while Codex's own index says `/private/tmp/x` (checked).
- `ListSessions(workspacePath)` returns top-level sessions whose cwd is exactly the workspace, newest first, one entry per thread id. That is the same rule OpenCode uses. Matching sub-folders would let nested projects both claim a session (design D4).
- Cache first-line results keyed on path, size and mtime. A heavy user has thousands of rollouts.

### Real-time changes: watch files, do not install a hook

- `notify` is a config key that runs one program after each turn, with one JSON argument: `type: agent-turn-complete`, `thread-id`, `turn-id`, `cwd`, `client`, `input-messages` and `last-assistant-message`. It has no file path (checked). Only one program is allowed, and this user's config already uses it for Codex's Computer Use app.
- `hooks` (Stop, SessionStart, SubagentStop and others) are stable in 0.172, but each hook must be trusted through Codex's own trust flow before it runs. An untrusted Stop hook did not fire.

Files are enough, because Codex appends each event as it happens. So the Codex driver works like the OpenCode driver (`agent/opencode/driver.go`), with its own fsnotify watcher:

- Watch only a window: the root folder (for `session_index.jsonl`, which can be missing or replaced), `<root>/sessions/`, the current year and month, and the last two day folders. When a new folder is created, add it and walk it for folders already inside. On macOS, fsnotify opens one file handle per file in a watched folder, so watching every day folder would hold thousands open. A periodic check, about once a minute, catches the rest: resumed old sessions, archive moves and deletions. It fires only when a stat-based signature of the store changed, so an idle store causes no work (design D3).
- Debounce the whole store, about 2 seconds, then process every active Codex project, as the OpenCode driver does. Per-file debouncing and routing each changed file to its project and parent are not needed (design D3).
- `Setup` and `Teardown` do nothing. `Activate` and `Deactivate` register a workspace. The watcher starts with the first project and stops with the last. The shared `agent/fswatch` helper from Phase 0 does this (design P0-2).
- The shared `Watcher` in `watcher.go` cannot be reused. It filters to VS Code file names and exact folders.

### Skipping unchanged sessions

Keep a map from thread id to a signature: the size and mtime of the parent file and of each of its child files, plus the resolved title. Including the children means a subagent change refreshes its parent; including the title means a rename refreshes the contrail. Do not assume a size can only grow: compression and migration replace files (section 6), so any change means re-parse. For "partially parsed" in `ListChatFiles`, use the newest mtime among the parent and its children. That works on `.zst` files too.

---

## 5. Subagents (checked)

- Each subagent is its own file. The first `session_meta` has `source.subagent.thread_spawn` with `parent_thread_id`, `depth`, `agent_path`, `agent_nickname` and `agent_role`. All 11 children here are depth 1, and every `parent_thread_id` matches its parent file.
- The parent's `SubAgentActivity` (`kind: started`) names the child in `agent_thread_id`. Find the child file by thread id under `sessions/` or `archived_sessions/`. Parse it and insert its parts as `SubParts`, as Claude Code does for its `Agent` tool.
- A child can take several turns (follow-up tasks). Render all its turns in the nested block, and show each plain-text answer back to the parent where it arrives in the parent.
- **Replayed history in a child.** One child repeated the parent's history before its own work, and its `session_meta.subagent_history_start_ordinal` was 19. That field is the cut: skip lines before it. The child's own `task_started` was at ordinal 20, so also start at its first own turn. Codex's source says older ("legacy") subagents copied the parent's whole history into every child (`thread-store/src/local/rollout_migration/subagent.rs`), so expect this more in older files.
- Children never get their own contrail. A change to a child file refreshes the parent's contrail.
- For depth above 1, nest recursively with a cap. No example exists to test against.

---

## 6. Identity, archive, delete, fork, revert, compression, migration

- **The id is the thread id, not the path.** Archive, compression and revert all change the path. `IgnoredChats` and `ChatCategories` are keyed on `ChatFileInfo.FilePath`. So for Codex, `FilePath` is the thread id, as Cursor and OpenCode use their ids (`app.go:1440`, `app.go:1472`). `processFileWithSource` (`app.go:1059`) and `PreviewChatFile` (`app.go:1683`) resolve the id to the current file.
- **Resolving an id to a file:** look in `sessions/` and then `archived_sessions/`, and accept `.jsonl` or `.jsonl.zst`. If several files carry the thread id (a revert), take the newest by mtime. Codex itself keeps the current file only in SQLite (`threads.rollout_path`), so this is a best guess. Reading that column is the exact answer, but it brings back the database dependency.
- **Archived** sessions keep their contrail and stay listed. The file still exists, and Codex can unarchive it.
- **Deleted** (`codex delete`): no Go code flags deletions today; only the frontend does, and only for VS Code. The Codex driver keeps a persisted set of the thread ids it has written, and reports each one that no longer resolves through a new `ProcessCallbacks.OnSessionGone`. It must not judge from the output folder alone: the README suggests committing `contrails/`, so that folder can hold other machines' Codex contrails, whose ids never resolve here. The check is skipped when `sessions/` is unreadable. The App wires that to `HandleDeletedFile` (`app.go:1002`). The check runs on every trigger, including startup, so deletions made while Contrails was closed are found. Archive, compression and migration never trigger it, because the id still resolves (design D5).
- **Fork:** a fork is its own session with its own contrail, holding only its own lines. Add one line naming the parent by title only. The parent's thread id must not appear in the first 512 bytes of the contrail: `WriteParsedSession` and `HandleDeletedFile` match on the first 512 bytes, and would delete or banner the fork's contrail when the parent changes (design D1).
- **Revert** (Codex source, `thread-store/src/local/revert_thread.rs`): reverting a thread keeps the old file and writes a new `<thread id>_<rollout id>.jsonl`. The new file holds the kept history by reference through `history_base` and continues from there, with the same thread id. `history_base.thread_id` holds the base file's rollout id (`paginated_fork.rs:136,158`), so after a second revert it names the first revert's file, not the thread. Find base files by rollout id, and tell a revert from a fork by the base file's thread id. Users trigger it through the Codex TUI's backtrack, which edits an earlier prompt (`tui/src/app/event_dispatch.rs:1045-1061`). It is in v1: the parser follows the chain of base files, each up to its `end_ordinal_exclusive`, then reads the new file, and the scanner lists the thread once (design D1, D4).
- **Compression** (Codex source, `codex-rs/rollout/src/compression.rs`): a background job replaces files not modified for 7 days with `<name>.jsonl.zst` and deletes the plain file. It is behind the `local_thread_store_compression` feature, which is "under development, false" in 0.172. When Codex enables it, every old session becomes zstd. Contrails needs a zstd reader. Go has `github.com/klauspost/compress/zstd`, a new module dependency, so decide it with the client. Until then, a `.zst` file can be listed but not parsed, with a clear message.
- **Migration:** `codex migrate-rollouts` and the `background_paginated_rollout_migration` feature (off in 0.172) rewrite old-format files into the current format, replacing the file by rename. That is another reason to key on the id and treat a changed size as a full re-parse.

---

## 7. Older ("legacy") files

Every local file is `history_mode: "paginated"`. Files written by older Codex versions are `legacy`, the default when the field is absent. Codex's own converter documents the differences (`thread-store/src/local/rollout_migration/`):

- Legacy files have no `item_completed` lines. They store separate events instead: `user_message`, `agent_message`, `agent_reasoning` (and raw reasoning), `exec_command_end`, `patch_apply_end`, `mcp_tool_call_end`, `web_search_end`, `image_generation_end`, `context_compacted`, `entered_review_mode` / `exited_review_mode` and `thread_rolled_back`. `legacy_event.rs` maps each one to its modern item, and that file is the reference for Contrails' mapping.
- Older field shapes differ in places, such as string timestamps and renamed fields. `line_parser.rs` lists them.
- `thread_rolled_back { num_turns }` drops earlier turns from the model's view. `rollback.rs` defines which turns count. A contrail can keep them, marked as rolled back.
- Legacy subagent files repeat the parent's full history (section 5).

Recommendation: a second, small parsing path chosen by `session_meta.history_mode`, using the event mapping above. Users can also convert old files with `codex migrate-rollouts`, but Contrails should not ask them to. No legacy file exists here, so get one sample from a user with older Codex history before calling this done.

---

## 8. Wiring in the app

This assumes Phase 0 from `docs/codex-technical-design.md` is done first. It gives one shared change handler, a `Parser()` method on every driver (which removes the parser switches in `processFileWithSource` and `PreviewChatFile`), and one generic `SessionCatalog` branch in `ListChatFiles`. Codex then needs only:

1. `types.go`: add `AgentSourceCodex AgentSourceType = "codex"`, and add "codex" to the comments that list source types (lines 34-40, 97). The source's `WatchDir` is the workspace folder.
2. `app.go` startup (`app.go:89-92`): register the Codex driver, built with `codex.DefaultStore()`, the App as its `agent.ChangeHandler`, and the logger.
3. `BrowseCodexProjects()` next to `BrowseOpenCodeProjects` (`app.go:1922`). It is the only new Wails binding.
4. Analytics: no new events. The shared change handler passes the source type.
5. Tests: the Phase 0 table tests gain a `codex` row.

Without Phase 0, Codex would add a fifth case to three switches and a third copy of the change handler. The design document explains why that path is rejected.

---

## 9. Frontend, website, README

After the Phase 0 frontend list (design P0-4), Codex needs one entry in `frontend/src/agents.ts`. The Add Project tab, the source card, the badge, the chat-file icon and the `codex:changed` listener all come from that entry. Sources are pushed as `{type: "codex", watchDir: directory}`.

- Wails bindings regenerate themselves (`frontend/wailsjs/go/…`).
- Icon: `frontend/src/assets/images/codex.png` and `website/icons/codex.png`, from OpenAI's official brand assets. Check their usage rules first.
- `website/index.html`: the meta description (line 7), a hero badge (around line 54), the agents subtitle (line 324) and an agent card (around line 342). Use "Coming Soon" until release.
- `README.md`: the intro (line 18), a Supported Agents row, the auto-discovery text, and the `model_reasoning_summary` note.

---

## 10. Tests and fixtures

- Build fixtures from real rollouts in `testdata/fixtures/codex/`. The probe sessions from this research cover most cases:
  - a plain chat
  - commands with output and exit codes
  - a command rejected before it ran
  - a file add and a file update
  - an aborted turn
  - a resumed session
  - a fork
  - a forced compaction
  - an image input
  - a parent with children, including the child with replayed history and the child with several follow-up tasks
  - a line over 1 MB
  - a malformed line
  - a second `session_meta` line
- Clean fixtures before committing. `session_meta` carries `creator_user_id`, `creator_account_id` and the full system instructions. Replace the ids, cut the instructions, and remove local paths that name the user.
- Parser tests in the style of `agent/opencode/parser_test.go`.
- Scanner tests on a temporary tree with date folders, `archived_sessions/`, a `.zst` name and an `_<rollout id>` name.
- Driver tests: a child change refreshes its parent; a remove plus a create of the same thread is not a deletion; size, mtime and title decide skipping; another machine's contrail is never flagged. The design's section 5 has the full list.
- One end-to-end check by hand: run `codex exec` in a watched project, and see the contrail appear and grow during the turn.

---

## 11. Risks and open questions

- **Legacy files:** the mapping is known from Codex's source, but no sample has been run (section 7).
- **Compression:** switched off today. When Codex enables it, Contrails needs a zstd dependency (section 6). The client decides whether to add it now or when the feature ships.
- **Reverts:** handled in v1 (section 6), from the source only. No reverted file exists locally to test against; create one with the TUI's backtrack before calling it done.
- **Format drift:** Codex changes quickly. The JavaScript `exec` wrapper, encrypted messages between agents and the paginated format are all recent. Keep the parser tolerant: an unknown item type becomes a generic tool call by name, and an unknown line type is skipped.
- **Windows:** the path rule is the same in the source. Not run on Windows.
- **Interactive sessions:** all live checks used `codex exec`. The two local TUI sessions have the same format, but TUI timing, compaction and forks were not measured.
- **Turn-end hooks:** not needed by this design. Stop-hook behaviour after trust is unproven.

---

## 12. Order of work

The design's section 7 is the order of work, one item per ticket. In short: the Phase 0 tidy-up first (items 1-8), then the Codex package from the bottom up (paths and metadata, turns and items, fallbacks and subagents, the parser with revert and fork, the scanner and driver with wiring, deletion), then README and website (items 9-15, together v1). Legacy files and zstd come later.
