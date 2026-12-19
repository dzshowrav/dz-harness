package tui

import (
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

type promptSnapshot struct {
	runes  []rune
	cursor int
}

// promptEditor is a pure-Go multi-line word-wrapping input tailored to Termux & DZ HARNESS's prompt box.
// Unlike bubbles/textinput, it never misinterprets multi-rune commits (e.g. Android Gboard "right") as keybinds.
type promptEditor struct {
	runes       []rune
	cursor      int
	width       int
	maxLines    int
	scroll      int
	placeholder string
	focused     bool

	undoStack  []promptSnapshot
	history    []string
	historyIdx int    // -1 when editing live draft
	draft      string // saved draft while browsing history
}

func newPromptEditor(placeholder string) promptEditor {
	return promptEditor{
		width:       60,
		maxLines:    6,
		placeholder: placeholder,
		focused:     true,
		historyIdx:  -1,
	}
}

func (p *promptEditor) pushUndo() {
	cp := make([]rune, len(p.runes))
	copy(cp, p.runes)
	if len(p.undoStack) >= 64 {
		p.undoStack = p.undoStack[1:]
	}
	p.undoStack = append(p.undoStack, promptSnapshot{runes: cp, cursor: p.cursor})
}

func (p *promptEditor) Undo() bool {
	if len(p.undoStack) == 0 {
		return false
	}
	last := p.undoStack[len(p.undoStack)-1]
	p.undoStack = p.undoStack[:len(p.undoStack)-1]
	p.runes = last.runes
	p.cursor = last.cursor
	if p.cursor > len(p.runes) {
		p.cursor = len(p.runes)
	}
	return true
}

func (p *promptEditor) AddHistory(entry string) {
	e := strings.TrimSpace(entry)
	if e == "" {
		return
	}
	if len(p.history) == 0 || p.history[len(p.history)-1] != e {
		if len(p.history) >= 100 {
			p.history = p.history[1:]
		}
		p.history = append(p.history, e)
	}
	p.historyIdx = -1
	p.draft = ""
}

func (p *promptEditor) HistoryPrev() bool {
	if len(p.history) == 0 {
		return false
	}
	if p.historyIdx == -1 {
		p.draft = string(p.runes)
		p.historyIdx = len(p.history) - 1
	} else if p.historyIdx > 0 {
		p.historyIdx--
	} else {
		return false
	}
	p.runes = []rune(p.history[p.historyIdx])
	p.cursor = len(p.runes)
	return true
}

func (p *promptEditor) HistoryNext() bool {
	if p.historyIdx == -1 {
		return false
	}
	if p.historyIdx < len(p.history)-1 {
		p.historyIdx++
		p.runes = []rune(p.history[p.historyIdx])
	} else {
		p.historyIdx = -1
		p.runes = []rune(p.draft)
		p.draft = ""
	}
	p.cursor = len(p.runes)
	return true
}

func (p *promptEditor) Value() string {
	return string(p.runes)
}

func (p *promptEditor) SetValue(s string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	p.runes = []rune(s)
	if p.cursor > len(p.runes) {
		p.cursor = len(p.runes)
	}
	if p.cursor < 0 {
		p.cursor = 0
	}
}

func (p *promptEditor) Position() int {
	return p.cursor
}

func (p *promptEditor) SetCursor(pos int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(p.runes) {
		pos = len(p.runes)
	}
	p.cursor = pos
}

func (p *promptEditor) CursorEnd() {
	p.cursor = len(p.runes)
}

func (p *promptEditor) Focus() {
	p.focused = true
}

func (p *promptEditor) Blur() {
	p.focused = false
}

func (p *promptEditor) InsertRunes(rs []rune) {
	if len(rs) == 0 {
		return
	}
	// Normalize CRLF/CR to LF inside pasted text.
	clean := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\r' {
			clean = append(clean, '\n')
			if i+1 < len(rs) && rs[i+1] == '\n' {
				i++
			}
			continue
		}
		if rs[i] == '\t' {
			clean = append(clean, ' ', ' ')
			continue
		}
		clean = append(clean, rs[i])
	}
	if len(clean) == 0 {
		return
	}
	p.pushUndo()
	next := make([]rune, 0, len(p.runes)+len(clean))
	next = append(next, p.runes[:p.cursor]...)
	next = append(next, clean...)
	next = append(next, p.runes[p.cursor:]...)
	p.runes = next
	p.cursor += len(clean)
}

