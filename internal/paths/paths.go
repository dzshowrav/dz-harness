package paths

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/version"
)

const appName = "opencode"

// Global holds all resolved global paths matching OpenCode's Global.Service order.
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
	home := os.Getenv("OPENCODE_TEST_HOME")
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
	if override := os.Getenv("OPENCODE_CONFIG_DIR"); override != "" {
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
	return g, nil
}

// DatabasePath resolves the SQLite database path from OPENCODE_DB, channel, and data dir.
func DatabasePath(dataDir string) string {
	filename := os.Getenv("OPENCODE_DB")
	if filename == "" {
		ch := version.Channel
		disableCh := strings.ToLower(os.Getenv("OPENCODE_DISABLE_CHANNEL_DB"))
		if ch == "latest" || ch == "dev" || ch == "beta" || ch == "next" || ch == "prod" ||
			disableCh == "1" || disableCh == "true" {
			filename = "opencode.db"
		} else {
			filename = "opencode-" + channelSanitizeRe.ReplaceAllString(ch, "-") + ".db"
		}
	}
	if filename == ":memory:" {
		return filename
	}
	return filepath.Join(dataDir, filename)
}

// OrderedEntries returns path entries in the exact order printed by `opencode debug paths`.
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
