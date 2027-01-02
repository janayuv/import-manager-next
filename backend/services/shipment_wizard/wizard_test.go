package shipment_wizard_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/repositories"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/services/invoice_wizard"
	"github.com/janayuv/import-manager-next/backend/services/item_master"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/shipment_wizard"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
)

type wizardTestEnv struct {
	db         *sql.DB
	attDir     string
	sec        *security.Service
	audit      *audit.Service
	wiz        *shipment_wizard.Service
	shipRepo   *repositories.ShipmentRepository
	contRepo   *repositories.ContainerRepository
	shipSvc    *shipment.Service
	supSvc     *supplier.Service
	itemSvc    *item_master.Service
	invWizSvc  *invoice_wizard.Service
	boeSvc    *boe.Service
	expSvc    *expenses.Service
}

func setupWizardEnv(t *testing.T) *wizardTestEnv {
	t.Helper()
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "wizard_test.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	db := mgr.DB()

	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup: %v", err)
	}

	attDir := filepath.Join(tmp, "attachments")
	return &wizardTestEnv{
		db:         db,
		attDir:     attDir,
		sec:        secSvc,
		audit:      auditSvc,
		wiz:        shipment_wizard.NewService(db, secSvc, auditSvc, attDir),
		shipRepo:   repositories.NewShipmentRepository(db),
		contRepo:   repositories.NewContainerRepository(db),
		shipSvc:    shipment.NewService(db, secSvc, auditSvc),
		supSvc:     supplier.NewService(db, secSvc, auditSvc),
		itemSvc:    item_master.NewService(db, secSvc, auditSvc, attDir),
		invWizSvc:  invoice_wizard.NewService(db, secSvc, auditSvc),
		boeSvc:    boe.NewService(db, secSvc, auditSvc, attDir),
		expSvc:    expenses.NewService(db, secSvc, auditSvc, attDir),
	}
}

func strPtr(s string) *string {
	return &s
}

func findActivity(t *testing.T, state models.ShipmentWizardState, code string) models.WizardActivityState {
	t.Helper()
	for _, a := range state.Activities {
		if a.ActivityCode == code {
			return a
		}
	}
	t.Fatalf("activity %q not found in state.Activities", code)
	return models.WizardActivityState{}
}

func createBaseSupplierAndItem(t *testing.T, env *wizardTestEnv) (models.Supplier, models.Item) {
	t.Helper()
	sup, err := env.supSvc.Create(models.SupplierInput{
		SupplierName: "Apex Precision Ltd",
		Country:      "Japan",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	item, err := env.itemSvc.Create(models.ItemInput{
		PartNumber:      "APX-100",
		ItemDescription: "Precision Bearing",
		Unit:            "PCS",
		Currency:        "USD",
		UnitPrice:       50.0,
		HSNCode:         "84821090",
		SupplierID:      sup.ID,
		IsActive:        true,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	return sup, item
}

func TestGetWizardState_LazilyProvisionsAndReconcilesExternalEdits(t *testing.T) {
	env := setupWizardEnv(t)
	sup, item := createBaseSupplierAndItem(t, env)

	sh, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-WIZ-001",
		InvoiceDate:     "2026-11-10",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "docs-rcvd",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	// Finalize commercial invoice externally via invoice_wizard
	if _, err := env.invWizSvc.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           sh.ID,
		Finalize:             true,
		LineTotalDecimals:    2,
		InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: item.ID, Quantity: 20, UnitPrice: 50.0, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18},
		},
	}); err != nil {
		t.Fatalf("save invoice: %v", err)
	}

	// Create container in IN_WAREHOUSE via ContainerRepository
	_, err = env.contRepo.Create(models.ShipmentContainerInput{
		ShipmentID:        sh.ID,
		ContainerNumber:   "MSCU1234567",
		ContainerSizeType: "40FT",
		RouteType:         "WAREHOUSE",
		WarehouseName:     "Chennai Bonded WH",
		GateInDate:        "2026-11-15",
		DeliveryStatus:    "IN_WAREHOUSE",
	})
	if err != nil {
		t.Fatalf("create container: %v", err)
	}

	// Create an expense invoice via expenses.Service
	sp, err := env.expSvc.CreateServiceProvider(models.ServiceProviderInput{Name: "Swift CHA Services"})
	if err != nil {
		t.Fatalf("create service provider: %v", err)
	}
	et, err := env.expSvc.CreateExpenseType(models.ExpenseTypeInput{Name: "CHA Agency Fee", IsActive: true})
	if err != nil {
		t.Fatalf("create expense type: %v", err)
	}
	_, err = env.expSvc.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID:        sh.ID,
		ServiceProviderID: sp.ID,
		InvoiceNo:         "CHA-2026-01",
		InvoiceDate:       "2026-11-16",
		Currency:          "INR",
		Lines: []models.ExpenseLineInput{
			{ExpenseTypeID: et.ID, AmountPaise: 500000, CGSTRateBP: 900, SGSTRateBP: 900},
		},
	})
	if err != nil {
		t.Fatalf("create expense invoice: %v", err)
	}

	// Verify workflow does NOT exist yet before GetWizardState
	var wfCountBefore int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM shipment_clearance_workflows WHERE shipment_id = ?`, sh.ID).Scan(&wfCountBefore); err != nil || wfCountBefore != 0 {
		t.Fatalf("expected 0 workflow rows before GetWizardState, got %d (err=%v)", wfCountBefore, err)
	}

	// Call GetWizardState -> lazily provisions workflow + 11 activities and reconciles live
	state, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState failed: %v", err)
	}
	if !strings.HasPrefix(state.WorkflowID, "SCW-") {
		t.Fatalf("expected SCW-* WorkflowID, got %q", state.WorkflowID)
	}
	if len(state.Activities) != 11 {
		t.Fatalf("expected 11 canonical activities, got %d", len(state.Activities))
	}
	if len(state.Milestones) != 8 {
		t.Fatalf("expected 8 canonical milestones, got %d", len(state.Milestones))
	}

	var actCount int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM shipment_clearance_activities WHERE workflow_id = ? AND deleted_at IS NULL`, state.WorkflowID).Scan(&actCount); err != nil || actCount != 11 {
		t.Fatalf("expected 11 persisted activity rows, got %d (err=%v)", actCount, err)
	}

	if got := findActivity(t, state, "SUPPLIER_INVOICE").Status; got != "COMPLETED" {
		t.Fatalf("expected SUPPLIER_INVOICE == COMPLETED, got %s", got)
	}
	if got := findActivity(t, state, "COMMERCIAL_INVOICE_LINES").Status; got != "COMPLETED" {
		t.Fatalf("expected COMMERCIAL_INVOICE_LINES == COMPLETED, got %s", got)
	}
	if got := findActivity(t, state, "CARGO_ROUTING_AND_DELIVERY").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY == IN_PROGRESS, got %s", got)
	}
	if got := findActivity(t, state, "EXPENSES_ENTRY").Status; got != "COMPLETED" {
		t.Fatalf("expected EXPENSES_ENTRY == COMPLETED, got %s", got)
	}
	if got := findActivity(t, state, "BOE_FIRST_COPY").Status; got != "PENDING" {
		t.Fatalf("expected BOE_FIRST_COPY == PENDING, got %s", got)
	}
	if got := findActivity(t, state, "TALLY_SHIPMENT_VOUCHERS").Status; got != "PENDING" {
		t.Fatalf("expected TALLY_SHIPMENT_VOUCHERS == PENDING, got %s", got)
	}
	if got := findActivity(t, state, "TALLY_EXPENSE_VOUCHERS").Status; got != "PENDING" {
		t.Fatalf("expected TALLY_EXPENSE_VOUCHERS == PENDING, got %s", got)
	}
	for _, a := range state.Activities {
		if a.ActivityCode == "SUPPLIER_PAYMENT" {
			t.Fatalf("SUPPLIER_PAYMENT must not be present in canonical activities")
		}
	}
}

