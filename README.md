<div align="center">

<img src="internal/assets/logo.svg" alt="DZ HARNESS Logo" width="124" height="124" />

# DZ HARNESS

### **Native, Zero-CGO AI Coding Harness Built Custom for Termux**

*A single 15 MB static Go binary engineered from the ground up for Android Termux (`arm64`), combining a full interactive Bubble Tea TUI, 338 AI provider integrations, 13 autonomous coding tools, 34 live-preview themes, a 175-endpoint local HTTP API, and a 100% offline web console.*

<p>
  <img src="docs/badges/version.svg" alt="Version v2.6.4" />
  <img src="docs/badges/platform.svg" alt="Platform Termux ARM64" />
  <img src="docs/badges/runtime.svg" alt="Engine Go Pure Zero CGO" />
  <img src="docs/badges/providers.svg" alt="338 Built-in Providers" />
  <img src="docs/badges/themes.svg" alt="34 Live Themes" />
  <img src="docs/badges/license.svg" alt="MIT License" />
</p>

<p>
  <a href="#-quick-start-termux">Quick Start</a> •
  <a href="#-highlights">Highlights</a> •
  <a href="#-architecture">Architecture</a> •
  <a href="#-tui--slash-commands">TUI & Slash UI</a> •
  <a href="#-built-in-tools">Tools</a> •
  <a href="#-cli-reference">CLI</a> •
  <a href="#-api--offline-web-console">Web Console</a> •
  <a href="#-themes">Themes</a>
</p>

</div>

---

## 🖥️ Terminal Experience

> Designed specifically around small Android screens, Termux soft keyboards (Gboard / SwiftKey), and low-overhead mobile execution — zero Node.js, zero Bun, zero Python runtime, zero external CDNs.

```text
                                 ▄██████████████▄
                                █████▀▀▀▀▀▀███████
                                ██████████▀█▀█████
                                █████████▀█▀█▀████
                                ██████▀█▀█▀▀██████
                                ████▀█▀█▀█▀███████
                                ██████▀█▀▀▀█▀█████
                                █████▀▀▀▀▀████████
                                 ▀██████████████▀

                                 DZ HARNESS   v2.6.4
                  my-project  •  model big-pickle  •  agent build

╭──────────────────────────────────────────────────────────────────────────────╮
│ Slash Commands (1–8 of 30) ▼                                                 │
│ /new          Start a new conversation session                     Ctrl+N    │
│ /sessions     Browse and switch between sessions                   Ctrl+S    │
│ /models       Select AI provider and model                         Ctrl+M    │
│ /agents       Select active agent (build/plan/explore)             Tab       │
│ /themes       Preview and switch among 34 UI themes                Ctrl+T    │
│ /settings     Configure appearance, session & behavior                       │
│ /connect      Add API key or connect a provider                              │
│ /mcps         Inspect Model Context Protocol servers                         │
│ 1/30  •  ↑↓/PgUp/PgDn scroll  •  Tab complete  •  Enter run  •  Esc close    │
╰──────────────────────────────────────────────────────────────────────────────╯
┃
┃  /
┃   BUILD   big-pickle                                          my-project:main
╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 Tab agent  ! shell  / commands  @ mention  Ctrl+M model  Ctrl+S session  Ctrl+T theme
```

---

## ✨ Highlights

