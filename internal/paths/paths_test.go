package paths

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsolatedPathsAndLegacyMigration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DZ_HARNESS_TEST_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("DZ_HARNESS_CONFIG_DIR", "")
	t.Setenv("DZ_HARNESS_DB", "")

	// Seed legacy ~/.local/share/opencode/opencode.db + ~/.config/opencode/cli.json
	legacyData := filepath.Join(home, ".local", "share", "opencode")
	legacyCfg := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(legacyData, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legacyCfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyData, "opencode.db"), []byte("sqlite-legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyCfg, "cli.json"), []byte(`{"theme":"nord"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyCfg, "opencode.json"), []byte(`{"provider":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	g, err := Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(g.Data, filepath.Join(".local", "share", "dz-harness")) {
		t.Fatalf("expected isolated data dir, got %s", g.Data)
	}
	if !strings.HasSuffix(g.Config, filepath.Join(".config", "dz-harness")) {
		t.Fatalf("expected isolated config dir, got %s", g.Config)
	}
	if filepath.Base(g.DB) != "dz-harness.db" {
		t.Fatalf("expected dz-harness.db, got %s", g.DB)
	}

	// Verify copied into dz-harness namespace while legacy opencode files remain untouched
	gotDB, err := os.ReadFile(g.DB)
	if err != nil || string(gotDB) != "sqlite-legacy" {
		t.Fatalf("expected DB migrated non-destructively, got %q err=%v", string(gotDB), err)
	}
	if _, err := os.Stat(filepath.Join(g.Config, "cli.json")); err != nil {
		t.Fatalf("expected cli.json migrated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(g.Config, "dz-harness.json")); err != nil {
		t.Fatalf("expected opencode.json migrated to dz-harness.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacyData, "opencode.db")); err != nil {
		t.Fatalf("expected original opencode.db kept untouched: %v", err)
	}
}