func TestSetActivityStatus_PinnedOptionalAndBlockedSurvivesRestart(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	sh, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-PIN-001",
		InvoiceDate:     "2026-11-12",
		GoodsCategory:   "Electronics",
		InvoiceValue:    2500.0,
		InvoiceCurrency: "USD",
		Incoterm:        "FOB",
		Status:          "in-transit",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "EXPENSES_ENTRY",
		Status:       "OPTIONAL",
		Notes:        strPtr("No external CHA/CFS expenses"),
	}); err != nil {
		t.Fatalf("pin EXPENSES_ENTRY OPTIONAL: %v", err)
	}

	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:    sh.ID,
		ActivityCode:  "CARGO_ROUTING_AND_DELIVERY",
		Status:        "BLOCKED",
		BlockerReason: "Awaiting transporter dispatch slot",
	}); err != nil {
		t.Fatalf("pin CARGO_ROUTING_AND_DELIVERY BLOCKED: %v", err)
	}

	// Verify SetActivityStatus recorded matching camelCase audit_logs and user_activity_audit_logs
	var beforeJSON, afterJSON string
	if err := env.db.QueryRow(`
		SELECT before_json, after_json
		FROM audit_logs
		WHERE table_name = 'shipment_clearance_activities'
		ORDER BY id DESC LIMIT 1`).Scan(&beforeJSON, &afterJSON); err != nil {
		t.Fatalf("query activity audit_logs: %v", err)
	}
	var beforeMap, afterMap map[string]any
	if err := json.Unmarshal([]byte(beforeJSON), &beforeMap); err != nil {
		t.Fatalf("unmarshal before_json: %v", err)
	}
	if err := json.Unmarshal([]byte(afterJSON), &afterMap); err != nil {
		t.Fatalf("unmarshal after_json: %v", err)
	}
	for _, key := range []string{"shipmentId", "activityCode", "status", "isStatusPinned", "blockerReason", "notes"} {
		if _, ok := beforeMap[key]; !ok {
			t.Fatalf("expected camelCase key %q in audit before_json: %s", key, beforeJSON)
		}
		if _, ok := afterMap[key]; !ok {
			t.Fatalf("expected camelCase key %q in audit after_json: %s", key, afterJSON)
		}
	}
	var setStatusAuditCount int
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM user_activity_audit_logs WHERE action_name = 'shipment_wizard.set_activity_status'`).Scan(&setStatusAuditCount)
	if setStatusAuditCount < 2 {
		t.Fatalf("expected >= 2 user_activity_audit_logs for set_activity_status, got %d", setStatusAuditCount)
	}

	// Simulate app restart by instantiating a brand new Service on the same DB
	restartedWiz := shipment_wizard.NewService(env.db, env.sec, env.audit, env.attDir)
	stateAfterRestart, err := restartedWiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after restart: %v", err)
	}

	expAct := findActivity(t, stateAfterRestart, "EXPENSES_ENTRY")
	if expAct.Status != "OPTIONAL" || !expAct.IsStatusPinned || expAct.Notes != "No external CHA/CFS expenses" {
		t.Fatalf("expected pinned OPTIONAL EXPENSES_ENTRY to survive restart, got %+v", expAct)
	}

	// Changing status without resending Notes (Notes: nil) preserves existing notes
	if _, err := restartedWiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:    sh.ID,
		ActivityCode:  "EXPENSES_ENTRY",
		Status:        "BLOCKED",
		BlockerReason: "Waiting on revised CHA invoice",
	}); err != nil {
		t.Fatalf("re-pin EXPENSES_ENTRY BLOCKED with omitted notes: %v", err)
	}
	statePreservedNote, err := restartedWiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after status change: %v", err)
	}
	if got := findActivity(t, statePreservedNote, "EXPENSES_ENTRY"); got.Notes != "No external CHA/CFS expenses" {
		t.Fatalf("expected Notes preserved on status change with nil Notes, got %q", got.Notes)
	}

	delivAct := findActivity(t, stateAfterRestart, "CARGO_ROUTING_AND_DELIVERY")
	if delivAct.Status != "BLOCKED" || !delivAct.IsStatusPinned || delivAct.BlockerReason != "Awaiting transporter dispatch slot" {
		t.Fatalf("expected pinned BLOCKED CARGO_ROUTING_AND_DELIVERY to survive restart, got %+v", delivAct)
	}
	if stateAfterRestart.FreezeReadiness.BlockedCount != 1 || len(stateAfterRestart.FreezeReadiness.BlockedItems) != 1 || stateAfterRestart.FreezeReadiness.BlockedItems[0].ActivityCode != "CARGO_ROUTING_AND_DELIVERY" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY in FreezeReadiness.BlockedItems, got %+v", stateAfterRestart.FreezeReadiness)
	}

	// Externally mark shipment delivered on shipments table -> canonical COMPLETED must override BLOCKED pin
	if _, err := env.db.Exec(`
		UPDATE shipments
		SET status = 'delivered', date_of_delivery = '2026-11-18'
		WHERE id = ?`, sh.ID); err != nil {
		t.Fatalf("external delivery update: %v", err)
	}

	reconciled, err := restartedWiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after delivery: %v", err)
	}
	delivDone := findActivity(t, reconciled, "CARGO_ROUTING_AND_DELIVERY")
	if delivDone.Status != "COMPLETED" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY to reconcile to COMPLETED after external delivery, got %+v", delivDone)
	}
	if got := findActivity(t, reconciled, "EXPENSES_ENTRY").Status; got != "BLOCKED" {
		t.Fatalf("expected EXPENSES_ENTRY to remain BLOCKED, got %s", got)
	}

	// Unpinning EXPENSES_ENTRY without Notes preserves existing notes; explicitly passing Notes:"" clears it
	unpinned, err := restartedWiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "EXPENSES_ENTRY",
		Unpin:        true,
	})
	if err != nil {
		t.Fatalf("unpin EXPENSES_ENTRY: %v", err)
	}
	if got := findActivity(t, unpinned, "EXPENSES_ENTRY"); got.Status != "PENDING" || got.IsStatusPinned || got.Notes != "No external CHA/CFS expenses" {
		t.Fatalf("expected unpinned EXPENSES_ENTRY == PENDING with preserved notes, got %+v", got)
	}

	clearedNote, err := restartedWiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "EXPENSES_ENTRY",
		Status:       "OPTIONAL",
		Notes:        strPtr(""),
	})
	if err != nil {
		t.Fatalf("clear notes: %v", err)
	}
	if got := findActivity(t, clearedNote, "EXPENSES_ENTRY"); got.Notes != "" {
		t.Fatalf("expected empty string Notes to clear notes, got %q", got.Notes)
	}

	// Legacy FREIGHT_LINER_CHARGES / DELIVERY_ORDER rows in pre-existing DBs are retired automatically on GetWizardState.
	for _, retiredCode := range []string{"FREIGHT_LINER_CHARGES", "DELIVERY_ORDER"} {
		if _, err := env.db.Exec(`
			INSERT INTO shipment_clearance_activities (id, workflow_id, shipment_id, milestone_key, activity_code, status, is_status_pinned)
			VALUES (?, ?, ?, 'boe_final_copy', ?, 'BLOCKED', 1)`,
			"SCA-RET-"+retiredCode, stateAfterRestart.WorkflowID, sh.ID, retiredCode,
		); err != nil {
			t.Fatalf("insert retired activity %s: %v", retiredCode, err)
		}
	}
	afterRetire, err := restartedWiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState retiring legacy activities: %v", err)
	}
	if len(afterRetire.Activities) != 11 {
		t.Fatalf("expected 11 activities after retiring legacy rows, got %d", len(afterRetire.Activities))
	}
	var activeRetiredCount int
	if err := env.db.QueryRow(`
		SELECT COUNT(*) FROM shipment_clearance_activities
		WHERE workflow_id = ? AND activity_code IN ('FREIGHT_LINER_CHARGES', 'DELIVERY_ORDER') AND deleted_at IS NULL`,
		stateAfterRestart.WorkflowID,
	).Scan(&activeRetiredCount); err != nil || activeRetiredCount != 0 {
		t.Fatalf("expected 0 active retired activity rows, got %d (err=%v)", activeRetiredCount, err)
	}
}

func TestSetActiveStep_PersistsAcrossRestart(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	sh, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-STEP-001",
		InvoiceDate:     "2026-11-14",
		GoodsCategory:   "Spares",
		InvoiceValue:    500.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "docs-rcvd",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	if err := env.wiz.SetActiveStep(sh.ID, "boe_first_copy"); err != nil {
		t.Fatalf("SetActiveStep failed: %v", err)
	}

	// Re-instantiate service on same DB to simulate restart
	restartedWiz := shipment_wizard.NewService(env.db, env.sec, env.audit, env.attDir)
	state, err := restartedWiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after SetActiveStep: %v", err)
	}
	if state.CurrentStepKey != "boe_first_copy" {
		t.Fatalf("expected CurrentStepKey == boe_first_copy, got %q", state.CurrentStepKey)
	}

	// Verify audit_logs and user_activity_audit_logs recorded the step transition
	var auditCount, activityCount int
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'shipment_clearance_workflows' AND row_id = ? AND action = 'UPDATE'`, state.WorkflowID).Scan(&auditCount)
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM user_activity_audit_logs WHERE entity_id = ? AND action_name = 'shipment_wizard.set_active_step'`, state.WorkflowID).Scan(&activityCount)
	if auditCount == 0 || activityCount == 0 {
		t.Fatalf("expected audit_logs (%d) and user_activity_audit_logs (%d) for SetActiveStep", auditCount, activityCount)
	}
}

func TestReconcileBOENullableAttachmentsCalculationsAndFreezeLock(t *testing.T) {
	env := setupWizardEnv(t)
	sup, item := createBaseSupplierAndItem(t, env)

	boeRec, err := env.boeSvc.Create(models.BOEDetailInput{
		BENumber:      "BE-WIZ-301",
		BEDate:        "2026-11-20",
		Location:      "INMAA4",
		BOEStage:      "FIRST_COPY",
		FirstCopyDate: "2026-11-20",
	})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}

	sh, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-BOE-301",
		InvoiceDate:     "2026-11-18",
		GoodsCategory:   "Machinery",
		InvoiceValue:    5000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		BLAWBNumber:     "BL-301",
		BLAWBDate:       "2026-11-18",
		BOEID:           boeRec.ID,
		Status:          "customs-clearance",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	// Attach First Copy with NULL boe_calculation_id
	if _, err := env.boeSvc.SaveAttachmentWithCategory("", boeRec.ID, "FIRST_COPY", "first_copy.pdf", []byte("%PDF-1.4 first")); err != nil {
		t.Fatalf("SaveAttachmentWithCategory FIRST_COPY: %v", err)
	}

	state1, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState stage 1: %v", err)
	}
	if state1.BOE == nil || state1.BOE.BENumber != "BE-WIZ-301" || len(state1.BOEAttachments) != 1 {
		t.Fatalf("expected BOE ref and 1 attachment with nullable calc_id, got boe=%+v atts=%d", state1.BOE, len(state1.BOEAttachments))
	}
	if got := findActivity(t, state1, "BOE_FIRST_COPY").Status; got != "COMPLETED" {
		t.Fatalf("expected BOE_FIRST_COPY == COMPLETED, got %s", got)
	}
	if got := findActivity(t, state1, "CUSTOMS_DUTY_PAYMENT").Status; got != "PENDING" {
		t.Fatalf("expected CUSTOMS_DUTY_PAYMENT == PENDING, got %s", got)
	}
	if got := findActivity(t, state1, "BOE_FINAL_COPY").Status; got != "PENDING" {
		t.Fatalf("expected BOE_FINAL_COPY == PENDING, got %s", got)
	}

	// Promote to FINAL_COPY without boe_calculations -> BOE_FINAL_COPY should be IN_PROGRESS
	if _, err := env.boeSvc.Update(boeRec.ID, models.BOEDetailInput{
		BENumber:      "BE-WIZ-301",
		BEDate:        "2026-11-20",
		Location:      "INMAA4",
		BOEStage:      "FINAL_COPY",
		FinalCopyDate: "2026-11-22",
		OOCDate:       "2026-11-22",
		DutyPaid:      150000,
		ChallanNumber: "CH-301",
		PaymentDate:   "2026-11-21",
	}); err != nil {
		t.Fatalf("update BOE final copy: %v", err)
	}

	state2, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState stage 2: %v", err)
	}
	if got := findActivity(t, state2, "CUSTOMS_DUTY_PAYMENT").Status; got != "COMPLETED" {
		t.Fatalf("expected CUSTOMS_DUTY_PAYMENT == COMPLETED, got %s", got)
	}
	if got := findActivity(t, state2, "BOE_FINAL_COPY").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected BOE_FINAL_COPY == IN_PROGRESS without boe_calculations, got %s", got)
	}

	// Insert boe_calculations row -> BOE_FINAL_COPY reconciles to COMPLETED with summary metrics
	if _, err := env.db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-WIZ-301', ?, ?, ?, 'INV-BOE-301', 'Reconciled', ?, '[]', ?)`,
		sh.ID, boeRec.ID, sup.SupplierName,
		`{"exchangeRate":84.5,"freightCost":25000,"exwCost":5000,"interest":120}`,
		`{"totalAssessableValue":452500,"customsDutyTotal":150000,"cashCustomsDutyTotal":150000,"items":[]}`,
	); err != nil {
		t.Fatalf("insert boe_calculations: %v", err)
	}
	// Mark remaining operational items complete (finalized invoice, freight/DO, delivery, expense)
	if _, err := env.invWizSvc.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           sh.ID,
		Finalize:             true,
		LineTotalDecimals:    2,
		InvoiceTotalDecimals: 2,
		Lines:                []models.InvoiceLineInput{{ItemID: item.ID, Quantity: 100, UnitPrice: 50.0}},
	}); err != nil {
		t.Fatalf("finalize invoice: %v", err)
	}

	state3, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState stage 3: %v", err)
	}
	if got := findActivity(t, state3, "BOE_FINAL_COPY").Status; got != "COMPLETED" {
		t.Fatalf("expected BOE_FINAL_COPY == COMPLETED, got %s", got)
	}
	if state3.BOE == nil || !state3.BOE.HasCalculation || state3.BOE.ExchangeRate != 84.5 || state3.BOE.CustomsDutyTotal != 150000 || state3.BOE.AssessableTotal != 452500 {
		t.Fatalf("expected hydrated BOE calculation summary, got %+v", state3.BOE)
	}

	// Freeze shipment -> SHIPMENT_FREEZE == COMPLETED and SetActivityStatus must be blocked
	if _, err := env.shipSvc.Freeze(sh.ID); err != nil {
		t.Fatalf("freeze shipment: %v", err)
	}
	frozenState, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState frozen: %v", err)
	}
	if frozenState.OverallStatus != "FROZEN" || findActivity(t, frozenState, "SHIPMENT_FREEZE").Status != "COMPLETED" {
		t.Fatalf("expected FROZEN overall status and SHIPMENT_FREEZE == COMPLETED, got overall=%s freeze=%s", frozenState.OverallStatus, findActivity(t, frozenState, "SHIPMENT_FREEZE").Status)
	}
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "EXPENSES_ENTRY",
		Status:       "OPTIONAL",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error from SetActivityStatus, got %v", err)
	}
	// UI tab navigation (SetActiveStep) remains allowed for viewing frozen dossiers
	if err := env.wiz.SetActiveStep(sh.ID, "freeze"); err != nil {
		t.Fatalf("expected SetActiveStep to allow inspecting frozen shipment tabs, got %v", err)
	}
}

