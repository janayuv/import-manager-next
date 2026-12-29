package models

// PurchaseOrder mirrors a row in purchase_orders with supplier metadata and computed financial balances.
type PurchaseOrder struct {
	ID                   string                 `json:"id"`
	PONumber             string                 `json:"poNumber"`
	PODate               string                 `json:"poDate"`
	SupplierID           string                 `json:"supplierId"`
	SupplierName         string                 `json:"supplierName,omitempty"`
	Currency             string                 `json:"currency"`
	ExchangeRate         float64                `json:"exchangeRate"`
	Incoterm             string                 `json:"incoterm"`
	PaymentTermsPreset   string                 `json:"paymentTermsPreset"` // "100_ADVANCE", "40_40_20", "30_30_40", "50_50", "CUSTOM"
	PaymentTermsDesc     string                 `json:"paymentTermsDesc"`
	TotalAmount          float64                `json:"totalAmount"`
	Status               string                 `json:"status"` // "DRAFT", "CONFIRMED", "PARTIALLY_PAID", "FULLY_PAID", "COMPLETED", "CANCELLED"
	ExpectedDeliveryDate string                 `json:"expectedDeliveryDate,omitempty"`
	Notes                string                 `json:"notes,omitempty"`
	AdvanceRequired      float64                `json:"advanceRequired"`
	AdvancePaid          float64                `json:"advancePaid"`
	AdvanceBalance       float64                `json:"advanceBalance"`
	TotalPaid            float64                `json:"totalPaid"`
	TotalBalance         float64                `json:"totalBalance"`
	LineItems            []POLineItem           `json:"lineItems,omitempty"`
	Milestones           []POPaymentMilestone   `json:"milestones,omitempty"`
	CreatedAt            string                 `json:"createdAt"`
	UpdatedAt            string                 `json:"updatedAt"`
}

// POLineItem mirrors a row in po_line_items with tracking metrics.
type POLineItem struct {
	ID                     string  `json:"id"`
	POID                   string  `json:"poId"`
	ItemID                 string  `json:"itemId,omitempty"`
	PartNumber             string  `json:"partNumber"`
	ItemDescription        string  `json:"itemDescription"`
	Quantity               float64 `json:"quantity"`
	Unit                   string  `json:"unit"`
	UnitPrice              float64 `json:"unitPrice"`
	LineTotal              float64 `json:"lineTotal"`
	HSNCode                string  `json:"hsnCode,omitempty"`
	ReceivedQuantity       float64 `json:"receivedQuantity"`
	PendingQuantity        float64 `json:"pendingQuantity"`
	AdvanceCoveredQuantity float64 `json:"advanceCoveredQuantity"`
	AdvancePendingQuantity float64 `json:"advancePendingQuantity"`
	FulfillmentStatus      string  `json:"fulfillmentStatus"` // "AWAITING_SHIPMENT", "PARTIALLY_RECEIVED", "FULLY_RECEIVED", "OVER_SUPPLIED"
}

// POPaymentMilestone represents a staged milestone payment (e.g. 40% Advance, 40% on BL, 20% on Delivery).
type POPaymentMilestone struct {
	ID            string  `json:"id"`
	POID          string  `json:"poId"`
	Sequence      int     `json:"sequence"`
	MilestoneName string  `json:"milestoneName"`
	StageType     string  `json:"stageType"` // "ADVANCE", "ON_DISPATCH", "ON_DELIVERY", "CUSTOM"
	Percentage    float64 `json:"percentage"`
	Amount        float64 `json:"amount"`
	PaidAmount    float64 `json:"paidAmount"`
	BalanceAmount float64 `json:"balanceAmount"`
	DueDate       string  `json:"dueDate,omitempty"`
	Status        string  `json:"status"` // "PENDING", "PARTIALLY_PAID", "PAID"
	Notes         string  `json:"notes,omitempty"`
}

// POLineItemInput carries line item data for creating or editing a PO.
type POLineItemInput struct {
	ItemID          string  `json:"itemId,omitempty"`
	PartNumber      string  `json:"partNumber"`
	ItemDescription string  `json:"itemDescription"`
	Quantity        float64 `json:"quantity"`
	Unit            string  `json:"unit"`
	UnitPrice       float64 `json:"unitPrice"`
	HSNCode         string  `json:"hsnCode,omitempty"`
}

// POMilestoneInput carries staged milestone data for a PO.
type POMilestoneInput struct {
	Sequence      int     `json:"sequence"`
	MilestoneName string  `json:"milestoneName"`
	StageType     string  `json:"stageType"`
	Percentage    float64 `json:"percentage"`
	DueDate       string  `json:"dueDate,omitempty"`
	Notes         string  `json:"notes,omitempty"`
}

// PurchaseOrderInput submits or updates a complete Purchase Order dossier.
type PurchaseOrderInput struct {
	ID                   string             `json:"id,omitempty"`
	PONumber             string             `json:"poNumber"`
	PODate               string             `json:"poDate"`
	SupplierID           string             `json:"supplierId"`
	Currency             string             `json:"currency"`
	ExchangeRate         float64            `json:"exchangeRate"`
	Incoterm             string             `json:"incoterm"`
	PaymentTermsPreset   string             `json:"paymentTermsPreset"`
	PaymentTermsDesc     string             `json:"paymentTermsDesc,omitempty"`
	Status               string             `json:"status,omitempty"`
	ExpectedDeliveryDate string             `json:"expectedDeliveryDate,omitempty"`
	Notes                string             `json:"notes,omitempty"`
	LineItems            []POLineItemInput  `json:"lineItems"`
	Milestones           []POMilestoneInput `json:"milestones,omitempty"`
}

