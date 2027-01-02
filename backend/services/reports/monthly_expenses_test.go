package reports_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/reports"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

func TestResolveLedgerKey_AllStandardAndCustomTypes(t *testing.T) {
	explicit := map[string]string{
		"ET-OVERRIDE": models.ExpenseLedgerWarehouse,
	}

	cases := []struct {
		name         string
		etID         string
		etName       string
		shipMode     string
		shipType     string
		wantKey      string
		wantUnmapped bool
	}{
		{"LCL clearing", "ET-1", "Clearing & Forwarding LCL", "SEA", "LCL", models.ExpenseLedgerClearing, false},
		{"LCL liner charges", "ET-2", "LCL Charges", "SEA", "LCL", models.ExpenseLedgerLiner, false},
		{"LCL transport", "ET-3", "Transport Charges-LCL", "SEA", "LCL", models.ExpenseLedgerTransportation, false},
		{"LCL warehouse", "ET-4", "Warehouse Charges-LCL", "SEA", "LCL", models.ExpenseLedgerWarehouse, false},
		{"FCL CFS", "ET-5", "CFS Charges-FCL", "SEA", "FCL", models.ExpenseLedgerCFS, false},
		{"FCL clearing", "ET-6", "Clearing & Forwarding FCL", "SEA", "FCL", models.ExpenseLedgerClearing, false},
		{"FCL transport", "ET-7", "Transport Charges-FCL", "SEA", "FCL", models.ExpenseLedgerTransportation, false},
		{"FCL warehouse", "ET-8", "Warehouse Charges-FCL", "SEA", "FCL", models.ExpenseLedgerWarehouse, false},
		{"AIR clearing", "ET-9", "Clearing&Forwarding-Air", "AIR", "AIR CARGO", models.ExpenseLedgerClearing, false},
		{"AIR transport", "ET-10", "Transport Charges-Air", "AIR", "AIR CARGO", models.ExpenseLedgerTransportation, false},
		{"AIR warehouse", "ET-11", "Warehouse Charges-Air", "AIR", "AIR CARGO", models.ExpenseLedgerWarehouse, false},
		{"SEA freight", "ET-12", "Freight & Transport - Import SEA", "SEA", "FCL", models.ExpenseLedgerSeaFreight, false},
		{"AIR freight", "ET-13", "Freight & Transport - Import Air", "AIR", "AIR CARGO", models.ExpenseLedgerAirFreight, false},
		{"Liner explicit name", "ET-14", "Liner Charges", "SEA", "FCL", models.ExpenseLedgerLiner, false},
		{"Export clearance", "ET-15", "Export Clearance", "AIR", "EXPORT", models.ExpenseLedgerExportClearance, false},
		{"Explicit override beats keyword", "ET-OVERRIDE", "Air Freight", "AIR", "AIR CARGO", models.ExpenseLedgerWarehouse, false},
		{"Unknown custom type", "ET-CUSTOM", "Port Handling Misc", "SEA", "FCL", models.ExpenseLedgerOther, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotKey, gotUnmapped := reports.ResolveLedgerKey(tc.etID, tc.etName, tc.shipMode, tc.shipType, explicit)
			if gotKey != tc.wantKey || gotUnmapped != tc.wantUnmapped {
				t.Fatalf("ResolveLedgerKey(%q, %q) = (%q, %v), want (%q, %v)",
					tc.etID, tc.etName, gotKey, gotUnmapped, tc.wantKey, tc.wantUnmapped)
			}
		})
	}
}

