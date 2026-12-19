package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/dzshowrav/dz-harness/internal/browser"
	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/models"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/provider"
	"github.com/dzshowrav/dz-harness/internal/runner"
	"github.com/dzshowrav/dz-harness/internal/server"
	"github.com/dzshowrav/dz-harness/internal/thinking"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// Options configures the interactive TUI or `mini` interface.
type Options struct {
	Endpoint server.Endpoint
	Mini     bool
	Continue bool
	Session  string
	Fork     bool
	Model    string
	Agent    string
	Prompt   string
	Auto     bool
	Demo     bool
}

type overlayMode int

const (
	overlayNone overlayMode = iota
	overlayCommands
	overlayModels
	overlayAgents
	overlaySessions
	overlayThemes
	overlaySettings
	overlayMCPs
	overlayConnect
	overlaySkills
	overlayWorktrees
	overlayTimeline
	overlayFind
	overlayInfo
	overlayDiff
	overlayPermission
	overlayQuestion
	overlaySubagents
	overlayKeybinds
	overlayVariants
	overlayTerminal
	overlayLSP
	overlayMemory
	overlayThoughts
	overlayBrowser
	overlayStash
	overlayExperiments
	overlayMedia
)

type animTickMsg struct{}

type permPromptState struct {
	ID        string
	SessionID string
	Action    string
	Resource  string
	Reason    string
}

type questionItem struct {
	Header   string
	Question string
	Options  []string
}

type chatTool struct {
	ID        string
	Name      string
	Status    string // "running", "completed", "error"
	Input     string
	Output    string
	StartedAt time.Time
	EndedAt   time.Time
}

type chatEntry struct {
	Role      string // "user", "assistant", "system", "error"
	Agent     string
	Model     string
	Text      string
	Reasoning string
	Tools     []chatTool
	Timestamp time.Time
}

type serverEventMsg struct {
	Evt server.Event
}

type serverStreamClosedMsg struct {
	Err error
}

type promptSubmittedMsg struct {
	Err error
}

type loadedDataMsg struct {
	Session  db.SessionInfo
	Messages []db.SessionMessage
	Models   []models.ModelInfo
	Agents   []string
	Sessions []db.SessionInfo
	Todos    []map[string]any
	Branch   string
}

type tuiModel struct {
	ctx       context.Context
	opts      Options
	dir       string
	pal       Palette
	themeName string
	cliPath   string
	cliCfg    config.CLIConfig
	width     int
	height    int
	ready     bool
	sidebar   bool
	thinking  bool
	busy      bool
	sessionID string
	sesTitle  string
	agentName string
	modelRef  string
	branch    string
	tokensIn  int64
	tokensOut int64
	cost      float64

	entries  []chatEntry
	models   []models.ModelInfo
	agents   []string
	sessions []db.SessionInfo

	viewport viewport.Model
	input    promptEditor
	spin     spinner.Model

	overlay      overlayMode
	filterInput  textinput.Model
	overlayIndex int
	prevTheme    string
	infoModal        infoDialogState
	connectInteg     string
	connectPromptKey bool
	customStep       int // 0=off, 1=id, 2=baseURL, 3=apiKey, 4=models
	customID         string
	customBaseURL    string
	customAPIKey     string
	customWire       string

	acMode  acMode
	acItems []acItem
	acIndex int
	acStart int

	shellMode bool
	toastText string
	toastSeq  int

	mcps         []mcpStatusEntry
	skills       []skillItem
	commands     []commandItem
	worktrees    []worktreeEntry
	integrations []integrationEntry
	files        []string

	reverted []chatEntry

	animations     bool
	spinnerStyle   string
	sound          bool
	showTPS        bool
	renderMarkdown bool
	expandTools    bool
	showTabs       bool
	animFrame      int
	animLoopActive bool
	toastStart     time.Time
	streamStart    time.Time
	streamChars    int
	liveTPS        float64

	entryLineOffsets []int
	findQuery        string
	diffText         string
	diffScroll       int
	openTabs          []db.SessionInfo
	permPrompt        *permPromptState
	questionItems     []questionItem
	questionCallID    string
	questionStep      int
	questionAnswers   []string
	questionCustom    bool
	activeTodos       []map[string]any
	stepTrayHidden    bool
	stepTrayPinned    bool
	phaseTimer        activityPhaseTimer
	lastTrayH         int
	thinkingCollapsed bool
	variant           string
	mouseEnabled      bool
	diffSplit         bool
	keybinds          map[string]string
	keybindEdit       string
	attachments       []string
	ptyID             string
	ptyStatus         string
	ptyOutput         string
	ptyScroll         int
	ptyInput          textinput.Model
	lspStatus         lspStatusMsg
	pinnedSessions    map[string]bool
	pinnedModels      map[string]bool
	sessionRenameID   string
	autoMemory        bool
	memItems          []db.MemoryEntry
	memStats          db.MemoryStatsInfo
	memScope          string
	memQuery          string
	memInputMode      string
	memInput          textinput.Model
	seqState          thinking.SessionState
	browserStatus     browser.StatusInfo
	subagents         []db.SessionInfo
	draftBySession    map[string]string
	stashEntries      []stashEntry
	inlineMath        bool
	freeModelsOnly    bool
	showDevTools      bool
	mediaPath         string
	mediaZoom         int

	eventCh chan tea.Msg
}

// Run launches the interactive Bubble Tea TUI (or non-TTY runner fallback).
func Run(ctx context.Context, opts Options) error {
	if opts.Demo {
		pal := defaultPalette()
		badge := lipgloss.NewStyle().Bold(true).Foreground(pal.Bg).Background(pal.Primary).Padding(0, 1).Render(version.Brand)
		title := lipgloss.NewStyle().Foreground(pal.Text).Bold(true).Render("v" + version.Version + " (mini demo)")
		fmt.Println(badge + " " + title)
		fmt.Println(lipgloss.NewStyle().Foreground(pal.TextMuted).Render("Demo session active. Interactive TUI ready."))
		return nil
	}

	fi, err := os.Stdin.Stat()
	isTTY := err == nil && (fi.Mode()&os.ModeCharDevice) != 0
	if !isTTY && opts.Prompt != "" {
		return runner.RunNonInteractive(ctx, runner.RunInput{
			Endpoint: opts.Endpoint,
			Message:  []string{opts.Prompt},
			Continue: opts.Continue,
			Session:  opts.Session,
			Fork:     opts.Fork,
			Model:    opts.Model,
			Agent:    opts.Agent,
			Format:   "default",
			Auto:     opts.Auto,
		})
	}

	dir, _ := os.Getwd()
	g, _ := paths.Resolve()
	cliCfg, cliPath, _ := config.LoadCLIConfig(g)
	if cliCfg == nil {
		cliCfg = config.CLIConfig{}
	}
	themeName, _ := cliCfg["theme"].(string)
	if themeName == "" {
		themeName = "opencode"
	}
	pal := paletteForTheme(themeName)

	ti := newPromptEditor("Ask anything... (/ commands, @ files, ! shell)")
	ti.Focus()

	fiInput := textinput.New()
	fiInput.Placeholder = "Type to filter..."
	fiInput.Prompt = "> "
	fiInput.PromptStyle = lipgloss.NewStyle().Foreground(pal.Primary).Bold(true)
	fiInput.TextStyle = lipgloss.NewStyle().Foreground(pal.Text)

	ptyIn := textinput.New()
	ptyIn.Placeholder = "shell command (Enter run, Ctrl+C interrupt)..."
	ptyIn.Prompt = ""
	ptyIn.TextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#e6edf3"))

	memIn := textinput.New()
	memIn.Placeholder = "Type memory..."
	memIn.Prompt = "> "
	memIn.TextStyle = lipgloss.NewStyle().Foreground(pal.Text)

	autoMemory := true
	if v, ok := cliCfg["autoMemory"].(bool); ok {
		autoMemory = v
	}
	inlineMath := true
	if v, ok := cliCfg["inlineMath"].(bool); ok {
		inlineMath = v
	}
	freeModelsOnly, _ := cliCfg["freeModelsOnly"].(bool)
	showDevTools, _ := cliCfg["showDevTools"].(bool)

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(pal.Primary)

	agentName := opts.Agent
	if agentName == "" {
		agentName = "build"
	}
	modelRef := opts.Model
	if modelRef == "" {
		if savedModel, ok := cliCfg["model"].(string); ok && savedModel != "" {
			modelRef = savedModel
		} else {
			modelRef = "opencode/big-pickle"
		}
	}
	sidebar := !opts.Mini
	if savedSB, ok := cliCfg["sidebar"].(bool); ok && !opts.Mini {
		sidebar = savedSB
	}
	animations := true
	if v, ok := cliCfg["animations"].(bool); ok {
		animations = v
	}
	spinnerStyle := "block-soft-slide"
	if v, ok := cliCfg["spinner"].(string); ok && v != "" {
		spinnerStyle = v
	}
	sound := false
	if v, ok := cliCfg["sound"].(bool); ok {
		sound = v
	}
	showTPS := true
	if v, ok := cliCfg["tps"].(bool); ok {
		showTPS = v
	}
	renderMD := true
	if v, ok := cliCfg["markdown"].(bool); ok {
		renderMD = v
	}
	expandTools := false
	if v, ok := cliCfg["expandTools"].(bool); ok {
		expandTools = v
	}
	showTabs := false
	if v, ok := cliCfg["showTabs"].(bool); ok {
		showTabs = v
	}
	thinking := true
	if v, ok := cliCfg["thinking"].(bool); ok {
		thinking = v
	}
	variant := "default"
	if v, ok := cliCfg["variant"].(string); ok && isValidVariant(v) {
		variant = strings.ToLower(strings.TrimSpace(v))
	}
	mouseEnabled := true
	if v, ok := cliCfg["mouse"].(bool); ok {
		mouseEnabled = v
	}
	keybinds := resolveKeybinds(cliCfg["keybinds"])

	m := &tuiModel{
		ctx:            ctx,
		opts:           opts,
		dir:            dir,
		pal:            pal,
		themeName:      themeName,
		cliPath:        cliPath,
		cliCfg:         cliCfg,
		width:          80,
		height:         24,
		sidebar:        sidebar,
		thinking:       thinking,
		variant:        variant,
		mouseEnabled:   mouseEnabled,
		keybinds:       keybinds,
		pinnedSessions: loadStringSet(cliCfg, "pinnedSessions"),
		pinnedModels:   loadStringSet(cliCfg, "pinnedModels"),
		autoMemory:     autoMemory,
		inlineMath:     inlineMath,
		freeModelsOnly: freeModelsOnly,
		showDevTools:   showDevTools,
		draftBySession: map[string]string{},
		stashEntries:   loadStashEntries(),
		mediaZoom:      1,
		memScope:       "all",
		memInput:       memIn,
		animations:     animations,
		spinnerStyle:   spinnerStyle,
		sound:          sound,
		showTPS:        showTPS,
		renderMarkdown: renderMD,
		expandTools:    expandTools,
		showTabs:       showTabs,
		agentName:      agentName,
		modelRef:       modelRef,
		input:          ti,
		filterInput:    fiInput,
		ptyInput:       ptyIn,
		spin:           sp,
		eventCh:        make(chan tea.Msg, 128),
	}
	m.resizeLayout()
	m.refreshViewport()

	teaOpts := []tea.ProgramOption{tea.WithAltScreen()}
	if mouseEnabled {
		teaOpts = append(teaOpts, tea.WithMouseCellMotion())
	}

	p := tea.NewProgram(m, teaOpts...)
	_, runErr := p.Run()
	return runErr
}

func (m *tuiModel) animTickCmd() tea.Cmd {
	d := 75 * time.Millisecond
	if !m.busy && m.toastText == "" {
		if len(m.entries) == 0 {
			d = 110 * time.Millisecond
		} else {
			d = 220 * time.Millisecond
		}
	}
	return tea.Tick(d, func(time.Time) tea.Msg {
		return animTickMsg{}
	})
}

func (m *tuiModel) ensureAnimTickCmd() tea.Cmd {
	if !m.animations || m.animLoopActive {
		return nil
	}
	m.animLoopActive = true
	return m.animTickCmd()
}

func (m *tuiModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.spin.Tick,
		textinput.Blink,
		m.bootstrapCmd(),
		m.loadExtrasCmd(),
		m.listenSSECmd(),
	}
	if cmd := m.ensureAnimTickCmd(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	if m.mouseEnabled {
		cmds = append(cmds, tea.EnableMouseCellMotion)
	}
	return tea.Batch(cmds...)
}

func parseModelRef(ref string) *db.ModelRef {
	p, id, ok := strings.Cut(strings.TrimSpace(ref), "/")
	if !ok || p == "" || id == "" {
		return nil
	}
	return &db.ModelRef{ProviderID: p, ID: id}
}

func (m *tuiModel) bootstrapCmd() tea.Cmd {
	return func() tea.Msg {
		var out loadedDataMsg
		if bOut, err := exec.Command("git", "-C", m.dir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
			out.Branch = strings.TrimSpace(string(bOut))
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/model?directory="+url.QueryEscape(m.dir), nil, nil); err == nil {
			var res struct {
				Data []models.ModelInfo `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			out.Models = res.Data
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/agent?directory="+url.QueryEscape(m.dir), nil, nil); err == nil {
			var res struct {
				Data []struct {
					ID     string `json:"id"`
					Mode   string `json:"mode"`
					Hidden bool   `json:"hidden"`
				} `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			for _, a := range res.Data {
				if !a.Hidden && a.Mode != "subagent" {
					out.Agents = append(out.Agents, a.ID)
				}
			}
		}
		if len(out.Agents) == 0 {
			out.Agents = []string{"build", "plan"}
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session?parentID=null&limit=30&directory="+url.QueryEscape(m.dir), nil, nil); err == nil {
			var res struct {
				Data []db.SessionInfo `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			out.Sessions = res.Data
		}
		sid := m.opts.Session
		if sid == "" && m.opts.Continue && len(out.Sessions) > 0 {
			sid = out.Sessions[0].ID
			out.Session = out.Sessions[0]
		} else if sid != "" {
			if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(sid), nil, nil); err == nil {
				if resp.StatusCode == http.StatusOK {
					_ = json.NewDecoder(resp.Body).Decode(&out.Session)
				}
				_ = resp.Body.Close()
			}
		}
		if out.Session.ID == "" {
			payload := map[string]any{
				"id":       sid,
				"agent":    m.agentName,
				"location": db.LocationRef{Directory: m.dir},
			}
			if mr := parseModelRef(m.modelRef); mr != nil {
				mr.Variant = m.variant
				payload["model"] = mr
			}
			if resp, err := m.opts.Endpoint.PostJSON("/api/session", payload); err == nil {
				_ = json.NewDecoder(resp.Body).Decode(&out.Session)
				_ = resp.Body.Close()
			}
		}
		if out.Session.ID != "" {
			if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(out.Session.ID)+"/message", nil, nil); err == nil {
				var res struct {
					Data []db.SessionMessage `json:"data"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&res)
				_ = resp.Body.Close()
				out.Messages = res.Data
			}
			if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(out.Session.ID)+"/todo", nil, nil); err == nil {
				var res struct {
					Todos []map[string]any `json:"todos"`
				}
				_ = json.NewDecoder(resp.Body).Decode(&res)
				_ = resp.Body.Close()
				out.Todos = res.Todos
			}
		}
		return out
	}
}

func (m *tuiModel) listenSSECmd() tea.Cmd {
	go func() {
		req, err := http.NewRequestWithContext(m.ctx, http.MethodGet, strings.TrimRight(m.opts.Endpoint.URL, "/")+"/api/event", nil)
		if err != nil {
			m.eventCh <- serverStreamClosedMsg{Err: err}
			return
		}
		req.Header = m.opts.Endpoint.Headers()
		resp, err := (&http.Client{}).Do(req)
		if err != nil {
			m.eventCh <- serverStreamClosedMsg{Err: err}
			return
		}
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var evt server.Event
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &evt) == nil {
				m.eventCh <- serverEventMsg{Evt: evt}
			}
		}
		m.eventCh <- serverStreamClosedMsg{Err: sc.Err()}
	}()
	return m.waitEventCmd()
}

func (m *tuiModel) waitEventCmd() tea.Cmd {
	return func() tea.Msg {
		return <-m.eventCh
	}
}

func (m *tuiModel) sendPromptCmd(text string, images ...provider.ImagePart) tea.Cmd {
	sid := m.sessionID
	agent := m.agentName
	modelRef := parseModelRef(m.modelRef)
	if modelRef != nil {
		modelRef.Variant = m.variant
	}
	auto := m.opts.Auto
	return func() tea.Msg {
		payload := map[string]any{
			"id":    db.NewID("msg"),
			"text":  text,
			"agent": agent,
			"auto":  auto,
		}
		if modelRef != nil {
			payload["model"] = modelRef
		}
		if len(images) > 0 {
			payload["images"] = images
		}
		resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/prompt", payload)
		if err != nil {
			return promptSubmittedMsg{Err: err}
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return promptSubmittedMsg{Err: fmt.Errorf("server returned HTTP %d", resp.StatusCode)}
		}
		return promptSubmittedMsg{}
	}
}

func (m *tuiModel) switchAgentCmd(agentID string) tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		if sid != "" {
			resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/agent", map[string]any{"agent": agentID})
			if err == nil {
				_ = resp.Body.Close()
			}
		}
		return nil
	}
}

