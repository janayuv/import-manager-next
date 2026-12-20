package ai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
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

func TestRedactLogisticsPII_PreservesShippingRefs(t *testing.T) {
	raw := strings.Join([]string{
		"Supplier GSTIN: 27AAACA1234A1Z5, PAN: AAACA1234A, IEC No: AB12345678",
		"Email: ops@forwarder.com, billing@supplier.de",
		"Phone: +91 9876543210 | Tel: 044-22334455 | Fax: +91-44-22334456 | Mobile: 9811223344",
		"Direct: +44 20 7946 0958 | Account No: 00112233445566 | Bank A/C: 998877665544",
		"Account Manager: John Doe",
		"AWB: 17612345678 | Ocean BL: MAEU6391827364 | Container: MSCU1234567",
		"Invoice No: INV-202611150001 | Numeric Inv: 202611150009 | Part: PRT-9988776655",
	}, "\n")

	redacted := ai.RedactLogisticsPII(raw)

	mustMask := []string{
		"27AAACA1234A1Z5",
		"AAACA1234A",
		"AB12345678",
		"ops@forwarder.com",
		"billing@supplier.de",
		"9876543210",
		"9811223344",
		"22334455",
		"22334456",
		"7946 0958",
		"00112233445566",
		"998877665544",
	}
	for _, secret := range mustMask {
		if strings.Contains(redacted, secret) {
			t.Fatalf("expected %q to be redacted in %q", secret, redacted)
		}
	}

	mustPreserve := []string{
		"Account Manager: John Doe",
		"17612345678",
		"MAEU6391827364",
		"MSCU1234567",
		"INV-202611150001",
		"202611150009",
		"PRT-9988776655",
	}
	for _, ref := range mustPreserve {
		if !strings.Contains(redacted, ref) {
			t.Fatalf("expected shipping reference %q to be preserved, got %q", ref, redacted)
		}
	}
}

