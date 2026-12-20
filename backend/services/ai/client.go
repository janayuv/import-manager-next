package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/crypto"
	"github.com/janayuv/import-manager-next/backend/models"
)

const (
	ProviderOpenRouter = "openrouter"
	ProviderOpenAI     = "openai"
	ProviderGoogle     = "google"
	ProviderDeepSeek   = "deepseek"
	ProviderAnthropic  = "anthropic"
	ProviderLocal      = "local"

	DefaultProvider        = ProviderOpenRouter
	DefaultBaseURL         = "https://openrouter.ai/api/v1"
	OpenAIBaseURL          = "https://api.openai.com/v1"
	GoogleGeminiBaseURL    = "https://generativelanguage.googleapis.com/v1beta"
	DeepSeekBaseURL        = "https://api.deepseek.com/v1"
	AnthropicBaseURL       = "https://api.anthropic.com/v1"
	LocalDefaultBaseURL    = "http://localhost:11434/v1"
	AnthropicAPIVersion    = "2023-06-01"
	DefaultPrimaryModel    = "openrouter/free"
	DefaultDailyCallLimit  = 45
	MaxDailyCallLimit      = 5000
	FreeTierMaxRPM         = 20
	PaidProviderMaxRPM     = 60
	LocalProviderMaxRPM    = 120
	MaxPromptCharacters    = 36000
	DefaultHTTPTimeout     = 45 * time.Second
	OpenRouterReferer      = "https://github.com/janayuv/import-manager-next"
	OpenRouterAppTitle     = "Import Manager ERP"
)

var SupportedProviders = []string{
	ProviderOpenRouter,
	ProviderOpenAI,
	ProviderGoogle,
	ProviderDeepSeek,
	ProviderAnthropic,
	ProviderLocal,
}

type completionUsage struct {
	PromptTokens     int64
	CompletionTokens int64
}

func validateLocalBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return LocalDefaultBaseURL, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid local AI base URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("local AI base URL must use http:// or https://")
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("local AI base URL must include a host")
	}
	return strings.TrimRight(trimmed, "/"), nil
}

func normalizeProvider(raw string) string {
	if p, ok := NormalizeSupportedProvider(raw); ok {
		return p
	}
	return ProviderOpenRouter
}

// NormalizeSupportedProvider normalizes a provider string into a canonical provider ID.
// Empty, "global", and "default" values return ("", false); unknown values return ("", false).
func NormalizeSupportedProvider(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "global", "default":
		return "", false
	case ProviderOpenRouter, "open router":
		return ProviderOpenRouter, true
	case ProviderOpenAI, "chatgpt", "gpt":
		return ProviderOpenAI, true
	case ProviderGoogle, "gemini", "google gemini":
		return ProviderGoogle, true
	case ProviderDeepSeek, "deep seek":
		return ProviderDeepSeek, true
	case ProviderAnthropic, "claude", "anthropic claude":
		return ProviderAnthropic, true
	case ProviderLocal, "ollama", "lmstudio", "lm-studio":
		return ProviderLocal, true
	default:
		return "", false
	}
}

func providerDisplayName(provider string) string {
	switch normalizeProvider(provider) {
	case ProviderOpenAI:
		return "OpenAI (ChatGPT)"
	case ProviderGoogle:
		return "Google Gemini"
	case ProviderDeepSeek:
		return "DeepSeek"
	case ProviderAnthropic:
		return "Anthropic Claude"
	case ProviderLocal:
		return "Local AI (Ollama / LM Studio)"
	default:
		return "OpenRouter"
	}
}

func providerKeyAccount(provider string) string {
	switch normalizeProvider(provider) {
	case ProviderOpenAI:
		return crypto.OpenAIAPIKeyAccount
	case ProviderGoogle:
		return crypto.GoogleGeminiAPIKeyAccount
	case ProviderDeepSeek:
		return crypto.DeepSeekAPIKeyAccount
	case ProviderAnthropic:
		return crypto.AnthropicAPIKeyAccount
	case ProviderLocal:
		return crypto.LocalAIAPIKeyAccount
	default:
		return crypto.OpenRouterAPIKeyAccount
	}
}

