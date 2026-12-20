package ai_copilot

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/pkg/finance/money"
)

const (
	maxToolRows      = 25
	maxToolJSONBytes = 16 * 1024
)

type toolResult struct {
	PayloadJSON string
	Summary     string
	Blocks      []models.CopilotUIBlock
}

func (s *Service) executeTool(name, argsJSON string) (toolResult, error) {
	var args map[string]any
	if strings.TrimSpace(argsJSON) != "" {
		if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
			return toolResult{}, fmt.Errorf("invalid tool arguments JSON: %w", err)
		}
	}
	if args == nil {
		args = map[string]any{}
	}

	var res toolResult
	var err error
	switch strings.TrimSpace(name) {
	case "get_dashboard_overview":
		res, err = s.toolGetDashboardOverview(args)
	case "search_shipments":
		res, err = s.toolSearchShipments(args)
	case "get_shipment_full_dossier":
		res, err = s.toolGetShipmentFullDossier(args)
	case "analyze_part_landed_cost":
		res, err = s.toolAnalyzePartLandedCost(args)
	case "forecast_duty_and_cashflow":
		res, err = s.toolForecastDutyAndCashflow(args)
	case "query_expenses_and_cha_perf":
		res, err = s.toolQueryExpensesAndCHAPerf(args)
	case "query_rodtep_scrips":
		res, err = s.toolQueryRoDTEPScrips(args)
	case "query_cepa_compliance":
		res, err = s.toolQueryCEPACompliance(args)
	case "query_supplier_price_trends":
		res, err = s.toolQuerySupplierPriceTrends(args)
	case "query_po_and_advances":
		res, err = s.toolQueryPOAndAdvances(args)
	case "query_tally_sync_status":
		res, err = s.toolQueryTallySyncStatus(args)
	case "simulate_landed_cost_whatif":
		res, err = s.toolSimulateLandedCostWhatIf(args)
	default:
		return toolResult{}, fmt.Errorf("unknown read-only tool %q", name)
	}
	if err != nil {
		return toolResult{}, err
	}
	if len(res.PayloadJSON) > maxToolJSONBytes {
		res.PayloadJSON = res.PayloadJSON[:maxToolJSONBytes] + "...[truncated]"
	}
	return res, nil
}

func strArg(args map[string]any, key string) string {
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func intArg(args map[string]any, key string, def, minVal, maxVal int) int {
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	var out int
	switch t := v.(type) {
	case float64:
		out = int(t)
	case int:
		out = t
	case json.Number:
		i64, _ := t.Int64()
		out = int(i64)
	default:
		return def
	}
	if out < minVal {
		return minVal
	}
	if out > maxVal {
		return maxVal
	}
	return out
}

func floatArg(args map[string]any, key string, def float64) float64 {
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	switch t := v.(type) {
	case float64:
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return def
		}
		return t
	case int:
		return float64(t)
	default:
		return def
	}
}

func fmtINR(v float64) string {
	return fmt.Sprintf("₹%.2f", v)
}

