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

	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/models"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/runner"
	"github.com/dzshowrav/dz-harness/internal/server"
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
)

type chatTool struct {
	ID     string
	Name   string
	Status string // "running", "completed", "error"
	Input  string
	Output string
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
	input    textinput.Model
	spin     spinner.Model

	overlay      overlayMode
	filterInput  textinput.Model
	overlayIndex int

	eventCh chan tea.Msg
}

// Run launches the interactive Bubble Tea TUI (or non-TTY runner fallback).
func Run(ctx context.Context, opts Options) error {
	if opts.Demo {
		pal := defaultPalette()
		badge := lipgloss.NewStyle().Bold(true).Foreground(pal.Bg).Background(pal.Primary).Padding(0, 1).Render(version.Brand)
		title := lipgloss.NewStyle().Foreground(pal.Text).Bold(true).Render("opencode v" + version.Version + " (mini demo)")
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

	ti := textinput.New()
	ti.Placeholder = "Ask anything... (/ for commands, Tab to switch agent)"
	ti.Focus()
	ti.CharLimit = 8192
	ti.Prompt = ""
	ti.TextStyle = lipgloss.NewStyle().Foreground(pal.Text)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(pal.TextMuted)

	fiInput := textinput.New()
	fiInput.Placeholder = "Type to filter..."
	fiInput.Prompt = "> "
	fiInput.PromptStyle = lipgloss.NewStyle().Foreground(pal.Primary).Bold(true)
	fiInput.TextStyle = lipgloss.NewStyle().Foreground(pal.Text)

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

	m := &tuiModel{
		ctx:         ctx,
		opts:        opts,
		dir:         dir,
		pal:         pal,
		themeName:   themeName,
		cliPath:     cliPath,
		cliCfg:      cliCfg,
		width:       80,
		height:      24,
		sidebar:     sidebar,
		agentName:   agentName,
		modelRef:    modelRef,
		input:       ti,
		filterInput: fiInput,
		spin:        sp,
		eventCh:     make(chan tea.Msg, 128),
	}
	m.resizeLayout()
	m.refreshViewport()

	var teaOpts []tea.ProgramOption
	if !opts.Mini {
		teaOpts = append(teaOpts, tea.WithAltScreen(), tea.WithMouseCellMotion())
	} else {
		teaOpts = append(teaOpts, tea.WithAltScreen())
	}

	p := tea.NewProgram(m, teaOpts...)
	_, runErr := p.Run()
	return runErr
}

func (m *tuiModel) Init() tea.Cmd {
	return tea.Batch(
		m.spin.Tick,
		textinput.Blink,
		m.bootstrapCmd(),
		m.listenSSECmd(),
	)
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
			if resp, err := m.opts.Endpoint.PostJSON("/api/session", map[string]any{
				"id":       sid,
				"agent":    m.agentName,
				"location": db.LocationRef{Directory: m.dir},
			}); err == nil {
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

func (m *tuiModel) sendPromptCmd(text string) tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/prompt", map[string]any{
			"id":   db.NewID("msg"),
			"text": text,
		})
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
	return func() tea.Msg {
		if sid != "" && strings.Contains(ref, "/") {
			parts := strings.SplitN(ref, "/", 2)
			resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/model", map[string]any{
				"model": db.ModelRef{ProviderID: parts[0], ID: parts[1]},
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
		return out
	}
}

func (m *tuiModel) newSessionCmd() tea.Cmd {
	return func() tea.Msg {
		var out loadedDataMsg
		out.Models = m.models
		out.Agents = m.agents
		out.Branch = m.branch
		if resp, err := m.opts.Endpoint.PostJSON("/api/session", map[string]any{
			"agent":    m.agentName,
			"location": db.LocationRef{Directory: m.dir},
		}); err == nil {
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
		cmds = append(cmds, cmd)

	case loadedDataMsg:
		m.models = msg.Models
		m.agents = msg.Agents
		m.sessions = msg.Sessions
		if msg.Branch != "" {
			m.branch = msg.Branch
		}
		if msg.Session.ID != "" {
			m.sessionID = msg.Session.ID
			m.sesTitle = msg.Session.Title
			m.tokensIn = msg.Session.Tokens.Input
			m.tokensOut = msg.Session.Tokens.Output
			m.cost = msg.Session.Cost
			if msg.Session.Agent != "" {
				m.agentName = msg.Session.Agent
			}
			if msg.Session.Model != nil && msg.Session.Model.ProviderID != "" {
				m.modelRef = msg.Session.Model.ProviderID + "/" + msg.Session.Model.ID
			}
		}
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
		if m.ctx.Err() == nil {
			cmds = append(cmds, tea.Tick(2*time.Second, func(time.Time) tea.Msg {
				return nil
			}))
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
		switch msg.String() {
		case "ctrl+c":
			if m.busy && m.sessionID != "" {
				m.busy = false
				go func() {
					resp, err := m.opts.Endpoint.Do(http.MethodPost, "/api/session/"+url.PathEscape(m.sessionID)+"/interrupt", nil, nil)
					if err == nil {
						_ = resp.Body.Close()
					}
				}()
				m.entries = append(m.entries, chatEntry{Role: "system", Text: "Interrupted.", Timestamp: time.Now()})
				m.refreshViewport()
				return m, tea.Batch(cmds...)
			}
			return m, tea.Quit
		case "ctrl+d":
			return m, tea.Quit
		case "tab":
			m.cycleAgent(&cmds)
			return m, tea.Batch(cmds...)
		case "ctrl+p":
			m.openOverlay(overlayCommands)
			return m, textinput.Blink
		case "ctrl+m":
			m.openOverlay(overlayModels)
			return m, textinput.Blink
		case "ctrl+s":
			m.openOverlay(overlaySessions)
			return m, textinput.Blink
		case "ctrl+t":
			m.openOverlay(overlayThemes)
			return m, textinput.Blink
		case "ctrl+b":
			m.sidebar = !m.sidebar
			m.saveCLISetting("sidebar", m.sidebar)
			m.resizeLayout()
			m.refreshViewport()
			return m, nil
		case "pgup", "ctrl+u":
			m.viewport.PageUp()
			return m, nil
		case "pgdown":
			m.viewport.PageDown()
			return m, nil
		case "enter":
			val := strings.TrimSpace(m.input.Value())
			if val == "" {
				return m, nil
			}
			m.input.SetValue("")
			if strings.HasPrefix(val, "/") {
				if quit := m.handleSlashCommand(val, &cmds); quit {
					return m, tea.Quit
				}
				m.refreshViewport()
				return m, tea.Batch(cmds...)
			}
			m.submitText(val, &cmds)
			return m, tea.Batch(cmds...)
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)

	case tea.MouseMsg:
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m *tuiModel) submitText(text string, cmds *[]tea.Cmd) {
	m.busy = true
	m.entries = append(m.entries, chatEntry{
		Role:      "user",
		Text:      text,
		Timestamp: time.Now(),
	})
	m.refreshViewport()
	*cmds = append(*cmds, m.sendPromptCmd(text))
}

func (m *tuiModel) handleServerEvent(evt server.Event) {
	sid, _ := evt.Data["sessionID"].(string)
	if sid != "" && sid != m.sessionID {
		return
	}
	switch evt.Type {
	case "session.step.started":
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
	case "session.reasoning.ended":
		txt, _ := evt.Data["text"].(string)
		if idx := m.lastAssistantIdx(); idx >= 0 {
			m.entries[idx].Reasoning += txt
		}
	case "session.text.ended":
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
				ID: id, Name: name, Status: "running", Input: string(inpB),
			})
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
	case "session.step.ended":
		if toks, ok := evt.Data["tokens"].(map[string]any); ok {
			if in, ok := toks["input"].(float64); ok {
				m.tokensIn += int64(in)
			}
			if out, ok := toks["output"].(float64); ok {
				m.tokensOut += int64(out)
			}
		}
	case "session.execution.succeeded":
		m.busy = false
	case "session.execution.failed":
		m.busy = false
		errMsg := "execution failed"
		if em, ok := evt.Data["error"].(map[string]any); ok {
			if msg, ok := em["message"].(string); ok {
				errMsg = msg
			}
		}
		m.entries = append(m.entries, chatEntry{Role: "error", Text: errMsg, Timestamp: time.Now()})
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
			return
		}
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

func (m *tuiModel) handleSlashCommand(raw string, cmds *[]tea.Cmd) bool {
	parts := strings.Fields(raw)
	switch parts[0] {
	case "/exit", "/quit", "/q":
		return true
	case "/help":
		m.entries = append(m.entries, chatEntry{
			Role: "system",
			Text: "Slash commands:\n  /new        Create a new session\n  /models     Open model picker (Ctrl+M)\n  /agents     Open agent picker (Tab cycles)\n  /sessions   Open session switcher (Ctrl+S)\n  /themes     Open theme picker (Ctrl+T)\n  /thinking   Toggle thinking blocks\n  /sidebar    Toggle info sidebar (Ctrl+B)\n  /clear      Clear transcript view\n  /exit       Quit TUI",
		})
	case "/models":
		m.openOverlay(overlayModels)
	case "/agents":
		m.openOverlay(overlayAgents)
	case "/sessions":
		m.openOverlay(overlaySessions)
	case "/themes", "/theme":
		m.openOverlay(overlayThemes)
	case "/new":
		*cmds = append(*cmds, m.newSessionCmd())
	case "/thinking":
		m.thinking = !m.thinking
		m.entries = append(m.entries, chatEntry{
			Role: "system",
			Text: fmt.Sprintf("Thinking display: %v", m.thinking),
		})
	case "/sidebar":
		m.sidebar = !m.sidebar
		m.saveCLISetting("sidebar", m.sidebar)
		m.resizeLayout()
	case "/clear":
		m.entries = nil
	default:
		m.entries = append(m.entries, chatEntry{
			Role: "error",
			Text: "Unknown slash command: " + parts[0] + " (try /help)",
		})
	}
	return false
}

func (m *tuiModel) openOverlay(mode overlayMode) {
	m.overlay = mode
	m.overlayIndex = 0
	m.filterInput.SetValue("")
	m.filterInput.Focus()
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
		all := []overlayItem{
			{Label: "Switch Model", Hint: "Ctrl+M", Value: "models"},
			{Label: "Switch Agent", Hint: "Tab", Value: "agents"},
			{Label: "Switch Session", Hint: "Ctrl+S", Value: "sessions"},
			{Label: "Switch Theme", Hint: "Ctrl+T", Value: "themes"},
			{Label: "New Session", Hint: "/new", Value: "new"},
			{Label: "Toggle Sidebar", Hint: "Ctrl+B", Value: "sidebar"},
			{Label: "Toggle Thinking", Hint: "/thinking", Value: "thinking"},
			{Label: "Clear View", Hint: "/clear", Value: "clear"},
			{Label: "Quit", Hint: "Ctrl+C", Value: "quit"},
		}
		for _, it := range all {
			if q == "" || strings.Contains(strings.ToLower(it.Label), q) {
				items = append(items, it)
			}
		}
	case overlayModels:
		for _, mod := range m.models {
			ref := mod.ProviderID + "/" + mod.ID
			hint := ""
			if mod.Free {
				hint = "free"
			} else if mod.Context > 0 {
				hint = fmt.Sprintf("%dk ctx", mod.Context/1000)
			}
			if q == "" || strings.Contains(strings.ToLower(ref), q) {
				items = append(items, overlayItem{Label: ref, Hint: hint, Value: ref})
			}
		}
	case overlayAgents:
		for _, a := range m.agents {
			if q == "" || strings.Contains(strings.ToLower(a), q) {
				items = append(items, overlayItem{Label: a, Value: a})
			}
		}
	case overlaySessions:
		for _, s := range m.sessions {
			lbl := s.Title
			if lbl == "" {
				lbl = s.ID
			}
			hint := time.UnixMilli(s.Time.Updated).Local().Format("Jan 02 15:04")
			if q == "" || strings.Contains(strings.ToLower(lbl+" "+s.ID), q) {
				items = append(items, overlayItem{Label: lbl, Hint: hint, Value: s.ID})
			}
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
	}
	return items
}

func (m *tuiModel) handleOverlayKey(msg tea.KeyMsg, cmds *[]tea.Cmd) tea.Cmd {
	items := m.overlayItems()
	switch msg.String() {
	case "esc", "ctrl+c":
		m.overlay = overlayNone
		m.input.Focus()
		return nil
	case "up", "ctrl+k":
		if m.overlayIndex > 0 {
			m.overlayIndex--
		}
		return nil
	case "down", "ctrl+j":
		if m.overlayIndex < len(items)-1 {
			m.overlayIndex++
		}
		return nil
	case "enter":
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
			switch sel.Value {
			case "models":
				m.openOverlay(overlayModels)
			case "agents":
				m.openOverlay(overlayAgents)
			case "sessions":
				m.openOverlay(overlaySessions)
			case "themes":
				m.openOverlay(overlayThemes)
			case "new":
				*cmds = append(*cmds, m.newSessionCmd())
			case "sidebar":
				m.sidebar = !m.sidebar
				m.saveCLISetting("sidebar", m.sidebar)
				m.resizeLayout()
			case "thinking":
				m.thinking = !m.thinking
			case "clear":
				m.entries = nil
			case "quit":
				return tea.Quit
			}
		case overlayModels:
			m.modelRef = sel.Value
			m.saveCLISetting("model", sel.Value)
			*cmds = append(*cmds, m.switchModelCmd(sel.Value))
		case overlayAgents:
			m.agentName = sel.Value
			*cmds = append(*cmds, m.switchAgentCmd(sel.Value))
		case overlaySessions:
			*cmds = append(*cmds, m.loadSessionCmd(sel.Value))
		case overlayThemes:
			m.applyTheme(sel.Value)
			m.saveCLISetting("theme", sel.Value)
		}
		m.refreshViewport()
		return tea.Batch(*cmds...)
	}
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	m.overlayIndex = 0
	return cmd
}

func (m *tuiModel) mainPaneWidth() int {
	if m.width <= 0 {
		return 80
	}
	if m.sidebar && !m.opts.Mini && m.width >= 104 {
		return m.width - 34
	}
	return m.width - 2
}

func (m *tuiModel) resizeLayout() {
	if m.width <= 0 || m.height <= 0 {
		return
	}
	mainW := m.mainPaneWidth()
	if mainW < 24 {
		mainW = 24
	}
	vpH := m.height - 8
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
	inW := mainW - 6
	if inW < 16 {
		inW = 16
	}
	m.input.Width = inW
}

func (m *tuiModel) refreshViewport() {
	if !m.ready {
		return
	}
	mainW := m.mainPaneWidth()
	if len(m.entries) == 0 {
		m.viewport.SetContent(m.renderHomeScreen(mainW))
		return
	}

	var blocks []string
	contentW := mainW - 4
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
		Width(contentW)

	for _, e := range m.entries {
		switch e.Role {
		case "user":
			hdr := lipgloss.NewStyle().Foreground(m.agentColor()).Bold(true).Render("You")
			blocks = append(blocks, userBox.Render(hdr+"\n"+e.Text))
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
				parts = append(parts, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Italic(true).Width(contentW).Render("Thinking: "+strings.TrimSpace(e.Reasoning)))
			}
			for _, t := range e.Tools {
				icon := lipgloss.NewStyle().Foreground(m.pal.Warning).Render("◐")
				if t.Status == "completed" {
					icon = lipgloss.NewStyle().Foreground(m.pal.Success).Render("✓")
				} else if t.Status == "error" {
					icon = lipgloss.NewStyle().Foreground(m.pal.Error).Render("✗")
				}
				cardText := fmt.Sprintf("%s %s %s", icon, lipgloss.NewStyle().Bold(true).Foreground(m.pal.Secondary).Render(t.Name), lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(truncateStr(t.Input, contentW-16)))
				if t.Output != "" {
					preview := strings.ReplaceAll(strings.TrimSpace(t.Output), "\n", " ")
					cardText += "\n  " + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(truncateStr(preview, contentW-6))
				}
				card := lipgloss.NewStyle().
					Border(lipgloss.RoundedBorder()).
					BorderForeground(m.pal.Border).
					Background(m.pal.BgPanel).
					Padding(0, 1).
					Width(contentW - 2).
					Render(cardText)
				parts = append(parts, card)
			}
			if strings.TrimSpace(e.Text) != "" {
				parts = append(parts, lipgloss.NewStyle().Foreground(m.pal.Text).Width(contentW).Render(strings.TrimSpace(e.Text)))
			}
			blocks = append(blocks, strings.Join(parts, "\n"))
		case "system":
			blocks = append(blocks, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Padding(0, 1).Render(e.Text))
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
				Width(contentW)
			blocks = append(blocks, errBox.Render("Error: "+e.Text))
		}
	}

	if m.busy {
		blocks = append(blocks, lipgloss.NewStyle().Foreground(m.pal.Primary).Render(m.spin.View()+" Thinking..."))
	}

	m.viewport.SetContent(strings.Join(blocks, "\n\n"))
	m.viewport.GotoBottom()
}

func (m *tuiModel) renderHomeScreen(width int) string {
	leftLines := logoLeft
	rightLines := logoRight
	if m.opts.Mini || width < 46 {
		leftLines = miniLogoLeft
		rightLines = miniLogoRight
	}
	leftStyle := lipgloss.NewStyle().Foreground(m.pal.TextMuted)
	rightStyle := lipgloss.NewStyle().Foreground(m.pal.Text).Bold(true)
	var logoRows []string
	for i := range leftLines {
		logoRows = append(logoRows, leftStyle.Render(leftLines[i])+" "+rightStyle.Render(rightLines[i]))
	}
	logo := strings.Join(logoRows, "\n")

	brandPill := lipgloss.NewStyle().
		Bold(true).
		Foreground(m.pal.Bg).
		Background(m.pal.Primary).
		Padding(0, 1).
		Render(version.Brand)

	verBadge := lipgloss.NewStyle().
		Foreground(m.pal.TextMuted).
		Render("opencode v" + version.Version)

	metaLine := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(
		fmt.Sprintf("%s  •  model %s  •  agent %s", filepath.Base(m.dir), m.modelRef, m.agentName),
	)

	tipsCard := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Border).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(minInt(width-4, 62)).
		Render(
			lipgloss.NewStyle().Foreground(m.pal.Primary).Bold(true).Render("Quick Shortcuts") + "\n" +
				lipgloss.NewStyle().Foreground(m.pal.Text).Render("Tab") + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("       Switch agent (Build / Plan)\n") +
				lipgloss.NewStyle().Foreground(m.pal.Text).Render("Ctrl+M") + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("    Pick model ("+fmt.Sprintf("%d", len(m.models))+" available)\n") +
				lipgloss.NewStyle().Foreground(m.pal.Text).Render("Ctrl+S") + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("    Switch session ("+fmt.Sprintf("%d", len(m.sessions))+" recent)\n") +
				lipgloss.NewStyle().Foreground(m.pal.Text).Render("Ctrl+P") + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("    Command palette  •  /help for slash commands"),
		)

	inner := lipgloss.JoinVertical(lipgloss.Center,
		"",
		brandPill+"  "+verBadge,
		"",
		logo,
		"",
		metaLine,
		"",
		tipsCard,
	)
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

	title := m.sesTitle
	if title == "" {
		title = "New session"
	}
	dirLabel := filepath.Base(m.dir)
	if m.branch != "" {
		dirLabel += " (" + m.branch + ")"
	}
	innerW := totalW - 2
	if innerW < 20 {
		innerW = 20
	}
	brandBadge := lipgloss.NewStyle().Bold(true).Foreground(m.pal.Bg).Background(m.pal.Primary).Padding(0, 1).Render(version.Brand)
	dirLabel = truncateStr(dirLabel, maxInt(8, innerW/3))
	hdrRight := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(dirLabel)
	availTitle := innerW - lipgloss.Width(brandBadge) - lipgloss.Width(hdrRight) - 2
	if availTitle < 4 {
		availTitle = 4
	}
	hdrLeft := brandBadge + " " + lipgloss.NewStyle().Bold(true).Foreground(m.pal.Text).Render(truncateStr(title, availTitle))
	gap := innerW - lipgloss.Width(hdrLeft) - lipgloss.Width(hdrRight)
	if gap < 1 {
		gap = 1
	}
	header := lipgloss.NewStyle().
		Background(m.pal.BgPanel).
		BorderStyle(lipgloss.NormalBorder()).
		BorderBottom(true).
		BorderForeground(m.pal.Border).
		Width(totalW).
		Padding(0, 1).
		Render(hdrLeft + strings.Repeat(" ", gap) + hdrRight)

	body := m.viewport.View()
	if m.sidebar && !m.opts.Mini && m.width >= 104 {
		sb := m.renderSidebar(30, m.viewport.Height)
		body = lipgloss.JoinHorizontal(lipgloss.Top, body, " ", sb)
	}

	agPill := lipgloss.NewStyle().
		Bold(true).
		Foreground(m.pal.Bg).
		Background(m.agentColor()).
		Padding(0, 1).
		Render(strings.ToUpper(m.agentName))

	modPill := lipgloss.NewStyle().
		Foreground(m.pal.Secondary).
		Render(m.modelRef)

	promptBox := lipgloss.NewStyle().
		BorderStyle(lipgloss.ThickBorder()).
		BorderLeft(true).
		BorderTop(true).
		BorderBottom(true).
		BorderRight(false).
		BorderForeground(m.agentColor()).
		Background(m.pal.BgElement).
		Padding(0, 1).
		Width(mainW - 2).
		Render(m.input.View() + "\n" + agPill + " " + modPill)

	var slashHint string
	if strings.HasPrefix(m.input.Value(), "/") && m.overlay == overlayNone {
		slashHint = lipgloss.NewStyle().Foreground(m.pal.TextMuted).Padding(0, 1).Render(
			"Commands: /help  /new  /models  /agents  /sessions  /themes  /thinking  /sidebar  /clear  /exit",
		)
	}

	footerLeft := lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(
		truncateStr("Tab agent  Ctrl+M model  Ctrl+S sessions  Ctrl+T theme  Ctrl+P palette  Ctrl+B sidebar", totalW),
	)
	footer := lipgloss.NewStyle().Padding(0, 1).Render(footerLeft)
	if slashHint != "" {
		footer = slashHint
	}

	screen := lipgloss.JoinVertical(lipgloss.Left, header, body, promptBox, footer)

	if m.overlay != overlayNone {
		modal := m.renderOverlay()
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal,
			lipgloss.WithWhitespaceChars(" "),
			lipgloss.WithWhitespaceForeground(m.pal.Bg),
		)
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
		sect("TOKENS", fmt.Sprintf("in: %d\nout: %d\ncost: $%.4f", m.tokensIn, m.tokensOut, m.cost)),
		"",
		sect("SERVER", truncateStr(m.opts.Endpoint.URL, w-4)),
	}, "\n")

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Border).
		Background(m.pal.BgPanel).
		Padding(1, 1).
		Width(w).
		Height(h).
		Render(content)
}

