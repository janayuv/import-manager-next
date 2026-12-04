package ai

import (
	"encoding/csv"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/janayuv/import-manager-next/backend/models"
)

type deterministicSpreadsheetLine struct {
	PartNumber    string
	AltPartNumber string
	Description   string
	Unit          string
	Quantity      float64
	UnitPrice     float64
	Amount        float64
}

type deterministicSpreadsheetData struct {
	SupplierName     string
	InvoiceNumber    string
	InvoiceDate      string
	Currency         string
	CurrencyExplicit bool
	Incoterm         string
	ShipmentMode     string
	ShipmentType     string
	BLAWBNumber      string
	BLAWBDate        string
	VesselName       string
	ETD              string
	ETA              string
	GrossWeightKg    float64
	TotalValue       float64
	Containers       []models.AIExtractedContainer
	Lines            []deterministicSpreadsheetLine
}

var reHeaderCurrency = regexp.MustCompile(`(?i)\((USD|EUR|GBP|INR|JPY|KRW|CNY|RMB|SGD|AED|CHF|AUD|CAD|THB|MYR|VND|TWD|HKD)\)`)

var reSpreadsheetTotalsLabel = regexp.MustCompile(`(?i)^(?:[gs]\s*[./-]?\s*total|sub\s*-?\s*total|subtotal|grand\s*total|invoice\s*total|net\s*total|total(?:\s+(?:amount|value|qty|quantity|pcs|nos|ea|units?|price|fob|cif|invoice|wt|weight|net|gross))?|ttl|합계|총계|소계)\s*:?$`)

var rePunctuationDivider = regexp.MustCompile(`^[\s/\\\-_=*.#~|]+$`)

func isSpreadsheetTotalsCell(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	return reSpreadsheetTotalsLabel.MatchString(trimmed)
}

func isSpreadsheetTotalsLine(part, desc string, unitPrice float64) bool {
	cleanPart := strings.TrimSpace(part)
	cleanDesc := strings.TrimSpace(desc)
	if cleanPart != "" && !isSpreadsheetTotalsCell(cleanPart) && unitPrice > 0 {
		return false
	}
	return isSpreadsheetTotalsCell(cleanPart) || (cleanPart == "" && isSpreadsheetTotalsCell(cleanDesc)) || isSpreadsheetTotalsCell(cleanDesc) && unitPrice <= 0
}

