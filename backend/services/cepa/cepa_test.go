package cepa_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/cepa"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

func setupCEPATest(t *testing.T) (*cepa.Service, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "cepa_test.db")
	mgr, err := connection.OpenEncrypted(dbPath, "test-cepa-key-32-chars-long-ok!")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	db := mgr.DB()

	if _, err := migrations.Run(context.Background(), db, "1.0.0", nil); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	auditSvc := audit.NewService(db)
	secSvc := security.NewService(db, false, auditSvc)
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("admin setup: %v", err)
	}

	return cepa.NewService(db, secSvc), db
}

func assertNear(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.05 {
		t.Fatalf("%s: got %.2f, want %.2f", label, got, want)
	}
}

func TestCEPASavingsCalculationComplianceAndOpportunities(t *testing.T) {
	svc, db := setupCEPATest(t)

	// 1. Seed Suppliers (Japan & Korea)
	_, err := db.Exec(`
		INSERT INTO suppliers (id, supplier_name, country, email, is_active) VALUES
		('SUP-JP', 'Nippon Precision Co', 'Japan', 'sales@nippon.jp', 1),
		('SUP-KR', 'Seoul Valves Ltd', 'South Korea', 'sales@seoul.kr', 1)
	`)
	if err != nil {
		t.Fatalf("insert suppliers: %v", err)
	}

	// 2. Seed Items
	_, err = db.Exec(`
		INSERT INTO items (id, part_number, item_description, unit, currency, unit_price, hsn_code, supplier_id, is_active, country_of_origin, bcd, sws, igst) VALUES
		('ITM-JP1', 'JP-BRG-01', 'Precision Spindle Bearing', 'PCS', 'USD', 100.0, '84821010', 'SUP-JP', 1, 'Japan', '7.5', '10', '18'),
		('ITM-KR1', 'KR-VLV-02', 'Hydraulic Control Valve', 'PCS', 'USD', 50.0, '84812000', 'SUP-KR', 1, 'South Korea', '10', '10', '18')
	`)
	if err != nil {
		t.Fatalf("insert items: %v", err)
	}

	// 3. Seed Shipments & BOEs
	_, err = db.Exec(`
		INSERT INTO shipments (id, supplier_id, invoice_number, invoice_date, goods_category, invoice_value, invoice_currency, incoterm, shipment_mode, bl_awb_number, status, is_frozen) VALUES
		('SHP-1', 'SUP-JP', 'INV-JP-001', '2026-06-10', 'Components', 10000.0, 'USD', 'CIF', 'Sea', 'BL-1', 'delivered', 0),
		('SHP-2', 'SUP-KR', 'INV-KR-002', '2026-07-15', 'Components', 5000.0, 'USD', 'FOB', 'Air', 'AWB-2', 'customs-clearance', 0)
	`)
	if err != nil {
		t.Fatalf("insert shipments: %v", err)
	}

	_, err = db.Exec(`
		INSERT INTO boe_details (id, be_number, be_date, location, total_assessment_value, duty_amount, duty_paid) VALUES
		('BOE-1', '4455661', '2026-06-12', 'INMAA1', 100000.0, 18000.0, 18000.0),
		('BOE-2', '4455662', '2026-07-18', 'INMAA4', 50000.0, 15490.0, 0.0)
	`)
	if err != nil {
		t.Fatalf("insert boe_details: %v", err)
	}

	// BOE-1: CEPA with COO documented; AV = 100,000; Std BCD 7.5% -> CEPA 0%
	// Std: BCD = 7,500; SWS = 750; IGST = (100000+7500+750)*18% = 19,485
	// CEPA: BCD = 0; SWS = 0; IGST = 100000*18% = 18,000
	// Savings: BCD 7,500 + SWS 750 = 8,250 permanent; IGST 1,485
	form1, _ := json.Marshal(models.BOECalcParams{
		ShipmentID:              "SHP-1",
		BOEID:                   "BOE-1",
		TradeAgreement:          "India-Japan CEPA (Comprehensive Economic Partnership Agreement)",
		CertificateOfOriginNo:   "COO-JP-2026-88",
		CertificateOfOriginDate: "2026-06-08",
		LineItems: []models.BOECalculationItemInput{
			{
				ItemID: "ITM-JP1", PartNumber: "JP-BRG-01", Description: "Precision Spindle Bearing",
				HSNCode: "84821010", Unit: "PCS", Quantity: 100, UnitPrice: 100,
				CalculationMethod: "CEPA", ActualBCDRate: 7.5, ActualSWSRate: 10, ActualIGSTRate: 18,
				BOEBCDRate: 0, BOESWSRate: 10, BOEIGSTRate: 18,
			},
		},
	})
	res1, _ := json.Marshal(models.BOECalculationResult{
		Items: []models.BOECalcLineResult{
			{
				ItemID: "ITM-JP1", PartNumber: "JP-BRG-01", Description: "Precision Spindle Bearing",
				HSNCode: "84821010", Unit: "PCS", Quantity: 100, AssessableValue: 100000,
				CalculationMethod: "CEPA", ActualBCDRate: 7.5, ActualSWSRate: 10, ActualIGSTRate: 18,
				BOEBCDRate: 0, BOESWSRate: 10, BOEIGSTRate: 18,
				GrossBCD: 0, BCDValue: 0, SWSValue: 0, IGSTValue: 18000, TotalLineDuty: 18000,
			},
		},
	})

	// BOE-2: Mixed lines — one CEPA missing COO (10% -> 2.5% on AV 40,000) and one Standard on Korea origin (missed opportunity!)
	// Line 1 (CEPA, AV 40,000): Std BCD 4,000, SWS 400, IGST 7,992; CEPA BCD 1,000, SWS 100, IGST 7,398
	//   Savings: BCD 3,000 + SWS 300 = 3,300 permanent; IGST 594
	// Line 2 (Standard, AV 10,000): Paid BCD 1,000 at 10% -> Missed opportunity for India-Korea CEPA!
	form2, _ := json.Marshal(models.BOECalcParams{
		ShipmentID:     "SHP-2",
		BOEID:          "BOE-2",
		TradeAgreement: "India-Korea CEPA (Comprehensive Economic Partnership Agreement)",
	})
	res2, _ := json.Marshal(models.BOECalculationResult{
		Items: []models.BOECalcLineResult{
			{
				ItemID: "ITM-KR1", PartNumber: "KR-VLV-02", Description: "Hydraulic Control Valve",
				HSNCode: "84812000", Unit: "PCS", Quantity: 80, AssessableValue: 40000,
				CalculationMethod: "CEPA", ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
				BOEBCDRate: 2.5, BOESWSRate: 10, BOEIGSTRate: 18,
				GrossBCD: 1000, BCDValue: 1000, SWSValue: 100, IGSTValue: 7398, TotalLineDuty: 8498,
			},
			{
				ItemID: "ITM-KR1", PartNumber: "KR-VLV-02", Description: "Hydraulic Control Valve",
				HSNCode: "84812000", Unit: "PCS", Quantity: 20, AssessableValue: 10000,
				CalculationMethod: "Standard", ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
				BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18,
				GrossBCD: 1000, BCDValue: 1000, SWSValue: 100, IGSTValue: 1998, TotalLineDuty: 3098,
			},
		},
	})

	_, err = db.Exec(`
		INSERT INTO boe_calculations (id, shipment_id, boe_id, supplier_name, invoice_number, status, form_values_json, item_inputs_json, calculation_result_json) VALUES
		('BOEC-1', 'SHP-1', 'BOE-1', 'Nippon Precision Co', 'INV-JP-001', 'Reconciled', ?, '[]', ?),
		('BOEC-2', 'SHP-2', 'BOE-2', 'Seoul Valves Ltd', 'INV-KR-002', 'Awaiting BOE Data', ?, '[]', ?)
	`, string(form1), string(res1), string(form2), string(res2))
	if err != nil {
		t.Fatalf("insert boe_calculations: %v", err)
	}

	rep, err := svc.GetCEPASavingsReport(models.CEPASavingsFilter{})
	if err != nil {
		t.Fatalf("GetCEPASavingsReport: %v", err)
	}

	if rep.KPIs.TotalCEPABOEs != 2 {
		t.Fatalf("expected 2 CEPA BOEs, got %d", rep.KPIs.TotalCEPABOEs)
	}
	if rep.KPIs.TotalCEPALines != 2 {
		t.Fatalf("expected 2 CEPA lines, got %d", rep.KPIs.TotalCEPALines)
	}

	assertNear(t, "BCDSavings", rep.KPIs.BCDSavings, 10500.0)
	assertNear(t, "SWSSavings", rep.KPIs.SWSSavings, 1050.0)
	assertNear(t, "TotalSavings", rep.KPIs.TotalSavings, 11550.0)
	assertNear(t, "StandardDutyTotal", rep.KPIs.StandardDutyTotal, 12650.0)
	assertNear(t, "CEPADutyTotal", rep.KPIs.CEPADutyTotal, 1100.0)

	// COO Compliance: 1 documented (BOE-1), 1 missing (BOE-2) => 50%
	if rep.KPIs.COODocumentedBOEs != 1 || rep.KPIs.COOMissingBOEs != 1 {
		t.Fatalf("unexpected COO counts: doc=%d missing=%d", rep.KPIs.COODocumentedBOEs, rep.KPIs.COOMissingBOEs)
	}
	assertNear(t, "COOCompliancePercent", rep.KPIs.COOCompliancePercent, 50.0)

	// Missed Opportunity: 1 Standard line on South Korea origin paying ₹1,000 BCD
	if rep.KPIs.MissedOpportunityCount != 1 {
		t.Fatalf("expected 1 missed opportunity, got %d", rep.KPIs.MissedOpportunityCount)
	}
	assertNear(t, "MissedOpportunityValueINR", rep.KPIs.MissedOpportunityValueINR, 1000.0)

	// Reconciled-only filter should return only BOEC-1
	recRep, err := svc.GetCEPASavingsReport(models.CEPASavingsFilter{OnlyReconciled: true})
	if err != nil {
		t.Fatalf("GetCEPASavingsReport(OnlyReconciled): %v", err)
	}
	if recRep.KPIs.TotalCEPABOEs != 1 || recRep.BOERows[0].BENumber != "4455661" {
		t.Fatalf("expected only BE 4455661 when OnlyReconciled=true, got %+v", recRep.BOERows)
	}

	// CSV export check
	csvText, err := svc.ExportCEPASavingsCSV(models.CEPASavingsFilter{})
	if err != nil {
		t.Fatalf("ExportCEPASavingsCSV: %v", err)
	}
	if !strings.Contains(csvText, "4455661") || !strings.Contains(csvText, "Total CEPA Savings (BCD+SWS)") {
		t.Fatalf("unexpected CSV output:\n%s", csvText)
	}
	if strings.Contains(csvText, "IGST") {
		t.Fatalf("CSV should not contain IGST savings:\n%s", csvText)
	}

	// SetDB rebind check on fresh empty DB
	emptyPath := filepath.Join(t.TempDir(), "empty_cepa.db")
	emptyMgr, err := connection.OpenEncrypted(emptyPath, "empty-cepa-key-32-chars-long-ok!")
	if err != nil {
		t.Fatalf("open empty db: %v", err)
	}
	t.Cleanup(func() { _ = emptyMgr.Close() })
	if _, err := migrations.Run(context.Background(), emptyMgr.DB(), "1.0.0", nil); err != nil {
		t.Fatalf("migrate empty db: %v", err)
	}
	svc.SetDB(emptyMgr.DB())
	emptyRep, err := svc.GetCEPASavingsReport(models.CEPASavingsFilter{})
	if err != nil {
		t.Fatalf("empty GetCEPASavingsReport: %v", err)
	}
	if emptyRep.KPIs.TotalCEPABOEs != 0 {
		t.Fatalf("expected 0 CEPA BOEs after SetDB, got %d", emptyRep.KPIs.TotalCEPABOEs)
	}
}
