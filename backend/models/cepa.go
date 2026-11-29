package models

// CEPASavingsFilter filters CEPA preferential duty savings analytics across BOEs, suppliers, and parts.
type CEPASavingsFilter struct {
	StartDate       string `json:"startDate"`
	EndDate         string `json:"endDate"`
	TradeAgreement  string `json:"tradeAgreement"`
	SupplierID      string `json:"supplierId"`
	CountryOfOrigin string `json:"countryOfOrigin"`
	OnlyReconciled  bool   `json:"onlyReconciled"`
	Search          string `json:"search"`
}

// CEPASavingsKPIs summarizes CEPA duty savings (BCD + cascading SWS only), effective rate drops, and COO compliance.
type CEPASavingsKPIs struct {
	TotalCEPABOEs             int     `json:"totalCepaBoes"`
	TotalCEPALines            int     `json:"totalCepaLines"`
	TotalAssessableValue      float64 `json:"totalAssessableValue"`
	StandardBCDTotal          float64 `json:"standardBcdTotal"`
	StandardSWSTotal          float64 `json:"standardSwsTotal"`
	StandardDutyTotal         float64 `json:"standardDutyTotal"` // Standard BCD + SWS
	CEPABCDTotal              float64 `json:"cepaBcdTotal"`
	CEPASWSTotal              float64 `json:"cepaSwsTotal"`
	CEPADutyTotal             float64 `json:"cepaDutyTotal"` // CEPA BCD + SWS
	BCDSavings                float64 `json:"bcdSavings"`
	SWSSavings                float64 `json:"swsSavings"`
	TotalSavings              float64 `json:"totalSavings"` // BCDSavings + SWSSavings
	EffectiveStandardBCDRate  float64 `json:"effectiveStandardBcdRate"`
	EffectiveCEPABCDRate      float64 `json:"effectiveCepaBcdRate"`
	COODocumentedBOEs         int     `json:"cooDocumentedBoes"`
	COOMissingBOEs            int     `json:"cooMissingBoes"`
	COOCompliancePercent      float64 `json:"cooCompliancePercent"`
	ComplianceIssueCount      int     `json:"complianceIssueCount"`
	MissedOpportunityCount    int     `json:"missedOpportunityCount"`
	MissedOpportunityValueINR float64 `json:"missedOpportunityValueInr"`
}

// CEPASavingsLineRow captures item-level Standard counterfactual vs CEPA assessed BCD & SWS duties and savings.
type CEPASavingsLineRow struct {
	BOECalcID         string  `json:"boeCalcId"`
	ShipmentID        string  `json:"shipmentId"`
	BENumber          string  `json:"beNumber"`
	BEDate            string  `json:"beDate"`
	InvoiceNumber     string  `json:"invoiceNumber"`
	SupplierName      string  `json:"supplierName"`
	CountryOfOrigin   string  `json:"countryOfOrigin"`
	TradeAgreement    string  `json:"tradeAgreement"`
	ItemID            string  `json:"itemId"`
	PartNumber        string  `json:"partNumber"`
	Description       string  `json:"description"`
	HSNCode           string  `json:"hsnCode"`
	Unit              string  `json:"unit"`
	Quantity          float64 `json:"quantity"`
	AssessableValue   float64 `json:"assessableValue"`
	StandardBCDRate   float64 `json:"standardBcdRate"`
	StandardSWSRate   float64 `json:"standardSwsRate"`
	CEPABCDRate       float64 `json:"cepaBcdRate"`
	CEPASWSRate       float64 `json:"cepaSwsRate"`
	StandardBCD       float64 `json:"standardBcd"`
	StandardSWS       float64 `json:"standardSws"`
	StandardTotalDuty float64 `json:"standardTotalDuty"` // Standard BCD + SWS
	CEPABCD           float64 `json:"cepaBcd"`
	CEPASWS           float64 `json:"cepaSws"`
	CEPATotalDuty     float64 `json:"cepaTotalDuty"` // CEPA BCD + SWS
	BCDSavings        float64 `json:"bcdSavings"`
	SWSSavings        float64 `json:"swsSavings"`
	TotalSavings      float64 `json:"totalSavings"` // BCDSavings + SWSSavings
}

