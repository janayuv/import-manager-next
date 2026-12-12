package boe_entry

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/janayuv/import-manager-next/backend/models"
)

var (
	rePortCode         = regexp.MustCompile(`\b(IN[A-Z]{3}[0-9])\b`)
	reBENumDate        = regexp.MustCompile(`\b(\d{6,8})\s+(\d{2}[/-]\d{2}[/-]\d{4})\b`)
	reExchangeRate     = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*([A-Z]{3})\s*=\s*(\d+(?:\.\d+)?)\s*INR`)
	reChallanRow       = regexp.MustCompile(`\b1\s+(\d{8,12})\s+(\d{2}[/-]\d{2}[/-]\d{4})\s+([0-9][0-9,]*(?:\.\d+)?)\b`)
	reChallanAlt       = regexp.MustCompile(`(?i)CHALLAN\s*(?:NO\.?)?[:\s]*(\d{8,12}).*?(\d{2}[/-]\d{2}[/-]\d{4}).*?([0-9][0-9,]*(?:\.\d+)?)`)
	reOOCDateLine      = regexp.MustCompile(`(?i)\bOOC\b[^0-9\n]{0,20}(\d{2}[-/]\d{2}[-/]\d{4})`)
	reOOCNoDate        = regexp.MustCompile(`(?i)OOC\s*(?:NO\.?|DATE)[:\s]*\d{6,14}\s+(\d{2}[-/]\d{2}[-/]\d{4})`)
	reStatusMode       = regexp.MustCompile(`(?i)\b(?:OOC\s+COPY|FIRST\s+COPY|FINAL\s+COPY)\s+(Air|Sea|Land)\b`)
	reInvSummaryRow    = regexp.MustCompile(`^\s*(\d{1,3})\s+([A-Z0-9][A-Z0-9/_-]{2,})\s+([0-9]+(?:\.[0-9]+)?)\s+([A-Z]{3})\s*$`)
	rePartIIBanner     = regexp.MustCompile(`(?i)PART\s*-\s*II\s*-\s*INVOICE\s*&\s*VALUATION\s*DETAILS(?:\s*\(\s*Invoice\s*(\d+))?`)
	rePartIIInvHeader  = regexp.MustCompile(`^\s*(\d{1,3})\s+([A-Z0-9][A-Z0-9/_-]{2,})\b`)
	reDateToken        = regexp.MustCompile(`\b(\d{2}[-/](?:[A-Z]{3}|\d{2})[-/]\d{2,4}|\d{4}-\d{2}-\d{2})\b`)
	reValFreightIns    = regexp.MustCompile(`\b([0-9][0-9,]*(?:\.[0-9]+)?)\s+([0-9][0-9,]*(?:\.[0-9]+)?)\s+(\.?[0-9]+(?:\.[0-9]+)?)\s*%`)
	reMiscAssessRow    = regexp.MustCompile(`\b([0-9][0-9,]*(?:\.[0-9]+)?)\s+([0-9][0-9,]*(?:\.[0-9]+)?)\s*$`)
	reIncoterm         = regexp.MustCompile(`\b(EXW|FCA|FAS|FOB|CFR|CIF|CPT|CIP|DAP|DPU|DDP)\b`)
	reCurrencyCode     = regexp.MustCompile(`\b(USD|EUR|GBP|JPY|KRW|CNY|AED|SGD|CHF|AUD|CAD|HKD|THB|MYR|TWD|BHD|KWD)\b`)
	rePartIIIItemStart = regexp.MustCompile(`^\s*(\d{1,3})\s+(\d{1,3})\s+(\d{8})\s+([A-Z0-9]+)\s+(.+?)(?:\s+[YN](?:\s+[YN]){2,}.*)?$`)
	rePartIIIUpiRow    = regexp.MustCompile(`^\s*([0-9]+(?:\.[0-9]+)?)\s+([A-Z]{2})\s+([0-9]+(?:\.[0-9]+)?)\s+([A-Z]{2,5})\b`)
	rePartIIIAssessRow = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s+([0-9]+(?:\.[0-9]+)?)\s*$`)
	reNotnNumber       = regexp.MustCompile(`\b(\d{3}/\d{4})\b`)
	rePartIIItemRow    = regexp.MustCompile(`^\s*(\d{1,3})\s+(\d{8})\s+(.+?)\s+([0-9]+(?:\.[0-9]+)?)\s+([0-9]+(?:\.[0-9]+)?)\s+([A-Z]{2,5})\s+([0-9]+(?:\.[0-9]+)?)\s*$`)
	rePartIVCOO        = regexp.MustCompile(`^\s*(\d{1,3})\s+(\d{1,3})\s+ORC\s+COO\s+([A-Z]{2})\s+([^\s]+)`)
	rePartIVSuppCOODt  = regexp.MustCompile(`\b86100\b.*?\b([0-9]{2}-[A-Z]{3}-[0-9]{2,4}|\d{2}[/-]\d{2}[/-]\d{4})\b`)
	reTrailingPartCode = regexp.MustCompile(`(?:^|[-_\s(/])([A-Z0-9]{5,18})\)?\s*$`)
	reAnyPartCode      = regexp.MustCompile(`\b([A-Z0-9][A-Z0-9_-]{4,18})\b`)
	reHasDigit         = regexp.MustCompile(`[0-9]`)
	// F. LICENCE DETAILS row: 1.INVSNO 2.ITMSNO 3.LIC SLNO 4.LIC NO 5.LIC DATE 6.CODE 7.PORT
	// 8.DEBIT VALUE [9.QTY] [10.UQC] 11.DEBIT DUTY (QTY/UQC are often blank for RoDTEP scrips).
	reLicenceRow    = regexp.MustCompile(`^\s*(\d{1,3})\s+(\d{1,3})\s+(\d{1,3})\s+([A-Z0-9][A-Z0-9/-]{5,23})\s+(\d{1,2}[-/](?:[A-Z]{3}|\d{1,2})[-/]\d{2,4}|\d{4}-\d{2}-\d{2})\s+([A-Z]{2,6})\s+(IN[A-Z0-9]{4})\s+([0-9][0-9,]*(?:\.\d+)?)(?:\s+([0-9][0-9,]*(?:\.\d+)?))?(?:\s+([A-Z]{2,5}))?\s+([0-9][0-9,]*(?:\.\d+)?)\s*$`)
	reSectionLetter = regexp.MustCompile(`^[A-Z]\.\s+[A-Z]`)
	rePartBanner    = regexp.MustCompile(`(?i)^PART\s*-\s*([IVX]+)\b`)
)

