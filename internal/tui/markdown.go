package tui

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/dzshowrav/dz-harness/internal/assets"
)

var (
	reMDHeading = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reMDTask    = regexp.MustCompile(`^(\s*)[-*+]\s+\[([ xX\-])\]\s+(.*)$`)
	reMDBullet  = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	reMDNum     = regexp.MustCompile(`^(\s*)(\d+[.)])\s+(.*)$`)
	reMDHR      = regexp.MustCompile(`^(\s*[-*_]\s*){3,}$`)
	reMDLink    = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
)

// embeddedSCMQueries returns the list of embedded tree-sitter query files used to guide highlighter metadata.
func embeddedSCMQueries() []string {
	entries, err := assets.Embedded.ReadDir("queries")
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".scm") {
			out = append(out, e.Name())
		}
	}
	return out
}

// osc8Link wraps visible label text in a terminal OSC-8 clickable hyperlink escape sequence.
func osc8Link(label, targetURL string, pal Palette) string {
	styled := lipgloss.NewStyle().Foreground(pal.Secondary).Underline(true).Render(label)
	return "\x1b]8;;" + targetURL + "\x1b\\" + styled + "\x1b]8;;\x1b\\"
}

// renderMarkdown renders assistant prose into styled terminal lines using pure Go.
func renderMarkdown(raw string, width int, pal Palette, findQuery string) string {
	if width < 16 {
		width = 16
	}
	lines := strings.Split(raw, "\n")
	var out []string
	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// Display math block $$ ... $$
		if strings.HasPrefix(trimmed, "$$") {
			if strings.HasSuffix(trimmed, "$$") && len(trimmed) > 4 {
				expr := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
				out = append(out, renderMathExpr(expr, pal, true))
				i++
				continue
			}
			i++
			var mathLines []string
			for i < len(lines) && !strings.HasSuffix(strings.TrimSpace(lines[i]), "$$") {
				mathLines = append(mathLines, lines[i])
				i++
			}
			if i < len(lines) {
				tail := strings.TrimSuffix(strings.TrimSpace(lines[i]), "$$")
				if strings.TrimSpace(tail) != "" {
					mathLines = append(mathLines, tail)
				}
				i++
			}
			out = append(out, renderMathExpr(strings.Join(mathLines, " "), pal, true))
			continue
		}

		// Fenced code block
		if strings.HasPrefix(trimmed, "```") {
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				codeLines = append(codeLines, lines[i])
				i++
			}
			if i < len(lines) {
				i++ // skip closing ```
			}
			out = append(out, renderCodeBlock(lang, strings.Join(codeLines, "\n"), width, pal))
			continue
		}

		// Markdown table (header row + separator row)
		if strings.Contains(trimmed, "|") && i+1 < len(lines) && isTableSep(lines[i+1]) {
			var tblLines []string
			tblLines = append(tblLines, line)
			i += 2
			for i < len(lines) && strings.Contains(strings.TrimSpace(lines[i]), "|") && strings.TrimSpace(lines[i]) != "" {
				tblLines = append(tblLines, lines[i])
				i++
			}
			out = append(out, renderMDTable(tblLines, width, pal))
			continue
		}

		// Horizontal rule
		if reMDHR.MatchString(trimmed) {
			out = append(out, lipgloss.NewStyle().Foreground(pal.Border).Render(strings.Repeat("─", minInt(width, 48))))
			i++
			continue
		}

		// Headings
		if m := reMDHeading.FindStringSubmatch(line); m != nil {
			level := len(m[1])
			txt := renderInlineMD(m[2], pal, findQuery)
			var st lipgloss.Style
			switch level {
			case 1:
				st = lipgloss.NewStyle().Foreground(pal.Primary).Bold(true).Underline(true)
			case 2:
				st = lipgloss.NewStyle().Foreground(pal.Primary).Bold(true)
			default:
				st = lipgloss.NewStyle().Foreground(pal.Secondary).Bold(true)
			}
			out = append(out, st.Render(txt))
			i++
			continue
		}

		// Blockquote
		if strings.HasPrefix(trimmed, ">") {
			qt := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			bar := lipgloss.NewStyle().Foreground(pal.BorderActive).Render("▎ ")
			out = append(out, bar+lipgloss.NewStyle().Foreground(pal.TextMuted).Italic(true).Render(renderInlineMD(qt, pal, findQuery)))
			i++
			continue
		}

		// Task list item
		if m := reMDTask.FindStringSubmatch(line); m != nil {
			mark := "☐"
			col := pal.TextMuted
			switch m[2] {
			case "x", "X":
				mark = "☑"
				col = pal.Success
			case "-":
				mark = "◐"
				col = pal.Warning
			}
			out = append(out, m[1]+lipgloss.NewStyle().Foreground(col).Bold(true).Render(mark)+" "+renderInlineMD(m[3], pal, findQuery))
			i++
			continue
		}

		// Bullet list
		if m := reMDBullet.FindStringSubmatch(line); m != nil {
			out = append(out, m[1]+lipgloss.NewStyle().Foreground(pal.Primary).Render("• ")+renderInlineMD(m[2], pal, findQuery))
			i++
			continue
		}

		// Numbered list
		if m := reMDNum.FindStringSubmatch(line); m != nil {
			out = append(out, m[1]+lipgloss.NewStyle().Foreground(pal.Secondary).Bold(true).Render(m[2])+" "+renderInlineMD(m[3], pal, findQuery))
			i++
			continue
		}

		// Plain line with inline formatting
		if trimmed == "" {
			out = append(out, "")
		} else {
			rendered := renderInlineMD(line, pal, findQuery)
			out = append(out, lipgloss.NewStyle().Foreground(pal.Text).Width(width).Render(rendered))
		}
		i++
	}
	return strings.Join(out, "\n")
}

