package models

// GmailAgentConfig represents persisted Gmail AI Agent polling and sender settings in app_settings.
type GmailAgentConfig struct {
	Enabled                bool     `json:"enabled"`
	ReuseDriveOAuthClient  bool     `json:"reuseDriveOAuthClient"`
	AllowedSenders         []string `json:"allowedSenders"`
	PollingIntervalMinutes int      `json:"pollingIntervalMinutes"`
	LookbackDays           int      `json:"lookbackDays"`
	AIProvider             string   `json:"aiProvider,omitempty"`
	AIModel                string   `json:"aiModel,omitempty"`
	LastSyncAt             string   `json:"lastSyncAt"`
	LastSyncStatus         string   `json:"lastSyncStatus"`
	LastSyncError          string   `json:"lastSyncError"`
	LastSyncNewCount       int      `json:"lastSyncNewCount"`
}

// SaveGmailAgentConfigInput updates Gmail AI Agent polling and sender filtering settings.
type SaveGmailAgentConfigInput struct {
	Enabled                bool     `json:"enabled"`
	ReuseDriveOAuthClient  bool     `json:"reuseDriveOAuthClient"`
	AllowedSenders         []string `json:"allowedSenders"`
	PollingIntervalMinutes int      `json:"pollingIntervalMinutes"`
	LookbackDays           int      `json:"lookbackDays"`
	AIProvider             string   `json:"aiProvider,omitempty"`
	AIModel                string   `json:"aiModel,omitempty"`
}

// GmailOAuthClientInput registers Google Cloud OAuth2 desktop client credentials for Gmail.
type GmailOAuthClientInput struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// GmailOAuthStatus describes stored per-company Gmail OAuth2 credentials and connection state.
type GmailOAuthStatus struct {
	Connected        bool   `json:"connected"`
	HasClientConfig  bool   `json:"hasClientConfig"`
	UsingDriveClient bool   `json:"usingDriveClient"`
	AccountEmail     string `json:"accountEmail,omitempty"`
	TokenExpiry      string `json:"tokenExpiry,omitempty"`
	TokenStatus      string `json:"tokenStatus,omitempty"` // valid | refreshable | expired | disconnected
	Message          string `json:"message,omitempty"`
}

// GmailSyncResult summarizes one Gmail inbox sync pass.
type GmailSyncResult struct {
	FetchedCount     int      `json:"fetchedCount"`
	NewEmailsCount   int      `json:"newEmailsCount"`
	SkippedCount     int      `json:"skippedCount"`
	PendingPrepCount int      `json:"pendingPrepCount"`
	PendingAICount   int      `json:"pendingAiCount"`
	ProcessedCount   int      `json:"processedCount"`
	ErrorCount       int      `json:"errorCount"`
	SyncedAt         string   `json:"syncedAt"`
	Errors           []string `json:"errors,omitempty"`
}

// GmailPendingAttachment describes an attachment queued for frontend preparation (PDF/.xlsx/image).
type GmailPendingAttachment struct {
	ID         string `json:"id"`
	EmailID    string `json:"emailId"`
	Filename   string `json:"filename"`
	MimeType   string `json:"mimeType"`
	SizeBytes  int64  `json:"sizeBytes"`
	PrepStatus string `json:"prepStatus"`
}

// GmailAttachmentPayload delivers decrypted attachment bytes for frontend preparation or preview.
type GmailAttachmentPayload struct {
	ID            string `json:"id"`
	EmailID       string `json:"emailId"`
	Filename      string `json:"filename"`
	MimeType      string `json:"mimeType"`
	SizeBytes     int64  `json:"sizeBytes"`
	Base64Data    string `json:"base64Data"`
	ExtractedText string `json:"extractedText,omitempty"`
	PrepStatus    string `json:"prepStatus"`
	PrepError     string `json:"prepError,omitempty"`
}

// GmailPreparedAttachmentInput carries extracted text and status submitted back by the frontend bridge.
type GmailPreparedAttachmentInput struct {
	AttachmentID  string `json:"attachmentId"`
	ExtractedText string `json:"extractedText"`
	PrepStatus    string `json:"prepStatus"` // READY | UNSUPPORTED | FAILED
	PrepError     string `json:"prepError,omitempty"`
}

