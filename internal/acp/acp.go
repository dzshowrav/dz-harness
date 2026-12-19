package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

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

// Serve runs the Agent Client Protocol ndjson server over stdin/stdout with live SSE streaming updates.
func Serve(ctx context.Context, ep server.Endpoint) error {
	return ServeRW(ctx, ep, os.Stdin, os.Stdout)
}

// ServeRW runs the ACP JSON-RPC 2.0 server over arbitrary reader/writer streams.
func ServeRW(ctx context.Context, ep server.Endpoint, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 10*1024*1024)
	enc := json.NewEncoder(out)
	var encMu sync.Mutex

	writeJSON := func(obj any) {
		encMu.Lock()
		_ = enc.Encode(obj)
		encMu.Unlock()
	}
	reply := func(id any, result any, errObj map[string]any) {
		msg := map[string]any{"jsonrpc": "2.0", "id": id}
		if errObj != nil {
			msg["error"] = errObj
		} else {
			msg["result"] = result
		}
		writeJSON(msg)
	}
	notify := func(method string, params map[string]any) {
		writeJSON(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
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
					"name":    "dz-harness",
					"title":   version.Brand,
					"version": version.Version,
				},
				"agentCapabilities": map[string]any{
					"loadSession": true,
					"sessionCapabilities": map[string]any{
						"list":   map[string]any{},
						"fork":   map[string]any{},
						"resume": map[string]any{},
						"delete": map[string]any{},
					},
				},
			}, nil)
		case "authenticate":
			reply(req.ID, map[string]any{"authenticated": true}, nil)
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
		case "session/load", "session/resume":
			sid, _ := req.Params["sessionId"].(string)
			if sid == "" {
				reply(req.ID, nil, map[string]any{"code": -32602, "message": "sessionId required"})
				continue
			}
			resp, err := ep.Do(http.MethodGet, "/api/session/"+url.PathEscape(sid), nil, nil)
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			if resp.StatusCode != http.StatusOK {
				_ = resp.Body.Close()
				reply(req.ID, nil, map[string]any{"code": -32004, "message": fmt.Sprintf("session not found (%d)", resp.StatusCode)})
				continue
			}
			var ses db.SessionInfo
			_ = json.NewDecoder(resp.Body).Decode(&ses)
			_ = resp.Body.Close()
			reply(req.ID, map[string]any{"sessionId": ses.ID, "title": ses.Title, "agent": ses.Agent, "cwd": ses.Location.Directory}, nil)
		case "session/list":
			path := "/api/session"
			if cwd, _ := req.Params["cwd"].(string); cwd != "" {
				path += "?directory=" + url.QueryEscape(cwd)
			}
			resp, err := ep.Do(http.MethodGet, path, nil, nil)
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			var list []db.SessionInfo
			_ = json.NewDecoder(resp.Body).Decode(&list)
			_ = resp.Body.Close()
			items := make([]map[string]any, 0, len(list))
			for _, s := range list {
				items = append(items, map[string]any{
					"sessionId": s.ID,
					"title":     s.Title,
					"cwd":       s.Location.Directory,
				})
			}
			reply(req.ID, map[string]any{"sessions": items}, nil)
		case "session/fork":
			sid, _ := req.Params["sessionId"].(string)
			resp, err := ep.PostJSON("/api/session/"+url.PathEscape(sid)+"/fork", map[string]any{})
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			var ses db.SessionInfo
			_ = json.NewDecoder(resp.Body).Decode(&ses)
			_ = resp.Body.Close()
			reply(req.ID, map[string]any{"sessionId": ses.ID, "title": ses.Title}, nil)
		case "session/delete", "session/close":
			sid, _ := req.Params["sessionId"].(string)
			if sid == "" {
				reply(req.ID, nil, map[string]any{"code": -32602, "message": "sessionId required"})
				continue
			}
			resp, err := ep.Do(http.MethodDelete, "/api/session/"+url.PathEscape(sid), nil, nil)
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			_ = resp.Body.Close()
			reply(req.ID, map[string]any{}, nil)
		case "session/set_mode":
			sid, _ := req.Params["sessionId"].(string)
			modeID, _ := req.Params["modeId"].(string)
			if sid == "" || modeID == "" {
				reply(req.ID, nil, map[string]any{"code": -32602, "message": "sessionId and modeId required"})
				continue
			}
			b, _ := json.Marshal(map[string]any{"agent": modeID})
			resp, err := ep.Do(http.MethodPatch, "/api/session/"+url.PathEscape(sid), bytes.NewReader(b), http.Header{"Content-Type": {"application/json"}})
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			_ = resp.Body.Close()
			reply(req.ID, map[string]any{}, nil)
		case "session/set_config_option":
			sid, _ := req.Params["sessionId"].(string)
			cfgID, _ := req.Params["configId"].(string)
			val, _ := req.Params["value"].(string)
			if sid == "" || cfgID == "" {
				reply(req.ID, nil, map[string]any{"code": -32602, "message": "sessionId and configId required"})
				continue
			}
			var patchBody map[string]any
			switch cfgID {
			case "model":
				if parts := strings.SplitN(val, "/", 2); len(parts) == 2 {
					patchBody = map[string]any{"model": map[string]any{"providerID": parts[0], "id": parts[1]}}
				}
			case "thought_level", "variant":
				patchBody = map[string]any{"model": map[string]any{"variant": val}}
			case "mode", "agent":
				patchBody = map[string]any{"agent": val}
			}
			if patchBody != nil {
				b, _ := json.Marshal(patchBody)
				resp, err := ep.Do(http.MethodPatch, "/api/session/"+url.PathEscape(sid), bytes.NewReader(b), http.Header{"Content-Type": {"application/json"}})
				if err == nil {
					_ = resp.Body.Close()
				}
			}
			reply(req.ID, map[string]any{"configOptions": []map[string]any{}}, nil)
		case "session/prompt", "_session/steering":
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
			if text == "" {
				text, _ = req.Params["text"].(string)
			}
			stopReason, err := streamPromptUntilDone(ctx, ep, sid, text, func(upd map[string]any) {
				notify("session/update", map[string]any{"sessionId": sid, "update": upd})
			})
			if err != nil {
				reply(req.ID, nil, map[string]any{"code": -32000, "message": err.Error()})
				continue
			}
			reply(req.ID, map[string]any{"stopReason": stopReason}, nil)
		case "session/cancel":
			sid, _ := req.Params["sessionId"].(string)
			resp, err := ep.Do(http.MethodPost, "/api/session/"+url.PathEscape(sid)+"/interrupt", nil, nil)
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

