package cepa

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/pkg/finance/money"
	"github.com/janayuv/import-manager-next/backend/services/security"
	"github.com/janayuv/import-manager-next/backend/validation"
)

// Service computes live CEPA preferential duty savings (BCD + cascading SWS only),
// COO audit compliance, and unclaimed FTA opportunity diagnostics from canonical BOE calculations.
type Service struct {
	db  *sql.DB
	sec *security.Service
}

// NewService constructs a CEPA analytics Service.
func NewService(db *sql.DB, sec *security.Service) *Service {
	return &Service{db: db, sec: sec}
}

// SetDB rebinds the service to an active database handle (e.g. on company switch).
func (s *Service) SetDB(db *sql.DB) {
	s.db = db
}

type itemMasterRate struct {
	CountryOfOrigin string
	BCDRate         float64
	SWSRate         float64
	HSNCode         string
	Description     string
	Unit            string
}

type legacyResultEnvelope struct {
	Items           []legacyCalcLine `json:"items"`
	CalculatedItems []legacyCalcLine `json:"calculatedItems"`
}

type legacyCalcLine struct {
	ItemID            string  `json:"itemId"`
	PartNumber        string  `json:"partNumber"`
	PartNo            string  `json:"partNo"`
	Description       string  `json:"description"`
	HSNCode           string  `json:"hsnCode"`
	Unit              string  `json:"unit"`
	Quantity          float64 `json:"quantity"`
	UnitPrice         float64 `json:"unitPrice"`
	AssessableValue   float64 `json:"assessableValue"`
	CalculationMethod string  `json:"calculationMethod"`
	ActualBCDRate     float64 `json:"actualBcdRate"`
	ActualSWSRate     float64 `json:"actualSwsRate"`
	BOEBCDRate        float64 `json:"boeBcdRate"`
	BOESWSRate        float64 `json:"boeSwsRate"`
	GrossBCD          float64 `json:"grossBcd"`
	BCDValue          float64 `json:"bcdValue"`
	SWSValue          float64 `json:"swsValue"`
}

var ftaCountrySuggestions = []struct {
	Keywords  []string
	Agreement string
}{
	{Keywords: []string{"japan", "jpn", "jp"}, Agreement: "India-Japan CEPA (Comprehensive Economic Partnership Agreement)"},
	{Keywords: []string{"korea", "south korea", "republic of korea", "kor", "kr"}, Agreement: "India-Korea CEPA (Comprehensive Economic Partnership Agreement)"},
	{Keywords: []string{"uae", "united arab emirates", "dubai", "abu dhabi", "ae"}, Agreement: "India-UAE CEPA (Comprehensive Economic Partnership Agreement)"},
	{Keywords: []string{"australia", "aus", "au"}, Agreement: "India-Australia ECTA (Economic Cooperation and Trade Agreement)"},
	{Keywords: []string{"singapore", "sgp", "sg"}, Agreement: "India-Singapore CECA (Comprehensive Economic Cooperation Agreement)"},
	{Keywords: []string{"malaysia", "thailand", "vietnam", "indonesia", "philippines", "asean", "brunei", "cambodia", "laos", "myanmar"}, Agreement: "India-ASEAN AIFTA (Free Trade Agreement)"},
	{Keywords: []string{"sri lanka", "bangladesh", "nepal", "bhutan", "maldives", "safta"}, Agreement: "SAFTA (South Asian Free Trade Area)"},
}

func suggestAgreementForOrigin(country string) string {
	norm := strings.ToLower(strings.TrimSpace(country))
	if norm == "" {
		return ""
	}
	for _, entry := range ftaCountrySuggestions {
		for _, kw := range entry.Keywords {
			if norm == kw || strings.Contains(norm, kw) {
				return entry.Agreement
			}
		}
	}
	return ""
}

func parsePercentString(raw string) float64 {
	cleaned := strings.TrimSpace(strings.TrimSuffix(raw, "%"))
	if cleaned == "" {
		return 0
	}
	val, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0
	}
	return val
}

func round1(v float64) float64 {
	return money.RoundCustomsOneDecimalINR(v)
}

func round2(v float64) float64 {
	return money.RoundINR(v)
}

