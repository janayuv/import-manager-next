package models

// BOEDetail mirrors a row in boe_details.
type BOEDetail struct {
	ID                   string  `json:"id"`
	BENumber             string  `json:"beNumber"`
	BEDate               string  `json:"beDate"`
	Location             string  `json:"location"`
	TotalAssessmentValue float64 `json:"totalAssessmentValue"`
	DutyAmount           float64 `json:"dutyAmount"`
	PaymentDate          string  `json:"paymentDate"`
	DutyPaid             float64 `json:"dutyPaid"`
	ChallanNumber        string  `json:"challanNumber"`
	RefID                string  `json:"refId"`
	TransactionID        string  `json:"transactionId"`
	BOEStage             string  `json:"boeStage,omitempty"`
	FirstCopyDate        string  `json:"firstCopyDate,omitempty"`
	FinalCopyDate        string  `json:"finalCopyDate,omitempty"`
	OOCDate              string  `json:"oocDate,omitempty"`
}

// BOEDetailInput carries fields to create or update a boe_details record.
type BOEDetailInput struct {
	BENumber             string  `json:"beNumber"`
	BEDate               string  `json:"beDate"`
	Location             string  `json:"location"`
	TotalAssessmentValue float64 `json:"totalAssessmentValue"`
	DutyAmount           float64 `json:"dutyAmount"`
	PaymentDate          string  `json:"paymentDate"`
	DutyPaid             float64 `json:"dutyPaid"`
	ChallanNumber        string  `json:"challanNumber"`
	RefID                string  `json:"refId"`
	TransactionID        string  `json:"transactionId"`
	BOEStage             string  `json:"boeStage,omitempty"`
	FirstCopyDate        string  `json:"firstCopyDate,omitempty"`
	FinalCopyDate        string  `json:"finalCopyDate,omitempty"`
	OOCDate              string  `json:"oocDate,omitempty"`
}

// BOEAttachment mirrors a row in boe_attachments.
type BOEAttachment struct {
	ID               string `json:"id"`
	BOECalculationID string `json:"boeCalculationId"`
	BOEID            string `json:"boeId,omitempty"`
	DocCategory      string `json:"docCategory,omitempty"`
	FileName         string `json:"fileName"`
	FilePath         string `json:"filePath"`
	UploadedAt       string `json:"uploadedAt"`
}

// IncotermRule captures statutory valuation cost inclusion treatment for Incoterms 2020.
type IncotermRule struct {
	Code                  string `json:"code"`
	Name                  string `json:"name"`
	FreightIncluded       bool   `json:"freightIncluded"`
	InsuranceIncluded     bool   `json:"insuranceIncluded"`
	OriginChargesExpected bool   `json:"originChargesExpected"`
	Description           string `json:"description"`
}

// BOECalculationItemInput carries per-item rate inputs and calculation method selection.
type BOECalculationItemInput struct {
	ItemID            string  `json:"itemId"`
	PartNumber        string  `json:"partNumber"`
	Description       string  `json:"description"`
	HSNCode           string  `json:"hsnCode"`
	Unit              string  `json:"unit"`
	Quantity          float64 `json:"quantity"`
	UnitPrice         float64 `json:"unitPrice"`
	ActualBCDRate     float64 `json:"actualBcdRate"`
	ActualSWSRate     float64 `json:"actualSwsRate"`
	ActualIGSTRate    float64 `json:"actualIgstRate"`
	CalculationMethod string  `json:"calculationMethod"` // Standard, CEPA, Rodtep
	BOEBCDRate        float64 `json:"boeBcdRate"`
	BOESWSRate        float64 `json:"boeSwsRate"`
	BOEIGSTRate       float64 `json:"boeIgstRate"`
}

// BOERoDTEPDebitEntry records one RoDTEP e-scrip debit against one BOE part number,
// mirroring an ICEGATE BOE "F. LICENCE DETAILS" row with CODE = RD.
// One scrip may debit several parts and one part may be debited by several scrips.
type BOERoDTEPDebitEntry struct {
	ID             string  `json:"id"`
	ScripID        string  `json:"scripId"`
	ScripNumber    string  `json:"scripNumber"`
	ScripPortCode  string  `json:"scripPortCode,omitempty"`
	LicDate        string  `json:"licDate,omitempty"`
	ItemID         string  `json:"itemId"`
	PartNumber     string  `json:"partNumber"`
	DebitValueINR  float64 `json:"debitValueInr,omitempty"` // 8.DEBIT VALUE
	DebitAmountINR float64 `json:"debitAmountInr"`          // 11.DEBIT DUTY
	Remarks        string  `json:"remarks,omitempty"`
}

