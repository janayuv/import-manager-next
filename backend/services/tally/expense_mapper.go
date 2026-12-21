package tally

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/pkg/finance/money"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const (
	EntryKindExpenseBill     = "EXPENSE_BILL"
	EntryKindExpenseCHAReimb = "EXPENSE_CHA_REIMB"

	ExpensePurposeNew    = "NEW"
	ExpensePurposeSettle = "SETTLE"
	ExpensePurposeAdd    = "ADD"

	RefSourceAuto            = "AUTO"
	RefSourceInherit         = "INHERIT"
	RefSourceShipmentInvoice = "SHIPMENT_INVOICE"
	RefSourceVendorInvoice   = "VENDOR_INVOICE"

	DefaultVoucherDateToday         = "TODAY"
	DefaultVoucherDateVendorInvoice = "VENDOR_INVOICE"
	DefaultVoucherDateCHAInvoice    = "CHA_INVOICE"

	DefaultExpenseNarrationTemplate = "{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]"
)

var (
	reBracketClause = regexp.MustCompile(`\[([^\[\]]*)\]`)
	reToken         = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
	reMultiSpace    = regexp.MustCompile(`\s{2,}`)
)

// ExpenseMapperInput carries all source records, settings, mappings, cached ledger flags,
// live/local pending bill context, and optional operator overrides required to deterministically
// construct an EXPENSE_BILL or EXPENSE_CHA_REIMB TallyVoucherPreview.
type ExpenseMapperInput struct {
	CompanyID               string
	EntryKind               string // "EXPENSE_BILL" or "EXPENSE_CHA_REIMB"
	Invoice                 models.ExpenseInvoice
	Shipment                models.Shipment
	Supplier                models.Supplier
	BOE                     *models.BOEDetail
	ServiceProvider         models.ServiceProvider
	ClearingAgent           *models.ServiceProvider
	Settings                models.TallySettings
	ProviderMapping         models.TallyServiceProviderMapping
	ClearingAgentMapping    models.TallyServiceProviderMapping
	ExpenseTypeMappings     []models.TallyExpenseTypeMapping
	LedgerBillwise          map[string]bool
	NumberingMethod         string
	Today                   string // YYYY-MM-DD override for deterministic TODAY voucher date
	PendingPartyBills       []TallyPendingBill
	PartyBillsLoaded        bool
	PartyBillsOfflineReason string
	PendingCHABills         []TallyPendingBill
	CHABillsLoaded          bool
	HasLocalCHARefLog       bool
	HasLocalCHATDSRefLog    bool
	BillVoucherDate         string // optional normalized Bill voucher date for CHAVoucherDate < BillVoucherDate check
	VoucherDateOverride     string
	VoucherNumberOverride   string
	PrimaryRefNoOverride    string
	NarrationOverride       string
	PartyRefTypeOverride    string
	CHARefTypeOverride      string
	BillAllocationOverrides []models.TallyExpenseBillAllocOverride
}

// ExpenseNarrationData supplies token values for FormatExpenseNarration.
type ExpenseNarrationData struct {
	ExpenseLabels []string
	Supplier      string
	ShipInvRef    string
	BOERef        string
	BaseINR       int64
	GrossINR      int64
	TDSRate       float64
	TDSINR        int64
}

func withDefaultExpenseTallySettings(s models.TallySettings) models.TallySettings {
	s.ExpenseVoucherType = defaultIfEmpty(s.ExpenseVoucherType, "Expenses Journal")
	s.ExpenseCGSTLedger = defaultIfEmpty(s.ExpenseCGSTLedger, "CGST Receivable")
	s.ExpenseSGSTLedger = defaultIfEmpty(s.ExpenseSGSTLedger, "SGST Receivable")
	s.ExpenseIGSTLedger = defaultIfEmpty(s.ExpenseIGSTLedger, "IGST Receivable")
	s.ExpenseTDSLedger = defaultIfEmpty(s.ExpenseTDSLedger, "TDS - Contract")
	s.ExpenseRoundOffLedger = defaultIfEmpty(s.ExpenseRoundOffLedger, "Round Off")
	switch strings.ToUpper(strings.TrimSpace(s.ExpenseDefaultVoucherDate)) {
	case DefaultVoucherDateVendorInvoice:
		s.ExpenseDefaultVoucherDate = DefaultVoucherDateVendorInvoice
	case DefaultVoucherDateCHAInvoice:
		s.ExpenseDefaultVoucherDate = DefaultVoucherDateCHAInvoice
	default:
		s.ExpenseDefaultVoucherDate = DefaultVoucherDateToday
	}
	switch strings.ToUpper(strings.TrimSpace(s.ExpenseLineRefSource)) {
	case RefSourceShipmentInvoice:
		s.ExpenseLineRefSource = RefSourceShipmentInvoice
	case RefSourceVendorInvoice:
		s.ExpenseLineRefSource = RefSourceVendorInvoice
	default:
		s.ExpenseLineRefSource = RefSourceAuto
	}
	if strings.TrimSpace(s.ExpenseNarrationTemplate) == "" {
		s.ExpenseNarrationTemplate = DefaultExpenseNarrationTemplate
	}
	s.ExpenseGoLiveDate = strings.TrimSpace(s.ExpenseGoLiveDate)
	return s
}

// EvaluateExpenseEligibility checks whether an expense invoice meets §3.1 Tally entry prerequisites
// and returns (true, "Ready") or (false, badgeReason).
func EvaluateExpenseEligibility(inv models.ExpenseInvoice, chaDateValid bool) (bool, string) {
	curr := strings.ToUpper(strings.TrimSpace(inv.Currency))
	if curr == "" {
		curr = "INR"
	}
	if curr != "INR" {
		return false, "Non-INR Unsupported"
	}
	if len(inv.Lines) == 0 || inv.NetAmountPaise <= 0 {
		return false, "Invalid Amount"
	}
	if strings.TrimSpace(inv.InvoiceNo) == "" {
		return false, "Missing Invoice Date/No"
	}
	invNorm, err := validation.NormalizeDate(inv.InvoiceDate)
	if err != nil || invNorm == "" {
		return false, "Missing Invoice Date/No"
	}
	if inv.IsPaidByClearingAgent {
		if strings.TrimSpace(inv.ClearingAgentID) == "" ||
			strings.TrimSpace(inv.CHAReimburseInvoiceNo) == "" ||
			strings.TrimSpace(inv.CHAReimburseInvoiceDate) == "" ||
			!chaDateValid {
			return false, "Missing CHA Reimburse Info"
		}
		if chaNorm, chaErr := validation.NormalizeDate(inv.CHAReimburseInvoiceDate); chaErr != nil || chaNorm == "" {
			return false, "Missing CHA Reimburse Info"
		}
	}
	return true, "Ready"
}

