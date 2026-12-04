package ai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
)

func TestExtractLogisticsEmail_ReconcilesBrokenAIWithStructuredExcel(t *testing.T) {
	rt := setupAIEnv(t)

	// Simulate an LLM returning the exact broken Excel symptoms:
	// wrong currency (KRW), totalValue 0, missing partNumber, qty 0, unitPrice 0, unit "", and truncated line count.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		payload := `{
			"docCategory": "MIXED",
			"supplierName": "INZI CONTROLS CO.,LTD",
			"goodsCategory": "Components",
			"incoterm": "CIF",
			"shipmentMode": "SEA",
			"shipmentType": "LCL",
			"status": "in-transit",
			"invoiceNumber": "ICK-ICI260915_SEA",
			"invoiceDate": "2026-09-25",
			"currency": "KRW",
			"totalValue": 0,
			"blAwbNumber": "LOGIBIN2609004",
			"blAwbDate": "2026-09-25",
			"vesselName": "HMM PRESTIGE / 0120W",
			"forwarderName": "CU GLOBAL LOGISTICS PRIVATE LIM",
			"chaName": "CU GLOBAL LOGISTICS PRIVATE LIM",
			"etd": "2026-09-25",
			"eta": "2026-10-08",
			"grossWeightKg": 1675,
			"containers": [],
			"lines": [
				{
					"partNumber": "",
					"description": "ACTUATOR ASSY(CCV; KAPPA EU7)",
					"unit": "",
					"quantity": 0,
					"unitPrice": 0
				}
			],
			"notes": "",
			"confidence": "LOW"
		}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "openrouter/free",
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

	structuredExcelText := `[Workbook Summary (Extracted)]
Supplier: INZI CONTROLS CO., LTD.
Invoice No: ICK-ICI260915_SEA
Invoice Date: 2026-09-15
Currency: USD
Total Value: 73662.46
Incoterm: CIF
Mode: Sea
Type: LCL
Vessel: HMM PRESTIGE / 0120W
ETD: 2026-09-19
ETA: 2026-10-06
Gross Weight (kg): 1675

[Sheet: Invoice - COMMERCIAL INVOICE]
| No. | Part No. | Alt Part No. | Description | Unit | Qty | Unit Price (USD) | Amount (USD) |
|---|---|---|---|---|---|---|---|
| 1 | 56132711 | 561327 | ACTUATOR ASSY(CCV; KAPPA EU7) | PCS | 3240 | 15.21 | 49280.4 |
| 2 | 56277372 | 562773 | BALL VALVE ASS'Y_EU7 | PCS | 3600 | 2.48 | 8928 |
| 3 | 54588773 | 562773 | ELC 809 | KG | 18.14 | 116.2106 | 2108.0603 |
Totals: SUB TOTAL | 89240 | PCS | 73662.46`

	res, err := rt.AI.ExtractLogisticsEmail(context.Background(), models.AIExtractedLogisticsInput{
		Subject: "Fwd: Pre-alert LOGIBIN2609004 / ICK-ICI260915_SEA",
		Attachments: []models.AIExtractedLogisticsAttachment{
			{
				Filename:      "CI_PL_ICK-ICI260915_SEA.xlsx",
				MimeType:      "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
				ExtractedText: structuredExcelText,
			},
		},
	})
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail failed: %v", err)
	}

	if res.Currency != "USD" {
		t.Fatalf("expected Currency repaired to USD, got %q", res.Currency)
	}
	if res.TotalValue != 73662.46 {
		t.Fatalf("expected TotalValue repaired to 73662.46, got %v", res.TotalValue)
	}
	if len(res.Lines) != 3 {
		t.Fatalf("expected all 3 lines reconciled, got %d: %+v", len(res.Lines), res.Lines)
	}
	if res.Lines[0].PartNumber != "56132711" || res.Lines[0].Unit != "PCS" || res.Lines[0].Quantity != 3240 || res.Lines[0].UnitPrice != 15.21 {
		t.Fatalf("unexpected line 0: %+v", res.Lines[0])
	}
	if res.Lines[1].PartNumber != "56277372" || res.Lines[1].Quantity != 3600 || res.Lines[1].UnitPrice != 2.48 {
		t.Fatalf("unexpected line 1: %+v", res.Lines[1])
	}
	if res.Lines[2].PartNumber != "54588773" || res.Lines[2].Unit != "KG" || res.Lines[2].Quantity != 18.14 || res.Lines[2].UnitPrice != 116.2106 {
		t.Fatalf("unexpected line 2: %+v", res.Lines[2])
	}
}

