package tally

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/pkg/finance/money"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/validation"
)

// GetExpenseMappings returns all configured service-provider and expense-type Tally ledger mappings.
func (s *Service) GetExpenseMappings() (models.TallyExpenseMappingsBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyExpenseMappingsBundle{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return models.TallyExpenseMappingsBundle{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyExpenseMappingsBundle{}, errors.New("database is not initialized")
	}
	return loadExpenseMappingsBundleWithQueryer(db)
}

// SaveExpenseMappings persists service-provider and expense-type (mode-aware) Tally ledger mappings
// inside a single transaction with audit logging.
func (s *Service) SaveExpenseMappings(in models.TallyExpenseMappingsInput) (models.TallyExpenseMappingsBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyExpenseMappingsBundle{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyExpenseMappingsBundle{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyExpenseMappingsBundle{}, errors.New("database is not initialized")
	}

	before, err := loadExpenseMappingsBundleWithQueryer(db)
	if err != nil {
		return models.TallyExpenseMappingsBundle{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		for _, sp := range in.ServiceProviderMappings {
			spID := strings.TrimSpace(sp.ServiceProviderID)
			if spID == "" {
				return errors.New("service provider mapping serviceProviderId is required")
			}
			ledger := strings.TrimSpace(sp.TallyLedgerName)
			if ledger == "" {
				if _, dErr := tx.Exec(`DELETE FROM tally_service_provider_mappings WHERE service_provider_id = ?`, spID); dErr != nil {
					return fmt.Errorf("delete service provider mapping %q: %w", spID, dErr)
				}
				continue
			}

			lineRefSrc := strings.ToUpper(strings.TrimSpace(sp.LineRefSource))
			if lineRefSrc == "" {
				lineRefSrc = RefSourceInherit
			}
			switch lineRefSrc {
			case RefSourceInherit, RefSourceShipmentInvoice, RefSourceVendorInvoice:
			default:
				return fmt.Errorf("invalid service provider lineRefSource %q (allowed: INHERIT, SHIPMENT_INVOICE, VENDOR_INVOICE)", sp.LineRefSource)
			}

			if _, uErr := tx.Exec(`
				INSERT INTO tally_service_provider_mappings (
					id, service_provider_id, tally_ledger_name, line_ref_source,
					tds_ledger, narration_template, updated_at, updated_by
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(service_provider_id) DO UPDATE SET
					tally_ledger_name = excluded.tally_ledger_name,
					line_ref_source = excluded.line_ref_source,
					tds_ledger = excluded.tds_ledger,
					narration_template = excluded.narration_template,
					updated_at = excluded.updated_at,
					updated_by = excluded.updated_by`,
				uuid.NewString(), spID, ledger, lineRefSrc,
				strings.TrimSpace(sp.TDSLedger), strings.TrimSpace(sp.NarrationTemplate),
				now, sess.UserID,
			); uErr != nil {
				return fmt.Errorf("upsert service provider mapping %q: %w", spID, uErr)
			}
		}

		for _, et := range in.ExpenseTypeMappings {
			etID := strings.TrimSpace(et.ExpenseTypeID)
			if etID == "" {
				return errors.New("expense type mapping expenseTypeId is required")
			}
			mode := strings.TrimSpace(et.ShipmentMode)
			ledger := strings.TrimSpace(et.TallyExpenseLedger)
			if ledger == "" {
				if _, dErr := tx.Exec(`DELETE FROM tally_expense_type_mappings WHERE expense_type_id = ? AND shipment_mode = ? COLLATE NOCASE`, etID, mode); dErr != nil {
					return fmt.Errorf("delete expense type mapping (%q, %q): %w", etID, mode, dErr)
				}
				continue
			}

			if _, uErr := tx.Exec(`
				INSERT INTO tally_expense_type_mappings (
					id, expense_type_id, shipment_mode, tally_expense_ledger,
					narration_label, updated_at, updated_by
				) VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(expense_type_id, shipment_mode) DO UPDATE SET
					shipment_mode = excluded.shipment_mode,
					tally_expense_ledger = excluded.tally_expense_ledger,
					narration_label = excluded.narration_label,
					updated_at = excluded.updated_at,
					updated_by = excluded.updated_by`,
				uuid.NewString(), etID, mode, ledger,
				strings.TrimSpace(et.NarrationLabel), now, sess.UserID,
			); uErr != nil {
				return fmt.Errorf("upsert expense type mapping (%q, %q): %w", etID, mode, uErr)
			}
		}

		afterTx, aLoadErr := loadExpenseMappingsBundleWithQueryer(tx)
		if aLoadErr != nil {
			return aLoadErr
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "tally_expense_mappings", "bulk", "UPDATE", sess.UserID, before, afterTx, nil); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.TallyExpenseMappingsBundle{}, err
	}
	return loadExpenseMappingsBundleWithQueryer(db)
}

// ListExpensePushLogs returns tally_expense_logs entries for expenseInvoiceID (or recent logs if empty).
func (s *Service) ListExpensePushLogs(expenseInvoiceID string) ([]models.TallyExpenseLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return nil, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.db
	if db == nil {
		return nil, errors.New("database is not initialized")
	}
	return queryExpensePushLogs(db, expenseInvoiceID)
}

// ListEligibleExpenseInvoices lists active expense invoices alongside eligibility, Needs Mapping flags,
// go-live legacy status, CHA group ordering, push/manual-done status, and post-push drift diffs.
func (s *Service) ListEligibleExpenseInvoices(search string) ([]models.TallyExpenseQueueRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return nil, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.db
	if db == nil {
		return nil, errors.New("database is not initialized")
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return nil, err
	}
	var goLiveNorm string
	if strings.TrimSpace(settings.ExpenseGoLiveDate) != "" {
		if norm, gErr := validation.NormalizeDate(settings.ExpenseGoLiveDate); gErr == nil {
			goLiveNorm = norm
		}
	}

	records, err := loadExpenseInvoiceQueueRecords(db, nil, search)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []models.TallyExpenseQueueRow{}, nil
	}

	bundle, err := loadExpenseMappingsBundleWithQueryer(db)
	if err != nil {
		return nil, err
	}
	spMap := make(map[string]models.TallyServiceProviderMapping, len(bundle.ServiceProviderMappings))
	for _, m := range bundle.ServiceProviderMappings {
		spMap[m.ServiceProviderID] = m
	}

	invIDs := make([]string, len(records))
	for i, r := range records {
		invIDs[i] = r.Invoice.ID
	}
	displayLogs, err := batchLoadRankedExpenseLogs(db, invIDs, false)
	if err != nil {
		return nil, err
	}
	baselineLogs, err := batchLoadRankedExpenseLogs(db, invIDs, true)
	if err != nil {
		return nil, err
	}

	// Build deterministic CHA group ordering (1 of N, 2 of N)
	type chaMember struct {
		invID   string
		invDate string
		created string
	}
	chaGroups := make(map[string][]chaMember)
	for _, rec := range records {
		inv := rec.Invoice
		if inv.IsPaidByClearingAgent && strings.TrimSpace(inv.ClearingAgentID) != "" && strings.TrimSpace(inv.CHAReimburseInvoiceNo) != "" {
			gKey := strings.TrimSpace(inv.ClearingAgentID) + ":" + strings.ToUpper(strings.TrimSpace(inv.CHAReimburseInvoiceNo))
			chaGroups[gKey] = append(chaGroups[gKey], chaMember{
				invID:   inv.ID,
				invDate: inv.InvoiceDate,
				created: inv.CreatedAt,
			})
		}
	}
	type chaPos struct {
		key   string
		index int
		count int
	}
	chaPosByInv := make(map[string]chaPos)
	for gKey, members := range chaGroups {
		sort.Slice(members, func(i, j int) bool {
			if members[i].invDate != members[j].invDate {
				return members[i].invDate < members[j].invDate
			}
			if members[i].created != members[j].created {
				return members[i].created < members[j].created
			}
			return members[i].invID < members[j].invID
		})
		for idx, m := range members {
			chaPosByInv[m.invID] = chaPos{key: gKey, index: idx + 1, count: len(members)}
		}
	}

	out := make([]models.TallyExpenseQueueRow, 0, len(records))
	for _, rec := range records {
		inv := rec.Invoice
		sh := rec.Shipment

		chaDateValid := true
		if inv.IsPaidByClearingAgent {
			if strings.TrimSpace(inv.CHAReimburseInvoiceDate) == "" {
				chaDateValid = false
			} else if _, cErr := validation.NormalizeDate(inv.CHAReimburseInvoiceDate); cErr != nil {
				chaDateValid = false
			}
		}

		eligible, badge := EvaluateExpenseEligibility(inv, chaDateValid)
		mappingIssues := evaluateExpenseMappingIssues(inv, sh.ShipmentMode, spMap, bundle.ExpenseTypeMappings)
		needsMapping := len(mappingIssues) > 0

		effBadge := badge
		if eligible && needsMapping {
			effBadge = "Needs Mapping"
		}

		isLegacy := false
		if goLiveNorm != "" {
			if invDateNorm, dErr := validation.NormalizeDate(inv.InvoiceDate); dErr == nil && invDateNorm != "" && invDateNorm < goLiveNorm {
				isLegacy = true
			}
		}

		var baseINR, gstINR, tdsINR, grossINR, netINR int64
		if len(inv.Lines) > 0 {
			if computed, cErr := computeExpenseWholeINR(inv); cErr == nil {
				baseINR = computed.sumExpensesINR
				gstINR = computed.cgstINR + computed.sgstINR + computed.igstINR
				tdsINR = computed.tdsINR
				grossINR = computed.grossINR
				netINR = computed.netPartyINR
			} else {
				baseINR = money.RoundNearestRupee(inv.BaseAmountPaise) / 100
				gstINR = money.RoundNearestRupee(inv.TotalCGSTPaise+inv.TotalSGSTPaise+inv.TotalIGSTPaise) / 100
				tdsINR = money.RoundNearestRupee(inv.TotalTDSPaise) / 100
				grossINR = money.RoundNearestRupee(inv.TotalAmountPaise) / 100
				netINR = money.RoundNearestRupee(inv.NetAmountPaise) / 100
			}
		}

		row := models.TallyExpenseQueueRow{
			ExpenseInvoiceID:        inv.ID,
			ShipmentID:              inv.ShipmentID,
			ShipmentInvoiceNo:       sh.InvoiceNumber,
			ShipmentInvoiceDate:     sh.InvoiceDate,
			ShipmentMode:            sh.ShipmentMode,
			SupplierID:              rec.Supplier.ID,
			SupplierName:            rec.Supplier.SupplierName,
			SupplierShortName:       rec.Supplier.ShortName,
			ServiceProviderID:       inv.ServiceProviderID,
			ServiceProviderName:     inv.ServiceProviderName,
			InvoiceNo:               inv.InvoiceNo,
			InvoiceDate:             inv.InvoiceDate,
			Currency:                inv.Currency,
			IsPaidByClearingAgent:   inv.IsPaidByClearingAgent,
			ClearingAgentID:         inv.ClearingAgentID,
			ClearingAgentName:       inv.ClearingAgentName,
			CHAReimburseInvoiceNo:   inv.CHAReimburseInvoiceNo,
			CHAReimburseInvoiceDate: inv.CHAReimburseInvoiceDate,
			BaseAmountINR:           baseINR,
			GSTAmountINR:            gstINR,
			TDSAmountINR:            tdsINR,
			GrossAmountINR:          grossINR,
			NetPayableINR:           netINR,
			IsLegacy:                isLegacy,
			Eligible:                eligible,
			NeedsMapping:            needsMapping,
			MappingIssues:           mappingIssues,
			EligibilityBadge:        effBadge,
		}
		if !eligible {
			row.IneligibleReason = badge
		}
		if rec.BOE != nil {
			row.BENumber = rec.BOE.BENumber
			row.BEDate = rec.BOE.BEDate
		}
		if pos, ok := chaPosByInv[inv.ID]; ok {
			row.CHAGroupKey = pos.key
			row.CHAGroupIndex = pos.index
			row.CHAGroupCount = pos.count
		}

		if billLog, ok := displayLogs[expenseKindKey{expenseInvoiceID: inv.ID, entryKind: EntryKindExpenseBill}]; ok {
			row.BillStatus = billLog.Status
			row.BillVoucherNumber = billLog.TallyVoucherNumber
			row.BillLogID = billLog.ID
		}
		if chaLog, ok := displayLogs[expenseKindKey{expenseInvoiceID: inv.ID, entryKind: EntryKindExpenseCHAReimb}]; ok {
			row.CHAStatus = chaLog.Status
			row.CHAVoucherNumber = chaLog.TallyVoucherNumber
			row.CHALogID = chaLog.ID
		}

		currentInputs, currentHash, hasInputs := computeCurrentExpenseSourceInputsBestEffort(inv)
		if billBase, ok := baselineLogs[expenseKindKey{expenseInvoiceID: inv.ID, entryKind: EntryKindExpenseBill}]; ok {
			if changed, diffs := evaluateExpenseKindDriftFromLog(EntryKindExpenseBill, &billBase, currentInputs, currentHash, hasInputs); changed {
				row.BillChangedAfterPush = true
				row.ChangedAfterPush = true
				row.DriftDiffs = append(row.DriftDiffs, diffs...)
			}
		}
		if chaBase, ok := baselineLogs[expenseKindKey{expenseInvoiceID: inv.ID, entryKind: EntryKindExpenseCHAReimb}]; ok {
			if changed, diffs := evaluateExpenseKindDriftFromLog(EntryKindExpenseCHAReimb, &chaBase, currentInputs, currentHash, hasInputs); changed {
				row.CHAChangedAfterPush = true
				row.ChangedAfterPush = true
				row.DriftDiffs = append(row.DriftDiffs, diffs...)
			}
		}

		out = append(out, row)
	}
	return out, nil
}

const (
	previewCompanyProbeTimeout = 2500 * time.Millisecond
	previewPendingBillsTimeout = 5 * time.Second
)

// PreviewExpenseVouchers builds EXPENSE_BILL and optional EXPENSE_CHA_REIMB previews alongside
// eligibility, mapping status, AUTO ref resolution reasons, and historical logs.
func (s *Service) PreviewExpenseVouchers(expenseInvoiceID string) (models.TallyExpensePreviews, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyExpensePreviews{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return models.TallyExpensePreviews{}, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyExpensePreviews{}, errors.New("database is not initialized")
	}

	ctxData, err := loadExpenseSafetyContext(db, compID, expenseInvoiceID)
	if err != nil {
		return models.TallyExpensePreviews{}, err
	}

	eligible, reason := EvaluateExpenseEligibility(ctxData.inv, ctxData.chaDateValid)
	mappingIssues := evaluateExpenseMappingIssues(ctxData.inv, ctxData.sh.ShipmentMode, ctxData.spMap, ctxData.etMappings)

	out := models.TallyExpensePreviews{
		ExpenseInvoiceID:      ctxData.inv.ID,
		ShipmentID:            ctxData.inv.ShipmentID,
		IsPaidByClearingAgent: ctxData.inv.IsPaidByClearingAgent,
		Eligible:              eligible,
		NeedsMapping:          len(mappingIssues) > 0,
		MappingIssues:         mappingIssues,
	}
	if !eligible {
		out.IneligibleReason = reason
	}

	// Best-effort quick live pending bill fetch when company is configured so AUTO ref types show live Tally reasons
	var pendingPartyBills, pendingCHABills []TallyPendingBill
	var partyLoaded, chaLoaded bool
	var partyOfflineReason string
	if strings.TrimSpace(ctxData.settings.TallyCompanyName) == "" && strings.TrimSpace(ctxData.settings.TallyCompanyGUID) == "" {
		partyOfflineReason = "Tally company not configured"
	} else if client, cErr := s.newTallyClient(ctxData.settings); cErr != nil {
		partyOfflineReason = "invalid Tally server URL"
	} else {
		probeCtx, probeCancel := context.WithTimeout(context.Background(), previewCompanyProbeTimeout)
		companies, compErr := client.GetLoadedCompanies(probeCtx)
		probeCancel()
		if compErr != nil {
			if errors.Is(compErr, context.DeadlineExceeded) {
				partyOfflineReason = "Tally Prime did not respond in time"
			} else {
				partyOfflineReason = "Tally Prime is offline or unreachable"
			}
		} else if _, matchedCo, blk, _ := CheckLoadedCompanyGUID(ctxData.settings, companies); len(blk) > 0 || matchedCo == nil {
			partyOfflineReason = "configured Tally company is not open in Tally Prime"
		} else {
			billsCtx, billsCancel := context.WithTimeout(context.Background(), previewPendingBillsTimeout)
			pl := strings.TrimSpace(ctxData.providerMapping.TallyLedgerName)
			if pl == "" {
				partyOfflineReason = "service provider ledger not mapped"
			} else if bills, bErr := client.FetchPendingBills(billsCtx, matchedCo.Name, pl); bErr == nil {
				pendingPartyBills = bills
				partyLoaded = true
			} else if errors.Is(bErr, context.DeadlineExceeded) {
				partyOfflineReason = "Tally pending-bills lookup timed out"
			} else {
				partyOfflineReason = fmt.Sprintf("Tally pending-bills lookup failed: %v", bErr)
			}
			if ctxData.inv.IsPaidByClearingAgent {
				if cl := strings.TrimSpace(ctxData.chaMapping.TallyLedgerName); cl != "" {
					if bills, bErr := client.FetchPendingBills(billsCtx, matchedCo.Name, cl); bErr == nil {
						pendingCHABills = bills
						chaLoaded = true
					}
				}
			}
			billsCancel()
		}
	}

	billIn := buildExpenseMapperInput(db, compID, EntryKindExpenseBill, ctxData, models.TallyExpensePushRequest{}, pendingPartyBills, partyLoaded, pendingCHABills, chaLoaded)
	billIn.PartyBillsOfflineReason = partyOfflineReason
	billPrev, billErr := BuildExpenseVoucherPreview(billIn)
	if billErr != nil {
		out.BillError = billErr.Error()
	} else {
		out.Bill = &billPrev
		out.PartyRefAutoReason = billPrev.AutoRefReason
	}

	if ctxData.inv.IsPaidByClearingAgent {
		chaReq := models.TallyExpensePushRequest{}
		if billErr == nil {
			chaReq.BillVoucherDate = billPrev.VoucherDate
		}
		if existingBillDate := lookupExpenseBillVoucherDate(db, ctxData.inv.ID); existingBillDate != "" {
			chaReq.BillVoucherDate = existingBillDate
		}
		chaIn := buildExpenseMapperInput(db, compID, EntryKindExpenseCHAReimb, ctxData, chaReq, pendingPartyBills, partyLoaded, pendingCHABills, chaLoaded)
		chaPrev, chaErr := BuildExpenseVoucherPreview(chaIn)
		if chaErr != nil {
			out.CHAError = chaErr.Error()
		} else {
			out.CHA = &chaPrev
			out.CHARefAutoReason = chaPrev.AutoRefReason
		}
	}

	if logs, lErr := queryExpensePushLogs(db, ctxData.inv.ID); lErr == nil {
		out.Logs = logs
	}
	return out, nil
}

// RunExpenseSafetyCheck runs the full 5-check pre-flight safety suite for an expense voucher push request.
func (s *Service) RunExpenseSafetyCheck(req models.TallyExpensePushRequest) (models.TallySafetyReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallySafetyReport{}, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermTallyPush); err != nil {
		return models.TallySafetyReport{}, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallySafetyReport{}, errors.New("database is not initialized")
	}

	eval, err := s.evaluateExpenseSafety(context.Background(), db, compID, req, false)
	if err != nil {
		return models.TallySafetyReport{}, err
	}
	return eval.report, nil
}

// ExportExpenseVoucherXML runs offline safety checks, builds Create-only Tally XML, and logs XML_EXPORTED.
func (s *Service) ExportExpenseVoucherXML(req models.TallyExpensePushRequest) (models.TallyXMLResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyXMLResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyXMLResult{}, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyXMLResult{}, errors.New("database is not initialized")
	}

	eval, err := s.evaluateExpenseSafety(context.Background(), db, compID, req, true)
	if err != nil {
		return models.TallyXMLResult{}, err
	}
	if !eval.report.CanExportXML || eval.preview == nil {
		return models.TallyXMLResult{
			EntryKind:           eval.report.EntryKind,
			BooksPeriodVerified: false,
			SafetyReport:        eval.report,
		}, fmt.Errorf("XML export blocked: %s", strings.Join(eval.report.BlockingReasons, "; "))
	}

	companyNameForXML := strings.TrimSpace(eval.settings.TallyCompanyName)
	xmlBytes, err := BuildCreateVoucherXML(companyNameForXML, *eval.preview, false)
	if err != nil {
		return models.TallyXMLResult{}, err
	}

	snapshotBytes, _ := json.Marshal(eval.preview.ExpenseSourceInputs)
	logID := uuid.NewString()
	now := time.Now().UTC().Format(time.RFC3339)

	chaRefTypeUsed := ""
	if eval.preview.EntryKind == EntryKindExpenseCHAReimb {
		chaRefTypeUsed = eval.preview.RefType
	}

	logRow := models.TallyExpenseLog{
		ID:                 logID,
		ExpenseInvoiceID:   eval.preview.ExpenseInvoiceID,
		ShipmentID:         eval.preview.ShipmentID,
		ClearingAgentID:    strings.TrimSpace(eval.inv.ClearingAgentID),
		EntryKind:          eval.preview.EntryKind,
		VoucherType:        eval.preview.VoucherType,
		VoucherDate:        eval.preview.VoucherDate,
		TotalAmountINR:     eval.preview.TotalAmountINR,
		PrimaryRefNo:       eval.preview.PrimaryRefNo,
		VendorRefNo:        eval.vendorRef,
		CHARefNo:           eval.chaRef,
		CHARefTypeUsed:     chaRefTypeUsed,
		PartyLedgerName:    eval.preview.PartyLedgerName,
		Narration:          eval.preview.Narration,
		RemoteID:           eval.preview.RemoteID,
		Status:             "XML_EXPORTED",
		TallyCompanyGUID:   strings.TrimSpace(eval.settings.TallyCompanyGUID),
		SourceHash:         eval.preview.SourceHash,
		SourceSnapshotJSON: string(snapshotBytes),
		RequestXML:         string(xmlBytes),
		PushedBy:           sess.UserID,
		PushedAt:           now,
	}

	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if iErr := insertExpenseLogTx(tx, logRow); iErr != nil {
			return iErr
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "tally_expense_logs", logID, "INSERT", sess.UserID, nil, logRow, map[string]any{"action": "XML_EXPORTED"}); aErr != nil {
				return aErr
			}
		}
		return nil
	})
	if err != nil {
		return models.TallyXMLResult{}, err
	}

	return models.TallyXMLResult{
		LogID:               logID,
		EntryKind:           eval.preview.EntryKind,
		FileName:            fmt.Sprintf("tally-%s-%s.xml", strings.ToLower(eval.preview.EntryKind), sanitizeFileSegment(eval.preview.ExpenseInvoiceID)),
		RemoteID:            eval.preview.RemoteID,
		TallyCompanyName:    companyNameForXML,
		BooksPeriodVerified: false,
		Notice:              "Books period not verified (offline XML export)",
		XMLContent:          string(xmlBytes),
		SafetyReport:        eval.report,
	}, nil
}

