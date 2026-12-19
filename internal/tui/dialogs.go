package tui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/version"
)

type diffLoadedMsg struct {
	Diff string
	Err  string
}

type subagentsLoadedMsg struct {
	Items []db.SessionInfo
}

type toastClearMsg struct {
	ID int
}

type actionResultMsg struct {
	Toast    string
	Err      string
	Reload   bool
	Session  *db.SessionInfo
	Title    string
	InfoDlg  *infoDialogState
	RefreshV bool
}

type infoDialogState struct {
	Title  string
	Body   string
	Footer string
}

type extraLoadedMsg struct {
	MCPs         []mcpStatusEntry
	Skills       []skillItem
	Commands     []commandItem
	Worktrees    []worktreeEntry
	Integrations []integrationEntry
	Files        []string
}

func (m *tuiModel) setToast(msg string) tea.Cmd {
	m.toastSeq++
	seq := m.toastSeq
	m.toastText = msg
	m.toastStart = time.Now()
	return tea.Tick(3*time.Second, func(time.Time) tea.Msg {
		return toastClearMsg{ID: seq}
	})
}

func (m *tuiModel) fetchDiffCmd() tea.Cmd {
	sid := m.sessionID
	dir := m.dir
	return func() tea.Msg {
		if sid != "" {
			if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session/"+url.PathEscape(sid)+"/diff", nil, nil); err == nil {
				defer resp.Body.Close()
				var out struct {
					Diff string `json:"diff"`
				}
				if json.NewDecoder(resp.Body).Decode(&out) == nil {
					return diffLoadedMsg{Diff: out.Diff}
				}
			}
		}
		out, err := exec.Command("git", "-C", dir, "diff").Output()
		if err != nil {
			return diffLoadedMsg{Err: err.Error()}
		}
		return diffLoadedMsg{Diff: string(out)}
	}
}

func (m *tuiModel) revertTurnCmd() tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		if sid == "" {
			return actionResultMsg{Err: "No active session"}
		}
		resp, err := m.opts.Endpoint.Do(http.MethodPost, "/api/session/"+url.PathEscape(sid)+"/revert", nil, nil)
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return actionResultMsg{Err: fmt.Sprintf("Undo failed: HTTP %d", resp.StatusCode)}
		}
		return actionResultMsg{Toast: "Reverted last turn (/redo to restore)", Reload: true}
	}
}

func (m *tuiModel) unrevertTurnCmd() tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		if sid == "" {
			return actionResultMsg{Err: "No active session"}
		}
		resp, err := m.opts.Endpoint.Do(http.MethodDelete, "/api/session/"+url.PathEscape(sid)+"/revert", nil, nil)
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return actionResultMsg{Err: fmt.Sprintf("Redo failed: HTTP %d", resp.StatusCode)}
		}
		return actionResultMsg{Toast: "Restored reverted turn", Reload: true}
	}
}

func (m *tuiModel) replyPermissionCmd(reqID, decision string) tea.Cmd {
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/permission/reply", map[string]any{
			"id":       reqID,
			"decision": decision,
		})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Permission: " + decision}
	}
}

func (m *tuiModel) replyQuestionCmd(callID, answer string) tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		if sid == "" {
			return nil
		}
		resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/form", map[string]any{
			"id":     callID,
			"answer": answer,
		})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Answer submitted"}
	}
}

func (m *tuiModel) loadSubagentsCmd() tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		if sid == "" {
			return subagentsLoadedMsg{}
		}
		resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/session?parentID="+url.QueryEscape(sid)+"&limit=50", nil, nil)
		if err != nil {
			return subagentsLoadedMsg{}
		}
		defer resp.Body.Close()
		var res struct {
			Data []db.SessionInfo `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		return subagentsLoadedMsg{Items: res.Data}
	}
}

func (m *tuiModel) loadExtrasCmd() tea.Cmd {
	dir := m.dir
	return func() tea.Msg {
		var out extraLoadedMsg
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/mcp?directory="+url.QueryEscape(dir), nil, nil); err == nil {
			var res struct {
				Data []mcpStatusEntry `json:"data"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&res)
			_ = resp.Body.Close()
			out.MCPs = res.Data
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/skill?directory="+url.QueryEscape(dir), nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Skills)
			_ = resp.Body.Close()
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/command?directory="+url.QueryEscape(dir), nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Commands)
			_ = resp.Body.Close()
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/worktree?directory="+url.QueryEscape(dir), nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Worktrees)
			_ = resp.Body.Close()
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/integration?directory="+url.QueryEscape(dir), nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Integrations)
			_ = resp.Body.Close()
		}
		if resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/fs/find?q=&directory="+url.QueryEscape(dir), nil, nil); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&out.Files)
			_ = resp.Body.Close()
		}
		return out
	}
}

