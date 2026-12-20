package tally_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/tally"
)

type fakeTallyAIRunner struct {
	provider string
	model    string
	reply    string
	err      error
	calls    int
}

func (f *fakeTallyAIRunner) CompleteTextForTask(ctx context.Context, actorUserID, featureTag, taskTag, systemPrompt, userPrompt string, maxTokens int) (string, string, error) {
	f.calls++
	if f.err != nil {
		return "", "", f.err
	}
	return f.reply, f.model, nil
}

func (f *fakeTallyAIRunner) GetActiveModelSignature(taskTag string) (string, string) {
	return f.provider, f.model
}

func TestCheck2_BOEIGSTDriftHardBlock(t *testing.T) {
	settings := models.TallySettings{
		IGSTLedger:          "IGST Receivable (IMPORT)",
		CustomsDutyLedger:   "Customs Duty Paid",
		CustomsAdvanceLedger: "Customs Duty Advance",
	}
	calcCtx := models.BOECalculationContext{
		Result: models.BOECalculationResult{
			BCDTotal:         1000,
			SWSTotal:         100,
			IGSTTotal:        500,
			CustomsDutyTotal: 1600,
		},
	}
	preview := &models.TallyVoucherPreview{
		EntryKind:             tally.EntryKindBOE,
		VoucherType:           "Import Purchases",
		VoucherDate:           "2026-12-10",
		InvoiceDateNormalized: "2026-12-01",
		BEDateNormalized:      "2026-12-05",
		PrimaryRefNo:          "INV-1",
		BOERefNo:              "BOE-1",
		Narration:             "BOE entry",
		TotalDrINR:            1600,
		TotalCrINR:            1600,
		Lines: []models.TallyVoucherLine{
			{Ledger: "Customs Duty Paid", DrCr: "Dr", AmountINR: 1300},
			{Ledger: "IGST Receivable (IMPORT)", DrCr: "Dr", AmountINR: 300}, // Drifts from 500!
			{Ledger: "Customs Duty Advance", DrCr: "Cr", AmountINR: 1600},
		},
	}

	chk, blk, _ := tally.CheckMathInputsAndBooksPeriod(preview, calcCtx, settings, nil, nil, true)
	if chk.Passed || chk.Status != "BLOCK" {
		t.Fatalf("expected Check 2 BLOCK on BOE IGST drift, got %+v", chk)
	}
	joined := strings.Join(blk, " ")
	if !strings.Contains(joined, "BOE IGST drift") {
		t.Fatalf("expected BOE IGST drift message, got %q", joined)
	}
}

func TestCheck2_ExpenseGSTSupplyTypeMismatch(t *testing.T) {
	settings := models.TallySettings{
		ExpenseVoucherType: "Expenses Journal",
	}
	preview := &models.TallyVoucherPreview{
		EntryKind:             tally.EntryKindExpenseBill,
		VoucherType:           "Expenses Journal",
		VoucherDate:           "2026-12-10",
		InvoiceDateNormalized: "2026-12-01",
		PrimaryRefNo:          "VINV-1",
		PartyLedgerName:       "Vendor A",
		Narration:             "Expense entry",
		TotalDrINR:            1180,
		TotalCrINR:            1180,
		Lines: []models.TallyVoucherLine{
			{Ledger: "Freight", DrCr: "Dr", AmountINR: 1000},
			{Ledger: "CGST Receivable", DrCr: "Dr", AmountINR: 90},
			{Ledger: "SGST Receivable", DrCr: "Dr", AmountINR: 90},
			{Ledger: "Vendor A", DrCr: "Cr", AmountINR: 1180},
		},
	}
	inv := models.ExpenseInvoice{
		TotalCGSTPaise: 9000,
		TotalSGSTPaise: 9000,
	}
	// RCM provider should warn because 0% GST is expected on vendor bill.
	spRCM := models.ServiceProvider{
		Name:         "GTA Carrier",
		GSTIN:        "33AAACG1234F1Z5",
		State:        "Tamil Nadu",
		GSTTreatment: "RCM",
	}
	chk, blk, warn := tally.CheckExpenseMathInputsAndBooksPeriod(preview, inv, spRCM, "33AAACI1234F1Z5", "", "", settings, nil, nil, true)
	if len(blk) != 0 || !chk.Passed || chk.Status != "WARN" {
		t.Fatalf("expected non-blocking WARN for RCM provider with GST, got chk=%+v blk=%v warn=%v", chk, blk, warn)
	}
	if !strings.Contains(strings.Join(warn, " "), "RCM") {
		t.Fatalf("expected RCM mismatch warning, got %v", warn)
	}

	// Inter-state provider (Maharashtra 27 vs Tamil Nadu 33) with CGST+SGST should warn.
	spInter := models.ServiceProvider{
		Name:         "Mumbai Forwarder",
		GSTIN:        "27AAACG1234F1Z5",
		State:        "Maharashtra",
		GSTTreatment: "AUTO",
	}
	_, _, warn2 := tally.CheckExpenseMathInputsAndBooksPeriod(preview, inv, spInter, "33AAACI1234F1Z5", "", "", settings, nil, nil, true)
	if !strings.Contains(strings.Join(warn2, " "), "inter-state") {
		t.Fatalf("expected inter-state mismatch warning, got %v", warn2)
	}
}

