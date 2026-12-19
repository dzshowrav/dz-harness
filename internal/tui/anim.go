package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// SpinnerPreset defines one of the 13 built-in DZ HARNESS animation spinners.
type SpinnerPreset struct {
	Name     string
	Interval time.Duration
	Frames   []string
	Levels   []float64 // optional per-frame alpha intensity (0..1)
}

var spinnerPresets = []SpinnerPreset{
	{
		Name:     "block-soft-slide",
		Interval: 80 * time.Millisecond,
		Frames: []string{
			"■◧▪···", "·■◧▪··", "··■◧▪·", "···■◧▪",
			"····■◧", "·····■", "····◨■", "···▪◨■",
			"··▪◨■·", "·▪◨■··", "▪◨■···", "■·····",
		},
	},
	{
		Name:     "block-soft-sweep",
		Interval: 75 * time.Millisecond,
		Frames: []string{
			"█▓▒░  ", "▒█▓▒░ ", "░▒█▓▒░", " ░▒█▓▒",
			"  ░▒█▓", "   ░▒█", "  ░▒▓█", " ░▒▓█▒",
			"░▒▓█▒░", "▒▓█▒░ ", "▓█▒░  ", "█▒░   ",
		},
	},
	{
		Name:     "block-low-comet",
		Interval: 70 * time.Millisecond,
		Frames: []string{
			"▁▁▂▃▄▅", "▁▂▃▄▅▆", "▂▃▄▅▆▇", "▃▄▅▆▇█",
			"▄▅▆▇█▇", "▅▆▇█▇▆", "▆▇█▇▆▅", "▇█▇▆▅▄",
			"█▇▆▅▄▃", "▇▆▅▄▃▂", "▆▅▄▃▂▁", "▅▄▃▂▁▁",
		},
	},
	{
		Name:     "block-low-duet",
		Interval: 80 * time.Millisecond,
		Frames: []string{
			"■····■", "·■··■·", "··■■··", "··■■··",
			"·■··■·", "■····■", "◨····◧", "·◨··◧·",
		},
	},
	{
		Name:     "block-shuttle",
		Interval: 70 * time.Millisecond,
		Frames: []string{
			"■■····", "·■■···", "··■■··", "···■■·",
			"····■■", "···■■·", "··■■··", "·■■···",
		},
	},
	{
		Name:     "block-bridge",
		Interval: 90 * time.Millisecond,
		Frames: []string{
			"▁▁▁▁▁▁", "▂▁▁▁▁▂", "▃▂▁▁▂▃", "▄▃▂▂▃▄",
			"▅▄▃▃▄▅", "▆▅▄▄▅▆", "▇▆▅▅▆▇", "█▇▆▆▇█",
			"▇▆▅▅▆▇", "▆▅▄▄▅▆", "▅▄▃▃▄▅", "▄▃▂▂▃▄",
		},
	},
	{
		Name:     "block-squeeze",
		Interval: 85 * time.Millisecond,
		Frames: []string{
			"▏    ▕", "▎   ▕", "▌  ▐", "▊ ▐",
			"██", "▊ ▐", "▌  ▐", "▎   ▕",
		},
	},
	{
		Name:     "small-toggle",
		Interval: 110 * time.Millisecond,
		Frames:   []string{"▪▫▪", "▫▪▫", "▪▪▫", "▫▪▪"},
		Levels:   []float64{1.0, 0.7, 0.9, 0.65},
	},
	{
		Name:     "square-toggle",
		Interval: 90 * time.Millisecond,
		Frames:   []string{"◰", "◳", "◲", "◱"},
		Levels:   []float64{1.0, 0.85, 0.7, 0.85},
	},
	{
		Name:     "grow-shrink",
		Interval: 80 * time.Millisecond,
		Frames:   []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█", "▇", "▆", "▅", "▄", "▃", "▂"},
	},
	{
		Name:     "quadrant-orbit",
		Interval: 85 * time.Millisecond,
		Frames:   []string{"▘", "▝", "▗", "▖", "▚", "▞"},
	},
	{
		Name:     "density-wave",
		Interval: 80 * time.Millisecond,
		Frames: []string{
			"░▒▓█▓▒░", "▒▓█▓▒░░", "▓█▓▒░░▒", "█▓▒░░▒▓",
			"▓▒░░▒▓█", "▒░░▒▓█▓", "░░▒▓█▓▒",
		},
	},
	{
		Name:     "braille",
		Interval: 80 * time.Millisecond,
		Frames:   []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
	},
}

// SpinnerNames returns all available spinner preset names in order.
func SpinnerNames() []string {
	out := make([]string, len(spinnerPresets))
	for i, p := range spinnerPresets {
		out[i] = p.Name
	}
	return out
}

func getSpinnerPreset(name string) SpinnerPreset {
	for _, p := range spinnerPresets {
		if p.Name == name {
			return p
		}
	}
	return spinnerPresets[0]
}

