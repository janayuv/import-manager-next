package boe_entry_test

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/janayuv/import-manager-next/backend/database/connection"
	"github.com/janayuv/import-manager-next/backend/database/migrations"
	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/audit"
	"github.com/janayuv/import-manager-next/backend/services/boe"
	"github.com/janayuv/import-manager-next/backend/services/boe_entry"
	"github.com/janayuv/import-manager-next/backend/services/boe_summary"
	"github.com/janayuv/import-manager-next/backend/services/invoice_wizard"
	"github.com/janayuv/import-manager-next/backend/services/item_master"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/services/shipment"
	"github.com/janayuv/import-manager-next/backend/services/supplier"
)

func almostEq(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestCalculateDutiesStandardCEPARodtepAndCIFLock(t *testing.T) {
	// 1. FOB calculation under Standard, CEPA, and Rodtep
	baseLine := models.BOECalculationItemInput{
		ItemID:            "ITM-1",
		PartNumber:        "PN-1",
		Quantity:          10,
		UnitPrice:         100, // Forex = 1000.00
		ActualBCDRate:     7.5,
		ActualSWSRate:     10,
		ActualIGSTRate:    18,
		CalculationMethod: "Standard",
		BOEBCDRate:        7.5,
		BOESWSRate:        10,
		BOEIGSTRate:       18,
	}

	// FOB with ExRate=80 => INR=80,000, Freight=4000, EXW=1000, InsRate=1% on (80000+1000)=810 -> AV = 85810.0
	resStd, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:      "FOB",
		ExchangeRate:  80,
		FreightCost:   4000,
		EXWCost:       1000,
		InsuranceRate: 1.0,
		Interest:      50,
		LineItems:     []models.BOECalculationItemInput{baseLine},
	})
	if err != nil {
		t.Fatalf("standard calc error: %v", err)
	}
	ln := resStd.Items[0]
	if !almostEq(ln.AssessableValue, 85810.0, 0.01) {
		t.Fatalf("expected AV 85810.0, got %.2f", ln.AssessableValue)
	}
	// BCD = 85810 * 7.5% = 6435.75 -> 6435.8; SWS = 643.575 -> 643.6
	// IGST = (85810 + 6435.75 + 643.575) * 18% = 16720.0785 -> 16720.1
	if !almostEq(ln.BCDValue, 6435.8, 0.11) || !almostEq(ln.SWSValue, 643.6, 0.11) || !almostEq(ln.IGSTValue, 16720.1, 0.11) {
		t.Fatalf("unexpected Standard duties: %+v", ln)
	}

	// 2. Rodtep: scrip boeBcdRate=0, actualBcdRate=7.5 -> SWS & IGST still computed on actualBCD!
	rodLine := baseLine
	rodLine.CalculationMethod = "Rodtep"
	rodLine.BOEBCDRate = 0
	resRod, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:      "FOB",
		ExchangeRate:  80,
		FreightCost:   4000,
		EXWCost:       1000,
		InsuranceRate: 1.0,
		LineItems:     []models.BOECalculationItemInput{rodLine},
	})
	if err != nil {
		t.Fatalf("rodtep calc error: %v", err)
	}
	rLn := resRod.Items[0]
	if rLn.BCDValue != 0 || !almostEq(rLn.SWSValue, 643.6, 0.11) || !almostEq(rLn.IGSTValue, 16720.1, 0.11) {
		t.Fatalf("unexpected Rodtep duties (expected BCD=0, SWS & IGST on actual BCD): %+v", rLn)
	}

	// 3. CEPA preferential rate: boeBcdRate = 2.5 < actualBcdRate 7.5
	cepaLine := baseLine
	cepaLine.CalculationMethod = "CEPA"
	cepaLine.BOEBCDRate = 2.5
	resCEPA, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm: "CIF", ExchangeRate: 80, FreightCost: 5000, EXWCost: 2000, InsuranceRate: 2.0,
		LineItems: []models.BOECalculationItemInput{cepaLine},
	})
	if err != nil {
		t.Fatalf("cepa CIF calc error: %v", err)
	}
	if !resCEPA.CIFZeroLocked || resCEPA.TotalFreight != 0 || resCEPA.TotalEXW != 0 || resCEPA.TotalInsurance != 0 {
		t.Fatalf("expected CIF zero lock enforced, got %+v", resCEPA)
	}
	if resCEPA.HasBlockingBCDOverride {
		t.Fatalf("expected no blocking override when boeBcdRate <= actualBcdRate")
	}
}

