package duty

import (
	"math"
	"strings"
	"testing"
)

func rodtepLine(part string, av float64) DutyItemInput {
	return DutyItemInput{
		ItemID:            "ITEM-" + part,
		PartNumber:        part,
		AssessableValue:   av,
		CalculationMethod: "Standard",
		ActualBCDRate:     10,
		ActualSWSRate:     10,
		ActualIGSTRate:    18,
		BOEBCDRate:        10,
		BOESWSRate:        10,
		BOEIGSTRate:       18,
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.011 }

func TestRoDTEPEntries_MultiScripOnePart_SWSAndIGSTStayOnGrossBCD(t *testing.T) {
	// AV 100,000 @10% BCD => Gross BCD 10,000; SWS 1,000; IGST on 111,000 => 19,980
	params := DutyCalcParams{
		LineItems: []DutyItemInput{rodtepLine("P1", 100000)},
		RoDTEPEntries: []DutyRoDTEPEntry{
			{ScripID: "S1", ScripNumber: "2504034151", PartNumber: "P1", DebitAmountINR: 6000.25},
			{ScripID: "S2", ScripNumber: "2504034152", PartNumber: "p1 ", DebitAmountINR: 3999.75},
		},
	}
	res, err := ComputeDuties(params)
	if err != nil {
		t.Fatalf("ComputeDuties: %v", err)
	}
	ln := res.Items[0]
	if ln.CalculationMethod != "Rodtep" {
		t.Fatalf("expected Standard line with debits to become Rodtep, got %s", ln.CalculationMethod)
	}
	if !near(ln.GrossBCD, 10000) || !near(ln.RoDTEPUtilized, 10000) || ln.BCDCashPayable != 0 {
		t.Fatalf("unexpected BCD split: %+v", ln)
	}
	if !near(ln.SWSValue, 1000) || !near(ln.IGSTValue, 19980) {
		t.Fatalf("SWS/IGST must stay on Gross BCD: sws=%v igst=%v", ln.SWSValue, ln.IGSTValue)
	}
	if res.HasBlockingRoDTEPOverrun || len(res.RoDTEPValidationErrors) != 0 {
		t.Fatalf("unexpected blocker: %+v", res.RoDTEPValidationErrors)
	}
	if res.RoDTEPScripUtilized != 10000 || res.BCDCashTotal != 0 || res.CashCustomsDutyTotal != 20980 {
		t.Fatalf("unexpected header totals: util=%v cash=%v cashTotal=%v", res.RoDTEPScripUtilized, res.BCDCashTotal, res.CashCustomsDutyTotal)
	}
}

func TestRoDTEPEntries_OneScripAcrossParts_PartialCover(t *testing.T) {
	params := DutyCalcParams{
		LineItems: []DutyItemInput{rodtepLine("P1", 100000), rodtepLine("P2", 50000), rodtepLine("P3", 20000)},
		RoDTEPEntries: []DutyRoDTEPEntry{
			{ScripID: "S1", ScripNumber: "SC1", PartNumber: "P1", DebitAmountINR: 10000},
			{ScripID: "S1", ScripNumber: "SC1", PartNumber: "P2", DebitAmountINR: 1234.56},
		},
	}
	res, err := ComputeDuties(params)
	if err != nil {
		t.Fatalf("ComputeDuties: %v", err)
	}
	if !near(res.Items[1].RoDTEPUtilized, 1234.56) || !near(res.Items[1].BCDCashPayable, 5000-1234.56) {
		t.Fatalf("P2 split wrong: %+v", res.Items[1])
	}
	if res.Items[2].CalculationMethod != "Standard" || res.Items[2].RoDTEPUtilized != 0 {
		t.Fatalf("P3 without debit must stay Standard/cash: %+v", res.Items[2])
	}
	if res.RoDTEPScripUtilized != 11235 { // 11,234.56 -> whole rupee
		t.Fatalf("utilized = %v", res.RoDTEPScripUtilized)
	}
	// Cash BCD = 0 + 3765.44 + 2000 = 5765.44 -> 5765
	if res.BCDCashTotal != 5765 {
		t.Fatalf("bcd cash total = %v", res.BCDCashTotal)
	}
}

func TestRoDTEPEntries_PerPartOverrunBlocks(t *testing.T) {
	params := DutyCalcParams{
		LineItems: []DutyItemInput{rodtepLine("P1", 100000)},
		RoDTEPEntries: []DutyRoDTEPEntry{
			{ScripID: "S1", PartNumber: "P1", DebitAmountINR: 10000.06},
		},
	}
	res, err := ComputeDuties(params)
	if err != nil {
		t.Fatalf("ComputeDuties: %v", err)
	}
	if !res.HasBlockingRoDTEPOverrun || !res.Items[0].RoDTEPDebitDiscrepancy {
		t.Fatalf("expected overrun blocker")
	}
	if len(res.RoDTEPValidationErrors) != 1 || !strings.Contains(res.RoDTEPValidationErrors[0], "Part P1") {
		t.Fatalf("unexpected errors: %v", res.RoDTEPValidationErrors)
	}
	if res.Items[0].BCDCashPayable != 0 {
		t.Fatalf("cash BCD must clamp at zero")
	}

	// Within ±0.05 tolerance (2-decimal ICEGATE debit vs 1-decimal Gross BCD) is allowed.
	params.RoDTEPEntries[0].DebitAmountINR = 10000.04
	res, _ = ComputeDuties(params)
	if res.HasBlockingRoDTEPOverrun {
		t.Fatalf("tolerance should allow 0.04 over")
	}
	params.RoDTEPEntries[0].DebitAmountINR = 9999.97
	res, _ = ComputeDuties(params)
	if res.Items[0].BCDCashPayable != 0 || res.BCDCashTotal != 0 {
		t.Fatalf("sub-tolerance residual should not create cash BCD: %+v", res.Items[0])
	}
}

func TestRoDTEPEntries_UnmappedPartAndNegative(t *testing.T) {
	params := DutyCalcParams{
		LineItems:     []DutyItemInput{rodtepLine("P1", 100000)},
		RoDTEPEntries: []DutyRoDTEPEntry{{ScripNumber: "SC9", PartNumber: "NOPE", DebitAmountINR: 10}},
	}
	res, err := ComputeDuties(params)
	if err != nil {
		t.Fatalf("ComputeDuties: %v", err)
	}
	if !res.HasBlockingRoDTEPOverrun || len(res.RoDTEPValidationErrors) != 1 {
		t.Fatalf("unmapped part must block: %+v", res.RoDTEPValidationErrors)
	}

	params.RoDTEPEntries[0] = DutyRoDTEPEntry{PartNumber: "P1", DebitAmountINR: -1}
	if _, err := ComputeDuties(params); err == nil {
		t.Fatalf("negative debit must error")
	}

	// itemId fallback when part number is blank
	params.RoDTEPEntries[0] = DutyRoDTEPEntry{ItemID: "ITEM-P1", DebitAmountINR: 50}
	res, _ = ComputeDuties(params)
	if res.HasBlockingRoDTEPOverrun || !near(res.Items[0].RoDTEPUtilized, 50) {
		t.Fatalf("itemId fallback failed: %+v %v", res.Items[0], res.RoDTEPValidationErrors)
	}
}

func TestRoDTEPEntries_ContainerSplitRowsProrateByGrossBCD(t *testing.T) {
	a := rodtepLine("P1", 60000) // BCD 6000
	b := rodtepLine("P1", 40000) // BCD 4000
	params := DutyCalcParams{
		LineItems:     []DutyItemInput{a, b},
		RoDTEPEntries: []DutyRoDTEPEntry{{ScripID: "S1", PartNumber: "P1", DebitAmountINR: 5000.01}},
	}
	res, err := ComputeDuties(params)
	if err != nil {
		t.Fatalf("ComputeDuties: %v", err)
	}
	if !near(res.Items[0].RoDTEPUtilized, 3000.01) || !near(res.Items[1].RoDTEPUtilized, 2000) {
		t.Fatalf("proration wrong: %v / %v", res.Items[0].RoDTEPUtilized, res.Items[1].RoDTEPUtilized)
	}
	sum := res.Items[0].RoDTEPUtilized + res.Items[1].RoDTEPUtilized
	if math.Round(sum*100) != 500001 {
		t.Fatalf("paise must be conserved, got %v", sum)
	}
}

func TestRoDTEPEntries_CEPAKeepsPrecedenceAndWarnsOnUndebitedRodtep(t *testing.T) {
	cepa := rodtepLine("C1", 100000)
	cepa.CalculationMethod = "CEPA"
	cepa.BOEBCDRate = 0
	rod := rodtepLine("R1", 100000)
	rod.CalculationMethod = "Rodtep"
	params := DutyCalcParams{
		LineItems:     []DutyItemInput{cepa, rod},
		RoDTEPEntries: []DutyRoDTEPEntry{{ScripID: "S1", PartNumber: "C1", DebitAmountINR: 100}},
	}
	res, err := ComputeDuties(params)
	if err != nil {
		t.Fatalf("ComputeDuties: %v", err)
	}
	if res.Items[0].CalculationMethod != "CEPA" || res.Items[0].GrossBCD != 0 {
		t.Fatalf("CEPA 0%% line must not switch to tariff rate: %+v", res.Items[0])
	}
	if !res.HasBlockingRoDTEPOverrun {
		t.Fatalf("debit on a zero-BCD CEPA part must block")
	}
	if len(res.RoDTEPValidationWarnings) != 1 || !strings.Contains(res.RoDTEPValidationWarnings[0], "R1") {
		t.Fatalf("expected undebited Rodtep warning, got %v", res.RoDTEPValidationWarnings)
	}
}

func TestRoDTEPEntries_ZeroAmountRowsFallBackToNothing(t *testing.T) {
	// Entries present but all zero: explicit mode, no debit, no legacy auto-apportion.
	line := rodtepLine("P1", 100000)
	params := DutyCalcParams{
		LineItems:          []DutyItemInput{line},
		RoDTEPScripBalance: 5000,
		RoDTEPEntries:      []DutyRoDTEPEntry{{ScripID: "S1", PartNumber: "P1", DebitAmountINR: 0}},
	}
	res, err := ComputeDuties(params)
	if err != nil {
		t.Fatalf("ComputeDuties: %v", err)
	}
	if res.RoDTEPScripUtilized != 0 || res.Items[0].RoDTEPUtilized != 0 {
		t.Fatalf("legacy balance must be ignored when entries exist: %+v", res.Items[0])
	}
}
