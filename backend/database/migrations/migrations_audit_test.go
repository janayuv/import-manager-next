package migrations_test

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/mutecomm/go-sqlcipher/v4"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
)

func TestReconciledAuthoritativeTableInventory(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.1.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}

	if res.CurrentVersion != 26 {
		t.Fatalf("expected 26 applied migrations, got %d", res.CurrentVersion)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT type, name FROM sqlite_schema
		WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%'
		ORDER BY type ASC, name ASC
	`)
	if err != nil {
		t.Fatalf("failed to query sqlite_schema: %v", err)
	}
	defer rows.Close()

	tables := make([]string, 0)
	views := make([]string, 0)

	for rows.Next() {
		var objType, name string
		if err := rows.Scan(&objType, &name); err != nil {
			t.Fatalf("scan failed: %v", err)
		}
		if objType == "table" {
			tables = append(tables, name)
		} else if objType == "view" {
			views = append(views, name)
		}
	}

	// Verify exact count: 176 tables, 1 view
	if len(tables) != 176 {
		t.Errorf("expected exactly 176 tables, got %d", len(tables))
	}
	if len(views) != 1 || views[0] != "report_view" {
		t.Errorf("expected exactly 1 view ('report_view'), got %v", views)
	}
}

func TestMigration0025_WizardSchemaAndBackfill(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	allMigs, err := migrations.LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded failed: %v", err)
	}
	var pre25 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 24 {
			pre25 = append(pre25, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.3.0", pre25, nil); err != nil {
		t.Fatalf("apply migrations 1..24: %v", err)
	}

	// Seed pre-0025 records including multiple calculations and duplicate BOE reference across shipments
	stmts := []string{
		`INSERT INTO suppliers (id, supplier_name, country, email, phone, is_active) VALUES ('SUP-M25', 'M25 Supplier', 'JP', 'm25@sup.jp', '+811234', 1)`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, customs_ooc_date)
		 VALUES ('SHP-M25-1', 'SUP-M25', 'INV-M25-1', '2026-11-01', 'Parts', 1000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered', '2026-11-10')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-M25-2', 'SUP-M25', 'INV-M25-2', '2026-11-02', 'Parts', 2000, 'USD', 'FOB', 'SEA', 'STANDARD', 'docs-rcvd')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-M25-3', 'SUP-M25', 'INV-M25-3', '2026-11-03', 'Parts', 3000, 'USD', 'FOB', 'AIR', 'STANDARD', 'in-transit')`,
		`INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid)
		 VALUES ('BOE-M25-1', 'BE-M25-001', '2026-11-05', 'INMAA4', 100000, 15000, 15000)`,
		`INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid)
		 VALUES ('BOE-M25-2', 'BE-M25-002', '2026-11-06', 'INMAA4', 50000, 5000, 0)`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-M25-OLD', 'SHP-M25-1', 'BOE-M25-2', 'M25 Supplier', 'INV-M25-1', 'Final', '{}', '{}', '{}', '2026-11-01 10:00:00')`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-M25-NEW', 'SHP-M25-1', 'BOE-M25-1', 'M25 Supplier', 'INV-M25-1', 'Final', '{}', '{}', '{}', '2026-11-05 10:00:00')`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-M25-DUP', 'SHP-M25-2', 'BOE-M25-1', 'M25 Supplier', 'INV-M25-2', 'Draft', '{}', '{}', '{}', '2026-11-04 10:00:00')`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-M25-3', 'SHP-M25-3', 'BOE-M25-2', 'M25 Supplier', 'INV-M25-3', 'Draft', '{}', '{}', '{}', '2026-11-06 10:00:00')`,
		`INSERT INTO boe_attachments (id, boe_calculation_id, file_name, file_path)
		 VALUES ('ATT-M25-1', 'CALC-M25-NEW', 'first_copy.pdf', 'boe/CALC-M25-NEW/first_copy.pdf')`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed statement failed (%s): %v", stmt, err)
		}
	}

	// Run remaining migrations including 0025 and 0026
	res, err := migrations.Run(ctx, db, "2.3.1", nil)
	if err != nil {
		t.Fatalf("migrations.Run (with 0025+) failed: %v", err)
	}
	if res.CurrentVersion < 25 || res.AppliedCount < 1 {
		t.Fatalf("expected upgrade to at least v25, got %+v", res)
	}

	// Verify new columns on shipments and backfill
	var boeID1, fwd, cha, doNo, doRel, doStat, flStat, flPaid, flNotes string
	if err := db.QueryRowContext(ctx, `
		SELECT COALESCE(boe_id, ''), forwarder_name, cha_name, do_number, do_release_date, do_status,
		       freight_liner_charge_status, freight_liner_paid_date, freight_liner_notes
		FROM shipments WHERE id = 'SHP-M25-1'
	`).Scan(&boeID1, &fwd, &cha, &doNo, &doRel, &doStat, &flStat, &flPaid, &flNotes); err != nil {
		t.Fatalf("query new shipments columns failed: %v", err)
	}
	if boeID1 != "BOE-M25-1" {
		t.Fatalf("expected SHP-M25-1.boe_id='BOE-M25-1' from latest calculation, got %q", boeID1)
	}
	if doStat != "PENDING" || flStat != "PENDING" {
		t.Fatalf("unexpected shipment defaults: do_status=%q freight_liner_charge_status=%q", doStat, flStat)
	}

	// At most one active shipment claims BOE-M25-1
	var claimCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM shipments WHERE boe_id = 'BOE-M25-1' AND deleted_at IS NULL`).Scan(&claimCount); err != nil || claimCount != 1 {
		t.Fatalf("expected exactly 1 active shipment claiming BOE-M25-1, got %d (err=%v)", claimCount, err)
	}
	var boeID3 string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(boe_id, '') FROM shipments WHERE id = 'SHP-M25-3'`).Scan(&boeID3); err != nil || boeID3 != "BOE-M25-2" {
		t.Fatalf("expected SHP-M25-3.boe_id='BOE-M25-2', got %q (err=%v)", boeID3, err)
	}

	// Verify idx_shipments_active_boe_id uniqueness on active rows, while soft-deleted rows are allowed
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, boe_id)
		VALUES ('SHP-M25-DUP-ACTIVE', 'SUP-M25', 'INV-DUP-1', '2026-11-11', 'Parts', 100, 'USD', 'FOB', 'BOE-M25-1')
	`); err == nil {
		t.Fatalf("expected active duplicate boe_id insert to fail unique index idx_shipments_active_boe_id")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, boe_id, deleted_at, deleted_by)
		VALUES ('SHP-M25-DUP-DEL', 'SUP-M25', 'INV-DUP-2', '2026-11-11', 'Parts', 100, 'USD', 'FOB', 'BOE-M25-1', '2026-11-12', 'admin')
	`); err != nil {
		t.Fatalf("expected soft-deleted shipment with duplicate boe_id to succeed, got: %v", err)
	}

	// Verify boe_details new columns and backfill
	var stage1, firstDt1, finalDt1, oocDt1, stage2 string
	if err := db.QueryRowContext(ctx, `SELECT boe_stage, first_copy_date, final_copy_date, ooc_date FROM boe_details WHERE id = 'BOE-M25-1'`).
		Scan(&stage1, &firstDt1, &finalDt1, &oocDt1); err != nil {
		t.Fatalf("query boe_details new columns failed: %v", err)
	}
	if stage1 != "FINAL_COPY" {
		t.Fatalf("expected BOE-M25-1 backfilled to FINAL_COPY, got %q", stage1)
	}
	if err := db.QueryRowContext(ctx, `SELECT boe_stage FROM boe_details WHERE id = 'BOE-M25-2'`).Scan(&stage2); err != nil || stage2 != "FIRST_COPY" {
		t.Fatalf("expected BOE-M25-2 to default to FIRST_COPY, got %q (err=%v)", stage2, err)
	}

	// Verify boe_attachments new columns and backfill
	var attBoeID, docCat string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(boe_id, ''), doc_category FROM boe_attachments WHERE id = 'ATT-M25-1'`).
		Scan(&attBoeID, &docCat); err != nil {
		t.Fatalf("query boe_attachments new columns failed: %v", err)
	}
	if attBoeID != "BOE-M25-1" || docCat != "OTHER" {
		t.Fatalf("unexpected boe_attachments backfill: boe_id=%q doc_category=%q", attBoeID, docCat)
	}

	// Verify wizard tables and partial unique index idx_sca_active_workflow_activity
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipment_clearance_workflows (id, shipment_id, current_step_key, overall_status, last_synced_at)
		VALUES ('SCW-M25-1', 'SHP-M25-1', 'boe_first_copy', 'IN_PROGRESS', '2026-11-28 10:00:00')
	`); err != nil {
		t.Fatalf("insert shipment_clearance_workflows failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipment_clearance_activities (id, workflow_id, shipment_id, milestone_key, activity_code, status)
		VALUES ('SCA-M25-1', 'SCW-M25-1', 'SHP-M25-1', 'boe_first_copy', 'BOE_FIRST_COPY', 'COMPLETED')
	`); err != nil {
		t.Fatalf("insert shipment_clearance_activities failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipment_clearance_activities (id, workflow_id, shipment_id, milestone_key, activity_code, status)
		VALUES ('SCA-M25-2', 'SCW-M25-1', 'SHP-M25-1', 'boe_first_copy', 'BOE_FIRST_COPY', 'PENDING')
	`); err == nil {
		t.Fatalf("expected duplicate active (workflow_id, activity_code) to fail idx_sca_active_workflow_activity")
	}
}
