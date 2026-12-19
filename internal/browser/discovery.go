package browser

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// IsTermux reports whether we are running inside Android Termux.
func IsTermux() bool {
	if strings.Contains(os.Getenv("PREFIX"), "com.termux") {
		return true
	}
	if _, err := os.Stat("/data/data/com.termux/files/usr/bin/pkg"); err == nil {
		return true
	}
	return false
}

// FindChromium locates an installed Chromium/Chrome executable usable with CDP.
// Note: avoids infinite-recursion shell shims by checking real ELF/non-missing targets.
func FindChromium() (string, bool) {
	candidates := []string{}
	if v := strings.TrimSpace(os.Getenv("CHROMIUM_PATH")); v != "" {
		candidates = append(candidates, v)
	}
	candidates = append(candidates,
		"/data/data/com.termux/files/usr/bin/chromium-browser",
		"/data/data/com.termux/files/usr/bin/chromium",
	)
	for _, name := range []string{"chromium-browser", "chromium", "google-chrome", "google-chrome-stable", "brave-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			candidates = append(candidates, p)
		}
	}
	for _, p := range candidates {
		if p == "" {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		return p, true
	}

	// Only inspect ms-playwright wrappers if their underlying target actually exists.
	home, _ := os.UserHomeDir()
	if home != "" {
		matches, _ := filepath.Glob(filepath.Join(home, ".cache", "ms-playwright", "chromium*", "chrome-linux", "*"))
		for _, m := range matches {
			base := filepath.Base(m)
			if base != "chrome" && base != "headless_shell" {
				continue
			}
			data, err := os.ReadFile(m)
			if err != nil {
				continue
			}
			// If it's a wrapper script referencing an uninstalled binary, skip it.
			if strings.HasPrefix(string(data), "#!") {
				if strings.Contains(string(data), "chromium-browser") {
					if _, err := os.Stat("/data/data/com.termux/files/usr/bin/chromium-browser"); err != nil {
						continue
					}
				}
			}
			return m, true
		}
	}
	return "", false
}

// InstallChromium installs Chromium via Termux `pkg` (or reports instructions on other OSes).
func InstallChromium(ctx context.Context, out io.Writer) error {
	if p, ok := FindChromium(); ok {
		fmt.Fprintf(out, "Chromium is already installed at %s\n", p)
		return nil
	}
	if !IsTermux() {
		return fmt.Errorf("automatic setup currently targets Termux; on desktop Linux install chromium/google-chrome via your package manager")
	}
	pkgBin, err := exec.LookPath("pkg")
	if err != nil {
		pkgBin = "/data/data/com.termux/files/usr/bin/pkg"
	}
	steps := [][]string{
		{pkgBin, "update", "-y"},
		{pkgBin, "install", "-y", "-o", "Dpkg::Options::=--force-confold", "x11-repo"},
		{pkgBin, "update", "-y"},
		{pkgBin, "install", "-y", "-o", "Dpkg::Options::=--force-confold", "chromium"},
	}
	for _, argv := range steps {
		fmt.Fprintf(out, "[DZ HARNESS] Running: %s\n", strings.Join(argv, " "))
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		cmd.Stdout = out
		cmd.Stderr = out
		if err := cmd.Run(); err != nil {
			// Initial pkg update may warn before repo sync; don't hard-fail on update step alone.
			if argv[1] == "update" {
				continue
			}
			return fmt.Errorf("%s failed: %w", strings.Join(argv, " "), err)
		}
	}
	if p, ok := FindChromium(); ok {
		fmt.Fprintf(out, "[DZ HARNESS] Chromium ready at %s\n", p)
		return nil
	}
	return fmt.Errorf("chromium installation finished but binary was not found in PATH")
}