// PurchaseOrderPageRequest specifies filters, sorting, and pagination for POs.
type PurchaseOrderPageRequest struct {
	Search     string `json:"search,omitempty"`
	SupplierID string `json:"supplierId,omitempty"`
	Status     string `json:"status,omitempty"`
	SortBy     string `json:"sortBy,omitempty"`
	SortDir    string `json:"sortDir,omitempty"`
	Page       int    `json:"page"`
	PageSize   int    `json:"pageSize"`
}

// PurchaseOrderPage returns paginated PO records and metadata totals.
type PurchaseOrderPage struct {
	Items      []PurchaseOrder `json:"items"`
	TotalCount int             `json:"totalCount"`
	Page       int             `json:"page"`
	PageSize   int             `json:"pageSize"`
}

// Payment mirrors a row in payments (Payment Voucher).
type Payment struct {
	ID                 string              `json:"id"`
	VoucherNumber      string              `json:"voucherNumber"`
	PaymentDate        string              `json:"paymentDate"`
	SupplierID         string              `json:"supplierId"`
	SupplierName       string              `json:"supplierName,omitempty"`
	PaymentType        string              `json:"paymentType"` // "PO_ADVANCE", "SINGLE_INVOICE", "MULTI_INVOICE_BATCH"
	PaymentMode        string              `json:"paymentMode"` // "WIRE_TRANSFER", "TT", "RTGS", "NEFT", "LC", "CHEQUE", "CASH"
	Currency           string              `json:"currency"`
	ExchangeRate       float64             `json:"exchangeRate"`
	INREquivalent      *float64            `json:"inrEquivalent,omitempty"`
	TotalAmount        float64             `json:"totalAmount"`
	BankAccountID      string              `json:"bankAccountId,omitempty"`
	BankName           string              `json:"bankName"`
	BankAccountNo      string              `json:"bankAccountNo"`
	ReferenceNumber    string              `json:"referenceNumber"` // UTR / Cheque / Swift Ref
	ValueDate          string              `json:"valueDate,omitempty"`
	RBIPurposeCode     string              `json:"rbiPurposeCode,omitempty"`
	BankChargesBearer  string              `json:"bankChargesBearer,omitempty"`
	BankChargesAmount  float64             `json:"bankChargesAmount"`
	BeneficiaryName    string              `json:"beneficiaryName"`
	BeneficiaryBank    string              `json:"beneficiaryBank"`
	BeneficiaryAccount string              `json:"beneficiaryAccount"`
	BeneficiarySWIFT   string              `json:"beneficiarySwift"`
	BeneficiaryIBAN    string              `json:"beneficiaryIban"`
	ApprovalBatchID    string              `json:"approvalBatchId,omitempty"`
	Status             string              `json:"status"` // "DRAFT", "PROCESSED", "CANCELLED"
	Notes              string              `json:"notes,omitempty"`
	CreatedBy          string              `json:"createdBy,omitempty"`
	PreparedBy         string              `json:"preparedBy,omitempty"`
	CheckedBy          string              `json:"checkedBy,omitempty"`
	ApprovedBy         string              `json:"approvedBy,omitempty"`
	CancelledAt        string              `json:"cancelledAt,omitempty"`
	CancelledBy        string              `json:"cancelledBy,omitempty"`
	CancelReason       string              `json:"cancelReason,omitempty"`
	Allocations        []PaymentAllocation `json:"allocations,omitempty"`
	CreatedAt          string              `json:"createdAt"`
	UpdatedAt          string              `json:"updatedAt"`
}

// PaymentAllocation records an itemized allocation to a PO milestone or commercial invoice.
type PaymentAllocation struct {
	ID              string  `json:"id"`
	PaymentID       string  `json:"paymentId"`
	POID            string  `json:"poId,omitempty"`
	PONumber        string  `json:"poNumber,omitempty"`
	POMilestoneID   string  `json:"poMilestoneId,omitempty"`
	MilestoneName   string  `json:"milestoneName,omitempty"`
	InvoiceID       string  `json:"invoiceId,omitempty"`
	InvoiceNumber   string  `json:"invoiceNumber,omitempty"`
	ShipmentID      string  `json:"shipmentId,omitempty"`
	GrossAmount     float64 `json:"grossAmount"`
	AdvanceAdjusted float64 `json:"advanceAdjusted"`
	Deductions      float64 `json:"deductions"`
	NetPaidAmount   float64 `json:"netPaidAmount"`
	Notes           string  `json:"notes,omitempty"`
}

// PaymentAllocationInput carries allocation details for payment processing.
type PaymentAllocationInput struct {
	POID            string  `json:"poId,omitempty"`
	POMilestoneID   string  `json:"poMilestoneId,omitempty"`
	InvoiceID       string  `json:"invoiceId,omitempty"`
	ShipmentID      string  `json:"shipmentId,omitempty"`
	GrossAmount     float64 `json:"grossAmount"`
	AdvanceAdjusted float64 `json:"advanceAdjusted"`
	Deductions      float64 `json:"deductions"`
	Notes           string  `json:"notes,omitempty"`
}

