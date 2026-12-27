package tally

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/validation"
)

// CheckExpenseLocalLockAndEligibility executes Check 1 for expense vouchers: verifies eligibility,
// source-hash currency, active push locks on tally_expense_logs, and for EXPENSE_CHA_REIMB
// enforces that EXPENSE_BILL is already PUSHED/MANUAL_DONE (or XML_EXPORTED in offlineOnly mode).
// Returns (check, xmlExportLogID, billVoucherDate, blockReasons, warnings).
func CheckExpenseLocalLockAndEligibility(
	db *sql.DB,
	inv models.ExpenseInvoice,
	chaDateValid bool,
	entryKind string,
	preview *models.TallyVoucherPreview,
	expectedSourceHash string,
	offlineOnly bool,
) (models.TallySafetyCheck, string, string, []string, []string) {
	check := models.TallySafetyCheck{
		ID:     "local_lock_and_eligibility",
		Name:   "Local Lock & Eligibility",
		Status: checkStatusPass,
		Passed: true,
	}

	kind := strings.ToUpper(strings.TrimSpace(entryKind))
	var blockReasons []string
	var warnings []string

	if kind != EntryKindExpenseBill && kind != EntryKindExpenseCHAReimb {
		blockReasons = append(blockReasons, fmt.Sprintf("invalid expense tally entry kind %q", entryKind))
	}

	eligible, badge := EvaluateExpenseEligibility(inv, chaDateValid)
	if !eligible {
		blockReasons = append(blockReasons, fmt.Sprintf("expense invoice is not eligible for Tally push (%s)", badge))
	}

	if exp := strings.TrimSpace(expectedSourceHash); exp != "" && preview != nil && preview.SourceHash != exp {
		blockReasons = append(blockReasons, "source data changed since preview was loaded — refresh preview before pushing")
	}

	invID := strings.TrimSpace(inv.ID)
	var xmlExportLogID string
	var billVoucherDate string

	if db != nil && invID != "" && kind != "" {
		var activeID, activeStatus, activeVchNo string
		lockQuery := fmt.Sprintf(`
			SELECT id, status, COALESCE(tally_voucher_number, '')
			FROM tally_expense_logs
			WHERE expense_invoice_id = ? AND entry_kind = ?
			  AND status IN (%s)
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 1`, activeLockStatusSQL)
		err := db.QueryRow(lockQuery, invID, kind).Scan(&activeID, &activeStatus, &activeVchNo)
		if err == nil {
			switch activeStatus {
			case "PUSHING":
				blockReasons = append(blockReasons, fmt.Sprintf("a push for %s is already in progress (log %s)", kind, activeID))
			case "PUSHED":
				if activeVchNo != "" {
					blockReasons = append(blockReasons, fmt.Sprintf("%s voucher is already pushed (Voucher #%s, log %s)", kind, activeVchNo, activeID))
				} else {
					blockReasons = append(blockReasons, fmt.Sprintf("%s voucher is already pushed (log %s)", kind, activeID))
				}
			case "MANUAL_DONE":
				if activeVchNo != "" {
					blockReasons = append(blockReasons, fmt.Sprintf("%s was marked done manually (Voucher #%s, log %s) — Undo Manual Done to push", kind, activeVchNo, activeID))
				} else {
					blockReasons = append(blockReasons, fmt.Sprintf("%s was marked done manually (log %s) — Undo Manual Done to push", kind, activeID))
				}
			case "UNKNOWN":
				blockReasons = append(blockReasons, fmt.Sprintf("previous %s push status is UNKNOWN — run Verify in Tally first (log %s)", kind, activeID))
			case "INCIDENT":
				blockReasons = append(blockReasons, fmt.Sprintf("previous %s push recorded an ALTERED incident — run Verify in Tally or Reset Push Lock (log %s)", kind, activeID))
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			blockReasons = append(blockReasons, fmt.Sprintf("failed to check active expense push lock: %v", err))
		}

		_ = db.QueryRow(`
			SELECT id
			FROM tally_expense_logs
			WHERE expense_invoice_id = ? AND entry_kind = ? AND status = 'XML_EXPORTED'
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 1`, invID, kind,
		).Scan(&xmlExportLogID)

		if kind == EntryKindExpenseCHAReimb {
			if !inv.IsPaidByClearingAgent {
				blockReasons = append(blockReasons, "expense invoice is not marked as paid by clearing agent")
			} else {
				var billLogID, billStatus, billDate string
				billLockQuery := fmt.Sprintf(`
					SELECT id, status, COALESCE(voucher_date, '')
					FROM tally_expense_logs
					WHERE expense_invoice_id = ? AND entry_kind = '%s'
					  AND status IN (%s)
					ORDER BY pushed_at DESC, rowid DESC
					LIMIT 1`, EntryKindExpenseBill, activeLockStatusSQL)
				bErr := db.QueryRow(billLockQuery, invID).Scan(&billLogID, &billStatus, &billDate)
				switch {
				case bErr == nil:
					if billStatus == "PUSHED" || billStatus == "MANUAL_DONE" {
						billVoucherDate = strings.TrimSpace(billDate)
					} else {
						blockReasons = append(blockReasons, fmt.Sprintf(
							"EXPENSE_CHA_REIMB cannot proceed while EXPENSE_BILL is in %s state (log %s) — verify or resolve EXPENSE_BILL first",
							billStatus, billLogID,
						))
					}
				case errors.Is(bErr, sql.ErrNoRows):
					var billXMLID, billXMLDate string
					xmlErr := db.QueryRow(`
						SELECT id, COALESCE(voucher_date, '')
						FROM tally_expense_logs
						WHERE expense_invoice_id = ? AND entry_kind = ? AND status = 'XML_EXPORTED'
						ORDER BY pushed_at DESC, rowid DESC
						LIMIT 1`, invID, EntryKindExpenseBill,
					).Scan(&billXMLID, &billXMLDate)
					if xmlErr == nil {
						if offlineOnly {
							billVoucherDate = strings.TrimSpace(billXMLDate)
							warnings = append(warnings, fmt.Sprintf(
								"EXPENSE_BILL was exported as XML only (log %s) — import the Expense Bill XML into Tally before importing the CHA Reimbursement XML",
								billXMLID,
							))
						} else {
							blockReasons = append(blockReasons, fmt.Sprintf(
								"EXPENSE_CHA_REIMB requires EXPENSE_BILL to be pushed or marked done first (EXPENSE_BILL is currently XML_EXPORTED, log %s)",
								billXMLID,
							))
						}
					} else if errors.Is(xmlErr, sql.ErrNoRows) {
						blockReasons = append(blockReasons, "EXPENSE_CHA_REIMB cannot proceed until EXPENSE_BILL is pushed, marked done, or exported first")
					} else {
						blockReasons = append(blockReasons, fmt.Sprintf("failed to inspect EXPENSE_BILL logs: %v", xmlErr))
					}
				default:
					blockReasons = append(blockReasons, fmt.Sprintf("failed to check EXPENSE_BILL push lock: %v", bErr))
				}
			}
		}
	}

	if len(blockReasons) > 0 {
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = strings.Join(blockReasons, "; ")
		return check, xmlExportLogID, billVoucherDate, blockReasons, warnings
	}

	if len(warnings) > 0 {
		check.Status = checkStatusWarn
		check.Passed = true
		check.Message = strings.Join(warnings, "; ")
		return check, xmlExportLogID, billVoucherDate, nil, warnings
	}

	if xmlExportLogID != "" {
		check.Message = fmt.Sprintf("Eligible and unlocked (prior XML export %s available for adoption if imported)", xmlExportLogID)
	} else {
		check.Message = "Expense invoice eligible and no active push lock"
	}
	return check, xmlExportLogID, billVoucherDate, nil, nil
}

// CheckExpenseMathInputsAndBooksPeriod executes Check 2 for expense vouchers: validates whole-INR
// Dr==Cr balance and BillAllocations sums, required ledgers/refs, date rules (including blocking
// CHAVoucherDate < BillVoucherDate), tally_lock_date, live BooksFrom/EndingAt, Manual numbering,
// optional BOE FY mismatch warning (only if BEDateNormalized != ""), and GST state-code sanity warning.
func CheckExpenseMathInputsAndBooksPeriod(
	preview *models.TallyVoucherPreview,
	inv models.ExpenseInvoice,
	sp models.ServiceProvider,
	companyGSTIN string,
	chaDateNorm string,
	billVoucherDate string,
	settings models.TallySettings,
	voucherTypes []models.TallyVoucherType,
	loadedCompany *models.TallyLoadedCompany,
	offlineOnly bool,
) (models.TallySafetyCheck, []string, []string) {
	coState, _ := expenses.StateFromGSTIN(companyGSTIN)
	return checkExpenseMathInputsAndBooksPeriodWithState(
		preview, inv, sp, companyGSTIN, coState,
		chaDateNorm, billVoucherDate, settings, voucherTypes, loadedCompany, offlineOnly,
	)
}

func checkExpenseMathInputsAndBooksPeriodWithState(
	preview *models.TallyVoucherPreview,
	inv models.ExpenseInvoice,
	sp models.ServiceProvider,
	companyGSTIN string,
	companyState string,
	chaDateNorm string,
	billVoucherDate string,
	settings models.TallySettings,
	voucherTypes []models.TallyVoucherType,
	loadedCompany *models.TallyLoadedCompany,
	offlineOnly bool,
) (models.TallySafetyCheck, []string, []string) {
	check := models.TallySafetyCheck{
		ID:     "math_inputs_and_books_period",
		Name:   "Math, Inputs & Books Period",
		Status: checkStatusPass,
		Passed: true,
	}

	if preview == nil {
		msg := "expense voucher preview could not be constructed"
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, []string{msg}, nil
	}

	var blockReasons []string
	var warnings []string
	seenWarn := make(map[string]struct{})
	addWarn := func(w string) {
		trimmed := strings.TrimSpace(w)
		if trimmed == "" {
			return
		}
		if _, exists := seenWarn[trimmed]; exists {
			return
		}
		seenWarn[trimmed] = struct{}{}
		warnings = append(warnings, trimmed)
	}

	if strings.TrimSpace(preview.VoucherDate) == "" {
		blockReasons = append(blockReasons, "voucher date is required")
	} else {
		vDateNorm, err := validation.NormalizeDate(preview.VoucherDate)
		if err != nil || vDateNorm == "" {
			blockReasons = append(blockReasons, fmt.Sprintf("invalid voucher date %q", preview.VoucherDate))
		} else {
			preview.VoucherDate = vDateNorm
			preview.ReferenceDateNormalized = vDateNorm
		}
	}

	if strings.TrimSpace(preview.InvoiceDateNormalized) == "" {
		blockReasons = append(blockReasons, "normalized vendor invoice date is required")
	}
	if strings.TrimSpace(preview.PrimaryRefNo) == "" {
		blockReasons = append(blockReasons, "primary reference number is required")
	}
	if strings.TrimSpace(preview.Narration) == "" {
		blockReasons = append(blockReasons, "narration is required")
	}
	if strings.TrimSpace(preview.VoucherType) == "" {
		blockReasons = append(blockReasons, "voucher type is required")
	}
	if strings.TrimSpace(preview.PartyLedgerName) == "" {
		if preview.EntryKind == EntryKindExpenseCHAReimb {
			blockReasons = append(blockReasons, "clearing agent ledger mapping is required")
		} else {
			blockReasons = append(blockReasons, "service provider ledger mapping is required")
		}
	}

	blockReasons = append(blockReasons, checkPreviewLineBalance(preview, true)...)
	blockReasons = append(blockReasons, checkVoucherLockDateAndPeriod(preview.VoucherDate, settings.TallyLockDate, loadedCompany, offlineOnly)...)
	blockReasons = append(blockReasons, checkManualVoucherNumbering(preview.VoucherType, preview.VoucherNumber, voucherTypes)...)

	if preview.VoucherDate != "" && preview.InvoiceDateNormalized != "" && preview.VoucherDate < preview.InvoiceDateNormalized {
		addWarn(fmt.Sprintf("Voucher date (%s) is earlier than vendor invoice date (%s)", preview.VoucherDate, preview.InvoiceDateNormalized))
	}
	if preview.EntryKind == EntryKindExpenseCHAReimb {
		if chaDateNorm != "" && preview.VoucherDate != "" && preview.VoucherDate < chaDateNorm {
			addWarn(fmt.Sprintf("CHA voucher date (%s) is earlier than CHA reimburse invoice date (%s)", preview.VoucherDate, chaDateNorm))
		}
		if strings.TrimSpace(billVoucherDate) != "" && preview.VoucherDate != "" {
			if billNorm, err := validation.NormalizeDate(billVoucherDate); err == nil && billNorm != "" && preview.VoucherDate < billNorm {
				blockReasons = append(blockReasons, fmt.Sprintf("CHA voucher date (%s) cannot be earlier than Expense Bill voucher date (%s)", preview.VoucherDate, billNorm))
			}
		}
	}

	// Skip BOE FY mismatch warning if shipment has no linked BOE
	if preview.VoucherDate != "" && strings.TrimSpace(preview.BEDateNormalized) != "" {
		vFY, _, _, vErr := indianFinancialYear(preview.VoucherDate)
		bFY, _, _, bErr := indianFinancialYear(preview.BEDateNormalized)
		if vErr == nil && bErr == nil && vFY != bFY {
			addWarn(fmt.Sprintf("Voucher date FY (%s) differs from Bill of Entry date FY (%s) — verify financial year boundary", vFY, bFY))
		}
	}

	// Check 2 GST supply-type sanity warning (non-blocking) for EXPENSE_BILL via expenses.ResolveSupplyType
	if preview.EntryKind == EntryKindExpenseBill {
		hasCGSTSGST, hasIGST := expenseInvoiceTaxFlags(inv)
		spGSTIN := strings.ToUpper(strings.TrimSpace(sp.GSTIN))
		coGSTIN := strings.ToUpper(strings.TrimSpace(companyGSTIN))
		codeHint := ""
		if len(spGSTIN) >= 2 && len(coGSTIN) >= 2 {
			codeHint = fmt.Sprintf(" (provider %s vs company %s)", spGSTIN[:2], coGSTIN[:2])
		}
		supplyType := expenses.ResolveSupplyType(companyGSTIN, companyState, sp.GSTIN, sp.State, sp.GSTTreatment)
		switch supplyType {
		case "intra":
			if hasIGST {
				addWarn(fmt.Sprintf("GST supply mismatch: intra-state supply%s detected, but IGST is booked instead of CGST+SGST", codeHint))
			}
		case "inter":
			if hasCGSTSGST {
				addWarn(fmt.Sprintf("GST supply mismatch: inter-state supply%s detected, but CGST/SGST is booked instead of IGST", codeHint))
			}
		case "exempt", "overseas", "rcm":
			if hasCGSTSGST || hasIGST {
				addWarn(fmt.Sprintf("GST supply mismatch: provider gst_treatment is %s (0%% GST expected on vendor bill), but GST tax lines are booked", strings.ToUpper(strings.TrimSpace(sp.GSTTreatment))))
			}
		}
	}

	for _, pw := range preview.Warnings {
		if strings.Contains(pw, "is earlier than Expense Bill voucher date") {
			continue
		}
		addWarn(pw)
	}

	if len(blockReasons) > 0 {
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = strings.Join(blockReasons, "; ")
		return check, blockReasons, warnings
	}
	if len(warnings) > 0 {
		check.Status = checkStatusWarn
		check.Passed = true
		check.Message = strings.Join(warnings, "; ")
		return check, nil, warnings
	}

	if offlineOnly {
		check.Message = "Math, dates, and lock date verified (offline XML mode)"
	} else {
		check.Message = "Math, dates, lock date, and BooksFrom period verified"
	}
	return check, nil, nil
}

func expenseInvoiceTaxFlags(inv models.ExpenseInvoice) (hasCGSTSGST, hasIGST bool) {
	if inv.TotalCGSTPaise > 0 || inv.TotalSGSTPaise > 0 {
		hasCGSTSGST = true
	}
	if inv.TotalIGSTPaise > 0 {
		hasIGST = true
	}
	for _, ln := range inv.Lines {
		if ln.CGSTPaise > 0 || ln.SGSTPaise > 0 {
			hasCGSTSGST = true
		}
		if ln.IGSTPaise > 0 {
			hasIGST = true
		}
	}
	return hasCGSTSGST, hasIGST
}

func expenseLiveMastersBlockResult(msg string) (models.TallySafetyCheck, []models.TallyVoucherType, []string, []string) {
	return models.TallySafetyCheck{
		ID:      "live_masters_and_billwise",
		Name:    "Live Masters & Bill-wise Check",
		Status:  checkStatusBlock,
		Passed:  false,
		Message: msg,
	}, nil, []string{msg}, nil
}

// CheckExpenseLiveMastersAndBillwise executes Check 4 for expense vouchers: verifies live Ledgers
// and VoucherTypes in Tally, canonicalizes ledger spellings/IsBillwiseOn, and validates every
// BillAllocation according to its Purpose (SETTLE, ADD, NEW).
func CheckExpenseLiveMastersAndBillwise(
	ctx context.Context,
	client *TallyClient,
	companyName string,
	preview *models.TallyVoucherPreview,
) (models.TallySafetyCheck, []models.TallyVoucherType, []string, []string) {
	if client == nil {
		return expenseLiveMastersBlockResult("Tally client is not initialized")
	}
	if preview == nil {
		return expenseLiveMastersBlockResult("expense voucher preview is nil")
	}

	ledgers, err := client.FetchLedgers(ctx, companyName)
	if err != nil {
		return expenseLiveMastersBlockResult(fmt.Sprintf("failed to fetch live Tally ledgers: %v", err))
	}
	vtypes, err := client.FetchVoucherTypes(ctx, companyName)
	if err != nil {
		return expenseLiveMastersBlockResult(fmt.Sprintf("failed to fetch live Tally voucher types: %v", err))
	}

	return checkExpenseLiveMastersAndBillwiseWithMasters(ctx, client, companyName, preview, ledgers, vtypes)
}

func checkExpenseLiveMastersAndBillwiseWithMasters(
	ctx context.Context,
	client *TallyClient,
	companyName string,
	preview *models.TallyVoucherPreview,
	ledgers []models.TallyLedger,
	vtypes []models.TallyVoucherType,
) (models.TallySafetyCheck, []models.TallyVoucherType, []string, []string) {
	if client == nil {
		return expenseLiveMastersBlockResult("Tally client is not initialized")
	}
	if preview == nil {
		return expenseLiveMastersBlockResult("expense voucher preview is nil")
	}

	check := models.TallySafetyCheck{
		ID:     "live_masters_and_billwise",
		Name:   "Live Masters & Bill-wise Check",
		Status: checkStatusPass,
		Passed: true,
	}

	var blockReasons []string
	var warnings []string

	vtypeMap := make(map[string]models.TallyVoucherType, len(vtypes))
	for _, vt := range vtypes {
		if key := strings.ToLower(strings.TrimSpace(vt.Name)); key != "" {
			vtypeMap[key] = vt
		}
	}
	if vt, ok := vtypeMap[strings.ToLower(strings.TrimSpace(preview.VoucherType))]; ok {
		preview.VoucherType = vt.Name
	} else {
		blockReasons = append(blockReasons, fmt.Sprintf("voucher type %q does not exist in Tally company %q", preview.VoucherType, companyName))
	}

	ledgerMap := make(map[string]models.TallyLedger, len(ledgers))
	for _, l := range ledgers {
		if key := strings.ToLower(strings.TrimSpace(l.Name)); key != "" {
			ledgerMap[key] = l
		}
	}

	pendingCache := make(map[string][]TallyPendingBill)
	getPending := func(ledgerName string) ([]TallyPendingBill, error) {
		key := strings.ToLower(strings.TrimSpace(ledgerName))
		if cached, ok := pendingCache[key]; ok {
			return cached, nil
		}
		bills, bErr := client.FetchPendingBills(ctx, companyName, ledgerName)
		if bErr != nil {
			return nil, bErr
		}
		pendingCache[key] = bills
		return bills, nil
	}

	for i := range preview.Lines {
		ln := &preview.Lines[i]
		if ln.OmittedInXML {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(ln.Ledger))
		if key == "" {
			blockReasons = append(blockReasons, fmt.Sprintf("%s line ledger is unmapped", ln.DrCr))
			continue
		}
		liveLedger, ok := ledgerMap[key]
		if !ok {
			blockReasons = append(blockReasons, fmt.Sprintf("ledger %q does not exist in Tally company %q", ln.Ledger, companyName))
			continue
		}
		prevBillwise := ln.IsBillwiseOn
		ln.Ledger = liveLedger.Name
		ln.IsBillwiseOn = liveLedger.IsBillwiseOn
		if ln.IsPartyLedger {
			preview.PartyLedgerName = liveLedger.Name
		}

		allocs := effectiveLineAllocations(*ln)
		if len(allocs) == 0 {
			if liveLedger.IsBillwiseOn {
				blockReasons = append(blockReasons, fmt.Sprintf("bill-wise ledger %q requires bill allocations or a reference number — refresh preview or re-sync Tally masters", liveLedger.Name))
			}
			continue
		}
		if !prevBillwise && liveLedger.IsBillwiseOn && len(ln.BillAllocations) == 0 {
			blockReasons = append(blockReasons, fmt.Sprintf("ledger %q has bill-by-bill tracking enabled in Tally but preview lacks bill allocations — refresh preview or re-sync Tally masters", liveLedger.Name))
			continue
		}

		if !liveLedger.IsBillwiseOn {
			requiresBillwise := false
			for _, a := range allocs {
				if strings.EqualFold(strings.TrimSpace(a.RefType), "Agst Ref") ||
					a.Purpose == ExpensePurposeSettle ||
					a.Purpose == ExpensePurposeAdd {
					requiresBillwise = true
					break
				}
			}
			if requiresBillwise {
				blockReasons = append(blockReasons, fmt.Sprintf("ledger %q uses 'Agst Ref' but bill-by-bill tracking is disabled in Tally", liveLedger.Name))
			} else if ln.IsPartyLedger {
				warnings = append(warnings, fmt.Sprintf("party ledger %q has bill-by-bill tracking disabled in Tally — bill allocations omitted", liveLedger.Name))
			}
			continue
		}

		isPartyOrCHALine := ln.IsPartyLedger || preview.EntryKind == EntryKindExpenseCHAReimb
		mainAdvanceFound := false

		var pendingBills []TallyPendingBill
		var fetchedPending bool

		for _, alloc := range allocs {
			purpose := strings.ToUpper(strings.TrimSpace(alloc.Purpose))
			if purpose == "" {
				if strings.EqualFold(strings.TrimSpace(alloc.RefType), "Agst Ref") {
					purpose = ExpensePurposeSettle
				} else {
					purpose = ExpensePurposeNew
				}
			}

			// Expense & GST lines intentionally reuse ShipmentRef/VendorRef New Ref across invoices;
			// only validate Purpose=NEW against Tally pending bills on party/vendor/CHA ledgers.
			if purpose == ExpensePurposeNew && !isPartyOrCHALine {
				continue
			}

			if !fetchedPending {
				var pErr error
				pendingBills, pErr = getPending(liveLedger.Name)
				if pErr != nil {
					blockReasons = append(blockReasons, fmt.Sprintf("failed to fetch pending bills for %q: %v", liveLedger.Name, pErr))
					break
				}
				fetchedPending = true
			}

			targetRef := strings.TrimSpace(alloc.RefNo)
			matchedBill := findPendingBill(pendingBills, targetRef)

			switch purpose {
			case ExpensePurposeSettle:
				if matchedBill == nil {
					// On EXPENSE_BILL advance settlement (Vch 57), the advance in Tally typically carries only
					// the main VendorRef (not /TDS); allow /TDS Agst Ref when main VendorRef advance exists.
					if preview.EntryKind == EntryKindExpenseBill && ln.IsPartyLedger && mainAdvanceFound &&
						strings.HasSuffix(strings.ToUpper(targetRef), "/TDS") {
						continue
					}
					blockReasons = append(blockReasons, fmt.Sprintf("Vendor bill already paid/partly paid or not found in Tally (%q on ledger %q)", targetRef, liveLedger.Name))
					continue
				}
				expectedExistingDebit := strings.EqualFold(strings.TrimSpace(alloc.DrCr), "Cr")
				if matchedBill.IsDebit != expectedExistingDebit {
					blockReasons = append(blockReasons, fmt.Sprintf("Vendor bill already paid/partly paid: %q on ledger %q is on the wrong Dr/Cr side", targetRef, liveLedger.Name))
					continue
				}
				if matchedBill.PendingRupees < alloc.AmountINR {
					blockReasons = append(blockReasons, fmt.Sprintf("Vendor bill already paid/partly paid: %q pending (%d INR) is less than required (%d INR) on ledger %q", targetRef, matchedBill.PendingRupees, alloc.AmountINR, liveLedger.Name))
					continue
				}
				if !strings.HasSuffix(strings.ToUpper(targetRef), "/TDS") {
					mainAdvanceFound = true
				}

			case ExpensePurposeAdd:
				if matchedBill == nil {
					blockReasons = append(blockReasons, fmt.Sprintf("Agst Ref (ADD) bill %q not found in Tally for ledger %q", targetRef, liveLedger.Name))
					continue
				}
				sameSide := (strings.EqualFold(strings.TrimSpace(alloc.DrCr), "Dr") && matchedBill.IsDebit) ||
					(strings.EqualFold(strings.TrimSpace(alloc.DrCr), "Cr") && !matchedBill.IsDebit)
				var newTotal int64
				if sameSide {
					newTotal = matchedBill.PendingRupees + alloc.AmountINR
				} else {
					newTotal = matchedBill.PendingRupees - alloc.AmountINR
					if newTotal < 0 {
						newTotal = -newTotal
					}
				}
				warnings = append(warnings, fmt.Sprintf("Adding to existing bill %s on %s: %d -> %d INR", targetRef, liveLedger.Name, matchedBill.PendingRupees, newTotal))

			case ExpensePurposeNew:
				sameSideDebit := strings.EqualFold(strings.TrimSpace(alloc.DrCr), "Dr")
				if matchedBill == nil && preview.EntryKind == EntryKindExpenseBill && ln.IsPartyLedger {
					var rawInvNo string
					if preview.ExpenseSourceInputs != nil {
						rawInvNo = preview.ExpenseSourceInputs.InvoiceNo
					}
					vendorInvNo := extractBaseInvoiceNo(rawInvNo, targetRef)
					matchedBill = findPendingBillMatchingInvoice(pendingBills, targetRef, vendorInvNo, sameSideDebit)
				}
				if matchedBill != nil && matchedBill.IsDebit == sameSideDebit {
					blockReasons = append(blockReasons, fmt.Sprintf(
						"duplicate bill %q already exists on the %s side in Tally for ledger %q (%d INR pending) — run Mark Done if already entered",
						matchedBill.Name, alloc.DrCr, liveLedger.Name, matchedBill.PendingRupees,
					))
				}
			}
		}
	}

	if len(blockReasons) > 0 {
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = strings.Join(blockReasons, "; ")
		return check, vtypes, blockReasons, warnings
	}
	if len(warnings) > 0 {
		check.Status = checkStatusWarn
		check.Passed = true
		check.Message = strings.Join(warnings, "; ")
		return check, vtypes, nil, warnings
	}

	check.Message = fmt.Sprintf("Verified %d live ledgers and voucher type %q in Tally", len(preview.Lines), preview.VoucherType)
	return check, vtypes, nil, warnings
}

func effectiveLineAllocations(ln models.TallyVoucherLine) []models.TallyVoucherBillAllocation {
	if len(ln.BillAllocations) > 0 {
		return ln.BillAllocations
	}
	if ln.IsBillwiseOn && strings.TrimSpace(ln.RefNo) != "" {
		return []models.TallyVoucherBillAllocation{{
			RefNo:     ln.RefNo,
			RefType:   ln.RefType,
			Purpose:   ln.Purpose,
			DrCr:      ln.DrCr,
			AmountINR: ln.AmountINR,
		}}
	}
	return nil
}

func findPendingBill(bills []TallyPendingBill, targetRef string) *TallyPendingBill {
	for i := range bills {
		if strings.EqualFold(strings.TrimSpace(bills[i].Name), targetRef) {
			return &bills[i]
		}
	}
	return nil
}

// CheckExpenseLiveDuplicateAndAdopt executes Check 5 for expense vouchers using FetchJournalVouchersInFY:
// 1. RemoteID match (adopts prior XML_EXPORTED if xmlExportLogID != "", else blocks),
// 2. Manual VoucherType + VoucherNumber match,
// 3. Case-insensitive bill-allocation scan across any Journal-family voucher on the service-provider (and CHA) ledger,
// 4. Non-blocking warning if another voucher matches ShipmentRef + AmountINR.
func CheckExpenseLiveDuplicateAndAdopt(
	ctx context.Context,
	client *TallyClient,
	companyName string,
	preview models.TallyVoucherPreview,
	journalVoucherTypes []string,
	vendorRef, vendorLedger, chaRef, chaLedger, xmlExportLogID string,
) (models.TallySafetyCheck, *TallyExistingVoucher, []string, []string) {
	check := models.TallySafetyCheck{
		ID:     "live_duplicate_check",
		Name:   "Live Tally Duplicate Check",
		Status: checkStatusPass,
		Passed: true,
	}

	if client == nil {
		msg := "Tally client is not initialized"
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	_, fyStart, fyEnd, err := indianFinancialYear(preview.VoucherDate)
	if err != nil {
		msg := fmt.Sprintf("cannot determine financial year for voucher date %q: %v", preview.VoucherDate, err)
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	records, err := client.FetchJournalVouchersInFY(ctx, companyName, fyStart, fyEnd, journalVoucherTypes)
	if err != nil {
		msg := fmt.Sprintf("failed to scan existing expense vouchers in Tally: %v", err)
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	var rawVendorInvNo, rawCHAInvNo string
	if preview.ExpenseSourceInputs != nil {
		rawVendorInvNo = preview.ExpenseSourceInputs.InvoiceNo
		rawCHAInvNo = preview.ExpenseSourceInputs.CHAReimburseInvoiceNo
	}
	vendorInvNo := extractBaseInvoiceNo(rawVendorInvNo, vendorRef)
	chaInvNo := extractBaseInvoiceNo(rawCHAInvNo, chaRef)

	targetRemote := strings.TrimSpace(preview.RemoteID)
	targetVchType := strings.TrimSpace(preview.VoucherType)
	targetVchNo := strings.TrimSpace(preview.VoucherNumber)

	// 1. RemoteID match (primary / adoption)
	if targetRemote != "" {
		for _, rec := range records {
			if strings.EqualFold(strings.TrimSpace(rec.RemoteID), targetRemote) {
				existing := &TallyExistingVoucher{
					MasterID:      rec.MasterID,
					VoucherNumber: rec.VoucherNumber,
					VoucherType:   rec.VoucherType,
					Date:          rec.Date,
					Reference:     rec.Reference,
					RemoteID:      rec.RemoteID,
					AmountINR:     effectiveJournalAmountINR(rec),
					MatchedBy:     "REMOTEID",
				}
				if xmlExportLogID != "" {
					w := fmt.Sprintf("Found previously exported XML voucher in Tally by REMOTEID (MasterID %s, Voucher #%s) — will adopt as PUSHED", rec.MasterID, rec.VoucherNumber)
					check.Status = checkStatusWarn
					check.Passed = true
					check.Message = w
					return check, existing, nil, []string{w}
				}
				msg := fmt.Sprintf("duplicate voucher already exists in Tally (matched by REMOTEID, Voucher #%s, MasterID %s)", rec.VoucherNumber, rec.MasterID)
				check.Status = checkStatusBlock
				check.Passed = false
				check.Message = msg
				return check, nil, []string{msg}, nil
			}
		}
	}

	// 2. Manual VoucherNumber match
	if targetVchType != "" && targetVchNo != "" {
		for _, rec := range records {
			if strings.EqualFold(strings.TrimSpace(rec.VoucherType), targetVchType) &&
				strings.EqualFold(strings.TrimSpace(rec.VoucherNumber), targetVchNo) {
				msg := fmt.Sprintf("duplicate voucher already exists in Tally (matched by VOUCHER_NUMBER, Voucher #%s, MasterID %s)", rec.VoucherNumber, rec.MasterID)
				check.Status = checkStatusBlock
				check.Passed = false
				check.Message = msg
				return check, nil, []string{msg}, nil
			}
		}
	}

	// 3. Allocation & Reference scan across any Journal-family or Purchase-family voucher (catches clubbed/manual/Purchase/billwise-off vouchers)
	for _, rec := range records {
		if preview.EntryKind == EntryKindExpenseBill {
			if alloc := findJournalLedgerAllocationBySide(rec, vendorLedger, vendorRef, vendorInvNo, false); alloc != nil {
				msg := fmt.Sprintf(
					"duplicate expense bill already exists in Tally for %q ref %s (%s #%s, MasterID %s) — use Mark Done to adopt it",
					vendorLedger, alloc.Name, rec.VoucherType, rec.VoucherNumber, rec.MasterID,
				)
				check.Status = checkStatusBlock
				check.Passed = false
				check.Message = msg
				return check, nil, []string{msg}, nil
			}
			if hasJournalLedgerSide(rec, vendorLedger, false) &&
				matchesExpenseInvoiceRef(rec.Reference, vendorRef, vendorInvNo) {
				msg := fmt.Sprintf(
					"duplicate expense invoice already exists in Tally for %q reference %s (%s #%s, MasterID %s) — use Mark Done to adopt it",
					vendorLedger, rec.Reference, rec.VoucherType, rec.VoucherNumber, rec.MasterID,
				)
				check.Status = checkStatusBlock
				check.Passed = false
				check.Message = msg
				return check, nil, []string{msg}, nil
			}
		} else if preview.EntryKind == EntryKindExpenseCHAReimb {
			vAlloc := findJournalLedgerAllocationBySide(rec, vendorLedger, vendorRef, vendorInvNo, true)
			cAlloc := findJournalLedgerAllocationBySide(rec, chaLedger, chaRef, chaInvNo, false)
			if vAlloc != nil && (vAlloc.BillType == "" || strings.EqualFold(vAlloc.BillType, "Agst Ref")) && cAlloc != nil {
				msg := fmt.Sprintf(
					"CHA reimbursement transfer already exists in Tally for %s -> %s (%s #%s, MasterID %s) — use Mark Done to adopt it",
					vAlloc.Name, cAlloc.Name, rec.VoucherType, rec.VoucherNumber, rec.MasterID,
				)
				check.Status = checkStatusBlock
				check.Passed = false
				check.Message = msg
				return check, nil, []string{msg}, nil
			}
			if hasJournalLedgerSide(rec, vendorLedger, true) &&
				hasJournalLedgerSide(rec, chaLedger, false) &&
				matchesCHAReimbReference(rec.Reference, vendorRef, vendorInvNo) {
				msg := fmt.Sprintf(
					"CHA reimbursement transfer already exists in Tally for %q -> %q reference %s (%s #%s, MasterID %s) — use Mark Done to adopt it",
					vendorLedger, chaLedger, rec.Reference, rec.VoucherType, rec.VoucherNumber, rec.MasterID,
				)
				check.Status = checkStatusBlock
				check.Passed = false
				check.Message = msg
				return check, nil, []string{msg}, nil
			}
		}
	}

	// 4. Non-blocking warning for same PrimaryRefNo + matching voucher amount
	var warnings []string
	if primRef := strings.TrimSpace(preview.PrimaryRefNo); primRef != "" && preview.TotalAmountINR > 0 {
		for _, rec := range records {
			if strings.EqualFold(strings.TrimSpace(rec.Reference), primRef) &&
				journalRecordMatchesAmount(rec, preview.TotalAmountINR) {
				w := fmt.Sprintf("Another Tally voucher (#%s, MasterID %s) shares reference %q and amount %d INR — verify this is a distinct vendor bill", rec.VoucherNumber, rec.MasterID, primRef, preview.TotalAmountINR)
				warnings = append(warnings, w)
				break
			}
		}
	}
	if len(warnings) > 0 {
		check.Status = checkStatusWarn
		check.Passed = true
		check.Message = strings.Join(warnings, "; ")
		return check, nil, nil, warnings
	}

	check.Message = fmt.Sprintf("No duplicate expense voucher found in Tally for FY %s to %s", fyStart, fyEnd)
	return check, nil, nil, nil
}

var expenseDateSuffixRe = regexp.MustCompile(
	`^(?:\d{1,2}[./-]\d{1,2}[./-](?:\d{2}|\d{4})|\d{4}[./-]\d{1,2}[./-]\d{1,2}|\d{1,2}[-\s][A-Za-z]{3}[-\s](?:\d{2}|\d{4}))$`,
)

func extractBaseInvoiceNo(sourceInvoiceNo, fallbackRef string) string {
	if s := strings.TrimSpace(sourceInvoiceNo); s != "" {
		return s
	}
	ref := strings.TrimSpace(fallbackRef)
	if ref == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToUpper(ref), "/TDS") {
		ref = strings.TrimSpace(ref[:len(ref)-4])
	}
	if idx := strings.LastIndex(ref, "/"); idx > 0 {
		if expenseDateSuffixRe.MatchString(strings.TrimSpace(ref[idx+1:])) {
			return strings.TrimSpace(ref[:idx])
		}
	}
	return ref
}

func matchesExpenseInvoiceRef(candidate, exactRef, baseInvoiceNo string) bool {
	cand := strings.TrimSpace(candidate)
	if cand == "" {
		return false
	}
	exact := strings.TrimSpace(exactRef)
	base := strings.TrimSpace(baseInvoiceNo)

	wantTDS := strings.HasSuffix(strings.ToUpper(exact), "/TDS") || strings.HasSuffix(strings.ToUpper(base), "/TDS")
	if !wantTDS && strings.HasSuffix(strings.ToUpper(cand), "/TDS") {
		return false
	}

	if exact != "" && strings.EqualFold(cand, exact) {
		return true
	}
	if base != "" && strings.EqualFold(cand, base) {
		return true
	}

	if base != "" && len(cand) > len(base) && strings.EqualFold(cand[:len(base)], base) {
		tail := cand[len(base):]
		switch tail[0] {
		case '/', '-', ' ', '\t':
		default:
			return false
		}
		suffix := strings.TrimSpace(tail)
		if strings.HasPrefix(suffix, "/") || strings.HasPrefix(suffix, "-") {
			suffix = strings.TrimSpace(suffix[1:])
		}
		lowerSuffix := strings.ToLower(suffix)
		for _, prefix := range []string{"dated ", "dt. ", "dt.", "dt "} {
			if strings.HasPrefix(lowerSuffix, prefix) {
				suffix = strings.TrimSpace(suffix[len(prefix):])
				break
			}
		}
		return expenseDateSuffixRe.MatchString(suffix)
	}
	return false
}

func findJournalLedgerAllocationBySide(rec TallyJournalVoucherRecord, ledgerName, exactRef, baseInvoiceNo string, wantDebit bool) *TallyJournalBillAllocation {
	targetLedger := strings.TrimSpace(ledgerName)
	if targetLedger == "" {
		return nil
	}
	for i := range rec.LedgerEntries {
		le := &rec.LedgerEntries[i]
		if !strings.EqualFold(strings.TrimSpace(le.LedgerName), targetLedger) {
			continue
		}
		for j := range le.BillAllocations {
			ba := &le.BillAllocations[j]
			if ba.IsDebit == wantDebit && matchesExpenseInvoiceRef(ba.Name, exactRef, baseInvoiceNo) {
				return ba
			}
		}
	}
	return nil
}

func hasJournalLedgerSide(rec TallyJournalVoucherRecord, ledgerName string, wantDebit bool) bool {
	target := strings.TrimSpace(ledgerName)
	if target == "" {
		return false
	}
	if len(rec.LedgerEntries) == 0 {
		if !wantDebit {
			return strings.EqualFold(strings.TrimSpace(rec.PartyLedgerName), target)
		}
		return false
	}
	for _, le := range rec.LedgerEntries {
		if strings.EqualFold(strings.TrimSpace(le.LedgerName), target) && le.IsDebit == wantDebit {
			return true
		}
	}
	return false
}

func matchesCHAReimbReference(ref, vendorRef, vendorInvNo string) bool {
	return matchesExpenseInvoiceRef(ref, vendorRef, vendorInvNo) ||
		matchesExpenseInvoiceRef(ref, vendorRef+"/TDS", vendorInvNo+"/TDS")
}

func findPendingBillMatchingInvoice(bills []TallyPendingBill, exactRef, baseInvoiceNo string, wantDebit bool) *TallyPendingBill {
	for i := range bills {
		if bills[i].IsDebit == wantDebit && matchesExpenseInvoiceRef(bills[i].Name, exactRef, baseInvoiceNo) {
			return &bills[i]
		}
	}
	return nil
}

func effectiveJournalAmountINR(rec TallyJournalVoucherRecord) int64 {
	if rec.AmountINR > 0 {
		return rec.AmountINR
	}
	var drSum, crSum int64
	for _, le := range rec.LedgerEntries {
		if le.IsDebit {
			drSum += le.AmountINR
		} else {
			crSum += le.AmountINR
		}
	}
	if drSum > 0 {
		return drSum
	}
	return crSum
}

func journalRecordMatchesAmount(rec TallyJournalVoucherRecord, targetINR int64) bool {
	if targetINR <= 0 {
		return false
	}
	if rec.AmountINR == targetINR {
		return true
	}
	var drSum, crSum int64
	for _, le := range rec.LedgerEntries {
		if le.IsDebit {
			drSum += le.AmountINR
		} else {
			crSum += le.AmountINR
		}
		if le.AmountINR == targetINR {
			return true
		}
	}
	return drSum == targetINR || crSum == targetINR
}
