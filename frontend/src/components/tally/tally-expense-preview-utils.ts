import type { BadgeProps } from '@/components/ui/badge';
import type { ExpenseEntryKind } from '@/components/tally/tally-expense-helpers';
import type {
  TallyExpenseBillAllocOverride,
  TallyExpenseLog,
  TallyExpensePushRequest,
  TallyVoucherPreview,
} from '@/services/tally-service';

export interface EditableExpenseVoucherFields {
  voucherDate: string;
  voucherNumber: string;
  primaryRefNo: string;
  narration: string;
  allocOverrides: Record<string, TallyExpenseBillAllocOverride>;
}

export function emptyExpenseEdits(): EditableExpenseVoucherFields {
  return {
    voucherDate: '',
    voucherNumber: '',
    primaryRefNo: '',
    narration: '',
    allocOverrides: {},
  };
}

export function editsFromVoucherPreview(
  preview?: TallyVoucherPreview | null,
): EditableExpenseVoucherFields {
  if (!preview) return emptyExpenseEdits();
  return {
    voucherDate: preview.voucherDate || '',
    voucherNumber: preview.voucherNumber || '',
    primaryRefNo: preview.primaryRefNo || '',
    narration: preview.narration || '',
    allocOverrides: {},
  };
}

export function allocOverrideKey(ledger: string, refNo: string): string {
  return `${ledger.trim().toLowerCase()}::${refNo.trim().toLowerCase()}`;
}

export function hasOfflinePreviewState(preview?: TallyVoucherPreview | null): boolean {
  if (!preview) return false;
  if ((preview.autoRefReason ?? '').trim().toLowerCase().startsWith('offline preview')) {
    return true;
  }
  return (preview.warnings ?? []).some((w) =>
    w.toLowerCase().includes('check the vendor ledger for advances'),
  );
}

export const CHECK_STATUS_VARIANT: Record<string, BadgeProps['variant']> = {
  PASS: 'success',
  WARN: 'warning',
  BLOCK: 'destructive',
  SKIPPED: 'outline',
};

export const PURPOSE_BADGE_VARIANT: Record<string, BadgeProps['variant']> = {
  NEW: 'secondary',
  SETTLE: 'info',
  ADD: 'warning',
};

export function buildExpensePushRequest(p: {
  expenseInvoiceId: string;
  kind: ExpenseEntryKind;
  preview?: TallyVoucherPreview | null;
  edits: EditableExpenseVoucherFields;
  billEdits?: EditableExpenseVoucherFields;
  billLog?: TallyExpenseLog | null;
  dropAllocOverrides?: boolean;
}): TallyExpensePushRequest {
  const overrides = Object.values(p.edits.allocOverrides);
  const persistedBillDate =
    p.billLog && (p.billLog.status === 'PUSHED' || p.billLog.status === 'MANUAL_DONE')
      ? p.billLog.voucherDate
      : '';
  const effectiveBillVoucherDate =
    p.kind === 'EXPENSE_CHA_REIMB'
      ? persistedBillDate || (p.billEdits?.voucherDate.trim() ?? '')
      : undefined;

  return {
    expenseInvoiceId: p.expenseInvoiceId,
    entryKind: p.kind,
    voucherDate: p.edits.voucherDate.trim(),
    voucherNumber: p.edits.voucherNumber.trim(),
    primaryRefNo: p.edits.primaryRefNo.trim(),
    narration: p.edits.narration.trim(),
    billAllocationOverrides:
      !p.dropAllocOverrides && overrides.length > 0 ? overrides : undefined,
    billVoucherDate: effectiveBillVoucherDate,
    expectedSourceHash: p.preview?.sourceHash ?? '',
  };
}

export function findDuplicateVoucherNumbers(
  entries: { key: string; voucherNumber: string }[],
): Set<string> {
  const buckets = new Map<string, string[]>();
  for (const entry of entries) {
    const normalized = entry.voucherNumber.trim().toLowerCase();
    if (!normalized) continue;
    const keys = buckets.get(normalized);
    if (keys) {
      keys.push(entry.key);
    } else {
      buckets.set(normalized, [entry.key]);
    }
  }

  const duplicates = new Set<string>();
  for (const keys of buckets.values()) {
    if (keys.length > 1) {
      for (const key of keys) {
        duplicates.add(key);
      }
    }
  }
  return duplicates;
}
