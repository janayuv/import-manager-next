package reports

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

// ResolveLedgerKey maps an expense type to one of the canonical Monthly Expense Report ledgers.
// Explicit user overrides take priority; otherwise deterministic keyword matching is applied.
// Unrecognized types fall back to ExpenseLedgerOther with isUnmapped=true so no spend is ever dropped.
func ResolveLedgerKey(
	expenseTypeID, expenseTypeName, shipmentMode, shipmentType string,
	explicitMap map[string]string,
) (string, bool) {
	if explicitMap != nil {
		if mapped, ok := explicitMap[strings.TrimSpace(expenseTypeID)]; ok && models.IsValidMonthlyExpenseLedgerKey(mapped) {
			return mapped, false
		}
	}

	name := strings.ToLower(strings.TrimSpace(expenseTypeName))
	cargo := expenses.DeriveCargoCategory(shipmentMode, shipmentType)

	switch {
	case strings.Contains(name, "export"):
		return models.ExpenseLedgerExportClearance, false
	case strings.Contains(name, "cfs"):
		return models.ExpenseLedgerCFS, false
	case strings.Contains(name, "warehouse") || strings.Contains(name, "storage") || strings.Contains(name, "godown"):
		return models.ExpenseLedgerWarehouse, false
	case strings.Contains(name, "liner") || strings.Contains(name, "lcl charges") || strings.Contains(name, "do charge") || strings.Contains(name, "delivery order") || strings.Contains(name, "detention"):
		return models.ExpenseLedgerLiner, false
	case strings.Contains(name, "freight"):
		if strings.Contains(name, "air") || cargo == "AIR" {
			return models.ExpenseLedgerAirFreight, false
		}
		return models.ExpenseLedgerSeaFreight, false
	case strings.Contains(name, "transport") || strings.Contains(name, "cartage") || strings.Contains(name, "haulage"):
		return models.ExpenseLedgerTransportation, false
	case strings.Contains(name, "clearing") || strings.Contains(name, "cha") || strings.Contains(name, "customs") || strings.Contains(name, "forwarding"):
		return models.ExpenseLedgerClearing, false
	default:
		return models.ExpenseLedgerOther, true
	}
}

func normalizeContainerSizeToken(raw string) string {
	upper := strings.ToUpper(strings.TrimSpace(raw))
	switch {
	case upper == "":
		return ""
	case strings.Contains(upper, "40"):
		return "40 FT"
	case strings.Contains(upper, "20"):
		return "20 FT"
	case strings.Contains(upper, "45"):
		return "45 FT"
	case strings.Contains(upper, "LCL"):
		return "LCL"
	default:
		return strings.TrimSpace(raw)
	}
}

// FormatShipmentCargoType formats a shipment's mode/type and container sizes into report display labels
// such as "AIR", "LCL", "20 FT", "40 FTx2", or "20 FT, 40 FTx2".
func FormatShipmentCargoType(shipmentMode, shipmentType string, containerSizeTypes []string) string {
	cargo := expenses.DeriveCargoCategory(shipmentMode, shipmentType)
	if cargo == "AIR" {
		return "AIR"
	}

	if len(containerSizeTypes) > 0 {
		counts := make(map[string]int)
		for _, raw := range containerSizeTypes {
			tok := normalizeContainerSizeToken(raw)
			if tok == "" {
				continue
			}
			counts[tok]++
		}
		if len(counts) > 0 {
			keys := make([]string, 0, len(counts))
			for k := range counts {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				c := counts[k]
				if c > 1 {
					parts = append(parts, fmt.Sprintf("%sx%d", k, c))
				} else {
					parts = append(parts, k)
				}
			}
			return strings.Join(parts, ", ")
		}
	}

	if cargo == "LCL" {
		return "LCL"
	}
	if st := strings.TrimSpace(shipmentType); st != "" {
		return st
	}
	if sm := strings.TrimSpace(shipmentMode); sm != "" {
		return sm
	}
	return "SEA"
}

// ComputeRollingPeriods returns monthsCount consecutive calendar months ending at (year, month).
func ComputeRollingPeriods(year, month, monthsCount int) []models.MonthlyExpensePeriodCol {
	if monthsCount < 1 {
		monthsCount = 1
	}
	if monthsCount > 12 {
		monthsCount = 12
	}
	anchor := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	periods := make([]models.MonthlyExpensePeriodCol, 0, monthsCount)
	for offset := monthsCount - 1; offset >= 0; offset-- {
		t := anchor.AddDate(0, -offset, 0)
		periods = append(periods, models.MonthlyExpensePeriodCol{
			Year:  t.Year(),
			Month: int(t.Month()),
			Key:   fmt.Sprintf("%04d-%02d", t.Year(), int(t.Month())),
			Label: t.Format("Jan-06"),
		})
	}
	return periods
}

