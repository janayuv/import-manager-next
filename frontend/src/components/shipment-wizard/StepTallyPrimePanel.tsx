import * as React from 'react';
import { Link } from 'react-router-dom';
import {
  AlertTriangle,
  CheckSquare,
  ExternalLink,
  Eye,
  FileCode2,
  GitCompareArrows,
  Link2,
  Receipt,
  RefreshCw,
  Send,
} from 'lucide-react';
import { toast } from 'sonner';
import { TallyBatchExpensePreviewDialog } from '@/components/tally/TallyBatchExpensePreviewDialog';
import { TallyExpensePreviewDialog } from '@/components/tally/TallyExpensePreviewDialog';
import type { SelectedBatchExpenseItem } from '@/components/tally/TallyShipmentExpensesPanel';
import { TallyVoucherPreviewDialog } from '@/components/tally/TallyVoucherPreviewDialog';
import {
  countBatchVouchers,
  expenseRowNeedsAttention,
  findUnselectedEarlierChaMembers,
  formatWholeINR,
  getAvailableBatchScopes,
  getDefaultBatchScope,
  getExpenseEntryStatusMeta,
  groupExpenseRowsByCha,
  groupExpenseRowsByShipment,
  isExpenseRowFinished,
  isRowBulkSelectable,
  isRowSelectableForBatch,
  type BatchPushScope,
  type BatchRunMode,
  type ShipmentExpenseGroup,
} from '@/components/tally/tally-expense-helpers';
import { Badge, type BadgeProps } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { StatusBanner } from '@/components/ui/state-view';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { useAuth } from '@/contexts/AuthContext';
import { type ShipmentWizardState } from '@/services/shipment-wizard-service';
import {
  tallyService,
  type TallyExpenseQueueRow,
  type TallyPushQueueRow,
  type TallySettings,
} from '@/services/tally-service';

export interface StepTallyPrimePanelProps {
  state: ShipmentWizardState;
  onRefreshState: () => Promise<void>;
  onGoToBoeFinal: () => void;
  onGoToExpenses: () => void;
}

const SCOPE_LABELS: Record<BatchPushScope, string> = {
  BILL_AND_CHA: 'Bill + CHA',
  BILL_ONLY: 'Bill Only',
  CHA_ONLY: 'CHA Only',
  NONE: 'Not Pushable',
};

function getShipmentVoucherStatusMeta(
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
      return { label: 'Pending import in Tally', variant: 'secondary' };
    case 'UNKNOWN':
      return { label: 'Verify in Tally (Unknown)', variant: 'warning' };
    case 'INCIDENT':
      return { label: 'Incident (Altered in Tally)', variant: 'destructive' };
    case 'FAILED':
      return { label: 'Failed', variant: 'destructive' };
    case 'PUSHING':
      return { label: 'Pushing...', variant: 'info' };
    case 'RESET':
      return { label: 'Reset', variant: 'outline' };
    default:
      return { label: 'Not Pushed', variant: 'outline' };
  }
}

/**
 * Milestone 7 panel: Tally Prime Push for Shipment Vouchers (Purchase & Import Purchases)
 * and Expense Vouchers (Expense Bills & CHA Reimbursements). Payment vouchers are excluded.
 */