func isPlainSmallIntegerText(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 3 {
		return false
	}
	for _, r := range trimmed {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func parseDeterministicSpreadsheets(texts []string) deterministicSpreadsheetData {
	var out deterministicSpreadsheetData
	for _, raw := range texts {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		d := parseSingleStructuredSpreadsheetText(trimmed)
		mergeDeterministicData(&out, d)
	}
	return out
}

func mergeDeterministicData(dst *deterministicSpreadsheetData, src deterministicSpreadsheetData) {
	if dst.SupplierName == "" && src.SupplierName != "" {
		dst.SupplierName = src.SupplierName
	}
	if dst.InvoiceNumber == "" && src.InvoiceNumber != "" {
		dst.InvoiceNumber = src.InvoiceNumber
	}
	if dst.InvoiceDate == "" && src.InvoiceDate != "" {
		dst.InvoiceDate = src.InvoiceDate
	}
	if src.Currency != "" && (dst.Currency == "" || (!dst.CurrencyExplicit && src.CurrencyExplicit)) {
		dst.Currency = src.Currency
		dst.CurrencyExplicit = src.CurrencyExplicit
	}
	if dst.Incoterm == "" && src.Incoterm != "" {
		dst.Incoterm = src.Incoterm
	}
	if dst.ShipmentMode == "" && src.ShipmentMode != "" {
		dst.ShipmentMode = src.ShipmentMode
	}
	if dst.ShipmentType == "" && src.ShipmentType != "" {
		dst.ShipmentType = src.ShipmentType
	}
	if dst.BLAWBNumber == "" && src.BLAWBNumber != "" {
		dst.BLAWBNumber = src.BLAWBNumber
	}
	if dst.BLAWBDate == "" && src.BLAWBDate != "" {
		dst.BLAWBDate = src.BLAWBDate
	}
	if dst.VesselName == "" && src.VesselName != "" {
		dst.VesselName = src.VesselName
	}
	if dst.ETD == "" && src.ETD != "" {
		dst.ETD = src.ETD
	}
	if dst.ETA == "" && src.ETA != "" {
		dst.ETA = src.ETA
	}
	if dst.GrossWeightKg <= 0 && src.GrossWeightKg > 0 {
		dst.GrossWeightKg = src.GrossWeightKg
	}
	if len(src.Lines) > len(dst.Lines) {
		dst.Lines = src.Lines
		if src.TotalValue > 0 {
			dst.TotalValue = src.TotalValue
		}
	} else if dst.TotalValue <= 0 && src.TotalValue > 0 {
		dst.TotalValue = src.TotalValue
	}
	if len(dst.Containers) == 0 && len(src.Containers) > 0 {
		dst.Containers = src.Containers
	}
}

func parseSingleStructuredSpreadsheetText(text string) deterministicSpreadsheetData {
	var data deterministicSpreadsheetData
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")

	inSummaryBlock := false
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			inSummaryBlock = false
			continue
		}
		if line == "[Workbook Summary (Extracted)]" {
			inSummaryBlock = true
			continue
		}
		if strings.HasPrefix(line, "[Sheet:") {
			inSummaryBlock = false
			continue
		}
		if inSummaryBlock {
			parseSummaryKVLine(line, &data)
			continue
		}
	}

	// Parse Markdown pipe tables
	for i := 0; i+1 < len(lines); i++ {
		headerLine := strings.TrimSpace(lines[i])
		sepLine := strings.TrimSpace(lines[i+1])
		if !isMarkdownRow(headerLine) || !isMarkdownSeparator(sepLine) {
			continue
		}
		headers := splitMarkdownRow(headerLine)
		tableLines, tableCurrency, nextIdx := parseMarkdownInvoiceTable(lines, headers, i+2)
		if len(tableLines) > len(data.Lines) {
			data.Lines = tableLines
		}
		if tableCurrency != "" && !data.CurrencyExplicit {
			data.Currency = tableCurrency
			data.CurrencyExplicit = true
		}
		i = nextIdx - 1
	}

	// Fallback for raw CSV attachments not preprocessed by frontend
	if len(data.Lines) == 0 && !strings.Contains(text, "[Workbook Summary (Extracted)]") && !strings.Contains(text, "|---|") {
		if csvData, ok := tryParseRawCSV(text); ok {
			mergeDeterministicData(&data, csvData)
		}
	}

	if data.TotalValue <= 0 && len(data.Lines) > 0 {
		sum := 0.0
		for _, ln := range data.Lines {
			if ln.Amount > 0 {
				sum += ln.Amount
			} else if ln.Quantity > 0 && ln.UnitPrice > 0 {
				sum += ln.Quantity * ln.UnitPrice
			}
		}
		if sum > 0 {
			data.TotalValue = math.Round(sum*100) / 100
		}
	}

	return data
}

func parseSummaryKVLine(line string, data *deterministicSpreadsheetData) {
	idx := strings.IndexByte(line, ':')
	if idx <= 0 {
		return
	}
	key := strings.ToLower(strings.TrimSpace(line[:idx]))
	val := strings.TrimSpace(line[idx+1:])
	if val == "" {
		return
	}
	switch key {
	case "supplier":
		data.SupplierName = val
	case "invoice no":
		data.InvoiceNumber = val
	case "invoice date":
		data.InvoiceDate = val
	case "currency":
		cur := strings.ToUpper(val)
		if cur == "RMB" {
			cur = "CNY"
		}
		data.Currency = cur
		data.CurrencyExplicit = true
	case "total value":
		if n, ok := parseLooseFloat(val); ok && n > 0 {
			data.TotalValue = n
		}
	case "incoterm":
		data.Incoterm = strings.ToUpper(val)
	case "mode":
		data.ShipmentMode = val
	case "type":
		data.ShipmentType = val
	case "bl / awb no":
		data.BLAWBNumber = val
	case "bl / awb date":
		data.BLAWBDate = val
	case "vessel":
		data.VesselName = val
	case "etd":
		data.ETD = val
	case "eta":
		data.ETA = val
	case "gross weight (kg)":
		if n, ok := parseLooseFloat(val); ok && n > 0 {
			data.GrossWeightKg = n
		}
	case "containers":
		for _, part := range strings.Split(val, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			cNum := p
			cSize := ""
			if open := strings.IndexByte(p, '('); open > 0 && strings.HasSuffix(p, ")") {
				cNum = strings.TrimSpace(p[:open])
				cSize = strings.TrimSpace(p[open+1 : len(p)-1])
			}
			if cNum != "" {
				data.Containers = append(data.Containers, models.AIExtractedContainer{
					ContainerNumber:   strings.ToUpper(cNum),
					ContainerSizeType: strings.ToUpper(cSize),
				})
			}
		}
	}
}

