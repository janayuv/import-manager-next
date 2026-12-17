package models

// TallySettings mirrors the singleton tally_settings row (id = 1) in each company's SQLCipher DB.
type TallySettings struct {
	ID                     int    `json:"id"`
	ServerURL              string `json:"serverUrl"`
	TallyCompanyName       string `json:"tallyCompanyName"`
	TallyCompanyGUID       string `json:"tallyCompanyGuid"`
	TallyLockDate          string `json:"tallyLockDate"`
	InvoiceVoucherType     string `json:"invoiceVoucherType"`
	BOEVoucherType         string `json:"boeVoucherType"`
	DefaultPurchaseLedger  string `json:"defaultPurchaseLedger"`
	IGSTLedger             string `json:"igstLedger"`
	CustomsDutyLedger      string `json:"customsDutyLedger"`
	CustomsAdvanceLedger   string `json:"customsAdvanceLedger"`
	BOERefPrefix           string `json:"boeRefPrefix"`
	InvoiceSupplierRefType string `json:"invoiceSupplierRefType"`
	BOEAdvanceRefType      string `json:"boeAdvanceRefType"`
	ReadTimeoutSec         int    `json:"readTimeoutSec"`
	WriteTimeoutSec        int    `json:"writeTimeoutSec"`
	LivePushEnabled        bool   `json:"livePushEnabled"`
	RequireDeliveryForPush bool   `json:"requireDeliveryForPush"`
	LastSyncedAt           string `json:"lastSyncedAt"`
	UpdatedAt              string `json:"updatedAt"`
	UpdatedBy              string `json:"updatedBy"`
}

// TallySettingsInput carries editable configuration submitted from the Tally Name Mapping page.
type TallySettingsInput struct {
	ServerURL              string `json:"serverUrl"`
	TallyCompanyName       string `json:"tallyCompanyName"`
	TallyCompanyGUID       string `json:"tallyCompanyGuid"`
	TallyLockDate          string `json:"tallyLockDate"`
	InvoiceVoucherType     string `json:"invoiceVoucherType"`
	BOEVoucherType         string `json:"boeVoucherType"`
	DefaultPurchaseLedger  string `json:"defaultPurchaseLedger"`
	IGSTLedger             string `json:"igstLedger"`
	CustomsDutyLedger      string `json:"customsDutyLedger"`
	CustomsAdvanceLedger   string `json:"customsAdvanceLedger"`
	BOERefPrefix           string `json:"boeRefPrefix"`
	InvoiceSupplierRefType string `json:"invoiceSupplierRefType"`
	BOEAdvanceRefType      string `json:"boeAdvanceRefType"`
	ReadTimeoutSec         int    `json:"readTimeoutSec"`
	WriteTimeoutSec        int    `json:"writeTimeoutSec"`
	LivePushEnabled        bool   `json:"livePushEnabled"`
	RequireDeliveryForPush bool   `json:"requireDeliveryForPush"`
}

// TallyLedger mirrors a cached ledger master synced read-only from Tally Prime.
type TallyLedger struct {
	Name         string `json:"name"`
	ParentGroup  string `json:"parentGroup"`
	IsBillwiseOn bool   `json:"isBillwiseOn"`
	SyncedAt     string `json:"syncedAt"`
}

// TallyVoucherType mirrors a cached voucher type master synced read-only from Tally Prime.
type TallyVoucherType struct {
	Name            string `json:"name"`
	ParentType      string `json:"parentType"`
	NumberingMethod string `json:"numberingMethod"`
	SyncedAt        string `json:"syncedAt"`
}

// TallyCachedMasters bundles cached Tally ledgers and voucher types for dropdowns and validation.
type TallyCachedMasters struct {
	Ledgers      []TallyLedger      `json:"ledgers"`
	VoucherTypes []TallyVoucherType `json:"voucherTypes"`
	LastSyncedAt string             `json:"lastSyncedAt"`
}