func TestAIMapping_DeterministicAIValidationAndApply(t *testing.T) {
	env := setupExpenseTestEnv(t, "comp_ai_map")

	// Seed cached Tally ledgers.
	stmts := []string{
		`INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at) VALUES ('Direct Freight Ltd', 'Sundry Creditors', 1, '2026-12-20T00:00:00Z')`,
		`INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at) VALUES ('Warehouse Rent Charges', 'Direct Expenses', 0, '2026-12-20T00:00:00Z')`,
		`INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at) VALUES ('LCL Consolidation Fees', 'Direct Expenses', 0, '2026-12-20T00:00:00Z')`,
		`INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at) VALUES ('TDS - 194C', 'Duties & Taxes', 0, '2026-12-20T00:00:00Z')`,
	}
	for _, st := range stmts {
		if _, err := env.db.Exec(st); err != nil {
			t.Fatalf("seed ledger cache: %v", err)
		}
	}

	fakeAI := &fakeTallyAIRunner{
		provider: "openai",
		model:    "gpt-4o-mini",
		reply: `[
			{"mappingKind":"EXPENSE_TYPE","sourceEntityId":"` + env.etLCLID + `","suggestedLedger":"LCL Consolidation Fees","confidence":0.91,"rationale":"Matches LCL expense ledger"},
			{"mappingKind":"EXPENSE_TYPE","sourceEntityId":"` + env.etFreightAirID + `","suggestedLedger":"HALLUCINATED_LEDGER_999","confidence":0.99,"rationale":"Invalid"}
		]`,
	}
	env.svc.SetAIRunner(fakeAI)

	sugs, err := env.svc.SuggestUnmappedMappings("EXPENSE_TYPE")
	if err != nil {
		t.Fatalf("SuggestUnmappedMappings failed: %v", err)
	}
	var foundValidAI, foundHallucinated bool
	var validID string
	for _, s := range sugs {
		if s.SuggestedLedger == "HALLUCINATED_LEDGER_999" {
			foundHallucinated = true
		}
		if s.SourceEntityID == env.etLCLID && s.SuggestedLedger == "LCL Consolidation Fees" {
			foundValidAI = true
			validID = s.ID
		}
	}
	if foundHallucinated {
		t.Fatalf("expected hallucinated ledger not in tally_ledger_cache to be rejected")
	}
	if !foundValidAI {
		t.Fatalf("expected AI semantic match for LCL expense type, got %+v", sugs)
	}

	applied, err := env.svc.ApplyMappingSuggestions([]string{validID})
	if err != nil || applied != 1 {
		t.Fatalf("expected ApplyMappingSuggestions=1, got %d (err=%v)", applied, err)
	}

	var storedLedger string
	if err := env.db.QueryRow(`SELECT tally_expense_ledger FROM tally_expense_type_mappings WHERE expense_type_id = ?`, env.etLCLID).Scan(&storedLedger); err != nil || storedLedger != "LCL Consolidation Fees" {
		t.Fatalf("expected applied mapping in tally_expense_type_mappings, got %q (err=%v)", storedLedger, err)
	}
}

