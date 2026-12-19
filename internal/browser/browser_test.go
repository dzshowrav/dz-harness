package browser

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlaywright25ToolsMockCDPAndHTTPFallback(t *testing.T) {
	if got := len(Specs()); got != 25 {
		t.Fatalf("expected 25 Playwright tools, got %d", got)
	}

	// 1. Pure-Go HTTP fallback test (isolated engine with mock HTTP site)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><head><title>FallbackDemo</title></head><body><h1>Hello Termux</h1></body></html>")
	}))
	defer site.Close()

	fbEng := NewEngine(t.TempDir(), "", false)
	out, err := fbEng.httpFallbackNavigate(context.Background(), site.URL)
	if err != nil || !strings.Contains(out, "FallbackDemo") {
		t.Fatalf("HTTP fallback navigate failed: out=%s err=%v", out, err)
	}
	if snap := fbEng.httpFallbackSnapshot(); !strings.Contains(snap, "Hello Termux") {
		t.Fatalf("HTTP fallback snapshot missing text: %s", snap)
	}

	// 2. Mock CDP HTTP + WebSocket test + live MCP stdio server
	var mux http.ServeMux
	var srvURL string
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, r *http.Request) {
		wsURL := "ws://" + strings.TrimPrefix(srvURL, "http://") + "/ws"
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id":                   "page_1",
			"type":                 "page",
			"title":                "MockPage",
			"url":                  "https://example.com",
			"webSocketDebuggerUrl": wsURL,
		}})
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		key := r.Header.Get("Sec-WebSocket-Key")
		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()

		ws := &wsConn{conn: conn, br: rw.Reader}
		for {
			msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			var req struct {
				ID     int    `json:"id"`
				Method string `json:"method"`
			}
			_ = json.Unmarshal(msg, &req)
			var res any = map[string]any{}
			if req.Method == "Runtime.evaluate" {
				res = map[string]any{"result": map[string]any{"type": "string", "value": "MockTitle"}}
			}
			rb, _ := json.Marshal(map[string]any{"id": req.ID, "result": res})
			// Server->client WS frames are unmasked
			var hdr []byte
			hdr = append(hdr, 0x81)
			if len(rb) < 126 {
				hdr = append(hdr, byte(len(rb)))
			} else {
				hdr = append(hdr, 126, 0, 0)
				binary.BigEndian.PutUint16(hdr[len(hdr)-2:], uint16(len(rb)))
			}
			_, _ = conn.Write(append(hdr, rb...))
		}
	})
	cdpSrv := httptest.NewServer(&mux)
	defer cdpSrv.Close()
	srvURL = cdpSrv.URL

	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"browser_navigate","arguments":{"url":"https://example.com"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"browser_close","arguments":{}}}`,
	}, "\n") + "\n"
	var outBuf bytes.Buffer
	cdpEng := NewEngine(t.TempDir(), cdpSrv.URL, false)
	if err := ServeMCPStdio(context.Background(), cdpEng, strings.NewReader(in), &outBuf); err != nil {
		t.Fatal(err)
	}
	s := outBuf.String()
	for _, want := range []string{"dz-harness-playwright", "browser_navigate", "browser_take_screenshot", "MockTitle"} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected %q in MCP stdio output; got %s", want, s)
		}
	}
}

func TestLiveChromiumCDPRealBrowser(t *testing.T) {
	if _, ok := FindChromium(); !ok {
		t.Skip("Chromium not installed on host")
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>DZ Browser Test</title></head><body>
			<button id="go" onclick="document.getElementById('out').textContent='CLICKED'">Go</button>
			<div id="out">IDLE</div>
		</body></html>`)
	}))
	defer site.Close()

	work := t.TempDir()
	eng := NewEngine(work, "", false)
	defer eng.Close()

	ctx := context.Background()
	navOut, _, err := Execute(ctx, eng, "browser_navigate", map[string]any{"url": site.URL})
	if err != nil || !strings.Contains(navOut, "DZ Browser Test") {
		t.Fatalf("live chromium navigate failed: out=%q err=%v", navOut, err)
	}
	snap, _, err := Execute(ctx, eng, "browser_snapshot", map[string]any{})
	if err != nil || !strings.Contains(snap, "Go") || !strings.Contains(snap, "[ref=e1]") {
		t.Fatalf("live snapshot failed: %s err=%v", snap, err)
	}
	if _, _, err := Execute(ctx, eng, "browser_click", map[string]any{"target": "e1"}); err != nil {
		t.Fatalf("live click failed: %v", err)
	}
	evalOut, _, err := Execute(ctx, eng, "browser_evaluate", map[string]any{"function": `() => document.getElementById('out').textContent`})
	if err != nil || !strings.Contains(evalOut, "CLICKED") {
		t.Fatalf("live evaluate after click failed: out=%q err=%v", evalOut, err)
	}
	shotOut, shotMeta, err := Execute(ctx, eng, "browser_take_screenshot", map[string]any{"filename": "shot.png"})
	if err != nil || !strings.Contains(shotOut, "shot.png") || shotMeta["mimeType"] != "image/png" {
		t.Fatalf("live screenshot failed: out=%q meta=%v err=%v", shotOut, shotMeta, err)
	}
	if st, err := os.Stat(filepath.Join(work, "shot.png")); err != nil || st.Size() < 100 {
		t.Fatalf("expected non-empty shot.png, err=%v", err)
	}
}