func providerDefaultBaseURL(provider string) string {
	switch normalizeProvider(provider) {
	case ProviderOpenAI:
		return OpenAIBaseURL
	case ProviderGoogle:
		return GoogleGeminiBaseURL
	case ProviderDeepSeek:
		return DeepSeekBaseURL
	case ProviderAnthropic:
		return AnthropicBaseURL
	case ProviderLocal:
		return LocalDefaultBaseURL
	default:
		return DefaultBaseURL
	}
}

func providerDefaultModel(provider string) string {
	switch normalizeProvider(provider) {
	case ProviderOpenAI:
		return "gpt-4o-mini"
	case ProviderGoogle:
		return "gemini-2.5-flash"
	case ProviderDeepSeek:
		return "deepseek-chat"
	case ProviderAnthropic:
		return "claude-sonnet-4-20250514"
	case ProviderLocal:
		return "qwen2.5:14b"
	default:
		return DefaultPrimaryModel
	}
}

func providerMaxRPM(provider string) int {
	switch normalizeProvider(provider) {
	case ProviderOpenRouter:
		return FreeTierMaxRPM
	case ProviderLocal:
		return LocalProviderMaxRPM
	default:
		return PaidProviderMaxRPM
	}
}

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
	Model               string        `json:"model"`
	Messages            []chatMessage `json:"messages"`
	Temperature         *float64      `json:"temperature,omitempty"`
	MaxTokens           int           `json:"max_tokens,omitempty"`
	MaxCompletionTokens int           `json:"max_completion_tokens,omitempty"`
}

type chatCompletionResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
	} `json:"error"`
}

type providerAPIError struct {
	Provider   string
	StatusCode int
	Message    string
	Retryable  bool
}

func (e *providerAPIError) Error() string {
	name := normalizeProvider(e.Provider)
	if e.StatusCode > 0 {
		return fmt.Sprintf("%s API error (%d): %s", name, e.StatusCode, e.Message)
	}
	return e.Message
}

func (e *providerAPIError) isRetryableFallback() bool {
	if e.Retryable {
		return true
	}
	switch e.StatusCode {
	case http.StatusTooManyRequests,
		http.StatusNotFound,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout,
		529:
		return true
	default:
		return false
	}
}

func splitImageDataURL(dataURL string) (mimeType string, b64 string, ok bool) {
	trimmed := strings.TrimSpace(dataURL)
	if !strings.HasPrefix(strings.ToLower(trimmed), "data:") {
		return "", "", false
	}
	comma := strings.IndexByte(trimmed, ',')
	if comma <= 5 || comma >= len(trimmed)-1 {
		return "", "", false
	}
	meta := trimmed[5:comma]
	semi := strings.IndexByte(meta, ';')
	if semi <= 0 {
		return "", "", false
	}
	mimeType = strings.TrimSpace(meta[:semi])
	if mimeType == "image/jpg" {
		mimeType = "image/jpeg"
	}
	return mimeType, trimmed[comma+1:], true
}

func callProviderChat(
	ctx context.Context,
	httpClient *http.Client,
	provider string,
	baseURL string,
	apiKey string,
	model string,
	systemPrompt string,
	userPrompt string,
	imageDataURLs []string,
	maxTokens int,
) (string, string, completionUsage, error) {
	switch normalizeProvider(provider) {
	case ProviderGoogle:
		return callGoogleGemini(ctx, httpClient, baseURL, apiKey, model, systemPrompt, userPrompt, imageDataURLs, maxTokens)
	case ProviderAnthropic:
		return callAnthropicClaude(ctx, httpClient, baseURL, apiKey, model, systemPrompt, userPrompt, imageDataURLs, maxTokens)
	default:
		return callOpenAICompatible(ctx, httpClient, provider, baseURL, apiKey, model, systemPrompt, userPrompt, imageDataURLs, maxTokens)
	}
}

