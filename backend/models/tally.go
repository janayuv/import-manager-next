package models

// TallySettings mirrors the singleton tally_settings row (id = 1) in each company's SQLCipher DB.
type TallySettings struct {
	ID                        int    `json:"id"`
	ServerURL                 string `json:"serverUrl"`
	TallyCompanyName          string `json:"tallyCompanyName"`
	TallyCompanyGUID          string `json:"tallyCompanyGuid"`
	TallyLockDate             string `json:"tallyLockDate"`
	InvoiceVoucherType        string `json:"invoiceVoucherType"`
	BOEVoucherType            string `json:"boeVoucherType"`
	DefaultPurchaseLedger     string `json:"defaultPurchaseLedger"`
	IGSTLedger                string `json:"igstLedger"`
	CustomsDutyLedger         string `json:"customsDutyLedger"`
	CustomsAdvanceLedger      string `json:"customsAdvanceLedger"`
	BOERefPrefix              string `json:"boeRefPrefix"`
	InvoiceSupplierRefType    string `json:"invoiceSupplierRefType"`
	BOEAdvanceRefType         string `json:"boeAdvanceRefType"`
	ReadTimeoutSec            int    `json:"readTimeoutSec"`
	WriteTimeoutSec           int    `json:"writeTimeoutSec"`
	LivePushEnabled           bool   `json:"livePushEnabled"`
	RequireDeliveryForPush    bool   `json:"requireDeliveryForPush"`
	AIFirewallStrictBlock     bool   `json:"aiFirewallStrictBlock"`
	LiveDuplicateCheckEnabled bool   `json:"liveDuplicateCheckEnabled"`
	AIFirewallEnabled         bool   `json:"aiFirewallEnabled"`
	ExpenseVoucherType        string `json:"expenseVoucherType"`
	ExpenseCGSTLedger         string `json:"expenseCgstLedger"`
	ExpenseSGSTLedger         string `json:"expenseSgstLedger"`
	ExpenseIGSTLedger         string `json:"expenseIgstLedger"`
	ExpenseTDSLedger          string `json:"expenseTdsLedger"`
	ExpenseRoundOffLedger     string `json:"expenseRoundOffLedger"`
	ExpenseDefaultVoucherDate string `json:"expenseDefaultVoucherDate"`
	ExpenseLineRefSource      string `json:"expenseLineRefSource"`
	ExpenseNarrationTemplate  string `json:"expenseNarrationTemplate"`
	ExpenseGoLiveDate         string `json:"expenseGoLiveDate"`
	PaymentVoucherType        string `json:"paymentVoucherType"`
	ForexGainLedger           string `json:"forexGainLedger"`
	ForexLossLedger           string `json:"forexLossLedger"`
	BankChargesLedger         string `json:"bankChargesLedger"`
	LastSyncedAt              string `json:"lastSyncedAt"`
	UpdatedAt                 string `json:"updatedAt"`
	UpdatedBy                 string `json:"updatedBy"`
}

