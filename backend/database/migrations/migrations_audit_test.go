package migrations_test

import (
	"context"
	"database/sql"
	"strings"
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

	if res.CurrentVersion != 46 {
		t.Fatalf("expected 46 applied migrations, got %d", res.CurrentVersion)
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

	// Verify exact count: 209 tables, 1 view
	if len(tables) != 209 {
		t.Errorf("expected exactly 209 tables, got %d", len(tables))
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

func TestMigration0027_ContainerItemTrackingAndReportViewParity(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.4.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 27 {
		t.Fatalf("expected at least 27 applied migrations, got %d", res.CurrentVersion)
	}

	// Verify container_id column exists on invoice_line_items
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(invoice_line_items)`)
	if err != nil {
		t.Fatalf("PRAGMA table_info(invoice_line_items) failed: %v", err)
	}
	hasContainerID := false
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			t.Fatalf("scan table_info failed: %v", err)
		}
		if name == "container_id" {
			hasContainerID = true
		}
	}
	rows.Close()
	if !hasContainerID {
		t.Fatalf("expected invoice_line_items to have column container_id")
	}

	// Verify idx_invoice_line_items_container_id index exists
	var idxCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sqlite_schema
		WHERE type = 'index' AND name = 'idx_invoice_line_items_container_id'
	`).Scan(&idxCount); err != nil {
		t.Fatalf("query sqlite_schema for index failed: %v", err)
	}
	if idxCount != 1 {
		t.Fatalf("expected index idx_invoice_line_items_container_id to exist, count=%d", idxCount)
	}

	// Seed 1 supplier, 1 item (PART-SPLIT), 1 shipment (SHP-SPLIT), 2 containers (CONT-1, CONT-2),
	// 1 invoice (INV-SPLIT) with two invoice_line_items rows for PART-SPLIT, and 1 boe_calculations row.
	stmts := []string{
		`INSERT INTO suppliers (id, supplier_name, country, email, is_active)
		 VALUES ('SUP-SPLIT', 'Split Container Supplier', 'DE', 'split@sup.de', 1)`,
		`INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, supplier_id, is_active)
		 VALUES ('ITM-SPLIT', 'PART-SPLIT', 'Split Part', 'PCS', 'USD', 6016.0, '84821010', 'SUP-SPLIT', 1)`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-SPLIT', 'SUP-SPLIT', 'INV-NO-SPLIT', '2026-12-01', 'Parts', 41606656.0, 'USD', 'FOB', 'SEA', 'STANDARD', 'in-transit')`,
		`INSERT INTO shipment_containers (id, shipment_id, container_number)
		 VALUES ('CONT-1', 'SHP-SPLIT', 'MSKU1111111')`,
		`INSERT INTO shipment_containers (id, shipment_id, container_number)
		 VALUES ('CONT-2', 'SHP-SPLIT', 'MSKU2222222')`,
		`INSERT INTO invoices (id, shipment_id, status)
		 VALUES ('INV-SPLIT', 'SHP-SPLIT', 'finalized')`,
		`INSERT INTO invoice_line_items (id, invoice_id, item_id, quantity, unit_price, container_id)
		 VALUES ('ILI-SPLIT-1', 'INV-SPLIT', 'ITM-SPLIT', 3456.0, 6016.0, 'CONT-1')`,
		`INSERT INTO invoice_line_items (id, invoice_id, item_id, quantity, unit_price, container_id)
		 VALUES ('ILI-SPLIT-2', 'INV-SPLIT', 'ITM-SPLIT', 3456.0, 6016.0, 'CONT-2')`,
		`INSERT INTO boe_calculations (id, shipment_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		 VALUES ('CALC-SPLIT', 'SHP-SPLIT', 'Split Container Supplier', 'INV-NO-SPLIT', 'Final', '{}', '[]',
		 '{"exchangeRate": 85.0, "interest": 0.0, "items": [{"partNumber": "PART-SPLIT", "description": "Split Part", "itemValueInr": 45000.0, "assessableValue": 50000.0, "bcdValue": 1000.0, "swsValue": 100.0, "igstValue": 0.0}]}')`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed statement failed (%s): %v", stmt, err)
		}
	}

	var rowCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM report_view WHERE invoice_no = 'INV-NO-SPLIT'`).Scan(&rowCount); err != nil {
		t.Fatalf("count report_view rows failed: %v", err)
	}
	if rowCount != 1 {
		t.Fatalf("expected exactly 1 aggregated row in report_view for split item, got %d", rowCount)
	}

	var qty, unitPrice, bcdAmount, ldcPerQty float64
	if err := db.QueryRowContext(ctx, `
		SELECT qty, unit_price, bcd_amount, ldc_per_qty
		FROM report_view
		WHERE invoice_no = 'INV-NO-SPLIT'
	`).Scan(&qty, &unitPrice, &bcdAmount, &ldcPerQty); err != nil {
		t.Fatalf("query report_view failed: %v", err)
	}
	if qty != 6912.0 {
		t.Fatalf("expected aggregated qty 6912.0, got %v", qty)
	}
	if unitPrice != 6016.0 {
		t.Fatalf("expected unit_price 6016.0, got %v", unitPrice)
	}
	if bcdAmount != 1000.0 {
		t.Fatalf("expected non-duplicated bcd_amount 1000.0, got %v", bcdAmount)
	}
	expectedLdc := 6.6696 // ROUND((45000 + 1000 + 100) / 6912.0, 4)
	if ldcPerQty != expectedLdc {
		t.Fatalf("expected ldc_per_qty %v, got %v", expectedLdc, ldcPerQty)
	}
}

func TestMigration0028_GmailAgentSchema(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.5.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 28 {
		t.Fatalf("expected at least 28 applied migrations, got %d", res.CurrentVersion)
	}

	for _, tbl := range []string{"gmail_agent_emails", "gmail_agent_attachments", "gmail_agent_proposals"} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = ?
		`, tbl).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected table %s to exist (count=%d, err=%v)", tbl, count, err)
		}
	}

	for _, idx := range []string{
		"idx_gmail_emails_status",
		"idx_gmail_attachments_email",
		"idx_gmail_proposals_status",
		"idx_gmail_proposals_shipment",
	} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_schema WHERE type = 'index' AND name = ?
		`, idx).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected index %s to exist (count=%d, err=%v)", idx, count, err)
		}
	}

	// Insert email and verify UNIQUE(gmail_message_id)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, processing_status, created_at, updated_at)
		VALUES ('EML-1', 'msg-001', 'Fwd: Pre-Alert INV-1', 'PENDING_PREP', '2026-12-03T05:00:00Z', '2026-12-03T05:00:00Z')
	`); err != nil {
		t.Fatalf("insert gmail_agent_emails failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_emails (id, gmail_message_id, subject)
		VALUES ('EML-2', 'msg-001', 'Duplicate message id')
	`); err == nil {
		t.Fatalf("expected duplicate gmail_message_id insert to fail")
	}

	// Insert attachment linked to email
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_attachments (id, email_id, filename, mime_type, size_bytes, encrypted_payload, prep_status, created_at)
		VALUES ('ATT-1', 'EML-1', 'invoice.pdf', 'application/pdf', 128, X'010203', 'PENDING', '2026-12-03T05:00:00Z')
	`); err != nil {
		t.Fatalf("insert gmail_agent_attachments failed: %v", err)
	}

	// Insert proposal and verify UNIQUE(email_id) enforcement (1 email = 1 proposal)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_proposals (id, email_id, proposal_action, doc_category, extracted_json, approval_status, created_at, updated_at)
		VALUES ('PROP-1', 'EML-1', 'CREATE_SHIPMENT', 'PRE_ALERT', '{}', 'PENDING_REVIEW', '2026-12-03T05:00:00Z', '2026-12-03T05:00:00Z')
	`); err != nil {
		t.Fatalf("insert gmail_agent_proposals failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_proposals (id, email_id, proposal_action, doc_category, extracted_json, approval_status, created_at, updated_at)
		VALUES ('PROP-2', 'EML-1', 'UPDATE_SHIPMENT', 'BL_DETAILS', '{}', 'PENDING_REVIEW', '2026-12-03T05:01:00Z', '2026-12-03T05:01:00Z')
	`); err == nil {
		t.Fatalf("expected duplicate email_id in gmail_agent_proposals to fail UNIQUE constraint")
	}

	// Verify ON DELETE CASCADE from gmail_agent_emails
	if _, err := db.ExecContext(ctx, `DELETE FROM gmail_agent_emails WHERE id = 'EML-1'`); err != nil {
		t.Fatalf("delete gmail_agent_emails failed: %v", err)
	}
	var attCount, propCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gmail_agent_attachments WHERE email_id = 'EML-1'`).Scan(&attCount); err != nil || attCount != 0 {
		t.Fatalf("expected cascaded attachment delete, got count=%d err=%v", attCount, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gmail_agent_proposals WHERE email_id = 'EML-1'`).Scan(&propCount); err != nil || propCount != 0 {
		t.Fatalf("expected cascaded proposal delete, got count=%d err=%v", propCount, err)
	}
}