func callOpenAICompatible(
	ctx context.Context,
	httpClient *http.Client,
	provider string,
	baseURL string,
	apiKey string,
	model string,
	systemPrompt string,
	userPrompt string,
	imageDataURLs []string,
	maxTokens int,
) (string, string, completionUsage, error) {
	normProvider := normalizeProvider(provider)
	effectiveImages := imageDataURLs
	// Standard DeepSeek API chat/reasoner endpoints reject OpenAI image_url content blocks; fall back to extracted text.
	if normProvider == ProviderDeepSeek {
		effectiveImages = nil
	}

	var userContent any = userPrompt
	if len(effectiveImages) > 0 {
		parts := make([]chatContentPart, 0, 1+len(effectiveImages))
		if strings.TrimSpace(userPrompt) != "" {
			parts = append(parts, chatContentPart{Type: "text", Text: userPrompt})
		}
		for _, imgURL := range effectiveImages {
			parts = append(parts, chatContentPart{
				Type:     "image_url",
				ImageURL: &chatImageURL{URL: imgURL},
			})
		}
		userContent = parts
	}

	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/chat/completions"
	temp := 0.2
	reqBody := chatCompletionRequest{
		Model: model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userContent},
		},
	}

	lowerModel := strings.ToLower(strings.TrimSpace(model))
	isOpenAIReasoning := normProvider == ProviderOpenAI &&
		(strings.HasPrefix(lowerModel, "o1") || strings.HasPrefix(lowerModel, "o3") || strings.HasPrefix(lowerModel, "o4"))
	if isOpenAIReasoning {
		reqBody.MaxCompletionTokens = maxTokens
	} else {
		reqBody.Temperature = &temp
		reqBody.MaxTokens = maxTokens
	}

	rawReq, err := json.Marshal(reqBody)
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("marshal %s request: %w", providerDisplayName(normProvider), err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("build %s request: %w", providerDisplayName(normProvider), err)
	}
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	}
	req.Header.Set("Content-Type", "application/json")
	if normProvider == ProviderOpenRouter {
		req.Header.Set("HTTP-Referer", OpenRouterReferer)
		req.Header.Set("X-Title", OpenRouterAppTitle)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("call %s: %w", providerDisplayName(normProvider), err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("read %s response: %w", providerDisplayName(normProvider), err)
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
		return "", "", completionUsage{}, &providerAPIError{Provider: normProvider, StatusCode: resp.StatusCode, Message: msg}
	}

	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return "", "", completionUsage{}, &providerAPIError{Provider: normProvider, StatusCode: http.StatusBadGateway, Message: parsed.Error.Message}
	}

	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", "", completionUsage{}, &providerAPIError{
			Provider:   normProvider,
			StatusCode: http.StatusBadGateway,
			Message:    fmt.Sprintf("%s returned an empty completion (model may have exhausted reasoning tokens or returned blank output)", normProvider),
			Retryable:  true,
		}
	}

	resolvedModel := strings.TrimSpace(parsed.Model)
	if resolvedModel == "" {
		resolvedModel = model
	}
	var usage completionUsage
	if parsed.Usage != nil {
		usage.PromptTokens = parsed.Usage.PromptTokens
		usage.CompletionTokens = parsed.Usage.CompletionTokens
	}
	return strings.TrimSpace(parsed.Choices[0].Message.Content), resolvedModel, usage, nil
}

