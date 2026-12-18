package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/dzshowrav/dz-harness/internal/assets"
)

// Palette holds OpenCode-aligned dark theme colors for DZ HARNESS TUI.
type Palette struct {
	Bg           lipgloss.Color
	BgPanel      lipgloss.Color
	BgElement    lipgloss.Color
	Border       lipgloss.Color
	BorderActive lipgloss.Color
	Text         lipgloss.Color
	TextMuted    lipgloss.Color
	Primary      lipgloss.Color // Warm peach (#fab283)
	Secondary    lipgloss.Color // Blue (#5c9cf5)
	Purple       lipgloss.Color // Purple (#a383e2)
	Success      lipgloss.Color // Green (#9ee77a)
	Warning      lipgloss.Color // Amber (#e5c07b)
	Error        lipgloss.Color // Red (#ef6c6c)
}

func defaultPalette() Palette {
	return Palette{
		Bg:           lipgloss.Color("#0a0a0a"),
		BgPanel:      lipgloss.Color("#141414"),
		BgElement:    lipgloss.Color("#1e1e1e"),
		Border:       lipgloss.Color("#2e2e2e"),
		BorderActive: lipgloss.Color("#fab283"),
		Text:         lipgloss.Color("#eeeeee"),
		TextMuted:    lipgloss.Color("#808080"),
		Primary:      lipgloss.Color("#fab283"),
		Secondary:    lipgloss.Color("#5c9cf5"),
		Purple:       lipgloss.Color("#a383e2"),
		Success:      lipgloss.Color("#9ee77a"),
		Warning:      lipgloss.Color("#e5c07b"),
		Error:        lipgloss.Color("#ef6c6c"),
	}
}

// AvailableThemes returns all 34 built-in themes sorted by name.
func AvailableThemes() []string {
	return assets.ThemeNames()
}

// paletteForTheme resolves a named built-in theme from embedded assets, falling back to defaultPalette.
func paletteForTheme(name string) Palette {
	pal := defaultPalette()
	if name == "" {
		return pal
	}
	themes := assets.LoadThemes()
	t, ok := themes[name]
	if !ok {
		return pal
	}
	pick := func(cur lipgloss.Color, hex string) lipgloss.Color {
		if hex != "" {
			return lipgloss.Color(hex)
		}
		return cur
	}
	pal.Bg = pick(pal.Bg, t.Bg)
	pal.BgPanel = pick(pal.BgPanel, t.BgPanel)
	pal.BgElement = pick(pal.BgElement, t.BgElement)
	pal.Border = pick(pal.Border, t.Border)
	pal.BorderActive = pick(pal.BorderActive, t.BorderActive)
	pal.Text = pick(pal.Text, t.Text)
	pal.TextMuted = pick(pal.TextMuted, t.TextMuted)
	pal.Primary = pick(pal.Primary, t.Primary)
	pal.Secondary = pick(pal.Secondary, t.Secondary)
	pal.Purple = pick(pal.Purple, t.Accent)
	pal.Success = pick(pal.Success, t.Success)
	pal.Warning = pick(pal.Warning, t.Warning)
	pal.Error = pick(pal.Error, t.Error)
	if pal.Text == pal.Bg {
		pal.Text = lipgloss.Color("#eeeeee")
	}
	if pal.TextMuted == "#444444" || pal.TextMuted == pal.Bg {
		pal.TextMuted = lipgloss.Color("#888888")
	}
	return pal
}

const (
	brandOrange = lipgloss.Color("#fa6700")
	brandWhite  = lipgloss.Color("#ffffff")
)

// Exact 18x18 bitmap sampled from internal/assets/logo.svg (renders as 18x9 half-blocks).
var dzLogoFull = []string{
	"..OOOOOOOOOOOOOO..",
	".OOOOOOOOOOOOOOOO.",
	"OOOOOOOOOOOOOOOOOO",
	"OOOOOWWWWWWOOOOOOO",
	"OOOOWWOOOOWWOOOOOO",
	"OOOOWWOOOOOWWOOOOO",
	"OOOOWWOOOOWWOOOOOO",
	"OOOOWWOOOWWOOWOOOO",
	"OOOOOOOWWOOOWWOOOO",
	"OOOOOOWWOOWWWWOOOO",
	"OOOOOWWOOWWOWWOOOO",
	"OOOOWWOOWWOOWWOOOO",
	"OOOOWWOWWOOWWOOOOO",
	"OOOOWWWWOWWWOOOOOO",
	"OOOOOWWWWWOOOOOOOO",
	"OOOOOOOOOOOOOOOOOO",
	".OOOOOOOOOOOOOOOO.",
	"..OOOOOOOOOOOOOO..",
}

// Compact 10x10 DZ emblem for narrow screens (renders as 10x5 half-blocks).
var dzLogoMini = []string{
	".OOOOOOOO.",
	"OOOOOOOOOO",
	"OOWWOWWOOO",
	"OOWOOOWOOO",
	"OOOOWOOWOO",
	"OOOWOWWWOO",
	"OOWOWOWOOO",
	"OOWWWWOOOO",
	"OOOOOOOOOO",
	".OOOOOOOO.",
}

// renderLogo renders the official DZ HARNESS monogram icon (orange rounded square + white DZ)
// using Unicode upper half-blocks for crisp 2x vertical pixel density in terminals.
func renderLogo(pal Palette, mini bool) string {
	grid := dzLogoFull
	if mini {
		grid = dzLogoMini
	}
	rows := make([]string, 0, len(grid)/2)
	for y := 0; y+1 < len(grid); y += 2 {
		top, bot := grid[y], grid[y+1]
		var line strings.Builder
		for x := 0; x < len(top) && x < len(bot); x++ {
			tc, bc := top[x], bot[x]
			colorFor := func(c byte) (lipgloss.Color, bool) {
				switch c {
				case 'O':
					return brandOrange, true
				case 'W':
					return brandWhite, true
				default:
					return "", false
				}
			}
			tfg, tSet := colorFor(tc)
			bfg, bSet := colorFor(bc)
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
