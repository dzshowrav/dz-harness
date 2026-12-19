package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/dzshowrav/dz-harness/internal/paths"
)

var validProviderIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// CustomProviderSpec represents a user-defined LLM provider saved in opencode.json.
type CustomProviderSpec struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	BaseURL string   `json:"baseURL"`
	APIKey  string   `json:"apiKey,omitempty"`
	HasKey  bool     `json:"hasKey,omitempty"`
	Wire    string   `json:"wire,omitempty"` // "openai" (default), "anthropic", "gemini"
	Models  []string `json:"models,omitempty"`
	Custom  bool     `json:"custom,omitempty"`
}

// SaveCustomProvider writes or updates a custom provider under `provider.<id>` in global opencode.json.
func SaveCustomProvider(g paths.Global, spec CustomProviderSpec) (CustomProviderSpec, error) {
	id := strings.ToLower(strings.TrimSpace(spec.ID))
	if id == "" || !validProviderIDRe.MatchString(id) {
		return spec, errors.New("provider ID must start with a letter/number and contain only a-z, 0-9, '.', '_', '-'")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(spec.BaseURL), "/")
	if baseURL == "" || (!strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://")) {
		return spec, errors.New("baseURL must start with http:// or https://")
	}
	wire := strings.ToLower(strings.TrimSpace(spec.Wire))
	switch wire {
	case "", "openai":
		wire = "openai"
	case "anthropic", "gemini":
	default:
		return spec, errors.New("wire must be one of: openai, anthropic, gemini")
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = id
	}
	var modelsClean []string
	seen := map[string]bool{}
	for _, m := range spec.Models {
		mid := strings.TrimSpace(m)
		if mid != "" && !seen[mid] {
			seen[mid] = true
			modelsClean = append(modelsClean, mid)
		}
	}

	p := filepath.Join(g.Config, "dz-harness.json")
	root := map[string]any{}
	if data, err := os.ReadFile(p); err == nil {
		if err := ParseJSONC(data, &root); err != nil {
			return spec, err
		}
	}
	provs, _ := root["provider"].(map[string]any)
	if provs == nil {
		provs = map[string]any{}
	}

	opts := map[string]any{
		"baseURL": baseURL,
		"wire":    wire,
	}
	// Preserve existing key if caller didn't supply a replacement.
	apiKey := strings.TrimSpace(spec.APIKey)
	if apiKey == "" {
		if prev, ok := provs[id].(map[string]any); ok {
			if prevOpts, ok := prev["options"].(map[string]any); ok {
				if prevKey, ok := prevOpts["apiKey"].(string); ok {
					apiKey = prevKey
				}
			}
		}
	}
	if apiKey != "" {
		opts["apiKey"] = apiKey
	}

	modelsMap := map[string]any{}
	for _, mid := range modelsClean {
		modelsMap[mid] = map[string]any{
			"id":   mid,
			"name": mid,
			"free": strings.Contains(baseURL, "127.0.0.1") || strings.Contains(baseURL, "localhost"),
		}
	}

	provs[id] = map[string]any{
		"name":    name,
		"api":     baseURL,
		"wire":    wire,
		"custom":  true,
		"options": opts,
		"models":  modelsMap,
	}
	root["provider"] = provs

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return spec, err
	}
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return spec, err
	}
	if err := os.WriteFile(p, append(b, '\n'), 0o600); err != nil {
		return spec, err
	}

	return CustomProviderSpec{
		ID:      id,
		Name:    name,
		BaseURL: baseURL,
		HasKey:  apiKey != "",
		Wire:    wire,
		Models:  modelsClean,
		Custom:  true,
	}, nil
}

// DeleteCustomProvider removes `provider.<id>` from global opencode.json.
func DeleteCustomProvider(g paths.Global, id string) (bool, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	p := filepath.Join(g.Config, "dz-harness.json")
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	root := map[string]any{}
	if err := ParseJSONC(data, &root); err != nil {
		return false, err
	}
	provs, _ := root["provider"].(map[string]any)
	if provs == nil {
		return false, nil
	}
	if _, ok := provs[id]; !ok {
		return false, nil
	}
	delete(provs, id)
	root["provider"] = provs
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(p, append(b, '\n'), 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// ListCustomProviders extracts user-configured providers from merged config (secrets redacted).
func ListCustomProviders(cfg map[string]any) []CustomProviderSpec {
	provs, _ := cfg["provider"].(map[string]any)
	if len(provs) == 0 {
		return []CustomProviderSpec{}
	}
	out := make([]CustomProviderSpec, 0, len(provs))
	for id, raw := range provs {
		pm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		isCustom, _ := pm["custom"].(bool)
		opts, _ := pm["options"].(map[string]any)
		baseURL, _ := pm["api"].(string)
		if baseURL == "" && opts != nil {
			baseURL, _ = opts["baseURL"].(string)
		}
		if !isCustom && baseURL == "" {
			continue
		}
		name, _ := pm["name"].(string)
		if name == "" {
			name = id
		}
		wire, _ := pm["wire"].(string)
		if wire == "" && opts != nil {
			wire, _ = opts["wire"].(string)
		}
		if wire == "" {
			wire = "openai"
		}
		hasKey := false
		if opts != nil {
			if k, ok := opts["apiKey"].(string); ok && k != "" {
				hasKey = true
			}
		}
		var modelIDs []string
		if mm, ok := pm["models"].(map[string]any); ok {
			for mid := range mm {
				modelIDs = append(modelIDs, mid)
			}
			sort.Strings(modelIDs)
		}
		out = append(out, CustomProviderSpec{
			ID:      id,
			Name:    name,
			BaseURL: baseURL,
			HasKey:  hasKey,
			Wire:    wire,
			Models:  modelIDs,
			Custom:  isCustom,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
