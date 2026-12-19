package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Sandbox enforces access strictly inside allowed directories using EvalSymlinks.
type Sandbox struct {
	AllowedDirs []string
}

// NewSandbox creates a symlink-safe filesystem sandbox rooted at allowedDirs.
func NewSandbox(allowedDirs ...string) *Sandbox {
	seen := map[string]bool{}
	clean := make([]string, 0, len(allowedDirs))
	for _, d := range allowedDirs {
		if strings.TrimSpace(d) == "" {
			continue
		}
		abs, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			abs = real
		}
		if !seen[abs] {
			seen[abs] = true
			clean = append(clean, abs)
		}
	}
	if len(clean) == 0 {
		if wd, err := os.Getwd(); err == nil {
			if real, err := filepath.EvalSymlinks(wd); err == nil {
				wd = real
			}
			clean = append(clean, wd)
		}
	}
	return &Sandbox{AllowedDirs: clean}
}

func isWithin(baseDir, candidate string) bool {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && rel != "..")
}

// ResolveExisting validates a path that must already exist (or resolves via existing parent if allowed).
func (s *Sandbox) ResolvePath(raw string, mustExist bool) (string, error) {
	if strings.TrimSpace(raw) == "" {
		if len(s.AllowedDirs) > 0 {
			return s.AllowedDirs[0], nil
		}
		return "", fmt.Errorf("path is required")
	}
	cand := raw
	if !filepath.IsAbs(cand) && len(s.AllowedDirs) > 0 {
		cand = filepath.Join(s.AllowedDirs[0], cand)
	}
	abs, err := filepath.Abs(cand)
	if err != nil {
		return "", err
	}

	realPath, statErr := filepath.EvalSymlinks(abs)
	if statErr != nil {
		if mustExist {
			return "", statErr
		}
		// Walk up to the nearest existing ancestor and evaluate symlinks on it.
		cur := abs
		var tail []string
		for {
			parent := filepath.Dir(cur)
			tail = append([]string{filepath.Base(cur)}, tail...)
			if parent == cur {
				return "", fmt.Errorf("access denied - path outside allowed directories: %s", raw)
			}
			if rp, err := filepath.EvalSymlinks(parent); err == nil {
				realPath = filepath.Join(append([]string{rp}, tail...)...)
				break
			}
			cur = parent
		}
	}

	for _, allowed := range s.AllowedDirs {
		if isWithin(allowed, realPath) {
			return realPath, nil
		}
	}
	return "", fmt.Errorf("access denied - path outside allowed directories: %s", raw)
}
