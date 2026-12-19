package thinking

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshowrav/dz-harness/internal/db"
)

func TestSequentialThinkingEngineAndMCPStdio(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	eng := NewEngine(store)
	// Step 1
	out1, meta1, err := eng.Process("ses_1", map[string]any{
		"thought":           "Analyze requirements first",
		"thoughtNumber":     1,
		"totalThoughts":     3,
		"nextThoughtNeeded": true,
	})
	if err != nil || meta1["thoughtHistoryLength"] != 1 || !strings.Contains(out1, `"thoughtNumber": 1`) {
		t.Fatalf("step 1 failed: out=%s meta=%v err=%v", out1, meta1, err)
	}

	// Step 2: revision + string boolean compatibility + auto-adjust totalThoughts when tn > tot
	out2, _, err := eng.Process("ses_1", map[string]any{
		"thought":           "Revise step 1 to include persistence",
		"thoughtNumber":     4,
		"totalThoughts":     3,
		"nextThoughtNeeded": "true",
		"isRevision":        true,
		"revisesThought":    1,
		"branchFromThought": 1,
		"branchId":          "sqlite-branch",
	})
	if err != nil {
		t.Fatalf("step 2 failed: %v", err)
	}
	var res2 StepResult
	_ = json.Unmarshal([]byte(out2), &res2)
	if res2.TotalThoughts != 4 || len(res2.Branches) != 1 || res2.Branches[0] != "sqlite-branch" {
		t.Fatalf("unexpected step 2 result: %+v", res2)
	}

	// Reload from fresh Engine backed by same SQLite store
	eng2 := NewEngine(store)
	st := eng2.State("ses_1")
	if len(st.History) != 2 || len(st.Branches["sqlite-branch"]) != 1 {
		t.Fatalf("expected persisted state across engines, got %+v", st)
	}

	// Stdio MCP server roundtrip
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"sequentialthinking","arguments":{"thought":"Done","thoughtNumber":1,"totalThoughts":1,"nextThoughtNeeded":false}}}`,
	}, "\n") + "\n"
	var buf bytes.Buffer
	if err := ServeMCPStdio(context.Background(), eng, "ses_mcp", strings.NewReader(in), &buf); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	for _, want := range []string{"dz-harness-sequential-thinking", "sequentialthinking", `\"thoughtHistoryLength\": 1`} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected %q in MCP stdio output; got %s", want, s)
		}
	}
}
