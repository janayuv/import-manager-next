package boe_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
)

func setupBOETestEnv(t *testing.T) (*boe.Service, *shipment.Service, *supplier.Service, *sql.DB) {
	t.Helper()
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "boe_test.db"), "test-key-32-chars-minimum-123456")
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
	return boe.NewService(db, secSvc, auditSvc, filepath.Join(tmp, "boe_att")),
		shipment.NewService(db, secSvc, auditSvc),
		supplier.NewService(db, secSvc, auditSvc),
		db
}

func setupBOESvc(t *testing.T) (*boe.Service, *security.Service) {
	t.Helper()
	boeSvc, _, _, _ := setupBOETestEnv(t)
	return boeSvc, nil
}

func TestBOECRUDAndSoftDeleteReImport(t *testing.T) {
	svc, _ := setupBOESvc(t)

	// 1. Create a BOE record
	input := models.BOEDetailInput{
		BENumber:             "3965278",
		BEDate:               "2026-09-23",
		Location:             "INMAA1",
		TotalAssessmentValue: 5233248,
		DutyAmount:           866103,
		PaymentDate:          "2026-09-24",
		DutyPaid:             866103,
		ChallanNumber:        "2063325822",
		RefID:                "007000BEINMAA10933031910831741",
		TransactionID:        "IG1092420260703103555124028370",
	}
	created, err := svc.Create(input)
	if err != nil {
		t.Fatalf("create BOE failed: %v", err)
	}
	if created.BENumber != "3965278" || created.BEDate != "2026-09-23" {
		t.Fatalf("unexpected created BOE: %+v", created)
	}

	// 2. Verify it is listed in active records
	list, err := svc.List("")
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 active BOE, got %d (err=%v)", len(list), err)
	}

	// 3. Soft-delete the BOE record
	if err := svc.Delete(created.ID); err != nil {
		t.Fatalf("delete BOE failed: %v", err)
	}

	// Active list must now be empty
	listAfterDel, err := svc.List("")
	if err != nil || len(listAfterDel) != 0 {
		t.Fatalf("expected 0 active BOE after delete, got %d", len(listAfterDel))
	}

	// 4. Re-import CSV containing the soft-deleted BOE.
	// Previously, this failed with "UNIQUE constraint failed: boe_details.be_number, boe_details.be_date".
	// It must now succeed cleanly!
	csvContent := `beNumber,beDate,location,totalAssessmentValue,dutyAmount,paymentDate,dutyPaid,challanNumber,refId,transactionId
3965278,23-09-2026,INMAA1,5233248,866103,24-09-2026,866103,2063325822,007000BEINMAA10933031910831741,IG1092420260703103555124028370`

	res, err := svc.ImportCSV(csvContent)
	if err != nil {
		t.Fatalf("import CSV returned error: %v", err)
	}
	if res.ImportedRows != 1 || res.SkippedRows != 0 {
		t.Fatalf("expected 1 imported, 0 skipped, got: %+v (errors: %+v)", res, res.Errors)
	}

	// Verify the re-imported BOE is active
	listReimported, err := svc.List("")
	if err != nil || len(listReimported) != 1 {
		t.Fatalf("expected 1 active BOE after re-import, got %d", len(listReimported))
	}

	// 5. Re-importing while active should skip as duplicate
	resDup, err := svc.ImportCSV(csvContent)
	if err != nil {
		t.Fatalf("import duplicate CSV returned error: %v", err)
	}
	if resDup.ImportedRows != 0 || resDup.SkippedRows != 1 {
		t.Fatalf("expected 0 imported, 1 skipped for duplicate, got: %+v", resDup)
	}

	// 6. Delete again, then test Create with same (beNumber, beDate)
	if err := svc.Delete(listReimported[0].ID); err != nil {
		t.Fatalf("delete re-imported BOE failed: %v", err)
	}
	created2, err := svc.Create(input)
	if err != nil {
		t.Fatalf("create after soft-delete failed: %v", err)
	}
	if created2.BENumber != "3965278" {
		t.Fatalf("expected created2 BE number 3965278, got %s", created2.BENumber)
	}
}

