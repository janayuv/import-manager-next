package models

// Canonical ledger keys for the Monthly Expense Report Analysis summary.
const (
	ExpenseLedgerAirFreight      = "AIR_FREIGHT"
	ExpenseLedgerSeaFreight      = "SEA_FREIGHT"
	ExpenseLedgerClearing        = "CLEARING"
	ExpenseLedgerLiner           = "LINER"
	ExpenseLedgerCFS             = "CFS"
	ExpenseLedgerWarehouse       = "WAREHOUSE"
	ExpenseLedgerTransportation  = "TRANSPORTATION"
	ExpenseLedgerExportClearance = "EXPORT_CLEARANCE"
	ExpenseLedgerOther           = "OTHER"
)

// ValidMonthlyExpenseLedgerKeys returns all valid ledger keys in canonical display order.
func ValidMonthlyExpenseLedgerKeys() []string {
	return []string{
		ExpenseLedgerAirFreight,
		ExpenseLedgerSeaFreight,
		ExpenseLedgerClearing,
		ExpenseLedgerLiner,
		ExpenseLedgerCFS,
		ExpenseLedgerWarehouse,
		ExpenseLedgerTransportation,
		ExpenseLedgerExportClearance,
		ExpenseLedgerOther,
	}
}

// CanonicalMonthlyExpenseLedgerKeys returns the 8 fixed Analysis ledger keys in display order.
func CanonicalMonthlyExpenseLedgerKeys() []string {
	return []string{
		ExpenseLedgerAirFreight,
		ExpenseLedgerSeaFreight,
		ExpenseLedgerClearing,
		ExpenseLedgerLiner,
		ExpenseLedgerCFS,
		ExpenseLedgerWarehouse,
		ExpenseLedgerTransportation,
		ExpenseLedgerExportClearance,
	}
}

// IsValidMonthlyExpenseLedgerKey reports whether key is a supported monthly expense ledger key.
func IsValidMonthlyExpenseLedgerKey(key string) bool {
	switch key {
	case ExpenseLedgerAirFreight,
		ExpenseLedgerSeaFreight,
		ExpenseLedgerClearing,
		ExpenseLedgerLiner,
		ExpenseLedgerCFS,
		ExpenseLedgerWarehouse,
		ExpenseLedgerTransportation,
		ExpenseLedgerExportClearance,
		ExpenseLedgerOther:
		return true
	default:
		return false
	}
}

// MonthlyExpenseLedgerLabel returns the human-readable Analysis row label for a ledger key.
func MonthlyExpenseLedgerLabel(key string) string {
	switch key {
	case ExpenseLedgerAirFreight:
		return "AIR Freight"
	case ExpenseLedgerSeaFreight:
		return "SEA Freight"
	case ExpenseLedgerClearing:
		return "Clearing Charges"
	case ExpenseLedgerLiner:
		return "Liner Charges"
	case ExpenseLedgerCFS:
		return "CFS Charges"
	case ExpenseLedgerWarehouse:
		return "Warehouse Charges"
	case ExpenseLedgerTransportation:
		return "Transportation"
	case ExpenseLedgerExportClearance:
		return "Export Clearance"
	case ExpenseLedgerOther:
		return "Other / Unmapped"
	default:
		return key
	}
}

// MonthlyExpenseReportRequest specifies parameters for generating the Monthly Expense Report.
type MonthlyExpenseReportRequest struct {
	Year            int    `json:"year"`
	Month           int    `json:"month"`           // 1-12
	MonthsCount     int    `json:"monthsCount"`     // default 4, clamped 1..12
	AmountBasis     string `json:"amountBasis"`     // "gross" | "basic" | "net" (default "gross")
	DateBasis       string `json:"dateBasis"`       // "invoice_date" | "delivery_date" (default "invoice_date")
	AttributionMode string `json:"attributionMode"` // "billing_party" | "service_provider" (default "billing_party")
}

// MonthlyExpensePeriodCol describes one month column in the rolling Analysis comparison table.
type MonthlyExpensePeriodCol struct {
	Year              int      `json:"year"`
	Month             int      `json:"month"`
	Key               string   `json:"key"`   // "YYYY-MM"
	Label             string   `json:"label"` // "Nov-26"
	SalesPaise        int64    `json:"salesPaise"`
	TotalPaise        int64    `json:"totalPaise"`
	HasSales          bool     `json:"hasSales"`
	ExpensePctOfSales *float64 `json:"expensePctOfSales"`
}

// MonthlyExpenseAnalysisRow represents one ledger row across the rolling multi-month Analysis table.
type MonthlyExpenseAnalysisRow struct {
	LedgerKey          string           `json:"ledgerKey"`
	LedgerLabel        string           `json:"ledgerLabel"`
	ValuesByMonth      map[string]int64 `json:"valuesByMonth"` // keyed by "YYYY-MM"
	SelectedMonthPaise int64            `json:"selectedMonthPaise"`
	Remark             string           `json:"remark"`
}

// MonthlyExpenseProviderRow represents one shipment-level row on a provider's breakdown sheet.
type MonthlyExpenseProviderRow struct {
	ShipmentID        string           `json:"shipmentId"`
	SupplierName      string           `json:"supplierName"`
	InvoiceNo         string           `json:"invoiceNo"`
	Material          string           `json:"material"`
	CargoType         string           `json:"cargoType"`
	ForwarderName     string           `json:"forwarderName"`
	ChargesByLedger   map[string]int64 `json:"chargesByLedger"`
	LineTotalPaise    int64            `json:"lineTotalPaise"`
	Remarks           string           `json:"remarks"`
	ExpenseInvoiceNos []string         `json:"expenseInvoiceNos"`
}