// PaymentInput carries the payload for creating a payment voucher.
type PaymentInput struct {
	PaymentDate        string                   `json:"paymentDate"`
	SupplierID         string                   `json:"supplierId"`
	PaymentType        string                   `json:"paymentType"`
	PaymentMode        string                   `json:"paymentMode"`
	Currency           string                   `json:"currency"`
	ExchangeRate       float64                  `json:"exchangeRate"`
	TotalAmount        float64                  `json:"totalAmount"`
	Status             string                   `json:"status,omitempty"`
	BankAccountID      string                   `json:"bankAccountId,omitempty"`
	BankName           string                   `json:"bankName"`
	BankAccountNo      string                   `json:"bankAccountNo"`
	ReferenceNumber    string                   `json:"referenceNumber"`
	ValueDate          string                   `json:"valueDate,omitempty"`
	RBIPurposeCode     string                   `json:"rbiPurposeCode,omitempty"`
	BankChargesBearer  string                   `json:"bankChargesBearer,omitempty"`
	BankChargesAmount  float64                  `json:"bankChargesAmount,omitempty"`
	BeneficiaryName    string                   `json:"beneficiaryName,omitempty"`
	BeneficiaryBank    string                   `json:"beneficiaryBank,omitempty"`
	BeneficiaryAccount string                   `json:"beneficiaryAccount,omitempty"`
	BeneficiarySWIFT   string                   `json:"beneficiarySwift,omitempty"`
	BeneficiaryIBAN    string                   `json:"beneficiaryIban,omitempty"`
	ApprovalBatchID    string                   `json:"approvalBatchId,omitempty"`
	Notes              string                   `json:"notes,omitempty"`
	Allocations        []PaymentAllocationInput `json:"allocations"`
}

// PaymentPageRequest specifies filters, sorting, and pagination for Payments.
type PaymentPageRequest struct {
	Search      string `json:"search,omitempty"`
	SupplierID  string `json:"supplierId,omitempty"`
	PaymentType string `json:"paymentType,omitempty"`
	Status      string `json:"status,omitempty"`
	Currency    string `json:"currency,omitempty"`
	StartDate   string `json:"startDate,omitempty"`
	EndDate     string `json:"endDate,omitempty"`
	Page        int    `json:"page"`
	PageSize    int    `json:"pageSize"`
}

// PaymentPage returns paginated Payment records and metadata totals.
type PaymentPage struct {
	Items      []Payment `json:"items"`
	TotalCount int       `json:"totalCount"`
	Page       int       `json:"page"`
	PageSize   int       `json:"pageSize"`
}

// InvoicePaymentCandidate represents an outstanding commercial invoice available for batch or individual payment.
type InvoicePaymentCandidate struct {
	InvoiceID          string  `json:"invoiceId"`
	ShipmentID         string  `json:"shipmentId"`
	SupplierID         string  `json:"supplierId"`
	SupplierName       string  `json:"supplierName"`
	InvoiceNumber      string  `json:"invoiceNumber"`
	InvoiceDate        string  `json:"invoiceDate"`
	Currency           string  `json:"currency"`
	GrossAmount        float64 `json:"grossAmount"`
	AlreadyPaid        float64 `json:"alreadyPaid"`
	DraftReserved      float64 `json:"draftReserved"`
	AdvanceAdjusted    float64 `json:"advanceAdjusted"`
	PendingBalance     float64 `json:"pendingBalance"`
	PaymentTerm        string  `json:"paymentTerm"`
	DueDate            string  `json:"dueDate"`
	DaysOverdue        int     `json:"daysOverdue"`
	IsOverdue          bool    `json:"isOverdue"`
	LinkedPOID         string  `json:"linkedPoId,omitempty"`
	LinkedPONumber     string  `json:"linkedPoNumber,omitempty"`
	AvailablePOAdvance float64 `json:"availablePoAdvance,omitempty"`
	ShipmentStatus     string  `json:"shipmentStatus,omitempty"`
	BLAWBNumber        string  `json:"blAwbNumber,omitempty"`
	BOENumber          string  `json:"boeNumber,omitempty"`
	GoodsCategory      string  `json:"goodsCategory,omitempty"`
	IsPaymentExcluded  bool    `json:"isPaymentExcluded,omitempty"`
	ExclusionReason    string  `json:"exclusionReason,omitempty"`
}

// AdvanceReconciliationSummary captures matching metrics between PO advance payments and commercial invoices.
type AdvanceReconciliationSummary struct {
	POID                   string                  `json:"poId"`
	PONumber               string                  `json:"poNumber"`
	PODate                 string                  `json:"poDate"`
	SupplierID             string                  `json:"supplierId"`
	SupplierName           string                  `json:"supplierName"`
	Currency               string                  `json:"currency"`
	POTotalAmount          float64                 `json:"poTotalAmount"`
	AdvanceRequired        float64                 `json:"advanceRequired"`
	AdvancePaidAmount      float64                 `json:"advancePaidAmount"`
	AdvanceBalance         float64                 `json:"advanceBalance"`
	TotalInvoicedAmount    float64                 `json:"totalInvoicedAmount"`
	AdvanceAdjustedAmount  float64                 `json:"advanceAdjustedAmount"`
	UnadjustedAdvance      float64                 `json:"unadjustedAdvance"`
	VarianceAmount         float64                 `json:"varianceAmount"`         // AdvancePaid - Invoiced
	VarianceType           string                  `json:"varianceType"`           // "MATCHED", "UNDER_INVOICED", "OVER_INVOICED", "AWAITING_INVOICE"
	ReconciliationStatus   string                  `json:"reconciliationStatus"`   // "FULLY_RECONCILED", "PARTIALLY_RECONCILED", "DISCREPANCY", "PENDING_INVOICE"
	Invoices               []ReconciledInvoiceItem `json:"invoices"`
}