func TestListWizardShipments_FiltersAndSetDB(t *testing.T) {
	env := setupWizardEnv(t)
	sup, item := createBaseSupplierAndItem(t, env)

	// 1. In warehouse shipment
	shWH, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-Q-WH",
		InvoiceDate:     "2026-11-10",
		GoodsCategory:   "Spares",
		InvoiceValue:    500,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "in-warehouse",
	})
	if err != nil {
		t.Fatalf("create shWH: %v", err)
	}
	if _, err := env.contRepo.Create(models.ShipmentContainerInput{
		ShipmentID:      shWH.ID,
		ContainerNumber: "CONT-WH-1",
		RouteType:       "WAREHOUSE",
		WarehouseName:   "Port CFS",
		GateInDate:      "2026-11-12",
		DeliveryStatus:  "IN_WAREHOUSE",
	}); err != nil {
		t.Fatalf("create warehouse container: %v", err)
	}

	// 2. Ready to freeze shipment (all operational steps completed, supplier payment still unpaid!)
	boeReady, err := env.boeSvc.Create(models.BOEDetailInput{
		BENumber:      "BE-Q-RDY",
		BEDate:        "2026-11-12",
		Location:      "INMAA4",
		BOEStage:      "FINAL_COPY",
		DutyPaid:      25000,
		ChallanNumber: "CH-Q-RDY",
		PaymentDate:   "2026-11-12",
	})
	if err != nil {
		t.Fatalf("create boeReady: %v", err)
	}
	shReady, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-Q-RDY",
		InvoiceDate:     "2026-11-12",
		GoodsCategory:   "Spares",
		InvoiceValue:    500,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		BLAWBNumber:     "BL-Q-RDY",
		BLAWBDate:       "2026-11-12",
		BOEID:           boeReady.ID,
		Status:          "delivered",
		DateOfDelivery:  "2026-11-14",
	})
	if err != nil {
		t.Fatalf("create shReady: %v", err)
	}
	if _, err := env.invWizSvc.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           shReady.ID,
		Finalize:             true,
		LineTotalDecimals:    2,
		InvoiceTotalDecimals: 2,
		Lines:                []models.InvoiceLineInput{{ItemID: item.ID, Quantity: 10, UnitPrice: 50.0}},
	}); err != nil {
		t.Fatalf("finalize shReady invoice: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-Q-RDY', ?, ?, ?, 'INV-Q-RDY', 'Reconciled', '{}', '[]', '{}')`,
		shReady.ID, boeReady.ID, sup.SupplierName,
	); err != nil {
		t.Fatalf("insert boeReady calc: %v", err)
	}
	for _, code := range []string{"EXPENSES_ENTRY", "TALLY_SHIPMENT_VOUCHERS", "TALLY_EXPENSE_VOUCHERS"} {
		if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
			ShipmentID:   shReady.ID,
			ActivityCode: code,
			Status:       "OPTIONAL",
		}); err != nil {
			t.Fatalf("mark shReady %s optional: %v", code, err)
		}
	}

	// 4. Frozen shipment
	shFrozen, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-Q-FRZ",
		InvoiceDate:     "2026-11-13",
		GoodsCategory:   "Spares",
		InvoiceValue:    300,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "delivered",
	})
	if err != nil {
		t.Fatalf("create shFrozen: %v", err)
	}
	if _, err := env.shipSvc.Freeze(shFrozen.ID); err != nil {
		t.Fatalf("freeze shFrozen: %v", err)
	}

	all, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{})
	if err != nil || len(all) != 3 {
		t.Fatalf("expected 3 shipments in queue, got %d (err=%v)", len(all), err)
	}

	whList, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Status: "in_warehouse"})
	if err != nil || len(whList) != 1 || whList[0].ShipmentID != shWH.ID || !whList[0].InWarehouse {
		t.Fatalf("expected 1 in_warehouse shipment (%s), got %+v (err=%v)", shWH.ID, whList, err)
	}

	rdyList, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Status: "ready_to_freeze"})
	if err != nil || len(rdyList) != 1 || rdyList[0].ShipmentID != shReady.ID || rdyList[0].OverallStatus != "READY_TO_FREEZE" {
		t.Fatalf("expected 1 ready_to_freeze shipment (%s), got %+v (err=%v)", shReady.ID, rdyList, err)
	}

	frzList, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Status: "frozen"})
	if err != nil || len(frzList) != 1 || frzList[0].ShipmentID != shFrozen.ID || !frzList[0].IsFrozen {
		t.Fatalf("expected 1 frozen shipment (%s), got %+v (err=%v)", shFrozen.ID, frzList, err)
	}

	searchList, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Search: "BE-Q-RDY"})
	if err != nil || len(searchList) != 1 || searchList[0].ShipmentID != shReady.ID {
		t.Fatalf("expected BE-Q-RDY search to find %s, got %+v (err=%v)", shReady.ID, searchList, err)
	}

	// Verify SetDB rebinds cleanly to a fresh DB
	tmp2 := t.TempDir()
	mgr2, err := connection.OpenEncrypted(filepath.Join(tmp2, "wizard_test_2.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open second db: %v", err)
	}
	defer func() { _ = mgr2.Close() }()
	if _, err := migrations.Run(context.Background(), mgr2.DB(), "1.0.0", nil); err != nil {
		t.Fatalf("migrate second db: %v", err)
	}
	env.wiz.SetDB(mgr2.DB())
	emptyList, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{})
	if err != nil || len(emptyList) != 0 {
		t.Fatalf("expected 0 shipments after SetDB to empty DB, got %d (err=%v)", len(emptyList), err)
	}
}

func TestRBACAndValidationErrors(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	sh, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-RBAC-01",
		InvoiceDate:     "2026-11-15",
		GoodsCategory:   "Spares",
		InvoiceValue:    100,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "docs-rcvd",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	// Validation errors while authenticated as admin
	if err := env.wiz.SetActiveStep(sh.ID, "invalid_step"); err == nil {
		t.Fatalf("expected invalid stepKey error")
	}
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "UNKNOWN_CODE",
		Status:       "OPTIONAL",
	}); err == nil {
		t.Fatalf("expected invalid activityCode error")
	}
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "EXPENSES_ENTRY",
		Status:       "BLOCKED",
	}); err == nil {
		t.Fatalf("expected error when BLOCKED without blockerReason")
	}
	for _, st := range []string{"COMPLETED", "OPTIONAL", "BLOCKED"} {
		if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
			ShipmentID:    sh.ID,
			ActivityCode:  "SHIPMENT_FREEZE",
			Status:        st,
			BlockerReason: "Attempt freeze pin",
		}); err == nil {
			t.Fatalf("expected error when pinning SHIPMENT_FREEZE to %s via SetActivityStatus", st)
		}
	}
	for _, st := range []string{"PENDING", "IN_PROGRESS", "BOGUS"} {
		if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
			ShipmentID:   sh.ID,
			ActivityCode: "EXPENSES_ENTRY",
			Status:       st,
		}); err == nil {
			t.Fatalf("expected error when passing non-pinnable status %s without Unpin=true", st)
		}
	}

	// Switch role to viewer -> reads pass, writes fail with PermDataWrite error
	if err := env.sec.AssignUserRole("admin", "viewer"); err != nil {
		t.Fatalf("assign viewer role: %v", err)
	}
	if _, err := env.sec.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("re-authenticate as viewer: %v", err)
	}

	if _, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{}); err != nil {
		t.Fatalf("expected viewer ListWizardShipments to succeed, got %v", err)
	}
	if _, err := env.wiz.GetWizardState(sh.ID); err != nil {
		t.Fatalf("expected viewer GetWizardState to succeed, got %v", err)
	}
	if _, err := env.wiz.GetFreezeReadiness(sh.ID); err != nil {
		t.Fatalf("expected viewer GetFreezeReadiness to succeed, got %v", err)
	}
	if err := env.wiz.SetActiveStep(sh.ID, "bl_awb"); err == nil {
		t.Fatalf("expected viewer SetActiveStep to fail PermDataWrite")
	}
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "EXPENSES_ENTRY",
		Status:       "OPTIONAL",
	}); err == nil {
		t.Fatalf("expected viewer SetActivityStatus to fail PermDataWrite")
	}
	if _, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		ShipmentID: sh.ID, SupplierID: sup.ID, InvoiceNumber: "INV-RBAC-01", InvoiceDate: "2026-11-15", InvoiceValue: 100,
	}); err == nil {
		t.Fatalf("expected viewer SaveStepInvoiceHeader to fail PermDataWrite")
	}
	if _, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{ShipmentID: sh.ID, BLAWBNumber: "BL-1", BLAWBDate: "2026-11-15"}); err == nil {
		t.Fatalf("expected viewer SaveStepBLAWB to fail PermDataWrite")
	}
	if _, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{ShipmentID: sh.ID, BENumber: "BE-1", BEDate: "2026-11-15"}); err == nil {
		t.Fatalf("expected viewer SaveStepBOEFirstCopy to fail PermDataWrite")
	}
	if _, err := env.wiz.UnlinkBOE(sh.ID); err == nil {
		t.Fatalf("expected viewer UnlinkBOE to fail PermDataWrite")
	}
	if _, err := env.wiz.SaveStepDutyPayment(models.SaveWizardDutyPaymentRequest{ShipmentID: sh.ID, DutyPaid: 100}); err == nil {
		t.Fatalf("expected viewer SaveStepDutyPayment to fail PermDataWrite")
	}
	if _, err := env.wiz.SaveStepBOEFinalCopy(models.SaveWizardBOEFinalCopyRequest{ShipmentID: sh.ID, OOCDate: "2026-11-15"}); err == nil {
		t.Fatalf("expected viewer SaveStepBOEFinalCopy to fail PermDataWrite")
	}
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{ShipmentID: sh.ID, ActionType: "DIRECT_DELIVER"}); err == nil {
		t.Fatalf("expected viewer SaveStepDeliveryOrWarehouse to fail PermDataWrite")
	}
	if _, err := env.wiz.UploadBOEStageAttachment(sh.ID, "FIRST_COPY", "a.pdf", base64.StdEncoding.EncodeToString([]byte("pdf"))); err == nil {
		t.Fatalf("expected viewer UploadBOEStageAttachment to fail PermDataWrite")
	}
	if _, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{ShipmentID: sh.ID, ConfirmIncompleteFreeze: true}); err == nil {
		t.Fatalf("expected viewer FreezeShipment to fail PermDataWrite")
	}
	if _, err := env.wiz.UnfreezeShipment(sh.ID); err == nil {
		t.Fatalf("expected viewer UnfreezeShipment to fail permission check")
	}
}

func TestCARGORouting_PartialDeliveryAndInTransitStaysInProgress(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	sh, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:          sup.ID,
		InvoiceNumber:       "INV-MULTI-CONT-01",
		InvoiceDate:         "2026-11-15",
		GoodsCategory:       "Machinery",
		InvoiceValue:        3000,
		InvoiceCurrency:     "USD",
		Incoterm:            "CIF",
		Status:              "partially-delivered",
		DateOfDelivery:      "2026-11-20",
		FactoryDeliveryDate: "2026-11-20",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	c1, err := env.contRepo.Create(models.ShipmentContainerInput{
		ShipmentID:      sh.ID,
		ContainerNumber: "CONT-PART-1",
		RouteType:       "DIRECT",
		DeliveryStatus:  "DELIVERED",
		DateOfDelivery:  "2026-11-20",
	})
	if err != nil {
		t.Fatalf("create c1: %v", err)
	}
	c2, err := env.contRepo.Create(models.ShipmentContainerInput{
		ShipmentID:      sh.ID,
		ContainerNumber: "CONT-PART-2",
		RouteType:       "DIRECT",
		DeliveryStatus:  "IN_TRANSIT",
	})
	if err != nil {
		t.Fatalf("create c2: %v", err)
	}

	stateTransit, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState with 1 delivered + 1 in_transit: %v", err)
	}
	if got := findActivity(t, stateTransit, "CARGO_ROUTING_AND_DELIVERY").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY == IN_PROGRESS while 1 container is IN_TRANSIT, got %s", got)
	}

	// Change container 2 to PENDING (still partial delivery with DateOfDelivery set on shipment)
	if _, err := env.contRepo.Update(c2.ID, models.ShipmentContainerInput{
		ShipmentID:      sh.ID,
		ContainerNumber: c2.ContainerNumber,
		RouteType:       "DIRECT",
		DeliveryStatus:  "PENDING",
	}); err != nil {
		t.Fatalf("update c2 PENDING: %v", err)
	}
	// Even if shipments.status were stale 'delivered' with DateOfDelivery set, partial container state stays IN_PROGRESS
	if _, err := env.db.Exec(`UPDATE shipments SET status = 'delivered', date_of_delivery = '2026-11-20' WHERE id = ?`, sh.ID); err != nil {
		t.Fatalf("set stale shipment delivered: %v", err)
	}
	statePending, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState with 1 delivered + 1 pending: %v", err)
	}
	if got := findActivity(t, statePending, "CARGO_ROUTING_AND_DELIVERY").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY == IN_PROGRESS while 1 container is PENDING, got %s", got)
	}

	// Deliver container 2 -> now all containers are DELIVERED -> COMPLETED
	_ = c1
	if _, err := env.contRepo.Update(c2.ID, models.ShipmentContainerInput{
		ShipmentID:      sh.ID,
		ContainerNumber: c2.ContainerNumber,
		RouteType:       "DIRECT",
		DeliveryStatus:  "DELIVERED",
		DateOfDelivery:  "2026-11-21",
	}); err != nil {
		t.Fatalf("update c2 DELIVERED: %v", err)
	}
	stateDone, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after all delivered: %v", err)
	}
	if got := findActivity(t, stateDone, "CARGO_ROUTING_AND_DELIVERY").Status; got != "COMPLETED" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY == COMPLETED once all containers delivered, got %s", got)
	}
}