// PushExpenseVoucher runs all 5 live pre-flight checks under the service mutex, inserts a pre-HTTP
// PUSHING log row, sends the Create-only XML payload to Tally Prime, and records the outcome.
func (s *Service) PushExpenseVoucher(req models.TallyExpensePushRequest) (models.TallyPushResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyPushResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyPushResult{}, err
	}

	s.pushInProgress.Store(true)
	defer s.pushInProgress.Store(false)

	db := s.db
	compID := s.resolveCompanyIDLocked()
	return s.pushExpenseVoucherLocked(db, compID, sess, req)
}

// PushBothExpenseVouchers sequentially executes EXPENSE_BILL then EXPENSE_CHA_REIMB under the service
// mutex. After EXPENSE_BILL succeeds, EXPENSE_CHA_REIMB runs fresh live safety checks (re-fetching
// pending bills so Check 4 SETTLE sees the newly created vendor bills). Partial failure keeps Bill
// as PUSHED and reports CHA as FAILED/BLOCKED so CHA can be retried alone.
func (s *Service) PushBothExpenseVouchers(billReq, chaReq models.TallyExpensePushRequest) (models.TallyExpensePushBothResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyExpensePushBothResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyExpensePushBothResult{}, err
	}

	s.pushInProgress.Store(true)
	defer s.pushInProgress.Store(false)

	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyExpensePushBothResult{}, errors.New("database is not initialized")
	}

	if strings.TrimSpace(billReq.ExpenseInvoiceID) == "" {
		billReq.ExpenseInvoiceID = chaReq.ExpenseInvoiceID
	}
	if strings.TrimSpace(chaReq.ExpenseInvoiceID) == "" {
		chaReq.ExpenseInvoiceID = billReq.ExpenseInvoiceID
	}
	billReq.EntryKind = EntryKindExpenseBill
	chaReq.EntryKind = EntryKindExpenseCHAReimb

	billRes, billErr := s.pushExpenseVoucherLocked(db, compID, sess, billReq)
	if billErr != nil {
		billRes.EntryKind = EntryKindExpenseBill
		if billRes.Status == "" {
			billRes.Status = "FAILED"
		}
		if billRes.Message == "" {
			billRes.Message = billErr.Error()
		}
	}

	if strings.TrimSpace(chaReq.BillVoucherDate) == "" {
		if vDate := lookupExpenseBillVoucherDate(db, chaReq.ExpenseInvoiceID); vDate != "" {
			chaReq.BillVoucherDate = vDate
		} else if strings.TrimSpace(billReq.VoucherDate) != "" {
			chaReq.BillVoucherDate = billReq.VoucherDate
		}
	}

	chaRes, chaErr := s.pushExpenseVoucherLocked(db, compID, sess, chaReq)
	if chaErr != nil {
		chaRes.EntryKind = EntryKindExpenseCHAReimb
		if chaRes.Status == "" {
			chaRes.Status = "FAILED"
		}
		if chaRes.Message == "" {
			chaRes.Message = chaErr.Error()
		}
	}

	allOK := billErr == nil && chaErr == nil && billRes.Status == "PUSHED" && chaRes.Status == "PUSHED"
	summary := fmt.Sprintf("Bill: %s; CHA: %s", billRes.Status, chaRes.Status)

	return models.TallyExpensePushBothResult{
		Bill:         &billRes,
		CHA:          &chaRes,
		AllSucceeded: allOK,
		Summary:      summary,
	}, nil
}

func (s *Service) pushExpenseVoucherLocked(
	db *sql.DB,
	compID string,
	sess security.SessionInfo,
	req models.TallyExpensePushRequest,
) (models.TallyPushResult, error) {
	if db == nil {
		return models.TallyPushResult{}, errors.New("database is not initialized")
	}

	ctx := context.Background()
	eval, err := s.evaluateExpenseSafety(ctx, db, compID, req, false)
	if err != nil {
		return models.TallyPushResult{EntryKind: strings.ToUpper(strings.TrimSpace(req.EntryKind))}, err
	}

	if !eval.report.CanPush || eval.preview == nil || eval.matchedCompany == nil || eval.client == nil {
		msg := strings.Join(eval.report.BlockingReasons, "; ")
		if msg == "" {
			msg = "pre-flight safety check failed"
		}
		return models.TallyPushResult{
			EntryKind:    eval.report.EntryKind,
			Status:       "BLOCKED",
			Message:      msg,
			SafetyReport: eval.report,
		}, fmt.Errorf("push blocked: %s", msg)
	}

	preview := *eval.preview
	matchedCo := *eval.matchedCompany
	snapshotBytes, _ := json.Marshal(preview.ExpenseSourceInputs)
	now := time.Now().UTC().Format(time.RFC3339)

	chaRefTypeUsed := ""
	if preview.EntryKind == EntryKindExpenseCHAReimb {
		chaRefTypeUsed = preview.RefType
	}

	// Check 5 adoption: if prior XML_EXPORTED voucher was found in Tally by REMOTEID, adopt without re-creating
	if eval.adoptExisting != nil && eval.xmlExportLogID != "" {
		existing := *eval.adoptExisting
		xmlLogID := eval.xmlExportLogID

		err = transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
			beforeLog, bErr := loadExpenseLogByIDTx(tx, xmlLogID)
			if bErr != nil {
				return bErr
			}
			if _, uErr := tx.Exec(`
				UPDATE tally_expense_logs
				SET status = 'PUSHED',
				    tally_master_id = ?,
				    tally_voucher_number = ?,
				    tally_company_guid = ?,
				    voucher_type = ?,
				    voucher_date = ?,
				    total_amount_inr = ?,
				    primary_ref_no = ?,
				    vendor_ref_no = ?,
				    cha_ref_no = ?,
				    cha_ref_type_used = ?,
				    party_ledger_name = ?,
				    narration = ?,
				    source_hash = ?,
				    source_snapshot_json = ?,
				    error_message = '',
				    pushed_by = ?,
				    pushed_at = ?
				WHERE id = ?`,
				existing.MasterID, existing.VoucherNumber, matchedCo.GUID,
				preview.VoucherType, preview.VoucherDate, preview.TotalAmountINR,
				preview.PrimaryRefNo, eval.vendorRef, eval.chaRef, chaRefTypeUsed,
				preview.PartyLedgerName, preview.Narration, preview.SourceHash, string(snapshotBytes),
				sess.UserID, now, xmlLogID,
			); uErr != nil {
				return fmt.Errorf("adopt XML_EXPORTED expense log %q: %w", xmlLogID, uErr)
			}
			afterLog, aErr := loadExpenseLogByIDTx(tx, xmlLogID)
			if aErr != nil {
				return aErr
			}
			if s.audit != nil {
				if audErr := s.audit.RecordTableAuditTx(tx, "tally_expense_logs", xmlLogID, "UPDATE", sess.UserID, beforeLog, afterLog, map[string]any{
					"adopted":  true,
					"remoteId": preview.RemoteID,
				}); audErr != nil {
					return audErr
				}
			}
			return nil
		})
		if err != nil {
			return models.TallyPushResult{}, err
		}

		return models.TallyPushResult{
			LogID:              xmlLogID,
			EntryKind:          preview.EntryKind,
			Status:             "PUSHED",
			Adopted:            true,
			RemoteID:           preview.RemoteID,
			TallyMasterID:      existing.MasterID,
			TallyVoucherNumber: existing.VoucherNumber,
			Message:            fmt.Sprintf("Adopted previously exported XML expense voucher from Tally (Voucher #%s)", existing.VoucherNumber),
			SafetyReport:       eval.report,
		}, nil
	}

	xmlBytes, err := BuildCreateVoucherXML(matchedCo.Name, preview, false)
	if err != nil {
		return models.TallyPushResult{
			EntryKind:    preview.EntryKind,
			Status:       "BLOCKED",
			Message:      err.Error(),
			SafetyReport: eval.report,
		}, err
	}

	logID := uuid.NewString()
	pushingRow := models.TallyExpenseLog{
		ID:                 logID,
		ExpenseInvoiceID:   preview.ExpenseInvoiceID,
		ShipmentID:         preview.ShipmentID,
		ClearingAgentID:    strings.TrimSpace(eval.inv.ClearingAgentID),
		EntryKind:          preview.EntryKind,
		VoucherType:        preview.VoucherType,
		VoucherDate:        preview.VoucherDate,
		TotalAmountINR:     preview.TotalAmountINR,
		PrimaryRefNo:       preview.PrimaryRefNo,
		VendorRefNo:        eval.vendorRef,
		CHARefNo:           eval.chaRef,
		CHARefTypeUsed:     chaRefTypeUsed,
		PartyLedgerName:    preview.PartyLedgerName,
		Narration:          preview.Narration,
		RemoteID:           preview.RemoteID,
		Status:             "PUSHING",
		TallyCompanyGUID:   matchedCo.GUID,
		SourceHash:         preview.SourceHash,
		SourceSnapshotJSON: string(snapshotBytes),
		RequestXML:         string(xmlBytes),
		PushedBy:           sess.UserID,
		PushedAt:           now,
	}

	if err := transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if iErr := insertExpenseLogTx(tx, pushingRow); iErr != nil {
			return iErr
		}
		if s.audit != nil {
			if aErr := s.audit.RecordTableAuditTx(tx, "tally_expense_logs", logID, "INSERT", sess.UserID, nil, pushingRow, map[string]any{"phase": "PUSHING"}); aErr != nil {
				return aErr
			}
		}
		return nil
	}); err != nil {
		return models.TallyPushResult{}, err
	}

	outcome, sendErr := eval.client.SendCreateVoucher(ctx, xmlBytes)

	result := models.TallyPushResult{
		LogID:        logID,
		EntryKind:    preview.EntryKind,
		RemoteID:     preview.RemoteID,
		SafetyReport: eval.report,
	}

	if sendErr != nil {
		result.Status = "UNKNOWN"
		result.Message = fmt.Sprintf("Tally push timed out or transport failed (%v); run Verify in Tally", sendErr)
		if uErr := updateExpenseLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "UNKNOWN", "", "", 0, "", result.Message); uErr != nil {
			return result, uErr
		}
		return result, nil
	}

	respSummaryBytes, _ := json.Marshal(outcome)
	respSummary := string(respSummaryBytes)
	vchNo := firstNonEmpty(outcome.VoucherNumber, preview.VoucherNumber)

	if outcome.AlteredIncident {
		result.Status = "INCIDENT"
		result.TallyMasterID = outcome.MasterID
		result.TallyVoucherNumber = vchNo
		result.AlteredCount = outcome.Altered
		result.Message = fmt.Sprintf("CRITICAL: Tally reported ALTERED=%d for Create request (MasterID %s); run Verify in Tally or Reset Push Lock", outcome.Altered, outcome.MasterID)
		if uErr := updateExpenseLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "INCIDENT", outcome.MasterID, vchNo, outcome.Altered, respSummary, result.Message); uErr != nil {
			return result, uErr
		}
		return result, nil
	}

	if outcome.Success {
		result.Status = "PUSHED"
		result.TallyMasterID = outcome.MasterID
		result.TallyVoucherNumber = vchNo
		result.Message = fmt.Sprintf("Pushed %s voucher to Tally (MasterID %s, Voucher #%s)", preview.EntryKind, outcome.MasterID, vchNo)
		if uErr := updateExpenseLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "PUSHED", outcome.MasterID, vchNo, 0, respSummary, ""); uErr != nil {
			return result, uErr
		}
		return result, nil
	}

	errMsg := strings.TrimSpace(outcome.LineError)
	if errMsg == "" {
		errMsg = fmt.Sprintf("Tally rejected voucher (CREATED=%d, ALTERED=%d, ERRORS=%d, EXCEPTIONS=%d)", outcome.Created, outcome.Altered, outcome.Errors, outcome.Exceptions)
	}
	result.Status = "FAILED"
	result.Message = errMsg
	if uErr := updateExpenseLogOutcomeTx(db, s.audit, sess.UserID, pushingRow, "FAILED", outcome.MasterID, outcome.VoucherNumber, outcome.Altered, respSummary, errMsg); uErr != nil {
		return result, uErr
	}
	return result, nil
}

