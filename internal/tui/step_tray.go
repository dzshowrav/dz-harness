package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// activityPhaseTimer tracks separate elapsed wall-clock durations per execution phase
// (thinking, tool execution, response streaming) and resets cleanly across transitions.
type activityPhaseTimer struct {
	phase     string
	startedAt time.Time
	frozenAt  time.Time
}

func (t *activityPhaseTimer) setPhase(phase string) {
	if phase == "" {
		t.reset()
		return
	}
	if t.phase == phase && !t.startedAt.IsZero() && t.frozenAt.IsZero() {
		return
	}
	t.phase = phase
	t.startedAt = time.Now()
	t.frozenAt = time.Time{}
}

func (t *activityPhaseTimer) freeze() {
	if !t.startedAt.IsZero() && t.frozenAt.IsZero() {
		t.frozenAt = time.Now()
	}
}

func (t *activityPhaseTimer) reset() {
	t.phase = ""
	t.startedAt = time.Time{}
	t.frozenAt = time.Time{}
}

func (t *activityPhaseTimer) elapsed() time.Duration {
	if t.startedAt.IsZero() {
		return 0
	}
	if !t.frozenAt.IsZero() {
		d := t.frozenAt.Sub(t.startedAt)
		if d < 0 {
			return 0
		}
		return d
	}
	d := time.Since(t.startedAt)
	if d < 0 {
		return 0
	}
	return d
}

// stepTrayCounts summarizes active checklist item states.
type stepTrayCounts struct {
	Total      int
	Done       int
	InProgress int
	Pending    int
	Skipped    int
	Failed     int
}

func (c stepTrayCounts) allFinished() bool {
	return c.Total > 0 && c.InProgress == 0 && c.Pending == 0
}

func (c stepTrayCounts) skippedNote() string {
	var parts []string
	if c.Failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", c.Failed))
	}
	if c.Skipped > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", c.Skipped))
	}
	return strings.Join(parts, ", ")
}

func computeStepCounts(todos []map[string]any) stepTrayCounts {
	var c stepTrayCounts
	for _, td := range todos {
		content, _ := td["content"].(string)
		if strings.TrimSpace(content) == "" {
			continue
		}
		c.Total++
		st, _ := td["status"].(string)
		switch strings.ToLower(strings.TrimSpace(st)) {
		case "completed", "done":
			c.Done++
		case "in_progress":
			c.InProgress++
		case "failed", "error":
			c.Failed++
		case "skipped", "cancelled", "canceled":
			c.Skipped++
		default:
			c.Pending++
		}
	}
	return c
}

// stepTrayVisible returns whether the checklist rows under the activity header should be expanded.
func (m *tuiModel) stepTrayVisible() bool {
	if m.height > 0 && m.height < 14 && !m.stepTrayPinned {
		return false
	}
	c := computeStepCounts(m.activeTodos)
	if c.Total == 0 {
		return false
	}
	if m.stepTrayHidden {
		return false
	}
	if c.allFinished() && !m.busy && !m.stepTrayPinned {
		return false
	}
	return true
}

func (m *tuiModel) toggleStepTray(cmds *[]tea.Cmd) {
	c := computeStepCounts(m.activeTodos)
	if c.Total == 0 {
		*cmds = append(*cmds, m.setToast("No active steps yet"))
		return
	}
	if c.allFinished() && !m.busy {
		m.stepTrayPinned = !m.stepTrayPinned
		if m.stepTrayPinned {
			m.stepTrayHidden = false
			*cmds = append(*cmds, m.setToast("Pinned completed steps checklist"))
		} else {
			*cmds = append(*cmds, m.setToast("Steps checklist auto-hidden"))
		}
	} else {
		m.stepTrayHidden = !m.stepTrayHidden
		if m.stepTrayHidden {
			*cmds = append(*cmds, m.setToast("Steps checklist collapsed (Alt+S show)"))
		} else {
			*cmds = append(*cmds, m.setToast("Steps checklist expanded"))
		}
	}
	m.resizeLayout()
	m.refreshViewport()
}

// activityHeaderVisible returns whether the 1-line pinned activity/progress header should render.
func (m *tuiModel) activityHeaderVisible() bool {
	if m.busy {
		return true
	}
	c := computeStepCounts(m.activeTodos)
	if c.Total == 0 {
		return false
	}
	if c.allFinished() && !m.stepTrayPinned {
		return false
	}
	return true
}

func (m *tuiModel) maxVisibleStepRows() int {
	if m.height <= 0 {
		return 4
	}
	switch {
	case m.height >= 30:
		return 7
	case m.height >= 24:
		return 4
	default:
		return 2
	}
}