// TallySupplierMapping maps an Import Manager supplier to a Tally Prime ledger name.
type TallySupplierMapping struct {
	ID                string `json:"id"`
	SupplierID        string `json:"supplierId"`
	SupplierName      string `json:"supplierName,omitempty"`
	SupplierShortName string `json:"supplierShortName,omitempty"`
	TallyLedgerName   string `json:"tallyLedgerName"`
	IsBillwiseOn      *bool  `json:"isBillwiseOn,omitempty"`
	UpdatedAt         string `json:"updatedAt"`
	UpdatedBy         string `json:"updatedBy"`
}

// TallyCategoryMapping maps a shipment goods category to a Tally purchase ledger name.
type TallyCategoryMapping struct {
	ID                  string `json:"id"`
	GoodsCategory       string `json:"goodsCategory"`
	TallyPurchaseLedger string `json:"tallyPurchaseLedger"`
	UpdatedAt           string `json:"updatedAt"`
	UpdatedBy           string `json:"updatedBy"`
}

// TallySupplierMappingInput carries a supplier-to-ledger mapping entry to save.
type TallySupplierMappingInput struct {
	SupplierID      string `json:"supplierId"`
	TallyLedgerName string `json:"tallyLedgerName"`
}

// TallyCategoryMappingInput carries a goods-category-to-purchase-ledger mapping entry to save.
type TallyCategoryMappingInput struct {
	GoodsCategory       string `json:"goodsCategory"`
	TallyPurchaseLedger string `json:"tallyPurchaseLedger"`
}

// TallyMappingsInput carries bulk supplier and category mappings submitted from the UI.
type TallyMappingsInput struct {
	SupplierMappings []TallySupplierMappingInput `json:"supplierMappings"`
	CategoryMappings []TallyCategoryMappingInput `json:"categoryMappings"`
}

// TallyMappingsBundle returns current supplier and goods-category mappings together.
type TallyMappingsBundle struct {
	SupplierMappings []TallySupplierMapping `json:"supplierMappings"`
	CategoryMappings []TallyCategoryMapping `json:"categoryMappings"`
}

// TallyLoadedCompany represents a company currently loaded in a running Tally Prime instance.
type TallyLoadedCompany struct {
	Name          string `json:"name"`
	GUID          string `json:"guid"`
	BooksFrom     string `json:"booksFrom"`
	StartingFrom  string `json:"startingFrom"`
	EndingAt      string `json:"endingAt"`
	CompanyNumber string `json:"companyNumber"`
}

// TallyConnectionResult reports the outcome of testing connectivity to Tally Prime XML-over-HTTP.
type TallyConnectionResult struct {
	Connected       bool                 `json:"connected"`
	ServerURL       string               `json:"serverUrl"`
	LoadedCompanies []TallyLoadedCompany `json:"loadedCompanies"`
	Message         string               `json:"message"`
}

// TallySyncResult summarizes a read-only master sync from Tally Prime into SQLCipher cache tables.
type TallySyncResult struct {
	LedgerCount      int                  `json:"ledgerCount"`
	VoucherTypeCount int                  `json:"voucherTypeCount"`
	LoadedCompanies  []TallyLoadedCompany `json:"loadedCompanies"`
	SyncedAt         string               `json:"syncedAt"`
	Message          string               `json:"message"`
}

// TallyVoucherSourceInputs captures only immutable source values hashed for post-push drift detection.
type TallyVoucherSourceInputs struct {
	InvoiceAmountINR      int64  `json:"invoiceAmountInr"`
	IGSTINR               int64  `json:"igstInr"`
	CustomsDutyPaidINR    int64  `json:"customsDutyPaidInr"`
	GrandTotalINR         int64  `json:"grandTotalInr"`
	InvoiceNumber         string `json:"invoiceNumber"`
	NormalizedInvoiceDate string `json:"normalizedInvoiceDate"`
	BENumber              string `json:"beNumber"`
	NormalizedBEDate      string `json:"normalizedBeDate"`
	BOECalcID             string `json:"boeCalcId"`
}