<table>
  <tr>
    <td width="50%" valign="top">
      <h3>📱 Termux-First Engineering</h3>
      <p>Compiled as a single <b>15 MB static binary</b> with <code>CGO_ENABLED=0</code>. Pure Go embedded SQLite (34 tables), custom multi-line word-wrapping <code>promptEditor</code> built to handle Android soft-keyboard word commits cleanly without dropped characters, and dynamic height scaling for 24-row phone viewports.</p>
    </td>
    <td width="50%" valign="top">
      <h3>⚡ 338 AI Providers Out of the Box</h3>
      <p>Connect Anthropic, OpenAI, Google Gemini, GitHub Copilot, OpenRouter, Groq, DeepSeek, Mistral, xAI, Ollama, and <b>328 more services</b> right inside the TUI with <code>/connect</code>. Masked API key entry saves directly to local encrypted-permission SQLite and unlocks provider models immediately.</p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>🎨 34 Live-Preview Themes</h3>
      <p>Press <code>Ctrl+T</code> or type <code>/themes</code> to cycle through 34 crafted color palettes in real time as you move up and down. Pressing <code>Enter</code> persists your choice; pressing <code>Esc</code> cleanly reverts.</p>
    </td>
    <td width="50%" valign="top">
      <h3>🛠️ 13 Built-In Coding Tools</h3>
      <p>Autonomous multi-step loop supporting file reads, writes, exact edits, structured patches, globbing, regex search, shell commands, web fetch, web search, task checklists, structured questions, <code>SKILL.md</code> loading, and delegated subagents.</p>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <h3>🌐 175-Route Local API & Offline Web UI</h3>
      <p>Built-in HTTP v2 server with Basic Auth, HMAC-signed session tokens, CORS, Server-Sent Events (<code>/api/event</code>), OpenAPI 3.1 schema, and a <b>100% offline local web console</b> at <code>/</code> featuring the DZ HARNESS SVG emblem.</p>
    </td>
    <td width="50%" valign="top">
      <h3>🔌 Extensible Protocols</h3>
      <p>Native <b>MCP (Model Context Protocol)</b> client over stdio/HTTP JSON-RPC 2.0, <b>ACP (Agent Client Protocol)</b> ndjson server, custom Markdown agents, custom workspace slash commands, git worktrees, and plugin update management.</p>
    </td>
  </tr>
</table>

---

## 📊 At a Glance

| Metric | Value |
|---|---|
| **Language & Runtime** | Pure Go (`CGO_ENABLED=0`, zero native shared libs) |
| **Binary Footprint** | ~15 MB stripped static binary (`-trimpath -ldflags="-s -w"`) |
| **Target Environment** | Android Termux (`android/arm64`) + cross-platform Go targets |
| **Built-in AI Providers** | **338** (10 Popular + 328 Services & Search/Scrape APIs) |
| **Built-in Slash Commands** | **47** + dynamic custom workspace `.md` commands |
| **Built-in Coding Tools** | **13** autonomous tools (including structured `patch` & `subagent`) |
| **Built-in UI Themes** | **34** truecolor themes with instant live preview |
| **Local HTTP API Surface** | **175** OpenAPI 3.1 paths + SSE streaming + offline Web UI |
| **Embedded Storage Schema** | **34** SQLite tables (`modernc.org/sqlite`) |
| **Shell Completions** | **6** (`bash`, `zsh`, `fish`, `powershell`, `sh`, `pwsh`) |
| **Embedded Assets** | Brand `logo.svg`, **5** `.mp3` audio cues, **7** tree-sitter `.scm` queries |

---

## 🏗️ Architecture

```mermaid
flowchart LR
  subgraph Client["User Interfaces"]
    TUI["Bubble Tea TUI<br/>(promptEditor + 34 themes)"]
    CLI["CLI & Scripts<br/>(dz-harness run / api / stats)"]
    WEB["Offline Web Console<br/>(/ + /logo.svg)"]
    ACP["ACP Stdio Client<br/>(JSON-RPC 2.0)"]
  end

  subgraph Core["Local DZ HARNESS Engine (Single Binary)"]
    SRV["HTTP v2 API Server<br/>175 OpenAPI Routes + SSE"]
    AUTH["Auth & Credentials<br/>Basic + HMAC Tokens"]
    LOOP["Agent & Tool Loop<br/>13 Built-in Tools"]
    ROUTER["Multi-Provider Router<br/>OpenAI / Anthropic / Gemini"]
    DB[("SQLite Store<br/>34 Tables (Zero CGO)")]
  end

  subgraph Ext["Integrations"]
    LLMS["338 AI Providers"]
    MCPS["MCP Servers<br/>(stdio / HTTP)"]
    GIT["Git Worktrees & VCS"]
  end

  TUI --> SRV
  CLI --> SRV
  WEB --> SRV
  ACP --> SRV
  SRV --> AUTH
  SRV --> LOOP
  SRV --> DB
  LOOP --> ROUTER
  LOOP --> GIT
  LOOP --> MCPS
  ROUTER --> LLMS
```