// ResolveExpenseLineRefSource determines whether expense lines and header <REFERENCE> use
// SHIPMENT_INVOICE or VENDOR_INVOICE, honoring per-provider overrides and case-insensitive "Air" AUTO rules.
func ResolveExpenseLineRefSource(settingSource, providerOverride, shipmentMode string) string {
	switch strings.ToUpper(strings.TrimSpace(providerOverride)) {
	case RefSourceShipmentInvoice:
		return RefSourceShipmentInvoice
	case RefSourceVendorInvoice:
		return RefSourceVendorInvoice
	}
	switch strings.ToUpper(strings.TrimSpace(settingSource)) {
	case RefSourceShipmentInvoice:
		return RefSourceShipmentInvoice
	case RefSourceVendorInvoice:
		return RefSourceVendorInvoice
	default:
		if strings.EqualFold(strings.TrimSpace(shipmentMode), "Air") {
			return RefSourceVendorInvoice
		}
		return RefSourceShipmentInvoice
	}
}

// ResolveExpenseLedgerMapping resolves an expense type mapping for the given shipment mode
// (case-insensitive exact mode match first, falling back to shipment_mode == "").
func ResolveExpenseLedgerMapping(mappings []models.TallyExpenseTypeMapping, expenseTypeID, shipmentMode string) (models.TallyExpenseTypeMapping, bool) {
	targetType := strings.TrimSpace(expenseTypeID)
	if targetType == "" {
		return models.TallyExpenseTypeMapping{}, false
	}
	targetMode := strings.TrimSpace(shipmentMode)
	if targetMode != "" {
		for _, m := range mappings {
			if strings.TrimSpace(m.ExpenseTypeID) == targetType &&
				strings.EqualFold(strings.TrimSpace(m.ShipmentMode), targetMode) &&
				strings.TrimSpace(m.TallyExpenseLedger) != "" {
				return m, true
			}
		}
	}
	for _, m := range mappings {
		if strings.TrimSpace(m.ExpenseTypeID) == targetType &&
			strings.TrimSpace(m.ShipmentMode) == "" &&
			strings.TrimSpace(m.TallyExpenseLedger) != "" {
			return m, true
		}
	}
	return models.TallyExpenseTypeMapping{}, false
}

// FormatExpenseNarration expands template tokens, deduplicating ExpenseLabels and omitting any
// bracketed [...] clause whose tokens evaluate to empty or zero.
func FormatExpenseNarration(template string, data ExpenseNarrationData) string {
	tmpl := template
	if strings.TrimSpace(tmpl) == "" {
		tmpl = DefaultExpenseNarrationTemplate
	}

	tokens := buildNarrationTokens(data)

	expanded := reBracketClause.ReplaceAllStringFunc(tmpl, func(match string) string {
		inner := match[1 : len(match)-1]
		tokenMatches := reToken.FindAllStringSubmatch(inner, -1)
		for _, tm := range tokenMatches {
			val, ok := tokens[tm[1]]
			if !ok || val == "" {
				return ""
			}
		}
		return replaceTokens(inner, tokens)
	})

	expanded = replaceTokens(expanded, tokens)
	expanded = reMultiSpace.ReplaceAllString(expanded, " ")
	return strings.TrimSpace(expanded)
}

func buildNarrationTokens(data ExpenseNarrationData) map[string]string {
	uniqueLabels := deduplicateLabels(data.ExpenseLabels)
	baseStr := ""
	if data.BaseINR > 0 {
		baseStr = strconv.FormatInt(data.BaseINR, 10)
	}
	grossStr := ""
	if data.GrossINR > 0 {
		grossStr = strconv.FormatInt(data.GrossINR, 10)
	}
	tdsStr := ""
	if data.TDSINR > 0 {
		tdsStr = strconv.FormatInt(data.TDSINR, 10)
	}
	rateStr := ""
	if data.TDSRate > 0 {
		rounded := math.Round(data.TDSRate*100) / 100
		if rounded > 0 {
			rateStr = strconv.FormatFloat(rounded, 'f', -1, 64)
		}
	}
	return map[string]string{
		"ExpenseLabel": strings.Join(uniqueLabels, ", "),
		"Supplier":     strings.TrimSpace(data.Supplier),
		"ShipInvRef":   strings.TrimSpace(data.ShipInvRef),
		"BOERef":       strings.TrimSpace(data.BOERef),
		"BaseINR":      baseStr,
		"GrossINR":     grossStr,
		"TDSRate":      rateStr,
		"TDSINR":       tdsStr,
	}
}

