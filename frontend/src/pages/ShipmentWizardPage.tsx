import * as React from 'react';
import * as AlertDialogPrimitive from '@radix-ui/react-alert-dialog';
import { Link, useSearchParams } from 'react-router-dom';
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Ban,
  Building2,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  FileSpreadsheet,
  Info,
  ListChecks,
  Lock,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Ship,
  SkipForward,
  Unlock,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  StepBlAwbPanel,
  StepReceivedInvoicePanel,
} from '@/components/shipment-wizard/StepInvoiceAndBlPanels';
import {
  StepBoeFinalCopyPanel,
  StepBoeFirstCopyPanel,
} from '@/components/shipment-wizard/StepBoePanels';
import {
  StepDeliveryWarehousePanel,
  StepExpensesPanel,
  StepFreezePanel,
} from '@/components/shipment-wizard/StepDeliveryExpensesFreezePanels';
import { StepTallyPrimePanel } from '@/components/shipment-wizard/StepTallyPrimePanel';
import { WizardMilestoneStepper } from '@/components/shipment-wizard/WizardMilestoneStepper';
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
import { Textarea } from '@/components/ui/textarea';
import { useAuth } from '@/contexts/AuthContext';
import { useUnsavedChangesReporter } from '@/contexts/UnsavedChangesContext';
import { useDebounce } from '@/hooks/useDebounce';
import { formatCurrencyAmount } from '@/lib/format';
import { cn } from '@/lib/utils';
import {
  WIZARD_MILESTONES,
  getWizardMilestoneMeta,
  shipmentWizardService,
  type ShipmentWizardState,
  type ShipmentWizardSummary,
  type WizardActivityState,
  type WizardMilestoneKey,
  type WizardQueueStatusFilter,
} from '@/services/shipment-wizard-service';

const QUEUE_FILTERS: readonly { key: WizardQueueStatusFilter; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'in_progress', label: 'In Progress' },
  { key: 'in_warehouse', label: 'In Warehouse' },
  { key: 'ready_to_freeze', label: 'Ready to Freeze' },
  { key: 'frozen', label: 'Frozen' },
];

const ACTIVITY_BADGE: Record<
  string,
  { label: string; variant: BadgeProps['variant']; className?: string }
> = {
  COMPLETED: { label: 'Completed', variant: 'success' },
  IN_PROGRESS: {
    label: 'In Progress',
    variant: 'secondary',
    className:
      'border-sky-300 bg-sky-50 text-sky-800 dark:border-sky-800 dark:bg-sky-950/60 dark:text-sky-300',
  },
  BLOCKED: { label: 'Blocked', variant: 'destructive' },
  OPTIONAL: { label: 'Optional', variant: 'secondary' },
  PENDING: { label: 'Pending', variant: 'outline' },
};

function formatCurrencyValue(currency: string, value: number): string {
  return formatCurrencyAmount(value, currency || 'USD');
}

function InlineLoading({ label }: { label: string }) {
  return (
    <div
      role="status"
      aria-live="polite"
      className="flex min-h-[200px] w-full flex-col items-center justify-center gap-2.5 p-6"
    >
      <div className="h-6 w-6 animate-spin rounded-full border-2 border-primary border-t-transparent" />
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
    </div>
  );
}

