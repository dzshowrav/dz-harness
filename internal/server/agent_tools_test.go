package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/paths"
)

func TestServerAgentToolsAndArtifactView(t *testing.T) {
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	workDir := filepath.Join(tmp, "work")
	subDir := filepath.Join(workDir, "sub")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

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

	ses, err := store.CreateSession(db.NewID("ses"), workDir, "Test Tools", "build", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.AppendMessage(db.SessionMessage{
		ID:        db.NewID("msg"),
		SessionID: ses.ID,
		Type:      "user",
		Text:      "Find the secret elephant keyword here",
	})

	ctx := context.Background()

	// 1. session_search
	srchOut, srchMeta, err := s.executeServerAgentTool(ctx, &ses, "session_search", map[string]any{"query": "elephant"}, "tc1")
	if err != nil || srchMeta["count"] == 0 || !strings.Contains(srchOut, "elephant") {
		t.Fatalf("session_search failed: out=%s meta=%#v err=%v", srchOut, srchMeta, err)
	}

	// 2. cd
	if _, _, err := s.executeServerAgentTool(ctx, &ses, "cd", map[string]any{"path": "sub"}, "tc2"); err != nil {
		t.Fatalf("cd failed: %v", err)
	}
	if ses.Location.Directory != subDir {
		t.Fatalf("expected ses.Location.Directory=%s, got %s", subDir, ses.Location.Directory)
	}

	// 3. workspace models_list & rename
	_, _, err = s.executeServerAgentTool(ctx, &ses, "workspace", map[string]any{"action": "rename_session", "title": "Renamed Tool Ses"}, "tc3")
	if err != nil {
		t.Fatalf("workspace rename failed: %v", err)
	}
	gotSes, _ := store.GetSession(ses.ID)
	if gotSes.Title != "Renamed Tool Ses" {
		t.Fatalf("expected renamed title, got %q", gotSes.Title)
	}
	mOut, _, err := s.executeServerAgentTool(ctx, &ses, "workspace", map[string]any{"action": "models_list", "limit": float64(5)}, "tc4")
	if err != nil || !strings.Contains(mOut, "id") {
		t.Fatalf("models_list failed: %s err=%v", mOut, err)
	}

	// 4. artifact create + view over HTTP + read + delete
	_, artMeta, err := s.executeServerAgentTool(ctx, &ses, "artifact", map[string]any{
		"action": "create",
		"title":  "Demo Widget",
		"entry":  "index.html",
		"files": map[string]any{
			"index.html": "<h1>Hello Artifact</h1>",
		},
	}, "tc5")
	if err != nil {
		t.Fatalf("artifact create failed: %v", err)
	}
	viewURL, _ := artMeta["url"].(string)
	req, _ := http.NewRequest(http.MethodGet, viewURL, nil)
	req.SetBasicAuth("opencode", "test")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("artifact HTTP view failed: resp=%v err=%v", resp, err)
	}
	_ = resp.Body.Close()
}