var monthMap = map[string]string{
	"JAN": "01", "FEB": "02", "MAR": "03", "APR": "04",
	"MAY": "05", "JUN": "06", "JUL": "07", "AUG": "08",
	"SEP": "09", "OCT": "10", "NOV": "11", "DEC": "12",
}

var ceptNotificationCountries = map[string]string{
	"KR": "India-Korea CEPA (Comprehensive Economic Partnership Agreement)",
	"JP": "India-Japan CEPA (Comprehensive Economic Partnership Agreement)",
	"AE": "India-UAE CEPA (Comprehensive Economic Partnership Agreement)",
	"AU": "India-Australia ECTA (Economic Cooperation and Trade Agreement)",
	"SG": "India-Singapore CECA (Comprehensive Economic Cooperation Agreement)",
}

var ftaNotificationPrefixes = map[string]bool{
	"152/2009": true, // India-Korea CEPA
	"069/2011": true, // India-Japan CEPA
	"046/2011": true, // India-ASEAN AIFTA
	"022/2022": true, // India-UAE CEPA
	"112/2022": true, // India-Australia ECTA
	"151/2009": true, // India-Korea
	"010/2008": true, // India-Singapore CECA
}

// ParseICEGATEBOEText deterministically extracts header, challan, multi-invoice valuation,
// and Part III item-level duty overrides from an Indian Customs ICEGATE Bill of Entry PDF text.
func ParseICEGATEBOEText(rawText string) models.ParsedBOEDocument {
	doc := models.ParsedBOEDocument{
		ExchangeRates: make(map[string]float64),
		Invoices:      make([]models.ParsedBOEInvoiceSection, 0),
		Source:        "icegate_deterministic",
	}

	normalized := strings.ReplaceAll(rawText, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	// 1. Header metadata (Port, BE No, BE Date, Status, OOC Date)
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		if doc.Location == "" {
			if m := rePortCode.FindStringSubmatch(trim); len(m) == 2 {
				doc.Location = m[1]
			}
		}
		if doc.BeNumber == "" {
			if m := reBENumDate.FindStringSubmatch(trim); len(m) == 3 {
				if normDt := normalizeBOEDate(m[2]); normDt != "" {
					doc.BeNumber = m[1]
					doc.BeDate = normDt
				}
			}
		}
		if doc.BeStatus == "" {
			upper := strings.ToUpper(trim)
			switch {
			case strings.Contains(upper, "OOC COPY") || strings.Contains(upper, "OUT OF CHARGE"):
				doc.BeStatus = "OOC COPY"
			case strings.Contains(upper, "FINAL COPY"):
				doc.BeStatus = "FINAL COPY"
			case strings.Contains(upper, "FIRST COPY"):
				doc.BeStatus = "FIRST COPY"
			}
		}
		if doc.ShipmentMode == "" {
			if mm := reStatusMode.FindStringSubmatch(trim); len(mm) == 2 {
				doc.ShipmentMode = strings.Title(strings.ToLower(mm[1]))
			}
		}
		if doc.OocDate == "" {
			if m := reOOCNoDate.FindStringSubmatch(trim); len(m) == 2 {
				doc.OocDate = normalizeBOEDate(m[1])
			} else if m := reOOCDateLine.FindStringSubmatch(trim); len(m) == 2 && !strings.Contains(strings.ToUpper(trim), "OOC COPY") {
				doc.OocDate = normalizeBOEDate(m[1])
			}
		}
	}

	// 2. Exchange rates (e.g., "100 KRW=7.25INR", "1 USD=95.9INR")
	for _, m := range reExchangeRate.FindAllStringSubmatch(normalized, -1) {
		unitVal := parseCleanFloat(m[1])
		curr := strings.ToUpper(strings.TrimSpace(m[2]))
		inrVal := parseCleanFloat(m[3])
		if unitVal > 0 && inrVal > 0 && curr != "" && curr != "INR" {
			rate := math.Round((inrVal/unitVal)*1_000_000) / 1_000_000
			doc.ExchangeRates[curr] = rate
		}
	}

	// 3. Part I Duty Summary & Payment Challan
	parsePartISummaryAndPayment(lines, &doc)

	// 4. Invoice summary map (Part I Section I / Part IV Section O)
	invMap := make(map[int]*models.ParsedBOEInvoiceSection)
	ensureInv := func(sr int) *models.ParsedBOEInvoiceSection {
		if sr <= 0 {
			sr = 1
		}
		if existing, ok := invMap[sr]; ok {
			return existing
		}
		sec := &models.ParsedBOEInvoiceSection{
			InvoiceSrNo: sr,
			Items:       make([]models.ParsedBOEItem, 0),
		}
		invMap[sr] = sec
		return sec
	}

	for _, line := range lines {
		if m := reInvSummaryRow.FindStringSubmatch(line); len(m) == 5 {
			sr, _ := strconv.Atoi(m[1])
			invNo := strings.TrimSpace(m[2])
			val := parseCleanFloat(m[3])
			curr := strings.ToUpper(strings.TrimSpace(m[4]))
			if sr > 0 && invNo != "" && val > 0 && reCurrencyCode.MatchString(curr) {
				sec := ensureInv(sr)
				if sec.InvoiceNumber == "" {
					sec.InvoiceNumber = invNo
				}
				if sec.InvoiceValue == 0 {
					sec.InvoiceValue = val
				}
				if sec.Currency == "" {
					sec.Currency = curr
				}
			}
		}
	}

	// 5. Part II per-invoice sections (Invoice Date, Incoterm, Currency, Freight, Misc, Insurance, Assessable Value)
	parsePartIISections(lines, invMap, ensureInv, doc.ExchangeRates)

	// 6. Part III item duty blocks
	parsePartIIIItems(lines, invMap, ensureInv)

	// 7. Part IV COO details & trade agreement
	parsePartIVCOO(lines, invMap)

	// 8. F. LICENCE DETAILS (RoDTEP / duty-credit scrip debits per invoice item)
	parseLicenceDetails(lines, &doc, invMap)

	// Assign exchange rates onto each invoice section and finalize ordered slice
	srNos := make([]int, 0, len(invMap))
	for sr := range invMap {
		srNos = append(srNos, sr)
	}
	sort.Ints(srNos)
	for _, sr := range srNos {
		sec := invMap[sr]
		if sec.ExchangeRate == 0 && sec.Currency != "" {
			if r, ok := doc.ExchangeRates[strings.ToUpper(sec.Currency)]; ok {
				sec.ExchangeRate = r
			}
		}
		if sec.AssessableValueINR == 0 && len(sec.Items) > 0 {
			var sum float64
			for _, it := range sec.Items {
				sum += it.AssessableValueINR
			}
			sec.AssessableValueINR = math.Round(sum*100) / 100
		}
		doc.Invoices = append(doc.Invoices, *sec)
	}

	if doc.TotalDuty == 0 && doc.DutyPaid > 0 {
		doc.TotalDuty = doc.DutyPaid
	}
	if doc.TotalAmountINR == 0 && doc.TotalDuty > 0 {
		doc.TotalAmountINR = doc.TotalDuty + doc.InterestINR + doc.PenaltyINR + doc.FineINR
	}
	// On ICEGATE OOC copies, F. PAYMENT DETAILS prints base duty (14.TOTAL DUTY) while
	// 19.TOT. AMOUNT equals 14.TOTAL DUTY + 15.INT + 16.PNLTY + 17.FINE.
	// Reconcile DutyPaid to 19.TOT. AMOUNT whenever a payment was made and TotalAmountINR is higher.
	if doc.DutyPaid > 0 && doc.TotalAmountINR > doc.DutyPaid {
		doc.DutyPaid = doc.TotalAmountINR
	}
	if doc.BeNumber == "" {
		doc.Warnings = append(doc.Warnings, "Could not detect BE Number from PDF text.")
	}
	if len(doc.Invoices) == 0 {
		doc.Warnings = append(doc.Warnings, "Could not detect invoice valuation blocks from PDF text.")
	}

	return doc
}

