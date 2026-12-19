package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// readSystemClipboard reads text from Termux or desktop clipboard utilities.
func readSystemClipboard() (string, error) {
	candidates := [][]string{
		{"termux-clipboard-get"},
		{"wl-paste", "-n"},
		{"xclip", "-o", "-selection", "clipboard"},
		{"pbpaste"},
	}
	for _, c := range candidates {
		if p, err := exec.LookPath(c[0]); err == nil {
			out, err := exec.Command(p, c[1:]...).Output()
			if err == nil {
				return string(out), nil
			}
		}
	}
	return "", fmt.Errorf("no clipboard tool found (install termux-api for termux-clipboard-get)")
}

// parseImagePathIfExists detects whether pasted clipboard text points to an existing local image file.
func parseImagePathIfExists(raw string, baseDir string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, `"'`)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return ""
	}
	if detectImageMIME(s) == "" {
		return ""
	}
	cand := s
	if !filepath.IsAbs(cand) && baseDir != "" {
		cand = filepath.Join(baseDir, cand)
	}
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

// toolDiffSummary extracts a compact (+add/-del) summary and optional unified diff preview for edit/multiedit/write/patch tools.
func toolDiffSummary(name, rawInput string, maxW int, pal Palette, expanded bool) (badge string, body string) {
	if rawInput == "" {
		return "", ""
	}
	var inp map[string]any
	if json.Unmarshal([]byte(rawInput), &inp) != nil {
		return "", ""
	}
	var diffLines []string
	added, removed := 0, 0
	appendBlock := func(prefix, text string) {
		for _, ln := range strings.Split(text, "\n") {
			if prefix == "+" {
				added++
			} else if prefix == "-" {
				removed++
			}
			diffLines = append(diffLines, prefix+ln)
		}
	}
	switch name {
	case "edit":
		oldS, _ := inp["oldString"].(string)
		if oldS == "" {
			oldS, _ = inp["old_string"].(string)
		}
		newS, _ := inp["newString"].(string)
		if newS == "" {
			newS, _ = inp["new_string"].(string)
		}
		if oldS != "" || newS != "" {
			fp, _ := inp["filePath"].(string)
			if fp == "" {
				fp, _ = inp["path"].(string)
			}
			if fp != "" {
				diffLines = append(diffLines, "--- "+fp, "+++ "+fp)
			}
			if oldS != "" {
				appendBlock("-", oldS)
			}
			if newS != "" {
				appendBlock("+", newS)
			}
		}
	case "multiedit":
		if arr, ok := inp["edits"].([]any); ok {
			for idx, it := range arr {
				m, ok := it.(map[string]any)
				if !ok {
					continue
				}
				oldS, _ := m["oldString"].(string)
				newS, _ := m["newString"].(string)
				diffLines = append(diffLines, fmt.Sprintf("@@ edit %d @@", idx+1))
				if oldS != "" {
					appendBlock("-", oldS)
				}
				if newS != "" {
					appendBlock("+", newS)
				}
			}
		}
	case "write":
		content, _ := inp["content"].(string)
		if content != "" {
			fp, _ := inp["filePath"].(string)
			if fp == "" {
				fp, _ = inp["path"].(string)
			}
			if fp != "" {
				diffLines = append(diffLines, "+++ "+fp)
			}
			lines := strings.Split(content, "\n")
			if len(lines) > 12 {
				added += len(lines)
				for _, ln := range lines[:12] {
					diffLines = append(diffLines, "+"+ln)
				}
				diffLines = append(diffLines, fmt.Sprintf("... (%d more lines)", len(lines)-12))
			} else {
				appendBlock("+", content)
			}
		}
	case "patch", "apply_patch":
		pt, _ := inp["patchText"].(string)
		if pt == "" {
			pt, _ = inp["patch"].(string)
		}
		if pt != "" {
			for _, ln := range strings.Split(pt, "\n") {
				if strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++") {
					added++
				} else if strings.HasPrefix(ln, "-") && !strings.HasPrefix(ln, "---") {
					removed++
				}
				diffLines = append(diffLines, ln)
			}
		}
	default:
		return "", ""
	}
	if len(diffLines) == 0 {
		return "", ""
	}
	badge = lipgloss.NewStyle().Foreground(pal.Success).Render(fmt.Sprintf("+%d", added)) +
		lipgloss.NewStyle().Foreground(pal.TextMuted).Render("/") +
		lipgloss.NewStyle().Foreground(pal.Error).Render(fmt.Sprintf("-%d", removed))
	if !expanded {
		return badge, ""
	}
	limit := minInt(len(diffLines), 24)
	rendered := renderUnifiedDiff(strings.Join(diffLines[:limit], "\n"), maxInt(20, maxW), pal)
	if len(diffLines) > limit {
		rendered += "\n" + lipgloss.NewStyle().Foreground(pal.TextMuted).Render(fmt.Sprintf("… %d more lines (run /diff for full view)", len(diffLines)-limit))
	}
	return badge, rendered
}

func renderScrollLockBadge(width int, pal Palette) string {
	pill := lipgloss.NewStyle().
		Background(pal.BgElement).
		Foreground(pal.Primary).
		Bold(true).
		Padding(0, 1).
		Render("↓ Latest (Alt+G)")
	return lipgloss.PlaceHorizontal(maxInt(20, width), lipgloss.Right, pill)
}

func loadStringSet(cfg map[string]any, key string) map[string]bool {
	out := map[string]bool{}
	if arr, ok := cfg[key].([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok && s != "" {
				out[s] = true
			}
		}
	}
	return out
}

func saveStringSetSlice(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		if v && k != "" {
			out = append(out, k)
		}
	}
	return out
}

func (m *tuiModel) connectedProviderSet() map[string]bool {
	out := map[string]bool{}
	for _, ig := range m.effectiveIntegrations() {
		if len(ig.Connections) > 0 || ig.Custom {
			out[ig.ID] = true
		}
	}
	return out
}