// TallyVoucherLine represents a single Dr/Cr ledger row in an Excel-style Tally voucher preview.
type TallyVoucherLine struct {
	Ledger        string `json:"ledger"`
	RefNo         string `json:"refNo"`
	RefType       string `json:"refType"`
	DrCr          string `json:"drCr"` // "Dr" or "Cr"
	AmountINR     int64  `json:"amountInr"`
	AmountLabel   string `json:"amountLabel"`
	OmittedInXML  bool   `json:"omittedInXml"`
	IsBillwiseOn  bool   `json:"isBillwiseOn"`
	IsPartyLedger bool   `json:"isPartyLedger"`
}

// TallyVoucherPreview represents a complete whole-INR voucher preview ready for inspection, XML export, or push.
type TallyVoucherPreview struct {
	EntryKind                   string                   `json:"entryKind"` // "INVOICE" or "BOE"
	ShipmentID                  string                   `json:"shipmentId"`
	BOEID                       string                   `json:"boeId"`
	BOECalcID                   string                   `json:"boeCalcId"`
	VoucherType                 string                   `json:"voucherType"`
	NumberingMethod             string                   `json:"numberingMethod,omitempty"`
	VoucherNumber               string                   `json:"voucherNumber,omitempty"`
	VoucherDate                 string                   `json:"voucherDate"` // YYYY-MM-DD or "" if MissingDeliveryDate
	MissingDeliveryDate         bool                     `json:"missingDeliveryDate"`
	PrimaryRefNo                string                   `json:"primaryRefNo"`
	BOERefNo                    string                   `json:"boeRefNo"`
	RefType                     string                   `json:"refType"`
	PartyLedgerName             string                   `json:"partyLedgerName"`
	InvoiceNumber               string                   `json:"invoiceNumber"`
	InvoiceDateNormalized       string                   `json:"invoiceDateNormalized"`
	BENumber                    string                   `json:"beNumber"`
	BEDateNormalized            string                   `json:"beDateNormalized"`
	PortCode                    string                   `json:"portCode"`
	TotalAmountINR              int64                    `json:"totalAmountInr"`
	TotalDrINR                  int64                    `json:"totalDrInr"`
	TotalCrINR                  int64                    `json:"totalCrInr"`
	Narration                   string                   `json:"narration"`
	RemoteID                    string                   `json:"remoteId"`
	SourceHash                  string                   `json:"sourceHash"`
	SourceInputs                TallyVoucherSourceInputs `json:"sourceInputs"`
	Lines                       []TallyVoucherLine       `json:"lines"`
	InvoiceValueMismatchWarning string                   `json:"invoiceValueMismatchWarning,omitempty"`
	Warnings                    []string                 `json:"warnings,omitempty"`
}

// TallyShipmentPreviews bundles both Invoice Entry and BOE Entry previews alongside eligibility and active logs.
type TallyShipmentPreviews struct {
	ShipmentID       string               `json:"shipmentId"`
	Eligible         bool                 `json:"eligible"`
	IneligibleReason string               `json:"ineligibleReason"`
	Invoice          *TallyVoucherPreview `json:"invoice,omitempty"`
	BOE              *TallyVoucherPreview `json:"boe,omitempty"`
	InvoiceError     string               `json:"invoiceError,omitempty"`
	BOEError         string               `json:"boeError,omitempty"`
	Logs             []TallyVoucherLog    `json:"logs,omitempty"`
}

// TallyPreviewRequest carries optional operator overrides when refreshing a single voucher preview.
type TallyPreviewRequest struct {
	ShipmentID    string `json:"shipmentId"`
	EntryKind     string `json:"entryKind,omitempty"`
	VoucherDate   string `json:"voucherDate,omitempty"`
	VoucherNumber string `json:"voucherNumber,omitempty"`
	PrimaryRefNo  string `json:"primaryRefNo,omitempty"`
	BOERefNo      string `json:"boeRefNo,omitempty"`
	Narration     string `json:"narration,omitempty"`
}

// TallyPushRequest carries operator-confirmed voucher fields for safety checks, XML export, or live Tally push.
type TallyPushRequest struct {
	ShipmentID         string `json:"shipmentId"`
	EntryKind          string `json:"entryKind"` // "INVOICE" or "BOE"
	VoucherDate        string `json:"voucherDate"`
	VoucherNumber      string `json:"voucherNumber,omitempty"`
	PrimaryRefNo       string `json:"primaryRefNo"`
	BOERefNo           string `json:"boeRefNo"`
	Narration          string `json:"narration"`
	ExpectedSourceHash string `json:"expectedSourceHash,omitempty"`
}

