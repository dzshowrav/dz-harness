package provider

import (
	"context"
	"encoding/json"
	"io"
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

	// 2. OpenRouter delta.reasoning + reasoning_details SSE (including same-chunk duplicates)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning\":\"Let me \",\"reasoning_content\":\"Let me \",\"reasoning_details\":[{\"text\":\"Let me \"}]}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"reasoning\":\"check. \",\"reasoning_details\":[{\"text\":\"check. \"}]}}]}\n\n"))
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
	if strings.Count(res.Reasoning, "Let me ") != 1 || strings.Count(res.Reasoning, "check. ") != 1 || !strings.Contains(res.Reasoning, "Verified.") || !strings.Contains(res.Reasoning, "inner") {
		t.Fatalf("expected deduplicated reasoning without doubled tokens, got %q", res.Reasoning)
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

func TestThinkingLevelPayloads(t *testing.T) {
	c := NewClient()

	// 1. Standard OpenAI-compatible receives reasoning_effort
	var oaiBody map[string]any
	oai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &oaiBody)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer oai.Close()
	_, err := c.Complete(context.Background(), "custom-oai", "o3", map[string]any{
		"variant":  "xhigh",
		"provider": map[string]any{"custom-oai": map[string]any{"api": oai.URL, "wire": "openai", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "q"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if oaiBody["reasoning_effort"] != "xhigh" {
		t.Fatalf("expected reasoning_effort=xhigh, got %#v", oaiBody["reasoning_effort"])
	}

	// 2. Anthropic receives thinking.budget_tokens and max_tokens > budget_tokens
	var antBody map[string]any
	ant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &antBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
	}))
	defer ant.Close()
	_, err = c.Complete(context.Background(), "custom-ant", "claude-sonnet", map[string]any{
		"variant":  "high",
		"provider": map[string]any{"custom-ant": map[string]any{"api": ant.URL, "wire": "anthropic", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "q"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	th, _ := antBody["thinking"].(map[string]any)
	if th["type"] != "enabled" || th["budget_tokens"] != float64(16384) || antBody["max_tokens"].(float64) <= 16384 {
		t.Fatalf("unexpected Anthropic thinking payload: %#v", antBody)
	}

	// 3. Gemini receives generationConfig.thinkingConfig.thinkingBudget
	var gemBody map[string]any
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gemBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer gem.Close()
	_, err = c.Complete(context.Background(), "custom-gem", "gemini-2.5-pro", map[string]any{
		"variant":  "low",
		"provider": map[string]any{"custom-gem": map[string]any{"api": gem.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "q"}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	gc, _ := gemBody["generationConfig"].(map[string]any)
	tc, _ := gc["thinkingConfig"].(map[string]any)
	if tc["thinkingBudget"] != float64(2048) || tc["includeThoughts"] != true {
		t.Fatalf("expected Gemini thinkingBudget=2048 and includeThoughts=true, got %#v", gemBody)
	}
}

func TestGeminiToolHistoryAndVisionPayloads(t *testing.T) {
	c := NewClient()
	img := ImagePart{Mime: "image/png", Data: "AAAA", Name: "pic.png"}

	// 1. Gemini tool_calls + tool result + image inlineData
	var gemBody map[string]any
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gemBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer gem.Close()
	_, err := c.Complete(context.Background(), "custom-gem", "gemini-2.5-flash", map[string]any{
		"provider": map[string]any{"custom-gem": map[string]any{"api": gem.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{
		{Role: "user", Content: "check", Images: []ImagePart{img}},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "c1", Name: "read", Input: map[string]any{"filePath": "a.go"}}}},
		{Role: "tool", ToolCallID: "c1", Name: "read", Content: "package main"},
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(gemBody)
	for _, want := range []string{"inlineData", "functionCall", "functionResponse", "package main"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("expected Gemini payload to contain %q; got %s", want, string(raw))
		}
	}

	// 2. OpenAI vision image_url payload
	var oaiBody map[string]any
	oai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &oaiBody)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"seen\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer oai.Close()
	_, err = c.Complete(context.Background(), "custom-oai", "gpt-4o", map[string]any{
		"provider": map[string]any{"custom-oai": map[string]any{"api": oai.URL, "wire": "openai", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "describe", Images: []ImagePart{img}}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	oraw, _ := json.Marshal(oaiBody)
	if !strings.Contains(string(oraw), "data:image/png;base64,AAAA") {
		t.Fatalf("expected OpenAI multimodal image_url payload, got %s", string(oraw))
	}
}

func TestAnthropicMultiSystemCacheAndRetry(t *testing.T) {
	attempts := 0
	var seenBody map[string]any
	ant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"temporary"}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &seenBody)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer ant.Close()

	c := NewClient()
	res, err := c.Complete(context.Background(), "anthropic", "claude-sonnet-4-5", map[string]any{
		"provider": map[string]any{"anthropic": map[string]any{"api": ant.URL, "wire": "anthropic", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{
		{Role: "system", Content: "AGENT_SYS"},
		{Role: "system", Content: "COMPACT_SUM"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "t1", Name: "read", Input: map[string]any{}}, {ID: "t2", Name: "list", Input: map[string]any{}}}},
		{Role: "tool", ToolCallID: "t1", Name: "read", Content: "r1"},
		{Role: "tool", ToolCallID: "t2", Name: "list", Content: "r2"},
	}, []ToolSpec{{Name: "read", Description: "d", Parameters: map[string]any{"type": "object"}}}, nil)
	if err != nil || res.Text != "ok" || attempts != 2 {
		t.Fatalf("expected retry success on attempt 2, got attempts=%d res=%+v err=%v", attempts, res, err)
	}
	raw, _ := json.Marshal(seenBody)
	for _, want := range []string{"AGENT_SYS", "COMPACT_SUM", "cache_control"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("expected %q in Anthropic body; got %s", want, string(raw))
		}
	}
	msgs, _ := seenBody["messages"].([]any)
	// user("hi"), assistant(2 tool_use), SINGLE merged user(2 tool_result)
	if len(msgs) != 3 {
		t.Fatalf("expected 3 merged messages (strict alternation), got %d: %s", len(msgs), string(raw))
	}
}

func TestGeminiToolSchemaSanitization(t *testing.T) {
	var seen map[string]any
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &seen)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer gem.Close()

	tools := []ToolSpec{
		{
			Name:        "sequentialthinking",
			Description: "think",
			Parameters: map[string]any{
				"type":                 "object",
				"$schema":              "https://json-schema.org/draft/2020-12/schema",
				"additionalProperties": false,
				"properties": map[string]any{
					"nextThoughtNeeded": map[string]any{
						"type":        []string{"boolean", "string"},
						"description": "Whether needed",
					},
					"note": map[string]any{
						"type": []any{"string", "null"},
					},
					"tags": map[string]any{
						"type": "array",
					},
					"unionField": map[string]any{
						"anyOf": []any{
							map[string]any{"type": "null"},
							map[string]any{"type": "integer", "minimum": 1},
						},
					},
				},
				"required": []string{"nextThoughtNeeded", "nonexistentKey"},
			},
		},
		{
			Name:        "memory_stats",
			Description: "empty params tool",
			Parameters: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
	}

	c := NewClient()
	res, err := c.Complete(context.Background(), "google", "gemini-2.5-flash", map[string]any{
		"provider": map[string]any{"google": map[string]any{"api": gem.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "hi"}}, tools, nil)
	if err != nil || res.Text != "ok" {
		t.Fatalf("expected gemini completion ok, got res=%+v err=%v", res, err)
	}

	tArr, _ := seen["tools"].([]any)
	decls, _ := tArr[0].(map[string]any)["functionDeclarations"].([]any)
	seqDecl := decls[0].(map[string]any)
	seqParams := seqDecl["parameters"].(map[string]any)
	if _, bad := seqParams["$schema"]; bad {
		t.Fatalf("expected $schema stripped")
	}
	if _, bad := seqParams["additionalProperties"]; bad {
		t.Fatalf("expected additionalProperties stripped")
	}
	props := seqParams["properties"].(map[string]any)
	if props["nextThoughtNeeded"].(map[string]any)["type"] != "boolean" {
		t.Fatalf("expected array type reduced to scalar boolean, got %#v", props["nextThoughtNeeded"])
	}
	noteProp := props["note"].(map[string]any)
	if noteProp["type"] != "string" || noteProp["nullable"] != true {
		t.Fatalf("expected nullable string property, got %#v", noteProp)
	}
	if _, hasItems := props["tags"].(map[string]any)["items"]; !hasItems {
		t.Fatalf("expected array property without items to get default items")
	}
	uProp := props["unionField"].(map[string]any)
	if uProp["type"] != "integer" || uProp["nullable"] != true {
		t.Fatalf("expected anyOf resolved to nullable integer, got %#v", uProp)
	}
	req := seqParams["required"].([]any)
	if len(req) != 1 || req[0] != "nextThoughtNeeded" {
		t.Fatalf("expected unknown required field pruned, got %#v", req)
	}

	emptyDecl := decls[1].(map[string]any)
	if _, hasParams := emptyDecl["parameters"]; hasParams {
		t.Fatalf("expected zero-property object tool to omit parameters for Gemini, got %#v", emptyDecl)
	}
}

func TestGeminiThoughtSignatureCaptureAndReplay(t *testing.T) {
	turn := 0
	var secondReq map[string]any
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		turn++
		b, _ := io.ReadAll(r.Body)
		if turn == 1 {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"checking","thought":true},{"functionCall":{"name":"list","args":{"dir":"."}},"thoughtSignature":"sig_abc123"}]}}]}`))
			return
		}
		_ = json.Unmarshal(b, &secondReq)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"done"}]}}]}`))
	}))
	defer gem.Close()

	c := NewClient()
	cfg := map[string]any{"provider": map[string]any{"google": map[string]any{"api": gem.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}}}
	res1, err := c.Complete(context.Background(), "google", "gemini-2.5-pro", cfg, []Message{{Role: "user", Content: "ls"}}, nil, nil)
	if err != nil || len(res1.ToolCalls) != 1 || res1.ToolCalls[0].ThoughtSignature != "sig_abc123" {
		t.Fatalf("expected ThoughtSignature captured from Gemini response, got res=%+v err=%v", res1, err)
	}

	// Replay captured signature + legacy tool call without signature
	_, err = c.Complete(context.Background(), "google", "gemini-2.5-pro", cfg, []Message{
		{Role: "user", Content: "ls"},
		{Role: "assistant", ToolCalls: res1.ToolCalls},
		{Role: "tool", ToolCallID: res1.ToolCalls[0].ID, Name: "list", Content: "main.go"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "legacy_1", Name: "read", Input: map[string]any{"filePath": "main.go"}}}},
		{Role: "tool", ToolCallID: "legacy_1", Name: "read", Content: "package main"},
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(secondReq)
	if !strings.Contains(string(raw), `"thoughtSignature":"sig_abc123"`) {
		t.Fatalf("expected preserved thoughtSignature echoed back, got %s", string(raw))
	}
	if !strings.Contains(string(raw), `"thoughtSignature":"skip_thought_signature_validator"`) {
		t.Fatalf("expected skip_thought_signature_validator for legacy tool call without signature, got %s", string(raw))
	}
}

func TestUniversalThinkingAcrossModelsAndFallbacks(t *testing.T) {
	c := NewClient()

	// 1. Gemini SSE streaming thoughts + includeThoughts on default level for Gemini thinking model + 400 fallback for non-thinking model
	var gemReq1, gemReq2, gemReq3 map[string]any
	gemCalls := 0
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gemCalls++
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(r.URL.RawQuery, "alt=sse") {
			t.Fatalf("expected Gemini streamGenerateContent?alt=sse, got %s", r.URL.String())
		}
		if gemCalls == 1 {
			_ = json.Unmarshal(b, &gemReq1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"step 1 \",\"thought\":true}]}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"step 2\",\"thought\":true},{\"text\":\"final answer\"}]}}],\"usageMetadata\":{\"promptTokenCount\":10,\"candidatesTokenCount\":5,\"thoughtsTokenCount\":12}}\n\n"))
			return
		}
		if gemCalls == 2 {
			_ = json.Unmarshal(b, &gemReq2)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"thinkingBudget is not enabled for this model."}}`))
			return
		}
		if gemCalls == 3 {
			_ = json.Unmarshal(b, &gemReq3)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Thinking is not enabled for this model."}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"fallback ok"}]}}]}`))
	}))
	defer gem.Close()

	var streamedKinds []string
	resG, err := c.Complete(context.Background(), "google", "gemini-4-hydrogen", map[string]any{
		"thinking": true,
		"provider": map[string]any{"google": map[string]any{"api": gem.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "hi"}}, nil, func(kind, delta string) {
		streamedKinds = append(streamedKinds, kind+":"+delta)
	})
	if err != nil || resG.Reasoning != "step 1 step 2" || resG.Text != "final answer" || resG.OutputTokens != 17 || len(streamedKinds) != 3 {
		t.Fatalf("expected live Gemini SSE thoughts, text & thoughtsTokenCount summed (17), got res=%+v kinds=%v err=%v", resG, streamedKinds, err)
	}
	if tc := gemReq1["generationConfig"].(map[string]any)["thinkingConfig"].(map[string]any); tc["includeThoughts"] != true {
		t.Fatalf("expected includeThoughts=true for default gemini-4-hydrogen, got %#v", gemReq1)
	}

	// Non-thinking Gemini model rejecting thinkingConfig retries cleanly without 400 failure
	resG2, err := c.Complete(context.Background(), "google", "gemini-2.0-flash", map[string]any{
		"variant":  "medium",
		"thinking": true,
		"provider": map[string]any{"google": map[string]any{"api": gem.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "hi"}}, nil, nil)
	if err != nil || resG2.Text != "fallback ok" || gemCalls != 4 {
		t.Fatalf("expected staged automatic retry without thinkingConfig on 400, got calls=%d res=%+v err=%v", gemCalls, resG2, err)
	}
	if tc := gemReq1["generationConfig"].(map[string]any)["thinkingConfig"].(map[string]any); tc["thinkingLevel"] != "MEDIUM" || tc["includeThoughts"] != true {
		t.Fatalf("expected thinkingLevel=MEDIUM and includeThoughts=true for gemini-4-hydrogen, got %#v", gemReq1)
	}
	if tc3 := gemReq3["generationConfig"].(map[string]any)["thinkingConfig"].(map[string]any); tc3["includeThoughts"] != true || tc3["thinkingBudget"] != nil {
		t.Fatalf("expected stage-1 retry to preserve includeThoughts=true without thinkingBudget, got %#v", gemReq3)
	}

	// 1b. Gemini 2.5 default level uses dynamic thinkingBudget=-1 + includeThoughts=true
	var gem25Body map[string]any
	gem25 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &gem25Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer gem25.Close()
	if _, err := c.Complete(context.Background(), "google", "gemini-2.5-flash-lite", map[string]any{
		"thinking": true,
		"provider": map[string]any{"google": map[string]any{"api": gem25.URL, "wire": "gemini", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "hi"}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if tc25 := gem25Body["generationConfig"].(map[string]any)["thinkingConfig"].(map[string]any); tc25["thinkingBudget"] != float64(-1) || tc25["includeThoughts"] != true {
		t.Fatalf("expected dynamic thinkingBudget=-1 + includeThoughts=true for gemini-2.5-flash-lite, got %#v", gem25Body)
	}

	// 2. OpenAI-compatible: <thinking> tag + delta.thinking + 400 include_reasoning fallback
	oaiCalls := 0
	oai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oaiCalls++
		if oaiCalls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unrecognized request argument supplied: include_reasoning"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"thinking\":\"alpha \"}}]}\n\n"))
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"<thinking>beta</thinking>ok\"}}]}\n\n"))
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer oai.Close()
	resO, err := c.Complete(context.Background(), "custom", "deepseek-r1", map[string]any{
		"thinking": true,
		"provider": map[string]any{"custom": map[string]any{"api": oai.URL, "wire": "openai", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "hi"}}, nil, nil)
	if err != nil || resO.Reasoning != "alpha beta" || resO.Text != "ok" || oaiCalls != 2 {
		t.Fatalf("expected OpenAI 400 retry + thinking/tag extraction, got calls=%d res=%+v err=%v", oaiCalls, resO, err)
	}

	// 3. Anthropic: enables default thinking on claude-sonnet-4 and retries on 400 if unsupported
	antCalls := 0
	ant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		antCalls++
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(b, &body)
		if antCalls == 1 {
			if body["thinking"] == nil {
				t.Fatalf("expected default thinking block sent for claude-sonnet-4")
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"thinking is not supported on this proxy"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"thinking","thinking":"plan"},{"type":"text","text":"done"}]}`))
	}))
	defer ant.Close()
	resA, err := c.Complete(context.Background(), "anthropic", "claude-sonnet-4-5", map[string]any{
		"thinking": true,
		"provider": map[string]any{"anthropic": map[string]any{"api": ant.URL, "wire": "anthropic", "options": map[string]any{"apiKey": "k"}}},
	}, []Message{{Role: "user", Content: "hi"}}, nil, nil)
	if err != nil || resA.Reasoning != "plan" || resA.Text != "done" || antCalls != 2 {
		t.Fatalf("expected Anthropic default thinking + 400 fallback, got calls=%d res=%+v err=%v", antCalls, resA, err)
	}
}

func TestOpenAIResponsesSSEAndMedia(t *testing.T) {
	var seenPath string
	var seenReq map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/responses" {
			_ = json.Unmarshal(b, &seenReq)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: {\"type\":\"response.reasoning_summary_text.delta\",\"delta\":\"thinking step\"}\n\n" +
					"data: {\"type\":\"response.output_text.delta\",\"delta\":\"Hello world\"}\n\n" +
					"data: {\"type\":\"response.output_item.added\",\"item\":{\"id\":\"fc_1\",\"type\":\"function_call\",\"call_id\":\"call_r1\",\"name\":\"read\"}}\n\n" +
					"data: {\"type\":\"response.function_call_arguments.delta\",\"item_id\":\"fc_1\",\"delta\":\"{\\\"filePath\\\":\\\"main.go\\\"}\"}\n\n" +
					"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":12,\"output_tokens\":8}}}\n\n",
			))
			return
		}
		if r.URL.Path == "/images/generations" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"b64_json":"aGVsbG8="}]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := NewClient()
	cfg := map[string]any{
		"variant": "high",
		"provider": map[string]any{
			"openai": map[string]any{"api": srv.URL, "options": map[string]any{"apiKey": "k"}},
		},
	}
	res, err := c.Complete(context.Background(), "openai", "gpt-5-codex", cfg, []Message{{Role: "user", Content: "check"}}, []ToolSpec{{Name: "read", Description: "r", Parameters: map[string]any{"type": "object"}}}, nil)
	if err != nil {
		t.Fatalf("responses complete failed: %v", err)
	}
	if seenPath != "/responses" || seenReq["reasoning"] == nil {
		t.Fatalf("expected /responses with reasoning, got path=%s req=%#v", seenPath, seenReq)
	}
	if res.Reasoning != "thinking step" || res.Text != "Hello world" || len(res.ToolCalls) != 1 || res.ToolCalls[0].ID != "call_r1" {
		t.Fatalf("unexpected responses result: %+v", res)
	}

	outDir := t.TempDir()
	imgRes, err := c.GenerateImage(context.Background(), "openai", "gpt-image-1", cfg, "a sunset", "1024x1024", outDir)
	if err != nil || imgRes.FilePath == "" || imgRes.Base64 != "aGVsbG8=" {
		t.Fatalf("GenerateImage failed: res=%+v err=%v", imgRes, err)
	}
}