func TestFormatShipmentCargoType(t *testing.T) {
	cases := []struct {
		name       string
		mode       string
		shipType   string
		containers []string
		want       string
	}{
		{"AIR mode", "AIR", "AIR CARGO", nil, "AIR"},
		{"Courier mode", "COURIER", "DHL", nil, "AIR"},
		{"LCL fallback", "SEA", "LCL", nil, "LCL"},
		{"Single 20FT", "SEA", "FCL", []string{"20FT"}, "20 FT"},
		{"Two 40FT", "SEA", "FCL", []string{"40FT", "40FT"}, "40 FTx2"},
		{"Four 40FT_HC", "SEA", "FCL", []string{"40FT_HC", "40FT_HC", "40FT_HC", "40FT_HC"}, "40 FTx4"},
		{"Mixed 20FT and 40FTx2", "SEA", "FCL", []string{"40FT", "20FT", "40FT"}, "20 FT, 40 FTx2"},
		{"Empty fallback", "SEA", "", nil, "SEA"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := reports.FormatShipmentCargoType(tc.mode, tc.shipType, tc.containers)
			if got != tc.want {
				t.Fatalf("FormatShipmentCargoType(%q, %q, %v) = %q, want %q",
					tc.mode, tc.shipType, tc.containers, got, tc.want)
			}
		})
	}
}

func TestComputeRollingPeriods_YearBoundary(t *testing.T) {
	got := reports.ComputeRollingPeriods(2026, 2, 4)
	if len(got) != 4 {
		t.Fatalf("expected 4 periods, got %d", len(got))
	}
	wantKeys := []string{"2025-11", "2025-12", "2026-01", "2026-02"}
	wantLabels := []string{"Nov-25", "Dec-25", "Jan-26", "Feb-26"}
	for i := range wantKeys {
		if got[i].Key != wantKeys[i] || got[i].Label != wantLabels[i] {
			t.Fatalf("period[%d] = (%q, %q), want (%q, %q)",
				i, got[i].Key, got[i].Label, wantKeys[i], wantLabels[i])
		}
	}
}

