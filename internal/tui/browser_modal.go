package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/dzshowrav/dz-harness/internal/browser"
)

type browserStatusMsg struct {
	Status browser.StatusInfo
	Toast  string
	Err    string
}

func (m *tuiModel) loadBrowserStatusCmd() tea.Cmd {
	ep := m.opts.Endpoint
	dir := m.dir
	return func() tea.Msg {
		if ep.URL == "" {
			p, ok := browser.FindChromium()
			return browserStatusMsg{Status: browser.StatusInfo{Available: ok, ChromiumPath: p}}
		}
		resp, err := ep.Do(http.MethodGet, "/api/browser?directory="+url.QueryEscape(dir), nil, nil)
		if err != nil {
			return browserStatusMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var st browser.StatusInfo
		if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
			return browserStatusMsg{Err: err.Error()}
		}
		return browserStatusMsg{Status: st}
	}
}

func (m *tuiModel) browserActionCmd(action string) tea.Cmd {
	ep := m.opts.Endpoint
	dir := m.dir
	return func() tea.Msg {
		if ep.URL == "" {
			return browserStatusMsg{Err: "Backend server not connected"}
		}
		resp, err := ep.PostJSON("/api/browser?directory="+url.QueryEscape(dir), map[string]any{"action": action})
		if err != nil {
			return browserStatusMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var res struct {
			OK     bool               `json:"ok"`
			Error  string             `json:"error"`
			Status browser.StatusInfo `json:"status"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		if !res.OK && res.Error != "" {
			return browserStatusMsg{Err: res.Error, Status: res.Status}
		}
		msg := "Browser " + action + " complete"
		return browserStatusMsg{Status: res.Status, Toast: msg}
	}
}

func (m *tuiModel) renderBrowserModal() string {
	modalW := minInt(90, maxInt(40, m.width-4))
	innerW := modalW - 6

	st := m.browserStatus
	if st.ChromiumPath == "" && !st.Available {
		if p, ok := browser.FindChromium(); ok {
			st.Available = true
			st.ChromiumPath = p
		}
	}

	badge := lipgloss.NewStyle().Foreground(m.pal.Warning).Render("○ HTTP Fallback Only (Chromium missing)")
	if st.Running {
		badge = lipgloss.NewStyle().Foreground(m.pal.Success).Bold(true).Render("● CDP LIVE")
	} else if st.Available {
		badge = lipgloss.NewStyle().Foreground(m.pal.Success).Render("● Chromium Ready (lazy launch)")
	}

	lines := []string{
		lipgloss.NewStyle().Bold(true).Foreground(m.pal.Primary).Render("Playwright CDP Browser (Built-in Permanent)"),
		badge,
		"",
		fmt.Sprintf("Binary:  %s", fallbackStr(st.ChromiumPath, "(not found — press 'i' or run `dz-harness setup-browser`)")),
		fmt.Sprintf("CDP URL: %s", fallbackStr(st.CDPURL, "(auto ephemeral localhost on launch)")),
		"",
		lipgloss.NewStyle().Bold(true).Foreground(m.pal.Secondary).Render(fmt.Sprintf("Open Tabs (%d)", len(st.Tabs))),
	}
	if len(st.Tabs) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("  (none yet — launches automatically on browser_navigate)"))
	} else {
		for idx, tb := range st.Tabs {
			mark := " "
			if tb.Active {
				mark = "▸"
			}
			lines = append(lines, truncateStr(fmt.Sprintf("%s [%d] %s — %s", mark, idx, tb.Title, tb.URL), innerW-2))
		}
	}
	lines = append(lines, "", lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("Tools: 25/25 built-in (navigate, snapshot, click, type, screenshot, eval, net...)"))
	lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("i install chromium · c close browser · r refresh · Esc close"))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Primary).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(modalW).
		Render(strings.Join(lines, "\n"))
}

func fallbackStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func (m *tuiModel) handleBrowserKey(msg tea.KeyMsg, cmds *[]tea.Cmd) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "enter":
		m.overlay = overlayNone
		m.input.Focus()
	case "r":
		*cmds = append(*cmds, m.loadBrowserStatusCmd(), m.setToast("Refreshed browser status"))
	case "i":
		*cmds = append(*cmds, m.browserActionCmd("setup"), m.setToast("Installing/verifying Termux Chromium..."))
	case "c":
		*cmds = append(*cmds, m.browserActionCmd("close"))
	}
	return nil
}
