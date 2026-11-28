package models

// Milestone key constants for the 7-stage Shipment Clearance & Closure Wizard.
const (
	WizardMilestoneReceivedInvoice   = "received_invoice"
	WizardMilestoneBLAWB             = "bl_awb"
	WizardMilestoneBOEFirstCopy      = "boe_first_copy"
	WizardMilestoneBOEFinalCopy      = "boe_final_copy"
	WizardMilestoneDeliveryWarehouse = "delivery_warehouse"
	WizardMilestoneExpenses          = "expenses"
	WizardMilestoneFreeze            = "freeze"
)

// Activity code constants for the 12 canonical clearance activities.
const (
	WizardActivitySupplierInvoice         = "SUPPLIER_INVOICE"
	WizardActivityCommercialInvoiceLines  = "COMMERCIAL_INVOICE_LINES"
	WizardActivitySupplierPayment         = "SUPPLIER_PAYMENT"
	WizardActivityBLAWBDetails            = "BL_AWB_DETAILS"
	WizardActivityBOEFirstCopy            = "BOE_FIRST_COPY"
	WizardActivityCustomsDutyPayment      = "CUSTOMS_DUTY_PAYMENT"
	WizardActivityBOEFinalCopy            = "BOE_FINAL_COPY"
	WizardActivityFreightLinerCharges     = "FREIGHT_LINER_CHARGES"
	WizardActivityDeliveryOrder           = "DELIVERY_ORDER"
	WizardActivityCargoRoutingAndDelivery = "CARGO_ROUTING_AND_DELIVERY"
	WizardActivityExpensesEntry           = "EXPENSES_ENTRY"
	WizardActivityShipmentFreeze          = "SHIPMENT_FREEZE"
)

// Activity and overall workflow status constants.
const (
	WizardStatusPending    = "PENDING"
	WizardStatusInProgress = "IN_PROGRESS"
	WizardStatusCompleted  = "COMPLETED"
	WizardStatusOptional   = "OPTIONAL"
	WizardStatusBlocked    = "BLOCKED"

	WizardOverallInProgress    = "IN_PROGRESS"
	WizardOverallReadyToFreeze = "READY_TO_FREEZE"
	WizardOverallFrozen        = "FROZEN"
)

// ShipmentWizardListFilter specifies search and status filters for the resumable wizard queue.
type ShipmentWizardListFilter struct {
	Search     string `json:"search,omitempty"`
	Status     string `json:"status,omitempty"` // "", "all", "in_progress", "in_warehouse", "do_hold", "ready_to_freeze", "frozen"
	SupplierID string `json:"supplierId,omitempty"`
	StepKey    string `json:"stepKey,omitempty"`
}

// ShipmentWizardSummary represents one shipment row in the resumable Shipment Wizard queue.
type ShipmentWizardSummary struct {
	ShipmentID               string  `json:"shipmentId"`
	WorkflowID               string  `json:"workflowId,omitempty"`
	SupplierID               string  `json:"supplierId"`
	SupplierName             string  `json:"supplierName"`
	InvoiceNumber            string  `json:"invoiceNumber"`
	InvoiceDate              string  `json:"invoiceDate"`
	InvoiceValue             float64 `json:"invoiceValue"`
	InvoiceCurrency          string  `json:"invoiceCurrency"`
	ShipmentStatus           string  `json:"shipmentStatus"`
	CurrentStepKey           string  `json:"currentStepKey"`
	OverallStatus            string  `json:"overallStatus"` // IN_PROGRESS, READY_TO_FREEZE, FROZEN
	CompletedCount           int     `json:"completedCount"`
	OptionalCount            int     `json:"optionalCount"`
	BlockedCount             int     `json:"blockedCount"`
	PendingCount             int     `json:"pendingCount"`
	InProgressCount          int     `json:"inProgressCount"`
	TotalTrackedCount        int     `json:"totalTrackedCount"`
	CompletionPercent        int     `json:"completionPercent"`
	CompletedMilestones      int     `json:"completedMilestones"`
	TotalMilestones          int     `json:"totalMilestones"`
	BENumber                 string  `json:"beNumber,omitempty"`
	BOEStage                 string  `json:"boeStage,omitempty"`
	DOStatus                 string  `json:"doStatus,omitempty"`
	FreightLinerChargeStatus string  `json:"freightLinerChargeStatus,omitempty"`
	InWarehouse              bool    `json:"inWarehouse"`
	IsFrozen                 bool    `json:"isFrozen"`
	LastSyncedAt             string  `json:"lastSyncedAt,omitempty"`
}

