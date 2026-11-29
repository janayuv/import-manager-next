import * as React from 'react';
import { Link } from 'react-router-dom';
import {
  ExternalLink,
  FileText,
  Info,
  Package,
  Plus,
  Save,
  Ship,
  Sparkles,
  Trash2,
} from 'lucide-react';
import { toast } from 'sonner';
import { AIInvoiceExtractDialog } from '@/components/ai/AIInvoiceExtractDialog';
import type { AIExtractedInvoiceResult } from '@/services/ai-service';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { WizardSelect as NativeSelect } from '@/components/shipment-wizard/WizardSelect';
import {
  optionsService,
  supplierService,
  type LookupOption,
  type Supplier,
} from '@/services/master-service';
import {
  shipmentWizardService,
  type ShipmentContainerInput,
  type ShipmentWizardState,
} from '@/services/shipment-wizard-service';

const DEFAULT_CURRENCIES: LookupOption[] = [
  { value: 'USD', label: 'US Dollar (USD)' },
  { value: 'EUR', label: 'Euro (EUR)' },
  { value: 'INR', label: 'Indian Rupee (INR)' },
  { value: 'GBP', label: 'British Pound (GBP)' },
  { value: 'JPY', label: 'Japanese Yen (JPY)' },
  { value: 'CNY', label: 'Chinese Yuan (CNY)' },
  { value: 'KRW', label: 'South Korean Won (KRW)' },
  { value: 'SGD', label: 'Singapore Dollar (SGD)' },
  { value: 'AED', label: 'UAE Dirham (AED)' },
];

const DEFAULT_INCOTERMS: LookupOption[] = [
  { value: 'CIF', label: 'CIF' },
  { value: 'FOB', label: 'FOB' },
  { value: 'CFR', label: 'CFR' },
  { value: 'EXW', label: 'EXW' },
  { value: 'DAP', label: 'DAP' },
  { value: 'DDP', label: 'DDP' },
  { value: 'FCA', label: 'FCA' },
  { value: 'CPT', label: 'CPT' },
  { value: 'CIP', label: 'CIP' },
];

const DEFAULT_CATEGORIES: LookupOption[] = [
  { value: 'General', label: 'General' },
  { value: 'Raw Materials', label: 'Raw Materials' },
  { value: 'Capital Goods', label: 'Capital Goods' },
  { value: 'Spares & Components', label: 'Spares & Components' },
  { value: 'Consumables', label: 'Consumables' },
  { value: 'Electronics', label: 'Electronics' },
  { value: 'Machinery', label: 'Machinery' },
];

const DEFAULT_MODES: LookupOption[] = [
  { value: 'Sea', label: 'Sea Freight' },
  { value: 'Air', label: 'Air Freight' },
  { value: 'Road', label: 'Road Transport' },
  { value: 'Rail', label: 'Rail Freight' },
  { value: 'Courier', label: 'Express Courier' },
];

const DEFAULT_TYPES: LookupOption[] = [
  { value: 'FCL', label: 'Full Container Load (FCL)' },
  { value: 'LCL', label: 'Less than Container Load (LCL)' },
  { value: 'Air Cargo', label: 'Air Cargo' },
  { value: 'Courier', label: 'Courier Parcel' },
  { value: 'Breakbulk', label: 'Breakbulk' },
];

const CONTAINER_SIZES = ['20FT', '40FT', '40FT_HC', '45FT', 'LCL', 'AIR'];

function mergeSelectedOption(options: LookupOption[], currentValue: string): LookupOption[] {
  const clean = currentValue.trim();
  if (!clean) return options;
  if (options.some((o) => o.value.toLowerCase() === clean.toLowerCase())) {
    return options;
  }
  return [{ value: clean, label: clean }, ...options];
}

