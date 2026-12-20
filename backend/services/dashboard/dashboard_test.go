package dashboard_test

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/models"
)

func setupDashEnv(t *testing.T) *bootstrap.Runtime {
	t.Helper()
	t.Setenv("IMPORT_MANAGER_DB_KEY", "dash-test-secret-0123456789abcdef")
	dir := filepath.Join(t.TempDir(), "appdata")
	rt, err := bootstrap.Initialize(nil, dir)
	if err != nil {
		t.Fatalf("bootstrap failed: %v", err)
	}
	t.Cleanup(func() { _ = rt.Shutdown() })

	if _, err := rt.Security.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup failed: %v", err)
	}
	return rt
}

func TestRealDashboardKPIsFYFilteringCacheAndSettings(t *testing.T) {
	rt := setupDashEnv(t)

	// 1. Fresh DB has 0 shipments, 0 import value, 0 duty (no fabricated metrics).
	emptyOv, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all"})
	if err != nil {
		t.Fatalf("GetOverview empty failed: %v", err)
	}
	if emptyOv.KPIs.TotalShipments != 0 || emptyOv.KPIs.TotalImportValueINR != 0 || emptyOv.KPIs.TotalCustomsDutyINR != 0 {
		t.Fatalf("expected zero operational counts on empty DB, got %+v", emptyOv.KPIs)
	}

	// Second call within 180s hits dashboard_metrics_cache
	cachedOv, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all"})
	if err != nil {
		t.Fatalf("cached GetOverview failed: %v", err)
	}
	if !cachedOv.CacheHit {
		t.Fatalf("expected CacheHit=true within 180s TTL")
	}

	// 2. Seed two shipments in separate FYs: FY 2025-26 (May 2025) vs FY 2026-27 (Apr 2026)
	sup, _ := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Festo AG", Country: "Germany", IsActive: true})
	item, _ := rt.Items.Create(models.ItemInput{
		PartNumber: "FES-1", ItemDescription: "Cylinder", Unit: "PCS", Currency: "EUR",
		UnitPrice: 100, HSNCode: "8412", SupplierID: sup.ID, IsActive: true, BCD: "7.5", SWS: "10", IGST: "18",
	})
	sh25, _ := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-25", InvoiceDate: "2025-05-10",
		GoodsCategory: "Machinery", InvoiceValue: 100, InvoiceCurrency: "EUR", Incoterm: "CIF",
		Status: "delivered",
	})
	sh26, _ := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-26", InvoiceDate: "2026-04-15",
		GoodsCategory: "Machinery", InvoiceValue: 200, InvoiceCurrency: "EUR", Incoterm: "CIF",
		ETA: "2025-01-01", Status: "in-transit",
	})
	_, _ = rt.InvoiceWizard.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh26.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: item.ID, Quantity: 2, UnitPrice: 100, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18}},
	})
	// While sh26 is still in-transit with ETA in the past, it counts as overdue ETA.
	ov26PreBOE, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "2026-27", ForceRefresh: true})
	if err != nil {
		t.Fatalf("GetOverview 2026-27 pre-BOE failed: %v", err)
	}
	if ov26PreBOE.KPIs.TotalShipments != 1 || ov26PreBOE.KPIs.PendingShipments != 1 || ov26PreBOE.KPIs.OverdueETACount != 1 {
		t.Fatalf("unexpected pre-BOE FY 2026-27 shipment counts: %+v", ov26PreBOE.KPIs)
	}

	ctx26, _ := rt.BOEEntry.LoadShipmentContext(sh26.ID)
	ctx26.Params.ExchangeRate = 90
	_, _ = rt.BOEEntry.SaveCalculation(ctx26.Params)

	sp, _ := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{Name: "UPS India"})
	et, _ := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{Name: "Freight", IsActive: true})
	_, _ = rt.Expenses.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID: sh26.ID, ServiceProviderID: sp.ID, InvoiceNo: "UPS-26", InvoiceDate: "2026-04-20",
		Lines: []models.ExpenseLineInput{{ExpenseTypeID: et.ID, AmountPaise: 500000}}, // ₹5,000
	})
	_ = sh25

	if err := rt.Dashboard.InvalidateCache(); err != nil {
		t.Fatalf("InvalidateCache failed: %v", err)
	}

	ov26, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "2026-27"})
	if err != nil {
		t.Fatalf("GetOverview 2026-27 failed: %v", err)
	}
	// After SaveCalculation transitions sh26 to customs-clearance, it is no longer counted as overdue pre-arrival ETA.
	if ov26.KPIs.TotalShipments != 1 || ov26.KPIs.PendingShipments != 1 || ov26.KPIs.OverdueETACount != 0 {
		t.Fatalf("unexpected FY 2026-27 shipment counts: %+v", ov26.KPIs)
	}
	if math.Abs(ov26.KPIs.TotalImportValueINR-18000.0) > 0.01 || math.Abs(ov26.KPIs.TotalBasicExpensesINR-5000.0) > 0.01 {
		t.Fatalf("unexpected FY 2026-27 financials: %+v", ov26.KPIs)
	}

	ovAll, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all", ForceRefresh: true})
	if err != nil {
		t.Fatalf("GetOverview all failed: %v", err)
	}
	if ovAll.KPIs.TotalShipments != 2 || ovAll.KPIs.CompletedShipments != 1 {
		t.Fatalf("expected 2 total / 1 completed under FY=all, got %+v", ovAll.KPIs)
	}
	if len(ovAll.RecentActivity) > 5 {
		t.Fatalf("expected RecentActivity to be at most 5 items, got %d", len(ovAll.RecentActivity))
	}

	snapDate, err := rt.Dashboard.RebuildDailySnapshot()
	if err != nil || snapDate == "" {
		t.Fatalf("RebuildDailySnapshot failed: date=%q err=%v", snapDate, err)
	}

	// 3. Settings invariants & persistence
	prof, err := rt.Settings.GetProfile()
	if err != nil {
		t.Fatalf("GetProfile failed: %v", err)
	}
	prof.Theme = "steel"
	prof.Mode = "dark"
	prof.LineTotalDecimals = 0
	prof.Modules["shipment"].FieldCases["shipmentType"] = "lowercase" // must be forced back to uppercase

	saved, err := rt.Settings.SaveProfile(prof)
	if err != nil {
		t.Fatalf("SaveProfile failed: %v", err)
	}
	if saved.Theme != "steel" || saved.LineTotalDecimals != 0 || saved.Modules["shipment"].FieldCases["shipmentType"] != "uppercase" {
		t.Fatalf("settings invariant failed: %+v", saved)
	}

	bad := prof
	bad.LineTotalDecimals = 3
	if _, err := rt.Settings.SaveProfile(bad); err == nil {
		t.Fatalf("expected validation error for lineTotalDecimals=3")
	}
}