func seedMonthlyExpenseTestData(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		// Suppliers
		`INSERT INTO suppliers (id, supplier_name, short_name, country, email, is_active) VALUES ('SUP-INZI', 'Inzi controls korea', 'Inzi', 'KR', 'inzi@test.com', 1)`,
		`INSERT INTO suppliers (id, supplier_name, short_name, country, email, is_active) VALUES ('SUP-CNF', 'CNF Co Ltd', 'CNF', 'CZ', 'cnf@test.com', 1)`,
		// Service providers
		`INSERT INTO service_providers (id, name, state, gst_treatment) VALUES ('SP-MANTHRA', 'Manthra', 'Tamil Nadu', 'AUTO')`,
		`INSERT INTO service_providers (id, name, state, gst_treatment) VALUES ('SP-DPW', 'DP World', 'Tamil Nadu', 'AUTO')`,
		`INSERT INTO service_providers (id, name, state, gst_treatment) VALUES ('SP-MOVEMAX', 'Movemax', 'Tamil Nadu', 'AUTO')`,
		// Expense types
		`INSERT INTO expense_types (id, name) VALUES ('ET-CHA-FCL', 'Clearing & Forwarding FCL')`,
		`INSERT INTO expense_types (id, name) VALUES ('ET-CFS-FCL', 'CFS Charges-FCL')`,
		`INSERT INTO expense_types (id, name) VALUES ('ET-AIR-FRT', 'Freight & Transport - Import Air')`,
		`INSERT INTO expense_types (id, name) VALUES ('ET-CUSTOM', 'Port Handling Misc')`,
		// Shipments
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, date_of_delivery, report_description)
		 VALUES ('SHP-1', 'SUP-INZI', 'ICKO-CHEN260918', '2026-09-18', 'Components', 10000, 'USD', 'CIF', 'SEA', 'FCL', 'delivered', '2026-10-25', 'Components')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, date_of_delivery, report_description)
		 VALUES ('SHP-2', 'SUP-CNF', 'CNF-2610-02', '2026-10-15', 'Non Woven', 20000, 'EUR', 'FOB', 'SEA', 'FCL', 'delivered', '2026-11-12', 'Non Woven')`,
		`INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, shipment_type, status, date_of_delivery, report_description)
		 VALUES ('SHP-3', 'SUP-INZI', 'ICK-ICI261030AIM', '2026-10-30', 'Manifold inlet', '5000', 'USD', 'EXW', 'AIR', 'AIR CARGO', 'delivered', '2026-11-05', 'Manifold inlet')`,
		// Containers for SHP-2 (40 FTx2) and SHP-1 (40 FT)
		`INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type, route_type, delivery_status) VALUES ('CNT-1', 'SHP-1', 'CONT1', '40FT', 'DIRECT', 'DELIVERED')`,
		`INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type, route_type, delivery_status) VALUES ('CNT-2', 'SHP-2', 'CONT2', '40FT_HC', 'DIRECT', 'DELIVERED')`,
		`INSERT INTO shipment_containers (id, shipment_id, container_number, container_size_type, route_type, delivery_status) VALUES ('CNT-3', 'SHP-2', 'CONT3', '40FT_HC', 'DIRECT', 'DELIVERED')`,
		// Oct-26 invoice (prior month)
		`INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, total_amount, total_amount_paise, net_amount_paise)
		 VALUES ('EI-OCT', 'SHP-1', 'SP-DPW', 'DPW-OCT-1', '2026-10-20', 11800, 1180000, 1160000)`,
		`INSERT INTO expenses (id, expense_invoice_id, shipment_id, service_provider_id, invoice_no, invoice_date, expense_type_id, amount, amount_paise, cgst_amount_paise, sgst_amount_paise, total_amount_paise, net_amount_paise)
		 VALUES ('EX-OCT', 'EI-OCT', 'SHP-1', 'SP-DPW', 'DPW-OCT-1', '2026-10-20', 'ET-CFS-FCL', 10000, 1000000, 90000, 90000, 1180000, 1160000)`,
		// Nov-26 invoice 1: Direct DP World CFS on SHP-2
		`INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, total_amount, total_amount_paise, net_amount_paise)
		 VALUES ('EI-NOV-1', 'SHP-2', 'SP-DPW', 'DPW-NOV-1', '2026-11-10', 28320, 2832000, 2784000)`,
		`INSERT INTO expenses (id, expense_invoice_id, shipment_id, service_provider_id, invoice_no, invoice_date, expense_type_id, amount, amount_paise, cgst_amount_paise, sgst_amount_paise, total_amount_paise, net_amount_paise)
		 VALUES ('EX-NOV-1', 'EI-NOV-1', 'SHP-2', 'SP-DPW', 'DPW-NOV-1', '2026-11-10', 'ET-CFS-FCL', 24000, 2400000, 216000, 216000, 2832000, 2784000)`,
		// Nov-26 invoice 2: Paid by CHA Manthra (CFS reimbursed for DP World) + Manthra Clearing
		`INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, is_paid_by_clearing_agent, clearing_agent_id, cha_reimburse_invoice_no, total_amount, total_amount_paise, net_amount_paise)
		 VALUES ('EI-NOV-2', 'SHP-1', 'SP-DPW', 'DPW-REIMB-1', '2026-11-15', 1, 'SP-MANTHRA', 'MNT-R-1', 20650, 2065000, 2030000)`,
		`INSERT INTO expenses (id, expense_invoice_id, shipment_id, service_provider_id, invoice_no, invoice_date, expense_type_id, amount, amount_paise, cgst_amount_paise, sgst_amount_paise, total_amount_paise, net_amount_paise)
		 VALUES ('EX-NOV-2', 'EI-NOV-2', 'SHP-1', 'SP-DPW', 'DPW-REIMB-1', '2026-11-15', 'ET-CFS-FCL', 17500, 1750000, 157500, 157500, 2065000, 2030000)`,
		`INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, total_amount, total_amount_paise, net_amount_paise)
		 VALUES ('EI-NOV-3', 'SHP-2', 'SP-MANTHRA', 'MNT-NOV-1', '2026-11-16', 32627, 3262700, 3207400)`,
		`INSERT INTO expenses (id, expense_invoice_id, shipment_id, service_provider_id, invoice_no, invoice_date, expense_type_id, amount, amount_paise, cgst_amount_paise, sgst_amount_paise, total_amount_paise, net_amount_paise)
		 VALUES ('EX-NOV-3', 'EI-NOV-3', 'SHP-2', 'SP-MANTHRA', 'MNT-NOV-1', '2026-11-16', 'ET-CHA-FCL', 27650, 2765000, 248850, 248850, 3262700, 3207400)`,
		// Nov-26 invoice 4: Movemax Air Freight + Unmapped custom type
		`INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, total_amount, total_amount_paise, net_amount_paise)
		 VALUES ('EI-NOV-4', 'SHP-3', 'SP-MOVEMAX', 'MM-NOV-1', '2026-11-18', 85833, 8583300, 8483300)`,
		`INSERT INTO expenses (id, expense_invoice_id, shipment_id, service_provider_id, invoice_no, invoice_date, expense_type_id, amount, amount_paise, igst_amount_paise, total_amount_paise, net_amount_paise)
		 VALUES ('EX-NOV-4A', 'EI-NOV-4', 'SHP-3', 'SP-MOVEMAX', 'MM-NOV-1', '2026-11-18', 'ET-AIR-FRT', 70000, 7000000, 583300, 7583300, 7483300)`,
		`INSERT INTO expenses (id, expense_invoice_id, shipment_id, service_provider_id, invoice_no, invoice_date, expense_type_id, amount, amount_paise, igst_amount_paise, total_amount_paise, net_amount_paise)
		 VALUES ('EX-NOV-4B', 'EI-NOV-4', 'SHP-3', 'SP-MOVEMAX', 'MM-NOV-1', '2026-11-18', 'ET-CUSTOM', 10000, 1000000, 0, 1000000, 1000000)`,
		// Soft-deleted invoice in Nov-26 (must be excluded)
		`INSERT INTO expense_invoices (id, shipment_id, service_provider_id, invoice_no, invoice_date, total_amount, total_amount_paise, net_amount_paise, deleted_at, deleted_by)
		 VALUES ('EI-DEL', 'SHP-1', 'SP-DPW', 'DPW-DEL', '2026-11-20', 99999, 9999900, 9999900, '2026-11-21', 'admin')`,
		`INSERT INTO expenses (id, expense_invoice_id, shipment_id, service_provider_id, invoice_no, invoice_date, expense_type_id, amount, amount_paise, total_amount_paise, net_amount_paise, deleted_at, deleted_by)
		 VALUES ('EX-DEL', 'EI-DEL', 'SHP-1', 'SP-DPW', 'DPW-DEL', '2026-11-20', 'ET-CFS-FCL', 99999, 9999900, 9999900, 9999900, '2026-11-21', 'admin')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("seed failed (%s): %v", s, err)
		}
	}
}

