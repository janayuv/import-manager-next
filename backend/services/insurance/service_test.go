package insurance_test

import (
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/janayuv/import-manager-next/backend/app/bootstrap"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/cbic_rates"
	"github.com/janayuv/import-manager-next/backend/services/insurance"
)

func setupInsuranceTestEnv(t *testing.T, fixedToday string) (*bootstrap.Runtime, *insurance.Service, *cbic_rates.Service) {
	t.Helper()
	t.Setenv("IMPORT_MANAGER_DB_KEY", "insurance-test-key-0123456789abcdef")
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

	cbicSvc := cbic_rates.NewService(rt.DB.DB(), rt.Security, rt.Audit)
	svc := insurance.NewService(rt.DB.DB(), rt.Security, rt.Audit, cbicSvc)

	parsedToday, err := time.Parse("2006-01-02", fixedToday)
	if err != nil {
		t.Fatalf("parse fixedToday: %v", err)
	}
	svc.SetNowFuncForTest(func() time.Time {
		return parsedToday.Add(10 * time.Hour)
	})

	// Clear pre-seeded CBIC rates so tests control exact verified rates deterministically.
	if _, err := rt.DB.DB().Exec(`DELETE FROM cbic_exchange_rates`); err != nil {
		t.Fatalf("clear cbic_exchange_rates: %v", err)
	}

	return rt, svc, cbicSvc
}