// BOERoDTEPScripCheck reports live, edit-safe balance validation for one scrip used in a BOE calculation.
type BOERoDTEPScripCheck struct {
	ScripID          string  `json:"scripId"`
	ScripNumber      string  `json:"scripNumber"`
	ScripPortCode    string  `json:"scripPortCode,omitempty"`
	Status           string  `json:"status,omitempty"`
	ExpiryDate       string  `json:"expiryDate,omitempty"`
	DebitedINR       float64 `json:"debitedInr"`       // total debited by this calculation
	AvailableINR     float64 `json:"availableInr"`     // edit-safe available (includes this BOE's own holds)
	HeldByThisBOEINR float64 `json:"heldByThisBoeInr"` // already reserved/confirmed for this BOE
	Blocking         bool    `json:"blocking"`
	Message          string  `json:"message,omitempty"`
}

// BOECalcParams holds header parameters and line items for duty computation & persistence.
type BOECalcParams struct {
	ID                      string                    `json:"id,omitempty"`
	ShipmentID              string                    `json:"shipmentId"`
	BOEID                   string                    `json:"boeId"`
	SupplierName            string                    `json:"supplierName"`
	InvoiceNumber           string                    `json:"invoiceNumber"`
	InvoiceCurrency         string                    `json:"invoiceCurrency"`
	Incoterm                string                    `json:"incoterm"`
	Status                  string                    `json:"status"`
	ShipmentMode            string                    `json:"shipmentMode,omitempty"`    // "Air", "Sea", etc.
	AirFreightBasis         string                    `json:"airFreightBasis,omitempty"` // "actual_capped", "deemed_20", "actual_uncapped"
	ExchangeRate            float64                   `json:"exchangeRate"`
	FreightCost             float64                   `json:"freightCost"`          // INR
	EXWCost                 float64                   `json:"exwCost"`              // INR (backward compatible)
	OriginInlandFreight     float64                   `json:"originInlandFreight"`  // INR
	ExportHandling          float64                   `json:"exportHandling"`       // INR
	LoadingCharges          float64                   `json:"loadingCharges"`       // INR
	PackingCharges          float64                   `json:"packingCharges"`       // INR
	OtherRule10Additions    float64                   `json:"otherRule10Additions"` // INR (Rule 10 assists/royalties)
	InsuranceMode           string                    `json:"insuranceMode"`        // "deemed_1.125", "actual", or "included"
	ActualInsurance         float64                   `json:"actualInsurance"`      // INR (actual policy)
	InsuranceRate           float64                   `json:"insuranceRate"`        // % (statutory 1.125 deemed or custom)
	RoDTEPScripBalance      float64                   `json:"rodtepScripBalance"`   // Available e-scrip in INR (legacy aggregate)
	RoDTEPEntries           []BOERoDTEPDebitEntry     `json:"rodtepEntries,omitempty"`
	CertificateOfOriginNo   string                    `json:"certificateOfOriginNo,omitempty"`
	CertificateOfOriginDate string                    `json:"certificateOfOriginDate,omitempty"`
	TradeAgreement          string                    `json:"tradeAgreement,omitempty"`
	CBICNotificationNumber  string                    `json:"cbicNotificationNumber,omitempty"`
	Interest                float64                   `json:"interest"`           // INR
	RoundOffAdjustment      float64                   `json:"roundOffAdjustment"` // Round-off adjustment in INR (Customs Act Sec. 154 rounding)
	LineItems               []BOECalculationItemInput `json:"lineItems"`
}

