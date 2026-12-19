package snapshot

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func gitDir(dataDir, projectID, workDir string) string {
	key := strings.TrimSpace(projectID)
	if key == "" {
		sum := sha1.Sum([]byte(workDir))
		key = hex.EncodeToString(sum[:8])
	}
	return filepath.Join(dataDir, "snapshot", key)
}

func runGit(gdir, workDir string, args ...string) (string, error) {
	full := make([]string, 0, len(args)+4)
	full = append(full, "--git-dir", gdir)
	if workDir != "" {
		full = append(full, "--work-tree", workDir)
	}
	full = append(full, args...)
	cmd := exec.Command("git", full...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func ensureShadowRepo(gdir, workDir string) error {
	if _, err := os.Stat(filepath.Join(gdir, "HEAD")); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(gdir), 0o755); err != nil {
		return err
	}
	cmd := exec.Command("git", "init", "--bare", gdir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("snapshot init failed: %w: %s", err, string(out))
	}
	_, _ = runGit(gdir, "", "config", "core.autocrlf", "false")
	_, _ = runGit(gdir, "", "config", "core.quotepath", "false")
	_, _ = runGit(gdir, "", "config", "core.fsmonitor", "false")
	_ = workDir
	return nil
}

// Track captures the current workDir tree in an isolated shadow git repository and returns its tree hash.
func Track(dataDir, projectID, workDir string) (string, error) {
	if dataDir == "" || workDir == "" {
		return "", nil
	}
	info, err := os.Stat(workDir)
	if err != nil || !info.IsDir() {
		return "", err
	}
	gdir := gitDir(dataDir, projectID, workDir)
	if err := ensureShadowRepo(gdir, workDir); err != nil {
		return "", err
	}
	// Stage current tracked + untracked (excluding .git and node_modules/.dz-harness temp noise).
	if _, err := runGit(gdir, workDir, "add", "-A", "--", ".", ":(exclude).git"); err != nil {
		// Retry without pathspec exclude on older git versions if needed
		if _, err2 := runGit(gdir, workDir, "add", "-A"); err2 != nil {
			return "", fmt.Errorf("snapshot add: %w", err)
		}
	}
	hash, err := runGit(gdir, workDir, "write-tree")
	if err != nil {
		return "", fmt.Errorf("snapshot write-tree: %w: %s", err, hash)
	}
	return strings.TrimSpace(hash), nil
}

// Diff returns the unified diff and changed relative file paths between fromHash and the current workDir state.
func Diff(dataDir, projectID, workDir, fromHash string) (files []string, patch string, toHash string, err error) {
	if fromHash == "" {
		return nil, "", "", nil
	}
	toHash, err = Track(dataDir, projectID, workDir)
	if err != nil || toHash == "" || toHash == fromHash {
		return nil, "", toHash, err
	}
	gdir := gitDir(dataDir, projectID, workDir)
	namesOut, err := runGit(gdir, workDir, "diff-tree", "--no-commit-id", "--name-only", "-r", fromHash, toHash)
	if err == nil {
		for _, line := range strings.Split(strings.TrimSpace(namesOut), "\n") {
			if l := strings.TrimSpace(line); l != "" {
				files = append(files, l)
			}
		}
	}
	diffOut, err := runGit(gdir, workDir, "diff", "--no-color", fromHash, toHash)
	if err != nil {
		return files, "", toHash, err
	}
	return files, diffOut, toHash, nil
}

// Restore rolls back workDir files modified/created since targetHash to match targetHash exactly,
// leaving files outside the diff untouched.
func Restore(dataDir, projectID, workDir, targetHash string) ([]string, error) {
	if dataDir == "" || workDir == "" || targetHash == "" {
		return nil, nil
	}
	gdir := gitDir(dataDir, projectID, workDir)
	if err := ensureShadowRepo(gdir, workDir); err != nil {
		return nil, err
	}
	curHash, err := Track(dataDir, projectID, workDir)
	if err != nil {
		return nil, err
	}
	if curHash == targetHash {
		return nil, nil
	}

	// Inspect diff-tree entries: A/M/D/R/T statuses going from targetHash -> curHash.
	// Anything A (added after targetHash) must be deleted; anything M/D/T must be checked out from targetHash.
	statusOut, err := runGit(gdir, workDir, "diff-tree", "--no-commit-id", "--name-status", "-r", "-z", targetHash, curHash)
	if err != nil {
		return nil, fmt.Errorf("snapshot diff-tree: %w: %s", err, statusOut)
	}
	tokens := strings.Split(statusOut, "\x00")
	var changed []string
	var toDelete []string
	var toCheckout []string

	for i := 0; i < len(tokens); i++ {
		st := tokens[i]
		if st == "" {
			continue
		}
		if strings.HasPrefix(st, "R") || strings.HasPrefix(st, "C") {
			if i+2 >= len(tokens) {
				break
			}
			oldPath := tokens[i+1]
			newPath := tokens[i+2]
			i += 2
			changed = append(changed, oldPath, newPath)
			toCheckout = append(toCheckout, oldPath)
			if strings.HasPrefix(st, "R") {
				toDelete = append(toDelete, newPath)
			}
			continue
		}
		if i+1 >= len(tokens) {
			break
		}
		path := tokens[i+1]
		i++
		if path == "" {
			continue
		}
		changed = append(changed, path)
		switch st[0] {
		case 'A':
			toDelete = append(toDelete, path)
		default:
			toCheckout = append(toCheckout, path)
		}
	}

	if _, err := runGit(gdir, workDir, "read-tree", targetHash); err != nil {
		return nil, fmt.Errorf("snapshot read-tree: %w", err)
	}
	if len(toCheckout) > 0 {
		args := append([]string{"checkout-index", "-f", "--"}, toCheckout...)
		if out, err := runGit(gdir, workDir, args...); err != nil {
			return nil, fmt.Errorf("snapshot checkout-index: %w: %s", err, out)
		}
	}
	for _, rel := range toDelete {
		abs := filepath.Join(workDir, filepath.FromSlash(rel))
		_ = os.Remove(abs)
		// Prune empty newly-created parent dirs up to workDir
		parent := filepath.Dir(abs)
		for parent != workDir && strings.HasPrefix(parent, workDir+string(filepath.Separator)) {
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) > 0 {
				break
			}
			_ = os.Remove(parent)
			parent = filepath.Dir(parent)
		}
	}
	return changed, nil
}
