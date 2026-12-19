package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dzshowrav/dz-harness/internal/db"
	"github.com/dzshowrav/dz-harness/internal/paths"
	"github.com/dzshowrav/dz-harness/internal/server"
)

func TestACPExtendedMethods(t *testing.T) {
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	workDir := filepath.Join(tmp, "work")
	_ = os.MkdirAll(workDir, 0o755)

	srv, err := server.Start(server.Options{
		Global:   paths.Global{Data: filepath.Join(tmp, "data"), Config: filepath.Join(tmp, "cfg")},
		Store:    store,
		Port:     0,
		Password: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	ep := server.Endpoint{URL: srv.URL, Password: "test"}
	ses, err := store.CreateSession(db.NewID("ses"), workDir, "ACP Session", "build", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}

	reqNDJSON := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"authenticate","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"session/list","params":{}}`,
		`{"jsonrpc":"2.0","id":4,"method":"session/set_mode","params":{"sessionId":"` + ses.ID + `","modeId":"plan"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"session/fork","params":{"sessionId":"` + ses.ID + `"}}`,
		`{"jsonrpc":"2.0","id":6,"method":"session/close","params":{"sessionId":"` + ses.ID + `"}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := ServeRW(context.Background(), ep, strings.NewReader(reqNDJSON), &out); err != nil {
		t.Fatalf("ServeRW failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 JSON-RPC responses, got %d:\n%s", len(lines), out.String())
	}
	var forkResp map[string]any
	_ = json.Unmarshal([]byte(lines[4]), &forkResp)
	resObj, _ := forkResp["result"].(map[string]any)
	if forkedID, _ := resObj["sessionId"].(string); forkedID == "" {
		t.Fatalf("expected forked sessionId in response 5, got %s", lines[4])
	}
}
