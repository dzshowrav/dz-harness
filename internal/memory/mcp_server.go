package memory

import (
	"bufio"
	"context"
	"encoding/json"
	"io"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/version"
)

// ServeMCPStdio exposes the built-in SQLite agentmemory engine as a standard MCP stdio server
// (`dz-harness mcp serve-memory`) so any MCP-compatible client can use it with zero installs.
func ServeMCPStdio(ctx context.Context, store *db.Store, projectID string, r io.Reader, w io.Writer) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	enc := json.NewEncoder(w)

	reply := func(id any, result any, errObj map[string]any) {
		msg := map[string]any{"jsonrpc": "2.0", "id": id}
		if errObj != nil {
			msg["error"] = errObj
		} else {
			msg["result"] = result
		}
		_ = enc.Encode(msg)
	}

	for sc.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var req struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			reply(nil, nil, map[string]any{"code": -32700, "message": "Parse error"})
			continue
		}
		switch req.Method {
		case "initialize":
			reply(req.ID, map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    "dz-harness-agentmemory",
					"version": version.Version,
				},
			}, nil)
		case "notifications/initialized":
			// No response for notifications.
		case "tools/list":
			specs := Specs()
			out := make([]map[string]any, 0, len(specs))
			for _, sp := range specs {
				out = append(out, map[string]any{
					"name":        sp.Name,
					"description": sp.Description,
					"inputSchema": sp.Parameters,
				})
			}
			reply(req.ID, map[string]any{"tools": out}, nil)
		case "tools/call":
			name, _ := req.Params["name"].(string)
			args, _ := req.Params["arguments"].(map[string]any)
			resText, _, err := Execute(store, projectID, name, args)
			if err != nil {
				reply(req.ID, map[string]any{
					"isError": true,
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
				}, nil)
				continue
			}
			reply(req.ID, map[string]any{
				"content": []map[string]any{{"type": "text", "text": resText}},
			}, nil)
		default:
			if req.ID != nil {
				reply(req.ID, nil, map[string]any{"code": -32601, "message": "Method not found: " + req.Method})
			}
		}
	}
	return sc.Err()
}
