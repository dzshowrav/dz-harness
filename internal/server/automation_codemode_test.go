package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/paths"
)

func TestCronMatchingAndAutomationRun(t *testing.T) {
	now := time.Date(2026, 12, 19, 14, 30, 0, 0, time.UTC)
	if !matchesAutomationTrigger("*/15 14 * * *", "UTC", now, time.Time{}) {
		t.Fatal("expected cron */15 14 * * * to match 14:30")
	}
	if matchesAutomationTrigger("*/15 14 * * *", "UTC", now.Add(10*time.Second), now) {
		t.Fatal("expected cron not to re-fire in the same minute")
	}
	if !matchesAutomationTrigger("every 5m", "UTC", now, now.Add(-6*time.Minute)) {
		t.Fatal("expected interval trigger to match after 6m")
	}
	if matchesAutomationTrigger("every 5m", "UTC", now, now.Add(-2*time.Minute)) {
		t.Fatal("expected interval trigger not to match before 5m")
	}

	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	workDir := filepath.Join(tmp, "work")
	_ = os.MkdirAll(workDir, 0o755)
	_ = os.WriteFile(filepath.Join(workDir, "sample.txt"), []byte("codemode-line-1\n"), 0o644)

	s, err := Start(Options{
		Global:   paths.Global{Data: filepath.Join(tmp, "data"), Config: filepath.Join(tmp, "cfg")},
		Store:    store,
		Port:     0,
		Password: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ses, err := store.CreateSession(db.NewID("ses"), workDir, "Auto+CM", "build", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Create + run shell automation via server tool
	_, meta, err := s.executeServerAgentTool(ctx, &ses, "automation", map[string]any{
		"action":     "create",
		"name":       "Check date",
		"trigger":    "every 1h",
		"taskAction": "shell:echo auto-ran-ok",
	}, "aut_tc1")
	if err != nil {
		t.Fatalf("automation create failed: %v", err)
	}
	id, _ := meta["id"].(string)
	runOut, _, err := s.executeServerAgentTool(ctx, &ses, "automation", map[string]any{
		"action": "run",
		"id":     id,
	}, "aut_tc2")
	if err != nil || !strings.Contains(runOut, "auto-ran-ok") {
		t.Fatalf("automation run failed: out=%s err=%v", runOut, err)
	}

	// CodeMode test (runs when bun or node is available)
	_, errBun := exec.LookPath("bun")
	_, errNode := exec.LookPath("node")
	if errBun == nil || errNode == nil {
		cmOut, _, err := s.executeServerAgentTool(ctx, &ses, "codemode", map[string]any{
			"code": `const content = await tools.read({ filePath: "sample.txt" }); console.log("got"); return content.trim();`,
		}, "cm_tc1")
		if err != nil || !strings.Contains(cmOut, "codemode-line-1") {
			t.Fatalf("codemode failed: out=%s err=%v", cmOut, err)
		}
	}
}