// GmailExtractedContainer represents a container number and size/type extracted from a logistics email.
type GmailExtractedContainer struct {
	ContainerNumber   string `json:"containerNumber"`
	ContainerSizeType string `json:"containerSizeType"`
}

// GmailExtractedLine represents an invoice line item extracted from email/attachments plus Item Master preview fields.
type GmailExtractedLine struct {
	PartNumber            string  `json:"partNumber"`
	Description           string  `json:"description"`
	Unit                  string  `json:"unit"`
	Quantity              float64 `json:"quantity"`
	UnitPrice             float64 `json:"unitPrice"`
	ContainerNumber       string  `json:"containerNumber,omitempty"`
	ItemID                string  `json:"itemId,omitempty"`
	MasterItemDescription string  `json:"masterItemDescription,omitempty"`
	MasterUnit            string  `json:"masterUnit,omitempty"`
	HSNCode               string  `json:"hsnCode,omitempty"`
	DutyPercent           float64 `json:"dutyPercent,omitempty"`
	SWSPercent            float64 `json:"swsPercent,omitempty"`
	IGSTPercent           float64 `json:"igstPercent,omitempty"`
	MasterUnitPrice       float64 `json:"masterUnitPrice,omitempty"`
	PriceDiverged         bool    `json:"priceDiverged,omitempty"`
	Matched               bool    `json:"matched"`
}

// GmailExtractedPayload holds canonical shipment, BL, container, and invoice fields staged on a proposal.
type GmailExtractedPayload struct {
	DocCategory   string                    `json:"docCategory"`
	SupplierName  string                    `json:"supplierName"`
	GoodsCategory string                    `json:"goodsCategory"`
	Incoterm      string                    `json:"incoterm"`
	ShipmentMode  string                    `json:"shipmentMode"`
	ShipmentType  string                    `json:"shipmentType"`
	Status        string                    `json:"status,omitempty"`
	InvoiceNumber string                    `json:"invoiceNumber"`
	InvoiceDate   string                    `json:"invoiceDate"`
	Currency      string                    `json:"currency"`
	TotalValue    float64                   `json:"totalValue"`
	BLAWBNumber   string                    `json:"blAwbNumber"`
	BLAWBDate     string                    `json:"blAwbDate"`
	VesselName    string                    `json:"vesselName"`
	ForwarderName string                    `json:"forwarderName"`
	CHAName       string                    `json:"chaName"`
	DONumber      string                    `json:"doNumber,omitempty"`
	DOReleaseDate string                    `json:"doReleaseDate,omitempty"`
	DOStatus      string                    `json:"doStatus,omitempty"`
	ETD           string                    `json:"etd"`
	ETA           string                    `json:"eta"`
	RevisedETA    string                    `json:"revisedEta"`
	ActualETD     string                    `json:"actualEtd"`
	ActualETA     string                    `json:"actualEta"`
	GrossWeightKg float64                   `json:"grossWeightKg"`
	Containers    []GmailExtractedContainer `json:"containers"`
	Lines         []GmailExtractedLine      `json:"lines"`
	Notes         string                    `json:"notes,omitempty"`
	Confidence    string                    `json:"confidence,omitempty"`
}

// GmailDiffField represents a single proposed field change when updating an existing shipment.
type GmailDiffField struct {
	Field    string `json:"field"`
	Label    string `json:"label"`
	OldValue string `json:"oldValue"`
	NewValue string `json:"newValue"`
	Selected bool   `json:"selected"`
}

