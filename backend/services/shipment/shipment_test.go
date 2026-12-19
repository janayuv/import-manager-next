package shipment_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/logging"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/expenses"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
)

func TestShipmentLifecycleFreezeCSVAndReadyDly(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_test.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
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
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Apex Valves", Country: "Japan", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	svc := shipment.NewService(db, secSvc, auditSvc)

	// Tab-delimited CSV with Excel serial date 45124 (= 2023-07-17)
	tsv := strings.Join([]string{
		"supplierName\tinvoiceNumber\tinvoiceDate\tinvoiceValue\tinvoiceCurrency\tincoterm",
		"Apex Valves\tINV-2026-10\t45124\t2500.50\tUSD\tCIF",
		"Apex Valves\tMISSING_VAL\t2026-11-01\t\tUSD\tCIF",
	}, "\n")
	imp, err := svc.ImportCSV("shipments.tsv", tsv)
	if err != nil {
		t.Fatalf("import csv: %v", err)
	}
	if imp.ImportedRows != 1 || imp.SkippedRows != 1 {
		t.Fatalf("unexpected import result: %+v", imp)
	}

	page, err := svc.List(models.ShipmentPageRequest{Search: "INV-2026-10", Page: 1, PageSize: 10})
	if err != nil || page.TotalCount != 1 {
		t.Fatalf("list shipments: %+v err=%v", page, err)
	}
	sh := page.Items[0]
	if sh.InvoiceDate != "2023-07-17" || sh.Status != "docs-rcvd" {
		t.Fatalf("unexpected normalized shipment: %+v", sh)
	}

	// Insert a BOE detail + boe_calculations link dated 2026-10-01 and test 7-day ready-dly rule on 2026-10-10
	if _, err := db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid)
		VALUES ('BOE-1', 'BE-777', '2026-10-01', 'INMAA4', 200000, 35000, 35000)`,
	); err != nil {
		t.Fatalf("insert boe_details: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-1', ?, 'BOE-1', 'Apex Valves', 'INV-2026-10', 'Reconciled', '{}', '[]', '{}')`,
		sh.ID,
	); err != nil {
		t.Fatalf("insert boe_calculations: %v", err)
	}
	n, err := svc.CheckReadyForDelivery("2026-10-10")
	if err != nil || n != 1 {
		t.Fatalf("expected 1 ready-dly update, got %d err=%v", n, err)
	}
	updated, err := svc.GetByID(sh.ID)
	if err != nil || updated.Status != "ready-dly" {
		t.Fatalf("expected ready-dly status, got %+v err=%v", updated, err)
	}

	// Freeze blocks edits and delete
	if _, err := svc.Freeze(sh.ID); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if _, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "CHANGED", InvoiceDate: "2026-11-01", InvoiceValue: 100,
	}); err == nil {
		t.Fatalf("expected frozen edit rejection")
	}
	if err := svc.Delete(sh.ID); err == nil {
		t.Fatalf("expected frozen delete rejection")
	}

	// Unfreeze and set DateOfDelivery -> auto-transitions to delivered and prevents ready-dly reversion
	if _, err := svc.Unfreeze(sh.ID); err != nil {
		t.Fatalf("unfreeze: %v", err)
	}
	deliveredShp, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-2026-10",
		InvoiceDate:     "2023-07-17",
		InvoiceValue:    2500.50,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		CustomsOOCDate:  "2026-10-24",
		Status:          "ready-dly", // submitted as ready-dly with delivery date
		DateOfDelivery:  "2026-10-25",
	})
	if err != nil {
		t.Fatalf("update delivery date: %v", err)
	}
	if deliveredShp.Status != "delivered" || deliveredShp.DateOfDelivery != "2026-10-25" {
		t.Fatalf("expected delivered status and normalized date, got status=%q date=%q", deliveredShp.Status, deliveredShp.DateOfDelivery)
	}

	// Ready-dly sweep must not revert delivered shipment
	n2, err := svc.CheckReadyForDelivery("2026-10-30")
	if err != nil || n2 != 0 {
		t.Fatalf("expected 0 ready-dly updates on delivered shipment, got %d err=%v", n2, err)
	}
}

