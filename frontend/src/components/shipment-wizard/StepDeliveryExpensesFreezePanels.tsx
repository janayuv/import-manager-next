import * as React from 'react';
import * as AlertDialogPrimitive from '@radix-ui/react-alert-dialog';
import { Link } from 'react-router-dom';
import {
  AlertTriangle,
  Building2,
  Calendar,
  CheckCircle2,
  ExternalLink,
  Lock,
  Plus,
  Receipt,
  RotateCcw,
  Save,
  ShieldCheck,
  Truck,
  Warehouse,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  analyzeDraftLines,
  detectSupplyTypeTaxMismatches,
  draftLinesToInputs,
  ExpenseLinesGrid,
  makeEmptyDraftLine,
  makeLineKey,
  reResolveAutoLines,
  type DraftLine,
} from '@/components/expenses/ExpenseLinesGrid';
import {
  buildSuggestedLinesFromChecklist,
  ExpenseChecklistStatusStrip,
  ShipmentExpenseChecklistCard,
  stripUnusedSuggestedLines,
} from '@/components/expenses/ShipmentExpenseChecklistCard';
import { deriveCargoCategory, normalizeIncoterm } from '@/lib/expense-conditions';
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
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { WizardSelect as NativeSelect } from '@/components/shipment-wizard/WizardSelect';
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
import { useCompany } from '@/contexts/CompanyContext';
import {
  calculateInvoiceLocal,
  MAX_ROUND_OFF_PAISE,
  resolveSupplyType,
} from '@/lib/expense-calculator';
import { cn } from '@/lib/utils';
import {
  expenseService,
  formatPaiseINR,
  type ExpenseType,
  type ServiceProvider,
  type ShipmentExpenseChecklist,
} from '@/services/expense-service';
import {
  shipmentWizardService,
  type ShipmentWizardState,
} from '@/services/shipment-wizard-service';

type DeliveryActionMode =
  | 'DIRECT_DELIVER'
  | 'MOVE_TO_WAREHOUSE'
  | 'DISPATCH_FROM_WAREHOUSE'
  | 'UPDATE_DELIVERY_DATE';

export interface StepDeliveryWarehousePanelProps {
  state: ShipmentWizardState;
  canWrite: boolean;
  onStateUpdated: (next: ShipmentWizardState) => void;
  onGoToBoeFinal?: () => void;
}

/**
 * Milestone 5 panel: Direct Delivery vs Move to Warehouse (with auto-lot for LCL/Air),
 * Dispatch from Warehouse when containers are IN_WAREHOUSE, Update Delivery Date,
 * and Reset to In-Transit.
 */
