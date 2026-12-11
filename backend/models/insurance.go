package models

// Insurance decision values persisted in shipment_insurance_intimations.decision.
const (
	InsuranceDecisionPending     = "PENDING"
	InsuranceDecisionApply       = "APPLY"
	InsuranceDecisionNotRequired = "NOT_REQUIRED"
)

// Derived insurance workflow statuses computed from decision, email dispatch, policy number, and elapsed days.
const (
	InsuranceStatusPendingDecision         = "PENDING_DECISION"
	InsuranceStatusNotRequired             = "NOT_REQUIRED"
	InsuranceStatusApplyDraft              = "APPLY_DRAFT"
	InsuranceStatusEmailSentAwaitingPolicy = "EMAIL_SENT_AWAITING_POLICY"
	InsuranceStatusOverduePolicy           = "OVERDUE_POLICY"
	InsuranceStatusPolicyReceived          = "POLICY_RECEIVED"
)

// OpenCoverConfig represents global Open Cover marine insurance policy and agent defaults in app_settings.
type OpenCoverConfig struct {
	OpenCoverPolicyNumber  string `json:"openCoverPolicyNumber"`
	AgentName              string `json:"agentName"`
	AgentEmail             string `json:"agentEmail"`
	AgentCC                string `json:"agentCc"`
	DefaultLocationTo      string `json:"defaultLocationTo"`
	DefaultPortOfDischarge string `json:"defaultPortOfDischarge"`
	DefaultPackaging       string `json:"defaultPackaging"`
	PolicyReminderDays     int    `json:"policyReminderDays"`
}

// ShipmentInsuranceStatusSummary captures lightweight per-shipment insurance status for list views.
type ShipmentInsuranceStatusSummary struct {
	ShipmentID         string `json:"shipmentId"`
	Incoterm           string `json:"incoterm"`
	IsBuyerScope       bool   `json:"isBuyerScope"`
	Decision           string `json:"decision"`
	EmailSentAt        string `json:"emailSentAt"`
	PolicyNumber       string `json:"policyNumber"`
	DerivedStatus      string `json:"derivedStatus"`
	DaysSinceEmailSent int    `json:"daysSinceEmailSent"`
	IsOverdue          bool   `json:"isOverdue"`
}

// ShipmentInsuranceDetail bundles persisted intimation fields, shipment context, live CBIC rate, and derived status.
type ShipmentInsuranceDetail struct {
	ID                     string  `json:"id"`
	ShipmentID             string  `json:"shipmentId"`
	SupplierName           string  `json:"supplierName"`
	InvoiceNumber          string  `json:"invoiceNumber"`
	InvoiceDate            string  `json:"invoiceDate"`
	Incoterm               string  `json:"incoterm"`
	IsBuyerScope           bool    `json:"isBuyerScope"`
	Decision               string  `json:"decision"`
	DecisionReason         string  `json:"decisionReason"`
	DecidedBy              string  `json:"decidedBy"`
	DecidedAt              string  `json:"decidedAt"`
	DescriptionOfGoods     string  `json:"descriptionOfGoods"`
	Packaging              string  `json:"packaging"`
	InvoiceCurrency        string  `json:"invoiceCurrency"`
	InvoiceValueFC         float64 `json:"invoiceValueFc"`
	CBICRateDate           string  `json:"cbicRateDate"`
	CBICExchangeRate       float64 `json:"cbicExchangeRate"`
	CBICNotificationNo     string  `json:"cbicNotificationNo"`
	LiveCBICRate           float64 `json:"liveCbicRate"`
	LiveCBICDate           string  `json:"liveCbicDate"`
	LiveCBICNotificationNo string  `json:"liveCbicNotificationNo"`
	CBICRateMissing        bool    `json:"cbicRateMissing"`
	InvoiceValueINR        float64 `json:"invoiceValueInr"`
	InvoiceValuePlus10INR  float64 `json:"invoiceValuePlus10Inr"`
	FinalSumInsuredINR     float64 `json:"finalSumInsuredInr"`
	TransitMode            string  `json:"transitMode"`
	LocationFrom           string  `json:"locationFrom"`
	LocationTo             string  `json:"locationTo"`
	PortOfLoading          string  `json:"portOfLoading"`
	PortOfDischarge        string  `json:"portOfDischarge"`
	BLAWBLRGRNo            string  `json:"blAwbLrGrNo"`
	BLAWBLRGRDate          string  `json:"blAwbLrGrDate"`
	EmailSentAt            string  `json:"emailSentAt"`
	EmailSentTo            string  `json:"emailSentTo"`
	EmailSubject           string  `json:"emailSubject"`
	PolicyNumber           string  `json:"policyNumber"`
	PolicyDate             string  `json:"policyDate"`
	PolicyEnteredAt        string  `json:"policyEnteredAt"`
	PolicyEnteredBy        string  `json:"policyEnteredBy"`
	Remarks                string  `json:"remarks"`
	DerivedStatus          string  `json:"derivedStatus"`
	DaysSinceEmailSent     int     `json:"daysSinceEmailSent"`
	IsOverdue              bool    `json:"isOverdue"`
	ReminderDays           int     `json:"reminderDays"`
	IsFrozen               bool    `json:"isFrozen"`
	CreatedAt              string  `json:"createdAt"`
	UpdatedAt              string  `json:"updatedAt"`
}

