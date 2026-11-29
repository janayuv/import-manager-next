package ai_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/ai"
)

func setupAIEnv(t *testing.T) *bootstrap.Runtime {
	t.Helper()
	t.Setenv("IMPORT_MANAGER_DB_KEY", "ai-test-key-0123456789abcdef012345")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring.json"))
	dir := filepath.Join(t.TempDir(), "appdata")
	rt, err := bootstrap.Initialize(nil, dir)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })

	if _, err := rt.Security.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}
	return rt
}

func TestRedactSensitiveTextMasksIdentifiersAndPreservesAmounts(t *testing.T) {
	raw := "GSTIN 27AAACA1234A1Z5, PAN AAACA1234A, IEC: AB12345678, contact cha@vendor.com or +91 9876543210. Customs Clearance Rs 15000 HSN 84713010."
	redacted := ai.RedactSensitiveText(raw)

	for _, secret := range []string{"27AAACA1234A1Z5", "AAACA1234A", "AB12345678", "cha@vendor.com", "9876543210"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("expected %q to be redacted in %q", secret, redacted)
		}
	}
	if !strings.Contains(redacted, "15000") || !strings.Contains(redacted, "84713010") {
		t.Fatalf("expected amounts and HSN codes preserved, got %q", redacted)
	}
}

