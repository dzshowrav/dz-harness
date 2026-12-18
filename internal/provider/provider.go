package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/dzshowrav/dz-harness/internal/models"
)

// ToolSpec defines a tool exposed to the LLM.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ToolCall represents an LLM tool invocation.
type ToolCall struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input"`
	Raw   string         `json:"raw,omitempty"`
}

// Message represents a turn in the LLM conversation.
type Message struct {
	Role       string     `json:"role"` // "system", "user", "assistant", "tool"
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// CompletionResult holds the response from a model step.
type CompletionResult struct {
	Text         string
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string
	InputTokens  int64
	OutputTokens int64
}

// Client executes LLM completions across supported providers.
type Client struct {
	HTTP *http.Client
}

// NewClient constructs a provider HTTP client.
func NewClient() *Client {
	return &Client{
		HTTP: &http.Client{Timeout: 5 * time.Minute},
	}
}

// ResolveEndpoint determines base URL, API key, and wire protocol for providerID.
func ResolveEndpoint(providerID string, cfg map[string]any) (baseURL, apiKey, wire string) {
	wire = "openai"
	switch providerID {
	case "anthropic":
		baseURL = "https://api.anthropic.com/v1"
		apiKey = os.Getenv("ANTHROPIC_API_KEY")
		wire = "anthropic"
	case "google":
		baseURL = "https://generativelanguage.googleapis.com/v1beta"
		apiKey = os.Getenv("GEMINI_API_KEY")
		if apiKey == "" {
			apiKey = os.Getenv("GOOGLE_GENERATIVE_AI_API_KEY")
		}
		wire = "gemini"
	case "openai":
		baseURL = "https://api.openai.com/v1"
		apiKey = os.Getenv("OPENAI_API_KEY")
	case "openrouter":
		baseURL = "https://openrouter.ai/api/v1"
		apiKey = os.Getenv("OPENROUTER_API_KEY")
	case "xai":
		baseURL = "https://api.x.ai/v1"
		apiKey = os.Getenv("XAI_API_KEY")
	case "ollama":
		baseURL = "http://127.0.0.1:11434/v1"
		if host := os.Getenv("OLLAMA_HOST"); host != "" {
			baseURL = strings.TrimRight(host, "/") + "/v1"
		}
		apiKey = "ollama"
	case "opencode":
		baseURL = "https://opencode.ai/zen/v1"
		apiKey = os.Getenv("OPENCODE_API_KEY")
		if apiKey == "" {
			apiKey = "public"
		}
	default:
		cat := models.LoadCatalog()
		if p, ok := cat[providerID]; ok {
			baseURL = p.API
			for _, envName := range p.Env {
				if v := os.Getenv(envName); v != "" {
					apiKey = v
					break
				}
			}
		}
	}

	if cfgProviders, ok := cfg["provider"].(map[string]any); ok {
		if pMap, ok := cfgProviders[providerID].(map[string]any); ok {
			if w, ok := pMap["wire"].(string); ok && w != "" {
				wire = strings.ToLower(w)
			}
			if opts, ok := pMap["options"].(map[string]any); ok {
				if u, ok := opts["baseURL"].(string); ok && u != "" {
					baseURL = u
				}
				if k, ok := opts["apiKey"].(string); ok && k != "" {
					apiKey = k
				}
				if w, ok := opts["wire"].(string); ok && w != "" {
					wire = strings.ToLower(w)
				}
			}
			if u, ok := pMap["api"].(string); ok && u != "" {
				baseURL = u
			}
		}
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if providerID == "ollama" && baseURL != "" && !strings.HasSuffix(baseURL, "/v1") {
		baseURL += "/v1"
	}
	return baseURL, apiKey, wire
}

func formatProviderError(label string, status int, raw []byte) error {
	trimmed := strings.TrimSpace(string(raw))
	var env struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &env) == nil {
		errType := env.Error.Type
		errMsg := env.Error.Message
		if errMsg == "" {
			errMsg = env.Message
		}
		if errType == "FreeUsageLimitError" || (status == http.StatusTooManyRequests && strings.Contains(strings.ToLower(errMsg), "free usage limit")) {
			return fmt.Errorf("Free usage limit reached on this gateway (HTTP %d). Run /connect to add a free-tier API key (OpenRouter, Google Gemini, Groq), local Ollama, or a custom provider.", status)
		}
		if errMsg != "" {
			if errType != "" {
				return fmt.Errorf("%s HTTP %d (%s): %s", label, status, errType, errMsg)
			}
			return fmt.Errorf("%s HTTP %d: %s", label, status, errMsg)
		}
	}
	// Handle flat {"error": "string"} shape.
	var flat struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &flat) == nil && flat.Error != "" {
		return fmt.Errorf("%s HTTP %d: %s", label, status, flat.Error)
	}
	return fmt.Errorf("%s HTTP %d: %s", label, status, trimmed)
}

