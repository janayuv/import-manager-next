import * as RawTallyBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/tally/controlservice.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  TallyAIAuditFinding,
  TallyAIAuditReport,
  TallyAIDiagnosisResult,
  TallyAIMappingSuggestion,
  TallyCachedMasters,
  TallyCategoryMapping,
  TallyCategoryMappingInput,
  TallyConnectionResult,
  TallyDriftDiff,
  TallyExpenseBillAllocOverride,
  TallyExpenseBulkManualDoneResult,
  TallyExpenseLog,
  TallyExpenseManualDoneRequest,
  TallyExpenseManualDoneResult,
  TallyExpenseMappingsBundle,
  TallyExpenseMappingsInput,
  TallyExpensePreviews,
  TallyExpensePushBothResult,
  TallyExpensePushRequest,
  TallyExpenseQueueRow,
  TallyExpenseScanMatch,
  TallyExpenseSourceInputs,
  TallyExpenseSourceLine,
  TallyExpenseTypeMapping,
  TallyExpenseTypeMappingInput,
  TallyLedger,
  TallyLoadedCompany,
  TallyManualDoneRequest,
  TallyManualDoneResult,
  TallyMappingsBundle,
  TallyMappingsInput,
  TallyPaymentLog,
  TallyPaymentPreviewBundle,
  TallyPaymentPushRequest,
  TallyPushBothResult,
  TallyPushQueueRow,
  TallyPushRequest,
  TallyPushResult,
  TallySafetyCheck,
  TallySafetyReport,
  TallyServiceProviderMapping,
  TallyServiceProviderMappingInput,
  TallySettings,
  TallySettingsInput,
  TallyShipmentPreviews,
  TallySupplierMapping,
  TallySupplierMappingInput,
  TallySyncResult,
  TallyVerifyResult,
  TallyVoucherBillAllocation,
  TallyVoucherLine,
  TallyVoucherLog,
  TallyVoucherPreview,
  TallyVoucherSourceInputs,
  TallyVoucherType,
  TallyXMLResult,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  TallyAIAuditFinding,
  TallyAIAuditReport,
  TallyAIDiagnosisResult,
  TallyAIMappingSuggestion,
  TallyCachedMasters,
  TallyCategoryMapping,
  TallyCategoryMappingInput,
  TallyConnectionResult,
  TallyDriftDiff,
  TallyExpenseBillAllocOverride,
  TallyExpenseBulkManualDoneResult,
  TallyExpenseLog,
  TallyExpenseManualDoneRequest,
  TallyExpenseManualDoneResult,
  TallyExpenseMappingsBundle,
  TallyExpenseMappingsInput,
  TallyExpensePreviews,
  TallyExpensePushBothResult,
  TallyExpensePushRequest,
  TallyExpenseQueueRow,
  TallyExpenseScanMatch,
  TallyExpenseSourceInputs,
  TallyExpenseSourceLine,
  TallyExpenseTypeMapping,
  TallyExpenseTypeMappingInput,
  TallyLedger,
  TallyLoadedCompany,
  TallyManualDoneRequest,
  TallyManualDoneResult,
  TallyMappingsBundle,
  TallyMappingsInput,
  TallyPaymentLog,
  TallyPaymentPreviewBundle,
  TallyPaymentPushRequest,
  TallyPushBothResult,
  TallyPushQueueRow,
  TallyPushRequest,
  TallyPushResult,
  TallySafetyCheck,
  TallySafetyReport,
  TallyServiceProviderMapping,
  TallyServiceProviderMappingInput,
  TallySettings,
  TallySettingsInput,
  TallyShipmentPreviews,
  TallySupplierMapping,
  TallySupplierMappingInput,
  TallySyncResult,
  TallyVerifyResult,
  TallyVoucherBillAllocation,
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

  // Expense invoice Tally entry RPCs
  getExpenseMappings(): Promise<TallyExpenseMappingsBundle> {
    return TallyBindings.GetExpenseMappings();
  },
  saveExpenseMappings(input: TallyExpenseMappingsInput): Promise<TallyExpenseMappingsBundle> {
    return TallyBindings.SaveExpenseMappings(input);
  },
  listEligibleExpenseInvoices(search = ''): Promise<TallyExpenseQueueRow[]> {
    return TallyBindings.ListEligibleExpenseInvoices(search).then((r) => r ?? []);
  },
  previewExpenseVouchers(expenseInvoiceId: string): Promise<TallyExpensePreviews> {
    return TallyBindings.PreviewExpenseVouchers(expenseInvoiceId);
  },
  runExpenseSafetyCheck(req: TallyExpensePushRequest): Promise<TallySafetyReport> {
    return TallyBindings.RunExpenseSafetyCheck(req);
  },
  exportExpenseVoucherXml(req: TallyExpensePushRequest): Promise<TallyXMLResult> {
    return TallyBindings.ExportExpenseVoucherXML(req);
  },
  pushExpenseVoucher(req: TallyExpensePushRequest): Promise<TallyPushResult> {
    return TallyBindings.PushExpenseVoucher(req);
  },
  pushBothExpenseVouchers(
    billReq: TallyExpensePushRequest,
    chaReq: TallyExpensePushRequest,
  ): Promise<TallyExpensePushBothResult> {
    return TallyBindings.PushBothExpenseVouchers(billReq, chaReq);
  },
  verifyExpensePushStatus(logId: string): Promise<TallyVerifyResult> {
    return TallyBindings.VerifyExpensePushStatus(logId);
  },
  resetExpensePushLock(logId: string, reason: string): Promise<void> {
    return TallyBindings.ResetExpensePushLock(logId, reason);
  },
  listExpensePushLogs(expenseInvoiceId = ''): Promise<TallyExpenseLog[]> {
    return TallyBindings.ListExpensePushLogs(expenseInvoiceId).then((r) => r ?? []);
  },
  markExpenseManualDone(req: TallyExpenseManualDoneRequest): Promise<TallyExpenseManualDoneResult> {
    return TallyBindings.MarkExpenseManualDone(req);
  },
  bulkMarkExpenseManualDone(
    items: TallyExpenseManualDoneRequest[],
  ): Promise<TallyExpenseBulkManualDoneResult> {
    return TallyBindings.BulkMarkExpenseManualDone(items);
  },
  undoExpenseManualDone(logId: string, reason: string): Promise<void> {
    return TallyBindings.UndoExpenseManualDone(logId, reason);
  },
  scanTallyExpenseMatches(
    expenseInvoiceIds: string[] | null = null,
  ): Promise<TallyExpenseScanMatch[]> {
    return TallyBindings.ScanTallyExpenseMatches(expenseInvoiceIds as string[]).then((r) => r ?? []);
  },

  // AI Autopilot (Auto-Mapping, Check 6 Compliance Firewall, Incident Doctor)
  suggestUnmappedMappings(mappingKind = 'ALL'): Promise<TallyAIMappingSuggestion[]> {
    return TallyBindings.SuggestUnmappedMappings(mappingKind).then((r) => r ?? []);
  },
  listMappingSuggestions(status = 'PENDING'): Promise<TallyAIMappingSuggestion[]> {
    return TallyBindings.ListMappingSuggestions(status).then((r) => r ?? []);
  },
  applyMappingSuggestions(ids: string[]): Promise<number> {
    return TallyBindings.ApplyMappingSuggestions(ids);
  },
  rejectMappingSuggestions(ids: string[]): Promise<number> {
    return TallyBindings.RejectMappingSuggestions(ids);
  },
  runPrePushAudit(
    targetKind: 'SHIPMENT_VOUCHER' | 'EXPENSE_VOUCHER',
    targetId: string,
    entryKind: string,
  ): Promise<TallyAIAuditReport> {
    return TallyBindings.RunPrePushAudit(targetKind, targetId, entryKind);
  },
  getLatestPrePushAudit(
    targetKind: 'SHIPMENT_VOUCHER' | 'EXPENSE_VOUCHER',
    targetId: string,
    entryKind: string,
    sourceHash: string,
  ): Promise<TallyAIAuditReport | null> {
    return TallyBindings.GetLatestPrePushAudit(targetKind, targetId, entryKind, sourceHash);
  },
  acknowledgeAuditFinding(findingId: string, reason: string): Promise<TallyAIAuditFinding> {
    return TallyBindings.AcknowledgeAuditFinding(findingId, reason);
  },
  diagnoseLogError(
    logKind: 'SHIPMENT' | 'EXPENSE',
    logId: string,
  ): Promise<TallyAIDiagnosisResult> {
    return TallyBindings.DiagnoseLogError(logKind, logId);
  },

  // Payment Vouchers
  previewPaymentVoucher(paymentId: string): Promise<TallyPaymentPreviewBundle> {
    return TallyBindings.PreviewPaymentVoucher(paymentId);
  },
  listPaymentPushLogs(paymentId = ''): Promise<TallyPaymentLog[]> {
    return TallyBindings.ListPaymentPushLogs(paymentId).then((r) => r ?? []);
  },
  exportPaymentVoucherXml(req: TallyPaymentPushRequest): Promise<TallyXMLResult> {
    return TallyBindings.ExportPaymentVoucherXML(req);
  },
  pushPaymentVoucher(req: TallyPaymentPushRequest): Promise<TallyPushResult> {
    return TallyBindings.PushPaymentVoucher(req);
  },
};
