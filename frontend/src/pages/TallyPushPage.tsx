import * as React from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import {
  AlertTriangle,
  CheckCircle2,
  Eye,
  GitCompareArrows,
  Link2,
  RefreshCw,
  RotateCcw,
  Search,
  Send,
} from 'lucide-react';
import { toast } from 'sonner';
import { TallyVoucherPreviewDialog } from '@/components/tally/TallyVoucherPreviewDialog';
import { Badge, type BadgeProps } from '@/components/ui/badge';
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
import { Textarea } from '@/components/ui/textarea';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { useModuleSettings } from '@/contexts/ThemeContext';
import {
  ACTIVE_BLOCKING_STATUSES,
  FINISHED_ENTRY_STATUSES,
  LOCKED_LOG_STATUSES,
  tallyService,
  type TallyPushQueueRow,
  type TallySettings,
} from '@/services/tally-service';

type QueueStatusFilter =
  | 'ALL'
  | 'READY'
  | 'INELIGIBLE'
  | 'PENDING_XML'
  | 'PUSHED'
  | 'MANUAL_DONE'
  | 'ATTENTION'
  | 'DRIFT';

type ManualEntryKindChoice = 'INVOICE' | 'BOE' | 'BOTH';

const INACTIVE_LOG_STATUSES = new Set(['', 'RESET', 'FAILED']);

function isRowFinished(row: TallyPushQueueRow): boolean {
  return FINISHED_ENTRY_STATUSES.has(row.invoiceStatus) && FINISHED_ENTRY_STATUSES.has(row.boeStatus);
}

function hasActiveOrPendingLog(row: TallyPushQueueRow): boolean {
  return !INACTIVE_LOG_STATUSES.has(row.invoiceStatus) || !INACTIVE_LOG_STATUSES.has(row.boeStatus);
}

function isEntryLocked(status: string): boolean {
  return LOCKED_LOG_STATUSES.has(status);
}

function isEntryBlockingBoth(status: string): boolean {
  return ACTIVE_BLOCKING_STATUSES.has(status);
}

function matchesQueueSearch(row: TallyPushQueueRow, query: string): boolean {
  if (!query) return true;
  const haystack = [
    row.shipmentId,
    row.invoiceNumber,
    row.supplierName,
    row.supplierShortName,
    row.beNumber,
    row.goodsCategory,
  ]
    .join(' ')
    .toLowerCase();
  return haystack.includes(query);
}

function isWaitingForCompanySwitchError(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err ?? '');
  return msg.toLowerCase().includes('waiting for company switch to finish');
}

function formatWholeINR(value: number | undefined | null): string {
  const safe = value !== undefined && value !== null && Number.isFinite(value) ? Math.round(value) : 0;
  return safe.toLocaleString('en-IN', { maximumFractionDigits: 0 });
}

