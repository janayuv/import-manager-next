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