func (m *tuiModel) forkSessionCmd() tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		if sid == "" {
			return actionResultMsg{Err: "No active session to fork"}
		}
		resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/fork", map[string]any{})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return actionResultMsg{Err: fmt.Sprintf("Fork failed: HTTP %d", resp.StatusCode)}
		}
		var forked db.SessionInfo
		_ = json.NewDecoder(resp.Body).Decode(&forked)
		return actionResultMsg{
			Toast:   "Forked session: " + forked.ID,
			Session: &forked,
			Reload:  true,
		}
	}
}

func (m *tuiModel) compactSessionCmd() tea.Cmd {
	sid := m.sessionID
	return func() tea.Msg {
		if sid == "" {
			return actionResultMsg{Err: "No active session to compact"}
		}
		resp, err := m.opts.Endpoint.PostJSON("/api/session/"+url.PathEscape(sid)+"/compact", map[string]any{})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var out struct {
			Summary string `json:"summary"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		msg := "Session compacted"
		if out.Summary != "" {
			msg = out.Summary
		}
		return actionResultMsg{Toast: msg}
	}
}

func (m *tuiModel) renameSessionCmd(title string) tea.Cmd {
	return m.renameSessionByIDCmd(m.sessionID, title)
}

func (m *tuiModel) renameSessionByIDCmd(sid, title string) tea.Cmd {
	return func() tea.Msg {
		if sid == "" || strings.TrimSpace(title) == "" {
			return actionResultMsg{Err: "Provide a session title"}
		}
		b, _ := json.Marshal(map[string]any{"title": title})
		resp, err := m.opts.Endpoint.Do(http.MethodPatch, "/api/session/"+url.PathEscape(sid), bytes.NewReader(b), http.Header{"Content-Type": {"application/json"}})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		msg := actionResultMsg{Toast: "Renamed session", Reload: true}
		if sid == m.sessionID {
			msg.Title = title
		}
		return msg
	}
}

func (m *tuiModel) deleteSessionByIDCmd(sid string) tea.Cmd {
	return func() tea.Msg {
		if sid == "" {
			return actionResultMsg{Err: "No session selected"}
		}
		resp, err := m.opts.Endpoint.Do(http.MethodDelete, "/api/session/"+url.PathEscape(sid), nil, nil)
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Deleted session", Reload: true}
	}
}

func (m *tuiModel) exportSessionCmd() tea.Cmd {
	sid := m.sessionID
	dir := m.dir
	return func() tea.Msg {
		if sid == "" {
			return actionResultMsg{Err: "No active session"}
		}
		resp, err := m.opts.Endpoint.Do(http.MethodGet, "/api/experimental/session/"+url.PathEscape(sid)+"/export", nil, nil)
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var out any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		b, _ := json.MarshalIndent(out, "", "  ")
		target := filepath.Join(dir, "session-"+sid+".json")
		if err := os.WriteFile(target, append(b, '\n'), 0o644); err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		return actionResultMsg{Toast: "Exported to " + filepath.Base(target)}
	}
}

func (m *tuiModel) reloadConfigCmd() tea.Cmd {
	dir := m.dir
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/location/reload?directory="+url.QueryEscape(dir), map[string]any{})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Configuration reloaded", Reload: true}
	}
}

func (m *tuiModel) pairCmd() tea.Cmd {
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/pair", map[string]any{})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		var res struct {
			Code      string `json:"code"`
			ExpiresIn int    `json:"expires_in"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		link := strings.TrimRight(m.opts.Endpoint.URL, "/") + "/auth/connect/" + res.Code
		return actionResultMsg{
			InfoDlg: &infoDialogState{
				Title:  "Pair Device",
				Body:   fmt.Sprintf("One-time link (expires in %d min):\n\n%s", maxInt(1, res.ExpiresIn/60), link),
				Footer: "Esc / Enter close",
			},
		}
	}
}

func (m *tuiModel) createWorktreeCmd() tea.Cmd {
	dir := m.dir
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/worktree?directory="+url.QueryEscape(dir), map[string]any{})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			var errObj struct {
				Error string `json:"error"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&errObj)
			return actionResultMsg{Err: errObj.Error}
		}
		var wt worktreeEntry
		_ = json.NewDecoder(resp.Body).Decode(&wt)
		return actionResultMsg{Toast: "Created worktree: " + filepath.Base(wt.Directory), Reload: true}
	}
}

func (m *tuiModel) saveCredentialCmd(integID, key string) tea.Cmd {
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/integration/"+url.PathEscape(integID)+"/connect/key", map[string]any{
			"key":   key,
			"label": integID,
		})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return actionResultMsg{Err: fmt.Sprintf("Failed to save key: HTTP %d", resp.StatusCode)}
		}
		return actionResultMsg{Toast: "Connected " + integID + " (models activated)", Reload: true}
	}
}

func (m *tuiModel) activateCredentialCmd(credID string) tea.Cmd {
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/credential/"+url.PathEscape(credID)+"/activate", map[string]any{})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Switched active account", Reload: true}
	}
}

func (m *tuiModel) deleteCredentialCmd(credID string) tea.Cmd {
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.Do(http.MethodDelete, "/api/credential/"+url.PathEscape(credID), nil, nil)
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		return actionResultMsg{Toast: "Disconnected credential", Reload: true}
	}
}

func (m *tuiModel) saveCustomProviderCmd(id, baseURL, apiKey, wire string, modelList []string) tea.Cmd {
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/provider/custom", map[string]any{
			"id":      id,
			"name":    id,
			"baseURL": baseURL,
			"apiKey":  apiKey,
			"wire":    wire,
			"models":  modelList,
		})
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			var errObj struct {
				Error string `json:"error"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&errObj)
			if errObj.Error != "" {
				return actionResultMsg{Err: errObj.Error}
			}
			return actionResultMsg{Err: fmt.Sprintf("Failed to save provider: HTTP %d", resp.StatusCode)}
		}
		msg := "Saved custom provider: " + id
		if len(modelList) > 0 {
			msg = fmt.Sprintf("Connected %s (%s/%s)", id, id, modelList[0])
		}
		return actionResultMsg{Toast: msg, Reload: true}
	}
}