func TestShipmentDuplicateRejectionAndCSVIntraBatch(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_dup_test.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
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
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	supA, err := supSvc.Create(models.SupplierInput{SupplierName: "CNF Co LTD", Country: "South Korea", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier A: %v", err)
	}
	supB, err := supSvc.Create(models.SupplierInput{SupplierName: "Hanwha Tech", Country: "South Korea", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier B: %v", err)
	}

	svc := shipment.NewService(db, secSvc, auditSvc)

	// 1. Create original shipment
	shp1, err := svc.Create(models.ShipmentInput{
		SupplierID:      supA.ID,
		InvoiceNumber:   "CNF-2608-06",
		InvoiceDate:     "2026-08-25",
		GoodsCategory:   "Machinery",
		InvoiceValue:    57819456,
		InvoiceCurrency: "KRW",
		Incoterm:        "EXW",
	})
	if err != nil {
		t.Fatalf("create initial shipment: %v", err)
	}
	if shp1.ID == "" {
		t.Fatalf("expected non-empty shipment ID")
	}

	// 2. Exact duplicate invoice number for the same supplier must be rejected
	_, err = svc.Create(models.ShipmentInput{
		SupplierID:      supA.ID,
		InvoiceNumber:   "CNF-2608-06",
		InvoiceDate:     "2026-08-25",
		GoodsCategory:   "Machinery",
		InvoiceValue:    57819456,
		InvoiceCurrency: "KRW",
		Incoterm:        "EXW",
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate shipment detected") {
		t.Fatalf("expected duplicate shipment rejection for same supplier and invoice, got err=%v", err)
	}

	// 3. Case-insensitive & trimmed duplicate must also be rejected
	_, err = svc.Create(models.ShipmentInput{
		SupplierID:      supA.ID,
		InvoiceNumber:   "  cnf-2608-06  ",
		InvoiceDate:     "2026-08-25",
		GoodsCategory:   "Machinery",
		InvoiceValue:    57819456,
		InvoiceCurrency: "KRW",
		Incoterm:        "EXW",
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate shipment detected") {
		t.Fatalf("expected case-insensitive duplicate shipment rejection, got err=%v", err)
	}

	// 4. Same invoice number for a DIFFERENT supplier is allowed
	shpOtherSup, err := svc.Create(models.ShipmentInput{
		SupplierID:      supB.ID,
		InvoiceNumber:   "CNF-2608-06",
		InvoiceDate:     "2026-08-25",
		GoodsCategory:   "Machinery",
		InvoiceValue:    12345,
		InvoiceCurrency: "KRW",
		Incoterm:        "EXW",
	})
	if err != nil {
		t.Fatalf("expected different supplier with same invoice number to succeed, got %v", err)
	}
	if shpOtherSup.ID == "" {
		t.Fatalf("expected valid shpOtherSup ID")
	}

	// 5. Updating shp1 while keeping its own invoice number must succeed
	if _, err := svc.Update(shp1.ID, models.ShipmentInput{
		SupplierID:      supA.ID,
		InvoiceNumber:   "CNF-2608-06",
		InvoiceDate:     "2026-08-25",
		GoodsCategory:   "Machinery Updated",
		InvoiceValue:    57819456,
		InvoiceCurrency: "KRW",
		Incoterm:        "EXW",
	}); err != nil {
		t.Fatalf("updating self without changing invoice number failed: %v", err)
	}

	// 6. Creating another shipment for supA and updating it to shp1's invoice must be rejected
	shp2, err := svc.Create(models.ShipmentInput{
		SupplierID:      supA.ID,
		InvoiceNumber:   "CNF-2608-07",
		InvoiceDate:     "2026-08-26",
		GoodsCategory:   "Spare Parts",
		InvoiceValue:    1000,
		InvoiceCurrency: "KRW",
		Incoterm:        "EXW",
	})
	if err != nil {
		t.Fatalf("create shp2: %v", err)
	}
	if _, err := svc.Update(shp2.ID, models.ShipmentInput{
		SupplierID:      supA.ID,
		InvoiceNumber:   "CNF-2608-06",
		InvoiceDate:     "2026-08-26",
		GoodsCategory:   "Spare Parts",
		InvoiceValue:    1000,
		InvoiceCurrency: "KRW",
		Incoterm:        "EXW",
	}); err == nil || !strings.Contains(err.Error(), "duplicate shipment detected") {
		t.Fatalf("expected update duplicate rejection, got err=%v", err)
	}

	// 7. CSV Import: test both intra-batch duplicates and database duplicates
	csvContent := strings.Join([]string{
		"supplierName,invoiceNumber,invoiceDate,invoiceValue,invoiceCurrency,incoterm",
		"CNF Co LTD,CNF-2608-06,2026-08-25,5000,KRW,EXW", // duplicate of existing DB shp1
		"CNF Co LTD,CSV-NEW-01,2026-08-25,5000,KRW,EXW",  // valid new row
		"CNF Co LTD,CSV-NEW-01,2026-08-25,5000,KRW,EXW",  // intra-batch duplicate of preceding row
		"CNF Co LTD,CSV-NEW-02,2026-08-25,6000,KRW,EXW",  // valid new row
	}, "\n")

	impRes, err := svc.ImportCSV("test.csv", csvContent)
	if err != nil {
		t.Fatalf("ImportCSV returned error: %v", err)
	}
	if impRes.TotalRows != 4 {
		t.Fatalf("expected 4 total rows, got %d", impRes.TotalRows)
	}
	if impRes.ImportedRows != 2 {
		t.Fatalf("expected 2 imported rows, got %d", impRes.ImportedRows)
	}
	if impRes.SkippedRows != 2 {
		t.Fatalf("expected 2 skipped rows, got %d", impRes.SkippedRows)
	}
	if len(impRes.Errors) != 2 {
		t.Fatalf("expected 2 error entries, got %d: %+v", len(impRes.Errors), impRes.Errors)
	}
	// Row 2 was duplicate of DB
	if !strings.Contains(impRes.Errors[0].Message, "already exists") {
		t.Errorf("expected DB duplicate error for row 2, got: %s", impRes.Errors[0].Message)
	}
	// Row 4 was intra-batch duplicate
	if !strings.Contains(impRes.Errors[1].Message, "duplicate invoice") || !strings.Contains(impRes.Errors[1].Message, "first seen at row 3") {
		t.Errorf("expected intra-batch duplicate error for row 4, got: %s", impRes.Errors[1].Message)
	}
}

func TestShipmentDetailIncludesDirectBOELink(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_direct_boe_test.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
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
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Direct BOE Sup", Country: "Germany", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	if _, err := db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
		VALUES ('BOE-DIRECT-1', 'BE-DIR-001', '2026-11-22', 'INMAA4', 500000, 95000, 0, 'FIRST_COPY')`,
	); err != nil {
		t.Fatalf("insert boe_details: %v", err)
	}

	svc := shipment.NewService(db, secSvc, auditSvc)
	sh, err := svc.Create(models.ShipmentInput{
		SupplierID:               sup.ID,
		InvoiceNumber:            "INV-DIR-01",
		InvoiceDate:              "2026-11-20",
		GoodsCategory:            "Machinery",
		InvoiceValue:             12000,
		InvoiceCurrency:          "EUR",
		Incoterm:                 "FOB",
		BOEID:                    "BOE-DIRECT-1",
		ForwarderName:            "Kuehne+Nagel",
		CHAName:                  "Apex Customs",
		DONumber:                 "DO-881",
		DOReleaseDate:            "2026-11-23",
		DOStatus:                 "RELEASED",
		FreightLinerChargeStatus: "PAID",
		FreightLinerPaidDate:     "2026-11-22",
		FreightLinerNotes:        "Wire settled",
	})
	if err != nil {
		t.Fatalf("create shipment with direct BOE & DO fields: %v", err)
	}
	if sh.BOEID != "BOE-DIRECT-1" || sh.ForwarderName != "Kuehne+Nagel" || sh.CHAName != "Apex Customs" ||
		sh.DONumber != "DO-881" || sh.DOReleaseDate != "2026-11-23" || sh.DOStatus != "RELEASED" ||
		sh.FreightLinerChargeStatus != "PAID" || sh.FreightLinerPaidDate != "2026-11-22" || sh.FreightLinerNotes != "Wire settled" {
		t.Fatalf("unexpected shipment fields after create: %+v", sh)
	}

	detail, err := svc.GetDetail(sh.ID)
	if err != nil {
		t.Fatalf("GetDetail failed: %v", err)
	}
	if len(detail.BOEs) != 1 {
		t.Fatalf("expected 1 linked BOE in detail.BOEs without boe_calculations rows, got %d (%+v)", len(detail.BOEs), detail.BOEs)
	}
	if detail.BOEs[0].ID != "BOE-DIRECT-1" || detail.BOEs[0].BENumber != "BE-DIR-001" || detail.BOEs[0].BEDate != "2026-11-22" {
		t.Fatalf("unexpected detail.BOEs[0]: %+v", detail.BOEs[0])
	}

	// Updating legacy fields without passing BOEID / DO / Freight fields preserves existing Wizard fields
	updated, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-DIR-01",
		InvoiceDate:     "2026-11-20",
		GoodsCategory:   "Machinery",
		InvoiceValue:    12000,
		InvoiceCurrency: "EUR",
		Incoterm:        "FOB",
		Status:          "customs-clearance",
	})
	if err != nil {
		t.Fatalf("legacy Update failed: %v", err)
	}
	if updated.BOEID != "BOE-DIRECT-1" || updated.DOStatus != "RELEASED" || updated.ForwarderName != "Kuehne+Nagel" {
		t.Fatalf("expected legacy Update to preserve direct BOE/DO/Forwarder fields, got %+v", updated)
	}

	// Adding a boe_calculations row for the same BOEID must NOT duplicate detail.BOEs
	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-DIR-1', ?, 'BOE-DIRECT-1', 'Direct BOE Sup', 'INV-DIR-01', 'Awaiting BOE Data', '{}', '[]', '{}')`,
		sh.ID,
	); err != nil {
		t.Fatalf("insert boe_calculations: %v", err)
	}
	detail2, err := svc.GetDetail(sh.ID)
	if err != nil {
		t.Fatalf("GetDetail 2 failed: %v", err)
	}
	if len(detail2.BOEs) != 1 || detail2.BOEs[0].ReconStatus != "Awaiting BOE Data" {
		t.Fatalf("expected deduplicated single BOE with ReconStatus 'Awaiting BOE Data', got %+v", detail2.BOEs)
	}

	// Creating a shipment omitting DO/freight statuses defaults both to PENDING
	shDefault, err := svc.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-DIR-02",
		InvoiceDate:     "2026-11-21",
		GoodsCategory:   "Machinery",
		InvoiceValue:    5000,
		InvoiceCurrency: "EUR",
		Incoterm:        "CIF",
	})
	if err != nil {
		t.Fatalf("create default shipment: %v", err)
	}
	if shDefault.DOStatus != "PENDING" || shDefault.FreightLinerChargeStatus != "PENDING" || shDefault.BOEID != "" {
		t.Fatalf("expected default PENDING statuses and empty BOEID, got %+v", shDefault)
	}
}

func TestCheckReadyForDeliverySkipsUnpaidFirstCopyBOE(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_ready_dly_guard.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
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
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Ready Guard Sup", Country: "Japan", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	svc := shipment.NewService(db, secSvc, auditSvc)

	// Shipment 1: Unpaid First Copy BOE older than 7 days
	if _, err := db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
		VALUES ('BOE-FC-OLD', 'BE-FC-OLD', '2026-10-01', 'INMAA4', 200000, 35000, 0, 'FIRST_COPY')`,
	); err != nil {
		t.Fatalf("insert unpaid BOE: %v", err)
	}
	shUnpaid, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-UNPAID-1", InvoiceDate: "2026-10-01",
		GoodsCategory: "Parts", InvoiceValue: 2000, InvoiceCurrency: "USD", Incoterm: "CIF",
		Status: "customs-clearance", BOEID: "BOE-FC-OLD",
	})
	if err != nil {
		t.Fatalf("create unpaid shipment: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-UNPAID-1', ?, 'BOE-FC-OLD', 'Ready Guard Sup', 'INV-UNPAID-1', 'Awaiting BOE Data', '{}', '[]', '{}')`,
		shUnpaid.ID,
	); err != nil {
		t.Fatalf("insert unpaid calculation: %v", err)
	}

	// Shipment 2: Paid Reconciled BOE older than 7 days
	if _, err := db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
		VALUES ('BOE-PAID-OLD', 'BE-PAID-OLD', '2026-10-01', 'INMAA4', 200000, 35000, 35000, 'FINAL_COPY')`,
	); err != nil {
		t.Fatalf("insert paid BOE: %v", err)
	}
	shPaid, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-PAID-1", InvoiceDate: "2026-10-01",
		GoodsCategory: "Parts", InvoiceValue: 2000, InvoiceCurrency: "USD", Incoterm: "CIF",
		Status: "customs-clearance", BOEID: "BOE-PAID-OLD",
	})
	if err != nil {
		t.Fatalf("create paid shipment: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-PAID-1', ?, 'BOE-PAID-OLD', 'Ready Guard Sup', 'INV-PAID-1', 'Reconciled', '{}', '[]', '{}')`,
		shPaid.ID,
	); err != nil {
		t.Fatalf("insert paid calculation: %v", err)
	}

	n, err := svc.CheckReadyForDelivery("2026-10-10")
	if err != nil {
		t.Fatalf("CheckReadyForDelivery failed: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected only 1 paid/reconciled shipment promoted to ready-dly, got %d", n)
	}

	unpaidAfter, _ := svc.GetByID(shUnpaid.ID)
	if unpaidAfter.Status != "customs-clearance" {
		t.Fatalf("expected unpaid First Copy shipment to stay customs-clearance, got %q", unpaidAfter.Status)
	}
	paidAfter, _ := svc.GetByID(shPaid.ID)
	if paidAfter.Status != "ready-dly" {
		t.Fatalf("expected paid Reconciled shipment to become ready-dly, got %q", paidAfter.Status)
	}
}

