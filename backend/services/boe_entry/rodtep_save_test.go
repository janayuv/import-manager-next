package boe_entry_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
	"github.com/janayuv/import-manager-next/backend/services/invoice_wizard"
	"github.com/janayuv/import-manager-next/backend/services/item_master"
	"github.com/janayuv/import-manager-next/backend/services/rodtep"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
)

func TestSaveCalculationSyncsRoDTEPScripEntries(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "boe_rodtep.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = mgr.Close() }()
	db := mgr.DB()
	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	sup, _ := supplier.NewService(db, secSvc, auditSvc).Create(models.SupplierInput{SupplierName: "ICK", Country: "Korea", IsActive: true})
	it, _ := item_master.NewService(db, secSvc, auditSvc, tmp).Create(models.ItemInput{
		PartNumber: "53130471", ItemDescription: "Acoustic Assy", Unit: "PCS", Currency: "USD",
		UnitPrice: 100, HSNCode: "87089900", SupplierID: sup.ID, IsActive: true, BCD: "10", SWS: "10", IGST: "18",
	})
	boeSvc := boe.NewService(db, secSvc, auditSvc, tmp)
	be, err := boeSvc.Create(models.BOEDetailInput{BENumber: "7012345", BEDate: "2026-12-02", Location: "INMAA4", BOEStage: "FIRST_COPY"})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}
	sh, err := shipment.NewService(db, secSvc, auditSvc).Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "KWC-261120-001", InvoiceDate: "2026-11-20",
		GoodsCategory: "Auto Parts", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "CIF", BOEID: be.ID,
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}
	if _, err := invoice_wizard.NewService(db, secSvc, auditSvc).SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 10, UnitPrice: 100, DutyPercent: 10, SWSPercent: 10, IGSTPercent: 18}},
	}); err != nil {
		t.Fatalf("invoice: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO rodtep_scrips (id, scrip_number, scrip_port_code, issue_date, expiry_date,
			original_value_paise, opening_balance_paise, confirmed_balance_paise, status)
		VALUES ('S1', '2504034151', 'INMAA4', '2025-11-12', '2027-11-11', 500000, 500000, 500000, 'ACTIVE')`); err != nil {
		t.Fatalf("insert scrip: %v", err)
	}

	entrySvc := boe_entry.NewService(db, secSvc, auditSvc)
	rodtepSvc := rodtep.NewService(db, secSvc, auditSvc)
	ctx, err := entrySvc.LoadShipmentContext(sh.ID)
	if err != nil {
		t.Fatalf("load ctx: %v", err)
	}
	params := ctx.Params
	params.BOEID = be.ID
	params.RoDTEPEntries = []models.BOERoDTEPDebitEntry{
		{ID: "R1", ScripID: "S1", ScripNumber: "2504034151", ItemID: it.ID, PartNumber: "53130471", DebitAmountINR: 1000.25},
	}

	preview, err := entrySvc.PreviewCalculation(params)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.HasBlockingRoDTEPOverrun || len(preview.RoDTEPScripChecks) != 1 || preview.RoDTEPScripChecks[0].AvailableINR != 5000 {
		t.Fatalf("unexpected preview checks: %+v %v", preview.RoDTEPScripChecks, preview.RoDTEPValidationErrors)
	}
	if preview.Items[0].CalculationMethod != "Rodtep" || preview.Items[0].RoDTEPUtilized != 1000.25 {
		t.Fatalf("line should be RoDTEP-debited: %+v", preview.Items[0])
	}

	saved, err := entrySvc.SaveCalculation(params)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	var pending int64
	_ = db.QueryRow(`SELECT pending_allocated_paise FROM rodtep_scrips WHERE id = 'S1'`).Scan(&pending)
	if pending != 100025 {
		t.Fatalf("expected ₹1,000.25 reserved on first copy, got %d paise", pending)
	}

	// Drawer is read-only for a calculation-managed BOE.
	evalCtx, err := rodtepSvc.GetBOEEvalContext(be.ID)
	if err != nil || !evalCtx.ManagedByCalculation || evalCtx.CalculationID != saved.ID {
		t.Fatalf("expected calculation-managed eval context, got %+v (%v)", evalCtx.ManagedByCalculation, err)
	}
	if _, err := rodtepSvc.AllocateScrips(be.ID, []models.RoDTEPAllocationItemInput{{ScripID: "S1", AmountPaise: 100}}, ""); err == nil ||
		!strings.Contains(err.Error(), "managed by the BOE Duty Calculation Engine") {
		t.Fatalf("expected drawer to be blocked, got %v", err)
	}

	// Re-save (edit-safe) must not double-reserve.
	params.ID = saved.ID
	if _, err := entrySvc.SaveCalculation(params); err != nil {
		t.Fatalf("re-save: %v", err)
	}
	_ = db.QueryRow(`SELECT pending_allocated_paise FROM rodtep_scrips WHERE id = 'S1'`).Scan(&pending)
	if pending != 100025 {
		t.Fatalf("re-save must be idempotent, got %d paise", pending)
	}

	// Over-balance and free-text scrips are blocked.
	over := params
	over.RoDTEPEntries = []models.BOERoDTEPDebitEntry{{ScripID: "S1", ScripNumber: "2504034151", PartNumber: "53130471", DebitAmountINR: 5000.01}}
	if _, err := entrySvc.SaveCalculation(over); err == nil || !strings.Contains(err.Error(), "save blocked") {
		t.Fatalf("expected balance/overrun blocker, got %v", err)
	}
	freeText := params
	freeText.RoDTEPEntries = []models.BOERoDTEPDebitEntry{{ScripNumber: "UNREGISTERED", PartNumber: "53130471", DebitAmountINR: 10}}
	if _, err := entrySvc.SaveCalculation(freeText); err == nil || !strings.Contains(err.Error(), "RoDTEP Scrips master") {
		t.Fatalf("expected master-scrip blocker, got %v", err)
	}

	// Reserve the scrip's full balance, then unlink: the held balance must count as available.
	full := params
	full.RoDTEPEntries = []models.BOERoDTEPDebitEntry{{ScripID: "S1", ScripNumber: "2504034151", PartNumber: "53130471", DebitAmountINR: 5000}}
	if fullPreview, _ := entrySvc.PreviewCalculation(full); fullPreview.Items[0].GrossBCD < 5000 {
		t.Fatalf("fixture needs Gross BCD >= 5000, got %v", fullPreview.Items[0].GrossBCD)
	}
	if _, err := entrySvc.SaveCalculation(full); err != nil {
		t.Fatalf("full reservation save: %v", err)
	}
	fullUnlinked := full
	fullUnlinked.BOEID = ""
	if _, err := entrySvc.SaveCalculation(fullUnlinked); err != nil {
		t.Fatalf("unlinking a fully reserved scrip must not be blocked: %v", err)
	}
	if _, err := entrySvc.SaveCalculation(params); err != nil { // re-link with the original entry
		t.Fatalf("re-link: %v", err)
	}

	// Unlinking the BOE in the calculator releases the reservation.
	unlinked := params
	unlinked.BOEID = ""
	if _, err := entrySvc.SaveCalculation(unlinked); err != nil {
		t.Fatalf("unlink save: %v", err)
	}
	_ = db.QueryRow(`SELECT pending_allocated_paise FROM rodtep_scrips WHERE id = 'S1'`).Scan(&pending)
	if pending != 0 {
		t.Fatalf("unlink must release reservation, got %d paise", pending)
	}

	// Re-link, then promote the BOE to FINAL_COPY through the registry: debit is confirmed.
	params.BOEID = be.ID
	if _, err := entrySvc.SaveCalculation(params); err != nil {
		t.Fatalf("relink save: %v", err)
	}
	cur, _ := boeSvc.GetByID(be.ID)
	if _, err := boeSvc.Update(be.ID, models.BOEDetailInput{
		BENumber: cur.BENumber, BEDate: cur.BEDate, Location: cur.Location, BOEStage: "FINAL_COPY", OOCDate: "2026-12-04",
	}); err != nil {
		t.Fatalf("promote BOE: %v", err)
	}
	var confirmed, bal int64
	_ = db.QueryRow(`SELECT COUNT(*) FROM rodtep_debit_ledger WHERE boe_id = ? AND tx_type = 'DEBIT_CONFIRMED'`, be.ID).Scan(&confirmed)
	_ = db.QueryRow(`SELECT confirmed_balance_paise FROM rodtep_scrips WHERE id = 'S1'`).Scan(&bal)
	if confirmed != 1 || bal != 500000-100025 {
		t.Fatalf("expected confirmed debit after FINAL_COPY, got rows=%d bal=%d", confirmed, bal)
	}
}
