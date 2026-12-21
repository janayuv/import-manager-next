import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  Loader2,
  RotateCcw,
  Send,
  ShieldCheck,
} from 'lucide-react';
import { toast } from 'sonner';
import { TallyAIFirewallPanel } from '@/components/tally/TallyAIFirewallPanel';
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
  type TallyPushRequest,
  type TallyPushResult,
  type TallySafetyReport,
  type TallySettings,
  type TallyShipmentPreviews,
  type TallyVoucherLog,
  type TallyVoucherPreview,
} from '@/services/tally-service';

type EntryKind = 'INVOICE' | 'BOE';

interface EditableVoucherFields {
  voucherDate: string;
  voucherNumber: string;
  primaryRefNo: string;
  boeRefNo: string;
  narration: string;
}

const EMPTY_EDITS: EditableVoucherFields = {
  voucherDate: '',
  voucherNumber: '',
  primaryRefNo: '',
  boeRefNo: '',
  narration: '',
};

const CHECK_STATUS_VARIANT: Record<string, BadgeProps['variant']> = {
  PASS: 'success',
  WARN: 'warning',
  BLOCK: 'destructive',
  SKIPPED: 'outline',
};

function isWaitingForCompanySwitchError(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err ?? '');
  return msg.toLowerCase().includes('waiting for company switch to finish');
}

function formatWholeNumberINR(value: number | undefined | null): string {
  const safe = value !== undefined && value !== null && Number.isFinite(value) ? Math.round(value) : 0;
  return safe.toLocaleString('en-IN', { maximumFractionDigits: 0 });
}

