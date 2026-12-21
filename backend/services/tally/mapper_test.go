package tally

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/janayuv/import-manager-next/backend/models"
)

func baseMapperInput(entryKind string) MapperInput {
	return MapperInput{
		CompanyID: "COMP-1",
		EntryKind: entryKind,
		Context: models.BOECalculationContext{
			HasSaved: true,
			Shipment: models.Shipment{
				ID:                  "SHIP-1",
				SupplierID:          "SUP-1",
				SupplierName:        "Seoul Steel Co., Ltd.",
				InvoiceNumber:       "CNF-2610-03",
				InvoiceDate:         "2026-10-08",
				GoodsCategory:       "Raw Material",
				InvoiceValue:        20791296,
				InvoiceCurrency:     "KRW",
				FactoryDeliveryDate: "2026-12-16",
			},
			Params: models.BOECalcParams{
				ID:           "CALC-1",
				ShipmentID:   "SHIP-1",
				BOEID:        "BOE-1",
				Status:       "Reconciled",
				ExchangeRate: 0.0725,
			},
			Result: models.BOECalculationResult{
				TotalInvoiceValue: 20791296,
				BCDTotal:          196876,
				SWSTotal:          19688,
				IGSTTotal:         108729,
				CustomsDutyTotal:  325293,
			},
		},
		BOE: &models.BOEDetail{
			ID:       "BOE-1",
			BENumber: "4808561",
			BEDate:   "2026-11-03",
			Location: "INMAA4",
		},
		Supplier: models.Supplier{
			ID:           "SUP-1",
			SupplierName: "Seoul Steel Co., Ltd.",
			ShortName:    "SEOUL STEEL",
		},
		Settings: models.TallySettings{
			ID:                     1,
			InvoiceVoucherType:     "Purchase",
			BOEVoucherType:         "Import Purchases",
			DefaultPurchaseLedger:  "Raw Materials - Imported",
			IGSTLedger:             "IGST Receivable (IMPORT)",
			CustomsDutyLedger:      "Customs Duty Paid(Raw Matl)",
			CustomsAdvanceLedger:   "Customs Duty Advance",
			InvoiceSupplierRefType: "New Ref",
			BOEAdvanceRefType:      "New Ref",
		},
		SupplierLedgerName: "Seoul Steel Co., Ltd.",
		SupplierBillwise:   true,
		PurchaseLedgerName: "Raw Materials - Imported",
		AdvanceBillwise:    true,
	}
}

func TestBuildInvoiceVoucher_KRWSingleRound(t *testing.T) {
	in := baseMapperInput("INVOICE")
	prev, err := BuildVoucherPreview(in)
	if err != nil {
		t.Fatalf("BuildVoucherPreview(INVOICE) unexpected error: %v", err)
	}

	if prev.TotalAmountINR != 1507369 {
		t.Fatalf("expected TotalAmountINR = 1507369, got %d", prev.TotalAmountINR)
	}
	if prev.TotalDrINR != 1507369 || prev.TotalCrINR != 1507369 {
		t.Fatalf("expected Dr=Cr=1507369, got Dr=%d Cr=%d", prev.TotalDrINR, prev.TotalCrINR)
	}
	if prev.PrimaryRefNo != "CNF-2610-03/08.10.26" {
		t.Fatalf("expected PrimaryRefNo = CNF-2610-03/08.10.26, got %q", prev.PrimaryRefNo)
	}
	if prev.VoucherDate != "2026-12-16" || prev.MissingDeliveryDate {
		t.Fatalf("expected VoucherDate=2026-12-16 and MissingDeliveryDate=false, got %q (%v)", prev.VoucherDate, prev.MissingDeliveryDate)
	}
	if len(prev.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(prev.Lines))
	}

	var crLine, drLine *models.TallyVoucherLine
	for i := range prev.Lines {
		switch prev.Lines[i].DrCr {
		case "Cr":
			crLine = &prev.Lines[i]
		case "Dr":
			drLine = &prev.Lines[i]
		}
	}
	if crLine == nil || drLine == nil {
		t.Fatalf("expected both Cr and Dr lines, got %+v", prev.Lines)
	}
	if crLine.AmountINR != 1507369 || crLine.Ledger != "Seoul Steel Co., Ltd." {
		t.Fatalf("unexpected Cr line: %+v", *crLine)
	}
	if drLine.AmountINR != 1507369 || drLine.Ledger != "Raw Materials - Imported" {
		t.Fatalf("unexpected Dr line: %+v", *drLine)
	}

	if !strings.Contains(prev.Narration, "KRW :20791296 Exch Rate:7.25/100") {
		t.Fatalf("narration missing KRW per-100 rate format: %q", prev.Narration)
	}
	if !strings.Contains(prev.Narration, "Rs.325293") {
		t.Fatalf("narration missing plain-digit Rs.325293: %q", prev.Narration)
	}
	if !strings.Contains(prev.Narration, "Bill of Entry No: 4808561/03.11.26") {
		t.Fatalf("narration missing BOE ref: %q", prev.Narration)
	}
}