func TestBOEEntrySaveBlockersOverridesAndTransitions(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "boe_entry.db"), "test-key-32-chars-minimum-123456")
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
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, _ := supSvc.Create(models.SupplierInput{SupplierName: "Seiko", Country: "Japan", IsActive: true})

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	it, _ := itemSvc.Create(models.ItemInput{
		PartNumber: "SK-10", ItemDescription: "Spindle", Unit: "PCS", Currency: "USD",
		UnitPrice: 100, HSNCode: "8483", SupplierID: sup.ID, IsActive: true, BCD: "7.5", SWS: "10", IGST: "18",
	})

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh, _ := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-BE-1", InvoiceDate: "2026-11-01",
		GoodsCategory: "Machinery", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "CIF",
	})

	wiz := invoice_wizard.NewService(db, secSvc, auditSvc)
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 10, UnitPrice: 100, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18}},
	}); err != nil {
		t.Fatalf("finalize invoice: %v", err)
	}

	boeSvc := boe.NewService(db, secSvc, auditSvc, tmp)
	entrySvc := boe_entry.NewService(db, secSvc, auditSvc)
	sumSvc := boe_summary.NewService(db, secSvc, auditSvc)

	ctxData, err := entrySvc.LoadShipmentContext(sh.ID)
	if err != nil {
		t.Fatalf("load shipment context: %v", err)
	}
	if len(ctxData.Params.LineItems) != 1 || ctxData.Result.CIFZeroLocked != true {
		t.Fatalf("unexpected context: %+v", ctxData)
	}

	// Override CSV skips IGST mismatch & unknown partNo while applying CEPA valid override
	ovCSV := "partNo,calculationMethod,boeBcdRate,boeSwsRate,boeIgstRate\n" +
		"SK-10,CEPA,5.0,10,18\n" +
		"SK-10,Standard,7.5,10,12\n" +
		"NOPE,Standard,7.5,10,18\n"
	ovRes, err := entrySvc.ParseOverrideCSV(ovCSV, ctxData.Params.LineItems)
	if err != nil {
		t.Fatalf("override csv: %v", err)
	}
	if ovRes.AppliedCount != 1 || ovRes.SkippedCount != 2 {
		t.Fatalf("unexpected override csv summary: %+v", ovRes)
	}

	// Save blocker 1: boeBcdRate > actualBcdRate
	badParams := ctxData.Params
	badParams.LineItems[0].BOEBCDRate = 15.0
	if _, err := entrySvc.SaveCalculation(badParams); err == nil {
		t.Fatalf("expected save blocker for boeBcdRate > actualBcdRate")
	}

	// Create BOE with mismatched dutyPaid (> 1 INR difference) vs valid calc total
	goodParams := ctxData.Params
	goodParams.ID = "BOEC-TEST-1"
	goodParams.LineItems = ovRes.Items
	preview, _ := entrySvc.PreviewCalculation(goodParams)
	badBOE, _ := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-9001", BEDate: "2026-11-10", Location: "INMAA4", DutyPaid: preview.CustomsDutyTotal + 100,
	})
	goodParams.BOEID = badBOE.ID
	if _, err := entrySvc.SaveCalculation(goodParams); err == nil {
		t.Fatalf("expected save blocker for dutyPaid mismatch > 1 INR")
	}

	// Verify difference of 2 INR is blocked
	diff2BOE, _ := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-9001B", BEDate: "2026-11-10", Location: "INMAA4", DutyPaid: preview.CustomsDutyTotal + 2,
	})
	goodParams.BOEID = diff2BOE.ID
	if _, err := entrySvc.SaveCalculation(goodParams); err == nil {
		t.Fatalf("expected save blocker for dutyPaid difference of 2 INR")
	}

	// Verify difference of 1 INR is allowed under statutory rounding tolerance
	diff1BOE, _ := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-9001C", BEDate: "2026-11-10", Location: "INMAA4", DutyPaid: preview.CustomsDutyTotal + 1,
	})
	goodParams.BOEID = diff1BOE.ID
	if _, err := entrySvc.SaveCalculation(goodParams); err != nil {
		t.Fatalf("expected save with 1 INR rounding difference to succeed, got: %v", err)
	}

	// Verify matching with explicit RoundOffAdjustment: +1
	goodParams.RoundOffAdjustment = 1.0
	adjSaved, err := entrySvc.SaveCalculation(goodParams)
	if err != nil {
		t.Fatalf("expected save with RoundOffAdjustment=1 to succeed, got: %v", err)
	}
	if adjSaved.CustomsDutyTotal != preview.CustomsDutyTotal+1 {
		t.Fatalf("expected adjusted duty total %.0f, got %.0f", preview.CustomsDutyTotal+1, adjSaved.CustomsDutyTotal)
	}
	goodParams.RoundOffAdjustment = 0.0

	// Create matching BOE and save cleanly -> transitions shipment to ready-dly/customs-clearance
	goodBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-9002", BEDate: "2026-11-10", Location: "INMAA4",
		TotalAssessmentValue: preview.TotalAssessableValue, DutyAmount: preview.CustomsDutyTotal, DutyPaid: preview.CustomsDutyTotal,
	})
	if err != nil {
		t.Fatalf("create matching BOE: %v", err)
	}
	goodParams.BOEID = goodBOE.ID
	saved, err := entrySvc.SaveCalculation(goodParams)
	if err != nil {
		t.Fatalf("expected valid save to succeed, got: %v", err)
	}
	if saved.Status != "Reconciled" {
		t.Fatalf("expected Reconciled status, got %s", saved.Status)
	}

	loadedCtx, err := entrySvc.LoadCalculationContext(saved.ID)
	if err != nil {
		t.Fatalf("load calculation context: %v", err)
	}
	if loadedCtx.Params.ID != saved.ID || loadedCtx.Params.Status != "Reconciled" {
		t.Fatalf("unexpected loaded context: %+v", loadedCtx)
	}

	shAfter, _ := shipSvc.GetByID(sh.ID)
	if shAfter.Status != "customs-clearance" {
		t.Fatalf("expected shipment status to stay customs-clearance after BOE save (no inline ready-dly sweep), got %s", shAfter.Status)
	}

	summaries, err := sumSvc.List("", "")
	if err != nil || len(summaries) != 1 || summaries[0].BENumber != "BE-9002" {
		t.Fatalf("unexpected boe summary list: %+v err=%v", summaries, err)
	}
}

