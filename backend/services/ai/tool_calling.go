package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ToolDefinition describes a single read-only ERP tool exposed to LLM tool-calling loops.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ToolCall represents one model-requested tool invocation.
type ToolCall struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	ArgumentsJSON    string `json:"argumentsJson"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

// ToolMessage represents one turn in a multi-turn tool-calling conversation.
type ToolMessage struct {
	Role       string     `json:"role"` // system | user | assistant | tool
	Content    string     `json:"content"`
	ToolCallID string     `json:"toolCallId,omitempty"`
	ToolName   string     `json:"toolName,omitempty"`
	ToolCalls  []ToolCall `json:"toolCalls,omitempty"`
}

// ToolTurnRequest configures a single LLM round inside a bounded tool-calling loop.
type ToolTurnRequest struct {
	ActorUserID    string
	FeatureTag     string
	TaskTag        string
	PinnedProvider string
	PinnedModel    string
	Messages       []ToolMessage
	Tools          []ToolDefinition
	MaxTokens      int
	OnDelta        func(chunk string)
}

// ToolTurnResponse captures the model output, requested tool calls, token counts, and pinned model.
type ToolTurnResponse struct {
	Provider         string
	ModelUsed        string
	Text             string
	ToolCalls        []ToolCall
	PromptTokens     int64
	CompletionTokens int64
	UsedJSONFallback bool
}

// ModelSupportsNativeTools reports whether the given provider/model pair reliably supports native function/tool calling.
func ModelSupportsNativeTools(provider, model string) bool {
	normProv := normalizeProvider(provider)
	lowerModel := strings.ToLower(strings.TrimSpace(model))
	for _, p := range defaultProviderModelPresets(normProv) {
		if strings.EqualFold(p.ID, model) {
			return p.SupportsTools
		}
	}
	switch normProv {
	case ProviderOpenAI:
		return !strings.HasPrefix(lowerModel, "o1-mini") && !strings.HasPrefix(lowerModel, "o1-preview")
	case ProviderGoogle:
		return !strings.Contains(lowerModel, "embed")
	case ProviderAnthropic:
		return strings.Contains(lowerModel, "claude")
	case ProviderDeepSeek:
		return !strings.Contains(lowerModel, "reasoner")
	case ProviderLocal:
		return !strings.Contains(lowerModel, "embed") && !strings.Contains(lowerModel, "vl") && !strings.Contains(lowerModel, "llava")
	case ProviderOpenRouter:
		if strings.HasSuffix(lowerModel, ":free") || lowerModel == "openrouter/free" {
			return false
		}
		return !strings.Contains(lowerModel, "embed")
	default:
		return false
	}
}

// ExecuteToolTurn runs one multi-turn model round with strict single-model-per-run pinning:
// fallback across FallbackModels is allowed ONLY when req.PinnedModel is empty (round 0).
// It enforces per-minute RPM and records telemetry into ai_usage_ledger without burning DailyCallLimit.
func (s *Service) ExecuteToolTurn(ctx context.Context, req ToolTurnRequest) (ToolTurnResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	featureTag := strings.TrimSpace(req.FeatureTag)
	if featureTag == "" {
		featureTag = "copilot"
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2048
	}

	var cfg persistedAIConfig
	var apiKey string
	var candidates []string

	if strings.TrimSpace(req.PinnedModel) != "" {
		var err error
		cfg, apiKey, err = s.ResolveConfigForTask(req.TaskTag, false, req.PinnedProvider, req.PinnedModel)
		if err != nil {
			return ToolTurnResponse{}, err
		}
		candidates = []string{strings.TrimSpace(req.PinnedModel)}
	} else {
		var err error
		cfg, apiKey, err = s.ResolveConfigForTask(req.TaskTag, false, "", "")
		if err != nil {
			return ToolTurnResponse{}, err
		}
		candidates = append(candidates, cfg.PrimaryModel)
		candidates = append(candidates, cfg.FallbackModels...)
	}

	// Enforce per-minute RPM without consuming background DailyCallLimit.
	if err := s.checkRPMOnly(cfg.Provider); err != nil {
		return ToolTurnResponse{}, err
	}

	baseURL := s.resolveBaseURLWithConfig(cfg.Provider, cfg.LocalBaseURL)
	var lastErr error

	for _, modelID := range candidates {
		modelID = strings.TrimSpace(modelID)
		if modelID == "" || strings.Contains(strings.ToLower(modelID), "embed") {
			continue
		}
		start := time.Now()
		var resp ToolTurnResponse
		var err error

		if len(req.Tools) > 0 && !ModelSupportsNativeTools(cfg.Provider, modelID) {
			resp, err = s.executeJSONFallbackToolTurn(ctx, cfg.Provider, baseURL, apiKey, modelID, req.Messages, req.Tools, maxTokens)
		} else {
			switch normalizeProvider(cfg.Provider) {
			case ProviderGoogle:
				resp, err = callGoogleGeminiTools(ctx, s.httpClient, baseURL, apiKey, modelID, req.Messages, req.Tools, maxTokens)
			case ProviderAnthropic:
				resp, err = callAnthropicClaudeTools(ctx, s.httpClient, baseURL, apiKey, modelID, req.Messages, req.Tools, maxTokens)
			default:
				resp, err = callOpenAICompatibleTools(ctx, s.httpClient, cfg.Provider, baseURL, apiKey, modelID, req.Messages, req.Tools, maxTokens)
			}
		}

		latencyMs := time.Since(start).Milliseconds()
		usage := completionUsage{PromptTokens: resp.PromptTokens, CompletionTokens: resp.CompletionTokens}
		if err == nil {
			resp.Provider = cfg.Provider
			if strings.TrimSpace(resp.ModelUsed) == "" {
				resp.ModelUsed = modelID
			}
			s.recordUsageLedger(req.ActorUserID, featureTag, cfg.Provider, resp.ModelUsed, usage, latencyMs, "SUCCESS", "")
			if req.OnDelta != nil && len(resp.ToolCalls) == 0 && strings.TrimSpace(resp.Text) != "" {
				emitChunkedDeltas(resp.Text, req.OnDelta)
			}
			return resp, nil
		}

		status := "ERROR"
		if errors.Is(err, context.Canceled) {
			status = "CANCELLED"
		}
		s.recordUsageLedger(req.ActorUserID, featureTag, cfg.Provider, modelID, usage, latencyMs, status, err.Error())
		lastErr = err

		// Strict pinning: never fall back mid-run when PinnedModel was supplied.
		if strings.TrimSpace(req.PinnedModel) != "" {
			return ToolTurnResponse{}, err
		}
		var apiErr *providerAPIError
		if errors.As(err, &apiErr) && apiErr.isRetryableFallback() {
			continue
		}
		return ToolTurnResponse{}, err
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("no %s model succeeded for tool turn", providerDisplayName(cfg.Provider))
	}
	return ToolTurnResponse{}, lastErr
}

func (s *Service) checkRPMOnly(provider string) error {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	maxRPM := providerMaxRPM(provider)
	now := s.nowFn()
	cutoff := now.Add(-1 * time.Minute)
	kept := s.rpmTimestamps[:0]
	for _, ts := range s.rpmTimestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxRPM {
		return fmt.Errorf("per-minute AI rate limit reached (%d requests/min for %s); wait a few seconds and retry", maxRPM, providerDisplayName(provider))
	}
	s.rpmTimestamps = append(kept, now)
	return nil
}

func emitChunkedDeltas(text string, onDelta func(chunk string)) {
	const chunkSize = 48
	runes := []rune(text)
	for i := 0; i < len(runes); i += chunkSize {
		end := i + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		onDelta(string(runes[i:end]))
	}
}

func (s *Service) executeJSONFallbackToolTurn(
	ctx context.Context,
	provider string,
	baseURL string,
	apiKey string,
	model string,
	messages []ToolMessage,
	tools []ToolDefinition,
	maxTokens int,
) (ToolTurnResponse, error) {
	toolIndex := make(map[string]bool, len(tools))
	catalog := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		toolIndex[t.Name] = true
		catalog = append(catalog, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"parameters":  t.Parameters,
		})
	}
	catalogJSON, _ := json.Marshal(catalog)

	var sysBuilder strings.Builder
	var userBuilder strings.Builder
	for _, m := range messages {
		switch m.Role {
		case "system":
			if sysBuilder.Len() > 0 {
				sysBuilder.WriteString("\n")
			}
			sysBuilder.WriteString(m.Content)
		case "user":
			userBuilder.WriteString("\nUser: " + m.Content)
		case "assistant":
			if len(m.ToolCalls) > 0 {
				tcJSON, _ := json.Marshal(m.ToolCalls)
				userBuilder.WriteString("\nAssistant tool call: " + string(tcJSON))
			} else if strings.TrimSpace(m.Content) != "" {
				userBuilder.WriteString("\nAssistant: " + m.Content)
			}
		case "tool":
			userBuilder.WriteString(fmt.Sprintf("\nTool result (%s): %s", m.ToolName, m.Content))
		}
	}

	sysBuilder.WriteString("\n\nJSON TOOL PROTOCOL: Available read-only tools:\n")
	sysBuilder.WriteString(string(catalogJSON))
	sysBuilder.WriteString("\nTo call ONE tool, respond ONLY with JSON: {\"tool\":\"<exact_tool_name>\",\"arguments\":{...}}. If you already have enough data, reply directly in clear markdown (do NOT wrap final answers in tool JSON).")

	text, resolvedModel, usage, err := callProviderChat(ctx, s.httpClient, provider, baseURL, apiKey, model, sysBuilder.String(), strings.TrimSpace(userBuilder.String()), nil, maxTokens)
	if err != nil {
		return ToolTurnResponse{PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens}, err
	}

	resp := ToolTurnResponse{
		Provider:         provider,
		ModelUsed:        resolvedModel,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		UsedJSONFallback: true,
	}

	extracted := extractJSONPayload(text)
	if strings.HasPrefix(strings.TrimSpace(extracted), "{") {
		var maybeTool struct {
			Tool      string          `json:"tool"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal([]byte(extracted), &maybeTool) == nil && toolIndex[strings.TrimSpace(maybeTool.Tool)] {
			args := strings.TrimSpace(string(maybeTool.Arguments))
			if args == "" || args == "null" {
				args = "{}"
			}
			resp.ToolCalls = []ToolCall{{
				ID:            "json_tc_1",
				Name:          strings.TrimSpace(maybeTool.Tool),
				ArgumentsJSON: args,
			}}
			return resp, nil
		}
	}

	resp.Text = text
	return resp, nil
}