---

## 🚀 Quick Start (Termux)

### Prerequisites

```bash
pkg update && pkg install -y golang git
```

### One-Step Build & Install

```bash
git clone https://github.com/dzshowrav/dz-harness.git
cd dz-harness
chmod +x scripts/install-termux.sh
./scripts/install-termux.sh
```

This compiles a stripped static binary with `CGO_ENABLED=0`, installs it into `$PREFIX/bin/dz-harness`, and automatically ensures Termux `x11-repo` + `chromium` are ready for the built-in permanent Playwright CDP MCP (pass `--no-browser` or `SKIP_BROWSER=1` to skip browser installation).

Also ships **4 zero-install built-in permanent MCP servers** natively compiled in Go (`dz-harness mcp list`):
- `agentmemory` (`dz-harness mcp serve-memory`) — 14 persistent SQLite + BM25 memory tools + `/memory` modal
- `sequential-thinking` (`dz-harness mcp serve-thinking`) — structured revision/branching chain + `/thoughts` modal
- `filesystem` (`dz-harness mcp serve-filesystem`) — 16 symlink-sandboxed file/tree tools
- `playwright` (`dz-harness mcp serve-playwright`) — 25 pure-Go WebSocket CDP browser automation tools + `/browser` modal

Launch from **any** folder:

```bash
dz-harness
```

### First-Run Setup Inside TUI

1. Type `/connect` (or open `/` → select `/connect`).
2. Pick any of the **338 providers** (e.g., Anthropic, OpenAI, Google, OpenRouter, Groq, DeepSeek).
3. Paste your API key in the masked `Key> ` prompt and press `Enter`.
4. Type `/models` (or press `Ctrl+M`) — your provider's models unlock automatically.
5. Type `/themes` (or press `Ctrl+T`) to preview and lock in your favorite theme.

### Manual Build & Cross-Compilation

```bash
# Single static binary in current directory
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dz-harness ./cmd/dz-harness

# Cross-platform release builds
chmod +x scripts/build.sh
./scripts/build.sh
```

### Shell Completions

```bash
dz-harness --completions bash > ~/.bashrc.d/dz-harness.bash   # or source directly
dz-harness --completions zsh  > "${fpath[1]}/_dz-harness"
dz-harness --completions fish > ~/.config/fish/completions/dz-harness.fish
```

Also supports `sh`, `powershell`, and `pwsh`.

---

## 🎛️ TUI & Slash Commands

DZ HARNESS launches directly into a **headerless, full-viewport terminal workspace** tuned for mobile screens:

- **Live `/` Slash Menu**: Compact **8-row floating popup** anchored cleanly above the input bar with fuzzy/prefix filtering, `▲`/`▼` scroll indicators, `PgUp`/`PgDn`/`↑`/`↓` scrolling through all **47 built-in + custom workspace commands**, `Tab` completion, and instant `Enter` execution.
- **`@` Mention Picker**: Fuzzy-search project files, agents (`@build`, `@plan`, `@explore`), and loaded `SKILL.md` skills directly inside any prompt.
- **`!` Inline Shell Mode**: Press `!` on an empty prompt to switch to amber `SHELL` mode and execute commands directly against your active directory (`Esc` returns to prompt mode).
- **Multi-Line Word-Wrapping Input**: `Alt+Enter` inserts newlines; `promptEditor` dynamically grows up to 6 lines on tall displays while keeping exact screen height with zero dead rows.
- **Persistent Preferences**: Selected `theme`, `model`, `thinking`, `mouse`, and `sidebar` settings save automatically to your user CLI config.

