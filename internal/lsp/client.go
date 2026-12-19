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
	"time"
)

// Symbol describes a document symbol returned by a live LSP server.
type Symbol struct {
	Name string `json:"name"`
	Kind int    `json:"kind"`
	Line int    `json:"line,omitempty"`
}

// Client speaks framed Content-Length JSON-RPC 2.0 to an LSP binary over stdio.
type Client struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	nextID int
}

// StartClient launches the LSP binary matching filePath's extension, if installed.
func StartClient(ctx context.Context, rootDir, filePath string) (*Client, error) {
	ext := strings.ToLower(filepath.Ext(filePath))
	var spec *ServerStatus
	for _, s := range ProbeServers() {
		if !s.Installed {
			continue
		}
		for _, e := range s.Extensions {
			if e == ext {
				cp := s
				spec = &cp
				break
			}
		}
		if spec != nil {
			break
		}
	}
	if spec == nil {
		return nil, fmt.Errorf("no installed LSP server for extension %q", ext)
	}
	cmd := exec.CommandContext(ctx, spec.Path, spec.Args...)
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
	c := &Client{cmd: cmd, stdin: stdin, stdout: bufio.NewReader(stdout), nextID: 1}
	rootURI := fileURI(rootDir)
	if _, err := c.call("initialize", map[string]any{
		"processId":    os.Getpid(),
		"rootUri":      rootURI,
		"capabilities": map[string]any{},
	}, 5*time.Second); err != nil {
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
	u := url.URL{Scheme: "file", Path: abs}
	return u.String()
}

func (c *Client) sendFrame(payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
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

func (c *Client) notify(method string, params any) error {
	return c.sendFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *Client) call(method string, params any, timeout time.Duration) (any, error) {
	id := c.nextID
	c.nextID++
	if err := c.sendFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		msg, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		if rid, ok := msg["id"].(float64); ok && int(rid) == id {
			if em, hasErr := msg["error"].(map[string]any); hasErr {
				return nil, fmt.Errorf("LSP error: %v", em["message"])
			}
			return msg["result"], nil
		}
	}
	return nil, fmt.Errorf("LSP %s timed out", method)
}

// DocumentSymbols opens filePath over stdio LSP and returns its parsed symbol list.
func (c *Client) DocumentSymbols(filePath string) ([]Symbol, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	uri := fileURI(filePath)
	_ = c.notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":        uri,
			"languageId": strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), "."),
			"version":    1,
			"text":       string(raw),
		},
	})
	res, err := c.call("textDocument/documentSymbol", map[string]any{
		"textDocument": map[string]any{"uri": uri},
	}, 5*time.Second)
	if err != nil {
		return nil, err
	}
	arr, _ := res.([]any)
	out := make([]Symbol, 0, len(arr))
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		kind, _ := m["kind"].(float64)
		line := 0
		if r, ok := m["range"].(map[string]any); ok {
			if st, ok := r["start"].(map[string]any); ok {
				if l, ok := st["line"].(float64); ok {
					line = int(l) + 1
				}
			}
		}
		out = append(out, Symbol{Name: name, Kind: int(kind), Line: line})
	}
	return out, nil
}

// Close shuts down the LSP child process cleanly.
func (c *Client) Close() {
	if c == nil {
		return
	}
	_ = c.notify("shutdown", nil)
	_ = c.notify("exit", nil)
	_ = c.stdin.Close()
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}