func (p *promptEditor) Update(msg tea.KeyMsg) bool {
	switch msg.Type {
	case tea.KeyRunes:
		if msg.Alt {
			return false
		}
		p.InsertRunes(msg.Runes)
		return true
	case tea.KeySpace:
		p.InsertRunes([]rune{' '})
		return true
	case tea.KeyEnter:
		if msg.Alt {
			p.InsertRunes([]rune{'\n'})
			return true
		}
		return false
	case tea.KeyCtrlZ:
		return p.Undo()
	case tea.KeyBackspace, tea.KeyCtrlH:
		if p.cursor > 0 {
			p.pushUndo()
			p.runes = append(p.runes[:p.cursor-1], p.runes[p.cursor:]...)
			p.cursor--
			return true
		}
		return false
	case tea.KeyDelete, tea.KeyCtrlD:
		if p.cursor < len(p.runes) {
			p.pushUndo()
			p.runes = append(p.runes[:p.cursor], p.runes[p.cursor+1:]...)
			return true
		}
		return false
	case tea.KeyLeft, tea.KeyCtrlB:
		if p.cursor > 0 {
			p.cursor--
		}
		return false
	case tea.KeyRight, tea.KeyCtrlF:
		if p.cursor < len(p.runes) {
			p.cursor++
		}
		return false
	case tea.KeyHome, tea.KeyCtrlA:
		for p.cursor > 0 && p.runes[p.cursor-1] != '\n' {
			p.cursor--
		}
		return false
	case tea.KeyEnd, tea.KeyCtrlE:
		for p.cursor < len(p.runes) && p.runes[p.cursor] != '\n' {
			p.cursor++
		}
		return false
	case tea.KeyCtrlW:
		if p.cursor == 0 {
			return false
		}
		p.pushUndo()
		end := p.cursor
		for p.cursor > 0 && unicode.IsSpace(p.runes[p.cursor-1]) {
			p.cursor--
		}
		for p.cursor > 0 && !unicode.IsSpace(p.runes[p.cursor-1]) {
			p.cursor--
		}
		p.runes = append(p.runes[:p.cursor], p.runes[end:]...)
		return true
	case tea.KeyCtrlU:
		if p.cursor == 0 {
			return false
		}
		p.pushUndo()
		start := p.cursor
		for start > 0 && p.runes[start-1] != '\n' {
			start--
		}
		if start == p.cursor && start > 0 {
			start--
		}
		p.runes = append(p.runes[:start], p.runes[p.cursor:]...)
		p.cursor = start
		return true
	case tea.KeyCtrlK:
		p.pushUndo()
		end := p.cursor
		for end < len(p.runes) && p.runes[end] != '\n' {
			end++
		}
		if end == p.cursor && end < len(p.runes) {
			end++
		}
		p.runes = append(p.runes[:p.cursor], p.runes[end:]...)
		return true
	case tea.KeyUp:
		lines := p.wrapLines()
		li, _ := p.cursorLineCol(lines)
		if li == 0 && p.HistoryPrev() {
			return true
		}
		p.moveVertical(-1)
		return false
	case tea.KeyDown:
		lines := p.wrapLines()
		li, _ := p.cursorLineCol(lines)
		if li == len(lines)-1 && p.HistoryNext() {
			return true
		}
		p.moveVertical(1)
		return false
	}
	return false
}

type wrappedLine struct {
	start int // inclusive rune index
	end   int // exclusive rune index (does not include '\n')
	hasNL bool
}

func (p *promptEditor) wrapLines() []wrappedLine {
	w := p.width
	if w < 10 {
		w = 10
	}
	// Reserve 1 column for block cursor at end of a full line.
	maxCol := w - 1
	if maxCol < 4 {
		maxCol = 4
	}
	var lines []wrappedLine
	start := 0
	col := 0
	lastSpace := -1
	for i := 0; i < len(p.runes); i++ {
		r := p.runes[i]
		if r == '\n' {
			lines = append(lines, wrappedLine{start: start, end: i, hasNL: true})
			start = i + 1
			col = 0
			lastSpace = -1
			continue
		}
		rw := runewidth.RuneWidth(r)
		if rw < 0 {
			rw = 0
		}
		if col+rw > maxCol && i > start {
			if lastSpace > start {
				lines = append(lines, wrappedLine{start: start, end: lastSpace})
				start = lastSpace + 1
				// Recompute col from new start to i.
				col = 0
				for j := start; j < i; j++ {
					col += runewidth.RuneWidth(p.runes[j])
				}
				lastSpace = -1
			} else {
				lines = append(lines, wrappedLine{start: start, end: i})
				start = i
				col = 0
			}
		}
		if r == ' ' {
			lastSpace = i
		}
		col += rw
	}
	lines = append(lines, wrappedLine{start: start, end: len(p.runes)})
	return lines
}

func (p *promptEditor) cursorLineCol(lines []wrappedLine) (int, int) {
	for idx, ln := range lines {
		if p.cursor >= ln.start && p.cursor <= ln.end {
			// If wrapped without newline and cursor sits on next line's start, prefer next line.
			if p.cursor == ln.end && !ln.hasNL && idx+1 < len(lines) && p.cursor == lines[idx+1].start {
				return idx + 1, 0
			}
			col := 0
			for i := ln.start; i < p.cursor; i++ {
				col += runewidth.RuneWidth(p.runes[i])
			}
			return idx, col
		}
	}
	last := len(lines) - 1
	return last, 0
}

