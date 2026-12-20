package ai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
)

func TestExecuteToolTurn_OpenAINativeAndSingleModelPinning(t *testing.T) {
	rt := setupAIEnv(t)
	var modelsSeen []string
	var callCount int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&callCount, 1)
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		m, _ := req["model"].(string)
		modelsSeen = append(modelsSeen, m)

		if n == 1 && m == "primary-bad" {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "overloaded"}})
			return
		}
		if n == 2 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "fallback-good",
				"choices": []map[string]any{
					{
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{
								{
									"id":   "tc_1",
									"type": "function",
									"function": map[string]any{
										"name":      "get_dashboard_overview",
										"arguments": `{"financialYear":"2026-27"}`,
									},
								},
							},
						},
					},
				},
				"usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 20},
			})
			return
		}
		// Pinned round fails — must NOT fall back to another model.
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "pinned-failed"}})
	}))
	defer srv.Close()

	_, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:        true,
		Provider:       ai.ProviderLocal,
		PrimaryModel:   "primary-bad",
		FallbackModels: []string{"fallback-good", "fallback-other"},
		DailyCallLimit: 1, // Deliberately tiny: ExecuteToolTurn must NOT burn DailyCallLimit.
		LocalBaseURL:   srv.URL,
	})
	if err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	tools := []ai.ToolDefinition{{
		Name:        "get_dashboard_overview",
		Description: "Dashboard overview",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
	}}

	// Round 0: unpinned -> falls back from primary-bad to fallback-good.
	resp, err := rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID: "admin",
		FeatureTag:  "copilot",
		TaskTag:     ai.TaskCopilot,
		Messages:    []ai.ToolMessage{{Role: "user", Content: "overview"}},
		Tools:       tools,
	})
	if err != nil {
		t.Fatalf("round 0 failed: %v", err)
	}
	if resp.ModelUsed != "fallback-good" || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "get_dashboard_overview" {
		t.Fatalf("unexpected round 0 response: %+v", resp)
	}
	if resp.UsedJSONFallback {
		t.Fatalf("expected native tool call, got JSON fallback")
	}

	// Round 1: pinned to fallback-good -> error must return directly WITHOUT trying fallback-other.
	beforeCalls := len(modelsSeen)
	_, err = rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID:    "admin",
		FeatureTag:     "copilot",
		TaskTag:        ai.TaskCopilot,
		PinnedProvider: resp.Provider,
		PinnedModel:    resp.ModelUsed,
		Messages:       []ai.ToolMessage{{Role: "user", Content: "overview"}},
		Tools:          tools,
	})
	if err == nil {
		t.Fatalf("expected pinned round error")
	}
	if len(modelsSeen)-beforeCalls != 1 || modelsSeen[len(modelsSeen)-1] != "fallback-good" {
		t.Fatalf("expected strictly 1 call to pinned model, got %v", modelsSeen[beforeCalls:])
	}

	// Verify DailyCallLimit was NOT consumed by ExecuteToolTurn.
	st, err := rt.AI.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if st.CallsUsedToday != 0 {
		t.Fatalf("expected background CallsUsedToday=0, got %d", st.CallsUsedToday)
	}
}

