package expenses

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/services/security"
)

const gstinCharset = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// gstStateCodes maps canonical 2-digit Indian GST state codes to state/UT names,
// matching migration 0035_expense_conditions_and_provider_gst.sql.
var gstStateCodes = map[string]string{
	"01": "Jammu & Kashmir",
	"02": "Himachal Pradesh",
	"03": "Punjab",
	"04": "Chandigarh",
	"05": "Uttarakhand",
	"06": "Haryana",
	"07": "Delhi",
	"08": "Rajasthan",
	"09": "Uttar Pradesh",
	"10": "Bihar",
	"11": "Sikkim",
	"12": "Arunachal Pradesh",
	"13": "Nagaland",
	"14": "Manipur",
	"15": "Mizoram",
	"16": "Tripura",
	"17": "Meghalaya",
	"18": "Assam",
	"19": "West Bengal",
	"20": "Jharkhand",
	"21": "Odisha",
	"22": "Chhattisgarh",
	"23": "Madhya Pradesh",
	"24": "Gujarat",
	"25": "Daman & Diu",
	"26": "Dadra & Nagar Haveli and Daman & Diu",
	"27": "Maharashtra",
	"28": "Andhra Pradesh",
	"29": "Karnataka",
	"30": "Goa",
	"31": "Lakshadweep",
	"32": "Kerala",
	"33": "Tamil Nadu",
	"34": "Puducherry",
	"35": "Andaman & Nicobar Islands",
	"36": "Telangana",
	"37": "Andhra Pradesh",
	"38": "Ladakh",
	"97": "Other Territory",
	"99": "Centre Jurisdiction",
}

// StateFromGSTIN extracts the canonical Indian state/UT name from the 2-digit GSTIN prefix.
func StateFromGSTIN(gstin string) (string, bool) {
	clean := strings.ToUpper(strings.TrimSpace(gstin))
	if len(clean) < 2 {
		return "", false
	}
	st, ok := gstStateCodes[clean[:2]]
	return st, ok
}

// ValidateGSTINWithCheckDigit verifies the 15-character GSTIN format, state code, and mod-36 check digit.
func ValidateGSTINWithCheckDigit(gstin string) error {
	clean := strings.ToUpper(strings.TrimSpace(gstin))
	if !gstinPattern.MatchString(clean) {
		return errors.New("invalid GSTIN format (expected 15-character Indian GSTIN)")
	}
	if _, ok := gstStateCodes[clean[:2]]; !ok {
		return fmt.Errorf("invalid GSTIN state code %q", clean[:2])
	}

	sum := 0
	for i := 0; i < 14; i++ {
		code := strings.IndexByte(gstinCharset, clean[i])
		if code < 0 {
			return errors.New("invalid GSTIN character")
		}
		factor := 1
		if i%2 == 1 {
			factor = 2
		}
		prod := code * factor
		sum += (prod / 36) + (prod % 36)
	}
	expected := gstinCharset[(36-(sum%36))%36]
	if clean[14] != expected {
		return fmt.Errorf("invalid GSTIN check digit (expected %c, got %c)", expected, clean[14])
	}
	return nil
}