func isTableSep(line string) bool {
	t := strings.TrimSpace(line)
	if !strings.Contains(t, "-") {
		return false
	}
	for _, r := range t {
		if r != '|' && r != '-' && r != ':' && r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}

func splitTableRow(line string) []string {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")
	parts := strings.Split(t, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func renderMDTable(rows []string, maxW int, pal Palette) string {
	parsed := make([][]string, len(rows))
	cols := 0
	for i, r := range rows {
		cells := splitTableRow(r)
		parsed[i] = cells
		if len(cells) > cols {
			cols = len(cells)
		}
	}
	if cols == 0 {
		return strings.Join(rows, "\n")
	}
	widths := make([]int, cols)
	for _, r := range parsed {
		for c, cell := range r {
			if w := lipgloss.Width(cell); w > widths[c] {
				widths[c] = w
			}
		}
	}
	// Cap column widths gently if table exceeds terminal width
	budget := maxW - (cols*3 + 1)
	if budget < cols*4 {
		budget = cols * 4
	}
	sum := 0
	for _, w := range widths {
		sum += w
	}
	if sum > budget {
		for c := range widths {
			widths[c] = maxInt(4, widths[c]*budget/sum)
		}
	}
	sepColor := lipgloss.NewStyle().Foreground(pal.Border)
	var out []string
	for ri, r := range parsed {
		var cells []string
		for c := 0; c < cols; c++ {
			val := ""
			if c < len(r) {
				val = r[c]
			}
			val = truncateStr(val, widths[c])
			pad := strings.Repeat(" ", maxInt(0, widths[c]-lipgloss.Width(val)))
			if ri == 0 {
				cells = append(cells, lipgloss.NewStyle().Foreground(pal.Primary).Bold(true).Render(val+pad))
			} else {
				cells = append(cells, lipgloss.NewStyle().Foreground(pal.Text).Render(val+pad))
			}
		}
		out = append(out, sepColor.Render("│ ")+strings.Join(cells, sepColor.Render(" │ "))+sepColor.Render(" │"))
		if ri == 0 {
			var segs []string
			for c := 0; c < cols; c++ {
				segs = append(segs, strings.Repeat("─", widths[c]))
			}
			out = append(out, sepColor.Render("├─"+strings.Join(segs, "─┼─")+"─┤"))
		}
	}
	return strings.Join(out, "\n")
}

// renderInlineMD handles inline code, **bold**, *italic*, and search-match highlighting.
func renderInlineMD(line string, pal Palette, findQuery string) string {
	var sb strings.Builder
	rs := []rune(line)
	n := len(rs)
	i := 0
	for i < n {
		// Inline code `...`
		if rs[i] == '`' {
			end := -1
			for j := i + 1; j < n; j++ {
				if rs[j] == '`' {
					end = j
					break
				}
			}
			if end > i {
				code := string(rs[i+1 : end])
				sb.WriteString(lipgloss.NewStyle().Foreground(pal.Warning).Background(pal.BgElement).Render(" " + code + " "))
				i = end + 1
				continue
			}
		}
		// Bold **...**
		if i+1 < n && rs[i] == '*' && rs[i+1] == '*' {
			end := -1
			for j := i + 2; j+1 < n; j++ {
				if rs[j] == '*' && rs[j+1] == '*' {
					end = j
					break
				}
			}
			if end > i+1 {
				inner := highlightQuery(string(rs[i+2:end]), findQuery, pal)
				sb.WriteString(lipgloss.NewStyle().Bold(true).Foreground(pal.Text).Render(inner))
				i = end + 2
				continue
			}
		}
		// Italic *...*
		if rs[i] == '*' && (i+1 < n && rs[i+1] != ' ' && rs[i+1] != '*') {
			end := -1
			for j := i + 1; j < n; j++ {
				if rs[j] == '*' {
					end = j
					break
				}
			}
			if end > i+1 {
				inner := highlightQuery(string(rs[i+1:end]), findQuery, pal)
				sb.WriteString(lipgloss.NewStyle().Italic(true).Foreground(pal.Text).Render(inner))
				i = end + 1
				continue
			}
		}
		// Inline markdown link [label](https://...) -> OSC-8 clickable link
		if rs[i] == '[' {
			rest := string(rs[i:])
			if m := reMDLink.FindStringSubmatchIndex(rest); m != nil && m[0] == 0 {
				label := rest[m[2]:m[3]]
				linkURL := rest[m[4]:m[5]]
				sb.WriteString(osc8Link(label, linkURL, pal))
				i += len([]rune(rest[:m[1]]))
				continue
			}
		}
		// Inline math $...$ (require non-space after opening $ and non-space before closing $)
		if rs[i] == '$' && i+2 < n && rs[i+1] != ' ' && rs[i+1] != '$' {
			end := -1
			for j := i + 1; j < n; j++ {
				if rs[j] == '$' && rs[j-1] != ' ' && rs[j-1] != '\\' {
					end = j
					break
				}
			}
			if end > i+1 {
				expr := string(rs[i+1 : end])
				sb.WriteString(renderMathExpr(expr, pal, false))
				i = end + 1
				continue
			}
		}
		// Collect plain run until next special token
		start := i
		for i < n && rs[i] != '`' && rs[i] != '*' && rs[i] != '[' && rs[i] != '$' {
			i++
		}
		if i == start {
			sb.WriteRune(rs[i])
			i++
			continue
		}
		sb.WriteString(highlightQuery(string(rs[start:i]), findQuery, pal))
	}
	return sb.String()
}

func highlightQuery(text, query string, pal Palette) string {
	if query == "" {
		return text
	}
	lq := strings.ToLower(query)
	lt := strings.ToLower(text)
	if !strings.Contains(lt, lq) {
		return text
	}
	var sb strings.Builder
	hi := lipgloss.NewStyle().Background(pal.Warning).Foreground(pal.Bg).Bold(true)
	for {
		idx := strings.Index(lt, lq)
		if idx < 0 {
			sb.WriteString(text)
			break
		}
		sb.WriteString(text[:idx])
		end := idx + len(query)
		if end > len(text) {
			end = len(text)
		}
		sb.WriteString(hi.Render(text[idx:end]))
		text = text[end:]
		lt = lt[end:]
	}
	return sb.String()
}

var langKeywords = map[string]map[string]bool{
	"go":         kwSet("package", "import", "func", "var", "const", "type", "struct", "interface", "map", "chan", "go", "defer", "return", "if", "else", "for", "range", "switch", "case", "default", "break", "continue", "select", "nil", "true", "false", "error", "string", "int", "bool", "byte", "rune"),
	"js":         kwSet("const", "let", "var", "function", "return", "if", "else", "for", "while", "switch", "case", "break", "continue", "try", "catch", "finally", "throw", "new", "class", "extends", "import", "export", "from", "default", "async", "await", "true", "false", "null", "undefined", "type", "interface"),
	"ts":         kwSet("const", "let", "var", "function", "return", "if", "else", "for", "while", "switch", "case", "break", "continue", "try", "catch", "finally", "throw", "new", "class", "extends", "import", "export", "from", "default", "async", "await", "true", "false", "null", "undefined", "type", "interface", "implements", "readonly", "enum"),
	"py":         kwSet("def", "class", "return", "if", "elif", "else", "for", "while", "in", "not", "and", "or", "import", "from", "as", "try", "except", "finally", "raise", "with", "yield", "lambda", "pass", "break", "continue", "True", "False", "None", "async", "await"),
	"sh":         kwSet("if", "then", "else", "elif", "fi", "for", "do", "done", "while", "case", "esac", "in", "function", "return", "export", "local", "echo", "exit", "true", "false"),
	"rust":       kwSet("fn", "let", "mut", "const", "struct", "enum", "impl", "trait", "pub", "use", "mod", "match", "if", "else", "for", "while", "loop", "return", "async", "await", "where", "true", "false", "Some", "None", "Ok", "Err"),
	"c":          kwSet("int", "char", "float", "double", "void", "long", "short", "unsigned", "struct", "union", "enum", "typedef", "const", "static", "extern", "return", "if", "else", "for", "while", "do", "switch", "case", "break", "continue", "NULL", "true", "false", "include", "define"),
	"sql":        kwSet("SELECT", "FROM", "WHERE", "INSERT", "INTO", "VALUES", "UPDATE", "SET", "DELETE", "CREATE", "TABLE", "DROP", "ALTER", "JOIN", "LEFT", "RIGHT", "INNER", "ON", "GROUP", "BY", "ORDER", "LIMIT", "AND", "OR", "NOT", "NULL", "AS", "PRIMARY", "KEY", "TEXT", "INTEGER", "select", "from", "where", "insert", "update", "delete", "create", "table"),
}

func kwSet(words ...string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

func normalizeLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	switch l {
	case "golang":
		return "go"
	case "javascript", "jsx", "mjs", "cjs":
		return "js"
	case "typescript", "tsx":
		return "ts"
	case "python", "python3":
		return "py"
	case "bash", "zsh", "shell":
		return "sh"
	case "rs":
		return "rust"
	case "cpp", "c++", "cc", "h", "hpp":
		return "c"
	default:
		return l
	}
}

func renderCodeBlock(lang, code string, width int, pal Palette) string {
	norm := normalizeLang(lang)
	if norm == "diff" || norm == "patch" {
		body := renderUnifiedDiff(code, width-4, pal)
		return wrapCodeFrame(lang, body, width, pal)
	}
	kws := langKeywords[norm]
	lines := strings.Split(code, "\n")
	outLines := make([]string, 0, len(lines))
	for _, ln := range lines {
		outLines = append(outLines, highlightCodeLine(ln, norm, kws, pal))
	}
	return wrapCodeFrame(lang, strings.Join(outLines, "\n"), width, pal)
}

func wrapCodeFrame(lang, body string, width int, pal Palette) string {
	hdr := "code"
	if strings.TrimSpace(lang) != "" {
		hdr = strings.TrimSpace(lang)
	}
	headerLine := lipgloss.NewStyle().Foreground(pal.Secondary).Bold(true).Render("  " + hdr)
	boxW := width - 2
	if boxW < 18 {
		boxW = 18
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(pal.Border).
		Background(pal.BgElement).
		Padding(0, 1).
		Width(boxW).
		Render(headerLine + "\n" + body)
}

func highlightCodeLine(line, lang string, kws map[string]bool, pal Palette) string {
	trimmed := strings.TrimSpace(line)
	// Full-line comments
	if (lang == "py" || lang == "sh" || lang == "yaml" || lang == "yml") && strings.HasPrefix(trimmed, "#") {
		return lipgloss.NewStyle().Foreground(pal.TextMuted).Italic(true).Render(line)
	}
	if strings.HasPrefix(trimmed, "//") || (lang == "sql" && strings.HasPrefix(trimmed, "--")) {
		return lipgloss.NewStyle().Foreground(pal.TextMuted).Italic(true).Render(line)
	}
	// JSON / YAML key coloring
	if lang == "json" || lang == "yaml" || lang == "yml" {
		sep := "\":"
		if lang == "yaml" || lang == "yml" {
			sep = ":"
		}
		if idx := strings.Index(line, sep); idx > 0 {
			keyPart := line[:idx+len(sep)-1]
			if lang == "json" {
				open := strings.Index(line, "\"")
				if open >= 0 && open < idx {
					return lipgloss.NewStyle().Foreground(pal.Text).Render(line[:open]) +
						lipgloss.NewStyle().Foreground(pal.Secondary).Render(line[open:idx+1]) +
						highlightTokens(line[idx+1:], nil, pal)
				}
			} else if !strings.Contains(strings.TrimSpace(keyPart), " ") {
				return lipgloss.NewStyle().Foreground(pal.Secondary).Render(keyPart) +
					lipgloss.NewStyle().Foreground(pal.TextMuted).Render(":") +
					highlightTokens(line[idx+1:], langKeywords["py"], pal)
			}
		}
	}
	// HTML / JSX tags
	if (lang == "html" || lang == "xml") && strings.Contains(line, "<") {
		return highlightHTML(line, pal)
	}
	return highlightTokens(line, kws, pal)
}

func highlightHTML(line string, pal Palette) string {
	tagSt := lipgloss.NewStyle().Foreground(pal.Primary)
	attrSt := lipgloss.NewStyle().Foreground(pal.Secondary)
	strSt := lipgloss.NewStyle().Foreground(pal.Success)
	txtSt := lipgloss.NewStyle().Foreground(pal.Text)
	var sb strings.Builder
	rs := []rune(line)
	inTag := false
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == '<' {
			inTag = true
			sb.WriteString(tagSt.Render("<"))
			continue
		}
		if r == '>' {
			inTag = false
			sb.WriteString(tagSt.Render(">"))
			continue
		}
		if inTag && (r == '"' || r == '\'') {
			q := r
			j := i + 1
			for j < len(rs) && rs[j] != q {
				j++
			}
			if j < len(rs) {
				j++
			}
			sb.WriteString(strSt.Render(string(rs[i:j])))
			i = j - 1
			continue
		}
		if inTag && (unicode.IsLetter(r) || r == '/' || r == '-') {
			j := i
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '-' || rs[j] == '_' || rs[j] == '/') {
				j++
			}
			if j < len(rs) && rs[j] == '=' {
				sb.WriteString(attrSt.Render(string(rs[i:j])))
			} else {
				sb.WriteString(tagSt.Render(string(rs[i:j])))
			}
			i = j - 1
			continue
		}
		sb.WriteString(txtSt.Render(string(r)))
	}
	return sb.String()
}

func highlightTokens(line string, kws map[string]bool, pal Palette) string {
	var sb strings.Builder
	rs := []rune(line)
	n := len(rs)
	i := 0
	kwStyle := lipgloss.NewStyle().Foreground(pal.Purple).Bold(true)
	strStyle := lipgloss.NewStyle().Foreground(pal.Success)
	numStyle := lipgloss.NewStyle().Foreground(pal.Warning)
	comStyle := lipgloss.NewStyle().Foreground(pal.TextMuted).Italic(true)
	txtStyle := lipgloss.NewStyle().Foreground(pal.Text)

	for i < n {
		// Trailing // comment
		if rs[i] == '/' && i+1 < n && rs[i+1] == '/' {
			sb.WriteString(comStyle.Render(string(rs[i:])))
			break
		}
		// Strings
		if rs[i] == '"' || rs[i] == '\'' || rs[i] == '`' {
			q := rs[i]
			j := i + 1
			for j < n {
				if rs[j] == '\\' && j+1 < n {
					j += 2
					continue
				}
				if rs[j] == q {
					j++
					break
				}
				j++
			}
			sb.WriteString(strStyle.Render(string(rs[i:j])))
			i = j
			continue
		}
		// Numbers
		if unicode.IsDigit(rs[i]) {
			j := i
			for j < n && (unicode.IsDigit(rs[j]) || rs[j] == '.' || rs[j] == 'x' || rs[j] == 'X' || (rs[j] >= 'a' && rs[j] <= 'f') || (rs[j] >= 'A' && rs[j] <= 'F')) {
				j++
			}
			sb.WriteString(numStyle.Render(string(rs[i:j])))
			i = j
			continue
		}
		// Decorators / annotations (@override, @decorator)
		if rs[i] == '@' && i+1 < n && unicode.IsLetter(rs[i+1]) {
			j := i + 1
			for j < n && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '_' || rs[j] == '.') {
				j++
			}
			sb.WriteString(lipgloss.NewStyle().Foreground(pal.Warning).Render(string(rs[i:j])))
			i = j
			continue
		}
		// Identifiers / keywords / capitalized Types
		if unicode.IsLetter(rs[i]) || rs[i] == '_' {
			j := i
			for j < n && (unicode.IsLetter(rs[j]) || unicode.IsDigit(rs[j]) || rs[j] == '_') {
				j++
			}
			word := string(rs[i:j])
			if kws != nil && kws[word] {
				sb.WriteString(kwStyle.Render(word))
			} else if len(word) > 1 && unicode.IsUpper(rs[i]) {
				sb.WriteString(lipgloss.NewStyle().Foreground(pal.Secondary).Render(word))
			} else {
				sb.WriteString(txtStyle.Render(word))
			}
			i = j
			continue
		}
		sb.WriteString(txtStyle.Render(string(rs[i])))
		i++
	}
	return sb.String()
}

// renderUnifiedDiff colorizes unified git diffs (+, -, @@, diff --git, +++/---).
func renderUnifiedDiff(diff string, maxW int, pal Palette) string {
	trimmed := strings.TrimSpace(diff)
	if trimmed == "" {
		return lipgloss.NewStyle().Foreground(pal.TextMuted).Render("No uncommitted changes.")
	}
	lines := strings.Split(strings.TrimRight(diff, "\n"), "\n")
	out := make([]string, 0, len(lines))
	addSt := lipgloss.NewStyle().Foreground(pal.Success).Background(mixColor(pal.BgPanel, pal.Success, 0.14))
	delSt := lipgloss.NewStyle().Foreground(pal.Error).Background(mixColor(pal.BgPanel, pal.Error, 0.14))
	hunkSt := lipgloss.NewStyle().Foreground(pal.Secondary).Bold(true)
	hdrSt := lipgloss.NewStyle().Foreground(pal.Primary).Bold(true)
	ctxSt := lipgloss.NewStyle().Foreground(pal.TextMuted)

	for _, ln := range lines {
		disp := ln
		if maxW > 8 && lipgloss.Width(disp) > maxW {
			disp = truncateStr(disp, maxW)
		}
		switch {
		case strings.HasPrefix(ln, "diff --git"), strings.HasPrefix(ln, "index "):
			out = append(out, hdrSt.Render(disp))
		case strings.HasPrefix(ln, "+++"), strings.HasPrefix(ln, "---"):
			out = append(out, hdrSt.Render(disp))
		case strings.HasPrefix(ln, "@@"):
			out = append(out, hunkSt.Render(disp))
		case strings.HasPrefix(ln, "+"):
			out = append(out, addSt.Render(disp))
		case strings.HasPrefix(ln, "-"):
			out = append(out, delSt.Render(disp))
		default:
			out = append(out, ctxSt.Render(disp))
		}
	}
	return strings.Join(out, "\n")
}

// renderTodoCard draws a styled checklist card for todowrite tool outputs.
func renderTodoCard(todos []map[string]any, width int, pal Palette) string {
	if len(todos) == 0 {
		return ""
	}
	var lines []string
	lines = append(lines, lipgloss.NewStyle().Foreground(pal.Primary).Bold(true).Render(fmt.Sprintf("Tasks (%d)", len(todos))))
	for _, td := range todos {
		status, _ := td["status"].(string)
		content, _ := td["content"].(string)
		if content == "" {
			continue
		}
		icon := "☐"
		col := pal.TextMuted
		txtSt := lipgloss.NewStyle().Foreground(pal.Text)
		switch status {
		case "completed", "done":
			icon = "☑"
			col = pal.Success
			txtSt = lipgloss.NewStyle().Foreground(pal.TextMuted).Strikethrough(true)
		case "in_progress":
			icon = "◐"
			col = pal.Warning
			txtSt = lipgloss.NewStyle().Foreground(pal.Text).Bold(true)
		}
		lines = append(lines, "  "+lipgloss.NewStyle().Foreground(col).Bold(true).Render(icon)+" "+txtSt.Render(truncateStr(content, maxInt(12, width-10))))
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(pal.BorderActive).
		Background(pal.BgPanel).
		Padding(0, 1).
		Width(maxInt(20, width-2)).
		Render(strings.Join(lines, "\n"))
}