func (m *tuiModel) switchModelCmd(ref string) tea.Cmd {
	sid := m.sessionID
	variant := m.variant
	return func() tea.Msg {
		if sid != "" && strings.Contains(ref, "/") {
			parts := strings.SplitN(ref, "/", 2)
			resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/model", map[string]any{
				"model": db.ModelRef{ProviderID: parts[0], ID: parts[1], Variant: variant},
			})
			if err == nil {
				_ = resp.Body.Close()
			}
		}
		return nil
	}
}

func (m *tuiModel) loadSessionCmd(sid string) tea.Cmd {
	return func() tea.Msg {
		var out loadedDataMsg
		out.Models = m.models
		out.Agents = m.agents
		out.Sessions = m.sessions
		out.Branch = m.branch
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(sid), nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Session)
			_ = resp.Body.Close()
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(sid)+"/message", nil, nil); err == nil {
			var res struct {
				Data []db.SessionMessage `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			out.Messages = res.Data
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(sid)+"/todo", nil, nil); err == nil {
			var res struct {
				Todos []map[string]any `json:"todos"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			out.Todos = res.Todos
		}
		return out
	}
}

func (m *tuiModel) newSessionCmd() tea.Cmd {
	return func() tea.Msg {
		var out loadedDataMsg
		out.Models = m.models
		out.Agents = m.agents
		out.Branch = m.branch
		payload := map[string]any{
			"agent":    m.agentName,
			"location": db.LocationRef{Directory: m.dir},
		}
		if mr := parseModelRef(m.modelRef); mr != nil {
			payload["model"] = mr
		}
		if resp, err := m.opts.Endpoint.PostJSON("/api/session", payload); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Session)
			_ = resp.Body.Close()
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session?parentID=null&limit=30&directory="+url.QueryEscape(m.dir), nil, nil); err == nil {
			var res struct {
				Data []db.SessionInfo `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			out.Sessions = res.Data
		}
		return out
	}
}

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeLayout()
		m.refreshViewport()

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		if m.busy && !m.animations {
			if m.trayHeight(m.mainPaneWidth()) != m.lastTrayH {
				m.resizeLayout()
			}
			m.refreshViewport()
		}
		cmds = append(cmds, cmd)

	case animTickMsg:
		if m.animations {
			m.animFrame++
			m.animLoopActive = true
			if m.busy || len(m.entries) == 0 {
				if m.trayHeight(m.mainPaneWidth()) != m.lastTrayH {
					m.resizeLayout()
				}
				m.refreshViewport()
			}
			cmds = append(cmds, m.animTickCmd())
		} else {
			m.animLoopActive = false
		}

	case diffLoadedMsg:
		if msg.Err != "" {
			cmds = append(cmds, m.setToast("Diff error: "+msg.Err))
		} else {
			m.diffText = msg.Diff
			m.diffScroll = 0
			m.overlay = overlayDiff
		}

	case subagentsLoadedMsg:
		m.subagents = msg.Items

	case ptyStateMsg:
		if msg.Err != "" {
			cmds = append(cmds, m.setToast("PTY: "+msg.Err))
		} else {
			if msg.Snap.ID != "" {
				m.ptyID = msg.Snap.ID
			}
			m.ptyStatus = msg.Snap.Status
			m.ptyOutput = msg.Snap.Output
		}

	case ptyTickMsg:
		if m.overlay == overlayTerminal {
			cmds = append(cmds, m.pollPTYCmd(), m.ptyTickCmd())
		}

	case lspStatusMsg:
		m.lspStatus = msg
		if msg.Err != "" {
			cmds = append(cmds, m.setToast("LSP: "+msg.Err))
		}

	case memoryLoadedMsg:
		if msg.Err != "" {
			cmds = append(cmds, m.setToast("Memory: "+msg.Err))
		} else {
			m.memItems = msg.Items
			m.memStats = msg.Stats
		}

	case memoryLinksMsg:
		var lines []string
		lines = append(lines, "ID:    "+msg.Entry.ID)
		lines = append(lines, "Scope: "+msg.Entry.Scope)
		if len(msg.Entry.Tags) > 0 {
			lines = append(lines, "Tags:  "+strings.Join(msg.Entry.Tags, ", "))
		}
		lines = append(lines, "", msg.Entry.Content, "")
		if len(msg.Links) == 0 {
			lines = append(lines, "Links: (none)")
		} else {
			lines = append(lines, fmt.Sprintf("Links (%d):", len(msg.Links)))
			for _, l := range msg.Links {
				lines = append(lines, fmt.Sprintf("  [%s/%s] %s — %s", l.LinkType, l.Direction, l.OtherID, l.OtherText))
			}
		}
		m.infoModal = infoDialogState{
			Title:  "Memory Details",
			Body:   strings.Join(lines, "\n"),
			Footer: "Esc close",
		}
		m.overlay = overlayInfo

	case thoughtsLoadedMsg:
		if msg.Err != "" {
			cmds = append(cmds, m.setToast("Thoughts: "+msg.Err))
		} else {
			m.seqState = msg.State
		}

	case browserStatusMsg:
		if msg.Err != "" {
			cmds = append(cmds, m.setToast("Browser: "+msg.Err))
		} else {
			m.browserStatus = msg.Status
			if msg.Toast != "" {
				cmds = append(cmds, m.setToast(msg.Toast))
			}
		}

	case loadedDataMsg:
		m.models = msg.Models
		m.agents = msg.Agents
		m.sessions = msg.Sessions
		if msg.Branch != "" {
			m.branch = msg.Branch
		}
		if msg.Session.ID != "" {
			if m.sessionID != "" && m.sessionID != msg.Session.ID {
				m.saveCurrentDraft()
			}
			m.sessionID = msg.Session.ID
			m.restoreSessionDraft(msg.Session.ID)
			m.sesTitle = msg.Session.Title
			m.tokensIn = msg.Session.Tokens.Input
			m.tokensOut = msg.Session.Tokens.Output
			m.cost = msg.Session.Cost
			if msg.Session.Agent != "" {
				m.agentName = msg.Session.Agent
			}
			if msg.Session.Model != nil && msg.Session.Model.ProviderID != "" {
				m.modelRef = msg.Session.Model.ProviderID + "/" + msg.Session.Model.ID
				if msg.Session.Model.Variant != "" && isValidVariant(msg.Session.Model.Variant) {
					m.variant = strings.ToLower(msg.Session.Model.Variant)
				}
			} else if m.modelRef != "" && m.opts.Endpoint.URL != "" {
				cmds = append(cmds, m.switchModelCmd(m.modelRef))
			}
			m.trackTab(msg.Session)
		}
		m.activeTodos = msg.Todos
		m.stepTrayHidden = false
		m.stepTrayPinned = false
		m.phaseTimer.reset()
		m.entries = nil
		for _, hm := range msg.Messages {
			switch hm.Type {
			case "user":
				m.entries = append(m.entries, chatEntry{
					Role:      "user",
					Text:      hm.Text,
					Timestamp: time.UnixMilli(hm.Time.Created),
				})
			case "assistant":
				entry := chatEntry{
					Role:      "assistant",
					Agent:     hm.Agent,
					Text:      hm.Text,
					Timestamp: time.UnixMilli(hm.Time.Created),
				}
				if hm.Model != nil {
					entry.Model = hm.Model.ProviderID + "/" + hm.Model.ID
				}
				for _, p := range hm.Content {
					if p.Type == "reasoning" {
						entry.Reasoning += p.Text
					} else if p.Type == "tool" {
						st, _ := p.State["status"].(string)
						out, _ := p.State["output"].(string)
						inpB, _ := json.Marshal(p.State["input"])
						entry.Tools = append(entry.Tools, chatTool{
							ID: p.ID, Name: p.Name, Status: st, Input: string(inpB), Output: out,
						})
					}
				}
				m.entries = append(m.entries, entry)
			}
		}
		m.resizeLayout()
		m.refreshViewport()
		if m.opts.Prompt != "" && len(m.entries) == 0 && !m.busy {
			p := m.opts.Prompt
			m.opts.Prompt = ""
			m.submitText(p, &cmds)
		}

	case serverEventMsg:
		cmds = append(cmds, m.waitEventCmd())
		m.handleServerEvent(msg.Evt)
		m.refreshViewport()

	case serverStreamClosedMsg:
		cmds = append(cmds, m.setToast("Disconnected from server stream"))

	case toastClearMsg:
		if msg.ID == m.toastSeq {
			m.toastText = ""
		}

	case extraLoadedMsg:
		m.mcps = msg.MCPs
		m.skills = msg.Skills
		m.commands = msg.Commands
		m.worktrees = msg.Worktrees
		m.integrations = msg.Integrations
		m.files = msg.Files

	case shellOutputMsg:
		label := "$ " + msg.Cmd
		if msg.Output != "" {
			label += "\n" + msg.Output
		}
		role := "system"
		if msg.Err {
			role = "error"
		}
		m.entries = append(m.entries, chatEntry{Role: role, Text: label, Timestamp: time.Now()})
		m.refreshViewport()

	case actionResultMsg:
		if msg.Err != "" {
			cmds = append(cmds, m.setToast("Error: "+msg.Err))
		} else if msg.Toast != "" {
			cmds = append(cmds, m.setToast(msg.Toast))
		}
		if msg.Title != "" {
			m.sesTitle = msg.Title
		}
		if msg.Session != nil && msg.Session.ID != "" {
			m.saveCurrentDraft()
			m.sessionID = msg.Session.ID
			m.restoreSessionDraft(msg.Session.ID)
			m.sesTitle = msg.Session.Title
			m.entries = nil
			m.trackTab(*msg.Session)
			m.refreshViewport()
		}
		if msg.InfoDlg != nil {
			m.infoModal = *msg.InfoDlg
			m.overlay = overlayInfo
		}
		if msg.Reload {
			cmds = append(cmds, m.bootstrapCmd(), m.loadExtrasCmd())
		}

	case promptSubmittedMsg:
		if msg.Err != nil {
			m.busy = false
			m.entries = append(m.entries, chatEntry{
				Role:      "error",
				Text:      msg.Err.Error(),
				Timestamp: time.Now(),
			})
			m.refreshViewport()
		}

	case tea.KeyMsg:
		if m.overlay != overlayNone {
			return m, m.handleOverlayKey(msg, &cmds)
		}
		if m.acMode != acNone {
			switch msg.String() {
			case "up", "ctrl+k":
				if len(m.acItems) > 0 {
					m.acIndex = (m.acIndex - 1 + len(m.acItems)) % len(m.acItems)
				}
				return m, nil
			case "down", "ctrl+j":
				if len(m.acItems) > 0 {
					m.acIndex = (m.acIndex + 1) % len(m.acItems)
				}
				return m, nil
			case "pgup", "ctrl+u":
				if len(m.acItems) > 0 {
					step := minInt(acMaxVisibleRows, maxInt(1, m.viewport.Height-4))
					m.acIndex = maxInt(0, m.acIndex-step)
				}
				return m, nil
			case "pgdown":
				if len(m.acItems) > 0 {
					step := minInt(acMaxVisibleRows, maxInt(1, m.viewport.Height-4))
					m.acIndex = minInt(len(m.acItems)-1, m.acIndex+step)
				}
				return m, nil
			case "esc":
				m.acMode = acNone
				return m, nil
			case "tab":
				if len(m.acItems) > 0 && m.acIndex < len(m.acItems) {
					m.applyAutocomplete(m.acItems[m.acIndex], false)
				}
				return m, nil
			case "enter":
				if len(m.acItems) > 0 && m.acIndex < len(m.acItems) {
					sel := m.acItems[m.acIndex]
					if m.acMode == acSlash {
						val := strings.TrimSpace(m.input.Value())
						// If args already typed after space, execute as typed; else run selected command.
						if strings.Contains(val, " ") {
							m.acMode = acNone
							m.input.SetValue("")
							if quit := m.handleSlashCommand(val, &cmds); quit {
								return m, tea.Quit
							}
							m.refreshViewport()
							return m, tea.Batch(cmds...)
						}
						if sel.HasArgs {
							m.applyAutocomplete(sel, true)
							return m, nil
						}
						m.acMode = acNone
						m.input.SetValue("")
						if quit := m.handleSlashCommand("/"+sel.Value, &cmds); quit {
							return m, tea.Quit
						}
						m.refreshViewport()
						return m, tea.Batch(cmds...)
					}
					m.applyAutocomplete(sel, true)
					return m, nil
				}
			}
		}
		// Multi-rune text commits (e.g. Android Termux keyboard words or bracketed paste)
		// must always insert literally into the prompt instead of matching hotkey names.
		if msg.Type == tea.KeyRunes && !msg.Alt && len(msg.Runes) > 1 {
			prevVal := m.input.Value()
			prevH := m.promptBoxHeight()
			m.input.Update(msg)
			if m.promptBoxHeight() != prevH {
				m.resizeLayout()
			}
			if m.input.Value() != prevVal {
				m.acIndex = 0
			}
			m.syncAutocomplete()
			return m, tea.Batch(cmds...)
		}
		switch msg.String() {
		case "ctrl+c":
			if m.busy && m.sessionID != "" {
				m.busy = false
				m.phaseTimer.freeze()
				m.entries = append(m.entries, chatEntry{Role: "system", Text: "Interrupted.", Timestamp: time.Now()})
				m.resizeLayout()
				m.refreshViewport()
				go func() {
					resp, err := m.opts.Endpoint.Do(http.MethodPost, "/api/session/"+url.PathEscape(m.sessionID)+"/interrupt", nil, nil)
					if err == nil {
						_ = resp.Body.Close()
					}
				}()
				return m, tea.Batch(cmds...)
			}
			return m, tea.Quit
		case "ctrl+d":
			if m.input.Value() == "" {
				return m, tea.Quit
			}
		case "esc":
			if m.shellMode {
				m.shellMode = false
				m.input.placeholder = "Ask anything... (/ commands, @ files, ! shell)"
				return m, nil
			}
		case "?":
			if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 && !msg.Alt && strings.TrimSpace(m.input.Value()) == "" {
				m.infoModal = infoDialogState{Title: "Help", Body: buildHelpModalBody(), Footer: "Esc / Enter close"}
				m.overlay = overlayInfo
				return m, nil
			}
		case "!":
			if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 && !msg.Alt && !m.shellMode && strings.TrimSpace(m.input.Value()) == "" {
				m.shellMode = true
				m.input.SetValue("")
				m.input.placeholder = "Run a command... (Esc to return to prompt)"
				return m, nil
			}
		case "tab":
			m.cycleAgent(&cmds)
			return m, tea.Batch(cmds...)
		case "alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6", "alt+7", "alt+8", "alt+9":
			idx := int(msg.String()[4] - '1')
			if idx >= 0 && idx < len(m.openTabs) {
				target := m.openTabs[idx].ID
				if target != "" && target != m.sessionID {
					m.saveCurrentDraft()
					cmds = append(cmds, m.loadSessionCmd(target))
					return m, tea.Batch(cmds...)
				}
			}
		case "pgup":
			m.viewport.PageUp()
			return m, nil
		case "ctrl+u":
			if m.input.Value() == "" {
				m.viewport.PageUp()
				return m, nil
			}
		case "pgdown":
			m.viewport.PageDown()
			return m, nil
		case "enter":
			if msg.Alt {
				break
			}
			val := strings.TrimSpace(m.input.Value())
			if val == "" {
				return m, nil
			}
			m.input.SetValue("")
			m.acMode = acNone
			m.resizeLayout()
			if m.shellMode {
				cmds = append(cmds, m.runShellCmd(val))
				return m, tea.Batch(cmds...)
			}
			if strings.HasPrefix(val, "/") {
				if quit := m.handleSlashCommand(val, &cmds); quit {
					return m, tea.Quit
				}
				m.refreshViewport()
				return m, tea.Batch(cmds...)
			}
			m.submitText(val, &cmds)
			return m, tea.Batch(cmds...)
		default:
			if msg.String() == "alt+g" {
				m.viewport.GotoBottom()
				return m, tea.Batch(cmds...)
			}
			if msg.String() == "ctrl+v" {
				clip, err := readSystemClipboard()
				if err != nil {
					cmds = append(cmds, m.setToast(err.Error()))
					return m, tea.Batch(cmds...)
				}
				if imgPath := parseImagePathIfExists(clip, m.dir); imgPath != "" {
					m.attachments = append(m.attachments, imgPath)
					m.resizeLayout()
					cmds = append(cmds, m.setToast("Attached image from clipboard: "+filepath.Base(imgPath)))
				} else if clip != "" {
					m.input.InsertRunes([]rune(clip))
					m.resizeLayout()
					cmds = append(cmds, m.setToast("Pasted from clipboard"))
				}
				return m, tea.Batch(cmds...)
			}
			if msg.String() == "alt+x" {
				cols := maxInt(40, minInt(90, m.width-10))
				rows := maxInt(6, m.height-11)
				m.overlay = overlayTerminal
				m.ptyInput.Focus()
				cmds = append(cmds, m.startOrRefreshPTYCmd(false, cols, rows), m.ptyTickCmd())
				return m, tea.Batch(cmds...)
			}
			if m.matchActionKey(msg.String(), &cmds) {
				return m, tea.Batch(cmds...)
			}
		}
		prevVal := m.input.Value()
		prevH := m.promptBoxHeight()
		m.input.Update(msg)
		if m.promptBoxHeight() != prevH {
			m.resizeLayout()
		}
		if m.input.Value() != prevVal {
			m.acIndex = 0
		}
		m.syncAutocomplete()

	case tea.MouseMsg:
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m *tuiModel) matchActionKey(k string, cmds *[]tea.Cmd) bool {
	if k == "" {
		return false
	}
	if len(m.keybinds) == 0 {
		m.keybinds = defaultKeybinds()
	}
	for action, bound := range m.keybinds {
		if bound != k {
			continue
		}
		switch action {
		case "palette":
			m.openOverlay(overlayCommands)
			*cmds = append(*cmds, textinput.Blink)
			return true
		case "models":
			m.openOverlay(overlayModels)
			*cmds = append(*cmds, textinput.Blink)
			return true
		case "sessions":
			m.openOverlay(overlaySessions)
			*cmds = append(*cmds, textinput.Blink)
			return true
		case "themes":
			m.openOverlay(overlayThemes)
			*cmds = append(*cmds, textinput.Blink)
			return true
		case "sidebar":
			m.sidebar = !m.sidebar
			m.saveCLISetting("sidebar", m.sidebar)
			m.resizeLayout()
			m.refreshViewport()
			return true
		case "tools":
			m.expandTools = !m.expandTools
			m.saveCLISetting("expandTools", m.expandTools)
			m.refreshViewport()
			*cmds = append(*cmds, m.setToast(fmt.Sprintf("Tool output expanded: %v", m.expandTools)))
			return true
		case "steps":
			m.toggleStepTray(cmds)
			return true
		case "thinkFold":
			m.thinkingCollapsed = !m.thinkingCollapsed
			m.refreshViewport()
			*cmds = append(*cmds, m.setToast(fmt.Sprintf("Thinking collapsed: %v", m.thinkingCollapsed)))
			return true
		case "variant":
			m.cycleVariant(cmds)
			return true
		case "mouse":
			m.mouseEnabled = !m.mouseEnabled
			m.saveCLISetting("mouse", m.mouseEnabled)
			if m.mouseEnabled {
				*cmds = append(*cmds, tea.EnableMouseCellMotion, m.setToast("Mouse capture ON"))
			} else {
				*cmds = append(*cmds, tea.DisableMouse, m.setToast("Mouse capture OFF (native drag copy)"))
			}
			return true
		case "new":
			*cmds = append(*cmds, m.newSessionCmd())
			return true
		}
	}
	return false
}

func (m *tuiModel) submitText(text string, cmds *[]tea.Cmd) {
	m.input.AddHistory(text)
	fullText := text
	displayText := text
	var imgs []provider.ImagePart
	if len(m.attachments) > 0 {
		var attBlocks []string
		var previewBlocks []string
		for _, p := range m.attachments {
			if detectImageMIME(p) != "" {
				imgPart, preview, err := loadImageAttachment(p)
				if err != nil {
					attBlocks = append(attBlocks, fmt.Sprintf("[Image: %s (error: %v)]", filepath.Base(p), err))
					continue
				}
				imgs = append(imgs, *imgPart)
				attBlocks = append(attBlocks, fmt.Sprintf("[Image Attachment: %s (%s)]", imgPart.Name, imgPart.Mime))
				if preview != "" {
					previewBlocks = append(previewBlocks, fmt.Sprintf("🖼 %s\n%s", imgPart.Name, preview))
				}
				continue
			}
			data, err := os.ReadFile(p)
			if err != nil {
				attBlocks = append(attBlocks, fmt.Sprintf("[Attached: %s (unreadable: %v)]", p, err))
				continue
			}
			ext := strings.ToLower(filepath.Ext(p))
			snippet := string(data)
			if len(snippet) > 12000 {
				snippet = snippet[:12000] + "\n... (truncated)"
			}
			attBlocks = append(attBlocks, fmt.Sprintf("```%s\n// %s\n%s\n```", strings.TrimPrefix(ext, "."), filepath.Base(p), snippet))
		}
		if len(attBlocks) > 0 {
			fullText = strings.Join(attBlocks, "\n\n") + "\n\n" + text
		}
		if len(previewBlocks) > 0 {
			displayText = strings.Join(previewBlocks, "\n\n") + "\n" + text
		}
		m.attachments = nil
		m.resizeLayout()
	}
	m.busy = true
	m.streamStart = time.Now()
	m.phaseTimer.setPhase("thinking")
	m.stepTrayHidden = false
	m.streamChars = 0
	m.liveTPS = 0
	m.entries = append(m.entries, chatEntry{
		Role:      "user",
		Text:      displayText,
		Timestamp: time.Now(),
	})
	m.resizeLayout()
	m.refreshViewport()
	*cmds = append(*cmds, m.sendPromptCmd(fullText, imgs...))
	if cmd := m.ensureAnimTickCmd(); cmd != nil {
		*cmds = append(*cmds, cmd)
	}
}

