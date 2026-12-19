package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ConsoleEntry records a page console or exception message.
type ConsoleEntry struct {
	Level     string `json:"level"` // error, warning, info, debug
	Text      string `json:"text"`
	Timestamp int64  `json:"timestamp"`
}

// NetEntry records a captured HTTP/network request and response metadata.
type NetEntry struct {
	Index      int               `json:"index"`
	RequestID  string            `json:"requestId"`
	URL        string            `json:"url"`
	Method     string            `json:"method"`
	Resource   string            `json:"resourceType,omitempty"`
	Status     int               `json:"status,omitempty"`
	StatusText string            `json:"statusText,omitempty"`
	MimeType   string            `json:"mimeType,omitempty"`
	ReqHeaders map[string]string `json:"requestHeaders,omitempty"`
	ReqBody    string            `json:"requestBody,omitempty"`
	ResHeaders map[string]string `json:"responseHeaders,omitempty"`
	NavGen     int               `json:"-"`
}

// TabInfo summarizes an open browser tab/target.
type TabInfo struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Active bool   `json:"active"`
}

// StatusInfo describes the browser subsystem state for /api/browser & TUI /browser.
type StatusInfo struct {
	Available    bool      `json:"available"`
	ChromiumPath string    `json:"chromiumPath,omitempty"`
	CDPURL       string    `json:"cdpUrl,omitempty"`
	Running      bool      `json:"running"`
	FallbackMode bool      `json:"fallbackMode"`
	Tabs         []TabInfo `json:"tabs"`
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

// Engine manages a headless/remote Chromium CDP session (with pure-Go HTTP fallback).
type Engine struct {
	mu           sync.Mutex
	workDir      string
	cdpURLOpt    string
	autoInstall  bool
	cmd          *exec.Cmd
	userDataDir  string
	debugBaseURL string
	targetID     string
	ws           *wsConn
	nextID       int
	pending      map[int]chan cdpReply
	closing      bool

	console       []ConsoleEntry
	consoleNavIdx int
	network       []NetEntry
	networkNavIdx int
	dialogOpen    bool
	dialogMsg     string
	dialogType    string

	// Pure-Go HTTP fallback state when no Chromium binary exists
	fallbackMode bool
	fbHistory    []string
	fbURL        string
	fbHTML       string
	fbTitle      string
}

// NewEngine creates a lazy browser engine rooted at workDir.
func NewEngine(workDir, cdpURL string, autoInstall bool) *Engine {
	if workDir == "" {
		workDir, _ = os.Getwd()
	}
	return &Engine{
		workDir:     workDir,
		cdpURLOpt:   strings.TrimRight(cdpURL, "/"),
		autoInstall: autoInstall,
		pending:     map[int]chan cdpReply{},
	}
}

// Status inspects availability without forcing Chromium startup.
func (e *Engine) Status() StatusInfo {
	path, ok := FindChromium()
	e.mu.Lock()
	running := e.ws != nil
	fb := e.fallbackMode
	dbg := e.debugBaseURL
	tid := e.targetID
	e.mu.Unlock()
	if e.cdpURLOpt != "" {
		dbg = e.cdpURLOpt
		ok = true
	}
	st := StatusInfo{
		Available:    ok,
		ChromiumPath: path,
		CDPURL:       dbg,
		Running:      running,
		FallbackMode: fb,
		Tabs:         []TabInfo{},
	}
	if dbg != "" {
		if tabs, err := fetchTargets(dbg); err == nil {
			for i := range tabs {
				if tabs[i].ID == tid {
					tabs[i].Active = true
				}
			}
			st.Tabs = tabs
		}
	}
	return st
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

type targetJSON struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func fetchTargetsRaw(debugBaseURL string) ([]targetJSON, error) {
	cli := &http.Client{Timeout: 2 * time.Second}
	resp, err := cli.Get(strings.TrimRight(debugBaseURL, "/") + "/json/list")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var list []targetJSON
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, err
	}
	return list, nil
}

func fetchTargets(debugBaseURL string) ([]TabInfo, error) {
	raw, err := fetchTargetsRaw(debugBaseURL)
	if err != nil {
		return nil, err
	}
	var out []TabInfo
	for _, t := range raw {
		if t.Type == "page" {
			out = append(out, TabInfo{ID: t.ID, Title: t.Title, URL: t.URL})
		}
	}
	return out, nil
}

// EnsureStarted connects to remote CDP, launches headless Chromium, or enables HTTP fallback.
func (e *Engine) EnsureStarted(ctx context.Context) (bool, error) {
	e.mu.Lock()
	if e.ws != nil {
		e.mu.Unlock()
		return true, nil
	}
	e.mu.Unlock()

	if e.cdpURLOpt != "" {
		return e.attachDebugBase(ctx, e.cdpURLOpt)
	}

	chromePath, found := FindChromium()
	if !found && e.autoInstall && IsTermux() {
		_ = InstallChromium(ctx, io.Discard)
		chromePath, found = FindChromium()
	}
	if !found {
		e.mu.Lock()
		e.fallbackMode = true
		e.mu.Unlock()
		return false, nil
	}

	port, err := freePort()
	if err != nil {
		return false, err
	}
	udd, err := os.MkdirTemp("", "dz-chromium-*")
	if err != nil {
		return false, err
	}

	args := []string{
		"--headless=new",
		"--no-sandbox",
		"--disable-gpu",
		"--disable-dev-shm-usage",
		"--disable-background-networking",
		"--no-first-run",
		"--no-default-browser-check",
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--user-data-dir=" + udd,
		"about:blank",
	}
	cmd := exec.Command(chromePath, args...)
	cmd.Env = append(os.Environ(), "DBUS_SESSION_BUS_ADDRESS=/dev/null")
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(udd)
		return false, fmt.Errorf("failed launching chromium (%s): %w", chromePath, err)
	}

	dbgURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	e.mu.Lock()
	e.cmd = cmd
	e.userDataDir = udd
	e.debugBaseURL = dbgURL
	e.fallbackMode = false
	e.mu.Unlock()

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ok, err := e.attachDebugBase(ctx, dbgURL); err == nil && ok {
			return true, nil
		}
		select {
		case <-ctx.Done():
			_ = e.Close()
			return false, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	_ = e.Close()
	return false, fmt.Errorf("timed out waiting for Chromium CDP on %s", dbgURL)
}

func (e *Engine) attachDebugBase(ctx context.Context, dbgBase string) (bool, error) {
	list, err := fetchTargetsRaw(dbgBase)
	if err != nil {
		return false, err
	}
	for _, t := range list {
		if t.Type == "page" && t.WebSocketDebuggerURL != "" {
			return e.connectTarget(ctx, dbgBase, t.ID, t.WebSocketDebuggerURL)
		}
	}
	return false, fmt.Errorf("no page target found at %s", dbgBase)
}

func (e *Engine) connectTarget(ctx context.Context, dbgBase, targetID, wsURL string) (bool, error) {
	ws, err := wsDial(ctx, wsURL)
	if err != nil {
		return false, err
	}
	e.mu.Lock()
	if e.ws != nil {
		_ = e.ws.Close()
	}
	e.ws = ws
	e.debugBaseURL = dbgBase
	e.targetID = targetID
	e.closing = false
	e.pending = map[int]chan cdpReply{}
	e.nextID = 1
	e.mu.Unlock()

	go e.readLoop(ws)

	_, _ = e.CallCDP(ctx, "Page.enable", nil)
	_, _ = e.CallCDP(ctx, "Runtime.enable", nil)
	_, _ = e.CallCDP(ctx, "Network.enable", nil)
	_, _ = e.CallCDP(ctx, "Page.setInterceptFileChooserDialog", map[string]any{"enabled": true})
	return true, nil
}

func (e *Engine) readLoop(ws *wsConn) {
	defer func() {
		e.mu.Lock()
		for id, ch := range e.pending {
			ch <- cdpReply{err: fmt.Errorf("CDP connection closed")}
			delete(e.pending, id)
		}
		if e.ws == ws {
			e.ws = nil
		}
		e.mu.Unlock()
	}()
	for {
		raw, err := ws.ReadMessage()
		if err != nil {
			return
		}
		var frame struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &frame) != nil {
			continue
		}
		if frame.ID > 0 {
			e.mu.Lock()
			ch, ok := e.pending[frame.ID]
			if ok {
				delete(e.pending, frame.ID)
			}
			e.mu.Unlock()
			if ok {
				if frame.Error != nil {
					ch <- cdpReply{err: fmt.Errorf("CDP error (%d): %s", frame.Error.Code, frame.Error.Message)}
				} else {
					ch <- cdpReply{result: frame.Result}
				}
			}
			continue
		}
		e.handleEvent(frame.Method, frame.Params)
	}
}

