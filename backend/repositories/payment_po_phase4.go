package repositories

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/validation"
)

func (r *PaymentPORepository) lookupShipmentBOERate(shipmentID string) (float64, string) {
	sid := strings.TrimSpace(shipmentID)
	if sid == "" {
		return 0, ""
	}
	var boeRate float64
	var boeNumber string
	err := r.db.QueryRow(`
		SELECT
			COALESCE(
				NULLIF(CAST(json_extract(bc.calculation_result_json, '$.exchangeRate') AS REAL), 0),
				NULLIF(CAST(json_extract(bc.form_values_json, '$.exchangeRate') AS REAL), 0),
				0.0
			),
			COALESCE(bd.be_number, '')
		FROM shipments s
		LEFT JOIN boe_calculations bc ON bc.shipment_id = s.id AND bc.deleted_at IS NULL
		LEFT JOIN boe_details bd ON bd.id = COALESCE(NULLIF(bc.boe_id, ''), s.boe_id) AND bd.deleted_at IS NULL
		WHERE s.id = ? AND s.deleted_at IS NULL
		ORDER BY bc.created_at DESC
		LIMIT 1`, sid).Scan(&boeRate, &boeNumber)
	if err != nil {
		return 0, ""
	}
	return boeRate, strings.TrimSpace(boeNumber)
}

// GetPaymentForexAnalysis computes realized FX gain/loss for a payment's invoice allocations against BOE booking rates.
func (r *PaymentPORepository) GetPaymentForexAnalysis(paymentID string) (*models.PaymentForexAnalysis, error) {
	pay, err := r.GetPaymentByID(paymentID)
	if err != nil {
		return nil, err
	}

	cur := normalizePaymentCurrency(pay.Currency)
	analysis := &models.PaymentForexAnalysis{
		PaymentID:       pay.ID,
		VoucherNumber:   pay.VoucherNumber,
		PaymentDate:     pay.PaymentDate,
		SupplierID:      pay.SupplierID,
		SupplierName:    pay.SupplierName,
		Currency:        cur,
		Status:          pay.Status,
		PaymentBankRate: pay.ExchangeRate,
		Allocations:     make([]models.PaymentForexAllocation, 0, len(pay.Allocations)),
	}

	isRatedNonINR := cur != "INR" && pay.INREquivalent != nil && pay.ExchangeRate > 0

	for _, alloc := range pay.Allocations {
		isPOAdvance := strings.TrimSpace(alloc.POMilestoneID) != "" ||
			(strings.TrimSpace(alloc.POID) != "" && strings.TrimSpace(alloc.InvoiceID) == "" && strings.TrimSpace(alloc.ShipmentID) == "")
		allocType := "INVOICE"
		if isPOAdvance {
			allocType = "PO_ADVANCE"
		}
		docNo := strings.TrimSpace(alloc.InvoiceNumber)
		if docNo == "" {
			docNo = strings.TrimSpace(alloc.PONumber)
		}
		if docNo == "" {
			docNo = allocType
		}

		item := models.PaymentForexAllocation{
			AllocationID:    alloc.ID,
			AllocationType:  allocType,
			ShipmentID:      alloc.ShipmentID,
			InvoiceID:       alloc.InvoiceID,
			DocumentNumber:  docNo,
			Currency:        cur,
			NetPaidFC:       round2(alloc.NetPaidAmount),
			PaymentBankRate: pay.ExchangeRate,
		}

		if cur == "INR" || isPOAdvance || alloc.NetPaidAmount <= 0 {
			item.Status = "NOT_APPLICABLE"
			analysis.Allocations = append(analysis.Allocations, item)
			continue
		}

		if !isRatedNonINR {
			item.Status = "UNRATED"
			analysis.Allocations = append(analysis.Allocations, item)
			continue
		}

		paidINR := round2(alloc.NetPaidAmount * pay.ExchangeRate)
		item.PaidINR = paidINR
		analysis.TotalPaidFC = round2(analysis.TotalPaidFC + alloc.NetPaidAmount)

		boeRate, boeNo := r.lookupShipmentBOERate(alloc.ShipmentID)
		item.BOENumber = boeNo
		item.BOEBookingRate = boeRate

		if boeRate <= 0 {
			item.Status = "NO_BOE_RATE"
			analysis.MissingBOERateCount++
			analysis.Allocations = append(analysis.Allocations, item)
			continue
		}

		bookedINR := round2(alloc.NetPaidAmount * boeRate)
		diff := round2(bookedINR - paidINR)
		item.BookedINR = bookedINR
		item.RealizedForexDiff = diff
		if diff > 0.005 {
			item.Status = "GAIN"
			analysis.GainINR = round2(analysis.GainINR + diff)
		} else if diff < -0.005 {
			item.Status = "LOSS"
			analysis.LossINR = round2(analysis.LossINR + math.Abs(diff))
		} else {
			item.Status = "PAR"
		}

		analysis.TotalBookedINR = round2(analysis.TotalBookedINR + bookedINR)
		analysis.TotalPaidINR = round2(analysis.TotalPaidINR + paidINR)
		analysis.NetForexDiff = round2(analysis.NetForexDiff + diff)
		analysis.Allocations = append(analysis.Allocations, item)
	}

	return analysis, nil
}

