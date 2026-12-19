package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Symbol describes a document symbol returned by a live LSP server.
type Symbol struct {
	Name   string `json:"name"`
	Kind   int    `json:"kind"`
	Line   int    `json:"line,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Location describes a file position returned by definition/references requests.
type Location struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// CompletionItem describes an LSP completion candidate.
type CompletionItem struct {
	Label  string `json:"label"`
	Kind   int    `json:"kind,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// ActiveClientInfo summarizes a warm running LSP process.
type ActiveClientInfo struct {
	ServerID   string   `json:"serverID"`
	RootDir    string   `json:"rootDir"`
	PID        int      `json:"pid"`
	LastUsedMs int64    `json:"lastUsedMs"`
	OpenFiles  int      `json:"openFiles"`
	Extensions []string `json:"extensions"`
}

type rpcResponse struct {
	result any
	err    error
}

// Client speaks framed Content-Length JSON-RPC 2.0 to an LSP binary over stdio.
// A background reader goroutine routes responses and captures publishDiagnostics notifications.
type Client struct {
	spec     ServerStatus
	rootDir  string
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   *bufio.Reader
	writeMu  sync.Mutex
	mu       sync.Mutex
	nextID   int
	pending  map[int]chan rpcResponse
	diags    map[string][]Diagnostic
	opened   map[string]int
	lastUsed time.Time
	closed   bool
	doneCh   chan struct{}
}

// Manager keeps LSP processes warm per (rootDir, serverID) and reaps idle sessions.
type Manager struct {
	mu      sync.Mutex
	clients map[string]*Client
	idleTTL time.Duration
}

// DefaultManager is the process-wide warm LSP session pool.
var DefaultManager = NewManager(5 * time.Minute)

// NewManager creates a warm LSP manager with the given idle timeout.
func NewManager(idleTTL time.Duration) *Manager {
	if idleTTL <= 0 {
		idleTTL = 5 * time.Minute
	}
	return &Manager{
		clients: map[string]*Client{},
		idleTTL: idleTTL,
	}
}

func findSpecForFile(filePath string) *ServerStatus {
	ext := strings.ToLower(filepath.Ext(filePath))
	for _, s := range ProbeServers() {
		if !s.Installed {
			continue
		}
		for _, e := range s.Extensions {
			if e == ext {
				cp := s
				return &cp
			}
		}
	}
	return nil
}

// GetOrStart returns an existing warm LSP client for (rootDir, filePath ext) or spawns one.
func (m *Manager) GetOrStart(ctx context.Context, rootDir, filePath string) (*Client, error) {
	spec := findSpecForFile(filePath)
	if spec == nil {
		return nil, fmt.Errorf("no installed LSP server for extension %q", strings.ToLower(filepath.Ext(filePath)))
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		absRoot = rootDir
	}
	key := absRoot + "::" + spec.ID

	m.mu.Lock()
	m.reapIdleLocked()
	if existing, ok := m.clients[key]; ok && !existing.isClosed() {
		existing.touch()
		m.mu.Unlock()
		return existing, nil
	}
	m.mu.Unlock()

	client, err := StartClientWithSpec(ctx, absRoot, *spec)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	if existing, ok := m.clients[key]; ok && !existing.isClosed() {
		m.mu.Unlock()
		client.Close()
		existing.touch()
		return existing, nil
	}
	m.clients[key] = client
	m.mu.Unlock()
	return client, nil
}

func (m *Manager) reapIdleLocked() {
	now := time.Now()
	for k, c := range m.clients {
		if c.isClosed() || now.Sub(c.lastUsedTime()) > m.idleTTL {
			delete(m.clients, k)
			go c.Close()
		}
	}
}

// Active returns metadata for all currently warm LSP processes.
func (m *Manager) Active() []ActiveClientInfo {
	m.mu.Lock()
	m.reapIdleLocked()
	out := make([]ActiveClientInfo, 0, len(m.clients))
	for _, c := range m.clients {
		pid := 0
		if c.cmd != nil && c.cmd.Process != nil {
			pid = c.cmd.Process.Pid
		}
		c.mu.Lock()
		openN := len(c.opened)
		last := c.lastUsed.UnixMilli()
		c.mu.Unlock()
		out = append(out, ActiveClientInfo{
			ServerID:   c.spec.ID,
			RootDir:    c.rootDir,
			PID:        pid,
			LastUsedMs: last,
			OpenFiles:  openN,
			Extensions: c.spec.Extensions,
		})
	}
	m.mu.Unlock()
	return out
}

// CachedDiagnostics returns all publishDiagnostics captured by warm LSP clients under rootDir.
func (m *Manager) CachedDiagnostics(rootDir string) []Diagnostic {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		absRoot = rootDir
	}
	m.mu.Lock()
	var snap []*Client
	for _, c := range m.clients {
		if !c.isClosed() && (rootDir == "" || c.rootDir == absRoot) {
			snap = append(snap, c)
		}
	}
	m.mu.Unlock()
	var out []Diagnostic
	for _, c := range snap {
		out = append(out, c.Diagnostics()...)
	}
	return out
}

