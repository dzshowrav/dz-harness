package tui

import (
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

var logoLeft = []string{
	"                   ",
	"█▀▀█ █▀▀█ █▀▀█ █▀▀▄",
	"█__█ █__█ █^^^ █__█",
	"▀▀▀▀ █▀▀▀ ▀▀▀▀ ▀~~▀",
}

var logoRight = []string{
	"             ▄     ",
	"█▀▀▀ █▀▀█ █▀▀█ █▀▀█",
	"█___ █__█ █__█ █^^^",
	"▀▀▀▀ ▀▀▀▀ ▀▀▀▀ ▀▀▀▀",
}

var miniLogoLeft = []string{
	"    ",
	"█▀▀▀",
	"█_^█",
	"▀▀▀▀",
}

var miniLogoRight = []string{
	"    ",
	"█▀▀█",
	"█__█",
	"▀▀▀▀",
}