func toStrMap(in map[string]any) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = fmt.Sprintf("%v", v)
	}
	return out
}

func (e *Engine) handleEvent(method string, params json.RawMessage) {
	switch method {
	case "Runtime.consoleAPICalled":
		var p struct {
			Type string `json:"type"`
			Args []struct {
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
		}
		if json.Unmarshal(params, &p) == nil {
			var parts []string
			for _, a := range p.Args {
				if a.Value != nil {
					parts = append(parts, fmt.Sprintf("%v", a.Value))
				} else if a.Description != "" {
					parts = append(parts, a.Description)
				}
			}
			lvl := strings.ToLower(p.Type)
			if lvl == "log" {
				lvl = "info"
			}
			e.mu.Lock()
			e.console = append(e.console, ConsoleEntry{Level: lvl, Text: strings.Join(parts, " "), Timestamp: time.Now().UnixMilli()})
			if len(e.console) > 500 {
				e.console = e.console[len(e.console)-500:]
			}
			e.mu.Unlock()
		}
	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text string `json:"text"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(params, &p) == nil && p.ExceptionDetails.Text != "" {
			e.mu.Lock()
			e.console = append(e.console, ConsoleEntry{Level: "error", Text: p.ExceptionDetails.Text, Timestamp: time.Now().UnixMilli()})
			e.mu.Unlock()
		}
	case "Network.requestWillBeSent":
		var p struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				URL      string         `json:"url"`
				Method   string         `json:"method"`
				Headers  map[string]any `json:"headers"`
				PostData string         `json:"postData"`
			} `json:"request"`
		}
		if json.Unmarshal(params, &p) == nil {
			e.mu.Lock()
			e.network = append(e.network, NetEntry{
				Index:      len(e.network) + 1,
				RequestID:  p.RequestID,
				URL:        p.Request.URL,
				Method:     p.Request.Method,
				Resource:   p.Type,
				ReqHeaders: toStrMap(p.Request.Headers),
				ReqBody:    p.Request.PostData,
			})
			e.mu.Unlock()
		}
	case "Network.responseReceived":
		var p struct {
			RequestID string `json:"requestId"`
			Response  struct {
				Status     int            `json:"status"`
				StatusText string         `json:"statusText"`
				MimeType   string         `json:"mimeType"`
				Headers    map[string]any `json:"headers"`
			} `json:"response"`
		}
		if json.Unmarshal(params, &p) == nil {
			e.mu.Lock()
			for i := len(e.network) - 1; i >= 0; i-- {
				if e.network[i].RequestID == p.RequestID {
					e.network[i].Status = p.Response.Status
					e.network[i].StatusText = p.Response.StatusText
					e.network[i].MimeType = p.Response.MimeType
					e.network[i].ResHeaders = toStrMap(p.Response.Headers)
					break
				}
			}
			e.mu.Unlock()
		}
	case "Page.javascriptDialogOpening":
		var p struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		}
		if json.Unmarshal(params, &p) == nil {
			e.mu.Lock()
			e.dialogOpen = true
			e.dialogMsg = p.Message
			e.dialogType = p.Type
			e.mu.Unlock()
		}
	}
}

// CallCDP sends a JSON-RPC CDP method and waits for its result.
func (e *Engine) CallCDP(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	e.mu.Lock()
	ws := e.ws
	if ws == nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("CDP not connected")
	}
	e.nextID++
	id := e.nextID
	ch := make(chan cdpReply, 1)
	e.pending[id] = ch
	e.mu.Unlock()

	if params == nil {
		params = map[string]any{}
	}
	payload, _ := json.Marshal(map[string]any{
		"id":     id,
		"method": method,
		"params": params,
	})
	if err := ws.WriteText(payload); err != nil {
		e.mu.Lock()
		delete(e.pending, id)
		e.mu.Unlock()
		return nil, err
	}
	select {
	case rep := <-ch:
		return rep.result, rep.err
	case <-ctx.Done():
		e.mu.Lock()
		delete(e.pending, id)
		e.mu.Unlock()
		return nil, ctx.Err()
	case <-time.After(20 * time.Second):
		e.mu.Lock()
		delete(e.pending, id)
		e.mu.Unlock()
		return nil, fmt.Errorf("CDP %s timed out", method)
	}
}

// Eval runs a JavaScript expression in the page and unmarshals the returned value.
func (e *Engine) Eval(ctx context.Context, expr string, out any) error {
	raw, err := e.CallCDP(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"awaitPromise":  true,
		"returnByValue": true,
	})
	if err != nil {
		return err
	}
	var env struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	if env.ExceptionDetails != nil {
		return fmt.Errorf("JS exception: %s", env.ExceptionDetails.Text)
	}
	if out != nil && len(env.Result.Value) > 0 {
		return json.Unmarshal(env.Result.Value, out)
	}
	return nil
}

// Close closes the CDP connection and cleans up any Chromium process & temp profile dir.
func (e *Engine) Close() error {
	e.mu.Lock()
	ws := e.ws
	e.ws = nil
	cmd := e.cmd
	e.cmd = nil
	udd := e.userDataDir
	e.userDataDir = ""
	e.debugBaseURL = ""
	e.targetID = ""
	e.mu.Unlock()

	if ws != nil {
		_ = ws.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
	if udd != "" {
		_ = os.RemoveAll(udd)
	}
	return nil
}

// --- Lightweight pure-Go HTTP fallback helpers when Chromium isn't available ---

var (
	reTitleTag  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reScriptTag = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reAnyTag    = regexp.MustCompile(`(?is)<[^>]+>`)
)

func (e *Engine) httpFallbackNavigate(ctx context.Context, targetURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (DZ-HARNESS Pure-Go Fallback)")
	cli := &http.Client{Timeout: 20 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	html := string(body)
	title := targetURL
	if m := reTitleTag.FindStringSubmatch(html); len(m) == 2 {
		title = strings.TrimSpace(m[1])
	}
	e.mu.Lock()
	if e.fbURL != "" {
		e.fbHistory = append(e.fbHistory, e.fbURL)
	}
	e.fbURL = resp.Request.URL.String()
	e.fbTitle = title
	e.fbHTML = html
	e.network = append(e.network, NetEntry{
		Index:    len(e.network) + 1,
		URL:      e.fbURL,
		Method:   http.MethodGet,
		Resource: "Document",
		Status:   resp.StatusCode,
		MimeType: resp.Header.Get("Content-Type"),
	})
	e.mu.Unlock()
	return fmt.Sprintf("Navigated (HTTP fallback — install Chromium via `dz-harness mcp setup-playwright` for full JS/screenshots) to %s\nTitle: %s\nStatus: %d", resp.Request.URL.String(), title, resp.StatusCode), nil
}

func (e *Engine) httpFallbackSnapshot() string {
	e.mu.Lock()
	u, title, html := e.fbURL, e.fbTitle, e.fbHTML
	e.mu.Unlock()
	if html == "" {
		return "No page loaded yet. Call browser_navigate first."
	}
	clean := reScriptTag.ReplaceAllString(html, "\n")
	clean = reAnyTag.ReplaceAllString(clean, " ")
	fields := strings.Fields(clean)
	text := strings.Join(fields, " ")
	if len(text) > 4000 {
		text = text[:4000] + "..."
	}
	return fmt.Sprintf("- document %q [%s]\n  [HTTP Fallback Text]\n  %s", title, u, text)
}
