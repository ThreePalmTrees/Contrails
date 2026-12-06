# Contrails ✈️

[![macOS](https://img.shields.io/badge/macOS-supported-brightgreen)](https://github.com/ThreePalmTrees/Contrails/releases/latest)
[![Windows](https://img.shields.io/badge/Windows-supported-brightgreen)](https://github.com/ThreePalmTrees/Contrails/releases/latest)
[![Linux](https://img.shields.io/badge/Linux-supported-brightgreen)](https://github.com/ThreePalmTrees/Contrails/releases/latest)
[![License](https://img.shields.io/github/license/ThreePalmTrees/Contrails)](LICENSE)
[![Latest Release](https://img.shields.io/github/v/release/ThreePalmTrees/Contrails)](https://github.com/ThreePalmTrees/Contrails/releases/latest)

<p align="center">
  <img width="150" src="logo_readme.png" alt="logo">
</p>

**Preserve your coding agent trails.**

<i>Contrails, short for "condensation trails", are the trails left behind by aircrafts at high altitudes.</i>

Contrails is an opensource app (macOS, Windows and Linux) that:
1. Watches your coding agent sessions _(VS Code Copilot, Copilot CLI, Claude Code, OpenCode, and Codex)_
2. Parses them into readable Markdown
3. Saves them into your project repositories.

This way you keep the reasoning that led to fixing a bug or implementing a feature.

![Contrails Screenshot](screenshot.png)

Built with [Wails v3.1.0](https://v3.wails.io/) (Go + React + TypeScript).

## Why

Coding agents forget everything between sessions. The reasoning that led to a fix, the wrong approaches that were tried, the self-corrections — all of it vanishes.
<br/>
Contrails watches agent session files in real-time and outputs clean, human-readable Markdown into a `contrails/` directory in your project, making your agent conversations part of your repo history.

When working on a related feature in the future, you can reference relevant contrails to help the agent remember its previous reasoning.

## Supported Agents

| Agent | Discovery | Watching | Format |
|-------|-----------|----------|--------|
| **VS Code Copilot** | Scans `workspaceStorage/` for workspaces with `chatSessions/` | `fsnotify` on `chatSessions/` directory | JSONL event log (v3) |
| **Claude Code** | Scans `~/.claude/projects/` for session files | Signal watcher on `~/contrails/hook-signals/` via Stop hook | JSONL transcript |
| **OpenCode** | Scans `~/.local/share/opencode/opencode.db` for sessions grouped by working directory | `fsnotify` on the OpenCode data directory (`opencode.db` + WAL sidecars, debounced 2 s) | SQLite — `session` (or `session_v2` on 2.0.x) + `session_message` (message parts embedded in JSON) |
| **Copilot CLI** | Scans `$COPILOT_HOME/session-state/` (default `~/.copilot`) for session folders holding `events.jsonl`, grouped by the working directory recorded in each `session.start` line | `fsnotify` on the Copilot home, `session-state/`, and the session folders whose log changed in the last two days (debounced 2 s), plus a one-minute store check | JSONL events — one `events.jsonl` per session folder, with a `workspace.yaml` beside it whose name is not read yet |
| **Codex** | Scans `$CODEX_HOME/sessions/` (default `~/.codex`) for rollout files, grouped by the working directory recorded in each file | `fsnotify` on the Codex root, `sessions/`, and recent day folders (debounced 2 s), plus a one-minute store check | JSONL rollout — `session_meta`, `event_msg`, and `response_item` lines; archived files move to `archived_sessions/`, user titles live in `session_index.jsonl` |

In the app, the VS Code extension and the CLI share one **GitHub Copilot** toggle; its tab has a **VS Code extension | Copilot CLI** switch, so a project can use either or both. Copilot CLI sources show a small **CLI** tag next to the Copilot logo.

## Installation

### Windows

Requires the Microsoft Edge WebView2 runtime. It is included in Windows 10 and 11; on a system without it, install the runtime from Microsoft first, otherwise Contrails starts with no window. The release zip contains only `contrails.exe` and does not bundle a WebView2 installer.

1. Download `Contrails-windows.zip` from the [latest release](https://github.com/ThreePalmTrees/Contrails/releases/latest)
2. Unzip the archive
3. Run `contrails.exe`

### macOS

Requires macOS 12 (Monterey) or later.

1. Download `Contrails-macos.zip` from the [latest release](https://github.com/ThreePalmTrees/Contrails/releases/latest)
2. Unzip and drag `contrails.app` to your Applications folder
3. Remove the macOS quarantine flag:
   ```bash
   xattr -cr /Applications/contrails.app
   ```
4. Launch Contrails normally

> **Why is step 3 needed?** macOS requires apps to be notarized. Notarization costs $99/year — Apple effectively charges indie developers a yearly toll just to let users open their software. Until we bite that bullet, `xattr -cr` is the workaround.

### Linux

1. Download `Contrails-linux.zip` from the [latest release](https://github.com/ThreePalmTrees/Contrails/releases/latest)
2. Unzip the archive
3. Make the binary executable and run it:
   ```bash
   chmod +x contrails
   ./contrails
   ```

> **Dependencies:** Linux requires the GTK 3 and WebKit2GTK 4.1 runtime libraries. On Ubuntu/Debian: `sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0`. On Fedora: `sudo dnf install gtk3 webkit2gtk4.1`. Most desktop Linux distributions have these pre-installed.

## Features

- **Auto-discovery** - Finds projects with agent chat sessions automatically. VS Code workspaces are resolved via `workspace.json`; Claude Code projects are discovered from `~/.claude/projects/`; OpenCode projects are grouped from the working directory recorded in its database; Codex projects are grouped from the `cwd` recorded in each rollout file; Copilot CLI projects are grouped from the `cwd` in each session's `session.start` line
- **Filesystem watching** - Uses `fsnotify` to detect new or modified VS Code chat sessions instantly
- **Signal-based capture** - Claude Code sessions are captured via a Stop hook that writes signal files when a session ends
- **Deleted session handling** - When a chat session file is deleted, the corresponding Markdown is flagged with a deletion banner rather than removed
- **Smart parsing** - Preserves the order of text, thinking blocks, tool calls, and file edits exactly as they occurred during the conversation
- **Multi-agent projects** - A single project can have VS Code Copilot, Copilot CLI, Claude Code, OpenCode, and Codex sources simultaneously
- **Markdown output** - Generates clean `.md` files
- **Project management** - Track multiple workspaces, rename them, pause/resume watching
- **Persistent state** - Projects list persists across restarts; selected project stored in localStorage
- **Anonymous telemetry** - Optional, anonymous usage telemetry via PostHog (Go SDK). Tracks aggregate metrics like app starts, project counts, and contrails created. No personal data is collected. A persistent device UUID is generated on first launch — no accounts or sign-in required. Telemetry can be toggled on/off from the sidebar footer; the preference is persisted across restarts. Disabled entirely in dev builds (no API key injected)
- **Auto-update** - On launch, checks GitHub Releases for a newer version. If available, shows a one-click update button.

## Architecture

```
contrails/
├── main.go              # Wails v3 composition root: application, window, menu, runtime wiring, event registration, build-time Version + PostHogAPIKey
├── app.go               # Composition root: project CRUD, driver registry, processing dispatch
├── analytics.go         # PostHog client wrapper — fail-safe, opt-out, device ID, event tracking
├── updater.go           # GitHub Releases update checker + atomic .app bundle replacement
├── events.go            # Frontend event names + typed emit helpers
├── runtime.go           # Ports (EventEmitter, DialogOpener), slog logger, test doubles
├── runtime_wails.go     # Wails v3 adapters: events, directory dialogs, app lifecycle
├── types.go             # Project, AgentSource, event structs + type aliases to agent pkg
├── watcher.go           # fsnotify-based VS Code directory watcher
├── agent/
│   ├── driver.go            # AgentDriver interface + ProcessCallbacks
│   ├── contrail.go          # ParsedSession, ParsedMessage, MessagePart types + SessionParser interface
│   ├── writer.go            # WriteParsedSession — markdown rendering
│   ├── logger.go            # Logger interface + LogInfof/LogWarningf/LogErrorf helpers
│   ├── format.go            # FormatTimestamp, SanitizeFilename utilities
│   ├── claudecode/
│   │   ├── driver.go        # AgentDriver impl — hook lifecycle + signal watcher + ProcessAll
│   │   ├── parser.go        # Claude Code JSONL transcript → ParsedSession
│   │   ├── scanner.go       # Browse ~/.claude/projects/ for sessions
│   │   ├── hook.go          # Install/uninstall Stop hook in .claude/settings.local.json
│   │   ├── hook_enforcer.go # Periodic enforcement — ensures Stop hook stays installed
│   │   ├── signal_watcher.go # Watch ~/contrails/hook-signals/ via SignalHandler interface
│   │   └── types.go         # Claude Code raw types (SignalFile, contentBlock, etc.)
│   ├── vscode/
│   │   ├── driver.go        # AgentDriver impl — fsnotify lifecycle + ProcessAll + HealContrailNames
│   │   ├── parser.go        # VS Code JSONL event log → ParsedSession (materialize + walk)
│   │   └── types.go         # VS Code raw types (chatSession, jsonlEvent, etc.)
│   ├── opencode/
│   │   ├── driver.go        # AgentDriver impl — fsnotify on the OpenCode data dir (debounced), ProcessAll
│   │   ├── parser.go        # OpenCode SQLite (session + session_message) → ParsedSession
│   │   ├── scanner.go       # Scan the session table for working directories and their sessions
│   │   ├── types.go         # OpenCode v2 raw types (session row, message row, content parts)
│   │   ├── schema.go        # Picks the session table: session or session_v2
│   │   └── paths.go         # XDG data dir + opencode.db resolution
│   ├── seen/
│   │   └── seen.go          # Shared seen-session set — load, record, sweep, save
│   ├── codex/
│   │   ├── driver.go        # AgentDriver impl — store watcher window, ProcessAll, seen-session deletion sweep
│   │   ├── parser.go        # Codex JSONL rollout → ParsedSession (reverts, forks, subagents, titles)
│   │   ├── scanner.go       # Browse cwd projects + cached session signatures
│   │   ├── paths.go         # CODEX_HOME + rollout file name resolution
│   │   ├── rollout.go       # Forward and backward rollout line readers
│   │   ├── types.go         # Codex wire types for lines, session_meta, turn_context, event_msg
│   │   ├── meta.go          # First-line session metadata (thread, cwd, fork, history mode)
│   │   ├── index.go         # session_index.jsonl title reader
│   │   ├── items.go         # item_completed → MessagePart mappers
│   │   ├── turns.go         # Turn assembler from history records
│   │   ├── history.go       # Paginated rollout lines → typed records
│   │   ├── fallback.go      # Rejected-command and subagent-answer fallbacks
│   │   └── subagents.go     # One-level child session nesting
│   └── copilotcli/
│       ├── driver.go        # AgentDriver impl — store watcher window, ProcessAll, seen-session deletion sweep
│       ├── parser.go        # Copilot CLI events.jsonl → ParsedSession (title, subagents, file edits)
│       ├── scanner.go       # Browse cwd projects + cached session signatures
│       ├── paths.go         # COPILOT_HOME + session folder resolution
│       ├── events.go        # Event line reader — no line limit, malformed lines skipped and counted
│       ├── types.go         # Event envelope and per-event data types, decoded field by field
│       ├── meta.go          # First-line session metadata + title from the first typed message
│       ├── parts.go         # Event → MessagePart mappers
│       ├── assemble.go      # Turn assembler from decoded events
│       └── subagents.go     # Subagent buffers nested under their call
└── frontend/
    ├── bindings/            # Generated, committed TypeScript bindings to Go services
    └── src/
        ├── App.tsx              # Root component: sidebar + main layout
        ├── App.css              # All component styles
        ├── style.css            # CSS reset, variables, base styles
        ├── platform.ts          # Wails v3 runtime calls — the only file importing @wailsio/runtime
        ├── types.ts             # TypeScript interfaces
        ├── hooks/
        │   └── useProjects.ts   # State management, watcher event listener
        └── components/
            ├── ProjectList.tsx       # Sidebar project list with context menus
            ├── ProjectDetail.tsx     # Selected project detail view
            ├── AddProjectDialog.tsx  # Workspace browser + project config dialog
            ├── OnboardingTour.tsx    # First-run guided tour
            └── ContrailsIcon.tsx     # App icon component
```

### Backend (Go)

| File | Responsibility |
|------|---------------|
| `main.go` | Wails v3 composition root — creates the application, main window and macOS menu, wires the runtime adapters, registers typed event payloads, and holds build-time `Version` and `PostHogAPIKey`. |
| `app.go` | Composition root — project CRUD (persisted to platform config dir + `contrails/projects.json`), driver registry + dispatch, native directory pickers, workspace scanning, incremental processing, telemetry settings, update check. Implements `claudecode.SignalHandler` to receive signal events via dependency inversion. |
| `analytics.go` | PostHog client wrapper — fail-safe design (all methods silently no-op on failure), device ID generation/persistence (`~/.config/contrails/device_id`), opt-out support, event tracking (app lifecycle, project/source/contrail events). Disabled entirely when API key is empty (dev builds). |
| `updater.go` | GitHub Releases update checker — polls `ThreePalmTrees/Contrails` releases, semantic version comparison, downloads and atomically replaces the full `.app` bundle, relaunches via `open`. Skipped for `dev` builds. |
| `events.go` | Frontend event names and typed emit helpers for errors, updates, watcher events, processed files, processing progress and source changes. |
| `runtime.go` | Ports (`Logger`, `EventEmitter`, `DialogOpener`), the `slog`-based logger, and test doubles (`Noop`, `Recording`). `Logger` is a type alias for `agent.Logger`. |
| `runtime_wails.go` | Wails v3 adapters for the ports: event emission, native directory dialogs, and application startup/shutdown lifecycle. |
| `watcher.go` | Wraps `fsnotify` to watch VS Code `chatSessions/` directories for `.jsonl` files, emits events to frontend via Wails runtime |
| `types.go` | Project, AgentSource, event structs (WatcherEvent, FileProcessedEvent). Parsed session types are aliases to `agent.ParsedSession` etc. |
| `agent/driver.go` | `AgentDriver` interface (Setup, Teardown, Activate, Deactivate, ProcessAll) + `ProcessCallbacks` struct |
| `agent/contrail.go` | `SessionParser` interface, `ParsedSession`, `ParsedMessage`, `MessagePart` types and constants |
| `agent/writer.go` | `WriteParsedSession` — renders a `ParsedSession` as clean Markdown and writes to disk |
| `agent/logger.go` | `Logger` interface + `LogInfof`/`LogWarningf`/`LogErrorf` helpers |
| `agent/format.go` | `FormatTimestamp`, `FormatISO8601Timestamp`, `SanitizeFilename` — pure utility functions |
| `agent/vscode/` | VS Code Copilot `AgentDriver` — manages fsnotify watching, batch processing with `HealContrailNames`, JSONL parser that materializes the event log (kind:0/1/2 patches with array splice semantics) and uses `toolCallRounds` as the authoritative text source |
| `agent/claudecode/` | Claude Code `AgentDriver` — manages hook lifecycle and signal watching, JSONL transcript parser, project scanner (`~/.claude/projects/`), Stop hook installer, periodic hook enforcer |
| `agent/opencode/` | OpenCode `AgentDriver` — watches the global OpenCode data directory (`opencode.db` + WAL sidecars) via fsnotify (2 s debounce), SQLite parser that reads `session` (or `session_v2`) + `session_message` (ordered by `seq`, full history with compaction markers, nested subagents), directory scanner, XDG/`OPENCODE_DB` path resolution |
| `agent/codex/` | Codex `AgentDriver` — watches the store root, `sessions/`, and recent day folders via fsnotify (2 s debounce) with a one-minute store check, JSONL rollout parser (reverts, forks, nested subagents, titles), cwd project scanner with session signatures, persisted seen set for deleted sessions |

| `agent/copilotcli/` | Copilot CLI `AgentDriver` — watches the Copilot home, `session-state/`, and recent session folders via fsnotify (2 s debounce) with a one-minute store check, JSONL event parser (first-message title, nested subagents, tool calls and results, file edits, compaction markers), cwd project scanner with session signatures, persisted seen set for deleted sessions |
| `agent/seen/` | Shared seen-session set used by the Codex and Copilot CLI drivers — loads and saves the nested JSON file, records written session ids per output folder, and sweeps ids whose sessions are gone |
### Frontend (React + TypeScript)

| File | Responsibility |
|------|---------------|
| `platform.ts` | Wraps Wails v3 runtime calls for events, clipboard, system information and opening links. The only frontend file that imports `@wailsio/runtime`. |
| `bindings/` | Generated, committed TypeScript bindings to the Go services. Regenerate with `wails3 task common:generate:bindings`; never edit by hand. CI and the pre-commit hook fail when they are stale. |
| `useProjects.ts` | Centralized state hook — loads projects, listens for watcher events, auto-processes on file changes, persists selection to localStorage |
| `ProjectList.tsx` | Sidebar list with inline rename, status dots (green = watching), context menu (rename, pause, process, remove) |
| `AddProjectDialog.tsx` | Agent-aware project setup — browse auto-detected VS Code, Copilot CLI, Claude Code, OpenCode, and Codex sources, configure name + output dir. The two Copilot sources share one "GitHub Copilot" toggle with a VS Code extension / Copilot CLI switch |
| `ProjectDetail.tsx` | Shows watch/output paths, status badge, manual process button |

## How It Works

### VS Code Copilot

1. **Add a project** — The app scans the VS Code workspace storage directory for directories containing a `chatSessions/` subfolder (`~/Library/Application Support/Code/User/workspaceStorage/` on macOS, `%APPDATA%/Code/User/workspaceStorage/` on Windows, `~/.config/Code/User/workspaceStorage/` on Linux). It reads `workspace.json` to resolve the project name.

2. **Watch** — `fsnotify` monitors the `chatSessions/` directory. Any `.jsonl` file create or modify triggers incremental processing — only files modified after the project's `lastProcessedAt` timestamp are processed. When a project is first added, `lastProcessedAt` is set to the current time so existing files aren't auto-processed; use "Process All Now" for the initial backlog. When a `.jsonl` file is deleted, the corresponding Markdown file is flagged with a deletion banner.

3. **Parse** — Each `{uuid}.jsonl` is a v3 event log. The parser materializes the final session state by replaying events:
   - `kind:0` — initial state snapshot
   - `kind:1` — scalar patch at a key path (e.g., `["customTitle"]`)
   - `kind:2` — array patch at a key path with optional splice index `i` (e.g., `["requests", 0, "response"]`)

   Once materialized, the parser uses a dual strategy. When `result.metadata.toolCallRounds` is available (completed requests), it serves as the authoritative text source — the streaming protocol can lose text fragments during splice operations, but `toolCallRounds` preserves the complete narrative. Tool call details, file edits, and thinking blocks are still extracted from the deduplicated `response[]`, correlated to `toolCallRounds` entries by position. For in-progress requests without `toolCallRounds`, the parser falls back to walking the deduplicated `response[]` directly.

4. **Output** — A Markdown file is written to the output directory (default: `{project}/contrails/`). The filename uses the session's `customTitle` when available, falling back to `{sessionId}.md` for untitled sessions. When a title changes, the old file is automatically cleaned up.

5. **Healing** — At app startup and during "Process All Now", contrails scans for `.md` files that still use a session ID as their filename. If the source JSONL now has a `customTitle`, the file is re-processed and renamed automatically.

CLI sessions that VS Code starts in its terminal live in the CLI store and show under the Copilot CLI source, not the extension.

### Claude Code

1. **Add a project** — The app scans `~/.claude/projects/` for directories containing `.jsonl` session files. Projects are also discoverable by browsing to any directory on disk.

2. **Hook install and enforcement** — When a Claude Code source is added, Contrails installs a Stop hook into `{project}/.claude/settings.local.json`. The hook writes the session metadata (cwd, transcript path, session ID) to a signal file in `~/contrails/hook-signals/` when a session ends. A `HookEnforcer` runs every 5 seconds while the app is open, verifying the hook is still present and re-installing it if the file was deleted or the hook entry was removed. Hooks are not removed on app close — only when the Claude Code source is explicitly removed from a project.

3. **Signal watch** — The `SignalWatcher` monitors `~/contrails/hook-signals/` via `fsnotify`. When a signal file appears, it matches the `cwd` to a registered project via the `SignalHandler` interface (implemented by `App`), parses the Claude Code transcript, and writes the contrail.

4. **Parse** — Claude Code transcripts are JSONL files where each line is a message with `role` (human/assistant) and `content` blocks (text, tool_use, tool_result, thinking). The parser extracts the full conversation including tool calls, reasoning, and file edits.

5. **Output** — Same Markdown format and output directory as VS Code. Title is derived from the first user message if not available.

### Codex

1. **Add a project** — Codex writes one JSONL "rollout" file per session under `$CODEX_HOME/sessions/YYYY/MM/DD/` (default `$CODEX_HOME` is `~/.codex`). The app reads the first `session_meta` line of each file and groups sessions by the `cwd` recorded there, so browsing shows the project folders Codex actually ran in. Archived sessions live in `archived_sessions/` and still count; user-given titles are read from `session_index.jsonl`.

2. **Watch** — `fsnotify` monitors the Codex root, `sessions/`, and only the recent day folders for today and yesterday, debounced by 2 seconds. A one-minute check of the whole store (`sessions/`, `archived_sessions/`, and the title index) catches resumed old sessions, archive moves, and deletions without holding a file handle on every historical day folder.

3. **Parse** — Each rollout is turned into turns from its `session_meta`, `event_msg` turn markers and completed items, with `response_item` lines supplying a rejected command's call and subagent answers that the item stream misses. Reverts join the thread's earlier files, forks name the parent title in the header, and subagent sessions are nested under the call that started them. The title comes from `session_index.jsonl`, then the first user message, then the created time. Reasoning text appears only when `model_reasoning_summary = "detailed"` is set in the Codex config (`~/.codex/config.toml`); even then Codex records a short heading per step, not the full internal trace.

   Compressed `.jsonl.zst` files are skipped when listing sessions, and older "legacy" rollout files are listed with an "Older Codex format, not supported yet" placeholder. Neither is parsed into a full contrail yet.

### Copilot CLI

1. **Add a project** — The CLI writes one folder per session under `$COPILOT_HOME/session-state/<session-id>/` (default `$COPILOT_HOME` is `~/.copilot`), holding `events.jsonl` and `workspace.yaml`. The app reads the `session.start` line of each log and groups sessions by the `cwd` recorded there, normalising symlinks like the other sources. A session folder without `events.jsonl` has no content and is skipped.

2. **Watch** — `fsnotify` monitors the Copilot home, `session-state/`, and the session folders whose `events.jsonl` changed in the last two days, debounced by 2 seconds. It reacts to new session folders and to writes of `events.jsonl` or `workspace.yaml`, and ignores the store's other files, such as `session.db`, `checkpoints/` and `files/`. A one-minute check of every `events.jsonl` and `workspace.yaml` catches changes to older sessions and deletions.

3. **Parse** — Each `events.jsonl` is a JSONL event log. The parser reads `session.start` for the session id, working directory and start time, then turns `user.message`, `assistant.message`, `assistant.reasoning`, the tool execution events, `abort`, `session.error` and `session.compaction_complete` into messages and parts. Tool results sit next to their calls, file edits follow them, and subagents are nested under the call that started them. Chunked assistant lines are kept as written and not joined; malformed lines are skipped and counted.

   The title is the first message the user typed, falling back to the session's start time. Titles the user sets in the CLI (`workspace.yaml`) are not read yet. Thinking shows only what the CLI writes in plain text (`reasoningText`, reasoning-block summaries or `assistant.reasoning`); encrypted reasoning gives nothing. A deleted session is noticed by the one-minute store check, and its contrail is flagged with the deletion banner rather than removed.

## Development Prerequisites

- **Go** ≥ 1.26
- **Node.js** ≥ 20.19 (required by Vite 8) with **yarn**
- **Wails v3 CLI** - `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0` (on Linux, add `-tags gtk3` so it uses the same GTK 3 / WebKit2GTK 4.1 packages as the app)
- **Lefthook** - `go install github.com/evilmartians/lefthook@latest`

## Development

```bash
# Install frontend dependencies
cd frontend && yarn --ignore-scripts && cd ..

# Install git hooks
lefthook install

# Run in development mode (hot reload; reads build/config.yml)
wails3 dev
```

## Testing

```bash
# Run all tests
go test ./... -v
```

Tests use `t.TempDir()` for filesystem isolation and interface injection (defined in `runtime.go`) to decouple from the Wails runtime. JSONL fixture files live in `testdata/fixtures/`, organized by agent type (`vscode/`, `claudecode/`).

## Building

```bash
# Build universal macOS app (dev — no telemetry, no update checks)
./buildMacOS.sh

# Build Windows executable
./buildWindows.sh

# Build Linux binary (requires libgtk-3-dev and libwebkit2gtk-4.1-dev)
./buildLinux.sh

# Build with version + telemetry (used by CI/CD)
./buildMacOS.sh 1.2.3 phc_xxxx
./buildWindows.sh 1.2.3 phc_xxxx
./buildLinux.sh 1.2.3 phc_xxxx

# Outputs:
# macOS:   bin/contrails.app
# Windows: bin/contrails.exe
# Linux:   bin/contrails
```

Each build script calls the matching Wails v3 task: `wails3 task darwin:package:universal`, `wails3 task windows:build` or `wails3 task linux:build`. `Version` and `PostHogAPIKey` are passed through as `EXTRA_LDFLAGS` when provided. `buildLinux.sh` builds with `EXTRA_TAGS=gtk3` (GTK 3 + WebKit2GTK 4.1) for Ubuntu 24.04+ compatibility. When `Version` is `"dev"` (no arguments), update checks and telemetry are disabled.

With a version argument, each script first runs `wails3 update build-assets` to stamp that version into the macOS plists and the Windows resources, then restores `build/` afterwards so the working tree stays clean.

The Wails v3 project configuration lives in `build/`:

- `build/config.yml` — product name, identifier, version and description, plus dev-mode settings.
- `build/appicon.png` — source image for the application icon.
- `build/Taskfile.yml` — shared tasks for frontend install/build, binding generation, icons and build-asset generation.
- `build/darwin/`, `build/windows/`, `build/linux/` — per-platform Taskfiles and assets; the plists, icons, desktop entry and Windows resources are generated from `build/config.yml` and `build/appicon.png`.

Regenerate icons and platform metadata after changing `config.yml` or `appicon.png`:

```bash
wails3 task common:generate:icons
wails3 task common:update:build-assets
```

`frontend/bindings/` holds the generated TypeScript bindings to the Go services. It is committed; regenerate it with `wails3 task common:generate:bindings` and never edit it by hand. CI and the pre-commit hook fail when the bindings are stale. See [build/README.md](build/README.md) for the build directory layout.

## Releasing

```bash
# Tag and push a new minor release (default)
./release.sh

# Or specify the bump type
./release.sh patch   # v0.1.0 → v0.1.1
./release.sh minor   # v0.1.0 → v0.2.0
./release.sh major   # v0.1.0 → v1.0.0
```

`release.sh` reads the latest semver git tag, increments it, tags, and pushes to origin. The push triggers the GitHub Actions workflow (`.github/workflows/release.yml`) which builds for all three platforms (macOS, Windows, Linux) in parallel and creates a GitHub Release with all artifacts attached. The PostHog API key is injected from a repository secret.

## Configuration

Projects are stored in the platform config directory:
```
macOS:   ~/Library/Application Support/contrails/projects.json
Windows: %APPDATA%/contrails/projects.json
Linux:   ~/.config/contrails/projects.json
```

Telemetry preference and device identity:
```
~/.config/contrails/settings.json   # { "analyticsEnabled": true }
~/.config/contrails/device_id       # persistent UUID (generated on first launch)
```

Default output directory per project:
```
{workspace_path}/contrails/
```

It's suggested to commit `contrails/`.

## Contributing

Contributions are welcome! Here's how to get started:

1. Fork the repository
2. Install prerequisites (see [Development Prerequisites](#development-prerequisites))
3. Install git hooks: `lefthook install`
4. Create a feature branch from `main`
5. Make your changes
6. Commit your changes — pre-commit hooks will automatically run `yarn build`, `go vet`, `go test` and the bindings check. Before a push, `scripts/check-builds.sh` builds macOS, Windows and Linux (about 30 seconds); Linux is built without cgo, and the script checks that the release job installs every GTK/WebKit library the Linux build needs (`build/linux/ci-deps.sh`)
7. Include a contrail of the agent session that produced the work (the `contrails/` directory in your project)
8. Open a pull request against `main`

## Reporting Issues

Found a bug? Please [open an issue](https://github.com/ThreePalmTrees/Contrails/issues/new) with the following details:

- **Agent:** Which coding agent is affected (VS Code Copilot, Copilot CLI, Claude Code, OpenCode, or Codex)
- **Contrails version:** Shown in the About dialog (`Contrails` → `About Contrails`)
- **Steps to reproduce:** A clear, numbered list of actions that trigger the issue
- **Expected behavior:** What you expected to happen
- **Actual behavior:** What actually happened
- **Screenshots or screen recordings:** If applicable, attach visuals to help illustrate the problem

## Telemetry

Contrails collects anonymous telemetry via [PostHog](https://posthog.com/) to understand how the app is used (e.g., number of active users, contrails created, agents used). No personal data, file contents, or conversation text is collected.

- **Opt-out:** Click the "Telemetry on/off" toggle in the sidebar footer. The preference is saved immediately and persists across restarts.
- **Device identity:** A random UUID is generated on first launch and stored locally. There are no user accounts.
- **Fail-safe:** Telemetry never blocks the app. If PostHog is unreachable or returns an error, events are silently dropped.
- **Dev builds:** Telemetry is completely disabled when no API key is injected (local builds without the PostHog key in `-ldflags`).

## License

MIT
