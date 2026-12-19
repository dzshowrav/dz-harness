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
	"strconv"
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
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Input            map[string]any `json:"input"`
	Raw              string         `json:"raw,omitempty"`
	ThoughtSignature string         `json:"thoughtSignature,omitempty"`
}

// ImagePart carries a base64-encoded image attachment for multimodal vision requests.
type ImagePart struct {
	Mime string `json:"mime"`
	Data string `json:"data"`
	Name string `json:"name,omitempty"`
}

// Message represents a turn in the LLM conversation.
type Message struct {
	Role       string      `json:"role"` // "system", "user", "assistant", "tool"
	Content    string      `json:"content,omitempty"`
	Images     []ImagePart `json:"images,omitempty"`
	ToolCalls  []ToolCall  `json:"tool_calls,omitempty"`
	ToolCallID string      `json:"tool_call_id,omitempty"`
	Name       string      `json:"name,omitempty"`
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

// variantBudget maps a thinking level name to an effort string and token budget.
func variantBudget(variant string) (effort string, budget int) {
	switch strings.ToLower(strings.TrimSpace(variant)) {
	case "off", "none":
		return "none", 0
	case "minimal":
		return "minimal", 1024
	case "low":
		return "low", 2048
	case "medium":
		return "medium", 8192
	case "high":
		return "high", 16384
	case "xhigh":
		return "xhigh", 24576
	case "max":
		return "high", 32768
	default:
		return "", -1
	}
}

// isGeminiThinkingModel checks whether a Gemini model ID supports thinking summaries.
func isGeminiThinkingModel(modelID string) bool {
	ml := strings.ToLower(modelID)
	return strings.Contains(ml, "gemini-2.5") ||
		strings.Contains(ml, "gemini-3") ||
		strings.Contains(ml, "gemini-4") ||
		strings.Contains(ml, "flash-latest") ||
		strings.Contains(ml, "pro-latest") ||
		strings.Contains(ml, "thinking") ||
		strings.Contains(ml, "hydrogen")
}

// isGeminiThinkingLevelModel returns true for Gemini 3.x/4.x/-latest models that prefer thinkingLevel over thinkingBudget.
func isGeminiThinkingLevelModel(modelID string) bool {
	ml := strings.ToLower(modelID)
	return strings.Contains(ml, "gemini-3") ||
		strings.Contains(ml, "gemini-4") ||
		strings.Contains(ml, "flash-latest") ||
		strings.Contains(ml, "pro-latest") ||
		strings.Contains(ml, "hydrogen") ||
		strings.Contains(ml, "neon") ||
		strings.Contains(ml, "carbon") ||
		strings.Contains(ml, "argon")
}

func geminiThinkingLevel(effort string) string {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "off", "minimal":
		return "MINIMAL"
	case "low":
		return "LOW"
	case "high", "xhigh", "max":
		return "HIGH"
	default:
		return "MEDIUM"
	}
}

func isAnthropicThinkingModel(modelID string) bool {
	ml := strings.ToLower(modelID)
	return strings.Contains(ml, "claude-3-7") ||
		strings.Contains(ml, "claude-3.7") ||
		strings.Contains(ml, "claude-sonnet-4") ||
		strings.Contains(ml, "claude-opus-4") ||
		strings.Contains(ml, "claude-haiku-4") ||
		strings.Contains(ml, "thinking")
}

func isOpenAIThinkingModel(modelID string) bool {
	ml := strings.ToLower(modelID)
	return strings.HasPrefix(ml, "o1") ||
		strings.HasPrefix(ml, "o3") ||
		strings.HasPrefix(ml, "o4") ||
		strings.Contains(ml, "/o1") ||
		strings.Contains(ml, "/o3") ||
		strings.Contains(ml, "/o4") ||
		strings.Contains(ml, "gpt-5") ||
		strings.Contains(ml, "deepseek-r1") ||
		strings.Contains(ml, "reasoner") ||
		strings.Contains(ml, "thinking") ||
		strings.Contains(ml, "qwq") ||
		strings.Contains(ml, "qwen3")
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
	variant, _ := cfg["variant"].(string)
	thinkingEnabled := true
	if tv, ok := cfg["thinking"].(bool); ok {
		thinkingEnabled = tv
	}
	switch {
	case wire == "anthropic":
		return c.completeAnthropic(ctx, baseURL, apiKey, modelID, variant, thinkingEnabled, messages, tools, onDelta)
	case wire == "gemini":
		return c.completeGemini(ctx, baseURL, apiKey, modelID, variant, thinkingEnabled, messages, tools, onDelta)
	case shouldUseResponsesAPI(providerID, modelID, wire):
		return c.completeOpenAIResponses(ctx, baseURL, apiKey, modelID, variant, thinkingEnabled, messages, tools, onDelta)
	default:
		return c.completeOpenAI(ctx, baseURL, apiKey, modelID, variant, thinkingEnabled, messages, tools, onDelta)
	}
}

