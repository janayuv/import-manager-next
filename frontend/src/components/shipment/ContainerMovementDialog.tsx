import * as React from 'react';
import {
  AlertCircle,
  Building2,
  CheckCircle2,
  Clock,
  Lock,
  PackageCheck,
  Plane,
  Plus,
  RotateCcw,
  Ship,
  Trash2,
  Truck,
  Unlock,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  ContainerMovementAction,
  Shipment,
  ShipmentContainer,
  ShipmentContainerInput,
  ShipmentInput,
  shipmentService,
} from '@/services/shipment-invoice-service';
import { toast } from 'sonner';

interface ContainerMovementDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  shipment: Shipment | null;
  onSuccess?: () => void;
}

export function ContainerMovementDialog({
  open,
  onOpenChange,
  shipment,
  onSuccess,
}: ContainerMovementDialogProps) {
  const [currentShipment, setCurrentShipment] = React.useState<Shipment | null>(shipment);
  const [containers, setContainers] = React.useState<ShipmentContainer[]>([]);
  const [loading, setLoading] = React.useState(false);
  const [selectedIds, setSelectedIds] = React.useState<string[]>([]);
  const [actionTab, setActionTab] = React.useState<'direct' | 'to-wh' | 'from-wh'>('direct');
  const [submitting, setSubmitting] = React.useState(false);
  const [resetting, setResetting] = React.useState(false);
  const [freezeAfterDelivery, setFreezeAfterDelivery] = React.useState(false);
  const [isFreezing, setIsFreezing] = React.useState(false);

  // Direct Delivery Form State
  const [directDate, setDirectDate] = React.useState(new Date().toISOString().slice(0, 10));
  const [directVehicle, setDirectVehicle] = React.useState('');
  const [directTransporter, setDirectTransporter] = React.useState('');
  const [directLR, setDirectLR] = React.useState('');
  const [directRemarks, setDirectRemarks] = React.useState('');

  React.useEffect(() => {
    setCurrentShipment(shipment);
    if (shipment?.dateOfDelivery) {
      setDirectDate(shipment.dateOfDelivery);
    } else {
      setDirectDate(new Date().toISOString().slice(0, 10));
    }
  }, [shipment]);

  const isAirShipment = currentShipment?.shipmentMode?.toLowerCase() === 'air';
  const isNonContainerized = isAirShipment || (containers.length === 0 && !loading);
  const isFrozen = Boolean(currentShipment?.isFrozen);
  const isBoeFinalized = Boolean(
    currentShipment?.isBoeFinalized || currentShipment?.customsOocDate?.trim(),
  );
  const hasDeliveryOrWarehouseState = Boolean(
    currentShipment?.dateOfDelivery?.trim() ||
      currentShipment?.factoryDeliveryDate?.trim() ||
      ['delivered', 'partially-delivered', 'in-warehouse'].includes(
        (currentShipment?.status || '').toLowerCase(),
      ) ||
      containers.some((c) => c.deliveryStatus.toUpperCase() !== 'PENDING'),
  );
  const deliveryLockedByBoe =
    (actionTab === 'direct' || actionTab === 'from-wh') && !isBoeFinalized;

  // Move to Warehouse Form State
  const [whName, setWhName] = React.useState('Main CFS Warehouse');
  const [whInDate, setWhInDate] = React.useState(new Date().toISOString().slice(0, 10));
  const [whVehicle, setWhVehicle] = React.useState('');
  const [whTransporter, setWhTransporter] = React.useState('');
  const [whRemarks, setWhRemarks] = React.useState('');

  // Warehouse Dispatch Form State
  const [whOutDate, setWhOutDate] = React.useState(new Date().toISOString().slice(0, 10));
  const [whDeliveryDate, setWhDeliveryDate] = React.useState(new Date().toISOString().slice(0, 10));
  const [whOutVehicle, setWhOutVehicle] = React.useState('');
  const [whOutTransporter, setWhOutTransporter] = React.useState('');
  const [whOutLR, setWhOutLR] = React.useState('');
  const [whOutRemarks, setWhOutRemarks] = React.useState('');

  // Add Container Inline State
  const [showAddContainer, setShowAddContainer] = React.useState(false);
  const [newContainerNum, setNewContainerNum] = React.useState('');
  const [newContainerSize, setNewContainerSize] = React.useState('40FT');
  const [newSealNumber, setNewSealNumber] = React.useState('');
  const [newPortDemurrageFreeDays, setNewPortDemurrageFreeDays] = React.useState('3');
  const [newPortDemurrageRate, setNewPortDemurrageRate] = React.useState('500');
  const [newCfsGroundRentFreeDays, setNewCfsGroundRentFreeDays] = React.useState('3');
  const [newCfsGroundRentRate, setNewCfsGroundRentRate] = React.useState('300');
  const [newDetentionFreeDays, setNewDetentionFreeDays] = React.useState('14');
  const [newDetentionRate, setNewDetentionRate] = React.useState('1000');
  const [newWhStorageRate, setNewWhStorageRate] = React.useState('500');

  const loadContainers = React.useCallback(async () => {
    if (!shipment?.id) return;
    setLoading(true);
    try {
      const list = await shipmentService.listContainers(shipment.id);
      setContainers(list ?? []);
      // Reset selections
      setSelectedIds([]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [shipment?.id]);

  React.useEffect(() => {
    if (open && shipment?.id) {
      void loadContainers();
    }
  }, [open, shipment?.id, loadContainers]);

  const toggleSelect = (id: string) => {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((item) => item !== id) : [...prev, id]
    );
  };

  const selectAllEligible = () => {
    if (actionTab === 'from-wh') {
      const eligible = containers.filter((c) => c.deliveryStatus === 'IN_WAREHOUSE').map((c) => c.id);
      setSelectedIds(eligible);
    } else {
      const eligible = containers.filter((c) => c.deliveryStatus !== 'DELIVERED').map((c) => c.id);
      setSelectedIds(eligible);
    }
  };

  const handleAddContainer = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!shipment?.id) return;
    const num = newContainerNum.trim().toUpperCase();
    if (!num) {
      toast.error('Container number is required');
      return;
    }
    try {
      const portFree = parseInt(newPortDemurrageFreeDays, 10) || 0;
      const portRate = parseFloat(newPortDemurrageRate) || 0;
      const cfsFree = parseInt(newCfsGroundRentFreeDays, 10) || 0;
      const cfsRate = parseFloat(newCfsGroundRentRate) || 0;
      const detentionFree = parseInt(newDetentionFreeDays, 10) || 14;
      const detentionRate = parseFloat(newDetentionRate) || 0;
      const whRate = parseFloat(newWhStorageRate) || 0;

      const payload: ShipmentContainerInput = {
        shipmentId: shipment.id,
        containerNumber: num,
        containerSizeType: newContainerSize,
        sealNumber: newSealNumber.trim(),
        routeType: 'DIRECT',
        freeDaysAllowed: portFree,
        storageRatePerDay: portRate,
        portDemurrageFreeDays: portFree,
        portDemurrageRatePerDay: portRate,
        portDemurrageAmount: 0,
        cfsGroundRentFreeDays: cfsFree,
        cfsGroundRentRatePerDay: cfsRate,
        cfsGroundRentAmount: 0,
        shippingLineDetentionFreeDays: detentionFree,
        shippingLineDetentionRatePerDay: detentionRate,
        shippingLineDetentionAmount: 0,
        warehouseStorageDays: 0,
        warehouseStorageRatePerDay: whRate,
        warehouseStorageAmount: 0,
        deliveryStatus: 'PENDING',
        dateOfDelivery: '',
        warehouseName: '',
        gateInDate: '',
        gateOutDate: '',
        transporterName: '',
        vehicleNumber: '',
        lrNumber: '',
        emptyReturnDate: '',
        remarks: '',
      };
      await shipmentService.createContainer(payload);
      toast.success(`Container ${num} added successfully`);
      setNewContainerNum('');
      setNewSealNumber('');
      setShowAddContainer(false);
      await loadContainers();
      onSuccess?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleDeleteContainer = async (c: ShipmentContainer) => {
    const stuffedCount = (c.items ?? []).length;
    const msg =
      stuffedCount > 0
        ? `Container ${c.containerNumber} has ${stuffedCount} stuffed item(s) that will become unassigned. Are you sure you want to remove it?`
        : `Are you sure you want to remove container ${c.containerNumber}?`;
    if (!confirm(msg)) return;
    try {
      await shipmentService.deleteContainer(c.id);
      toast.success(`Container ${c.containerNumber} removed`);
      await loadContainers();
      onSuccess?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleToggleFreeze = async () => {
    if (!currentShipment?.id) return;
    setIsFreezing(true);
    try {
      let updated: Shipment;
      if (currentShipment.isFrozen) {
        updated = await shipmentService.unfreeze(currentShipment.id);
        toast.success(`Shipment ${currentShipment.id} unfrozen successfully`);
      } else {
        updated = await shipmentService.freeze(currentShipment.id);
        toast.success(`Shipment ${currentShipment.id} frozen successfully`);
      }
      setCurrentShipment(updated);
      onSuccess?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setIsFreezing(false);
    }
  };

  const handleResetDelivery = async () => {
    if (!currentShipment?.id) return;
    if (
      !window.confirm(
        `Reset shipment ${currentShipment.id} back to in-transit? This clears recorded delivery dates and resets containers to PENDING.`,
      )
    ) {
      return;
    }
    setResetting(true);
    try {
      const updated = await shipmentService.resetDelivery(currentShipment.id);
      setCurrentShipment(updated);
      setDirectDate(new Date().toISOString().slice(0, 10));
      toast.success(`Reset shipment ${currentShipment.id} back to in-transit`);
      await loadContainers();
      onSuccess?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setResetting(false);
    }
  };

  const handleExecuteAction = async () => {
    if (!currentShipment?.id) return;
    if (deliveryLockedByBoe) {
      toast.error('Finalize BOE before recording or updating the delivery date.');
      return;
    }

    // Handle Air / Non-containerized direct delivery (when no containers exist)
    if (containers.length === 0 || (isAirShipment && selectedIds.length === 0)) {
      if (actionTab !== 'direct') {
        toast.error('Warehouse transfer operations require container lots. For air/direct cargo, use Direct Delivery.');
        return;
      }
      if (!directDate) {
        toast.error('Factory delivery date is required');
        return;
      }

      setSubmitting(true);
      try {
        const payload: ShipmentInput = {
          supplierId: currentShipment.supplierId,
          invoiceNumber: currentShipment.invoiceNumber,
          invoiceDate: currentShipment.invoiceDate,
          goodsCategory: currentShipment.goodsCategory,
          invoiceValue: currentShipment.invoiceValue,
          invoiceCurrency: currentShipment.invoiceCurrency,
          incoterm: currentShipment.incoterm,
          shipmentMode: currentShipment.shipmentMode,
          shipmentType: currentShipment.shipmentType,
          blAwbNumber: currentShipment.blAwbNumber,
          blAwbDate: currentShipment.blAwbDate,
          vesselName: currentShipment.vesselName,
          containerNumber: currentShipment.containerNumber,
          grossWeightKg: currentShipment.grossWeightKg,
          etd: currentShipment.etd,
          eta: currentShipment.eta,
          status: 'delivered',
          dateOfDelivery: directDate,
        };

        const updated = await shipmentService.update(currentShipment.id, payload);
        setCurrentShipment(updated);

        if (freezeAfterDelivery) {
          const frozen = await shipmentService.freeze(currentShipment.id);
          setCurrentShipment(frozen);
          toast.success(`Shipment ${currentShipment.id} marked delivered on ${directDate} and frozen`);
        } else {
          toast.success(`Shipment ${currentShipment.id} marked as delivered on ${directDate}`);
        }

        onSuccess?.();
        onOpenChange(false);
      } catch (err) {
        toast.error(err instanceof Error ? err.message : String(err));
      } finally {
        setSubmitting(false);
      }
      return;
    }

    if (selectedIds.length === 0) {
      toast.error('Please select at least one container to apply this action');
      return;
    }

    setSubmitting(true);
    try {
      let action: ContainerMovementAction;

      if (actionTab === 'direct') {
        action = {
          shipmentId: currentShipment.id,
          containerIds: selectedIds,
          actionType: 'DIRECT_DELIVER',
          dateOfDelivery: directDate,
          vehicleNumber: directVehicle.trim(),
          transporterName: directTransporter.trim(),
          lrNumber: directLR.trim(),
          remarks: directRemarks.trim(),
        };
      } else if (actionTab === 'to-wh') {
        action = {
          shipmentId: currentShipment.id,
          containerIds: selectedIds,
          actionType: 'MOVE_TO_WAREHOUSE',
          warehouseName: whName.trim() || 'Main CFS Warehouse',
          gateInDate: whInDate,
          vehicleNumber: whVehicle.trim(),
          transporterName: whTransporter.trim(),
          remarks: whRemarks.trim(),
        };
      } else {
        action = {
          shipmentId: currentShipment.id,
          containerIds: selectedIds,
          actionType: 'DISPATCH_FROM_WAREHOUSE',
          gateOutDate: whOutDate,
          dateOfDelivery: whDeliveryDate || whOutDate,
          vehicleNumber: whOutVehicle.trim(),
          transporterName: whOutTransporter.trim(),
          lrNumber: whOutLR.trim(),
          remarks: whOutRemarks.trim(),
        };
      }

      await shipmentService.processContainerMovement(action);
      toast.success(`Processed movement for ${selectedIds.length} container(s)`);

      if (freezeAfterDelivery) {
        const frozen = await shipmentService.freeze(currentShipment.id);
        setCurrentShipment(frozen);
        toast.success(`Shipment ${currentShipment.id} frozen successfully`);
      }

      await loadContainers();
      onSuccess?.();
      // If all delivered or finished, can close dialog or stay to view
      if (actionTab === 'direct' || actionTab === 'from-wh') {
        const refreshed = await shipmentService.listContainers(currentShipment.id);
        const pending = refreshed.filter((c) => c.deliveryStatus !== 'DELIVERED');
        if (pending.length === 0) {
          onOpenChange(false);
        }
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  const deliveredCount = containers.filter((c) => c.deliveryStatus === 'DELIVERED').length;
  const inWhCount = containers.filter((c) => c.deliveryStatus === 'IN_WAREHOUSE').length;
  const pendingCount = containers.filter((c) => c.deliveryStatus === 'PENDING').length;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <div className="flex items-center justify-between">
            <div>
              <DialogTitle className="flex items-center gap-2 text-lg">
                {isAirShipment ? (
                  <Plane className="h-5 w-5 text-sky-600" />
                ) : (
                  <Truck className="h-5 w-5 text-primary" />
                )}
                {isAirShipment ? 'Air Cargo Delivery & Shipment Manager' : 'Staged Container & Delivery Manager'}
              </DialogTitle>
              <DialogDescription>
                Shipment {currentShipment?.id} • Invoice {currentShipment?.invoiceNumber} ({currentShipment?.supplierName})
                {currentShipment?.blAwbNumber ? ` • ${isAirShipment ? 'AWB' : 'BL'}: ${currentShipment.blAwbNumber}` : ''}
              </DialogDescription>
            </div>
            <div className="flex items-center gap-2">
              {currentShipment?.isFrozen ? (
                <Badge variant="destructive" className="gap-1 text-xs">
                  <Lock className="h-3 w-3" /> Frozen (Locked)
                </Badge>
              ) : (
                <Badge variant="outline" className="text-xs">
                  {containers.length} Total Containers
                </Badge>
              )}
              {currentShipment?.isFrozen ? (
                <Button
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs border-amber-500 text-amber-700 dark:text-amber-300 hover:bg-amber-50 dark:hover:bg-amber-950/40 gap-1"
                  disabled={isFreezing}
                  onClick={() => void handleToggleFreeze()}
                >
                  <Unlock className="h-3.5 w-3.5" />
                  Unfreeze
                </Button>
              ) : (
                <Button
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs gap-1"
                  disabled={isFreezing}
                  onClick={() => void handleToggleFreeze()}
                  title="Freeze shipment once all processing is completed"
                >
                  <Lock className="h-3.5 w-3.5" />
                  Freeze
                </Button>
              )}
              {!isFrozen && hasDeliveryOrWarehouseState && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs border-amber-500/60 text-amber-700 dark:text-amber-300 hover:bg-amber-50 dark:hover:bg-amber-950/40 gap-1"
                  disabled={resetting || submitting}
                  onClick={() => void handleResetDelivery()}
                  title="Reset delivery status and clear delivery dates back to in-transit"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  {resetting ? 'Resetting...' : 'Reset to In-Transit'}
                </Button>
              )}
              {deliveredCount > 0 && !currentShipment?.isFrozen && (
                <Badge variant="success" className="text-xs">
                  {deliveredCount} Delivered
                </Badge>
              )}
              {inWhCount > 0 && (
                <Badge variant="secondary" className="text-xs bg-purple-100 text-purple-800 dark:bg-purple-950 dark:text-purple-300">
                  {inWhCount} in Warehouse
                </Badge>
              )}
              {pendingCount > 0 && (
                <Badge variant="outline" className="text-xs">
                  {pendingCount} Pending
                </Badge>
              )}
            </div>
          </div>
        </DialogHeader>

        <div className="space-y-4 py-2">
          {isAirShipment && (
            <div className="p-3 rounded-lg border border-sky-200 bg-sky-50/70 dark:border-sky-900/50 dark:bg-sky-950/30 flex items-start gap-3">
              <Plane className="h-5 w-5 text-sky-600 dark:text-sky-400 mt-0.5 shrink-0" />
              <div className="space-y-0.5">
                <div className="flex items-center gap-2">
                  <span className="font-semibold text-xs text-sky-900 dark:text-sky-200">
                    Air Shipment (AWB: {currentShipment?.blAwbNumber || '—'})
                  </span>
                  <Badge variant="outline" className="text-[10px] bg-sky-100 text-sky-800 border-sky-300 dark:bg-sky-900/60 dark:text-sky-300">
                    No Ocean Containers Needed
                  </Badge>
                </div>
                <p className="text-xs text-sky-800 dark:text-sky-300">
                  Air freight consignments do not require ocean shipping containers. Enter the factory delivery date and transport details below in <strong>1. Direct Delivery</strong> and click <strong>Confirm Direct Delivery</strong> to update delivery.
                </p>
              </div>
            </div>
          )}
          {/* Container List Table */}
          <div className="rounded-md border border-border">
            <div className="flex items-center justify-between p-2.5 bg-muted/40 border-b border-border">
              <span className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                Container Inventory ({containers.length})
              </span>
              <div className="flex gap-2">
                <Button
                  size="sm"
                  variant="ghost"
                  className="h-7 text-xs"
                  onClick={selectAllEligible}
                >
                  Select Active ({actionTab === 'from-wh' ? inWhCount : containers.length - deliveredCount})
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs"
                  onClick={() => setShowAddContainer(!showAddContainer)}
                >
                  <Plus className="h-3.5 w-3.5 mr-1" />
                  {showAddContainer ? 'Cancel' : 'Add Container'}
                </Button>
              </div>
            </div>

            {showAddContainer && (
              <form onSubmit={handleAddContainer} className="p-3 bg-muted/20 border-b border-border space-y-3">
                <div className="grid grid-cols-1 sm:grid-cols-4 gap-2">
                  <div>
                    <Label htmlFor="newContNum" className="text-xs">Container No *</Label>
                    <Input
                      id="newContNum"
                      placeholder="e.g. MSCU-9988776"
                      className="h-8 text-xs font-mono"
                      value={newContainerNum}
                      onChange={(e) => setNewContainerNum(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="newContSize" className="text-xs">Size / Type</Label>
                    <Select value={newContainerSize} onValueChange={setNewContainerSize}>
                      <SelectTrigger id="newContSize" className="h-8 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="40FT">40 FT High Cube</SelectItem>
                        <SelectItem value="20FT">20 FT Standard</SelectItem>
                        <SelectItem value="45FT">45 FT High Cube</SelectItem>
                        <SelectItem value="LCL">LCL Cargo Lot</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div>
                    <Label htmlFor="newSeal" className="text-xs">Seal Number</Label>
                    <Input
                      id="newSeal"
                      placeholder="Optional seal"
                      className="h-8 text-xs font-mono"
                      value={newSealNumber}
                      onChange={(e) => setNewSealNumber(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="newWhRate" className="text-xs">WH Storage Rate (₹/d)</Label>
                    <Input
                      id="newWhRate"
                      type="number"
                      min="0"
                      className="h-8 text-xs"
                      value={newWhStorageRate}
                      onChange={(e) => setNewWhStorageRate(e.target.value)}
                    />
                  </div>
                </div>

                <div className="grid grid-cols-2 sm:grid-cols-3 gap-3 pt-1 border-t border-border/50">
                  <div className="rounded p-2 bg-background border border-border/60 space-y-1">
                    <span className="text-[11px] font-semibold text-muted-foreground">Port Demurrage</span>
                    <div className="flex gap-1.5">
                      <div className="w-1/2">
                        <Label className="text-[10px]">Free Days</Label>
                        <Input
                          type="number"
                          min="0"
                          className="h-7 text-xs"
                          value={newPortDemurrageFreeDays}
                          onChange={(e) => setNewPortDemurrageFreeDays(e.target.value)}
                        />
                      </div>
                      <div className="w-1/2">
                        <Label className="text-[10px]">Rate (₹/d)</Label>
                        <Input
                          type="number"
                          min="0"
                          className="h-7 text-xs"
                          value={newPortDemurrageRate}
                          onChange={(e) => setNewPortDemurrageRate(e.target.value)}
                        />
                      </div>
                    </div>
                  </div>

                  <div className="rounded p-2 bg-background border border-border/60 space-y-1">
                    <span className="text-[11px] font-semibold text-muted-foreground">Line Detention</span>
                    <div className="flex gap-1.5">
                      <div className="w-1/2">
                        <Label className="text-[10px]">Free Days</Label>
                        <Input
                          type="number"
                          min="0"
                          className="h-7 text-xs"
                          value={newDetentionFreeDays}
                          onChange={(e) => setNewDetentionFreeDays(e.target.value)}
                        />
                      </div>
                      <div className="w-1/2">
                        <Label className="text-[10px]">Rate (₹/d)</Label>
                        <Input
                          type="number"
                          min="0"
                          className="h-7 text-xs"
                          value={newDetentionRate}
                          onChange={(e) => setNewDetentionRate(e.target.value)}
                        />
                      </div>
                    </div>
                  </div>

                  <div className="rounded p-2 bg-background border border-border/60 space-y-1">
                    <span className="text-[11px] font-semibold text-muted-foreground">CFS Ground Rent</span>
                    <div className="flex gap-1.5">
                      <div className="w-1/2">
                        <Label className="text-[10px]">Free Days</Label>
                        <Input
                          type="number"
                          min="0"
                          className="h-7 text-xs"
                          value={newCfsGroundRentFreeDays}
                          onChange={(e) => setNewCfsGroundRentFreeDays(e.target.value)}
                        />
                      </div>
                      <div className="w-1/2">
                        <Label className="text-[10px]">Rate (₹/d)</Label>
                        <Input
                          type="number"
                          min="0"
                          className="h-7 text-xs"
                          value={newCfsGroundRentRate}
                          onChange={(e) => setNewCfsGroundRentRate(e.target.value)}
                        />
                      </div>
                    </div>
                  </div>
                </div>

                <div className="flex justify-end gap-2">
                  <Button type="button" size="sm" variant="ghost" onClick={() => setShowAddContainer(false)}>
                    Cancel
                  </Button>
                  <Button type="submit" size="sm">
                    Save Container
                  </Button>
                </div>
              </form>
            )}

            <Table>
              <TableHeader>
                <TableRow className="text-xs">
                  <TableHead className="w-10 text-center">Select</TableHead>
                  <TableHead>Container No</TableHead>
                  <TableHead>Size</TableHead>
                  <TableHead>Route / Location</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Warehouse Dwell</TableHead>
                  <TableHead>Demurrage &amp; Detention</TableHead>
                  <TableHead>Delivery Date</TableHead>
                  <TableHead stickyActions className="text-right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {loading ? (
                  <TableRow>
                    <TableCell colSpan={9} className="text-center py-4 text-xs text-muted-foreground">
                      Loading containers...
                    </TableCell>
                  </TableRow>
                ) : containers.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={9} className="text-center py-6 text-xs text-muted-foreground">
                      <div className="flex flex-col items-center justify-center space-y-1">
                        {isAirShipment ? (
                          <>
                            <Plane className="h-6 w-6 text-sky-500 mb-1" />
                            <span className="font-semibold text-foreground">Air Shipment — No Ocean Containers Required</span>
                            <span className="text-[11px] max-w-md">
                              This air freight consignment moves under AWB {currentShipment?.blAwbNumber || ''}. Select <strong>1. Direct Delivery</strong> below to record the factory delivery date and complete this shipment.
                            </span>
                          </>
                        ) : (
                          <>
                            <PackageCheck className="h-6 w-6 text-emerald-500 mb-1" />
                            <span className="font-semibold text-foreground">No Containers Recorded</span>
                            <span className="text-[11px] max-w-md">
                              No containers recorded yet. For non-containerized cargo, apply <strong>Direct Delivery</strong> below, or click &quot;Add Container&quot; above.
                            </span>
                          </>
                        )}
                      </div>
                    </TableCell>
                  </TableRow>
                ) : (
                  containers.map((c) => {
                    const isSelected = selectedIds.includes(c.id);
                    const isDelivered = c.deliveryStatus === 'DELIVERED';
                    const isInWh = c.deliveryStatus === 'IN_WAREHOUSE';

                    return (
                      <TableRow
                        key={c.id}
                        className={isSelected ? 'bg-primary/5 dark:bg-primary/10' : undefined}
                      >
                        <TableCell className="text-center">
                          <input
                            type="checkbox"
                            checked={isSelected}
                            onChange={() => toggleSelect(c.id)}
                            className="rounded border-border"
                          />
                        </TableCell>
                        <TableCell className="text-xs align-top">
                          <div className="font-mono font-medium">{c.containerNumber}</div>
                          <div className="mt-1 flex flex-wrap gap-1">
                            {(c.items ?? []).length === 0 ? (
                              <span className="text-[10px] text-muted-foreground">No items assigned</span>
                            ) : (
                              <>
                                {(c.items ?? []).slice(0, 3).map((it, idx) => (
                                  <span
                                    key={`${c.id}-${it.itemId || it.partNumber}-${it.invoiceId}-${idx}`}
                                    className="inline-flex items-center rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-foreground"
                                    title={it.itemDescription || it.partNumber}
                                  >
                                    {it.partNumber} ({it.quantity}{it.unit ? ` ${it.unit}` : ''})
                                  </span>
                                ))}
                                {(c.items ?? []).length > 3 && (
                                  <span className="text-[10px] text-muted-foreground self-center">
                                    +{(c.items ?? []).length - 3} more
                                  </span>
                                )}
                              </>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="text-xs">
                          <Badge variant="outline" className="text-[10px]">
                            {c.containerSizeType}
                          </Badge>
                        </TableCell>
                        <TableCell className="text-xs">
                          {c.routeType === 'WAREHOUSE' || c.warehouseName ? (
                            <div className="flex items-center gap-1 text-purple-700 dark:text-purple-400">
                              <Building2 className="h-3 w-3" />
                              <span>{c.warehouseName || 'Warehouse'}</span>
                            </div>
                          ) : (
                            <div className="flex items-center gap-1 text-muted-foreground">
                              <Ship className="h-3 w-3" />
                              <span>Direct Port to Factory</span>
                            </div>
                          )}
                        </TableCell>
                        <TableCell className="text-xs">
                          {isDelivered ? (
                            <Badge variant="success" className="gap-1 text-[10px]">
                              <CheckCircle2 className="h-2.5 w-2.5" /> Delivered
                            </Badge>
                          ) : isInWh ? (
                            <Badge variant="secondary" className="gap-1 text-[10px] bg-purple-100 text-purple-800 dark:bg-purple-950 dark:text-purple-300">
                              <Clock className="h-2.5 w-2.5" /> In Warehouse
                            </Badge>
                          ) : (
                            <Badge variant="outline" className="text-[10px]">
                              Pending
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell className="text-xs">
                          {c.gateInDate ? (
                            <div>
                              <div className="font-medium text-xs">
                                {c.dwellDays} {c.dwellDays === 1 ? 'day' : 'days'}
                                {c.billableDays > 0 && (
                                  <span className="text-destructive font-semibold ml-1">
                                    ({c.billableDays} billable)
                                  </span>
                                )}
                              </div>
                              <span className="text-[10px] text-muted-foreground">
                                In: {c.gateInDate} {c.gateOutDate ? `• Out: ${c.gateOutDate}` : ''}
                              </span>
                            </div>
                          ) : (
                            <span className="text-muted-foreground text-[11px]">—</span>
                          )}
                        </TableCell>
                        <TableCell className="text-xs">
                          <div className="space-y-0.5 text-[11px]">
                            <div className="flex justify-between gap-1 text-muted-foreground">
                              <span>Port:</span>
                              <span className={c.portDemurrageAmount > 0 ? 'text-destructive font-semibold' : ''}>
                                ₹{(c.portDemurrageAmount || 0).toLocaleString()}
                              </span>
                            </div>
                            <div className="flex justify-between gap-1 text-muted-foreground">
                              <span>Detention:</span>
                              <span className={c.shippingLineDetentionAmount > 0 ? 'text-destructive font-semibold' : ''}>
                                ₹{(c.shippingLineDetentionAmount || 0).toLocaleString()}
                              </span>
                            </div>
                            {(c.cfsGroundRentAmount > 0 || c.warehouseStorageAmount > 0) && (
                              <div className="flex justify-between gap-1 text-[10px] text-muted-foreground">
                                <span>CFS/WH:</span>
                                <span>
                                  ₹{((c.cfsGroundRentAmount || 0) + (c.warehouseStorageAmount || c.storageCost || 0)).toLocaleString()}
                                </span>
                              </div>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="text-xs">
                          {c.dateOfDelivery ? (
                            <span className="text-emerald-600 dark:text-emerald-400 font-medium">
                              {c.dateOfDelivery}
                            </span>
                          ) : (
                            <span className="text-muted-foreground text-[11px]">—</span>
                          )}
                        </TableCell>
                        <TableCell className="text-right">
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-6 w-6 p-0 text-muted-foreground hover:text-destructive"
                            aria-label={`Remove container ${c.containerNumber}`}
                            title="Remove container"
                            onClick={() => void handleDeleteContainer(c)}
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </TableCell>
                      </TableRow>
                    );
                  })
                )}
              </TableBody>
            </Table>
          </div>

          {/* Action Tabs for Staged Delivery Operations */}
          <div className="rounded-lg border border-border p-3 bg-card shadow-xs">
            <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-2">
              {isNonContainerized
                ? 'Record Delivery for Air / Non-Containerized Cargo'
                : `Apply Operation on Selected Containers (${selectedIds.length} chosen)`}
            </h4>

            <Tabs value={actionTab} onValueChange={(v) => setActionTab(v as typeof actionTab)}>
              <TabsList className="grid grid-cols-3 mb-3">
                <TabsTrigger value="direct" onClick={() => setActionTab('direct')} className="gap-1.5 text-xs">
                  <PackageCheck className="h-3.5 w-3.5 text-emerald-600" />
                  1. Direct Delivery
                </TabsTrigger>
                <TabsTrigger value="to-wh" onClick={() => setActionTab('to-wh')} className="gap-1.5 text-xs">
                  <Building2 className="h-3.5 w-3.5 text-purple-600" />
                  2. Move to Warehouse
                </TabsTrigger>
                <TabsTrigger value="from-wh" onClick={() => setActionTab('from-wh')} className="gap-1.5 text-xs">
                  <Truck className="h-3.5 w-3.5 text-blue-600" />
                  3. Warehouse Dispatch
                </TabsTrigger>
              </TabsList>

              {/* Mode 1: Direct Delivery */}
              <TabsContent value="direct" className="space-y-3 mt-0">
                {!isBoeFinalized && (
                  <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
                    <AlertCircle className="h-4 w-4 shrink-0 mt-0.5" />
                    <span>
                      <strong>BOE Not Finalized:</strong> Finalize the BOE (Final Copy / OOC or reconcile BOE Entry) before recording a delivery date. You can still move containers to warehouse.
                    </span>
                  </div>
                )}
                <div className="p-2.5 rounded bg-emerald-50/50 dark:bg-emerald-950/20 border border-emerald-200 dark:border-emerald-900/40 text-xs text-emerald-800 dark:text-emerald-300">
                  {isAirShipment ? (
                    <span className="flex items-center gap-1.5 font-medium">
                      <Plane className="h-4 w-4 text-sky-600 dark:text-sky-400" />
                      Air Cargo Direct Delivery: Records factory delivery date and dispatch details directly for this air shipment.
                    </span>
                  ) : isNonContainerized ? (
                    'Bypasses warehouse storage and delivers non-containerized cargo straight to factory gate.'
                  ) : (
                    'Bypasses warehouse storage and delivers selected container(s) straight to factory gate.'
                  )}
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  <div>
                    <Label htmlFor="directDate" className="text-xs">Factory Delivery Date *</Label>
                    <Input
                      id="directDate"
                      type="date"
                      className="h-8 text-xs"
                      value={directDate}
                      disabled={isFrozen || !isBoeFinalized || submitting}
                      onChange={(e) => setDirectDate(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="directVehicle" className="text-xs">Trailer / Vehicle No</Label>
                    <Input
                      id="directVehicle"
                      placeholder="e.g. KA-01-AB-1234"
                      className="h-8 text-xs font-mono"
                      value={directVehicle}
                      onChange={(e) => setDirectVehicle(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="directTransporter" className="text-xs">Transporter Name</Label>
                    <Input
                      id="directTransporter"
                      placeholder="e.g. Safe Logistics"
                      className="h-8 text-xs"
                      value={directTransporter}
                      onChange={(e) => setDirectTransporter(e.target.value)}
                    />
                  </div>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <Label htmlFor="directLR" className="text-xs">LR / Bilty Number</Label>
                    <Input
                      id="directLR"
                      placeholder="e.g. LR-90812"
                      className="h-8 text-xs"
                      value={directLR}
                      onChange={(e) => setDirectLR(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="directRemarks" className="text-xs">Remarks</Label>
                    <Input
                      id="directRemarks"
                      placeholder="e.g. Direct delivery container 1"
                      className="h-8 text-xs"
                      value={directRemarks}
                      onChange={(e) => setDirectRemarks(e.target.value)}
                    />
                  </div>
                </div>

                <div className="flex items-center space-x-2 pt-2 border-t border-border">
                  <input
                    type="checkbox"
                    id="freezeAfterDelivery"
                    checked={freezeAfterDelivery}
                    onChange={(e) => setFreezeAfterDelivery(e.target.checked)}
                    className="rounded border-border"
                  />
                  <Label htmlFor="freezeAfterDelivery" className="text-xs font-normal cursor-pointer flex items-center gap-1.5 text-muted-foreground hover:text-foreground">
                    <Lock className="h-3.5 w-3.5 text-amber-600" />
                    <span>Freeze shipment once delivery is completed (commercial lock to prevent further edits)</span>
                  </Label>
                </div>
              </TabsContent>

              {/* Mode 2: Move to Warehouse */}
              <TabsContent value="to-wh" className="space-y-3 mt-0">
                <div className="p-2.5 rounded bg-purple-50/50 dark:bg-purple-950/20 border border-purple-200 dark:border-purple-900/40 text-xs text-purple-800 dark:text-purple-300">
                  Moves container(s) to a buffer or 3PL warehouse to avoid container detention charges. Begins tracking storage dwell days.
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-4 gap-3">
                  <div>
                    <Label htmlFor="whNameInput" className="text-xs">Warehouse Facility Name *</Label>
                    <Input
                      id="whNameInput"
                      placeholder="e.g. Central Bonded CFS / 3PL Warehouse A"
                      className="h-8 text-xs"
                      value={whName}
                      onChange={(e) => setWhName(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="whInDate" className="text-xs">Gate-In Date *</Label>
                    <Input
                      id="whInDate"
                      type="date"
                      className="h-8 text-xs"
                      value={whInDate}
                      onChange={(e) => setWhInDate(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="whVehicle" className="text-xs">Shuttle Vehicle No</Label>
                    <Input
                      id="whVehicle"
                      placeholder="e.g. MH-04-WH-8888"
                      className="h-8 text-xs font-mono"
                      value={whVehicle}
                      onChange={(e) => setWhVehicle(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="whTransporter" className="text-xs">Transporter</Label>
                    <Input
                      id="whTransporter"
                      placeholder="e.g. CFS Shuttle"
                      className="h-8 text-xs"
                      value={whTransporter}
                      onChange={(e) => setWhTransporter(e.target.value)}
                    />
                  </div>
                </div>
                <div>
                  <Label htmlFor="whRemarks" className="text-xs">Storage Notes</Label>
                  <Input
                    id="whRemarks"
                    placeholder="e.g. Stored due to plant unloading bay congestion"
                    className="h-8 text-xs"
                    value={whRemarks}
                    onChange={(e) => setWhRemarks(e.target.value)}
                  />
                </div>
              </TabsContent>

              {/* Mode 3: Warehouse Dispatch */}
              <TabsContent value="from-wh" className="space-y-3 mt-0">
                {!isBoeFinalized && (
                  <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
                    <AlertCircle className="h-4 w-4 shrink-0 mt-0.5" />
                    <span>
                      <strong>BOE Not Finalized:</strong> Finalize the BOE (Final Copy / OOC or reconcile BOE Entry) before dispatching cargo from warehouse with a delivery date.
                    </span>
                  </div>
                )}
                <div className="p-2.5 rounded bg-blue-50/50 dark:bg-blue-950/20 border border-blue-200 dark:border-blue-900/40 text-xs text-blue-800 dark:text-blue-300">
                  Dispatches container(s) from warehouse to factory. Finalizes warehouse storage dwell days and calculates billable days.
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-4 gap-3">
                  <div>
                    <Label htmlFor="whOutDate" className="text-xs">Warehouse Gate-Out Date *</Label>
                    <Input
                      id="whOutDate"
                      type="date"
                      className="h-8 text-xs"
                      value={whOutDate}
                      disabled={isFrozen || !isBoeFinalized || submitting}
                      onChange={(e) => {
                        setWhOutDate(e.target.value);
                        if (!whDeliveryDate) setWhDeliveryDate(e.target.value);
                      }}
                    />
                  </div>
                  <div>
                    <Label htmlFor="whDeliveryDate" className="text-xs">Factory Gate Delivery Date</Label>
                    <Input
                      id="whDeliveryDate"
                      type="date"
                      className="h-8 text-xs"
                      value={whDeliveryDate}
                      disabled={isFrozen || !isBoeFinalized || submitting}
                      onChange={(e) => setWhDeliveryDate(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="whOutVehicle" className="text-xs">Dispatch Truck / Trailer No</Label>
                    <Input
                      id="whOutVehicle"
                      placeholder="e.g. DL-01-TR-5555"
                      className="h-8 text-xs font-mono"
                      value={whOutVehicle}
                      onChange={(e) => setWhOutVehicle(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="whOutTransporter" className="text-xs">Transporter</Label>
                    <Input
                      id="whOutTransporter"
                      placeholder="e.g. Main Transport"
                      className="h-8 text-xs"
                      value={whOutTransporter}
                      onChange={(e) => setWhOutTransporter(e.target.value)}
                    />
                  </div>
                </div>
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <Label htmlFor="whOutLR" className="text-xs">Gate Pass / LR No</Label>
                    <Input
                      id="whOutLR"
                      placeholder="e.g. GP-88219"
                      className="h-8 text-xs"
                      value={whOutLR}
                      onChange={(e) => setWhOutLR(e.target.value)}
                    />
                  </div>
                  <div>
                    <Label htmlFor="whOutRemarks" className="text-xs">Dispatch Notes</Label>
                    <Input
                      id="whOutRemarks"
                      placeholder="e.g. Stage 2 delivery from warehouse"
                      className="h-8 text-xs"
                      value={whOutRemarks}
                      onChange={(e) => setWhOutRemarks(e.target.value)}
                    />
                  </div>
                </div>
              </TabsContent>
            </Tabs>
          </div>
        </div>

        <DialogFooter className="flex items-center justify-between sm:justify-between border-t border-border pt-3">
          <div className="text-xs text-muted-foreground">
            {isFrozen ? (
              <span className="flex items-center gap-1 font-medium text-amber-600 dark:text-amber-400">
                <Lock className="h-3.5 w-3.5" />
                Shipment is frozen (locked). Click &quot;Unfreeze&quot; above to modify delivery.
              </span>
            ) : deliveryLockedByBoe ? (
              <span className="flex items-center gap-1 font-medium text-amber-600 dark:text-amber-400">
                <AlertCircle className="h-3.5 w-3.5" />
                Finalize BOE before recording or updating delivery date
              </span>
            ) : isNonContainerized ? (
              <span className="flex items-center gap-1 font-medium text-emerald-700 dark:text-emerald-400">
                <CheckCircle2 className="h-3.5 w-3.5" />
                {isAirShipment ? 'Air Shipment' : 'Non-containerized cargo'}: Ready to record factory delivery
              </span>
            ) : selectedIds.length === 0 ? (
              <span className="flex items-center gap-1 text-amber-600 dark:text-amber-400">
                <AlertCircle className="h-3.5 w-3.5" />
                Select at least 1 container above to apply action
              </span>
            ) : (
              <span className="font-medium text-foreground">
                Ready to update {selectedIds.length} container(s)
              </span>
            )}
          </div>
          <div className="flex gap-2">
            <Button variant="outline" size="sm" onClick={() => onOpenChange(false)}>
              Close
            </Button>
            <Button
              size="sm"
              disabled={isFrozen || deliveryLockedByBoe || submitting || resetting || (isNonContainerized ? !directDate : selectedIds.length === 0)}
              onClick={() => void handleExecuteAction()}
            >
              {submitting
                ? 'Updating...'
                : isNonContainerized
                ? 'Confirm Direct Delivery'
                : `Confirm ${actionTab === 'direct' ? 'Direct Delivery' : actionTab === 'to-wh' ? 'Move to Warehouse' : 'Dispatch & Deliver'}`}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