// TallySafetyCheck records the result of one pre-flight safety check.
type TallySafetyCheck struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"` // "PASS", "WARN", "BLOCK", "SKIPPED"
	Passed  bool   `json:"passed"`
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

// TallySafetyReport aggregates all pre-flight safety checks for a voucher push or XML export.
type TallySafetyReport struct {
	ShipmentID          string             `json:"shipmentId"`
	EntryKind           string             `json:"entryKind"`
	CanPush             bool               `json:"canPush"`
	CanExportXML        bool               `json:"canExportXml"`
	LivePushEnabled     bool               `json:"livePushEnabled"`
	BooksPeriodVerified bool               `json:"booksPeriodVerified"`
	Checks              []TallySafetyCheck `json:"checks"`
	BlockingReasons     []string           `json:"blockingReasons"`
	Warnings            []string           `json:"warnings"`
}

// TallyDriftDiff describes a single immutable source field that changed after a voucher was pushed/exported.
type TallyDriftDiff struct {
	EntryKind    string `json:"entryKind"`
	Field        string `json:"field"`
	PushedValue  string `json:"pushedValue"`
	CurrentValue string `json:"currentValue"`
}

// TallyPushQueueRow summarizes a shipment's Tally eligibility, push statuses, and drift state in the queue table.
type TallyPushQueueRow struct {
	ShipmentID              string           `json:"shipmentId"`
	BOEID                   string           `json:"boeId"`
	BOECalcID               string           `json:"boeCalcId"`
	SupplierID              string           `json:"supplierId"`
	SupplierName            string           `json:"supplierName"`
	SupplierShortName       string           `json:"supplierShortName"`
	InvoiceNumber           string           `json:"invoiceNumber"`
	InvoiceDate             string           `json:"invoiceDate"`
	InvoiceCurrency         string           `json:"invoiceCurrency"`
	InvoiceValue            float64          `json:"invoiceValue"`
	GoodsCategory           string           `json:"goodsCategory"`
	BENumber                string           `json:"beNumber"`
	BEDate                  string           `json:"beDate"`
	DeliveryDate            string           `json:"deliveryDate"`
	DeliveryDone            bool             `json:"deliveryDone"`
	ShipmentStatus          string           `json:"shipmentStatus"`
	InvoiceAmountINR        int64            `json:"invoiceAmountInr"`
	CustomsDutyTotalINR     int64            `json:"customsDutyTotalInr"`
	Eligible                bool             `json:"eligible"`
	EligibilityBadge        string           `json:"eligibilityBadge"`
	IneligibleReason        string           `json:"ineligibleReason"`
	InvoiceStatus           string           `json:"invoiceStatus"`
	InvoiceVoucherNumber    string           `json:"invoiceVoucherNumber"`
	InvoiceLogID            string           `json:"invoiceLogId"`
	BOEStatus               string           `json:"boeStatus"`
	BOEVoucherNumber        string           `json:"boeVoucherNumber"`
	BOELogID                string           `json:"boeLogId"`
	ChangedAfterPush        bool             `json:"changedAfterPush"`
	InvoiceChangedAfterPush bool             `json:"invoiceChangedAfterPush"`
	BOEChangedAfterPush     bool             `json:"boeChangedAfterPush"`
	DriftDiffs              []TallyDriftDiff `json:"driftDiffs,omitempty"`
}

