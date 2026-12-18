package migrations_test

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/mutecomm/go-sqlcipher/v4"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
)

func TestMigration0032_TallyPrimeIntegrationSchema(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.14.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 32 {
		t.Fatalf("expected at least version 32, got %d", res.CurrentVersion)
	}

	// Verify all 6 Tally tables and 2 indexes exist.
	for _, tbl := range []string{
		"tally_settings",
		"tally_ledger_cache",
		"tally_voucher_type_cache",
		"tally_supplier_mappings",
		"tally_category_mappings",
		"tally_voucher_logs",
	} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = ?
		`, tbl).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected table %s to exist (count=%d, err=%v)", tbl, count, err)
		}
	}

	for _, idx := range []string{
		"idx_tally_active_push",
		"idx_tally_logs_shipment",
	} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_schema WHERE type = 'index' AND name = ?
		`, idx).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected index %s to exist (count=%d, err=%v)", idx, count, err)
		}
	}

	// Verify seeded tally_settings (id=1) defaults.
	var (
		serverURL, invVch, boeVch, defPurchase, igstLedger, dutyLedger, advLedger string
		invRefType, boeRefType                                                    string
		readTimeout, writeTimeout, livePush                                       int
	)
	if err := db.QueryRowContext(ctx, `
		SELECT server_url, invoice_voucher_type, boe_voucher_type, default_purchase_ledger,
		       igst_ledger, customs_duty_ledger, customs_advance_ledger,
		       invoice_supplier_ref_type, boe_advance_ref_type,
		       read_timeout_sec, write_timeout_sec, live_push_enabled
		FROM tally_settings WHERE id = 1
	`).Scan(
		&serverURL, &invVch, &boeVch, &defPurchase,
		&igstLedger, &dutyLedger, &advLedger,
		&invRefType, &boeRefType,
		&readTimeout, &writeTimeout, &livePush,
	); err != nil {
		t.Fatalf("query seeded tally_settings failed: %v", err)
	}
	if serverURL != "http://localhost:9000" ||
		invVch != "Purchase" ||
		boeVch != "Import Purchases" ||
		defPurchase != "Raw Materials - Imported" ||
		igstLedger != "IGST Receivable (IMPORT)" ||
		dutyLedger != "Customs Duty Paid(Raw Matl)" ||
		advLedger != "Customs Duty Advance" ||
		invRefType != "New Ref" ||
		boeRefType != "New Ref" ||
		readTimeout != 10 ||
		writeTimeout != 15 ||
		livePush != 0 {
		t.Fatalf("unexpected tally_settings defaults: url=%q invVch=%q boeVch=%q defPurchase=%q igst=%q duty=%q adv=%q invRef=%q boeRef=%q rt=%d wt=%d live=%d",
			serverURL, invVch, boeVch, defPurchase, igstLedger, dutyLedger, advLedger, invRefType, boeRefType, readTimeout, writeTimeout, livePush)
	}

	// Singleton id=1 enforcement.
	if _, err := db.ExecContext(ctx, `INSERT INTO tally_settings (id) VALUES (2)`); err == nil {
		t.Fatalf("expected CHECK (id = 1) to reject id=2 in tally_settings")
	}

	// COLLATE NOCASE uniqueness on tally_ledger_cache(name).
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at)
		VALUES ('Acme Corp', 'Sundry Creditors', 1, '2026-12-16T10:00:00Z')
	`); err != nil {
		t.Fatalf("insert tally_ledger_cache failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_ledger_cache (name, parent_group, is_billwise_on, synced_at)
		VALUES ('acme corp', 'Sundry Creditors', 1, '2026-12-16T10:00:00Z')
	`); err == nil {
		t.Fatalf("expected COLLATE NOCASE PK on tally_ledger_cache(name) to reject case-duplicate")
	}

	// COLLATE NOCASE uniqueness on tally_category_mappings(goods_category).
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_category_mappings (id, goods_category, tally_purchase_ledger, updated_at, updated_by)
		VALUES ('CAT-1', 'Raw Material', 'Raw Materials - Imported', '2026-12-16T10:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("insert tally_category_mappings failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_category_mappings (id, goods_category, tally_purchase_ledger, updated_at, updated_by)
		VALUES ('CAT-2', 'raw material', 'Raw Materials - Imported', '2026-12-16T10:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected COLLATE NOCASE UNIQUE on tally_category_mappings(goods_category) to reject case-duplicate")
	}

	// Seed supplier and shipment for tally_supplier_mappings & tally_voucher_logs FK tests.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO suppliers (id, supplier_name, country, email, is_active)
		VALUES ('SUP-TALLY-1', 'Tally Test Supplier', 'KR', 'tally@sup.kr', 1)
	`); err != nil {
		t.Fatalf("seed supplier failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		VALUES ('SHP-TALLY-1', 'SUP-TALLY-1', 'INV-TALLY-1', '2026-12-16', 'Raw Material', 10000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered')
	`); err != nil {
		t.Fatalf("seed shipment failed: %v", err)
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_supplier_mappings (id, supplier_id, tally_ledger_name, updated_at, updated_by)
		VALUES ('SM-1', 'SUP-TALLY-1', 'Tally Test Supplier KR', '2026-12-16T10:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("insert tally_supplier_mappings failed: %v", err)
	}

	insertLog := func(id, entryKind, status string) error {
		_, err := db.ExecContext(ctx, `
			INSERT INTO tally_voucher_logs (
				id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
				primary_ref_no, narration, remote_id, status, request_xml, pushed_by, pushed_at
			) VALUES (?, 'SHP-TALLY-1', ?, 'Purchase', '2026-12-16', 100000,
				'INV-TALLY-1/16.12.26', 'Being Raw Material Cleared', ?, ?, '<ENVELOPE/>', 'admin', '2026-12-16T10:00:00Z')
		`, id, entryKind, "IMPMGR-comp-SHP-TALLY-1-"+entryKind, status)
		return err
	}

	// Multiple historical non-active rows ('FAILED', 'XML_EXPORTED', 'RESET') are permitted for same (shipment_id, entry_kind).
	for i, status := range []string{"FAILED", "FAILED", "XML_EXPORTED", "XML_EXPORTED", "RESET", "RESET"} {
		id := "LOG-HIST-" + string(rune('A'+i))
		if err := insertLog(id, "INVOICE", status); err != nil {
			t.Fatalf("expected non-active log status %s to be permitted, got: %v", status, err)
		}
	}

	// Partial unique index idx_tally_active_push enforces at most one active row in ('PUSHING','PUSHED','UNKNOWN','INCIDENT') per (shipment_id, entry_kind).
	activeStatuses := []string{"PUSHING", "PUSHED", "UNKNOWN", "INCIDENT"}
	for idx, firstStatus := range activeStatuses {
		// Use a fresh log row after deleting prior active row for INVOICE to test each combination cleanly.
		if _, err := db.ExecContext(ctx, `DELETE FROM tally_voucher_logs WHERE shipment_id = 'SHP-TALLY-1' AND entry_kind = 'INVOICE' AND status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT')`); err != nil {
			t.Fatalf("cleanup active log failed: %v", err)
		}
		if err := insertLog("LOG-ACT-"+firstStatus, "INVOICE", firstStatus); err != nil {
			t.Fatalf("insert active log (%s) failed: %v", firstStatus, err)
		}
		for _, secondStatus := range activeStatuses {
			dupID := "LOG-DUP-" + firstStatus + "-" + secondStatus + "-" + string(rune('0'+idx))
			if err := insertLog(dupID, "INVOICE", secondStatus); err == nil {
				t.Fatalf("expected idx_tally_active_push to block (%s -> %s) on same (shipment_id, entry_kind)", firstStatus, secondStatus)
			}
		}
	}

	// Different entry_kind ('BOE') for the same shipment_id is allowed concurrently.
	if err := insertLog("LOG-BOE-ACTIVE", "BOE", "PUSHING"); err != nil {
		t.Fatalf("expected active BOE row alongside active INVOICE row to succeed, got: %v", err)
	}
}