func marshalCompact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (s *Service) toolGetDashboardOverview(args map[string]any) (toolResult, error) {
	fy := strArg(args, "financialYear")
	if fy == "" {
		fy = "all"
	}
	if s.dashboardSvc != nil {
		ov, err := s.dashboardSvc.GetOverview(models.DashboardFilter{FinancialYear: fy})
		if err != nil {
			return toolResult{}, err
		}
		blocks := []models.CopilotUIBlock{
			{
				Kind:  "kpi_strip",
				Title: fmt.Sprintf("ERP Overview (%s)", ov.FinancialYear),
				KPIs: []models.CopilotKPIItem{
					{Label: "Total Shipments", Value: fmt.Sprintf("%d", ov.KPIs.TotalShipments), Hint: fmt.Sprintf("%d pending", ov.KPIs.PendingShipments)},
					{Label: "Overdue ETA", Value: fmt.Sprintf("%d", ov.KPIs.OverdueETACount)},
					{Label: "Total Customs Duty", Value: fmtINR(ov.KPIs.TotalCustomsDutyINR)},
					{Label: "Basic Expenses", Value: fmtINR(ov.KPIs.TotalBasicExpensesINR)},
				},
			},
			{
				Kind: "entity_links",
				Links: []models.CopilotEntityLink{
					{Label: "Open Dashboard", Route: "/dashboard", Kind: "page"},
					{Label: "View Shipments", Route: "/shipments", Kind: "page"},
				},
			},
		}
		if len(ov.MonthlyTrends) > 0 {
			pts := make([]models.CopilotChartDatum, 0, len(ov.MonthlyTrends))
			for _, m := range ov.MonthlyTrends {
				if len(pts) >= 12 {
					break
				}
				pts = append(pts, models.CopilotChartDatum{
					Label: m.Period,
					Values: map[string]float64{
						"duty":     money.RoundINR(m.CustomsDutyINR),
						"expenses": money.RoundINR(m.BasicExpensesINR),
					},
				})
			}
			blocks = append(blocks, models.CopilotUIBlock{
				Kind:  "chart",
				Title: "Monthly Duty & Expenses (INR)",
				Chart: &models.CopilotChartBlock{
					ChartType: "bar",
					Series: []models.CopilotChartSeries{
						{Key: "duty", Label: "Customs Duty (₹)", Color: "#2563eb"},
						{Key: "expenses", Label: "Expenses (₹)", Color: "#f59e0b"},
					},
					Points: pts,
				},
			})
		}
		payload := map[string]any{
			"financialYear": ov.FinancialYear,
			"kpis":          ov.KPIs,
			"monthlyTrends": ov.MonthlyTrends,
		}
		return toolResult{
			PayloadJSON: marshalCompact(payload),
			Summary:     fmt.Sprintf("Loaded ERP overview (%s): %d shipments", ov.FinancialYear, ov.KPIs.TotalShipments),
			Blocks:      blocks,
		}, nil
	}

	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	var totalShips, activeShips int
	_ = db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN LOWER(COALESCE(status,'')) NOT IN ('delivered','cancelled') THEN 1 ELSE 0 END),0) FROM shipments WHERE deleted_at IS NULL`).Scan(&totalShips, &activeShips)
	var totalDuty float64
	_ = db.QueryRow(`SELECT COALESCE(SUM(COALESCE(duty_paid, duty_amount, 0)), 0) FROM boe_details WHERE deleted_at IS NULL`).Scan(&totalDuty)
	var totalExpPaise int64
	_ = db.QueryRow(`SELECT COALESCE(SUM(COALESCE(NULLIF(total_amount_paise,0), CAST(ROUND(COALESCE(total_amount,0)*100) AS INTEGER), 0)), 0) FROM expense_invoices WHERE deleted_at IS NULL`).Scan(&totalExpPaise)
	totalExp := float64(totalExpPaise) / 100.0
	payload := map[string]any{
		"financialYear":   fy,
		"totalShipments":  totalShips,
		"activeShipments": activeShips,
		"totalDutyINR":    money.RoundINR(totalDuty),
		"totalExpensesINR": money.RoundINR(totalExp),
	}
	blocks := []models.CopilotUIBlock{{
		Kind:  "kpi_strip",
		Title: "ERP Overview",
		KPIs: []models.CopilotKPIItem{
			{Label: "Total Shipments", Value: fmt.Sprintf("%d", totalShips)},
			{Label: "Active Shipments", Value: fmt.Sprintf("%d", activeShips)},
			{Label: "Total Duty", Value: fmtINR(totalDuty)},
			{Label: "Total Expenses", Value: fmtINR(totalExp)},
		},
	}}
	return toolResult{
		PayloadJSON: marshalCompact(payload),
		Summary:     fmt.Sprintf("Loaded ERP overview: %d shipments (%d active)", totalShips, activeShips),
		Blocks:      blocks,
	}, nil
}

func (s *Service) toolSearchShipments(args map[string]any) (toolResult, error) {
	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	query := strArg(args, "query")
	status := strArg(args, "status")
	mode := strArg(args, "mode")
	limit := intArg(args, "limit", 15, 1, maxToolRows)

	sqlQ := `SELECT s.id, COALESCE(s.invoice_number,''), COALESCE(s.invoice_date,''),
	                COALESCE(sup.supplier_name,''), COALESCE(s.shipment_mode,''),
	                COALESCE(s.status,''), COALESCE(s.invoice_currency,''), COALESCE(s.invoice_value,0),
	                COALESCE(s.eta,''), COALESCE(s.bl_awb_number,'')
	         FROM shipments s
	         LEFT JOIN suppliers sup ON sup.id = s.supplier_id
	         WHERE s.deleted_at IS NULL`
	var qArgs []any
	if query != "" {
		like := "%" + query + "%"
		sqlQ += ` AND (s.invoice_number LIKE ? OR sup.supplier_name LIKE ? OR COALESCE(s.bl_awb_number,'') LIKE ? OR COALESCE(s.vessel_name,'') LIKE ?)`
		qArgs = append(qArgs, like, like, like, like)
	}
	if status != "" {
		sqlQ += ` AND LOWER(COALESCE(s.status,'')) LIKE ?`
		qArgs = append(qArgs, "%"+strings.ToLower(status)+"%")
	}
	if mode != "" {
		sqlQ += ` AND LOWER(COALESCE(s.shipment_mode,'')) LIKE ?`
		qArgs = append(qArgs, "%"+strings.ToLower(mode)+"%")
	}
	sqlQ += ` ORDER BY s.invoice_date DESC, s.id DESC LIMIT ?`
	qArgs = append(qArgs, limit)

	rows, err := db.Query(sqlQ, qArgs...)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()

	type shipRow struct {
		ID       string  `json:"id"`
		Invoice  string  `json:"invoiceNo"`
		Date     string  `json:"invoiceDate"`
		Supplier string  `json:"supplier"`
		Mode     string  `json:"mode"`
		Status   string  `json:"status"`
		Currency string  `json:"currency"`
		Value    float64 `json:"value"`
		ETA      string  `json:"eta"`
		BLAWB    string  `json:"blAwb"`
	}
	items := make([]shipRow, 0)
	tRows := make([][]string, 0)
	links := make([]models.CopilotEntityLink, 0)
	for rows.Next() {
		var r shipRow
		if err := rows.Scan(&r.ID, &r.Invoice, &r.Date, &r.Supplier, &r.Mode, &r.Status, &r.Currency, &r.Value, &r.ETA, &r.BLAWB); err != nil {
			return toolResult{}, err
		}
		items = append(items, r)
		tRows = append(tRows, []string{r.Invoice, r.Supplier, r.Mode, r.Status, fmt.Sprintf("%s %.2f", r.Currency, r.Value), r.ETA})
		if len(links) < 5 {
			links = append(links, models.CopilotEntityLink{Label: r.Invoice, Route: "/shipments", Kind: "shipment"})
		}
	}
	if err := rows.Err(); err != nil {
		return toolResult{}, err
	}
	blocks := make([]models.CopilotUIBlock, 0, 2)
	if len(tRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: fmt.Sprintf("Shipments (%d)", len(tRows)),
			Table: &models.CopilotTableBlock{
				Columns: []string{"Invoice", "Supplier", "Mode", "Status", "Value", "ETA"},
				Rows:    tRows,
			},
		})
	}
	if len(links) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{Kind: "entity_links", Links: links})
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{"count": len(items), "shipments": items}),
		Summary:     fmt.Sprintf("Found %d shipment(s)", len(items)),
		Blocks:      blocks,
	}, nil
}

func (s *Service) toolGetShipmentFullDossier(args map[string]any) (toolResult, error) {
	key := strArg(args, "shipmentIdOrInvoice")
	if key == "" {
		return toolResult{}, errors.New("shipmentIdOrInvoice is required")
	}
	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	var shipID, invNo, invDate, supName, mode, status, curr, blAwb, eta, dod, incoterm string
	var invVal float64
	err = db.QueryRow(
		`SELECT s.id, COALESCE(s.invoice_number,''), COALESCE(s.invoice_date,''),
		        COALESCE(sup.supplier_name,''), COALESCE(s.shipment_mode,''), COALESCE(s.status,''),
		        COALESCE(s.invoice_currency,''), COALESCE(s.invoice_value,0),
		        COALESCE(s.bl_awb_number,''), COALESCE(s.eta,''), COALESCE(s.date_of_delivery,''),
		        COALESCE(s.incoterm,'')
		 FROM shipments s
		 LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		 WHERE s.deleted_at IS NULL AND (s.id = ? OR LOWER(s.invoice_number) = LOWER(?))
		 LIMIT 1`,
		key, key,
	).Scan(&shipID, &invNo, &invDate, &supName, &mode, &status, &curr, &invVal, &blAwb, &eta, &dod, &incoterm)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return toolResult{
				PayloadJSON: marshalCompact(map[string]any{"found": false, "query": key}),
				Summary:     fmt.Sprintf("No shipment found for %q", key),
			}, nil
		}
		return toolResult{}, err
	}

	var beNo, beDate, beLoc string
	var beDuty, beAV float64
	_ = db.QueryRow(
		`SELECT COALESCE(bd.be_number,''), COALESCE(bd.be_date,''), COALESCE(bd.location,''),
		        COALESCE(bd.total_assessment_value,0), COALESCE(bd.duty_paid, bd.duty_amount, 0)
		 FROM boe_calculations bc
		 LEFT JOIN boe_details bd ON bd.id = bc.boe_id
		 WHERE bc.shipment_id = ? AND bc.deleted_at IS NULL
		 ORDER BY bc.created_at DESC, bc.id DESC LIMIT 1`,
		shipID,
	).Scan(&beNo, &beDate, &beLoc, &beAV, &beDuty)

	var expCount int
	var expBasicPaise, expTotPaise int64
	_ = db.QueryRow(
		`SELECT COUNT(*),
		        COALESCE(SUM(COALESCE(NULLIF(e.amount_paise,0), CAST(ROUND(COALESCE(e.amount,0)*100) AS INTEGER), 0)), 0),
		        COALESCE(SUM(COALESCE(NULLIF(e.total_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount,0)*100) AS INTEGER), 0)), 0)
		 FROM expense_invoices ei
		 JOIN expenses e ON e.expense_invoice_id = ei.id AND e.deleted_at IS NULL
		 WHERE ei.shipment_id = ? AND ei.deleted_at IS NULL`,
		shipID,
	).Scan(&expCount, &expBasicPaise, &expTotPaise)

	var lineRows [][]string
	var lines []map[string]any
	rLines, lErr := db.Query(
		`SELECT COALESCE(i.part_number,''), COALESCE(i.item_description,''), COALESCE(ili.quantity,0), COALESCE(ili.unit_price,0)
		 FROM invoices inv
		 JOIN invoice_line_items ili ON ili.invoice_id = inv.id AND ili.deleted_at IS NULL
		 JOIN items i ON i.id = ili.item_id
		 WHERE inv.shipment_id = ? AND inv.deleted_at IS NULL
		 LIMIT 25`,
		shipID,
	)
	if lErr == nil {
		defer rLines.Close()
		for rLines.Next() {
			var pn, desc string
			var qty, up float64
			if rLines.Scan(&pn, &desc, &qty, &up) == nil {
				lines = append(lines, map[string]any{"partNo": pn, "description": desc, "qty": qty, "unitPrice": up})
				lineRows = append(lineRows, []string{pn, desc, fmt.Sprintf("%.2f", qty), fmt.Sprintf("%.4f", up)})
			}
		}
	}

	var tallyStatuses []map[string]any
	tRows, tErr := db.Query(
		`SELECT entry_kind, status, tally_voucher_number, pushed_at
		 FROM tally_voucher_logs
		 WHERE shipment_id = ? ORDER BY pushed_at DESC LIMIT 6`,
		shipID,
	)
	if tErr == nil {
		defer tRows.Close()
		for tRows.Next() {
			var ek, st, vno, pat string
			if tRows.Scan(&ek, &st, &vno, &pat) == nil {
				tallyStatuses = append(tallyStatuses, map[string]any{"entryKind": ek, "status": st, "voucherNo": vno, "pushedAt": pat})
			}
		}
	}

	expBasic := float64(expBasicPaise) / 100.0
	expTot := float64(expTotPaise) / 100.0
	payload := map[string]any{
		"found":         true,
		"shipmentId":    shipID,
		"invoiceNo":     invNo,
		"invoiceDate":   invDate,
		"supplier":      supName,
		"mode":          mode,
		"incoterm":      incoterm,
		"status":        status,
		"currency":      curr,
		"invoiceValue":  invVal,
		"blAwb":         blAwb,
		"eta":           eta,
		"deliveryDate":  dod,
		"boe":           map[string]any{"beNumber": beNo, "beDate": beDate, "port": beLoc, "assessableValue": beAV, "dutyINR": beDuty},
		"expenses":      map[string]any{"lineCount": expCount, "basicINR": money.RoundINR(expBasic), "totalWithGSTINR": money.RoundINR(expTot)},
		"lineItems":     lines,
		"tallyStatuses": tallyStatuses,
	}
	blocks := []models.CopilotUIBlock{
		{
			Kind:  "kpi_strip",
			Title: fmt.Sprintf("Dossier: %s", invNo),
			KPIs: []models.CopilotKPIItem{
				{Label: "Supplier", Value: supName, Hint: status},
				{Label: "Invoice Value", Value: fmt.Sprintf("%s %.2f", curr, invVal), Hint: incoterm},
				{Label: "BOE Duty", Value: fmtINR(beDuty), Hint: beNo},
				{Label: "Expenses (Basic)", Value: fmtINR(expBasic), Hint: fmt.Sprintf("%d line(s)", expCount)},
			},
		},
	}
	if len(lineRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: "Invoice Line Items",
			Table: &models.CopilotTableBlock{
				Columns: []string{"Part No", "Description", "Qty", "Unit Price"},
				Rows:    lineRows,
			},
		})
	}
	blocks = append(blocks, models.CopilotUIBlock{
		Kind: "entity_links",
		Links: []models.CopilotEntityLink{
			{Label: "Open Shipments", Route: "/shipments", Kind: "shipment"},
			{Label: "Open Tally Sync", Route: "/tally", Kind: "page"},
		},
	})
	return toolResult{
		PayloadJSON: marshalCompact(payload),
		Summary:     fmt.Sprintf("Loaded full dossier for %s (%s)", invNo, status),
		Blocks:      blocks,
	}, nil
}

func (s *Service) toolAnalyzePartLandedCost(args map[string]any) (toolResult, error) {
	partNo := strArg(args, "partNo")
	supplier := strArg(args, "supplier")
	startDate := strArg(args, "startDate")
	endDate := strArg(args, "endDate")

	if s.reportsSvc != nil {
		rep, err := s.reportsSvc.GetLandedCostReport(models.LandedCostFilter{
			PartNo:    partNo,
			StartDate: startDate,
			EndDate:   endDate,
			Search:    supplier,
		})
		if err != nil {
			return toolResult{}, err
		}
		limit := len(rep.Rows)
		if limit > maxToolRows {
			limit = maxToolRows
		}
		trimmed := rep.Rows[:limit]
		tRows := make([][]string, 0, len(trimmed))
		for _, r := range trimmed {
			tRows = append(tRows, []string{r.InvoiceNo, r.PartNo, r.Supplier, fmt.Sprintf("%.2f", r.Qty), fmtINR(r.BCDAmount + r.SWSAmount), fmtINR(r.ExpensesTotal), fmtINR(r.LDCPerQty)})
		}
		blocks := []models.CopilotUIBlock{
			{
				Kind:  "kpi_strip",
				Title: "Landed Cost Summary (Ex-IGST)",
				KPIs: []models.CopilotKPIItem{
					{Label: "Rows", Value: fmt.Sprintf("%d", rep.Summary.TotalRows)},
					{Label: "Material Value", Value: fmtINR(rep.Summary.TotalMaterialValue)},
					{Label: "Basic Duties", Value: fmtINR(rep.Summary.TotalBasicDuties)},
					{Label: "Total LDC (Ex-IGST)", Value: fmtINR(rep.Summary.TotalLandedCostExIGST)},
				},
			},
		}
		if len(tRows) > 0 {
			blocks = append(blocks, models.CopilotUIBlock{
				Kind:  "table",
				Title: fmt.Sprintf("Part Landed Cost (showing %d of %d)", len(trimmed), len(rep.Rows)),
				Table: &models.CopilotTableBlock{
					Columns: []string{"Invoice", "Part No", "Supplier", "Qty", "BCD+SWS", "Expenses", "LDC/Qty"},
					Rows:    tRows,
				},
			})
		}
		return toolResult{
			PayloadJSON: marshalCompact(map[string]any{"summary": rep.Summary, "rows": trimmed, "totalRowCount": len(rep.Rows)}),
			Summary:     fmt.Sprintf("Analyzed %d landed cost row(s) from report_view", rep.Summary.TotalRows),
			Blocks:      blocks,
		}, nil
	}

	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	q := `SELECT COALESCE(supplier,''), COALESCE(invoice_no,''), COALESCE(part_no,''), COALESCE(qty,0),
	             COALESCE(material_value,0), COALESCE(bcd_amount,0), COALESCE(sws_amount,0),
	             COALESCE(expenses_total,0), COALESCE(ldc_per_qty,0)
	      FROM report_view WHERE 1=1`
	var qArgs []any
	if partNo != "" {
		q += ` AND part_no LIKE ?`
		qArgs = append(qArgs, "%"+partNo+"%")
	}
	if supplier != "" {
		q += ` AND supplier LIKE ?`
		qArgs = append(qArgs, "%"+supplier+"%")
	}
	if startDate != "" {
		q += ` AND invoice_date >= ?`
		qArgs = append(qArgs, startDate)
	}
	if endDate != "" {
		q += ` AND invoice_date <= ?`
		qArgs = append(qArgs, endDate)
	}
	q += ` ORDER BY invoice_date DESC LIMIT ?`
	qArgs = append(qArgs, maxToolRows)
	rows, err := db.Query(q, qArgs...)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()
	outRows := make([]map[string]any, 0)
	tRows := make([][]string, 0)
	for rows.Next() {
		var sup, inv, pn string
		var qty, mv, bcd, sws, exp, ldc float64
		if rows.Scan(&sup, &inv, &pn, &qty, &mv, &bcd, &sws, &exp, &ldc) == nil {
			outRows = append(outRows, map[string]any{"supplier": sup, "invoiceNo": inv, "partNo": pn, "qty": qty, "materialValue": mv, "bcd": bcd, "sws": sws, "expenses": exp, "ldcPerQty": ldc})
			tRows = append(tRows, []string{inv, pn, sup, fmt.Sprintf("%.2f", qty), fmtINR(bcd + sws), fmtINR(exp), fmtINR(ldc)})
		}
	}
	var blocks []models.CopilotUIBlock
	if len(tRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: "Part Landed Cost (report_view)",
			Table: &models.CopilotTableBlock{Columns: []string{"Invoice", "Part No", "Supplier", "Qty", "BCD+SWS", "Expenses", "LDC/Qty"}, Rows: tRows},
		})
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{"count": len(outRows), "rows": outRows}),
		Summary:     fmt.Sprintf("Loaded %d landed cost row(s)", len(outRows)),
		Blocks:      blocks,
	}, nil
}

func (s *Service) toolForecastDutyAndCashflow(args map[string]any) (toolResult, error) {
	days := intArg(args, "days", 30, 7, 180)
	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	today := s.nowFn().UTC().Format("2006-01-02")
	horizon := s.nowFn().UTC().AddDate(0, 0, days).Format("2006-01-02")

	rows, err := db.Query(
		`SELECT s.invoice_number, COALESCE(sup.supplier_name,''), COALESCE(s.eta,''),
		        COALESCE(s.status,''), COALESCE(bd.duty_amount,0), COALESCE(bd.duty_paid,0)
		 FROM shipments s
		 LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		 LEFT JOIN boe_calculations bc ON bc.shipment_id = s.id AND bc.deleted_at IS NULL
		 LEFT JOIN boe_details bd ON bd.id = bc.boe_id
		 WHERE s.deleted_at IS NULL
		   AND LOWER(COALESCE(s.status,'')) NOT IN ('delivered','cancelled')
		   AND (s.eta IS NULL OR s.eta = '' OR s.eta <= ?)
		 ORDER BY COALESCE(NULLIF(s.eta,''), '9999-12-31') ASC
		 LIMIT ?`,
		horizon, maxToolRows,
	)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()
	shipList := make([]map[string]any, 0)
	var unpaidDutyTotal float64
	tRows := make([][]string, 0)
	for rows.Next() {
		var inv, sup, eta, st string
		var dAmt, dPaid float64
		if rows.Scan(&inv, &sup, &eta, &st, &dAmt, &dPaid) == nil {
			rem := dAmt - dPaid
			if rem < 0 {
				rem = 0
			}
			unpaidDutyTotal += rem
			shipList = append(shipList, map[string]any{"invoiceNo": inv, "supplier": sup, "eta": eta, "status": st, "pendingDutyINR": money.RoundINR(rem)})
			tRows = append(tRows, []string{inv, sup, eta, st, fmtINR(rem)})
		}
	}

	var milestoneDueForeign float64
	var milestoneCount int
	_ = db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(MAX(0, m.amount - m.paid_amount)), 0)
		 FROM po_payment_milestones m
		 JOIN purchase_orders po ON po.id = m.po_id AND po.deleted_at IS NULL
		 WHERE m.status != 'PAID' AND po.status != 'CANCELLED'
		   AND (m.due_date IS NULL OR m.due_date = '' OR m.due_date <= ?)`,
		horizon,
	).Scan(&milestoneCount, &milestoneDueForeign)

	blocks := []models.CopilotUIBlock{
		{
			Kind:  "kpi_strip",
			Title: fmt.Sprintf("Cashflow Forecast (Next %d Days)", days),
			KPIs: []models.CopilotKPIItem{
				{Label: "Active Shipments", Value: fmt.Sprintf("%d", len(shipList))},
				{Label: "Pending BOE Duty", Value: fmtINR(unpaidDutyTotal)},
				{Label: "Due PO Milestones", Value: fmt.Sprintf("%d", milestoneCount), Hint: fmt.Sprintf("FC %.2f", milestoneDueForeign)},
			},
		},
	}
	if len(tRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: "Upcoming Shipments & Duty",
			Table: &models.CopilotTableBlock{Columns: []string{"Invoice", "Supplier", "ETA", "Status", "Pending Duty"}, Rows: tRows},
		})
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{
			"today": today, "horizonDate": horizon, "days": days,
			"pendingDutyINR": money.RoundINR(unpaidDutyTotal),
			"dueMilestonesCount": milestoneCount, "dueMilestonesForeignAmount": money.RoundINR(milestoneDueForeign),
			"shipments": shipList,
		}),
		Summary: fmt.Sprintf("Forecasted %d active shipment(s) & %d PO milestone(s) over %d days", len(shipList), milestoneCount, days),
		Blocks:  blocks,
	}, nil
}

