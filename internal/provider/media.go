package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// ImageGenerationResult holds saved or decoded output images.
type ImageGenerationResult struct {
	Mime     string `json:"mime"`
	Base64   string `json:"b64,omitempty"`
	FilePath string `json:"filePath,omitempty"`
	Prompt   string `json:"revisedPrompt,omitempty"`
}

// GenerateImage generates an image via OpenAI-compatible (/images/generations) or Gemini (:generateContent / :predict).
func (c *Client) GenerateImage(ctx context.Context, providerID, modelID string, cfg map[string]any, prompt, size, outDir string) (ImageGenerationResult, error) {
	if providerID == "" {
		if baseURL, key, _ := ResolveEndpoint("google", cfg); baseURL != "" && key != "" {
			providerID = "google"
		} else {
			providerID = "openai"
		}
	}
	baseURL, apiKey, wire := ResolveEndpoint(providerID, cfg)
	if baseURL == "" {
		return ImageGenerationResult{}, fmt.Errorf("no endpoint for image generation provider %q", providerID)
	}
	if wire == "gemini" {
		if modelID == "" {
			modelID = "gemini-2.5-flash-image"
		}
		endpoint := fmt.Sprintf("%s/models/%s:generateContent?key=%s", baseURL, modelID, apiKey)
		payload := map[string]any{
			"contents": []map[string]any{{
				"role":  "user",
				"parts": []map[string]any{{"text": prompt}},
			}},
			"generationConfig": map[string]any{
				"responseModalities": []string{"IMAGE", "TEXT"},
			},
		}
		rawBody, _ := json.Marshal(payload)
		resp, err := c.doJSONWithRetry(ctx, endpoint, rawBody, nil)
		if err != nil {
			return ImageGenerationResult{}, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 24*1024*1024))
		if resp.StatusCode >= 400 {
			return ImageGenerationResult{}, formatProviderError("gemini-image", resp.StatusCode, raw)
		}
		var gr struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text       string `json:"text"`
						InlineData *struct {
							MimeType string `json:"mimeType"`
							Data     string `json:"data"`
						} `json:"inlineData"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(raw, &gr); err != nil {
			return ImageGenerationResult{}, err
		}
		for _, cand := range gr.Candidates {
			for _, p := range cand.Content.Parts {
				if p.InlineData != nil && p.InlineData.Data != "" {
					mime := p.InlineData.MimeType
					if mime == "" {
						mime = "image/png"
					}
					fp := writeGeneratedAsset(outDir, "img", mime, p.InlineData.Data)
					return ImageGenerationResult{Mime: mime, Base64: p.InlineData.Data, FilePath: fp}, nil
				}
			}
		}
		return ImageGenerationResult{}, fmt.Errorf("gemini response contained no generated image")
	}

	if modelID == "" {
		modelID = "gpt-image-1"
	}
	if size == "" {
		size = "1024x1024"
	}
	payload := map[string]any{
		"model":           modelID,
		"prompt":          prompt,
		"size":            size,
		"response_format": "b64_json",
	}
	if strings.Contains(modelID, "gpt-image") {
		delete(payload, "response_format")
	}
	rawBody, _ := json.Marshal(payload)
	headers := map[string]string{}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	resp, err := c.doJSONWithRetry(ctx, baseURL+"/images/generations", rawBody, headers)
	if err != nil {
		return ImageGenerationResult{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 24*1024*1024))
	if resp.StatusCode >= 400 {
		return ImageGenerationResult{}, formatProviderError("images", resp.StatusCode, raw)
	}
	var ir struct {
		Data []struct {
			B64           string `json:"b64_json"`
			URL           string `json:"url"`
			RevisedPrompt string `json:"revised_prompt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &ir); err != nil || len(ir.Data) == 0 {
		return ImageGenerationResult{}, fmt.Errorf("empty image generation response")
	}
	b64 := ir.Data[0].B64
	if b64 == "" && ir.Data[0].URL != "" {
		if dl, err := c.HTTP.Get(ir.Data[0].URL); err == nil {
			defer dl.Body.Close()
			if b, err := io.ReadAll(io.LimitReader(dl.Body, 20*1024*1024)); err == nil {
				b64 = base64.StdEncoding.EncodeToString(b)
			}
		}
	}
	fp := writeGeneratedAsset(outDir, "img", "image/png", b64)
	return ImageGenerationResult{Mime: "image/png", Base64: b64, FilePath: fp, Prompt: ir.Data[0].RevisedPrompt}, nil
}