func TestUpdateAndAttachmentBlockedWhenLinkedShipmentFrozen(t *testing.T) {
	boeSvc, shipSvc, supSvc, db := setupBOETestEnv(t)

	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Nidec", Country: "Japan", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	boeRec, err := boeSvc.Create(models.BOEDetailInput{
		BENumber:      "BE-FRZ-101",
		BEDate:        "2026-11-20",
		Location:      "INMAA4",
		BOEStage:      "FIRST_COPY",
		FirstCopyDate: "2026-11-20",
	})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}
	if boeRec.BOEStage != "FIRST_COPY" || boeRec.FirstCopyDate != "2026-11-20" {
		t.Fatalf("unexpected BOE stage/date fields: %+v", boeRec)
	}

	sh, err := shipSvc.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-FRZ-101",
		InvoiceDate:     "2026-11-18",
		GoodsCategory:   "Machinery",
		InvoiceValue:    10000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		BOEID:           boeRec.ID,
	})
	if err != nil {
		t.Fatalf("create shipment with BOEID: %v", err)
	}
	if sh.BOEID != boeRec.ID {
		t.Fatalf("expected shipment BOEID %s, got %s", boeRec.ID, sh.BOEID)
	}

	attDirect, err := boeSvc.SaveAttachmentWithCategory("", boeRec.ID, "FIRST_COPY", "pre_freeze_first.pdf", []byte("%PDF-1.4 first"))
	if err != nil {
		t.Fatalf("pre-freeze SaveAttachmentWithCategory failed: %v", err)
	}

	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-FRZ-1', ?, ?, 'Nidec', 'INV-FRZ-101', 'Awaiting BOE Data', '{}', '[]', '{}')`,
		sh.ID, boeRec.ID,
	); err != nil {
		t.Fatalf("insert boe_calculations: %v", err)
	}
	attCalc, err := boeSvc.SaveAttachment("BOEC-FRZ-1", "pre_freeze_calc.pdf", []byte("%PDF-1.4 calc"))
	if err != nil {
		t.Fatalf("pre-freeze SaveAttachment failed: %v", err)
	}

	if _, err := shipSvc.Freeze(sh.ID); err != nil {
		t.Fatalf("freeze shipment: %v", err)
	}

	if _, err := boeSvc.Update(boeRec.ID, models.BOEDetailInput{
		BENumber: "BE-FRZ-101",
		BEDate:   "2026-11-20",
		Location: "INMAA4",
		DutyPaid: 5000,
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen-shipment error on boeSvc.Update, got: %v", err)
	}

	if _, err := boeSvc.SaveAttachment("BOEC-FRZ-1", "blocked_calc.pdf", []byte("blocked")); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen-shipment error on boeSvc.SaveAttachment, got: %v", err)
	}

	if _, err := boeSvc.SaveAttachmentWithCategory("", boeRec.ID, "FINAL_COPY", "blocked_boe.pdf", []byte("blocked")); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen-shipment error on boeSvc.SaveAttachmentWithCategory, got: %v", err)
	}

	if err := boeSvc.DeleteAttachment(attDirect.ID); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen-shipment error on boeSvc.DeleteAttachment(direct), got: %v", err)
	}
	if err := boeSvc.DeleteAttachment(attCalc.ID); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen-shipment error on boeSvc.DeleteAttachment(calc), got: %v", err)
	}

	if _, err := shipSvc.Unfreeze(sh.ID); err != nil {
		t.Fatalf("unfreeze shipment: %v", err)
	}
	updatedBOE, err := boeSvc.Update(boeRec.ID, models.BOEDetailInput{
		BENumber:      "BE-FRZ-101",
		BEDate:        "2026-11-20",
		Location:      "INMAA4",
		DutyPaid:      5000,
		BOEStage:      "FINAL_COPY",
		FinalCopyDate: "2026-11-22",
		OOCDate:       "2026-11-23",
	})
	if err != nil {
		t.Fatalf("expected Update to succeed after unfreeze, got: %v", err)
	}
	if updatedBOE.BOEStage != "FINAL_COPY" || updatedBOE.FirstCopyDate != "2026-11-20" || updatedBOE.FinalCopyDate != "2026-11-22" || updatedBOE.OOCDate != "2026-11-23" {
		t.Fatalf("unexpected updated BOE fields: %+v", updatedBOE)
	}
	if err := boeSvc.DeleteAttachment(attDirect.ID); err != nil {
		t.Fatalf("expected DeleteAttachment to succeed after unfreeze, got: %v", err)
	}
}