> [!TIP]
> **Termux Scrolling & Text Selection (`/mouse` or `Ctrl+L`)**: Mouse Capture is **ON by default** so conversation wheel scrolling works out of the box. Run **`/mouse`** (or press **`Ctrl+L`**) inside the TUI anytime to toggle **Mouse Capture (`ON` / `OFF`)** and persist your preference:
> - **Mouse Capture `ON`** — intercepts mouse/trackpad scroll wheel events directly inside the conversation viewport.
> - **Mouse Capture `OFF` (native drag copy)** — hands touch/drag back to Termux for native long-press text selection/copy and Termux gesture scrolling (`PgUp` / `PgDn` / `Ctrl+U` / `Alt+G` also scroll anytime).

### Keyboard Shortcuts

| Key | Action |
|---|---|
| `/` | Open floating Slash Command menu (all 42+ commands) |
| `@` | Open `@file` / `@agent` / `@skill` mention picker |
| `!` *(empty prompt)* | Toggle inline `SHELL` execution mode |
| `Tab` | Cycle active agent (`build` / `plan` / `explore`) |
| `Ctrl+M` | Open model picker |
| `Alt+T` | Cycle reasoning / thinking effort (`off`/`low`/`medium`/`high`/`xhigh`/`max`) |
| `Ctrl+S` | Open session switcher |
| `Ctrl+T` | Open 34-theme live preview switcher |
| `Ctrl+P` | Open full Command Palette |
| `Ctrl+O` | Expand or collapse tool output details |
| `Alt+S` | Show or hide the pinned live step checklist tray |
| `Ctrl+R` | Fold or expand inline Thinking cards |
| `Ctrl+L` | Toggle Mouse Capture (`ON` wheel scroll / `OFF` Termux native drag & copy) |
| `Alt+X` | Open interactive `/dev/ptmx` terminal modal |
| `Alt+G` | Jump back to latest message at bottom of transcript |
| `Ctrl+B` | Toggle right info sidebar *(wide screens)* |
| `Ctrl+N` | Start a new session |
| `Alt+Enter` | Insert newline in multi-line prompt |
| `Ctrl+W` / `Ctrl+U` / `Ctrl+K` / `Ctrl+D` | Readline word delete / line kill / forward delete |
| `PgUp` / `PgDn` | Scroll chat transcript or slash menu pages |
| `?` *(empty prompt)* | Open Help & Keybinds modal |
| `Ctrl+C` | Interrupt active generation (or quit when idle) |

<details>
<summary><b>📋 View All 42 Built-In Slash Commands</b></summary>

<br/>

