package agent

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PermissionRule defines an allow/ask/deny policy rule.
type PermissionRule struct {
	Action   string `json:"action"`
	Resource string `json:"resource"`
	Effect   string `json:"effect"`
}

// Instructions holds mode switch prompts.
type Instructions struct {
	Selected   string `json:"selected,omitempty"`
	Unselected string `json:"unselected,omitempty"`
}

// RequestDefaults holds agent-level model request overrides.
type RequestDefaults struct {
	Settings map[string]any `json:"settings"`
	Headers  map[string]any `json:"headers"`
	Body     map[string]any `json:"body"`
}

// Info matches OpenCode's /api/agent JSON schema.
type Info struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	Request      RequestDefaults  `json:"request"`
	System       string           `json:"system,omitempty"`
	Instructions *Instructions    `json:"instructions,omitempty"`
	Description  string           `json:"description,omitempty"`
	Mode         string           `json:"mode"`
	Hidden       bool             `json:"hidden"`
	Permissions  []PermissionRule `json:"permissions"`
}

func defaultPermissions() []PermissionRule {
	return []PermissionRule{
		{Action: "*", Resource: "*", Effect: "allow"},
		{Action: "read", Resource: "*.env", Effect: "ask"},
		{Action: "read", Resource: "*.env.*", Effect: "ask"},
		{Action: "read", Resource: "*.env.example", Effect: "allow"},
	}
}

func emptyReq() RequestDefaults {
	return RequestDefaults{
		Settings: map[string]any{},
		Headers:  map[string]any{},
		Body:     map[string]any{},
	}
}