func (s *Service) loadItemMasterLookup() (byID map[string]itemMasterRate, byPart map[string]itemMasterRate) {
	byID = make(map[string]itemMasterRate)
	byPart = make(map[string]itemMasterRate)

	rows, err := s.db.Query(`
		SELECT id, UPPER(TRIM(part_number)), COALESCE(country_of_origin, ''), COALESCE(bcd, ''), COALESCE(sws, ''),
		       COALESCE(hsn_code, ''), COALESCE(item_description, ''), COALESCE(unit, 'PCS')
		FROM items
		WHERE deleted_at IS NULL`)
	if err != nil {
		return byID, byPart
	}
	defer rows.Close()

	for rows.Next() {
		var id, partNo, origin, bcdStr, swsStr, hsn, desc, unit string
		if scanErr := rows.Scan(&id, &partNo, &origin, &bcdStr, &swsStr, &hsn, &desc, &unit); scanErr != nil {
			continue
		}
		rate := itemMasterRate{
			CountryOfOrigin: strings.TrimSpace(origin),
			BCDRate:         parsePercentString(bcdStr),
			SWSRate:         parsePercentString(swsStr),
			HSNCode:         strings.TrimSpace(hsn),
			Description:     strings.TrimSpace(desc),
			Unit:            strings.TrimSpace(unit),
		}
		if id != "" {
			byID[id] = rate
		}
		if partNo != "" {
			byPart[partNo] = rate
		}
	}
	return byID, byPart
}

func parseCalculationItems(resJSON, formJSON, itemJSON string) (models.BOECalcParams, []legacyCalcLine) {
	var params models.BOECalcParams
	_ = json.Unmarshal([]byte(formJSON), &params)

	var env legacyResultEnvelope
	_ = json.Unmarshal([]byte(resJSON), &env)

	lines := env.Items
	if len(lines) == 0 {
		lines = env.CalculatedItems
	}

	// Merge input metadata (calculationMethod / rates) if any line is missing them.
	if len(params.LineItems) == 0 && strings.TrimSpace(itemJSON) != "" {
		_ = json.Unmarshal([]byte(itemJSON), &params.LineItems)
	}
	inputByPart := make(map[string]models.BOECalculationItemInput, len(params.LineItems))
	inputByID := make(map[string]models.BOECalculationItemInput, len(params.LineItems))
	for _, in := range params.LineItems {
		if in.ItemID != "" {
			inputByID[in.ItemID] = in
		}
		if p := strings.ToUpper(strings.TrimSpace(in.PartNumber)); p != "" {
			inputByPart[p] = in
		}
	}

	for i := range lines {
		if lines[i].PartNumber == "" {
			lines[i].PartNumber = lines[i].PartNo
		}
		var matched *models.BOECalculationItemInput
		if lines[i].ItemID != "" {
			if m, ok := inputByID[lines[i].ItemID]; ok {
				matched = &m
			}
		}
		if matched == nil && lines[i].PartNumber != "" {
			if m, ok := inputByPart[strings.ToUpper(strings.TrimSpace(lines[i].PartNumber))]; ok {
				matched = &m
			}
		}
		if matched != nil {
			if lines[i].CalculationMethod == "" {
				lines[i].CalculationMethod = matched.CalculationMethod
			}
			if lines[i].ActualBCDRate == 0 {
				lines[i].ActualBCDRate = matched.ActualBCDRate
			}
			if lines[i].ActualSWSRate == 0 {
				lines[i].ActualSWSRate = matched.ActualSWSRate
			}
			if lines[i].BOEBCDRate == 0 {
				lines[i].BOEBCDRate = matched.BOEBCDRate
			}
			if lines[i].BOESWSRate == 0 {
				lines[i].BOESWSRate = matched.BOESWSRate
			}
			if lines[i].HSNCode == "" {
				lines[i].HSNCode = matched.HSNCode
			}
			if lines[i].Description == "" {
				lines[i].Description = matched.Description
			}
			if lines[i].Unit == "" {
				lines[i].Unit = matched.Unit
			}
			if lines[i].Quantity == 0 {
				lines[i].Quantity = matched.Quantity
			}
		}
	}

	return params, lines
}

