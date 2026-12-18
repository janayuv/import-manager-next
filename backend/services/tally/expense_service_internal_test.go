package tally

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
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