func TestBuildInvoiceVoucher_NoDoubleRounding(t *testing.T) {
	in := baseMapperInput("INVOICE")
	in.Context.Shipment.InvoiceCurrency = "USD"
	in.Context.Shipment.InvoiceValue = 1.00
	in.Context.Result.TotalInvoiceValue = 1.00
	in.Context.Params.ExchangeRate = 100.495

	prev, err := BuildVoucherPreview(in)
	if err != nil {
		t.Fatalf("BuildVoucherPreview(USD) unexpected error: %v", err)
	}
	if prev.TotalAmountINR != 100 {
		t.Fatalf("expected single-round AmountINR = 100 (no double rounding to 101), got %d", prev.TotalAmountINR)
	}
	if !strings.Contains(prev.Narration, "USD :1.00 Exch Rate:100.495") {
		t.Fatalf("unexpected USD narration formatting: %q", prev.Narration)
	}
}

func TestBuildBOEVoucher_StandardAndCEPAZeroBCD(t *testing.T) {
	// Standard case
	std := baseMapperInput("BOE")
	std.BOE.BEDate = "2026-11-02"
	prevStd, err := BuildVoucherPreview(std)
	if err != nil {
		t.Fatalf("BuildVoucherPreview(BOE standard) unexpected error: %v", err)
	}
	if prevStd.BOERefNo != "4808561/02.11.26" {
		t.Fatalf("expected BOERefNo = 4808561/02.11.26, got %q", prevStd.BOERefNo)
	}
	if prevStd.TotalDrINR != 325293 || prevStd.TotalCrINR != 325293 {
		t.Fatalf("expected Dr=Cr=325293, got Dr=%d Cr=%d", prevStd.TotalDrINR, prevStd.TotalCrINR)
	}
	if len(prevStd.Lines) != 3 {
		t.Fatalf("expected 3 BOE lines, got %d", len(prevStd.Lines))
	}
	if prevStd.Lines[0].AmountINR != 108729 || prevStd.Lines[0].OmittedInXML {
		t.Fatalf("unexpected IGST line: %+v", prevStd.Lines[0])
	}
	if prevStd.Lines[1].AmountINR != 216564 || prevStd.Lines[1].OmittedInXML {
		t.Fatalf("unexpected Customs Duty Paid line: %+v", prevStd.Lines[1])
	}
	if prevStd.Lines[2].AmountINR != 325293 || prevStd.Lines[2].DrCr != "Cr" || prevStd.Lines[2].RefNo != "4808561/02.11.26" {
		t.Fatalf("unexpected Customs Duty Advance line: %+v", prevStd.Lines[2])
	}
	expectedNarration := "Being Custom Duty Paid SEOUL STEEL Inv No:CNF-2610-03/08.10.26 Bill of Entry No 4808561/02.11.26 Rs.325293"
	if prevStd.Narration != expectedNarration {
		t.Fatalf("expected narration %q, got %q", expectedNarration, prevStd.Narration)
	}

	// CEPA 0% BCD/SWS case
	cepa := baseMapperInput("BOE")
	cepa.BOE.BEDate = "2026-11-02"
	cepa.Context.Result.BCDTotal = 0
	cepa.Context.Result.SWSTotal = 0
	cepa.Context.Result.IGSTTotal = 50000
	cepa.Context.Result.CustomsDutyTotal = 50000
	prevCepa, err := BuildVoucherPreview(cepa)
	if err != nil {
		t.Fatalf("BuildVoucherPreview(BOE CEPA) unexpected error: %v", err)
	}
	if prevCepa.TotalDrINR != 50000 || prevCepa.TotalCrINR != 50000 {
		t.Fatalf("expected Dr=Cr=50000, got Dr=%d Cr=%d", prevCepa.TotalDrINR, prevCepa.TotalCrINR)
	}
	dutyLine := prevCepa.Lines[1]
	if dutyLine.AmountINR != 0 || !dutyLine.OmittedInXML || dutyLine.AmountLabel != "0 (omitted in XML)" {
		t.Fatalf("expected 0-INR Customs Duty Paid line marked OmittedInXML with label, got %+v", dutyLine)
	}
	if prevCepa.BOERefNo != "4808561/02.11.26" {
		t.Fatalf("expected BOERefNo = 4808561/02.11.26, got %q", prevCepa.BOERefNo)
	}
}