// WizardMilestoneSummary aggregates completion progress for one of the 7 wizard milestones.
type WizardMilestoneSummary struct {
	MilestoneKey   string `json:"milestoneKey"`
	Title          string `json:"title"`
	StepNumber     int    `json:"stepNumber"`
	Status         string `json:"status"` // PENDING, IN_PROGRESS, COMPLETED, OPTIONAL, BLOCKED
	CompletedCount int    `json:"completedCount"`
	TotalCount     int    `json:"totalCount"`
}

// WizardActivityState represents a persisted and live-reconciled clearance activity.
type WizardActivityState struct {
	ID              string `json:"id"`
	WorkflowID      string `json:"workflowId"`
	ShipmentID      string `json:"shipmentId"`
	MilestoneKey    string `json:"milestoneKey"`
	ActivityCode    string `json:"activityCode"`
	Label           string `json:"label"`
	Status          string `json:"status"`        // PENDING, IN_PROGRESS, COMPLETED, OPTIONAL, BLOCKED
	DerivedStatus   string `json:"derivedStatus"` // Live canonical status before pinned override
	IsStatusPinned  bool   `json:"isStatusPinned"`
	IsInformational bool   `json:"isInformational"` // true for SUPPLIER_PAYMENT (excluded from Freeze Readiness)
	BlockerReason   string `json:"blockerReason,omitempty"`
	Notes           string `json:"notes,omitempty"`
	CompletedAt     string `json:"completedAt,omitempty"`
	CompletedBy     string `json:"completedBy,omitempty"`
	UpdatedAt       string `json:"updatedAt,omitempty"`
	UpdatedBy       string `json:"updatedBy,omitempty"`
}

// WizardInvoiceRef summarizes a commercial invoice attached to the shipment.
type WizardInvoiceRef struct {
	ID                   string  `json:"id"`
	ShipmentID           string  `json:"shipmentId"`
	Status               string  `json:"status"` // Draft, Finalized
	LineCount            int     `json:"lineCount"`
	ComputedTotal        float64 `json:"computedTotal"`
	LineTotalDecimals    int     `json:"lineTotalDecimals"`
	InvoiceTotalDecimals int     `json:"invoiceTotalDecimals"`
	POID                 string  `json:"poId,omitempty"`
}

// WizardPaymentRef summarizes a read-only supplier payment allocation linked to the shipment or its invoices.
type WizardPaymentRef struct {
	AllocationID    string  `json:"allocationId"`
	PaymentID       string  `json:"paymentId"`
	VoucherNumber   string  `json:"voucherNumber"`
	PaymentDate     string  `json:"paymentDate"`
	PaymentType     string  `json:"paymentType"`
	PaymentMode     string  `json:"paymentMode"`
	Currency        string  `json:"currency"`
	ReferenceNumber string  `json:"referenceNumber,omitempty"`
	PaymentStatus   string  `json:"paymentStatus"` // DRAFT, PROCESSED, CANCELLED
	POID            string  `json:"poId,omitempty"`
	PONumber        string  `json:"poNumber,omitempty"`
	InvoiceID       string  `json:"invoiceId,omitempty"`
	ShipmentID      string  `json:"shipmentId,omitempty"`
	GrossAmount     float64 `json:"grossAmount"`
	AdvanceAdjusted float64 `json:"advanceAdjusted"`
	Deductions      float64 `json:"deductions"`
	NetPaidAmount   float64 `json:"netPaidAmount"`
}

