# DZ HARNESS

**DZ HARNESS** is a clean-room Go rebuild of [anomalyco/opencode](https://github.com/anomalyco/opencode) (`v2.6.4`), engineered for **Termux (`android/arm64`)** and cross-platform single-binary distribution with zero CGO dependencies.

## Features

- **Single Static Binary**: Pure Go (`CGO_ENABLED=0`) with embedded SQLite (`modernc.org/sqlite`), embedded `models.dev` snapshot, 34 extracted OpenCode themes, original audio & tree-sitter query assets, and shell completions.
- **Full CLI Parity**: All 18 top-level subcommands (`upgrade`/`update`, `uninstall`, `acp`, `api`, `debug`, `auth`, `login`, `mcp`, `plugin`, `models`, `stats`, `mini`, `run`, `session`, `service`, `reload`, `machine`, `pair`, `serve`) and Bubble Tea interactive TUI (`Ctrl+T` 34-theme switcher, `Ctrl+M` models, `Ctrl+S` sessions, `Ctrl+P` palette, `cli.json` persistence).
- **HTTP v2 API Server & Offline Web UI**: All 175 OpenAPI endpoints, 100% offline Web UI at `/` (zero external CDNs), Basic Auth + HMAC session tokens, CORS, SSE `/api/event`, 34-table `opencode.db` SQLite schema, and `service.json` daemon registration.
- **Multi-Provider LLM & Tool Engine**: Supports OpenAI-compatible (`/chat/completions`), Anthropic (`/messages`), Google Gemini (`:generateContent`), OpenCode Zen, OpenRouter, Ollama, and custom providers with 13 built-in coding tools (`read`, `write`, `edit`, `patch`, `glob`, `grep`, `shell`, `webfetch`, `websearch`, `todowrite`, `question`, `skill`, `subagent`).
- **Agent Client Protocol (ACP)** & **MCP Client**: JSON-RPC 2.0 over ndjson stdio/HTTP.

## Install & Build (Termux `android/arm64`)

```bash
# Quick build
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dz-harness ./cmd/dz-harness

# Install into $PREFIX/bin (creates dz-harness and opencode symlink)
chmod +x scripts/install-termux.sh
./scripts/install-termux.sh
```

## Cross-Platform Build

```bash
chmod +x scripts/build.sh
./scripts/build.sh
```

## Run Tests

```bash
go test -v ./...
```

## Documentation

- [SPECIFICATION.md](SPECIFICATION.md) — Full reverse-engineering specification (architecture, CLI, config discovery, SQLite schema, HTTP v2 API, CONFIRMED/INFERRED/UNKNOWN tags).
- [PARITY_MATRIX.md](PARITY_MATRIX.md) — Feature-by-feature parity matrix comparing original `opencode v2.6.4` vs `DZ HARNESS`.

## License

MIT — see [LICENSE](LICENSE).