// SaveShipmentInsuranceInput carries manual insurance decision and 15-column declaration fields for upsert.
type SaveShipmentInsuranceInput struct {
	ShipmentID         string  `json:"shipmentId"`
	Decision           string  `json:"decision"`
	DecisionReason     string  `json:"decisionReason"`
	DescriptionOfGoods string  `json:"descriptionOfGoods"`
	Packaging          string  `json:"packaging"`
	CBICRateDate       string  `json:"cbicRateDate"`
	CBICExchangeRate   float64 `json:"cbicExchangeRate"`
	CBICNotificationNo string  `json:"cbicNotificationNo"`
	FinalSumInsuredINR float64 `json:"finalSumInsuredInr"`
	TransitMode        string  `json:"transitMode"`
	LocationFrom       string  `json:"locationFrom"`
	LocationTo         string  `json:"locationTo"`
	PortOfLoading      string  `json:"portOfLoading"`
	PortOfDischarge    string  `json:"portOfDischarge"`
	BLAWBLRGRNo        string  `json:"blAwbLrGrNo"`
	BLAWBLRGRDate      string  `json:"blAwbLrGrDate"`
	Remarks            string  `json:"remarks"`
}

// MarkInsuranceEmailSentInput records intimation email dispatch and optionally persists declaration edits.
type MarkInsuranceEmailSentInput struct {
	ShipmentID   string                      `json:"shipmentId"`
	EmailSentAt  string                      `json:"emailSentAt,omitempty"`
	EmailSentTo  string                      `json:"emailSentTo"`
	EmailSubject string                      `json:"emailSubject"`
	Declaration  *SaveShipmentInsuranceInput `json:"declaration,omitempty"`
}

// RecordInsurancePolicyInput records or corrects the returned insurance policy number and metadata.
type RecordInsurancePolicyInput struct {
	ShipmentID   string `json:"shipmentId"`
	PolicyNumber string `json:"policyNumber"`
	PolicyDate   string `json:"policyDate,omitempty"`
	Remarks      string `json:"remarks,omitempty"`
	AllowClear   bool   `json:"allowClear,omitempty"`
}

// OverdueInsuranceAlert describes an insured shipment whose policy number is overdue past the reminder threshold.
type OverdueInsuranceAlert struct {
	ShipmentID         string  `json:"shipmentId"`
	SupplierID         string  `json:"supplierId"`
	SupplierName       string  `json:"supplierName"`
	InvoiceNumber      string  `json:"invoiceNumber"`
	InvoiceDate        string  `json:"invoiceDate"`
	Incoterm           string  `json:"incoterm"`
	EmailSentAt        string  `json:"emailSentAt"`
	EmailSentTo        string  `json:"emailSentTo"`
	DaysElapsed        int     `json:"daysElapsed"`
	ReminderDays       int     `json:"reminderDays"`
	FinalSumInsuredINR float64 `json:"finalSumInsuredInr"`
}