func TestBuildBOEVoucher_RandomizedDrEqualsCrAndDriftBlock(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 200; i++ {
		bcd := float64(rng.Intn(500000))
		sws := float64(rng.Intn(50000))
		igst := float64(rng.Intn(500000) + 1)
		interest := float64(rng.Intn(5000))
		roundOff := -float64(rng.Intn(5)) // negative round-off adjustment
		if bcd+sws+interest+roundOff < 0 {
			roundOff = 0
		}
		grandTotal := bcd + sws + igst + interest + roundOff

		in := baseMapperInput("BOE")
		in.Context.Result.BCDTotal = bcd
		in.Context.Result.SWSTotal = sws
		in.Context.Result.IGSTTotal = igst
		in.Context.Result.Interest = interest
		in.Context.Result.RoundOffAdjustment = roundOff
		in.Context.Result.CustomsDutyTotal = grandTotal

		prev, err := BuildVoucherPreview(in)
		if err != nil {
			t.Fatalf("iter %d: unexpected error for balanced BOE: %v", i, err)
		}
		var drSum, crSum int64
		for _, ln := range prev.Lines {
			if ln.DrCr == "Dr" {
				drSum += ln.AmountINR
			} else if ln.DrCr == "Cr" {
				crSum += ln.AmountINR
			}
		}
		if drSum != crSum || drSum != prev.TotalAmountINR {
			t.Fatalf("iter %d: Dr (%d) != Cr (%d) != Total (%d)", i, drSum, crSum, prev.TotalAmountINR)
		}

		// Simulate OtherCustomsDutiesTotal or component drift
		drifted := in
		drifted.Context.Result.CustomsDutyTotal = grandTotal + float64(rng.Intn(500)+1)
		if _, err := BuildVoucherPreview(drifted); err == nil {
			t.Fatalf("iter %d: expected drift error when CustomsDutyTotal != component sum", i)
		} else if !strings.Contains(err.Error(), "Δ") {
			t.Fatalf("iter %d: expected delta message with Δ, got %v", i, err)
		}
	}
}

