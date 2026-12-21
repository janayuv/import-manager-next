import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  ExternalLink,
  Link2,
  Loader2,
  RotateCcw,
  Send,
  ShieldCheck,
  Square,
} from 'lucide-react';
import { toast } from 'sonner';
import { TallyExpenseVoucherEditor } from '@/components/tally/TallyExpenseVoucherEditor';
import type { SelectedBatchExpenseItem } from '@/components/tally/TallyShipmentExpensesPanel';
import {
  countBatchVouchers,
  downloadXmlText,
  findRelevantExpenseLog,
  formatWholeINR,
  getAvailableBatchScopes,
  outcomeBannerVariant,
  type BatchPushScope,
  type BatchRunMode,
  type ExpenseEntryKind,
  type ShipmentExpenseGroup,
} from '@/components/tally/tally-expense-helpers';
import {
  allocOverrideKey,
  buildExpensePushRequest,
  editsFromVoucherPreview,
  emptyExpenseEdits,
  findDuplicateVoucherNumbers,
  hasOfflinePreviewState,
  type EditableExpenseVoucherFields,
} from '@/components/tally/tally-expense-preview-utils';
import { isWaitingForCompanySwitchError } from '@/components/tally/tally-mapping-helpers';
import { Badge, type BadgeProps } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { LoadingState, StatusBanner } from '@/components/ui/state-view';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useAuth } from '@/contexts/AuthContext';
import { cn } from '@/lib/utils';
import {
  LOCKED_LOG_STATUSES,
  tallyService,
  type TallyExpensePreviews,
  type TallyExpensePushRequest,
  type TallyExpenseQueueRow,
  type TallyPushResult,
  type TallySafetyReport,
  type TallySettings,
} from '@/services/tally-service';

export type BatchItemRunStatus =
  | 'IDLE'
  | 'RUNNING'
  | 'PUSHED'
  | 'EXPORTED'
  | 'PARTIAL'
  | 'FAILED'
  | 'BLOCKED'
  | 'UNKNOWN'
  | 'INCIDENT'
  | 'SKIPPED'
  | 'NOT_RUN';

export interface TallyBatchExpensePreviewDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  shipment: ShipmentExpenseGroup | null;
  items: SelectedBatchExpenseItem[];
  settings?: TallySettings | null;
  onMutated?: () => void;
  onOpenSinglePreview?: (expenseInvoiceId: string) => void;
  onCompanySwitchWaitDetected?: () => void;
}

interface BatchItemState {
  expenseInvoiceId: string;
  row: TallyExpenseQueueRow;
  scope: Exclude<BatchPushScope, 'NONE'>;
  previews: TallyExpensePreviews | null;
  loadError: string | null;
  included: boolean;
  linkBillAndCha: boolean;
  edits: Record<ExpenseEntryKind, EditableExpenseVoucherFields>;
  safety: Record<ExpenseEntryKind, TallySafetyReport | null>;
  runStatus: BatchItemRunStatus;
  runMessage: string | null;
  billOutcome: TallyPushResult | null;
  chaOutcome: TallyPushResult | null;
}

interface RunSummaryBanner {
  variant: 'info' | 'success' | 'warning' | 'destructive';
  title: string;
  description: string;
}

const CHA_DEFERRED_SAFETY_NOTE =
  'CHA Reimbursement will be safety-checked and pushed automatically right after Expense Bill succeeds.';
const PROVISIONAL_CHA_REF_NOTE =
  'Ref type for this CHA entry is resolved at push time, after the earlier invoice in this CHA group is pushed.';

const SCOPE_LABELS: Record<BatchPushScope, string> = {
  BILL_AND_CHA: 'Bill + CHA',
  BILL_ONLY: 'Bill Only',
  CHA_ONLY: 'CHA Only',
  NONE: 'Not Pushable',
};

const RUN_STATUS_META: Record<
  Exclude<BatchItemRunStatus, 'IDLE'>,
  { label: string; variant: BadgeProps['variant'] }
> = {
  RUNNING: { label: 'Running...', variant: 'info' },
  PUSHED: { label: 'Pushed', variant: 'success' },
  EXPORTED: { label: 'Exported', variant: 'success' },
  PARTIAL: { label: 'Partial', variant: 'warning' },
  FAILED: { label: 'Failed', variant: 'destructive' },
  BLOCKED: { label: 'Blocked', variant: 'destructive' },
  UNKNOWN: { label: 'Unknown', variant: 'warning' },
  INCIDENT: { label: 'Incident', variant: 'destructive' },
  SKIPPED: { label: 'Skipped', variant: 'secondary' },
  NOT_RUN: { label: 'Not Run', variant: 'outline' },
};

const RETRYABLE_STATUSES = new Set<BatchItemRunStatus>([
  'PARTIAL',
  'FAILED',
  'BLOCKED',
  'SKIPPED',
  'NOT_RUN',
]);

function getCheckableEntryKind(scope: Exclude<BatchPushScope, 'NONE'>): ExpenseEntryKind {
  return scope === 'CHA_ONLY' ? 'EXPENSE_CHA_REIMB' : 'EXPENSE_BILL';
}

function isItemFinished(item: BatchItemState): boolean {
  return item.runStatus === 'PUSHED' || item.runStatus === 'EXPORTED';
}

function itemHasUnknownOutcome(item: BatchItemState): boolean {
  return (
    item.runStatus === 'UNKNOWN' ||
    item.billOutcome?.status === 'UNKNOWN' ||
    item.chaOutcome?.status === 'UNKNOWN'
  );
}

function itemHasIncidentOutcome(item: BatchItemState): boolean {
  return (
    item.runStatus === 'INCIDENT' ||
    item.billOutcome?.status === 'INCIDENT' ||
    item.chaOutcome?.status === 'INCIDENT'
  );
}

function itemHasBlockingVerifyOutcome(item: BatchItemState): boolean {
  return itemHasUnknownOutcome(item) || itemHasIncidentOutcome(item);
}

function isItemRetryable(item: BatchItemState): boolean {
  return RETRYABLE_STATUSES.has(item.runStatus) && !itemHasBlockingVerifyOutcome(item);
}

function isEntryOpen(item: BatchItemState, kind: ExpenseEntryKind): boolean {
  if (isItemFinished(item)) return false;
  if (itemHasBlockingVerifyOutcome(item)) return false;
  if (kind === 'EXPENSE_BILL' && item.runStatus === 'PARTIAL') return false;
  const log = findRelevantExpenseLog(item.previews?.logs, kind);
  return !(log && LOCKED_LOG_STATUSES.has(log.status));
}

function hasUnpushedEarlierChaMember(index: number, items: BatchItemState[]): boolean {
  const target = items[index];
  if (!target || !target.row.isPaidByClearingAgent) return false;
  const groupKey = target.row.chaGroupKey?.trim();
  if (!groupKey) return false;
  for (let i = 0; i < index; i += 1) {
    const earlier = items[i];
    if (
      earlier &&
      earlier.included &&
      earlier.row.chaGroupKey?.trim() === groupKey &&
      !isItemFinished(earlier)
    ) {
      return true;
    }
  }
  return false;
}

function getSafetyBadgeMeta(
  report: TallySafetyReport | null,
  livePushEnabled: boolean,
): { label: 'PASS' | 'WARN' | 'BLOCK'; variant: BadgeProps['variant'] } | null {
  if (!report) return null;
  if (report.checks.some((c) => c.status === 'BLOCK') || (livePushEnabled && !report.canPush)) {
    return { label: 'BLOCK', variant: 'destructive' };
  }
  if (report.checks.some((c) => c.status === 'WARN')) {
    return { label: 'WARN', variant: 'warning' };
  }
  return { label: 'PASS', variant: 'success' };
}

function resolvePreviewLoadError(
  previews: TallyExpensePreviews,
  scope: Exclude<BatchPushScope, 'NONE'>,
): string | null {
  if (!previews.eligible) {
    return previews.ineligibleReason || 'Invoice is not eligible for Tally push.';
  }
  if (previews.needsMapping) {
    return (
      (previews.mappingIssues ?? []).filter(Boolean).join('; ') ||
      'Needs Tally ledger mapping.'
    );
  }
  if (scope !== 'CHA_ONLY' && !previews.bill) {
    return previews.billError || 'Expense Bill preview could not be built.';
  }
  if (scope !== 'BILL_ONLY' && !previews.cha) {
    return previews.chaError || 'CHA Reimbursement preview could not be built.';
  }
  return null;
}

