package tui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/dzshowrav/dz-harness/internal/thinking"
)

type thoughtsLoadedMsg struct {
	State thinking.SessionState
	Err   string
}

func (m *tuiModel) loadThoughtsCmd() tea.Cmd {
	ep := m.opts.Endpoint
	sid := m.sessionID
	return func() tea.Msg {
		if ep.URL == "" {
			return thoughtsLoadedMsg{Err: "Backend server not connected"}
		}
		if sid == "" {
			sid = "default"
		}
		resp, err := ep.Do(http.MethodGet, "/api/thinking?sessionID="+url.QueryEscape(sid), nil, nil)
		if err != nil {
			return thoughtsLoadedMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var st thinking.SessionState
		if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
			return thoughtsLoadedMsg{Err: err.Error()}
		}
		return thoughtsLoadedMsg{State: st}
	}
}

func (m *tuiModel) clearThoughtsCmd() tea.Cmd {
	ep := m.opts.Endpoint
	sid := m.sessionID
	return func() tea.Msg {
		if ep.URL == "" {
			return nil
		}
		if sid == "" {
			sid = "default"
		}
		resp, err := ep.Do(http.MethodDelete, "/api/thinking?sessionID="+url.QueryEscape(sid), nil, nil)
		if err == nil {
			_ = resp.Body.Close()
		}
		return actionResultMsg{Toast: "Cleared sequential thought chain"}
	}
}

// renderSequentialThoughtCard renders a concise styled card for a `sequentialthinking` tool call in chat.
func renderSequentialThoughtCard(rawInput string, status string, animFrame, mainW int, pal Palette, animations bool) string {
	var inp struct {
		Thought           string `json:"thought"`
		ThoughtNumber     int    `json:"thoughtNumber"`
		TotalThoughts     int    `json:"totalThoughts"`
		IsRevision        any    `json:"isRevision"`
		RevisesThought    int    `json:"revisesThought"`
		BranchFromThought int    `json:"branchFromThought"`
		BranchID          string `json:"branchId"`
	}
	if json.Unmarshal([]byte(rawInput), &inp) != nil || strings.TrimSpace(inp.Thought) == "" {
		return ""
	}
	icon := lipgloss.NewStyle().Foreground(pal.Secondary).Render("💭")
	if status == "running" {
		icon = renderBlockSpinner("braille", animFrame, pal, animations)
	}
	hdr := fmt.Sprintf("%s Thought %d/%d", icon, inp.ThoughtNumber, inp.TotalThoughts)
	if inp.RevisesThought > 0 {
		hdr += "  " + lipgloss.NewStyle().Foreground(pal.Warning).Render(fmt.Sprintf("↻ revises #%d", inp.RevisesThought))
	}
	if inp.BranchID != "" {
		hdr += "  " + lipgloss.NewStyle().Foreground(pal.Primary).Render("⎇ "+inp.BranchID)
	}
	body := hdr + "\n" + lipgloss.NewStyle().Foreground(pal.Text).Width(maxInt(20, mainW-6)).Render(strings.TrimSpace(inp.Thought))
	return lipgloss.NewStyle().
		Border(lipgloss.ThickBorder()).
		BorderLeft(true).
		BorderTop(false).
		BorderBottom(false).
		BorderRight(false).
		BorderForeground(pal.Secondary).
		Background(pal.BgPanel).
		Padding(0, 1).
		Width(maxInt(20, mainW-2)).
		Render(body)
}

func (m *tuiModel) renderThoughtsModal() string {
	modalW := minInt(94, maxInt(40, m.width-4))
	innerW := modalW - 6

	hdr := lipgloss.NewStyle().Bold(true).Foreground(m.pal.Primary).Render("Sequential Thinking (Built-in Permanent)") +
		"   " + lipgloss.NewStyle().Foreground(m.pal.Success).Render("● connected")
	stats := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(
		fmt.Sprintf("%d steps recorded  •  %d branches", len(m.seqState.History), len(m.seqState.Branches)),
	)

	lines := []string{hdr, stats, ""}
	if len(m.seqState.History) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("  No sequentialthinking steps in this session yet."))
	} else {
		maxShow := maxInt(4, minInt(8, (m.height-12)/2))
		start := 0
		if m.overlayIndex >= maxShow {
			start = m.overlayIndex - maxShow + 1
		}
		end := minInt(len(m.seqState.History), start+maxShow)
		for i := start; i < end; i++ {
			st := m.seqState.History[i]
			tag := fmt.Sprintf("Step %d/%d", st.ThoughtNumber, st.TotalThoughts)
			if st.RevisesThought > 0 {
				tag += fmt.Sprintf(" ↻#%d", st.RevisesThought)
			}
			if st.BranchID != "" {
				tag += " ⎇" + st.BranchID
			}
			row := fmt.Sprintf("[%s] %s", tag, strings.ReplaceAll(st.Thought, "\n", " "))
			row = truncateStr(row, innerW-4)
			if i == m.overlayIndex {
				lines = append(lines, lipgloss.NewStyle().Background(m.pal.BgElement).Foreground(m.pal.Primary).Bold(true).Width(innerW).Render("▸ "+row))
			} else {
				lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.Text).Render("  "+row))
			}
		}
		if len(m.seqState.History) > maxShow {
			lines = append(lines, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(fmt.Sprintf("  (%d/%d)", m.overlayIndex+1, len(m.seqState.History))))
		}
	}
	lines = append(lines, "", lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("Enter inspect · c clear · r refresh · Esc close"))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Primary).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(modalW).
		Render(strings.Join(lines, "\n"))
}

func (m *tuiModel) handleThoughtsKey(msg tea.KeyMsg, cmds *[]tea.Cmd) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		m.overlay = overlayNone
		m.input.Focus()
	case "up", "k":
		if m.overlayIndex > 0 {
			m.overlayIndex--
		}
	case "down", "j":
		if m.overlayIndex < len(m.seqState.History)-1 {
			m.overlayIndex++
		}
	case "c":
		m.seqState = thinking.SessionState{}
		m.overlayIndex = 0
		*cmds = append(*cmds, m.clearThoughtsCmd())
	case "r":
		*cmds = append(*cmds, m.loadThoughtsCmd(), m.setToast("Refreshed thoughts"))
	case "enter":
		if len(m.seqState.History) > 0 && m.overlayIndex < len(m.seqState.History) {
			st := m.seqState.History[m.overlayIndex]
			m.infoModal = infoDialogState{
				Title:  fmt.Sprintf("Thought %d/%d", st.ThoughtNumber, st.TotalThoughts),
				Body:   st.Thought,
				Footer: "Esc close",
			}
			m.overlay = overlayInfo
		}
	}
	return nil
}