export function StepDeliveryWarehousePanel({
  state,
  canWrite,
  onStateUpdated,
  onGoToBoeFinal,
}: StepDeliveryWarehousePanelProps) {
  const inWarehouseContainers = React.useMemo(
    () => state.containers.filter((c) => c.deliveryStatus.toUpperCase() === 'IN_WAREHOUSE'),
    [state.containers],
  );
  const hasInWarehouse = inWarehouseContainers.length > 0;
  const allContainersDelivered = React.useMemo(
    () =>
      state.containers.length > 0 &&
      state.containers.every((c) => c.deliveryStatus.toUpperCase() === 'DELIVERED'),
    [state.containers],
  );
  const isBoeFinalized = React.useMemo(
    () =>
      Boolean(
        state.shipment.isBoeFinalized ||
          state.shipment.customsOocDate?.trim() ||
          state.boe?.boeStage?.toUpperCase() === 'FINAL_COPY' ||
          state.boe?.finalCopyDate?.trim() ||
          state.boe?.oocDate?.trim() ||
          ['reconciled', 'closed', 'finalized'].includes(
            (state.boe?.calculationStatus ?? '').trim().toLowerCase(),
          ),
      ),
    [state.shipment.isBoeFinalized, state.shipment.customsOocDate, state.boe],
  );
  const hasRecordedDelivery = React.useMemo(
    () =>
      Boolean(
        state.shipment.dateOfDelivery?.trim() ||
          state.shipment.factoryDeliveryDate?.trim() ||
          ['delivered', 'partially-delivered'].includes(state.shipment.status.toLowerCase()) ||
          state.containers.some((c) => c.deliveryStatus.toUpperCase() === 'DELIVERED'),
      ),
    [state.shipment.dateOfDelivery, state.shipment.factoryDeliveryDate, state.shipment.status, state.containers],
  );
  const hasAnyDeliveryOrWarehouseState = React.useMemo(
    () =>
      Boolean(
        hasRecordedDelivery ||
          state.shipment.status.toLowerCase() === 'in-warehouse' ||
          state.containers.some((c) => c.deliveryStatus.toUpperCase() !== 'PENDING'),
      ),
    [hasRecordedDelivery, state.shipment.status, state.containers],
  );

  const initialMode: DeliveryActionMode =
    allContainersDelivered || (state.containers.length === 0 && state.shipment.status.toLowerCase() === 'delivered')
      ? 'UPDATE_DELIVERY_DATE'
      : hasInWarehouse
        ? 'DISPATCH_FROM_WAREHOUSE'
        : 'DIRECT_DELIVER';
  const [mode, setMode] = React.useState<DeliveryActionMode>(initialMode);
  const [selectedIds, setSelectedIds] = React.useState<string[]>(() =>
    initialMode === 'DISPATCH_FROM_WAREHOUSE'
      ? inWarehouseContainers.map((c) => c.id)
      : state.containers
          .filter((c) => c.deliveryStatus.toUpperCase() !== 'DELIVERED')
          .map((c) => c.id),
  );

  const todayIso = React.useMemo(() => new Date().toISOString().slice(0, 10), []);
  const firstWhInit = state.containers.find((c) => c.warehouseName);
  const serverDeliveryDate = state.shipment.dateOfDelivery || state.shipment.factoryDeliveryDate || '';
  const serverWarehouseName = firstWhInit?.warehouseName || '';
  const [dateOfDelivery, setDateOfDelivery] = React.useState(
    () => serverDeliveryDate || todayIso,
  );
  const [warehouseName, setWarehouseName] = React.useState(
    () => serverWarehouseName || 'Main CFS Warehouse',
  );
  const [gateInDate, setGateInDate] = React.useState(() => firstWhInit?.gateInDate || todayIso);
  const [gateOutDate, setGateOutDate] = React.useState(() => firstWhInit?.gateOutDate || todayIso);
  const [freeDaysAllowed, setFreeDaysAllowed] = React.useState(() =>
    firstWhInit ? String(firstWhInit.freeDaysAllowed ?? 7) : '7',
  );
  const [storageRatePerDay, setStorageRatePerDay] = React.useState(() =>
    firstWhInit ? String(firstWhInit.storageRatePerDay ?? 500) : '500',
  );
  const [transporterName, setTransporterName] = React.useState('');
  const [vehicleNumber, setVehicleNumber] = React.useState('');
  const [lrNumber, setLrNumber] = React.useState('');
  const [emptyReturnDate, setEmptyReturnDate] = React.useState(
    () => state.shipment.emptyReturnDate || '',
  );
  const [remarks, setRemarks] = React.useState('');
  const [saving, setSaving] = React.useState(false);
  const [confirmResetOpen, setConfirmResetOpen] = React.useState(false);
  const [resetting, setResetting] = React.useState(false);

  const prevShipmentIdRef = React.useRef<string>(state.shipment.id);
  const prevDeliveryDateRef = React.useRef<string>(serverDeliveryDate);
  const prevWarehouseNameRef = React.useRef<string>(serverWarehouseName);

  React.useEffect(() => {
    if (prevShipmentIdRef.current !== state.shipment.id) {
      prevShipmentIdRef.current = state.shipment.id;
      prevDeliveryDateRef.current = serverDeliveryDate;
      prevWarehouseNameRef.current = serverWarehouseName;
      setMode(
        allContainersDelivered || (state.containers.length === 0 && state.shipment.status.toLowerCase() === 'delivered')
          ? 'UPDATE_DELIVERY_DATE'
          : hasInWarehouse
            ? 'DISPATCH_FROM_WAREHOUSE'
            : 'DIRECT_DELIVER',
      );
      setDateOfDelivery(serverDeliveryDate || todayIso);
      setWarehouseName(serverWarehouseName || 'Main CFS Warehouse');
      setGateInDate(firstWhInit?.gateInDate || todayIso);
      setGateOutDate(firstWhInit?.gateOutDate || todayIso);
      setFreeDaysAllowed(firstWhInit ? String(firstWhInit.freeDaysAllowed ?? 7) : '7');
      setStorageRatePerDay(firstWhInit ? String(firstWhInit.storageRatePerDay ?? 500) : '500');
      setTransporterName('');
      setVehicleNumber('');
      setLrNumber('');
      setEmptyReturnDate(state.shipment.emptyReturnDate || '');
      setRemarks('');
      return;
    }

    if (prevDeliveryDateRef.current !== serverDeliveryDate) {
      prevDeliveryDateRef.current = serverDeliveryDate;
      setDateOfDelivery(serverDeliveryDate || todayIso);
    }
    if (prevWarehouseNameRef.current !== serverWarehouseName) {
      prevWarehouseNameRef.current = serverWarehouseName;
      if (serverWarehouseName) {
        setWarehouseName(serverWarehouseName);
      }
    }
  }, [
    state.shipment.id,
    state.shipment.status,
    state.shipment.emptyReturnDate,
    state.containers.length,
    allContainersDelivered,
    serverDeliveryDate,
    serverWarehouseName,
    firstWhInit,
    hasInWarehouse,
    todayIso,
  ]);

  React.useEffect(() => {
    if (!hasInWarehouse) {
      setMode((prev) => (prev === 'DISPATCH_FROM_WAREHOUSE' ? 'DIRECT_DELIVER' : prev));
    }
  }, [hasInWarehouse]);

  React.useEffect(() => {
    if (!hasRecordedDelivery) {
      setMode((prev) =>
        prev === 'UPDATE_DELIVERY_DATE'
          ? hasInWarehouse
            ? 'DISPATCH_FROM_WAREHOUSE'
            : 'DIRECT_DELIVER'
          : prev,
      );
    }
  }, [hasRecordedDelivery, hasInWarehouse]);

  React.useEffect(() => {
    if (mode === 'DISPATCH_FROM_WAREHOUSE') {
      setSelectedIds(inWarehouseContainers.map((c) => c.id));
    } else if (mode !== 'UPDATE_DELIVERY_DATE') {
      setSelectedIds(
        state.containers
          .filter((c) => c.deliveryStatus.toUpperCase() !== 'DELIVERED')
          .map((c) => c.id),
      );
    }
  }, [mode, state.containers, inWarehouseContainers]);

  const isReadOnly = !canWrite || state.shipment.isFrozen;
  const modeRequiresBoeFinal =
    mode === 'DIRECT_DELIVER' ||
    mode === 'DISPATCH_FROM_WAREHOUSE' ||
    mode === 'UPDATE_DELIVERY_DATE';
  const deliveryLockedByBoe = modeRequiresBoeFinal && !isBoeFinalized;

  const toggleContainer = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id],
    );
  };

  const handleConfirmReset = async () => {
    setResetting(true);
    try {
      const updated = await shipmentWizardService.saveStepDeliveryOrWarehouse({
        shipmentId: state.shipment.id,
        actionType: 'RESET_DELIVERY',
      });
      toast.success('Delivery reset to in-transit');
      setConfirmResetOpen(false);
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setResetting(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (deliveryLockedByBoe) {
      toast.error('Finalize BOE before recording or updating the delivery date.');
      return;
    }
    if (mode === 'UPDATE_DELIVERY_DATE') {
      if (!dateOfDelivery.trim()) {
        toast.error('Delivery date is required.');
        return;
      }
      setSaving(true);
      try {
        const updated = await shipmentWizardService.saveStepDeliveryOrWarehouse({
          shipmentId: state.shipment.id,
          actionType: 'UPDATE_DELIVERY_DATE',
          dateOfDelivery: dateOfDelivery.trim(),
          factoryDeliveryDate: dateOfDelivery.trim(),
          emptyReturnDate: emptyReturnDate.trim() || undefined,
          remarks: remarks.trim() || undefined,
        });
        toast.success('Updated delivery date');
        onStateUpdated(updated);
      } catch (err) {
        toast.error(err instanceof Error ? err.message : String(err));
      } finally {
        setSaving(false);
      }
      return;
    }
    if (state.containers.length > 0 && selectedIds.length === 0) {
      toast.error('Please select at least one container.');
      return;
    }
    if (mode === 'MOVE_TO_WAREHOUSE' && !warehouseName.trim()) {
      toast.error('Warehouse name is required.');
      return;
    }
    if (mode === 'DIRECT_DELIVER' && !dateOfDelivery.trim()) {
      toast.error('Delivery date is required.');
      return;
    }
    if (mode === 'DISPATCH_FROM_WAREHOUSE' && !gateOutDate.trim()) {
      toast.error('Gate-out date is required.');
      return;
    }

    setSaving(true);
    try {
      const updated = await shipmentWizardService.saveStepDeliveryOrWarehouse({
        shipmentId: state.shipment.id,
        actionType: mode,
        containerIds: state.containers.length > 0 ? selectedIds : undefined,
        warehouseName: mode === 'MOVE_TO_WAREHOUSE' ? warehouseName.trim() : undefined,
        gateInDate: mode === 'MOVE_TO_WAREHOUSE' ? gateInDate.trim() : undefined,
        gateOutDate: mode === 'DISPATCH_FROM_WAREHOUSE' ? gateOutDate.trim() : undefined,
        freeDaysAllowed:
          mode === 'MOVE_TO_WAREHOUSE' ? Number.parseInt(freeDaysAllowed, 10) || 0 : undefined,
        storageRatePerDay:
          mode === 'MOVE_TO_WAREHOUSE' ? Number.parseFloat(storageRatePerDay) || 0 : undefined,
        dateOfDelivery:
          mode === 'DIRECT_DELIVER' || mode === 'DISPATCH_FROM_WAREHOUSE'
            ? dateOfDelivery.trim()
            : undefined,
        factoryDeliveryDate:
          mode === 'DIRECT_DELIVER' || mode === 'DISPATCH_FROM_WAREHOUSE'
            ? dateOfDelivery.trim() || undefined
            : undefined,
        transporterName: transporterName.trim() || undefined,
        vehicleNumber: vehicleNumber.trim() || undefined,
        lrNumber: lrNumber.trim() || undefined,
        emptyReturnDate: emptyReturnDate.trim() || undefined,
        remarks: remarks.trim() || undefined,
      });
      toast.success('Updated cargo routing & delivery status');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-4" data-step-slot="delivery_warehouse">
      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <Truck className="h-4 w-4 text-primary" />
                Cargo Routing, Warehouse &amp; Delivery
              </CardTitle>
              <CardDescription>
                Route cargo directly to factory or via warehouse dwell monitoring. Syncs with Warehouse Dwell Monitor.
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {hasAnyDeliveryOrWarehouseState && !isReadOnly && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={saving || resetting}
                  onClick={() => setConfirmResetOpen(true)}
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  <span>Reset to In-Transit</span>
                </Button>
              )}
              <Badge variant="outline">{state.shipment.status}</Badge>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          {!isBoeFinalized && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
              <div className="flex items-center gap-2">
                <AlertTriangle className="h-4 w-4 shrink-0" />
                <span>
                  <strong>BOE Not Finalized:</strong> Complete Step 4 (BOE Final Copy / OOC) or reconcile BOE Entry before entering or updating a delivery date.
                </span>
              </div>
              {onGoToBoeFinal && (
                <Button type="button" size="sm" variant="outline" onClick={onGoToBoeFinal}>
                  Go to BOE Final Copy
                </Button>
              )}
            </div>
          )}

          <div className="flex flex-wrap gap-2" role="group" aria-label="Delivery routing mode">
            <Button
              type="button"
              size="sm"
              variant={mode === 'DIRECT_DELIVER' ? 'default' : 'outline'}
              onClick={() => setMode('DIRECT_DELIVER')}
            >
              <Truck className="h-3.5 w-3.5" />
              <span>Direct Delivery</span>
            </Button>
            <Button
              type="button"
              size="sm"
              variant={mode === 'MOVE_TO_WAREHOUSE' ? 'default' : 'outline'}
              onClick={() => setMode('MOVE_TO_WAREHOUSE')}
            >
              <Warehouse className="h-3.5 w-3.5" />
              <span>Move to Warehouse</span>
            </Button>
            {hasInWarehouse && (
              <Button
                type="button"
                size="sm"
                variant={mode === 'DISPATCH_FROM_WAREHOUSE' ? 'default' : 'outline'}
                onClick={() => setMode('DISPATCH_FROM_WAREHOUSE')}
              >
                <Building2 className="h-3.5 w-3.5" />
                <span>Dispatch from Warehouse</span>
              </Button>
            )}
            {hasRecordedDelivery && (
              <Button
                type="button"
                size="sm"
                variant={mode === 'UPDATE_DELIVERY_DATE' ? 'default' : 'outline'}
                onClick={() => setMode('UPDATE_DELIVERY_DATE')}
              >
                <Calendar className="h-3.5 w-3.5" />
                <span>Update Delivery Date</span>
              </Button>
            )}
          </div>

          {state.containers.length === 0 && mode === 'MOVE_TO_WAREHOUSE' && (
            <div className="rounded-md border border-border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
              No containers registered — saving Move to Warehouse automatically provisions a default cargo lot (LOT-...) for Warehouse Dwell tracking.
            </div>
          )}

          {mode === 'UPDATE_DELIVERY_DATE' && (
            <div className="rounded-md border border-border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
              Updates the recorded delivery date on the shipment and all delivered containers/lots.
            </div>
          )}

          {state.containers.length > 0 && mode !== 'UPDATE_DELIVERY_DATE' && (
            <div className="space-y-1.5">
              <div className="text-xs font-medium text-muted-foreground">
                Target Containers / Lots ({selectedIds.length} selected)
              </div>
              <div className="flex flex-wrap gap-2">
                {state.containers.map((c) => {
                  const checked = selectedIds.includes(c.id);
                  const eligible =
                    mode === 'DISPATCH_FROM_WAREHOUSE'
                      ? c.deliveryStatus.toUpperCase() === 'IN_WAREHOUSE'
                      : c.deliveryStatus.toUpperCase() !== 'DELIVERED';
                  return (
                    <label
                      key={c.id}
                      className={cn(
                        'inline-flex items-center gap-2 rounded border px-2.5 py-1.5 text-xs cursor-pointer',
                        checked ? 'border-primary bg-primary/8' : 'border-border bg-card',
                        (!eligible || deliveryLockedByBoe) && 'opacity-50',
                      )}
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        disabled={isReadOnly || saving || deliveryLockedByBoe || !eligible}
                        onChange={() => toggleContainer(c.id)}
                      />
                      <span className="font-mono font-medium">{c.containerNumber}</span>
                      <Badge variant="outline" className="text-[10px]">
                        {c.deliveryStatus}
                      </Badge>
                    </label>
                  );
                })}
              </div>
            </div>
          )}

          <form onSubmit={(e) => void handleSubmit(e)} className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {mode === 'DIRECT_DELIVER' && (
              <div className="space-y-1">
                <Label htmlFor="wiz-del-date">Delivery Date *</Label>
                <Input
                  id="wiz-del-date"
                  type="date"
                  value={dateOfDelivery}
                  disabled={isReadOnly || saving || deliveryLockedByBoe}
                  onChange={(e) => setDateOfDelivery(e.target.value)}
                />
              </div>
            )}

            {mode === 'UPDATE_DELIVERY_DATE' && (
              <>
                <div className="space-y-1">
                  <Label htmlFor="wiz-upd-del-date">Delivery Date *</Label>
                  <Input
                    id="wiz-upd-del-date"
                    type="date"
                    value={dateOfDelivery}
                    disabled={isReadOnly || saving || deliveryLockedByBoe}
                    onChange={(e) => setDateOfDelivery(e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="wiz-upd-emptyReturn">Empty Return Date</Label>
                  <Input
                    id="wiz-upd-emptyReturn"
                    type="date"
                    value={emptyReturnDate}
                    disabled={isReadOnly || saving || deliveryLockedByBoe}
                    onChange={(e) => setEmptyReturnDate(e.target.value)}
                  />
                </div>
              </>
            )}

            {mode === 'MOVE_TO_WAREHOUSE' && (
              <>
                <div className="space-y-1">
                  <Label htmlFor="wiz-wh-name">Warehouse Name *</Label>
                  <Input
                    id="wiz-wh-name"
                    value={warehouseName}
                    disabled={isReadOnly || saving}
                    onChange={(e) => setWarehouseName(e.target.value)}
                    placeholder="e.g. Main CFS Warehouse"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="wiz-wh-gateIn">Gate-In Date *</Label>
                  <Input
                    id="wiz-wh-gateIn"
                    type="date"
                    value={gateInDate}
                    disabled={isReadOnly || saving}
                    onChange={(e) => setGateInDate(e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="wiz-wh-freeDays">Free Days Allowed</Label>
                  <Input
                    id="wiz-wh-freeDays"
                    type="number"
                    min="0"
                    value={freeDaysAllowed}
                    disabled={isReadOnly || saving}
                    onChange={(e) => setFreeDaysAllowed(e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="wiz-wh-rate">Storage Rate / Day (INR)</Label>
                  <Input
                    id="wiz-wh-rate"
                    type="number"
                    min="0"
                    step="0.01"
                    value={storageRatePerDay}
                    disabled={isReadOnly || saving}
                    onChange={(e) => setStorageRatePerDay(e.target.value)}
                  />
                </div>
              </>
            )}

            {mode === 'DISPATCH_FROM_WAREHOUSE' && (
              <>
                <div className="space-y-1">
                  <Label htmlFor="wiz-wh-gateOut">Gate-Out Date *</Label>
                  <Input
                    id="wiz-wh-gateOut"
                    type="date"
                    value={gateOutDate}
                    disabled={isReadOnly || saving || deliveryLockedByBoe}
                    onChange={(e) => setGateOutDate(e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="wiz-wh-factoryDelivery">Delivery Date *</Label>
                  <Input
                    id="wiz-wh-factoryDelivery"
                    type="date"
                    value={dateOfDelivery}
                    disabled={isReadOnly || saving || deliveryLockedByBoe}
                    onChange={(e) => setDateOfDelivery(e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="wiz-wh-emptyReturn">Empty Return Date</Label>
                  <Input
                    id="wiz-wh-emptyReturn"
                    type="date"
                    value={emptyReturnDate}
                    disabled={isReadOnly || saving || deliveryLockedByBoe}
                    onChange={(e) => setEmptyReturnDate(e.target.value)}
                  />
                </div>
              </>
            )}

            {mode !== 'UPDATE_DELIVERY_DATE' && (
              <div className="space-y-1">
                <Label htmlFor="wiz-del-transporter">Transporter Name</Label>
                <Input
                  id="wiz-del-transporter"
                  value={transporterName}
                  disabled={isReadOnly || saving || deliveryLockedByBoe}
                  onChange={(e) => setTransporterName(e.target.value)}
                />
              </div>
            )}

            {mode !== 'UPDATE_DELIVERY_DATE' && (
              <div className="space-y-1">
                <Label htmlFor="wiz-del-vehicle">Vehicle Number</Label>
                <Input
                  id="wiz-del-vehicle"
                  value={vehicleNumber}
                  disabled={isReadOnly || saving || deliveryLockedByBoe}
                  onChange={(e) => setVehicleNumber(e.target.value)}
                />
              </div>
            )}

            {mode !== 'MOVE_TO_WAREHOUSE' && mode !== 'UPDATE_DELIVERY_DATE' && (
              <div className="space-y-1">
                <Label htmlFor="wiz-del-lr">LR Number</Label>
                <Input
                  id="wiz-del-lr"
                  value={lrNumber}
                  disabled={isReadOnly || saving || deliveryLockedByBoe}
                  onChange={(e) => setLrNumber(e.target.value)}
                />
              </div>
            )}

            <div className="space-y-1 sm:col-span-2 lg:col-span-3">
              <Label htmlFor="wiz-del-remarks">Movement Remarks</Label>
              <Input
                id="wiz-del-remarks"
                value={remarks}
                disabled={isReadOnly || saving || deliveryLockedByBoe}
                onChange={(e) => setRemarks(e.target.value)}
              />
            </div>

            <div className="flex justify-end sm:col-span-2 lg:col-span-3 pt-1">
              <Button type="submit" size="sm" disabled={isReadOnly || saving || deliveryLockedByBoe}>
                <CheckCircle2 className="h-3.5 w-3.5" />
                <span>
                  {saving
                    ? 'Processing...'
                    : mode === 'MOVE_TO_WAREHOUSE'
                      ? 'Confirm Move to Warehouse'
                      : mode === 'DISPATCH_FROM_WAREHOUSE'
                        ? 'Confirm Dispatch from Warehouse'
                        : mode === 'UPDATE_DELIVERY_DATE'
                          ? 'Save Delivery Date'
                          : 'Confirm Direct Delivery'}
                </span>
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      <AlertDialogPrimitive.Root open={confirmResetOpen} onOpenChange={setConfirmResetOpen}>
        <AlertDialogPrimitive.Portal>
          <AlertDialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs" />
          <AlertDialogPrimitive.Content
            className="fixed top-1/2 left-1/2 z-50 grid w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border border-border bg-card p-5 sm:p-6 shadow-lg"
          >
            <div className="space-y-1.5">
              <AlertDialogPrimitive.Title className="flex items-center gap-2 text-lg font-semibold tracking-tight">
                <RotateCcw className="h-5 w-5 text-amber-600" />
                Reset Delivery to In-Transit?
              </AlertDialogPrimitive.Title>
              <AlertDialogPrimitive.Description className="text-sm text-muted-foreground">
                This will revert shipment <strong className="font-mono">{state.shipment.id}</strong> back to <strong>in-transit</strong>, clear recorded delivery/factory delivery dates, reset container statuses to <strong>PENDING</strong>, and reset Step 5 back to Pending.
              </AlertDialogPrimitive.Description>
            </div>
            <div className="flex flex-wrap justify-end gap-2 pt-2">
              <AlertDialogPrimitive.Cancel asChild>
                <Button type="button" variant="outline" disabled={resetting}>
                  Cancel
                </Button>
              </AlertDialogPrimitive.Cancel>
              <Button
                type="button"
                variant="destructive"
                disabled={resetting}
                onClick={() => void handleConfirmReset()}
              >
                <RotateCcw className="h-3.5 w-3.5" />
                <span>{resetting ? 'Resetting...' : 'Confirm Reset'}</span>
              </Button>
            </div>
          </AlertDialogPrimitive.Content>
        </AlertDialogPrimitive.Portal>
      </AlertDialogPrimitive.Root>

      {state.containers.length > 0 && (
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm">Container &amp; Warehouse Status</CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            <Table>
              <TableHeader>
                <TableRow className="text-xs">
                  <TableHead>Container / Lot</TableHead>
                  <TableHead>Route</TableHead>
                  <TableHead>Warehouse</TableHead>
                  <TableHead>Gate In / Out</TableHead>
                  <TableHead>Free Days / Rate</TableHead>
                  <TableHead>Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {state.containers.map((c) => (
                  <TableRow key={c.id} className="text-xs">
                    <TableCell className="font-mono font-medium">
                      {c.containerNumber}{' '}
                      <span className="text-muted-foreground">({c.containerSizeType || 'LOT'})</span>
                    </TableCell>
                    <TableCell>{c.routeType}</TableCell>
                    <TableCell>{c.warehouseName || '—'}</TableCell>
                    <TableCell className="font-mono">
                      {c.gateInDate || '—'} → {c.gateOutDate || c.dateOfDelivery || '—'}
                    </TableCell>
                    <TableCell className="font-mono">
                      {c.freeDaysAllowed}d @ INR {c.storageRatePerDay}
                    </TableCell>
                    <TableCell>
                      <Badge variant={c.deliveryStatus === 'DELIVERED' ? 'success' : 'secondary'}>
                        {c.deliveryStatus}
                      </Badge>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      )}
    </div>
  );
}

export interface StepExpensesPanelProps {
  state: ShipmentWizardState;
  canWrite: boolean;
  onRefreshState: () => Promise<void>;
}

/**
 * Milestone 6 panel: Linked expense_invoices summary table + embedded Add Expense Bill modal
 * reusing ExpenseLinesGrid, calculateInvoiceLocal, and expenseService.createExpenseInvoice.
 */
export function StepExpensesPanel({
  state,
  canWrite,
  onRefreshState,
}: StepExpensesPanelProps) {
  const { currentCompany } = useCompany();
  const [dialogOpen, setDialogOpen] = React.useState(false);
  const [providers, setProviders] = React.useState<ServiceProvider[]>([]);
  const [types, setTypes] = React.useState<ExpenseType[]>([]);
  const [loadingMaster, setLoadingMaster] = React.useState(false);
  const [companyGstinBannerDismissed, setCompanyGstinBannerDismissed] = React.useState(false);

  const [serviceProviderId, setServiceProviderId] = React.useState('');
  const [invoiceNo, setInvoiceNo] = React.useState('');
  const [invoiceDate, setInvoiceDate] = React.useState(new Date().toISOString().slice(0, 10));
  const [isPaidByClearingAgent, setIsPaidByClearingAgent] = React.useState(false);
  const [clearingAgentId, setClearingAgentId] = React.useState('');
  const [chaReimburseInvoiceNo, setChaReimburseInvoiceNo] = React.useState('');
  const [chaReimburseInvoiceDate, setChaReimburseInvoiceDate] = React.useState('');
  const [roundOffInr, setRoundOffInr] = React.useState('0');
  const [remarks, setRemarks] = React.useState('');
  const [lines, setLines] = React.useState<DraftLine[]>([]);
  const [saving, setSaving] = React.useState(false);
  const [checklist, setChecklist] = React.useState<ShipmentExpenseChecklist | null>(
    state.expenseChecklist ?? null,
  );
  const draftTouchedRef = React.useRef(false);
  const autoPopulatedKeyRef = React.useRef('');

  React.useEffect(() => {
    setChecklist(state.expenseChecklist ?? null);
  }, [state.expenseChecklist, state.shipment.id]);

  React.useEffect(() => {
    if (state.expenseChecklist) {
      return;
    }
    if (typeof expenseService.getShipmentExpenseChecklist !== 'function') {
      return;
    }
    let cancelled = false;
    void expenseService
      .getShipmentExpenseChecklist(state.shipment.id)
      .then((res) => {
        if (!cancelled) {
          setChecklist(res ?? null);
        }
      })
      .catch(() => {
        // leave null on error
      });
    return () => {
      cancelled = true;
    };
  }, [state.shipment.id, state.expenseChecklist]);

  const isReadOnly = !canWrite || state.shipment.isFrozen;
  const hasCompanyTaxIdentity = Boolean(
    currentCompany?.gstin?.trim() || currentCompany?.state?.trim(),
  );
  const selectedProvider = React.useMemo(
    () => providers.find((p) => p.id === serviceProviderId) ?? null,
    [providers, serviceProviderId],
  );
  const supplyType = React.useMemo(
    () =>
      resolveSupplyType(
        currentCompany?.gstin,
        currentCompany?.state,
        selectedProvider?.gstin,
        selectedProvider?.state,
        selectedProvider?.gstTreatment,
      ),
    [currentCompany?.gstin, currentCompany?.state, selectedProvider],
  );

  React.useEffect(() => {
    setCompanyGstinBannerDismissed(false);
  }, [currentCompany?.id]);

  const openAddDialog = async () => {
    setDialogOpen(true);
    setLoadingMaster(true);
    draftTouchedRef.current = false;
    autoPopulatedKeyRef.current = '';
    setInvoiceNo('');
    setInvoiceDate(new Date().toISOString().slice(0, 10));
    setIsPaidByClearingAgent(false);
    setClearingAgentId('');
    setChaReimburseInvoiceNo('');
    setChaReimburseInvoiceDate('');
    setRoundOffInr('0');
    setRemarks('');
    try {
      const [sps, ets] = await Promise.all([
        expenseService.listServiceProviders(''),
        expenseService.listExpenseTypes(true),
      ]);
      const provList = sps ?? [];
      const typeList = ets ?? [];
      setProviders(provList);
      setTypes(typeList);
      const defaultProv = provList[0] ?? null;
      const initialSupply = resolveSupplyType(
        currentCompany?.gstin,
        currentCompany?.state,
        defaultProv?.gstin,
        defaultProv?.state,
        defaultProv?.gstTreatment,
      );
      setServiceProviderId(defaultProv?.id ?? '');
      const suggested = defaultProv
        ? buildSuggestedLinesFromChecklist(
            checklist,
            defaultProv.id,
            new Set(),
            typeList,
            defaultProv,
            currentCompany,
          )
        : [];
      if (suggested.length > 0 && defaultProv) {
        autoPopulatedKeyRef.current = `${state.shipment.id}|${defaultProv.id}`;
        setLines(suggested);
      } else {
        setLines([
          makeEmptyDraftLine(typeList[0], false, initialSupply, defaultProv, currentCompany),
        ]);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoadingMaster(false);
    }
  };

  const handleProviderChange = (nextProvId: string) => {
    setServiceProviderId(nextProvId);
    if (isPaidByClearingAgent && clearingAgentId === nextProvId) {
      setClearingAgentId('');
    }
    const nextProv = providers.find((p) => p.id === nextProvId) ?? null;
    const untouched =
      !draftTouchedRef.current &&
      invoiceNo.trim() === '' &&
      remarks.trim() === '' &&
      lines.every((l) => (Number.parseFloat(l.amountInr) || 0) <= 0 && !l.remarks.trim());
    if (untouched && checklist && nextProvId) {
      const suggested = buildSuggestedLinesFromChecklist(
        checklist,
        nextProvId,
        new Set(),
        types,
        nextProv,
        currentCompany,
      );
      autoPopulatedKeyRef.current = `${state.shipment.id}|${nextProvId}`;
      if (suggested.length > 0) {
        setLines(suggested);
        return;
      }
      if (lines.some((l) => l.isSuggested)) {
        const nextSupply = resolveSupplyType(
          currentCompany?.gstin,
          currentCompany?.state,
          nextProv?.gstin,
          nextProv?.state,
          nextProv?.gstTreatment,
        );
        setLines([makeEmptyDraftLine(types[0], false, nextSupply, nextProv, currentCompany)]);
        return;
      }
    }
    setLines((prev) => reResolveAutoLines(prev, types, nextProv, currentCompany));
  };

  const handleLoadMissingLines = () => {
    const existingIds = new Set(lines.map((l) => l.expenseTypeId).filter(Boolean));
    const appended = buildSuggestedLinesFromChecklist(
      checklist,
      null,
      existingIds,
      types,
      selectedProvider,
      currentCompany,
    );
    if (appended.length === 0) {
      toast.info('All missing expected lines are already in this draft.');
      return;
    }
    draftTouchedRef.current = true;
    setLines((prev) => [...prev, ...appended]);
  };

  const roundOffPaise = Math.round((Number.parseFloat(roundOffInr) || 0) * 100);
  const calc = React.useMemo(
    () => calculateInvoiceLocal(draftLinesToInputs(lines), roundOffPaise),
    [lines, roundOffPaise],
  );

  const handleAddLine = () => {
    draftTouchedRef.current = true;
    const usedIds = new Set(lines.map((l) => l.expenseTypeId).filter(Boolean));
    const nextType = types.find((t) => !usedIds.has(t.id)) ?? types[0];
    setLines((prev) => [
      ...prev,
      makeEmptyDraftLine(
        nextType,
        prev.some((l) => l.isManualGst),
        supplyType,
        selectedProvider,
        currentCompany,
      ),
    ]);
  };

  const handleDuplicateLine = (idx: number) => {
    const src = lines[idx];
    if (!src) return;
    setLines((prev) => [
      ...prev.slice(0, idx + 1),
      { ...src, key: makeLineKey() },
      ...prev.slice(idx + 1),
    ]);
  };

  const handleSaveExpense = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!serviceProviderId) {
      toast.error('Please select a service provider.');
      return;
    }
    if (!invoiceNo.trim()) {
      toast.error('Expense invoice number is required.');
      return;
    }
    if (isPaidByClearingAgent && (!clearingAgentId || clearingAgentId === serviceProviderId)) {
      toast.error('Select a distinct Clearing Agent.');
      return;
    }
    const { cleanedLines, removedCount } = stripUnusedSuggestedLines(lines);
    const cleanedAnalysis = analyzeDraftLines(cleanedLines);
    if (cleanedAnalysis.hasDuplicateType) {
      toast.error('Duplicate expense type detected across lines.');
      return;
    }
    if (cleanedAnalysis.hasLineErrors) {
      toast.error(Object.values(cleanedAnalysis.lineErrors)[0] || 'Fix line validation errors.');
      return;
    }
    if (cleanedAnalysis.hasZeroOrEmptyLine) {
      toast.error('Each expense line needs an expense type and positive basic amount.');
      return;
    }
    if (Math.abs(roundOffPaise) > MAX_ROUND_OFF_PAISE) {
      toast.error(`Round-off must be within ±₹${MAX_ROUND_OFF_PAISE / 100}.`);
      return;
    }

    const lineInputs = draftLinesToInputs(cleanedLines);
    const mismatches = detectSupplyTypeTaxMismatches(lineInputs, supplyType);
    if (mismatches.length > 0) {
      toast.warning(
        `Tax head mismatch: ${mismatches[0]} (saving anyway — verify SEZ / place of supply)`,
      );
    }

    setSaving(true);
    try {
      const idemKey =
        typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
          ? `wiz-exp-${crypto.randomUUID()}`
          : `wiz-exp-${Date.now()}`;
      await expenseService.createExpenseInvoice({
        id: '',
        shipmentId: state.shipment.id,
        serviceProviderId,
        invoiceNo: invoiceNo.trim(),
        invoiceDate: invoiceDate.trim(),
        currency: 'INR',
        isPaidByClearingAgent,
        clearingAgentId: isPaidByClearingAgent ? clearingAgentId : '',
        chaReimburseInvoiceNo: isPaidByClearingAgent ? chaReimburseInvoiceNo.trim() : '',
        chaReimburseInvoiceDate: isPaidByClearingAgent ? chaReimburseInvoiceDate : '',
        remarks: remarks.trim(),
        idempotencyKey: idemKey,
        version: 1,
        mergeDuplicates: false,
        roundOffPaise,
        lines: lineInputs,
      });
      if (removedCount > 0) {
        toast.info(`${removedCount} unused suggested line(s) removed`);
      }
      toast.success(`Added expense bill ${invoiceNo.trim()}`);
      setDialogOpen(false);
      await onRefreshState();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-4" data-step-slot="expenses">
      <ShipmentExpenseChecklistCard
        shipmentId={state.shipment.id}
        checklist={checklist}
        canWrite={canWrite}
        isFrozen={state.shipment.isFrozen}
        onChanged={setChecklist}
        onRefresh={onRefreshState}
      />

      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <Receipt className="h-4 w-4 text-primary" />
                Linked Expense Bills ({state.expenses.length})
              </CardTitle>
              <CardDescription>
                CHA, freight, liner, CFS, and warehouse bills synced to Landed Cost. Total Gross: INR{' '}
                <strong className="font-mono text-foreground">
                  {formatPaiseINR(state.totalExpensesPaise)}
                </strong>
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {!isReadOnly && (
                <Button type="button" size="sm" onClick={() => void openAddDialog()}>
                  <Plus className="h-3.5 w-3.5" />
                  <span>+ Add Expense Bill</span>
                </Button>
              )}
              <Button size="sm" variant="outline" asChild>
                <Link to={`/expenses?shipmentId=${encodeURIComponent(state.shipment.id)}`}>
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>Open in Expenses Module</span>
                </Link>
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          {state.expenses.length === 0 ? (
            <div className="p-4 text-xs text-muted-foreground">
              No expense invoices linked to this shipment yet. Click <strong>+ Add Expense Bill</strong> or open the Expenses Module.
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow className="text-xs">
                  <TableHead>Service Provider</TableHead>
                  <TableHead>Invoice No</TableHead>
                  <TableHead>Date</TableHead>
                  <TableHead>Lines</TableHead>
                  <TableHead className="text-right">Gross (INR)</TableHead>
                  <TableHead className="text-right">Net Payable (INR)</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {state.expenses.map((exp) => (
                  <TableRow key={exp.id} className="text-xs">
                    <TableCell>
                      <div className="font-medium">{exp.serviceProviderName}</div>
                      {exp.isPaidByClearingAgent && (
                        <div className="text-[11px] text-muted-foreground">
                          Paid by CHA {exp.clearingAgentName || ''}{' '}
                          {exp.chaReimburseInvoiceNo ? `(${exp.chaReimburseInvoiceNo})` : ''}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="font-mono">{exp.invoiceNo}</TableCell>
                    <TableCell className="font-mono">{exp.invoiceDate}</TableCell>
                    <TableCell className="tabular-nums">{exp.lineCount}</TableCell>
                    <TableCell className="text-right font-mono font-semibold">
                      {formatPaiseINR(exp.totalAmountPaise)}
                    </TableCell>
                    <TableCell className="text-right font-mono">
                      {formatPaiseINR(exp.netAmountPaise)}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-w-[1380px]">
          <form onSubmit={(e) => void handleSaveExpense(e)} className="min-w-0 space-y-4">
            <DialogHeader>
              <DialogTitle>Add Expense Bill — {state.shipment.id}</DialogTitle>
              <DialogDescription>
                Records a canonical expense invoice using the standard GST/TDS calculation engine.
              </DialogDescription>
            </DialogHeader>

            {loadingMaster ? (
              <div className="py-6 text-center text-xs text-muted-foreground">
                Loading service providers and expense types...
              </div>
            ) : (
              <>
                {!hasCompanyTaxIdentity && !companyGstinBannerDismissed && (
                  <div className="flex items-center justify-between gap-2 rounded-md border border-amber-400/50 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200">
                    <span>
                      Set company GSTIN in Company Profile to auto-select CGST/SGST vs IGST
                    </span>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="h-6 px-2 text-xs"
                      onClick={() => setCompanyGstinBannerDismissed(true)}
                    >
                      Dismiss
                    </Button>
                  </div>
                )}

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div className="space-y-1">
                    <Label htmlFor="wiz-exp-provider">Service Provider *</Label>
                    <NativeSelect
                      id="wiz-exp-provider"
                      value={serviceProviderId}
                      onChange={(e) => handleProviderChange(e.target.value)}
                    >
                      <option value="">Select provider...</option>
                      {providers.map((p) => (
                        <option key={p.id} value={p.id}>
                          {p.name}
                        </option>
                      ))}
                    </NativeSelect>
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="wiz-exp-invoiceNo">Expense Invoice No *</Label>
                    <Input
                      id="wiz-exp-invoiceNo"
                      value={invoiceNo}
                      onChange={(e) => {
                        draftTouchedRef.current = true;
                        setInvoiceNo(e.target.value);
                      }}
                      placeholder="e.g. BILL-2026-01"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor="wiz-exp-invoiceDate">Expense Invoice Date *</Label>
                    <Input
                      id="wiz-exp-invoiceDate"
                      type="date"
                      value={invoiceDate}
                      onChange={(e) => setInvoiceDate(e.target.value)}
                    />
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-4 rounded-md border border-border bg-muted/20 px-3 py-2 text-xs">
                  <label className="inline-flex items-center gap-2 font-medium cursor-pointer">
                    <Switch
                      checked={isPaidByClearingAgent}
                      onCheckedChange={setIsPaidByClearingAgent}
                    />
                    <span>Paid by Clearing Agent (CHA Reimbursement)</span>
                  </label>
                  {isPaidByClearingAgent && (
                    <div className="grid flex-1 grid-cols-1 gap-2 sm:grid-cols-3">
                      <NativeSelect
                        aria-label="Clearing Agent"
                        value={clearingAgentId}
                        onChange={(e) => setClearingAgentId(e.target.value)}
                        className="h-8 text-xs"
                      >
                        <option value="">Select CHA...</option>
                        {providers
                          .filter((p) => p.id !== serviceProviderId)
                          .map((p) => (
                            <option key={p.id} value={p.id}>
                              {p.name}
                            </option>
                          ))}
                      </NativeSelect>
                      <Input
                        placeholder="CHA Reimburse Bill No"
                        value={chaReimburseInvoiceNo}
                        onChange={(e) => setChaReimburseInvoiceNo(e.target.value)}
                        className="h-8 text-xs"
                      />
                      <Input
                        type="date"
                        aria-label="CHA Reimburse Date"
                        value={chaReimburseInvoiceDate}
                        onChange={(e) => setChaReimburseInvoiceDate(e.target.value)}
                        className="h-8 text-xs"
                      />
                    </div>
                  )}
                </div>

                <ExpenseChecklistStatusStrip
                  checklist={checklist}
                  existingExpenseTypeIds={
                    new Set(lines.map((l) => l.expenseTypeId).filter(Boolean))
                  }
                  onLoadMissingLines={handleLoadMissingLines}
                />

                <ExpenseLinesGrid
                  lines={lines}
                  types={types}
                  supplyType={supplyType}
                  provider={selectedProvider}
                  company={currentCompany}
                  onChangeLines={(next) => {
                    draftTouchedRef.current = true;
                    setLines(next);
                  }}
                  onAddLine={handleAddLine}
                  onDuplicateLine={handleDuplicateLine}
                />

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3 items-end">
                  <div className="space-y-1">
                    <Label htmlFor="wiz-exp-roundOff">Round Off (INR)</Label>
                    <Input
                      id="wiz-exp-roundOff"
                      type="number"
                      step="1"
                      value={roundOffInr}
                      onChange={(e) => setRoundOffInr(e.target.value)}
                    />
                  </div>
                  <div className="space-y-1 sm:col-span-2">
                    <Label htmlFor="wiz-exp-remarks">Remarks</Label>
                    <Input
                      id="wiz-exp-remarks"
                      value={remarks}
                      onChange={(e) => {
                        draftTouchedRef.current = true;
                        setRemarks(e.target.value);
                      }}
                      placeholder="Optional bill notes"
                    />
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs">
                  <div className="flex flex-wrap gap-4">
                    <span>
                      Base: <strong className="font-mono">INR {formatPaiseINR(calc.baseAmountPaise)}</strong>
                    </span>
                    <span>
                      GST:{' '}
                      <strong className="font-mono">
                        INR {formatPaiseINR(calc.totalCgstPaise + calc.totalSgstPaise + calc.totalIgstPaise)}
                      </strong>
                    </span>
                    <span>
                      TDS: <strong className="font-mono">INR {formatPaiseINR(calc.totalTdsPaise)}</strong>
                    </span>
                  </div>
                  <div className="flex gap-4">
                    <span>
                      Gross:{' '}
                      <strong className="font-mono text-primary">
                        INR {formatPaiseINR(calc.totalAmountPaise)}
                      </strong>
                    </span>
                    <span>
                      Net Payable: <strong className="font-mono">INR {formatPaiseINR(calc.netAmountPaise)}</strong>
                    </span>
                  </div>
                </div>
              </>
            )}

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setDialogOpen(false)}>
                Cancel
              </Button>
              <Button type="submit" disabled={saving || loadingMaster}>
                <Save className="h-3.5 w-3.5" />
                <span>{saving ? 'Saving...' : 'Save Expense Bill'}</span>
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}

export interface StepFreezePanelProps {
  state: ShipmentWizardState;
  canWrite: boolean;
  onStateUpdated: (next: ShipmentWizardState) => void;
}

/**
 * Milestone 8 panel: Readiness checklist (operational, customs, expenses, Tally Prime) and Confirmation Warning AlertDialog
 * when pending or blocked clearance items remain before freezing.
 */
export function StepFreezePanel({
  state,
  canWrite,
  onStateUpdated,
}: StepFreezePanelProps) {
  const [warningOpen, setWarningOpen] = React.useState(false);
  const [overrideReason, setOverrideReason] = React.useState('');
  const [freezing, setFreezing] = React.useState(false);

  const readiness = state.freezeReadiness;
  const pendingItems = readiness.pendingItems ?? [];
  const blockedItems = readiness.blockedItems ?? [];
  const missingRequiredExpenses = readiness.missingRequiredExpenses ?? [];
  const expenseCriteriaWarnings = readiness.expenseCriteriaWarnings ?? [];
  const hasExpenseWarnings =
    missingRequiredExpenses.length > 0 || expenseCriteriaWarnings.length > 0;
  const hasUnresolved =
    pendingItems.length > 0 ||
    blockedItems.length > 0 ||
    hasExpenseWarnings ||
    readiness.requiresOverride;
  const shipmentProfile = `${deriveCargoCategory(state.shipment.shipmentMode, state.shipment.shipmentType) || 'Unknown'} · ${normalizeIncoterm(state.shipment.incoterm) || '—'}`;

  const executeFreeze = async (confirmIncomplete: boolean, reason: string) => {
    setFreezing(true);
    try {
      const updated = await shipmentWizardService.freezeShipment({
        shipmentId: state.shipment.id,
        confirmIncompleteFreeze: confirmIncomplete,
        overrideReason: reason.trim() || undefined,
      });
      setWarningOpen(false);
      setOverrideReason('');
      toast.success(`Shipment ${state.shipment.id} frozen`);
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setFreezing(false);
    }
  };

  const handleFreezeClick = () => {
    if (hasUnresolved) {
      setOverrideReason('');
      setWarningOpen(true);
      return;
    }
    void executeFreeze(false, '');
  };

  return (
    <div className="space-y-4" data-step-slot="freeze">
      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <ShieldCheck className="h-4 w-4 text-primary" />
                Freeze Readiness Summary
              </CardTitle>
              <CardDescription>
                Review operational, customs, expense, and Tally Prime readiness before locking the shipment ledger.
              </CardDescription>
            </div>
            {!state.shipment.isFrozen && canWrite && (
              <Button
                type="button"
                size="sm"
                variant={hasUnresolved ? 'destructive' : 'default'}
                disabled={freezing}
                onClick={handleFreezeClick}
              >
                <Lock className="h-3.5 w-3.5" />
                <span>{freezing ? 'Freezing...' : 'Freeze Shipment'}</span>
              </Button>
            )}
          </div>
        </CardHeader>
        <CardContent className="space-y-4 text-xs">
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            <div className="rounded border border-emerald-300/70 bg-emerald-50/60 p-2.5 dark:border-emerald-800/60 dark:bg-emerald-950/20">
              <div className="text-muted-foreground">Completed</div>
              <div className="text-lg font-bold tabular-nums text-emerald-700 dark:text-emerald-400">
                {readiness.completedCount}
              </div>
            </div>
            <div className="rounded border border-border bg-secondary/40 p-2.5">
              <div className="text-muted-foreground">Optional</div>
              <div className="text-lg font-bold tabular-nums">{readiness.optionalCount}</div>
            </div>
            <div className="rounded border border-amber-300/70 bg-amber-50/60 p-2.5 dark:border-amber-800/60 dark:bg-amber-950/20">
              <div className="text-muted-foreground">Pending</div>
              <div className="text-lg font-bold tabular-nums text-amber-700 dark:text-amber-300">
                {readiness.pendingCount}
              </div>
            </div>
            <div className="rounded border border-destructive/40 bg-destructive/10 p-2.5">
              <div className="text-muted-foreground">Blocked</div>
              <div className="text-lg font-bold tabular-nums text-destructive">
                {readiness.blockedCount}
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
                  : 'All shipment, BOE, container, and expense records are commercially locked. Use the Unfreeze button in the header to reopen.'}
              </p>
            </div>
          ) : (
            <>
              {(blockedItems.length > 0 || pendingItems.length > 0) && (
                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                  {blockedItems.length > 0 && (
                    <div className="rounded-md border border-destructive/40 bg-destructive/5 p-3 space-y-1.5">
                      <div className="font-semibold text-destructive">
                        Blocked Clearance Items ({blockedItems.length})
                      </div>
                      <ul className="space-y-1">
                        {blockedItems.map((item) => (
                          <li key={item.activityCode} className="flex flex-col">
                            <span className="font-medium text-foreground">{item.label}</span>
                            {item.blockerReason && (
                              <span className="text-[11px] text-destructive">
                                {item.blockerReason}
                              </span>
                            )}
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                  {pendingItems.length > 0 && (
                    <div className="rounded-md border border-amber-300/70 bg-amber-50/50 p-3 space-y-1.5 dark:border-amber-800/60 dark:bg-amber-950/20">
                      <div className="font-semibold text-amber-800 dark:text-amber-300">
                        Pending Clearance Items ({pendingItems.length})
                      </div>
                      <ul className="space-y-1">
                        {pendingItems.map((item) => (
                          <li key={item.activityCode} className="flex items-center justify-between gap-2">
                            <span className="font-medium text-foreground">{item.label}</span>
                            <Badge variant="outline" className="text-[10px]">
                              {item.status}
                            </Badge>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                </div>
              )}

              {hasExpenseWarnings && (
                <div className="rounded-md border border-amber-400/70 bg-amber-50/70 p-3 space-y-2 dark:border-amber-700/60 dark:bg-amber-950/30">
                  {missingRequiredExpenses.length > 0 && (
                    <div className="space-y-1">
                      <div className="font-semibold text-amber-900 dark:text-amber-200">
                        Missing Required Expenses ({missingRequiredExpenses.length})
                      </div>
                      <ul className="list-disc pl-4 space-y-0.5 text-amber-900 dark:text-amber-200">
                        {missingRequiredExpenses.map((name) => (
                          <li key={name}>{name}</li>
                        ))}
                      </ul>
                    </div>
                  )}
                  {expenseCriteriaWarnings.length > 0 && (
                    <div className="space-y-1">
                      <div className="font-semibold text-amber-900 dark:text-amber-200">
                        Expense Criteria Warnings
                      </div>
                      <ul className="list-disc pl-4 space-y-0.5 text-amber-900 dark:text-amber-200">
                        {expenseCriteriaWarnings.map((warning) => (
                          <li key={warning}>{warning}</li>
                        ))}
                      </ul>
                    </div>
                  )}
                </div>
              )}

              {!hasUnresolved && (
                <p className="text-muted-foreground">
                  All operational, customs, expense, and Tally Prime items are resolved. Ready to freeze without warnings.
                </p>
              )}
            </>
          )}
        </CardContent>
      </Card>

      <AlertDialogPrimitive.Root open={warningOpen} onOpenChange={setWarningOpen}>
        <AlertDialogPrimitive.Portal>
          <AlertDialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs" />
          <AlertDialogPrimitive.Content
            className="fixed top-1/2 left-1/2 z-50 grid w-[calc(100vw-2rem)] max-w-lg max-h-[calc(100vh-2rem)] overflow-y-auto -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border border-border bg-card p-5 sm:p-6 shadow-lg"
          >
            <div className="space-y-1.5">
              <AlertDialogPrimitive.Title className="flex items-center gap-2 text-lg font-semibold tracking-tight text-destructive">
                <AlertTriangle className="h-5 w-5 shrink-0" />
                Incomplete Clearance Items Detected
              </AlertDialogPrimitive.Title>
              <AlertDialogPrimitive.Description className="text-sm text-muted-foreground">
                {missingRequiredExpenses.length > 0
                  ? `${state.shipment.id} (${shipmentProfile}) is missing required expenses: ${missingRequiredExpenses.join(', ')}.`
                  : 'Freezing now locks all shipment, BOE, container, and expense records while the following items remain unresolved:'}
              </AlertDialogPrimitive.Description>
            </div>

            <div className="max-h-52 overflow-y-auto space-y-2 rounded-md border border-border bg-muted/20 p-3 text-xs">
              {missingRequiredExpenses.map((name) => (
                <div
                  key={`exp-miss-${name}`}
                  className="flex items-center justify-between gap-2 border-b border-border/60 pb-1.5 last:border-b-0 last:pb-0"
                >
                  <span className="font-medium text-foreground">{name}</span>
                  <Badge variant="warning" className="text-[10px]">
                    MISSING
                  </Badge>
                </div>
              ))}
              {expenseCriteriaWarnings.map((warning) => (
                <div
                  key={`exp-warn-${warning}`}
                  className="flex items-start justify-between gap-2 border-b border-border/60 pb-1.5 last:border-b-0 last:pb-0"
                >
                  <span className="text-amber-900 dark:text-amber-200">{warning}</span>
                  <Badge variant="warning" className="text-[10px] shrink-0">
                    WARNING
                  </Badge>
                </div>
              ))}
              {blockedItems.map((item) => (
                <div key={item.activityCode} className="flex items-start justify-between gap-2 border-b border-border/60 pb-1.5 last:border-b-0 last:pb-0">
                  <div>
                    <div className="font-semibold text-foreground">{item.label}</div>
                    {item.blockerReason && (
                      <div className="text-[11px] text-destructive">{item.blockerReason}</div>
                    )}
                  </div>
                  <Badge variant="destructive" className="text-[10px]">
                    BLOCKED
                  </Badge>
                </div>
              ))}
              {pendingItems.map((item) => (
                <div key={item.activityCode} className="flex items-center justify-between gap-2 border-b border-border/60 pb-1.5 last:border-b-0 last:pb-0">
                  <span className="font-medium text-foreground">{item.label}</span>
                  <Badge variant="outline" className="text-[10px]">
                    {item.status}
                  </Badge>
                </div>
              ))}
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="wiz-freeze-override-reason">Override Reason (Optional)</Label>
              <Textarea
                id="wiz-freeze-override-reason"
                rows={2}
                value={overrideReason}
                onChange={(e) => setOverrideReason(e.target.value)}
                placeholder="e.g. Provisional freeze approved by finance pending final CHA bill"
              />
            </div>

            <div className="flex flex-wrap justify-end gap-2 pt-2">
              <AlertDialogPrimitive.Cancel asChild>
                <Button type="button" variant="outline" disabled={freezing}>
                  {hasExpenseWarnings && blockedItems.length === 0 && pendingItems.length === 0
                    ? 'Cancel — record expenses'
                    : 'Cancel'}
                </Button>
              </AlertDialogPrimitive.Cancel>
              <Button
                type="button"
                variant="destructive"
                disabled={freezing}
                onClick={() => void executeFreeze(true, overrideReason)}
              >
                <Lock className="h-3.5 w-3.5" />
                <span>
                  {freezing
                    ? 'Freezing...'
                    : hasExpenseWarnings && blockedItems.length === 0 && pendingItems.length === 0
                      ? 'Freeze anyway'
                      : 'Confirm Incomplete Freeze'}
                </span>
              </Button>
            </div>
          </AlertDialogPrimitive.Content>
        </AlertDialogPrimitive.Portal>
      </AlertDialogPrimitive.Root>
    </div>
  );
}
