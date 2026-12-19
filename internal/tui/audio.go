package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/dzshowrav/dz-harness/internal/assets"
)

var (
	audioExtractOnce sync.Once
	audioDirPath     string
	audioPlayerOnce  sync.Once
	audioPlayerBin   string
	audioPlayerArgs  []string
)

var soundCueFiles = map[string]string{
	"ready":      "audio/yup-01-30ecpeh9.mp3",
	"error":      "audio/nope-03-2z8weyjw.mp3",
	"permission": "audio/bip-bop-01-ga21wr3r.mp3",
	"question":   "audio/bip-bop-03-kgfd4rq4.mp3",
	"tool":       "audio/staplebops-06-rz29m246.mp3",
}

func resolveAudioPlayer() (string, []string) {
	audioPlayerOnce.Do(func() {
		candidates := []struct {
			bin  string
			args []string
		}{
			{"termux-media-player", []string{"play"}},
			{"mpv", []string{"--no-video", "--really-quiet"}},
			{"ffplay", []string{"-nodisp", "-autoexit", "-loglevel", "quiet"}},
			{"play", []string{"-q"}},
		}
		for _, c := range candidates {
			if p, err := exec.LookPath(c.bin); err == nil {
				audioPlayerBin = p
				audioPlayerArgs = c.args
				return
			}
		}
	})
	return audioPlayerBin, audioPlayerArgs
}

func ensureAudioExtracted() string {
	audioExtractOnce.Do(func() {
		dir := filepath.Join(os.TempDir(), "dz-harness-audio")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return
		}
		for _, rel := range soundCueFiles {
			data, err := assets.Embedded.ReadFile(rel)
			if err != nil {
				continue
			}
			dst := filepath.Join(dir, filepath.Base(rel))
			if _, err := os.Stat(dst); os.IsNotExist(err) {
				_ = os.WriteFile(dst, data, 0o644)
			}
		}
		audioDirPath = dir
	})
	return audioDirPath
}

// playSoundCue plays an embedded audio cue asynchronously on supported Termux/Linux players.
// Missing players fail silently and never block the TUI.
func playSoundCue(kind string) {
	rel, ok := soundCueFiles[kind]
	if !ok {
		return
	}
	bin, baseArgs := resolveAudioPlayer()
	if bin == "" {
		return
	}
	dir := ensureAudioExtracted()
	if dir == "" {
		return
	}
	fp := filepath.Join(dir, filepath.Base(rel))
	if _, err := os.Stat(fp); err != nil {
		return
	}
	go func() {
		args := append(append([]string{}, baseArgs...), fp)
		cmd := exec.Command(bin, args...)
		_ = cmd.Run()
	}()
}
