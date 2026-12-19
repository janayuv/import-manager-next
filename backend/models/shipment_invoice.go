package models

// Shipment mirrors a row in shipments joined with supplier_name.
type Shipment struct {
	ID              string  `json:"id"`
	SupplierID      string  `json:"supplierId"`
	SupplierName    string  `json:"supplierName,omitempty"`
	InvoiceNumber   string  `json:"invoiceNumber"`
	InvoiceDate     string  `json:"invoiceDate"`
	GoodsCategory   string  `json:"goodsCategory"`
	InvoiceValue    float64 `json:"invoiceValue"`
	InvoiceCurrency string  `json:"invoiceCurrency"`
	Incoterm        string  `json:"incoterm"`
	ShipmentMode    string  `json:"shipmentMode"`
	ShipmentType    string  `json:"shipmentType"`
	BLAWBNumber     string  `json:"blAwbNumber"`
	BLAWBDate       string  `json:"blAwbDate"`
	VesselName      string  `json:"vesselName"`
	ContainerNumber string  `json:"containerNumber"`
	GrossWeightKg   float64 `json:"grossWeightKg"`
	ETD                 string  `json:"etd"`
	ETA                 string  `json:"eta"`
	PlannedETD          string  `json:"plannedEtd,omitempty"`
	ActualETD           string  `json:"actualEtd,omitempty"`
	PlannedETA          string  `json:"plannedEta,omitempty"`
	RevisedETA          string  `json:"revisedEta,omitempty"`
	ActualETA           string  `json:"actualEta,omitempty"`
	VesselDischargeDate      string  `json:"vesselDischargeDate,omitempty"`
	CustomsOOCDate           string  `json:"customsOocDate,omitempty"`
	FactoryDeliveryDate      string  `json:"factoryDeliveryDate,omitempty"`
	EmptyReturnDate          string  `json:"emptyReturnDate,omitempty"`
	BOEID                    string  `json:"boeId,omitempty"`
	ForwarderName            string  `json:"forwarderName,omitempty"`
	CHAName                  string  `json:"chaName,omitempty"`
	DONumber                 string  `json:"doNumber,omitempty"`
	DOReleaseDate            string  `json:"doReleaseDate,omitempty"`
	DOStatus                 string  `json:"doStatus,omitempty"`
	FreightLinerChargeStatus string  `json:"freightLinerChargeStatus,omitempty"`
	FreightLinerPaidDate     string  `json:"freightLinerPaidDate,omitempty"`
	FreightLinerNotes        string  `json:"freightLinerNotes,omitempty"`
	Status                   string  `json:"status"`
	DateOfDelivery           string  `json:"dateOfDelivery"`
	IsFrozen                 bool    `json:"isFrozen"`
	IsBOEFinalized           bool    `json:"isBoeFinalized,omitempty"`
	CreatedAt                string  `json:"createdAt"`
}

// ShipmentInput carries fields for creating or updating a shipment.
type ShipmentInput struct {
	ID                       string                   `json:"id,omitempty"`
	SupplierID               string                   `json:"supplierId"`
	SupplierName             string                   `json:"supplierName,omitempty"`
	InvoiceNumber            string                   `json:"invoiceNumber"`
	InvoiceDate              string                   `json:"invoiceDate"`
	GoodsCategory            string                   `json:"goodsCategory"`
	InvoiceValue             float64                  `json:"invoiceValue"`
	InvoiceCurrency          string                   `json:"invoiceCurrency"`
	Incoterm                 string                   `json:"incoterm"`
	ShipmentMode             string                   `json:"shipmentMode"`
	ShipmentType             string                   `json:"shipmentType"`
	BLAWBNumber              string                   `json:"blAwbNumber"`
	BLAWBDate                string                   `json:"blAwbDate"`
	VesselName               string                   `json:"vesselName"`
	ContainerNumber          string                   `json:"containerNumber"`
	GrossWeightKg            float64                  `json:"grossWeightKg"`
	ETD                      string                   `json:"etd"`
	ETA                      string                   `json:"eta"`
	PlannedETD               string                   `json:"plannedEtd,omitempty"`
	ActualETD                string                   `json:"actualEtd,omitempty"`
	PlannedETA               string                   `json:"plannedEta,omitempty"`
	RevisedETA               string                   `json:"revisedEta,omitempty"`
	ActualETA                string                   `json:"actualEta,omitempty"`
	VesselDischargeDate      string                   `json:"vesselDischargeDate,omitempty"`
	CustomsOOCDate           string                   `json:"customsOocDate,omitempty"`
	FactoryDeliveryDate      string                   `json:"factoryDeliveryDate,omitempty"`
	EmptyReturnDate          string                   `json:"emptyReturnDate,omitempty"`
	BOEID                    string                   `json:"boeId,omitempty"`
	ForwarderName            string                   `json:"forwarderName,omitempty"`
	CHAName                  string                   `json:"chaName,omitempty"`
	DONumber                 string                   `json:"doNumber,omitempty"`
	DOReleaseDate            string                   `json:"doReleaseDate,omitempty"`
	DOStatus                 string                   `json:"doStatus,omitempty"`
	FreightLinerChargeStatus string                   `json:"freightLinerChargeStatus,omitempty"`
	FreightLinerPaidDate     string                   `json:"freightLinerPaidDate,omitempty"`
	FreightLinerNotes        string                   `json:"freightLinerNotes,omitempty"`
	Status                   string                   `json:"status"`
	DateOfDelivery           string                   `json:"dateOfDelivery"`
	Containers               []ShipmentContainerInput `json:"containers,omitempty"`
	SyncContainers           bool                     `json:"syncContainers,omitempty"`
}