func (m *tuiModel) handleServerEvent(evt server.Event) {
	sid, _ := evt.Data["sessionID"].(string)
	if sid != "" && sid != m.sessionID {
		return
	}
	switch evt.Type {
	case "session.step.started":
		m.streamStart = time.Now()
		m.phaseTimer.setPhase("thinking")
		m.streamChars = 0
		ag, _ := evt.Data["agent"].(string)
		modStr := m.modelRef
		if mm, ok := evt.Data["model"].(map[string]any); ok {
			p, _ := mm["providerID"].(string)
			id, _ := mm["id"].(string)
			if p != "" && id != "" {
				modStr = p + "/" + id
			}
		}
		m.entries = append(m.entries, chatEntry{
			Role:      "assistant",
			Agent:     ag,
			Model:     modStr,
			Timestamp: time.Now(),
		})
		m.resizeLayout()
	case "session.reasoning.delta":
		m.phaseTimer.setPhase("thinking")
		delta, _ := evt.Data["delta"].(string)
		if idx := m.lastAssistantIdx(); idx >= 0 {
			m.entries[idx].Reasoning += delta
		} else {
			m.entries = append(m.entries, chatEntry{Role: "assistant", Agent: m.agentName, Model: m.modelRef, Reasoning: delta, Timestamp: time.Now()})
		}
		if tps, ok := evt.Data["tps"].(float64); ok && tps > 0 {
			m.liveTPS = tps
		}
	case "session.text.delta":
		m.phaseTimer.setPhase("responding")
		delta, _ := evt.Data["delta"].(string)
		if idx := m.lastAssistantIdx(); idx >= 0 {
			m.entries[idx].Text += delta
		} else {
			m.entries = append(m.entries, chatEntry{Role: "assistant", Agent: m.agentName, Model: m.modelRef, Text: delta, Timestamp: time.Now()})
		}
		m.streamChars += len(delta)
		if tps, ok := evt.Data["tps"].(float64); ok && tps > 0 {
			m.liveTPS = tps
		}
	case "session.reasoning.ended":
		if streamed, _ := evt.Data["streamed"].(bool); streamed {
			break
		}
		txt, _ := evt.Data["text"].(string)
		if idx := m.lastAssistantIdx(); idx >= 0 {
			m.entries[idx].Reasoning += txt
		}
	case "session.text.ended":
		if streamed, _ := evt.Data["streamed"].(bool); streamed {
			break
		}
		txt, _ := evt.Data["text"].(string)
		if idx := m.lastAssistantIdx(); idx >= 0 {
			m.entries[idx].Text += txt
		}
	case "session.tool.called":
		id, _ := evt.Data["id"].(string)
		name, _ := evt.Data["name"].(string)
		inpB, _ := json.Marshal(evt.Data["input"])
		if idx := m.lastAssistantIdx(); idx >= 0 {
			m.entries[idx].Tools = append(m.entries[idx].Tools, chatTool{
				ID: id, Name: name, Status: "running", Input: string(inpB), StartedAt: time.Now(),
			})
		}
		m.phaseTimer.setPhase("tool:" + name)
		if m.sound {
			playSoundCue("tool")
		}
	case "session.tool.success":
		id, _ := evt.Data["id"].(string)
		out, _ := evt.Data["content"].(string)
		m.updateTool(id, "completed", out)
	case "session.tool.failed":
		id, _ := evt.Data["id"].(string)
		errMsg := "failed"
		if em, ok := evt.Data["error"].(map[string]any); ok {
			if msg, ok := em["message"].(string); ok {
				errMsg = msg
			}
		}
		m.updateTool(id, "error", errMsg)
	case "todo.updated":
		if arr, ok := evt.Data["todos"].([]any); ok {
			var todos []map[string]any
			for _, it := range arr {
				if mp, ok := it.(map[string]any); ok {
					todos = append(todos, mp)
				}
			}
			m.activeTodos = todos
			if c := computeStepCounts(todos); c.InProgress > 0 || c.Pending > 0 {
				m.stepTrayHidden = false
			}
			m.resizeLayout()
		}
	case "permission.requested":
		id, _ := evt.Data["id"].(string)
		action, _ := evt.Data["action"].(string)
		resource, _ := evt.Data["resource"].(string)
		reason, _ := evt.Data["reason"].(string)
		if m.opts.Auto && id != "" {
			go func() {
				resp, err := m.opts.Endpoint.PostJSON("/api/permission/reply", map[string]any{"id": id, "decision": "once"})
				if err == nil {
					_ = resp.Body.Close()
				}
			}()
			break
		}
		m.permPrompt = &permPromptState{ID: id, SessionID: sid, Action: action, Resource: resource, Reason: reason}
		m.overlayIndex = 0
		m.overlay = overlayPermission
		if m.sound {
			playSoundCue("permission")
		}
	case "question.requested":
		if rawQs, ok := evt.Data["questions"].([]any); ok && len(rawQs) > 0 {
			m.questionCallID, _ = evt.Data["id"].(string)
			m.questionItems = nil
			for _, rq := range rawQs {
				qm, ok := rq.(map[string]any)
				if !ok {
					continue
				}
				qi := questionItem{}
				qi.Header, _ = qm["header"].(string)
				qi.Question, _ = qm["question"].(string)
				if opts, ok := qm["options"].([]any); ok {
					for _, o := range opts {
						switch ov := o.(type) {
						case string:
							qi.Options = append(qi.Options, ov)
						case map[string]any:
							if lbl, ok := ov["label"].(string); ok {
								qi.Options = append(qi.Options, lbl)
							}
						}
					}
				}
				m.questionItems = append(m.questionItems, qi)
			}
			if len(m.questionItems) > 0 {
				m.overlayIndex = 0
				m.overlay = overlayQuestion
				if m.sound {
					playSoundCue("question")
				}
			}
		}
	case "session.updated":
		if t, ok := evt.Data["title"].(string); ok && t != "" {
			m.sesTitle = t
			for i := range m.openTabs {
				if m.openTabs[i].ID == m.sessionID {
					m.openTabs[i].Title = t
				}
			}
		}
	case "session.step.ended":
		if toks, ok := evt.Data["tokens"].(map[string]any); ok {
			if in, ok := toks["input"].(float64); ok {
				m.tokensIn += int64(in)
			}
			if out, ok := toks["output"].(float64); ok {
				m.tokensOut += int64(out)
			}
		}
		if c, ok := evt.Data["cost"].(float64); ok && c > 0 {
			m.cost += c
		}
		if tps, ok := evt.Data["tps"].(float64); ok && tps > 0 {
			m.liveTPS = tps
		}
	case "session.execution.succeeded":
		m.busy = false
		m.phaseTimer.freeze()
		m.resizeLayout()
		if m.sound {
			playSoundCue("ready")
		}
	case "session.execution.failed":
		m.busy = false
		m.phaseTimer.freeze()
		m.resizeLayout()
		errMsg := "execution failed"
		if em, ok := evt.Data["error"].(map[string]any); ok {
			if msg, ok := em["message"].(string); ok {
				errMsg = msg
			}
		}
		m.entries = append(m.entries, chatEntry{Role: "error", Text: errMsg, Timestamp: time.Now()})
		if m.sound {
			playSoundCue("error")
		}
	}
}

func (m *tuiModel) lastAssistantIdx() int {
	for i := len(m.entries) - 1; i >= 0; i-- {
		if m.entries[i].Role == "assistant" {
			return i
		}
	}
	return -1
}

func (m *tuiModel) updateTool(id, status, out string) {
	idx := m.lastAssistantIdx()
	if idx < 0 {
		return
	}
	for i := range m.entries[idx].Tools {
		if m.entries[idx].Tools[i].ID == id {
			m.entries[idx].Tools[i].Status = status
			m.entries[idx].Tools[i].Output = out
			m.entries[idx].Tools[i].EndedAt = time.Now()
			break
		}
	}
	hasRunning := false
	for _, t := range m.entries[idx].Tools {
		if t.Status == "running" {
			hasRunning = true
			m.phaseTimer.setPhase("tool:" + t.Name)
			break
		}
	}
	if !hasRunning && m.busy {
		m.phaseTimer.setPhase("thinking")
	}
}

func (m *tuiModel) cycleAgent(cmds *[]tea.Cmd) {
	if len(m.agents) == 0 {
		return
	}
	cur := 0
	for i, a := range m.agents {
		if a == m.agentName {
			cur = i
			break
		}
	}
	m.agentName = m.agents[(cur+1)%len(m.agents)]
	*cmds = append(*cmds, m.switchAgentCmd(m.agentName))
}

func (m *tuiModel) applyVariant(level string, cmds *[]tea.Cmd) {
	lv := strings.ToLower(strings.TrimSpace(level))
	if !isValidVariant(lv) {
		*cmds = append(*cmds, m.setToast("Invalid level: "+level+" (default/off/minimal/low/medium/high/xhigh/max)"))
		return
	}
	m.variant = lv
	m.saveCLISetting("variant", lv)
	if lv == "off" {
		m.thinking = false
		m.saveCLISetting("thinking", false)
	} else {
		m.thinking = true
		m.saveCLISetting("thinking", true)
	}
	if m.opts.Endpoint.URL != "" {
		*cmds = append(*cmds, m.switchModelCmd(m.modelRef))
	}
	*cmds = append(*cmds, m.setToast("Thinking level: "+lv))
}

func (m *tuiModel) cycleVariant(cmds *[]tea.Cmd) {
	opts := variantLevels()
	cur := 0
	for i, o := range opts {
		if o.ID == m.variant {
			cur = i
			break
		}
	}
	next := opts[(cur+1)%len(opts)].ID
	m.applyVariant(next, cmds)
}

func (m *tuiModel) syncAutocomplete() {
	val := m.input.Value()
	if m.shellMode || val == "" {
		m.acMode = acNone
		m.acItems = nil
		return
	}
	if strings.HasPrefix(val, "/") && !strings.Contains(val, " ") {
		m.acMode = acSlash
		m.acStart = 0
		m.acItems = filterSlashCommands(val, m.commands)
		if m.acIndex >= len(m.acItems) {
			m.acIndex = 0
		}
		return
	}
	// Trigger @ mention on trailing token starting with '@' (rune-indexed for UTF-8 safety)
	rs := []rune(val)
	pos := m.input.Position()
	if pos > len(rs) {
		pos = len(rs)
	}
	before := string(rs[:pos])
	atByteIdx := strings.LastIndex(before, "@")
	if atByteIdx >= 0 && (atByteIdx == 0 || before[atByteIdx-1] == ' ' || before[atByteIdx-1] == '\n') {
		frag := before[atByteIdx:]
		if !strings.ContainsAny(frag, " \t\n") {
			m.acMode = acMention
			m.acStart = len([]rune(before[:atByteIdx]))
			m.acItems = filterMentionItems(frag, m.files, m.agents, m.skills)
			if m.acIndex >= len(m.acItems) {
				m.acIndex = 0
			}
			return
		}
	}
	m.acMode = acNone
	m.acItems = nil
}

func (m *tuiModel) applyAutocomplete(it acItem, addSpace bool) {
	if m.acMode == acSlash {
		txt := "/" + it.Value
		if addSpace || it.HasArgs {
			txt += " "
		}
		m.input.SetValue(txt)
		m.input.CursorEnd()
		m.acMode = acNone
		m.resizeLayout()
		return
	}
	if m.acMode == acMention {
		rs := []rune(m.input.Value())
		pos := m.input.Position()
		if pos > len(rs) {
			pos = len(rs)
		}
		start := m.acStart
		if start > pos {
			start = pos
		}
		rep := "@" + it.Value
		if addSpace {
			rep += " "
		}
		repRunes := []rune(rep)
		before := string(rs[:start])
		after := string(rs[pos:])
		m.input.SetValue(before + rep + after)
		m.input.SetCursor(start + len(repRunes))
		m.acMode = acNone
		m.resizeLayout()
	}
}