func seedTestSupplierAndShipment(
	t *testing.T,
	db *sql.DB,
	supplierID, supplierName, supplierCountry string,
	shipmentID, invoiceNo, invoiceDate, goodsCategory string,
	invoiceValue float64,
	currency, incoterm, mode, blNo, blDate string,
	isFrozen int,
) {
	t.Helper()
	_, err := db.Exec(`
		INSERT OR IGNORE INTO suppliers (id, supplier_name, country, email, is_active)
		VALUES (?, ?, ?, 'supplier@example.com', 1)`,
		supplierID, supplierName, supplierCountry,
	)
	if err != nil {
		t.Fatalf("insert supplier %s: %v", supplierID, err)
	}

	_, err = db.Exec(`
		INSERT INTO shipments (
			id, supplier_id, invoice_number, invoice_date, goods_category,
			invoice_value, invoice_currency, incoterm, shipment_mode,
			bl_awb_number, bl_awb_date, is_frozen
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		shipmentID, supplierID, invoiceNo, invoiceDate, goodsCategory,
		invoiceValue, currency, incoterm, mode,
		blNo, blDate, isFrozen,
	)
	if err != nil {
		t.Fatalf("insert shipment %s: %v", shipmentID, err)
	}
}

func TestIncotermScopeAndCBICRateResolution(t *testing.T) {
	const today = "2026-07-15"
	rt, svc, cbicSvc := setupInsuranceTestEnv(t, today)
	db := rt.DB.DB()

	// Set company_profile city fallback & Open Cover defaults.
	if _, err := db.Exec(`UPDATE company_profile SET city = 'Bengaluru'`); err != nil {
		t.Fatalf("update company_profile: %v", err)
	}
	if _, err := svc.SaveConfig(models.OpenCoverConfig{
		OpenCoverPolicyNumber:  "OC-2026-001",
		AgentName:              "Acme Marine Insurance",
		AgentEmail:             "agent@example.com",
		DefaultPortOfDischarge: "INBLR4",
		DefaultPackaging:       "Wooden Crates",
		PolicyReminderDays:     7,
	}); err != nil {
		t.Fatalf("save config: %v", err)
	}

	// Seed verified today CBIC rate for USD = 84.50 (none for EUR).
	if _, err := cbicSvc.Create(models.CBICExchangeRateInput{
		CurrencyCode:       "USD",
		ExchangeRate:       84.50,
		EffectiveFrom:      "2026-07-01",
		NotificationNumber: "Notif-55/2026-Customs",
		VerificationStatus: "Verified",
	}); err != nil {
		t.Fatalf("create USD CBIC rate: %v", err)
	}

	seedTestSupplierAndShipment(t, db, "sup-de", "Bosch GmbH", "Germany",
		"ship-fob-usd", "INV-1001", "2026-07-10", "CNC Spindle Parts",
		1234.56, "USD", "FOB", "AIR", "AWB-7788", "2026-07-11", 0)
	seedTestSupplierAndShipment(t, db, "sup-in", "Local Vendor", "India",
		"ship-inr", "INV-1002", "2026-07-10", "Packaging Material",
		50000.00, "INR", "EXW", "ROAD", "LR-2211", "2026-07-11", 0)
	seedTestSupplierAndShipment(t, db, "sup-fr", "Schneider FR", "France",
		"ship-eur-missing", "INV-1003", "2026-07-10", "Servo Drives",
		2000.00, "EUR", "FCA", "SEA", "BL-9900", "2026-07-11", 0)
	seedTestSupplierAndShipment(t, db, "sup-jp", "Fanuc JP", "Japan",
		"ship-cif", "INV-1004", "2026-07-10", "Controller Boards",
		3000.00, "USD", " cif ", "AIR", "AWB-3344", "2026-07-11", 0)

	// 1. FOB (USD) with verified today CBIC rate 84.50
	fobDetail, err := svc.GetForShipment("ship-fob-usd")
	if err != nil {
		t.Fatalf("GetForShipment FOB USD: %v", err)
	}
	if !fobDetail.IsBuyerScope {
		t.Fatalf("expected FOB IsBuyerScope=true, got false")
	}
	if fobDetail.CBICRateMissing {
		t.Fatalf("expected CBICRateMissing=false for USD")
	}
	if fobDetail.LiveCBICRate != 84.50 || fobDetail.CBICExchangeRate != 84.50 {
		t.Fatalf("expected live and draft CBIC rate 84.50, got live=%v draft=%v", fobDetail.LiveCBICRate, fobDetail.CBICExchangeRate)
	}
	wantINR := math.Round(1234.56*84.50*100) / 100
	wantPlus10 := math.Round(wantINR*1.10*100) / 100
	if fobDetail.InvoiceValueINR != wantINR {
		t.Fatalf("expected invoiceValueInr=%v, got %v", wantINR, fobDetail.InvoiceValueINR)
	}
	if fobDetail.InvoiceValuePlus10INR != wantPlus10 {
		t.Fatalf("expected invoiceValuePlus10Inr=%v, got %v", wantPlus10, fobDetail.InvoiceValuePlus10INR)
	}
	if fobDetail.FinalSumInsuredINR != wantPlus10 {
		t.Fatalf("expected default finalSumInsuredInr=%v, got %v", wantPlus10, fobDetail.FinalSumInsuredINR)
	}
	// Verify prefill defaults
	if fobDetail.DescriptionOfGoods != "CNC Spindle Parts" ||
		fobDetail.Packaging != "Wooden Crates" ||
		fobDetail.LocationFrom != "Germany" ||
		fobDetail.LocationTo != "Bengaluru" ||
		fobDetail.PortOfDischarge != "INBLR4" ||
		fobDetail.TransitMode != "AIR" ||
		fobDetail.BLAWBLRGRNo != "AWB-7788" ||
		fobDetail.BLAWBLRGRDate != "2026-07-11" {
		t.Fatalf("unexpected prefill defaults: %+v", fobDetail)
	}

	// 2. INR invoice
	inrDetail, err := svc.GetForShipment("ship-inr")
	if err != nil {
		t.Fatalf("GetForShipment INR: %v", err)
	}
	if inrDetail.CBICRateMissing {
		t.Fatalf("expected CBICRateMissing=false for INR")
	}
	if inrDetail.LiveCBICRate != 1.0 || inrDetail.CBICNotificationNo != "INR Base" {
		t.Fatalf("expected INR base rate=1.0 and notification='INR Base', got rate=%v notif=%q", inrDetail.LiveCBICRate, inrDetail.CBICNotificationNo)
	}

	// 3. EUR without today's verified CBIC rate
	eurDetail, err := svc.GetForShipment("ship-eur-missing")
	if err != nil {
		t.Fatalf("GetForShipment EUR: %v", err)
	}
	if !eurDetail.CBICRateMissing {
		t.Fatalf("expected CBICRateMissing=true for EUR")
	}
	if _, err := svc.SaveIntimation(models.SaveShipmentInsuranceInput{
		ShipmentID:         "ship-eur-missing",
		Decision:           models.InsuranceDecisionApply,
		DescriptionOfGoods: "Servo Drives",
		CBICExchangeRate:   0,
		FinalSumInsuredINR: 100000,
	}); err == nil {
		t.Fatalf("expected SaveIntimation with APPLY and cbicExchangeRate=0 to return an error")
	}

	// 4. " cif " -> IsBuyerScope == false; manual override APPLY persists on reload
	cifDetail, err := svc.GetForShipment("ship-cif")
	if err != nil {
		t.Fatalf("GetForShipment CIF: %v", err)
	}
	if cifDetail.IsBuyerScope {
		t.Fatalf("expected ' cif ' IsBuyerScope=false, got true")
	}
	savedCIF, err := svc.SaveIntimation(models.SaveShipmentInsuranceInput{
		ShipmentID:         "ship-cif",
		Decision:           models.InsuranceDecisionApply,
		DecisionReason:     "Contingency cover requested",
		DescriptionOfGoods: "Controller Boards",
		Packaging:          "Cartons",
		CBICRateDate:       today,
		CBICExchangeRate:   84.50,
		CBICNotificationNo: "Notif-55/2026-Customs",
		FinalSumInsuredINR: 278850,
		TransitMode:        "AIR",
		LocationFrom:       "Japan",
		LocationTo:         "Bengaluru",
		PortOfLoading:      "NRT",
		PortOfDischarge:    "INBLR4",
		BLAWBLRGRNo:        "AWB-3344",
		BLAWBLRGRDate:      "2026-07-11",
	})
	if err != nil {
		t.Fatalf("SaveIntimation override on CIF: %v", err)
	}
	if savedCIF.Decision != models.InsuranceDecisionApply || savedCIF.IsBuyerScope {
		t.Fatalf("unexpected saved CIF override: decision=%q isBuyerScope=%v", savedCIF.Decision, savedCIF.IsBuyerScope)
	}
	reloadedCIF, err := svc.GetForShipment("ship-cif")
	if err != nil {
		t.Fatalf("reload CIF: %v", err)
	}
	if reloadedCIF.Decision != models.InsuranceDecisionApply || reloadedCIF.DecisionReason != "Contingency cover requested" {
		t.Fatalf("manual override did not persist on reload: %+v", reloadedCIF)
	}
}

func TestOverdueSevenDayBoundaryAndClearing(t *testing.T) {
	const today = "2026-07-20"
	rt, svc, cbicSvc := setupInsuranceTestEnv(t, today)
	db := rt.DB.DB()

	if _, err := cbicSvc.Create(models.CBICExchangeRateInput{
		CurrencyCode:       "USD",
		ExchangeRate:       84.00,
		EffectiveFrom:      "2026-07-01",
		NotificationNumber: "Notif-55/2026",
		VerificationStatus: "Verified",
	}); err != nil {
		t.Fatalf("create USD rate: %v", err)
	}

	seedTestSupplierAndShipment(t, db, "sup-1", "Supplier One", "USA",
		"ship-6d-date", "INV-6D-1", "2026-07-10", "Valves", 1000, "USD", "FOB", "SEA", "BL-1", "2026-07-11", 0)
	seedTestSupplierAndShipment(t, db, "sup-1", "Supplier One", "USA",
		"ship-6d-rfc", "INV-6D-2", "2026-07-10", "Pumps", 1000, "USD", "FOB", "SEA", "BL-2", "2026-07-11", 0)
	seedTestSupplierAndShipment(t, db, "sup-1", "Supplier One", "USA",
		"ship-7d", "INV-7D", "2026-07-09", "Sensors", 2000, "USD", "FOB", "AIR", "AWB-3", "2026-07-10", 0)

	// 1. emailSentAt = 6 days ago (both YYYY-MM-DD and RFC3339 formats) -> NOT overdue
	if _, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-6d-date",
		EmailSentAt:  "2026-07-14",
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Open Cover Intimation INV-6D-1",
		Declaration: &models.SaveShipmentInsuranceInput{
			DescriptionOfGoods: "Valves",
			CBICRateDate:       today,
			CBICExchangeRate:   84.00,
			FinalSumInsuredINR: 92400,
		},
	}); err != nil {
		t.Fatalf("MarkEmailSent 6d-date: %v", err)
	}

	if _, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-6d-rfc",
		EmailSentAt:  "2026-07-14T15:30:00Z",
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Open Cover Intimation INV-6D-2",
		Declaration: &models.SaveShipmentInsuranceInput{
			DescriptionOfGoods: "Pumps",
			CBICRateDate:       today,
			CBICExchangeRate:   84.00,
			FinalSumInsuredINR: 92400,
		},
	}); err != nil {
		t.Fatalf("MarkEmailSent 6d-rfc: %v", err)
	}

	for _, id := range []string{"ship-6d-date", "ship-6d-rfc"} {
		d, err := svc.GetForShipment(id)
		if err != nil {
			t.Fatalf("GetForShipment %s: %v", id, err)
		}
		if d.IsOverdue || d.DaysSinceEmailSent != 6 || d.DerivedStatus != models.InsuranceStatusEmailSentAwaitingPolicy {
			t.Fatalf("expected 6-day shipment %s not overdue (status=%s, days=%d, overdue=%v)", id, d.DerivedStatus, d.DaysSinceEmailSent, d.IsOverdue)
		}
	}
	cnt, err := svc.GetOverdueCount("")
	if err != nil {
		t.Fatalf("GetOverdueCount (6d): %v", err)
	}
	if cnt != 0 {
		t.Fatalf("expected overdue count 0 at 6 days, got %d", cnt)
	}

	// 2. emailSentAt = 7 days ago -> OVERDUE
	if _, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-7d",
		EmailSentAt:  "2026-07-13",
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Open Cover Intimation INV-7D",
		Declaration: &models.SaveShipmentInsuranceInput{
			DescriptionOfGoods: "Sensors",
			CBICRateDate:       today,
			CBICExchangeRate:   84.00,
			FinalSumInsuredINR: 184800,
		},
	}); err != nil {
		t.Fatalf("MarkEmailSent 7d: %v", err)
	}

	d7, err := svc.GetForShipment("ship-7d")
	if err != nil {
		t.Fatalf("GetForShipment 7d: %v", err)
	}
	if !d7.IsOverdue || d7.DerivedStatus != models.InsuranceStatusOverduePolicy || d7.DaysSinceEmailSent != 7 {
		t.Fatalf("expected 7-day shipment overdue, got status=%s days=%d overdue=%v", d7.DerivedStatus, d7.DaysSinceEmailSent, d7.IsOverdue)
	}

	cnt, err = svc.GetOverdueCount("")
	if err != nil {
		t.Fatalf("GetOverdueCount (7d): %v", err)
	}
	if cnt != 1 {
		t.Fatalf("expected overdue count 1, got %d", cnt)
	}
	alerts, err := svc.ListOverdue("")
	if err != nil {
		t.Fatalf("ListOverdue: %v", err)
	}
	if len(alerts) != 1 || alerts[0].ShipmentID != "ship-7d" || alerts[0].DaysElapsed != 7 {
		t.Fatalf("unexpected ListOverdue result: %+v", alerts)
	}

	// Seed dashboard_metrics_cache row to verify RecordPolicyNumber invalidates it.
	if _, err := db.Exec(`INSERT INTO dashboard_metrics_cache (cache_key, metrics_payload, snapshot_at, expires_at) VALUES ('k1', '{}', '2026-07-20', '2026-07-21')`); err != nil {
		t.Fatalf("insert cache row: %v", err)
	}

	// 3. RecordPolicyNumber clears overdue alert
	afterPolicy, err := svc.RecordPolicyNumber(models.RecordInsurancePolicyInput{
		ShipmentID:   "ship-7d",
		PolicyNumber: "POL-9988",
		PolicyDate:   "2026-07-20",
		Remarks:      "Received via email",
	})
	if err != nil {
		t.Fatalf("RecordPolicyNumber: %v", err)
	}
	if afterPolicy.DerivedStatus != models.InsuranceStatusPolicyReceived || afterPolicy.IsOverdue || afterPolicy.PolicyNumber != "POL-9988" {
		t.Fatalf("expected POLICY_RECEIVED and not overdue, got %+v", afterPolicy)
	}

	cnt, err = svc.GetOverdueCount("")
	if err != nil {
		t.Fatalf("GetOverdueCount after policy: %v", err)
	}
	if cnt != 0 {
		t.Fatalf("expected overdue count 0 after policy recorded, got %d", cnt)
	}

	var cacheRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM dashboard_metrics_cache`).Scan(&cacheRows); err != nil {
		t.Fatalf("count dashboard_metrics_cache: %v", err)
	}
	if cacheRows != 0 {
		t.Fatalf("expected dashboard_metrics_cache to be cleared, got %d rows", cacheRows)
	}
}

