import * as React from 'react';
import {
  AlertTriangle,
  ArrowRight,
  CheckSquare,
  Eye,
  GitCompareArrows,
  PackageOpen,
  Send,
  FileCode2,
} from 'lucide-react';
import {
  countBatchVouchers,
  findUnselectedEarlierChaMembers,
  formatWholeINR,
  getAvailableBatchScopes,
  getDefaultBatchScope,
  getExpenseEntryStatusMeta,
  groupExpenseRowsByCha,
  groupExpenseRowsByShipment,
  isRowBulkSelectable,
  isRowSelectableForBatch,
  type BatchPushScope,
  type BatchRunMode,
  type ShipmentExpenseGroup,
} from '@/components/tally/tally-expense-helpers';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { SearchableCombobox, type ComboboxOption } from '@/components/ui/searchable-combobox';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { EmptyState } from '@/components/ui/state-view';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { ACTIVE_BLOCKING_STATUSES, type TallyExpenseQueueRow } from '@/services/tally-service';

export interface SelectedBatchExpenseItem {
  row: TallyExpenseQueueRow;
  scope: Exclude<BatchPushScope, 'NONE'>;
}

export interface TallyShipmentExpensesPanelProps {
  rows: TallyExpenseQueueRow[];
  canPush: boolean;
  mode: BatchRunMode;
  selectedShipmentId: string;
  onSelectShipmentId: (id: string) => void;
  onOpenSinglePreview: (expenseInvoiceId: string) => void;
  onOpenBatchPreview: (shipment: ShipmentExpenseGroup, items: SelectedBatchExpenseItem[]) => void;
}

const SCOPE_LABELS: Record<BatchPushScope, string> = {
  BILL_AND_CHA: 'Bill + CHA',
  BILL_ONLY: 'Bill Only',
  CHA_ONLY: 'CHA Only',
  NONE: 'Not Pushable',
};

function formatShipmentSublabel(group: ShipmentExpenseGroup): string {
  const boeLabel = group.beNumber.trim() ? `BOE ${group.beNumber}` : 'No BOE';
  const supplierLabel = group.supplierShortName || group.supplierName;
  return [
    boeLabel,
    group.shipmentMode,
    supplierLabel,
    `${group.actionableCount} ready / ${group.finishedCount} done`,
  ]
    .filter(Boolean)
    .join(' · ');
}

function getRowDisabledReason(
  row: TallyExpenseQueueRow,
  canPush: boolean,
  mode: BatchRunMode,
): string | undefined {
  if (!canPush) {
    return 'Requires tally.push permission to select invoices.';
  }
  if (isRowSelectableForBatch(row, mode)) {
    return undefined;
  }
  if (!row.eligible) {
    return row.ineligibleReason || row.eligibilityBadge || 'Invoice is not eligible for Tally push.';
  }
  if (row.needsMapping) {
    return (
      (row.mappingIssues ?? []).filter(Boolean).join('; ') || 'Needs Tally ledger mapping.'
    );
  }
  const hasBlockingStatus =
    ACTIVE_BLOCKING_STATUSES.has(row.billStatus) ||
    (row.isPaidByClearingAgent && ACTIVE_BLOCKING_STATUSES.has(row.chaStatus));
  if (hasBlockingStatus) {
    return 'Entry is locked due to an active push or unresolved incident/unknown status.';
  }
  if (mode === 'XML') {
    return 'All required vouchers are already exported or completed.';
  }
  return 'All required vouchers are already pushed or marked manual done.';
}

function getChaCoveringScope(
  row: TallyExpenseQueueRow,
  mode: BatchRunMode,
): Exclude<BatchPushScope, 'NONE' | 'BILL_ONLY'> | null {
  if (!isRowSelectableForBatch(row, mode)) return null;
  const scope = getAvailableBatchScopes(row, mode).find((s) => s !== 'BILL_ONLY');
  return scope === 'BILL_AND_CHA' || scope === 'CHA_ONLY' ? scope : null;
}

function formatGroupPositions(members: TallyExpenseQueueRow[]): string {
  return members.map((m) => m.chaGroupIndex).join(', ');
}

function setsEqual(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  if (a.size !== b.size) return false;
  for (const item of a) {
    if (!b.has(item)) return false;
  }
  return true;
}

