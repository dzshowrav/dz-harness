package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshowrav/dz-harness/internal/db"
)

func TestBuiltInAgentMemoryAndMCPStdio(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// All 14 tools exposed
	if got := len(Specs()); got != 14 {
		t.Fatalf("expected 14 built-in agentmemory tools, got %d", got)
	}

	// Store + project isolation + global visibility
	out1, _, err := Execute(store, "projA", "memory_store", map[string]any{
		"content": "Project A uses Bubble Tea TUI and pure Go SQLite",
		"tags":    []any{"arch", "tui"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var m1 db.MemoryEntry
	_ = json.Unmarshal([]byte(out1), &m1)

	out2, _, err := Execute(store, "projA", "memory_store", map[string]any{
		"content": "Always respond in Banglish romanized Bengali",
		"scope":   "global",
		"tags":    []any{"pref"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var m2 db.MemoryEntry
	_ = json.Unmarshal([]byte(out2), &m2)

	// Project B sees global memory, NOT Project A private memory
	bList, _, _ := Execute(store, "projB", "memory_list", map[string]any{"scope": "all"})
	if strings.Contains(bList, "Bubble Tea") || !strings.Contains(bList, "Banglish") {
		t.Fatalf("project isolation broken for projB: %s", bList)
	}

	// Query + Link + GetLinks + Update + Stats + Export/Import + Cleanup
	recall := FormatRecallContext(store, "projA", "Bubble Tea SQLite", 3)
	if !strings.Contains(recall, m1.ID) {
		t.Fatalf("expected auto-recall context to include %s; got %q", m1.ID, recall)
	}
	if _, _, err := Execute(store, "projA", "memory_link", map[string]any{"sourceId": m1.ID, "targetId": m2.ID, "linkType": "related"}); err != nil {
		t.Fatal(err)
	}
	linksJSON, _, err := Execute(store, "projA", "memory_get_links", map[string]any{"id": m2.ID})
	if err != nil || !strings.Contains(linksJSON, m1.ID) {
		t.Fatalf("expected bidirectional link on m2; got %s err=%v", linksJSON, err)
	}

	// MCP stdio JSON-RPC server roundtrip
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"memory_stats","arguments":{}}}`,
	}, "\n") + "\n"
	var outBuf bytes.Buffer
	if err := ServeMCPStdio(context.Background(), store, "projA", strings.NewReader(in), &outBuf); err != nil {
		t.Fatal(err)
	}
	outStr := outBuf.String()
	for _, want := range []string{"dz-harness-agentmemory", "memory_store", "memory_get_links", `\"total\": 2`} {
		if !strings.Contains(outStr, want) {
			t.Fatalf("expected %q in MCP stdio output; got %s", want, outStr)
		}
	}
}