func (m *tuiModel) handleSlashCommand(raw string, cmds *[]tea.Cmd) bool {
	parts := strings.Fields(strings.TrimSpace(raw))
	if len(parts) == 0 {
		return false
	}
	argStr := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), parts[0]))
	cmd := findSlashCommand(parts[0], m.commands)
	name := strings.TrimPrefix(strings.ToLower(parts[0]), "/")
	if cmd != nil {
		name = cmd.Name
	}

	switch name {
	case "exit", "quit", "q":
		return true
	case "help":
		m.infoModal = infoDialogState{Title: "Help", Body: buildHelpModalBody(), Footer: "Esc / Enter close"}
		m.overlay = overlayInfo
	case "models":
		m.openOverlay(overlayModels)
	case "agents":
		m.openOverlay(overlayAgents)
	case "sessions", "resume", "continue":
		m.openOverlay(overlaySessions)
	case "themes", "theme":
		m.openOverlay(overlayThemes)
	case "settings":
		m.openOverlay(overlaySettings)
	case "mcps":
		*cmds = append(*cmds, m.loadExtrasCmd())
		m.openOverlay(overlayMCPs)
	case "connect", "login", "auth", "provider":
		*cmds = append(*cmds, m.loadExtrasCmd())
		m.openOverlay(overlayConnect)
	case "skills":
		*cmds = append(*cmds, m.loadExtrasCmd())
		m.openOverlay(overlaySkills)
	case "worktrees":
		*cmds = append(*cmds, m.loadExtrasCmd())
		m.openOverlay(overlayWorktrees)
	case "timeline":
		m.openOverlay(overlayTimeline)
	case "find":
		if strings.EqualFold(argStr, "clear") {
			m.findQuery = ""
			*cmds = append(*cmds, m.setToast("Cleared search highlight"))
			return false
		}
		m.openOverlay(overlayFind)
		if argStr != "" {
			m.filterInput.SetValue(argStr)
			m.filterInput.CursorEnd()
		}
	case "diff":
		*cmds = append(*cmds, m.fetchDiffCmd())
	case "tools":
		m.expandTools = !m.expandTools
		m.saveCLISetting("expandTools", m.expandTools)
		*cmds = append(*cmds, m.setToast(fmt.Sprintf("Tool output expanded: %v", m.expandTools)))
	case "steps", "todos", "checklist":
		switch strings.ToLower(strings.TrimSpace(argStr)) {
		case "clear":
			m.activeTodos = nil
			m.stepTrayHidden = false
			m.stepTrayPinned = false
			m.resizeLayout()
			*cmds = append(*cmds, m.setToast("Cleared step checklist"))
		case "show", "open":
			m.stepTrayHidden = false
			m.stepTrayPinned = true
			m.resizeLayout()
			*cmds = append(*cmds, m.setToast("Steps checklist expanded"))
		case "hide":
			m.stepTrayHidden = true
			m.stepTrayPinned = false
			m.resizeLayout()
			*cmds = append(*cmds, m.setToast("Steps checklist collapsed"))
		default:
			m.toggleStepTray(cmds)
		}
	case "attach":
		if argStr == "" {
			*cmds = append(*cmds, m.setToast("Usage: /attach <file-or-image-path> (or /attach clear)"))
			return false
		}
		if strings.EqualFold(argStr, "clear") {
			m.attachments = nil
			m.resizeLayout()
			*cmds = append(*cmds, m.setToast("Cleared attachments"))
			return false
		}
		target := argStr
		if !filepath.IsAbs(target) {
			target = filepath.Join(m.dir, target)
		}
		if st, err := os.Stat(target); err != nil || st.IsDir() {
			*cmds = append(*cmds, m.setToast("File not found: "+argStr))
			return false
		}
		m.attachments = append(m.attachments, target)
		m.resizeLayout()
		*cmds = append(*cmds, m.setToast("Attached: "+filepath.Base(target)))
	case "preview", "media", "img":
		target := argStr
		if target == "" && len(m.attachments) > 0 {
			target = m.attachments[len(m.attachments)-1]
		}
		if target == "" {
			*cmds = append(*cmds, m.setToast("Usage: /preview <image-path> (or attach an image first)"))
			return false
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(m.dir, target)
		}
		m.mediaPath = target
		if m.mediaZoom < 1 {
			m.mediaZoom = 1
		}
		m.overlay = overlayMedia
	case "stash":
		act := strings.ToLower(strings.TrimSpace(argStr))
		if act == "save" || act == "push" {
			if !m.stashCurrentPrompt(cmds) {
				*cmds = append(*cmds, m.setToast("Prompt is empty; nothing to stash"))
			}
			return false
		}
		m.stashEntries = loadStashEntries()
		m.openOverlay(overlayStash)
	case "free":
		m.freeModelsOnly = true
		m.openOverlay(overlayModels)
	case "experiments":
		m.openOverlay(overlayExperiments)
	case "devtools":
		m.showDevTools = !m.showDevTools
		m.saveCLISetting("showDevTools", m.showDevTools)
		m.resizeLayout()
		*cmds = append(*cmds, m.setToast(fmt.Sprintf("DevTools bar: %v", m.showDevTools)))
	case "subagents":
		*cmds = append(*cmds, m.loadSubagentsCmd())
		m.openOverlay(overlaySubagents)
	case "terminal", "pty", "term", "console":
		cols := maxInt(40, minInt(90, m.width-10))
		rows := maxInt(6, m.height-11)
		m.overlay = overlayTerminal
		m.ptyInput.Focus()
		*cmds = append(*cmds, m.startOrRefreshPTYCmd(false, cols, rows), m.ptyTickCmd())
	case "lsp":
		m.overlay = overlayLSP
		*cmds = append(*cmds, m.loadLSPStatusCmd())
	case "memory", "mem", "memories":
		m.memInputMode = ""
		m.overlayIndex = 0
		m.overlay = overlayMemory
		*cmds = append(*cmds, m.loadMemoryCmd())
	case "thoughts", "seq", "sequential":
		m.overlayIndex = 0
		m.overlay = overlayThoughts
		*cmds = append(*cmds, m.loadThoughtsCmd())
	case "browser", "pw", "playwright":
		m.overlayIndex = 0
		m.overlay = overlayBrowser
		*cmds = append(*cmds, m.loadBrowserStatusCmd())
	case "keybinds":
		m.keybindEdit = ""
		m.openOverlay(overlayKeybinds)
	case "mouse":
		m.mouseEnabled = !m.mouseEnabled
		m.saveCLISetting("mouse", m.mouseEnabled)
		if m.mouseEnabled {
			*cmds = append(*cmds, tea.EnableMouseCellMotion, m.setToast("Mouse capture ON"))
		} else {
			*cmds = append(*cmds, tea.DisableMouse, m.setToast("Mouse capture OFF (native drag copy)"))
		}
	case "status":
		m.infoModal = m.buildStatusModal()
		m.overlay = overlayInfo
	case "debug":
		m.infoModal = m.buildDebugModal()
		m.overlay = overlayInfo
	case "usage":
		m.infoModal = m.buildUsageModal()
		m.overlay = overlayInfo
	case "pair", "web":
		*cmds = append(*cmds, m.pairCmd())
	case "reload":
		*cmds = append(*cmds, m.reloadConfigCmd())
	case "fork":
		*cmds = append(*cmds, m.forkSessionCmd())
	case "compact":
		*cmds = append(*cmds, m.compactSessionCmd())
	case "export":
		*cmds = append(*cmds, m.exportSessionCmd())
	case "copy":
		for i := len(m.entries) - 1; i >= 0; i-- {
			if m.entries[i].Role == "assistant" && strings.TrimSpace(m.entries[i].Text) != "" {
				*cmds = append(*cmds, m.setToast(copyToClipboard(m.entries[i].Text)))
				return false
			}
		}
		*cmds = append(*cmds, m.setToast("No assistant response to copy"))
	case "undo":
		if m.sessionID != "" && m.opts.Endpoint.URL != "" {
			*cmds = append(*cmds, m.revertTurnCmd())
			return false
		}
		if len(m.entries) > 0 {
			last := m.entries[len(m.entries)-1]
			m.reverted = append(m.reverted, last)
			m.entries = m.entries[:len(m.entries)-1]
			*cmds = append(*cmds, m.setToast("Reverted last turn (/redo to restore)"))
		}
	case "redo":
		if m.sessionID != "" && m.opts.Endpoint.URL != "" {
			*cmds = append(*cmds, m.unrevertTurnCmd())
			return false
		}
		if len(m.reverted) > 0 {
			last := m.reverted[len(m.reverted)-1]
			m.reverted = m.reverted[:len(m.reverted)-1]
			m.entries = append(m.entries, last)
			*cmds = append(*cmds, m.setToast("Restored reverted turn"))
		}
	case "rename":
		if argStr == "" {
			*cmds = append(*cmds, m.setToast("Usage: /rename <new title>"))
			return false
		}
		*cmds = append(*cmds, m.renameSessionCmd(argStr))
	case "cd":
		if argStr == "" {
			*cmds = append(*cmds, m.setToast("Usage: /cd <directory>"))
			return false
		}
		target := argStr
		if !filepath.IsAbs(target) {
			target = filepath.Join(m.dir, target)
		}
		if st, err := os.Stat(target); err != nil || !st.IsDir() {
			*cmds = append(*cmds, m.setToast("Not a directory: "+argStr))
			return false
		}
		_ = os.Chdir(target)
		m.dir = target
		*cmds = append(*cmds, m.setToast("Changed directory to "+filepath.Base(target)), m.bootstrapCmd(), m.loadExtrasCmd())
	case "new":
		*cmds = append(*cmds, m.newSessionCmd())
	case "thinking", "variants", "effort":
		if argStr != "" {
			if strings.EqualFold(argStr, "toggle") {
				m.thinking = !m.thinking
				m.saveCLISetting("thinking", m.thinking)
				*cmds = append(*cmds, m.setToast(fmt.Sprintf("Thinking display: %v", m.thinking)))
			} else {
				m.applyVariant(argStr, cmds)
			}
			return false
		}
		m.openOverlay(overlayVariants)
	case "sidebar":
		m.sidebar = !m.sidebar
		m.saveCLISetting("sidebar", m.sidebar)
		m.resizeLayout()
	case "clear":
		m.entries = nil
	default:
		if cmd != nil && cmd.Custom {
			for _, c := range m.commands {
				if c.Name == name {
					msg := strings.TrimSpace(c.Template)
					if argStr != "" {
						msg = strings.ReplaceAll(msg, "$ARGUMENTS", argStr)
						if msg == c.Template {
							msg += "\n" + argStr
						}
					}
					if msg != "" {
						m.submitText(msg, cmds)
						return false
					}
				}
			}
		}
		*cmds = append(*cmds, m.setToast("Unknown command: "+parts[0]+" (type /help)"))
	}
	return false
}

func (m *tuiModel) openOverlay(mode overlayMode) {
	m.acMode = acNone
	m.overlay = mode
	m.overlayIndex = 0
	if mode == overlayThemes {
		m.prevTheme = m.themeName
	}
	m.filterInput.SetValue("")
	m.filterInput.EchoMode = textinput.EchoNormal
	m.filterInput.Prompt = "> "
	switch {
	case mode == overlayConnect && m.customStep == 1:
		m.filterInput.Prompt = "ID> "
		m.filterInput.Placeholder = "e.g. ollama, lmstudio, my-api"
	case mode == overlayConnect && m.customStep == 2:
		m.filterInput.Prompt = "URL> "
		m.filterInput.Placeholder = "e.g. http://127.0.0.1:11434/v1"
		if m.customBaseURL != "" {
			m.filterInput.SetValue(m.customBaseURL)
			m.filterInput.CursorEnd()
		}
	case mode == overlayConnect && m.customStep == 3:
		m.filterInput.EchoMode = textinput.EchoPassword
		m.filterInput.Prompt = "Key> "
		m.filterInput.Placeholder = "API key (optional for local, Enter to skip)"
	case mode == overlayConnect && m.customStep == 4:
		m.filterInput.Prompt = "Models> "
		m.filterInput.Placeholder = "Comma-separated (e.g. llama3.2,qwen2.5-coder)"
	case mode == overlayConnect && m.connectPromptKey && m.connectInteg != "":
		m.filterInput.EchoMode = textinput.EchoPassword
		m.filterInput.Prompt = "Key> "
		m.filterInput.Placeholder = "Paste API key for " + m.connectInteg + " and press Enter..."
	default:
		m.filterInput.Placeholder = "Type to filter..."
	}
	m.filterInput.Focus()
}

func (m *tuiModel) effectiveIntegrations() []integrationEntry {
	if len(m.integrations) > 0 {
		return m.integrations
	}
	specs := models.AllIntegrations()
	out := make([]integrationEntry, 0, len(specs))
	for _, sp := range specs {
		var conns []integrationConn
		for _, e := range sp.EnvVars {
			if os.Getenv(e) != "" {
				conns = append(conns, integrationConn{Type: "env", Name: e})
			}
		}
		out = append(out, integrationEntry{
			ID:          sp.ID,
			Name:        sp.Name,
			Category:    sp.Category,
			Env:         sp.EnvVars,
			Connections: conns,
		})
	}
	return out
}

func (m *tuiModel) findIntegration(id string) *integrationEntry {
	for _, ig := range m.effectiveIntegrations() {
		if ig.ID == id {
			c := ig
			return &c
		}
	}
	return nil
}

type overlayItem struct {
	Label string
	Hint  string
	Value string
}

