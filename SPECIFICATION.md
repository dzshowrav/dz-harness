# DZ HARNESS — Architecture & Technical Specification (v2.6.4)

## 1. Overview
- **Brand**: **DZ HARNESS** (`dz-harness`)
- **Runtime**: Pure Go (`go1.27.5 android/arm64`, `CGO_ENABLED=0`) single static binary (`~15 MB`), 100% offline-capable (zero external CDNs).
- **Storage**: `modernc.org/sqlite` implementing all 34 SQLite tables (`opencode.db`) with WAL mode and foreign keys.

## 2. Core Subsystems
- **CLI Engine** (`cmd/dz-harness/`, `internal/cli/`): 55+ commands/subcommands, 6 static shell completions, `cloudflared` tunnel support on `pair --remote`.
- **Configuration & Credentials** (`internal/paths/`, `internal/config/`): XDG discovery, JSONC support, `{env:}`/`{file:}` substitution, secret redaction, `cli.json` persistence (theme, model, variant, thinking, sidebar, animations, spinner, sound, tps, markdown, expandTools, mouse, keybinds), custom provider CRUD.
- **Provider Engine** (`internal/provider/`): OpenAI/OpenRouter, Anthropic SSE, Gemini `generateContent` — streaming deltas, reasoning parsing (`reasoning_content`, `delta.reasoning`, `reasoning_details`, `<think>`/`<thought>` chunk splitter, Gemini `thought:true`, Anthropic `thinking_delta`), thinking effort/budget mapping (`default`, `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`), multimodal vision base64 images, and Gemini `functionCall`/`functionResponse` multi-step history.
- **HTTP v2 Server & Offline Web UI** (`internal/server/`):
  - 175 OpenAPI 3.1 routes (`/openapi.json`), Basic/Bearer/HMAC auth, SSE `/api/event`, SQLite-backed `job`, `inbox`, `artifact`, `permission`, `revert`, `push`, and real `usage/limits`.
  - Pure-Go single-file offline Web UI (`/`) with live SSE chat, collapsible Thinking card, Diff, Files, Todos, interactive raw Terminal tab, LSP status/diagnostics tab, Providers, and Thinking Level selector.
  - Pure-Go Linux `/dev/ptmx` raw PTY engine (`pty_unix.go`) with live SSE streaming, raw key input, and `TIOCSWINSZ` resize (plus batch fallback).
  - Managed `cloudflared` tunnel lifecycle (`tunnel.go`, `tunnel.json`, `pair --remote|--status|--stop`, integrated with `service status`/`service stop`).
- **LSP Client & Plugin Hooks** (`internal/lsp/`, `internal/plugin/`):
  - Persistent warm Content-Length framed stdio JSON-RPC 2.0 LSP Manager (`documentSymbol`, `hover`, `definition`, `references`, `completion`, cached `publishDiagnostics`) exposed via `/api/lsp`, `/api/lsp/active`, `/api/lsp/diagnostics`, `/api/lsp/symbols`, `/api/lsp/hover`, `/api/lsp/definition`, `/api/lsp/references`, `/api/lsp/completion`.
  - Local script hook runtime (`bun` -> `node` -> `sh`) with synchronous `prompt.before`/`tool.before` rewrite & veto directives, custom tool registration (`*.tools.json` + `tools.register`/`tool.execute`), async `prompt.started`/`tool.after`, and `GET /api/plugin/tools` / `POST /api/plugin/hook`.
- **Interactive TUI** (`internal/tui/`):
  - Clean centered home screen (official animated SVG-derived half-block logo), symmetric 1-col margin layout, full-height sidebar on `>=104` cols, lifted OLED-safe prompt box (`╻`/`┃`/`╹` shimmer border, inner spacing, bottom gap), non-wrapping `metaRow`, dynamic `cwd:branch` + context-aware tip footer.
  - 38 built-in slash commands (including `/terminal` [`Alt+X`] and `/lsp`), compact 8-row scrollable `/` & `@` popups, 34 extracted themes, 13 block/braille spinners, 5 embedded `.mp3` audio cues.
  - Z-index dimmed modal compositor, pure-Go Markdown + syntax highlighter + OSC-8 links, unified & split `/diff`, `/attach` PNG/JPEG/GIF/WebP draft & chat half-block thumbnail preview with dimensions/size metadata, multi-step `question` wizard (blocking server form reply), live `permission` modal, interactive `/terminal` modal, `/lsp` modal, `/subagents`, `/keybinds`, `/mouse` (`Ctrl+L`), `/timeline`, `/find`, prompt `↑`/`↓` history, and `Ctrl+Z` undo.

## 3. Data & Cost Estimation
- **Pricing** (`internal/models/models.go`): Computes real USD cost per step from bundled per-1M input/output token pricing (`EstimateCost`) and persists to `session_message.cost` and `session_v2.cost`.
- **Compaction & Auto-Title** (`internal/server/server.go`): `POST /api/session/{id}/compact` generates an LLM summary (or structured fallback) saved as `type: "compaction"`, replayed as the new context boundary; untitled sessions get an instant optimistic title refined asynchronously via the active LLM (never overwriting manual renames).

## 4. Intentional Boundaries
- External gateway `FreeUsageLimitError` (HTTP 429) is NOT bypassed or spoofed; users connect free-tier keys (OpenRouter, Gemini, Groq), local Ollama, or custom OpenAI-compatible endpoints via `/connect`.
- Embedded `.scm` query files are packaged offline; code highlighting uses the pure-Go highlighter (no WASM/CGO runtime required).
