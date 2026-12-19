# DZ HARNESS — Feature Parity Matrix

| Feature | Reference Behavior | DZ HARNESS (`dz-harness` Pure Go) | Status |
|---|---|---|---|
| `--version`, `-v` | Prints version (exit 0) | Prints `DZ HARNESS v2.6.4` (exit 0) | PASS |
| `--help`, `-h` (55+ cmds/subcmds) | Structured CLI help & usage | Exact layout, alignment, aliases, hidden flags | PASS (59/59) |
| `--completions` (6 shells) | Static shell completion scripts | Embedded gzipped completions (`bash`, `zsh`, `fish`, `powershell`, `sh`, `pwsh`) | PASS (6/6) |
| `debug paths / agents / config / heap-dump` | XDG paths, 7 built-in agents, JSONC redaction, heap dump | Full parity + Go `pprof` heap dump | PASS |
| `service start/stop/restart/status/get/set/unset` | Daemon + `service.json` config/state | Identical schemas & lifecycle | PASS |
| `models` + custom providers | Active catalog + custom endpoints | Embedded 338-provider catalog + Ollama discovery + custom CRUD + per-1M token cost calc (`EstimateCost`) | PASS |
| `stats`, `session`, `auth`, `mcp`, `plugin`, `api` | Full CLI management + SQLite persistence | 34-table `opencode.db`, export/import, MCP probe, plugin `bun`/`node`/`sh` hook runtime | PASS |
| `serve` + HTTP v2 API | 175 OpenAPI routes, SSE, Basic/HMAC auth | All 175 paths + zero empty stub handlers + real SQLite `job`/`inbox`/`artifact`/`permission`/`push` + `usage/limits` | PASS |
| Offline Web UI (`/`) | Interactive browser workspace | Single-file 100% offline console (Chat SSE, Thinking card, Diff, Files, Todos, Providers, Thinking level selector) | PASS |
| Interactive TUI | Full-screen coding interface | Bubble Tea + Lip Gloss pure-Go TUI, 36 slash commands, 34 themes with OLED contrast lift, z-index dimmed compositor, clean centered home screen, lifted prompt box with shimmer border, `↑`/`↓` prompt history, `Ctrl+Z` undo, dynamic `cwd:branch` + context-aware tip footer | PASS |
| Animations & Audio | Block spinners, shimmer, sound cues | All 13 spinner presets, RGB shimmer text/border, ambient logo pulse, `easeOutCubic` toast bar, 5 embedded `.mp3` cues (Termux-safe async player) | PASS |
| Markdown, Code, Diff, Attachments | Rich rendering + split diff + images | Pure-Go Markdown (tables, headings, OSC-8 links), enhanced syntax highlighter, unified & side-by-side split `/diff`, `/attach` file + PNG/JPEG/GIF half-block thumbnail preview + vision base64 payload | PASS |
| Reasoning / Thinking Pipeline | Streaming thought blocks + effort levels | OpenRouter `delta.reasoning`/`reasoning_details`, `reasoning_content`, `<think>`/`<thought>` chunk splitter, Gemini `thought:true`, Anthropic SSE `thinking_delta`, collapsible `◇ Thinking` card (`Ctrl+R`), 8 thinking levels (`default/off/minimal/low/medium/high/xhigh/max`) across OpenAI/OpenRouter/Anthropic/Gemini | PASS |
| Tool Loop & Interactive Prompts | Multi-tool loop, blocking permission & question | Fixed single-assistant multi-tool append, Gemini `functionCall`/`functionResponse` history, history tool replay, real LLM `/compact` + fallback summary, auto session title, blocking `permission` & `question` hooks | PASS |
| PTY, Watcher & LSP | Interactive PTY, FS watch, diagnostics | Pure-Go Linux `/dev/ptmx` raw PTY (`TIOCGPTN`/`TIOCSPTLCK`/`TIOCSWINSZ`) + SSE stream/resize (with batch fallback), polling FS watcher SSE (`/api/fs/watch`), live stdio LSP JSON-RPC 2.0 client (`/api/lsp`, `/api/lsp/diagnostics`, `/api/lsp/symbols`) | PASS |
| `pair --remote` | Remote pairing URL | Launches `cloudflared tunnel --url ...` and emits live `https://*.trycloudflare.com` pairing link (local fallback if unavailable) | PASS |
| Gateway free-tier limit | Server-side `FreeUsageLimitError` on external gateway | Not bypassed/spoofed; clean actionable `/connect` error message for own API keys / local Ollama / custom endpoints | By design |
