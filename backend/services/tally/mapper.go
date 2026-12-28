package tally

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/pkg/finance/money"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const (
	EntryKindInvoice = "INVOICE"
	EntryKindBOE     = "BOE"
)

var per100Currencies = map[string]bool{
	"KRW": true,
	"JPY": true,
}

// VoucherSourceInputs aliases models.TallyVoucherSourceInputs for package callers.
type VoucherSourceInputs = models.TallyVoucherSourceInputs

// MapperInput carries all source records, settings, ledger mappings, and optional operator overrides
// required to deterministically construct an INVOICE or BOE TallyVoucherPreview.
type MapperInput struct {
	CompanyID             string
	EntryKind             string // "INVOICE" or "BOE"
	Context               models.BOECalculationContext
	BOE                   *models.BOEDetail
	Supplier              models.Supplier
	Settings              models.TallySettings
	SupplierLedgerName    string
	SupplierBillwise      bool
	PurchaseLedgerName    string
	PurchaseBillwise      bool
	IGSTBillwise          bool
	CustomsDutyBillwise   bool
	AdvanceBillwise       bool
	NumberingMethod       string
	VoucherDateOverride   string
	VoucherNumberOverride string
	PrimaryRefNoOverride  string
	BOERefNoOverride      string
	NarrationOverride     string
}

// ContainerDeliverySummary counts a shipment's active (non-deleted) containers by delivery_status.
type ContainerDeliverySummary struct {
	Total       int
	Delivered   int
	InWarehouse int
}

// AllAtOurPremises reports whether the shipment has at least one container and every container
// is either DELIVERED (factory) or IN_WAREHOUSE (our own warehouse, which counts as delivered for Tally).
func (c ContainerDeliverySummary) AllAtOurPremises() bool {
	return c.Total > 0 && c.Delivered+c.InWarehouse >= c.Total
}

// IsShipmentDeliveryDone reports whether a shipment has completed delivery to our premises
// (factory delivery or our own warehouse, which counts as delivered for Tally).
func IsShipmentDeliveryDone(status, factoryDeliveryDate, dateOfDelivery string, containers ContainerDeliverySummary) bool {
	st := strings.ToLower(strings.TrimSpace(status))
	switch st {
	case "finalized", "closed", "completed", "delivered":
		return true
	case "cancelled":
		return false
	}
	if containers.AllAtOurPremises() {
		return true
	}
	switch st {
	case "in-warehouse":
		// No container rows to inspect: the shipment-level status is the only signal, and our warehouse counts as delivered.
		return containers.Total == 0
	case "partially-delivered":
		return false
	default:
		return strings.TrimSpace(factoryDeliveryDate) != "" || strings.TrimSpace(dateOfDelivery) != ""
	}
}

// EvaluateEligibility checks whether a shipment's latest BOE calculation and linked BOE satisfy
// all Tally Preview/Push prerequisites and returns a user-facing status badge when ineligible.
func EvaluateEligibility(ctx models.BOECalculationContext, boe *models.BOEDetail) (bool, string) {
	return EvaluateEligibilityWithDelivery(ctx, boe, false, ContainerDeliverySummary{})
}

// EvaluateEligibilityWithDelivery checks whether a shipment's latest BOE calculation, linked BOE,
// and (when requireDelivery is true) delivery completion satisfy Tally Preview/Push prerequisites.
func EvaluateEligibilityWithDelivery(ctx models.BOECalculationContext, boe *models.BOEDetail, requireDelivery bool, containers ContainerDeliverySummary) (bool, string) {
	if !ctx.HasSaved {
		return false, "Awaiting BOE Data"
	}
	if boe == nil || strings.TrimSpace(boe.ID) == "" {
		return false, "Missing BOE Link"
	}
	if ctx.Result.HasBlockingBCDOverride {
		return false, "BCD override"
	}
	if ctx.Result.HasBlockingRoDTEPOverrun {
		return false, "Calculation error"
	}
	status := strings.TrimSpace(ctx.Params.Status)
	if status != "Reconciled" {
		if status == "" {
			return false, "Awaiting BOE Data"
		}
		return false, status
	}
	if requireDelivery && !IsShipmentDeliveryDone(ctx.Shipment.Status, ctx.Shipment.FactoryDeliveryDate, ctx.Shipment.DateOfDelivery, containers) {
		return false, "Awaiting Delivery"
	}
	return true, "Ready"
}