func (s *Service) toolQueryExpensesAndCHAPerf(args map[string]any) (toolResult, error) {
	viewMode := strArg(args, "viewMode")
	if viewMode == "" {
		viewMode = "summary-by-provider"
	}
	startDate := strArg(args, "startDate")
	endDate := strArg(args, "endDate")

	if s.expenseRepSvc != nil {
		res, err := s.expenseRepSvc.GetExpenseReport(models.ExpenseReportFilter{
			ViewMode:  viewMode,
			StartDate: startDate,
			EndDate:   endDate,
		})
		if err != nil {
			return toolResult{}, err
		}
		limit := len(res.GroupedRows)
		if limit > maxToolRows {
			limit = maxToolRows
		}
		trimmed := res.GroupedRows[:limit]
		tRows := make([][]string, 0, len(trimmed))
		pts := make([]models.CopilotChartDatum, 0, len(trimmed))
		for _, r := range trimmed {
			amtINR := float64(r.AmountPaise) / 100.0
			gstINR := float64(r.CGSTPaise+r.SGSTPaise+r.IGSTPaise) / 100.0
			tdsINR := float64(r.TDSPaise) / 100.0
			totINR := float64(r.TotalPaise) / 100.0
			tRows = append(tRows, []string{r.GroupLabel, fmt.Sprintf("%d", r.LineCount), fmtINR(amtINR), fmtINR(gstINR), fmtINR(tdsINR), fmtINR(totINR)})
			if len(pts) < 10 {
				pts = append(pts, models.CopilotChartDatum{
					Label:  r.GroupLabel,
					Values: map[string]float64{"total": money.RoundINR(totINR)},
				})
			}
		}
		blocks := []models.CopilotUIBlock{
			{
				Kind:  "kpi_strip",
				Title: "Expense Totals",
				KPIs: []models.CopilotKPIItem{
					{Label: "Base Amount", Value: fmtINR(float64(res.TotalBasePaise) / 100.0)},
					{Label: "GST Total", Value: fmtINR(float64(res.TotalTaxPaise) / 100.0)},
					{Label: "TDS Deducted", Value: fmtINR(float64(res.TotalTDSPaise) / 100.0)},
					{Label: "Grand Total", Value: fmtINR(float64(res.TotalGrossPaise) / 100.0)},
				},
			},
		}
		if len(pts) > 0 {
			blocks = append(blocks, models.CopilotUIBlock{
				Kind:  "chart",
				Title: fmt.Sprintf("Expenses (%s)", viewMode),
				Chart: &models.CopilotChartBlock{
					ChartType: "bar",
					Series:    []models.CopilotChartSeries{{Key: "total", Label: "Total (₹)", Color: "#0ea5e9"}},
					Points:    pts,
				},
			})
		}
		if len(tRows) > 0 {
			blocks = append(blocks, models.CopilotUIBlock{
				Kind:  "table",
				Title: "Expense Breakdown",
				Table: &models.CopilotTableBlock{Columns: []string{"Group", "Lines", "Basic", "GST", "TDS", "Total"}, Rows: tRows},
			})
		}
		return toolResult{
			PayloadJSON: marshalCompact(map[string]any{
				"viewMode":        viewMode,
				"totalLines":      res.TotalLines,
				"totalBaseINR":    float64(res.TotalBasePaise) / 100.0,
				"totalTaxINR":     float64(res.TotalTaxPaise) / 100.0,
				"totalTdsINR":     float64(res.TotalTDSPaise) / 100.0,
				"totalGrossINR":   float64(res.TotalGrossPaise) / 100.0,
				"totalNetINR":     float64(res.TotalNetPaise) / 100.0,
				"groupedRows":     trimmed,
			}),
			Summary: fmt.Sprintf("Loaded %d expense group(s) (%s)", len(trimmed), viewMode),
			Blocks:  blocks,
		}, nil
	}

	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	rows, err := db.Query(
		`SELECT COALESCE(sp.name,'Unknown'), COUNT(*),
		        COALESCE(SUM(COALESCE(NULLIF(e.total_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount,0)*100) AS INTEGER), 0)), 0)
		 FROM expenses e
		 JOIN expense_invoices ei ON ei.id = e.expense_invoice_id AND ei.deleted_at IS NULL
		 LEFT JOIN service_providers sp ON sp.id = e.service_provider_id
		 WHERE e.deleted_at IS NULL
		 GROUP BY sp.name ORDER BY 3 DESC LIMIT ?`, maxToolRows,
	)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()
	var groups []map[string]any
	for rows.Next() {
		var name string
		var cnt int
		var totP int64
		if rows.Scan(&name, &cnt, &totP) == nil {
			groups = append(groups, map[string]any{"provider": name, "lines": cnt, "totalINR": money.RoundINR(float64(totP) / 100.0)})
		}
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{"groups": groups}),
		Summary:     fmt.Sprintf("Loaded %d provider expense group(s)", len(groups)),
	}, nil
}