// VerifyExpensePushStatus queries live Tally by REMOTEID for an UNKNOWN, INCIDENT, or XML_EXPORTED
// expense log and resolves it to PUSHED (if found) or FAILED (if absent).
func (s *Service) VerifyExpensePushStatus(logID string) (models.TallyVerifyResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyVerifyResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}
	db := s.db
	if db == nil {
		return models.TallyVerifyResult{}, errors.New("database is not initialized")
	}

	logRow, err := loadExpenseLogByID(db, logID)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}
	switch logRow.Status {
	case "UNKNOWN", "INCIDENT", "XML_EXPORTED":
	case "MANUAL_DONE":
		return models.TallyVerifyResult{}, fmt.Errorf("cannot verify log %q: manual entries are not verified against Tally", logRow.ID)
	default:
		return models.TallyVerifyResult{}, fmt.Errorf("cannot verify log %q in status %q (only UNKNOWN, INCIDENT, or XML_EXPORTED can be verified)", logRow.ID, logRow.Status)
	}

	if err := checkConflictingExpenseActiveLock(db, logRow.ExpenseInvoiceID, logRow.EntryKind, logRow.ID); err != nil {
		return models.TallyVerifyResult{}, err
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}
	client, err := s.newTallyClient(settings)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}

	ctx := context.Background()
	companies, err := client.GetLoadedCompanies(ctx)
	if err != nil {
		return models.TallyVerifyResult{}, fmt.Errorf("fetch loaded Tally companies: %w", err)
	}
	_, matchedCo, blockReasons, _ := CheckLoadedCompanyGUID(settings, companies)
	if len(blockReasons) > 0 || matchedCo == nil {
		return models.TallyVerifyResult{}, errors.New(strings.Join(blockReasons, "; "))
	}

	_, fyStart, fyEnd, err := indianFinancialYear(logRow.VoucherDate)
	if err != nil {
		return models.TallyVerifyResult{}, err
	}

	existing, err := client.FindExistingVoucher(ctx, matchedCo.Name, fyStart, fyEnd, logRow.VoucherType, logRow.RemoteID, "", 0)
	if err != nil {
		return models.TallyVerifyResult{}, fmt.Errorf("query Tally by REMOTEID %q: %w", logRow.RemoteID, err)
	}

	res := models.TallyVerifyResult{
		LogID:          logRow.ID,
		RemoteID:       logRow.RemoteID,
		PreviousStatus: logRow.Status,
	}

	if existing != nil {
		res.FoundInTally = true
		res.CurrentStatus = "PUSHED"
		res.TallyMasterID = existing.MasterID
		res.TallyVoucherNumber = existing.VoucherNumber
		res.Message = fmt.Sprintf("Verified in Tally: found expense voucher #%s (MasterID %s)", existing.VoucherNumber, existing.MasterID)

		err = transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
			if cErr := checkConflictingExpenseActiveLock(tx, logRow.ExpenseInvoiceID, logRow.EntryKind, logRow.ID); cErr != nil {
				return cErr
			}
			if _, uErr := tx.Exec(`
				UPDATE tally_expense_logs
				SET status = 'PUSHED',
				    tally_master_id = ?,
				    tally_voucher_number = ?,
				    tally_company_guid = ?,
				    error_message = ''
				WHERE id = ?`,
				existing.MasterID, existing.VoucherNumber, matchedCo.GUID, logRow.ID,
			); uErr != nil {
				return fmt.Errorf("resolve expense log %q to PUSHED: %w", logRow.ID, uErr)
			}
			afterRow, aErr := loadExpenseLogByIDTx(tx, logRow.ID)
			if aErr != nil {
				return aErr
			}
			if s.audit != nil {
				return s.audit.RecordTableAuditTx(tx, "tally_expense_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
					"action":       "VERIFY_PUSH_STATUS",
					"foundInTally": true,
				})
			}
			return nil
		})
		if err != nil {
			return models.TallyVerifyResult{}, err
		}
		return res, nil
	}

	res.FoundInTally = false
	res.CurrentStatus = "FAILED"
	res.Message = fmt.Sprintf("Verified in Tally: no expense voucher found with REMOTEID %q; lock released", logRow.RemoteID)
	errMsg := res.Message

	err = transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`
			UPDATE tally_expense_logs
			SET status = 'FAILED',
			    error_message = ?
			WHERE id = ?`,
			errMsg, logRow.ID,
		); uErr != nil {
			return fmt.Errorf("resolve expense log %q to FAILED: %w", logRow.ID, uErr)
		}
		afterRow, aErr := loadExpenseLogByIDTx(tx, logRow.ID)
		if aErr != nil {
			return aErr
		}
		if s.audit != nil {
			return s.audit.RecordTableAuditTx(tx, "tally_expense_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
				"action":       "VERIFY_PUSH_STATUS",
				"foundInTally": false,
			})
		}
		return nil
	})
	if err != nil {
		return models.TallyVerifyResult{}, err
	}
	return res, nil
}

// ResetExpensePushLock confirms the voucher is absent in live Tally by REMOTEID and transitions
// a PUSHED or INCIDENT tally_expense_logs row to RESET.
func (s *Service) ResetExpensePushLock(logID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return err
	}
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		return errors.New("reset reason is required")
	}
	db := s.db
	if db == nil {
		return errors.New("database is not initialized")
	}

	logRow, err := loadExpenseLogByID(db, logID)
	if err != nil {
		return err
	}
	if logRow.Status != "PUSHED" && logRow.Status != "INCIDENT" {
		return fmt.Errorf("cannot reset push lock for expense log %q in status %q (allowed: PUSHED, INCIDENT)", logRow.ID, logRow.Status)
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return err
	}
	client, err := s.newTallyClient(settings)
	if err != nil {
		return err
	}

	ctx := context.Background()
	companies, err := client.GetLoadedCompanies(ctx)
	if err != nil {
		return fmt.Errorf("fetch loaded Tally companies: %w", err)
	}
	_, matchedCo, blockReasons, _ := CheckLoadedCompanyGUID(settings, companies)
	if len(blockReasons) > 0 || matchedCo == nil {
		return errors.New(strings.Join(blockReasons, "; "))
	}

	_, fyStart, fyEnd, err := indianFinancialYear(logRow.VoucherDate)
	if err != nil {
		return err
	}
	existing, err := client.FindExistingVoucher(ctx, matchedCo.Name, fyStart, fyEnd, logRow.VoucherType, logRow.RemoteID, "", 0)
	if err != nil {
		return fmt.Errorf("verify expense voucher absence in Tally before reset: %w", err)
	}
	if existing != nil {
		return fmt.Errorf("cannot reset push lock: voucher still exists in Tally (MasterID %s, Voucher #%s) — delete it in Tally first", existing.MasterID, existing.VoucherNumber)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	return transactions.WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`
			UPDATE tally_expense_logs
			SET status = 'RESET',
			    reset_reason = ?,
			    reset_by = ?,
			    reset_at = ?
			WHERE id = ?`,
			cleanReason, sess.UserID, now, logRow.ID,
		); uErr != nil {
			return fmt.Errorf("reset expense push lock for log %q: %w", logRow.ID, uErr)
		}
		afterRow, aErr := loadExpenseLogByIDTx(tx, logRow.ID)
		if aErr != nil {
			return aErr
		}
		if s.audit != nil {
			return s.audit.RecordTableAuditTx(tx, "tally_expense_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
				"action": "RESET_PUSH_LOCK",
				"reason": cleanReason,
			})
		}
		return nil
	})
}

// MarkExpenseManualDone records one or both expense vouchers (EXPENSE_BILL, EXPENSE_CHA_REIMB, BOTH)
// as manually entered in Tally Prime without requiring live Tally connectivity.
func (s *Service) MarkExpenseManualDone(req models.TallyExpenseManualDoneRequest) (models.TallyExpenseManualDoneResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyExpenseManualDoneResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyExpenseManualDoneResult{}, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyExpenseManualDoneResult{}, errors.New("database is not initialized")
	}
	return s.markExpenseManualDoneLocked(db, compID, sess, req)
}

// BulkMarkExpenseManualDone applies MarkExpenseManualDone across a batch of items (e.g., from ScanTallyExpenseMatches).
func (s *Service) BulkMarkExpenseManualDone(items []models.TallyExpenseManualDoneRequest) (models.TallyExpenseBulkManualDoneResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return models.TallyExpenseBulkManualDoneResult{}, errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return models.TallyExpenseBulkManualDoneResult{}, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return models.TallyExpenseBulkManualDoneResult{}, errors.New("database is not initialized")
	}
	if len(items) == 0 {
		return models.TallyExpenseBulkManualDoneResult{}, errors.New("at least one expense item is required")
	}

	out := models.TallyExpenseBulkManualDoneResult{
		Results: make([]models.TallyExpenseManualDoneResult, 0, len(items)),
	}
	for _, item := range items {
		res, mErr := s.markExpenseManualDoneLocked(db, compID, sess, item)
		if mErr != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s (%s): %v", strings.TrimSpace(item.ExpenseInvoiceID), strings.TrimSpace(item.EntryKind), mErr))
			continue
		}
		out.Results = append(out.Results, res)
		if res.Bill != nil {
			out.MarkedCount++
		}
		if res.CHA != nil {
			out.MarkedCount++
		}
		out.SkippedCount += len(res.Skipped)
	}

	out.Message = fmt.Sprintf("Marked %d manual expense voucher(s) done (%d skipped, %d error(s))", out.MarkedCount, out.SkippedCount, len(out.Errors))
	return out, nil
}

