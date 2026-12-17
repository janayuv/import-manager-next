import * as RawTallyBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/tally/controlservice.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  TallyCachedMasters,
  TallyCategoryMapping,
  TallyCategoryMappingInput,
  TallyConnectionResult,
  TallyDriftDiff,
  TallyLedger,
  TallyLoadedCompany,
  TallyManualDoneRequest,
  TallyManualDoneResult,
  TallyMappingsBundle,
  TallyMappingsInput,
  TallyPushBothResult,
  TallyPushQueueRow,
  TallyPushRequest,
  TallyPushResult,
  TallySafetyCheck,
  TallySafetyReport,
  TallySettings,
  TallySettingsInput,
  TallyShipmentPreviews,
  TallySupplierMapping,
  TallySupplierMappingInput,
  TallySyncResult,
  TallyVerifyResult,
  TallyVoucherLine,
  TallyVoucherLog,
  TallyVoucherPreview,
  TallyVoucherSourceInputs,
  TallyVoucherType,
  TallyXMLResult,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  TallyCachedMasters,
  TallyCategoryMapping,
  TallyCategoryMappingInput,
  TallyConnectionResult,
  TallyDriftDiff,
  TallyLedger,
  TallyLoadedCompany,
  TallyManualDoneRequest,
  TallyManualDoneResult,
  TallyMappingsBundle,
  TallyMappingsInput,
  TallyPushBothResult,
  TallyPushQueueRow,
  TallyPushRequest,
  TallyPushResult,
  TallySafetyCheck,
  TallySafetyReport,
  TallySettings,
  TallySettingsInput,
  TallyShipmentPreviews,
  TallySupplierMapping,
  TallySupplierMappingInput,
  TallySyncResult,
  TallyVerifyResult,
  TallyVoucherLine,
  TallyVoucherLog,
  TallyVoucherPreview,
  TallyVoucherSourceInputs,
  TallyVoucherType,
  TallyXMLResult,
};

const TallyBindings = wrapServiceBindings(RawTallyBindings);

export const FINISHED_ENTRY_STATUSES: ReadonlySet<string> = new Set(['PUSHED', 'MANUAL_DONE']);
export const ACTIVE_BLOCKING_STATUSES: ReadonlySet<string> = new Set([
  'PUSHING',
  'UNKNOWN',
  'INCIDENT',
]);
export const LOCKED_LOG_STATUSES: ReadonlySet<string> = new Set([
  ...FINISHED_ENTRY_STATUSES,
  ...ACTIVE_BLOCKING_STATUSES,
]);

export const tallyService = {
  getSettings(): Promise<TallySettings> {
    return TallyBindings.GetSettings();
  },
  saveSettings(input: TallySettingsInput): Promise<TallySettings> {
    return TallyBindings.SaveSettings(input);
  },
  getMappings(): Promise<TallyMappingsBundle> {
    return TallyBindings.GetMappings();
  },
  saveMappings(input: TallyMappingsInput): Promise<TallyMappingsBundle> {
    return TallyBindings.SaveMappings(input);
  },
  getCachedMasters(): Promise<TallyCachedMasters> {
    return TallyBindings.GetCachedMasters();
  },
  testConnection(serverUrl = '', readTimeoutSec = 0): Promise<TallyConnectionResult> {
    return TallyBindings.TestConnection(serverUrl, readTimeoutSec);
  },
  syncFromTally(): Promise<TallySyncResult> {
    return TallyBindings.SyncFromTally();
  },
  listEligibleShipments(search = ''): Promise<TallyPushQueueRow[]> {
    return TallyBindings.ListEligibleShipments(search).then((r) => r ?? []);
  },
  previewShipmentVouchers(shipmentId: string): Promise<TallyShipmentPreviews> {
    return TallyBindings.PreviewShipmentVouchers(shipmentId);
  },
  runSafetyCheck(req: TallyPushRequest): Promise<TallySafetyReport> {
    return TallyBindings.RunSafetyCheck(req);
  },
  exportVoucherXml(req: TallyPushRequest): Promise<TallyXMLResult> {
    return TallyBindings.ExportVoucherXML(req);
  },
  pushVoucher(req: TallyPushRequest): Promise<TallyPushResult> {
    return TallyBindings.PushVoucher(req);
  },
  pushBothVouchers(invoiceReq: TallyPushRequest, boeReq: TallyPushRequest): Promise<TallyPushBothResult> {
    return TallyBindings.PushBothVouchers(invoiceReq, boeReq);
  },
  verifyPushStatus(logId: string): Promise<TallyVerifyResult> {
    return TallyBindings.VerifyPushStatus(logId);
  },
  resetPushLock(logId: string, reason: string): Promise<void> {
    return TallyBindings.ResetPushLock(logId, reason);
  },
  markManualEntryDone(req: TallyManualDoneRequest): Promise<TallyManualDoneResult> {
    return TallyBindings.MarkManualEntryDone(req);
  },
  undoManualEntryDone(logId: string, reason: string): Promise<void> {
    return TallyBindings.UndoManualEntryDone(logId, reason);
  },
  listPushLogs(shipmentId = ''): Promise<TallyVoucherLog[]> {
    return TallyBindings.ListPushLogs(shipmentId).then((r) => r ?? []);
  },
  isPushInProgress(): Promise<boolean> {
    return TallyBindings.IsPushInProgress();
  },
};