func TestCalculateDutiesUserSpecifiedSingleDigitAndZeroDigitTotals(t *testing.T) {
	// Tests exact user example:
	// each item BCD: 10477.6, SWS: 1047.8, IGST: 20934.3
	// total: BCD: 10478, SWS: 1048, IGST: 20934, Customs duty: 32460
	res, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:      "CIF",
		ExchangeRate:  1.0,
		FreightCost:   0,
		EXWCost:       0,
		InsuranceRate: 0,
		Interest:      0,
		LineItems: []models.BOECalculationItemInput{
			{
				ItemID:            "ITM-USER-1",
				PartNumber:        "PN-USER-1",
				Quantity:          1,
				UnitPrice:         104776.0,
				ActualBCDRate:     10.0,
				ActualSWSRate:     10.0,
				ActualIGSTRate:    18.0,
				CalculationMethod: "Standard",
				BOEBCDRate:        10.0,
				BOESWSRate:        10.0,
				BOEIGSTRate:       18.0,
			},
		},
	})
	if err != nil {
		t.Fatalf("CalculateDuties failed: %v", err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(res.Items))
	}
	ln := res.Items[0]
	if ln.BCDValue != 10477.6 {
		t.Fatalf("expected item BCD 10477.6, got %.1f", ln.BCDValue)
	}
	if ln.SWSValue != 1047.8 {
		t.Fatalf("expected item SWS 1047.8, got %.1f", ln.SWSValue)
	}
	if ln.IGSTValue != 20934.3 {
		t.Fatalf("expected item IGST 20934.3, got %.1f", ln.IGSTValue)
	}
	if res.BCDTotal != 10478 {
		t.Fatalf("expected BCD total 10478, got %.0f", res.BCDTotal)
	}
	if res.SWSTotal != 1048 {
		t.Fatalf("expected SWS total 1048, got %.0f", res.SWSTotal)
	}
	if res.IGSTTotal != 20934 {
		t.Fatalf("expected IGST total 20934, got %.0f", res.IGSTTotal)
	}
	if res.CustomsDutyTotal != 32460 {
		t.Fatalf("expected customs duty total 32460, got %.0f", res.CustomsDutyTotal)
	}
}

func TestCalculateDutiesUserScreenshotDEVP_INZI260827_01(t *testing.T) {
	// From user screenshot:
	// Shipment: DEVP/INZI260827-01 (CIF, ExRate=96.8, Interest=1168)
	// Line 1: 557145 -> Forex 3053.00, Assessable 295530.4, BCD 29553.0, SWS 2955.3, IGST 59047.0
	// Line 2: 557144 -> Forex 1082.40, Assessable 104776.3, BCD 10477.6, SWS 1047.8, IGST 20934.3
	// Line 3: 556972 -> Forex 2426.00, Assessable 234836.8, BCD 23483.7, SWS 2348.4, IGST 46920.4
	// Line 4: 556975 -> Forex 4346.00, Assessable 420692.8, BCD 42069.3, SWS 4206.9, IGST 84054.4
	// Line 5: 556973 -> Forex 31448.00, Assessable 3044166.4, BCD 304416.6, SWS 30441.7, IGST 608224.4
	// Line 6: 556974 -> Forex 5024.00, Assessable 486323.2, BCD 48632.3, SWS 4863.2, IGST 97167.4
	//
	// Expected Totals:
	// Assessable Value: 4586325.9
	// BCD Total: 458633 (sum 458632.5 rounded half-up to 458633)
	// SWS Total: 45863 (sum 45863.3 rounded half-up to 45863)
	// IGST Total: 916348 (sum 916347.9 rounded half-up to 916348)
	// Customs Duty Grand Total: 458633 + 45863 + 916348 + 1168 = 1422012 (matching linked BOE dutyPaid 14,22,012)
	res, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:      "CIF",
		ExchangeRate:  96.8,
		FreightCost:   0,
		EXWCost:       0,
		InsuranceRate: 0,
		Interest:      1168,
		LineItems: []models.BOECalculationItemInput{
			{PartNumber: "557145", Quantity: 1, UnitPrice: 3053.00, ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18, CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18},
			{PartNumber: "557144", Quantity: 1, UnitPrice: 1082.40, ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18, CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18},
			{PartNumber: "556972", Quantity: 1, UnitPrice: 2426.00, ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18, CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18},
			{PartNumber: "556975", Quantity: 1, UnitPrice: 4346.00, ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18, CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18},
			{PartNumber: "556973", Quantity: 1, UnitPrice: 31448.00, ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18, CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18},
			{PartNumber: "556974", Quantity: 1, UnitPrice: 5024.00, ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18, CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18},
		},
	})
	if err != nil {
		t.Fatalf("CalculateDuties failed: %v", err)
	}

	if res.TotalAssessableValue != 4586325.9 {
		t.Fatalf("expected Assessable Total 4586325.9, got %.1f", res.TotalAssessableValue)
	}
	if res.BCDTotal != 458633 {
		t.Fatalf("expected BCD Total 458633, got %.0f", res.BCDTotal)
	}
	if res.SWSTotal != 45863 {
		t.Fatalf("expected SWS Total 45863, got %.0f", res.SWSTotal)
	}
	if res.IGSTTotal != 916348 {
		t.Fatalf("expected IGST Total 916348, got %.0f", res.IGSTTotal)
	}
	if res.Interest != 1168 {
		t.Fatalf("expected Interest 1168, got %.0f", res.Interest)
	}
	if res.CustomsDutyTotal != 1422012 {
		t.Fatalf("expected Customs Duty Grand Total 1422012, got %.0f", res.CustomsDutyTotal)
	}
}