// parseHexRGB converts "#rrggbb" or "#rgb" into RGB components. Returns (0,0,0,false) on invalid input.
func parseHexRGB(c lipgloss.Color) (int, int, int, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(string(c)), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	r, err1 := strconv.ParseInt(s[0:2], 16, 32)
	g, err2 := strconv.ParseInt(s[2:4], 16, 32)
	b, err3 := strconv.ParseInt(s[4:6], 16, 32)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return int(r), int(g), int(b), true
}

// mixColor linearly blends color a toward b by factor t in [0, 1].
func mixColor(a, b lipgloss.Color, t float64) lipgloss.Color {
	if t <= 0 {
		return a
	}
	if t >= 1 {
		return b
	}
	ar, ag, ab, ok1 := parseHexRGB(a)
	br, bg, bb, ok2 := parseHexRGB(b)
	if !ok1 || !ok2 {
		if t >= 0.5 {
			return b
		}
		return a
	}
	r := int(math.Round(float64(ar) + (float64(br)-float64(ar))*t))
	g := int(math.Round(float64(ag) + (float64(bg)-float64(ag))*t))
	bl := int(math.Round(float64(ab) + (float64(bb)-float64(ab))*t))
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", clampByte(r), clampByte(g), clampByte(bl)))
}

func clampByte(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// renderBlockSpinner renders a single frame of the selected spinner preset with RGB trail blending.
func renderBlockSpinner(name string, frame int, pal Palette, enabled bool) string {
	p := getSpinnerPreset(name)
	if !enabled {
		return lipgloss.NewStyle().Foreground(pal.Primary).Render(p.Frames[0])
	}
	idx := frame % len(p.Frames)
	if idx < 0 {
		idx = -idx
	}
	raw := p.Frames[idx]
	runes := []rune(raw)
	if len(runes) <= 1 {
		alpha := 1.0
		if len(p.Levels) > 0 {
			alpha = p.Levels[idx%len(p.Levels)]
		}
		col := mixColor(pal.BgPanel, pal.Primary, alpha)
		return lipgloss.NewStyle().Foreground(col).Render(raw)
	}
	var sb strings.Builder
	for i, r := range runes {
		switch r {
		case ' ', '·':
			sb.WriteString(lipgloss.NewStyle().Foreground(mixColor(pal.BgPanel, pal.TextMuted, 0.35)).Render(string(r)))
		case '░', '▁', '▂', '▏', '▕':
			sb.WriteString(lipgloss.NewStyle().Foreground(mixColor(pal.BgPanel, pal.Primary, 0.45)).Render(string(r)))
		case '▒', '▃', '▄', '▪', '▫':
			sb.WriteString(lipgloss.NewStyle().Foreground(mixColor(pal.BgPanel, pal.Primary, 0.72)).Render(string(r)))
		case '▓', '▅', '▆', '◧', '◨':
			sb.WriteString(lipgloss.NewStyle().Foreground(mixColor(pal.Primary, pal.Text, 0.15)).Render(string(r)))
		default:
			wave := 0.75 + 0.25*math.Sin(float64(frame+i)*0.7)
			col := mixColor(pal.Primary, lipgloss.Color("#ffffff"), (wave-0.75)*1.6)
			sb.WriteString(lipgloss.NewStyle().Foreground(col).Bold(true).Render(string(r)))
		}
	}
	return sb.String()
}

// renderShimmerText applies a traveling highlight gradient across text characters.
func renderShimmerText(text string, frame int, base, highlight lipgloss.Color, enabled bool) string {
	if !enabled {
		return lipgloss.NewStyle().Foreground(base).Render(text)
	}
	rs := []rune(text)
	if len(rs) == 0 {
		return ""
	}
	period := len(rs) + 8
	head := frame % period
	var sb strings.Builder
	for i, r := range rs {
		dist := math.Abs(float64(i - head))
		t := 0.0
		if dist < 4.0 {
			t = 1.0 - dist/4.0
			t = t * t
		}
		col := mixColor(base, highlight, t)
		sb.WriteString(lipgloss.NewStyle().Foreground(col).Render(string(r)))
	}
	return sb.String()
}

// renderShimmerBorderGlyph returns a styled border glyph ('╻', '┃', '╹') with a continuous traveling glow while busy.
func renderShimmerBorderGlyph(glyph string, row, totalRows, frame int, accent, dim lipgloss.Color, busy, enabled bool) string {
	if !busy || !enabled {
		return lipgloss.NewStyle().Foreground(accent).Render(glyph)
	}
	if totalRows < 1 {
		totalRows = 1
	}
	phase := float64(frame)*0.35 + float64(row)*0.85
	wave := 0.3 + 0.7*(0.5+0.5*math.Sin(phase))
	col := mixColor(dim, accent, wave)
	return lipgloss.NewStyle().Foreground(col).Render(glyph)
}

// renderShimmerBorderLine returns a styled left border rune ('┃') with a traveling glow while busy.
func renderShimmerBorderLine(row, totalRows, frame int, accent, dim lipgloss.Color, busy, enabled bool) string {
	return renderShimmerBorderGlyph("┃", row, totalRows, frame, accent, dim, busy, enabled)
}

// renderAnimatedLogo adds a subtle pulsing orange shimmer to the home logo when animations are enabled.
func renderAnimatedLogo(pal Palette, mini bool, frame int, enabled bool) string {
	if !enabled {
		return renderLogo(pal, mini)
	}
	grid := dzLogoFull
	if mini {
		grid = dzLogoMini
	}
	glow := 0.5 + 0.5*math.Sin(float64(frame)*0.18)
	orangeHi := mixColor(brandOrange, lipgloss.Color("#ff9b42"), glow*0.42)
	rows := make([]string, 0, len(grid)/2)
	for y := 0; y+1 < len(grid); y += 2 {
		top, bot := grid[y], grid[y+1]
		var line strings.Builder
		for x := 0; x < len(top) && x < len(bot); x++ {
			diag := float64(x+y) / float64(len(top)+len(grid))
			sweep := math.Abs(diag - math.Mod(float64(frame)*0.03, 1.4) + 0.2)
			cellOrange := orangeHi
			if sweep < 0.14 {
				cellOrange = mixColor(orangeHi, lipgloss.Color("#ffc27a"), (0.14-sweep)/0.14*0.45)
			}
			colorFor := func(c byte) (lipgloss.Color, bool) {
				switch c {
				case 'O':
					return cellOrange, true
				case 'W':
					return brandWhite, true
				default:
					return "", false
				}
			}
			tfg, tSet := colorFor(top[x])
			bfg, bSet := colorFor(bot[x])
			switch {
			case !tSet && !bSet:
				line.WriteByte(' ')
			case tSet && !bSet:
				line.WriteString(lipgloss.NewStyle().Foreground(tfg).Render("▀"))
			case !tSet && bSet:
				line.WriteString(lipgloss.NewStyle().Foreground(bfg).Render("▄"))
			case tfg == bfg:
				line.WriteString(lipgloss.NewStyle().Foreground(tfg).Render("█"))
			default:
				line.WriteString(lipgloss.NewStyle().Foreground(tfg).Background(bfg).Render("▀"))
			}
		}
		rows = append(rows, line.String())
	}
	return strings.Join(rows, "\n")
}

// easeOutCubic provides a smooth spring-like deceleration curve for UI transitions.
func easeOutCubic(t float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	inv := 1 - t
	return 1 - inv*inv*inv
}

// renderThinkingCard draws a styled left-accented reasoning card with live shimmer while streaming.
func renderThinkingCard(reasoning string, frame, width int, pal Palette, busy, collapsed, animEnabled bool) string {
	clean := strings.TrimSpace(reasoning)
	if clean == "" {
		return ""
	}
	if width < 20 {
		width = 20
	}
	hdrText := "◇ Thinking"
	if busy {
		hdrText = renderShimmerText("◇ Thinking…", frame, pal.Purple, lipgloss.Color("#ffffff"), animEnabled)
	} else {
		hdrText = lipgloss.NewStyle().Foreground(pal.Purple).Bold(true).Render(hdrText)
	}
	lines := strings.Split(clean, "\n")
	hint := lipgloss.NewStyle().Foreground(pal.TextMuted).Render(fmt.Sprintf("  (%d lines · Ctrl+R)", len(lines)))
	body := ""
	if collapsed {
		preview := strings.ReplaceAll(clean, "\n", " ")
		body = lipgloss.NewStyle().Foreground(pal.TextMuted).Italic(true).Render(truncateStr(preview, maxInt(12, width-6)))
	} else {
		body = lipgloss.NewStyle().Foreground(pal.TextMuted).Italic(true).Width(maxInt(12, width-4)).Render(clean)
	}
	barCol := pal.Purple
	if busy && animEnabled {
		wave := 0.4 + 0.6*(0.5+0.5*math.Sin(float64(frame)*0.3))
		barCol = mixColor(pal.BgPanel, pal.Purple, wave)
	}
	return lipgloss.NewStyle().
		BorderStyle(lipgloss.ThickBorder()).
		BorderLeft(true).
		BorderTop(false).
		BorderBottom(false).
		BorderRight(false).
		BorderForeground(barCol).
		Background(pal.BgPanel).
		Padding(0, 1).
		Width(maxInt(18, width-1)).
		Render(hdrText + hint + "\n" + body)
}

// renderToastProgress renders the footer toast banner with an animated shrinking progress bar.
func renderToastProgress(msg string, remainingFrac float64, width int, pal Palette) string {
	if width < 16 {
		width = 16
	}
	if remainingFrac < 0 {
		remainingFrac = 0
	}
	if remainingFrac > 1 {
		remainingFrac = 1
	}
	text := "✓ " + truncateStr(msg, maxInt(8, width-12))
	barW := 8
	if width < 36 {
		barW = 4
	}
	filled := int(math.Round(float64(barW) * easeOutCubic(remainingFrac)))
	if filled < 0 {
		filled = 0
	}
	if filled > barW {
		filled = barW
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barW-filled)
	gap := width - lipgloss.Width(text) - lipgloss.Width(bar) - 2
	if gap < 1 {
		gap = 1
	}
	return lipgloss.NewStyle().
		Background(pal.Primary).
		Foreground(pal.Bg).
		Bold(true).
		Padding(0, 1).
		Width(width).
		Render(text + strings.Repeat(" ", gap) + bar)
}
