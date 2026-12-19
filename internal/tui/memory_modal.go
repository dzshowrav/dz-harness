package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/dzshowrav/dz-harness/internal/db"
)

type memoryLoadedMsg struct {
	Items []db.MemoryEntry
	Stats db.MemoryStatsInfo
	Err   string
}

type memoryLinksMsg struct {
	Entry db.MemoryEntry
	Links []db.MemoryLink
}

func (m *tuiModel) loadMemoryCmd() tea.Cmd {
	ep := m.opts.Endpoint
	dir := m.dir
	scope := m.memScope
	if scope == "" {
		scope = "all"
	}
	query := strings.TrimSpace(m.memQuery)
	return func() tea.Msg {
		if ep.URL == "" {
			return memoryLoadedMsg{Err: "Backend server not connected"}
		}
		var out memoryLoadedMsg
		if query != "" {
			resp, err := ep.PostJSON("/api/memory/query?directory="+url.QueryEscape(dir), map[string]any{
				"query": query,
				"scope": scope,
				"k":     40,
			})
			if err != nil {
				return memoryLoadedMsg{Err: err.Error()}
			}
			var qres struct {
				Results []db.MemoryEntry `json:"results"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&qres)
			_ = resp.Body.Close()
			out.Items = qres.Results
		} else {
			resp, err := ep.Do(http.MethodGet, "/api/memory?scope="+url.QueryEscape(scope)+"&limit=50&directory="+url.QueryEscape(dir), nil, nil)
			if err != nil {
				return memoryLoadedMsg{Err: err.Error()}
			}
			var lres struct {
				Memories []db.MemoryEntry `json:"memories"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&lres)
			_ = resp.Body.Close()
			out.Items = lres.Memories
		}
		if sresp, err := ep.Do(http.MethodGet, "/api/memory/stats?directory="+url.QueryEscape(dir), nil, nil); err == nil {
			_ = json.NewDecoder(sresp.Body).Decode(&out.Stats)
			_ = sresp.Body.Close()
		}
		return out
	}
}

func (m *tuiModel) storeMemoryCmd(content, scope string, tags []string) tea.Cmd {
	ep := m.opts.Endpoint
	dir := m.dir
	return func() tea.Msg {
		if ep.URL == "" {
			return actionResultMsg{Err: "Backend server not connected"}
		}
		resp, err := ep.PostJSON("/api/memory?directory="+url.QueryEscape(dir), map[string]any{
			"content": content,
			"scope":   scope,
			"tags":    tags,
		})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Saved memory (" + scope + ")"}
	}
}

func (m *tuiModel) deleteMemoryCmd(id string) tea.Cmd {
	ep := m.opts.Endpoint
	return func() tea.Msg {
		if ep.URL == "" || id == "" {
			return nil
		}
		resp, err := ep.Do(http.MethodDelete, "/api/memory/"+url.PathEscape(id), nil, nil)
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Deleted memory"}
	}
}

