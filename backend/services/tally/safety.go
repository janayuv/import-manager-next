package tally

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const (
	checkStatusPass    = "PASS"
	checkStatusWarn    = "WARN"
	checkStatusBlock   = "BLOCK"
	checkStatusSkipped = "SKIPPED"
)

// CheckLocalLockAndEligibility executes Check 1: verifies §3.1 shipment/BOE eligibility,
// source-hash currency (if expectedSourceHash is supplied), and ensures no active push lock
// exists in ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE'). Returns any latest XML_EXPORTED log ID
// for adoption in Check 5.
func CheckLocalLockAndEligibility(
	db *sql.DB,
	ctx models.BOECalculationContext,
	boe *models.BOEDetail,
	entryKind string,
	preview *models.TallyVoucherPreview,
	expectedSourceHash string,
	requireDelivery bool,
) (models.TallySafetyCheck, string, []string) {
	check := models.TallySafetyCheck{
		ID:     "local_lock_and_eligibility",
		Name:   "Local Lock & Eligibility",
		Status: checkStatusPass,
		Passed: true,
	}

	var blockReasons []string

	var containers ContainerDeliverySummary
	if db != nil && requireDelivery {
		if sum, cErr := loadContainerDeliverySummary(db, strings.TrimSpace(ctx.Shipment.ID)); cErr == nil {
			containers = sum
		}
	}

	eligible, badge := EvaluateEligibilityWithDelivery(ctx, boe, requireDelivery, containers)
	if !eligible {
		reason := fmt.Sprintf("shipment is not eligible for Tally push (%s)", badge)
		blockReasons = append(blockReasons, reason)
	}

	if exp := strings.TrimSpace(expectedSourceHash); exp != "" && preview != nil && preview.SourceHash != exp {
		blockReasons = append(blockReasons, "source data changed since preview was loaded — refresh preview before pushing")
	}

	shipmentID := strings.TrimSpace(ctx.Shipment.ID)
	kind := strings.ToUpper(strings.TrimSpace(entryKind))
	var xmlExportLogID string

	if db != nil && shipmentID != "" && kind != "" {
		var activeID, activeStatus, activeVchNo string
		lockQuery := fmt.Sprintf(`
			SELECT id, status, COALESCE(tally_voucher_number, '')
			FROM tally_voucher_logs
			WHERE shipment_id = ? AND entry_kind = ?
			  AND status IN (%s)
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 1`, activeLockStatusSQL)
		err := db.QueryRow(lockQuery, shipmentID, kind).Scan(&activeID, &activeStatus, &activeVchNo)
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
		} else if err != sql.ErrNoRows {
			blockReasons = append(blockReasons, fmt.Sprintf("failed to check active push lock: %v", err))
		}

		_ = db.QueryRow(`
			SELECT id
			FROM tally_voucher_logs
			WHERE shipment_id = ? AND entry_kind = ? AND status = 'XML_EXPORTED'
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 1`, shipmentID, kind,
		).Scan(&xmlExportLogID)
	}

	if len(blockReasons) > 0 {
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = strings.Join(blockReasons, "; ")
		return check, xmlExportLogID, blockReasons
	}

	if xmlExportLogID != "" {
		check.Message = fmt.Sprintf("Eligible and unlocked (prior XML export %s available for adoption if imported)", xmlExportLogID)
	} else {
		check.Message = "Shipment eligible and no active push lock"
	}
	return check, xmlExportLogID, nil
}

