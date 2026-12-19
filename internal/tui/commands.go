package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type acMode int

const (
	acNone acMode = iota
	acSlash
	acMention
)

type slashCmd struct {
	Name        string
	Aliases     []string
	Title       string
	Description string
	Category    string
	Keybind     string
	HasArgs     bool
	Custom      bool
}

type commandItem struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Template    string `json:"template"`
}

type skillItem struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Location    string `json:"location"`
}

type mcpStatusEntry struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Status struct {
		Status string `json:"status"`
		Error  string `json:"error,omitempty"`
	} `json:"status"`
}

type worktreeEntry struct {
	ProjectID string `json:"projectID"`
	Directory string `json:"directory"`
	Strategy  string `json:"strategy,omitempty"`
}

type integrationConn struct {
	Type   string `json:"type"`
	Name   string `json:"name,omitempty"`
	ID     string `json:"id,omitempty"`
	Label  string `json:"label,omitempty"`
	Active bool   `json:"active,omitempty"`
}

type integrationEntry struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Category    string            `json:"category,omitempty"`
	Env         []string          `json:"env,omitempty"`
	BaseURL     string            `json:"baseURL,omitempty"`
	Custom      bool              `json:"custom,omitempty"`
	Connections []integrationConn `json:"connections,omitempty"`
}

type acItem struct {
	Display     string
	Description string
	Hint        string
	Value       string
	HasArgs     bool
	Custom      bool
}