// CloseAll shuts down every warm LSP process managed by m.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	clients := make([]*Client, 0, len(m.clients))
	for k, c := range m.clients {
		clients = append(clients, c)
		delete(m.clients, k)
	}
	m.mu.Unlock()
	for _, c := range clients {
		c.Close()
	}
}

// StartClient launches the LSP binary matching filePath's extension, if installed.
func StartClient(ctx context.Context, rootDir, filePath string) (*Client, error) {
	spec := findSpecForFile(filePath)
	if spec == nil {
		return nil, fmt.Errorf("no installed LSP server for extension %q", strings.ToLower(filepath.Ext(filePath)))
	}
	return StartClientWithSpec(ctx, rootDir, *spec)
}

// StartClientWithSpec launches a specific LSP binary over stdio with background response dispatch.
func StartClientWithSpec(ctx context.Context, rootDir string, spec ServerStatus) (*Client, error) {
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Dir = rootDir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	c := &Client{
		spec:     spec,
		rootDir:  rootDir,
		cmd:      cmd,
		stdin:    stdin,
		stdout:   bufio.NewReader(stdout),
		nextID:   1,
		pending:  map[int]chan rpcResponse{},
		diags:    map[string][]Diagnostic{},
		opened:   map[string]int{},
		lastUsed: time.Now(),
		doneCh:   make(chan struct{}),
	}
	go c.readLoop()

	initTimeout := 5 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem > 0 && rem < initTimeout {
			initTimeout = rem
		}
	}
	if _, err := c.call("initialize", map[string]any{
		"processId":    os.Getpid(),
		"rootUri":      fileURI(rootDir),
		"capabilities": map[string]any{},
	}, initTimeout); err != nil {
		c.Close()
		return nil, err
	}
	_ = c.notify("initialized", map[string]any{})
	return c, nil
}

func fileURI(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	return (&url.URL{Scheme: "file", Path: abs}).String()
}

func uriToPath(u string) string {
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme != "file" {
		return u
	}
	return parsed.Path
}

func (c *Client) touch() {
	c.mu.Lock()
	c.lastUsed = time.Now()
	c.mu.Unlock()
}

func (c *Client) lastUsedTime() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastUsed
}

func (c *Client) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *Client) sendFrame(payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.isClosed() {
		return fmt.Errorf("LSP client closed")
	}
	hdr := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(b))
	if _, err := io.WriteString(c.stdin, hdr); err != nil {
		return err
	}
	_, err = c.stdin.Write(b)
	return err
}

func (c *Client) readFrame() (map[string]any, error) {
	contentLen := 0
	for {
		line, err := c.stdout.ReadString('\n')
		if err != nil {
			return nil, err
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "content-length:") {
			v := strings.TrimSpace(trimmed[len("content-length:"):])
			contentLen, _ = strconv.Atoi(v)
		}
	}
	if contentLen <= 0 || contentLen > 16*1024*1024 {
		return nil, fmt.Errorf("invalid Content-Length: %d", contentLen)
	}
	buf := make([]byte, contentLen)
	if _, err := io.ReadFull(c.stdout, buf); err != nil {
		return nil, err
	}
	var msg map[string]any
	if err := json.Unmarshal(buf, &msg); err != nil {
		return nil, err
	}
	return msg, nil
}

