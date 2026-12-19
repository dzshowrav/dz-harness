package lsp

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWarmLSPManagerWithMockServer(t *testing.T) {
	dir := t.TempDir()
	mockPath := filepath.Join(dir, "mock-lsp.sh")
	mockSrc := `#!/bin/sh
node -e '
const fs = require("fs");
let buf = Buffer.alloc(0);
function send(obj) {
  const s = Buffer.from(JSON.stringify(obj), "utf8");
  process.stdout.write("Content-Length: " + s.length + "\r\n\r\n");
  process.stdout.write(s);
}
process.stdin.on("data", chunk => {
  buf = Buffer.concat([buf, chunk]);
  while (true) {
    const idx = buf.indexOf("\r\n\r\n");
    if (idx < 0) return;
    const hdr = buf.slice(0, idx).toString("utf8");
    const m = /content-length:\s*(\d+)/i.exec(hdr);
    if (!m) return;
    const len = parseInt(m[1], 10);
    if (buf.length < idx + 4 + len) return;
    const body = buf.slice(idx + 4, idx + 4 + len).toString("utf8");
    buf = buf.slice(idx + 4 + len);
    const msg = JSON.parse(body);
    if (msg.method === "initialize") {
      send({jsonrpc:"2.0", id:msg.id, result:{capabilities:{}}});
    } else if (msg.method === "textDocument/didOpen") {
      send({jsonrpc:"2.0", method:"textDocument/publishDiagnostics", params:{uri:msg.params.textDocument.uri, diagnostics:[{severity:2, message:"mock warning", range:{start:{line:0, character:0}}}]}});
    } else if (msg.method === "textDocument/documentSymbol") {
      send({jsonrpc:"2.0", id:msg.id, result:[{name:"Main", kind:12, range:{start:{line:2, character:0}}, children:[{name:"Helper", kind:6, range:{start:{line:5, character:0}}}]}]});
    } else if (msg.method === "textDocument/hover") {
      send({jsonrpc:"2.0", id:msg.id, result:{contents:{kind:"markdown", value:"hover docs"}}});
    } else if (msg.method === "textDocument/definition") {
      send({jsonrpc:"2.0", id:msg.id, result:{uri:"file:///tmp/def.go", range:{start:{line:9, character:3}}}});
    } else if (msg.method === "textDocument/references") {
      send({jsonrpc:"2.0", id:msg.id, result:[{uri:"file:///tmp/ref.go", range:{start:{line:4, character:1}}}]});
    } else if (msg.method === "textDocument/completion") {
      send({jsonrpc:"2.0", id:msg.id, result:{items:[{label:"Println", kind:3, detail:"func"}]}});
    } else if (msg.method === "shutdown") {
      send({jsonrpc:"2.0", id:msg.id, result:null});
    }
  }
});
'
`
	if err := os.WriteFile(mockPath, []byte(mockSrc), 0o755); err != nil {
		t.Fatal(err)
	}
	sample := filepath.Join(dir, "sample.mock")
	if err := os.WriteFile(sample, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := StartClientWithSpec(context.Background(), dir, ServerStatus{
		ID:         "mock",
		Language:   "mock",
		Binary:     "mock-lsp.sh",
		Installed:  true,
		Path:       mockPath,
		Extensions: []string{".mock"},
	})
	if err != nil {
		t.Fatalf("StartClientWithSpec failed: %v", err)
	}
	defer c.Close()

	syms, err := c.DocumentSymbols(sample)
	if err != nil || len(syms) != 2 || syms[1].Name != "Main.Helper" {
		t.Fatalf("unexpected symbols: %+v err=%v", syms, err)
	}
	hov, err := c.Hover(sample, 1, 1)
	if err != nil || hov != "hover docs" {
		t.Fatalf("unexpected hover: %q err=%v", hov, err)
	}
	defs, err := c.Definition(sample, 1, 1)
	if err != nil || len(defs) != 1 || defs[0].Line != 10 {
		t.Fatalf("unexpected defs: %+v err=%v", defs, err)
	}
	refs, err := c.References(sample, 1, 1)
	if err != nil || len(refs) != 1 || refs[0].Line != 5 {
		t.Fatalf("unexpected refs: %+v err=%v", refs, err)
	}
	comp, err := c.Completion(sample, 1, 1)
	if err != nil || len(comp) != 1 || comp[0].Label != "Println" {
		t.Fatalf("unexpected completions: %+v err=%v", comp, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(c.Diagnostics()) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if ds := c.Diagnostics(); len(ds) != 1 || ds[0].Message != "mock warning" {
		t.Fatalf("expected publishDiagnostics capture, got %+v", ds)
	}
}