var builtinSlashCommands = []slashCmd{
	{Name: "new", Title: "New session", Description: "Start a new conversation session", Category: "Session", Keybind: "Ctrl+N"},
	{Name: "sessions", Aliases: []string{"resume", "continue"}, Title: "Switch session", Description: "Browse and switch between sessions", Category: "Session", Keybind: "Ctrl+S"},
	{Name: "models", Title: "Switch model", Description: "Select AI provider and model", Category: "Agent", Keybind: "Ctrl+M"},
	{Name: "agents", Title: "Switch agent", Description: "Select active agent (build/plan/explore)", Category: "Agent", Keybind: "Tab"},
	{Name: "themes", Aliases: []string{"theme"}, Title: "Switch theme", Description: "Preview and switch among 34 UI themes", Category: "System", Keybind: "Ctrl+T"},
	{Name: "settings", Title: "Open settings", Description: "Configure appearance, session & behavior", Category: "System"},
	{Name: "connect", Aliases: []string{"login", "auth", "provider"}, Title: "Connect integration", Description: "Add API key, Ollama, or custom provider", Category: "Integration"},
	{Name: "mcps", Title: "MCP servers", Description: "Inspect Model Context Protocol servers", Category: "Agent"},
	{Name: "skills", Title: "Skills", Description: "Browse and run SKILL.md instructions", Category: "Prompt"},
	{Name: "worktrees", Title: "Manage workspaces", Description: "Create and list git worktrees", Category: "Session"},
	{Name: "cd", Title: "Change directory", Description: "Change active working directory", Category: "Session", HasArgs: true},
	{Name: "rename", Title: "Rename session", Description: "Rename current session title", Category: "Session", HasArgs: true},
	{Name: "fork", Title: "Fork session", Description: "Branch current conversation into a new fork", Category: "Session"},
	{Name: "compact", Title: "Compact session", Description: "Summarize & compact session context", Category: "Session"},
	{Name: "undo", Title: "Undo previous message", Description: "Revert the last user/assistant turn", Category: "Session"},
	{Name: "redo", Title: "Redo", Description: "Restore the reverted turn", Category: "Session"},
	{Name: "diff", Title: "View git diff", Description: "Show unified or split git diff viewer", Category: "Session"},
	{Name: "tools", Title: "Toggle tool output", Description: "Expand or collapse tool card details", Category: "Session", Keybind: "Ctrl+O"},
	{Name: "steps", Aliases: []string{"todos", "checklist"}, Title: "Toggle step checklist", Description: "Show/hide pinned live step checklist tray", Category: "Session", Keybind: "Alt+S"},
	{Name: "attach", Title: "Attach file or image", Description: "Attach local file/image to next prompt", Category: "Prompt", HasArgs: true},
	{Name: "preview", Aliases: []string{"media", "img"}, Title: "Preview image", Description: "Open zoomable image/media preview viewer", Category: "Prompt", HasArgs: true},
	{Name: "stash", Title: "Prompt stash", Description: "Save or restore prompt drafts", Category: "Prompt"},
	{Name: "free", Title: "Free models", Description: "Pick zero-cost / :free models", Category: "Agent"},
	{Name: "experiments", Title: "Experiments", Description: "Toggle experimental runtime feature flags", Category: "System"},
	{Name: "devtools", Title: "DevTools bar", Description: "Toggle runtime memory/goroutine status bar", Category: "System"},
	{Name: "subagents", Title: "Subagent sessions", Description: "Inspect child/subagent sessions live", Category: "Agent"},
	{Name: "terminal", Aliases: []string{"pty", "term", "console"}, Title: "Interactive terminal", Description: "Open raw /dev/ptmx interactive shell modal", Category: "System", Keybind: "Alt+X"},
	{Name: "lsp", Title: "LSP status", Description: "Inspect warm LSP servers & diagnostics", Category: "Agent"},
	{Name: "memory", Aliases: []string{"mem", "memories"}, Title: "AgentMemory", Description: "Browse, search & manage built-in persistent memories", Category: "Agent"},
	{Name: "thoughts", Aliases: []string{"seq", "sequential"}, Title: "Sequential thinking", Description: "Inspect built-in sequentialthinking chain & branches", Category: "Agent"},
	{Name: "browser", Aliases: []string{"pw", "playwright"}, Title: "Browser (Playwright)", Description: "Inspect built-in Chromium CDP browser & open tabs", Category: "Agent"},
	{Name: "keybinds", Title: "Keybindings", Description: "Remap TUI keyboard shortcuts", Category: "System"},
	{Name: "mouse", Title: "Toggle mouse capture", Description: "Switch cell mouse vs native drag copy", Category: "System", Keybind: "Ctrl+L"},
	{Name: "timeline", Title: "Jump to message", Description: "Jump to any turn in this session", Category: "Session"},
	{Name: "find", Title: "Find in session", Description: "Search messages in current transcript", Category: "Session"},
	{Name: "copy", Title: "Copy response", Description: "Copy last assistant response to clipboard", Category: "Session"},
	{Name: "export", Title: "Export session", Description: "Export session transcript to JSON file", Category: "Session"},
	{Name: "variants", Aliases: []string{"thinking", "effort"}, Title: "Thinking level", Description: "Pick reasoning effort (off/low/medium/high/xhigh/max)", Category: "Agent", Keybind: "Alt+T"},
	{Name: "sidebar", Title: "Toggle sidebar", Description: "Show or hide right info sidebar", Category: "Session", Keybind: "Ctrl+B"},
	{Name: "usage", Title: "View usage", Description: "Inspect token usage and cost breakdown", Category: "Agent"},
	{Name: "status", Title: "View status", Description: "Inspect server, model, auth & MCP status", Category: "System"},
	{Name: "debug", Title: "View debug info", Description: "Show environment paths and runtime info", Category: "System"},
	{Name: "reload", Title: "Reload config", Description: "Reload server configuration & agents", Category: "System"},
	{Name: "pair", Aliases: []string{"web"}, Title: "Pair device", Description: "Generate one-time browser pairing URL", Category: "System"},
	{Name: "clear", Title: "Clear view", Description: "Clear screen transcript or start fresh", Category: "Session"},
	{Name: "help", Title: "Help", Description: "Show keybinds and all slash commands", Category: "System", Keybind: "?"},
	{Name: "exit", Aliases: []string{"quit", "q"}, Title: "Exit", Description: "Quit DZ HARNESS", Category: "System", Keybind: "Ctrl+C"},
}