func (s *Service) toolQueryRoDTEPScrips(args map[string]any) (toolResult, error) {
	port := strings.ToUpper(strArg(args, "portCode"))
	status := strings.ToUpper(strArg(args, "status"))
	expDays := intArg(args, "expiringInDays", 0, 0, 3650)

	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	q := `SELECT scrip_number, scrip_port_code, expiry_date, status,
	             confirmed_balance_paise, pending_allocated_paise
	      FROM rodtep_scrips WHERE deleted_at IS NULL`
	var qArgs []any
	if port != "" {
		q += ` AND scrip_port_code = ?`
		qArgs = append(qArgs, port)
	}
	if status != "" {
		q += ` AND status = ?`
		qArgs = append(qArgs, status)
	}
	if expDays > 0 {
		cutoff := s.nowFn().UTC().AddDate(0, 0, expDays).Format("2006-01-02")
		q += ` AND expiry_date <= ?`
		qArgs = append(qArgs, cutoff)
	}
	q += ` ORDER BY expiry_date ASC LIMIT ?`
	qArgs = append(qArgs, maxToolRows)

	rows, err := db.Query(q, qArgs...)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()

	var totalAvail, totalPending float64
	items := make([]map[string]any, 0)
	tRows := make([][]string, 0)
	for rows.Next() {
		var num, pc, exp, st string
		var confP, pendP int64
		if rows.Scan(&num, &pc, &exp, &st, &confP, &pendP) == nil {
			avail := float64(confP-pendP) / 100.0
			pend := float64(pendP) / 100.0
			totalAvail += avail
			totalPending += pend
			items = append(items, map[string]any{
				"scripNumber": num, "portCode": pc, "expiryDate": exp, "status": st,
				"confirmedBalanceINR": float64(confP) / 100.0,
				"pendingAllocatedINR": pend,
				"availableINR":        avail,
			})
			tRows = append(tRows, []string{num, pc, exp, st, fmtINR(avail), fmtINR(pend)})
		}
	}
	blocks := []models.CopilotUIBlock{
		{
			Kind:  "kpi_strip",
			Title: "RoDTEP Scrip Balances",
			KPIs: []models.CopilotKPIItem{
				{Label: "Matching Scrips", Value: fmt.Sprintf("%d", len(items))},
				{Label: "Available Balance", Value: fmtINR(totalAvail)},
				{Label: "Pending Allocated", Value: fmtINR(totalPending)},
			},
		},
	}
	if len(tRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: "RoDTEP Scrips",
			Table: &models.CopilotTableBlock{Columns: []string{"Scrip No", "Port", "Expiry", "Status", "Available", "Pending"}, Rows: tRows},
		})
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{"count": len(items), "totalAvailableINR": money.RoundINR(totalAvail), "totalPendingINR": money.RoundINR(totalPending), "scrips": items}),
		Summary:     fmt.Sprintf("Loaded %d RoDTEP scrip(s), available %s", len(items), fmtINR(totalAvail)),
		Blocks:      blocks,
	}, nil
}

