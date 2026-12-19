package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// compositeOverlay layers a floating modal centered over a dimmed background screen
// instead of replacing the entire frame with blank space.
func compositeOverlay(bg, modal string, totalW, totalH int, pal Palette) string {
	if totalW < 10 {
		totalW = 10
	}
	if totalH < 4 {
		totalH = 4
	}
	bgLines := strings.Split(bg, "\n")
	for len(bgLines) < totalH {
		bgLines = append(bgLines, strings.Repeat(" ", totalW))
	}
	if len(bgLines) > totalH {
		bgLines = bgLines[:totalH]
	}

	dimStyle := lipgloss.NewStyle().Foreground(mixColor(pal.Bg, pal.TextMuted, 0.45)).Background(pal.Bg)
	dimmed := make([]string, totalH)
	for i, ln := range bgLines {
		plain := ansi.Strip(ln)
		pw := runewidth.StringWidth(plain)
		if pw < totalW {
			plain += strings.Repeat(" ", totalW-pw)
		} else if pw > totalW {
			plain = runewidth.Truncate(plain, totalW, "")
		}
		dimmed[i] = dimStyle.Render(plain)
	}

	modLines := strings.Split(modal, "\n")
	modH := len(modLines)
	modW := 0
	for _, ml := range modLines {
		if w := ansi.StringWidth(ml); w > modW {
			modW = w
		}
	}
	startY := (totalH - modH) / 2
	if startY < 0 {
		startY = 0
	}
	startX := (totalW - modW) / 2
	if startX < 0 {
		startX = 0
	}

	for r, ml := range modLines {
		y := startY + r
		if y >= totalH {
			break
		}
		basePlain := ansi.Strip(bgLines[y])
		bw := runewidth.StringWidth(basePlain)
		if bw < totalW {
			basePlain += strings.Repeat(" ", totalW-bw)
		}
		leftPart := ansi.Truncate(basePlain, startX, "")
		mw := ansi.StringWidth(ml)
		rightStart := startX + mw
		rightPart := ""
		if rightStart < totalW {
			rightPart = ansi.Cut(basePlain, rightStart, totalW)
		}
		dimmed[y] = dimStyle.Render(leftPart) + ml + dimStyle.Render(rightPart)
	}
	return strings.Join(dimmed, "\n")
}

// renderSplitDiff displays a unified git diff in aligned side-by-side columns.
func renderSplitDiff(diff string, totalW int, pal Palette) string {
	trimmed := strings.TrimSpace(diff)
	if trimmed == "" {
		return lipgloss.NewStyle().Foreground(pal.TextMuted).Render("No uncommitted changes.")
	}
	if totalW < 56 {
		return renderUnifiedDiff(diff, totalW, pal)
	}
	colW := (totalW - 3) / 2
	sep := lipgloss.NewStyle().Foreground(pal.Border).Render(" │ ")
	hdrSt := lipgloss.NewStyle().Foreground(pal.Primary).Bold(true)
	hunkSt := lipgloss.NewStyle().Foreground(pal.Secondary).Bold(true)
	addSt := lipgloss.NewStyle().Foreground(pal.Success).Background(mixColor(pal.BgPanel, pal.Success, 0.14))
	delSt := lipgloss.NewStyle().Foreground(pal.Error).Background(mixColor(pal.BgPanel, pal.Error, 0.14))
	ctxSt := lipgloss.NewStyle().Foreground(pal.TextMuted)
	padCell := func(s string) string {
		t := runewidth.Truncate(s, colW, "…")
		w := runewidth.StringWidth(t)
		if w < colW {
			t += strings.Repeat(" ", colW-w)
		}
		return t
	}

	var out []string
	var pendingDel, pendingAdd []string
	flush := func() {
		n := len(pendingDel)
		if len(pendingAdd) > n {
			n = len(pendingAdd)
		}
		for i := 0; i < n; i++ {
			left := padCell("")
			leftRendered := ctxSt.Render(left)
			if i < len(pendingDel) {
				leftRendered = delSt.Render(padCell(pendingDel[i]))
			}
			right := padCell("")
			rightRendered := ctxSt.Render(right)
			if i < len(pendingAdd) {
				rightRendered = addSt.Render(padCell(pendingAdd[i]))
			}
			out = append(out, leftRendered+sep+rightRendered)
		}
		pendingDel = nil
		pendingAdd = nil
	}

	out = append(out, hdrSt.Render(padCell("OLD (HEAD)"))+sep+hdrSt.Render(padCell("NEW (WORKSPACE)")))
	for _, ln := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
		switch {
		case strings.HasPrefix(ln, "diff --git"), strings.HasPrefix(ln, "index "), strings.HasPrefix(ln, "---"), strings.HasPrefix(ln, "+++"):
			flush()
			out = append(out, hdrSt.Render(runewidth.Truncate(ln, totalW, "…")))
		case strings.HasPrefix(ln, "@@"):
			flush()
			out = append(out, hunkSt.Render(runewidth.Truncate(ln, totalW, "…")))
		case strings.HasPrefix(ln, "-"):
			pendingDel = append(pendingDel, ln[1:])
		case strings.HasPrefix(ln, "+"):
			pendingAdd = append(pendingAdd, ln[1:])
		default:
			flush()
			txt := ln
			if strings.HasPrefix(txt, " ") {
				txt = txt[1:]
			}
			c := ctxSt.Render(padCell(txt))
			out = append(out, c+sep+c)
		}
	}
	flush()
	return strings.Join(out, "\n")
}

