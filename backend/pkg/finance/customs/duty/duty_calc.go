package duty

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/janayuv/import-manager-next/backend/pkg/finance/money"
)

// CalculationMethod represents statutory tariff assessment scheme.
type CalculationMethod string

const (
	MethodStandard CalculationMethod = "Standard"
	MethodCEPA     CalculationMethod = "CEPA"
	MethodRoDTEP   CalculationMethod = "Rodtep"
)

// NormalizeMethod canonicalizes customs duty calculation method names.
func NormalizeMethod(raw string) (CalculationMethod, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "standard":
		return MethodStandard, nil
	case "cepa":
		return MethodCEPA, nil
	case "rodtep":
		return MethodRoDTEP, nil
	default:
		return "", fmt.Errorf("unsupported customs calculation method %q (expected Standard, CEPA, or Rodtep)", raw)
	}
}

// DutyItemInput represents line inputs for duty calculation.
type DutyItemInput struct {
	ItemID             string  `json:"itemId"`
	PartNumber         string  `json:"partNumber"`
	Description        string  `json:"description"`
	HSNCode            string  `json:"hsnCode"`
	Unit               string  `json:"unit"`
	Quantity           float64 `json:"quantity"`
	UnitPrice          float64 `json:"unitPrice"`
	AssessableValue    float64 `json:"assessableValue"`    // INR
	CalculationMethod  string  `json:"calculationMethod"`  // Standard | CEPA | Rodtep
	ActualBCDRate      float64 `json:"actualBcdRate"`      // %
	ActualSWSRate      float64 `json:"actualSwsRate"`      // %
	ActualIGSTRate     float64 `json:"actualIgstRate"`     // %
	BOEBCDRate         float64 `json:"boeBcdRate"`         // %
	BOESWSRate         float64 `json:"boeSwsRate"`         // %
	BOEIGSTRate        float64 `json:"boeIgstRate"`        // %
	OtherCustomsDuties float64 `json:"otherCustomsDuties"` // INR: qualifying additions under Finance Act 2018 Sec 110 / CTA Sec 3(8) (e.g. AIDC, ADD)
}

// DutyRoDTEPEntry is one explicit RoDTEP e-scrip debit against a line item / part number
// (one row of ICEGATE BOE "F. LICENCE DETAILS" with CODE = RD).
type DutyRoDTEPEntry struct {
	ScripID        string  `json:"scripId"`
	ScripNumber    string  `json:"scripNumber"`
	ItemID         string  `json:"itemId"`
	PartNumber     string  `json:"partNumber"`
	DebitAmountINR float64 `json:"debitAmountInr"` // 11.DEBIT DUTY (INR, 2 decimals)
}

// DutyCalcParams represents parameters for customs duty computation.
type DutyCalcParams struct {
	LineItems          []DutyItemInput `json:"lineItems"`
	RoDTEPScripBalance float64         `json:"rodtepScripBalance"` // INR (legacy aggregate balance)
	// RoDTEPEntries, when non-empty, replaces the legacy proportional RoDTEPScripBalance
	// apportionment with exact per-part scrip debits.
	RoDTEPEntries      []DutyRoDTEPEntry `json:"rodtepEntries,omitempty"`
	Interest           float64           `json:"interest"`           // INR
	RoundOffAdjustment float64           `json:"roundOffAdjustment"` // ±50 INR
}

// RoDTEPPartTolerance is the INR rounding tolerance between ICEGATE 2-decimal scrip debits
// and the 1-decimal Gross BCD printed per item.
const RoDTEPPartTolerance = 0.05