func TestRecordPolicyOnFrozenShipment(t *testing.T) {
	const today = "2026-07-20"
	rt, svc, _ := setupInsuranceTestEnv(t, today)
	db := rt.DB.DB()

	seedTestSupplierAndShipment(t, db, "sup-frz", "Frozen Supplier", "UK",
		"ship-frozen", "INV-FRZ-1", "2026-07-01", "Bearings", 5000, "USD", "FOB", "SEA", "BL-FRZ", "2026-07-02", 1)

	res, err := svc.RecordPolicyNumber(models.RecordInsurancePolicyInput{
		ShipmentID:   "ship-frozen",
		PolicyNumber: "POL-FROZEN-77",
		PolicyDate:   "2026-07-19",
	})
	if err != nil {
		t.Fatalf("RecordPolicyNumber on frozen shipment failed: %v", err)
	}
	if !res.IsFrozen || res.PolicyNumber != "POL-FROZEN-77" || res.PolicyDate != "2026-07-19" {
		t.Fatalf("unexpected frozen policy result: %+v", res)
	}

	reloaded, err := svc.GetForShipment("ship-frozen")
	if err != nil {
		t.Fatalf("reload frozen shipment: %v", err)
	}
	if reloaded.PolicyNumber != "POL-FROZEN-77" || reloaded.PolicyDate != "2026-07-19" || reloaded.DerivedStatus != models.InsuranceStatusPolicyReceived {
		t.Fatalf("frozen shipment policy did not persist: %+v", reloaded)
	}
}