func parsePartISummaryAndPayment(lines []string, doc *models.ParsedBOEDocument) {
	inPartI := false
	for i, raw := range lines {
		upper := strings.ToUpper(strings.TrimSpace(raw))
		if strings.Contains(upper, "PART - I") {
			inPartI = true
		} else if strings.Contains(upper, "PART - II") {
			inPartI = false
		}

		// Challan / Payment row
		if m := reChallanRow.FindStringSubmatch(raw); len(m) == 4 {
			if dt := normalizeBOEDate(m[2]); dt != "" {
				doc.ChallanNumber = m[1]
				doc.PaymentDate = dt
				doc.DutyPaid = parseCleanFloat(m[3])
			}
		} else if doc.ChallanNumber == "" && strings.Contains(upper, "CHALLAN") {
			if m := reChallanAlt.FindStringSubmatch(raw); len(m) == 4 {
				doc.ChallanNumber = m[1]
				doc.PaymentDate = normalizeBOEDate(m[2])
				doc.DutyPaid = parseCleanFloat(m[3])
			}
		}

		if !inPartI && i > 80 {
			continue
		}

		// Row 1 of C. DUTY SUMMARY: 1.BCD ... 18.TOT.ASS VAL
		if strings.Contains(upper, "1.BCD") && strings.Contains(upper, "TOT.ASS") {
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				nums := extractNumbers(lines[j])
				if len(nums) >= 6 {
					doc.TotalAssessableValue = nums[len(nums)-1]
					break
				}
			}
		}
		// Row 2 of C. DUTY SUMMARY: 9.SG ... 14.TOTAL DUTY 15.INT 16.PNLTY 17.FINE 19.TOT. AMOUNT
		if strings.Contains(upper, "14.TOTAL DUTY") && strings.Contains(upper, "15.INT") {
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				nums := extractNumbers(lines[j])
				if len(nums) >= 5 {
					// [14.TOTAL DUTY, 15.INT, 16.PNLTY, 17.FINE, 19.TOT. AMOUNT]
					doc.TotalDuty = nums[0]
					doc.InterestINR = nums[1]
					doc.PenaltyINR = nums[2]
					doc.FineINR = nums[3]
					doc.TotalAmountINR = nums[len(nums)-1]
					break
				}
			}
		}
	}
}

