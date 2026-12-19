package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/models"
	"github.com/dzshowrav/dz-harness/internal/server"
)

func TestTUIRenderHomeChatAndOverlays(t *testing.T) {
	pal := defaultPalette()
	ti := newPromptEditor("Ask anything...")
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
	if !strings.Contains(home, "DZ HARNESS") || strings.Contains(home, "Quick Shortcuts") || !strings.Contains(home, "SESSION") || strings.Contains(home, "opencode v") {
		t.Fatalf("expected clean home screen with DZ HARNESS logo and sidebar (no Quick Shortcuts card or opencode brand); got:\n%s", home)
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
	// Live theme preview down then Esc rollback
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.themeName != "tokyonight" {
		t.Fatalf("expected Esc to revert theme to tokyonight, got %q", m.themeName)
	}

	// Test interactive slash command autocomplete popup
	m.input.SetValue("/co")
	m.syncAutocomplete()
	if m.acMode != acSlash || len(m.acItems) == 0 {
		t.Fatalf("expected slash autocomplete items for /co")
	}
	slashView := m.View()
	if !strings.Contains(slashView, "Slash Commands") || !strings.Contains(slashView, "/compact") || !strings.Contains(slashView, "/connect") {
		t.Fatalf("expected rendered slash command popup above prompt; got:\n%s", slashView)
	}

	// Test @ mention autocomplete popup
	m.files = []string{"main.go", "go.mod"}
	m.input.SetValue("check @ma")
	m.input.CursorEnd()
	m.syncAutocomplete()
	if m.acMode != acMention || len(m.acItems) == 0 {
		t.Fatalf("expected @ mention autocomplete items")
	}
	mentionView := m.View()
	if !strings.Contains(mentionView, "Mentions") || !strings.Contains(mentionView, "@main.go") {
		t.Fatalf("expected mention popup; got:\n%s", mentionView)
	}
	m.input.SetValue("")
	m.syncAutocomplete()

	// Test ! inline shell mode + /help modal + /status modal
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'!'}})
	if !m.shellMode || !strings.Contains(m.View(), "SHELL") {
		t.Fatalf("expected SHELL pill active after typing !")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	m.handleSlashCommand("/help", nil)
	if m.overlay != overlayInfo || !strings.Contains(m.View(), "Help") || !strings.Contains(m.View(), "/compact") {
		t.Fatalf("expected styled /help modal")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	m.handleSlashCommand("/settings", nil)
	if m.overlay != overlaySettings || !strings.Contains(m.View(), "Settings") {
		t.Fatalf("expected Settings modal")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	var cmds []tea.Cmd
	m.handleSlashCommand("/connect", &cmds)
	connView := m.View()
	if m.overlay != overlayConnect || !strings.Contains(connView, "Anthropic") || !strings.Contains(connView, "OpenAI") {
		t.Fatalf("expected populated /connect provider list; got:\n%s", connView)
	}
	m.filterInput.SetValue("anthropic")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.connectInteg != "anthropic" || !m.connectPromptKey || !strings.Contains(m.View(), "API Key: anthropic") {
		t.Fatalf("expected API key prompt for anthropic; state=%q prompt=%v", m.connectInteg, m.connectPromptKey)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Test + Add custom provider 4-step wizard & Ollama listing in /connect
	m.handleSlashCommand("/connect", &cmds)
	cv := m.View()
	if !strings.Contains(cv, "+ Add custom provider") || !strings.Contains(cv, "Ollama (Local)") {
		t.Fatalf("expected custom provider action & Ollama in /connect; got:\n%s", cv)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // select + Add custom provider
	if m.customStep != 1 || !strings.Contains(m.View(), "Custom Provider (1/4)") {
		t.Fatalf("expected wizard step 1; step=%d", m.customStep)
	}
	m.filterInput.SetValue("lmstudio")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.customStep != 2 || m.customID != "lmstudio" {
		t.Fatalf("expected wizard step 2 for lmstudio; step=%d id=%q", m.customStep, m.customID)
	}
	m.filterInput.SetValue("http://127.0.0.1:1234/v1")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.customStep != 3 || m.customBaseURL != "http://127.0.0.1:1234/v1" {
		t.Fatalf("expected wizard step 3; step=%d url=%q", m.customStep, m.customBaseURL)
	}
	m.filterInput.SetValue("") // skip optional key
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.customStep != 4 {
		t.Fatalf("expected wizard step 4; step=%d", m.customStep)
	}
	m.filterInput.SetValue("llama3.2,qwen2.5-coder")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.customStep != 0 || m.modelRef != "lmstudio/llama3.2" {
		t.Fatalf("expected wizard finish and model switch to lmstudio/llama3.2; step=%d model=%q", m.customStep, m.modelRef)
	}
}

func TestSlashCommandMenuShowsAllCommands(t *testing.T) {
	ti := newPromptEditor("Ask anything...")
	ti.Focus()
	m := &tuiModel{
		ctx:         context.Background(),
		dir:         "/tmp/demo-repo",
		pal:         defaultPalette(),
		sidebar:     true,
		agentName:   "build",
		modelRef:    "opencode/big-pickle",
		input:       ti,
		filterInput: textinput.New(),
		spin:        spinner.New(),
		commands:    []commandItem{{Name: "deploy", Description: "Deploy app"}},
	}
	wantTotal := len(builtinSlashCommands) + 1 // 42 built-in + 1 custom

	m.Update(tea.WindowSizeMsg{Width: 120, Height: 44})
	home := m.View()
	if !strings.Contains(home, "DZ HARNESS") || strings.Contains(home, "Quick Shortcuts") {
		t.Fatalf("expected clean home screen without Quick Shortcuts card; got:\n%s", home)
	}

	// Tall terminal keeps the floating popup compact (8 rows) while keeping all 43 commands scrollable
	m.input.SetValue("/")
	m.syncAutocomplete()
	if len(m.acItems) != wantTotal {
		t.Fatalf("expected %d slash commands, got %d", wantTotal, len(m.acItems))
	}
	tallView := m.View()
	if !strings.Contains(tallView, fmt.Sprintf("Slash Commands (1–8 of %d) ▼", wantTotal)) || !strings.Contains(tallView, fmt.Sprintf("1/%d", wantTotal)) {
		t.Fatalf("expected compact 8-row slash popup header & counter on tall screen; got:\n%s", tallView)
	}
	// Sidebar remains intact when slash popup opens on wide terminal
	if !strings.Contains(tallView, "THEME") {
		t.Fatalf("expected sidebar to stay visible when slash popup opens on wide terminal")
	}

	// Short terminal scrolls cleanly and reaches the last command (/deploy)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	shortView := m.View()
	if !strings.Contains(shortView, fmt.Sprintf("of %d) ▼", wantTotal)) || !strings.Contains(shortView, fmt.Sprintf("1/%d", wantTotal)) {
		t.Fatalf("expected scroll indicator 'of %d) ▼' on 80x24 screen; got:\n%s", wantTotal, shortView)
	}
	for i := 0; i < 8; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	}
	endView := m.View()
	wantEnd := fmt.Sprintf("%d/%d", wantTotal, wantTotal)
	if !strings.Contains(endView, wantEnd) || !strings.Contains(endView, "▲") || !strings.Contains(endView, "/deploy") || !strings.Contains(endView, "/exit") {
		t.Fatalf("expected PgDown to reach last commands (/exit, /deploy, %s, ▲); got:\n%s", wantEnd, endView)
	}

	// Typing filters and resets selection index
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if m.acIndex != 0 {
		t.Fatalf("expected acIndex reset to 0 after typing filter char, got %d", m.acIndex)
	}

	// Ctrl+P Command Palette also includes all 43 commands with counter
	m.input.SetValue("")
	m.syncAutocomplete()
	m.openOverlay(overlayCommands)
	palView := m.View()
	if !strings.Contains(palView, fmt.Sprintf("of %d)", wantTotal)) || !strings.Contains(palView, fmt.Sprintf("1/%d", wantTotal)) {
		t.Fatalf("expected command palette to show all %d commands counter; got:\n%s", wantTotal, palView)
	}
}

func TestPromptEditorAndBoxLayout(t *testing.T) {
	m := &tuiModel{
		ctx:         context.Background(),
		dir:         "/tmp/demo-repo",
		pal:         defaultPalette(),
		agentName:   "build",
		modelRef:    "opencode/big-pickle",
		branch:      "main",
		input:       newPromptEditor("Ask anything..."),
		filterInput: textinput.New(),
		spin:        spinner.New(),
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	// 1. Android Gboard / multi-rune commits like "right", "tab", "enter" must insert literally
	msgText := "hello this is a long test message typing inside the input box right now"
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(msgText)})
	if m.input.Value() != msgText {
		t.Fatalf("expected literal prompt text %q, got %q", msgText, m.input.Value())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("tab")})
	if !strings.HasSuffix(m.input.Value(), "right nowtab") || m.agentName != "build" {
		t.Fatalf("expected multi-rune 'tab' to insert literally without switching agent; val=%q agent=%q", m.input.Value(), m.agentName)
	}

	// 2. Prompt box wraps across lines, uses '┃' + '╹▀▀' frame, and exact screen height
	view := m.View()
	if strings.Contains(view, "┏") || strings.Contains(view, "┗") {
		t.Fatalf("expected open-ended thick top/bottom border removed from promptBox")
	}
	if !strings.Contains(view, "┃") || !strings.Contains(view, "╹▀") || !strings.Contains(view, "BUILD") || !strings.Contains(view, "big-pickle") {
		t.Fatalf("expected left-accented promptBox; got:\n%s", view)
	}
	if gotH := strings.Count(view, "\n") + 1; gotH != 24 {
		t.Fatalf("expected exact 24-row frame height with no dead bottom row, got %d", gotH)
	}

	// 3. Alt+Enter inserts newline and grows promptBox dynamically while staying 24 rows
	m.input.SetValue("line1")
	m.input.CursorEnd()
	m.resizeLayout()
	h1 := m.promptBoxHeight()
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("line2")})
	if m.input.Value() != "line1\nline2" || m.promptBoxHeight() != h1+1 {
		t.Fatalf("expected newline via Alt+Enter and dynamic prompt growth; val=%q h1=%d h2=%d", m.input.Value(), h1, m.promptBoxHeight())
	}
	if gotH := strings.Count(m.View(), "\n") + 1; gotH != 24 {
		t.Fatalf("expected exact 24-row frame height after newline, got %d", gotH)
	}

	// 4. UTF-8 rune-safe @ mention replacement
	m.files = []string{"main.go"}
	m.input.SetValue("dekho 🚀 @ma")
	m.input.CursorEnd()
	m.syncAutocomplete()
	if m.acMode != acMention || len(m.acItems) != 1 {
		t.Fatalf("expected @ma mention match after UTF-8 emoji")
	}
	m.applyAutocomplete(m.acItems[0], true)
	if m.input.Value() != "dekho 🚀 @main.go " {
		t.Fatalf("unexpected UTF-8 mention output: %q", m.input.Value())
	}

	// 5. Ctrl+U clears line when non-empty, Ctrl+D deletes forward instead of quitting
	m.input.SetValue("abc")
	m.input.SetCursor(1)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.input.Value() != "ac" {
		t.Fatalf("expected Ctrl+D to delete forward char, got %q", m.input.Value())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.input.Value() != "c" {
		t.Fatalf("expected Ctrl+U to delete to line start, got %q", m.input.Value())
	}
}