func (m *tuiModel) renderOverlay() string {
	title := "Command Palette"
	switch m.overlay {
	case overlayModels:
		title = "Select Model"
	case overlayAgents:
		title = "Select Agent"
	case overlaySessions:
		title = "Switch Session"
	case overlayThemes:
		title = "Select Theme"
	}

	modalW := minInt(60, maxInt(30, m.width-4))
	rowW := modalW - 6

	items := m.overlayItems()
	maxShow := 10
	start := 0
	if m.overlayIndex >= maxShow {
		start = m.overlayIndex - maxShow + 1
	}
	end := minInt(len(items), start+maxShow)

	var rows []string
	for i := start; i < end; i++ {
		it := items[i]
		line := truncateStr(it.Label, rowW-12)
		if it.Hint != "" {
			line += "  " + lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render(it.Hint)
		}
		if i == m.overlayIndex {
			rows = append(rows, lipgloss.NewStyle().
				Background(m.pal.Primary).
				Foreground(m.pal.Bg).
				Bold(true).
				Width(rowW).
				Padding(0, 1).
				Render(truncateStr(it.Label+"  "+it.Hint, rowW-2)))
		} else {
			rows = append(rows, lipgloss.NewStyle().
				Foreground(m.pal.Text).
				Padding(0, 1).
				Render(line))
		}
	}
	if len(rows) == 0 {
		rows = append(rows, lipgloss.NewStyle().Foreground(m.pal.TextMuted).Padding(0, 1).Render("No matches"))
	}

	inner := lipgloss.NewStyle().Foreground(m.pal.Primary).Bold(true).Render(title) + "\n\n" +
		m.filterInput.View() + "\n" +
		strings.Repeat("─", rowW) + "\n" +
		strings.Join(rows, "\n") + "\n\n" +
		lipgloss.NewStyle().Foreground(m.pal.TextMuted).Render("↑↓ move • Enter select • Esc close")

	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.pal.Primary).
		Background(m.pal.BgPanel).
		Padding(1, 2).
		Width(modalW).
		Render(inner)
}

func (m *tuiModel) applyTheme(name string) {
	m.themeName = name
	m.pal = paletteForTheme(name)
	m.input.TextStyle = lipgloss.NewStyle().Foreground(m.pal.Text)
	m.input.PlaceholderStyle = lipgloss.NewStyle().Foreground(m.pal.TextMuted)
	m.filterInput.PromptStyle = lipgloss.NewStyle().Foreground(m.pal.Primary).Bold(true)
	m.filterInput.TextStyle = lipgloss.NewStyle().Foreground(m.pal.Text)
	m.spin.Style = lipgloss.NewStyle().Foreground(m.pal.Primary)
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
