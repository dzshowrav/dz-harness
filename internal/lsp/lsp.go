package lsp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ServerStatus describes a discovered LSP binary and whether it is installed on this host.
type ServerStatus struct {
	ID         string   `json:"id"`
	Language   string   `json:"language"`
	Binary     string   `json:"binary"`
	Args       []string `json:"args,omitempty"`
	Installed  bool     `json:"installed"`
	Path       string   `json:"path,omitempty"`
	Extensions []string `json:"extensions"`
}

// Diagnostic represents a structured lint/compiler/LSP diagnostic item.
type Diagnostic struct {
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Severity string `json:"severity"` // "error", "warning", "info"
	Source   string `json:"source"`
	Message  string `json:"message"`
}

var knownServers = []ServerStatus{
	{ID: "gopls", Language: "go", Binary: "gopls", Args: []string{"serve"}, Extensions: []string{".go"}},
	{ID: "ts", Language: "typescript", Binary: "typescript-language-server", Args: []string{"--stdio"}, Extensions: []string{".ts", ".tsx", ".js", ".jsx"}},
	{ID: "pyright", Language: "python", Binary: "pyright-langserver", Args: []string{"--stdio"}, Extensions: []string{".py"}},
	{ID: "rust-analyzer", Language: "rust", Binary: "rust-analyzer", Extensions: []string{".rs"}},
	{ID: "clangd", Language: "c/cpp", Binary: "clangd", Extensions: []string{".c", ".cpp", ".cc", ".h", ".hpp"}},
	{ID: "lua", Language: "lua", Binary: "lua-language-server", Extensions: []string{".lua"}},
}

// ProbeServers checks which language server binaries are available in PATH.
func ProbeServers() []ServerStatus {
	out := make([]ServerStatus, 0, len(knownServers))
	for _, s := range knownServers {
		cp := s
		if p, err := exec.LookPath(s.Binary); err == nil {
			cp.Installed = true
			cp.Path = p
		}
		out = append(out, cp)
	}
	return out
}

// CollectDiagnostics runs lightweight workspace diagnostics using available native checkers/LSP tools.
func CollectDiagnostics(ctx context.Context, dir string) []Diagnostic {
	var diags []Diagnostic
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Go workspace diagnostics via `go vet` when go.mod exists
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		if _, err := exec.LookPath("go"); err == nil {
			cmd := exec.CommandContext(cctx, "go", "vet", "./...")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil && len(out) > 0 {
				for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
						continue
					}
					diags = append(diags, Diagnostic{File: dir, Severity: "warning", Source: "go-vet", Message: line})
					if len(diags) >= 50 {
						return diags
					}
				}
			}
		}
	}

	// JSON syntax validation for root config files
	for _, name := range []string{"package.json", "opencode.json", "tsconfig.json"} {
		fp := filepath.Join(dir, name)
		data, err := os.ReadFile(fp)
		if err != nil {
			continue
		}
		var v any
		if err := json.Unmarshal(data, &v); err != nil {
			diags = append(diags, Diagnostic{File: name, Severity: "error", Source: "json", Message: err.Error()})
		}
	}
	return diags
}