// CEPASavingsBOERow summarizes CEPA BCD + SWS savings and Certificate of Origin status for a single Bill of Entry.
type CEPASavingsBOERow struct {
	BOECalcID               string               `json:"boeCalcId"`
	BOEID                   string               `json:"boeId"`
	ShipmentID              string               `json:"shipmentId"`
	BENumber                string               `json:"beNumber"`
	BEDate                  string               `json:"beDate"`
	Location                string               `json:"location"`
	InvoiceNumber           string               `json:"invoiceNumber"`
	SupplierID              string               `json:"supplierId"`
	SupplierName            string               `json:"supplierName"`
	CountryOfOrigin         string               `json:"countryOfOrigin"`
	Status                  string               `json:"status"`
	TradeAgreement          string               `json:"tradeAgreement"`
	CertificateOfOriginNo   string               `json:"certificateOfOriginNo"`
	CertificateOfOriginDate string               `json:"certificateOfOriginDate"`
	COODocumented           bool                 `json:"cooDocumented"`
	CEPALineCount           int                  `json:"cepaLineCount"`
	TotalLineCount          int                  `json:"totalLineCount"`
	AssessableValue         float64              `json:"assessableValue"`
	StandardBCD             float64              `json:"standardBcd"`
	StandardSWS             float64              `json:"standardSws"`
	StandardTotalDuty       float64              `json:"standardTotalDuty"` // Standard BCD + SWS
	CEPABCD                 float64              `json:"cepaBcd"`
	CEPASWS                 float64              `json:"cepaSws"`
	CEPATotalDuty           float64              `json:"cepaTotalDuty"` // CEPA BCD + SWS
	BCDSavings              float64              `json:"bcdSavings"`
	SWSSavings              float64              `json:"swsSavings"`
	TotalSavings            float64              `json:"totalSavings"` // BCDSavings + SWSSavings
	EffectiveStandardBCD    float64              `json:"effectiveStandardBcd"`
	EffectiveCEPABCD        float64              `json:"effectiveCepaBcd"`
	Lines                   []CEPASavingsLineRow `json:"lines"`
}

// CEPASavingsPartSummary aggregates CEPA BCD + SWS savings by part number and HSN code.
type CEPASavingsPartSummary struct {
	PartNumber           string  `json:"partNumber"`
	Description          string  `json:"description"`
	HSNCode              string  `json:"hsnCode"`
	Unit                 string  `json:"unit"`
	BOECount             int     `json:"boeCount"`
	TotalQuantity        float64 `json:"totalQuantity"`
	TotalAssessableValue float64 `json:"totalAssessableValue"`
	AvgStandardBCDRate   float64 `json:"avgStandardBcdRate"`
	AvgCEPABCDRate       float64 `json:"avgCepaBcdRate"`
	BCDSavings           float64 `json:"bcdSavings"`
	SWSSavings           float64 `json:"swsSavings"`
	TotalSavings         float64 `json:"totalSavings"` // BCDSavings + SWSSavings
	UnitSavings          float64 `json:"unitSavings"`  // TotalSavings / TotalQuantity
}

// CEPASavingsAgreementSummary aggregates CEPA BCD + SWS savings by Trade Agreement.
type CEPASavingsAgreementSummary struct {
	TradeAgreement  string  `json:"tradeAgreement"`
	BOECount        int     `json:"boeCount"`
	LineCount       int     `json:"lineCount"`
	AssessableValue float64 `json:"assessableValue"`
	BCDSavings      float64 `json:"bcdSavings"`
	SWSSavings      float64 `json:"swsSavings"`
	TotalSavings    float64 `json:"totalSavings"` // BCDSavings + SWSSavings
	SharePercent    float64 `json:"sharePercent"`
}