func Test11IncotermsValuationRules(t *testing.T) {
	line := models.BOECalculationItemInput{
		PartNumber: "ITEM-A", Quantity: 10, UnitPrice: 100, // Forex = 1000 USD
		ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
		CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18,
	}

	// 1. CIF: Freight and insurance locked to 0
	resCIF, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm: "CIF", ExchangeRate: 80, FreightCost: 5000, EXWCost: 2000,
		LineItems: []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("CIF error: %v", err)
	}
	if !resCIF.CIFZeroLocked || resCIF.TotalFreight != 0 || resCIF.TotalInsurance != 0 {
		t.Fatalf("expected CIF freight & insurance locked to 0, got %+v", resCIF)
	}
	// Invoice INR = 1000 * 80 = 80000. AV = 80000.0
	if resCIF.TotalAssessableValue != 80000.0 {
		t.Fatalf("expected AV 80000, got %.1f", resCIF.TotalAssessableValue)
	}

	// 2. CFR: Freight included (locked to 0), but Insurance MUST be added (1.125% deemed)
	resCFR, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm: "CFR", ExchangeRate: 80, FreightCost: 5000,
		LineItems: []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("CFR error: %v", err)
	}
	if resCFR.TotalFreight != 0 {
		t.Fatalf("expected CFR freight locked to 0, got %.2f", resCFR.TotalFreight)
	}
	// Deemed insurance = 80000 * 1.125% = 900.0. AV = 80900.0
	if resCFR.TotalInsurance != 900.0 || resCFR.TotalAssessableValue != 80900.0 {
		t.Fatalf("expected CFR ins 900.0, AV 80900.0; got ins=%.1f, AV=%.1f", resCFR.TotalInsurance, resCFR.TotalAssessableValue)
	}

	// 3. FOB: Freight and Insurance added; origin charges included in FOB
	resFOB, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm: "FOB", ExchangeRate: 80, FreightCost: 4000,
		LineItems: []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("FOB error: %v", err)
	}
	// Freight = 4000, Deemed Insurance = 80000 * 1.125% = 900.0 -> AV = 84900.0
	if resFOB.TotalFreight != 4000 || resFOB.TotalInsurance != 900.0 || resFOB.TotalAssessableValue != 84900.0 {
		t.Fatalf("expected FOB freight 4000, ins 900, AV 84900; got %+v", resFOB)
	}

	// 4. EXW: Origin inland transport + export handling + international freight + insurance
	resEXW, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:            "EXW",
		ExchangeRate:        80,
		FreightCost:         4000,
		OriginInlandFreight: 1000,
		ExportHandling:      500,
		LineItems:           []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("EXW error: %v", err)
	}
	// Total origin = 1500. FOB = 80000 + 1500 = 81500. Deemed ins = 81500 * 1.125% = 916.9
	// AV = 80000 + 4000 + 1500 + 916.9 = 86416.9
	if resEXW.TotalOriginCharges != 1500 || resEXW.TotalFreight != 4000 || resEXW.TotalInsurance != 916.9 || resEXW.TotalAssessableValue != 86416.9 {
		t.Fatalf("expected EXW origin 1500, freight 4000, ins 916.9, AV 86416.9; got %+v", resEXW)
	}

	// 5. CIP: Carriage and insurance included
	resCIP, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm: "CIP", ExchangeRate: 80, FreightCost: 3000, ActualInsurance: 500,
		LineItems: []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("CIP error: %v", err)
	}
	if resCIP.TotalFreight != 0 || resCIP.TotalInsurance != 0 {
		t.Fatalf("expected CIP freight & insurance locked to 0, got %+v", resCIP)
	}

	// 6. CPT: Carriage included, insurance added
	resCPT, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm: "CPT", ExchangeRate: 80, FreightCost: 3000,
		LineItems: []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("CPT error: %v", err)
	}
	if resCPT.TotalFreight != 0 || resCPT.TotalInsurance != 900.0 {
		t.Fatalf("expected CPT freight=0, ins=900; got %+v", resCPT)
	}
}

func TestStatutoryInsuranceActualVsDeemed(t *testing.T) {
	line1 := models.BOECalculationItemInput{
		PartNumber: "P1", Quantity: 20, UnitPrice: 100, // Forex = 2000 USD (66.67%)
		ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
		CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18,
	}
	line2 := models.BOECalculationItemInput{
		PartNumber: "P2", Quantity: 10, UnitPrice: 100, // Forex = 1000 USD (33.33%)
		ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
		CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18,
	}

	// Case 1: Actual Insurance entered as INR 3000
	resActual, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:        "FOB",
		ExchangeRate:    80,
		InsuranceMode:   "actual",
		ActualInsurance: 3000,
		LineItems:       []models.BOECalculationItemInput{line1, line2},
	})
	if err != nil {
		t.Fatalf("actual ins error: %v", err)
	}
	// Line 1 should receive 2000 INR (2/3), Line 2 receives 1000 INR (1/3)
	if !almostEq(resActual.Items[0].ItemInsurance, 2000.0, 0.1) {
		t.Fatalf("expected line 1 actual insurance 2000, got %.1f", resActual.Items[0].ItemInsurance)
	}
	if !almostEq(resActual.Items[1].ItemInsurance, 1000.0, 0.1) {
		t.Fatalf("expected line 2 actual insurance 1000, got %.1f", resActual.Items[1].ItemInsurance)
	}
	if resActual.TotalInsurance != 3000.0 {
		t.Fatalf("expected total insurance 3000, got %.1f", resActual.TotalInsurance)
	}

	// Case 2: Statutory Deemed 1.125% of FOB
	resDeemed, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:      "FOB",
		ExchangeRate:  80,
		InsuranceMode: "deemed_1.125",
		LineItems:     []models.BOECalculationItemInput{line1, line2},
	})
	if err != nil {
		t.Fatalf("deemed ins error: %v", err)
	}
	// Line 1 FOB = 2000 * 80 = 160000. Ins = 160000 * 1.125% = 1800.0
	// Line 2 FOB = 1000 * 80 = 80000. Ins = 80000 * 1.125% = 900.0
	if resDeemed.Items[0].ItemInsurance != 1800.0 || resDeemed.Items[1].ItemInsurance != 900.0 {
		t.Fatalf("expected deemed 1800 & 900, got %.1f and %.1f", resDeemed.Items[0].ItemInsurance, resDeemed.Items[1].ItemInsurance)
	}
	if resDeemed.TotalInsurance != 2700.0 {
		t.Fatalf("expected total deemed insurance 2700, got %.1f", resDeemed.TotalInsurance)
	}
}