// ReconciledInvoiceItem represents an invoice matched against a PO advance.
type ReconciledInvoiceItem struct {
	InvoiceID        string  `json:"invoiceId"`
	ShipmentID       string  `json:"shipmentId"`
	InvoiceNumber    string  `json:"invoiceNumber"`
	InvoiceDate      string  `json:"invoiceDate"`
	InvoiceValue     float64 `json:"invoiceValue"`
	Currency         string  `json:"currency"`
	AdvanceAllocated float64 `json:"advanceAllocated"`
	DirectPaid       float64 `json:"directPaid"`
	BalanceRemaining float64 `json:"balanceRemaining"`
	Status           string  `json:"status"`
}

// MaterialTrackingItem tracks line-item ordered, advance-paid, and physical/invoiced receipts.
type MaterialTrackingItem struct {
	POLineItemID               string  `json:"poLineItemId"`
	POID                       string  `json:"poId"`
	PONumber                   string  `json:"poNumber"`
	PODate                     string  `json:"poDate"`
	SupplierID                 string  `json:"supplierId"`
	SupplierName               string  `json:"supplierName"`
	Currency                   string  `json:"currency"`
	PartNumber                 string  `json:"partNumber"`
	ItemDescription            string  `json:"itemDescription"`
	Unit                       string  `json:"unit"`
	UnitPrice                  float64 `json:"unitPrice"`
	OrderedQuantity            float64 `json:"orderedQuantity"`
	OrderedAmount              float64 `json:"orderedAmount"`
	AdvancePaidPercentage      float64 `json:"advancePaidPercentage"`
	AdvancePaidQuantity        float64 `json:"advancePaidQuantity"`
	ReceivedQuantity           float64 `json:"receivedQuantity"`
	PendingQuantity            float64 `json:"pendingQuantity"`
	AdvancePaidPendingQuantity float64 `json:"advancePaidPendingQuantity"` // Paid for in advance but not yet received
	AdvanceLockedCapital       float64 `json:"advanceLockedCapital"`       // Currency value of advance-paid unreceived material
	FulfillmentStatus          string  `json:"fulfillmentStatus"`          // "AWAITING_SHIPMENT", "PARTIALLY_RECEIVED", "FULLY_RECEIVED", "OVER_SUPPLIED"
	ExpectedDeliveryDate       string  `json:"expectedDeliveryDate,omitempty"`
	DaysDelayed                int     `json:"daysDelayed"`
	IsDelayed                  bool    `json:"isDelayed"`
}

// MaterialReceiptInput submits an inward delivery against a PO line item.
type MaterialReceiptInput struct {
	POLineItemID      string  `json:"poLineItemId"`
	InvoiceLineItemID string  `json:"invoiceLineItemId,omitempty"`
	ShipmentID        string  `json:"shipmentId,omitempty"`
	ReceiptDate       string  `json:"receiptDate"`
	QuantityReceived  float64 `json:"quantityReceived"`
	Remarks           string  `json:"remarks,omitempty"`
}

// MaterialTrackingSummary aggregates KPI metrics for advance-paid material tracking.
type MaterialTrackingSummary struct {
	TotalPOTracked              int     `json:"totalPoTracked"`
	TotalItemsTracked           int     `json:"totalItemsTracked"`
	TotalAdvanceCapitalLocked   float64 `json:"totalAdvanceCapitalLocked"`
	TotalPendingQuantity        float64 `json:"totalPendingQuantity"`
	TotalAdvancePendingQuantity float64 `json:"totalAdvancePendingQuantity"`
	DelayedItemsCount           int     `json:"delayedItemsCount"`
}

// PaymentAnnexureItem represents a line item in a formal payment annexure document.
type PaymentAnnexureItem struct {
	SlNo                 int     `json:"slNo"`
	DocumentType         string  `json:"documentType"` // "PO Advance", "Commercial Invoice", "Advance Adjustment"
	DocumentNumber       string  `json:"documentNumber"`
	DocumentDate         string  `json:"documentDate"`
	BLAWBNumber          string  `json:"blAwbNumber,omitempty"`
	BLAWBDate            string  `json:"blAwbDate,omitempty"`
	BOENumber            string  `json:"boeNumber,omitempty"`
	BOEDate              string  `json:"boeDate,omitempty"`
	Incoterm             string  `json:"incoterm,omitempty"`
	LinkedPONumber       string  `json:"linkedPoNumber,omitempty"`
	DueDate              string  `json:"dueDate,omitempty"`
	GrossAmount          float64 `json:"grossAmount"`
	AdvanceAdjusted      float64 `json:"advanceAdjusted"`
	Deductions           float64 `json:"deductions"`
	NetAmount            float64 `json:"netAmount"`
	PaymentTermMilestone string  `json:"paymentTermMilestone"`
	Remarks              string  `json:"remarks"`
}