// GmailProposalDiff describes field, container, and invoice diffs against a matched shipment.
type GmailProposalDiff struct {
	MatchedShipmentID     string                    `json:"matchedShipmentId,omitempty"`
	MatchedInvoiceNumber  string                    `json:"matchedInvoiceNumber,omitempty"`
	MatchedBLAWBNumber    string                    `json:"matchedBlAwbNumber,omitempty"`
	MatchedSupplierID     string                    `json:"matchedSupplierId,omitempty"`
	MatchedSupplierName   string                    `json:"matchedSupplierName,omitempty"`
	Fields                []GmailDiffField          `json:"fields"`
	AddContainers         []GmailExtractedContainer `json:"addContainers"`
	InvoiceAction         string                    `json:"invoiceAction"` // ADD_INVOICE | NONE
	InvoiceAlreadyExists  bool                      `json:"invoiceAlreadyExists"`
	ExistingInvoiceID     string                    `json:"existingInvoiceId,omitempty"`
	ExistingInvoiceStatus string                    `json:"existingInvoiceStatus,omitempty"`
	BlockedReason         string                    `json:"blockedReason,omitempty"`
}

// GmailMissingPartInfo identifies an extracted part number missing from item_master.
type GmailMissingPartInfo struct {
	PartNumber    string `json:"partNumber"`
	Description   string `json:"description"`
	InvoiceNumber string `json:"invoiceNumber"`
}

// GmailMissingMastersAlert captures unmatched Supplier or Item Master dependencies blocking approval.
type GmailMissingMastersAlert struct {
	HasMissing          bool                   `json:"hasMissing"`
	InvoiceNumber       string                 `json:"invoiceNumber"`
	MissingSupplier     bool                   `json:"missingSupplier"`
	MissingSupplierName string                 `json:"missingSupplierName,omitempty"`
	MissingParts        []GmailMissingPartInfo `json:"missingParts"`
	Message             string                 `json:"message"`
}

// GmailProposalSummary represents a compact queue item in the Verify & Approve left pane.
type GmailProposalSummary struct {
	ID                   string `json:"id"`
	EmailID              string `json:"emailId"`
	GmailMessageID       string `json:"gmailMessageId"`
	Subject              string `json:"subject"`
	FromHeader           string `json:"fromHeader"`
	ForwardedFrom        string `json:"forwardedFrom"`
	ReceivedAt           string `json:"receivedAt"`
	ProposalAction       string `json:"proposalAction"` // CREATE_SHIPMENT | UPDATE_SHIPMENT | NO_ACTION
	DocCategory          string `json:"docCategory"`    // PRE_ALERT | UPCOMING_SHIPMENT | COMMERCIAL_INVOICE | BL_DETAILS | MIXED | UNRELATED
	ApprovalStatus       string `json:"approvalStatus"` // PENDING_REVIEW | NEEDS_MASTER_DATA | APPROVED | REJECTED | IGNORED
	MatchedShipmentID    string `json:"matchedShipmentId,omitempty"`
	ApprovedShipmentID   string `json:"approvedShipmentId,omitempty"`
	MatchReason          string `json:"matchReason,omitempty"`
	ResolvedSupplierID   string `json:"resolvedSupplierId,omitempty"`
	ResolvedSupplierName string `json:"resolvedSupplierName,omitempty"`
	ExtractedSupplier    string `json:"extractedSupplier,omitempty"`
	InvoiceNumber        string `json:"invoiceNumber,omitempty"`
	BLAWBNumber          string `json:"blAwbNumber,omitempty"`
	HasMissingMasters    bool   `json:"hasMissingMasters"`
	BlockedReason        string `json:"blockedReason,omitempty"`
	DuplicateWarning     string `json:"duplicateWarning,omitempty"`
	AttachmentCount      int    `json:"attachmentCount"`
	ModelUsed            string `json:"modelUsed,omitempty"`
	CreatedAt            string `json:"createdAt"`
	UpdatedAt            string `json:"updatedAt"`
}

// GmailEmailAttachmentInfo describes attachment metadata rendered in the proposal preview pane.
type GmailEmailAttachmentInfo struct {
	ID            string `json:"id"`
	EmailID       string `json:"emailId"`
	Filename      string `json:"filename"`
	MimeType      string `json:"mimeType"`
	SizeBytes     int64  `json:"sizeBytes"`
	ExtractedText string `json:"extractedText,omitempty"`
	PrepStatus    string `json:"prepStatus"`
	PrepError     string `json:"prepError,omitempty"`
	HasPayload    bool   `json:"hasPayload"`
	CreatedAt     string `json:"createdAt"`
}

