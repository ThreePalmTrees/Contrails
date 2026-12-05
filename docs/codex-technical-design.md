# Codex Support: Technical Analysis and Design

**Date:** 2026-12-05
**Companion to:** `docs/codex-support-plan.md`, which holds the research on how Codex stores sessions. This document says how the code should be built.
**Rules it follows:** `guides/SOLID.md` (the project's own north star: a new agent should need no changes to existing code) and `guides/go-style-guide.md` (the Uber Go style guide).

---

## 1. What "clean" means for this work

Each item below can be checked in review or by a command:

1. **Codex adds no new agent-type branch outside the composition root.** The composition root is the place in `app.go` that creates drivers, plus the Wails binding that lists Codex projects. No new `case AgentSourceCodex` appears in dispatch code.
2. **Each file in `agent/codex/` has one reason to change**, named at the top of the file.
3. **No global state in the new package.** The Codex root folder is passed in, never read from the environment deep inside the code. Tests run on `t.TempDir()`.
4. **Codex follows the style guide where the guide speaks:**
   - interface compliance is checked at compile time
   - errors are wrapped with `%w`, and each error is either handled or returned, never both
   - no goroutine is started without a way to stop it and wait for it
   - mutexes are zero-value fields, not embedded
   - functions are grouped and ordered as the guide says
   - nesting is reduced
5. **It is consistent with the existing code where the guide and the code disagree.** Times stay `int64` milliseconds at package edges, because `agent.ParsedSession` and every other driver use that.
6. **The gates pass:**
   - `gofmt -l agent/codex` prints nothing.
   - `go vet ./...` passes.
   - `go test ./...` passes.
   - `go test -race ./agent/codex/ ./agent/fswatch/` passes.
   - `yarn build` passes. It runs `tsc`, the only check the frontend has.
7. **No new dependency** without the client's yes. zstd is the only one in view, and it is deferred (section 4, D1 `rollout.go`).

---

## 2. Technical analysis: the code Codex lands in

Baseline on 2026-12-05: `go vet ./...` passes, and every Go package's tests pass.

### A1. Each new agent today adds branches to `app.go` (an Open-Closed gap)

`agent/driver.go` says adding an agent needs "no changes to existing code". In practice OpenCode needed changes in all of these places:

- the `processFileWithSource` switch (`app.go:1064`)
- the `ListChatFiles` switch (`app.go:1337-1475`, one case of about 30 lines per agent)
- the `PreviewChatFile` switch (`app.go:1687`)
- a `Browse…Projects` method (`app.go:1842`, `1851`, `1922`)
- an `On…DatabaseChanged` method

Added the same way, Codex would be the fifth case in each switch and a third copy of the change handler.

### A2. The two change handlers are copies

`OnCursorDatabaseChanged` (`app.go:1861-1916`) and `OnOpenCodeDatabaseChanged` (`app.go:1932-1991`) are the same code once the agent names are swapped. Diffed: only two comments differ. Each one:

1. loads the projects
2. finds the driver
3. for each active project with that source, emits `<type>:changed`
4. runs `ProcessAll` in a goroutine
5. updates `lastProcessed`
6. tracks analytics

### A3. The two database drivers repeat their watcher

`agent/cursor/driver.go` and `agent/opencode/driver.go` each hold the same machinery:

- a registered-projects map
- start the watcher on the first project and stop it on the last
- `startWatcherLocked` / `stopWatcherLocked` with stop and done channels
- a 2-second `bep/debounce` and an event loop

Cursor adds reference-counted watch folders. The two copies differ in the event filter and the folders watched. Codex needs the same machinery a third time, plus adding a watch when a new day folder appears.

### A4. The "sessions by id" shape is now shared by three agents

- Cursor has `ListComposers(workspacePath)` returning `{ID, Name, CreatedAt, LastUpdatedAt}`, and `Parser.ParseFile(composerID)`.
- OpenCode has `ListSessions(directory)` returning `{ID, Title, CreatedAt, LastActivityAt}`, and `Parser.ParseFile(sessionID)`.
- Codex needs exactly this: list a project's sessions, and parse one session by id.

`guides/SOLID.md` Step 3 deferred this design ("SessionSource … defer until we see Cursor/Antigravity data formats"). With a third case, the decision is due.

### A5. The frontend repeats each agent

- `AddProjectDialog.tsx` (1,040 lines) holds four copies of the same state per agent: list, loading, search, selected.
- It has 71 OpenCode-specific lines.
- It picks the default tab with conditions that name every other agent (`vscodeSource && !claudeSource && !cursorSource && !opencodeSource`). Each agent adds a term to every condition.
- The agent-type union `"vscode" | "claudecode" | "cursor" | "opencode"` is written out in at least four places (`AddProjectDialog.tsx:25`, `:32`; `ProjectDetail.tsx:294`, `:354`).
- `ProjectDetail.tsx` and `useChatFilesCache.ts` subscribe to `cursor:changed` and `opencode:changed` by name.

### A6. Test gaps where shared code would change

- `ListChatFiles` has no test.
- The Cursor driver and scanner have no tests; only the parser has.
- The frontend has no tests; `tsc` is the only check.
- The OpenCode change handler has app-level tests (`app_test.go:1297-1400`), using a recording driver placed in `app.drivers`. That seam works for the shared handler too.

### A7. Hygiene

- `gofmt -l` lists 10 existing files. This predates the Codex work and is not part of it.
- No linter is installed. `lefthook.yml` runs `go vet`, `go test` and the frontend build before each commit.
- `agent/opencode` reads its data folder through functions that look up the environment themselves (`openDB`, `dataDir`). That is why its tests need an in-memory database. Codex should take its root as a value instead.

---

## 3. The main decision: tidy first, then add Codex

**Decision:** do a small, behaviour-preserving refactor ("Phase 0") before writing Codex code. Codex then plugs into it.

**Why:** Codex is the third agent of the "watch a global store, list sessions by id" kind. Two copies are a coincidence; three copies are a pattern, and this is the cheapest moment to extract it. The extraction also completes `guides/SOLID.md` Step 3 and makes the claim in `agent/driver.go` true for this kind of agent.

**Rejected alternative:** add Codex as one more copy. It is faster by perhaps a day. It leaves `app.go` with five-way switches, three identical handlers and three watcher loops. Each later agent pays again, and every bug fix in one copy must be repeated in the others.

**Scope limit:** Phase 0 touches only what Codex would otherwise copy. VS Code and Claude Code keep their current paths. Their watching works differently (a shared folder watcher and a Stop-hook signal), and changing them gains Codex nothing.

### Phase 0 parts

Each part is independently shippable, keeps behaviour the same, and is checked by existing tests plus the characterization tests named.

**P0-1. One change handler.**
- Add `agent.ChangeHandler` with one method, `OnSourceChanged(sourceType string)`.
- The App implements it once. The two copies collapse into one function, parameterised by source type.
- The emitted event stays `<sourceType>:changed`, so the frontend keeps working unchanged.
- Cursor and OpenCode take `agent.ChangeHandler`, and their own `ChangeHandler` interfaces are deleted.
- The existing OpenCode handler tests (`app_test.go:1321`, `:1366`) call `OnOpenCodeDatabaseChanged`, which this step deletes. They are rewritten, not kept unchanged. Their assertions (the `<type>:changed` event, `ProcessAll` called with the source's folder, inactive and foreign sources skipped) move into a table test over `cursor` and `opencode` that calls `OnSourceChanged`.
- Done when that table test passes.

**P0-2. One watcher helper: a new package `agent/fswatch`.**
- It owns: start on first use, stop on last; reference-counted folders (`Add(dir)` / `Remove(dir)`); one debounced callback; an event filter given by the caller; stop and done channels; and waiting for the goroutine on stop.
- Cursor and OpenCode drivers use it, and their watcher code is deleted.
- It must also meet four rules, all found in QA:
  1. The count that starts and stops the watcher (registrations per workspace path, counted since CONTR-73) is separate from the set of watched folders. A folder added at runtime has no owner and must not keep the watcher alive or be removed by one project leaving.
  2. `Add` is safe to call from the event loop's own goroutine (the Codex filter adds new folders there). `Stop` releases the lock while it waits for the loop, as Cursor's `stopWatcherLocked` already does, or it deadlocks.
  3. A debounced callback that fires after `Stop` does nothing. `bep/debounce` cannot cancel, so guard the callback with a stopped flag.
  4. An optional periodic trigger feeds the same debounced callback, stopped and waited on like the loop. Codex needs it (D3).
- Done when the OpenCode and Cursor driver tests (including the two `TestWatcherStaysActiveUntilLastDeactivation` tests from CONTR-73) and a new `fswatch` test run with `-race` all pass. The OpenCode test `TestDriver_ActivateDeactivateWatcherLifecycle` reads private fields and is rewritten against behaviour. That test checks: start on first registration, stop on last; Add from inside the loop; the debounce merges a burst into one call; no callback after Stop; and Stop waits for the loop.

**P0-3a. Every driver names its parser.**

Today `processFileWithSource` (`app.go:1064`) and `PreviewChatFile` (`app.go:1687`) carry the same four-way switch. Each case only builds a parser and calls `ParseFile(string)`. The string is a path for VS Code and Claude Code, and an id for Cursor and OpenCode.

- Add `Parser() SessionParser` to `agent.AgentDriver`. This is the method `guides/SOLID.md` Step 2 first proposed.
- Each driver returns its parser in one line.
- Both switches become `app.drivers[type].Parser().ParseFile(x)`.
- Keep today's fallback: an empty or unknown source type uses the VS Code driver, as the `default:` cases do now.

This removes the switches for all four agents, not only the id-based ones. Three facts from QA shape it:
- The guard tests are `TestProcessSingleFile_*` (`app_test.go:976-996`). They are the only tests that run the switch. The `TestProcessFileReturn_*` tests go through `processFileReturn` (`app.go:1097`), which hard-codes the VS Code parser and never reaches the switch.
- `NewApp()` registers no drivers. Startup registers them at `app.go:89-92`, and returns before that if the VS Code watcher fails to start (`app.go:67-71`). Today the switch builds parsers directly, so preview, single-file processing and listing still work for Cursor and OpenCode in both cases. Two changes keep that without a per-agent fallback table, which would be the old switch again (second QA):
  - Startup registers the drivers that do not need the VS Code watcher (Cursor, OpenCode, later Codex) through one helper, `registerStoreDrivers`, called before the watcher is created. The early return then only loses VS Code and Claude Code, which cannot work without the watcher anyway.
  - The App gets one helper, `parserFor(sourceType)`. It returns the registered driver's parser, and otherwise a zero-value `vscode.Parser`, which is today's `default:` case. It never calls a method on a nil driver. The one behaviour change: after a failed startup, a Claude Code preview uses the VS Code parser and fails, where today it would work. Startup has already logged an error in that case, and live processing is down, so this is accepted.
- Adding `Parser()` to `AgentDriver` breaks the test fake `recordingDriver` (`app_test.go:1300-1319`). It gains one line. That is expected, and is listed in the change.

Add one preview test and one single-file test per source type before the change (work item 1). The `TestProcessSingleFile_*` tests and those new tests must pass unchanged after it.

**P0-3b. A session-catalog capability, finishing SOLID.md Step 3.** In `agent/driver.go`, add:
- `SessionSummary {ID, Title, CreatedAt, LastActivityAt}`, all times in Unix milliseconds.
- An optional interface `SessionCatalog` with one method, `ListSessions(watchDir string) ([]SessionSummary, error)`.

It is optional (Interface Segregation): only drivers whose sessions are addressed by id implement it. Because of `registerStoreDrivers` (P0-3a), these drivers are registered even when startup returns early. `ListChatFiles` gets one generic branch, "if the source's driver implements `SessionCatalog`, list through it", and the Cursor and OpenCode cases are deleted. Each agent's title rules move into its own `ListSessions`:
- Cursor uses the composer name, then `ExtractTitle`, and skips a session with no title.
- OpenCode falls back to the created time.

Characterization before the change: today `ListChatFiles` calls `cursor.ListComposers` and `opencode.ListSessions` directly, and those read the real databases through `os.UserHomeDir` and `OPENCODE_DB` / `XDG_DATA_HOME`. So there is no seam for a fake driver yet (found in QA). Write the test against small fixture databases instead:
- Point `OPENCODE_DB` at a temporary OpenCode database built with the schema helpers in `agent/opencode/schema_test.go`.
- Point `HOME` at a temporary folder holding a minimal Cursor `workspaceStorage` with one `state.vscdb`.

The test builds its App with `registerStoreDrivers`, so it is the same before and after the change (before the change, `ListChatFiles` simply does not use the drivers). Cursor's storage path differs per OS: `~/Library/Application Support` on macOS (from `HOME`), `os.UserConfigDir()` on Linux (from `XDG_CONFIG_HOME`), and `APPDATA` on Windows (`agent/cursor/paths_*.go`). The test sets all three to its temporary folder and builds the tree under the path for the current OS. The Cursor title fallback (`cursor.ExtractTitle`) reads the global `state.vscdb`, so the fixture includes one. The test records today's output: parsed, partially parsed, title fallback, ignored and category flags. The same test must pass after the change. After the change, a second test with a fake `SessionCatalog` driver covers the generic branch without databases.

**P0-4. One list of agents in the frontend.**
- A new `frontend/src/agents.ts` holds one entry per agent: `type`, label, logo, change-event name, and whether it uses the "scanned directory" tab.
- The `AgentType` union is derived from that list and imported everywhere the union is written out today.
- `ProjectDetail.tsx` and `useChatFilesCache.ts` subscribe to `<type>:changed` for each entry in a loop.
- Every other place that names each agent is rendered from the list too (second QA). Without this, a Codex source would have no card and could not be removed, no badge and no file icon, and a project using all four current agents could not add it:
  - the source cards with their edit and remove actions (`ProjectDetail.tsx:745-771`)
  - the "add agent" button, shown while any agent in the list is unused (`ProjectDetail.tsx:773`)
  - the chat-file icon and its title (`ProjectDetail.tsx:1171-1175`)
  - the project badges (`ProjectList.tsx:99`, `:199`)
  - the `App.tsx` reference at line 44.
- The default tab keeps today's rule, which opens a tab only when the project has exactly one source (`AddProjectDialog.tsx:126-137`): a VS Code-only project opens Claude Code, and any other single source opens VS Code. It is written once over the list instead of as one condition per agent. A rule like "the first unused agent" would change behaviour for projects with two or more sources (QA).
- A `ScannedDirectoryTab` component holds the list, loading, search and selection for directory agents. Cursor and OpenCode use it. Their results differ in field names: Cursor sends `{workspacePath, composerCount}` and OpenCode sends `{directory, sessionCount}`. Each `agents.ts` entry maps its agent's result to one shape `{directory, displayName, sessionCount, lastActivityAt}`. The Go types stay as they are, so the Wails models do not change.
- Done when `yarn build` passes, and a manual run adds, edits and removes a Cursor and an OpenCode source exactly as before, with the same cards, badges and icons.
- This is the riskiest part, because the frontend has no tests. It ships in two halves: first the list, the union, the event loop and the rendered spots above (P0-4a); then the tab component (P0-4b).

**P0-5. One title helper.** `deriveTitle` exists three times, unexported (`agent/claudecode/parser.go:787`, `agent/cursor/parser.go:469`, `agent/vscode/parser.go:1321`). Move it to the agent package as `agent.DeriveTitle`, used by every agent and by Codex. If the three copies behave differently, keep each difference as an option at the call site rather than three functions. Done when the three packages' parser tests pass unchanged.

After Phase 0, adding Codex outside `agent/codex/` means:
- one constant in `types.go`
- one line registering the driver in `app.go` startup
- one `BrowseCodexProjects` Wails binding (bindings are typed per agent, which `guides/SOLID.md` Step 5 accepts as composition-root wiring)
- one entry in `agents.ts`, plus the logo; the cards, badges, icons and tab follow from it
- one optional field on `agent.ParsedSession`, `ForkedFrom` (the parent's title), and the line in `agent/writer.go` that renders it when it is set. It is agent-neutral, and other agents leave it empty. It is part of Codex work item 12, with a writer test showing other agents' output is unchanged.
- the README and website text

---

## 4. Design of `agent/codex/`

### D1. Files and their single responsibilities

**`paths.go`: where Codex keeps things.**
- A `Store` value holds the root folder.
- `DefaultStore()` resolves the root once at startup: `$CODEX_HOME` if set and not empty, otherwise `~/.codex`. This is the only place that reads the environment.
- Methods give the sessions folder and the archived folder. `Resolve(threadID)` finds a thread's current file: live, archived, `.zst`, or the newest of several (see D5). `ResolveRollout(rolloutID)` finds one exact file by its rollout id, used to follow `history_base`.
- No other file builds a path.

**`rollout.go`: reading rollout files, knowing nothing about meaning.**
- Opens a file. `.jsonl` is read directly. `.jsonl.zst` returns a clear "compressed rollouts not supported yet" error until zstd is approved. This is the one place zstd will plug in.
- Yields raw lines with no size limit, using `bufio.Reader`, not `bufio.Scanner`.
- Reads only the first line (the meta), and gives the timestamp of the last line by reading the end of the file.
- A malformed line is counted and skipped, never fatal.

**`types.go`: the wire format.**
- Go structs for only the fields Contrails reads: the line envelope, `session_meta`, `turn_context`, the `item_completed` items, the turn markers, and the few `response_item` shapes used by fallbacks.
- Every struct has JSON tags.
- Item payloads stay `json.RawMessage` until a mapper decodes them, so an unknown item costs nothing.

**`meta.go`: what a rollout is.**
- From the first `session_meta` only, it gives: thread id, cwd (symlinks resolved), created time, subagent or not, parent thread id, `subagent_history_start_ordinal`, fork pointer, and history mode (paginated or legacy).
- It knows that a later `session_meta` line is replayed history.
- It checks for a subagent before it checks for a fork. A subagent with replayed history also carries `forked_from_id` (equal to its parent), and must not be labelled as a fork.
- It gives the file's **rollout id**, taken from the file name: the part after `_` in `<thread id>_<rollout id>.jsonl`, or the thread id when there is no `_` (`rollout_file_name.rs:47-60`). `session_meta` has no rollout id field.
- It reads `history_base`. Its `thread_id` field holds a **rollout id**, not a thread id (filled from `rollout_id` in `thread-store/src/local/paginated_fork.rs:136,158`). Each revert writes a file with a new rollout id (`revert_thread.rs:122`). So after a second revert, `history_base` names the first revert's file, not the thread (second QA).
- It does not decide revert or fork from the id alone. The parser does it from the base file (below).

**`scanner.go`: finding projects and sessions.**
- `BrowseProjects` and `ListSessions(workspacePath)` (D4).
- Owns the first-line cache, keyed on path, size and mtime, behind a mutex.

**`parser.go`: one session, from start to finish.**
- `Parser` holds the `Store`. `ParseFile(id)` satisfies `agent.SessionParser`; like Cursor and OpenCode, the string is an id, resolved through the `Store`. An internal `parsePath(path)` does the work, so tests can parse a fixture file directly (D2).
- It chooses the history reader by history mode, runs the turn assembler, nests subagents and fills the session header.
- **Following `history_base`:** the parser finds the base file with `Store.ResolveRollout(history_base.thread_id)` and reads that file's first `session_meta`.
  - **Revert:** the base file has the same thread id. The parser reads the base file up to `end_ordinal_exclusive`, following the base file's own `history_base` the same way, and then reads its own lines. A chain of reverts is followed to its start, with a visited set and a depth cap against bad data. Without this, a revert in the Codex TUI (backtrack, `tui/src/app/event_dispatch.rs:1045-1061`) would overwrite the contrail with only the turns after the revert. Reverts happen in normal TUI use, so this is in v1.
  - **Fork:** the base file has another thread id. The parser stops there and joins nothing. A reverted fork therefore joins its own earlier file but never its parent. It sets `ParsedSession.ForkedFrom` to the parent's title (from the index, or `agent.DeriveTitle`). The parent's thread id must not appear in the first 512 bytes of the contrail: `WriteParsedSession` (`agent/writer.go:113-127`) deletes every contrail whose first 512 bytes contain a session id it is rewriting, and `HandleDeletedFile` (`app.go:1026-1029`) banners the first match. Either would hit the fork's contrail when the parent changes (first QA).
  - **Base file missing** (deleted parent, or a base that cannot be found): parse the file's own lines only, and add nothing.
- **Legacy files in v1:** until `legacy.go` exists, a legacy file is listed with the title "Older Codex format, not supported yet" and is not parsed. It must not silently become an empty session with no contrail. A `.zst` file gets the same treatment.
- It contains no per-item logic.

**`turns.go`: the turn assembler.**
- A small state machine fed one typed record at a time.
- It opens an assistant message at `task_started` and the user message at `UserMessage`. It appends parts in order, marks `turn_aborted` as Canceled, and closes the message at `task_complete`.
- Three cases seen in real files (QA, then checked):
  - Items that arrive after `task_complete` (5 here, background commands killed at the end) attach to the last assistant message.
  - A second `UserMessage` inside one turn (a mid-turn steer, 1 here) closes the current assistant message, adds the user message, and opens a new assistant message.
  - A `UserMessage` that is not the turn's first item is placed where it arrives, not moved to the top.
- A `task_complete` with a non-empty `error` (3 here) ends the message with the error text as a final part.
- It never reads files.

**`items.go`: item-to-part mappers.**
- A map from item type (`CommandExecution`, `FileChange`, `AgentMessage`, `Reasoning`, `Extension`, `CollabAgentToolCall`, `SubAgentActivity`, `ContextCompaction`, `UserMessage`) to a small function that turns one item into message parts.
- An unknown type maps to a generic tool call named after the type.
- Adding an item type is one function plus one map entry, so the parser is open to extension without changing it.

**`fallback.go`: what the item stream misses.**
- A tool call becomes a failed tool call only when its output says it was rejected or never ran (for example `Script failed` with `exec_command failed … Rejected`), and no item reports it. Missing items alone mean nothing: about 46 of 157 `exec` calls have no item and finished normally (`Script completed`) or were still running (QA, then checked). There is no id that links a call to its items, so the rule reads the output text.
- A plain-text inter-agent `FINAL_ANSWER` becomes text where it arrives.
- Each rule is one function with its own test.

**`subagents.go`: nesting.**
- Given a `SubAgentActivity started`, it resolves the child through the `Store`, parses it with the same parser starting at its own history start, and returns its parts as `SubParts`.
- It has a depth cap and guards against cycles, using a set of visited thread ids.

**`legacy.go` (later, step 7 of the plan):** a second history reader for `history_mode: legacy`. It maps the old events (`exec_command_end`, `patch_apply_end`, …) to the same typed records the turn assembler already eats. The assembler and mappers do not change. This is the Strategy pattern: the parser depends on a `historyReader` interface with two implementations.

**`driver.go`: the `agent.AgentDriver` plus `agent.SessionCatalog` for Codex.**
- Registration, the skip map and `ProcessAll`.
- It uses `agent/fswatch` (D3) and holds no watcher code of its own.

Each file gets a `_test.go` beside it. Compile-time checks:
- `var _ agent.AgentDriver = (*Driver)(nil)`
- `var _ agent.SessionCatalog = (*Driver)(nil)`
- `var _ agent.SessionParser = (*Parser)(nil)`

### D2. Parsing pipeline

```
file ──rollout.go──▶ raw lines ──historyReader──▶ typed records ──turns.go──▶ messages
                                     (paginated │ legacy)              │
                                                                       ├─ items.go mappers
                                                                       ├─ fallback.go rules
                                                                       └─ subagents.go (recursion through parser.go)
messages ──parser.go──▶ agent.ParsedSession ──(existing)──▶ ApplyContrailFilters ──▶ WriteParsedSession
```

- The parser returns errors wrapped with context (`fmt.Errorf("codex: parse %s: %w", id, err)`) and never logs. Only the driver logs, once (the guide's "handle errors once").
- One bad line does not fail a session. A session with no messages returns an empty `ParsedSession`, which `ProcessAll` already skips.

### D3. Change detection

The design follows the OpenCode driver: one debounced trigger for the whole store, then per-project processing that skips what has not changed. What it watches is limited, because on macOS fsnotify's kqueue backend opens one file handle for every file in every watched folder (fsnotify README, "kqueue"). Watching every day folder and `archived_sessions/` would hold thousands of handles open for a heavy user (QA).

1. `fswatch` watches the Codex root folder itself (a few dozen entries), `sessions/`, the current year and month folders, and the last two day folders.
   - The root folder is watched, not the file `session_index.jsonl`: Codex creates that file only on the first rename, and rewrites it through a temporary file and a rename when a named thread is deleted (`rollout/src/session_index.rs:62-66, 76-118`). A watch on the file itself would fail when the file is missing, and go silent after the first replacement (second QA). The filter keeps root events only for `session_index.jsonl`.
   - When a new folder is created, the filter adds it and walks it, adding any folders already inside. On the first session of a month, Codex creates `MM/DD` in one call, and no event arrives for `DD` (first QA).
   - The window moves forward by date: folders older than the last two days, including last month's or last year's folders, are removed.
   - `fswatch` keeps its counted folder list across a stop and a start, and watches every folder in it again on the next start. Folders the filter adds at runtime therefore survive a stop. The driver must `Remove` the folders that leave the window itself; the watcher never forgets them (Phase 0 QA).
2. A periodic check, about once a minute, catches everything the window does not see: a resumed old session writing to an old day folder, archive moves and deletions. It walks `sessions/` and `archived_sessions/` and builds a store signature from each file's path, size and mtime, plus the index file's. It fires the debounced callback only when the signature differs from the last one. Firing every minute without a change would emit `codex:changed` every minute and make the frontend reload the file list of every Codex project. The first check after the watcher starts always fires, which covers anything changed while the app was closed.
3. Any trigger, debounced over 2 seconds for the whole store, calls `OnSourceChanged("codex")`. The App runs `ProcessAll` for each active Codex project.
4. `ProcessAll` lists the project's sessions through the cached scanner and skips any whose **signature** has not changed. The signature is the size and mtime of the parent file and of each child file, plus the resolved title. Including the children means a change in a subagent refreshes its parent. Including the title means a rename in Codex, which only appends to `session_index.jsonl` and never touches the rollout, refreshes the contrail (QA).

The cost of a trigger is one `stat` per session file of the active projects, plus first-line reads for files the cache has not seen. Measure this on a tree of a few thousand files before calling the step done.

`LastActivityAt` for `ListChatFiles` is the newest mtime among the parent and child files. This is cheaper than reading last lines, and it works on `.zst` files. One trade-off: a file replaced by compression or migration shows as "partially parsed" once, until it is re-processed. That is acceptable, because re-processing is idempotent.

### D4. Scanner

- `BrowseProjects` walks `sessions/` once, reads first lines through the cache, drops subagents, and groups by resolved cwd. It returns `{directory, displayName, sessionCount, lastActivityAt}`, the same JSON shape as OpenCode's `ScannedProject`, so P0-4's `ScannedDirectoryTab` serves both.
- `ListSessions(workspacePath)` matches cwd equal to the workspace, the same rule OpenCode uses (`agent/opencode/scanner.go:128-131`). It returns `[]agent.SessionSummary`. Matching sub-folders too would let two projects, `/a` and `/a/b`, both claim a session run in `/a/b` and write it twice (QA). Each project runs its own listing, so only an exact match keeps one owner per session.
- It returns one entry per thread id. After a revert, the old file and the new file both carry the same id in their first line.
- Archived sessions are included, because an archived file still exists.
- Titles come from `session_index.jsonl`, read once per scan. A rename appends a line; deleting a named thread rewrites the file without that thread's lines. The newest entry for an id wins, and an empty name clears the title (`codex-rs/rollout/src/session_index.rs`). Otherwise the title falls back to the first user message, through `agent.DeriveTitle`. That fallback reads further than the first line, so it is cached with the same key.

### D5. Identity and file resolution

- The id everywhere is the thread id. `ChatFileInfo.FilePath` holds it, so ignore lists and categories survive archive, compression and revert.
- `Store.Resolve(id)` looks in `sessions/` and then `archived_sessions/`, accepting `name.jsonl`, `name.jsonl.zst` and `<id>_<rollout id>.jsonl`. When there are several, it takes the newest by mtime, and the parser joins its `history_base` chain (D1, parser.go), so no history is lost. `ResolveRollout(rolloutID)` matches the rollout id in the file name instead (D1, meta.go).
- **Deletion needs new plumbing.** No Go code flags deletions today. Only the frontend calls `HandleDeletedFile`, and only for VS Code "removed" events (`frontend/src/hooks/useProjects.ts:130-133`). Cursor and OpenCode deletions are ignored. The design:
  - `agent.ProcessCallbacks` gains `OnSessionGone(sessionID, outputDir string)`, which the App wires to `HandleDeletedFile`.
  - The output folder is not proof that this machine had a session. The README suggests committing `contrails/` (`README.md:306`), so it can hold Codex contrails written on other machines, whose ids never resolve here. A sweep over the output folder would put the deleted banner on all of them (second QA).
  - So the driver keeps a small **seen set**: the thread ids of Codex contrails this install has written, per output folder, saved in the app's config folder next to the projects file. It survives restarts.
  - At the end of each `ProcessAll`, for each id in the seen set that no longer resolves, the driver calls `OnSessionGone` and drops the id from the set. Contrails from other machines are never in the set, so they are never touched.
  - The sweep is skipped when `sessions/` is missing or cannot be read, so a wrong or unmounted Codex root never flags anything.
  - This runs on every trigger, including the first one at startup, so a `codex delete` made while Contrails was closed is flagged too.
  - A remove-then-create pair from archive, compression or migration never triggers it, because the id still resolves.
  - The same callback can later serve Cursor and OpenCode. That is out of scope here.

### D6. Concurrency

- One watcher goroutine per driver, owned by `fswatch`, stopped and waited on when the last project deactivates.
- `ProcessAll` may run from the App's change goroutine and from "Process All Now" at the same time. The skip map and the scanner cache are each guarded by a mutex. Parsing itself shares no state.
- Runs for one project do not overlap. A slow run on a busy session can still be going when the next trigger fires, and two runs would both see an unchanged signature and write the same file. The driver keeps a per-project "running" flag, and a trigger that finds it set marks the project to run once more afterwards (QA).
- No `init()` and no package-level mutable variables.

---

## 5. Testing strategy

- **Unit tests per file:**
  - `rollout_test` covers a 7 MB line, a malformed line, the first line only, the last-line time, and a `.zst` name giving the clear error.
  - `meta_test` covers top-level, subagent, replayed second meta, fork and legacy meta.
  - `turns_test` covers normal, aborted and resumed turns (two turn pairs), items after `task_complete`, a mid-turn user message, and a turn that ended in an error.
  - `items_test` is one table test over each mapper, including the `-c` versus `-lc` command shapes and an unknown item.
  - `fallback_test` covers the rejected command, a call with no item that completed normally (no failure shown), and the follow-up answers.
  - `subagents_test` covers nesting, history start, the depth cap and a cycle.
  - `meta_test` also covers a subagent that carries `forked_from_id` and is not labelled a fork.
  - `parser_test` covers a revert (base file joined up to `end_ordinal_exclusive`), a revert of a revert (chain followed through rollout ids), a fork (no parent id in the first 512 bytes, `ForkedFrom` set), a reverted fork (its own earlier file joined, not the parent's), and a missing base file.
  - `meta_test` also covers the rollout id from both file-name forms.
  - `scanner_test` covers grouping, symlinks, exact-folder matching, archived sessions, one entry per thread after a revert, newest-wins titles with an empty name clearing the title, and the cache.
  - `driver_test` covers signature skipping, a child refreshing its parent, a rename refreshing the contrail, deleted versus moved, deletion found at startup, a contrail from another machine in the output folder left untouched, no sweep when `sessions/` is missing, no callback from the periodic check when nothing changed, and no overlapping runs per project.
  - `agent/writer_test` covers `ForkedFrom`: the line appears when set, and output is unchanged when it is empty.
- **Fixtures:** in `testdata/fixtures/codex/`, built from the probe sessions listed in the plan (section 10 there), with ids, account fields, system instructions and user paths removed. A small Go test helper, not a script checked into the repo, builds temporary trees with day folders from the fixtures.
- **Characterization tests for Phase 0** are written before the refactor, not after.
- **Race:** `go test -race` for `agent/fswatch` and `agent/codex`.
- **By hand, once:** run `codex exec` in a watched project. The contrail appears and grows during the turn. Then run `codex archive` (the contrail stays) and `codex delete` (the banner appears).

## 6. Review checklist for each change

1. Does it add an agent-type branch outside the composition root? If so, it is wrong.
2. Does the file still have one reason to change?
3. Is every new exported name used outside its package? If not, unexport it.
4. Is each error either returned with context or logged, but not both?
5. Is every goroutine stoppable and waited for?
6. Are there no globals, and no environment reads outside `DefaultStore()`?
7. Does each test name say the behaviour it checks? Does it use `t.TempDir()`, never the real `~/.codex`?
8. Is there no commented-out code, no debug print and no scratch file?
9. Do the gates in section 1 pass, with their output pasted in the change description?

---

## 7. Work breakdown

Each item is small enough to hand over and review on its own. "Done when" is the check.

1. **P0 characterization tests.** `ListChatFiles` against fixture Cursor and OpenCode databases, with the App built by `registerStoreDrivers` (P0-3b); and one preview and one single-file test per source type. Done when they pass on today's code. (The planned Cursor shared-folder test showed that today's drivers lose live updates when one of two projects on a workspace is removed. That became bug CONTR-73, fixed with its own tests before item 3.)
2. **P0-1, one change handler.** Done when the `OnSourceChanged` table test passes, with `cursor` and `opencode` rows covering the event name, `ProcessAll` called with the source's folder, inactive and foreign sources skipped, and no driver registered.
3. **P0-2, `agent/fswatch`,** with Cursor and OpenCode moved onto it. Done when the Cursor and OpenCode driver tests (including CONTR-73's) pass, and `fswatch` passes with `-race`.
4. **P0-3a, `Parser()` on every driver,** with `registerStoreDrivers` and `parserFor`. Both parser switches are gone. Done when the `TestProcessSingleFile_*` tests and item 1's preview and single-file tests pass unchanged.
5. **P0-3b, `SessionCatalog`,** with Cursor and OpenCode implementing it and the `ListChatFiles` cases replaced. Done when item 1's `ListChatFiles` test passes unchanged.
6. **P0-4a, the frontend agent list:** the list, the union, the event loop and every rendered spot (cards, add button, file icon, badges, default tab). Done when `yarn build` passes and a manual run shows the same cards, badges and icons, and adds, edits and removes a Cursor and an OpenCode source as before.
7. **P0-4b, `ScannedDirectoryTab`.** Done when `yarn build` passes and the manual Cursor and OpenCode tab run behaves as before.
8. **P0-5, `agent.DeriveTitle`.** Done when the three packages' parser tests pass unchanged.
9. **`codex/paths.go`, `rollout.go`, `types.go`, `meta.go`** and their tests.
10. **`codex/turns.go`, `items.go`** and their tests, plus the cleaned fixtures.
11. **`codex/fallback.go`, `subagents.go`** and their tests. The nesting function takes the parse function as a value, so it is built and tested before `parser.go` exists.
12. **`codex/parser.go`:** the pipeline, nesting through `subagents.go`, revert joining, the fork line (`ParsedSession.ForkedFrom` and the writer line), and the "not supported yet" listing for legacy and `.zst` files. Done when `parser_test` and the writer test pass.
13. **`codex/scanner.go`, `driver.go`** (watch window, periodic check, signature, single-flight runs), wiring (constant, `registerStoreDrivers` entry, `BrowseCodexProjects`), `agents.ts` entry and logo.
14. **Deletion:** the `OnSessionGone` callback, the seen set, and the sweep. Archive needs no code beyond `Resolve`, and is checked here.
15. **README and website.**
16. **Later:** `legacy.go` once a sample exists; zstd once the client approves the dependency or Codex enables compression.

Items 1-8 can ship before any Codex code. Items 9-15 together are Codex v1.

---

## 8. Corrections this analysis made to the plan

- **Change detection** (plan section 4): a whole-store debounce, then per-project processing with a parent-plus-children signature. This replaces the per-file debounce and file-to-parent routing in the watcher.
- **Partially-parsed time** (plan section 4): the newest mtime of the parent and its children. This replaces reading the last line of every file, which would not work on `.zst` files.
- **Wiring** (plan section 8): with Phase 0, Codex adds no switch cases to `processFileWithSource`, `ListChatFiles`, `PreviewChatFile`, and no `OnCodexSessionsChanged`. The plan's per-switch steps are replaced by the generic branches.
- **Order of work** (plan section 12): Phase 0 comes first.
- **QA pass (Opus 5.5, 2026-12-05):** all 9 critical findings were checked against the code, the Codex source and the session files, and are fixed above:
  - P0-3a guard tests and the missing-driver fallback.
  - The P0-3b characterization seam.
  - The fallback rule for tool calls with no item.
  - Reverts in v1.
  - The fswatch ownership, nested-folder and deadlock rules.
  - Deletion plumbing.
  - The fork header and the 512-byte match.
  - `session_index.jsonl` renames and newest-wins titles.
  - Turn-assembler edge cases.

  The non-blocking findings are fixed as well: exact-folder matching, the default-tab rule, the Cursor and OpenCode field mapping, `DeriveTitle`, `task_complete` errors, and subagent-before-fork. One more non-blocking finding, kqueue's file handles on macOS, changed the watcher to a window of recent folders plus a periodic rescan (D3).
- **Second QA pass (Opus 5.5, end to end, 2026-12-05):** all findings checked and fixed above:
  - `history_base.thread_id` is a rollout id, so a second revert looked like a fork and lost history. Base files are now found by rollout id, and revert versus fork is decided from the base file's thread id.
  - The deletion sweep would banner contrails written on other machines in a committed `contrails/` folder. It now works from a persisted seen set, and skips when `sessions/` is unreadable.
  - Work items 2, 3 and 4 named checks that do not test their change. Item 1 gains a Cursor driver test.
  - The missing-driver fallback was the old switch in another form. Store drivers are now registered before the early return.
  - P0-4 missed the source cards, add button, file icon and badges.
  - Work items 9-12 overlapped and depended on later items. They are reordered.
  - Plan sections 1, 9 and 12 still described the pre-Phase-0 wiring, the recursive watcher and reverts as later work.
  - Non-blocking: `session_index.jsonl` is rewritten on delete and can be missing (the root folder is now watched), and the fork line needed a `ParsedSession` field.

  The manager's own read found three more: the periodic trigger would refresh every Codex project each minute (it now fires only on a changed store signature), Cursor's storage path differs per OS in the characterization test, and the zstd reference in section 1 pointed at the wrong section.
- **Parsing dispatch:** found while checking P0-3. `processFileWithSource` and `PreviewChatFile` only pick a parser, so a `Parser()` method on every driver (P0-3a) removes both switches for all agents. `SessionCatalog` is reduced to listing.