func TestExtractLogisticsEmail_ForwardedSender(t *testing.T) {
	rt := setupAIEnv(t)

	var mu sync.Mutex
	var capturedSystemPrompt string
	var capturedUserPrompt string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(rawBody, &req)

		mu.Lock()
		if len(req.Messages) >= 2 {
			_ = json.Unmarshal(req.Messages[0].Content, &capturedSystemPrompt)
			if err := json.Unmarshal(req.Messages[1].Content, &capturedUserPrompt); err != nil {
				capturedUserPrompt = string(req.Messages[1].Content)
			}
		}
		mu.Unlock()

		payload := `{
			"docCategory": "PRE_ALERT",
			"supplierName": "Bosch GmbH",
			"goodsCategory": "Electronics",
			"incoterm": "CIF",
			"shipmentMode": "SEA",
			"shipmentType": "FCL",
			"status": "In Transit",
			"invoiceNumber": "INV-2026-88",
			"invoiceDate": "2026-11-18",
			"currency": "EUR",
			"totalValue": 12500.00,
			"blAwbNumber": "MAEU123456789",
			"blAwbDate": "2026-11-19",
			"vesselName": "MSC ANNA",
			"forwarderName": "Kuehne+Nagel",
			"chaName": "Apex Customs",
			"etd": "2026-11-19",
			"eta": "2026-12-10",
			"grossWeightKg": 1850.5,
			"containers": [
				{"containerNumber": "mscu1234567", "containerSizeType": "40hc"}
			],
			"lines": [],
			"notes": "Forwarded pre-alert",
			"confidence": "HIGH"
		}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": req.Model,
			"choices": []map[string]any{
				{"message": map[string]any{"content": payload}},
			},
		})
	}))
	defer srv.Close()

	rt.AI.BaseURL = srv.URL
	if _, err := rt.AI.SaveAPIKey("sk-or-v1-testkey123456abcdef"); err != nil {
		t.Fatalf("SaveAPIKey failed: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		DailyCallLimit:      25,
		RedactSensitiveData: true,
	}); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	res, err := rt.AI.ExtractLogisticsEmail(context.Background(), models.AIExtractedLogisticsInput{
		Subject:       "Fwd: Pre-Alert INV-2026-88 / BL MAEU123456789",
		FromHeader:    "Ops Team <importer@mycompany.com>",
		ForwardedFrom: "Kuehne+Nagel Desk <kn-desk@forwarder.com>",
		ReceivedAt:    "2026-11-20T09:15:00Z",
		BodyText:      "Please process.\n---------- Forwarded message ---------\nFrom: Kuehne+Nagel Desk <kn-desk@forwarder.com>\nSupplier: Bosch GmbH\nVessel: MSC ANNA\nBL: MAEU123456789",
		Attachments: []models.AIExtractedLogisticsAttachment{
			{
				Filename:      "prealert.pdf",
				MimeType:      "application/pdf",
				ExtractedText: "Container MSCU1234567 40HC Gross Weight 1850.5 KG",
			},
		},
	})
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail failed: %v", err)
	}

	if res.DocCategory != "PRE_ALERT" || res.SupplierName != "Bosch GmbH" || res.ForwarderName != "Kuehne+Nagel" {
		t.Fatalf("unexpected extracted header: %+v", res)
	}
	if res.BLAWBNumber != "MAEU123456789" || res.VesselName != "MSC ANNA" {
		t.Fatalf("unexpected BL/vessel: %+v", res)
	}
	if len(res.Containers) != 1 || res.Containers[0].ContainerNumber != "MSCU1234567" || res.Containers[0].ContainerSizeType != "40HC" {
		t.Fatalf("unexpected normalized containers: %+v", res.Containers)
	}
	if strings.Contains(capturedUserPrompt, "importer@mycompany.com") || strings.Contains(capturedUserPrompt, "kn-desk@forwarder.com") {
		t.Fatalf("expected emails redacted in prompt, got %q", capturedUserPrompt)
	}
	if !strings.Contains(capturedUserPrompt, "Kuehne+Nagel Desk") || !strings.Contains(capturedUserPrompt, "prealert.pdf") {
		t.Fatalf("expected forwarded sender name and attachment text in prompt, got %q", capturedUserPrompt)
	}
	if !strings.Contains(strings.ToLower(capturedSystemPrompt), "forward") || !strings.Contains(strings.ToLower(capturedSystemPrompt), "hsn") {
		t.Fatalf("expected system prompt to instruct on forwarded emails and omitting HSN codes, got %q", capturedSystemPrompt)
	}
}

func TestExtractLogisticsEmail_PreservesShippingRefsWithRedaction(t *testing.T) {
	rt := setupAIEnv(t)

	// Structural compliance check: AIExtractedLogisticsLine MUST NOT have an HSNCode/HsnCode field.
	lineType := reflect.TypeOf(models.AIExtractedLogisticsLine{})
	for i := 0; i < lineType.NumField(); i++ {
		name := strings.ToLower(lineType.Field(i).Name)
		if strings.Contains(name, "hsn") {
			t.Fatalf("AIExtractedLogisticsLine must not contain HSN field, found %q", lineType.Field(i).Name)
		}
	}

	var mu sync.Mutex
	var capturedUserPrompt string
	callCount := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(rawBody, &req)

		mu.Lock()
		callCount++
		if len(req.Messages) >= 2 {
			var asStr string
			if json.Unmarshal(req.Messages[1].Content, &asStr) == nil {
				capturedUserPrompt = asStr
			} else {
				capturedUserPrompt = string(req.Messages[1].Content)
			}
		}
		mu.Unlock()

		// Deliberately include extra "hsnCode" in raw JSON to verify Go ignores it structurally.
		payload := "```json\n" + `{
			"docCategory": "MIXED",
			"supplierName": "Shenzhen Components Ltd",
			"incoterm": "CIF",
			"shipmentMode": "AIR",
			"shipmentType": "AIR",
			"invoiceNumber": "202611150001",
			"invoiceDate": "2026-11-15",
			"currency": "USD",
			"totalValue": 4800.00,
			"blAwbNumber": "17612345678",
			"blAwbDate": "2026-11-16",
			"containers": [
				{"containerNumber": "MSCU1234567", "containerSizeType": "40HC"}
			],
			"lines": [
				{
					"partNumber": "PRT-9988776655",
					"description": "Industrial Relay Module",
					"hsnCode": "85364900",
					"unit": "PCS",
					"quantity": 120,
					"unitPrice": 40.00
				}
			],
			"notes": "Mixed AWB + Invoice",
			"confidence": "HIGH"
		}` + "\n```"

		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": req.Model,
			"choices": []map[string]any{
				{"message": map[string]any{"content": payload}},
			},
		})
	}))
	defer srv.Close()

	rt.AI.BaseURL = srv.URL
	if _, err := rt.AI.SaveAPIKey("sk-or-v1-testkey123456abcdef"); err != nil {
		t.Fatalf("SaveAPIKey failed: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		DailyCallLimit:      25,
		RedactSensitiveData: true,
	}); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	samplePng := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	input := models.AIExtractedLogisticsInput{
		Subject:    "AWB 17612345678 & Invoice 202611150001",
		FromHeader: "Logistics <dispatch@shenzhencomp.cn>",
		ReceivedAt: "2026-11-16T12:00:00Z",
		BodyText:   "GSTIN 27AAACA1234A1Z5 PAN AAACA1234A IEC: AB12345678 Phone: +91 9876543210 Account No: 00112233445566.\nAWB: 17612345678\nContainer: MSCU1234567",
		Attachments: []models.AIExtractedLogisticsAttachment{
			{
				Filename:      "invoice_202611150001.pdf",
				MimeType:      "application/pdf",
				ExtractedText: "Invoice No: 202611150001 | Part: PRT-9988776655 | Qty 120 @ 40.00 USD | HSN 85364900",
			},
		},
		ImageDataURLs: []string{samplePng},
	}

	res, err := rt.AI.ExtractLogisticsEmail(context.Background(), input)
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail failed: %v", err)
	}

	// Verify PII masked while shipping references & image_url preserved in outgoing OpenRouter payload.
	for _, secret := range []string{"27AAACA1234A1Z5", "AAACA1234A", "AB12345678", "dispatch@shenzhencomp.cn", "9876543210", "00112233445566"} {
		if strings.Contains(capturedUserPrompt, secret) {
			t.Fatalf("expected PII %q redacted from OpenRouter prompt, got %q", secret, capturedUserPrompt)
		}
	}
	for _, ref := range []string{"17612345678", "MSCU1234567", "202611150001", "PRT-9988776655", "image_url"} {
		if !strings.Contains(capturedUserPrompt, ref) {
			t.Fatalf("expected %q preserved in OpenRouter prompt, got %q", ref, capturedUserPrompt)
		}
	}

	// Verify parsed fields.
	if res.DocCategory != "MIXED" || res.BLAWBNumber != "17612345678" || res.InvoiceNumber != "202611150001" {
		t.Fatalf("unexpected parsed result: %+v", res)
	}
	if len(res.Containers) != 1 || res.Containers[0].ContainerNumber != "MSCU1234567" {
		t.Fatalf("unexpected containers: %+v", res.Containers)
	}
	if len(res.Lines) != 1 || res.Lines[0].PartNumber != "PRT-9988776655" || res.Lines[0].Quantity != 120 || res.Lines[0].UnitPrice != 40 {
		t.Fatalf("unexpected lines: %+v", res.Lines)
	}

	// Verify serialized result never carries hsnCode.
	rawResJSON, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal result failed: %v", err)
	}
	if strings.Contains(strings.ToLower(string(rawResJSON)), "hsn") || strings.Contains(string(rawResJSON), "85364900") {
		t.Fatalf("expected no HSN code in serialized result, got %s", string(rawResJSON))
	}

	// Verify second call uses cache without hitting OpenRouter again.
	callsBefore := callCount
	cachedRes, err := rt.AI.ExtractLogisticsEmail(context.Background(), input)
	if err != nil {
		t.Fatalf("cached ExtractLogisticsEmail failed: %v", err)
	}
	if !cachedRes.Cached || callCount != callsBefore {
		t.Fatalf("expected cached hit without HTTP call, cached=%v callsBefore=%d callCount=%d", cachedRes.Cached, callsBefore, callCount)
	}
}