func TestActivityPhaseTimerAndStepTray(t *testing.T) {
	m := &tuiModel{
		ctx:          context.Background(),
		dir:          "/tmp/demo-repo",
		pal:          defaultPalette(),
		themeName:    "opencode",
		agentName:    "build",
		modelRef:     "openrouter/test-model",
		sessionID:    "ses_tray",
		animations:   false,
		spinnerStyle: "braille",
		showTPS:      true,
		input:        newPromptEditor("Ask anything..."),
		filterInput:  textinput.New(),
		spin:         spinner.New(),
		keybinds:     defaultKeybinds(),
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 34})

	// 1. Busy thinking phase without todos renders 1-line pinned activity header with live thought snippet & timer
	m.busy = true
	m.phaseTimer.setPhase("thinking")
	m.handleServerEvent(server.Event{Type: "session.step.started", Data: map[string]any{"sessionID": "ses_tray", "agent": "build"}})
	m.handleServerEvent(server.Event{Type: "session.reasoning.delta", Data: map[string]any{"sessionID": "ses_tray", "delta": "Design dictates a terminal UI checklist\nEvaluating Termux bounds", "tps": 31.4}})
	m.refreshViewport()
	v := stripANSI(m.View())
	if !strings.Contains(v, "Thinking…") || !strings.Contains(v, "Evaluating Termux bounds") || !strings.Contains(v, "31.4 t/s") {
		t.Fatalf("expected pinned activity strip with thought snippet and t/s; got:\n%s", v)
	}
	if gotH := strings.Count(v, "\n") + 1; gotH != 34 {
		t.Fatalf("expected exact 34-row layout height with pinned activity header, got %d", gotH)
	}

	// 2. Switching to tool call resets phase to tool:<name> and adds duration + (Ctrl+O) hint on tool card
	m.handleServerEvent(server.Event{Type: "session.tool.called", Data: map[string]any{"sessionID": "ses_tray", "id": "tc_1", "name": "bash", "input": map[string]any{"command": "go test ./..."}}})
	m.refreshViewport()
	v = stripANSI(m.View())
	if !strings.Contains(v, "Running bash…") {
		t.Fatalf("expected tool phase indicator 'Running bash…'; got:\n%s", v)
	}
	m.handleServerEvent(server.Event{Type: "session.tool.success", Data: map[string]any{"sessionID": "ses_tray", "id": "tc_1", "content": "ok   all packages"}})
	m.refreshViewport()
	v = stripANSI(m.View())
	if !strings.Contains(v, "(Ctrl+O)") {
		t.Fatalf("expected subtle (Ctrl+O) hint on completed tool card; got:\n%s", v)
	}

	// 3. todo.updated with 9 items opens rolling 7-row window on tall screen (↑ earlier / ↓ more)
	var todos []any
	for i := 1; i <= 9; i++ {
		st := "pending"
		if i <= 3 {
			st = "completed"
		} else if i == 4 {
			st = "in_progress"
		}
		todos = append(todos, map[string]any{
			"content": fmt.Sprintf("Step %d task payload", i),
			"status":  st,
		})
	}
	m.handleServerEvent(server.Event{Type: "todo.updated", Data: map[string]any{"sessionID": "ses_tray", "todos": todos}})
	m.refreshViewport()
	v = stripANSI(m.View())
	if !strings.Contains(v, "3/9 steps") || !strings.Contains(v, "✓ Step 3") || !strings.Contains(v, "• Step 4") || !strings.Contains(v, "○ Step 5") || !strings.Contains(v, "↓") {
		t.Fatalf("expected 3/9 rolling checklist window around in_progress item; got:\n%s", v)
	}
	if gotH := strings.Count(v, "\n") + 1; gotH != 34 {
		t.Fatalf("expected exact 34 rows with 7-row stepTray open, got %d", gotH)
	}

	// 4. Narrow Termux soft-keyboard dimensions (38x20) stay exact 20 rows with compact 2-row tray
	m.Update(tea.WindowSizeMsg{Width: 38, Height: 20})
	vPhone := stripANSI(m.View())
	if gotH := strings.Count(vPhone, "\n") + 1; gotH != 20 {
		t.Fatalf("expected exact 20 rows on narrow Termux 38x20, got %d\n%s", gotH, vPhone)
	}
	if !strings.Contains(vPhone, "3/9 steps") || !strings.Contains(vPhone, "• Step 4") {
		t.Fatalf("expected active step still visible in compact Termux tray; got:\n%s", vPhone)
	}

	// 5. Alt+S toggles checklist collapse & restore cleanly
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}, Alt: true})
	if !m.stepTrayHidden {
		t.Fatalf("expected Alt+S to collapse step tray")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}, Alt: true})
	if m.stepTrayHidden {
		t.Fatalf("expected second Alt+S to expand step tray")
	}

	// 6. Auto-hide when all steps finish & turn completes
	var doneTodos []any
	for i := 1; i <= 4; i++ {
		doneTodos = append(doneTodos, map[string]any{"content": fmt.Sprintf("Done %d", i), "status": "completed"})
	}
	m.handleServerEvent(server.Event{Type: "todo.updated", Data: map[string]any{"sessionID": "ses_tray", "todos": doneTodos}})
	m.handleServerEvent(server.Event{Type: "session.execution.succeeded", Data: map[string]any{"sessionID": "ses_tray"}})
	m.refreshViewport()
	if m.trayHeight(m.mainPaneWidth()) != 0 {
		t.Fatalf("expected stepTray to auto-hide when all steps finish and execution ends, got height %d", m.trayHeight(m.mainPaneWidth()))
	}

	// 7. Single animation loop guard: ensureAnimTickCmd schedules once and avoids duplicate concurrent chains
	m.animations = true
	if cmd := m.ensureAnimTickCmd(); cmd == nil || !m.animLoopActive {
		t.Fatalf("expected first ensureAnimTickCmd to arm single animation loop")
	}
	if cmd := m.ensureAnimTickCmd(); cmd != nil {
		t.Fatalf("expected second ensureAnimTickCmd to be a no-op while loop active")
	}
	m.Update(spinner.TickMsg{})
	prevF := m.animFrame
	m.Update(spinner.TickMsg{})
	if m.animFrame != prevF {
		t.Fatalf("expected spinner.TickMsg not to double-advance animFrame (%d -> %d)", prevF, m.animFrame)
	}
}
