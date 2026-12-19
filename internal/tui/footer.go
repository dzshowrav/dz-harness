package tui

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

func shortDisplayDir(dir string) string {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if dir == home {
			return "~"
		}
		if strings.HasPrefix(dir, home+"/") {
			return "~" + strings.TrimPrefix(dir, home)
		}
	}
	return dir
}

// truncateMiddle preserves the leading ~/ (if present) and trailing /folder name cleanly on narrow screens.
func truncateMiddle(s string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxW {
		return s
	}
	if maxW <= 4 {
		return runewidth.Truncate(s, maxW, "…")
	}
	if slash := strings.LastIndex(s, "/"); slash > 0 {
		tail := s[slash:] // e.g. "/project:main"
		prefix := "…"
		if strings.HasPrefix(s, "~/") {
			prefix = "~/…"
		}
		if runewidth.StringWidth(prefix)+runewidth.StringWidth(tail) <= maxW {
			return prefix + tail
		}
		if runewidth.StringWidth("…"+tail) <= maxW {
			return "…" + tail
		}
	}
	rs := []rune(s)
	headLen := maxInt(2, (maxW-1)/3)
	tailLen := maxW - 1 - headLen
	if tailLen < 2 {
		tailLen = 2
	}
	if headLen+tailLen >= len(rs) {
		return s
	}
	return string(rs[:headLen]) + "…" + string(rs[len(rs)-tailLen:])
}

func (m *tuiModel) dynamicFooterTip() string {
	switch {
	case m.acMode == acSlash:
		return "↑↓ scroll · Tab complete · Enter run · Esc close"
	case m.acMode == acMention:
		return "↑↓ pick · Tab/Enter insert · Esc close"
	case m.shellMode:
		return "Enter run shell · Esc back to prompt"
	case m.busy:
		if m.showTPS && m.liveTPS > 0 {
			return fmt.Sprintf("%.1f tok/s · Ctrl+C stop · Ctrl+R fold", m.liveTPS)
		}
		if len(m.activeTodos) > 0 {
			return "Ctrl+C stop · Alt+S steps · Ctrl+R fold"
		}
		return "Ctrl+C stop · Ctrl+R fold think"
	case len(m.attachments) > 0:
		lbl := "file"
		if len(m.attachments) != 1 {
			lbl = "files"
		}
		return fmt.Sprintf("Enter send (%d %s) · /attach clear", len(m.attachments), lbl)
	case m.findQuery != "":
		return fmt.Sprintf("find:%q · /find clear", truncateStr(m.findQuery, 14))
	case len(m.openTabs) >= 2:
		return fmt.Sprintf("Alt+1–%d tab · Ctrl+N new · /diff", len(m.openTabs))
	case len(m.entries) == 0:
		tips := []string{
			"/ commands · @ files · ! shell · ? help",
			"Ctrl+M model · Alt+T effort · Ctrl+T theme",
			"/connect providers · Ctrl+S sessions",
		}
		idx := 0
		if m.animations {
			idx = (m.animFrame / 36) % len(tips)
		}
		return tips[idx]
	default:
		tips := []string{
			"Ctrl+O tools · /diff · Alt+T effort",
			"/copy · /undo · /timeline jump",
			"/find search · Ctrl+R fold · Ctrl+N new",
		}
		idx := 0
		if m.animations {
			idx = (m.animFrame / 36) % len(tips)
		}
		return tips[idx]
	}
}

func (m *tuiModel) renderDynamicFooter(totalW int) string {
	if totalW < 16 {
		totalW = 16
	}
	dirRaw := shortDisplayDir(m.dir)
	branchSuffix := ""
	if m.branch != "" {
		branchSuffix = ":" + m.branch
	}
	tip := m.dynamicFooterTip()

	dirStyle := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.Bg)
	branchStyle := lipgloss.NewStyle().Foreground(m.pal.Secondary).Background(m.pal.Bg)
	tipStyle := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.Bg)
	padBg := lipgloss.NewStyle().Background(m.pal.Bg)

	// Budget left path so it is always visible even on narrow phones.
	tipW := runewidth.StringWidth(tip)
	fullLeftW := runewidth.StringWidth(dirRaw) + runewidth.StringWidth(branchSuffix)

	showTip := ""
	if totalW >= 36 {
		// Reserve at least 14 cols (or full left width up to 45% of footer) for cwd:branch.
		minLeft := minInt(fullLeftW, maxInt(14, totalW*42/100))
		tipBudget := totalW - minLeft - 2
		if tipBudget >= 10 {
			if tipW > tipBudget {
				showTip = runewidth.Truncate(tip, tipBudget, "…")
			} else {
				showTip = tip
			}
		}
	}
	showTipW := runewidth.StringWidth(showTip)

	leftBudget := totalW - showTipW
	if showTipW > 0 {
		leftBudget -= 2
	}
	if leftBudget < 6 {
		leftBudget = 6
	}

	leftRendered := ""
	if fullLeftW <= leftBudget {
		leftRendered = dirStyle.Render(dirRaw)
		if branchSuffix != "" {
			leftRendered += branchStyle.Render(branchSuffix)
		}
	} else {
		brW := runewidth.StringWidth(branchSuffix)
		if branchSuffix != "" && leftBudget-brW >= 8 {
			leftRendered = dirStyle.Render(truncateMiddle(dirRaw, leftBudget-brW)) + branchStyle.Render(branchSuffix)
		} else {
			leftRendered = dirStyle.Render(truncateMiddle(dirRaw+branchSuffix, leftBudget))
		}
	}

	leftW := lipgloss.Width(leftRendered)
	gap := totalW - leftW - showTipW
	if gap < 0 {
		gap = 0
	}
	row := leftRendered + padBg.Render(strings.Repeat(" ", gap))
	if showTip != "" {
		row += tipStyle.Render(showTip)
	}
	return lipgloss.NewStyle().Background(m.pal.Bg).Padding(0, 1).Render(row)
}