func (s *Service) markExpenseManualDoneLocked(
	db *sql.DB,
	compID string,
	sess security.SessionInfo,
	req models.TallyExpenseManualDoneRequest,
) (models.TallyExpenseManualDoneResult, error) {
	invID := strings.TrimSpace(req.ExpenseInvoiceID)
	if invID == "" {
		return models.TallyExpenseManualDoneResult{}, errors.New("expenseInvoiceId is required")
	}

	ctxData, err := loadExpenseSafetyContext(db, compID, invID)
	if err != nil {
		return models.TallyExpenseManualDoneResult{}, err
	}

	reqKind := strings.ToUpper(strings.TrimSpace(req.EntryKind))
	var kinds []string
	switch reqKind {
	case EntryKindExpenseBill:
		kinds = []string{EntryKindExpenseBill}
	case EntryKindExpenseCHAReimb:
		if !ctxData.inv.IsPaidByClearingAgent {
			return models.TallyExpenseManualDoneResult{}, errors.New("expense invoice is not marked as paid by a clearing agent")
		}
		kinds = []string{EntryKindExpenseCHAReimb}
	case EntryKindBoth:
		kinds = []string{EntryKindExpenseBill}
		if ctxData.inv.IsPaidByClearingAgent {
			kinds = append(kinds, EntryKindExpenseCHAReimb)
		}
	default:
		return models.TallyExpenseManualDoneResult{}, fmt.Errorf("invalid expense tally entry kind %q (allowed: EXPENSE_BILL, EXPENSE_CHA_REIMB, BOTH)", req.EntryKind)
	}

	operatorVoucherDate := ""
	if rawDate := strings.TrimSpace(req.VoucherDate); rawDate != "" {
		norm, dErr := validation.NormalizeDate(rawDate)
		if dErr != nil || norm == "" {
			return models.TallyExpenseManualDoneResult{}, fmt.Errorf("invalid voucher date %q", rawDate)
		}
		operatorVoucherDate = norm
	}

	trimmedMasterID := strings.TrimSpace(req.TallyMasterID)
	trimmedVoucherNo := strings.TrimSpace(req.TallyVoucherNumber)
	trimmedNote := strings.TrimSpace(req.Note)

	currentInputs, currentHash, hasInputs := computeCurrentExpenseSourceInputsBestEffort(ctxData.inv)
	sourceHash := ""
	sourceSnapshotJSON := ""
	if hasInputs {
		if snapBytes, mErr := json.Marshal(currentInputs); mErr == nil {
			sourceHash = currentHash
			sourceSnapshotJSON = string(snapBytes)
		}
	}

	previewsByKind := make(map[string]*models.TallyVoucherPreview, len(kinds))
	for _, kind := range kinds {
		mapperIn := buildExpenseMapperInput(db, compID, kind, ctxData, models.TallyExpensePushRequest{
			ExpenseInvoiceID: invID,
			EntryKind:        kind,
			VoucherDate:      operatorVoucherDate,
			Narration:        trimmedNote,
		}, nil, false, nil, false)
		if p, pErr := BuildExpenseVoucherPreview(mapperIn); pErr == nil {
			previewsByKind[kind] = &p
		}
	}

	vendorRef := buildVendorRefFallback(ctxData.inv)
	chaRef := buildCHARefFallback(ctxData.inv)
	now := time.Now().UTC().Format(time.RFC3339)

	var result models.TallyExpenseManualDoneResult
	var markedKinds []string

	err = transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		result = models.TallyExpenseManualDoneResult{ExpenseInvoiceID: invID}
		markedKinds = nil

		lockQuery := fmt.Sprintf(`
			SELECT id, status, COALESCE(tally_voucher_number, '')
			FROM tally_expense_logs
			WHERE expense_invoice_id = ? AND entry_kind = ?
			  AND status IN (%s)
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 1`, activeLockStatusSQL)

		for _, kind := range kinds {
			var activeID, activeStatus, activeVchNo string
			qErr := tx.QueryRow(lockQuery, invID, kind).Scan(&activeID, &activeStatus, &activeVchNo)
			if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
				return fmt.Errorf("check active expense tally lock for %s: %w", kind, qErr)
			}
			if qErr == nil && isActiveLockStatus(activeStatus) {
				switch activeStatus {
				case "PUSHING":
					return fmt.Errorf("cannot mark %s done manually: a push is already in progress (log %s)", kind, activeID)
				case "UNKNOWN":
					return fmt.Errorf("cannot mark %s done manually: previous push status is UNKNOWN — run Verify in Tally first (log %s)", kind, activeID)
				case "INCIDENT":
					return fmt.Errorf("cannot mark %s done manually: previous push recorded an ALTERED incident — verify or reset lock first (log %s)", kind, activeID)
				case "PUSHED", "MANUAL_DONE":
					if reqKind == EntryKindBoth {
						result.Skipped = append(result.Skipped, kind)
						continue
					}
					if activeStatus == "PUSHED" {
						if activeVchNo != "" {
							return fmt.Errorf("%s voucher is already pushed (Voucher #%s, log %s)", kind, activeVchNo, activeID)
						}
						return fmt.Errorf("%s voucher is already pushed (log %s)", kind, activeID)
					}
					if activeVchNo != "" {
						return fmt.Errorf("%s voucher is already marked done manually (Voucher #%s, log %s)", kind, activeVchNo, activeID)
					}
					return fmt.Errorf("%s voucher is already marked done manually (log %s)", kind, activeID)
				}
			}

			vType := ctxData.settings.ExpenseVoucherType
			vDate := operatorVoucherDate
			totalAmt := int64(0)
			primaryRef := vendorRef
			partyLedger := strings.TrimSpace(ctxData.providerMapping.TallyLedgerName)
			chaRefTypeUsed := ""
			chaRefVal := ""
			if kind == EntryKindExpenseCHAReimb {
				chaRefVal = chaRef
				partyLedger = strings.TrimSpace(ctxData.chaMapping.TallyLedgerName)
				if vendorRef != "" {
					primaryRef = vendorRef + "/TDS"
				}
			}

			if p := previewsByKind[kind]; p != nil {
				if strings.TrimSpace(p.VoucherType) != "" {
					vType = p.VoucherType
				}
				if vDate == "" {
					vDate = strings.TrimSpace(p.VoucherDate)
				}
				totalAmt = p.TotalAmountINR
				primaryRef = p.PrimaryRefNo
				if strings.TrimSpace(p.PartyLedgerName) != "" {
					partyLedger = p.PartyLedgerName
				}
				if kind == EntryKindExpenseCHAReimb {
					chaRefTypeUsed = p.RefType
				}
			}

			logID := uuid.NewString()
			logRow := models.TallyExpenseLog{
				ID:                 logID,
				ExpenseInvoiceID:   invID,
				ShipmentID:         ctxData.inv.ShipmentID,
				ClearingAgentID:    strings.TrimSpace(ctxData.inv.ClearingAgentID),
				EntryKind:          kind,
				VoucherType:        vType,
				VoucherDate:        vDate,
				TotalAmountINR:     totalAmt,
				PrimaryRefNo:       primaryRef,
				VendorRefNo:        vendorRef,
				CHARefNo:           chaRefVal,
				CHARefTypeUsed:     chaRefTypeUsed,
				PartyLedgerName:    partyLedger,
				Narration:          trimmedNote,
				RemoteID:           "MANUAL-" + uuid.NewString(),
				Status:             "MANUAL_DONE",
				TallyMasterID:      trimmedMasterID,
				TallyVoucherNumber: trimmedVoucherNo,
				TallyCompanyGUID:   strings.TrimSpace(ctxData.settings.TallyCompanyGUID),
				SourceHash:         sourceHash,
				SourceSnapshotJSON: sourceSnapshotJSON,
				PushedBy:           sess.UserID,
				PushedAt:           now,
			}

			if iErr := insertExpenseLogTx(tx, logRow); iErr != nil {
				return iErr
			}
			if s.audit != nil {
				if aErr := s.audit.RecordTableAuditTx(tx, "tally_expense_logs", logID, "INSERT", sess.UserID, nil, logRow, map[string]any{"action": "MARK_MANUAL_DONE"}); aErr != nil {
					return aErr
				}
			}

			rowCopy := logRow
			if kind == EntryKindExpenseBill {
				result.Bill = &rowCopy
			} else {
				result.CHA = &rowCopy
			}
			markedKinds = append(markedKinds, kind)
		}
		return nil
	})
	if err != nil {
		return models.TallyExpenseManualDoneResult{}, err
	}

	switch {
	case len(markedKinds) == 0 && len(result.Skipped) > 0:
		result.Message = fmt.Sprintf("Entries already completed (skipped: %s)", strings.Join(result.Skipped, ", "))
	case len(result.Skipped) > 0:
		result.Message = fmt.Sprintf("Marked %s done manually (skipped: %s)", strings.Join(markedKinds, ", "), strings.Join(result.Skipped, ", "))
	default:
		result.Message = fmt.Sprintf("Marked %s done manually", strings.Join(markedKinds, " and "))
	}
	return result, nil
}

// UndoExpenseManualDone transitions a MANUAL_DONE tally_expense_logs row to RESET with a required
// reason and audit trail, without requiring live Tally connectivity.
func (s *Service) UndoExpenseManualDone(logID, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return errWaitingForCompanySwitch
	}
	sess, err := s.requirePerm(security.PermTallyPush)
	if err != nil {
		return err
	}
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		return errors.New("undo reason is required")
	}
	db := s.db
	if db == nil {
		return errors.New("database is not initialized")
	}

	logRow, err := loadExpenseLogByID(db, logID)
	if err != nil {
		return err
	}
	if logRow.Status != "MANUAL_DONE" {
		return fmt.Errorf("cannot undo manual entry for expense log %q in status %q (only MANUAL_DONE can be undone)", logRow.ID, logRow.Status)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	return transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, uErr := tx.Exec(`
			UPDATE tally_expense_logs
			SET status = 'RESET',
			    reset_reason = ?,
			    reset_by = ?,
			    reset_at = ?
			WHERE id = ?`,
			cleanReason, sess.UserID, now, logRow.ID,
		); uErr != nil {
			return fmt.Errorf("undo manual expense entry for log %q: %w", logRow.ID, uErr)
		}
		afterRow, aErr := loadExpenseLogByIDTx(tx, logRow.ID)
		if aErr != nil {
			return aErr
		}
		if s.audit != nil {
			return s.audit.RecordTableAuditTx(tx, "tally_expense_logs", logRow.ID, "UPDATE", sess.UserID, logRow, afterRow, map[string]any{
				"action": "UNDO_MANUAL_DONE",
				"reason": cleanReason,
			})
		}
		return nil
	})
}

// ScanTallyExpenseMatches performs a read-only (data.read) FY-wide Journal allocation scan in live
// Tally Prime across visible/requested expense invoices and proposes MANUAL_DONE adoption matches.
func (s *Service) ScanTallyExpenseMatches(expenseInvoiceIDs []string) ([]models.TallyExpenseScanMatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.switching {
		return nil, errWaitingForCompanySwitch
	}
	if _, err := s.requirePerm(security.PermDataRead); err != nil {
		return nil, err
	}
	db := s.db
	compID := s.resolveCompanyIDLocked()
	if db == nil {
		return nil, errors.New("database is not initialized")
	}

	cleanIDs := make([]string, 0, len(expenseInvoiceIDs))
	seenID := make(map[string]struct{}, len(expenseInvoiceIDs))
	for _, raw := range expenseInvoiceIDs {
		id := strings.TrimSpace(raw)
		if id != "" {
			if _, ok := seenID[id]; !ok {
				seenID[id] = struct{}{}
				cleanIDs = append(cleanIDs, id)
			}
		}
	}
	// An explicit empty slice (e.g. 0 visible filtered UI rows) yields 0 matches without
	// falling back to scanning hidden/legacy rows; pass nil to scan all eligible invoices.
	if expenseInvoiceIDs != nil && len(cleanIDs) == 0 {
		return []models.TallyExpenseScanMatch{}, nil
	}

	records, err := loadExpenseInvoiceQueueRecords(db, cleanIDs, "")
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []models.TallyExpenseScanMatch{}, nil
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return nil, err
	}
	settings = withDefaultTallySettings(settings)

	bundle, err := loadExpenseMappingsBundleWithQueryer(db)
	if err != nil {
		return nil, err
	}
	spMap := make(map[string]models.TallyServiceProviderMapping, len(bundle.ServiceProviderMappings))
	for _, m := range bundle.ServiceProviderMappings {
		spMap[m.ServiceProviderID] = m
	}

	invIDs := make([]string, len(records))
	for i, rec := range records {
		invIDs[i] = rec.Invoice.ID
	}
	activeLocks, err := batchLoadActiveExpenseLocks(db, invIDs)
	if err != nil {
		return nil, err
	}

	type scanCandidate struct {
		rec            expenseQueueRecord
		kind           string
		fyLabel        string
		fyStart        string
		fyEnd          string
		remoteID       string
		vendorRef      string
		chaRef         string
		vendorInvNo    string
		chaInvNo       string
		vendorLedger   string
		chaLedger      string
		expectedAmtINR int64
	}

	var candidates []scanCandidate
	for _, rec := range records {
		inv := rec.Invoice
		chaDateNorm := ""
		chaDateValid := true
		if inv.IsPaidByClearingAgent {
			if norm, cErr := validation.NormalizeDate(inv.CHAReimburseInvoiceDate); cErr != nil || norm == "" {
				chaDateValid = false
			} else {
				chaDateNorm = norm
			}
		}
		if ok, _ := EvaluateExpenseEligibility(inv, chaDateValid); !ok {
			continue
		}
		invDateNorm, dErr := validation.NormalizeDate(inv.InvoiceDate)
		if dErr != nil || invDateNorm == "" {
			continue
		}
		amounts, aErr := computeExpenseWholeINR(inv)
		if aErr != nil {
			continue
		}

		vendorInvNo := strings.TrimSpace(inv.InvoiceNo)
		vendorRef := fmt.Sprintf("%s/%s", vendorInvNo, formatDDMMYY(invDateNorm))
		vendorLedger := strings.TrimSpace(spMap[inv.ServiceProviderID].TallyLedgerName)

		if !activeLocks[expenseKindKey{expenseInvoiceID: inv.ID, entryKind: EntryKindExpenseBill}] {
			fyLabel, fyStart, fyEnd, fyErr := indianFinancialYear(invDateNorm)
			if fyErr == nil {
				candidates = append(candidates, scanCandidate{
					rec:            rec,
					kind:           EntryKindExpenseBill,
					fyLabel:        fyLabel,
					fyStart:        fyStart,
					fyEnd:          fyEnd,
					remoteID:       buildExpenseRemoteID(compID, inv.ID, EntryKindExpenseBill),
					vendorRef:      vendorRef,
					vendorInvNo:    vendorInvNo,
					vendorLedger:   vendorLedger,
					expectedAmtINR: amounts.grossINR,
				})
			}
		}

		if inv.IsPaidByClearingAgent && chaDateNorm != "" && !activeLocks[expenseKindKey{expenseInvoiceID: inv.ID, entryKind: EntryKindExpenseCHAReimb}] {
			fyLabel, fyStart, fyEnd, fyErr := indianFinancialYear(chaDateNorm)
			if fyErr == nil {
				chaInvNo := strings.TrimSpace(inv.CHAReimburseInvoiceNo)
				chaRef := fmt.Sprintf("%s/%s", chaInvNo, formatDDMMYY(chaDateNorm))
				chaLedger := strings.TrimSpace(spMap[inv.ClearingAgentID].TallyLedgerName)
				candidates = append(candidates, scanCandidate{
					rec:            rec,
					kind:           EntryKindExpenseCHAReimb,
					fyLabel:        fyLabel,
					fyStart:        fyStart,
					fyEnd:          fyEnd,
					remoteID:       buildExpenseRemoteID(compID, inv.ID, EntryKindExpenseCHAReimb),
					vendorRef:      vendorRef,
					chaRef:         chaRef,
					vendorInvNo:    vendorInvNo,
					chaInvNo:       chaInvNo,
					vendorLedger:   vendorLedger,
					chaLedger:      chaLedger,
					expectedAmtINR: amounts.netPartyINR,
				})
			}
		}
	}

	if len(candidates) == 0 {
		return []models.TallyExpenseScanMatch{}, nil
	}

	client, err := s.newTallyClient(settings)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	companies, err := client.GetLoadedCompanies(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch loaded Tally companies: %w", err)
	}
	_, matchedCo, blockReasons, _ := CheckLoadedCompanyGUID(settings, companies)
	if len(blockReasons) > 0 || matchedCo == nil {
		return nil, errors.New(strings.Join(blockReasons, "; "))
	}

	cachedVTypes, _ := loadCachedVoucherTypes(db)
	if liveVTypes, vtErr := client.FetchVoucherTypes(ctx, matchedCo.Name); vtErr == nil && len(liveVTypes) > 0 {
		cachedVTypes = liveVTypes
	}
	journalTypes := collectJournalVoucherTypes(settings.ExpenseVoucherType, cachedVTypes)

	journalByFY := make(map[string][]TallyJournalVoucherRecord)
	for _, cand := range candidates {
		if _, loaded := journalByFY[cand.fyLabel]; loaded {
			continue
		}
		vouchers, jErr := client.FetchJournalVouchersInFY(ctx, matchedCo.Name, cand.fyStart, cand.fyEnd, journalTypes)
		if jErr != nil {
			return nil, fmt.Errorf("scan Tally Journal vouchers for FY %s: %w", cand.fyLabel, jErr)
		}
		journalByFY[cand.fyLabel] = vouchers
	}

	matches := make([]models.TallyExpenseScanMatch, 0)
	for _, cand := range candidates {
		vouchers := journalByFY[cand.fyLabel]
		var matched *TallyJournalVoucherRecord
		matchedBy := ""
		tallyAmt := int64(0)

		// 1. RemoteID match
		if cand.remoteID != "" {
			for i := range vouchers {
				if strings.EqualFold(strings.TrimSpace(vouchers[i].RemoteID), cand.remoteID) {
					matched = &vouchers[i]
					matchedBy = "REMOTEID"
					tallyAmt = effectiveJournalAmountINR(vouchers[i])
					break
				}
			}
		}

		// 2. Allocation & Reference scan match
		if matched == nil {
			for i := range vouchers {
				v := &vouchers[i]
				if cand.kind == EntryKindExpenseBill {
					if alloc := findJournalLedgerAllocationBySide(*v, cand.vendorLedger, cand.vendorRef, cand.vendorInvNo, false); alloc != nil {
						matched = v
						matchedBy = "ALLOCATION_MATCH"
						tallyAmt = alloc.AmountINR
						if tallyAmt == 0 {
							tallyAmt = effectiveJournalAmountINR(*v)
						}
						break
					}
					if hasJournalLedgerSide(*v, cand.vendorLedger, false) &&
						matchesExpenseInvoiceRef(v.Reference, cand.vendorRef, cand.vendorInvNo) {
						matched = v
						matchedBy = "REFERENCE_MATCH"
						tallyAmt = effectiveJournalAmountINR(*v)
						break
					}
				} else {
					vAlloc := findJournalLedgerAllocationBySide(*v, cand.vendorLedger, cand.vendorRef, cand.vendorInvNo, true)
					cAlloc := findJournalLedgerAllocationBySide(*v, cand.chaLedger, cand.chaRef, cand.chaInvNo, false)
					if vAlloc != nil && (vAlloc.BillType == "" || strings.EqualFold(vAlloc.BillType, "Agst Ref")) && cAlloc != nil {
						matched = v
						matchedBy = "ALLOCATION_MATCH"
						tallyAmt = effectiveJournalAmountINR(*v)
						if tallyAmt == 0 {
							tallyAmt = cAlloc.AmountINR
						}
						break
					}
					if hasJournalLedgerSide(*v, cand.vendorLedger, true) &&
						hasJournalLedgerSide(*v, cand.chaLedger, false) &&
						matchesCHAReimbReference(v.Reference, cand.vendorRef, cand.vendorInvNo) {
						matched = v
						matchedBy = "REFERENCE_MATCH"
						tallyAmt = effectiveJournalAmountINR(*v)
						break
					}
				}
			}
		}

		if matched == nil {
			continue
		}

		partyName := cand.vendorLedger
		if cand.kind == EntryKindExpenseCHAReimb {
			partyName = cand.chaLedger
		}

		matches = append(matches, models.TallyExpenseScanMatch{
			ExpenseInvoiceID:    cand.rec.Invoice.ID,
			EntryKind:           cand.kind,
			InvoiceNo:           cand.rec.Invoice.InvoiceNo,
			InvoiceDate:         cand.rec.Invoice.InvoiceDate,
			ServiceProviderName: cand.rec.Invoice.ServiceProviderName,
			VendorRefNo:         cand.vendorRef,
			CHARefNo:            cand.chaRef,
			PartyLedgerName:     partyName,
			TallyMasterID:       matched.MasterID,
			TallyVoucherNumber:  matched.VoucherNumber,
			TallyVoucherType:    matched.VoucherType,
			TallyVoucherDate:    matched.Date,
			MatchedBy:           matchedBy,
			ExpectedAmountINR:   cand.expectedAmtINR,
			TallyAmountINR:      tallyAmt,
			Message: fmt.Sprintf(
				"Matched Tally %s #%s (MasterID %s) via %s",
				matched.VoucherType, matched.VoucherNumber, matched.MasterID, matchedBy,
			),
		})
	}

	return matches, nil
}