// PaymentAnnexure encapsulates the complete dossier for bank remittance / finance approval.
type PaymentAnnexure struct {
	AnnexureNumber       string                `json:"annexureNumber"`
	PaymentVoucherNumber string                `json:"paymentVoucherNumber"`
	Status               string                `json:"status"`
	GeneratedDate        string                `json:"generatedDate"`
	PaymentDate          string                `json:"paymentDate"`
	ValueDate            string                `json:"valueDate,omitempty"`
	PaymentMode          string                `json:"paymentMode"`
	RBIPurposeCode       string                `json:"rbiPurposeCode,omitempty"`
	BankChargesBearer    string                `json:"bankChargesBearer,omitempty"`
	BankChargesAmount    float64               `json:"bankChargesAmount"`
	RemitterCompany      string                `json:"remitterCompany"`
	RemitterAddress      string                `json:"remitterAddress,omitempty"`
	RemitterIEC          string                `json:"remitterIec,omitempty"`
	RemitterGSTIN        string                `json:"remitterGstin,omitempty"`
	RemitterPAN          string                `json:"remitterPan,omitempty"`
	RemitterBank         string                `json:"remitterBank"`
	RemitterAccount      string                `json:"remitterAccount"`
	RemitterIFSC         string                `json:"remitterIfsc,omitempty"`
	RemitterSWIFT        string                `json:"remitterSwift,omitempty"`
	RemitterBranch       string                `json:"remitterBranch,omitempty"`
	RemitterADCode       string                `json:"remitterAdCode,omitempty"`
	RemitterLogoData     string                `json:"remitterLogoData,omitempty"`
	ReferenceNumber      string                `json:"referenceNumber"` // UTR / Cheque Ref
	SupplierID           string                `json:"supplierId"`
	SupplierName         string                `json:"supplierName"`
	SupplierAddress      string                `json:"supplierAddress"`
	SupplierCountry      string                `json:"supplierCountry"`
	BeneficiaryName      string                `json:"beneficiaryName"`
	BeneficiaryBank      string                `json:"beneficiaryBank"`
	BeneficiaryAccount   string                `json:"beneficiaryAccount"`
	BeneficiarySWIFT     string                `json:"beneficiarySwift"`
	BeneficiaryIBAN      string                `json:"beneficiaryIban"`
	Currency             string                `json:"currency"`
	ExchangeRate         float64               `json:"exchangeRate"`
	INREquivalent        *float64              `json:"inrEquivalent,omitempty"`
	Items                []PaymentAnnexureItem `json:"items"`
	TotalGrossAmount     float64               `json:"totalGrossAmount"`
	TotalAdvanceAdjusted float64               `json:"totalAdvanceAdjusted"`
	TotalDeductions      float64               `json:"totalDeductions"`
	TotalNetAmount       float64               `json:"totalNetAmount"`
	NetAmountInWords     string                `json:"netAmountInWords"`
	Notes                string                `json:"notes"`
	PreparedBy           string                `json:"preparedBy"`
	CheckedBy            string                `json:"checkedBy"`
	ApprovedBy           string                `json:"approvedBy"`
}

// CompanyBankAccount represents a corporate AD bank account used for import remittances.
type CompanyBankAccount struct {
	ID                  string `json:"id"`
	BankName            string `json:"bankName"`
	AccountNumber       string `json:"accountNumber"`
	BranchName          string `json:"branchName"`
	IFSCCode            string `json:"ifscCode"`
	SWIFTCode           string `json:"swiftCode"`
	ADCode              string `json:"adCode"`
	TallyLedgerName     string `json:"tallyLedgerName,omitempty"`
	SupportedCurrencies string `json:"supportedCurrencies"`
	IsDefault           bool   `json:"isDefault"`
	IsActive            bool   `json:"isActive"`
	Notes               string `json:"notes,omitempty"`
	CreatedAt           string `json:"createdAt"`
	UpdatedAt           string `json:"updatedAt"`
}

// CompanyBankAccountInput carries fields for creating or updating a corporate AD bank account.
type CompanyBankAccountInput struct {
	ID                  string `json:"id,omitempty"`
	BankName            string `json:"bankName"`
	AccountNumber       string `json:"accountNumber"`
	BranchName          string `json:"branchName,omitempty"`
	IFSCCode            string `json:"ifscCode,omitempty"`
	SWIFTCode           string `json:"swiftCode,omitempty"`
	ADCode              string `json:"adCode,omitempty"`
	TallyLedgerName     string `json:"tallyLedgerName,omitempty"`
	SupportedCurrencies string `json:"supportedCurrencies,omitempty"`
	IsDefault           bool   `json:"isDefault"`
	IsActive            *bool  `json:"isActive,omitempty"`
	Notes               string `json:"notes,omitempty"`
}

// BankMismatchWarning alerts when a balance/invoice payment uses a different AD bank than the linked PO advance.
type BankMismatchWarning struct {
	POID                  string `json:"poId"`
	PONumber              string `json:"poNumber"`
	AdvanceBankAccountID  string `json:"advanceBankAccountId,omitempty"`
	AdvanceBankName       string `json:"advanceBankName"`
	SelectedBankAccountID string `json:"selectedBankAccountId,omitempty"`
	SelectedBankName      string `json:"selectedBankName"`
	Message               string `json:"message"`
}

// ConfirmPaymentInput promotes a DRAFT payment voucher to PROCESSED with bank UTR and FX rate.
type ConfirmPaymentInput struct {
	PaymentID         string  `json:"paymentId"`
	PaymentDate       string  `json:"paymentDate,omitempty"`
	ValueDate         string  `json:"valueDate,omitempty"`
	ReferenceNumber   string  `json:"referenceNumber"`
	ExchangeRate      float64 `json:"exchangeRate"`
	BankAccountID     string  `json:"bankAccountId,omitempty"`
	BankName          string  `json:"bankName,omitempty"`
	BankAccountNo     string  `json:"bankAccountNo,omitempty"`
	BankChargesBearer string  `json:"bankChargesBearer,omitempty"`
	BankChargesAmount float64 `json:"bankChargesAmount,omitempty"`
	RBIPurposeCode    string  `json:"rbiPurposeCode,omitempty"`
	Notes             string  `json:"notes,omitempty"`
}