func TestConfigAndBatchStatuses(t *testing.T) {
	const today = "2026-07-20"
	rt, svc, _ := setupInsuranceTestEnv(t, today)
	db := rt.DB.DB()

	// Default config
	defCfg, err := svc.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig default: %v", err)
	}
	if defCfg.PolicyReminderDays != 7 {
		t.Fatalf("expected default policyReminderDays=7, got %d", defCfg.PolicyReminderDays)
	}

	// SaveConfig + GetConfig round-trip
	inCfg := models.OpenCoverConfig{
		OpenCoverPolicyNumber:  "OC-999",
		AgentName:              "Marine Desk",
		AgentEmail:             "desk@insurer.example",
		AgentCC:                "ops@company.example",
		DefaultLocationTo:      "Chennai Factory",
		DefaultPortOfDischarge: "INMAA1",
		DefaultPackaging:       "Pallets",
		PolicyReminderDays:     10,
	}
	savedCfg, err := svc.SaveConfig(inCfg)
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	if savedCfg != inCfg {
		t.Fatalf("saved config mismatch: got %+v want %+v", savedCfg, inCfg)
	}
	gotCfg, err := svc.GetConfig()
	if err != nil {
		t.Fatalf("GetConfig after save: %v", err)
	}
	if gotCfg != inCfg {
		t.Fatalf("reloaded config mismatch: got %+v want %+v", gotCfg, inCfg)
	}

	// Reset reminder days to 7 for batch test
	inCfg.PolicyReminderDays = 7
	if _, err := svc.SaveConfig(inCfg); err != nil {
		t.Fatalf("SaveConfig reset reminder days: %v", err)
	}

	// Seed multiple shipments with varied states
	seedTestSupplierAndShipment(t, db, "sup-b", "Batch Sup", "Germany",
		"ship-b1", "INV-B1", "2026-07-10", "Gears", 1000, "USD", "FOB", "SEA", "", "", 0)
	seedTestSupplierAndShipment(t, db, "sup-b", "Batch Sup", "Germany",
		"ship-b2", "INV-B2", "2026-07-10", "Motors", 1000, "USD", "CIF", "SEA", "", "", 0)
	seedTestSupplierAndShipment(t, db, "sup-b", "Batch Sup", "Germany",
		"ship-b3", "INV-B3", "2026-07-10", "Cables", 1000, "USD", "EXW", "AIR", "", "", 0)
	seedTestSupplierAndShipment(t, db, "sup-b", "Batch Sup", "Germany",
		"ship-b4", "INV-B4", "2026-07-10", "Drives", 1000, "USD", "FCA", "AIR", "", "", 0)

	if _, err := svc.SaveIntimation(models.SaveShipmentInsuranceInput{
		ShipmentID: "ship-b2",
		Decision:   models.InsuranceDecisionNotRequired,
	}); err != nil {
		t.Fatalf("save b2 NOT_REQUIRED: %v", err)
	}
	if _, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-b3",
		EmailSentAt:  "2026-07-10", // 10 days ago -> overdue
		EmailSentTo:  "desk@insurer.example",
		EmailSubject: "B3",
		Declaration: &models.SaveShipmentInsuranceInput{
			CBICExchangeRate:   84,
			FinalSumInsuredINR: 92400,
		},
	}); err != nil {
		t.Fatalf("mark b3 sent: %v", err)
	}
	if _, err := svc.RecordPolicyNumber(models.RecordInsurancePolicyInput{
		ShipmentID:   "ship-b4",
		PolicyNumber: "POL-B4",
	}); err != nil {
		t.Fatalf("record policy b4: %v", err)
	}

	summaries, err := svc.ListStatusesForShipments([]string{"ship-b1", "ship-b2", "ship-b3", "ship-b4"})
	if err != nil {
		t.Fatalf("ListStatusesForShipments: %v", err)
	}
	if len(summaries) != 4 {
		t.Fatalf("expected 4 summaries, got %d", len(summaries))
	}
	if summaries["ship-b1"].DerivedStatus != models.InsuranceStatusPendingDecision || !summaries["ship-b1"].IsBuyerScope {
		t.Fatalf("unexpected b1 summary: %+v", summaries["ship-b1"])
	}
	if summaries["ship-b2"].DerivedStatus != models.InsuranceStatusNotRequired || summaries["ship-b2"].IsBuyerScope {
		t.Fatalf("unexpected b2 summary: %+v", summaries["ship-b2"])
	}
	if summaries["ship-b3"].DerivedStatus != models.InsuranceStatusOverduePolicy || !summaries["ship-b3"].IsOverdue || summaries["ship-b3"].DaysSinceEmailSent != 10 {
		t.Fatalf("unexpected b3 summary: %+v", summaries["ship-b3"])
	}
	if summaries["ship-b4"].DerivedStatus != models.InsuranceStatusPolicyReceived || summaries["ship-b4"].IsOverdue || summaries["ship-b4"].PolicyNumber != "POL-B4" {
		t.Fatalf("unexpected b4 summary: %+v", summaries["ship-b4"])
	}
}

