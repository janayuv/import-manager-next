package reports_test

import (
	"database/sql"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/reports"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

func insertMonthlySupplier(t *testing.T, db *sql.DB, id, name, shortName string) {
	t.Helper()
	_, err := db.Exec(`
		INSERT INTO suppliers (id, supplier_name, short_name, country, email, is_active)
		VALUES (?, ?, ?, 'KR', ?, 1)`,
		id, name, shortName, id+"@example.com",
	)
	if err != nil {
		t.Fatalf("insert supplier %s: %v", id, err)
	}
}

func insertMonthlyShipment(
	t *testing.T,
	db *sql.DB,
	id, supplierID, invNo, invDate string,
	val float64,
	currency, goodsCategory, status, dateOfDelivery, factoryDeliveryDate string,
	isFrozen int,
	reportDesc *string,
) {
	t.Helper()
	var descVal any
	if reportDesc != nil {
		descVal = *reportDesc
	}
	_, err := db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, status,
			date_of_delivery, factory_delivery_date, is_frozen, report_description
		) VALUES (?, ?, ?, ?, ?, ?, ?, 'CIF', ?, ?, ?, ?, ?)`,
		id, supplierID, invNo, invDate, goodsCategory,
		val, currency, status, dateOfDelivery, factoryDeliveryDate, isFrozen, descVal,
	)
	if err != nil {
		t.Fatalf("insert shipment %s: %v", id, err)
	}
}

func insertMonthlyContainer(
	t *testing.T,
	db *sql.DB,
	id, shipmentID, containerNo, routeType, deliveryStatus, gateInDate, dateOfDelivery string,
) {
	t.Helper()
	_, err := db.Exec(`
		INSERT INTO shipment_containers (
			id, shipment_id, container_number, container_size_type,
			route_type, delivery_status, gate_in_date, date_of_delivery
		) VALUES (?, ?, ?, '40FT', ?, ?, ?, ?)`,
		id, shipmentID, containerNo, routeType, deliveryStatus, gateInDate, dateOfDelivery,
	)
	if err != nil {
		t.Fatalf("insert container %s: %v", id, err)
	}
}

func TestMonthlyImportReport_HeaderDateOverrideAndStaleGateIn(t *testing.T) {
	svc, db := setupReportsTest(t)
	insertMonthlySupplier(t, db, "SUP-1", "Alpha Corp", "Alpha")

	// 1. Header delivery date corrected later: container DIRECT Sep, header date_of_delivery Oct -> Oct only
	insertMonthlyShipment(t, db, "SHP-HDR", "SUP-1", "INV-HDR", "2026-09-01", 1000, "USD", "General", "delivered", "2026-10-05", "2026-10-05", 0, nil)
	insertMonthlyContainer(t, db, "CNT-HDR", "SHP-HDR", "CONT-1", "DIRECT", "DELIVERED", "", "2026-09-10")

	// 2. Container changed from warehouse to direct with old gate_in_date -> stale gate_in_date ignored -> Oct only
	insertMonthlyShipment(t, db, "SHP-STALE", "SUP-1", "INV-STALE", "2026-09-02", 2000, "USD", "General", "delivered", "2026-10-04", "", 0, nil)
	insertMonthlyContainer(t, db, "CNT-STALE", "SHP-STALE", "CONT-2", "DIRECT", "DELIVERED", "2026-09-12", "2026-10-04")

	sep, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 9})
	if err != nil {
		t.Fatalf("sep report: %v", err)
	}
	if len(sep.Rows) != 0 {
		t.Fatalf("expected 0 rows in Sep 2026, got %d: %+v", len(sep.Rows), sep.Rows)
	}

	oct, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 10})
	if err != nil {
		t.Fatalf("oct report: %v", err)
	}
	if len(oct.Rows) != 2 {
		t.Fatalf("expected 2 rows in Oct 2026, got %d", len(oct.Rows))
	}
}

func TestMonthlyImportReport_WarehouseAndMultiContainerRules(t *testing.T) {
	svc, db := setupReportsTest(t)
	insertMonthlySupplier(t, db, "SUP-1", "Test CNF Co., LTD.", "CNF Co Ltd")

	// 1. Warehouse in Sep, factory in Oct -> Sep only
	insertMonthlyShipment(t, db, "SHP-WH", "SUP-1", "INV-WH", "2026-08-25", 5000, "USD", "Non Woven", "delivered", "2026-10-06", "2026-10-06", 1, nil)
	insertMonthlyContainer(t, db, "CNT-WH", "SHP-WH", "WH-1", "WAREHOUSE", "DELIVERED", "2026-09-25", "2026-10-06")

	// 2. Multi-container in two months (Sep + Oct) -> Oct only (MAX)
	insertMonthlyShipment(t, db, "SHP-MC", "SUP-1", "INV-MC", "2026-09-05", 8000, "USD", "Non Woven", "delivered", "", "", 0, nil)
	insertMonthlyContainer(t, db, "CNT-MC-1", "SHP-MC", "MC-1", "WAREHOUSE", "IN_WAREHOUSE", "2026-09-28", "")
	insertMonthlyContainer(t, db, "CNT-MC-2", "SHP-MC", "MC-2", "DIRECT", "DELIVERED", "", "2026-10-03")

	// 3. Multi-container with one still PENDING -> excluded from both months
	insertMonthlyShipment(t, db, "SHP-PEND", "SUP-1", "INV-PEND", "2026-09-06", 9000, "USD", "Non Woven", "partially-delivered", "", "", 0, nil)
	insertMonthlyContainer(t, db, "CNT-P-1", "SHP-PEND", "P-1", "WAREHOUSE", "IN_WAREHOUSE", "2026-09-28", "")
	insertMonthlyContainer(t, db, "CNT-P-2", "SHP-PEND", "P-2", "DIRECT", "PENDING", "", "")

	sep, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 9})
	if err != nil {
		t.Fatalf("sep report: %v", err)
	}
	if len(sep.Rows) != 1 || sep.Rows[0].ShipmentID != "SHP-WH" {
		t.Fatalf("expected only SHP-WH in Sep 2026, got %+v", sep.Rows)
	}

	oct, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 10})
	if err != nil {
		t.Fatalf("oct report: %v", err)
	}
	if len(oct.Rows) != 1 || oct.Rows[0].ShipmentID != "SHP-MC" {
		t.Fatalf("expected only SHP-MC in Oct 2026, got %+v", oct.Rows)
	}
}

func TestMonthlyImportReport_MissingDateAndNoCartesianInflation(t *testing.T) {
	svc, db := setupReportsTest(t)
	insertMonthlySupplier(t, db, "SUP-1", "BS TECHNICS", "")

	// 1. Delivered without a date -> MissingDate
	insertMonthlyShipment(t, db, "SHP-NODATE", "SUP-1", "INV-ND", "2026-09-01", 1000, "USD", "General", "delivered", "", "", 0, nil)
	// 2. Delivered with corrupt date -> MissingDate (must not fail report)
	insertMonthlyShipment(t, db, "SHP-BADDATE", "SUP-1", "INV-BD", "2026-09-02", 2000, "USD", "General", "delivered", "not-a-date", "", 0, nil)
	// 3. Warehouse shipment with 2 arrived containers where 1 lacks usable date -> MissingDate
	insertMonthlyShipment(t, db, "SHP-PARTDATE", "SUP-1", "INV-PD", "2026-09-03", 3000, "USD", "General", "delivered", "", "", 0, nil)
	insertMonthlyContainer(t, db, "CNT-PD-1", "SHP-PARTDATE", "PD-1", "WAREHOUSE", "IN_WAREHOUSE", "2026-09-15", "")
	insertMonthlyContainer(t, db, "CNT-PD-2", "SHP-PARTDATE", "PD-2", "DIRECT", "DELIVERED", "", "")

	// 4. Valid shipment with 2 containers + 3 invoice line items -> 1 row, value counted once
	saved := "CHECKING FIXTURE"
	insertMonthlyShipment(t, db, "SHP-CART", "SUP-1", "INV-CART", "2026-09-08", 31647.90, "USD", "General", "delivered", "2026-09-20", "", 0, &saved)
	insertMonthlyContainer(t, db, "CNT-C1", "SHP-CART", "C-1", "DIRECT", "DELIVERED", "", "2026-09-18")
	insertMonthlyContainer(t, db, "CNT-C2", "SHP-CART", "C-2", "DIRECT", "DELIVERED", "", "2026-09-20")
	_, _ = db.Exec(`INSERT INTO invoices (id, shipment_id, status) VALUES ('INV-C1', 'SHP-CART', 'finalized')`)
	for _, itm := range []struct{ id, part, desc string }{
		{"ITM-1", "P1", "Part One"},
		{"ITM-2", "P2", "Part Two"},
		{"ITM-3", "P3", "Part Three"},
	} {
		_, _ = db.Exec(`INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, supplier_id, is_active) VALUES (?, ?, ?, 'PCS', 'USD', 10, '8482', 'SUP-1', 1)`, itm.id, itm.part, itm.desc)
		_, _ = db.Exec(`INSERT INTO invoice_line_items (id, invoice_id, item_id, quantity, unit_price) VALUES (?, 'INV-C1', ?, 10, 10)`, "LIN-"+itm.id, itm.id)
	}

	rep, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 9})
	if err != nil {
		t.Fatalf("get report: %v", err)
	}
	if len(rep.MissingDate) != 3 {
		t.Fatalf("expected 3 MissingDate shipments, got %d: %+v", len(rep.MissingDate), rep.MissingDate)
	}
	if len(rep.Rows) != 1 {
		t.Fatalf("expected 1 row (no cartesian multiplication), got %d", len(rep.Rows))
	}
	if rep.Rows[0].FCValue != 31647.90 {
		t.Fatalf("expected FCValue 31647.90, got %v", rep.Rows[0].FCValue)
	}
}

func TestMonthlyImportReport_SupplierGroupingCurrencyOrderAndExclusions(t *testing.T) {
	svc, db := setupReportsTest(t)
	insertMonthlySupplier(t, db, "SUP-KWC-1", "Korea Wecosta Co Ltd", "Korea wecosta")
	insertMonthlySupplier(t, db, "SUP-KWC-2", "Korea Wecosta Branch 2", "korea wecosta")
	insertMonthlySupplier(t, db, "SUP-NO-SHORT", "Effbe france", "")

	// Multi-currency for same resolved supplier name (case-insensitive) + EUR + JPY + cancelled + deleted
	insertMonthlyShipment(t, db, "S1", "SUP-KWC-1", "KWC-1", "2026-09-04", 45685560, "KRW", "Acoustic", "delivered", "2026-09-10", "", 0, nil)
	insertMonthlyShipment(t, db, "S2", "SUP-KWC-2", "KWC-2", "2026-09-11", 50518800, "krw", "Acoustic", "in-warehouse", "", "", 0, nil)
	insertMonthlyContainer(t, db, "C2", "S2", "CONT-S2", "WAREHOUSE", "IN_WAREHOUSE", "2026-09-15", "")
	insertMonthlyShipment(t, db, "S3", "SUP-KWC-1", "KWC-3", "2026-09-18", 19680, "USD", "Hose", "delivered", "2026-09-22", "", 0, nil)
	insertMonthlyShipment(t, db, "S4", "SUP-NO-SHORT", "462868", "2026-09-09", 7168, "EUR", "Membranes", "delivered", "2026-09-25", "", 0, nil)
	insertMonthlyShipment(t, db, "S5", "SUP-NO-SHORT", "462869", "2026-09-10", 100000, "JPY", "Membranes", "delivered", "2026-09-26", "", 0, nil)
	// Excluded: cancelled & soft-deleted
	insertMonthlyShipment(t, db, "S6", "SUP-NO-SHORT", "CANC-1", "2026-09-10", 999, "USD", "General", "cancelled", "2026-09-20", "", 0, nil)
	insertMonthlyShipment(t, db, "S7", "SUP-NO-SHORT", "DEL-1", "2026-09-10", 888, "USD", "General", "delivered", "2026-09-20", "", 0, nil)
	_, _ = db.Exec(`UPDATE shipments SET deleted_at = '2026-09-21' WHERE id = 'S7'`)

	rep, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 9})
	if err != nil {
		t.Fatalf("get report: %v", err)
	}
	if rep.TotalInvoices != 5 {
		t.Fatalf("expected 5 invoices (paid+unpaid, excl cancelled/deleted), got %d", rep.TotalInvoices)
	}

	// Summary: Effbe france (EUR), Effbe france (JPY), Korea wecosta (KRW merged from SUP-KWC-1 & SUP-KWC-2), Korea wecosta (USD) -> 4 rows
	if len(rep.Summary) != 4 {
		t.Fatalf("expected 4 summary rows, got %d: %+v", len(rep.Summary), rep.Summary)
	}
	foundKrwMerged := false
	for _, s := range rep.Summary {
		if s.Currency == "KRW" && s.InvoiceCount == 2 && s.TotalFCValue == 96204360 {
			foundKrwMerged = true
		}
	}
	if !foundKrwMerged {
		t.Fatalf("expected case-insensitive merged KRW summary row for Korea wecosta, got %+v", rep.Summary)
	}

	// Grand totals order: KRW, USD, EUR, JPY
	if len(rep.GrandTotals) != 4 {
		t.Fatalf("expected 4 currency grand totals, got %d", len(rep.GrandTotals))
	}
	gotOrder := []string{rep.GrandTotals[0].Currency, rep.GrandTotals[1].Currency, rep.GrandTotals[2].Currency, rep.GrandTotals[3].Currency}
	wantOrder := []string{"KRW", "USD", "EUR", "JPY"}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Fatalf("expected grand total order %v, got %v", wantOrder, gotOrder)
		}
	}
}

func TestMonthlyImportDescriptionSuggestionsAndUpdate(t *testing.T) {
	svc, db := setupReportsTest(t)
	insertMonthlySupplier(t, db, "SUP-A", "Supplier A", "")
	insertMonthlySupplier(t, db, "SUP-B", "Supplier B", "")
	insertMonthlySupplier(t, db, "SUP-C", "Supplier C", "")

	// 1. SUP-A has a previous saved description -> new shipment on SUP-A suggests it
	prev := "Non Woven"
	insertMonthlyShipment(t, db, "SHP-A-OLD", "SUP-A", "INV-A1", "2026-08-10", 100, "USD", "Raw Materials", "delivered", "2026-08-20", "", 0, &prev)
	insertMonthlyShipment(t, db, "SHP-A-NEW", "SUP-A", "INV-A2", "2026-09-05", 200, "USD", "Raw Materials", "delivered", "2026-09-15", "", 1, nil)

	// 2. SUP-B has no saved description, has 4 distinct items -> suggests max 3 distinct descriptions
	insertMonthlyShipment(t, db, "SHP-B", "SUP-B", "INV-B1", "2026-09-06", 300, "USD", "Spares", "delivered", "2026-09-16", "", 0, nil)
	_, _ = db.Exec(`INSERT INTO invoices (id, shipment_id, status) VALUES ('INV-B', 'SHP-B', 'finalized')`)
	for i, d := range []string{"Bolt M10", "Nut M10", "Bolt M10", "Washer", "Gasket"} {
		itmID := "ITMB-" + string(rune('1'+i))
		_, _ = db.Exec(`INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, supplier_id, is_active) VALUES (?, ?, ?, 'PCS', 'USD', 1, '7318', 'SUP-B', 1)`, itmID, "PB-"+string(rune('1'+i)), d)
		_, _ = db.Exec(`INSERT INTO invoice_line_items (id, invoice_id, item_id, quantity, unit_price) VALUES (?, 'INV-B', ?, 1, 1)`, "LB-"+string(rune('1'+i)), itmID)
	}

	// 3. SUP-C has neither saved description nor items -> falls back to goods_category
	insertMonthlyShipment(t, db, "SHP-C", "SUP-C", "INV-C1", "2026-09-07", 400, "USD", "Capital Goods", "delivered", "2026-09-17", "", 0, nil)

	rep, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 9})
	if err != nil {
		t.Fatalf("get report: %v", err)
	}
	if rep.UnconfirmedCount != 3 {
		t.Fatalf("expected 3 unconfirmed descriptions, got %d", rep.UnconfirmedCount)
	}

	byID := map[string]models.MonthlyImportAnnexureRow{}
	for _, r := range rep.Rows {
		byID[r.ShipmentID] = r
	}
	if byID["SHP-A-NEW"].SuggestedDescription != "Non Woven" || byID["SHP-A-NEW"].DescriptionConfirmed {
		t.Fatalf("expected SHP-A-NEW to suggest 'Non Woven' unconfirmed, got %+v", byID["SHP-A-NEW"])
	}
	if byID["SHP-B"].SuggestedDescription != "Bolt M10, Nut M10, Washer" {
		t.Fatalf("expected SHP-B max 3 distinct item descriptions, got %q", byID["SHP-B"].SuggestedDescription)
	}
	if byID["SHP-C"].SuggestedDescription != "Capital Goods" {
		t.Fatalf("expected SHP-C fallback to goods_category 'Capital Goods', got %q", byID["SHP-C"].SuggestedDescription)
	}

	// Update frozen shipment SHP-A-NEW -> succeeds, persists, and writes audit log
	upd, err := svc.UpdateShipmentReportDescription(models.UpdateReportDescriptionRequest{
		ShipmentID:  "SHP-A-NEW",
		Description: "  Confirmed Non Woven  ",
	})
	if err != nil {
		t.Fatalf("update frozen shipment report description: %v", err)
	}
	if !upd.DescriptionConfirmed || upd.Description != "Confirmed Non Woven" {
		t.Fatalf("unexpected update result: %+v", upd)
	}

	var auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'shipments' AND row_id = 'SHP-A-NEW' AND action = 'UPDATE'`).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("expected 1 audit_logs UPDATE row for SHP-A-NEW, got cnt=%d err=%v", auditCount, err)
	}

	// Verify confirmed in subsequent report fetch
	repAfter, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 9})
	if err != nil {
		t.Fatalf("get report after update: %v", err)
	}
	if repAfter.UnconfirmedCount != 2 {
		t.Fatalf("expected UnconfirmedCount=2 after confirming 1 row, got %d", repAfter.UnconfirmedCount)
	}

	// Permission check: read-only user cannot update
	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	// No active session on fresh secSvc -> must fail
	roSvc := reports.NewService(db, secSvc, auditSvc)
	if _, err := roSvc.UpdateShipmentReportDescription(models.UpdateReportDescriptionRequest{
		ShipmentID:  "SHP-B",
		Description: "Should fail",
	}); err == nil {
		t.Fatalf("expected unauthenticated UpdateShipmentReportDescription to fail")
	}
}