func (c *Client) readLoop() {
	defer func() {
		c.mu.Lock()
		c.closed = true
		for id, ch := range c.pending {
			ch <- rpcResponse{err: fmt.Errorf("LSP connection closed")}
			delete(c.pending, id)
		}
		c.mu.Unlock()
		close(c.doneCh)
	}()
	for {
		msg, err := c.readFrame()
		if err != nil {
			return
		}
		if rid, hasID := msg["id"].(float64); hasID {
			id := int(rid)
			c.mu.Lock()
			ch, ok := c.pending[id]
			if ok {
				delete(c.pending, id)
			}
			c.mu.Unlock()
			if ok {
				if em, hasErr := msg["error"].(map[string]any); hasErr {
					ch <- rpcResponse{err: fmt.Errorf("LSP error: %v", em["message"])}
				} else {
					ch <- rpcResponse{result: msg["result"]}
				}
			}
			continue
		}
		if method, _ := msg["method"].(string); method == "textDocument/publishDiagnostics" {
			c.recordDiagnostics(msg["params"])
		}
	}
}

func (c *Client) recordDiagnostics(params any) {
	pm, ok := params.(map[string]any)
	if !ok {
		return
	}
	uri, _ := pm["uri"].(string)
	if uri == "" {
		return
	}
	fp := uriToPath(uri)
	rawList, _ := pm["diagnostics"].([]any)
	parsed := make([]Diagnostic, 0, len(rawList))
	for _, it := range rawList {
		dm, ok := it.(map[string]any)
		if !ok {
			continue
		}
		msg, _ := dm["message"].(string)
		src, _ := dm["source"].(string)
		if src == "" {
			src = c.spec.ID
		}
		sev := "info"
		if sn, ok := dm["severity"].(float64); ok {
			switch int(sn) {
			case 1:
				sev = "error"
			case 2:
				sev = "warning"
			}
		}
		line := 0
		if r, ok := dm["range"].(map[string]any); ok {
			if st, ok := r["start"].(map[string]any); ok {
				if l, ok := st["line"].(float64); ok {
					line = int(l) + 1
				}
			}
		}
		parsed = append(parsed, Diagnostic{
			File:     fp,
			Line:     line,
			Severity: sev,
			Source:   src,
			Message:  msg,
		})
	}
	c.mu.Lock()
	c.diags[fp] = parsed
	c.mu.Unlock()
}

// Diagnostics returns cached publishDiagnostics items from this client.
func (c *Client) Diagnostics() []Diagnostic {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []Diagnostic
	for _, list := range c.diags {
		out = append(out, list...)
	}
	return out
}

func (c *Client) notify(method string, params any) error {
	return c.sendFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *Client) call(method string, params any, timeout time.Duration) (any, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, fmt.Errorf("LSP client closed")
	}
	id := c.nextID
	c.nextID++
	ch := make(chan rpcResponse, 1)
	c.pending[id] = ch
	c.lastUsed = time.Now()
	c.mu.Unlock()

	if err := c.sendFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case resp := <-ch:
		return resp.result, resp.err
	case <-time.After(timeout):
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, fmt.Errorf("LSP %s timed out", method)
	}
}

func (c *Client) ensureOpen(filePath string) (string, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return "", err
	}
	uri := fileURI(filePath)
	c.mu.Lock()
	ver := c.opened[uri]
	c.opened[uri] = ver + 1
	c.lastUsed = time.Now()
	c.mu.Unlock()

	if ver == 0 {
		err = c.notify("textDocument/didOpen", map[string]any{
			"textDocument": map[string]any{
				"uri":        uri,
				"languageId": strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), "."),
				"version":    1,
				"text":       string(raw),
			},
		})
	} else {
		err = c.notify("textDocument/didChange", map[string]any{
			"textDocument":   map[string]any{"uri": uri, "version": ver + 1},
			"contentChanges": []map[string]any{{"text": string(raw)}},
		})
	}
	return uri, err
}

func flattenSymbols(raw any, prefix string, out *[]Symbol) {
	arr, _ := raw.([]any)
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		detail, _ := m["detail"].(string)
		kind, _ := m["kind"].(float64)
		line := 0
		if r, ok := m["range"].(map[string]any); ok {
			if st, ok := r["start"].(map[string]any); ok {
				if l, ok := st["line"].(float64); ok {
					line = int(l) + 1
				}
			}
		} else if loc, ok := m["location"].(map[string]any); ok {
			if r, ok := loc["range"].(map[string]any); ok {
				if st, ok := r["start"].(map[string]any); ok {
					if l, ok := st["line"].(float64); ok {
						line = int(l) + 1
					}
				}
			}
		}
		fullName := name
		if prefix != "" {
			fullName = prefix + "." + name
		}
		*out = append(*out, Symbol{Name: fullName, Kind: int(kind), Line: line, Detail: detail})
		if ch, ok := m["children"].([]any); ok && len(ch) > 0 {
			flattenSymbols(ch, fullName, out)
		}
	}
}