| Command | Aliases | Category | Keybind | Description |
|---|---|---|---|---|
| `/new` | — | Session | `Ctrl+N` | Start a new conversation session |
| `/sessions` | `/resume`, `/continue` | Session | `Ctrl+S` | Browse and switch between sessions |
| `/models` | — | Agent | `Ctrl+M` | Select AI provider and model |
| `/agents` | — | Agent | `Tab` | Select active agent (`build` / `plan` / `explore`) |
| `/themes` | `/theme` | System | `Ctrl+T` | Preview and switch among 34 UI themes |
| `/settings` | — | System | — | Configure appearance, session & behavior |
| `/connect` | `/login`, `/auth`, `/provider` | Integration | — | Add API key, Ollama, or custom provider (338) |
| `/mcps` | — | Agent | — | Inspect Model Context Protocol servers |
| `/skills` | — | Prompt | — | Browse and run `SKILL.md` instructions |
| `/worktrees` | — | Session | — | Create and list git worktrees |
| `/cd <dir>` | — | Session | — | Change active working directory |
| `/rename <title>` | — | Session | — | Rename current session title |
| `/fork` | — | Session | — | Branch current conversation into a new fork |
| `/compact` | — | Session | — | Summarize & compact session context |
| `/undo` | — | Session | — | Revert the last user/assistant turn |
| `/redo` | — | Session | — | Restore the reverted turn |
| `/diff` | — | Session | — | Show unified or split git diff viewer |
| `/tools` | — | Session | `Ctrl+O` | Expand or collapse tool card details |
| `/steps` | `/todos`, `/checklist` | Session | `Alt+S` | Show/hide pinned live step checklist tray |
| `/attach <path>` | — | Prompt | — | Attach local file or image to next prompt |
| `/preview <path>` | `/media`, `/img` | Prompt | — | Open zoomable image/media preview viewer |
| `/stash` | — | Prompt | — | Save or restore prompt drafts (with per-tab draft sync) |
| `/free` | — | Agent | — | Pick zero-cost / `:free` models |
| `/experiments` | — | System | — | Toggle experimental runtime feature flags |
| `/devtools` | — | System | — | Toggle live runtime heap/goroutine/tab status bar |
| `/subagents` | — | Agent | — | Inspect child/subagent sessions live |
| `/terminal` | `/pty`, `/term`, `/console` | System | `Alt+X` | Open raw `/dev/ptmx` interactive shell modal |
| `/lsp` | — | Agent | — | Inspect warm LSP servers & diagnostics |
| `/memory` | `/mem`, `/memories` | Agent | — | Browse, search & manage built-in persistent memories |
| `/thoughts` | `/seq`, `/sequential` | Agent | — | Inspect built-in `sequentialthinking` chain & branches |
| `/browser` | `/pw`, `/playwright` | Agent | — | Inspect built-in Chromium CDP browser & open tabs |
| `/keybinds` | — | System | — | Remap TUI keyboard shortcuts |
| `/mouse` | — | System | `Ctrl+L` | Toggle mouse capture (scroll wheel vs Termux native drag/copy) |
| `/timeline` | — | Session | — | Jump to any turn in this session |
| `/find` | — | Session | — | Search messages in current transcript |
| `/copy` | — | Session | — | Copy last response (OSC 52 + `termux-clipboard-set`) |
| `/export` | — | Session | — | Export session transcript to JSON file |
| `/variants` | `/thinking`, `/effort` | Agent | `Alt+T` | Pick reasoning effort (`off`/`low`/`medium`/`high`/`xhigh`/`max`) |
| `/sidebar` | — | Session | `Ctrl+B` | Show or hide right info sidebar |
| `/usage` | — | Agent | — | Inspect token usage and cost breakdown |
| `/status` | — | System | — | Inspect server, model, auth & MCP status |
| `/debug` | — | System | — | Show environment paths and runtime info |
| `/reload` | — | System | — | Reload server configuration & agents |
| `/pair` | `/web` | System | — | Generate one-time browser pairing URL |
| `/clear` | — | Session | — | Clear screen transcript or start fresh |
| `/help` | — | System | `?` | Show keybinds and all 47 slash commands |
| `/exit` | `/quit`, `/q` | System | `Ctrl+C` | Quit DZ HARNESS |

</details>

---

## 🛠️ Built-In Tools (31 + Permanent MCPs)