func TestExecuteToolTurn_GeminiAndAnthropicNativeTools(t *testing.T) {
	rt := setupAIEnv(t)

	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":generateContent") {
			t.Errorf("unexpected Gemini path: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"modelVersion": "gemini-2.5-flash",
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{"functionCall": map[string]any{"name": "query_rodtep_scrips", "args": map[string]any{"portCode": "INMAA1"}}},
						},
					},
				},
			},
			"usageMetadata": map[string]any{"promptTokenCount": 40, "candidatesTokenCount": 15},
		})
	}))
	defer gemSrv.Close()

	antSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/messages") {
			t.Errorf("unexpected Anthropic path: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "claude-sonnet-4-20250514",
			"content": []map[string]any{
				{"type": "tool_use", "id": "toolu_1", "name": "query_cepa_compliance", "input": map[string]any{}},
			},
			"usage": map[string]any{"input_tokens": 35, "output_tokens": 18},
		})
	}))
	defer antSrv.Close()

	rt.AI.ProviderBaseURLs[ai.ProviderGoogle] = gemSrv.URL
	rt.AI.ProviderBaseURLs[ai.ProviderAnthropic] = antSrv.URL

	// Gemini
	if _, err := rt.AI.SaveProviderAPIKey(ai.ProviderGoogle, "gem-test-key-12345"); err != nil {
		t.Fatalf("SaveProviderAPIKey gemini failed: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:      true,
		Provider:     ai.ProviderGoogle,
		PrimaryModel: "gemini-2.5-flash",
	}); err != nil {
		t.Fatalf("SaveSettings gemini failed: %v", err)
	}
	gResp, err := rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID: "admin",
		FeatureTag:  "copilot",
		TaskTag:     ai.TaskCopilot,
		Messages:    []ai.ToolMessage{{Role: "user", Content: "rodtep"}},
		Tools:       []ai.ToolDefinition{{Name: "query_rodtep_scrips", Description: "d"}},
	})
	if err != nil {
		t.Fatalf("Gemini tool turn failed: %v", err)
	}
	if len(gResp.ToolCalls) != 1 || gResp.ToolCalls[0].Name != "query_rodtep_scrips" {
		t.Fatalf("unexpected Gemini tool calls: %+v", gResp)
	}

	// Anthropic
	if _, err := rt.AI.SaveProviderAPIKey(ai.ProviderAnthropic, "ant-test-key-12345"); err != nil {
		t.Fatalf("SaveProviderAPIKey anthropic failed: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:      true,
		Provider:     ai.ProviderAnthropic,
		PrimaryModel: "claude-sonnet-4-20250514",
	}); err != nil {
		t.Fatalf("SaveSettings anthropic failed: %v", err)
	}
	aResp, err := rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID: "admin",
		FeatureTag:  "copilot",
		TaskTag:     ai.TaskCopilot,
		Messages:    []ai.ToolMessage{{Role: "user", Content: "cepa"}},
		Tools:       []ai.ToolDefinition{{Name: "query_cepa_compliance", Description: "d"}},
	})
	if err != nil {
		t.Fatalf("Anthropic tool turn failed: %v", err)
	}
	if len(aResp.ToolCalls) != 1 || aResp.ToolCalls[0].Name != "query_cepa_compliance" || aResp.ToolCalls[0].ID != "toolu_1" {
		t.Fatalf("unexpected Anthropic tool calls: %+v", aResp)
	}
}