func TestMapper_LegacyDatesAndDeliveryFallback(t *testing.T) {
	// Legacy DD/MM/YYYY invoice_date normalizes cleanly to DD.MM.YY
	in := baseMapperInput("INVOICE")
	in.Context.Shipment.InvoiceDate = "08/10/2026"
	prev, err := BuildVoucherPreview(in)
	if err != nil {
		t.Fatalf("unexpected error for legacy DMY invoice_date: %v", err)
	}
	if prev.PrimaryRefNo != "CNF-2610-03/08.10.26" {
		t.Fatalf("expected PrimaryRefNo CNF-2610-03/08.10.26, got %q", prev.PrimaryRefNo)
	}
	if prev.InvoiceDateNormalized != "2026-10-08" {
		t.Fatalf("expected normalized invoice date 2026-10-08, got %q", prev.InvoiceDateNormalized)
	}

	// Unparseable be_date returns explicit error
	badBE := baseMapperInput("INVOICE")
	badBE.BOE.BEDate = "invalid"
	if _, err := BuildVoucherPreview(badBE); err == nil {
		t.Fatalf("expected explicit error for unparseable be_date")
	}

	// Empty factory_delivery_date falls back to date_of_delivery
	fallback := baseMapperInput("INVOICE")
	fallback.Context.Shipment.FactoryDeliveryDate = "   "
	fallback.Context.Shipment.DateOfDelivery = "15/12/2026"
	prevFB, err := BuildVoucherPreview(fallback)
	if err != nil {
		t.Fatalf("unexpected error on date_of_delivery fallback: %v", err)
	}
	if prevFB.VoucherDate != "2026-12-15" || prevFB.MissingDeliveryDate {
		t.Fatalf("expected fallback VoucherDate=2026-12-15 and MissingDeliveryDate=false, got %q (%v)", prevFB.VoucherDate, prevFB.MissingDeliveryDate)
	}

	// Empty both sets MissingDeliveryDate = true and leaves VoucherDate = ""
	missing := baseMapperInput("INVOICE")
	missing.Context.Shipment.FactoryDeliveryDate = ""
	missing.Context.Shipment.DateOfDelivery = ""
	prevMissing, err := BuildVoucherPreview(missing)
	if err != nil {
		t.Fatalf("unexpected error when both delivery dates are empty: %v", err)
	}
	if !prevMissing.MissingDeliveryDate || prevMissing.VoucherDate != "" {
		t.Fatalf("expected MissingDeliveryDate=true and VoucherDate=\"\", got %v %q", prevMissing.MissingDeliveryDate, prevMissing.VoucherDate)
	}
}

func TestComputeSourceHash_IgnoresPreviewEdits(t *testing.T) {
	baseIn := baseMapperInput("BOE")
	basePrev, err := BuildVoucherPreview(baseIn)
	if err != nil {
		t.Fatalf("base BuildVoucherPreview failed: %v", err)
	}

	editedIn := baseMapperInput("BOE")
	editedIn.VoucherDateOverride = "2026-12-20"
	editedIn.PrimaryRefNoOverride = "CUSTOM-REF/01"
	editedIn.BOERefNoOverride = "BE-CUSTOM/02"
	editedIn.NarrationOverride = "Operator edited narration"
	editedPrev, err := BuildVoucherPreview(editedIn)
	if err != nil {
		t.Fatalf("edited BuildVoucherPreview failed: %v", err)
	}
	if editedPrev.SourceHash != basePrev.SourceHash {
		t.Fatalf("expected SourceHash unchanged across preview overrides: base=%s edited=%s", basePrev.SourceHash, editedPrev.SourceHash)
	}

	// Changing IGSTTotal changes SourceHash
	igstChanged := baseMapperInput("BOE")
	igstChanged.Context.Result.IGSTTotal = 108730
	igstChanged.Context.Result.CustomsDutyTotal = 325294
	igstPrev, err := BuildVoucherPreview(igstChanged)
	if err != nil {
		t.Fatalf("igstChanged BuildVoucherPreview failed: %v", err)
	}
	if igstPrev.SourceHash == basePrev.SourceHash {
		t.Fatalf("expected SourceHash to change when IGSTTotal changes")
	}

	// Changing ExchangeRate changes SourceHash
	rateChanged := baseMapperInput("BOE")
	rateChanged.Context.Params.ExchangeRate = 0.0730
	ratePrev, err := BuildVoucherPreview(rateChanged)
	if err != nil {
		t.Fatalf("rateChanged BuildVoucherPreview failed: %v", err)
	}
	if ratePrev.SourceHash == basePrev.SourceHash {
		t.Fatalf("expected SourceHash to change when ExchangeRate changes")
	}
}

