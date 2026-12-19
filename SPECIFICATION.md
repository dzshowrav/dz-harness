# DZ HARNESS — Architecture & Technical Specification (v2.6.4)

## 1. Overview
- **Brand**: **DZ HARNESS** (`dz-harness`)
- **Runtime**: Pure Go (`go1.27.5 android/arm64`, `CGO_ENABLED=0`) single static binary (`~15 MB`), 100% offline-capable (zero external CDNs).
- **Storage**: `modernc.org/sqlite` implementing all 36 SQLite tables (`opencode.db`, incl. permanent `agent_memory` + `agent_memory_link`) with WAL mode and foreign keys.

## 2. Core Subsystems
- **CLI Engine** (`cmd/dz-harness/`, `internal/cli/`): 55+ commands/subcommands, 6 static shell completions, `cloudflared` tunnel support on `pair --remote`.
- **Configuration & Credentials** (`internal/paths/`, `internal/config/`): XDG discovery, JSONC support, `{env:}`/`{file:}` substitution, secret redaction, `cli.json` persistence (theme, model, variant, thinking, sidebar, animations, spinner, sound, tps, markdown, expandTools, mouse, keybinds), custom provider CRUD.
- **Provider Engine** (`internal/provider/`): OpenAI/OpenRouter, Anthropic SSE (multi-system concat + `cache_control` prompt caching + merged `tool_result`), Gemini `generateContent` (merged `functionResponse`) — retry/exponential backoff on transient `429`/`5xx`, streaming reasoning deltas, 8 thinking levels, multimodal vision base64 images.
- **MCP, Tools & ACP** (`internal/mcp/`, `internal/tools/`, `internal/acp/`):
  - Full MCP JSON-RPC client (`initialize`, `tools/list`, `tools/call`, `resources/list`) over HTTP (with SSE unwrap) and stdio, auto-injected as `mcp__<server>__<tool>` into LLM loops; `clientInfo.name = "dz-harness"`.
  - Built-in tools: `read`, `write`, `edit`, `multiedit`, `patch`, `glob`, `grep`, `list`, `shell`, `webfetch`, `websearch`, `todowrite`/`todoread` (SQLite-persisted via `kv`), `question`, `skill`, `subagent`/`task` (real child session linked via `parentID`), and `lsp` (queries warm LSP manager).
  - ACP server (`dz-harness acp`) with `initialize`, `session/new`, `session/load`, live `session/update` SSE streaming, and `session/cancel`.
- **HTTP v2 Server & Offline Web UI** (`internal/server/`):
  - 175 OpenAPI 3.1 routes (`/openapi.json`), Basic/Bearer/HMAC auth with token expiry enforcement, symlink-safe `/api/fs/read/`, graceful `Close()` tearing down warm LSPs and live PTYs, auto-compaction at 85% context window.
  - Pure-Go single-file offline Web UI (`/`) with live SSE chat, collapsible Thinking card, Diff, Files, Todos, interactive raw Terminal tab, LSP status/diagnostics tab, Providers, and Thinking Level selector.
  - Pure-Go Linux `/dev/ptmx` raw PTY engine (`pty_unix.go`) with live SSE streaming, raw key input, and `TIOCSWINSZ` resize (plus batch fallback).
  - Managed `cloudflared` tunnel lifecycle (`tunnel.go`, `tunnel.json`, `pair --remote|--status|--stop`, integrated with `service status`/`service stop`).
- **LSP Client & Plugin Hooks** (`internal/lsp/`, `internal/plugin/`):
  - Persistent warm Content-Length framed stdio JSON-RPC 2.0 LSP Manager (`documentSymbol`, `hover`, `definition`, `references`, `completion`, cached `publishDiagnostics`) exposed via `/api/lsp`, `/api/lsp/active`, `/api/lsp/diagnostics`, `/api/lsp/symbols`, `/api/lsp/hover`, `/api/lsp/definition`, `/api/lsp/references`, `/api/lsp/completion`.
  - Local script hook runtime (`bun` -> `node` -> `sh`) with synchronous `prompt.before`/`tool.before` rewrite & veto directives, custom tool registration (`*.tools.json` + `tools.register`/`tool.execute`), async `prompt.started`/`tool.after`, and `GET /api/plugin/tools` / `POST /api/plugin/hook`.
- **Built-in Permanent MCP Servers (`agentmemory`, `sequential-thinking`, `filesystem`, `playwright`)**:
  - Zero Node/`npx` required — natively compiled in Go and exposed via `dz-harness mcp serve-memory|serve-thinking|serve-filesystem|serve-playwright`, `/api/mcp`, and direct LLM tool calls.
  - Pure-Go RFC-6455 WebSocket + CDP client (`internal/browser/`) drives Termux Chromium (`chromium-browser --headless=new --no-sandbox --disable-gpu`) or remote `--cdp-url`, with lightweight pure-Go HTTP fallback and automatic Termux Chromium provisioning (`install-termux.sh`, `dz-harness setup-browser`, `.deb` `Depends: chromium`).
- **Interactive TUI** (`internal/tui/`):
  - Clean centered home screen (official animated SVG-derived half-block logo), symmetric 1-col margin layout, full-height sidebar on `>=104` cols, lifted OLED-safe prompt box (`╻`/`┃`/`╹` shimmer border, inner spacing, bottom gap), non-wrapping `metaRow`, dynamic `cwd:branch` + context-aware tip footer.
  - 41 built-in slash commands (including `/memory`, `/thoughts`, `/browser`, `/terminal` [`Alt+X`], and `/lsp`), compact 8-row scrollable `/` & `@` popups, 34 extracted themes, 13 block/braille spinners, 5 embedded `.mp3` audio cues.
  - Z-index dimmed modal compositor, pure-Go Markdown + syntax highlighter + OSC-8 links, unified & split `/diff`, `/attach` PNG/JPEG/GIF/WebP draft & chat half-block thumbnail preview with dimensions/size metadata, multi-step `question` wizard (blocking server form reply), live `permission` modal, interactive `/terminal` modal, `/lsp` modal, `/subagents`, `/keybinds`, `/mouse` (`Ctrl+L`), `/timeline`, `/find`, prompt `↑`/`↓` history, and `Ctrl+Z` undo.

## 3. Data & Cost Estimation
- **Pricing** (`internal/models/models.go`): Computes real USD cost per step from bundled per-1M input/output token pricing (`EstimateCost`) and persists to `session_message.cost` and `session_v2.cost`.
- **Compaction & Auto-Title** (`internal/server/server.go`): `POST /api/session/{id}/compact` generates an LLM summary (or structured fallback) saved as `type: "compaction"`, replayed as the new context boundary; untitled sessions get an instant optimistic title refined asynchronously via the active LLM (never overwriting manual renames).

## 4. Intentional Boundaries
- External gateway `FreeUsageLimitError` (HTTP 429) is NOT bypassed or spoofed; users connect free-tier keys (OpenRouter, Gemini, Groq), local Ollama, or custom OpenAI-compatible endpoints via `/connect`.
- Embedded `.scm` query files are packaged offline; code highlighting uses the pure-Go highlighter (no WASM/CGO runtime required).
