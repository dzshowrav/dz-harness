package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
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

func TestReasoningAndThinkTagStreaming(t *testing.T) {
	// 1. Chunk-split <think>...</think>
	var gotText, gotReason string
	sp := newThinkSplitter(func(kind, delta string) {
		if kind == "reasoning" {
			gotReason += delta
		} else {
			gotText += delta
		}
	})
	for _, ch := range []string{"Hi <thi", "nk>step ", "1</th", "ink> Done!"} {
		sp.Push(ch)
	}
	sp.Flush()
	if gotReason != "step 1" || gotText != "Hi  Done!" {
		t.Fatalf("thinkSplitter mismatch: reason=%q text=%q", gotReason, gotText)
	}

	// 2. OpenRouter delta.reasoning + reasoning_details SSE
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning\":\"Let me check. \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning_details\":[{\"summary\":\"Verified.\"}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"<think>inner</think>Answer!\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer ts.Close()
	c := NewClient()
	res, err := c.Complete(context.Background(), "custom-or", "r1", map[string]any{
		"provider": map[string]any{"custom-or": map[string]any{"api": ts.URL, "wire": "openai", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "q"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Reasoning, "Let me check.") || !strings.Contains(res.Reasoning, "Verified.") || !strings.Contains(res.Reasoning, "inner") {
		t.Fatalf("expected all reasoning sources captured, got %q", res.Reasoning)
	}
	if res.Text != "Answer!" {
		t.Fatalf("expected clean assistant text without think tags, got %q", res.Text)
	}

	// 3. Gemini parts[].thought == true
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"hmm","thought":true},{"text":"ok"}]}}]}`))
	}))
	defer gem.Close()
	gres, err := c.Complete(context.Background(), "custom-gem", "gemini-2.5-flash", map[string]any{
		"provider": map[string]any{"custom-gem": map[string]any{"api": gem.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "q"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gres.Reasoning != "hmm" || gres.Text != "ok" {
		t.Fatalf("gemini thought split failed: reason=%q text=%q", gres.Reasoning, gres.Text)
	}

	// 4. Anthropic SSE thinking_delta + text_delta
	ant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"plan\"}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"done\"}}\n\n"))
	}))
	defer ant.Close()
	ares, err := c.Complete(context.Background(), "custom-ant", "claude-sonnet", map[string]any{
		"provider": map[string]any{"custom-ant": map[string]any{"api": ant.URL, "wire": "anthropic", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "q"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ares.Reasoning != "plan" || ares.Text != "done" {
		t.Fatalf("anthropic SSE failed: reason=%q text=%q", ares.Reasoning, ares.Text)
	}
}
