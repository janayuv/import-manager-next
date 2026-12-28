package tally

import "github.com/janayuv/import-manager-next/backend/models"

// ControlService exposes only frontend-facing Tally Prime RPC methods to Wails,
// keeping internal database-switch and test-configuration lifecycle methods
// (SetDB, BeginDBSwitch, RecoverInterruptedPushes, SetClientOptions) unexposed.
type ControlService struct {
	svc *Service
}

// NewControlService constructs a Wails-bound facade for Tally Prime operations.
func NewControlService(svc *Service) *ControlService {
	return &ControlService{svc: svc}
}

// IsPushInProgress reports whether a live Tally voucher push is currently active.
func (c *ControlService) IsPushInProgress() bool {
	return c.svc.IsPushInProgress()
}

// GetSettings returns the singleton Tally Prime configuration for the active company.
func (c *ControlService) GetSettings() (models.TallySettings, error) {
	return c.svc.GetSettings()
}

// SaveSettings validates and updates Tally Prime integration settings.
func (c *ControlService) SaveSettings(in models.TallySettingsInput) (models.TallySettings, error) {
	return c.svc.SaveSettings(in)
}

// GetMappings returns all configured supplier and category ledger mappings.
func (c *ControlService) GetMappings() (models.TallyMappingsBundle, error) {
	return c.svc.GetMappings()
}

// SaveMappings persists supplier and category ledger mappings.
func (c *ControlService) SaveMappings(in models.TallyMappingsInput) (models.TallyMappingsBundle, error) {
	return c.svc.SaveMappings(in)
}

// GetCachedMasters returns cached Tally Prime ledgers and voucher types.
func (c *ControlService) GetCachedMasters() (models.TallyCachedMasters, error) {
	return c.svc.GetCachedMasters()
}

// TestConnection tests connectivity to the configured Tally Prime HTTP server.
func (c *ControlService) TestConnection(serverURL string, readTimeoutSec int) (models.TallyConnectionResult, error) {
	return c.svc.TestConnection(serverURL, readTimeoutSec)
}

// SyncFromTally fetches ledgers and voucher types from Tally Prime into local cache.
func (c *ControlService) SyncFromTally() (models.TallySyncResult, error) {
	return c.svc.SyncFromTally()
}

// ListPushLogs returns Tally voucher push logs optionally filtered by shipment ID.
func (c *ControlService) ListPushLogs(shipmentID string) ([]models.TallyVoucherLog, error) {
	return c.svc.ListPushLogs(shipmentID)
}

// ListEligibleShipments lists shipments with BOE calculations/links alongside eligibility and drift diffs.
func (c *ControlService) ListEligibleShipments(search string) ([]models.TallyPushQueueRow, error) {
	return c.svc.ListEligibleShipments(search)
}

// PreviewShipmentVouchers builds both Invoice Entry and BOE Entry previews for a shipment.
func (c *ControlService) PreviewShipmentVouchers(shipmentID string) (models.TallyShipmentPreviews, error) {
	return c.svc.PreviewShipmentVouchers(shipmentID)
}

// RunSafetyCheck runs pre-flight safety verification for a voucher push request.
func (c *ControlService) RunSafetyCheck(req models.TallyPushRequest) (models.TallySafetyReport, error) {
	return c.svc.RunSafetyCheck(req)
}

// ExportVoucherXML builds and records an offline Tally XML export for a voucher.
func (c *ControlService) ExportVoucherXML(req models.TallyPushRequest) (models.TallyXMLResult, error) {
	return c.svc.ExportVoucherXML(req)
}

// PushVoucher performs a single-voucher live push to Tally Prime.
func (c *ControlService) PushVoucher(req models.TallyPushRequest) (models.TallyPushResult, error) {
	return c.svc.PushVoucher(req)
}

// PushBothVouchers sequentially pushes Invoice and BOE vouchers for a shipment.
func (c *ControlService) PushBothVouchers(invoiceReq, boeReq models.TallyPushRequest) (models.TallyPushBothResult, error) {
	return c.svc.PushBothVouchers(invoiceReq, boeReq)
}

// VerifyPushStatus queries Tally Prime to resolve an UNKNOWN or INCIDENT push log.
func (c *ControlService) VerifyPushStatus(logID string) (models.TallyVerifyResult, error) {
	return c.svc.VerifyPushStatus(logID)
}