// ComputeSourceHash returns a SHA-256 hex digest over only the immutable source inputs of a shipment's
// Tally vouchers, intentionally excluding operator Preview edits (date, refs, narration).
func ComputeSourceHash(src VoucherSourceInputs) string {
	normalized := VoucherSourceInputs{
		InvoiceAmountINR:      src.InvoiceAmountINR,
		IGSTINR:               src.IGSTINR,
		CustomsDutyPaidINR:    src.CustomsDutyPaidINR,
		GrandTotalINR:         src.GrandTotalINR,
		InvoiceNumber:         strings.TrimSpace(src.InvoiceNumber),
		NormalizedInvoiceDate: strings.TrimSpace(src.NormalizedInvoiceDate),
		BENumber:              strings.TrimSpace(src.BENumber),
		NormalizedBEDate:      strings.TrimSpace(src.NormalizedBEDate),
		BOECalcID:             strings.TrimSpace(src.BOECalcID),
	}
	payload, _ := json.Marshal(normalized)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// BuildVoucherPreview constructs a whole-INR Accounting-mode TallyVoucherPreview for either
// EntryKindInvoice ("INVOICE") or EntryKindBOE ("BOE").
func BuildVoucherPreview(input MapperInput) (models.TallyVoucherPreview, error) {
	entryKind := strings.ToUpper(strings.TrimSpace(input.EntryKind))
	if entryKind != EntryKindInvoice && entryKind != EntryKindBOE {
		return models.TallyVoucherPreview{}, fmt.Errorf("invalid tally entry kind %q", input.EntryKind)
	}
	if input.BOE == nil || strings.TrimSpace(input.BOE.ID) == "" {
		return models.TallyVoucherPreview{}, fmt.Errorf("missing linked BOE details")
	}

	sh := input.Context.Shipment
	invNumber := strings.TrimSpace(sh.InvoiceNumber)
	if invNumber == "" {
		return models.TallyVoucherPreview{}, fmt.Errorf("shipment invoice number is required")
	}
	beNumber := strings.TrimSpace(input.BOE.BENumber)
	if beNumber == "" {
		return models.TallyVoucherPreview{}, fmt.Errorf("BOE number is required")
	}

	invDateNorm, err := normalizeRequiredDate("invoice date", sh.InvoiceDate)
	if err != nil {
		return models.TallyVoucherPreview{}, err
	}
	beDateNorm, err := normalizeRequiredDate("BE date", input.BOE.BEDate)
	if err != nil {
		return models.TallyVoucherPreview{}, err
	}

	voucherDateNorm, missingDeliveryDate, err := resolveVoucherDate(sh, input.VoucherDateOverride)
	if err != nil {
		return models.TallyVoucherPreview{}, err
	}

	settings := withDefaultTallySettings(input.Settings)

	defaultPrimaryRef := fmt.Sprintf("%s/%s", invNumber, formatDDMMYY(invDateNorm))
	primaryRefNo := defaultPrimaryRef
	if ov := strings.TrimSpace(input.PrimaryRefNoOverride); ov != "" {
		primaryRefNo = ov
	}

	defaultBOERef := fmt.Sprintf("%s%s/%s", settings.BOERefPrefix, beNumber, formatDDMMYY(beDateNorm))
	boeRefNo := defaultBOERef
	if ov := strings.TrimSpace(input.BOERefNoOverride); ov != "" {
		boeRefNo = ov
	}

	var warnings []string
	var mismatchWarning string
	if math.Abs(sh.InvoiceValue-input.Context.Result.TotalInvoiceValue) > 0.01 {
		mismatchWarning = fmt.Sprintf(
			"Shipment invoice value (%.2f) differs from customs-assessed invoice total (%.2f)",
			sh.InvoiceValue, input.Context.Result.TotalInvoiceValue,
		)
		warnings = append(warnings, mismatchWarning)
	}

	supplierDisplay := resolveSupplierDisplay(input.Supplier, sh.SupplierName)
	goodsCategory := strings.TrimSpace(sh.GoodsCategory)

	var invoiceAmountINR int64
	if entryKind == EntryKindInvoice {
		invoiceAmountINR, err = computeInvoiceAmountINR(sh.InvoiceValue, sh.InvoiceCurrency, input.Context.Params.ExchangeRate)
		if err != nil {
			return models.TallyVoucherPreview{}, err
		}
	} else if sh.InvoiceValue > 0 && input.Context.Params.ExchangeRate > 0 {
		if amt, calcErr := computeInvoiceAmountINR(sh.InvoiceValue, sh.InvoiceCurrency, input.Context.Params.ExchangeRate); calcErr == nil {
			invoiceAmountINR = amt
		}
	}

	var igstINR, customsDutyPaidINR, grandTotalINR int64
	if entryKind == EntryKindBOE {
		igstINR, customsDutyPaidINR, grandTotalINR, err = computeBOEAmounts(input.Context.Result)
		if err != nil {
			return models.TallyVoucherPreview{}, err
		}
	} else {
		grandTotalINR, err = toRupeesChecked("CustomsDutyTotal", input.Context.Result.CustomsDutyTotal)
		if err != nil {
			return models.TallyVoucherPreview{}, err
		}
		igstINR, err = toRupeesChecked("IGSTTotal", input.Context.Result.IGSTTotal)
		if err != nil {
			return models.TallyVoucherPreview{}, err
		}
		customsDutyPaidINR = grandTotalINR - igstINR
	}

	srcInputs := VoucherSourceInputs{
		InvoiceAmountINR:      invoiceAmountINR,
		IGSTINR:               igstINR,
		CustomsDutyPaidINR:    customsDutyPaidINR,
		GrandTotalINR:         grandTotalINR,
		InvoiceNumber:         invNumber,
		NormalizedInvoiceDate: invDateNorm,
		BENumber:              beNumber,
		NormalizedBEDate:      beDateNorm,
		BOECalcID:             strings.TrimSpace(input.Context.Params.ID),
	}
	sourceHash := ComputeSourceHash(srcInputs)

	remoteID := ""
	if cid := strings.TrimSpace(input.CompanyID); cid != "" && strings.TrimSpace(sh.ID) != "" {
		remoteID = fmt.Sprintf("IMPMGR-%s-%s-%s", cid, strings.TrimSpace(sh.ID), entryKind)
	}

	preview := models.TallyVoucherPreview{
		EntryKind:                   entryKind,
		ShipmentID:                  strings.TrimSpace(sh.ID),
		BOEID:                       strings.TrimSpace(input.BOE.ID),
		BOECalcID:                   strings.TrimSpace(input.Context.Params.ID),
		NumberingMethod:             strings.TrimSpace(input.NumberingMethod),
		VoucherNumber:               strings.TrimSpace(input.VoucherNumberOverride),
		VoucherDate:                 voucherDateNorm,
		MissingDeliveryDate:         missingDeliveryDate,
		PrimaryRefNo:                primaryRefNo,
		BOERefNo:                    boeRefNo,
		InvoiceNumber:               invNumber,
		InvoiceDateNormalized:       invDateNorm,
		BENumber:                    beNumber,
		BEDateNormalized:            beDateNorm,
		PortCode:                    strings.TrimSpace(input.BOE.Location),
		RemoteID:                    remoteID,
		SourceHash:                  sourceHash,
		SourceInputs:                srcInputs,
		InvoiceValueMismatchWarning: mismatchWarning,
	}

	invRefPart := fmt.Sprintf("%s/%s", invNumber, formatDDMMYY(invDateNorm))
	beRefPart := fmt.Sprintf("%s/%s", beNumber, formatDDMMYY(beDateNorm))

	if entryKind == EntryKindInvoice {
		supplierLedger := strings.TrimSpace(input.SupplierLedgerName)
		if supplierLedger == "" {
			warnings = append(warnings, "Supplier ledger is not mapped in Tally Name Mapping")
		}
		purchaseLedger := strings.TrimSpace(input.PurchaseLedgerName)
		if purchaseLedger == "" {
			purchaseLedger = settings.DefaultPurchaseLedger
		}

		preview.VoucherType = settings.InvoiceVoucherType
		preview.RefType = settings.InvoiceSupplierRefType
		preview.PartyLedgerName = supplierLedger
		preview.TotalAmountINR = invoiceAmountINR
		preview.TotalDrINR = invoiceAmountINR
		preview.TotalCrINR = invoiceAmountINR
		preview.Lines = []models.TallyVoucherLine{
			{
				Ledger:        supplierLedger,
				RefNo:         primaryRefNo,
				RefType:       settings.InvoiceSupplierRefType,
				DrCr:          "Cr",
				AmountINR:     invoiceAmountINR,
				AmountLabel:   strconv.FormatInt(invoiceAmountINR, 10),
				OmittedInXML:  false,
				IsBillwiseOn:  input.SupplierBillwise,
				IsPartyLedger: true,
			},
			{
				Ledger:        purchaseLedger,
				RefNo:         primaryRefNo,
				RefType:       "",
				DrCr:          "Dr",
				AmountINR:     invoiceAmountINR,
				AmountLabel:   strconv.FormatInt(invoiceAmountINR, 10),
				OmittedInXML:  false,
				IsBillwiseOn:  input.PurchaseBillwise,
				IsPartyLedger: false,
			},
		}

		if ov := strings.TrimSpace(input.NarrationOverride); ov != "" {
			preview.Narration = ov
		} else {
			cur := money.GetCurrency(sh.InvoiceCurrency)
			clearedPrefix := "Being Cleared"
			if goodsCategory != "" {
				clearedPrefix = fmt.Sprintf("Being %s Cleared", goodsCategory)
			}
			preview.Narration = fmt.Sprintf(
				"%s %s Inv No: %s %s :%s Exch Rate:%s Bill of Entry No: %s Customs Duty Paid: Rs.%d",
				clearedPrefix,
				supplierDisplay,
				invRefPart,
				cur.Code,
				formatInvoiceValue(sh.InvoiceValue, sh.InvoiceCurrency),
				formatExchRate(input.Context.Params.ExchangeRate, sh.InvoiceCurrency),
				beRefPart,
				grandTotalINR,
			)
		}
	} else {
		preview.VoucherType = settings.BOEVoucherType
		preview.RefType = settings.BOEAdvanceRefType
		preview.TotalAmountINR = grandTotalINR
		preview.TotalDrINR = igstINR + customsDutyPaidINR
		preview.TotalCrINR = grandTotalINR
		preview.Lines = []models.TallyVoucherLine{
			{
				Ledger:        settings.IGSTLedger,
				RefNo:         primaryRefNo,
				RefType:       "",
				DrCr:          "Dr",
				AmountINR:     igstINR,
				AmountLabel:   formatAmountLabel(igstINR),
				OmittedInXML:  igstINR == 0,
				IsBillwiseOn:  input.IGSTBillwise,
				IsPartyLedger: false,
			},
			{
				Ledger:        settings.CustomsDutyLedger,
				RefNo:         primaryRefNo,
				RefType:       "",
				DrCr:          "Dr",
				AmountINR:     customsDutyPaidINR,
				AmountLabel:   formatAmountLabel(customsDutyPaidINR),
				OmittedInXML:  customsDutyPaidINR == 0,
				IsBillwiseOn:  input.CustomsDutyBillwise,
				IsPartyLedger: false,
			},
			{
				Ledger:        settings.CustomsAdvanceLedger,
				RefNo:         boeRefNo,
				RefType:       settings.BOEAdvanceRefType,
				DrCr:          "Cr",
				AmountINR:     grandTotalINR,
				AmountLabel:   strconv.FormatInt(grandTotalINR, 10),
				OmittedInXML:  false,
				IsBillwiseOn:  input.AdvanceBillwise,
				IsPartyLedger: false,
			},
		}

		if ov := strings.TrimSpace(input.NarrationOverride); ov != "" {
			preview.Narration = ov
		} else {
			preview.Narration = fmt.Sprintf(
				"Being Custom Duty Paid %s Inv No:%s Bill of Entry No %s Rs.%d",
				supplierDisplay,
				invRefPart,
				beRefPart,
				grandTotalINR,
			)
		}
	}

	preview.Warnings = warnings
	return preview, nil
}

func withDefaultTallySettings(s models.TallySettings) models.TallySettings {
	if strings.TrimSpace(s.InvoiceVoucherType) == "" {
		s.InvoiceVoucherType = "Purchase"
	}
	if strings.TrimSpace(s.BOEVoucherType) == "" {
		s.BOEVoucherType = "Import Purchases"
	}
	if strings.TrimSpace(s.DefaultPurchaseLedger) == "" {
		s.DefaultPurchaseLedger = "Raw Materials - Imported"
	}
	if strings.TrimSpace(s.IGSTLedger) == "" {
		s.IGSTLedger = "IGST Receivable (IMPORT)"
	}
	if strings.TrimSpace(s.CustomsDutyLedger) == "" {
		s.CustomsDutyLedger = "Customs Duty Paid(Raw Matl)"
	}
	if strings.TrimSpace(s.CustomsAdvanceLedger) == "" {
		s.CustomsAdvanceLedger = "Customs Duty Advance"
	}
	if strings.TrimSpace(s.InvoiceSupplierRefType) == "" {
		s.InvoiceSupplierRefType = "New Ref"
	}
	if strings.TrimSpace(s.BOEAdvanceRefType) == "" {
		s.BOEAdvanceRefType = "New Ref"
	}
	if strings.TrimSpace(s.PaymentVoucherType) == "" {
		s.PaymentVoucherType = "Payment"
	}
	if strings.TrimSpace(s.ForexGainLedger) == "" {
		s.ForexGainLedger = "Foreign Exchange Gain"
	}
	if strings.TrimSpace(s.ForexLossLedger) == "" {
		s.ForexLossLedger = "Foreign Exchange Loss"
	}
	if strings.TrimSpace(s.BankChargesLedger) == "" {
		s.BankChargesLedger = "Bank Charges"
	}
	return withDefaultExpenseTallySettings(s)
}

func normalizeRequiredDate(label, raw string) (string, error) {
	norm, err := validation.NormalizeDate(raw)
	if err != nil {
		return "", fmt.Errorf("invalid %s %q: %w", label, raw, err)
	}
	if norm == "" {
		return "", fmt.Errorf("%s is required", label)
	}
	return norm, nil
}

func resolveVoucherDate(sh models.Shipment, override string) (string, bool, error) {
	if ov := strings.TrimSpace(override); ov != "" {
		norm, err := validation.NormalizeDate(ov)
		if err != nil {
			return "", false, fmt.Errorf("invalid voucher date %q: %w", ov, err)
		}
		if norm == "" {
			return "", true, nil
		}
		return norm, false, nil
	}

	deliveryRaw := strings.TrimSpace(sh.FactoryDeliveryDate)
	if deliveryRaw == "" {
		deliveryRaw = strings.TrimSpace(sh.DateOfDelivery)
	}
	if deliveryRaw == "" {
		return "", true, nil
	}
	norm, err := validation.NormalizeDate(deliveryRaw)
	if err != nil {
		return "", false, fmt.Errorf("invalid delivery date %q: %w", deliveryRaw, err)
	}
	if norm == "" {
		return "", true, nil
	}
	return norm, false, nil
}

func resolveSupplierDisplay(sup models.Supplier, fallbackName string) string {
	if s := strings.TrimSpace(sup.ShortName); s != "" {
		return s
	}
	if s := strings.TrimSpace(sup.SupplierName); s != "" {
		return s
	}
	return strings.TrimSpace(fallbackName)
}

func formatDDMMYY(normalizedYYYYMMDD string) string {
	t, err := time.Parse("2006-01-02", normalizedYYYYMMDD)
	if err != nil {
		return normalizedYYYYMMDD
	}
	return t.Format("02.01.06")
}

func formatInvoiceValue(val float64, currency string) string {
	cur := money.GetCurrency(currency)
	return strconv.FormatFloat(val, 'f', cur.MinorUnitDecimals, 64)
}

func formatExchRate(rate float64, currency string) string {
	code := strings.ToUpper(strings.TrimSpace(currency))
	if per100Currencies[code] {
		scaled := math.Round(rate*100*1e6) / 1e6
		return strconv.FormatFloat(scaled, 'f', -1, 64) + "/100"
	}
	rounded := math.Round(rate*1e6) / 1e6
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

func formatAmountLabel(amountINR int64) string {
	if amountINR == 0 {
		return "0 (omitted in XML)"
	}
	return strconv.FormatInt(amountINR, 10)
}

func computeInvoiceAmountINR(invoiceValue float64, currency string, exchangeRate float64) (int64, error) {
	if math.IsNaN(invoiceValue) || math.IsInf(invoiceValue, 0) || math.IsNaN(exchangeRate) || math.IsInf(exchangeRate, 0) {
		return 0, fmt.Errorf("invoice value and exchange rate must be finite numbers")
	}
	if invoiceValue <= 0 || exchangeRate <= 0 {
		return 0, fmt.Errorf("invoice value (%.4f) and exchange rate (%.6f) must be positive", invoiceValue, exchangeRate)
	}
	cur := money.GetCurrency(currency)
	invoiceMinor := int64(math.Round(invoiceValue * float64(cur.ScaleFactor)))
	rate := money.DecimalRate{
		PPB: int64(math.Round(exchangeRate * float64(money.RateScale) / float64(cur.ScaleFactor))),
	}
	amountINR, err := money.ApplyRate(invoiceMinor, rate)
	if err != nil {
		return 0, fmt.Errorf("invoice INR conversion failed: %w", err)
	}
	if amountINR <= 0 {
		return 0, fmt.Errorf("computed invoice amount must be positive, got %d", amountINR)
	}
	return amountINR, nil
}

func toRupeesChecked(field string, v float64) (int64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%s must be a finite number", field)
	}
	return money.RoundNearestRupee(money.RoundFloatToRupeePaise(v)) / 100, nil
}

func computeBOEAmounts(result models.BOECalculationResult) (igstINR, customsDutyPaidINR, grandTotalINR int64, err error) {
	grandTotalINR, err = toRupeesChecked("CustomsDutyTotal", result.CustomsDutyTotal)
	if err != nil {
		return 0, 0, 0, err
	}
	igstINR, err = toRupeesChecked("IGSTTotal", result.IGSTTotal)
	if err != nil {
		return 0, 0, 0, err
	}
	customsDutyPaidINR = grandTotalINR - igstINR

	compSum := result.BCDTotal + result.SWSTotal + result.Interest + result.RoundOffAdjustment
	componentsINR, err := toRupeesChecked("duty components", compSum)
	if err != nil {
		return 0, 0, 0, err
	}
	if customsDutyPaidINR != componentsINR {
		return 0, 0, 0, fmt.Errorf(
			"Customs Duty Paid by difference = %d, by components = %d (Δ %d)",
			customsDutyPaidINR, componentsINR, customsDutyPaidINR-componentsINR,
		)
	}
	if igstINR < 0 || customsDutyPaidINR < 0 || grandTotalINR <= 0 {
		return 0, 0, 0, fmt.Errorf(
			"BOE duty amounts invalid (IGST=%d, DutyPaid=%d, GrandTotal=%d)",
			igstINR, customsDutyPaidINR, grandTotalINR,
		)
	}
	return igstINR, customsDutyPaidINR, grandTotalINR, nil
}