func parsePartIISections(
	lines []string,
	invMap map[int]*models.ParsedBOEInvoiceSection,
	ensureInv func(int) *models.ParsedBOEInvoiceSection,
	rates map[string]float64,
) {
	var currentSr int
	fallbackSr := 0
	for i, raw := range lines {
		trim := strings.TrimSpace(raw)
		if trim == "" {
			continue
		}
		upper := strings.ToUpper(trim)

		if strings.Contains(upper, "PART - III") || strings.Contains(upper, "PART - IV") {
			currentSr = 0
			continue
		}

		if m := rePartIIBanner.FindStringSubmatch(trim); m != nil {
			if m[1] != "" {
				currentSr, _ = strconv.Atoi(m[1])
			} else {
				fallbackSr++
				currentSr = fallbackSr
			}
			_ = ensureInv(currentSr)
			continue
		}

		if currentSr == 0 {
			continue
		}
		sec := ensureInv(currentSr)

		// Section A: Invoice No & Date
		if strings.Contains(upper, "1.S.NO") && strings.Contains(upper, "2.INVOICE NO") {
			for j := i + 1; j < len(lines) && j <= i+4; j++ {
				candidate := strings.TrimSpace(lines[j])
				if candidate == "" {
					continue
				}
				if mh := rePartIIInvHeader.FindStringSubmatch(candidate); len(mh) == 3 {
					if sr, err := strconv.Atoi(mh[1]); err == nil && sr == currentSr {
						if sec.InvoiceNumber == "" {
							sec.InvoiceNumber = mh[2]
						}
					}
				}
				if md := reDateToken.FindStringSubmatch(candidate); len(md) == 2 && sec.InvoiceDate == "" {
					if norm := normalizeBOEDate(md[1]); norm != "" {
						sec.InvoiceDate = norm
					}
				}
			}
		}
		if sec.InvoiceDate == "" && sec.InvoiceNumber != "" && strings.Contains(trim, sec.InvoiceNumber) {
			if md := reDateToken.FindStringSubmatch(trim); len(md) == 2 {
				sec.InvoiceDate = normalizeBOEDate(md[1])
			}
		}

		// Valuation row: 1.INV VALUE 2.FREIGHT 3.INSURANCE -> "50518800 314197 .015%"
		if m := reValFreightIns.FindStringSubmatch(trim); len(m) == 4 {
			if sec.InvoiceValue == 0 {
				sec.InvoiceValue = parseCleanFloat(m[1])
			}
			sec.FreightCostINR = parseCleanFloat(m[2])
			sec.InsuranceRate = parseCleanFloat(m[3])
		}

		// Currency & Incoterm
		if strings.Contains(upper, "14.CUR") || strings.Contains(upper, "15.TERM") || strings.Contains(upper, "RULE 4") {
			if mc := reCurrencyCode.FindStringSubmatch(upper); len(mc) == 2 && sec.Currency == "" {
				sec.Currency = mc[1]
			}
			if mt := reIncoterm.FindStringSubmatch(upper); len(mt) == 2 && sec.Incoterm == "" {
				sec.Incoterm = mt[1]
			}
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				uNext := strings.ToUpper(lines[j])
				if mc := reCurrencyCode.FindStringSubmatch(uNext); len(mc) == 2 && sec.Currency == "" {
					sec.Currency = mc[1]
				}
				if mt := reIncoterm.FindStringSubmatch(uNext); len(mt) == 2 && sec.Incoterm == "" {
					sec.Incoterm = mt[1]
				}
			}
		}
		if sec.Incoterm == "" {
			if mt := reIncoterm.FindStringSubmatch(upper); len(mt) == 2 {
				sec.Incoterm = mt[1]
			}
		}

		// 13.MISC CHARGE 14.ASS. VALUE
		if strings.Contains(upper, "13.MISC CHARGE") && strings.Contains(upper, "14.ASS") {
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				if mm := reMiscAssessRow.FindStringSubmatch(strings.TrimSpace(lines[j])); len(mm) == 3 {
					sec.MiscChargesINR = parseCleanFloat(mm[1])
					sec.AssessableValueINR = parseCleanFloat(mm[2])
					break
				}
			}
		}

		// Part II item line (stores fallback metadata if Part III lacks unit price)
		if mi := rePartIIItemRow.FindStringSubmatch(trim); len(mi) == 8 {
			itemSr, _ := strconv.Atoi(mi[1])
			desc := strings.TrimSpace(mi[3])
			unitPrice := parseCleanFloat(mi[4])
			qty := parseCleanFloat(mi[5])
			unit := strings.TrimSpace(mi[6])
			upsertPartItem(sec, itemSr, mi[2], desc, unitPrice, qty, unit)
		}
	}

	// Ensure exchange rate from header map
	for _, sec := range invMap {
		if sec.ExchangeRate == 0 && sec.Currency != "" {
			if r, ok := rates[strings.ToUpper(sec.Currency)]; ok {
				sec.ExchangeRate = r
			}
		}
	}
}

