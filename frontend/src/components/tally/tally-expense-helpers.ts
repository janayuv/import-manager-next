import type { BadgeProps } from '@/components/ui/badge';
import {
  ACTIVE_BLOCKING_STATUSES,
  FINISHED_ENTRY_STATUSES,
  LOCKED_LOG_STATUSES,
  type TallyExpenseLog,
  type TallyExpenseQueueRow,
} from '@/services/tally-service';

export type ExpenseEntryKind = 'EXPENSE_BILL' | 'EXPENSE_CHA_REIMB';

export const INACTIVE_EXPENSE_LOG_STATUSES = new Set(['', 'RESET', 'FAILED']);
export const ATTENTION_LOG_STATUSES = new Set(['UNKNOWN', 'INCIDENT', 'FAILED']);

export function formatWholeINR(value: number | undefined | null): string {
  const safe =
    value !== undefined && value !== null && Number.isFinite(value) ? Math.round(value) : 0;
  return safe.toLocaleString('en-IN', { maximumFractionDigits: 0 });
}

export function downloadXmlText(fileName: string, content: string): void {
  const blob = new Blob([content], { type: 'application/xml;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = fileName;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export function isExpenseEntryLocked(status: string): boolean {
  return LOCKED_LOG_STATUSES.has(status);
}

export function isExpenseEntryBlockingBoth(status: string): boolean {
  return ACTIVE_BLOCKING_STATUSES.has(status);
}

export function isExpenseRowFinished(row: TallyExpenseQueueRow): boolean {
  if (!FINISHED_ENTRY_STATUSES.has(row.billStatus)) {
    return false;
  }
  if (row.isPaidByClearingAgent) {
    return FINISHED_ENTRY_STATUSES.has(row.chaStatus);
  }
  return true;
}

export function hasActiveOrPendingExpenseLog(row: TallyExpenseQueueRow): boolean {
  if (!INACTIVE_EXPENSE_LOG_STATUSES.has(row.billStatus)) {
    return true;
  }
  return row.isPaidByClearingAgent && !INACTIVE_EXPENSE_LOG_STATUSES.has(row.chaStatus);
}

export function expenseRowHasStatus(row: TallyExpenseQueueRow, status: string): boolean {
  if (row.billStatus === status) return true;
  return row.isPaidByClearingAgent && row.chaStatus === status;
}

export function expenseRowNeedsAttention(row: TallyExpenseQueueRow): boolean {
  if (ATTENTION_LOG_STATUSES.has(row.billStatus)) return true;
  return row.isPaidByClearingAgent && ATTENTION_LOG_STATUSES.has(row.chaStatus);
}

export function getExpenseEntryStatusMeta(
  status: string,
  voucherNumber: string,
): { label: string; variant: BadgeProps['variant'] } {
  switch (status) {
    case 'PUSHED':
      return {
        label: voucherNumber ? `Pushed (Vch #${voucherNumber})` : 'Pushed',
        variant: 'success',
      };
    case 'MANUAL_DONE':
      return {
        label: voucherNumber ? `Manual Done (Vch #${voucherNumber})` : 'Manual Done',
        variant: 'info',
      };
    case 'XML_EXPORTED':
      return {
        label: 'Pending import in Tally',
        variant: 'secondary',
      };
    case 'UNKNOWN':
      return {
        label: 'Verify in Tally (Unknown)',
        variant: 'warning',
      };
    case 'INCIDENT':
      return {
        label: 'Incident (Altered in Tally)',
        variant: 'destructive',
      };
    case 'FAILED':
      return {
        label: 'Failed',
        variant: 'destructive',
      };
    case 'PUSHING':
      return {
        label: 'Pushing...',
        variant: 'info',
      };
    case 'RESET':
      return {
        label: 'Reset',
        variant: 'outline',
      };
    default:
      return {
        label: 'Not Pushed',
        variant: 'outline',
      };
  }
}

export function findRelevantExpenseLog(
  logs: TallyExpenseLog[] | undefined,
  entryKind: ExpenseEntryKind,
): TallyExpenseLog | null {
  if (!logs || logs.length === 0) return null;
  const matching = logs.filter((l) => l.entryKind === entryKind);
  if (matching.length === 0) return null;

  const rank = (status: string): number => {
    if (status === 'INCIDENT') return 0;
    if (status === 'UNKNOWN') return 1;
    if (status === 'PUSHING') return 2;
    if (status === 'PUSHED' || status === 'MANUAL_DONE') return 3;
    if (status === 'XML_EXPORTED') return 4;
    if (status === 'FAILED') return 5;
    return 6;
  };

  return [...matching].sort((a, b) => rank(a.status) - rank(b.status))[0] ?? null;
}

export function outcomeBannerVariant(
  status: string,
): 'success' | 'warning' | 'destructive' | 'info' {
  switch (status) {
    case 'PUSHED':
      return 'success';
    case 'UNKNOWN':
      return 'warning';
    case 'INCIDENT':
    case 'FAILED':
    case 'BLOCKED':
      return 'destructive';
    default:
      return 'info';
  }
}

/**
 * Groups rows sharing a multi-member CHA reimbursement invoice (`chaGroupCount > 1`)
 * contiguously in ascending `chaGroupIndex` order at the first occurrence position.
 */
export function groupExpenseRowsByCha(rows: TallyExpenseQueueRow[]): TallyExpenseQueueRow[] {
  const groups = new Map<string, TallyExpenseQueueRow[]>();
  for (const row of rows) {
    const key = row.chaGroupKey?.trim();
    if (key && (row.chaGroupCount ?? 0) > 1) {
      const bucket = groups.get(key);
      if (bucket) {
        bucket.push(row);
      } else {
        groups.set(key, [row]);
      }
    }
  }

  if (groups.size === 0) {
    return rows;
  }

  for (const bucket of groups.values()) {
    bucket.sort((a, b) => (a.chaGroupIndex ?? 0) - (b.chaGroupIndex ?? 0));
  }

  const emittedGroups = new Set<string>();
  const result: TallyExpenseQueueRow[] = [];
  for (const row of rows) {
    const key = row.chaGroupKey?.trim();
    if (key && (row.chaGroupCount ?? 0) > 1) {
      if (emittedGroups.has(key)) continue;
      emittedGroups.add(key);
      const bucket = groups.get(key);
      if (bucket) {
        result.push(...bucket);
      }
    } else {
      result.push(row);
    }
  }
  return result;
}

export type BatchRunMode = 'LIVE' | 'XML';

export type BatchPushScope = 'BILL_AND_CHA' | 'BILL_ONLY' | 'CHA_ONLY' | 'NONE';

export interface ShipmentExpenseGroup {
  shipmentId: string;
  shipmentInvoiceNo: string;
  shipmentInvoiceDate: string;
  shipmentMode: string;
  beNumber: string;
  beDate: string;
  supplierName: string;
  supplierShortName: string;
  rows: TallyExpenseQueueRow[];
  totalNetPayableInr: number;
  actionableCount: number;
  finishedCount: number;
  blockedCount: number;
  needsMappingCount: number;
}

function isEntryOpenForBatch(status: string, mode: BatchRunMode): boolean {
  return (
    status === '' ||
    status === 'FAILED' ||
    status === 'RESET' ||
    (mode === 'LIVE' && status === 'XML_EXPORTED')
  );
}

function isEntryDoneForBatch(status: string, mode: BatchRunMode): boolean {
  return FINISHED_ENTRY_STATUSES.has(status) || (mode === 'XML' && status === 'XML_EXPORTED');
}

function isRowBlockedForBatch(row: TallyExpenseQueueRow): boolean {
  if (ACTIVE_BLOCKING_STATUSES.has(row.billStatus)) {
    return true;
  }
  return row.isPaidByClearingAgent && ACTIVE_BLOCKING_STATUSES.has(row.chaStatus);
}

/**
 * Returns the ordered batch scopes permitted for a queue row under the given run mode.
 */
export function getAvailableBatchScopes(
  row: TallyExpenseQueueRow,
  mode: BatchRunMode,
): Exclude<BatchPushScope, 'NONE'>[] {
  if (!row.eligible || row.needsMapping || isRowBlockedForBatch(row)) {
    return [];
  }

  const billOpen = isEntryOpenForBatch(row.billStatus, mode);
  if (!row.isPaidByClearingAgent) {
    return billOpen ? ['BILL_ONLY'] : [];
  }

  const billDone = isEntryDoneForBatch(row.billStatus, mode);
  const chaOpen = isEntryOpenForBatch(row.chaStatus, mode);
  const chaDone = isEntryDoneForBatch(row.chaStatus, mode);

  if (billOpen && chaOpen) return ['BILL_AND_CHA', 'BILL_ONLY'];
  if (billDone && chaOpen) return ['CHA_ONLY'];
  if (billOpen && chaDone) return ['BILL_ONLY'];
  return [];
}

/**
 * Returns the first available batch scope for a row, or `'NONE'` when unselectable.
 */
export function getDefaultBatchScope(row: TallyExpenseQueueRow, mode: BatchRunMode): BatchPushScope {
  return getAvailableBatchScopes(row, mode)[0] ?? 'NONE';
}

/**
 * Reports whether a row has at least one available batch scope in the given mode.
 */
export function isRowSelectableForBatch(row: TallyExpenseQueueRow, mode: BatchRunMode): boolean {
  return getAvailableBatchScopes(row, mode).length > 0;
}

/**
 * Reports whether a row can be included in bulk "Select all" actions (excludes legacy rows).
 */
export function isRowBulkSelectable(row: TallyExpenseQueueRow, mode: BatchRunMode): boolean {
  return isRowSelectableForBatch(row, mode) && !row.isLegacy;
}

const SCOPE_VOUCHER_COUNT: Record<BatchPushScope, number> = {
  BILL_AND_CHA: 2,
  BILL_ONLY: 1,
  CHA_ONLY: 1,
  NONE: 0,
};

/**
 * Counts the total Tally vouchers that will be created/exported for a list of batch items.
 */
export function countBatchVouchers(items: { scope: BatchPushScope }[]): number {
  let total = 0;
  for (const item of items) {
    total += SCOPE_VOUCHER_COUNT[item.scope] ?? 0;
  }
  return total;
}

/**
 * Finds earlier members of the same CHA reimbursement group whose CHA entry is not finished and
 * is not covered by the current batch. CHA groups are keyed by clearing agent + CHA invoice number
 * and can span shipments, so pass the full queue as `candidateRows`. `chaCoveredIds` must hold only
 * the selected invoices whose batch scope pushes the CHA entry (`BILL_AND_CHA` or `CHA_ONLY`); an
 * invoice selected as `BILL_ONLY` does not cover its CHA entry.
 */
export function findUnselectedEarlierChaMembers(
  row: TallyExpenseQueueRow,
  candidateRows: TallyExpenseQueueRow[],
  chaCoveredIds: ReadonlySet<string>,
): TallyExpenseQueueRow[] {
  const groupKey = row.chaGroupKey?.trim();
  if (!row.isPaidByClearingAgent || !groupKey) {
    return [];
  }
  const targetIndex = row.chaGroupIndex ?? 0;
  return candidateRows
    .filter(
      (candidate) =>
        candidate.expenseInvoiceId !== row.expenseInvoiceId &&
        candidate.isPaidByClearingAgent &&
        candidate.chaGroupKey?.trim() === groupKey &&
        (candidate.chaGroupIndex ?? 0) < targetIndex &&
        !FINISHED_ENTRY_STATUSES.has(candidate.chaStatus) &&
        !chaCoveredIds.has(candidate.expenseInvoiceId),
    )
    .sort((a, b) => (a.chaGroupIndex ?? 0) - (b.chaGroupIndex ?? 0));
}

/**
 * Groups expense queue rows by shipment, ordering CHA members inside each shipment and
 * sorting actionable shipments first, then by shipment invoice date descending and number ascending.
 */
export function groupExpenseRowsByShipment(rows: TallyExpenseQueueRow[]): ShipmentExpenseGroup[] {
  const buckets = new Map<string, TallyExpenseQueueRow[]>();
  for (const row of rows) {
    const shipmentId = row.shipmentId?.trim();
    if (!shipmentId) continue;
    const existing = buckets.get(shipmentId);
    if (existing) {
      existing.push(row);
    } else {
      buckets.set(shipmentId, [row]);
    }
  }

  const groups: ShipmentExpenseGroup[] = [];
  for (const [shipmentId, bucket] of buckets.entries()) {
    const orderedRows = groupExpenseRowsByCha(bucket);
    const first = orderedRows[0];
    if (!first) continue;
    let totalNetPayableInr = 0;
    let actionableCount = 0;
    let finishedCount = 0;
    let blockedCount = 0;
    let needsMappingCount = 0;

    for (const row of orderedRows) {
      totalNetPayableInr += row.netPayableInr;
      if (isRowSelectableForBatch(row, 'LIVE')) actionableCount += 1;
      if (isExpenseRowFinished(row)) finishedCount += 1;
      if (isRowBlockedForBatch(row)) blockedCount += 1;
      if (row.needsMapping) needsMappingCount += 1;
    }

    groups.push({
      shipmentId,
      shipmentInvoiceNo: first.shipmentInvoiceNo,
      shipmentInvoiceDate: first.shipmentInvoiceDate,
      shipmentMode: first.shipmentMode,
      beNumber: first.beNumber,
      beDate: first.beDate,
      supplierName: first.supplierName,
      supplierShortName: first.supplierShortName,
      rows: orderedRows,
      totalNetPayableInr,
      actionableCount,
      finishedCount,
      blockedCount,
      needsMappingCount,
    });
  }

  groups.sort((a, b) => {
    const aActionable = a.actionableCount > 0 ? 1 : 0;
    const bActionable = b.actionableCount > 0 ? 1 : 0;
    if (aActionable !== bActionable) {
      return bActionable - aActionable;
    }
    if (a.shipmentInvoiceDate !== b.shipmentInvoiceDate) {
      return a.shipmentInvoiceDate < b.shipmentInvoiceDate ? 1 : -1;
    }
    return a.shipmentInvoiceNo.localeCompare(b.shipmentInvoiceNo);
  });

  return groups;
}