// GenerateSpeech synthesizes speech via OpenAI-compatible /audio/speech.
func (c *Client) GenerateSpeech(ctx context.Context, providerID, modelID string, cfg map[string]any, text, voice, outDir string) ([]byte, string, error) {
	if providerID == "" {
		providerID = "openai"
	}
	baseURL, apiKey, _ := ResolveEndpoint(providerID, cfg)
	if baseURL == "" {
		return nil, "", fmt.Errorf("no endpoint for speech provider %q", providerID)
	}
	if modelID == "" {
		modelID = "gpt-4o-mini-tts"
	}
	if voice == "" {
		voice = "alloy"
	}
	payload, _ := json.Marshal(map[string]any{
		"model": modelID,
		"input": text,
		"voice": voice,
	})
	headers := map[string]string{}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	resp, err := c.doJSONWithRetry(ctx, baseURL+"/audio/speech", payload, headers)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 24*1024*1024))
	if resp.StatusCode >= 400 {
		return nil, "", formatProviderError("speech", resp.StatusCode, raw)
	}
	var fp string
	if outDir != "" {
		_ = os.MkdirAll(outDir, 0o755)
		fp = filepath.Join(outDir, "speech_out.mp3")
		_ = os.WriteFile(fp, raw, 0o644)
	}
	return raw, fp, nil
}

// TranscribeAudio sends audio bytes to /audio/transcriptions via multipart form.
func (c *Client) TranscribeAudio(ctx context.Context, providerID, modelID string, cfg map[string]any, filename string, audio []byte) (string, error) {
	if providerID == "" {
		providerID = "openai"
	}
	baseURL, apiKey, _ := ResolveEndpoint(providerID, cfg)
	if baseURL == "" {
		return "", fmt.Errorf("no endpoint for transcription provider %q", providerID)
	}
	if modelID == "" {
		modelID = "whisper-1"
	}
	if filename == "" {
		filename = "audio.wav"
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("model", modelID)
	part, err := mw.CreateFormFile("file", filepath.Base(filename))
	if err != nil {
		return "", err
	}
	_, _ = part.Write(audio)
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/audio/transcriptions", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode >= 400 {
		return "", formatProviderError("transcription", resp.StatusCode, raw)
	}
	var tr struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &tr) == nil && tr.Text != "" {
		return tr.Text, nil
	}
	return string(raw), nil
}

// GenerateVideo starts a Gemini Veo / OpenAI-compatible video generation request and returns job info.
func (c *Client) GenerateVideo(ctx context.Context, providerID, modelID string, cfg map[string]any, prompt, aspect string) (map[string]any, error) {
	if providerID == "" {
		providerID = "google"
	}
	baseURL, apiKey, wire := ResolveEndpoint(providerID, cfg)
	if baseURL == "" {
		return nil, fmt.Errorf("no endpoint for video provider %q", providerID)
	}
	if wire == "gemini" {
		if modelID == "" {
			modelID = "veo-2.0-generate-001"
		}
		endpoint := fmt.Sprintf("%s/models/%s:predictLongRunning?key=%s", baseURL, modelID, apiKey)
		params := map[string]any{}
		if aspect != "" {
			params["aspectRatio"] = aspect
		}
		body, _ := json.Marshal(map[string]any{
			"instances":  []map[string]any{{"prompt": prompt}},
			"parameters": params,
		})
		resp, err := c.doJSONWithRetry(ctx, endpoint, body, nil)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		if resp.StatusCode >= 400 {
			return nil, formatProviderError("video", resp.StatusCode, raw)
		}
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out, nil
	}
	body, _ := json.Marshal(map[string]any{"model": modelID, "prompt": prompt, "aspect_ratio": aspect})
	headers := map[string]string{}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	resp, err := c.doJSONWithRetry(ctx, baseURL+"/videos", body, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode >= 400 {
		return nil, formatProviderError("video", resp.StatusCode, raw)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

func writeGeneratedAsset(outDir, prefix, mime, b64 string) string {
	if outDir == "" || b64 == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ""
	}
	ext := ".png"
	if strings.Contains(mime, "jpeg") || strings.Contains(mime, "jpg") {
		ext = ".jpg"
	} else if strings.Contains(mime, "webp") {
		ext = ".webp"
	}
	_ = os.MkdirAll(outDir, 0o755)
	fp := filepath.Join(outDir, fmt.Sprintf("%s_%d%s", prefix, os.Getpid(), ext))
	if os.WriteFile(fp, raw, 0o644) == nil {
		return fp
	}
	return ""
}