func TestEndToEndNonSequentialWizardAndFreezeWarning(t *testing.T) {
	env := setupWizardEnv(t)
	sup, item := createBaseSupplierAndItem(t, env)

	// 1. SaveStepInvoiceHeader creates SHP-001 + workflow
	state1, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-E2E-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    4000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "FOB",
	})
	if err != nil {
		t.Fatalf("SaveStepInvoiceHeader create failed: %v", err)
	}
	if state1.Shipment.ID != "SHP-001" {
		t.Fatalf("expected first shipment ID SHP-001, got %q", state1.Shipment.ID)
	}
	if !strings.HasPrefix(state1.WorkflowID, "SCW-") || len(state1.Activities) != 11 {
		t.Fatalf("expected workflow + 11 activities created, got wf=%q acts=%d", state1.WorkflowID, len(state1.Activities))
	}
	if state1.Shipment.Status != "docs-rcvd" {
		t.Fatalf("expected initial status docs-rcvd, got %q", state1.Shipment.Status)
	}

	// Duplicate (supplier_id, invoice_number) must be rejected
	if _, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		SupplierID:      sup.ID,
		InvoiceNumber:   "  inv-e2e-001 ",
		InvoiceDate:     "2026-11-02",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "duplicate") {
		t.Fatalf("expected duplicate shipment error, got %v", err)
	}

	// 2. Non-sequential skip: jump directly to Step 3 SaveStepBOEFirstCopy with ONLY beNumber and beDate
	state2, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: state1.Shipment.ID,
		BENumber:   "BE-E2E-101",
		BEDate:     "2026-11-05",
	})
	if err != nil {
		t.Fatalf("SaveStepBOEFirstCopy failed: %v", err)
	}
	if state2.BOE == nil || state2.BOE.BOEID == "" || state2.Shipment.BOEID != state2.BOE.BOEID {
		t.Fatalf("expected linked BOE on shipment, got boe=%+v shipment.BOEID=%q", state2.BOE, state2.Shipment.BOEID)
	}
	if state2.BOE.BOEStage != "FIRST_COPY" || state2.BOE.Location != "INMAA4" {
		t.Fatalf("expected BOEStage=FIRST_COPY and default Location=INMAA4, got %+v", state2.BOE)
	}
	if state2.Shipment.Status != "customs-clearance" {
		t.Fatalf("expected shipment status customs-clearance after BOE First Copy, got %q", state2.Shipment.Status)
	}
	if got := findActivity(t, state2, "BOE_FIRST_COPY").Status; got != "COMPLETED" {
		t.Fatalf("expected BOE_FIRST_COPY == COMPLETED, got %s", got)
	}

	// 3. 1:1 BOE exclusivity: second shipment claiming same boeId or (beNumber, beDate) must fail
	stateOther, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-E2E-002",
		InvoiceDate:     "2026-11-02",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1500.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
	})
	if err != nil {
		t.Fatalf("create second shipment: %v", err)
	}
	if _, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: stateOther.Shipment.ID,
		BOEID:      state2.BOE.BOEID,
		BENumber:   "BE-E2E-101",
		BEDate:     "2026-11-05",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "already linked") {
		t.Fatalf("expected 1:1 BOE conflict error by BOEID, got %v", err)
	}
	if _, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: stateOther.Shipment.ID,
		BENumber:   "BE-E2E-101",
		BEDate:     "2026-11-05",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "already linked") {
		t.Fatalf("expected 1:1 BOE conflict error by (beNumber, beDate), got %v", err)
	}

	// Verify stateOther remains unlinked
	checkOther, err := env.wiz.GetWizardState(stateOther.Shipment.ID)
	if err != nil {
		t.Fatalf("GetWizardState(stateOther): %v", err)
	}
	if checkOther.Shipment.BOEID != "" || checkOther.BOE != nil {
		t.Fatalf("expected failed 1:1 link to leave second shipment clean, got boeId=%q boe=%+v", checkOther.Shipment.BOEID, checkOther.BOE)
	}

	// 4. Upload First Copy & Challan attachments, save duty payment, save Final Copy
	attFirst, err := env.wiz.UploadBOEStageAttachment(
		state1.Shipment.ID,
		"FIRST_COPY",
		"boe_first.pdf",
		base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 first copy")),
	)
	if err != nil {
		t.Fatalf("UploadBOEStageAttachment FIRST_COPY failed: %v", err)
	}
	if attFirst.DocCategory != "FIRST_COPY" || attFirst.BOEID != state2.BOE.BOEID {
		t.Fatalf("unexpected first copy attachment: %+v", attFirst)
	}

	stateDuty, err := env.wiz.SaveStepDutyPayment(models.SaveWizardDutyPaymentRequest{
		ShipmentID:    state1.Shipment.ID,
		PaymentDate:   "2026-11-06",
		DutyPaid:      85000,
		ChallanNumber: "CH-E2E-101",
		RefID:         "REF-E2E-1",
		TransactionID: "TXN-E2E-1",
	})
	if err != nil {
		t.Fatalf("SaveStepDutyPayment failed: %v", err)
	}
	if got := findActivity(t, stateDuty, "CUSTOMS_DUTY_PAYMENT").Status; got != "COMPLETED" {
		t.Fatalf("expected CUSTOMS_DUTY_PAYMENT == COMPLETED, got %s", got)
	}

	stateFinalBOE, err := env.wiz.SaveStepBOEFinalCopy(models.SaveWizardBOEFinalCopyRequest{
		ShipmentID:    state1.Shipment.ID,
		FinalCopyDate: "2026-11-07",
		OOCDate:       "2026-11-07",
	})
	if err != nil {
		t.Fatalf("SaveStepBOEFinalCopy failed: %v", err)
	}
	if stateFinalBOE.BOE == nil || stateFinalBOE.BOE.BOEStage != "FINAL_COPY" || stateFinalBOE.Shipment.CustomsOOCDate != "2026-11-07" {
		t.Fatalf("expected FINAL_COPY and synced customsOocDate, got boe=%+v ooc=%q", stateFinalBOE.BOE, stateFinalBOE.Shipment.CustomsOOCDate)
	}
	if got := findActivity(t, stateFinalBOE, "BOE_FINAL_COPY").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected BOE_FINAL_COPY == IN_PROGRESS before boe_calculations, got %s", got)
	}

	// 5. Step 5 MOVE_TO_WAREHOUSE on zero-container shipment -> auto-provisions LOT-<id>-01 -> appears in WarehouseDwellReport
	stateWH, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:        state1.Shipment.ID,
		ActionType:        "MOVE_TO_WAREHOUSE",
		WarehouseName:     "Chennai Bonded CFS",
		GateInDate:        "2026-11-09",
		FreeDaysAllowed:   5,
		StorageRatePerDay: 450,
		Remarks:           "LCL cargo lot stored",
	})
	if err != nil {
		t.Fatalf("SaveStepDeliveryOrWarehouse MOVE_TO_WAREHOUSE failed: %v", err)
	}
	if stateWH.Shipment.Status != "in-warehouse" {
		t.Fatalf("expected shipment status in-warehouse, got %q", stateWH.Shipment.Status)
	}
	expectedLot := "LOT-" + state1.Shipment.ID + "-01"
	if len(stateWH.Containers) != 1 || stateWH.Containers[0].ContainerNumber != expectedLot {
		t.Fatalf("expected auto-created lot %q, got %+v", expectedLot, stateWH.Containers)
	}
	if stateWH.Containers[0].FreeDaysAllowed != 5 || stateWH.Containers[0].StorageRatePerDay != 450 {
		t.Fatalf("expected warehouse free days 5 and rate 450, got %+v", stateWH.Containers[0])
	}
	dwell, err := env.shipSvc.GetWarehouseDwellReport("active")
	if err != nil || len(dwell) != 1 || dwell[0].ContainerNumber != expectedLot || dwell[0].ShipmentID != state1.Shipment.ID {
		t.Fatalf("expected auto-lot in GetWarehouseDwellReport(active), got %+v (err=%v)", dwell, err)
	}

	// Dispatch from warehouse -> delivered + date_of_delivery + factory_delivery_date
	stateDeliv, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:     state1.Shipment.ID,
		ActionType:     "DISPATCH_FROM_WAREHOUSE",
		GateOutDate:    "2026-11-15",
		DateOfDelivery: "2026-11-15",
		VehicleNumber:  "TN-01-XY-7788",
	})
	if err != nil {
		t.Fatalf("SaveStepDeliveryOrWarehouse DISPATCH_FROM_WAREHOUSE failed: %v", err)
	}
	if stateDeliv.Shipment.Status != "delivered" || stateDeliv.Shipment.DateOfDelivery != "2026-11-15" || stateDeliv.Shipment.FactoryDeliveryDate != "2026-11-15" {
		t.Fatalf("expected delivered shipment with delivery dates 2026-11-15, got status=%q dod=%q fdd=%q",
			stateDeliv.Shipment.Status, stateDeliv.Shipment.DateOfDelivery, stateDeliv.Shipment.FactoryDeliveryDate)
	}
	if got := findActivity(t, stateDeliv, "CARGO_ROUTING_AND_DELIVERY").Status; got != "COMPLETED" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY == COMPLETED, got %s", got)
	}

	// 6. GetFreezeReadiness lists unresolved operational/expense/tally items
	readiness, err := env.wiz.GetFreezeReadiness(state1.Shipment.ID)
	if err != nil {
		t.Fatalf("GetFreezeReadiness failed: %v", err)
	}
	if readiness.CanFreezeWithoutWarning || !readiness.RequiresOverride || readiness.PendingCount == 0 {
		t.Fatalf("expected unresolved items (BL_AWB, COMMERCIAL_INVOICE_LINES, BOE_FINAL_COPY calc, EXPENSES_ENTRY, TALLY_*) in readiness, got %+v", readiness)
	}

	// FreezeShipment without ConfirmIncompleteFreeze fails when unresolved items exist
	if _, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{
		ShipmentID:              state1.Shipment.ID,
		ConfirmIncompleteFreeze: false,
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "confirm") {
		t.Fatalf("expected incomplete freeze confirmation error, got %v", err)
	}

	// FreezeShipment with ConfirmIncompleteFreeze: true sets is_frozen = 1 and records audit
	frozenState, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{
		ShipmentID:              state1.Shipment.ID,
		ConfirmIncompleteFreeze: true,
		OverrideReason:          "Pending CHA bill arrives next week",
	})
	if err != nil {
		t.Fatalf("FreezeShipment with confirmation failed: %v", err)
	}
	if !frozenState.Shipment.IsFrozen || frozenState.OverallStatus != "FROZEN" ||
		!frozenState.FreezeOverrideConfirmed || frozenState.FreezeOverrideReason != "Pending CHA bill arrives next week" {
		t.Fatalf("unexpected frozen wizard state: %+v", frozenState)
	}
	if got := findActivity(t, frozenState, "SHIPMENT_FREEZE").Status; got != "COMPLETED" {
		t.Fatalf("expected SHIPMENT_FREEZE == COMPLETED, got %s", got)
	}

	var freezeLogCount int
	_ = env.db.QueryRow(`SELECT COUNT(*) FROM user_activity_audit_logs WHERE action_name = 'shipment.freeze' AND entity_id = ?`, state1.Shipment.ID).Scan(&freezeLogCount)
	if freezeLogCount == 0 {
		t.Fatalf("expected shipment.freeze user activity audit log")
	}

	// Subsequent Wizard edits must be blocked while frozen
	if _, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		ShipmentID: state1.Shipment.ID, SupplierID: sup.ID, InvoiceNumber: "INV-CHANGED", InvoiceDate: "2026-11-01", InvoiceValue: 4000,
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on SaveStepInvoiceHeader, got %v", err)
	}
	if _, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{ShipmentID: state1.Shipment.ID, BLAWBNumber: "BL-NEW", BLAWBDate: "2026-11-03"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on SaveStepBLAWB, got %v", err)
	}
	if _, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{ShipmentID: state1.Shipment.ID, BENumber: "BE-FROZEN", BEDate: "2026-11-05"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on SaveStepBOEFirstCopy, got %v", err)
	}
	if _, err := env.wiz.UnlinkBOE(state1.Shipment.ID); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on UnlinkBOE, got %v", err)
	}
	if _, err := env.wiz.SaveStepDutyPayment(models.SaveWizardDutyPaymentRequest{ShipmentID: state1.Shipment.ID, DutyPaid: 999}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on SaveStepDutyPayment, got %v", err)
	}
	if _, err := env.wiz.SaveStepBOEFinalCopy(models.SaveWizardBOEFinalCopyRequest{ShipmentID: state1.Shipment.ID, OOCDate: "2026-11-09"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on SaveStepBOEFinalCopy, got %v", err)
	}
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{ShipmentID: state1.Shipment.ID, ActionType: "DIRECT_DELIVER"}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on SaveStepDeliveryOrWarehouse, got %v", err)
	}
	if _, err := env.wiz.UploadBOEStageAttachment(state1.Shipment.ID, "FINAL_COPY", "blocked.pdf", base64.StdEncoding.EncodeToString([]byte("x"))); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on UploadBOEStageAttachment, got %v", err)
	}

	// Unfreeze restores editability and resets overall status
	unfrozen, err := env.wiz.UnfreezeShipment(state1.Shipment.ID)
	if err != nil {
		t.Fatalf("UnfreezeShipment failed: %v", err)
	}
	if unfrozen.Shipment.IsFrozen || unfrozen.OverallStatus != "IN_PROGRESS" || unfrozen.FreezeOverrideConfirmed {
		t.Fatalf("unexpected unfrozen state: %+v", unfrozen)
	}
	if got := findActivity(t, unfrozen, "SHIPMENT_FREEZE").Status; got != "PENDING" {
		t.Fatalf("expected SHIPMENT_FREEZE == PENDING after unfreeze, got %s", got)
	}

	// Edits work again after unfreeze: test SaveStepBLAWB + container upsert preserving history, and UnlinkBOE + re-link
	stateBL, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID:    state1.Shipment.ID,
		ShipmentMode:  "Sea",
		ShipmentType:  "LCL",
		BLAWBNumber:   "HBL-E2E-101",
		BLAWBDate:     "2026-11-02",
		ForwarderName: "DHL Global Forwarding",
		VesselName:    "MV Horizon",
		GrossWeightKg: 1250.5,
		ETD:           "2026-11-02",
		ETA:           "2026-11-08",
		Containers: []models.ShipmentContainerInput{
			{
				ID:                stateWH.Containers[0].ID,
				ContainerNumber:   expectedLot,
				ContainerSizeType: "LCL",
				Remarks:           "Updated metadata after unfreeze",
			},
			{
				ContainerNumber:   "CONT-E2E-EXTRA",
				ContainerSizeType: "20FT",
			},
		},
	})
	if err != nil {
		t.Fatalf("SaveStepBLAWB after unfreeze failed: %v", err)
	}
	if got := findActivity(t, stateBL, "BL_AWB_DETAILS").Status; got != "COMPLETED" {
		t.Fatalf("expected BL_AWB_DETAILS == COMPLETED, got %s", got)
	}
	if len(stateBL.Containers) != 2 {
		t.Fatalf("expected 2 containers after BL upsert, got %+v", stateBL.Containers)
	}
	var lotFound, extraFound bool
	for _, c := range stateBL.Containers {
		if c.ContainerNumber == expectedLot {
			lotFound = true
			if c.DeliveryStatus != "DELIVERED" || c.GateInDate != "2026-11-09" || c.Remarks != "Updated metadata after unfreeze" {
				t.Fatalf("expected existing container movement history preserved during BL upsert, got %+v", c)
			}
		}
		if c.ContainerNumber == "CONT-E2E-EXTRA" {
			extraFound = true
		}
	}
	if !lotFound || !extraFound {
		t.Fatalf("expected both %q and CONT-E2E-EXTRA in containers, got %+v", expectedLot, stateBL.Containers)
	}

	// Test SaveStepInvoiceHeader update preserves Step 2-4 fields
	stateInvUpdated, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		ShipmentID:      state1.Shipment.ID,
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-E2E-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Precision Machinery",
		InvoiceValue:    4250.0,
		InvoiceCurrency: "USD",
		Incoterm:        "FOB",
	})
	if err != nil {
		t.Fatalf("SaveStepInvoiceHeader update failed: %v", err)
	}
	if stateInvUpdated.Shipment.GoodsCategory != "Precision Machinery" || stateInvUpdated.Shipment.InvoiceValue != 4250.0 ||
		stateInvUpdated.Shipment.BLAWBNumber != "HBL-E2E-101" || stateInvUpdated.Shipment.BOEID != stateBL.Shipment.BOEID {
		t.Fatalf("expected SaveStepInvoiceHeader update to preserve BL/BOE fields, got %+v", stateInvUpdated.Shipment)
	}

	// Upload FINAL_COPY attachment via DataURL prefix
	attFinal, err := env.wiz.UploadBOEStageAttachment(
		state1.Shipment.ID,
		"FINAL_COPY",
		"boe_final.pdf",
		"data:application/pdf;base64,"+base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 final copy")),
	)
	if err != nil {
		t.Fatalf("UploadBOEStageAttachment FINAL_COPY data URL failed: %v", err)
	}
	if attFinal.DocCategory != "FINAL_COPY" {
		t.Fatalf("expected FINAL_COPY attachment category, got %+v", attFinal)
	}

	// UnlinkBOE clears 1:1 link so second shipment can claim that BOE
	prevBOEID := stateBL.BOE.BOEID
	unlinkedState, err := env.wiz.UnlinkBOE(state1.Shipment.ID)
	if err != nil {
		t.Fatalf("UnlinkBOE failed: %v", err)
	}
	if unlinkedState.Shipment.BOEID != "" || unlinkedState.BOE != nil {
		t.Fatalf("expected BOE unlinked, got boeId=%q boe=%+v", unlinkedState.Shipment.BOEID, unlinkedState.BOE)
	}
	if got := findActivity(t, unlinkedState, "BOE_FIRST_COPY").Status; got != "PENDING" {
		t.Fatalf("expected BOE_FIRST_COPY == PENDING after unlink, got %s", got)
	}
	claimedByOther, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: stateOther.Shipment.ID,
		BOEID:      prevBOEID,
	})
	if err != nil {
		t.Fatalf("expected second shipment to claim unlinked BOE %s, got %v", prevBOEID, err)
	}
	if claimedByOther.Shipment.BOEID != prevBOEID {
		t.Fatalf("expected stateOther.BOEID == %s, got %s", prevBOEID, claimedByOther.Shipment.BOEID)
	}

	// Clean freeze without warning when all 10 non-informational operational items are complete/optional
	// (Also test SaveStepDeliveryOrWarehouse DIRECT_DELIVER on zero-container shipmentOther)
	_, err = env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID:  stateOther.Shipment.ID,
		BLAWBNumber: "BL-OTHER-01",
		BLAWBDate:   "2026-11-02",
	})
	if err != nil {
		t.Fatalf("SaveStepBLAWB other: %v", err)
	}
	if _, err := env.invWizSvc.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           stateOther.Shipment.ID,
		Finalize:             true,
		LineTotalDecimals:    2,
		InvoiceTotalDecimals: 2,
		Lines:                []models.InvoiceLineInput{{ItemID: item.ID, Quantity: 30, UnitPrice: 50.0}},
	}); err != nil {
		t.Fatalf("finalize invoice other: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-E2E-2', ?, ?, ?, 'INV-E2E-002', 'Reconciled', '{}', '[]', '{}')`,
		stateOther.Shipment.ID, prevBOEID, sup.SupplierName,
	); err != nil {
		t.Fatalf("insert boe_calculations other: %v", err)
	}
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:     stateOther.Shipment.ID,
		ActionType:     "DIRECT_DELIVER",
		DateOfDelivery: "2026-11-16",
	}); err != nil {
		t.Fatalf("SaveStepDeliveryOrWarehouse DIRECT_DELIVER other: %v", err)
	}
	for _, code := range []string{"EXPENSES_ENTRY", "TALLY_SHIPMENT_VOUCHERS", "TALLY_EXPENSE_VOUCHERS"} {
		if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
			ShipmentID:   stateOther.Shipment.ID,
			ActivityCode: code,
			Status:       "OPTIONAL",
		}); err != nil {
			t.Fatalf("mark %s optional other: %v", code, err)
		}
	}

	readyOther, err := env.wiz.GetFreezeReadiness(stateOther.Shipment.ID)
	if err != nil {
		t.Fatalf("GetFreezeReadiness other: %v", err)
	}
	if !readyOther.CanFreezeWithoutWarning || readyOther.RequiresOverride {
		t.Fatalf("expected CanFreezeWithoutWarning=true, got %+v", readyOther)
	}
	cleanFrozen, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{
		ShipmentID:              stateOther.Shipment.ID,
		ConfirmIncompleteFreeze: false,
	})
	if err != nil {
		t.Fatalf("clean FreezeShipment failed: %v", err)
	}
	if !cleanFrozen.Shipment.IsFrozen || cleanFrozen.FreezeOverrideConfirmed {
		t.Fatalf("expected clean frozen shipment without override flag, got %+v", cleanFrozen)
	}
}

