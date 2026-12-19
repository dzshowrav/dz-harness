package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/config"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// ServerStatus describes an MCP server's status.
type ServerStatus struct {
	Status string `json:"status"` // "connected", "disabled", "failed", "needs_auth"
	Error  string `json:"error,omitempty"`
}

// ServerEntry matches the /api/mcp item schema.
type ServerEntry struct {
	Name   string       `json:"name"`
	Type   string       `json:"type"` // "local" or "remote"
	Status ServerStatus `json:"status"`
}

// ToolInfo represents a tool exposed by a connected MCP server.
type ToolInfo struct {
	Server      string         `json:"server"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

// ResourceInfo represents a resource exposed by a connected MCP server.
type ResourceInfo struct {
	Server      string `json:"server"`
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

// ListFromConfig returns configured MCP servers from merged config.
func ListFromConfig(cfg map[string]any) []ServerEntry {
	mcpMap, ok := cfg["mcp"].(map[string]any)
	if !ok {
		return []ServerEntry{}
	}
	out := make([]ServerEntry, 0, len(mcpMap))
	for name, raw := range mcpMap {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := m["type"].(string)
		if typ == "" {
			if _, hasURL := m["url"]; hasURL {
				typ = "remote"
			} else {
				typ = "local"
			}
		}
		enabled := true
		if e, ok := m["enabled"].(bool); ok {
			enabled = e
		}
		st := ServerStatus{Status: "connected"}
		if !enabled {
			st.Status = "disabled"
		}
		out = append(out, ServerEntry{Name: name, Type: typ, Status: st})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// AddToConfig writes an MCP server entry into global or project opencode.json.
func AddToConfig(g paths.Global, directory, name string, entry map[string]any, global bool) (string, error) {
	targetDir := directory
	if global {
		targetDir = g.Config
	}
	targetFile := filepath.Join(targetDir, "dz-harness.json")
	for _, cand := range config.ConfigNames {
		p := filepath.Join(targetDir, cand)
		if _, err := os.Stat(p); err == nil {
			targetFile = p
			break
		}
	}

	root := map[string]any{}
	if data, err := os.ReadFile(targetFile); err == nil {
		_ = config.ParseJSONC(data, &root)
	}
	mcpObj, _ := root["mcp"].(map[string]any)
	if mcpObj == nil {
		mcpObj = map[string]any{}
	}
	mcpObj[name] = entry
	root["mcp"] = mcpObj

	if err := os.MkdirAll(filepath.Dir(targetFile), 0o755); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	b = append(b, '\n')
	if err := os.WriteFile(targetFile, b, 0o644); err != nil {
		return "", err
	}
	return targetFile, nil
}

func initializeParams() map[string]any {
	return map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo": map[string]any{
			"name":    "dz-harness",
			"version": version.Version,
		},
	}
}

func parseJSONRPCBody(raw []byte) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("empty MCP response")
	}
	// Handle SSE-wrapped JSON-RPC (`data: {...}`)
	if bytes.Contains(trimmed, []byte("data:")) {
		for _, ln := range bytes.Split(trimmed, []byte("\n")) {
			ln = bytes.TrimSpace(ln)
			if bytes.HasPrefix(ln, []byte("data:")) {
				payload := bytes.TrimSpace(ln[len("data:"):])
				var msg map[string]any
				if json.Unmarshal(payload, &msg) == nil && (msg["result"] != nil || msg["error"] != nil) {
					return msg, nil
				}
			}
		}
	}
	var msg map[string]any
	if err := json.Unmarshal(trimmed, &msg); err != nil {
		return nil, err
	}
	return msg, nil
}

func callHTTP(ctx context.Context, cfgEntry map[string]any, method string, params map[string]any) (map[string]any, int, error) {
	u, _ := cfgEntry["url"].(string)
	if u == "" {
		return nil, 0, fmt.Errorf("missing MCP url")
	}
	payload, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if hdrs, ok := cfgEntry["headers"].(map[string]any); ok {
		for k, v := range hdrs {
			if vs, ok := v.(string); ok {
				req.Header.Set(k, vs)
			}
		}
	}
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	msg, err := parseJSONRPCBody(raw)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if em, ok := msg["error"].(map[string]any); ok {
		return nil, resp.StatusCode, fmt.Errorf("MCP error: %v", em["message"])
	}
	return msg, resp.StatusCode, nil
}

func callStdio(ctx context.Context, cfgEntry map[string]any, method string, params map[string]any) (map[string]any, error) {
	cmdList, ok := cfgEntry["command"].([]any)
	if !ok || len(cmdList) == 0 {
		return nil, fmt.Errorf("invalid MCP server configuration")
	}
	args := make([]string, 0, len(cmdList))
	for _, a := range cmdList {
		if s, ok := a.(string); ok {
			args = append(args, s)
		}
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("empty MCP command")
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, args[0], args[1:]...)
	if envMap, ok := cfgEntry["environment"].(map[string]any); ok {
		cmd.Env = os.Environ()
		for k, v := range envMap {
			if vs, ok := v.(string); ok {
				cmd.Env = append(cmd.Env, k+"="+vs)
			}
		}
	}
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
	defer func() { _ = stdin.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	writeReq := func(id any, m string, p any) error {
		obj := map[string]any{"jsonrpc": "2.0", "method": m, "params": p}
		if id != nil {
			obj["id"] = id
		}
		b, err := json.Marshal(obj)
		if err != nil {
			return err
		}
		_, err = stdin.Write(append(b, '\n'))
		return err
	}
	reader := bufio.NewReader(stdout)
	readResp := func(wantID int) (map[string]any, error) {
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return nil, err
			}
			line = bytes.TrimSpace(line)
			if len(line) == 0 {
				continue
			}
			var msg map[string]any
			if json.Unmarshal(line, &msg) != nil {
				continue
			}
			if idf, ok := msg["id"].(float64); ok && int(idf) == wantID {
				if em, ok := msg["error"].(map[string]any); ok {
					return nil, fmt.Errorf("MCP error: %v", em["message"])
				}
				return msg, nil
			}
		}
	}
	if err := writeReq(1, "initialize", initializeParams()); err != nil {
		return nil, err
	}
	initResp, err := readResp(1)
	if err != nil {
		return nil, err
	}
	if method == "initialize" {
		return initResp, nil
	}
	_ = writeReq(nil, "notifications/initialized", map[string]any{})
	if err := writeReq(2, method, params); err != nil {
		return nil, err
	}
	return readResp(2)
}

func callServer(ctx context.Context, cfgEntry map[string]any, method string, params map[string]any) (map[string]any, error) {
	if enabled, ok := cfgEntry["enabled"].(bool); ok && !enabled {
		return nil, fmt.Errorf("MCP server disabled")
	}
	if u, ok := cfgEntry["url"].(string); ok && u != "" {
		msg, _, err := callHTTP(ctx, cfgEntry, method, params)
		return msg, err
	}
	return callStdio(ctx, cfgEntry, method, params)
}

// ProbeServer tests a configured MCP server via JSON-RPC `initialize`.
func ProbeServer(ctx context.Context, cfgEntry map[string]any) ServerStatus {
	if enabled, ok := cfgEntry["enabled"].(bool); ok && !enabled {
		return ServerStatus{Status: "disabled"}
	}
	if u, ok := cfgEntry["url"].(string); ok && u != "" {
		_, code, err := callHTTP(ctx, cfgEntry, "initialize", initializeParams())
		if code == 401 {
			return ServerStatus{Status: "needs_auth"}
		}
		if err != nil {
			return ServerStatus{Status: "failed", Error: err.Error()}
		}
		return ServerStatus{Status: "connected"}
	}
	if _, err := callStdio(ctx, cfgEntry, "initialize", initializeParams()); err != nil {
		return ServerStatus{Status: "failed", Error: err.Error()}
	}
	return ServerStatus{Status: "connected"}
}

// ListTools queries `tools/list` on a configured MCP server.
func ListTools(ctx context.Context, serverName string, cfgEntry map[string]any) ([]ToolInfo, error) {
	msg, err := callServer(ctx, cfgEntry, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	res, _ := msg["result"].(map[string]any)
	rawTools, _ := res["tools"].([]any)
	out := make([]ToolInfo, 0, len(rawTools))
	for _, it := range rawTools {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		desc, _ := m["description"].(string)
		schema, _ := m["inputSchema"].(map[string]any)
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, ToolInfo{Server: serverName, Name: name, Description: desc, InputSchema: schema})
	}
	return out, nil
}

// CallTool invokes `tools/call` on a configured MCP server and returns flattened text output.
func CallTool(ctx context.Context, cfgEntry map[string]any, toolName string, args map[string]any) (string, error) {
	if args == nil {
		args = map[string]any{}
	}
	msg, err := callServer(ctx, cfgEntry, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": args,
	})
	if err != nil {
		return "", err
	}
	res, _ := msg["result"].(map[string]any)
	if isErr, _ := res["isError"].(bool); isErr {
		return "", fmt.Errorf("MCP tool error: %v", res["content"])
	}
	if blocks, ok := res["content"].([]any); ok {
		var parts []string
		for _, b := range blocks {
			if bm, ok := b.(map[string]any); ok {
				if txt, ok := bm["text"].(string); ok {
					parts = append(parts, txt)
				} else {
					jb, _ := json.Marshal(bm)
					parts = append(parts, string(jb))
				}
			}
		}
		return strings.Join(parts, "\n"), nil
	}
	jb, _ := json.Marshal(res)
	return string(jb), nil
}

// ListResources queries `resources/list` on a configured MCP server.
func ListResources(ctx context.Context, serverName string, cfgEntry map[string]any) ([]ResourceInfo, error) {
	msg, err := callServer(ctx, cfgEntry, "resources/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	res, _ := msg["result"].(map[string]any)
	rawRes, _ := res["resources"].([]any)
	out := make([]ResourceInfo, 0, len(rawRes))
	for _, it := range rawRes {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		uri, _ := m["uri"].(string)
		name, _ := m["name"].(string)
		desc, _ := m["description"].(string)
		mime, _ := m["mimeType"].(string)
		out = append(out, ResourceInfo{Server: serverName, URI: uri, Name: name, Description: desc, MimeType: mime})
	}
	return out, nil
}

// ReadResource reads a specific MCP resource URI via `resources/read`.
func ReadResource(ctx context.Context, cfgEntry map[string]any, uri string) (string, error) {
	msg, err := callServer(ctx, cfgEntry, "resources/read", map[string]any{"uri": uri})
	if err != nil {
		return "", err
	}
	res, _ := msg["result"].(map[string]any)
	contents, _ := res["contents"].([]any)
	if len(contents) == 0 {
		jb, _ := json.Marshal(res)
		return string(jb), nil
	}
	var out []string
	for _, c := range contents {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		if t, ok := m["text"].(string); ok && t != "" {
			out = append(out, t)
			continue
		}
		if blob, ok := m["blob"].(string); ok && blob != "" {
			mime, _ := m["mimeType"].(string)
			out = append(out, fmt.Sprintf("[binary resource %s, %d base64 chars]", mime, len(blob)))
		}
	}
	if len(out) > 0 {
		return strings.Join(out, "\n"), nil
	}
	jb, _ := json.Marshal(res)
	return string(jb), nil
}
