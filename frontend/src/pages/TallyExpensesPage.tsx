import * as React from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import {
  AlertTriangle,
  CheckCircle2,
  Eye,
  GitCompareArrows,
  Link2,
  Loader2,
  Receipt,
  RefreshCw,
  RotateCcw,
  ScanSearch,
  Search,
} from 'lucide-react';
import { toast } from 'sonner';
import { TallyBatchExpensePreviewDialog } from '@/components/tally/TallyBatchExpensePreviewDialog';
import { TallyExpensePreviewDialog } from '@/components/tally/TallyExpensePreviewDialog';
import {
  TallyShipmentExpensesPanel,
  type SelectedBatchExpenseItem,
} from '@/components/tally/TallyShipmentExpensesPanel';
import {
  expenseRowHasStatus,
  expenseRowNeedsAttention,
  formatWholeINR,
  getExpenseEntryStatusMeta,
  groupExpenseRowsByCha,
  hasActiveOrPendingExpenseLog,
  isExpenseEntryBlockingBoth,
  isExpenseEntryLocked,
  isExpenseRowFinished,
  type BatchRunMode,
  type ShipmentExpenseGroup,
} from '@/components/tally/tally-expense-helpers';
import { isWaitingForCompanySwitchError } from '@/components/tally/tally-mapping-helpers';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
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
import { PageHeader } from '@/components/ui/page-header';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { EmptyState, ErrorState, LoadingState, StatusBanner } from '@/components/ui/state-view';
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
import { useCompany } from '@/contexts/CompanyContext';
import { useModuleSettings } from '@/contexts/ThemeContext';
import {
  FINISHED_ENTRY_STATUSES,
  tallyService,
  type TallyExpenseManualDoneRequest,
  type TallyExpenseQueueRow,
  type TallyExpenseScanMatch,
  type TallySettings,
} from '@/services/tally-service';

type ExpenseStatusFilter =
  | 'ALL'
  | 'READY'
  | 'NEEDS_MAPPING'
  | 'INELIGIBLE'
  | 'PENDING_XML'
  | 'PUSHED'
  | 'MANUAL_DONE'
  | 'ATTENTION'
  | 'DRIFT';

type ExpenseModeFilter = 'ALL' | 'DIRECT' | 'CHA';
type ManualExpenseKindChoice = 'EXPENSE_BILL' | 'EXPENSE_CHA_REIMB' | 'BOTH';

function matchesExpenseQueueSearch(row: TallyExpenseQueueRow, query: string): boolean {
  if (!query) return true;
  const haystack = [
    row.expenseInvoiceId,
    row.invoiceNo,
    row.serviceProviderName,
    row.clearingAgentName,
    row.chaReimburseInvoiceNo,
    row.shipmentInvoiceNo,
    row.shipmentId,
    row.beNumber,
    row.supplierName,
    row.supplierShortName,
  ]
    .join(' ')
    .toLowerCase();
  return haystack.includes(query);
}

function scanMatchKey(match: TallyExpenseScanMatch): string {
  return `${match.expenseInvoiceId}::${match.entryKind}`;
}

