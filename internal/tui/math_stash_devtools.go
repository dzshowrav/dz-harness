package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/dzshowrav/dz-harness/internal/paths"
)

type stashEntry struct {
	ID        string   `json:"id"`
	Input     string   `json:"input"`
	Files     []string `json:"files,omitempty"`
	Timestamp int64    `json:"timestamp"`
}

type experimentItem struct {
	ID    string
	Title string
	Desc  string
}

var builtinExperiments = []experimentItem{
	{ID: "inlineMath", Title: "Inline Math Rendering", Desc: "Render $...$ and $$...$$ LaTeX equations in Unicode"},
	{ID: "freeModelsOnly", Title: "Free Models Filter (/models)", Desc: "Filter /models dialog to zero-cost / :free models"},
	{ID: "showDevTools", Title: "DevTools Runtime Bar", Desc: "Show live heap MB, goroutines, tabs & MCP telemetry"},
}

var (
	reLatexFrac = regexp.MustCompile(`\\frac\{([^{}]+)\}\{([^{}]+)\}`)
	reLatexSqrt = regexp.MustCompile(`\\sqrt\{([^{}]+)\}`)
	reLatexSup  = regexp.MustCompile(`\^\{([^{}]+)\}|\^([0-9nijk+\-()])`)
	reLatexSub  = regexp.MustCompile(`_\{([^{}]+)\}|_([0-9nijk+\-()])`)
)

var latexSymbols = strings.NewReplacer(
	`\alpha`, "α", `\beta`, "β", `\gamma`, "γ", `\delta`, "δ", `\epsilon`, "ε", `\varepsilon`, "ε",
	`\zeta`, "ζ", `\eta`, "η", `\theta`, "θ", `\iota`, "ι", `\kappa`, "κ", `\lambda`, "λ",
	`\mu`, "μ", `\nu`, "ν", `\xi`, "ξ", `\pi`, "π", `\rho`, "ρ", `\sigma`, "σ", `\tau`, "τ",
	`\phi`, "φ", `\chi`, "χ", `\psi`, "ψ", `\omega`, "ω",
	`\Gamma`, "Γ", `\Delta`, "Δ", `\Theta`, "Θ", `\Lambda`, "Λ", `\Pi`, "Π", `\Sigma`, "Σ", `\Phi`, "Φ", `\Omega`, "Ω",
	`\sum`, "∑", `\prod`, "∏", `\int`, "∫", `\infty`, "∞", `\partial`, "∂", `\nabla`, "∇",
	`\leq`, "≤", `\le`, "≤", `\geq`, "≥", `\ge`, "≥", `\neq`, "≠", `\approx`, "≈", `\equiv`, "≡",
	`\times`, "×", `\cdot`, "·", `\pm`, "±", `\mp`, "∓", `\div`, "÷",
	`\rightarrow`, "→", `\to`, "→", `\leftarrow`, "←", `\Rightarrow`, "⇒", `\iff`, "⇔",
	`\forall`, "∀", `\exists`, "∃", `\in`, "∈", `\notin`, "∉", `\subset`, "⊂", `\subseteq`, "⊆",
	`\cup`, "∪", `\cap`, "∩", `\emptyset`, "∅", `\degree`, "°", `\dots`, "…", `\cdots`, "⋯",
)

var supDigits = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '(': '⁽', ')': '⁾', 'n': 'ⁿ', 'i': 'ⁱ',
}

var subDigits = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '(': '₍', ')': '₎', 'i': 'ᵢ', 'j': 'ⱼ', 'k': 'ₖ', 'n': 'ₙ',
}

func mapScript(s string, table map[rune]rune, prefix string) string {
	var b strings.Builder
	for _, r := range s {
		if mr, ok := table[r]; ok {
			b.WriteRune(mr)
		} else {
			return prefix + s
		}
	}
	return b.String()
}

// renderMathExpr converts LaTeX inline/block expressions into styled Unicode glyphs.
func renderMathExpr(expr string, pal Palette, block bool) string {
	s := strings.TrimSpace(expr)
	for i := 0; i < 3; i++ {
		next := reLatexFrac.ReplaceAllString(s, "($1)/($2)")
		next = reLatexSqrt.ReplaceAllString(next, "√($1)")
		if next == s {
			break
		}
		s = next
	}
	s = latexSymbols.Replace(s)
	s = reLatexSup.ReplaceAllStringFunc(s, func(m string) string {
		sub := reLatexSup.FindStringSubmatch(m)
		arg := sub[1]
		if arg == "" {
			arg = sub[2]
		}
		return mapScript(arg, supDigits, "^")
	})
	s = reLatexSub.ReplaceAllStringFunc(s, func(m string) string {
		sub := reLatexSub.FindStringSubmatch(m)
		arg := sub[1]
		if arg == "" {
			arg = sub[2]
		}
		return mapScript(arg, subDigits, "_")
	})
	st := lipgloss.NewStyle().Foreground(pal.Secondary).Italic(true)
	if block {
		return lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(pal.Border).
			Background(pal.BgElement).
			Padding(0, 1).
			Foreground(pal.Secondary).
			Bold(true).
			Render(s)
	}
	return st.Render(s)
}

