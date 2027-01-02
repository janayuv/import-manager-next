package recycle_bin_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/recycle_bin"
)

func setupRecycleEnv(t *testing.T) *bootstrap.Runtime {
	t.Helper()
	t.Setenv("IMPORT_MANAGER_DB_KEY", "recycle-test-key-0123456789abcdef01")
	t.Setenv("IMPORT_MANAGER_KEYRING_FILE", filepath.Join(t.TempDir(), "keyring.json"))
	dir := filepath.Join(t.TempDir(), "appdata")
	rt, err := bootstrap.Initialize(nil, dir)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })

	if _, err := rt.Security.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}
	if rt.Scheduler != nil {
		rt.Scheduler.Stop()
	}
	return rt
}

func TestRecycleBinMissingParentAndDependencyPurgeGuards(t *testing.T) {
	rt := setupRecycleEnv(t)

	tables, err := rt.RecycleBin.GetSoftDeleteTables()
	if err != nil || len(tables) != 11 {
		t.Fatalf("expected 11 allowlisted tables, got %d err=%v", len(tables), err)
	}

	sup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Recycle Vendor",
		Country:      "USA",
		Email:        "vendor@recycle.com",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	shp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-REC-1",
		InvoiceDate:     "2026-10-01",
		GoodsCategory:   "Electronics",
		InvoiceValue:    5000,
		InvoiceCurrency: "USD",
		Incoterm:        "FOB",
		ShipmentMode:    "AIR",
		ShipmentType:    "STANDARD",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	if _, err := rt.DB.DB().Exec(`UPDATE shipments SET deleted_at = '2020-01-01T00:00:00Z', deleted_by = 'admin' WHERE id = ?`, shp.ID); err != nil {
		t.Fatalf("soft-delete shipment: %v", err)
	}
	if _, err := rt.DB.DB().Exec(`UPDATE suppliers SET deleted_at = '2020-01-01T00:00:00Z', deleted_by = 'admin' WHERE id = ?`, sup.ID); err != nil {
		t.Fatalf("soft-delete supplier: %v", err)
	}

	cnt, err := rt.RecycleBin.GetRecycleBinDeletedCount()
	if err != nil || cnt != 2 {
		t.Fatalf("expected 2 deleted records, got %d err=%v", cnt, err)
	}

	purgeBlocked, err := rt.RecycleBin.PermanentlyDeleteRecords("suppliers", []string{sup.ID})
	if err != nil {
		t.Fatalf("PermanentlyDeleteRecords returned unexpected error: %v", err)
	}
	if !purgeBlocked.Blocked || purgeBlocked.ErrorCode != "DEPENDENCY" || !strings.HasPrefix(purgeBlocked.Message, "DEPENDENCY:") {
		t.Fatalf("expected DEPENDENCY blocker, got %+v", purgeBlocked)
	}

	restoreBlocked, err := rt.RecycleBin.RestoreDeletedRecords("shipments", []string{shp.ID})
	if err != nil {
		t.Fatalf("RestoreDeletedRecords failed: %v", err)
	}
	if !restoreBlocked.Blocked || restoreBlocked.ErrorCode != "missing_parent" || len(restoreBlocked.MissingParents) != 1 || restoreBlocked.MissingParents[0].TableName != "suppliers" {
		t.Fatalf("expected missing_parent blocker for suppliers, got %+v", restoreBlocked)
	}

	supRestore, err := rt.RecycleBin.RestoreDeletedRecords("suppliers", []string{sup.ID})
	if err != nil || supRestore.Blocked || supRestore.ProcessedCount != 1 {
		t.Fatalf("supplier restore failed: %+v err=%v", supRestore, err)
	}
	shpRestore, err := rt.RecycleBin.RestoreDeletedRecords("shipments", []string{shp.ID})
	if err != nil || shpRestore.Blocked || shpRestore.ProcessedCount != 1 {
		t.Fatalf("shipment restore failed after parent restored: %+v err=%v", shpRestore, err)
	}

	if _, err := rt.RecycleBin.GetDeletedRecords("users; DROP TABLE suppliers;--", "", 1, 50); err == nil {
		t.Fatal("expected invalid table rejection")
	}
}

