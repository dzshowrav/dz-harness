package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/dzshowrav/dz-harness/internal/paths"
)

const CLISchemaURL = "https://opencode.ai/v2/cli.json"

// CLIConfig mirrors ~/.config/opencode/cli.json.
type CLIConfig map[string]any

// LoadCLIConfig reads cli.json and overlays OPENCODE_CLI_CONFIG_CONTENT if set.
func LoadCLIConfig(g paths.Global) (CLIConfig, string, error) {
	p := filepath.Join(g.Config, "cli.json")
	merged := CLIConfig{}

	data, err := os.ReadFile(p)
	if err == nil {
		var disk map[string]any
		if err := ParseJSONC(data, &disk); err != nil {
			return nil, p, errors.New("Invalid CLI config")
		}
		merged = mergeMaps(merged, disk)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, p, err
	}

	if envContent := os.Getenv("OPENCODE_CLI_CONFIG_CONTENT"); envContent != "" {
		var overlay map[string]any
		if err := ParseJSONC([]byte(envContent), &overlay); err == nil {
			merged = mergeMaps(merged, overlay)
		}
	}
	return merged, p, nil
}

// SaveCLIConfig writes cli.json atomically.
func SaveCLIConfig(p string, cfg CLIConfig) error {
	if _, ok := cfg["$schema"]; !ok {
		cfg["$schema"] = CLISchemaURL
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func mergeMaps(base, overlay map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(overlay))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range overlay {
		if existingMap, ok1 := out[k].(map[string]any); ok1 {
			if nextMap, ok2 := v.(map[string]any); ok2 {
				out[k] = mergeMaps(existingMap, nextMap)
				continue
			}
		}
		out[k] = v
	}
	return out
}