func TestRoDTEPElectronicScripDebit(t *testing.T) {
	// Importer has INR 10,000 RoDTEP electronic credit scrip on ICEGATE
	line := models.BOECalculationItemInput{
		PartNumber: "ROD-1", Quantity: 10, UnitPrice: 1000, // Forex = 10000 USD
		ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
		CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18,
	}

	// CIF, ExRate=80 -> AV = 800,000.0
	// Gross BCD = 800,000 * 10% = 80,000.0
	// SWS = 80,000 * 10% = 8,000.0
	// IGST = (800,000 + 80,000 + 8,000) * 18% = 888,000 * 18% = 159,840.0
	// Total Customs Duty Liability = 80,000 + 8,000 + 159,840 = 247,840.0
	//
	// RoDTEP Scrip Balance = 50,000
	// RoDTEP Scrip Utilized = 50,000 (debited against BCD)
	// BCD Cash Payable = 80,000 - 50,000 = 30,000
	// SWS remains 8,000 (cash)
	// IGST remains 159,840 (cash)
	// Cash Customs Duty Total = 30,000 + 8,000 + 159,840 = 197,840.0
	res, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:           "CIF",
		ExchangeRate:       80,
		RoDTEPScripBalance: 50000,
		LineItems:          []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("rodtep debit calc error: %v", err)
	}

	if res.GrossBCDTotal != 80000 {
		t.Fatalf("expected Gross BCD 80000, got %.0f", res.GrossBCDTotal)
	}
	if res.RoDTEPScripUtilized != 50000 {
		t.Fatalf("expected RoDTEP Scrip Utilized 50000, got %.0f", res.RoDTEPScripUtilized)
	}
	if res.BCDCashTotal != 30000 {
		t.Fatalf("expected BCD Cash Payable 30000, got %.0f", res.BCDCashTotal)
	}
	if res.SWSTotal != 8000 {
		t.Fatalf("expected SWS Total 8000, got %.0f", res.SWSTotal)
	}
	if res.IGSTTotal != 159840 {
		t.Fatalf("expected IGST Total 159840, got %.0f", res.IGSTTotal)
	}
	if res.CustomsDutyTotal != 247840 {
		t.Fatalf("expected Gross Customs Duty Total 247840, got %.0f", res.CustomsDutyTotal)
	}
	if res.CashCustomsDutyTotal != 197840 {
		t.Fatalf("expected Net Cash Challan Total 197840, got %.0f", res.CashCustomsDutyTotal)
	}

	// Verify line-item level
	ln := res.Items[0]
	if ln.GrossBCD != 80000.0 || ln.RoDTEPUtilized != 50000.0 || ln.BCDCashPayable != 30000.0 {
		t.Fatalf("unexpected line RoDTEP values: %+v", ln)
	}
	if ln.TotalLineDuty != 247840.0 || ln.TotalLineCashDuty != 197840.0 {
		t.Fatalf("unexpected line duty totals: %+v", ln)
	}
}

func TestOpenCoverInsuranceRate0_015(t *testing.T) {
	line := models.BOECalculationItemInput{
		PartNumber: "OC-1", Quantity: 10, UnitPrice: 1000, // Forex = 10000 USD
		ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
		CalculationMethod: "Standard", BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18,
	}

	// FOB with ExRate=80 => INR = 800,000
	// Insurance at Open Cover 0.015% = 800,000 * 0.015% = 120.0 INR
	// AV = 800,000 + 120.0 = 800,120.0 INR
	res, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:      "FOB",
		ExchangeRate:  80,
		InsuranceMode: "open_cover",
		InsuranceRate: 0.015,
		LineItems:     []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("open cover calc failed: %v", err)
	}

	if res.TotalInsurance != 120.0 {
		t.Fatalf("expected Open Cover Insurance 120.0, got %.1f", res.TotalInsurance)
	}
	if res.TotalAssessableValue != 800120.0 {
		t.Fatalf("expected Assessable Value 800120.0, got %.1f", res.TotalAssessableValue)
	}
}

func TestCalculateDutiesRoundOffAdjustment(t *testing.T) {
	line := models.BOECalculationItemInput{
		PartNumber:        "PART-RO-1",
		Quantity:          10,
		UnitPrice:         100,
		ActualBCDRate:     7.5,
		ActualSWSRate:     10.0,
		ActualIGSTRate:    18.0,
		BOEBCDRate:        7.5,
		BOESWSRate:        10.0,
		BOEIGSTRate:       18.0,
		CalculationMethod: "Standard",
	}

	// Base calculation without roundoff
	baseRes, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:     "CIF",
		ExchangeRate: 85,
		LineItems:    []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("base calc failed: %v", err)
	}

	// Test +1 round-off adjustment
	resPlus1, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:           "CIF",
		ExchangeRate:       85,
		RoundOffAdjustment: 1.0,
		LineItems:          []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("plus 1 calc failed: %v", err)
	}
	if resPlus1.RoundOffAdjustment != 1.0 {
		t.Fatalf("expected RoundOffAdjustment 1.0, got %.1f", resPlus1.RoundOffAdjustment)
	}
	if resPlus1.CustomsDutyTotal != baseRes.CustomsDutyTotal+1 {
		t.Fatalf("expected CustomsDutyTotal %.0f, got %.0f", baseRes.CustomsDutyTotal+1, resPlus1.CustomsDutyTotal)
	}
	if resPlus1.CashCustomsDutyTotal != baseRes.CashCustomsDutyTotal+1 {
		t.Fatalf("expected CashCustomsDutyTotal %.0f, got %.0f", baseRes.CashCustomsDutyTotal+1, resPlus1.CashCustomsDutyTotal)
	}

	// Test -1 round-off adjustment
	resMinus1, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:           "CIF",
		ExchangeRate:       85,
		RoundOffAdjustment: -1.0,
		LineItems:          []models.BOECalculationItemInput{line},
	})
	if err != nil {
		t.Fatalf("minus 1 calc failed: %v", err)
	}
	if resMinus1.RoundOffAdjustment != -1.0 {
		t.Fatalf("expected RoundOffAdjustment -1.0, got %.1f", resMinus1.RoundOffAdjustment)
	}
	if resMinus1.CustomsDutyTotal != baseRes.CustomsDutyTotal-1 {
		t.Fatalf("expected CustomsDutyTotal %.0f, got %.0f", baseRes.CustomsDutyTotal-1, resMinus1.CustomsDutyTotal)
	}

	// Test round-off limit validation (> 50 INR)
	_, errOverLimit := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:           "CIF",
		ExchangeRate:       85,
		RoundOffAdjustment: 55.0,
		LineItems:          []models.BOECalculationItemInput{line},
	})
	if errOverLimit == nil {
		t.Fatalf("expected error for roundoff adjustment > 50")
	}
}