func callGoogleGemini(
	ctx context.Context,
	httpClient *http.Client,
	baseURL string,
	apiKey string,
	model string,
	systemPrompt string,
	userPrompt string,
	imageDataURLs []string,
	maxTokens int,
) (string, string, completionUsage, error) {
	cleanModel := strings.TrimPrefix(strings.TrimSpace(model), "models/")
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/models/" + cleanModel + ":generateContent"

	parts := make([]map[string]any, 0, 1+len(imageDataURLs))
	if strings.TrimSpace(userPrompt) != "" {
		parts = append(parts, map[string]any{"text": userPrompt})
	}
	for _, imgURL := range imageDataURLs {
		if mimeType, b64, ok := splitImageDataURL(imgURL); ok {
			parts = append(parts, map[string]any{
				"inlineData": map[string]any{
					"mimeType": mimeType,
					"data":     b64,
				},
			})
		}
	}
	if len(parts) == 0 {
		parts = append(parts, map[string]any{"text": "Continue."})
	}

	reqMap := map[string]any{
		"contents": []map[string]any{
			{"role": "user", "parts": parts},
		},
		"generationConfig": map[string]any{
			"temperature":     0.2,
			"maxOutputTokens": maxTokens,
		},
	}
	if strings.TrimSpace(systemPrompt) != "" {
		reqMap["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": systemPrompt}},
		}
	}

	rawReq, err := json.Marshal(reqMap)
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("marshal Google Gemini request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("build Google Gemini request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("call Google Gemini: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("read Google Gemini response: %w", err)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata *struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
		ModelVersion string `json:"modelVersion"`
		Error        *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(bodyBytes, &parsed)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(bodyBytes))
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			msg = parsed.Error.Message
		}
		if len(msg) > 240 {
			msg = msg[:240] + "..."
		}
		return "", "", completionUsage{}, &providerAPIError{Provider: ProviderGoogle, StatusCode: resp.StatusCode, Message: msg}
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return "", "", completionUsage{}, &providerAPIError{Provider: ProviderGoogle, StatusCode: http.StatusBadGateway, Message: parsed.Error.Message}
	}

	var textParts []string
	if len(parsed.Candidates) > 0 {
		for _, p := range parsed.Candidates[0].Content.Parts {
			if strings.TrimSpace(p.Text) != "" {
				textParts = append(textParts, p.Text)
			}
		}
	}
	reply := strings.TrimSpace(strings.Join(textParts, "\n"))
	if reply == "" {
		return "", "", completionUsage{}, &providerAPIError{
			Provider:   ProviderGoogle,
			StatusCode: http.StatusBadGateway,
			Message:    "google gemini returned an empty response",
			Retryable:  true,
		}
	}
	resolved := strings.TrimSpace(parsed.ModelVersion)
	if resolved == "" {
		resolved = cleanModel
	}
	var usage completionUsage
	if parsed.UsageMetadata != nil {
		usage.PromptTokens = parsed.UsageMetadata.PromptTokenCount
		usage.CompletionTokens = parsed.UsageMetadata.CandidatesTokenCount
	}
	return reply, resolved, usage, nil
}

func callAnthropicClaude(
	ctx context.Context,
	httpClient *http.Client,
	baseURL string,
	apiKey string,
	model string,
	systemPrompt string,
	userPrompt string,
	imageDataURLs []string,
	maxTokens int,
) (string, string, completionUsage, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/messages"

	contentBlocks := make([]map[string]any, 0, 1+len(imageDataURLs))
	for _, imgURL := range imageDataURLs {
		if mimeType, b64, ok := splitImageDataURL(imgURL); ok {
			contentBlocks = append(contentBlocks, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": mimeType,
					"data":       b64,
				},
			})
		}
	}
	if strings.TrimSpace(userPrompt) != "" {
		contentBlocks = append(contentBlocks, map[string]any{
			"type": "text",
			"text": userPrompt,
		})
	}
	if len(contentBlocks) == 0 {
		contentBlocks = append(contentBlocks, map[string]any{"type": "text", "text": "Continue."})
	}
	if maxTokens <= 0 {
		maxTokens = 1024
	}

	reqMap := map[string]any{
		"model":       model,
		"max_tokens":  maxTokens,
		"temperature": 0.2,
		"messages": []map[string]any{
			{"role": "user", "content": contentBlocks},
		},
	}
	if strings.TrimSpace(systemPrompt) != "" {
		reqMap["system"] = systemPrompt
	}

	rawReq, err := json.Marshal(reqMap)
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("marshal Anthropic request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("build Anthropic request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", AnthropicAPIVersion)

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("call Anthropic: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", "", completionUsage{}, fmt.Errorf("read Anthropic response: %w", err)
	}

	var parsed struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage *struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(bodyBytes, &parsed)

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(bodyBytes))
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			msg = parsed.Error.Message
		}
		if len(msg) > 240 {
			msg = msg[:240] + "..."
		}
		return "", "", completionUsage{}, &providerAPIError{Provider: ProviderAnthropic, StatusCode: resp.StatusCode, Message: msg}
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return "", "", completionUsage{}, &providerAPIError{Provider: ProviderAnthropic, StatusCode: http.StatusBadGateway, Message: parsed.Error.Message}
	}

	var textParts []string
	for _, block := range parsed.Content {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			textParts = append(textParts, block.Text)
		}
	}
	reply := strings.TrimSpace(strings.Join(textParts, "\n"))
	if reply == "" {
		return "", "", completionUsage{}, &providerAPIError{
			Provider:   ProviderAnthropic,
			StatusCode: http.StatusBadGateway,
			Message:    "anthropic claude returned an empty response",
			Retryable:  true,
		}
	}
	resolved := strings.TrimSpace(parsed.Model)
	if resolved == "" {
		resolved = model
	}
	var usage completionUsage
	if parsed.Usage != nil {
		usage.PromptTokens = parsed.Usage.InputTokens
		usage.CompletionTokens = parsed.Usage.OutputTokens
	}
	return reply, resolved, usage, nil
}