// LineDutyResult captures statutory duty breakdown for an item.
type LineDutyResult struct {
	ItemID             string  `json:"itemId"`
	PartNumber         string  `json:"partNumber"`
	Description        string  `json:"description"`
	HSNCode            string  `json:"hsnCode"`
	Unit               string  `json:"unit"`
	Quantity           float64 `json:"quantity"`
	UnitPrice          float64 `json:"unitPrice"`
	AssessableValue    float64 `json:"assessableValue"`
	CalculationMethod  string  `json:"calculationMethod"`
	ActualBCDRate      float64 `json:"actualBcdRate"`
	ActualSWSRate      float64 `json:"actualSwsRate"`
	ActualIGSTRate     float64 `json:"actualIgstRate"`
	BOEBCDRate         float64 `json:"boeBcdRate"`
	BOESWSRate         float64 `json:"boeSwsRate"`
	BOEIGSTRate        float64 `json:"boeIgstRate"`
	OtherCustomsDuties float64 `json:"otherCustomsDuties"` // INR

	GrossBCD          float64 `json:"grossBcd"`          // INR (1 decimal)
	RoDTEPUtilized    float64 `json:"rodtepUtilized"`    // INR (1 decimal)
	BCDCashPayable    float64 `json:"bcdCashPayable"`    // INR (1 decimal)
	SWSBase           float64 `json:"swsBase"`           // INR: Section 110 Finance Act 2018 aggregate base (1 decimal)
	SWSValue          float64 `json:"swsValue"`          // INR: Social Welfare Surcharge (1 decimal)
	IGSTBase          float64 `json:"igstBase"`          // INR: Section 3(8) CTA aggregate base (1 decimal)
	IGSTValue         float64 `json:"igstValue"`         // INR: Integrated Goods and Services Tax (1 decimal)
	TotalLineDuty     float64 `json:"totalLineDuty"`     // Gross BCD + SWS + IGST + OtherCustomsDuties
	TotalLineCashDuty float64 `json:"totalLineCashDuty"` // Cash BCD + SWS + IGST + OtherCustomsDuties
	BCDDiscrepancy    bool    `json:"bcdDiscrepancy"`    // true if boeBcdRate > actualBcdRate
	// RoDTEPDebitDiscrepancy is true when explicit scrip debits on this part exceed its Gross BCD.
	RoDTEPDebitDiscrepancy bool `json:"rodtepDebitDiscrepancy,omitempty"`
}

// DutyCalculationResult aggregates all lines and grand duty totals.
type DutyCalculationResult struct {
	Items                   []LineDutyResult `json:"items"`
	GrossBCDTotal           float64          `json:"grossBcdTotal"`           // whole INR
	RoDTEPScripUtilized     float64          `json:"rodtepScripUtilized"`     // whole INR
	BCDCashTotal            float64          `json:"bcdCashTotal"`            // whole INR
	BCDTotal                float64          `json:"bcdTotal"`                // alias for GrossBCDTotal
	SWSTotal                float64          `json:"swsTotal"`                // whole INR
	IGSTTotal               float64          `json:"igstTotal"`               // whole INR
	OtherCustomsDutiesTotal float64          `json:"otherCustomsDutiesTotal"` // whole INR
	Interest                float64          `json:"interest"`                // whole INR
	RoundOffAdjustment      float64          `json:"roundOffAdjustment"`      // whole INR
	CustomsDutyTotal        float64          `json:"customsDutyTotal"`        // Gross Duty Total
	CashCustomsDutyTotal    float64          `json:"cashCustomsDutyTotal"`    // Cash Payable Total
	HasBlockingBCDOverride  bool             `json:"hasBlockingBcdOverride"`  // true if any line has boeBcdRate > actualBcdRate
	// HasBlockingRoDTEPOverrun is true when explicit RoDTEP entries exceed a part's Gross BCD
	// or reference a part that is not on the BOE.
	HasBlockingRoDTEPOverrun bool     `json:"hasBlockingRodtepOverrun"`
	RoDTEPValidationErrors   []string `json:"rodtepValidationErrors,omitempty"`
	RoDTEPValidationWarnings []string `json:"rodtepValidationWarnings,omitempty"`
}

// NormalizeRoDTEPPartKey canonicalizes a part number for scrip-debit matching.
func NormalizeRoDTEPPartKey(p string) string {
	return strings.ToUpper(strings.TrimSpace(p))
}

func round2(val float64) float64 {
	return money.RoundINR(val)
}

// rodtepPlan resolves explicit scrip entries to per-part debit totals before duties are computed.
type rodtepPlan struct {
	active        bool
	partTotals    map[string]float64 // normalized part -> total debit INR
	partOrder     []string
	unmappedError []string
}