// UpdatePaymentInput updates a DRAFT payment (full edit) or PROCESSED payment (metadata only).
type UpdatePaymentInput struct {
	PaymentID          string                   `json:"paymentId"`
	PaymentDate        string                   `json:"paymentDate,omitempty"`
	PaymentMode        string                   `json:"paymentMode,omitempty"`
	ExchangeRate       float64                  `json:"exchangeRate,omitempty"`
	TotalAmount        float64                  `json:"totalAmount,omitempty"`
	BankAccountID      string                   `json:"bankAccountId,omitempty"`
	BankName           string                   `json:"bankName,omitempty"`
	BankAccountNo      string                   `json:"bankAccountNo,omitempty"`
	ReferenceNumber    string                   `json:"referenceNumber,omitempty"`
	ValueDate          string                   `json:"valueDate,omitempty"`
	RBIPurposeCode     string                   `json:"rbiPurposeCode,omitempty"`
	BankChargesBearer  string                   `json:"bankChargesBearer,omitempty"`
	BankChargesAmount  float64                  `json:"bankChargesAmount,omitempty"`
	BeneficiaryName    string                   `json:"beneficiaryName,omitempty"`
	BeneficiaryBank    string                   `json:"beneficiaryBank,omitempty"`
	BeneficiaryAccount string                   `json:"beneficiaryAccount,omitempty"`
	BeneficiarySWIFT   string                   `json:"beneficiarySwift,omitempty"`
	BeneficiaryIBAN    string                   `json:"beneficiaryIban,omitempty"`
	Notes              string                   `json:"notes,omitempty"`
	Allocations        []PaymentAllocationInput `json:"allocations,omitempty"`
}

// PaymentCurrencyTotal aggregates non-cancelled payment totals per currency.
type PaymentCurrencyTotal struct {
	Currency           string  `json:"currency"`
	Count              int     `json:"count"`
	TotalAmount        float64 `json:"totalAmount"`
	RatedINREquivalent float64 `json:"ratedInrEquivalent"`
	UnratedCount       int     `json:"unratedCount"`
}

// PaymentSummary aggregates KPI counts and currency-grouped totals across all matching payments.
type PaymentSummary struct {
	TotalVouchers      int                    `json:"totalVouchers"`
	DraftCount         int                    `json:"draftCount"`
	ProcessedCount     int                    `json:"processedCount"`
	CancelledCount     int                    `json:"cancelledCount"`
	POAdvanceCount     int                    `json:"poAdvanceCount"`
	SingleInvoiceCount int                    `json:"singleInvoiceCount"`
	MultiBatchCount    int                    `json:"multiBatchCount"`
	AdvanceAdjCount    int                    `json:"advanceAdjCount"`
	TotalINREquivalent float64                `json:"totalInrEquivalent"`
	UnratedNonINRCount int                    `json:"unratedNonInrCount"`
	ByCurrency         []PaymentCurrencyTotal `json:"byCurrency"`
}

// CreateApprovalBatchInput submits a multi-supplier Monthly Approval Batch request.
type CreateApprovalBatchInput struct {
	BatchMonth    string   `json:"batchMonth"`
	Title         string   `json:"title"`
	PaymentDate   string   `json:"paymentDate,omitempty"`
	PaymentMode   string   `json:"paymentMode,omitempty"`
	BankAccountID string   `json:"bankAccountId,omitempty"`
	BankName      string   `json:"bankName,omitempty"`
	BankAccountNo string   `json:"bankAccountNo,omitempty"`
	Notes         string   `json:"notes,omitempty"`
	ShipmentIDs   []string `json:"shipmentIds,omitempty"`
	InvoiceIDs    []string `json:"invoiceIds,omitempty"`
}

// ApprovalBatchSkippedItem records an invoice/shipment skipped during batch creation (e.g. already paid).
type ApprovalBatchSkippedItem struct {
	ShipmentID    string `json:"shipmentId,omitempty"`
	InvoiceID     string `json:"invoiceId,omitempty"`
	InvoiceNumber string `json:"invoiceNumber"`
	SupplierName  string `json:"supplierName"`
	Reason        string `json:"reason"`
}

// ApprovalBatch represents a consolidated multi-supplier payment approval batch.
type ApprovalBatch struct {
	ID              string                     `json:"id"`
	BatchNumber     string                     `json:"batchNumber"`
	BatchMonth      string                     `json:"batchMonth"`
	Title           string                     `json:"title"`
	Status          string                     `json:"status"` // "DRAFT", "APPROVED", "COMPLETED", "CANCELLED"
	Notes           string                     `json:"notes,omitempty"`
	CreatedBy       string                     `json:"createdBy,omitempty"`
	ApprovedBy      string                     `json:"approvedBy,omitempty"`
	ApprovedAt      string                     `json:"approvedAt,omitempty"`
	CreatedAt       string                     `json:"createdAt"`
	UpdatedAt       string                     `json:"updatedAt"`
	VoucherCount    int                        `json:"voucherCount"`
	ProcessedCount  int                        `json:"processedCount"`
	DraftCount      int                        `json:"draftCount"`
	InvoiceCount    int                        `json:"invoiceCount"`
	SupplierCount   int                        `json:"supplierCount"`
	CurrencyTotals  []PaymentCurrencyTotal     `json:"currencyTotals,omitempty"`
	Vouchers        []Payment                  `json:"vouchers,omitempty"`
	SkippedInvoices []ApprovalBatchSkippedItem `json:"skippedInvoices,omitempty"`
}