func (c *Client) doJSONWithRetry(ctx context.Context, endpoint string, body []byte, headers map[string]string) (*http.Response, error) {
	const maxAttempts = 3
	backoff := 400 * time.Millisecond
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			if v != "" {
				req.Header.Set(k, v)
			}
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if attempt == maxAttempts-1 || ctx.Err() != nil {
				return nil, err
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
			backoff *= 2
			continue
		}
		retryable := resp.StatusCode == 429 || resp.StatusCode == 500 || resp.StatusCode == 502 || resp.StatusCode == 503 || resp.StatusCode == 529
		if !retryable || attempt == maxAttempts-1 {
			return resp, nil
		}
		peek, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		// Do not retry non-transient quota refusal walls (e.g. FreeUsageLimitError).
		if strings.Contains(string(peek), "FreeUsageLimitError") {
			resp.Body = io.NopCloser(bytes.NewReader(peek))
			return resp, nil
		}
		wait := backoff
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if secs, perr := strconv.Atoi(ra); perr == nil && secs > 0 && secs <= 15 {
				wait = time.Duration(secs) * time.Second
			}
		}
		_ = resp.Body.Close()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		backoff *= 2
	}
	return nil, lastErr
}

func (c *Client) completeOpenAI(
	ctx context.Context,
	baseURL, apiKey, modelID, variant string,
	thinkingEnabled bool,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	oaiMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		entry := map[string]any{"role": m.Role, "content": m.Content}
		if len(m.Images) > 0 && m.Role == "user" {
			parts := make([]map[string]any, 0, len(m.Images)+1)
			if m.Content != "" {
				parts = append(parts, map[string]any{"type": "text", "text": m.Content})
			}
			for _, img := range m.Images {
				mime := img.Mime
				if mime == "" {
					mime = "image/png"
				}
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]any{"url": "data:" + mime + ";base64," + img.Data},
				})
			}
			entry["content"] = parts
		}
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
		// OpenAI Chat Completions rejects image parts inside role:"tool"; emit a follow-up user turn for image attachments.
		if m.Role == "tool" && len(m.Images) > 0 {
			var parts []map[string]any
			for _, img := range m.Images {
				mime := img.Mime
				if mime == "" {
					mime = "image/png"
				}
				if !strings.HasPrefix(mime, "image/") {
					continue
				}
				parts = append(parts, map[string]any{
					"type":      "image_url",
					"image_url": map[string]any{"url": "data:" + mime + ";base64," + img.Data},
				})
			}
			if len(parts) > 0 {
				parts = append([]map[string]any{{"type": "text", "text": "Attached media returned by tool " + m.Name + ":"}}, parts...)
				oaiMsgs = append(oaiMsgs, map[string]any{"role": "user", "content": parts})
			}
		}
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
	baseLower := strings.ToLower(baseURL)
	isOpenRouter := strings.Contains(baseLower, "openrouter.ai")
	isStrictOpenAI := strings.Contains(baseLower, "api.openai.com")
	if thinkingEnabled && !isStrictOpenAI {
		payload["include_reasoning"] = true
	}
	if effort, _ := variantBudget(variant); effort != "" {
		if isOpenRouter {
			payload["reasoning"] = map[string]any{"effort": effort}
		} else if effort != "none" {
			payload["reasoning_effort"] = effort
		}
	} else if thinkingEnabled && isOpenAIThinkingModel(modelID) && !isOpenRouter {
		payload["reasoning_effort"] = "medium"
	}

	body, _ := json.Marshal(payload)
	hdrs := map[string]string{}
	if apiKey != "" {
		hdrs["Authorization"] = "Bearer " + apiKey
	}
	resp, err := c.doJSONWithRetry(ctx, baseURL+"/chat/completions", body, hdrs)
	if err != nil {
		return CompletionResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusBadRequest {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		errLower := strings.ToLower(string(errBody))
		if strings.Contains(errLower, "reasoning_effort") || strings.Contains(errLower, "include_reasoning") || strings.Contains(errLower, "reasoning") {
			_ = resp.Body.Close()
			delete(payload, "reasoning_effort")
			delete(payload, "include_reasoning")
			delete(payload, "reasoning")
			body, _ = json.Marshal(payload)
			resp, err = c.doJSONWithRetry(ctx, baseURL+"/chat/completions", body, hdrs)
			if err != nil {
				return CompletionResult{}, err
			}
			defer resp.Body.Close()
		} else {
			return CompletionResult{}, formatProviderError("provider", resp.StatusCode, errBody)
		}
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CompletionResult{}, formatProviderError("provider", resp.StatusCode, errBody)
	}

	var res CompletionResult
	tcAcc := map[int]*ToolCall{}
	emit := func(kind, delta string) {
		if delta == "" {
			return
		}
		if kind == "reasoning" {
			res.Reasoning += delta
		} else {
			res.Text += delta
		}
		if onDelta != nil {
			onDelta(kind, delta)
		}
	}
	splitter := newThinkSplitter(emit)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	sawSSE := false
	var rawNonSSE strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			if !sawSSE && strings.TrimSpace(line) != "" {
				rawNonSSE.WriteString(line)
			}
			continue
		}
		sawSSE = true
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
					Reasoning        string `json:"reasoning"`
					Thinking         string `json:"thinking"`
					Thought          string `json:"thought"`
					ReasoningDetails []struct {
						Text    string `json:"text"`
						Summary string `json:"summary"`
					} `json:"reasoning_details"`
					ToolCalls []struct {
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
			emit("reasoning", ch.Delta.ReasoningContent)
		} else if ch.Delta.Reasoning != "" {
			emit("reasoning", ch.Delta.Reasoning)
		} else if ch.Delta.Thinking != "" {
			emit("reasoning", ch.Delta.Thinking)
		} else if ch.Delta.Thought != "" {
			emit("reasoning", ch.Delta.Thought)
		} else {
			for _, rd := range ch.Delta.ReasoningDetails {
				if rd.Text != "" {
					if res.Reasoning != "" && rd.Text == res.Reasoning && len(rd.Text) > 20 {
						continue
					}
					emit("reasoning", rd.Text)
				} else if rd.Summary != "" {
					emit("reasoning", rd.Summary)
				}
			}
		}
		if ch.Delta.Content != "" {
			splitter.Push(ch.Delta.Content)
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
	splitter.Flush()
	if !sawSSE && rawNonSSE.Len() > 0 {
		parseOpenAINonSSE([]byte(rawNonSSE.String()), &res, emit)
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
	baseURL, apiKey, modelID, variant string,
	thinkingEnabled bool,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	var sysParts []string
	antMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		if m.Role == "system" {
			if strings.TrimSpace(m.Content) != "" {
				sysParts = append(sysParts, m.Content)
			}
			continue
		}
		role := m.Role
		if role == "tool" {
			var toolContent any = m.Content
			if len(m.Images) > 0 {
				cblocks := []map[string]any{{"type": "text", "text": m.Content}}
				for _, img := range m.Images {
					mime := img.Mime
					if mime == "" {
						mime = "image/png"
					}
					if mime == "application/pdf" {
						cblocks = append(cblocks, map[string]any{
							"type": "document",
							"source": map[string]any{
								"type":       "base64",
								"media_type": mime,
								"data":       img.Data,
							},
						})
					} else {
						cblocks = append(cblocks, map[string]any{
							"type": "image",
							"source": map[string]any{
								"type":       "base64",
								"media_type": mime,
								"data":       img.Data,
							},
						})
					}
				}
				toolContent = cblocks
			}
			block := map[string]any{
				"type":        "tool_result",
				"tool_use_id": m.ToolCallID,
				"content":     toolContent,
			}
			// Merge consecutive tool_result blocks into a single user turn (Anthropic strict role alternation).
			if len(antMsgs) > 0 && antMsgs[len(antMsgs)-1]["role"] == "user" {
				if existing, ok := antMsgs[len(antMsgs)-1]["content"].([]map[string]any); ok {
					antMsgs[len(antMsgs)-1]["content"] = append(existing, block)
					continue
				}
			}
			antMsgs = append(antMsgs, map[string]any{
				"role":    "user",
				"content": []map[string]any{block},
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
		if len(m.Images) > 0 && role == "user" {
			blocks := make([]map[string]any, 0, len(m.Images)+1)
			for _, img := range m.Images {
				mime := img.Mime
				if mime == "" {
					mime = "image/png"
				}
				blocks = append(blocks, map[string]any{
					"type": "image",
					"source": map[string]any{
						"type":       "base64",
						"media_type": mime,
						"data":       img.Data,
					},
				})
			}
			if m.Content != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
			}
			antMsgs = append(antMsgs, map[string]any{"role": role, "content": blocks})
			continue
		}
		antMsgs = append(antMsgs, map[string]any{"role": role, "content": m.Content})
	}
	sysPrompt := strings.Join(sysParts, "\n\n")

	maxToks := 8192
	payload := map[string]any{
		"model":      modelID,
		"max_tokens": maxToks,
		"messages":   antMsgs,
		"stream":     true,
	}
	if effort, budget := variantBudget(variant); effort == "none" {
		payload["thinking"] = map[string]any{"type": "disabled"}
	} else if budget > 0 {
		if maxToks <= budget {
			payload["max_tokens"] = budget + 4096
		}
		payload["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	} else if thinkingEnabled && isAnthropicThinkingModel(modelID) {
		const defBudget = 8192
		if maxToks <= defBudget {
			payload["max_tokens"] = defBudget + 4096
		}
		payload["thinking"] = map[string]any{"type": "enabled", "budget_tokens": defBudget}
	}
	if sysPrompt != "" {
		payload["system"] = []map[string]any{{
			"type":          "text",
			"text":          sysPrompt,
			"cache_control": map[string]any{"type": "ephemeral"},
		}}
	}
	if len(tools) > 0 {
		antTools := make([]map[string]any, 0, len(tools))
		for i, t := range tools {
			entry := map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": t.Parameters,
			}
			if i == len(tools)-1 {
				entry["cache_control"] = map[string]any{"type": "ephemeral"}
			}
			antTools = append(antTools, entry)
		}
		payload["tools"] = antTools
	}

	body, _ := json.Marshal(payload)
	antHeaders := map[string]string{
		"x-api-key":         apiKey,
		"anthropic-version": "2023-06-01",
	}
	resp, err := c.doJSONWithRetry(ctx, baseURL+"/messages", body, antHeaders)
	if err != nil {
		return CompletionResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusBadRequest {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if strings.Contains(strings.ToLower(string(errBody)), "thinking") {
			_ = resp.Body.Close()
			delete(payload, "thinking")
			payload["max_tokens"] = 8192
			body, _ = json.Marshal(payload)
			resp, err = c.doJSONWithRetry(ctx, baseURL+"/messages", body, antHeaders)
			if err != nil {
				return CompletionResult{}, err
			}
			defer resp.Body.Close()
		} else {
			return CompletionResult{}, formatProviderError("anthropic", resp.StatusCode, errBody)
		}
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CompletionResult{}, formatProviderError("anthropic", resp.StatusCode, errBody)
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		return parseAnthropicSSE(resp.Body, onDelta)
	}
	var parsed struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type     string         `json:"type"`
			Text     string         `json:"text"`
			Thinking string         `json:"thinking"`
			ID       string         `json:"id"`
			Name     string         `json:"name"`
			Input    map[string]any `json:"input"`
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
			t := b.Thinking
			if t == "" {
				t = b.Text
			}
			res.Reasoning += t
			if onDelta != nil {
				onDelta("reasoning", t)
			}
		case "tool_use":
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: b.ID, Name: b.Name, Input: b.Input})
		}
	}
	return res, nil
}

