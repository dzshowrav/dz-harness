package tools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshowrav/dz-harness/internal/provider"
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

func TestReadMediaShellSpillAndWebfetchMarkdown(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// 1. Read PNG image returns multimodal ImagePart metadata
	pngPath := filepath.Join(dir, "tiny.png")
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	if err := os.WriteFile(pngPath, pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	imgOut, imgMeta, err := Execute(ctx, dir, "read", map[string]any{"filePath": pngPath})
	if err != nil {
		t.Fatalf("read png failed: %v", err)
	}
	if !strings.Contains(imgOut, "image/png") {
		t.Fatalf("expected image/png message, got: %s", imgOut)
	}
	imgs, ok := imgMeta["images"].([]provider.ImagePart)
	if !ok || len(imgs) != 1 || imgs[0].Mime != "image/png" || imgs[0].Data == "" {
		t.Fatalf("expected ImagePart metadata, got: %#v", imgMeta)
	}

	// 2. Read minimal PDF extracts text + attaches application/pdf
	pdfPath := filepath.Join(dir, "note.pdf")
	pdfRaw := "%PDF-1.4\n1 0 obj\n<< /Length 44 >>\nstream\nBT\n(Hello from DZ PDF!) Tj\nET\nendstream\nendobj\n%%EOF\n"
	if err := os.WriteFile(pdfPath, []byte(pdfRaw), 0o644); err != nil {
		t.Fatal(err)
	}
	pdfOut, pdfMeta, err := Execute(ctx, dir, "read", map[string]any{"filePath": pdfPath})
	if err != nil {
		t.Fatalf("read pdf failed: %v", err)
	}
	if !strings.Contains(pdfOut, "Hello from DZ PDF!") {
		t.Fatalf("expected extracted PDF text, got: %s", pdfOut)
	}
	pdfImgs, _ := pdfMeta["images"].([]provider.ImagePart)
	if len(pdfImgs) != 1 || pdfImgs[0].Mime != "application/pdf" {
		t.Fatalf("expected PDF ImagePart, got: %#v", pdfMeta)
	}

	// 3. Shell overflow spills full output to disk
	shOut, shMeta, err := Execute(ctx, dir, "shell", map[string]any{
		"command": "head -c 70000 /dev/zero | tr '\\0' 'A'",
	})
	if err != nil {
		t.Fatalf("shell spill failed: %v", err)
	}
	outFile, _ := shMeta["outputFile"].(string)
	if outFile == "" || !strings.Contains(shOut, outFile) {
		t.Fatalf("expected spilled output file in meta & message, got meta=%#v out=%q", shMeta, shOut[:min(200, len(shOut))])
	}
	t.Cleanup(func() { _ = os.Remove(outFile) })
	if info, err := os.Stat(outFile); err != nil || info.Size() < 70000 {
		t.Fatalf("expected full spilled file >= 70000 bytes, got err=%v size=%v", err, info)
	}

	// 4. Webfetch converts HTML to clean Markdown
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>Ignored</title><style>body{color:red}</style></head><body><h1>Hello Title</h1><script>alert(1)</script><p>Read <a href="https://example.com/docs">Docs</a> now.</p><pre><code>fmt.Println("ok")</code></pre></body></html>`))
	}))
	defer ts.Close()
	wfOut, _, err := Execute(ctx, dir, "webfetch", map[string]any{"url": ts.URL})
	if err != nil {
		t.Fatalf("webfetch failed: %v", err)
	}
	if !strings.Contains(wfOut, "# Hello Title") || !strings.Contains(wfOut, "[Docs](https://example.com/docs)") || strings.Contains(wfOut, "alert(1)") {
		t.Fatalf("unexpected markdown output: %q", wfOut)
	}
}