// ApprovalBatchAnnexureRow represents a single invoice row in the consolidated batch approval annexure.
type ApprovalBatchAnnexureRow struct {
	SlNo                int     `json:"slNo"`
	VoucherNumber       string  `json:"voucherNumber"`
	VoucherStatus       string  `json:"voucherStatus"`
	SupplierName        string  `json:"supplierName"`
	Description         string  `json:"description"`
	InvoiceNumber       string  `json:"invoiceNumber"`
	InvoiceDate         string  `json:"invoiceDate"`
	BLAWBNumber         string  `json:"blAwbNumber,omitempty"`
	BOENumber           string  `json:"boeNumber,omitempty"`
	Currency            string  `json:"currency"`
	GrossAmount         float64 `json:"grossAmount"`
	AdvanceAdjusted     float64 `json:"advanceAdjusted"`
	Deductions          float64 `json:"deductions"`
	NetAmount           float64 `json:"netAmount"`
	BeneficiaryBank     string  `json:"beneficiaryBank,omitempty"`
	BeneficiarySWIFT    string  `json:"beneficiarySwift,omitempty"`
	MissingSwiftWarning bool    `json:"missingSwiftWarning"`
}

// ApprovalBatchSupplierSubtotal aggregates one (Supplier, Currency) draft voucher in a batch annexure.
type ApprovalBatchSupplierSubtotal struct {
	VoucherID           string  `json:"voucherId"`
	VoucherNumber       string  `json:"voucherNumber"`
	VoucherStatus       string  `json:"voucherStatus"`
	SupplierID          string  `json:"supplierId"`
	SupplierName        string  `json:"supplierName"`
	Currency            string  `json:"currency"`
	InvoiceCount        int     `json:"invoiceCount"`
	TotalGrossAmount    float64 `json:"totalGrossAmount"`
	TotalNetAmount      float64 `json:"totalNetAmount"`
	BeneficiaryName     string  `json:"beneficiaryName,omitempty"`
	BeneficiaryBank     string  `json:"beneficiaryBank,omitempty"`
	BeneficiaryAccount  string  `json:"beneficiaryAccount,omitempty"`
	BeneficiarySWIFT    string  `json:"beneficiarySwift,omitempty"`
	MissingSwiftWarning bool    `json:"missingSwiftWarning"`
}

// ApprovalBatchAnnexure encapsulates the consolidated multi-supplier approval annexure dossier.
type ApprovalBatchAnnexure struct {
	BatchID           string                          `json:"batchId"`
	BatchNumber       string                          `json:"batchNumber"`
	BatchMonth        string                          `json:"batchMonth"`
	Title             string                          `json:"title"`
	Status            string                          `json:"status"`
	GeneratedDate     string                          `json:"generatedDate"`
	RemitterCompany   string                          `json:"remitterCompany"`
	RemitterAddress   string                          `json:"remitterAddress,omitempty"`
	RemitterIEC       string                          `json:"remitterIec,omitempty"`
	RemitterGSTIN     string                          `json:"remitterGstin,omitempty"`
	RemitterPAN       string                          `json:"remitterPan,omitempty"`
	RemitterLogoData  string                          `json:"remitterLogoData,omitempty"`
	Rows              []ApprovalBatchAnnexureRow      `json:"rows"`
	SupplierSubtotals []ApprovalBatchSupplierSubtotal `json:"supplierSubtotals"`
	CurrencyTotals    []PaymentCurrencyTotal          `json:"currencyTotals"`
	Notes             string                          `json:"notes,omitempty"`
	PreparedBy        string                          `json:"preparedBy"`
	CheckedBy         string                          `json:"checkedBy"`
	ApprovedBy        string                          `json:"approvedBy"`
}

// PaymentAttachment represents a stored remittance document (SWIFT MT103, Debit Advice, Form 145/146, etc.).
type PaymentAttachment struct {
	ID         string `json:"id"`
	PaymentID  string `json:"paymentId"`
	DocType    string `json:"docType"`
	FileName   string `json:"fileName"`
	FilePath   string `json:"filePath"`
	MimeType   string `json:"mimeType"`
	FileSize   int64  `json:"fileSize"`
	UploadedBy string `json:"uploadedBy"`
	UploadedAt string `json:"uploadedAt"`
}

// PaymentForexAllocation captures realized FX gain/loss for one invoice allocation against its BOE booking rate.
type PaymentForexAllocation struct {
	AllocationID      string  `json:"allocationId"`
	AllocationType    string  `json:"allocationType"`
	ShipmentID        string  `json:"shipmentId,omitempty"`
	InvoiceID         string  `json:"invoiceId,omitempty"`
	DocumentNumber    string  `json:"documentNumber"`
	DocumentDate      string  `json:"documentDate,omitempty"`
	BOENumber         string  `json:"boeNumber,omitempty"`
	Currency          string  `json:"currency"`
	NetPaidFC         float64 `json:"netPaidFc"`
	BOEBookingRate    float64 `json:"boeBookingRate"`
	PaymentBankRate   float64 `json:"paymentBankRate"`
	BookedINR         float64 `json:"bookedInr"`
	PaidINR           float64 `json:"paidInr"`
	RealizedForexDiff float64 `json:"realizedForexDiff"` // BookedINR - PaidINR (+Gain, -Loss)
	Status            string  `json:"status"`            // "GAIN", "LOSS", "PAR", "NO_BOE_RATE", "UNRATED", "NOT_APPLICABLE"
}