// TallyVoucherLog mirrors a row in tally_voucher_logs.
type TallyVoucherLog struct {
	ID                 string `json:"id"`
	ShipmentID         string `json:"shipmentId"`
	BOEID              string `json:"boeId"`
	BOECalcID          string `json:"boeCalcId"`
	EntryKind          string `json:"entryKind"`
	VoucherType        string `json:"voucherType"`
	VoucherDate        string `json:"voucherDate"`
	TotalAmountINR     int64  `json:"totalAmountInr"`
	PrimaryRefNo       string `json:"primaryRefNo"`
	BOERefNo           string `json:"boeRefNo"`
	RefType            string `json:"refType"`
	Narration          string `json:"narration"`
	RemoteID           string `json:"remoteId"`
	Status             string `json:"status"`
	TallyMasterID      string `json:"tallyMasterId"`
	TallyVoucherNumber string `json:"tallyVoucherNumber"`
	TallyCompanyGUID   string `json:"tallyCompanyGuid"`
	AlteredCount       int    `json:"alteredCount"`
	SourceHash         string `json:"sourceHash"`
	SourceSnapshotJSON string `json:"sourceSnapshotJson"`
	RequestXML         string `json:"requestXml"`
	ResponseXML        string `json:"responseXml"`
	ErrorMessage       string `json:"errorMessage"`
	PushedBy           string `json:"pushedBy"`
	PushedAt           string `json:"pushedAt"`
	ResetReason        string `json:"resetReason"`
	ResetBy            string `json:"resetBy"`
	ResetAt            string `json:"resetAt"`
}

// TallyVerifyResult reports the outcome of verifying an UNKNOWN or INCIDENT push against live Tally by REMOTEID.
type TallyVerifyResult struct {
	LogID              string `json:"logId"`
	RemoteID           string `json:"remoteId"`
	PreviousStatus     string `json:"previousStatus"`
	CurrentStatus      string `json:"currentStatus"`
	FoundInTally       bool   `json:"foundInTally"`
	TallyMasterID      string `json:"tallyMasterId"`
	TallyVoucherNumber string `json:"tallyVoucherNumber"`
	Message            string `json:"message"`
}

// TallyPushResult reports the outcome of pushing (or adopting) a single voucher to Tally Prime.
type TallyPushResult struct {
	LogID              string            `json:"logId"`
	EntryKind          string            `json:"entryKind"`
	Status             string            `json:"status"`
	Adopted            bool              `json:"adopted"`
	RemoteID           string            `json:"remoteId"`
	TallyMasterID      string            `json:"tallyMasterId"`
	TallyVoucherNumber string            `json:"tallyVoucherNumber"`
	AlteredCount       int               `json:"alteredCount"`
	Message            string            `json:"message"`
	SafetyReport       TallySafetyReport `json:"safetyReport"`
}

// TallyPushBothResult reports independent outcomes for sequential Invoice + BOE push execution.
type TallyPushBothResult struct {
	Invoice      *TallyPushResult `json:"invoice,omitempty"`
	BOE          *TallyPushResult `json:"boe,omitempty"`
	AllSucceeded bool             `json:"allSucceeded"`
	Summary      string           `json:"summary"`
}

// TallyXMLResult holds an offline-exported Tally XML voucher payload and safety metadata.
type TallyXMLResult struct {
	LogID               string            `json:"logId"`
	EntryKind           string            `json:"entryKind"`
	FileName            string            `json:"fileName"`
	RemoteID            string            `json:"remoteId"`
	TallyCompanyName    string            `json:"tallyCompanyName"`
	BooksPeriodVerified bool              `json:"booksPeriodVerified"`
	Notice              string            `json:"notice"`
	XMLContent          string            `json:"xmlContent"`
	SafetyReport        TallySafetyReport `json:"safetyReport"`
}

// TallyManualDoneRequest marks one or both vouchers of a shipment as manually entered in Tally.
type TallyManualDoneRequest struct {
	ShipmentID         string `json:"shipmentId"`
	EntryKind          string `json:"entryKind"` // "INVOICE", "BOE", or "BOTH"
	TallyVoucherNumber string `json:"tallyVoucherNumber,omitempty"`
	VoucherDate        string `json:"voucherDate,omitempty"`
	Note               string `json:"note,omitempty"`
}

// TallyManualDoneResult reports the outcome of marking vouchers as manually done in Tally.
type TallyManualDoneResult struct {
	ShipmentID string           `json:"shipmentId"`
	Invoice    *TallyVoucherLog `json:"invoice,omitempty"`
	BOE        *TallyVoucherLog `json:"boe,omitempty"`
	Skipped    []string         `json:"skipped,omitempty"`
	Message    string           `json:"message"`
}