func callOpenAICompatibleTools(
	ctx context.Context,
	httpClient *http.Client,
	provider string,
	baseURL string,
	apiKey string,
	model string,
	messages []ToolMessage,
	tools []ToolDefinition,
	maxTokens int,
) (ToolTurnResponse, error) {
	normProvider := normalizeProvider(provider)
	wireMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case "assistant":
			msg := map[string]any{"role": "assistant"}
			if m.Content != "" || len(m.ToolCalls) == 0 {
				msg["content"] = m.Content
			}
			if len(m.ToolCalls) > 0 {
				tcs := make([]map[string]any, 0, len(m.ToolCalls))
				for _, tc := range m.ToolCalls {
					args := strings.TrimSpace(tc.ArgumentsJSON)
					if args == "" {
						args = "{}"
					}
					tcs = append(tcs, map[string]any{
						"id":   tc.ID,
						"type": "function",
						"function": map[string]any{
							"name":      tc.Name,
							"arguments": args,
						},
					})
				}
				msg["tool_calls"] = tcs
			}
			wireMsgs = append(wireMsgs, msg)
		case "tool":
			wireMsgs = append(wireMsgs, map[string]any{
				"role":         "tool",
				"tool_call_id": m.ToolCallID,
				"content":      m.Content,
			})
		default:
			wireMsgs = append(wireMsgs, map[string]any{
				"role":    m.Role,
				"content": m.Content,
			})
		}
	}

	reqBody := map[string]any{
		"model":    model,
		"messages": wireMsgs,
	}
	lowerModel := strings.ToLower(strings.TrimSpace(model))
	isOpenAIReasoning := normProvider == ProviderOpenAI &&
		(strings.HasPrefix(lowerModel, "o1") || strings.HasPrefix(lowerModel, "o3") || strings.HasPrefix(lowerModel, "o4"))
	if isOpenAIReasoning {
		reqBody["max_completion_tokens"] = maxTokens
	} else {
		reqBody["temperature"] = 0.2
		reqBody["max_tokens"] = maxTokens
	}

	if len(tools) > 0 {
		wireTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			params := t.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			wireTools = append(wireTools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  params,
				},
			})
		}
		reqBody["tools"] = wireTools
		reqBody["tool_choice"] = "auto"
	}

	rawReq, err := json.Marshal(reqBody)
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("marshal %s tool request: %w", providerDisplayName(normProvider), err)
	}
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("build %s tool request: %w", providerDisplayName(normProvider), err)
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
		return ToolTurnResponse{}, fmt.Errorf("call %s tools: %w", providerDisplayName(normProvider), err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("read %s tool response: %w", providerDisplayName(normProvider), err)
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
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
		Error *struct {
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
		return ToolTurnResponse{}, &providerAPIError{Provider: normProvider, StatusCode: resp.StatusCode, Message: msg}
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return ToolTurnResponse{}, &providerAPIError{Provider: normProvider, StatusCode: http.StatusBadGateway, Message: parsed.Error.Message}
	}
	if len(parsed.Choices) == 0 {
		return ToolTurnResponse{}, &providerAPIError{Provider: normProvider, StatusCode: http.StatusBadGateway, Message: "empty choices array", Retryable: true}
	}

	out := ToolTurnResponse{
		Provider:  normProvider,
		ModelUsed: strings.TrimSpace(parsed.Model),
		Text:      strings.TrimSpace(parsed.Choices[0].Message.Content),
	}
	if out.ModelUsed == "" {
		out.ModelUsed = model
	}
	if parsed.Usage != nil {
		out.PromptTokens = parsed.Usage.PromptTokens
		out.CompletionTokens = parsed.Usage.CompletionTokens
	}
	for i, tc := range parsed.Choices[0].Message.ToolCalls {
		name := strings.TrimSpace(tc.Function.Name)
		if name == "" {
			continue
		}
		id := strings.TrimSpace(tc.ID)
		if id == "" {
			id = fmt.Sprintf("tc_%d", i+1)
		}
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{ID: id, Name: name, ArgumentsJSON: args})
	}
	return out, nil
}

