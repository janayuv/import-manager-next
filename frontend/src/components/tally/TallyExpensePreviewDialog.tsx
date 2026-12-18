import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  Info,
  Link2,
  Loader2,
  RotateCcw,
  Send,
  ShieldCheck,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  downloadXmlText,
  findRelevantExpenseLog,
  formatWholeINR,
  outcomeBannerVariant,
  type ExpenseEntryKind,
} from '@/components/tally/tally-expense-helpers';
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { LoadingState, StatusBanner } from '@/components/ui/state-view';
import { Switch } from '@/components/ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Textarea } from '@/components/ui/textarea';
import { useAuth } from '@/contexts/AuthContext';
import {
  LOCKED_LOG_STATUSES,
  tallyService,
  type TallyDriftDiff,
  type TallyExpenseBillAllocOverride,
  type TallyExpenseLog,
  type TallyExpensePreviews,
  type TallyExpensePushRequest,
  type TallyPushResult,
  type TallySafetyReport,
  type TallySettings,
  type TallyVoucherPreview,
} from '@/services/tally-service';

interface EditableExpenseVoucherFields {
  voucherDate: string;
  voucherNumber: string;
  primaryRefNo: string;
  narration: string;
  allocOverrides: Record<string, TallyExpenseBillAllocOverride>;
}

function emptyEdits(): EditableExpenseVoucherFields {
  return {
    voucherDate: '',
    voucherNumber: '',
    primaryRefNo: '',
    narration: '',
    allocOverrides: {},
  };
}

function editsFromPreview(preview?: TallyVoucherPreview | null): EditableExpenseVoucherFields {
  if (!preview) return emptyEdits();
  return {
    voucherDate: preview.voucherDate || '',
    voucherNumber: preview.voucherNumber || '',
    primaryRefNo: preview.primaryRefNo || '',
    narration: preview.narration || '',
    allocOverrides: {},
  };
}

function allocOverrideKey(ledger: string, refNo: string): string {
  return `${ledger.trim().toLowerCase()}::${refNo.trim().toLowerCase()}`;
}

const CHECK_STATUS_VARIANT: Record<string, BadgeProps['variant']> = {
  PASS: 'success',
  WARN: 'warning',
  BLOCK: 'destructive',
  SKIPPED: 'outline',
};

const PURPOSE_BADGE_VARIANT: Record<string, BadgeProps['variant']> = {
  NEW: 'secondary',
  SETTLE: 'info',
  ADD: 'warning',
};

export interface TallyExpensePreviewDialogProps {
  expenseInvoiceId: string | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  settings?: TallySettings | null;
  driftDiffs?: TallyDriftDiff[];
  onMutated?: () => void;
  onCompanySwitchWaitDetected?: () => void;
}

