package server

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/dzshowrav/dz-harness/internal/db"
)

// FileChangeEvent represents a detected filesystem modification emitted on /api/fs/watch.
type FileChangeEvent struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"` // "created", "modified", "deleted"
	Timestamp int64  `json:"timestamp"`
}

// snapshotDir captures file mtimes+sizes while skipping heavy vendor/git folders (Termux & FUSE safe).
func snapshotDir(root string, maxFiles int) map[string]int64 {
	snap := make(map[string]int64)
	count := 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "vendor" || name == ".cache" {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := os.Stat(p)
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			rel = p
		}
		snap[rel] = info.ModTime().UnixNano() ^ info.Size()
		count++
		if maxFiles > 0 && count >= maxFiles {
			return fs.SkipAll
		}
		return nil
	})
	return snap
}

// watchDirectory polls root until ctx is cancelled, calling onChange on detected file updates.
func watchDirectory(ctx context.Context, root string, interval time.Duration, onChange func(FileChangeEvent)) {
	if interval <= 0 {
		interval = 1200 * time.Millisecond
	}
	prev := snapshotDir(root, 1500)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			curr := snapshotDir(root, 1500)
			now := time.Now().UnixMilli()
			for rel, sig := range curr {
				old, existed := prev[rel]
				if !existed {
					onChange(FileChangeEvent{Path: rel, Kind: "created", Timestamp: now})
				} else if old != sig {
					onChange(FileChangeEvent{Path: rel, Kind: "modified", Timestamp: now})
				}
			}
			for rel := range prev {
				if _, still := curr[rel]; !still {
					onChange(FileChangeEvent{Path: rel, Kind: "deleted", Timestamp: now})
				}
			}
			prev = curr
		}
	}
}

func (s *Server) publishFileChange(dir string, ev FileChangeEvent) {
	s.publish(Event{
		Type:     "file.watcher.updated",
		Location: &db.LocationRef{Directory: dir},
		Data: map[string]any{
			"path":      ev.Path,
			"kind":      ev.Kind,
			"timestamp": ev.Timestamp,
		},
	})
}