// stepWindowRange chooses up to maxRows steps centered around the first active/failed/pending row.
func stepWindowRange(todos []map[string]any, maxRows int) (start, end, earlier, more int) {
	n := len(todos)
	if n == 0 || maxRows <= 0 {
		return 0, 0, 0, 0
	}
	if n <= maxRows {
		return 0, n, 0, 0
	}
	focus := -1
	for i, td := range todos {
		st := strings.ToLower(strings.TrimSpace(fmt.Sprint(td["status"])))
		if st == "in_progress" {
			focus = i
			break
		}
	}
	if focus < 0 {
		for i, td := range todos {
			st := strings.ToLower(strings.TrimSpace(fmt.Sprint(td["status"])))
			if st == "failed" || st == "error" || st == "pending" || st == "" {
				focus = i
				break
			}
		}
	}
	if focus < 0 {
		focus = n - 1
	}
	start = focus - maxRows/2
	if start < 0 {
		start = 0
	}
	end = start + maxRows
	if end > n {
		end = n
		start = end - maxRows
		if start < 0 {
			start = 0
		}
	}
	return start, end, start, n - end
}

// trayLines builds the exact rendered lines for the pinned activity header and adaptive step checklist.
func (m *tuiModel) trayLines(mainW int) []string {
	if !m.activityHeaderVisible() {
		return nil
	}
	if mainW < 20 {
		mainW = 20
	}
	bgStyle := lipgloss.NewStyle().Background(m.pal.Bg)
	mutedSt := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.Bg)
	counts := computeStepCounts(m.activeTodos)

	// 1. Build Left Label (spinner + steps counter OR phase verb).
	var leftRendered string
	if counts.Total > 0 {
		sp := ""
		if m.busy {
			sp = renderBlockSpinner(m.spinnerStyle, m.animFrame, m.pal, m.animations) + " "
		} else {
			arrow := "▾"
			if m.stepTrayHidden {
				arrow = "▸"
			}
			sp = lipgloss.NewStyle().Foreground(m.pal.Primary).Background(m.pal.Bg).Render(arrow) + " "
		}
		stepStr := fmt.Sprintf("%d/%d steps", counts.Done, counts.Total)
		stepCol := m.pal.Primary
		if counts.allFinished() {
			stepCol = m.pal.Success
		}
		if m.busy {
			leftRendered = sp + renderShimmerText(stepStr, m.animFrame, stepCol, lipgloss.Color("#ffffff"), m.animations)
		} else {
			leftRendered = sp + lipgloss.NewStyle().Foreground(stepCol).Background(m.pal.Bg).Bold(true).Render(stepStr)
		}
		if note := counts.skippedNote(); note != "" && mainW >= 46 {
			noteCol := m.pal.Warning
			if counts.Failed > 0 {
				noteCol = m.pal.Error
			}
			leftRendered += mutedSt.Render(" (") +
				lipgloss.NewStyle().Foreground(noteCol).Background(m.pal.Bg).Render(note) +
				mutedSt.Render(")")
		}
	} else {
		sp := renderBlockSpinner(m.spinnerStyle, m.animFrame, m.pal, m.animations)
		verb := "Thinking…"
		switch {
		case strings.HasPrefix(m.phaseTimer.phase, "tool:"):
			tName := strings.TrimPrefix(m.phaseTimer.phase, "tool:")
			if tName == "" {
				tName = "tool"
			}
			verb = fmt.Sprintf("Running %s…", tName)
		case m.phaseTimer.phase == "responding":
			verb = "Responding…"
		}
		leftRendered = sp + " " + renderShimmerText(verb, m.animFrame, m.pal.Primary, lipgloss.Color("#ffffff"), m.animations)
	}

	// 2. Build Right Metadata (phase timer + optional TPS or Alt+S fold hint).
	var rightParts []string
	if m.busy {
		sec := int(m.phaseTimer.elapsed().Seconds())
		if m.phaseTimer.startedAt.IsZero() && !m.streamStart.IsZero() {
			sec = int(time.Since(m.streamStart).Seconds())
		}
		if sec < 0 {
			sec = 0
		}
		rightParts = append(rightParts, mutedSt.Render(fmt.Sprintf("%ds", sec)))
		if m.showTPS && m.liveTPS > 0 && mainW >= 54 {
			rightParts = append(rightParts, lipgloss.NewStyle().Foreground(m.pal.Success).Background(m.pal.Bg).Render(fmt.Sprintf("%.1f t/s", m.liveTPS)))
		}
	} else if counts.Total > 0 && mainW >= 44 {
		hintLbl := "Alt+S hide"
		if m.stepTrayHidden {
			hintLbl = "Alt+S show"
		}
		rightParts = append(rightParts, mutedSt.Render("("+hintLbl+")"))
	}
	rightRendered := strings.Join(rightParts, mutedSt.Render(" · "))

	// 3. Build Middle Snippet (live reasoning last line or current step summary) if width permits.
	leftW := lipgloss.Width(leftRendered)
	rightW := lipgloss.Width(rightRendered)
	midSnippet := m.liveActivitySnippet()
	midRendered := ""
	midBudget := mainW - leftW - rightW - 4
	if rightW == 0 {
		midBudget = mainW - leftW - 3
	}
	if midSnippet != "" && midBudget >= 14 {
		midRendered = mutedSt.Render(" · ") + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.Bg).Italic(true).Render(truncateStr(midSnippet, midBudget-3))
	}

	headerLeft := leftRendered + midRendered
	hlW := lipgloss.Width(headerLeft)
	gap := mainW - hlW - rightW
	if gap < 1 {
		gap = 1
		if hlW+1+rightW > mainW {
			availLeft := maxInt(8, mainW-rightW-1)
			headerLeft = runewidth.Truncate(headerLeft, availLeft, "…")
			gap = maxInt(1, mainW-lipgloss.Width(headerLeft)-rightW)
		}
	}
	headerLine := bgStyle.Width(mainW).Render(headerLeft + bgStyle.Render(strings.Repeat(" ", gap)) + rightRendered)
	out := []string{headerLine}

	// 4. Checklist Tree Rows (only when tray is open).
	if !m.stepTrayVisible() {
		return out
	}

	validTodos := make([]map[string]any, 0, len(m.activeTodos))
	for _, td := range m.activeTodos {
		if c, _ := td["content"].(string); strings.TrimSpace(c) != "" {
			validTodos = append(validTodos, td)
		}
	}
	maxRows := m.maxVisibleStepRows()
	start, end, earlier, more := stepWindowRange(validTodos, maxRows)

	if earlier > 0 {
		out = append(out, bgStyle.Width(mainW).Render(mutedSt.Render(fmt.Sprintf("  ↑ %d earlier", earlier))))
	}
	for idx := start; idx < end; idx++ {
		td := validTodos[idx]
		content, _ := td["content"].(string)
		st := strings.ToLower(strings.TrimSpace(fmt.Sprint(td["status"])))
		glyph := "○"
		glyphCol := m.pal.TextMuted
		txtSt := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.Bg)
		switch st {
		case "completed", "done":
			glyph = "✓"
			glyphCol = m.pal.Success
			txtSt = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.Bg)
		case "in_progress":
			glyph = "•"
			glyphCol = m.pal.Warning
			if m.busy && m.animations && (m.animFrame/3)%2 == 1 {
				glyphCol = m.pal.Primary
			}
			txtSt = lipgloss.NewStyle().Foreground(m.pal.Text).Background(m.pal.Bg).Bold(true)
		case "failed", "error":
			glyph = "✗"
			glyphCol = m.pal.Error
			txtSt = lipgloss.NewStyle().Foreground(m.pal.Error).Background(m.pal.Bg)
		case "skipped", "cancelled", "canceled":
			glyph = "–"
			glyphCol = m.pal.TextMuted
			txtSt = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.Bg).Italic(true)
		}
		prefix := bgStyle.Render("  ") + lipgloss.NewStyle().Foreground(glyphCol).Background(m.pal.Bg).Bold(true).Render(glyph) + bgStyle.Render(" ")
		rowText := truncateStr(strings.ReplaceAll(strings.TrimSpace(content), "\n", " "), maxInt(10, mainW-4))
		row := bgStyle.Width(mainW).Render(prefix + txtSt.Render(rowText))
		out = append(out, row)
	}
	if more > 0 {
		out = append(out, bgStyle.Width(mainW).Render(mutedSt.Render(fmt.Sprintf("  ↓ %d more", more))))
	}
	return out
}