func TestDashboardOverdueInsuranceAlert(t *testing.T) {
	rt := setupDashEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Bosch GmbH", Country: "Germany", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier failed: %v", err)
	}
	sh, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-INS-1", InvoiceDate: time.Now().UTC().Format("2006-01-02"),
		GoodsCategory: "Machinery", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "FOB",
		Status: "in-transit",
	})
	if err != nil {
		t.Fatalf("create shipment failed: %v", err)
	}

	tenDaysAgo := time.Now().UTC().AddDate(0, 0, -10).Format("2006-01-02")
	if _, err := rt.DB.DB().Exec(`
		INSERT INTO shipment_insurance_intimations (id, shipment_id, incoterm, is_buyer_scope, decision, email_sent_at, policy_number)
		VALUES ('sii-overdue-1', ?, 'FOB', 1, 'APPLY', ?, '')`,
		sh.ID, tenDaysAgo,
	); err != nil {
		t.Fatalf("insert shipment_insurance_intimations failed: %v", err)
	}

	overview, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all", ForceRefresh: true})
	if err != nil {
		t.Fatalf("GetOverview failed: %v", err)
	}
	if overview.KPIs.OverdueInsurancePolicyCount != 1 {
		t.Fatalf("expected OverdueInsurancePolicyCount == 1, got %d", overview.KPIs.OverdueInsurancePolicyCount)
	}

	var found *models.DashboardAlertItem
	for i := range overview.Alerts {
		if overview.Alerts[i].Kind == "INSURANCE_POLICY_OVERDUE" {
			found = &overview.Alerts[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected INSURANCE_POLICY_OVERDUE alert in %+v", overview.Alerts)
	}
	if found.Severity != "critical" || found.Count != 1 || found.NavigationTarget != "/shipments?insuranceFilter=overdue" {
		t.Fatalf("unexpected INSURANCE_POLICY_OVERDUE alert: %+v", *found)
	}
	if found.Title != "Open Cover Insurance Policy No. Overdue (>7 days)" {
		t.Fatalf("unexpected alert title: %q", found.Title)
	}
}

func TestDashboardOverdueInsuranceUsesLocalSevenDayBoundary(t *testing.T) {
	rt := setupDashEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Local TZ Sup", Country: "Japan", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier failed: %v", err)
	}
	sh, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-INS-LOCAL-7D", InvoiceDate: time.Now().Format("2006-01-02"),
		GoodsCategory: "Machinery", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "FOB",
		Status: "in-transit",
	})
	if err != nil {
		t.Fatalf("create shipment failed: %v", err)
	}

	sevenLocalDaysAgo := time.Now().AddDate(0, 0, -7).Format("2006-01-02")
	if _, err := rt.DB.DB().Exec(`
		INSERT INTO shipment_insurance_intimations (id, shipment_id, incoterm, is_buyer_scope, decision, email_sent_at, policy_number)
		VALUES ('sii-overdue-local-7d', ?, 'FOB', 1, 'APPLY', ?, '')`,
		sh.ID, sevenLocalDaysAgo,
	); err != nil {
		t.Fatalf("insert shipment_insurance_intimations failed: %v", err)
	}

	overview, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all", ForceRefresh: true})
	if err != nil {
		t.Fatalf("GetOverview failed: %v", err)
	}
	if overview.KPIs.OverdueInsurancePolicyCount != 1 {
		t.Fatalf("expected OverdueInsurancePolicyCount == 1 at 7 local days, got %d", overview.KPIs.OverdueInsurancePolicyCount)
	}
}