func TestAIFirewall_AuditCachingStrictBlockAndAcknowledge(t *testing.T) {
	env := setupExpenseTestEnv(t, "comp_ai_fw")

	// Seed provider & expense mappings plus an active expense invoice.
	_, _ = env.db.Exec(`INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at) VALUES ('Direct Provider Ledger', 'Sundry Creditors', 1, '2026-12-20T00:00:00Z'), ('Warehouse Expense', 'Direct Expenses', 0, '2026-12-20T00:00:00Z'), ('CGST Receivable', 'Duties & Taxes', 0, '2026-12-20T00:00:00Z'), ('SGST Receivable', 'Duties & Taxes', 0, '2026-12-20T00:00:00Z'), ('IGST Receivable', 'Duties & Taxes', 0, '2026-12-20T00:00:00Z'), ('TDS - Contract', 'Duties & Taxes', 0, '2026-12-20T00:00:00Z'), ('Round Off', 'Indirect Expenses', 0, '2026-12-20T00:00:00Z')`)
	_, _ = env.db.Exec(`INSERT INTO tally_service_provider_mappings (id, service_provider_id, tally_ledger_name, line_ref_source, tds_ledger, narration_template, updated_at, updated_by) VALUES ('m1', ?, 'Direct Provider Ledger', 'INHERIT', 'TDS - Contract', '', '2026-12-20T00:00:00Z', 'admin')`, env.providerDirectID)
	_, _ = env.db.Exec(`INSERT INTO tally_expense_type_mappings (id, expense_type_id, shipment_mode, tally_expense_ledger, narration_label, updated_at, updated_by) VALUES ('m2', ?, '', 'Warehouse Expense', 'Warehouse', '2026-12-20T00:00:00Z', 'admin')`, env.etWarehouseID)

	inv1, err := env.expSvc.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID:        env.shipmentID,
		ServiceProviderID: env.providerDirectID,
		InvoiceNo:         "FW/26-27/001",
		InvoiceDate:       "2026-12-10",
		Currency:          "INR",
		Lines: []models.ExpenseLineInput{
			{ExpenseTypeID: env.etWarehouseID, AmountPaise: 5000000, CGSTRateBP: 900, SGSTRateBP: 900, Remarks: "Customs duty pass-through"},
		},
	})
	if err != nil {
		t.Fatalf("create inv1: %v", err)
	}

	fakeAI := &fakeTallyAIRunner{
		provider: "openai",
		model:    "gpt-4o-mini",
		reply: `{
			"summary": "Pass-through customs duty mixed into taxable bill",
			"findings": [
				{
					"ruleCode": "PURE_AGENT_SPLIT",
					"severity": "HIGH_RISK",
					"title": "Possible pure-agent pass-through charge",
					"detail": "Customs duty appears inside a taxable vendor bill.",
					"recommendedFix": "Split statutory charges into a separate reimbursement entry."
				}
			]
		}`,
	}
	env.svc.SetAIRunner(fakeAI)

	rep1, err := env.svc.RunPrePushAudit("EXPENSE_VOUCHER", inv1.ID, tally.EntryKindExpenseBill)
	if err != nil {
		t.Fatalf("RunPrePushAudit failed: %v", err)
	}
	if rep1.RiskLevel != "HIGH_RISK" || rep1.Cached || fakeAI.calls != 1 {
		t.Fatalf("unexpected first audit report: risk=%s cached=%v calls=%d", rep1.RiskLevel, rep1.Cached, fakeAI.calls)
	}

	// Second call with same source hash + model must hit cache.
	rep2, err := env.svc.RunPrePushAudit("EXPENSE_VOUCHER", inv1.ID, tally.EntryKindExpenseBill)
	if err != nil || !rep2.Cached || fakeAI.calls != 1 {
		t.Fatalf("expected cached audit hit with 1 total AI call, got cached=%v calls=%d err=%v", rep2.Cached, fakeAI.calls, err)
	}

	// Changing model signature must invalidate cache.
	fakeAI.model = "gpt-4.1-mini"
	rep3, err := env.svc.RunPrePushAudit("EXPENSE_VOUCHER", inv1.ID, tally.EntryKindExpenseBill)
	if err != nil || rep3.Cached || fakeAI.calls != 2 {
		t.Fatalf("expected cache miss on model change, got cached=%v calls=%d err=%v", rep3.Cached, fakeAI.calls, err)
	}

	// Enable strict block and verify Check 6 blocks until finding is acknowledged.
	if _, err := env.db.Exec(`UPDATE tally_settings SET ai_firewall_strict_block = 1 WHERE id = 1`); err != nil {
		t.Fatalf("enable strict block: %v", err)
	}
	safetyBlocked, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv1.ID,
		EntryKind:        tally.EntryKindExpenseBill,
	})
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck failed: %v", err)
	}
	var chk6Passed bool
	for _, c := range safetyBlocked.Checks {
		if c.ID == "ai_compliance_firewall" {
			chk6Passed = c.Passed
		}
	}
	if chk6Passed {
		t.Fatalf("expected Check 6 to block under strict mode with unacknowledged HIGH_RISK finding")
	}

	// Acknowledge HIGH_RISK finding and verify Check 6 clears.
	for _, f := range rep3.Findings {
		if f.Severity == "HIGH_RISK" {
			if _, err := env.svc.AcknowledgeAuditFinding(f.ID, "Verified taxable handling service"); err != nil {
				t.Fatalf("AcknowledgeAuditFinding failed: %v", err)
			}
		}
	}
	safetyCleared, err := env.svc.RunExpenseSafetyCheck(models.TallyExpensePushRequest{
		ExpenseInvoiceID: inv1.ID,
		EntryKind:        tally.EntryKindExpenseBill,
	})
	if err != nil {
		t.Fatalf("RunExpenseSafetyCheck after ack failed: %v", err)
	}
	for _, c := range safetyCleared.Checks {
		if c.ID == "ai_compliance_firewall" && !c.Passed {
			t.Fatalf("expected Check 6 to pass after acknowledgement, got %+v", c)
		}
	}

	// Verify graceful AI_LAYER_SKIPPED when LLM fails.
	fakeAI.model = "failing-model"
	fakeAI.err = errors.New("rate limit 429")
	repSkip, err := env.svc.RunPrePushAudit("EXPENSE_VOUCHER", inv1.ID, tally.EntryKindExpenseBill)
	if err != nil {
		t.Fatalf("expected graceful degradation on AI error, got %v", err)
	}
	foundSkip := false
	for _, f := range repSkip.Findings {
		if f.RuleCode == "AI_LAYER_SKIPPED" && f.Severity == "INFO" {
			foundSkip = true
		}
	}
	if !foundSkip {
		t.Fatalf("expected AI_LAYER_SKIPPED INFO finding, got %+v", repSkip.Findings)
	}
}