func (s *Service) toolQueryCEPACompliance(args map[string]any) (toolResult, error) {
	if s.cepaSvc == nil {
		return toolResult{
			PayloadJSON: marshalCompact(map[string]any{"available": false}),
			Summary:     "CEPA service not wired",
		}, nil
	}
	rep, err := s.cepaSvc.GetCEPASavingsReport(models.CEPASavingsFilter{
		StartDate: strArg(args, "startDate"),
		EndDate:   strArg(args, "endDate"),
	})
	if err != nil {
		return toolResult{}, err
	}
	unclaimedCount := len(rep.MissedOpportunities)
	blocks := []models.CopilotUIBlock{
		{
			Kind:  "kpi_strip",
			Title: "CEPA / FTA Duty Savings",
			KPIs: []models.CopilotKPIItem{
				{Label: "Total Savings", Value: fmtINR(rep.KPIs.TotalSavings)},
				{Label: "BCD Saved", Value: fmtINR(rep.KPIs.BCDSavings)},
				{Label: "SWS Saved", Value: fmtINR(rep.KPIs.SWSSavings)},
				{Label: "Missing COO / Unclaimed", Value: fmt.Sprintf("%d / %d", rep.KPIs.COOMissingBOEs, unclaimedCount)},
			},
		},
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{
			"kpis":                rep.KPIs,
			"missingCOOCount":     rep.KPIs.COOMissingBOEs,
			"missedOpportunities": rep.MissedOpportunities,
		}),
		Summary: fmt.Sprintf("CEPA savings %s; %d missing COO, %d unclaimed FTA opportunity(s)", fmtINR(rep.KPIs.TotalSavings), rep.KPIs.COOMissingBOEs, unclaimedCount),
		Blocks:  blocks,
	}, nil
}