func TestFixRound1_ContainerSummaryDutyMismatchAndAuditPreservation(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	// 1. SaveStepBLAWB with empty Containers and empty ContainerNumber preserves existing shipment_containers summary
	sh1, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-FIX-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    3000,
		InvoiceCurrency: "USD",
		Incoterm:        "FOB",
	})
	if err != nil {
		t.Fatalf("create sh1: %v", err)
	}
	whState, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:    sh1.Shipment.ID,
		ActionType:    "MOVE_TO_WAREHOUSE",
		WarehouseName: "Port CFS",
		GateInDate:    "2026-11-05",
	})
	if err != nil {
		t.Fatalf("move to warehouse: %v", err)
	}
	expectedLot := "LOT-" + sh1.Shipment.ID + "-01"
	if whState.Shipment.ContainerNumber != expectedLot {
		t.Fatalf("expected initial ContainerNumber %q, got %q", expectedLot, whState.Shipment.ContainerNumber)
	}

	blUpdated, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID:  sh1.Shipment.ID,
		BLAWBNumber: "BL-FIX-001",
		BLAWBDate:   "2026-11-02",
		ETD:         "2026-11-02",
		ETA:         "2026-11-08",
	})
	if err != nil {
		t.Fatalf("SaveStepBLAWB containerless update failed: %v", err)
	}
	if blUpdated.Shipment.ContainerNumber != expectedLot {
		t.Fatalf("expected ContainerNumber %q preserved on containerless BL update, got %q", expectedLot, blUpdated.Shipment.ContainerNumber)
	}
	if len(blUpdated.Containers) != 1 || blUpdated.Containers[0].ContainerNumber != expectedLot {
		t.Fatalf("expected existing container row preserved, got %+v", blUpdated.Containers)
	}

	// 2. SaveStepDutyPayment rejects mismatched req.BOEID and leaves the other BOE untouched
	boe1State, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: sh1.Shipment.ID,
		BENumber:   "BE-FIX-101",
		BEDate:     "2026-11-06",
		CHAName:    "Apex CHA",
	})
	if err != nil {
		t.Fatalf("SaveStepBOEFirstCopy failed: %v", err)
	}
	unlinkedBOE, err := env.boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-FIX-UNLINKED",
		BEDate:   "2026-11-07",
		Location: "INMAA4",
	})
	if err != nil {
		t.Fatalf("create unlinked BOE: %v", err)
	}

	if _, err := env.wiz.SaveStepDutyPayment(models.SaveWizardDutyPaymentRequest{
		ShipmentID:    sh1.Shipment.ID,
		BOEID:         unlinkedBOE.ID,
		PaymentDate:   "2026-11-08",
		DutyPaid:      99999,
		ChallanNumber: "CH-WRONG",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "unlinkboe") {
		t.Fatalf("expected mismatched BOEID error instructing UnlinkBOE, got %v", err)
	}
	reloadedUnlinked, err := env.boeSvc.GetByID(unlinkedBOE.ID)
	if err != nil {
		t.Fatalf("reload unlinked BOE: %v", err)
	}
	if reloadedUnlinked.DutyPaid != 0 || reloadedUnlinked.ChallanNumber != "" || reloadedUnlinked.PaymentDate != "" {
		t.Fatalf("expected unlinked BOE untouched after rejected duty payment, got %+v", reloadedUnlinked)
	}
	afterRejectState, err := env.wiz.GetWizardState(sh1.Shipment.ID)
	if err != nil {
		t.Fatalf("GetWizardState after mismatch reject: %v", err)
	}
	if afterRejectState.Shipment.BOEID != boe1State.Shipment.BOEID {
		t.Fatalf("expected shipment BOEID unchanged (%s), got %s", boe1State.Shipment.BOEID, afterRejectState.Shipment.BOEID)
	}

	// 3. upsertBOEForShipmentTx audit_logs.after_json preserves chaName during FINAL_COPY and customsOocDate during FIRST_COPY
	if _, err := env.wiz.SaveStepBOEFinalCopy(models.SaveWizardBOEFinalCopyRequest{
		ShipmentID:    sh1.Shipment.ID,
		FinalCopyDate: "2026-11-10",
		OOCDate:       "2026-11-11",
	}); err != nil {
		t.Fatalf("SaveStepBOEFinalCopy failed: %v", err)
	}

	var finalAfterJSON string
	if err := env.db.QueryRow(`
		SELECT after_json FROM audit_logs
		WHERE table_name = 'shipments' AND row_id = ?
		ORDER BY id DESC LIMIT 1`, sh1.Shipment.ID,
	).Scan(&finalAfterJSON); err != nil {
		t.Fatalf("query shipments audit after SaveStepBOEFinalCopy: %v", err)
	}
	var finalAfter map[string]any
	if err := json.Unmarshal([]byte(finalAfterJSON), &finalAfter); err != nil {
		t.Fatalf("unmarshal finalAfterJSON: %v", err)
	}
	if finalAfter["chaName"] != "Apex CHA" || finalAfter["customsOocDate"] != "2026-11-11" {
		t.Fatalf("expected FINAL_COPY audit after_json to preserve chaName='Apex CHA' and set customsOocDate='2026-11-11', got %s", finalAfterJSON)
	}

	if _, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: sh1.Shipment.ID,
		BENumber:   "BE-FIX-101",
		BEDate:     "2026-11-06",
		Location:   "INNSA1",
	}); err != nil {
		t.Fatalf("SaveStepBOEFirstCopy update location failed: %v", err)
	}

	var firstAfterJSON string
	if err := env.db.QueryRow(`
		SELECT after_json FROM audit_logs
		WHERE table_name = 'shipments' AND row_id = ?
		ORDER BY id DESC LIMIT 1`, sh1.Shipment.ID,
	).Scan(&firstAfterJSON); err != nil {
		t.Fatalf("query shipments audit after SaveStepBOEFirstCopy: %v", err)
	}
	var firstAfter map[string]any
	if err := json.Unmarshal([]byte(firstAfterJSON), &firstAfter); err != nil {
		t.Fatalf("unmarshal firstAfterJSON: %v", err)
	}
	if firstAfter["chaName"] != "Apex CHA" || firstAfter["customsOocDate"] != "2026-11-11" {
		t.Fatalf("expected FIRST_COPY audit after_json to preserve chaName='Apex CHA' and customsOocDate='2026-11-11', got %s", firstAfterJSON)
	}
}