func TestLoadShipmentContextPrefillsBOEIDFromShipment(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "boe_prefill.db"), "test-key-32-chars-minimum-123456")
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
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, _ := supSvc.Create(models.SupplierInput{SupplierName: "Fanuc", Country: "Japan", IsActive: true})

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	it, _ := itemSvc.Create(models.ItemInput{
		PartNumber: "FN-10", ItemDescription: "Servo", Unit: "PCS", Currency: "USD",
		UnitPrice: 100, HSNCode: "8501", SupplierID: sup.ID, IsActive: true, BCD: "7.5", SWS: "10", IGST: "18",
	})

	boeSvc := boe.NewService(db, secSvc, auditSvc, tmp)
	firstCopyBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-PRE-1", BEDate: "2026-11-18", Location: "INMAA4", DutyPaid: 0, BOEStage: "FIRST_COPY",
	})
	if err != nil {
		t.Fatalf("create BOE: %v", err)
	}

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh, err := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-PRE-1", InvoiceDate: "2026-11-15",
		GoodsCategory: "Machinery", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "CIF",
		BOEID: firstCopyBOE.ID,
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	wiz := invoice_wizard.NewService(db, secSvc, auditSvc)
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 10, UnitPrice: 100, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18}},
	}); err != nil {
		t.Fatalf("finalize invoice: %v", err)
	}

	entrySvc := boe_entry.NewService(db, secSvc, auditSvc)
	ctxData, err := entrySvc.LoadShipmentContext(sh.ID)
	if err != nil {
		t.Fatalf("LoadShipmentContext failed: %v", err)
	}
	if ctxData.HasSaved {
		t.Fatalf("expected HasSaved=false when no calculation row exists")
	}
	if ctxData.Params.BOEID != firstCopyBOE.ID {
		t.Fatalf("expected Params.BOEID=%s prefilled from shipment, got %q", firstCopyBOE.ID, ctxData.Params.BOEID)
	}
}

