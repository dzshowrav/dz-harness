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
			Output struct {
				Price float64 `json:"price"`
			} `json:"output"`
		} `json:"text"`
	} `json:"cost"`
}

var (
	catalogOnce sync.Once
	catalogData map[string]rawProvider
)

// EstimateCost calculates USD cost for input/output tokens using catalog per-1M pricing.
func EstimateCost(providerID, modelID string, inputTokens, outputTokens int64) float64 {
	if inputTokens <= 0 && outputTokens <= 0 {
		return 0
	}
	cat := LoadCatalog()
	prov, ok := cat[providerID]
	if !ok {
		return 0
	}
	m, ok := prov.Models[modelID]
	if !ok {
		for _, cand := range prov.Models {
			if cand.ID == modelID {
				m = cand
				ok = true
				break
			}
		}
	}
	if !ok {
		return 0
	}
	inPrice := m.Cost.Text.Input.Price
	outPrice := m.Cost.Text.Output.Price
	return (float64(inputTokens)*inPrice + float64(outputTokens)*outPrice) / 1_000_000.0
}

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

	// Include models declared inside custom / overridden providers in config.
	seenModel := make(map[string]bool, len(out))
	for _, m := range out {
		seenModel[m.ProviderID+"/"+m.ID] = true
	}
	if cfgProviders, ok := cfg["provider"].(map[string]any); ok {
		for pid, raw := range cfgProviders {
			pm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			apiURL, _ := pm["api"].(string)
			if opts, ok := pm["options"].(map[string]any); ok && apiURL == "" {
				apiURL, _ = opts["baseURL"].(string)
			}
			isLocal := pid == "ollama" || strings.Contains(apiURL, "127.0.0.1") || strings.Contains(apiURL, "localhost")
			if modelsMap, ok := pm["models"].(map[string]any); ok {
				for mid, mraw := range modelsMap {
					key := pid + "/" + mid
					if seenModel[key] {
						continue
					}
					seenModel[key] = true
					info := ModelInfo{
						ID:         mid,
						ProviderID: pid,
						Name:       mid,
						Free:       isLocal,
						APIURL:     apiURL,
					}
					if mm, ok := mraw.(map[string]any); ok {
						if nm, ok := mm["name"].(string); ok && nm != "" {
							info.Name = nm
						}
						if fr, ok := mm["free"].(bool); ok {
							info.Free = fr
						}
						if lim, ok := mm["limit"].(map[string]any); ok {
							if c, ok := lim["context"].(float64); ok {
								info.Context = int(c)
							}
							if o, ok := lim["output"].(float64); ok {
								info.Output = int(o)
							}
						}
					} else if nm, ok := mraw.(string); ok && nm != "" {
						info.Name = nm
					}
					out = append(out, info)
				}
			}
		}
	}

	// Discover local Ollama models only when explicitly configured via OLLAMA_HOST or config.provider.ollama.
	ollamaURL := os.Getenv("OLLAMA_HOST")
	if cfgProviders, ok := cfg["provider"].(map[string]any); ok {
		if pm, ok := cfgProviders["ollama"].(map[string]any); ok {
			if u, ok := pm["api"].(string); ok && u != "" {
				ollamaURL = u
			} else if opts, ok := pm["options"].(map[string]any); ok {
				if u, ok := opts["baseURL"].(string); ok && u != "" {
					ollamaURL = u
				}
			}
			if ollamaURL == "" {
				ollamaURL = "http://127.0.0.1:11434"
			}
		}
	}
	if ollamaURL != "" {
		for _, m := range DiscoverOllamaModels(ollamaURL) {
			key := m.ProviderID + "/" + m.ID
			if !seenModel[key] {
				seenModel[key] = true
				out = append(out, m)
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		ki := out[i].ProviderID + "/" + out[i].ID
		kj := out[j].ProviderID + "/" + out[j].ID
		return ki < kj
	})
	return out
}

// DiscoverOllamaModels queries an Ollama server's /api/tags endpoint with a short timeout.
func DiscoverOllamaModels(baseURL string) []ModelInfo {
	host := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	host = strings.TrimSuffix(host, "/v1")
	if host == "" {
		return nil
	}
	client := &http.Client{Timeout: 350 * time.Millisecond}
	resp, err := client.Get(host + "/api/tags")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil
	}
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil
	}
	out := make([]ModelInfo, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if m.Name == "" {
			continue
		}
		out = append(out, ModelInfo{
			ID:         m.Name,
			ProviderID: "ollama",
			Name:       m.Name,
			Free:       true,
			APIURL:     host + "/v1",
		})
	}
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
		{ID: "ollama", Name: "Ollama (Local)", EnvVars: []string{"OLLAMA_HOST"}},
		{ID: "exa", Name: "Exa", EnvVars: []string{"EXA_API_KEY"}},
		{ID: "firecrawl", Name: "Firecrawl", EnvVars: []string{"FIRECRAWL_API_KEY"}},
	}
}

// IntegrationSpec describes a provider or service integration for /api/integration and /connect.
type IntegrationSpec struct {
	ID       string
	Name     string
	EnvVars  []string
	Category string
}

// AllIntegrations returns popular providers first followed by all catalog providers & external services.
func AllIntegrations() []IntegrationSpec {
	popularOrder := []string{
		"opencode", "anthropic", "openai", "google",
		"github-copilot", "openrouter", "xai", "groq", "deepseek", "mistral", "ollama",
	}
	popRank := map[string]int{}
	for i, id := range popularOrder {
		popRank[id] = i + 1
	}
	cat := LoadCatalog()
	byID := map[string]IntegrationSpec{}
	for id, prov := range cat {
		name := prov.Name
		if name == "" {
			name = id
		}
		catLabel := "Services"
		if popRank[id] > 0 {
			catLabel = "Popular"
		}
		byID[id] = IntegrationSpec{ID: id, Name: name, EnvVars: prov.Env, Category: catLabel}
	}
	for _, k := range KnownEnvIntegrations() {
		if _, ok := byID[k.ID]; !ok {
			catLabel := "Services"
			if popRank[k.ID] > 0 {
				catLabel = "Popular"
			}
			byID[k.ID] = IntegrationSpec{ID: k.ID, Name: k.Name, EnvVars: k.EnvVars, Category: catLabel}
		}
	}
	out := make([]IntegrationSpec, 0, len(byID))
	for _, item := range byID {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := popRank[out[i].ID], popRank[out[j].ID]
		if ri != rj {
			if ri == 0 {
				return false
			}
			if rj == 0 {
				return true
			}
			return ri < rj
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}
