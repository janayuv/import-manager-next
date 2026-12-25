package reports

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/tally"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const monthlyImportExcludedCategoriesKey = "monthly_import_excluded_categories"

var defaultMonthlyImportExcludedCategories = []string{
	"Sample",
	"Samples",
	"Sample Material",
	"Sample Materials",
	"FOC",
	"Free Sample",
	"Free of Charge",
}

type monthlyShipmentCandidate struct {
	ID                    string
	SupplierID            string
	SupplierName          string
	InvoiceNumber         string
	InvoiceDate           string
	GoodsCategory         string
	ReportDescription     string
	PaymentReportExcluded sql.NullInt64
	InvoiceValue          float64
	InvoiceCurrency       string
	Status                string
	DateOfDelivery        string
	FactoryDeliveryDate   string
	IsFrozen              bool
}

type monthlyContainerInfo struct {
	ShipmentID     string
	RouteType      string
	DeliveryStatus string
	GateInDate     string
	DateOfDelivery string
}

// GetMonthlyImportReport returns all import shipments whose goods reached our premises
// (factory or warehouse) during the requested calendar month, along with supplier-currency
// summaries, currency grand totals, and arrived-but-undated shipments.
func (s *Service) GetMonthlyImportReport(req models.MonthlyImportReportRequest) (models.MonthlyImportReport, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.MonthlyImportReport{}, err
	}
	if req.Year < 2000 || req.Year > 2100 {
		return models.MonthlyImportReport{}, fmt.Errorf("invalid year %d", req.Year)
	}
	if req.Month < 1 || req.Month > 12 {
		return models.MonthlyImportReport{}, fmt.Errorf("invalid month %d (must be 1..12)", req.Month)
	}

	monthStart := fmt.Sprintf("%04d-%02d-01", req.Year, req.Month)
	lastDay := time.Date(req.Year, time.Month(req.Month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	monthEnd := fmt.Sprintf("%04d-%02d-%02d", req.Year, req.Month, lastDay)
	monthLabel := fmt.Sprintf("%s-%04d", time.Month(req.Month).String(), req.Year)

	excludedCategories, err := s.loadExcludedCategories()
	if err != nil {
		return models.MonthlyImportReport{}, err
	}
	excludedCatSet := make(map[string]bool, len(excludedCategories))
	for _, c := range excludedCategories {
		excludedCatSet[strings.ToLower(strings.TrimSpace(c))] = true
	}

	report := models.MonthlyImportReport{
		Year:               req.Year,
		Month:              req.Month,
		MonthLabel:         monthLabel,
		ExcludedCategories: excludedCategories,
		Rows:               make([]models.MonthlyImportAnnexureRow, 0),
		Summary:            make([]models.MonthlyImportSummaryRow, 0),
		GrandTotals:        make([]models.MonthlyImportCurrencyTotal, 0),
		MissingDate:        make([]models.MonthlyImportMissingDateShipment, 0),
		Excluded:           make([]models.MonthlyImportExcludedRow, 0),
	}

	candidates, err := s.loadMonthlyShipmentCandidates()
	if err != nil {
		return models.MonthlyImportReport{}, err
	}
	if len(candidates) == 0 {
		return report, nil
	}

	containersByShip, deliverySummaryByShip, err := s.loadMonthlyContainersByShipment()
	if err != nil {
		return models.MonthlyImportReport{}, err
	}

	type matchedShipment struct {
		candidate   monthlyShipmentCandidate
		arrivalDate string
	}
	var matched []matchedShipment

	for _, sh := range candidates {
		contSummary := deliverySummaryByShip[sh.ID]
		if !tally.IsShipmentDeliveryDone(sh.Status, sh.FactoryDeliveryDate, sh.DateOfDelivery, contSummary) {
			continue
		}

		arrivalDate, reason := resolveShipmentArrivalDate(sh, containersByShip[sh.ID])
		if arrivalDate == "" {
			report.MissingDate = append(report.MissingDate, models.MonthlyImportMissingDateShipment{
				ShipmentID:    sh.ID,
				SupplierID:    sh.SupplierID,
				SupplierName:  sh.SupplierName,
				InvoiceNumber: sh.InvoiceNumber,
				InvoiceDate:   sh.InvoiceDate,
				Status:        sh.Status,
				Reason:        reason,
			})
			continue
		}

		if arrivalDate < monthStart || arrivalDate > monthEnd {
			continue
		}
		matched = append(matched, matchedShipment{candidate: sh, arrivalDate: arrivalDate})
	}

	sort.Slice(report.MissingDate, func(i, j int) bool {
		a, b := report.MissingDate[i], report.MissingDate[j]
		if al, bl := strings.ToLower(a.SupplierName), strings.ToLower(b.SupplierName); al != bl {
			return al < bl
		}
		if a.InvoiceDate != b.InvoiceDate {
			return a.InvoiceDate < b.InvoiceDate
		}
		return a.InvoiceNumber < b.InvoiceNumber
	})

	if len(matched) == 0 {
		return report, nil
	}

	// Load suggestion fallbacks separately (no cartesian joins).
	matchedShipIDs := make([]string, len(matched))
	for i, m := range matched {
		matchedShipIDs[i] = m.candidate.ID
	}

	latestDescBySupplier, err := s.loadLatestSupplierReportDescriptions()
	if err != nil {
		return models.MonthlyImportReport{}, err
	}
	itemDescsByShip, err := s.loadDistinctItemDescriptionsByShipments(matchedShipIDs)
	if err != nil {
		return models.MonthlyImportReport{}, err
	}

	for _, m := range matched {
		sh := m.candidate
		saved := strings.TrimSpace(sh.ReportDescription)
		confirmed := saved != ""
		suggested := ""
		if !confirmed {
			if supDesc := strings.TrimSpace(latestDescBySupplier[sh.SupplierID]); supDesc != "" {
				suggested = supDesc
			} else if itemDesc := strings.TrimSpace(itemDescsByShip[sh.ID]); itemDesc != "" {
				suggested = itemDesc
			} else {
				suggested = strings.TrimSpace(sh.GoodsCategory)
			}
		}

		invDateNorm, ok := tryNormalizeDate(sh.InvoiceDate)
		if !ok {
			invDateNorm = strings.TrimSpace(sh.InvoiceDate)
		}

		catTrimmed := strings.TrimSpace(sh.GoodsCategory)
		isExcluded := false
		exclusionSource := ""
		exclusionReason := ""
		exclusionMode := "auto"

		if sh.PaymentReportExcluded.Valid && sh.PaymentReportExcluded.Int64 == 1 {
			isExcluded = true
			exclusionSource = "manual"
			exclusionReason = "Manually excluded"
			exclusionMode = "excluded"
		} else if sh.PaymentReportExcluded.Valid && sh.PaymentReportExcluded.Int64 == 0 {
			exclusionMode = "included"
		} else if excludedCatSet[strings.ToLower(catTrimmed)] {
			isExcluded = true
			exclusionSource = "category"
			exclusionReason = fmt.Sprintf("Category: %s", catTrimmed)
		}

		if isExcluded {
			displayDesc := saved
			if displayDesc == "" {
				displayDesc = suggested
			}
			report.Excluded = append(report.Excluded, models.MonthlyImportExcludedRow{
				ShipmentID:      sh.ID,
				SupplierID:      sh.SupplierID,
				SupplierName:    sh.SupplierName,
				GoodsCategory:   catTrimmed,
				Description:     displayDesc,
				InvoiceNumber:   strings.TrimSpace(sh.InvoiceNumber),
				InvoiceDate:     invDateNorm,
				FCValue:         round2(sh.InvoiceValue),
				Currency:        sh.InvoiceCurrency,
				ArrivalDate:     m.arrivalDate,
				ExclusionSource: exclusionSource,
				ExclusionReason: exclusionReason,
				IsFrozen:        sh.IsFrozen,
			})
			continue
		}

		if !confirmed {
			report.UnconfirmedCount++
		}

		report.Rows = append(report.Rows, models.MonthlyImportAnnexureRow{
			ShipmentID:           sh.ID,
			SupplierID:           sh.SupplierID,
			SupplierName:         sh.SupplierName,
			GoodsCategory:        catTrimmed,
			Description:          saved,
			SuggestedDescription: suggested,
			DescriptionConfirmed: confirmed,
			ExclusionMode:        exclusionMode,
			InvoiceNumber:        strings.TrimSpace(sh.InvoiceNumber),
			InvoiceDate:          invDateNorm,
			FCValue:              round2(sh.InvoiceValue),
			Currency:             sh.InvoiceCurrency,
			ArrivalDate:          m.arrivalDate,
			IsFrozen:             sh.IsFrozen,
		})
	}

	sort.Slice(report.Excluded, func(i, j int) bool {
		a, b := report.Excluded[i], report.Excluded[j]
		if al, bl := strings.ToLower(a.SupplierName), strings.ToLower(b.SupplierName); al != bl {
			return al < bl
		}
		if a.InvoiceDate != b.InvoiceDate {
			return a.InvoiceDate < b.InvoiceDate
		}
		return a.InvoiceNumber < b.InvoiceNumber
	})
	report.ExcludedCount = len(report.Excluded)

	sort.Slice(report.Rows, func(i, j int) bool {
		a, b := report.Rows[i], report.Rows[j]
		if al, bl := strings.ToLower(a.SupplierName), strings.ToLower(b.SupplierName); al != bl {
			return al < bl
		}
		if a.InvoiceDate != b.InvoiceDate {
			return a.InvoiceDate < b.InvoiceDate
		}
		if a.InvoiceNumber != b.InvoiceNumber {
			return a.InvoiceNumber < b.InvoiceNumber
		}
		return a.ShipmentID < b.ShipmentID
	})
	for i := range report.Rows {
		report.Rows[i].SrNo = i + 1
	}
	report.TotalInvoices = len(report.Rows)

	type summaryKey struct {
		supplierLower string
		currency      string
	}
	type summaryAcc struct {
		displayName string
		currency    string
		count       int
		total       float64
	}
	summaryMap := make(map[summaryKey]*summaryAcc)
	currencyMap := make(map[string]*models.MonthlyImportCurrencyTotal)

	for _, r := range report.Rows {
		sk := summaryKey{
			supplierLower: strings.ToLower(strings.TrimSpace(r.SupplierName)),
			currency:      r.Currency,
		}
		acc, ok := summaryMap[sk]
		if !ok {
			acc = &summaryAcc{displayName: r.SupplierName, currency: r.Currency}
			summaryMap[sk] = acc
		}
		acc.count++
		acc.total += r.FCValue

		ct, ok := currencyMap[r.Currency]
		if !ok {
			ct = &models.MonthlyImportCurrencyTotal{Currency: r.Currency}
			currencyMap[r.Currency] = ct
		}
		ct.InvoiceCount++
		ct.TotalFCValue += r.FCValue
	}

	for _, acc := range summaryMap {
		report.Summary = append(report.Summary, models.MonthlyImportSummaryRow{
			SupplierName: acc.displayName,
			Currency:     acc.currency,
			InvoiceCount: acc.count,
			TotalFCValue: round2(acc.total),
		})
	}
	sort.Slice(report.Summary, func(i, j int) bool {
		a, b := report.Summary[i], report.Summary[j]
		if al, bl := strings.ToLower(a.SupplierName), strings.ToLower(b.SupplierName); al != bl {
			return al < bl
		}
		return a.Currency < b.Currency
	})

	for _, ct := range currencyMap {
		ct.TotalFCValue = round2(ct.TotalFCValue)
		report.GrandTotals = append(report.GrandTotals, *ct)
	}
	sort.Slice(report.GrandTotals, func(i, j int) bool {
		pi, pj := currencySortRank(report.GrandTotals[i].Currency), currencySortRank(report.GrandTotals[j].Currency)
		if pi != pj {
			return pi < pj
		}
		return report.GrandTotals[i].Currency < report.GrandTotals[j].Currency
	})

	return report, nil
}

// UpdateShipmentReportDescription persists shipments.report_description (allowed even on frozen shipments)
// and records an immutable audit trail entry.
func (s *Service) UpdateShipmentReportDescription(req models.UpdateReportDescriptionRequest) (models.UpdateReportDescriptionResult, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.UpdateReportDescriptionResult{}, err
	}

	shipmentID := strings.TrimSpace(req.ShipmentID)
	if shipmentID == "" {
		return models.UpdateReportDescriptionResult{}, errors.New("shipmentId is required")
	}

	var prevDesc string
	err = s.db.QueryRow(`
		SELECT COALESCE(report_description, '')
		FROM shipments
		WHERE id = ? AND deleted_at IS NULL`, shipmentID,
	).Scan(&prevDesc)
	if errors.Is(err, sql.ErrNoRows) {
		return models.UpdateReportDescriptionResult{}, fmt.Errorf("shipment %q not found", shipmentID)
	}
	if err != nil {
		return models.UpdateReportDescriptionResult{}, fmt.Errorf("load shipment %s: %w", shipmentID, err)
	}

	trimmed := strings.TrimSpace(req.Description)
	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")

	if _, err := s.db.Exec(`
		UPDATE shipments
		SET report_description = NULLIF(?, ''), updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		trimmed, nowUTC, shipmentID,
	); err != nil {
		return models.UpdateReportDescriptionResult{}, fmt.Errorf("update report_description for %s: %w", shipmentID, err)
	}

	if s.audit != nil {
		_ = s.audit.RecordTableAudit(
			"shipments",
			shipmentID,
			"UPDATE",
			sess.UserID,
			map[string]any{"reportDescription": prevDesc},
			map[string]any{"reportDescription": trimmed},
			nil,
		)
	}

	return models.UpdateReportDescriptionResult{
		ShipmentID:           shipmentID,
		Description:          trimmed,
		DescriptionConfirmed: trimmed != "",
	}, nil
}

// GetMonthlyImportExcludedCategories returns the configured goods categories auto-excluded from payment approval reports.
func (s *Service) GetMonthlyImportExcludedCategories() ([]string, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return nil, err
	}
	return s.loadExcludedCategories()
}

// SetMonthlyImportExcludedCategories persists the list of goods categories auto-excluded from payment approval reports.
func (s *Service) SetMonthlyImportExcludedCategories(categories []string) ([]string, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return nil, err
	}

	prev, _ := s.loadExcludedCategories()
	normalized := normalizeCategoryList(categories)
	blob, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("marshal excluded categories: %w", err)
	}
	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")

	if _, err := s.db.Exec(`
		INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		monthlyImportExcludedCategoriesKey, string(blob), nowUTC,
	); err != nil {
		return nil, fmt.Errorf("save excluded categories: %w", err)
	}

	if s.audit != nil {
		_ = s.audit.RecordTableAudit("app_settings", monthlyImportExcludedCategoriesKey, "UPDATE", sess.UserID, prev, normalized, nil)
	}
	return normalized, nil
}

