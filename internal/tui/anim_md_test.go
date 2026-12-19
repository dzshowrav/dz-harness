package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/server"
)

func TestAnimationPresetsShimmerAndToast(t *testing.T) {
	pal := defaultPalette()
	names := SpinnerNames()
	if len(names) != 13 {
		t.Fatalf("expected 13 spinner presets, got %d", len(names))
	}
	for _, n := range names {
		f0 := renderBlockSpinner(n, 0, pal, true)
		f1 := renderBlockSpinner(n, 1, pal, true)
		if f0 == "" || f1 == "" {
			t.Fatalf("spinner %q rendered empty frame", n)
		}
		if f0 == f1 {
			t.Fatalf("spinner %q did not change between frame 0 and 1", n)
		}
	}
	sh0 := renderShimmerText("Thinking…", 0, pal.Primary, "#ffffff", true)
	sh3 := renderShimmerText("Thinking…", 3, pal.Primary, "#ffffff", true)
	if !strings.Contains(sh0, "T") || !strings.Contains(sh3, "…") {
		t.Fatalf("expected shimmer text to keep characters intact")
	}
	toast := renderToastProgress("Saved settings", 0.5, 48, pal)
	if !strings.Contains(toast, "Saved settings") || !strings.Contains(toast, "█") || !strings.Contains(toast, "░") {
		t.Fatalf("expected toast progress bar; got:\n%s", toast)
	}
	// Mix color helper
	mid := mixColor("#000000", "#ffffff", 0.5)
	if mid != "#808080" {
		t.Fatalf("expected #808080 midpoint, got %s", mid)
	}
}

func TestMarkdownDiffAndTodoCard(t *testing.T) {
	pal := defaultPalette()
	md := "# Title\n\nSome **bold** and `code` text.\n\n- item one\n\n```go\nfunc main() {\n  return // ok\n}\n```\n\n| A | B |\n| - | - |\n| 1 | 2 |"
	out := renderMarkdown(md, 60, pal, "bold")
	for _, want := range []string{"Title", "bold", "code", "func", "main", "A", "B", "1", "2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered markdown missing %q:\n%s", want, out)
		}
	}

	diff := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new"
	dout := renderUnifiedDiff(diff, 60, pal)
	if !strings.Contains(dout, "-old") || !strings.Contains(dout, "+new") || !strings.Contains(dout, "@@") {
		t.Fatalf("unexpected diff rendering:\n%s", dout)
	}

	todos := []map[string]any{
		{"content": "Step one", "status": "completed"},
		{"content": "Step two", "status": "in_progress"},
		{"content": "Step three", "status": "pending"},
	}
	card := renderTodoCard(todos, 50, pal)
	if !strings.Contains(card, "Tasks (3)") || !strings.Contains(card, "☑") || !strings.Contains(card, "◐") || !strings.Contains(card, "☐") {
		t.Fatalf("unexpected todo card:\n%s", card)
	}
}