func (s *Service) toolQuerySupplierPriceTrends(args map[string]any) (toolResult, error) {
	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	partNo := strArg(args, "partNo")
	supplier := strArg(args, "supplier")
	q := `SELECT s.invoice_date, s.invoice_number, COALESCE(sup.supplier_name,''),
	             COALESCE(i.part_number,''), COALESCE(s.invoice_currency,''),
	             COALESCE(ili.quantity,0), COALESCE(ili.unit_price,0)
	      FROM invoice_line_items ili
	      JOIN invoices inv ON inv.id = ili.invoice_id AND inv.deleted_at IS NULL
	      JOIN shipments s ON s.id = inv.shipment_id AND s.deleted_at IS NULL
	      LEFT JOIN suppliers sup ON sup.id = s.supplier_id
	      JOIN items i ON i.id = ili.item_id
	      WHERE ili.deleted_at IS NULL`
	var qArgs []any
	if partNo != "" {
		q += ` AND i.part_number LIKE ?`
		qArgs = append(qArgs, "%"+partNo+"%")
	}
	if supplier != "" {
		q += ` AND sup.supplier_name LIKE ?`
		qArgs = append(qArgs, "%"+supplier+"%")
	}
	q += ` ORDER BY s.invoice_date DESC LIMIT ?`
	qArgs = append(qArgs, maxToolRows)
	rows, err := db.Query(q, qArgs...)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	tRows := make([][]string, 0)
	for rows.Next() {
		var dt, inv, sup, pn, cur string
		var qty, up float64
		if rows.Scan(&dt, &inv, &sup, &pn, &cur, &qty, &up) == nil {
			items = append(items, map[string]any{"date": dt, "invoiceNo": inv, "supplier": sup, "partNo": pn, "currency": cur, "qty": qty, "unitPrice": up})
			tRows = append(tRows, []string{dt, inv, sup, pn, fmt.Sprintf("%.2f", qty), fmt.Sprintf("%s %.4f", cur, up)})
		}
	}
	var blocks []models.CopilotUIBlock
	if len(tRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: "Supplier Price History",
			Table: &models.CopilotTableBlock{Columns: []string{"Date", "Invoice", "Supplier", "Part No", "Qty", "Unit Price"}, Rows: tRows},
		})
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{"count": len(items), "history": items}),
		Summary:     fmt.Sprintf("Loaded %d price history point(s)", len(items)),
		Blocks:      blocks,
	}, nil
}