// CheckMathInputsAndBooksPeriod executes Check 2: validates normalized dates, Dr==Cr whole-INR
// balance, required ledgers/refs, tally_lock_date, live BooksFrom/EndingAt (when !offlineOnly),
// Manual voucher numbering block, and Indian FY mismatch warning vs BE date.
func CheckMathInputsAndBooksPeriod(
	preview *models.TallyVoucherPreview,
	ctx models.BOECalculationContext,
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
		msg := "voucher preview could not be constructed"
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, []string{msg}, nil
	}

	var blockReasons []string
	var warnings []string

	if preview.MissingDeliveryDate || strings.TrimSpace(preview.VoucherDate) == "" {
		blockReasons = append(blockReasons, "voucher date is required (shipment delivery date is missing)")
	} else {
		vDateNorm, err := validation.NormalizeDate(preview.VoucherDate)
		if err != nil || vDateNorm == "" {
			blockReasons = append(blockReasons, fmt.Sprintf("invalid voucher date %q", preview.VoucherDate))
		} else {
			preview.VoucherDate = vDateNorm
		}
	}

	if strings.TrimSpace(preview.InvoiceDateNormalized) == "" {
		blockReasons = append(blockReasons, "normalized invoice date is required")
	}
	if strings.TrimSpace(preview.BEDateNormalized) == "" {
		blockReasons = append(blockReasons, "normalized BE date is required")
	}
	if strings.TrimSpace(preview.PrimaryRefNo) == "" {
		blockReasons = append(blockReasons, "primary reference number is required")
	}
	if preview.EntryKind == EntryKindBOE && strings.TrimSpace(preview.BOERefNo) == "" {
		blockReasons = append(blockReasons, "BOE reference number is required")
	}
	if strings.TrimSpace(preview.Narration) == "" {
		blockReasons = append(blockReasons, "narration is required")
	}
	if strings.TrimSpace(preview.VoucherType) == "" {
		blockReasons = append(blockReasons, "voucher type is required")
	}

	if preview.EntryKind == EntryKindInvoice && strings.TrimSpace(preview.PartyLedgerName) == "" {
		blockReasons = append(blockReasons, "supplier ledger mapping is required")
	}

	blockReasons = append(blockReasons, checkPreviewLineBalance(preview, false)...)

	if preview.EntryKind == EntryKindBOE {
		if igstINR, _, _, err := computeBOEAmounts(ctx.Result); err != nil {
			blockReasons = append(blockReasons, err.Error())
		} else {
			var previewIGSTINR int64
			for _, ln := range preview.Lines {
				if ln.OmittedInXML || !strings.EqualFold(strings.TrimSpace(ln.DrCr), "Dr") {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(ln.Ledger), strings.TrimSpace(settings.IGSTLedger)) {
					previewIGSTINR += ln.AmountINR
				}
			}
			if previewIGSTINR != igstINR {
				blockReasons = append(blockReasons, fmt.Sprintf(
					"BOE IGST drift: BOE calculation IGST (%d INR) does not match Tally voucher IGST ledger line (%d INR)",
					igstINR, previewIGSTINR,
				))
			}
		}
	}

	blockReasons = append(blockReasons, checkVoucherLockDateAndPeriod(preview.VoucherDate, settings.TallyLockDate, loadedCompany, offlineOnly)...)
	blockReasons = append(blockReasons, checkManualVoucherNumbering(preview.VoucherType, preview.VoucherNumber, voucherTypes)...)

	// Indian FY boundary warning vs BE date
	if preview.VoucherDate != "" && preview.BEDateNormalized != "" {
		vFY, _, _, vErr := indianFinancialYear(preview.VoucherDate)
		bFY, _, _, bErr := indianFinancialYear(preview.BEDateNormalized)
		if vErr == nil && bErr == nil && vFY != bFY {
			warnings = append(warnings, fmt.Sprintf("Voucher date FY (%s) differs from Bill of Entry date FY (%s) — verify financial year boundary", vFY, bFY))
		}
	}

	if preview.InvoiceValueMismatchWarning != "" {
		warnings = append(warnings, preview.InvoiceValueMismatchWarning)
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

// CheckLoadedCompanyGUID executes Check 3: matches settings.TallyCompanyGUID (primary)
// or settings.TallyCompanyName (fallback with warning) against loaded Tally companies.
func CheckLoadedCompanyGUID(
	settings models.TallySettings,
	loadedCompanies []models.TallyLoadedCompany,
) (models.TallySafetyCheck, *models.TallyLoadedCompany, []string, []string) {
	check := models.TallySafetyCheck{
		ID:     "loaded_company_guid",
		Name:   "Loaded Tally Company Match",
		Status: checkStatusPass,
		Passed: true,
	}

	if len(loadedCompanies) == 0 {
		msg := "no company is currently loaded in Tally Prime"
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	cfgGUID := strings.TrimSpace(settings.TallyCompanyGUID)
	cfgName := strings.TrimSpace(settings.TallyCompanyName)

	if cfgGUID != "" {
		for i := range loadedCompanies {
			if strings.EqualFold(strings.TrimSpace(loadedCompanies[i].GUID), cfgGUID) {
				matched := loadedCompanies[i]
				var warnings []string
				if cfgName != "" && !strings.EqualFold(strings.TrimSpace(matched.Name), cfgName) {
					w := fmt.Sprintf("loaded Tally company name %q differs from saved name %q (matched by GUID)", matched.Name, cfgName)
					warnings = append(warnings, w)
					check.Status = checkStatusWarn
					check.Message = w
				} else {
					check.Message = fmt.Sprintf("Matched loaded company %q by GUID", matched.Name)
				}
				return check, &matched, nil, warnings
			}
		}
		loadedNames := make([]string, 0, len(loadedCompanies))
		for _, c := range loadedCompanies {
			loadedNames = append(loadedNames, fmt.Sprintf("%s (%s)", c.Name, c.GUID))
		}
		msg := fmt.Sprintf("configured Tally company GUID %q is not loaded in Tally Prime (loaded: %s)", cfgGUID, strings.Join(loadedNames, ", "))
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	if cfgName != "" {
		for i := range loadedCompanies {
			if strings.EqualFold(strings.TrimSpace(loadedCompanies[i].Name), cfgName) {
				matched := loadedCompanies[i]
				w := fmt.Sprintf("matched loaded Tally company %q by name (GUID not locked — save GUID in Tally Name Mapping for strict lock)", matched.Name)
				check.Status = checkStatusWarn
				check.Passed = true
				check.Message = w
				return check, &matched, nil, []string{w}
			}
		}
		msg := fmt.Sprintf("configured Tally company %q is not loaded in Tally Prime", cfgName)
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	msg := "Tally company lock is not configured — select a loaded company in Tally Name Mapping"
	check.Status = checkStatusBlock
	check.Passed = false
	check.Message = msg
	return check, nil, []string{msg}, nil
}

// CheckLiveMastersAndBillwise executes Check 4: fetches live Ledgers & VoucherTypes from Tally,
// verifies existence case-insensitively, canonicalizes spellings on preview, and for any line
// using 'Agst Ref', calls FetchPendingBills to block if missing or pending < lineAmountINR.
func CheckLiveMastersAndBillwise(
	ctx context.Context,
	client *TallyClient,
	companyName string,
	preview *models.TallyVoucherPreview,
) (models.TallySafetyCheck, []models.TallyVoucherType, []string, []string) {
	check := models.TallySafetyCheck{
		ID:     "live_masters_and_billwise",
		Name:   "Live Masters & Bill-wise Check",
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
	if preview == nil {
		msg := "voucher preview is nil"
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	ledgers, err := client.FetchLedgers(ctx, companyName)
	if err != nil {
		msg := fmt.Sprintf("failed to fetch live Tally ledgers: %v", err)
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}
	vtypes, err := client.FetchVoucherTypes(ctx, companyName)
	if err != nil {
		msg := fmt.Sprintf("failed to fetch live Tally voucher types: %v", err)
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	var blockReasons []string
	var warnings []string

	// Match VoucherType
	vtypeMap := make(map[string]models.TallyVoucherType, len(vtypes))
	for _, vt := range vtypes {
		key := strings.ToLower(strings.TrimSpace(vt.Name))
		if key != "" {
			vtypeMap[key] = vt
		}
	}
	if vt, ok := vtypeMap[strings.ToLower(strings.TrimSpace(preview.VoucherType))]; ok {
		preview.VoucherType = vt.Name
	} else {
		blockReasons = append(blockReasons, fmt.Sprintf("voucher type %q does not exist in Tally company %q", preview.VoucherType, companyName))
	}

	// Match Ledgers
	ledgerMap := make(map[string]models.TallyLedger, len(ledgers))
	for _, l := range ledgers {
		key := strings.ToLower(strings.TrimSpace(l.Name))
		if key != "" {
			ledgerMap[key] = l
		}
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
		ln.Ledger = liveLedger.Name
		ln.IsBillwiseOn = liveLedger.IsBillwiseOn
		if ln.IsPartyLedger {
			preview.PartyLedgerName = liveLedger.Name
		}

		if strings.EqualFold(strings.TrimSpace(ln.RefType), "Agst Ref") {
			if !liveLedger.IsBillwiseOn {
				blockReasons = append(blockReasons, fmt.Sprintf("ledger %q uses 'Agst Ref' but bill-by-bill tracking is disabled in Tally", liveLedger.Name))
				continue
			}
			bills, bErr := client.FetchPendingBills(ctx, companyName, liveLedger.Name)
			if bErr != nil {
				blockReasons = append(blockReasons, fmt.Sprintf("failed to fetch pending bills for %q: %v", liveLedger.Name, bErr))
				continue
			}
			var matchedBill *TallyPendingBill
			targetRef := strings.TrimSpace(ln.RefNo)
			for j := range bills {
				if strings.EqualFold(strings.TrimSpace(bills[j].Name), targetRef) {
					matchedBill = &bills[j]
					break
				}
			}
			if matchedBill == nil {
				blockReasons = append(blockReasons, fmt.Sprintf("Agst Ref pending bill %q not found in Tally for ledger %q", targetRef, liveLedger.Name))
			} else if matchedBill.PendingRupees < ln.AmountINR {
				blockReasons = append(blockReasons, fmt.Sprintf("Agst Ref bill %q pending amount (%d INR) is less than required (%d INR)", targetRef, matchedBill.PendingRupees, ln.AmountINR))
			}
		}
	}

	if len(blockReasons) > 0 {
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = strings.Join(blockReasons, "; ")
		return check, vtypes, blockReasons, warnings
	}

	check.Message = fmt.Sprintf("Verified %d live ledgers and voucher type %q in Tally", len(preview.Lines), preview.VoucherType)
	return check, vtypes, nil, warnings
}

// CheckLiveDuplicateAndAdopt executes Check 5: runs a filtered FY-wide FindExistingVoucher query.
// If an XML_EXPORTED prior log matches by REMOTEID in Tally, returns it for adoption as PUSHED;
// otherwise blocks on any duplicate match.
func CheckLiveDuplicateAndAdopt(
	ctx context.Context,
	client *TallyClient,
	companyName string,
	preview models.TallyVoucherPreview,
	xmlExportLogID string,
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

	existing, err := client.FindExistingVoucherWithNumber(
		ctx,
		companyName,
		fyStart,
		fyEnd,
		preview.VoucherType,
		preview.RemoteID,
		preview.PrimaryRefNo,
		preview.VoucherNumber,
		preview.TotalAmountINR,
	)
	if err != nil {
		msg := fmt.Sprintf("failed to check existing vouchers in Tally: %v", err)
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	if existing != nil {
		if xmlExportLogID != "" && existing.MatchedBy == "REMOTEID" {
			w := fmt.Sprintf("Found previously exported XML voucher in Tally by REMOTEID (MasterID %s, Voucher #%s) — will adopt as PUSHED", existing.MasterID, existing.VoucherNumber)
			check.Status = checkStatusWarn
			check.Passed = true
			check.Message = w
			return check, existing, nil, []string{w}
		}
		msg := fmt.Sprintf("duplicate voucher already exists in Tally (matched by %s, Voucher #%s, MasterID %s)", existing.MatchedBy, existing.VoucherNumber, existing.MasterID)
		check.Status = checkStatusBlock
		check.Passed = false
		check.Message = msg
		return check, nil, []string{msg}, nil
	}

	check.Message = fmt.Sprintf("No duplicate voucher found in Tally for FY %s to %s", fyStart, fyEnd)
	return check, nil, nil, nil
}

func indianFinancialYear(normalizedYYYYMMDD string) (label, fyStart, fyEnd string, err error) {
	norm, err := validation.NormalizeDate(normalizedYYYYMMDD)
	if err != nil || norm == "" {
		return "", "", "", fmt.Errorf("invalid date %q", normalizedYYYYMMDD)
	}
	t, err := time.Parse("2006-01-02", norm)
	if err != nil {
		return "", "", "", err
	}
	startYear := t.Year()
	if t.Month() < time.April {
		startYear--
	}
	label = fmt.Sprintf("%04d-%02d", startYear, (startYear+1)%100)
	fyStart = fmt.Sprintf("%04d-04-01", startYear)
	fyEnd = fmt.Sprintf("%04d-03-31", startYear+1)
	return label, fyStart, fyEnd, nil
}

func checkPreviewLineBalance(preview *models.TallyVoucherPreview, verifyBillAllocations bool) []string {
	var blockReasons []string
	var drSum, crSum int64
	var nonOmittedCount int

	for _, ln := range preview.Lines {
		if ln.OmittedInXML {
			continue
		}
		nonOmittedCount++
		if strings.TrimSpace(ln.Ledger) == "" {
			blockReasons = append(blockReasons, fmt.Sprintf("%s voucher line has empty ledger name", ln.DrCr))
		}
		if ln.AmountINR <= 0 {
			blockReasons = append(blockReasons, fmt.Sprintf("ledger %q amount must be positive, got %d", ln.Ledger, ln.AmountINR))
		}
		var signedLine int64
		switch ln.DrCr {
		case "Dr":
			drSum += ln.AmountINR
			signedLine = -ln.AmountINR
		case "Cr":
			crSum += ln.AmountINR
			signedLine = ln.AmountINR
		default:
			blockReasons = append(blockReasons, fmt.Sprintf("invalid Dr/Cr direction %q", ln.DrCr))
		}

		if verifyBillAllocations && ln.IsBillwiseOn && len(ln.BillAllocations) > 0 {
			var signedAlloc int64
			for _, alloc := range ln.BillAllocations {
				if strings.TrimSpace(alloc.RefNo) == "" {
					blockReasons = append(blockReasons, fmt.Sprintf("bill-wise ledger %q allocation requires a reference number", ln.Ledger))
				}
				if alloc.AmountINR <= 0 {
					blockReasons = append(blockReasons, fmt.Sprintf("bill allocation for ledger %q ref %q must have positive amount, got %d", ln.Ledger, alloc.RefNo, alloc.AmountINR))
				}
				switch strings.TrimSpace(alloc.DrCr) {
				case "Dr":
					signedAlloc -= alloc.AmountINR
				case "Cr":
					signedAlloc += alloc.AmountINR
				default:
					blockReasons = append(blockReasons, fmt.Sprintf("bill allocation for ledger %q ref %q has invalid Dr/Cr %q", ln.Ledger, alloc.RefNo, alloc.DrCr))
				}
			}
			if signedLine != 0 && signedAlloc != signedLine {
				blockReasons = append(blockReasons, fmt.Sprintf("bill allocation signed sum (%d) does not match line signed amount (%d) for ledger %q", signedAlloc, signedLine, ln.Ledger))
			}
		}
	}

	if nonOmittedCount < 2 {
		blockReasons = append(blockReasons, fmt.Sprintf("voucher requires at least 2 non-omitted ledger lines, got %d", nonOmittedCount))
	}
	if drSum <= 0 || drSum != crSum {
		blockReasons = append(blockReasons, fmt.Sprintf("voucher Dr/Cr imbalance: Dr=%d Cr=%d", drSum, crSum))
	}
	return blockReasons
}

func checkVoucherLockDateAndPeriod(
	voucherDate, lockDate string,
	loadedCompany *models.TallyLoadedCompany,
	offlineOnly bool,
) []string {
	var blockReasons []string
	if lockRaw := strings.TrimSpace(lockDate); lockRaw != "" && voucherDate != "" {
		lockNorm, err := validation.NormalizeDate(lockRaw)
		if err != nil || lockNorm == "" {
			blockReasons = append(blockReasons, fmt.Sprintf("configured Tally lock date %q is invalid", lockRaw))
		} else if voucherDate <= lockNorm {
			blockReasons = append(blockReasons, fmt.Sprintf("voucher date %s is on or before Tally lock date %s", voucherDate, lockNorm))
		}
	}

	if !offlineOnly && loadedCompany != nil && voucherDate != "" {
		if bf := strings.TrimSpace(loadedCompany.BooksFrom); bf != "" {
			if bfNorm, err := validation.NormalizeDate(bf); err == nil && bfNorm != "" {
				if voucherDate < bfNorm {
					blockReasons = append(blockReasons, fmt.Sprintf("voucher date %s is before company BooksFrom %s", voucherDate, bfNorm))
				}
			}
		}
		if sf := strings.TrimSpace(loadedCompany.StartingFrom); sf != "" {
			if sfNorm, err := validation.NormalizeDate(sf); err == nil && sfNorm != "" {
				if voucherDate < sfNorm {
					blockReasons = append(blockReasons, fmt.Sprintf("voucher date %s is before loaded Tally period start %s", voucherDate, sfNorm))
				}
			}
		}
		if ea := strings.TrimSpace(loadedCompany.EndingAt); ea != "" {
			if eaNorm, err := validation.NormalizeDate(ea); err == nil && eaNorm != "" {
				if voucherDate > eaNorm {
					blockReasons = append(blockReasons, fmt.Sprintf("voucher date %s is after loaded Tally period ending %s", voucherDate, eaNorm))
				}
			}
		}
	}
	return blockReasons
}

func checkManualVoucherNumbering(voucherType, voucherNumber string, voucherTypes []models.TallyVoucherType) []string {
	for _, vt := range voucherTypes {
		if strings.EqualFold(strings.TrimSpace(vt.Name), strings.TrimSpace(voucherType)) {
			lower := strings.ToLower(strings.TrimSpace(vt.NumberingMethod))
			isStrictManual := lower == "manual" || (strings.Contains(lower, "manual") && !strings.Contains(lower, "automatic"))
			if isStrictManual && strings.TrimSpace(voucherNumber) == "" {
				return []string{fmt.Sprintf("voucher type %q uses Manual numbering in Tally and no voucher number is supplied", vt.Name)}
			}
			break
		}
	}
	return nil
}