// ResetPushLock transitions an INCIDENT push lock to RESET after verifying absence in Tally.
func (c *ControlService) ResetPushLock(logID, reason string) error {
	return c.svc.ResetPushLock(logID, reason)
}

// MarkManualEntryDone marks one or both vouchers of a shipment as manually entered in Tally Prime.
func (c *ControlService) MarkManualEntryDone(req models.TallyManualDoneRequest) (models.TallyManualDoneResult, error) {
	return c.svc.MarkManualEntryDone(req)
}

// UndoManualEntryDone transitions a MANUAL_DONE log back to RESET without requiring Tally connectivity.
func (c *ControlService) UndoManualEntryDone(logID, reason string) error {
	return c.svc.UndoManualEntryDone(logID, reason)
}

// GetExpenseMappings returns all configured service-provider and expense-type Tally ledger mappings.
func (c *ControlService) GetExpenseMappings() (models.TallyExpenseMappingsBundle, error) {
	return c.svc.GetExpenseMappings()
}

// SaveExpenseMappings persists service-provider and expense-type Tally ledger mappings.
func (c *ControlService) SaveExpenseMappings(in models.TallyExpenseMappingsInput) (models.TallyExpenseMappingsBundle, error) {
	return c.svc.SaveExpenseMappings(in)
}

// ListEligibleExpenseInvoices lists active expense invoices alongside eligibility, mapping flags, and drift diffs.
func (c *ControlService) ListEligibleExpenseInvoices(search string) ([]models.TallyExpenseQueueRow, error) {
	return c.svc.ListEligibleExpenseInvoices(search)
}

// PreviewExpenseVouchers builds EXPENSE_BILL and optional EXPENSE_CHA_REIMB previews for an expense invoice.
func (c *ControlService) PreviewExpenseVouchers(expenseInvoiceID string) (models.TallyExpensePreviews, error) {
	return c.svc.PreviewExpenseVouchers(expenseInvoiceID)
}

// RunExpenseSafetyCheck runs pre-flight safety verification for an expense voucher push request.
func (c *ControlService) RunExpenseSafetyCheck(req models.TallyExpensePushRequest) (models.TallySafetyReport, error) {
	return c.svc.RunExpenseSafetyCheck(req)
}

// ExportExpenseVoucherXML builds and records an offline Tally XML export for an expense voucher.
func (c *ControlService) ExportExpenseVoucherXML(req models.TallyExpensePushRequest) (models.TallyXMLResult, error) {
	return c.svc.ExportExpenseVoucherXML(req)
}

// PushExpenseVoucher performs a single-voucher live push to Tally Prime for an expense voucher.
func (c *ControlService) PushExpenseVoucher(req models.TallyExpensePushRequest) (models.TallyPushResult, error) {
	return c.svc.PushExpenseVoucher(req)
}

// PushBothExpenseVouchers sequentially pushes EXPENSE_BILL and EXPENSE_CHA_REIMB vouchers for an expense invoice.
func (c *ControlService) PushBothExpenseVouchers(billReq, chaReq models.TallyExpensePushRequest) (models.TallyExpensePushBothResult, error) {
	return c.svc.PushBothExpenseVouchers(billReq, chaReq)
}

// VerifyExpensePushStatus queries Tally Prime to resolve an UNKNOWN, INCIDENT, or XML_EXPORTED expense log.
func (c *ControlService) VerifyExpensePushStatus(logID string) (models.TallyVerifyResult, error) {
	return c.svc.VerifyExpensePushStatus(logID)
}

// ResetExpensePushLock transitions a PUSHED or INCIDENT expense push lock to RESET after verifying absence in Tally.
func (c *ControlService) ResetExpensePushLock(logID, reason string) error {
	return c.svc.ResetExpensePushLock(logID, reason)
}

// ListExpensePushLogs returns Tally expense voucher push logs optionally filtered by expense invoice ID.
func (c *ControlService) ListExpensePushLogs(expenseInvoiceID string) ([]models.TallyExpenseLog, error) {
	return c.svc.ListExpensePushLogs(expenseInvoiceID)
}

// MarkExpenseManualDone marks one or both expense vouchers as manually entered in Tally Prime.
func (c *ControlService) MarkExpenseManualDone(req models.TallyExpenseManualDoneRequest) (models.TallyExpenseManualDoneResult, error) {
	return c.svc.MarkExpenseManualDone(req)
}