export function TallyShipmentExpensesPanel({
  rows,
  canPush,
  mode,
  selectedShipmentId,
  onSelectShipmentId,
  onOpenSinglePreview,
  onOpenBatchPreview,
}: TallyShipmentExpensesPanelProps) {
  const [selectedIds, setSelectedIds] = React.useState<Set<string>>(() => new Set());
  const [scopeOverrides, setScopeOverrides] = React.useState<
    Record<string, Exclude<BatchPushScope, 'NONE'>>
  >({});
  const [filterMode, setFilterMode] = React.useState<'ALL' | 'PUSHABLE'>('ALL');
  const [prevShipmentId, setPrevShipmentId] = React.useState(selectedShipmentId);

  if (prevShipmentId !== selectedShipmentId) {
    setPrevShipmentId(selectedShipmentId);
    setSelectedIds(new Set());
    setScopeOverrides({});
    setFilterMode('ALL');
  }

  const groups = React.useMemo(() => groupExpenseRowsByShipment(rows), [rows]);

  const shipmentOptions = React.useMemo<ComboboxOption[]>(
    () =>
      groups.map((group) => ({
        value: group.shipmentId,
        label: group.shipmentInvoiceNo || group.shipmentId,
        sublabel: formatShipmentSublabel(group),
        keywords: [
          group.beNumber,
          group.supplierName,
          group.supplierShortName,
          group.shipmentId,
          group.shipmentMode,
        ]
          .filter(Boolean)
          .join(' '),
      })),
    [groups],
  );

  const selectedGroup = React.useMemo(
    () => groups.find((g) => g.shipmentId === selectedShipmentId) ?? null,
    [groups, selectedShipmentId],
  );

  const quickActionableGroups = React.useMemo(
    () => groups.filter((g) => g.actionableCount > 0).slice(0, 5),
    [groups],
  );

  // Prune stale selections and invalid scope overrides whenever rows or mode change
  React.useEffect(() => {
    if (!selectedGroup) {
      setSelectedIds((prev) => (prev.size === 0 ? prev : new Set()));
      setScopeOverrides((prev) => (Object.keys(prev).length === 0 ? prev : {}));
      return;
    }

    const rowMap = new Map(selectedGroup.rows.map((r) => [r.expenseInvoiceId, r]));

    setSelectedIds((prev) => {
      if (prev.size === 0) return prev;
      const next = new Set<string>();
      for (const id of prev) {
        const row = rowMap.get(id);
        if (row && isRowSelectableForBatch(row, mode)) {
          next.add(id);
        }
      }
      return setsEqual(prev, next) ? prev : next;
    });

    setScopeOverrides((prev) => {
      const entries = Object.entries(prev);
      if (entries.length === 0) return prev;
      let changed = false;
      const next: Record<string, Exclude<BatchPushScope, 'NONE'>> = {};
      for (const [id, scope] of entries) {
        const row = rowMap.get(id);
        if (
          row &&
          isRowSelectableForBatch(row, mode) &&
          getAvailableBatchScopes(row, mode).includes(scope)
        ) {
          next[id] = scope;
        } else {
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [selectedGroup, mode]);

  const validSelectedSet = React.useMemo(() => {
    if (!selectedGroup) return new Set<string>();
    const rowMap = new Map(selectedGroup.rows.map((r) => [r.expenseInvoiceId, r]));
    const next = new Set<string>();
    for (const id of selectedIds) {
      const row = rowMap.get(id);
      if (row && isRowSelectableForBatch(row, mode)) {
        next.add(id);
      }
    }
    return next;
  }, [selectedGroup, selectedIds, mode]);

  const pushableRows = React.useMemo(
    () => (selectedGroup ? selectedGroup.rows.filter((r) => isRowSelectableForBatch(r, mode)) : []),
    [selectedGroup, mode],
  );

  const bulkSelectableRows = React.useMemo(
    () => (selectedGroup ? selectedGroup.rows.filter((r) => isRowBulkSelectable(r, mode)) : []),
    [selectedGroup, mode],
  );

  const displayedRows = React.useMemo(() => {
    if (!selectedGroup) return [];
    return filterMode === 'PUSHABLE' ? pushableRows : selectedGroup.rows;
  }, [selectedGroup, filterMode, pushableRows]);

  const allBulkSelected =
    bulkSelectableRows.length > 0 &&
    bulkSelectableRows.every((r) => validSelectedSet.has(r.expenseInvoiceId));

  const getEffectiveScope = React.useCallback(
    (row: TallyExpenseQueueRow): BatchPushScope => {
      const available = getAvailableBatchScopes(row, mode);
      if (available.length === 0) return 'NONE';
      const override = scopeOverrides[row.expenseInvoiceId];
      if (override && available.includes(override)) {
        return override;
      }
      return getDefaultBatchScope(row, mode);
    },
    [mode, scopeOverrides],
  );

  const selectedItems = React.useMemo<SelectedBatchExpenseItem[]>(() => {
    if (!selectedGroup) return [];
    const selectedRows = groupExpenseRowsByCha(
      selectedGroup.rows.filter((r) => validSelectedSet.has(r.expenseInvoiceId)),
    );
    const items: SelectedBatchExpenseItem[] = [];
    for (const row of selectedRows) {
      const scope = getEffectiveScope(row);
      if (scope !== 'NONE') {
        items.push({ row, scope });
      }
    }
    return items;
  }, [selectedGroup, validSelectedSet, getEffectiveScope]);

  const voucherCount = React.useMemo(() => countBatchVouchers(selectedItems), [selectedItems]);
  const selectedNetTotal = React.useMemo(
    () => selectedItems.reduce((sum, item) => sum + item.row.netPayableInr, 0),
    [selectedItems],
  );

  // Only selections whose scope pushes the CHA entry keep the CHA group order intact.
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
    if (!canPush || !isRowSelectableForBatch(row, mode)) return;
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

  const handleSelectAllReady = () => {
    if (!canPush || bulkSelectableRows.length === 0) return;
    setSelectedIds((prev) => {
      const next = new Set(prev);
      for (const row of bulkSelectableRows) {
        next.add(row.expenseInvoiceId);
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
    const fixable = members.filter((m) => getChaCoveringScope(m, mode) !== null);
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
        const scope = getChaCoveringScope(m, mode);
        if (scope) {
          next[m.expenseInvoiceId] = scope;
        }
      }
      return next;
    });
  };

  const handleScopeChange = (
    expenseInvoiceId: string,
    scope: Exclude<BatchPushScope, 'NONE'>,
  ) => {
    setScopeOverrides((prev) => ({
      ...prev,
      [expenseInvoiceId]: scope,
    }));
  };

  const handleClearSelection = () => {
    setSelectedIds(new Set());
  };

  const primaryActionLabel =
    mode === 'XML' ? 'Preview & Export Selected' : 'Preview & Push Selected';

  return (
    <div className="space-y-4">
      {/* Shipment Picker */}
      <Card>
        <CardHeader className="pb-3">
          <CardTitle className="text-base">Select Shipment</CardTitle>
          <CardDescription>
            Choose a shipment to review all linked expense invoices and push or export vouchers in
            order.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="max-w-xl">
            <SearchableCombobox
              value={selectedShipmentId}
              onValueChange={onSelectShipmentId}
              options={shipmentOptions}
              ariaLabel="Select shipment"
              placeholder="Select a shipment..."
              searchPlaceholder="Search shipment by invoice, BOE, supplier..."
              emptyText="No shipments found."
            />
          </div>

          {!selectedGroup && quickActionableGroups.length > 0 && (
            <div className="space-y-2 pt-1">
              <div className="text-xs font-medium text-muted-foreground">
                Quick select shipments with ready invoices
              </div>
              <div className="flex flex-wrap gap-2">
                {quickActionableGroups.map((group) => (
                  <Button
                    key={group.shipmentId}
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => onSelectShipmentId(group.shipmentId)}
                    className="h-auto gap-2 px-3 py-1.5 text-left"
                  >
                    <span className="font-mono text-xs font-semibold">
                      {group.shipmentInvoiceNo || group.shipmentId}
                    </span>
                    <Badge variant="success" className="text-[10px]">
                      {group.actionableCount} ready
                    </Badge>
                    <span className="text-[11px] text-muted-foreground">
                      {group.supplierShortName || group.supplierName}
                    </span>
                    <ArrowRight className="h-3 w-3 opacity-60" />
                  </Button>
                ))}
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {!selectedGroup ? (
        <Card>
          <CardContent className="py-8">
            <EmptyState
              icon={PackageOpen}
              title={
                groups.length === 0
                  ? 'No shipment expenses available'
                  : 'No shipment selected'
              }
              description={
                groups.length === 0
                  ? 'Expense invoices linked to shipments will appear here once created.'
                  : 'Pick a shipment from the selector above or click one of the ready shipments to review its expense invoices.'
              }
            />
          </CardContent>
        </Card>
      ) : (
        <>
          {/* Shipment Summary Header Card */}
          <Card>
            <CardContent className="flex flex-wrap items-center justify-between gap-4 pt-5">
              <div className="grid gap-x-6 gap-y-2 sm:grid-cols-2 lg:grid-cols-5">
                <div>
                  <div className="text-[11px] text-muted-foreground">Shipment Invoice</div>
                  <div className="font-mono text-sm font-semibold text-foreground">
                    {selectedGroup.shipmentInvoiceNo || selectedGroup.shipmentId}
                  </div>
                  <div className="text-xs text-muted-foreground">
                    {selectedGroup.shipmentInvoiceDate || '—'}
                  </div>
                </div>

                <div>
                  <div className="text-[11px] text-muted-foreground">Mode</div>
                  <div className="text-sm font-medium text-foreground">
                    {selectedGroup.shipmentMode || '—'}
                  </div>
                </div>

                <div>
                  <div className="text-[11px] text-muted-foreground">BOE No &amp; Date</div>
                  <div className="font-mono text-sm font-medium text-foreground">
                    {selectedGroup.beNumber.trim() ? `BOE ${selectedGroup.beNumber}` : 'No BOE'}
                  </div>
                  <div className="text-xs text-muted-foreground">
                    {selectedGroup.beDate || '—'}
                  </div>
                </div>

                <div>
                  <div className="text-[11px] text-muted-foreground">Supplier</div>
                  <div className="text-sm font-medium text-foreground">
                    {selectedGroup.supplierShortName || selectedGroup.supplierName || '—'}
                  </div>
                  {selectedGroup.supplierShortName &&
                    selectedGroup.supplierName &&
                    selectedGroup.supplierShortName !== selectedGroup.supplierName && (
                      <div className="text-xs text-muted-foreground">
                        {selectedGroup.supplierName}
                      </div>
                    )}
                </div>

                <div>
                  <div className="text-[11px] text-muted-foreground">
                    Invoices ({selectedGroup.rows.length})
                  </div>
                  <div className="font-mono text-sm font-semibold text-foreground">
                    Total Net ₹{formatWholeINR(selectedGroup.totalNetPayableInr)}
                  </div>
                  <div className="text-xs text-muted-foreground">
                    {selectedGroup.actionableCount} ready · {selectedGroup.finishedCount} done
                  </div>
                </div>
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <div className="inline-flex rounded-md border border-border bg-muted/40 p-0.5">
                  <Button
                    type="button"
                    size="sm"
                    variant={filterMode === 'ALL' ? 'default' : 'ghost'}
                    aria-pressed={filterMode === 'ALL'}
                    onClick={() => setFilterMode('ALL')}
                    className="h-7 px-2.5 text-xs"
                  >
                    All Invoices ({selectedGroup.rows.length})
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant={filterMode === 'PUSHABLE' ? 'default' : 'ghost'}
                    aria-pressed={filterMode === 'PUSHABLE'}
                    onClick={() => setFilterMode('PUSHABLE')}
                    className="h-7 px-2.5 text-xs"
                  >
                    Pushable Only ({pushableRows.length})
                  </Button>
                </div>

                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={!canPush || bulkSelectableRows.length === 0}
                  onClick={handleSelectAllReady}
                  className="gap-1.5"
                >
                  <CheckSquare className="h-3.5 w-3.5" />
                  Select All Ready
                </Button>
              </div>
            </CardContent>
          </Card>

          {/* Shipment Expenses Table */}
          <Card>
            <CardContent className="pt-5">
              {displayedRows.length === 0 ? (
                <EmptyState
                  icon={PackageOpen}
                  title="No pushable invoices in this shipment"
                  description="Switch to All Invoices to view finished, blocked, or unmapped expense invoices."
                />
              ) : (
                <div className="overflow-x-auto rounded-md border">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="w-10">
                          <input
                            type="checkbox"
                            aria-label="Select all ready invoices"
                            checked={allBulkSelected}
                            disabled={!canPush || bulkSelectableRows.length === 0}
                            onChange={(e) => handleToggleAllReady(e.target.checked)}
                            className="h-4 w-4 rounded border-input accent-primary"
                          />
                        </TableHead>
                        <TableHead>Vendor Invoice</TableHead>
                        <TableHead>Service Provider</TableHead>
                        <TableHead>Push Scope</TableHead>
                        <TableHead className="text-right">Base (INR)</TableHead>
                        <TableHead className="text-right">GST (INR)</TableHead>
                        <TableHead className="text-right">TDS (INR)</TableHead>
                        <TableHead className="text-right">Net Payable (INR)</TableHead>
                        <TableHead>Bill Status</TableHead>
                        <TableHead>CHA Status</TableHead>
                        <TableHead>Drift</TableHead>
                        <TableHead stickyActions className="text-right">
                          Actions
                        </TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {displayedRows.map((row) => {
                        const selectable = isRowSelectableForBatch(row, mode);
                        const checked = validSelectedSet.has(row.expenseInvoiceId);
                        const availableScopes = getAvailableBatchScopes(row, mode);
                        const effectiveScope = getEffectiveScope(row);
                        const disabledReason = getRowDisabledReason(row, canPush, mode);
                        const billMeta = getExpenseEntryStatusMeta(
                          row.billStatus,
                          row.billVoucherNumber,
                        );
                        const chaMeta = getExpenseEntryStatusMeta(
                          row.chaStatus,
                          row.chaVoucherNumber,
                        );
                        const isChaGrouped =
                          row.isPaidByClearingAgent &&
                          (row.chaGroupCount ?? 0) > 1 &&
                          Boolean(row.chaReimburseInvoiceNo);

                        const rowCoversCha = chaCoveredIds.has(row.expenseInvoiceId);
                        const earlierUncovered =
                          checked && rowCoversCha
                            ? findUnselectedEarlierChaMembers(row, rows, chaCoveredIds)
                            : [];
                        const earlierHere = earlierUncovered.filter(
                          (m) => m.shipmentId === selectedGroup.shipmentId,
                        );
                        const earlierNotSelected = earlierHere.filter(
                          (m) => !validSelectedSet.has(m.expenseInvoiceId),
                        );
                        const earlierBillOnly = earlierHere.filter((m) =>
                          validSelectedSet.has(m.expenseInvoiceId),
                        );
                        const earlierElsewhere = earlierUncovered.filter(
                          (m) => m.shipmentId !== selectedGroup.shipmentId,
                        );
                        const earlierFixable = earlierHere.filter(
                          (m) => getChaCoveringScope(m, mode) !== null,
                        );
                        const firstElsewhere = earlierElsewhere[0];

                        return (
                          <React.Fragment key={row.expenseInvoiceId}>
                            <TableRow
                              className={isChaGrouped ? 'border-l-2 border-l-info' : undefined}
                            >
                              <TableCell>
                                <input
                                  type="checkbox"
                                  aria-label={`Select ${row.invoiceNo || row.expenseInvoiceId}`}
                                  checked={checked}
                                  disabled={!canPush || !selectable}
                                  title={disabledReason}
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
                                {availableScopes.length === 2 ? (
                                  <Select
                                    value={effectiveScope}
                                    disabled={!canPush}
                                    onValueChange={(value) =>
                                      handleScopeChange(
                                        row.expenseInvoiceId,
                                        value as Exclude<BatchPushScope, 'NONE'>,
                                      )
                                    }
                                  >
                                    <SelectTrigger
                                      className="h-8 w-32 text-xs"
                                      aria-label={`Push scope for ${row.invoiceNo || row.expenseInvoiceId}`}
                                    >
                                      <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                      {availableScopes.map((scopeOpt) => (
                                        <SelectItem key={scopeOpt} value={scopeOpt}>
                                          {SCOPE_LABELS[scopeOpt]}
                                        </SelectItem>
                                      ))}
                                    </SelectContent>
                                  </Select>
                                ) : (
                                  <Badge
                                    variant={availableScopes.length === 1 ? 'secondary' : 'outline'}
                                  >
                                    {SCOPE_LABELS[effectiveScope]}
                                  </Badge>
                                )}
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
                                  <Badge variant="warning" className="gap-1 text-[11px]">
                                    <GitCompareArrows className="h-3 w-3" />
                                    Changed after push
                                  </Badge>
                                ) : (
                                  <span className="text-xs text-muted-foreground">—</span>
                                )}
                              </TableCell>

                              <TableCell className="text-right">
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="sm"
                                  onClick={() => onOpenSinglePreview(row.expenseInvoiceId)}
                                  className="gap-1.5"
                                >
                                  <Eye className="h-3.5 w-3.5" />
                                  Single Preview
                                </Button>
                              </TableCell>
                            </TableRow>

                            {earlierUncovered.length > 0 && (
                              <TableRow className="bg-warning-subtle/40 hover:bg-warning-subtle/50">
                                <TableCell colSpan={12} className="py-2">
                                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-warning">
                                    <div className="flex items-start gap-2">
                                      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                                      <div className="space-y-0.5">
                                        {earlierNotSelected.length > 0 && (
                                          <p>
                                            Earlier invoice in CHA {row.chaReimburseInvoiceNo} (
                                            {formatGroupPositions(earlierNotSelected)} of{' '}
                                            {row.chaGroupCount}) is not selected — push the group
                                            in order.
                                          </p>
                                        )}
                                        {earlierBillOnly.length > 0 && (
                                          <p>
                                            Earlier invoice in CHA {row.chaReimburseInvoiceNo} (
                                            {formatGroupPositions(earlierBillOnly)} of{' '}
                                            {row.chaGroupCount}) is selected as Bill Only — its CHA
                                            entry will not be pushed first.
                                          </p>
                                        )}
                                        {earlierElsewhere.map((m) => (
                                          <p key={m.expenseInvoiceId}>
                                            Earlier invoice in CHA {row.chaReimburseInvoiceNo} (
                                            {m.chaGroupIndex} of {row.chaGroupCount}) belongs to
                                            shipment {m.shipmentInvoiceNo || m.shipmentId} — push it
                                            from that shipment first.
                                          </p>
                                        ))}
                                      </div>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-2">
                                      {earlierHere.length > 0 && (
                                        <Button
                                          type="button"
                                          variant="outline"
                                          size="sm"
                                          disabled={!canPush || earlierFixable.length === 0}
                                          onClick={() => handleAddEarlierMembers(earlierFixable)}
                                          className="h-7 px-2.5 text-xs"
                                        >
                                          Add
                                        </Button>
                                      )}
                                      {firstElsewhere && (
                                        <Button
                                          type="button"
                                          variant="outline"
                                          size="sm"
                                          onClick={() => onSelectShipmentId(firstElsewhere.shipmentId)}
                                          className="h-7 px-2.5 text-xs"
                                        >
                                          Open {firstElsewhere.shipmentInvoiceNo || firstElsewhere.shipmentId}
                                        </Button>
                                      )}
                                    </div>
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
              )}

              {/* Selection Action Bar */}
              <div className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted/30 px-4 py-3">
                <div className="text-sm font-medium text-foreground">
                  {selectedItems.length} invoice(s) • {voucherCount} voucher(s) • Net ₹
                  {formatWholeINR(selectedNetTotal)}
                </div>

                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={selectedItems.length === 0}
                    onClick={handleClearSelection}
                  >
                    Clear
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    disabled={!canPush || selectedItems.length === 0}
                    onClick={() => onOpenBatchPreview(selectedGroup, selectedItems)}
                    className="gap-1.5"
                  >
                    {mode === 'XML' ? (
                      <FileCode2 className="h-4 w-4" />
                    ) : (
                      <Send className="h-4 w-4" />
                    )}
                    {primaryActionLabel}
                  </Button>
                </div>
              </div>
            </CardContent>
          </Card>
        </>
      )}
    </div>
  );
}