func allSlashCommands(custom []commandItem) []slashCmd {
	out := make([]slashCmd, 0, len(builtinSlashCommands)+len(custom))
	out = append(out, builtinSlashCommands...)
	seen := map[string]bool{}
	for _, b := range builtinSlashCommands {
		seen[b.Name] = true
	}
	for _, c := range custom {
		if c.Name == "" || seen[c.Name] {
			continue
		}
		desc := c.Description
		if desc == "" {
			desc = "Custom workspace command"
		}
		out = append(out, slashCmd{
			Name:        c.Name,
			Title:       c.Name,
			Description: desc,
			Category:    "Custom",
			Custom:      true,
		})
	}
	return out
}

func filterSlashCommands(query string, custom []commandItem) []acItem {
	q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(query, "/")))
	all := allSlashCommands(custom)
	var prefixHits, fuzzyHits []acItem
	for _, c := range all {
		matchedName := ""
		score := 0
		if q == "" {
			score = 1
		} else if strings.HasPrefix(c.Name, q) {
			score = 3
		} else {
			for _, al := range c.Aliases {
				if strings.HasPrefix(al, q) {
					score = 3
					matchedName = al
					break
				}
			}
		}
		if score == 0 && q != "" {
			hay := strings.ToLower(c.Name + " " + strings.Join(c.Aliases, " ") + " " + c.Title + " " + c.Description)
			if strings.Contains(hay, q) {
				score = 1
			}
		}
		if score == 0 {
			continue
		}
		disp := "/" + c.Name
		if matchedName != "" && matchedName != c.Name {
			disp = "/" + matchedName
		}
		hint := c.Keybind
		if c.Custom {
			hint = "custom"
		} else if c.HasArgs && hint == "" {
			hint = "<arg>"
		}
		it := acItem{
			Display:     disp,
			Description: c.Description,
			Hint:        hint,
			Value:       c.Name,
			HasArgs:     c.HasArgs,
			Custom:      c.Custom,
		}
		if score >= 3 {
			prefixHits = append(prefixHits, it)
		} else {
			fuzzyHits = append(fuzzyHits, it)
		}
	}
	res := append(prefixHits, fuzzyHits...)
	return res
}

func findSlashCommand(name string, custom []commandItem) *slashCmd {
	target := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "/"))
	for _, c := range allSlashCommands(custom) {
		if c.Name == target {
			cc := c
			return &cc
		}
		for _, al := range c.Aliases {
			if al == target {
				cc := c
				return &cc
			}
		}
	}
	return nil
}

func filterMentionItems(query string, files []string, agents []string, skills []skillItem) []acItem {
	q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(query, "@")))
	var out []acItem
	for _, ag := range agents {
		if q == "" || strings.Contains(strings.ToLower(ag), q) {
			out = append(out, acItem{Display: "@" + ag, Description: "agent", Hint: "agent", Value: ag})
		}
	}
	for _, sk := range skills {
		if q == "" || strings.Contains(strings.ToLower(sk.Name+" "+sk.Description), q) {
			out = append(out, acItem{Display: "@" + sk.Name, Description: sk.Description, Hint: "skill", Value: sk.Name})
		}
	}
	for _, f := range files {
		if q == "" || strings.Contains(strings.ToLower(f), q) {
			out = append(out, acItem{Display: "@" + f, Description: "file", Hint: "file", Value: f})
		}
		if len(out) >= 50 {
			break
		}
	}
	if len(out) > 50 {
		out = out[:50]
	}
	return out
}

const acMaxVisibleRows = 8