// --- Internal safety orchestration & persistence helpers ---

type expenseSafetyContext struct {
	inv             models.ExpenseInvoice
	sh              models.Shipment
	sup             models.Supplier
	boe             *models.BOEDetail
	sp              models.ServiceProvider
	cha             *models.ServiceProvider
	settings        models.TallySettings
	spMap           map[string]models.TallyServiceProviderMapping
	etMappings      []models.TallyExpenseTypeMapping
	providerMapping models.TallyServiceProviderMapping
	chaMapping      models.TallyServiceProviderMapping
	billwiseMap     map[string]bool
	cachedVTypes    []models.TallyVoucherType
	companyGSTIN    string
	companyState    string
	chaDateValid    bool
	chaDateNorm     string
	hasLocalCHARef  bool
	hasLocalCHATDS  bool
}

type expenseSafetyEvalResult struct {
	report         models.TallySafetyReport
	preview        *models.TallyVoucherPreview
	settings       models.TallySettings
	inv            models.ExpenseInvoice
	matchedCompany *models.TallyLoadedCompany
	client         *TallyClient
	xmlExportLogID string
	adoptExisting  *TallyExistingVoucher
	vendorRef      string
	chaRef         string
}

func (s *Service) evaluateExpenseSafety(
	ctx context.Context,
	db *sql.DB,
	compID string,
	req models.TallyExpensePushRequest,
	offlineOnly bool,
) (expenseSafetyEvalResult, error) {
	kind := strings.ToUpper(strings.TrimSpace(req.EntryKind))
	if kind != EntryKindExpenseBill && kind != EntryKindExpenseCHAReimb {
		return expenseSafetyEvalResult{}, fmt.Errorf("invalid expense tally entry kind %q", req.EntryKind)
	}

	ctxData, err := loadExpenseSafetyContext(db, compID, req.ExpenseInvoiceID)
	if err != nil {
		return expenseSafetyEvalResult{}, err
	}

	buildPreview := func(pendingParty, pendingCHA []TallyPendingBill, partyLoaded, chaLoaded bool, partyOfflineReason string) (*models.TallyVoucherPreview, error) {
		in := buildExpenseMapperInput(db, compID, kind, ctxData, req, pendingParty, partyLoaded, pendingCHA, chaLoaded)
		in.PartyBillsOfflineReason = partyOfflineReason
		p, pErr := BuildExpenseVoucherPreview(in)
		if pErr != nil {
			return nil, pErr
		}
		return &p, nil
	}

	previewPtr, previewErr := buildPreview(nil, nil, false, false, "")

	report := models.TallySafetyReport{
		ShipmentID:          ctxData.inv.ShipmentID,
		EntryKind:           kind,
		LivePushEnabled:     ctxData.settings.LivePushEnabled,
		BooksPeriodVerified: false,
	}

	// Check 1: Local lock, eligibility, and parent EXPENSE_BILL dependency for CHA
	chk1, xmlLogID, chk1BillDate, blk1, warn1 := CheckExpenseLocalLockAndEligibility(
		db, ctxData.inv, ctxData.chaDateValid, kind, previewPtr, req.ExpectedSourceHash, offlineOnly,
	)

	effectiveBillDate := firstNonEmpty(chk1BillDate, req.BillVoucherDate)
	if chk1BillDate != "" && req.BillVoucherDate != chk1BillDate {
		req.BillVoucherDate = chk1BillDate
		if rebuilt, rErr := buildPreview(nil, nil, false, false, ""); rErr == nil {
			previewPtr = rebuilt
		}
	}
	vendorRef := buildVendorRefFallback(ctxData.inv)
	chaRef := buildCHARefFallback(ctxData.inv)

	if offlineOnly {
		chk2, blk2, warn2 := checkExpenseMathInputsAndBooksPeriodWithState(
			previewPtr, ctxData.inv, ctxData.sp, ctxData.companyGSTIN, ctxData.companyState,
			ctxData.chaDateNorm, effectiveBillDate, ctxData.settings, ctxData.cachedVTypes, nil, true,
		)
		if previewErr != nil && len(blk2) == 0 {
			blk2 = append(blk2, previewErr.Error())
			chk2.Status = checkStatusBlock
			chk2.Passed = false
			chk2.Message = previewErr.Error()
		}

		var detChk6 []models.TallyAIAuditFinding
		if ctxData.settings.AIFirewallEnabled {
			detChk6 = runDeterministicExpenseFirewall(db, ctxData.inv, ctxData.settings, previewPtr)
		}
		chk6, blk6, warn6 := buildCheck6Firewall(db, targetKindExpenseVoucher, ctxData.inv.ID, kind, ctxData.settings, previewPtr, detChk6)

		report.Checks = []models.TallySafetyCheck{
			chk1,
			chk2,
			{ID: "loaded_company_guid", Name: "Loaded Tally Company Match", Status: checkStatusSkipped, Passed: true, Message: "Skipped in offline XML export mode"},
			{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: true, Message: "Skipped in offline XML export mode"},
			{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: true, Message: "Skipped in offline XML export mode"},
			chk6,
		}
		report.BlockingReasons = append(report.BlockingReasons, blk1...)
		report.BlockingReasons = append(report.BlockingReasons, blk2...)
		report.BlockingReasons = append(report.BlockingReasons, blk6...)
		report.Warnings = append(report.Warnings, warn1...)
		report.Warnings = append(report.Warnings, warn2...)
		report.Warnings = append(report.Warnings, warn6...)
		report.Warnings = append(report.Warnings, "Books period not verified (offline XML export)")
		report.CanExportXML = len(report.BlockingReasons) == 0 && previewPtr != nil
		report.CanPush = false

		return expenseSafetyEvalResult{
			report:         report,
			preview:        previewPtr,
			settings:       ctxData.settings,
			inv:            ctxData.inv,
			xmlExportLogID: xmlLogID,
			vendorRef:      vendorRef,
			chaRef:         chaRef,
		}, nil
	}

	var client *TallyClient
	var matchedCo *models.TallyLoadedCompany
	var chk3, chk4, chk5 models.TallySafetyCheck
	var blk3, blk4, blk5 []string
	var warn3, warn4, warn5 []string
	var liveVTypes []models.TallyVoucherType
	var adoptExisting *TallyExistingVoucher

	client, clientErr := s.newTallyClient(ctxData.settings)
	if clientErr != nil {
		msg := fmt.Sprintf("invalid Tally server configuration: %v", clientErr)
		chk3 = models.TallySafetyCheck{ID: "loaded_company_guid", Name: "Loaded Tally Company Match", Status: checkStatusBlock, Passed: false, Message: msg}
		chk4 = models.TallySafetyCheck{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: false, Message: msg}
		chk5 = models.TallySafetyCheck{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: false, Message: msg}
		blk3 = []string{msg}
	} else {
		companies, compErr := client.GetLoadedCompanies(ctx)
		if compErr != nil {
			msg := fmt.Sprintf("Tally Prime unreachable (%v)", compErr)
			chk3 = models.TallySafetyCheck{ID: "loaded_company_guid", Name: "Loaded Tally Company Match", Status: checkStatusBlock, Passed: false, Message: msg}
			chk4 = models.TallySafetyCheck{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: false, Message: "Skipped because Tally is unreachable"}
			chk5 = models.TallySafetyCheck{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: false, Message: "Skipped because Tally is unreachable"}
			blk3 = []string{msg}
		} else {
			chk3, matchedCo, blk3, warn3 = CheckLoadedCompanyGUID(ctxData.settings, companies)
			if matchedCo != nil && previewPtr != nil {
				liveLedgers, lErr := client.FetchLedgers(ctx, matchedCo.Name)
				var vtErr error
				if lErr == nil {
					if ctxData.billwiseMap == nil {
						ctxData.billwiseMap = make(map[string]bool, len(liveLedgers))
					}
					for _, l := range liveLedgers {
						if key := strings.ToLower(strings.TrimSpace(l.Name)); key != "" {
							ctxData.billwiseMap[key] = l.IsBillwiseOn
						}
					}
					liveVTypes, vtErr = client.FetchVoucherTypes(ctx, matchedCo.Name)
				}

				// Fetch live pending bills for AUTO RefType resolution before Check 4/5
				var pendingParty, pendingCHA []TallyPendingBill
				var partyLoaded, chaLoaded bool
				var partyOfflineReason string
				if kind == EntryKindExpenseBill && strings.TrimSpace(ctxData.providerMapping.TallyLedgerName) != "" &&
					strings.TrimSpace(req.PartyRefTypeOverride) == "" {
					if bills, bErr := client.FetchPendingBills(ctx, matchedCo.Name, ctxData.providerMapping.TallyLedgerName); bErr == nil {
						pendingParty = bills
						partyLoaded = true
					} else if errors.Is(bErr, context.DeadlineExceeded) {
						partyOfflineReason = "Tally pending-bills lookup timed out"
					} else {
						partyOfflineReason = fmt.Sprintf("Tally pending-bills lookup failed: %v", bErr)
					}
				}
				if kind == EntryKindExpenseCHAReimb && strings.TrimSpace(ctxData.chaMapping.TallyLedgerName) != "" &&
					strings.TrimSpace(req.CHARefTypeOverride) == "" {
					if bills, bErr := client.FetchPendingBills(ctx, matchedCo.Name, ctxData.chaMapping.TallyLedgerName); bErr == nil {
						pendingCHA = bills
						chaLoaded = true
					}
				}
				var rebuildErr error
				if lErr == nil || partyLoaded || chaLoaded || partyOfflineReason != "" {
					if rebuilt, rErr := buildPreview(pendingParty, pendingCHA, partyLoaded, chaLoaded, partyOfflineReason); rErr == nil {
						previewPtr = rebuilt
					} else {
						rebuildErr = rErr
						previewErr = rErr
					}
				}

				switch {
				case lErr != nil:
					chk4, liveVTypes, blk4, warn4 = expenseLiveMastersBlockResult(fmt.Sprintf("failed to fetch live Tally ledgers: %v", lErr))
				case vtErr != nil:
					chk4, liveVTypes, blk4, warn4 = expenseLiveMastersBlockResult(fmt.Sprintf("failed to fetch live Tally voucher types: %v", vtErr))
				case rebuildErr != nil:
					chk4, liveVTypes, blk4, warn4 = expenseLiveMastersBlockResult(rebuildErr.Error())
				default:
					chk4, liveVTypes, blk4, warn4 = checkExpenseLiveMastersAndBillwiseWithMasters(ctx, client, matchedCo.Name, previewPtr, liveLedgers, liveVTypes)
				}
				if ctxData.settings.LiveDuplicateCheckEnabled {
					vTypesForScan := ctxData.cachedVTypes
					if len(liveVTypes) > 0 {
						vTypesForScan = liveVTypes
					}
					journalTypes := collectJournalVoucherTypes(previewPtr.VoucherType, vTypesForScan)
					chk5, adoptExisting, blk5, warn5 = CheckExpenseLiveDuplicateAndAdopt(
						ctx, client, matchedCo.Name, *previewPtr, journalTypes,
						vendorRef, ctxData.providerMapping.TallyLedgerName,
						chaRef, ctxData.chaMapping.TallyLedgerName,
						xmlLogID,
					)
				} else {
					chk5 = models.TallySafetyCheck{
						ID:      "live_duplicate_check",
						Name:    "Live Tally Duplicate Check",
						Status:  checkStatusSkipped,
						Passed:  true,
						Message: "Disabled in Tally Settings (Check 5 skipped)",
					}
				}
			} else {
				skipMsg := "Skipped because configured Tally company is not loaded"
				if previewErr != nil {
					skipMsg = previewErr.Error()
				}
				chk4 = models.TallySafetyCheck{ID: "live_masters_and_billwise", Name: "Live Masters & Bill-wise Check", Status: checkStatusSkipped, Passed: false, Message: skipMsg}
				chk5 = models.TallySafetyCheck{ID: "live_duplicate_check", Name: "Live Tally Duplicate Check", Status: checkStatusSkipped, Passed: false, Message: skipMsg}
			}
		}
	}

	vTypesForCheck2 := ctxData.cachedVTypes
	if len(liveVTypes) > 0 {
		vTypesForCheck2 = liveVTypes
	}
	chk2, blk2, warn2 := checkExpenseMathInputsAndBooksPeriodWithState(
		previewPtr, ctxData.inv, ctxData.sp, ctxData.companyGSTIN, ctxData.companyState,
		ctxData.chaDateNorm, effectiveBillDate, ctxData.settings, vTypesForCheck2, matchedCo, false,
	)
	if previewErr != nil && len(blk2) == 0 {
		blk2 = append(blk2, previewErr.Error())
		chk2.Status = checkStatusBlock
		chk2.Passed = false
		chk2.Message = previewErr.Error()
	}

	// Offline export readiness checks only offline Check 1 + Check 2
	_, offlineChk1LogID, offlineBillDate, offlineBlk1, _ := CheckExpenseLocalLockAndEligibility(
		db, ctxData.inv, ctxData.chaDateValid, kind, previewPtr, req.ExpectedSourceHash, true,
	)
	_ = offlineChk1LogID
	_, offlineBlk2, _ := checkExpenseMathInputsAndBooksPeriodWithState(
		previewPtr, ctxData.inv, ctxData.sp, ctxData.companyGSTIN, ctxData.companyState,
		ctxData.chaDateNorm, firstNonEmpty(offlineBillDate, req.BillVoucherDate), ctxData.settings, ctxData.cachedVTypes, nil, true,
	)
	report.CanExportXML = len(offlineBlk1) == 0 && len(offlineBlk2) == 0 && previewPtr != nil

	if matchedCo != nil {
		report.BooksPeriodVerified = true
	}

	var detChk6 []models.TallyAIAuditFinding
	if ctxData.settings.AIFirewallEnabled {
		detChk6 = runDeterministicExpenseFirewall(db, ctxData.inv, ctxData.settings, previewPtr)
	}
	chk6, blk6, warn6 := buildCheck6Firewall(db, targetKindExpenseVoucher, ctxData.inv.ID, kind, ctxData.settings, previewPtr, detChk6)

	report.Checks = []models.TallySafetyCheck{chk1, chk2, chk3, chk4, chk5, chk6}
	if !ctxData.settings.LivePushEnabled {
		gateMsg := "Live Tally push is disabled (Phase 1a mode) — Administrator must enable Live Push in Tally Name Mapping"
		report.Checks = append(report.Checks, models.TallySafetyCheck{
			ID:      "live_push_enabled",
			Name:    "Live Push Gate (Phase 1b)",
			Status:  checkStatusBlock,
			Passed:  false,
			Message: gateMsg,
		})
		report.BlockingReasons = append(report.BlockingReasons, gateMsg)
	}

	for _, b := range [][]string{blk1, blk2, blk3, blk4, blk5, blk6} {
		report.BlockingReasons = append(report.BlockingReasons, b...)
	}
	for _, w := range [][]string{warn1, warn2, warn3, warn4, warn5, warn6} {
		report.Warnings = append(report.Warnings, w...)
	}
	report.CanPush = ctxData.settings.LivePushEnabled && len(report.BlockingReasons) == 0 && previewPtr != nil && matchedCo != nil

	return expenseSafetyEvalResult{
		report:         report,
		preview:        previewPtr,
		settings:       ctxData.settings,
		inv:            ctxData.inv,
		matchedCompany: matchedCo,
		client:         client,
		xmlExportLogID: xmlLogID,
		adoptExisting:  adoptExisting,
		vendorRef:      vendorRef,
		chaRef:         chaRef,
	}, nil
}