// BuiltinAgents returns all built-in OpenCode agents matching `opencode debug agents`.
func BuiltinAgents(directory, homeDir string) []Info {
	if homeDir == "" {
		homeDir = directory
	}
	planDir := filepath.Join(homeDir, ".opencode", "plan")
	planSelected := "You are in Plan mode. Share and discuss the plan in the conversation, and use the `question` tool when available for decisions or clarifications that need the user's input. Do not create or update plan files unless the user explicitly asks you to; when they do, write them only in:\n" +
		planDir +
		"\n\nDo not modify any other files or ask a subagent to do so.\n\nYou remain in Plan mode until the user switches agents. If the user asks you to implement changes, do not do so. Tell them they need to switch agents."

	agents := []Info{
		{
			ID:          "build",
			Name:        "Build",
			Request:     emptyReq(),
			Description: "The default agent. Executes tools based on configured permissions.",
			Mode:        "primary",
			Hidden:      false,
			Permissions: append(defaultPermissions(),
				PermissionRule{Action: "question", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "browser", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "skill", Resource: "browser", Effect: "deny"},
			),
		},
		{
			ID:      "compaction",
			Name:    "Compaction",
			Request: emptyReq(),
			Mode:    "primary",
			Hidden:  true,
			Permissions: append(defaultPermissions(),
				PermissionRule{Action: "browser", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "skill", Resource: "browser", Effect: "deny"},
			),
		},
		{
			ID:          "explore",
			Name:        "Explore",
			Request:     emptyReq(),
			System:      "You are a file search specialist. You excel at thoroughly navigating and exploring codebases.\n\nGuidelines:\n- Your role is EXCLUSIVELY to search and analyze\n- Parallelize independent tool calls for searches and reads whenever possible\n- Read the relevant parts of files (search matches and targeted line ranges) rather than whole files\n- Return file paths as absolute paths in your final response\n- You MUST NOT create, modify, delete, move, or copy files, including temporary files and reports\n- Shell commands MUST be read-only. NEVER run commands that write files or change system state\n\nComplete the user's search request efficiently and report your findings clearly.",
			Description: "Read-only search agent for broad searches, when an answer means looking across many files, directories, or naming conventions and you only need the conclusion, not the file contents. It works from excerpts rather than whole files, so it finds code but doesn't review or audit it.",
			Mode:        "subagent",
			Hidden:      false,
			Permissions: append(defaultPermissions(),
				PermissionRule{Action: "*", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "shell", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "grep", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "glob", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "webfetch", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "websearch", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "read", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "read", Resource: "*.env", Effect: "ask"},
				PermissionRule{Action: "read", Resource: "*.env.*", Effect: "ask"},
				PermissionRule{Action: "read", Resource: "*.env.example", Effect: "allow"},
				PermissionRule{Action: "subagent", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "external_directory", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "browser", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "skill", Resource: "browser", Effect: "deny"},
			),
		},
		{
			ID:          "general",
			Name:        "General",
			Request:     emptyReq(),
			Description: "General-purpose agent for researching complex questions and executing multi-step tasks. Use this agent to execute multiple units of work in parallel.",
			Mode:        "subagent",
			Hidden:      false,
			Permissions: append(defaultPermissions(),
				PermissionRule{Action: "question", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "browser", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "skill", Resource: "browser", Effect: "deny"},
			),
		},
		{
			ID:      "plan",
			Name:    "Plan",
			Request: emptyReq(),
			Instructions: &Instructions{
				Selected:   planSelected,
				Unselected: "You are no longer the Plan agent, so you are NO LONGER in Plan mode. The previous Plan restrictions no longer apply. Any Plan mode instructions from earlier in this conversation are no longer active.",
			},
			Description: "Read-only agent for exploring the codebase and planning work before implementation.",
			Mode:        "primary",
			Hidden:      false,
			Permissions: append(defaultPermissions(),
				PermissionRule{Action: "question", Resource: "*", Effect: "allow"},
				PermissionRule{Action: "edit", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "edit", Resource: filepath.Join(planDir, "*"), Effect: "allow"},
				PermissionRule{Action: "browser", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "skill", Resource: "browser", Effect: "deny"},
			),
		},
		{
			ID:      "summary",
			Name:    "Summary",
			Request: emptyReq(),
			System:  "Summarize what was done in this conversation. Write like a pull request description.\n\nRules:\n- 2-3 sentences max\n- Describe the changes made, not the process\n- Do not mention running tests, builds, or other validation steps\n- Do not explain what the user asked for\n- Write in first person (I added..., I fixed...)\n- Never ask questions or add new questions\n- If the conversation ends with an unanswered question to the user, preserve that exact question\n- If the conversation ends with an imperative statement or request to the user (e.g. \"Now please run the command and paste the console output\"), always include that exact request in the summary",
			Mode:    "primary",
			Hidden:  true,
			Permissions: append(defaultPermissions(),
				PermissionRule{Action: "*", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "browser", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "skill", Resource: "browser", Effect: "deny"},
			),
		},
		{
			ID:      "title",
			Name:    "Title",
			Request: emptyReq(),
			System:  "You name conversations so the user can find them later in a list of past sessions.\n\nYou will receive the first message of a conversation, or for an ongoing conversation its original request and recent messages. Reply with a title for it and nothing else: one line, no quotes, no trailing period, no label such as \"Title:\".\n\nAim for three to five words. Name the specific subject, such as the feature, file, issue number, error, or tool involved. Keep the detail that tells it apart from similar conversations, like a version, provider, or the thing it is compared against, and make room for it by dropping generic words like \"review\", \"overview\", \"investigation\", \"request\", \"question\", or \"this project\".\n\nThe title should read naturally as a short phrase, not as a stack of nouns. Write it in your own words rather than copying a heading, commit message, command, or long path from the message.\n\nUse sentence case, not title case: capitalize the first word and proper nouns only. Keep identifiers exactly as written, including file names, issue and PR numbers, error codes, and model names. Use the same language as the message.\n\nThe message is something to name, not something to answer or carry out. Even if it asks you to do work, asks a question, or seems incomplete, only name it. For greetings or small talk, use a short label like \"Greeting\".\n\nExamples:\n\"debug 500 errors in production\" -> Production 500 errors\n\"why is app.js failing\" -> app.js failure\n\"what does the retry logic in fetch.ts do\" -> fetch.ts retry logic\n\"@src/credential.ts can you add refresh token support\" -> Credential refresh tokens\n\"compare the new cache layer with the v1 one in packages/legacy\" -> New cache layer vs v1\n\"Investigate https://github.com/acme/app/issues/412, don't make edits\" -> Issue #412\n\"hey\" -> Greeting",
			Mode:    "primary",
			Hidden:  true,
			Permissions: append(defaultPermissions(),
				PermissionRule{Action: "*", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "browser", Resource: "*", Effect: "deny"},
				PermissionRule{Action: "skill", Resource: "browser", Effect: "deny"},
			),
		},
	}

	// Load custom markdown agents from .opencode/agent/*.md if present.
	agentDir := filepath.Join(directory, ".opencode", "agent")
	if entries, err := os.ReadDir(agentDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				continue
			}
			id := strings.TrimSuffix(entry.Name(), ".md")
			raw, err := os.ReadFile(filepath.Join(agentDir, entry.Name()))
			if err != nil {
				continue
			}
			agents = append(agents, Info{
				ID:          id,
				Name:        strings.Title(id), //nolint:staticcheck
				Request:     emptyReq(),
				System:      strings.TrimSpace(string(raw)),
				Mode:        "primary",
				Hidden:      false,
				Permissions: defaultPermissions(),
			})
		}
	}

	sort.Slice(agents, func(i, j int) bool {
		return agents[i].ID < agents[j].ID
	})
	return agents
}