func TestSaveAttachmentWithCategoryAndBOEID(t *testing.T) {
	boeSvc, _, _, _ := setupBOETestEnv(t)

	boeRec, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-ATT-201",
		BEDate:   "2026-11-21",
		Location: "INMAA4",
	})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}
	if boeRec.BOEStage != "FIRST_COPY" {
		t.Fatalf("expected default boeStage FIRST_COPY, got %q", boeRec.BOEStage)
	}

	att, err := boeSvc.SaveAttachmentWithCategory("", boeRec.ID, "FIRST_COPY", "first.pdf", []byte("%PDF-1.4 first copy bytes"))
	if err != nil {
		t.Fatalf("SaveAttachmentWithCategory without calcID failed: %v", err)
	}
	if att.ID == "" || att.BOECalculationID != "" || att.BOEID != boeRec.ID || att.DocCategory != "FIRST_COPY" || att.FileName != "first.pdf" {
		t.Fatalf("unexpected attachment returned: %+v", att)
	}

	list, err := boeSvc.ListAttachmentsByBOE(boeRec.ID)
	if err != nil {
		t.Fatalf("ListAttachmentsByBOE failed: %v", err)
	}
	if len(list) != 1 || list[0].ID != att.ID || list[0].BOECalculationID != "" || list[0].BOEID != boeRec.ID || list[0].DocCategory != "FIRST_COPY" {
		t.Fatalf("unexpected attachment list: %+v", list)
	}
}

func TestBOEAuditLogsAndUserActivityRecorded(t *testing.T) {
	boeSvc, _, _, db := setupBOETestEnv(t)

	boeRec, err := boeSvc.Create(models.BOEDetailInput{
		BENumber:      "BE-AUD-1",
		BEDate:        "2026-11-24",
		Location:      "INMAA4",
		BOEStage:      "FIRST_COPY",
		FirstCopyDate: "2026-11-24",
	})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}

	if _, err := boeSvc.Update(boeRec.ID, models.BOEDetailInput{
		BENumber:      "BE-AUD-1",
		BEDate:        "2026-11-24",
		Location:      "INMAA4",
		BOEStage:      "FINAL_COPY",
		FinalCopyDate: "2026-11-25",
		OOCDate:       "2026-11-25",
		DutyPaid:      12000,
	}); err != nil {
		t.Fatalf("update BOE: %v", err)
	}

	att, err := boeSvc.SaveAttachmentWithCategory("", boeRec.ID, "FIRST_COPY", "audit_first.pdf", []byte("%PDF-1.4 audit"))
	if err != nil {
		t.Fatalf("SaveAttachmentWithCategory: %v", err)
	}
	if err := boeSvc.DeleteAttachment(att.ID); err != nil {
		t.Fatalf("DeleteAttachment: %v", err)
	}

	var tableAuditCount int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM audit_logs
		WHERE (table_name = 'boe_details' AND row_id = ? AND action IN ('INSERT', 'UPDATE'))
		   OR (table_name = 'boe_attachments' AND row_id = ? AND action IN ('INSERT', 'DELETE'))`,
		boeRec.ID, att.ID,
	).Scan(&tableAuditCount); err != nil || tableAuditCount != 4 {
		t.Fatalf("expected 4 audit_logs rows for BOE create/update + attachment insert/delete, got %d (err=%v)", tableAuditCount, err)
	}

	var activityCount int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM user_activity_audit_logs
		WHERE (entity_id = ? AND action_name IN ('boe.create', 'boe.update'))
		   OR (entity_id = ? AND action_name IN ('boe_attachment.upload', 'boe_attachment.delete'))`,
		boeRec.ID, att.ID,
	).Scan(&activityCount); err != nil || activityCount != 4 {
		t.Fatalf("expected 4 user_activity_audit_logs rows for BOE create/update + attachment upload/delete, got %d (err=%v)", activityCount, err)
	}
}

