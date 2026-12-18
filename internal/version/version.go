package version

import "os"

// Build-time variables; overridable via -ldflags "-X github.com/dzshowrav/dz-harness/internal/version.Version=..."
var (
	Version  = "2.6.4"
	Channel  = "latest"
	Artifact = "cli"
	Brand    = "DZ HARNESS"
)

// CLIName returns the CLI command name used in help, version, and completions output.
func CLIName() string {
	if name := os.Getenv("OPENCODE_CLI_NAME"); name != "" {
		return name
	}
	return "dz-harness"
}

// EffectiveChannel returns the TUI/runtime channel respecting OPENCODE_TUI_CHANNEL.
func EffectiveChannel() string {
	if ch := os.Getenv("OPENCODE_TUI_CHANNEL"); ch != "" {
		return ch
	}
	return Channel
}

// IsLocal reports whether this build runs on the local channel.
func IsLocal() bool {
	return Channel == "local"
}