function downloadXmlText(fileName: string, content: string) {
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

function editsFromPreview(preview?: TallyVoucherPreview | null): EditableVoucherFields {
  if (!preview) return { ...EMPTY_EDITS };
  return {
    voucherDate: preview.voucherDate || '',
    voucherNumber: preview.voucherNumber || '',
    primaryRefNo: preview.primaryRefNo || '',
    boeRefNo: preview.boeRefNo || '',
    narration: preview.narration || '',
  };
}

function findRelevantLog(logs: TallyVoucherLog[] | undefined, entryKind: EntryKind): TallyVoucherLog | null {
  if (!logs || logs.length === 0) return null;
  const matching = logs.filter((l) => l.entryKind === entryKind);
  if (matching.length === 0) return null;

  const rank = (status: string): number => {
    if (status === 'INCIDENT') return 0;
    if (status === 'UNKNOWN') return 1;
    if (status === 'PUSHING') return 2;
    if (status === 'PUSHED' || status === 'MANUAL_DONE') return 3;
    if (status === 'XML_EXPORTED') return 4;
    return 5;
  };

  return [...matching].sort((a, b) => rank(a.status) - rank(b.status))[0] ?? null;
}

function outcomeBannerVariant(status: string): 'success' | 'warning' | 'destructive' | 'info' {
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

export interface TallyVoucherPreviewDialogProps {
  shipmentId: string | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  settings?: TallySettings | null;
  driftDiffs?: TallyDriftDiff[];
  onMutated?: () => void;
  onCompanySwitchWaitDetected?: () => void;
}

export function TallyVoucherPreviewDialog({
  shipmentId,
  open,
  onOpenChange,
  settings = null,
  driftDiffs = [],
  onMutated,
  onCompanySwitchWaitDetected,
}: TallyVoucherPreviewDialogProps) {
  const { hasPermission } = useAuth();
  const canPushPerm = hasPermission('tally.push');

  const [loading, setLoading] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [previews, setPreviews] = React.useState<TallyShipmentPreviews | null>(null);
  const [localSettings, setLocalSettings] = React.useState<TallySettings | null>(settings);
  const [activeTab, setActiveTab] = React.useState<EntryKind>('INVOICE');

  const [edits, setEdits] = React.useState<Record<EntryKind, EditableVoucherFields>>({
    INVOICE: { ...EMPTY_EDITS },
    BOE: { ...EMPTY_EDITS },
  });
  const [safetyReports, setSafetyReports] = React.useState<Record<EntryKind, TallySafetyReport | null>>({
    INVOICE: null,
    BOE: null,
  });
  const [checkingSafety, setCheckingSafety] = React.useState(false);
  const [exportingXml, setExportingXml] = React.useState(false);
  const [pushingSingle, setPushingSingle] = React.useState(false);
  const [pushingBoth, setPushingBoth] = React.useState(false);
  const [verifyingLogId, setVerifyingLogId] = React.useState<string | null>(null);

  const [xmlNotice, setXmlNotice] = React.useState<{
    fileName: string;
    remoteId: string;
    notice: string;
    tallyCompanyName: string;
  } | null>(null);

  const [pushOutcomes, setPushOutcomes] = React.useState<Record<EntryKind, TallyPushResult | null>>({
    INVOICE: null,
    BOE: null,
  });
  const [bothSummary, setBothSummary] = React.useState<string | null>(null);

  const [resetTarget, setResetTarget] = React.useState<TallyVoucherLog | null>(null);
  const [resetReason, setResetReason] = React.useState('');
  const [resettingLock, setResettingLock] = React.useState(false);

  const [manualDoneKind, setManualDoneKind] = React.useState<EntryKind | null>(null);
  const [manualVoucherNumber, setManualVoucherNumber] = React.useState('');
  const [manualVoucherDate, setManualVoucherDate] = React.useState('');
  const [manualNote, setManualNote] = React.useState('');
  const [markingManualDone, setMarkingManualDone] = React.useState(false);

  const [undoManualTarget, setUndoManualTarget] = React.useState<TallyVoucherLog | null>(null);
  const [undoManualReason, setUndoManualReason] = React.useState('');
  const [undoingManual, setUndoingManual] = React.useState(false);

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
      if (!shipmentId) return;
      setLoading(true);
      setLoadError(null);
      try {
        const currentSettings = settingsRef.current;
        const [prevRes, loadedSettings] = await Promise.all([
          tallyService.previewShipmentVouchers(shipmentId),
          currentSettings ? Promise.resolve(currentSettings) : tallyService.getSettings(),
        ]);
        setPreviews(prevRes);
        setLocalSettings(loadedSettings);
        if (!preserveEdits) {
          setEdits({
            INVOICE: editsFromPreview(prevRes.invoice),
            BOE: editsFromPreview(prevRes.boe),
          });
        }
      } catch (err) {
        if (isWaitingForCompanySwitchError(err)) {
          onCompanySwitchWaitDetectedRef.current?.();
        }
        setLoadError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoading(false);
      }
    },
    [shipmentId],
  );

  React.useEffect(() => {
    if (!open || !shipmentId) return;
    setActiveTab('INVOICE');
    setSafetyReports({ INVOICE: null, BOE: null });
    setXmlNotice(null);
    setPushOutcomes({ INVOICE: null, BOE: null });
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
  }, [loadPreviews, open, shipmentId]);

  const effectiveSettings = localSettings ?? settings;
  const livePushEnabled = Boolean(effectiveSettings?.livePushEnabled);

  const activePreview: TallyVoucherPreview | null =
    activeTab === 'INVOICE' ? (previews?.invoice ?? null) : (previews?.boe ?? null);
  const activeEdits = edits[activeTab];
  const activeSafety = safetyReports[activeTab];

  const invoiceLog = React.useMemo(
    () => findRelevantLog(previews?.logs, 'INVOICE'),
    [previews?.logs],
  );
  const boeLog = React.useMemo(
    () => findRelevantLog(previews?.logs, 'BOE'),
    [previews?.logs],
  );

  const incidentLogs = React.useMemo(
    () =>
      (previews?.logs ?? []).filter(
        (l) => l.status === 'INCIDENT' || (l.alteredCount ?? 0) > 0,
      ),
    [previews?.logs],
  );

  const invoiceBlockedByLog = Boolean(invoiceLog && LOCKED_LOG_STATUSES.has(invoiceLog.status));
  const boeBlockedByLog = Boolean(boeLog && LOCKED_LOG_STATUSES.has(boeLog.status));
  const activeBlockedByLog = activeTab === 'INVOICE' ? invoiceBlockedByLog : boeBlockedByLog;

  const updateField = (kind: EntryKind, field: keyof EditableVoucherFields, value: string) => {
    setEdits((prev) => ({
      ...prev,
      [kind]: {
        ...prev[kind],
        [field]: value,
      },
    }));
    setSafetyReports((prev) => ({
      ...prev,
      [kind]: null,
    }));
  };

  const handleResetToDefault = (kind: EntryKind) => {
    const source = kind === 'INVOICE' ? previews?.invoice : previews?.boe;
    setEdits((prev) => ({
      ...prev,
      [kind]: editsFromPreview(source),
    }));
    setSafetyReports((prev) => ({
      ...prev,
      [kind]: null,
    }));
  };

  const buildRequest = (kind: EntryKind): TallyPushRequest => {
    const preview = kind === 'INVOICE' ? previews?.invoice : previews?.boe;
    const current = edits[kind];
    return {
      shipmentId: shipmentId ?? '',
      entryKind: kind,
      voucherDate: current.voucherDate.trim(),
      voucherNumber: current.voucherNumber.trim(),
      primaryRefNo: current.primaryRefNo.trim(),
      boeRefNo: current.boeRefNo.trim(),
      narration: current.narration.trim(),
      expectedSourceHash: preview?.sourceHash ?? '',
    };
  };

  const handleRunSafetyCheck = async () => {
    if (!canPushPerm || !activePreview) return;
    setCheckingSafety(true);
    try {
      const report = await tallyService.runSafetyCheck(buildRequest(activeTab));
      setSafetyReports((prev) => ({ ...prev, [activeTab]: report }));
      if (report.canPush) {
        toast.success(`Safety checks passed for ${activeTab} voucher.`);
      } else if (report.canExportXml) {
        toast.info(`Offline XML export ready; live push checks reported blocking items.`);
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
      const res = await tallyService.exportVoucherXml(buildRequest(activeTab));
      const fileName = res.fileName || `tally-${activeTab.toLowerCase()}-${shipmentId}.xml`;
      if (res.xmlContent) {
        downloadXmlText(fileName, res.xmlContent);
      }
      setSafetyReports((prev) => ({ ...prev, [activeTab]: res.safetyReport }));
      setXmlNotice({
        fileName,
        remoteId: res.remoteId,
        notice: res.notice || 'Books period not verified (offline XML export)',
        tallyCompanyName:
          res.tallyCompanyName || effectiveSettings?.tallyCompanyName || '(Not configured)',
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

  const handlePushSingle = async () => {
    if (!canPushPerm || !activePreview || !livePushEnabled) return;
    setPushingSingle(true);
    try {
      const res = await tallyService.pushVoucher(buildRequest(activeTab));
      setPushOutcomes((prev) => ({ ...prev, [activeTab]: res }));
      if (res.safetyReport) {
        setSafetyReports((prev) => ({ ...prev, [activeTab]: res.safetyReport }));
      }
      if (res.status === 'PUSHED') {
        toast.success(res.message || `${activeTab} voucher pushed to Tally.`);
      } else if (res.status === 'UNKNOWN') {
        toast.warning(res.message || 'Push status UNKNOWN — run Verify in Tally.');
      } else {
        toast.error(res.message || `${activeTab} push returned ${res.status}.`);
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
    if (!canPushPerm || !previews?.invoice || !previews?.boe || !livePushEnabled) return;
    setPushingBoth(true);
    try {
      const res = await tallyService.pushBothVouchers(
        buildRequest('INVOICE'),
        buildRequest('BOE'),
      );
      setPushOutcomes({
        INVOICE: res.invoice ?? null,
        BOE: res.boe ?? null,
      });
      if (res.invoice?.safetyReport) {
        setSafetyReports((prev) => ({ ...prev, INVOICE: res.invoice!.safetyReport }));
      }
      if (res.boe?.safetyReport) {
        setSafetyReports((prev) => ({ ...prev, BOE: res.boe!.safetyReport }));
      }
      setBothSummary(res.summary || null);
      if (res.allSucceeded) {
        toast.success('Both Invoice and BOE vouchers pushed to Tally.');
      } else {
        toast.warning(res.summary || 'Push Both finished with per-voucher outcomes.');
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

  const handleVerifyLog = async (log: TallyVoucherLog) => {
    if (!canPushPerm) return;
    setVerifyingLogId(log.id);
    try {
      const res = await tallyService.verifyPushStatus(log.id);
      if (res.currentStatus === 'PUSHED') {
        toast.success(res.message || `Verified in Tally (${res.tallyVoucherNumber || res.remoteId})`);
      } else if (res.currentStatus === 'FAILED') {
        toast.info(res.message || 'Voucher absent in Tally; lock released.');
      } else {
        toast.warning(res.message || `Status: ${res.currentStatus}`);
      }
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
      await tallyService.resetPushLock(resetTarget.id, trimmed);
      toast.success('Push lock reset to RESET after verifying voucher absence in Tally.');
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
    if (!canPushPerm || !manualDoneKind || !shipmentId) return;
    const mutatedKind = manualDoneKind;
    setMarkingManualDone(true);
    try {
      const res = await tallyService.markManualEntryDone({
        shipmentId,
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
    const mutatedKind: EntryKind | null =
      undoManualTarget.entryKind === 'INVOICE'
        ? 'INVOICE'
        : undoManualTarget.entryKind === 'BOE'
          ? 'BOE'
          : null;
    setUndoingManual(true);
    try {
      await tallyService.undoManualEntryDone(undoManualTarget.id, trimmed);
      toast.success('Manual done status undone.');
      setSafetyReports((prev) =>
        mutatedKind ? { ...prev, [mutatedKind]: null } : { INVOICE: null, BOE: null },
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
    (activeSafety ? activeSafety.canExportXml : true);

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
    Boolean(previews?.eligible) &&
    Boolean(previews?.invoice) &&
    Boolean(previews?.boe) &&
    edits.INVOICE.voucherDate.trim().length > 0 &&
    edits.BOE.voucherDate.trim().length > 0 &&
    !invoiceBlockedByLog &&
    !boeBlockedByLog &&
    (safetyReports.INVOICE ? safetyReports.INVOICE.canPush : true) &&
    (safetyReports.BOE ? safetyReports.BOE.canPush : true) &&
    !pushingSingle &&
    !pushingBoth;

  const renderVoucherTabContent = (kind: EntryKind, preview: TallyVoucherPreview | null, errText: string) => {
    const fieldEdits = edits[kind];
    const kindLog = kind === 'INVOICE' ? invoiceLog : boeLog;
    const kindSafety = safetyReports[kind];
    const otherWarnings = (preview?.warnings ?? []).filter(
      (w) => w && w !== preview?.invoiceValueMismatchWarning,
    );

    const canVerifyKindLog =
      kindLog &&
      (kindLog.status === 'UNKNOWN' ||
        kindLog.status === 'INCIDENT' ||
        kindLog.status === 'XML_EXPORTED');
    const canResetKindLog =
      kindLog && (kindLog.status === 'PUSHED' || kindLog.status === 'INCIDENT');
    const isKindLocked = Boolean(kindLog && LOCKED_LOG_STATUSES.has(kindLog.status));
    const canUndoManualKindLog = kindLog?.status === 'MANUAL_DONE';

    const isManualNumbering =
      (preview?.numberingMethod ?? '').trim().toLowerCase().includes('manual') ||
      Boolean(
        kindSafety?.checks?.some(
          (c) => c.status === 'BLOCK' && c.message.toLowerCase().includes('manual numbering'),
        ),
      );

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
                <span className="font-mono text-muted-foreground">MID: {kindLog.tallyMasterId}</span>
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
              Already entered this {kind === 'INVOICE' ? 'Invoice' : 'BOE'} voucher directly in Tally Prime?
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
          <div className="rounded-md border border-info-border bg-info-subtle p-3 space-y-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold">
                Mark {kind === 'INVOICE' ? 'Invoice Entry' : 'BOE Entry'} as Done Manually
              </span>
              <span className="text-[11px] text-muted-foreground">
                Does not require Tally connectivity or delivery completion.
              </span>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor={`manual-voucher-no-${kind}`} className="text-xs">
                  Manual Voucher No. (optional)
                </Label>
                <Input
                  id={`manual-voucher-no-${kind}`}
                  value={manualVoucherNumber}
                  onChange={(e) => setManualVoucherNumber(e.target.value)}
                  placeholder="e.g. PUR-2026-01"
                  disabled={markingManualDone}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`manual-voucher-date-${kind}`} className="text-xs">
                  Manual Voucher Date (optional)
                </Label>
                <Input
                  id={`manual-voucher-date-${kind}`}
                  type="date"
                  value={manualVoucherDate}
                  onChange={(e) => setManualVoucherDate(e.target.value)}
                  disabled={markingManualDone}
                />
              </div>
            </div>
            <div className="space-y-1">
              <Label htmlFor={`manual-note-${kind}`} className="text-xs">
                Manual Note (optional)
              </Label>
              <Textarea
                id={`manual-note-${kind}`}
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
          <div className="rounded-md border border-warning-border bg-warning-subtle p-3 space-y-2">
            <div className="flex items-center gap-2 text-xs font-semibold">
              <AlertTriangle className="h-4 w-4 text-warning" />
              Undo Manual Done for {undoManualTarget.entryKind}
              {undoManualTarget.tallyVoucherNumber ? ` (Vch #${undoManualTarget.tallyVoucherNumber})` : ''}
            </div>
            <p className="text-xs text-muted-foreground">
              Returns this entry to the active queue so it can be pushed or exported later. No Tally connection required.
            </p>
            <div className="space-y-1">
              <Label htmlFor={`manual-undo-reason-${kind}`} className="text-xs">
                Undo Reason *
              </Label>
              <Textarea
                id={`manual-undo-reason-${kind}`}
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
            title={`Cannot build ${kind === 'INVOICE' ? 'Invoice Entry' : 'BOE Entry'} preview`}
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
            description="Voucher preview could not be loaded for this shipment."
          />
        </div>
      );
    }

    return (
      <div className="space-y-4">
        {preview.invoiceValueMismatchWarning && (
          <StatusBanner
            variant="warning"
            title="Invoice Value Cross-Check Warning (Non-blocking)"
            description={preview.invoiceValueMismatchWarning}
          />
        )}

        {preview.missingDeliveryDate && fieldEdits.voucherDate.trim() === '' && (
          <StatusBanner
            variant="warning"
            title="Delivery Date Missing"
            description="Shipment delivery date is empty. Enter a valid Voucher Date below before downloading XML or pushing to Tally."
          />
        )}

        {isManualNumbering && fieldEdits.voucherNumber.trim() === '' && (
          <StatusBanner
            variant="warning"
            title="Manual Voucher Number Required"
            description={`Voucher type "${preview.voucherType}" uses Manual numbering in Tally. Enter a Voucher Number below before downloading XML or pushing to Tally.`}
          />
        )}

        {otherWarnings.length > 0 && (
          <StatusBanner
            variant="warning"
            title="Mapping / Preview Warnings"
            description={otherWarnings.join(' • ')}
          />
        )}

        {logAndManualControls}

        {/* Editable Operator Fields */}
        <div className="rounded-md border border-border bg-card p-3 space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
              Editable Voucher Header &amp; Narration
            </span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => handleResetToDefault(kind)}
              className="h-7 gap-1 px-2 text-xs"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              Reset to Default
            </Button>
          </div>

          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div className="space-y-1">
              <Label htmlFor={`voucher-date-${kind}`} className="text-xs">
                Voucher Date
              </Label>
              <Input
                id={`voucher-date-${kind}`}
                type="date"
                value={fieldEdits.voucherDate}
                onChange={(e) => updateField(kind, 'voucherDate', e.target.value)}
                disabled={!canPushPerm}
              />
            </div>

            <div className="space-y-1">
              <div className="flex items-center justify-between gap-1">
                <Label htmlFor={`voucher-number-${kind}`} className="text-xs">
                  {isManualNumbering ? 'Voucher Number *' : 'Voucher Number'}
                </Label>
                {isManualNumbering && (
                  <Badge variant="warning" className="px-1.5 py-0 text-[10px]">
                    Manual
                  </Badge>
                )}
              </div>
              <Input
                id={`voucher-number-${kind}`}
                value={fieldEdits.voucherNumber}
                onChange={(e) => updateField(kind, 'voucherNumber', e.target.value)}
                placeholder={isManualNumbering ? 'e.g. IMP/26-27/001' : 'Auto-numbered by Tally'}
                disabled={!canPushPerm}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor={`primary-ref-${kind}`} className="text-xs">
                Primary Ref No
              </Label>
              <Input
                id={`primary-ref-${kind}`}
                value={fieldEdits.primaryRefNo}
                onChange={(e) => updateField(kind, 'primaryRefNo', e.target.value)}
                disabled={!canPushPerm}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor={`boe-ref-${kind}`} className="text-xs">
                BOE Ref No
              </Label>
              <Input
                id={`boe-ref-${kind}`}
                value={fieldEdits.boeRefNo}
                onChange={(e) => updateField(kind, 'boeRefNo', e.target.value)}
                disabled={!canPushPerm}
              />
            </div>
          </div>

          <div className="space-y-1">
            <Label htmlFor={`narration-${kind}`} className="text-xs">
              Narration
            </Label>
            <Textarea
              id={`narration-${kind}`}
              rows={2}
              value={fieldEdits.narration}
              onChange={(e) => updateField(kind, 'narration', e.target.value)}
              disabled={!canPushPerm}
              className="font-mono text-xs"
            />
          </div>
        </div>

        {/* Excel-style Preview Grid */}
        <div className="rounded-md border border-border overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Voucher Type</TableHead>
                <TableHead>Date</TableHead>
                <TableHead>Ledger</TableHead>
                <TableHead>Ref No</TableHead>
                <TableHead>Ref Type</TableHead>
                <TableHead>Dr/Cr</TableHead>
                <TableHead className="text-right">Amount (INR)</TableHead>
                <TableHead>Narration</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {preview.lines.map((line, idx) => {
                const rowRefNo =
                  kind === 'BOE' && line.drCr === 'Cr'
                    ? fieldEdits.boeRefNo
                    : fieldEdits.primaryRefNo;
                const amountDisplay = line.omittedInXml
                  ? line.amountLabel || '0 (omitted in XML)'
                  : formatWholeNumberINR(line.amountInr);
                return (
                  <TableRow
                    key={`${kind}-${idx}-${line.ledger}`}
                    className={line.omittedInXml ? 'bg-muted/30 text-muted-foreground' : undefined}
                  >
                    <TableCell className="whitespace-nowrap text-xs font-medium">
                      <div>{preview.voucherType}</div>
                      {fieldEdits.voucherNumber.trim() && (
                        <div className="font-mono text-[10px] text-muted-foreground">
                          Vch #{fieldEdits.voucherNumber.trim()}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-nowrap font-mono text-xs">
                      {fieldEdits.voucherDate || '—'}
                    </TableCell>
                    <TableCell className="text-xs font-medium">
                      {line.ledger || <span className="text-destructive">(Unmapped)</span>}
                    </TableCell>
                    <TableCell className="whitespace-nowrap font-mono text-xs">
                      {rowRefNo || '—'}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-xs">
                      {line.refType || '—'}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-xs font-semibold">
                      {line.drCr}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                      {amountDisplay}
                    </TableCell>
                    <TableCell className="max-w-[260px] text-[11px] text-muted-foreground break-words">
                      {fieldEdits.narration}
                    </TableCell>
                  </TableRow>
                );
              })}

              {/* Totals Row */}
              <TableRow className="bg-muted/50 font-semibold">
                <TableCell colSpan={5} className="text-xs">
                  Totals (Whole INR, Dr == Cr)
                </TableCell>
                <TableCell className="text-xs">
                  {preview.totalDrInr === preview.totalCrInr && preview.totalDrInr > 0 ? (
                    <Badge variant="success">Balanced</Badge>
                  ) : (
                    <Badge variant="destructive">Imbalanced</Badge>
                  )}
                </TableCell>
                <TableCell className="text-right font-mono text-xs whitespace-nowrap">
                  <div>Total Dr: {formatWholeNumberINR(preview.totalDrInr)}</div>
                  <div>Total Cr: {formatWholeNumberINR(preview.totalCrInr)}</div>
                </TableCell>
                <TableCell className="text-[11px] font-mono text-muted-foreground">
                  {preview.remoteId}
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>

        {/* Advisory Safety Check Panel */}
        <div className="rounded-md border border-border bg-muted/20 p-3 space-y-2.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h4 className="text-xs font-semibold">Pre-Flight Safety Check (Advisory)</h4>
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
                    <div className="text-[11px] text-muted-foreground break-words">
                      {chk.message}
                    </div>
                  </div>
                  <Badge variant={CHECK_STATUS_VARIANT[chk.status] ?? 'outline'} className="shrink-0">
                    {chk.status}
                  </Badge>
                </div>
              ))}
            </div>
          )}
        </div>

        {effectiveSettings?.aiFirewallEnabled !== false && (
          <TallyAIFirewallPanel
            targetKind="SHIPMENT_VOUCHER"
            targetId={shipmentId || ''}
            entryKind={kind}
            sourceHash={preview.sourceHash || ''}
            canPushPerm={canPushPerm}
            onChanged={() => void handleRunSafetyCheck()}
          />
        )}
      </div>
    );
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-5xl">
        <DialogHeader>
          <DialogTitle className="flex flex-wrap items-center gap-2">
            <span>Tally Voucher Preview &amp; Push Gate</span>
            {shipmentId && (
              <Badge variant="outline" className="font-mono text-xs">
                {shipmentId}
              </Badge>
            )}
            <Badge variant={livePushEnabled ? 'success' : 'secondary'}>
              {livePushEnabled ? 'Live Push Enabled (Phase 1b)' : 'XML Export Mode (Phase 1a)'}
            </Badge>
          </DialogTitle>
          <DialogDescription>
            Review Accounting-mode Dr/Cr vouchers, run pre-flight safety checks, export Tally XML, or push to Tally Prime.
          </DialogDescription>
        </DialogHeader>

        {loading ? (
          <LoadingState label="Building Tally voucher previews..." />
        ) : loadError ? (
          <StatusBanner
            variant="destructive"
            title="Failed to load voucher preview"
            description={loadError}
          />
        ) : previews ? (
          <div className="space-y-4">
            {!previews.eligible && (
              <StatusBanner
                variant="destructive"
                title={`Shipment not eligible: ${previews.ineligibleReason || 'Blocked'}`}
                description={
                  previews.ineligibleReason === 'Awaiting Delivery'
                    ? 'Delivery must be completed (all containers delivered or moved to our warehouse) before XML export or pushing to Tally (or disable "Require delivery done before Ready / Push" in Tally Settings). You can still mark vouchers as Done Manually below.'
                    : 'Resolve the BOE reconciliation or override block before exporting XML or pushing to Tally.'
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
                title={xmlNotice.notice}
                description={`Target Tally Company: ${xmlNotice.tallyCompanyName} • File: ${xmlNotice.fileName} • RemoteID: ${xmlNotice.remoteId}`}
              />
            )}

            {bothSummary && (
              <StatusBanner
                variant="info"
                title="Push Both Execution Summary"
                description={bothSummary}
              />
            )}

            {pushOutcomes.INVOICE && (
              <StatusBanner
                variant={outcomeBannerVariant(pushOutcomes.INVOICE.status)}
                title={`Invoice Entry: ${pushOutcomes.INVOICE.status}`}
                description={pushOutcomes.INVOICE.message}
              />
            )}

            {pushOutcomes.BOE && (
              <StatusBanner
                variant={outcomeBannerVariant(pushOutcomes.BOE.status)}
                title={`BOE Entry: ${pushOutcomes.BOE.status}`}
                description={pushOutcomes.BOE.message}
              />
            )}

            {resetTarget && (
              <div className="rounded-md border border-destructive/40 bg-destructive-subtle p-3 space-y-2">
                <div className="flex items-center gap-2 text-xs font-semibold text-destructive">
                  <AlertTriangle className="h-4 w-4" />
                  Reset Push Lock for {resetTarget.entryKind} ({resetTarget.remoteId})
                </div>
                <p className="text-xs text-muted-foreground">
                  Server verifies live in Tally that this REMOTEID is absent before transitioning the log to RESET.
                </p>
                <div className="space-y-1">
                  <Label htmlFor="preview-reset-reason" className="text-xs">
                    Reset Reason *
                  </Label>
                  <Textarea
                    id="preview-reset-reason"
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
              onValueChange={(val) => setActiveTab(val === 'BOE' ? 'BOE' : 'INVOICE')}
            >
              <TabsList>
                <TabsTrigger value="INVOICE">
                  1. Invoice Entry ({previews.invoice?.voucherType || effectiveSettings?.invoiceVoucherType || 'Purchase'})
                </TabsTrigger>
                <TabsTrigger value="BOE">
                  2. BOE Entry ({previews.boe?.voucherType || effectiveSettings?.boeVoucherType || 'Import Purchases'})
                </TabsTrigger>
              </TabsList>

              <TabsContent value="INVOICE">
                {renderVoucherTabContent('INVOICE', previews.invoice ?? null, previews.invoiceError ?? '')}
              </TabsContent>
              <TabsContent value="BOE">
                {renderVoucherTabContent('BOE', previews.boe ?? null, previews.boeError ?? '')}
              </TabsContent>
            </Tabs>
          </div>
        ) : null}

        <DialogFooter className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
          <div className="text-[11px] text-muted-foreground">
            {!canPushPerm
              ? 'Read-only access: tally.push permission is required to export XML or push vouchers.'
              : !livePushEnabled
                ? 'Phase 1a: Live push is disabled. Use Download Tally XML or ask an Administrator to enable Live Push.'
                : !activeSafety?.canPush
                  ? 'Run Safety Check on the active voucher before clicking Confirm & Push to Tally.'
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
              Download Tally XML
            </Button>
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
              Push Both
            </Button>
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
              Confirm &amp; Push to Tally
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