func TestGetMonthlyExpenseReport_GrossBasicNetAndReconciliation(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	// Gross (default)
	grossRep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11, MonthsCount: 4})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport gross: %v", err)
	}
	if !grossRep.Reconciled {
		t.Fatalf("expected Reconciled=true for gross report")
	}
	// Nov-26 gross = 2832000 + 2065000 + 3262700 + 8583300 = 16743000
	if grossRep.SelectedMonthGrandTotalPaise != 16743000 {
		t.Fatalf("expected gross total 16743000, got %d", grossRep.SelectedMonthGrandTotalPaise)
	}

	// Basic
	basicRep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11, AmountBasis: "basic"})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport basic: %v", err)
	}
	if !basicRep.Reconciled || basicRep.SelectedMonthGrandTotalPaise != 14915000 {
		t.Fatalf("expected basic reconciled total 14915000, got %d (reconciled=%v)", basicRep.SelectedMonthGrandTotalPaise, basicRep.Reconciled)
	}

	// Net
	netRep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11, AmountBasis: "net"})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport net: %v", err)
	}
	if !netRep.Reconciled || netRep.SelectedMonthGrandTotalPaise != 16504700 {
		t.Fatalf("expected net reconciled total 16504700, got %d (reconciled=%v)", netRep.SelectedMonthGrandTotalPaise, netRep.Reconciled)
	}
}

