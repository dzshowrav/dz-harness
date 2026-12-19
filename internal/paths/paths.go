package paths

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/version"
)

const appName = "dz-harness"

// Global holds all resolved global paths isolated under the dz-harness namespace.
type Global struct {
	Home   string
	Data   string
	Cache  string
	Config string
	State  string
	Tmp    string
	Bin    string
	Log    string
	Repos  string
	DB     string
}

var channelSanitizeRe = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// Resolve computes all global paths and ensures directories exist.
func Resolve() (Global, error) {
	home := os.Getenv("DZ_HARNESS_TEST_HOME")
	isTest := home != ""
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			home = os.Getenv("HOME")
		} else {
			home = h
		}
	}

	xdgOr := func(envKey, fallbackRel string) string {
		if v := os.Getenv(envKey); v != "" {
			return v
		}
		if home != "" {
			return filepath.Join(home, fallbackRel)
		}
		return filepath.Join(os.TempDir(), fallbackRel)
	}

	data := filepath.Join(xdgOr("XDG_DATA_HOME", filepath.Join(".local", "share")), appName)
	cache := filepath.Join(xdgOr("XDG_CACHE_HOME", ".cache"), appName)
	config := filepath.Join(xdgOr("XDG_CONFIG_HOME", ".config"), appName)
	if override := os.Getenv("DZ_HARNESS_CONFIG_DIR"); override != "" {
		config = override
	}
	state := filepath.Join(xdgOr("XDG_STATE_HOME", filepath.Join(".local", "state")), appName)
	tmpDir := filepath.Join(os.TempDir(), appName)

	g := Global{
		Home:   home,
		Data:   data,
		Cache:  cache,
		Config: config,
		State:  state,
		Tmp:    tmpDir,
		Bin:    filepath.Join(cache, "bin"),
		Log:    filepath.Join(data, "log"),
		Repos:  filepath.Join(data, "repos"),
	}

	for _, dir := range []string{g.Data, g.Config, g.State, g.Log, g.Bin, g.Repos, g.Tmp} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return g, err
		}
	}
	if realTmp, err := filepath.EvalSymlinks(g.Tmp); err == nil {
		g.Tmp = realTmp
	}
	g.DB = DatabasePath(g.Data)

	if !isTest && os.Getenv("XDG_DATA_HOME") == "" && os.Getenv("DZ_HARNESS_DB") == "" {
		migrateLegacyOpencodeState(home, g)
	}
	return g, nil
}

// migrateLegacyOpencodeState performs a one-time non-destructive copy of legacy opencode DB & configs
// into ~/.local/share/dz-harness & ~/.config/dz-harness so upgrading to isolated paths loses no user data
// while leaving ~/.local/share/opencode & ~/.config/opencode clean for standalone opencode.
func migrateLegacyOpencodeState(home string, g Global) {
	if home == "" || g.DB == ":memory:" {
		return
	}
	marker := filepath.Join(g.Data, ".migrated-from-opencode")
	if _, err := os.Stat(marker); err == nil {
		return
	}
	if _, err := os.Stat(g.DB); err == nil {
		_ = os.WriteFile(marker, []byte("existing\n"), 0o644)
		return
	}

	legacyData := filepath.Join(home, ".local", "share", "opencode")
	legacyCfg := filepath.Join(home, ".config", "opencode")

	copied := false
	for _, dbName := range []string{"opencode.db", "dz-harness.db"} {
		srcDB := filepath.Join(legacyData, dbName)
		if info, err := os.Stat(srcDB); err == nil && !info.IsDir() {
			if copyFileIfMissing(srcDB, g.DB, 0o600) {
				copied = true
				for _, suf := range []string{"-wal", "-shm"} {
					copyFileIfMissing(srcDB+suf, g.DB+suf, 0o600)
				}
			}
			break
		}
	}
	copyFileIfMissing(filepath.Join(legacyData, "prompt-stash.json"), filepath.Join(g.Data, "prompt-stash.json"), 0o600)

	for _, pair := range [][2]string{
		{"cli.json", "cli.json"},
		{"opencode.json", "dz-harness.json"},
		{"opencode.jsonc", "dz-harness.jsonc"},
		{"dz-harness.json", "dz-harness.json"},
	} {
		if copyFileIfMissing(filepath.Join(legacyCfg, pair[0]), filepath.Join(g.Config, pair[1]), 0o600) {
			copied = true
		}
	}

	if copied {
		_ = os.WriteFile(marker, []byte("migrated\n"), 0o644)
	}
}

func copyFileIfMissing(src, dst string, mode os.FileMode) bool {
	if _, err := os.Stat(dst); err == nil {
		return false
	}
	in, err := os.Open(src)
	if err != nil {
		return false
	}
	defer in.Close()
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return false
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		return false
	}
	return true
}

// DatabasePath resolves the SQLite database path from DZ_HARNESS_DB, channel, and data dir.
func DatabasePath(dataDir string) string {
	filename := os.Getenv("DZ_HARNESS_DB")
	if filename == "" {
		ch := version.Channel
		disableCh := strings.ToLower(os.Getenv("DZ_HARNESS_DISABLE_CHANNEL_DB"))
		if ch == "latest" || ch == "dev" || ch == "beta" || ch == "next" || ch == "prod" ||
			disableCh == "1" || disableCh == "true" {
			filename = "dz-harness.db"
		} else {
			filename = "dz-harness-" + channelSanitizeRe.ReplaceAllString(ch, "-") + ".db"
		}
	}
	if filename == ":memory:" {
		return filename
	}
	return filepath.Join(dataDir, filename)
}

// OrderedEntries returns path entries in `dz-harness debug paths` order.
func (g Global) OrderedEntries() [][2]string {
	return [][2]string{
		{"home", g.Home},
		{"data", g.Data},
		{"cache", g.Cache},
		{"config", g.Config},
		{"state", g.State},
		{"tmp", g.Tmp},
		{"bin", g.Bin},
		{"log", g.Log},
		{"repos", g.Repos},
		{"db", g.DB},
	}
}

// Lookup returns a single named path and whether it exists.
func (g Global) Lookup(name string) (string, bool) {
	for _, entry := range g.OrderedEntries() {
		if entry[0] == name {
			return entry[1], true
		}
	}
	return "", false
}