func TestExtractLogisticsEmail_PrioritizesInvoiceAttachmentAndParsesCommaNumbers(t *testing.T) {
	rt := setupAIEnv(t)

	var capturedUserPrompt string
	var capturedSystemPrompt string
	callNum := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(bodyBytes, &req)
		if msgs, ok := req["messages"].([]any); ok {
			if len(msgs) > 0 {
				if sysMsg, ok := msgs[0].(map[string]any); ok {
					capturedSystemPrompt, _ = sysMsg["content"].(string)
				}
			}
			if len(msgs) > 1 {
				if userMsg, ok := msgs[1].(map[string]any); ok {
					capturedUserPrompt, _ = userMsg["content"].(string)
				}
			}
		}

		callNum++
		totalVal := `"47,117.38"`
		if callNum > 1 {
			totalVal = `0`
		}
		respJSON := fmt.Sprintf(`{
			"docCategory": "MIXED",
			"supplierName": "INZI CONTROLS CO.,LTD.",
			"incoterm": "CIF",
			"shipmentMode": "SEA",
			"shipmentType": "LCL",
			"invoiceNumber": "ICKK-CHEN261203",
			"invoiceDate": "2026-12-03",
			"currency": "USD",
			"totalValue": %s,
			"blAwbNumber": "LOGIBIN2612001",
			"lines": [
				{
					"partNumber": "56275361",
					"description": "WTCA(Kappa 1.0 JD,2pin;25630-04650)",
					"unit": "PCS",
					"quantity": "2,592",
					"unitPrice": "18.178"
				}
			],
			"confidence": "HIGH"
		}`, totalVal)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "qwen/qwen-2.5-72b-instruct:free",
			"choices": []map[string]any{
				{"message": map[string]any{"content": respJSON}},
			},
		})
	}))
	defer server.Close()

	rt.AI.BaseURL = server.URL
	if _, err := rt.AI.SaveAPIKey("sk-or-v1-test-key-9999"); err != nil {
		t.Fatalf("SaveAPIKey: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:             true,
		PrimaryModel:        "openrouter/free",
		FallbackModels:      []string{"qwen/qwen-2.5-72b-instruct:free"},
		DailyCallLimit:      50,
		RedactSensitiveData: true,
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	longBody := strings.Repeat("Pre-alert email thread filler line.\n", 260) // ~9,360 bytes
	longBL := "HBL: LOGIBIN2612001 Description: WTCA(KAPPA 1.0 JD,2PIN) 25630-04650\n" + strings.Repeat("BL terms and clauses.\n", 320)
	longPL := "Packing list details.\n" + strings.Repeat("Carton item 25630-04650.\n", 200)
	invoiceText := "COMMERCIAL INVOICE ICKK-CHEN261203\nDescription of goods: WTCA(Kappa 1.0 JD,2pin;25630-04650) | HSCODE: 8481.80-1030 | Part No.: 56275361 | Quantity: 2,592 | Unit: PCS | Unit-price USD: 18.178 | Amount USD: 47,117.38\nTOTAL 2,592.00 PCS 47,117.38"

	input := models.AIExtractedLogisticsInput{
		Subject:       "Fwd: || SEA IMPORT || SHIPR- INZI CONTROLS CO.,LTD || HBL : LOGIBIN2612001",
		FromHeader:    "user@company.com",
		ForwardedFrom: "ops@forwarder.com",
		ReceivedAt:    "2026-12-03T13:52:15Z",
		BodyText:      longBody,
		Attachments: []models.AIExtractedLogisticsAttachment{
			{Filename: "HBL_LOGIBIN2612001.pdf", MimeType: "application/pdf", ExtractedText: longBL},
			{Filename: "Packing_List.pdf", MimeType: "application/pdf", ExtractedText: longPL},
			{Filename: "Commercial_Invoice_ICKK-CHEN261203.pdf", MimeType: "application/pdf", ExtractedText: invoiceText},
		},
	}

	res, err := rt.AI.ExtractLogisticsEmail(context.Background(), input)
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail failed: %v", err)
	}

	for _, mustContain := range []string{"Commercial_Invoice_ICKK-CHEN261203.pdf", "56275361", "47,117.38", "18.178"} {
		if !strings.Contains(capturedUserPrompt, mustContain) {
			t.Fatalf("expected %q in outgoing OpenRouter user prompt (len=%d)", mustContain, len(capturedUserPrompt))
		}
	}
	if !strings.Contains(strings.ToLower(capturedSystemPrompt), "part no") {
		t.Fatalf("expected explicit Part No column guidance in system prompt, got %q", capturedSystemPrompt)
	}
	if res.TotalValue != 47117.38 {
		t.Fatalf("expected TotalValue=47117.38, got %v", res.TotalValue)
	}
	if len(res.Lines) != 1 || res.Lines[0].PartNumber != "56275361" || res.Lines[0].Quantity != 2592 || res.Lines[0].UnitPrice != 18.178 || res.Lines[0].Unit != "PCS" {
		t.Fatalf("unexpected extracted lines: %+v", res.Lines)
	}

	// Verify computed TotalValue fallback when LLM returns totalValue=0 with valid line qty*unitPrice.
	inputFallback := input
	inputFallback.Subject = "Fwd: Second Invoice Test"
	res2, err := rt.AI.ExtractLogisticsEmail(context.Background(), inputFallback)
	if err != nil {
		t.Fatalf("second ExtractLogisticsEmail failed: %v", err)
	}
	if math.Abs(res2.TotalValue-47117.38) > 0.01 {
		t.Fatalf("expected computed TotalValue fallback ~47117.38, got %v", res2.TotalValue)
	}
}