func loadExpenseSafetyContext(db *sql.DB, compID, expenseInvoiceID string) (expenseSafetyContext, error) {
	invID := strings.TrimSpace(expenseInvoiceID)
	if invID == "" {
		return expenseSafetyContext{}, errors.New("expenseInvoiceId is required")
	}

	recs, err := loadExpenseInvoiceQueueRecords(db, []string{invID}, "")
	if err != nil {
		return expenseSafetyContext{}, err
	}
	if len(recs) == 0 {
		return expenseSafetyContext{}, fmt.Errorf("expense invoice %q not found", invID)
	}
	rec := recs[0]

	sp, err := loadServiceProviderByID(db, rec.Invoice.ServiceProviderID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return expenseSafetyContext{}, fmt.Errorf("load service provider %q: %w", rec.Invoice.ServiceProviderID, err)
	}
	var cha *models.ServiceProvider
	if cid := strings.TrimSpace(rec.Invoice.ClearingAgentID); cid != "" {
		loadedCHA, cErr := loadServiceProviderByID(db, cid)
		if cErr == nil {
			cha = &loadedCHA
		}
	}

	settings, err := loadTallySettings(db)
	if err != nil {
		return expenseSafetyContext{}, err
	}
	settings = withDefaultTallySettings(settings)

	bundle, err := loadExpenseMappingsBundleWithQueryer(db)
	if err != nil {
		return expenseSafetyContext{}, err
	}
	spMap := make(map[string]models.TallyServiceProviderMapping, len(bundle.ServiceProviderMappings))
	for _, m := range bundle.ServiceProviderMappings {
		spMap[m.ServiceProviderID] = m
	}

	chaDateValid := true
	chaDateNorm := ""
	if rec.Invoice.IsPaidByClearingAgent {
		if norm, cErr := validation.NormalizeDate(rec.Invoice.CHAReimburseInvoiceDate); cErr != nil || norm == "" {
			chaDateValid = false
		} else {
			chaDateNorm = norm
		}
	}

	hasLocalCHARef, hasLocalCHATDS := queryLocalCHARefLogs(db, rec.Invoice, chaDateNorm)

	coGSTIN, coState := loadActiveCompanyTaxIdentity(db, compID)
	return expenseSafetyContext{
		inv:             rec.Invoice,
		sh:              rec.Shipment,
		sup:             rec.Supplier,
		boe:             rec.BOE,
		sp:              sp,
		cha:             cha,
		settings:        settings,
		spMap:           spMap,
		etMappings:      bundle.ExpenseTypeMappings,
		providerMapping: spMap[rec.Invoice.ServiceProviderID],
		chaMapping:      spMap[rec.Invoice.ClearingAgentID],
		billwiseMap:     loadLedgerBillwiseMap(db),
		cachedVTypes:    func() []models.TallyVoucherType { vt, _ := loadCachedVoucherTypes(db); return vt }(),
		companyGSTIN:    coGSTIN,
		companyState:    coState,
		chaDateValid:    chaDateValid,
		chaDateNorm:     chaDateNorm,
		hasLocalCHARef:  hasLocalCHARef,
		hasLocalCHATDS:  hasLocalCHATDS,
	}, nil
}

func buildExpenseMapperInput(
	db *sql.DB,
	compID, entryKind string,
	ctxData expenseSafetyContext,
	req models.TallyExpensePushRequest,
	pendingParty []TallyPendingBill,
	partyLoaded bool,
	pendingCHA []TallyPendingBill,
	chaLoaded bool,
) ExpenseMapperInput {
	var numberingMethod string
	_ = db.QueryRow(`SELECT numbering_method FROM tally_voucher_type_cache WHERE name = ? COLLATE NOCASE`, strings.TrimSpace(ctxData.settings.ExpenseVoucherType)).Scan(&numberingMethod)

	return ExpenseMapperInput{
		CompanyID:               compID,
		EntryKind:               entryKind,
		Invoice:                 ctxData.inv,
		Shipment:                ctxData.sh,
		Supplier:                ctxData.sup,
		BOE:                     ctxData.boe,
		ServiceProvider:         ctxData.sp,
		ClearingAgent:           ctxData.cha,
		Settings:                ctxData.settings,
		ProviderMapping:         ctxData.providerMapping,
		ClearingAgentMapping:    ctxData.chaMapping,
		ExpenseTypeMappings:     ctxData.etMappings,
		LedgerBillwise:          ctxData.billwiseMap,
		NumberingMethod:         strings.TrimSpace(numberingMethod),
		PendingPartyBills:       pendingParty,
		PartyBillsLoaded:        partyLoaded,
		PendingCHABills:         pendingCHA,
		CHABillsLoaded:          chaLoaded,
		HasLocalCHARefLog:       ctxData.hasLocalCHARef,
		HasLocalCHATDSRefLog:    ctxData.hasLocalCHATDS,
		BillVoucherDate:         req.BillVoucherDate,
		VoucherDateOverride:     req.VoucherDate,
		VoucherNumberOverride:   req.VoucherNumber,
		PrimaryRefNoOverride:    req.PrimaryRefNo,
		NarrationOverride:       req.Narration,
		PartyRefTypeOverride:    req.PartyRefTypeOverride,
		CHARefTypeOverride:      req.CHARefTypeOverride,
		BillAllocationOverrides: req.BillAllocationOverrides,
	}
}

func queryLocalCHARefLogs(db *sql.DB, inv models.ExpenseInvoice, chaDateNorm string) (hasRef, hasTDS bool) {
	if !inv.IsPaidByClearingAgent || strings.TrimSpace(inv.ClearingAgentID) == "" ||
		strings.TrimSpace(inv.CHAReimburseInvoiceNo) == "" || chaDateNorm == "" {
		return false, false
	}
	chaRef := fmt.Sprintf("%s/%s", strings.TrimSpace(inv.CHAReimburseInvoiceNo), formatDDMMYY(chaDateNorm))
	var cnt int
	_ = db.QueryRow(`
		SELECT COUNT(*)
		FROM tally_expense_logs
		WHERE clearing_agent_id = ?
		  AND LOWER(cha_ref_no) = LOWER(?)
		  AND expense_invoice_id != ?
		  AND entry_kind = ?
		  AND status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE','XML_EXPORTED')`,
		strings.TrimSpace(inv.ClearingAgentID), chaRef, inv.ID, EntryKindExpenseCHAReimb,
	).Scan(&cnt)
	if cnt == 0 {
		return false, false
	}
	var tdsCnt int
	_ = db.QueryRow(`
		SELECT COUNT(*)
		FROM tally_expense_logs tel
		JOIN expense_invoices ei ON ei.id = tel.expense_invoice_id
		WHERE tel.clearing_agent_id = ?
		  AND LOWER(tel.cha_ref_no) = LOWER(?)
		  AND tel.expense_invoice_id != ?
		  AND tel.entry_kind = ?
		  AND tel.status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE','XML_EXPORTED')
		  AND COALESCE(ei.total_tds_amount_paise, 0) > 0`,
		strings.TrimSpace(inv.ClearingAgentID), chaRef, inv.ID, EntryKindExpenseCHAReimb,
	).Scan(&tdsCnt)
	return true, tdsCnt > 0
}

func loadActiveCompanyTaxIdentity(db *sql.DB, compID string) (string, string) {
	var gstin, state string
	err := db.QueryRow(`
		SELECT COALESCE(gstin, ''), COALESCE(state, '')
		FROM company_profile
		WHERE id = ? OR ? = ''
		ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END, created_at DESC
		LIMIT 1`, compID, compID, compID,
	).Scan(&gstin, &state)
	if errors.Is(err, sql.ErrNoRows) && strings.TrimSpace(compID) != "" {
		_ = db.QueryRow(`SELECT COALESCE(gstin, ''), COALESCE(state, '') FROM company_profile ORDER BY created_at DESC LIMIT 1`).Scan(&gstin, &state)
	}
	return strings.TrimSpace(gstin), strings.TrimSpace(state)
}

func loadServiceProviderByID(db *sql.DB, id string) (models.ServiceProvider, error) {
	var sp models.ServiceProvider
	err := db.QueryRow(`
		SELECT id, name, COALESCE(gstin,''), COALESCE(state,''), COALESCE(gst_treatment,'AUTO'),
		       COALESCE(contact_person,''), COALESCE(contact_email,''), COALESCE(contact_phone,''), COALESCE(created_at,'')
		FROM service_providers
		WHERE id = ? AND deleted_at IS NULL`, strings.TrimSpace(id),
	).Scan(&sp.ID, &sp.Name, &sp.GSTIN, &sp.State, &sp.GSTTreatment, &sp.ContactPerson, &sp.ContactEmail, &sp.ContactPhone, &sp.CreatedAt)
	return sp, err
}

func lookupExpenseBillVoucherDate(db *sql.DB, expenseInvoiceID string) string {
	var vDate string
	query := fmt.Sprintf(`
		SELECT COALESCE(voucher_date, '')
		FROM tally_expense_logs
		WHERE expense_invoice_id = ? AND entry_kind = '%s'
		  AND status IN ('PUSHED', 'MANUAL_DONE')
		ORDER BY pushed_at DESC, rowid DESC
		LIMIT 1`, EntryKindExpenseBill)
	_ = db.QueryRow(query, strings.TrimSpace(expenseInvoiceID)).Scan(&vDate)
	return strings.TrimSpace(vDate)
}

// collectJournalVoucherTypes collects Journal-family and Purchase-family voucher types for expense duplicate scanning.
func collectJournalVoucherTypes(configuredType string, vtypes []models.TallyVoucherType) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(name string) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}

	add(configuredType)
	for _, vt := range vtypes {
		parent := strings.TrimSpace(vt.ParentType)
		name := strings.TrimSpace(vt.Name)
		if strings.EqualFold(parent, "Journal") || strings.EqualFold(name, "Journal") ||
			strings.EqualFold(parent, "Purchase") || strings.EqualFold(name, "Purchase") {
			add(vt.Name)
		}
	}
	add("Journal")
	add("Purchase")
	return out
}