func TestDashboardExcludesWarehouseShipmentsFromOverdueETA(t *testing.T) {
	rt := setupDashEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Warehouse Sup", Country: "Germany", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier failed: %v", err)
	}
	for _, tc := range []struct {
		inv    string
		status string
	}{
		{inv: "INV-WH-PAST-1", status: "in-warehouse"},
		{inv: "INV-WH-PAST-2", status: "partially-delivered"},
	} {
		if _, err := rt.Shipments.Create(models.ShipmentInput{
			SupplierID: sup.ID, InvoiceNumber: tc.inv, InvoiceDate: "2026-04-15",
			GoodsCategory: "Machinery", InvoiceValue: 100, InvoiceCurrency: "EUR", Incoterm: "CIF",
			ETA: "2025-01-01", Status: tc.status,
		}); err != nil {
			t.Fatalf("create shipment %s failed: %v", tc.inv, err)
		}
	}

	overview, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all", ForceRefresh: true})
	if err != nil {
		t.Fatalf("GetOverview failed: %v", err)
	}
	if overview.KPIs.PendingShipments != 2 {
		t.Fatalf("expected PendingShipments == 2 (not yet delivered to factory), got %d", overview.KPIs.PendingShipments)
	}
	if overview.KPIs.OverdueETACount != 0 {
		t.Fatalf("expected OverdueETACount == 0 for warehouse/partially-delivered shipments, got %d", overview.KPIs.OverdueETACount)
	}
}