// WizardBOERef summarizes the 1:1 linked BOE detail record and latest BOE duty calculation.
type WizardBOERef struct {
	BOEID                string  `json:"boeId,omitempty"`
	BENumber             string  `json:"beNumber,omitempty"`
	BEDate               string  `json:"beDate,omitempty"`
	Location             string  `json:"location,omitempty"`
	BOEStage             string  `json:"boeStage,omitempty"`
	FirstCopyDate        string  `json:"firstCopyDate,omitempty"`
	FinalCopyDate        string  `json:"finalCopyDate,omitempty"`
	OOCDate              string  `json:"oocDate,omitempty"`
	TotalAssessmentValue float64 `json:"totalAssessmentValue"`
	DutyAmount           float64 `json:"dutyAmount"`
	PaymentDate          string  `json:"paymentDate,omitempty"`
	DutyPaid             float64 `json:"dutyPaid"`
	ChallanNumber        string  `json:"challanNumber,omitempty"`
	RefID                string  `json:"refId,omitempty"`
	TransactionID        string  `json:"transactionId,omitempty"`
	CalculationID        string  `json:"calculationId,omitempty"`
	CalculationStatus    string  `json:"calculationStatus,omitempty"`
	HasCalculation       bool    `json:"hasCalculation"`
	ExchangeRate         float64 `json:"exchangeRate"`
	FreightCost          float64 `json:"freightCost"`
	EXWCost              float64 `json:"exwCost"`
	Interest             float64 `json:"interest"`
	AssessableTotal      float64 `json:"assessableTotal"`
	CustomsDutyTotal     float64 `json:"customsDutyTotal"`
	CashCustomsDutyTotal float64 `json:"cashCustomsDutyTotal"`
}

// WizardExpenseRef summarizes an active expense invoice linked to the shipment.
type WizardExpenseRef struct {
	ID                    string  `json:"id"`
	ShipmentID            string  `json:"shipmentId"`
	ServiceProviderID     string  `json:"serviceProviderId"`
	ServiceProviderName   string  `json:"serviceProviderName"`
	InvoiceNo             string  `json:"invoiceNo"`
	InvoiceDate           string  `json:"invoiceDate"`
	Currency              string  `json:"currency"`
	IsPaidByClearingAgent bool    `json:"isPaidByClearingAgent"`
	ClearingAgentName     string  `json:"clearingAgentName,omitempty"`
	CHAReimburseInvoiceNo string  `json:"chaReimburseInvoiceNo,omitempty"`
	TotalAmountPaise      int64   `json:"totalAmountPaise"`
	NetAmountPaise        int64   `json:"netAmountPaise"`
	TotalAmountINR        float64 `json:"totalAmountInr"`
	NetAmountINR          float64 `json:"netAmountInr"`
	LineCount             int     `json:"lineCount"`
	Remarks               string  `json:"remarks,omitempty"`
}

// FreezeReadinessReport captures unresolved operational/customs/expense items prior to shipment freeze.
// Informational-only activities (SUPPLIER_PAYMENT) are always excluded from warnings and blockers.
type FreezeReadinessReport struct {
	ShipmentID              string                `json:"shipmentId"`
	IsFrozen                bool                  `json:"isFrozen"`
	CanFreezeWithoutWarning bool                  `json:"canFreezeWithoutWarning"`
	RequiresOverride        bool                  `json:"requiresOverride"`
	CompletedCount          int                   `json:"completedCount"`
	OptionalCount           int                   `json:"optionalCount"`
	PendingCount            int                   `json:"pendingCount"`
	BlockedCount            int                   `json:"blockedCount"`
	PendingItems            []WizardActivityState `json:"pendingItems"`
	BlockedItems            []WizardActivityState `json:"blockedItems"`
	ExcludedInformational   []string              `json:"excludedInformational"`
	SupplierPaymentStatus   string                `json:"supplierPaymentStatus"`
}

