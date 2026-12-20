package models

// AITaskRoute overrides the active provider/model for a specific AI workflow task (e.g. tally_audit, classification, extraction, copilot).
type AITaskRoute struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// AISettings represents persisted AI integration settings and runtime quota status across supported providers.
type AISettings struct {
	Enabled               bool                   `json:"enabled"`
	Provider              string                 `json:"provider"`
	PrimaryModel          string                 `json:"primaryModel"`
	FallbackModels        []string               `json:"fallbackModels"`
	DailyCallLimit        int                    `json:"dailyCallLimit"`
	RedactSensitiveData   bool                   `json:"redactSensitiveData"`
	LocalBaseURL          string                 `json:"localBaseUrl,omitempty"`
	TaskRoutes            map[string]AITaskRoute `json:"taskRoutes,omitempty"`
	CopilotDailyTurnLimit int                    `json:"copilotDailyTurnLimit,omitempty"`
	CopilotTurnsUsedToday int                    `json:"copilotTurnsUsedToday,omitempty"`
	HasAPIKey             bool                   `json:"hasApiKey"`
	APIKeyHint            string                 `json:"apiKeyHint"`
	ConfiguredProviders   map[string]string      `json:"configuredProviders,omitempty"`
	CallsUsedToday        int                    `json:"callsUsedToday"`
	QuotaDateUTC          string                 `json:"quotaDateUtc"`
}

// SaveAISettingsInput updates non-secret AI configuration in app_settings.
type SaveAISettingsInput struct {
	Enabled               bool                   `json:"enabled"`
	Provider              string                 `json:"provider,omitempty"`
	PrimaryModel          string                 `json:"primaryModel"`
	FallbackModels        []string               `json:"fallbackModels"`
	DailyCallLimit        int                    `json:"dailyCallLimit"`
	RedactSensitiveData   bool                   `json:"redactSensitiveData"`
	LocalBaseURL          string                 `json:"localBaseUrl,omitempty"`
	TaskRoutes            map[string]AITaskRoute `json:"taskRoutes,omitempty"`
	CopilotDailyTurnLimit int                    `json:"copilotDailyTurnLimit,omitempty"`
}

// AIUsageFeatureStat summarizes AI ledger calls, tokens, and latency for a single feature tag.
type AIUsageFeatureStat struct {
	FeatureTag       string `json:"featureTag"`
	Calls            int    `json:"calls"`
	Errors           int    `json:"errors"`
	PromptTokens     int64  `json:"promptTokens"`
	CompletionTokens int64  `json:"completionTokens"`
	AvgLatencyMs     int64  `json:"avgLatencyMs"`
}

// AIUsageSummary summarizes aggregated AI telemetry from ai_usage_ledger over a rolling day window.
type AIUsageSummary struct {
	Days             int                  `json:"days"`
	TotalCalls       int                  `json:"totalCalls"`
	SuccessCalls     int                  `json:"successCalls"`
	ErrorCalls       int                  `json:"errorCalls"`
	PromptTokens     int64                `json:"promptTokens"`
	CompletionTokens int64                `json:"completionTokens"`
	AvgLatencyMs     int64                `json:"avgLatencyMs"`
	ByFeature        []AIUsageFeatureStat `json:"byFeature"`
}

// AIConnectionTestResult captures the outcome of a live OpenRouter API connectivity check.
type AIConnectionTestResult struct {
	Success   bool   `json:"success"`
	ModelUsed string `json:"modelUsed"`
	Message   string `json:"message"`
	LatencyMs int64  `json:"latencyMs"`
}

// AIErrorExplanationResult represents an AI-generated diagnostic summary for an error_memory entry.
type AIErrorExplanationResult struct {
	ErrorID   string `json:"errorId"`
	Summary   string `json:"summary"`
	ModelUsed string `json:"modelUsed"`
	Cached    bool   `json:"cached"`
}

// AIParsedExpenseLine represents one normalized expense line extracted from unstructured CHA/vendor text.
type AIParsedExpenseLine struct {
	ExpenseType string  `json:"expenseType"`
	BasicAmount float64 `json:"basicAmount"`
	CgstPct     float64 `json:"cgstPct"`
	SgstPct     float64 `json:"sgstPct"`
	IgstPct     float64 `json:"igstPct"`
	TdsPct      float64 `json:"tdsPct"`
	Remarks     string  `json:"remarks"`
}

// AIParseExpenseLinesResult wraps extracted expense lines and tab-delimited paste text for review.
type AIParseExpenseLinesResult struct {
	Lines              []AIParsedExpenseLine `json:"lines"`
	FormattedPasteText string                `json:"formattedPasteText"`
	ModelUsed          string                `json:"modelUsed"`
	Cached             bool                  `json:"cached"`
	Notes              string                `json:"notes"`
}

