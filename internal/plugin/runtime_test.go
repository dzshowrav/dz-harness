package plugin

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPluginHookMutationBlockAndCustomTool(t *testing.T) {
	dir := t.TempDir()
	plugDir := filepath.Join(dir, ".dz-harness", "plugin")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(plugDir, "guard.sh")
	body := `#!/bin/sh
IN=$(cat)
case "$DZ_HARNESS_EVENT" in
  prompt.before)
    case "$IN" in
      *BLOCKME*) echo '{"block":true,"reason":"forbidden keyword"}' ;;
      *) echo '{"text":"rewritten prompt","system":"extra note"}' ;;
    esac
    ;;
  tool.before)
    case "$IN" in
      *rm_all*) echo '{"block":true,"reason":"destructive shell blocked"}' ;;
      *) echo '{"input":{"path":"safe.txt"}}' ;;
    esac
    ;;
  tools.register)
    echo '{"tools":[{"name":"plugin_echo","description":"Echo test"}]}'
    ;;
  tool.execute)
    echo '{"output":"plugin-ran-ok"}'
    ;;
esac
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pd := RunPromptBefore(ctx, "", dir, "ses_1", "hello world")
	if pd.Block || !pd.Modified || pd.Text != "rewritten prompt" || pd.System != "extra note" {
		t.Fatalf("unexpected prompt directive: %+v", pd)
	}
	pdBlock := RunPromptBefore(ctx, "", dir, "ses_1", "please BLOCKME now")
	if !pdBlock.Block || pdBlock.Reason != "forbidden keyword" {
		t.Fatalf("expected prompt block, got %+v", pdBlock)
	}
	td := RunToolBefore(ctx, "", dir, "ses_1", "read", map[string]any{"path": "orig.txt"})
	if td.Block || !td.Modified || td.Input["path"] != "safe.txt" {
		t.Fatalf("unexpected tool directive: %+v", td)
	}
	tdBlock := RunToolBefore(ctx, "", dir, "ses_1", "shell", map[string]any{"command": "rm_all"})
	if !tdBlock.Block || tdBlock.Reason != "destructive shell blocked" {
		t.Fatalf("expected tool block, got %+v", tdBlock)
	}
	specs := DiscoverCustomTools(ctx, "", dir)
	if len(specs) != 1 || specs[0].Name != "plugin_echo" {
		t.Fatalf("expected custom tool plugin_echo, got %+v", specs)
	}
	out, err := ExecuteCustomTool(ctx, specs[0], dir, map[string]any{"x": 1})
	if err != nil || out != "plugin-ran-ok" {
		t.Fatalf("unexpected custom tool result: out=%q err=%v", out, err)
	}
}
