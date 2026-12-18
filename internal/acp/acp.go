package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/server"
	"github.com/dzshowrav/dz-harness/internal/version"
)

type rpcRequest struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id,omitempty"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params,omitempty"`
}

// Serve runs the Agent Client Protocol ndjson server over stdin/stdout.
func Serve(ctx context.Context, ep server.Endpoint) error {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	enc := json.NewEncoder(os.Stdout)

	reply := func(id any, result any, errObj map[string]any) {
		msg := map[string]any{"jsonrpc": "2.0", "id": id}
		if errObj != nil {
			msg["error"] = errObj
		} else {
			msg["result"] = result
		}
		_ = enc.Encode(msg)
	}

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			reply(nil, nil, map[string]any{"code": -32700, "message": "Parse error"})
			continue
		}
		switch req.Method {
		case "initialize":
			reply(req.ID, map[string]any{
				"protocolVersion": 1,
				"agentInfo": map[string]any{
					"name":    "opencode",
					"title":   version.Brand + " (OpenCode)",
					"version": version.Version,
				},
				"agentCapabilities": map[string]any{
					"loadSession": true,
				},
			}, nil)
		case "session/new":
			dir, _ := req.Params["cwd"].(string)
			if dir == "" {
				dir, _ = os.Getwd()
			}
			resp, err := ep.PostJSON("/api/session", map[string]any{"location": db.LocationRef{Directory: dir}})
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			var ses db.SessionInfo
			_ = json.NewDecoder(resp.Body).Decode(&ses)
			_ = resp.Body.Close()
			reply(req.ID, map[string]any{"sessionId": ses.ID}, nil)
		case "session/prompt":
			sid, _ := req.Params["sessionId"].(string)
			var text string
			if promptArr, ok := req.Params["prompt"].([]any); ok {
				for _, item := range promptArr {
					if m, ok := item.(map[string]any); ok {
						if t, ok := m["text"].(string); ok {
							text += t
						}
					}
				}
			}
			resp, err := ep.PostJSON("/api/session/"+sid+"/prompt", map[string]any{"text": text})
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			var res any
			_ = json.Unmarshal(b, &res)
			reply(req.ID, map[string]any{"stopReason": "end_turn", "prompt": res}, nil)
		case "session/cancel":
			sid, _ := req.Params["sessionId"].(string)
			resp, err := ep.Do(http.MethodPost, "/api/session/"+sid+"/interrupt", nil, nil)
			if err == nil {
				_ = resp.Body.Close()
			}
			reply(req.ID, map[string]any{"ok": true}, nil)
		default:
			if req.ID != nil {
				reply(req.ID, nil, map[string]any{"code": -32601, "message": fmt.Sprintf("Method not found: %s", req.Method)})
			}
		}
	}
	return scanner.Err()
}