// BOECalcLineResult captures exact computed INR valuation & duties for a single item.
type BOECalcLineResult struct {
	ItemID            string  `json:"itemId"`
	PartNumber        string  `json:"partNumber"`
	Description       string  `json:"description"`
	HSNCode           string  `json:"hsnCode"`
	Unit              string  `json:"unit"`
	Quantity          float64 `json:"quantity"`
	UnitPrice         float64 `json:"unitPrice"`
	ItemForexValue    float64 `json:"itemForexValue"`
	ItemValueINR      float64 `json:"itemValueInr"`
	ItemFreight       float64 `json:"itemFreight"`
	ItemEXW           float64 `json:"itemExw"`
	ItemInsurance     float64 `json:"itemInsurance"`
	ItemOriginCharges float64 `json:"itemOriginCharges"`
	AssessableValue   float64 `json:"assessableValue"`
	CalculationMethod string  `json:"calculationMethod"`
	ActualBCDRate     float64 `json:"actualBcdRate"`
	ActualSWSRate     float64 `json:"actualSwsRate"`
	ActualIGSTRate    float64 `json:"actualIgstRate"`
	BOEBCDRate        float64 `json:"boeBcdRate"`
	BOESWSRate        float64 `json:"boeSwsRate"`
	BOEIGSTRate       float64 `json:"boeIgstRate"`
	GrossBCD          float64 `json:"grossBcd"`
	RoDTEPUtilized    float64 `json:"rodtepUtilized"`
	BCDCashPayable    float64 `json:"bcdCashPayable"`
	BCDValue          float64 `json:"bcdValue"` // Keeps gross BCD liability
	SWSValue          float64 `json:"swsValue"`
	IGSTValue         float64 `json:"igstValue"`
	TotalLineDuty     float64 `json:"totalLineDuty"`     // Gross assessed line duty
	TotalLineCashDuty float64 `json:"totalLineCashDuty"` // Net cash duty payable
	BCDDiscrepancy    bool    `json:"bcdDiscrepancy"`
	// RoDTEPDebitDiscrepancy is true when explicit scrip debits on this part exceed its Gross BCD.
	RoDTEPDebitDiscrepancy bool `json:"rodtepDebitDiscrepancy,omitempty"`
}

// BOECalculationResult holds complete calculated totals and validation status flags.
type BOECalculationResult struct {
	Items                  []BOECalcLineResult `json:"items"`
	TotalInvoiceValue      float64             `json:"totalInvoiceValue"`
	TotalValueINR          float64             `json:"totalValueInr"`
	TotalFreight           float64             `json:"totalFreight"`
	ActualFreightInput     float64             `json:"actualFreightInput"`
	MaxAirFreight20Pct     float64             `json:"maxAirFreight20Pct"`
	FreightCappedAt20Pct   bool                `json:"freightCappedAt20Pct"`
	TotalEXW               float64             `json:"totalExw"`
	TotalInsurance         float64             `json:"totalInsurance"`
	TotalOriginCharges     float64             `json:"totalOriginCharges"`
	TotalAssessableValue   float64             `json:"totalAssessableValue"`
	GrossBCDTotal          float64             `json:"grossBcdTotal"`
	RoDTEPScripUtilized    float64             `json:"rodtepScripUtilized"`
	BCDCashTotal           float64             `json:"bcdCashTotal"`
	BCDTotal               float64             `json:"bcdTotal"` // matches GrossBCDTotal
	SWSTotal               float64             `json:"swsTotal"`
	IGSTTotal              float64             `json:"igstTotal"`
	Interest               float64             `json:"interest"`
	RoundOffAdjustment     float64             `json:"roundOffAdjustment"`
	CustomsDutyTotal       float64             `json:"customsDutyTotal"`     // Gross assessed duty liability
	CashCustomsDutyTotal   float64             `json:"cashCustomsDutyTotal"` // Net cash challan amount
	HasBlockingBCDOverride bool                `json:"hasBlockingBcdOverride"`
	CIFZeroLocked          bool                `json:"cifZeroLocked"`
	IncotermRule           IncotermRule        `json:"incotermRule"`
	PayloadBytes           int                 `json:"payloadBytes"`
	PayloadWarning         bool                `json:"payloadWarning"`
	// HasBlockingRoDTEPOverrun blocks save when a part's scrip debits exceed its Gross BCD,
	// a debit references an unknown part, or a scrip lacks live balance.
	HasBlockingRoDTEPOverrun bool                  `json:"hasBlockingRodtepOverrun,omitempty"`
	RoDTEPValidationErrors   []string              `json:"rodtepValidationErrors,omitempty"`
	RoDTEPValidationWarnings []string              `json:"rodtepValidationWarnings,omitempty"`
	RoDTEPScripChecks        []BOERoDTEPScripCheck `json:"rodtepScripChecks,omitempty"`
}

