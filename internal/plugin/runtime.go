package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// HookResult represents the JSON response from a local JS/TS/shell plugin hook.
type HookResult struct {
	Plugin string         `json:"plugin"`
	Event  string         `json:"event"`
	OK     bool           `json:"ok"`
	Output string         `json:"output,omitempty"`
	Error  string         `json:"error,omitempty"`
	Data   map[string]any `json:"data,omitempty"`
}

func runtimeForScript(path string) (string, []string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".ts", ".tsx", ".mts":
		if p, err := exec.LookPath("bun"); err == nil {
			return p, []string{"run", path}, true
		}
		return "", nil, false
	case ".js", ".mjs", ".cjs":
		if p, err := exec.LookPath("bun"); err == nil {
			return p, []string{"run", path}, true
		}
		if p, err := exec.LookPath("node"); err == nil {
			return p, []string{path}, true
		}
		return "", nil, false
	case ".sh":
		return "sh", []string{path}, true
	default:
		return "", nil, false
	}
}

// DiscoverScripts returns executable local plugin hook scripts from project & global plugin dirs.
func DiscoverScripts(globalConfigDir, projectDir string) []string {
	dirs := []string{
		filepath.Join(projectDir, ".opencode", "plugin"),
		filepath.Join(globalConfigDir, "plugin"),
	}
	var scripts []string
	seen := map[string]bool{}
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			full := filepath.Join(d, e.Name())
			if seen[full] {
				continue
			}
			if _, _, ok := runtimeForScript(full); ok {
				seen[full] = true
				scripts = append(scripts, full)
			}
		}
	}
	return scripts
}

// RunHook invokes discovered plugin scripts (via bun/node/sh) with a JSON stdin event payload.
func RunHook(ctx context.Context, globalConfigDir, projectDir, event string, payload map[string]any) []HookResult {
	scripts := DiscoverScripts(globalConfigDir, projectDir)
	if len(scripts) == 0 {
		return nil
	}
	envJSON, _ := json.Marshal(map[string]any{
		"event":     event,
		"directory": projectDir,
		"payload":   payload,
	})
	results := make([]HookResult, 0, len(scripts))
	for _, script := range scripts {
		bin, args, ok := runtimeForScript(script)
		if !ok {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		cmd := exec.CommandContext(cctx, bin, args...)
		cmd.Dir = projectDir
		cmd.Stdin = bytes.NewReader(envJSON)
		cmd.Env = append(os.Environ(), "DZ_HARNESS_EVENT="+event, "DZ_HARNESS_DIR="+projectDir)
		var out, errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		err := cmd.Run()
		cancel()
		hr := HookResult{
			Plugin: filepath.Base(script),
			Event:  event,
			OK:     err == nil,
			Output: strings.TrimSpace(out.String()),
		}
		if err != nil {
			hr.Error = strings.TrimSpace(errBuf.String())
			if hr.Error == "" {
				hr.Error = err.Error()
			}
		} else if strings.HasPrefix(hr.Output, "{") {
			var parsed map[string]any
			if json.Unmarshal([]byte(hr.Output), &parsed) == nil {
				hr.Data = parsed
			}
		}
		results = append(results, hr)
	}
	return results
}
