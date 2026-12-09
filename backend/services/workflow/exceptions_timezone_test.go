package workflow

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

func TestExceptionScanUsesAsiaKolkataDateOnlyBoundariesWithUTCTimestamps(t *testing.T) {
	mgr, err := connection.OpenEncrypted(filepath.Join(t.TempDir(), "wf_tz.db"), "tz-test-key-0123456789abcdef012")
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
	restoreCtrl := connection.NewRestoreControl()
	wfSvc := NewService(db, secSvc, auditSvc, restoreCtrl, t.TempDir(), t.TempDir(), "1.0.0")

	if _, err := db.Exec(`INSERT INTO suppliers (id, supplier_name, short_name, country, email, is_active) VALUES ('sup-tz-1', 'TZ Supplier', 'TZS', 'IN', 'tz@example.com', 1)`); err != nil {
		t.Fatalf("insert supplier: %v", err)
	}

	// 2026-12-09 19:00:00 UTC == 2026-12-10 00:30:00 Asia/Kolkata.
	// In IST, today is 2026-12-10 and sevenDaysAgo is 2026-12-03.
	// In UTC, today would still be 2026-12-09 and sevenDaysAgo would be 2026-12-02.
	if _, err := db.Exec(
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, eta, status)
		 VALUES
		   ('shp-tz-eta', 'sup-tz-1', 'INV-TZ-ETA', '2026-12-08', 'Parts', 1000, 'USD', 'CIF', 'SEA', 'FCL', '2026-12-09', 'in-transit'),
		   ('shp-tz-boe', 'sup-tz-1', 'INV-TZ-BOE', '2026-12-03', 'Parts', 1000, 'USD', 'CIF', 'SEA', 'FCL', '2026-12-20', 'in-transit')`,
	); err != nil {
		t.Fatalf("insert shipments: %v", err)
	}

	utcInstant := time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC)
	res, err := wfSvc.runExceptionScanAt(context.Background(), "scheduler", utcInstant)
	if err != nil {
		t.Fatalf("runExceptionScanAt: %v", err)
	}
	if res.CreatedCount != 2 {
		t.Fatalf("expected 2 exceptions (OVERDUE_ETA + MISSING_BOE) at IST 2026-12-10 00:30, got %+v", res)
	}

	var etaCreatedAt, etaDeadline sql.NullString
	if err := db.QueryRow(
		`SELECT created_at, sla_deadline FROM exception_cases WHERE entity_id = 'shp-tz-eta' AND exception_type = 'OVERDUE_ETA'`,
	).Scan(&etaCreatedAt, &etaDeadline); err != nil {
		t.Fatalf("query OVERDUE_ETA: %v", err)
	}
	if etaCreatedAt.String != "2026-12-09 19:00:00" {
		t.Fatalf("expected stored created_at in UTC '2026-12-09 19:00:00', got %q", etaCreatedAt.String)
	}
	if etaDeadline.String != "2026-12-10 07:00:00" {
		t.Fatalf("expected stored sla_deadline in UTC '2026-12-10 07:00:00' (+12h), got %q", etaDeadline.String)
	}

	var boeExCount int
	_ = db.QueryRow(
		`SELECT COUNT(*) FROM exception_cases WHERE entity_id = 'shp-tz-boe' AND exception_type = 'MISSING_BOE'`,
	).Scan(&boeExCount)
	if boeExCount != 1 {
		t.Fatalf("expected MISSING_BOE for invoice_date 2026-12-03 at IST 2026-12-10, got %d", boeExCount)
	}
}
