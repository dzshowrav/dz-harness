package provider

import (
	"strings"
	"testing"
)

func TestFormatProviderErrorAndCustomEndpoint(t *testing.T) {
	raw := []byte(`{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached. Free models work in OpenCode (https://opencode.ai); subscribe to OpenCode Go to keep going"}}`)
	err := formatProviderError("provider", 429, raw)
	if !strings.Contains(err.Error(), "Free usage limit reached") || !strings.Contains(err.Error(), "/connect") || strings.Contains(err.Error(), `{"type"`) {
		t.Fatalf("expected clean FreeUsageLimitError message with /connect hint, got: %v", err)
	}

	rawAuth := []byte(`{"error":{"type":"authentication_error","message":"invalid x-api-key"}}`)
	err2 := formatProviderError("anthropic", 401, rawAuth)
	if err2.Error() != "anthropic HTTP 401 (authentication_error): invalid x-api-key" {
		t.Fatalf("unexpected formatted error: %v", err2)
	}

	cfg := map[string]any{
		"provider": map[string]any{
			"my-local": map[string]any{
				"api":  "http://127.0.0.1:8080/v1/",
				"wire": "openai",
				"options": map[string]any{
					"apiKey": "local-secret",
				},
			},
			"ollama": map[string]any{
				"api": "http://127.0.0.1:11434",
			},
		},
	}
	u, k, w := ResolveEndpoint("my-local", cfg)
	if u != "http://127.0.0.1:8080/v1" || k != "local-secret" || w != "openai" {
		t.Fatalf("unexpected custom endpoint: url=%q key=%q wire=%q", u, k, w)
	}
	ou, _, ow := ResolveEndpoint("ollama", cfg)
	if ou != "http://127.0.0.1:11434/v1" || ow != "openai" {
		t.Fatalf("expected ollama /v1 normalization, got url=%q wire=%q", ou, ow)
	}
}