func (s *Service) toolQueryPOAndAdvances(args map[string]any) (toolResult, error) {
	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	supplier := strArg(args, "supplier")
	status := strings.ToUpper(strArg(args, "status"))

	q := `SELECT po.po_number, po.po_date, COALESCE(sup.supplier_name,''), po.currency,
	             po.total_amount, po.status,
	             COALESCE((SELECT SUM(m.paid_amount) FROM po_payment_milestones m WHERE m.po_id = po.id), 0)
	      FROM purchase_orders po
	      LEFT JOIN suppliers sup ON sup.id = po.supplier_id
	      WHERE po.deleted_at IS NULL`
	var qArgs []any
	if supplier != "" {
		q += ` AND sup.supplier_name LIKE ?`
		qArgs = append(qArgs, "%"+supplier+"%")
	}
	if status != "" {
		q += ` AND po.status = ?`
		qArgs = append(qArgs, status)
	}
	q += ` ORDER BY po.po_date DESC LIMIT ?`
	qArgs = append(qArgs, maxToolRows)
	rows, err := db.Query(q, qArgs...)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	tRows := make([][]string, 0)
	for rows.Next() {
		var poNo, dt, sup, cur, st string
		var tot, paid float64
		if rows.Scan(&poNo, &dt, &sup, &cur, &tot, &st, &paid) == nil {
			bal := tot - paid
			if bal < 0 {
				bal = 0
			}
			items = append(items, map[string]any{"poNumber": poNo, "poDate": dt, "supplier": sup, "currency": cur, "total": tot, "paid": paid, "balance": money.RoundINR(bal), "status": st})
			tRows = append(tRows, []string{poNo, sup, st, fmt.Sprintf("%s %.2f", cur, tot), fmt.Sprintf("%s %.2f", cur, paid), fmt.Sprintf("%s %.2f", cur, bal)})
		}
	}
	var blocks []models.CopilotUIBlock
	if len(tRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: "Purchase Orders & Advances",
			Table: &models.CopilotTableBlock{Columns: []string{"PO No", "Supplier", "Status", "Total", "Paid", "Balance"}, Rows: tRows},
		})
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{"count": len(items), "purchaseOrders": items}),
		Summary:     fmt.Sprintf("Loaded %d purchase order(s)", len(items)),
		Blocks:      blocks,
	}, nil
}