// BOECalculationContext preloads invoice lines and any existing saved calculation for a shipment.
type BOECalculationContext struct {
	Shipment Shipment             `json:"shipment"`
	Params   BOECalcParams        `json:"params"`
	Result   BOECalculationResult `json:"result"`
	HasSaved bool                 `json:"hasSaved"`
}

// BOECalculationSummary summarizes a saved row in boe_calculations joined with boe_details.
type BOECalculationSummary struct {
	ID               string  `json:"id"`
	ShipmentID       string  `json:"shipmentId"`
	BOEID            string  `json:"boeId"`
	BENumber         string  `json:"beNumber"`
	BEDate           string  `json:"beDate"`
	SupplierName     string  `json:"supplierName"`
	InvoiceNumber    string  `json:"invoiceNumber"`
	Status           string  `json:"status"`
	CustomsDutyTotal float64 `json:"customsDutyTotal"`
	DutyPaid         float64 `json:"dutyPaid"`
	AssessableTotal  float64 `json:"assessableTotal"`
	CreatedAt        string  `json:"createdAt"`
}

// BOEOverrideImportResult holds applied item overrides plus skipped row warnings.
type BOEOverrideImportResult struct {
	Items        []BOECalculationItemInput `json:"items"`
	AppliedCount int                       `json:"appliedCount"`
	SkippedCount int                       `json:"skippedCount"`
	Warnings     []CSVImportRowError       `json:"warnings"`
}

// BOEReconciliationDiff captures financial variance between computed duty and customs challan payment.
type BOEReconciliationDiff struct {
	ComputedDuty           float64 `json:"computedDuty"`
	CashDuty               float64 `json:"cashDuty"`
	DutyPaid               float64 `json:"dutyPaid"`
	DutyDifference         float64 `json:"dutyDifference"`
	IsReconciled           bool    `json:"isReconciled"`
	AssessableValue        float64 `json:"assessableValue"`
	ChallanAssessableValue float64 `json:"challanAssessableValue"`
	AssessableDifference   float64 `json:"assessableDifference"`
}

// BOECalculationDetail provides complete dossier for inspecting, auditing, viewing, and exporting a saved/reconciled BOE.
type BOECalculationDetail struct {
	ID             string                `json:"id"`
	ShipmentID     string                `json:"shipmentId"`
	BOEID          string                `json:"boeId"`
	BENumber       string                `json:"beNumber"`
	BEDate         string                `json:"beDate"`
	Location       string                `json:"location"`
	ChallanNumber  string                `json:"challanNumber"`
	PaymentDate    string                `json:"paymentDate"`
	DutyPaid       float64               `json:"dutyPaid"`
	RefID          string                `json:"refId"`
	TransactionID  string                `json:"transactionId"`
	SupplierName   string                `json:"supplierName"`
	InvoiceNumber  string                `json:"invoiceNumber"`
	Status         string                `json:"status"`
	CreatedAt      string                `json:"createdAt"`
	Params         BOECalcParams         `json:"params"`
	Result         BOECalculationResult  `json:"result"`
	Attachments    []BOEAttachment       `json:"attachments"`
	Reconciliation BOEReconciliationDiff `json:"reconciliation"`
}