// ShipmentPageRequest filters, sorts, and paginates shipments.
type ShipmentPageRequest struct {
	Search     string `json:"search"`
	SupplierID string `json:"supplierId"`
	Status     string `json:"status"`
	FrozenOnly bool   `json:"frozenOnly"`
	SortBy     string `json:"sortBy"`
	SortDir    string `json:"sortDir"`
	Page       int    `json:"page"`
	PageSize   int    `json:"pageSize"`
}

// ShipmentPage returns paginated shipment records and totals.
type ShipmentPage struct {
	Items      []Shipment `json:"items"`
	TotalCount int        `json:"totalCount"`
	Page       int        `json:"page"`
	PageSize   int        `json:"pageSize"`
}

// ShipmentLinkedBOE summarizes a linked row in boe_details for shipment inspection.
type ShipmentLinkedBOE struct {
	ID          string  `json:"id"`
	BENumber    string  `json:"beNumber"`
	BEDate      string  `json:"beDate"`
	Location    string  `json:"location"`
	DutyAmount  float64 `json:"dutyAmount"`
	DutyPaid    float64 `json:"dutyPaid"`
	ReconStatus string  `json:"reconStatus"`
	BOEStage    string  `json:"boeStage,omitempty"`
}

// ShipmentLinkedExpense summarizes a linked row in expenses for shipment inspection.
type ShipmentLinkedExpense struct {
	ID          string  `json:"id"`
	ExpenseType string  `json:"expenseType"`
	Amount      float64 `json:"amount"`
	TotalAmount float64 `json:"totalAmount"`
	Remarks     string  `json:"remarks"`
}

// ShipmentDetail bundles a shipment with related invoices, BOEs, expenses, and containers.
type ShipmentDetail struct {
	Shipment   Shipment                `json:"shipment"`
	Invoices   []InvoiceSummary        `json:"invoices"`
	BOEs       []ShipmentLinkedBOE     `json:"boes"`
	Expenses   []ShipmentLinkedExpense `json:"expenses"`
	Containers []ShipmentContainer     `json:"containers"`
}

// InvoiceSummary represents a row in invoices enriched with shipment and line totals.
type InvoiceSummary struct {
	ID                   string  `json:"id"`
	ShipmentID           string  `json:"shipmentId"`
	SupplierID           string  `json:"supplierId"`
	SupplierName         string  `json:"supplierName"`
	InvoiceNumber        string  `json:"invoiceNumber"`
	InvoiceDate          string  `json:"invoiceDate"`
	Currency             string  `json:"currency"`
	ShipmentInvoiceValue float64 `json:"shipmentInvoiceValue"`
	ComputedTotal        float64 `json:"computedTotal"`
	LineCount            int     `json:"lineCount"`
	Status               string  `json:"status"`
	LineTotalDecimals    int     `json:"lineTotalDecimals"`
	InvoiceTotalDecimals int     `json:"invoiceTotalDecimals"`
	ShipmentFrozen       bool    `json:"shipmentFrozen"`
}

// InvoiceLineItem mirrors an enriched row in invoice_line_items.
type InvoiceLineItem struct {
	ID              string  `json:"id"`
	InvoiceID       string  `json:"invoiceId"`
	ItemID            string  `json:"itemId"`
	ContainerID       string  `json:"containerId,omitempty"`
	ContainerNumber   string  `json:"containerNumber,omitempty"`
	ContainerSizeType string  `json:"containerSizeType,omitempty"`
	PartNumber        string  `json:"partNumber"`
	ItemDescription string  `json:"itemDescription"`
	Unit            string  `json:"unit"`
	HSNCode         string  `json:"hsnCode"`
	Quantity        float64 `json:"quantity"`
	UnitPrice       float64 `json:"unitPrice"`
	MasterUnitPrice float64 `json:"masterUnitPrice"`
	LineTotal       float64 `json:"lineTotal"`
	DutyPercent     float64 `json:"dutyPercent"`
	SWSPercent      float64 `json:"swsPercent"`
	IGSTPercent     float64 `json:"igstPercent"`
	PriceDiverged   bool    `json:"priceDiverged"`
}

