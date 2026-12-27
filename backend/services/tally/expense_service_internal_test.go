package tally

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
)

func TestLoadExpenseInvoiceQueueRecords_ChunksLargeIDListAndPreservesOrder(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "chunk_test.db"), "test-key-32-chars-minimum-123456")
	if err != nil {
		t.Fatalf("open encrypted db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	db := mgr.DB()
	if _, err := migrations.Run(context.Background(), db, "2.16.0", nil); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	if _, err := db.Exec(`
		INSERT INTO suppliers (id, supplier_name, short_name, country, email, is_active)
		VALUES ('sup-1', 'Test Supplier', 'TSUP', 'Korea', 't@test.local', 1)`); err != nil {
		t.Fatalf("insert supplier: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode)
		VALUES ('shp-1', 'sup-1', 'SHP-1', '2026-10-01', 'Raw Material', 1000, 'USD', 'CIF', 'LCL')`); err != nil {
		t.Fatalf("insert shipment: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO service_providers (id, name, created_at)
		VALUES ('sp-1', 'Test Provider', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert service provider: %v", err)
	}

	const total = 1050 // > 999 SQLite parameter limit and > 2*batchQueryChunkSize
	ids := make([]string, 0, total)
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	stmt, err := tx.Prepare(`
		INSERT INTO expense_invoices (
			id, shipment_id, service_provider_id, invoice_no, invoice_date,
			currency, total_amount, total_amount_paise, net_amount_paise, created_at, updated_at
		) VALUES (?, 'shp-1', 'sp-1', ?, ?, 'INR', 100, 10000, 10000, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		t.Fatalf("prepare insert: %v", err)
	}
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("ei-%04d", i)
		invNo := fmt.Sprintf("INV-%04d", i)
		// Reverse dates across indices so chunk 1 has older dates and chunk 3 has newer dates
		day := (i % 28) + 1
		month := ((i / 28) % 12) + 1
		year := 2020 + (i / (28 * 12))
		invDate := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
		createdAt := fmt.Sprintf("2026-01-01T00:00:%02dZ", i%60)
		if _, err := stmt.Exec(id, invNo, invDate, createdAt, createdAt); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			t.Fatalf("insert invoice %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	_ = stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Include duplicate ID across chunk boundary to verify deduplication too
	idsWithDup := append(append([]string(nil), ids...), ids[0], ids[total-1])
	recs, err := loadExpenseInvoiceQueueRecords(db, idsWithDup, "")
	if err != nil {
		t.Fatalf("loadExpenseInvoiceQueueRecords failed with %d IDs: %v", len(idsWithDup), err)
	}
	if len(recs) != total {
		t.Fatalf("expected %d unique records, got %d", total, len(recs))
	}

	for i := 1; i < len(recs); i++ {
		prev := recs[i-1].Invoice
		curr := recs[i].Invoice
		inOrder := prev.InvoiceDate > curr.InvoiceDate ||
			(prev.InvoiceDate == curr.InvoiceDate && prev.CreatedAt > curr.CreatedAt) ||
			(prev.InvoiceDate == curr.InvoiceDate && prev.CreatedAt == curr.CreatedAt && prev.ID > curr.ID)
		if !inOrder {
			t.Fatalf("out-of-order records at index %d: prev=(%s,%s,%s) curr=(%s,%s,%s)",
				i, prev.InvoiceDate, prev.CreatedAt, prev.ID, curr.InvoiceDate, curr.CreatedAt, curr.ID)
		}
	}
}

func TestMatchesExpenseInvoiceRef_AndExtractBaseInvoiceNo(t *testing.T) {
	if got := extractBaseInvoiceNo("INV-123", "INV-123/15.05.26"); got != "INV-123" {
		t.Fatalf("expected INV-123 from sourceInvoiceNo, got %q", got)
	}
	if got := extractBaseInvoiceNo("", "500/02.10.26/TDS"); got != "500" {
		t.Fatalf("expected 500 from fallbackRef with /TDS, got %q", got)
	}
	if got := extractBaseInvoiceNo("", "I24SL1126/071705/19.11.26"); got != "I24SL1126/071705" {
		t.Fatalf("expected I24SL1126/071705, got %q", got)
	}
	if got := extractBaseInvoiceNo("", "500/2"); got != "500/2" {
		t.Fatalf("expected non-date suffix 500/2 to stay intact, got %q", got)
	}

	cases := []struct {
		name      string
		candidate string
		exactRef  string
		baseInv   string
		want      bool
	}{
		{"exact_ref", "500/02.10.26", "500/02.10.26", "500", true},
		{"case_insensitive", "tllis102603590/11.11.26", "TLLIS102603590/11.11.26", "TLLIS102603590", true},
		{"bare_invoice", "500", "500/02.10.26", "500", true},
		{"bare_with_slash", "I24SL1126/071705", "I24SL1126/071705/19.11.26", "I24SL1126/071705", true},
		{"alt_date_dash_2digit", "INV-123/15-05-26", "INV-123/15.05.26", "INV-123", true},
		{"alt_date_4digit", "INV-123/16.05.2026", "INV-123/15.05.26", "INV-123", true},
		{"spaced_slash_date", "INV-123 / 15.05.26", "INV-123/15.05.26", "INV-123", true},
		{"space_mon_date", "INV-123 15-May-26", "INV-123/15.05.26", "INV-123", true},
		{"dt_prefix_date", "INV-123 dt 15.05.26", "INV-123/15.05.26", "INV-123", true},
		{"prefix_500_vs_5000", "5000", "500/02.10.26", "500", false},
		{"prefix_500_vs_500_2", "500/2", "500/02.10.26", "500", false},
		{"prefix_500_vs_500_A", "500-A", "500/02.10.26", "500", false},
		{"prefix_INV_1234", "INV-1234", "INV-123/15.05.26", "INV-123", false},
		{"tds_not_matched_for_bill", "INV-123/15.05.26/tds", "INV-123/15.05.26", "INV-123", false},
		{"tds_matched_when_requested", "INV-123/15.05.26/tds", "INV-123/15.05.26/TDS", "INV-123/TDS", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesExpenseInvoiceRef(tc.candidate, tc.exactRef, tc.baseInv); got != tc.want {
				t.Fatalf("matchesExpenseInvoiceRef(%q, %q, %q) = %v, want %v",
					tc.candidate, tc.exactRef, tc.baseInv, got, tc.want)
			}
		})
	}
}

func TestCollectJournalVoucherTypes_IncludesJournalAndPurchase(t *testing.T) {
	vtypes := []models.TallyVoucherType{
		{Name: "Expenses Journal", ParentType: "Journal"},
		{Name: "Import Purchase", ParentType: "Purchase"},
		{Name: "Sales", ParentType: "Sales"},
		{Name: "Journal", ParentType: "Journal"},
	}
	got := collectJournalVoucherTypes("Expenses Journal", vtypes)

	want := map[string]bool{
		"Expenses Journal": true,
		"Import Purchase":  true,
		"Journal":          true,
		"Purchase":         true,
	}
	if len(got) != len(want) {
		t.Fatalf("expected %d deduplicated voucher types, got %v", len(want), got)
	}
	for _, vt := range got {
		if !want[vt] {
			t.Fatalf("unexpected voucher type %q in %v", vt, got)
		}
	}
}