// ParsedBOEItem represents one item row parsed from an Indian Customs ICEGATE BOE PDF (Part II + Part III).
type ParsedBOEItem struct {
	InvoiceSrNo        int     `json:"invoiceSrNo"`
	ItemSrNo           int     `json:"itemSrNo"`
	CTH                string  `json:"cth"`
	Description        string  `json:"description"`
	PartNumber         string  `json:"partNumber"`
	Quantity           float64 `json:"quantity"`
	Unit               string  `json:"unit"`
	UnitPrice          float64 `json:"unitPrice"`
	AssessableValueINR float64 `json:"assessableValueInr"`
	BCDRate            float64 `json:"bcdRate"`
	SWSRate            float64 `json:"swsRate"`
	IGSTRate           float64 `json:"igstRate"`
	BCDAmountINR       float64 `json:"bcdAmountInr"`
	SWSAmountINR       float64 `json:"swsAmountInr"`
	IGSTAmountINR      float64 `json:"igstAmountInr"`
	TotalDutyINR       float64 `json:"totalDutyInr"`
	NotificationNo     string  `json:"notificationNo"`
	NotificationSrNo   string  `json:"notificationSrNo"`
	CalculationMethod  string  `json:"calculationMethod"` // Standard, CEPA or Rodtep
}

// ParsedBOEInvoiceSection represents one commercial invoice valuation & duty section inside an ICEGATE BOE.
type ParsedBOEInvoiceSection struct {
	InvoiceSrNo             int             `json:"invoiceSrNo"`
	InvoiceNumber           string          `json:"invoiceNumber"`
	InvoiceDate             string          `json:"invoiceDate"`
	Currency                string          `json:"currency"`
	Incoterm                string          `json:"incoterm"`
	InvoiceValue            float64         `json:"invoiceValue"`
	ExchangeRate            float64         `json:"exchangeRate"`
	FreightCostINR          float64         `json:"freightCostInr"`
	MiscChargesINR          float64         `json:"miscChargesInr"`
	InsuranceRate           float64         `json:"insuranceRate"`
	ActualInsuranceINR      float64         `json:"actualInsuranceInr"`
	AssessableValueINR      float64         `json:"assessableValueInr"`
	TradeAgreement          string          `json:"tradeAgreement"`
	CertificateOfOriginNo   string          `json:"certificateOfOriginNo"`
	CertificateOfOriginDate string          `json:"certificateOfOriginDate"`
	Items                   []ParsedBOEItem `json:"items"`
}

// ParsedBOELicenceDebit is one row of ICEGATE BOE "F. LICENCE DETAILS".
type ParsedBOELicenceDebit struct {
	InvoiceSrNo   int     `json:"invoiceSrNo"`
	ItemSrNo      int     `json:"itemSrNo"`
	LicSrNo       int     `json:"licSrNo"`
	LicNo         string  `json:"licNo"`
	LicDate       string  `json:"licDate"`
	SchemeCode    string  `json:"schemeCode"` // e.g. "RD" (RoDTEP)
	PortCode      string  `json:"portCode"`   // e.g. "INMAA4"
	DebitValueINR float64 `json:"debitValueInr"`
	Quantity      float64 `json:"quantity"`
	Unit          string  `json:"unit"`
	DebitDutyINR  float64 `json:"debitDutyInr"`
}

// ParsedBOEDocument represents the structured output of parsing an uploaded BOE PDF or image.
type ParsedBOEDocument struct {
	BeNumber             string                    `json:"beNumber"`
	BeDate               string                    `json:"beDate"`
	Location             string                    `json:"location"`
	BeType               string                    `json:"beType"`
	BeStatus             string                    `json:"beStatus"`
	ShipmentMode         string                    `json:"shipmentMode"`
	OocDate              string                    `json:"oocDate"`
	TotalAssessableValue float64                   `json:"totalAssessableValue"`
	TotalDuty            float64                   `json:"totalDuty"`
	InterestINR          float64                   `json:"interestInr"`
	PenaltyINR           float64                   `json:"penaltyInr"`
	FineINR              float64                   `json:"fineInr"`
	TotalAmountINR       float64                   `json:"totalAmountInr"`
	ChallanNumber        string                    `json:"challanNumber"`
	PaymentDate          string                    `json:"paymentDate"`
	DutyPaid             float64                   `json:"dutyPaid"`
	ExchangeRates        map[string]float64        `json:"exchangeRates"`
	Invoices             []ParsedBOEInvoiceSection `json:"invoices"`
	RoDTEPDebits         []ParsedBOELicenceDebit   `json:"rodtepDebits,omitempty"`
	Source               string                    `json:"source"` // "icegate_deterministic" | "ai_fallback"
	ModelUsed            string                    `json:"modelUsed,omitempty"`
	Warnings             []string                  `json:"warnings,omitempty"`
}