type openRouterModelsResponse struct {
	Data []struct {
		ID                  string   `json:"id"`
		Name                string   `json:"name"`
		ContextLength       int      `json:"context_length"`
		SupportedParameters []string `json:"supported_parameters"`
		Architecture        struct {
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
			SupportsTools: slices.Contains(item.SupportedParameters, "tools"),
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

func defaultProviderModelPresets(provider string) []models.AIFreeModelOption {
	switch normalizeProvider(provider) {
	case ProviderOpenAI:
		return []models.AIFreeModelOption{
			{ID: "gpt-4o-mini", Name: "GPT-4o mini (Fast & Vision)", ContextLength: 128000, Modality: "text+image->text", SupportsTools: true},
			{ID: "gpt-4o", Name: "GPT-4o (High Accuracy + Vision)", ContextLength: 128000, Modality: "text+image->text", SupportsTools: true},
			{ID: "gpt-4.1-mini", Name: "GPT-4.1 mini (1M Context + Vision)", ContextLength: 1000000, Modality: "text+image->text", SupportsTools: true},
			{ID: "gpt-4.1", Name: "GPT-4.1 (Flagship + Vision)", ContextLength: 1000000, Modality: "text+image->text", SupportsTools: true},
			{ID: "o4-mini", Name: "o4-mini (Reasoning + Vision)", ContextLength: 200000, Modality: "text+image->text", SupportsTools: true},
		}
	case ProviderGoogle:
		return []models.AIFreeModelOption{
			{ID: "gemini-2.5-flash", Name: "Gemini 2.5 Flash (Fast + Vision)", ContextLength: 1048576, Modality: "text+image->text", SupportsTools: true},
			{ID: "gemini-2.5-pro", Name: "Gemini 2.5 Pro (Complex Invoices + Vision)", ContextLength: 1048576, Modality: "text+image->text", SupportsTools: true},
			{ID: "gemini-2.0-flash", Name: "Gemini 2.0 Flash", ContextLength: 1048576, Modality: "text+image->text", SupportsTools: true},
		}
	case ProviderDeepSeek:
		return []models.AIFreeModelOption{
			{ID: "deepseek-chat", Name: "DeepSeek Chat (V3 — Text/Excel)", ContextLength: 65536, Modality: "text->text", SupportsTools: true},
			{ID: "deepseek-reasoner", Name: "DeepSeek Reasoner (R1 — Text/Excel)", ContextLength: 65536, Modality: "text->text", SupportsTools: false},
		}
	case ProviderAnthropic:
		return []models.AIFreeModelOption{
			{ID: "claude-sonnet-4-20250514", Name: "Claude Sonnet 4 (Recommended + Vision)", ContextLength: 200000, Modality: "text+image->text", SupportsTools: true},
			{ID: "claude-3-7-sonnet-latest", Name: "Claude 3.7 Sonnet (+ Vision)", ContextLength: 200000, Modality: "text+image->text", SupportsTools: true},
			{ID: "claude-3-5-haiku-latest", Name: "Claude 3.5 Haiku (Fast)", ContextLength: 200000, Modality: "text+image->text", SupportsTools: true},
		}
	case ProviderLocal:
		return []models.AIFreeModelOption{
			{ID: "qwen2.5:14b", Name: "Qwen 2.5 14B (Local, Tools)", ContextLength: 32768, Modality: "text->text", SupportsTools: true},
			{ID: "llama3.1:8b", Name: "Llama 3.1 8B (Local, Fast + Tools)", ContextLength: 131072, Modality: "text->text", SupportsTools: true},
			{ID: "qwen2.5-vl:7b", Name: "Qwen 2.5 VL 7B (Local Vision)", ContextLength: 32768, Modality: "text+image->text", SupportsTools: false},
			{ID: "mistral-nemo:12b", Name: "Mistral Nemo 12B (Local + Tools)", ContextLength: 128000, Modality: "text->text", SupportsTools: true},
		}
	default:
		return []models.AIFreeModelOption{
			{ID: "openrouter/free", Name: "openrouter/free (Auto Free Router)", ContextLength: 200000, Modality: "text->text", SupportsTools: false},
			{ID: "meta-llama/llama-3.3-70b-instruct:free", Name: "Llama 3.3 70B Instruct (:free)", ContextLength: 131072, Modality: "text->text", SupportsTools: false},
			{ID: "qwen/qwen-2.5-72b-instruct:free", Name: "Qwen 2.5 72B Instruct (:free)", ContextLength: 32768, Modality: "text->text", SupportsTools: false},
			{ID: "google/gemma-3-27b-it:free", Name: "Gemma 3 27B IT (:free)", ContextLength: 96000, Modality: "text+image->text", SupportsTools: false},
		}
	}
}

func fetchProviderModels(
	ctx context.Context,
	httpClient *http.Client,
	provider string,
	baseURL string,
	apiKey string,
) ([]models.AIFreeModelOption, error) {
	normProvider := normalizeProvider(provider)
	if normProvider == ProviderOpenRouter {
		return fetchOpenRouterFreeModels(ctx, httpClient, baseURL)
	}
	if normProvider != ProviderLocal && strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("%s API key is required to fetch live models (save key first or pick a preset)", providerDisplayName(normProvider))
	}

	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build %s models request: %w", providerDisplayName(normProvider), err)
	}

	switch normProvider {
	case ProviderGoogle:
		req.Header.Set("x-goog-api-key", apiKey)
	case ProviderAnthropic:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", AnthropicAPIVersion)
	default:
		if strings.TrimSpace(apiKey) != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
		}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s models: %w", providerDisplayName(normProvider), err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s models response: %w", providerDisplayName(normProvider), err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s models API error (%d)", normProvider, resp.StatusCode)
	}

	if normProvider == ProviderGoogle {
		var parsed struct {
			Models []struct {
				Name                       string   `json:"name"`
				DisplayName                string   `json:"displayName"`
				InputTokenLimit            int      `json:"inputTokenLimit"`
				SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
			} `json:"models"`
		}
		if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
			return nil, fmt.Errorf("decode Google Gemini models: %w", err)
		}
		out := make([]models.AIFreeModelOption, 0, len(parsed.Models))
		seen := map[string]bool{}
		for _, m := range parsed.Models {
			supportsGen := false
			for _, meth := range m.SupportedGenerationMethods {
				if meth == "generateContent" {
					supportsGen = true
					break
				}
			}
			if !supportsGen {
				continue
			}
			id := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
			if id == "" || seen[id] || strings.Contains(strings.ToLower(id), "embedding") {
				continue
			}
			seen[id] = true
			name := strings.TrimSpace(m.DisplayName)
			if name == "" {
				name = id
			}
			out = append(out, models.AIFreeModelOption{
				ID:            id,
				Name:          name,
				ContextLength: m.InputTokenLimit,
				Modality:      "text+image->text",
				SupportsTools: true,
			})
		}
		sort.Slice(out, func(i, j int) bool {
			return strings.ToLower(out[i].ID) < strings.ToLower(out[j].ID)
		})
		if len(out) == 0 {
			return defaultProviderModelPresets(normProvider), nil
		}
		return out, nil
	}

	var parsed struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Name        string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil, fmt.Errorf("decode %s models: %w", providerDisplayName(normProvider), err)
	}

	out := make([]models.AIFreeModelOption, 0, len(parsed.Data))
	seen := map[string]bool{}
	for _, item := range parsed.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		lower := strings.ToLower(id)
		if normProvider == ProviderOpenAI {
			isChat := (strings.HasPrefix(lower, "gpt-") || strings.HasPrefix(lower, "o1") || strings.HasPrefix(lower, "o3") || strings.HasPrefix(lower, "o4")) &&
				!strings.Contains(lower, "audio") &&
				!strings.Contains(lower, "realtime") &&
				!strings.Contains(lower, "tts") &&
				!strings.Contains(lower, "transcribe") &&
				!strings.Contains(lower, "image") &&
				!strings.Contains(lower, "search")
			if !isChat {
				continue
			}
		}
		if normProvider == ProviderLocal && strings.Contains(lower, "embed") {
			continue
		}
		seen[id] = true
		label := strings.TrimSpace(item.DisplayName)
		if label == "" {
			label = strings.TrimSpace(item.Name)
		}
		if label == "" {
			label = id
		}
		modality := "text+image->text"
		supportsTools := true
		switch normProvider {
		case ProviderDeepSeek:
			modality = "text->text"
			supportsTools = !strings.Contains(lower, "reasoner")
		case ProviderOpenAI:
			supportsTools = !strings.HasPrefix(lower, "o1-mini") && !strings.HasPrefix(lower, "o1-preview")
		case ProviderLocal:
			modality = "text->text"
			if strings.Contains(lower, "vl") || strings.Contains(lower, "vision") || strings.Contains(lower, "llava") {
				modality = "text+image->text"
			}
			supportsTools = !strings.Contains(lower, "embed")
		}
		out = append(out, models.AIFreeModelOption{
			ID:            id,
			Name:          label,
			Modality:      modality,
			SupportsTools: supportsTools,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].ID) < strings.ToLower(out[j].ID)
	})
	if len(out) == 0 {
		return defaultProviderModelPresets(normProvider), nil
	}
	return out, nil
}