function buildItemPushRequest(
  item: BatchItemState,
  kind: ExpenseEntryKind,
  dropAllocOverrides: boolean,
): TallyExpensePushRequest {
  const billLog = findRelevantExpenseLog(item.previews?.logs, 'EXPENSE_BILL');
  return buildExpensePushRequest({
    expenseInvoiceId: item.expenseInvoiceId,
    kind,
    preview: kind === 'EXPENSE_BILL' ? item.previews?.bill : item.previews?.cha,
    edits: item.edits[kind],
    billEdits: item.edits.EXPENSE_BILL,
    billLog,
    dropAllocOverrides,
  });
}

function getEffectiveBillDateForCha(item: BatchItemState): string {
  const billLog = findRelevantExpenseLog(item.previews?.logs, 'EXPENSE_BILL');
  if (billLog && (billLog.status === 'PUSHED' || billLog.status === 'MANUAL_DONE')) {
    if (billLog.voucherDate.trim()) return billLog.voucherDate.trim();
  }
  return (
    item.edits.EXPENSE_BILL.voucherDate.trim() ||
    item.previews?.bill?.voucherDate?.trim() ||
    ''
  );
}

function buildRunSummaryBanner(states: BatchItemState[], mode: BatchRunMode): RunSummaryBanner {
  let pushed = 0;
  let exported = 0;
  let partial = 0;
  let failed = 0;
  let unknown = 0;
  let incident = 0;
  let skipped = 0;
  let notRun = 0;
  let hasUnknown = false;
  let hasIncident = false;

  for (const item of states) {
    if (itemHasUnknownOutcome(item)) {
      hasUnknown = true;
    }
    if (itemHasIncidentOutcome(item)) {
      hasIncident = true;
    }
    switch (item.runStatus) {
      case 'PUSHED':
        pushed += 1;
        break;
      case 'EXPORTED':
        exported += 1;
        break;
      case 'PARTIAL':
        partial += 1;
        break;
      case 'FAILED':
      case 'BLOCKED':
        failed += 1;
        break;
      case 'UNKNOWN':
        unknown += 1;
        break;
      case 'INCIDENT':
        incident += 1;
        break;
      case 'SKIPPED':
        skipped += 1;
        break;
      case 'NOT_RUN':
        notRun += 1;
        break;
      default:
        break;
    }
  }

  const baseCounts =
    mode === 'LIVE'
      ? `${pushed} pushed, ${partial} partial, ${failed} failed/blocked, ${skipped} skipped, ${notRun} not run`
      : `${exported} exported, ${partial} partial, ${failed} failed/blocked, ${skipped} skipped, ${notRun} not run`;

  const extraCounts = [
    unknown > 0 ? `${unknown} unknown` : '',
    incident > 0 ? `${incident} incident` : '',
  ].filter(Boolean);
  const countsSummary =
    extraCounts.length > 0 ? `${baseCounts}, ${extraCounts.join(', ')}` : baseCounts;

  const description = hasIncident
    ? `${countsSummary}. Open Single Preview and run Verify in Tally or Reset Push Lock before retrying.`
    : hasUnknown
      ? `${countsSummary}. Open Single Preview and run Verify in Tally before retrying.`
      : countsSummary;

  const variant: RunSummaryBanner['variant'] = hasIncident
    ? 'destructive'
    : hasUnknown
      ? 'warning'
      : failed > 0 || partial > 0 || skipped > 0 || notRun > 0
        ? 'destructive'
        : 'success';

  const title =
    mode === 'LIVE'
      ? hasIncident && hasUnknown
        ? 'Batch push stopped on INCIDENT / UNKNOWN outcome'
        : hasIncident
          ? 'Batch push stopped on INCIDENT outcome'
          : hasUnknown
            ? 'Batch push stopped on UNKNOWN outcome'
            : variant === 'success'
              ? 'Batch push complete'
              : 'Batch push finished with exceptions'
      : variant === 'success'
        ? 'Batch XML export complete'
        : 'Batch XML export finished with exceptions';

  return { variant, title, description };
}

function makeInitialItemState(
  selected: SelectedBatchExpenseItem,
  previews: TallyExpensePreviews | null,
  loadError: string | null,
): BatchItemState {
  const effectiveError =
    loadError ?? (previews ? resolvePreviewLoadError(previews, selected.scope) : null);
  return {
    expenseInvoiceId: selected.row.expenseInvoiceId,
    row: selected.row,
    scope: selected.scope,
    previews,
    loadError: effectiveError,
    included: !effectiveError,
    linkBillAndCha: true,
    edits: {
      EXPENSE_BILL: previews ? editsFromVoucherPreview(previews.bill) : emptyExpenseEdits(),
      EXPENSE_CHA_REIMB: previews ? editsFromVoucherPreview(previews.cha) : emptyExpenseEdits(),
    },
    safety: {
      EXPENSE_BILL: null,
      EXPENSE_CHA_REIMB: null,
    },
    runStatus: 'IDLE',
    runMessage: null,
    billOutcome: null,
    chaOutcome: null,
  };
}

