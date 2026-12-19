package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/dzshowrav/dz-harness/internal/lsp"
	"github.com/mattn/go-runewidth"
)

var termANSIRegex = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)

type ptySnapshot struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Command  string `json:"command"`
	Dir      string `json:"dir"`
	Status   string `json:"status"`
	Output   string `json:"output"`
	ExitCode int    `json:"exitCode"`
}

type ptyStateMsg struct {
	Snap ptySnapshot
	Err  string
}

type ptyTickMsg struct{}

type lspStatusMsg struct {
	Servers []lsp.ServerStatus     `json:"servers"`
	Active  []lsp.ActiveClientInfo `json:"active"`
	Diags   []lsp.Diagnostic       `json:"diags"`
	Err     string                 `json:"err"`
}

func (m *tuiModel) ptyTickCmd() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg {
		return ptyTickMsg{}
	})
}

func (m *tuiModel) startOrRefreshPTYCmd(forceNew bool, cols, rows int) tea.Cmd {
	ep := m.opts.Endpoint
	dir := m.dir
	existingID := m.ptyID
	return func() tea.Msg {
		if ep.URL == "" {
			return ptyStateMsg{Err: "Backend server not connected"}
		}
		if !forceNew && existingID != "" {
			resp, err := ep.Do(http.MethodGet, "/api/pty/"+url.PathEscape(existingID), nil, nil)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					var snap ptySnapshot
					if json.NewDecoder(resp.Body).Decode(&snap) == nil {
						return ptyStateMsg{Snap: snap}
					}
				}
			}
		}
		resp, err := ep.PostJSON("/api/pty?directory="+url.QueryEscape(dir), map[string]any{
			"title":   "termux-sh",
			"command": "sh",
			"cwd":     dir,
			"cols":    cols,
			"rows":    rows,
		})
		if err != nil {
			return ptyStateMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var snap ptySnapshot
		if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
			return ptyStateMsg{Err: err.Error()}
		}
		return ptyStateMsg{Snap: snap}
	}
}