// extractJSONPayload strips optional markdown code fences, isolates the first balanced JSON object
// or array, and repairs common LLM formatting quirks (raw control chars in strings, trailing commas).
func extractJSONPayload(raw string) string {
	trimmed := strings.TrimSpace(raw)

	// Prefer content inside a markdown code fence even when preceded by prose.
	if fenceStart := strings.Index(trimmed, "```"); fenceStart >= 0 {
		afterFence := trimmed[fenceStart+3:]
		if nl := strings.IndexByte(afterFence, '\n'); nl >= 0 {
			inner := afterFence[nl+1:]
			if fenceEnd := strings.Index(inner, "```"); fenceEnd >= 0 {
				candidate := strings.TrimSpace(inner[:fenceEnd])
				if strings.ContainsAny(candidate, "{[") {
					trimmed = candidate
				}
			}
		}
	}

	startObj := strings.IndexByte(trimmed, '{')
	startArr := strings.IndexByte(trimmed, '[')
	start := -1
	openChar := byte('{')
	closeChar := byte('}')
	if startObj >= 0 && (startArr < 0 || startObj < startArr) {
		start = startObj
		openChar = '{'
		closeChar = '}'
	} else if startArr >= 0 {
		start = startArr
		openChar = '['
		closeChar = ']'
	}
	if start < 0 {
		return trimmed
	}

	// Scan for the matching closing delimiter while respecting JSON strings and escapes.
	end := -1
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(trimmed); i++ {
		c := trimmed[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			continue
		}
		if c == openChar {
			depth++
		} else if c == closeChar {
			depth--
			if depth == 0 {
				end = i
				break
			}
		}
	}

	var extracted string
	if end >= start {
		extracted = trimmed[start : end+1]
	} else {
		fallbackEnd := strings.LastIndexByte(trimmed, closeChar)
		if fallbackEnd <= start {
			extracted = trimmed[start:]
		} else {
			extracted = trimmed[start : fallbackEnd+1]
		}
	}

	return sanitizeJSONPayload(extracted)
}

// sanitizeJSONPayload escapes raw control bytes inside JSON string literals and removes
// trailing commas before '}' or ']' outside strings while leaving valid RFC 8259 JSON unchanged.
func sanitizeJSONPayload(in string) string {
	var b strings.Builder
	b.Grow(len(in))
	inString := false
	escaped := false

	for i := 0; i < len(in); i++ {
		c := in[i]
		if inString {
			if escaped {
				b.WriteByte(c)
				escaped = false
				continue
			}
			switch {
			case c == '\\':
				b.WriteByte(c)
				escaped = true
			case c == '"':
				b.WriteByte(c)
				inString = false
			case c == '\n':
				b.WriteString(`\n`)
			case c == '\r':
				b.WriteString(`\r`)
			case c == '\t':
				b.WriteString(`\t`)
			case c < 0x20:
				fmt.Fprintf(&b, `\u%04x`, c)
			default:
				b.WriteByte(c)
			}
			continue
		}

		if c == '"' {
			inString = true
			b.WriteByte(c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(in) && (in[j] == ' ' || in[j] == '\t' || in[j] == '\n' || in[j] == '\r') {
				j++
			}
			if j < len(in) && (in[j] == '}' || in[j] == ']') {
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}