func TestFinalReviewFixes_ClearPinsOnPartialSaveAndValidation(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	sh, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-PIN-CLR-01",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    2000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
	})
	if err != nil {
		t.Fatalf("SaveStepInvoiceHeader: %v", err)
	}

	// 1. Pin BL_AWB_DETAILS as BLOCKED, then save partial BL/AWB -> should unpin & flip to IN_PROGRESS
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:    sh.Shipment.ID,
		ActivityCode:  models.WizardActivityBLAWBDetails,
		Status:        models.WizardStatusBlocked,
		BlockerReason: "Waiting on forwarder HBL draft",
	}); err != nil {
		t.Fatalf("pin BL_AWB_DETAILS BLOCKED: %v", err)
	}
	afterPartialBL, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID:    sh.Shipment.ID,
		ForwarderName: "DHL Global Forwarding",
	})
	if err != nil {
		t.Fatalf("partial SaveStepBLAWB: %v", err)
	}
	blAct := findActivity(t, afterPartialBL, models.WizardActivityBLAWBDetails)
	if blAct.Status != models.WizardStatusInProgress || blAct.IsStatusPinned || blAct.BlockerReason != "" {
		t.Fatalf("expected BL_AWB_DETAILS to unpin and flip to IN_PROGRESS on partial save, got %+v", blAct)
	}

	// 2. Link BOE First Copy, pin CUSTOMS_DUTY_PAYMENT & BOE_FINAL_COPY as BLOCKED, then save partial updates
	if _, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: sh.Shipment.ID,
		BENumber:   "BE-PIN-101",
		BEDate:     "2026-11-05",
	}); err != nil {
		t.Fatalf("SaveStepBOEFirstCopy: %v", err)
	}
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:    sh.Shipment.ID,
		ActivityCode:  models.WizardActivityCustomsDutyPayment,
		Status:        models.WizardStatusBlocked,
		BlockerReason: "Waiting on ICEGATE challan approval",
	}); err != nil {
		t.Fatalf("pin CUSTOMS_DUTY_PAYMENT BLOCKED: %v", err)
	}
	afterPartialDuty, err := env.wiz.SaveStepDutyPayment(models.SaveWizardDutyPaymentRequest{
		ShipmentID:    sh.Shipment.ID,
		ChallanNumber: "CH-PARTIAL-01",
	})
	if err != nil {
		t.Fatalf("partial SaveStepDutyPayment: %v", err)
	}
	dutyAct := findActivity(t, afterPartialDuty, models.WizardActivityCustomsDutyPayment)
	if dutyAct.Status != models.WizardStatusPending || dutyAct.IsStatusPinned || dutyAct.BlockerReason != "" {
		t.Fatalf("expected CUSTOMS_DUTY_PAYMENT pin cleared on partial duty save, got %+v", dutyAct)
	}

	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:    sh.Shipment.ID,
		ActivityCode:  models.WizardActivityBOEFinalCopy,
		Status:        models.WizardStatusBlocked,
		BlockerReason: "Waiting on OOC clearance",
	}); err != nil {
		t.Fatalf("pin BOE_FINAL_COPY BLOCKED: %v", err)
	}
	afterFinalBOE, err := env.wiz.SaveStepBOEFinalCopy(models.SaveWizardBOEFinalCopyRequest{
		ShipmentID:    sh.Shipment.ID,
		FinalCopyDate: "2026-11-08",
		OOCDate:       "2026-11-08",
	})
	if err != nil {
		t.Fatalf("SaveStepBOEFinalCopy: %v", err)
	}
	finalAct := findActivity(t, afterFinalBOE, models.WizardActivityBOEFinalCopy)
	if finalAct.Status != models.WizardStatusInProgress || finalAct.IsStatusPinned || finalAct.BlockerReason != "" {
		t.Fatalf("expected BOE_FINAL_COPY to unpin and flip to IN_PROGRESS before calc, got %+v", finalAct)
	}

	// 3. Partial BE Number update in SaveStepBOEFinalCopy gets friendly duplicate error
	if _, err := env.boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-CLASH-999",
		BEDate:   "2026-11-05",
		Location: "INMAA4",
	}); err != nil {
		t.Fatalf("create other BOE: %v", err)
	}
	if _, err := env.wiz.SaveStepBOEFinalCopy(models.SaveWizardBOEFinalCopyRequest{
		ShipmentID: sh.Shipment.ID,
		BENumber:   "BE-CLASH-999",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "already exists") {
		t.Fatalf("expected friendly duplicate BOE error when updating only beNumber, got %v", err)
	}

	// 4. Container validation in SaveStepBLAWB rejects negative freeDaysAllowed / storageRatePerDay and bad dates
	if _, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID: sh.Shipment.ID,
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "CONT-NEG-DAYS", FreeDaysAllowed: -1},
		},
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "freedaysallowed") {
		t.Fatalf("expected negative freeDaysAllowed error, got %v", err)
	}
	if _, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID: sh.Shipment.ID,
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "CONT-NEG-RATE", StorageRatePerDay: -50},
		},
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "storagerateperday") {
		t.Fatalf("expected negative storageRatePerDay error, got %v", err)
	}
	if _, err := env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID: sh.Shipment.ID,
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "CONT-BAD-DATE", GateInDate: "not-a-date"},
		},
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "gateindate") {
		t.Fatalf("expected invalid gateInDate error, got %v", err)
	}
}