// InvoiceDetail holds full invoice header context and enriched line items.
type InvoiceDetail struct {
	Invoice InvoiceSummary    `json:"invoice"`
	Lines   []InvoiceLineItem `json:"lines"`
}

// InvoiceLineInput carries a line item payload sent from the 3-step Invoice Wizard.
type InvoiceLineInput struct {
	ItemID      string  `json:"itemId"`
	ContainerID string  `json:"containerId,omitempty"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   float64 `json:"unitPrice"`
	DutyPercent float64 `json:"dutyPercent"`
	SWSPercent  float64 `json:"swsPercent"`
	IGSTPercent float64 `json:"igstPercent"`
}

// SaveInvoiceRequest submits a Draft or Finalized commercial invoice from the Invoice Wizard.
type SaveInvoiceRequest struct {
	InvoiceID            string             `json:"invoiceId,omitempty"`
	ShipmentID           string             `json:"shipmentId"`
	Finalize             bool               `json:"finalize"`
	FreezeShipment       bool               `json:"freezeShipment"`
	LineTotalDecimals    int                `json:"lineTotalDecimals"`
	InvoiceTotalDecimals int                `json:"invoiceTotalDecimals"`
	Lines                []InvoiceLineInput `json:"lines"`
}

// TransitShipmentItem represents one row in the Import Shipment Transit Details tracker.
type TransitShipmentItem struct {
	SNo             int      `json:"sNo"`
	ID              string   `json:"id"`
	SupplierID      string   `json:"supplierId"`
	SupplierName    string   `json:"supplierName"`
	InvoiceNumber   string   `json:"invoiceNumber"`
	InvoiceDate     string   `json:"invoiceDate"`
	VesselVoyage    string   `json:"vesselVoyage"`
	ETD             string   `json:"etd"`
	ETA             string   `json:"eta"`
	TransitDays     *int     `json:"transitDays"`
	Status          string   `json:"status"` // "In Transit", "Arrived", "Delayed", "Pending"
	Remarks         string   `json:"remarks"`
	DateOfDelivery  string   `json:"dateOfDelivery,omitempty"`
	BLAWBNumber     string   `json:"blAwbNumber,omitempty"`
	ContainerNumber string   `json:"containerNumber,omitempty"`
	GrossWeightKg   float64  `json:"grossWeightKg,omitempty"`
	InvoiceValue    float64  `json:"invoiceValue,omitempty"`
	InvoiceCurrency string   `json:"invoiceCurrency,omitempty"`
}

// TransitShipmentSummary captures KPI overview metrics based on tracker entries.
type TransitShipmentSummary struct {
	TotalShipments        int     `json:"totalShipments"`
	InTransit             int     `json:"inTransit"`
	Arrived               int     `json:"arrived"`
	Delayed               int     `json:"delayed"`
	Pending               int     `json:"pending"`
	AveragePlannedTransit float64 `json:"averagePlannedTransit"`
}

// TransitStatusCount captures status breakdown item.
type TransitStatusCount struct {
	Status string  `json:"status"`
	Count  int     `json:"count"`
	Pct    float64 `json:"pct"`
}

// TransitShipmentFilter specifies filtering criteria for transit shipment view.
type TransitShipmentFilter struct {
	Search     string `json:"search,omitempty"`
	SupplierID string `json:"supplierId,omitempty"`
	Status     string `json:"status,omitempty"` // "all", "in-transit", "arrived", "delayed", "pending"
	StartDate  string `json:"startDate,omitempty"`
	EndDate    string `json:"endDate,omitempty"`
}

// TransitShipmentReport bundles summary, status breakdown, and tracker items.
type TransitShipmentReport struct {
	Summary   TransitShipmentSummary `json:"summary"`
	Breakdown []TransitStatusCount   `json:"breakdown"`
	Items     []TransitShipmentItem  `json:"items"`
}

// ParsedPasteLine represents one parsed and Item-Master-matched row from multi-line clipboard paste.
type ParsedPasteLine struct {
	Row             int     `json:"row"`
	PartNumber      string  `json:"partNumber"`
	ItemID          string  `json:"itemId"`
	ItemDescription string  `json:"itemDescription"`
	Unit            string  `json:"unit"`
	Quantity        float64 `json:"quantity"`
	UnitPrice       float64 `json:"unitPrice"`
	MasterUnitPrice float64 `json:"masterUnitPrice"`
	DutyPercent     float64 `json:"dutyPercent"`
	SWSPercent      float64 `json:"swsPercent"`
	IGSTPercent     float64 `json:"igstPercent"`
	PriceDiverged   bool    `json:"priceDiverged"`
	Matched         bool    `json:"matched"`
	Error           string  `json:"error,omitempty"`
}