func loadExpenseMappingsBundleWithQueryer(q sqlQueryer) (models.TallyExpenseMappingsBundle, error) {
	spRows, err := q.Query(`
		SELECT m.id, m.service_provider_id, COALESCE(sp.name, ''), COALESCE(sp.gstin, ''),
		       m.tally_ledger_name, m.line_ref_source, m.tds_ledger, m.narration_template,
		       lc.is_billwise_on, m.updated_at, m.updated_by
		FROM tally_service_provider_mappings m
		LEFT JOIN service_providers sp ON sp.id = m.service_provider_id
		LEFT JOIN tally_ledger_cache lc ON lc.name = m.tally_ledger_name COLLATE NOCASE
		ORDER BY COALESCE(sp.name, m.service_provider_id) COLLATE NOCASE ASC`)
	if err != nil {
		return models.TallyExpenseMappingsBundle{}, fmt.Errorf("query service provider mappings: %w", err)
	}
	defer spRows.Close()

	spMappings := make([]models.TallyServiceProviderMapping, 0)
	for spRows.Next() {
		var m models.TallyServiceProviderMapping
		var bw sql.NullInt64
		if scanErr := spRows.Scan(
			&m.ID, &m.ServiceProviderID, &m.ServiceProviderName, &m.GSTIN,
			&m.TallyLedgerName, &m.LineRefSource, &m.TDSLedger, &m.NarrationTemplate,
			&bw, &m.UpdatedAt, &m.UpdatedBy,
		); scanErr != nil {
			return models.TallyExpenseMappingsBundle{}, scanErr
		}
		if bw.Valid {
			v := bw.Int64 == 1
			m.IsBillwiseOn = &v
		}
		spMappings = append(spMappings, m)
	}
	if err := spRows.Err(); err != nil {
		return models.TallyExpenseMappingsBundle{}, err
	}

	etRows, err := q.Query(`
		SELECT m.id, m.expense_type_id, COALESCE(et.name, ''), m.shipment_mode,
		       m.tally_expense_ledger, m.narration_label, lc.is_billwise_on,
		       m.updated_at, m.updated_by
		FROM tally_expense_type_mappings m
		LEFT JOIN expense_types et ON et.id = m.expense_type_id
		LEFT JOIN tally_ledger_cache lc ON lc.name = m.tally_expense_ledger COLLATE NOCASE
		ORDER BY COALESCE(et.name, m.expense_type_id) COLLATE NOCASE ASC, m.shipment_mode COLLATE NOCASE ASC`)
	if err != nil {
		return models.TallyExpenseMappingsBundle{}, fmt.Errorf("query expense type mappings: %w", err)
	}
	defer etRows.Close()

	etMappings := make([]models.TallyExpenseTypeMapping, 0)
	for etRows.Next() {
		var m models.TallyExpenseTypeMapping
		var bw sql.NullInt64
		if scanErr := etRows.Scan(
			&m.ID, &m.ExpenseTypeID, &m.ExpenseTypeName, &m.ShipmentMode,
			&m.TallyExpenseLedger, &m.NarrationLabel, &bw,
			&m.UpdatedAt, &m.UpdatedBy,
		); scanErr != nil {
			return models.TallyExpenseMappingsBundle{}, scanErr
		}
		if bw.Valid {
			v := bw.Int64 == 1
			m.IsBillwiseOn = &v
		}
		etMappings = append(etMappings, m)
	}
	if err := etRows.Err(); err != nil {
		return models.TallyExpenseMappingsBundle{}, err
	}

	return models.TallyExpenseMappingsBundle{
		ServiceProviderMappings: spMappings,
		ExpenseTypeMappings:     etMappings,
	}, nil
}

type expenseQueueRecord struct {
	Invoice  models.ExpenseInvoice
	Shipment models.Shipment
	Supplier models.Supplier
	BOE      *models.BOEDetail
}

func loadExpenseInvoiceQueueRecords(db *sql.DB, ids []string, search string) ([]expenseQueueRecord, error) {
	baseWhere := []string{"ei.deleted_at IS NULL"}
	var baseArgs []any

	if q := strings.TrimSpace(search); q != "" {
		like := "%" + q + "%"
		baseWhere = append(baseWhere, `(
			ei.id LIKE ? OR
			ei.invoice_no LIKE ? OR
			COALESCE(sp.name, '') LIKE ? OR
			COALESCE(cha.name, '') LIKE ? OR
			COALESCE(ei.cha_reimburse_invoice_no, '') LIKE ? OR
			COALESCE(sh.invoice_number, '') LIKE ? OR
			COALESCE(sup.supplier_name, '') LIKE ? OR
			COALESCE(sup.short_name, '') LIKE ? OR
			COALESCE(bd.be_number, '') LIKE ?
		)`)
		baseArgs = append(baseArgs, like, like, like, like, like, like, like, like, like)
	}

	var idChunks [][]string
	if len(ids) == 0 {
		idChunks = [][]string{nil}
	} else {
		seenID := make(map[string]struct{}, len(ids))
		uniqueIDs := make([]string, 0, len(ids))
		for _, id := range ids {
			if _, ok := seenID[id]; ok {
				continue
			}
			seenID[id] = struct{}{}
			uniqueIDs = append(uniqueIDs, id)
		}
		for start := 0; start < len(uniqueIDs); start += batchQueryChunkSize {
			end := min(start+batchQueryChunkSize, len(uniqueIDs))
			idChunks = append(idChunks, uniqueIDs[start:end])
		}
	}

	var out []expenseQueueRecord
	for _, chunk := range idChunks {
		where := append([]string(nil), baseWhere...)
		args := append([]any(nil), baseArgs...)
		if len(chunk) > 0 {
			placeholders, idArgs := inPlaceholders(chunk)
			where = append(where, fmt.Sprintf("ei.id IN (%s)", placeholders))
			args = append(args, idArgs...)
		}

		query := fmt.Sprintf(`
		SELECT ei.id, ei.shipment_id, COALESCE(sh.invoice_number, ''), COALESCE(sh.invoice_date, ''),
		       COALESCE(sh.shipment_mode, ''), COALESCE(sh.supplier_id, ''),
		       COALESCE(sup.supplier_name, ''), COALESCE(sup.short_name, ''),
		       ei.service_provider_id, COALESCE(sp.name, ''),
		       ei.invoice_no, ei.invoice_date, COALESCE(ei.currency, 'INR'),
		       COALESCE(ei.is_paid_by_clearing_agent, 0),
		       COALESCE(ei.clearing_agent_id, ''), COALESCE(cha.name, ''),
		       COALESCE(ei.cha_reimburse_invoice_no, ''), COALESCE(ei.cha_reimburse_invoice_date, ''),
		       COALESCE(ei.total_amount_paise, CAST(ROUND(ei.total_amount*100) AS INTEGER)),
		       COALESCE(ei.total_cgst_amount_paise, CAST(ROUND(ei.total_cgst_amount*100) AS INTEGER)),
		       COALESCE(ei.total_sgst_amount_paise, CAST(ROUND(ei.total_sgst_amount*100) AS INTEGER)),
		       COALESCE(ei.total_igst_amount_paise, CAST(ROUND(ei.total_igst_amount*100) AS INTEGER)),
		       COALESCE(ei.total_tds_amount_paise, 0),
		       COALESCE(ei.round_off_paise, 0),
		       COALESCE(ei.net_amount_paise, CAST(ROUND(ei.total_amount*100) AS INTEGER)),
		       COALESCE(ei.remarks, ''), COALESCE(ei.created_at, ''), COALESCE(ei.updated_at, ''),
		       COALESCE(bd.id, ''), COALESCE(bd.be_number, ''), COALESCE(bd.be_date, ''), COALESCE(bd.location, '')
		FROM expense_invoices ei
		LEFT JOIN shipments sh ON sh.id = ei.shipment_id
		LEFT JOIN suppliers sup ON sup.id = sh.supplier_id
		LEFT JOIN service_providers sp ON sp.id = ei.service_provider_id
		LEFT JOIN service_providers cha ON cha.id = ei.clearing_agent_id
		LEFT JOIN boe_details bd ON bd.id = sh.boe_id AND bd.deleted_at IS NULL
		WHERE %s
		ORDER BY ei.invoice_date DESC, ei.created_at DESC, ei.id DESC`, strings.Join(where, " AND "))

		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("query tally expense queue: %w", err)
		}
		for rows.Next() {
			var rec expenseQueueRecord
			var isPaidByCA int
			var boeID, boeNo, boeDate, boeLoc string
			if scanErr := rows.Scan(
				&rec.Invoice.ID, &rec.Invoice.ShipmentID, &rec.Shipment.InvoiceNumber, &rec.Shipment.InvoiceDate,
				&rec.Shipment.ShipmentMode, &rec.Supplier.ID,
				&rec.Supplier.SupplierName, &rec.Supplier.ShortName,
				&rec.Invoice.ServiceProviderID, &rec.Invoice.ServiceProviderName,
				&rec.Invoice.InvoiceNo, &rec.Invoice.InvoiceDate, &rec.Invoice.Currency,
				&isPaidByCA,
				&rec.Invoice.ClearingAgentID, &rec.Invoice.ClearingAgentName,
				&rec.Invoice.CHAReimburseInvoiceNo, &rec.Invoice.CHAReimburseInvoiceDate,
				&rec.Invoice.TotalAmountPaise, &rec.Invoice.TotalCGSTPaise, &rec.Invoice.TotalSGSTPaise,
				&rec.Invoice.TotalIGSTPaise, &rec.Invoice.TotalTDSPaise, &rec.Invoice.RoundOffPaise,
				&rec.Invoice.NetAmountPaise, &rec.Invoice.Remarks, &rec.Invoice.CreatedAt, &rec.Invoice.UpdatedAt,
				&boeID, &boeNo, &boeDate, &boeLoc,
			); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan tally expense queue row: %w", scanErr)
			}
			rec.Invoice.IsPaidByClearingAgent = isPaidByCA == 1
			rec.Invoice.ShipmentInvoiceNo = rec.Shipment.InvoiceNumber
			rec.Shipment.ID = rec.Invoice.ShipmentID
			rec.Shipment.SupplierID = rec.Supplier.ID
			rec.Shipment.SupplierName = rec.Supplier.SupplierName
			if boeID != "" {
				rec.BOE = &models.BOEDetail{
					ID:       boeID,
					BENumber: boeNo,
					BEDate:   boeDate,
					Location: boeLoc,
				}
			}
			rec.Invoice.Lines = make([]models.ExpenseLine, 0)
			out = append(out, rec)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}

	if len(idChunks) > 1 {
		sort.Slice(out, func(i, j int) bool {
			if out[i].Invoice.InvoiceDate != out[j].Invoice.InvoiceDate {
				return out[i].Invoice.InvoiceDate > out[j].Invoice.InvoiceDate
			}
			if out[i].Invoice.CreatedAt != out[j].Invoice.CreatedAt {
				return out[i].Invoice.CreatedAt > out[j].Invoice.CreatedAt
			}
			return out[i].Invoice.ID > out[j].Invoice.ID
		})
	}

	if len(out) > 0 {
		loadedIDs := make([]string, len(out))
		for i := range out {
			loadedIDs[i] = out[i].Invoice.ID
		}
		linesByInv, lErr := batchLoadExpenseLines(db, loadedIDs)
		if lErr != nil {
			return nil, lErr
		}
		for i := range out {
			lines := linesByInv[out[i].Invoice.ID]
			if lines == nil {
				lines = make([]models.ExpenseLine, 0)
			}
			out[i].Invoice.Lines = lines
			var base int64
			for _, ln := range lines {
				base += ln.AmountPaise
			}
			out[i].Invoice.BaseAmountPaise = base
		}
	}
	return out, nil
}