| Tool | Purpose |
|---|---|
| `read` | Line-numbered text, image (PNG/JPEG/GIF/WEBP multimodal), and PDF extraction |
| `write` | Create or overwrite files with automatic parent directory creation |
| `edit` | Exact string replacement with single/multi-occurrence safety checks |
| `multiedit` | Apply multiple sequential edits to a single file |
| `patch` | Structured multi-file patch engine (`Add` / `Update` / `Delete` / `Move`) + unified diff fallback |
| `list` | Tree-structured directory listing with depth limits |
| `glob` | Fast workspace file matching |
| `grep` | Regex content search across non-binary files |
| `shell` | Execute shell commands with timeout & full disk spill-to-file on large output |
| `webfetch` | Fetch HTTP/HTTPS URLs with automatic HTML-to-Markdown conversion |
| `websearch` | Web search supporting Exa API key or keyless HTML fallback |
| `todowrite` / `todoread` | Track and read structured multi-step task checklists per workspace |
| `lsp` | Code intelligence (`diagnostics`, `symbols`, `hover`, `definition`, `references`, `completion`) |
| `question` | Queue clarifying structured prompts |
| `classify` | Present structured single/multi-choice classification prompts |
| `skill` | Discover and load local `SKILL.md` workflow instructions |
| `subagent` | Delegate subtasks to focused child runs (`--agent <type>`) |
| `session_search` | Search past sessions and transcripts by keywords or ID |
| `cross_session` | Create, prompt, or interrupt sibling sessions |
| `cd` | Change active working directory mid-session |
| `workspace` | Rename/move sessions, manage git worktrees, and search models |
| `wait` / `cancel` | Wait for or cancel active background jobs and sessions |
| `env_secret` | Interactive secret prompt & encrypted/vaulted storage without chat leak |
| `mcp_resources` | List and read resources exposed by configured MCP servers |
| `artifact` | Create, read, update, list, and serve live HTML/web artifacts |
| `image_generate` | Generate images via OpenAI-compatible or Gemini multimodal models |
| `video_generate` | Start asynchronous video generation via Google Veo or compatible APIs |
| `automation` | Create, pause, resume, run, or delete scheduled cron/interval automations |
| `codemode` | Execute async JavaScript pipelines in Bun/Node with `tools.<name>(args)` bridge |

---

## 💻 CLI Reference

| Command | Description |
|---|---|
| `dz-harness [directory]` | Launch interactive Bubble Tea TUI |
| `dz-harness mini [flags]` | Compact alternate-screen mini TUI (`--demo` preview supported) |
| `dz-harness run [message...]` | Non-interactive prompt loop (`-f` files, `-c`, `-s`, `--fork`, `-w` worktree, `--format json`, `--auto`) |
| `dz-harness serve [flags]` | Start local HTTP v2 API server & offline Web UI (`--hostname`, `--port`, `--cors`, `--service`, `--stdio`) |
| `dz-harness acp [--login]` | Run Agent Client Protocol server over stdio ndjson JSON-RPC 2.0 |
| `dz-harness api <op \| method path>` | Call any of the 175 OpenAPI endpoints directly from CLI |
| `dz-harness auth <list\|login\|logout\|switch\|export\|import>` | Manage stored credentials & environment integrations |
| `dz-harness mcp <list\|add\|auth\|logout>` | Configure, probe, and authenticate MCP servers |
| `dz-harness plugin <list\|add\|check\|update\|remove>` | Inspect and update built-in, local, and package plugins |
| `dz-harness models` | Print sorted list of active `provider/model` identifiers |
| `dz-harness stats [flags]` | Display token/cost heatmaps, model & tool breakdowns (`--days`, `--year`, `--all`, `--json`) |
| `dz-harness session <list\|delete\|export\|import>` | Manage SQLite sessions (`less -R -S` TTY pager for long lists) |
| `dz-harness service <start\|stop\|restart\|status\|get\|set\|unset>` | Manage background daemon & `service.json` config |
| `dz-harness machine <add\|list\|remove\|update>` | Manage paired experimental remote worker machines |
| `dz-harness pair [--url] [--remote]` | Generate one-time browser/device pairing links |
| `dz-harness reload` | Reload server config, agents, and discovery cache |
| `dz-harness debug <paths\|agents\|config\|heap-dump>` | Inspect resolved XDG paths, agents, redacted config, or Go heap profile |
| `dz-harness upgrade [target]` | Check latest release and display Termux-aware upgrade method |
| `dz-harness uninstall [--dry-run] [--force]` | Clean global cache while keeping sessions and config safe |