func TestMigration0029_WorkflowFixFirstHardening(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.5.1", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 29 {
		t.Fatalf("expected at least 29 applied migrations, got %d", res.CurrentVersion)
	}

	// Verify shipments.updated_at column exists
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(shipments)`)
	if err != nil {
		t.Fatalf("PRAGMA table_info(shipments): %v", err)
	}
	hasUpdatedAt := false
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			t.Fatalf("scan table_info: %v", err)
		}
		if name == "updated_at" {
			hasUpdatedAt = true
		}
	}
	rows.Close()
	if !hasUpdatedAt {
		t.Fatalf("expected shipments.updated_at column to exist after migration 0029")
	}

	// Verify rule-auto-assign-load-balance is disabled in workflow_decision_rules and deployed env-prod version
	var enabled int
	if err := db.QueryRowContext(ctx, `SELECT enabled FROM workflow_decision_rules WHERE rule_id = 'rule-auto-assign-load-balance'`).Scan(&enabled); err != nil {
		t.Fatalf("query rule-auto-assign-load-balance: %v", err)
	}
	if enabled != 0 {
		t.Fatalf("expected rule-auto-assign-load-balance enabled=0, got %d", enabled)
	}

	var deployedVer string
	if err := db.QueryRowContext(ctx, `
		SELECT version_id FROM workflow_environment_deployment_log
		WHERE tenant_id = 'tenant-default' AND environment_id = 'env-prod' AND rule_id = 'rule-auto-assign-load-balance' AND status = 'DEPLOYED'
	`).Scan(&deployedVer); err != nil || deployedVer != "rule-auto-assign-load-balance-v-m0029" {
		t.Fatalf("expected m0029 version deployed in env-prod, got %q err=%v", deployedVer, err)
	}
}

func TestMigration0030_OpenCoverInsuranceSchema(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.11.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 30 {
		t.Fatalf("expected at least version 30, got %d", res.CurrentVersion)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='shipment_insurance_intimations'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected shipment_insurance_intimations table to exist, count=%d err=%v", count, err)
	}
	var idxCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='index' AND name='idx_sii_overdue'`).Scan(&idxCount); err != nil || idxCount != 1 {
		t.Fatalf("expected idx_sii_overdue index to exist, count=%d err=%v", idxCount, err)
	}

	// Verify FK, CHECK, UNIQUE(shipment_id), and ON DELETE CASCADE constraints.
	if _, err := db.ExecContext(ctx, `INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-INS', 'Ins Supplier', 'DE', 'ins@sup.de', 1)`); err != nil {
		t.Fatalf("seed supplier failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		VALUES ('SHP-INS', 'SUP-INS', 'INV-INS-1', '2026-12-11', 'Parts', 1000, 'USD', 'FOB', 'SEA', 'STANDARD', 'in-transit')
	`); err != nil {
		t.Fatalf("seed shipment failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipment_insurance_intimations (id, shipment_id, incoterm, decision)
		VALUES ('SII-BAD', 'SHP-INS', 'FOB', 'INVALID_DECISION')
	`); err == nil {
		t.Fatalf("expected invalid decision CHECK constraint to fail")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipment_insurance_intimations (id, shipment_id, incoterm, decision)
		VALUES ('SII-1', 'SHP-INS', 'FOB', 'APPLY')
	`); err != nil {
		t.Fatalf("insert shipment_insurance_intimations failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipment_insurance_intimations (id, shipment_id, incoterm, decision)
		VALUES ('SII-DUP', 'SHP-INS', 'FOB', 'PENDING')
	`); err == nil {
		t.Fatalf("expected duplicate shipment_id UNIQUE constraint to fail")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM shipments WHERE id = 'SHP-INS'`); err != nil {
		t.Fatalf("delete shipment failed: %v", err)
	}
	var remaining int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM shipment_insurance_intimations WHERE id = 'SII-1'`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("expected ON DELETE CASCADE to remove SII-1, remaining=%d err=%v", remaining, err)
	}
}