func batchLoadExpenseLines(db *sql.DB, invoiceIDs []string) (map[string][]models.ExpenseLine, error) {
	out := make(map[string][]models.ExpenseLine, len(invoiceIDs))
	for start := 0; start < len(invoiceIDs); start += batchQueryChunkSize {
		end := min(start+batchQueryChunkSize, len(invoiceIDs))
		chunk := invoiceIDs[start:end]
		placeholders, args := inPlaceholders(chunk)
		query := fmt.Sprintf(`
			SELECT e.id, e.expense_invoice_id, e.shipment_id, e.service_provider_id,
			       e.expense_type_id, COALESCE(NULLIF(et.name,''), e.expense_type_id, 'Expense Item'),
			       COALESCE(NULLIF(e.amount_paise,0), CAST(ROUND(COALESCE(e.amount,0)*100) AS INTEGER), 0),
			       CAST(ROUND(COALESCE(e.cgst_rate,0)*100) AS INTEGER),
			       CAST(ROUND(COALESCE(e.sgst_rate,0)*100) AS INTEGER),
			       CAST(ROUND(COALESCE(e.igst_rate,0)*100) AS INTEGER),
			       CAST(ROUND(COALESCE(e.tds_rate,0)*100) AS INTEGER),
			       COALESCE(e.cgst_amount_paise, 0),
			       COALESCE(e.sgst_amount_paise, 0),
			       COALESCE(e.igst_amount_paise, 0),
			       COALESCE(e.tds_amount_paise, 0),
			       COALESCE(NULLIF(e.total_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount, e.amount, 0)*100) AS INTEGER), 0),
			       COALESCE(NULLIF(e.net_amount_paise,0), CAST(ROUND(COALESCE(e.total_amount, e.amount, 0)*100) AS INTEGER), 0),
			       COALESCE(e.is_manual_gst, 0),
			       COALESCE(e.remarks, '')
			FROM expenses e
			LEFT JOIN expense_types et ON et.id = e.expense_type_id
			WHERE e.expense_invoice_id IN (%s) AND e.deleted_at IS NULL
			ORDER BY e.created_at ASC, e.rowid ASC`, placeholders)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("batch load expenses lines: %w", err)
		}
		for rows.Next() {
			var l models.ExpenseLine
			var isManualInt int
			if scanErr := rows.Scan(
				&l.ID, &l.ExpenseInvoiceID, &l.ShipmentID, &l.ServiceProviderID,
				&l.ExpenseTypeID, &l.ExpenseTypeName,
				&l.AmountPaise, &l.CGSTRateBP, &l.SGSTRateBP, &l.IGSTRateBP, &l.TDSRateBP,
				&l.CGSTPaise, &l.SGSTPaise, &l.IGSTPaise, &l.TDSPaise, &l.TotalPaise, &l.NetPaise,
				&isManualInt, &l.Remarks,
			); scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan batch expenses line: %w", scanErr)
			}
			l.IsManualGST = isManualInt != 0
			out[l.ExpenseInvoiceID] = append(out[l.ExpenseInvoiceID], l)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func evaluateExpenseMappingIssues(
	inv models.ExpenseInvoice,
	shipmentMode string,
	spMap map[string]models.TallyServiceProviderMapping,
	etMappings []models.TallyExpenseTypeMapping,
) []string {
	var issues []string
	if m, ok := spMap[inv.ServiceProviderID]; !ok || strings.TrimSpace(m.TallyLedgerName) == "" {
		name := firstNonEmpty(inv.ServiceProviderName, inv.ServiceProviderID)
		issues = append(issues, fmt.Sprintf("Service provider %q is not mapped to a Tally ledger", name))
	}
	if inv.IsPaidByClearingAgent && strings.TrimSpace(inv.ClearingAgentID) != "" {
		if m, ok := spMap[inv.ClearingAgentID]; !ok || strings.TrimSpace(m.TallyLedgerName) == "" {
			name := firstNonEmpty(inv.ClearingAgentName, inv.ClearingAgentID)
			issues = append(issues, fmt.Sprintf("Clearing agent %q is not mapped to a Tally ledger", name))
		}
	}
	seenType := make(map[string]struct{})
	for _, ln := range inv.Lines {
		if _, ok := seenType[ln.ExpenseTypeID]; ok {
			continue
		}
		seenType[ln.ExpenseTypeID] = struct{}{}
		if _, ok := ResolveExpenseLedgerMapping(etMappings, ln.ExpenseTypeID, shipmentMode); !ok {
			name := firstNonEmpty(ln.ExpenseTypeName, ln.ExpenseTypeID)
			issues = append(issues, fmt.Sprintf("Expense type %q (mode %q) is not mapped to a Tally ledger", name, strings.TrimSpace(shipmentMode)))
		}
	}
	return issues
}

type expenseKindKey struct {
	expenseInvoiceID string
	entryKind        string
}

func batchLoadActiveExpenseLocks(db *sql.DB, invIDs []string) (map[expenseKindKey]bool, error) {
	out := make(map[expenseKindKey]bool, len(invIDs)*2)
	for start := 0; start < len(invIDs); start += batchQueryChunkSize {
		end := min(start+batchQueryChunkSize, len(invIDs))
		chunk := invIDs[start:end]
		placeholders, args := inPlaceholders(chunk)
		query := fmt.Sprintf(`
			SELECT expense_invoice_id, entry_kind
			FROM tally_expense_logs
			WHERE expense_invoice_id IN (%s)
			  AND status IN (%s)`, placeholders, activeLockStatusSQL)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("batch load active expense locks: %w", err)
		}
		for rows.Next() {
			var eid, kind string
			if scanErr := rows.Scan(&eid, &kind); scanErr != nil {
				_ = rows.Close()
				return nil, scanErr
			}
			out[expenseKindKey{expenseInvoiceID: eid, entryKind: kind}] = true
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

func batchLoadRankedExpenseLogs(db *sql.DB, invIDs []string, baselineOnly bool) (map[expenseKindKey]models.TallyExpenseLog, error) {
	out := make(map[expenseKindKey]models.TallyExpenseLog, len(invIDs)*2)
	const summaryCols = `
		id, expense_invoice_id, shipment_id, clearing_agent_id, entry_kind, voucher_type, voucher_date,
		total_amount_inr, primary_ref_no, vendor_ref_no, cha_ref_no, cha_ref_type_used, party_ledger_name,
		narration, remote_id, status, tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
		source_hash, source_snapshot_json, '' AS request_xml, '' AS response_xml, error_message,
		pushed_by, pushed_at, reset_reason, reset_by, reset_at`

	orderExpr := fmt.Sprintf("CASE WHEN status IN (%s) THEN 0 WHEN status = 'XML_EXPORTED' THEN 1 ELSE 2 END ASC, pushed_at DESC, rowid DESC", activeLockStatusSQL)
	statusFilter := ""
	if baselineOnly {
		orderExpr = "CASE WHEN status IN ('PUSHED', 'MANUAL_DONE') THEN 0 ELSE 1 END ASC, pushed_at DESC, rowid DESC"
		statusFilter = " AND status IN ('PUSHED', 'XML_EXPORTED', 'MANUAL_DONE')"
	}

	for start := 0; start < len(invIDs); start += batchQueryChunkSize {
		end := min(start+batchQueryChunkSize, len(invIDs))
		chunk := invIDs[start:end]
		placeholders, args := inPlaceholders(chunk)
		query := fmt.Sprintf(`
			SELECT %s
			FROM (
				SELECT %s,
				       ROW_NUMBER() OVER (
				           PARTITION BY expense_invoice_id, entry_kind
				           ORDER BY %s
				       ) AS rn
				FROM tally_expense_logs
				WHERE expense_invoice_id IN (%s)%s
			)
			WHERE rn = 1`, summaryCols, summaryCols, orderExpr, placeholders, statusFilter)
		rows, err := db.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("batch load tally_expense_logs: %w", err)
		}
		for rows.Next() {
			l, scanErr := scanExpenseLog(rows)
			if scanErr != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan batch tally_expense_logs: %w", scanErr)
			}
			out[expenseKindKey{expenseInvoiceID: l.ExpenseInvoiceID, entryKind: l.EntryKind}] = l
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return out, nil
}

const tallyExpenseLogColumns = `
	id, expense_invoice_id, shipment_id, clearing_agent_id, entry_kind, voucher_type, voucher_date,
	total_amount_inr, primary_ref_no, vendor_ref_no, cha_ref_no, cha_ref_type_used, party_ledger_name,
	narration, remote_id, status, tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
	source_hash, source_snapshot_json, request_xml, response_xml, error_message,
	pushed_by, pushed_at, reset_reason, reset_by, reset_at`

func scanExpenseLog(s rowScanner) (models.TallyExpenseLog, error) {
	var l models.TallyExpenseLog
	err := s.Scan(
		&l.ID, &l.ExpenseInvoiceID, &l.ShipmentID, &l.ClearingAgentID, &l.EntryKind, &l.VoucherType, &l.VoucherDate,
		&l.TotalAmountINR, &l.PrimaryRefNo, &l.VendorRefNo, &l.CHARefNo, &l.CHARefTypeUsed, &l.PartyLedgerName,
		&l.Narration, &l.RemoteID, &l.Status, &l.TallyMasterID, &l.TallyVoucherNumber, &l.TallyCompanyGUID, &l.AlteredCount,
		&l.SourceHash, &l.SourceSnapshotJSON, &l.RequestXML, &l.ResponseXML, &l.ErrorMessage,
		&l.PushedBy, &l.PushedAt, &l.ResetReason, &l.ResetBy, &l.ResetAt,
	)
	return l, err
}

func queryExpensePushLogs(db *sql.DB, expenseInvoiceID string) ([]models.TallyExpenseLog, error) {
	eid := strings.TrimSpace(expenseInvoiceID)
	var rows *sql.Rows
	var err error
	if eid != "" {
		rows, err = db.Query(`
			SELECT `+tallyExpenseLogColumns+`
			FROM tally_expense_logs
			WHERE expense_invoice_id = ?
			ORDER BY pushed_at DESC, rowid DESC`, eid)
	} else {
		rows, err = db.Query(`
			SELECT ` + tallyExpenseLogColumns + `
			FROM tally_expense_logs
			ORDER BY pushed_at DESC, rowid DESC
			LIMIT 500`)
	}
	if err != nil {
		return nil, fmt.Errorf("query tally_expense_logs: %w", err)
	}
	defer rows.Close()

	logs := make([]models.TallyExpenseLog, 0)
	for rows.Next() {
		l, scanErr := scanExpenseLog(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
}

func loadExpenseLogByID(db *sql.DB, logID string) (models.TallyExpenseLog, error) {
	row := db.QueryRow(`SELECT `+tallyExpenseLogColumns+` FROM tally_expense_logs WHERE id = ?`, strings.TrimSpace(logID))
	l, err := scanExpenseLog(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.TallyExpenseLog{}, fmt.Errorf("tally expense log %q not found", logID)
	}
	return l, err
}

func loadExpenseLogByIDTx(tx *sql.Tx, logID string) (models.TallyExpenseLog, error) {
	row := tx.QueryRow(`SELECT `+tallyExpenseLogColumns+` FROM tally_expense_logs WHERE id = ?`, strings.TrimSpace(logID))
	l, err := scanExpenseLog(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.TallyExpenseLog{}, fmt.Errorf("tally expense log %q not found", logID)
	}
	return l, err
}

func insertExpenseLogTx(tx *sql.Tx, l models.TallyExpenseLog) error {
	_, err := tx.Exec(`
		INSERT INTO tally_expense_logs (
			id, expense_invoice_id, shipment_id, clearing_agent_id, entry_kind, voucher_type, voucher_date,
			total_amount_inr, primary_ref_no, vendor_ref_no, cha_ref_no, cha_ref_type_used, party_ledger_name,
			narration, remote_id, status, tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
			source_hash, source_snapshot_json, request_xml, response_xml, error_message,
			pushed_by, pushed_at, reset_reason, reset_by, reset_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.ExpenseInvoiceID, l.ShipmentID, l.ClearingAgentID, l.EntryKind, l.VoucherType, l.VoucherDate,
		l.TotalAmountINR, l.PrimaryRefNo, l.VendorRefNo, l.CHARefNo, l.CHARefTypeUsed, l.PartyLedgerName,
		l.Narration, l.RemoteID, l.Status, l.TallyMasterID, l.TallyVoucherNumber, l.TallyCompanyGUID, l.AlteredCount,
		l.SourceHash, l.SourceSnapshotJSON, l.RequestXML, l.ResponseXML, l.ErrorMessage,
		l.PushedBy, l.PushedAt, l.ResetReason, l.ResetBy, l.ResetAt,
	)
	if err != nil {
		return fmt.Errorf("insert tally_expense_logs: %w", err)
	}
	return nil
}

func updateExpenseLogOutcomeTx(
	db *sql.DB,
	aud *audit.Service,
	userID string,
	beforeRow models.TallyExpenseLog,
	newStatus, masterID, vchNumber string,
	alteredCount int,
	responseXML, errMsg string,
) error {
	return transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`
			UPDATE tally_expense_logs
			SET status = ?,
			    tally_master_id = ?,
			    tally_voucher_number = ?,
			    altered_count = ?,
			    response_xml = ?,
			    error_message = ?
			WHERE id = ?`,
			newStatus, masterID, vchNumber, alteredCount, responseXML, errMsg, beforeRow.ID,
		); err != nil {
			return fmt.Errorf("update tally_expense_logs %q to %s: %w", beforeRow.ID, newStatus, err)
		}
		afterRow, aErr := loadExpenseLogByIDTx(tx, beforeRow.ID)
		if aErr != nil {
			return aErr
		}
		if aud != nil {
			if audErr := aud.RecordTableAuditTx(tx, "tally_expense_logs", beforeRow.ID, "UPDATE", userID, beforeRow, afterRow, map[string]any{"status": newStatus}); audErr != nil {
				return audErr
			}
		}
		return nil
	})
}

func checkConflictingExpenseActiveLock(q sqlRowQueryer, expenseInvoiceID, entryKind, excludeLogID string) error {
	var conflictID, conflictStatus string
	query := fmt.Sprintf(`
		SELECT id, status
		FROM tally_expense_logs
		WHERE expense_invoice_id = ? AND entry_kind = ? AND id != ?
		  AND status IN (%s)
		ORDER BY pushed_at DESC, rowid DESC
		LIMIT 1`, activeLockStatusSQL)
	err := q.QueryRow(query, expenseInvoiceID, entryKind, excludeLogID).Scan(&conflictID, &conflictStatus)
	if err == nil {
		return fmt.Errorf(
			"expense voucher already has an active push lock (log %s, status %s); cannot verify log %s into PUSHED",
			conflictID, conflictStatus, excludeLogID,
		)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check active expense push lock: %w", err)
	}
	return nil
}

func buildVendorRefFallback(inv models.ExpenseInvoice) string {
	invNo := strings.TrimSpace(inv.InvoiceNo)
	if invNo == "" {
		return ""
	}
	norm, err := validation.NormalizeDate(inv.InvoiceDate)
	if err != nil || norm == "" {
		return invNo
	}
	return fmt.Sprintf("%s/%s", invNo, formatDDMMYY(norm))
}

func buildCHARefFallback(inv models.ExpenseInvoice) string {
	if !inv.IsPaidByClearingAgent {
		return ""
	}
	chaNo := strings.TrimSpace(inv.CHAReimburseInvoiceNo)
	if chaNo == "" {
		return ""
	}
	norm, err := validation.NormalizeDate(inv.CHAReimburseInvoiceDate)
	if err != nil || norm == "" {
		return chaNo
	}
	return fmt.Sprintf("%s/%s", chaNo, formatDDMMYY(norm))
}

func computeCurrentExpenseSourceInputsBestEffort(inv models.ExpenseInvoice) (models.TallyExpenseSourceInputs, string, bool) {
	if len(inv.Lines) == 0 {
		return models.TallyExpenseSourceInputs{}, "", false
	}
	invNorm, err := validation.NormalizeDate(inv.InvoiceDate)
	if err != nil {
		invNorm = strings.TrimSpace(inv.InvoiceDate)
	}
	chaNorm := ""
	if inv.IsPaidByClearingAgent && strings.TrimSpace(inv.CHAReimburseInvoiceDate) != "" {
		if norm, cErr := validation.NormalizeDate(inv.CHAReimburseInvoiceDate); cErr == nil {
			chaNorm = norm
		} else {
			chaNorm = strings.TrimSpace(inv.CHAReimburseInvoiceDate)
		}
	}
	src := buildExpenseSourceInputs(inv, invNorm, chaNorm)
	return src, ComputeExpenseSourceHash(src), true
}

func evaluateExpenseKindDriftFromLog(
	entryKind string,
	diffLog *models.TallyExpenseLog,
	currentInputs models.TallyExpenseSourceInputs,
	currentHash string,
	hasInputs bool,
) (bool, []models.TallyDriftDiff) {
	if diffLog == nil || diffLog.SourceHash == "" {
		return false, nil
	}
	if hasInputs {
		if diffLog.SourceHash == currentHash {
			return false, nil
		}
		return true, computeExpenseSourceDriftDiffs(entryKind, *diffLog, currentInputs, currentHash)
	}
	return true, []models.TallyDriftDiff{{
		EntryKind:    entryKind,
		Field:        "sourceHash",
		PushedValue:  diffLog.SourceHash,
		CurrentValue: "Unavailable",
	}}
}

func computeExpenseSourceDriftDiffs(entryKind string, logRow models.TallyExpenseLog, current models.TallyExpenseSourceInputs, currentHash string) []models.TallyDriftDiff {
	var pushed models.TallyExpenseSourceInputs
	if err := json.Unmarshal([]byte(logRow.SourceSnapshotJSON), &pushed); err != nil {
		return []models.TallyDriftDiff{{
			EntryKind:    entryKind,
			Field:        "sourceHash",
			PushedValue:  logRow.SourceHash,
			CurrentValue: currentHash,
		}}
	}

	var diffs []models.TallyDriftDiff
	addStr := func(field, prev, cur string) {
		if strings.TrimSpace(prev) != strings.TrimSpace(cur) {
			diffs = append(diffs, models.TallyDriftDiff{
				EntryKind:    entryKind,
				Field:        field,
				PushedValue:  prev,
				CurrentValue: cur,
			})
		}
	}
	addInt := func(field string, prev, cur int64) {
		if prev != cur {
			diffs = append(diffs, models.TallyDriftDiff{
				EntryKind:    entryKind,
				Field:        field,
				PushedValue:  strconv.FormatInt(prev, 10),
				CurrentValue: strconv.FormatInt(cur, 10),
			})
		}
	}

	addStr("serviceProviderId", pushed.ServiceProviderID, current.ServiceProviderID)
	addStr("shipmentId", pushed.ShipmentID, current.ShipmentID)
	addStr("currency", pushed.Currency, current.Currency)
	addStr("invoiceNo", pushed.InvoiceNo, current.InvoiceNo)
	addStr("normalizedInvoiceDate", pushed.NormalizedInvoiceDate, current.NormalizedInvoiceDate)
	if pushed.IsPaidByClearingAgent != current.IsPaidByClearingAgent {
		diffs = append(diffs, models.TallyDriftDiff{
			EntryKind:    entryKind,
			Field:        "isPaidByClearingAgent",
			PushedValue:  strconv.FormatBool(pushed.IsPaidByClearingAgent),
			CurrentValue: strconv.FormatBool(current.IsPaidByClearingAgent),
		})
	}
	addStr("clearingAgentId", pushed.ClearingAgentID, current.ClearingAgentID)
	addStr("chaReimburseInvoiceNo", pushed.CHAReimburseInvoiceNo, current.CHAReimburseInvoiceNo)
	addStr("normalizedChaDate", pushed.NormalizedCHADate, current.NormalizedCHADate)
	addInt("roundOffPaise", pushed.RoundOffPaise, current.RoundOffPaise)

	sumLines := func(lines []models.TallyExpenseSourceLine) (base, tax, tds int64) {
		for _, ln := range lines {
			base += ln.AmountPaise
			tax += ln.CGSTPaise + ln.SGSTPaise + ln.IGSTPaise
			tds += ln.TDSPaise
		}
		return base, tax, tds
	}
	pBase, pTax, pTDS := sumLines(pushed.Lines)
	cBase, cTax, cTDS := sumLines(current.Lines)
	addInt("lineCount", int64(len(pushed.Lines)), int64(len(current.Lines)))
	addInt("baseAmountPaise", pBase, cBase)
	addInt("taxAmountPaise", pTax, cTax)
	addInt("tdsAmountPaise", pTDS, cTDS)

	if len(diffs) == 0 {
		diffs = append(diffs, models.TallyDriftDiff{
			EntryKind:    entryKind,
			Field:        "sourceHash",
			PushedValue:  logRow.SourceHash,
			CurrentValue: currentHash,
		})
	}
	return diffs
}
