# DZ HARNESS — Clean-Room Reverse-Engineering Specification (`opencode v2.6.4`)

## 1. Target Identification (CONFIRMED)
- **Target**: `https://github.com/anomalyco/opencode.git` (installed package `opencode v2.6.4 aarch64` on Termux).
- **Original Runtime & Language**: TypeScript / Bun (`bun@1.4.5`) monorepo using `effect`, `effect/cli`, `effect/http`, `effect/http-api`, `@opentui/core`, `@opentui/solid`, `@agentclientprotocol/sdk`, and SQLite (`drizzle-orm` / `@effect/sql-sqlite-bun`), alongside an experimental Rust client (`packages/cli-rs`).
- **DZ HARNESS Rebuild**: Pure Go (`go1.27.5 android/arm64`, `CGO_ENABLED=0`) single static binary using `modernc.org/sqlite`.

## 2. Architecture
- **Entrypoint** (`cmd/dz-harness/main.go`): Normalizes `NO_PROXY`/`no_proxy` to include `127.0.0.1,localhost,::1`, unsets `OSC7577_TOKEN`, builds the command tree, parses flags/args, and dispatches handlers.
- **CLI Engine** (`internal/cli/spec.go`, `internal/cli/parser.go`, `internal/cli/completions.go`): Replicates `effect/cli` help layout (`DESCRIPTION`, `USAGE`, `ARGUMENTS`, `FLAGS`, `GLOBAL FLAGS`, `SUBCOMMANDS`), error formatting (`stdout` help + `stderr` `\nERROR\n  ...`, exit `1`), `--version`/`-v`, `--completions <bash|zsh|fish|powershell|sh|pwsh>`, `--no-<bool>` negation, and `CliFlag.optionalValue` (`-w[=name]`).
- **Paths & XDG Discovery** (`internal/paths/paths.go`):
  - `OPENCODE_TEST_HOME` -> `os.UserHomeDir()`
  - `XDG_DATA_HOME/opencode` (`data`, `log`, `repos`, `db`)
  - `XDG_CACHE_HOME/opencode` (`cache`, `bin`)
  - `OPENCODE_CONFIG_DIR` -> `XDG_CONFIG_HOME/opencode` (`config`)
  - `XDG_STATE_HOME/opencode` (`state`)
  - `os.TempDir()/opencode` (`tmp`, symlink-resolved)
  - `OPENCODE_DB` / channel-aware DB naming (`opencode.db` for `latest`/`dev`/`beta`/`next`/`prod` or `OPENCODE_DISABLE_CHANNEL_DB=1`).

## 3. Configuration Discovery & Precedence (CONFIRMED)
1. **CLI Flags**: `--server`, `--standalone`, `--auto`, `--model`, `--agent`, `--format`, `--worktree`, etc.
2. **Environment Variables**: `OPENCODE_PASSWORD` / `OPENCODE_SERVER_PASSWORD`, `OPENCODE_CONFIG`, `OPENCODE_CONFIG_DIR`, `OPENCODE_CONFIG_CONTENT`, `OPENCODE_CLI_CONFIG_CONTENT`, `OPENCODE_DB`, `OPENCODE_MODELS_URL`, `OPENCODE_MODELS_PATH`, `OPENCODE_DISABLE_MODELS_FETCH`, `OPENCODE_DISABLE_FREE_MODELS`, `OPENCODE_DISABLE_PROJECT_CONFIG` / `OPENCODE_CONFIG_PROJECT_DISABLE`, `OPENCODE_TUI_CHANNEL`, `OPENCODE_CLI_NAME`, `OPENCODE_FLAGS`.
3. **Overlay / Project Config**: Walk up from `cwd` checking `opencode.json`, `opencode.jsonc`, `.opencode/` (unless disabled). Supports JSONC (`//`, `/* */`, trailing commas) and `{env:VAR}` / `{file:PATH}` substitution.
4. **Explicit Config**: `OPENCODE_CONFIG` path.
5. **User Config**: `global.Config/opencode.json[c]`, `cli.json`, `service.json`.
6. **System Config**: `/etc/opencode` (Linux/Android), `/Library/Application Support/opencode` (macOS), `%SystemDrive%\ProgramData\opencode` (Windows).

