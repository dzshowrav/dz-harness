package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinToolsExtended(t *testing.T) {
	specs := Specs()
	if len(specs) < 13 {
		t.Fatalf("expected at least 13 built-in tools, got %d", len(specs))
	}

	dir := t.TempDir()
	ctx := context.Background()

	// Test patch tool (Add + Update)
	addPatch := "*** Begin Patch\n*** Add File: hello.txt\n+line one\n+line two\n*** End Patch"
	if _, _, err := Execute(ctx, dir, "patch", map[string]any{"patchText": addPatch}); err != nil {
		t.Fatalf("patch add failed: %v", err)
	}
	updPatch := "*** Begin Patch\n*** Update File: hello.txt\n@@\n line one\n-line two\n+line updated\n*** End Patch"
	if _, _, err := Execute(ctx, dir, "patch", map[string]any{"patchText": updPatch}); err != nil {
		t.Fatalf("patch update failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "hello.txt"))
	if err != nil || string(got) != "line one\nline updated" {
		t.Fatalf("unexpected patched file content: %q (err=%v)", string(got), err)
	}

	// Test todowrite tool
	out, meta, err := Execute(ctx, dir, "todowrite", map[string]any{
		"todos": []any{
			map[string]any{"id": "1", "content": "Ship patch tool", "status": "completed"},
			map[string]any{"id": "2", "content": "Run full suite", "status": "in_progress"},
		},
	})
	if err != nil {
		t.Fatalf("todowrite failed: %v", err)
	}
	if !strings.Contains(out, "[x] Ship patch tool") || meta["count"] != 2 {
		t.Fatalf("unexpected todowrite output: %s %#v", out, meta)
	}

	// Test skill tool
	skillDir := filepath.Join(dir, ".opencode", "skills", "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Demo Skill\nSteps here.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillOut, _, err := Execute(ctx, dir, "skill", map[string]any{"name": "demo-skill"})
	if err != nil || !strings.Contains(skillOut, "# Demo Skill") {
		t.Fatalf("skill tool failed: %q err=%v", skillOut, err)
	}

	// Test question tool
	qOut, _, err := Execute(ctx, dir, "question", map[string]any{"questions": []any{"Pick option"}})
	if err != nil || !strings.Contains(qOut, "Pick option") {
		t.Fatalf("question tool failed: %q err=%v", qOut, err)
	}
}