func TestMigration0035_ExpenseConditionsAndProviderStateBackfill(t *testing.T) {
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
	var pre35 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 34 {
			pre35 = append(pre35, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.16.0", pre35, nil); err != nil {
		t.Fatalf("apply migrations 1..34: %v", err)
	}

	// Seed pre-0035 service providers with free-text states needing normalization and one without GSTIN.
	seedStmts := []string{
		`INSERT INTO service_providers (id, name, gstin, state) VALUES ('SP-35-DL', 'CU Global Logistics Private Limited', '07AAJCC7180M1Z5', 'South West Delhi')`,
		`INSERT INTO service_providers (id, name, gstin, state) VALUES ('SP-35-TN', 'MANTHRA SHIPPING', '33ANGPK4730Q1ZP', 'Tamilnadu')`,
		`INSERT INTO service_providers (id, name, gstin, state) VALUES ('SP-35-NO-GST', 'Overseas Forwarder', NULL, 'Karnataka')`,
		`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-35', 'M35 Sup', 'JP', 'm35@sup.jp', 1)`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-35', 'SUP-35', 'INV-35', '2026-12-19', 'Parts', 1000, 'USD', 'EXW', 'SEA', 'LCL', 'in-transit')`,
		`INSERT INTO expense_types (id, name) VALUES ('ET-35', 'LCL Charges')`,
	}
	for _, stmt := range seedStmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed statement failed (%s): %v", stmt, err)
		}
	}

	res, err := migrations.Run(ctx, db, "2.17.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0035) failed: %v", err)
	}
	if res.CurrentVersion < 35 || res.AppliedCount < 1 {
		t.Fatalf("expected CurrentVersion>=35 and AppliedCount>=1, got %+v", res)
	}

	// Assert exempt incoterms contains DDP and DAP.
	for _, inc := range []string{"DDP", "DAP"} {
		var cnt int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM expense_check_exempt_incoterms WHERE incoterm = ?`, inc).Scan(&cnt); err != nil || cnt != 1 {
			t.Fatalf("expected expense_check_exempt_incoterms to contain %s (cnt=%d, err=%v)", inc, cnt, err)
		}
	}

	// Assert provider states normalized from GSTIN prefix and gst_treatment defaulted to AUTO.
	checkProvider := func(id, wantState, wantTreatment string) {
		t.Helper()
		var state, treatment string
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(state,''), gst_treatment FROM service_providers WHERE id = ?`, id).Scan(&state, &treatment); err != nil {
			t.Fatalf("query service_provider %s: %v", id, err)
		}
		if state != wantState || treatment != wantTreatment {
			t.Fatalf("provider %s: got state=%q gst_treatment=%q, want state=%q gst_treatment=%q", id, state, treatment, wantState, wantTreatment)
		}
	}
	checkProvider("SP-35-DL", "Delhi", "AUTO")
	checkProvider("SP-35-TN", "Tamil Nadu", "AUTO")
	checkProvider("SP-35-NO-GST", "Karnataka", "AUTO")

	// Assert previous free-text states were captured in audit_logs before backfill.
	checkAudit := func(rowID, wantBeforeState, wantAfterState string) {
		t.Helper()
		var tableNameCamel, action, userID, beforeJSON, afterJSON, createdAt string
		if err := db.QueryRowContext(ctx, `
			SELECT COALESCE("tableName", ''), action, COALESCE(user_id, ''),
			       COALESCE(before_json, ''), COALESCE(after_json, ''), COALESCE(created_at, '')
			FROM audit_logs
			WHERE table_name = 'service_providers' AND row_id = ? AND user_id = 'migration:0035'
			ORDER BY id DESC LIMIT 1`, rowID,
		).Scan(&tableNameCamel, &action, &userID, &beforeJSON, &afterJSON, &createdAt); err != nil {
			t.Fatalf("query audit_logs for %s: %v", rowID, err)
		}
		if tableNameCamel != "service_providers" || action != "UPDATE" || userID != "migration:0035" || createdAt == "" {
			t.Fatalf("unexpected audit_logs metadata for %s: tableName=%q action=%q user_id=%q created_at=%q", rowID, tableNameCamel, action, userID, createdAt)
		}
		if !strings.Contains(beforeJSON, wantBeforeState) {
			t.Fatalf("expected audit_logs.before_json for %s to contain %q, got %s", rowID, wantBeforeState, beforeJSON)
		}
		if !strings.Contains(afterJSON, wantAfterState) {
			t.Fatalf("expected audit_logs.after_json for %s to contain %q, got %s", rowID, wantAfterState, afterJSON)
		}
	}
	checkAudit("SP-35-DL", "South West Delhi", "Delhi")
	checkAudit("SP-35-TN", "Tamilnadu", "Tamil Nadu")
	var noGSTAuditCnt int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs WHERE table_name = 'service_providers' AND row_id = 'SP-35-NO-GST' AND user_id = 'migration:0035'`).Scan(&noGSTAuditCnt); err != nil || noGSTAuditCnt != 0 {
		t.Fatalf("expected 0 migration:0035 audit rows for SP-35-NO-GST, got %d (err=%v)", noGSTAuditCnt, err)
	}

	// Assert CHECK constraints and partial unique indexes on new tables/columns.
	if _, err := db.ExecContext(ctx, `UPDATE service_providers SET gst_treatment = 'INVALID' WHERE id = 'SP-35-DL'`); err == nil {
		t.Fatalf("expected CHECK constraint to reject invalid gst_treatment")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO expense_condition_rules (id, cargo_category, incoterm, expense_type_id) VALUES ('ECR-BAD', 'SEA', 'EXW', 'ET-35')`); err == nil {
		t.Fatalf("expected CHECK constraint to reject cargo_category='SEA'")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO expense_condition_rules (id, cargo_category, incoterm, expense_type_id, default_service_provider_id) VALUES ('ECR-1', 'LCL', 'EXW', 'ET-35', 'SP-35-TN')`); err != nil {
		t.Fatalf("insert expense_condition_rules failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO expense_condition_rules (id, cargo_category, incoterm, expense_type_id) VALUES ('ECR-DUP', 'LCL', 'exw', 'ET-35')`); err == nil {
		t.Fatalf("expected idx_ecr_active_unique to reject case-insensitive duplicate active rule")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO shipment_expense_waivers (id, shipment_id, expense_type_id, reason, waived_by) VALUES ('SEW-1', 'SHP-35', 'ET-35', 'Direct delivery', 'admin')`); err != nil {
		t.Fatalf("insert shipment_expense_waivers failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO shipment_expense_waivers (id, shipment_id, expense_type_id, reason, waived_by) VALUES ('SEW-DUP', 'SHP-35', 'ET-35', 'Duplicate', 'admin')`); err == nil {
		t.Fatalf("expected idx_sew_active to reject duplicate active waiver")
	}
}