func (m *tuiModel) cleanupMemoryCmd() tea.Cmd {
	ep := m.opts.Endpoint
	dir := m.dir
	return func() tea.Msg {
		if ep.URL == "" {
			return nil
		}
		resp, err := ep.PostJSON("/api/memory/cleanup?directory="+url.QueryEscape(dir), map[string]any{})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		var res struct {
			Removed int `json:"removed"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		_ = resp.Body.Close()
		return actionResultMsg{Toast: fmt.Sprintf("Memory cleanup removed %d duplicate(s)", res.Removed)}
	}
}

func (m *tuiModel) loadMemoryLinksCmd(entry db.MemoryEntry) tea.Cmd {
	ep := m.opts.Endpoint
	return func() tea.Msg {
		if ep.URL == "" {
			return memoryLinksMsg{Entry: entry}
		}
		var res struct {
			Links []db.MemoryLink `json:"links"`
		}
		if resp, err := ep.Do(http.MethodGet, "/api/memory/"+url.PathEscape(entry.ID)+"/links", nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
		}
		return memoryLinksMsg{Entry: entry, Links: res.Links}
	}
}

func (m *tuiModel) renderMemoryModal() string {
	modalW := minInt(94, maxInt(40, m.width-4))
	innerW := modalW - 6

	scope := m.memScope
	if scope == "" {
		scope = "all"
	}
	pill := func(name string) string {
		if name == scope {
			return lipgloss.NewStyle().Background(m.pal.Primary).Foreground(m.pal.Bg).Bold(true).Padding(0, 1).Render(strings.ToUpper(name))
		}
		return lipgloss.NewStyle().Background(m.pal.BgElement).Foreground(m.pal.TextMuted).Padding(0, 1).Render(strings.ToUpper(name))
	}
	hdr := lipgloss.NewStyle().Bold(true).Foreground(m.pal.Primary).Render("AgentMemory (Built-in Permanent)") +
		"   " + lipgloss.NewStyle().Foreground(m.pal.Success).Render("● connected")
	statsLine := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(
		fmt.Sprintf("%d total  •  %d project  •  %d global  •  %d links  •  auto-recall: %v",
			m.memStats.Total, m.memStats.Project, m.memStats.Global, m.memStats.Links, m.autoMemory),
	)
	scopeBar := pill("all") + " " + pill("project") + " " + pill("global")

	var lines []string
	lines = append(lines, hdr, statsLine, "", scopeBar)

	if m.memInputMode != "" {
		label := "Search memories (Enter apply, Esc cancel):"
		if m.memInputMode == "add" {
			targetScope := scope
			if targetScope == "all" {
				targetScope = "project"
			}
			label = fmt.Sprintf("Add %s memory (Enter save, Esc cancel):", targetScope)
		}
		lines = append(lines, "", lipgloss.NewStyle().Foreground(m.pal.Secondary).Bold(true).Render(label), m.memInput.View())
	} else if m.memQuery != "" {
		lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("Filter: "+m.memQuery))
	}

	lines = append(lines, "")
	if len(m.memItems) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("  No memories stored yet. Press 'a' to add one or ask the AI to remember!"))
	} else {
		maxShow := maxInt(5, minInt(10, m.height-14))
		start := 0
		if m.overlayIndex >= maxShow {
			start = m.overlayIndex - maxShow + 1
		}
		end := minInt(len(m.memItems), start+maxShow)
		for i := start; i < end; i++ {
			e := m.memItems[i]
			tagStr := ""
			if len(e.Tags) > 0 {
				tagStr = " [" + strings.Join(e.Tags, ",") + "]"
			}
			scTag := "proj"
			if e.Scope == "global" {
				scTag = "glob"
			}
			linkStr := ""
			if e.LinkCount > 0 {
				linkStr = fmt.Sprintf(" ⇄%d", e.LinkCount)
			}
			row := fmt.Sprintf("[%s]%s%s  %s", scTag, tagStr, linkStr, strings.ReplaceAll(e.Content, "\n", " "))
			row = truncateStr(row, innerW-4)
			if i == m.overlayIndex {
				lines = append(lines, lipgloss.NewStyle().Background(m.pal.BgElement).Foreground(m.pal.Primary).Bold(true).Width(innerW).Render("▸ "+row))
			} else {
				lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.Text).Render("  "+row))
			}
		}
		if len(m.memItems) > maxShow {
			lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(fmt.Sprintf("  (%d/%d)", m.overlayIndex+1, len(m.memItems))))
		}
	}

	lines = append(lines, "")
	lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("a add · / search · Tab scope · Enter view/links · d del · c cleanup · r refresh · Esc close"))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Primary).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(modalW).
		Render(strings.Join(lines, "\n"))
}

func (m *tuiModel) handleMemoryKey(msg tea.KeyMsg, cmds *[]tea.Cmd) tea.Cmd {
	if m.memInputMode != "" {
		switch msg.String() {
		case "esc":
			m.memInputMode = ""
			return nil
		case "enter":
			val := strings.TrimSpace(m.memInput.Value())
			mode := m.memInputMode
			m.memInputMode = ""
			m.memInput.SetValue("")
			if mode == "add" {
				if val != "" {
					sc := m.memScope
					if sc == "" || sc == "all" {
						sc = "project"
					}
					*cmds = append(*cmds, m.storeMemoryCmd(val, sc, nil), m.loadMemoryCmd())
				}
			} else {
				m.memQuery = val
				m.overlayIndex = 0
				*cmds = append(*cmds, m.loadMemoryCmd())
			}
			return nil
		}
		var cmd tea.Cmd
		m.memInput, cmd = m.memInput.Update(msg)
		return cmd
	}

	switch msg.String() {
	case "esc", "q":
		m.overlay = overlayNone
		m.input.Focus()
	case "up", "k":
		if m.overlayIndex > 0 {
			m.overlayIndex--
		}
	case "down", "j":
		if m.overlayIndex < len(m.memItems)-1 {
			m.overlayIndex++
		}
	case "tab":
		switch m.memScope {
		case "all", "":
			m.memScope = "project"
		case "project":
			m.memScope = "global"
		default:
			m.memScope = "all"
		}
		m.overlayIndex = 0
		*cmds = append(*cmds, m.loadMemoryCmd())
	case "a":
		m.memInputMode = "add"
		m.memInput.Placeholder = "Type memory to save permanently..."
		m.memInput.SetValue("")
		m.memInput.Focus()
		return nil
	case "/":
		m.memInputMode = "search"
		m.memInput.Placeholder = "Search memories (BM25)..."
		m.memInput.SetValue(m.memQuery)
		m.memInput.Focus()
		return nil
	case "d":
		if len(m.memItems) > 0 && m.overlayIndex < len(m.memItems) {
			id := m.memItems[m.overlayIndex].ID
			m.memItems = append(m.memItems[:m.overlayIndex], m.memItems[m.overlayIndex+1:]...)
			if m.overlayIndex >= len(m.memItems) && m.overlayIndex > 0 {
				m.overlayIndex--
			}
			*cmds = append(*cmds, m.deleteMemoryCmd(id), m.loadMemoryCmd())
		}
	case "c":
		*cmds = append(*cmds, m.cleanupMemoryCmd(), m.loadMemoryCmd())
	case "r":
		*cmds = append(*cmds, m.loadMemoryCmd(), m.setToast("Refreshed memories"))
	case "enter":
		if len(m.memItems) > 0 && m.overlayIndex < len(m.memItems) {
			*cmds = append(*cmds, m.loadMemoryLinksCmd(m.memItems[m.overlayIndex]))
		}
	}
	return nil
}