func TestMonthlyImportReport_SampleAndManualExclusions(t *testing.T) {
	svc, db := setupReportsTest(t)
	insertMonthlySupplier(t, db, "SUP-EXCL", "Sample Test Supplier", "Sample Sup")

	// 1. Auto-excluded by default category "sample" (case-insensitive)
	insertMonthlyShipment(t, db, "SHP-SMP", "SUP-EXCL", "INV-SMP-1", "2026-10-02", 500, "USD", "sample", "delivered", "2026-10-10", "", 1, nil)
	// 2. Normal commercial shipment included
	insertMonthlyShipment(t, db, "SHP-COM", "SUP-EXCL", "INV-COM-1", "2026-10-03", 2500, "USD", "Raw Materials", "delivered", "2026-10-12", "", 1, nil)

	rep1, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 10})
	if err != nil {
		t.Fatalf("get report 1: %v", err)
	}
	if rep1.TotalInvoices != 1 || len(rep1.Rows) != 1 || rep1.Rows[0].ShipmentID != "SHP-COM" {
		t.Fatalf("expected only SHP-COM in Rows, got %+v", rep1.Rows)
	}
	if rep1.ExcludedCount != 1 || len(rep1.Excluded) != 1 {
		t.Fatalf("expected 1 excluded shipment, got %d (%+v)", rep1.ExcludedCount, rep1.Excluded)
	}
	if rep1.Excluded[0].ShipmentID != "SHP-SMP" || rep1.Excluded[0].ExclusionSource != "category" {
		t.Fatalf("expected SHP-SMP excluded by category, got %+v", rep1.Excluded[0])
	}
	if len(rep1.GrandTotals) != 1 || rep1.GrandTotals[0].TotalFCValue != 2500 {
		t.Fatalf("expected GrandTotal USD=2500 (excluding sample), got %+v", rep1.GrandTotals)
	}

	// Restore frozen SHP-SMP manually -> mode "include"
	resInc, err := svc.SetShipmentPaymentReportExclusion(models.SetShipmentPaymentReportExclusionRequest{
		ShipmentID: "SHP-SMP",
		Mode:       "include",
	})
	if err != nil {
		t.Fatalf("restore frozen SHP-SMP: %v", err)
	}
	if resInc.Excluded || resInc.Mode != "include" {
		t.Fatalf("unexpected include result: %+v", resInc)
	}

	// Manually exclude frozen SHP-COM -> mode "exclude"
	resExc, err := svc.SetShipmentPaymentReportExclusion(models.SetShipmentPaymentReportExclusionRequest{
		ShipmentID: "SHP-COM",
		Mode:       "exclude",
	})
	if err != nil {
		t.Fatalf("exclude frozen SHP-COM: %v", err)
	}
	if !resExc.Excluded || resExc.Mode != "exclude" {
		t.Fatalf("unexpected exclude result: %+v", resExc)
	}

	rep2, err := svc.GetMonthlyImportReport(models.MonthlyImportReportRequest{Year: 2026, Month: 10})
	if err != nil {
		t.Fatalf("get report 2: %v", err)
	}
	if len(rep2.Rows) != 1 || rep2.Rows[0].ShipmentID != "SHP-SMP" {
		t.Fatalf("expected only restored SHP-SMP in Rows, got %+v", rep2.Rows)
	}
	if len(rep2.Excluded) != 1 || rep2.Excluded[0].ShipmentID != "SHP-COM" || rep2.Excluded[0].ExclusionSource != "manual" {
		t.Fatalf("expected SHP-COM manually excluded, got %+v", rep2.Excluded)
	}

	// Verify audit log recorded for exclusion updates
	var auditCnt int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'shipments' AND row_id IN ('SHP-SMP', 'SHP-COM') AND action = 'UPDATE'`).Scan(&auditCnt); err != nil || auditCnt != 2 {
		t.Fatalf("expected 2 audit_logs rows, got %d (err=%v)", auditCnt, err)
	}

	// Custom excluded categories via SetMonthlyImportExcludedCategories
	cats, err := svc.SetMonthlyImportExcludedCategories([]string{"Warranty Replacement", "  warranty replacement ", "FOC"})
	if err != nil {
		t.Fatalf("set excluded categories: %v", err)
	}
	if len(cats) != 2 || cats[0] != "Warranty Replacement" || cats[1] != "FOC" {
		t.Fatalf("expected deduplicated categories [Warranty Replacement, FOC], got %v", cats)
	}

	// Unauthenticated check
	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	roSvc := reports.NewService(db, secSvc, auditSvc)
	if _, err := roSvc.SetMonthlyImportExcludedCategories([]string{"Sample"}); err == nil {
		t.Fatalf("expected unauthenticated SetMonthlyImportExcludedCategories to fail")
	}
	if _, err := roSvc.SetShipmentPaymentReportExclusion(models.SetShipmentPaymentReportExclusionRequest{ShipmentID: "SHP-COM", Mode: "auto"}); err == nil {
		t.Fatalf("expected unauthenticated SetShipmentPaymentReportExclusion to fail")
	}
}