func TestSaveCalculationAllowsAwaitingWhenDutyPaidZero(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "boe_awaiting.db"), "test-key-32-chars-minimum-123456")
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
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, _ := supSvc.Create(models.SupplierInput{SupplierName: "Mitsubishi", Country: "Japan", IsActive: true})

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	it, _ := itemSvc.Create(models.ItemInput{
		PartNumber: "MB-20", ItemDescription: "Controller", Unit: "PCS", Currency: "USD",
		UnitPrice: 100, HSNCode: "8537", SupplierID: sup.ID, IsActive: true, BCD: "7.5", SWS: "10", IGST: "18",
	})

	boeSvc := boe.NewService(db, secSvc, auditSvc, tmp)
	firstCopyBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-FC-10", BEDate: "2026-11-19", Location: "INMAA4", DutyPaid: 0, BOEStage: "FIRST_COPY",
	})
	if err != nil {
		t.Fatalf("create First Copy BOE: %v", err)
	}

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh1, err := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-FC-10", InvoiceDate: "2026-11-18",
		GoodsCategory: "Electronics", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "CIF",
		BOEID: firstCopyBOE.ID,
	})
	if err != nil {
		t.Fatalf("create sh1: %v", err)
	}

	wiz := invoice_wizard.NewService(db, secSvc, auditSvc)
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh1.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 10, UnitPrice: 100, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18}},
	}); err != nil {
		t.Fatalf("finalize invoice 1: %v", err)
	}

	entrySvc := boe_entry.NewService(db, secSvc, auditSvc)
	ctx1, err := entrySvc.LoadShipmentContext(sh1.ID)
	if err != nil {
		t.Fatalf("load ctx1: %v", err)
	}
	saved1, err := entrySvc.SaveCalculation(ctx1.Params)
	if err != nil {
		t.Fatalf("expected SaveCalculation to succeed when linked BOE duty_paid=0, got: %v", err)
	}
	if saved1.Status != "Awaiting BOE Data" {
		t.Fatalf("expected status 'Awaiting BOE Data' when duty_paid=0, got %q", saved1.Status)
	}

	// Second shipment cannot steal firstCopyBOE (1:1 BOE guard)
	sh2, err := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "INV-FC-11", InvoiceDate: "2026-11-19",
		GoodsCategory: "Electronics", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "CIF",
	})
	if err != nil {
		t.Fatalf("create sh2: %v", err)
	}
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh2.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 10, UnitPrice: 100, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18}},
	}); err != nil {
		t.Fatalf("finalize invoice 2: %v", err)
	}

	ctx2, err := entrySvc.LoadShipmentContext(sh2.ID)
	if err != nil {
		t.Fatalf("load ctx2: %v", err)
	}
	ctx2.Params.BOEID = firstCopyBOE.ID
	if _, err := entrySvc.SaveCalculation(ctx2.Params); err == nil {
		t.Fatalf("expected 1:1 BOE guard to reject saving sh2 with BOE already claimed by sh1")
	}

	// Linked BOE with duty_paid > 0 that mismatches computed duty MUST still be blocked
	mismatchBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-MM-11", BEDate: "2026-11-20", Location: "INMAA4", DutyPaid: 100,
	})
	if err != nil {
		t.Fatalf("create mismatch BOE: %v", err)
	}
	ctx2.Params.BOEID = mismatchBOE.ID
	if _, err := entrySvc.SaveCalculation(ctx2.Params); err == nil {
		t.Fatalf("expected SaveCalculation to block mismatch when duty_paid > 0")
	}

	// Linked BOE with matching duty_paid > 0 syncs shipments.boe_id inside transaction
	matchBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-OK-11", BEDate: "2026-11-20", Location: "INMAA4", DutyPaid: ctx2.Result.CustomsDutyTotal,
	})
	if err != nil {
		t.Fatalf("create match BOE: %v", err)
	}
	ctx2.Params.BOEID = matchBOE.ID
	saved2, err := entrySvc.SaveCalculation(ctx2.Params)
	if err != nil {
		t.Fatalf("expected SaveCalculation with matching duty_paid to succeed, got: %v", err)
	}
	if saved2.Status != "Reconciled" {
		t.Fatalf("expected status 'Reconciled', got %q", saved2.Status)
	}
	sh2After, err := shipSvc.GetByID(sh2.ID)
	if err != nil || sh2After.BOEID != matchBOE.ID {
		t.Fatalf("expected sh2.BOEID synced to %s, got %+v err=%v", matchBOE.ID, sh2After, err)
	}

	// Verify audit_logs and user_activity_audit_logs recorded for SaveCalculation
	var calcAuditCount, calcActivityCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE table_name = 'boe_calculations' AND row_id = ?`, saved2.ID).Scan(&calcAuditCount); err != nil || calcAuditCount < 1 {
		t.Fatalf("expected audit_logs entry for boe_calculations %s, got %d err=%v", saved2.ID, calcAuditCount, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM user_activity_audit_logs WHERE entity_type = 'boe_calculation' AND entity_id = ? AND action_name = 'boe_calc.save'`, saved2.ID).Scan(&calcActivityCount); err != nil || calcActivityCount < 1 {
		t.Fatalf("expected user_activity_audit_logs entry for boe_calculation %s, got %d err=%v", saved2.ID, calcActivityCount, err)
	}

	// Cross-shipment boe_calculations.boe_id conflict must block SaveCalculation even when other shipment.boe_id is NULL
	orphanBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-ORPH-1", BEDate: "2026-11-21", Location: "INMAA4", DutyPaid: 0,
	})
	if err != nil {
		t.Fatalf("create orphan BOE: %v", err)
	}
	if _, err := db.Exec(`UPDATE shipments SET boe_id = NULL WHERE id = ?`, sh1.ID); err != nil {
		t.Fatalf("clear sh1 boe_id: %v", err)
	}
	if _, err := db.Exec(`UPDATE boe_calculations SET boe_id = ? WHERE id = ?`, orphanBOE.ID, saved1.ID); err != nil {
		t.Fatalf("point saved1 calculation to orphanBOE: %v", err)
	}
	ctx2.Params.BOEID = orphanBOE.ID
	if _, err := entrySvc.SaveCalculation(ctx2.Params); err == nil {
		t.Fatalf("expected SaveCalculation to reject BOE already linked to sh1 via boe_calculations")
	}

	// Canonical sh.BOEID overrides stale boe_calculations.boe_id in LoadShipmentContext
	newCanonicalBOE, err := boeSvc.Create(models.BOEDetailInput{
		BENumber: "BE-CANON-1", BEDate: "2026-11-22", Location: "INMAA4", DutyPaid: 0,
	})
	if err != nil {
		t.Fatalf("create newCanonicalBOE: %v", err)
	}
	if _, err := db.Exec(`UPDATE shipments SET boe_id = ? WHERE id = ?`, newCanonicalBOE.ID, sh1.ID); err != nil {
		t.Fatalf("set sh1 canonical boe_id: %v", err)
	}
	reloadedCtx1, err := entrySvc.LoadShipmentContext(sh1.ID)
	if err != nil {
		t.Fatalf("reload sh1 context: %v", err)
	}
	if reloadedCtx1.Params.BOEID != newCanonicalBOE.ID {
		t.Fatalf("expected LoadShipmentContext to prefer canonical sh.BOEID %s over stale calc boe_id, got %q", newCanonicalBOE.ID, reloadedCtx1.Params.BOEID)
	}

	// Unlinking BOE (Params.BOEID = "") in SaveCalculation clears shipments.boe_id and resets Reconciled -> Awaiting BOE Data
	unlinkCtx, err := entrySvc.LoadShipmentContext(sh2.ID)
	if err != nil {
		t.Fatalf("load sh2 context for unlink: %v", err)
	}
	unlinkCtx.Params.BOEID = ""
	unlinkedSaved, err := entrySvc.SaveCalculation(unlinkCtx.Params)
	if err != nil {
		t.Fatalf("SaveCalculation with cleared BOEID failed: %v", err)
	}
	if unlinkedSaved.Status != "Awaiting BOE Data" {
		t.Fatalf("expected unlinked SaveCalculation status 'Awaiting BOE Data', got %q", unlinkedSaved.Status)
	}
	sh2Unlinked, err := shipSvc.GetByID(sh2.ID)
	if err != nil || sh2Unlinked.BOEID != "" {
		t.Fatalf("expected sh2.BOEID cleared when unlinked via SaveCalculation, got %+v err=%v", sh2Unlinked, err)
	}
}