func TestEvaluateEligibility(t *testing.T) {
	in := baseMapperInput("INVOICE")

	ok, badge := EvaluateEligibility(in.Context, in.BOE)
	if !ok || badge != "Ready" {
		t.Fatalf("expected Ready, got (%v, %q)", ok, badge)
	}

	noSaved := in.Context
	noSaved.HasSaved = false
	if ok, badge := EvaluateEligibility(noSaved, in.BOE); ok || badge != "Awaiting BOE Data" {
		t.Fatalf("expected Awaiting BOE Data, got (%v, %q)", ok, badge)
	}

	if ok, badge := EvaluateEligibility(in.Context, nil); ok || badge != "Missing BOE Link" {
		t.Fatalf("expected Missing BOE Link, got (%v, %q)", ok, badge)
	}

	bcdBlock := in.Context
	bcdBlock.Result.HasBlockingBCDOverride = true
	if ok, badge := EvaluateEligibility(bcdBlock, in.BOE); ok || badge != "BCD override" {
		t.Fatalf("expected BCD override, got (%v, %q)", ok, badge)
	}

	rodtepBlock := in.Context
	rodtepBlock.Result.HasBlockingRoDTEPOverrun = true
	if ok, badge := EvaluateEligibility(rodtepBlock, in.BOE); ok || badge != "Calculation error" {
		t.Fatalf("expected Calculation error, got (%v, %q)", ok, badge)
	}

	disc := in.Context
	disc.Params.Status = "Discrepancy Found"
	if ok, badge := EvaluateEligibility(disc, in.BOE); ok || badge != "Discrepancy Found" {
		t.Fatalf("expected Discrepancy Found, got (%v, %q)", ok, badge)
	}
}

func TestMapper_EdgeCases(t *testing.T) {
	// JPY per-100 formatting and SupplierName fallback when ShortName is empty
	in := baseMapperInput("INVOICE")
	in.Supplier.ShortName = "   "
	in.Context.Shipment.InvoiceCurrency = "JPY"
	in.Context.Shipment.InvoiceValue = 1000000
	in.Context.Result.TotalInvoiceValue = 999000 // triggers non-blocking mismatch warning
	in.Context.Params.ExchangeRate = 0.5625
	in.Settings.BOERefPrefix = "BE-"

	prev, err := BuildVoucherPreview(in)
	if err != nil {
		t.Fatalf("BuildVoucherPreview(JPY) unexpected error: %v", err)
	}
	if prev.TotalAmountINR != 562500 {
		t.Fatalf("expected JPY single-round TotalAmountINR = 562500, got %d", prev.TotalAmountINR)
	}
	if prev.BOERefNo != "BE-4808561/03.11.26" {
		t.Fatalf("expected BOERefNo with prefix BE-4808561/03.11.26, got %q", prev.BOERefNo)
	}
	if !strings.Contains(prev.Narration, "Seoul Steel Co., Ltd.") {
		t.Fatalf("expected supplier full name fallback in narration, got %q", prev.Narration)
	}
	if !strings.Contains(prev.Narration, "JPY :1000000 Exch Rate:56.25/100") {
		t.Fatalf("expected JPY per-100 rate in narration, got %q", prev.Narration)
	}
	if prev.InvoiceValueMismatchWarning == "" {
		t.Fatalf("expected non-blocking InvoiceValueMismatchWarning")
	}

	// Negative IGST / zero GrandTotal blocked in BOE
	negIGST := baseMapperInput("BOE")
	negIGST.Context.Result.IGSTTotal = -100
	negIGST.Context.Result.CustomsDutyTotal = 216464
	if _, err := BuildVoucherPreview(negIGST); err == nil {
		t.Fatalf("expected error for negative IGSTTotal")
	}

	zeroGrand := baseMapperInput("BOE")
	zeroGrand.Context.Result.BCDTotal = 0
	zeroGrand.Context.Result.SWSTotal = 0
	zeroGrand.Context.Result.IGSTTotal = 0
	zeroGrand.Context.Result.CustomsDutyTotal = 0
	if _, err := BuildVoucherPreview(zeroGrand); err == nil {
		t.Fatalf("expected error for zero CustomsDutyTotal")
	}
}