// GetForexGainLossReport aggregates realized FX gain/loss across processed non-INR payment vouchers.
func (r *PaymentPORepository) GetForexGainLossReport(req models.PaymentPageRequest) (*models.ForexGainLossReport, error) {
	where := []string{
		"p.deleted_at IS NULL",
		"p.status = 'PROCESSED'",
		"UPPER(COALESCE(p.currency, '')) <> 'INR'",
		"p.inr_equivalent IS NOT NULL",
		"p.exchange_rate > 0",
		"p.payment_type <> 'ADVANCE_ADJUSTMENT'",
	}
	var args []any

	if sup := strings.TrimSpace(req.SupplierID); sup != "" && sup != "all" {
		where = append(where, "p.supplier_id = ?")
		args = append(args, sup)
	}
	if cur := strings.TrimSpace(req.Currency); cur != "" && !strings.EqualFold(cur, "all") {
		norm := normalizePaymentCurrency(cur)
		if norm == "EUR" {
			where = append(where, "UPPER(p.currency) IN ('EUR', 'EURO')")
		} else {
			where = append(where, "UPPER(p.currency) = ?")
			args = append(args, norm)
		}
	}
	if sd := strings.TrimSpace(req.StartDate); sd != "" {
		where = append(where, "p.payment_date >= ?")
		args = append(args, sd)
	}
	if ed := strings.TrimSpace(req.EndDate); ed != "" {
		where = append(where, "p.payment_date <= ?")
		args = append(args, ed)
	}
	if q := strings.TrimSpace(req.Search); q != "" {
		like := "%" + q + "%"
		where = append(where, "(p.voucher_number LIKE ? OR p.reference_number LIKE ? OR COALESCE(s.supplier_name, '') LIKE ?)")
		args = append(args, like, like, like)
	}

	query := fmt.Sprintf(`
		SELECT p.id
		FROM payments p
		LEFT JOIN suppliers s ON s.id = p.supplier_id
		WHERE %s
		ORDER BY p.payment_date DESC, p.created_at DESC`, strings.Join(where, " AND "))

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query forex gain/loss payments: %w", err)
	}
	var paymentIDs []string
	for rows.Next() {
		var id string
		if sErr := rows.Scan(&id); sErr == nil && id != "" {
			paymentIDs = append(paymentIDs, id)
		}
	}
	rows.Close()

	report := &models.ForexGainLossReport{
		Vouchers: make([]models.PaymentForexAnalysis, 0),
	}

	for _, pid := range paymentIDs {
		a, aErr := r.GetPaymentForexAnalysis(pid)
		if aErr != nil || a == nil {
			continue
		}
		hasInvoiceAlloc := false
		hasBOERate := false
		for _, al := range a.Allocations {
			if al.AllocationType != "PO_ADVANCE" && al.Status != "NOT_APPLICABLE" {
				hasInvoiceAlloc = true
			}
			if al.Status == "GAIN" || al.Status == "LOSS" || al.Status == "PAR" {
				hasBOERate = true
			}
		}
		if !hasInvoiceAlloc {
			continue
		}
		report.VoucherCount++
		if hasBOERate {
			report.RatedWithBOECount++
		}
		report.MissingBOERateCount += a.MissingBOERateCount
		report.TotalBookedINR = round2(report.TotalBookedINR + a.TotalBookedINR)
		report.TotalPaidINR = round2(report.TotalPaidINR + a.TotalPaidINR)
		report.TotalGainINR = round2(report.TotalGainINR + a.GainINR)
		report.TotalLossINR = round2(report.TotalLossINR + a.LossINR)
		report.NetForexDiff = round2(report.NetForexDiff + a.NetForexDiff)
		report.Vouchers = append(report.Vouchers, *a)
	}

	return report, nil
}

