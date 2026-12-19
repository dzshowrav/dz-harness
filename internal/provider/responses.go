package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

func shouldUseResponsesAPI(providerID, modelID, wire string) bool {
	if wire == "responses" || wire == "openai-responses" {
		return true
	}
	if wire != "openai" || providerID != "openai" {
		return false
	}
	low := strings.ToLower(modelID)
	return strings.Contains(low, "codex") ||
		strings.Contains(low, "gpt-5") ||
		strings.HasPrefix(low, "o3-pro") ||
		strings.HasPrefix(low, "o1-pro")
}

func (c *Client) completeOpenAIResponses(
	ctx context.Context,
	baseURL, apiKey, modelID, variant string,
	thinkingEnabled bool,
	messages []Message,
	tools []ToolSpec,
	onDelta func(kind, delta string),
) (CompletionResult, error) {
	var sysParts []string
	inputItems := make([]map[string]any, 0, len(messages))

	for _, m := range messages {
		switch m.Role {
		case "system":
			if s := strings.TrimSpace(m.Content); s != "" {
				sysParts = append(sysParts, s)
			}
		case "user":
			if len(m.Images) > 0 {
				parts := []map[string]any{}
				if m.Content != "" {
					parts = append(parts, map[string]any{"type": "input_text", "text": m.Content})
				}
				for _, img := range m.Images {
					mime := img.Mime
					if mime == "" {
						mime = "image/png"
					}
					if strings.HasPrefix(mime, "image/") {
						parts = append(parts, map[string]any{
							"type":      "input_image",
							"image_url": "data:" + mime + ";base64," + img.Data,
						})
					}
				}
				inputItems = append(inputItems, map[string]any{"role": "user", "content": parts})
			} else {
				inputItems = append(inputItems, map[string]any{"role": "user", "content": m.Content})
			}
		case "assistant":
			if m.Content != "" {
				inputItems = append(inputItems, map[string]any{
					"type":    "message",
					"role":    "assistant",
					"content": m.Content,
				})
			}
			for _, tc := range m.ToolCalls {
				argsBytes, _ := json.Marshal(tc.Input)
				callID := tc.ID
				if callID == "" {
					callID = fmt.Sprintf("call_%s", tc.Name)
				}
				inputItems = append(inputItems, map[string]any{
					"type":      "function_call",
					"call_id":   callID,
					"name":      tc.Name,
					"arguments": string(argsBytes),
				})
			}
		case "tool":
			var outVal any = m.Content
			if len(m.Images) > 0 {
				parts := []map[string]any{{"type": "input_text", "text": m.Content}}
				for _, img := range m.Images {
					mime := img.Mime
					if mime == "" {
						mime = "image/png"
					}
					if strings.HasPrefix(mime, "image/") {
						parts = append(parts, map[string]any{
							"type":      "input_image",
							"image_url": "data:" + mime + ";base64," + img.Data,
						})
					}
				}
				outVal = parts
			}
			inputItems = append(inputItems, map[string]any{
				"type":    "function_call_output",
				"call_id": m.ToolCallID,
				"output":  outVal,
			})
		}
	}

	payload := map[string]any{
		"model":  modelID,
		"input":  inputItems,
		"stream": true,
	}
	if len(sysParts) > 0 {
		payload["instructions"] = strings.Join(sysParts, "\n\n")
	}
	if len(tools) > 0 {
		rTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			rTools = append(rTools, map[string]any{
				"type":        "function",
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			})
		}
		payload["tools"] = rTools
	}
	if effort, _ := variantBudget(variant); effort == "none" {
		// Explicitly omit reasoning when user chose "off"
	} else if effort != "" && effort != "default" {
		payload["reasoning"] = map[string]any{"effort": effort, "summary": "auto"}
	} else if thinkingEnabled {
		low := strings.ToLower(modelID)
		if strings.HasPrefix(low, "o1") || strings.HasPrefix(low, "o3") || strings.HasPrefix(low, "o4") || strings.Contains(low, "gpt-5") || strings.Contains(low, "codex") {
			payload["reasoning"] = map[string]any{"effort": "medium", "summary": "auto"}
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return CompletionResult{}, err
	}
	headers := map[string]string{
		"HTTP-Referer": "https://opencode.ai/",
		"X-Title":      "opencode",
		"User-Agent":   "opencode/2.6.4",
	}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	resp, err := c.doJSONWithRetry(ctx, baseURL+"/responses", body, headers)
	if err != nil {
		return CompletionResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
		return CompletionResult{}, formatProviderError("responses", resp.StatusCode, raw)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") && !strings.Contains(ct, "text/event-stream") {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		return parseResponsesNonSSE(raw, onDelta)
	}
	return parseResponsesSSE(resp.Body, onDelta)
}

