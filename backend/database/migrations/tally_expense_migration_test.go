package migrations_test

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/mutecomm/go-sqlcipher/v4"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
)

func TestMigration0034_TallyExpenseEntriesSchema(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	res, err := migrations.Run(ctx, db, "2.16.0", nil)
	if err != nil {
		t.Fatalf("migrations.Run failed: %v", err)
	}
	if res.CurrentVersion < 34 {
		t.Fatalf("expected at least version 34, got %d", res.CurrentVersion)
	}

	// Verify all 3 new Tally expense tables exist.
	for _, tbl := range []string{
		"tally_service_provider_mappings",
		"tally_expense_type_mappings",
		"tally_expense_logs",
	} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = ?
		`, tbl).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected table %s to exist (count=%d, err=%v)", tbl, count, err)
		}
	}

	// Verify all 3 new indexes exist.
	for _, idx := range []string{
		"idx_tally_expense_active_push",
		"idx_tally_expense_logs_inv",
		"idx_tally_expense_logs_cha",
	} {
		var count int
		if err := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM sqlite_schema WHERE type = 'index' AND name = ?
		`, idx).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected index %s to exist (count=%d, err=%v)", idx, count, err)
		}
	}

	// Verify tally_settings (id=1) expense defaults.
	var (
		expVchType, cgstLedger, sgstLedger, igstLedger, tdsLedger, roundOffLedger string
		defVchDate, lineRefSrc, narrationTpl, goLiveDate                          string
	)
	if err := db.QueryRowContext(ctx, `
		SELECT expense_voucher_type, expense_cgst_ledger, expense_sgst_ledger, expense_igst_ledger,
		       expense_tds_ledger, expense_round_off_ledger, expense_default_voucher_date,
		       expense_line_ref_source, expense_narration_template, expense_go_live_date
		FROM tally_settings WHERE id = 1
	`).Scan(
		&expVchType, &cgstLedger, &sgstLedger, &igstLedger,
		&tdsLedger, &roundOffLedger, &defVchDate,
		&lineRefSrc, &narrationTpl, &goLiveDate,
	); err != nil {
		t.Fatalf("query tally_settings expense defaults failed: %v", err)
	}

	const expectedNarrationTpl = `{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]`
	if expVchType != "Expenses Journal" ||
		cgstLedger != "CGST Receivable" ||
		sgstLedger != "SGST Receivable" ||
		igstLedger != "IGST Receivable" ||
		tdsLedger != "TDS - Contract" ||
		roundOffLedger != "Round Off" ||
		defVchDate != "TODAY" ||
		lineRefSrc != "AUTO" ||
		narrationTpl != expectedNarrationTpl ||
		goLiveDate != "" {
		t.Fatalf("unexpected tally_settings expense defaults: vch=%q cgst=%q sgst=%q igst=%q tds=%q ro=%q defDate=%q refSrc=%q tpl=%q goLive=%q",
			expVchType, cgstLedger, sgstLedger, igstLedger, tdsLedger, roundOffLedger, defVchDate, lineRefSrc, narrationTpl, goLiveDate)
	}

	// Verify CHECK constraints on tally_settings expense enum columns.
	if _, err := db.ExecContext(ctx, `UPDATE tally_settings SET expense_default_voucher_date = 'INVALID' WHERE id = 1`); err == nil {
		t.Fatalf("expected CHECK constraint to reject invalid expense_default_voucher_date")
	}
	if _, err := db.ExecContext(ctx, `UPDATE tally_settings SET expense_line_ref_source = 'INVALID' WHERE id = 1`); err == nil {
		t.Fatalf("expected CHECK constraint to reject invalid expense_line_ref_source")
	}

	// Seed parent entities for FK, UNIQUE, and index checks.
	seedStmts := []string{
		`INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES ('SUP-E34', 'Exp Sup', 'KR', 'exp@sup.kr', 1)`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status)
		 VALUES ('SHP-E34', 'SUP-E34', 'INV-E34', '2026-12-18', 'Parts', 1000, 'USD', 'FOB', 'Air', 'STANDARD', 'delivered')`,
		`INSERT INTO service_providers (id, name) VALUES ('SP-E34-1', 'Movemax Logistics')`,
		`INSERT INTO service_providers (id, name) VALUES ('SP-E34-CHA', 'Manthra Clearing')`,
		`INSERT INTO expense_types (id, name) VALUES ('ET-E34-1', 'Warehouse Charges')`,
		`INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, total_amount)
		 VALUES ('EINV-E34-1', 'SHP-E34', 'SP-E34-1', 'MAA2627-12334', '2026-12-18', 3177.00)`,
	}
	for _, stmt := range seedStmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed statement failed (%s): %v", stmt, err)
		}
	}

	// Verify tally_service_provider_mappings defaults, UNIQUE(service_provider_id), CHECK, and FK.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_service_provider_mappings (id, service_provider_id, tally_ledger_name, updated_at, updated_by)
		VALUES ('SPM-1', 'SP-E34-1', 'MOVEMAX LOGISTICS', '2026-12-18T10:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("insert tally_service_provider_mappings failed: %v", err)
	}
	var spLineRef, spTds, spNarration string
	if err := db.QueryRowContext(ctx, `
		SELECT line_ref_source, tds_ledger, narration_template
		FROM tally_service_provider_mappings WHERE id = 'SPM-1'
	`).Scan(&spLineRef, &spTds, &spNarration); err != nil {
		t.Fatalf("query tally_service_provider_mappings defaults failed: %v", err)
	}
	if spLineRef != "INHERIT" || spTds != "" || spNarration != "" {
		t.Fatalf("unexpected tally_service_provider_mappings defaults: lineRef=%q tds=%q narration=%q", spLineRef, spTds, spNarration)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_service_provider_mappings (id, service_provider_id, tally_ledger_name, updated_at, updated_by)
		VALUES ('SPM-DUP', 'SP-E34-1', 'MOVEMAX LOGISTICS', '2026-12-18T10:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected UNIQUE(service_provider_id) to reject duplicate mapping")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_service_provider_mappings (id, service_provider_id, tally_ledger_name, line_ref_source, updated_at, updated_by)
		VALUES ('SPM-BAD-ENUM', 'SP-E34-CHA', 'MANTHRA', 'AUTO', '2026-12-18T10:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected CHECK on line_ref_source to reject 'AUTO'")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_service_provider_mappings (id, service_provider_id, tally_ledger_name, updated_at, updated_by)
		VALUES ('SPM-BAD-FK', 'SP-NONEXISTENT', 'Ghost', '2026-12-18T10:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected FK on service_provider_id to reject unknown service_provider_id")
	}

	// Verify tally_expense_type_mappings UNIQUE(expense_type_id, shipment_mode) with COLLATE NOCASE.
	// "" (fallback) and "Air" must coexist, while "AIR" must collide with "Air".
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_expense_type_mappings (id, expense_type_id, tally_expense_ledger, updated_at, updated_by)
		VALUES ('ETM-FALLBACK', 'ET-E34-1', 'Warehouse Charges-LCL', '2026-12-18T10:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("insert default fallback expense type mapping failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_expense_type_mappings (id, expense_type_id, shipment_mode, tally_expense_ledger, narration_label, updated_at, updated_by)
		VALUES ('ETM-AIR', 'ET-E34-1', 'Air', 'Warehouse Charges-Air', 'Warehouse Charges', '2026-12-18T10:00:00Z', 'admin')
	`); err != nil {
		t.Fatalf("insert Air expense type mapping alongside '' fallback failed: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_expense_type_mappings (id, expense_type_id, shipment_mode, tally_expense_ledger, updated_at, updated_by)
		VALUES ('ETM-AIR-DUP', 'ET-E34-1', 'AIR', 'Warehouse Charges-Air', '2026-12-18T10:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected UNIQUE(expense_type_id, shipment_mode COLLATE NOCASE) to reject 'AIR' when 'Air' exists")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_expense_type_mappings (id, expense_type_id, shipment_mode, tally_expense_ledger, updated_at, updated_by)
		VALUES ('ETM-BAD-FK', 'ET-NONEXISTENT', '', 'Warehouse Charges-Air', '2026-12-18T10:00:00Z', 'admin')
	`); err == nil {
		t.Fatalf("expected FK on expense_type_id to reject unknown expense_type_id")
	}

	// Verify tally_expense_logs constraints and partial unique index idx_tally_expense_active_push.
	insertExpLog := func(id, entryKind, status string) error {
		_, err := db.ExecContext(ctx, `
			INSERT INTO tally_expense_logs (
				id, expense_invoice_id, shipment_id, clearing_agent_id, entry_kind, voucher_type, voucher_date,
				total_amount_inr, primary_ref_no, vendor_ref_no, cha_ref_no, cha_ref_type_used,
				party_ledger_name, narration, remote_id, status, request_xml, pushed_by, pushed_at
			) VALUES (
				?, 'EINV-E34-1', 'SHP-E34', 'SP-E34-CHA', ?, 'Expenses Journal', '2026-12-18',
				3177, 'MAA2627-12334/18.12.26', 'MAA2627-12334/18.12.26', '482A/18.12.26', 'New Ref',
				'MOVEMAX LOGISTICS', 'Warehouse Charges', ?, ?, '<ENVELOPE/>', 'admin', '2026-12-18T10:00:00Z'
			)
		`, id, entryKind, "IMPMGR-EXP-comp-EINV-E34-1-"+entryKind, status)
		return err
	}

	// Multiple historical non-active rows ('FAILED', 'XML_EXPORTED', 'RESET') are allowed per (expense_invoice_id, entry_kind).
	for i, status := range []string{"FAILED", "FAILED", "XML_EXPORTED", "XML_EXPORTED", "RESET", "RESET"} {
		id := "ELOG-HIST-" + string(rune('A'+i))
		if err := insertExpLog(id, "EXPENSE_BILL", status); err != nil {
			t.Fatalf("expected non-active log status %s to be permitted, got: %v", status, err)
		}
	}

	// Active statuses ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE') are mutually exclusive per (expense_invoice_id, entry_kind).
	activeStatuses := []string{"PUSHING", "PUSHED", "UNKNOWN", "INCIDENT", "MANUAL_DONE"}
	for idx, firstStatus := range activeStatuses {
		if _, err := db.ExecContext(ctx, `
			DELETE FROM tally_expense_logs
			WHERE expense_invoice_id = 'EINV-E34-1' AND entry_kind = 'EXPENSE_BILL'
			  AND status IN ('PUSHING','PUSHED','UNKNOWN','INCIDENT','MANUAL_DONE')
		`); err != nil {
			t.Fatalf("cleanup active expense log failed: %v", err)
		}
		if err := insertExpLog("ELOG-ACT-"+firstStatus, "EXPENSE_BILL", firstStatus); err != nil {
			t.Fatalf("insert active expense log (%s) failed: %v", firstStatus, err)
		}
		for _, secondStatus := range activeStatuses {
			dupID := "ELOG-DUP-" + firstStatus + "-" + secondStatus + "-" + string(rune('0'+idx))
			if err := insertExpLog(dupID, "EXPENSE_BILL", secondStatus); err == nil {
				t.Fatalf("expected idx_tally_expense_active_push to block (%s -> %s) on same (expense_invoice_id, entry_kind)", firstStatus, secondStatus)
			}
		}
	}

	// Concurrent active EXPENSE_CHA_REIMB row alongside active EXPENSE_BILL row is allowed.
	if err := insertExpLog("ELOG-CHA-ACTIVE", "EXPENSE_CHA_REIMB", "PUSHED"); err != nil {
		t.Fatalf("expected active EXPENSE_CHA_REIMB alongside active EXPENSE_BILL to succeed, got: %v", err)
	}

	// Invalid entry_kind, invalid status, and unknown expense_invoice_id must be rejected.
	if err := insertExpLog("ELOG-BAD-KIND", "INVOICE", "FAILED"); err == nil {
		t.Fatalf("expected CHECK on entry_kind to reject 'INVOICE'")
	}
	if err := insertExpLog("ELOG-BAD-STATUS", "EXPENSE_BILL", "PENDING"); err == nil {
		t.Fatalf("expected CHECK on status to reject 'PENDING'")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tally_expense_logs (
			id, expense_invoice_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
			primary_ref_no, vendor_ref_no, narration, remote_id, status, request_xml, pushed_by, pushed_at
		) VALUES (
			'ELOG-BAD-FK', 'EINV-NONEXISTENT', 'EXPENSE_BILL', 'Expenses Journal', '2026-12-18', 100,
			'REF-1', 'REF-1', 'Narration', 'REM-1', 'FAILED', '<ENVELOPE/>', 'admin', '2026-12-18T10:00:00Z'
		)
	`); err == nil {
		t.Fatalf("expected FK on expense_invoice_id to reject unknown expense_invoice_id")
	}
}
