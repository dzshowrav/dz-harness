package models

import (
	"compress/gzip"
	"embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed snapshot.json.gz
var embeddedFS embed.FS

// ModelInfo describes a model in the models catalog.
type ModelInfo struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
	Name       string `json:"name"`
	Family     string `json:"family,omitempty"`
	Free       bool   `json:"free,omitempty"`
	Context    int    `json:"context,omitempty"`
	Output     int    `json:"output,omitempty"`
	APIURL     string `json:"apiURL,omitempty"`
}

type rawProvider struct {
	API    string              `json:"api"`
	Name   string              `json:"name"`
	Env    []string            `json:"env"`
	Models map[string]rawModel `json:"models"`
}

type rawModel struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Name   string `json:"name"`
	Family string `json:"family"`
	Limit  struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Cost struct {
		Text struct {
			Input struct {
				Price float64 `json:"price"`
			} `json:"input"`
		} `json:"text"`
	} `json:"cost"`
}

var (
	catalogOnce sync.Once
	catalogData map[string]rawProvider
)

// LoadCatalog decodes the bundled models.dev snapshot, optionally overridden by OPENCODE_MODELS_PATH or OPENCODE_MODELS_URL.
func LoadCatalog() map[string]rawProvider {
	catalogOnce.Do(func() {
		catalogData = map[string]rawProvider{}
		var reader io.Reader

		if p := os.Getenv("OPENCODE_MODELS_PATH"); p != "" {
			if f, err := os.Open(p); err == nil {
				defer f.Close()
				reader = f
				_ = json.NewDecoder(reader).Decode(&catalogData)
				return
			}
		}

		disableFetch := os.Getenv("OPENCODE_DISABLE_MODELS_FETCH")
		if u := os.Getenv("OPENCODE_MODELS_URL"); u != "" && disableFetch != "1" && !strings.EqualFold(disableFetch, "true") {
			client := &http.Client{Timeout: 5 * time.Second}
			if resp, err := client.Get(u); err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&catalogData) == nil {
					return
				}
			}
		}

		f, err := embeddedFS.Open("snapshot.json.gz")
		if err != nil {
			return
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return
		}
		defer gz.Close()
		_ = json.NewDecoder(gz).Decode(&catalogData)
	})
	return catalogData
}

// ActiveModels returns models enabled by default (OpenCode free models) plus any providers with env keys set.
func ActiveModels(cfg map[string]any) []ModelInfo {
	cat := LoadCatalog()
	disableFree := os.Getenv("OPENCODE_DISABLE_FREE_MODELS") == "1" || strings.EqualFold(os.Getenv("OPENCODE_DISABLE_FREE_MODELS"), "true")
	hasOpencodeKey := os.Getenv("OPENCODE_API_KEY") != ""

	var out []ModelInfo
	for pid, prov := range cat {
		envActive := false
		for _, envName := range prov.Env {
			if os.Getenv(envName) != "" {
				envActive = true
				break
			}
		}
		// Check config provider override.
		if cfgProviders, ok := cfg["provider"].(map[string]any); ok {
			if _, configured := cfgProviders[pid]; configured {
				envActive = true
			}
		}
		isOpencode := pid == "opencode"
		if !envActive && !(isOpencode && !disableFree) {
			continue
		}
		for mid, m := range prov.Models {
			if (m.Type != "" && m.Type != "chat") || m.Status == "deprecated" {
				continue
			}
			isFree := m.Cost.Text.Input.Price == 0
			if isOpencode && !hasOpencodeKey && !envActive && !isFree {
				continue
			}
			id := m.ID
			if id == "" {
				id = mid
			}
			out = append(out, ModelInfo{
				ID:         id,
				ProviderID: pid,
				Name:       m.Name,
				Family:     m.Family,
				Free:       isFree,
				Context:    m.Limit.Context,
				Output:     m.Limit.Output,
				APIURL:     prov.API,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ki := out[i].ProviderID + "/" + out[i].ID
		kj := out[j].ProviderID + "/" + out[j].ID
		return ki < kj
	})
	return out
}

// ProviderEnvVars returns known provider integration env var status for `auth list`.
func KnownEnvIntegrations() []struct {
	ID      string
	Name    string
	EnvVars []string
} {
	return []struct {
		ID      string
		Name    string
		EnvVars []string
	}{
		{ID: "anthropic", Name: "Anthropic", EnvVars: []string{"ANTHROPIC_API_KEY"}},
		{ID: "openai", Name: "OpenAI", EnvVars: []string{"OPENAI_API_KEY"}},
		{ID: "google", Name: "Google", EnvVars: []string{"GEMINI_API_KEY", "GOOGLE_GENERATIVE_AI_API_KEY"}},
		{ID: "opencode", Name: "OpenCode", EnvVars: []string{"OPENCODE_API_KEY"}},
		{ID: "openrouter", Name: "OpenRouter", EnvVars: []string{"OPENROUTER_API_KEY"}},
		{ID: "xai", Name: "xAI", EnvVars: []string{"XAI_API_KEY"}},
		{ID: "exa", Name: "Exa", EnvVars: []string{"EXA_API_KEY"}},
		{ID: "firecrawl", Name: "Firecrawl", EnvVars: []string{"FIRECRAWL_API_KEY"}},
	}
}