// CEPASavingsSupplierSummary aggregates CEPA BCD + SWS savings by supplier and origin country.
type CEPASavingsSupplierSummary struct {
	SupplierID      string  `json:"supplierId"`
	SupplierName    string  `json:"supplierName"`
	CountryOfOrigin string  `json:"countryOfOrigin"`
	BOECount        int     `json:"boeCount"`
	AssessableValue float64 `json:"assessableValue"`
	BCDSavings      float64 `json:"bcdSavings"`
	SWSSavings      float64 `json:"swsSavings"`
	TotalSavings    float64 `json:"totalSavings"` // BCDSavings + SWSSavings
}

// CEPASavingsMonthlyPoint captures monthly BCD & SWS savings trends for charts.
type CEPASavingsMonthlyPoint struct {
	Period          string  `json:"period"`
	BOECount        int     `json:"boeCount"`
	AssessableValue float64 `json:"assessableValue"`
	BCDSavings      float64 `json:"bcdSavings"`
	SWSSavings      float64 `json:"swsSavings"`
	TotalSavings    float64 `json:"totalSavings"` // BCDSavings + SWSSavings
}

// CEPAComplianceIssue highlights missing COO metadata or non-saving CEPA lines.
type CEPAComplianceIssue struct {
	BOECalcID      string  `json:"boeCalcId"`
	ShipmentID     string  `json:"shipmentId"`
	BENumber       string  `json:"beNumber"`
	BEDate         string  `json:"beDate"`
	SupplierName   string  `json:"supplierName"`
	InvoiceNumber  string  `json:"invoiceNumber"`
	TradeAgreement string  `json:"tradeAgreement"`
	IssueType      string  `json:"issueType"` // MISSING_COO, ZERO_SAVINGS, RATE_INCREASE
	Severity       string  `json:"severity"`  // warning, error, info
	Message        string  `json:"message"`
	TotalSavings   float64 `json:"totalSavings"`
}

// CEPAMissedOpportunity identifies Standard-method BOE lines from FTA-partner origins that paid BCD > 0%.
type CEPAMissedOpportunity struct {
	BOECalcID          string  `json:"boeCalcId"`
	ShipmentID         string  `json:"shipmentId"`
	BENumber           string  `json:"beNumber"`
	BEDate             string  `json:"beDate"`
	SupplierName       string  `json:"supplierName"`
	CountryOfOrigin    string  `json:"countryOfOrigin"`
	InvoiceNumber      string  `json:"invoiceNumber"`
	PartNumber         string  `json:"partNumber"`
	HSNCode            string  `json:"hsnCode"`
	AssessableValue    float64 `json:"assessableValue"`
	AppliedMethod      string  `json:"appliedMethod"`
	AppliedBCDRate     float64 `json:"appliedBcdRate"`
	PaidBCDAmount      float64 `json:"paidBcdAmount"`
	SuggestedAgreement string  `json:"suggestedAgreement"`
	Note               string  `json:"note"`
}

// CEPASavingsReport is the full payload returned by the CEPA Savings Details service.
type CEPASavingsReport struct {
	KPIs                CEPASavingsKPIs               `json:"kpis"`
	MonthlyTrend        []CEPASavingsMonthlyPoint     `json:"monthlyTrend"`
	ByAgreement         []CEPASavingsAgreementSummary `json:"byAgreement"`
	BySupplier          []CEPASavingsSupplierSummary  `json:"bySupplier"`
	ByPart              []CEPASavingsPartSummary      `json:"byPart"`
	BOERows             []CEPASavingsBOERow           `json:"boeRows"`
	ComplianceIssues    []CEPAComplianceIssue         `json:"complianceIssues"`
	MissedOpportunities []CEPAMissedOpportunity       `json:"missedOpportunities"`
	TradeAgreements     []string                      `json:"tradeAgreements"`
	Countries           []string                      `json:"countries"`
}