func TestGetMonthlyExpenseReport_CHAAttributionModes(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	// billing_party (default): EI-NOV-2 (paid by CHA Manthra) goes to Manthra ONLY
	bpRep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11, AttributionMode: "billing_party"})
	if err != nil {
		t.Fatalf("billing_party: %v", err)
	}
	totals := map[string]int64{}
	for _, ps := range bpRep.ProviderSheets {
		totals[ps.ProviderName] = ps.ImportTotalPaise
	}
	if totals["Manthra"] != 5327700 || totals["DP World"] != 2832000 {
		t.Fatalf("unexpected billing_party totals: %+v", totals)
	}

	// service_provider: EI-NOV-2 goes to DP World ONLY
	spRep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11, AttributionMode: "service_provider"})
	if err != nil {
		t.Fatalf("service_provider: %v", err)
	}
	spTotals := map[string]int64{}
	for _, ps := range spRep.ProviderSheets {
		spTotals[ps.ProviderName] = ps.ImportTotalPaise
	}
	if spTotals["Manthra"] != 3262700 || spTotals["DP World"] != 4897000 {
		t.Fatalf("unexpected service_provider totals: %+v", spTotals)
	}
}

func TestGetMonthlyExpenseReport_UnmappedTypePreserved(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	rep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport: %v", err)
	}
	if len(rep.UnmappedTypes) != 1 || rep.UnmappedTypes[0].ExpenseTypeName != "Port Handling Misc" || rep.UnmappedTypes[0].TotalPaise != 1000000 {
		t.Fatalf("expected 1 unmapped type Port Handling Misc (1000000), got %+v", rep.UnmappedTypes)
	}
	var foundOther bool
	for _, r := range rep.AnalysisRows {
		if r.LedgerKey == models.ExpenseLedgerOther {
			foundOther = true
			if r.SelectedMonthPaise != 1000000 {
				t.Fatalf("expected OTHER selected month 1000000, got %d", r.SelectedMonthPaise)
			}
		}
	}
	if !foundOther {
		t.Fatalf("expected OTHER row in AnalysisRows")
	}
}

func TestGetMonthlyExpenseReport_ZeroSalesAndMultiMonthWindow(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	rep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11, MonthsCount: 4})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport: %v", err)
	}
	if len(rep.Periods) != 4 {
		t.Fatalf("expected 4 periods, got %d", len(rep.Periods))
	}
	if rep.Periods[2].Key != "2026-10" || rep.Periods[2].TotalPaise != 1180000 {
		t.Fatalf("expected Oct-26 total 1180000, got %+v", rep.Periods[2])
	}
	if rep.Periods[3].HasSales || rep.Periods[3].ExpensePctOfSales != nil {
		t.Fatalf("expected zero-sales period to have HasSales=false and ExpensePctOfSales=nil, got %+v", rep.Periods[3])
	}
}

func TestGetMonthlyExpenseReport_ExportEntriesMergedIntoForwarderSheet(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	_, err := db.Exec(`
		INSERT INTO monthly_expense_export_entries (id, year, month, supplier_name, invoice_no, material, forwarder_name, amount_paise, remarks, created_at, updated_at, updated_by)
		VALUES
			('EXP-1', 2026, 11, 'INZI Controls - Korea', 'INZI-R&D-049', 'CHC Gasket', 'Movemax', 6416100, '', '2026-11-20', '2026-11-20', 'admin'),
			('EXP-2', 2026, 11, 'INZI Controls - Korea', 'INZI-EXP-02', 'Samples', 'DHL Export', 1250000, '', '2026-11-21', '2026-11-21', 'admin')
	`)
	if err != nil {
		t.Fatalf("insert export entries: %v", err)
	}

	rep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport: %v", err)
	}
	if !rep.Reconciled {
		t.Fatalf("expected Reconciled=true with export entries")
	}
	if rep.SelectedMonthExportTotalPaise != 7666100 {
		t.Fatalf("expected export total 7666100, got %d", rep.SelectedMonthExportTotalPaise)
	}

	var movemaxFound, dhlFound bool
	for _, ps := range rep.ProviderSheets {
		if ps.ProviderName == "Movemax" {
			movemaxFound = true
			if len(ps.ExportRows) != 1 || ps.ExportTotalPaise != 6416100 {
				t.Fatalf("expected Movemax export row merged, got %+v", ps)
			}
		}
		if ps.ProviderName == "DHL Export" {
			dhlFound = true
			if len(ps.Rows) != 0 || ps.ExportTotalPaise != 1250000 {
				t.Fatalf("expected export-only DHL Export sheet, got %+v", ps)
			}
		}
	}
	if !movemaxFound || !dhlFound {
		t.Fatalf("expected both Movemax (%v) and DHL Export (%v) sheets", movemaxFound, dhlFound)
	}
}

