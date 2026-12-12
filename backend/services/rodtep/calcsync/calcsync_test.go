package calcsync_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/database/transactions"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/rodtep/calcsync"
)

var op = calcsync.Operator{UserID: "U1", Name: "tester"}

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	mgr, err := connection.OpenEncrypted(filepath.Join(t.TempDir(), "calcsync.db"), "test-calcsync-key-12345")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	if _, err := migrations.Run(context.Background(), mgr.DB(), "1.0.0", nil); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	return mgr.DB()
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func addScrip(t *testing.T, db *sql.DB, id, number, expiry string, balancePaise int64) {
	t.Helper()
	mustExec(t, db, `
		INSERT INTO rodtep_scrips (id, scrip_number, scrip_port_code, issue_date, expiry_date,
			original_value_paise, opening_balance_paise, confirmed_balance_paise, status)
		VALUES (?, ?, 'INMAA4', '2025-01-01', ?, ?, ?, ?, 'ACTIVE')`,
		id, number, expiry, balancePaise, balancePaise, balancePaise)
}

func addBOE(t *testing.T, db *sql.DB, boeID, beNumber, beDate string) {
	t.Helper()
	shipmentID := "SHP-" + boeID
	mustExec(t, db, `
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, status, is_frozen)
		VALUES (?, 'Sup-001', ?, ?, 'Parts', 1000, 'USD', 'CIF', 'customs-clearance', 0)`, shipmentID, "INV-"+boeID, beDate)
	mustExec(t, db, `
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid)
		VALUES (?, ?, ?, 'INMAA4', 100000, 0, 0)`, boeID, beNumber, beDate)
}

func saveCalc(t *testing.T, db *sql.DB, calcID, boeID string, entries []models.BOERoDTEPDebitEntry) {
	t.Helper()
	blob, _ := json.Marshal(map[string]any{"rodtepEntries": entries})
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM boe_calculations WHERE id = ?`, calcID).Scan(&n)
	if n == 0 {
		mustExec(t, db, `
			INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
			VALUES (?, ?, ?, 'Sup', 'INV', 'Awaiting BOE Data', ?, '[]', '{}')`, calcID, "SHP-"+boeID, boeID, string(blob))
		return
	}
	mustExec(t, db, `UPDATE boe_calculations SET form_values_json = ? WHERE id = ?`, string(blob), calcID)
}

func sync(t *testing.T, db *sql.DB, boeID string) error {
	t.Helper()
	return transactions.WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		return calcsync.SyncBOETx(tx, boeID, op, "test")
	})
}

type scripState struct {
	bal, pending, utilized, recredit int64
	status                           string
}

func scrip(t *testing.T, db *sql.DB, id string) scripState {
	t.Helper()
	var s scripState
	if err := db.QueryRow(`SELECT confirmed_balance_paise, pending_allocated_paise, confirmed_utilized_paise, reversal_recredit_paise, status FROM rodtep_scrips WHERE id = ?`, id).
		Scan(&s.bal, &s.pending, &s.utilized, &s.recredit, &s.status); err != nil {
		t.Fatalf("read scrip: %v", err)
	}
	return s
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", q, err)
	}
	return n
}

func entry(scripID, scripNo, part string, amount float64) models.BOERoDTEPDebitEntry {
	return models.BOERoDTEPDebitEntry{ScripID: scripID, ScripNumber: scripNo, PartNumber: part, DebitAmountINR: amount}
}

func TestSync_ReserveThenConfirmThenIdempotent(t *testing.T) {
	db := openDB(t)
	addScrip(t, db, "S1", "2504034151", "2027-12-31", 5_000_000) // ₹50,000
	addBOE(t, db, "B1", "4858782", "2026-11-04")
	// One scrip split across two parts
	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{
		entry("S1", "2504034151", "P1", 1000.25),
		entry("S1", "2504034151", "P2", 2388.75),
	})

	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync (first copy): %v", err)
	}
	st := scrip(t, db, "S1")
	if st.pending != 338_900 || st.bal != 5_000_000 {
		t.Fatalf("expected ₹3,389 reserved, got %+v", st)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM rodtep_allocations WHERE source = 'BOE_CALCULATION' AND calc_id = 'C1'`); n != 1 {
		t.Fatalf("expected one calculation allocation, got %d", n)
	}

	// Idempotent re-sync
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("re-sync: %v", err)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM rodtep_allocations`); n != 1 {
		t.Fatalf("re-sync must not create rows, got %d allocations", n)
	}

	// Challan paid => confirm into ledger with BOE evidence
	mustExec(t, db, `UPDATE boe_details SET challan_number = '2064086969', payment_date = '2026-11-11', duty_paid = 100 WHERE id = 'B1'`)
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync (paid): %v", err)
	}
	st = scrip(t, db, "S1")
	if st.pending != 0 || st.bal != 5_000_000-338_900 || st.utilized != 338_900 {
		t.Fatalf("unexpected balances after confirm: %+v", st)
	}
	var docRef, challan, debitDate string
	if err := db.QueryRow(`SELECT supporting_doc_ref, challan_number, debit_date FROM rodtep_debit_ledger WHERE tx_type = 'DEBIT_CONFIRMED'`).Scan(&docRef, &challan, &debitDate); err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	if docRef != "BOE-4858782" || challan != "2064086969" || debitDate != "2026-11-11" {
		t.Fatalf("unexpected ledger evidence: %s %s %s", docRef, challan, debitDate)
	}

	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("re-sync after confirm: %v", err)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM rodtep_debit_ledger`); n != 1 {
		t.Fatalf("re-sync must not double-debit, got %d ledger rows", n)
	}
}