func TestOpenRouterLifecycleFallbackCacheAndQuota(t *testing.T) {
	rt := setupAIEnv(t)

	var mu sync.Mutex
	var requestedModels []string
	var lastPrompt string
	callCount := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if r.Method == http.MethodGet && r.URL.Path == "/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":             "openrouter/free",
						"name":           "Free Models Router",
						"context_length": 200000,
						"architecture":   map[string]any{"modality": "text->text", "output_modalities": []string{"text"}},
						"pricing":        map[string]any{"prompt": "0", "completion": "0"},
					},
					{
						"id":             "nvidia/nemotron-3-nano-30b-a3b:free",
						"name":           "NVIDIA Nemotron 3 Nano 30B (:free)",
						"context_length": 262144,
						"architecture":   map[string]any{"modality": "text->text", "output_modalities": []string{"text"}},
						"pricing":        map[string]any{"prompt": "0", "completion": "0"},
					},
					{
						"id":             "nvidia/nemotron-3.5-embed-8b:free",
						"name":           "NVIDIA Nemotron Embed (:free)",
						"context_length": 8192,
						"architecture":   map[string]any{"modality": "text->embeddings", "output_modalities": []string{"embeddings"}},
						"pricing":        map[string]any{"prompt": "0", "completion": "0"},
					},
					{
						"id":             "openai/gpt-4o",
						"name":           "GPT-4o (Paid)",
						"context_length": 128000,
						"architecture":   map[string]any{"modality": "text->text", "output_modalities": []string{"text"}},
						"pricing":        map[string]any{"prompt": "0.0000025", "completion": "0.00001"},
					},
				},
			})
			return
		}

		if r.Header.Get("Authorization") != "Bearer sk-or-v1-testkey123456abcdef" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "bad key"}})
			return
		}

		rawBody, _ := io.ReadAll(r.Body)
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(rawBody, &req)
		requestedModels = append(requestedModels, req.Model)
		if len(req.Messages) > 1 {
			var asStr string
			if json.Unmarshal(req.Messages[1].Content, &asStr) == nil {
				lastPrompt = asStr
			} else {
				lastPrompt = string(req.Messages[1].Content)
			}
		}
		callCount++

		// Simulate empty reasoning-exhausted completion on primary model first, so fallback triggers.
		if req.Model == "openrouter/free" && callCount == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": req.Model,
				"choices": []map[string]any{
					{"message": map[string]any{"content": ""}},
				},
			})
			return
		}

		var content string
		switch {
		case strings.Contains(lastPrompt, "Connection health check"):
			content = "OK"
		case strings.Contains(lastPrompt, "Module:"):
			content = "Database lock timeout occurred during write; retry once no backup is running."
		case strings.Contains(lastPrompt, "Unstructured text:"):
			content = "```json\n{\"lines\":[{\"expenseType\":\"Customs Clearance\",\"basicAmount\":15000,\"cgstPct\":9,\"sgstPct\":9,\"igstPct\":0,\"tdsPct\":2,\"remarks\":\"BOE filing\"}],\"notes\":\"Matched 1 line\"}\n```"
		case strings.Contains(lastPrompt, "Target template headers:"):
			content = `{"targetToSource":{"Supplier Name":"Vendor","Email":"Contact Email"},"notes":"Mapped 2 columns"}`
		case strings.Contains(lastPrompt, "Item description:"):
			content = `{"candidates":[{"hsnCode":"85423100","description":"Electronic integrated circuits: Processors and controllers","rationale":"Industrial MCU controller IC"},{"hsnCode":"85371000","description":"Boards and panels for electric control","rationale":"If mounted as complete controller module"}],"suggestedCategory":"Electronics","suggestedEndUse":"Industrial Automation","notes":"Verify against CBIC tariff."}`
		case strings.Contains(lastPrompt, "totalShipments") && strings.Contains(lastPrompt, "partNumber"):
			content = `{"title":"Landed-Cost Drivers","summary":"Unit landed cost averaged INR 786.08 across 2 shipments.","bullets":["Customs duty (BCD+SWS+IGST) totaled INR 293,717.50.","Allocated logistics expenses added INR 40,000."],"focusAction":"Audit BOE interest charges."}`
		case strings.Contains(lastPrompt, "financialYear") || strings.Contains(lastPrompt, "activeRodtepScrips"):
			content = `{"title":"Morning Operations Briefing","summary":"4 shipments active with 2 pending BOE reconciliations.","bullets":["1 shipment past ETA requires follow-up.","2 shipments are missing BOE filings."],"focusAction":"Reconcile pending BOEs first."}`
		case strings.Contains(lastPrompt, "missedOpportunities") || strings.Contains(lastPrompt, "complianceIssues"):
			content = `{"title":"CEPA Origin Review","summary":"1 missed Korea CEPA opportunity worth INR 12,000.","bullets":["Obtain COO certificate for KR-VLV-02."],"focusAction":"Request missing COO from Korea supplier."}`
		case strings.Contains(lastPrompt, "Bill of Entry / Challan text:") || strings.Contains(lastPrompt, "attached BOE document"):
			content = `{"beNumber":"7788991","beDate":"2026-11-19","location":"INMAA4","oocDate":"","totalAssessableValue":250000,"totalDuty":48500,"dutyPaid":48500,"paymentDate":"2026-11-20","challanNumber":"CH-9090","refId":"REF-1","transactionId":"TXN-9","notes":"Extracted First Copy + Challan"}`
		case strings.Contains(lastPrompt, "CBIC Notification text:"):
			content = `{"notificationNumber":"Notification No. 30/2026","effectiveFrom":"2026-11-20","rates":[{"currencyCode":"USD","currencyName":"US Dollar","currencyUnit":1,"rateImport":85.4,"rateExport":83.9},{"currencyCode":"JPY","currencyName":"Japanese Yen","currencyUnit":100,"rateImport":56.2,"rateExport":54.8}],"notes":"Parsed 2 rates"}`
		case strings.Contains(lastPrompt, "Additional Notes:"):
			content = "This item is an industrial 32-bit microcontroller IC used for programmable logic control boards, classified under HSN 85423100."
		case strings.Contains(lastPrompt, "Extract commercial invoice") || strings.Contains(lastPrompt, "Commercial invoice text:") || strings.Contains(lastPrompt, "image_url"):
			if strings.Contains(lastPrompt, "Commercial invoice text:") || strings.Contains(lastPrompt, "Extract commercial invoice") {
				content = `{"supplierName":"Bosch GmbH","invoiceNumber":"INV-2026-99","invoiceDate":"2026-11-15","currency":"EUR","incoterm":"CIF","totalValue":2500.5,"blAwbNumber":"BL-9988","lines":[{"partNumber":"MCU-X86","description":"Industrial Controller","hsnCode":"85423100","unit":"NOS","quantity":10,"unitPrice":250.05}],"notes":"Extracted 1 line"}`
			} else {
				content = `{"lines":[{"expenseType":"Customs Clearance","basicAmount":15000,"cgstPct":9,"sgstPct":9,"igstPct":0,"tdsPct":2,"remarks":"Scanned bill"}],"notes":"Vision extracted 1 line"}`
			}
		default:
			content = `{"subject":"PO Follow-up","body":"Please share shipping docs."}`
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": req.Model,
			"choices": []map[string]any{
				{"message": map[string]any{"content": content}},
			},
		})
	}))
	defer srv.Close()

	rt.AI.BaseURL = srv.URL

	// 1. Store key & settings
	st, err := rt.AI.SaveAPIKey("sk-or-v1-testkey123456abcdef")
	if err != nil {
		t.Fatalf("SaveAPIKey failed: %v", err)
	}
	if !st.HasAPIKey || st.APIKeyHint != "sk-or-••••cdef" {
		t.Fatalf("unexpected key state: %+v", st)
	}

	st, err = rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		FallbackModels:      []string{"meta-llama/llama-3.3-70b-instruct:free"},
		DailyCallLimit:      25,
		RedactSensitiveData: true,
	})
	if err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	if !st.Enabled {
		t.Fatalf("expected AI to be enabled")
	}

	// 2. TestConnection verifies fallback on empty completion
	connRes, err := rt.AI.TestConnection()
	if err != nil {
		t.Fatalf("TestConnection returned error: %v", err)
	}
	if !connRes.Success || connRes.ModelUsed != "meta-llama/llama-3.3-70b-instruct:free" {
		t.Fatalf("expected fallback model success, got %+v", connRes)
	}

	// 2b. ListFreeModels returns text :free models and excludes embedding/paid models
	freeCatalog, err := rt.AI.ListFreeModels()
	if err != nil {
		t.Fatalf("ListFreeModels failed: %v", err)
	}
	if len(freeCatalog) != 2 {
		t.Fatalf("expected 2 text :free models, got %d: %+v", len(freeCatalog), freeCatalog)
	}
	for _, m := range freeCatalog {
		if strings.Contains(m.ID, "embed") || m.ID == "openai/gpt-4o" {
			t.Fatalf("unexpected non-chat/paid model in free catalog: %+v", m)
		}
	}

	// 3. ExplainError redacts sensitive info, saves to error_memory.ai_summary, and caches
	errRec, err := rt.Workflow.RecordError(models.RecordErrorInput{
		ModuleName:   "expenses",
		CommandName:  "SaveInvoice",
		ErrorCode:    "SQL_BUSY",
		ErrorMessage: "Lock timeout for contact ops@acme.in",
		Severity:     "error",
	})
	if err != nil {
		t.Fatalf("RecordError failed: %v", err)
	}

	expRes, err := rt.AI.ExplainError(errRec.ID)
	if err != nil {
		t.Fatalf("ExplainError failed: %v", err)
	}
	if expRes.Cached || !strings.Contains(expRes.Summary, "Database lock timeout") {
		t.Fatalf("unexpected ExplainError result: %+v", expRes)
	}
	if strings.Contains(lastPrompt, "ops@acme.in") {
		t.Fatalf("expected email to be redacted before sending to OpenRouter, prompt was %q", lastPrompt)
	}

	// Second ExplainError call must hit persisted ai_summary cache without calling OpenRouter
	callsBefore := callCount
	expCached, err := rt.AI.ExplainError(errRec.ID)
	if err != nil {
		t.Fatalf("cached ExplainError failed: %v", err)
	}
	if !expCached.Cached || callCount != callsBefore {
		t.Fatalf("expected cached ExplainError without HTTP call, got %+v (calls before=%d after=%d)", expCached, callsBefore, callCount)
	}

	// 4. ParseExpenseLines parses fenced JSON & formats tab-delimited paste output
	if _, err := rt.DB.DB().Exec(`INSERT OR IGNORE INTO expense_types (id, name, is_active) VALUES ('et-1', 'Customs Clearance', 1)`); err != nil {
		t.Fatalf("seed expense_types failed: %v", err)
	}

	parsed, err := rt.AI.ParseExpenseLines("CHA bill: Customs clearance Rs 15,000 + 9% CGST + 9% SGST, TDS 2% for BOE filing")
	if err != nil {
		t.Fatalf("ParseExpenseLines failed: %v", err)
	}
	if len(parsed.Lines) != 1 || parsed.Lines[0].ExpenseType != "Customs Clearance" {
		t.Fatalf("unexpected parsed expense lines: %+v", parsed)
	}
	if !strings.Contains(parsed.FormattedPasteText, "Customs Clearance\t15000.00\t9.00\t9.00\t0.00\t2.00\tBOE filing") {
		t.Fatalf("unexpected formatted paste text: %q", parsed.FormattedPasteText)
	}

	// Cached ParseExpenseLines hit
	callsBefore = callCount
	parsedCached, err := rt.AI.ParseExpenseLines("CHA bill: Customs clearance Rs 15,000 + 9% CGST + 9% SGST, TDS 2% for BOE filing")
	if err != nil || !parsedCached.Cached || callCount != callsBefore {
		t.Fatalf("expected cached ParseExpenseLines, err=%v cached=%v", err, parsedCached.Cached)
	}

	// 4b. MapCsvHeaders limits sample rows to 3 lines, redacts emails, and caches result
	csvSample := "Vendor,Contact Email\nBosch GmbH,sales@bosch.example\nRow2,two@bosch.example\nRow3,three@bosch.example\nRow4,four@bosch.example"
	mapRes, err := rt.AI.MapCsvHeaders([]string{"Supplier Name", "Email", "Country"}, csvSample)
	if err != nil {
		t.Fatalf("MapCsvHeaders failed: %v", err)
	}
	if mapRes.TargetToSource["Supplier Name"] != "Vendor" || mapRes.TargetToSource["Email"] != "Contact Email" {
		t.Fatalf("unexpected CSV mapping: %+v", mapRes)
	}
	if strings.Contains(lastPrompt, "Row3") || strings.Contains(lastPrompt, "sales@bosch.example") {
		t.Fatalf("expected MapCsvHeaders to limit rows and redact emails, prompt was %q", lastPrompt)
	}
	callsBefore = callCount
	mapCached, err := rt.AI.MapCsvHeaders([]string{"Supplier Name", "Email", "Country"}, csvSample)
	if err != nil || !mapCached.Cached || callCount != callsBefore {
		t.Fatalf("expected cached MapCsvHeaders, err=%v cached=%v", err, mapCached.Cached)
	}

	// 4c. ExtractCommercialInvoice supports multimodal image data URLs and formats paste text
	samplePng := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	invRes, err := rt.AI.ExtractCommercialInvoice("Commercial invoice INV-2026-99", []string{samplePng})
	if err != nil {
		t.Fatalf("ExtractCommercialInvoice failed: %v", err)
	}
	if invRes.InvoiceNumber != "INV-2026-99" || invRes.Currency != "EUR" || len(invRes.Lines) != 1 {
		t.Fatalf("unexpected extracted invoice: %+v", invRes)
	}
	if !strings.Contains(invRes.FormattedPasteText, "MCU-X86\tIndustrial Controller\tNOS\t10\t250.0500") {
		t.Fatalf("unexpected formatted invoice paste text: %q", invRes.FormattedPasteText)
	}
	if !strings.Contains(lastPrompt, "image_url") {
		t.Fatalf("expected multimodal image_url payload in request, got %q", lastPrompt)
	}

	// Reject unsupported image scheme cleanly
	if _, err := rt.AI.ParseExpenseDocument("", []string{"https://evil.example/a.png"}); err == nil {
		t.Fatalf("expected unsupported image URL scheme error")
	}

	// 4d. SuggestHSN returns candidate HSN headings, redacts emails, and caches
	hsnRes, err := rt.AI.SuggestHSN("Industrial 32-bit MCU microcontroller", "For PLC board; contact eng@acme.in", "Germany", []string{"Electronics", "Raw Materials"})
	if err != nil {
		t.Fatalf("SuggestHSN failed: %v", err)
	}
	if len(hsnRes.Candidates) != 2 || hsnRes.Candidates[0].HsnCode != "85423100" || hsnRes.SuggestedCategory != "Electronics" {
		t.Fatalf("unexpected SuggestHSN result: %+v", hsnRes)
	}
	if strings.Contains(lastPrompt, "eng@acme.in") {
		t.Fatalf("expected email redacted in SuggestHSN prompt, got %q", lastPrompt)
	}
	callsBefore = callCount
	hsnCached, err := rt.AI.SuggestHSN("Industrial 32-bit MCU microcontroller", "For PLC board; contact eng@acme.in", "Germany", []string{"Electronics", "Raw Materials"})
	if err != nil || !hsnCached.Cached || callCount != callsBefore {
		t.Fatalf("expected cached SuggestHSN, err=%v cached=%v", err, hsnCached.Cached)
	}

	// 4e. GenerateExecutiveBriefing & ExplainPartCostVariance summarize metrics and cache
	briefRes, err := rt.AI.GenerateExecutiveBriefing(`{"financialYear":"2026-27","activeRodtepScrips":3,"pendingBoes":2}`)
	if err != nil {
		t.Fatalf("GenerateExecutiveBriefing failed: %v", err)
	}
	if briefRes.Title != "Morning Operations Briefing" || len(briefRes.Bullets) != 2 {
		t.Fatalf("unexpected briefing result: %+v", briefRes)
	}
	callsBefore = callCount
	briefCached, err := rt.AI.GenerateExecutiveBriefing(`{"financialYear":"2026-27","activeRodtepScrips":3,"pendingBoes":2}`)
	if err != nil || !briefCached.Cached || callCount != callsBefore {
		t.Fatalf("expected cached GenerateExecutiveBriefing, err=%v cached=%v", err, briefCached.Cached)
	}

	varRes, err := rt.AI.ExplainPartCostVariance(`{"partNumber":"BEAR-6204","summary":{"totalShipments":2,"avgLandedCostPerUnit":786.08}}`)
	if err != nil {
		t.Fatalf("ExplainPartCostVariance failed: %v", err)
	}
	if varRes.Title != "Landed-Cost Drivers" || len(varRes.Bullets) != 2 {
		t.Fatalf("unexpected variance result: %+v", varRes)
	}

	// 4f. ExtractBOE, ParseCBICNotification, and AnalyzeCepaOpportunities
	boeRes, err := rt.AI.ExtractBOE("Bill of Entry 7788991 dated 2026-11-19 Port INMAA4 Challan CH-9090 Paid 48500", nil)
	if err != nil {
		t.Fatalf("ExtractBOE failed: %v", err)
	}
	if boeRes.BeNumber != "7788991" || boeRes.Location != "INMAA4" || boeRes.ChallanNumber != "CH-9090" {
		t.Fatalf("unexpected ExtractBOE result: %+v", boeRes)
	}

	cbicRes, err := rt.AI.ParseCBICNotification("Notification No. 30/2026 w.e.f 20-11-2026 USD 85.40 / 83.90, JPY (100) 56.20 / 54.80", nil)
	if err != nil {
		t.Fatalf("ParseCBICNotification failed: %v", err)
	}
	if cbicRes.NotificationNumber != "Notification No. 30/2026" || len(cbicRes.Rates) != 2 || cbicRes.Rates[1].CurrencyUnit != 100 {
		t.Fatalf("unexpected ParseCBICNotification result: %+v", cbicRes)
	}

	cepaRes, err := rt.AI.AnalyzeCepaOpportunities(`{"complianceIssues":[],"missedOpportunities":[{"partNumber":"KR-VLV-02"}]}`)
	if err != nil {
		t.Fatalf("AnalyzeCepaOpportunities failed: %v", err)
	}
	if cepaRes.Title != "CEPA Origin Review" || len(cepaRes.Bullets) != 1 {
		t.Fatalf("unexpected AnalyzeCepaOpportunities result: %+v", cepaRes)
	}

	// 4g. GenerateTechnicalWriteUp generates customs write-up and caches
	twRes, err := rt.AI.GenerateTechnicalWriteUp(models.AITechnicalWriteUpInput{
		PartNumber:      "MCU-X86",
		ItemDescription: "Industrial 32-bit MCU microcontroller",
		HsnCode:         "85423100",
		Category:        "Electronics",
		EndUse:          "Industrial Automation",
		CountryOfOrigin: "Germany",
	})
	if err != nil {
		t.Fatalf("GenerateTechnicalWriteUp failed: %v", err)
	}
	if !strings.Contains(twRes.WriteUp, "85423100") || twRes.Cached {
		t.Fatalf("unexpected GenerateTechnicalWriteUp result: %+v", twRes)
	}
	callsBefore = callCount
	twCached, err := rt.AI.GenerateTechnicalWriteUp(models.AITechnicalWriteUpInput{
		PartNumber:      "MCU-X86",
		ItemDescription: "Industrial 32-bit MCU microcontroller",
		HsnCode:         "85423100",
		Category:        "Electronics",
		EndUse:          "Industrial Automation",
		CountryOfOrigin: "Germany",
	})
	if err != nil || !twCached.Cached || callCount != callsBefore {
		t.Fatalf("expected cached GenerateTechnicalWriteUp, err=%v cached=%v", err, twCached.Cached)
	}

	// 5. Daily call quota check blocks once usage >= dailyCallLimit
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		DailyCallLimit:      1,
		RedactSensitiveData: true,
	}); err != nil {
		t.Fatalf("SaveSettings limit=1 failed: %v", err)
	}
	if _, err := rt.AI.DraftCommunication(models.AIDraftCommunicationInput{
		Purpose:        "po_followup",
		RecipientName:  "Acme Forwarders",
		ReferenceNo:    "PO-100",
		ContextSummary: "Need BL copy",
	}); err == nil || !strings.Contains(err.Error(), "daily AI call limit reached") {
		t.Fatalf("expected daily limit error, got %v", err)
	}

	// 6. DeleteAPIKey clears stored key
	afterDel, err := rt.AI.DeleteAPIKey()
	if err != nil {
		t.Fatalf("DeleteAPIKey failed: %v", err)
	}
	if afterDel.HasAPIKey || afterDel.APIKeyHint != "" {
		t.Fatalf("expected API key cleared, got %+v", afterDel)
	}
}