func isMarkdownRow(line string) bool {
	return strings.HasPrefix(line, "|") && strings.HasSuffix(line, "|") && strings.Count(line, "|") >= 3
}

func isMarkdownSeparator(line string) bool {
	if !isMarkdownRow(line) {
		return false
	}
	inner := strings.Trim(line, "| \t")
	if inner == "" {
		return false
	}
	for _, r := range inner {
		if r != '-' && r != '|' && r != ':' && r != ' ' {
			return false
		}
	}
	return strings.Contains(inner, "---")
}

func splitMarkdownRow(line string) []string {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	parts := strings.Split(trimmed, "|")
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(strings.ReplaceAll(p, `\|`, "|"))
	}
	return out
}

func parseMarkdownInvoiceTable(lines []string, headers []string, startIdx int) ([]deterministicSpreadsheetLine, string, int) {
	partCol, altPartCol, descCol, unitCol, qtyCol, priceCol, amtCol := -1, -1, -1, -1, -1, -1, -1
	currency := ""

	for idx, rawH := range headers {
		h := strings.ToLower(strings.TrimSpace(rawH))
		if m := reHeaderCurrency.FindStringSubmatch(rawH); len(m) == 2 && currency == "" {
			cur := strings.ToUpper(m[1])
			if cur == "RMB" {
				cur = "CNY"
			}
			currency = cur
		}
		switch {
		case h == "alt part no." || h == "alt part no":
			altPartCol = idx
		case h == "part no." || h == "part no" || h == "part number" || strings.Contains(h, "part no"):
			if partCol < 0 {
				partCol = idx
			} else if altPartCol < 0 {
				altPartCol = idx
			}
		case h == "description" || strings.Contains(h, "description") || strings.Contains(h, "goods"):
			if descCol < 0 {
				descCol = idx
			}
		case h == "unit" || h == "uom":
			if unitCol < 0 {
				unitCol = idx
			}
		case h == "qty" || strings.Contains(h, "qty") || strings.Contains(h, "quantity"):
			if qtyCol < 0 {
				qtyCol = idx
			}
		case strings.HasPrefix(h, "unit price") || h == "price" || h == "rate":
			if priceCol < 0 {
				priceCol = idx
			}
		case strings.HasPrefix(h, "amount") || h == "total" || strings.HasPrefix(h, "total ("):
			if amtCol < 0 {
				amtCol = idx
			}
		}
	}

	if (partCol < 0 && descCol < 0) || (qtyCol < 0 && priceCol < 0 && amtCol < 0) {
		return nil, "", startIdx
	}

	var out []deterministicSpreadsheetLine
	idx := startIdx
	for ; idx < len(lines); idx++ {
		line := strings.TrimSpace(lines[idx])
		if !isMarkdownRow(line) {
			break
		}
		cells := splitMarkdownRow(line)
		getCell := func(col int) string {
			if col >= 0 && col < len(cells) {
				return strings.TrimSpace(cells[col])
			}
			return ""
		}

		part := getCell(partCol)
		altPart := getCell(altPartCol)
		desc := getCell(descCol)
		unit := getCell(unitCol)
		if unit == "" {
			unit = "NOS"
		}
		qty, _ := parseLooseFloat(getCell(qtyCol))
		price, _ := parseLooseFloat(getCell(priceCol))
		amt, _ := parseLooseFloat(getCell(amtCol))

		if qty > 0 && price <= 0 && amt > 0 {
			price = math.Round((amt/qty)*1000000) / 1000000
		} else if qty > 0 && price > 0 && amt <= 0 {
			amt = math.Round(qty*price*10000) / 10000
		}

		if part == "" && desc == "" {
			continue
		}
		if rePunctuationDivider.MatchString(part+" "+desc) || isSpreadsheetTotalsLine(part, desc, price) {
			continue
		}
		if qty <= 0 && price <= 0 && amt <= 0 && part == "" {
			continue
		}

		out = append(out, deterministicSpreadsheetLine{
			PartNumber:    part,
			AltPartNumber: altPart,
			Description:   desc,
			Unit:          unit,
			Quantity:      qty,
			UnitPrice:     price,
			Amount:        amt,
		})
	}
	return out, currency, idx
}