func streamPromptUntilDone(ctx context.Context, ep server.Endpoint, sid, text string, onUpdate func(map[string]any)) (string, error) {
	sctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	// Subscribe to /api/event BEFORE triggering prompt so zero deltas are missed.
	evReq, err := http.NewRequestWithContext(sctx, http.MethodGet, strings.TrimRight(ep.URL, "/")+"/api/event", nil)
	if err != nil {
		return "", err
	}
	if ep.Password != "" {
		evReq.Header = ep.Headers()
	}
	httpCli := &http.Client{Timeout: 0}
	evResp, evErr := httpCli.Do(evReq)

	pResp, err := ep.PostJSON("/api/session/"+url.PathEscape(sid)+"/prompt", map[string]any{"text": text})
	if err != nil {
		if evResp != nil {
			_ = evResp.Body.Close()
		}
		return "", err
	}
	_, _ = io.ReadAll(pResp.Body)
	_ = pResp.Body.Close()

	if evErr != nil || evResp == nil || evResp.StatusCode != http.StatusOK {
		if evResp != nil {
			_ = evResp.Body.Close()
		}
		return "end_turn", nil
	}
	defer evResp.Body.Close()

	sc := bufio.NewScanner(evResp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		ln := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(ln, "data:") {
			continue
		}
		var evt server.Event
		if json.Unmarshal([]byte(strings.TrimSpace(ln[len("data:"):])), &evt) != nil {
			continue
		}
		if esid, _ := evt.Data["sessionID"].(string); esid != "" && esid != sid {
			continue
		}
		switch evt.Type {
		case "session.reasoning.delta":
			if d, _ := evt.Data["delta"].(string); d != "" {
				onUpdate(map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": d}})
			}
		case "session.text.delta":
			if d, _ := evt.Data["delta"].(string); d != "" {
				onUpdate(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": d}})
			}
		case "session.tool.called":
			onUpdate(map[string]any{"sessionUpdate": "tool_call", "toolCallId": evt.Data["id"], "title": evt.Data["name"], "status": "in_progress"})
		case "session.tool.success":
			onUpdate(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": evt.Data["id"], "status": "completed"})
		case "session.tool.failed":
			onUpdate(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": evt.Data["id"], "status": "failed"})
		case "session.execution.succeeded":
			return "end_turn", nil
		case "session.execution.cancelled":
			return "cancelled", nil
		case "session.execution.failed":
			return "refusal", nil
		}
	}
	return "end_turn", nil
}
