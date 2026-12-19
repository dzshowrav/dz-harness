package plugin

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/paths"
)

// PluginSource describes where a plugin comes from (`builtin`, `package`, `local`).
type PluginSource struct {
	Type    string `json:"type"`
	Target  string `json:"target,omitempty"`
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
}

// PluginInfo matches OpenCode's /api/plugin item.
type PluginInfo struct {
	ID     string       `json:"id,omitempty"`
	Source PluginSource `json:"source"`
}

// BuiltinIDs matches every built-in plugin reported by `opencode plugin list --builtin` in v2.6.4.
var BuiltinIDs = []string{
	"opencode.agent",
	"opencode.browser",
	"opencode.command",
	"opencode.config.agent",
	"opencode.config.command",
	"opencode.config.compaction",
	"opencode.config.compatibility",
	"opencode.config.formatter",
	"opencode.config.identity",
	"opencode.config.image",
	"opencode.config.instruction",
	"opencode.config.location-watcher",
	"opencode.config.mcp",
	"opencode.config.policy",
	"opencode.config.provider",
	"opencode.config.reference",
	"opencode.config.session-search",
	"opencode.config.shell",
	"opencode.config.skill",
	"opencode.config.snapshot",
	"opencode.config.tool-output",
	"opencode.config.websearch",
	"opencode.config.worktree",
	"opencode.fork-notice",
	"opencode.goal",
	"opencode.home-memory",
	"opencode.mcp.codemode.defaults",
	"opencode.mcp.skill",
	"opencode.models.dev",
	"opencode.plan",
	"opencode.prompt.anthropic",
	"opencode.prompt.arcee",
	"opencode.prompt.identity",
	"opencode.prompt.kimi",
	"opencode.prompt.meta",
	"opencode.prompt.openai",
	"opencode.prompt.verbosity",
	"opencode.provider.amazon.bedrock",
	"opencode.provider.azure",
	"opencode.provider.bifrost",
	"opencode.provider.cerebras",
	"opencode.provider.chatgpt",
	"opencode.provider.claude-agent",
	"opencode.provider.claude-context-caps",
	"opencode.provider.cloudflare.ai.gateway",
	"opencode.provider.cloudflare.workers.ai",
	"opencode.provider.databricks",
	"opencode.provider.digitalocean",
	"opencode.provider.discovery",
	"opencode.provider.dynamic",
	"opencode.provider.github.copilot",
	"opencode.provider.gitlab",
	"opencode.provider.google-ai-plan",
	"opencode.provider.google.vertex",
	"opencode.provider.kilo",
	"opencode.provider.kong",
	"opencode.provider.litellm",
	"opencode.provider.llmgateway",
	"opencode.provider.lmstudio",
	"opencode.provider.modal",
	"opencode.provider.neon",
	"opencode.provider.nvidia",
	"opencode.provider.ollama",
	"opencode.provider.openai",
	"opencode.provider.openai-context-caps",
	"opencode.provider.openai.persistent-reminders",
	"opencode.provider.opencode",
	"opencode.provider.openrouter",
	"opencode.provider.poe",
	"opencode.provider.portkey",
	"opencode.provider.prompt-cache-key",
	"opencode.provider.sap.ai.core",
	"opencode.provider.snowflake.cortex",
	"opencode.provider.vllm",
	"opencode.provider.xai",
	"opencode.provider.zenmux",
	"opencode.skill",
	"opencode.tool.artifact",
	"opencode.tool.automation",
	"opencode.tool.cancel",
	"opencode.tool.cd",
	"opencode.tool.classify",
	"opencode.tool.codemode-agents",
	"opencode.tool.cross-session",
	"opencode.tool.edit",
	"opencode.tool.env-secret",
	"opencode.tool.glob",
	"opencode.tool.grep",
	"opencode.tool.image-generate",
	"opencode.tool.input.repair",
	"opencode.tool.machine",
	"opencode.tool.patch",
	"opencode.tool.question",
	"opencode.tool.read",
	"opencode.tool.session-interrupt",
	"opencode.tool.session-search",
	"opencode.tool.shell",
	"opencode.tool.skill",
	"opencode.tool.subagent",
	"opencode.tool.todo",
	"opencode.tool.video-generate",
	"opencode.tool.wait",
	"opencode.tool.webfetch",
	"opencode.tool.websearch",
	"opencode.tool.write",
	"opencode.tools",
	"opencode.tools.mcp-events",
	"opencode.tools.mcp-resources",
	"opencode.vcs.git",
	"opencode.vcs.hg",
	"opencode.warming",
	"opencode.websearch.exa",
	"opencode.websearch.firecrawl",
	"opencode.websearch.parallel",
	"opencode.websearch.perplexity",
	"opencode.websearch.tavily",
	"opencode.websearch.tinyfish",
	"opencode.wellknown",
}

