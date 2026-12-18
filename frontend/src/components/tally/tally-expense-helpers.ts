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