export function ShipmentWizardPage() {
  const { hasPermission } = useAuth();
  const canWrite = hasPermission('data.write');
  const canUnfreeze = hasPermission('role.write') || canWrite;
  const [searchParams, setSearchParams] = useSearchParams();
  const shipmentIdParam = (searchParams.get('shipmentId') || '').trim();
  const [hasUnsavedInputs, setHasUnsavedInputs] = React.useState(false);

  const [queueOpen, setQueueOpen] = React.useState(true);
  const [queueSearch, setQueueSearch] = React.useState('');
  const debouncedQueueSearch = useDebounce(queueSearch, 200);
  const [queueFilter, setQueueFilter] = React.useState<WizardQueueStatusFilter>('all');
  const [queueItems, setQueueItems] = React.useState<ShipmentWizardSummary[]>([]);
  const [queueLoading, setQueueLoading] = React.useState(true);
  const [queueError, setQueueError] = React.useState<string | null>(null);

  const [wizardState, setWizardState] = React.useState<ShipmentWizardState | null>(null);
  const [stateLoading, setStateLoading] = React.useState(false);
  const [stateError, setStateError] = React.useState<string | null>(null);
  const [activeStepKey, setActiveStepKey] = React.useState<WizardMilestoneKey>('received_invoice');
  const [isCreatingNew, setIsCreatingNew] = React.useState(false);

  const [mutatingActivityCode, setMutatingActivityCode] = React.useState<string | null>(null);
  const [unfreezing, setUnfreezing] = React.useState(false);
  const [confirmUnfreezeOpen, setConfirmUnfreezeOpen] = React.useState(false);
  const [blockDialogActivity, setBlockDialogActivity] = React.useState<WizardActivityState | null>(null);
  const [blockerReasonInput, setBlockerReasonInput] = React.useState('');

  const queueReqIdRef = React.useRef(0);
  const stateReqIdRef = React.useRef(0);
  const activeShipmentIdRef = React.useRef('');
  const skipNextLoadIdRef = React.useRef<string | null>(null);

  const loadQueue = React.useCallback(async () => {
    const reqId = ++queueReqIdRef.current;
    setQueueLoading(true);
    setQueueError(null);
    try {
      const rows = await shipmentWizardService.listShipments({
        search: debouncedQueueSearch.trim(),
        status: queueFilter,
      });
      if (reqId !== queueReqIdRef.current) return;
      setQueueItems(rows);
    } catch (err) {
      if (reqId !== queueReqIdRef.current) return;
      setQueueError(err instanceof Error ? err.message : String(err));
    } finally {
      if (reqId === queueReqIdRef.current) {
        setQueueLoading(false);
      }
    }
  }, [debouncedQueueSearch, queueFilter]);

  const loadWizardState = React.useCallback(
    async (shipmentId: string, options: { silent?: boolean } = {}) => {
      const cleanId = shipmentId.trim();
      if (!cleanId) {
        stateReqIdRef.current += 1;
        activeShipmentIdRef.current = '';
        setWizardState(null);
        setStateError(null);
        setStateLoading(false);
        return;
      }
      const reqId = ++stateReqIdRef.current;
      if (!options.silent) {
        setStateLoading(true);
        setStateError(null);
      }
      try {
        const next = await shipmentWizardService.getWizardState(cleanId);
        if (reqId !== stateReqIdRef.current) return;
        const isSameShipment = activeShipmentIdRef.current === next.shipment.id;
        activeShipmentIdRef.current = next.shipment.id;
        setWizardState(next);
        setIsCreatingNew(false);
        setStateError(null);
        if (!options.silent && !isSameShipment) {
          setActiveStepKey(getWizardMilestoneMeta(next.currentStepKey).key);
        }
      } catch (err) {
        if (reqId !== stateReqIdRef.current) return;
        const msg = err instanceof Error ? err.message : String(err);
        if (options.silent) {
          toast.error(msg);
        } else {
          activeShipmentIdRef.current = '';
          setWizardState(null);
          setStateError(msg);
        }
      } finally {
        if (!options.silent && reqId === stateReqIdRef.current) {
          setStateLoading(false);
        }
      }
    },
    [],
  );

  React.useEffect(() => {
    void loadQueue();
  }, [loadQueue]);

  React.useEffect(() => {
    setHasUnsavedInputs(false);
    if (shipmentIdParam) {
      if (skipNextLoadIdRef.current === shipmentIdParam) {
        skipNextLoadIdRef.current = null;
        return;
      }
      void loadWizardState(shipmentIdParam);
    } else {
      stateReqIdRef.current += 1;
      activeShipmentIdRef.current = '';
      setWizardState(null);
      setStateError(null);
      setStateLoading(false);
    }
  }, [shipmentIdParam, loadWizardState]);

  const handleSelectShipment = (shipmentId: string) => {
    setIsCreatingNew(false);
    setSearchParams({ shipmentId });
  };

  const handleStartNewShipment = () => {
    stateReqIdRef.current += 1;
    activeShipmentIdRef.current = '';
    setIsCreatingNew(true);
    setWizardState(null);
    setStateError(null);
    setStateLoading(false);
    setActiveStepKey('received_invoice');
    setSearchParams({});
  };

  const handleSelectStep = (stepKey: WizardMilestoneKey) => {
    if (!wizardState) {
      if (stepKey !== 'received_invoice') {
        toast.info('Save or select a shipment in Step 1 before navigating to downstream milestones.');
        return;
      }
      setActiveStepKey('received_invoice');
      return;
    }

    const targetShipmentId = wizardState.shipment.id;
    setActiveStepKey(stepKey);
    if (!canWrite) return;

    void shipmentWizardService
      .setActiveStep(targetShipmentId, stepKey)
      .then(() => {
        setWizardState((prev) =>
          prev && prev.shipment.id === targetShipmentId
            ? { ...prev, currentStepKey: stepKey }
            : prev,
        );
        setQueueItems((prev) =>
          prev.map((item) =>
            item.shipmentId === targetShipmentId
              ? { ...item, currentStepKey: stepKey }
              : item,
          ),
        );
      })
      .catch((err) => {
        toast.error(err instanceof Error ? err.message : String(err));
      });
  };

  const applyUpdatedWizardState = React.useCallback(
    (updated: ShipmentWizardState) => {
      stateReqIdRef.current += 1;
      activeShipmentIdRef.current = updated.shipment.id;
      setHasUnsavedInputs(false);
      setWizardState(updated);
      void loadQueue();
    },
    [loadQueue],
  );

  const handleShipmentCreated = React.useCallback(
    (created: ShipmentWizardState) => {
      stateReqIdRef.current += 1;
      activeShipmentIdRef.current = created.shipment.id;
      skipNextLoadIdRef.current = created.shipment.id;
      setIsCreatingNew(false);
      setHasUnsavedInputs(false);
      setWizardState(created);
      setActiveStepKey(getWizardMilestoneMeta(created.currentStepKey).key);
      setSearchParams({ shipmentId: created.shipment.id });
      void loadQueue();
    },
    [loadQueue, setSearchParams],
  );

  const refreshActiveState = React.useCallback(async () => {
    if (!wizardState) return;
    setHasUnsavedInputs(false);
    await loadWizardState(wizardState.shipment.id, { silent: true });
    void loadQueue();
  }, [wizardState, loadWizardState, loadQueue]);

  useUnsavedChangesReporter(
    'shipment-wizard',
    'Shipment Wizard',
    isCreatingNew || hasUnsavedInputs,
  );

  const handleSetActivityStatus = async (
    activity: WizardActivityState,
    status: 'COMPLETED' | 'OPTIONAL' | 'BLOCKED' | 'PENDING',
    options: { blockerReason?: string; unpin?: boolean } = {},
  ) => {
    if (!wizardState) return;
    setMutatingActivityCode(activity.activityCode);
    try {
      const updated = await shipmentWizardService.setActivityStatus({
        shipmentId: wizardState.shipment.id,
        activityCode: activity.activityCode,
        status,
        ...(options.blockerReason ? { blockerReason: options.blockerReason } : {}),
        ...(options.unpin ? { unpin: true } : {}),
      });
      applyUpdatedWizardState(updated);
      toast.success(
        options.unpin
          ? `Reset pin on ${activity.label}`
          : `${activity.label} marked ${status.toLowerCase()}`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setMutatingActivityCode(null);
    }
  };

  const handleConfirmBlocked = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!blockDialogActivity) return;
    const reason = blockerReasonInput.trim();
    if (!reason) {
      toast.error('Please enter a blocker reason.');
      return;
    }
    const target = blockDialogActivity;
    setBlockDialogActivity(null);
    setBlockerReasonInput('');
    await handleSetActivityStatus(target, 'BLOCKED', { blockerReason: reason });
  };

  const handleUnfreeze = async () => {
    if (!wizardState) return;
    setUnfreezing(true);
    try {
      const updated = await shipmentWizardService.unfreezeShipment(wizardState.shipment.id);
      applyUpdatedWizardState(updated);
      toast.success(`Unfroze shipment ${wizardState.shipment.id}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUnfreezing(false);
    }
  };

  const activeMilestoneMeta = getWizardMilestoneMeta(activeStepKey);
  const activeMilestoneIdx = WIZARD_MILESTONES.findIndex((m) => m.key === activeMilestoneMeta.key);
  const prevMilestone = activeMilestoneIdx > 0 ? WIZARD_MILESTONES[activeMilestoneIdx - 1] : null;
  const nextMilestone =
    activeMilestoneIdx >= 0 && activeMilestoneIdx < WIZARD_MILESTONES.length - 1
      ? WIZARD_MILESTONES[activeMilestoneIdx + 1]
      : null;

  const activeMilestoneActivities = React.useMemo(() => {
    if (!wizardState) return [];
    return (wizardState.activities ?? []).filter(
      (a) => a.milestoneKey.toLowerCase() === activeMilestoneMeta.key,
    );
  }, [wizardState, activeMilestoneMeta.key]);

  const activeMilestoneSummary = React.useMemo(() => {
    if (!wizardState) return null;
    return (
      (wizardState.milestones ?? []).find(
        (m) => m.milestoneKey.toLowerCase() === activeMilestoneMeta.key,
      ) ?? null
    );
  }, [wizardState, activeMilestoneMeta.key]);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-2xl font-bold tracking-tight">
              Shipment Clearance &amp; Closure Wizard
            </h1>
            <Badge variant="outline" className="gap-1">
              <ListChecks className="h-3 w-3 text-primary" />
              8 Milestones
            </Badge>
          </div>
          <p className="text-sm text-muted-foreground">
            Central non-sequential lifecycle orchestrator across Received Invoice, BL/AWB, BOE First/Final Copy, Delivery/Warehouse, Expenses, Tally Prime Push, and Freeze.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setQueueOpen((prev) => !prev)}
          >
            {queueOpen ? (
              <PanelLeftClose className="h-4 w-4" />
            ) : (
              <PanelLeftOpen className="h-4 w-4" />
            )}
            <span>{queueOpen ? 'Hide Queue' : `Show Queue (${queueItems.length})`}</span>
          </Button>
          {canWrite && (
            <Button type="button" size="sm" onClick={handleStartNewShipment}>
              <Plus className="h-4 w-4" />
              <span>+ New Shipment</span>
            </Button>
          )}
          <Button type="button" variant="outline" size="sm" asChild>
            <Link to="/shipments">
              <Ship className="h-4 w-4" />
              <span>All Shipments</span>
            </Link>
          </Button>
        </div>
      </div>

      <div
        className={cn(
          'grid grid-cols-1 gap-5 items-start',
          queueOpen && 'lg:grid-cols-[340px_minmax(0,1fr)]',
        )}
      >
        {queueOpen && (
          <section
            aria-label="Resumable Shipment Queue"
            className="rounded-lg border border-border bg-card shadow-sm"
          >
            <div className="space-y-3 border-b border-border p-4">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <h2 className="text-sm font-semibold tracking-tight">Resumable Queue</h2>
                  <p className="text-xs text-muted-foreground">
                    Resume any active or frozen shipment at its saved step.
                  </p>
                </div>
                <Badge variant="secondary" className="tabular-nums">
                  {queueItems.length}
                </Badge>
              </div>

              <div className="relative">
                <Search className="pointer-events-none absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  value={queueSearch}
                  onChange={(e) => setQueueSearch(e.target.value)}
                  placeholder="Search shipment, supplier, invoice, BE..."
                  aria-label="Search shipments in queue"
                  className="pl-8 text-xs"
                />
              </div>

              <div className="flex flex-wrap gap-1.5" role="group" aria-label="Queue status filters">
                {QUEUE_FILTERS.map((flt) => {
                  const active = queueFilter === flt.key;
                  return (
                    <button
                      key={flt.key}
                      type="button"
                      aria-pressed={active}
                      onClick={() => setQueueFilter(flt.key)}
                      className={cn(
                        'rounded-full border px-2.5 py-1 text-[11px] font-medium transition-colors cursor-pointer',
                        active
                          ? 'border-primary bg-primary text-primary-foreground'
                          : 'border-border bg-background text-muted-foreground hover:bg-accent hover:text-foreground',
                      )}
                    >
                      {flt.label}
                    </button>
                  );
                })}
              </div>
            </div>

            <div className="max-h-[640px] divide-y divide-border overflow-y-auto">
              {queueLoading ? (
                <InlineLoading label="Loading shipment queue..." />
              ) : queueError ? (
                <div role="alert" className="m-3 space-y-2 rounded-md border border-destructive/40 bg-destructive/10 p-3 text-xs">
                  <div className="font-semibold text-destructive">Unable to load queue</div>
                  <p className="text-muted-foreground">{queueError}</p>
                  <Button type="button" size="sm" variant="outline" onClick={() => void loadQueue()}>
                    <RefreshCw className="h-3.5 w-3.5" />
                    <span>Try Again</span>
                  </Button>
                </div>
              ) : queueItems.length === 0 ? (
                <div className="p-6 text-center text-xs text-muted-foreground">
                  No shipments match this filter. Adjust search/filter or create a new shipment.
                </div>
              ) : (
                queueItems.map((item) => {
                  const isSelected =
                    !isCreatingNew &&
                    (shipmentIdParam || wizardState?.shipment.id) === item.shipmentId;
                  const stepMeta = getWizardMilestoneMeta(item.currentStepKey);
                  return (
                    <button
                      key={item.shipmentId}
                      type="button"
                      onClick={() => handleSelectShipment(item.shipmentId)}
                      aria-current={isSelected ? 'true' : undefined}
                      className={cn(
                        'w-full space-y-2 p-3.5 text-left transition-colors cursor-pointer hover:bg-accent/50',
                        isSelected && 'bg-primary/6 ring-1 ring-inset ring-primary/40',
                      )}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <span className="font-mono text-xs font-semibold text-foreground">
                              {item.shipmentId}
                            </span>
                            {item.isFrozen && <Lock className="h-3 w-3 text-amber-600" />}
                          </div>
                          <div className="truncate text-xs font-medium text-foreground">
                            {item.supplierName || item.supplierId}
                          </div>
                          <div className="truncate font-mono text-[11px] text-muted-foreground">
                            {item.invoiceNumber} • {formatCurrencyValue(item.invoiceCurrency, item.invoiceValue)}
                          </div>
                        </div>
                        <Badge
                          variant={item.completionPercent >= 100 ? 'success' : 'secondary'}
                          className="shrink-0 tabular-nums text-[11px]"
                        >
                          {item.completionPercent}%
                        </Badge>
                      </div>

                      <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                        <div
                          className={cn(
                            'h-full transition-all',
                            item.isFrozen ? 'bg-emerald-600' : 'bg-primary',
                          )}
                          style={{ width: `${Math.min(100, Math.max(0, item.completionPercent))}%` }}
                        />
                      </div>

                      <div className="flex flex-wrap items-center gap-1">
                        <Badge variant="outline" className="text-[10px]">
                          Step {stepMeta.stepNumber}: {stepMeta.title}
                        </Badge>
                        {item.inWarehouse && (
                          <Badge
                            variant="secondary"
                            className="gap-1 border-purple-300 bg-purple-100 text-[10px] text-purple-800 dark:border-purple-800 dark:bg-purple-950 dark:text-purple-300"
                          >
                            <Building2 className="h-2.5 w-2.5" />
                            In Warehouse
                          </Badge>
                        )}
                        {item.beNumber && (
                          <Badge variant="outline" className="gap-1 font-mono text-[10px]">
                            <FileSpreadsheet className="h-2.5 w-2.5" />
                            BE {item.beNumber}
                          </Badge>
                        )}
                        {item.isFrozen && (
                          <Badge variant="secondary" className="text-[10px]">
                            Frozen
                          </Badge>
                        )}
                        {!item.isFrozen && item.overallStatus === 'READY_TO_FREEZE' && (
                          <Badge variant="success" className="text-[10px]">
                            Ready to Freeze
                          </Badge>
                        )}
                      </div>
                    </button>
                  );
                })
              )}
            </div>
          </section>
        )}

        <div className="min-w-0 space-y-5" onChangeCapture={() => setHasUnsavedInputs(true)}>
          {stateLoading ? (
            <InlineLoading label="Loading shipment clearance state..." />
          ) : stateError ? (
            <div role="alert" className="space-y-3 rounded-lg border border-destructive/40 bg-destructive/10 p-4 text-sm">
              <div className="font-semibold text-destructive">Could not load shipment wizard state</div>
              <p className="text-xs text-muted-foreground">{stateError}</p>
              {shipmentIdParam && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => void loadWizardState(shipmentIdParam)}
                >
                  <RefreshCw className="h-3.5 w-3.5" />
                  <span>Try Again</span>
                </Button>
              )}
            </div>
          ) : isCreatingNew ? (
            <div className="space-y-4">
              <WizardMilestoneStepper
                activeStepKey="received_invoice"
                onSelectStep={handleSelectStep}
              />
              <StepReceivedInvoicePanel
                state={null}
                canWrite={canWrite}
                onStateUpdated={applyUpdatedWizardState}
                onShipmentCreated={handleShipmentCreated}
                onCancelNew={() => setIsCreatingNew(false)}
              />
            </div>
          ) : !wizardState ? (
            <div className="space-y-4">
              <WizardMilestoneStepper
                activeStepKey={activeStepKey}
                onSelectStep={handleSelectStep}
              />
              <div className="flex flex-col items-center justify-center rounded-lg border border-dashed border-border bg-card/50 px-6 py-10 text-center">
                <div className="mb-3 flex h-11 w-11 items-center justify-center rounded-full bg-muted text-muted-foreground">
                  <Ship className="h-5 w-5" />
                </div>
                <h3 className="text-sm font-semibold text-foreground">
                  Select a shipment to resume or start a new clearance
                </h3>
                <p className="mt-1 max-w-md text-xs text-muted-foreground leading-relaxed">
                  Choose any consignment from the Resumable Queue to jump straight to its saved milestone, or click + New Shipment to start Milestone 1.
                </p>
                {canWrite && (
                  <div className="mt-4">
                    <Button type="button" size="sm" onClick={handleStartNewShipment}>
                      <Plus className="h-4 w-4" />
                      <span>+ New Shipment</span>
                    </Button>
                  </div>
                )}
              </div>
            </div>
          ) : (
            <>
              <section
                aria-label="Active Shipment Header"
                className="rounded-lg border border-border bg-card p-4 shadow-sm"
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-sm font-bold text-primary">
                        {wizardState.shipment.id}
                      </span>
                      <span className="text-base font-semibold text-foreground">
                        {wizardState.shipment.supplierName || wizardState.shipment.supplierId}
                      </span>
                      <Badge variant="outline">{wizardState.shipment.status}</Badge>
                      {wizardState.shipment.isFrozen ? (
                        <Badge variant="secondary" className="gap-1">
                          <Lock className="h-3 w-3" />
                          Frozen
                        </Badge>
                      ) : wizardState.overallStatus === 'READY_TO_FREEZE' ? (
                        <Badge variant="success">Ready to Freeze</Badge>
                      ) : (
                        <Badge
                          variant="secondary"
                          className="border-sky-300 bg-sky-50 text-sky-800 dark:border-sky-800 dark:bg-sky-950/60 dark:text-sky-300"
                        >
                          In Progress
                        </Badge>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                      <span>
                        Invoice:{' '}
                        <strong className="font-mono text-foreground">
                          {wizardState.shipment.invoiceNumber}
                        </strong>
                        {wizardState.shipment.invoiceDate ? ` (${wizardState.shipment.invoiceDate})` : ''}
                      </span>
                      <span>
                        Value:{' '}
                        <strong className="font-mono text-foreground">
                          {formatCurrencyValue(
                            wizardState.shipment.invoiceCurrency,
                            wizardState.shipment.invoiceValue,
                          )}
                        </strong>
                      </span>
                      <span>
                        Incoterm: <strong className="text-foreground">{wizardState.shipment.incoterm || '—'}</strong>
                      </span>
                      <span>
                        Completion:{' '}
                        <strong className="tabular-nums text-foreground">
                          {wizardState.completionPercent}%
                        </strong>
                      </span>
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => void refreshActiveState()}
                    >
                      <RefreshCw className="h-3.5 w-3.5" />
                      <span>Refresh</span>
                    </Button>
                    {wizardState.shipment.isFrozen && canUnfreeze && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={unfreezing}
                        onClick={() => setConfirmUnfreezeOpen(true)}
                      >
                        <Unlock className="h-3.5 w-3.5" />
                        <span>{unfreezing ? 'Unfreezing...' : 'Unfreeze'}</span>
                      </Button>
                    )}
                  </div>
                </div>
              </section>

              {wizardState.shipment.isFrozen && (
                <div
                  role="alert"
                  className="flex items-start gap-3 rounded-lg border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-950 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
                >
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                  <div>
                    <div className="font-semibold">Ledger Frozen — Read-Only Mode</div>
                    <p className="text-xs opacity-90">
                      This shipment is frozen. Activity pinning and step mutations are locked until the shipment is unfrozen.
                    </p>
                  </div>
                </div>
              )}

              <WizardMilestoneStepper
                milestones={wizardState.milestones}
                activeStepKey={activeStepKey}
                onSelectStep={handleSelectStep}
              />

              <section
                aria-label="Active Milestone Workspace"
                className="space-y-4 rounded-lg border border-border bg-card p-4 sm:p-5 shadow-sm"
              >
                <div className="flex flex-wrap items-start justify-between gap-3 border-b border-border pb-3">
                  <div className="space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="text-lg font-semibold tracking-tight text-foreground">
                        {activeMilestoneMeta.stepNumber}. {activeMilestoneMeta.title}
                      </h2>
                      {activeMilestoneSummary && (
                        <Badge
                          variant={
                            ACTIVITY_BADGE[activeMilestoneSummary.status]?.variant ?? 'outline'
                          }
                          className={ACTIVITY_BADGE[activeMilestoneSummary.status]?.className}
                        >
                          {ACTIVITY_BADGE[activeMilestoneSummary.status]?.label ??
                            activeMilestoneSummary.status}
                        </Badge>
                      )}
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {activeMilestoneMeta.description}
                    </p>
                  </div>

                  <div className="flex items-center gap-2">
                    {prevMilestone && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => handleSelectStep(prevMilestone.key)}
                      >
                        <ChevronLeft className="h-3.5 w-3.5" />
                        <span className="hidden sm:inline">{prevMilestone.title}</span>
                        <span className="sm:hidden">Prev</span>
                      </Button>
                    )}
                    {nextMilestone && (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => handleSelectStep(nextMilestone.key)}
                      >
                        <span className="hidden sm:inline">{nextMilestone.title}</span>
                        <span className="sm:hidden">Next</span>
                        <ChevronRight className="h-3.5 w-3.5" />
                      </Button>
                    )}
                  </div>
                </div>

                {/* Activity Status Pinning Bar */}
                {activeMilestoneActivities.length > 0 && (
                  <div className="space-y-2.5" aria-label="Activity Status Pinning Bar">
                    <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                      Milestone Activities &amp; Status Controls
                    </div>
                    <div className="space-y-2">
                      {activeMilestoneActivities.map((act) => {
                        const badgeInfo = ACTIVITY_BADGE[act.status] ?? {
                          label: act.status,
                          variant: 'outline' as const,
                        };
                        const canPin =
                          canWrite &&
                          !wizardState.shipment.isFrozen &&
                          !act.isInformational &&
                          act.activityCode !== 'SHIPMENT_FREEZE';
                        const isBusy = mutatingActivityCode === act.activityCode;

                        return (
                          <div
                            key={act.activityCode}
                            className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted/25 px-3 py-2.5"
                          >
                            <div className="min-w-0 space-y-1">
                              <div className="flex flex-wrap items-center gap-2">
                                <span className="text-sm font-medium text-foreground">
                                  {act.label}
                                </span>
                                <Badge variant={badgeInfo.variant} className={badgeInfo.className}>
                                  {badgeInfo.label}
                                </Badge>
                                {act.isStatusPinned && (
                                  <Badge variant="outline" className="text-[10px]">
                                    Pinned
                                  </Badge>
                                )}
                                {act.isInformational && (
                                  <Badge variant="outline" className="gap-1 text-[10px]">
                                    <Info className="h-2.5 w-2.5" />
                                    Informational Only
                                  </Badge>
                                )}
                              </div>
                              {act.status === 'BLOCKED' && act.blockerReason && (
                                <p className="flex items-center gap-1.5 text-xs text-destructive">
                                  <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                                  <span>Blocker: {act.blockerReason}</span>
                                </p>
                              )}
                              {act.isStatusPinned && act.derivedStatus && act.derivedStatus !== act.status && (
                                <p className="text-[11px] text-muted-foreground">
                                  Live canonical status: {act.derivedStatus}
                                </p>
                              )}
                            </div>

                            {canPin && (
                              <div className="flex flex-wrap items-center gap-1.5">
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="outline"
                                  disabled={isBusy}
                                  onClick={() => void handleSetActivityStatus(act, 'COMPLETED')}
                                >
                                  <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" />
                                  <span>Mark Completed</span>
                                </Button>
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="outline"
                                  disabled={isBusy}
                                  onClick={() => void handleSetActivityStatus(act, 'OPTIONAL')}
                                >
                                  <SkipForward className="h-3.5 w-3.5" />
                                  <span>Mark Optional</span>
                                </Button>
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="outline"
                                  disabled={isBusy}
                                  onClick={() => {
                                    setBlockDialogActivity(act);
                                    setBlockerReasonInput(act.blockerReason || '');
                                  }}
                                >
                                  <Ban className="h-3.5 w-3.5 text-destructive" />
                                  <span>Mark Blocked</span>
                                </Button>
                                {act.isStatusPinned && (
                                  <Button
                                    type="button"
                                    size="sm"
                                    variant="ghost"
                                    disabled={isBusy}
                                    onClick={() =>
                                      void handleSetActivityStatus(act, 'PENDING', { unpin: true })
                                    }
                                  >
                                    <RotateCcw className="h-3.5 w-3.5" />
                                    <span>Reset Pin</span>
                                  </Button>
                                )}
                              </div>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}

                {/* Step Panel */}
                <div className="pt-1">
                  {activeMilestoneMeta.key === 'received_invoice' && (
                    <StepReceivedInvoicePanel
                      state={wizardState}
                      canWrite={canWrite}
                      onStateUpdated={applyUpdatedWizardState}
                      onShipmentCreated={handleShipmentCreated}
                    />
                  )}
                  {activeMilestoneMeta.key === 'bl_awb' && (
                    <StepBlAwbPanel
                      state={wizardState}
                      canWrite={canWrite}
                      onStateUpdated={applyUpdatedWizardState}
                    />
                  )}
                  {activeMilestoneMeta.key === 'boe_first_copy' && (
                    <StepBoeFirstCopyPanel
                      state={wizardState}
                      canWrite={canWrite}
                      onStateUpdated={applyUpdatedWizardState}
                      onRefreshState={refreshActiveState}
                    />
                  )}
                  {activeMilestoneMeta.key === 'boe_final_copy' && (
                    <StepBoeFinalCopyPanel
                      state={wizardState}
                      canWrite={canWrite}
                      onStateUpdated={applyUpdatedWizardState}
                      onRefreshState={refreshActiveState}
                    />
                  )}
                  {activeMilestoneMeta.key === 'delivery_warehouse' && (
                    <StepDeliveryWarehousePanel
                      state={wizardState}
                      canWrite={canWrite}
                      onStateUpdated={applyUpdatedWizardState}
                      onGoToBoeFinal={() => handleSelectStep('boe_final_copy')}
                    />
                  )}
                  {activeMilestoneMeta.key === 'expenses' && (
                    <StepExpensesPanel
                      state={wizardState}
                      canWrite={canWrite}
                      onRefreshState={refreshActiveState}
                    />
                  )}
                  {activeMilestoneMeta.key === 'tally_prime' && (
                    <StepTallyPrimePanel
                      state={wizardState}
                      onRefreshState={refreshActiveState}
                      onGoToBoeFinal={() => handleSelectStep('boe_final_copy')}
                      onGoToExpenses={() => handleSelectStep('expenses')}
                    />
                  )}
                  {activeMilestoneMeta.key === 'freeze' && (
                    <StepFreezePanel
                      state={wizardState}
                      canWrite={canWrite}
                      onStateUpdated={applyUpdatedWizardState}
                    />
                  )}
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3 text-xs text-muted-foreground">
                  <span>
                    Last synced: <span className="font-mono">{wizardState.lastSyncedAt || '—'}</span>
                  </span>
                  <div className="flex items-center gap-2">
                    {prevMilestone && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        onClick={() => handleSelectStep(prevMilestone.key)}
                      >
                        <ArrowLeft className="h-3.5 w-3.5" />
                        <span>Previous</span>
                      </Button>
                    )}
                    {nextMilestone && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        onClick={() => handleSelectStep(nextMilestone.key)}
                      >
                        <span>Next</span>
                        <ArrowRight className="h-3.5 w-3.5" />
                      </Button>
                    )}
                  </div>
                </div>
              </section>
            </>
          )}
        </div>
      </div>

      <Dialog
        open={Boolean(blockDialogActivity)}
        onOpenChange={(open) => {
          if (!open) {
            setBlockDialogActivity(null);
            setBlockerReasonInput('');
          }
        }}
      >
        <DialogContent className="max-w-md">
          <form onSubmit={(e) => void handleConfirmBlocked(e)} className="space-y-4">
            <DialogHeader>
              <DialogTitle>Mark Activity Blocked</DialogTitle>
              <DialogDescription>
                Specify why <strong>{blockDialogActivity?.label}</strong> is blocked. Blocked items
                trigger a readiness warning at Shipment Freeze.
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-1.5">
              <Label htmlFor="wizard-blocker-reason">Blocker Reason *</Label>
              <Textarea
                id="wizard-blocker-reason"
                value={blockerReasonInput}
                onChange={(e) => setBlockerReasonInput(e.target.value)}
                placeholder="e.g. Awaiting shipping line DO charges invoice"
                rows={3}
                required
              />
            </div>
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  setBlockDialogActivity(null);
                  setBlockerReasonInput('');
                }}
              >
                Cancel
              </Button>
              <Button
                type="submit"
                variant="destructive"
                disabled={!blockerReasonInput.trim()}
              >
                Confirm Blocked
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <AlertDialogPrimitive.Root open={confirmUnfreezeOpen} onOpenChange={setConfirmUnfreezeOpen}>
        <AlertDialogPrimitive.Portal>
          <AlertDialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs" />
          <AlertDialogPrimitive.Content
            className="fixed top-1/2 left-1/2 z-50 grid w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border border-border bg-card p-5 sm:p-6 shadow-lg"
          >
            <div className="space-y-1.5">
              <AlertDialogPrimitive.Title className="flex items-center gap-2 text-lg font-semibold tracking-tight">
                <Unlock className="h-5 w-5 text-amber-600" />
                Confirm Unfreeze Shipment
              </AlertDialogPrimitive.Title>
              <AlertDialogPrimitive.Description className="text-sm text-muted-foreground">
                Reopening shipment <strong className="font-mono">{wizardState?.shipment.id}</strong> unlocks invoice, BL/AWB, BOE, container, and expense edits. Proceed?
              </AlertDialogPrimitive.Description>
            </div>
            <div className="flex flex-wrap justify-end gap-2 pt-2">
              <AlertDialogPrimitive.Cancel asChild>
                <Button type="button" variant="outline" disabled={unfreezing}>
                  Cancel
                </Button>
              </AlertDialogPrimitive.Cancel>
              <Button
                type="button"
                disabled={unfreezing}
                onClick={() => {
                  setConfirmUnfreezeOpen(false);
                  void handleUnfreeze();
                }}
              >
                <Unlock className="h-3.5 w-3.5" />
                <span>{unfreezing ? 'Unfreezing...' : 'Confirm Unfreeze'}</span>
              </Button>
            </div>
          </AlertDialogPrimitive.Content>
        </AlertDialogPrimitive.Portal>
      </AlertDialogPrimitive.Root>
    </div>
  );
}

export default ShipmentWizardPage;
