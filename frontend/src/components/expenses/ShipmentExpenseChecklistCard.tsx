import * as React from 'react';
import {
  AlertTriangle,
  Ban,
  CheckCircle2,
  ClipboardCheck,
  ListPlus,
  Undo2,
} from 'lucide-react';
import { toast } from 'sonner';
import { makeLineKey, type DraftLine } from '@/components/expenses/ExpenseLinesGrid';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { resolveProviderTaxRates } from '@/lib/expense-calculator';
import {
  expenseService,
  formatPaiseINR,
  type ExpenseType,
  type ServiceProvider,
  type ShipmentExpenseChecklist,
  type ShipmentExpenseChecklistItem,
} from '@/services/expense-service';

export interface ProviderMissingExpenseGroup {
  providerId: string;
  items: ShipmentExpenseChecklistItem[];
}

export function formatChecklistProfile(checklist: ShipmentExpenseChecklist): string {
  const cat = checklist.cargoCategory || 'Unknown';
  const inc = checklist.incoterm || '—';
  return `${cat} · ${inc}`;
}

/**
 * Builds Suggested draft lines (empty amount, `isSuggested: true`) from MISSING checklist items.
 * Pass `selectedProviderId = null` to include all missing items regardless of default provider.
 */
export function buildSuggestedLinesFromChecklist(
  checklist: ShipmentExpenseChecklist | null | undefined,
  selectedProviderId: string | null,
  existingExpenseTypeIds: ReadonlySet<string>,
  types: ExpenseType[],
  provider?: Pick<ServiceProvider, 'gstin' | 'state' | 'gstTreatment'> | null,
  company?: { gstin?: string; state?: string } | null,
): DraftLine[] {
  if (!checklist || checklist.exemptReason || !Array.isArray(checklist.items)) {
    return [];
  }
  const typeById = new Map(types.map((t) => [t.id, t]));
  const result: DraftLine[] = [];

  for (const item of checklist.items) {
    if (item.status !== 'MISSING') continue;
    if (existingExpenseTypeIds.has(item.expenseTypeId)) continue;
    if (
      selectedProviderId !== null &&
      item.defaultServiceProviderId &&
      item.defaultServiceProviderId !== selectedProviderId
    ) {
      continue;
    }
    const et = typeById.get(item.expenseTypeId);
    const resolved = et ? resolveProviderTaxRates(et, provider, company) : null;
    result.push({
      key: makeLineKey(),
      expenseTypeId: item.expenseTypeId,
      amountInr: '',
      isManualGst: false,
      cgstPct: resolved ? (resolved.cgstBp / 100).toFixed(2) : '0.00',
      sgstPct: resolved ? (resolved.sgstBp / 100).toFixed(2) : '0.00',
      igstPct: resolved ? (resolved.igstBp / 100).toFixed(2) : '0.00',
      manualCgstInr: '0',
      manualSgstInr: '0',
      manualIgstInr: '0',
      tdsPct: resolved ? (resolved.tdsBp / 100).toFixed(2) : '0.00',
      remarks: '',
      isSuggested: true,
    });
  }

  return result;
}

/**
 * Drops unused Suggested lines left at empty/0 when at least one positive line remains.
 */
export function stripUnusedSuggestedLines(lines: DraftLine[]): {
  cleanedLines: DraftLine[];
  removedCount: number;
} {
  const isPositive = (l: DraftLine) => Math.round((Number.parseFloat(l.amountInr) || 0) * 100) > 0;
  const kept = lines.filter((l) => !(l.isSuggested && !isPositive(l)));
  const hasPositiveKept = kept.some(isPositive);
  if (!hasPositiveKept) {
    return { cleanedLines: lines, removedCount: 0 };
  }
  return {
    cleanedLines: kept,
    removedCount: lines.length - kept.length,
  };
}

/**
 * Groups missing checklist items by `defaultServiceProviderId` (empty string for unassigned).
 */
export function groupMissingItemsByProvider(
  checklist: ShipmentExpenseChecklist | null | undefined,
): ProviderMissingExpenseGroup[] {
  if (!checklist || checklist.exemptReason || !Array.isArray(checklist.items)) {
    return [];
  }
  const map = new Map<string, ShipmentExpenseChecklistItem[]>();
  for (const item of checklist.items) {
    if (item.status !== 'MISSING') continue;
    const key = item.defaultServiceProviderId || '';
    const existing = map.get(key);
    if (existing) {
      existing.push(item);
    } else {
      map.set(key, [item]);
    }
  }
  return Array.from(map.entries()).map(([providerId, items]) => ({
    providerId,
    items,
  }));
}

export interface ExpenseChecklistStatusStripProps {
  checklist: ShipmentExpenseChecklist | null;
  existingExpenseTypeIds: ReadonlySet<string>;
  onLoadMissingLines?: () => void;
}