func (p *promptEditor) moveVertical(delta int) {
	lines := p.wrapLines()
	if len(lines) <= 1 {
		return
	}
	li, col := p.cursorLineCol(lines)
	target := li + delta
	if target < 0 {
		target = 0
	}
	if target >= len(lines) {
		target = len(lines) - 1
	}
	if target == li {
		return
	}
	ln := lines[target]
	curCol := 0
	pos := ln.start
	for pos < ln.end {
		rw := runewidth.RuneWidth(p.runes[pos])
		if curCol+rw > col {
			break
		}
		curCol += rw
		pos++
	}
	p.cursor = pos
}

func (p *promptEditor) visibleHeight() int {
	lines := p.wrapLines()
	n := len(lines)
	if n < 1 {
		n = 1
	}
	maxL := p.maxLines
	if maxL < 1 {
		maxL = 1
	}
	if n > maxL {
		n = maxL
	}
	return n
}

func (p *promptEditor) scrollIndicators() (hasAbove, hasBelow bool) {
	lines := p.wrapLines()
	maxL := p.maxLines
	if maxL < 1 {
		maxL = 1
	}
	if len(lines) <= maxL {
		return false, false
	}
	return p.scroll > 0, p.scroll+maxL < len(lines)
}

func (p *promptEditor) renderLines(pal Palette, accent lipgloss.Color) []string {
	w := p.width
	if w < 10 {
		w = 10
	}
	textStyle := lipgloss.NewStyle().Foreground(pal.Text).Background(pal.BgElement)
	mutedStyle := lipgloss.NewStyle().Foreground(pal.TextMuted).Background(pal.BgElement)
	curStyle := lipgloss.NewStyle().Foreground(pal.Bg).Background(accent)
	padStyle := lipgloss.NewStyle().Background(pal.BgElement)

	if len(p.runes) == 0 {
		ph := p.placeholder
		maxPh := w - 2
		if maxPh < 1 {
			maxPh = 1
		}
		if runewidth.StringWidth(ph) > maxPh {
			ph = runewidth.Truncate(ph, maxPh, "…")
		}
		var b strings.Builder
		if p.focused {
			b.WriteString(curStyle.Render(" "))
			if ph != "" {
				b.WriteString(mutedStyle.Render(ph))
			}
			used := 1 + runewidth.StringWidth(ph)
			if used < w {
				b.WriteString(padStyle.Render(strings.Repeat(" ", w-used)))
			}
		} else {
			b.WriteString(mutedStyle.Render(ph))
			used := runewidth.StringWidth(ph)
			if used < w {
				b.WriteString(padStyle.Render(strings.Repeat(" ", w-used)))
			}
		}
		return []string{b.String()}
	}

	lines := p.wrapLines()
	curLine, _ := p.cursorLineCol(lines)
	maxL := p.maxLines
	if maxL < 1 {
		maxL = 1
	}
	if curLine < p.scroll {
		p.scroll = curLine
	}
	if curLine >= p.scroll+maxL {
		p.scroll = curLine - maxL + 1
	}
	if p.scroll > maxInt(0, len(lines)-maxL) {
		p.scroll = maxInt(0, len(lines)-maxL)
	}
	end := minInt(len(lines), p.scroll+maxL)

	out := make([]string, 0, end-p.scroll)
	for li := p.scroll; li < end; li++ {
		ln := lines[li]
		var b strings.Builder
		used := 0
		if p.focused && li == curLine {
			// Split into before-cursor, cursor-char, after-cursor.
			cPos := p.cursor
			if cPos < ln.start {
				cPos = ln.start
			}
			if cPos > ln.end {
				cPos = ln.end
			}
			before := string(p.runes[ln.start:cPos])
			if before != "" {
				b.WriteString(textStyle.Render(before))
				used += runewidth.StringWidth(before)
			}
			if cPos < ln.end {
				ch := string(p.runes[cPos])
				b.WriteString(curStyle.Render(ch))
				used += runewidth.StringWidth(ch)
				after := string(p.runes[cPos+1 : ln.end])
				if after != "" {
					b.WriteString(textStyle.Render(after))
					used += runewidth.StringWidth(after)
				}
			} else {
				b.WriteString(curStyle.Render(" "))
				used += 1
			}
		} else {
			txt := string(p.runes[ln.start:ln.end])
			if txt != "" {
				b.WriteString(textStyle.Render(txt))
				used += runewidth.StringWidth(txt)
			}
		}
		if used < w {
			b.WriteString(padStyle.Render(strings.Repeat(" ", w-used)))
		}
		out = append(out, b.String())
	}
	return out
}