func TestUpsertFromParsedBOEAndAttachmentBase64(t *testing.T) {
	boeSvc, _, _, db := setupBOETestEnv(t)

	// 1. Insert first time via UpsertFromParsedBOE
	created, err := boeSvc.UpsertFromParsedBOE(models.BOEDetailInput{
		BENumber:             "4858782",
		BEDate:               "2026-11-04",
		Location:             "INMAA1",
		TotalAssessmentValue: 4143526.31,
		DutyAmount:           1014750,
		BOEStage:             "FIRST_COPY",
		FirstCopyDate:        "2026-11-04",
	}, "SHP-100")
	if err != nil {
		t.Fatalf("UpsertFromParsedBOE create failed: %v", err)
	}

	// 2. Upsert again with Final Copy fields for same shipment -> updates existing record
	updated, err := boeSvc.UpsertFromParsedBOE(models.BOEDetailInput{
		BENumber:      "4858782",
		BEDate:        "2026-11-04",
		DutyPaid:      1014750,
		ChallanNumber: "2064086969",
		PaymentDate:   "2026-11-11",
		BOEStage:      "FINAL_COPY",
		FinalCopyDate: "2026-11-11",
		OOCDate:       "2026-11-11",
	}, "SHP-100")
	if err != nil {
		t.Fatalf("UpsertFromParsedBOE update failed: %v", err)
	}
	if updated.ID != created.ID {
		t.Fatalf("expected same BOE ID %s, got %s", created.ID, updated.ID)
	}
	if updated.Location != "INMAA1" || updated.TotalAssessmentValue != 4143526.31 || updated.DutyPaid != 1014750 || updated.OOCDate != "2026-11-11" {
		t.Fatalf("expected merged fields preserved and updated, got %+v", updated)
	}

	// 3. Save attachment from base64 data URL
	att, err := boeSvc.SaveAttachmentBase64("", updated.ID, "FINAL_COPY", "boe_4858782.pdf", "data:application/pdf;base64,JVBERi0xLjQK")
	if err != nil {
		t.Fatalf("SaveAttachmentBase64 failed: %v", err)
	}
	if att.BOEID != updated.ID || att.DocCategory != "FINAL_COPY" {
		t.Fatalf("unexpected attachment: %+v", att)
	}

	// 4. Claiming a BOE linked to another active shipment must be blocked
	if _, err := db.Exec(`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-B', 'Supplier B', 'KR', 'b@example.com', 1)`); err != nil {
		t.Fatalf("insert supplier: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, boe_id, is_frozen)
		VALUES ('SHP-OWNER', 'SUP-B', 'INV-OWNER', '2026-11-01', 'Parts', 1000, 'USD', 'FOB', ?, 0)`, updated.ID); err != nil {
		t.Fatalf("insert owner shipment: %v", err)
	}
	if _, err := boeSvc.UpsertFromParsedBOE(models.BOEDetailInput{
		BENumber: "4858782",
		BEDate:   "2026-11-04",
	}, "SHP-OTHER"); err == nil {
		t.Fatalf("expected UpsertFromParsedBOE to reject hijacking BOE owned by SHP-OWNER")
	}
}