func callGoogleGeminiTools(
	ctx context.Context,
	httpClient *http.Client,
	baseURL string,
	apiKey string,
	model string,
	messages []ToolMessage,
	tools []ToolDefinition,
	maxTokens int,
) (ToolTurnResponse, error) {
	cleanModel := strings.TrimPrefix(strings.TrimSpace(model), "models/")
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/models/" + cleanModel + ":generateContent"

	var systemText []string
	contents := make([]map[string]any, 0, len(messages))
	lastWasToolResponse := false
	for _, m := range messages {
		switch m.Role {
		case "system":
			if strings.TrimSpace(m.Content) != "" {
				systemText = append(systemText, m.Content)
			}
		case "user":
			lastWasToolResponse = false
			contents = append(contents, map[string]any{
				"role":  "user",
				"parts": []map[string]any{{"text": m.Content}},
			})
		case "assistant":
			lastWasToolResponse = false
			var parts []map[string]any
			if strings.TrimSpace(m.Content) != "" {
				parts = append(parts, map[string]any{"text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				var argsObj map[string]any
				_ = json.Unmarshal([]byte(tc.ArgumentsJSON), &argsObj)
				if argsObj == nil {
					argsObj = map[string]any{}
				}
				part := map[string]any{
					"functionCall": map[string]any{
						"name": tc.Name,
						"args": argsObj,
					},
				}
				if sig := strings.TrimSpace(tc.ThoughtSignature); sig != "" {
					part["thoughtSignature"] = sig
				}
				parts = append(parts, part)
			}
			if len(parts) > 0 {
				contents = append(contents, map[string]any{"role": "model", "parts": parts})
			}
		case "tool":
			var respObj map[string]any
			if json.Unmarshal([]byte(m.Content), &respObj) != nil || respObj == nil {
				respObj = map[string]any{"result": m.Content}
			}
			frPart := map[string]any{
				"functionResponse": map[string]any{
					"name":     m.ToolName,
					"response": respObj,
				},
			}
			if lastWasToolResponse && len(contents) > 0 {
				if existingParts, ok := contents[len(contents)-1]["parts"].([]map[string]any); ok {
					contents[len(contents)-1]["parts"] = append(existingParts, frPart)
				}
			} else {
				contents = append(contents, map[string]any{
					"role":  "user",
					"parts": []map[string]any{frPart},
				})
				lastWasToolResponse = true
			}
		}
	}

	reqMap := map[string]any{
		"contents": contents,
		"generationConfig": map[string]any{
			"temperature":     0.2,
			"maxOutputTokens": maxTokens,
		},
	}
	if len(systemText) > 0 {
		reqMap["systemInstruction"] = map[string]any{
			"parts": []map[string]any{{"text": strings.Join(systemText, "\n")}},
		}
	}
	if len(tools) > 0 {
		decls := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			params := t.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			decls = append(decls, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  params,
			})
		}
		reqMap["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}

	rawReq, err := json.Marshal(reqMap)
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("marshal Gemini tool request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("build Gemini tool request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)

	resp, err := httpClient.Do(req)
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("call Gemini tools: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("read Gemini tool response: %w", err)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text                  string `json:"text"`
					Thought               bool   `json:"thought"`
					ThoughtSignature      string `json:"thoughtSignature"`
					ThoughtSignatureSnake string `json:"thought_signature"`
					FunctionCall          *struct {
						ID   string         `json:"id"`
						Name string         `json:"name"`
						Args map[string]any `json:"args"`
					} `json:"functionCall"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata *struct {
			PromptTokenCount     int64 `json:"promptTokenCount"`
			CandidatesTokenCount int64 `json:"candidatesTokenCount"`
		} `json:"usageMetadata"`
		ModelVersion string `json:"modelVersion"`
		Error        *struct {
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
		return ToolTurnResponse{}, &providerAPIError{Provider: ProviderGoogle, StatusCode: resp.StatusCode, Message: msg}
	}

	out := ToolTurnResponse{
		Provider:  ProviderGoogle,
		ModelUsed: strings.TrimSpace(parsed.ModelVersion),
	}
	if out.ModelUsed == "" {
		out.ModelUsed = cleanModel
	}
	if parsed.UsageMetadata != nil {
		out.PromptTokens = parsed.UsageMetadata.PromptTokenCount
		out.CompletionTokens = parsed.UsageMetadata.CandidatesTokenCount
	}

	var textParts []string
	var pendingThoughtSig string
	if len(parsed.Candidates) > 0 {
		for idx, p := range parsed.Candidates[0].Content.Parts {
			sig := strings.TrimSpace(p.ThoughtSignature)
			if sig == "" {
				sig = strings.TrimSpace(p.ThoughtSignatureSnake)
			}
			if p.Thought {
				if sig != "" && len(out.ToolCalls) == 0 {
					pendingThoughtSig = sig
				}
			} else if strings.TrimSpace(p.Text) != "" {
				textParts = append(textParts, p.Text)
			}
			if p.FunctionCall != nil && strings.TrimSpace(p.FunctionCall.Name) != "" {
				if sig == "" && len(out.ToolCalls) == 0 && pendingThoughtSig != "" {
					sig = pendingThoughtSig
				}
				pendingThoughtSig = ""
				argsBytes, _ := json.Marshal(p.FunctionCall.Args)
				argsStr := string(argsBytes)
				if argsStr == "" || argsStr == "null" {
					argsStr = "{}"
				}
				tcID := strings.TrimSpace(p.FunctionCall.ID)
				if tcID == "" {
					tcID = fmt.Sprintf("gem_tc_%d", idx+1)
				}
				out.ToolCalls = append(out.ToolCalls, ToolCall{
					ID:               tcID,
					Name:             strings.TrimSpace(p.FunctionCall.Name),
					ArgumentsJSON:    argsStr,
					ThoughtSignature: sig,
				})
			}
		}
	}
	out.Text = strings.TrimSpace(strings.Join(textParts, "\n"))
	return out, nil
}

func callAnthropicClaudeTools(
	ctx context.Context,
	httpClient *http.Client,
	baseURL string,
	apiKey string,
	model string,
	messages []ToolMessage,
	tools []ToolDefinition,
	maxTokens int,
) (ToolTurnResponse, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/messages"

	var systemText []string
	wireMsgs := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case "system":
			if strings.TrimSpace(m.Content) != "" {
				systemText = append(systemText, m.Content)
			}
		case "user":
			wireMsgs = append(wireMsgs, map[string]any{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": m.Content},
				},
			})
		case "assistant":
			var blocks []map[string]any
			if strings.TrimSpace(m.Content) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				var inputObj map[string]any
				_ = json.Unmarshal([]byte(tc.ArgumentsJSON), &inputObj)
				if inputObj == nil {
					inputObj = map[string]any{}
				}
				blocks = append(blocks, map[string]any{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": inputObj,
				})
			}
			if len(blocks) > 0 {
				wireMsgs = append(wireMsgs, map[string]any{"role": "assistant", "content": blocks})
			}
		case "tool":
			wireMsgs = append(wireMsgs, map[string]any{
				"role": "user",
				"content": []map[string]any{
					{
						"type":        "tool_result",
						"tool_use_id": m.ToolCallID,
						"content":     m.Content,
					},
				},
			})
		}
	}

	reqMap := map[string]any{
		"model":       model,
		"max_tokens":  maxTokens,
		"temperature": 0.2,
		"messages":    wireMsgs,
	}
	if len(systemText) > 0 {
		reqMap["system"] = strings.Join(systemText, "\n")
	}
	if len(tools) > 0 {
		wireTools := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			schema := t.Parameters
			if schema == nil {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			wireTools = append(wireTools, map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": schema,
			})
		}
		reqMap["tools"] = wireTools
	}

	rawReq, err := json.Marshal(reqMap)
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("marshal Anthropic tool request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("build Anthropic tool request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", AnthropicAPIVersion)

	resp, err := httpClient.Do(req)
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("call Anthropic tools: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ToolTurnResponse{}, fmt.Errorf("read Anthropic tool response: %w", err)
	}

	var parsed struct {
		Model   string `json:"model"`
		Content []struct {
			Type  string         `json:"type"`
			Text  string         `json:"text"`
			ID    string         `json:"id"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		} `json:"content"`
		Usage *struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
		Error *struct {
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
		return ToolTurnResponse{}, &providerAPIError{Provider: ProviderAnthropic, StatusCode: resp.StatusCode, Message: msg}
	}

	out := ToolTurnResponse{
		Provider:  ProviderAnthropic,
		ModelUsed: strings.TrimSpace(parsed.Model),
	}
	if out.ModelUsed == "" {
		out.ModelUsed = model
	}
	if parsed.Usage != nil {
		out.PromptTokens = parsed.Usage.InputTokens
		out.CompletionTokens = parsed.Usage.OutputTokens
	}

	var textParts []string
	for idx, block := range parsed.Content {
		switch block.Type {
		case "text":
			if strings.TrimSpace(block.Text) != "" {
				textParts = append(textParts, block.Text)
			}
		case "tool_use":
			argsBytes, _ := json.Marshal(block.Input)
			argsStr := string(argsBytes)
			if argsStr == "" || argsStr == "null" {
				argsStr = "{}"
			}
			id := strings.TrimSpace(block.ID)
			if id == "" {
				id = fmt.Sprintf("ant_tc_%d", idx+1)
			}
			out.ToolCalls = append(out.ToolCalls, ToolCall{
				ID:            id,
				Name:          strings.TrimSpace(block.Name),
				ArgumentsJSON: argsStr,
			})
		}
	}
	out.Text = strings.TrimSpace(strings.Join(textParts, "\n"))
	return out, nil
}
