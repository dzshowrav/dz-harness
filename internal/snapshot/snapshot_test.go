package snapshot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrackDiffAndRestore(t *testing.T) {
	dataDir := t.TempDir()
	workDir := t.TempDir()

	// Seed initial workspace files
	keepPath := filepath.Join(workDir, "keep.txt")
	if err := os.WriteFile(keepPath, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t0, err := Track(dataDir, "proj_test", workDir)
	if err != nil || t0 == "" {
		t.Fatalf("Track t0 failed: hash=%q err=%v", t0, err)
	}

	// Simulate an edit + newly added nested file + deleted file in a turn
	if err := os.WriteFile(keepPath, []byte("v2-mutated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	newFile := filepath.Join(workDir, "sub", "created.txt")
	if err := os.MkdirAll(filepath.Dir(newFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("brand new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, patch, t1, err := Diff(dataDir, "proj_test", workDir, t0)
	if err != nil || t1 == "" || len(files) != 2 || patch == "" {
		t.Fatalf("Diff unexpected: files=%v patchLen=%d t1=%q err=%v", files, len(patch), t1, err)
	}

	// Undo: restore back to t0
	restored, err := Restore(dataDir, "proj_test", workDir, t0)
	if err != nil || len(restored) != 2 {
		t.Fatalf("Restore undo failed: restored=%v err=%v", restored, err)
	}
	got, _ := os.ReadFile(keepPath)
	if string(got) != "v1\n" {
		t.Fatalf("expected keep.txt reverted to v1, got %q", string(got))
	}
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Fatalf("expected created file removed on undo, stat err=%v", err)
	}

	// Redo: restore forward to t1
	if _, err := Restore(dataDir, "proj_test", workDir, t1); err != nil {
		t.Fatalf("Restore redo failed: %v", err)
	}
	gotRedo, _ := os.ReadFile(keepPath)
	gotNew, _ := os.ReadFile(newFile)
	if string(gotRedo) != "v2-mutated\n" || string(gotNew) != "brand new\n" {
		t.Fatalf("expected redo to restore edits, got keep=%q new=%q", string(gotRedo), string(gotNew))
	}
}