---

## 🌐 API & Offline Web Console

Start the local server:

```bash
dz-harness serve --hostname 127.0.0.1 --port 4096
```

- **Local Web Console**: `http://127.0.0.1:4096/` *(100% offline, embeds `/logo.svg` directly, zero CDN requests)*
- **Brand Assets**: `GET /logo.svg` and `GET /favicon.svg`
- **OpenAPI 3.1 Document**: `GET /openapi.json` *(175 paths covering sessions, forks, diffs, projects, worktrees, providers, integrations, credentials, MCP, plugins, blobs, secrets, automations, shell, VCS, filesystem, and SSE events)*
- **Authentication**: Constant-time SHA-256 HTTP Basic Auth or HMAC-signed session tokens (`<exp>.<mac>`)

---

## 🎨 Themes (34)

<details>
<summary><b>🎨 Expand Full Theme Gallery (34 Built-In Palettes)</b></summary>

<br/>

`aura` • `ayu` • `carbonfox` • `catppuccin` • `catppuccin-frappe` • `catppuccin-macchiato` • `cobalt2` • `cursor` • `dracula` • `everforest` • `flexoki` • `github` • `gruvbox` • `kanagawa` • `lucent-orng` • `material` • `matrix` • `mercury` • `monokai` • `nightowl` • `nord` • `one-dark` • `orng` • `osaka-jade` • `palenight` • `rosepine` • `solarized` • `synthwave84` • `tokyonight` • `vercel` • `vesper` • `zenburn` *(+ 2 built-in dark default palettes = 34 total)*

Switch live inside the TUI with **`Ctrl+T`** or **`/themes`**.

</details>

---

## 📂 Project Layout

```text
dz-harness/
├── cmd/dz-harness/        # CLI entrypoint & process setup
├── docs/badges/           # Local offline SVG badges
├── internal/
│   ├── acp/               # Agent Client Protocol JSON-RPC 2.0 server
│   ├── agent/             # Built-in & custom Markdown agent loader
│   ├── assets/            # Embedded logo.svg, 34 themes, 5 audio cues, 7 .scm queries
│   ├── cli/               # Parser, command specs, handlers & 6 shell completions
│   ├── config/            # JSONC loader, {env:}/{file:} interpolation & redaction
│   ├── db/                # Pure-Go SQLite layer (34 tables, sessions, creds, blobs, secrets)
│   ├── mcp/               # MCP stdio/HTTP JSON-RPC 2.0 client
│   ├── models/            # Embedded catalog + 338 provider specs
│   ├── paths/             # XDG & Termux-aware path resolution
│   ├── plugin/            # Built-in, local & package plugin manager
│   ├── provider/          # Streaming OpenAI / Anthropic / Gemini HTTP client
│   ├── runner/            # Non-interactive runner & ANSI stats heatmap renderer
│   ├── server/            # HTTP v2 server, 175 OpenAPI routes, auth, SSE & offline Web UI
│   ├── tools/             # 13 built-in coding tools (incl. patch, websearch, subagent)
│   ├── tui/               # Bubble Tea TUI, custom promptEditor, slash menu & modals
│   └── version/           # Build metadata & brand constants
├── scripts/               # install-termux.sh & cross-platform build.sh
└── test/                  # End-to-end & integration test suite
```

---

## 🧪 Running Tests

```bash
go test -v ./...
```

Includes unit tests for embedded assets & all 34 theme palettes (`internal/assets`), live HTTP v2 API & 175-path OpenAPI checks (`internal/server`), coding tools (`internal/tools`), Bubble Tea TUI / slash menu / `promptEditor` / `/connect` (`internal/tui`), and full CLI integration tests (`test`).

---

## 📄 License

Released under the **MIT License** — see [LICENSE](LICENSE) for details.

<div align="center">

<sub>Built custom for Termux (`android/arm64`) • <b>DZ HARNESS</b></sub>

</div>