func upsertPartItem(sec *models.ParsedBOEInvoiceSection, itemSr int, cth, desc string, unitPrice, qty float64, unit string) *models.ParsedBOEItem {
	for idx := range sec.Items {
		if sec.Items[idx].ItemSrNo == itemSr {
			if sec.Items[idx].CTH == "" {
				sec.Items[idx].CTH = cth
			}
			if sec.Items[idx].Description == "" {
				sec.Items[idx].Description = desc
				sec.Items[idx].PartNumber = extractPartNumberFromDesc(desc, sec.Items[idx].CTH)
			}
			if sec.Items[idx].UnitPrice == 0 && unitPrice > 0 {
				sec.Items[idx].UnitPrice = unitPrice
			}
			if sec.Items[idx].Quantity == 0 && qty > 0 {
				sec.Items[idx].Quantity = qty
			}
			if sec.Items[idx].Unit == "" {
				sec.Items[idx].Unit = unit
			}
			return &sec.Items[idx]
		}
	}
	sec.Items = append(sec.Items, models.ParsedBOEItem{
		InvoiceSrNo:       sec.InvoiceSrNo,
		ItemSrNo:          itemSr,
		CTH:               cth,
		Description:       desc,
		PartNumber:        extractPartNumberFromDesc(desc, cth),
		UnitPrice:         unitPrice,
		Quantity:          qty,
		Unit:              unit,
		CalculationMethod: "Standard",
	})
	return &sec.Items[len(sec.Items)-1]
}