// SetShipmentPaymentReportExclusion sets or clears a shipment's manual exclusion override (allowed on frozen shipments).
func (s *Service) SetShipmentPaymentReportExclusion(req models.SetShipmentPaymentReportExclusionRequest) (models.SetShipmentPaymentReportExclusionResult, error) {
	sess, err := s.sec.RequirePermission(security.PermDataWrite)
	if err != nil {
		return models.SetShipmentPaymentReportExclusionResult{}, err
	}

	shipmentID := strings.TrimSpace(req.ShipmentID)
	if shipmentID == "" {
		return models.SetShipmentPaymentReportExclusionResult{}, errors.New("shipmentId is required")
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "exclude" && mode != "include" && mode != "auto" {
		return models.SetShipmentPaymentReportExclusionResult{}, fmt.Errorf("invalid exclusion mode %q (expected exclude, include, or auto)", req.Mode)
	}

	var goodsCat string
	var prevVal sql.NullInt64
	err = s.db.QueryRow(`
		SELECT COALESCE(goods_category, ''), payment_report_excluded
		FROM shipments
		WHERE id = ? AND deleted_at IS NULL`, shipmentID,
	).Scan(&goodsCat, &prevVal)
	if errors.Is(err, sql.ErrNoRows) {
		return models.SetShipmentPaymentReportExclusionResult{}, fmt.Errorf("shipment %q not found", shipmentID)
	}
	if err != nil {
		return models.SetShipmentPaymentReportExclusionResult{}, fmt.Errorf("load shipment %s: %w", shipmentID, err)
	}

	excludedCategories, err := s.loadExcludedCategories()
	if err != nil {
		return models.SetShipmentPaymentReportExclusionResult{}, err
	}
	catExcluded := false
	catLower := strings.ToLower(strings.TrimSpace(goodsCat))
	for _, c := range excludedCategories {
		if strings.ToLower(strings.TrimSpace(c)) == catLower {
			catExcluded = true
			break
		}
	}

	var dbVal any
	excludedResult := false
	switch mode {
	case "exclude":
		dbVal = 1
		excludedResult = true
	case "include":
		if catExcluded {
			dbVal = 0
		} else {
			dbVal = nil
		}
		excludedResult = false
	case "auto":
		dbVal = nil
		excludedResult = catExcluded
	}

	nowUTC := time.Now().UTC().Format("2006-01-02 15:04:05")
	if _, err := s.db.Exec(`
		UPDATE shipments
		SET payment_report_excluded = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		dbVal, nowUTC, shipmentID,
	); err != nil {
		return models.SetShipmentPaymentReportExclusionResult{}, fmt.Errorf("update payment_report_excluded for %s: %w", shipmentID, err)
	}

	if s.audit != nil {
		var prevAny any
		if prevVal.Valid {
			prevAny = prevVal.Int64
		}
		_ = s.audit.RecordTableAudit(
			"shipments",
			shipmentID,
			"UPDATE",
			sess.UserID,
			map[string]any{"paymentReportExcluded": prevAny},
			map[string]any{"paymentReportExcluded": dbVal, "mode": mode},
			nil,
		)
	}

	return models.SetShipmentPaymentReportExclusionResult{
		ShipmentID: shipmentID,
		Mode:       mode,
		Excluded:   excludedResult,
	}, nil
}

func (s *Service) loadExcludedCategories() ([]string, error) {
	var raw string
	err := s.db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, monthlyImportExcludedCategoriesKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		out := make([]string, len(defaultMonthlyImportExcludedCategories))
		copy(out, defaultMonthlyImportExcludedCategories)
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load excluded categories: %w", err)
	}
	var parsed []string
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		out := make([]string, len(defaultMonthlyImportExcludedCategories))
		copy(out, defaultMonthlyImportExcludedCategories)
		return out, nil
	}
	return normalizeCategoryList(parsed), nil
}

func normalizeCategoryList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, raw := range in {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

func (s *Service) loadMonthlyShipmentCandidates() ([]monthlyShipmentCandidate, error) {
	rows, err := s.db.Query(`
		SELECT s.id,
		       COALESCE(s.supplier_id, ''),
		       COALESCE(NULLIF(TRIM(sup.short_name), ''), TRIM(sup.supplier_name), ''),
		       COALESCE(s.invoice_number, ''),
		       COALESCE(s.invoice_date, ''),
		       COALESCE(s.goods_category, ''),
		       COALESCE(s.report_description, ''),
		       s.payment_report_excluded,
		       COALESCE(s.invoice_value, 0),
		       UPPER(TRIM(COALESCE(s.invoice_currency, ''))),
		       COALESCE(s.status, ''),
		       COALESCE(s.date_of_delivery, ''),
		       COALESCE(s.factory_delivery_date, ''),
		       COALESCE(s.is_frozen, 0)
		FROM shipments s
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE s.deleted_at IS NULL
		  AND LOWER(TRIM(COALESCE(s.status, ''))) != 'cancelled'`)
	if err != nil {
		return nil, fmt.Errorf("query shipments for monthly report: %w", err)
	}
	defer rows.Close()

	var out []monthlyShipmentCandidate
	for rows.Next() {
		var c monthlyShipmentCandidate
		var frozenInt int
		if err := rows.Scan(
			&c.ID, &c.SupplierID, &c.SupplierName, &c.InvoiceNumber, &c.InvoiceDate,
			&c.GoodsCategory, &c.ReportDescription, &c.PaymentReportExcluded, &c.InvoiceValue, &c.InvoiceCurrency,
			&c.Status, &c.DateOfDelivery, &c.FactoryDeliveryDate, &frozenInt,
		); err != nil {
			return nil, fmt.Errorf("scan shipment candidate: %w", err)
		}
		c.IsFrozen = frozenInt != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Service) loadMonthlyContainersByShipment() (map[string][]monthlyContainerInfo, map[string]tally.ContainerDeliverySummary, error) {
	rows, err := s.db.Query(`
		SELECT shipment_id,
		       UPPER(TRIM(COALESCE(route_type, ''))),
		       UPPER(TRIM(COALESCE(delivery_status, ''))),
		       COALESCE(gate_in_date, ''),
		       COALESCE(date_of_delivery, '')
		FROM shipment_containers
		WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, nil, fmt.Errorf("query containers for monthly report: %w", err)
	}
	defer rows.Close()

	byShip := make(map[string][]monthlyContainerInfo)
	summaries := make(map[string]tally.ContainerDeliverySummary)

	for rows.Next() {
		var c monthlyContainerInfo
		if err := rows.Scan(&c.ShipmentID, &c.RouteType, &c.DeliveryStatus, &c.GateInDate, &c.DateOfDelivery); err != nil {
			return nil, nil, fmt.Errorf("scan container for monthly report: %w", err)
		}
		byShip[c.ShipmentID] = append(byShip[c.ShipmentID], c)
		sum := summaries[c.ShipmentID]
		sum.Total++
		switch c.DeliveryStatus {
		case "DELIVERED":
			sum.Delivered++
		case "IN_WAREHOUSE":
			sum.InWarehouse++
		}
		summaries[c.ShipmentID] = sum
	}
	return byShip, summaries, rows.Err()
}

func (s *Service) loadLatestSupplierReportDescriptions() (map[string]string, error) {
	rows, err := s.db.Query(`
		SELECT supplier_id, TRIM(report_description)
		FROM shipments
		WHERE deleted_at IS NULL
		  AND TRIM(COALESCE(report_description, '')) != ''
		ORDER BY COALESCE(updated_at, '') DESC, invoice_date DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("query latest supplier descriptions: %w", err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var supID, desc string
		if err := rows.Scan(&supID, &desc); err != nil {
			return nil, err
		}
		if _, exists := out[supID]; !exists && desc != "" {
			out[supID] = desc
		}
	}
	return out, rows.Err()
}

func (s *Service) loadDistinctItemDescriptionsByShipments(shipmentIDs []string) (map[string]string, error) {
	out := make(map[string]string)
	if len(shipmentIDs) == 0 {
		return out, nil
	}

	const chunkSize = 400
	perShipLists := make(map[string][]string)
	seenPerShip := make(map[string]map[string]bool)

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
			SELECT inv.shipment_id, TRIM(COALESCE(i.item_description, ''))
			FROM invoices inv
			JOIN invoice_line_items ili ON ili.invoice_id = inv.id AND ili.deleted_at IS NULL
			JOIN items i ON i.id = ili.item_id AND i.deleted_at IS NULL
			WHERE inv.deleted_at IS NULL
			  AND inv.shipment_id IN (%s)
			ORDER BY inv.id ASC, ili.id ASC`, strings.Join(placeholders, ","))

		rows, err := s.db.Query(q, args...)
		if err != nil {
			return nil, fmt.Errorf("query item descriptions: %w", err)
		}
		for rows.Next() {
			var shipID, desc string
			if err := rows.Scan(&shipID, &desc); err != nil {
				rows.Close()
				return nil, err
			}
			if desc == "" {
				continue
			}
			if len(perShipLists[shipID]) >= 3 {
				continue
			}
			if seenPerShip[shipID] == nil {
				seenPerShip[shipID] = make(map[string]bool)
			}
			key := strings.ToLower(desc)
			if seenPerShip[shipID][key] {
				continue
			}
			seenPerShip[shipID][key] = true
			perShipLists[shipID] = append(perShipLists[shipID], desc)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}

	for shipID, list := range perShipLists {
		out[shipID] = strings.Join(list, ", ")
	}
	return out, nil
}

func isWarehouseReceiptContainer(c monthlyContainerInfo) bool {
	return c.RouteType == "WAREHOUSE" && strings.TrimSpace(c.GateInDate) != ""
}

func resolveShipmentArrivalDate(sh monthlyShipmentCandidate, containers []monthlyContainerInfo) (string, string) {
	hasWarehouseReceipt := false
	for _, c := range containers {
		if isWarehouseReceiptContainer(c) {
			hasWarehouseReceipt = true
			break
		}
	}

	if hasWarehouseReceipt {
		maxDate := ""
		for _, c := range containers {
			raw := c.DateOfDelivery
			if isWarehouseReceiptContainer(c) {
				raw = c.GateInDate
			}
			norm, ok := tryNormalizeDate(raw)
			if !ok {
				return "", "One or more containers lack a usable warehouse gate-in or delivery date"
			}
			if norm > maxDate {
				maxDate = norm
			}
		}
		if maxDate == "" {
			return "", "Arrived warehouse shipment has no usable receipt date"
		}
		return maxDate, ""
	}

	if d, ok := tryNormalizeDate(sh.DateOfDelivery); ok {
		return d, ""
	}
	if d, ok := tryNormalizeDate(sh.FactoryDeliveryDate); ok {
		return d, ""
	}
	maxContainerDelivery := ""
	for _, c := range containers {
		if d, ok := tryNormalizeDate(c.DateOfDelivery); ok {
			if d > maxContainerDelivery {
				maxContainerDelivery = d
			}
		}
	}
	if maxContainerDelivery != "" {
		return maxContainerDelivery, ""
	}
	return "", "Arrived shipment has no valid delivery date"
}

func tryNormalizeDate(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	norm, err := validation.NormalizeDate(trimmed)
	if err != nil || norm == "" {
		return "", false
	}
	return norm, true
}

func currencySortRank(curr string) int {
	switch strings.ToUpper(strings.TrimSpace(curr)) {
	case "KRW":
		return 0
	case "USD":
		return 1
	case "EUR", "EURO":
		return 2
	default:
		return 3
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