func TestMultiProviderSupport_OpenAIGoogleDeepSeekAnthropic(t *testing.T) {
	rt := setupAIEnv(t)

	// One test server routing each provider's native endpoint & auth header cleanly.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/openai/models":
			if r.Header.Get("Authorization") != "Bearer sk-openai-testkey123456" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "gpt-4o-mini"}, {"id": "gpt-4o"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/openai/chat/completions":
			if r.Header.Get("Authorization") != "Bearer sk-openai-testkey123456" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "gpt-4o-mini",
				"choices": []map[string]any{
					{"message": map[string]any{"content": "OK"}},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/google/models":
			if r.Header.Get("x-goog-api-key") != "AIza-gemini-testkey123456" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{
					{
						"name":                       "models/gemini-2.5-flash",
						"displayName":                "Gemini 2.5 Flash",
						"inputTokenLimit":            1048576,
						"supportedGenerationMethods": []string{"generateContent"},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/google/models/gemini-2.5-flash:generateContent":
			if r.Header.Get("x-goog-api-key") != "AIza-gemini-testkey123456" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			rawBody, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(rawBody), "inlineData") {
				t.Fatalf("expected inlineData image block in Gemini request, got %s", string(rawBody))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"modelVersion": "gemini-2.5-flash",
				"candidates": []map[string]any{
					{"content": map[string]any{"parts": []map[string]any{{"text": `{"docCategory":"COMMERCIAL_INVOICE","supplierName":"Gemini Export","invoiceNumber":"GEM-1","currency":"USD","totalValue":500,"lines":[{"partNumber":"PN-G1","description":"Sensor","unit":"PCS","quantity":10,"unitPrice":50}]}`}}}},
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/deepseek/chat/completions":
			if r.Header.Get("Authorization") != "Bearer sk-deepseek-testkey12345" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			rawBody, _ := io.ReadAll(r.Body)
			if strings.Contains(string(rawBody), "image_url") {
				t.Fatalf("expected DeepSeek request to omit unsupported image_url blocks, got %s", string(rawBody))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "deepseek-chat",
				"choices": []map[string]any{
					{"message": map[string]any{"content": "OK"}},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/anthropic/models":
			if r.Header.Get("x-api-key") != "sk-ant-testkey12345678" || r.Header.Get("anthropic-version") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "claude-sonnet-4-20250514", "display_name": "Claude Sonnet 4"}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/anthropic/messages":
			if r.Header.Get("x-api-key") != "sk-ant-testkey12345678" || r.Header.Get("anthropic-version") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model":   "claude-sonnet-4-20250514",
				"content": []map[string]any{{"type": "text", "text": "OK"}},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt.AI.ProviderBaseURLs = map[string]string{
		ai.ProviderOpenAI:    srv.URL + "/openai",
		ai.ProviderGoogle:    srv.URL + "/google",
		ai.ProviderDeepSeek:  srv.URL + "/deepseek",
		ai.ProviderAnthropic: srv.URL + "/anthropic",
	}

	// Save independent keys per provider and verify ConfiguredProviders reports all of them.
	if _, err := rt.AI.SaveProviderAPIKey("openai", "sk-openai-testkey123456"); err != nil {
		t.Fatalf("SaveProviderAPIKey openai: %v", err)
	}
	if _, err := rt.AI.SaveProviderAPIKey("google", "AIza-gemini-testkey123456"); err != nil {
		t.Fatalf("SaveProviderAPIKey google: %v", err)
	}
	if _, err := rt.AI.SaveProviderAPIKey("deepseek", "sk-deepseek-testkey12345"); err != nil {
		t.Fatalf("SaveProviderAPIKey deepseek: %v", err)
	}
	st, err := rt.AI.SaveProviderAPIKey("anthropic", "sk-ant-testkey12345678")
	if err != nil {
		t.Fatalf("SaveProviderAPIKey anthropic: %v", err)
	}
	for _, p := range []string{"openai", "google", "deepseek", "anthropic"} {
		if st.ConfiguredProviders[p] == "" {
			t.Fatalf("expected configured provider hint for %s, got %+v", p, st.ConfiguredProviders)
		}
	}

	// 1. Test OpenAI ChatGPT
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled: true, Provider: "openai", PrimaryModel: "gpt-4o-mini",
	}); err != nil {
		t.Fatalf("SaveSettings openai: %v", err)
	}
	openAIModels, err := rt.AI.ListProviderModels("openai")
	if err != nil || len(openAIModels) != 2 {
		t.Fatalf("ListProviderModels openai: %v / %+v", err, openAIModels)
	}
	if res, err := rt.AI.TestConnection(); err != nil || !res.Success || res.ModelUsed != "gpt-4o-mini" {
		t.Fatalf("TestConnection openai: %v / %+v", err, res)
	}

	// 2. Test Google Gemini (including multimodal PNG data URL -> inlineData)
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled: true, Provider: "google", PrimaryModel: "gemini-2.5-flash",
	}); err != nil {
		t.Fatalf("SaveSettings google: %v", err)
	}
	gemModels, err := rt.AI.ListProviderModels("google")
	if err != nil || len(gemModels) != 1 || gemModels[0].ID != "gemini-2.5-flash" {
		t.Fatalf("ListProviderModels google: %v / %+v", err, gemModels)
	}
	gemRes, err := rt.AI.ExtractLogisticsEmail(context.Background(), models.AIExtractedLogisticsInput{
		Subject:       "Gemini Invoice",
		ImageDataURLs: []string{"data:image/png;base64,iVBORw0KGgo="},
	})
	if err != nil || gemRes.InvoiceNumber != "GEM-1" || gemRes.ModelUsed != "gemini-2.5-flash" {
		t.Fatalf("ExtractLogisticsEmail google: %v / %+v", err, gemRes)
	}

	// 3. Test DeepSeek
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled: true, Provider: "deepseek", PrimaryModel: "deepseek-chat",
	}); err != nil {
		t.Fatalf("SaveSettings deepseek: %v", err)
	}
	if res, err := rt.AI.TestConnection(); err != nil || !res.Success || res.ModelUsed != "deepseek-chat" {
		t.Fatalf("TestConnection deepseek: %v / %+v", err, res)
	}

	// 4. Test Anthropic Claude
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled: true, Provider: "anthropic", PrimaryModel: "claude-sonnet-4-20250514",
	}); err != nil {
		t.Fatalf("SaveSettings anthropic: %v", err)
	}
	claudeModels, err := rt.AI.ListProviderModels("anthropic")
	if err != nil || len(claudeModels) != 1 || claudeModels[0].ID != "claude-sonnet-4-20250514" {
		t.Fatalf("ListProviderModels anthropic: %v / %+v", err, claudeModels)
	}
	if res, err := rt.AI.TestConnection(); err != nil || !res.Success || res.ModelUsed != "claude-sonnet-4-20250514" {
		t.Fatalf("TestConnection anthropic: %v / %+v", err, res)
	}

	// 5. Deleting DeepSeek key leaves other provider keys intact.
	afterDel, err := rt.AI.DeleteProviderAPIKey("deepseek")
	if err != nil {
		t.Fatalf("DeleteProviderAPIKey deepseek: %v", err)
	}
	if afterDel.ConfiguredProviders["deepseek"] != "" || afterDel.ConfiguredProviders["anthropic"] == "" {
		t.Fatalf("expected deepseek removed and anthropic preserved, got %+v", afterDel.ConfiguredProviders)
	}
}