func parsePartIIIItems(
	lines []string,
	invMap map[int]*models.ParsedBOEInvoiceSection,
	ensureInv func(int) *models.ParsedBOEInvoiceSection,
) {
	inPartIII := false
	var curItem *models.ParsedBOEItem
	dutySection := ""
	inDescContinuation := false
	gotRatesB := false
	gotAmountsB := false

	for i, raw := range lines {
		trim := strings.TrimSpace(raw)
		if trim == "" {
			continue
		}
		upper := strings.ToUpper(trim)

		if strings.Contains(upper, "PART - III") {
			inPartIII = true
			continue
		}
		if strings.Contains(upper, "PART - IV") {
			inPartIII = false
			curItem = nil
			dutySection = ""
			inDescContinuation = false
			continue
		}
		if !inPartIII {
			continue
		}

		// Start of an item block: "1 1 87089900 NOEXCISE ACOUSTIC ASSY- AIR ( BA K1.0)INDIA-53130471 N N N N"
		if m := rePartIIIItemStart.FindStringSubmatch(trim); len(m) == 6 {
			invSr, _ := strconv.Atoi(m[1])
			itemSr, _ := strconv.Atoi(m[2])
			cth := m[3]
			desc := strings.TrimSpace(m[5])
			sec := ensureInv(invSr)
			curItem = upsertPartItem(sec, itemSr, cth, desc, 0, 0, "")
			dutySection = ""
			inDescContinuation = true
			gotRatesB = false
			gotAmountsB = false
			continue
		}

		if curItem == nil {
			continue
		}

		// Row with UPI / COO / C.QTY / C.UQC ends description continuation
		if mu := rePartIIIUpiRow.FindStringSubmatch(trim); len(mu) == 5 {
			inDescContinuation = false
			if curItem.UnitPrice == 0 {
				curItem.UnitPrice = parseCleanFloat(mu[1])
			}
			if curItem.Quantity == 0 {
				curItem.Quantity = parseCleanFloat(mu[3])
			}
			if curItem.Unit == "" {
				curItem.Unit = mu[4]
			}
			continue
		}

		if strings.Contains(upper, "11.UPI") || strings.Contains(upper, "23.PRODN") ||
			strings.Contains(upper, "1.INVSNO") || strings.Contains(upper, "1. BCD") ||
			strings.Contains(upper, "1.BCD") || strings.Contains(upper, "B. ITEM DUTY") {
			inDescContinuation = false
		}

		if inDescContinuation && !isBOEPageChrome(upper) {
			if curItem.Description == "" {
				curItem.Description = trim
			} else if !strings.Contains(strings.ToUpper(curItem.Description), upper) {
				curItem.Description = strings.TrimSpace(curItem.Description + " " + trim)
			}
			curItem.PartNumber = extractPartNumberFromDesc(curItem.Description, curItem.CTH)
			continue
		}

		// Assessable Value + Total Duty row (follows 29.ASSESS VALUE / 30. TOTAL DUTY)
		if strings.Contains(upper, "29.ASSESS VALUE") || strings.Contains(upper, "30. TOTAL DUTY") || strings.Contains(upper, "30.TOTAL DUTY") {
			for j := i + 1; j < len(lines) && j <= i+3; j++ {
				if ma := rePartIIIAssessRow.FindStringSubmatch(strings.TrimSpace(lines[j])); len(ma) == 3 {
					curItem.AssessableValueINR = parseCleanFloat(ma[1])
					curItem.TotalDutyINR = parseCleanFloat(ma[2])
					break
				}
			}
			continue
		}

		// Track B. ITEM DUTY vs C. OTHER DUTIES so CAIDC/other duty exemptions do not clobber BCD
		if strings.Contains(upper, "1. BCD") || strings.Contains(upper, "1.BCD") || strings.Contains(upper, "B. ITEM DUTY") {
			dutySection = "B"
			continue
		}
		if strings.Contains(upper, "C. OTHER DUTIES") || strings.Contains(upper, "1.SP EXD") || strings.Contains(upper, "5.CAIDC") || strings.Contains(upper, "1.OTHCUS") {
			dutySection = "C"
			continue
		}
		if dutySection == "C" {
			continue
		}

		// B. ITEM DUTY lines
		if strings.HasPrefix(upper, "NOTN NO") {
			if mn := reNotnNumber.FindStringSubmatch(trim); len(mn) == 2 && curItem.NotificationNo == "" {
				curItem.NotificationNo = mn[1]
				if ftaNotificationPrefixes[mn[1]] {
					curItem.CalculationMethod = "CEPA"
				}
			}
			continue
		}
		if strings.HasPrefix(upper, "NOTN SNO") {
			fields := strings.Fields(trim)
			// fields: ["Notn", "SNo.", "896", "II544", "56"]
			if len(fields) >= 3 && curItem.NotificationSrNo == "" {
				curItem.NotificationSrNo = fields[2]
			}
			continue
		}
		if strings.HasPrefix(upper, "RATE ") || upper == "RATE" {
			nums := extractNumbers(trim)
			if len(nums) == 0 && i+1 < len(lines) {
				nums = extractNumbers(lines[i+1])
			}
			if !gotRatesB && len(nums) >= 3 {
				curItem.BCDRate = nums[0]
				curItem.SWSRate = nums[1]
				curItem.IGSTRate = nums[2]
				gotRatesB = true
			} else if !gotRatesB && len(nums) == 2 {
				curItem.BCDRate = nums[0]
				curItem.SWSRate = 0
				curItem.IGSTRate = nums[1]
				gotRatesB = true
			}
			continue
		}
		if strings.HasPrefix(upper, "AMOUNT ") || upper == "AMOUNT" {
			nums := extractNumbers(trim)
			if len(nums) == 0 && i+1 < len(lines) {
				nums = extractNumbers(lines[i+1])
			}
			if !gotAmountsB && len(nums) >= 3 {
				curItem.BCDAmountINR = nums[0]
				curItem.SWSAmountINR = nums[1]
				curItem.IGSTAmountINR = nums[2]
				gotAmountsB = true
			}
			continue
		}
		if strings.HasPrefix(upper, "DUTY FG ") || upper == "DUTY FG" {
			nums := extractNumbers(trim)
			if len(nums) >= 1 && nums[0] > 0 {
				curItem.CalculationMethod = "CEPA"
			}
			continue
		}
	}

	_ = invMap
}

