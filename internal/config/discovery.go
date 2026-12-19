package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/paths"
)

// ConfigNames lists config filenames in priority order (jsonc overrides json).
var ConfigNames = []string{"dz-harness.json", "dz-harness.jsonc", "opencode.json", "opencode.jsonc"}

// SourceEntry mirrors the /api/config response items (`directory` or `document`).
type SourceEntry struct {
	Type   string         `json:"type"`
	Path   string         `json:"path,omitempty"`
	Info   map[string]any `json:"info,omitempty"`
	Source string         `json:"source,omitempty"`
}

// SystemDirectory returns the platform-managed system config directory.
func SystemDirectory() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/dz-harness"
	case "windows":
		winDir := os.Getenv("WINDIR")
		if winDir == "" {
			winDir = `C:\Windows`
		}
		vol := filepath.VolumeName(winDir)
		if vol == "" {
			vol = "C:"
		}
		return filepath.Join(vol+string(filepath.Separator), "ProgramData", "dz-harness")
	default:
		return "/etc/dz-harness"
	}
}

var (
	envSubRe  = regexp.MustCompile(`\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)
	fileSubRe = regexp.MustCompile(`\{file:([^}]+)\}`)
)

// SubstituteVariables expands {env:NAME} and {file:PATH} tokens in config text.
func SubstituteVariables(text, baseDir string) string {
	res := envSubRe.ReplaceAllStringFunc(text, func(match string) string {
		sub := envSubRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		return os.Getenv(sub[1])
	})
	res = fileSubRe.ReplaceAllStringFunc(res, func(match string) string {
		sub := fileSubRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		target := strings.TrimSpace(sub[1])
		if strings.HasPrefix(target, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				target = filepath.Join(home, target[2:])
			}
		} else if !filepath.IsAbs(target) && baseDir != "" {
			target = filepath.Join(baseDir, target)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			return ""
		}
		// JSON-escape string content safely when embedded in JSON string literals.
		b, _ := json.Marshal(strings.TrimRight(string(data), "\r\n"))
		if len(b) >= 2 {
			return string(b[1 : len(b)-1])
		}
		return ""
	})
	return res
}

func isTruthy(v string) bool {
	return v == "1" || strings.EqualFold(v, "true")
}

// DiscoverConfigEntries resolves config sources in OpenCode's exact precedence order:
// system -> global -> OPENCODE_CONFIG (explicit) -> project ancestors (opencode.json, opencode.jsonc, .opencode/) -> OPENCODE_CONFIG_CONTENT.
func DiscoverConfigEntries(g paths.Global, directory string) []SourceEntry {
	var entries []SourceEntry

	sysDir := SystemDirectory()
	if info, err := os.Stat(sysDir); err == nil && info.IsDir() {
		entries = append(entries, loadDirEntries(sysDir)...)
	}

	globalDir := g.Config
	if info, err := os.Stat(globalDir); err == nil && info.IsDir() {
		dirEntries := loadDirEntries(globalDir)
		if len(dirEntries) > 0 {
			entries = append(entries, dirEntries...)
		} else {
			entries = append(entries, SourceEntry{Type: "directory", Path: globalDir})
		}
	}

	if explicit := os.Getenv("DZ_HARNESS_CONFIG"); explicit != "" {
		if entry, ok := loadFileEntry(explicit); ok {
			entries = append(entries, entry)
		}
	}

	disableProject := isTruthy(os.Getenv("DZ_HARNESS_CONFIG_PROJECT_DISABLE")) || isTruthy(os.Getenv("DZ_HARNESS_DISABLE_PROJECT_CONFIG"))
	if !disableProject && directory != "" {
		ancestors := walkUpDirs(directory)
		// Reverse so root-most ancestor comes first and closest project directory wins.
		for i := len(ancestors) - 1; i >= 0; i-- {
			dir := ancestors[i]
			if samePath(dir, globalDir) || samePath(dir, sysDir) {
				continue
			}
			for _, name := range ConfigNames {
				p := filepath.Join(dir, name)
				if entry, ok := loadFileEntry(p); ok {
					entries = append(entries, entry)
				}
			}
			dotDZ := filepath.Join(dir, ".dz-harness")
			if st, err := os.Stat(dotDZ); err == nil && st.IsDir() {
				entries = append(entries, loadDirEntries(dotDZ)...)
			}
			dotOpencode := filepath.Join(dir, ".opencode")
			if st, err := os.Stat(dotOpencode); err == nil && st.IsDir() {
				entries = append(entries, loadDirEntries(dotOpencode)...)
			}
		}
	}

	if content := os.Getenv("DZ_HARNESS_CONFIG_CONTENT"); content != "" {
		var parsed map[string]any
		sub := SubstituteVariables(content, directory)
		if err := ParseJSONC([]byte(sub), &parsed); err == nil && parsed != nil {
			entries = append(entries, SourceEntry{
				Type:   "document",
				Source: "DZ_HARNESS_CONFIG_CONTENT",
				Info:   parsed,
			})
		}
	}

	return entries
}

// MergedConfig returns the merged config map across all discovered entries.
func MergedConfig(g paths.Global, directory string) map[string]any {
	merged := map[string]any{}
	for _, e := range DiscoverConfigEntries(g, directory) {
		if e.Info != nil {
			merged = mergeMaps(merged, e.Info)
		}
	}
	return merged
}

func loadDirEntries(dir string) []SourceEntry {
	var out []SourceEntry
	for _, name := range ConfigNames {
		p := filepath.Join(dir, name)
		if entry, ok := loadFileEntry(p); ok {
			out = append(out, entry)
		}
	}
	return out
}

func loadFileEntry(p string) (SourceEntry, bool) {
	data, err := os.ReadFile(p)
	if err != nil {
		return SourceEntry{}, false
	}
	sub := SubstituteVariables(string(data), filepath.Dir(p))
	var parsed map[string]any
	if err := ParseJSONC([]byte(sub), &parsed); err != nil || parsed == nil {
		return SourceEntry{}, false
	}
	return SourceEntry{
		Type: "document",
		Path: p,
		Info: parsed,
	}, true
}

func walkUpDirs(start string) []string {
	abs, err := filepath.Abs(start)
	if err != nil {
		return nil
	}
	var dirs []string
	cur := abs
	for {
		dirs = append(dirs, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return dirs
}

func samePath(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA == nil && errB == nil {
		return ra == rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}