func TestInspectAndCascadeRestoreWithParents(t *testing.T) {
	rt := setupRecycleEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Cascade Vendor",
		Country:      "Japan",
		Email:        "cascade@vendor.jp",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	shp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-CASC-1",
		InvoiceDate:     "2026-10-05",
		GoodsCategory:   "Machinery",
		InvoiceValue:    12000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
		ShipmentMode:    "SEA",
		ShipmentType:    "FCL",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}
	item, err := rt.Items.Create(models.ItemInput{
		PartNumber:      "CASC-PN-1",
		ItemDescription: "Precision Gear",
		Unit:            "PCS",
		Currency:        "USD",
		UnitPrice:       100,
		HSNCode:         "848310",
		SupplierID:      sup.ID,
		IsActive:        true,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	draft, err := rt.InvoiceWizard.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID:           shp.ID,
		Finalize:             false,
		LineTotalDecimals:    2,
		InvoiceTotalDecimals: 2,
		Lines:                []models.InvoiceLineInput{{ItemID: item.ID, Quantity: 2, UnitPrice: 100}},
	})
	if err != nil {
		t.Fatalf("save invoice: %v", err)
	}
	invID := draft.Invoice.ID

	// Soft-delete invoice, shipment, and supplier
	for _, stmt := range []struct {
		q  string
		id string
	}{
		{`UPDATE invoices SET deleted_at = '2026-10-10T10:00:00Z', deleted_by = 'admin' WHERE id = ?`, invID},
		{`UPDATE shipments SET deleted_at = '2026-10-10T10:00:00Z', deleted_by = 'admin' WHERE id = ?`, shp.ID},
		{`UPDATE suppliers SET deleted_at = '2026-10-10T10:00:00Z', deleted_by = 'admin' WHERE id = ?`, sup.ID},
	} {
		if _, err := rt.DB.DB().Exec(stmt.q, stmt.id); err != nil {
			t.Fatalf("soft-delete failed: %v", err)
		}
	}

	inspected, err := rt.RecycleBin.InspectDeletedRecord("invoices", invID)
	if err != nil {
		t.Fatalf("InspectDeletedRecord failed: %v", err)
	}
	if inspected.CanRestoreDirect || !inspected.CanRestoreWithParents {
		t.Fatalf("expected CanRestoreDirect=false & CanRestoreWithParents=true, got %+v", inspected)
	}
	if len(inspected.ParentChain) != 2 {
		t.Fatalf("expected 2 ancestor nodes (shipment + supplier), got %d: %+v", len(inspected.ParentChain), inspected.ParentChain)
	}
	if len(inspected.Fields) == 0 {
		t.Fatal("expected persisted fields in inspector")
	}

	res, err := rt.RecycleBin.RestoreWithParents("invoices", []string{invID})
	if err != nil || res.Blocked || res.ProcessedCount != 3 {
		t.Fatalf("RestoreWithParents failed: %+v err=%v", res, err)
	}

	cnt, err := rt.RecycleBin.GetRecycleBinDeletedCount()
	if err != nil || cnt != 0 {
		t.Fatalf("expected 0 remaining deleted records after cascade restore, got %d err=%v", cnt, err)
	}
}