func TestDashboardGetActionQueues(t *testing.T) {
	rt := setupDashEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Queue Sup", Country: "Japan", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier failed: %v", err)
	}
	today := time.Now()
	dayOffset := func(days int) string {
		return today.AddDate(0, 0, days).Format("2006-01-02")
	}

	// Queue 1: Arriving this week + overdue (should include INV-ARR-OVERDUE & INV-ARR-3D, exclude INV-ARR-14D & delivered/warehouse)
	if _, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-ARR-OVERDUE", InvoiceDate: dayOffset(-20),
		GoodsCategory: "Parts", InvoiceValue: 100, InvoiceCurrency: "USD", Incoterm: "CIF",
		ShipmentMode: "SEA", BLAWBNumber: "BL-OVD", ETA: dayOffset(-2), Status: "in-transit",
	}); err != nil {
		t.Fatalf("create INV-ARR-OVERDUE: %v", err)
	}
	if _, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-ARR-3D", InvoiceDate: dayOffset(-15),
		GoodsCategory: "Parts", InvoiceValue: 100, InvoiceCurrency: "USD", Incoterm: "CIF",
		ShipmentMode: "AIR", BLAWBNumber: "AWB-3D", ETA: dayOffset(3), Status: "in-transit",
	}); err != nil {
		t.Fatalf("create INV-ARR-3D: %v", err)
	}
	if _, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-ARR-14D", InvoiceDate: dayOffset(-5),
		GoodsCategory: "Parts", InvoiceValue: 100, InvoiceCurrency: "USD", Incoterm: "CIF",
		ETA: dayOffset(14), Status: "in-transit",
	}); err != nil {
		t.Fatalf("create INV-ARR-14D: %v", err)
	}

	// Queue 2: Delivered missing expenses (include INV-DEL-NOEXP, exclude INV-DEL-WITHEXP)
	delNoExp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-DEL-NOEXP", InvoiceDate: dayOffset(-30),
		GoodsCategory: "Parts", InvoiceValue: 200, InvoiceCurrency: "USD", Incoterm: "CIF",
		Status: "delivered", DateOfDelivery: dayOffset(-5),
	})
	if err != nil {
		t.Fatalf("create INV-DEL-NOEXP: %v", err)
	}
	delWithExp, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-DEL-WITHEXP", InvoiceDate: dayOffset(-30),
		GoodsCategory: "Parts", InvoiceValue: 200, InvoiceCurrency: "USD", Incoterm: "CIF",
		Status: "delivered", DateOfDelivery: dayOffset(-6),
	})
	if err != nil {
		t.Fatalf("create INV-DEL-WITHEXP: %v", err)
	}
	sp, _ := rt.Expenses.CreateServiceProvider(models.ServiceProviderInput{Name: "CHA One"})
	et, _ := rt.Expenses.CreateExpenseType(models.ExpenseTypeInput{Name: "CHA Fee", IsActive: true})
	if _, err := rt.Expenses.CreateExpenseInvoice(models.ExpenseInvoiceRequest{
		ShipmentID: delWithExp.ID, ServiceProviderID: sp.ID, InvoiceNo: "EXP-1", InvoiceDate: dayOffset(-4),
		Lines: []models.ExpenseLineInput{{ExpenseTypeID: et.ID, AmountPaise: 250000}},
	}); err != nil {
		t.Fatalf("create expense invoice: %v", err)
	}

	// Queue 3: BOE done delivery pending (include INV-BOE-OOC & INV-BOE-RECON, exclude INV-DEL-NOEXP)
	boeOOC, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-BOE-OOC", InvoiceDate: dayOffset(-25),
		GoodsCategory: "Parts", InvoiceValue: 300, InvoiceCurrency: "USD", Incoterm: "CIF",
		ETA: dayOffset(-10), Status: "in-warehouse", CustomsOOCDate: dayOffset(-4),
	})
	if err != nil {
		t.Fatalf("create INV-BOE-OOC: %v", err)
	}
	boeRecon, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-BOE-RECON", InvoiceDate: dayOffset(-25),
		GoodsCategory: "Parts", InvoiceValue: 400, InvoiceCurrency: "USD", Incoterm: "CIF",
		ETA: dayOffset(12), Status: "in-transit",
	})
	if err != nil {
		t.Fatalf("create INV-BOE-RECON: %v", err)
	}
	if _, err := rt.DB.DB().Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, boe_stage, ooc_date)
		VALUES ('boe-recon-1', '1234567', ?, 'INMAA1', 10000, 1000, 'FINAL_COPY', ?)`,
		dayOffset(-7), dayOffset(-6),
	); err != nil {
		t.Fatalf("insert boe_details: %v", err)
	}
	if _, err := rt.DB.DB().Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json)
		VALUES ('bc-recon-1', ?, 'boe-recon-1', 'Queue Sup', 'INV-BOE-RECON', 'Reconciled', '{}', '[]', '{}')`,
		boeRecon.ID,
	); err != nil {
		t.Fatalf("insert boe_calculations: %v", err)
	}

	queues, err := rt.Dashboard.GetActionQueues()
	if err != nil {
		t.Fatalf("GetActionQueues failed: %v", err)
	}

	// Verify Queue 1
	arrMap := map[string]models.DashboardArrivingShipmentItem{}
	for _, it := range queues.ArrivingThisWeek {
		arrMap[it.InvoiceNumber] = it
	}
	if len(queues.ArrivingThisWeek) != 2 {
		t.Fatalf("expected 2 arriving shipments (overdue + 3d), got %d: %+v", len(queues.ArrivingThisWeek), queues.ArrivingThisWeek)
	}
	if queues.OverdueETACount != 1 || !arrMap["INV-ARR-OVERDUE"].IsOverdue || arrMap["INV-ARR-OVERDUE"].DaysUntilETA != -2 {
		t.Fatalf("unexpected overdue ETA item: %+v", queues)
	}
	if arrMap["INV-ARR-3D"].IsOverdue || arrMap["INV-ARR-3D"].DaysUntilETA != 3 {
		t.Fatalf("unexpected 3-day ETA item: %+v", arrMap["INV-ARR-3D"])
	}
	if _, ok := arrMap["INV-ARR-14D"]; ok {
		t.Fatalf("INV-ARR-14D should not be in arriving this week")
	}

	// Verify Queue 2
	if len(queues.DeliveredMissingExpenses) != 1 || queues.DeliveredMissingExpenses[0].ShipmentID != delNoExp.ID {
		t.Fatalf("expected only INV-DEL-NOEXP in DeliveredMissingExpenses, got %+v", queues.DeliveredMissingExpenses)
	}
	if queues.DeliveredMissingExpenses[0].DaysSinceDelivery != 5 {
		t.Fatalf("expected DaysSinceDelivery=5, got %d", queues.DeliveredMissingExpenses[0].DaysSinceDelivery)
	}

	// Verify Queue 3
	if len(queues.BOEDoneDeliveryPending) != 2 {
		t.Fatalf("expected 2 items in BOEDoneDeliveryPending, got %d: %+v", len(queues.BOEDoneDeliveryPending), queues.BOEDoneDeliveryPending)
	}
	// Oldest BOE date first: boeRecon (-6d) before boeOOC (-4d)
	if queues.BOEDoneDeliveryPending[0].ShipmentID != boeRecon.ID || queues.BOEDoneDeliveryPending[0].BENumber != "1234567" {
		t.Fatalf("expected boeRecon first with BE# 1234567, got %+v", queues.BOEDoneDeliveryPending[0])
	}
	if queues.BOEDoneDeliveryPending[1].ShipmentID != boeOOC.ID || queues.BOEDoneDeliveryPending[1].DaysSinceBOE != 4 {
		t.Fatalf("expected boeOOC second with DaysSinceBOE=4, got %+v", queues.BOEDoneDeliveryPending[1])
	}
}