// UpdateShipmentContractDueDate updates supplier contract due date and AD bank extended due date (Oct 2026 FEMA rules).
func (r *PaymentPORepository) UpdateShipmentContractDueDate(in models.UpdateShipmentDueDateInput) error {
	sid := strings.TrimSpace(in.ShipmentID)
	if sid == "" {
		return errors.New("shipmentId is required")
	}

	var contractDue sql.NullString
	if raw := strings.TrimSpace(in.ContractDueDate); raw != "" {
		norm, err := validation.NormalizeDate(raw)
		if err != nil || norm == "" {
			return fmt.Errorf("invalid contractDueDate %q", raw)
		}
		contractDue = sql.NullString{String: norm, Valid: true}
	}

	var bankExtDue sql.NullString
	if raw := strings.TrimSpace(in.BankExtendedDueDate); raw != "" {
		norm, err := validation.NormalizeDate(raw)
		if err != nil || norm == "" {
			return fmt.Errorf("invalid bankExtendedDueDate %q", raw)
		}
		bankExtDue = sql.NullString{String: norm, Valid: true}
	}

	res, err := r.db.Exec(`
		UPDATE shipments
		SET contract_due_date = ?, bank_extended_due_date = ?, fema_extension_remarks = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND deleted_at IS NULL`,
		contractDue, bankExtDue, strings.TrimSpace(in.FEMAExtensionRemarks), sid,
	)
	if err != nil {
		return fmt.Errorf("update shipment contract due date: %w", err)
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return fmt.Errorf("shipment %q not found", sid)
	}
	return nil
}