// Complete sends a chat completion request and streams or parses the response.
func (c *Client) Complete(
	ctx context.Context,
	providerID, modelID string,
	cfg map[string]any,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	baseURL, apiKey, wire := ResolveEndpoint(providerID, cfg)
	if baseURL == "" {
		return CompletionResult{}, fmt.Errorf("no API endpoint configured for provider %q", providerID)
	}
	switch wire {
	case "anthropic":
		return c.completeAnthropic(ctx, baseURL, apiKey, modelID, messages, tools, onDelta)
	case "gemini":
		return c.completeGemini(ctx, baseURL, apiKey, modelID, messages, tools, onDelta)
	default:
		return c.completeOpenAI(ctx, baseURL, apiKey, modelID, messages, tools, onDelta)
	}
}

func (c *Client) completeOpenAI(
	ctx context.Context,
	baseURL, apiKey, modelID string,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	oaiMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		entry := map[string]any{"role": m.Role, "content": m.Content}
		if m.Role == "tool" {
			entry["tool_call_id"] = m.ToolCallID
		}
		if len(m.ToolCalls) > 0 {
			tcs := make([]map[string]any, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				argsBytes, _ := json.Marshal(tc.Input)
				tcs = append(tcs, map[string]any{
					"id":   tc.ID,
					"type": "function",
					"function": map[string]any{
						"name":      tc.Name,
						"arguments": string(argsBytes),
					},
				})
			}
			entry["tool_calls"] = tcs
		}
		oaiMsgs = append(oaiMsgs, entry)
	}

	payload := map[string]any{
		"model":    modelID,
		"messages": oaiMsgs,
		"stream":   true,
	}
	if len(tools) > 0 {
		oaiTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			oaiTools = append(oaiTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  t.Parameters,
				},
			})
		}
		payload["tools"] = oaiTools
	}

	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return CompletionResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return CompletionResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CompletionResult{}, formatProviderError("provider", resp.StatusCode, errBody)
	}

	var res CompletionResult
	tcAcc := map[int]*ToolCall{}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if chunk.Usage != nil {
			res.InputTokens = chunk.Usage.PromptTokens
			res.OutputTokens = chunk.Usage.CompletionTokens
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		ch := chunk.Choices[0]
		if ch.FinishReason != "" {
			res.FinishReason = ch.FinishReason
		}
		if ch.Delta.ReasoningContent != "" {
			res.Reasoning += ch.Delta.ReasoningContent
			if onDelta != nil {
				onDelta("reasoning", ch.Delta.ReasoningContent)
			}
		}
		if ch.Delta.Content != "" {
			res.Text += ch.Delta.Content
			if onDelta != nil {
				onDelta("text", ch.Delta.Content)
			}
		}
		for _, tc := range ch.Delta.ToolCalls {
			acc, ok := tcAcc[tc.Index]
			if !ok {
				acc = &ToolCall{ID: tc.ID, Name: tc.Function.Name}
				tcAcc[tc.Index] = acc
			}
			if tc.ID != "" {
				acc.ID = tc.ID
			}
			if tc.Function.Name != "" {
				acc.Name = tc.Function.Name
			}
			acc.Raw += tc.Function.Arguments
		}
	}
	if err := scanner.Err(); err != nil {
		return res, err
	}
	for i := 0; i < len(tcAcc); i++ {
		if tc, ok := tcAcc[i]; ok {
			_ = json.Unmarshal([]byte(tc.Raw), &tc.Input)
			if tc.Input == nil {
				tc.Input = map[string]any{}
			}
			res.ToolCalls = append(res.ToolCalls, *tc)
		}
	}
	if res.FinishReason == "" {
		res.FinishReason = "stop"
	}
	return res, nil
}