// GmailProposalDetail bundles the full email context, attachments, extracted payload, diff, and master validation state.
type GmailProposalDetail struct {
	Summary            GmailProposalSummary       `json:"summary"`
	Snippet            string                     `json:"snippet"`
	BodyText           string                     `json:"bodyText"`
	ProcessingStatus   string                     `json:"processingStatus"`
	ErrorMessage       string                     `json:"errorMessage,omitempty"`
	Extracted          GmailExtractedPayload      `json:"extracted"`
	Diff               GmailProposalDiff          `json:"diff"`
	MissingMasters     GmailMissingMastersAlert   `json:"missingMasters"`
	Attachments        []GmailEmailAttachmentInfo `json:"attachments"`
	ApprovedShipmentID string                     `json:"approvedShipmentId,omitempty"`
	ApprovedInvoiceID  string                     `json:"approvedInvoiceId,omitempty"`
	ReviewedBy         string                     `json:"reviewedBy,omitempty"`
	ReviewedAt         string                     `json:"reviewedAt,omitempty"`
	RejectionReason    string                     `json:"rejectionReason,omitempty"`
}

// ApproveGmailInvoiceLineInput carries user-verified invoice line quantities and prices (HSN always comes from item_master).
type ApproveGmailInvoiceLineInput struct {
	ItemID          string  `json:"itemId"`
	PartNumber      string  `json:"partNumber"`
	Description     string  `json:"description"`
	Unit            string  `json:"unit"`
	Quantity        float64 `json:"quantity"`
	UnitPrice       float64 `json:"unitPrice"`
	ContainerNumber string  `json:"containerNumber,omitempty"`
}

// ApproveGmailProposalInput submits the verified shipment, container, diff, and invoice payload for transactional commit.
type ApproveGmailProposalInput struct {
	ProposalID         string                         `json:"proposalId"`
	SupplierID         string                         `json:"supplierId"`
	SelectedDiffFields []string                       `json:"selectedDiffFields"`
	CreateDraftInvoice bool                           `json:"createDraftInvoice"`
	GoodsCategory      string                         `json:"goodsCategory"`
	Incoterm           string                         `json:"incoterm"`
	ShipmentMode       string                         `json:"shipmentMode"`
	ShipmentType       string                         `json:"shipmentType"`
	Status             string                         `json:"status"`
	InvoiceNumber      string                         `json:"invoiceNumber"`
	InvoiceDate        string                         `json:"invoiceDate"`
	Currency           string                         `json:"currency"`
	InvoiceValue       float64                        `json:"invoiceValue"`
	BLAWBNumber        string                         `json:"blAwbNumber"`
	BLAWBDate          string                         `json:"blAwbDate"`
	VesselName         string                         `json:"vesselName"`
	ForwarderName      string                         `json:"forwarderName"`
	CHAName            string                         `json:"chaName"`
	DONumber           string                         `json:"doNumber,omitempty"`
	DOReleaseDate      string                         `json:"doReleaseDate,omitempty"`
	DOStatus           string                         `json:"doStatus,omitempty"`
	ETD                string                         `json:"etd"`
	ETA                string                         `json:"eta"`
	RevisedETA         string                         `json:"revisedEta"`
	ActualETD          string                         `json:"actualEtd"`
	ActualETA          string                         `json:"actualEta"`
	GrossWeightKg      float64                        `json:"grossWeightKg"`
	Containers         []GmailExtractedContainer      `json:"containers"`
	InvoiceLines       []ApproveGmailInvoiceLineInput `json:"invoiceLines"`
}

// GmailSyncCounts reports live proposal queue and preparation counts for navigation badges.
type GmailSyncCounts struct {
	PendingReview     int `json:"pendingReview"`
	NeedsMasterData   int `json:"needsMasterData"`
	NeedsActionTotal  int `json:"needsActionTotal"`
	PendingPrepEmails int `json:"pendingPrepEmails"`
	ApprovedCount     int `json:"approvedCount"`
	RejectedCount     int `json:"rejectedCount"`
	IgnoredCount      int `json:"ignoredCount"`
}