// GetFEMAPaymentAgingMonitor evaluates unpaid import invoices against contract/AD-bank due dates and tracks open PO advances.
func (r *PaymentPORepository) GetFEMAPaymentAgingMonitor(asOfDate string) (*models.FEMAAgingMonitorReport, error) {
	refDateStr := strings.TrimSpace(asOfDate)
	if refDateStr == "" {
		refDateStr = time.Now().UTC().Format("2006-01-02")
	}
	refTime, err := time.Parse("2006-01-02", refDateStr)
	if err != nil {
		refDateStr = time.Now().UTC().Format("2006-01-02")
		refTime, _ = time.Parse("2006-01-02", refDateStr)
	}

	excludedCats, err := LoadPaymentExcludedCategories(r.db)
	if err != nil {
		return nil, err
	}
	excludedCatSet := BuildPaymentExcludedCategorySet(excludedCats)

	report := &models.FEMAAgingMonitorReport{
		AsOfDate:     refDateStr,
		Invoices:     make([]models.FEMAInvoiceAgingItem, 0),
		OpenAdvances: make([]models.FEMAOpenAdvanceItem, 0),
	}

	rows, err := r.db.Query(`
		SELECT
			s.id,
			COALESCE(inv.id, ''),
			COALESCE(s.invoice_number, ''),
			COALESCE(s.invoice_date, ''),
			s.supplier_id,
			COALESCE(sup.supplier_name, ''),
			COALESCE(s.invoice_currency, 'USD'),
			COALESCE(s.invoice_value, 0.0),
			COALESCE(bd.be_number, ''),
			COALESCE(s.bl_awb_number, ''),
			COALESCE(s.status, ''),
			COALESCE(sup.default_payment_terms_days, 30),
			COALESCE(s.contract_due_date, ''),
			COALESCE(s.bank_extended_due_date, ''),
			COALESCE(s.fema_extension_remarks, ''),
			COALESCE(s.goods_category, ''),
			s.payment_report_excluded,
			COALESCE((
				SELECT SUM(pa.advance_adjusted + pa.deductions + pa.net_paid_amount)
				FROM payment_allocations pa
				JOIN payments p ON p.id = pa.payment_id
				WHERE p.deleted_at IS NULL
				  AND p.status IN ('DRAFT', 'PROCESSED')
				  AND COALESCE(pa.po_milestone_id, '') = ''
				  AND (
					(COALESCE(inv.id, '') <> '' AND pa.invoice_id = inv.id)
					OR pa.shipment_id = s.id
				  )
			), 0.0) AS paid_amt
		FROM shipments s
		LEFT JOIN invoices inv ON inv.shipment_id = s.id AND inv.deleted_at IS NULL
		LEFT JOIN boe_details bd ON bd.id = s.boe_id AND bd.deleted_at IS NULL
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		WHERE s.deleted_at IS NULL
		  AND COALESCE(s.invoice_value, 0.0) > 0.01
		  AND LOWER(TRIM(COALESCE(s.status, ''))) <> 'cancelled'`)
	if err != nil {
		return nil, fmt.Errorf("query FEMA invoice aging: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var item models.FEMAInvoiceAgingItem
		var goodsCategory string
		var paymentReportExcluded sql.NullInt64
		if sErr := rows.Scan(
			&item.ShipmentID, &item.InvoiceID, &item.InvoiceNumber, &item.InvoiceDate,
			&item.SupplierID, &item.SupplierName, &item.Currency, &item.InvoiceValue,
			&item.BOENumber, &item.BLAWBNumber, &item.ShipmentStatus,
			&item.DefaultTermsDays, &item.ContractDueDate, &item.BankExtendedDueDate,
			&item.FEMAExtensionRemarks, &goodsCategory, &paymentReportExcluded, &item.PaidAmount,
		); sErr != nil {
			continue
		}
		if excluded, _, _, _ := EvaluateShipmentPaymentExclusion(goodsCategory, paymentReportExcluded, excludedCatSet); excluded {
			continue
		}
		item.Currency = normalizePaymentCurrency(item.Currency)
		item.InvoiceValue = round2(item.InvoiceValue)
		item.PaidAmount = round2(item.PaidAmount)
		item.PendingAmount = round2(math.Max(0, item.InvoiceValue-item.PaidAmount))
		if item.PendingAmount <= 0.01 {
			continue
		}
		if item.DefaultTermsDays <= 0 {
			item.DefaultTermsDays = 30
		}

		switch {
		case strings.TrimSpace(item.BankExtendedDueDate) != "":
			item.EffectiveDueDate = strings.TrimSpace(item.BankExtendedDueDate)
			item.DueDateSource = "BANK_EXTENSION"
		case strings.TrimSpace(item.ContractDueDate) != "":
			item.EffectiveDueDate = strings.TrimSpace(item.ContractDueDate)
			item.DueDateSource = "CONTRACT"
		default:
			item.DueDateSource = "SUPPLIER_TERMS"
			if normInv, nErr := validation.NormalizeDate(item.InvoiceDate); nErr == nil && normInv != "" {
				if tInv, pErr := time.Parse("2006-01-02", normInv); pErr == nil {
					item.EffectiveDueDate = tInv.AddDate(0, 0, item.DefaultTermsDays).Format("2006-01-02")
				}
			}
			if item.EffectiveDueDate == "" {
				item.EffectiveDueDate = refDateStr
			}
		}

		if tDue, pErr := time.Parse("2006-01-02", item.EffectiveDueDate); pErr == nil {
			item.DaysUntilDue = int(math.Round(tDue.Sub(refTime).Hours() / 24.0))
		}
		switch {
		case item.DaysUntilDue < 0:
			item.AgingBucket = "OVERDUE"
			report.OverdueInvoiceCount++
		case item.DaysUntilDue <= 15:
			item.AgingBucket = "DUE_SOON"
			report.DueSoonInvoiceCount++
		default:
			item.AgingBucket = "ON_TRACK"
			report.OnTrackInvoiceCount++
		}
		report.Invoices = append(report.Invoices, item)
	}

	sort.Slice(report.Invoices, func(i, j int) bool {
		if report.Invoices[i].DaysUntilDue != report.Invoices[j].DaysUntilDue {
			return report.Invoices[i].DaysUntilDue < report.Invoices[j].DaysUntilDue
		}
		return report.Invoices[i].InvoiceNumber < report.Invoices[j].InvoiceNumber
	})

	// Open PO Advances awaiting commercial invoice / adjustment
	advRows, err := r.db.Query(`
		SELECT
			p.id,
			p.voucher_number,
			p.payment_date,
			p.supplier_id,
			COALESCE(sup.supplier_name, ''),
			po.id,
			po.po_number,
			p.currency,
			SUM(pa.net_paid_amount) AS adv_paid,
			COALESCE(NULLIF(cba.bank_name, ''), NULLIF(p.bank_name, ''), ''),
			COALESCE(po.expected_delivery_date, ''),
			EXISTS(SELECT 1 FROM shipments s WHERE s.po_id = po.id AND s.deleted_at IS NULL) AS has_shp,
			EXISTS(SELECT 1 FROM shipments s LEFT JOIN boe_details bd ON bd.id = s.boe_id WHERE s.po_id = po.id AND s.deleted_at IS NULL AND COALESCE(bd.be_number, '') <> '') AS has_boe,
			COALESCE((
				SELECT SUM(pa2.advance_adjusted)
				FROM payment_allocations pa2
				JOIN payments p2 ON p2.id = pa2.payment_id
				LEFT JOIN invoices inv2 ON inv2.id = pa2.invoice_id
				LEFT JOIN shipments s2 ON s2.id = COALESCE(NULLIF(pa2.shipment_id, ''), inv2.shipment_id)
				WHERE p2.deleted_at IS NULL
				  AND p2.status IN ('DRAFT', 'PROCESSED')
				  AND COALESCE(pa2.po_milestone_id, '') = ''
				  AND COALESCE(NULLIF(pa2.po_id, ''), NULLIF(inv2.po_id, ''), s2.po_id) = po.id
			), 0.0) AS adv_adj
		FROM payment_allocations pa
		JOIN payments p ON p.id = pa.payment_id
		JOIN purchase_orders po ON po.id = pa.po_id
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		LEFT JOIN company_bank_accounts cba ON cba.id = p.bank_account_id
		WHERE p.deleted_at IS NULL
		  AND p.status = 'PROCESSED'
		  AND (COALESCE(pa.po_milestone_id, '') <> '' OR (COALESCE(pa.po_id, '') <> '' AND COALESCE(pa.invoice_id, '') = '' AND COALESCE(pa.shipment_id, '') = ''))
		  AND po.deleted_at IS NULL
		GROUP BY p.id, po.id
		ORDER BY p.payment_date ASC`)
	if err == nil {
		defer advRows.Close()
		for advRows.Next() {
			var adv models.FEMAOpenAdvanceItem
			var hasShp, hasBOE int
			if sErr := advRows.Scan(
				&adv.PaymentID, &adv.VoucherNumber, &adv.PaymentDate,
				&adv.SupplierID, &adv.SupplierName, &adv.POID, &adv.PONumber,
				&adv.Currency, &adv.AdvancePaid, &adv.ADBankName, &adv.ExpectedDeliveryDate,
				&hasShp, &hasBOE, &adv.AdvanceAdjusted,
			); sErr != nil {
				continue
			}
			adv.Currency = normalizePaymentCurrency(adv.Currency)
			adv.AdvancePaid = round2(adv.AdvancePaid)
			adv.AdvanceAdjusted = round2(adv.AdvanceAdjusted)
			adv.UnadjustedAdvance = round2(math.Max(0, adv.AdvancePaid-adv.AdvanceAdjusted))
			if adv.UnadjustedAdvance <= 0.01 {
				continue
			}
			adv.HasLinkedShipment = hasShp == 1
			adv.HasBOE = hasBOE == 1
			if normPay, nErr := validation.NormalizeDate(adv.PaymentDate); nErr == nil && normPay != "" {
				if tPay, pErr := time.Parse("2006-01-02", normPay); pErr == nil {
					adv.DaysSinceAdvance = int(math.Round(refTime.Sub(tPay).Hours() / 24.0))
					if adv.DaysSinceAdvance < 0 {
						adv.DaysSinceAdvance = 0
					}
				}
			}
			report.OpenAdvances = append(report.OpenAdvances, adv)
		}
	}
	report.OpenAdvanceCount = len(report.OpenAdvances)
	return report, nil
}