export function ExpenseChecklistStatusStrip({
  checklist,
  existingExpenseTypeIds,
  onLoadMissingLines,
}: ExpenseChecklistStatusStripProps) {
  if (!checklist) {
    return null;
  }

  const remainingMissing = (checklist.items ?? []).filter(
    (item) => item.status === 'MISSING' && !existingExpenseTypeIds.has(item.expenseTypeId),
  ).length;

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium text-foreground">
          {formatChecklistProfile(checklist)} — Recorded: {checklist.recordedCount} · Missing:{' '}
          {checklist.missingCount} · Waived: {checklist.waivedCount}
        </span>
        {checklist.exemptReason ? (
          <Badge variant="success" className="text-[10px]">
            {checklist.exemptReason}
          </Badge>
        ) : (
          <>
            <Badge variant="success" className="text-[10px]">
              Recorded: {checklist.recordedCount}
            </Badge>
            <Badge
              variant={checklist.missingCount > 0 ? 'warning' : 'outline'}
              className="text-[10px]"
            >
              Missing: {checklist.missingCount}
            </Badge>
            {checklist.waivedCount > 0 && (
              <Badge variant="secondary" className="text-[10px]">
                Waived: {checklist.waivedCount}
              </Badge>
            )}
          </>
        )}
        {checklist.criteriaWarnings?.length > 0 && (
          <span className="text-amber-700 dark:text-amber-300">
            {checklist.criteriaWarnings[0]}
          </span>
        )}
      </div>

      {onLoadMissingLines && !checklist.exemptReason && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-7 gap-1.5 text-xs"
          disabled={remainingMissing === 0}
          onClick={onLoadMissingLines}
        >
          <ListPlus className="h-3.5 w-3.5" />
          <span>Load missing expected lines</span>
        </Button>
      )}
    </div>
  );
}

export interface ShipmentExpenseChecklistCardProps {
  shipmentId: string;
  checklist?: ShipmentExpenseChecklist | null;
  canWrite: boolean;
  isFrozen?: boolean;
  compact?: boolean;
  onChanged?: (next: ShipmentExpenseChecklist) => void;
  onRefresh?: () => Promise<void> | void;
}