// parseLicenceDetails extracts every row of the ICEGATE "F. LICENCE DETAILS" table, continuing across
// page breaks (page chrome and repeated column headers are skipped) until the next section letter,
// a different PART, or the declaration. Items with CODE = RD debits are marked "Rodtep" unless CEPA.
func parseLicenceDetails(lines []string, doc *models.ParsedBOEDocument, invMap map[int]*models.ParsedBOEInvoiceSection) {
	inSection := false
	currentPart := ""
	sectionPart := ""
	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if trim == "" {
			continue
		}
		upper := strings.ToUpper(trim)
		if m := rePartBanner.FindStringSubmatch(upper); len(m) == 2 {
			currentPart = m[1]
		}

		if strings.Contains(upper, "LICENCE DETAILS") || strings.Contains(upper, "LICENSE DETAILS") ||
			(strings.Contains(upper, "INVSNO") && strings.Contains(upper, "LIC NO")) {
			if !inSection {
				sectionPart = currentPart
			}
			inSection = true
			continue
		}
		if !inSection {
			continue
		}

		// End of section: next lettered section, a different PART, or the declaration.
		if rePartBanner.MatchString(upper) {
			if currentPart != sectionPart {
				inSection = false
			}
			continue // same PART banner repeated on a new page
		}
		if strings.HasPrefix(upper, "DECLARATION") || reSectionLetter.MatchString(upper) {
			inSection = false
			continue
		}
		if isBOEPageChrome(upper) || strings.Contains(upper, "VERIFY USING") ||
			strings.Contains(upper, "DEBIT DUTY") || strings.Contains(upper, "LIC SLNO") {
			continue
		}

		m := reLicenceRow.FindStringSubmatch(upper)
		if len(m) != 12 {
			continue
		}
		invSr, _ := strconv.Atoi(m[1])
		itemSr, _ := strconv.Atoi(m[2])
		licSr, _ := strconv.Atoi(m[3])
		debit := models.ParsedBOELicenceDebit{
			InvoiceSrNo:   invSr,
			ItemSrNo:      itemSr,
			LicSrNo:       licSr,
			LicNo:         m[4],
			LicDate:       normalizeBOEDate(m[5]),
			SchemeCode:    m[6],
			PortCode:      m[7],
			DebitValueINR: parseCleanFloat(m[8]),
			Quantity:      parseCleanFloat(m[9]),
			Unit:          m[10],
			DebitDutyINR:  parseCleanFloat(m[11]),
		}
		doc.RoDTEPDebits = append(doc.RoDTEPDebits, debit)

		if debit.SchemeCode == "RD" {
			if sec, ok := invMap[invSr]; ok {
				for i := range sec.Items {
					if sec.Items[i].ItemSrNo == itemSr && sec.Items[i].CalculationMethod != "CEPA" {
						sec.Items[i].CalculationMethod = "Rodtep"
					}
				}
			}
		}
	}
}