func TestExecuteToolTurn_OpenRouterFreeJSONFallback(t *testing.T) {
	rt := setupAIEnv(t)

	orSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"tool_choice"`) {
			t.Errorf("JSON fallback must not send native tool_choice field")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "meta-llama/llama-3.3-70b-instruct:free",
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": `{"tool":"search_shipments","arguments":{"query":"INV-1"}}`,
					},
				},
			},
			"usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 10},
		})
	}))
	defer orSrv.Close()
	rt.AI.ProviderBaseURLs[ai.ProviderOpenRouter] = orSrv.URL

	if ai.ModelSupportsNativeTools(ai.ProviderOpenRouter, "meta-llama/llama-3.3-70b-instruct:free") {
		t.Fatalf("expected OpenRouter :free model to report SupportsTools=false")
	}

	if _, err := rt.AI.SaveProviderAPIKey(ai.ProviderOpenRouter, "sk-or-test-12345678"); err != nil {
		t.Fatalf("SaveProviderAPIKey openrouter failed: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:      true,
		Provider:     ai.ProviderOpenRouter,
		PrimaryModel: "meta-llama/llama-3.3-70b-instruct:free",
	}); err != nil {
		t.Fatalf("SaveSettings openrouter failed: %v", err)
	}

	resp, err := rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID: "admin",
		FeatureTag:  "copilot",
		TaskTag:     ai.TaskCopilot,
		Messages:    []ai.ToolMessage{{Role: "user", Content: "find INV-1"}},
		Tools:       []ai.ToolDefinition{{Name: "search_shipments", Description: "d"}},
	})
	if err != nil {
		t.Fatalf("JSON fallback failed: %v", err)
	}
	if !resp.UsedJSONFallback {
		t.Fatalf("expected UsedJSONFallback=true")
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "search_shipments" {
		t.Fatalf("unexpected fallback tool call: %+v", resp)
	}
}

func TestExecuteToolTurn_GeminiThoughtSignatureAndParallelTools(t *testing.T) {
	rt := setupAIEnv(t)

	var callNum int32
	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&callNum, 1)
		switch n {
		case 1:
			// Round 0: thought part + parallel functionCalls (signature only on first).
			_ = json.NewEncoder(w).Encode(map[string]any{
				"modelVersion": "gemini-2.5-flash",
				"candidates": []map[string]any{
					{
						"content": map[string]any{
							"role": "model",
							"parts": []map[string]any{
								{"thought": true, "text": "internal chain of thought"},
								{
									"functionCall": map[string]any{
										"name": "get_shipment_full_dossier",
										"args": map[string]any{"shipmentIdOrInvoice": "5422208"},
									},
									"thoughtSignature": "sig_opaque_abc123",
								},
								{
									"functionCall": map[string]any{
										"name": "search_shipments",
										"args": map[string]any{"query": "5422208"},
									},
								},
							},
						},
					},
				},
				"usageMetadata": map[string]any{"promptTokenCount": 50, "candidatesTokenCount": 25},
			})
		case 2:
			// Round 1: validate model turn preserves thoughtSignature only on first call,
			// strips thought text, and coalesces consecutive functionResponse parts into one user turn.
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Contents []struct {
					Role  string           `json:"role"`
					Parts []map[string]any `json:"parts"`
				} `json:"contents"`
			}
			if err := json.Unmarshal(body, &req); err != nil {
				t.Errorf("decode Round 1 request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if len(req.Contents) != 3 {
				t.Errorf("expected 3 contents (user, model, coalesced user tool responses), got %d: %s", len(req.Contents), string(body))
			}
			if len(req.Contents) >= 2 {
				modelTurn := req.Contents[1]
				if modelTurn.Role != "model" {
					t.Errorf("expected contents[1].role=model, got %q", modelTurn.Role)
				}
				if len(modelTurn.Parts) != 2 {
					t.Errorf("expected 2 functionCall parts (no thought text leaked), got %d: %+v", len(modelTurn.Parts), modelTurn.Parts)
				} else {
					for i, part := range modelTurn.Parts {
						if _, hasText := part["text"]; hasText {
							t.Errorf("model part[%d] leaked thought text: %+v", i, part)
						}
					}
					sig0, hasSig0 := modelTurn.Parts[0]["thoughtSignature"].(string)
					if !hasSig0 || sig0 != "sig_opaque_abc123" {
						w.WriteHeader(http.StatusBadRequest)
						_ = json.NewEncoder(w).Encode(map[string]any{
							"error": map[string]any{
								"message": "Function call is missing a thought_signature in functionCall parts",
							},
						})
						return
					}
					if _, hasSig1 := modelTurn.Parts[1]["thoughtSignature"]; hasSig1 {
						t.Errorf("secondary parallel functionCall must NOT include thoughtSignature: %+v", modelTurn.Parts[1])
					}
				}
			}
			if len(req.Contents) >= 3 {
				toolTurn := req.Contents[2]
				if toolTurn.Role != "user" {
					t.Errorf("expected contents[2].role=user, got %q", toolTurn.Role)
				}
				if len(toolTurn.Parts) != 2 {
					t.Errorf("expected 2 coalesced functionResponse parts in single user turn, got %d: %+v", len(toolTurn.Parts), toolTurn.Parts)
				} else {
					fr0, _ := toolTurn.Parts[0]["functionResponse"].(map[string]any)
					fr1, _ := toolTurn.Parts[1]["functionResponse"].(map[string]any)
					if fr0["name"] != "get_shipment_full_dossier" || fr1["name"] != "search_shipments" {
						t.Errorf("unexpected coalesced functionResponse names: %+v, %+v", fr0, fr1)
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"modelVersion": "gemini-2.5-flash",
				"candidates": []map[string]any{
					{
						"content": map[string]any{
							"role":  "model",
							"parts": []map[string]any{{"text": "Invoice number is INV-5422208."}},
						},
					},
				},
				"usageMetadata": map[string]any{"promptTokenCount": 70, "candidatesTokenCount": 12},
			})
		default:
			// Snake_case thought_signature on thought:true part inherited by first functionCall only.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"modelVersion": "gemini-2.5-flash",
				"candidates": []map[string]any{
					{
						"content": map[string]any{
							"role": "model",
							"parts": []map[string]any{
								{"thought": true, "text": "thinking...", "thought_signature": "sig_snake_from_thought"},
								{"functionCall": map[string]any{"name": "get_shipment_full_dossier", "args": map[string]any{}}},
								{"functionCall": map[string]any{"name": "search_shipments", "args": map[string]any{}}},
							},
						},
					},
				},
				"usageMetadata": map[string]any{"promptTokenCount": 30, "candidatesTokenCount": 10},
			})
		}
	}))
	defer gemSrv.Close()

	rt.AI.ProviderBaseURLs[ai.ProviderGoogle] = gemSrv.URL
	if _, err := rt.AI.SaveProviderAPIKey(ai.ProviderGoogle, "gem-test-key-12345"); err != nil {
		t.Fatalf("SaveProviderAPIKey gemini failed: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:      true,
		Provider:     ai.ProviderGoogle,
		PrimaryModel: "gemini-2.5-flash",
	}); err != nil {
		t.Fatalf("SaveSettings gemini failed: %v", err)
	}

	tools := []ai.ToolDefinition{
		{Name: "get_shipment_full_dossier", Description: "d"},
		{Name: "search_shipments", Description: "s"},
	}

	// Round 0
	r0, err := rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID: "admin",
		FeatureTag:  "copilot",
		TaskTag:     ai.TaskCopilot,
		Messages:    []ai.ToolMessage{{Role: "user", Content: "5422208 boe invoice no"}},
		Tools:       tools,
	})
	if err != nil {
		t.Fatalf("Round 0 failed: %v", err)
	}
	if r0.Text != "" {
		t.Fatalf("expected thought text to be excluded from r0.Text, got %q", r0.Text)
	}
	if len(r0.ToolCalls) != 2 {
		t.Fatalf("expected 2 parallel tool calls, got %+v", r0.ToolCalls)
	}
	if r0.ToolCalls[0].ThoughtSignature != "sig_opaque_abc123" {
		t.Fatalf("expected toolCalls[0].ThoughtSignature=sig_opaque_abc123, got %q", r0.ToolCalls[0].ThoughtSignature)
	}
	if r0.ToolCalls[1].ThoughtSignature != "" {
		t.Fatalf("expected toolCalls[1].ThoughtSignature empty, got %q", r0.ToolCalls[1].ThoughtSignature)
	}

	// Round 1
	r1, err := rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID:    "admin",
		FeatureTag:     "copilot",
		TaskTag:        ai.TaskCopilot,
		PinnedProvider: r0.Provider,
		PinnedModel:    r0.ModelUsed,
		Messages: []ai.ToolMessage{
			{Role: "user", Content: "5422208 boe invoice no"},
			{Role: "assistant", Content: r0.Text, ToolCalls: r0.ToolCalls},
			{Role: "tool", ToolCallID: r0.ToolCalls[0].ID, ToolName: r0.ToolCalls[0].Name, Content: `{"invoice":"INV-5422208"}`},
			{Role: "tool", ToolCallID: r0.ToolCalls[1].ID, ToolName: r0.ToolCalls[1].Name, Content: `{"count":1}`},
		},
		Tools: tools,
	})
	if err != nil {
		t.Fatalf("Round 1 failed: %v", err)
	}
	if r1.Text != "Invoice number is INV-5422208." {
		t.Fatalf("unexpected Round 1 text: %q", r1.Text)
	}

	// Snake_case thought_signature on thought:true part inherited by first functionCall only.
	rSnake, err := rt.AI.ExecuteToolTurn(context.Background(), ai.ToolTurnRequest{
		ActorUserID: "admin",
		FeatureTag:  "copilot",
		TaskTag:     ai.TaskCopilot,
		Messages:    []ai.ToolMessage{{Role: "user", Content: "check again"}},
		Tools:       tools,
	})
	if err != nil {
		t.Fatalf("snake_case round failed: %v", err)
	}
	if len(rSnake.ToolCalls) != 2 {
		t.Fatalf("expected 2 tool calls, got %+v", rSnake.ToolCalls)
	}
	if rSnake.ToolCalls[0].ThoughtSignature != "sig_snake_from_thought" {
		t.Fatalf("expected first call to inherit snake_case thought signature, got %q", rSnake.ToolCalls[0].ThoughtSignature)
	}
	if rSnake.ToolCalls[1].ThoughtSignature != "" {
		t.Fatalf("expected second parallel call NOT to inherit thought signature, got %q", rSnake.ToolCalls[1].ThoughtSignature)
	}
}