// ShipmentWizardState is the complete hydrated dossier returned by GetWizardState and mutation methods.
type ShipmentWizardState struct {
	WorkflowID              string                   `json:"workflowId"`
	Shipment                Shipment                 `json:"shipment"`
	CurrentStepKey          string                   `json:"currentStepKey"`
	OverallStatus           string                   `json:"overallStatus"`
	FreezeOverrideConfirmed bool                     `json:"freezeOverrideConfirmed"`
	FreezeOverrideReason    string                   `json:"freezeOverrideReason,omitempty"`
	LastSyncedAt            string                   `json:"lastSyncedAt"`
	CompletionPercent       int                      `json:"completionPercent"`
	Milestones              []WizardMilestoneSummary `json:"milestones"`
	Activities              []WizardActivityState    `json:"activities"`
	Invoices                []WizardInvoiceRef       `json:"invoices"`
	Payments                []WizardPaymentRef       `json:"payments"`
	SupplierPaymentPaid     float64                  `json:"supplierPaymentPaid"`
	SupplierPaymentPending  float64                  `json:"supplierPaymentPending"`
	BOE                     *WizardBOERef            `json:"boe,omitempty"`
	BOEAttachments          []BOEAttachment          `json:"boeAttachments"`
	Containers              []ShipmentContainer      `json:"containers"`
	Expenses                []WizardExpenseRef       `json:"expenses"`
	TotalExpensesPaise      int64                    `json:"totalExpensesPaise"`
	FreezeReadiness         FreezeReadinessReport    `json:"freezeReadiness"`
}

// SetWizardActivityStatusRequest updates or unpins an independent activity's workflow status.
type SetWizardActivityStatusRequest struct {
	ShipmentID    string  `json:"shipmentId"`
	ActivityCode  string  `json:"activityCode"`
	Status        string  `json:"status"` // OPTIONAL, BLOCKED, COMPLETED (or PENDING when Unpin=true)
	BlockerReason string  `json:"blockerReason,omitempty"`
	Notes         *string `json:"notes,omitempty"`
	Unpin         bool    `json:"unpin,omitempty"`
}

// SaveWizardInvoiceHeaderRequest creates or updates Milestone 1 supplier invoice header fields on shipments.
type SaveWizardInvoiceHeaderRequest struct {
	ShipmentID      string  `json:"shipmentId,omitempty"`
	SupplierID      string  `json:"supplierId"`
	SupplierName    string  `json:"supplierName,omitempty"`
	InvoiceNumber   string  `json:"invoiceNumber"`
	InvoiceDate     string  `json:"invoiceDate"`
	GoodsCategory   string  `json:"goodsCategory"`
	InvoiceValue    float64 `json:"invoiceValue"`
	InvoiceCurrency string  `json:"invoiceCurrency"`
	Incoterm        string  `json:"incoterm"`
	Status          string  `json:"status,omitempty"`
}

// SaveWizardBLAWBRequest updates Milestone 2 BL/AWB, transit dates, forwarder, and upserts containers.
type SaveWizardBLAWBRequest struct {
	ShipmentID          string                   `json:"shipmentId"`
	ShipmentMode        string                   `json:"shipmentMode"`
	ShipmentType        string                   `json:"shipmentType"`
	BLAWBNumber         string                   `json:"blAwbNumber"`
	BLAWBDate           string                   `json:"blAwbDate"`
	ForwarderName       string                   `json:"forwarderName"`
	VesselName          string                   `json:"vesselName"`
	ContainerNumber     string                   `json:"containerNumber"`
	GrossWeightKg       float64                  `json:"grossWeightKg"`
	ETD                 string                   `json:"etd"`
	ETA                 string                   `json:"eta"`
	PlannedETD          string                   `json:"plannedEtd,omitempty"`
	ActualETD           string                   `json:"actualEtd,omitempty"`
	PlannedETA          string                   `json:"plannedEta,omitempty"`
	RevisedETA          string                   `json:"revisedEta,omitempty"`
	ActualETA           string                   `json:"actualEta,omitempty"`
	VesselDischargeDate string                   `json:"vesselDischargeDate,omitempty"`
	Containers          []ShipmentContainerInput `json:"containers,omitempty"`
}

// SaveWizardBOEFirstCopyRequest captures Milestone 3 BOE First Copy (BE Number & Date + optional Port/CHA)
// and creates or links a strict 1:1 boe_details row.
type SaveWizardBOEFirstCopyRequest struct {
	ShipmentID    string `json:"shipmentId"`
	BOEID         string `json:"boeId,omitempty"`
	BENumber      string `json:"beNumber"`
	BEDate        string `json:"beDate"`
	Location      string `json:"location,omitempty"`
	CHAName       string `json:"chaName,omitempty"`
	FirstCopyDate string `json:"firstCopyDate,omitempty"`
}

