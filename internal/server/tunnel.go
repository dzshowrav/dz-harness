package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/dzshowrav/dz-harness/internal/paths"
)

// TunnelState tracks a managed background cloudflared tunnel process.
type TunnelState struct {
	PID       int    `json:"pid"`
	URL       string `json:"url"`
	LocalURL  string `json:"localUrl"`
	LogPath   string `json:"logPath,omitempty"`
	StartedAt int64  `json:"startedAt"`
}

// TunnelStatePath returns the path to the persisted tunnel state JSON file.
func TunnelStatePath(g paths.Global) string {
	return filepath.Join(g.State, "tunnel.json")
}

// ReadTunnelState loads the persisted tunnel state if present.
func ReadTunnelState(g paths.Global) (*TunnelState, error) {
	raw, err := os.ReadFile(TunnelStatePath(g))
	if err != nil {
		return nil, err
	}
	var st TunnelState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// IsTunnelAlive reports whether the recorded tunnel PID is currently running.
func IsTunnelAlive(st *TunnelState) bool {
	if st == nil || st.PID <= 0 {
		return false
	}
	proc, err := os.FindProcess(st.PID)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// SaveTunnelState writes tunnel metadata atomically into g.State.
func SaveTunnelState(g paths.Global, st *TunnelState) error {
	if err := os.MkdirAll(g.State, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(TunnelStatePath(g), b, 0o600)
}

// StopTunnel terminates a managed cloudflared tunnel process and removes tunnel.json.
func StopTunnel(g paths.Global) error {
	st, err := ReadTunnelState(g)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if IsTunnelAlive(st) {
		if proc, err := os.FindProcess(st.PID); err == nil {
			_ = proc.Signal(syscall.SIGTERM)
			for i := 0; i < 20; i++ {
				if proc.Signal(syscall.Signal(0)) != nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if proc.Signal(syscall.Signal(0)) == nil {
				_ = proc.Kill()
			}
		}
	}
	_ = os.Remove(TunnelStatePath(g))
	return nil
}

// EnsureTunnel reuses an alive cloudflared tunnel for localURL or launches a detached managed one.
func EnsureTunnel(g paths.Global, localURL string) (*TunnelState, bool, error) {
	if existing, err := ReadTunnelState(g); err == nil && IsTunnelAlive(existing) && existing.LocalURL == localURL && existing.URL != "" {
		return existing, true, nil
	}
	_ = StopTunnel(g)

	bin, err := exec.LookPath("cloudflared")
	if err != nil {
		return nil, false, fmt.Errorf("cloudflared not found in PATH")
	}
	if err := os.MkdirAll(g.State, 0o700); err != nil {
		return nil, false, err
	}
	logPath := filepath.Join(g.State, "tunnel.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, false, err
	}
	cmd := exec.Command(bin, "tunnel", "--url", localURL)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, false, err
	}
	pid := cmd.Process.Pid
	_ = logFile.Close()
	_ = cmd.Process.Release()

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		data, _ := os.ReadFile(logPath)
		for _, tok := range strings.Fields(string(data)) {
			if strings.HasPrefix(tok, "https://") && strings.Contains(tok, ".trycloudflare.com") {
				u := strings.TrimRight(tok, "|,.)")
				st := &TunnelState{
					PID:       pid,
					URL:       u,
					LocalURL:  localURL,
					LogPath:   logPath,
					StartedAt: time.Now().UnixMilli(),
				}
				_ = SaveTunnelState(g, st)
				return st, false, nil
			}
		}
		if proc, err := os.FindProcess(pid); err == nil && proc.Signal(syscall.Signal(0)) != nil {
			return nil, false, fmt.Errorf("cloudflared exited early (see %s)", logPath)
		}
		time.Sleep(200 * time.Millisecond)
	}
	if proc, err := os.FindProcess(pid); err == nil {
		_ = proc.Kill()
	}
	return nil, false, fmt.Errorf("timed out waiting for trycloudflare.com URL (see %s)", logPath)
}
