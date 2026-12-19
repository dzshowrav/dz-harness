package tui

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMathRenderingAndStashDrafts(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", filepath.Join(t.TempDir(), "data"))

	pal := defaultPalette()
	md := renderMarkdown("Equation $\\alpha + \\beta^2 \\to \\infty$ costs $100.\n$$\n\\frac{a}{b} + \\sqrt{x}\n$$\n", 80, pal, "")
	if !strings.Contains(md, "α") || !strings.Contains(md, "β²") || !strings.Contains(md, "∞") || !strings.Contains(md, "$100") {
		t.Fatalf("unexpected inline math output: %q", md)
	}
	if !strings.Contains(md, "(a)/(b)") || !strings.Contains(md, "√(x)") {
		t.Fatalf("unexpected block math output: %q", md)
	}

	m := tuiModel{
		width:          80,
		height:         24,
		pal:            pal,
		sessionID:      "ses_1",
		input:          newPromptEditor(""),
		draftBySession: map[string]string{},
		mouseEnabled:   true,
	}
	m.input.SetValue("unsent draft one")
	m.saveCurrentDraft()
	m.sessionID = "ses_2"
	m.restoreSessionDraft("ses_2")
	if m.input.Value() != "" {
		t.Fatalf("expected empty draft for fresh session ses_2, got %q", m.input.Value())
	}
	m.sessionID = "ses_1"
	m.restoreSessionDraft("ses_1")
	if m.input.Value() != "unsent draft one" {
		t.Fatalf("expected restored draft for ses_1, got %q", m.input.Value())
	}

	if !m.stashCurrentPrompt(nil) {
		t.Fatal("expected stashCurrentPrompt to save non-empty draft")
	}
	loaded := loadStashEntries()
	if len(loaded) != 1 || loaded[0].Input != "unsent draft one" {
		t.Fatalf("expected 1 persisted stash entry, got %#v", loaded)
	}
	bar := m.renderDevToolsBar(80)
	if !strings.Contains(bar, "DEVTOOLS") || !strings.Contains(bar, "heap:") {
		t.Fatalf("unexpected devtools bar: %q", bar)
	}
}