func deduplicateLabels(labels []string) []string {
	seen := make(map[string]struct{}, len(labels))
	out := make([]string, 0, len(labels))
	for _, raw := range labels {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func replaceTokens(s string, tokens map[string]string) string {
	return reToken.ReplaceAllStringFunc(s, func(raw string) string {
		name := raw[1 : len(raw)-1]
		if val, ok := tokens[name]; ok {
			return val
		}
		return ""
	})
}

// ComputeExpenseSourceHash returns a canonical SHA-256 hex digest over immutable expense invoice
// and line values, excluding operator Preview overrides (VoucherDate, PrimaryRefNo, Narration).
func ComputeExpenseSourceHash(src models.TallyExpenseSourceInputs) string {
	currency := strings.ToUpper(strings.TrimSpace(src.Currency))
	if currency == "" {
		currency = "INR"
	}
	lines := make([]models.TallyExpenseSourceLine, len(src.Lines))
	for i, ln := range src.Lines {
		lines[i] = models.TallyExpenseSourceLine{
			ExpenseTypeID: strings.TrimSpace(ln.ExpenseTypeID),
			AmountPaise:   ln.AmountPaise,
			CGSTPaise:     ln.CGSTPaise,
			SGSTPaise:     ln.SGSTPaise,
			IGSTPaise:     ln.IGSTPaise,
			TDSPaise:      ln.TDSPaise,
		}
	}
	sort.Slice(lines, func(i, j int) bool {
		a, b := lines[i], lines[j]
		if a.ExpenseTypeID != b.ExpenseTypeID {
			return a.ExpenseTypeID < b.ExpenseTypeID
		}
		if a.AmountPaise != b.AmountPaise {
			return a.AmountPaise < b.AmountPaise
		}
		if a.CGSTPaise != b.CGSTPaise {
			return a.CGSTPaise < b.CGSTPaise
		}
		if a.SGSTPaise != b.SGSTPaise {
			return a.SGSTPaise < b.SGSTPaise
		}
		if a.IGSTPaise != b.IGSTPaise {
			return a.IGSTPaise < b.IGSTPaise
		}
		return a.TDSPaise < b.TDSPaise
	})

	normalized := models.TallyExpenseSourceInputs{
		ExpenseInvoiceID:      strings.TrimSpace(src.ExpenseInvoiceID),
		ServiceProviderID:     strings.TrimSpace(src.ServiceProviderID),
		ShipmentID:            strings.TrimSpace(src.ShipmentID),
		Currency:              currency,
		InvoiceNo:             strings.TrimSpace(src.InvoiceNo),
		NormalizedInvoiceDate: strings.TrimSpace(src.NormalizedInvoiceDate),
		IsPaidByClearingAgent: src.IsPaidByClearingAgent,
		ClearingAgentID:       strings.TrimSpace(src.ClearingAgentID),
		CHAReimburseInvoiceNo: strings.TrimSpace(src.CHAReimburseInvoiceNo),
		NormalizedCHADate:     strings.TrimSpace(src.NormalizedCHADate),
		RoundOffPaise:         src.RoundOffPaise,
		Lines:                 lines,
	}
	payload, _ := json.Marshal(normalized)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

type expenseComputedAmounts struct {
	lineAmountsINR []int64
	sumExpensesINR int64
	cgstINR        int64
	sgstINR        int64
	igstINR        int64
	tdsINR         int64
	roundOffINR    int64
	grossINR       int64
	netPartyINR    int64
	tdsBaseINR     int64
	tdsRatePct     float64
}

type expenseLedgerGroup struct {
	ledger      string
	amountINR   int64
	isBillwise  bool
	allocations []models.TallyVoucherBillAllocation
}

// BuildExpenseVoucherPreview constructs a deterministic whole-INR Accounting-mode TallyVoucherPreview
// for EntryKindExpenseBill ("EXPENSE_BILL") or EntryKindExpenseCHAReimb ("EXPENSE_CHA_REIMB").
func BuildExpenseVoucherPreview(input ExpenseMapperInput) (models.TallyVoucherPreview, error) {
	entryKind := strings.ToUpper(strings.TrimSpace(input.EntryKind))
	if entryKind != EntryKindExpenseBill && entryKind != EntryKindExpenseCHAReimb {
		return models.TallyVoucherPreview{}, fmt.Errorf("invalid expense tally entry kind %q", input.EntryKind)
	}

	invDateNorm, chaDateNorm, err := validateExpenseMapperInputs(input, entryKind)
	if err != nil {
		return models.TallyVoucherPreview{}, err
	}

	settings := withDefaultTallySettings(input.Settings)
	amounts, err := computeExpenseWholeINR(input.Invoice)
	if err != nil {
		return models.TallyVoucherPreview{}, err
	}

	voucherDateNorm, dateWarnings, err := resolveExpenseVoucherDate(settings, entryKind, invDateNorm, chaDateNorm, input.Today, input.VoucherDateOverride, input.BillVoucherDate)
	if err != nil {
		return models.TallyVoucherPreview{}, err
	}
	warnings := append([]string(nil), dateWarnings...)

	if input.Invoice.TotalAmountPaise > 0 {
		dbRoundedGross := money.RoundNearestRupee(input.Invoice.TotalAmountPaise) / 100
		if amounts.grossINR != dbRoundedGross {
			warnings = append(warnings, fmt.Sprintf(
				"Whole-INR rounding alignment: sum of rounded voucher lines (₹%d) differs from stored invoice total (₹%d)",
				amounts.grossINR, dbRoundedGross,
			))
		}
	}

	vendorInvNo := strings.TrimSpace(input.Invoice.InvoiceNo)
	vendorRef := fmt.Sprintf("%s/%s", vendorInvNo, formatDDMMYY(invDateNorm))
	vendorTDSRef := vendorRef + "/TDS"

	shipRef, shipMissingWarn := buildShipmentRef(input.Shipment, vendorRef)
	if shipMissingWarn != "" {
		warnings = append(warnings, shipMissingWarn)
	}

	boeRef, boeNumber, beDateNorm, portCode, boeID, boeMissingWarn := buildExpenseBOEInfo(input.BOE)
	if boeMissingWarn != "" {
		warnings = append(warnings, boeMissingWarn)
	}

	refSource := ResolveExpenseLineRefSource(settings.ExpenseLineRefSource, input.ProviderMapping.LineRefSource, input.Shipment.ShipmentMode)
	expenseLineRef := shipRef
	if refSource == RefSourceVendorInvoice {
		expenseLineRef = vendorRef
	}

	defaultPrimaryRef := expenseLineRef
	if entryKind == EntryKindExpenseCHAReimb {
		defaultPrimaryRef = vendorTDSRef
	}
	primaryRefNo := defaultPrimaryRef
	if ov := strings.TrimSpace(input.PrimaryRefNoOverride); ov != "" {
		primaryRefNo = ov
	}

	providerLedger := strings.TrimSpace(input.ProviderMapping.TallyLedgerName)
	if providerLedger == "" {
		warnings = append(warnings, "Service provider ledger is not mapped in Tally Name Mapping")
	}

	narrationLabels, mappingWarnings := collectExpenseNarrationLabels(input.Invoice.Lines, input.ExpenseTypeMappings, input.Shipment.ShipmentMode)
	if entryKind == EntryKindExpenseBill {
		warnings = append(warnings, mappingWarnings...)
	}

	narrationTmpl := settings.ExpenseNarrationTemplate
	if customTmpl := strings.TrimSpace(input.ProviderMapping.NarrationTemplate); customTmpl != "" {
		narrationTmpl = customTmpl
	}
	narration := strings.TrimSpace(input.NarrationOverride)
	if narration == "" {
		narration = FormatExpenseNarration(narrationTmpl, ExpenseNarrationData{
			ExpenseLabels: narrationLabels,
			Supplier:      resolveSupplierDisplay(input.Supplier, input.Shipment.SupplierName),
			ShipInvRef:    shipRef,
			BOERef:        boeRef,
			BaseINR:       amounts.tdsBaseINR,
			GrossINR:      amounts.grossINR,
			TDSRate:       amounts.tdsRatePct,
			TDSINR:        amounts.tdsINR,
		})
	}

	srcInputs := buildExpenseSourceInputs(input.Invoice, invDateNorm, chaDateNorm)
	sourceHash := ComputeExpenseSourceHash(srcInputs)

	remoteID := buildExpenseRemoteID(input.CompanyID, input.Invoice.ID, entryKind)

	var (
		lines           []models.TallyVoucherLine
		partyLedgerName string
		headerRefType   string
		autoRefReason   string
		totalAmountINR  int64
	)

	if entryKind == EntryKindExpenseBill {
		var partyWarn string
		lines, headerRefType, autoRefReason, partyWarn, err = buildExpenseBillLines(
			input, settings, amounts, vendorRef, vendorTDSRef, expenseLineRef, providerLedger,
		)
		if err != nil {
			return models.TallyVoucherPreview{}, err
		}
		if partyWarn != "" {
			warnings = append(warnings, partyWarn)
		}
		partyLedgerName = providerLedger
		totalAmountINR = amounts.grossINR
	} else {
		chaInvNo := strings.TrimSpace(input.Invoice.CHAReimburseInvoiceNo)
		chaRef := fmt.Sprintf("%s/%s", chaInvNo, formatDDMMYY(chaDateNorm))
		chaTDSRef := chaRef + "/TDS"
		chaLedger := strings.TrimSpace(input.ClearingAgentMapping.TallyLedgerName)
		if chaLedger == "" {
			warnings = append(warnings, "Clearing agent ledger is not mapped in Tally Name Mapping")
		}
		lines, headerRefType, autoRefReason, err = buildExpenseCHALines(
			input, amounts, vendorRef, vendorTDSRef, chaRef, chaTDSRef, providerLedger, chaLedger,
		)
		if err != nil {
			return models.TallyVoucherPreview{}, err
		}
		partyLedgerName = chaLedger
		totalAmountINR = amounts.netPartyINR
	}

	if len(input.BillAllocationOverrides) > 0 {
		var ovErr error
		lines, ovErr = applyBillAllocationOverrides(lines, input.BillAllocationOverrides, entryKind)
		if ovErr != nil {
			return models.TallyVoucherPreview{}, ovErr
		}
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].IsPartyLedger && lines[i].RefType != "" {
				headerRefType = lines[i].RefType
				break
			}
		}
	}

	totalDrINR, totalCrINR := sumLineDrCr(lines)
	shipmentID := strings.TrimSpace(input.Invoice.ShipmentID)
	if shipmentID == "" {
		shipmentID = strings.TrimSpace(input.Shipment.ID)
	}

	return models.TallyVoucherPreview{
		EntryKind:               entryKind,
		ShipmentID:              shipmentID,
		ExpenseInvoiceID:        strings.TrimSpace(input.Invoice.ID),
		BOEID:                   boeID,
		VoucherType:             settings.ExpenseVoucherType,
		NumberingMethod:         strings.TrimSpace(input.NumberingMethod),
		VoucherNumber:           strings.TrimSpace(input.VoucherNumberOverride),
		VoucherDate:             voucherDateNorm,
		ReferenceDateNormalized: voucherDateNorm,
		PrimaryRefNo:            primaryRefNo,
		BOERefNo:                boeRef,
		RefType:                 headerRefType,
		AutoRefReason:           autoRefReason,
		PartyLedgerName:         partyLedgerName,
		InvoiceNumber:           vendorInvNo,
		InvoiceDateNormalized:   invDateNorm,
		BENumber:                boeNumber,
		BEDateNormalized:        beDateNorm,
		PortCode:                portCode,
		TotalAmountINR:          totalAmountINR,
		TotalDrINR:              totalDrINR,
		TotalCrINR:              totalCrINR,
		Narration:               narration,
		RemoteID:                remoteID,
		SourceHash:              sourceHash,
		ExpenseSourceInputs:     &srcInputs,
		Lines:                   lines,
		Warnings:                warnings,
	}, nil
}

func validateExpenseMapperInputs(input ExpenseMapperInput, entryKind string) (invDateNorm, chaDateNorm string, err error) {
	curr := strings.ToUpper(strings.TrimSpace(input.Invoice.Currency))
	if curr != "" && curr != "INR" {
		return "", "", fmt.Errorf("non-INR expense currency %q is unsupported", input.Invoice.Currency)
	}
	if len(input.Invoice.Lines) == 0 {
		return "", "", fmt.Errorf("expense invoice must have at least one line")
	}
	if strings.TrimSpace(input.Invoice.InvoiceNo) == "" {
		return "", "", fmt.Errorf("vendor invoice number is required")
	}
	invDateNorm, err = normalizeRequiredDate("vendor invoice date", input.Invoice.InvoiceDate)
	if err != nil {
		return "", "", err
	}
	for i, ln := range input.Invoice.Lines {
		if ln.AmountPaise < 0 || ln.CGSTPaise < 0 || ln.SGSTPaise < 0 || ln.IGSTPaise < 0 || ln.TDSPaise < 0 {
			return "", "", fmt.Errorf("expense line %d cannot contain negative amounts", i+1)
		}
	}
	if input.Invoice.IsPaidByClearingAgent {
		if strings.TrimSpace(input.Invoice.CHAReimburseInvoiceDate) != "" {
			chaDateNorm, err = normalizeRequiredDate("CHA reimburse invoice date", input.Invoice.CHAReimburseInvoiceDate)
			if err != nil && entryKind == EntryKindExpenseCHAReimb {
				return "", "", err
			}
			if err != nil {
				chaDateNorm = ""
			}
		}
	}
	if entryKind == EntryKindExpenseCHAReimb {
		if !input.Invoice.IsPaidByClearingAgent {
			return "", "", fmt.Errorf("expense invoice is not paid by a clearing agent")
		}
		if strings.TrimSpace(input.Invoice.ClearingAgentID) == "" {
			return "", "", fmt.Errorf("clearing agent ID is required for CHA reimbursement")
		}
		if strings.TrimSpace(input.Invoice.CHAReimburseInvoiceNo) == "" {
			return "", "", fmt.Errorf("CHA reimburse invoice number is required")
		}
		chaDateNorm, err = normalizeRequiredDate("CHA reimburse invoice date", input.Invoice.CHAReimburseInvoiceDate)
		if err != nil {
			return "", "", err
		}
	}
	return invDateNorm, chaDateNorm, nil
}

func computeExpenseWholeINR(inv models.ExpenseInvoice) (expenseComputedAmounts, error) {
	lineINRs := make([]int64, len(inv.Lines))
	var sumExpensesINR, sumCGSTPaise, sumSGSTPaise, sumIGSTPaise, sumTDSPaise int64
	var tdsApplicableBaseINR, tdsBasePaise int64
	distinctTDSRates := make(map[int64]struct{})

	for i, ln := range inv.Lines {
		amtINR := money.RoundNearestRupee(ln.AmountPaise) / 100
		lineINRs[i] = amtINR
		sumExpensesINR += amtINR
		sumCGSTPaise += ln.CGSTPaise
		sumSGSTPaise += ln.SGSTPaise
		sumIGSTPaise += ln.IGSTPaise
		sumTDSPaise += ln.TDSPaise
		if ln.TDSPaise > 0 {
			tdsApplicableBaseINR += amtINR
			tdsBasePaise += ln.AmountPaise
			if ln.TDSRateBP > 0 {
				distinctTDSRates[ln.TDSRateBP] = struct{}{}
			}
		}
	}

	cgstINR := money.RoundNearestRupee(sumCGSTPaise) / 100
	sgstINR := money.RoundNearestRupee(sumSGSTPaise) / 100
	igstINR := money.RoundNearestRupee(sumIGSTPaise) / 100
	tdsINR := money.RoundNearestRupee(sumTDSPaise) / 100
	roundOffINR := money.RoundNearestRupee(inv.RoundOffPaise) / 100

	grossINR := sumExpensesINR + cgstINR + sgstINR + igstINR + roundOffINR
	netPartyINR := grossINR - tdsINR
	if grossINR <= 0 || tdsINR < 0 || netPartyINR <= 0 {
		return expenseComputedAmounts{}, fmt.Errorf(
			"expense voucher totals must be positive (Gross=%d, TDS=%d, Net=%d)",
			grossINR, tdsINR, netPartyINR,
		)
	}

	tdsBaseINR := sumExpensesINR
	if tdsINR > 0 && tdsApplicableBaseINR > 0 {
		tdsBaseINR = tdsApplicableBaseINR
	}

	var tdsRatePct float64
	if tdsINR > 0 {
		if len(distinctTDSRates) == 1 {
			for bp := range distinctTDSRates {
				tdsRatePct = float64(bp) / 100.0
			}
		} else if tdsBasePaise > 0 {
			tdsRatePct = math.Round(float64(sumTDSPaise)*10000.0/float64(tdsBasePaise)) / 100.0
		}
	}

	return expenseComputedAmounts{
		lineAmountsINR: lineINRs,
		sumExpensesINR: sumExpensesINR,
		cgstINR:        cgstINR,
		sgstINR:        sgstINR,
		igstINR:        igstINR,
		tdsINR:         tdsINR,
		roundOffINR:    roundOffINR,
		grossINR:       grossINR,
		netPartyINR:    netPartyINR,
		tdsBaseINR:     tdsBaseINR,
		tdsRatePct:     tdsRatePct,
	}, nil
}

func resolveExpenseVoucherDate(
	settings models.TallySettings,
	entryKind, invDateNorm, chaDateNorm, todayRaw, override, billVoucherDate string,
) (string, []string, error) {
	var vDate string
	if ov := strings.TrimSpace(override); ov != "" {
		norm, err := normalizeRequiredDate("voucher date", ov)
		if err != nil {
			return "", nil, err
		}
		vDate = norm
	} else {
		switch settings.ExpenseDefaultVoucherDate {
		case DefaultVoucherDateVendorInvoice:
			vDate = invDateNorm
		case DefaultVoucherDateCHAInvoice:
			if chaDateNorm != "" {
				vDate = chaDateNorm
			} else {
				vDate = invDateNorm
			}
		default:
			if tTrim := strings.TrimSpace(todayRaw); tTrim != "" {
				norm, err := normalizeRequiredDate("today date", tTrim)
				if err != nil {
					return "", nil, err
				}
				vDate = norm
			} else {
				vDate = time.Now().Format("2006-01-02")
			}
		}
	}

	var warnings []string
	if vDate < invDateNorm {
		warnings = append(warnings, fmt.Sprintf("Voucher date (%s) is earlier than vendor invoice date (%s)", vDate, invDateNorm))
	}
	if entryKind == EntryKindExpenseCHAReimb && chaDateNorm != "" && vDate < chaDateNorm {
		warnings = append(warnings, fmt.Sprintf("CHA voucher date (%s) is earlier than CHA reimburse invoice date (%s)", vDate, chaDateNorm))
	}
	if entryKind == EntryKindExpenseCHAReimb && strings.TrimSpace(billVoucherDate) != "" {
		if billNorm, err := validation.NormalizeDate(billVoucherDate); err == nil && billNorm != "" && vDate < billNorm {
			warnings = append(warnings, fmt.Sprintf("CHA voucher date (%s) is earlier than Expense Bill voucher date (%s)", vDate, billNorm))
		}
	}
	return vDate, warnings, nil
}

func buildShipmentRef(sh models.Shipment, fallback string) (string, string) {
	invNo := strings.TrimSpace(sh.InvoiceNumber)
	if invNo == "" {
		return fallback, "Shipment invoice number missing; falling back to vendor reference"
	}
	dateNorm, err := validation.NormalizeDate(sh.InvoiceDate)
	if err != nil || dateNorm == "" {
		return fallback, "Shipment invoice date missing or invalid; falling back to vendor reference"
	}
	return fmt.Sprintf("%s/%s", invNo, formatDDMMYY(dateNorm)), ""
}

func buildExpenseBOEInfo(boe *models.BOEDetail) (boeRef, beNo, beDateNorm, portCode, boeID, warn string) {
	if boe == nil || strings.TrimSpace(boe.BENumber) == "" {
		return "", "", "", "", "", "Shipment has no linked BOE — BOE No omitted from narration"
	}
	beNo = strings.TrimSpace(boe.BENumber)
	boeID = strings.TrimSpace(boe.ID)
	portCode = strings.TrimSpace(boe.Location)
	norm, err := validation.NormalizeDate(boe.BEDate)
	if err != nil || norm == "" {
		return "", beNo, "", portCode, boeID, "Linked BOE date missing or invalid — BOE No omitted from narration"
	}
	beDateNorm = norm
	boeRef = fmt.Sprintf("%s/%s", beNo, formatDDMMYY(beDateNorm))
	return boeRef, beNo, beDateNorm, portCode, boeID, ""
}

func collectExpenseNarrationLabels(
	lines []models.ExpenseLine,
	mappings []models.TallyExpenseTypeMapping,
	shipmentMode string,
) ([]string, []string) {
	labels := make([]string, 0, len(lines))
	var warnings []string
	seenUnmapped := make(map[string]struct{})

	for _, ln := range lines {
		m, ok := ResolveExpenseLedgerMapping(mappings, ln.ExpenseTypeID, shipmentMode)
		if !ok {
			if _, seen := seenUnmapped[ln.ExpenseTypeID]; !seen {
				seenUnmapped[ln.ExpenseTypeID] = struct{}{}
				name := firstNonEmpty(ln.ExpenseTypeName, ln.ExpenseTypeID)
				warnings = append(warnings, fmt.Sprintf("Expense type %q (mode %q) is not mapped to a Tally ledger", name, strings.TrimSpace(shipmentMode)))
			}
			if fallback := strings.TrimSpace(ln.ExpenseTypeName); fallback != "" {
				labels = append(labels, fallback)
			}
			continue
		}
		if lbl := strings.TrimSpace(m.NarrationLabel); lbl != "" {
			labels = append(labels, lbl)
		} else {
			labels = append(labels, strings.TrimSpace(m.TallyExpenseLedger))
		}
	}
	return labels, warnings
}

func buildExpenseBillLines(
	input ExpenseMapperInput,
	settings models.TallySettings,
	amounts expenseComputedAmounts,
	vendorRef, vendorTDSRef, expenseLineRef, providerLedger string,
) ([]models.TallyVoucherLine, string, string, string, error) {
	groups := make([]*expenseLedgerGroup, 0, len(input.Invoice.Lines))
	groupIdx := make(map[string]int, len(input.Invoice.Lines))

	for i, ln := range input.Invoice.Lines {
		amtINR := amounts.lineAmountsINR[i]
		if amtINR <= 0 {
			continue
		}
		m, ok := ResolveExpenseLedgerMapping(input.ExpenseTypeMappings, ln.ExpenseTypeID, input.Shipment.ShipmentMode)
		ledger := ""
		key := "__unmapped__:" + strings.TrimSpace(ln.ExpenseTypeID)
		if ok {
			ledger = strings.TrimSpace(m.TallyExpenseLedger)
			key = strings.ToLower(ledger)
		}

		isBillwise := false
		if ledger != "" {
			isBillwise = resolveLedgerBillwise(input.LedgerBillwise, ledger, true)
		}

		idx, exists := groupIdx[key]
		if !exists {
			grp := &expenseLedgerGroup{
				ledger:     ledger,
				isBillwise: isBillwise,
			}
			groupIdx[key] = len(groups)
			groups = append(groups, grp)
			idx = len(groups) - 1
		}
		grp := groups[idx]
		grp.amountINR += amtINR
		if grp.isBillwise {
			grp.allocations = mergeBillAllocation(grp.allocations, models.TallyVoucherBillAllocation{
				RefNo:     expenseLineRef,
				RefType:   "New Ref",
				Purpose:   ExpensePurposeNew,
				DrCr:      "Dr",
				AmountINR: amtINR,
			})
		}
	}

	lines := make([]models.TallyVoucherLine, 0, len(groups)+6)
	for _, grp := range groups {
		line := models.TallyVoucherLine{
			Ledger:          grp.ledger,
			DrCr:            "Dr",
			AmountINR:       grp.amountINR,
			AmountLabel:     strconv.FormatInt(grp.amountINR, 10),
			IsBillwiseOn:    grp.isBillwise,
			BillAllocations: grp.allocations,
		}
		if grp.isBillwise && len(grp.allocations) > 0 {
			line.RefNo = grp.allocations[0].RefNo
			line.RefType = grp.allocations[0].RefType
			line.Purpose = grp.allocations[0].Purpose
		}
		lines = append(lines, line)
	}

	// GST Input lines (Dr, summed per head, single merged New Ref on VendorRef when billwise ON)
	gstHeads := []struct {
		ledger string
		amount int64
	}{
		{settings.ExpenseCGSTLedger, amounts.cgstINR},
		{settings.ExpenseSGSTLedger, amounts.sgstINR},
		{settings.ExpenseIGSTLedger, amounts.igstINR},
	}
	for _, gst := range gstHeads {
		if gst.amount <= 0 {
			continue
		}
		ledger := strings.TrimSpace(gst.ledger)
		isBillwise := resolveLedgerBillwise(input.LedgerBillwise, ledger, true)
		line := models.TallyVoucherLine{
			Ledger:       ledger,
			DrCr:         "Dr",
			AmountINR:    gst.amount,
			AmountLabel:  strconv.FormatInt(gst.amount, 10),
			IsBillwiseOn: isBillwise,
		}
		if isBillwise {
			line.RefNo = vendorRef
			line.RefType = "New Ref"
			line.Purpose = ExpensePurposeNew
			line.BillAllocations = []models.TallyVoucherBillAllocation{{
				RefNo:     vendorRef,
				RefType:   "New Ref",
				Purpose:   ExpensePurposeNew,
				DrCr:      "Dr",
				AmountINR: gst.amount,
			}}
		}
		lines = append(lines, line)
	}

	// Optional signed Round-Off line (omitted if 0)
	if amounts.roundOffINR != 0 {
		drCr := "Dr"
		amt := amounts.roundOffINR
		if amounts.roundOffINR < 0 {
			drCr = "Cr"
			amt = -amounts.roundOffINR
		}
		lines = append(lines, models.TallyVoucherLine{
			Ledger:       strings.TrimSpace(settings.ExpenseRoundOffLedger),
			DrCr:         drCr,
			AmountINR:    amt,
			AmountLabel:  strconv.FormatInt(amt, 10),
			IsBillwiseOn: resolveLedgerBillwise(input.LedgerBillwise, settings.ExpenseRoundOffLedger, false),
		})
	}

	// TDS line (Cr, omitted if 0; Billwise=0)
	if amounts.tdsINR > 0 {
		tdsLedger := strings.TrimSpace(input.ProviderMapping.TDSLedger)
		if tdsLedger == "" {
			tdsLedger = strings.TrimSpace(settings.ExpenseTDSLedger)
		}
		lines = append(lines, models.TallyVoucherLine{
			Ledger:       tdsLedger,
			DrCr:         "Cr",
			AmountINR:    amounts.tdsINR,
			AmountLabel:  strconv.FormatInt(amounts.tdsINR, 10),
			IsBillwiseOn: false,
		})
	}

	// Service Provider Party line (Cr Net = GrossINR - TDSINR)
	partyRefType, partyPurpose, autoReason, partyWarn, err := resolvePartyAutoRefType(input, vendorRef)
	if err != nil {
		return nil, "", "", "", err
	}
	partyBillwise := resolveLedgerBillwise(input.LedgerBillwise, providerLedger, true)
	if !partyBillwise || strings.TrimSpace(providerLedger) == "" {
		partyWarn = ""
	}
	partyLine := models.TallyVoucherLine{
		Ledger:        providerLedger,
		RefNo:         vendorRef,
		RefType:       partyRefType,
		Purpose:       partyPurpose,
		DrCr:          "Cr",
		AmountINR:     amounts.netPartyINR,
		AmountLabel:   strconv.FormatInt(amounts.netPartyINR, 10),
		IsBillwiseOn:  partyBillwise,
		IsPartyLedger: true,
	}
	if partyBillwise {
		partyLine.BillAllocations = buildNetTDSBillAllocations(
			vendorRef, partyRefType, partyPurpose, "Cr", amounts.grossINR,
			vendorTDSRef, partyRefType, partyPurpose, "Dr", amounts.tdsINR,
		)
	}
	lines = append(lines, partyLine)

	return lines, partyRefType, autoReason, partyWarn, nil
}

func buildExpenseCHALines(
	input ExpenseMapperInput,
	amounts expenseComputedAmounts,
	vendorRef, vendorTDSRef, chaRef, chaTDSRef, providerLedger, chaLedger string,
) ([]models.TallyVoucherLine, string, string, error) {
	vendorBillwise := resolveLedgerBillwise(input.LedgerBillwise, providerLedger, true)
	vendorLine := models.TallyVoucherLine{
		Ledger:        providerLedger,
		RefNo:         vendorRef,
		RefType:       "Agst Ref",
		Purpose:       ExpensePurposeSettle,
		DrCr:          "Dr",
		AmountINR:     amounts.netPartyINR,
		AmountLabel:   strconv.FormatInt(amounts.netPartyINR, 10),
		IsBillwiseOn:  vendorBillwise,
		IsPartyLedger: false,
	}
	if vendorBillwise {
		vendorLine.BillAllocations = buildNetTDSBillAllocations(
			vendorRef, "Agst Ref", ExpensePurposeSettle, "Dr", amounts.grossINR,
			vendorTDSRef, "Agst Ref", ExpensePurposeSettle, "Cr", amounts.tdsINR,
		)
	}

	chaRefType, chaPurpose, chaTDSRefType, chaTDSPurpose, autoReason, err := resolveCHAAutoRefTypes(input, chaRef, chaTDSRef)
	if err != nil {
		return nil, "", "", err
	}
	chaBillwise := resolveLedgerBillwise(input.LedgerBillwise, chaLedger, true)
	chaLine := models.TallyVoucherLine{
		Ledger:        chaLedger,
		RefNo:         chaRef,
		RefType:       chaRefType,
		Purpose:       chaPurpose,
		DrCr:          "Cr",
		AmountINR:     amounts.netPartyINR,
		AmountLabel:   strconv.FormatInt(amounts.netPartyINR, 10),
		IsBillwiseOn:  chaBillwise,
		IsPartyLedger: true,
	}
	if chaBillwise {
		chaLine.BillAllocations = buildNetTDSBillAllocations(
			chaRef, chaRefType, chaPurpose, "Cr", amounts.grossINR,
			chaTDSRef, chaTDSRefType, chaTDSPurpose, "Dr", amounts.tdsINR,
		)
	}

	return []models.TallyVoucherLine{vendorLine, chaLine}, chaRefType, autoReason, nil
}

func buildNetTDSBillAllocations(
	grossRef, grossRefType, grossPurpose, grossDrCr string, grossINR int64,
	tdsRef, tdsRefType, tdsPurpose, tdsDrCr string, tdsINR int64,
) []models.TallyVoucherBillAllocation {
	allocs := []models.TallyVoucherBillAllocation{{
		RefNo:     grossRef,
		RefType:   grossRefType,
		Purpose:   grossPurpose,
		DrCr:      grossDrCr,
		AmountINR: grossINR,
	}}
	if tdsINR > 0 {
		allocs = append(allocs, models.TallyVoucherBillAllocation{
			RefNo:     tdsRef,
			RefType:   tdsRefType,
			Purpose:   tdsPurpose,
			DrCr:      tdsDrCr,
			AmountINR: tdsINR,
		})
	}
	return allocs
}

func resolvePartyAutoRefType(input ExpenseMapperInput, vendorRef string) (refType, purpose, reason, warning string, err error) {
	if ov := strings.TrimSpace(input.PartyRefTypeOverride); ov != "" {
		norm := normalizeRefType(ov, "")
		if norm == "" {
			return "", "", "", "", fmt.Errorf("invalid partyRefTypeOverride %q (allowed: New Ref, Agst Ref)", ov)
		}
		if norm == "Agst Ref" {
			return "Agst Ref", ExpensePurposeSettle, "Operator override -> Agst Ref", "", nil
		}
		return "New Ref", ExpensePurposeNew, "Operator override -> New Ref", "", nil
	}

	billsLoaded := input.PartyBillsLoaded || len(input.PendingPartyBills) > 0
	if !billsLoaded {
		if offlineReason := strings.TrimSpace(input.PartyBillsOfflineReason); offlineReason != "" {
			return "New Ref", ExpensePurposeNew,
				fmt.Sprintf("Offline preview (%s) -> New Ref", offlineReason),
				fmt.Sprintf("Tally live bill check unavailable (%s) — defaulting to New Ref. Check the vendor ledger for advances against this ref.", offlineReason),
				nil
		}
		return "New Ref", ExpensePurposeNew,
			"Offline preview (Tally not connected) -> New Ref",
			"Tally Prime is offline — defaulting to New Ref. Check the vendor ledger for advances against this ref.",
			nil
	}

	for _, b := range input.PendingPartyBills {
		if strings.EqualFold(strings.TrimSpace(b.Name), vendorRef) && b.IsDebit {
			return "Agst Ref", ExpensePurposeSettle, fmt.Sprintf("%s has pending Dr advance (₹%d) in Tally -> Agst Ref", vendorRef, b.PendingRupees), "", nil
		}
	}
	return "New Ref", ExpensePurposeNew, fmt.Sprintf("No pending Dr advance for %s in Tally -> New Ref", vendorRef), "", nil
}

func resolveCHAAutoRefTypes(input ExpenseMapperInput, chaRef, chaTDSRef string) (mainRefType, mainPurpose, tdsRefType, tdsPurpose, reason string, err error) {
	if ov := strings.TrimSpace(input.CHARefTypeOverride); ov != "" {
		norm := normalizeRefType(ov, "")
		if norm == "" {
			return "", "", "", "", "", fmt.Errorf("invalid chaRefTypeOverride %q (allowed: New Ref, Agst Ref)", ov)
		}
		if norm == "Agst Ref" {
			return "Agst Ref", ExpensePurposeAdd, "Agst Ref", ExpensePurposeAdd, "Operator override -> Agst Ref (ADD)", nil
		}
		return "New Ref", ExpensePurposeNew, "New Ref", ExpensePurposeNew, "Operator override -> New Ref", nil
	}

	billsLoaded := input.CHABillsLoaded || len(input.PendingCHABills) > 0
	if billsLoaded {
		var mainBill *TallyPendingBill
		var tdsBill *TallyPendingBill
		for i := range input.PendingCHABills {
			b := &input.PendingCHABills[i]
			if mainBill == nil && strings.EqualFold(strings.TrimSpace(b.Name), chaRef) {
				mainBill = b
			}
			if tdsBill == nil && strings.EqualFold(strings.TrimSpace(b.Name), chaTDSRef) {
				tdsBill = b
			}
		}
		if mainBill != nil {
			mainRefType = "Agst Ref"
			mainPurpose = ExpensePurposeAdd
			side := "Cr"
			if mainBill.IsDebit {
				side = "Dr"
			}
			reason = fmt.Sprintf("%s already exists in Tally (₹%d %s pending) -> Agst Ref", chaRef, mainBill.PendingRupees, side)
		} else {
			mainRefType = "New Ref"
			mainPurpose = ExpensePurposeNew
			reason = fmt.Sprintf("%s not found in Tally -> New Ref", chaRef)
		}
		if tdsBill != nil {
			tdsRefType = "Agst Ref"
			tdsPurpose = ExpensePurposeAdd
		} else {
			tdsRefType = "New Ref"
			tdsPurpose = ExpensePurposeNew
		}
		return mainRefType, mainPurpose, tdsRefType, tdsPurpose, reason, nil
	}

	if input.HasLocalCHARefLog {
		mainRefType = "Agst Ref"
		mainPurpose = ExpensePurposeAdd
		reason = fmt.Sprintf("%s exists in local expense logs -> Agst Ref", chaRef)
	} else {
		mainRefType = "New Ref"
		mainPurpose = ExpensePurposeNew
		reason = fmt.Sprintf("%s not found in local expense logs -> New Ref", chaRef)
	}
	if input.HasLocalCHATDSRefLog {
		tdsRefType = "Agst Ref"
		tdsPurpose = ExpensePurposeAdd
	} else {
		tdsRefType = "New Ref"
		tdsPurpose = ExpensePurposeNew
	}
	return mainRefType, mainPurpose, tdsRefType, tdsPurpose, reason, nil
}

func applyBillAllocationOverrides(
	lines []models.TallyVoucherLine,
	overrides []models.TallyExpenseBillAllocOverride,
	entryKind string,
) ([]models.TallyVoucherLine, error) {
	for _, ov := range overrides {
		normRefType := normalizeRefType(ov.RefType, "")
		if normRefType == "" {
			return nil, fmt.Errorf("invalid bill allocation refType %q (allowed: New Ref, Agst Ref)", ov.RefType)
		}
		targetLedger := strings.TrimSpace(ov.Ledger)
		targetRef := strings.TrimSpace(ov.RefNo)

		for i := range lines {
			ln := &lines[i]
			if targetLedger != "" && !strings.EqualFold(strings.TrimSpace(ln.Ledger), targetLedger) {
				continue
			}
			for j := range ln.BillAllocations {
				alloc := &ln.BillAllocations[j]
				if targetRef != "" && !strings.EqualFold(strings.TrimSpace(alloc.RefNo), targetRef) {
					continue
				}
				alloc.RefType = normRefType
				alloc.Purpose = resolveOverriddenPurpose(entryKind, ln.IsPartyLedger, normRefType)
			}
			if len(ln.BillAllocations) > 1 {
				var merged []models.TallyVoucherBillAllocation
				for _, a := range ln.BillAllocations {
					merged = mergeBillAllocation(merged, a)
				}
				ln.BillAllocations = merged
			}
			if len(ln.BillAllocations) > 0 {
				ln.RefType = ln.BillAllocations[0].RefType
				ln.Purpose = ln.BillAllocations[0].Purpose
			}
		}
	}
	return lines, nil
}

func resolveOverriddenPurpose(entryKind string, isPartyLedger bool, refType string) string {
	if refType == "New Ref" {
		return ExpensePurposeNew
	}
	if entryKind == EntryKindExpenseCHAReimb && isPartyLedger {
		return ExpensePurposeAdd
	}
	return ExpensePurposeSettle
}

func mergeBillAllocation(existing []models.TallyVoucherBillAllocation, next models.TallyVoucherBillAllocation) []models.TallyVoucherBillAllocation {
	nextType := strings.ToLower(strings.TrimSpace(next.RefType))
	nextRef := strings.ToLower(strings.TrimSpace(next.RefNo))
	nextDir := strings.TrimSpace(next.DrCr)
	for i := range existing {
		if strings.ToLower(strings.TrimSpace(existing[i].RefType)) == nextType &&
			strings.ToLower(strings.TrimSpace(existing[i].RefNo)) == nextRef &&
			strings.TrimSpace(existing[i].DrCr) == nextDir {
			existing[i].AmountINR += next.AmountINR
			return existing
		}
	}
	return append(existing, next)
}

func resolveLedgerBillwise(ledgerBillwise map[string]bool, ledgerName string, defaultVal bool) bool {
	trimmed := strings.TrimSpace(ledgerName)
	if trimmed == "" {
		return false
	}
	if len(ledgerBillwise) == 0 {
		return defaultVal
	}
	if v, ok := ledgerBillwise[trimmed]; ok {
		return v
	}
	lower := strings.ToLower(trimmed)
	if v, ok := ledgerBillwise[lower]; ok {
		return v
	}
	for k, v := range ledgerBillwise {
		if strings.EqualFold(strings.TrimSpace(k), trimmed) {
			return v
		}
	}
	return defaultVal
}

func buildExpenseSourceInputs(inv models.ExpenseInvoice, invDateNorm, chaDateNorm string) models.TallyExpenseSourceInputs {
	currency := strings.ToUpper(strings.TrimSpace(inv.Currency))
	if currency == "" {
		currency = "INR"
	}
	lines := make([]models.TallyExpenseSourceLine, len(inv.Lines))
	for i, ln := range inv.Lines {
		lines[i] = models.TallyExpenseSourceLine{
			ExpenseTypeID: strings.TrimSpace(ln.ExpenseTypeID),
			AmountPaise:   ln.AmountPaise,
			CGSTPaise:     ln.CGSTPaise,
			SGSTPaise:     ln.SGSTPaise,
			IGSTPaise:     ln.IGSTPaise,
			TDSPaise:      ln.TDSPaise,
		}
	}
	return models.TallyExpenseSourceInputs{
		ExpenseInvoiceID:      strings.TrimSpace(inv.ID),
		ServiceProviderID:     strings.TrimSpace(inv.ServiceProviderID),
		ShipmentID:            strings.TrimSpace(inv.ShipmentID),
		Currency:              currency,
		InvoiceNo:             strings.TrimSpace(inv.InvoiceNo),
		NormalizedInvoiceDate: invDateNorm,
		IsPaidByClearingAgent: inv.IsPaidByClearingAgent,
		ClearingAgentID:       strings.TrimSpace(inv.ClearingAgentID),
		CHAReimburseInvoiceNo: strings.TrimSpace(inv.CHAReimburseInvoiceNo),
		NormalizedCHADate:     chaDateNorm,
		RoundOffPaise:         inv.RoundOffPaise,
		Lines:                 lines,
	}
}

func buildExpenseRemoteID(companyID, expenseInvoiceID, entryKind string) string {
	cid := strings.TrimSpace(companyID)
	eid := strings.TrimSpace(expenseInvoiceID)
	if cid == "" || eid == "" {
		return ""
	}
	suffix := "BILL"
	if entryKind == EntryKindExpenseCHAReimb {
		suffix = "CHA"
	}
	return fmt.Sprintf("IMPMGR-EXP-%s-%s-%s", cid, eid, suffix)
}

func sumLineDrCr(lines []models.TallyVoucherLine) (drSum, crSum int64) {
	for _, ln := range lines {
		if ln.OmittedInXML {
			continue
		}
		switch ln.DrCr {
		case "Dr":
			drSum += ln.AmountINR
		case "Cr":
			crSum += ln.AmountINR
		}
	}
	return drSum, crSum
}