func (m *tuiModel) liveActivitySnippet() string {
	// Prefer latest non-empty reasoning line while thinking.
	if idx := m.lastAssistantIdx(); idx >= 0 && m.busy {
		if r := strings.TrimSpace(m.entries[idx].Reasoning); r != "" && (m.phaseTimer.phase == "thinking" || m.phaseTimer.phase == "") {
			lines := strings.Split(r, "\n")
			for i := len(lines) - 1; i >= 0; i-- {
				ln := strings.TrimSpace(lines[i])
				if ln != "" {
					ln = strings.TrimLeft(ln, "#*-•> ")
					if ln != "" {
						return ln
					}
				}
			}
		}
		// Or show active running tool target/command summary.
		for i := len(m.entries[idx].Tools) - 1; i >= 0; i-- {
			t := m.entries[idx].Tools[i]
			if t.Status == "running" {
				return t.Name + " " + compactToolInputSummary(t.Input)
			}
		}
	}
	// Fall back to active in_progress todo item if present.
	for _, td := range m.activeTodos {
		st := strings.ToLower(strings.TrimSpace(fmt.Sprint(td["status"])))
		if st == "in_progress" {
			if c, _ := td["content"].(string); strings.TrimSpace(c) != "" {
				return strings.TrimSpace(c)
			}
		}
	}
	return ""
}

func compactToolInputSummary(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\n", " "))
	s = strings.TrimPrefix(s, "{")
	s = strings.TrimSuffix(s, "}")
	return strings.TrimSpace(s)
}

func (m *tuiModel) trayHeight(mainW int) int {
	return len(m.trayLines(mainW))
}

func (m *tuiModel) renderStepActivityTray(mainW int) string {
	lines := m.trayLines(mainW)
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}

func formatElapsedCompact(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < 10*time.Second {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}