func omitsGeminiCallIDs(modelID string) bool {
	ml := strings.ToLower(strings.TrimSpace(modelID))
	return strings.Contains(ml, "gemini-1.") || strings.Contains(ml, "gemini-2.") ||
		strings.Contains(ml, "gemini-1-") || strings.Contains(ml, "gemini-2-")
}

func (c *Client) completeGemini(
	ctx context.Context,
	baseURL, apiKey, modelID, variant string,
	thinkingEnabled bool,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	omitIDs := omitsGeminiCallIDs(modelID)
	contents := []map[string]any{}
	var sysParts []map[string]any
	for _, m := range messages {
		if m.Role == "system" {
			sysParts = append(sysParts, map[string]any{"text": m.Content})
			continue
		}
		if m.Role == "tool" {
			fnName := m.Name
			if fnName == "" {
				fnName = m.ToolCallID
			}
			fr := map[string]any{
				"name":     fnName,
				"response": map[string]any{"result": m.Content},
			}
			if !omitIDs && m.ToolCallID != "" {
				fr["id"] = m.ToolCallID
			}
			part := map[string]any{
				"functionResponse": fr,
			}
			turnParts := []map[string]any{part}
			for _, img := range m.Images {
				mime := img.Mime
				if mime == "" {
					mime = "image/png"
				}
				turnParts = append(turnParts, map[string]any{
					"inlineData": map[string]any{"mimeType": mime, "data": img.Data},
				})
			}
			// Merge consecutive functionResponse parts into one user turn (strict Gemini alternation).
			if len(contents) > 0 && contents[len(contents)-1]["role"] == "user" {
				if existing, ok := contents[len(contents)-1]["parts"].([]map[string]any); ok && len(existing) > 0 {
					if _, isFR := existing[0]["functionResponse"]; isFR {
						contents[len(contents)-1]["parts"] = append(existing, turnParts...)
						continue
					}
				}
			}
			contents = append(contents, map[string]any{
				"role":  "user",
				"parts": turnParts,
			})
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		parts := []map[string]any{}
		if m.Content != "" {
			parts = append(parts, map[string]any{"text": m.Content})
		}
		for _, img := range m.Images {
			mime := img.Mime
			if mime == "" {
				mime = "image/png"
			}
			parts = append(parts, map[string]any{
				"inlineData": map[string]any{"mimeType": mime, "data": img.Data},
			})
		}
		for idx, tc := range m.ToolCalls {
			args := tc.Input
			if args == nil {
				args = map[string]any{}
			}
			fc := map[string]any{"name": tc.Name, "args": args}
			if !omitIDs && tc.ID != "" {
				fc["id"] = tc.ID
			}
			part := map[string]any{
				"functionCall": fc,
			}
			sig := tc.ThoughtSignature
			if sig == "" && (idx == 0 || m.ToolCalls[0].ThoughtSignature == "") {
				// Official Gemini sentinel for legacy/cross-provider function calls lacking a saved signature.
				sig = "skip_thought_signature_validator"
			}
			if sig != "" {
				part["thoughtSignature"] = sig
			}
			parts = append(parts, part)
		}
		if len(parts) == 0 {
			parts = append(parts, map[string]any{"text": ""})
		}
		contents = append(contents, map[string]any{
			"role":  role,
			"parts": parts,
		})
	}
	payload := map[string]any{"contents": contents}
	effort, budget := variantBudget(variant)
	if isGeminiThinkingLevelModel(modelID) {
		if effort == "none" {
			payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{
				"thinkingLevel":   "MINIMAL",
				"includeThoughts": false,
			}}
		} else if effort != "" || thinkingEnabled {
			lvl := geminiThinkingLevel(effort)
			payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{
				"thinkingLevel":   lvl,
				"includeThoughts": thinkingEnabled,
			}}
		}
	} else if effort == "none" {
		payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{"thinkingBudget": 0}}
	} else if budget > 0 {
		payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{
			"thinkingBudget":  budget,
			"includeThoughts": thinkingEnabled,
		}}
	} else if thinkingEnabled && isGeminiThinkingModel(modelID) {
		payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{
			"thinkingBudget":  -1,
			"includeThoughts": true,
		}}
	}
	if len(sysParts) > 0 {
		payload["systemInstruction"] = map[string]any{"parts": sysParts}
	}
	if len(tools) > 0 {
		decls := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			decl := map[string]any{
				"name":        t.Name,
				"description": t.Description,
			}
			if params := sanitizeGeminiSchema(t.Parameters); len(params) > 0 {
				if typ, _ := params["type"].(string); typ == "object" {
					if props, _ := params["properties"].(map[string]any); len(props) > 0 {
						decl["parameters"] = params
					}
				} else {
					decl["parameters"] = params
				}
			}
			decls = append(decls, decl)
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}

	body, _ := json.Marshal(payload)
	endpoint := fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse&key=%s", baseURL, modelID, apiKey)
	resp, err := c.doJSONWithRetry(ctx, endpoint, body, nil)
	if err != nil {
		return CompletionResult{}, err
	}
	defer resp.Body.Close()

	for retry := 0; retry < 2 && resp.StatusCode == http.StatusBadRequest; retry++ {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		errLower := strings.ToLower(string(errBody))
		if !strings.Contains(errLower, "thinking") && !strings.Contains(errLower, "includethoughts") {
			return CompletionResult{}, formatProviderError("gemini", resp.StatusCode, errBody)
		}
		_ = resp.Body.Close()
		gc, _ := payload["generationConfig"].(map[string]any)
		tc, _ := gc["thinkingConfig"].(map[string]any)
		if _, hasLevel := tc["thinkingLevel"]; hasLevel && retry == 0 {
			// Fallback: swap thinkingLevel -> thinkingBudget (or includeThoughts only) without dropping includeThoughts.
			if budget > 0 {
				payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{
					"thinkingBudget":  budget,
					"includeThoughts": thinkingEnabled,
				}}
			} else if thinkingEnabled {
				payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{
					"includeThoughts": true,
				}}
			} else {
				delete(payload, "generationConfig")
			}
		} else if _, hasBudget := tc["thinkingBudget"]; hasBudget && thinkingEnabled && retry == 0 {
			// Fallback: preserve includeThoughts while letting Gemini pick dynamic thinking budget.
			payload["generationConfig"] = map[string]any{"thinkingConfig": map[string]any{
				"includeThoughts": true,
			}}
		} else {
			delete(payload, "generationConfig")
		}
		body, _ = json.Marshal(payload)
		resp, err = c.doJSONWithRetry(ctx, endpoint, body, nil)
		if err != nil {
			return CompletionResult{}, err
		}
		defer resp.Body.Close()
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CompletionResult{}, formatProviderError("gemini", resp.StatusCode, errBody)
	}

	type geminiChunk struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text             string `json:"text"`
					Thought          bool   `json:"thought"`
					ThoughtSignature string `json:"thoughtSignature"`
					FunctionCall     *struct {
						ID   string         `json:"id"`
						Name string         `json:"name"`
						Args map[string]any `json:"args"`
					} `json:"functionCall"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
			ThoughtsTokenCount   int64 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}

	var res CompletionResult
	emit := func(kind, delta string) {
		if delta == "" {
			return
		}
		if kind == "reasoning" {
			res.Reasoning += delta
		} else {
			res.Text += delta
		}
		if onDelta != nil {
			onDelta(kind, delta)
		}
	}
	splitter := newThinkSplitter(emit)
	consume := func(parsed geminiChunk) {
		if parsed.UsageMetadata.PromptTokenCount > 0 {
			res.InputTokens = parsed.UsageMetadata.PromptTokenCount
		}
		if parsed.UsageMetadata.CandidatesTokenCount > 0 || parsed.UsageMetadata.ThoughtsTokenCount > 0 {
			res.OutputTokens = parsed.UsageMetadata.CandidatesTokenCount + parsed.UsageMetadata.ThoughtsTokenCount
		}
		if len(parsed.Candidates) == 0 {
			return
		}
		if parsed.Candidates[0].FinishReason != "" {
			res.FinishReason = strings.ToLower(parsed.Candidates[0].FinishReason)
		}
		for _, p := range parsed.Candidates[0].Content.Parts {
			if p.Text != "" {
				if p.Thought {
					emit("reasoning", p.Text)
				} else {
					splitter.Push(p.Text)
				}
			}
			if p.FunctionCall != nil {
				callID := p.FunctionCall.ID
				if callID == "" {
					callID = fmt.Sprintf("call_%d", len(res.ToolCalls))
				}
				res.ToolCalls = append(res.ToolCalls, ToolCall{
					ID:               callID,
					Name:             p.FunctionCall.Name,
					Input:            p.FunctionCall.Args,
					ThoughtSignature: p.ThoughtSignature,
				})
			}
		}
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" || data == "[DONE]" {
				continue
			}
			var chunk geminiChunk
			if json.Unmarshal([]byte(data), &chunk) == nil {
				consume(chunk)
			}
		}
		if err := scanner.Err(); err != nil {
			splitter.Flush()
			return res, err
		}
	} else {
		var single geminiChunk
		if err := json.NewDecoder(resp.Body).Decode(&single); err != nil {
			return CompletionResult{}, err
		}
		consume(single)
	}
	splitter.Flush()
	if res.FinishReason == "" {
		res.FinishReason = "stop"
	}
	return res, nil
}

// sanitizeGeminiSchema converts generic JSON Schema 2020-12 / MCP schemas into Google Gemini's strict Schema subset.
func sanitizeGeminiSchema(raw any) map[string]any {
	src, ok := raw.(map[string]any)
	if !ok || len(src) == 0 {
		return nil
	}
	out := map[string]any{}
	nullable := false
	if nb, ok := src["nullable"].(bool); ok && nb {
		nullable = true
	}

	// Resolve scalar type (or first non-null entry from array type / anyOf / oneOf).
	var typeVal string
	switch tv := src["type"].(type) {
	case string:
		typeVal = strings.ToLower(strings.TrimSpace(tv))
	case []string:
		for _, item := range tv {
			s := strings.ToLower(strings.TrimSpace(item))
			if s == "null" {
				nullable = true
			} else if typeVal == "" && s != "" {
				typeVal = s
			}
		}
	case []any:
		for _, item := range tv {
			s := strings.ToLower(strings.TrimSpace(fmt.Sprint(item)))
			if s == "null" {
				nullable = true
			} else if typeVal == "" && s != "" {
				typeVal = s
			}
		}
	}

	var unionFallback map[string]any
	if typeVal == "" {
		for _, uk := range []string{"anyOf", "oneOf"} {
			if arr, ok := src[uk].([]any); ok {
				for _, cand := range arr {
					cm, ok := cand.(map[string]any)
					if !ok {
						continue
					}
					if fmt.Sprint(cm["type"]) == "null" {
						nullable = true
						continue
					}
					if unionFallback == nil {
						unionFallback = cm
					}
				}
			}
		}
		if unionFallback != nil {
			san := sanitizeGeminiSchema(unionFallback)
			for k, v := range san {
				out[k] = v
			}
			if _, ok := out["type"].(string); ok {
				typeVal = fmt.Sprint(out["type"])
			}
		}
	}

	if typeVal == "null" {
		typeVal = "string"
		nullable = true
	}
	if typeVal != "" {
		out["type"] = typeVal
	}
	if nullable {
		out["nullable"] = true
	}

	for _, copyKey := range []string{"format", "description", "minimum", "maximum", "minItems", "maxItems"} {
		if v, exists := src[copyKey]; exists && v != nil {
			if copyKey == "description" && fmt.Sprint(v) == "" {
				continue
			}
			out[copyKey] = v
		}
	}

	if enumRaw, exists := src["enum"]; exists {
		var enums []string
		switch ev := enumRaw.(type) {
		case []string:
			enums = append(enums, ev...)
		case []any:
			for _, it := range ev {
				if it != nil {
					enums = append(enums, fmt.Sprint(it))
				}
			}
		}
		if len(enums) > 0 {
			out["enum"] = enums
			if _, hasT := out["type"]; !hasT {
				out["type"] = "string"
			}
		}
	}

	if propsRaw, ok := src["properties"].(map[string]any); ok {
		cleanProps := map[string]any{}
		for pk, pv := range propsRaw {
			if sanProp := sanitizeGeminiSchema(pv); len(sanProp) > 0 {
				cleanProps[pk] = sanProp
			}
		}
		if len(cleanProps) > 0 {
			out["properties"] = cleanProps
			if _, hasT := out["type"]; !hasT {
				out["type"] = "object"
			}
		}
	}

	if itemsRaw, exists := src["items"]; exists {
		if sanItems := sanitizeGeminiSchema(itemsRaw); len(sanItems) > 0 {
			out["items"] = sanItems
		}
	}
	if out["type"] == "array" {
		if _, hasItems := out["items"]; !hasItems {
			out["items"] = map[string]any{"type": "string"}
		}
	}

	if cleanProps, ok := out["properties"].(map[string]any); ok && len(cleanProps) > 0 {
		var req []string
		switch rv := src["required"].(type) {
		case []string:
			for _, rk := range rv {
				if _, exists := cleanProps[rk]; exists {
					req = append(req, rk)
				}
			}
		case []any:
			for _, rk := range rv {
				s := fmt.Sprint(rk)
				if _, exists := cleanProps[s]; exists {
					req = append(req, s)
				}
			}
		}
		if len(req) > 0 {
			out["required"] = req
		}
	}

	return out
}

// thinkSplitter separates inline <think>...</think> and <thought>...</thought> blocks
// from streamed assistant text across arbitrary chunk boundaries.
type thinkSplitter struct {
	emit    func(kind, delta string)
	inThink bool
	closeTag string
	buf     string
}

func newThinkSplitter(emit func(kind, delta string)) *thinkSplitter {
	return &thinkSplitter{emit: emit}
}

func (ts *thinkSplitter) Push(chunk string) {
	ts.buf += chunk
	for len(ts.buf) > 0 {
		if !ts.inThink {
			candidates := []struct {
				open, close string
			}{
				{"<think>", "</think>"},
				{"<thought>", "</thought>"},
				{"<thinking>", "</thinking>"},
			}
			idx := -1
			openLen := 0
			closeTag := ""
			for _, cand := range candidates {
				if pos := strings.Index(ts.buf, cand.open); pos >= 0 && (idx < 0 || pos < idx) {
					idx = pos
					openLen = len(cand.open)
					closeTag = cand.close
				}
			}
			if idx >= 0 {
				if idx > 0 {
					ts.emit("text", ts.buf[:idx])
				}
				ts.buf = ts.buf[idx+openLen:]
				ts.inThink = true
				ts.closeTag = closeTag
				continue
			}
			// Hold back a potential partial opening tag at the tail.
			hold := partialTagTail(ts.buf, "<think>", "<thought>", "<thinking>")
			if hold > 0 {
				if len(ts.buf) > hold {
					ts.emit("text", ts.buf[:len(ts.buf)-hold])
					ts.buf = ts.buf[len(ts.buf)-hold:]
				}
				return
			}
			ts.emit("text", ts.buf)
			ts.buf = ""
			return
		}
		idx := strings.Index(ts.buf, ts.closeTag)
		if idx >= 0 {
			if idx > 0 {
				ts.emit("reasoning", ts.buf[:idx])
			}
			ts.buf = ts.buf[idx+len(ts.closeTag):]
			ts.inThink = false
			ts.closeTag = ""
			continue
		}
		hold := partialTagTail(ts.buf, ts.closeTag)
		if hold > 0 {
			if len(ts.buf) > hold {
				ts.emit("reasoning", ts.buf[:len(ts.buf)-hold])
				ts.buf = ts.buf[len(ts.buf)-hold:]
			}
			return
		}
		ts.emit("reasoning", ts.buf)
		ts.buf = ""
		return
	}
}

func (ts *thinkSplitter) Flush() {
	if ts.buf == "" {
		return
	}
	if ts.inThink {
		ts.emit("reasoning", ts.buf)
	} else {
		ts.emit("text", ts.buf)
	}
	ts.buf = ""
}

func partialTagTail(s string, tags ...string) int {
	maxHold := 0
	for _, tag := range tags {
		limit := len(tag) - 1
		if limit > len(s) {
			limit = len(s)
		}
		for n := limit; n >= 1; n-- {
			if strings.HasSuffix(s, tag[:n]) {
				if n > maxHold {
					maxHold = n
				}
				break
			}
		}
	}
	return maxHold
}

func parseOpenAINonSSE(raw []byte, res *CompletionResult, emit func(kind, delta string)) {
	var parsed struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				Thinking         string `json:"thinking"`
				Thought          string `json:"thought"`
				ReasoningDetails []struct {
					Text    string `json:"text"`
					Summary string `json:"summary"`
				} `json:"reasoning_details"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return
	}
	if parsed.Usage != nil {
		res.InputTokens = parsed.Usage.PromptTokens
		res.OutputTokens = parsed.Usage.CompletionTokens
	}
	if len(parsed.Choices) == 0 {
		return
	}
	ch := parsed.Choices[0]
	res.FinishReason = ch.FinishReason
	if ch.Message.ReasoningContent != "" {
		emit("reasoning", ch.Message.ReasoningContent)
	} else if ch.Message.Reasoning != "" {
		emit("reasoning", ch.Message.Reasoning)
	} else if ch.Message.Thinking != "" {
		emit("reasoning", ch.Message.Thinking)
	} else if ch.Message.Thought != "" {
		emit("reasoning", ch.Message.Thought)
	} else {
		for _, rd := range ch.Message.ReasoningDetails {
			if rd.Text != "" {
				emit("reasoning", rd.Text)
			} else if rd.Summary != "" {
				emit("reasoning", rd.Summary)
			}
		}
	}
	if ch.Message.Content != "" {
		sp := newThinkSplitter(emit)
		sp.Push(ch.Message.Content)
		sp.Flush()
	}
	for _, tc := range ch.Message.ToolCalls {
		var inp map[string]any
		_ = json.Unmarshal([]byte(tc.Function.Arguments), &inp)
		if inp == nil {
			inp = map[string]any{}
		}
		res.ToolCalls = append(res.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Input: inp, Raw: tc.Function.Arguments})
	}
}