func (m *tuiModel) deleteCustomProviderCmd(id string) tea.Cmd {
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.Do(http.MethodDelete, "/api/provider/custom/"+url.PathEscape(id), nil, nil)
		if err != nil {
			return actionResultMsg{Err: err.Error()}
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return actionResultMsg{Err: fmt.Sprintf("Failed to remove provider: HTTP %d", resp.StatusCode)}
		}
		return actionResultMsg{Toast: "Removed custom provider: " + id, Reload: true}
	}
}

func (m *tuiModel) runShellCmd(cmdLine string) tea.Cmd {
	dir := m.dir
	return func() tea.Msg {
		resp, err := m.opts.Endpoint.PostJSON("/api/shell?directory="+url.QueryEscape(dir), map[string]any{
			"command": cmdLine,
		})
		if err != nil {
			return shellOutputMsg{Cmd: cmdLine, Output: err.Error(), Err: true}
		}
		defer resp.Body.Close()
		var res struct {
			Output string `json:"output"`
			Error  string `json:"error,omitempty"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		out := res.Output
		if res.Error != "" {
			out += "\n" + res.Error
		}
		return shellOutputMsg{Cmd: cmdLine, Output: strings.TrimRight(out, "\n"), Err: res.Error != ""}
	}
}

type shellOutputMsg struct {
	Cmd    string
	Output string
	Err    bool
}

func copyToClipboard(text string) string {
	// OSC 52 works over SSH / Termux TTY directly.
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	_, _ = os.Stdout.WriteString("\x1b]52;c;" + encoded + "\a")
	if bin, err := exec.LookPath("termux-clipboard-set"); err == nil {
		cmd := exec.Command(bin)
		cmd.Stdin = strings.NewReader(text)
		_ = cmd.Run()
	}
	return "Copied last response to clipboard"
}

func buildHelpModalBody() string {
	return strings.Join([]string{
		"Keybinds:  Tab agent · Ctrl+P palette · Ctrl+M model",
		"  Ctrl+S sessions · Ctrl+T theme · Ctrl+B sidebar",
		"  Ctrl+O tools · Alt+S steps · Ctrl+R fold think",
		"  Alt+T effort · Ctrl+L mouse · Alt+1-9 tab · Ctrl+C stop",
		"",
		"Slash Commands (42):",
		"  /new /sessions /models /agents /themes /settings",
		"  /connect /mcps /skills /worktrees /cd /rename",
		"  /fork /compact /undo /redo /diff /tools /steps",
		"  /attach /subagents /terminal /lsp /memory /thoughts",
		"  /browser /keybinds /mouse /timeline /find /copy",
		"  /export /variants /sidebar /usage /status /debug",
		"  /reload /pair /clear /help /exit",
	}, "\n")
}

func (m *tuiModel) buildStatusModal() infoDialogState {
	mcpLines := []string{"  (none configured)"}
	if len(m.mcps) > 0 {
		mcpLines = nil
		for _, mc := range m.mcps {
			icon := "○"
			switch mc.Status.Status {
			case "connected":
				icon = "✓"
			case "needs_auth":
				icon = "⚠"
			case "failed":
				icon = "✗"
			}
			mcpLines = append(mcpLines, fmt.Sprintf("  %s %s (%s)", icon, mc.Name, mc.Status.Status))
		}
	}
	body := strings.Join([]string{
		fmt.Sprintf("Brand:     %s v%s", version.Brand, version.Version),
		fmt.Sprintf("Server:    %s", m.opts.Endpoint.URL),
		fmt.Sprintf("Directory: %s", m.dir),
		fmt.Sprintf("Session:   %s", m.sessionID),
		fmt.Sprintf("Model:     %s", m.modelRef),
		fmt.Sprintf("Agent:     %s", m.agentName),
		fmt.Sprintf("Theme:     %s", m.themeName),
		fmt.Sprintf("Models:    %d available", len(m.models)),
		fmt.Sprintf("Skills:    %d available", len(m.skills)),
		"MCP Servers:",
	}, "\n") + "\n" + strings.Join(mcpLines, "\n")
	return infoDialogState{Title: "Status", Body: body, Footer: "Esc / Enter close"}
}

func (m *tuiModel) buildDebugModal() infoDialogState {
	g, _ := paths.Resolve()
	body := strings.Join([]string{
		fmt.Sprintf("Version:   %s v%s", version.Brand, version.Version),
		fmt.Sprintf("Config:    %s", g.Config),
		fmt.Sprintf("Data/DB:   %s", g.DB),
		fmt.Sprintf("Cache:     %s", g.Cache),
		fmt.Sprintf("State:     %s", g.State),
		fmt.Sprintf("Endpoint:  %s", m.opts.Endpoint.URL),
		fmt.Sprintf("Terminal:  %dx%d", m.width, m.height),
	}, "\n")
	return infoDialogState{Title: "Debug Info", Body: body, Footer: "Esc / Enter close"}
}

func (m *tuiModel) buildUsageModal() infoDialogState {
	body := strings.Join([]string{
		fmt.Sprintf("Current Session: %s", m.sessionID),
		fmt.Sprintf("  Input Tokens:  %d", m.tokensIn),
		fmt.Sprintf("  Output Tokens: %d", m.tokensOut),
		fmt.Sprintf("  Est. Cost:     $%.4f", m.cost),
		"",
		"Run `dz-harness stats` in terminal for multi-day heatmaps & model breakdown.",
	}, "\n")
	return infoDialogState{Title: "Session Usage", Body: body, Footer: "Esc / Enter close"}
}