// PaymentForexAnalysis summarizes realized FX gain/loss for a single payment voucher.
type PaymentForexAnalysis struct {
	PaymentID           string                   `json:"paymentId"`
	VoucherNumber       string                   `json:"voucherNumber"`
	PaymentDate         string                   `json:"paymentDate"`
	SupplierID          string                   `json:"supplierId"`
	SupplierName        string                   `json:"supplierName"`
	Currency            string                   `json:"currency"`
	Status              string                   `json:"status"`
	PaymentBankRate     float64                  `json:"paymentBankRate"`
	TotalPaidFC         float64                  `json:"totalPaidFc"`
	TotalBookedINR      float64                  `json:"totalBookedInr"`
	TotalPaidINR        float64                  `json:"totalPaidInr"`
	NetForexDiff        float64                  `json:"netForexDiff"`
	GainINR             float64                  `json:"gainInr"`
	LossINR             float64                  `json:"lossInr"`
	MissingBOERateCount int                      `json:"missingBoeRateCount"`
	Allocations         []PaymentForexAllocation `json:"allocations"`
}

// ForexGainLossReport aggregates realized FX gain/loss across processed non-INR payment vouchers.
type ForexGainLossReport struct {
	VoucherCount        int                    `json:"voucherCount"`
	RatedWithBOECount   int                    `json:"ratedWithBoeCount"`
	MissingBOERateCount int                    `json:"missingBoeRateCount"`
	TotalBookedINR      float64                `json:"totalBookedInr"`
	TotalPaidINR        float64                `json:"totalPaidInr"`
	TotalGainINR        float64                `json:"totalGainInr"`
	TotalLossINR        float64                `json:"totalLossInr"`
	NetForexDiff        float64                `json:"netForexDiff"`
	Vouchers            []PaymentForexAnalysis `json:"vouchers"`
}

// UpdateShipmentDueDateInput updates supplier contract due date and AD bank extended due date (Oct 2026 FEMA rules).
type UpdateShipmentDueDateInput struct {
	ShipmentID           string `json:"shipmentId"`
	ContractDueDate      string `json:"contractDueDate,omitempty"`
	BankExtendedDueDate  string `json:"bankExtendedDueDate,omitempty"`
	FEMAExtensionRemarks string `json:"femaExtensionRemarks,omitempty"`
}

// FEMAInvoiceAgingItem tracks an unpaid import invoice against its contract/AD-bank extended due date.
type FEMAInvoiceAgingItem struct {
	ShipmentID           string  `json:"shipmentId"`
	InvoiceID            string  `json:"invoiceId,omitempty"`
	InvoiceNumber        string  `json:"invoiceNumber"`
	InvoiceDate          string  `json:"invoiceDate"`
	SupplierID           string  `json:"supplierId"`
	SupplierName         string  `json:"supplierName"`
	Currency             string  `json:"currency"`
	InvoiceValue         float64 `json:"invoiceValue"`
	PaidAmount           float64 `json:"paidAmount"`
	PendingAmount        float64 `json:"pendingAmount"`
	BOENumber            string  `json:"boeNumber,omitempty"`
	BLAWBNumber          string  `json:"blAwbNumber,omitempty"`
	ShipmentStatus       string  `json:"shipmentStatus"`
	DefaultTermsDays     int     `json:"defaultTermsDays"`
	ContractDueDate      string  `json:"contractDueDate,omitempty"`
	BankExtendedDueDate  string  `json:"bankExtendedDueDate,omitempty"`
	EffectiveDueDate     string  `json:"effectiveDueDate"`
	DueDateSource        string  `json:"dueDateSource"` // "BANK_EXTENSION", "CONTRACT", "SUPPLIER_TERMS"
	FEMAExtensionRemarks string  `json:"femaExtensionRemarks,omitempty"`
	DaysUntilDue         int     `json:"daysUntilDue"` // negative = overdue
	AgingBucket          string  `json:"agingBucket"`  // "OVERDUE", "DUE_SOON", "ON_TRACK"
}

// FEMAOpenAdvanceItem tracks an unadjusted PO advance remittance awaiting commercial invoice / BOE.
type FEMAOpenAdvanceItem struct {
	PaymentID            string  `json:"paymentId"`
	VoucherNumber        string  `json:"voucherNumber"`
	PaymentDate          string  `json:"paymentDate"`
	SupplierID           string  `json:"supplierId"`
	SupplierName         string  `json:"supplierName"`
	POID                 string  `json:"poId"`
	PONumber             string  `json:"poNumber"`
	Currency             string  `json:"currency"`
	AdvancePaid          float64 `json:"advancePaid"`
	AdvanceAdjusted      float64 `json:"advanceAdjusted"`
	UnadjustedAdvance    float64 `json:"unadjustedAdvance"`
	DaysSinceAdvance     int     `json:"daysSinceAdvance"`
	ADBankName           string  `json:"adBankName,omitempty"`
	HasLinkedShipment    bool    `json:"hasLinkedShipment"`
	HasBOE               bool    `json:"hasBoe"`
	ExpectedDeliveryDate string  `json:"expectedDeliveryDate,omitempty"`
}

// FEMAAgingMonitorReport bundles Oct 2026 FEMA contract due-date aging and open PO advances.
type FEMAAgingMonitorReport struct {
	AsOfDate            string                 `json:"asOfDate"`
	OverdueInvoiceCount int                    `json:"overdueInvoiceCount"`
	DueSoonInvoiceCount int                    `json:"dueSoonInvoiceCount"`
	OnTrackInvoiceCount int                    `json:"onTrackInvoiceCount"`
	OpenAdvanceCount    int                    `json:"openAdvanceCount"`
	Invoices            []FEMAInvoiceAgingItem `json:"invoices"`
	OpenAdvances        []FEMAOpenAdvanceItem  `json:"openAdvances"`
}