func TestSync_ReductionSplitsReversalsAcrossDebitsAndUnlinkReleasesAll(t *testing.T) {
	db := openDB(t)
	addScrip(t, db, "S1", "SC-1", "2027-12-31", 1_000_000) // ₹10,000
	addBOE(t, db, "B1", "1111111", "2026-11-04")
	mustExec(t, db, `UPDATE boe_details SET boe_stage = 'FINAL_COPY' WHERE id = 'B1'`)

	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P1", 3000)})
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync 1: %v", err)
	}
	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P1", 5000)})
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync 2: %v", err)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM rodtep_debit_ledger WHERE tx_type = 'DEBIT_CONFIRMED'`); n != 2 {
		t.Fatalf("expected two confirmed debits (3000 + 2000), got %d", n)
	}

	// Reduce to ₹1,000: needs ₹4,000 reversed across both debits (2000 newest + 2000 of the 3000)
	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P1", 1000)})
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync reduce: %v", err)
	}
	st := scrip(t, db, "S1")
	if st.bal != 900_000 || st.recredit != 400_000 || st.utilized != 500_000 {
		t.Fatalf("unexpected after reduction: %+v", st)
	}
	if n := count(t, db, `SELECT COUNT(*) FROM rodtep_debit_ledger WHERE tx_type = 'DEBIT_REVERSAL'`); n != 2 {
		t.Fatalf("expected reversal split across two debits, got %d", n)
	}

	// Unlink: calculation no longer points at B1 => everything reversed
	mustExec(t, db, `UPDATE boe_calculations SET boe_id = NULL WHERE id = 'C1'`)
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync unlink: %v", err)
	}
	st = scrip(t, db, "S1")
	if st.bal != 1_000_000 || st.pending != 0 || st.status != "ACTIVE" {
		t.Fatalf("scrip must be fully restored after unlink: %+v", st)
	}
	managed, _, err := calcsync.IsCalculationManaged(db, "B1")
	if err != nil || managed {
		t.Fatalf("BOE should no longer be calculation-managed: %v %v", managed, err)
	}
}