func (m *tuiModel) overlayItems() []overlayItem {
	q := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))
	var items []overlayItem
	switch m.overlay {
	case overlayCommands:
		for _, c := range allSlashCommands(m.commands) {
			lbl := "/" + c.Name + "  " + c.Title
			if q == "" || strings.Contains(strings.ToLower(lbl+" "+c.Description), q) {
				items = append(items, overlayItem{Label: "/" + c.Name + " — " + c.Title, Hint: c.Keybind, Value: c.Name})
			}
		}
	case overlayModels:
		connected := m.connectedProviderSet()
		var favs, conn, rest []overlayItem
		for _, mod := range m.models {
			if m.freeModelsOnly && !mod.Free {
				continue
			}
			ref := mod.ProviderID + "/" + mod.ID
			if q != "" && !strings.Contains(strings.ToLower(ref), q) {
				continue
			}
			hintParts := []string{}
			isFav := m.pinnedModels[ref]
			if isFav {
				hintParts = append(hintParts, "★ fav")
			}
			if mod.Free {
				hintParts = append(hintParts, "free")
			} else if mod.Context > 0 {
				hintParts = append(hintParts, fmt.Sprintf("%dk ctx", mod.Context/1000))
			}
			if connected[mod.ProviderID] {
				hintParts = append(hintParts, "connected")
			}
			lbl := ref
			if isFav {
				lbl = "★ " + ref
			}
			it := overlayItem{Label: lbl, Hint: strings.Join(hintParts, " • "), Value: ref}
			switch {
			case isFav:
				favs = append(favs, it)
			case connected[mod.ProviderID]:
				conn = append(conn, it)
			default:
				rest = append(rest, it)
			}
		}
		items = append(items, favs...)
		items = append(items, conn...)
		items = append(items, rest...)
	case overlayAgents:
		for _, a := range m.agents {
			if q == "" || strings.Contains(strings.ToLower(a), q) {
				items = append(items, overlayItem{Label: a, Value: a})
			}
		}
	case overlaySessions:
		if m.sessionRenameID != "" {
			items = append(items, overlayItem{Label: "Save new session title", Hint: "Enter • Esc cancel", Value: "__ses_rename_save__"})
		} else {
			var pinned, normal []overlayItem
			for _, s := range m.sessions {
				lbl := s.Title
				if lbl == "" {
					lbl = s.ID
				}
				if q != "" && !strings.Contains(strings.ToLower(lbl+" "+s.ID), q) {
					continue
				}
				hint := time.UnixMilli(s.Time.Updated).Local().Format("Jan 02 15:04")
				if m.pinnedSessions[s.ID] {
					pinned = append(pinned, overlayItem{Label: "★ " + lbl, Hint: "pin • " + hint, Value: s.ID})
				} else {
					normal = append(normal, overlayItem{Label: lbl, Hint: hint, Value: s.ID})
				}
			}
			items = append(items, pinned...)
			items = append(items, normal...)
		}
	case overlayThemes:
		for _, name := range AvailableThemes() {
			hint := ""
			if name == m.themeName {
				hint = "active"
			}
			if q == "" || strings.Contains(strings.ToLower(name), q) {
				items = append(items, overlayItem{Label: name, Hint: hint, Value: name})
			}
		}
	case overlaySettings:
		all := []overlayItem{
			{Label: "Theme", Hint: m.themeName, Value: "theme"},
			{Label: "Animations", Hint: fmt.Sprintf("%v", m.animations), Value: "animations"},
			{Label: "Spinner style", Hint: m.spinnerStyle, Value: "spinner"},
			{Label: "Sound effects", Hint: fmt.Sprintf("%v", m.sound), Value: "sound"},
			{Label: "Live TPS", Hint: fmt.Sprintf("%v", m.showTPS), Value: "tps"},
			{Label: "Markdown render", Hint: fmt.Sprintf("%v", m.renderMarkdown), Value: "markdown"},
			{Label: "Expand tools", Hint: fmt.Sprintf("%v", m.expandTools), Value: "expandTools"},
			{Label: "Sidebar", Hint: fmt.Sprintf("%v", m.sidebar), Value: "sidebar"},
			{Label: "Session tab bar", Hint: fmt.Sprintf("%v", m.showTabs), Value: "showTabs"},
			{Label: "Thinking display", Hint: fmt.Sprintf("%v", m.thinking), Value: "thinking"},
			{Label: "Thinking level", Hint: m.currentVariantLabel(), Value: "variant"},
			{Label: "Auto memory recall", Hint: fmt.Sprintf("%v", m.autoMemory), Value: "autoMemory"},
			{Label: "Mouse capture", Hint: fmt.Sprintf("%v", m.mouseEnabled), Value: "mouse"},
			{Label: "Keybindings", Hint: "customize", Value: "keybinds"},
			{Label: "Auto-approve permissions", Hint: fmt.Sprintf("%v", m.opts.Auto), Value: "auto"},
		}
		for _, it := range all {
			if q == "" || strings.Contains(strings.ToLower(it.Label), q) {
				items = append(items, it)
			}
		}
	case overlayMCPs:
		for _, mc := range m.mcps {
			if q == "" || strings.Contains(strings.ToLower(mc.Name+" "+mc.Status.Status), q) {
				items = append(items, overlayItem{Label: mc.Name, Hint: mc.Status.Status, Value: mc.Name})
			}
		}
	case overlayConnect:
		if m.customStep > 0 {
			switch m.customStep {
			case 1:
				items = append(items, overlayItem{Label: "Next: Base URL", Hint: "a-z, 0-9, -, _", Value: "__next__"})
			case 2:
				items = append(items, overlayItem{Label: "Next: API Key", Hint: "http:// or https://", Value: "__next__"})
			case 3:
				items = append(items, overlayItem{Label: "Next: Model ID(s)", Hint: "Enter skips for local", Value: "__next__"})
			case 4:
				items = append(items, overlayItem{Label: "Save custom provider", Hint: "writes dz-harness.json", Value: "__next__"})
			}
			items = append(items, overlayItem{Label: "<- Cancel", Hint: "Esc", Value: "__cancel_custom__"})
		} else if m.connectInteg != "" {
			ig := m.findIntegration(m.connectInteg)
			if m.connectPromptKey {
				envHint := m.connectInteg
				if ig != nil && len(ig.Env) > 0 {
					envHint = strings.Join(ig.Env, " / ")
				}
				items = append(items, overlayItem{Label: "Submit API key and connect", Hint: envHint, Value: "__submit__"})
				items = append(items, overlayItem{Label: "<- Back to providers", Value: "__back__"})
			} else {
				if m.connectInteg == "ollama" {
					items = append(items, overlayItem{Label: "+ Configure Ollama URL & models", Hint: "127.0.0.1:11434/v1", Value: "__custom_ollama__"})
				}
				if ig != nil && ig.Custom {
					items = append(items, overlayItem{Label: "✎ Edit base URL & models", Hint: ig.BaseURL, Value: "__edit_custom__"})
				}
				items = append(items, overlayItem{Label: "+ Add API key", Hint: "stored locally", Value: "__add__"})
				if ig != nil {
					for _, conn := range ig.Connections {
						switch conn.Type {
						case "env":
							items = append(items, overlayItem{Label: "✓ Env: " + conn.Name, Hint: "active via env", Value: "__env__"})
						case "config":
							items = append(items, overlayItem{Label: "✓ Config: " + conn.Label, Hint: "custom provider", Value: "__env__"})
						default:
							prefix := "○ "
							hint := "Enter to activate"
							if conn.Active {
								prefix = "✓ "
								hint = "active"
							}
							lbl := conn.Label
							if lbl == "" {
								lbl = conn.ID
							}
							items = append(items, overlayItem{Label: prefix + lbl, Hint: hint, Value: "act:" + conn.ID})
							items = append(items, overlayItem{Label: "✕ Remove: " + lbl, Hint: "delete", Value: "del:" + conn.ID})
						}
					}
					if ig.Custom {
						items = append(items, overlayItem{Label: "✕ Delete custom provider: " + ig.ID, Hint: "remove", Value: "delprov:" + ig.ID})
					}
				}
				items = append(items, overlayItem{Label: "<- Back to providers", Value: "__back__"})
			}
		} else {
			if q == "" || strings.Contains("add custom provider openai local ollama endpoint", q) {
				items = append(items, overlayItem{Label: "+ Add custom provider", Hint: "Custom/Local", Value: "__custom__"})
			}
			for _, ig := range m.effectiveIntegrations() {
				lbl := ig.Name
				if lbl == "" {
					lbl = ig.ID
				}
				hint := ig.Category
				if ig.Custom {
					hint = "Custom • " + truncateStr(ig.BaseURL, 26)
				} else if len(ig.Connections) > 0 {
					hint = fmt.Sprintf("✓ connected (%d)", len(ig.Connections))
				} else if len(ig.Env) > 0 {
					hint = ig.Category + " • " + ig.Env[0]
				}
				if q == "" || strings.Contains(strings.ToLower(lbl+" "+ig.ID+" "+hint), q) {
					items = append(items, overlayItem{Label: lbl, Hint: hint, Value: ig.ID})
				}
			}
		}
	case overlaySkills:
		for _, sk := range m.skills {
			if q == "" || strings.Contains(strings.ToLower(sk.Name+" "+sk.Description), q) {
				items = append(items, overlayItem{Label: sk.Name, Hint: truncateStr(sk.Description, 24), Value: sk.Name})
			}
		}
	case overlayWorktrees:
		items = append(items, overlayItem{Label: "+ Create new git worktree", Hint: "new", Value: "__new__"})
		for _, wt := range m.worktrees {
			lbl := filepath.Base(wt.Directory)
			if q == "" || strings.Contains(strings.ToLower(wt.Directory), q) {
				items = append(items, overlayItem{Label: lbl, Hint: wt.Strategy, Value: wt.Directory})
			}
		}
	case overlayTimeline:
		for i, e := range m.entries {
			snip := strings.ReplaceAll(strings.TrimSpace(e.Text), "\n", " ")
			if snip == "" {
				snip = "(" + e.Role + ")"
			}
			lbl := fmt.Sprintf("#%d [%s] %s", i+1, e.Role, truncateStr(snip, 38))
			if q == "" || strings.Contains(strings.ToLower(lbl), q) {
				items = append(items, overlayItem{Label: lbl, Hint: e.Timestamp.Format("15:04"), Value: fmt.Sprintf("%d", i)})
			}
		}
	case overlayFind:
		for i, e := range m.entries {
			if q == "" || strings.Contains(strings.ToLower(e.Text), q) {
				snip := strings.ReplaceAll(strings.TrimSpace(e.Text), "\n", " ")
				items = append(items, overlayItem{Label: fmt.Sprintf("[%s] %s", e.Role, truncateStr(snip, 42)), Value: fmt.Sprintf("%d", i)})
			}
		}
	case overlayPermission:
		items = []overlayItem{
			{Label: "Allow once", Hint: "this call", Value: "once"},
			{Label: "Always allow", Hint: "save rule", Value: "always"},
			{Label: "Deny", Hint: "block call", Value: "deny"},
		}
	case overlayQuestion:
		if m.questionStep < len(m.questionItems) {
			if m.questionCustom {
				items = []overlayItem{{Label: "Submit custom answer", Hint: "Enter", Value: "__custom_submit__"}}
			} else {
				for _, opt := range m.questionItems[m.questionStep].Options {
					items = append(items, overlayItem{Label: opt, Value: opt})
				}
				items = append(items, overlayItem{Label: "✎ Type custom answer...", Hint: "free text", Value: "__custom_text__"})
			}
		}
	case overlaySubagents:
		for _, sa := range m.subagents {
			lbl := formatSubagentLine(sa.ID, sa.Title, sa.Agent)
			if q == "" || strings.Contains(strings.ToLower(lbl), q) {
				items = append(items, overlayItem{Label: lbl, Hint: sa.ID, Value: sa.ID})
			}
		}
	case overlayKeybinds:
		if m.keybindEdit != "" {
			items = []overlayItem{{Label: "Save keybind for '" + m.keybindEdit + "'", Hint: "e.g. ctrl+k, alt+p", Value: "__kb_save__"}}
		} else {
			if len(m.keybinds) == 0 {
				m.keybinds = defaultKeybinds()
			}
			for _, spec := range keybindActionLabels() {
				if q == "" || strings.Contains(strings.ToLower(spec.Action+" "+spec.Desc), q) {
					items = append(items, overlayItem{Label: spec.Desc, Hint: m.keybinds[spec.Action], Value: spec.Action})
				}
			}
		}
	case overlayVariants:
		cur := m.currentVariantLabel()
		for _, opt := range variantLevels() {
			hint := opt.Hint
			if opt.ID == cur {
				hint = "active • " + opt.Hint
			}
			if q == "" || strings.Contains(strings.ToLower(opt.Label+" "+opt.Hint), q) {
				items = append(items, overlayItem{Label: opt.Label, Hint: hint, Value: opt.ID})
			}
		}
	case overlayStash:
		if strings.TrimSpace(m.input.Value()) != "" || len(m.attachments) > 0 {
			items = append(items, overlayItem{Label: "+ Stash current draft", Hint: "save", Value: "__stash_now__"})
		}
		for i := len(m.stashEntries) - 1; i >= 0; i-- {
			st := m.stashEntries[i]
			preview := strings.ReplaceAll(strings.TrimSpace(st.Input), "\n", " ")
			if preview == "" && len(st.Files) > 0 {
				preview = fmt.Sprintf("[%d attachment(s)]", len(st.Files))
			}
			if q == "" || strings.Contains(strings.ToLower(preview), q) {
				items = append(items, overlayItem{
					Label: truncateStr(preview, 44),
					Hint:  formatRelTimeShort(st.Timestamp),
					Value: st.ID,
				})
			}
		}
	case overlayExperiments:
		for _, exp := range builtinExperiments {
			var on bool
			switch exp.ID {
			case "inlineMath":
				on = m.inlineMath
			case "freeModelsOnly":
				on = m.freeModelsOnly
			case "showDevTools":
				on = m.showDevTools
			}
			hint := "off"
			if on {
				hint = "ON"
			}
			if q == "" || strings.Contains(strings.ToLower(exp.Title+" "+exp.Desc), q) {
				items = append(items, overlayItem{Label: exp.Title, Hint: hint, Value: exp.ID})
			}
		}
	}
	return items
}