export function StepTallyPrimePanel({
  state,
  onRefreshState,
  onGoToBoeFinal,
  onGoToExpenses,
}: StepTallyPrimePanelProps) {
  const { hasPermission } = useAuth();
  const canPush = hasPermission('tally.push');

  const [loading, setLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [settings, setSettings] = React.useState<TallySettings | null>(null);
  const [voucherRow, setVoucherRow] = React.useState<TallyPushQueueRow | null>(null);
  const [allExpenseRows, setAllExpenseRows] = React.useState<TallyExpenseQueueRow[]>([]);

  const [voucherPreviewOpen, setVoucherPreviewOpen] = React.useState(false);
  const [previewExpenseId, setPreviewExpenseId] = React.useState<string | null>(null);
  const [batchDialogState, setBatchDialogState] = React.useState<{
    shipment: ShipmentExpenseGroup;
    items: SelectedBatchExpenseItem[];
  } | null>(null);

  const [selectedIds, setSelectedIds] = React.useState<Set<string>>(() => new Set());
  const [scopeOverrides, setScopeOverrides] = React.useState<
    Record<string, Exclude<BatchPushScope, 'NONE'>>
  >({});

  const reqSeqRef = React.useRef(0);
  const prevShipmentIdRef = React.useRef(state.shipment.id);

  if (prevShipmentIdRef.current !== state.shipment.id) {
    prevShipmentIdRef.current = state.shipment.id;
    setSelectedIds(new Set());
    setScopeOverrides({});
  }

  const loadTallyData = React.useCallback(
    async (background = false) => {
      const seq = ++reqSeqRef.current;
      if (background) {
        setRefreshing(true);
      } else {
        setLoading(true);
      }
      setLoadError(null);
      try {
        const [loadedSettings, shipRows, expRows] = await Promise.all([
          tallyService.getSettings(),
          tallyService.listEligibleShipments(state.shipment.id),
          tallyService.listEligibleExpenseInvoices(''),
        ]);
        if (seq !== reqSeqRef.current) return;
        setSettings(loadedSettings);
        const exactRow =
          (shipRows ?? []).find((r) => r.shipmentId === state.shipment.id) ?? null;
        setVoucherRow(exactRow);
        setAllExpenseRows(expRows ?? []);
      } catch (err) {
        if (seq !== reqSeqRef.current) return;
        const msg = err instanceof Error ? err.message : String(err);
        setLoadError(msg);
        if (background) {
          toast.error(msg);
        }
      } finally {
        if (seq === reqSeqRef.current) {
          setLoading(false);
          setRefreshing(false);
        }
      }
    },
    [state.shipment.id],
  );

  React.useEffect(() => {
    void loadTallyData(false);
  }, [loadTallyData]);

  const handleMutated = React.useCallback(async () => {
    await Promise.all([loadTallyData(true), onRefreshState()]);
  }, [loadTallyData, onRefreshState]);

  const livePushEnabled = Boolean(settings?.livePushEnabled);
  const batchRunMode: BatchRunMode = livePushEnabled ? 'LIVE' : 'XML';

  const shipmentExpenseRows = React.useMemo(
    () =>
      groupExpenseRowsByCha(
        (allExpenseRows ?? []).filter((r) => r.shipmentId === state.shipment.id),
      ),
    [allExpenseRows, state.shipment.id],
  );

  const shipmentExpenseGroup = React.useMemo<ShipmentExpenseGroup>(() => {
    const groups = groupExpenseRowsByShipment(shipmentExpenseRows);
    if (groups.length > 0) {
      return groups[0]!;
    }
    return {
      shipmentId: state.shipment.id,
      shipmentInvoiceNo: state.shipment.invoiceNumber,
      shipmentInvoiceDate: state.shipment.invoiceDate,
      shipmentMode: state.shipment.shipmentMode,
      beNumber: state.boe?.beNumber || '',
      beDate: state.boe?.beDate || '',
      supplierName: state.shipment.supplierName || state.shipment.supplierId,
      supplierShortName: '',
      rows: shipmentExpenseRows,
      totalNetPayableInr: 0,
      actionableCount: 0,
      finishedCount: 0,
      blockedCount: 0,
      needsMappingCount: 0,
    };
  }, [shipmentExpenseRows, state.shipment, state.boe]);

  const expenseMetrics = React.useMemo(() => {
    let ready = 0;
    let needsMapping = 0;
    let finished = 0;
    let attention = 0;
    for (const r of shipmentExpenseRows) {
      if (isExpenseRowFinished(r)) finished += 1;
      if (r.needsMapping) needsMapping += 1;
      if (r.eligible && !r.needsMapping && !isExpenseRowFinished(r)) ready += 1;
      if (expenseRowNeedsAttention(r)) attention += 1;
    }
    return { ready, needsMapping, finished, attention };
  }, [shipmentExpenseRows]);

  const validSelectedSet = React.useMemo(() => {
    const byId = new Map(shipmentExpenseRows.map((r) => [r.expenseInvoiceId, r]));
    const next = new Set<string>();
    for (const id of selectedIds) {
      const r = byId.get(id);
      if (r && isRowSelectableForBatch(r, batchRunMode)) {
        next.add(id);
      }
    }
    return next;
  }, [shipmentExpenseRows, selectedIds, batchRunMode]);

  const bulkSelectableRows = React.useMemo(
    () => shipmentExpenseRows.filter((r) => isRowBulkSelectable(r, batchRunMode)),
    [shipmentExpenseRows, batchRunMode],
  );

  const allBulkSelected =
    bulkSelectableRows.length > 0 &&
    bulkSelectableRows.every((r) => validSelectedSet.has(r.expenseInvoiceId));

  const getEffectiveScope = React.useCallback(
    (row: TallyExpenseQueueRow): BatchPushScope => {
      const available = getAvailableBatchScopes(row, batchRunMode);
      if (available.length === 0) return 'NONE';
      const ov = scopeOverrides[row.expenseInvoiceId];
      if (ov && available.includes(ov)) return ov;
      return getDefaultBatchScope(row, batchRunMode);
    },
    [batchRunMode, scopeOverrides],
  );

  const selectedItems = React.useMemo<SelectedBatchExpenseItem[]>(() => {
    const selected = groupExpenseRowsByCha(
      shipmentExpenseRows.filter((r) => validSelectedSet.has(r.expenseInvoiceId)),
    );
    const items: SelectedBatchExpenseItem[] = [];
    for (const row of selected) {
      const scope = getEffectiveScope(row);
      if (scope !== 'NONE') {
        items.push({ row, scope });
      }
    }
    return items;
  }, [shipmentExpenseRows, validSelectedSet, getEffectiveScope]);

  const voucherCount = React.useMemo(() => countBatchVouchers(selectedItems), [selectedItems]);
  const selectedNetTotal = React.useMemo(
    () => selectedItems.reduce((sum, item) => sum + item.row.netPayableInr, 0),
    [selectedItems],
  );

  const chaCoveredIds = React.useMemo(
    () =>
      new Set(
        selectedItems
          .filter((item) => item.scope === 'BILL_AND_CHA' || item.scope === 'CHA_ONLY')
          .map((item) => item.row.expenseInvoiceId),
      ),
    [selectedItems],
  );

  const handleToggleRow = (row: TallyExpenseQueueRow, checked: boolean) => {
    if (!canPush || !isRowSelectableForBatch(row, batchRunMode)) return;
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (checked) {
        next.add(row.expenseInvoiceId);
      } else {
        next.delete(row.expenseInvoiceId);
      }
      return next;
    });
  };

  const handleToggleAllReady = (checked: boolean) => {
    if (!canPush || bulkSelectableRows.length === 0) return;
    setSelectedIds((prev) => {
      const next = new Set(prev);
      for (const row of bulkSelectableRows) {
        if (checked) {
          next.add(row.expenseInvoiceId);
        } else {
          next.delete(row.expenseInvoiceId);
        }
      }
      return next;
    });
  };

  const handleAddEarlierMembers = (members: TallyExpenseQueueRow[]) => {
    if (!canPush) return;
    const fixable = members.filter((m) => {
      if (!isRowSelectableForBatch(m, batchRunMode)) return false;
      return getAvailableBatchScopes(m, batchRunMode).some((s) => s !== 'BILL_ONLY');
    });
    if (fixable.length === 0) return;
    setSelectedIds((prev) => {
      const next = new Set(prev);
      for (const m of fixable) {
        next.add(m.expenseInvoiceId);
      }
      return next;
    });
    setScopeOverrides((prev) => {
      const next = { ...prev };
      for (const m of fixable) {
        const scope = getAvailableBatchScopes(m, batchRunMode).find((s) => s !== 'BILL_ONLY');
        if (scope === 'BILL_AND_CHA' || scope === 'CHA_ONLY') {
          next[m.expenseInvoiceId] = scope;
        }
      }
      return next;
    });
  };

  const invStatus = voucherRow?.invoiceStatus || state.tally?.invoiceStatus || '';
  const invVoucherNo = voucherRow?.invoiceVoucherNumber || state.tally?.invoiceVoucherNumber || '';
  const boeStatus = voucherRow?.boeStatus || state.tally?.boeStatus || '';
  const boeVoucherNo = voucherRow?.boeVoucherNumber || state.tally?.boeVoucherNumber || '';
  const invMeta = getShipmentVoucherStatusMeta(invStatus, invVoucherNo);
  const boeMeta = getShipmentVoucherStatusMeta(boeStatus, boeVoucherNo);

  return (
    <div className="space-y-4" data-step-slot="tally_prime">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <Badge variant={livePushEnabled ? 'success' : 'secondary'}>
            {livePushEnabled ? 'Live Push Enabled (Phase 1b)' : 'XML Export Mode (Phase 1a)'}
          </Badge>
          {settings?.tallyCompanyName && (
            <span>
              Company: <strong className="text-foreground">{settings.tallyCompanyName}</strong>
            </span>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={loading || refreshing}
            onClick={() => void loadTallyData(true)}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} />
            <span>Refresh Tally Status</span>
          </Button>
          <Button type="button" size="sm" variant="outline" asChild>
            <Link to="/tally-mapping">
              <Link2 className="h-3.5 w-3.5" />
              <span>Tally Name Mapping</span>
            </Link>
          </Button>
        </div>
      </div>

      {!canPush && (
        <StatusBanner
          variant="info"
          title="Read-only Tally access"
          description="You can inspect Tally voucher status and previews, but tally.push permission is required to export XML, push vouchers, or mark entries done."
        />
      )}

      {loadError && (
        <StatusBanner
          variant="destructive"
          title="Failed to load Tally Prime status"
          description={loadError}
        />
      )}

      {/* Card 1: Shipment Vouchers */}
      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <Send className="h-4 w-4 text-primary" />
                Shipment Vouchers (Purchase &amp; Import Purchases)
              </CardTitle>
              <CardDescription>
                Push or export Tally XML for the supplier commercial invoice and Bill of Entry duty voucher.
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {voucherRow && (
                <Button
                  type="button"
                  size="sm"
                  onClick={() => setVoucherPreviewOpen(true)}
                >
                  {livePushEnabled ? (
                    <Send className="h-3.5 w-3.5" />
                  ) : (
                    <FileCode2 className="h-3.5 w-3.5" />
                  )}
                  <span>Preview &amp; Push Vouchers</span>
                </Button>
              )}
              <Button type="button" size="sm" variant="outline" asChild>
                <Link to={`/tally-push?shipmentId=${encodeURIComponent(state.shipment.id)}`}>
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>Open Tally Voucher Push</span>
                </Link>
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-3 text-xs">
          {loading ? (
            <div className="py-4 text-center text-muted-foreground">
              Loading shipment voucher status...
            </div>
          ) : !voucherRow ? (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-dashed border-border bg-muted/20 p-4">
              <div className="space-y-1">
                <div className="font-medium text-foreground">
                  Shipment not yet eligible for Tally Purchase/BOE vouchers
                </div>
                <p className="text-muted-foreground">
                  Link a Bill of Entry and complete the BOE duty calculation in Step 4 before previewing or pushing shipment vouchers.
                </p>
              </div>
              <Button type="button" size="sm" variant="outline" onClick={onGoToBoeFinal}>
                Go to BOE Final Copy
              </Button>
            </div>
          ) : (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <div className="rounded-md border border-border bg-muted/20 p-3 space-y-1">
                <div className="text-muted-foreground">Eligibility</div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <Badge variant={voucherRow.eligible ? 'success' : 'destructive'}>
                    {voucherRow.eligibilityBadge || (voucherRow.eligible ? 'Ready' : 'Blocked')}
                  </Badge>
                  {voucherRow.changedAfterPush && (
                    <Badge variant="warning" className="gap-1 text-[10px]">
                      <GitCompareArrows className="h-3 w-3" />
                      Drift Detected
                    </Badge>
                  )}
                </div>
                {!voucherRow.eligible && voucherRow.ineligibleReason && (
                  <p className="text-[11px] text-destructive">{voucherRow.ineligibleReason}</p>
                )}
              </div>

              <div className="rounded-md border border-border bg-muted/20 p-3 space-y-1">
                <div className="text-muted-foreground">Invoice Entry</div>
                <Badge variant={invMeta.variant}>{invMeta.label}</Badge>
                <div className="font-mono text-muted-foreground">
                  {voucherRow.invoiceAmountInr > 0
                    ? `INR ${formatWholeINR(voucherRow.invoiceAmountInr)}`
                    : '—'}
                </div>
              </div>

              <div className="rounded-md border border-border bg-muted/20 p-3 space-y-1">
                <div className="text-muted-foreground">BOE Entry</div>
                <Badge variant={boeMeta.variant}>{boeMeta.label}</Badge>
                <div className="font-mono text-muted-foreground">
                  {voucherRow.customsDutyTotalInr > 0
                    ? `Duty INR ${formatWholeINR(voucherRow.customsDutyTotalInr)}`
                    : '—'}
                </div>
              </div>

              <div className="rounded-md border border-border bg-muted/20 p-3 space-y-1">
                <div className="text-muted-foreground">BE No / Delivery</div>
                <div className="font-mono font-semibold text-foreground">
                  {voucherRow.beNumber || 'No BE'}
                </div>
                <div className="text-muted-foreground">
                  Del: {voucherRow.deliveryDate || 'Pending'}
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Card 2: Expense Vouchers */}
      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <Receipt className="h-4 w-4 text-primary" />
                Expense Vouchers ({shipmentExpenseRows.length})
              </CardTitle>
              <CardDescription>
                Expense Bills &amp; CHA Reimbursements linked to this shipment.
                {shipmentExpenseRows.length > 0 && (
                  <>
                    {' '}
                    Ready: <strong>{expenseMetrics.ready}</strong> • Finished:{' '}
                    <strong>{expenseMetrics.finished}</strong>
                    {expenseMetrics.needsMapping > 0 && (
                      <>
                        {' '}
                        • Needs Mapping:{' '}
                        <strong className="text-amber-600 dark:text-amber-400">
                          {expenseMetrics.needsMapping}
                        </strong>
                      </>
                    )}
                    {expenseMetrics.attention > 0 && (
                      <>
                        {' '}
                        • Attention:{' '}
                        <strong className="text-destructive">{expenseMetrics.attention}</strong>
                      </>
                    )}
                  </>
                )}
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {bulkSelectableRows.length > 0 && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canPush}
                  onClick={() => handleToggleAllReady(!allBulkSelected)}
                >
                  <CheckSquare className="h-3.5 w-3.5" />
                  <span>{allBulkSelected ? 'Clear Ready' : 'Select All Ready'}</span>
                </Button>
              )}
              <Button type="button" size="sm" variant="outline" asChild>
                <Link to={`/tally-expenses?shipmentId=${encodeURIComponent(state.shipment.id)}`}>
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>Open Expense Vouchers</span>
                </Link>
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-3 text-xs">
          {loading ? (
            <div className="py-4 text-center text-muted-foreground">
              Loading expense vouchers...
            </div>
          ) : shipmentExpenseRows.length === 0 ? (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-dashed border-border bg-muted/20 p-4">
              <div className="space-y-1">
                <div className="font-medium text-foreground">
                  No expense bills recorded for this shipment
                </div>
                <p className="text-muted-foreground">
                  Record CHA, freight, CFS, or warehouse expense bills in Step 6 before pushing expense vouchers to Tally.
                </p>
              </div>
              <Button type="button" size="sm" variant="outline" onClick={onGoToExpenses}>
                Go to Expenses Entry
              </Button>
            </div>
          ) : (
            <>
              <div className="overflow-x-auto rounded-md border">
                <Table>
                  <TableHeader>
                    <TableRow className="text-xs">
                      <TableHead className="w-10">
                        <input
                          type="checkbox"
                          aria-label="Select all ready expense invoices"
                          checked={allBulkSelected}
                          disabled={!canPush || bulkSelectableRows.length === 0}
                          onChange={(e) => handleToggleAllReady(e.target.checked)}
                          className="h-4 w-4 rounded border-input accent-primary"
                        />
                      </TableHead>
                      <TableHead>Vendor Invoice</TableHead>
                      <TableHead>Service Provider</TableHead>
                      <TableHead>Push Scope</TableHead>
                      <TableHead className="text-right">Net Payable (INR)</TableHead>
                      <TableHead>Bill Status</TableHead>
                      <TableHead>CHA Status</TableHead>
                      <TableHead className="text-right">Actions</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {shipmentExpenseRows.map((row) => {
                      const selectable = isRowSelectableForBatch(row, batchRunMode);
                      const checked = validSelectedSet.has(row.expenseInvoiceId);
                      const availableScopes = getAvailableBatchScopes(row, batchRunMode);
                      const effectiveScope = getEffectiveScope(row);
                      const billMeta = getExpenseEntryStatusMeta(
                        row.billStatus,
                        row.billVoucherNumber,
                      );
                      const chaMeta = getExpenseEntryStatusMeta(
                        row.chaStatus,
                        row.chaVoucherNumber,
                      );

                      const rowCoversCha = chaCoveredIds.has(row.expenseInvoiceId);
                      const earlierUncovered =
                        checked && rowCoversCha
                          ? findUnselectedEarlierChaMembers(row, allExpenseRows, chaCoveredIds)
                          : [];
                      const earlierHere = earlierUncovered.filter(
                        (m) => m.shipmentId === state.shipment.id,
                      );
                      const earlierElsewhere = earlierUncovered.filter(
                        (m) => m.shipmentId !== state.shipment.id,
                      );

                      return (
                        <React.Fragment key={row.expenseInvoiceId}>
                          <TableRow>
                            <TableCell>
                              <input
                                type="checkbox"
                                aria-label={`Select ${row.invoiceNo || row.expenseInvoiceId}`}
                                checked={checked}
                                disabled={!canPush || !selectable}
                                onChange={(e) => handleToggleRow(row, e.target.checked)}
                                className="h-4 w-4 rounded border-input accent-primary"
                              />
                            </TableCell>
                            <TableCell>
                              <div className="font-semibold text-foreground">
                                {row.invoiceNo || row.expenseInvoiceId}
                              </div>
                              <div className="text-[11px] text-muted-foreground">
                                {row.invoiceDate || '—'}
                              </div>
                              <div className="mt-1 flex flex-wrap gap-1">
                                {!row.eligible ? (
                                  <Badge variant="destructive" className="text-[10px]">
                                    {row.eligibilityBadge || row.ineligibleReason || 'Blocked'}
                                  </Badge>
                                ) : row.needsMapping ? (
                                  <Badge
                                    variant="warning"
                                    className="text-[10px]"
                                    title={(row.mappingIssues ?? []).join('; ')}
                                  >
                                    Needs Mapping
                                  </Badge>
                                ) : (
                                  <Badge variant="success" className="text-[10px]">
                                    {row.eligibilityBadge || 'Ready'}
                                  </Badge>
                                )}
                                {row.changedAfterPush && (
                                  <Badge variant="warning" className="gap-1 text-[10px]">
                                    <GitCompareArrows className="h-2.5 w-2.5" />
                                    Drift
                                  </Badge>
                                )}
                              </div>
                            </TableCell>
                            <TableCell>
                              <div className="font-medium">{row.serviceProviderName || '—'}</div>
                              {row.isPaidByClearingAgent && (
                                <div className="mt-0.5 text-[11px] text-muted-foreground">
                                  CHA: {row.clearingAgentName || row.clearingAgentId}
                                  {row.chaReimburseInvoiceNo
                                    ? ` (${row.chaReimburseInvoiceNo})`
                                    : ''}
                                </div>
                              )}
                            </TableCell>
                            <TableCell>
                              {availableScopes.length === 2 ? (
                                <Select
                                  value={effectiveScope}
                                  disabled={!canPush}
                                  onValueChange={(value) =>
                                    setScopeOverrides((prev) => ({
                                      ...prev,
                                      [row.expenseInvoiceId]: value as Exclude<
                                        BatchPushScope,
                                        'NONE'
                                      >,
                                    }))
                                  }
                                >
                                  <SelectTrigger
                                    className="h-8 w-32 text-xs"
                                    aria-label={`Push scope for ${row.invoiceNo || row.expenseInvoiceId}`}
                                  >
                                    <SelectValue />
                                  </SelectTrigger>
                                  <SelectContent>
                                    {availableScopes.map((opt) => (
                                      <SelectItem key={opt} value={opt}>
                                        {SCOPE_LABELS[opt]}
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                              ) : (
                                <Badge variant={availableScopes.length === 1 ? 'secondary' : 'outline'}>
                                  {SCOPE_LABELS[effectiveScope]}
                                </Badge>
                              )}
                            </TableCell>
                            <TableCell className="text-right font-mono font-semibold whitespace-nowrap">
                              {formatWholeINR(row.netPayableInr)}
                            </TableCell>
                            <TableCell>
                              <Badge variant={billMeta.variant}>{billMeta.label}</Badge>
                            </TableCell>
                            <TableCell>
                              {row.isPaidByClearingAgent ? (
                                <Badge variant={chaMeta.variant}>{chaMeta.label}</Badge>
                              ) : (
                                <span className="text-muted-foreground">N/A</span>
                              )}
                            </TableCell>
                            <TableCell className="text-right">
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                onClick={() => setPreviewExpenseId(row.expenseInvoiceId)}
                              >
                                <Eye className="h-3.5 w-3.5" />
                                <span>Preview</span>
                              </Button>
                            </TableCell>
                          </TableRow>

                          {(earlierHere.length > 0 || earlierElsewhere.length > 0) && (
                            <TableRow className="bg-amber-500/10">
                              <TableCell colSpan={8} className="py-2">
                                <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-amber-800 dark:text-amber-300">
                                  <div className="flex items-center gap-2">
                                    <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                                    <span>
                                      {earlierHere.length > 0
                                        ? `Earlier invoice(s) in CHA ${row.chaReimburseInvoiceNo} must be included in order.`
                                        : `Earlier invoice in CHA ${row.chaReimburseInvoiceNo} belongs to another shipment (${earlierElsewhere[0]?.shipmentInvoiceNo || earlierElsewhere[0]?.shipmentId}) — push it from that shipment first.`}
                                    </span>
                                  </div>
                                  {earlierHere.length > 0 && (
                                    <Button
                                      type="button"
                                      size="sm"
                                      variant="outline"
                                      disabled={!canPush}
                                      onClick={() => handleAddEarlierMembers(earlierHere)}
                                      className="h-7 px-2.5 text-xs"
                                    >
                                      Add Earlier
                                    </Button>
                                  )}
                                </div>
                              </TableCell>
                            </TableRow>
                          )}
                        </React.Fragment>
                      );
                    })}
                  </TableBody>
                </Table>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted/30 px-4 py-2.5">
                <div className="text-xs font-medium text-foreground">
                  {selectedItems.length} invoice(s) • {voucherCount} voucher(s) • Net ₹
                  {formatWholeINR(selectedNetTotal)}
                </div>
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={selectedItems.length === 0}
                    onClick={() => setSelectedIds(new Set())}
                  >
                    Clear
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    disabled={!canPush || selectedItems.length === 0}
                    onClick={() =>
                      setBatchDialogState({
                        shipment: shipmentExpenseGroup,
                        items: selectedItems,
                      })
                    }
                  >
                    {batchRunMode === 'XML' ? (
                      <FileCode2 className="h-3.5 w-3.5" />
                    ) : (
                      <Send className="h-3.5 w-3.5" />
                    )}
                    <span>
                      {batchRunMode === 'XML'
                        ? 'Preview & Export Selected'
                        : 'Preview & Push Selected'}
                    </span>
                  </Button>
                </div>
              </div>
            </>
          )}
        </CardContent>
      </Card>

      <TallyVoucherPreviewDialog
        shipmentId={voucherPreviewOpen ? state.shipment.id : null}
        open={voucherPreviewOpen}
        onOpenChange={setVoucherPreviewOpen}
        settings={settings}
        driftDiffs={voucherRow?.driftDiffs}
        onMutated={() => void handleMutated()}
      />

      <TallyExpensePreviewDialog
        expenseInvoiceId={previewExpenseId}
        open={Boolean(previewExpenseId)}
        onOpenChange={(open) => {
          if (!open) setPreviewExpenseId(null);
        }}
        settings={settings}
        driftDiffs={
          shipmentExpenseRows.find((r) => r.expenseInvoiceId === previewExpenseId)?.driftDiffs
        }
        onMutated={() => void handleMutated()}
      />

      <TallyBatchExpensePreviewDialog
        open={Boolean(batchDialogState)}
        onOpenChange={(open) => {
          if (!open) setBatchDialogState(null);
        }}
        shipment={batchDialogState?.shipment ?? null}
        items={batchDialogState?.items ?? []}
        settings={settings}
        onMutated={() => void handleMutated()}
        onOpenSinglePreview={(id) => {
          setBatchDialogState(null);
          setPreviewExpenseId(id);
        }}
      />
    </div>
  );
}
