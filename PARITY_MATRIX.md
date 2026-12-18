# DZ HARNESS vs OpenCode v2.6.4 — Parity Matrix

| Feature | Original Behavior (`opencode v2.6.4`) | DZ HARNESS (`dz-harness` Go) | Status |
|---|---|---|---|
| `--version`, `-v` | Prints `opencode v2.6.4` (exit 0) | Prints `opencode v2.6.4` (exit 0) | PASS (Differential) |
| `--help`, `-h` (all 55+ commands/subcommands) | `DESCRIPTION`, `USAGE`, `ARGUMENTS`, `FLAGS`, `GLOBAL FLAGS`, `SUBCOMMANDS` | Exact `effect/cli` layout, alignment, aliases, hidden flags | PASS (59/59 Differential) |
| `--completions <bash\|zsh\|fish\|powershell\|sh\|pwsh>` | Static shell completion scripts | Exact gzipped static templates, brand-adaptable | PASS (6/6 Differential) |
| Invalid flags / args / subcommands | Prints command help to stdout + `\nERROR\n  ...` to stderr, exit 1 | Exact stdout/stderr/exit code 1 | PASS (Differential) |
| `debug paths [name]` | Prints XDG + `OPENCODE_TEST_HOME` + `OPENCODE_DB` paths | Exact key order (`home..db`) and path resolution | PASS (Differential) |
| `debug agents` | JSON array of 7 built-in + custom agents sorted by ID | Exact 7 built-in agents + `.opencode/agent/*.md`, unescaped JSON | PASS (Differential) |
| `debug config` | JSON array of config sources with secret redaction (`***`) | Exact config discovery order + JSONC + `{env:}`/`{file:}` + redaction | PASS (Integration) |
| `debug heap-dump` | Writes V8 heapsnapshot on running server, prints path; errors if no daemon | Writes Go `pprof` heap snapshot on running server, exact no-daemon error | PASS (No-daemon Differential) |
| `service status/start/stop/restart/get/set/unset` | Manages `service.json` config + state registration + background daemon | Identical `service.json` schemas, port/CORS/env/disabled validation, daemon lifecycle | PASS (Differential) |
| `models` | Lists sorted `providerID/id` active chat models | Embedded gzipped `models.dev` snapshot + active chat/non-deprecated filter | PASS (Differential) |
| `stats [--days\|--year\|--all\|--project\|--models\|--tools\|--cost\|--full\|--limit\|--json]` | Renders calendar heatmap / cost / models / tools or JSON; rejects conflicting range flags | Identical renderer, ANSI palette, number/percent/duration formatting, JSON & conflict error | PASS (Differential + Integration) |
| `session list/delete/export/import` | Lists table/JSON, deletes tree, exports JSON, imports JSON file/URL (409 on conflict) | Full SQLite `opencode.db` persistence, export/import roundtrip, 409 conflict | PASS (Differential + Roundtrip) |
| `auth list/login/logout/export/import/switch` (+ hidden `login`) | Lists env/stored integrations, imports/exports credentials JSON, switches active | Exact table/JSON output, credential CRUD in `opencode.db` | PASS (Differential) |
| `mcp list/add/auth/logout` | Lists MCP status (`✓`/`⚠`/`✗`/`○`), writes project/global config, probes JSON-RPC | Lists, adds local/remote MCP entries, probes stdio/HTTP JSON-RPC 2.0 | PASS (Differential) |
| `plugin list/add/check/update/remove` | Lists builtin (96 IDs) + package + local plugins; manages global `opencode.json` | Exact 96 builtin IDs + local/package discovery + global config add/remove | PASS (Differential) |
| `api <operation \| method path...>` | Resolves OpenAPI operationId or raw HTTP method/path, streams body | Fetches `/openapi.json`, interpolates `--param`, streams body, HTTP status on stderr | PASS (Integration + Edge) |
| `serve [--hostname] [--port] [--cors] [--service] [--stdio]` | Starts HTTP v2 API server (`Basic` auth + HMAC session tokens + SSE `/api/event`) | Full HTTP v2 API router, Basic/Bearer auth, HMAC tokens, SSE, `--service`, `--stdio` | PASS (Integration) |
| `run [message...]` | Non-interactive prompt loop (`default`/`json` formats, `-f` file attach, `-c`, `-s`, `-w`, `--thinking`, `--auto`) | Full SSE-driven prompt + tool execution loop (`read`, `write`, `edit`, `glob`, `grep`, `shell`, `webfetch`) | Implemented (requires live LLM key to exercise inference) |
| `acp [--login]` | Agent Client Protocol ndjson JSON-RPC 2.0 over stdio | Implements `initialize`, `session/new`, `session/prompt`, `session/cancel` | Implemented (protocol-verified by inspection) |
| `mini` & root `$` TUI | `@opentui/solid` terminal UI | Pure Go interactive ANSI REPL/TUI (`/help`, `/models`, `/agents`, `/sessions`, `/new`, `/exit`, `--demo`) | Adapted for pure Go Termux single binary |
| `pair [--url] [--remote] [-y]` | Issues one-time `/auth/connect/<code>` pairing link + optional OpenTunnel | Issues `/auth/connect/<code>` pairing link (`--remote` OpenTunnel relay not bundled) | Partial (local pairing implemented; OpenTunnel relay INFERRED) |
| `machine list/add/remove/update` | Experimental remote machine management (gated by `experimental.machines` / `OPENCODE_FLAGS`) | Exact experimental gate error + DB listing; remote worker relay binary update stubbed | Partial (gate + list verified Differential) |
| `reload`, `upgrade`, `uninstall` | Reloads server config, updates binary, cleans cache (`--dry-run`, `--force`) | `reload` & `uninstall --dry-run` verified; `upgrade` reports current version | PASS (`reload`, `uninstall`) |