func TestMarkEmailSentWithoutDeclarationRejectsMissingRateOrZeroSum(t *testing.T) {
	const today = "2026-07-20"
	rt, svc, cbicSvc := setupInsuranceTestEnv(t, today)
	db := rt.DB.DB()

	if _, err := cbicSvc.Create(models.CBICExchangeRateInput{
		CurrencyCode:       "USD",
		ExchangeRate:       84.50,
		EffectiveFrom:      "2026-07-01",
		NotificationNumber: "Notif-55/2026",
		VerificationStatus: "Verified",
	}); err != nil {
		t.Fatalf("create USD rate: %v", err)
	}

	seedTestSupplierAndShipment(t, db, "sup-m1", "Sup M1", "France",
		"ship-eur-no-rate", "INV-M1", "2026-07-10", "Valves", 1000, "EUR", "FOB", "SEA", "", "", 0)
	seedTestSupplierAndShipment(t, db, "sup-m2", "Sup M2", "USA",
		"ship-prev-zero", "INV-M2", "2026-07-10", "Pumps", 1000, "USD", "FOB", "SEA", "", "", 0)
	seedTestSupplierAndShipment(t, db, "sup-m3", "Sup M3", "USA",
		"ship-usd-ok", "INV-M3", "2026-07-10", "Sensors", 1000, "USD", "FOB", "AIR", "", "", 0)

	// 1. prev == nil, Declaration == nil, EUR rate missing -> must error and NOT insert a row.
	if _, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-eur-no-rate",
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Missing EUR rate",
	}); err == nil {
		t.Fatalf("expected MarkEmailSent without Declaration to fail when CBIC rate is missing")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM shipment_insurance_intimations WHERE shipment_id = 'ship-eur-no-rate'`).Scan(&count); err != nil {
		t.Fatalf("count eur row: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 rows for ship-eur-no-rate after rejected MarkEmailSent, got %d", count)
	}

	// 2. prev != nil with NOT_REQUIRED and 0 rate/sum, Declaration == nil -> must error and preserve NOT_REQUIRED.
	if _, err := svc.SaveIntimation(models.SaveShipmentInsuranceInput{
		ShipmentID: "ship-prev-zero",
		Decision:   models.InsuranceDecisionNotRequired,
	}); err != nil {
		t.Fatalf("save NOT_REQUIRED: %v", err)
	}
	if _, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-prev-zero",
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Should fail",
	}); err == nil {
		t.Fatalf("expected MarkEmailSent without Declaration to fail when existing row has 0 rate/sum")
	}
	reloaded, err := svc.GetForShipment("ship-prev-zero")
	if err != nil {
		t.Fatalf("reload ship-prev-zero: %v", err)
	}
	if reloaded.Decision != models.InsuranceDecisionNotRequired || reloaded.EmailSentAt != "" {
		t.Fatalf("expected ship-prev-zero to remain NOT_REQUIRED with empty emailSentAt, got decision=%q emailSentAt=%q", reloaded.Decision, reloaded.EmailSentAt)
	}

	// 3. prev == nil, Declaration == nil, verified USD rate present -> succeeds with populated rate and sum insured.
	okRes, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-usd-ok",
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Valid USD",
	})
	if err != nil {
		t.Fatalf("MarkEmailSent with valid live rate failed: %v", err)
	}
	if okRes.Decision != models.InsuranceDecisionApply || okRes.CBICExchangeRate != 84.50 || okRes.FinalSumInsuredINR <= 0 || okRes.EmailSentAt != today {
		t.Fatalf("unexpected MarkEmailSent result: %+v", okRes)
	}
}

func TestMarkEmailSentWithDeclarationAtomicAndSingleAudit(t *testing.T) {
	const today = "2026-07-20"
	rt, svc, _ := setupInsuranceTestEnv(t, today)
	db := rt.DB.DB()

	seedTestSupplierAndShipment(t, db, "sup-aud", "Sup Aud", "USA",
		"ship-atomic", "INV-AUD", "2026-07-10", "Bearings", 1000, "USD", "FOB", "AIR", "AWB-1", "2026-07-11", 0)

	// Invalid emailSentAt with Declaration != nil must fail without committing declaration.
	if _, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-atomic",
		EmailSentAt:  "invalid-date",
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Bad date",
		Declaration: &models.SaveShipmentInsuranceInput{
			DescriptionOfGoods: "Bearings",
			CBICExchangeRate:   84.50,
			FinalSumInsuredINR: 92950,
		},
	}); err == nil {
		t.Fatalf("expected error on invalid emailSentAt")
	}
	var rowCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM shipment_insurance_intimations WHERE shipment_id = 'ship-atomic'`).Scan(&rowCount); err != nil {
		t.Fatalf("count ship-atomic rows: %v", err)
	}
	if rowCount != 0 {
		t.Fatalf("expected 0 rows after failed MarkEmailSent, got %d", rowCount)
	}

	// Valid MarkEmailSent on fresh shipment with Declaration != nil -> single CREATE audit entry.
	res, err := svc.MarkEmailSent(models.MarkInsuranceEmailSentInput{
		ShipmentID:   "ship-atomic",
		EmailSentAt:  today,
		EmailSentTo:  "agent@example.com",
		EmailSubject: "Atomic Declaration",
		Declaration: &models.SaveShipmentInsuranceInput{
			DescriptionOfGoods: "Bearings",
			CBICRateDate:       today,
			CBICExchangeRate:   84.50,
			FinalSumInsuredINR: 92950,
		},
	})
	if err != nil {
		t.Fatalf("MarkEmailSent with declaration failed: %v", err)
	}
	if res.DerivedStatus != models.InsuranceStatusEmailSentAwaitingPolicy || res.EmailSentAt != today {
		t.Fatalf("unexpected MarkEmailSent detail: %+v", res)
	}

	var auditCount int
	var action string
	if err := db.QueryRow(`
		SELECT COUNT(*), COALESCE(MIN(action), '')
		FROM audit_logs
		WHERE table_name = 'shipment_insurance_intimations' AND row_id = ?`, res.ID,
	).Scan(&auditCount, &action); err != nil {
		t.Fatalf("query audit_logs: %v", err)
	}
	if auditCount != 1 || action != "CREATE" {
		t.Fatalf("expected exactly 1 CREATE audit entry for row %s, got count=%d action=%q", res.ID, auditCount, action)
	}
}