func (m *tuiModel) handleOverlayKey(msg tea.KeyMsg, cmds *[]tea.Cmd) tea.Cmd {
	if m.overlay == overlayTerminal {
		return m.handleTerminalKey(msg, cmds)
	}
	if m.overlay == overlayMemory {
		return m.handleMemoryKey(msg, cmds)
	}
	if m.overlay == overlayThoughts {
		return m.handleThoughtsKey(msg, cmds)
	}
	if m.overlay == overlayBrowser {
		return m.handleBrowserKey(msg, cmds)
	}
	if m.overlay == overlayMedia {
		return m.handleMediaKey(msg)
	}
	if m.overlay == overlayLSP {
		switch msg.String() {
		case "esc", "q", "enter", "ctrl+c":
			m.overlay = overlayNone
			m.input.Focus()
		case "r":
			*cmds = append(*cmds, m.loadLSPStatusCmd(), m.setToast("Refreshing LSP..."))
		}
		return nil
	}
	if m.overlay == overlayInfo {
		switch msg.String() {
		case "esc", "enter", "q", "ctrl+c":
			m.overlay = overlayNone
			m.input.Focus()
		}
		return nil
	}
	if m.overlay == overlayDiff {
		rendered := m.diffText
		modalW := minInt(96, maxInt(36, m.width-4))
		if m.diffSplit {
			rendered = renderSplitDiff(m.diffText, modalW-6, m.pal)
		} else {
			rendered = renderUnifiedDiff(m.diffText, modalW-6, m.pal)
		}
		lines := strings.Split(rendered, "\n")
		maxShow := maxInt(6, m.height-10)
		maxScroll := maxInt(0, len(lines)-maxShow)
		switch msg.String() {
		case "esc", "q", "enter", "ctrl+c":
			m.overlay = overlayNone
			m.input.Focus()
		case "tab", "s":
			m.diffSplit = !m.diffSplit
			m.diffScroll = 0
		case "up", "k":
			if m.diffScroll > 0 {
				m.diffScroll--
			}
		case "down", "j":
			if m.diffScroll < maxScroll {
				m.diffScroll++
			}
		case "pgup", "ctrl+u":
			m.diffScroll = maxInt(0, m.diffScroll-maxShow)
		case "pgdown":
			m.diffScroll = minInt(maxScroll, m.diffScroll+maxShow)
		}
		return nil
	}
	items := m.overlayItems()
	switch msg.String() {
	case "esc", "ctrl+c":
		if m.overlay == overlayPermission && m.permPrompt != nil {
			reqID := m.permPrompt.ID
			m.permPrompt = nil
			*cmds = append(*cmds, m.replyPermissionCmd(reqID, "deny"))
		}
		if m.overlay == overlayQuestion {
			m.questionItems = nil
			m.questionAnswers = nil
			m.questionStep = 0
			m.questionCustom = false
		}
		if m.overlay == overlayKeybinds {
			m.keybindEdit = ""
		}
		if m.overlay == overlayThemes && m.prevTheme != "" {
			m.applyTheme(m.prevTheme)
		}
		m.connectInteg = ""
		m.connectPromptKey = false
		m.sessionRenameID = ""
		m.resetCustomWizard()
		m.filterInput.EchoMode = textinput.EchoNormal
		m.filterInput.Prompt = "> "
		m.overlay = overlayNone
		m.input.Focus()
		return nil
	case "up", "ctrl+k":
		if m.overlayIndex > 0 {
			m.overlayIndex--
			if m.overlay == overlayThemes && m.overlayIndex < len(items) {
				m.applyTheme(items[m.overlayIndex].Value)
			}
		}
		return nil
	case "down", "ctrl+j":
		if m.overlayIndex < len(items)-1 {
			m.overlayIndex++
			if m.overlay == overlayThemes && m.overlayIndex < len(items) {
				m.applyTheme(items[m.overlayIndex].Value)
			}
		}
		return nil
	case "ctrl+f":
		if m.overlay == overlayModels && m.overlayIndex < len(items) {
			ref := items[m.overlayIndex].Value
			if m.pinnedModels == nil {
				m.pinnedModels = map[string]bool{}
			}
			if m.pinnedModels[ref] {
				delete(m.pinnedModels, ref)
				*cmds = append(*cmds, m.setToast("Unpinned model: "+ref))
			} else {
				m.pinnedModels[ref] = true
				*cmds = append(*cmds, m.setToast("Pinned model ★ "+ref))
			}
			m.saveCLISetting("pinnedModels", saveStringSetSlice(m.pinnedModels))
			return nil
		}
		if m.overlay == overlaySessions && m.sessionRenameID == "" && m.overlayIndex < len(items) {
			sid := items[m.overlayIndex].Value
			if m.pinnedSessions == nil {
				m.pinnedSessions = map[string]bool{}
			}
			if m.pinnedSessions[sid] {
				delete(m.pinnedSessions, sid)
				*cmds = append(*cmds, m.setToast("Unpinned session"))
			} else {
				m.pinnedSessions[sid] = true
				*cmds = append(*cmds, m.setToast("Pinned session ★"))
			}
			m.saveCLISetting("pinnedSessions", saveStringSetSlice(m.pinnedSessions))
			return nil
		}
	case "ctrl+g":
		if m.overlay == overlayModels {
			m.freeModelsOnly = !m.freeModelsOnly
			m.saveCLISetting("freeModelsOnly", m.freeModelsOnly)
			m.overlayIndex = 0
			state := "All models"
			if m.freeModelsOnly {
				state = "Free models only"
			}
			*cmds = append(*cmds, m.setToast(state))
			return nil
		}
	case "ctrl+d":
		if m.overlay == overlayStash && m.overlayIndex < len(items) {
			sid := items[m.overlayIndex].Value
			if sid != "__stash_now__" {
				kept := make([]stashEntry, 0, len(m.stashEntries))
				for _, e := range m.stashEntries {
					if e.ID != sid {
						kept = append(kept, e)
					}
				}
				m.stashEntries = kept
				saveStashEntries(kept)
				if m.overlayIndex >= len(m.stashEntries) && m.overlayIndex > 0 {
					m.overlayIndex--
				}
				*cmds = append(*cmds, m.setToast("Deleted stash entry"))
				return nil
			}
		}
		if m.overlay == overlaySessions && m.sessionRenameID == "" && m.overlayIndex < len(items) {
			sid := items[m.overlayIndex].Value
			next := make([]db.SessionInfo, 0, len(m.sessions))
			for _, s := range m.sessions {
				if s.ID != sid {
					next = append(next, s)
				}
			}
			m.sessions = next
			if m.overlayIndex >= len(m.sessions) && m.overlayIndex > 0 {
				m.overlayIndex--
			}
			*cmds = append(*cmds, m.deleteSessionByIDCmd(sid))
			return nil
		}
	case "ctrl+r":
		if m.overlay == overlaySessions && m.sessionRenameID == "" && m.overlayIndex < len(items) {
			sid := items[m.overlayIndex].Value
			m.sessionRenameID = sid
			m.filterInput.Prompt = "Title> "
			m.filterInput.Placeholder = "New session title..."
			m.filterInput.SetValue("")
			m.overlayIndex = 0
			return textinput.Blink
		}
	case "enter":
		if m.overlay == overlaySessions && m.sessionRenameID != "" {
			sid := m.sessionRenameID
			newTitle := strings.TrimSpace(m.filterInput.Value())
			m.sessionRenameID = ""
			m.filterInput.Prompt = "> "
			m.filterInput.Placeholder = "Type to filter..."
			m.filterInput.SetValue("")
			if newTitle != "" {
				for i := range m.sessions {
					if m.sessions[i].ID == sid {
						m.sessions[i].Title = newTitle
					}
				}
				*cmds = append(*cmds, m.renameSessionByIDCmd(sid, newTitle))
			}
			return nil
		}
		if m.overlay == overlayConnect && m.customStep > 0 {
			val := strings.TrimSpace(m.filterInput.Value())
			if len(items) > 0 && m.overlayIndex < len(items) && items[m.overlayIndex].Value == "__cancel_custom__" && val == "" {
				m.resetCustomWizard()
				m.openOverlay(overlayConnect)
				return textinput.Blink
			}
			switch m.customStep {
			case 1:
				if val == "" {
					*cmds = append(*cmds, m.setToast("Provider ID is required"))
					return tea.Batch(*cmds...)
				}
				m.customID = strings.ToLower(val)
				if m.customID == "ollama" && m.customBaseURL == "" {
					m.customBaseURL = "http://127.0.0.1:11434/v1"
				}
				m.customStep = 2
				m.openOverlay(overlayConnect)
				return textinput.Blink
			case 2:
				if !strings.HasPrefix(val, "http://") && !strings.HasPrefix(val, "https://") {
					*cmds = append(*cmds, m.setToast("Base URL must start with http:// or https://"))
					return tea.Batch(*cmds...)
				}
				m.customBaseURL = strings.TrimRight(val, "/")
				if m.customWire == "" {
					switch {
					case strings.Contains(m.customBaseURL, "anthropic.com"):
						m.customWire = "anthropic"
					case strings.Contains(m.customBaseURL, "generativelanguage.googleapis.com"):
						m.customWire = "gemini"
					default:
						m.customWire = "openai"
					}
				}
				m.customStep = 3
				m.openOverlay(overlayConnect)
				return textinput.Blink
			case 3:
				m.customAPIKey = val
				m.customStep = 4
				m.openOverlay(overlayConnect)
				return textinput.Blink
			case 4:
				var modelList []string
				for _, part := range strings.Split(val, ",") {
					if mid := strings.TrimSpace(part); mid != "" {
						modelList = append(modelList, mid)
					}
				}
				id, baseURL, apiKey, wire := m.customID, m.customBaseURL, m.customAPIKey, m.customWire
				m.resetCustomWizard()
				m.overlay = overlayNone
				m.filterInput.EchoMode = textinput.EchoNormal
				m.filterInput.Prompt = "> "
				m.input.Focus()
				if len(modelList) > 0 {
					m.modelRef = id + "/" + modelList[0]
					m.saveCLISetting("model", m.modelRef)
					*cmds = append(*cmds, m.switchModelCmd(m.modelRef))
				}
				*cmds = append(*cmds, m.saveCustomProviderCmd(id, baseURL, apiKey, wire, modelList))
				return tea.Batch(*cmds...)
			}
		}
		if m.overlay == overlayConnect && m.connectPromptKey && m.connectInteg != "" {
			key := strings.TrimSpace(m.filterInput.Value())
			if len(items) > 0 && m.overlayIndex < len(items) && items[m.overlayIndex].Value == "__back__" && key == "" {
				m.connectInteg = ""
				m.connectPromptKey = false
				m.openOverlay(overlayConnect)
				return textinput.Blink
			}
			integ := m.connectInteg
			m.connectInteg = ""
			m.connectPromptKey = false
			m.filterInput.EchoMode = textinput.EchoNormal
			m.filterInput.Prompt = "> "
			m.overlay = overlayNone
			m.input.Focus()
			if key != "" {
				*cmds = append(*cmds, m.saveCredentialCmd(integ, key))
			} else {
				*cmds = append(*cmds, m.setToast("API key cancelled (empty)"))
			}
			return tea.Batch(*cmds...)
		}
		if len(items) == 0 || m.overlayIndex >= len(items) {
			m.overlay = overlayNone
			m.input.Focus()
			return nil
		}
		sel := items[m.overlayIndex]
		mode := m.overlay
		m.overlay = overlayNone
		m.input.Focus()
		switch mode {
		case overlayCommands:
			if quit := m.handleSlashCommand("/"+sel.Value, cmds); quit {
				return tea.Quit
			}
		case overlayModels:
			m.modelRef = sel.Value
			m.saveCLISetting("model", sel.Value)
			*cmds = append(*cmds, m.switchModelCmd(sel.Value), m.setToast("Model: "+sel.Value))
		case overlayAgents:
			m.agentName = sel.Value
			*cmds = append(*cmds, m.switchAgentCmd(sel.Value), m.setToast("Agent: "+sel.Value))
		case overlaySessions:
			*cmds = append(*cmds, m.loadSessionCmd(sel.Value))
		case overlayThemes:
			m.applyTheme(sel.Value)
			m.saveCLISetting("theme", sel.Value)
			*cmds = append(*cmds, m.setToast("Theme: "+sel.Value))
		case overlaySettings:
			switch sel.Value {
			case "theme":
				m.openOverlay(overlayThemes)
				return textinput.Blink
			case "animations":
				m.animations = !m.animations
				m.saveCLISetting("animations", m.animations)
				m.openOverlay(overlaySettings)
				if cmd := m.ensureAnimTickCmd(); cmd != nil {
					*cmds = append(*cmds, cmd)
				}
			case "spinner":
				names := SpinnerNames()
				cur := 0
				for i, n := range names {
					if n == m.spinnerStyle {
						cur = i
						break
					}
				}
				m.spinnerStyle = names[(cur+1)%len(names)]
				m.saveCLISetting("spinner", m.spinnerStyle)
				m.openOverlay(overlaySettings)
			case "sound":
				m.sound = !m.sound
				m.saveCLISetting("sound", m.sound)
				if m.sound {
					playSoundCue("ready")
				}
				m.openOverlay(overlaySettings)
			case "tps":
				m.showTPS = !m.showTPS
				m.saveCLISetting("tps", m.showTPS)
				m.openOverlay(overlaySettings)
			case "markdown":
				m.renderMarkdown = !m.renderMarkdown
				m.saveCLISetting("markdown", m.renderMarkdown)
				m.refreshViewport()
				m.openOverlay(overlaySettings)
			case "expandTools":
				m.expandTools = !m.expandTools
				m.saveCLISetting("expandTools", m.expandTools)
				m.refreshViewport()
				m.openOverlay(overlaySettings)
			case "sidebar":
				m.sidebar = !m.sidebar
				m.saveCLISetting("sidebar", m.sidebar)
				m.resizeLayout()
				m.openOverlay(overlaySettings)
			case "showTabs":
				m.showTabs = !m.showTabs
				m.saveCLISetting("showTabs", m.showTabs)
				m.resizeLayout()
				m.refreshViewport()
				m.openOverlay(overlaySettings)
			case "thinking":
				m.thinking = !m.thinking
				m.saveCLISetting("thinking", m.thinking)
				m.openOverlay(overlaySettings)
			case "variant":
				m.openOverlay(overlayVariants)
				return textinput.Blink
			case "autoMemory":
				m.autoMemory = !m.autoMemory
				m.saveCLISetting("autoMemory", m.autoMemory)
				m.openOverlay(overlaySettings)
			case "mouse":
				m.mouseEnabled = !m.mouseEnabled
				m.saveCLISetting("mouse", m.mouseEnabled)
				if m.mouseEnabled {
					*cmds = append(*cmds, tea.EnableMouseCellMotion)
				} else {
					*cmds = append(*cmds, tea.DisableMouse)
				}
				m.openOverlay(overlaySettings)
			case "keybinds":
				m.keybindEdit = ""
				m.openOverlay(overlayKeybinds)
				return textinput.Blink
			case "auto":
				m.opts.Auto = !m.opts.Auto
				m.openOverlay(overlaySettings)
			}
		case overlayConnect:
			if m.connectInteg == "" {
				if sel.Value == "__custom__" {
					m.resetCustomWizard()
					m.customStep = 1
					m.openOverlay(overlayConnect)
					return textinput.Blink
				}
				m.connectInteg = sel.Value
				ig := m.findIntegration(sel.Value)
				if sel.Value == "ollama" && (ig == nil || len(ig.Connections) == 0) {
					m.connectInteg = ""
					m.resetCustomWizard()
					m.customID = "ollama"
					m.customBaseURL = "http://127.0.0.1:11434/v1"
					m.customWire = "openai"
					m.customStep = 2
					m.openOverlay(overlayConnect)
					return textinput.Blink
				}
				m.connectPromptKey = ig == nil || len(ig.Connections) == 0
				m.openOverlay(overlayConnect)
				return textinput.Blink
			}
			switch {
			case sel.Value == "__back__":
				m.connectInteg = ""
				m.connectPromptKey = false
				m.openOverlay(overlayConnect)
				return textinput.Blink
			case sel.Value == "__custom_ollama__":
				m.connectInteg = ""
				m.resetCustomWizard()
				m.customID = "ollama"
				m.customBaseURL = "http://127.0.0.1:11434/v1"
				m.customWire = "openai"
				m.customStep = 2
				m.openOverlay(overlayConnect)
				return textinput.Blink
			case sel.Value == "__edit_custom__":
				ig := m.findIntegration(m.connectInteg)
				m.resetCustomWizard()
				if ig != nil {
					m.customID = ig.ID
					m.customBaseURL = ig.BaseURL
				} else {
					m.customID = m.connectInteg
				}
				m.connectInteg = ""
				m.customStep = 2
				m.openOverlay(overlayConnect)
				return textinput.Blink
			case sel.Value == "__add__":
				m.connectPromptKey = true
				m.openOverlay(overlayConnect)
				return textinput.Blink
			case sel.Value == "__env__":
				m.connectInteg = ""
				*cmds = append(*cmds, m.setToast("Connected via config or environment"))
			case strings.HasPrefix(sel.Value, "delprov:"):
				pid := strings.TrimPrefix(sel.Value, "delprov:")
				m.connectInteg = ""
				*cmds = append(*cmds, m.deleteCustomProviderCmd(pid))
			case strings.HasPrefix(sel.Value, "act:"):
				m.connectInteg = ""
				*cmds = append(*cmds, m.activateCredentialCmd(strings.TrimPrefix(sel.Value, "act:")))
			case strings.HasPrefix(sel.Value, "del:"):
				m.connectInteg = ""
				*cmds = append(*cmds, m.deleteCredentialCmd(strings.TrimPrefix(sel.Value, "del:")))
			}
		case overlaySkills:
			m.input.SetValue("Use skill @" + sel.Value + ": ")
			m.input.CursorEnd()
		case overlayWorktrees:
			if sel.Value == "__new__" {
				*cmds = append(*cmds, m.createWorktreeCmd())
			} else if sel.Value != "" {
				_ = os.Chdir(sel.Value)
				m.dir = sel.Value
				*cmds = append(*cmds, m.setToast("Switched worktree: "+filepath.Base(sel.Value)), m.bootstrapCmd())
			}
		case overlayTimeline:
			idx := 0
			_, _ = fmt.Sscanf(sel.Value, "%d", &idx)
			m.refreshViewport()
			if idx >= 0 && idx < len(m.entryLineOffsets) {
				m.viewport.SetYOffset(m.entryLineOffsets[idx])
			}
			return tea.Batch(*cmds...)
		case overlayFind:
			m.findQuery = strings.TrimSpace(m.filterInput.Value())
			idx := 0
			_, _ = fmt.Sscanf(sel.Value, "%d", &idx)
			m.refreshViewport()
			if idx >= 0 && idx < len(m.entryLineOffsets) {
				m.viewport.SetYOffset(m.entryLineOffsets[idx])
			}
			if m.findQuery != "" {
				*cmds = append(*cmds, m.setToast("Highlighting: "+m.findQuery+" (/find clear)"))
			}
			return tea.Batch(*cmds...)
		case overlayPermission:
			if m.permPrompt != nil {
				reqID := m.permPrompt.ID
				m.permPrompt = nil
				*cmds = append(*cmds, m.replyPermissionCmd(reqID, sel.Value))
			}
		case overlayQuestion:
			if m.questionCustom {
				ans := strings.TrimSpace(m.filterInput.Value())
				if ans == "" {
					m.questionCustom = false
					m.openOverlay(overlayQuestion)
					return textinput.Blink
				}
				m.questionCustom = false
				m.questionAnswers = append(m.questionAnswers, ans)
			} else if sel.Value == "__custom_text__" {
				m.questionCustom = true
				m.overlay = overlayQuestion
				m.filterInput.SetValue("")
				m.filterInput.Prompt = "Answer> "
				m.filterInput.Placeholder = "Type your answer and press Enter..."
				m.filterInput.Focus()
				return textinput.Blink
			} else {
				m.questionAnswers = append(m.questionAnswers, sel.Value)
			}
			m.questionStep++
			if m.questionStep < len(m.questionItems) {
				m.overlay = overlayQuestion
				m.overlayIndex = 0
				m.filterInput.SetValue("")
				m.filterInput.Prompt = "> "
				m.filterInput.Focus()
				return textinput.Blink
			}
			joined := strings.Join(m.questionAnswers, " | ")
			callID := m.questionCallID
			m.questionCallID = ""
			m.questionItems = nil
			m.questionAnswers = nil
			m.questionStep = 0
			if m.opts.Endpoint.URL != "" && callID != "" {
				*cmds = append(*cmds, m.replyQuestionCmd(callID, joined))
			} else {
				m.input.SetValue(joined)
				m.input.CursorEnd()
			}
			*cmds = append(*cmds, m.setToast("Answered: "+truncateStr(joined, 26)))
		case overlaySubagents:
			if sel.Value != "" {
				*cmds = append(*cmds, m.loadSessionCmd(sel.Value))
			}
		case overlayKeybinds:
			if m.keybindEdit != "" {
				newKey := strings.ToLower(strings.TrimSpace(m.filterInput.Value()))
				action := m.keybindEdit
				m.keybindEdit = ""
				if newKey != "" {
					if m.keybinds == nil {
						m.keybinds = defaultKeybinds()
					}
					m.keybinds[action] = newKey
					m.saveCLISetting("keybinds", m.keybinds)
					*cmds = append(*cmds, m.setToast(fmt.Sprintf("Keybind %s = %s", action, newKey)))
				}
				m.openOverlay(overlayKeybinds)
				return textinput.Blink
			}
			m.keybindEdit = sel.Value
			m.overlay = overlayKeybinds
			m.filterInput.SetValue("")
			m.filterInput.Prompt = "Key> "
			m.filterInput.Placeholder = "e.g. ctrl+k, alt+m"
			m.filterInput.Focus()
			return textinput.Blink
		case overlayVariants:
			m.applyVariant(sel.Value, cmds)
		case overlayStash:
			if sel.Value == "__stash_now__" {
				m.stashCurrentPrompt(cmds)
			} else {
				for _, st := range m.stashEntries {
					if st.ID == sel.Value {
						m.input.SetValue(st.Input)
						m.input.CursorEnd()
						m.attachments = append([]string{}, st.Files...)
						m.resizeLayout()
						*cmds = append(*cmds, m.setToast("Restored stashed draft"))
						break
					}
				}
			}
		case overlayExperiments:
			switch sel.Value {
			case "inlineMath":
				m.inlineMath = !m.inlineMath
				m.saveCLISetting("inlineMath", m.inlineMath)
			case "freeModelsOnly":
				m.freeModelsOnly = !m.freeModelsOnly
				m.saveCLISetting("freeModelsOnly", m.freeModelsOnly)
			case "showDevTools":
				m.showDevTools = !m.showDevTools
				m.saveCLISetting("showDevTools", m.showDevTools)
				m.resizeLayout()
			}
			m.openOverlay(overlayExperiments)
			return textinput.Blink
		}
		m.refreshViewport()
		return tea.Batch(*cmds...)
	}
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	m.overlayIndex = 0
	return cmd
}

func (m *tuiModel) trackTab(ses db.SessionInfo) {
	if ses.ID == "" {
		return
	}
	for i := range m.openTabs {
		if m.openTabs[i].ID == ses.ID {
			if ses.Title != "" {
				m.openTabs[i].Title = ses.Title
			}
			return
		}
	}
	if len(m.openTabs) >= 9 {
		m.openTabs = m.openTabs[1:]
	}
	m.openTabs = append(m.openTabs, ses)
}

func (m *tuiModel) tabBarHeight() int {
	if m.showTabs && len(m.openTabs) >= 2 {
		return 1
	}
	return 0
}

func (m *tuiModel) renderTabBar(w int) string {
	var parts []string
	for i, s := range m.openTabs {
		lbl := s.Title
		if lbl == "" {
			if len(s.ID) > 10 {
				lbl = s.ID[len(s.ID)-6:]
			} else {
				lbl = s.ID
			}
		}
		lbl = fmt.Sprintf(" %d:%s ", i+1, truncateStr(lbl, 14))
		if s.ID == m.sessionID {
			parts = append(parts, lipgloss.NewStyle().Background(m.pal.Primary).Foreground(m.pal.Bg).Bold(true).Render(lbl))
		} else {
			parts = append(parts, lipgloss.NewStyle().Background(m.pal.BgElement).Foreground(m.pal.TextMuted).Render(lbl))
		}
	}
	line := strings.Join(parts, " ")
	return lipgloss.NewStyle().Background(m.pal.BgPanel).Width(w).Render(line)
}

func (m *tuiModel) hasSidebar() bool {
	return m.sidebar && !m.opts.Mini && m.width >= 104
}

func (m *tuiModel) mainPaneWidth() int {
	if m.width <= 0 {
		return 80
	}
	if m.hasSidebar() {
		// 1 left margin + mainW + 1 gap + 32 sidebar (Width(30)+border) + 1 right margin = width
		return m.width - 35
	}
	// 1 left margin + mainW + 1 right margin = width
	return m.width - 2
}

func (m *tuiModel) promptBoxHeight() int {
	// 1 top half-block cap + optional attachment bar + optional draft image thumb + input lines + inner spacer + 1 meta row + 1 bottom lip
	attH := 0
	if len(m.attachments) > 0 {
		attH = 1
		if thumbs := renderDraftImageStrip(m.attachments, m.mainPaneWidth()-4, m.pal); len(thumbs) > 0 {
			attH += len(thumbs)
		}
	}
	innerGap := 0
	if m.height >= 20 {
		innerGap = 1
	}
	return 1 + attH + m.input.visibleHeight() + innerGap + 2
}

