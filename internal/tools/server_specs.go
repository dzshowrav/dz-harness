package tools

import "github.com/dzshowrav/dz-harness/internal/provider"

// ServerAgentSpecs returns built-in session/workspace/MCP/artifact/classification tools dispatched by the server runtime.
func ServerAgentSpecs() []provider.ToolSpec {
	return []provider.ToolSpec{
		{
			Name:        "session_search",
			Description: "Search past sessions and message transcripts by keywords, project scope, or sessionID.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":     map[string]any{"type": "string", "description": "Keywords/phrases to search; omit to list recent sessions"},
					"scope":     map[string]any{"type": "string", "description": "project (default) or all"},
					"sessionID": map[string]any{"type": "string", "description": "Optional specific session ID to search or read inside"},
					"limit":     map[string]any{"type": "integer", "description": "Max hits to return (default 20)"},
				},
			},
		},
		{
			Name:        "cross_session",
			Description: "Create, prompt, or interrupt another session.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":    map[string]any{"type": "string", "description": "create, prompt, or interrupt"},
					"sessionID": map[string]any{"type": "string"},
					"title":     map[string]any{"type": "string"},
					"directory": map[string]any{"type": "string"},
					"agent":     map[string]any{"type": "string"},
					"model":     map[string]any{"type": "string", "description": "providerID/modelID"},
					"prompt":    map[string]any{"type": "string"},
				},
				"required": []string{"action"},
			},
		},
		{
			Name:        "cd",
			Description: "Change the active working directory of the current session for subsequent file and shell operations.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Target directory (absolute, ~, or relative)"},
				},
				"required": []string{"path"},
			},
		},
		{
			Name:        "workspace",
			Description: "Manage session metadata, git worktrees, and available AI models.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":     map[string]any{"type": "string", "description": "rename_session, move_session, worktree_create, worktree_list, worktree_remove, models_list"},
					"sessionID":  map[string]any{"type": "string"},
					"title":      map[string]any{"type": "string"},
					"directory":  map[string]any{"type": "string"},
					"name":       map[string]any{"type": "string"},
					"query":      map[string]any{"type": "string"},
					"providerID": map[string]any{"type": "string"},
					"limit":      map[string]any{"type": "integer"},
				},
				"required": []string{"action"},
			},
		},
		{
			Name:        "wait",
			Description: "Wait for running background sessions/jobs to finish or timeout.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"ids":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional session/job IDs to wait for"},
					"timeoutMs": map[string]any{"type": "integer", "description": "Timeout in milliseconds (default 30000)"},
				},
			},
		},
		{
			Name:        "cancel",
			Description: "Cancel running background sessions or jobs by ID.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
				"required": []string{"ids"},
			},
		},
		{
			Name:        "env_secret",
			Description: "Check or request a sensitive environment variable from the user without exposing plaintext in chat history.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":   map[string]any{"type": "string", "description": "Uppercase POSIX env var name, e.g. GITHUB_TOKEN"},
					"reason": map[string]any{"type": "string", "description": "Why this secret is needed"},
				},
				"required": []string{"name"},
			},
		},
		{
			Name:        "mcp_resources",
			Description: "List or read resources exposed by configured MCP servers.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "list (default) or read"},
					"server": map[string]any{"type": "string"},
					"uri":    map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "artifact",
			Description: "Create, read, update, list, or delete local interactive web/HTML artifacts served by the DZ server.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{"type": "string", "description": "create, read, update, list, or delete"},
					"id":     map[string]any{"type": "string"},
					"title":  map[string]any{"type": "string"},
					"entry":  map[string]any{"type": "string", "description": "Entry file name (default index.html)"},
					"files":  map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Map of relative path -> file content"},
				},
				"required": []string{"action"},
			},
		},
		{
			Name:        "classify",
			Description: "Present structured single/multi-choice classification questions and return normalized selections.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question": map[string]any{"type": "string"},
					"options":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"multiple": map[string]any{"type": "boolean"},
				},
				"required": []string{"question", "options"},
			},
		},
		{
			Name:        "image_generate",
			Description: "Generate an image from a text prompt using the configured image generation provider.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt":     map[string]any{"type": "string"},
					"providerID": map[string]any{"type": "string"},
					"modelID":    map[string]any{"type": "string"},
					"size":       map[string]any{"type": "string", "description": "e.g. 1024x1024"},
				},
				"required": []string{"prompt"},
			},
		},
		{
			Name:        "video_generate",
			Description: "Start asynchronous video generation from a text prompt using Google Veo or compatible video provider.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"prompt":      map[string]any{"type": "string"},
					"providerID":  map[string]any{"type": "string"},
					"modelID":     map[string]any{"type": "string"},
					"aspectRatio": map[string]any{"type": "string"},
				},
				"required": []string{"prompt"},
			},
		},
		{
			Name:        "automation",
			Description: "Create, list, update, pause, resume, run, or delete scheduled background automations (cron or interval).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action":     map[string]any{"type": "string", "description": "create, list, update, pause, resume, run, or delete"},
					"id":         map[string]any{"type": "string"},
					"name":       map[string]any{"type": "string"},
					"trigger":    map[string]any{"type": "string", "description": "5-field cron (e.g. '*/10 * * * *') or duration (e.g. '5m', '@hourly')"},
					"tz":         map[string]any{"type": "string"},
					"taskAction": map[string]any{"type": "string", "description": "Prompt text or 'shell:<command>' to run"},
				},
				"required": []string{"action"},
			},
		},
		{
			Name:        "codemode",
			Description: "Execute an async JavaScript snippet in an isolated Bun/Node sandbox with `tools.<name>(args)` bindings for chaining multiple read/grep/memory/file operations in one turn.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code":      map[string]any{"type": "string", "description": "Async JS body; can call `await tools.read({filePath:...})` and `return value`"},
					"timeoutMs": map[string]any{"type": "integer", "description": "Execution timeout in milliseconds (default 15000)"},
				},
				"required": []string{"code"},
			},
		},
	}
}