func TestMonthlyExpenseLedgerMappings_SaveAndOverrideReport(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	// Override ET-CUSTOM to WAREHOUSE
	mappings, err := svc.SaveMonthlyExpenseLedgerMappings(models.SaveMonthlyExpenseLedgerMappingsRequest{
		Mappings: []models.MonthlyExpenseLedgerMappingItem{
			{ExpenseTypeID: "ET-CUSTOM", LedgerKey: models.ExpenseLedgerWarehouse},
		},
	})
	if err != nil {
		t.Fatalf("SaveMonthlyExpenseLedgerMappings: %v", err)
	}
	if len(mappings) < 4 {
		t.Fatalf("expected >=4 expense types in mapping list, got %d", len(mappings))
	}

	rep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport: %v", err)
	}
	if len(rep.UnmappedTypes) != 0 {
		t.Fatalf("expected 0 unmapped types after override, got %+v", rep.UnmappedTypes)
	}
	var whVal int64
	for _, r := range rep.AnalysisRows {
		if r.LedgerKey == models.ExpenseLedgerWarehouse {
			whVal = r.SelectedMonthPaise
		}
	}
	if whVal != 1000000 {
		t.Fatalf("expected WAREHOUSE 1000000 after override, got %d", whVal)
	}

	// Clear override -> reverts to OTHER/unmapped
	if _, err := svc.SaveMonthlyExpenseLedgerMappings(models.SaveMonthlyExpenseLedgerMappingsRequest{
		Mappings: []models.MonthlyExpenseLedgerMappingItem{
			{ExpenseTypeID: "ET-CUSTOM", LedgerKey: ""},
		},
	}); err != nil {
		t.Fatalf("clear mapping: %v", err)
	}
	rep2, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport after clear: %v", err)
	}
	if len(rep2.UnmappedTypes) != 1 {
		t.Fatalf("expected 1 unmapped type after clear, got %+v", rep2.UnmappedTypes)
	}
}

func TestMonthlyExpensePeriodMeta_SaveSalesAndRemarks(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	if err := svc.SaveMonthlyExpensePeriodMeta(models.SaveMonthlyExpensePeriodMetaRequest{
		Year:       2026,
		Month:      11,
		SalesPaise: 500000000, // INR 5,000,000
		Remarks: map[string]string{
			models.ExpenseLedgerAirFreight: "WTCA rush",
		},
	}); err != nil {
		t.Fatalf("SaveMonthlyExpensePeriodMeta: %v", err)
	}

	rep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport: %v", err)
	}
	sel := rep.Periods[len(rep.Periods)-1]
	if !sel.HasSales || sel.SalesPaise != 500000000 || sel.ExpensePctOfSales == nil {
		t.Fatalf("expected SalesPaise=500000000 and non-nil pct, got %+v", sel)
	}
	if rep.AnalysisRows[0].Remark != "WTCA rush" {
		t.Fatalf("expected AIR_FREIGHT remark 'WTCA rush', got %q", rep.AnalysisRows[0].Remark)
	}
}