func TestMigration0033_ManualDoneAndDeliveryGate(t *testing.T) {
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
	if len(allMigs) < 32 {
		t.Fatalf("expected at least 32 migrations, got %d", len(allMigs))
	}
	pre33 := allMigs[:32]
	if _, err := migrations.RunWithMigrations(ctx, db, "2.14.0", pre33, nil); err != nil {
		t.Fatalf("apply migrations 1..32 failed: %v", err)
	}

	// Verify tally_settings (id=1) exists from 0032, then seed suppliers & shipments.
	var settingsCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tally_settings WHERE id = 1`).Scan(&settingsCount); err != nil || settingsCount != 1 {
		t.Fatalf("expected seeded tally_settings id=1 before v33, count=%d err=%v", settingsCount, err)
	}

	seedStmts := []string{
		`INSERT INTO suppliers (id, supplier_name, country, email, is_active)
		 VALUES ('SUP-M33', 'M33 Supplier', 'JP', 'm33@sup.jp', 1)`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-M33-1', 'SUP-M33', 'INV-M33-1', '2026-12-17', 'Raw Material', 10000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-M33-2', 'SUP-M33', 'INV-M33-2', '2026-12-17', 'Raw Material', 20000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-M33-3', 'SUP-M33', 'INV-M33-3', '2026-12-17', 'Raw Material', 30000, 'USD', 'FOB', 'SEA', 'STANDARD', 'delivered')`,
	}
	for _, stmt := range seedStmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed statement failed (%s): %v", stmt, err)
		}
	}

	// Seed one tally_voucher_logs row for each of the 7 pre-existing statuses.
	type seedLog struct {
		id        string
		shipID    string
		entryKind string
		status    string
	}
	preExisting := []seedLog{
		{id: "LOG-M33-PUSHING", shipID: "SHP-M33-1", entryKind: "INVOICE", status: "PUSHING"},
		{id: "LOG-M33-PUSHED", shipID: "SHP-M33-1", entryKind: "BOE", status: "PUSHED"},
		{id: "LOG-M33-UNKNOWN", shipID: "SHP-M33-2", entryKind: "INVOICE", status: "UNKNOWN"},
		{id: "LOG-M33-INCIDENT", shipID: "SHP-M33-2", entryKind: "BOE", status: "INCIDENT"},
		{id: "LOG-M33-FAILED", shipID: "SHP-M33-1", entryKind: "INVOICE", status: "FAILED"},
		{id: "LOG-M33-XML", shipID: "SHP-M33-1", entryKind: "INVOICE", status: "XML_EXPORTED"},
		{id: "LOG-M33-RESET", shipID: "SHP-M33-1", entryKind: "INVOICE", status: "RESET"},
	}
	for _, l := range preExisting {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO tally_voucher_logs (
				id, shipment_id, boe_id, boe_calc_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
				primary_ref_no, boe_ref_no, ref_type, narration, remote_id, status,
				tally_master_id, tally_voucher_number, tally_company_guid, altered_count,
				source_hash, source_snapshot_json, request_xml, response_xml, error_message,
				pushed_by, pushed_at, reset_reason, reset_by, reset_at
			) VALUES (
				?, ?, 'BOE-1', 'CALC-1', ?, 'Purchase', '2026-12-17', 123456,
				'INV-M33/17.12.26', 'BE-001', 'New Ref', 'Being Raw Material Cleared', ?, ?,
				'MID-1', 'VCH-1', 'GUID-1', 1,
				'hash-1', '{"ok":true}', '<ENVELOPE/>', '<RESPONSE/>', 'none',
				'admin', '2026-12-17T10:00:00Z', 'r-reason', 'r-by', '2026-12-17T10:05:00Z'
			)
		`, l.id, l.shipID, l.entryKind, "IMPMGR-comp-"+l.shipID+"-"+l.entryKind, l.status); err != nil {
			t.Fatalf("seed pre-existing log %s (%s) failed: %v", l.id, l.status, err)
		}
	}

	// Run migration 0033 on top of v32.
	res, err := migrations.Run(ctx, db, "2.15.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run to v33 failed: %v", err)
	}
	if res.CurrentVersion < 33 || res.AppliedCount < 1 {
		t.Fatalf("expected upgrade to at least CurrentVersion=33 and AppliedCount>=1, got %+v", res)
	}

	// Verify all 7 pre-existing rows survived intact.
	var totalLogs int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tally_voucher_logs`).Scan(&totalLogs); err != nil || totalLogs != 7 {
		t.Fatalf("expected 7 pre-existing log rows after migration 0033, got %d (err=%v)", totalLogs, err)
	}
	for _, l := range preExisting {
		var status, boeID, boeCalcID, refType, masterID, sourceHash, resetReason string
		var alteredCount int
		if err := db.QueryRowContext(ctx, `
			SELECT status, boe_id, boe_calc_id, ref_type, tally_master_id, source_hash, reset_reason, altered_count
			FROM tally_voucher_logs WHERE id = ?
		`, l.id).Scan(&status, &boeID, &boeCalcID, &refType, &masterID, &sourceHash, &resetReason, &alteredCount); err != nil {
			t.Fatalf("query survived row %s failed: %v", l.id, err)
		}
		if status != l.status || boeID != "BOE-1" || boeCalcID != "CALC-1" || refType != "New Ref" ||
			masterID != "MID-1" || sourceHash != "hash-1" || resetReason != "r-reason" || alteredCount != 1 {
			t.Fatalf("row %s data mismatch after rebuild: status=%q boeID=%q altered=%d", l.id, status, boeID, alteredCount)
		}
	}

	// Verify tally_settings.require_delivery_for_push defaults to 1.
	var reqDelivery int
	if err := db.QueryRowContext(ctx, `SELECT require_delivery_for_push FROM tally_settings WHERE id = 1`).Scan(&reqDelivery); err != nil {
		t.Fatalf("query require_delivery_for_push failed: %v", err)
	}
	if reqDelivery != 1 {
		t.Fatalf("expected require_delivery_for_push == 1, got %d", reqDelivery)
	}

	// Verify both indexes exist.
	for _, idx := range []string{"idx_tally_active_push", "idx_tally_logs_shipment"} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_schema WHERE type = 'index' AND name = ?
		`, idx).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected index %s to exist after migration 0033 (count=%d, err=%v)", idx, count, err)
		}
	}

	// Inserting a MANUAL_DONE row succeeds.
	insertM33Log := func(id, status string) error {
		_, err := db.ExecContext(ctx, `
			INSERT INTO tally_voucher_logs (
				id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
				primary_ref_no, narration, remote_id, status, request_xml, pushed_by, pushed_at
			) VALUES (?, 'SHP-M33-3', 'INVOICE', 'Purchase', '2026-12-17', 300000,
				'INV-M33-3/17.12.26', 'Manual entry in Tally', 'IMPMGR-comp-SHP-M33-3-INVOICE', ?, '', 'admin', '2026-12-17T11:00:00Z')
		`, id, status)
		return err
	}
	if err := insertM33Log("LOG-M33-MANUAL-1", "MANUAL_DONE"); err != nil {
		t.Fatalf("expected inserting MANUAL_DONE row to succeed, got: %v", err)
	}

	// Inserting PUSHED or a second MANUAL_DONE for the same (shipment_id, entry_kind) must fail with UNIQUE constraint error.
	if err := insertM33Log("LOG-M33-PUSHED-CONFLICT", "PUSHED"); err == nil {
		t.Fatalf("expected idx_tally_active_push to reject PUSHED alongside MANUAL_DONE on same (shipment_id, entry_kind)")
	}
	if err := insertM33Log("LOG-M33-MANUAL-CONFLICT", "MANUAL_DONE"); err == nil {
		t.Fatalf("expected idx_tally_active_push to reject second MANUAL_DONE on same (shipment_id, entry_kind)")
	}
}