func (s *Service) toolQueryTallySyncStatus(args map[string]any) (toolResult, error) {
	db, err := s.getDB()
	if err != nil {
		return toolResult{}, err
	}
	status := strings.ToUpper(strArg(args, "status"))

	var pushedCnt, failedCnt, incidentCnt int
	_ = db.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN status = 'PUSHED' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 'FAILED' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status IN ('INCIDENT','UNKNOWN') THEN 1 ELSE 0 END), 0)
		FROM tally_voucher_logs`).Scan(&pushedCnt, &failedCnt, &incidentCnt)

	q := `SELECT entry_kind, primary_ref_no, status, total_amount_inr, tally_voucher_number, pushed_at
	      FROM tally_voucher_logs`
	var qArgs []any
	if status != "" {
		q += ` WHERE status = ?`
		qArgs = append(qArgs, status)
	}
	q += ` ORDER BY pushed_at DESC LIMIT 15`
	rows, err := db.Query(q, qArgs...)
	if err != nil {
		return toolResult{}, err
	}
	defer rows.Close()
	logs := make([]map[string]any, 0)
	tRows := make([][]string, 0)
	for rows.Next() {
		var ek, ref, st, vno, pat string
		var amt int64
		if rows.Scan(&ek, &ref, &st, &amt, &vno, &pat) == nil {
			logs = append(logs, map[string]any{"entryKind": ek, "ref": ref, "status": st, "amountINR": amt, "voucherNo": vno, "pushedAt": pat})
			tRows = append(tRows, []string{ek, ref, st, fmt.Sprintf("₹%d", amt), vno})
		}
	}

	// Recent unacknowledged Check 6 firewall findings
	findings := make([]map[string]any, 0)
	fRows, fErr := db.Query(
		`SELECT r.target_kind, r.target_id, f.rule_code, f.severity, f.source_engine, f.title
		 FROM tally_ai_audit_findings f
		 JOIN tally_ai_audit_runs r ON r.id = f.audit_run_id
		 WHERE f.acknowledged_at = '' AND f.severity IN ('WARN','HIGH_RISK')
		 ORDER BY r.created_at DESC LIMIT 10`,
	)
	if fErr == nil {
		defer fRows.Close()
		for fRows.Next() {
			var tk, tid, rc, sev, eng, title string
			if fRows.Scan(&tk, &tid, &rc, &sev, &eng, &title) == nil {
				findings = append(findings, map[string]any{"targetKind": tk, "targetId": tid, "ruleCode": rc, "severity": sev, "engine": eng, "title": title})
			}
		}
	}

	blocks := []models.CopilotUIBlock{
		{
			Kind:  "kpi_strip",
			Title: "Tally Sync Status",
			KPIs: []models.CopilotKPIItem{
				{Label: "Pushed", Value: fmt.Sprintf("%d", pushedCnt)},
				{Label: "Failed", Value: fmt.Sprintf("%d", failedCnt)},
				{Label: "Incidents/Unknown", Value: fmt.Sprintf("%d", incidentCnt)},
				{Label: "Open Firewall Risks", Value: fmt.Sprintf("%d", len(findings))},
			},
		},
	}
	if len(tRows) > 0 {
		blocks = append(blocks, models.CopilotUIBlock{
			Kind:  "table",
			Title: "Recent Tally Voucher Logs",
			Table: &models.CopilotTableBlock{Columns: []string{"Kind", "Ref", "Status", "Amount", "Voucher No"}, Rows: tRows},
		})
	}
	return toolResult{
		PayloadJSON: marshalCompact(map[string]any{
			"counts":           map[string]int{"pushed": pushedCnt, "failed": failedCnt, "incidents": incidentCnt},
			"recentLogs":       logs,
			"firewallFindings": findings,
		}),
		Summary: fmt.Sprintf("Tally: %d pushed, %d failed, %d open firewall risk(s)", pushedCnt, failedCnt, len(findings)),
		Blocks:  blocks,
	}, nil
}

func (s *Service) toolSimulateLandedCostWhatIf(args map[string]any) (toolResult, error) {
	fobFC := floatArg(args, "fobForeign", 0)
	fx := floatArg(args, "exchangeRate", 0)
	if fobFC <= 0 || fx <= 0 {
		return toolResult{}, errors.New("fobForeign and exchangeRate must be > 0")
	}
	freight := floatArg(args, "freightINR", 0)
	ins := floatArg(args, "insuranceINR", 0)
	bcdPct := floatArg(args, "bcdPct", 7.5)
	swsPct := floatArg(args, "swsPct", 10.0)
	igstPct := floatArg(args, "igstPct", 18.0)
	basicExp := floatArg(args, "basicExpenseINR", 0)
	qty := floatArg(args, "quantity", 0)
	fxDelta := floatArg(args, "compareFXDelta", 0)

	calcScenario := func(rate float64) map[string]any {
		matINR := money.RoundINR(fobFC * rate)
		av := money.RoundINR(matINR + freight + ins)
		bcd := money.RoundCustomsOneDecimalINR(av * bcdPct / 100.0)
		sws := money.RoundCustomsOneDecimalINR(bcd * swsPct / 100.0)
		igstBase := av + bcd + sws
		igst := money.RoundCustomsOneDecimalINR(igstBase * igstPct / 100.0)
		ldcExIGST := money.RoundINR(matINR + bcd + sws + basicExp)
		out := map[string]any{
			"exchangeRate":       rate,
			"materialValueINR":   matINR,
			"assessableValueINR": av,
			"bcdINR":             bcd,
			"swsINR":             sws,
			"igstINR":            igst,
			"totalDutyINR":       money.RoundINR(bcd + sws + igst),
			"landedCostExIGST":   ldcExIGST,
		}
		if qty > 0 {
			out["landedCostPerUnit"] = money.RoundINR(ldcExIGST / qty)
		}
		return out
	}

	base := calcScenario(fx)
	payload := map[string]any{"base": base}
	kpis := []models.CopilotKPIItem{
		{Label: "Assessable Value", Value: fmtINR(base["assessableValueINR"].(float64))},
		{Label: "BCD + SWS", Value: fmtINR(base["bcdINR"].(float64) + base["swsINR"].(float64))},
		{Label: "IGST", Value: fmtINR(base["igstINR"].(float64))},
		{Label: "Landed Cost (Ex-IGST)", Value: fmtINR(base["landedCostExIGST"].(float64))},
	}
	if fxDelta != 0 && fx+fxDelta > 0 {
		alt := calcScenario(fx + fxDelta)
		payload["shocked"] = alt
		payload["deltaLandedCostINR"] = money.RoundINR(alt["landedCostExIGST"].(float64) - base["landedCostExIGST"].(float64))
		kpis[3].Hint = fmt.Sprintf("FX %+.2f → %+.2f", fxDelta, payload["deltaLandedCostINR"].(float64))
	}
	blocks := []models.CopilotUIBlock{{
		Kind:  "kpi_strip",
		Title: "Landed Cost Simulation (Deterministic)",
		KPIs:  kpis,
	}}
	return toolResult{
		PayloadJSON: marshalCompact(payload),
		Summary:     fmt.Sprintf("Simulated landed cost ex-IGST %s @ FX %.2f", fmtINR(base["landedCostExIGST"].(float64)), fx),
		Blocks:      blocks,
	}, nil
}

// Keep time import used cleanly in tests or future helpers.
var _ = time.UTC