export function ShipmentExpenseChecklistCard({
  shipmentId,
  checklist: externalChecklist,
  canWrite,
  isFrozen = false,
  compact = false,
  onChanged,
  onRefresh,
}: ShipmentExpenseChecklistCardProps) {
  const [fetchedChecklist, setFetchedChecklist] = React.useState<ShipmentExpenseChecklist | null>(
    null,
  );
  const [loading, setLoading] = React.useState(false);
  const [waiveTarget, setWaiveTarget] = React.useState<ShipmentExpenseChecklistItem | null>(null);
  const [waiveReason, setWaiveReason] = React.useState('');
  const [mutating, setMutating] = React.useState(false);

  const usesExternal = externalChecklist !== undefined;
  const checklist = usesExternal ? externalChecklist : fetchedChecklist;

  React.useEffect(() => {
    if (usesExternal) {
      return;
    }
    if (!shipmentId || typeof expenseService.getShipmentExpenseChecklist !== 'function') {
      setFetchedChecklist(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    void expenseService
      .getShipmentExpenseChecklist(shipmentId)
      .then((res) => {
        if (!cancelled) {
          setFetchedChecklist(res ?? null);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setFetchedChecklist(null);
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [shipmentId, usesExternal]);

  const handleConfirmWaive = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!waiveTarget) return;
    const reason = waiveReason.trim();
    if (!reason) {
      toast.error('Waive reason is required.');
      return;
    }
    setMutating(true);
    try {
      const updated = await expenseService.waiveShipmentExpense(
        shipmentId,
        waiveTarget.expenseTypeId,
        reason,
      );
      if (!usesExternal) {
        setFetchedChecklist(updated);
      }
      onChanged?.(updated);
      await onRefresh?.();
      toast.success(`Waived ${waiveTarget.expenseTypeName}`);
      setWaiveTarget(null);
      setWaiveReason('');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setMutating(false);
    }
  };

  const handleUndoWaive = async (item: ShipmentExpenseChecklistItem) => {
    setMutating(true);
    try {
      const updated = await expenseService.unwaiveShipmentExpense(shipmentId, item.expenseTypeId);
      if (!usesExternal) {
        setFetchedChecklist(updated);
      }
      onChanged?.(updated);
      await onRefresh?.();
      toast.success(`Removed waiver for ${item.expenseTypeName}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setMutating(false);
    }
  };

  if (loading && !checklist) {
    return null;
  }
  if (!checklist) {
    return null;
  }

  const items = checklist.items ?? [];
  const totalExpected = items.length;
  const profileLabel = formatChecklistProfile(checklist);

  return (
    <section aria-label="Expected Expense Checklist">
      <Card>
        <CardHeader className={compact ? 'py-2.5 px-3.5 border-b' : 'pb-3'}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-sm font-semibold">
                <ClipboardCheck className="h-4 w-4 text-primary" />
                <span>Expected Expense Checklist</span>
                <Badge variant="outline" className="font-mono text-[10px]">
                  {profileLabel}
                </Badge>
              </CardTitle>
              <CardDescription className="text-xs mt-0.5">
                {checklist.exemptReason
                  ? checklist.exemptReason
                  : `Expected: ${totalExpected} · Recorded: ${checklist.recordedCount} · Missing: ${checklist.missingCount} · Waived: ${checklist.waivedCount}`}
              </CardDescription>
            </div>
            {!checklist.exemptReason && (
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant="success" className="text-[10px]">
                  Recorded: {checklist.recordedCount}
                </Badge>
                <Badge
                  variant={checklist.missingCount > 0 ? 'warning' : 'outline'}
                  className="text-[10px]"
                >
                  Missing: {checklist.missingCount}
                </Badge>
                <Badge variant="secondary" className="text-[10px]">
                  Waived: {checklist.waivedCount}
                </Badge>
              </div>
            )}
          </div>
        </CardHeader>

        <CardContent className={compact ? 'p-3 space-y-2' : 'space-y-3 pt-3'}>
          {checklist.exemptReason ? (
            <div className="flex items-center gap-2 rounded-md border border-emerald-400/40 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-800 dark:text-emerald-300">
              <CheckCircle2 className="h-4 w-4 shrink-0" />
              <span>{checklist.exemptReason}</span>
            </div>
          ) : null}

          {checklist.criteriaWarnings?.length > 0 && (
            <div className="rounded-md border border-amber-400/50 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200 space-y-1">
              {checklist.criteriaWarnings.map((warning) => (
                <div key={warning} className="flex items-center gap-2">
                  <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-600" />
                  <span>{warning}</span>
                </div>
              ))}
            </div>
          )}

          {!checklist.exemptReason && items.length === 0 && !checklist.criteriaWarnings?.length && (
            <p className="text-xs text-muted-foreground">
              No expense condition rules match {profileLabel}.
            </p>
          )}

          {!checklist.exemptReason && items.length > 0 && (
            <div className="divide-y divide-border rounded-md border border-border">
              {items.map((item) => {
                const statusBadgeVariant =
                  item.status === 'RECORDED'
                    ? 'success'
                    : item.status === 'WAIVED'
                      ? 'secondary'
                      : item.isRequired
                        ? 'warning'
                        : 'outline';
                return (
                  <div
                    key={item.expenseTypeId}
                    className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium text-foreground">{item.expenseTypeName}</span>
                        <Badge variant="outline" className="text-[10px]">
                          {item.isRequired ? 'Required' : 'Optional'}
                        </Badge>
                        {item.defaultServiceProviderName && (
                          <span className="text-[11px] text-muted-foreground">
                            · {item.defaultServiceProviderName}
                          </span>
                        )}
                      </div>
                      {item.status === 'RECORDED' && (
                        <div className="text-[11px] text-emerald-700 dark:text-emerald-400">
                          {item.recordedInvoiceCount} invoice
                          {item.recordedInvoiceCount === 1 ? '' : 's'} · INR{' '}
                          {formatPaiseINR(item.recordedAmountPaise)}
                        </div>
                      )}
                      {item.status === 'WAIVED' && item.waiveReason && (
                        <div className="text-[11px] text-muted-foreground">
                          Waived reason: <span>{item.waiveReason}</span>
                        </div>
                      )}
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                      <Badge variant={statusBadgeVariant} className="text-[10px]">
                        {item.status === 'RECORDED'
                          ? 'Recorded'
                          : item.status === 'WAIVED'
                            ? 'Waived'
                            : 'Missing'}
                      </Badge>
                      {canWrite && !isFrozen && item.status === 'MISSING' && (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          className="h-7 gap-1 text-xs"
                          disabled={mutating}
                          aria-label={`Waive ${item.expenseTypeName}`}
                          onClick={() => {
                            setWaiveTarget(item);
                            setWaiveReason('');
                          }}
                        >
                          <Ban className="h-3 w-3" />
                          <span>Waive</span>
                        </Button>
                      )}
                      {canWrite && !isFrozen && item.status === 'WAIVED' && (
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          className="h-7 gap-1 text-xs"
                          disabled={mutating}
                          aria-label={`Undo waive ${item.expenseTypeName}`}
                          onClick={() => void handleUndoWaive(item)}
                        >
                          <Undo2 className="h-3 w-3" />
                          <span>Undo</span>
                        </Button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={Boolean(waiveTarget)} onOpenChange={(o) => !o && setWaiveTarget(null)}>
        <DialogContent className="max-w-md">
          <form onSubmit={(e) => void handleConfirmWaive(e)} className="space-y-4">
            <DialogHeader>
              <DialogTitle>Waive Expected Expense</DialogTitle>
              <DialogDescription>
                Mark <strong>{waiveTarget?.expenseTypeName}</strong> as not applicable for shipment{' '}
                <strong>{shipmentId}</strong>. A reason is required for the audit log.
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-1.5">
              <Label htmlFor="checklist-waive-reason">Waive Reason *</Label>
              <Textarea
                id="checklist-waive-reason"
                rows={3}
                value={waiveReason}
                onChange={(e) => setWaiveReason(e.target.value)}
                placeholder="e.g. Direct factory delivery — no warehouse storage incurred"
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setWaiveTarget(null)}>
                Cancel
              </Button>
              <Button type="submit" disabled={mutating || !waiveReason.trim()}>
                {mutating ? 'Saving...' : 'Confirm Waive'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </section>
  );
}
