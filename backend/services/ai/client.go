package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
)

const (
	DefaultBaseURL         = "https://openrouter.ai/api/v1"
	DefaultPrimaryModel    = "openrouter/free"
	DefaultDailyCallLimit  = 45
	MaxDailyCallLimit      = 1000
	FreeTierMaxRPM         = 20
	MaxPromptCharacters    = 36000
	DefaultHTTPTimeout     = 45 * time.Second
	OpenRouterReferer      = "https://github.com/janayuv/import-manager-next"
	OpenRouterAppTitle     = "Import Manager ERP"
)

// DefaultFallbackModels lists reliable OpenRouter :free models used when the primary model is throttled or unavailable.
var DefaultFallbackModels = []string{
	"meta-llama/llama-3.3-70b-instruct:free",
	"qwen/qwen-2.5-72b-instruct:free",
	"google/gemma-3-27b-it:free",
}

type chatImageURL struct {
	URL string `json:"url"`
}

type chatContentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *chatImageURL `json:"image_url,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

const (
	MaxVisionImages        = 4
	MaxVisionImageBytesB64 = 6 * 1024 * 1024
)

func validateImageDataURLs(urls []string) ([]string, error) {
	if len(urls) == 0 {
		return nil, nil
	}
	if len(urls) > MaxVisionImages {
		return nil, fmt.Errorf("at most %d document images can be analyzed per request", MaxVisionImages)
	}
	clean := make([]string, 0, len(urls))
	for _, raw := range urls {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if !strings.HasPrefix(lower, "data:image/png;base64,") &&
			!strings.HasPrefix(lower, "data:image/jpeg;base64,") &&
			!strings.HasPrefix(lower, "data:image/jpg;base64,") &&
			!strings.HasPrefix(lower, "data:image/webp;base64,") {
			return nil, fmt.Errorf("unsupported image format; only PNG, JPEG, or WEBP data URLs are accepted")
		}
		if len(trimmed) > MaxVisionImageBytesB64 {
			return nil, fmt.Errorf("encoded image exceeds maximum size limit")
		}
		clean = append(clean, trimmed)
	}
	return clean, nil
}

type chatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
}

type chatCompletionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
	} `json:"error"`
}

type openRouterAPIError struct {
	StatusCode int
	Message    string
	Retryable  bool
}

func (e *openRouterAPIError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("openrouter API error (%d): %s", e.StatusCode, e.Message)
	}
	return e.Message
}

func (e *openRouterAPIError) isRetryableFallback() bool {
	if e.Retryable {
		return true
	}
	switch e.StatusCode {
	case http.StatusTooManyRequests,
		http.StatusNotFound,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func callOpenRouter(
	ctx context.Context,
	httpClient *http.Client,
	baseURL string,
	apiKey string,
	model string,
	systemPrompt string,
	userPrompt string,
	imageDataURLs []string,
	maxTokens int,
) (string, string, error) {
	var userContent any = userPrompt
	if len(imageDataURLs) > 0 {
		parts := make([]chatContentPart, 0, 1+len(imageDataURLs))
		if strings.TrimSpace(userPrompt) != "" {
			parts = append(parts, chatContentPart{Type: "text", Text: userPrompt})
		}
		for _, imgURL := range imageDataURLs {
			parts = append(parts, chatContentPart{
				Type:     "image_url",
				ImageURL: &chatImageURL{URL: imgURL},
			})
		}
		userContent = parts
	}

	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/chat/completions"
	reqBody := chatCompletionRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userContent},
		},
		Temperature: 0.2,
		MaxTokens:   maxTokens,
	}

	rawReq, err := json.Marshal(reqBody)
	if err != nil {
		return "", "", fmt.Errorf("marshal OpenRouter request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return "", "", fmt.Errorf("build OpenRouter request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HTTP-Referer", OpenRouterReferer)
	req.Header.Set("X-Title", OpenRouterAppTitle)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("call OpenRouter: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", fmt.Errorf("read OpenRouter response: %w", err)
	}

	var parsed chatCompletionResponse
	_ = json.Unmarshal(bodyBytes, &parsed)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(bodyBytes))
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			msg = parsed.Error.Message
		}
		if len(msg) > 240 {
			msg = msg[:240] + "..."
		}
		return "", "", &openRouterAPIError{StatusCode: resp.StatusCode, Message: msg}
	}

	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return "", "", &openRouterAPIError{StatusCode: http.StatusBadGateway, Message: parsed.Error.Message}
	}

	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", "", &openRouterAPIError{
			StatusCode: http.StatusBadGateway,
			Message:    "openrouter returned an empty completion (model may have exhausted reasoning tokens or returned blank output)",
			Retryable:  true,
		}
	}

	resolvedModel := strings.TrimSpace(parsed.Model)
	if resolvedModel == "" {
		resolvedModel = model
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), resolvedModel, nil
}

type openRouterModelsResponse struct {
	Data []struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		ContextLength int    `json:"context_length"`
		Architecture  struct {
			Modality         string   `json:"modality"`
			OutputModalities []string `json:"output_modalities"`
		} `json:"architecture"`
		Pricing struct {
			Prompt     string `json:"prompt"`
			Completion string `json:"completion"`
		} `json:"pricing"`
	} `json:"data"`
}

func isZeroPrice(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "0" {
		return true
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	return err == nil && v == 0
}

func hasTextOutputModality(mods []string, modality string) bool {
	for _, m := range mods {
		if strings.EqualFold(strings.TrimSpace(m), "text") {
			return true
		}
	}
	// Fallback check on shorthand modality string (e.g. "text->text", "text+image->text")
	if len(mods) == 0 {
		parts := strings.Split(modality, "->")
		if len(parts) == 2 && strings.Contains(strings.ToLower(parts[1]), "text") {
			return true
		}
		return modality == ""
	}
	return false
}

func fetchOpenRouterFreeModels(
	ctx context.Context,
	httpClient *http.Client,
	baseURL string,
) ([]models.AIFreeModelOption, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build OpenRouter models request: %w", err)
	}
	req.Header.Set("HTTP-Referer", OpenRouterReferer)
	req.Header.Set("X-Title", OpenRouterAppTitle)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch OpenRouter models: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("read OpenRouter models response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openrouter models API error (%d)", resp.StatusCode)
	}

	var parsed openRouterModelsResponse
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode OpenRouter models: %w", err)
	}

	out := make([]models.AIFreeModelOption, 0, 32)
	seen := map[string]bool{}
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		lowerID := strings.ToLower(id)
		// Skip embedding models (e.g. *-embed-*) which do not support /chat/completions.
		if strings.Contains(lowerID, "embed") {
			continue
		}
		isRouter := lowerID == "openrouter/free"
		isFreeSuffix := strings.HasSuffix(lowerID, ":free")
		if !isRouter && !isFreeSuffix {
			continue
		}
		if !isRouter && (!isZeroPrice(item.Pricing.Prompt) || !isZeroPrice(item.Pricing.Completion)) {
			continue
		}
		if !isRouter && !hasTextOutputModality(item.Architecture.OutputModalities, item.Architecture.Modality) {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = id
		}
		out = append(out, models.AIFreeModelOption{
			ID:            id,
			Name:          name,
			ContextLength: item.ContextLength,
			Modality:      strings.TrimSpace(item.Architecture.Modality),
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].ID == DefaultPrimaryModel {
			return true
		}
		if out[j].ID == DefaultPrimaryModel {
			return false
		}
		return strings.ToLower(out[i].ID) < strings.ToLower(out[j].ID)
	})
	return out, nil
}

// extractJSONPayload strips optional markdown code fences and extracts the first JSON object or array.
func extractJSONPayload(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		lines := strings.Split(trimmed, "\n")
		if len(lines) >= 3 {
			lines = lines[1:]
			if strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
				lines = lines[:len(lines)-1]
			}
			trimmed = strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	startObj := strings.IndexByte(trimmed, '{')
	startArr := strings.IndexByte(trimmed, '[')
	start := -1
	endChar := byte('}')
	if startObj >= 0 && (startArr < 0 || startObj < startArr) {
		start = startObj
		endChar = '}'
	} else if startArr >= 0 {
		start = startArr
		endChar = ']'
	}
	if start < 0 {
		return trimmed
	}
	end := strings.LastIndexByte(trimmed, endChar)
	if end <= start {
		return trimmed[start:]
	}
	return trimmed[start : end+1]
}