func TestRecordPolicyNumberOnNotRequiredPromotesToApplyAndPolicyReceived(t *testing.T) {
	const today = "2026-07-20"
	rt, svc, _ := setupInsuranceTestEnv(t, today)
	db := rt.DB.DB()

	seedTestSupplierAndShipment(t, db, "sup-nr", "Seller Cover GmbH", "Germany",
		"ship-nr-pol", "INV-NR-1", "2026-07-10", "Pumps", 1500, "USD", "CIF", "SEA", "BL-NR-1", "2026-07-11", 0)

	savedNR, err := svc.SaveIntimation(models.SaveShipmentInsuranceInput{
		ShipmentID:     "ship-nr-pol",
		Decision:       models.InsuranceDecisionNotRequired,
		DecisionReason: "Covered by seller CIF",
	})
	if err != nil {
		t.Fatalf("SaveIntimation NOT_REQUIRED failed: %v", err)
	}
	if savedNR.Decision != models.InsuranceDecisionNotRequired || savedNR.DerivedStatus != models.InsuranceStatusNotRequired {
		t.Fatalf("expected NOT_REQUIRED before policy entry, got decision=%q status=%q", savedNR.Decision, savedNR.DerivedStatus)
	}

	afterPolicy, err := svc.RecordPolicyNumber(models.RecordInsurancePolicyInput{
		ShipmentID:   "ship-nr-pol",
		PolicyNumber: "POL-CONTINGENCY-99",
		PolicyDate:   today,
		Remarks:      "Contingency policy issued",
	})
	if err != nil {
		t.Fatalf("RecordPolicyNumber failed: %v", err)
	}
	if afterPolicy.Decision != models.InsuranceDecisionApply {
		t.Fatalf("expected Decision=%q after recording policy number, got %q", models.InsuranceDecisionApply, afterPolicy.Decision)
	}
	if afterPolicy.DerivedStatus != models.InsuranceStatusPolicyReceived {
		t.Fatalf("expected DerivedStatus=%q after recording policy number, got %q", models.InsuranceStatusPolicyReceived, afterPolicy.DerivedStatus)
	}

	reloaded, err := svc.GetForShipment("ship-nr-pol")
	if err != nil {
		t.Fatalf("GetForShipment failed: %v", err)
	}
	if reloaded.Decision != models.InsuranceDecisionApply || reloaded.DerivedStatus != models.InsuranceStatusPolicyReceived || reloaded.PolicyNumber != "POL-CONTINGENCY-99" {
		t.Fatalf("expected persisted APPLY + POLICY_RECEIVED, got %+v", reloaded)
	}
}