func buildRoDTEPPlan(params DutyCalcParams) (rodtepPlan, error) {
	plan := rodtepPlan{partTotals: map[string]float64{}}
	if len(params.RoDTEPEntries) == 0 {
		return plan, nil
	}
	plan.active = true

	partByItemID := map[string]string{}
	knownParts := map[string]bool{}
	for _, it := range params.LineItems {
		key := NormalizeRoDTEPPartKey(it.PartNumber)
		if key != "" {
			knownParts[key] = true
		}
		if id := strings.TrimSpace(it.ItemID); id != "" && key != "" {
			if _, seen := partByItemID[id]; !seen {
				partByItemID[id] = key
			}
		}
	}

	for i, e := range params.RoDTEPEntries {
		if math.IsNaN(e.DebitAmountINR) || math.IsInf(e.DebitAmountINR, 0) || e.DebitAmountINR < 0 {
			return plan, fmt.Errorf("RoDTEP entry %d: debit amount must be a non-negative number", i+1)
		}
		if e.DebitAmountINR == 0 {
			continue
		}
		key := NormalizeRoDTEPPartKey(e.PartNumber)
		if !knownParts[key] {
			if byID, ok := partByItemID[strings.TrimSpace(e.ItemID)]; ok {
				key = byID
			}
		}
		if !knownParts[key] {
			label := strings.TrimSpace(e.PartNumber)
			if label == "" {
				label = strings.TrimSpace(e.ItemID)
			}
			plan.unmappedError = append(plan.unmappedError, fmt.Sprintf(
				"Scrip %s: part %q is not a line item on this BOE", strings.TrimSpace(e.ScripNumber), label))
			continue
		}
		if _, ok := plan.partTotals[key]; !ok {
			plan.partOrder = append(plan.partOrder, key)
		}
		plan.partTotals[key] = round2(plan.partTotals[key] + e.DebitAmountINR)
	}
	return plan, nil
}

// round1 rounds float to 1 decimal place matching ICEGATE line duty precision via money helpers.
func round1(val float64) float64 {
	return money.RoundCustomsOneDecimalINR(val)
}

// roundWhole rounds float to whole integer matching ICEGATE header total precision via money helpers.
func roundWhole(val float64) float64 {
	return money.RoundWholeRupeeINR(val)
}

