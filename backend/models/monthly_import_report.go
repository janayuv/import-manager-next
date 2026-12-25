package models

// MonthlyImportReportRequest specifies the target calendar month for the Monthly Import Report.
type MonthlyImportReportRequest struct {
	Year  int `json:"year"`
	Month int `json:"month"` // 1-12
}

// MonthlyImportAnnexureRow represents one invoice/shipment row in the Monthly Import Annexure.
type MonthlyImportAnnexureRow struct {
	SrNo                 int     `json:"srNo"`
	ShipmentID           string  `json:"shipmentId"`
	SupplierID           string  `json:"supplierId"`
	SupplierName         string  `json:"supplierName"`
	GoodsCategory        string  `json:"goodsCategory"`
	Description          string  `json:"description"`
	SuggestedDescription string  `json:"suggestedDescription"`
	DescriptionConfirmed bool    `json:"descriptionConfirmed"`
	ExclusionMode        string  `json:"exclusionMode"` // "auto" | "included" | "excluded"
	InvoiceNumber        string  `json:"invoiceNumber"`
	InvoiceDate          string  `json:"invoiceDate"`
	FCValue              float64 `json:"fcValue"`
	Currency             string  `json:"currency"`
	ArrivalDate          string  `json:"arrivalDate"`
	IsFrozen             bool    `json:"isFrozen"`
}

// MonthlyImportSummaryRow aggregates total FC value per resolved supplier name and currency.
type MonthlyImportSummaryRow struct {
	SupplierName string  `json:"supplierName"`
	Currency     string  `json:"currency"`
	InvoiceCount int     `json:"invoiceCount"`
	TotalFCValue float64 `json:"totalFcValue"`
}

// MonthlyImportCurrencyTotal aggregates the grand total FC value for a single currency.
type MonthlyImportCurrencyTotal struct {
	Currency     string  `json:"currency"`
	InvoiceCount int     `json:"invoiceCount"`
	TotalFCValue float64 `json:"totalFcValue"`
}

// MonthlyImportMissingDateShipment flags an arrived shipment that lacks a usable receipt date.
type MonthlyImportMissingDateShipment struct {
	ShipmentID    string `json:"shipmentId"`
	SupplierID    string `json:"supplierId"`
	SupplierName  string `json:"supplierName"`
	InvoiceNumber string `json:"invoiceNumber"`
	InvoiceDate   string `json:"invoiceDate"`
	Status        string `json:"status"`
	Reason        string `json:"reason"`
}

// MonthlyImportExcludedRow represents an arrived shipment excluded from the payment report
// (either by excluded goods category or manual exclusion) for on-screen audit and restore.
type MonthlyImportExcludedRow struct {
	ShipmentID      string  `json:"shipmentId"`
	SupplierID      string  `json:"supplierId"`
	SupplierName    string  `json:"supplierName"`
	GoodsCategory   string  `json:"goodsCategory"`
	Description     string  `json:"description"`
	InvoiceNumber   string  `json:"invoiceNumber"`
	InvoiceDate     string  `json:"invoiceDate"`
	FCValue         float64 `json:"fcValue"`
	Currency        string  `json:"currency"`
	ArrivalDate     string  `json:"arrivalDate"`
	ExclusionSource string  `json:"exclusionSource"` // "category" | "manual"
	ExclusionReason string  `json:"exclusionReason"`
	IsFrozen        bool    `json:"isFrozen"`
}

// MonthlyImportReport bundles the Annexure rows, Summary rows, currency Grand Totals, MissingDate warnings, and Excluded rows.
type MonthlyImportReport struct {
	Year               int                                `json:"year"`
	Month              int                                `json:"month"`
	MonthLabel         string                             `json:"monthLabel"`
	TotalInvoices      int                                `json:"totalInvoices"`
	UnconfirmedCount   int                                `json:"unconfirmedCount"`
	ExcludedCount      int                                `json:"excludedCount"`
	ExcludedCategories []string                           `json:"excludedCategories"`
	Rows               []MonthlyImportAnnexureRow         `json:"rows"`
	Summary            []MonthlyImportSummaryRow          `json:"summary"`
	GrandTotals        []MonthlyImportCurrencyTotal       `json:"grandTotals"`
	MissingDate        []MonthlyImportMissingDateShipment `json:"missingDate"`
	Excluded           []MonthlyImportExcludedRow         `json:"excluded"`
}

// SetShipmentPaymentReportExclusionRequest sets or clears a shipment's manual payment report exclusion override.
type SetShipmentPaymentReportExclusionRequest struct {
	ShipmentID string `json:"shipmentId"`
	Mode       string `json:"mode"` // "exclude" | "include" | "auto"
}

// SetShipmentPaymentReportExclusionResult returns the updated exclusion state for a shipment.
type SetShipmentPaymentReportExclusionResult struct {
	ShipmentID string `json:"shipmentId"`
	Mode       string `json:"mode"`
	Excluded   bool   `json:"excluded"`
}

// UpdateReportDescriptionRequest updates the persisted shipments.report_description label.
type UpdateReportDescriptionRequest struct {
	ShipmentID  string `json:"shipmentId"`
	Description string `json:"description"`
}

// UpdateReportDescriptionResult returns the persisted report description state for a shipment.
type UpdateReportDescriptionResult struct {
	ShipmentID           string `json:"shipmentId"`
	Description          string `json:"description"`
	DescriptionConfirmed bool   `json:"descriptionConfirmed"`
}