func parseResponsesSSE(r io.Reader, onDelta func(kind, delta string)) (CompletionResult, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var res CompletionResult
	var textBuf, reasonBuf strings.Builder
	type callAccum struct {
		callID string
		itemID string
		name   string
		args   strings.Builder
	}
	calls := map[string]*callAccum{}
	callOrder := []string{}
	ensureCall := func(key string) *callAccum {
		if key == "" {
			key = "_default"
		}
		if acc, ok := calls[key]; ok {
			return acc
		}
		acc := &callAccum{itemID: key}
		calls[key] = acc
		callOrder = append(callOrder, key)
		return acc
	}
	emit := func(kind, d string) {
		if d == "" {
			return
		}
		if onDelta != nil {
			onDelta(kind, d)
		}
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var ev struct {
			Type      string `json:"type"`
			Delta     string `json:"delta"`
			Text      string `json:"text"`
			Arguments string `json:"arguments"`
			ItemID    string `json:"item_id"`
			CallID    string `json:"call_id"`
			Error     struct {
				Message string `json:"message"`
			} `json:"error"`
			Item struct {
				ID        string `json:"id"`
				Type      string `json:"type"`
				CallID    string `json:"call_id"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"item"`
			Response struct {
				Status string `json:"status"`
				Error  struct {
					Message string `json:"message"`
				} `json:"error"`
				Usage struct {
					InputTokens  int64 `json:"input_tokens"`
					OutputTokens int64 `json:"output_tokens"`
				} `json:"usage"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(payload), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "response.output_text.delta":
			textBuf.WriteString(ev.Delta)
			emit("text", ev.Delta)
		case "response.output_text.done":
			if textBuf.Len() == 0 && ev.Text != "" {
				textBuf.WriteString(ev.Text)
				emit("text", ev.Text)
			}
		case "response.reasoning.delta", "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			reasonBuf.WriteString(ev.Delta)
			emit("reasoning", ev.Delta)
		case "response.reasoning_summary_text.done", "response.reasoning_text.done":
			if reasonBuf.Len() == 0 && ev.Text != "" {
				reasonBuf.WriteString(ev.Text)
				emit("reasoning", ev.Text)
			}
		case "response.output_item.added":
			if ev.Item.Type == "function_call" {
				key := ev.Item.ID
				if key == "" {
					key = ev.Item.CallID
				}
				acc := ensureCall(key)
				if ev.Item.CallID != "" {
					acc.callID = ev.Item.CallID
				}
				if ev.Item.Name != "" {
					acc.name = ev.Item.Name
				}
				if ev.Item.Arguments != "" && acc.args.Len() == 0 {
					acc.args.WriteString(ev.Item.Arguments)
				}
			}
		case "response.function_call_arguments.delta":
			key := ev.ItemID
			if key == "" {
				key = ev.CallID
			}
			acc := ensureCall(key)
			acc.args.WriteString(ev.Delta)
		case "response.function_call_arguments.done":
			key := ev.ItemID
			if key == "" {
				key = ev.CallID
			}
			acc := ensureCall(key)
			if acc.args.Len() == 0 && ev.Arguments != "" {
				acc.args.WriteString(ev.Arguments)
			}
		case "response.output_item.done":
			if ev.Item.Type == "function_call" {
				key := ev.Item.ID
				if key == "" {
					key = ev.Item.CallID
				}
				acc := ensureCall(key)
				if ev.Item.CallID != "" {
					acc.callID = ev.Item.CallID
				}
				if ev.Item.Name != "" {
					acc.name = ev.Item.Name
				}
				if acc.args.Len() == 0 && ev.Item.Arguments != "" {
					acc.args.WriteString(ev.Item.Arguments)
				}
			}
		case "response.completed", "response.incomplete":
			if ev.Response.Usage.InputTokens > 0 {
				res.InputTokens = ev.Response.Usage.InputTokens
			}
			if ev.Response.Usage.OutputTokens > 0 {
				res.OutputTokens = ev.Response.Usage.OutputTokens
			}
			if ev.Response.Status != "" {
				res.FinishReason = ev.Response.Status
			}
		case "response.failed", "error":
			msg := ev.Error.Message
			if msg == "" {
				msg = ev.Response.Error.Message
			}
			if msg == "" {
				msg = "OpenAI Responses stream failed"
			}
			return CompletionResult{}, fmt.Errorf("%s", msg)
		}
	}
	res.Text = textBuf.String()
	res.Reasoning = reasonBuf.String()
	if res.FinishReason == "" {
		res.FinishReason = "stop"
	}
	for idx, key := range callOrder {
		acc := calls[key]
		if acc.name == "" {
			continue
		}
		cid := acc.callID
		if cid == "" {
			cid = fmt.Sprintf("call_%d", idx)
		}
		inp := map[string]any{}
		if raw := strings.TrimSpace(acc.args.String()); raw != "" {
			_ = json.Unmarshal([]byte(raw), &inp)
		}
		res.ToolCalls = append(res.ToolCalls, ToolCall{
			ID:    cid,
			Name:  acc.name,
			Input: inp,
			Raw:   acc.args.String(),
		})
	}
	if len(res.ToolCalls) > 0 && res.FinishReason == "stop" {
		res.FinishReason = "tool-calls"
	}
	return res, nil
}

func parseResponsesNonSSE(raw []byte, onDelta func(kind, delta string)) (CompletionResult, error) {
	var body struct {
		Status string `json:"status"`
		Output []struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Summary   []struct {
				Text string `json:"text"`
			} `json:"summary"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return CompletionResult{}, fmt.Errorf("invalid responses payload: %w", err)
	}
	var res CompletionResult
	res.InputTokens = body.Usage.InputTokens
	res.OutputTokens = body.Usage.OutputTokens
	res.FinishReason = body.Status
	for _, item := range body.Output {
		switch item.Type {
		case "reasoning":
			for _, s := range item.Summary {
				if s.Text != "" {
					res.Reasoning += s.Text
					if onDelta != nil {
						onDelta("reasoning", s.Text)
					}
				}
			}
		case "message":
			for _, c := range item.Content {
				if c.Text != "" {
					res.Text += c.Text
					if onDelta != nil {
						onDelta("text", c.Text)
					}
				}
			}
		case "function_call":
			inp := map[string]any{}
			if item.Arguments != "" {
				_ = json.Unmarshal([]byte(item.Arguments), &inp)
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{
				ID:    item.CallID,
				Name:  item.Name,
				Input: inp,
				Raw:   item.Arguments,
			})
		}
	}
	return res, nil
}