// NormalizeStateName strips whitespace and lowercases state names so "Tamilnadu" == "Tamil Nadu".
func NormalizeStateName(state string) string {
	var b strings.Builder
	b.Grow(len(state))
	for _, r := range strings.TrimSpace(state) {
		if !unicode.IsSpace(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// ResolveSupplyType determines the GST supply type ("intra", "inter", "unknown", "exempt", "overseas", or "rcm")
// from the provider's gst_treatment, company/provider GSTIN prefixes, and normalized state-name fallback.
func ResolveSupplyType(companyGSTIN, companyState, providerGSTIN, providerState, gstTreatment string) string {
	switch strings.ToUpper(strings.TrimSpace(gstTreatment)) {
	case "UNREGISTERED", "EXEMPT":
		return "exempt"
	case "OVERSEAS":
		return "overseas"
	case "RCM":
		return "rcm"
	}

	compClean := strings.ToUpper(strings.TrimSpace(companyGSTIN))
	provClean := strings.ToUpper(strings.TrimSpace(providerGSTIN))
	compStateFromCode, compHasCode := StateFromGSTIN(compClean)
	provStateFromCode, provHasCode := StateFromGSTIN(provClean)

	if compHasCode && provHasCode {
		if compClean[:2] == provClean[:2] {
			return "intra"
		}
		return "inter"
	}

	cState := companyState
	if strings.TrimSpace(cState) == "" && compHasCode {
		cState = compStateFromCode
	}
	pState := providerState
	if strings.TrimSpace(pState) == "" && provHasCode {
		pState = provStateFromCode
	}

	cNorm := NormalizeStateName(cState)
	pNorm := NormalizeStateName(pState)
	if cNorm != "" && pNorm != "" {
		if cNorm == pNorm {
			return "intra"
		}
		return "inter"
	}
	return "unknown"
}

// AdaptRatesForSupply adapts an expense type's default GST/TDS rates for the resolved supply type,
// resolving combined C+S+I overlaps and zeroing GST for exempt/overseas/rcm providers.
func AdaptRatesForSupply(et models.ExpenseType, supplyType string) (cgstBP, sgstBP, igstBP, tdsBP int64) {
	cgst := et.DefaultCGSTRateBP
	sgst := et.DefaultSGSTRateBP
	igst := et.DefaultIGSTRateBP
	tds := et.DefaultTDSRateBP

	total := cgst + sgst
	if igst > total {
		total = igst
	}

	switch supplyType {
	case "exempt", "overseas", "rcm":
		return 0, 0, 0, tds
	case "inter":
		return 0, 0, total, tds
	case "intra":
		if cgst > 0 && cgst == sgst && igst == 0 {
			return cgst, sgst, 0, tds
		}
		half := total / 2
		return half, total - half, 0, tds
	default:
		return cgst, sgst, igst, tds
	}
}

// ResolveLineTaxRates computes resolved GST/TDS basis-point rates and supply type for a single expense type and provider.
func ResolveLineTaxRates(et models.ExpenseType, sp models.ServiceProvider, companyGSTIN, companyState string) models.ResolvedTaxRates {
	supplyType := ResolveSupplyType(companyGSTIN, companyState, sp.GSTIN, sp.State, sp.GSTTreatment)
	cgst, sgst, igst, tds := AdaptRatesForSupply(et, supplyType)
	return models.ResolvedTaxRates{
		ExpenseTypeID: et.ID,
		CGSTRateBP:    cgst,
		SGSTRateBP:    sgst,
		IGSTRateBP:    igst,
		TDSRateBP:     tds,
		SupplyType:    supplyType,
	}
}

func (s *Service) getCompanyTaxIdentity() (string, string, error) {
	var gstin, state string
	err := s.db.QueryRow(`SELECT COALESCE(gstin,''), COALESCE(state,'') FROM company_profile ORDER BY created_at DESC LIMIT 1`).Scan(&gstin, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	return strings.TrimSpace(gstin), strings.TrimSpace(state), nil
}

// ResolveExpenseTaxDefaults is the canonical GST resolver RPC for the UI and expense entry flows.
func (s *Service) ResolveExpenseTaxDefaults(serviceProviderID string, expenseTypeIDs []string) (models.ExpenseTaxResolution, error) {
	if _, err := s.sec.RequirePermission(security.PermDataRead); err != nil {
		return models.ExpenseTaxResolution{}, err
	}

	var sp models.ServiceProvider
	if spID := strings.TrimSpace(serviceProviderID); spID != "" {
		loaded, err := s.getServiceProviderByID(spID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return models.ExpenseTaxResolution{}, fmt.Errorf("service provider %q not found", spID)
			}
			return models.ExpenseTaxResolution{}, err
		}
		sp = loaded
	}

	compGSTIN, compState, err := s.getCompanyTaxIdentity()
	if err != nil {
		return models.ExpenseTaxResolution{}, err
	}

	treatment := strings.ToUpper(strings.TrimSpace(sp.GSTTreatment))
	if treatment == "" {
		treatment = "AUTO"
	}
	supplyType := ResolveSupplyType(compGSTIN, compState, sp.GSTIN, sp.State, treatment)

	rates := make(map[string]models.ResolvedTaxRates, len(expenseTypeIDs))
	for _, rawID := range expenseTypeIDs {
		etID := strings.TrimSpace(rawID)
		if etID == "" {
			continue
		}
		if _, exists := rates[etID]; exists {
			continue
		}
		et, err := s.getExpenseTypeByID(etID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return models.ExpenseTaxResolution{}, fmt.Errorf("expense type %q not found", etID)
			}
			return models.ExpenseTaxResolution{}, err
		}
		rates[etID] = ResolveLineTaxRates(et, sp, compGSTIN, compState)
	}

	return models.ExpenseTaxResolution{
		ServiceProviderID: sp.ID,
		GSTTreatment:      treatment,
		SupplyType:        supplyType,
		CompanyGSTIN:      compGSTIN,
		CompanyState:      compState,
		ProviderGSTIN:     sp.GSTIN,
		ProviderState:     sp.State,
		Rates:             rates,
	}, nil
}