// ComputeDuties calculates statutory customs duties strictly under Section 110 of the Finance Act, 2018
// (Social Welfare Surcharge), Section 3(7) & 3(8) of the Customs Tariff Act, 1975 (IGST),
// CBIC Circular No. 03/2022-Customs, and RoDTEP electronic scrip debiting rules.
func ComputeDuties(params DutyCalcParams) (DutyCalculationResult, error) {
	if params.RoDTEPScripBalance < 0 || params.Interest < 0 {
		return DutyCalculationResult{}, errors.New("scrip balance and interest cannot be negative")
	}
	if len(params.LineItems) == 0 {
		return DutyCalculationResult{}, errors.New("at least one line item is required")
	}
	if math.Abs(params.RoundOffAdjustment) > 50 {
		return DutyCalculationResult{}, fmt.Errorf("round-off adjustment cannot exceed ±50 INR (got %.2f)", params.RoundOffAdjustment)
	}

	plan, err := buildRoDTEPPlan(params)
	if err != nil {
		return DutyCalculationResult{}, err
	}

	res := DutyCalculationResult{
		Items: make([]LineDutyResult, 0, len(params.LineItems)),
	}

	type tempLine struct {
		item        DutyItemInput
		method      CalculationMethod
		grossBCD    float64
		otherDuties float64
		swsBase     float64
		swsVal      float64
		igstBase    float64
		igstVal     float64
		discrepancy bool
	}

	temp := make([]tempLine, 0, len(params.LineItems))
	var grossBCDSum, swsSum, igstSum, otherDutiesSum float64
	var rodtepEligibleGrossBCDSum float64

	for _, it := range params.LineItems {
		if it.AssessableValue < 0 || it.OtherCustomsDuties < 0 {
			return DutyCalculationResult{}, errors.New("assessable value and other customs duties must be non-negative")
		}

		method, err := NormalizeMethod(it.CalculationMethod)
		if err != nil {
			return DutyCalculationResult{}, err
		}
		// Explicit scrip debits mark a Standard line as RoDTEP. CEPA keeps precedence: its
		// preferential BCD rate (often 0%) must not be replaced by the tariff rate.
		if plan.active && method == MethodStandard && plan.partTotals[NormalizeRoDTEPPartKey(it.PartNumber)] > 0 {
			method = MethodRoDTEP
		}

		bcdRate := it.BOEBCDRate
		if method == MethodRoDTEP && bcdRate == 0 {
			// In RoDTEP, statutory tariff rate applies; scrip debits liability afterwards
			bcdRate = it.ActualBCDRate
		}

		rBCD := bcdRate / 100.0
		rSWS := it.BOESWSRate / 100.0
		rIGST := it.BOEIGSTRate / 100.0

		// 1. Gross BCD liability: Section 12 Customs Act, 1962
		grossBCD := round1(it.AssessableValue * rBCD)
		otherDuties := round1(it.OtherCustomsDuties)

		// 2. SWS Base: Section 110 of the Finance Act, 2018
		// SWS (10%) is levied on the aggregate of duties, taxes and cesses chargeable under Section 12
		// of the Customs Act, 1962 (and other statutory additions, e.g. AIDC).
		// Exclusions: Under Section 110(3), IGST and Compensation Cess are excluded.
		// CBIC Circular 03/2022-Customs clarifies that where the aggregate duty base is zero, SWS is zero.
		swsBase := round1(grossBCD + otherDuties)
		var swsVal float64
		if swsBase > 0 && rSWS > 0 {
			swsVal = round1(swsBase * rSWS)
		} else {
			swsVal = 0.0 // Circular 03/2022-Customs: Nil aggregate duty base yields zero SWS
		}

		// 3. IGST Base: Section 3(7) & Section 3(8) Customs Tariff Act, 1975
		// The value for IGST is the aggregate of:
		// (a) Assessable Value under Section 14(1) Customs Act, 1962, plus
		// (b) Customs duties (Gross BCD) and any sum chargeable under any other law as an addition to
		//     and in the same manner as a duty of customs (SWS, AIDC, ADD).
		// Exclusions: IGST itself and GST Compensation Cess are excluded from the base.
		igstBase := round1(it.AssessableValue + grossBCD + swsVal + otherDuties)
		var igstVal float64
		if rIGST > 0 {
			igstVal = round1(igstBase * rIGST)
		}

		discrepancy := it.BOEBCDRate > 0 && it.BOEBCDRate > it.ActualBCDRate
		if discrepancy {
			res.HasBlockingBCDOverride = true
		}

		grossBCDSum = round1(grossBCDSum + grossBCD)
		swsSum = round1(swsSum + swsVal)
		igstSum = round1(igstSum + igstVal)
		otherDutiesSum = round1(otherDutiesSum + otherDuties)

		if method == MethodRoDTEP {
			rodtepEligibleGrossBCDSum = round1(rodtepEligibleGrossBCDSum + grossBCD)
		}

		temp = append(temp, tempLine{
			item:        it,
			method:      method,
			grossBCD:    grossBCD,
			otherDuties: otherDuties,
			swsBase:     swsBase,
			swsVal:      swsVal,
			igstBase:    igstBase,
			igstVal:     igstVal,
			discrepancy: discrepancy,
		})
	}

	// RoDTEP scrip debiting against BCD liability
	// Electronic duty credit scrips (RoDTEP/RoSCTL) debit the gross BCD liability.
	// Scrip debits DO NOT reduce the statutory SWS base (Section 110) or IGST base (Section 3(8)).
	lineScrips := make([]float64, len(temp))
	lineOverrun := make([]bool, len(temp))
	partLines := make([]dutyPartLine, len(temp))
	for i, tmp := range temp {
		partLines[i] = dutyPartLine{part: tmp.item.PartNumber, grossBCD: tmp.grossBCD, method: tmp.method}
	}
	var totalRoDTEPUtilized float64
	if plan.active {
		totalRoDTEPUtilized = applyRoDTEPPlan(plan, partLines, lineScrips, lineOverrun, &res)
	} else {
		totalRoDTEPUtilized = legacyApportion(params.RoDTEPScripBalance, grossBCDSum, rodtepEligibleGrossBCDSum, partLines, lineScrips)
	}

	var bcdCashSum float64
	for idx, tmp := range temp {
		lineScrip := lineScrips[idx]
		lineBCDCash := round1(tmp.grossBCD - lineScrip)
		if plan.active {
			lineBCDCash = round2(tmp.grossBCD - lineScrip)
			if lineBCDCash <= RoDTEPPartTolerance {
				lineBCDCash = 0
			}
		}
		bcdCashSum = round2(bcdCashSum + lineBCDCash)
		lineCashDuty := round1(lineBCDCash + tmp.swsVal + tmp.igstVal + tmp.otherDuties)
		if plan.active {
			lineCashDuty = round2(lineBCDCash + tmp.swsVal + tmp.igstVal + tmp.otherDuties)
		}
		lineTotalDuty := round1(tmp.grossBCD + tmp.swsVal + tmp.igstVal + tmp.otherDuties)

		res.Items = append(res.Items, LineDutyResult{
			ItemID:                 tmp.item.ItemID,
			PartNumber:             tmp.item.PartNumber,
			Description:            tmp.item.Description,
			HSNCode:                tmp.item.HSNCode,
			Unit:                   tmp.item.Unit,
			Quantity:               tmp.item.Quantity,
			UnitPrice:              tmp.item.UnitPrice,
			AssessableValue:        tmp.item.AssessableValue,
			CalculationMethod:      string(tmp.method),
			ActualBCDRate:          tmp.item.ActualBCDRate,
			ActualSWSRate:          tmp.item.ActualSWSRate,
			ActualIGSTRate:         tmp.item.ActualIGSTRate,
			BOEBCDRate:             tmp.item.BOEBCDRate,
			BOESWSRate:             tmp.item.BOESWSRate,
			BOEIGSTRate:            tmp.item.BOEIGSTRate,
			OtherCustomsDuties:     tmp.otherDuties,
			GrossBCD:               tmp.grossBCD,
			RoDTEPUtilized:         lineScrip,
			BCDCashPayable:         lineBCDCash,
			SWSBase:                tmp.swsBase,
			SWSValue:               tmp.swsVal,
			IGSTBase:               tmp.igstBase,
			IGSTValue:              tmp.igstVal,
			TotalLineDuty:          lineTotalDuty,
			TotalLineCashDuty:      lineCashDuty,
			BCDDiscrepancy:         tmp.discrepancy,
			RoDTEPDebitDiscrepancy: lineOverrun[idx],
		})
	}

	// Header aggregates
	roundOffPaise := money.RoundNearestRupee(int64(params.RoundOffAdjustment * 100.0))
	roundOff := float64(roundOffPaise) / 100.0

	res.RoundOffAdjustment = roundWhole(roundOff)
	res.GrossBCDTotal = roundWhole(grossBCDSum)
	res.RoDTEPScripUtilized = roundWhole(totalRoDTEPUtilized)
	if plan.active {
		res.BCDCashTotal = math.Max(0, roundWhole(bcdCashSum))
	} else {
		res.BCDCashTotal = roundWhole(grossBCDSum - totalRoDTEPUtilized)
	}
	res.BCDTotal = res.GrossBCDTotal
	res.SWSTotal = roundWhole(swsSum)
	res.IGSTTotal = roundWhole(igstSum)
	res.OtherCustomsDutiesTotal = roundWhole(otherDutiesSum)
	res.Interest = roundWhole(params.Interest)
	res.CustomsDutyTotal = math.Max(0, roundWhole(res.GrossBCDTotal+res.SWSTotal+res.IGSTTotal+res.OtherCustomsDutiesTotal+res.Interest+res.RoundOffAdjustment))
	res.CashCustomsDutyTotal = math.Max(0, roundWhole(res.BCDCashTotal+res.SWSTotal+res.IGSTTotal+res.OtherCustomsDutiesTotal+res.Interest+res.RoundOffAdjustment))

	return res, nil
}