func parseAnthropicSSE(r io.Reader, onDelta func(kind, delta string)) (CompletionResult, error) {
	var res CompletionResult
	tcAcc := map[int]*ToolCall{}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		var ev struct {
			Type  string `json:"type"`
			Index int    `json:"index"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			ContentBlock struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Message struct {
				Usage struct {
					InputTokens int64 `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Usage struct {
				OutputTokens int64 `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "message_start":
			if ev.Message.Usage.InputTokens > 0 {
				res.InputTokens = ev.Message.Usage.InputTokens
			}
		case "content_block_start":
			if ev.ContentBlock.Type == "tool_use" {
				tcAcc[ev.Index] = &ToolCall{ID: ev.ContentBlock.ID, Name: ev.ContentBlock.Name}
			}
		case "content_block_delta":
			switch ev.Delta.Type {
			case "thinking_delta":
				if ev.Delta.Thinking != "" {
					res.Reasoning += ev.Delta.Thinking
					if onDelta != nil {
						onDelta("reasoning", ev.Delta.Thinking)
					}
				}
			case "text_delta":
				if ev.Delta.Text != "" {
					res.Text += ev.Delta.Text
					if onDelta != nil {
						onDelta("text", ev.Delta.Text)
					}
				}
			case "input_json_delta":
				if acc, ok := tcAcc[ev.Index]; ok {
					acc.Raw += ev.Delta.PartialJSON
				}
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				res.FinishReason = ev.Delta.StopReason
			}
			if ev.Usage.OutputTokens > 0 {
				res.OutputTokens = ev.Usage.OutputTokens
			}
		}
	}
	for i := 0; i < 64; i++ {
		if tc, ok := tcAcc[i]; ok {
			_ = json.Unmarshal([]byte(tc.Raw), &tc.Input)
			if tc.Input == nil {
				tc.Input = map[string]any{}
			}
			res.ToolCalls = append(res.ToolCalls, *tc)
		}
	}
	if res.FinishReason == "" {
		res.FinishReason = "end_turn"
	}
	return res, scanner.Err()
}