func TestCascadePurgeAndUniqueConflictDetection(t *testing.T) {
	rt := setupRecycleEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Unique Purge Vendor",
		Country:      "Germany",
		Email:        "unique@purge.de",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	shp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-PRG-1",
		InvoiceDate:     "2026-10-12",
		GoodsCategory:   "Valves",
		InvoiceValue:    3000,
		InvoiceCurrency: "EUR",
		Incoterm:        "EXW",
		ShipmentMode:    "AIR",
		ShipmentType:    "STANDARD",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	// Soft-delete supplier only while shipment is still active -> cascade purge MUST block
	if _, err := rt.DB.DB().Exec(`UPDATE suppliers SET deleted_at = '2026-10-15T10:00:00Z', deleted_by = 'admin' WHERE id = ?`, sup.ID); err != nil {
		t.Fatalf("soft-delete supplier: %v", err)
	}

	// Create another active supplier with the same name -> restore must detect unique_conflict
	if _, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Unique Purge Vendor",
		Country:      "Germany",
		Email:        "new@purge.de",
		IsActive:     true,
	}); err != nil {
		t.Fatalf("create conflicting supplier: %v", err)
	}
	conflictRes, err := rt.RecycleBin.RestoreDeletedRecords("suppliers", []string{sup.ID})
	if err != nil {
		t.Fatalf("RestoreDeletedRecords failed: %v", err)
	}
	if !conflictRes.Blocked || conflictRes.ErrorCode != "unique_conflict" || len(conflictRes.Conflicts) == 0 {
		t.Fatalf("expected unique_conflict blocker, got %+v", conflictRes)
	}

	blockedCascade, err := rt.RecycleBin.PurgeWithDeletedChildren("suppliers", []string{sup.ID})
	if err != nil {
		t.Fatalf("PurgeWithDeletedChildren failed: %v", err)
	}
	if !blockedCascade.Blocked || blockedCascade.ErrorCode != "DEPENDENCY" {
		t.Fatalf("expected DEPENDENCY blocker while active shipment exists, got %+v", blockedCascade)
	}

	// Soft-delete the shipment, then cascade purge should delete both shipment and supplier
	if _, err := rt.DB.DB().Exec(`UPDATE shipments SET deleted_at = '2026-10-15T10:00:00Z', deleted_by = 'admin' WHERE id = ?`, shp.ID); err != nil {
		t.Fatalf("soft-delete shipment: %v", err)
	}
	inspected, err := rt.RecycleBin.InspectDeletedRecord("suppliers", sup.ID)
	if err != nil {
		t.Fatalf("inspect supplier: %v", err)
	}
	if inspected.CanPurgeDirect || !inspected.CanPurgeCascade || inspected.SoftDeletedChildCount != 1 {
		t.Fatalf("expected CanPurgeCascade=true with 1 soft-deleted child, got %+v", inspected)
	}

	okCascade, err := rt.RecycleBin.PurgeWithDeletedChildren("suppliers", []string{sup.ID})
	if err != nil || okCascade.Blocked || okCascade.ProcessedCount != 2 {
		t.Fatalf("expected cascade purge of 2 records, got %+v err=%v", okCascade, err)
	}
}

func TestRetentionPolicyOverviewBatchAndMultiPassExpiry(t *testing.T) {
	rt := setupRecycleEnv(t)

	if _, err := rt.RecycleBin.SaveRetentionPolicy(0, false); err == nil {
		t.Fatal("expected error for retentionDays=0")
	}
	// Keep auto-purge disabled while asserting pre-purge overview/filter queries so background startup catch-up cannot race.
	pol, err := rt.RecycleBin.SaveRetentionPolicy(15, false)
	if err != nil {
		t.Fatalf("SaveRetentionPolicy failed: %v", err)
	}
	if pol.RetentionDays != 15 || pol.AutoPurgeEnabled {
		t.Fatalf("unexpected retention policy: %+v", pol)
	}

	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Aged Vendor", Country: "US", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	shp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-AGE-1", InvoiceDate: "2026-01-01",
		GoodsCategory: "Parts", InvoiceValue: 500, InvoiceCurrency: "USD",
		Incoterm: "FOB", ShipmentMode: "AIR", ShipmentType: "STANDARD",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}
	et, err := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{Name: "Port Handling", DefaultIGSTRateBP: 1800, IsActive: true})
	if err != nil {
		t.Fatalf("create expense type: %v", err)
	}

	oldDate := time.Now().UTC().AddDate(0, 0, -40).Format("2006-01-02 15:04:05")
	recentDate := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)

	if _, err := rt.DB.DB().Exec(`UPDATE suppliers SET deleted_at = ?, deleted_by = 'alice' WHERE id = ?`, oldDate, sup.ID); err != nil {
		t.Fatalf("soft-delete supplier: %v", err)
	}
	if _, err := rt.DB.DB().Exec(`UPDATE shipments SET deleted_at = ?, deleted_by = 'alice' WHERE id = ?`, oldDate, shp.ID); err != nil {
		t.Fatalf("soft-delete shipment: %v", err)
	}
	if _, err := rt.DB.DB().Exec(`UPDATE expense_types SET deleted_at = ?, deleted_by = 'bob' WHERE id = ?`, recentDate, et.ID); err != nil {
		t.Fatalf("soft-delete expense_type: %v", err)
	}

	ov, err := rt.RecycleBin.GetOverview()
	if err != nil {
		t.Fatalf("GetOverview failed: %v", err)
	}
	if ov.TotalDeleted != 3 || ov.ExpiredCount != 2 || ov.TablesAffected != 3 {
		t.Fatalf("unexpected overview: %+v", ov)
	}

	filtered, err := rt.RecycleBin.QueryDeletedRecords(models.RecycleBinQueryRequest{
		TableName: "all",
		DeletedBy: "alice",
		AgeFilter: "expired",
		SortBy:    "deleted_at_asc",
		Page:      1,
		PageSize:  25,
	})
	if err != nil || filtered.Total != 2 {
		t.Fatalf("expected 2 filtered expired alice records, got total=%d err=%v", filtered.Total, err)
	}

	// Enable auto-purge and run scheduled retention runner -> should purge the 2 expired records (leaf-first multi-pass!)
	if _, err := rt.RecycleBin.SaveRetentionPolicy(15, true); err != nil {
		t.Fatalf("SaveRetentionPolicy enable failed: %v", err)
	}
	runner := recycle_bin.NewRetentionRunner(rt.RecycleBin)
	if err := runner.RunScheduledRetentionPurge(context.Background()); err != nil {
		t.Fatalf("RunScheduledRetentionPurge failed: %v", err)
	}
	cnt, err := rt.RecycleBin.GetRecycleBinDeletedCount()
	if err != nil || cnt != 1 {
		t.Fatalf("expected 1 remaining non-expired record after retention purge, got %d err=%v", cnt, err)
	}

	// Cross-table batch restore for the remaining expense type
	batchRes, err := rt.RecycleBin.RestoreBatch([]models.RecycleBinItemRef{{TableName: "expense_types", RecordID: et.ID}}, false)
	if err != nil || batchRes.ProcessedCount != 1 || batchRes.BlockedCount != 0 {
		t.Fatalf("RestoreBatch failed: %+v err=%v", batchRes, err)
	}

	hist, err := rt.RecycleBin.GetRecycleBinHistory(20)
	if err != nil || len(hist) < 2 {
		t.Fatalf("expected audit history entries, got %d err=%v", len(hist), err)
	}
}