func tryParseRawCSV(raw string) (deterministicSpreadsheetData, bool) {
	var data deterministicSpreadsheetData
	r := csv.NewReader(strings.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil || len(records) < 2 {
		return data, false
	}

	headerRow := -1
	partCol, descCol, unitCol, qtyCol, priceCol, amtCol := -1, -1, -1, -1, -1, -1
	for ri, row := range records {
		if ri > 40 {
			break
		}
		p, d, u, q, pr, a := -1, -1, -1, -1, -1, -1
		for ci, rawCell := range row {
			c := strings.ToLower(strings.TrimSpace(rawCell))
			switch {
			case strings.Contains(c, "part no") || c == "part number" || c == "p/n" || c == "sku":
				if p < 0 {
					p = ci
				}
			case strings.Contains(c, "description") || strings.Contains(c, "goods"):
				if d < 0 {
					d = ci
				}
			case c == "unit" || c == "uom":
				if u < 0 {
					u = ci
				}
			case c == "qty" || strings.Contains(c, "quantity"):
				if q < 0 {
					q = ci
				}
			case strings.Contains(c, "unit price") || c == "price":
				if pr < 0 {
					pr = ci
				}
			case strings.Contains(c, "amount") || c == "total":
				if a < 0 {
					a = ci
				}
			}
		}
		if (p >= 0 || d >= 0) && q >= 0 && (pr >= 0 || a >= 0) {
			headerRow = ri
			partCol, descCol, unitCol, qtyCol, priceCol, amtCol = p, d, u, q, pr, a
			break
		}
	}
	if headerRow < 0 {
		return data, false
	}

	for ri := headerRow + 1; ri < len(records); ri++ {
		row := records[ri]
		get := func(c int) string {
			if c >= 0 && c < len(row) {
				return strings.TrimSpace(row[c])
			}
			return ""
		}
		part := get(partCol)
		desc := get(descCol)
		price, _ := parseLooseFloat(get(priceCol))
		if isSpreadsheetTotalsLine(part, desc, price) {
			if totalVal, ok := parseLooseFloat(get(amtCol)); ok && totalVal > 0 {
				data.TotalValue = totalVal
			}
			break
		}
		unit := get(unitCol)
		if unit == "" {
			unit = "NOS"
		}
		qty, _ := parseLooseFloat(get(qtyCol))
		amt, _ := parseLooseFloat(get(amtCol))
		if qty > 0 && price <= 0 && amt > 0 {
			price = math.Round((amt/qty)*1000000) / 1000000
		}
		if part == "" && desc == "" {
			continue
		}
		if qty <= 0 && price <= 0 && amt <= 0 {
			continue
		}
		data.Lines = append(data.Lines, deterministicSpreadsheetLine{
			PartNumber:  part,
			Description: desc,
			Unit:        unit,
			Quantity:    qty,
			UnitPrice:   price,
			Amount:      amt,
		})
	}
	return data, len(data.Lines) > 0
}

func parseLooseFloat(raw string) (float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "-" {
		return 0, false
	}
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= '0' && r <= '9') || r == '.' || r == '-' {
			b.WriteRune(r)
		}
	}
	cleaned := b.String()
	if cleaned == "" || cleaned == "-" || cleaned == "." {
		return 0, false
	}
	v, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func normalizeKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func reconcileLogisticsWithSpreadsheet(
	res *models.AIExtractedLogisticsResult,
	det deterministicSpreadsheetData,
	hasCustomInstructions bool,
) {
	if res == nil {
		return
	}

	if res.SupplierName == "" && det.SupplierName != "" {
		res.SupplierName = det.SupplierName
	}
	if res.InvoiceNumber == "" && det.InvoiceNumber != "" {
		res.InvoiceNumber = det.InvoiceNumber
	}
	if res.InvoiceDate == "" && det.InvoiceDate != "" {
		res.InvoiceDate = det.InvoiceDate
	}
	if det.Currency != "" && (res.Currency == "" || (!hasCustomInstructions && det.CurrencyExplicit)) {
		res.Currency = det.Currency
	}
	if res.Incoterm == "" && det.Incoterm != "" {
		res.Incoterm = det.Incoterm
	}
	if res.ShipmentMode == "" && det.ShipmentMode != "" {
		res.ShipmentMode = det.ShipmentMode
	}
	if res.ShipmentType == "" && det.ShipmentType != "" {
		res.ShipmentType = det.ShipmentType
	}
	if res.BLAWBNumber == "" && det.BLAWBNumber != "" {
		res.BLAWBNumber = det.BLAWBNumber
	}
	if res.BLAWBDate == "" && det.BLAWBDate != "" {
		res.BLAWBDate = det.BLAWBDate
	}
	if res.VesselName == "" && det.VesselName != "" {
		res.VesselName = det.VesselName
	}
	if res.ETD == "" && det.ETD != "" {
		res.ETD = det.ETD
	}
	if res.ETA == "" && det.ETA != "" {
		res.ETA = det.ETA
	}
	if res.GrossWeightKg <= 0 && det.GrossWeightKg > 0 {
		res.GrossWeightKg = det.GrossWeightKg
	}
	if len(res.Containers) == 0 && len(det.Containers) > 0 {
		res.Containers = det.Containers
	}

	if len(det.Lines) > 0 && (!hasCustomInstructions || len(res.Lines) == 0) {
		reconciledLines := reconcileLineSlices(res.Lines, det.Lines)
		res.Lines = reconciledLines

		computed := 0.0
		for _, ln := range res.Lines {
			if ln.Quantity > 0 && ln.UnitPrice > 0 {
				computed += ln.Quantity * ln.UnitPrice
			}
		}
		if res.TotalValue <= 0 {
			if det.TotalValue > 0 {
				res.TotalValue = det.TotalValue
			} else if computed > 0 {
				res.TotalValue = math.Round(computed*100) / 100
			}
		} else if det.TotalValue > 0 && computed > 0 && math.Abs(res.TotalValue-det.TotalValue) > math.Max(1.0, det.TotalValue*0.05) {
			// If AI total disagrees significantly while computed line sum aligns with deterministic total, trust deterministic total
			if math.Abs(computed-det.TotalValue) <= math.Max(1.0, det.TotalValue*0.02) {
				res.TotalValue = det.TotalValue
			}
		}

		if res.DocCategory == "UNRELATED" || res.DocCategory == "" {
			if res.BLAWBNumber != "" || res.VesselName != "" {
				res.DocCategory = "MIXED"
			} else {
				res.DocCategory = "COMMERCIAL_INVOICE"
			}
		}
	}
}