func TestMigration0036_AIUsageLedger(t *testing.T) {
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
	var pre36 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 35 {
			pre36 = append(pre36, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.18.1", pre36, nil); err != nil {
		t.Fatalf("apply migrations 1..35: %v", err)
	}

	res, err := migrations.Run(ctx, db, "2.19.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0036) failed: %v", err)
	}
	if res.CurrentVersion < 36 || res.AppliedCount < 1 {
		t.Fatalf("expected CurrentVersion>=36 and AppliedCount>=1, got %+v", res)
	}

	// Verify table accepts valid status values.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO ai_usage_ledger (id, user_id, feature_tag, provider, model, prompt_tokens, completion_tokens, latency_ms, status)
		VALUES ('AIU-1', 'admin', 'extract_invoice', 'openai', 'gpt-4o-mini', 120, 45, 850, 'SUCCESS')
	`); err != nil {
		t.Fatalf("insert valid ai_usage_ledger row failed: %v", err)
	}

	// Verify CHECK constraint rejects invalid status.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO ai_usage_ledger (id, user_id, feature_tag, provider, model, status)
		VALUES ('AIU-BAD', 'admin', 'extract_invoice', 'openai', 'gpt-4o-mini', 'INVALID')
	`); err == nil {
		t.Fatalf("expected CHECK constraint to reject invalid status in ai_usage_ledger")
	}

	// Verify required indexes exist.
	for _, idxName := range []string{"idx_ai_usage_created", "idx_ai_usage_provider_day"} {
		var cnt int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='index' AND name=?`, idxName).Scan(&cnt); err != nil || cnt != 1 {
			t.Fatalf("expected index %s to exist (cnt=%d, err=%v)", idxName, cnt, err)
		}
	}
}

func TestMigration0037_TallyAIAutopilot(t *testing.T) {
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
	var pre37 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 36 {
			pre37 = append(pre37, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.19.0", pre37, nil); err != nil {
		t.Fatalf("apply migrations 1..36: %v", err)
	}

	res, err := migrations.Run(ctx, db, "2.20.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0037) failed: %v", err)
	}
	if res.CurrentVersion < 37 || res.AppliedCount < 1 {
		t.Fatalf("expected CurrentVersion>=37 and AppliedCount>=1, got %+v", res)
	}

	var strictDefault int
	if err := db.QueryRowContext(ctx, `SELECT ai_firewall_strict_block FROM tally_settings WHERE id = 1`).Scan(&strictDefault); err != nil {
		t.Fatalf("read ai_firewall_strict_block default: %v", err)
	}
	if strictDefault != 0 {
		t.Fatalf("expected ai_firewall_strict_block default 0, got %d", strictDefault)
	}
	if _, err := db.ExecContext(ctx, `UPDATE tally_settings SET ai_firewall_strict_block = 2 WHERE id = 1`); err == nil {
		t.Fatalf("expected CHECK constraint to reject ai_firewall_strict_block=2")
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_ai_mapping_suggestions (id, mapping_kind, source_entity_id, suggested_ledger, confidence, source_engine, status)
		VALUES ('TAM-1', 'SUPPLIER', 'SUP-1', 'Acme Ledger', 0.95, 'DETERMINISTIC', 'PENDING')
	`); err != nil {
		t.Fatalf("insert valid tally_ai_mapping_suggestions row failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_ai_mapping_suggestions (id, mapping_kind, source_entity_id, suggested_ledger)
		VALUES ('TAM-BAD', 'UNKNOWN_KIND', 'SUP-1', 'Acme Ledger')
	`); err == nil {
		t.Fatalf("expected CHECK constraint on mapping_kind")
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_ai_audit_runs (id, target_kind, target_id, entry_kind, cache_key, source_hash, risk_level)
		VALUES ('TAR-1', 'EXPENSE_VOUCHER', 'EINV-1', 'EXPENSE_BILL', 'ck1', 'sh1', 'WARN')
	`); err != nil {
		t.Fatalf("insert valid tally_ai_audit_runs row failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_ai_audit_findings (id, audit_run_id, rule_code, severity, source_engine, title, detail)
		VALUES ('TAF-1', 'TAR-1', 'FUZZY_DUP_INVOICE', 'WARN', 'DETERMINISTIC', 'Possible duplicate', 'Matches INV-1')
	`); err != nil {
		t.Fatalf("insert valid tally_ai_audit_findings row failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_ai_audit_findings (id, audit_run_id, rule_code, severity, source_engine, title, detail)
		VALUES ('TAF-BAD', 'TAR-1', 'R1', 'CRITICAL', 'AI', 'Bad', 'Bad')
	`); err == nil {
		t.Fatalf("expected CHECK constraint on severity")
	}

	for _, idxName := range []string{"idx_tally_ai_map_status", "idx_tally_ai_audit_target", "idx_tally_ai_audit_cache", "idx_tally_ai_findings_run"} {
		var cnt int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='index' AND name=?`, idxName).Scan(&cnt); err != nil || cnt != 1 {
			t.Fatalf("expected index %s to exist (cnt=%d, err=%v)", idxName, cnt, err)
		}
	}
}

func TestMigration0038_AICopilotChat(t *testing.T) {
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
	var pre38 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 37 {
			pre38 = append(pre38, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.20.0", pre38, nil); err != nil {
		t.Fatalf("apply migrations 1..37: %v", err)
	}

	res, err := migrations.Run(ctx, db, "2.21.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0038) failed: %v", err)
	}
	if res.CurrentVersion < 38 || res.AppliedCount < 1 {
		t.Fatalf("expected CurrentVersion>=38 and AppliedCount>=1, got %+v", res)
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO ai_conversations (id, user_id, title, pinned) VALUES ('conv-1', 'admin', 'Duty forecast', 1)`); err != nil {
		t.Fatalf("insert ai_conversations: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ai_conversations (id, user_id, title, pinned) VALUES ('conv-bad', 'admin', 'Bad', 2)`); err == nil {
		t.Fatalf("expected CHECK constraint on pinned")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ai_messages (id, conversation_id, role, content_markdown) VALUES ('msg-1', 'conv-1', 'user', 'Hello')`); err != nil {
		t.Fatalf("insert ai_messages: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ai_messages (id, conversation_id, role, content_markdown) VALUES ('msg-bad', 'conv-1', 'system', 'Bad')`); err == nil {
		t.Fatalf("expected CHECK constraint on role")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM ai_conversations WHERE id = 'conv-1'`); err != nil {
		t.Fatalf("delete ai_conversations: %v", err)
	}
	var msgCnt int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_messages WHERE conversation_id = 'conv-1'`).Scan(&msgCnt); err != nil || msgCnt != 0 {
		t.Fatalf("expected ON DELETE CASCADE to clear ai_messages, got %d (err=%v)", msgCnt, err)
	}
	for _, idxName := range []string{"idx_ai_conv_user", "idx_ai_msg_conv"} {
		var cnt int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='index' AND name=?`, idxName).Scan(&cnt); err != nil || cnt != 1 {
			t.Fatalf("expected index %s to exist (cnt=%d, err=%v)", idxName, cnt, err)
		}
	}
}

func TestMigration0039_GmailV2AndVendorMemory(t *testing.T) {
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
	var pre39 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 38 {
			pre39 = append(pre39, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.21.0", pre39, nil); err != nil {
		t.Fatalf("apply migrations 1..38: %v", err)
	}

	// Seed an existing v38 email + proposal row to verify preservation across table rebuild.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_emails (id, gmail_message_id, subject, processing_status)
		VALUES ('EML-39', 'msg-39', 'Mixed Bundle BOE + CHA', 'PROCESSED')
	`); err != nil {
		t.Fatalf("seed v38 email: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_proposals (id, email_id, proposal_action, doc_category, extracted_json, approval_status)
		VALUES ('PRP-39-1', 'EML-39', 'CREATE_SHIPMENT', 'PRE_ALERT', '{}', 'PENDING_REVIEW')
	`); err != nil {
		t.Fatalf("seed v38 proposal: %v", err)
	}

	res, err := migrations.Run(ctx, db, "2.22.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0039) failed: %v", err)
	}
	if res.CurrentVersion < 39 || res.AppliedCount < 1 {
		t.Fatalf("expected CurrentVersion>=39 and AppliedCount>=1, got %+v", res)
	}

	// Verify existing row preserved with proposal_seq = 1 and source_attachment_key = 'EMAIL_SHIPMENT'.
	var seq int
	var key string
	if err := db.QueryRowContext(ctx, `SELECT proposal_seq, source_attachment_key FROM gmail_agent_proposals WHERE id = 'PRP-39-1'`).Scan(&seq, &key); err != nil || seq != 1 || key != "EMAIL_SHIPMENT" {
		t.Fatalf("expected preserved proposal_seq=1 key='EMAIL_SHIPMENT', got %d %q (err=%v)", seq, key, err)
	}

	// Sibling proposal with distinct source_attachment_key and new enum values MUST succeed.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_proposals (id, email_id, proposal_seq, source_attachment_key, proposal_action, doc_category, extracted_json, approval_status)
		VALUES ('PRP-39-2', 'EML-39', 2, 'ATT-CHA-1', 'STAGE_EXPENSE_BILL', 'CHA_BILL', '{}', 'PENDING_REVIEW')
	`); err != nil {
		t.Fatalf("insert sibling proposal failed: %v", err)
	}

	// Duplicate (email_id, source_attachment_key='ATT-CHA-1') MUST fail UNIQUE constraint.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO gmail_agent_proposals (id, email_id, proposal_seq, source_attachment_key, proposal_action, doc_category, extracted_json, approval_status)
		VALUES ('PRP-39-DUP', 'EML-39', 3, 'ATT-CHA-1', 'STAGE_BOE', 'BOE_COPY', '{}', 'PENDING_REVIEW')
	`); err == nil {
		t.Fatalf("expected duplicate (email_id, source_attachment_key) to fail UNIQUE constraint")
	}

	// Duplicate vendor profile & rule UNIQUE indexes must reject races.
	if _, err := db.ExecContext(ctx, `INSERT INTO ai_vendor_profiles (id, entity_kind, entity_id, display_name) VALUES ('vp1', 'SERVICE_PROVIDER', 'sp1', 'CHA A')`); err != nil {
		t.Fatalf("insert vendor profile: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ai_vendor_profiles (id, entity_kind, entity_id, display_name) VALUES ('vp2', 'SERVICE_PROVIDER', 'sp1', 'CHA A Dup')`); err == nil {
		t.Fatalf("expected duplicate vendor profile entity_id to fail UNIQUE index")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ai_vendor_rules (id, vendor_profile_id, rule_type, source_pattern, target_value) VALUES ('vr1', 'vp1', 'EXPENSE_TYPE_ALIAS', 'Agcy Chgs', 'CHA Clearing')`); err != nil {
		t.Fatalf("insert vendor rule: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ai_vendor_rules (id, vendor_profile_id, rule_type, source_pattern, target_value) VALUES ('vr2', 'vp1', 'EXPENSE_TYPE_ALIAS', 'agcy chgs', 'Agency Charges')`); err == nil {
		t.Fatalf("expected case-insensitive duplicate vendor rule to fail UNIQUE index")
	}

	// OBSOLETE status must be accepted.
	if _, err := db.ExecContext(ctx, `UPDATE gmail_agent_proposals SET approval_status = 'OBSOLETE' WHERE id = 'PRP-39-2'`); err != nil {
		t.Fatalf("expected OBSOLETE status to be allowed: %v", err)
	}

	// Vendor memory tables must exist and pass FK check.
	for _, tbl := range []string{"ai_vendor_profiles", "ai_vendor_rules", "ai_correction_events"} {
		var cnt int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name=?`, tbl).Scan(&cnt); err != nil || cnt != 1 {
			t.Fatalf("expected table %s to exist (cnt=%d, err=%v)", tbl, cnt, err)
		}
	}
	var fkIssues int
	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("foreign_key_check failed: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		fkIssues++
	}
	if fkIssues != 0 {
		t.Fatalf("expected 0 foreign key issues after 0039 rebuild, got %d", fkIssues)
	}
}

func TestMigration0040_TallySafetyCheckToggles(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.23.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 40 || res.AppliedCount < 1 {
		t.Fatalf("expected CurrentVersion>=40 and AppliedCount>=1, got %+v", res)
	}

	var dupEnabled, aiEnabled int
	if err := db.QueryRowContext(ctx, `
		SELECT live_duplicate_check_enabled, ai_firewall_enabled
		FROM tally_settings WHERE id = 1
	`).Scan(&dupEnabled, &aiEnabled); err != nil {
		t.Fatalf("read safety check toggles default: %v", err)
	}
	if dupEnabled != 1 || aiEnabled != 1 {
		t.Fatalf("expected live_duplicate_check_enabled=1 and ai_firewall_enabled=1 by default, got (%d, %d)", dupEnabled, aiEnabled)
	}

	if _, err := db.ExecContext(ctx, `UPDATE tally_settings SET live_duplicate_check_enabled = 2 WHERE id = 1`); err == nil {
		t.Fatalf("expected CHECK constraint to reject live_duplicate_check_enabled=2")
	}
	if _, err := db.ExecContext(ctx, `UPDATE tally_settings SET ai_firewall_enabled = 2 WHERE id = 1`); err == nil {
		t.Fatalf("expected CHECK constraint to reject ai_firewall_enabled=2")
	}
}

func TestMigration0041_ShipmentReportDescriptionColumn(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.24.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 41 {
		t.Fatalf("expected CurrentVersion>=41, got %+v", res)
	}

	rows, err := db.QueryContext(ctx, `PRAGMA table_info(shipments)`)
	if err != nil {
		t.Fatalf("PRAGMA table_info(shipments): %v", err)
	}
	defer rows.Close()

	found := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			t.Fatalf("scan table_info: %v", err)
		}
		if name == "report_description" {
			found = true
			if strings.ToUpper(colType) != "TEXT" {
				t.Fatalf("expected report_description type TEXT, got %q", colType)
			}
			if notNull != 0 {
				t.Fatalf("expected report_description to be nullable (notnull=0), got %d", notNull)
			}
		}
	}
	if !found {
		t.Fatalf("expected report_description column on shipments table")
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-M41', 'Test Sup', 'KR', 't@sup.kr', 1)`); err != nil {
		t.Fatalf("insert supplier: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm)
		VALUES ('SHP-M41', 'SUP-M41', 'INV-M41', '2026-09-01', 'General', 1000, 'USD', 'CIF')
	`); err != nil {
		t.Fatalf("insert shipment without report_description: %v", err)
	}
	var desc sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT report_description FROM shipments WHERE id = 'SHP-M41'`).Scan(&desc); err != nil {
		t.Fatalf("select report_description: %v", err)
	}
	if desc.Valid {
		t.Fatalf("expected NULL report_description by default, got %q", desc.String)
	}
}

func TestMigration0042_ShipmentPaymentReportExcludedColumn(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.24.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 42 {
		t.Fatalf("expected CurrentVersion>=42, got %+v", res)
	}

	rows, err := db.QueryContext(ctx, `PRAGMA table_info(shipments)`)
	if err != nil {
		t.Fatalf("PRAGMA table_info(shipments): %v", err)
	}
	defer rows.Close()

	found := false
	for rows.Next() {
		var cid, notNull, pk int
		var name, colType string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			t.Fatalf("scan table_info: %v", err)
		}
		if name == "payment_report_excluded" {
			found = true
			if strings.ToUpper(colType) != "INTEGER" {
				t.Fatalf("expected payment_report_excluded type INTEGER, got %q", colType)
			}
			if notNull != 0 {
				t.Fatalf("expected payment_report_excluded to be nullable, got notnull=%d", notNull)
			}
		}
	}
	if !found {
		t.Fatalf("expected payment_report_excluded column on shipments table")
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-M42', 'Test Sup 42', 'KR', 't42@sup.kr', 1)`); err != nil {
		t.Fatalf("insert supplier: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm)
		VALUES ('SHP-M42', 'SUP-M42', 'INV-M42', '2026-09-01', 'Sample', 100, 'USD', 'CIF')
	`); err != nil {
		t.Fatalf("insert shipment: %v", err)
	}
	var excl sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT payment_report_excluded FROM shipments WHERE id = 'SHP-M42'`).Scan(&excl); err != nil {
		t.Fatalf("select payment_report_excluded: %v", err)
	}
	if excl.Valid {
		t.Fatalf("expected NULL payment_report_excluded by default, got %d", excl.Int64)
	}

	if _, err := db.ExecContext(ctx, `UPDATE shipments SET payment_report_excluded = 1 WHERE id = 'SHP-M42'`); err != nil {
		t.Fatalf("expected payment_report_excluded=1 to succeed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE shipments SET payment_report_excluded = 0 WHERE id = 'SHP-M42'`); err != nil {
		t.Fatalf("expected payment_report_excluded=0 to succeed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE shipments SET payment_report_excluded = 2 WHERE id = 'SHP-M42'`); err == nil {
		t.Fatalf("expected CHECK constraint to reject payment_report_excluded=2")
	}
}

func TestMigration0043_PaymentsRebuildAndTables(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	allMigs, err := migrations.LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded failed: %v", err)
	}
	var pre43 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 42 {
			pre43 = append(pre43, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.24.0", pre43, nil); err != nil {
		t.Fatalf("apply migrations 1..42: %v", err)
	}

	// Seed supplier, legacy payments (USD with fx=1.0, USD with fx=85.0, INR with fx=1.0), and an allocation
	stmts := []string{
		`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-M43', 'Test Sup 43', 'KR', 't43@sup.kr', 1)`,
		`INSERT INTO payments (id, voucher_number, payment_date, supplier_id, payment_type, payment_mode, currency, exchange_rate, total_amount, status, created_by)
		 VALUES ('PAY-M43-LEGACY', 'PAY-2026-0001', '2026-11-01', 'SUP-M43', 'SINGLE_INVOICE', 'TT', 'USD', 1.0, 1000.0, 'PROCESSED', 'admin')`,
		`INSERT INTO payments (id, voucher_number, payment_date, supplier_id, payment_type, payment_mode, currency, exchange_rate, total_amount, status, created_by)
		 VALUES ('PAY-M43-FX', 'PAY-2026-0002', '2026-11-02', 'SUP-M43', 'SINGLE_INVOICE', 'TT', 'USD', 85.0, 1000.0, 'PROCESSED', 'admin')`,
		`INSERT INTO payments (id, voucher_number, payment_date, supplier_id, payment_type, payment_mode, currency, exchange_rate, total_amount, status, created_by)
		 VALUES ('PAY-M43-INR', 'PAY-2026-0003', '2026-11-03', 'SUP-M43', 'SINGLE_INVOICE', 'RTGS', 'INR', 1.0, 50000.0, 'PROCESSED', 'admin')`,
		`INSERT INTO payment_allocations (id, payment_id, gross_amount, advance_adjusted, deductions, net_paid_amount)
		 VALUES ('ALLOC-M43-1', 'PAY-M43-LEGACY', 1000.0, 0.0, 0.0, 1000.0)`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed statement failed (%s): %v", stmt, err)
		}
	}

	res, err := migrations.Run(ctx, db, "2.25.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0043) failed: %v", err)
	}
	if res.CurrentVersion < 43 {
		t.Fatalf("expected CurrentVersion >= 43, got %d", res.CurrentVersion)
	}

	// Verify foreign key integrity
	fkRows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatalf("PRAGMA foreign_key_check failed: %v", err)
	}
	defer fkRows.Close()
	if fkRows.Next() {
		t.Fatalf("expected 0 foreign_key_check violations after 0043")
	}

	// Verify inr_equivalent backfill
	var legacyINR, fxINR, inrINR sql.NullFloat64
	_ = db.QueryRowContext(ctx, `SELECT inr_equivalent FROM payments WHERE id = 'PAY-M43-LEGACY'`).Scan(&legacyINR)
	_ = db.QueryRowContext(ctx, `SELECT inr_equivalent FROM payments WHERE id = 'PAY-M43-FX'`).Scan(&fxINR)
	_ = db.QueryRowContext(ctx, `SELECT inr_equivalent FROM payments WHERE id = 'PAY-M43-INR'`).Scan(&inrINR)

	if legacyINR.Valid {
		t.Fatalf("expected NULL inr_equivalent for legacy non-INR fx=1.0 payment, got %.2f", legacyINR.Float64)
	}
	if !fxINR.Valid || fxINR.Float64 != 85000.0 {
		t.Fatalf("expected inr_equivalent 85000.0 for fx=85.0 payment, got %+v", fxINR)
	}
	if !inrINR.Valid || inrINR.Float64 != 50000.0 {
		t.Fatalf("expected inr_equivalent 50000.0 for INR payment, got %+v", inrINR)
	}

	// Verify ADVANCE_ADJUSTMENT payment_type is accepted
	if _, err := db.ExecContext(ctx, `
		INSERT INTO payments (id, voucher_number, payment_date, supplier_id, payment_type, payment_mode, currency, exchange_rate, total_amount, status)
		VALUES ('PAY-M43-ADJ', 'PAY/26-27/0001', '2026-11-05', 'SUP-M43', 'ADVANCE_ADJUSTMENT', 'WIRE_TRANSFER', 'USD', 85.0, 0.0, 'PROCESSED')
	`); err != nil {
		t.Fatalf("expected ADVANCE_ADJUSTMENT payment_type to succeed: %v", err)
	}
}

func TestMigration0044_PaymentsPhase4Schema(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.26.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0044) failed: %v", err)
	}
	if res.CurrentVersion < 44 {
		t.Fatalf("expected CurrentVersion >= 44, got %d", res.CurrentVersion)
	}

	// Verify shipments FEMA columns
	var hasContractDue, hasBankExt int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('shipments') WHERE name = 'contract_due_date'`).Scan(&hasContractDue)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('shipments') WHERE name = 'bank_extended_due_date'`).Scan(&hasBankExt)
	if hasContractDue != 1 || hasBankExt != 1 {
		t.Fatalf("expected FEMA due date columns on shipments, got contract=%d ext=%d", hasContractDue, hasBankExt)
	}

	// Verify company_bank_accounts.tally_ledger_name
	var hasBankLedger int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('company_bank_accounts') WHERE name = 'tally_ledger_name'`).Scan(&hasBankLedger)
	if hasBankLedger != 1 {
		t.Fatalf("expected tally_ledger_name on company_bank_accounts")
	}

	// Verify tally_settings payment columns
	var hasPaySettings int
	_ = db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM pragma_table_info('tally_settings')
		WHERE name IN ('payment_voucher_type','forex_gain_ledger','forex_loss_ledger','bank_charges_ledger')
	`).Scan(&hasPaySettings)
	if hasPaySettings != 4 {
		t.Fatalf("expected 4 payment columns on tally_settings, got %d", hasPaySettings)
	}

	// Verify tally_payment_logs table & active push unique index
	var hasTable, hasIdx int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='tally_payment_logs'`).Scan(&hasTable)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE type='index' AND name='idx_tally_payment_active_push'`).Scan(&hasIdx)
	if hasTable != 1 || hasIdx != 1 {
		t.Fatalf("expected tally_payment_logs table and idx_tally_payment_active_push index, got table=%d idx=%d", hasTable, hasIdx)
	}
}