func TestMonthlyExpenseExportEntries_CRUDAndSoftDelete(t *testing.T) {
	svc, db := setupReportsTest(t)
	seedMonthlyExpenseTestData(t, db)

	created, err := svc.UpsertMonthlyExpenseExportEntry(models.MonthlyExpenseExportEntryInput{
		Year:          2026,
		Month:         11,
		SupplierName:  "INZI Controls - Korea",
		InvoiceNo:     "EXP-100",
		Material:      "Samples",
		ForwarderName: "Movemax",
		AmountPaise:   500000,
	})
	if err != nil || created.ID == "" {
		t.Fatalf("create export entry: %v", err)
	}

	updated, err := svc.UpsertMonthlyExpenseExportEntry(models.MonthlyExpenseExportEntryInput{
		ID:            created.ID,
		Year:          2026,
		Month:         11,
		SupplierName:  "INZI Controls - Korea",
		InvoiceNo:     "EXP-100",
		Material:      "Samples v2",
		ForwarderName: "Movemax",
		AmountPaise:   750000,
	})
	if err != nil || updated.AmountPaise != 750000 {
		t.Fatalf("update export entry: %v (%+v)", err, updated)
	}

	if err := svc.DeleteMonthlyExpenseExportEntry(created.ID); err != nil {
		t.Fatalf("DeleteMonthlyExpenseExportEntry: %v", err)
	}

	rep, err := svc.GetMonthlyExpenseReport(models.MonthlyExpenseReportRequest{Year: 2026, Month: 11})
	if err != nil {
		t.Fatalf("GetMonthlyExpenseReport: %v", err)
	}
	if rep.SelectedMonthExportTotalPaise != 0 {
		t.Fatalf("expected export total 0 after soft delete, got %d", rep.SelectedMonthExportTotalPaise)
	}

	var auditCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'monthly_expense_export_entries'`).Scan(&auditCount); err != nil || auditCount < 3 {
		t.Fatalf("expected >=3 audit log entries for export CRUD, got %d (err=%v)", auditCount, err)
	}
}

func TestMonthlyExpenseReport_RBAC(t *testing.T) {
	_, db := setupReportsTest(t)
	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	// Authenticate as admin, then downgrade admin role to viewer for this test DB
	if _, err := secSvc.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if err := secSvc.AssignUserRole("admin", "viewer"); err != nil {
		t.Fatalf("AssignUserRole: %v", err)
	}
	if err := secSvc.Logout(); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := secSvc.Authenticate("admin", "StrongPass1!", false); err != nil {
		t.Fatalf("re-authenticate as viewer: %v", err)
	}
	viewerSvc := reports.NewService(db, secSvc, auditSvc)

	if _, err := viewerSvc.ListMonthlyExpenseLedgerMappings(); err != nil {
		t.Fatalf("expected viewer to read mappings, got: %v", err)
	}

	if err := func() error {
		_, e := viewerSvc.SaveMonthlyExpenseLedgerMappings(models.SaveMonthlyExpenseLedgerMappingsRequest{})
		return e
	}(); err == nil || !strings.Contains(err.Error(), "missing permission") {
		t.Fatalf("expected permission error on SaveMonthlyExpenseLedgerMappings, got: %v", err)
	}
	if err := viewerSvc.SaveMonthlyExpensePeriodMeta(models.SaveMonthlyExpensePeriodMetaRequest{Year: 2026, Month: 11}); err == nil || !strings.Contains(err.Error(), "missing permission") {
		t.Fatalf("expected permission error on SaveMonthlyExpensePeriodMeta, got: %v", err)
	}
	if _, err := viewerSvc.UpsertMonthlyExpenseExportEntry(models.MonthlyExpenseExportEntryInput{Year: 2026, Month: 11, AmountPaise: 100}); err == nil || !strings.Contains(err.Error(), "missing permission") {
		t.Fatalf("expected permission error on UpsertMonthlyExpenseExportEntry, got: %v", err)
	}
	if err := viewerSvc.DeleteMonthlyExpenseExportEntry("nonexistent"); err == nil || !strings.Contains(err.Error(), "missing permission") {
		t.Fatalf("expected permission error on DeleteMonthlyExpenseExportEntry, got: %v", err)
	}
}