func TestDiagnoseLogError_DeterministicXML(t *testing.T) {
	env := setupExpenseTestEnv(t, "comp_ai_doc")

	_, err := env.db.Exec(`
		INSERT INTO tally_voucher_logs (
			id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
			primary_ref_no, narration, remote_id, status, request_xml, response_xml,
			error_message, pushed_by, pushed_at
		) VALUES (
			'log-miss-1', ?, 'INVOICE', 'Purchase', '2026-12-10', 10000,
			'INV-1', 'Test', 'rem-1', 'FAILED', '<ENVELOPE/>',
			'<RESPONSE><LINEERROR>Ledger ''Missing Vendor'' does not exist!</LINEERROR><ERRORS>1</ERRORS></RESPONSE>',
			'Rejected by Tally', 'admin', '2026-12-10T10:00:00Z'
		)`, env.shipmentID)
	if err != nil {
		t.Fatalf("seed log: %v", err)
	}

	diag, err := env.svc.DiagnoseLogError("SHIPMENT", "log-miss-1")
	if err != nil {
		t.Fatalf("DiagnoseLogError failed: %v", err)
	}
	if diag.RecommendedAction != "SYNC_MASTERS" || diag.SourceEngine != "DETERMINISTIC" {
		t.Fatalf("unexpected diagnosis: %+v", diag)
	}
	if !strings.Contains(diag.Explanation, "Missing Vendor") {
		t.Fatalf("expected LINEERROR text in explanation, got %q", diag.Explanation)
	}
}

type blockingTallyAIRunner struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockingTallyAIRunner) CompleteTextForTask(ctx context.Context, actorUserID, featureTag, taskTag, systemPrompt, userPrompt string, maxTokens int) (string, string, error) {
	close(b.entered)
	<-b.release
	return `{"summary":"ok","findings":[]}`, "mock-slow", nil
}

func (b *blockingTallyAIRunner) GetActiveModelSignature(taskTag string) (string, string) {
	return "local", "mock-slow"
}

func TestTallyAI_ReleasesLockDuringSlowLLMCall(t *testing.T) {
	env := setupExpenseTestEnv(t, "comp_ai_lock")
	blocker := &blockingTallyAIRunner{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	env.svc.SetAIRunner(blocker)

	_, err := env.db.Exec(`
		INSERT INTO tally_voucher_logs (
			id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
			primary_ref_no, narration, remote_id, status, request_xml, response_xml,
			error_message, pushed_by, pushed_at
		) VALUES (
			'log-lock-1', ?, 'INVOICE', 'Purchase', '2026-12-10', 10000,
			'INV-1', 'Test', 'rem-l1', 'FAILED', '<ENVELOPE/>', '<RESPONSE/>',
			'Timeout', 'admin', '2026-12-10T10:00:00Z'
		)`, env.shipmentID)
	if err != nil {
		t.Fatalf("seed log: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, dErr := env.svc.DiagnoseLogError("SHIPMENT", "log-lock-1")
		done <- dErr
	}()

	<-blocker.entered
	// While LLM call is blocked, GetSettings MUST acquire s.mu and return immediately.
	if _, sErr := env.svc.GetSettings(); sErr != nil {
		close(blocker.release)
		t.Fatalf("GetSettings failed while AI call in flight: %v", sErr)
	}
	if _, mErr := env.svc.ListMappingSuggestions("PENDING"); mErr != nil {
		close(blocker.release)
		t.Fatalf("ListMappingSuggestions failed while AI call in flight: %v", mErr)
	}
	close(blocker.release)
	if err := <-done; err != nil {
		t.Fatalf("DiagnoseLogError returned error: %v", err)
	}
}