func TestDashboardDynamicInsuranceReminderDays(t *testing.T) {
	rt := setupDashEnv(t)

	if _, err := rt.DB.DB().Exec(`
		INSERT INTO app_settings (key, value) VALUES ('open_cover_insurance_config', '{"policyReminderDays":10}')
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
	); err != nil {
		t.Fatalf("insert insurance config failed: %v", err)
	}

	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Ins Dyn Sup", Country: "Germany", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier failed: %v", err)
	}
	sh, err := rt.Shipments.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-INS-10D", InvoiceDate: time.Now().Format("2006-01-02"),
		GoodsCategory: "Machinery", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "FOB",
		Status: "in-transit",
	})
	if err != nil {
		t.Fatalf("create shipment failed: %v", err)
	}

	elevenDaysAgo := time.Now().AddDate(0, 0, -11).Format("2006-01-02")
	if _, err := rt.DB.DB().Exec(`
		INSERT INTO shipment_insurance_intimations (id, shipment_id, incoterm, is_buyer_scope, decision, email_sent_at, policy_number)
		VALUES ('sii-overdue-10d', ?, 'FOB', 1, 'APPLY', ?, '')`,
		sh.ID, elevenDaysAgo,
	); err != nil {
		t.Fatalf("insert shipment_insurance_intimations failed: %v", err)
	}

	overview, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all", ForceRefresh: true})
	if err != nil {
		t.Fatalf("GetOverview failed: %v", err)
	}
	if overview.KPIs.OverdueInsuranceReminderDays != 10 {
		t.Fatalf("expected OverdueInsuranceReminderDays == 10, got %d", overview.KPIs.OverdueInsuranceReminderDays)
	}
	if overview.KPIs.OverdueInsurancePolicyCount != 1 {
		t.Fatalf("expected OverdueInsurancePolicyCount == 1, got %d", overview.KPIs.OverdueInsurancePolicyCount)
	}
	var found bool
	for _, a := range overview.Alerts {
		if a.Kind == "INSURANCE_POLICY_OVERDUE" {
			found = true
			if a.Title != "Open Cover Insurance Policy No. Overdue (>10 days)" {
				t.Fatalf("expected dynamic title (>10 days), got %q", a.Title)
			}
		}
	}
	if !found {
		t.Fatalf("expected INSURANCE_POLICY_OVERDUE alert")
	}
}

func TestDashboardExcludesPostArrivalStatusesFromArrivingAndOverdueETA(t *testing.T) {
	rt := setupDashEnv(t)

	sup, err := rt.Suppliers.Create(models.SupplierInput{SupplierName: "Post Arrival Sup", Country: "Korea", IsActive: true})
	if err != nil {
		t.Fatalf("create supplier failed: %v", err)
	}
	pastETA := time.Now().AddDate(0, 0, -15).Format("2006-01-02")
	invDate := time.Now().AddDate(0, 0, -30).Format("2006-01-02")

	for _, tc := range []models.ShipmentInput{
		{
			SupplierID: sup.ID, InvoiceNumber: "INV-PA-RDY", InvoiceDate: invDate,
			GoodsCategory: "Parts", InvoiceValue: 100, InvoiceCurrency: "USD", Incoterm: "CIF",
			ETA: pastETA, Status: "ready-dly",
		},
		{
			SupplierID: sup.ID, InvoiceNumber: "INV-PA-CLR", InvoiceDate: invDate,
			GoodsCategory: "Parts", InvoiceValue: 100, InvoiceCurrency: "USD", Incoterm: "CIF",
			ETA: pastETA, Status: "customs-clearance",
		},
		{
			SupplierID: sup.ID, InvoiceNumber: "INV-PA-DIS", InvoiceDate: invDate,
			GoodsCategory: "Parts", InvoiceValue: 100, InvoiceCurrency: "USD", Incoterm: "CIF",
			ETA: pastETA, Status: "in-transit", VesselDischargeDate: time.Now().AddDate(0, 0, -10).Format("2006-01-02"),
		},
		{
			SupplierID: sup.ID, InvoiceNumber: "INV-PA-DEL", InvoiceDate: invDate,
			GoodsCategory: "Parts", InvoiceValue: 100, InvoiceCurrency: "USD", Incoterm: "CIF",
			ETA: pastETA, Status: "in-transit", DateOfDelivery: time.Now().AddDate(0, 0, -5).Format("2006-01-02"),
		},
	} {
		if _, err := rt.Shipments.Create(tc); err != nil {
			t.Fatalf("create shipment %s failed: %v", tc.InvoiceNumber, err)
		}
	}

	overview, err := rt.Dashboard.GetOverview(models.DashboardFilter{FinancialYear: "all", ForceRefresh: true})
	if err != nil {
		t.Fatalf("GetOverview failed: %v", err)
	}
	if overview.KPIs.OverdueETACount != 0 {
		t.Fatalf("expected OverdueETACount == 0 for post-arrival shipments, got %d", overview.KPIs.OverdueETACount)
	}

	queues, err := rt.Dashboard.GetActionQueues()
	if err != nil {
		t.Fatalf("GetActionQueues failed: %v", err)
	}
	if len(queues.ArrivingThisWeek) != 0 {
		t.Fatalf("expected 0 arriving shipments for post-arrival statuses/dates, got %+v", queues.ArrivingThisWeek)
	}
	if queues.OverdueETACount != 0 {
		t.Fatalf("expected queues.OverdueETACount == 0, got %d", queues.OverdueETACount)
	}
}
