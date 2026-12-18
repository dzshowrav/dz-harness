package tui

import "github.com/charmbracelet/lipgloss"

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