## 4. Data Formats & SQLite Schema (CONFIRMED)
- **`service.json` (Config)**: `{ disabled, remote: { route }, remoteAccepted, hostname, port, password, cors, env }` in `global.Config` (`0600`).
- **`service.json` (Registration)**: `{ id, version, url, pid, password }` in `global.State` (`0600`).
- **`cli.json`**: JSONC user TUI/CLI settings (`$schema: https://opencode.ai/v2/cli.json`).
- **`opencode.db`**: All 34 tables reproduced in `internal/db/db.go`: `migration`, `account`, `account_state`, `control_account`, `project`, `project_directory`, `worktree`, `workspace`, `session_v2`, `session_message`, `session_part`, `session_inbox`, `blob`, `blob_ref`, `blob_v2`, `blob_ref_v2`, `session_asset`, `instruction_blob`, `instruction_entry`, `instruction_state`, `codemode_repl_blob`, `codemode_repl_blob_ref`, `codemode_repl_session`, `artifact`, `automation`, `credential`, `env_secret`, `event_sequence`, `event`, `job`, `kv`, `machine`, `permission`, `space`.

## 5. HTTP v2 API & Auth Protocol (CONFIRMED)
- **Authentication**: HTTP Basic (`username: opencode`, constant-time SHA-256 comparison) or Bearer token; signed session tokens `<unix_exp>.<hmac_sha256_base64url>` with label `opencode-session-v1` (400-day TTL).
- **Endpoints Implemented**: `/openapi.json`, `/api/info`, `/api/pair`, `/auth/connect/{code}`, `/api/event` (SSE), `/api/location`, `/api/location/reload`, `/api/config`, `/api/config/shell`, `/api/agent`, `/api/agent/{agentID}`, `/api/model`, `/api/model/default`, `/api/provider`, `/api/integration`, `/api/credential`, `/api/credential/{id}`, `/api/credential/{id}/activate`, `/api/mcp`, `/api/plugin`, `/api/debug/heap-dump`, `/api/session`, `/api/session/active`, `/api/session/{id}`, `/api/session/{id}/message`, `/api/session/{id}/prompt`, `/api/session/{id}/interrupt`, `/api/session/{id}/agent`, `/api/session/{id}/model`, `/api/experimental/session/stats`, `/api/experimental/session/{id}/export`, `/api/experimental/session/import`, `/api/experimental/session/{id}/wait`, `/api/experimental/job`, `/api/experimental/machine`, `/api/fs/list`, `/api/vcs`, `/api/form`.

## 6. Classification of Findings (CONFIRMED / INFERRED / UNKNOWN)
- **CONFIRMED**:
  - Full CLI command tree, flags, aliases, hidden commands (`login`, `--yolo`, `--dangerously-skip-permissions`, `--demo`), help formatting, error formatting, exit codes, and static shell completions (`bash`, `zsh`, `fish`, `powershell`, `sh`, `pwsh`) verified directly against `opencode v2.6.4`.
  - XDG/env path resolution, `databasePath()`, `service.json` config & registration schema, `cli.json` schema, 34-table SQLite schema, 175 OpenAPI route declarations, 7 built-in agents, 96 built-in plugin IDs, and bundled `models.dev` snapshot.
  - `server.auth` HMAC token signing scheme (`opencode-session-v1`, `opencode-machine-file-v1`).
- **INFERRED**:
  - Live remote OpenCode Console OAuth (`opencode.ai/auth/device/code`, `/api/v2/config`) and OpenTunnel remote relay (`@opentunnel/client`) wire payloads were deduced from source inspection (`packages/core/src/plugin/provider/opencode.ts`, `packages/cli/src/services/remote-tunnel.ts`) because no authenticated OpenCode Console account or active OpenTunnel session was present during the run.
  - Live LLM SSE streaming behavior for paid providers (`anthropic`, `openai`, `google`) was implemented from API specs & source inspection without live API billing keys.
- **UNKNOWN**:
  - Exact server-side responses from `https://api.opencode.ai` / `opencode.ai` Console endpoints for SSO-enforced organizations (`SsoRequired`, `FreeLimitGoActiveError`), remote machine carrier WebSocket framing when `experimental.machines` is enabled with external worker binaries, and binary `opentui` Yoga/Solid pixel-level TUI rendering behavior under resize events (Termux rebuild uses a pure Go interactive terminal UI instead of `@opentui/solid`).