export function TallyBatchExpensePreviewDialog({
  open,
  onOpenChange,
  shipment,
  items,
  settings = null,
  onMutated,
  onOpenSinglePreview,
  onCompanySwitchWaitDetected,
}: TallyBatchExpensePreviewDialogProps) {
  const { hasPermission } = useAuth();
  const canPushPerm = hasPermission('tally.push');

  const [loading, setLoading] = React.useState(false);
  const [retrying, setRetrying] = React.useState(false);
  const [checkingSafety, setCheckingSafety] = React.useState(false);
  const [isRunning, setIsRunning] = React.useState(false);
  const [stopRequested, setStopRequested] = React.useState(false);
  const [confirmPushOpen, setConfirmPushOpen] = React.useState(false);

  const [localSettings, setLocalSettings] = React.useState<TallySettings | null>(settings);
  const [itemStates, setItemStates] = React.useState<BatchItemState[]>([]);
  const [activeItemId, setActiveItemId] = React.useState<string>('');
  const [activeTab, setActiveTab] = React.useState<ExpenseEntryKind>('EXPENSE_BILL');
  const [batchDate, setBatchDate] = React.useState('');
  const [batchDateNote, setBatchDateNote] = React.useState<string | null>(null);
  const [runSummaryBanner, setRunSummaryBanner] = React.useState<RunSummaryBanner | null>(null);

  const loadSeqRef = React.useRef(0);
  const safetySeqRef = React.useRef(0);
  const stopRequestedRef = React.useRef(false);
  const itemsRef = React.useRef(items);
  itemsRef.current = items;
  const settingsRef = React.useRef(settings);
  settingsRef.current = settings;
  const onMutatedRef = React.useRef(onMutated);
  onMutatedRef.current = onMutated;
  const onCompanySwitchWaitDetectedRef = React.useRef(onCompanySwitchWaitDetected);
  onCompanySwitchWaitDetectedRef.current = onCompanySwitchWaitDetected;

  React.useEffect(() => {
    if (settings) {
      setLocalSettings(settings);
    }
  }, [settings]);

  const itemsKey = React.useMemo(
    () => items.map((i) => `${i.row.expenseInvoiceId}:${i.scope}`).join('|'),
    [items],
  );

  React.useEffect(() => {
    if (!open) return;
    const currentItems = itemsRef.current;
    const reqSeq = ++loadSeqRef.current;
    safetySeqRef.current += 1;
    stopRequestedRef.current = false;
    setStopRequested(false);
    setIsRunning(false);
    setCheckingSafety(false);
    setRetrying(false);
    setConfirmPushOpen(false);
    setRunSummaryBanner(null);
    setBatchDate('');
    setBatchDateNote(null);
    setLoading(true);
    const firstItem = currentItems[0];
    setActiveItemId(firstItem?.row.expenseInvoiceId ?? '');
    setActiveTab(firstItem?.scope === 'CHA_ONLY' ? 'EXPENSE_CHA_REIMB' : 'EXPENSE_BILL');

    const loadAll = async () => {
      try {
        const currentSettings = settingsRef.current;
        const [loadedSettings, loadedItems] = await Promise.all([
          currentSettings ? Promise.resolve(currentSettings) : tallyService.getSettings(),
          Promise.all(
            currentItems.map(async (selected) => {
              try {
                const previews = await tallyService.previewExpenseVouchers(
                  selected.row.expenseInvoiceId,
                );
                return makeInitialItemState(selected, previews, null);
              } catch (err) {
                if (isWaitingForCompanySwitchError(err)) {
                  onCompanySwitchWaitDetectedRef.current?.();
                }
                const message = err instanceof Error ? err.message : String(err);
                return makeInitialItemState(selected, null, message);
              }
            }),
          ),
        ]);
        if (reqSeq !== loadSeqRef.current) return;
        setLocalSettings(loadedSettings);
        setItemStates(loadedItems);
      } catch (err) {
        if (reqSeq !== loadSeqRef.current) return;
        if (isWaitingForCompanySwitchError(err)) {
          onCompanySwitchWaitDetectedRef.current?.();
        }
        toast.error(err instanceof Error ? err.message : String(err));
      } finally {
        if (reqSeq === loadSeqRef.current) {
          setLoading(false);
        }
      }
    };

    void loadAll();
  }, [open, itemsKey]);

  const effectiveSettings = localSettings ?? settings;
  const livePushEnabled = Boolean(effectiveSettings?.livePushEnabled);
  const mode: BatchRunMode = livePushEnabled ? 'LIVE' : 'XML';
  const isBusy = isRunning || checkingSafety || retrying;

  const includedActionableItems = React.useMemo(
    () =>
      itemStates.filter(
        (item) => item.included && !isItemFinished(item) && !itemHasBlockingVerifyOutcome(item),
      ),
    [itemStates],
  );

  const duplicateEntryKeys = React.useMemo(() => {
    const entries: { key: string; voucherNumber: string }[] = [];
    for (const item of includedActionableItems) {
      if (item.scope === 'BILL_ONLY' || item.scope === 'BILL_AND_CHA') {
        if (isEntryOpen(item, 'EXPENSE_BILL')) {
          entries.push({
            key: `${item.expenseInvoiceId}::EXPENSE_BILL`,
            voucherNumber: item.edits.EXPENSE_BILL.voucherNumber,
          });
        }
      }
      if (item.scope === 'CHA_ONLY' || item.scope === 'BILL_AND_CHA') {
        if (isEntryOpen(item, 'EXPENSE_CHA_REIMB')) {
          entries.push({
            key: `${item.expenseInvoiceId}::EXPENSE_CHA_REIMB`,
            voucherNumber: item.edits.EXPENSE_CHA_REIMB.voucherNumber,
          });
        }
      }
    }
    return findDuplicateVoucherNumbers(entries);
  }, [includedActionableItems]);

  const hasDuplicates = duplicateEntryKeys.size > 0;

  const activeIndex = React.useMemo(() => {
    const idx = itemStates.findIndex((item) => item.expenseInvoiceId === activeItemId);
    return idx >= 0 ? idx : 0;
  }, [itemStates, activeItemId]);

  const activeItem = itemStates[activeIndex] ?? null;

  const selectItem = (item: BatchItemState) => {
    setActiveItemId(item.expenseInvoiceId);
    setActiveTab(item.scope === 'CHA_ONLY' ? 'EXPENSE_CHA_REIMB' : 'EXPENSE_BILL');
  };

  const updateItemById = React.useCallback(
    (expenseInvoiceId: string, updater: (prev: BatchItemState) => BatchItemState) => {
      setItemStates((prev) =>
        prev.map((item) => (item.expenseInvoiceId === expenseInvoiceId ? updater(item) : item)),
      );
    },
    [],
  );

  const handleToggleInclude = (expenseInvoiceId: string, checked: boolean) => {
    if (isBusy) return;
    safetySeqRef.current += 1;
    updateItemById(expenseInvoiceId, (item) => ({
      ...item,
      included: checked,
    }));
  };

  const handleLinkToggleChange = (expenseInvoiceId: string, checked: boolean) => {
    if (isBusy) return;
    safetySeqRef.current += 1;
    updateItemById(expenseInvoiceId, (item) => {
      if (!checked || !item.previews?.isPaidByClearingAgent || !isEntryOpen(item, 'EXPENSE_CHA_REIMB')) {
        return { ...item, linkBillAndCha: checked };
      }
      return {
        ...item,
        linkBillAndCha: true,
        edits: {
          ...item.edits,
          EXPENSE_CHA_REIMB: {
            ...item.edits.EXPENSE_CHA_REIMB,
            voucherDate: item.edits.EXPENSE_BILL.voucherDate,
            narration: item.edits.EXPENSE_BILL.narration,
          },
        },
        safety: {
          ...item.safety,
          EXPENSE_CHA_REIMB: null,
        },
      };
    });
  };

  const handleUpdateField = (
    expenseInvoiceId: string,
    kind: ExpenseEntryKind,
    field: 'voucherDate' | 'voucherNumber' | 'primaryRefNo' | 'narration',
    value: string,
  ) => {
    if (isBusy) return;
    safetySeqRef.current += 1;
    updateItemById(expenseInvoiceId, (item) => {
      const billOpen = isEntryOpen(item, 'EXPENSE_BILL');
      const chaOpen = isEntryOpen(item, 'EXPENSE_CHA_REIMB');
      const isLinkedField =
        item.linkBillAndCha &&
        item.scope === 'BILL_AND_CHA' &&
        (field === 'voucherDate' || field === 'narration');

      const nextEdits: Record<ExpenseEntryKind, EditableExpenseVoucherFields> = {
        ...item.edits,
        [kind]: {
          ...item.edits[kind],
          [field]: value,
        },
      };
      const nextSafety: Record<ExpenseEntryKind, TallySafetyReport | null> = {
        ...item.safety,
        [kind]: null,
      };

      if (isLinkedField) {
        if (kind === 'EXPENSE_BILL' && chaOpen) {
          nextEdits.EXPENSE_CHA_REIMB = {
            ...nextEdits.EXPENSE_CHA_REIMB,
            [field]: value,
          };
          nextSafety.EXPENSE_CHA_REIMB = null;
        } else if (kind === 'EXPENSE_CHA_REIMB' && billOpen) {
          nextEdits.EXPENSE_BILL = {
            ...nextEdits.EXPENSE_BILL,
            [field]: value,
          };
          nextSafety.EXPENSE_BILL = null;
        }
      }

      return {
        ...item,
        edits: nextEdits,
        safety: nextSafety,
      };
    });
  };

  const handleUpdateAllocationRefType = (
    expenseInvoiceId: string,
    kind: ExpenseEntryKind,
    ledger: string,
    refNo: string,
    originalRefType: string,
    nextRefType: string,
  ) => {
    if (isBusy) return;
    safetySeqRef.current += 1;
    const key = allocOverrideKey(ledger, refNo);
    updateItemById(expenseInvoiceId, (item) => {
      const nextOverrides = { ...item.edits[kind].allocOverrides };
      if (nextRefType === originalRefType) {
        delete nextOverrides[key];
      } else {
        nextOverrides[key] = { ledger, refNo, refType: nextRefType };
      }
      return {
        ...item,
        edits: {
          ...item.edits,
          [kind]: {
            ...item.edits[kind],
            allocOverrides: nextOverrides,
          },
        },
        safety: {
          ...item.safety,
          [kind]: null,
        },
      };
    });
  };

  const handleResetToDefault = (expenseInvoiceId: string, kind: ExpenseEntryKind) => {
    if (isBusy) return;
    safetySeqRef.current += 1;
    updateItemById(expenseInvoiceId, (item) => {
      const source = kind === 'EXPENSE_BILL' ? item.previews?.bill : item.previews?.cha;
      const resetEdits = editsFromVoucherPreview(source);
      const billOpen = isEntryOpen(item, 'EXPENSE_BILL');
      const chaOpen = isEntryOpen(item, 'EXPENSE_CHA_REIMB');
      const nextEdits = {
        ...item.edits,
        [kind]: resetEdits,
      };
      const nextSafety = {
        ...item.safety,
        [kind]: null,
      };
      if (item.linkBillAndCha && item.scope === 'BILL_AND_CHA') {
        if (kind === 'EXPENSE_BILL' && chaOpen) {
          nextEdits.EXPENSE_CHA_REIMB = {
            ...nextEdits.EXPENSE_CHA_REIMB,
            voucherDate: resetEdits.voucherDate,
            narration: resetEdits.narration,
          };
          nextSafety.EXPENSE_CHA_REIMB = null;
        } else if (kind === 'EXPENSE_CHA_REIMB' && billOpen) {
          nextEdits.EXPENSE_BILL = {
            ...nextEdits.EXPENSE_BILL,
            voucherDate: resetEdits.voucherDate,
            narration: resetEdits.narration,
          };
          nextSafety.EXPENSE_BILL = null;
        }
      }
      return {
        ...item,
        edits: nextEdits,
        safety: nextSafety,
      };
    });
  };

  const handleApplyDateToAll = () => {
    const nextDate = batchDate.trim();
    if (!nextDate || isBusy || !canPushPerm) return;
    safetySeqRef.current += 1;

    let skippedChaCount = 0;

    const nextStates = itemStates.map((item) => {
      const clearedSafety: Record<ExpenseEntryKind, TallySafetyReport | null> = {
        EXPENSE_BILL: null,
        EXPENSE_CHA_REIMB: null,
      };
      if (!item.included || isItemFinished(item) || !item.previews) {
        return { ...item, safety: clearedSafety };
      }

      const nextEdits: Record<ExpenseEntryKind, EditableExpenseVoucherFields> = {
        EXPENSE_BILL: { ...item.edits.EXPENSE_BILL },
        EXPENSE_CHA_REIMB: { ...item.edits.EXPENSE_CHA_REIMB },
      };

      const billOpen = isEntryOpen(item, 'EXPENSE_BILL');
      const chaOpen = isEntryOpen(item, 'EXPENSE_CHA_REIMB');

      if ((item.scope === 'BILL_ONLY' || item.scope === 'BILL_AND_CHA') && billOpen) {
        nextEdits.EXPENSE_BILL.voucherDate = nextDate;
      }

      if (item.scope === 'BILL_AND_CHA' && item.linkBillAndCha && chaOpen) {
        const effectiveBillDate = billOpen ? nextDate : getEffectiveBillDateForCha(item);
        if (effectiveBillDate && effectiveBillDate > nextDate) {
          skippedChaCount += 1;
        } else {
          nextEdits.EXPENSE_CHA_REIMB.voucherDate = nextDate;
        }
      } else if (item.scope === 'CHA_ONLY' && chaOpen) {
        const effectiveBillDate = getEffectiveBillDateForCha(item);
        if (effectiveBillDate && effectiveBillDate > nextDate) {
          skippedChaCount += 1;
        } else {
          nextEdits.EXPENSE_CHA_REIMB.voucherDate = nextDate;
        }
      }

      return {
        ...item,
        edits: nextEdits,
        safety: clearedSafety,
      };
    });

    setItemStates(nextStates);

    if (skippedChaCount > 0) {
      const noun = skippedChaCount === 1 ? 'entry' : 'entries';
      setBatchDateNote(
        `Skipped ${skippedChaCount} CHA ${noun}: date before Expense Bill date`,
      );
    } else {
      setBatchDateNote(null);
    }
  };

  const handleRunSingleSafetyCheck = async (index: number, kind: ExpenseEntryKind) => {
    const item = itemStates[index];
    if (!item || !canPushPerm || isBusy || !item.previews) return;
    const reqSeq = loadSeqRef.current;
    const safetySeq = safetySeqRef.current;
    setCheckingSafety(true);
    try {
      const dropAlloc =
        kind === 'EXPENSE_CHA_REIMB' && hasUnpushedEarlierChaMember(index, itemStates);
      const report = await tallyService.runExpenseSafetyCheck(
        buildItemPushRequest(item, kind, dropAlloc),
      );
      if (reqSeq !== loadSeqRef.current || safetySeq !== safetySeqRef.current) return;
      updateItemById(item.expenseInvoiceId, (prev) => ({
        ...prev,
        safety: {
          ...prev.safety,
          [kind]: report,
        },
      }));
      if (
        report.booksPeriodVerified &&
        hasOfflinePreviewState(kind === 'EXPENSE_BILL' ? item.previews?.bill : item.previews?.cha)
      ) {
        try {
          const freshPreviews = await tallyService.previewExpenseVouchers(item.expenseInvoiceId);
          if (reqSeq !== loadSeqRef.current || safetySeq !== safetySeqRef.current) return;
          updateItemById(item.expenseInvoiceId, (prev) => ({
            ...prev,
            previews: freshPreviews,
          }));
        } catch {
          // best-effort silent refresh
        }
      }
    } catch (err) {
      if (reqSeq !== loadSeqRef.current || safetySeq !== safetySeqRef.current) return;
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetectedRef.current?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      if (reqSeq === loadSeqRef.current) {
        setCheckingSafety(false);
      }
    }
  };

  const handleRunAllSafetyChecks = async () => {
    if (!canPushPerm || isBusy || hasDuplicates) return;
    const snapshot = itemStates;
    const reqSeq = loadSeqRef.current;
    const safetySeq = safetySeqRef.current;
    setCheckingSafety(true);
    try {
      for (let i = 0; i < snapshot.length; i += 1) {
        const item = snapshot[i];
        if (!item || !item.included || isItemFinished(item) || !item.previews) continue;
        const checkKind = getCheckableEntryKind(item.scope);
        const dropAlloc =
          checkKind === 'EXPENSE_CHA_REIMB' && hasUnpushedEarlierChaMember(i, snapshot);
        const report = await tallyService.runExpenseSafetyCheck(
          buildItemPushRequest(item, checkKind, dropAlloc),
        );
        if (reqSeq !== loadSeqRef.current || safetySeq !== safetySeqRef.current) return;
        updateItemById(item.expenseInvoiceId, (prev) => ({
          ...prev,
          safety: {
            ...prev.safety,
            [checkKind]: report,
          },
        }));
        if (
          report.booksPeriodVerified &&
          hasOfflinePreviewState(
            checkKind === 'EXPENSE_BILL' ? item.previews?.bill : item.previews?.cha,
          )
        ) {
          try {
            const freshPreviews = await tallyService.previewExpenseVouchers(item.expenseInvoiceId);
            if (reqSeq !== loadSeqRef.current || safetySeq !== safetySeqRef.current) return;
            updateItemById(item.expenseInvoiceId, (prev) => ({
              ...prev,
              previews: freshPreviews,
            }));
          } catch {
            // best-effort silent refresh
          }
        }
      }
    } catch (err) {
      if (reqSeq !== loadSeqRef.current || safetySeq !== safetySeqRef.current) return;
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetectedRef.current?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      if (reqSeq === loadSeqRef.current) {
        setCheckingSafety(false);
      }
    }
  };

  const executeBatchRun = async (runMode: BatchRunMode) => {
    if (!canPushPerm || isBusy || includedActionableItems.length === 0 || hasDuplicates) {
      return;
    }

    const reqSeq = loadSeqRef.current;
    safetySeqRef.current += 1;
    stopRequestedRef.current = false;
    setStopRequested(false);
    setConfirmPushOpen(false);
    setIsRunning(true);
    setRunSummaryBanner(null);

    const workingStates = itemStates.map((item) => ({
      ...item,
      safety: { ...item.safety },
      edits: {
        EXPENSE_BILL: { ...item.edits.EXPENSE_BILL },
        EXPENSE_CHA_REIMB: { ...item.edits.EXPENSE_CHA_REIMB },
      },
    }));

    const provisionalChaIds = new Set<string>();
    for (let i = 0; i < workingStates.length; i += 1) {
      const candidate = workingStates[i];
      if (candidate && hasUnpushedEarlierChaMember(i, workingStates)) {
        provisionalChaIds.add(candidate.expenseInvoiceId);
      }
    }

    const failedChaGroupKeys = new Set<string>();

    const commitWorkingState = (idx: number) => {
      if (reqSeq !== loadSeqRef.current) return;
      const updated = workingStates[idx];
      if (!updated) return;
      setItemStates((prev) =>
        prev.map((item, i) => (i === idx ? { ...updated } : item)),
      );
    };

    const markRemainingNotRun = (startIdx: number, reason: string) => {
      for (let j = startIdx; j < workingStates.length; j += 1) {
        const rem = workingStates[j];
        if (!rem || !rem.included || isItemFinished(rem)) continue;
        rem.runStatus = 'NOT_RUN';
        rem.runMessage = reason;
        rem.safety = { EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null };
        commitWorkingState(j);
      }
    };

    try {
      for (let idx = 0; idx < workingStates.length; idx += 1) {
        const item = workingStates[idx];
        if (!item || !item.included || isItemFinished(item) || !item.previews) continue;

        if (stopRequestedRef.current) {
          markRemainingNotRun(idx, 'Stopped before processing.');
          break;
        }

        const groupKey = item.row.chaGroupKey?.trim();
        if (groupKey && failedChaGroupKeys.has(groupKey)) {
          item.runStatus = 'SKIPPED';
          item.runMessage = `Skipped because an earlier invoice sharing CHA ${item.row.chaReimburseInvoiceNo || groupKey} did not finish.`;
          item.safety = { EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null };
          commitWorkingState(idx);
          continue;
        }

        item.runStatus = 'RUNNING';
        item.runMessage = null;
        commitWorkingState(idx);

        const isProvisional = provisionalChaIds.has(item.expenseInvoiceId);

        if (runMode === 'LIVE') {
          try {
            if (item.scope === 'BILL_AND_CHA') {
              const billReq = buildItemPushRequest(item, 'EXPENSE_BILL', false);
              const chaReq = buildItemPushRequest(item, 'EXPENSE_CHA_REIMB', isProvisional);
              const res = await tallyService.pushBothExpenseVouchers(billReq, chaReq);
              if (reqSeq !== loadSeqRef.current) break;

              item.billOutcome = res.bill ?? null;
              item.chaOutcome = res.cha ?? null;
              item.safety.EXPENSE_BILL =
                res.bill?.status === 'PUSHED' ? (res.bill.safetyReport ?? null) : null;
              item.safety.EXPENSE_CHA_REIMB =
                res.cha?.status === 'PUSHED' ? (res.cha.safetyReport ?? null) : null;

              if (res.allSucceeded) {
                item.runStatus = 'PUSHED';
              } else if (res.bill?.status === 'PUSHED') {
                item.runStatus = 'PARTIAL';
              } else {
                const billStatus = res.bill?.status;
                item.runStatus =
                  billStatus === 'BLOCKED' ||
                  billStatus === 'UNKNOWN' ||
                  billStatus === 'INCIDENT' ||
                  billStatus === 'FAILED'
                    ? billStatus
                    : 'FAILED';
              }
              item.runMessage = res.summary || res.cha?.message || res.bill?.message || null;

              const hasBlockingVerify =
                res.bill?.status === 'UNKNOWN' ||
                res.bill?.status === 'INCIDENT' ||
                res.cha?.status === 'UNKNOWN' ||
                res.cha?.status === 'INCIDENT';
              if (hasBlockingVerify) {
                item.included = false;
              }
              commitWorkingState(idx);

              if (item.runStatus !== 'PUSHED' && groupKey) {
                failedChaGroupKeys.add(groupKey);
              }

              if (hasBlockingVerify) {
                const stopStatus =
                  res.bill?.status === 'INCIDENT' || res.cha?.status === 'INCIDENT'
                    ? 'INCIDENT'
                    : 'UNKNOWN';
                markRemainingNotRun(idx + 1, `Stopped after ${stopStatus} push status.`);
                break;
              }
            } else {
              const kind = getCheckableEntryKind(item.scope);
              const req = buildItemPushRequest(
                item,
                kind,
                kind === 'EXPENSE_CHA_REIMB' && isProvisional,
              );
              const res = await tallyService.pushExpenseVoucher(req);
              if (reqSeq !== loadSeqRef.current) break;

              if (kind === 'EXPENSE_BILL') {
                item.billOutcome = res;
              } else {
                item.chaOutcome = res;
              }
              item.safety[kind] = res.status === 'PUSHED' ? (res.safetyReport ?? null) : null;

              item.runStatus =
                res.status === 'PUSHED' ||
                res.status === 'FAILED' ||
                res.status === 'BLOCKED' ||
                res.status === 'UNKNOWN' ||
                res.status === 'INCIDENT'
                  ? res.status
                  : 'FAILED';
              item.runMessage = res.message || null;

              const hasBlockingVerify =
                res.status === 'UNKNOWN' || res.status === 'INCIDENT';
              if (hasBlockingVerify) {
                item.included = false;
              }
              commitWorkingState(idx);

              if (item.runStatus !== 'PUSHED' && groupKey) {
                failedChaGroupKeys.add(groupKey);
              }

              if (hasBlockingVerify) {
                markRemainingNotRun(idx + 1, `Stopped after ${res.status} push status.`);
                break;
              }
            }
          } catch (err) {
            if (reqSeq !== loadSeqRef.current) break;
            if (isWaitingForCompanySwitchError(err)) {
              onCompanySwitchWaitDetectedRef.current?.();
            }
            item.safety = { EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null };
            item.runStatus = 'FAILED';
            item.runMessage = err instanceof Error ? err.message : String(err);
            commitWorkingState(idx);
            if (groupKey) {
              failedChaGroupKeys.add(groupKey);
            }
            markRemainingNotRun(idx + 1, 'Stopped after error.');
            break;
          }
        } else {
          // XML Export mode (Phase 1a)
          let billExportedForPair = false;
          try {
            if (item.scope === 'BILL_AND_CHA') {
              const billRes = await tallyService.exportExpenseVoucherXml(
                buildItemPushRequest(item, 'EXPENSE_BILL', false),
              );
              if (reqSeq !== loadSeqRef.current) break;
              const billFile =
                billRes.fileName || `tally-expense_bill-${item.expenseInvoiceId}.xml`;
              if (billRes.xmlContent) {
                downloadXmlText(billFile, billRes.xmlContent);
              }
              item.safety.EXPENSE_BILL = billRes.safetyReport ?? null;
              billExportedForPair = true;

              const chaRes = await tallyService.exportExpenseVoucherXml(
                buildItemPushRequest(item, 'EXPENSE_CHA_REIMB', isProvisional),
              );
              if (reqSeq !== loadSeqRef.current) break;
              const chaFile =
                chaRes.fileName || `tally-expense_cha_reimb-${item.expenseInvoiceId}.xml`;
              if (chaRes.xmlContent) {
                downloadXmlText(chaFile, chaRes.xmlContent);
              }
              item.safety.EXPENSE_CHA_REIMB = chaRes.safetyReport ?? null;
              item.runStatus = 'EXPORTED';
              item.runMessage = `Exported ${billFile}, ${chaFile}`;
              commitWorkingState(idx);
            } else {
              const kind = getCheckableEntryKind(item.scope);
              const res = await tallyService.exportExpenseVoucherXml(
                buildItemPushRequest(item, kind, kind === 'EXPENSE_CHA_REIMB' && isProvisional),
              );
              if (reqSeq !== loadSeqRef.current) break;
              const fileName =
                res.fileName || `tally-${kind.toLowerCase()}-${item.expenseInvoiceId}.xml`;
              if (res.xmlContent) {
                downloadXmlText(fileName, res.xmlContent);
              }
              item.safety[kind] = res.safetyReport ?? null;
              item.runStatus = 'EXPORTED';
              item.runMessage = `Exported ${fileName}`;
              commitWorkingState(idx);
            }
          } catch (err) {
            if (reqSeq !== loadSeqRef.current) break;
            const isCompanyWait = isWaitingForCompanySwitchError(err);
            if (isCompanyWait) {
              onCompanySwitchWaitDetectedRef.current?.();
            }
            if (!billExportedForPair) {
              item.safety = { EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null };
            } else {
              item.safety.EXPENSE_CHA_REIMB = null;
            }
            item.runStatus = billExportedForPair ? 'PARTIAL' : 'FAILED';
            item.runMessage = err instanceof Error ? err.message : String(err);
            commitWorkingState(idx);
            if (groupKey) {
              failedChaGroupKeys.add(groupKey);
            }
            markRemainingNotRun(
              idx + 1,
              isCompanyWait
                ? 'Stopped while waiting for Tally company switch.'
                : 'Stopped after error.',
            );
            break;
          }
        }
      }
    } finally {
      // Always release the run lock and refresh the queue: vouchers may already be in Tally even
      // if this run was superseded by a reload or an unexpected error escaped the loop.
      if (reqSeq === loadSeqRef.current) {
        setIsRunning(false);
        setStopRequested(false);
        stopRequestedRef.current = false;

        const banner = buildRunSummaryBanner(workingStates, runMode);
        setRunSummaryBanner(banner);
        if (banner.variant === 'success') {
          toast.success(`${banner.title}: ${banner.description}`);
        } else if (banner.variant === 'warning') {
          toast.warning(`${banner.title}: ${banner.description}`);
        } else {
          toast.error(`${banner.title}: ${banner.description}`);
        }
      }

      onMutatedRef.current?.();
    }
  };
  const handleRetryFailed = async () => {
    if (isBusy || loading) return;
    const retryableItems = itemStates.filter(isItemRetryable);
    if (retryableItems.length === 0) return;

    const reqSeq = loadSeqRef.current;
    safetySeqRef.current += 1;
    setRetrying(true);
    setRunSummaryBanner(null);

    try {
      const refreshedById = new Map<string, BatchItemState>();
      await Promise.all(
        retryableItems.map(async (item) => {
          try {
            const freshPreviews = await tallyService.previewExpenseVouchers(item.expenseInvoiceId);
            const freshBillLog = findRelevantExpenseLog(freshPreviews.logs, 'EXPENSE_BILL');
            const freshChaLog = findRelevantExpenseLog(freshPreviews.logs, 'EXPENSE_CHA_REIMB');
            const syntheticRow: TallyExpenseQueueRow = {
              ...item.row,
              eligible: Boolean(freshPreviews.eligible),
              needsMapping: Boolean(freshPreviews.needsMapping),
              mappingIssues: freshPreviews.mappingIssues ?? [],
              ineligibleReason: freshPreviews.ineligibleReason ?? '',
              isPaidByClearingAgent: Boolean(freshPreviews.isPaidByClearingAgent),
              billStatus: freshBillLog?.status ?? '',
              billVoucherNumber: freshBillLog?.tallyVoucherNumber ?? '',
              billLogId: freshBillLog?.id ?? '',
              chaStatus: freshChaLog?.status ?? '',
              chaVoucherNumber: freshChaLog?.tallyVoucherNumber ?? '',
              chaLogId: freshChaLog?.id ?? '',
            };
            const availableScopes = getAvailableBatchScopes(syntheticRow, mode);
            const nextScope: Exclude<BatchPushScope, 'NONE'> = availableScopes.includes(item.scope)
              ? item.scope
              : (availableScopes[0] ?? item.scope);
            const loadError =
              availableScopes.length === 0
                ? resolvePreviewLoadError(freshPreviews, nextScope) ||
                  'No retryable vouchers remain for this invoice.'
                : resolvePreviewLoadError(freshPreviews, nextScope);

            refreshedById.set(item.expenseInvoiceId, {
              ...item,
              row: syntheticRow,
              scope: nextScope,
              previews: freshPreviews,
              loadError,
              included: availableScopes.length > 0 && !loadError,
              edits: {
                EXPENSE_BILL: editsFromVoucherPreview(freshPreviews.bill),
                EXPENSE_CHA_REIMB: editsFromVoucherPreview(freshPreviews.cha),
              },
              safety: {
                EXPENSE_BILL: null,
                EXPENSE_CHA_REIMB: null,
              },
              runStatus: 'IDLE',
              runMessage: null,
              billOutcome: null,
              chaOutcome: null,
            });
          } catch (err) {
            if (isWaitingForCompanySwitchError(err)) {
              onCompanySwitchWaitDetectedRef.current?.();
            }
            refreshedById.set(item.expenseInvoiceId, {
              ...item,
              loadError: err instanceof Error ? err.message : String(err),
              included: false,
              safety: { EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null },
              runStatus: 'IDLE',
              runMessage: null,
            });
          }
        }),
      );

      if (reqSeq !== loadSeqRef.current) return;

      setItemStates((prev) =>
        prev.map((item) => refreshedById.get(item.expenseInvoiceId) ?? item),
      );
      const updatedActive = refreshedById.get(activeItemId);
      if (updatedActive) {
        setActiveTab(
          updatedActive.scope === 'CHA_ONLY' ? 'EXPENSE_CHA_REIMB' : 'EXPENSE_BILL',
        );
      }
    } finally {
      if (reqSeq === loadSeqRef.current) {
        setRetrying(false);
      }
    }
  };

  const allIncludedIdle =
    includedActionableItems.length > 0 &&
    includedActionableItems.every((item) => item.runStatus === 'IDLE');

  const allIncludedHaveVoucherDate =
    includedActionableItems.length > 0 &&
    includedActionableItems.every((item) => {
      const billOk =
        item.scope === 'CHA_ONLY' ||
        !isEntryOpen(item, 'EXPENSE_BILL') ||
        item.edits.EXPENSE_BILL.voucherDate.trim().length > 0;
      const chaOk =
        item.scope === 'BILL_ONLY' ||
        !isEntryOpen(item, 'EXPENSE_CHA_REIMB') ||
        item.edits.EXPENSE_CHA_REIMB.voucherDate.trim().length > 0;
      return billOk && chaOk;
    });

  const allIncludedSafetyPassed =
    includedActionableItems.length > 0 &&
    includedActionableItems.every((item) => {
      const checkKind = getCheckableEntryKind(item.scope);
      return item.safety[checkKind]?.canPush === true;
    });

  const allIncludedXmlAllowed =
    includedActionableItems.length > 0 &&
    includedActionableItems.every((item) => {
      const checkKind = getCheckableEntryKind(item.scope);
      const report = item.safety[checkKind];
      return report ? report.canExportXml : true;
    });

  const canRunSafetyAll =
    canPushPerm &&
    !loading &&
    !isBusy &&
    allIncludedIdle &&
    !hasDuplicates;

  const canPushBatch =
    canPushPerm &&
    livePushEnabled &&
    !loading &&
    !isBusy &&
    allIncludedIdle &&
    allIncludedHaveVoucherDate &&
    !hasDuplicates &&
    allIncludedSafetyPassed;

  const canExportBatch =
    canPushPerm &&
    !livePushEnabled &&
    !loading &&
    !isBusy &&
    allIncludedIdle &&
    allIncludedHaveVoucherDate &&
    !hasDuplicates &&
    allIncludedXmlAllowed;

  const hasRetryableItems = itemStates.some(isItemRetryable);

  const confirmVoucherCount = countBatchVouchers(
    includedActionableItems.map((item) => ({ scope: item.scope })),
  );
  const confirmNetTotal = includedActionableItems.reduce(
    (sum, item) => sum + item.row.netPayableInr,
    0,
  );
  const targetCompanyName = effectiveSettings?.tallyCompanyName || '(Not configured)';

  const handleDialogOpenChange = (nextOpen: boolean) => {
    if (!nextOpen && isRunning) return;
    onOpenChange(nextOpen);
  };

  const renderActiveEditor = (item: BatchItemState, kind: ExpenseEntryKind) => {
    const preview = kind === 'EXPENSE_BILL' ? item.previews?.bill ?? null : item.previews?.cha ?? null;
    const errorText =
      kind === 'EXPENSE_BILL' ? item.previews?.billError ?? '' : item.previews?.chaError ?? '';
    const autoReasonText =
      preview?.autoRefReason ||
      (kind === 'EXPENSE_BILL'
        ? item.previews?.partyRefAutoReason
        : item.previews?.chaRefAutoReason) ||
      '';
    const isKindLocked = isBusy || !isEntryOpen(item, kind);
    const isBillPushed =
      item.billOutcome?.status === 'PUSHED' ||
      findRelevantExpenseLog(item.previews?.logs, 'EXPENSE_BILL')?.status === 'PUSHED' ||
      findRelevantExpenseLog(item.previews?.logs, 'EXPENSE_BILL')?.status === 'MANUAL_DONE';

    const hideChaSafety =
      item.scope === 'BILL_AND_CHA' && kind === 'EXPENSE_CHA_REIMB' && !isBillPushed;
    const isProvisional =
      kind === 'EXPENSE_CHA_REIMB' && hasUnpushedEarlierChaMember(activeIndex, itemStates);
    const duplicateKey = `${item.expenseInvoiceId}::${kind}`;
    const voucherNumberError = duplicateEntryKeys.has(duplicateKey)
      ? 'Duplicate voucher number in this batch'
      : undefined;

    return (
      <TallyExpenseVoucherEditor
        kind={kind}
        preview={preview}
        errorText={errorText}
        fieldEdits={item.edits[kind]}
        safetyReport={item.safety[kind]}
        autoReasonText={autoReasonText}
        canPushPerm={canPushPerm}
        isKindLocked={isKindLocked}
        checkingSafety={isBusy}
        hideSafetyCheckButton={hideChaSafety}
        safetyPanelNote={hideChaSafety ? CHA_DEFERRED_SAFETY_NOTE : undefined}
        idPrefix={`batch-${item.expenseInvoiceId}`}
        refTypeLocked={isProvisional}
        refTypeLockedNote={isProvisional ? PROVISIONAL_CHA_REF_NOTE : undefined}
        fieldErrors={voucherNumberError ? { voucherNumber: voucherNumberError } : undefined}
        onUpdateField={(k, field, value) =>
          handleUpdateField(item.expenseInvoiceId, k, field, value)
        }
        onUpdateAllocationRefType={(k, ledger, refNo, orig, next) =>
          handleUpdateAllocationRefType(item.expenseInvoiceId, k, ledger, refNo, orig, next)
        }
        onResetToDefault={(k) => handleResetToDefault(item.expenseInvoiceId, k)}
        onRunSafetyCheck={() => void handleRunSingleSafetyCheck(activeIndex, kind)}
      />
    );
  };

  return (
    <>
      <Dialog open={open} onOpenChange={handleDialogOpenChange}>
        <DialogContent
          className={cn(
            'max-w-6xl',
            isRunning &&
              '[&>button:last-child]:pointer-events-none [&>button:last-child]:opacity-40',
          )}
          onEscapeKeyDown={(e) => {
            if (isRunning) e.preventDefault();
          }}
          onPointerDownOutside={(e) => {
            if (isRunning) e.preventDefault();
          }}
          onInteractOutside={(e) => {
            if (isRunning) e.preventDefault();
          }}
        >
          <DialogHeader>
            <DialogTitle className="flex flex-wrap items-center gap-2">
              <span>Batch Expense Voucher Preview</span>
              {shipment && (
                <Badge variant="outline" className="font-mono text-xs">
                  {shipment.shipmentInvoiceNo || shipment.shipmentId}
                </Badge>
              )}
              <Badge variant={livePushEnabled ? 'success' : 'secondary'}>
                {livePushEnabled ? 'Live Push Enabled (Phase 1b)' : 'XML Export Mode (Phase 1a)'}
              </Badge>
            </DialogTitle>
            <DialogDescription>
              Review each selected expense invoice 1:1, apply shared voucher dates, run pre-flight
              safety checks, and push or export sequentially in order.
            </DialogDescription>
          </DialogHeader>

          {loading ? (
            <LoadingState label="Loading batch expense voucher previews..." />
          ) : (
            <div className="space-y-4">
              {!livePushEnabled && (
                <StatusBanner
                  variant="info"
                  title="Phase 1a: Live Push Disabled"
                  description="Export Selected XMLs sequentially for offline import into Tally Prime, or enable Live Push in Tally Settings."
                />
              )}

              {runSummaryBanner && (
                <StatusBanner
                  variant={runSummaryBanner.variant}
                  title={runSummaryBanner.title}
                  description={runSummaryBanner.description}
                />
              )}

              {hasDuplicates && (
                <StatusBanner
                  variant="destructive"
                  title="Duplicate voucher number in this batch"
                  description="Two or more included entries share the same manual voucher number. Update or un-include one before running checks, exporting, or pushing."
                />
              )}

              {/* Batch Date Toolbar */}
              <div className="flex flex-wrap items-end justify-between gap-3 rounded-md border border-border bg-muted/20 p-3">
                <div className="flex flex-wrap items-end gap-2">
                  <div className="space-y-1">
                    <Label htmlFor="batch-voucher-date-input" className="text-xs">
                      Batch Voucher Date
                    </Label>
                    <Input
                      id="batch-voucher-date-input"
                      aria-label="Batch voucher date"
                      type="date"
                      value={batchDate}
                      onChange={(e) => setBatchDate(e.target.value)}
                      disabled={isBusy || !canPushPerm}
                      className="h-8 w-44 text-xs"
                    />
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!batchDate.trim() || isBusy || !canPushPerm}
                    onClick={handleApplyDateToAll}
                    className="h-8 text-xs"
                  >
                    Apply Date to All
                  </Button>
                </div>

                <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                  <span>
                    {includedActionableItems.length} of {itemStates.length} invoice(s) queued •{' '}
                    {confirmVoucherCount} voucher(s) • Net ₹{formatWholeINR(confirmNetTotal)}
                  </span>
                </div>
              </div>

              {batchDateNote && (
                <StatusBanner variant="warning" title={batchDateNote} />
              )}

              {/* Split Pane: Left Invoice List + Right Active Editor */}
              <div className="grid gap-4 lg:grid-cols-[320px_minmax(0,1fr)]">
                {/* Left List */}
                <div
                  role="region"
                  aria-label="Batch queue"
                  className="space-y-2 rounded-md border border-border bg-card p-2"
                >
                  <div className="px-2 py-1 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                    Batch Queue ({itemStates.length})
                  </div>
                  <div className="max-h-[460px] space-y-1.5 overflow-y-auto pr-1">
                    {itemStates.map((item) => {
                      const isActive = activeItem?.expenseInvoiceId === item.expenseInvoiceId;
                      const checkKind = getCheckableEntryKind(item.scope);
                      const safetyMeta = getSafetyBadgeMeta(
                        item.safety[checkKind],
                        livePushEnabled,
                      );
                      const runMeta =
                        item.runStatus !== 'IDLE' ? RUN_STATUS_META[item.runStatus] : null;
                      const showSinglePreviewLink =
                        itemHasBlockingVerifyOutcome(item) && Boolean(onOpenSinglePreview);

                      return (
                        <div
                          key={item.expenseInvoiceId}
                          className={cn(
                            'rounded-md border p-2.5 transition-colors',
                            isActive
                              ? 'border-primary bg-primary/5'
                              : 'border-border bg-background hover:bg-muted/30',
                          )}
                        >
                          <div className="flex items-start gap-2">
                            <input
                              type="checkbox"
                              aria-label={`Include ${item.row.invoiceNo || item.expenseInvoiceId}`}
                              checked={item.included}
                              disabled={
                                !canPushPerm ||
                                isBusy ||
                                Boolean(item.loadError) ||
                                isItemFinished(item) ||
                                itemHasBlockingVerifyOutcome(item)
                              }
                              onChange={(e) =>
                                handleToggleInclude(item.expenseInvoiceId, e.target.checked)
                              }
                              className="mt-1 h-4 w-4 shrink-0 rounded border-input accent-primary"
                            />
                            <button
                              type="button"
                              onClick={() => selectItem(item)}
                              className="min-w-0 flex-1 text-left"
                            >
                              <div className="truncate text-xs font-semibold text-foreground">
                                {item.row.invoiceNo || item.expenseInvoiceId}
                              </div>
                              <div className="truncate text-[11px] text-muted-foreground">
                                {item.row.serviceProviderName || '—'} · ₹
                                {formatWholeINR(item.row.netPayableInr)}
                              </div>
                              <div className="mt-1.5 flex flex-wrap items-center gap-1">
                                <Badge variant="secondary" className="px-1.5 py-0 text-[10px]">
                                  {SCOPE_LABELS[item.scope]}
                                </Badge>
                                {safetyMeta && item.runStatus === 'IDLE' && (
                                  <Badge
                                    variant={safetyMeta.variant}
                                    className="px-1.5 py-0 text-[10px]"
                                  >
                                    {safetyMeta.label}
                                  </Badge>
                                )}
                                {runMeta && (
                                  <Badge
                                    variant={runMeta.variant}
                                    className="px-1.5 py-0 text-[10px]"
                                  >
                                    {runMeta.label}
                                  </Badge>
                                )}
                              </div>
                              {item.loadError && (
                                <div className="mt-1 text-[11px] text-destructive">
                                  {item.loadError}
                                </div>
                              )}
                              {item.runMessage && item.runStatus !== 'IDLE' && (
                                <div className="mt-1 break-words text-[11px] text-muted-foreground">
                                  {item.runMessage}
                                </div>
                              )}
                            </button>
                          </div>
                          {showSinglePreviewLink && (
                            <div className="mt-1.5 pl-6">
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                onClick={() => onOpenSinglePreview?.(item.expenseInvoiceId)}
                                className="h-6 gap-1 px-2 text-[11px]"
                              >
                                <ExternalLink className="h-3 w-3" />
                                Open Single Preview
                              </Button>
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                </div>

                {/* Right Active Invoice Editor */}
                <div className="min-w-0 space-y-3">
                  {!activeItem ? (
                    <StatusBanner
                      variant="info"
                      title="No invoice selected"
                      description="Select an invoice from the queue on the left to review its voucher preview."
                    />
                  ) : activeItem.loadError && !activeItem.previews ? (
                    <StatusBanner
                      variant="destructive"
                      title={`Failed to load preview for ${activeItem.row.invoiceNo || activeItem.expenseInvoiceId}`}
                      description={activeItem.loadError}
                    />
                  ) : activeItem.previews ? (
                    <>
                      <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/20 px-3 py-2">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-semibold">
                            {activeItem.row.invoiceNo || activeItem.expenseInvoiceId}
                          </span>
                          <Badge variant="outline">{SCOPE_LABELS[activeItem.scope]}</Badge>
                          {activeItem.row.isPaidByClearingAgent &&
                            activeItem.row.chaReimburseInvoiceNo && (
                              <Badge variant="secondary" className="text-[11px]">
                                CHA {activeItem.row.chaReimburseInvoiceNo}
                              </Badge>
                            )}
                        </div>
                        {activeItem.runStatus !== 'IDLE' && (
                          <Badge variant={RUN_STATUS_META[activeItem.runStatus].variant}>
                            {RUN_STATUS_META[activeItem.runStatus].label}
                          </Badge>
                        )}
                      </div>

                      {activeItem.billOutcome && (
                        <StatusBanner
                          variant={outcomeBannerVariant(activeItem.billOutcome.status)}
                          title={`Expense Bill: ${activeItem.billOutcome.status}`}
                          description={activeItem.billOutcome.message}
                        />
                      )}

                      {activeItem.chaOutcome && (
                        <StatusBanner
                          variant={outcomeBannerVariant(activeItem.chaOutcome.status)}
                          title={`CHA Reimbursement: ${activeItem.chaOutcome.status}`}
                          description={activeItem.chaOutcome.message}
                        />
                      )}

                      {activeItem.scope === 'BILL_AND_CHA' ? (
                        <Tabs
                          value={activeTab}
                          onValueChange={(val) =>
                            setActiveTab(
                              val === 'EXPENSE_CHA_REIMB' ? 'EXPENSE_CHA_REIMB' : 'EXPENSE_BILL',
                            )
                          }
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <TabsList>
                              <TabsTrigger value="EXPENSE_BILL">
                                1. Expense Bill (
                                {activeItem.previews.bill?.voucherType || 'Expenses Journal'})
                              </TabsTrigger>
                              <TabsTrigger value="EXPENSE_CHA_REIMB">
                                2. CHA Reimbursement (
                                {activeItem.previews.cha?.voucherType || 'Expenses Journal'})
                              </TabsTrigger>
                            </TabsList>

                            <label
                              htmlFor={`batch-link-${activeItem.expenseInvoiceId}`}
                              className="flex cursor-pointer items-center gap-1.5 text-xs font-medium text-foreground"
                            >
                              <Switch
                                id={`batch-link-${activeItem.expenseInvoiceId}`}
                                checked={activeItem.linkBillAndCha}
                                disabled={isBusy}
                                onCheckedChange={(checked) =>
                                  handleLinkToggleChange(activeItem.expenseInvoiceId, checked)
                                }
                              />
                              <Link2 className="h-3.5 w-3.5 text-muted-foreground" />
                              <span>Link Bill + CHA date &amp; narration</span>
                            </label>
                          </div>

                          <TabsContent value="EXPENSE_BILL">
                            {renderActiveEditor(activeItem, 'EXPENSE_BILL')}
                          </TabsContent>
                          <TabsContent value="EXPENSE_CHA_REIMB">
                            {renderActiveEditor(activeItem, 'EXPENSE_CHA_REIMB')}
                          </TabsContent>
                        </Tabs>
                      ) : activeItem.scope === 'CHA_ONLY' ? (
                        renderActiveEditor(activeItem, 'EXPENSE_CHA_REIMB')
                      ) : (
                        renderActiveEditor(activeItem, 'EXPENSE_BILL')
                      )}
                    </>
                  ) : null}
                </div>
              </div>
            </div>
          )}

          <DialogFooter className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
            <div className="text-[11px] text-muted-foreground">
              {!canPushPerm
                ? 'Read-only access: tally.push permission is required.'
                : isRunning
                  ? 'Processing batch sequentially...'
                  : !livePushEnabled
                    ? 'Phase 1a: Export XMLs sequentially for offline Tally import.'
                    : !allIncludedSafetyPassed
                      ? 'Run Safety Checks (All) so every included invoice passes before pushing.'
                      : 'All included invoices passed pre-flight safety checks.'}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {isRunning && (
                <Button
                  type="button"
                  variant="destructive"
                  disabled={stopRequested}
                  onClick={() => {
                    stopRequestedRef.current = true;
                    setStopRequested(true);
                  }}
                  className="gap-1.5"
                >
                  <Square className="h-3.5 w-3.5" />
                  Stop after current
                </Button>
              )}

              {!isRunning && hasRetryableItems && (
                <Button
                  type="button"
                  variant="outline"
                  disabled={retrying || loading}
                  onClick={() => void handleRetryFailed()}
                  className="gap-1.5"
                >
                  {retrying ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <RotateCcw className="h-4 w-4" />
                  )}
                  Retry Failed
                </Button>
              )}

              <Button
                type="button"
                variant="outline"
                disabled={isRunning}
                onClick={() => onOpenChange(false)}
              >
                Close
              </Button>

              <Button
                type="button"
                variant="secondary"
                disabled={!canRunSafetyAll}
                onClick={() => void handleRunAllSafetyChecks()}
                className="gap-1.5"
              >
                {checkingSafety ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <ShieldCheck className="h-4 w-4" />
                )}
                Run Safety Checks (All)
              </Button>

              {!livePushEnabled ? (
                <Button
                  type="button"
                  disabled={!canExportBatch}
                  onClick={() => void executeBatchRun('XML')}
                  className="gap-1.5"
                >
                  {isRunning ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <Download className="h-4 w-4" />
                  )}
                  Export Selected XMLs
                </Button>
              ) : (
                <Button
                  type="button"
                  disabled={!canPushBatch}
                  onClick={() => setConfirmPushOpen(true)}
                  className="gap-1.5"
                >
                  {isRunning ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <Send className="h-4 w-4" />
                  )}
                  Push to Tally
                </Button>
              )}
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={confirmPushOpen} onOpenChange={setConfirmPushOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <AlertTriangle className="h-4 w-4 text-warning" />
              Confirm Batch Tally Push
            </DialogTitle>
            <DialogDescription>
              Push {confirmVoucherCount} voucher(s) for {includedActionableItems.length}{' '}
              invoice(s), Net ₹{formatWholeINR(confirmNetTotal)}, to Tally company &quot;
              {targetCompanyName}&quot;?
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setConfirmPushOpen(false)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              onClick={() => void executeBatchRun('LIVE')}
              className="gap-1.5"
            >
              <CheckCircle2 className="h-4 w-4" />
              Push
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