func renderAutocompletePopup(w, maxH int, pal Palette, mode acMode, items []acItem, selected int) string {
	if w < 28 {
		w = 28
	}
	// Outer border adds 2 cols; each row's Padding(0, 1) adds 2 cols inside innerW.
	innerW := w - 2
	rowW := innerW - 2
	if rowW < 20 {
		rowW = 20
	}
	maxShow := minInt(acMaxVisibleRows, maxInt(1, maxH-4))
	if len(items) == 0 {
		emptyMsg := "No matching commands"
		if mode == acMention {
			emptyMsg = "No matching files, agents, or skills"
		}
		body := lipgloss.NewStyle().Foreground(pal.TextMuted).Padding(0, 1).Render(emptyMsg)
		return lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(pal.Border).
			Background(pal.BgPanel).
			Width(innerW).
			Render(body)
	}
	if selected < 0 {
		selected = 0
	}
	if selected >= len(items) {
		selected = len(items) - 1
	}
	start := 0
	if selected >= maxShow {
		start = selected - maxShow + 1
	}
	end := minInt(len(items), start+maxShow)
	if end-start < maxShow && start > 0 {
		start = maxInt(0, end-maxShow)
	}

	nameColW := 13
	if rowW < 42 {
		nameColW = 11
	}

	var rows []string
	for i := start; i < end; i++ {
		it := items[i]
		nameTxt := truncateStr(it.Display, nameColW)
		paddedName := nameTxt + strings.Repeat(" ", maxInt(1, nameColW-lipgloss.Width(nameTxt)+1))
		hintTxt := it.Hint
		hintW := 0
		if hintTxt != "" {
			if rowW < 36 {
				hintTxt = ""
			} else {
				hintW = lipgloss.Width(hintTxt) + 1
			}
		}
		descAvail := rowW - lipgloss.Width(paddedName) - hintW
		descTxt := ""
		if descAvail > 4 {
			descTxt = truncateStr(it.Description, descAvail)
		}
		gap := rowW - lipgloss.Width(paddedName) - lipgloss.Width(descTxt) - lipgloss.Width(hintTxt)
		if gap < 0 {
			gap = 0
		}
		rowContent := paddedName + descTxt + strings.Repeat(" ", gap) + hintTxt

		if i == selected {
			rows = append(rows, lipgloss.NewStyle().
				Background(pal.Primary).
				Foreground(pal.Bg).
				Bold(true).
				Width(innerW).
				Padding(0, 1).
				Render(rowContent))
		} else {
			line := lipgloss.NewStyle().Foreground(pal.Primary).Bold(true).Render(paddedName) +
				lipgloss.NewStyle().Foreground(pal.TextMuted).Render(descTxt+strings.Repeat(" ", gap))
			if hintTxt != "" {
				line += lipgloss.NewStyle().Foreground(pal.Secondary).Render(hintTxt)
			}
			rows = append(rows, lipgloss.NewStyle().
				Background(pal.BgPanel).
				Width(innerW).
				Padding(0, 1).
				Render(line))
		}
	}

	baseTitle := "Slash Commands"
	if mode == acMention {
		baseTitle = "Mentions (@file / @agent / @skill)"
	}
	var hdrText string
	if len(items) > maxShow {
		arrows := ""
		if start > 0 {
			arrows += "▲"
		}
		if end < len(items) {
			arrows += "▼"
		}
		hdrText = fmt.Sprintf("%s (%d–%d of %d) %s", baseTitle, start+1, end, len(items), arrows)
	} else {
		hdrText = fmt.Sprintf("%s (%d)", baseTitle, len(items))
	}
	footerText := fmt.Sprintf("%d/%d  •  ↑↓/PgUp/PgDn scroll  •  Tab complete  •  Enter run  •  Esc close", selected+1, len(items))
	header := lipgloss.NewStyle().Foreground(pal.TextMuted).Width(innerW).Padding(0, 1).Render(truncateStr(hdrText, rowW))
	footer := lipgloss.NewStyle().Foreground(pal.TextMuted).Width(innerW).Padding(0, 1).Render(truncateStr(footerText, rowW))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(pal.BorderActive).
		Background(pal.BgPanel).
		Width(innerW).
		Render(header + "\n" + strings.Join(rows, "\n") + "\n" + footer)
}

func renderInfoModal(title, body, footer string, totalW int, pal Palette) string {
	modalW := minInt(68, maxInt(34, totalW-4))
	tView := lipgloss.NewStyle().Foreground(pal.Primary).Bold(true).Render(title)
	bView := lipgloss.NewStyle().Foreground(pal.Text).Render(body)
	fView := lipgloss.NewStyle().Foreground(pal.TextMuted).Render(footer)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(pal.Primary).
		Background(pal.BgPanel).
		Padding(0, 2).
		Width(modalW).
		Render(tView + "\n\n" + bView + "\n\n" + fView)
}
