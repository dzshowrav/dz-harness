package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/models"
)

func TestTUIRenderHomeChatAndOverlays(t *testing.T) {
	pal := defaultPalette()
	ti := textinput.New()
	fi := textinput.New()
	m := &tuiModel{
		ctx:         context.Background(),
		dir:         "/tmp/demo-repo",
		pal:         pal,
		sidebar:     true,
		agentName:   "build",
		modelRef:    "opencode/big-pickle",
		branch:      "main",
		sessionID:   "ses_123456",
		input:       ti,
		filterInput: fi,
		spin:        spinner.New(),
	}

	// Test wide desktop layout
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	home := m.View()
	if !strings.Contains(home, "DZ HARNESS") || !strings.Contains(home, "Quick Shortcuts") || !strings.Contains(home, "SESSION") {
		t.Fatalf("expected home screen with logo, shortcuts, and sidebar; got:\n%s", home)
	}

	// Test narrow Termux phone layout
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 24})
	narrow := m.View()
	if !strings.Contains(narrow, "DZ HARNESS") {
		t.Fatalf("expected narrow home view to contain DZ HARNESS")
	}

	// Test loaded messages + tool card rendering
	m.Update(loadedDataMsg{
		Session: db.SessionInfo{ID: "ses_123456", Title: "Refactor TUI"},
		Models:  []models.ModelInfo{{ProviderID: "opencode", ID: "big-pickle", Free: true}},
		Agents:  []string{"build", "plan"},
		Messages: []db.SessionMessage{
			{Type: "user", Text: "Explain main.go"},
			{
				Type:  "assistant",
				Agent: "build",
				Model: &db.ModelRef{ProviderID: "opencode", ID: "big-pickle"},
				Text:  "Here is the summary.",
				Content: []db.SessionPart{
					{
						Type:  "tool",
						ID:    "call_1",
						Name:  "read",
						State: map[string]any{"status": "completed", "input": map[string]any{"filePath": "main.go"}, "output": "package main"},
					},
				},
			},
		},
	})
	chatView := m.View()
	if !strings.Contains(chatView, "Explain main.go") || !strings.Contains(chatView, "Here is the summary.") || !strings.Contains(chatView, "read") {
		t.Fatalf("expected user message, tool card, and assistant reply in chat view; got:\n%s", chatView)
	}

	// Test model picker overlay
	m.openOverlay(overlayModels)
	ov := m.View()
	if !strings.Contains(ov, "Select Model") || !strings.Contains(ov, "opencode/big-pickle") {
		t.Fatalf("expected model picker overlay; got:\n%s", ov)
	}

	// Test 34-theme picker overlay & live theme application
	themes := AvailableThemes()
	if len(themes) != 34 {
		t.Fatalf("expected 34 themes in TUI, got %d", len(themes))
	}
	m.applyTheme("tokyonight")
	if m.pal.Bg != paletteForTheme("tokyonight").Bg {
		t.Fatalf("expected tokyonight palette to apply")
	}
	m.openOverlay(overlayThemes)
	thOv := m.View()
	if !strings.Contains(thOv, "Select Theme") {
		t.Fatalf("expected theme picker overlay; got:\n%s", thOv)
	}
}