type rawMonthlyExpenseLine struct {
	ExpenseID         string
	ShipmentID        string
	SupplierName      string
	ShipmentInvNo     string
	GoodsCategory     string
	ReportDescription string
	ShipmentMode      string
	ShipmentType      string
	ShipStatus        string
	ShipDeliveryDate  string
	ShipFactoryDate   string
	ForwarderName     string
	ExpenseInvNo      string
	InvoiceDate       string
	ExpenseTypeID     string
	ExpenseTypeName   string
	ProviderID        string
	ProviderName      string
	Remarks           string
	AmountPaise       int64
}

// GetMonthlyExpenseReport aggregates logistics expenses across a rolling multi-month window
// (Analysis view) and builds dynamic per-provider shipment-level breakdowns for the selected month.
func (s *Service) GetMonthlyExpenseReport(req models.MonthlyExpenseReportRequest) (models.MonthlyExpenseReport, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.MonthlyExpenseReport{}, err
	}
	if req.Year < 2000 || req.Year > 2100 {
		return models.MonthlyExpenseReport{}, fmt.Errorf("invalid year %d", req.Year)
	}
	if req.Month < 1 || req.Month > 12 {
		return models.MonthlyExpenseReport{}, fmt.Errorf("invalid month %d (must be 1..12)", req.Month)
	}

	monthsCount := req.MonthsCount
	if monthsCount <= 0 {
		monthsCount = 4
	}
	if monthsCount > 12 {
		monthsCount = 12
	}

	amountBasis := strings.ToLower(strings.TrimSpace(req.AmountBasis))
	if amountBasis == "" {
		amountBasis = "gross"
	}
	switch amountBasis {
	case "gross", "basic", "net":
	default:
		return models.MonthlyExpenseReport{}, fmt.Errorf("invalid amountBasis %q", req.AmountBasis)
	}

	dateBasis := strings.ToLower(strings.TrimSpace(req.DateBasis))
	if dateBasis == "" {
		dateBasis = "invoice_date"
	}
	switch dateBasis {
	case "invoice_date", "delivery_date":
	default:
		return models.MonthlyExpenseReport{}, fmt.Errorf("invalid dateBasis %q", req.DateBasis)
	}

	attributionMode := strings.ToLower(strings.TrimSpace(req.AttributionMode))
	if attributionMode == "" {
		attributionMode = "billing_party"
	}
	switch attributionMode {
	case "billing_party", "service_provider":
	default:
		return models.MonthlyExpenseReport{}, fmt.Errorf("invalid attributionMode %q", req.AttributionMode)
	}

	periods := ComputeRollingPeriods(req.Year, req.Month, monthsCount)
	selectedPeriod := periods[len(periods)-1]
	periodSet := make(map[string]int, len(periods))
	for i, p := range periods {
		periodSet[p.Key] = i
	}

	monthLabel := fmt.Sprintf("%s-%04d", time.Month(req.Month).String(), req.Year)

	explicitMap, err := s.loadMonthlyExpenseLedgerMappingsMap()
	if err != nil {
		return models.MonthlyExpenseReport{}, err
	}

	lines, err := s.loadMonthlyExpenseRawLines(amountBasis, attributionMode)
	if err != nil {
		return models.MonthlyExpenseReport{}, err
	}

	var containersByShip map[string][]monthlyContainerInfo
	if dateBasis == "delivery_date" {
		containersByShip, _, err = s.loadMonthlyContainersByShipment()
		if err != nil {
			return models.MonthlyExpenseReport{}, err
		}
	}

	// Accumulate Analysis grid: ledgerKey -> periodKey -> paise
	ledgerMonthTotals := make(map[string]map[string]int64)
	for _, lk := range models.ValidMonthlyExpenseLedgerKeys() {
		ledgerMonthTotals[lk] = make(map[string]int64)
	}

	unmappedAgg := make(map[string]*models.MonthlyExpenseUnmappedType)
	var otherUsed bool

	type selectedLine struct {
		raw       rawMonthlyExpenseLine
		ledgerKey string
	}
	selectedLines := make([]selectedLine, 0)
	selectedShipIDSet := make(map[string]bool)

	for _, ln := range lines {
		var periodKey string
		if dateBasis == "delivery_date" {
			cand := monthlyShipmentCandidate{
				ID:                  ln.ShipmentID,
				Status:              ln.ShipStatus,
				DateOfDelivery:      ln.ShipDeliveryDate,
				FactoryDeliveryDate: ln.ShipFactoryDate,
			}
			arrival, _ := resolveShipmentArrivalDate(cand, containersByShip[ln.ShipmentID])
			if len(arrival) >= 7 {
				periodKey = arrival[:7]
			}
		} else {
			if norm, ok := tryNormalizeDate(ln.InvoiceDate); ok && len(norm) >= 7 {
				periodKey = norm[:7]
			} else if len(strings.TrimSpace(ln.InvoiceDate)) >= 7 {
				periodKey = strings.TrimSpace(ln.InvoiceDate)[:7]
			}
		}

		if _, inWindow := periodSet[periodKey]; !inWindow {
			continue
		}

		ledgerKey, isUnmapped := ResolveLedgerKey(ln.ExpenseTypeID, ln.ExpenseTypeName, ln.ShipmentMode, ln.ShipmentType, explicitMap)
		if ledgerKey == models.ExpenseLedgerOther && ln.AmountPaise != 0 {
			otherUsed = true
		}
		if isUnmapped && ln.AmountPaise != 0 {
			u, ok := unmappedAgg[ln.ExpenseTypeID]
			if !ok {
				u = &models.MonthlyExpenseUnmappedType{
					ExpenseTypeID:   ln.ExpenseTypeID,
					ExpenseTypeName: ln.ExpenseTypeName,
				}
				unmappedAgg[ln.ExpenseTypeID] = u
			}
			u.LineCount++
			u.TotalPaise += ln.AmountPaise
		}

		ledgerMonthTotals[ledgerKey][periodKey] += ln.AmountPaise
		periods[periodSet[periodKey]].TotalPaise += ln.AmountPaise

		if periodKey == selectedPeriod.Key {
			selectedLines = append(selectedLines, selectedLine{raw: ln, ledgerKey: ledgerKey})
			if ln.ShipmentID != "" {
				selectedShipIDSet[ln.ShipmentID] = true
			}
		}
	}

	// Load optional period meta (sales & remarks) for all periods in window.
	periodMeta, err := s.loadMonthlyExpensePeriodMetaMap(periods)
	if err != nil {
		return models.MonthlyExpenseReport{}, err
	}
	selectedRemarks := make(map[string]string)
	if meta, ok := periodMeta[selectedPeriod.Key]; ok {
		selectedRemarks = meta.remarks
	}

	// Load optional export entries across the rolling window.
	exportEntries, err := s.loadMonthlyExpenseExportEntries(periods)
	if err != nil {
		return models.MonthlyExpenseReport{}, err
	}
	selectedExportEntries := make([]models.MonthlyExpenseExportEntry, 0)
	var selectedExportTotal int64
	for _, ex := range exportEntries {
		pk := fmt.Sprintf("%04d-%02d", ex.Year, ex.Month)
		idx, ok := periodSet[pk]
		if !ok {
			continue
		}
		ledgerMonthTotals[models.ExpenseLedgerExportClearance][pk] += ex.AmountPaise
		periods[idx].TotalPaise += ex.AmountPaise
		if pk == selectedPeriod.Key {
			selectedExportEntries = append(selectedExportEntries, ex)
			selectedExportTotal += ex.AmountPaise
		}
	}

	// Finalize period sales & % of sales.
	for i := range periods {
		if meta, ok := periodMeta[periods[i].Key]; ok && meta.salesPaise > 0 {
			periods[i].SalesPaise = meta.salesPaise
			periods[i].HasSales = true
			pct := (float64(periods[i].TotalPaise) / float64(meta.salesPaise)) * 100.0
			periods[i].ExpensePctOfSales = &pct
		}
	}

	// Build AnalysisRows (8 canonical + conditional OTHER).
	ledgerKeys := models.CanonicalMonthlyExpenseLedgerKeys()
	if otherUsed {
		ledgerKeys = append(ledgerKeys, models.ExpenseLedgerOther)
	}
	analysisRows := make([]models.MonthlyExpenseAnalysisRow, 0, len(ledgerKeys))
	var analysisSelectedSum int64
	for _, lk := range ledgerKeys {
		vals := make(map[string]int64, len(periods))
		for _, p := range periods {
			vals[p.Key] = ledgerMonthTotals[lk][p.Key]
		}
		selVal := vals[selectedPeriod.Key]
		analysisSelectedSum += selVal
		analysisRows = append(analysisRows, models.MonthlyExpenseAnalysisRow{
			LedgerKey:          lk,
			LedgerLabel:        models.MonthlyExpenseLedgerLabel(lk),
			ValuesByMonth:      vals,
			SelectedMonthPaise: selVal,
			Remark:             strings.TrimSpace(selectedRemarks[lk]),
		})
	}

	// Batch-load container size types and item descriptions for selected month shipments.
	selectedShipIDs := make([]string, 0, len(selectedShipIDSet))
	for id := range selectedShipIDSet {
		selectedShipIDs = append(selectedShipIDs, id)
	}
	containerSizesByShip, err := s.loadContainerSizesByShipments(selectedShipIDs)
	if err != nil {
		return models.MonthlyExpenseReport{}, err
	}
	itemDescsByShip, err := s.loadDistinctItemDescriptionsByShipments(selectedShipIDs)
	if err != nil {
		return models.MonthlyExpenseReport{}, err
	}

	// Group selected-month import lines by ProviderID -> ShipmentID.
	type shipBucket struct {
		row           models.MonthlyExpenseProviderRow
		earliestDate  string
		invSet        map[string]bool
		remarkList    []string
		remarkSet     map[string]bool
	}
	type providerBucket struct {
		providerID   string
		providerName string
		shipOrder    []string
		ships        map[string]*shipBucket
		totals       map[string]int64
		importTotal  int64
		exportRows   []models.MonthlyExpenseExportEntry
		exportTotal  int64
	}
	providerMap := make(map[string]*providerBucket)
	providerByLowerName := make(map[string]*providerBucket)

	var selectedImportTotal int64
	for _, sl := range selectedLines {
		ln := sl.raw
		selectedImportTotal += ln.AmountPaise

		pid := strings.TrimSpace(ln.ProviderID)
		pname := strings.TrimSpace(ln.ProviderName)
		if pid == "" {
			pid = "UNASSIGNED"
		}
		if pname == "" {
			pname = "Unassigned Provider"
		}

		pb, ok := providerMap[pid]
		if !ok {
			pb = &providerBucket{
				providerID:   pid,
				providerName: pname,
				ships:        make(map[string]*shipBucket),
				totals:       make(map[string]int64),
			}
			providerMap[pid] = pb
			providerByLowerName[strings.ToLower(pname)] = pb
		}

		sb, ok := pb.ships[ln.ShipmentID]
		if !ok {
			material := strings.TrimSpace(ln.ReportDescription)
			if material == "" {
				material = strings.TrimSpace(itemDescsByShip[ln.ShipmentID])
			}
			if material == "" {
				material = strings.TrimSpace(ln.GoodsCategory)
			}
			cargoType := FormatShipmentCargoType(ln.ShipmentMode, ln.ShipmentType, containerSizesByShip[ln.ShipmentID])
			sb = &shipBucket{
				row: models.MonthlyExpenseProviderRow{
					ShipmentID:        ln.ShipmentID,
					SupplierName:      strings.TrimSpace(ln.SupplierName),
					InvoiceNo:         strings.TrimSpace(ln.ShipmentInvNo),
					Material:          material,
					CargoType:         cargoType,
					ForwarderName:     strings.TrimSpace(ln.ForwarderName),
					ChargesByLedger:   make(map[string]int64),
					ExpenseInvoiceNos: make([]string, 0),
				},
				earliestDate: ln.InvoiceDate,
				invSet:       make(map[string]bool),
				remarkSet:    make(map[string]bool),
			}
			pb.ships[ln.ShipmentID] = sb
			pb.shipOrder = append(pb.shipOrder, ln.ShipmentID)
		} else if ln.InvoiceDate != "" && (sb.earliestDate == "" || ln.InvoiceDate < sb.earliestDate) {
			sb.earliestDate = ln.InvoiceDate
		}

		sb.row.ChargesByLedger[sl.ledgerKey] += ln.AmountPaise
		sb.row.LineTotalPaise += ln.AmountPaise
		pb.totals[sl.ledgerKey] += ln.AmountPaise
		pb.importTotal += ln.AmountPaise

		if expInv := strings.TrimSpace(ln.ExpenseInvNo); expInv != "" && !sb.invSet[expInv] {
			sb.invSet[expInv] = true
			sb.row.ExpenseInvoiceNos = append(sb.row.ExpenseInvoiceNos, expInv)
		}
		if rem := strings.TrimSpace(ln.Remarks); rem != "" && !sb.remarkSet[rem] {
			sb.remarkSet[rem] = true
			sb.remarkList = append(sb.remarkList, rem)
		}
	}

	// Merge selected-month Export entries into matching forwarder sheets or create export-only sheets.
	for _, ex := range selectedExportEntries {
		fwdName := strings.TrimSpace(ex.ForwarderName)
		if fwdName == "" {
			fwdName = "Export Clearance"
		}
		lowerKey := strings.ToLower(fwdName)
		pb, ok := providerByLowerName[lowerKey]
		if !ok {
			synthID := "EXPORT:" + lowerKey
			pb = &providerBucket{
				providerID:   synthID,
				providerName: fwdName,
				ships:        make(map[string]*shipBucket),
				totals:       make(map[string]int64),
			}
			providerMap[synthID] = pb
			providerByLowerName[lowerKey] = pb
		}
		pb.exportRows = append(pb.exportRows, ex)
		pb.exportTotal += ex.AmountPaise
	}

	canonicalOrder := models.ValidMonthlyExpenseLedgerKeys()
	providerSheets := make([]models.MonthlyExpenseProviderSheet, 0, len(providerMap))
	var providerReconcileSum int64

	for _, pb := range providerMap {
		// Sort shipment rows by earliest expense invoice date ASC, then shipment invoice number ASC.
		sort.Slice(pb.shipOrder, func(i, j int) bool {
			a, b := pb.ships[pb.shipOrder[i]], pb.ships[pb.shipOrder[j]]
			if a.earliestDate != b.earliestDate {
				return a.earliestDate < b.earliestDate
			}
			return a.row.InvoiceNo < b.row.InvoiceNo
		})

		rows := make([]models.MonthlyExpenseProviderRow, 0, len(pb.shipOrder))
		for _, sid := range pb.shipOrder {
			sb := pb.ships[sid]
			sb.row.Remarks = strings.Join(sb.remarkList, "; ")
			rows = append(rows, sb.row)
		}

		activeLedgers := make([]string, 0)
		for _, lk := range canonicalOrder {
			if pb.totals[lk] != 0 {
				activeLedgers = append(activeLedgers, lk)
			}
		}

		exportRows := pb.exportRows
		if exportRows == nil {
			exportRows = make([]models.MonthlyExpenseExportEntry, 0)
		}

		providerReconcileSum += pb.importTotal + pb.exportTotal
		providerSheets = append(providerSheets, models.MonthlyExpenseProviderSheet{
			ProviderID:       pb.providerID,
			ProviderName:     pb.providerName,
			SheetName:        pb.providerName,
			ActiveLedgers:    activeLedgers,
			Rows:             rows,
			TotalsByLedger:   pb.totals,
			ImportTotalPaise: pb.importTotal,
			ExportRows:       exportRows,
			ExportTotalPaise: pb.exportTotal,
		})
	}

	sort.Slice(providerSheets, func(i, j int) bool {
		ti := providerSheets[i].ImportTotalPaise + providerSheets[i].ExportTotalPaise
		tj := providerSheets[j].ImportTotalPaise + providerSheets[j].ExportTotalPaise
		if ti != tj {
			return ti > tj
		}
		return strings.ToLower(providerSheets[i].ProviderName) < strings.ToLower(providerSheets[j].ProviderName)
	})

	unmappedList := make([]models.MonthlyExpenseUnmappedType, 0, len(unmappedAgg))
	for _, u := range unmappedAgg {
		unmappedList = append(unmappedList, *u)
	}
	sort.Slice(unmappedList, func(i, j int) bool {
		return unmappedList[i].TotalPaise > unmappedList[j].TotalPaise
	})

	grandTotal := selectedImportTotal + selectedExportTotal
	reconciled := providerReconcileSum == analysisSelectedSum && grandTotal == analysisSelectedSum

	return models.MonthlyExpenseReport{
		Year:                          req.Year,
		Month:                         req.Month,
		MonthLabel:                    monthLabel,
		MonthsCount:                   monthsCount,
		AmountBasis:                   amountBasis,
		DateBasis:                     dateBasis,
		AttributionMode:               attributionMode,
		Periods:                       periods,
		AnalysisRows:                  analysisRows,
		ProviderSheets:                providerSheets,
		UnmappedTypes:                 unmappedList,
		SelectedMonthImportTotalPaise: selectedImportTotal,
		SelectedMonthExportTotalPaise: selectedExportTotal,
		SelectedMonthGrandTotalPaise:  grandTotal,
		Reconciled:                    reconciled,
	}, nil
}

