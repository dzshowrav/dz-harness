package tui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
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
	// Adding second session stays headerless by default unless showTabs is enabled in Settings
	m.trackTab(db.SessionInfo{ID: "ses_2", Title: "Two"})
	m.resizeLayout()
	if m.tabBarHeight() != 0 {
		t.Fatalf("expected headerless multi-session by default (tabBarHeight=0), got %d", m.tabBarHeight())
	}
	m.showTabs = true
	m.resizeLayout()
	if m.tabBarHeight() != 1 || !strings.Contains(m.View(), "1:One") || !strings.Contains(m.View(), "2:Two") {
		t.Fatalf("expected compact session tabs when showTabs=true and >=2 tabs open")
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

func TestPromptBoxFullAreaGeometryAndOverflow(t *testing.T) {
	// 1. Narrow Termux phone (40x22) with very long model name must NEVER wrap metaRow or exceed frame height.
	m := &tuiModel{
		ctx:         context.Background(),
		dir:         "/tmp/very-long-workspace-folder-name",
		pal:         defaultPalette(),
		themeName:   "opencode",
		agentName:   "build",
		modelRef:    "openrouter/google/gemini-2.5-pro-preview-ultra-long-model-name-012345",
		branch:      "feature/long-branch-name",
		sidebar:     true,
		thinking:    true,
		animations:  true,
		showTPS:     true,
		liveTPS:     88.2,
		input:       newPromptEditor("Ask anything..."),
		filterInput: textinput.New(),
		spin:        spinner.New(),
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 22})
	narrow := m.View()
	if gotH := strings.Count(narrow, "\n") + 1; gotH != 22 {
		t.Fatalf("expected exact 22 rows on narrow phone, got %d:\n%s", gotH, narrow)
	}
	pb := m.renderPromptBox(m.mainPaneWidth())
	if !strings.Contains(pb, "╻▄") || !strings.Contains(pb, "╹▀") || !strings.Contains(pb, "›") {
		t.Fatalf("expected top cap, bottom lip, and prompt glyph in promptBox:\n%s", pb)
	}
	for i, ln := range strings.Split(pb, "\n") {
		if w := lipglossWidth(ln); w != m.mainPaneWidth() {
			t.Fatalf("narrow promptBox row %d width=%d want=%d line=%q", i, w, m.mainPaneWidth(), ln)
		}
	}

	// 2. Multi-line scroll indicators (▲ / ▼) when input exceeds maxLines.
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.input.SetValue("l1\nl2\nl3\nl4\nl5\nl6\nl7")
	m.input.SetCursor(15) // line index 5 ("l6"), scrolls viewport so l1..l2 are above and l7 is below
	pbScroll := m.renderPromptBox(m.mainPaneWidth())
	if !strings.Contains(pbScroll, "▲") || !strings.Contains(pbScroll, "▼") {
		t.Fatalf("expected ▲ and ▼ scroll indicators on overflowed prompt:\n%s", pbScroll)
	}
	for i, ln := range strings.Split(pbScroll, "\n") {
		if w := lipglossWidth(ln); w != m.mainPaneWidth() {
			t.Fatalf("scroll promptBox row %d width=%d want=%d", i, w, m.mainPaneWidth())
		}
	}

	// 3. Wide desktop with sidebar (120x40): sidebar aligns full height alongside viewport + promptBox + footer gap.
	m.input.SetValue("")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	wide := m.View()
	lines := strings.Split(wide, "\n")
	if len(lines) != 40 {
		t.Fatalf("expected exact 40 rows on wide sidebar layout, got %d", len(lines))
	}
	// Row 37 has promptBox bottom lip '╹▀' (row 38 is clean 1-line gap, row 39 is footer); sidebar '╯' ends at row 38.
	if !strings.Contains(lines[37], "╹") || !strings.Contains(lines[38], "╯") {
		t.Fatalf("expected promptBox bottom lip on row 37 and sidebar bottom corner on row 38; got r37=%q r38=%q", lines[37], lines[38])
	}

	// 4. Ayu contrast lift + Thinking card + Split diff + Compositor + Multi-step Question + Keybinds
	ayu := paletteForTheme("ayu")
	if ayu.BgElement == "#0f131a" {
		t.Fatalf("expected ensurePaletteContrast to lift ayu BgElement above near-black #0f131a")
	}
	tc := renderThinkingCard("Step 1 reasoning", 2, 50, ayu, true, false, true)
	if !strings.Contains(tc, "Thinking") || !strings.Contains(tc, "Step 1 reasoning") {
		t.Fatalf("expected styled Thinking card; got:\n%s", tc)
	}
	tcFold := renderThinkingCard("Line 1\nLine 2", 2, 50, ayu, false, true, true)
	if !strings.Contains(tcFold, "2 lines") {
		t.Fatalf("expected collapsed thinking card line count; got:\n%s", tcFold)
	}
	split := renderSplitDiff("--- a/f\n+++ b/f\n@@ -1 +1 @@\n-old\n+new", 72, ayu)
	if !strings.Contains(split, "OLD (HEAD)") || !strings.Contains(split, "NEW (WORKSPACE)") || !strings.Contains(split, "│") {
		t.Fatalf("expected side-by-side split diff; got:\n%s", split)
	}
	if len(embeddedSCMQueries()) == 0 {
		t.Fatalf("expected embedded .scm queries accessible")
	}
	if !strings.Contains(osc8Link("DZ", "https://example.com", ayu), "\x1b]8;;https://example.com\x1b\\") {
		t.Fatalf("expected OSC-8 hyperlink escape sequence")
	}
	comp := compositeOverlay(wide, renderInfoModal("Modal", "Body", "Esc", 50, ayu), 120, 40, ayu)
	if gotH := strings.Count(comp, "\n") + 1; gotH != 40 || !strings.Contains(comp, "Modal") {
		t.Fatalf("expected compositor modal layered cleanly in 40 rows; h=%d", gotH)
	}

	// Keybinds overlay opens cleanly
	m.openOverlay(overlayKeybinds)
	if !strings.Contains(m.View(), "Keybindings") || !strings.Contains(m.View(), "Fold/expand Thinking") {
		t.Fatalf("expected Keybindings modal")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	// Thinking Level / Variant picker, direct /effort command, and metaRow badge
	var vCmds []tea.Cmd
	m.handleSlashCommand("/variants", &vCmds)
	vv := m.View()
	if m.overlay != overlayVariants || !strings.Contains(vv, "Select Thinking Level") || !strings.Contains(vv, "xhigh") || !strings.Contains(vv, "max") {
		t.Fatalf("expected Select Thinking Level modal; got:\n%s", vv)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m.handleSlashCommand("/effort xhigh", &vCmds)
	if m.variant != "xhigh" || !strings.Contains(m.renderPromptBox(80), "• xhigh") {
		t.Fatalf("expected variant=xhigh and • xhigh badge in metaRow; variant=%q", m.variant)
	}
	m.handleSlashCommand("/effort off", &vCmds)
	if m.variant != "off" || m.thinking || !strings.Contains(m.renderPromptBox(80), "• think:off") {
		t.Fatalf("expected variant=off, thinking=false, and • think:off badge")
	}
	m.cycleVariant(&vCmds)
	if m.variant != "minimal" {
		t.Fatalf("expected cycleVariant off->minimal, got %q", m.variant)
	}
}

func TestDynamicFooterDirAndContextTips(t *testing.T) {
	m := &tuiModel{
		dir:    "/tmp/some/deep/project",
		branch: "main",
		pal:    defaultPalette(),
		showTPS: true,
	}
	// Context-sensitive tips
	if !strings.Contains(m.dynamicFooterTip(), "/ commands") {
		t.Fatalf("expected home tip, got %q", m.dynamicFooterTip())
	}
	m.acMode = acSlash
	if !strings.Contains(m.dynamicFooterTip(), "Tab complete") {
		t.Fatalf("expected slash tip, got %q", m.dynamicFooterTip())
	}
	m.acMode = acMention
	if !strings.Contains(m.dynamicFooterTip(), "Tab/Enter insert") {
		t.Fatalf("expected mention tip, got %q", m.dynamicFooterTip())
	}
	m.acMode = acNone
	m.shellMode = true
	if !strings.Contains(m.dynamicFooterTip(), "shell") {
		t.Fatalf("expected shell tip, got %q", m.dynamicFooterTip())
	}
	m.shellMode = false
	m.busy = true
	m.liveTPS = 52.3
	if !strings.Contains(m.dynamicFooterTip(), "52.3 tok/s") {
		t.Fatalf("expected busy TPS tip, got %q", m.dynamicFooterTip())
	}
	m.busy = false
	m.attachments = []string{"a.go", "b.png"}
	if !strings.Contains(m.dynamicFooterTip(), "2 files") {
		t.Fatalf("expected attachment tip, got %q", m.dynamicFooterTip())
	}
	m.attachments = nil
	m.findQuery = "foo"
	if !strings.Contains(m.dynamicFooterTip(), "/find clear") {
		t.Fatalf("expected find tip, got %q", m.dynamicFooterTip())
	}
	m.findQuery = ""
	m.openTabs = []db.SessionInfo{{ID: "1"}, {ID: "2"}}
	if !strings.Contains(m.dynamicFooterTip(), "Alt+1–2") {
		t.Fatalf("expected tabs tip, got %q", m.dynamicFooterTip())
	}
	m.openTabs = nil

	// Width invariants & middle truncation
	f80 := m.renderDynamicFooter(78)
	if w := lipglossWidth(f80); w != 80 {
		t.Fatalf("expected footer width 80 (78+2 padding), got %d line=%q", w, stripANSI(f80))
	}
	if !strings.Contains(stripANSI(f80), "/tmp/some/deep/project:main") {
		t.Fatalf("expected full cwd:branch in 80-col footer; got %q", stripANSI(f80))
	}
	f40 := m.renderDynamicFooter(38)
	if w := lipglossWidth(f40); w != 40 {
		t.Fatalf("expected narrow footer width 40, got %d line=%q", w, stripANSI(f40))
	}
	if !strings.Contains(stripANSI(f40), "project:main") {
		t.Fatalf("expected middle-truncated footer to preserve project:main; got %q", stripANSI(f40))
	}
}

func TestPromptHistoryUndoAndImagePreview(t *testing.T) {
	ed := newPromptEditor("Ask...")
	ed.AddHistory("first prompt")
	ed.AddHistory("second prompt")
	ed.SetValue("draft")
	ed.CursorEnd()

	// Up recalls history, Down restores draft
	ed.Update(tea.KeyMsg{Type: tea.KeyUp})
	if ed.Value() != "second prompt" {
		t.Fatalf("expected second prompt, got %q", ed.Value())
	}
	ed.Update(tea.KeyMsg{Type: tea.KeyUp})
	if ed.Value() != "first prompt" {
		t.Fatalf("expected first prompt, got %q", ed.Value())
	}
	ed.Update(tea.KeyMsg{Type: tea.KeyDown})
	ed.Update(tea.KeyMsg{Type: tea.KeyDown})
	if ed.Value() != "draft" {
		t.Fatalf("expected draft restored, got %q", ed.Value())
	}

	// Ctrl+Z undoes edits
	ed.InsertRunes([]rune(" edited"))
	if ed.Value() != "draft edited" {
		t.Fatalf("expected 'draft edited', got %q", ed.Value())
	}
	ed.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
	if ed.Value() != "draft" {
		t.Fatalf("expected Ctrl+Z undo to restore 'draft', got %q", ed.Value())
	}

	// Half-block PNG image preview
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: 250, G: 103, B: 0, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	preview := renderImageHalfBlocks(buf.Bytes(), 16, 8)
	if !strings.Contains(preview, "▀") {
		t.Fatalf("expected half-block image thumbnail, got %q", preview)
	}

	// Draft image thumbnail strip above prompt box
	tmpImg := filepath.Join(t.TempDir(), "sample.png")
	if err := os.WriteFile(tmpImg, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	strip := renderDraftImageStrip([]string{tmpImg}, 60, paletteForTheme("opencode"))
	if len(strip) < 2 || !strings.Contains(stripANSI(strip[0]), "8x8") {
		t.Fatalf("expected draft image strip with dimensions, got %v", strip)
	}
	if detectImageMIME("photo.webp") != "image/webp" {
		t.Fatalf("expected image/webp MIME detection")
	}

	// Interactive Terminal & LSP modal rendering
	m := &tuiModel{
		width:     80,
		height:    24,
		pal:       paletteForTheme("opencode"),
		ptyStatus: "running",
		ptyOutput: "hello\x1b[32m world\x1b[0m\n",
		ptyInput:  textinput.New(),
		input:     newPromptEditor("Ask anything..."),
		ready:     true,
	}
	termView := stripANSI(m.renderTerminalModal())
	if !strings.Contains(termView, "LIVE") || !strings.Contains(termView, "hello world") {
		t.Fatalf("unexpected terminal modal render:\n%s", termView)
	}
	lspView := stripANSI(m.renderLSPModal())
	if !strings.Contains(lspView, "Probed Servers") || !strings.Contains(lspView, "Warm Active Sessions") {
		t.Fatalf("unexpected LSP modal render:\n%s", lspView)
	}

	// Inline tool card diff summary & expanded unified diff
	badge, expanded := toolDiffSummary("edit", `{"filePath":"a.go","oldString":"foo\nbar","newString":"baz"}`, 60, paletteForTheme("opencode"), true)
	if !strings.Contains(stripANSI(badge), "+1/-2") || !strings.Contains(stripANSI(expanded), "-foo") || !strings.Contains(stripANSI(expanded), "+baz") {
		t.Fatalf("unexpected tool inline diff: badge=%q expanded=%q", stripANSI(badge), stripANSI(expanded))
	}
	// Clipboard image path detection
	if got := parseImagePathIfExists(tmpImg, ""); got != tmpImg {
		t.Fatalf("expected clipboard image path detected, got %q", got)
	}
	// Scroll-lock badge
	if !strings.Contains(stripANSI(renderScrollLockBadge(60, paletteForTheme("opencode"))), "Latest") {
		t.Fatalf("expected scroll-lock badge text")
	}
	// Built-in AgentMemory modal rendering
	m.memScope = "all"
	m.memItems = []db.MemoryEntry{{ID: "mem_1", Scope: "project", Content: "Uses Bubble Tea", Tags: []string{"ui"}, LinkCount: 1}}
	m.memStats = db.MemoryStatsInfo{Total: 1, Project: 1, Links: 1}
	memView := stripANSI(m.renderMemoryModal())
	if !strings.Contains(memView, "AgentMemory (Built-in Permanent)") || !strings.Contains(memView, "Uses Bubble Tea") {
		t.Fatalf("unexpected memory modal render:\n%s", memView)
	}
	// Built-in sequential-thinking card & /thoughts modal
	scard := stripANSI(renderSequentialThoughtCard(`{"thought":"Break into steps","thoughtNumber":1,"totalThoughts":3,"revisesThought":0,"branchId":"alt"}`, "completed", 0, 70, paletteForTheme("opencode"), false))
	if !strings.Contains(scard, "Thought 1/3") || !strings.Contains(scard, "alt") || !strings.Contains(scard, "Break into steps") {
		t.Fatalf("unexpected sequential thought card:\n%s", scard)
	}
	thView := stripANSI(m.renderThoughtsModal())
	if !strings.Contains(thView, "Sequential Thinking (Built-in Permanent)") {
		t.Fatalf("unexpected thoughts modal render:\n%s", thView)
	}
	// Built-in Playwright CDP browser modal
	brView := stripANSI(m.renderBrowserModal())
	if !strings.Contains(brView, "Playwright CDP Browser (Built-in Permanent)") {
		t.Fatalf("unexpected browser modal render:\n%s", brView)
	}
}

func lipglossWidth(s string) int {
	return len([]rune(stripANSI(s)))
}

func stripANSI(s string) string {
	var out []rune
	inEsc := false
	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			continue
		}
		if inEsc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}
		out = append(out, r)
	}
	return string(out)
}
