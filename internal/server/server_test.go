package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/tools"
)

func testGlobals(t *testing.T, root string) paths.Global {
	t.Helper()
	t.Setenv("DZ_HARNESS_TEST_HOME", root)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	g, err := paths.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestOpenAPIAndExtendedEndpoints(t *testing.T) {
	tmp := t.TempDir()
	g := testGlobals(t, tmp)
	store, err := db.Open(g.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	work := filepath.Join(tmp, "repo")
	_ = os.MkdirAll(work, 0o755)
	_ = exec.Command("git", "init", work).Run()
	_ = os.WriteFile(filepath.Join(work, "README.md"), []byte("hello dz harness\n"), 0o644)

	srv, err := Start(Options{
		Global:   g,
		Store:    store,
		Port:     0,
		Password: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	doReq := func(method, path string, body any) (*http.Response, []byte) {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.SetBasicAuth("opencode", "test")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		_ = resp.Body.Close()
		return resp, buf.Bytes()
	}

	// 1. OpenAPI should advertise all 175 paths
	resp, raw := doReq(http.MethodGet, "/openapi.json", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("/openapi.json status %d", resp.StatusCode)
	}
	var spec struct {
		Paths map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if len(spec.Paths) < 175 {
		t.Fatalf("expected >= 175 OpenAPI paths, got %d", len(spec.Paths))
	}

	// 2. Offline Web UI must contain no external CDN links
	resp, raw = doReq(http.MethodGet, "/", nil)
	html := string(raw)
	if resp.StatusCode != 200 || !strings.Contains(html, "DZ HARNESS") || !strings.Contains(html, "/logo.svg") || strings.Contains(html, "OpenCode") {
		t.Fatalf("unexpected Web UI response: %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodGet, "/logo.svg", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "<svg") {
		t.Fatalf("expected /logo.svg to serve brand SVG, got %d", resp.StatusCode)
	}
	for _, cdn := range []string{"cdnjs", "jsdelivr", "unpkg", "fonts.googleapis.com", "cdn.tailwindcss.com"} {
		if strings.Contains(html, cdn) {
			t.Fatalf("Web UI must be 100%% offline, found %s", cdn)
		}
	}

	// 3. Project, VCS, FS find/read, Blobs, Secrets, Automations, Session fork
	resp, _ = doReq(http.MethodGet, "/api/project?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("/api/project status %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodGet, "/api/fs/find?q=README&directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "README.md") {
		t.Fatalf("/api/fs/find failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doReq(http.MethodPost, "/api/experimental/blob", map[string]any{"content": "blob-data", "mime": "text/plain"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "id") {
		t.Fatalf("blob create failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doReq(http.MethodPost, "/api/experimental/secret", map[string]any{"name": "DEMO_TOKEN", "value": "secret-123"})
	if resp.StatusCode != 200 {
		t.Fatalf("secret set failed: %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodGet, "/api/experimental/secret", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "DEMO_TOKEN") {
		t.Fatalf("secret list failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doReq(http.MethodPost, "/api/session", map[string]any{"title": "Parent", "location": map[string]any{"directory": work}})
	if resp.StatusCode != 200 {
		t.Fatalf("session create failed: %d", resp.StatusCode)
	}
	var ses db.SessionInfo
	_ = json.Unmarshal(raw, &ses)
	resp, raw = doReq(http.MethodPost, "/api/session/"+ses.ID+"/fork", map[string]any{"title": "Child Fork"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "Child Fork") {
		t.Fatalf("session fork failed: %d %s", resp.StatusCode, string(raw))
	}

	// 4. Integration connect key activates provider models
	resp, raw = doReq(http.MethodGet, "/api/integration", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "anthropic") || !strings.Contains(string(raw), "openai") {
		t.Fatalf("/api/integration should list popular & catalog providers: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doReq(http.MethodPost, "/api/integration/anthropic/connect/key", map[string]any{"key": "sk-ant-test"})
	if resp.StatusCode != 200 {
		t.Fatalf("integration connect key failed: %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodGet, "/api/model?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"providerID":"anthropic"`) {
		t.Fatalf("expected anthropic models active after connect/key; got: %s", string(raw))
	}

	// 5. Custom provider CRUD + model activation + /api/integration listing + Ollama presence
	resp, raw = doReq(http.MethodPost, "/api/provider/custom", map[string]any{
		"id":      "my-local",
		"name":    "My Local LLM",
		"baseURL": "http://127.0.0.1:8080/v1",
		"apiKey":  "local-key",
		"wire":    "openai",
		"models":  []string{"qwen2.5-coder", "llama3.2"},
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"hasKey":true`) || strings.Contains(string(raw), "local-key") {
		t.Fatalf("custom provider create failed or leaked key: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/provider/custom", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "my-local") {
		t.Fatalf("custom provider list failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/integration", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "my-local") || !strings.Contains(string(raw), "ollama") {
		t.Fatalf("/api/integration missing custom provider or ollama: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/model?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"providerID":"my-local"`) || !strings.Contains(string(raw), `"id":"qwen2.5-coder"`) {
		t.Fatalf("expected custom provider model active in /api/model; got: %s", string(raw))
	}
	resp, _ = doReq(http.MethodDelete, "/api/provider/custom/my-local", nil)
	if resp.StatusCode != 200 {
		t.Fatalf("custom provider delete failed: %d", resp.StatusCode)
	}

	// 6. Session revert/unrevert, session todo, artifacts SQLite, PTY, permission request/reply
	_ = store.AppendMessage(db.SessionMessage{SessionID: ses.ID, Type: "user", Text: "turn1"})
	_ = store.AppendMessage(db.SessionMessage{SessionID: ses.ID, Type: "assistant", Text: "reply1"})
	_ = store.AppendMessage(db.SessionMessage{SessionID: ses.ID, Type: "user", Text: "turn2"})
	_ = store.AppendMessage(db.SessionMessage{SessionID: ses.ID, Type: "assistant", Text: "reply2"})
	resp, raw = doReq(http.MethodPost, "/api/session/"+ses.ID+"/revert", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "turn2") || strings.Contains(string(raw), `"messages":[{"id":"","sessionID"`) {
		t.Fatalf("session revert failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodDelete, "/api/session/"+ses.ID+"/revert", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "reply2") {
		t.Fatalf("session unrevert failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doReq(http.MethodPut, "/api/session/"+ses.ID+"/todo", map[string]any{
		"todos": []map[string]any{{"id": "1", "content": "Ship animations", "status": "completed"}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("session todo PUT failed: %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodGet, "/api/session/"+ses.ID+"/todo", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "Ship animations") {
		t.Fatalf("session todo GET failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doReq(http.MethodPost, "/api/experimental/artifacts?directory="+url.QueryEscape(work), map[string]any{
		"title": "Demo Artifact", "entry": "index.html", "sessionID": ses.ID,
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "Demo Artifact") {
		t.Fatalf("artifact create failed: %d %s", resp.StatusCode, string(raw))
	}
	var art db.ArtifactRecord
	_ = json.Unmarshal(raw, &art)
	resp, raw = doReq(http.MethodGet, "/api/experimental/artifacts?sessionID="+ses.ID, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "Demo Artifact") {
		t.Fatalf("artifact list failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doReq(http.MethodDelete, "/api/experimental/artifacts/"+art.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("artifact delete failed: %d", resp.StatusCode)
	}

	resp, raw = doReq(http.MethodPost, "/api/pty?directory="+url.QueryEscape(work), map[string]any{
		"title": "echo-test", "command": "echo dz-pty-ok",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "dz-pty-ok") {
		t.Fatalf("pty exec failed: %d %s", resp.StatusCode, string(raw))
	}
	var ps struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &ps)
	resp, raw = doReq(http.MethodPost, "/api/pty/"+ps.ID, map[string]any{"input": "echo second-line"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "second-line") {
		t.Fatalf("pty input failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doReq(http.MethodDelete, "/api/pty/"+ps.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("pty delete failed: %d", resp.StatusCode)
	}

	resp, raw = doReq(http.MethodPost, "/api/permission/request?directory="+url.QueryEscape(work), map[string]any{
		"sessionID": ses.ID, "action": "bash", "resource": "echo hi", "reason": "test",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "prq_") {
		t.Fatalf("permission request failed: %d %s", resp.StatusCode, string(raw))
	}
	var prq struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &prq)
	resp, raw = doReq(http.MethodPost, "/api/permission/reply", map[string]any{"id": prq.ID, "decision": "always"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"decision":"always"`) {
		t.Fatalf("permission reply failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/permission/saved", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "echo hi") {
		t.Fatalf("saved permission missing after always reply: %d %s", resp.StatusCode, string(raw))
	}

	// 7. Prompt request syncs explicit model & agent onto session instead of falling back to opencode/big-pickle
	resp, raw = doReq(http.MethodPost, "/api/session", map[string]any{"title": "ModelSync", "location": map[string]any{"directory": work}})
	if resp.StatusCode != 200 {
		t.Fatalf("session create failed: %d", resp.StatusCode)
	}
	var syncSes db.SessionInfo
	_ = json.Unmarshal(raw, &syncSes)
	resp, _ = doReq(http.MethodPost, "/api/session/"+syncSes.ID+"/prompt", map[string]any{
		"text":  "hi",
		"agent": "plan",
		"model": map[string]any{"providerID": "openrouter", "id": "recursive/flint-v1.1:free", "variant": "xhigh"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("prompt with model failed: %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodGet, "/api/session/"+syncSes.ID, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"providerID":"openrouter"`) || !strings.Contains(string(raw), `"id":"recursive/flint-v1.1:free"`) || !strings.Contains(string(raw), `"variant":"xhigh"`) || !strings.Contains(string(raw), `"agent":"plan"`) {
		t.Fatalf("expected prompt model, variant & agent synced on session; got: %s", string(raw))
	}

	// 8. Rich offline Web UI tabs + LSP + Jobs + Inbox + Forms + References + PTY resize/stream + parentID filter
	resp, raw = doReq(http.MethodGet, "/", nil)
	whtml := string(raw)
	for _, tab := range []string{"Chat", "Diff", "Files", "Todos", "Providers", "upgrade-insecure-requests"} {
		if !strings.Contains(whtml, tab) {
			t.Fatalf("expected rich Web UI to contain %q", tab)
		}
	}
	for _, cdn := range []string{"cdnjs", "jsdelivr", "unpkg", "fonts.googleapis.com", "cdn.tailwindcss.com"} {
		if strings.Contains(whtml, cdn) {
			t.Fatalf("Web UI must stay 100%% offline, found %s", cdn)
		}
	}

	resp, raw = doReq(http.MethodGet, "/api/lsp", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "gopls") {
		t.Fatalf("/api/lsp failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doReq(http.MethodGet, "/api/lsp/diagnostics?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("/api/lsp/diagnostics failed: %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodPost, "/api/experimental/job", map[string]any{"sessionID": ses.ID, "title": "Build Job"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "Build Job") {
		t.Fatalf("job create failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodPost, "/api/session/"+ses.ID+"/inbox", map[string]any{"type": "prompt", "payload": "queued msg"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "queued msg") {
		t.Fatalf("inbox enqueue failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/session/"+ses.ID+"/inbox", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "queued msg") {
		t.Fatalf("inbox list failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/reference?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "README.md") {
		t.Fatalf("/api/reference failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doReq(http.MethodGet, "/api/mcp/resource?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("/api/mcp/resource failed: %d", resp.StatusCode)
	}
	resp, _ = doReq(http.MethodGet, "/api/plugin/gui?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 {
		t.Fatalf("/api/plugin/gui failed: %d", resp.StatusCode)
	}

	// 9. Usage limits, push CRUD, real compaction, auto-title, raw PTY, LSP symbols, plugin hook
	resp, raw = doReq(http.MethodGet, "/api/experimental/usage/limits?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"tokens"`) || !strings.Contains(string(raw), `"cost"`) {
		t.Fatalf("usage limits failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodPost, "/api/experimental/push", map[string]any{"endpoint": "https://push.local/sub1"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"enabled":true`) {
		t.Fatalf("push subscribe failed: %d %s", resp.StatusCode, string(raw))
	}
	var pushResp struct {
		Subscription struct {
			ID string `json:"id"`
		} `json:"subscription"`
	}
	_ = json.Unmarshal(raw, &pushResp)
	resp, _ = doReq(http.MethodDelete, "/api/experimental/push?id="+pushResp.Subscription.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("push unsubscribe failed: %d", resp.StatusCode)
	}

	// Auto-title on untitled session + real compaction summary
	resp, raw = doReq(http.MethodPost, "/api/session", map[string]any{"location": map[string]any{"directory": work}})
	var utSes db.SessionInfo
	_ = json.Unmarshal(raw, &utSes)
	resp, _ = doReq(http.MethodPost, "/api/session/"+utSes.ID+"/prompt", map[string]any{"text": "Build authentication middleware in Go"})
	if resp.StatusCode != 200 {
		t.Fatalf("untitled prompt failed: %d", resp.StatusCode)
	}
	resp, raw = doReq(http.MethodGet, "/api/session/"+utSes.ID, nil)
	if !strings.Contains(string(raw), "Build authentication middleware") {
		t.Fatalf("expected auto-generated session title; got %s", string(raw))
	}
	resp, raw = doReq(http.MethodPost, "/api/session/"+utSes.ID+"/compact", map[string]any{})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"summary"`) {
		t.Fatalf("real compact failed: %d %s", resp.StatusCode, string(raw))
	}

	// Raw /dev/ptmx PTY test + resize + cleanup
	resp, raw = doReq(http.MethodPost, "/api/pty?directory="+url.QueryEscape(work), map[string]any{
		"title": "raw-echo", "command": "echo dz-raw-ptmx", "cols": 80, "rows": 24,
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "dz-raw-ptmx") {
		t.Fatalf("raw PTY failed: %d %s", resp.StatusCode, string(raw))
	}
	var rawPS struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &rawPS)
	resp, raw = doReq(http.MethodPost, "/api/pty/"+rawPS.ID+"/resize", map[string]any{"cols": 100, "rows": 30})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"cols":100`) {
		t.Fatalf("PTY resize failed: %d %s", resp.StatusCode, string(raw))
	}
	_, _ = doReq(http.MethodDelete, "/api/pty/"+rawPS.ID, nil)

	// Plugin hook & LSP symbols endpoints
	resp, raw = doReq(http.MethodPost, "/api/plugin/hook?directory="+url.QueryEscape(work), map[string]any{"event": "ping"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"event":"ping"`) {
		t.Fatalf("plugin hook endpoint failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/lsp/symbols?file=README.md&directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"symbols"`) {
		t.Fatalf("lsp symbols endpoint failed: %d %s", resp.StatusCode, string(raw))
	}
	for _, path := range []string{"/api/lsp/active", "/api/plugin/tools", "/api/lsp/hover?file=README.md", "/api/lsp/definition?file=README.md", "/api/lsp/references?file=README.md", "/api/lsp/completion?file=README.md"} {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		resp, raw = doReq(http.MethodGet, path+sep+"directory="+url.QueryEscape(work), nil)
		if resp.StatusCode != 200 {
			t.Fatalf("%s failed: %d %s", path, resp.StatusCode, string(raw))
		}
	}

	// Sanitize LLM title helper
	if got := sanitizeLLMTitle("  \"Fix Auth Middleware.\"\nextra line "); got != "Fix Auth Middleware" {
		t.Fatalf("unexpected sanitized LLM title: %q", got)
	}

	// Interactive raw sh PTY: starts running immediately, accepts raw stdin & resize, cleans up on delete
	resp, raw = doReq(http.MethodPost, "/api/pty?directory="+url.QueryEscape(work), map[string]any{
		"title": "int-sh", "command": "sh", "cols": 80, "rows": 24,
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"status":"running"`) {
		t.Fatalf("interactive PTY failed: %d %s", resp.StatusCode, string(raw))
	}
	var shPS struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &shPS)
	resp, _ = doReq(http.MethodPost, "/api/pty/"+shPS.ID, map[string]any{"input": "echo live-pty-ok\n", "raw": true})
	if resp.StatusCode != 200 {
		t.Fatalf("interactive PTY raw write failed: %d", resp.StatusCode)
	}
	resp, _ = doReq(http.MethodPost, "/api/pty/"+shPS.ID+"/resize", map[string]any{"cols": 90, "rows": 28})
	if resp.StatusCode != 200 {
		t.Fatalf("interactive PTY resize failed: %d", resp.StatusCode)
	}
	resp, _ = doReq(http.MethodDelete, "/api/pty/"+shPS.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("interactive PTY delete failed: %d", resp.StatusCode)
	}

	// Tunnel state persistence helper
	ts := &TunnelState{PID: 999999, URL: "https://demo.trycloudflare.com", LocalURL: "http://127.0.0.1:4096", StartedAt: 1}
	if err := SaveTunnelState(g, ts); err != nil {
		t.Fatalf("SaveTunnelState failed: %v", err)
	}
	gotTS, err := ReadTunnelState(g)
	if err != nil || gotTS.URL != ts.URL {
		t.Fatalf("ReadTunnelState mismatch: %+v err=%v", gotTS, err)
	}
	if IsTunnelAlive(gotTS) {
		t.Fatalf("expected bogus PID 999999 to report not alive")
	}
	if err := StopTunnel(g); err != nil {
		t.Fatalf("StopTunnel failed: %v", err)
	}

	// Expired session token must be rejected
	auth := AuthConfig{Username: "dz", Password: "secret"}
	validTok := auth.IssueSessionToken(time.Now())
	if !auth.VerifySessionToken(validTok) {
		t.Fatalf("expected fresh session token to be valid")
	}
	expiredTok := fmt.Sprintf("%d.%s", time.Now().Unix()-10, signToken("secret", fmt.Sprintf("%d", time.Now().Unix()-10), sessionKeyLabel))
	if auth.VerifySessionToken(expiredTok) {
		t.Fatalf("expected expired session token to be rejected")
	}

	// Symlink escape guard on /api/fs/read/
	outside := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(outside, []byte("top-secret"), 0o644)
	linkPath := filepath.Join(work, "escape.txt")
	if os.Symlink(outside, linkPath) == nil {
		resp, _ = doReq(http.MethodGet, "/api/fs/read/escape.txt?directory="+url.QueryEscape(work), nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 for symlink escape, got %d", resp.StatusCode)
		}
	}

	// SQLite-persisted todos survive in-memory cache clear
	resp, _ = doReq(http.MethodPut, "/api/session/"+utSes.ID+"/todo", map[string]any{
		"todos": []map[string]any{{"content": "persist me", "status": "pending"}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("PUT todo failed: %d", resp.StatusCode)
	}
	tools.SetTodos(work, nil)
	resp, raw = doReq(http.MethodGet, "/api/session/"+utSes.ID+"/todo", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "persist me") {
		t.Fatalf("expected persisted todo from SQLite; got %d %s", resp.StatusCode, string(raw))
	}

	// /api/mcp/tools returns 200
	resp, raw = doReq(http.MethodGet, "/api/mcp/tools?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"tools"`) {
		t.Fatalf("/api/mcp/tools failed: %d %s", resp.StatusCode, string(raw))
	}

	// Built-in permanent agentmemory appears in /api/mcp & supports full HTTP CRUD/query/link/stats/export
	resp, raw = doReq(http.MethodGet, "/api/mcp?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"agentmemory"`) || !strings.Contains(string(raw), `"builtin"`) {
		t.Fatalf("expected built-in agentmemory in /api/mcp; got %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodPost, "/api/memory?directory="+url.QueryEscape(work), map[string]any{
		"content": "Uses modernc pure Go SQLite database",
		"tags":    []string{"db", "go"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("POST /api/memory failed: %d %s", resp.StatusCode, string(raw))
	}
	var m1 db.MemoryEntry
	_ = json.Unmarshal(raw, &m1)
	resp, raw = doReq(http.MethodPost, "/api/memory/query?directory="+url.QueryEscape(work), map[string]any{"query": "SQLite"})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), m1.ID) {
		t.Fatalf("POST /api/memory/query failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/memory/stats?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"total":1`) {
		t.Fatalf("GET /api/memory/stats failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodDelete, "/api/memory/"+m1.ID, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("DELETE /api/memory failed: %d %s", resp.StatusCode, string(raw))
	}

	// Built-in permanent sequential-thinking, filesystem, and playwright appear in /api/mcp and /api/browser works
	resp, raw = doReq(http.MethodGet, "/api/mcp?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"sequential-thinking"`) || !strings.Contains(string(raw), `"filesystem"`) || !strings.Contains(string(raw), `"playwright"`) {
		t.Fatalf("expected built-in sequential-thinking, filesystem and playwright in /api/mcp; got %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/browser?directory="+url.QueryEscape(work), nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"available"`) {
		t.Fatalf("GET /api/browser failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doReq(http.MethodGet, "/api/thinking?sessionID=ses_demo", nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"history"`) {
		t.Fatalf("GET /api/thinking failed: %d %s", resp.StatusCode, string(raw))
	}
}
