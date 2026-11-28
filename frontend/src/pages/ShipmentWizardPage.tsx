import * as React from 'react';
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
import { WizardMilestoneStepper } from '@/components/shipment-wizard/WizardMilestoneStepper';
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
import { useDebounce } from '@/hooks/useDebounce';
import { cn } from '@/lib/utils';
import { formatPaiseINR } from '@/services/expense-service';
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
  { key: 'do_hold', label: 'DO Hold' },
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
  const cur = (currency || 'USD').trim();
  return `${cur} ${Number(value || 0).toLocaleString('en-IN', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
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

interface StepBodySlotProps {
  state: ShipmentWizardState;
  stepKey: WizardMilestoneKey;
}

/**
 * Summary slots for Milestones 1-7; Task 6 swaps these with interactive step panels.
 */
function StepBodySlot({ state, stepKey }: StepBodySlotProps) {
  switch (stepKey) {
    case 'received_invoice': {
      const finalizedCount = state.invoices.filter(
        (inv) => inv.status.toLowerCase() === 'finalized',
      ).length;
      return (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-3" data-step-slot="received_invoice">
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">Supplier Invoice Header</CardTitle>
              <CardDescription>Canonical shipment header fields</CardDescription>
            </CardHeader>
            <CardContent className="space-y-1.5 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Supplier</span>
                <span className="font-medium text-right">
                  {state.shipment.supplierName || state.shipment.supplierId}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Invoice No / Date</span>
                <span className="font-mono font-medium">
                  {state.shipment.invoiceNumber} ({state.shipment.invoiceDate || '—'})
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Value &amp; Incoterm</span>
                <span className="font-mono font-medium">
                  {formatCurrencyValue(state.shipment.invoiceCurrency, state.shipment.invoiceValue)} •{' '}
                  {state.shipment.incoterm || '—'}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Goods Category</span>
                <span>{state.shipment.goodsCategory || '—'}</span>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">Commercial Invoice Lines</CardTitle>
              <CardDescription>
                {state.invoices.length} linked ({finalizedCount} finalized)
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              {state.invoices.length === 0 ? (
                <p className="text-muted-foreground">No commercial invoice line sheets linked yet.</p>
              ) : (
                <ul className="space-y-1.5">
                  {state.invoices.map((inv) => (
                    <li
                      key={inv.id}
                      className="flex items-center justify-between rounded border border-border px-2.5 py-1.5"
                    >
                      <div>
                        <span className="font-mono font-semibold">{inv.id}</span>
                        <span className="ml-1.5 text-muted-foreground">({inv.lineCount} lines)</span>
                      </div>
                      <Badge variant={inv.status.toLowerCase() === 'finalized' ? 'success' : 'secondary'}>
                        {inv.status}
                      </Badge>
                    </li>
                  ))}
                </ul>
              )}
              <Button size="sm" variant="outline" asChild className="w-full">
                <Link to={`/invoice-wizard?shipmentId=${encodeURIComponent(state.shipment.id)}`}>
                  Open Commercial Invoice Wizard
                </Link>
              </Button>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <div className="flex items-center justify-between gap-2">
                <CardTitle className="text-sm">Supplier Payment (Info Only)</CardTitle>
                <Badge variant="outline" className="text-[10px]">
                  Not required for Freeze
                </Badge>
              </div>
              <CardDescription>Read-only allocation summary from Payments</CardDescription>
            </CardHeader>
            <CardContent className="space-y-1.5 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Paid</span>
                <span className="font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                  {formatCurrencyValue(state.shipment.invoiceCurrency, state.supplierPaymentPaid)}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Pending</span>
                <span className="font-mono font-medium">
                  {formatCurrencyValue(state.shipment.invoiceCurrency, state.supplierPaymentPending)}
                </span>
              </div>
              <div className="pt-1">
                <Button size="sm" variant="outline" asChild className="w-full">
                  <Link to="/payments">View Payments &amp; Annexures</Link>
                </Button>
              </div>
            </CardContent>
          </Card>
        </div>
      );
    }

    case 'bl_awb':
      return (
        <Card data-step-slot="bl_awb">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm">BL / AWB &amp; Transit Summary</CardTitle>
            <CardDescription>
              Synced with Transit Tracker and shipment containers ({state.containers.length} tracked)
            </CardDescription>
          </CardHeader>
          <CardContent className="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2 lg:grid-cols-4">
            <div>
              <span className="block text-muted-foreground">Mode / Type</span>
              <span className="font-medium">
                {state.shipment.shipmentMode || '—'} / {state.shipment.shipmentType || '—'}
              </span>
            </div>
            <div>
              <span className="block text-muted-foreground">BL / AWB Number &amp; Date</span>
              <span className="font-mono font-medium">
                {state.shipment.blAwbNumber || '—'}{' '}
                {state.shipment.blAwbDate ? `(${state.shipment.blAwbDate})` : ''}
              </span>
            </div>
            <div>
              <span className="block text-muted-foreground">Forwarder / Vessel</span>
              <span className="font-medium">
                {state.shipment.forwarderName || '—'} • {state.shipment.vesselName || '—'}
              </span>
            </div>
            <div>
              <span className="block text-muted-foreground">ETD / ETA</span>
              <span className="font-mono font-medium">
                {state.shipment.etd || state.shipment.plannedEtd || '—'} →{' '}
                {state.shipment.eta || state.shipment.plannedEta || '—'}
              </span>
            </div>
          </CardContent>
        </Card>
      );

    case 'boe_first_copy':
      return (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2" data-step-slot="boe_first_copy">
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">1:1 Bill of Entry — First Copy</CardTitle>
              <CardDescription>
                Requires only BE Number and BE Date (exchange rate &amp; item calculation occur at Final Copy).
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-1.5 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">BE Number / Date</span>
                <span className="font-mono font-medium">
                  {state.boe?.beNumber || 'Not filed yet'}{' '}
                  {state.boe?.beDate ? `(${state.boe.beDate})` : ''}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Port / CHA</span>
                <span>
                  {state.boe?.location || '—'} • {state.shipment.chaName || '—'}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Stage / Attachments</span>
                <span>
                  {state.boe?.boeStage || '—'} ({state.boeAttachments.length} files)
                </span>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">Customs Duty Payment &amp; Challan</CardTitle>
              <CardDescription>ICEGATE duty payment tracking on linked BOE</CardDescription>
            </CardHeader>
            <CardContent className="space-y-1.5 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Duty Paid</span>
                <span className="font-mono font-semibold">
                  INR{' '}
                  {(state.boe?.dutyPaid ?? 0).toLocaleString('en-IN', {
                    minimumFractionDigits: 2,
                    maximumFractionDigits: 2,
                  })}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Challan / Payment Date</span>
                <span className="font-mono">
                  {state.boe?.challanNumber || '—'} ({state.boe?.paymentDate || '—'})
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Ref / Transaction ID</span>
                <span className="font-mono">
                  {state.boe?.refId || '—'} / {state.boe?.transactionId || '—'}
                </span>
              </div>
            </CardContent>
          </Card>
        </div>
      );

    case 'boe_final_copy':
      return (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-3" data-step-slot="boe_final_copy">
          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">Final BOE &amp; Duty Calculation</CardTitle>
              <CardDescription>OOC date and item-wise BOE assessment</CardDescription>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Final Copy / OOC Date</span>
                <span className="font-mono">
                  {state.boe?.finalCopyDate || '—'} /{' '}
                  {state.boe?.oocDate || state.shipment.customsOocDate || '—'}
                </span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Calculation Status</span>
                <Badge variant={state.boe?.hasCalculation ? 'success' : 'outline'}>
                  {state.boe?.hasCalculation ? state.boe.calculationStatus || 'Saved' : 'Not Calculated'}
                </Badge>
              </div>
              <Button size="sm" variant="outline" asChild className="w-full">
                <Link to={`/boe-entry?shipmentId=${encodeURIComponent(state.shipment.id)}`}>
                  Open BOE Duty Calculation
                </Link>
              </Button>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">Freight &amp; Liner Charges</CardTitle>
              <CardDescription>Operational payment tracking</CardDescription>
            </CardHeader>
            <CardContent className="space-y-1.5 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Status</span>
                <Badge variant="outline">{state.shipment.freightLinerChargeStatus || 'PENDING'}</Badge>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">Paid Date</span>
                <span className="font-mono">{state.shipment.freightLinerPaidDate || '—'}</span>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <CardTitle className="text-sm">Delivery Order (DO)</CardTitle>
              <CardDescription>Shipping line release status</CardDescription>
            </CardHeader>
            <CardContent className="space-y-1.5 text-xs">
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">DO Status</span>
                <Badge variant={state.shipment.doStatus === 'HOLD_CHARGES' ? 'destructive' : 'outline'}>
                  {state.shipment.doStatus || 'PENDING'}
                </Badge>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-muted-foreground">DO No / Release Date</span>
                <span className="font-mono">
                  {state.shipment.doNumber || '—'} ({state.shipment.doReleaseDate || '—'})
                </span>
              </div>
            </CardContent>
          </Card>
        </div>
      );

    case 'delivery_warehouse':
      return (
        <Card data-step-slot="delivery_warehouse">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm">Cargo Routing, Warehouse Dwell &amp; Delivery</CardTitle>
            <CardDescription>
              Direct factory delivery or warehouse routing synced with Warehouse Dwell Monitor
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3 text-xs">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div>
                <span className="block text-muted-foreground">Shipment Status</span>
                <span className="font-semibold">{state.shipment.status}</span>
              </div>
              <div>
                <span className="block text-muted-foreground">Delivery / Factory Date</span>
                <span className="font-mono">
                  {state.shipment.dateOfDelivery || state.shipment.factoryDeliveryDate || 'Pending'}
                </span>
              </div>
              <div>
                <span className="block text-muted-foreground">Containers / Cargo Lots</span>
                <span className="font-mono">{state.containers.length} active record(s)</span>
              </div>
            </div>
            {state.containers.length > 0 && (
              <div className="rounded border border-border divide-y divide-border">
                {state.containers.map((c) => (
                  <div key={c.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <div className="flex items-center gap-2">
                      <span className="font-mono font-semibold">{c.containerNumber}</span>
                      <Badge variant="outline" className="text-[10px]">
                        {c.containerSizeType || 'LOT'}
                      </Badge>
                      {c.warehouseName && (
                        <span className="text-muted-foreground">Warehouse: {c.warehouseName}</span>
                      )}
                    </div>
                    <Badge variant={c.deliveryStatus === 'DELIVERED' ? 'success' : 'secondary'}>
                      {c.deliveryStatus}
                    </Badge>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      );

    case 'expenses':
      return (
        <Card data-step-slot="expenses">
          <CardHeader className="pb-2">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <CardTitle className="text-sm">Linked Expense Bills ({state.expenses.length})</CardTitle>
                <CardDescription>
                  Total linked gross expenses: INR {formatPaiseINR(state.totalExpensesPaise)}
                </CardDescription>
              </div>
              <Button size="sm" variant="outline" asChild>
                <Link to={`/expenses?shipmentId=${encodeURIComponent(state.shipment.id)}`}>
                  Manage in Expenses Module
                </Link>
              </Button>
            </div>
          </CardHeader>
          <CardContent className="text-xs">
            {state.expenses.length === 0 ? (
              <p className="text-muted-foreground">No expense invoices linked to this shipment yet.</p>
            ) : (
              <div className="rounded border border-border divide-y divide-border">
                {state.expenses.map((exp) => (
                  <div key={exp.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2">
                    <div>
                      <span className="font-medium">{exp.serviceProviderName}</span>
                      <span className="ml-2 font-mono text-muted-foreground">
                        #{exp.invoiceNo} ({exp.invoiceDate})
                      </span>
                    </div>
                    <span className="font-mono font-semibold">
                      INR {formatPaiseINR(exp.totalAmountPaise)}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>
      );

    case 'freeze':
      return (
        <Card data-step-slot="freeze">
          <CardHeader className="pb-2">
            <CardTitle className="text-sm">Freeze Readiness Summary</CardTitle>
            <CardDescription>
              Supplier payments ({state.freezeReadiness.supplierPaymentStatus}) are excluded from freeze checks.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3 text-xs">
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
              <div className="rounded border border-emerald-300/70 bg-emerald-50/60 p-2.5 dark:border-emerald-800/60 dark:bg-emerald-950/20">
                <div className="text-muted-foreground">Completed</div>
                <div className="text-lg font-bold tabular-nums text-emerald-700 dark:text-emerald-400">
                  {state.freezeReadiness.completedCount}
                </div>
              </div>
              <div className="rounded border border-border bg-secondary/40 p-2.5">
                <div className="text-muted-foreground">Optional</div>
                <div className="text-lg font-bold tabular-nums">
                  {state.freezeReadiness.optionalCount}
                </div>
              </div>
              <div className="rounded border border-amber-300/70 bg-amber-50/60 p-2.5 dark:border-amber-800/60 dark:bg-amber-950/20">
                <div className="text-muted-foreground">Pending</div>
                <div className="text-lg font-bold tabular-nums text-amber-700 dark:text-amber-300">
                  {state.freezeReadiness.pendingCount}
                </div>
              </div>
              <div className="rounded border border-destructive/40 bg-destructive/10 p-2.5">
                <div className="text-muted-foreground">Blocked</div>
                <div className="text-lg font-bold tabular-nums text-destructive">
                  {state.freezeReadiness.blockedCount}
                </div>
              </div>
            </div>
            {state.shipment.isFrozen ? (
              <div
                role="status"
                className="rounded-md border border-sky-300 bg-sky-50 px-3 py-2.5 text-sky-900 dark:border-sky-800 dark:bg-sky-950/40 dark:text-sky-200"
              >
                <div className="font-semibold">Shipment is Frozen</div>
                <p className="mt-0.5 text-xs">
                  {state.freezeOverrideConfirmed && state.freezeOverrideReason
                    ? `Override reason: ${state.freezeOverrideReason}`
                    : 'All shipment, BOE, container, and expense records are commercially locked.'}
                </p>
              </div>
            ) : (
              <p className="text-muted-foreground">
                {state.freezeReadiness.canFreezeWithoutWarning
                  ? 'All operational, customs, and expense items are resolved. Ready to freeze.'
                  : 'Pending or blocked clearance items remain; freezing will prompt for override confirmation.'}
              </p>
            )}
          </CardContent>
        </Card>
      );
  }
}

export function ShipmentWizardPage() {
  const { hasPermission } = useAuth();
  const canWrite = hasPermission('data.write');
  const canUnfreeze = hasPermission('role.write') || canWrite;
  const [searchParams, setSearchParams] = useSearchParams();
  const shipmentIdParam = (searchParams.get('shipmentId') || '').trim();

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
  const [blockDialogActivity, setBlockDialogActivity] = React.useState<WizardActivityState | null>(null);
  const [blockerReasonInput, setBlockerReasonInput] = React.useState('');

  const loadQueue = React.useCallback(async () => {
    setQueueLoading(true);
    setQueueError(null);
    try {
      const rows = await shipmentWizardService.listShipments({
        search: debouncedQueueSearch.trim(),
        status: queueFilter,
      });
      setQueueItems(rows);
    } catch (err) {
      setQueueError(err instanceof Error ? err.message : String(err));
    } finally {
      setQueueLoading(false);
    }
  }, [debouncedQueueSearch, queueFilter]);

  const loadWizardState = React.useCallback(async (shipmentId: string) => {
    const cleanId = shipmentId.trim();
    if (!cleanId) {
      setWizardState(null);
      setStateError(null);
      return;
    }
    setStateLoading(true);
    setStateError(null);
    try {
      const next = await shipmentWizardService.getWizardState(cleanId);
      setWizardState(next);
      setIsCreatingNew(false);
      setActiveStepKey(getWizardMilestoneMeta(next.currentStepKey).key);
    } catch (err) {
      setWizardState(null);
      setStateError(err instanceof Error ? err.message : String(err));
    } finally {
      setStateLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void loadQueue();
  }, [loadQueue]);

  React.useEffect(() => {
    if (shipmentIdParam) {
      void loadWizardState(shipmentIdParam);
    } else {
      setWizardState(null);
      setStateError(null);
    }
  }, [shipmentIdParam, loadWizardState]);

  const handleSelectShipment = (shipmentId: string) => {
    setIsCreatingNew(false);
    setSearchParams({ shipmentId });
  };

  const handleStartNewShipment = () => {
    setIsCreatingNew(true);
    setWizardState(null);
    setStateError(null);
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

    setActiveStepKey(stepKey);
    if (!canWrite) return;

    void shipmentWizardService
      .setActiveStep(wizardState.shipment.id, stepKey)
      .then(() => {
        setWizardState((prev) => (prev ? { ...prev, currentStepKey: stepKey } : prev));
        setQueueItems((prev) =>
          prev.map((item) =>
            item.shipmentId === wizardState.shipment.id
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
      setWizardState(updated);
      void loadQueue();
    },
    [loadQueue],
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
              7 Milestones
            </Badge>
          </div>
          <p className="text-sm text-muted-foreground">
            Central non-sequential lifecycle orchestrator across Received Invoice, BL/AWB, BOE First/Final Copy, Delivery/Warehouse, Expenses, and Freeze.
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
                    wizardState?.shipment.id === item.shipmentId || shipmentIdParam === item.shipmentId;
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
                        {item.doStatus === 'HOLD_CHARGES' && (
                          <Badge variant="destructive" className="text-[10px]">
                            DO Hold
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

        <div className="min-w-0 space-y-5">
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
              <Card>
                <CardHeader>
                  <CardTitle className="text-base">1. Received Invoice — New Shipment</CardTitle>
                  <CardDescription>
                    Start a new clearance workflow by registering the supplier invoice header.
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-3 text-sm text-muted-foreground">
                  <p>
                    Step 1 creation form mounts here via <code className="font-mono text-xs">StepInvoiceAndBlPanels</code>.
                    You can also select any existing shipment from the Resumable Queue on the left.
                  </p>
                </CardContent>
              </Card>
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
                      onClick={() => void loadWizardState(wizardState.shipment.id)}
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
                        onClick={() => void handleUnfreeze()}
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

                {/* Step Body Slot */}
                <div className="pt-1">
                  <StepBodySlot state={wizardState} stepKey={activeMilestoneMeta.key} />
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
    </div>
  );
}

export default ShipmentWizardPage;