// MonthlyExpenseExportEntry represents an optional Export Clearance row for a month.
type MonthlyExpenseExportEntry struct {
	ID            string `json:"id"`
	Year          int    `json:"year"`
	Month         int    `json:"month"`
	SupplierName  string `json:"supplierName"`
	InvoiceNo     string `json:"invoiceNo"`
	Material      string `json:"material"`
	ForwarderName string `json:"forwarderName"`
	AmountPaise   int64  `json:"amountPaise"`
	Remarks       string `json:"remarks"`
	UpdatedAt     string `json:"updatedAt"`
}

// MonthlyExpenseProviderSheet represents one dynamic per-vendor breakdown tab/worksheet.
type MonthlyExpenseProviderSheet struct {
	ProviderID       string                      `json:"providerId"`
	ProviderName     string                      `json:"providerName"`
	SheetName        string                      `json:"sheetName"`
	ActiveLedgers    []string                    `json:"activeLedgers"`
	Rows             []MonthlyExpenseProviderRow `json:"rows"`
	TotalsByLedger   map[string]int64            `json:"totalsByLedger"`
	ImportTotalPaise int64                       `json:"importTotalPaise"`
	ExportRows       []MonthlyExpenseExportEntry `json:"exportRows"`
	ExportTotalPaise int64                       `json:"exportTotalPaise"`
}

// MonthlyExpenseUnmappedType highlights an expense type that fell back to OTHER in the selected window.
type MonthlyExpenseUnmappedType struct {
	ExpenseTypeID   string `json:"expenseTypeId"`
	ExpenseTypeName string `json:"expenseTypeName"`
	LineCount       int    `json:"lineCount"`
	TotalPaise      int64  `json:"totalPaise"`
}

// MonthlyExpenseReport bundles the multi-month Analysis view, per-provider breakdown sheets, and reconciliation status.
type MonthlyExpenseReport struct {
	Year                         int                           `json:"year"`
	Month                        int                           `json:"month"`
	MonthLabel                   string                        `json:"monthLabel"`
	MonthsCount                  int                           `json:"monthsCount"`
	AmountBasis                  string                        `json:"amountBasis"`
	DateBasis                    string                        `json:"dateBasis"`
	AttributionMode              string                        `json:"attributionMode"`
	Periods                      []MonthlyExpensePeriodCol     `json:"periods"`
	AnalysisRows                 []MonthlyExpenseAnalysisRow   `json:"analysisRows"`
	ProviderSheets               []MonthlyExpenseProviderSheet `json:"providerSheets"`
	UnmappedTypes                []MonthlyExpenseUnmappedType  `json:"unmappedTypes"`
	SelectedMonthImportTotalPaise int64                        `json:"selectedMonthImportTotalPaise"`
	SelectedMonthExportTotalPaise int64                        `json:"selectedMonthExportTotalPaise"`
	SelectedMonthGrandTotalPaise  int64                        `json:"selectedMonthGrandTotalPaise"`
	Reconciled                   bool                          `json:"reconciled"`
}

// MonthlyExpenseLedgerMapping pairs an expense type with its explicit override and auto-detected ledger.
type MonthlyExpenseLedgerMapping struct {
	ExpenseTypeID   string `json:"expenseTypeId"`
	ExpenseTypeName string `json:"expenseTypeName"`
	LedgerKey       string `json:"ledgerKey"`     // "" when using auto-detection
	AutoLedgerKey   string `json:"autoLedgerKey"` // preview of deterministic keyword classification
	UpdatedAt       string `json:"updatedAt"`
	UpdatedBy       string `json:"updatedBy"`
}

// MonthlyExpenseLedgerMappingItem carries one mapping update in SaveMonthlyExpenseLedgerMappingsRequest.
type MonthlyExpenseLedgerMappingItem struct {
	ExpenseTypeID string `json:"expenseTypeId"`
	LedgerKey     string `json:"ledgerKey"` // "" clears override
}

// SaveMonthlyExpenseLedgerMappingsRequest updates explicit expense-type-to-ledger mappings.
type SaveMonthlyExpenseLedgerMappingsRequest struct {
	Mappings []MonthlyExpenseLedgerMappingItem `json:"mappings"`
}

// SaveMonthlyExpensePeriodMetaRequest saves optional monthly Sales and Analysis remarks.
type SaveMonthlyExpensePeriodMetaRequest struct {
	Year       int               `json:"year"`
	Month      int               `json:"month"`
	SalesPaise int64             `json:"salesPaise"`
	Remarks    map[string]string `json:"remarks"`
}

// MonthlyExpenseExportEntryInput creates or updates an optional Export Clearance entry.
type MonthlyExpenseExportEntryInput struct {
	ID            string `json:"id,omitempty"`
	Year          int    `json:"year"`
	Month         int    `json:"month"`
	SupplierName  string `json:"supplierName"`
	InvoiceNo     string `json:"invoiceNo"`
	Material      string `json:"material"`
	ForwarderName string `json:"forwarderName"`
	AmountPaise   int64  `json:"amountPaise"`
	Remarks       string `json:"remarks"`
}