func TestIsShipmentDeliveryDone(t *testing.T) {
	cases := []struct {
		name                string
		status              string
		factoryDeliveryDate string
		dateOfDelivery      string
		containers          ContainerDeliverySummary
		want                bool
	}{
		// Terminal delivered statuses -> true even with empty dates
		{name: "delivered empty dates", status: "delivered", want: true},
		{name: "finalized empty dates", status: "finalized", want: true},
		{name: "closed empty dates", status: "closed", want: true},
		{name: "completed empty dates", status: "completed", want: true},
		{name: "DELIVERED mixed case", status: "DeLiVeReD", want: true},
		{name: "FINALIZED mixed case", status: " Finalized ", want: true},
		{name: "CLOSED uppercase", status: "CLOSED", want: true},
		{name: "COMPLETED uppercase", status: "COMPLETED", want: true},

		// Warehouse statuses -> our warehouse counts as delivered when no containers remain in transit
		{name: "in-warehouse empty", status: "in-warehouse", want: true},
		{name: "in-warehouse with date", status: "in-warehouse", factoryDeliveryDate: "2026-12-16", want: true},
		{name: "In-Warehouse mixed case with date", status: "IN-WAREHOUSE", dateOfDelivery: "2026-12-16", want: true},
		{name: "in-warehouse partial containers pending", status: "in-warehouse", containers: ContainerDeliverySummary{Total: 2, InWarehouse: 1}, want: false},
		{name: "in-warehouse all containers in warehouse", status: "in-warehouse", containers: ContainerDeliverySummary{Total: 2, InWarehouse: 2}, want: true},

		// Partially-delivered -> true iff all containers are delivered or in warehouse
		{name: "partially-delivered empty", status: "partially-delivered", want: false},
		{name: "partially-delivered with factory date", status: "partially-delivered", factoryDeliveryDate: "2026-12-16", dateOfDelivery: "2026-12-16", want: false},
		{name: "Partially-Delivered mixed case with date", status: "Partially-Delivered", factoryDeliveryDate: "2026-12-16", want: false},
		{name: "partially-delivered all at our premises", status: "partially-delivered", containers: ContainerDeliverySummary{Total: 3, Delivered: 1, InWarehouse: 2}, want: true},
		{name: "partially-delivered one still in transit", status: "partially-delivered", containers: ContainerDeliverySummary{Total: 3, Delivered: 1, InWarehouse: 1}, want: false},

		// Cancelled -> always false even with dates or delivered containers
		{name: "cancelled empty", status: "cancelled", want: false},
		{name: "cancelled with date", status: "cancelled", factoryDeliveryDate: "2026-12-16", dateOfDelivery: "2026-12-16", want: false},
		{name: "Cancelled mixed case with date", status: "Cancelled", factoryDeliveryDate: "2026-12-16", want: false},
		{name: "cancelled with delivered container", status: "cancelled", containers: ContainerDeliverySummary{Total: 1, Delivered: 1}, want: false},

		// Other statuses -> true if all containers are at our premises OR either date is non-empty
		{name: "docs-rcvd empty", status: "docs-rcvd", want: false},
		{name: "docs-rcvd whitespace dates", status: "docs-rcvd", factoryDeliveryDate: "  ", dateOfDelivery: " ", want: false},
		{name: "docs-rcvd no dates all delivered containers", status: "docs-rcvd", containers: ContainerDeliverySummary{Total: 1, Delivered: 1}, want: true},
		{name: "docs-rcvd factory date", status: "docs-rcvd", factoryDeliveryDate: "2026-12-16", want: true},
		{name: "docs-rcvd delivery date", status: "docs-rcvd", dateOfDelivery: "2026-12-16", want: true},
		{name: "in-transit empty", status: "in-transit", want: false},
		{name: "in-transit with date", status: "in-transit", factoryDeliveryDate: "2026-12-16", want: true},
		{name: "customs-clearance empty", status: "customs-clearance", want: false},
		{name: "customs-clearance with date", status: "customs-clearance", dateOfDelivery: "2026-12-16", want: true},
		{name: "ready-dly empty", status: "ready-dly", want: false},
		{name: "ready-dly with date", status: "ready-dly", factoryDeliveryDate: "2026-12-16", want: true},
		{name: "Docs-Rcvd mixed case with date", status: "Docs-Rcvd", factoryDeliveryDate: "2026-12-16", want: true},
		{name: "empty status empty dates", status: "", want: false},
		{name: "empty status with date", status: "", dateOfDelivery: "2026-12-16", want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := IsShipmentDeliveryDone(tc.status, tc.factoryDeliveryDate, tc.dateOfDelivery, tc.containers)
			if got != tc.want {
				t.Fatalf("IsShipmentDeliveryDone(%q, %q, %q, %+v) = %v, want %v",
					tc.status, tc.factoryDeliveryDate, tc.dateOfDelivery, tc.containers, got, tc.want)
			}
		})
	}
}