func TestSync_ExhaustedStatusAndEditSafeCheck(t *testing.T) {
	db := openDB(t)
	addScrip(t, db, "S1", "SC-1", "2027-12-31", 100_000) // ₹1,000
	addBOE(t, db, "B1", "2222222", "2026-11-04")
	mustExec(t, db, `UPDATE boe_details SET ooc_date = '2026-11-12' WHERE id = 'B1'`)
	entries := []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P1", 1000)}
	saveCalc(t, db, "C1", "B1", entries)
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if st := scrip(t, db, "S1"); st.status != "EXHAUSTED" || st.bal != 0 {
		t.Fatalf("expected EXHAUSTED, got %+v", st)
	}
	// Re-saving the same debits on the same BOE must pass even though the scrip is exhausted.
	checks, blocking, err := calcsync.CheckEntries(db, "B1", entries)
	if err != nil || len(blocking) != 0 {
		t.Fatalf("edit-safe check failed: %v %v", blocking, err)
	}
	if checks[0].AvailableINR != 1000 || checks[0].HeldByThisBOEINR != 1000 {
		t.Fatalf("unexpected check: %+v", checks[0])
	}
	// ...but another BOE cannot use it.
	addBOE(t, db, "B2", "3333333", "2026-11-05")
	_, blocking, _ = calcsync.CheckEntries(db, "B2", []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P9", 1)})
	if len(blocking) != 1 || !strings.Contains(blocking[0], "exceeds available balance") {
		t.Fatalf("expected balance blocker, got %v", blocking)
	}
}

func TestSync_ValidationBlocks(t *testing.T) {
	db := openDB(t)
	addScrip(t, db, "S1", "SC-1", "2026-10-31", 1_000_000) // expired before BOE date
	addScrip(t, db, "S2", "SC-2", "2026-11-30", 1_000_000) // valid on BOE date, expired "today"
	addBOE(t, db, "B1", "4444444", "2026-11-04")

	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P1", 10)})
	if err := sync(t, db, "B1"); err == nil || !strings.Contains(err.Error(), "expired on 2026-10-31") {
		t.Fatalf("expected expiry blocker, got %v", err)
	}

	// Historical backfill: a scrip valid on the BOE date is accepted even if EXPIRED today.
	mustExec(t, db, `UPDATE rodtep_scrips SET status = 'EXPIRED' WHERE id = 'S2'`)
	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S2", "SC-2", "P1", 10)})
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("historical scrip should be allowed: %v", err)
	}

	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S2", "SC-2", "P1", 10_001)})
	if err := sync(t, db, "B1"); err == nil || !strings.Contains(err.Error(), "exceeds available balance") {
		t.Fatalf("expected balance blocker, got %v", err)
	}

	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{{ScripNumber: "FREE-TEXT", PartNumber: "P1", DebitAmountINR: 5}})
	if err := sync(t, db, "B1"); err == nil || !strings.Contains(err.Error(), "not selected from the RoDTEP Scrips master") {
		t.Fatalf("expected master blocker, got %v", err)
	}

	mustExec(t, db, `UPDATE rodtep_scrips SET status = 'SUSPENDED' WHERE id = 'S2'`)
	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S2", "SC-2", "P1", 20)})
	if err := sync(t, db, "B1"); err == nil || !strings.Contains(err.Error(), "SUSPENDED") {
		t.Fatalf("expected suspended blocker, got %v", err)
	}
}

func TestSync_ManualDrawerCoexistenceBlocks(t *testing.T) {
	db := openDB(t)
	addScrip(t, db, "S1", "SC-1", "2027-12-31", 1_000_000)
	addBOE(t, db, "B1", "5555555", "2026-11-04")
	mustExec(t, db, `
		INSERT INTO rodtep_allocations (id, allocation_ref, scrip_id, boe_id, boe_number, boe_date, boe_port_code,
			allocated_amount_paise, status, operator_user_id, operator_name)
		VALUES ('A-MAN', 'ALC-MAN', 'S1', 'B1', '5555555', '2026-11-04', 'INMAA4', 5000, 'ALLOCATED', 'U', 'u')`)
	mustExec(t, db, `UPDATE rodtep_scrips SET pending_allocated_paise = 5000 WHERE id = 'S1'`)

	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P1", 10)})
	if err := sync(t, db, "B1"); err == nil || !strings.Contains(err.Error(), "RoDTEP Allocation Drawer") {
		t.Fatalf("expected drawer coexistence blocker, got %v", err)
	}
	// Saving the calculation without scrip rows leaves the manual allocation untouched.
	saveCalc(t, db, "C1", "B1", nil)
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync without entries: %v", err)
	}
	if st := scrip(t, db, "S1"); st.pending != 5000 {
		t.Fatalf("manual allocation must be untouched: %+v", st)
	}
}

func TestSync_DeletedCalculationAndRestore(t *testing.T) {
	db := openDB(t)
	addScrip(t, db, "S1", "SC-1", "2027-12-31", 1_000_000)
	addBOE(t, db, "B1", "6666666", "2026-11-04")
	saveCalc(t, db, "C1", "B1", []models.BOERoDTEPDebitEntry{entry("S1", "SC-1", "P1", 500)})
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	mustExec(t, db, `UPDATE boe_calculations SET deleted_at = '2026-12-01 10:00:00' WHERE id = 'C1'`)
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync delete: %v", err)
	}
	if st := scrip(t, db, "S1"); st.pending != 0 {
		t.Fatalf("delete must release reservation: %+v", st)
	}
	mustExec(t, db, `UPDATE boe_calculations SET deleted_at = NULL WHERE id = 'C1'`)
	if err := sync(t, db, "B1"); err != nil {
		t.Fatalf("sync restore: %v", err)
	}
	if st := scrip(t, db, "S1"); st.pending != 50_000 {
		t.Fatalf("restore must re-reserve: %+v", st)
	}
}