func TestFreezeReadiness_MissingRequiredExpensesAndDDPExemption(t *testing.T) {
	env := setupWizardEnv(t)
	env.wiz.SetChecklistProvider(env.expSvc)
	sup, item := createBaseSupplierAndItem(t, env)

	etWarehouse, err := env.expSvc.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Warehouse Charges-LCL",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create expense type: %v", err)
	}
	if _, err := env.expSvc.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory: "LCL",
		Incoterm:      "EXW",
		ExpenseTypeID: etWarehouse.ID,
		IsRequired:    true,
		SortOrder:     10,
		IsActive:      true,
	}); err != nil {
		t.Fatalf("create condition rule: %v", err)
	}

	// Helper to create a shipment with all operational activities complete except expenses.
	createCompleteShipment := func(invNo, incoterm, mode, shipType, boeNum string) models.Shipment {
		t.Helper()
		boeRec, bErr := env.boeSvc.Create(models.BOEDetailInput{
			BENumber:      boeNum,
			BEDate:        "2026-11-12",
			Location:      "INMAA4",
			BOEStage:      "FINAL_COPY",
			DutyPaid:      25000,
			ChallanNumber: "CH-" + boeNum,
			PaymentDate:   "2026-11-12",
		})
		if bErr != nil {
			t.Fatalf("create BOE %s: %v", boeNum, bErr)
		}
		sh, sErr := env.shipRepo.Create(models.ShipmentInput{
			SupplierID:      sup.ID,
			InvoiceNumber:   invNo,
			InvoiceDate:     "2026-11-12",
			GoodsCategory:   "Spares",
			InvoiceValue:    500,
			InvoiceCurrency: "USD",
			Incoterm:        incoterm,
			ShipmentMode:    mode,
			ShipmentType:    shipType,
			BLAWBNumber:     "BL-" + invNo,
			BLAWBDate:       "2026-11-12",
			BOEID:           boeRec.ID,
			Status:          "delivered",
			DateOfDelivery:  "2026-11-14",
		})
		if sErr != nil {
			t.Fatalf("create shipment %s: %v", invNo, sErr)
		}
		if _, iErr := env.invWizSvc.SaveInvoice(models.SaveInvoiceRequest{
			ShipmentID:           sh.ID,
			Finalize:             true,
			LineTotalDecimals:    2,
			InvoiceTotalDecimals: 2,
			Lines:                []models.InvoiceLineInput{{ItemID: item.ID, Quantity: 10, UnitPrice: 50.0}},
		}); iErr != nil {
			t.Fatalf("finalize invoice %s: %v", invNo, iErr)
		}
		if _, cErr := env.db.Exec(`
			INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
			VALUES (?, ?, ?, ?, ?, 'Reconciled', '{}', '[]', '{}')`,
			"BOEC-"+invNo, sh.ID, boeRec.ID, sup.SupplierName, invNo,
		); cErr != nil {
			t.Fatalf("insert boe calc %s: %v", invNo, cErr)
		}
		if _, aErr := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
			ShipmentID:   sh.ID,
			ActivityCode: models.WizardActivityExpensesEntry,
			Status:       models.WizardStatusCompleted,
		}); aErr != nil {
			t.Fatalf("pin EXPENSES_ENTRY COMPLETED for %s: %v", invNo, aErr)
		}
		return sh
	}

	// 1. LCL + EXW shipment with EXPENSES_ENTRY pinned to COMPLETED, but missing Warehouse Charges-LCL
	shLCL := createCompleteShipment("INV-COND-LCL", "EXW", "Sea", "LCL", "BE-COND-1")

	stateLCL, err := env.wiz.GetWizardState(shLCL.ID)
	if err != nil {
		t.Fatalf("GetWizardState LCL: %v", err)
	}
	if expAct := findActivity(t, stateLCL, models.WizardActivityExpensesEntry); expAct.Status != models.WizardStatusCompleted {
		t.Fatalf("EXPENSES_ENTRY status must remain COMPLETED (not mutated), got %s", expAct.Status)
	}
	if stateLCL.ExpenseChecklist == nil || len(stateLCL.ExpenseChecklist.MissingRequiredNames) != 1 {
		t.Fatalf("expected ExpenseChecklist populated with 1 missing required item, got %+v", stateLCL.ExpenseChecklist)
	}

	readiness, err := env.wiz.GetFreezeReadiness(shLCL.ID)
	if err != nil {
		t.Fatalf("GetFreezeReadiness LCL: %v", err)
	}
	if !readiness.RequiresOverride || readiness.CanFreezeWithoutWarning {
		t.Fatalf("expected RequiresOverride=true and CanFreezeWithoutWarning=false, got %+v", readiness)
	}
	if len(readiness.MissingRequiredExpenses) != 1 || readiness.MissingRequiredExpenses[0] != "Warehouse Charges-LCL" {
		t.Fatalf("expected MissingRequiredExpenses=[Warehouse Charges-LCL], got %+v", readiness.MissingRequiredExpenses)
	}

	// ListWizardShipments should reflect IN_PROGRESS (not READY_TO_FREEZE) due to missing expense
	queue, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Search: "INV-COND-LCL"})
	if err != nil || len(queue) != 1 {
		t.Fatalf("ListWizardShipments LCL: len=%d err=%v", len(queue), err)
	}
	if queue[0].OverallStatus != models.WizardOverallInProgress {
		t.Fatalf("expected OverallStatus=IN_PROGRESS when required expense missing, got %s", queue[0].OverallStatus)
	}

	// FreezeShipment without ConfirmIncompleteFreeze fails
	if _, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{
		ShipmentID:              shLCL.ID,
		ConfirmIncompleteFreeze: false,
	}); err == nil {
		t.Fatalf("expected FreezeShipment with ConfirmIncompleteFreeze=false to fail when required expense is missing")
	}

	// FreezeShipment with ConfirmIncompleteFreeze=true succeeds and appends "Warehouse Charges-LCL" to freeze_override_reason
	frozenLCL, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{
		ShipmentID:              shLCL.ID,
		ConfirmIncompleteFreeze: true,
		OverrideReason:          "Vendor delayed invoice",
	})
	if err != nil {
		t.Fatalf("FreezeShipment with confirmation failed: %v", err)
	}
	if !frozenLCL.Shipment.IsFrozen || !frozenLCL.FreezeOverrideConfirmed {
		t.Fatalf("expected frozen shipment with override confirmed, got %+v", frozenLCL)
	}
	if !strings.Contains(frozenLCL.FreezeOverrideReason, "Warehouse Charges-LCL") || !strings.Contains(frozenLCL.FreezeOverrideReason, "Vendor delayed invoice") {
		t.Fatalf("expected FreezeOverrideReason to contain both user reason and 'Warehouse Charges-LCL', got %q", frozenLCL.FreezeOverrideReason)
	}

	var dbOverrideReason string
	if err := env.db.QueryRow(`SELECT COALESCE(freeze_override_reason, '') FROM shipment_clearance_workflows WHERE shipment_id = ?`, shLCL.ID).Scan(&dbOverrideReason); err != nil {
		t.Fatalf("query freeze_override_reason: %v", err)
	}
	if !strings.Contains(dbOverrideReason, "Warehouse Charges-LCL") {
		t.Fatalf("expected persisted freeze_override_reason to contain 'Warehouse Charges-LCL', got %q", dbOverrideReason)
	}

	// 2. DDP shipment freezes without warning (RequiresOverride == false for expenses)
	shDDP := createCompleteShipment("INV-COND-DDP", "DDP", "Sea", "LCL", "BE-COND-2")
	for _, code := range []string{"TALLY_SHIPMENT_VOUCHERS", "TALLY_EXPENSE_VOUCHERS"} {
		if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
			ShipmentID:   shDDP.ID,
			ActivityCode: code,
			Status:       "OPTIONAL",
		}); err != nil {
			t.Fatalf("mark shDDP %s optional: %v", code, err)
		}
	}
	readyDDP, err := env.wiz.GetFreezeReadiness(shDDP.ID)
	if err != nil {
		t.Fatalf("GetFreezeReadiness DDP: %v", err)
	}
	if readyDDP.RequiresOverride || !readyDDP.CanFreezeWithoutWarning || len(readyDDP.MissingRequiredExpenses) != 0 || len(readyDDP.ExpenseCriteriaWarnings) != 0 {
		t.Fatalf("expected DDP shipment to have RequiresOverride=false and no expense warnings, got %+v", readyDDP)
	}
	frozenDDP, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{
		ShipmentID:              shDDP.ID,
		ConfirmIncompleteFreeze: false,
	})
	if err != nil {
		t.Fatalf("expected DDP shipment to freeze without confirmation, got %v", err)
	}
	if !frozenDDP.Shipment.IsFrozen || frozenDDP.FreezeOverrideConfirmed {
		t.Fatalf("expected clean freeze on DDP shipment, got %+v", frozenDDP)
	}
}

func TestDeliveryBOEGateUpdateAndReset(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	st, err := env.wiz.SaveStepInvoiceHeader(models.SaveWizardInvoiceHeaderRequest{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-WIZ-GATE-01",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Electronics",
		InvoiceValue:    4000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "in-transit",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}
	st, err = env.wiz.SaveStepBLAWB(models.SaveWizardBLAWBRequest{
		ShipmentID:  st.Shipment.ID,
		BLAWBNumber: "BL-GATE-01",
		BLAWBDate:   "2026-11-02",
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "CCEU8149478", ContainerSizeType: "40FT", RouteType: "DIRECT"},
		},
	})
	if err != nil {
		t.Fatalf("save bl/awb: %v", err)
	}
	if st.Shipment.IsBOEFinalized {
		t.Fatalf("expected IsBOEFinalized false before BOE Final Copy")
	}

	// DIRECT_DELIVER rejected before BOE finalization
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:     st.Shipment.ID,
		ActionType:     "DIRECT_DELIVER",
		DateOfDelivery: "2026-11-20",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "boe") {
		t.Fatalf("expected BOE finalization error on DIRECT_DELIVER, got %v", err)
	}

	// UPDATE_DELIVERY_DATE rejected before BOE finalization
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:     st.Shipment.ID,
		ActionType:     "UPDATE_DELIVERY_DATE",
		DateOfDelivery: "2026-11-22",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "boe") {
		t.Fatalf("expected BOE finalization error on UPDATE_DELIVERY_DATE, got %v", err)
	}

	// MOVE_TO_WAREHOUSE succeeds before BOE finalization
	whState, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:    st.Shipment.ID,
		ActionType:    "MOVE_TO_WAREHOUSE",
		WarehouseName: "Port Buffer CFS",
		GateInDate:    "2026-11-10",
	})
	if err != nil {
		t.Fatalf("expected MOVE_TO_WAREHOUSE to succeed before BOE finalization, got %v", err)
	}
	if whState.Shipment.Status != "in-warehouse" {
		t.Fatalf("expected in-warehouse, got %q", whState.Shipment.Status)
	}

	// DISPATCH_FROM_WAREHOUSE rejected before BOE finalization
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:     st.Shipment.ID,
		ActionType:     "DISPATCH_FROM_WAREHOUSE",
		GateOutDate:    "2026-11-12",
		DateOfDelivery: "2026-11-12",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "boe") {
		t.Fatalf("expected BOE finalization error on DISPATCH_FROM_WAREHOUSE, got %v", err)
	}

	// Simulate wrongly recorded delivery without BOE finalized
	if _, err := env.db.Exec(`
		UPDATE shipments SET status = 'delivered', date_of_delivery = '2026-12-21', factory_delivery_date = '2026-12-21'
		WHERE id = ?`, st.Shipment.ID); err != nil {
		t.Fatalf("seed delivered: %v", err)
	}
	if _, err := env.db.Exec(`
		UPDATE shipment_containers SET delivery_status = 'DELIVERED', date_of_delivery = '2026-12-21'
		WHERE shipment_id = ?`, st.Shipment.ID); err != nil {
		t.Fatalf("seed delivered container: %v", err)
	}

	// RESET_DELIVERY succeeds even when BOE is NOT finalized
	resetState, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID: st.Shipment.ID,
		ActionType: "RESET_DELIVERY",
	})
	if err != nil {
		t.Fatalf("RESET_DELIVERY failed: %v", err)
	}
	if resetState.Shipment.Status != "in-transit" || resetState.Shipment.DateOfDelivery != "" || resetState.Shipment.FactoryDeliveryDate != "" {
		t.Fatalf("expected reset shipment in-transit with cleared dates, got %+v", resetState.Shipment)
	}
	if len(resetState.Containers) != 1 || resetState.Containers[0].DeliveryStatus != "PENDING" || resetState.Containers[0].DateOfDelivery != "" {
		t.Fatalf("expected container reset to PENDING, got %+v", resetState.Containers)
	}
	if got := findActivity(t, resetState, "CARGO_ROUTING_AND_DELIVERY").Status; got != "PENDING" {
		t.Fatalf("expected CARGO_ROUTING_AND_DELIVERY == PENDING after reset, got %s", got)
	}

	// Link BOE First Copy and finalize via BOE Final Copy
	if _, err := env.wiz.SaveStepBOEFirstCopy(models.SaveWizardBOEFirstCopyRequest{
		ShipmentID: st.Shipment.ID,
		BENumber:   "BE-GATE-01",
		BEDate:     "2026-11-05",
	}); err != nil {
		t.Fatalf("save boe first copy: %v", err)
	}
	finalBoeState, err := env.wiz.SaveStepBOEFinalCopy(models.SaveWizardBOEFinalCopyRequest{
		ShipmentID:    st.Shipment.ID,
		FinalCopyDate: "2026-11-07",
		OOCDate:       "2026-11-07",
	})
	if err != nil {
		t.Fatalf("save boe final copy: %v", err)
	}
	if !finalBoeState.Shipment.IsBOEFinalized {
		t.Fatalf("expected IsBOEFinalized true after BOE Final Copy")
	}

	// Now DIRECT_DELIVER succeeds
	delivState, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:     st.Shipment.ID,
		ActionType:     "DIRECT_DELIVER",
		DateOfDelivery: "2026-11-15",
	})
	if err != nil {
		t.Fatalf("DIRECT_DELIVER after BOE final copy failed: %v", err)
	}
	if delivState.Shipment.Status != "delivered" || delivState.Shipment.DateOfDelivery != "2026-11-15" {
		t.Fatalf("expected delivered 2026-11-15, got %+v", delivState.Shipment)
	}

	// UPDATE_DELIVERY_DATE succeeds and updates both shipment and container dates
	updState, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:      st.Shipment.ID,
		ActionType:      "UPDATE_DELIVERY_DATE",
		DateOfDelivery:  "2026-11-18",
		EmptyReturnDate: "2026-11-21",
		Remarks:         "Corrected gate receipt date",
	})
	if err != nil {
		t.Fatalf("UPDATE_DELIVERY_DATE failed: %v", err)
	}
	if updState.Shipment.DateOfDelivery != "2026-11-18" || updState.Shipment.FactoryDeliveryDate != "2026-11-18" || updState.Shipment.EmptyReturnDate != "2026-11-21" {
		t.Fatalf("unexpected updated delivery dates on shipment: %+v", updState.Shipment)
	}
	if updState.Containers[0].DateOfDelivery != "2026-11-18" || updState.Containers[0].EmptyReturnDate != "2026-11-21" || updState.Containers[0].Remarks != "Corrected gate receipt date" {
		t.Fatalf("unexpected updated delivery dates on container: %+v", updState.Containers[0])
	}

	// Freeze guard rejects UPDATE_DELIVERY_DATE and RESET_DELIVERY
	if _, err := env.wiz.FreezeShipment(models.FreezeWizardRequest{
		ShipmentID:              st.Shipment.ID,
		ConfirmIncompleteFreeze: true,
	}); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID:     st.Shipment.ID,
		ActionType:     "UPDATE_DELIVERY_DATE",
		DateOfDelivery: "2026-11-19",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on UPDATE_DELIVERY_DATE, got %v", err)
	}
	if _, err := env.wiz.SaveStepDeliveryOrWarehouse(models.SaveWizardDeliveryRequest{
		ShipmentID: st.Shipment.ID,
		ActionType: "RESET_DELIVERY",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on RESET_DELIVERY, got %v", err)
	}
}