func TestEvaluateEligibilityWithDelivery(t *testing.T) {
	in := baseMapperInput("INVOICE")
	in.Context.Shipment.Status = "docs-rcvd"
	in.Context.Shipment.FactoryDeliveryDate = ""
	in.Context.Shipment.DateOfDelivery = ""

	// Reconciled but undelivered with requireDelivery=true -> Awaiting Delivery
	if ok, badge := EvaluateEligibilityWithDelivery(in.Context, in.BOE, true, ContainerDeliverySummary{}); ok || badge != "Awaiting Delivery" {
		t.Fatalf("expected (false, %q), got (%v, %q)", "Awaiting Delivery", ok, badge)
	}

	// Same shipment with requireDelivery=false -> Ready
	if ok, badge := EvaluateEligibilityWithDelivery(in.Context, in.BOE, false, ContainerDeliverySummary{}); !ok || badge != "Ready" {
		t.Fatalf("expected (true, %q) when requireDelivery=false, got (%v, %q)", "Ready", ok, badge)
	}

	// Existing BOE checks take precedence over Awaiting Delivery
	disc := in.Context
	disc.Params.Status = "Discrepancy Found"
	if ok, badge := EvaluateEligibilityWithDelivery(disc, in.BOE, true, ContainerDeliverySummary{}); ok || badge != "Discrepancy Found" {
		t.Fatalf("expected (false, %q) when discrepancy exists on undelivered shipment, got (%v, %q)", "Discrepancy Found", ok, badge)
	}

	// Once delivered (by factory date or status) -> Ready
	deliveredByDate := in.Context
	deliveredByDate.Shipment.FactoryDeliveryDate = "2026-12-16"
	if ok, badge := EvaluateEligibilityWithDelivery(deliveredByDate, in.BOE, true, ContainerDeliverySummary{}); !ok || badge != "Ready" {
		t.Fatalf("expected (true, %q) once FactoryDeliveryDate set, got (%v, %q)", "Ready", ok, badge)
	}

	deliveredByStatus := in.Context
	deliveredByStatus.Shipment.Status = "delivered"
	if ok, badge := EvaluateEligibilityWithDelivery(deliveredByStatus, in.BOE, true, ContainerDeliverySummary{}); !ok || badge != "Ready" {
		t.Fatalf("expected (true, %q) once status=delivered, got (%v, %q)", "Ready", ok, badge)
	}

	// Partially-delivered with all containers delivered or in warehouse -> Ready
	partialAllPremises := in.Context
	partialAllPremises.Shipment.Status = "partially-delivered"
	if ok, badge := EvaluateEligibilityWithDelivery(partialAllPremises, in.BOE, true, ContainerDeliverySummary{Total: 2, Delivered: 1, InWarehouse: 1}); !ok || badge != "Ready" {
		t.Fatalf("expected (true, %q) when all containers delivered or in warehouse, got (%v, %q)", "Ready", ok, badge)
	}

	// Partially-delivered with one container still in transit/pending -> Awaiting Delivery
	if ok, badge := EvaluateEligibilityWithDelivery(partialAllPremises, in.BOE, true, ContainerDeliverySummary{Total: 2, Delivered: 1}); ok || badge != "Awaiting Delivery" {
		t.Fatalf("expected (false, %q) when a container is not delivered/in-warehouse, got (%v, %q)", "Awaiting Delivery", ok, badge)
	}
}