func reconcileLineSlices(
	aiLines []models.AIExtractedLogisticsLine,
	detLines []deterministicSpreadsheetLine,
) []models.AIExtractedLogisticsLine {
	if len(aiLines) == 0 {
		out := make([]models.AIExtractedLogisticsLine, 0, len(detLines))
		for _, dl := range detLines {
			out = append(out, models.AIExtractedLogisticsLine{
				PartNumber:  dl.PartNumber,
				Description: dl.Description,
				Unit:        dl.Unit,
				Quantity:    dl.Quantity,
				UnitPrice:   dl.UnitPrice,
			})
		}
		return out
	}

	usedAI := make([]bool, len(aiLines))
	out := make([]models.AIExtractedLogisticsLine, 0, max(len(aiLines), len(detLines)))

	for di, dl := range detLines {
		matchIdx := -1
		pnKey := normalizeKey(dl.PartNumber)
		altKey := normalizeKey(dl.AltPartNumber)
		descKey := normalizeKey(dl.Description)

		// 1. Match by PartNumber or AltPartNumber
		if pnKey != "" || altKey != "" {
			for aiIdx, al := range aiLines {
				if usedAI[aiIdx] {
					continue
				}
				ak := normalizeKey(al.PartNumber)
				if ak != "" && (ak == pnKey || (altKey != "" && ak == altKey)) {
					matchIdx = aiIdx
					break
				}
			}
		}
		// 2. Match by normalized Description
		if matchIdx < 0 && descKey != "" {
			for aiIdx, al := range aiLines {
				if usedAI[aiIdx] {
					continue
				}
				adk := normalizeKey(al.Description)
				if adk != "" && (adk == descKey || strings.Contains(adk, descKey) || strings.Contains(descKey, adk)) {
					matchIdx = aiIdx
					break
				}
			}
		}
		// 3. Positional fallback when line counts align
		if matchIdx < 0 && len(aiLines) == len(detLines) && !usedAI[di] {
			matchIdx = di
		}

		merged := models.AIExtractedLogisticsLine{
			PartNumber:  dl.PartNumber,
			Description: dl.Description,
			Unit:        dl.Unit,
			Quantity:    dl.Quantity,
			UnitPrice:   dl.UnitPrice,
		}
		if matchIdx >= 0 {
			usedAI[matchIdx] = true
			al := aiLines[matchIdx]
			if merged.PartNumber == "" {
				merged.PartNumber = strings.TrimSpace(al.PartNumber)
			}
			if merged.Description == "" || (isPlainSmallIntegerText(merged.Description) && strings.TrimSpace(al.Description) != "" && !isPlainSmallIntegerText(al.Description)) {
				merged.Description = strings.TrimSpace(al.Description)
			}
			if (merged.Unit == "" || merged.Unit == "NOS") && strings.TrimSpace(al.Unit) != "" {
				merged.Unit = strings.TrimSpace(al.Unit)
			}
			if merged.Quantity <= 0 && al.Quantity > 0 {
				merged.Quantity = al.Quantity
			}
			if merged.UnitPrice <= 0 && al.UnitPrice > 0 {
				merged.UnitPrice = al.UnitPrice
			}
			// Preserve container or extra context if AI had a slightly cleaner description while spreadsheet had blank
		}
		out = append(out, merged)
	}

	// Append any unmatched AI lines only if deterministic table had none for them AND they carry valid data
	for aiIdx, al := range aiLines {
		if usedAI[aiIdx] {
			continue
		}
		if strings.TrimSpace(al.PartNumber) != "" && !isSpreadsheetTotalsLine(al.PartNumber, al.Description, al.UnitPrice) && (al.Quantity > 0 || al.UnitPrice > 0) {
			out = append(out, al)
		}
	}

	return out
}