export function TallyExpensePreviewDialog({
  expenseInvoiceId,
  open,
  onOpenChange,
  settings = null,
  driftDiffs = [],
  onMutated,
  onCompanySwitchWaitDetected,
}: TallyExpensePreviewDialogProps) {
  const { hasPermission } = useAuth();
  const canPushPerm = hasPermission('tally.push');

  const [loading, setLoading] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [previews, setPreviews] = React.useState<TallyExpensePreviews | null>(null);
  const [localSettings, setLocalSettings] = React.useState<TallySettings | null>(settings);
  const [activeTab, setActiveTab] = React.useState<ExpenseEntryKind>('EXPENSE_BILL');
  const [linkBillAndCha, setLinkBillAndCha] = React.useState(true);

  const [edits, setEdits] = React.useState<Record<ExpenseEntryKind, EditableExpenseVoucherFields>>({
    EXPENSE_BILL: emptyEdits(),
    EXPENSE_CHA_REIMB: emptyEdits(),
  });
  const [safetyReports, setSafetyReports] = React.useState<
    Record<ExpenseEntryKind, TallySafetyReport | null>
  >({
    EXPENSE_BILL: null,
    EXPENSE_CHA_REIMB: null,
  });

  const [checkingSafety, setCheckingSafety] = React.useState(false);
  const [exportingXml, setExportingXml] = React.useState(false);
  const [exportingBoth, setExportingBoth] = React.useState(false);
  const [pushingSingle, setPushingSingle] = React.useState(false);
  const [pushingBoth, setPushingBoth] = React.useState(false);
  const [verifyingLogId, setVerifyingLogId] = React.useState<string | null>(null);

  const [xmlNotice, setXmlNotice] = React.useState<{
    title: string;
    description: string;
  } | null>(null);

  const [pushOutcomes, setPushOutcomes] = React.useState<
    Record<ExpenseEntryKind, TallyPushResult | null>
  >({
    EXPENSE_BILL: null,
    EXPENSE_CHA_REIMB: null,
  });
  const [bothSummary, setBothSummary] = React.useState<string | null>(null);

  const [resetTarget, setResetTarget] = React.useState<TallyExpenseLog | null>(null);
  const [resetReason, setResetReason] = React.useState('');
  const [resettingLock, setResettingLock] = React.useState(false);

  const [manualDoneKind, setManualDoneKind] = React.useState<ExpenseEntryKind | null>(null);
  const [manualVoucherNumber, setManualVoucherNumber] = React.useState('');
  const [manualVoucherDate, setManualVoucherDate] = React.useState('');
  const [manualNote, setManualNote] = React.useState('');
  const [markingManualDone, setMarkingManualDone] = React.useState(false);

  const [undoManualTarget, setUndoManualTarget] = React.useState<TallyExpenseLog | null>(null);
  const [undoManualReason, setUndoManualReason] = React.useState('');
  const [undoingManual, setUndoingManual] = React.useState(false);

  const loadSeqRef = React.useRef(0);
  const settingsRef = React.useRef(settings);
  settingsRef.current = settings;
  const onCompanySwitchWaitDetectedRef = React.useRef(onCompanySwitchWaitDetected);
  onCompanySwitchWaitDetectedRef.current = onCompanySwitchWaitDetected;

  React.useEffect(() => {
    if (settings) {
      setLocalSettings(settings);
    }
  }, [settings]);

  const loadPreviews = React.useCallback(
    async (preserveEdits = false) => {
      if (!expenseInvoiceId) return;
      const reqSeq = ++loadSeqRef.current;
      setLoading(true);
      setLoadError(null);
      try {
        const currentSettings = settingsRef.current;
        const [prevRes, loadedSettings] = await Promise.all([
          tallyService.previewExpenseVouchers(expenseInvoiceId),
          currentSettings ? Promise.resolve(currentSettings) : tallyService.getSettings(),
        ]);
        if (reqSeq !== loadSeqRef.current) return;
        setPreviews(prevRes);
        setLocalSettings(loadedSettings);
        if (!preserveEdits) {
          setEdits({
            EXPENSE_BILL: editsFromPreview(prevRes.bill),
            EXPENSE_CHA_REIMB: editsFromPreview(prevRes.cha),
          });
        }
      } catch (err) {
        if (reqSeq !== loadSeqRef.current) return;
        if (isWaitingForCompanySwitchError(err)) {
          onCompanySwitchWaitDetectedRef.current?.();
        }
        setLoadError(err instanceof Error ? err.message : String(err));
      } finally {
        if (reqSeq === loadSeqRef.current) {
          setLoading(false);
        }
      }
    },
    [expenseInvoiceId],
  );

  React.useEffect(() => {
    if (!open || !expenseInvoiceId) return;
    setActiveTab('EXPENSE_BILL');
    setLinkBillAndCha(true);
    setSafetyReports({ EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null });
    setXmlNotice(null);
    setPushOutcomes({ EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null });
    setBothSummary(null);
    setResetTarget(null);
    setResetReason('');
    setManualDoneKind(null);
    setManualVoucherNumber('');
    setManualVoucherDate('');
    setManualNote('');
    setUndoManualTarget(null);
    setUndoManualReason('');
    void loadPreviews(false);
  }, [loadPreviews, open, expenseInvoiceId]);

  const effectiveSettings = localSettings ?? settings;
  const livePushEnabled = Boolean(effectiveSettings?.livePushEnabled);

  const billLog = React.useMemo(
    () => findRelevantExpenseLog(previews?.logs, 'EXPENSE_BILL'),
    [previews?.logs],
  );
  const chaLog = React.useMemo(
    () => findRelevantExpenseLog(previews?.logs, 'EXPENSE_CHA_REIMB'),
    [previews?.logs],
  );

  const incidentLogs = React.useMemo(
    () =>
      (previews?.logs ?? []).filter(
        (l) => l.status === 'INCIDENT' || (l.alteredCount ?? 0) > 0,
      ),
    [previews?.logs],
  );

  const billBlockedByLog = Boolean(billLog && LOCKED_LOG_STATUSES.has(billLog.status));
  const chaBlockedByLog = Boolean(chaLog && LOCKED_LOG_STATUSES.has(chaLog.status));
  const activeBlockedByLog = activeTab === 'EXPENSE_BILL' ? billBlockedByLog : chaBlockedByLog;

  const activePreview: TallyVoucherPreview | null =
    activeTab === 'EXPENSE_BILL' ? (previews?.bill ?? null) : (previews?.cha ?? null);
  const activeEdits = edits[activeTab];
  const activeSafety = safetyReports[activeTab];

  const handleLinkToggleChange = (checked: boolean) => {
    setLinkBillAndCha(checked);
    if (checked && previews?.isPaidByClearingAgent && !chaBlockedByLog) {
      setEdits((prev) => ({
        ...prev,
        EXPENSE_CHA_REIMB: {
          ...prev.EXPENSE_CHA_REIMB,
          voucherDate: prev.EXPENSE_BILL.voucherDate,
          narration: prev.EXPENSE_BILL.narration,
        },
      }));
      setSafetyReports((prev) => ({
        ...prev,
        EXPENSE_CHA_REIMB: null,
      }));
    }
  };

  const updateField = (
    kind: ExpenseEntryKind,
    field: 'voucherDate' | 'voucherNumber' | 'primaryRefNo' | 'narration',
    value: string,
  ) => {
    const isLinkedField =
      linkBillAndCha &&
      Boolean(previews?.isPaidByClearingAgent) &&
      (field === 'voucherDate' || field === 'narration');

    setEdits((prev) => {
      const next: Record<ExpenseEntryKind, EditableExpenseVoucherFields> = {
        ...prev,
        [kind]: {
          ...prev[kind],
          [field]: value,
        },
      };
      if (isLinkedField) {
        if (kind === 'EXPENSE_BILL' && !chaBlockedByLog) {
          next.EXPENSE_CHA_REIMB = {
            ...next.EXPENSE_CHA_REIMB,
            [field]: value,
          };
        } else if (kind === 'EXPENSE_CHA_REIMB' && !billBlockedByLog) {
          next.EXPENSE_BILL = {
            ...next.EXPENSE_BILL,
            [field]: value,
          };
        }
      }
      return next;
    });

    setSafetyReports((prev) => {
      const next = { ...prev, [kind]: null };
      if (isLinkedField) {
        if (kind === 'EXPENSE_BILL' && !chaBlockedByLog) {
          next.EXPENSE_CHA_REIMB = null;
        } else if (kind === 'EXPENSE_CHA_REIMB' && !billBlockedByLog) {
          next.EXPENSE_BILL = null;
        }
      }
      return next;
    });
  };

  const updateAllocationRefType = (
    kind: ExpenseEntryKind,
    ledger: string,
    refNo: string,
    originalRefType: string,
    nextRefType: string,
  ) => {
    const key = allocOverrideKey(ledger, refNo);
    setEdits((prev) => {
      const nextOverrides = { ...prev[kind].allocOverrides };
      if (nextRefType === originalRefType) {
        delete nextOverrides[key];
      } else {
        nextOverrides[key] = {
          ledger,
          refNo,
          refType: nextRefType,
        };
      }
      return {
        ...prev,
        [kind]: {
          ...prev[kind],
          allocOverrides: nextOverrides,
        },
      };
    });
    setSafetyReports((prev) => ({
      ...prev,
      [kind]: null,
    }));
  };

  const handleResetToDefault = (kind: ExpenseEntryKind) => {
    const source = kind === 'EXPENSE_BILL' ? previews?.bill : previews?.cha;
    const resetEdits = editsFromPreview(source);
    setEdits((prev) => {
      const next = {
        ...prev,
        [kind]: resetEdits,
      };
      if (linkBillAndCha && previews?.isPaidByClearingAgent) {
        if (kind === 'EXPENSE_BILL' && !chaBlockedByLog) {
          next.EXPENSE_CHA_REIMB = {
            ...next.EXPENSE_CHA_REIMB,
            voucherDate: resetEdits.voucherDate,
            narration: resetEdits.narration,
          };
        } else if (kind === 'EXPENSE_CHA_REIMB' && !billBlockedByLog) {
          next.EXPENSE_BILL = {
            ...next.EXPENSE_BILL,
            voucherDate: resetEdits.voucherDate,
            narration: resetEdits.narration,
          };
        }
      }
      return next;
    });
    setSafetyReports((prev) => ({
      ...prev,
      [kind]: null,
    }));
  };

  const buildRequest = (kind: ExpenseEntryKind): TallyExpensePushRequest => {
    const preview = kind === 'EXPENSE_BILL' ? previews?.bill : previews?.cha;
    const current = edits[kind];
    const overrides = Object.values(current.allocOverrides);
    const persistedBillDate =
      billLog && (billLog.status === 'PUSHED' || billLog.status === 'MANUAL_DONE')
        ? billLog.voucherDate
        : '';
    const effectiveBillVoucherDate =
      kind === 'EXPENSE_CHA_REIMB'
        ? persistedBillDate || edits.EXPENSE_BILL.voucherDate.trim()
        : undefined;
    return {
      expenseInvoiceId: expenseInvoiceId ?? '',
      entryKind: kind,
      voucherDate: current.voucherDate.trim(),
      voucherNumber: current.voucherNumber.trim(),
      primaryRefNo: current.primaryRefNo.trim(),
      narration: current.narration.trim(),
      billAllocationOverrides: overrides.length > 0 ? overrides : undefined,
      billVoucherDate: effectiveBillVoucherDate,
      expectedSourceHash: preview?.sourceHash ?? '',
    };
  };

  const handleRunSafetyCheck = async () => {
    if (!canPushPerm || !activePreview) return;
    setCheckingSafety(true);
    try {
      const report = await tallyService.runExpenseSafetyCheck(buildRequest(activeTab));
      setSafetyReports((prev) => ({ ...prev, [activeTab]: report }));
      const label = activeTab === 'EXPENSE_BILL' ? 'Expense Bill' : 'CHA Reimbursement';
      if (report.canPush) {
        toast.success(`Safety checks passed for ${label} voucher.`);
      } else if (report.canExportXml) {
        toast.info('Offline XML export ready; live push checks reported blocking items.');
      } else {
        toast.warning(report.blockingReasons?.[0] || 'Safety check reported blocking issues.');
      }
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setCheckingSafety(false);
    }
  };

  const handleDownloadXml = async () => {
    if (!canPushPerm || !activePreview) return;
    setExportingXml(true);
    try {
      const res = await tallyService.exportExpenseVoucherXml(buildRequest(activeTab));
      const fileName =
        res.fileName || `tally-${activeTab.toLowerCase()}-${expenseInvoiceId}.xml`;
      if (res.xmlContent) {
        downloadXmlText(fileName, res.xmlContent);
      }
      setSafetyReports((prev) => ({ ...prev, [activeTab]: res.safetyReport }));
      setXmlNotice({
        title: res.notice || 'Books period not verified (offline XML export)',
        description: `Target Tally Company: ${res.tallyCompanyName || effectiveSettings?.tallyCompanyName || '(Not configured)'} • File: ${fileName} • RemoteID: ${res.remoteId}`,
      });
      toast.success(`Exported ${fileName}`);
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setExportingXml(false);
    }
  };

  const handleExportBothXmls = async () => {
    if (!canPushPerm || !previews?.isPaidByClearingAgent || !previews.bill || !previews.cha) {
      return;
    }
    setExportingBoth(true);
    let billResFile = '';
    try {
      const billRes = await tallyService.exportExpenseVoucherXml(buildRequest('EXPENSE_BILL'));
      billResFile = billRes.fileName || `tally-expense_bill-${expenseInvoiceId}.xml`;
      if (billRes.xmlContent) {
        downloadXmlText(billResFile, billRes.xmlContent);
      }
      setSafetyReports((prev) => ({ ...prev, EXPENSE_BILL: billRes.safetyReport }));

      const chaRes = await tallyService.exportExpenseVoucherXml(buildRequest('EXPENSE_CHA_REIMB'));
      const chaResFile = chaRes.fileName || `tally-expense_cha_reimb-${expenseInvoiceId}.xml`;
      if (chaRes.xmlContent) {
        downloadXmlText(chaResFile, chaRes.xmlContent);
      }
      setSafetyReports((prev) => ({ ...prev, EXPENSE_CHA_REIMB: chaRes.safetyReport }));

      setXmlNotice({
        title:
          chaRes.notice ||
          'Sequential Phase 1a export complete — import Expense Bill XML into Tally before CHA Reimbursement XML',
        description: `Target Tally Company: ${chaRes.tallyCompanyName || billRes.tallyCompanyName || effectiveSettings?.tallyCompanyName || '(Not configured)'} • Files: ${billResFile}, ${chaResFile}`,
      });
      toast.success(`Exported ${billResFile} and ${chaResFile}`);
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      if (billResFile) {
        setXmlNotice({
          title: 'Expense Bill XML exported; CHA XML export blocked',
          description: `Exported ${billResFile}. CHA export error: ${err instanceof Error ? err.message : String(err)}`,
        });
        await loadPreviews(true);
        onMutated?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setExportingBoth(false);
    }
  };

  const handlePushSingle = async (targetKind: ExpenseEntryKind = activeTab) => {
    if (!canPushPerm || !livePushEnabled) return;
    const preview = targetKind === 'EXPENSE_BILL' ? previews?.bill : previews?.cha;
    if (!preview) return;
    setPushingSingle(true);
    try {
      const res = await tallyService.pushExpenseVoucher(buildRequest(targetKind));
      setPushOutcomes((prev) => ({ ...prev, [targetKind]: res }));
      if (res.safetyReport) {
        setSafetyReports((prev) => ({ ...prev, [targetKind]: res.safetyReport }));
      }
      const label = targetKind === 'EXPENSE_BILL' ? 'Expense Bill' : 'CHA Reimbursement';
      if (res.status === 'PUSHED') {
        toast.success(res.message || `${label} voucher pushed to Tally.`);
      } else if (res.status === 'UNKNOWN') {
        toast.warning(res.message || 'Push status UNKNOWN — run Verify in Tally.');
      } else {
        toast.error(res.message || `${label} push returned ${res.status}.`);
      }
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setPushingSingle(false);
    }
  };

  const handlePushBoth = async () => {
    if (
      !canPushPerm ||
      !previews?.isPaidByClearingAgent ||
      !previews?.bill ||
      !previews?.cha ||
      !livePushEnabled
    ) {
      return;
    }
    setPushingBoth(true);
    try {
      const res = await tallyService.pushBothExpenseVouchers(
        buildRequest('EXPENSE_BILL'),
        buildRequest('EXPENSE_CHA_REIMB'),
      );
      setPushOutcomes({
        EXPENSE_BILL: res.bill ?? null,
        EXPENSE_CHA_REIMB: res.cha ?? null,
      });
      if (res.bill?.safetyReport) {
        setSafetyReports((prev) => ({ ...prev, EXPENSE_BILL: res.bill!.safetyReport }));
      }
      if (res.cha?.safetyReport) {
        setSafetyReports((prev) => ({ ...prev, EXPENSE_CHA_REIMB: res.cha!.safetyReport }));
      }
      setBothSummary(res.summary || null);
      if (res.allSucceeded) {
        toast.success('Both Expense Bill and CHA Reimbursement vouchers pushed to Tally.');
      } else {
        toast.warning(res.summary || 'Push Both finished with per-voucher outcomes.');
        if (
          res.bill?.status === 'PUSHED' &&
          (res.cha?.status === 'FAILED' || res.cha?.status === 'BLOCKED')
        ) {
          setActiveTab('EXPENSE_CHA_REIMB');
        }
      }
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setPushingBoth(false);
    }
  };

  const handleRetryChaOnly = async () => {
    setActiveTab('EXPENSE_CHA_REIMB');
    await handlePushSingle('EXPENSE_CHA_REIMB');
  };

  const handleVerifyLog = async (log: TallyExpenseLog) => {
    if (!canPushPerm) return;
    setVerifyingLogId(log.id);
    try {
      const res = await tallyService.verifyExpensePushStatus(log.id);
      if (res.currentStatus === 'PUSHED') {
        toast.success(
          res.message || `Verified in Tally (${res.tallyVoucherNumber || res.remoteId})`,
        );
      } else if (res.currentStatus === 'FAILED') {
        toast.info(res.message || 'Voucher absent in Tally; lock released.');
      } else {
        toast.warning(res.message || `Status: ${res.currentStatus}`);
      }
      setSafetyReports({ EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null });
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setVerifyingLogId(null);
    }
  };

  const handleConfirmResetLock = async () => {
    if (!canPushPerm || !resetTarget) return;
    const trimmed = resetReason.trim();
    if (!trimmed) {
      toast.error('Reset reason is required.');
      return;
    }
    setResettingLock(true);
    try {
      await tallyService.resetExpensePushLock(resetTarget.id, trimmed);
      toast.success('Push lock reset to RESET after verifying voucher absence in Tally.');
      setSafetyReports({ EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null });
      setResetTarget(null);
      setResetReason('');
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setResettingLock(false);
    }
  };

  const handleConfirmMarkManualDone = async () => {
    if (!canPushPerm || !manualDoneKind || !expenseInvoiceId) return;
    const mutatedKind = manualDoneKind;
    setMarkingManualDone(true);
    try {
      const res = await tallyService.markExpenseManualDone({
        expenseInvoiceId,
        entryKind: mutatedKind,
        tallyVoucherNumber: manualVoucherNumber.trim(),
        voucherDate: manualVoucherDate.trim(),
        note: manualNote.trim(),
      });
      toast.success(res.message || `Marked ${mutatedKind} entry as manually done.`);
      setSafetyReports((prev) => ({
        ...prev,
        [mutatedKind]: null,
      }));
      setManualDoneKind(null);
      setManualVoucherNumber('');
      setManualVoucherDate('');
      setManualNote('');
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setMarkingManualDone(false);
    }
  };

  const handleConfirmUndoManual = async () => {
    if (!canPushPerm || !undoManualTarget) return;
    const trimmed = undoManualReason.trim();
    if (!trimmed) {
      toast.error('Undo reason is required.');
      return;
    }
    const mutatedKind: ExpenseEntryKind | null =
      undoManualTarget.entryKind === 'EXPENSE_BILL'
        ? 'EXPENSE_BILL'
        : undoManualTarget.entryKind === 'EXPENSE_CHA_REIMB'
          ? 'EXPENSE_CHA_REIMB'
          : null;
    setUndoingManual(true);
    try {
      await tallyService.undoExpenseManualDone(undoManualTarget.id, trimmed);
      toast.success('Manual done status undone.');
      setSafetyReports((prev) =>
        mutatedKind
          ? { ...prev, [mutatedKind]: null }
          : { EXPENSE_BILL: null, EXPENSE_CHA_REIMB: null },
      );
      setUndoManualTarget(null);
      setUndoManualReason('');
      await loadPreviews(true);
      onMutated?.();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUndoingManual(false);
    }
  };

  const canDownloadXml =
    canPushPerm &&
    Boolean(previews?.eligible) &&
    Boolean(activePreview) &&
    activeEdits.voucherDate.trim().length > 0 &&
    !activeBlockedByLog &&
    !exportingXml &&
    !exportingBoth &&
    (activeSafety ? activeSafety.canExportXml : true);

  const canExportBothXmls =
    canPushPerm &&
    Boolean(previews?.isPaidByClearingAgent) &&
    Boolean(previews?.eligible) &&
    Boolean(previews?.bill) &&
    Boolean(previews?.cha) &&
    edits.EXPENSE_BILL.voucherDate.trim().length > 0 &&
    edits.EXPENSE_CHA_REIMB.voucherDate.trim().length > 0 &&
    !billBlockedByLog &&
    !chaBlockedByLog &&
    !exportingXml &&
    !exportingBoth &&
    (safetyReports.EXPENSE_BILL ? safetyReports.EXPENSE_BILL.canExportXml : true) &&
    (safetyReports.EXPENSE_CHA_REIMB ? safetyReports.EXPENSE_CHA_REIMB.canExportXml : true);

  const canConfirmPushSingle =
    canPushPerm &&
    livePushEnabled &&
    Boolean(previews?.eligible) &&
    Boolean(activePreview) &&
    activeEdits.voucherDate.trim().length > 0 &&
    !activeBlockedByLog &&
    Boolean(activeSafety?.canPush) &&
    !pushingSingle &&
    !pushingBoth;

  const canPushBoth =
    canPushPerm &&
    livePushEnabled &&
    Boolean(previews?.isPaidByClearingAgent) &&
    Boolean(previews?.eligible) &&
    Boolean(previews?.bill) &&
    Boolean(previews?.cha) &&
    edits.EXPENSE_BILL.voucherDate.trim().length > 0 &&
    edits.EXPENSE_CHA_REIMB.voucherDate.trim().length > 0 &&
    !billBlockedByLog &&
    !chaBlockedByLog &&
    (safetyReports.EXPENSE_BILL ? safetyReports.EXPENSE_BILL.canPush : true) &&
    (safetyReports.EXPENSE_CHA_REIMB ? safetyReports.EXPENSE_CHA_REIMB.canPush : true) &&
    !pushingSingle &&
    !pushingBoth;

  const isBillCurrentlyPushed =
    pushOutcomes.EXPENSE_BILL?.status === 'PUSHED' ||
    (!pushOutcomes.EXPENSE_BILL && billLog?.status === 'PUSHED');
  const isChaCurrentlyFailed = pushOutcomes.EXPENSE_CHA_REIMB
    ? pushOutcomes.EXPENSE_CHA_REIMB.status === 'FAILED' ||
      pushOutcomes.EXPENSE_CHA_REIMB.status === 'BLOCKED'
    : chaLog?.status === 'FAILED';
  const showRetryChaBanner = Boolean(
    previews?.isPaidByClearingAgent && isBillCurrentlyPushed && isChaCurrentlyFailed,
  );

  const canRetryChaOnly =
    canPushPerm &&
    livePushEnabled &&
    Boolean(previews?.eligible) &&
    Boolean(previews?.cha) &&
    edits.EXPENSE_CHA_REIMB.voucherDate.trim().length > 0 &&
    !chaBlockedByLog &&
    !pushingSingle &&
    !pushingBoth;

  const renderVoucherTabContent = (
    kind: ExpenseEntryKind,
    preview: TallyVoucherPreview | null,
    errText: string,
  ) => {
    const fieldEdits = edits[kind];
    const kindLog = kind === 'EXPENSE_BILL' ? billLog : chaLog;
    const kindSafety = safetyReports[kind];
    const kindLabel = kind === 'EXPENSE_BILL' ? 'Expense Bill' : 'CHA Reimbursement';

    const canVerifyKindLog =
      kindLog &&
      (kindLog.status === 'UNKNOWN' ||
        kindLog.status === 'INCIDENT' ||
        kindLog.status === 'XML_EXPORTED');
    const canResetKindLog =
      kindLog && (kindLog.status === 'PUSHED' || kindLog.status === 'INCIDENT');
    const isKindLocked = Boolean(kindLog && LOCKED_LOG_STATUSES.has(kindLog.status));
    const canUndoManualKindLog = kindLog?.status === 'MANUAL_DONE';

    const methodLower = (preview?.numberingMethod ?? '').trim().toLowerCase();
    const isManualOverride = methodLower.includes('automatic') && methodLower.includes('manual');
    const isStrictManual =
      (methodLower === 'manual' ||
        (methodLower.includes('manual') && !methodLower.includes('automatic'))) ||
      Boolean(
        kindSafety?.checks?.some(
          (c) => c.status === 'BLOCK' && c.message.toLowerCase().includes('manual numbering'),
        ),
      );
    const showVoucherNumberField = isStrictManual || isManualOverride;

    const autoReasonText =
      preview?.autoRefReason ||
      (kind === 'EXPENSE_BILL' ? previews?.partyRefAutoReason : previews?.chaRefAutoReason) ||
      '';

    const logAndManualControls = (
      <>
        {kindLog && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium">Current Log Status:</span>
              <Badge
                variant={
                  kindLog.status === 'PUSHED'
                    ? 'success'
                    : kindLog.status === 'MANUAL_DONE'
                      ? 'info'
                      : kindLog.status === 'UNKNOWN'
                        ? 'warning'
                        : kindLog.status === 'INCIDENT' || kindLog.status === 'FAILED'
                          ? 'destructive'
                          : 'secondary'
                }
              >
                {kindLog.status === 'MANUAL_DONE' ? 'Manual Done' : kindLog.status}
              </Badge>
              {kindLog.tallyVoucherNumber && (
                <span className="font-mono">Vch #{kindLog.tallyVoucherNumber}</span>
              )}
              {kindLog.tallyMasterId && (
                <span className="font-mono text-muted-foreground">
                  MID: {kindLog.tallyMasterId}
                </span>
              )}
              <span className="font-mono text-muted-foreground">{kindLog.remoteId}</span>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {canVerifyKindLog && (
                <Button
                  type="button"
                  size="sm"
                  variant="secondary"
                  disabled={!canPushPerm || verifyingLogId === kindLog.id}
                  onClick={() => void handleVerifyLog(kindLog)}
                  className="h-7 gap-1 px-2.5 text-xs"
                >
                  {verifyingLogId === kindLog.id ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <ShieldCheck className="h-3.5 w-3.5" />
                  )}
                  Verify in Tally
                </Button>
              )}
              {canResetKindLog && (
                <Button
                  type="button"
                  size="sm"
                  variant="destructive"
                  disabled={!canPushPerm}
                  onClick={() => {
                    setResetTarget(kindLog);
                    setResetReason('');
                  }}
                  className="h-7 gap-1 px-2.5 text-xs"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  Reset Push Lock
                </Button>
              )}
              {canUndoManualKindLog && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canPushPerm}
                  onClick={() => {
                    setUndoManualTarget(kindLog);
                    setUndoManualReason('');
                    setManualDoneKind(null);
                  }}
                  className="h-7 gap-1 px-2.5 text-xs"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  Undo Manual Done
                </Button>
              )}
            </div>
          </div>
        )}

        {!isKindLocked && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/20 px-3 py-2 text-xs">
            <span className="text-muted-foreground">
              Already entered this {kindLabel} voucher directly in Tally Prime?
            </span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!canPushPerm}
              onClick={() => {
                setManualDoneKind(kind);
                setManualVoucherNumber('');
                setManualVoucherDate('');
                setManualNote('');
                setUndoManualTarget(null);
              }}
              className="h-7 gap-1 px-2.5 text-xs"
            >
              <CheckCircle2 className="h-3.5 w-3.5" />
              Mark as Done Manually
            </Button>
          </div>
        )}

        {manualDoneKind === kind && (
          <div className="space-y-3 rounded-md border border-info-border bg-info-subtle p-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold">
                Mark {kindLabel} as Done Manually
              </span>
              <span className="text-[11px] text-muted-foreground">
                Does not require Tally connectivity.
              </span>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor={`exp-manual-voucher-no-${kind}`} className="text-xs">
                  Manual Voucher No. (optional)
                </Label>
                <Input
                  id={`exp-manual-voucher-no-${kind}`}
                  value={manualVoucherNumber}
                  onChange={(e) => setManualVoucherNumber(e.target.value)}
                  placeholder="e.g. 230"
                  disabled={markingManualDone}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`exp-manual-voucher-date-${kind}`} className="text-xs">
                  Manual Voucher Date (optional)
                </Label>
                <Input
                  id={`exp-manual-voucher-date-${kind}`}
                  type="date"
                  value={manualVoucherDate}
                  onChange={(e) => setManualVoucherDate(e.target.value)}
                  disabled={markingManualDone}
                />
              </div>
            </div>
            <div className="space-y-1">
              <Label htmlFor={`exp-manual-note-${kind}`} className="text-xs">
                Manual Note (optional)
              </Label>
              <Textarea
                id={`exp-manual-note-${kind}`}
                rows={2}
                value={manualNote}
                onChange={(e) => setManualNote(e.target.value)}
                placeholder="Optional note about manual entry in Tally..."
                disabled={markingManualDone}
              />
            </div>
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={markingManualDone}
                onClick={() => setManualDoneKind(null)}
              >
                Cancel
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={markingManualDone}
                onClick={() => void handleConfirmMarkManualDone()}
                className="gap-1.5"
              >
                {markingManualDone ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <CheckCircle2 className="h-3.5 w-3.5" />
                )}
                Confirm Manual Done
              </Button>
            </div>
          </div>
        )}

        {undoManualTarget && undoManualTarget.entryKind === kind && (
          <div className="space-y-2 rounded-md border border-warning-border bg-warning-subtle p-3">
            <div className="flex items-center gap-2 text-xs font-semibold">
              <AlertTriangle className="h-4 w-4 text-warning" />
              Undo Manual Done for {kindLabel}
              {undoManualTarget.tallyVoucherNumber
                ? ` (Vch #${undoManualTarget.tallyVoucherNumber})`
                : ''}
            </div>
            <p className="text-xs text-muted-foreground">
              Returns this voucher to the active queue so it can be pushed or exported later.
            </p>
            <div className="space-y-1">
              <Label htmlFor={`exp-manual-undo-reason-${kind}`} className="text-xs">
                Undo Reason *
              </Label>
              <Textarea
                id={`exp-manual-undo-reason-${kind}`}
                rows={2}
                value={undoManualReason}
                onChange={(e) => setUndoManualReason(e.target.value)}
                placeholder="Explain why manual done is being undone..."
                disabled={undoingManual}
              />
            </div>
            <div className="flex justify-end gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={undoingManual}
                onClick={() => {
                  setUndoManualTarget(null);
                  setUndoManualReason('');
                }}
              >
                Cancel
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={undoingManual || undoManualReason.trim().length === 0}
                onClick={() => void handleConfirmUndoManual()}
                className="gap-1.5"
              >
                {undoingManual ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <CheckCircle2 className="h-3.5 w-3.5" />
                )}
                Confirm Undo
              </Button>
            </div>
          </div>
        )}
      </>
    );

    if (errText && !preview) {
      return (
        <div className="space-y-4">
          {logAndManualControls}
          <StatusBanner
            variant="destructive"
            title={`Cannot build ${kindLabel} preview`}
            description={errText}
          />
        </div>
      );
    }

    if (!preview) {
      return (
        <div className="space-y-4">
          {logAndManualControls}
          <StatusBanner
            variant="info"
            title="No preview available"
            description="Voucher preview could not be loaded for this expense invoice."
          />
        </div>
      );
    }

    return (
      <div className="space-y-4">
        {isStrictManual && fieldEdits.voucherNumber.trim() === '' && (
          <StatusBanner
            variant="warning"
            title="Manual Voucher Number Required"
            description={`Voucher type "${preview.voucherType}" uses Manual numbering in Tally. Enter a Voucher Number below before exporting XML or pushing to Tally.`}
          />
        )}

        {(preview.warnings ?? []).length > 0 && (
          <StatusBanner
            variant="warning"
            title="Preview Warnings"
            description={(preview.warnings ?? []).join(' • ')}
          />
        )}

        {logAndManualControls}

        {/* Editable Operator Fields */}
        <div className="space-y-3 rounded-md border border-border bg-card p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                Editable Voucher Header &amp; Narration
              </span>
              <Badge variant="outline" className="text-[10px]">
                {preview.voucherType || 'Expenses Journal'}
              </Badge>
            </div>
            <div className="flex flex-wrap items-center gap-3">
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={isKindLocked}
                onClick={() => handleResetToDefault(kind)}
                className="h-7 gap-1 px-2 text-xs"
              >
                <RotateCcw className="h-3.5 w-3.5" />
                Reset to Default
              </Button>
            </div>
          </div>

          <div
            className={`grid gap-3 sm:grid-cols-2 ${showVoucherNumberField ? 'lg:grid-cols-3' : 'lg:grid-cols-2'}`}
          >
            <div className="space-y-1">
              <Label htmlFor={`exp-voucher-date-${kind}`} className="text-xs">
                Voucher Date
              </Label>
              <Input
                id={`exp-voucher-date-${kind}`}
                type="date"
                value={fieldEdits.voucherDate}
                onChange={(e) => updateField(kind, 'voucherDate', e.target.value)}
                disabled={!canPushPerm || isKindLocked}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor={`exp-primary-ref-${kind}`} className="text-xs">
                Primary Ref No (Header Reference)
              </Label>
              <Input
                id={`exp-primary-ref-${kind}`}
                value={fieldEdits.primaryRefNo}
                onChange={(e) => updateField(kind, 'primaryRefNo', e.target.value)}
                disabled={!canPushPerm || isKindLocked}
              />
            </div>

            {showVoucherNumberField && (
              <div className="space-y-1">
                <div className="flex items-center justify-between gap-1">
                  <Label htmlFor={`exp-voucher-number-${kind}`} className="text-xs">
                    {isStrictManual ? 'Voucher Number *' : 'Voucher Number'}
                  </Label>
                  <Badge variant={isStrictManual ? 'warning' : 'secondary'} className="px-1.5 py-0 text-[10px]">
                    {isStrictManual ? 'Manual' : 'Manual Override'}
                  </Badge>
                </div>
                <Input
                  id={`exp-voucher-number-${kind}`}
                  value={fieldEdits.voucherNumber}
                  onChange={(e) => updateField(kind, 'voucherNumber', e.target.value)}
                  placeholder={isStrictManual ? 'e.g. EXP/26-27/001' : 'Auto-numbered if blank'}
                  disabled={!canPushPerm || isKindLocked}
                />
              </div>
            )}
          </div>

          <div className="space-y-1">
            <Label htmlFor={`exp-narration-${kind}`} className="text-xs">
              Narration
            </Label>
            <Textarea
              id={`exp-narration-${kind}`}
              rows={2}
              value={fieldEdits.narration}
              onChange={(e) => updateField(kind, 'narration', e.target.value)}
              disabled={!canPushPerm || isKindLocked}
              className="font-mono text-xs"
            />
          </div>
        </div>

        {/* AUTO Ref Resolution Hint */}
        {autoReasonText && (
          <div className="flex items-center gap-2 rounded-md border border-info-border bg-info-subtle px-3 py-2 text-xs">
            <Info className="h-3.5 w-3.5 shrink-0 text-info" />
            <span>
              <span className="font-semibold">AUTO Ref Resolution:</span> {autoReasonText}
            </span>
          </div>
        )}

        {/* Excel-style Dr/Cr Preview Grid */}
        <div className="overflow-x-auto rounded-md border border-border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Ledger Name</TableHead>
                <TableHead>Ref No</TableHead>
                <TableHead>Ref Type</TableHead>
                <TableHead className="text-right">Debit (INR)</TableHead>
                <TableHead className="text-right">Credit (INR)</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {preview.lines.flatMap((line, idx) => {
                const allocs = line.isBillwiseOn ? (line.billAllocations ?? []) : [];
                const hasMultipleAllocs = allocs.length > 1;
                const singleAlloc = allocs.length === 1 ? allocs[0] : undefined;
                const lineAutoTooltip = line.isPartyLedger ? autoReasonText : '';

                if (hasMultipleAllocs) {
                  const primaryRow = (
                    <TableRow
                      key={`${kind}-${idx}-${line.ledger}-primary`}
                      className="bg-muted/20 font-medium"
                    >
                      <TableCell className="text-xs">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span>
                            {line.ledger || <span className="text-destructive">(Unmapped)</span>}
                          </span>
                          {line.isPartyLedger && (
                            <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                              Party
                            </Badge>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground">
                        {allocs.length} bill allocations
                      </TableCell>
                      <TableCell
                        className="text-xs text-muted-foreground"
                        title={lineAutoTooltip || undefined}
                      >
                        {line.refType || '—'}
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                        {line.drCr === 'Dr' ? formatWholeINR(line.amountInr) : '—'}
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                        {line.drCr === 'Cr' ? formatWholeINR(line.amountInr) : '—'}
                      </TableCell>
                    </TableRow>
                  );

                  const subRows = allocs.map((alloc, aIdx) => {
                    const ovKey = allocOverrideKey(line.ledger, alloc.refNo);
                    const effectiveRefType =
                      fieldEdits.allocOverrides[ovKey]?.refType ?? alloc.refType;

                    return (
                      <TableRow
                        key={`${kind}-${idx}-${line.ledger}-alloc-${aIdx}`}
                        className="bg-background"
                      >
                        <TableCell className="pl-8 text-xs text-muted-foreground">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span>↳ Bill Allocation</span>
                            {alloc.purpose && (
                              <Badge
                                variant={PURPOSE_BADGE_VARIANT[alloc.purpose] ?? 'outline'}
                                className="px-1.5 py-0 text-[10px]"
                              >
                                {alloc.purpose}
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="whitespace-nowrap font-mono text-xs">
                          {alloc.refNo}
                        </TableCell>
                        <TableCell title={lineAutoTooltip || undefined}>
                          <Select
                            value={effectiveRefType}
                            disabled={!canPushPerm || isKindLocked}
                            onValueChange={(nextVal) =>
                              updateAllocationRefType(
                                kind,
                                line.ledger,
                                alloc.refNo,
                                alloc.refType,
                                nextVal,
                              )
                            }
                          >
                            <SelectTrigger
                              className="h-7 w-28 text-xs"
                              aria-label={`Ref Type for ${line.ledger} ${alloc.refNo}`}
                            >
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="New Ref">New Ref</SelectItem>
                              <SelectItem value="Agst Ref">Agst Ref</SelectItem>
                            </SelectContent>
                          </Select>
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                          {alloc.drCr === 'Dr' ? formatWholeINR(alloc.amountInr) : '—'}
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                          {alloc.drCr === 'Cr' ? formatWholeINR(alloc.amountInr) : '—'}
                        </TableCell>
                      </TableRow>
                    );
                  });

                  return [primaryRow, ...subRows];
                }

                const ovKey = singleAlloc
                  ? allocOverrideKey(line.ledger, singleAlloc.refNo)
                  : '';
                const effectiveSingleRefType = singleAlloc
                  ? (fieldEdits.allocOverrides[ovKey]?.refType ?? singleAlloc.refType)
                  : line.refType;

                return [
                  <TableRow
                    key={`${kind}-${idx}-${line.ledger}`}
                    className={line.omittedInXml ? 'bg-muted/30 text-muted-foreground' : undefined}
                  >
                    <TableCell className="text-xs font-medium">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span>
                          {line.ledger || <span className="text-destructive">(Unmapped)</span>}
                        </span>
                        {line.isPartyLedger && (
                          <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                            Party
                          </Badge>
                        )}
                        {!line.isBillwiseOn && (
                          <Badge variant="outline" className="px-1.5 py-0 text-[10px] text-muted-foreground">
                            Bill-wise Off
                          </Badge>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="whitespace-nowrap font-mono text-xs">
                      {singleAlloc?.refNo || line.refNo || '—'}
                    </TableCell>
                    <TableCell title={lineAutoTooltip || undefined}>
                      {singleAlloc && line.isBillwiseOn ? (
                        <Select
                          value={effectiveSingleRefType}
                          disabled={!canPushPerm || isKindLocked}
                          onValueChange={(nextVal) =>
                            updateAllocationRefType(
                              kind,
                              line.ledger,
                              singleAlloc.refNo,
                              singleAlloc.refType,
                              nextVal,
                            )
                          }
                        >
                          <SelectTrigger
                            className="h-7 w-28 text-xs"
                            aria-label={`Ref Type for ${line.ledger} ${singleAlloc.refNo}`}
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="New Ref">New Ref</SelectItem>
                            <SelectItem value="Agst Ref">Agst Ref</SelectItem>
                          </SelectContent>
                        </Select>
                      ) : (
                        <span className="text-xs text-muted-foreground">
                          {line.refType || '—'}
                        </span>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                      {line.drCr === 'Dr' ? formatWholeINR(line.amountInr) : '—'}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                      {line.drCr === 'Cr' ? formatWholeINR(line.amountInr) : '—'}
                    </TableCell>
                  </TableRow>,
                ];
              })}

              {/* Totals Row */}
              <TableRow className="bg-muted/50 font-semibold">
                <TableCell colSpan={2} className="text-xs">
                  Totals (Whole INR, Dr == Cr)
                </TableCell>
                <TableCell className="text-xs">
                  {preview.totalDrInr === preview.totalCrInr && preview.totalDrInr > 0 ? (
                    <Badge variant="success">Balanced</Badge>
                  ) : (
                    <Badge variant="destructive">Imbalanced</Badge>
                  )}
                </TableCell>
                <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                  {formatWholeINR(preview.totalDrInr)}
                </TableCell>
                <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                  {formatWholeINR(preview.totalCrInr)}
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>

        {/* 5-Check Pre-Flight Safety Panel */}
        <div className="space-y-2.5 rounded-md border border-border bg-muted/20 p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h4 className="text-xs font-semibold">Pre-Flight Safety Check (5-Point Gate)</h4>
              <p className="text-[11px] text-muted-foreground">
                Checks 1–5 are advisory here; the server re-runs Checks 1–5 immediately before transmitting to Tally.
              </p>
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={!canPushPerm || checkingSafety}
              onClick={() => void handleRunSafetyCheck()}
              className="gap-1.5"
            >
              {checkingSafety ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <ShieldCheck className="h-3.5 w-3.5" />
              )}
              Run Safety Check
            </Button>
          </div>

          {kindSafety && (
            <div className="space-y-1.5 pt-1">
              {kindSafety.checks.map((chk) => (
                <div
                  key={chk.id}
                  className="flex items-start justify-between gap-3 rounded border border-border bg-card px-2.5 py-1.5 text-xs"
                >
                  <div className="min-w-0">
                    <div className="font-medium">{chk.name}</div>
                    <div className="break-words text-[11px] text-muted-foreground">
                      {chk.message}
                    </div>
                  </div>
                  <Badge
                    variant={CHECK_STATUS_VARIANT[chk.status] ?? 'outline'}
                    className="shrink-0"
                  >
                    {chk.status}
                  </Badge>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    );
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-5xl">
        <DialogHeader>
          <DialogTitle className="flex flex-wrap items-center gap-2">
            <span>Tally Expense Voucher Preview &amp; Push Gate</span>
            {expenseInvoiceId && (
              <Badge variant="outline" className="font-mono text-xs">
                {expenseInvoiceId}
              </Badge>
            )}
            <Badge variant={livePushEnabled ? 'success' : 'secondary'}>
              {livePushEnabled ? 'Live Push Enabled (Phase 1b)' : 'XML Export Mode (Phase 1a)'}
            </Badge>
          </DialogTitle>
          <DialogDescription>
            Review Accounting-mode Expenses Journal vouchers, adjust bill allocations, run pre-flight safety checks, export Tally XML, or push to Tally Prime.
          </DialogDescription>
        </DialogHeader>

        {loading ? (
          <LoadingState label="Building Tally expense voucher previews..." />
        ) : loadError ? (
          <StatusBanner
            variant="destructive"
            title="Failed to load expense voucher preview"
            description={loadError}
          />
        ) : previews ? (
          <div className="space-y-4">
            {!previews.eligible && (
              <StatusBanner
                variant="destructive"
                title={`Expense invoice not eligible: ${previews.ineligibleReason || 'Blocked'}`}
                description="Resolve missing dates, non-INR currency, or CHA reimbursement metadata before exporting XML or pushing to Tally."
              />
            )}

            {previews.needsMapping && (previews.mappingIssues?.length ?? 0) > 0 && (
              <StatusBanner
                variant="warning"
                title="Needs Mapping in Tally Name Mapping"
                description={(previews.mappingIssues ?? []).join(' • ')}
              />
            )}

            {showRetryChaBanner && (
              <StatusBanner
                variant="destructive"
                title={
                  pushOutcomes.EXPENSE_CHA_REIMB?.status === 'BLOCKED'
                    ? 'Expense Bill is PUSHED — CHA Reimbursement blocked'
                    : 'Expense Bill is PUSHED — CHA Reimbursement failed'
                }
                description={
                  pushOutcomes.EXPENSE_CHA_REIMB?.message ||
                  chaLog?.errorMessage ||
                  'Expense Bill succeeded in Tally, but CHA Reimbursement failed. Fix the CHA voucher date or Tally issue and retry CHA only.'
                }
                action={
                  <Button
                    type="button"
                    size="sm"
                    disabled={!canRetryChaOnly}
                    onClick={() => void handleRetryChaOnly()}
                    className="gap-1.5"
                  >
                    {pushingSingle ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Send className="h-3.5 w-3.5" />
                    )}
                    Retry CHA only
                  </Button>
                }
              />
            )}

            {incidentLogs.map((inc) => (
              <StatusBanner
                key={inc.id}
                variant="destructive"
                title={`CRITICAL INCIDENT (${inc.entryKind}): Tally reported ALTERED=${inc.alteredCount || 1}`}
                description={
                  inc.errorMessage ||
                  `MasterID ${inc.tallyMasterId || 'unknown'} — Create-only push detected an alteration in Tally. Verify in Tally or Reset Push Lock after deleting the altered voucher.`
                }
                action={
                  <div className="flex flex-wrap gap-1.5">
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      disabled={!canPushPerm || verifyingLogId === inc.id}
                      onClick={() => void handleVerifyLog(inc)}
                    >
                      Verify in Tally
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={!canPushPerm}
                      onClick={() => {
                        setResetTarget(inc);
                        setResetReason('');
                      }}
                    >
                      Reset Push Lock
                    </Button>
                  </div>
                }
              />
            ))}

            {driftDiffs.length > 0 && (
              <StatusBanner
                variant="warning"
                title="Changed after push"
                description={driftDiffs
                  .map((d) => `${d.entryKind} ${d.field}: ${d.pushedValue} -> ${d.currentValue}`)
                  .join(' | ')}
              />
            )}

            {xmlNotice && (
              <StatusBanner
                variant="info"
                title={xmlNotice.title}
                description={xmlNotice.description}
              />
            )}

            {bothSummary && (
              <StatusBanner
                variant="info"
                title="Push Both Execution Summary"
                description={bothSummary}
              />
            )}

            {pushOutcomes.EXPENSE_BILL && (
              <StatusBanner
                variant={outcomeBannerVariant(pushOutcomes.EXPENSE_BILL.status)}
                title={`Expense Bill: ${pushOutcomes.EXPENSE_BILL.status}`}
                description={pushOutcomes.EXPENSE_BILL.message}
              />
            )}

            {pushOutcomes.EXPENSE_CHA_REIMB && (
              <StatusBanner
                variant={outcomeBannerVariant(pushOutcomes.EXPENSE_CHA_REIMB.status)}
                title={`CHA Reimbursement: ${pushOutcomes.EXPENSE_CHA_REIMB.status}`}
                description={pushOutcomes.EXPENSE_CHA_REIMB.message}
              />
            )}

            {resetTarget && (
              <div className="space-y-2 rounded-md border border-destructive/40 bg-destructive-subtle p-3">
                <div className="flex items-center gap-2 text-xs font-semibold text-destructive">
                  <AlertTriangle className="h-4 w-4" />
                  Reset Push Lock for {resetTarget.entryKind} ({resetTarget.remoteId})
                </div>
                <p className="text-xs text-muted-foreground">
                  Server verifies live in Tally that this REMOTEID is absent before transitioning the log to RESET.
                </p>
                <div className="space-y-1">
                  <Label htmlFor="exp-preview-reset-reason" className="text-xs">
                    Reset Reason *
                  </Label>
                  <Textarea
                    id="exp-preview-reset-reason"
                    rows={2}
                    value={resetReason}
                    onChange={(e) => setResetReason(e.target.value)}
                    placeholder="Explain why the lock is being reset (e.g., voucher deleted in Tally)..."
                  />
                </div>
                <div className="flex justify-end gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={resettingLock}
                    onClick={() => {
                      setResetTarget(null);
                      setResetReason('');
                    }}
                  >
                    Cancel
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    disabled={resettingLock || resetReason.trim().length === 0}
                    onClick={() => void handleConfirmResetLock()}
                    className="gap-1.5"
                  >
                    {resettingLock ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <CheckCircle2 className="h-3.5 w-3.5" />
                    )}
                    Confirm Reset
                  </Button>
                </div>
              </div>
            )}

            <Tabs
              value={activeTab}
              onValueChange={(val) =>
                setActiveTab(val === 'EXPENSE_CHA_REIMB' ? 'EXPENSE_CHA_REIMB' : 'EXPENSE_BILL')
              }
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <TabsList>
                  <TabsTrigger value="EXPENSE_BILL">
                    {previews.isPaidByClearingAgent ? '1. Expense Bill' : 'Expense Bill'} (
                    {previews.bill?.voucherType ||
                      effectiveSettings?.expenseVoucherType ||
                      'Expenses Journal'}
                    )
                  </TabsTrigger>
                  {previews.isPaidByClearingAgent && (
                    <TabsTrigger value="EXPENSE_CHA_REIMB">
                      2. CHA Reimbursement (
                      {previews.cha?.voucherType ||
                        effectiveSettings?.expenseVoucherType ||
                        'Expenses Journal'}
                      )
                    </TabsTrigger>
                  )}
                </TabsList>

                {previews.isPaidByClearingAgent && (
                  <label
                    htmlFor="toggle-link-bill-cha"
                    className="flex cursor-pointer items-center gap-1.5 text-xs font-medium text-foreground"
                  >
                    <Switch
                      id="toggle-link-bill-cha"
                      checked={linkBillAndCha}
                      onCheckedChange={handleLinkToggleChange}
                    />
                    <Link2 className="h-3.5 w-3.5 text-muted-foreground" />
                    <span>Link Bill + CHA date &amp; narration</span>
                  </label>
                )}
              </div>

              <TabsContent value="EXPENSE_BILL">
                {renderVoucherTabContent(
                  'EXPENSE_BILL',
                  previews.bill ?? null,
                  previews.billError ?? '',
                )}
              </TabsContent>
              {previews.isPaidByClearingAgent && (
                <TabsContent value="EXPENSE_CHA_REIMB">
                  {renderVoucherTabContent(
                    'EXPENSE_CHA_REIMB',
                    previews.cha ?? null,
                    previews.chaError ?? '',
                  )}
                </TabsContent>
              )}
            </Tabs>
          </div>
        ) : null}

        <DialogFooter className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
          <div className="text-[11px] text-muted-foreground">
            {!canPushPerm
              ? 'Read-only access: tally.push permission is required to export XML, mark done, or push vouchers.'
              : !livePushEnabled
                ? 'Phase 1a: Live push is disabled. Use Export XML or ask an Administrator to enable Live Push.'
                : !activeSafety?.canPush
                  ? 'Run Safety Check on the active voucher before single push, or use Push Both.'
                  : 'Safety checks passed. Server will re-verify Checks 1–5 upon push.'}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Close
            </Button>
            <Button
              type="button"
              variant="secondary"
              disabled={!canDownloadXml}
              onClick={() => void handleDownloadXml()}
              className="gap-1.5"
            >
              {exportingXml ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Download className="h-4 w-4" />
              )}
              Export XML
            </Button>
            {previews?.isPaidByClearingAgent && (
              <Button
                type="button"
                variant="secondary"
                disabled={!canExportBothXmls}
                onClick={() => void handleExportBothXmls()}
                className="gap-1.5"
              >
                {exportingBoth ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <Download className="h-4 w-4" />
                )}
                Export Both XMLs
              </Button>
            )}
            {previews?.isPaidByClearingAgent && (
              <Button
                type="button"
                variant="outline"
                disabled={!canPushBoth}
                onClick={() => void handlePushBoth()}
                className="gap-1.5"
              >
                {pushingBoth ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <Send className="h-4 w-4" />
                )}
                Push Both (Bill + CHA)
              </Button>
            )}
            <Button
              type="button"
              disabled={!canConfirmPushSingle}
              onClick={() => void handlePushSingle()}
              className="gap-1.5"
            >
              {pushingSingle ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Send className="h-4 w-4" />
              )}
              Push to Tally Prime
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
