package ai_copilot

import "github.com/janayuv/import-manager-next/backend/services/ai"

// ToolDefinitions returns the 12 strictly read-only ERP tools exposed to "Ask Import Manager".
func ToolDefinitions() []ai.ToolDefinition {
	return []ai.ToolDefinition{
		{
			Name:        "get_dashboard_overview",
			Description: "Get company-wide ERP KPIs, monthly trends, active/overdue shipment counts, total duty, and expenses for a financial year (e.g. '2026-27' or 'all').",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"financialYear": map[string]any{"type": "string", "description": "Indian FY like '2026-27', '2025-26', or 'all'."},
				},
			},
		},
		{
			Name:        "search_shipments",
			Description: "Search import shipments by invoice number, supplier name, status, shipment mode, or BL/AWB number. Returns up to 25 matching shipments.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":  map[string]any{"type": "string", "description": "Free-text match on invoice number, supplier, BL/AWB, or vessel."},
					"status": map[string]any{"type": "string", "description": "Optional shipment status filter (e.g. 'In Transit', 'Delivered', 'Cleared')."},
					"mode":   map[string]any{"type": "string", "description": "Optional mode filter (e.g. 'Sea', 'Air')."},
					"limit":  map[string]any{"type": "integer", "description": "Max rows (1-25, default 15)."},
				},
			},
		},
		{
			Name:        "get_shipment_full_dossier",
			Description: "Fetch a full read-only dossier for one shipment (matched by shipment ID or invoice number): header, invoice line items, BOE details & duty, linked expenses, and Tally push status.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"shipmentIdOrInvoice": map[string]any{"type": "string", "description": "Exact shipment ID or invoice number."},
				},
				"required": []string{"shipmentIdOrInvoice"},
			},
		},
		{
			Name:        "analyze_part_landed_cost",
			Description: "Analyze true Landed Cost per qty (excluding IGST: Material Value INR + BCD + SWS + BOE Interest + Proportional Basic Expenses) from report_view.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"partNo":    map[string]any{"type": "string", "description": "Optional part number substring."},
					"supplier":  map[string]any{"type": "string", "description": "Optional supplier name substring."},
					"startDate": map[string]any{"type": "string", "description": "Optional YYYY-MM-DD start invoice date."},
					"endDate":   map[string]any{"type": "string", "description": "Optional YYYY-MM-DD end invoice date."},
				},
			},
		},
		{
			Name:        "forecast_duty_and_cashflow",
			Description: "Forecast upcoming customs duty & import cashflow for active non-delivered shipments and pending PO milestones within a horizon (default 30 days).",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"days": map[string]any{"type": "integer", "description": "Lookahead horizon in days (7-180, default 30)."},
				},
			},
		},
		{
			Name:        "query_expenses_and_cha_perf",
			Description: "Summarize import expenses by expense type, service provider/CHA, or month, including GST and TDS totals.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"viewMode":  map[string]any{"type": "string", "description": "'summary-by-type', 'summary-by-provider', 'summary-by-month', or 'summary-by-shipment'."},
					"startDate": map[string]any{"type": "string", "description": "Optional YYYY-MM-DD start date."},
					"endDate":   map[string]any{"type": "string", "description": "Optional YYYY-MM-DD end date."},
				},
			},
		},
		{
			Name:        "query_rodtep_scrips",
			Description: "Inspect RoDTEP scrip balances, available unencumbered balance, port code (INMAA1/INMAA4), status, and expiring scrips.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"portCode":         map[string]any{"type": "string", "description": "Optional port filter: 'INMAA1' or 'INMAA4'."},
					"status":           map[string]any{"type": "string", "description": "Optional status: 'ACTIVE', 'EXHAUSTED', 'EXPIRED', 'SUSPENDED'."},
					"expiringInDays":   map[string]any{"type": "integer", "description": "Optional: highlight scrips expiring within N days."},
				},
			},
		},
		{
			Name:        "query_cepa_compliance",
			Description: "Get live CEPA/FTA preferential duty savings (BCD + cascading SWS), missing Certificate of Origin alerts, and unclaimed FTA opportunities.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"startDate": map[string]any{"type": "string", "description": "Optional YYYY-MM-DD start date."},
					"endDate":   map[string]any{"type": "string", "description": "Optional YYYY-MM-DD end date."},
				},
			},
		},
		{
			Name:        "query_supplier_price_trends",
			Description: "Compare historical supplier unit prices and shipment totals over time for a part number or supplier.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"partNo":   map[string]any{"type": "string", "description": "Optional part number filter."},
					"supplier": map[string]any{"type": "string", "description": "Optional supplier name filter."},
				},
			},
		},
		{
			Name:        "query_po_and_advances",
			Description: "Inspect Purchase Orders, pending payment milestones, processed payments, and unadjusted supplier advances.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"supplier": map[string]any{"type": "string", "description": "Optional supplier name filter."},
					"status":   map[string]any{"type": "string", "description": "Optional PO status filter (e.g. 'CONFIRMED', 'PARTIALLY_PAID')."},
				},
			},
		},
		{
			Name:        "query_tally_sync_status",
			Description: "Check Tally Prime push status for shipments and expenses, plus recent Pre-Push Check 6 AI Firewall risk findings.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"status": map[string]any{"type": "string", "description": "Optional log status filter (e.g. 'PUSHED', 'FAILED', 'INCIDENT', 'UNKNOWN')."},
				},
			},
		},
		{
			Name:        "simulate_landed_cost_whatif",
			Description: "Deterministic customs math simulator: compute assessable value, BCD, SWS, IGST, and landed cost ex-IGST for hypothetical FX rate, freight/insurance, or duty rates.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"fobForeign":      map[string]any{"type": "number", "description": "Total FOB/material value in foreign currency."},
					"exchangeRate":    map[string]any{"type": "number", "description": "FX rate to INR (e.g. 86.50)."},
					"freightINR":      map[string]any{"type": "number", "description": "Freight in INR (default 0)."},
					"insuranceINR":    map[string]any{"type": "number", "description": "Insurance in INR (default 0)."},
					"bcdPct":          map[string]any{"type": "number", "description": "BCD rate percent (e.g. 7.5)."},
					"swsPct":          map[string]any{"type": "number", "description": "SWS rate percent of BCD (default 10)."},
					"igstPct":         map[string]any{"type": "number", "description": "IGST rate percent (default 18)."},
					"basicExpenseINR": map[string]any{"type": "number", "description": "Optional extra clearing/local basic expenses in INR."},
					"quantity":        map[string]any{"type": "number", "description": "Optional quantity to compute landed cost per unit."},
					"compareFXDelta":  map[string]any{"type": "number", "description": "Optional FX shock delta in INR (e.g. +2.0) to show side-by-side comparison."},
				},
				"required": []string{"fobForeign", "exchangeRate", "bcdPct"},
			},
		},
	}
}