// BulkMarkExpenseManualDone applies MarkExpenseManualDone across a batch of expense items.
func (c *ControlService) BulkMarkExpenseManualDone(items []models.TallyExpenseManualDoneRequest) (models.TallyExpenseBulkManualDoneResult, error) {
	return c.svc.BulkMarkExpenseManualDone(items)
}

// UndoExpenseManualDone transitions a MANUAL_DONE expense log back to RESET without requiring Tally connectivity.
func (c *ControlService) UndoExpenseManualDone(logID, reason string) error {
	return c.svc.UndoExpenseManualDone(logID, reason)
}

// ScanTallyExpenseMatches performs a read-only FY-wide Journal scan in Tally Prime to propose manual-done matches.
func (c *ControlService) ScanTallyExpenseMatches(expenseInvoiceIDs []string) ([]models.TallyExpenseScanMatch, error) {
	return c.svc.ScanTallyExpenseMatches(expenseInvoiceIDs)
}

// SuggestUnmappedMappings generates deterministic and AI-assisted Tally ledger mapping suggestions for unmapped entities.
func (c *ControlService) SuggestUnmappedMappings(mappingKind string) ([]models.TallyAIMappingSuggestion, error) {
	return c.svc.SuggestUnmappedMappings(mappingKind)
}

// ListMappingSuggestions lists stored Tally AI mapping suggestions filtered by status (ALL, PENDING, ACCEPTED, REJECTED).
func (c *ControlService) ListMappingSuggestions(status string) ([]models.TallyAIMappingSuggestion, error) {
	return c.svc.ListMappingSuggestions(status)
}

// ApplyMappingSuggestions transactionally commits selected PENDING mapping suggestions.
func (c *ControlService) ApplyMappingSuggestions(ids []string) (int, error) {
	return c.svc.ApplyMappingSuggestions(ids)
}

// RejectMappingSuggestions marks selected PENDING mapping suggestions as REJECTED.
func (c *ControlService) RejectMappingSuggestions(ids []string) (int, error) {
	return c.svc.RejectMappingSuggestions(ids)
}

// RunPrePushAudit runs Check 6 deterministic + AI compliance auditing for a shipment or expense voucher.
func (c *ControlService) RunPrePushAudit(targetKind, targetID, entryKind string) (models.TallyAIAuditReport, error) {
	return c.svc.RunPrePushAudit(targetKind, targetID, entryKind)
}

// GetLatestPrePushAudit returns the latest stored audit report matching the given target and source hash.
func (c *ControlService) GetLatestPrePushAudit(targetKind, targetID, entryKind, sourceHash string) (*models.TallyAIAuditReport, error) {
	return c.svc.GetLatestPrePushAudit(targetKind, targetID, entryKind, sourceHash)
}

// AcknowledgeAuditFinding records an operator acknowledgement with required reason on a Check 6 finding.
func (c *ControlService) AcknowledgeAuditFinding(findingID, reason string) (models.TallyAIAuditFinding, error) {
	return c.svc.AcknowledgeAuditFinding(findingID, reason)
}

// DiagnoseLogError analyzes a FAILED, INCIDENT, or UNKNOWN Tally push log deterministically and optionally via AI.
func (c *ControlService) DiagnoseLogError(logKind, logID string) (models.TallyAIDiagnosisResult, error) {
	return c.svc.DiagnoseLogError(logKind, logID)
}

// PreviewPaymentVoucher builds a balanced whole-INR Tally Payment voucher preview for an import payment.
func (c *ControlService) PreviewPaymentVoucher(paymentID string) (models.TallyPaymentPreviewBundle, error) {
	return c.svc.PreviewPaymentVoucher(paymentID)
}

// ListPaymentPushLogs returns Tally payment voucher push logs for a payment voucher (or recent logs if empty).
func (c *ControlService) ListPaymentPushLogs(paymentID string) ([]models.TallyPaymentLog, error) {
	return c.svc.ListPaymentPushLogs(paymentID)
}

// ExportPaymentVoucherXML generates and records an offline Tally Payment XML export.
func (c *ControlService) ExportPaymentVoucherXML(req models.TallyPaymentPushRequest) (models.TallyXMLResult, error) {
	return c.svc.ExportPaymentVoucherXML(req)
}

// PushPaymentVoucher performs a live Tally Prime Payment voucher push with idempotency lock protection.
func (c *ControlService) PushPaymentVoucher(req models.TallyPaymentPushRequest) (models.TallyPushResult, error) {
	return c.svc.PushPaymentVoucher(req)
}
