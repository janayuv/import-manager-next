package tally

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/validation"
)

type paymentRowForTally struct {
	ID                string
	VoucherNumber     string
	PaymentDate       string
	SupplierID        string
	SupplierName      string
	PaymentType       string
	PaymentMode       string
	Currency          string
	ExchangeRate      float64
	TotalAmount       float64
	INREquivalent     sql.NullFloat64
	BankAccountID     string
	BankName          string
	BankChargesAmount float64
	ReferenceNumber   string
	Status            string
}

type paymentAllocForTally struct {
	AllocationType string
	ShipmentID     string
	InvoiceID      string
	POID           string
	NetPaidAmount  float64
	DocNumber      string
}

func buildPaymentVoucherPreview(
	db *sql.DB,
	companyID string,
	settings models.TallySettings,
	paymentID string,
	overrides *models.TallyPaymentPushRequest,
) (models.TallyPaymentPreviewBundle, error) {
	pid := strings.TrimSpace(paymentID)
	if pid == "" {
		return models.TallyPaymentPreviewBundle{}, errors.New("paymentId is required")
	}

	var p paymentRowForTally
	var bankAcctLedger string
	err := db.QueryRow(`
		SELECT
			p.id, p.voucher_number, p.payment_date, p.supplier_id,
			COALESCE(sup.supplier_name, ''), p.payment_type, p.payment_mode,
			UPPER(COALESCE(p.currency, 'USD')), COALESCE(p.exchange_rate, 1.0),
			COALESCE(p.total_amount, 0.0), p.inr_equivalent,
			COALESCE(p.bank_account_id, ''),
			COALESCE(NULLIF(cba.bank_name, ''), NULLIF(p.bank_name, ''), ''),
			COALESCE(p.bank_charges_amount, 0.0),
			COALESCE(p.reference_number, ''),
			p.status,
			COALESCE(cba.tally_ledger_name, '')
		FROM payments p
		LEFT JOIN suppliers sup ON sup.id = p.supplier_id
		LEFT JOIN company_bank_accounts cba ON cba.id = p.bank_account_id
		WHERE p.id = ? AND p.deleted_at IS NULL`, pid).Scan(
		&p.ID, &p.VoucherNumber, &p.PaymentDate, &p.SupplierID,
		&p.SupplierName, &p.PaymentType, &p.PaymentMode,
		&p.Currency, &p.ExchangeRate,
		&p.TotalAmount, &p.INREquivalent,
		&p.BankAccountID, &p.BankName,
		&p.BankChargesAmount, &p.ReferenceNumber, &p.Status,
		&bankAcctLedger,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return models.TallyPaymentPreviewBundle{}, fmt.Errorf("payment %q not found", pid)
	}
	if err != nil {
		return models.TallyPaymentPreviewBundle{}, fmt.Errorf("load payment for tally: %w", err)
	}
	if p.Currency == "EURO" {
		p.Currency = "EUR"
	}

	logs, _ := queryPaymentPushLogs(db, pid)
	bundle := models.TallyPaymentPreviewBundle{
		PaymentID:     p.ID,
		VoucherNumber: p.VoucherNumber,
		Eligible:      true,
		Logs:          logs,
	}

	switch {
	case p.Status == "CANCELLED":
		bundle.Eligible = false
		bundle.IneligibleReason = "Cancelled vouchers cannot be exported to Tally."
		return bundle, nil
	case p.Status == "DRAFT":
		bundle.Eligible = false
		bundle.IneligibleReason = "Confirm the payment with bank UTR and exchange rate before exporting to Tally."
		return bundle, nil
	case p.PaymentType == "ADVANCE_ADJUSTMENT" || p.TotalAmount <= 0:
		bundle.Eligible = false
		bundle.IneligibleReason = "Zero-cash advance adjustments do not generate a bank Payment voucher."
		return bundle, nil
	case p.Currency != "INR" && (!p.INREquivalent.Valid || p.ExchangeRate <= 0):
		bundle.Eligible = false
		bundle.IneligibleReason = "Payment requires a confirmed bank exchange rate before Tally export."
		return bundle, nil
	}

	var supplierLedger string
	var supplierBillwiseInt int
	_ = db.QueryRow(`
		SELECT COALESCE(m.tally_ledger_name, ''), COALESCE(lc.is_billwise_on, 0)
		FROM tally_supplier_mappings m
		LEFT JOIN tally_ledger_cache lc ON lc.name = m.tally_ledger_name COLLATE NOCASE
		WHERE m.supplier_id = ?`, p.SupplierID).Scan(&supplierLedger, &supplierBillwiseInt)
	supplierLedger = strings.TrimSpace(supplierLedger)
	supplierBillwise := supplierBillwiseInt == 1

	bankLedger := strings.TrimSpace(bankAcctLedger)
	if overrides != nil && strings.TrimSpace(overrides.BankLedgerOverride) != "" {
		bankLedger = strings.TrimSpace(overrides.BankLedgerOverride)
	}

	if supplierLedger == "" {
		bundle.MissingMappings = append(bundle.MissingMappings, fmt.Sprintf("Supplier %q has no Tally ledger mapping (Tally Name Mapping).", p.SupplierName))
	}
	if bankLedger == "" {
		bundle.MissingMappings = append(bundle.MissingMappings, fmt.Sprintf("AD Bank %q has no Tally Bank Ledger configured (AD Banks manager).", defaultIfEmpty(p.BankName, "Unassigned")))
	}
	if len(bundle.MissingMappings) > 0 {
		bundle.Eligible = false
		bundle.IneligibleReason = strings.Join(bundle.MissingMappings, " ")
	}

	// Load allocations
	allocRows, err := db.Query(`
		SELECT
			CASE
				WHEN COALESCE(pa.po_milestone_id, '') <> '' OR (COALESCE(pa.po_id, '') <> '' AND COALESCE(pa.invoice_id, '') = '' AND COALESCE(pa.shipment_id, '') = '') THEN 'PO_ADVANCE'
				ELSE 'INVOICE'
			END AS alloc_type,
			COALESCE(NULLIF(pa.shipment_id, ''), COALESCE(inv.shipment_id, ''), ''),
			COALESCE(pa.invoice_id, ''),
			COALESCE(pa.po_id, ''),
			COALESCE(pa.net_paid_amount, 0.0),
			COALESCE(NULLIF(s.invoice_number, ''), NULLIF(po.po_number, ''), '')
		FROM payment_allocations pa
		LEFT JOIN invoices inv ON inv.id = pa.invoice_id
		LEFT JOIN shipments s ON s.id = COALESCE(NULLIF(pa.shipment_id, ''), inv.shipment_id)
		LEFT JOIN purchase_orders po ON po.id = pa.po_id
		WHERE pa.payment_id = ?
		ORDER BY pa.id ASC`, p.ID)
	if err != nil {
		return models.TallyPaymentPreviewBundle{}, fmt.Errorf("load payment allocations for tally: %w", err)
	}
	var allocs []paymentAllocForTally
	for allocRows.Next() {
		var a paymentAllocForTally
		if sErr := allocRows.Scan(&a.AllocationType, &a.ShipmentID, &a.InvoiceID, &a.POID, &a.NetPaidAmount, &a.DocNumber); sErr == nil {
			allocs = append(allocs, a)
		}
	}
	allocRows.Close()

	fxRate := 1.0
	if p.Currency != "INR" {
		fxRate = p.ExchangeRate
	}

	var totalSupplierDrINR int64
	var totalBankPrincipalINR int64
	var billAllocs []models.TallyVoucherBillAllocation
	var docRefs []string
	var warnings []string

	for _, a := range allocs {
		if a.NetPaidAmount <= 0 {
			continue
		}
		paidINR := int64(math.Round(a.NetPaidAmount * fxRate))
		if paidINR <= 0 {
			paidINR = 1
		}
		bookedINR := paidINR
		refType := "Agst Ref"
		if a.AllocationType == "PO_ADVANCE" {
			refType = "Advance"
		} else if p.Currency != "INR" && strings.TrimSpace(a.ShipmentID) != "" {
			var boeRate float64
			_ = db.QueryRow(`
				SELECT COALESCE(
					NULLIF(CAST(json_extract(bc.calculation_result_json, '$.exchangeRate') AS REAL), 0),
					NULLIF(CAST(json_extract(bc.form_values_json, '$.exchangeRate') AS REAL), 0),
					0.0
				)
				FROM boe_calculations bc
				WHERE bc.shipment_id = ? AND bc.deleted_at IS NULL
				ORDER BY bc.created_at DESC
				LIMIT 1`, a.ShipmentID).Scan(&boeRate)
			if boeRate > 0 {
				bookedINR = int64(math.Round(a.NetPaidAmount * boeRate))
				if bookedINR <= 0 {
					bookedINR = 1
				}
			} else {
				warnings = append(warnings, fmt.Sprintf("BOE booking rate unavailable for %s; booked at payment bank rate.", defaultIfEmpty(a.DocNumber, a.ShipmentID)))
			}
		}

		refNo := strings.TrimSpace(a.DocNumber)
		if refNo == "" {
			refNo = p.VoucherNumber
		}
		docRefs = append(docRefs, refNo)
		totalSupplierDrINR += bookedINR
		totalBankPrincipalINR += paidINR
		billAllocs = append(billAllocs, models.TallyVoucherBillAllocation{
			RefNo:     refNo,
			RefType:   refType,
			DrCr:      "Dr",
			AmountINR: bookedINR,
		})
	}

	if len(billAllocs) == 0 {
		paidINR := int64(math.Round(p.TotalAmount * fxRate))
		if paidINR <= 0 {
			paidINR = 1
		}
		totalSupplierDrINR = paidINR
		totalBankPrincipalINR = paidINR
		billAllocs = []models.TallyVoucherBillAllocation{{
			RefNo:     p.VoucherNumber,
			RefType:   "Advance",
			DrCr:      "Dr",
			AmountINR: paidINR,
		}}
		docRefs = []string{p.VoucherNumber}
	}

	bankChargesINR := int64(math.Round(math.Max(0, p.BankChargesAmount)))
	netForexDiff := totalSupplierDrINR - totalBankPrincipalINR // +Gain, -Loss
	totalBankCrINR := totalBankPrincipalINR + bankChargesINR

	lines := make([]models.TallyVoucherLine, 0, 4)
	lines = append(lines, models.TallyVoucherLine{
		Ledger:          defaultIfEmpty(supplierLedger, "[Unmapped Supplier]"),
		RefNo:           billAllocs[0].RefNo,
		RefType:         billAllocs[0].RefType,
		DrCr:            "Dr",
		AmountINR:       totalSupplierDrINR,
		AmountLabel:     fmt.Sprintf("Rs %d", totalSupplierDrINR),
		IsBillwiseOn:    supplierBillwise,
		IsPartyLedger:   true,
		BillAllocations: billAllocs,
	})
	if netForexDiff < 0 {
		lossAmt := -netForexDiff
		lines = append(lines, models.TallyVoucherLine{
			Ledger:      defaultIfEmpty(settings.ForexLossLedger, "Foreign Exchange Loss"),
			DrCr:        "Dr",
			AmountINR:   lossAmt,
			AmountLabel: fmt.Sprintf("Rs %d", lossAmt),
		})
	}
	if bankChargesINR > 0 {
		lines = append(lines, models.TallyVoucherLine{
			Ledger:      defaultIfEmpty(settings.BankChargesLedger, "Bank Charges"),
			DrCr:        "Dr",
			AmountINR:   bankChargesINR,
			AmountLabel: fmt.Sprintf("Rs %d", bankChargesINR),
		})
	}
	if netForexDiff > 0 {
		lines = append(lines, models.TallyVoucherLine{
			Ledger:      defaultIfEmpty(settings.ForexGainLedger, "Foreign Exchange Gain"),
			DrCr:        "Cr",
			AmountINR:   netForexDiff,
			AmountLabel: fmt.Sprintf("Rs %d", netForexDiff),
		})
	}
	lines = append(lines, models.TallyVoucherLine{
		Ledger:      defaultIfEmpty(bankLedger, "[Unmapped AD Bank]"),
		DrCr:        "Cr",
		AmountINR:   totalBankCrINR,
		AmountLabel: fmt.Sprintf("Rs %d", totalBankCrINR),
	})

	var totalDr, totalCr int64
	for _, ln := range lines {
		if ln.DrCr == "Dr" {
			totalDr += ln.AmountINR
		} else {
			totalCr += ln.AmountINR
		}
	}

	vchDate := p.PaymentDate
	if overrides != nil && strings.TrimSpace(overrides.VoucherDate) != "" {
		norm, dErr := validation.NormalizeDate(overrides.VoucherDate)
		if dErr != nil || norm == "" {
			return models.TallyPaymentPreviewBundle{}, fmt.Errorf("invalid voucherDate %q", overrides.VoucherDate)
		}
		vchDate = norm
	} else if norm, dErr := validation.NormalizeDate(p.PaymentDate); dErr == nil && norm != "" {
		vchDate = norm
	}

	vchNum := p.VoucherNumber
	if overrides != nil && strings.TrimSpace(overrides.VoucherNumber) != "" {
		vchNum = strings.TrimSpace(overrides.VoucherNumber)
	}

	narration := fmt.Sprintf("Payment %s via %s", p.VoucherNumber, defaultIfEmpty(p.BankName, "AD Bank"))
	if strings.TrimSpace(p.ReferenceNumber) != "" {
		narration += fmt.Sprintf(" UTR %s", strings.TrimSpace(p.ReferenceNumber))
	}
	narration += fmt.Sprintf(" (%s %.2f @ %.4f) against %s", p.Currency, p.TotalAmount, fxRate, strings.Join(docRefs, ", "))
	if overrides != nil && strings.TrimSpace(overrides.Narration) != "" {
		narration = strings.TrimSpace(overrides.Narration)
	}

	hashPayload, _ := json.Marshal(struct {
		PaymentID     string                    `json:"paymentId"`
		VoucherNumber string                    `json:"voucherNumber"`
		VoucherDate   string                    `json:"voucherDate"`
		PartyLedger   string                    `json:"partyLedger"`
		BankLedger    string                    `json:"bankLedger"`
		TotalDr       int64                     `json:"totalDr"`
		TotalCr       int64                     `json:"totalCr"`
		Lines         []models.TallyVoucherLine `json:"lines"`
	}{
		PaymentID:     p.ID,
		VoucherNumber: vchNum,
		VoucherDate:   vchDate,
		PartyLedger:   supplierLedger,
		BankLedger:    bankLedger,
		TotalDr:       totalDr,
		TotalCr:       totalCr,
		Lines:         lines,
	})
	sum := sha256.Sum256(hashPayload)
	sourceHash := hex.EncodeToString(sum[:])

	bundle.Preview = &models.TallyVoucherPreview{
		EntryKind:               "PAYMENT",
		VoucherType:             defaultIfEmpty(settings.PaymentVoucherType, "Payment"),
		VoucherNumber:           vchNum,
		VoucherDate:             vchDate,
		ReferenceDateNormalized: vchDate,
		PrimaryRefNo:            defaultIfEmpty(p.ReferenceNumber, p.VoucherNumber),
		PartyLedgerName:         supplierLedger,
		TotalAmountINR:          totalBankCrINR,
		TotalDrINR:              totalDr,
		TotalCrINR:              totalCr,
		Narration:               narration,
		RemoteID:                fmt.Sprintf("IMN-%s-PAYMENT-%s", companyID, p.ID),
		SourceHash:              sourceHash,
		Lines:                   lines,
		Warnings:                warnings,
	}

	return bundle, nil
}