func TestShipmentBOEExclusivityAndClearanceValidation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_boe_val.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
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
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Val Sup", Country: "US", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	svc := shipment.NewService(db, secSvc, auditSvc)

	// 1. Soft-deleted BOE must be rejected on Create & Update
	if _, err := db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, deleted_at, deleted_by)
		VALUES ('BOE-SOFT-DEL', 'BE-SD-1', '2026-11-10', 'INMAA4', 0, 0, '2026-11-11T00:00:00Z', 'admin')`,
	); err != nil {
		t.Fatalf("insert soft-deleted BOE: %v", err)
	}
	if _, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-SD-1", InvoiceDate: "2026-11-10",
		InvoiceValue: 1000, BOEID: "BOE-SOFT-DEL",
	}); err == nil {
		t.Fatalf("expected Create with soft-deleted BOEID to fail")
	}

	shA, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-VAL-A", InvoiceDate: "2026-11-10",
		InvoiceValue: 1000, DOReleaseDate: "23-11-2026", DOStatus: "released",
		FreightLinerPaidDate: "22/11/2026", FreightLinerChargeStatus: "paid",
	})
	if err != nil {
		t.Fatalf("create shA with normalized dates/statuses failed: %v", err)
	}
	if shA.DOReleaseDate != "2026-11-23" || shA.DOStatus != "RELEASED" ||
		shA.FreightLinerPaidDate != "2026-11-22" || shA.FreightLinerChargeStatus != "PAID" {
		t.Fatalf("expected normalized DO/freight dates and uppercase statuses, got %+v", shA)
	}

	if _, err := svc.Update(shA.ID, models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-VAL-A", InvoiceDate: "2026-11-10",
		InvoiceValue: 1000, BOEID: "BOE-SOFT-DEL",
	}); err == nil {
		t.Fatalf("expected Update with soft-deleted BOEID to fail")
	}

	// 2. Cross-shipment boe_calculations.boe_id conflict must be rejected even if shipments.boe_id is NULL
	if _, err := db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount)
		VALUES ('BOE-CALC-OWNED', 'BE-CO-1', '2026-11-12', 'INMAA4', 10000, 1800)`,
	); err != nil {
		t.Fatalf("insert BOE-CALC-OWNED: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-CO-1', ?, 'BOE-CALC-OWNED', 'Val Sup', 'INV-VAL-A', 'Awaiting BOE Data', '{}', '[]', '{}')`,
		shA.ID,
	); err != nil {
		t.Fatalf("insert boe_calculations for shA: %v", err)
	}
	if _, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-VAL-B", InvoiceDate: "2026-11-12",
		InvoiceValue: 1000, BOEID: "BOE-CALC-OWNED",
	}); err == nil {
		t.Fatalf("expected Create claiming BOE already linked via shA's boe_calculations to fail")
	}

	// 3. Invalid DO / freight status and invalid dates must be rejected
	if _, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-BAD-DO", InvoiceDate: "2026-11-12",
		InvoiceValue: 1000, DOStatus: "BOGUS_STATUS",
	}); err == nil {
		t.Fatalf("expected invalid DOStatus to fail")
	}
	if _, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-BAD-FL", InvoiceDate: "2026-11-12",
		InvoiceValue: 1000, FreightLinerChargeStatus: "OVERDUE",
	}); err == nil {
		t.Fatalf("expected invalid FreightLinerChargeStatus to fail")
	}
	if _, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-BAD-DATE", InvoiceDate: "2026-11-12",
		InvoiceValue: 1000, DOReleaseDate: "not-a-date",
	}); err == nil {
		t.Fatalf("expected invalid DOReleaseDate to fail")
	}
	if _, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-BAD-FLDATE", InvoiceDate: "2026-11-12",
		InvoiceValue: 1000, FreightLinerPaidDate: "99-99-9999",
	}); err == nil {
		t.Fatalf("expected invalid FreightLinerPaidDate to fail")
	}
}