func TestMigration0045_BOECalculationsActiveUnique(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	allMigs, err := migrations.LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded failed: %v", err)
	}
	var pre45 []migrations.Migration
	for _, m := range allMigs {
		if m.Version <= 44 {
			pre45 = append(pre45, m)
		}
	}
	if _, err := migrations.RunWithMigrations(ctx, db, "2.26.0", pre45, nil); err != nil {
		t.Fatalf("apply migrations 1..44: %v", err)
	}

	stmts := []string{
		`INSERT INTO suppliers (id, supplier_name, country, email, phone, is_active) VALUES ('SUP-M45', 'M45 Supplier', 'KR', 'm45@sup.kr', '+821234', 1)`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-M45-1', 'SUP-M45', 'INV-M45-1', '2026-12-10', 'Parts', 1000, 'USD', 'CIF', 'SEA', 'STANDARD', 'customs-clearance')`,
		`INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid)
		 VALUES ('BOE-M45-1', 'BE-M45-001', '2026-12-13', 'INMAA4', 100000, 15000, 15000)`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-M45-DUP', 'SHP-M45-1', 'BOE-M45-1', 'M45 Supplier', 'INV-M45-1', 'Reconciled', '{}', '[]', '{}', '2026-12-13 10:00:00')`,
		`INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, created_at)
		 VALUES ('CALC-M45-KEEP', 'SHP-M45-1', 'BOE-M45-1', 'M45 Supplier', 'INV-M45-1', 'Reconciled', '{}', '[]', '{}', '2026-12-14 10:00:00')`,
		`INSERT INTO boe_attachments (id, boe_calculation_id, boe_id, doc_category, file_name, file_path)
		 VALUES ('ATT-M45-1', 'CALC-M45-DUP', 'BOE-M45-1', 'FINAL_COPY', 'boe.pdf', 'boe/CALC-M45-DUP/boe.pdf')`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed statement failed (%s): %v", stmt, err)
		}
	}

	res, err := migrations.Run(ctx, db, "2.27.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0045) failed: %v", err)
	}
	if res.CurrentVersion < 45 || res.AppliedCount < 1 {
		t.Fatalf("expected CurrentVersion>=45 and AppliedCount>=1, got %+v", res)
	}

	var activeCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM boe_calculations WHERE shipment_id = 'SHP-M45-1' AND deleted_at IS NULL`).Scan(&activeCount); err != nil || activeCount != 1 {
		t.Fatalf("expected 1 active calculation for SHP-M45-1, got %d (err=%v)", activeCount, err)
	}

	var deletedBy string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(deleted_by, '') FROM boe_calculations WHERE id = 'CALC-M45-DUP'`).Scan(&deletedBy); err != nil || deletedBy != "migration_0045_dedup" {
		t.Fatalf("expected CALC-M45-DUP deleted_by='migration_0045_dedup', got %q (err=%v)", deletedBy, err)
	}

	var attCalcID string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(boe_calculation_id, '') FROM boe_attachments WHERE id = 'ATT-M45-1'`).Scan(&attCalcID); err != nil || attCalcID != "CALC-M45-KEEP" {
		t.Fatalf("expected attachment re-pointed to CALC-M45-KEEP, got %q (err=%v)", attCalcID, err)
	}

	// Active duplicate insert must fail unique index
	if _, err := db.ExecContext(ctx, `
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('CALC-M45-BAD', 'SHP-M45-1', 'BOE-M45-1', 'M45 Supplier', 'INV-M45-1', 'Reconciled', '{}', '[]', '{}')
	`); err == nil {
		t.Fatalf("expected second active boe_calculations row for SHP-M45-1 to fail unique index")
	}

	// Soft-deleted row for same shipment is allowed
	if _, err := db.ExecContext(ctx, `
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, deleted_at, deleted_by)
		VALUES ('CALC-M45-DEL', 'SHP-M45-1', 'BOE-M45-1', 'M45 Supplier', 'INV-M45-1', 'Reconciled', '{}', '[]', '{}', '2026-12-15', 'admin')
	`); err != nil {
		t.Fatalf("expected soft-deleted row for SHP-M45-1 to succeed, got: %v", err)
	}
}

func TestMigration0046_MonthlyExpenseReportSchema(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.28.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run (0046) failed: %v", err)
	}
	if res.CurrentVersion != 46 {
		t.Fatalf("expected CurrentVersion=46, got %d", res.CurrentVersion)
	}

	// Seed an expense type
	if _, err := db.ExecContext(ctx, `INSERT INTO expense_types (id, name) VALUES ('ET-M46', 'Test Freight')`); err != nil {
		t.Fatalf("insert expense_types: %v", err)
	}

	// Invalid ledger_key must fail CHECK constraint
	if _, err := db.ExecContext(ctx, `
		INSERT INTO monthly_expense_ledger_mappings (expense_type_id, ledger_key, updated_at, updated_by)
		VALUES ('ET-M46', 'INVALID', '2026-11-01T00:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected invalid ledger_key to fail CHECK constraint")
	}

	// Valid mapping succeeds
	if _, err := db.ExecContext(ctx, `
		INSERT INTO monthly_expense_ledger_mappings (expense_type_id, ledger_key, updated_at, updated_by)
		VALUES ('ET-M46', 'AIR_FREIGHT', '2026-11-01T00:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("expected valid ledger mapping insert to succeed: %v", err)
	}

	// Delete protection trigger on expense_types must block deletion
	if _, err := db.ExecContext(ctx, `DELETE FROM expense_types WHERE id = 'ET-M46'`); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY RESTRICTION") {
		t.Fatalf("expected FOREIGN KEY RESTRICTION trigger error on deleting mapped expense_type, got: %v", err)
	}

	// Invalid month=13 must fail CHECK constraint on monthly_expense_period_meta
	if _, err := db.ExecContext(ctx, `
		INSERT INTO monthly_expense_period_meta (year, month, sales_paise, remarks_json, updated_at, updated_by)
		VALUES (2026, 13, 1000, '{}', '2026-11-01T00:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected month=13 to fail CHECK constraint")
	}

	// Valid period meta & export entry succeed
	if _, err := db.ExecContext(ctx, `
		INSERT INTO monthly_expense_period_meta (year, month, sales_paise, remarks_json, updated_at, updated_by)
		VALUES (2026, 11, 49100956100, '{"AIR_FREIGHT":"WTCA demand"}', '2026-11-01T00:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("insert period meta failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO monthly_expense_export_entries (id, year, month, supplier_name, invoice_no, material, forwarder_name, amount_paise, remarks, created_at, updated_at, updated_by)
		VALUES ('EXP-M46-1', 2026, 11, 'INZI Controls', 'EXP-01', 'Samples', 'Movemax', 6416100, '', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("insert export entry failed: %v", err)
	}
}