// DefaultKeybinds defines customizable TUI action bindings stored in cli.json ("keybinds").
func defaultKeybinds() map[string]string {
	return map[string]string{
		"palette":   "ctrl+p",
		"models":    "ctrl+m",
		"sessions":  "ctrl+s",
		"themes":    "ctrl+t",
		"sidebar":   "ctrl+b",
		"tools":     "ctrl+o",
		"steps":     "alt+s",
		"thinkFold": "ctrl+r",
		"variant":   "alt+t",
		"mouse":     "ctrl+l",
		"new":       "ctrl+n",
	}
}

func keybindActionLabels() []struct{ Action, Desc string } {
	return []struct{ Action, Desc string }{
		{"palette", "Open command palette"},
		{"models", "Switch AI model"},
		{"sessions", "Switch session"},
		{"themes", "Switch UI theme"},
		{"sidebar", "Toggle info sidebar"},
		{"tools", "Expand/collapse tool output"},
		{"steps", "Show/hide pinned step checklist"},
		{"thinkFold", "Fold/expand Thinking card"},
		{"variant", "Cycle thinking level (effort)"},
		{"mouse", "Toggle mouse capture (copy mode)"},
		{"new", "Start new session"},
	}
}

func resolveKeybinds(raw any) map[string]string {
	kb := defaultKeybinds()
	mp, ok := raw.(map[string]any)
	if !ok {
		return kb
	}
	for k, v := range mp {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			kb[k] = strings.ToLower(strings.TrimSpace(s))
		}
	}
	return kb
}

func formatAttachmentsBar(paths []string, maxW int, pal Palette) string {
	if len(paths) == 0 {
		return ""
	}
	var chips []string
	for _, p := range paths {
		lbl := "📎 " + p
		chips = append(chips, lipgloss.NewStyle().Background(pal.BgPanel).Foreground(pal.Secondary).Padding(0, 1).Render(lbl))
	}
	line := strings.Join(chips, " ")
	return runewidth.Truncate(line, maxInt(16, maxW), "")
}

func formatSubagentLine(id, title, agentName string) string {
	if title == "" {
		title = id
	}
	if agentName == "" {
		agentName = "subagent"
	}
	return fmt.Sprintf("[%s] %s", agentName, title)
}

type variantOption struct {
	ID    string
	Label string
	Hint  string
}

func variantLevels() []variantOption {
	return []variantOption{
		{ID: "default", Label: "default", Hint: "provider default"},
		{ID: "off", Label: "off", Hint: "disable thinking"},
		{ID: "minimal", Label: "minimal", Hint: "1k budget"},
		{ID: "low", Label: "low", Hint: "2k budget"},
		{ID: "medium", Label: "medium", Hint: "8k budget"},
		{ID: "high", Label: "high", Hint: "16k budget"},
		{ID: "xhigh", Label: "xhigh", Hint: "24k budget"},
		{ID: "max", Label: "max", Hint: "32k budget"},
	}
}

func isValidVariant(v string) bool {
	vl := strings.ToLower(strings.TrimSpace(v))
	for _, opt := range variantLevels() {
		if opt.ID == vl {
			return true
		}
	}
	return false
}