// TallySettingsInput carries editable configuration submitted from the Tally Name Mapping page.
type TallySettingsInput struct {
	ServerURL                 string `json:"serverUrl"`
	TallyCompanyName          string `json:"tallyCompanyName"`
	TallyCompanyGUID          string `json:"tallyCompanyGuid"`
	TallyLockDate             string `json:"tallyLockDate"`
	InvoiceVoucherType        string `json:"invoiceVoucherType"`
	BOEVoucherType            string `json:"boeVoucherType"`
	DefaultPurchaseLedger     string `json:"defaultPurchaseLedger"`
	IGSTLedger                string `json:"igstLedger"`
	CustomsDutyLedger         string `json:"customsDutyLedger"`
	CustomsAdvanceLedger      string `json:"customsAdvanceLedger"`
	BOERefPrefix              string `json:"boeRefPrefix"`
	InvoiceSupplierRefType    string `json:"invoiceSupplierRefType"`
	BOEAdvanceRefType         string `json:"boeAdvanceRefType"`
	ReadTimeoutSec            int    `json:"readTimeoutSec"`
	WriteTimeoutSec           int    `json:"writeTimeoutSec"`
	LivePushEnabled           bool   `json:"livePushEnabled"`
	RequireDeliveryForPush    bool   `json:"requireDeliveryForPush"`
	AIFirewallStrictBlock     bool   `json:"aiFirewallStrictBlock"`
	LiveDuplicateCheckEnabled bool   `json:"liveDuplicateCheckEnabled"`
	AIFirewallEnabled         bool   `json:"aiFirewallEnabled"`
	ExpenseVoucherType        string `json:"expenseVoucherType"`
	ExpenseCGSTLedger         string `json:"expenseCgstLedger"`
	ExpenseSGSTLedger         string `json:"expenseSgstLedger"`
	ExpenseIGSTLedger         string `json:"expenseIgstLedger"`
	ExpenseTDSLedger          string `json:"expenseTdsLedger"`
	ExpenseRoundOffLedger     string `json:"expenseRoundOffLedger"`
	ExpenseDefaultVoucherDate string `json:"expenseDefaultVoucherDate"`
	ExpenseLineRefSource      string `json:"expenseLineRefSource"`
	ExpenseNarrationTemplate  string `json:"expenseNarrationTemplate"`
	ExpenseGoLiveDate         string `json:"expenseGoLiveDate"`
	PaymentVoucherType        string `json:"paymentVoucherType"`
	ForexGainLedger           string `json:"forexGainLedger"`
	ForexLossLedger           string `json:"forexLossLedger"`
	BankChargesLedger         string `json:"bankChargesLedger"`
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

// TallyVoucherBillAllocation represents one bill-by-bill allocation row inside an Excel-style voucher line.
type TallyVoucherBillAllocation struct {
	RefNo     string `json:"refNo"`
	RefType   string `json:"refType"`
	Purpose   string `json:"purpose,omitempty"` // "", "NEW", "SETTLE", "ADD"
	DrCr      string `json:"drCr"`              // "Dr" or "Cr"
	AmountINR int64  `json:"amountInr"`
}

// TallyVoucherLine represents a single Dr/Cr ledger row in an Excel-style Tally voucher preview.
type TallyVoucherLine struct {
	Ledger          string                       `json:"ledger"`
	RefNo           string                       `json:"refNo"`
	RefType         string                       `json:"refType"`
	Purpose         string                       `json:"purpose,omitempty"`
	DrCr            string                       `json:"drCr"` // "Dr" or "Cr"
	AmountINR       int64                        `json:"amountInr"`
	AmountLabel     string                       `json:"amountLabel"`
	OmittedInXML    bool                         `json:"omittedInXml"`
	IsBillwiseOn    bool                         `json:"isBillwiseOn"`
	IsPartyLedger   bool                         `json:"isPartyLedger"`
	BillAllocations []TallyVoucherBillAllocation `json:"billAllocations,omitempty"`
}

// TallyVoucherPreview represents a complete whole-INR voucher preview ready for inspection, XML export, or push.
type TallyVoucherPreview struct {
	EntryKind                   string                    `json:"entryKind"` // "INVOICE", "BOE", "EXPENSE_BILL", or "EXPENSE_CHA_REIMB"
	ShipmentID                  string                    `json:"shipmentId"`
	ExpenseInvoiceID            string                    `json:"expenseInvoiceId,omitempty"`
	BOEID                       string                    `json:"boeId"`
	BOECalcID                   string                    `json:"boeCalcId"`
	VoucherType                 string                    `json:"voucherType"`
	NumberingMethod             string                    `json:"numberingMethod,omitempty"`
	VoucherNumber               string                    `json:"voucherNumber,omitempty"`
	VoucherDate                 string                    `json:"voucherDate"` // YYYY-MM-DD or "" if MissingDeliveryDate
	ReferenceDateNormalized     string                    `json:"referenceDateNormalized,omitempty"`
	MissingDeliveryDate         bool                      `json:"missingDeliveryDate"`
	PrimaryRefNo                string                    `json:"primaryRefNo"`
	BOERefNo                    string                    `json:"boeRefNo"`
	RefType                     string                    `json:"refType"`
	AutoRefReason               string                    `json:"autoRefReason,omitempty"`
	PartyLedgerName             string                    `json:"partyLedgerName"`
	InvoiceNumber               string                    `json:"invoiceNumber"`
	InvoiceDateNormalized       string                    `json:"invoiceDateNormalized"`
	BENumber                    string                    `json:"beNumber"`
	BEDateNormalized            string                    `json:"beDateNormalized"`
	PortCode                    string                    `json:"portCode"`
	TotalAmountINR              int64                     `json:"totalAmountInr"`
	TotalDrINR                  int64                     `json:"totalDrInr"`
	TotalCrINR                  int64                     `json:"totalCrInr"`
	Narration                   string                    `json:"narration"`
	RemoteID                    string                    `json:"remoteId"`
	SourceHash                  string                    `json:"sourceHash"`
	SourceInputs                TallyVoucherSourceInputs  `json:"sourceInputs"`
	ExpenseSourceInputs         *TallyExpenseSourceInputs `json:"expenseSourceInputs,omitempty"`
	Lines                       []TallyVoucherLine        `json:"lines"`
	InvoiceValueMismatchWarning string                    `json:"invoiceValueMismatchWarning,omitempty"`
	Warnings                    []string                  `json:"warnings,omitempty"`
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

// TallyServiceProviderMapping maps an Import Manager service provider to a Tally Prime ledger and overrides.
type TallyServiceProviderMapping struct {
	ID                  string `json:"id"`
	ServiceProviderID   string `json:"serviceProviderId"`
	ServiceProviderName string `json:"serviceProviderName,omitempty"`
	GSTIN               string `json:"gstin,omitempty"`
	TallyLedgerName     string `json:"tallyLedgerName"`
	LineRefSource       string `json:"lineRefSource"` // "INHERIT", "SHIPMENT_INVOICE", "VENDOR_INVOICE"
	TDSLedger           string `json:"tdsLedger"`
	NarrationTemplate   string `json:"narrationTemplate"`
	IsBillwiseOn        *bool  `json:"isBillwiseOn,omitempty"`
	UpdatedAt           string `json:"updatedAt"`
	UpdatedBy           string `json:"updatedBy"`
}

// TallyServiceProviderMappingInput carries a service-provider-to-ledger mapping entry to save.
type TallyServiceProviderMappingInput struct {
	ServiceProviderID string `json:"serviceProviderId"`
	TallyLedgerName   string `json:"tallyLedgerName"`
	LineRefSource     string `json:"lineRefSource,omitempty"`
	TDSLedger         string `json:"tdsLedger,omitempty"`
	NarrationTemplate string `json:"narrationTemplate,omitempty"`
}

// TallyExpenseTypeMapping maps an expense type and optional shipment mode to a Tally expense ledger.
type TallyExpenseTypeMapping struct {
	ID                 string `json:"id"`
	ExpenseTypeID      string `json:"expenseTypeId"`
	ExpenseTypeName    string `json:"expenseTypeName,omitempty"`
	ShipmentMode       string `json:"shipmentMode"` // "" = default/any mode, or mode e.g. "Air", "LCL"
	TallyExpenseLedger string `json:"tallyExpenseLedger"`
	NarrationLabel     string `json:"narrationLabel"`
	IsBillwiseOn       *bool  `json:"isBillwiseOn,omitempty"`
	UpdatedAt          string `json:"updatedAt"`
	UpdatedBy          string `json:"updatedBy"`
}

// TallyExpenseTypeMappingInput carries an expense-type-to-ledger mapping entry to save.
type TallyExpenseTypeMappingInput struct {
	ExpenseTypeID      string `json:"expenseTypeId"`
	ShipmentMode       string `json:"shipmentMode,omitempty"`
	TallyExpenseLedger string `json:"tallyExpenseLedger"`
	NarrationLabel     string `json:"narrationLabel,omitempty"`
}

// TallyExpenseMappingsInput carries bulk service-provider and expense-type mappings submitted from the UI.
type TallyExpenseMappingsInput struct {
	ServiceProviderMappings []TallyServiceProviderMappingInput `json:"serviceProviderMappings"`
	ExpenseTypeMappings     []TallyExpenseTypeMappingInput     `json:"expenseTypeMappings"`
}

// TallyExpenseMappingsBundle returns current service-provider and expense-type mappings together.
type TallyExpenseMappingsBundle struct {
	ServiceProviderMappings []TallyServiceProviderMapping `json:"serviceProviderMappings"`
	ExpenseTypeMappings     []TallyExpenseTypeMapping     `json:"expenseTypeMappings"`
}

// TallyExpenseSourceLine captures immutable per-line values hashed for post-push expense drift detection.
type TallyExpenseSourceLine struct {
	ExpenseTypeID string `json:"expenseTypeId"`
	AmountPaise   int64  `json:"amountPaise"`
	CGSTPaise     int64  `json:"cgstPaise"`
	SGSTPaise     int64  `json:"sgstPaise"`
	IGSTPaise     int64  `json:"igstPaise"`
	TDSPaise      int64  `json:"tdsPaise"`
}

// TallyExpenseSourceInputs captures only immutable expense invoice source values hashed for drift detection.
type TallyExpenseSourceInputs struct {
	ExpenseInvoiceID      string                   `json:"expenseInvoiceId"`
	ServiceProviderID     string                   `json:"serviceProviderId"`
	ShipmentID            string                   `json:"shipmentId"`
	Currency              string                   `json:"currency"`
	InvoiceNo             string                   `json:"invoiceNo"`
	NormalizedInvoiceDate string                   `json:"normalizedInvoiceDate"`
	IsPaidByClearingAgent bool                     `json:"isPaidByClearingAgent"`
	ClearingAgentID       string                   `json:"clearingAgentId"`
	CHAReimburseInvoiceNo string                   `json:"chaReimburseInvoiceNo"`
	NormalizedCHADate     string                   `json:"normalizedChaDate"`
	RoundOffPaise         int64                    `json:"roundOffPaise"`
	Lines                 []TallyExpenseSourceLine `json:"lines"`
}

// TallyExpensePreviews bundles EXPENSE_BILL and optional EXPENSE_CHA_REIMB previews alongside eligibility and logs.
type TallyExpensePreviews struct {
	ExpenseInvoiceID      string               `json:"expenseInvoiceId"`
	ShipmentID            string               `json:"shipmentId"`
	IsPaidByClearingAgent bool                 `json:"isPaidByClearingAgent"`
	Eligible              bool                 `json:"eligible"`
	IneligibleReason      string               `json:"ineligibleReason"`
	NeedsMapping          bool                 `json:"needsMapping,omitempty"`
	MappingIssues         []string             `json:"mappingIssues,omitempty"`
	Bill                  *TallyVoucherPreview `json:"bill,omitempty"`
	CHA                   *TallyVoucherPreview `json:"cha,omitempty"`
	BillError             string               `json:"billError,omitempty"`
	CHAError              string               `json:"chaError,omitempty"`
	PartyRefAutoReason    string               `json:"partyRefAutoReason,omitempty"`
	CHARefAutoReason      string               `json:"chaRefAutoReason,omitempty"`
	Logs                  []TallyExpenseLog    `json:"logs,omitempty"`
}

// TallyExpenseBillAllocOverride lets an operator override an allocation's RefType (New Ref / Agst Ref) in Preview.
type TallyExpenseBillAllocOverride struct {
	Ledger  string `json:"ledger"`
	RefNo   string `json:"refNo"`
	RefType string `json:"refType"` // "New Ref" or "Agst Ref"
}

// TallyExpensePushRequest carries operator-confirmed expense voucher fields for safety checks, XML export, or push.
type TallyExpensePushRequest struct {
	ExpenseInvoiceID        string                          `json:"expenseInvoiceId"`
	EntryKind               string                          `json:"entryKind"` // "EXPENSE_BILL" or "EXPENSE_CHA_REIMB"
	VoucherDate             string                          `json:"voucherDate"`
	VoucherNumber           string                          `json:"voucherNumber,omitempty"`
	PrimaryRefNo            string                          `json:"primaryRefNo"`
	Narration               string                          `json:"narration"`
	PartyRefTypeOverride    string                          `json:"partyRefTypeOverride,omitempty"`
	CHARefTypeOverride      string                          `json:"chaRefTypeOverride,omitempty"`
	BillAllocationOverrides []TallyExpenseBillAllocOverride `json:"billAllocationOverrides,omitempty"`
	BillVoucherDate         string                          `json:"billVoucherDate,omitempty"`
	ExpectedSourceHash      string                          `json:"expectedSourceHash,omitempty"`
}

// TallyExpensePushBothResult reports independent outcomes for sequential EXPENSE_BILL + EXPENSE_CHA_REIMB pushes.
type TallyExpensePushBothResult struct {
	Bill         *TallyPushResult `json:"bill,omitempty"`
	CHA          *TallyPushResult `json:"cha,omitempty"`
	AllSucceeded bool             `json:"allSucceeded"`
	Summary      string           `json:"summary"`
}

// TallyExpenseQueueRow summarizes an expense invoice's Tally eligibility, push statuses, CHA grouping, and drift state.
type TallyExpenseQueueRow struct {
	ExpenseInvoiceID        string           `json:"expenseInvoiceId"`
	ShipmentID              string           `json:"shipmentId"`
	ShipmentInvoiceNo       string           `json:"shipmentInvoiceNo"`
	ShipmentInvoiceDate     string           `json:"shipmentInvoiceDate"`
	ShipmentMode            string           `json:"shipmentMode"`
	BENumber                string           `json:"beNumber"`
	BEDate                  string           `json:"beDate"`
	SupplierID              string           `json:"supplierId"`
	SupplierName            string           `json:"supplierName"`
	SupplierShortName       string           `json:"supplierShortName"`
	ServiceProviderID       string           `json:"serviceProviderId"`
	ServiceProviderName     string           `json:"serviceProviderName"`
	InvoiceNo               string           `json:"invoiceNo"`
	InvoiceDate             string           `json:"invoiceDate"`
	Currency                string           `json:"currency"`
	IsPaidByClearingAgent   bool             `json:"isPaidByClearingAgent"`
	ClearingAgentID         string           `json:"clearingAgentId"`
	ClearingAgentName       string           `json:"clearingAgentName"`
	CHAReimburseInvoiceNo   string           `json:"chaReimburseInvoiceNo"`
	CHAReimburseInvoiceDate string           `json:"chaReimburseInvoiceDate"`
	CHAGroupKey             string           `json:"chaGroupKey,omitempty"`
	CHAGroupIndex           int              `json:"chaGroupIndex,omitempty"`
	CHAGroupCount           int              `json:"chaGroupCount,omitempty"`
	BaseAmountINR           int64            `json:"baseAmountInr"`
	GSTAmountINR            int64            `json:"gstAmountInr"`
	TDSAmountINR            int64            `json:"tdsAmountInr"`
	GrossAmountINR          int64            `json:"grossAmountInr"`
	NetPayableINR           int64            `json:"netPayableInr"`
	IsLegacy                bool             `json:"isLegacy"`
	Eligible                bool             `json:"eligible"`
	NeedsMapping            bool             `json:"needsMapping"`
	MappingIssues           []string         `json:"mappingIssues,omitempty"`
	EligibilityBadge        string           `json:"eligibilityBadge"`
	IneligibleReason        string           `json:"ineligibleReason"`
	BillStatus              string           `json:"billStatus"`
	BillVoucherNumber       string           `json:"billVoucherNumber"`
	BillLogID               string           `json:"billLogId"`
	CHAStatus               string           `json:"chaStatus"`
	CHAVoucherNumber        string           `json:"chaVoucherNumber"`
	CHALogID                string           `json:"chaLogId"`
	ChangedAfterPush        bool             `json:"changedAfterPush"`
	BillChangedAfterPush    bool             `json:"billChangedAfterPush"`
	CHAChangedAfterPush     bool             `json:"chaChangedAfterPush"`
	DriftDiffs              []TallyDriftDiff `json:"driftDiffs,omitempty"`
}

// TallyExpenseLog mirrors a row in tally_expense_logs.
type TallyExpenseLog struct {
	ID                 string `json:"id"`
	ExpenseInvoiceID   string `json:"expenseInvoiceId"`
	ShipmentID         string `json:"shipmentId"`
	ClearingAgentID    string `json:"clearingAgentId"`
	EntryKind          string `json:"entryKind"`
	VoucherType        string `json:"voucherType"`
	VoucherDate        string `json:"voucherDate"`
	TotalAmountINR     int64  `json:"totalAmountInr"`
	PrimaryRefNo       string `json:"primaryRefNo"`
	VendorRefNo        string `json:"vendorRefNo"`
	CHARefNo           string `json:"chaRefNo"`
	CHARefTypeUsed     string `json:"chaRefTypeUsed"`
	PartyLedgerName    string `json:"partyLedgerName"`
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

// TallyExpenseManualDoneRequest marks one or both expense vouchers as manually entered in Tally.
type TallyExpenseManualDoneRequest struct {
	ExpenseInvoiceID   string `json:"expenseInvoiceId"`
	EntryKind          string `json:"entryKind"` // "EXPENSE_BILL", "EXPENSE_CHA_REIMB", or "BOTH"
	TallyMasterID      string `json:"tallyMasterId,omitempty"`
	TallyVoucherNumber string `json:"tallyVoucherNumber,omitempty"`
	VoucherDate        string `json:"voucherDate,omitempty"`
	Note               string `json:"note,omitempty"`
}

// TallyExpenseManualDoneResult reports the outcome of marking expense vouchers as manually done in Tally.
type TallyExpenseManualDoneResult struct {
	ExpenseInvoiceID string           `json:"expenseInvoiceId"`
	Bill             *TallyExpenseLog `json:"bill,omitempty"`
	CHA              *TallyExpenseLog `json:"cha,omitempty"`
	Skipped          []string         `json:"skipped,omitempty"`
	Message          string           `json:"message"`
}

// TallyExpenseBulkManualDoneResult summarizes bulk manual-done marking (e.g., from Scan Tally & Match).
type TallyExpenseBulkManualDoneResult struct {
	MarkedCount  int                            `json:"markedCount"`
	SkippedCount int                            `json:"skippedCount"`
	Results      []TallyExpenseManualDoneResult `json:"results"`
	Errors       []string                       `json:"errors,omitempty"`
	Message      string                         `json:"message"`
}

// TallyExpenseScanMatch represents a live Tally voucher matched by ScanTallyExpenseMatches for manual-done adoption.
type TallyExpenseScanMatch struct {
	ExpenseInvoiceID    string `json:"expenseInvoiceId"`
	EntryKind           string `json:"entryKind"` // "EXPENSE_BILL" or "EXPENSE_CHA_REIMB"
	InvoiceNo           string `json:"invoiceNo"`
	InvoiceDate         string `json:"invoiceDate"`
	ServiceProviderName string `json:"serviceProviderName"`
	VendorRefNo         string `json:"vendorRefNo"`
	CHARefNo            string `json:"chaRefNo,omitempty"`
	PartyLedgerName     string `json:"partyLedgerName"`
	TallyMasterID       string `json:"tallyMasterId"`
	TallyVoucherNumber  string `json:"tallyVoucherNumber"`
	TallyVoucherType    string `json:"tallyVoucherType"`
	TallyVoucherDate    string `json:"tallyVoucherDate"`
	MatchedBy           string `json:"matchedBy"` // "REMOTEID", "ALLOCATION_MATCH", "REFERENCE_MATCH"
	ExpectedAmountINR   int64  `json:"expectedAmountInr"`
	TallyAmountINR      int64  `json:"tallyAmountInr"`
	Message             string `json:"message"`
}

// TallyAIMappingSuggestion mirrors a row in tally_ai_mapping_suggestions.
type TallyAIMappingSuggestion struct {
	ID                      string  `json:"id"`
	MappingKind             string  `json:"mappingKind"` // SUPPLIER | CATEGORY | SERVICE_PROVIDER | EXPENSE_TYPE
	SourceEntityID          string  `json:"sourceEntityId"`
	SourceEntityName        string  `json:"sourceEntityName"`
	ShipmentMode            string  `json:"shipmentMode"`
	SuggestedLedger         string  `json:"suggestedLedger"`
	SuggestedTDSLedger      string  `json:"suggestedTdsLedger"`
	SuggestedLineRefSource  string  `json:"suggestedLineRefSource"`
	SuggestedNarrationLabel string  `json:"suggestedNarrationLabel"`
	Confidence              float64 `json:"confidence"`
	Rationale               string  `json:"rationale"`
	SourceEngine            string  `json:"sourceEngine"` // DETERMINISTIC | AI
	Status                  string  `json:"status"`       // PENDING | ACCEPTED | REJECTED
	ModelUsed               string  `json:"modelUsed"`
	ReviewedBy              string  `json:"reviewedBy"`
	ReviewedAt              string  `json:"reviewedAt"`
	CreatedAt               string  `json:"createdAt"`
}

// TallyAIAuditFinding mirrors a row in tally_ai_audit_findings.
type TallyAIAuditFinding struct {
	ID                string `json:"id"`
	AuditRunID        string `json:"auditRunId"`
	RuleCode          string `json:"ruleCode"`
	Severity          string `json:"severity"`     // INFO | WARN | HIGH_RISK
	SourceEngine      string `json:"sourceEngine"` // DETERMINISTIC | AI
	Title             string `json:"title"`
	Detail            string `json:"detail"`
	RecommendedFix    string `json:"recommendedFix"`
	AcknowledgedBy    string `json:"acknowledgedBy"`
	AcknowledgedAt    string `json:"acknowledgedAt"`
	AcknowledgeReason string `json:"acknowledgeReason"`
}

// TallyAIAuditReport mirrors a tally_ai_audit_runs record together with its child findings.
type TallyAIAuditReport struct {
	ID             string                `json:"id"`
	TargetKind     string                `json:"targetKind"` // SHIPMENT_VOUCHER | EXPENSE_VOUCHER
	TargetID       string                `json:"targetId"`
	EntryKind      string                `json:"entryKind"`
	CacheKey       string                `json:"cacheKey"`
	SourceHash     string                `json:"sourceHash"`
	RuleSetVersion string                `json:"ruleSetVersion"`
	RiskLevel      string                `json:"riskLevel"` // CLEAN | INFO | WARN | HIGH_RISK
	Summary        string                `json:"summary"`
	ModelUsed      string                `json:"modelUsed"`
	Cached         bool                  `json:"cached"`
	CreatedBy      string                `json:"createdBy"`
	CreatedAt      string                `json:"createdAt"`
	Findings       []TallyAIAuditFinding `json:"findings"`
}

// TallyAIDiagnosisResult summarizes root-cause analysis and remediation guidance for a failed/incident Tally log.
type TallyAIDiagnosisResult struct {
	LogKind           string   `json:"logKind"` // SHIPMENT | EXPENSE
	LogID             string   `json:"logId"`
	Status            string   `json:"status"`
	RootCause         string   `json:"rootCause"`
	Explanation       string   `json:"explanation"`
	RecommendedAction string   `json:"recommendedAction"` // SYNC_MASTERS | OPEN_MAPPING | CHECK_LOCK_DATE | VERIFY_IN_TALLY | RESET_PUSH_LOCK | CHECK_TALLY_CONNECTION | REVIEW_XML
	ActionSteps       []string `json:"actionSteps"`
	SourceEngine      string   `json:"sourceEngine"` // DETERMINISTIC | AI
	ModelUsed         string   `json:"modelUsed"`
}

// TallyPaymentLog mirrors a row in tally_payment_logs.
type TallyPaymentLog struct {
	ID                 string `json:"id"`
	PaymentID          string `json:"paymentId"`
	VoucherType        string `json:"voucherType"`
	VoucherDate        string `json:"voucherDate"`
	TotalAmountINR     int64  `json:"totalAmountInr"`
	PrimaryRefNo       string `json:"primaryRefNo"`
	PartyLedgerName    string `json:"partyLedgerName"`
	BankLedgerName     string `json:"bankLedgerName"`
	Narration          string `json:"narration"`
	RemoteID           string `json:"remoteId"`
	Status             string `json:"status"`
	TallyMasterID      string `json:"tallyMasterId"`
	TallyVoucherNumber string `json:"tallyVoucherNumber"`
	TallyCompanyGUID   string `json:"tallyCompanyGuid"`
	AlteredCount       int    `json:"alteredCount"`
	SourceHash         string `json:"sourceHash"`
	RequestXML         string `json:"requestXml"`
	ResponseXML        string `json:"responseXml"`
	ErrorMessage       string `json:"errorMessage"`
	PushedBy           string `json:"pushedBy"`
	PushedAt           string `json:"pushedAt"`
	ResetReason        string `json:"resetReason"`
	ResetBy            string `json:"resetBy"`
	ResetAt            string `json:"resetAt"`
}

// TallyPaymentPreviewBundle bundles a payment voucher preview, eligibility, missing mappings, and push logs.
type TallyPaymentPreviewBundle struct {
	PaymentID        string              `json:"paymentId"`
	VoucherNumber    string              `json:"voucherNumber"`
	Eligible         bool                `json:"eligible"`
	IneligibleReason string              `json:"ineligibleReason"`
	MissingMappings  []string            `json:"missingMappings,omitempty"`
	Preview          *TallyVoucherPreview `json:"preview,omitempty"`
	Logs             []TallyPaymentLog   `json:"logs,omitempty"`
}

// TallyPaymentPushRequest carries operator-confirmed fields for payment XML export or live push.
type TallyPaymentPushRequest struct {
	PaymentID          string `json:"paymentId"`
	VoucherDate        string `json:"voucherDate,omitempty"`
	VoucherNumber      string `json:"voucherNumber,omitempty"`
	Narration          string `json:"narration,omitempty"`
	BankLedgerOverride string `json:"bankLedgerOverride,omitempty"`
	ExpectedSourceHash string `json:"expectedSourceHash,omitempty"`
}