function formatCurrencyValue(currency: string, value: number): string {
  const cur = (currency || 'USD').trim();
  return `${cur} ${Number(value || 0).toLocaleString('en-IN', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

export interface StepReceivedInvoicePanelProps {
  state: ShipmentWizardState | null;
  canWrite: boolean;
  onStateUpdated: (next: ShipmentWizardState) => void;
  onShipmentCreated: (created: ShipmentWizardState) => void;
  onCancelNew?: () => void;
}

/**
 * Milestone 1 panel: Supplier Invoice Header create/update, Commercial Invoice lines summary,
 * and informational-only Supplier Payment reference (excluded from Freeze checks).
 */
export function StepReceivedInvoicePanel({
  state,
  canWrite,
  onStateUpdated,
  onShipmentCreated,
  onCancelNew,
}: StepReceivedInvoicePanelProps) {
  const [suppliers, setSuppliers] = React.useState<Supplier[]>([]);
  const [opts, setOpts] = React.useState<Record<string, LookupOption[]>>({});

  const [supplierId, setSupplierId] = React.useState('');
  const [invoiceNumber, setInvoiceNumber] = React.useState('');
  const [invoiceDate, setInvoiceDate] = React.useState(new Date().toISOString().slice(0, 10));
  const [invoiceValue, setInvoiceValue] = React.useState('0');
  const [invoiceCurrency, setInvoiceCurrency] = React.useState('USD');
  const [incoterm, setIncoterm] = React.useState('CIF');
  const [goodsCategory, setGoodsCategory] = React.useState('General');
  const [saving, setSaving] = React.useState(false);
  const [aiExtractOpen, setAiExtractOpen] = React.useState(false);
  const isCreatingRef = React.useRef(!state);
  isCreatingRef.current = !state;
  const suppliersRef = React.useRef<Supplier[]>([]);

  React.useEffect(() => {
    let active = true;
    void Promise.all([
      supplierService
        .list({ search: '', status: 'active', sortBy: 'supplierName', sortDir: 'asc', page: 1, pageSize: 500 })
        .catch(() => ({ items: [] as Supplier[], totalCount: 0, page: 1, pageSize: 500 })),
      optionsService.listAll().catch(() => ({} as Record<string, LookupOption[]>)),
    ]).then(([supRes, optRes]) => {
      if (!active) return;
      const supItems = supRes.items ?? [];
      suppliersRef.current = supItems;
      setSuppliers(supItems);
      setOpts(optRes ?? {});
      if (isCreatingRef.current && supItems.length > 0) {
        setSupplierId((prev) => prev || supItems[0]!.id);
      }
    });
    return () => {
      active = false;
    };
  }, []);

  React.useEffect(() => {
    if (!state) {
      setSupplierId(suppliersRef.current[0]?.id ?? '');
      setInvoiceNumber('');
      setInvoiceDate(new Date().toISOString().slice(0, 10));
      setInvoiceValue('0');
      setInvoiceCurrency('USD');
      setIncoterm('CIF');
      setGoodsCategory('General');
      return;
    }
    const sh = state.shipment;
    setSupplierId(sh.supplierId || '');
    setInvoiceNumber(sh.invoiceNumber || '');
    setInvoiceDate(sh.invoiceDate || new Date().toISOString().slice(0, 10));
    setInvoiceValue(String(sh.invoiceValue ?? 0));
    setInvoiceCurrency(sh.invoiceCurrency || 'USD');
    setIncoterm(sh.incoterm || 'CIF');
    setGoodsCategory(sh.goodsCategory || 'General');
  }, [
    state?.shipment.id,
    state?.shipment.supplierId,
    state?.shipment.invoiceNumber,
    state?.shipment.invoiceDate,
    state?.shipment.invoiceValue,
    state?.shipment.invoiceCurrency,
    state?.shipment.incoterm,
    state?.shipment.goodsCategory,
  ]);

  const currencyOptions = React.useMemo(
    () =>
      mergeSelectedOption(
        opts.currencies?.length ? opts.currencies : DEFAULT_CURRENCIES,
        invoiceCurrency,
      ),
    [opts.currencies, invoiceCurrency],
  );
  const incotermOptions = React.useMemo(
    () =>
      mergeSelectedOption(
        opts.incoterms?.length ? opts.incoterms : DEFAULT_INCOTERMS,
        incoterm,
      ),
    [opts.incoterms, incoterm],
  );
  const categoryOptions = React.useMemo(
    () =>
      mergeSelectedOption(
        opts.categories?.length ? opts.categories : DEFAULT_CATEGORIES,
        goodsCategory,
      ),
    [opts.categories, goodsCategory],
  );

  const supplierOptions = React.useMemo(() => {
    const list = [...suppliers];
    if (supplierId && !list.some((s) => s.id === supplierId)) {
      list.unshift({
        id: supplierId,
        supplierName: state?.shipment.supplierName || supplierId,
      } as Supplier);
    }
    return list;
  }, [suppliers, supplierId, state?.shipment.supplierName]);

  const isCreating = !state;
  const isReadOnly = !canWrite || Boolean(state?.shipment.isFrozen);

  const handleApplyExtractedInvoice = (extracted: AIExtractedInvoiceResult) => {
    if (extracted.supplierName) {
      const needle = extracted.supplierName.trim().toLowerCase();
      const matched = suppliers.find((s) => {
        const name = s.supplierName.toLowerCase();
        return name === needle || name.includes(needle) || needle.includes(name);
      });
      if (matched) {
        setSupplierId(matched.id);
      }
    }
    if (extracted.invoiceNumber) setInvoiceNumber(extracted.invoiceNumber);
    if (extracted.invoiceDate) setInvoiceDate(extracted.invoiceDate);
    if (extracted.totalValue > 0) setInvoiceValue(String(extracted.totalValue));
    if (extracted.currency) setInvoiceCurrency(extracted.currency);
    if (extracted.incoterm) setIncoterm(extracted.incoterm);
    toast.success('Applied AI-extracted fields to invoice header — verify before saving');
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!supplierId.trim()) {
      toast.error('Please select a supplier.');
      return;
    }
    if (!invoiceNumber.trim()) {
      toast.error('Invoice number is required.');
      return;
    }
    if (!invoiceDate.trim()) {
      toast.error('Invoice date is required.');
      return;
    }
    const parsedVal = Number.parseFloat(invoiceValue);
    if (!Number.isFinite(parsedVal) || parsedVal < 0) {
      toast.error('Invoice value must be zero or positive.');
      return;
    }

    setSaving(true);
    try {
      const next = await shipmentWizardService.saveStepInvoiceHeader({
        shipmentId: state?.shipment.id || '',
        supplierId: supplierId.trim(),
        invoiceNumber: invoiceNumber.trim(),
        invoiceDate: invoiceDate.trim(),
        goodsCategory: goodsCategory.trim() || 'General',
        invoiceValue: parsedVal,
        invoiceCurrency: invoiceCurrency.trim() || 'USD',
        incoterm: incoterm.trim() || 'CIF',
      });
      if (isCreating) {
        toast.success(`Created shipment ${next.shipment.id}`);
        onShipmentCreated(next);
      } else {
        toast.success('Updated shipment invoice header');
        onStateUpdated(next);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const finalizedCount = (state?.invoices ?? []).filter(
    (inv) => inv.status.toLowerCase() === 'finalized',
  ).length;

  return (
    <div className="space-y-4" data-step-slot="received_invoice">
      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="text-base">
                {isCreating
                  ? '1. Received Invoice — New Shipment'
                  : 'Supplier Invoice Header'}
              </CardTitle>
              <CardDescription>
                {isCreating
                  ? 'Start a new clearance workflow by registering the supplier invoice header.'
                  : 'Canonical shipment header synced with Shipments and Landed Cost.'}
              </CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {!isReadOnly && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => setAiExtractOpen(true)}
                >
                  <Sparkles className="h-3.5 w-3.5" />
                  <span>AI Extract Invoice</span>
                </Button>
              )}
              {isCreating && onCancelNew && (
                <Button type="button" size="sm" variant="ghost" onClick={onCancelNew}>
                  Cancel
                </Button>
              )}
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <form onSubmit={(e) => void handleSubmit(e)} className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div className="space-y-1 sm:col-span-2">
              <Label htmlFor="wiz-supplierId">Supplier *</Label>
              <NativeSelect
                id="wiz-supplierId"
                value={supplierId}
                disabled={isReadOnly || saving}
                onChange={(e) => setSupplierId(e.target.value)}
              >
                <option value="">Select supplier...</option>
                {supplierOptions.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.supplierName}
                  </option>
                ))}
              </NativeSelect>
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-invoiceNumber">Invoice Number *</Label>
              <Input
                id="wiz-invoiceNumber"
                value={invoiceNumber}
                disabled={isReadOnly || saving}
                onChange={(e) => setInvoiceNumber(e.target.value)}
                placeholder="e.g. INV-2026-001"
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-invoiceDate">Invoice Date *</Label>
              <Input
                id="wiz-invoiceDate"
                type="date"
                value={invoiceDate}
                disabled={isReadOnly || saving}
                onChange={(e) => setInvoiceDate(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-invoiceValue">Invoice Value</Label>
              <Input
                id="wiz-invoiceValue"
                type="number"
                min="0"
                step="0.01"
                value={invoiceValue}
                disabled={isReadOnly || saving}
                onChange={(e) => setInvoiceValue(e.target.value)}
              />
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-invoiceCurrency">Currency</Label>
              <NativeSelect
                id="wiz-invoiceCurrency"
                value={invoiceCurrency}
                disabled={isReadOnly || saving}
                onChange={(e) => setInvoiceCurrency(e.target.value)}
              >
                {currencyOptions.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </NativeSelect>
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-incoterm">Incoterm</Label>
              <NativeSelect
                id="wiz-incoterm"
                value={incoterm}
                disabled={isReadOnly || saving}
                onChange={(e) => setIncoterm(e.target.value)}
              >
                {incotermOptions.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </NativeSelect>
            </div>

            <div className="space-y-1">
              <Label htmlFor="wiz-goodsCategory">Goods Category</Label>
              <NativeSelect
                id="wiz-goodsCategory"
                value={goodsCategory}
                disabled={isReadOnly || saving}
                onChange={(e) => setGoodsCategory(e.target.value)}
              >
                {categoryOptions.map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </NativeSelect>
            </div>

            <div className="flex justify-end sm:col-span-2 lg:col-span-4 pt-1">
              <Button type="submit" size="sm" disabled={isReadOnly || saving}>
                <Save className="h-3.5 w-3.5" />
                <span>
                  {saving
                    ? 'Saving...'
                    : isCreating
                      ? 'Create Shipment'
                      : 'Save Invoice Header'}
                </span>
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      {state && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <Card>
            <CardHeader className="pb-2">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <CardTitle className="flex items-center gap-1.5 text-sm">
                    <FileText className="h-4 w-4 text-primary" />
                    Commercial Invoice Lines
                  </CardTitle>
                  <CardDescription>
                    {state.invoices.length} linked ({finalizedCount} finalized)
                  </CardDescription>
                </div>
                <Badge variant={finalizedCount > 0 ? 'success' : 'outline'}>
                  {finalizedCount > 0 ? 'Finalized' : state.invoices.length > 0 ? 'Draft' : 'Pending'}
                </Badge>
              </div>
            </CardHeader>
            <CardContent className="space-y-2.5 text-xs">
              {state.invoices.length === 0 ? (
                <p className="text-muted-foreground">
                  No commercial invoice line sheets linked yet. Add SKU quantities &amp; HSN rates in Invoice Wizard.
                </p>
              ) : (
                <ul className="space-y-1.5">
                  {state.invoices.map((inv) => (
                    <li
                      key={inv.id}
                      className="flex items-center justify-between rounded border border-border px-2.5 py-1.5"
                    >
                      <div>
                        <span className="font-mono font-semibold">{inv.id}</span>
                        <span className="ml-1.5 text-muted-foreground">
                          ({inv.lineCount} lines • {formatCurrencyValue(state.shipment.invoiceCurrency, inv.computedTotal)})
                        </span>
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
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>Open Commercial Invoice Wizard</span>
                </Link>
              </Button>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className="pb-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <CardTitle className="flex items-center gap-1.5 text-sm">
                  <Info className="h-4 w-4 text-muted-foreground" />
                  Supplier Payment (Informational)
                </CardTitle>
                <Badge variant="outline" className="text-[10px]">
                  Not required for Freeze
                </Badge>
              </div>
              <CardDescription>
                Read-only allocation reference from Payments &amp; Annexures. Excluded from Step 7 Freeze warnings.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-2 text-xs">
              <div className="grid grid-cols-2 gap-2 rounded border border-border bg-muted/25 p-2.5">
                <div>
                  <span className="block text-muted-foreground">Paid</span>
                  <span className="font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                    {formatCurrencyValue(state.shipment.invoiceCurrency, state.supplierPaymentPaid)}
                  </span>
                </div>
                <div>
                  <span className="block text-muted-foreground">Pending</span>
                  <span className="font-mono font-semibold">
                    {formatCurrencyValue(state.shipment.invoiceCurrency, state.supplierPaymentPending)}
                  </span>
                </div>
              </div>
              {state.payments.length > 0 && (
                <ul className="space-y-1">
                  {state.payments.map((p) => (
                    <li
                      key={p.allocationId}
                      className="flex items-center justify-between rounded border border-border px-2.5 py-1"
                    >
                      <span className="font-mono">
                        {p.voucherNumber} ({p.paymentDate})
                      </span>
                      <span className="font-mono font-medium">
                        {formatCurrencyValue(p.currency, p.netPaidAmount)} • {p.paymentStatus}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
              <Button size="sm" variant="outline" asChild className="w-full">
                <Link to="/payments">
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>View Payments &amp; Annexures</span>
                </Link>
              </Button>
            </CardContent>
          </Card>
        </div>
      )}

      <AIInvoiceExtractDialog
        open={aiExtractOpen}
        onOpenChange={setAiExtractOpen}
        onApplyExtracted={handleApplyExtractedInvoice}
      />
    </div>
  );
}

interface ContainerDraftRow {
  key: string;
  id: string;
  containerNumber: string;
  containerSizeType: string;
  sealNumber: string;
  routeType: string;
  freeDaysAllowed: string;
  storageRatePerDay: string;
  deliveryStatus: string;
  remarks: string;
}

export interface StepBlAwbPanelProps {
  state: ShipmentWizardState;
  canWrite: boolean;
  onStateUpdated: (next: ShipmentWizardState) => void;
}

/**
 * Milestone 2 panel: BL/AWB details, forwarder, vessel, transit dates, and container rows manager.
 */
export function StepBlAwbPanel({
  state,
  canWrite,
  onStateUpdated,
}: StepBlAwbPanelProps) {
  const [opts, setOpts] = React.useState<Record<string, LookupOption[]>>({});
  const [shipmentMode, setShipmentMode] = React.useState('Sea');
  const [shipmentType, setShipmentType] = React.useState('FCL');
  const [blAwbNumber, setBlAwbNumber] = React.useState('');
  const [blAwbDate, setBlAwbDate] = React.useState('');
  const [forwarderName, setForwarderName] = React.useState('');
  const [vesselName, setVesselName] = React.useState('');
  const [grossWeightKg, setGrossWeightKg] = React.useState('0');
  const [etd, setEtd] = React.useState('');
  const [eta, setEta] = React.useState('');
  const [containers, setContainers] = React.useState<ContainerDraftRow[]>([]);
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => {
    let active = true;
    void optionsService
      .listAll()
      .then((res) => {
        if (active) setOpts(res ?? {});
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);

  React.useEffect(() => {
    const sh = state.shipment;
    setShipmentMode(sh.shipmentMode || 'Sea');
    setShipmentType(sh.shipmentType || 'FCL');
    setBlAwbNumber(sh.blAwbNumber || '');
    setBlAwbDate(sh.blAwbDate || '');
    setForwarderName(sh.forwarderName || '');
    setVesselName(sh.vesselName || '');
    setGrossWeightKg(String(sh.grossWeightKg ?? 0));
    setEtd(sh.etd || sh.plannedEtd || '');
    setEta(sh.eta || sh.plannedEta || '');
    setContainers(
      (state.containers ?? []).map((c) => ({
        key: c.id,
        id: c.id,
        containerNumber: c.containerNumber,
        containerSizeType: c.containerSizeType || '40FT',
        sealNumber: c.sealNumber || '',
        routeType: c.routeType || 'DIRECT',
        freeDaysAllowed: String(c.freeDaysAllowed ?? 0),
        storageRatePerDay: String(c.storageRatePerDay ?? 0),
        deliveryStatus: c.deliveryStatus || 'PENDING',
        remarks: c.remarks || '',
      })),
    );
  }, [state]);

  const modeOptions = React.useMemo(
    () => mergeSelectedOption(opts.shipment_modes?.length ? opts.shipment_modes : DEFAULT_MODES, shipmentMode),
    [opts.shipment_modes, shipmentMode],
  );
  const typeOptions = React.useMemo(
    () => mergeSelectedOption(opts.shipment_types?.length ? opts.shipment_types : DEFAULT_TYPES, shipmentType),
    [opts.shipment_types, shipmentType],
  );

  const isReadOnly = !canWrite || state.shipment.isFrozen;

  const addContainerRow = () => {
    setContainers((prev) => [
      ...prev,
      {
        key: `new-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
        id: '',
        containerNumber: '',
        containerSizeType: shipmentMode.toLowerCase() === 'air' ? 'AIR' : '40FT',
        sealNumber: '',
        routeType: 'DIRECT',
        freeDaysAllowed: '3',
        storageRatePerDay: '500',
        deliveryStatus: 'PENDING',
        remarks: '',
      },
    ]);
  };

  const updateContainer = (idx: number, patch: Partial<ContainerDraftRow>) => {
    setContainers((prev) => prev.map((row, i) => (i === idx ? { ...row, ...patch } : row)));
  };

  const removeUnsavedContainer = (idx: number) => {
    setContainers((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const weight = Number.parseFloat(grossWeightKg) || 0;
    if (weight < 0) {
      toast.error('Gross weight cannot be negative.');
      return;
    }

    const containerInputs: ShipmentContainerInput[] = containers
      .filter((c) => c.containerNumber.trim() !== '')
      .map((c) => ({
        id: c.id || undefined,
        shipmentId: state.shipment.id,
        containerNumber: c.containerNumber.trim().toUpperCase(),
        containerSizeType: c.containerSizeType || '40FT',
        sealNumber: c.sealNumber.trim(),
        routeType: c.routeType || 'DIRECT',
        warehouseName: '',
        gateInDate: '',
        gateOutDate: '',
        freeDaysAllowed: Number.parseInt(c.freeDaysAllowed, 10) || 0,
        storageRatePerDay: Number.parseFloat(c.storageRatePerDay) || 0,
        portDemurrageFreeDays: 0,
        portDemurrageRatePerDay: 0,
        portDemurrageAmount: 0,
        cfsGroundRentFreeDays: 0,
        cfsGroundRentRatePerDay: 0,
        cfsGroundRentAmount: 0,
        shippingLineDetentionFreeDays: 0,
        shippingLineDetentionRatePerDay: 0,
        shippingLineDetentionAmount: 0,
        warehouseStorageDays: 0,
        warehouseStorageRatePerDay: Number.parseFloat(c.storageRatePerDay) || 0,
        warehouseStorageAmount: 0,
        deliveryStatus: c.deliveryStatus || 'PENDING',
        dateOfDelivery: '',
        transporterName: '',
        vehicleNumber: '',
        lrNumber: '',
        emptyReturnDate: '',
        remarks: c.remarks.trim(),
      }));

    const summaryStr = containerInputs.map((c) => c.containerNumber).join(', ');

    setSaving(true);
    try {
      const updated = await shipmentWizardService.saveStepBLAWB({
        shipmentId: state.shipment.id,
        shipmentMode,
        shipmentType,
        blAwbNumber: blAwbNumber.trim(),
        blAwbDate: blAwbDate.trim(),
        forwarderName: forwarderName.trim(),
        vesselName: vesselName.trim(),
        containerNumber: summaryStr || state.shipment.containerNumber || '',
        grossWeightKg: weight,
        etd: etd.trim(),
        eta: eta.trim(),
        containers: containerInputs,
      });
      toast.success('Saved BL / AWB details and container list');
      onStateUpdated(updated);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4" data-step-slot="bl_awb">
      <Card>
        <CardHeader className="pb-3">
          <CardTitle className="flex items-center gap-2 text-base">
            <Ship className="h-4 w-4 text-primary" />
            BL / AWB &amp; Transit Details
          </CardTitle>
          <CardDescription>
            Synced directly with Transit Tracker and shipment container records.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <div className="space-y-1">
            <Label htmlFor="wiz-bl-mode">Shipment Mode</Label>
            <NativeSelect
              id="wiz-bl-mode"
              value={shipmentMode}
              disabled={isReadOnly || saving}
              onChange={(e) => setShipmentMode(e.target.value)}
            >
              {modeOptions.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </NativeSelect>
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-type">Shipment Type</Label>
            <NativeSelect
              id="wiz-bl-type"
              value={shipmentType}
              disabled={isReadOnly || saving}
              onChange={(e) => setShipmentType(e.target.value)}
            >
              {typeOptions.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </NativeSelect>
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-number">BL / AWB Number</Label>
            <Input
              id="wiz-bl-number"
              value={blAwbNumber}
              disabled={isReadOnly || saving}
              onChange={(e) => setBlAwbNumber(e.target.value)}
              placeholder="HBL / MBL / AWB number"
            />
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-date">BL / AWB Date</Label>
            <Input
              id="wiz-bl-date"
              type="date"
              value={blAwbDate}
              disabled={isReadOnly || saving}
              onChange={(e) => setBlAwbDate(e.target.value)}
            />
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-forwarder">Forwarder Name</Label>
            <Input
              id="wiz-bl-forwarder"
              value={forwarderName}
              disabled={isReadOnly || saving}
              onChange={(e) => setForwarderName(e.target.value)}
              placeholder="e.g. DHL Global Forwarding"
            />
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-vessel">Vessel / Flight Name</Label>
            <Input
              id="wiz-bl-vessel"
              value={vesselName}
              disabled={isReadOnly || saving}
              onChange={(e) => setVesselName(e.target.value)}
              placeholder="e.g. MV Maersk Horizon"
            />
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-weight">Gross Weight (kg)</Label>
            <Input
              id="wiz-bl-weight"
              type="number"
              min="0"
              step="0.01"
              value={grossWeightKg}
              disabled={isReadOnly || saving}
              onChange={(e) => setGrossWeightKg(e.target.value)}
            />
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-etd">ETD</Label>
            <Input
              id="wiz-bl-etd"
              type="date"
              value={etd}
              disabled={isReadOnly || saving}
              onChange={(e) => setEtd(e.target.value)}
            />
          </div>

          <div className="space-y-1">
            <Label htmlFor="wiz-bl-eta">ETA</Label>
            <Input
              id="wiz-bl-eta"
              type="date"
              value={eta}
              disabled={isReadOnly || saving}
              onChange={(e) => setEta(e.target.value)}
            />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-sm">
                <Package className="h-4 w-4 text-primary" />
                Container Registry ({containers.length})
              </CardTitle>
              <CardDescription>
                Upsert containers cleanly without erasing warehouse or delivery movement history.
              </CardDescription>
            </div>
            {!isReadOnly && (
              <Button type="button" size="sm" variant="outline" onClick={addContainerRow}>
                <Plus className="h-3.5 w-3.5" />
                <span>+ Add Container</span>
              </Button>
            )}
          </div>
        </CardHeader>
        <CardContent className="space-y-3">
          {containers.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              No container rows added yet. For LCL or Air cargo without container IDs, you can leave this empty.
            </p>
          ) : (
            <div className="space-y-2">
              {containers.map((row, idx) => (
                <div
                  key={row.key}
                  className="grid grid-cols-1 gap-2 rounded-md border border-border bg-muted/20 p-2.5 sm:grid-cols-6 items-end"
                >
                  <div className="space-y-1 sm:col-span-2">
                    <Label htmlFor={`wiz-cont-num-${idx}`} className="text-xs">
                      Container Number {idx + 1}
                    </Label>
                    <Input
                      id={`wiz-cont-num-${idx}`}
                      aria-label={`Container Number ${idx + 1}`}
                      value={row.containerNumber}
                      disabled={isReadOnly || saving}
                      onChange={(e) => updateContainer(idx, { containerNumber: e.target.value })}
                      placeholder="e.g. MSCU1234567"
                      className="h-8 text-xs font-mono"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`wiz-cont-size-${idx}`} className="text-xs">
                      Size / Type
                    </Label>
                    <NativeSelect
                      id={`wiz-cont-size-${idx}`}
                      value={row.containerSizeType}
                      disabled={isReadOnly || saving}
                      onChange={(e) => updateContainer(idx, { containerSizeType: e.target.value })}
                      className="h-8 text-xs"
                    >
                      {CONTAINER_SIZES.map((sz) => (
                        <option key={sz} value={sz}>
                          {sz}
                        </option>
                      ))}
                    </NativeSelect>
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`wiz-cont-seal-${idx}`} className="text-xs">
                      Seal No
                    </Label>
                    <Input
                      id={`wiz-cont-seal-${idx}`}
                      value={row.sealNumber}
                      disabled={isReadOnly || saving}
                      onChange={(e) => updateContainer(idx, { sealNumber: e.target.value })}
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`wiz-cont-free-${idx}`} className="text-xs">
                      Free Days
                    </Label>
                    <Input
                      id={`wiz-cont-free-${idx}`}
                      type="number"
                      min="0"
                      value={row.freeDaysAllowed}
                      disabled={isReadOnly || saving}
                      onChange={(e) => updateContainer(idx, { freeDaysAllowed: e.target.value })}
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="flex items-center justify-between gap-2">
                    <Badge variant="outline" className="text-[10px]">
                      {row.deliveryStatus}
                    </Badge>
                    {!row.id && !isReadOnly && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-8 w-8 p-0 text-muted-foreground hover:text-destructive"
                        title="Remove container row"
                        onClick={() => removeUnsavedContainer(idx)}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          )}

          <div className="flex justify-end pt-1">
            <Button type="submit" size="sm" disabled={isReadOnly || saving}>
              <Save className="h-3.5 w-3.5" />
              <span>{saving ? 'Saving...' : 'Save BL / AWB & Containers'}</span>
            </Button>
          </div>
        </CardContent>
      </Card>
    </form>
  );
}
