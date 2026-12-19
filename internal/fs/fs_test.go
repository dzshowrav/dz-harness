package fs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltInFilesystem16ToolsSandboxAndMCPStdio(t *testing.T) {
	if got := len(Specs()); got != 16 {
		t.Fatalf("expected 16 filesystem tools, got %d", got)
	}
	if got := len(LLMExtraSpecs()); got != 7 {
		t.Fatalf("expected 7 Option-A extra LLM tools, got %d", got)
	}

	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(outside, []byte("secret"), 0o644)
	_ = os.Symlink(outside, filepath.Join(root, "escape.txt"))

	sb := NewSandbox(root)

	// Symlink escape must be denied
	if _, _, err := Execute(sb, "read_text_file", map[string]any{"path": "escape.txt"}); err == nil {
		t.Fatalf("expected symlink escape to be denied")
	}

	// write_file + append_file + edit_file + read_multiple_files + copy_file + move_file + tree + info + search
	if _, _, err := Execute(sb, "create_directory", map[string]any{"path": "sub"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Execute(sb, "write_file", map[string]any{"path": "sub/a.txt", "content": "line1\nline2\n"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Execute(sb, "append_file", map[string]any{"path": "sub/a.txt", "content": "line3\n"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Execute(sb, "edit_file", map[string]any{
		"path":  "sub/a.txt",
		"edits": []any{map[string]any{"oldText": "line2", "newText": "LINE_TWO"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Execute(sb, "copy_file", map[string]any{"source": "sub/a.txt", "destination": "sub/b.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Execute(sb, "move_file", map[string]any{"source": "sub/b.txt", "destination": "sub/c.txt"}); err != nil {
		t.Fatal(err)
	}
	multiOut, _, err := Execute(sb, "read_multiple_files", map[string]any{"paths": []any{"sub/a.txt", "sub/c.txt"}})
	if err != nil || !strings.Contains(multiOut, "LINE_TWO") || !strings.Contains(multiOut, "line3") {
		t.Fatalf("unexpected read_multiple_files output: %s err=%v", multiOut, err)
	}
	treeOut, _, err := Execute(sb, "directory_tree", map[string]any{"path": "."})
	if err != nil || !strings.Contains(treeOut, `"c.txt"`) {
		t.Fatalf("unexpected directory_tree: %s err=%v", treeOut, err)
	}
	searchOut, _, err := Execute(sb, "search_files", map[string]any{"path": ".", "pattern": "**/*.txt"})
	if err != nil || !strings.Contains(searchOut, "a.txt") {
		t.Fatalf("unexpected search_files: %s err=%v", searchOut, err)
	}
	infoOut, _, err := Execute(sb, "get_file_info", map[string]any{"path": "sub/a.txt"})
	if err != nil || !strings.Contains(infoOut, `"isFile": true`) {
		t.Fatalf("unexpected get_file_info: %s err=%v", infoOut, err)
	}

	// Stdio MCP server roundtrip
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_allowed_directories","arguments":{}}}`,
	}, "\n") + "\n"
	var buf bytes.Buffer
	if err := ServeMCPStdio(context.Background(), sb, strings.NewReader(in), &buf); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	for _, want := range []string{"dz-harness-filesystem", "directory_tree", "read_media_file", root} {
		if !strings.Contains(s, want) {
			t.Fatalf("expected %q in MCP stdio output; got %s", want, s)
		}
	}
}