func (c *Client) completeAnthropic(
	ctx context.Context,
	baseURL, apiKey, modelID string,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	var sysPrompt string
	antMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		if m.Role == "system" {
			sysPrompt = m.Content
			continue
		}
		role := m.Role
		if role == "tool" {
			role = "user"
			antMsgs = append(antMsgs, map[string]any{
				"role": role,
				"content": []map[string]any{{
					"type":        "tool_result",
					"tool_use_id": m.ToolCallID,
					"content":     m.Content,
				}},
			})
			continue
		}
		if len(m.ToolCalls) > 0 {
			blocks := []map[string]any{}
			if m.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": tc.Input,
				})
			}
			antMsgs = append(antMsgs, map[string]any{"role": "assistant", "content": blocks})
			continue
		}
		antMsgs = append(antMsgs, map[string]any{"role": role, "content": m.Content})
	}

	payload := map[string]any{
		"model":      modelID,
		"max_tokens": 8192,
		"messages":   antMsgs,
	}
	if sysPrompt != "" {
		payload["system"] = sysPrompt
	}
	if len(tools) > 0 {
		antTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			antTools = append(antTools, map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": t.Parameters,
			})
		}
		payload["tools"] = antTools
	}

	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/messages", bytes.NewReader(body))
	if err != nil {
		return CompletionResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return CompletionResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CompletionResult{}, formatProviderError("anthropic", resp.StatusCode, errBody)
	}

	var parsed struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type  string         `json:"type"`
			Text  string         `json:"text"`
			ID    string         `json:"id"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		} `json:"content"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return CompletionResult{}, err
	}
	res := CompletionResult{
		FinishReason: parsed.StopReason,
		InputTokens:  parsed.Usage.InputTokens,
		OutputTokens: parsed.Usage.OutputTokens,
	}
	for _, b := range parsed.Content {
		switch b.Type {
		case "text":
			res.Text += b.Text
			if onDelta != nil {
				onDelta("text", b.Text)
			}
		case "thinking":
			res.Reasoning += b.Text
			if onDelta != nil {
				onDelta("reasoning", b.Text)
			}
		case "tool_use":
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Input: b.Input})
		}
	}
	return res, nil
}

func (c *Client) completeGemini(
	ctx context.Context,
	baseURL, apiKey, modelID string,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	contents := []map[string]any{}
	var sysParts []map[string]any
	for _, m := range messages {
		if m.Role == "system" {
			sysParts = append(sysParts, map[string]any{"text": m.Content})
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, map[string]any{
			"role":  role,
			"parts": []map[string]any{{"text": m.Content}},
		})
	}
	payload := map[string]any{"contents": contents}
	if len(sysParts) > 0 {
		payload["systemInstruction"] = map[string]any{"parts": sysParts}
	}
	if len(tools) > 0 {
		decls := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			decls = append(decls, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			})
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}

	body, _ := json.Marshal(payload)
	endpoint := fmt.Sprintf("%s/models/%s:generateContent?key=%s", baseURL, modelID, apiKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return CompletionResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return CompletionResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CompletionResult{}, formatProviderError("gemini", resp.StatusCode, errBody)
	}

	var parsed struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text         string `json:"text"`
					FunctionCall *struct {
						Name string         `json:"name"`
						Args map[string]any `json:"args"`
					} `json:"functionCall"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return CompletionResult{}, err
	}
	res := CompletionResult{
		InputTokens:  parsed.UsageMetadata.PromptTokenCount,
		OutputTokens: parsed.UsageMetadata.CandidatesTokenCount,
	}
	if len(parsed.Candidates) > 0 {
		res.FinishReason = strings.ToLower(parsed.Candidates[0].FinishReason)
		for idx, p := range parsed.Candidates[0].Content.Parts {
			if p.Text != "" {
				res.Text += p.Text
				if onDelta != nil {
					onDelta("text", p.Text)
				}
			}
			if p.FunctionCall != nil {
				res.ToolCalls = append(res.ToolCalls, ToolCall{
					ID:    fmt.Sprintf("call_%d", idx),
					Name:  p.FunctionCall.Name,
					Input: p.FunctionCall.Args,
				})
			}
		}
	}
	return res, nil
}