func stashFilePath() string {
	g, err := paths.Resolve()
	if err == nil && g.Data != "" {
		return filepath.Join(g.Data, "prompt-stash.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "dz-harness", "prompt-stash.json")
}

func loadStashEntries() []stashEntry {
	raw, err := os.ReadFile(stashFilePath())
	if err != nil {
		return nil
	}
	var out []stashEntry
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func saveStashEntries(items []stashEntry) {
	fp := stashFilePath()
	_ = os.MkdirAll(filepath.Dir(fp), 0o755)
	if len(items) > 50 {
		items = items[len(items)-50:]
	}
	b, _ := json.MarshalIndent(items, "", "  ")
	_ = os.WriteFile(fp, b, 0o600)
}

func formatRelTimeShort(ms int64) string {
	if ms <= 0 {
		return ""
	}
	d := time.Since(time.UnixMilli(ms))
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func (m *tuiModel) saveCurrentDraft() {
	if m.sessionID == "" {
		return
	}
	if m.draftBySession == nil {
		m.draftBySession = map[string]string{}
	}
	m.draftBySession[m.sessionID] = m.input.Value()
}

func (m *tuiModel) restoreSessionDraft(sid string) {
	if sid == "" || m.draftBySession == nil {
		return
	}
	if draft, ok := m.draftBySession[sid]; ok {
		m.input.SetValue(draft)
	} else {
		m.input.SetValue("")
	}
}

func (m *tuiModel) stashCurrentPrompt(cmds *[]tea.Cmd) bool {
	txt := strings.TrimSpace(m.input.Value())
	if txt == "" && len(m.attachments) == 0 {
		return false
	}
	items := loadStashEntries()
	items = append(items, stashEntry{
		ID:        fmt.Sprintf("sth_%d", time.Now().UnixNano()),
		Input:     m.input.Value(),
		Files:     append([]string{}, m.attachments...),
		Timestamp: time.Now().UnixMilli(),
	})
	saveStashEntries(items)
	m.stashEntries = items
	m.input.SetValue("")
	m.attachments = nil
	m.resizeLayout()
	if cmds != nil {
		*cmds = append(*cmds, m.setToast(fmt.Sprintf("Stashed draft (%d saved)", len(items))))
	}
	return true
}

func (m *tuiModel) renderDevToolsBar(w int) string {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	allocMB := float64(ms.Alloc) / (1024 * 1024)
	info := fmt.Sprintf(
		"DEVTOOLS  heap:%.1fMB  goroutines:%d  tabs:%d  mcp:%d  mouse:%v  variant:%s",
		allocMB,
		runtime.NumGoroutine(),
		len(m.openTabs),
		len(m.mcps),
		m.mouseEnabled,
		m.currentVariantLabel(),
	)
	return lipgloss.NewStyle().
		Background(m.pal.BgElement).
		Foreground(m.pal.Secondary).
		Padding(0, 1).
		Width(w).
		Render(truncateStr(info, maxInt(16, w-2)))
}

func (m *tuiModel) renderMediaModal() string {
	modalW := minInt(88, maxInt(36, m.width-4))
	zoom := m.mediaZoom
	if zoom < 1 {
		zoom = 1
	}
	maxCols := minInt(modalW-6, 36*zoom)
	maxRows := maxInt(8, minInt(m.height-10, 14*zoom))
	var rendered string
	var metaLine string
	if m.mediaPath == "" {
		rendered = "(no media file selected)"
	} else {
		raw, err := os.ReadFile(m.mediaPath)
		if err != nil {
			rendered = "Error reading file: " + err.Error()
		} else {
			metaLine = fmt.Sprintf("%s  •  %s  •  zoom %dx", filepath.Base(m.mediaPath), formatBytesShort(len(raw)), zoom)
			rendered = renderImageHalfBlocks(raw, maxCols, maxRows)
			if rendered == "" {
				rendered = "Unable to decode raster image (PNG/JPEG/GIF/WEBP)"
			}
		}
	}
	title := "Media Preview"
	if metaLine != "" {
		title += " — " + metaLine
	}
	return renderInfoModal(title, rendered, "+/- zoom  •  0 reset  •  Esc close", modalW, m.pal)
}

func (m *tuiModel) handleMediaKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "enter", "ctrl+c":
		m.overlay = overlayNone
		m.input.Focus()
	case "+", "=":
		if m.mediaZoom < 3 {
			m.mediaZoom++
		}
	case "-", "_":
		if m.mediaZoom > 1 {
			m.mediaZoom--
		}
	case "0":
		m.mediaZoom = 1
	}
	return nil
}