func (m *tuiModel) resizeLayout() {
	if m.width <= 0 || m.height <= 0 {
		return
	}
	mainW := m.mainPaneWidth()
	if mainW < 24 {
		mainW = 24
	}
	// Reserve 1 bar + 3 left prefix (" › ") + 1 right pad/scroll-indicator inside promptBox.
	inW := mainW - 5
	if inW < 10 {
		inW = 10
	}
	m.input.width = inW
	if m.height < 24 {
		m.input.maxLines = 3
	} else if m.height < 32 {
		m.input.maxLines = 4
	} else {
		m.input.maxLines = 6
	}
	if !m.shellMode {
		if inW < 48 {
			m.input.placeholder = "Ask anything..."
		} else {
			m.input.placeholder = "Ask anything... (/ commands, @ files, ! shell)"
		}
	}
	modalW := minInt(70, maxInt(34, m.width-4))
	m.filterInput.Width = maxInt(16, modalW-10)

	const footerH = 1
	devToolsH := 0
	if m.showDevTools {
		devToolsH = 1
	}
	footerGap := 0
	if m.height >= 20 {
		footerGap = 1
	}
	trayH := m.trayHeight(mainW)
	m.lastTrayH = trayH
	vpH := m.height - m.tabBarHeight() - trayH - m.promptBoxHeight() - footerGap - devToolsH - footerH
	if vpH < 4 {
		vpH = 4
	}
	if !m.ready {
		m.viewport = viewport.New(mainW, vpH)
		m.ready = true
	} else {
		m.viewport.Width = mainW
		m.viewport.Height = vpH
	}
}

func (m *tuiModel) refreshViewport() {
	if !m.ready {
		return
	}
	wasAtBottom := m.viewport.AtBottom()
	prevY := m.viewport.YOffset
	mainW := m.mainPaneWidth()
	if len(m.entries) == 0 {
		m.entryLineOffsets = nil
		m.viewport.SetContent(m.renderHomeScreen(mainW))
		return
	}

	var blocks []string
	m.entryLineOffsets = make([]int, len(m.entries))
	curLine := 0
	contentW := mainW - 2
	if contentW < 20 {
		contentW = 20
	}

	userBox := lipgloss.NewStyle().
		BorderStyle(lipgloss.ThickBorder()).
		BorderLeft(true).
		BorderTop(false).
		BorderBottom(false).
		BorderRight(false).
		BorderForeground(m.agentColor()).
		Background(m.pal.BgPanel).
		Foreground(m.pal.Text).
		Padding(0, 1).
		Width(maxInt(20, mainW-1))

	for i, e := range m.entries {
		m.entryLineOffsets[i] = curLine
		var block string
		switch e.Role {
		case "user":
			hdr := lipgloss.NewStyle().Foreground(m.agentColor()).Bold(true).Render("You")
			body := highlightQuery(e.Text, m.findQuery, m.pal)
			block = userBox.Render(hdr + "\n" + body)
		case "assistant":
			ag := e.Agent
			if ag == "" {
				ag = m.agentName
			}
			mod := e.Model
			if mod == "" {
				mod = m.modelRef
			}
			hdr := lipgloss.NewStyle().Foreground(m.pal.Primary).Bold(true).Render("◇ "+strings.Title(ag)) + //nolint:staticcheck
				lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(" · "+mod)
			var parts []string
			parts = append(parts, hdr)
			if m.thinking && strings.TrimSpace(e.Reasoning) != "" {
				isLastStreaming := m.busy && i == len(m.entries)-1
				parts = append(parts, renderThinkingCard(e.Reasoning, m.animFrame, mainW, m.pal, isLastStreaming, m.thinkingCollapsed, m.animations))
			}
			for _, t := range e.Tools {
				if t.Name == "sequentialthinking" {
					if scard := renderSequentialThoughtCard(t.Input, t.Status, m.animFrame, mainW, m.pal, m.animations); scard != "" {
						parts = append(parts, scard)
						continue
					}
				}
				if t.Name == "todowrite" && t.Status == "completed" {
					var parsed struct {
						Todos []map[string]any `json:"todos"`
					}
					if json.Unmarshal([]byte(t.Input), &parsed) == nil && len(parsed.Todos) > 0 {
						// When the live pinned step tray is showing the latest checklist, render a compact summary card
						// in the transcript to avoid duplicate checklist boxes (unless expanded with Ctrl+O).
						if i == len(m.entries)-1 && m.stepTrayVisible() && !m.expandTools {
							sc := computeStepCounts(parsed.Todos)
							foldHint := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(" (Ctrl+O expand)")
							sumLine := lipgloss.NewStyle().Foreground(m.pal.Success).Render("✓") + " " +
								lipgloss.NewStyle().Foreground(m.pal.Secondary).Bold(true).Render("todowrite") + " " +
								lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(fmt.Sprintf("%d/%d steps", sc.Done, sc.Total)) +
								foldHint
							parts = append(parts, lipgloss.NewStyle().
								Border(lipgloss.RoundedBorder()).
								BorderForeground(m.pal.Border).
								Background(m.pal.BgPanel).
								Padding(0, 1).
								Width(maxInt(20, mainW-2)).
								Render(sumLine))
							continue
						}
						parts = append(parts, renderTodoCard(parsed.Todos, mainW, m.pal))
						continue
					}
				}
				icon := renderBlockSpinner("braille", m.animFrame, m.pal, m.animations)
				if t.Status == "completed" {
					icon = lipgloss.NewStyle().Foreground(m.pal.Success).Render("✓")
				} else if t.Status == "error" {
					icon = lipgloss.NewStyle().Foreground(m.pal.Error).Render("✗")
				}
				toolTitle := lipgloss.NewStyle().Bold(true).Foreground(m.pal.Secondary).Render(t.Name)
				if t.Status == "running" {
					toolTitle = renderShimmerText(t.Name, m.animFrame, m.pal.Secondary, lipgloss.Color("#ffffff"), m.animations)
				}
				diffBadge, diffBody := toolDiffSummary(t.Name, t.Input, contentW-6, m.pal, m.expandTools)
				durLabel := ""
				if !t.StartedAt.IsZero() {
					if t.Status == "running" {
						durLabel = fmt.Sprintf("%ds", maxInt(0, int(time.Since(t.StartedAt).Seconds())))
					} else if !t.EndedAt.IsZero() {
						durLabel = formatElapsedCompact(t.EndedAt.Sub(t.StartedAt))
					}
				}
				hasDetails := strings.TrimSpace(t.Output) != "" || diffBadge != ""
				hintPart := ""
				if hasDetails && contentW >= 46 {
					if m.expandTools {
						hintPart = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(" (Ctrl+O ↑)")
					} else {
						hintPart = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(" (Ctrl+O)")
					}
				}
				durPart := ""
				if durLabel != "" {
					durPart = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(" " + durLabel)
				}
				suffix := ""
				if diffBadge != "" {
					suffix += "  " + diffBadge
				}
				suffix += durPart + hintPart
				cardInnerW := maxInt(16, mainW-6)
				inpBudget := cardInnerW - 2 - lipgloss.Width(toolTitle) - 1 - lipgloss.Width(suffix)
				inpStr := ""
				if inpBudget >= 6 && strings.TrimSpace(t.Input) != "" {
					cleanInp := strings.ReplaceAll(strings.TrimSpace(t.Input), "\n", " ")
					inpStr = " " + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(truncateStr(cleanInp, inpBudget))
				}
				cardText := fmt.Sprintf("%s %s%s%s", icon, toolTitle, inpStr, suffix)
				if diffBody != "" {
					cardText += "\n" + diffBody
				}
				if t.Output != "" {
					if m.expandTools {
						outStr := strings.TrimRight(t.Output, "\n")
						if diffBody == "" && (t.Name == "patch" || t.Name == "edit") && (strings.Contains(outStr, "@@") || strings.Contains(outStr, "+++") || strings.Contains(outStr, "---")) {
							cardText += "\n" + renderUnifiedDiff(outStr, contentW-6, m.pal)
						} else if diffBody == "" {
							outLines := strings.Split(outStr, "\n")
							if len(outLines) > 40 {
								outLines = append(outLines[:40], fmt.Sprintf("... (%d more lines)", len(outLines)-40))
							}
							cardText += "\n" + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(strings.Join(outLines, "\n"))
						}
					} else if diffBadge == "" {
						preview := strings.ReplaceAll(strings.TrimSpace(t.Output), "\n", " ")
						cardText += "\n  " + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(truncateStr(preview, contentW-6))
					}
				}
				card := lipgloss.NewStyle().
					Border(lipgloss.RoundedBorder()).
					BorderForeground(m.pal.Border).
					Background(m.pal.BgPanel).
					Padding(0, 1).
					Width(maxInt(20, mainW-2)).
					Render(cardText)
				parts = append(parts, card)
			}
			if strings.TrimSpace(e.Text) != "" {
				if m.renderMarkdown {
					parts = append(parts, renderMarkdown(strings.TrimSpace(e.Text), contentW, m.pal, m.findQuery))
				} else {
					parts = append(parts, lipgloss.NewStyle().Foreground(m.pal.Text).Width(contentW).Render(highlightQuery(strings.TrimSpace(e.Text), m.findQuery, m.pal)))
				}
			}
			block = strings.Join(parts, "\n")
		case "system":
			block = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Padding(0, 1).Render(highlightQuery(e.Text, m.findQuery, m.pal))
		case "error":
			errBox := lipgloss.NewStyle().
				BorderStyle(lipgloss.ThickBorder()).
				BorderLeft(true).
				BorderTop(false).
				BorderBottom(false).
				BorderRight(false).
				BorderForeground(m.pal.Error).
				Background(m.pal.BgPanel).
				Foreground(m.pal.Error).
				Padding(0, 1).
				Width(maxInt(20, mainW-1))
			block = errBox.Render("Error: " + e.Text)
		}
		blocks = append(blocks, block)
		curLine += strings.Count(block, "\n") + 2 // +1 line +1 blank separator between blocks
	}

	m.viewport.SetContent(strings.Join(blocks, "\n\n"))
	if wasAtBottom || prevY == 0 {
		m.viewport.GotoBottom()
	} else {
		m.viewport.SetYOffset(prevY)
	}
}

func (m *tuiModel) renderHomeScreen(width int) string {
	logo := renderAnimatedLogo(m.pal, m.opts.Mini || width < 46, m.animFrame, m.animations)

	brandPill := lipgloss.NewStyle().
		Bold(true).
		Foreground(brandWhite).
		Background(brandOrange).
		Padding(0, 1).
		Render(version.Brand)

	verBadge := lipgloss.NewStyle().
		Foreground(m.pal.TextMuted).
		Render("v" + version.Version)

	metaRaw := fmt.Sprintf("%s  •  model %s  •  agent %s", filepath.Base(m.dir), m.modelRef, m.agentName)
	if runewidth.StringWidth(metaRaw) > width-2 && width > 12 {
		metaRaw = runewidth.Truncate(metaRaw, width-2, "…")
	}
	metaLine := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(metaRaw)

	inner := lipgloss.JoinVertical(lipgloss.Center,
		logo,
		"",
		brandPill+"  "+verBadge,
		metaLine,
	)
	if m.viewport.Height > lipgloss.Height(inner) {
		return lipgloss.Place(width, m.viewport.Height, lipgloss.Center, lipgloss.Center, inner)
	}
	return lipgloss.PlaceHorizontal(width, lipgloss.Center, inner)
}

func (m *tuiModel) agentColor() lipgloss.Color {
	switch m.agentName {
	case "plan":
		return m.pal.Secondary
	case "explore":
		return m.pal.Success
	default:
		return m.pal.Primary
	}
}

func (m *tuiModel) View() string {
	if !m.ready {
		return "Starting " + version.Brand + "..."
	}

	mainW := m.mainPaneWidth()
	totalW := m.width - 2
	if totalW < 24 {
		totalW = 24
	}

	vpView := m.viewport.View()
	if m.overlay == overlayNone && m.acMode == acNone && len(m.entries) > 0 && !m.viewport.AtBottom() {
		badge := renderScrollLockBadge(mainW, m.pal)
		vpLines := strings.Split(vpView, "\n")
		if len(vpLines) > 1 {
			vpLines[len(vpLines)-1] = badge
			vpView = strings.Join(vpLines, "\n")
		}
	}
	if m.acMode != acNone && m.overlay == overlayNone {
		acPopup := renderAutocompletePopup(mainW, m.viewport.Height, m.pal, m.acMode, m.acItems, m.acIndex)
		acH := lipgloss.Height(acPopup)
		vpLines := strings.Split(vpView, "\n")
		if acH < len(vpLines) {
			vpLines = vpLines[:len(vpLines)-acH]
			vpView = strings.Join(vpLines, "\n") + "\n" + acPopup
		} else {
			vpView = acPopup
		}
	}
	trayView := m.renderStepActivityTray(mainW)
	trayH := 0
	if trayView != "" {
		trayH = lipgloss.Height(trayView)
	}
	promptBox := m.renderPromptBox(mainW)
	footerGap := 0
	if m.height >= 20 {
		footerGap = 1
	}
	var leftCol string
	if trayView != "" {
		leftCol = lipgloss.JoinVertical(lipgloss.Left, vpView, trayView, promptBox)
	} else {
		leftCol = lipgloss.JoinVertical(lipgloss.Left, vpView, promptBox)
	}
	if footerGap > 0 {
		leftCol = lipgloss.JoinVertical(lipgloss.Left, leftCol, lipgloss.NewStyle().Background(m.pal.Bg).Width(mainW).Render(""))
	}
	var body string
	if m.hasSidebar() {
		sb := m.renderSidebar(30, m.viewport.Height+trayH+m.promptBoxHeight()+footerGap)
		body = lipgloss.NewStyle().Background(m.pal.Bg).Padding(0, 1).Render(
			lipgloss.JoinHorizontal(lipgloss.Top, leftCol, " ", sb),
		)
	} else {
		body = lipgloss.NewStyle().Background(m.pal.Bg).Padding(0, 1).Render(leftCol)
	}

	var footer string
	if m.toastText != "" {
		rem := 1.0 - time.Since(m.toastStart).Seconds()/3.0
		footer = renderToastProgress(m.toastText, rem, totalW+2, m.pal)
	} else {
		footer = m.renderDynamicFooter(totalW)
	}
	if m.showDevTools {
		footer = lipgloss.JoinVertical(lipgloss.Left, m.renderDevToolsBar(totalW+2), footer)
	}

	var screen string
	if m.tabBarHeight() > 0 {
		screen = lipgloss.JoinVertical(lipgloss.Left, m.renderTabBar(totalW+2), body, footer)
	} else {
		screen = lipgloss.JoinVertical(lipgloss.Left, body, footer)
	}

	if m.overlay != overlayNone {
		modal := m.renderOverlay()
		return compositeOverlay(screen, modal, m.width, m.height, m.pal)
	}
	return screen
}

func (m *tuiModel) renderSidebar(w, h int) string {
	sect := func(title, body string) string {
		return lipgloss.NewStyle().Foreground(m.pal.Primary).Bold(true).Render(title) + "\n" +
			lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(body)
	}
	content := strings.Join([]string{
		sect("SESSION", truncateStr(m.sessionID, w-4)),
		"",
		sect("MODEL", truncateStr(m.modelRef, w-4)),
		"",
		sect("AGENT", m.agentName),
		"",
		sect("THEME", truncateStr(m.themeName, w-4)),
		"",
		sect("MCP / SKILLS", fmt.Sprintf("%d mcp  •  %d skills", len(m.mcps), len(m.skills))),
		"",
		sect("TOKENS", fmt.Sprintf("in: %d\nout: %d\ncost: $%.4f", m.tokensIn, m.tokensOut, m.cost)),
		"",
		sect("SERVER", truncateStr(m.opts.Endpoint.URL, w-4)),
	}, "\n")

	innerH := h - 2 // RoundedBorder adds 1 row top + 1 row bottom
	if innerH < 4 {
		innerH = 4
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Border).
		Background(m.pal.BgPanel).
		Padding(1, 1).
		Width(w).
		Height(innerH).
		Render(content)
}