func TestCalculateDuties_AirFreight20PercentFOBCapAndDeemed20(t *testing.T) {
	// User example: FOB USD 10,000 (@ 95 INR = 950,000 INR), Actual air freight USD 3,000 (285,000 INR).
	// 20% of FOB = 190,000 INR => freight considered for customs must be capped at 190,000 INR.
	resCapped, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:        "FOB",
		ShipmentMode:    "Air",
		AirFreightBasis: "actual_capped",
		ExchangeRate:    95.0,
		FreightCost:     285000,
		InsuranceMode:   "included",
		LineItems: []models.BOECalculationItemInput{
			{
				PartNumber: "AIR-1", Quantity: 100, UnitPrice: 100, // 10,000 USD = 950,000 INR
				ActualBCDRate: 10, ActualSWSRate: 10, ActualIGSTRate: 18,
				BOEBCDRate: 10, BOESWSRate: 10, BOEIGSTRate: 18,
			},
		},
	})
	if err != nil {
		t.Fatalf("CalculateDuties actual_capped failed: %v", err)
	}
	if !resCapped.FreightCappedAt20Pct || resCapped.MaxAirFreight20Pct != 190000 || resCapped.TotalFreight != 190000 {
		t.Fatalf("expected air freight capped at 190000 (20%% of 950000), got %+v", resCapped)
	}
	if resCapped.TotalAssessableValue != 1140000 {
		t.Fatalf("expected assessable value 1140000 (950000 + 190000), got %.2f", resCapped.TotalAssessableValue)
	}

	// Not ascertainable air freight => deemed 20% of FOB (e.g., FOB 40,045 INR -> freight 8,009 INR)
	resDeemed, err := boe_entry.CalculateDuties(models.BOECalcParams{
		Incoterm:        "FOB",
		ShipmentMode:    "Air",
		AirFreightBasis: "deemed_20",
		ExchangeRate:    95.345238, // 420 * 95.345238 = 40045.00
		FreightCost:     0,
		InsuranceMode:   "rate",
		InsuranceRate:   1.125,
		LineItems: []models.BOECalculationItemInput{
			{
				PartNumber: "AIR-2", Quantity: 420, UnitPrice: 1,
				ActualBCDRate: 15, ActualSWSRate: 10, ActualIGSTRate: 18,
				BOEBCDRate: 15, BOESWSRate: 10, BOEIGSTRate: 18,
			},
		},
	})
	if err != nil {
		t.Fatalf("CalculateDuties deemed_20 failed: %v", err)
	}
	if !resDeemed.FreightCappedAt20Pct || resDeemed.TotalFreight != 8009 {
		t.Fatalf("expected deemed 20%% air freight 8009, got %+v", resDeemed)
	}
}

func TestSaveCalculationUpsertsActiveShipmentWithoutDuplicates(t *testing.T) {
	tmp := t.TempDir()
	mgr, err := connection.OpenEncrypted(filepath.Join(tmp, "boe_upsert.db"), "test-key-32-chars-minimum-123456")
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
	if _, err := secSvc.CompleteAdminSetup("admin", "StrongPass1!"); err != nil {
		t.Fatalf("setup admin: %v", err)
	}

	supSvc := supplier.NewService(db, secSvc, auditSvc)
	sup, _ := supSvc.Create(models.SupplierInput{SupplierName: "INZI Controls", Country: "Korea", IsActive: true})

	itemSvc := item_master.NewService(db, secSvc, auditSvc, tmp)
	it, _ := itemSvc.Create(models.ItemInput{
		PartNumber: "INZI-10", ItemDescription: "Valve", Unit: "PCS", Currency: "USD",
		UnitPrice: 100, HSNCode: "8481", SupplierID: sup.ID, IsActive: true, BCD: "7.5", SWS: "10", IGST: "18",
	})

	shipSvc := shipment.NewService(db, secSvc, auditSvc)
	sh, err := shipSvc.Create(models.ShipmentInput{
		SupplierID: sup.ID, InvoiceNumber: "ICKK-010", InvoiceDate: "2026-12-10",
		GoodsCategory: "Auto Parts", InvoiceValue: 1000, InvoiceCurrency: "USD", Incoterm: "CIF",
	})
	if err != nil {
		t.Fatalf("create shipment: %v", err)
	}

	wiz := invoice_wizard.NewService(db, secSvc, auditSvc)
	if _, err := wiz.SaveInvoice(models.SaveInvoiceRequest{
		ShipmentID: sh.ID, Finalize: true, LineTotalDecimals: 2, InvoiceTotalDecimals: 2,
		Lines: []models.InvoiceLineInput{{ItemID: it.ID, Quantity: 10, UnitPrice: 100, DutyPercent: 7.5, SWSPercent: 10, IGSTPercent: 18}},
	}); err != nil {
		t.Fatalf("finalize invoice: %v", err)
	}

	entrySvc := boe_entry.NewService(db, secSvc, auditSvc)
	ctx, err := entrySvc.LoadShipmentContext(sh.ID)
	if err != nil {
		t.Fatalf("load ctx: %v", err)
	}
	ctx.Params.ID = ""
	saved1, err := entrySvc.SaveCalculation(ctx.Params)
	if err != nil {
		t.Fatalf("first SaveCalculation failed: %v", err)
	}

	// Second call with empty ID (simulating stale frontend state) must update the existing active row.
	ctx.Params.ID = ""
	saved2, err := entrySvc.SaveCalculation(ctx.Params)
	if err != nil {
		t.Fatalf("second SaveCalculation failed: %v", err)
	}
	if saved2.ID != saved1.ID {
		t.Fatalf("expected second save to reuse ID %q, got %q", saved1.ID, saved2.ID)
	}

	var activeCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM boe_calculations WHERE shipment_id = ? AND deleted_at IS NULL`, sh.ID).Scan(&activeCount); err != nil || activeCount != 1 {
		t.Fatalf("expected 1 active boe_calculations row, got %d (err=%v)", activeCount, err)
	}
}