// ListPlugins returns built-in + configured plugins.
func ListPlugins(cfg map[string]any, directory string) []PluginInfo {
	out := make([]PluginInfo, 0, len(BuiltinIDs)+8)
	for _, id := range BuiltinIDs {
		out = append(out, PluginInfo{
			ID:     id,
			Source: PluginSource{Type: "builtin"},
		})
	}
	if list, ok := cfg["plugin"].([]any); ok {
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, PluginInfo{
					ID:     s,
					Source: PluginSource{Type: "package", Target: s},
				})
			}
		}
	}
	// Discover local plugins under .opencode/plugin/*.{js,ts}
	pluginDir := filepath.Join(directory, ".opencode", "plugin")
	if entries, err := os.ReadDir(pluginDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				out = append(out, PluginInfo{
					Source: PluginSource{Type: "local", Path: filepath.Join(pluginDir, e.Name())},
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Source.Target < out[j].Source.Target
	})
	return out
}

// AddPluginToGlobalConfig adds a package specifier to ~/.config/dz-harness/dz-harness.json.
func AddPluginToGlobalConfig(g paths.Global, spec string) error {
	p := filepath.Join(g.Config, "dz-harness.json")
	root := map[string]any{}
	if data, err := os.ReadFile(p); err == nil {
		_ = config.ParseJSONC(data, &root)
	}
	arr, _ := root["plugin"].([]any)
	for _, item := range arr {
		if s, ok := item.(string); ok && s == spec {
			return nil
		}
	}
	arr = append(arr, spec)
	root["plugin"] = arr
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(root, "", "  ")
	return os.WriteFile(p, append(b, '\n'), 0o644)
}

// RemovePluginFromGlobalConfig removes a package specifier from ~/.config/dz-harness/dz-harness.json.
func RemovePluginFromGlobalConfig(g paths.Global, spec string) (bool, error) {
	p := filepath.Join(g.Config, "dz-harness.json")
	data, err := os.ReadFile(p)
	if err != nil {
		return false, err
	}
	root := map[string]any{}
	if err := config.ParseJSONC(data, &root); err != nil {
		return false, err
	}
	arr, _ := root["plugin"].([]any)
	next := make([]any, 0, len(arr))
	removed := false
	for _, item := range arr {
		if s, ok := item.(string); ok && s == spec {
			removed = true
			continue
		}
		next = append(next, item)
	}
	if !removed {
		return false, nil
	}
	root["plugin"] = next
	b, _ := json.MarshalIndent(root, "", "  ")
	return true, os.WriteFile(p, append(b, '\n'), 0o644)
}

// PackageUpdateInfo describes an installed package plugin's update check against npm.
type PackageUpdateInfo struct {
	Target  string `json:"target"`
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Status  string `json:"status"` // "up-to-date", "outdated", "unknown"
}

// CheckPackages checks configured npm package plugins against registry.npmjs.org.
func CheckPackages(cfg map[string]any) []PackageUpdateInfo {
	rawList, _ := cfg["plugin"].([]any)
	out := []PackageUpdateInfo{}
	client := &http.Client{Timeout: 5 * time.Second}
	for _, item := range rawList {
		spec, ok := item.(string)
		if !ok || strings.HasPrefix(spec, "file://") || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") {
			continue
		}
		name := spec
		cur := "latest"
		if idx := strings.LastIndex(spec, "@"); idx > 0 {
			name = spec[:idx]
			cur = spec[idx+1:]
		}
		latest := cur
		status := "up-to-date"
		resp, err := client.Get("https://registry.npmjs.org/" + name + "/latest")
		if err == nil {
			var pkg struct {
				Version string `json:"version"`
			}
			if json.NewDecoder(resp.Body).Decode(&pkg) == nil && pkg.Version != "" {
				latest = pkg.Version
				if cur != "latest" && cur != latest {
					status = "outdated"
				}
			}
			_ = resp.Body.Close()
		} else {
			status = "unknown"
		}
		out = append(out, PackageUpdateInfo{Target: spec, Current: cur, Latest: latest, Status: status})
	}
	return out
}

// UpdatePackages checks configured package plugins and updates outdated specs in global dz-harness.json.
func UpdatePackages(g paths.Global, cfg map[string]any, target string) ([]PackageUpdateInfo, error) {
	items := CheckPackages(cfg)
	p := filepath.Join(g.Config, "dz-harness.json")
	data, err := os.ReadFile(p)
	if err != nil {
		return items, nil
	}
	root := map[string]any{}
	if err := config.ParseJSONC(data, &root); err != nil {
		return items, err
	}
	arr, _ := root["plugin"].([]any)
	changed := false
	for idx, item := range items {
		if target != "" && item.Target != target && !strings.HasPrefix(item.Target, target+"@") {
			continue
		}
		if item.Status != "outdated" || item.Latest == "" || item.Latest == "latest" {
			continue
		}
		name := item.Target
		if at := strings.LastIndex(item.Target, "@"); at > 0 {
			name = item.Target[:at]
		}
		newSpec := name + "@" + item.Latest
		for i, raw := range arr {
			if s, ok := raw.(string); ok && s == item.Target {
				arr[i] = newSpec
				changed = true
				items[idx].Status = "updated"
				items[idx].Current = item.Latest
			}
		}
	}
	if changed {
		root["plugin"] = arr
		b, _ := json.MarshalIndent(root, "", "  ")
		if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
			return items, err
		}
	}
	return items, nil
}