func TestTallyForeignKeysReturnStructuredDependencyBlocks(t *testing.T) {
	rt := setupRecycleEnv(t)
	db := rt.DB.DB()

	sup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Tally Purge Guard Vendor",
		Country:      "Japan",
		Email:        "tally@purge.jp",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	shp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-TALLY-PRG-1",
		InvoiceDate:     "2026-10-20",
		GoodsCategory:   "Electronics",
		InvoiceValue:    8000,
		InvoiceCurrency: "USD",
		Incoterm:        "FOB",
		ShipmentMode:    "AIR",
		ShipmentType:    "STANDARD",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	if _, err := db.Exec(`
		INSERT INTO tally_supplier_mappings (id, supplier_id, tally_ledger_name, updated_at, updated_by)
		VALUES ('tsm-1', ?, 'Tally Purge Guard Vendor', '2026-12-16T10:00:00Z', 'admin')`, sup.ID,
	); err != nil {
		t.Fatalf("insert tally_supplier_mappings: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO tally_voucher_logs (
			id, shipment_id, entry_kind, voucher_type, voucher_date, total_amount_inr,
			primary_ref_no, narration, remote_id, status, request_xml, pushed_by, pushed_at
		) VALUES (
			'tvl-1', ?, 'INVOICE', 'Purchase', '2026-10-20', 650000,
			'INV-TALLY-PRG-1/20.10.26', 'Being goods imported', 'IMPMGR-test-tvl-1',
			'XML_EXPORTED', '<ENVELOPE/>', 'admin', '2026-12-16T10:00:00Z'
		)`, shp.ID,
	); err != nil {
		t.Fatalf("insert tally_voucher_logs: %v", err)
	}

	// Soft-delete shipment first, then supplier
	if _, err := db.Exec(`UPDATE shipments SET deleted_at = '2026-12-16T11:00:00Z', deleted_by = 'admin' WHERE id = ?`, shp.ID); err != nil {
		t.Fatalf("soft-delete shipment: %v", err)
	}
	if _, err := db.Exec(`UPDATE suppliers SET deleted_at = '2026-12-16T11:00:00Z', deleted_by = 'admin' WHERE id = ?`, sup.ID); err != nil {
		t.Fatalf("soft-delete supplier: %v", err)
	}

	// Purging shipment with a tally_voucher_logs row must return structured DEPENDENCY block (not raw SQLite FK error)
	shpPurge, err := rt.RecycleBin.PermanentlyDeleteRecords("shipments", []string{shp.ID})
	if err != nil {
		t.Fatalf("PermanentlyDeleteRecords(shipments) returned error: %v", err)
	}
	if !shpPurge.Blocked || shpPurge.ErrorCode != "DEPENDENCY" || !strings.HasPrefix(shpPurge.Message, "DEPENDENCY:") {
		t.Fatalf("expected structured DEPENDENCY block for shipment purge, got %+v", shpPurge)
	}
	if len(shpPurge.Dependencies) != 1 || shpPurge.Dependencies[0].ChildTable != "tally_voucher_logs" || shpPurge.Dependencies[0].ForeignKey != "shipment_id" {
		t.Fatalf("expected tally_voucher_logs.shipment_id dependency, got %+v", shpPurge.Dependencies)
	}

	// Cascade purge on shipment must also return DEPENDENCY block because tally_voucher_logs is non-soft-deletable
	shpCascade, err := rt.RecycleBin.PurgeWithDeletedChildren("shipments", []string{shp.ID})
	if err != nil {
		t.Fatalf("PurgeWithDeletedChildren(shipments) returned error: %v", err)
	}
	if !shpCascade.Blocked || shpCascade.ErrorCode != "DEPENDENCY" {
		t.Fatalf("expected DEPENDENCY block on cascade purge of shipment with tally_voucher_logs, got %+v", shpCascade)
	}

	// Purging supplier with a tally_supplier_mappings row (and soft-deleted shipment) must include tally_supplier_mappings
	supPurge, err := rt.RecycleBin.PermanentlyDeleteRecords("suppliers", []string{sup.ID})
	if err != nil {
		t.Fatalf("PermanentlyDeleteRecords(suppliers) returned error: %v", err)
	}
	if !supPurge.Blocked || supPurge.ErrorCode != "DEPENDENCY" || !strings.HasPrefix(supPurge.Message, "DEPENDENCY:") {
		t.Fatalf("expected structured DEPENDENCY block for supplier purge, got %+v", supPurge)
	}
	foundMappingDep := false
	for _, dep := range supPurge.Dependencies {
		if dep.ChildTable == "tally_supplier_mappings" && dep.ForeignKey == "supplier_id" {
			foundMappingDep = true
			break
		}
	}
	if !foundMappingDep {
		t.Fatalf("expected tally_supplier_mappings.supplier_id in supplier purge dependencies, got %+v", supPurge.Dependencies)
	}
}

func TestInspectDeletedBOECalculationDetectsShipmentConflict(t *testing.T) {
	rt := setupRecycleEnv(t)
	db := rt.DB.DB()

	sup, err := rt.Suppliers.Create(models.SupplierInput{
		SupplierName: "Conflict Vendor",
		Country:      "Korea",
		Email:        "conflict@vendor.kr",
		IsActive:     true,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	shp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID:      sup.ID,
		InvoiceNumber:   "INV-CONFLICT-1",
		InvoiceDate:     "2026-12-10",
		GoodsCategory:   "Parts",
		InvoiceValue:    1000,
		InvoiceCurrency: "USD",
		Incoterm:        "CIF",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('BOEC-ACT-1', ?, 'Conflict Vendor', 'INV-CONFLICT-1', 'Reconciled', '{}', '[]', '{}')`, shp.ID); err != nil {
		t.Fatalf("insert active calc: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json, deleted_at, deleted_by)
		VALUES ('BOEC-DEL-1', ?, 'Conflict Vendor', 'INV-CONFLICT-1', 'Reconciled', '{}', '[]', '{}', '2026-12-14T10:00:00Z', 'admin')`, shp.ID); err != nil {
		t.Fatalf("insert deleted calc: %v", err)
	}

	inspected, err := rt.RecycleBin.InspectDeletedRecord("boe_calculations", "BOEC-DEL-1")
	if err != nil {
		t.Fatalf("InspectDeletedRecord failed: %v", err)
	}
	if inspected.CanRestoreDirect {
		t.Fatalf("expected CanRestoreDirect=false when active calculation exists for shipment")
	}
	foundConflict := false
	for _, c := range inspected.Conflicts {
		if c.Constraint == "shipment_id" && c.ConflictingID == "BOEC-ACT-1" {
			foundConflict = true
			break
		}
	}
	if !foundConflict {
		t.Fatalf("expected shipment_id conflict with BOEC-ACT-1, got %+v", inspected.Conflicts)
	}
}