func TestReadyForDeliverySweepAuditsSetsUpdatedAtAndLogsErrors(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_rfd_audit.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = mgr.Close() }()
	db := mgr.DB()

	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	logsDir := t.TempDir()
	logger, err := logging.New(logsDir)
	if err != nil {
		t.Fatalf("init logger: %v", err)
	}
	defer func() { _ = logger.Close() }()

	auditSvc := audit.NewService(db)
	auditSvc.SetLogger(logger)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup: %v", err)
	}
	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Sweep Audit Sup", Country: "DE", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	svc := shipment.NewService(db, secSvc, auditSvc)

	for i, suffix := range []string{"A", "B"} {
		boeID := "BOE-SA-" + suffix
		if _, err := db.Exec(`
			INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid, boe_stage)
			VALUES (?, ?, '2026-10-01', 'INMAA4', 100000, 10000, 10000, 'FINAL_COPY')`,
			boeID, "BE-SA-"+suffix,
		); err != nil {
			t.Fatalf("insert BOE %d: %v", i, err)
		}
		sh, err := svc.Create(models.ShipmentInput{
			SupplierID: sup.ID, InvoiceNumber: "INV-SA-" + suffix, InvoiceDate: "2026-10-01",
			GoodsCategory: "Parts", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "CIF",
			Status: "customs-clearance", BOEID: boeID,
		})
		if err != nil {
			t.Fatalf("create shipment %s: %v", suffix, err)
		}
		if _, err := db.Exec(`
			INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
			VALUES (?, ?, ?, 'Sweep Audit Sup', ?, 'Reconciled', '{}', '[]', '{}')`,
			"BOEC-SA-"+suffix, sh.ID, boeID, "INV-SA-"+suffix,
		); err != nil {
			t.Fatalf("insert calc %s: %v", suffix, err)
		}
	}

	runner := shipment.NewReadyForDeliveryRunner(svc, connection.NewRestoreControl(), logger)
	if err := runner.RunForDate(context.Background(), "2026-10-10"); err != nil {
		t.Fatalf("RunForDate failed: %v", err)
	}

	// Both shipments must have status=ready-dly, non-empty updated_at, and 1 audit_logs entry each
	var updatedRows, auditRows int
	_ = db.QueryRow(`SELECT COUNT(*) FROM shipments WHERE status = 'ready-dly' AND COALESCE(updated_at, '') != ''`).Scan(&updatedRows)
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'shipments' AND action = 'UPDATE' AND user_id = 'scheduler'`).Scan(&auditRows)
	if updatedRows != 2 || auditRows != 2 {
		t.Fatalf("expected 2 updated shipments with updated_at and 2 audit_logs rows, got updated=%d audit=%d", updatedRows, auditRows)
	}

	// Normal shipment edit via svc.Update must also populate shipments.updated_at
	shEdit, err := svc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-SA-EDIT", InvoiceDate: "2026-10-02",
		GoodsCategory: "Parts", InvoiceValue: 500, InvoiceCurrency: "USD", Incoterm: "CIF",
		Status: "in-transit",
	})
	if err != nil {
		t.Fatalf("create editable shipment: %v", err)
	}
	if _, err := db.Exec(`UPDATE shipments SET updated_at = NULL WHERE id = ?`, shEdit.ID); err != nil {
		t.Fatalf("clear updated_at before Update: %v", err)
	}
	if _, err := svc.Update(shEdit.ID, models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-SA-EDIT", InvoiceDate: "2026-10-02",
		GoodsCategory: "Machinery", InvoiceValue: 550, InvoiceCurrency: "USD", Incoterm: "CIF",
		Status: "in-transit",
	}); err != nil {
		t.Fatalf("svc.Update: %v", err)
	}
	var editUpdatedAt string
	if err := db.QueryRow(`SELECT COALESCE(updated_at, '') FROM shipments WHERE id = ?`, shEdit.ID).Scan(&editUpdatedAt); err != nil {
		t.Fatalf("query edited shipment updated_at: %v", err)
	}
	if editUpdatedAt == "" {
		t.Fatalf("expected svc.Update to populate shipments.updated_at")
	}

	// Simulate DB failure -> runner must return error AND write an error entry to the log file
	_ = mgr.Close()
	if err := runner.RunForDate(context.Background(), "2026-10-11"); err == nil {
		t.Fatalf("expected RunForDate on closed DB to return error")
	}
	entries, readErr := os.ReadDir(logsDir)
	if readErr != nil || len(entries) == 0 {
		t.Fatalf("expected log files in %s, err=%v", logsDir, readErr)
	}
	var loggedError bool
	for _, ent := range entries {
		if b, rErr := os.ReadFile(filepath.Join(logsDir, ent.Name())); rErr == nil && strings.Contains(string(b), "ready-for-delivery") {
			loggedError = true
			break
		}
	}
	if !loggedError {
		t.Fatalf("expected ready-for-delivery failure to be logged to %s", logsDir)
	}
}

func TestShipmentFreezeWithConfirmationAndChecklistProvider(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_freeze_confirm.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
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
		t.Fatalf("admin setup: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{SupplierName: "Confirm Sup", Country: "Germany", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	expSvc := expenses.NewService(db, secSvc, auditSvc, filepath.Join(t.TempDir(), "att"))
	svc := shipment.NewService(db, secSvc, auditSvc)
	svc.SetChecklistProvider(expSvc)

	et, err := expSvc.CreateExpenseType(models.ExpenseTypeInput{
		Name:              "Warehouse Charges-LCL",
		DefaultCGSTRateBP: 900,
		DefaultSGSTRateBP: 900,
		IsActive:          true,
	})
	if err != nil {
		t.Fatalf("create expense type: %v", err)
	}
	if _, err := expSvc.CreateExpenseConditionRule(models.ExpenseConditionRuleInput{
		CargoCategory: "LCL",
		Incoterm:      "EXW",
		ExpenseTypeID: et.ID,
		IsRequired:    true,
		SortOrder:     10,
		IsActive:      true,
	}); err != nil {
		t.Fatalf("create condition rule: %v", err)
	}

	sh, err := svc.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-CONF-LCL",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000,
		InvoiceCurrency: "USD",
		Incoterm:        "EXW",
		ShipmentMode:    "Sea",
		ShipmentType:    "LCL",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	// 1. Freeze without confirmation must return *shipment.ErrConfirmationRequired
	_, err = svc.Freeze(sh.ID)
	if err == nil {
		t.Fatalf("expected Freeze to return ErrConfirmationRequired when required expenses are missing")
	}
	var confErr *shipment.ErrConfirmationRequired
	if !errors.As(err, &confErr) {
		t.Fatalf("expected *shipment.ErrConfirmationRequired, got %T: %v", err, err)
	}
	if confErr.Code != "CONFIRMATION_REQUIRED" {
		t.Fatalf("expected Code=CONFIRMATION_REQUIRED, got %q", confErr.Code)
	}
	if len(confErr.MissingRequiredExpenses) != 1 || confErr.MissingRequiredExpenses[0] != "Warehouse Charges-LCL" {
		t.Fatalf("expected MissingRequiredExpenses=[Warehouse Charges-LCL], got %+v", confErr.MissingRequiredExpenses)
	}

	// Seed an existing clearance workflow row so FreezeWithConfirmation updates and audits it.
	if _, err := db.Exec(`
		INSERT INTO shipment_clearance_workflows (id, shipment_id, current_step_key, overall_status)
		VALUES ('SCW-CONF-1', ?, 'freeze', 'IN_PROGRESS')`, sh.ID,
	); err != nil {
		t.Fatalf("insert shipment_clearance_workflows: %v", err)
	}

	// 2. FreezeWithConfirmation(id, true, "approved") succeeds and audits the override
	frozen, err := svc.FreezeWithConfirmation(sh.ID, true, "approved")
	if err != nil {
		t.Fatalf("FreezeWithConfirmation failed: %v", err)
	}
	if !frozen.IsFrozen {
		t.Fatalf("expected shipment to be frozen")
	}

	wantReason := "approved | Missing required expenses: Warehouse Charges-LCL"
	var wfStatus, wfReason string
	var wfOverrideConfirmed int
	if err := db.QueryRow(`
		SELECT overall_status, freeze_override_confirmed, COALESCE(freeze_override_reason, '')
		FROM shipment_clearance_workflows
		WHERE id = 'SCW-CONF-1'`,
	).Scan(&wfStatus, &wfOverrideConfirmed, &wfReason); err != nil {
		t.Fatalf("query shipment_clearance_workflows: %v", err)
	}
	if wfStatus != models.WizardOverallFrozen || wfOverrideConfirmed != 1 || wfReason != wantReason {
		t.Fatalf("unexpected workflow freeze state: status=%q confirmed=%d reason=%q (want %q)", wfStatus, wfOverrideConfirmed, wfReason, wantReason)
	}

	var wfBeforeJSON, wfAfterJSON string
	if err := db.QueryRow(`
		SELECT COALESCE(before_json, ''), COALESCE(after_json, '')
		FROM audit_logs
		WHERE table_name = 'shipment_clearance_workflows' AND row_id = 'SCW-CONF-1' AND action = 'UPDATE'
		ORDER BY id DESC LIMIT 1`,
	).Scan(&wfBeforeJSON, &wfAfterJSON); err != nil {
		t.Fatalf("query audit_logs for workflow: %v", err)
	}
	var wfBefore, wfAfter map[string]any
	if err := json.Unmarshal([]byte(wfBeforeJSON), &wfBefore); err != nil {
		t.Fatalf("unmarshal workflow before_json: %v", err)
	}
	if err := json.Unmarshal([]byte(wfAfterJSON), &wfAfter); err != nil {
		t.Fatalf("unmarshal workflow after_json: %v", err)
	}
	if wfBefore["overallStatus"] != "IN_PROGRESS" || wfBefore["freezeOverrideConfirmed"] != false {
		t.Fatalf("unexpected workflow audit before_json: %+v", wfBefore)
	}
	if wfAfter["overallStatus"] != models.WizardOverallFrozen || wfAfter["freezeOverrideConfirmed"] != true || wfAfter["freezeOverrideReason"] != wantReason {
		t.Fatalf("unexpected workflow audit after_json: %+v", wfAfter)
	}

	var detailsJSON string
	if err := db.QueryRow(`
		SELECT details_json
		FROM user_activity_audit_logs
		WHERE action_name = 'shipment.freeze' AND entity_id = ?
		ORDER BY timestamp DESC LIMIT 1`, sh.ID,
	).Scan(&detailsJSON); err != nil {
		t.Fatalf("query audit log: %v", err)
	}
	var details map[string]any
	if err := json.Unmarshal([]byte(detailsJSON), &details); err != nil {
		t.Fatalf("unmarshal audit details: %v", err)
	}
	if details["overrideReason"] != "approved" || details["freezeOverrideConfirmed"] != true {
		t.Fatalf("expected overrideReason='approved' and freezeOverrideConfirmed=true in audit details, got %+v", details)
	}

	// 3. DDP shipment freezes via Freeze(id) without confirmation
	shDDP, err := svc.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-CONF-DDP",
		InvoiceDate:     "2026-11-02",
		GoodsCategory:   "Machinery",
		InvoiceValue:    1000,
		InvoiceCurrency: "USD",
		Incoterm:        "DDP",
		ShipmentMode:    "Sea",
		ShipmentType:    "LCL",
	})
	if err != nil {
		t.Fatalf("create DDP shipment: %v", err)
	}
	frozenDDP, err := svc.Freeze(shDDP.ID)
	if err != nil {
		t.Fatalf("expected DDP shipment to freeze without confirmation, got %v", err)
	}
	if !frozenDDP.IsFrozen {
		t.Fatalf("expected DDP shipment to be frozen")
	}
}

func TestShipmentDeliveryBOEGateAndReset(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "shp_boe_gate_test.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-key-32-chars-minimum-123456")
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
		t.Fatalf("admin setup: %v", err)
	}
	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, err := supSvc.Create(models.SupplierInput{
		SupplierName: "GateTest Supplier",
		Country:      "Japan",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}

	svc := shipment.NewService(db, secSvc, auditSvc)
	sh, err := svc.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-GATE-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    5000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "in-transit",
		Containers: []models.ShipmentContainerInput{
			{ContainerNumber: "GATE-40-1", ContainerSizeType: "40FT", RouteType: "DIRECT"},
		},
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}
	if sh.IsBOEFinalized {
		t.Fatalf("expected IsBOEFinalized to be false before BOE finalization")
	}

	// Setting delivery date without finalized BOE must fail
	if _, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-GATE-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Machinery",
		InvoiceValue:    5000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "delivered",
		DateOfDelivery:  "2026-11-10",
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "boe") {
		t.Fatalf("expected BOE finalization error when setting delivery date, got %v", err)
	}

	// Unrelated edits without delivery date must still succeed when BOE is not finalized
	if _, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-GATE-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Electronics",
		InvoiceValue:    5000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		Status:          "in-transit",
	}); err != nil {
		t.Fatalf("expected unrelated update without BOE finalization to succeed, got %v", err)
	}

	// Simulate wrongly recorded delivery in DB without finalized BOE
	if _, err := db.Exec(`
		UPDATE shipments SET status = 'delivered', date_of_delivery = '2026-11-10', factory_delivery_date = '2026-11-10'
		WHERE id = ?`, sh.ID); err != nil {
		t.Fatalf("seed wrongly delivered shipment: %v", err)
	}
	if _, err := db.Exec(`
		UPDATE shipment_containers SET delivery_status = 'DELIVERED', date_of_delivery = '2026-11-10'
		WHERE shipment_id = ?`, sh.ID); err != nil {
		t.Fatalf("seed wrongly delivered container: %v", err)
	}

	// ResetDelivery must succeed even when BOE is not finalized
	resetSh, err := svc.ResetDelivery(sh.ID)
	if err != nil {
		t.Fatalf("ResetDelivery failed: %v", err)
	}
	if resetSh.Status != "in-transit" || resetSh.DateOfDelivery != "" || resetSh.FactoryDeliveryDate != "" || resetSh.EmptyReturnDate != "" {
		t.Fatalf("expected reset shipment in-transit with cleared dates, got status=%q dod=%q fdd=%q", resetSh.Status, resetSh.DateOfDelivery, resetSh.FactoryDeliveryDate)
	}
	conts, err := svc.ListContainers(sh.ID)
	if err != nil || len(conts) != 1 || conts[0].DeliveryStatus != "PENDING" || conts[0].DateOfDelivery != "" {
		t.Fatalf("expected container reset to PENDING with cleared date, got %+v err=%v", conts, err)
	}

	// After BOE is finalized (via CustomsOOCDate), setting delivery date succeeds
	delivered, err := svc.Update(sh.ID, models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-GATE-001",
		InvoiceDate:     "2026-11-01",
		GoodsCategory:   "Electronics",
		InvoiceValue:    5000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		CustomsOOCDate:  "2026-11-09",
		Status:          "delivered",
		DateOfDelivery:  "2026-11-12",
	})
	if err != nil {
		t.Fatalf("expected delivery update after BOE finalization to succeed, got %v", err)
	}
	if !delivered.IsBOEFinalized || delivered.Status != "delivered" || delivered.DateOfDelivery != "2026-11-12" {
		t.Fatalf("unexpected delivered state: %+v", delivered)
	}

	// Frozen shipment rejects ResetDelivery
	if _, err := svc.Freeze(sh.ID); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if _, err := svc.ResetDelivery(sh.ID); err == nil || !strings.Contains(strings.ToLower(err.Error()), "frozen") {
		t.Fatalf("expected frozen error on ResetDelivery, got %v", err)
	}
}