// GetCEPASavingsReport computes live CEPA BCD & SWS duty savings across BOEs, parts, trade agreements, and suppliers.
func (s *Service) GetCEPASavingsReport(filter models.CEPASavingsFilter) (models.CEPASavingsReport, error) {
	if s.sec != nil {
		if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
			return models.CEPASavingsReport{}, err
		}
	}
	if filter.StartDate != "" && filter.EndDate != "" && filter.StartDate > filter.EndDate {
		return models.CEPASavingsReport{}, fmt.Errorf("startDate (%s) cannot be after endDate (%s)", filter.StartDate, filter.EndDate)
	}

	itemByID, itemByPart := s.loadItemMasterLookup()

	q := `
		SELECT
			bc.id,
			bc.shipment_id,
			COALESCE(bc.boe_id, ''),
			COALESCE(bd.be_number, ''),
			COALESCE(NULLIF(bd.be_date, ''), substr(bc.created_at, 1, 10), ''),
			COALESCE(bd.location, ''),
			COALESCE(bc.invoice_number, ''),
			COALESCE(s.supplier_id, ''),
			COALESCE(NULLIF(bc.supplier_name, ''), sup.supplier_name, ''),
			COALESCE(sup.country, ''),
			COALESCE(bc.status, ''),
			COALESCE(bc.form_values_json, '{}'),
			COALESCE(bc.item_inputs_json, '[]'),
			COALESCE(bc.calculation_result_json, '{}')
		FROM boe_calculations bc
		JOIN shipments s ON s.id = bc.shipment_id AND s.deleted_at IS NULL
		LEFT JOIN suppliers sup ON sup.id = s.supplier_id
		LEFT JOIN boe_details bd ON bd.id = bc.boe_id AND bd.deleted_at IS NULL
		WHERE bc.deleted_at IS NULL
		  AND NOT EXISTS (
			SELECT 1 FROM boe_calculations bc2
			WHERE bc2.shipment_id = bc.shipment_id
			  AND bc2.deleted_at IS NULL
			  AND (bc2.created_at > bc.created_at OR (bc2.created_at = bc.created_at AND bc2.id > bc.id))
		  )`

	var args []any
	if filter.SupplierID != "" {
		q += ` AND s.supplier_id = ?`
		args = append(args, filter.SupplierID)
	}
	if filter.OnlyReconciled {
		q += ` AND LOWER(COALESCE(bc.status, '')) = 'reconciled'`
	}
	q += ` ORDER BY COALESCE(NULLIF(bd.be_date, ''), substr(bc.created_at, 1, 10)) DESC, bc.created_at DESC`

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return models.CEPASavingsReport{}, err
	}
	defer rows.Close()

	report := models.CEPASavingsReport{
		MonthlyTrend:        make([]models.CEPASavingsMonthlyPoint, 0),
		ByAgreement:         make([]models.CEPASavingsAgreementSummary, 0),
		BySupplier:          make([]models.CEPASavingsSupplierSummary, 0),
		ByPart:              make([]models.CEPASavingsPartSummary, 0),
		BOERows:             make([]models.CEPASavingsBOERow, 0),
		ComplianceIssues:    make([]models.CEPAComplianceIssue, 0),
		MissedOpportunities: make([]models.CEPAMissedOpportunity, 0),
		TradeAgreements:     make([]string, 0),
		Countries:           make([]string, 0),
	}

	agreementFilterSet := make(map[string]struct{})
	countryFilterSet := make(map[string]struct{})

	type partAccum struct {
		summary         models.CEPASavingsPartSummary
		boeSet          map[string]struct{}
		weightedStdBCD  float64
		weightedCEPABCD float64
	}
	partMap := make(map[string]*partAccum)
	agreementMap := make(map[string]*models.CEPASavingsAgreementSummary)
	supplierMap := make(map[string]*models.CEPASavingsSupplierSummary)
	monthlyMap := make(map[string]*models.CEPASavingsMonthlyPoint)

	searchNeedle := strings.ToLower(strings.TrimSpace(filter.Search))
	tradeFilter := strings.TrimSpace(filter.TradeAgreement)
	countryFilter := strings.TrimSpace(filter.CountryOfOrigin)

	for rows.Next() {
		var calcID, shipmentID, boeID, beNo, beDate, location, invNo, supID, supName, supCountry, status, formJSON, itemJSON, resJSON string
		if scanErr := rows.Scan(
			&calcID, &shipmentID, &boeID, &beNo, &beDate, &location,
			&invNo, &supID, &supName, &supCountry, &status,
			&formJSON, &itemJSON, &resJSON,
		); scanErr != nil {
			return models.CEPASavingsReport{}, scanErr
		}

		if filter.StartDate != "" && beDate != "" && beDate < filter.StartDate {
			continue
		}
		if filter.EndDate != "" && beDate != "" && beDate > filter.EndDate {
			continue
		}

		params, lines := parseCalculationItems(resJSON, formJSON, itemJSON)
		if len(lines) == 0 {
			continue
		}

		agreement := strings.TrimSpace(params.TradeAgreement)
		if agreement == "" {
			if inferred := suggestAgreementForOrigin(supCountry); inferred != "" {
				agreement = inferred
			} else {
				agreement = "Unspecified Preferential Agreement"
			}
		}

		cooNo := strings.TrimSpace(params.CertificateOfOriginNo)
		cooDate := strings.TrimSpace(params.CertificateOfOriginDate)
		cooDocumented := cooNo != "" && cooDate != ""

		// Evaluate all lines for CEPA BCD + SWS savings and Missed Opportunities.
		var cepaLines []models.CEPASavingsLineRow
		var boeOrigin string

		for _, ln := range lines {
			partKey := strings.ToUpper(strings.TrimSpace(ln.PartNumber))
			master, hasMaster := itemByID[ln.ItemID]
			if !hasMaster && partKey != "" {
				master, hasMaster = itemByPart[partKey]
			}

			origin := strings.TrimSpace(supCountry)
			if hasMaster && master.CountryOfOrigin != "" {
				origin = master.CountryOfOrigin
			}
			if boeOrigin == "" && origin != "" {
				boeOrigin = origin
			}

			if origin != "" {
				countryFilterSet[origin] = struct{}{}
			}

			hsn := strings.TrimSpace(ln.HSNCode)
			if hsn == "" && hasMaster {
				hsn = master.HSNCode
			}
			desc := strings.TrimSpace(ln.Description)
			if desc == "" && hasMaster {
				desc = master.Description
			}
			unit := strings.TrimSpace(ln.Unit)
			if unit == "" && hasMaster {
				unit = master.Unit
			}
			if unit == "" {
				unit = "PCS"
			}

			method := strings.TrimSpace(ln.CalculationMethod)
			if strings.EqualFold(method, "CEPA") {
				agreementFilterSet[agreement] = struct{}{}

				stdBCDRate := ln.ActualBCDRate
				if stdBCDRate == 0 && hasMaster && master.BCDRate > 0 {
					stdBCDRate = master.BCDRate
				}
				stdSWSRate := ln.ActualSWSRate
				if stdSWSRate == 0 && hasMaster && master.SWSRate > 0 {
					stdSWSRate = master.SWSRate
				}
				if stdSWSRate == 0 && stdBCDRate > 0 {
					stdSWSRate = 10.0 // Standard statutory SWS rate
				}

				cepaBCDRate := ln.BOEBCDRate
				cepaSWSRate := ln.BOESWSRate

				// Counterfactual Standard Duty (BCD + SWS only; CEPA never changes IGST)
				stdBCD := round1(ln.AssessableValue * (stdBCDRate / 100.0))
				stdSWS := 0.0
				if stdBCD > 0 && stdSWSRate > 0 {
					stdSWS = round1(stdBCD * (stdSWSRate / 100.0))
				}
				stdTotal := round1(stdBCD + stdSWS)

				// Actual Assessed CEPA Duty (BCD + SWS)
				cepaBCD := ln.GrossBCD
				if cepaBCD == 0 {
					cepaBCD = ln.BCDValue
				}
				if cepaBCD == 0 && cepaBCDRate > 0 {
					cepaBCD = round1(ln.AssessableValue * (cepaBCDRate / 100.0))
				}
				cepaSWS := ln.SWSValue
				if cepaSWS == 0 && cepaBCD > 0 && cepaSWSRate > 0 {
					cepaSWS = round1(cepaBCD * (cepaSWSRate / 100.0))
				}
				cepaTotal := round1(cepaBCD + cepaSWS)

				bcdSaved := round2(stdBCD - cepaBCD)
				swsSaved := round2(stdSWS - cepaSWS)
				totalSaved := round2(bcdSaved + swsSaved)

				cepaLines = append(cepaLines, models.CEPASavingsLineRow{
					BOECalcID:         calcID,
					ShipmentID:        shipmentID,
					BENumber:          beNo,
					BEDate:            beDate,
					InvoiceNumber:     invNo,
					SupplierName:      supName,
					CountryOfOrigin:   origin,
					TradeAgreement:    agreement,
					ItemID:            ln.ItemID,
					PartNumber:        ln.PartNumber,
					Description:       desc,
					HSNCode:           hsn,
					Unit:              unit,
					Quantity:          ln.Quantity,
					AssessableValue:   round2(ln.AssessableValue),
					StandardBCDRate:   stdBCDRate,
					StandardSWSRate:   stdSWSRate,
					CEPABCDRate:       cepaBCDRate,
					CEPASWSRate:       cepaSWSRate,
					StandardBCD:       stdBCD,
					StandardSWS:       stdSWS,
					StandardTotalDuty: stdTotal,
					CEPABCD:           cepaBCD,
					CEPASWS:           cepaSWS,
					CEPATotalDuty:     cepaTotal,
					BCDSavings:        bcdSaved,
					SWSSavings:        swsSaved,
					TotalSavings:      totalSaved,
				})
			} else if strings.EqualFold(method, "Standard") || method == "" {
				// Opportunity Detection: Standard method on an FTA partner origin where BCD > 0% was paid
				paidBCD := ln.GrossBCD
				if paidBCD == 0 {
					paidBCD = ln.BCDValue
				}
				if paidBCD > 0 && ln.BOEBCDRate > 0 {
					if suggested := suggestAgreementForOrigin(origin); suggested != "" {
						if countryFilter != "" && !strings.EqualFold(origin, countryFilter) {
							continue
						}
						if tradeFilter != "" && !strings.EqualFold(suggested, tradeFilter) {
							continue
						}
						if searchNeedle != "" {
							hay := strings.ToLower(strings.Join([]string{
								beNo, invNo, supName, origin, ln.PartNumber, hsn, desc,
							}, " "))
							if !strings.Contains(hay, searchNeedle) {
								continue
							}
						}
						report.MissedOpportunities = append(report.MissedOpportunities, models.CEPAMissedOpportunity{
							BOECalcID:          calcID,
							ShipmentID:         shipmentID,
							BENumber:           beNo,
							BEDate:             beDate,
							SupplierName:       supName,
							CountryOfOrigin:    origin,
							InvoiceNumber:      invNo,
							PartNumber:         ln.PartNumber,
							HSNCode:            hsn,
							AssessableValue:    round2(ln.AssessableValue),
							AppliedMethod:      "Standard",
							AppliedBCDRate:     ln.BOEBCDRate,
							PaidBCDAmount:      round2(paidBCD),
							SuggestedAgreement: suggested,
							Note:               fmt.Sprintf("Origin %s qualifies under %s; ₹%.2f BCD paid at %.2f%%.", origin, suggested, paidBCD, ln.BOEBCDRate),
						})
						report.KPIs.MissedOpportunityCount++
						report.KPIs.MissedOpportunityValueINR = round2(report.KPIs.MissedOpportunityValueINR + paidBCD)
					}
				}
			}
		}

		if len(cepaLines) == 0 {
			continue
		}

		if tradeFilter != "" && !strings.EqualFold(agreement, tradeFilter) {
			continue
		}
		if countryFilter != "" {
			countryMatched := strings.EqualFold(boeOrigin, countryFilter)
			if !countryMatched {
				for _, cl := range cepaLines {
					if strings.EqualFold(cl.CountryOfOrigin, countryFilter) {
						countryMatched = true
						break
					}
				}
			}
			if !countryMatched {
				continue
			}
		}

		if searchNeedle != "" {
			matched := false
			boeHay := strings.ToLower(strings.Join([]string{
				beNo, invNo, supName, boeOrigin, agreement, cooNo, location,
			}, " "))
			if strings.Contains(boeHay, searchNeedle) {
				matched = true
			} else {
				var filteredLines []models.CEPASavingsLineRow
				for _, cl := range cepaLines {
					lineHay := strings.ToLower(strings.Join([]string{cl.PartNumber, cl.Description, cl.HSNCode}, " "))
					if strings.Contains(lineHay, searchNeedle) {
						filteredLines = append(filteredLines, cl)
					}
				}
				if len(filteredLines) > 0 {
					cepaLines = filteredLines
					matched = true
				}
			}
			if !matched {
				continue
			}
		}

		boeRow := models.CEPASavingsBOERow{
			BOECalcID:               calcID,
			BOEID:                   boeID,
			ShipmentID:              shipmentID,
			BENumber:                beNo,
			BEDate:                  beDate,
			Location:                location,
			InvoiceNumber:           invNo,
			SupplierID:              supID,
			SupplierName:            supName,
			CountryOfOrigin:         boeOrigin,
			Status:                  status,
			TradeAgreement:          agreement,
			CertificateOfOriginNo:   cooNo,
			CertificateOfOriginDate: cooDate,
			COODocumented:           cooDocumented,
			CEPALineCount:           len(cepaLines),
			TotalLineCount:          len(lines),
			Lines:                   cepaLines,
		}

		for _, cl := range cepaLines {
			boeRow.AssessableValue = round2(boeRow.AssessableValue + cl.AssessableValue)
			boeRow.StandardBCD = round2(boeRow.StandardBCD + cl.StandardBCD)
			boeRow.StandardSWS = round2(boeRow.StandardSWS + cl.StandardSWS)
			boeRow.StandardTotalDuty = round2(boeRow.StandardTotalDuty + cl.StandardTotalDuty)
			boeRow.CEPABCD = round2(boeRow.CEPABCD + cl.CEPABCD)
			boeRow.CEPASWS = round2(boeRow.CEPASWS + cl.CEPASWS)
			boeRow.CEPATotalDuty = round2(boeRow.CEPATotalDuty + cl.CEPATotalDuty)
			boeRow.BCDSavings = round2(boeRow.BCDSavings + cl.BCDSavings)
			boeRow.SWSSavings = round2(boeRow.SWSSavings + cl.SWSSavings)
			boeRow.TotalSavings = round2(boeRow.TotalSavings + cl.TotalSavings)

			// Part Summary
			pKey := strings.ToUpper(strings.TrimSpace(cl.PartNumber)) + "|" + strings.TrimSpace(cl.HSNCode)
			pa, ok := partMap[pKey]
			if !ok {
				pa = &partAccum{
					summary: models.CEPASavingsPartSummary{
						PartNumber:  cl.PartNumber,
						Description: cl.Description,
						HSNCode:     cl.HSNCode,
						Unit:        cl.Unit,
					},
					boeSet: make(map[string]struct{}),
				}
				partMap[pKey] = pa
			}
			pa.boeSet[calcID] = struct{}{}
			pa.summary.TotalQuantity = round2(pa.summary.TotalQuantity + cl.Quantity)
			pa.summary.TotalAssessableValue = round2(pa.summary.TotalAssessableValue + cl.AssessableValue)
			pa.summary.BCDSavings = round2(pa.summary.BCDSavings + cl.BCDSavings)
			pa.summary.SWSSavings = round2(pa.summary.SWSSavings + cl.SWSSavings)
			pa.summary.TotalSavings = round2(pa.summary.TotalSavings + cl.TotalSavings)
			pa.weightedStdBCD += cl.StandardBCDRate * cl.AssessableValue
			pa.weightedCEPABCD += cl.CEPABCDRate * cl.AssessableValue
		}

		if boeRow.AssessableValue > 0 {
			boeRow.EffectiveStandardBCD = round2((boeRow.StandardBCD / boeRow.AssessableValue) * 100.0)
			boeRow.EffectiveCEPABCD = round2((boeRow.CEPABCD / boeRow.AssessableValue) * 100.0)
		}

		report.BOERows = append(report.BOERows, boeRow)

		// Update Global KPIs
		report.KPIs.TotalCEPABOEs++
		report.KPIs.TotalCEPALines += boeRow.CEPALineCount
		report.KPIs.TotalAssessableValue = round2(report.KPIs.TotalAssessableValue + boeRow.AssessableValue)
		report.KPIs.StandardBCDTotal = round2(report.KPIs.StandardBCDTotal + boeRow.StandardBCD)
		report.KPIs.StandardSWSTotal = round2(report.KPIs.StandardSWSTotal + boeRow.StandardSWS)
		report.KPIs.StandardDutyTotal = round2(report.KPIs.StandardDutyTotal + boeRow.StandardTotalDuty)
		report.KPIs.CEPABCDTotal = round2(report.KPIs.CEPABCDTotal + boeRow.CEPABCD)
		report.KPIs.CEPASWSTotal = round2(report.KPIs.CEPASWSTotal + boeRow.CEPASWS)
		report.KPIs.CEPADutyTotal = round2(report.KPIs.CEPADutyTotal + boeRow.CEPATotalDuty)
		report.KPIs.BCDSavings = round2(report.KPIs.BCDSavings + boeRow.BCDSavings)
		report.KPIs.SWSSavings = round2(report.KPIs.SWSSavings + boeRow.SWSSavings)
		report.KPIs.TotalSavings = round2(report.KPIs.TotalSavings + boeRow.TotalSavings)

		if cooDocumented {
			report.KPIs.COODocumentedBOEs++
		} else {
			report.KPIs.COOMissingBOEs++
			missingDesc := "Certificate of Origin number and date are missing."
			if cooNo == "" && cooDate != "" {
				missingDesc = "Certificate of Origin number is missing."
			} else if cooNo != "" && cooDate == "" {
				missingDesc = "Certificate of Origin issuance date is missing."
			}
			report.ComplianceIssues = append(report.ComplianceIssues, models.CEPAComplianceIssue{
				BOECalcID:      calcID,
				ShipmentID:     shipmentID,
				BENumber:       beNo,
				BEDate:         beDate,
				SupplierName:   supName,
				InvoiceNumber:  invNo,
				TradeAgreement: agreement,
				IssueType:      "MISSING_COO",
				Severity:       "warning",
				Message:        missingDesc,
				TotalSavings:   boeRow.TotalSavings,
			})
		}

		if boeRow.TotalSavings < 0 {
			report.ComplianceIssues = append(report.ComplianceIssues, models.CEPAComplianceIssue{
				BOECalcID:      calcID,
				ShipmentID:     shipmentID,
				BENumber:       beNo,
				BEDate:         beDate,
				SupplierName:   supName,
				InvoiceNumber:  invNo,
				TradeAgreement: agreement,
				IssueType:      "RATE_INCREASE",
				Severity:       "error",
				Message:        fmt.Sprintf("CEPA applied BCD+SWS exceeds Item Master Standard rate by ₹%.2f.", math.Abs(boeRow.TotalSavings)),
				TotalSavings:   boeRow.TotalSavings,
			})
		} else if boeRow.TotalSavings == 0 {
			report.ComplianceIssues = append(report.ComplianceIssues, models.CEPAComplianceIssue{
				BOECalcID:      calcID,
				ShipmentID:     shipmentID,
				BENumber:       beNo,
				BEDate:         beDate,
				SupplierName:   supName,
				InvoiceNumber:  invNo,
				TradeAgreement: agreement,
				IssueType:      "ZERO_SAVINGS",
				Severity:       "info",
				Message:        "Marked as CEPA, but BOE BCD rate matches Standard rate (₹0.00 duty reduction).",
				TotalSavings:   0,
			})
		}

		// Agreement Aggregation
		ag, ok := agreementMap[agreement]
		if !ok {
			ag = &models.CEPASavingsAgreementSummary{TradeAgreement: agreement}
			agreementMap[agreement] = ag
		}
		ag.BOECount++
		ag.LineCount += boeRow.CEPALineCount
		ag.AssessableValue = round2(ag.AssessableValue + boeRow.AssessableValue)
		ag.BCDSavings = round2(ag.BCDSavings + boeRow.BCDSavings)
		ag.SWSSavings = round2(ag.SWSSavings + boeRow.SWSSavings)
		ag.TotalSavings = round2(ag.TotalSavings + boeRow.TotalSavings)

		// Supplier Aggregation
		supKey := supID + "|" + strings.ToUpper(strings.TrimSpace(supName))
		sa, ok := supplierMap[supKey]
		if !ok {
			sa = &models.CEPASavingsSupplierSummary{
				SupplierID:      supID,
				SupplierName:    supName,
				CountryOfOrigin: boeOrigin,
			}
			supplierMap[supKey] = sa
		}
		sa.BOECount++
		sa.AssessableValue = round2(sa.AssessableValue + boeRow.AssessableValue)
		sa.BCDSavings = round2(sa.BCDSavings + boeRow.BCDSavings)
		sa.SWSSavings = round2(sa.SWSSavings + boeRow.SWSSavings)
		sa.TotalSavings = round2(sa.TotalSavings + boeRow.TotalSavings)

		// Monthly Trend Aggregation
		period := "Undated"
		if len(beDate) >= 7 {
			period = beDate[:7]
		}
		mp, ok := monthlyMap[period]
		if !ok {
			mp = &models.CEPASavingsMonthlyPoint{Period: period}
			monthlyMap[period] = mp
		}
		mp.BOECount++
		mp.AssessableValue = round2(mp.AssessableValue + boeRow.AssessableValue)
		mp.BCDSavings = round2(mp.BCDSavings + boeRow.BCDSavings)
		mp.SWSSavings = round2(mp.SWSSavings + boeRow.SWSSavings)
		mp.TotalSavings = round2(mp.TotalSavings + boeRow.TotalSavings)
	}
	if err := rows.Err(); err != nil {
		return models.CEPASavingsReport{}, err
	}

	// Finalize KPI derived percentages
	if report.KPIs.TotalAssessableValue > 0 {
		report.KPIs.EffectiveStandardBCDRate = round2((report.KPIs.StandardBCDTotal / report.KPIs.TotalAssessableValue) * 100.0)
		report.KPIs.EffectiveCEPABCDRate = round2((report.KPIs.CEPABCDTotal / report.KPIs.TotalAssessableValue) * 100.0)
	}
	if report.KPIs.TotalCEPABOEs > 0 {
		report.KPIs.COOCompliancePercent = round2((float64(report.KPIs.COODocumentedBOEs) / float64(report.KPIs.TotalCEPABOEs)) * 100.0)
	}
	report.KPIs.ComplianceIssueCount = len(report.ComplianceIssues)

	// Finalize sorted slices
	for _, pa := range partMap {
		pa.summary.BOECount = len(pa.boeSet)
		if pa.summary.TotalAssessableValue > 0 {
			pa.summary.AvgStandardBCDRate = round2(pa.weightedStdBCD / pa.summary.TotalAssessableValue)
			pa.summary.AvgCEPABCDRate = round2(pa.weightedCEPABCD / pa.summary.TotalAssessableValue)
		}
		if pa.summary.TotalQuantity > 0 {
			pa.summary.UnitSavings = round2(pa.summary.TotalSavings / pa.summary.TotalQuantity)
		}
		report.ByPart = append(report.ByPart, pa.summary)
	}
	sort.Slice(report.ByPart, func(i, j int) bool {
		return report.ByPart[i].TotalSavings > report.ByPart[j].TotalSavings
	})

	for _, ag := range agreementMap {
		if report.KPIs.TotalSavings > 0 {
			ag.SharePercent = round2((ag.TotalSavings / report.KPIs.TotalSavings) * 100.0)
		}
		report.ByAgreement = append(report.ByAgreement, *ag)
	}
	sort.Slice(report.ByAgreement, func(i, j int) bool {
		return report.ByAgreement[i].TotalSavings > report.ByAgreement[j].TotalSavings
	})

	for _, sa := range supplierMap {
		report.BySupplier = append(report.BySupplier, *sa)
	}
	sort.Slice(report.BySupplier, func(i, j int) bool {
		return report.BySupplier[i].TotalSavings > report.BySupplier[j].TotalSavings
	})

	for _, mp := range monthlyMap {
		report.MonthlyTrend = append(report.MonthlyTrend, *mp)
	}
	sort.Slice(report.MonthlyTrend, func(i, j int) bool {
		return report.MonthlyTrend[i].Period < report.MonthlyTrend[j].Period
	})

	for ag := range agreementFilterSet {
		report.TradeAgreements = append(report.TradeAgreements, ag)
	}
	sort.Strings(report.TradeAgreements)

	for c := range countryFilterSet {
		report.Countries = append(report.Countries, c)
	}
	sort.Strings(report.Countries)

	return report, nil
}