func (m *tuiModel) renderOverlay() string {
	if m.overlay == overlayTerminal {
		return m.renderTerminalModal()
	}
	if m.overlay == overlayMemory {
		return m.renderMemoryModal()
	}
	if m.overlay == overlayThoughts {
		return m.renderThoughtsModal()
	}
	if m.overlay == overlayBrowser {
		return m.renderBrowserModal()
	}
	if m.overlay == overlayMedia {
		return m.renderMediaModal()
	}
	if m.overlay == overlayLSP {
		return m.renderLSPModal()
	}
	if m.overlay == overlayInfo {
		return renderInfoModal(m.infoModal.Title, m.infoModal.Body, m.infoModal.Footer, m.width, m.pal)
	}
	if m.overlay == overlayDiff {
		modalW := minInt(96, maxInt(36, m.width-4))
		maxShow := maxInt(6, m.height-10)
		modeLabel := "unified"
		colored := ""
		if m.diffSplit {
			modeLabel = "split"
			colored = renderSplitDiff(m.diffText, modalW-6, m.pal)
		} else {
			colored = renderUnifiedDiff(m.diffText, modalW-6, m.pal)
		}
		lines := strings.Split(colored, "\n")
		start := m.diffScroll
		if start >= len(lines) {
			start = maxInt(0, len(lines)-1)
		}
		end := minInt(len(lines), start+maxShow)
		body := strings.Join(lines[start:end], "\n")
		hdr := fmt.Sprintf("Git Diff [%s] (%d–%d of %d)", modeLabel, start+1, end, len(lines))
		return renderInfoModal(hdr, body, "Tab/s split  •  ↑↓/PgUp/PgDn scroll  •  Esc close", modalW+4, m.pal)
	}
	if m.overlay == overlayPermission && m.permPrompt != nil {
		modalW := minInt(66, maxInt(34, m.width-4))
		rowW := modalW - 6
		body := fmt.Sprintf("Action:   %s\nResource: %s", m.permPrompt.Action, m.permPrompt.Resource)
		if m.permPrompt.Reason != "" {
			body += "\nReason:   " + m.permPrompt.Reason
		}
		items := m.overlayItems()
		var rows []string
		for i, it := range items {
			lbl := it.Label + "  " + it.Hint
			if i == m.overlayIndex {
				rows = append(rows, lipgloss.NewStyle().Background(m.pal.Primary).Foreground(m.pal.Bg).Bold(true).Width(rowW).Padding(0, 1).Render(lbl))
			} else {
				rows = append(rows, lipgloss.NewStyle().Foreground(m.pal.Text).Width(rowW).Padding(0, 1).Render(lbl))
			}
		}
		inner := lipgloss.NewStyle().Foreground(m.pal.Warning).Bold(true).Render("Permission Required") + "\n\n" +
			lipgloss.NewStyle().Foreground(m.pal.Text).Render(body) + "\n\n" +
			strings.Join(rows, "\n") + "\n\n" +
			lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("↑↓ choose  •  Enter confirm  •  Esc deny")
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.pal.Warning).Background(m.pal.BgPanel).Padding(1, 2).Width(modalW).Render(inner)
	}
	if m.overlay == overlayQuestion && m.questionStep < len(m.questionItems) {
		modalW := minInt(66, maxInt(34, m.width-4))
		rowW := modalW - 6
		q := m.questionItems[m.questionStep]
		title := fmt.Sprintf("Question (%d/%d)", m.questionStep+1, len(m.questionItems))
		if q.Header != "" {
			title = fmt.Sprintf("%s (%d/%d)", q.Header, m.questionStep+1, len(m.questionItems))
		}
		if m.questionCustom {
			inner := lipgloss.NewStyle().Foreground(m.pal.Secondary).Bold(true).Render(title) + "\n\n" +
				lipgloss.NewStyle().Foreground(m.pal.Text).Render(q.Question) + "\n\n" +
				m.filterInput.View() + "\n\n" +
				lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("Enter submit  •  Esc close")
			return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.pal.Secondary).Background(m.pal.BgPanel).Padding(1, 2).Width(modalW).Render(inner)
		}
		items := m.overlayItems()
		var rows []string
		for i, it := range items {
			if i == m.overlayIndex {
				rows = append(rows, lipgloss.NewStyle().Background(m.pal.Primary).Foreground(m.pal.Bg).Bold(true).Width(rowW).Padding(0, 1).Render(it.Label))
			} else {
				rows = append(rows, lipgloss.NewStyle().Foreground(m.pal.Text).Width(rowW).Padding(0, 1).Render(it.Label))
			}
		}
		inner := lipgloss.NewStyle().Foreground(m.pal.Secondary).Bold(true).Render(title) + "\n\n" +
			lipgloss.NewStyle().Foreground(m.pal.Text).Render(q.Question) + "\n\n" +
			strings.Join(rows, "\n") + "\n\n" +
			lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("↑↓ choose  •  Enter select  •  Esc close")
		return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.pal.Secondary).Background(m.pal.BgPanel).Padding(1, 2).Width(modalW).Render(inner)
	}
	title := "Command Palette"
	switch m.overlay {
	case overlayModels:
		if m.freeModelsOnly {
			title = "Select Model [FREE ONLY] (Ctrl+G all · Ctrl+F pin ★)"
		} else {
			title = "Select Model (Ctrl+G free · Ctrl+F pin ★)"
		}
	case overlayAgents:
		title = "Select Agent"
	case overlaySessions:
		if m.sessionRenameID != "" {
			title = "Rename Session"
		} else {
			title = "Switch Session (Ctrl+F pin · Ctrl+R rename · Ctrl+D del)"
		}
	case overlayThemes:
		title = "Select Theme (live preview)"
	case overlaySettings:
		title = "Settings"
	case overlayMCPs:
		title = "MCP Servers"
	case overlayConnect:
		title = "Connect Integration"
		switch {
		case m.customStep == 1:
			title = "Custom Provider (1/4): Provider ID"
		case m.customStep == 2:
			title = "Custom Provider (2/4): Base URL (" + m.customID + ")"
		case m.customStep == 3:
			title = "Custom Provider (3/4): API Key (" + m.customID + ")"
		case m.customStep == 4:
			title = "Custom Provider (4/4): Model IDs (" + m.customID + ")"
		case m.connectInteg != "" && m.connectPromptKey:
			title = "API Key: " + m.connectInteg
		case m.connectInteg != "":
			title = "Provider: " + m.connectInteg
		}
	case overlaySkills:
		title = "Skills"
	case overlayWorktrees:
		title = "Manage Worktrees"
	case overlayTimeline:
		title = "Session Timeline"
	case overlayFind:
		title = "Find in Session"
	case overlaySubagents:
		title = "Subagent Sessions"
	case overlayKeybinds:
		title = "Keybindings"
		if m.keybindEdit != "" {
			title = "Remap Keybind: " + m.keybindEdit
		}
	case overlayVariants:
		title = "Select Thinking Level"
	case overlayStash:
		title = "Prompt Stash (Enter restore · Ctrl+D del)"
	case overlayExperiments:
		title = "Experimental Feature Flags"
	}

	modalW := minInt(70, maxInt(34, m.width-4))
	rowW := modalW - 6

	items := m.overlayItems()
	maxShow := maxInt(4, minInt(16, m.height-10))
	start := 0
	if m.overlayIndex >= maxShow {
		start = m.overlayIndex - maxShow + 1
	}
	end := minInt(len(items), start+maxShow)
	if end-start < maxShow && start > 0 {
		start = maxInt(0, end-maxShow)
	}

	var rows []string
	rowTextW := rowW - 2
	for i := start; i < end; i++ {
		it := items[i]
		hintTxt := it.Hint
		hintAvail := 0
		if hintTxt != "" && rowTextW >= 32 {
			maxHint := maxInt(10, rowTextW*45/100)
			if lipgloss.Width(hintTxt) > maxHint {
				hintTxt = truncateStr(hintTxt, maxHint)
			}
			hintAvail = lipgloss.Width(hintTxt) + 2
		} else {
			hintTxt = ""
		}
		lbl := truncateStr(it.Label, maxInt(10, rowTextW-hintAvail))
		gap := rowTextW - lipgloss.Width(lbl) - lipgloss.Width(hintTxt)
		if gap < 1 && hintTxt != "" {
			gap = 1
		}
		if gap < 0 {
			gap = 0
		}
		if i == m.overlayIndex {
			rows = append(rows, lipgloss.NewStyle().
				Background(m.pal.Primary).
				Foreground(m.pal.Bg).
				Bold(true).
				Width(rowW).
				Padding(0, 1).
				Render(lbl+strings.Repeat(" ", gap)+hintTxt))
		} else {
			line := lipgloss.NewStyle().Foreground(m.pal.Text).Render(lbl+strings.Repeat(" ", gap))
			if hintTxt != "" {
				line += lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(hintTxt)
			}
			rows = append(rows, lipgloss.NewStyle().
				Width(rowW).
				Padding(0, 1).
				Render(line))
		}
	}
	if len(rows) == 0 {
		rows = append(rows, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Padding(0, 1).Render("No matches"))
	}

	hdrTitle := title
	if len(items) > maxShow {
		arrows := ""
		if start > 0 {
			arrows += "▲"
		}
		if end < len(items) {
			arrows += "▼"
		}
		hdrTitle = fmt.Sprintf("%s (%d–%d of %d) %s", title, start+1, end, len(items), arrows)
	} else if len(items) > 0 {
		hdrTitle = fmt.Sprintf("%s (%d)", title, len(items))
	}
	footerHint := "Esc close"
	if len(items) > 0 {
		footerHint = fmt.Sprintf("%d/%d  •  ↑↓ move  •  Enter select  •  Esc close", m.overlayIndex+1, len(items))
	}

	inner := lipgloss.NewStyle().Foreground(m.pal.Primary).Bold(true).Render(truncateStr(hdrTitle, rowW)) + "\n\n" +
		m.filterInput.View() + "\n" +
		strings.Repeat("─", rowW) + "\n" +
		strings.Join(rows, "\n") + "\n\n" +
		lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(truncateStr(footerHint, rowW))

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Primary).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(modalW).
		Render(inner)
}

func (m *tuiModel) resetCustomWizard() {
	m.customStep = 0
	m.customID = ""
	m.customBaseURL = ""
	m.customAPIKey = ""
	m.customWire = ""
}

func (m *tuiModel) applyTheme(name string) {
	m.themeName = name
	m.pal = paletteForTheme(name)
	m.filterInput.PromptStyle = lipgloss.NewStyle().Foreground(m.pal.Primary).Bold(true)
	m.filterInput.TextStyle = lipgloss.NewStyle().Foreground(m.pal.Text)
	m.spin.Style = lipgloss.NewStyle().Foreground(m.pal.Primary)
}

// renderPromptBox renders the full-width, left-accented, continuous-shimmer multi-line prompt area.
func (m *tuiModel) renderPromptBox(mainW int) string {
	if mainW < 24 {
		mainW = 24
	}
	innerW := mainW - 1 // 1 col reserved for left accent bar ('╻' / '┃' / '╹')
	textW := innerW - 4 // 3 cols left prefix (" › " / " $ " / "   ") + 1 col right pad/scroll-indicator
	if textW < 10 {
		textW = 10
	}
	m.input.width = textW

	accent := m.agentColor()
	pillLabel := strings.ToUpper(m.agentName)
	promptGlyph := "›"
	if m.shellMode {
		accent = m.pal.Warning
		pillLabel = "SHELL"
		promptGlyph = "$"
	}

	inputLines := m.input.renderLines(m.pal, accent)
	hasAbove, hasBelow := m.input.scrollIndicators()
	var thumbLines []string
	attH := 0
	if len(m.attachments) > 0 {
		attH = 1
		thumbLines = renderDraftImageStrip(m.attachments, innerW-2, m.pal)
		attH += len(thumbLines)
	}
	innerGap := 0
	if m.height >= 20 {
		innerGap = 1
	}
	totalBorderRows := 1 + attH + len(inputLines) + innerGap + 2 // top cap + att/thumbs + input + gap + meta + bottom lip
	dimBar := mixColor(m.pal.BgPanel, accent, 0.35)
	barIdx := 0
	nextBar := func(glyph string) string {
		b := renderShimmerBorderGlyph(glyph, barIdx, totalBorderRows, m.animFrame, accent, dimBar, m.busy, m.animations)
		barIdx++
		return b
	}
	padBg := lipgloss.NewStyle().Background(m.pal.BgElement)
	capStyle := lipgloss.NewStyle().Foreground(m.pal.BgElement).Background(m.pal.Bg)

	var rows []string
	// Subtle top half-block cap (always shown for crisp separation even on short Termux screens).
	rows = append(rows, nextBar("╻")+capStyle.Render(strings.Repeat("▄", innerW)))

	if len(m.attachments) > 0 {
		names := make([]string, 0, len(m.attachments))
		for _, p := range m.attachments {
			names = append(names, filepath.Base(p))
		}
		barTxt := formatAttachmentsBar(names, innerW-3, m.pal)
		padW := innerW - 2 - lipgloss.Width(barTxt)
		if padW < 0 {
			padW = 0
		}
		rows = append(rows, nextBar("┃")+padBg.Render(" ")+barTxt+padBg.Render(strings.Repeat(" ", padW+1)))
		for _, tl := range thumbLines {
			tpad := innerW - 2 - lipgloss.Width(tl)
			if tpad < 0 {
				tpad = 0
			}
			rows = append(rows, nextBar("┃")+padBg.Render(" ")+tl+padBg.Render(strings.Repeat(" ", tpad+1)))
		}
	}

	for i, ln := range inputLines {
		prefix := padBg.Render("   ")
		if i == 0 {
			prefix = padBg.Render(" ") +
				lipgloss.NewStyle().Foreground(accent).Background(m.pal.BgElement).Bold(true).Render(promptGlyph) +
				padBg.Render(" ")
		}
		rightChar := padBg.Render(" ")
		if i == 0 && hasAbove {
			rightChar = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.BgElement).Render("▲")
		} else if i == len(inputLines)-1 && hasBelow {
			rightChar = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Background(m.pal.BgElement).Render("▼")
		}
		rows = append(rows, nextBar("┃")+prefix+ln+rightChar)
	}
	// Clean inner breathing-room row separating input text from agent/model metaRow.
	if innerGap > 0 {
		rows = append(rows, nextBar("┃")+padBg.Render(strings.Repeat(" ", innerW)))
	}

	// Strictly non-wrapping metadata row (Agent pill + truncated Model + optional Provider/thinking-level/TPS).
	// Directory & branch live in the dynamic bottom footer so narrow phones get maximum room here.
	avail := innerW - 3 // 2 left spaces + 1 right space
	if avail < 10 {
		avail = 10
	}
	agPill := lipgloss.NewStyle().
		Bold(true).
		Foreground(m.pal.Bg).
		Background(accent).
		Padding(0, 1).
		Render(pillLabel)
	pillW := lipgloss.Width(agPill)

	modelID, provID := m.modelRef, ""
	if p, id, ok := strings.Cut(m.modelRef, "/"); ok {
		provID, modelID = p, id
	}

	metaRight := ""
	rightW := 0
	availLeft := avail
	// Reserve room for pill + 1-space separator (pill already has Padding(0,1)); truncate modelID so row NEVER wraps.
	modelBudget := availLeft - pillW - 1
	if modelBudget < 0 {
		modelBudget = 0
	}

	// Optional tags appended only if they fit alongside modelID.
	type tagPart struct {
		text  string
		color lipgloss.Color
	}
	var candTags []tagPart
	if provID != "" && innerW >= 42 {
		candTags = append(candTags, tagPart{" " + provID, m.pal.TextMuted})
	}
	if innerW >= 54 {
		vl := m.currentVariantLabel()
		switch {
		case vl == "off":
			candTags = append(candTags, tagPart{"  • think:off", m.pal.TextMuted})
		case vl != "default":
			candTags = append(candTags, tagPart{"  • " + vl, m.pal.Purple})
		case m.thinking:
			candTags = append(candTags, tagPart{"  • thinking", m.pal.Purple})
		}
	}
	if m.opts.Auto && innerW >= 54 {
		candTags = append(candTags, tagPart{"  • auto", m.pal.Warning})
	}
	if m.showTPS && m.liveTPS > 0 && innerW >= 58 {
		candTags = append(candTags, tagPart{fmt.Sprintf("  %.1f t/s", m.liveTPS), m.pal.Success})
	}

	rawModel := modelID
	minModelKeep := minInt(runewidth.StringWidth(rawModel), 14)
	usedTags := 0
	var chosenTags []tagPart
	for _, tg := range candTags {
		tw := runewidth.StringWidth(tg.text)
		if modelBudget-usedTags-tw >= minModelKeep {
			chosenTags = append(chosenTags, tg)
			usedTags += tw
		}
	}
	maxModelW := modelBudget - usedTags
	if maxModelW < 0 {
		maxModelW = 0
	}
	if runewidth.StringWidth(rawModel) > maxModelW {
		if maxModelW > 1 {
			rawModel = runewidth.Truncate(rawModel, maxModelW, "…")
		} else {
			rawModel = ""
		}
	}

	metaLeft := agPill
	if rawModel != "" {
		metaLeft += padBg.Render(" ") +
			lipgloss.NewStyle().Foreground(m.pal.Text).Background(m.pal.BgElement).Render(rawModel)
	}
	for _, tg := range chosenTags {
		metaLeft += lipgloss.NewStyle().Foreground(tg.color).Background(m.pal.BgElement).Render(tg.text)
	}

	gap := avail - lipgloss.Width(metaLeft) - rightW
	if gap < 0 {
		gap = 0
	}
	metaRow := nextBar("┃") + padBg.Render("  ") + metaLeft + padBg.Render(strings.Repeat(" ", gap)) + metaRight + padBg.Render(" ")
	rows = append(rows, metaRow)

	// Continuous shimmer bottom half-block lip matching outer terminal Bg.
	rows = append(rows, nextBar("╹")+capStyle.Render(strings.Repeat("▀", innerW)))
	return strings.Join(rows, "\n")
}

func (m *tuiModel) currentVariantLabel() string {
	if m.variant == "" {
		return "default"
	}
	return m.variant
}

func (m *tuiModel) saveCLISetting(key string, val any) {
	if m.cliPath == "" {
		return
	}
	if m.cliCfg == nil {
		m.cliCfg = config.CLIConfig{}
	}
	m.cliCfg[key] = val
	_ = config.SaveCLIConfig(m.cliPath, m.cliCfg)
}

func truncateStr(s string, max int) string {
	if max <= 3 || len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