export function TallyExpensesPage() {
  const { hasPermission } = useAuth();
  const canPush = hasPermission('tally.push');
  const { isSwitching } = useCompany();
  const [searchParams, setSearchParams] = useSearchParams();

  const queryExpenseId = (searchParams.get('expenseInvoiceId') ?? '').trim();
  const queryShipmentId = (searchParams.get('shipmentId') ?? '').trim();

  const [viewMode, setViewMode] = React.useState<'ALL' | 'BY_SHIPMENT'>(() =>
    queryShipmentId && !queryExpenseId ? 'BY_SHIPMENT' : 'ALL',
  );
  const [selectedShipmentId, setSelectedShipmentId] = React.useState<string>(queryShipmentId);
  const [batchDialogState, setBatchDialogState] = React.useState<{
    shipment: ShipmentExpenseGroup;
    items: SelectedBatchExpenseItem[];
  } | null>(null);

  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [settings, setSettings] = React.useState<TallySettings | null>(null);
  const [rows, setRows] = React.useState<TallyExpenseQueueRow[]>([]);

  const [search, setSearch] = React.useState('');
  const [statusFilter, setStatusFilter] = React.useState<ExpenseStatusFilter>('ALL');
  const [modeFilter, setModeFilter] = React.useState<ExpenseModeFilter>('ALL');
  const [hideFinished, setHideFinished] = React.useState(true);
  const [showLegacy, setShowLegacy] = React.useState(false);

  const { itemsPerPage: pageSizeSetting } = useModuleSettings('tallyPush');
  const [pageSizeOverride, setPageSizeOverride] = React.useState<number | null>(null);
  const pageSize = pageSizeOverride ?? (pageSizeSetting > 0 ? pageSizeSetting : 10);
  const [currentPage, setCurrentPage] = React.useState(1);

  const [finishedPageSizeOverride, setFinishedPageSizeOverride] = React.useState<number | null>(
    null,
  );
  const finishedPageSize =
    finishedPageSizeOverride ?? (pageSizeSetting > 0 ? pageSizeSetting : 10);
  const [finishedPage, setFinishedPage] = React.useState(1);

  const [previewExpenseId, setPreviewExpenseId] = React.useState<string | null>(
    queryExpenseId || null,
  );
  const [driftDialogRow, setDriftDialogRow] = React.useState<TallyExpenseQueueRow | null>(null);

  const [openMarkMenuId, setOpenMarkMenuId] = React.useState<string | null>(null);
  const [quickMarkTarget, setQuickMarkTarget] = React.useState<{
    row: TallyExpenseQueueRow;
    entryKind: ManualExpenseKindChoice;
  } | null>(null);
  const [quickMarkVoucherNo, setQuickMarkVoucherNo] = React.useState('');
  const [quickMarkVoucherDate, setQuickMarkVoucherDate] = React.useState('');
  const [quickMarkNote, setQuickMarkNote] = React.useState('');
  const [quickMarking, setQuickMarking] = React.useState(false);

  const [undoDialogState, setUndoDialogState] = React.useState<{
    row: TallyExpenseQueueRow;
    entryKind: 'EXPENSE_BILL' | 'EXPENSE_CHA_REIMB';
  } | null>(null);
  const [undoReason, setUndoReason] = React.useState('');
  const [undoingManual, setUndoingManual] = React.useState(false);

  const [scanningMatches, setScanningMatches] = React.useState(false);
  const [scanDialogOpen, setScanDialogOpen] = React.useState(false);
  const [scanMatches, setScanMatches] = React.useState<TallyExpenseScanMatch[]>([]);
  const [selectedMatchKeys, setSelectedMatchKeys] = React.useState<Set<string>>(new Set());
  const [confirmingScanMatches, setConfirmingScanMatches] = React.useState(false);

  const [pushInProgressDuringSwitch, setPushInProgressDuringSwitch] = React.useState(false);
  const [waitingForCompanySwitch, setWaitingForCompanySwitch] = React.useState(false);

  const prevQueryShipmentIdRef = React.useRef(queryShipmentId);

  React.useEffect(() => {
    if (queryExpenseId) {
      setPreviewExpenseId(queryExpenseId);
      setViewMode('ALL');
    }
  }, [queryExpenseId]);

  React.useEffect(() => {
    if (prevQueryShipmentIdRef.current !== queryShipmentId) {
      prevQueryShipmentIdRef.current = queryShipmentId;
      setSelectedShipmentId(queryShipmentId);
      if (queryShipmentId && !queryExpenseId) {
        setViewMode('BY_SHIPMENT');
      }
    }
  }, [queryShipmentId, queryExpenseId]);

  React.useEffect(() => {
    if (!isSwitching) {
      setPushInProgressDuringSwitch(false);
      return;
    }
    let active = true;
    void tallyService
      .isPushInProgress()
      .then((busy) => {
        if (active) setPushInProgressDuringSwitch(Boolean(busy));
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [isSwitching]);

  const loadSeqRef = React.useRef(0);

  const loadQueue = React.useCallback(async (background = false) => {
    const reqSeq = ++loadSeqRef.current;
    if (background) {
      setRefreshing(true);
    } else {
      setLoading(true);
    }
    setLoadError(null);
    try {
      const [loadedSettings, loadedRows] = await Promise.all([
        tallyService.getSettings(),
        tallyService.listEligibleExpenseInvoices(''),
      ]);
      if (reqSeq !== loadSeqRef.current) return;
      setSettings(loadedSettings);
      setRows(loadedRows ?? []);
      setWaitingForCompanySwitch(false);
    } catch (err) {
      if (reqSeq !== loadSeqRef.current) return;
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      const message = err instanceof Error ? err.message : String(err);
      setLoadError(message);
      if (background) {
        toast.error(message);
      }
    } finally {
      if (reqSeq === loadSeqRef.current) {
        setLoading(false);
        setRefreshing(false);
      }
    }
  }, []);

  React.useEffect(() => {
    void loadQueue(false);
  }, [loadQueue]);

  const handleOpenPreview = (expenseInvoiceId: string) => {
    setPreviewExpenseId(expenseInvoiceId);
  };

  const handleViewModeChange = (next: string) => {
    const nextMode: 'ALL' | 'BY_SHIPMENT' = next === 'BY_SHIPMENT' ? 'BY_SHIPMENT' : 'ALL';
    setViewMode(nextMode);
    if (nextMode === 'ALL' && searchParams.has('shipmentId')) {
      const nextParams = new URLSearchParams(searchParams);
      nextParams.delete('shipmentId');
      setSearchParams(nextParams, { replace: true });
    } else if (
      nextMode === 'BY_SHIPMENT' &&
      selectedShipmentId &&
      searchParams.get('shipmentId') !== selectedShipmentId
    ) {
      const nextParams = new URLSearchParams(searchParams);
      nextParams.set('shipmentId', selectedShipmentId);
      setSearchParams(nextParams, { replace: true });
    }
  };

  const handleSelectShipmentId = (shipmentId: string) => {
    setSelectedShipmentId(shipmentId);
    const nextParams = new URLSearchParams(searchParams);
    if (shipmentId) {
      nextParams.set('shipmentId', shipmentId);
    } else {
      nextParams.delete('shipmentId');
    }
    setSearchParams(nextParams, { replace: true });
  };

  const handlePreviewOpenChange = (open: boolean) => {
    if (!open) {
      setPreviewExpenseId(null);
      if (searchParams.has('expenseInvoiceId')) {
        const next = new URLSearchParams(searchParams);
        next.delete('expenseInvoiceId');
        setSearchParams(next, { replace: true });
      }
    }
  };

  const handleShowLegacyChange = (checked: boolean) => {
    setShowLegacy(checked);
    setCurrentPage(1);
  };

  const handleHideFinishedChange = (checked: boolean) => {
    setHideFinished(checked);
    setCurrentPage(1);
    if (checked && statusFilter === 'PUSHED') {
      setStatusFilter('ALL');
    }
  };

  const handleModeFilterChange = (value: ExpenseModeFilter) => {
    setModeFilter(value);
    setCurrentPage(1);
  };

  const handleStatusFilterChange = (value: ExpenseStatusFilter) => {
    setStatusFilter(value);
    setCurrentPage(1);
  };

  const openQuickMarkDialog = (row: TallyExpenseQueueRow, entryKind: ManualExpenseKindChoice) => {
    setOpenMarkMenuId(null);
    setQuickMarkTarget({ row, entryKind });
    setQuickMarkVoucherNo('');
    setQuickMarkVoucherDate('');
    setQuickMarkNote('');
  };

  const handleConfirmQuickMarkDone = async () => {
    if (!canPush || !quickMarkTarget) return;
    setQuickMarking(true);
    try {
      const res = await tallyService.markExpenseManualDone({
        expenseInvoiceId: quickMarkTarget.row.expenseInvoiceId,
        entryKind: quickMarkTarget.entryKind,
        tallyVoucherNumber: quickMarkVoucherNo.trim(),
        voucherDate: quickMarkVoucherDate.trim(),
        note: quickMarkNote.trim(),
      });
      toast.success(res.message || 'Marked manual expense entry done.');
      setQuickMarkTarget(null);
      await loadQueue(true);
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setQuickMarking(false);
    }
  };

  const openUndoDialogForRow = (row: TallyExpenseQueueRow) => {
    const defaultKind: 'EXPENSE_BILL' | 'EXPENSE_CHA_REIMB' =
      row.billStatus === 'MANUAL_DONE' ? 'EXPENSE_BILL' : 'EXPENSE_CHA_REIMB';
    setUndoDialogState({ row, entryKind: defaultKind });
    setUndoReason('');
  };

  const handleConfirmUndoManual = async () => {
    if (!canPush || !undoDialogState) return;
    const trimmed = undoReason.trim();
    if (!trimmed) {
      toast.error('Undo reason is required.');
      return;
    }
    const logId =
      undoDialogState.entryKind === 'EXPENSE_BILL'
        ? undoDialogState.row.billLogId
        : undoDialogState.row.chaLogId;
    if (!logId) {
      toast.error('Missing expense voucher log ID for manual entry undo.');
      return;
    }
    setUndoingManual(true);
    try {
      await tallyService.undoExpenseManualDone(logId, trimmed);
      toast.success('Manual done status undone.');
      setUndoDialogState(null);
      setUndoReason('');
      await loadQueue(true);
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUndoingManual(false);
    }
  };

  const activeQueuePool = React.useMemo(
    () =>
      rows.filter((row) => {
        if (!showLegacy && row.isLegacy && !hasActiveOrPendingExpenseLog(row)) {
          return false;
        }
        if (hideFinished && isExpenseRowFinished(row)) {
          return false;
        }
        return true;
      }),
    [rows, showLegacy, hideFinished],
  );

  const filteredRows = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    const matched = activeQueuePool.filter((row) => {
      if (!matchesExpenseQueueSearch(row, q)) return false;

      if (modeFilter === 'DIRECT' && row.isPaidByClearingAgent) return false;
      if (modeFilter === 'CHA' && !row.isPaidByClearingAgent) return false;

      switch (statusFilter) {
        case 'READY':
          return row.eligible && !row.needsMapping;
        case 'NEEDS_MAPPING':
          return row.needsMapping;
        case 'INELIGIBLE':
          return !row.eligible;
        case 'PENDING_XML':
          return expenseRowHasStatus(row, 'XML_EXPORTED');
        case 'PUSHED':
          return expenseRowHasStatus(row, 'PUSHED');
        case 'MANUAL_DONE':
          return expenseRowHasStatus(row, 'MANUAL_DONE');
        case 'ATTENTION':
          return expenseRowNeedsAttention(row);
        case 'DRIFT':
          return row.changedAfterPush;
        default:
          return true;
      }
    });
    return groupExpenseRowsByCha(matched);
  }, [activeQueuePool, search, modeFilter, statusFilter]);

  const totalPages = Math.max(1, Math.ceil(filteredRows.length / pageSize));
  const safePage = Math.min(currentPage, totalPages);
  const startIndex = (safePage - 1) * pageSize;
  const pagedRows = React.useMemo(
    () => filteredRows.slice(startIndex, startIndex + pageSize),
    [filteredRows, startIndex, pageSize],
  );

  const finishedAllRows = React.useMemo(() => rows.filter(isExpenseRowFinished), [rows]);

  const filteredFinishedRows = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return finishedAllRows.filter((row) => {
      if (!matchesExpenseQueueSearch(row, q)) return false;
      if (modeFilter === 'DIRECT' && row.isPaidByClearingAgent) return false;
      if (modeFilter === 'CHA' && !row.isPaidByClearingAgent) return false;
      return true;
    });
  }, [finishedAllRows, search, modeFilter]);

  const finishedTotalPages = Math.max(1, Math.ceil(filteredFinishedRows.length / finishedPageSize));
  const safeFinishedPage = Math.min(finishedPage, finishedTotalPages);
  const finishedStartIndex = (safeFinishedPage - 1) * finishedPageSize;
  const pagedFinishedRows = React.useMemo(
    () => filteredFinishedRows.slice(finishedStartIndex, finishedStartIndex + finishedPageSize),
    [filteredFinishedRows, finishedStartIndex, finishedPageSize],
  );

  React.useEffect(() => {
    setCurrentPage(1);
  }, [search, statusFilter, modeFilter, pageSize, hideFinished, showLegacy]);

  React.useEffect(() => {
    setFinishedPage(1);
  }, [search, modeFilter, finishedPageSize]);

  React.useEffect(() => {
    setCurrentPage((prev) => Math.min(prev, totalPages));
  }, [totalPages]);

  React.useEffect(() => {
    setFinishedPage((prev) => Math.min(prev, finishedTotalPages));
  }, [finishedTotalPages]);

  const legacyHiddenCount = React.useMemo(
    () =>
      rows.filter(
        (r) =>
          r.isLegacy &&
          !hasActiveOrPendingExpenseLog(r) &&
          !(hideFinished && isExpenseRowFinished(r)),
      ).length,
    [rows, hideFinished],
  );

  const metrics = React.useMemo(() => {
    let readyCount = 0;
    let needsMappingCount = 0;
    let pendingXmlCount = 0;
    let attentionCount = 0;
    let activeDriftCount = 0;
    for (const r of activeQueuePool) {
      if (r.eligible && !r.needsMapping) readyCount += 1;
      if (r.needsMapping) needsMappingCount += 1;
      if (expenseRowHasStatus(r, 'XML_EXPORTED')) pendingXmlCount += 1;
      if (expenseRowNeedsAttention(r)) attentionCount += 1;
      if (r.changedAfterPush) activeDriftCount += 1;
    }
    const driftCount = rows.filter((r) => r.changedAfterPush).length;
    return {
      total: activeQueuePool.length,
      readyCount,
      needsMappingCount,
      pendingXmlCount,
      finishedCount: finishedAllRows.length,
      attentionCount,
      activeDriftCount,
      driftCount,
    };
  }, [activeQueuePool, finishedAllRows.length, rows]);

  const handleScanTallyAndMatch = async () => {
    setScanningMatches(true);
    try {
      const visibleIds = filteredRows.map((r) => r.expenseInvoiceId);
      const matches = await tallyService.scanTallyExpenseMatches(visibleIds);
      setScanMatches(matches ?? []);
      setSelectedMatchKeys(new Set((matches ?? []).map(scanMatchKey)));
      setScanDialogOpen(true);
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setScanningMatches(false);
    }
  };

  const toggleScanMatchSelection = (key: string) => {
    setSelectedMatchKeys((prev) => {
      const next = new Set(prev);
      if (next.has(key)) {
        next.delete(key);
      } else {
        next.add(key);
      }
      return next;
    });
  };

  const handleConfirmScanMatches = async () => {
    if (!canPush) return;
    const selected = scanMatches.filter((m) => selectedMatchKeys.has(scanMatchKey(m)));
    if (selected.length === 0) {
      toast.error('Select at least one matched voucher to mark as Manual Done.');
      return;
    }
    setConfirmingScanMatches(true);
    try {
      const payload: TallyExpenseManualDoneRequest[] = selected.map((m) => ({
        expenseInvoiceId: m.expenseInvoiceId,
        entryKind: m.entryKind,
        tallyMasterId: m.tallyMasterId,
        tallyVoucherNumber: m.tallyVoucherNumber,
        voucherDate: m.tallyVoucherDate,
        note: `Matched in Tally (${m.matchedBy}: ${m.tallyVoucherType} #${m.tallyVoucherNumber})`,
      }));
      const res = await tallyService.bulkMarkExpenseManualDone(payload);
      if (res.errors && res.errors.length > 0) {
        const prefix = res.message || `Marked ${res.markedCount} with ${res.errors.length} error(s)`;
        toast.warning(`${prefix}: ${res.errors[0]}`);
      } else {
        toast.success(res.message || `Marked ${res.markedCount} voucher(s) as Manual Done.`);
      }
      setScanDialogOpen(false);
      await loadQueue(true);
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setConfirmingScanMatches(false);
    }
  };

  const selectedPreviewRow = React.useMemo(
    () => rows.find((r) => r.expenseInvoiceId === previewExpenseId) ?? null,
    [previewExpenseId, rows],
  );

  const showWaitingBanner =
    (isSwitching && pushInProgressDuringSwitch) || waitingForCompanySwitch;

  const livePushEnabled = Boolean(settings?.livePushEnabled);
  const batchRunMode: BatchRunMode = livePushEnabled ? 'LIVE' : 'XML';

  return (
    <div className="space-y-6">
      <PageHeader
        title="Expense Vouchers"
        description="Inspect eligible import expense invoices, verify Accounting-mode Expenses Journal & CHA reimbursement previews, match existing Tally entries, export XML, or push live."
        badge={
          <Badge variant={livePushEnabled ? 'success' : 'secondary'}>
            {livePushEnabled ? 'Live Push Enabled (Phase 1b)' : 'XML Export Mode (Phase 1a)'}
          </Badge>
        }
        actions={
          <>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={loading || scanningMatches}
              onClick={() => void handleScanTallyAndMatch()}
              className="gap-1.5"
            >
              {scanningMatches ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <ScanSearch className="h-4 w-4" />
              )}
              Scan Tally &amp; Match
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={loading || refreshing}
              onClick={() => void loadQueue(true)}
              className="gap-1.5"
            >
              <RefreshCw className={`h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} />
              Refresh
            </Button>
            <Button variant="outline" size="sm" asChild>
              <Link to="/tally-mapping" className="gap-1.5">
                <Link2 className="h-4 w-4" />
                Tally Name Mapping
              </Link>
            </Button>
          </>
        }
      />

      {showWaitingBanner && (
        <StatusBanner
          variant="warning"
          title="Waiting for Tally push to finish"
          description="A live Tally voucher push is completing before switching company databases."
        />
      )}

      {!canPush && (
        <StatusBanner
          variant="info"
          title="Read-only Tally queue access"
          description="You can inspect the queue, preview vouchers, and scan Tally matches, but tally.push permission is required to confirm bulk matches, export XML, mark done, undo, or push vouchers."
        />
      )}

      {loading ? (
        <LoadingState label="Loading Tally expense voucher queue..." />
      ) : loadError ? (
        <ErrorState
          title="Failed to load Tally expense queue"
          message={loadError}
          onRetry={() => void loadQueue(false)}
        />
      ) : (
        <>
          {/* 5 KPI Summary Cards */}
          <div
            role="region"
            aria-label="Expense KPI summary"
            className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5"
          >
            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Ready</CardDescription>
                <CardTitle className="text-2xl font-bold">{metrics.readyCount}</CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                of {metrics.total} active queue invoices
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Needs Mapping</CardDescription>
                <CardTitle
                  className={`text-2xl font-bold ${
                    metrics.needsMappingCount > 0 ? 'text-amber-600 dark:text-amber-400' : ''
                  }`}
                >
                  {metrics.needsMappingCount}
                </CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                Unmapped vendor, CHA, or expense type
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Finished</CardDescription>
                <CardTitle className="text-2xl font-bold text-emerald-600 dark:text-emerald-400">
                  {metrics.finishedCount}
                </CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                Required Bill / CHA vouchers completed
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Attention Needed</CardDescription>
                <CardTitle
                  className={`text-2xl font-bold ${
                    metrics.attentionCount > 0 ? 'text-destructive' : ''
                  }`}
                >
                  {metrics.attentionCount}
                </CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                Unknown, incident, or failed entries
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Drift Detected</CardDescription>
                <CardTitle
                  className={`text-2xl font-bold ${
                    metrics.driftCount > 0 ? 'text-amber-600 dark:text-amber-400' : ''
                  }`}
                >
                  {metrics.driftCount}
                </CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                Source fields changed after push
              </CardContent>
            </Card>
          </div>

          {/* View Mode Tabs */}
          <Tabs value={viewMode} onValueChange={handleViewModeChange} className="space-y-4">
            <TabsList>
              <TabsTrigger value="ALL">All Invoices</TabsTrigger>
              <TabsTrigger value="BY_SHIPMENT">By Shipment</TabsTrigger>
            </TabsList>

            <TabsContent value="ALL" className="space-y-6">
              {/* Search, Toggles and Filter Bar */}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="relative w-full sm:w-80">
              <Search className="absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
              <Input
                aria-label="Search expense vouchers"
                className="pl-8"
                placeholder="Search vendor inv, provider, CHA, shipment inv, BOE..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>

            <div className="flex flex-wrap items-center gap-4">
              <label
                htmlFor="toggle-show-legacy"
                className="flex cursor-pointer items-center gap-2 text-xs font-medium text-foreground"
              >
                <Switch
                  id="toggle-show-legacy"
                  checked={showLegacy}
                  onCheckedChange={handleShowLegacyChange}
                />
                <span>
                  Show legacy
                  {legacyHiddenCount > 0 && !showLegacy ? ` (${legacyHiddenCount})` : ''}
                </span>
              </label>

              <label
                htmlFor="toggle-hide-finished"
                className="flex cursor-pointer items-center gap-2 text-xs font-medium text-foreground"
              >
                <Switch
                  id="toggle-hide-finished"
                  checked={hideFinished}
                  onCheckedChange={handleHideFinishedChange}
                />
                <span>Hide finished</span>
              </label>

              <Select
                value={modeFilter}
                onValueChange={(v) => handleModeFilterChange(v as ExpenseModeFilter)}
              >
                <SelectTrigger className="w-48" aria-label="Filter by payment mode">
                  <SelectValue placeholder="Payment mode" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">All Modes</SelectItem>
                  <SelectItem value="DIRECT">Direct Only</SelectItem>
                  <SelectItem value="CHA">CHA Reimbursement Only</SelectItem>
                </SelectContent>
              </Select>

              <Select
                value={statusFilter}
                onValueChange={(v) => handleStatusFilterChange(v as ExpenseStatusFilter)}
              >
                <SelectTrigger className="w-56" aria-label="Filter queue by status">
                  <SelectValue placeholder="Filter by status" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">All Statuses ({activeQueuePool.length})</SelectItem>
                  <SelectItem value="READY">Ready ({metrics.readyCount})</SelectItem>
                  <SelectItem value="NEEDS_MAPPING">
                    Needs Mapping ({metrics.needsMappingCount})
                  </SelectItem>
                  <SelectItem value="INELIGIBLE">Blocked / Ineligible</SelectItem>
                  <SelectItem value="PENDING_XML">
                    Pending XML Export ({metrics.pendingXmlCount})
                  </SelectItem>
                  <SelectItem value="PUSHED" disabled={hideFinished}>
                    {hideFinished ? 'Pushed Entries (Hidden)' : 'Pushed Entries'}
                  </SelectItem>
                  <SelectItem value="MANUAL_DONE">Manual Done Entries</SelectItem>
                  <SelectItem value="ATTENTION">
                    Attention Needed ({metrics.attentionCount})
                  </SelectItem>
                  <SelectItem value="DRIFT">Drift Detected ({metrics.activeDriftCount})</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          {/* Expense Voucher Queue Table */}
          <Card>
            <CardHeader className="pb-3">
              <CardTitle className="text-base">Expense Voucher Queue</CardTitle>
              <CardDescription>
                Target Tally Company:{' '}
                <span className="font-medium text-foreground">
                  {settings?.tallyCompanyName || 'Not configured'}
                </span>
                {settings?.expenseGoLiveDate
                  ? ` • Go-live date: ${settings.expenseGoLiveDate}`
                  : ''}
                {settings?.tallyLockDate ? ` • Books lock date: ${settings.tallyLockDate}` : ''}
              </CardDescription>
            </CardHeader>
            <CardContent>
              {filteredRows.length === 0 ? (
                <EmptyState
                  icon={Receipt}
                  title="No matching expense invoices in Tally queue"
                  description={
                    rows.length === 0
                      ? 'Expense invoices appear here once entered under Shipments -> Expenses.'
                      : 'Try adjusting your search query, mode/status filters, or the Show legacy / Hide finished toggles.'
                  }
                />
              ) : (
                <div className="overflow-x-auto rounded-md border">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Vendor Invoice</TableHead>
                        <TableHead>Service Provider</TableHead>
                        <TableHead>Shipment Inv / BOE</TableHead>
                        <TableHead className="text-right">Base (INR)</TableHead>
                        <TableHead className="text-right">GST (INR)</TableHead>
                        <TableHead className="text-right">TDS (INR)</TableHead>
                        <TableHead className="text-right">Net Payable (INR)</TableHead>
                        <TableHead>Bill Status</TableHead>
                        <TableHead>CHA Transfer Status</TableHead>
                        <TableHead>Drift</TableHead>
                        <TableHead stickyActions className="text-right">
                          Actions
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {pagedRows.map((row) => {
                        const billMeta = getExpenseEntryStatusMeta(
                          row.billStatus,
                          row.billVoucherNumber,
                        );
                        const chaMeta = getExpenseEntryStatusMeta(
                          row.chaStatus,
                          row.chaVoucherNumber,
                        );
                        const allLocked = row.isPaidByClearingAgent
                          ? isExpenseEntryLocked(row.billStatus) &&
                            isExpenseEntryLocked(row.chaStatus)
                          : isExpenseEntryLocked(row.billStatus);
                        const isChaGrouped =
                          row.isPaidByClearingAgent &&
                          (row.chaGroupCount ?? 0) > 1 &&
                          Boolean(row.chaReimburseInvoiceNo);

                        return (
                          <TableRow
                            key={row.expenseInvoiceId}
                            className={isChaGrouped ? 'border-l-2 border-l-info' : undefined}
                          >
                            <TableCell>
                              <div className="font-semibold text-foreground">
                                {row.invoiceNo || row.expenseInvoiceId}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                {row.invoiceDate || '—'}
                              </div>
                              <div className="mt-1 flex flex-wrap items-center gap-1">
                                {!row.eligible ? (
                                  <Badge
                                    variant="destructive"
                                    title={row.ineligibleReason || row.eligibilityBadge}
                                  >
                                    {row.eligibilityBadge || row.ineligibleReason || 'Blocked'}
                                  </Badge>
                                ) : row.needsMapping ? (
                                  <Badge
                                    variant="warning"
                                    title={(row.mappingIssues ?? []).join('; ')}
                                  >
                                    Needs Mapping
                                  </Badge>
                                ) : (
                                  <Badge variant="success">
                                    {row.eligibilityBadge || 'Ready'}
                                  </Badge>
                                )}
                                {row.isLegacy && <Badge variant="outline">Legacy</Badge>}
                              </div>
                            </TableCell>

                            <TableCell>
                              <div
                                className="max-w-48 truncate font-medium"
                                title={row.serviceProviderName}
                              >
                                {row.serviceProviderName || '—'}
                              </div>
                              {row.isPaidByClearingAgent && (
                                <div className="mt-1 flex flex-col items-start gap-1">
                                  <Badge variant="secondary" className="text-[10px]">
                                    CHA: {row.clearingAgentName || row.clearingAgentId}
                                  </Badge>
                                  {isChaGrouped ? (
                                    <Badge variant="info" className="text-[10px]">
                                      CHA {row.chaReimburseInvoiceNo} · {row.chaGroupIndex} of{' '}
                                      {row.chaGroupCount}
                                    </Badge>
                                  ) : row.chaReimburseInvoiceNo ? (
                                    <span className="font-mono text-[11px] text-muted-foreground">
                                      CHA Inv: {row.chaReimburseInvoiceNo}
                                    </span>
                                  ) : null}
                                </div>
                              )}
                            </TableCell>

                            <TableCell>
                              <div className="font-mono text-xs font-medium">
                                {row.shipmentInvoiceNo || row.shipmentId || '—'}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                {row.shipmentMode ? `${row.shipmentMode} • ` : ''}
                                {row.beNumber ? `BOE ${row.beNumber}` : 'No BOE linked'}
                              </div>
                            </TableCell>

                            <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                              {formatWholeINR(row.baseAmountInr)}
                            </TableCell>

                            <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                              {formatWholeINR(row.gstAmountInr)}
                            </TableCell>

                            <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                              {formatWholeINR(row.tdsAmountInr)}
                            </TableCell>

                            <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                              {formatWholeINR(row.netPayableInr)}
                            </TableCell>

                            <TableCell>
                              <Badge variant={billMeta.variant}>{billMeta.label}</Badge>
                            </TableCell>

                            <TableCell>
                              {row.isPaidByClearingAgent ? (
                                <Badge variant={chaMeta.variant}>{chaMeta.label}</Badge>
                              ) : (
                                <span className="text-xs text-muted-foreground">N/A</span>
                              )}
                            </TableCell>

                            <TableCell>
                              {row.changedAfterPush ? (
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="sm"
                                  onClick={() => setDriftDialogRow(row)}
                                  className="h-6 gap-1 border-amber-500/50 bg-amber-500/10 px-2 text-[11px] text-amber-700 hover:bg-amber-500/20 dark:text-amber-300"
                                >
                                  <GitCompareArrows className="h-3 w-3" />
                                  Changed after push
                                </Button>
                              ) : (
                                <span className="text-xs text-muted-foreground">—</span>
                              )}
                            </TableCell>

                            <TableCell className="text-right">
                              <div className="inline-flex items-center justify-end gap-1.5">
                                <Popover
                                  open={openMarkMenuId === row.expenseInvoiceId}
                                  onOpenChange={(open) =>
                                    setOpenMarkMenuId(open ? row.expenseInvoiceId : null)
                                  }
                                >
                                  <PopoverTrigger asChild>
                                    <Button
                                      type="button"
                                      variant="outline"
                                      size="icon"
                                      disabled={!canPush || allLocked}
                                      aria-label="Mark Done"
                                      title="Mark Done"
                                      className="h-8 w-8"
                                    >
                                      <CheckCircle2 className="h-4 w-4" />
                                    </Button>
                                  </PopoverTrigger>
                                  <PopoverContent align="end" className="w-44 p-1">
                                    <div className="flex flex-col gap-0.5">
                                      <Button
                                        type="button"
                                        variant="ghost"
                                        size="sm"
                                        disabled={isExpenseEntryLocked(row.billStatus)}
                                        onClick={() =>
                                          openQuickMarkDialog(row, 'EXPENSE_BILL')
                                        }
                                        className="justify-start text-xs"
                                      >
                                        Bill Done
                                      </Button>
                                      {row.isPaidByClearingAgent && (
                                        <>
                                          <Button
                                            type="button"
                                            variant="ghost"
                                            size="sm"
                                            disabled={isExpenseEntryLocked(row.chaStatus)}
                                            onClick={() =>
                                              openQuickMarkDialog(row, 'EXPENSE_CHA_REIMB')
                                            }
                                            className="justify-start text-xs"
                                          >
                                            CHA Done
                                          </Button>
                                          <Button
                                            type="button"
                                            variant="ghost"
                                            size="sm"
                                            disabled={
                                              isExpenseEntryBlockingBoth(row.billStatus) ||
                                              isExpenseEntryBlockingBoth(row.chaStatus) ||
                                              allLocked
                                            }
                                            onClick={() => openQuickMarkDialog(row, 'BOTH')}
                                            className="justify-start text-xs"
                                          >
                                            Both Done
                                          </Button>
                                        </>
                                      )}
                                    </div>
                                  </PopoverContent>
                                </Popover>

                                <Button
                                  type="button"
                                  variant="outline"
                                  size="icon"
                                  onClick={() => handleOpenPreview(row.expenseInvoiceId)}
                                  aria-label="Preview & Push"
                                  title="Preview & Push"
                                  className="h-8 w-8"
                                >
                                  <Eye className="h-4 w-4" />
                                </Button>
                              </div>
                            </TableCell>
                          </TableRow>
                        );
                      })}
                    </TableBody>
                  </Table>
                </div>
              )}

              {filteredRows.length > 0 && (
                <div className="flex flex-wrap items-center justify-between gap-3 pt-4 text-sm text-muted-foreground">
                  <span>
                    Showing {startIndex + 1}–{startIndex + pagedRows.length} of{' '}
                    {filteredRows.length} expenses (Page {safePage} of {totalPages})
                  </span>
                  <div className="flex flex-wrap items-center gap-3">
                    <label className="flex items-center gap-2 text-xs">
                      <span>Rows per page</span>
                      <select
                        aria-label="Rows per page"
                        value={String(pageSize)}
                        onChange={(e) => {
                          const next = Number.parseInt(e.target.value, 10);
                          setPageSizeOverride(Number.isFinite(next) && next > 0 ? next : 10);
                        }}
                        className="h-8 rounded-md border border-input bg-background px-2 text-xs text-foreground"
                      >
                        {[...new Set([10, 20, 50, 100, pageSize])]
                          .sort((a, b) => a - b)
                          .map((opt) => (
                            <option key={opt} value={String(opt)}>
                              {opt}
                            </option>
                          ))}
                      </select>
                    </label>
                    <div className="flex gap-2">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={safePage <= 1}
                        onClick={() => setCurrentPage((p) => Math.max(1, p - 1))}
                      >
                        Previous
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={safePage >= totalPages}
                        onClick={() => setCurrentPage((p) => Math.min(totalPages, p + 1))}
                      >
                        Next
                      </Button>
                    </div>
                  </div>
                </div>
              )}
            </CardContent>
          </Card>

          {/* Entry Finished Expenses Table (shown when Hide finished is ON) */}
          {hideFinished && (
            <Card>
              <CardHeader className="pb-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <CardTitle className="text-base">Entry Finished Expenses</CardTitle>
                    <Badge variant="success">{finishedAllRows.length}</Badge>
                  </div>
                </div>
                <CardDescription>
                  Expense invoices whose required Expense Bill (and CHA Reimbursement, if applicable) are completed via Tally Push or Manual Done.
                </CardDescription>
              </CardHeader>
              <CardContent>
                {filteredFinishedRows.length === 0 ? (
                  <EmptyState
                    icon={CheckCircle2}
                    title={
                      finishedAllRows.length === 0
                        ? 'No finished expense vouchers yet'
                        : 'No matching finished expense vouchers'
                    }
                    description={
                      finishedAllRows.length === 0
                        ? 'Expense invoices appear here once all required vouchers are pushed or marked manually done.'
                        : 'Try clearing or adjusting your search query or mode filter.'
                    }
                  />
                ) : (
                  <div className="overflow-x-auto rounded-md border">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead>Vendor Invoice</TableHead>
                          <TableHead>Service Provider</TableHead>
                          <TableHead>Shipment Inv / BOE</TableHead>
                          <TableHead className="text-right">Net Payable (INR)</TableHead>
                          <TableHead>Completion Status</TableHead>
                          <TableHead stickyActions className="text-right">
                            Actions
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {pagedFinishedRows.map((row) => {
                          const billMeta = getExpenseEntryStatusMeta(
                            row.billStatus,
                            row.billVoucherNumber,
                          );
                          const chaMeta = getExpenseEntryStatusMeta(
                            row.chaStatus,
                            row.chaVoucherNumber,
                          );
                          const hasManualDone =
                            row.billStatus === 'MANUAL_DONE' ||
                            (row.isPaidByClearingAgent && row.chaStatus === 'MANUAL_DONE');

                          return (
                            <TableRow key={row.expenseInvoiceId}>
                              <TableCell>
                                <div className="font-semibold text-foreground">
                                  {row.invoiceNo || row.expenseInvoiceId}
                                </div>
                                <div className="text-[11px] text-muted-foreground">
                                  {row.invoiceDate || '—'}
                                </div>
                              </TableCell>

                              <TableCell>
                                <div
                                  className="max-w-48 truncate font-medium"
                                  title={row.serviceProviderName}
                                >
                                  {row.serviceProviderName || '—'}
                                </div>
                                {row.isPaidByClearingAgent && (
                                  <div className="text-[11px] text-muted-foreground">
                                    CHA: {row.clearingAgentName || row.clearingAgentId}
                                  </div>
                                )}
                              </TableCell>

                              <TableCell>
                                <div className="font-mono text-xs font-medium">
                                  {row.shipmentInvoiceNo || row.shipmentId || '—'}
                                </div>
                                <div className="text-[11px] text-muted-foreground">
                                  {row.beNumber ? `BOE ${row.beNumber}` : 'No BOE linked'}
                                </div>
                              </TableCell>

                              <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                                {formatWholeINR(row.netPayableInr)}
                              </TableCell>

                              <TableCell>
                                <div className="flex flex-col items-start gap-1">
                                  <div className="flex items-center gap-1.5 text-[11px]">
                                    <span className="w-8 text-muted-foreground">Bill:</span>
                                    <Badge variant={billMeta.variant}>{billMeta.label}</Badge>
                                  </div>
                                  {row.isPaidByClearingAgent && (
                                    <div className="flex items-center gap-1.5 text-[11px]">
                                      <span className="w-8 text-muted-foreground">CHA:</span>
                                      <Badge variant={chaMeta.variant}>{chaMeta.label}</Badge>
                                    </div>
                                  )}
                                  {row.changedAfterPush && (
                                    <Button
                                      type="button"
                                      variant="outline"
                                      size="sm"
                                      onClick={() => setDriftDialogRow(row)}
                                      className="mt-0.5 h-6 gap-1 border-amber-500/50 bg-amber-500/10 px-2 text-[11px] text-amber-700 hover:bg-amber-500/20 dark:text-amber-300"
                                    >
                                      <GitCompareArrows className="h-3 w-3" />
                                      Changed after entry
                                    </Button>
                                  )}
                                </div>
                              </TableCell>

                              <TableCell className="text-right">
                                <div className="inline-flex items-center justify-end gap-1.5">
                                  {hasManualDone && (
                                    <Button
                                      type="button"
                                      variant="outline"
                                      size="sm"
                                      disabled={!canPush}
                                      onClick={() => openUndoDialogForRow(row)}
                                      className="gap-1.5"
                                    >
                                      <RotateCcw className="h-3.5 w-3.5" />
                                      Undo Manual
                                    </Button>
                                  )}
                                  <Button
                                    type="button"
                                    variant="outline"
                                    size="sm"
                                    onClick={() => handleOpenPreview(row.expenseInvoiceId)}
                                    className="gap-1.5"
                                  >
                                    <Eye className="h-3.5 w-3.5" />
                                    Preview
                                  </Button>
                                </div>
                              </TableCell>
                            </TableRow>
                          );
                        })}
                      </TableBody>
                    </Table>
                  </div>
                )}

                {filteredFinishedRows.length > 0 && (
                  <div className="flex flex-wrap items-center justify-between gap-3 pt-4 text-sm text-muted-foreground">
                    <span>
                      Showing {finishedStartIndex + 1}–
                      {finishedStartIndex + pagedFinishedRows.length} of{' '}
                      {filteredFinishedRows.length} finished expenses (Page {safeFinishedPage} of{' '}
                      {finishedTotalPages})
                    </span>
                    <div className="flex flex-wrap items-center gap-3">
                      <label className="flex items-center gap-2 text-xs">
                        <span>Rows per page</span>
                        <select
                          aria-label="Finished rows per page"
                          value={String(finishedPageSize)}
                          onChange={(e) => {
                            const next = Number.parseInt(e.target.value, 10);
                            setFinishedPageSizeOverride(
                              Number.isFinite(next) && next > 0 ? next : 10,
                            );
                          }}
                          className="h-8 rounded-md border border-input bg-background px-2 text-xs text-foreground"
                        >
                          {[...new Set([10, 20, 50, 100, finishedPageSize])]
                            .sort((a, b) => a - b)
                            .map((opt) => (
                              <option key={opt} value={String(opt)}>
                                {opt}
                              </option>
                            ))}
                        </select>
                      </label>
                      <div className="flex gap-2">
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={safeFinishedPage <= 1}
                          onClick={() => setFinishedPage((p) => Math.max(1, p - 1))}
                        >
                          Previous
                        </Button>
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          disabled={safeFinishedPage >= finishedTotalPages}
                          onClick={() =>
                            setFinishedPage((p) => Math.min(finishedTotalPages, p + 1))
                          }
                        >
                          Next
                        </Button>
                      </div>
                    </div>
                  </div>
                )}
              </CardContent>
            </Card>
          )}
            </TabsContent>

            <TabsContent value="BY_SHIPMENT" className="space-y-6">
              <TallyShipmentExpensesPanel
                rows={rows}
                canPush={canPush}
                mode={batchRunMode}
                selectedShipmentId={selectedShipmentId}
                onSelectShipmentId={handleSelectShipmentId}
                onOpenSinglePreview={handleOpenPreview}
                onOpenBatchPreview={(shipment, items) =>
                  setBatchDialogState({ shipment, items })
                }
              />
            </TabsContent>
          </Tabs>
        </>
      )}

      {/* Scan Tally & Match Confirmation Modal */}
      <Dialog
        open={scanDialogOpen}
        onOpenChange={(open) => {
          if (!open && !confirmingScanMatches) {
            setScanDialogOpen(false);
          }
        }}
      >
        <DialogContent className="max-w-4xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <ScanSearch className="h-5 w-5 text-primary" />
              Scan Tally &amp; Match Results
            </DialogTitle>
            <DialogDescription>
              Read-only FY Journal allocation scan across visible queue rows. Select matched Tally vouchers to adopt as Manual Done.
            </DialogDescription>
          </DialogHeader>

          {!canPush && scanMatches.length > 0 && (
            <StatusBanner
              variant="info"
              title="Read-only scan preview"
              description="tally.push permission is required to confirm matched entries as Manual Done."
            />
          )}

          {scanMatches.length === 0 ? (
            <EmptyState
              icon={ScanSearch}
              title="No matching Tally vouchers found"
              description="No unlogged visible expense invoices matched live Tally Journal bill allocations or RemoteIDs."
            />
          ) : (
            <div className="max-h-96 overflow-auto rounded-md border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-10">
                      <input
                        type="checkbox"
                        aria-label="Select all matched vouchers"
                        checked={selectedMatchKeys.size === scanMatches.length}
                        onChange={(e) => {
                          if (e.target.checked) {
                            setSelectedMatchKeys(new Set(scanMatches.map(scanMatchKey)));
                          } else {
                            setSelectedMatchKeys(new Set());
                          }
                        }}
                      />
                    </TableHead>
                    <TableHead>Voucher Kind</TableHead>
                    <TableHead>Vendor Invoice</TableHead>
                    <TableHead>Service Provider / Ledger</TableHead>
                    <TableHead>Tally Vch No</TableHead>
                    <TableHead>MasterID</TableHead>
                    <TableHead>Match By</TableHead>
                    <TableHead className="text-right">Amount (INR)</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {scanMatches.map((m) => {
                    const key = scanMatchKey(m);
                    const checked = selectedMatchKeys.has(key);
                    return (
                      <TableRow key={key}>
                        <TableCell>
                          <input
                            type="checkbox"
                            aria-label={`Select ${m.invoiceNo} ${m.entryKind}`}
                            checked={checked}
                            onChange={() => toggleScanMatchSelection(key)}
                          />
                        </TableCell>
                        <TableCell>
                          <Badge variant={m.entryKind === 'EXPENSE_BILL' ? 'secondary' : 'info'}>
                            {m.entryKind === 'EXPENSE_BILL' ? 'Expense Bill' : 'CHA Reimburse'}
                          </Badge>
                        </TableCell>
                        <TableCell>
                          <div className="font-mono text-xs font-semibold">{m.invoiceNo}</div>
                          <div className="text-[11px] text-muted-foreground">{m.invoiceDate}</div>
                        </TableCell>
                        <TableCell>
                          <div className="text-xs font-medium">{m.serviceProviderName}</div>
                          <div className="text-[11px] text-muted-foreground">
                            {m.partyLedgerName}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="font-mono text-xs font-semibold">
                            {m.tallyVoucherNumber || '—'}
                          </div>
                          <div className="text-[11px] text-muted-foreground">
                            {m.tallyVoucherType} • {m.tallyVoucherDate}
                          </div>
                        </TableCell>
                        <TableCell className="font-mono text-xs">
                          {m.tallyMasterId || '—'}
                        </TableCell>
                        <TableCell>
                          <Badge variant="outline" className="text-[10px]">
                            {m.matchedBy}
                          </Badge>
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                          {formatWholeINR(m.tallyAmountInr || m.expectedAmountInr)}
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={confirmingScanMatches}
              onClick={() => setScanDialogOpen(false)}
            >
              Close
            </Button>
            {scanMatches.length > 0 && (
              <Button
                type="button"
                disabled={!canPush || confirmingScanMatches || selectedMatchKeys.size === 0}
                onClick={() => void handleConfirmScanMatches()}
                className="gap-1.5"
              >
                {confirmingScanMatches ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <CheckCircle2 className="h-4 w-4" />
                )}
                Confirm Selected as Manual Done ({selectedMatchKeys.size})
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Quick Mark Manual Done Dialog */}
      <Dialog
        open={Boolean(quickMarkTarget)}
        onOpenChange={(open) => {
          if (!open && !quickMarking) {
            setQuickMarkTarget(null);
          }
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <CheckCircle2 className="h-5 w-5 text-primary" />
              Mark Manual Expense Entry Done
            </DialogTitle>
            <DialogDescription>
              Record{' '}
              <span className="font-medium text-foreground">
                {quickMarkTarget?.entryKind === 'BOTH'
                  ? 'Bill & CHA Entries'
                  : quickMarkTarget?.entryKind === 'EXPENSE_BILL'
                    ? 'Expense Bill'
                    : 'CHA Reimbursement'}
              </span>{' '}
              for{' '}
              <span className="font-mono font-medium text-foreground">
                {quickMarkTarget?.row.invoiceNo || quickMarkTarget?.row.expenseInvoiceId}
              </span>{' '}
              as already entered directly in Tally Prime.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3">
            {quickMarkTarget?.entryKind === 'BOTH' &&
              ((FINISHED_ENTRY_STATUSES.has(quickMarkTarget.row.billStatus) &&
                !isExpenseEntryLocked(quickMarkTarget.row.chaStatus)) ||
                (FINISHED_ENTRY_STATUSES.has(quickMarkTarget.row.chaStatus) &&
                  !isExpenseEntryLocked(quickMarkTarget.row.billStatus))) && (
                <StatusBanner
                  variant="info"
                  title="Completed entry will be skipped"
                  description="One entry is already completed (Pushed / Manual Done); only the remaining entry will be marked as Manual Done."
                />
              )}

            <div className="space-y-1">
              <Label htmlFor="exp-quick-manual-voucher-no" className="text-xs">
                Voucher No. (optional)
              </Label>
              <Input
                id="exp-quick-manual-voucher-no"
                value={quickMarkVoucherNo}
                onChange={(e) => setQuickMarkVoucherNo(e.target.value)}
                placeholder="e.g. 230"
                disabled={quickMarking}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="exp-quick-manual-voucher-date" className="text-xs">
                Voucher Date (optional)
              </Label>
              <Input
                id="exp-quick-manual-voucher-date"
                type="date"
                value={quickMarkVoucherDate}
                onChange={(e) => setQuickMarkVoucherDate(e.target.value)}
                disabled={quickMarking}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="exp-quick-manual-note" className="text-xs">
                Note (optional)
              </Label>
              <Textarea
                id="exp-quick-manual-note"
                rows={2}
                value={quickMarkNote}
                onChange={(e) => setQuickMarkNote(e.target.value)}
                placeholder="Optional note about manual entry..."
                disabled={quickMarking}
              />
            </div>
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={quickMarking}
              onClick={() => setQuickMarkTarget(null)}
            >
              Cancel
            </Button>
            <Button
              type="button"
              disabled={quickMarking}
              onClick={() => void handleConfirmQuickMarkDone()}
            >
              {quickMarking ? 'Saving...' : 'Confirm Mark Done'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Undo Manual Entry Dialog */}
      <Dialog
        open={Boolean(undoDialogState)}
        onOpenChange={(open) => {
          if (!open && !undoingManual) {
            setUndoDialogState(null);
            setUndoReason('');
          }
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <RotateCcw className="h-5 w-5 text-amber-500" />
              Undo Manual Done
            </DialogTitle>
            <DialogDescription>
              Return the manually marked expense voucher for{' '}
              <span className="font-mono font-medium text-foreground">
                {undoDialogState?.row.invoiceNo || undoDialogState?.row.expenseInvoiceId}
              </span>{' '}
              back to the active queue.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3">
            {undoDialogState &&
              undoDialogState.row.billStatus === 'MANUAL_DONE' &&
              undoDialogState.row.isPaidByClearingAgent &&
              undoDialogState.row.chaStatus === 'MANUAL_DONE' && (
                <div className="space-y-1">
                  <Label className="text-xs">Entry to Undo</Label>
                  <div className="flex gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant={
                        undoDialogState.entryKind === 'EXPENSE_BILL' ? 'default' : 'outline'
                      }
                      onClick={() =>
                        setUndoDialogState((prev) =>
                          prev ? { ...prev, entryKind: 'EXPENSE_BILL' } : null,
                        )
                      }
                    >
                      Expense Bill
                      {undoDialogState.row.billVoucherNumber
                        ? ` (#${undoDialogState.row.billVoucherNumber})`
                        : ''}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant={
                        undoDialogState.entryKind === 'EXPENSE_CHA_REIMB' ? 'default' : 'outline'
                      }
                      onClick={() =>
                        setUndoDialogState((prev) =>
                          prev ? { ...prev, entryKind: 'EXPENSE_CHA_REIMB' } : null,
                        )
                      }
                    >
                      CHA Reimbursement
                      {undoDialogState.row.chaVoucherNumber
                        ? ` (#${undoDialogState.row.chaVoucherNumber})`
                        : ''}
                    </Button>
                  </div>
                </div>
              )}

            <div className="space-y-1">
              <Label htmlFor="exp-queue-undo-reason" className="text-xs">
                Undo Reason *
              </Label>
              <Textarea
                id="exp-queue-undo-reason"
                rows={3}
                value={undoReason}
                onChange={(e) => setUndoReason(e.target.value)}
                placeholder="Explain why manual done is being undone..."
                disabled={undoingManual}
              />
            </div>
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={undoingManual}
              onClick={() => {
                setUndoDialogState(null);
                setUndoReason('');
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              disabled={undoingManual || undoReason.trim().length === 0}
              onClick={() => void handleConfirmUndoManual()}
            >
              {undoingManual ? 'Undoing...' : 'Confirm Undo'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Drift Diff Inspector Dialog */}
      <Dialog
        open={Boolean(driftDialogRow)}
        onOpenChange={(open) => {
          if (!open) setDriftDialogRow(null);
        }}
      >
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <AlertTriangle className="h-5 w-5 text-amber-500" />
              Changed After Push — Source Field Diff
            </DialogTitle>
            <DialogDescription>
              Source expense amounts or ledger attributes for{' '}
              <span className="font-mono font-medium text-foreground">
                {driftDialogRow?.invoiceNo || driftDialogRow?.expenseInvoiceId}
              </span>{' '}
              changed after the voucher was pushed or exported.
            </DialogDescription>
          </DialogHeader>

          <div className="overflow-x-auto rounded-md border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Entry</TableHead>
                  <TableHead>Field</TableHead>
                  <TableHead>Pushed Value</TableHead>
                  <TableHead>Current Value</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(driftDialogRow?.driftDiffs ?? []).length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={4}
                      className="py-6 text-center text-xs text-muted-foreground"
                    >
                      Source hash differs from the pushed snapshot. Open Preview to inspect current voucher amounts.
                    </TableCell>
                  </TableRow>
                ) : (
                  (driftDialogRow?.driftDiffs ?? []).map((diff, idx) => (
                    <TableRow key={`${diff.entryKind}-${diff.field}-${idx}`}>
                      <TableCell className="text-xs font-medium">{diff.entryKind}</TableCell>
                      <TableCell className="font-mono text-xs">{diff.field}</TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground">
                        {diff.pushedValue || '—'}
                      </TableCell>
                      <TableCell className="font-mono text-xs font-semibold text-amber-700 dark:text-amber-300">
                        {diff.currentValue || '—'}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setDriftDialogRow(null)}>
              Close
            </Button>
            {driftDialogRow && (
              <Button
                type="button"
                onClick={() => {
                  const eid = driftDialogRow.expenseInvoiceId;
                  setDriftDialogRow(null);
                  handleOpenPreview(eid);
                }}
              >
                Open Voucher Preview
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Preview & Push Gate Dialog */}
      <TallyExpensePreviewDialog
        expenseInvoiceId={previewExpenseId}
        open={Boolean(previewExpenseId)}
        onOpenChange={handlePreviewOpenChange}
        settings={settings}
        driftDiffs={selectedPreviewRow?.driftDiffs ?? []}
        onMutated={() => void loadQueue(true)}
        onCompanySwitchWaitDetected={() => setWaitingForCompanySwitch(true)}
      />

      {/* Batch Shipment Preview & Push Dialog */}
      <TallyBatchExpensePreviewDialog
        open={Boolean(batchDialogState)}
        onOpenChange={(open) => {
          if (!open) {
            setBatchDialogState(null);
          }
        }}
        shipment={batchDialogState?.shipment ?? null}
        items={batchDialogState?.items ?? []}
        settings={settings}
        onMutated={() => void loadQueue(true)}
        onOpenSinglePreview={(id) => {
          setBatchDialogState(null);
          handleOpenPreview(id);
        }}
        onCompanySwitchWaitDetected={() => setWaitingForCompanySwitch(true)}
      />
    </div>
  );
}

export default TallyExpensesPage;