// DocumentSymbols returns parsed symbols (flat or nested DocumentSymbol/SymbolInformation).
func (c *Client) DocumentSymbols(filePath string) ([]Symbol, error) {
	uri, err := c.ensureOpen(filePath)
	if err != nil {
		return nil, err
	}
	res, err := c.call("textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	}, 5*time.Second)
	if err != nil {
		return nil, err
	}
	var out []Symbol
	flattenSymbols(res, "", &out)
	return out, nil
}

// Hover returns rendered hover documentation text at 1-based line/col.
func (c *Client) Hover(filePath string, line, col int) (string, error) {
	uri, err := c.ensureOpen(filePath)
	if err != nil {
		return "", err
	}
	res, err := c.call("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": maxZero(line - 1), "character": maxZero(col - 1)},
	}, 5*time.Second)
	if err != nil || res == nil {
		return "", err
	}
	m, ok := res.(map[string]any)
	if !ok {
		return "", nil
	}
	contents := m["contents"]
	switch v := contents.(type) {
	case string:
		return v, nil
	case map[string]any:
		if val, ok := v["value"].(string); ok {
			return val, nil
		}
	case []any:
		var parts []string
		for _, it := range v {
			if s, ok := it.(string); ok {
				parts = append(parts, s)
			} else if cm, ok := it.(map[string]any); ok {
				if val, ok := cm["value"].(string); ok {
					parts = append(parts, val)
				}
			}
		}
		return strings.Join(parts, "\n\n"), nil
	}
	return "", nil
}

func parseLocations(res any) []Location {
	if res == nil {
		return nil
	}
	var rawList []any
	switch v := res.(type) {
	case map[string]any:
		rawList = []any{v}
	case []any:
		rawList = v
	default:
		return nil
	}
	var out []Location
	for _, it := range rawList {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		u, _ := m["uri"].(string)
		if u == "" {
			u, _ = m["targetUri"].(string)
		}
		r, _ := m["range"].(map[string]any)
		if r == nil {
			r, _ = m["targetSelectionRange"].(map[string]any)
		}
		line, col := 0, 0
		if st, ok := r["start"].(map[string]any); ok {
			if l, ok := st["line"].(float64); ok {
				line = int(l) + 1
			}
			if ch, ok := st["character"].(float64); ok {
				col = int(ch) + 1
			}
		}
		if u != "" {
			out = append(out, Location{File: uriToPath(u), Line: line, Col: col})
		}
	}
	return out
}

// Definition returns symbol definition locations at 1-based line/col.
func (c *Client) Definition(filePath string, line, col int) ([]Location, error) {
	uri, err := c.ensureOpen(filePath)
	if err != nil {
		return nil, err
	}
	res, err := c.call("textDocument/definition", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": maxZero(line - 1), "character": maxZero(col - 1)},
	}, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return parseLocations(res), nil
}

// References returns symbol reference locations at 1-based line/col.
func (c *Client) References(filePath string, line, col int) ([]Location, error) {
	uri, err := c.ensureOpen(filePath)
	if err != nil {
		return nil, err
	}
	res, err := c.call("textDocument/references", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": maxZero(line - 1), "character": maxZero(col - 1)},
		"context":      map[string]any{"includeDeclaration": true},
	}, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return parseLocations(res), nil
}

// Completion returns completion candidates at 1-based line/col.
func (c *Client) Completion(filePath string, line, col int) ([]CompletionItem, error) {
	uri, err := c.ensureOpen(filePath)
	if err != nil {
		return nil, err
	}
	res, err := c.call("textDocument/completion", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": maxZero(line - 1), "character": maxZero(col - 1)},
	}, 5*time.Second)
	if err != nil || res == nil {
		return nil, err
	}
	var rawList []any
	switch v := res.(type) {
	case []any:
		rawList = v
	case map[string]any:
		rawList, _ = v["items"].([]any)
	}
	out := make([]CompletionItem, 0, len(rawList))
	for _, it := range rawList {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		lbl, _ := m["label"].(string)
		det, _ := m["detail"].(string)
		kind, _ := m["kind"].(float64)
		if lbl != "" {
			out = append(out, CompletionItem{Label: lbl, Kind: int(kind), Detail: det})
		}
	}
	return out, nil
}

func maxZero(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

// Close shuts down the LSP child process cleanly.
func (c *Client) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	_ = c.notify("shutdown", nil)
	_ = c.notify("exit", nil)
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	_ = c.stdin.Close()
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}
