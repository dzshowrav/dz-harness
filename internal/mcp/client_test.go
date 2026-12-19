package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPToolsCallAndResourcesHTTP(t *testing.T) {
	var seenClientName string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			if ci, ok := req.Params["clientInfo"].(map[string]any); ok {
				seenClientName, _ = ci["name"].(string)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
				"tools": []map[string]any{{"name": "greet", "description": "Say hi", "inputSchema": map[string]any{"type": "object"}}},
			}})
		case "tools/call":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "hello from mcp"}},
			}})
		case "resources/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
				"resources": []map[string]any{{"uri": "file:///demo.txt", "name": "demo.txt"}},
			}})
		}
	}))
	defer srv.Close()

	entry := map[string]any{"type": "remote", "url": srv.URL, "enabled": true}
	st := ProbeServer(context.Background(), entry)
	if st.Status != "connected" || seenClientName != "dz-harness" {
		t.Fatalf("expected connected with dz-harness clientInfo; got status=%+v client=%q", st, seenClientName)
	}
	tools, err := ListTools(context.Background(), "demo", entry)
	if err != nil || len(tools) != 1 || tools[0].Name != "greet" {
		t.Fatalf("unexpected tools: %+v err=%v", tools, err)
	}
	out, err := CallTool(context.Background(), entry, "greet", map[string]any{"name": "world"})
	if err != nil || !strings.Contains(out, "hello from mcp") {
		t.Fatalf("unexpected call result: out=%q err=%v", out, err)
	}
	res, err := ListResources(context.Background(), "demo", entry)
	if err != nil || len(res) != 1 || res[0].URI != "file:///demo.txt" {
		t.Fatalf("unexpected resources: %+v err=%v", res, err)
	}
}