func TestStreamingTabsModalsTimelineAndSettings(t *testing.T) {
	m := &tuiModel{
		ctx:            context.Background(),
		dir:            "/tmp/repo",
		pal:            defaultPalette(),
		themeName:      "opencode",
		agentName:      "build",
		modelRef:       "opencode/big-pickle",
		sessionID:      "ses_1",
		animations:     true,
		spinnerStyle:   "block-soft-slide",
		showTPS:        true,
		renderMarkdown: true,
		input:          newPromptEditor("Ask anything..."),
		filterInput:    textinput.New(),
		spin:           spinner.New(),
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	// Single session must stay headerless (no tab bar)
	m.trackTab(db.SessionInfo{ID: "ses_1", Title: "One"})
	if m.tabBarHeight() != 0 {
		t.Fatalf("expected headerless single session (tabBarHeight=0), got %d", m.tabBarHeight())
	}
	// Adding second session reveals compact 1-line tab strip
	m.trackTab(db.SessionInfo{ID: "ses_2", Title: "Two"})
	m.resizeLayout()
	if m.tabBarHeight() != 1 || !strings.Contains(m.View(), "1:One") || !strings.Contains(m.View(), "2:Two") {
		t.Fatalf("expected compact session tabs when >=2 tabs open")
	}

	// Live streaming deltas + TPS update + no duplication on ended(streamed=true)
	m.busy = true
	m.handleServerEvent(server.Event{Type: "session.step.started", Data: map[string]any{"sessionID": "ses_1", "agent": "build"}})
	m.handleServerEvent(server.Event{Type: "session.text.delta", Data: map[string]any{"sessionID": "ses_1", "delta": "Hello ", "tps": 42.5}})
	m.handleServerEvent(server.Event{Type: "session.text.delta", Data: map[string]any{"sessionID": "ses_1", "delta": "world!", "tps": 45.0}})
	m.handleServerEvent(server.Event{Type: "session.text.ended", Data: map[string]any{"sessionID": "ses_1", "text": "Hello world!", "streamed": true}})
	if got := m.entries[0].Text; got != "Hello world!" {
		t.Fatalf("expected streamed text without duplicate append, got %q", got)
	}
	if m.liveTPS != 45.0 {
		t.Fatalf("expected liveTPS 45.0, got %v", m.liveTPS)
	}

	// Animation tick increments frame & viewport stays exact 24 lines
	prevFrame := m.animFrame
	m.Update(animTickMsg{})
	if m.animFrame <= prevFrame {
		t.Fatalf("expected animTickMsg to advance animFrame")
	}
	v := m.View()
	if !strings.Contains(v, "45.0 t/s") && !strings.Contains(v, "45.0 tok/s") {
		t.Fatalf("expected live TPS rendered while busy")
	}
	if h := strings.Count(v, "\n") + 1; h != 24 {
		t.Fatalf("expected exact 24 rows with tabs+busy, got %d", h)
	}

	// Timeline offsets recorded & /find highlight works
	m.entries = append(m.entries, chatEntry{Role: "user", Text: "findme needle", Timestamp: time.Now()})
	m.findQuery = "needle"
	m.refreshViewport()
	if len(m.entryLineOffsets) != len(m.entries) {
		t.Fatalf("expected entryLineOffsets len %d, got %d", len(m.entries), len(m.entryLineOffsets))
	}

	// Permission modal
	m.handleServerEvent(server.Event{Type: "permission.requested", Data: map[string]any{
		"id": "prq_1", "sessionID": "ses_1", "action": "bash", "resource": "rm -rf tmp", "reason": "cleanup",
	}})
	if m.overlay != overlayPermission || !strings.Contains(m.View(), "Permission Required") || !strings.Contains(m.View(), "Allow once") {
		t.Fatalf("expected Permission Required modal")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Question modal
	m.handleServerEvent(server.Event{Type: "question.requested", Data: map[string]any{
		"sessionID": "ses_1",
		"questions": []any{
			map[string]any{"header": "Pick Mode", "question": "Which mode?", "options": []any{"Fast", "Safe"}},
		},
	}})
	if m.overlay != overlayQuestion || !strings.Contains(m.View(), "Pick Mode") || !strings.Contains(m.View(), "Fast") {
		t.Fatalf("expected Question modal")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != "Fast" {
		t.Fatalf("expected selecting question option to populate prompt, got %q", m.input.Value())
	}

	// Settings modal exposes all new toggles
	m.openOverlay(overlaySettings)
	sv := m.View()
	for _, label := range []string{"Animations", "Spinner style", "Sound effects", "Live TPS", "Markdown render", "Expand tools"} {
		if !strings.Contains(sv, label) {
			t.Fatalf("expected Settings modal to include %q; got:\n%s", label, sv)
		}
	}

	// Diff overlay renders colorized lines
	m.Update(diffLoadedMsg{Diff: "diff --git a/x b/x\n@@ -1 +1 @@\n-foo\n+bar"})
	if m.overlay != overlayDiff || !strings.Contains(m.View(), "Git Diff") || !strings.Contains(m.View(), "+bar") {
		t.Fatalf("expected Diff viewer overlay")
	}
}
