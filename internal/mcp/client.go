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
)

// ServerStatus describes an MCP server's status.
type ServerStatus struct {
	Status string `json:"status"` // "connected", "disabled", "failed", "needs_auth"
	Error  string `json:"error,omitempty"`
}

// ServerEntry matches OpenCode's /api/mcp item.
type ServerEntry struct {
	Name   string       `json:"name"`
	Type   string       `json:"type"` // "local" or "remote"
	Status ServerStatus `json:"status"`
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
	targetFile := filepath.Join(targetDir, "opencode.json")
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

// ProbeServer tests a configured MCP server via JSON-RPC `initialize`.
func ProbeServer(ctx context.Context, cfgEntry map[string]any) ServerStatus {
	if enabled, ok := cfgEntry["enabled"].(bool); ok && !enabled {
		return ServerStatus{Status: "disabled"}
	}
	if u, ok := cfgEntry["url"].(string); ok && u != "" {
		reqBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"opencode","version":"2.6.4"}}}`
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(reqBody))
		if err != nil {
			return ServerStatus{Status: "failed", Error: err.Error()}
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
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return ServerStatus{Status: "failed", Error: err.Error()}
		}
		defer resp.Body.Close()
		if resp.StatusCode == 401 {
			return ServerStatus{Status: "needs_auth"}
		}
		if resp.StatusCode >= 400 {
			return ServerStatus{Status: "failed", Error: fmt.Sprintf("HTTP %d", resp.StatusCode)}
		}
		return ServerStatus{Status: "connected"}
	}
	if cmdList, ok := cfgEntry["command"].([]any); ok && len(cmdList) > 0 {
		args := make([]string, 0, len(cmdList))
		for _, a := range cmdList {
			if s, ok := a.(string); ok {
				args = append(args, s)
			}
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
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
			return ServerStatus{Status: "failed", Error: err.Error()}
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return ServerStatus{Status: "failed", Error: err.Error()}
		}
		if err := cmd.Start(); err != nil {
			return ServerStatus{Status: "failed", Error: err.Error()}
		}
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		_, _ = io.WriteString(stdin, "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2024-11-05\",\"capabilities\":{},\"clientInfo\":{\"name\":\"opencode\",\"version\":\"2.6.4\"}}}\n")
		reader := bufio.NewReader(stdout)
		line, err := reader.ReadBytes('\n')
		if err != nil || !bytes.Contains(line, []byte(`"result"`)) {
			msg := "failed to initialize"
			if err != nil {
				msg = err.Error()
			}
			return ServerStatus{Status: "failed", Error: msg}
		}
		return ServerStatus{Status: "connected"}
	}
	return ServerStatus{Status: "failed", Error: "invalid MCP server configuration"}
}