func (m *tuiModel) sendPTYInputCmd(input string, raw bool) tea.Cmd {
	ep := m.opts.Endpoint
	id := m.ptyID
	return func() tea.Msg {
		if ep.URL == "" || id == "" {
			return nil
		}
		resp, err := ep.PostJSON("/api/pty/"+url.PathEscape(id), map[string]any{
			"input": input,
			"raw":   raw,
		})
		if err != nil {
			return ptyStateMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var snap ptySnapshot
		if json.NewDecoder(resp.Body).Decode(&snap) == nil {
			return ptyStateMsg{Snap: snap}
		}
		return nil
	}
}

func (m *tuiModel) pollPTYCmd() tea.Cmd {
	ep := m.opts.Endpoint
	id := m.ptyID
	return func() tea.Msg {
		if ep.URL == "" || id == "" {
			return nil
		}
		resp, err := ep.Do(http.MethodGet, "/api/pty/"+url.PathEscape(id), nil, nil)
		if err != nil {
			return nil
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil
		}
		var snap ptySnapshot
		if json.NewDecoder(resp.Body).Decode(&snap) == nil {
			return ptyStateMsg{Snap: snap}
		}
		return nil
	}
}

func (m *tuiModel) killPTYCmd(restart bool, cols, rows int) tea.Cmd {
	ep := m.opts.Endpoint
	id := m.ptyID
	dir := m.dir
	return func() tea.Msg {
		if ep.URL != "" && id != "" {
			resp, err := ep.Do(http.MethodDelete, "/api/pty/"+url.PathEscape(id), nil, nil)
			if err == nil {
				_ = resp.Body.Close()
			}
		}
		if !restart || ep.URL == "" {
			return ptyStateMsg{Snap: ptySnapshot{Status: "exited"}}
		}
		resp, err := ep.PostJSON("/api/pty?directory="+url.QueryEscape(dir), map[string]any{
			"title":   "termux-sh",
			"command": "sh",
			"cwd":     dir,
			"cols":    cols,
			"rows":    rows,
		})
		if err != nil {
			return ptyStateMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var snap ptySnapshot
		_ = json.NewDecoder(resp.Body).Decode(&snap)
		return ptyStateMsg{Snap: snap}
	}
}

func (m *tuiModel) resizePTYCmd(cols, rows int) tea.Cmd {
	ep := m.opts.Endpoint
	id := m.ptyID
	return func() tea.Msg {
		if ep.URL == "" || id == "" || cols <= 0 || rows <= 0 {
			return nil
		}
		resp, err := ep.PostJSON("/api/pty/"+url.PathEscape(id)+"/resize", map[string]any{
			"cols": cols,
			"rows": rows,
		})
		if err == nil {
			_ = resp.Body.Close()
		}
		return nil
	}
}

func (m *tuiModel) loadLSPStatusCmd() tea.Cmd {
	ep := m.opts.Endpoint
	dir := m.dir
	return func() tea.Msg {
		if ep.URL == "" {
			return lspStatusMsg{Servers: lsp.ProbeServers(), Err: "Backend server not connected"}
		}
		var out lspStatusMsg
		if resp, err := ep.Do(http.MethodGet, "/api/lsp", nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Servers)
			_ = resp.Body.Close()
		}
		if resp, err := ep.Do(http.MethodGet, "/api/lsp/active", nil, nil); err == nil {
			var act struct {
				Clients []lsp.ActiveClientInfo `json:"clients"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&act)
			out.Active = act.Clients
			_ = resp.Body.Close()
		}
		if resp, err := ep.Do(http.MethodGet, "/api/lsp/diagnostics?directory="+url.QueryEscape(dir), nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Diags)
			_ = resp.Body.Close()
		}
		return out
	}
}

func cleanPTYLines(raw string, innerW int) []string {
	clean := termANSIRegex.ReplaceAllString(raw, "")
	clean = strings.ReplaceAll(clean, "\r\n", "\n")
	clean = strings.ReplaceAll(clean, "\r", "\n")
	if clean == "" {
		return []string{"(waiting for shell output...)"}
	}
	var out []string
	for _, ln := range strings.Split(clean, "\n") {
		if innerW > 8 && runewidth.StringWidth(ln) > innerW {
			for len(ln) > 0 {
				chunk := runewidth.Truncate(ln, innerW, "")
				if chunk == "" {
					break
				}
				out = append(out, chunk)
				ln = strings.TrimPrefix(ln, chunk)
			}
			continue
		}
		out = append(out, ln)
	}
	return out
}

func (m *tuiModel) renderTerminalModal() string {
	modalW := minInt(96, maxInt(40, m.width-4))
	innerW := modalW - 6
	viewH := maxInt(6, m.height-11)

	statusDot := lipgloss.NewStyle().Foreground(m.pal.Success).Bold(true).Render("● LIVE")
	if m.ptyStatus != "running" {
		statusDot = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("○ " + strings.ToUpper(m.ptyStatus))
		if m.ptyStatus == "" {
			statusDot = lipgloss.NewStyle().Foreground(m.pal.Warning).Render("◐ STARTING")
		}
	}
	header := lipgloss.NewStyle().Bold(true).Foreground(m.pal.Primary).Render("Terminal (Raw /dev/ptmx)") +
		"   " + statusDot +
		lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(fmt.Sprintf("   %dx%d", innerW, viewH))

	lines := cleanPTYLines(m.ptyOutput, innerW)
	maxScroll := maxInt(0, len(lines)-viewH)
	if m.ptyScroll > maxScroll {
		m.ptyScroll = maxScroll
	}
	end := len(lines) - m.ptyScroll
	start := maxInt(0, end-viewH)
	visible := lines[start:end]
	for len(visible) < viewH {
		visible = append(visible, "")
	}

	screenBox := lipgloss.NewStyle().
		Background(lipgloss.Color("#07080b")).
		Foreground(lipgloss.Color("#e6edf3")).
		Width(innerW + 2).
		Padding(0, 1).
		Render(strings.Join(visible, "\n"))

	promptStyle := lipgloss.NewStyle().Foreground(m.pal.Success).Bold(true)
	inLine := promptStyle.Render("$ ") + m.ptyInput.View()
	help := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("Enter run · Ctrl+C SIGINT · Ctrl+D EOF · Ctrl+R restart · PgUp/PgDn scroll · Esc close")

	body := strings.Join([]string{header, "", screenBox, "", inLine, help}, "\n")
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Primary).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(modalW).
		Render(body)
}

func (m *tuiModel) renderLSPModal() string {
	modalW := minInt(90, maxInt(40, m.width-4))
	innerW := modalW - 6

	var lines []string
	lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(m.pal.Primary).Render("LSP Servers & Diagnostics"))
	lines = append(lines, "")

	servers := m.lspStatus.Servers
	if len(servers) == 0 {
		servers = lsp.ProbeServers()
	}
	lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(m.pal.Secondary).Render("Probed Servers"))
	for _, s := range servers {
		badge := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("○ missing")
		if s.Installed {
			badge = lipgloss.NewStyle().Foreground(m.pal.Success).Render("● installed")
		}
		lines = append(lines, fmt.Sprintf("  %s  %-14s %-12s %s", badge, s.ID, s.Language, strings.Join(s.Extensions, ",")))
	}

	lines = append(lines, "")
	lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(m.pal.Secondary).Render(fmt.Sprintf("Warm Active Sessions (%d)", len(m.lspStatus.Active))))
	if len(m.lspStatus.Active) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("  (none yet — starts automatically on /api/lsp/* calls)"))
	} else {
		for _, a := range m.lspStatus.Active {
			lines = append(lines, fmt.Sprintf("  ● %s  pid=%d  open=%d  %s", a.ServerID, a.PID, a.OpenFiles, truncateStr(a.RootDir, innerW-32)))
		}
	}

	lines = append(lines, "")
	lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(m.pal.Secondary).Render(fmt.Sprintf("Diagnostics (%d)", len(m.lspStatus.Diags))))
	if len(m.lspStatus.Diags) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.Success).Render("  ✓ No diagnostics reported"))
	} else {
		limit := minInt(len(m.lspStatus.Diags), maxInt(3, m.height-20))
		for i := 0; i < limit; i++ {
			d := m.lspStatus.Diags[i]
			clr := m.pal.Warning
			if d.Severity == "error" {
				clr = m.pal.Error
			}
			msg := fmt.Sprintf("[%s] %s: %s", d.Source, d.Severity, d.Message)
			lines = append(lines, "  "+lipgloss.NewStyle().Foreground(clr).Render(truncateStr(msg, innerW-4)))
		}
	}
	lines = append(lines, "")
	lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("Tip (Termux): go install golang.org/x/tools/gopls@latest · pkg install clang · npm i -g pyright"))
	lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("r refresh · Esc close"))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Primary).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(modalW).
		Render(strings.Join(lines, "\n"))
}

func (m *tuiModel) handleTerminalKey(msg tea.KeyMsg, cmds *[]tea.Cmd) tea.Cmd {
	cols := maxInt(40, minInt(90, m.width-10))
	rows := maxInt(6, m.height-11)
	switch msg.String() {
	case "esc":
		m.overlay = overlayNone
		m.input.Focus()
		return nil
	case "ctrl+c":
		*cmds = append(*cmds, m.sendPTYInputCmd("\x03", true), m.setToast("Sent SIGINT (Ctrl+C)"))
		return nil
	case "ctrl+d":
		*cmds = append(*cmds, m.sendPTYInputCmd("\x04", true))
		return nil
	case "ctrl+r":
		m.ptyOutput = ""
		m.ptyScroll = 0
		*cmds = append(*cmds, m.killPTYCmd(true, cols, rows), m.setToast("Restarting shell..."))
		return nil
	case "ctrl+l":
		m.ptyOutput = ""
		m.ptyScroll = 0
		return nil
	case "pgup", "ctrl+u":
		m.ptyScroll += maxInt(3, rows/2)
		return nil
	case "pgdown":
		m.ptyScroll = maxInt(0, m.ptyScroll-maxInt(3, rows/2))
		return nil
	case "tab":
		if cur := m.ptyInput.Value(); cur != "" {
			*cmds = append(*cmds, m.sendPTYInputCmd(cur+"\t", true))
		} else {
			*cmds = append(*cmds, m.sendPTYInputCmd("\t", true))
		}
		return nil
	case "enter":
		line := m.ptyInput.Value()
		m.ptyInput.SetValue("")
		m.ptyScroll = 0
		*cmds = append(*cmds, m.sendPTYInputCmd(line+"\n", true))
		return nil
	}
	var cmd tea.Cmd
	m.ptyInput, cmd = m.ptyInput.Update(msg)
	return cmd
}