func TestExtractLogisticsEmail_ProviderOverrideAndIsolation(t *testing.T) {
	rt := setupAIEnv(t)

	var openRouterHits, googleFlashHits, googleProHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/openrouter/chat/completions":
			openRouterHits++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "openrouter/free",
				"choices": []map[string]any{
					{"message": map[string]any{"content": `{"docCategory":"COMMERCIAL_INVOICE","supplierName":"OpenRouter Export","invoiceNumber":"OR-100","currency":"USD","totalValue":100}`}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/google/models/gemini-2.5-flash:generateContent":
			googleFlashHits++
			if r.Header.Get("x-goog-api-key") != "AIza-gemini-override123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"modelVersion": "gemini-2.5-flash",
				"candidates": []map[string]any{
					{"content": map[string]any{"parts": []map[string]any{{"text": `{"docCategory":"COMMERCIAL_INVOICE","supplierName":"Gemini Override","invoiceNumber":"GEM-200","currency":"USD","totalValue":200}`}}}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/google/models/gemini-2.5-pro:generateContent":
			googleProHits++
			if r.Header.Get("x-goog-api-key") != "AIza-gemini-override123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"modelVersion": "gemini-2.5-pro",
				"candidates": []map[string]any{
					{"content": map[string]any{"parts": []map[string]any{{"text": `{"docCategory":"COMMERCIAL_INVOICE","supplierName":"Gemini Pro","invoiceNumber":"GEM-300","currency":"USD","totalValue":300}`}}}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rt.AI.ProviderBaseURLs = map[string]string{
		ai.ProviderOpenRouter: srv.URL + "/openrouter",
		ai.ProviderGoogle:     srv.URL + "/google",
	}

	if _, err := rt.AI.SaveProviderAPIKey("openrouter", "sk-or-override-test123"); err != nil {
		t.Fatalf("SaveProviderAPIKey openrouter: %v", err)
	}
	if _, err := rt.AI.SaveProviderAPIKey("google", "AIza-gemini-override123"); err != nil {
		t.Fatalf("SaveProviderAPIKey google: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:      true,
		Provider:     "openrouter",
		PrimaryModel: "openrouter/free",
	}); err != nil {
		t.Fatalf("SaveSettings openrouter: %v", err)
	}

	baseInput := models.AIExtractedLogisticsInput{
		Subject:  "Invoice Override Check",
		BodyText: "Attached commercial invoice",
	}
	orRes, err := rt.AI.ExtractLogisticsEmail(context.Background(), baseInput)
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail global openrouter: %v", err)
	}
	if orRes.InvoiceNumber != "OR-100" || orRes.ModelUsed != "openrouter/free" {
		t.Fatalf("unexpected openrouter result: %+v", orRes)
	}

	overrideInput := baseInput
	overrideInput.ProviderOverride = "google"
	gemRes, err := rt.AI.ExtractLogisticsEmail(context.Background(), overrideInput)
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail override google: %v", err)
	}
	if gemRes.InvoiceNumber != "GEM-200" || gemRes.ModelUsed != "gemini-2.5-flash" || gemRes.Cached {
		t.Fatalf("expected fresh google extraction isolated from openrouter cache, got %+v", gemRes)
	}

	proInput := overrideInput
	proInput.ModelOverride = "gemini-2.5-pro"
	proRes, err := rt.AI.ExtractLogisticsEmail(context.Background(), proInput)
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail override google pro: %v", err)
	}
	if proRes.InvoiceNumber != "GEM-300" || proRes.ModelUsed != "gemini-2.5-pro" || proRes.Cached {
		t.Fatalf("expected gemini-2.5-pro extraction, got %+v", proRes)
	}
	if openRouterHits != 1 || googleFlashHits != 1 || googleProHits != 1 {
		t.Fatalf("expected 1 hit each, got or=%d flash=%d pro=%d", openRouterHits, googleFlashHits, googleProHits)
	}

	missingKeyInput := baseInput
	missingKeyInput.ProviderOverride = "anthropic"
	if _, err := rt.AI.ExtractLogisticsEmail(context.Background(), missingKeyInput); err == nil || !strings.Contains(err.Error(), "Anthropic Claude") {
		t.Fatalf("expected missing Anthropic API key error, got %v", err)
	}
}

func TestGenerateExecutiveBriefingRepairsRawNewlines(t *testing.T) {
	rt := setupAIEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// Intentionally embed literal unescaped newlines and a trailing comma inside the LLM content string.
		llmText := "```json\n{\n  \"title\": \"Executive Daily Digest\",\n  \"summary\": \"27 BOEs pending.\n220 expense bills queued.\",\n  \"bullets\": [\n    \"Expenses pending Tally: 220\nTotal: 2.04 Cr\",\n    \"BOE done, no delivery: 19\",\n  ],\n  \"focusAction\": \"Push pending BOE vouchers first.\"\n}\n```"
		resp := map[string]any{
			"model": "test-model",
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": llmText}},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	rt.AI.ProviderBaseURLs = map[string]string{ai.ProviderOpenRouter: srv.URL}
	if _, err := rt.AI.SaveProviderAPIKey("openrouter", "sk-or-brief-test123"); err != nil {
		t.Fatalf("SaveProviderAPIKey: %v", err)
	}
	if _, err := rt.AI.SaveSettings(models.SaveAISettingsInput{
		Enabled:      true,
		Provider:     "openrouter",
		PrimaryModel: "openrouter/free",
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	brief, err := rt.AI.GenerateExecutiveBriefing(`{"kpis":{"totalShipments":40}}`)
	if err != nil {
		t.Fatalf("expected GenerateExecutiveBriefing to succeed despite raw newlines, got %v", err)
	}
	if brief.Title != "Executive Daily Digest" {
		t.Fatalf("unexpected title: %+v", brief)
	}
	if !strings.Contains(brief.Summary, "27 BOEs pending.") || !strings.Contains(brief.Summary, "220 expense bills queued.") {
		t.Fatalf("unexpected summary: %q", brief.Summary)
	}
	if len(brief.Bullets) != 2 {
		t.Fatalf("expected 2 bullets, got %+v", brief.Bullets)
	}
}
