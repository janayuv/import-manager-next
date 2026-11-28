package shipment_wizard_test

import (
	"context"
	"database/sql"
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
	"github.com/janayuv/import-manager-next/backend/services/payment_po"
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
	boeSvc     *boe.Service
	expSvc     *expenses.Service
	paymentSvc *payment_po.Service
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
		boeSvc:     boe.NewService(db, secSvc, auditSvc, attDir),
		expSvc:     expenses.NewService(db, secSvc, auditSvc, attDir),
		paymentSvc: payment_po.NewService(db, secSvc, auditSvc),
	}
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
	invDetail, err := env.invWizSvc.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           sh.ID,
		Finalize:             true,
		LineTotalDecimals:    2,
		InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{
			{ItemID: item.ID, Quantity: 20, UnitPrice: 50.0, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18},
		},
	})
	if err != nil {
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

	// Call GetWizardState -> lazily provisions workflow + 12 activities and reconciles live
	state, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState failed: %v", err)
	}
	if !strings.HasPrefix(state.WorkflowID, "SCW-") {
		t.Fatalf("expected SCW-* WorkflowID, got %q", state.WorkflowID)
	}
	if len(state.Activities) != 12 {
		t.Fatalf("expected 12 canonical activities, got %d", len(state.Activities))
	}

	var actCount int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM shipment_clearance_activities WHERE workflow_id = ? AND deleted_at IS NULL`, state.WorkflowID).Scan(&actCount); err != nil || actCount != 12 {
		t.Fatalf("expected 12 persisted activity rows, got %d (err=%v)", actCount, err)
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

	supPay := findActivity(t, state, "SUPPLIER_PAYMENT")
	if !supPay.IsInformational {
		t.Fatalf("expected SUPPLIER_PAYMENT to have IsInformational=true")
	}
	if supPay.Status != "PENDING" {
		t.Fatalf("expected unpaid SUPPLIER_PAYMENT == PENDING, got %s", supPay.Status)
	}
	for _, p := range state.FreezeReadiness.PendingItems {
		if p.ActivityCode == "SUPPLIER_PAYMENT" {
			t.Fatalf("SUPPLIER_PAYMENT must be excluded from FreezeReadiness.PendingItems")
		}
	}
	for _, b := range state.FreezeReadiness.BlockedItems {
		if b.ActivityCode == "SUPPLIER_PAYMENT" {
			t.Fatalf("SUPPLIER_PAYMENT must be excluded from FreezeReadiness.BlockedItems")
		}
	}

	// DRAFT payment allocation must NOT flip SUPPLIER_PAYMENT out of PENDING
	if _, err := env.db.Exec(`
		INSERT INTO payments (id, voucher_number, payment_date, supplier_id, payment_type, payment_mode, currency, exchange_rate, total_amount, status)
		VALUES ('PAY-DRAFT-01', 'PAY-DRAFT-V01', '2026-11-16', ?, 'SINGLE_INVOICE', 'TT', 'USD', 84.0, 500.0, 'DRAFT')`,
		sup.ID,
	); err != nil {
		t.Fatalf("insert draft payment: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO payment_allocations (id, payment_id, invoice_id, shipment_id, gross_amount, advance_adjusted, deductions, net_paid_amount)
		VALUES ('PA-DRAFT-01', 'PAY-DRAFT-01', ?, ?, 500.0, 0, 0, 500.0)`,
		invDetail.Invoice.ID, sh.ID,
	); err != nil {
		t.Fatalf("insert draft payment allocation: %v", err)
	}
	stateDraftPay, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after draft payment: %v", err)
	}
	if got := findActivity(t, stateDraftPay, "SUPPLIER_PAYMENT").Status; got != "PENDING" {
		t.Fatalf("expected SUPPLIER_PAYMENT == PENDING when only DRAFT payment exists, got %s", got)
	}

	// Partial supplier payment -> IN_PROGRESS
	pay1, err := env.paymentSvc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-11-17",
		SupplierID:      sup.ID,
		PaymentType:     "SINGLE_INVOICE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    84.0,
		TotalAmount:     400.0,
		ReferenceNumber: "UTR-PART-01",
		Allocations: []models.PaymentAllocationInput{
			{InvoiceID: invDetail.Invoice.ID, ShipmentID: sh.ID, GrossAmount: 400.0},
		},
	})
	if err != nil {
		t.Fatalf("create partial payment: %v", err)
	}
	// Disambiguate second-resolution voucher_number before creating second payment in the same second
	if _, err := env.db.Exec(`UPDATE payments SET voucher_number = 'PAY-PART-001' WHERE id = ?`, pay1.ID); err != nil {
		t.Fatalf("disambiguate pay1 voucher_number: %v", err)
	}
	statePart, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after partial payment: %v", err)
	}
	if got := findActivity(t, statePart, "SUPPLIER_PAYMENT").Status; got != "IN_PROGRESS" {
		t.Fatalf("expected partial SUPPLIER_PAYMENT == IN_PROGRESS, got %s", got)
	}

	// Remaining supplier payment -> COMPLETED
	_, err = env.paymentSvc.CreatePayment(models.PaymentInput{
		PaymentDate:     "2026-11-18",
		SupplierID:      sup.ID,
		PaymentType:     "SINGLE_INVOICE",
		PaymentMode:     "TT",
		Currency:        "USD",
		ExchangeRate:    84.0,
		TotalAmount:     600.0,
		ReferenceNumber: "UTR-FINAL-02",
		Allocations: []models.PaymentAllocationInput{
			{InvoiceID: invDetail.Invoice.ID, GrossAmount: 600.0},
		},
	})
	if err != nil {
		t.Fatalf("create final payment: %v", err)
	}
	statePaid, err := env.wiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after full payment: %v", err)
	}
	if got := findActivity(t, statePaid, "SUPPLIER_PAYMENT").Status; got != "COMPLETED" {
		t.Fatalf("expected fully paid SUPPLIER_PAYMENT == COMPLETED, got %s", got)
	}
	if statePaid.SupplierPaymentPaid != 1000.0 || statePaid.SupplierPaymentPending != 0.0 {
		t.Fatalf("unexpected supplier payment summary: count=%d paid=%.2f pending=%.2f", len(statePaid.Payments), statePaid.SupplierPaymentPaid, statePaid.SupplierPaymentPending)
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
		ActivityCode: "FREIGHT_LINER_CHARGES",
		Status:       "OPTIONAL",
		Notes:        "Shipper prepaid ocean freight",
	}); err != nil {
		t.Fatalf("pin FREIGHT_LINER_CHARGES OPTIONAL: %v", err)
	}

	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:    sh.ID,
		ActivityCode:  "DELIVERY_ORDER",
		Status:        "BLOCKED",
		BlockerReason: "Awaiting liner debit note",
	}); err != nil {
		t.Fatalf("pin DELIVERY_ORDER BLOCKED: %v", err)
	}

	// Simulate app restart by instantiating a brand new Service on the same DB
	restartedWiz := shipment_wizard.NewService(env.db, env.sec, env.audit, env.attDir)
	stateAfterRestart, err := restartedWiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after restart: %v", err)
	}

	fl := findActivity(t, stateAfterRestart, "FREIGHT_LINER_CHARGES")
	if fl.Status != "OPTIONAL" || !fl.IsStatusPinned || fl.Notes != "Shipper prepaid ocean freight" {
		t.Fatalf("expected pinned OPTIONAL FREIGHT_LINER_CHARGES to survive restart, got %+v", fl)
	}

	doAct := findActivity(t, stateAfterRestart, "DELIVERY_ORDER")
	if doAct.Status != "BLOCKED" || !doAct.IsStatusPinned || doAct.BlockerReason != "Awaiting liner debit note" {
		t.Fatalf("expected pinned BLOCKED DELIVERY_ORDER to survive restart, got %+v", doAct)
	}
	if stateAfterRestart.FreezeReadiness.BlockedCount != 1 || len(stateAfterRestart.FreezeReadiness.BlockedItems) != 1 || stateAfterRestart.FreezeReadiness.BlockedItems[0].ActivityCode != "DELIVERY_ORDER" {
		t.Fatalf("expected DELIVERY_ORDER in FreezeReadiness.BlockedItems, got %+v", stateAfterRestart.FreezeReadiness)
	}

	// Externally mark DO released on shipments table -> canonical COMPLETED must override BLOCKED pin
	if _, err := env.db.Exec(`
		UPDATE shipments
		SET do_status = 'RELEASED', do_number = 'DO-123', do_release_date = '2026-11-18'
		WHERE id = ?`, sh.ID); err != nil {
		t.Fatalf("external DO update: %v", err)
	}

	reconciled, err := restartedWiz.GetWizardState(sh.ID)
	if err != nil {
		t.Fatalf("GetWizardState after DO release: %v", err)
	}
	doDone := findActivity(t, reconciled, "DELIVERY_ORDER")
	if doDone.Status != "COMPLETED" {
		t.Fatalf("expected DELIVERY_ORDER to reconcile to COMPLETED after external DO release, got %+v", doDone)
	}
	// FREIGHT_LINER_CHARGES should still retain its OPTIONAL pin
	if got := findActivity(t, reconciled, "FREIGHT_LINER_CHARGES").Status; got != "OPTIONAL" {
		t.Fatalf("expected FREIGHT_LINER_CHARGES to remain OPTIONAL, got %s", got)
	}

	// Unpinning FREIGHT_LINER_CHARGES reverts to live derived PENDING
	unpinned, err := restartedWiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "FREIGHT_LINER_CHARGES",
		Unpin:        true,
	})
	if err != nil {
		t.Fatalf("unpin FREIGHT_LINER_CHARGES: %v", err)
	}
	if got := findActivity(t, unpinned, "FREIGHT_LINER_CHARGES"); got.Status != "PENDING" || got.IsStatusPinned {
		t.Fatalf("expected unpinned FREIGHT_LINER_CHARGES == PENDING (unpinned), got %+v", got)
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

	// 2. DO Hold shipment
	shDO, err := env.shipRepo.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-Q-DO",
		InvoiceDate:     "2026-11-11",
		GoodsCategory:   "Spares",
		InvoiceValue:    700,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		DOStatus:        "HOLD_CHARGES",
		Status:          "in-transit",
	})
	if err != nil {
		t.Fatalf("create shDO: %v", err)
	}

	// 3. Ready to freeze shipment (all 10 operational steps completed, supplier payment still unpaid!)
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
		SupplierID:               sup.ID,
		InvoiceNumber:            "INV-Q-RDY",
		InvoiceDate:              "2026-11-12",
		GoodsCategory:            "Spares",
		InvoiceValue:             500,
		InvoiceCurrency:          "USD",
		Incoterm:                 "CIF",
		BLAWBNumber:              "BL-Q-RDY",
		BLAWBDate:                "2026-11-12",
		BOEID:                    boeReady.ID,
		DOStatus:                 "RELEASED",
		DONumber:                 "DO-Q-RDY",
		FreightLinerChargeStatus: "PAID",
		Status:                   "delivered",
		DateOfDelivery:           "2026-11-14",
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
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   shReady.ID,
		ActivityCode: "EXPENSES_ENTRY",
		Status:       "OPTIONAL",
	}); err != nil {
		t.Fatalf("mark shReady expenses optional: %v", err)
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
	if err != nil || len(all) != 4 {
		t.Fatalf("expected 4 shipments in queue, got %d (err=%v)", len(all), err)
	}

	whList, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Status: "in_warehouse"})
	if err != nil || len(whList) != 1 || whList[0].ShipmentID != shWH.ID || !whList[0].InWarehouse {
		t.Fatalf("expected 1 in_warehouse shipment (%s), got %+v (err=%v)", shWH.ID, whList, err)
	}

	doList, err := env.wiz.ListWizardShipments(models.ShipmentWizardListFilter{Status: "do_hold"})
	if err != nil || len(doList) != 1 || doList[0].ShipmentID != shDO.ID {
		t.Fatalf("expected 1 do_hold shipment (%s), got %+v (err=%v)", shDO.ID, doList, err)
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
		ActivityCode: "DELIVERY_ORDER",
		Status:       "BLOCKED",
	}); err == nil {
		t.Fatalf("expected error when BLOCKED without blockerReason")
	}
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "SHIPMENT_FREEZE",
		Status:       "COMPLETED",
	}); err == nil {
		t.Fatalf("expected error when marking SHIPMENT_FREEZE COMPLETED via SetActivityStatus")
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
	if err := env.wiz.SetActiveStep(sh.ID, "bl_awb"); err == nil {
		t.Fatalf("expected viewer SetActiveStep to fail PermDataWrite")
	}
	if _, err := env.wiz.SetActivityStatus(models.SetWizardActivityStatusRequest{
		ShipmentID:   sh.ID,
		ActivityCode: "DELIVERY_ORDER",
		Status:       "OPTIONAL",
	}); err == nil {
		t.Fatalf("expected viewer SetActivityStatus to fail PermDataWrite")
	}
}