func (s *Service) loadMonthlyExpenseLedgerMappingsMap() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT expense_type_id, ledger_key FROM monthly_expense_ledger_mappings`)
	if err != nil {
		return nil, fmt.Errorf("query monthly_expense_ledger_mappings: %w", err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var etID, lk string
		if err := rows.Scan(&etID, &lk); err != nil {
			return nil, err
		}
		out[etID] = lk
	}
	return out, rows.Err()
}

func (s *Service) loadMonthlyExpenseRawLines(amountBasis, attributionMode string) ([]rawMonthlyExpenseLine, error) {
	var amtExpr string
	switch amountBasis {
	case "basic":
		amtExpr = `COALESCE(NULLIF(e.amount_paise,0), CAST(ROUND(COALESCE(e.amount,0)*100) AS INTEGER), 0)`
	case "net":
		amtExpr = `COALESCE(NULLIF(e.net_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount, e.amount, 0)*100) AS INTEGER), 0)`
	default:
		amtExpr = `COALESCE(NULLIF(e.total_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount, e.amount, 0)*100) AS INTEGER), 0)`
	}

	var provIDExpr, provNameExpr string
	if attributionMode == "service_provider" {
		provIDExpr = `COALESCE(sp.id, e.service_provider_id, '')`
		provNameExpr = `COALESCE(sp.name, '')`
	} else {
		provIDExpr = `CASE WHEN COALESCE(ei.is_paid_by_clearing_agent, 0) = 1 AND TRIM(COALESCE(ei.clearing_agent_id, '')) != '' THEN ei.clearing_agent_id ELSE COALESCE(sp.id, e.service_provider_id, '') END`
		provNameExpr = `CASE WHEN COALESCE(ei.is_paid_by_clearing_agent, 0) = 1 AND TRIM(COALESCE(ei.clearing_agent_id, '')) != '' THEN COALESCE(NULLIF(cha.name,''), sp.name, '') ELSE COALESCE(sp.name, '') END`
	}

	q := fmt.Sprintf(`
		SELECT e.id,
		       COALESCE(e.shipment_id, ''),
		       COALESCE(sup.supplier_name, ''),
		       COALESCE(sh.invoice_number, ''),
		       COALESCE(sh.goods_category, ''),
		       COALESCE(sh.report_description, ''),
		       COALESCE(sh.shipment_mode, ''),
		       COALESCE(sh.shipment_type, ''),
		       COALESCE(sh.status, ''),
		       COALESCE(sh.date_of_delivery, ''),
		       COALESCE(sh.factory_delivery_date, ''),
		       COALESCE(sh.forwarder_name, ''),
		       COALESCE(e.invoice_no, ''),
		       COALESCE(e.invoice_date, ''),
		       COALESCE(e.expense_type_id, ''),
		       COALESCE(NULLIF(et.name, ''), e.expense_type_id, 'Expense Item'),
		       %s,
		       %s,
		       COALESCE(e.remarks, ''),
		       %s
		FROM expenses e
		JOIN expense_invoices ei ON ei.id = e.expense_invoice_id AND ei.deleted_at IS NULL
		LEFT JOIN shipments sh ON sh.id = e.shipment_id AND sh.deleted_at IS NULL
		LEFT JOIN suppliers sup ON sup.id = sh.supplier_id
		LEFT JOIN service_providers sp ON sp.id = e.service_provider_id
		LEFT JOIN service_providers cha ON cha.id = ei.clearing_agent_id
		LEFT JOIN expense_types et ON et.id = e.expense_type_id
		WHERE e.deleted_at IS NULL
		ORDER BY e.invoice_date ASC, e.invoice_no ASC`, provIDExpr, provNameExpr, amtExpr)

	rows, err := s.db.Query(q)
	if err != nil {
		return nil, fmt.Errorf("query monthly expense lines: %w", err)
	}
	defer rows.Close()

	out := make([]rawMonthlyExpenseLine, 0)
	for rows.Next() {
		var r rawMonthlyExpenseLine
		if err := rows.Scan(
			&r.ExpenseID, &r.ShipmentID, &r.SupplierName, &r.ShipmentInvNo,
			&r.GoodsCategory, &r.ReportDescription, &r.ShipmentMode, &r.ShipmentType,
			&r.ShipStatus, &r.ShipDeliveryDate, &r.ShipFactoryDate, &r.ForwarderName,
			&r.ExpenseInvNo, &r.InvoiceDate, &r.ExpenseTypeID, &r.ExpenseTypeName,
			&r.ProviderID, &r.ProviderName, &r.Remarks, &r.AmountPaise,
		); err != nil {
			return nil, fmt.Errorf("scan monthly expense line: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type periodMetaRecord struct {
	salesPaise int64
	remarks    map[string]string
}

func (s *Service) loadMonthlyExpensePeriodMetaMap(periods []models.MonthlyExpensePeriodCol) (map[string]periodMetaRecord, error) {
	out := make(map[string]periodMetaRecord)
	if len(periods) == 0 {
		return out, nil
	}

	minYM := periods[0].Year*100 + periods[0].Month
	maxYM := periods[len(periods)-1].Year*100 + periods[len(periods)-1].Month

	rows, err := s.db.Query(`
		SELECT year, month, sales_paise, remarks_json
		FROM monthly_expense_period_meta
		WHERE (year * 100 + month) BETWEEN ? AND ?`, minYM, maxYM)
	if err != nil {
		return nil, fmt.Errorf("query monthly_expense_period_meta: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var y, m int
		var sales int64
		var remJSON string
		if err := rows.Scan(&y, &m, &sales, &remJSON); err != nil {
			return nil, err
		}
		rem := make(map[string]string)
		if strings.TrimSpace(remJSON) != "" {
			_ = json.Unmarshal([]byte(remJSON), &rem)
		}
		key := fmt.Sprintf("%04d-%02d", y, m)
		out[key] = periodMetaRecord{salesPaise: sales, remarks: rem}
	}
	return out, rows.Err()
}

func (s *Service) loadMonthlyExpenseExportEntries(periods []models.MonthlyExpensePeriodCol) ([]models.MonthlyExpenseExportEntry, error) {
	if len(periods) == 0 {
		return nil, nil
	}
	minYM := periods[0].Year*100 + periods[0].Month
	maxYM := periods[len(periods)-1].Year*100 + periods[len(periods)-1].Month

	rows, err := s.db.Query(`
		SELECT id, year, month, supplier_name, invoice_no, material, forwarder_name, amount_paise, remarks, updated_at
		FROM monthly_expense_export_entries
		WHERE deleted_at IS NULL
		  AND (year * 100 + month) BETWEEN ? AND ?
		ORDER BY year ASC, month ASC, created_at ASC, id ASC`, minYM, maxYM)
	if err != nil {
		return nil, fmt.Errorf("query monthly_expense_export_entries: %w", err)
	}
	defer rows.Close()

	out := make([]models.MonthlyExpenseExportEntry, 0)
	for rows.Next() {
		var e models.MonthlyExpenseExportEntry
		if err := rows.Scan(
			&e.ID, &e.Year, &e.Month, &e.SupplierName, &e.InvoiceNo,
			&e.Material, &e.ForwarderName, &e.AmountPaise, &e.Remarks, &e.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) loadContainerSizesByShipments(shipmentIDs []string) (map[string][]string, error) {
	out := make(map[string][]string)
	if len(shipmentIDs) == 0 {
		return out, nil
	}
	const chunkSize = 400
	for start := 0; start < len(shipmentIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(shipmentIDs) {
			end = len(shipmentIDs)
		}
		chunk := shipmentIDs[start:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args[i] = id
		}
		q := fmt.Sprintf(`
			SELECT shipment_id, COALESCE(container_size_type, '')
			FROM shipment_containers
			WHERE deleted_at IS NULL
			  AND shipment_id IN (%s)
			ORDER BY id ASC`, strings.Join(placeholders, ","))
		rows, err := s.db.Query(q, args...)
		if err != nil {
			return nil, fmt.Errorf("query container sizes: %w", err)
		}
		for rows.Next() {
			var sid, sz string
			if err := rows.Scan(&sid, &sz); err != nil {
				rows.Close()
				return nil, err
			}
			out[sid] = append(out[sid], sz)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// ListMonthlyExpenseLedgerMappings returns all active expense types with their explicit override
// (empty string when unset) and a preview of the automatic keyword-classified ledger key.
func (s *Service) ListMonthlyExpenseLedgerMappings() ([]models.MonthlyExpenseLedgerMapping, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}

	rows, err := s.db.Query(`
		SELECT et.id,
		       COALESCE(et.name, ''),
		       COALESCE(m.ledger_key, ''),
		       COALESCE(m.updated_at, ''),
		       COALESCE(m.updated_by, '')
		FROM expense_types et
		LEFT JOIN monthly_expense_ledger_mappings m ON m.expense_type_id = et.id
		WHERE et.deleted_at IS NULL AND COALESCE(et.is_active, 1) = 1
		ORDER BY LOWER(COALESCE(et.name, '')) ASC`)
	if err != nil {
		return nil, fmt.Errorf("list monthly expense ledger mappings: %w", err)
	}
	defer rows.Close()

	out := make([]models.MonthlyExpenseLedgerMapping, 0)
	for rows.Next() {
		var m models.MonthlyExpenseLedgerMapping
		if err := rows.Scan(&m.ExpenseTypeID, &m.ExpenseTypeName, &m.LedgerKey, &m.UpdatedAt, &m.UpdatedBy); err != nil {
			return nil, err
		}
		autoKey, _ := ResolveLedgerKey(m.ExpenseTypeID, m.ExpenseTypeName, "", "", nil)
		m.AutoLedgerKey = autoKey
		out = append(out, m)
	}
	return out, rows.Err()
}

// SaveMonthlyExpenseLedgerMappings upserts or clears explicit expense-type-to-ledger overrides atomically.
func (s *Service) SaveMonthlyExpenseLedgerMappings(req models.SaveMonthlyExpenseLedgerMappingsRequest) ([]models.MonthlyExpenseLedgerMapping, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return nil, err
	}

	for _, item := range req.Mappings {
		if strings.TrimSpace(item.ExpenseTypeID) == "" {
			return nil, errors.New("expenseTypeId is required")
		}
		lk := strings.TrimSpace(item.LedgerKey)
		if lk != "" && !models.IsValidMonthlyExpenseLedgerKey(lk) {
			return nil, fmt.Errorf("invalid ledgerKey %q", item.LedgerKey)
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	nowUTC := time.Now().UTC().Format(time.RFC3339)
	for _, item := range req.Mappings {
		etID := strings.TrimSpace(item.ExpenseTypeID)
		lk := strings.TrimSpace(item.LedgerKey)
		if lk == "" {
			if _, err := tx.Exec(`DELETE FROM monthly_expense_ledger_mappings WHERE expense_type_id = ?`, etID); err != nil {
				return nil, fmt.Errorf("delete ledger mapping %s: %w", etID, err)
			}
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO monthly_expense_ledger_mappings (expense_type_id, ledger_key, updated_at, updated_by)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(expense_type_id) DO UPDATE SET
				ledger_key = excluded.ledger_key,
				updated_at = excluded.updated_at,
				updated_by = excluded.updated_by`,
			etID, lk, nowUTC, sess.UserID,
		); err != nil {
			return nil, fmt.Errorf("upsert ledger mapping %s: %w", etID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if s.audit != nil {
		_ = s.audit.RecordTableAudit(
			"monthly_expense_ledger_mappings",
			"batch",
			"UPDATE",
			sess.UserID,
			nil,
			map[string]any{"count": len(req.Mappings)},
			nil,
		)
	}

	return s.ListMonthlyExpenseLedgerMappings()
}

// SaveMonthlyExpensePeriodMeta persists optional monthly Sales and per-ledger Analysis remarks.
func (s *Service) SaveMonthlyExpensePeriodMeta(req models.SaveMonthlyExpensePeriodMetaRequest) error {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return err
	}
	if req.Year < 2000 || req.Year > 2100 {
		return fmt.Errorf("invalid year %d", req.Year)
	}
	if req.Month < 1 || req.Month > 12 {
		return fmt.Errorf("invalid month %d (must be 1..12)", req.Month)
	}
	if req.SalesPaise < 0 {
		return errors.New("salesPaise cannot be negative")
	}

	cleanRemarks := make(map[string]string)
	for k, v := range req.Remarks {
		trimmedKey := strings.TrimSpace(k)
		trimmedVal := strings.TrimSpace(v)
		if trimmedKey != "" && trimmedVal != "" {
			cleanRemarks[trimmedKey] = trimmedVal
		}
	}
	remBytes, err := json.Marshal(cleanRemarks)
	if err != nil {
		return err
	}

	nowUTC := time.Now().UTC().Format(time.RFC3339)
	if _, err := s.db.Exec(`
		INSERT INTO monthly_expense_period_meta (year, month, sales_paise, remarks_json, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(year, month) DO UPDATE SET
			sales_paise = excluded.sales_paise,
			remarks_json = excluded.remarks_json,
			updated_at = excluded.updated_at,
			updated_by = excluded.updated_by`,
		req.Year, req.Month, req.SalesPaise, string(remBytes), nowUTC, sess.UserID,
	); err != nil {
		return fmt.Errorf("save monthly expense period meta: %w", err)
	}

	if s.audit != nil {
		_ = s.audit.RecordTableAudit(
			"monthly_expense_period_meta",
			fmt.Sprintf("%04d-%02d", req.Year, req.Month),
			"UPDATE",
			sess.UserID,
			nil,
			map[string]any{"salesPaise": req.SalesPaise, "remarks": cleanRemarks},
			nil,
		)
	}
	return nil
}