func reconcileCommercialInvoiceWithSpreadsheet(
	res *models.AIExtractedInvoiceResult,
	det deterministicSpreadsheetData,
) {
	if res == nil || len(det.Lines) == 0 {
		return
	}
	if res.SupplierName == "" && det.SupplierName != "" {
		res.SupplierName = det.SupplierName
	}
	if res.InvoiceNumber == "" && det.InvoiceNumber != "" {
		res.InvoiceNumber = det.InvoiceNumber
	}
	if res.InvoiceDate == "" && det.InvoiceDate != "" {
		res.InvoiceDate = det.InvoiceDate
	}
	if det.Currency != "" && (res.Currency == "" || det.CurrencyExplicit) {
		res.Currency = det.Currency
	}
	if res.Incoterm == "" && det.Incoterm != "" {
		res.Incoterm = det.Incoterm
	}
	if res.BlAwbNumber == "" && det.BLAWBNumber != "" {
		res.BlAwbNumber = det.BLAWBNumber
	}

	aiAsLogistics := make([]models.AIExtractedLogisticsLine, 0, len(res.Lines))
	hsnByKey := make(map[string]string, len(res.Lines))
	for _, ln := range res.Lines {
		aiAsLogistics = append(aiAsLogistics, models.AIExtractedLogisticsLine{
			PartNumber:  ln.PartNumber,
			Description: ln.Description,
			Unit:        ln.Unit,
			Quantity:    ln.Quantity,
			UnitPrice:   ln.UnitPrice,
		})
		if ln.HsnCode != "" {
			if k := normalizeKey(ln.PartNumber); k != "" {
				hsnByKey[k] = ln.HsnCode
			}
		}
	}

	merged := reconcileLineSlices(aiAsLogistics, det.Lines)
	cleanLines := make([]models.AIExtractedInvoiceLine, 0, len(merged))
	pasteLines := make([]string, 0, len(merged))
	computedTotal := 0.0
	for _, ln := range merged {
		hsn := hsnByKey[normalizeKey(ln.PartNumber)]
		cleanLines = append(cleanLines, models.AIExtractedInvoiceLine{
			PartNumber:  ln.PartNumber,
			Description: ln.Description,
			HsnCode:     hsn,
			Unit:        ln.Unit,
			Quantity:    ln.Quantity,
			UnitPrice:   ln.UnitPrice,
		})
		if ln.Quantity > 0 && ln.UnitPrice > 0 {
			computedTotal += ln.Quantity * ln.UnitPrice
		}
		if ln.PartNumber != "" && ln.Quantity > 0 {
			pasteLines = append(pasteLines, fmt.Sprintf(
				"%s\t%s\t%s\t%.4g\t%.4f",
				ln.PartNumber,
				ln.Description,
				ln.Unit,
				ln.Quantity,
				ln.UnitPrice,
			))
		}
	}
	res.Lines = cleanLines
	if len(pasteLines) > 0 {
		res.FormattedPasteText = strings.Join(pasteLines, "\n")
	}
	if res.TotalValue <= 0 {
		if det.TotalValue > 0 {
			res.TotalValue = det.TotalValue
		} else if computedTotal > 0 {
			res.TotalValue = math.Round(computedTotal*100) / 100
		}
	}
}