type dutyPartLine struct {
	part     string
	grossBCD float64
	method   CalculationMethod
}

// legacyApportion preserves the original aggregate RoDTEPScripBalance behavior.
func legacyApportion(balance, grossBCDSum, rodtepEligibleGrossBCDSum float64, lines []dutyPartLine, lineScrips []float64) float64 {
	availScrip := balance
	if availScrip == 0 && rodtepEligibleGrossBCDSum > 0 {
		availScrip = rodtepEligibleGrossBCDSum
	}
	totalRoDTEPUtilized := math.Min(availScrip, grossBCDSum)
	for i, ln := range lines {
		var lineScrip float64
		if grossBCDSum > 0 && totalRoDTEPUtilized > 0 {
			if rodtepEligibleGrossBCDSum > 0 && ln.method == MethodRoDTEP {
				lineScrip = round1(math.Min(ln.grossBCD, totalRoDTEPUtilized*(ln.grossBCD/rodtepEligibleGrossBCDSum)))
			} else if rodtepEligibleGrossBCDSum == 0 {
				lineScrip = round1(totalRoDTEPUtilized * (ln.grossBCD / grossBCDSum))
			}
		}
		lineScrips[i] = lineScrip
	}
	return totalRoDTEPUtilized
}

// applyRoDTEPPlan distributes each part's explicit scrip debit across that part's line rows
// (container-split rows share a part number) in proportion to Gross BCD, enforces the
// per-part Gross BCD cap, and records validation errors/warnings on res.
func applyRoDTEPPlan(plan rodtepPlan, lines []dutyPartLine, lineScrips []float64, lineOverrun []bool, res *DutyCalculationResult) float64 {
	res.RoDTEPValidationErrors = append(res.RoDTEPValidationErrors, plan.unmappedError...)
	if len(plan.unmappedError) > 0 {
		res.HasBlockingRoDTEPOverrun = true
	}

	linesByPart := map[string][]int{}
	for i, ln := range lines {
		key := NormalizeRoDTEPPartKey(ln.part)
		linesByPart[key] = append(linesByPart[key], i)
	}

	var total float64
	for _, key := range plan.partOrder {
		debit := plan.partTotals[key]
		idxs := linesByPart[key]
		var partGross float64
		for _, i := range idxs {
			partGross = round2(partGross + lines[i].grossBCD)
		}
		label := key
		if len(idxs) > 0 && strings.TrimSpace(lines[idxs[0]].part) != "" {
			label = strings.TrimSpace(lines[idxs[0]].part)
		}
		if debit > round2(partGross)+RoDTEPPartTolerance {
			res.HasBlockingRoDTEPOverrun = true
			res.RoDTEPValidationErrors = append(res.RoDTEPValidationErrors, fmt.Sprintf(
				"Part %s: RoDTEP debited (₹%.2f) exceeds Gross BCD (₹%.2f)", label, debit, partGross))
			for _, i := range idxs {
				lineOverrun[i] = true
			}
		}

		// Prorate in paise by Gross BCD share; the last row absorbs the rounding remainder.
		debitPaise := int64(math.Round(debit * 100))
		var assigned int64
		for n, i := range idxs {
			var share int64
			switch {
			case n == len(idxs)-1:
				share = debitPaise - assigned
			case partGross > 0:
				share = int64(math.Round(float64(debitPaise) * (lines[i].grossBCD / partGross)))
			default:
				share = 0
			}
			if share < 0 {
				share = 0
			}
			assigned += share
			lineScrips[i] = float64(share) / 100.0
		}
		total = round2(total + debit)
	}

	for i, ln := range lines {
		if ln.method == MethodRoDTEP && lineScrips[i] == 0 && ln.grossBCD > 0 {
			res.RoDTEPValidationWarnings = append(res.RoDTEPValidationWarnings, fmt.Sprintf(
				"Part %s is marked RoDTEP but has no scrip debit; its BCD is payable in cash", strings.TrimSpace(ln.part)))
		}
	}
	return total
}