function getEntryStatusMeta(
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

function rowHasStatus(row: TallyPushQueueRow, status: string): boolean {
  return row.invoiceStatus === status || row.boeStatus === status;
}

function rowNeedsAttention(row: TallyPushQueueRow): boolean {
  const attention = new Set(['UNKNOWN', 'INCIDENT', 'FAILED']);
  return attention.has(row.invoiceStatus) || attention.has(row.boeStatus);
}

export function TallyPushPage() {
  const { hasPermission } = useAuth();
  const canPush = hasPermission('tally.push');
  const { isSwitching } = useCompany();
  const [searchParams, setSearchParams] = useSearchParams();

  const queryShipmentId = (searchParams.get('shipmentId') ?? '').trim();

  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [settings, setSettings] = React.useState<TallySettings | null>(null);
  const [rows, setRows] = React.useState<TallyPushQueueRow[]>([]);

  const [search, setSearch] = React.useState('');
  const [statusFilter, setStatusFilter] = React.useState<QueueStatusFilter>('ALL');
  const [deliveredOnly, setDeliveredOnly] = React.useState(true);
  const [hideFinished, setHideFinished] = React.useState(true);

  const { itemsPerPage: pageSizeSetting } = useModuleSettings('tallyPush');
  const [pageSizeOverride, setPageSizeOverride] = React.useState<number | null>(null);
  const pageSize = pageSizeOverride ?? (pageSizeSetting > 0 ? pageSizeSetting : 10);
  const [currentPage, setCurrentPage] = React.useState(1);

  const [finishedPageSizeOverride, setFinishedPageSizeOverride] = React.useState<number | null>(null);
  const finishedPageSize = finishedPageSizeOverride ?? (pageSizeSetting > 0 ? pageSizeSetting : 10);
  const [finishedPage, setFinishedPage] = React.useState(1);

  const [previewShipmentId, setPreviewShipmentId] = React.useState<string | null>(
    queryShipmentId || null,
  );
  const [driftDialogRow, setDriftDialogRow] = React.useState<TallyPushQueueRow | null>(null);

  const [openMarkMenuShipmentId, setOpenMarkMenuShipmentId] = React.useState<string | null>(null);
  const [quickMarkTarget, setQuickMarkTarget] = React.useState<{
    row: TallyPushQueueRow;
    entryKind: ManualEntryKindChoice;
  } | null>(null);
  const [quickMarkVoucherNo, setQuickMarkVoucherNo] = React.useState('');
  const [quickMarkVoucherDate, setQuickMarkVoucherDate] = React.useState('');
  const [quickMarkNote, setQuickMarkNote] = React.useState('');
  const [quickMarking, setQuickMarking] = React.useState(false);

  const [undoDialogState, setUndoDialogState] = React.useState<{
    row: TallyPushQueueRow;
    entryKind: 'INVOICE' | 'BOE';
  } | null>(null);
  const [undoReason, setUndoReason] = React.useState('');
  const [undoingManual, setUndoingManual] = React.useState(false);

  const [pushInProgressDuringSwitch, setPushInProgressDuringSwitch] = React.useState(false);
  const [waitingForCompanySwitch, setWaitingForCompanySwitch] = React.useState(false);

  React.useEffect(() => {
    if (queryShipmentId) {
      setPreviewShipmentId(queryShipmentId);
    }
  }, [queryShipmentId]);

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

  const loadQueue = React.useCallback(async (background = false) => {
    if (background) {
      setRefreshing(true);
    } else {
      setLoading(true);
    }
    setLoadError(null);
    try {
      const [loadedSettings, loadedRows] = await Promise.all([
        tallyService.getSettings(),
        tallyService.listEligibleShipments(''),
      ]);
      setSettings(loadedSettings);
      setRows(loadedRows ?? []);
      setWaitingForCompanySwitch(false);
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      const message = err instanceof Error ? err.message : String(err);
      setLoadError(message);
      if (background) {
        toast.error(message);
      }
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  React.useEffect(() => {
    void loadQueue(false);
  }, [loadQueue]);

  const handleOpenPreview = (shipmentId: string) => {
    setPreviewShipmentId(shipmentId);
  };

  const handlePreviewOpenChange = (open: boolean) => {
    if (!open) {
      setPreviewShipmentId(null);
      if (searchParams.has('shipmentId')) {
        const next = new URLSearchParams(searchParams);
        next.delete('shipmentId');
        setSearchParams(next, { replace: true });
      }
    }
  };

  const handleDeliveredOnlyChange = (checked: boolean) => {
    setDeliveredOnly(checked);
    setCurrentPage(1);
  };

  const handleHideFinishedChange = (checked: boolean) => {
    setHideFinished(checked);
    setCurrentPage(1);
    if (checked && statusFilter === 'PUSHED') {
      setStatusFilter('ALL');
    }
  };

  const openQuickMarkDialog = (row: TallyPushQueueRow, entryKind: ManualEntryKindChoice) => {
    setOpenMarkMenuShipmentId(null);
    setQuickMarkTarget({ row, entryKind });
    setQuickMarkVoucherNo('');
    setQuickMarkVoucherDate('');
    setQuickMarkNote('');
  };

  const handleConfirmQuickMarkDone = async () => {
    if (!canPush || !quickMarkTarget) return;
    setQuickMarking(true);
    try {
      const res = await tallyService.markManualEntryDone({
        shipmentId: quickMarkTarget.row.shipmentId,
        entryKind: quickMarkTarget.entryKind,
        tallyVoucherNumber: quickMarkVoucherNo.trim(),
        voucherDate: quickMarkVoucherDate.trim(),
        note: quickMarkNote.trim(),
      });
      toast.success(res.message || 'Marked manual entry done.');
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

  const openUndoDialogForRow = (row: TallyPushQueueRow) => {
    const defaultKind: 'INVOICE' | 'BOE' = row.invoiceStatus === 'MANUAL_DONE' ? 'INVOICE' : 'BOE';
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
      undoDialogState.entryKind === 'INVOICE'
        ? undoDialogState.row.invoiceLogId
        : undoDialogState.row.boeLogId;
    if (!logId) {
      toast.error('Missing voucher log ID for manual entry undo.');
      return;
    }
    setUndoingManual(true);
    try {
      await tallyService.undoManualEntryDone(logId, trimmed);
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
        if (deliveredOnly && !row.deliveryDone && !hasActiveOrPendingLog(row)) {
          return false;
        }
        if (hideFinished && isRowFinished(row)) {
          return false;
        }
        return true;
      }),
    [rows, deliveredOnly, hideFinished],
  );

  const filteredRows = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return activeQueuePool.filter((row) => {
      if (!matchesQueueSearch(row, q)) return false;

      switch (statusFilter) {
        case 'READY':
          return row.eligible;
        case 'INELIGIBLE':
          return !row.eligible;
        case 'PENDING_XML':
          return rowHasStatus(row, 'XML_EXPORTED');
        case 'PUSHED':
          return rowHasStatus(row, 'PUSHED');
        case 'MANUAL_DONE':
          return rowHasStatus(row, 'MANUAL_DONE');
        case 'ATTENTION':
          return rowNeedsAttention(row);
        case 'DRIFT':
          return row.changedAfterPush;
        default:
          return true;
      }
    });
  }, [activeQueuePool, search, statusFilter]);

  const totalPages = Math.max(1, Math.ceil(filteredRows.length / pageSize));
  const safePage = Math.min(currentPage, totalPages);
  const startIndex = (safePage - 1) * pageSize;
  const pagedRows = React.useMemo(
    () => filteredRows.slice(startIndex, startIndex + pageSize),
    [filteredRows, startIndex, pageSize],
  );

  const finishedAllRows = React.useMemo(() => rows.filter(isRowFinished), [rows]);

  const filteredFinishedRows = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return finishedAllRows.filter((row) => matchesQueueSearch(row, q));
  }, [finishedAllRows, search]);

  const finishedTotalPages = Math.max(1, Math.ceil(filteredFinishedRows.length / finishedPageSize));
  const safeFinishedPage = Math.min(finishedPage, finishedTotalPages);
  const finishedStartIndex = (safeFinishedPage - 1) * finishedPageSize;
  const pagedFinishedRows = React.useMemo(
    () => filteredFinishedRows.slice(finishedStartIndex, finishedStartIndex + finishedPageSize),
    [filteredFinishedRows, finishedStartIndex, finishedPageSize],
  );

  React.useEffect(() => {
    setCurrentPage(1);
  }, [search, statusFilter, pageSize, deliveredOnly, hideFinished]);

  React.useEffect(() => {
    setFinishedPage(1);
  }, [search, finishedPageSize]);

  React.useEffect(() => {
    setCurrentPage((prev) => Math.min(prev, totalPages));
  }, [totalPages]);

  React.useEffect(() => {
    setFinishedPage((prev) => Math.min(prev, finishedTotalPages));
  }, [finishedTotalPages]);

  const metrics = React.useMemo(() => {
    let readyCount = 0;
    let pendingXmlCount = 0;
    let attentionCount = 0;
    for (const r of activeQueuePool) {
      if (r.eligible) readyCount += 1;
      if (rowHasStatus(r, 'XML_EXPORTED')) pendingXmlCount += 1;
      if (rowNeedsAttention(r) || r.changedAfterPush) attentionCount += 1;
    }
    return {
      total: activeQueuePool.length,
      readyCount,
      pendingXmlCount,
      finishedCount: finishedAllRows.length,
      attentionCount,
    };
  }, [activeQueuePool, finishedAllRows.length]);

  const selectedPreviewRow = React.useMemo(
    () => rows.find((r) => r.shipmentId === previewShipmentId) ?? null,
    [previewShipmentId, rows],
  );

  const showWaitingBanner =
    (isSwitching && pushInProgressDuringSwitch) || waitingForCompanySwitch;

  const livePushEnabled = Boolean(settings?.livePushEnabled);

  return (
    <div className="space-y-6">
      <PageHeader
        title="Tally Voucher Push"
        description="Inspect eligible cleared shipments, verify Accounting-mode Dr/Cr previews, export Tally XML, and push Purchase & Import Purchases vouchers."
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
          description="You can inspect the queue and voucher previews, but tally.push permission is required to export XML, push vouchers, verify status, or reset locks."
        />
      )}

      {loading ? (
        <LoadingState label="Loading Tally voucher push queue..." />
      ) : loadError ? (
        <ErrorState
          title="Failed to load Tally push queue"
          message={loadError}
          onRetry={() => void loadQueue(false)}
        />
      ) : (
        <>
          {/* Summary KPI Strip */}
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Shipments in Queue</CardDescription>
                <CardTitle className="text-2xl font-bold">{metrics.total}</CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                {metrics.readyCount} eligible for voucher generation
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Pending XML Import</CardDescription>
                <CardTitle className="text-2xl font-bold">{metrics.pendingXmlCount}</CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                Exported XML awaiting Tally import
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Entry Finished</CardDescription>
                <CardTitle className="text-2xl font-bold text-emerald-600 dark:text-emerald-400">
                  {metrics.finishedCount}
                </CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                Both Invoice &amp; BOE pushed or manual done
              </CardContent>
            </Card>

            <Card>
              <CardHeader className="pb-2">
                <CardDescription className="text-xs font-medium">Attention / Drift</CardDescription>
                <CardTitle
                  className={`text-2xl font-bold ${
                    metrics.attentionCount > 0 ? 'text-amber-600 dark:text-amber-400' : ''
                  }`}
                >
                  {metrics.attentionCount}
                </CardTitle>
              </CardHeader>
              <CardContent className="pt-0 text-[11px] text-muted-foreground">
                Unknown, incident, failed, or drifted rows
              </CardContent>
            </Card>
          </div>

          {/* Search, Toggles and Filter Bar */}
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="relative w-full sm:w-80">
              <Search className="absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
              <Input
                aria-label="Search Tally push queue"
                className="pl-8"
                placeholder="Search invoice, shipment, supplier, BE no..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>

            <div className="flex flex-wrap items-center gap-4">
              <label
                htmlFor="toggle-delivered-only"
                className="flex cursor-pointer items-center gap-2 text-xs font-medium text-foreground"
              >
                <Switch
                  id="toggle-delivered-only"
                  checked={deliveredOnly}
                  onCheckedChange={handleDeliveredOnlyChange}
                />
                <span>Delivered only</span>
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
                value={statusFilter}
                onValueChange={(v) => setStatusFilter(v as QueueStatusFilter)}
              >
                <SelectTrigger className="w-56" aria-label="Filter queue by status">
                  <SelectValue placeholder="Filter by status" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">All Shipments ({activeQueuePool.length})</SelectItem>
                  <SelectItem value="READY">Eligible Only ({metrics.readyCount})</SelectItem>
                  <SelectItem value="INELIGIBLE">
                    Blocked / Ineligible ({activeQueuePool.length - metrics.readyCount})
                  </SelectItem>
                  <SelectItem value="PENDING_XML">
                    Pending XML Export ({metrics.pendingXmlCount})
                  </SelectItem>
                  <SelectItem value="PUSHED" disabled={hideFinished}>
                    {hideFinished ? 'Pushed Entries (Hidden)' : 'Pushed Entries'}
                  </SelectItem>
                  <SelectItem value="MANUAL_DONE">Manual Done Entries</SelectItem>
                  <SelectItem value="ATTENTION">Unknown / Incident / Failed</SelectItem>
                  <SelectItem value="DRIFT">Changed After Push</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          {/* Queue Table */}
          <Card>
            <CardHeader className="pb-3">
              <CardTitle className="text-base">Shipment Voucher Queue</CardTitle>
              <CardDescription>
                Target Tally Company:{' '}
                <span className="font-medium text-foreground">
                  {settings?.tallyCompanyName || 'Not configured'}
                </span>
                {settings?.tallyLockDate ? ` • Books lock date: ${settings.tallyLockDate}` : ''}
              </CardDescription>
            </CardHeader>
            <CardContent>
              {filteredRows.length === 0 ? (
                <EmptyState
                  icon={Send}
                  title="No matching shipments in Tally queue"
                  description={
                    rows.length === 0
                      ? 'Shipments appear here once they have a linked Bill of Entry or duty calculation.'
                      : 'Try clearing or adjusting your search query, status filter, or the Delivered only / Hide finished toggles.'
                  }
                />
              ) : (
                <div className="rounded-md border overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Shipment / Invoice</TableHead>
                        <TableHead>Supplier</TableHead>
                        <TableHead>BE No / Delivery</TableHead>
                        <TableHead className="text-right">Invoice (INR)</TableHead>
                        <TableHead className="text-right">Duty (INR)</TableHead>
                        <TableHead>Eligibility &amp; Drift</TableHead>
                        <TableHead>Voucher Status</TableHead>
                        <TableHead stickyActions className="text-right">
                          Actions
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {pagedRows.map((row) => {
                        const invMeta = getEntryStatusMeta(
                          row.invoiceStatus,
                          row.invoiceVoucherNumber,
                        );
                        const boeMeta = getEntryStatusMeta(row.boeStatus, row.boeVoucherNumber);
                        const hasAnyLog = Boolean(row.invoiceStatus || row.boeStatus);

                        return (
                          <TableRow key={row.shipmentId}>
                            <TableCell>
                              <div className="font-semibold text-foreground">
                                {row.invoiceNumber || row.shipmentId}
                              </div>
                              <div className="font-mono text-xs text-muted-foreground">
                                {row.shipmentId}
                              </div>
                              {row.invoiceDate && (
                                <div className="text-[11px] text-muted-foreground">
                                  Inv: {row.invoiceDate} • {row.invoiceCurrency}
                                </div>
                              )}
                            </TableCell>

                            <TableCell>
                              <div className="max-w-48 truncate font-medium" title={row.supplierName}>
                                {row.supplierName}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                {row.supplierShortName ? `${row.supplierShortName} • ` : ''}
                                {row.goodsCategory || 'Uncategorized'}
                              </div>
                            </TableCell>

                            <TableCell>
                              {row.beNumber ? (
                                <div>
                                  <div className="font-mono text-xs font-medium">{row.beNumber}</div>
                                  <div className="text-[11px] text-muted-foreground">
                                    BE: {row.beDate || '—'}
                                  </div>
                                </div>
                              ) : (
                                <span className="text-xs text-muted-foreground">No BE linked</span>
                              )}
                              <div className="text-[11px] text-muted-foreground">
                                Del: {row.deliveryDate || 'Missing'}
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs font-medium whitespace-nowrap">
                              {row.invoiceAmountInr > 0 ? formatWholeINR(row.invoiceAmountInr) : '—'}
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs font-medium whitespace-nowrap">
                              {row.customsDutyTotalInr > 0
                                ? formatWholeINR(row.customsDutyTotalInr)
                                : '—'}
                            </TableCell>

                            <TableCell>
                              <div className="flex flex-col items-start gap-1.5">
                                {row.eligible ? (
                                  <Badge variant="success">
                                    {row.eligibilityBadge || 'Ready'}
                                  </Badge>
                                ) : (
                                  <Badge
                                    variant="destructive"
                                    title={row.ineligibleReason || row.eligibilityBadge}
                                  >
                                    {row.eligibilityBadge || row.ineligibleReason || 'Blocked'}
                                  </Badge>
                                )}

                                {row.changedAfterPush && (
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
                                )}
                              </div>
                            </TableCell>

                            <TableCell>
                              {hasAnyLog ? (
                                <div className="flex flex-col items-start gap-1">
                                  <div className="flex items-center gap-1.5 text-[11px]">
                                    <span className="w-11 text-muted-foreground">Invoice:</span>
                                    <Badge variant={invMeta.variant}>{invMeta.label}</Badge>
                                  </div>
                                  <div className="flex items-center gap-1.5 text-[11px]">
                                    <span className="w-11 text-muted-foreground">BOE:</span>
                                    <Badge variant={boeMeta.variant}>{boeMeta.label}</Badge>
                                  </div>
                                </div>
                              ) : (
                                <Badge variant="outline">Not Pushed</Badge>
                              )}
                            </TableCell>

                            <TableCell className="text-right">
                              <div className="inline-flex items-center justify-end gap-1.5">
                                <Popover
                                  open={openMarkMenuShipmentId === row.shipmentId}
                                  onOpenChange={(open) =>
                                    setOpenMarkMenuShipmentId(open ? row.shipmentId : null)
                                  }
                                >
                                  <PopoverTrigger asChild>
                                    <Button
                                      type="button"
                                      variant="outline"
                                      size="icon"
                                      disabled={
                                        !canPush ||
                                        (isEntryLocked(row.invoiceStatus) &&
                                          isEntryLocked(row.boeStatus))
                                      }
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
                                        disabled={isEntryLocked(row.invoiceStatus)}
                                        onClick={() => openQuickMarkDialog(row, 'INVOICE')}
                                        className="justify-start text-xs"
                                      >
                                        Invoice Done
                                      </Button>
                                      <Button
                                        type="button"
                                        variant="ghost"
                                        size="sm"
                                        disabled={isEntryLocked(row.boeStatus)}
                                        onClick={() => openQuickMarkDialog(row, 'BOE')}
                                        className="justify-start text-xs"
                                      >
                                        BOE Done
                                      </Button>
                                      <Button
                                        type="button"
                                        variant="ghost"
                                        size="sm"
                                        disabled={
                                          isEntryBlockingBoth(row.invoiceStatus) ||
                                          isEntryBlockingBoth(row.boeStatus) ||
                                          (isEntryLocked(row.invoiceStatus) &&
                                            isEntryLocked(row.boeStatus))
                                        }
                                        onClick={() => openQuickMarkDialog(row, 'BOTH')}
                                        className="justify-start text-xs"
                                      >
                                        Both Done
                                      </Button>
                                    </div>
                                  </PopoverContent>
                                </Popover>

                                <Button
                                  type="button"
                                  variant="outline"
                                  size="icon"
                                  onClick={() => handleOpenPreview(row.shipmentId)}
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
                    {filteredRows.length} shipments (Page {safePage} of {totalPages})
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
                        {[...new Set([10, 20, 50, 100, pageSize])].sort((a, b) => a - b).map((opt) => (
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

          {/* Entry Finished Shipments Table */}
          <Card>
            <CardHeader className="pb-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <CardTitle className="text-base">Entry Finished Shipments</CardTitle>
                  <Badge variant="success">{finishedAllRows.length}</Badge>
                </div>
              </div>
              <CardDescription>
                Shipments where both Invoice and BOE entries are completed via Tally Push or Manual Done.
              </CardDescription>
            </CardHeader>
            <CardContent>
              {filteredFinishedRows.length === 0 ? (
                <EmptyState
                  icon={CheckCircle2}
                  title={
                    finishedAllRows.length === 0
                      ? 'No finished shipments yet'
                      : 'No matching finished shipments'
                  }
                  description={
                    finishedAllRows.length === 0
                      ? 'Shipments appear here once both Invoice and BOE entries are pushed or marked manually done.'
                      : 'Try clearing or adjusting your search query.'
                  }
                />
              ) : (
                <div className="rounded-md border overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Shipment / Invoice</TableHead>
                        <TableHead>Supplier</TableHead>
                        <TableHead>BE No / Delivery</TableHead>
                        <TableHead className="text-right">Invoice (INR)</TableHead>
                        <TableHead className="text-right">Duty (INR)</TableHead>
                        <TableHead>Completion Status</TableHead>
                        <TableHead stickyActions className="text-right">
                          Actions
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {pagedFinishedRows.map((row) => {
                        const invMeta = getEntryStatusMeta(
                          row.invoiceStatus,
                          row.invoiceVoucherNumber,
                        );
                        const boeMeta = getEntryStatusMeta(row.boeStatus, row.boeVoucherNumber);
                        const hasManualDone =
                          row.invoiceStatus === 'MANUAL_DONE' || row.boeStatus === 'MANUAL_DONE';

                        return (
                          <TableRow key={row.shipmentId}>
                            <TableCell>
                              <div className="font-semibold text-foreground">
                                {row.invoiceNumber || row.shipmentId}
                              </div>
                              <div className="font-mono text-xs text-muted-foreground">
                                {row.shipmentId}
                              </div>
                              {row.invoiceDate && (
                                <div className="text-[11px] text-muted-foreground">
                                  Inv: {row.invoiceDate} • {row.invoiceCurrency}
                                </div>
                              )}
                            </TableCell>

                            <TableCell>
                              <div className="max-w-48 truncate font-medium" title={row.supplierName}>
                                {row.supplierName}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                {row.supplierShortName ? `${row.supplierShortName} • ` : ''}
                                {row.goodsCategory || 'Uncategorized'}
                              </div>
                            </TableCell>

                            <TableCell>
                              {row.beNumber ? (
                                <div>
                                  <div className="font-mono text-xs font-medium">{row.beNumber}</div>
                                  <div className="text-[11px] text-muted-foreground">
                                    BE: {row.beDate || '—'}
                                  </div>
                                </div>
                              ) : (
                                <span className="text-xs text-muted-foreground">No BE linked</span>
                              )}
                              <div className="text-[11px] text-muted-foreground">
                                Del: {row.deliveryDate || 'Missing'}
                              </div>
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs font-medium whitespace-nowrap">
                              {row.invoiceAmountInr > 0 ? formatWholeINR(row.invoiceAmountInr) : '—'}
                            </TableCell>

                            <TableCell className="text-right font-mono text-xs font-medium whitespace-nowrap">
                              {row.customsDutyTotalInr > 0
                                ? formatWholeINR(row.customsDutyTotalInr)
                                : '—'}
                            </TableCell>

                            <TableCell>
                              <div className="flex flex-col items-start gap-1">
                                <div className="flex items-center gap-1.5 text-[11px]">
                                  <span className="w-11 text-muted-foreground">Invoice:</span>
                                  <Badge variant={invMeta.variant}>{invMeta.label}</Badge>
                                </div>
                                <div className="flex items-center gap-1.5 text-[11px]">
                                  <span className="w-11 text-muted-foreground">BOE:</span>
                                  <Badge variant={boeMeta.variant}>{boeMeta.label}</Badge>
                                </div>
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
                                  onClick={() => handleOpenPreview(row.shipmentId)}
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
                    Showing {finishedStartIndex + 1}–{finishedStartIndex + pagedFinishedRows.length}{' '}
                    of {filteredFinishedRows.length} finished shipments (Page {safeFinishedPage} of{' '}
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
        </>
      )}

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
              Mark Manual Entry Done
            </DialogTitle>
            <DialogDescription>
              Record{' '}
              <span className="font-medium text-foreground">
                {quickMarkTarget?.entryKind === 'BOTH'
                  ? 'Invoice & BOE Entries'
                  : quickMarkTarget?.entryKind === 'INVOICE'
                    ? 'Invoice Entry'
                    : 'BOE Entry'}
              </span>{' '}
              for{' '}
              <span className="font-mono font-medium text-foreground">
                {quickMarkTarget?.row.invoiceNumber || quickMarkTarget?.row.shipmentId}
              </span>{' '}
              as already entered directly in Tally Prime.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3">
            {quickMarkTarget?.entryKind === 'BOTH' &&
              ((FINISHED_ENTRY_STATUSES.has(quickMarkTarget.row.invoiceStatus) &&
                !isEntryLocked(quickMarkTarget.row.boeStatus)) ||
                (FINISHED_ENTRY_STATUSES.has(quickMarkTarget.row.boeStatus) &&
                  !isEntryLocked(quickMarkTarget.row.invoiceStatus))) && (
                <StatusBanner
                  variant="info"
                  title="Completed entry will be skipped"
                  description="One entry is already completed (Pushed / Manual Done); only the remaining entry will be marked as Manual Done."
                />
              )}

            <div className="space-y-1">
              <Label htmlFor="quick-manual-voucher-no" className="text-xs">
                Voucher No. (optional)
              </Label>
              <Input
                id="quick-manual-voucher-no"
                value={quickMarkVoucherNo}
                onChange={(e) => setQuickMarkVoucherNo(e.target.value)}
                placeholder="e.g. PUR-2026-01"
                disabled={quickMarking}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="quick-manual-voucher-date" className="text-xs">
                Voucher Date (optional)
              </Label>
              <Input
                id="quick-manual-voucher-date"
                type="date"
                value={quickMarkVoucherDate}
                onChange={(e) => setQuickMarkVoucherDate(e.target.value)}
                disabled={quickMarking}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="quick-manual-note" className="text-xs">
                Note (optional)
              </Label>
              <Textarea
                id="quick-manual-note"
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
              Return the manually marked entry for{' '}
              <span className="font-mono font-medium text-foreground">
                {undoDialogState?.row.invoiceNumber || undoDialogState?.row.shipmentId}
              </span>{' '}
              back to the active queue.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3">
            {undoDialogState &&
              undoDialogState.row.invoiceStatus === 'MANUAL_DONE' &&
              undoDialogState.row.boeStatus === 'MANUAL_DONE' && (
                <div className="space-y-1">
                  <Label className="text-xs">Entry to Undo</Label>
                  <div className="flex gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant={undoDialogState.entryKind === 'INVOICE' ? 'default' : 'outline'}
                      onClick={() =>
                        setUndoDialogState((prev) =>
                          prev ? { ...prev, entryKind: 'INVOICE' } : null,
                        )
                      }
                    >
                      Invoice
                      {undoDialogState.row.invoiceVoucherNumber
                        ? ` (#${undoDialogState.row.invoiceVoucherNumber})`
                        : ''}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant={undoDialogState.entryKind === 'BOE' ? 'default' : 'outline'}
                      onClick={() =>
                        setUndoDialogState((prev) => (prev ? { ...prev, entryKind: 'BOE' } : null))
                      }
                    >
                      BOE
                      {undoDialogState.row.boeVoucherNumber
                        ? ` (#${undoDialogState.row.boeVoucherNumber})`
                        : ''}
                    </Button>
                  </div>
                </div>
              )}

            <div className="space-y-1">
              <Label htmlFor="queue-undo-reason" className="text-xs">
                Undo Reason *
              </Label>
              <Textarea
                id="queue-undo-reason"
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
              Source invoice or BOE calculation values for{' '}
              <span className="font-mono font-medium text-foreground">
                {driftDialogRow?.shipmentId}
              </span>{' '}
              changed after the voucher was pushed or exported.
            </DialogDescription>
          </DialogHeader>

          <div className="rounded-md border overflow-x-auto">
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
                    <TableCell colSpan={4} className="py-6 text-center text-xs text-muted-foreground">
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
                  const sid = driftDialogRow.shipmentId;
                  setDriftDialogRow(null);
                  handleOpenPreview(sid);
                }}
              >
                Open Voucher Preview
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Preview & Push Gate Dialog */}
      <TallyVoucherPreviewDialog
        shipmentId={previewShipmentId}
        open={Boolean(previewShipmentId)}
        onOpenChange={handlePreviewOpenChange}
        settings={settings}
        driftDiffs={selectedPreviewRow?.driftDiffs ?? []}
        onMutated={() => void loadQueue(true)}
        onCompanySwitchWaitDetected={() => setWaitingForCompanySwitch(true)}
      />
    </div>
  );
}

export default TallyPushPage;