// UpsertMonthlyExpenseExportEntry creates or updates an optional Export Clearance entry for a month.
func (s *Service) UpsertMonthlyExpenseExportEntry(in models.MonthlyExpenseExportEntryInput) (models.MonthlyExpenseExportEntry, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.MonthlyExpenseExportEntry{}, err
	}
	if in.Year < 2000 || in.Year > 2100 {
		return models.MonthlyExpenseExportEntry{}, fmt.Errorf("invalid year %d", in.Year)
	}
	if in.Month < 1 || in.Month > 12 {
		return models.MonthlyExpenseExportEntry{}, fmt.Errorf("invalid month %d (must be 1..12)", in.Month)
	}
	if in.AmountPaise <= 0 {
		return models.MonthlyExpenseExportEntry{}, errors.New("amountPaise must be greater than zero")
	}

	id := strings.TrimSpace(in.ID)
	isCreate := id == ""
	if isCreate {
		id = uuid.NewString()
	}
	nowUTC := time.Now().UTC().Format(time.RFC3339)

	supplierName := strings.TrimSpace(in.SupplierName)
	invoiceNo := strings.TrimSpace(in.InvoiceNo)
	material := strings.TrimSpace(in.Material)
	forwarderName := strings.TrimSpace(in.ForwarderName)
	remarks := strings.TrimSpace(in.Remarks)

	if isCreate {
		if _, err := s.db.Exec(`
			INSERT INTO monthly_expense_export_entries (
				id, year, month, supplier_name, invoice_no, material, forwarder_name,
				amount_paise, remarks, created_at, updated_at, updated_by
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.Year, in.Month, supplierName, invoiceNo, material, forwarderName,
			in.AmountPaise, remarks, nowUTC, nowUTC, sess.UserID,
		); err != nil {
			return models.MonthlyExpenseExportEntry{}, fmt.Errorf("insert monthly expense export entry: %w", err)
		}
	} else {
		res, err := s.db.Exec(`
			UPDATE monthly_expense_export_entries
			SET year = ?, month = ?, supplier_name = ?, invoice_no = ?, material = ?,
			    forwarder_name = ?, amount_paise = ?, remarks = ?, updated_at = ?, updated_by = ?
			WHERE id = ? AND deleted_at IS NULL`,
			in.Year, in.Month, supplierName, invoiceNo, material,
			forwarderName, in.AmountPaise, remarks, nowUTC, sess.UserID, id,
		)
		if err != nil {
			return models.MonthlyExpenseExportEntry{}, fmt.Errorf("update monthly expense export entry: %w", err)
		}
		aff, _ := res.RowsAffected()
		if aff == 0 {
			return models.MonthlyExpenseExportEntry{}, fmt.Errorf("export entry %q not found", id)
		}
	}

	out := models.MonthlyExpenseExportEntry{
		ID:            id,
		Year:          in.Year,
		Month:         in.Month,
		SupplierName:  supplierName,
		InvoiceNo:     invoiceNo,
		Material:      material,
		ForwarderName: forwarderName,
		AmountPaise:   in.AmountPaise,
		Remarks:       remarks,
		UpdatedAt:     nowUTC,
	}
	if s.audit != nil {
		action := "UPDATE"
		if isCreate {
			action = "INSERT"
		}
		_ = s.audit.RecordTableAudit("monthly_expense_export_entries", id, action, sess.UserID, nil, out, nil)
	}
	return out, nil
}

// DeleteMonthlyExpenseExportEntry soft-deletes an optional Export Clearance entry.
func (s *Service) DeleteMonthlyExpenseExportEntry(id string) error {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return err
	}
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return errors.New("id is required")
	}

	nowUTC := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(`
		UPDATE monthly_expense_export_entries
		SET deleted_at = ?, deleted_by = ?, updated_at = ?, updated_by = ?
		WHERE id = ? AND deleted_at IS NULL`,
		nowUTC, sess.UserID, nowUTC, sess.UserID, cleanID,
	)
	if err != nil {
		return fmt.Errorf("delete monthly expense export entry: %w", err)
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("export entry %q not found", cleanID)
	}

	if s.audit != nil {
		_ = s.audit.RecordTableAudit("monthly_expense_export_entries", cleanID, "DELETE", sess.UserID, nil, nil, nil)
	}
	return nil
}