// SaveWizardDutyPaymentRequest records Milestone 3 customs duty payment details on the linked boe_details row.
type SaveWizardDutyPaymentRequest struct {
	ShipmentID    string  `json:"shipmentId"`
	BOEID         string  `json:"boeId,omitempty"`
	PaymentDate   string  `json:"paymentDate"`
	DutyPaid      float64 `json:"dutyPaid"`
	ChallanNumber string  `json:"challanNumber"`
	RefID         string  `json:"refId,omitempty"`
	TransactionID string  `json:"transactionId,omitempty"`
}

// SaveWizardBOEFinalCopyRequest promotes the linked BOE to FINAL_COPY and syncs OOC date to shipments.
type SaveWizardBOEFinalCopyRequest struct {
	ShipmentID           string   `json:"shipmentId"`
	BOEID                string   `json:"boeId,omitempty"`
	BENumber             string   `json:"beNumber,omitempty"`
	BEDate               string   `json:"beDate,omitempty"`
	Location             string   `json:"location,omitempty"`
	FinalCopyDate        string   `json:"finalCopyDate"`
	OOCDate              string   `json:"oocDate"`
	TotalAssessmentValue *float64 `json:"totalAssessmentValue,omitempty"`
	DutyAmount           *float64 `json:"dutyAmount,omitempty"`
}

// SaveWizardFreightAndDORequest updates Milestone 4 Freight/Liner charges and Delivery Order (DO) status.
type SaveWizardFreightAndDORequest struct {
	ShipmentID               string `json:"shipmentId"`
	FreightLinerChargeStatus string `json:"freightLinerChargeStatus,omitempty"` // PENDING, PAID, NOT_REQUIRED
	FreightLinerPaidDate     string `json:"freightLinerPaidDate,omitempty"`
	FreightLinerNotes        string `json:"freightLinerNotes,omitempty"`
	DOStatus                 string `json:"doStatus,omitempty"` // PENDING, HOLD_CHARGES, RELEASED, NOT_REQUIRED
	DONumber                 string `json:"doNumber,omitempty"`
	DOReleaseDate            string `json:"doReleaseDate,omitempty"`
}

// SaveWizardDeliveryRequest executes Milestone 5 Direct Delivery, Move to Warehouse (with LCL/Air auto-lot),
// or Dispatch from Warehouse via ContainerRepository.ProcessMovement.
type SaveWizardDeliveryRequest struct {
	ShipmentID          string   `json:"shipmentId"`
	ActionType          string   `json:"actionType"` // DIRECT_DELIVER, MOVE_TO_WAREHOUSE, DISPATCH_FROM_WAREHOUSE
	ContainerIDs        []string `json:"containerIds,omitempty"`
	WarehouseName       string   `json:"warehouseName,omitempty"`
	GateInDate          string   `json:"gateInDate,omitempty"`
	GateOutDate         string   `json:"gateOutDate,omitempty"`
	FreeDaysAllowed     int      `json:"freeDaysAllowed,omitempty"`
	StorageRatePerDay   float64  `json:"storageRatePerDay,omitempty"`
	DateOfDelivery      string   `json:"dateOfDelivery,omitempty"`
	FactoryDeliveryDate string   `json:"factoryDeliveryDate,omitempty"`
	TransporterName     string   `json:"transporterName,omitempty"`
	VehicleNumber       string   `json:"vehicleNumber,omitempty"`
	LRNumber            string   `json:"lrNumber,omitempty"`
	EmptyReturnDate     string   `json:"emptyReturnDate,omitempty"`
	Remarks             string   `json:"remarks,omitempty"`
}

// FreezeWizardRequest freezes a shipment at Milestone 7, requiring explicit confirmation when operational items remain unresolved.
type FreezeWizardRequest struct {
	ShipmentID              string `json:"shipmentId"`
	ConfirmIncompleteFreeze bool   `json:"confirmIncompleteFreeze"`
	OverrideReason          string `json:"overrideReason,omitempty"`
}