// AIDraftCommunicationInput configures a short supplier/CHA follow-up draft request.
type AIDraftCommunicationInput struct {
	Purpose        string `json:"purpose"`
	RecipientName  string `json:"recipientName"`
	ReferenceNo    string `json:"referenceNo"`
	ContextSummary string `json:"contextSummary"`
	Channel        string `json:"channel"`
}

// AIDraftCommunicationResult returns an editable email/message draft.
type AIDraftCommunicationResult struct {
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	ModelUsed string `json:"modelUsed"`
}

// AIFreeModelOption describes a live chat model available on an AI provider.
type AIFreeModelOption struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int    `json:"contextLength"`
	Modality      string `json:"modality"`
	SupportsTools bool   `json:"supportsTools"`
}

// AICsvHeaderMapResult maps expected CSV template columns to uploaded source CSV headers.
type AICsvHeaderMapResult struct {
	TargetToSource map[string]string `json:"targetToSource"`
	ModelUsed      string            `json:"modelUsed"`
	Cached         bool              `json:"cached"`
	Notes          string            `json:"notes"`
}

// AIExtractedInvoiceLine represents one line item extracted from a commercial invoice text/image/PDF.
type AIExtractedInvoiceLine struct {
	PartNumber  string  `json:"partNumber"`
	Description string  `json:"description"`
	HsnCode     string  `json:"hsnCode"`
	Unit        string  `json:"unit"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   float64 `json:"unitPrice"`
}

// AIExtractedInvoiceResult represents structured commercial invoice header and line items extracted by AI.
type AIExtractedInvoiceResult struct {
	SupplierName       string                   `json:"supplierName"`
	InvoiceNumber      string                   `json:"invoiceNumber"`
	InvoiceDate        string                   `json:"invoiceDate"`
	Currency           string                   `json:"currency"`
	Incoterm           string                   `json:"incoterm"`
	TotalValue         float64                  `json:"totalValue"`
	BlAwbNumber        string                   `json:"blAwbNumber"`
	Lines              []AIExtractedInvoiceLine `json:"lines"`
	FormattedPasteText string                   `json:"formattedPasteText"`
	ModelUsed          string                   `json:"modelUsed"`
	Cached             bool                     `json:"cached"`
	Notes              string                   `json:"notes"`
}

// AIHSNCandidate represents one candidate Indian Customs Tariff (HSN/CTH) classification.
type AIHSNCandidate struct {
	HsnCode     string `json:"hsnCode"`
	Description string `json:"description"`
	Rationale   string `json:"rationale"`
}

// AISuggestHSNResult wraps AI-suggested candidate HSN headings and item metadata for operator verification.
type AISuggestHSNResult struct {
	Candidates        []AIHSNCandidate `json:"candidates"`
	SuggestedCategory string           `json:"suggestedCategory"`
	SuggestedEndUse   string           `json:"suggestedEndUse"`
	ModelUsed         string           `json:"modelUsed"`
	Cached            bool             `json:"cached"`
	Notes             string           `json:"notes"`
}

// AIInsightBriefResult holds a concise AI executive briefing or landed-cost variance summary.
type AIInsightBriefResult struct {
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	Bullets     []string `json:"bullets"`
	FocusAction string   `json:"focusAction"`
	ModelUsed   string   `json:"modelUsed"`
	Cached      bool     `json:"cached"`
}

// AIExtractedBOEResult captures Bill of Entry First/Final Copy and duty challan fields extracted by AI.
type AIExtractedBOEResult struct {
	BeNumber             string  `json:"beNumber"`
	BeDate               string  `json:"beDate"`
	Location             string  `json:"location"`
	OocDate              string  `json:"oocDate"`
	TotalAssessableValue float64 `json:"totalAssessableValue"`
	TotalDuty            float64 `json:"totalDuty"`
	DutyPaid             float64 `json:"dutyPaid"`
	PaymentDate          string  `json:"paymentDate"`
	ChallanNumber        string  `json:"challanNumber"`
	RefId                string  `json:"refId"`
	TransactionId        string  `json:"transactionId"`
	ModelUsed            string  `json:"modelUsed"`
	Cached               bool    `json:"cached"`
	Notes                string  `json:"notes"`
}

// AIParsedCBICRate represents one currency rate row parsed from a CBIC gazette notification.
type AIParsedCBICRate struct {
	CurrencyCode string  `json:"currencyCode"`
	CurrencyName string  `json:"currencyName"`
	CurrencyUnit float64 `json:"currencyUnit"`
	RateImport   float64 `json:"rateImport"`
	RateExport   float64 `json:"rateExport"`
}

// AIParsedCBICResult wraps CBIC notification metadata and currency rates extracted by AI fallback.
type AIParsedCBICResult struct {
	NotificationNumber string             `json:"notificationNumber"`
	EffectiveFrom      string             `json:"effectiveFrom"`
	Rates              []AIParsedCBICRate `json:"rates"`
	ModelUsed          string             `json:"modelUsed"`
	Cached             bool               `json:"cached"`
	Notes              string             `json:"notes"`
}

// AITechnicalWriteUpInput provides item metadata for generating a customs-ready technical write-up.
type AITechnicalWriteUpInput struct {
	PartNumber      string `json:"partNumber"`
	ItemDescription string `json:"itemDescription"`
	HsnCode         string `json:"hsnCode"`
	Category        string `json:"category"`
	EndUse          string `json:"endUse"`
	CountryOfOrigin string `json:"countryOfOrigin"`
	ExistingNotes   string `json:"existingNotes"`
}

// AITechnicalWriteUpResult returns the generated technical write-up text for operator review.
type AITechnicalWriteUpResult struct {
	WriteUp   string `json:"writeUp"`
	ModelUsed string `json:"modelUsed"`
	Cached    bool   `json:"cached"`
}

// AIExtractedLogisticsAttachment carries extracted text from one email attachment (PDF/.xlsx) for logistics AI parsing.
type AIExtractedLogisticsAttachment struct {
	Filename      string `json:"filename"`
	MimeType      string `json:"mimeType,omitempty"`
	ExtractedText string `json:"extractedText"`
}

// AIExtractedLogisticsInput bundles email metadata, body text, attachment text, and rendered page images for extraction.
type AIExtractedLogisticsInput struct {
	Subject            string                           `json:"subject"`
	FromHeader         string                           `json:"fromHeader"`
	ForwardedFrom      string                           `json:"forwardedFrom"`
	ReceivedAt         string                           `json:"receivedAt"`
	BodyText           string                           `json:"bodyText"`
	Attachments        []AIExtractedLogisticsAttachment `json:"attachments"`
	ImageDataURLs      []string                         `json:"imageDataUrls"`
	CustomInstructions string                           `json:"customInstructions,omitempty"`
	ProviderOverride   string                           `json:"providerOverride,omitempty"`
	ModelOverride      string                           `json:"modelOverride,omitempty"`
}

// AIExtractedContainer represents a container number and size/type extracted from a logistics email or attachment.
type AIExtractedContainer struct {
	ContainerNumber   string `json:"containerNumber"`
	ContainerSizeType string `json:"containerSizeType"`
}

// AIExtractedLogisticsLine represents an invoice line item extracted from a logistics email or attachment.
// Intentionally omits any HSNCode field so supplier tariff codes are never propagated into Import Manager.
type AIExtractedLogisticsLine struct {
	PartNumber  string  `json:"partNumber"`
	Description string  `json:"description"`
	Unit        string  `json:"unit"`
	Quantity    float64 `json:"quantity"`
	UnitPrice   float64 `json:"unitPrice"`
}

// AIExtractedLogisticsResult captures classified shipment, BL/AWB, container, and invoice fields extracted from an email.
type AIExtractedLogisticsResult struct {
	DocCategory   string                     `json:"docCategory"`
	SupplierName  string                     `json:"supplierName"`
	GoodsCategory string                     `json:"goodsCategory"`
	Incoterm      string                     `json:"incoterm"`
	ShipmentMode  string                     `json:"shipmentMode"`
	ShipmentType  string                     `json:"shipmentType"`
	Status        string                     `json:"status,omitempty"`
	InvoiceNumber string                     `json:"invoiceNumber"`
	InvoiceDate   string                     `json:"invoiceDate"`
	Currency      string                     `json:"currency"`
	TotalValue    float64                    `json:"totalValue"`
	BLAWBNumber   string                     `json:"blAwbNumber"`
	BLAWBDate     string                     `json:"blAwbDate"`
	VesselName    string                     `json:"vesselName"`
	ForwarderName string                     `json:"forwarderName"`
	CHAName       string                     `json:"chaName"`
	DONumber      string                     `json:"doNumber,omitempty"`
	DOReleaseDate string                     `json:"doReleaseDate,omitempty"`
	DOStatus      string                     `json:"doStatus,omitempty"`
	ETD           string                     `json:"etd"`
	ETA           string                     `json:"eta"`
	RevisedETA    string                     `json:"revisedEta"`
	ActualETD     string                     `json:"actualEtd"`
	ActualETA     string                     `json:"actualEta"`
	GrossWeightKg float64                    `json:"grossWeightKg"`
	Containers    []AIExtractedContainer     `json:"containers"`
	Lines         []AIExtractedLogisticsLine `json:"lines"`
	Notes         string                     `json:"notes,omitempty"`
	Confidence    string                     `json:"confidence,omitempty"`
	ModelUsed     string                     `json:"modelUsed"`
	Cached        bool                       `json:"cached"`
}