func TestTallyPrimeActivities_ReconciliationAndRetirement(t *testing.T) {
	env := setupWizardEnv(t)
	sup, _ := createBaseSupplierAndItem(t, env)

	sh, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-TALLY-01",
		InvoiceDate:     "2026-12-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1500.0,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "delivered",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	// Simulate legacy workflow with SUPPLIER_PAYMENT row to verify automatic retirement
	if _, err := env.db.Exec(`
		INSERT INTO shipment_clearance_workflows (id, shipment_id, current_step_key, overall_status)
		VALUES ('SCW-LEGACY', ?, 'received_invoice', 'IN_PROGRESS')`, sh.ID); err != nil {
		t.Fatalf("insert legacy workflow: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO shipment_clearance_activities (id, workflow_id, shipment_id, milestone_key, activity_code, status, is_status_pinned)
		VALUES ('SCA-LEGACY-PAY', 'SCW-LEGACY', ?, 'received_invoice', 'SUPPLIER_PAYMENT', 'PENDING', 0)`, sh.ID); err != nil {
		t.Fatalf("insert legacy SUPPLIER_PAYMENT activity: %v", err)
	}

	st, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState: %v", err)
	}
	var activeSupPay int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM shipment_clearance_activities WHERE shipment_id = ? AND activity_code = 'SUPPLIER_PAYMENT' AND deleted_at IS NULL`, sh.ID).Scan(&activeSupPay); err != nil || activeSupPay != 0 {
		t.Fatalf("expected SUPPLIER_PAYMENT to be soft-deleted, got count=%d err=%v", activeSupPay, err)
	}
	if findActivity(t, st, "TALLY_SHIPMENT_VOUCHERS").Status != "PENDING" {
		t.Fatalf("expected initial TALLY_SHIPMENT_VOUCHERS == PENDING")
	}
	if findActivity(t, st, "TALLY_EXPENSE_VOUCHERS").Status != "PENDING" {
		t.Fatalf("expected initial TALLY_EXPENSE_VOUCHERS == PENDING")
	}

	// 1. Shipment voucher XML_EXPORTED -> IN_PROGRESS
	if _, err := env.db.Exec(`
		INSERT INTO tally_voucher_logs (id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr, primary_ref_no, narration, remote_id, status, request_xml, pushed_by, pushed_at)
		VALUES ('TVL-1', ?, 'INVOICE', 'Purchase', '2026-12-02', 120000, 'INV-TALLY-01', 'test', 'REM-1', 'XML_EXPORTED', '<xml/>', 'admin', '2026-12-02 10:00:00')`, sh.ID); err != nil {
		t.Fatalf("insert xml log: %v", err)
	}
	st, err = env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState xml: %v", err)
	}
	if got := findActivity(t, st, "TALLY_SHIPMENT_VOUCHERS").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected TALLY_SHIPMENT_VOUCHERS == IN_PROGRESS after XML_EXPORTED, got %s", got)
	}

	// 2. Invoice PUSHED, BOE INCIDENT -> BLOCKED with auto blocker reason
	if _, err := env.db.Exec(`
		INSERT INTO tally_voucher_logs (id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr, primary_ref_no, narration, remote_id, status, tally_voucher_number, request_xml, pushed_by, pushed_at)
		VALUES
		('TVL-2', ?, 'INVOICE', 'Purchase', '2026-12-02', 120000, 'INV-TALLY-01', 'test', 'REM-2', 'PUSHED', '104', '<xml/>', 'admin', '2026-12-02 10:05:00'),
		('TVL-3', ?, 'BOE', 'Import Purchases', '2026-12-02', 25000, 'BE-100', 'test', 'REM-3', 'INCIDENT', '', '<xml/>', 'admin', '2026-12-02 10:06:00')`, sh.ID, sh.ID); err != nil {
		t.Fatalf("insert pushed+incident logs: %v", err)
	}
	st, err = env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState incident: %v", err)
	}
	vchAct := findActivity(t, st, "TALLY_SHIPMENT_VOUCHERS")
	if vchAct.Status != "BLOCKED" || !strings.Contains(vchAct.BlockerReason, "INCIDENT") {
		t.Fatalf("expected BLOCKED with INCIDENT reason, got %+v", vchAct)
	}

	// 3. Reset BOE incident and mark MANUAL_DONE -> COMPLETED
	if _, err := env.db.Exec(`UPDATE tally_voucher_logs SET status = 'RESET' WHERE id = 'TVL-3'`); err != nil {
		t.Fatalf("reset boe log: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO tally_voucher_logs (id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr, primary_ref_no, narration, remote_id, status, tally_voucher_number, request_xml, pushed_by, pushed_at)
		VALUES ('TVL-4', ?, 'BOE', 'Import Purchases', '2026-12-02', 25000, 'BE-100', 'test', 'REM-4', 'MANUAL_DONE', '208', '<xml/>', 'admin', '2026-12-02 10:10:00')`, sh.ID); err != nil {
		t.Fatalf("insert manual done boe log: %v", err)
	}
	st, err = env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState completed vouchers: %v", err)
	}
	if got := findActivity(t, st, "TALLY_SHIPMENT_VOUCHERS").Status; got != "COMPLETED" {
		t.Fatalf("expected TALLY_SHIPMENT_VOUCHERS == COMPLETED, got %s", got)
	}
	if st.Tally == nil || st.Tally.InvoiceVoucherNumber != "104" || st.Tally.BOEVoucherNumber != "208" {
		t.Fatalf("unexpected Tally voucher summary: %+v", st.Tally)
	}

	// 4. Expense vouchers: create direct expense + CHA-paid expense
	sp, err := env.expSvc.CreateServiceProvider(models.ServiceProviderInput{Name: "Port Logistics"})
	if err != nil {
		t.Fatalf("create sp: %v", err)
	}
	cha, err := env.expSvc.CreateServiceProvider(models.ServiceProviderInput{Name: "Apex CHA"})
	if err != nil {
		t.Fatalf("create cha: %v", err)
	}
	et, err := env.expSvc.CreateExpenseType(models.ExpenseTypeInput{Name: "Port Handling", IsActive: true})
	if err != nil {
		t.Fatalf("create et: %v", err)
	}
	exp1, err := env.expSvc.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID:        sh.ID,
		ServiceProviderID: sp.ID,
		InvoiceNo:         "EXP-T-01",
		InvoiceDate:       "2026-12-03",
		Currency:          "INR",
		Lines:             []models.ExpenseLineInput{{ExpenseTypeID: et.ID, AmountPaise: 100000}},
	})
	if err != nil {
		t.Fatalf("create exp1: %v", err)
	}
	// Push exp1 -> COMPLETED
	if _, err := env.db.Exec(`
		INSERT INTO tally_expense_logs (id, expense_invoice_id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr, primary_ref_no, vendor_ref_no, narration, remote_id, status, tally_voucher_number, request_xml, pushed_by, pushed_at)
		VALUES ('TEL-1', ?, ?, 'EXPENSE_BILL', 'Expenses Journal', '2026-12-03', 1000, 'EXP-T-01', 'EXP-T-01', 'test', 'EREM-1', 'PUSHED', 'E-01', '<xml/>', 'admin', '2026-12-03 10:00:00')`, exp1.ID, sh.ID); err != nil {
		t.Fatalf("insert exp1 log: %v", err)
	}
	st, err = env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState exp1 pushed: %v", err)
	}
	if got := findActivity(t, st, "TALLY_EXPENSE_VOUCHERS").Status; got != "COMPLETED" {
		t.Fatalf("expected TALLY_EXPENSE_VOUCHERS == COMPLETED for single pushed bill, got %s", got)
	}

	// Add CHA-paid expense -> drops back to IN_PROGRESS until both BILL & CHA_REIMB are done
	exp2, err := env.expSvc.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID:              sh.ID,
		ServiceProviderID:       sp.ID,
		InvoiceNo:               "EXP-T-02",
		InvoiceDate:             "2026-12-04",
		Currency:                "INR",
		IsPaidByClearingAgent:   true,
		ClearingAgentID:         cha.ID,
		CHAReimburseInvoiceNo:   "CHA-R-02",
		CHAReimburseInvoiceDate: "2026-12-04",
		Lines:                   []models.ExpenseLineInput{{ExpenseTypeID: et.ID, AmountPaise: 200000}},
	})
	if err != nil {
		t.Fatalf("create exp2: %v", err)
	}
	st, err = env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState exp2 added: %v", err)
	}
	if got := findActivity(t, st, "TALLY_EXPENSE_VOUCHERS").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected TALLY_EXPENSE_VOUCHERS == IN_PROGRESS when exp2 unpushed, got %s", got)
	}

	// Push exp2 bill + CHA reimb MANUAL_DONE -> COMPLETED
	if _, err := env.db.Exec(`
		INSERT INTO tally_expense_logs (id, expense_invoice_id, shipment_id, clearing_agent_id, entry_kind, voucher_type, voucher_date, total_amount_inr, primary_ref_no, vendor_ref_no, cha_ref_no, narration, remote_id, status, tally_voucher_number, request_xml, pushed_by, pushed_at)
		VALUES
		('TEL-2', ?, ?, ?, 'EXPENSE_BILL', 'Expenses Journal', '2026-12-04', 2000, 'EXP-T-02', 'EXP-T-02', 'CHA-R-02', 'test', 'EREM-2', 'PUSHED', 'E-02', '<xml/>', 'admin', '2026-12-04 10:00:00'),
		('TEL-3', ?, ?, ?, 'EXPENSE_CHA_REIMB', 'Expenses Journal', '2026-12-04', 2000, 'CHA-R-02', 'EXP-T-02', 'CHA-R-02', 'test', 'EREM-3', 'MANUAL_DONE', 'E-03', '<xml/>', 'admin', '2026-12-04 10:05:00')`,
		exp2.ID, sh.ID, cha.ID, exp2.ID, sh.ID, cha.ID); err != nil {
		t.Fatalf("insert exp2 logs: %v", err)
	}
	st, err = env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState exp2 completed: %v", err)
	}
	if got := findActivity(t, st, "TALLY_EXPENSE_VOUCHERS").Status; got != "COMPLETED" {
		t.Fatalf("expected TALLY_EXPENSE_VOUCHERS == COMPLETED, got %s", got)
	}
	if st.Tally == nil || st.Tally.TotalExpenseVouchers != 3 || st.Tally.CompletedExpenseVouchers != 3 {
		t.Fatalf("expected 3/3 completed expense vouchers, got %+v", st.Tally)
	}

	// Verify ListWizardShipments reflects 8 milestones
	summaries, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Search: sh.ID})
	if err != nil || len(summaries) != 1 {
		t.Fatalf("ListWizardShipments: len=%d err=%v", len(summaries), err)
	}
	if summaries[0].TotalMilestones != 8 {
		t.Fatalf("expected TotalMilestones == 8, got %d", summaries[0].TotalMilestones)
	}
}
