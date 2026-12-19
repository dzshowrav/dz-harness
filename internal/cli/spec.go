package cli

import (
	"strconv"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/server"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// ArgKind defines argument type for help rendering & validation.
type ArgKind int

const (
	ArgString ArgKind = iota
	ArgChoice
)

// ArgSpec describes a positional CLI argument.
type ArgSpec struct {
	Name        string
	Kind        ArgKind
	Description string
	Optional    bool
	Variadic    bool
	Min         int
	Max         int // 0 means unbounded
	Choices     []string
}

// FlagKind defines flag value types.
type FlagKind int

const (
	FlagBool FlagKind = iota
	FlagString
	FlagInt
	FlagChoice
	FlagKeyValue
	FlagOptionalValue
)

// FlagSpec describes a CLI flag.
type FlagSpec struct {
	Name        string
	Alias       string
	Kind        FlagKind
	Metavar     string
	Description string
	Choices     []string
	Default     string
	Repeatable  bool
	Hidden      bool
	MinInt      *int
	MaxInt      *int
	Validate    func(string) error
}

// CommandSpec defines a CLI command node, matching OpenCode's Spec.make tree.
type CommandSpec struct {
	Name           string
	Aliases        []string
	Description    string
	Hidden         bool
	Args           []ArgSpec
	Flags          []FlagSpec
	HasStandalone  bool
	HasServer      bool
	PropagateSrv   bool // If true, child commands inherit ServerFlags
	Subcommands    []*CommandSpec
	Handler        func(ctx *ParsedContext) int
	Parent         *CommandSpec
}

func intPtr(v int) *int { return &v }

// StandardGlobalFlags returns the 6 universal global flags in exact effect/cli order.
func StandardGlobalFlags() []FlagSpec {
	return []FlagSpec{
		{Name: "help", Alias: "h", Kind: FlagBool, Description: "Show help information"},
		{Name: "version", Alias: "v", Kind: FlagBool, Description: "Show version information"},
		{Name: "wizard", Kind: FlagBool, Description: "Start wizard mode for a command"},
		{
			Name:        "completions",
			Kind:        FlagChoice,
			Metavar:     "<bash|zsh|fish|powershell|sh|pwsh>",
			Description: "Print shell completion script (choices: bash, zsh, fish, powershell, sh, pwsh)",
			Choices:     []string{"bash", "zsh", "fish", "powershell", "sh", "pwsh"},
		},
		{
			Name:        "log-level",
			Kind:        FlagChoice,
			Metavar:     "<all|trace|debug|info|warn|warning|error|fatal|none>",
			Description: "Sets the minimum log level (choices: all, trace, debug, info, warn, warning, error, fatal, none)",
			Choices:     []string{"all", "trace", "debug", "info", "warn", "warning", "error", "fatal", "none"},
		},
		{Name: "print-logs", Kind: FlagBool, Description: "Print logs to stderr (server logs require --standalone)"},
	}
}

func serverFlagSpecs(standalone, srv bool) []FlagSpec {
	var out []FlagSpec
	if standalone {
		out = append(out, FlagSpec{Name: "standalone", Kind: FlagBool, Description: "Run with a private server instead of the background service"})
	}
	if srv {
		out = append(out, FlagSpec{
			Name:        "server",
			Kind:        FlagString,
			Description: "Connect to a server URL instead of the background service",
			Validate: func(v string) error {
				_, err := server.InferServerURL(v)
				return err
			},
		})
	}
	return out
}

func permissionFlags() []FlagSpec {
	return []FlagSpec{
		{Name: "auto", Kind: FlagBool, Description: "Auto-approve permissions that are not explicitly denied"},
		{Name: "yolo", Kind: FlagBool, Hidden: true},
		{Name: "dangerously-skip-permissions", Kind: FlagBool, Hidden: true},
	}
}

func loginArgs() []ArgSpec {
	return []ArgSpec{
		{Name: "target", Kind: ArgString, Description: "Integration ID, name, or well-known provider URL (optional)", Optional: true},
	}
}

func loginFlags() []FlagSpec {
	return []FlagSpec{
		{Name: "method", Kind: FlagString, Description: "Authentication method ID"},
		{Name: "answer", Kind: FlagString, Description: "Provider form answer (key=value; repeat for multiple fields)", Repeatable: true},
	}
}

func validateURLFlag(v string) error {
	_, err := server.ParseServerURL(v)
	return err
}

// BuildRootSpec constructs the full OpenCode v2.6.4 command tree.
func BuildRootSpec() *CommandSpec {
	updaterMethods := []string{"curl", "npm", "pnpm", "bun", "yarn", "vp", "brew", "winget"}
	pathChoices := []string{"db", "home", "data", "config", "cache", "state", "tmp", "bin", "log", "repos"}

	root := &CommandSpec{
		Name:        version.CLIName(),
		Description: "DZ HARNESS command line interface",
		Args: []ArgSpec{
			{Name: "directory", Kind: ArgString, Description: "Directory to start DZ HARNESS in (optional)", Optional: true},
		},
		Flags: append([]FlagSpec{
			{Name: "standalone", Kind: FlagBool, Description: "Run with a private server instead of the background service"},
			{
				Name:        "server",
				Kind:        FlagString,
				Description: "Connect to a server URL instead of the background service",
				Validate: func(v string) error {
					_, err := server.InferServerURL(v)
					return err
				},
			},
			{Name: "auto", Kind: FlagBool, Description: "Auto-approve permissions that are not explicitly denied"},
			{Name: "yolo", Kind: FlagBool, Hidden: true},
			{Name: "dangerously-skip-permissions", Kind: FlagBool, Hidden: true},
			{Name: "continue", Alias: "c", Kind: FlagBool, Description: "Continue the last session"},
			{Name: "session", Alias: "s", Kind: FlagString, Description: "Session ID to continue, or to create if it does not exist"},
			{Name: "prompt", Alias: "p", Kind: FlagString, Description: "Prompt to use"},
		}),
		Handler: handleDefault,
		Subcommands: []*CommandSpec{
			{
				Name:        "upgrade",
				Aliases:     []string{"update"},
				Description: "Upgrade DZ HARNESS to the latest or a specific version",
				Args: []ArgSpec{
					{Name: "target", Kind: ArgString, Description: "Version to upgrade to (with or without a leading v) (optional)", Optional: true},
				},
				Flags: []FlagSpec{
					{Name: "method", Alias: "m", Kind: FlagChoice, Choices: updaterMethods, Description: "Installation method to use (choices: " + strings.Join(updaterMethods, ", ") + ")"},
				},
				Handler: handleUpgrade,
			},
			{
				Name:        "uninstall",
				Description: "Uninstall DZ HARNESS, keeping session data, configuration, and state",
				Flags: []FlagSpec{
					{Name: "dry-run", Kind: FlagBool, Description: "Show what would be removed without removing"},
					{Name: "force", Alias: "f", Kind: FlagBool, Description: "Skip confirmation prompts"},
				},
				Handler: handleUninstall,
			},
			{
				Name:        "acp",
				Description: "Start an Agent Client Protocol server",
				Flags: []FlagSpec{
					{Name: "login", Kind: FlagBool, Description: "Run auth login instead of starting the server"},
				},
				Handler: handleACP,
			},
			{
				Name:          "api",
				Description:   "Make a request to the running server",
				HasStandalone: true,
				HasServer:     true,
				Args: []ArgSpec{
					{Name: "operation | method path", Kind: ArgString, Description: "OpenAPI operation ID, or an HTTP method followed by a path", Variadic: true, Min: 1, Max: 2},
				},
				Flags: []FlagSpec{
					{Name: "data", Alias: "d", Kind: FlagString, Description: "Request body"},
					{Name: "header", Alias: "H", Kind: FlagString, Description: "Request header in name:value form", Repeatable: true},
					{Name: "param", Kind: FlagKeyValue, Description: "OpenAPI path or query parameter", Repeatable: true},
				},
				Handler: handleAPI,
			},
			{
				Name:        "debug",
				Description: "Debugging and troubleshooting tools",
				Subcommands: []*CommandSpec{
					{Name: "agents", Description: "List all agents", HasStandalone: true, HasServer: true, Handler: handleDebugAgents},
					{Name: "config", Description: "List configuration sources", HasStandalone: true, HasServer: true, Handler: handleDebugConfig},
					{
						Name:        "heap-dump",
						Description: "Write a heap snapshot of the running server and print its path",
						HasServer:   true,
						Flags: []FlagSpec{
							{Name: "directory", Kind: FlagString, Description: "Directory to write the snapshot into instead of the server's log directory"},
						},
						Handler: handleDebugHeapDump,
					},
					{
						Name:        "paths",
						Description: "Show global paths (data, config, cache, state)",
						Args: []ArgSpec{
							{Name: "name", Kind: ArgChoice, Optional: true, Choices: pathChoices, Description: "Print only one path: db, home, data, config, cache, state, tmp, bin, log, repos (optional)"},
						},
						Handler: handleDebugPaths,
					},
				},
			},
			{
				Name:          "auth",
				Description:   "manage integrations and credentials",
				HasStandalone: true,
				HasServer:     true,
				PropagateSrv:  true,
				Subcommands: []*CommandSpec{
					{
						Name:        "list",
						Description: "list integrations and credentials",
						Flags: []FlagSpec{
							{Name: "format", Kind: FlagChoice, Choices: []string{"default", "json"}, Default: "default", Description: "Output format (choices: default, json)"},
						},
						Handler: handleAuthList,
					},
					{Name: "login", Description: "connect an integration", Args: loginArgs(), Flags: loginFlags(), Handler: handleAuthLogin},
					{
						Name:        "logout",
						Description: "log out of a saved account",
						Args: []ArgSpec{
							{Name: "target", Kind: ArgString, Optional: true, Description: "Integration ID or name (optional)"},
							{Name: "credential", Kind: ArgString, Optional: true, Description: "Credential ID or label (opens an account picker when omitted) (optional)"},
						},
						Handler: handleAuthLogout,
					},
					{
						Name:        "export",
						Description: "print stored credentials, including secrets, as JSON",
						Args: []ArgSpec{
							{Name: "target", Kind: ArgString, Optional: true, Description: "Integration ID or name (exports every integration when omitted) (optional)"},
						},
						Handler: handleAuthExport,
					},
					{
						Name:        "import",
						Description: "import credentials exported by auth export",
						Args: []ArgSpec{
							{Name: "file", Kind: ArgString, Optional: true, Description: "JSON file to import (reads stdin when omitted) (optional)"},
						},
						Handler: handleAuthImport,
					},
					{
						Name:        "switch",
						Description: "switch the active account for an integration",
						Args: []ArgSpec{
							{Name: "target", Kind: ArgString, Optional: true, Description: "Integration ID or name (optional)"},
							{Name: "credential", Kind: ArgString, Optional: true, Description: "Credential ID or label (opens an account picker when omitted) (optional)"},
						},
						Handler: handleAuthSwitch,
					},
				},
			},
			{
				Name:          "login",
				Description:   "Connect an integration (alias for auth login)",
				Hidden:        true,
				HasStandalone: true,
				HasServer:     true,
				Args:          loginArgs(),
				Flags:         loginFlags(),
				Handler:       handleAuthLogin,
			},
			{
				Name:        "mcp",
				Description: "Manage MCP (Model Context Protocol) servers",
				Subcommands: []*CommandSpec{
					{Name: "list", Description: "List configured MCP servers and their status", HasStandalone: true, HasServer: true, Handler: handleMCPList},
					{
						Name:        "add",
						Description: "Add an MCP server to your configuration",
						Args: []ArgSpec{
							{Name: "name", Kind: ArgString, Description: "Name of the MCP server"},
							{Name: "command", Kind: ArgString, Optional: true, Variadic: true, Min: 0, Description: "Command and arguments for a local server, passed after -- (optional)"},
						},
						Flags: []FlagSpec{
							{Name: "url", Kind: FlagString, Description: "URL for a remote MCP server"},
							{Name: "header", Kind: FlagKeyValue, Repeatable: true, Description: "HTTP header for a remote server, as name=value"},
							{Name: "env", Kind: FlagKeyValue, Repeatable: true, Description: "Environment variable for a local server, as name=value"},
							{Name: "global", Kind: FlagBool, Description: "Write to the global config instead of the project config"},
						},
						Handler: handleMCPAdd,
					},
					{
						Name:          "auth",
						Description:   "Authenticate with an OAuth-capable remote MCP server",
						HasStandalone: true,
						HasServer:     true,
						Args: []ArgSpec{
							{Name: "name", Kind: ArgString, Optional: true, Description: "Name of the MCP server (optional)"},
						},
						Handler: handleMCPAuth,
					},
					{
						Name:          "logout",
						Description:   "Remove stored OAuth credentials for an MCP server",
						HasStandalone: true,
						HasServer:     true,
						Args: []ArgSpec{
							{Name: "name", Kind: ArgString, Description: "Name of the MCP server"},
						},
						Handler: handleMCPLogout,
					},
					{
						Name:          "serve-memory",
						Description:   "Run the built-in permanent agentmemory MCP server over stdio",
						HasStandalone: true,
						Flags: []FlagSpec{
							{Name: "directory", Kind: FlagString, Description: "Workspace directory for project-scoped memory isolation"},
						},
						Handler: handleMCPServeMemory,
					},
					{
						Name:          "serve-thinking",
						Description:   "Run the built-in permanent sequential-thinking MCP server over stdio",
						HasStandalone: true,
						Flags: []FlagSpec{
							{Name: "session", Kind: FlagString, Description: "Session ID for persisted thought chain state"},
						},
						Handler: handleMCPServeThinking,
					},
					{
						Name:          "serve-filesystem",
						Description:   "Run the built-in permanent symlink-sandboxed filesystem MCP server over stdio",
						HasStandalone: true,
						Flags: []FlagSpec{
							{Name: "dir", Kind: FlagString, Repeatable: true, Description: "Allowed root directory (repeatable; defaults to current working directory)"},
						},
						Handler: handleMCPServeFilesystem,
					},
					{
						Name:          "serve-playwright",
						Description:   "Run the built-in permanent Playwright CDP MCP server over stdio",
						HasStandalone: true,
						Flags: []FlagSpec{
							{Name: "dir", Kind: FlagString, Description: "Workspace directory for saved screenshots/snapshots"},
							{Name: "cdp-url", Kind: FlagString, Description: "Attach to an existing Chromium CDP HTTP endpoint (e.g. http://127.0.0.1:9222)"},
							{Name: "auto-install", Kind: FlagBool, Description: "Automatically install Termux Chromium if missing"},
						},
						Handler: handleMCPServePlaywright,
					},
					{
						Name:          "setup-playwright",
						Description:   "Install or verify Termux Chromium required by the built-in Playwright MCP",
						HasStandalone: true,
						Handler:       handleMCPSetupPlaywright,
					},
				},
			},
			{
				Name:        "plugin",
				Description: "Manage plugins",
				Subcommands: []*CommandSpec{
					{
						Name:          "list",
						Description:   "List plugins",
						HasStandalone: true,
						HasServer:     true,
						Flags: []FlagSpec{
							{Name: "builtin", Kind: FlagBool, Description: "Include built-in server plugins"},
						},
						Handler: handlePluginList,
					},
					{
						Name:        "add",
						Description: "Install a plugin and add it to the global configuration",
						Args:        []ArgSpec{{Name: "package", Kind: ArgString, Description: "npm registry or Git package specifier"}},
						Handler:     handlePluginAdd,
					},
					{
						Name:          "check",
						Description:   "Check package plugins for updates",
						HasStandalone: true,
						HasServer:     true,
						Args:          []ArgSpec{{Name: "target", Kind: ArgString, Optional: true, Description: "Configured package target (optional)"}},
						Handler:       handlePluginCheck,
					},
					{
						Name:          "update",
						Description:   "Update package plugins",
						HasStandalone: true,
						HasServer:     true,
						Args:          []ArgSpec{{Name: "target", Kind: ArgString, Optional: true, Description: "Configured package target; omit to update all outdated plugins (optional)"}},
						Handler:       handlePluginUpdate,
					},
					{
						Name:        "remove",
						Description: "Remove a plugin from global configuration",
						Args:        []ArgSpec{{Name: "package", Kind: ArgString, Description: "configured package specifier"}},
						Handler:     handlePluginRemove,
					},
				},
			},
			{Name: "models", Description: "List all available models", HasStandalone: true, HasServer: true, Handler: handleModels},
			{
				Name:          "stats",
				Description:   "Show shareable usage statistics",
				HasStandalone: true,
				HasServer:     true,
				Flags: []FlagSpec{
					{Name: "days", Kind: FlagInt, MinInt: intPtr(0), Description: "Show the last N days; 0 means today"},
					{Name: "year", Kind: FlagInt, MinInt: intPtr(1970), MaxInt: intPtr(9999), Description: "Show a calendar year"},
					{Name: "all", Kind: FlagBool, Description: "Show lifetime statistics"},
					{Name: "project", Kind: FlagString, Description: `Filter by project ID, or use "." for the current project`},
					{Name: "models", Kind: FlagBool, Description: "Show model usage"},
					{Name: "tools", Kind: FlagBool, Description: "Show tool reliability"},
					{Name: "cost", Kind: FlagBool, Description: "Show cost and token details"},
					{Name: "full", Kind: FlagBool, Description: "Show every detailed section"},
					{Name: "limit", Kind: FlagInt, MinInt: intPtr(1), Default: "5", Description: "Number of rows in detailed sections"},
					{Name: "json", Kind: FlagBool, Description: "Output statistics as JSON"},
				},
				Handler: handleStats,
			},
			{
				Name:          "mini",
				Description:   "Start the minimal interactive interface",
				HasStandalone: true,
				HasServer:     true,
				Flags: []FlagSpec{
					{Name: "continue", Alias: "c", Kind: FlagBool, Description: "Continue the last session"},
					{Name: "session", Alias: "s", Kind: FlagString, Description: "Session ID to continue, or to create if it does not exist"},
					{Name: "fork", Kind: FlagBool, Description: "Fork the session when continuing"},
					{Name: "replay", Kind: FlagBool, Description: "Restore session history on resume and resize (disable with --no-replay)"},
					{Name: "replay-limit", Kind: FlagInt, Description: "Limit replay to the newest N messages (default: 200)"},
					{Name: "model", Alias: "m", Kind: FlagString, Description: "Model to use in the format provider/model"},
					{Name: "agent", Kind: FlagString, Description: "Agent to use"},
					{Name: "prompt", Alias: "p", Kind: FlagString, Description: "Prompt to use"},
					{Name: "demo", Kind: FlagBool, Hidden: true},
				},
				Handler: handleMini,
			},
			{
				Name:          "run",
				Description:   "Run DZ HARNESS with a message",
				HasStandalone: true,
				HasServer:     true,
				Args: []ArgSpec{
					{Name: "message", Kind: ArgString, Optional: true, Variadic: true, Min: 0, Description: "Message to send (optional)"},
				},
				Flags: append([]FlagSpec{
					{Name: "continue", Alias: "c", Kind: FlagBool, Description: "Continue the last session"},
					{Name: "session", Alias: "s", Kind: FlagString, Description: "Session ID to continue, or to create if it does not exist"},
					{Name: "fork", Kind: FlagBool, Description: "Fork the session before continuing"},
					{Name: "worktree", Alias: "w", Kind: FlagOptionalValue, Metavar: "name", Description: "Start a new session in a new git worktree, optionally with this name"},
					{Name: "model", Alias: "m", Kind: FlagString, Description: "Model to use in the format provider/model#variant"},
					{Name: "agent", Kind: FlagString, Description: "Agent to use"},
					{Name: "format", Kind: FlagChoice, Choices: []string{"default", "json"}, Default: "default", Description: "Output format (choices: default, json)"},
					{Name: "file", Alias: "f", Kind: FlagString, Repeatable: true, Description: "File to attach to the message"},
					{Name: "title", Kind: FlagString, Description: "Session title"},
					{Name: "archived", Kind: FlagBool, Description: "Create the session archived so it stays out of session lists (useful for scripted or CI runs)"},
					{Name: "thinking", Kind: FlagBool, Description: "Show thinking blocks"},
				}, permissionFlags()...),
				Handler: handleRun,
			},
			{
				Name:          "session",
				Description:   "Manage sessions",
				HasStandalone: true,
				HasServer:     true,
				PropagateSrv:  true,
				Subcommands: []*CommandSpec{
					{
						Name:        "list",
						Description: "List top-level sessions in the current project, newest first",
						Flags: []FlagSpec{
							{Name: "max-count", Alias: "n", Kind: FlagInt, MinInt: intPtr(1), Description: "Limit to N most recent sessions (default: 100)"},
							{Name: "format", Kind: FlagChoice, Choices: []string{"table", "json"}, Default: "table", Description: "Output format (choices: table, json)"},
						},
						Handler: handleSessionList,
					},
					{
						Name:        "delete",
						Description: "Delete a session and its child sessions",
						Args:        []ArgSpec{{Name: "sessionID", Kind: ArgString, Description: "Session ID to delete"}},
						Handler:     handleSessionDelete,
					},
					{
						Name:        "export",
						Description: "Export session data as JSON",
						Args:        []ArgSpec{{Name: "session", Kind: ArgString, Optional: true, Description: "Session ID to export (optional)"}},
						Flags:       []FlagSpec{{Name: "sanitize", Kind: FlagBool, Description: "Redact sensitive transcript and file data"}},
						Handler:     handleSessionExport,
					},
					{
						Name:        "import",
						Description: "Import session data from a JSON file or URL",
						Args:        []ArgSpec{{Name: "file", Kind: ArgString, Description: "JSON file or URL to import"}},
						Flags:       []FlagSpec{{Name: "directory", Kind: FlagString, Description: "Directory in which to import the session"}},
						Handler:     handleSessionImport,
					},
				},
			},
			{
				Name:        "service",
				Description: "Manage the background server",
				Subcommands: []*CommandSpec{
					{Name: "start", Description: "Start the background server", Handler: handleServiceStart},
					{Name: "restart", Description: "Restart the background server", Handler: handleServiceRestart},
					{Name: "status", Description: "Show background server status", Handler: handleServiceStatus},
					{Name: "stop", Description: "Stop the background server", Handler: handleServiceStop},
					{
						Name:        "get",
						Description: "Get service configuration",
						Args: []ArgSpec{
							{Name: "key", Kind: ArgString, Optional: true, Description: "Service setting or env (optional)"},
							{Name: "name", Kind: ArgString, Optional: true, Description: "Environment variable name (optional)"},
						},
						Handler: handleServiceGet,
					},
					{
						Name:        "set",
						Description: "Set service configuration",
						Args: []ArgSpec{
							{Name: "key", Kind: ArgString, Description: "Service setting or env"},
							{Name: "value", Kind: ArgString, Description: "Setting value or environment variable name"},
							{Name: "env-value", Kind: ArgString, Optional: true, Description: "Environment variable value (optional)"},
						},
						Handler: handleServiceSet,
					},
					{
						Name:        "unset",
						Description: "Unset service configuration",
						Args: []ArgSpec{
							{Name: "key", Kind: ArgString, Description: "Service setting or env"},
							{Name: "name", Kind: ArgString, Optional: true, Description: "Environment variable name (optional)"},
						},
						Handler: handleServiceUnset,
					},
				},
			},
			{Name: "reload", Description: "Reload configuration", HasStandalone: true, HasServer: true, Handler: handleReload},
			{
				Name:          "machine",
				Description:   "Manage remote machines",
				HasStandalone: true,
				HasServer:     true,
				PropagateSrv:  true,
				Subcommands: []*CommandSpec{
					{
						Name:        "add",
						Description: "Add a machine and print a one-time join string",
						Args:        []ArgSpec{{Name: "name", Kind: ArgString, Description: "Name of the machine"}},
						Flags: []FlagSpec{
							{Name: "url", Kind: FlagString, Description: "Use an external HTTP(S) server URL in the join string", Validate: validateURLFlag},
							{Name: "replace", Kind: FlagBool, Description: "Replace the key of an already-paired machine"},
						},
						Handler: handleMachineAdd,
					},
					{Name: "list", Description: "List machines", Handler: handleMachineList},
					{
						Name:        "remove",
						Description: "Remove a machine",
						Args:        []ArgSpec{{Name: "name", Kind: ArgString, Description: "Name of the machine"}},
						Handler:     handleMachineRemove,
					},
					{
						Name:        "update",
						Description: "Update a machine's worker",
						Args:        []ArgSpec{{Name: "name", Kind: ArgString, Optional: true, Description: "Name of the machine (optional)"}},
						Flags: []FlagSpec{
							{Name: "all", Kind: FlagBool, Description: "Update every online machine"},
							{Name: "to", Kind: FlagString, Description: "Worker version to update to, such as 0.2.0 (default: the one this server recommends)"},
							{Name: "force", Kind: FlagBool, Description: "Stop running commands and port forwards instead of waiting for them"},
							{Name: "wait", Kind: FlagBool, Description: "Wait until each machine reconnects on the new version"},
						},
						Handler: handleMachineUpdate,
					},
				},
			},
			{
				Name:        "pair",
				Description: "Print one-time links to connect a browser or app",
				Flags: []FlagSpec{
					{Name: "url", Kind: FlagString, Description: "Use an external HTTP(S) server URL in pairing links", Validate: validateURLFlag},
					{Name: "remote", Kind: FlagBool, Description: "Pair through a managed Cloudflare Tunnel remote address (exposes the server to the internet)"},
					{Name: "status", Kind: FlagBool, Description: "Show active managed Cloudflare Tunnel status"},
					{Name: "stop", Kind: FlagBool, Description: "Stop the active managed Cloudflare Tunnel"},
					{Name: "yes", Alias: "y", Kind: FlagBool, Description: "Accept exposing the server to the internet when --remote enables remote access for the first time (required without an interactive terminal)"},
				},
				Handler: handlePair,
			},
			{
				Name:        "serve",
				Description: "Start the v2 API and web server",
				Flags: []FlagSpec{
					{Name: "hostname", Kind: FlagString},
					{Name: "port", Kind: FlagInt, MinInt: intPtr(0), MaxInt: intPtr(65535)},
					{Name: "cors", Kind: FlagString, Repeatable: true, Description: "Additional allowed CORS origin (repeat for multiple origins)"},
					{Name: "service", Kind: FlagBool},
					{Name: "stdio", Kind: FlagBool},
				},
				Handler: handleServe,
			},
			{
				Name:          "setup-browser",
				Description:   "Install or verify Termux Chromium for built-in Playwright MCP",
				Hidden:        true,
				HasStandalone: true,
				Handler:       handleMCPSetupPlaywright,
			},
		},
	}

	var wireParents func(cmd *CommandSpec)
	wireParents = func(cmd *CommandSpec) {
		for _, sub := range cmd.Subcommands {
			sub.Parent = cmd
			if cmd.PropagateSrv {
				if cmd.HasStandalone {
					sub.HasStandalone = true
				}
				if cmd.HasServer {
					sub.HasServer = true
				}
				if cmd.PropagateSrv {
					sub.PropagateSrv = true
				}
			}
			wireParents(sub)
		}
	}
	wireParents(root)
	return root
}

// ParseIntFlag validates integer flags with min/max bounds.
func ParseIntFlag(spec FlagSpec, raw string) (int, error) {
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	if spec.MinInt != nil && v < *spec.MinInt {
		return 0, strconv.ErrRange
	}
	if spec.MaxInt != nil && v > *spec.MaxInt {
		return 0, strconv.ErrRange
	}
	return v, nil
}
