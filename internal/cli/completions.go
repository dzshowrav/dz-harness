package cli

import (
	"compress/gzip"
	"embed"
	"fmt"
	"io"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/version"
)

//go:embed completions/*.gz
var completionsFS embed.FS

// PrintCompletions outputs the static shell completion script for shellName.
func PrintCompletions(shellName string) (string, error) {
	key := shellName
	switch shellName {
	case "sh":
		key = "bash"
	case "pwsh":
		key = "powershell"
	case "bash", "zsh", "fish", "powershell":
	default:
		return "", fmt.Errorf("Invalid value for flag --completions: %q. Expected: \"bash\" | \"zsh\" | \"fish\" | \"powershell\" | \"sh\" | \"pwsh\"", shellName)
	}
	f, err := completionsFS.Open("completions/" + key + ".gz")
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer gz.Close()
	raw, err := io.ReadAll(gz)
	if err != nil {
		return "", err
	}
	out := string(raw)
	if cliName := version.CLIName(); cliName != "opencode" {
		out = strings.ReplaceAll(out, "opencode", cliName)
	}
	return out, nil
}