// ExportCEPASavingsCSV generates a formula-safe CSV report of all CEPA BOE savings rows (BCD + SWS only).
func (s *Service) ExportCEPASavingsCSV(filter models.CEPASavingsFilter) (string, error) {
	rep, err := s.GetCEPASavingsReport(filter)
	if err != nil {
		return "", err
	}

	headers := []string{
		"BE Number", "BE Date", "Port", "Invoice No", "Supplier", "Origin Country",
		"Trade Agreement", "COO Number", "COO Date", "Status", "CEPA Lines",
		"Assessable Value (INR)", "Standard BCD", "Standard SWS", "Standard BCD+SWS",
		"CEPA BCD", "CEPA SWS", "CEPA BCD+SWS",
		"BCD Saved", "SWS Saved", "Total CEPA Savings (BCD+SWS)",
	}
	records := make([][]string, 0, len(rep.BOERows))
	for _, r := range rep.BOERows {
		records = append(records, []string{
			r.BENumber,
			r.BEDate,
			r.Location,
			r.InvoiceNumber,
			r.SupplierName,
			r.CountryOfOrigin,
			r.TradeAgreement,
			r.CertificateOfOriginNo,
			r.CertificateOfOriginDate,
			r.Status,
			strconv.Itoa(r.CEPALineCount),
			fmt.Sprintf("%.2f", r.AssessableValue),
			fmt.Sprintf("%.2f", r.StandardBCD),
			fmt.Sprintf("%.2f", r.StandardSWS),
			fmt.Sprintf("%.2f", r.StandardTotalDuty),
			fmt.Sprintf("%.2f", r.CEPABCD),
			fmt.Sprintf("%.2f", r.CEPASWS),
			fmt.Sprintf("%.2f", r.CEPATotalDuty),
			fmt.Sprintf("%.2f", r.BCDSavings),
			fmt.Sprintf("%.2f", r.SWSSavings),
			fmt.Sprintf("%.2f", r.TotalSavings),
		})
	}
	return validation.EncodeCSV(headers, records)
}