func isBOEPageChrome(upper string) bool {
	return strings.Contains(upper, "INDIAN CUSTOMS") ||
		strings.Contains(upper, "BILL OF ENTRY") ||
		strings.Contains(upper, "VERIFY USING ICETRAK") ||
		strings.HasPrefix(upper, "PAGE ") ||
		strings.HasPrefix(upper, "PORT CODE") ||
		strings.HasPrefix(upper, "GLOSSARY") ||
		strings.HasPrefix(upper, "OUT OF CHARGE") ||
		strings.HasPrefix(upper, "PART -")
}

func parsePartIVCOO(lines []string, invMap map[int]*models.ParsedBOEInvoiceSection) {
	var supportCOODate string
	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if m := rePartIVSuppCOODt.FindStringSubmatch(trim); len(m) == 2 && supportCOODate == "" {
			supportCOODate = normalizeBOEDate(m[1])
		}
		if m := rePartIVCOO.FindStringSubmatch(trim); len(m) == 5 {
			invSr, _ := strconv.Atoi(m[1])
			country := strings.ToUpper(m[3])
			cooToken := strings.TrimSpace(m[4])
			sec, ok := invMap[invSr]
			if !ok {
				continue
			}
			if sec.TradeAgreement == "" {
				if ta, found := ceptNotificationCountries[country]; found {
					sec.TradeAgreement = ta
				}
			}
			parts := strings.Split(cooToken, "|")
			if sec.CertificateOfOriginNo == "" && len(parts) >= 1 {
				sec.CertificateOfOriginNo = strings.TrimSpace(parts[0])
			}
			if sec.CertificateOfOriginDate == "" {
				if supportCOODate != "" {
					sec.CertificateOfOriginDate = supportCOODate
				} else if len(parts) >= 2 {
					sec.CertificateOfOriginDate = normalizeCompactDDMMYY(parts[1])
				}
			}
		}
	}
	if supportCOODate != "" {
		for _, sec := range invMap {
			if sec.CertificateOfOriginNo != "" {
				sec.CertificateOfOriginDate = supportCOODate
			}
		}
	}
}

func extractPartNumberFromDesc(desc string, cth string) string {
	clean := strings.TrimSpace(desc)
	if m := reTrailingPartCode.FindStringSubmatch(clean); len(m) == 2 {
		cand := strings.TrimSpace(m[1])
		if reHasDigit.MatchString(cand) && cand != cth {
			return cand
		}
	}
	for _, m := range reAnyPartCode.FindAllStringSubmatch(strings.ToUpper(clean), -1) {
		cand := strings.TrimSpace(m[1])
		if len(cand) >= 6 && reHasDigit.MatchString(cand) && cand != cth && cand != "NOEXCISE" && cand != "GNX200" {
			return cand
		}
	}
	return ""
}

func extractNumbers(s string) []float64 {
	fields := strings.Fields(s)
	out := make([]float64, 0, len(fields))
	for _, f := range fields {
		clean := strings.ReplaceAll(strings.TrimSpace(f), ",", "")
		clean = strings.TrimSuffix(clean, "%")
		if clean == "" {
			continue
		}
		if v, err := strconv.ParseFloat(clean, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func parseCleanFloat(s string) float64 {
	clean := strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	clean = strings.TrimSuffix(clean, "%")
	v, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0
	}
	return v
}

func normalizeBOEDate(raw string) string {
	t := strings.TrimSpace(strings.ToUpper(raw))
	if t == "" {
		return ""
	}
	if len(t) == 10 && t[4] == '-' && t[7] == '-' {
		return t
	}
	parts := strings.FieldsFunc(t, func(r rune) bool { return r == '/' || r == '-' || r == '.' })
	if len(parts) != 3 {
		return ""
	}
	day := parts[0]
	mon := parts[1]
	yr := parts[2]
	if len(day) == 4 {
		// YYYY-MM-DD
		return fmt.Sprintf("%s-%02s-%02s", day, mon, yr)
	}
	if mm, ok := monthMap[mon]; ok {
		mon = mm
	}
	if len(yr) == 2 {
		yr = "20" + yr
	}
	if len(day) == 1 {
		day = "0" + day
	}
	if len(mon) == 1 {
		mon = "0" + mon
	}
	if len(yr) != 4 {
		return ""
	}
	return fmt.Sprintf("%s-%s-%s", yr, mon, day)
}

func normalizeCompactDDMMYY(raw string) string {
	clean := strings.TrimSpace(raw)
	if len(clean) == 6 {
		dd := clean[0:2]
		mm := clean[2:4]
		yy := clean[4:6]
		return fmt.Sprintf("20%s-%s-%s", yy, mm, dd)
	}
	return normalizeBOEDate(clean)
}
