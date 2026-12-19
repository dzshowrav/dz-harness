package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

// PromptDirective holds mutations or veto decisions returned by prompt.before hooks.
type PromptDirective struct {
	Text     string
	System   string
	Block    bool
	Reason   string
	Modified bool
}

// ToolDirective holds mutations or veto decisions returned by tool.before hooks.
type ToolDirective struct {
	Input    map[string]any
	Block    bool
	Reason   string
	Modified bool
}

// CustomToolSpec describes a plugin-registered tool callable by the model.
type CustomToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Schema      map[string]any `json:"schema,omitempty"`
	Script      string         `json:"script,omitempty"`
}

func pluginDirs(globalConfigDir, projectDir string) []string {
	dirs := []string{}
	if projectDir != "" {
		dirs = append(dirs,
			filepath.Join(projectDir, ".dz-harness", "plugin"),
			filepath.Join(projectDir, ".opencode", "plugin"),
		)
	}
	if globalConfigDir != "" {
		dirs = append(dirs, filepath.Join(globalConfigDir, "plugin"))
	}
	return dirs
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
	var scripts []string
	seen := map[string]bool{}
	for _, d := range pluginDirs(globalConfigDir, projectDir) {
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

func runSingleScript(ctx context.Context, script, projectDir, event string, payload map[string]any, timeout time.Duration) HookResult {
	bin, args, ok := runtimeForScript(script)
	if !ok {
		return HookResult{Plugin: filepath.Base(script), Event: event, OK: false, Error: "no runtime available"}
	}
	envJSON, _ := json.Marshal(map[string]any{
		"event":     event,
		"directory": projectDir,
		"payload":   payload,
	})
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Dir = projectDir
	cmd.Stdin = bytes.NewReader(envJSON)
	cmd.Env = append(os.Environ(), "DZ_HARNESS_EVENT="+event, "DZ_HARNESS_DIR="+projectDir)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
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
	return hr
}

// RunHook invokes discovered plugin scripts (via bun/node/sh) with a JSON stdin event payload.
func RunHook(ctx context.Context, globalConfigDir, projectDir, event string, payload map[string]any) []HookResult {
	scripts := DiscoverScripts(globalConfigDir, projectDir)
	if len(scripts) == 0 {
		return nil
	}
	results := make([]HookResult, 0, len(scripts))
	for _, script := range scripts {
		results = append(results, runSingleScript(ctx, script, projectDir, event, payload, 5*time.Second))
	}
	return results
}

// RunPromptBefore runs prompt.before hooks and applies rewrite/system/block directives.
func RunPromptBefore(ctx context.Context, globalConfigDir, projectDir, sessionID, text string) PromptDirective {
	dir := PromptDirective{Text: text}
	results := RunHook(ctx, globalConfigDir, projectDir, "prompt.before", map[string]any{
		"sessionID": sessionID,
		"text":      dir.Text,
	})
	var sysParts []string
	for _, hr := range results {
		if !hr.OK || hr.Data == nil {
			continue
		}
		if blk, ok := hr.Data["block"].(bool); ok && blk {
			dir.Block = true
			if r, ok := hr.Data["reason"].(string); ok && strings.TrimSpace(r) != "" {
				dir.Reason = strings.TrimSpace(r)
			} else {
				dir.Reason = "blocked by plugin " + hr.Plugin
			}
			return dir
		}
		if nt, ok := hr.Data["text"].(string); ok && nt != "" && nt != dir.Text {
			dir.Text = nt
			dir.Modified = true
		}
		if sys, ok := hr.Data["system"].(string); ok && strings.TrimSpace(sys) != "" {
			sysParts = append(sysParts, strings.TrimSpace(sys))
			dir.Modified = true
		}
	}
	if len(sysParts) > 0 {
		dir.System = strings.Join(sysParts, "\n\n")
	}
	return dir
}

// RunToolBefore runs tool.before hooks and applies input mutation or block/veto directives.
func RunToolBefore(ctx context.Context, globalConfigDir, projectDir, sessionID, toolName string, input map[string]any) ToolDirective {
	td := ToolDirective{Input: input}
	results := RunHook(ctx, globalConfigDir, projectDir, "tool.before", map[string]any{
		"sessionID": sessionID,
		"name":      toolName,
		"input":     td.Input,
	})
	for _, hr := range results {
		if !hr.OK || hr.Data == nil {
			continue
		}
		if blk, ok := hr.Data["block"].(bool); ok && blk {
			td.Block = true
			if r, ok := hr.Data["reason"].(string); ok && strings.TrimSpace(r) != "" {
				td.Reason = strings.TrimSpace(r)
			} else {
				td.Reason = "blocked by plugin " + hr.Plugin
			}
			return td
		}
		if ni, ok := hr.Data["input"].(map[string]any); ok {
			td.Input = ni
			td.Modified = true
		}
	}
	return td
}

// DiscoverCustomTools loads custom tools declared in *.tools.json or returned by scripts on tools.register.
func DiscoverCustomTools(ctx context.Context, globalConfigDir, projectDir string) []CustomToolSpec {
	var out []CustomToolSpec
	seen := map[string]bool{}
	for _, d := range pluginDirs(globalConfigDir, projectDir) {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".tools.json") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(d, e.Name()))
			if err != nil {
				continue
			}
			var specs []CustomToolSpec
			if json.Unmarshal(raw, &specs) == nil {
				for _, sp := range specs {
					if sp.Name == "" || seen[sp.Name] {
						continue
					}
					if sp.Script != "" && !filepath.IsAbs(sp.Script) {
						sp.Script = filepath.Join(d, sp.Script)
					}
					if sp.Schema == nil {
						sp.Schema = map[string]any{"type": "object", "properties": map[string]any{}}
					}
					seen[sp.Name] = true
					out = append(out, sp)
				}
			}
		}
	}
	scripts := DiscoverScripts(globalConfigDir, projectDir)
	for _, script := range scripts {
		hr := runSingleScript(ctx, script, projectDir, "tools.register", nil, 2*time.Second)
		if !hr.OK || hr.Data == nil {
			continue
		}
		rawList, ok := hr.Data["tools"].([]any)
		if !ok {
			continue
		}
		for _, it := range rawList {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			name, _ := m["name"].(string)
			if name == "" || seen[name] {
				continue
			}
			desc, _ := m["description"].(string)
			schema, _ := m["schema"].(map[string]any)
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			seen[name] = true
			out = append(out, CustomToolSpec{
				Name:        name,
				Description: desc,
				Schema:      schema,
				Script:      script,
			})
		}
	}
	return out
}

// ExecuteCustomTool runs a plugin-registered custom tool via its backing script.
func ExecuteCustomTool(ctx context.Context, tool CustomToolSpec, projectDir string, input map[string]any) (string, error) {
	if tool.Script == "" {
		return "", fmt.Errorf("custom tool %q has no backing script", tool.Name)
	}
	hr := runSingleScript(ctx, tool.Script, projectDir, "tool.execute", map[string]any{
		"name":  tool.Name,
		"input": input,
	}, 15*time.Second)
	if !hr.OK {
		return "", fmt.Errorf("plugin tool %s failed: %s", tool.Name, hr.Error)
	}
	if hr.Data != nil {
		if o, ok := hr.Data["output"].(string); ok {
			return o, nil
		}
		if e, ok := hr.Data["error"].(string); ok && e != "" {
			return "", fmt.Errorf("%s", e)
		}
	}
	return hr.Output, nil
}