func TestExtractCommercialInvoice_ReconcilesRawCSVAndSpreadsheet(t *testing.T) {
	rt := setupAIEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		// LLM returns 0 lines and 0 total; deterministic parser should fill them in
		payload := `{
			"supplierName": "Acme Corp",
			"invoiceNumber": "INV-EXCEL-1",
			"invoiceDate": "2026-10-01",
			"currency": "",
			"incoterm": "FOB",
			"totalValue": 0,
			"blAwbNumber": "",
			"lines": [],
			"notes": ""
		}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "openrouter/free",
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

	csvText := "Part No,Description,Unit,Qty,Unit Price,Amount\nPN-A1,Relay Module,PCS,100,12.50,1250.00\nPN-B2,Sensor Unit,NOS,20,40.00,800.00\nTotal,,,,,2050.00"
	res, err := rt.AI.ExtractCommercialInvoice(csvText, nil)
	if err != nil {
		t.Fatalf("ExtractCommercialInvoice failed: %v", err)
	}

	if res.TotalValue != 2050 {
		t.Fatalf("expected TotalValue 2050, got %v", res.TotalValue)
	}
	if len(res.Lines) != 2 {
		t.Fatalf("expected 2 lines from CSV reconciliation, got %d", len(res.Lines))
	}
	if res.Lines[0].PartNumber != "PN-A1" || res.Lines[0].Quantity != 100 || res.Lines[0].UnitPrice != 12.5 {
		t.Fatalf("unexpected line 0: %+v", res.Lines[0])
	}
	if res.FormattedPasteText == "" {
		t.Fatalf("expected FormattedPasteText populated after reconciliation")
	}
}

func TestExtractLogisticsEmail_CustomInstructionsInPromptCacheAndReconciliation(t *testing.T) {
	rt := setupAIEnv(t)

	var seenBodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		seenBodies = append(seenBodies, string(raw))
		callIdx := len(seenBodies)

		currency := "KRW"
		partNo := "PN-AI-1"
		if callIdx >= 2 {
			currency = "EUR"
			partNo = "PN-CUST-2"
		}
		payload, _ := json.Marshal(map[string]any{
			"docCategory":   "COMMERCIAL_INVOICE",
			"supplierName":  "INZI CONTROLS CO., LTD.",
			"goodsCategory": "Components",
			"incoterm":      "CIF",
			"shipmentMode":  "SEA",
			"shipmentType":  "LCL",
			"status":        "in-transit",
			"invoiceNumber": "INV-INSTR-99",
			"invoiceDate":   "2026-09-15",
			"currency":      currency,
			"totalValue":    2500,
			"lines": []map[string]any{
				{
					"partNumber":  partNo,
					"description": "Valve Assy",
					"unit":        "PCS",
					"quantity":    10,
					"unitPrice":   250,
				},
			},
			"confidence": "HIGH",
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "openrouter/free",
			"choices": []map[string]any{
				{"message": map[string]any{"content": string(payload)}},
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

	structuredExcelText := `[Workbook Summary (Extracted)]
Currency: USD
Total Value: 2500

[Sheet: Invoice]
| No. | Part No. | Description | Unit | Qty | Unit Price (USD) | Amount (USD) |
|---|---|---|---|---|---|---|
| 1 | 56132711 | Valve Assy | PCS | 10 | 250 | 2500 |`

	baseIn := models.AIExtractedLogisticsInput{
		Subject: "Invoice INV-INSTR-99",
		Attachments: []models.AIExtractedLogisticsAttachment{
			{
				Filename:      "invoice.xlsx",
				MimeType:      "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
				ExtractedText: structuredExcelText,
			},
		},
	}

	// First call without custom instructions populates cache and reconciles Currency->USD, PartNumber->56132711.
	firstRes, err := rt.AI.ExtractLogisticsEmail(context.Background(), baseIn)
	if err != nil {
		t.Fatalf("first ExtractLogisticsEmail failed: %v", err)
	}
	if firstRes.Currency != "USD" || len(firstRes.Lines) != 1 || firstRes.Lines[0].PartNumber != "56132711" {
		t.Fatalf("expected uninstructed call to reconcile to USD/56132711, got %+v", firstRes)
	}

	// Second call WITH custom instructions must bust the cache, include instructions in prompt,
	// and preserve explicit instructed AI values (EUR and PN-CUST-2) instead of overwriting them with USD/56132711.
	instrIn := baseIn
	instrIn.CustomInstructions = "Currency is EUR, not USD, and use part number PN-CUST-2"
	secondRes, err := rt.AI.ExtractLogisticsEmail(context.Background(), instrIn)
	if err != nil {
		t.Fatalf("second ExtractLogisticsEmail failed: %v", err)
	}
	if len(seenBodies) != 2 {
		t.Fatalf("expected custom instructions to bypass cache (2 HTTP requests), got %d", len(seenBodies))
	}
	if !strings.Contains(seenBodies[1], "Operator Custom Instructions (FOLLOW STRICTLY):") ||
		!strings.Contains(seenBodies[1], "Currency is EUR, not USD, and use part number PN-CUST-2") {
		t.Fatalf("expected custom instructions in second prompt body, got: %s", seenBodies[1])
	}
	if secondRes.Currency != "EUR" || len(secondRes.Lines) != 1 || secondRes.Lines[0].PartNumber != "PN-CUST-2" {
		t.Fatalf("expected custom-instructed AI values preserved (EUR / PN-CUST-2), got currency=%q lines=%+v", secondRes.Currency, secondRes.Lines)
	}
}

func TestExtractLogisticsEmail_SkipsGTotalsAndNumericIndexClobber(t *testing.T) {
	rt := setupAIEnv(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		payload := `{
			"docCategory": "COMMERCIAL_INVOICE",
			"supplierName": "DONG YANG CO",
			"invoiceNumber": "EXP-2026-009",
			"invoiceDate": "2026-10-01",
			"currency": "USD",
			"totalValue": 11729.32,
			"lines": [
				{"partNumber": "TF375-65000", "description": "CCS HOUSING_PREMIUM", "unit": "EA", "quantity": 3000, "unitPrice": 3.383},
				{"partNumber": "TF375-65100", "description": "CCS HOUSING_BASIC", "unit": "EA", "quantity": 600, "unitPrice": 2.632},
				{"partNumber": "", "description": "G.TOTAL", "unit": "NOS", "quantity": 3600, "unitPrice": 3.258145}
			],
			"confidence": "HIGH"
		}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "openrouter/free",
			"choices": []map[string]any{
				{"message": map[string]any{"content": payload}},
			},
		})
	}))
	defer srv.Close()

	rt.AI.BaseURL = srv.URL
	_, _ = rt.AI.SaveAPIKey("sk-or-v1-testkey123456abcdef")
	_, _ = rt.AI.SaveSettings(models.SaveAISettingsInput{Enabled: true, PrimaryModel: "openrouter/free"})

	markdown := `[Workbook Summary (Extracted)]
Invoice No: EXP-2026-009
Currency: USD
Total Value: 11729.32

[Sheet: INVOICE]
| No. | Part No. | Description | Unit | Qty | Unit Price (USD) | Amount (USD) |
|---|---|---|---|---|---|---|
| 1 | TF375-65000 | 1 | EA | 3000 | 3.383 | 10150.38 |
| 2 | TF375-65100 | 2 | EA | 600 | 2.632 | 1578.95 |
| 3 |  | G.TOTAL | EA | 3600 | 3.258145 | 11729.32 |
| 4 |  | ///////// |  | 0 | 0 | 0 |`

	res, err := rt.AI.ExtractLogisticsEmail(context.Background(), models.AIExtractedLogisticsInput{
		Subject: "Invoice EXP-2026-009",
		Attachments: []models.AIExtractedLogisticsAttachment{
			{Filename: "inv.xlsx", MimeType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", ExtractedText: markdown},
		},
	})
	if err != nil {
		t.Fatalf("ExtractLogisticsEmail: %v", err)
	}
	if len(res.Lines) != 2 {
		t.Fatalf("expected G.TOTAL and divider skipped leaving 2 lines, got %d: %+v", len(res.Lines), res.Lines)
	}
	if res.Lines[0].Description != "CCS HOUSING_PREMIUM" || res.Lines[1].Description != "CCS HOUSING_BASIC" {
		t.Fatalf("expected descriptive AI names preserved instead of '1'/'2', got %+v", res.Lines)
	}
}
