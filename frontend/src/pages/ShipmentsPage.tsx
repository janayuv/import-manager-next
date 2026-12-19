import * as React from 'react';
import * as AlertDialogPrimitive from '@radix-ui/react-alert-dialog';
import { Link, useSearchParams } from 'react-router-dom';
import { z } from 'zod';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
  type ColumnDef,
} from '@tanstack/react-table';
import {
  AlertTriangle,
  Building2,
  CheckCircle2,
  Eye,
  ListChecks,
  Lock,
  PackageCheck,
  Pencil,
  Plane,
  Plus,
  RotateCcw,
  Search,
  Settings2,
  Shield,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
  Ship,
  Trash2,
  Truck,
  Unlock,
  Upload,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { CsvImportDialog } from '@/components/master/CsvImportDialog';
import { QuickOptionDialog } from '@/components/master/QuickOptionDialog';
import { ShipmentLifecycleStepper } from '@/components/shipment/ShipmentLifecycleStepper';
import { ContainerMovementDialog } from '@/components/shipment/ContainerMovementDialog';
import { ShipmentInsuranceDialog } from '@/components/shipment/ShipmentInsuranceDialog';
import { WarehouseDwellMonitor } from '@/components/shipment/WarehouseDwellMonitor';
import { ShipmentExpenseChecklistCard } from '@/components/expenses/ShipmentExpenseChecklistCard';
import { useAuth } from '@/contexts/AuthContext';
import { useDateFormat, useModuleSettings } from '@/contexts/ThemeContext';
import { useDebounce } from '@/hooks/useDebounce';
import { deriveCargoCategory, normalizeIncoterm } from '@/lib/expense-conditions';
import { formatCurrencyAmount, formatDateSetting } from '@/lib/format';
import {
  insuranceService,
  type ShipmentInsuranceStatusSummary,
} from '@/services/insurance-service';
import {
  optionsService,
  supplierService,
  type LookupOption,
  type Supplier,
} from '@/services/master-service';
import {
  parseFreezeConfirmationError,
  shipmentService,
  type FreezeConfirmationErrorPayload,
  type Shipment,
  type ShipmentContainerInput,
  type ShipmentDetail,
  type ShipmentInput,
} from '@/services/shipment-invoice-service';

const CONTAINER_SIZE_OPTIONS = ['20FT', '40FT', '40FT_HC', '45FT', 'LCL', 'AIR'] as const;
const SELLER_INSURANCE_INCOTERMS = new Set(['CIF', 'CIP', 'DAP', 'DPU', 'DDP']);

function getInsuranceActionMeta(
  sh: Shipment,
  summary?: ShipmentInsuranceStatusSummary,
): { icon: React.ReactNode; title: string } {
  const status = summary?.derivedStatus ?? 'PENDING_DECISION';
  const isBuyerScope = summary
    ? summary.isBuyerScope
    : !SELLER_INSURANCE_INCOTERMS.has((sh.incoterm || '').trim().toUpperCase());

  if (status === 'OVERDUE_POLICY') {
    const days = summary?.daysSinceEmailSent ?? 7;
    return {
      icon: <ShieldAlert className="h-4 w-4 text-destructive animate-pulse" />,
      title: `Insurance Policy Overdue (${days}d) — Click to enter Policy No.`,
    };
  }
  if (status === 'POLICY_RECEIVED') {
    return {
      icon: <ShieldCheck className="h-4 w-4 text-emerald-600" />,
      title: summary?.policyNumber
        ? `Insurance Policy Received (${summary.policyNumber})`
        : 'Insurance Policy Received',
    };
  }
  if (status === 'APPLY_DRAFT' || status === 'EMAIL_SENT_AWAITING_POLICY') {
    return {
      icon: <Shield className="h-4 w-4 text-blue-600" />,
      title:
        status === 'EMAIL_SENT_AWAITING_POLICY'
          ? `Intimation Email Sent (${summary?.daysSinceEmailSent ?? 0}d ago) — Awaiting Policy No.`
          : 'Open Cover Insurance Draft',
    };
  }
  if (status === 'NOT_REQUIRED' || !isBuyerScope) {
    return {
      icon: <ShieldOff className="h-4 w-4 text-muted-foreground" />,
      title:
        status === 'NOT_REQUIRED'
          ? 'Insurance Not Required'
          : `Seller Scope (${sh.incoterm || 'CIF'}) — Insurance Included by Seller`,
    };
  }
  return {
    icon: <Shield className="h-4 w-4 text-amber-600" />,
    title: 'Buyer Scope — Open Cover Insurance Intimation Pending',
  };
}

interface ContainerFormRow {
  id?: string;
  containerNumber: string;
  containerSizeType: string;
  itemsCount?: number;
}

function toShipmentContainerInput(row: ContainerFormRow, shipmentId: string): ShipmentContainerInput {
  return {
    id: row.id || undefined,
    shipmentId,
    containerNumber: row.containerNumber.trim().toUpperCase(),
    containerSizeType: row.containerSizeType || '40FT',
    sealNumber: '',
    routeType: 'DIRECT',
    warehouseName: '',
    gateInDate: '',
    gateOutDate: '',
    freeDaysAllowed: 0,
    storageRatePerDay: 0,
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
    warehouseStorageRatePerDay: 0,
    warehouseStorageAmount: 0,
    deliveryStatus: 'PENDING',
    dateOfDelivery: '',
    transporterName: '',
    vehicleNumber: '',
    lrNumber: '',
    emptyReturnDate: '',
    remarks: '',
  };
}

const shipmentSchema = z.object({
  supplierId: z.string().min(1, 'Supplier is required'),
  invoiceNumber: z.string().trim().min(1, 'Invoice number is required'),
  invoiceDate: z.string().trim().min(1, 'Invoice date is required'),
  goodsCategory: z.string().trim().min(1, 'Category is required'),
  invoiceValue: z.coerce.number().min(0, 'Value cannot be negative'),
  invoiceCurrency: z.string().trim().min(1, 'Currency is required'),
  incoterm: z.string().trim().min(1, 'Incoterm is required'),
  shipmentMode: z.string(),
  shipmentType: z.string(),
  blAwbNumber: z.string(),
  blAwbDate: z.string(),
  vesselName: z.string(),
  containerNumber: z.string(),
  grossWeightKg: z.coerce.number().min(0),
  etd: z.string(),
  eta: z.string(),
  status: z.string().min(1),
  dateOfDelivery: z.string(),
  plannedEtd: z.string().optional(),
  actualEtd: z.string().optional(),
  plannedEta: z.string().optional(),
  revisedEta: z.string().optional(),
  actualEta: z.string().optional(),
  vesselDischargeDate: z.string().optional(),
  customsOocDate: z.string().optional(),
  factoryDeliveryDate: z.string().optional(),
  emptyReturnDate: z.string().optional(),
});

type ShipmentFormValues = z.infer<typeof shipmentSchema>;

const EMPTY_SHIPMENT: ShipmentFormValues = {
  supplierId: '',
  invoiceNumber: '',
  invoiceDate: new Date().toISOString().slice(0, 10),
  goodsCategory: 'General',
  invoiceValue: 0,
  invoiceCurrency: 'USD',
  incoterm: 'CIF',
  shipmentMode: 'Sea',
  shipmentType: 'FCL',
  blAwbNumber: '',
  blAwbDate: '',
  vesselName: '',
  containerNumber: '',
  grossWeightKg: 0,
  etd: '',
  eta: '',
  status: 'docs-rcvd',
  dateOfDelivery: '',
  plannedEtd: '',
  actualEtd: '',
  plannedEta: '',
  revisedEta: '',
  actualEta: '',
  vesselDischargeDate: '',
  customsOocDate: '',
  factoryDeliveryDate: '',
  emptyReturnDate: '',
};

const DEFAULT_STATUSES = [
  'docs-rcvd',
  'in-transit',
  'customs-clearance',
  'ready-dly',
  'in-warehouse',
  'partially-delivered',
  'delivered',
  'cancelled',
  'finalized',
  'closed',
  'completed',
];

function isShipmentBoeFinalized(sh: Shipment | null | undefined): boolean {
  return Boolean(sh?.isBoeFinalized || sh?.customsOocDate?.trim());
}

function hasShipmentDeliveryState(sh: Shipment | null | undefined): boolean {
  if (!sh) return false;
  const st = (sh.status || '').toLowerCase();
  return Boolean(
    sh.dateOfDelivery?.trim() ||
      sh.factoryDeliveryDate?.trim() ||
      st === 'delivered' ||
      st === 'partially-delivered' ||
      st === 'in-warehouse',
  );
}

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
  { value: 'CHF', label: 'Swiss Franc (CHF)' },
];

const DEFAULT_INCOTERMS: LookupOption[] = [
  { value: 'CIF', label: 'Cost, Insurance & Freight (CIF)' },
  { value: 'FOB', label: 'Free On Board (FOB)' },
  { value: 'CFR', label: 'Cost & Freight (CFR)' },
  { value: 'EXW', label: 'Ex Works (EXW)' },
  { value: 'DAP', label: 'Delivered at Place (DAP)' },
  { value: 'DDP', label: 'Delivered Duty Paid (DDP)' },
  { value: 'FCA', label: 'Free Carrier (FCA)' },
  { value: 'CPT', label: 'Carriage Paid To (CPT)' },
  { value: 'CIP', label: 'Carriage & Insurance Paid (CIP)' },
];

const DEFAULT_CATEGORIES: LookupOption[] = [
  { value: 'General', label: 'General' },
  { value: 'Raw Materials', label: 'Raw Materials' },
  { value: 'Capital Goods', label: 'Capital Goods' },
  { value: 'Spares & Components', label: 'Spares & Components' },
  { value: 'Consumables', label: 'Consumables' },
  { value: 'Finished Goods', label: 'Finished Goods' },
  { value: 'Electronics', label: 'Electronics' },
  { value: 'Machinery', label: 'Machinery' },
];

const DEFAULT_SHIPMENT_MODES: LookupOption[] = [
  { value: 'Sea', label: 'Sea Freight' },
  { value: 'Air', label: 'Air Freight' },
  { value: 'Road', label: 'Road Transport' },
  { value: 'Rail', label: 'Rail Freight' },
  { value: 'Courier', label: 'Express Courier' },
];

const DEFAULT_SHIPMENT_TYPES: LookupOption[] = [
  { value: 'FCL', label: 'Full Container Load (FCL)' },
  { value: 'LCL', label: 'Less than Container Load (LCL)' },
  { value: 'Air Cargo', label: 'Air Cargo' },
  { value: 'Courier', label: 'Courier Parcel' },
  { value: 'Breakbulk', label: 'Breakbulk' },
];

export function ShipmentsPage() {
  const { session, hasPermission } = useAuth();
  const canWrite = hasPermission('data.write');
  const canDelete = hasPermission('data.delete');
  const canUnfreeze = hasPermission('role.write') || hasPermission('data.write');

  const { itemsPerPage: pageSize } = useModuleSettings('shipment');
  const dateFormat = useDateFormat('shipment');
  const [searchParams, setSearchParams] = useSearchParams();
  const insuranceFilter = searchParams.get('insuranceFilter') === 'overdue' ? 'overdue' : '';
  const [shipments, setShipments] = React.useState<Shipment[]>([]);
  const [totalCount, setTotalCount] = React.useState(0);
  const [page, setPage] = React.useState(1);
  const [insuranceStatuses, setInsuranceStatuses] = React.useState<
    Record<string, ShipmentInsuranceStatusSummary>
  >({});
  const [overdueInsuranceCount, setOverdueInsuranceCount] = React.useState(0);
  const [insuranceDialogShipmentId, setInsuranceDialogShipmentId] = React.useState<string | null>(
    null,
  );

  React.useEffect(() => {
    setPage(1);
  }, [pageSize]);
  const [search, setSearch] = React.useState('');
  const debouncedSearch = useDebounce(search, 250);
  const [statusFilter, setStatusFilter] = React.useState('all');
  const [loading, setLoading] = React.useState(true);

  const [suppliers, setSuppliers] = React.useState<Supplier[]>([]);
  const [opts, setOpts] = React.useState<Record<string, LookupOption[]>>({});

  const formCardRef = React.useRef<HTMLDivElement | null>(null);
  const dupCheckSeqRef = React.useRef(0);
  const editDetailSeqRef = React.useRef(0);
  const [formOpen, setFormOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<Shipment | null>(null);
  const [containerRows, setContainerRows] = React.useState<ContainerFormRow[]>([]);
  const [containersLoading, setContainersLoading] = React.useState(false);
  const [duplicateShipment, setDuplicateShipment] = React.useState<Shipment | null>(null);
  const [checkingDuplicate, setCheckingDuplicate] = React.useState(false);
  const [detail, setDetail] = React.useState<ShipmentDetail | null>(null);
  const [mainTab, setMainTab] = React.useState<'pipeline' | 'warehouse'>('pipeline');
  const [containerModalShipment, setContainerModalShipment] = React.useState<Shipment | null>(null);
  const [deleteTarget, setDeleteTarget] = React.useState<Shipment | null>(null);
  const [deliveryTarget, setDeliveryTarget] = React.useState<Shipment | null>(null);
  const [deliveryDateInput, setDeliveryDateInput] = React.useState('');
  const [deliverySubmitting, setDeliverySubmitting] = React.useState(false);
  const [deliveryResetting, setDeliveryResetting] = React.useState(false);
  const [importOpen, setImportOpen] = React.useState(false);
  const [optionEditor, setOptionEditor] = React.useState<{ table: string; title: string } | null>(null);
  const [freezeConfirmState, setFreezeConfirmState] = React.useState<{
    shipment: Shipment;
    payload: FreezeConfirmationErrorPayload;
  } | null>(null);
  const [freezeOverrideReason, setFreezeOverrideReason] = React.useState('');
  const [freezeSubmitting, setFreezeSubmitting] = React.useState(false);

  const form = useForm<ShipmentFormValues>({
    resolver: zodResolver(shipmentSchema),
    defaultValues: EMPTY_SHIPMENT,
  });

  const supplierIdValue = form.watch('supplierId');
  const invoiceNumberValue = form.watch('invoiceNumber');
  const debouncedInvoiceNumber = useDebounce(invoiceNumberValue);
  const currencyValue = form.watch('invoiceCurrency');
  const incotermValue = form.watch('incoterm');
  const categoryValue = form.watch('goodsCategory');
  const modeValue = form.watch('shipmentMode');
  const typeValue = form.watch('shipmentType');
  const customsOocDateValue = form.watch('customsOocDate');
  const editBoeFinalized = Boolean(editing?.isBoeFinalized || customsOocDateValue?.trim());

  const currencyOptions = React.useMemo(() => {
    const fromApi = opts['currencies'] && opts['currencies'].length > 0 ? opts['currencies'] : DEFAULT_CURRENCIES;
    if (currencyValue && !fromApi.some((o) => o.value.toLowerCase() === currencyValue.toLowerCase())) {
      return [{ value: currencyValue, label: currencyValue }, ...fromApi];
    }
    return fromApi;
  }, [opts, currencyValue]);

  const incotermOptions = React.useMemo(() => {
    const fromApi = opts['incoterms'] && opts['incoterms'].length > 0 ? opts['incoterms'] : DEFAULT_INCOTERMS;
    if (incotermValue && !fromApi.some((o) => o.value.toLowerCase() === incotermValue.toLowerCase())) {
      return [{ value: incotermValue, label: incotermValue }, ...fromApi];
    }
    return fromApi;
  }, [opts, incotermValue]);

  const categoryOptions = React.useMemo(() => {
    const fromApi = opts['categories'] && opts['categories'].length > 0 ? opts['categories'] : DEFAULT_CATEGORIES;
    if (categoryValue && !fromApi.some((o) => o.value.toLowerCase() === categoryValue.toLowerCase())) {
      return [{ value: categoryValue, label: categoryValue }, ...fromApi];
    }
    return fromApi;
  }, [opts, categoryValue]);

  const modeOptions = React.useMemo(() => {
    const fromApi = opts['shipment_modes'] && opts['shipment_modes'].length > 0 ? opts['shipment_modes'] : DEFAULT_SHIPMENT_MODES;
    if (modeValue && !fromApi.some((o) => o.value.toLowerCase() === modeValue.toLowerCase())) {
      return [{ value: modeValue, label: modeValue }, ...fromApi];
    }
    return fromApi;
  }, [opts, modeValue]);

  const typeOptions = React.useMemo(() => {
    const fromApi = opts['shipment_types'] && opts['shipment_types'].length > 0 ? opts['shipment_types'] : DEFAULT_SHIPMENT_TYPES;
    if (typeValue && !fromApi.some((o) => o.value.toLowerCase() === typeValue.toLowerCase())) {
      return [{ value: typeValue, label: typeValue }, ...fromApi];
    }
    return fromApi;
  }, [opts, typeValue]);

  const loadLookups = React.useCallback(async () => {
    try {
      const [supPage, optMap] = await Promise.all([
        supplierService.list({ search: '', status: 'active', sortBy: 'supplierName', sortDir: 'asc', page: 1, pageSize: 500 }),
        optionsService.listAll(),
      ]);
      setSuppliers(supPage.items ?? []);
      setOpts(optMap ?? {});
    } catch {
      // ignore if initial mount is unauthorized
    }
  }, []);

  const setOverdueFilter = React.useCallback(
    (active: boolean) => {
      const next = new URLSearchParams(searchParams);
      if (active) {
        next.set('insuranceFilter', 'overdue');
      } else {
        next.delete('insuranceFilter');
      }
      setSearchParams(next);
      setPage(1);
      if (active) {
        setMainTab('pipeline');
      }
    },
    [searchParams, setSearchParams],
  );

  const loadInsuranceMeta = React.useCallback(async (rows: Shipment[]) => {
    try {
      const ids = rows.map((r) => r.id).filter(Boolean);
      const [overdueCount, statusMap] = await Promise.all([
        typeof insuranceService.getOverdueCount === 'function'
          ? insuranceService.getOverdueCount('').catch(() => 0)
          : Promise.resolve(0),
        ids.length > 0 && typeof insuranceService.listStatusesForShipments === 'function'
          ? insuranceService.listStatusesForShipments(ids).catch(() => ({}))
          : Promise.resolve({}),
      ]);
      setOverdueInsuranceCount(overdueCount ?? 0);
      setInsuranceStatuses(statusMap ?? {});
    } catch {
      // ignore insurance metadata failures so shipments table stays available
    }
  }, []);

  const loadShipments = React.useCallback(async () => {
    setLoading(true);
    try {
      if (insuranceFilter === 'overdue' && typeof insuranceService.listOverdue === 'function') {
        const overdueAlerts = await insuranceService.listOverdue('');
        const uniqueIds = Array.from(
          new Set((overdueAlerts ?? []).map((a) => a.shipmentId).filter(Boolean)),
        );
        const resolved = (
          await Promise.all(
            uniqueIds.map((id) =>
              typeof shipmentService.getById === 'function'
                ? shipmentService.getById(id).catch(() => null)
                : Promise.resolve(null),
            ),
          )
        ).filter((s): s is Shipment => Boolean(s));
        const q = debouncedSearch.trim().toLowerCase();
        const filtered = resolved.filter((s) => {
          if (statusFilter !== 'all' && s.status !== statusFilter) return false;
          if (!q) return true;
          return (
            (s.id ?? '').toLowerCase().includes(q) ||
            (s.invoiceNumber ?? '').toLowerCase().includes(q) ||
            (s.supplierName ?? '').toLowerCase().includes(q) ||
            (s.blAwbNumber ?? '').toLowerCase().includes(q) ||
            (s.vesselName ?? '').toLowerCase().includes(q)
          );
        });
        const maxPage = Math.max(1, Math.ceil(filtered.length / pageSize));
        const effectivePage = Math.min(page, maxPage);
        if (effectivePage !== page) {
          setPage(effectivePage);
        }
        const start = (effectivePage - 1) * pageSize;
        setShipments(filtered.slice(start, start + pageSize));
        setTotalCount(filtered.length);
      } else {
        const res = await shipmentService.list({
          search: debouncedSearch,
          supplierId: '',
          status: statusFilter === 'all' ? '' : statusFilter,
          frozenOnly: false,
          sortBy: 'invoiceDate',
          sortDir: 'desc',
          page,
          pageSize,
        });
        setShipments(res.items ?? []);
        setTotalCount(res.totalCount);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [debouncedSearch, statusFilter, page, pageSize, insuranceFilter]);

  React.useEffect(() => {
    void loadShipments();
  }, [loadShipments]);

  React.useEffect(() => {
    void loadInsuranceMeta(shipments);
  }, [shipments, loadInsuranceMeta]);

  React.useEffect(() => {
    void loadLookups();
  }, [loadLookups, session]);

  const findLocalDuplicate = React.useCallback(
    (supplierId: string, invoiceNumber: string, excludeId: string): Shipment | null => {
      const sid = supplierId.trim();
      const inv = invoiceNumber.trim().toLowerCase();
      if (!sid || !inv) return null;
      return (
        shipments.find(
          (s) =>
            s.id !== excludeId &&
            s.supplierId === sid &&
            s.invoiceNumber.trim().toLowerCase() === inv,
        ) ?? null
      );
    },
    [shipments],
  );

  const verifyDuplicate = React.useCallback(
    async (supplierId: string, invoiceNumber: string, excludeId: string): Promise<Shipment | null> => {
      const sid = supplierId.trim();
      const inv = invoiceNumber.trim();
      if (!sid || !inv) return null;
      let remoteDup: Shipment | null = null;
      if (typeof shipmentService.checkDuplicate === 'function') {
        try {
          remoteDup = await shipmentService.checkDuplicate(sid, inv, excludeId);
        } catch {
          remoteDup = null;
        }
      }
      return remoteDup ?? findLocalDuplicate(sid, inv, excludeId);
    },
    [findLocalDuplicate],
  );

  const runLiveDuplicateCheck = React.useCallback(
    async (supplierId: string, invoiceNumber: string, excludeId: string) => {
      const sid = supplierId.trim();
      const inv = invoiceNumber.trim();
      if (!formOpen || !sid || !inv) {
        dupCheckSeqRef.current += 1;
        setDuplicateShipment(null);
        setCheckingDuplicate(false);
        return;
      }
      const seq = ++dupCheckSeqRef.current;
      setCheckingDuplicate(true);
      const dup = await verifyDuplicate(sid, inv, excludeId);
      if (seq === dupCheckSeqRef.current) {
        setDuplicateShipment(dup);
        setCheckingDuplicate(false);
      }
    },
    [formOpen, verifyDuplicate],
  );

  React.useEffect(() => {
    if (!formOpen || !supplierIdValue?.trim() || !invoiceNumberValue?.trim()) {
      dupCheckSeqRef.current += 1;
      setDuplicateShipment(null);
      setCheckingDuplicate(false);
      return;
    }
    if (invoiceNumberValue.trim() !== debouncedInvoiceNumber.trim()) {
      setDuplicateShipment(null);
    }
  }, [formOpen, supplierIdValue, invoiceNumberValue, debouncedInvoiceNumber]);

  React.useEffect(() => {
    if (!formOpen || !supplierIdValue?.trim() || !debouncedInvoiceNumber?.trim()) {
      return;
    }
    void runLiveDuplicateCheck(supplierIdValue, debouncedInvoiceNumber, editing?.id ?? '');
  }, [formOpen, supplierIdValue, debouncedInvoiceNumber, editing?.id, runLiveDuplicateCheck]);

  const scrollToForm = () => {
    window.requestAnimationFrame(() => {
      formCardRef.current?.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
    });
  };

  const openCreate = () => {
    void loadLookups();
    dupCheckSeqRef.current += 1;
    editDetailSeqRef.current += 1;
    setEditing(null);
    setDuplicateShipment(null);
    setCheckingDuplicate(false);
    setContainerRows([]);
    setContainersLoading(false);
    form.reset({
      ...EMPTY_SHIPMENT,
      supplierId: suppliers[0]?.id ?? '',
    });
    setFormOpen(true);
    scrollToForm();
  };

  const openEdit = (sh: Shipment) => {
    void loadLookups();
    dupCheckSeqRef.current += 1;
    const seq = ++editDetailSeqRef.current;
    setEditing(sh);
    setDuplicateShipment(null);
    setCheckingDuplicate(false);

    const fallbackRows: ContainerFormRow[] = (sh.containerNumber || '')
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
      .map((num) => ({
        containerNumber: num,
        containerSizeType: '40FT',
        itemsCount: 0,
      }));
    setContainerRows(fallbackRows);
    setContainersLoading(false);

    if (typeof shipmentService.getDetail === 'function') {
      setContainersLoading(true);
      void shipmentService
        .getDetail(sh.id)
        .then((d) => {
          if (seq !== editDetailSeqRef.current || !d) return;
          const existing = d.containers ?? [];
          setContainerRows(
            existing.map((c) => ({
              id: c.id,
              containerNumber: c.containerNumber,
              containerSizeType: c.containerSizeType || '40FT',
              itemsCount: c.items?.length ?? 0,
            })),
          );
        })
        .catch(() => {
          // Keep fallback rows parsed from sh.containerNumber
        })
        .finally(() => {
          if (seq === editDetailSeqRef.current) {
            setContainersLoading(false);
          }
        });
    }

    form.reset({
      supplierId: sh.supplierId,
      invoiceNumber: sh.invoiceNumber,
      invoiceDate: sh.invoiceDate,
      goodsCategory: sh.goodsCategory,
      invoiceValue: sh.invoiceValue,
      invoiceCurrency: sh.invoiceCurrency,
      incoterm: sh.incoterm,
      shipmentMode: sh.shipmentMode,
      shipmentType: sh.shipmentType,
      blAwbNumber: sh.blAwbNumber,
      blAwbDate: sh.blAwbDate,
      vesselName: sh.vesselName,
      containerNumber: sh.containerNumber,
      grossWeightKg: sh.grossWeightKg,
      etd: sh.etd,
      eta: sh.eta,
      status: sh.status,
      dateOfDelivery: sh.dateOfDelivery,
      plannedEtd: sh.plannedEtd || sh.etd,
      actualEtd: sh.actualEtd || '',
      plannedEta: sh.plannedEta || sh.eta,
      revisedEta: sh.revisedEta || '',
      actualEta: sh.actualEta || '',
      vesselDischargeDate: sh.vesselDischargeDate || '',
      customsOocDate: sh.customsOocDate || '',
      factoryDeliveryDate: sh.factoryDeliveryDate || sh.dateOfDelivery,
      emptyReturnDate: sh.emptyReturnDate || '',
    });
    setFormOpen(true);
    scrollToForm();
  };

  const handleRemoveContainerRow = (idx: number) => {
    const row = containerRows[idx];
    if (!row) return;
    if ((row.itemsCount ?? 0) > 0) {
      const label = row.containerNumber.trim() || `#${idx + 1}`;
      const ok = window.confirm(
        `Container ${label} has ${row.itemsCount} stuffed item(s). Removing it will unlink those items from this container. Continue?`,
      );
      if (!ok) return;
    }
    setContainerRows((prev) => prev.filter((_, i) => i !== idx));
  };

  const onSubmit = async (values: ShipmentFormValues) => {
    const existingDup =
      duplicateShipment ??
      (await verifyDuplicate(values.supplierId, values.invoiceNumber, editing?.id ?? ''));
    if (existingDup) {
      setDuplicateShipment(existingDup);
      toast.error(
        `Invoice "${values.invoiceNumber.trim()}" already exists for ${existingDup.supplierName || 'this supplier'} (${existingDup.id}).`,
      );
      return;
    }

    const nonEmptyRows = containerRows.filter((row) => row.containerNumber.trim() !== '');
    const seenContainerNums = new Set<string>();
    for (const row of nonEmptyRows) {
      const key = row.containerNumber.trim().toUpperCase();
      if (seenContainerNums.has(key)) {
        toast.error(`Duplicate container number "${key}" in shipment.`);
        return;
      }
      seenContainerNums.add(key);
    }

    const containerInputs = nonEmptyRows.map((row) =>
      toShipmentContainerInput(row, editing?.id ?? ''),
    );
    const derivedContainerNumber = containerInputs.map((c) => c.containerNumber).join(', ');

      const clearingDelivery =
        values.status !== 'delivered' &&
        values.status !== 'partially-delivered' &&
        !values.dateOfDelivery?.trim();

      const payload: ShipmentInput = {
      ...values,
      containerNumber: derivedContainerNumber,
      containers: containerInputs,
      syncContainers: true,
      plannedEtd: values.plannedEtd || values.etd,
      actualEtd: values.actualEtd || '',
      plannedEta: values.plannedEta || values.eta,
      revisedEta: values.revisedEta || '',
      actualEta: values.actualEta || '',
      vesselDischargeDate: values.vesselDischargeDate || '',
      customsOocDate: values.customsOocDate || '',
      factoryDeliveryDate: clearingDelivery ? '' : values.factoryDeliveryDate || values.dateOfDelivery,
      emptyReturnDate: values.emptyReturnDate || '',
    };
    if (payload.dateOfDelivery?.trim() && payload.status !== 'cancelled' && payload.status !== 'closed') {
      payload.status = 'delivered';
    } else if (payload.status === 'delivered' && !payload.dateOfDelivery?.trim()) {
      payload.dateOfDelivery = new Date().toISOString().slice(0, 10);
    }
    try {
      if (editing) {
        await shipmentService.update(editing.id, payload);
        toast.success(`Updated shipment ${editing.id}`);
      } else {
        const created = await shipmentService.create(payload);
        toast.success(`Created shipment ${created.id}`);
      }
      setFormOpen(false);
      await loadShipments();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const openDeliveryDialog = (sh: Shipment) => {
    setDeliveryTarget(sh);
    setDeliveryDateInput(sh.dateOfDelivery || new Date().toISOString().slice(0, 10));
  };

  const handleConfirmDelivery = async () => {
    if (!deliveryTarget) return;
    setDeliverySubmitting(true);
    try {
      const targetDate = deliveryDateInput.trim() || new Date().toISOString().slice(0, 10);
      const payload: ShipmentInput = {
        supplierId: deliveryTarget.supplierId,
        invoiceNumber: deliveryTarget.invoiceNumber,
        invoiceDate: deliveryTarget.invoiceDate,
        goodsCategory: deliveryTarget.goodsCategory,
        invoiceValue: deliveryTarget.invoiceValue,
        invoiceCurrency: deliveryTarget.invoiceCurrency,
        incoterm: deliveryTarget.incoterm,
        shipmentMode: deliveryTarget.shipmentMode,
        shipmentType: deliveryTarget.shipmentType,
        blAwbNumber: deliveryTarget.blAwbNumber,
        blAwbDate: deliveryTarget.blAwbDate,
        vesselName: deliveryTarget.vesselName,
        containerNumber: deliveryTarget.containerNumber,
        grossWeightKg: deliveryTarget.grossWeightKg,
        etd: deliveryTarget.etd,
        eta: deliveryTarget.eta,
        status: 'delivered',
        dateOfDelivery: targetDate,
      };
      await shipmentService.update(deliveryTarget.id, payload);
      toast.success(`Shipment ${deliveryTarget.id} marked as delivered on ${targetDate}`);
      setDeliveryTarget(null);
      await loadShipments();
      if (detail && detail.shipment.id === deliveryTarget.id) {
        const refreshed = await shipmentService.getDetail(deliveryTarget.id);
        setDetail(refreshed);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setDeliverySubmitting(false);
    }
  };

  const handleResetDelivery = async () => {
    if (!deliveryTarget) return;
    const resetId = deliveryTarget.id;
    setDeliveryResetting(true);
    try {
      await shipmentService.resetDelivery(resetId);
      toast.success(`Reset shipment ${resetId} back to in-transit`);
      setDeliveryTarget(null);
      await loadShipments();
      if (detail && detail.shipment.id === resetId) {
        const refreshed = await shipmentService.getDetail(resetId);
        setDetail(refreshed);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setDeliveryResetting(false);
    }
  };

  const handleToggleFreeze = async (sh: Shipment) => {
    try {
      let updated: Shipment;
      if (sh.isFrozen) {
        updated = await shipmentService.unfreeze(sh.id);
        toast.success(`Unfroze shipment ${sh.id}`);
      } else {
        updated = await shipmentService.freezeWithConfirmation(sh.id, false, '');
        toast.success(`Froze shipment ${sh.id}`);
      }
      await loadShipments();
      if (detail && detail.shipment.id === sh.id) {
        setDetail((prev) => (prev ? { ...prev, shipment: updated } : null));
      }
    } catch (err) {
      const confirmation = !sh.isFrozen ? parseFreezeConfirmationError(err) : null;
      if (confirmation) {
        setFreezeOverrideReason('');
        setFreezeConfirmState({ shipment: sh, payload: confirmation });
        return;
      }
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleConfirmFreezeAnyway = async () => {
    if (!freezeConfirmState) return;
    const sh = freezeConfirmState.shipment;
    setFreezeSubmitting(true);
    try {
      const updated = await shipmentService.freezeWithConfirmation(
        sh.id,
        true,
        freezeOverrideReason.trim(),
      );
      toast.success(`Froze shipment ${sh.id}`);
      setFreezeConfirmState(null);
      setFreezeOverrideReason('');
      await loadShipments();
      if (detail && detail.shipment.id === sh.id) {
        setDetail((prev) => (prev ? { ...prev, shipment: updated } : null));
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setFreezeSubmitting(false);
    }
  };

  const handleReadySweep = async () => {
    try {
      const updated = await shipmentService.checkReadyForDelivery('');
      toast.success(`Ready-for-delivery check completed (${updated} updated)`);
      await loadShipments();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleInspect = async (sh: Shipment) => {
    try {
      const data = await shipmentService.getDetail(sh.id);
      setDetail(data);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    try {
      await shipmentService.delete(deleteTarget.id);
      toast.success(`Moved shipment ${deleteTarget.id} to Recycle Bin`);
      setDeleteTarget(null);
      await loadShipments();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const columns = React.useMemo<ColumnDef<Shipment>[]>(
    () => [
      {
        accessorKey: 'id',
        header: 'Shipment',
        cell: ({ row }) => (
          <div className="flex items-center gap-1.5">
            <span className="font-mono text-xs font-semibold">{row.original.id}</span>
            {row.original.isFrozen && (
              <span title="Frozen">
                <Lock className="h-3.5 w-3.5 text-amber-600" />
              </span>
            )}
          </div>
        ),
      },
      { accessorKey: 'supplierName', header: 'Supplier' },
      {
        accessorKey: 'invoiceNumber',
        header: 'Invoice',
        cell: ({ row }) => (
          <div>
            <div className="font-medium">{row.original.invoiceNumber}</div>
            <div className="text-xs text-muted-foreground whitespace-nowrap">
              {formatDateSetting(row.original.invoiceDate, dateFormat, '—')}
            </div>
          </div>
        ),
      },
      {
        accessorKey: 'invoiceValue',
        header: 'Value',
        cell: ({ row }) => (
          <span className="font-mono text-xs whitespace-nowrap">
            {formatCurrencyAmount(row.original.invoiceValue, row.original.invoiceCurrency)}
          </span>
        ),
      },
      { accessorKey: 'incoterm', header: 'Incoterm' },
      {
        accessorKey: 'status',
        header: 'Status',
        cell: ({ row }) => {
          const st = row.original.status;
          let badgeVariant: 'success' | 'outline' | 'secondary' = 'outline';
          let customClass = '';
          let label: string = st;
          if (st === 'delivered') {
            badgeVariant = 'success';
          } else if (st === 'partially-delivered') {
            badgeVariant = 'secondary';
            customClass = 'bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300 border-amber-300';
            label = 'Partially Delivered';
          } else if (st === 'in-warehouse') {
            badgeVariant = 'secondary';
            customClass = 'bg-purple-100 text-purple-800 dark:bg-purple-950 dark:text-purple-300 border-purple-300';
            label = 'In Warehouse';
          }
          return (
            <div>
              <Badge variant={badgeVariant} className={customClass}>
                {label}
              </Badge>
              {row.original.dateOfDelivery ? (
                <div className="text-[11px] text-muted-foreground mt-0.5 whitespace-nowrap">
                  Delivered: {formatDateSetting(row.original.dateOfDelivery, dateFormat)}
                </div>
              ) : null}
            </div>
          );
        },
      },
      {
        id: 'actions',
        header: () => <div className="text-right">Actions</div>,
        cell: ({ row }) => {
          const sh = row.original;
          const insMeta = getInsuranceActionMeta(sh, insuranceStatuses[sh.id]);
          return (
            <div className="flex justify-end gap-1">
              <Button size="sm" variant="ghost" aria-label={`Inspect ${sh.id}`} onClick={() => void handleInspect(sh)}>
                <Eye className="h-4 w-4" />
              </Button>
              <Button
                size="sm"
                variant="ghost"
                title={insMeta.title}
                aria-label={`Insurance intimation for ${sh.id}`}
                onClick={() => setInsuranceDialogShipmentId(sh.id)}
              >
                {insMeta.icon}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                asChild
                title={`Open ${sh.id} in Shipment Wizard`}
                aria-label={`Open ${sh.id} in Wizard`}
              >
                <Link to={`/shipment-wizard?shipmentId=${encodeURIComponent(sh.id)}`}>
                  <ListChecks className="h-4 w-4 text-primary" />
                </Link>
              </Button>
              {canWrite && !sh.isFrozen && (
                <Button
                  size="sm"
                  variant="ghost"
                  title={sh.shipmentMode?.toLowerCase() === 'air' ? "Manage Air Delivery" : "Manage Containers & Staged Delivery"}
                  aria-label={`Manage delivery for ${sh.id}`}
                  onClick={() => setContainerModalShipment(sh)}
                >
                  {sh.shipmentMode?.toLowerCase() === 'air' ? (
                    <Plane className="h-4 w-4 text-sky-600" />
                  ) : (
                    <Truck className="h-4 w-4 text-primary" />
                  )}
                </Button>
              )}
              {canWrite && !sh.isFrozen && (
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={!isShipmentBoeFinalized(sh) && !hasShipmentDeliveryState(sh)}
                  title={
                    !isShipmentBoeFinalized(sh) && !hasShipmentDeliveryState(sh)
                      ? 'Finalize BOE before updating delivery date'
                      : sh.status === 'delivered'
                        ? 'Update Delivery Date'
                        : 'Quick Delivery Date'
                  }
                  aria-label={`Record delivery for ${sh.id}`}
                  onClick={() => openDeliveryDialog(sh)}
                >
                  <PackageCheck className="h-4 w-4 text-emerald-600" />
                </Button>
              )}
              {canWrite && !sh.isFrozen && (
                <Button size="sm" variant="ghost" aria-label={`Edit ${sh.id}`} onClick={() => openEdit(sh)}>
                  <Pencil className="h-4 w-4" />
                </Button>
              )}
              {((!sh.isFrozen && canWrite) || (sh.isFrozen && canUnfreeze)) && (
                <Button
                  size="sm"
                  variant="ghost"
                  title={sh.isFrozen ? `Unfreeze shipment ${sh.id}` : `Freeze shipment ${sh.id}`}
                  aria-label={sh.isFrozen ? `Unfreeze ${sh.id}` : `Freeze ${sh.id}`}
                  onClick={() => void handleToggleFreeze(sh)}
                >
                  {sh.isFrozen ? <Unlock className="h-4 w-4 text-amber-600" /> : <Lock className="h-4 w-4" />}
                </Button>
              )}
              {canDelete && !sh.isFrozen && (
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label={`Delete ${sh.id}`}
                  onClick={() => setDeleteTarget(sh)}
                >
                  <Trash2 className="h-4 w-4 text-destructive" />
                </Button>
              )}
            </div>
          );
        },
      },
    ],
    [canWrite, canDelete, canUnfreeze, insuranceStatuses],
  );

  const table = useReactTable({
    data: shipments,
    columns,
    getCoreRowModel: getCoreRowModel(),
  });

  const totalPages = Math.max(1, Math.ceil(totalCount / pageSize));

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Shipment Management</h1>
          <p className="text-sm text-muted-foreground">
            Track consignments, dates, freeze locks, BOE readiness automation, and batch CSV imports.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {canWrite && (
            <>
              <Button variant="outline" onClick={() => void handleReadySweep()}>
                <CheckCircle2 className="h-4 w-4" />
                Check Ready-Dly (7d)
              </Button>
              <Button variant="outline" onClick={() => setImportOpen(true)}>
                <Upload className="h-4 w-4" />
                Import CSV
              </Button>
              <Button onClick={openCreate}>
                <Plus className="h-4 w-4" />
                New Shipment
              </Button>
            </>
          )}
        </div>
      </div>

      {(overdueInsuranceCount > 0 || insuranceFilter === 'overdue') && (
        <div
          role="region"
          aria-label="Open Cover insurance overdue alert"
          className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-destructive/40 bg-destructive/10 px-4 py-3 text-sm"
        >
          <div className="flex items-center gap-2 text-destructive font-medium">
            <ShieldAlert className="h-4 w-4 shrink-0" />
            <span>
              {overdueInsuranceCount > 0
                ? `${overdueInsuranceCount} shipment(s) have Open Cover insurance Policy No. overdue (>7 days since intimation email).`
                : 'Showing overdue Open Cover insurance shipments.'}
            </span>
          </div>
          <div className="flex items-center gap-2">
            {insuranceFilter === 'overdue' ? (
              <Button size="sm" variant="outline" onClick={() => setOverdueFilter(false)}>
                Show All Shipments
              </Button>
            ) : (
              <Button size="sm" variant="destructive" onClick={() => setOverdueFilter(true)}>
                Show Overdue Only
              </Button>
            )}
          </div>
        </div>
      )}

      <Tabs value={mainTab} onValueChange={(v) => setMainTab(v as typeof mainTab)}>
        <TabsList className="grid w-full sm:w-[480px] grid-cols-2">
          <TabsTrigger value="pipeline" className="gap-2 text-xs">
            <Ship className="h-4 w-4" /> Shipments Pipeline
          </TabsTrigger>
          <TabsTrigger value="warehouse" className="gap-2 text-xs">
            <Building2 className="h-4 w-4 text-purple-600" /> Warehouse Storage & Dwell Days
          </TabsTrigger>
        </TabsList>
      </Tabs>

      {mainTab === 'warehouse' ? (
        <WarehouseDwellMonitor
          onSelectShipment={(shipmentId) => {
            setMainTab('pipeline');
            void shipmentService.getDetail(shipmentId).then(setDetail);
          }}
        />
      ) : (
        <>
          {formOpen && (
        <div ref={formCardRef}>
          <Card className="border-primary/40">
            <CardHeader className="flex flex-row items-start justify-between space-y-0">
              <div>
                <CardTitle>{editing ? `Edit Shipment (${editing.id})` : 'Create Shipment'}</CardTitle>
                <CardDescription>Dates are normalized to YYYY-MM-DD.</CardDescription>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-8 w-8 p-0"
                onClick={() => setFormOpen(false)}
                aria-label="Close shipment form"
              >
                <X className="h-4 w-4" />
              </Button>
            </CardHeader>
            <CardContent>
              <form
                onSubmit={form.handleSubmit(onSubmit)}
                className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3"
              >
                <div className="space-y-1">
                  <Label>Supplier *</Label>
                  <Select
                    value={form.watch('supplierId')}
                    onValueChange={(v) => form.setValue('supplierId', v)}
                  >
                    <SelectTrigger>
                      <SelectValue placeholder="Select supplier" />
                    </SelectTrigger>
                    <SelectContent>
                      {suppliers.map((s) => (
                        <SelectItem key={s.id} value={s.id}>
                          {s.supplierName}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <Label htmlFor="invoiceNumber">Invoice Number *</Label>
                  <Input
                    id="invoiceNumber"
                    aria-invalid={Boolean(duplicateShipment || form.formState.errors.invoiceNumber)}
                    className={
                      duplicateShipment
                        ? 'border-destructive focus-visible:ring-destructive'
                        : undefined
                    }
                    {...form.register('invoiceNumber', {
                      onBlur: () => {
                        void runLiveDuplicateCheck(
                          form.getValues('supplierId'),
                          form.getValues('invoiceNumber'),
                          editing?.id ?? '',
                        );
                      },
                    })}
                  />
                  {checkingDuplicate && !duplicateShipment && (
                    <p className="text-xs text-muted-foreground">Checking for duplicates...</p>
                  )}
                  {duplicateShipment && (
                    <p role="alert" className="flex items-start gap-1.5 text-xs font-medium text-destructive">
                      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                      <span>
                        Duplicate invoice: {duplicateShipment.invoiceNumber} already exists for{' '}
                        {duplicateShipment.supplierName || 'this supplier'} ({duplicateShipment.id}
                        {duplicateShipment.invoiceDate ? `, ${duplicateShipment.invoiceDate}` : ''}).
                      </span>
                    </p>
                  )}
                  {form.formState.errors.invoiceNumber && (
                    <p className="text-xs text-destructive">{form.formState.errors.invoiceNumber.message}</p>
                  )}
                </div>

                <div className="space-y-1">
                  <Label htmlFor="invoiceDate">Invoice Date *</Label>
                  <Input id="invoiceDate" type="date" {...form.register('invoiceDate')} />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="invoiceValue">Invoice Value *</Label>
                  <Input id="invoiceValue" type="number" step="0.01" {...form.register('invoiceValue')} />
                </div>

                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="invoiceCurrency">Currency *</Label>
                    <button
                      type="button"
                      className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
                      onClick={() =>
                        setOptionEditor({ table: 'currencies', title: 'Manage Currencies' })
                      }
                    >
                      <Settings2 className="h-3 w-3" />
                      Manage
                    </button>
                  </div>
                  <Select
                    value={form.watch('invoiceCurrency')}
                    onValueChange={(v) => form.setValue('invoiceCurrency', v, { shouldValidate: true, shouldDirty: true })}
                  >
                    <SelectTrigger id="invoiceCurrency" aria-label="Currency">
                      <SelectValue placeholder="Select currency" />
                    </SelectTrigger>
                    <SelectContent>
                      {currencyOptions.map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label && o.label !== o.value ? `${o.value} — ${o.label}` : o.value}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {form.formState.errors.invoiceCurrency && (
                    <p className="text-xs text-destructive">{form.formState.errors.invoiceCurrency.message}</p>
                  )}
                </div>

                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="incoterm">Incoterm *</Label>
                    <button
                      type="button"
                      className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
                      onClick={() =>
                        setOptionEditor({ table: 'incoterms', title: 'Manage Incoterms' })
                      }
                    >
                      <Settings2 className="h-3 w-3" />
                      Manage
                    </button>
                  </div>
                  <Select
                    value={form.watch('incoterm')}
                    onValueChange={(v) => form.setValue('incoterm', v, { shouldValidate: true, shouldDirty: true })}
                  >
                    <SelectTrigger id="incoterm" aria-label="Incoterm">
                      <SelectValue placeholder="Select incoterm" />
                    </SelectTrigger>
                    <SelectContent>
                      {incotermOptions.map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label && o.label !== o.value ? `${o.value} — ${o.label}` : o.value}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {form.formState.errors.incoterm && (
                    <p className="text-xs text-destructive">{form.formState.errors.incoterm.message}</p>
                  )}
                </div>

                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="goodsCategory">Category *</Label>
                    <button
                      type="button"
                      className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
                      onClick={() =>
                        setOptionEditor({ table: 'categories', title: 'Manage Categories' })
                      }
                    >
                      <Settings2 className="h-3 w-3" />
                      Manage
                    </button>
                  </div>
                  <Select
                    value={form.watch('goodsCategory')}
                    onValueChange={(v) => form.setValue('goodsCategory', v, { shouldValidate: true, shouldDirty: true })}
                  >
                    <SelectTrigger id="goodsCategory" aria-label="Goods Category">
                      <SelectValue placeholder="Select category" />
                    </SelectTrigger>
                    <SelectContent>
                      {categoryOptions.map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label || o.value}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {form.formState.errors.goodsCategory && (
                    <p className="text-xs text-destructive">{form.formState.errors.goodsCategory.message}</p>
                  )}
                </div>

                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="shipmentMode">Mode</Label>
                    <button
                      type="button"
                      className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
                      onClick={() =>
                        setOptionEditor({ table: 'shipment_modes', title: 'Manage Shipment Modes' })
                      }
                    >
                      <Settings2 className="h-3 w-3" />
                      Manage
                    </button>
                  </div>
                  <Select
                    value={form.watch('shipmentMode')}
                    onValueChange={(v) => form.setValue('shipmentMode', v, { shouldValidate: true, shouldDirty: true })}
                  >
                    <SelectTrigger id="shipmentMode" aria-label="Shipment Mode">
                      <SelectValue placeholder="Select mode" />
                    </SelectTrigger>
                    <SelectContent>
                      {modeOptions.map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label && o.label !== o.value ? `${o.value} (${o.label})` : o.value}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="shipmentType">Type</Label>
                    <button
                      type="button"
                      className="inline-flex items-center gap-1 text-xs text-primary hover:underline"
                      onClick={() =>
                        setOptionEditor({ table: 'shipment_types', title: 'Manage Shipment Types' })
                      }
                    >
                      <Settings2 className="h-3 w-3" />
                      Manage
                    </button>
                  </div>
                  <Select
                    value={form.watch('shipmentType')}
                    onValueChange={(v) => form.setValue('shipmentType', v, { shouldValidate: true, shouldDirty: true })}
                  >
                    <SelectTrigger id="shipmentType" aria-label="Shipment Type">
                      <SelectValue placeholder="Select type" />
                    </SelectTrigger>
                    <SelectContent>
                      {typeOptions.map((o) => (
                        <SelectItem key={o.value} value={o.value}>
                          {o.label && o.label !== o.value ? `${o.value} (${o.label})` : o.value}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <Label htmlFor="blAwbNumber">BL / AWB No</Label>
                  <Input id="blAwbNumber" {...form.register('blAwbNumber')} />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="blAwbDate">BL / AWB Date</Label>
                  <Input id="blAwbDate" type="date" {...form.register('blAwbDate')} />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="grossWeightKg">Gross Weight (kg)</Label>
                  <Input id="grossWeightKg" type="number" step="0.01" {...form.register('grossWeightKg')} />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="vesselName">Vessel / Flight</Label>
                  <Input id="vesselName" {...form.register('vesselName')} />
                </div>

                <div className="space-y-1">
                  <Label>Status</Label>
                  <Select
                    value={form.watch('status')}
                    onValueChange={(v) => {
                      form.setValue('status', v, { shouldValidate: true, shouldDirty: true });
                      if (v === 'delivered' && !form.getValues('dateOfDelivery')) {
                        form.setValue('dateOfDelivery', new Date().toISOString().slice(0, 10), { shouldValidate: true, shouldDirty: true });
                      } else if (v !== 'delivered' && v !== 'partially-delivered') {
                        form.setValue('dateOfDelivery', '', { shouldValidate: true, shouldDirty: true });
                        form.setValue('factoryDeliveryDate', '', { shouldValidate: true, shouldDirty: true });
                      }
                    }}
                  >
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {DEFAULT_STATUSES.map((st) => (
                        <SelectItem
                          key={st}
                          value={st}
                          disabled={st === 'delivered' && !editBoeFinalized && editing?.status !== 'delivered'}
                        >
                          {st}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <Label htmlFor="etd">ETD</Label>
                  <Input id="etd" type="date" {...form.register('etd')} />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="eta">ETA</Label>
                  <Input id="eta" type="date" {...form.register('eta')} />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="dateOfDelivery">Delivery Date</Label>
                  <Input
                    id="dateOfDelivery"
                    type="date"
                    disabled={!editBoeFinalized}
                    {...form.register('dateOfDelivery', {
                      onChange: (e) => {
                        const val = e.target.value;
                        if (val && form.getValues('status') !== 'delivered' && form.getValues('status') !== 'cancelled') {
                          form.setValue('status', 'delivered', { shouldValidate: true, shouldDirty: true });
                        } else if (!val) {
                          form.setValue('factoryDeliveryDate', '', { shouldValidate: true, shouldDirty: true });
                        }
                      },
                    })}
                  />
                  {!editBoeFinalized && (
                    <p className="text-[11px] text-amber-600 dark:text-amber-400">
                      Finalize BOE to enable delivery date
                    </p>
                  )}
                </div>

                <div className="col-span-full rounded-md border border-border/70 bg-muted/20 p-3 space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <Label className="text-sm font-medium">Containers ({containerRows.length})</Label>
                      <p className="text-xs text-muted-foreground">
                        Add container numbers and sizes (20FT, 40FT, 40FT_HC, 45FT, LCL, AIR).
                        {containersLoading ? ' Loading existing containers...' : ''}
                      </p>
                    </div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={containersLoading}
                      onClick={() =>
                        setContainerRows((prev) => [
                          ...prev,
                          { containerNumber: '', containerSizeType: '40FT', itemsCount: 0 },
                        ])
                      }
                    >
                      <Plus className="h-3.5 w-3.5 mr-1" />
                      + Add Container
                    </Button>
                  </div>

                  {containerRows.length === 0 ? (
                    <p className="text-xs text-muted-foreground">
                      No containers added yet. Click &quot;+ Add Container&quot; to add one or more containers.
                    </p>
                  ) : (
                    <div className="space-y-2">
                      {containerRows.map((row, idx) => {
                        const sizeVal = row.containerSizeType || '40FT';
                        const sizeOptions = CONTAINER_SIZE_OPTIONS.includes(
                          sizeVal as (typeof CONTAINER_SIZE_OPTIONS)[number],
                        )
                          ? CONTAINER_SIZE_OPTIONS
                          : ([sizeVal, ...CONTAINER_SIZE_OPTIONS] as const);
                        return (
                          <div
                            key={row.id ?? `new-cont-${idx}`}
                            className="grid grid-cols-1 gap-2 sm:grid-cols-[1fr_160px_auto] items-center rounded border border-border/60 bg-background p-2"
                          >
                            <div className="space-y-1">
                              <Label htmlFor={`container-number-${idx}`} className="sr-only">
                                Container Number {idx + 1}
                              </Label>
                              <Input
                                id={`container-number-${idx}`}
                                aria-label={`Container Number ${idx + 1}`}
                                placeholder="e.g. WHLU5837201"
                                className="h-8 font-mono text-xs"
                                disabled={containersLoading}
                                value={row.containerNumber}
                                onChange={(e) => {
                                  const next = e.target.value;
                                  setContainerRows((prev) =>
                                    prev.map((item, i) => (i === idx ? { ...item, containerNumber: next } : item)),
                                  );
                                }}
                              />
                            </div>
                            <div className="space-y-1">
                              <Label htmlFor={`container-size-${idx}`} className="sr-only">
                                Container Size {idx + 1}
                              </Label>
                              <Select
                                value={sizeVal}
                                disabled={containersLoading}
                                onValueChange={(v) => {
                                  setContainerRows((prev) =>
                                    prev.map((item, i) => (i === idx ? { ...item, containerSizeType: v } : item)),
                                  );
                                }}
                              >
                                <SelectTrigger
                                  id={`container-size-${idx}`}
                                  aria-label={`Container Size ${idx + 1}`}
                                  className="h-8 text-xs"
                                >
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  {sizeOptions.map((sz) => (
                                    <SelectItem key={sz} value={sz}>
                                      {sz}
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                            </div>
                            <div className="flex items-center justify-end gap-1.5">
                              {(row.itemsCount ?? 0) > 0 && (
                                <Badge variant="secondary" className="text-[10px] whitespace-nowrap">
                                  {row.itemsCount} stuffed {row.itemsCount === 1 ? 'item' : 'items'}
                                </Badge>
                              )}
                              <Button
                                type="button"
                                size="sm"
                                variant="ghost"
                                className="h-8 w-8 p-0"
                                disabled={containersLoading}
                                aria-label={`Remove container ${idx + 1}`}
                                onClick={() => handleRemoveContainerRow(idx)}
                              >
                                <Trash2 className="h-4 w-4 text-destructive" />
                              </Button>
                            </div>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>

                <div className="col-span-full border-t border-border/60 pt-3">
                  <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground mb-2">
                    Logistics Lifecycle Milestones &amp; Delay Tracking
                  </h4>
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-3">
                    <div className="space-y-1">
                      <Label htmlFor="actualEtd" className="text-xs">Actual Departure (ATD)</Label>
                      <Input id="actualEtd" type="date" className="h-8 text-xs" {...form.register('actualEtd')} />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="revisedEta" className="text-xs">Revised ETA</Label>
                      <Input id="revisedEta" type="date" className="h-8 text-xs" {...form.register('revisedEta')} />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="actualEta" className="text-xs">Actual Arrival (ATA)</Label>
                      <Input id="actualEta" type="date" className="h-8 text-xs" {...form.register('actualEta')} />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="vesselDischargeDate" className="text-xs">Vessel Discharge Date</Label>
                      <Input id="vesselDischargeDate" type="date" className="h-8 text-xs" {...form.register('vesselDischargeDate')} />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="customsOocDate" className="text-xs">Customs OOC Date</Label>
                      <Input id="customsOocDate" type="date" className="h-8 text-xs" {...form.register('customsOocDate')} />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="factoryDeliveryDate" className="text-xs">Factory Delivery Date</Label>
                      <Input
                        id="factoryDeliveryDate"
                        type="date"
                        className="h-8 text-xs"
                        disabled={!editBoeFinalized}
                        {...form.register('factoryDeliveryDate')}
                      />
                      {!editBoeFinalized && (
                        <p className="text-[11px] text-amber-600 dark:text-amber-400">
                          Finalize BOE to enable delivery date
                        </p>
                      )}
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="emptyReturnDate" className="text-xs">Empty Return Date</Label>
                      <Input id="emptyReturnDate" type="date" className="h-8 text-xs" {...form.register('emptyReturnDate')} />
                    </div>
                  </div>
                </div>

                <div className="col-span-full flex justify-end gap-2 border-t border-border pt-4">
                  <Button type="button" variant="outline" onClick={() => setFormOpen(false)}>
                    Cancel
                  </Button>
                  <Button type="submit" disabled={form.formState.isSubmitting || containersLoading}>
                    {form.formState.isSubmitting ? 'Saving...' : editing ? 'Save Shipment' : 'Create Shipment'}
                  </Button>
                </div>
              </form>
            </CardContent>
          </Card>
        </div>
      )}

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <CardTitle className="text-base">Shipments ({totalCount})</CardTitle>
              <CardDescription>Search by ID, invoice number, supplier, BL/AWB, or vessel.</CardDescription>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative w-64">
                <Search className="absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  aria-label="Search shipments"
                  className="pl-8"
                  placeholder="Search shipments..."
                  value={search}
                  onChange={(e) => {
                    setSearch(e.target.value);
                    setPage(1);
                  }}
                />
              </div>
              <Select
                value={statusFilter}
                onValueChange={(v) => {
                  setStatusFilter(v);
                  setPage(1);
                }}
              >
                <SelectTrigger aria-label="Filter shipments by status" className="w-44">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All Statuses</SelectItem>
                  {DEFAULT_STATUSES.map((st) => (
                    <SelectItem key={st} value={st}>
                      {st}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          <Table>
            <TableHeader>
              {table.getHeaderGroups().map((hg) => (
                <TableRow key={hg.id}>
                  {hg.headers.map((header) => (
                    <TableHead key={header.id} stickyActions={header.column.id === 'actions'}>
                      {flexRender(header.column.columnDef.header, header.getContext())}
                    </TableHead>
                  ))}
                </TableRow>
              ))}
            </TableHeader>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={columns.length} className="text-center text-muted-foreground">
                    Loading shipments...
                  </TableCell>
                </TableRow>
              ) : table.getRowModel().rows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={columns.length} className="text-center text-muted-foreground">
                    No shipments found.
                  </TableCell>
                </TableRow>
              ) : (
                table.getRowModel().rows.map((row) => (
                  <TableRow key={row.id}>
                    {row.getVisibleCells().map((cell) => (
                      <TableCell key={cell.id}>
                        {flexRender(cell.column.columnDef.cell, cell.getContext())}
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>

          <div className="flex items-center justify-between text-sm text-muted-foreground">
            <span>
              Page {page} of {totalPages}
            </span>
            <div className="flex gap-2">
              <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => setPage((p) => p - 1)}>
                Previous
              </Button>
              <Button variant="outline" size="sm" disabled={page >= totalPages} onClick={() => setPage((p) => p + 1)}>
                Next
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
      </>
      )}

      <Dialog open={Boolean(detail)} onOpenChange={(o) => !o && setDetail(null)}>
        <DialogContent className="max-w-3xl max-h-[85vh] overflow-y-auto">
          <DialogHeader>
            <div className="flex items-start justify-between gap-4">
              <div>
                <DialogTitle className="flex items-center gap-2">
                  Shipment {detail?.shipment.id} — {detail?.shipment.invoiceNumber}
                  {detail?.shipment.shipmentMode?.toLowerCase() === 'air' && (
                    <Badge variant="outline" className="text-xs bg-sky-50 text-sky-700 border-sky-300 dark:bg-sky-950/40 dark:text-sky-300 gap-1">
                      <Plane className="h-3 w-3" /> Air Mode
                    </Badge>
                  )}
                </DialogTitle>
                <DialogDescription>
                  {detail?.shipment.supplierName} •{' '}
                  {detail
                    ? formatCurrencyAmount(
                        detail.shipment.invoiceValue,
                        detail.shipment.invoiceCurrency,
                      )
                    : ''}{' '}
                  • Status: {detail?.shipment.status}
                </DialogDescription>
              </div>
              {detail && (
                <div className="flex items-center gap-2 shrink-0">
                  {detail.shipment.isFrozen ? (
                    <Badge variant="destructive" className="gap-1 text-xs">
                      <Lock className="h-3 w-3" /> Frozen (Locked)
                    </Badge>
                  ) : (
                    <Badge variant="outline" className="gap-1 text-xs text-emerald-600 border-emerald-300">
                      <Unlock className="h-3 w-3" /> Active
                    </Badge>
                  )}
                  {((!detail.shipment.isFrozen && canWrite) || (detail.shipment.isFrozen && canUnfreeze)) && (
                    <Button
                      size="sm"
                      variant="outline"
                      className={detail.shipment.isFrozen
                        ? "h-8 text-xs border-amber-500 text-amber-700 dark:text-amber-300 hover:bg-amber-50 dark:hover:bg-amber-950/40 gap-1.5"
                        : "h-8 text-xs gap-1.5"}
                      onClick={() => void handleToggleFreeze(detail.shipment)}
                    >
                      {detail.shipment.isFrozen ? (
                        <>
                          <Unlock className="h-3.5 w-3.5" />
                          Unfreeze Shipment
                        </>
                      ) : (
                        <>
                          <Lock className="h-3.5 w-3.5" />
                          Freeze Shipment
                        </>
                      )}
                    </Button>
                  )}
                </div>
              )}
            </div>
          </DialogHeader>
          {detail && (
            <div className="space-y-4 text-sm">
              <ShipmentLifecycleStepper
                currentStatus={detail.shipment.status}
                isFrozen={detail.shipment.isFrozen}
                className="my-1"
                onStepClick={(step) => {
                  if (step === 'delivered' && !detail.shipment.isFrozen && canWrite) {
                    openDeliveryDialog(detail.shipment);
                  }
                }}
              />

              <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-muted/40 p-3">
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
                  <div>
                    <span className="text-muted-foreground block">BL / AWB:</span>
                    <span className="font-medium">{detail.shipment.blAwbNumber || '—'} {detail.shipment.blAwbDate ? `(${detail.shipment.blAwbDate})` : ''}</span>
                  </div>
                  <div>
                    <span className="text-muted-foreground block">ETD:</span>
                    <span className="font-medium">{detail.shipment.etd || '—'}</span>
                  </div>
                  <div>
                    <span className="text-muted-foreground block">ETA:</span>
                    <span className="font-medium">{detail.shipment.eta || '—'}</span>
                  </div>
                  <div>
                    <span className="text-muted-foreground block">Delivery Date:</span>
                    {detail.shipment.dateOfDelivery ? (
                      <span className="font-semibold text-emerald-600 dark:text-emerald-400">
                        {detail.shipment.dateOfDelivery} (Delivered)
                      </span>
                    ) : (
                      <span className="text-amber-600 dark:text-amber-400 font-medium">Pending Delivery</span>
                    )}
                  </div>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button
                    size="sm"
                    variant="outline"
                    className="shrink-0"
                    asChild
                  >
                    <Link to={`/shipment-wizard?shipmentId=${encodeURIComponent(detail.shipment.id)}`}>
                      <ListChecks className="h-3.5 w-3.5 mr-1 text-primary" />
                      Open in Wizard
                    </Link>
                  </Button>
                  {canWrite && !detail.shipment.isFrozen && (
                    <Button
                      size="sm"
                      variant="default"
                      className="shrink-0"
                      onClick={() => setContainerModalShipment(detail.shipment)}
                    >
                      {detail.shipment.shipmentMode?.toLowerCase() === 'air' ? (
                        <>
                          <Plane className="h-3.5 w-3.5 mr-1" />
                          Manage Delivery (Air Cargo)
                        </>
                      ) : (
                        <>
                          <Truck className="h-3.5 w-3.5 mr-1" />
                          Manage Containers & Staged Delivery
                        </>
                      )}
                    </Button>
                  )}
                  {canWrite && !detail.shipment.isFrozen && (
                    <Button
                      size="sm"
                      variant="outline"
                      className="shrink-0"
                      disabled={!isShipmentBoeFinalized(detail.shipment) && !hasShipmentDeliveryState(detail.shipment)}
                      title={
                        !isShipmentBoeFinalized(detail.shipment) && !hasShipmentDeliveryState(detail.shipment)
                          ? 'Finalize BOE before updating delivery date'
                          : undefined
                      }
                      onClick={() => openDeliveryDialog(detail.shipment)}
                    >
                      <PackageCheck className="h-3.5 w-3.5 mr-1 text-emerald-600" />
                      {detail.shipment.status === 'delivered' ? 'Update Delivery Date' : 'Quick Delivery'}
                    </Button>
                  )}
                </div>
              </div>

              {/* Logistics Lifecycle Milestones & Delay Tracking */}
              <div className="rounded-lg border border-border p-3 bg-muted/20 space-y-2">
                <div className="flex items-center justify-between">
                  <h4 className="font-semibold text-xs uppercase tracking-wider text-muted-foreground">
                    Logistics Lifecycle Milestones &amp; Delay Tracking
                  </h4>
                  {detail.shipment.revisedEta && detail.shipment.plannedEta && detail.shipment.revisedEta > detail.shipment.plannedEta && (
                    <Badge variant="warning" className="text-[10px]">
                      ETA Slipped ({detail.shipment.plannedEta} → {detail.shipment.revisedEta})
                    </Badge>
                  )}
                </div>
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-2 text-xs">
                  <div>
                    <span className="text-[10px] text-muted-foreground block">Planned ETD / ATD</span>
                    <span className="font-medium">
                      {detail.shipment.plannedEtd || detail.shipment.etd || '—'}
                      {detail.shipment.actualEtd ? ` • ATD: ${detail.shipment.actualEtd}` : ''}
                    </span>
                  </div>
                  <div>
                    <span className="text-[10px] text-muted-foreground block">Planned ETA / ATA</span>
                    <span className="font-medium">
                      {detail.shipment.plannedEta || detail.shipment.eta || '—'}
                      {detail.shipment.actualEta ? ` • ATA: ${detail.shipment.actualEta}` : ''}
                    </span>
                  </div>
                  <div>
                    <span className="text-[10px] text-muted-foreground block">Discharge &amp; Customs OOC</span>
                    <span className="font-medium">
                      {detail.shipment.vesselDischargeDate ? `Disch: ${detail.shipment.vesselDischargeDate}` : '—'}
                      {detail.shipment.customsOocDate ? ` • OOC: ${detail.shipment.customsOocDate}` : ''}
                    </span>
                  </div>
                  <div>
                    <span className="text-[10px] text-muted-foreground block">Factory Delivery &amp; Empty Return</span>
                    <span className="font-medium">
                      {detail.shipment.factoryDeliveryDate || detail.shipment.dateOfDelivery || '—'}
                      {detail.shipment.emptyReturnDate ? ` • Return: ${detail.shipment.emptyReturnDate}` : ''}
                    </span>
                  </div>
                </div>
              </div>

              <div>
                <div className="flex items-center justify-between mb-1.5">
                  <h4 className="font-semibold text-xs uppercase tracking-wider text-muted-foreground">
                    Shipment Containers & Lots ({(detail.containers ?? []).length})
                  </h4>
                  {canWrite && !detail.shipment.isFrozen && (
                    <Button
                      size="sm"
                      variant="ghost"
                      className="h-6 text-xs text-primary p-1"
                      onClick={() => setContainerModalShipment(detail.shipment)}
                    >
                      <Plus className="h-3.5 w-3.5 mr-1" /> Manage Containers
                    </Button>
                  )}
                </div>
                {(detail.containers ?? []).length === 0 ? (
                  <p className="text-xs text-muted-foreground">No itemized containers recorded yet.</p>
                ) : (
                  <div className="rounded border border-border overflow-hidden">
                    <Table>
                      <TableHeader>
                        <TableRow className="text-[11px]">
                          <TableHead>Container No</TableHead>
                          <TableHead>Size</TableHead>
                          <TableHead>Items Stuffed</TableHead>
                          <TableHead>Route / WH</TableHead>
                          <TableHead>Status</TableHead>
                          <TableHead>Dwell Days</TableHead>
                          <TableHead>Delivered Date</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {(detail.containers ?? []).map((c) => (
                          <TableRow key={c.id} className="text-xs">
                            <TableCell className="font-mono font-medium">{c.containerNumber}</TableCell>
                            <TableCell><Badge variant="outline" className="text-[10px]">{c.containerSizeType}</Badge></TableCell>
                            <TableCell>
                              {(c.items ?? []).length === 0 ? (
                                <span className="text-muted-foreground">—</span>
                              ) : (
                                <div className="flex flex-col gap-1">
                                  {(c.items ?? []).map((item, idx) => (
                                    <span
                                      key={`${c.id}-${item.itemId || item.partNumber}-${item.invoiceId}-${idx}`}
                                      className="inline-flex items-center rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]"
                                      title={item.itemDescription || item.partNumber}
                                    >
                                      {item.partNumber} × {item.quantity}{item.unit ? ` ${item.unit}` : ''}
                                    </span>
                                  ))}
                                </div>
                              )}
                            </TableCell>
                            <TableCell>
                              {c.warehouseName ? (
                                <span className="text-purple-700 dark:text-purple-400 font-medium">{c.warehouseName}</span>
                              ) : (
                                <span className="text-muted-foreground">Direct</span>
                              )}
                            </TableCell>
                            <TableCell>
                              {c.deliveryStatus === 'DELIVERED' ? (
                                <Badge variant="success" className="text-[10px]">Delivered</Badge>
                              ) : c.deliveryStatus === 'IN_WAREHOUSE' ? (
                                <Badge variant="secondary" className="text-[10px] bg-purple-100 text-purple-800 dark:bg-purple-950 dark:text-purple-300">In Warehouse</Badge>
                              ) : (
                                <Badge variant="outline" className="text-[10px]">Pending</Badge>
                              )}
                            </TableCell>
                            <TableCell>
                              {c.gateInDate ? (
                                <span>
                                  {c.dwellDays}d {c.billableDays > 0 ? `(${c.billableDays}d billable)` : ''}
                                </span>
                              ) : '—'}
                            </TableCell>
                            <TableCell>{c.dateOfDelivery || '—'}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </div>

              <div>
                <h4 className="mb-1 font-semibold">Linked Commercial Invoices ({(detail.invoices ?? []).length})</h4>
                {(detail.invoices ?? []).length === 0 ? (
                  <p className="text-xs text-muted-foreground">No invoices saved yet.</p>
                ) : (
                  <ul className="space-y-1.5 text-xs">
                    {(detail.invoices ?? []).map((inv) => (
                      <li key={inv.id} className="flex flex-wrap items-center justify-between rounded border border-border px-2.5 py-1.5 gap-2">
                        <div className="min-w-0">
                          <span className="font-mono font-semibold">{inv.id}</span>
                          <span className="text-muted-foreground ml-1.5">({inv.status})</span>
                          <span className="ml-2 font-mono text-muted-foreground">
                            {inv.lineCount} line{inv.lineCount === 1 ? '' : 's'} •{' '}
                            {formatCurrencyAmount(inv.computedTotal, inv.currency)}
                          </span>
                        </div>
                        <div className="flex items-center gap-1.5">
                          <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" asChild>
                            <Link to={`/invoices?search=${encodeURIComponent(inv.id)}`} title="View invoice details and manage line items">
                              View Lines
                            </Link>
                          </Button>
                          {!inv.shipmentFrozen && (
                            <Button size="sm" variant="ghost" className="h-6 px-2 text-xs text-primary" asChild>
                              <Link to={`/invoice-wizard?id=${encodeURIComponent(inv.id)}`} title="Edit or remove line items in wizard">
                                Edit Lines
                              </Link>
                            </Button>
                          )}
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              <div>
                <h4 className="mb-1 font-semibold">Linked BOEs ({(detail.boes ?? []).length})</h4>
                {(detail.boes ?? []).length === 0 ? (
                  <p className="text-xs text-muted-foreground">No BOEs linked yet.</p>
                ) : (
                  <ul className="space-y-1 text-xs">
                    {(detail.boes ?? []).map((b) => (
                      <li key={b.id} className="flex justify-between rounded border border-border px-2 py-1">
                        <span>{b.beNumber} ({b.beDate})</span>
                        <span>
                          Duty: {formatCurrencyAmount(b.dutyAmount, 'INR', { showCurrency: 'none', minimumFractionDigits: 0, maximumFractionDigits: 0 })} •{' '}
                          {b.reconStatus}
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              <ShipmentExpenseChecklistCard
                shipmentId={detail.shipment.id}
                canWrite={canWrite}
                isFrozen={detail.shipment.isFrozen}
                compact
              />

              <div>
                <h4 className="mb-1 font-semibold">Linked Expenses ({(detail.expenses ?? []).length})</h4>
                {(detail.expenses ?? []).length === 0 ? (
                  <p className="text-xs text-muted-foreground">No expenses recorded yet.</p>
                ) : (
                  <ul className="space-y-1 text-xs">
                    {(detail.expenses ?? []).map((ex) => (
                      <li key={ex.id} className="flex justify-between rounded border border-border px-2 py-1">
                        <span>{ex.expenseType}</span>
                        <span>Base: {ex.amount.toFixed(2)} • Total: {ex.totalAmount.toFixed(2)}</span>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            </div>
          )}
        </DialogContent>
      </Dialog>

      <Dialog open={Boolean(deliveryTarget)} onOpenChange={(o) => !o && setDeliveryTarget(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <PackageCheck className="h-5 w-5 text-emerald-600" />
              Record Delivery — {deliveryTarget?.id}
            </DialogTitle>
            <DialogDescription>
              {deliveryTarget?.supplierName} • Invoice: {deliveryTarget?.invoiceNumber}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 py-2 text-sm">
            {!isShipmentBoeFinalized(deliveryTarget) && (
              <div className="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-300">
                <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5" />
                <span>BOE must be finalized before setting or updating the delivery date.</span>
              </div>
            )}
            <div className="space-y-1">
              <Label htmlFor="quickDeliveryDate">Delivery Date *</Label>
              <Input
                id="quickDeliveryDate"
                type="date"
                value={deliveryDateInput}
                disabled={!isShipmentBoeFinalized(deliveryTarget) || deliverySubmitting || deliveryResetting}
                onChange={(e) => setDeliveryDateInput(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                Setting the delivery date updates the shipment status to <strong>delivered</strong>.
              </p>
            </div>
          </div>
          <DialogFooter className="flex-wrap gap-2 sm:justify-between">
            <div>
              {hasShipmentDeliveryState(deliveryTarget) && (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => void handleResetDelivery()}
                  disabled={deliverySubmitting || deliveryResetting}
                  className="text-amber-700 border-amber-500/50 hover:bg-amber-50 dark:text-amber-300 dark:hover:bg-amber-950/30"
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  <span>{deliveryResetting ? 'Resetting...' : 'Reset to In-Transit'}</span>
                </Button>
              )}
            </div>
            <div className="flex gap-2">
              <Button variant="outline" onClick={() => setDeliveryTarget(null)}>
                Cancel
              </Button>
              <Button
                onClick={() => void handleConfirmDelivery()}
                disabled={!isShipmentBoeFinalized(deliveryTarget) || deliverySubmitting || deliveryResetting || !deliveryDateInput}
                className="bg-emerald-600 hover:bg-emerald-700 text-white"
              >
                {deliverySubmitting ? 'Saving...' : 'Mark as Delivered'}
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={Boolean(deleteTarget)} onOpenChange={(o) => !o && setDeleteTarget(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Soft Delete Shipment</DialogTitle>
            <DialogDescription>
              Move shipment <strong>{deleteTarget?.id}</strong> ({deleteTarget?.invoiceNumber}) to the Recycle Bin?
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTarget(null)}>
              Cancel
            </Button>
            <Button variant="destructive" onClick={() => void handleConfirmDelete()}>
              Move to Recycle Bin
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <CsvImportDialog
        open={importOpen}
        onOpenChange={setImportOpen}
        title="Import Shipments CSV / TSV"
        description="Auto-detects comma, semicolon, or tab delimiters and normalizes ISO/DMY/Excel serial dates. Required: invoiceNumber, invoiceDate, invoiceValue."
        templateFilename="shipments-template.csv"
        onDownloadTemplate={() => shipmentService.downloadTemplateCsv()}
        onImport={(content) => shipmentService.importCsv('shipments-upload.csv', content)}
        onCompleted={loadShipments}
      />

      {optionEditor && (
        <QuickOptionDialog
          open={Boolean(optionEditor)}
          onOpenChange={(o) => !o && setOptionEditor(null)}
          table={optionEditor.table}
          title={optionEditor.title}
          options={opts[optionEditor.table] ?? []}
          onUpdated={loadLookups}
        />
      )}

      <ContainerMovementDialog
        open={Boolean(containerModalShipment)}
        onOpenChange={(o) => !o && setContainerModalShipment(null)}
        shipment={containerModalShipment}
        onSuccess={() => {
          void loadShipments();
          if (detail && detail.shipment.id === containerModalShipment?.id) {
            void shipmentService.getDetail(containerModalShipment.id).then(setDetail);
          }
        }}
      />

      <ShipmentInsuranceDialog
        open={Boolean(insuranceDialogShipmentId)}
        shipmentId={insuranceDialogShipmentId}
        canWrite={canWrite}
        onClose={() => setInsuranceDialogShipmentId(null)}
        onSaved={() => {
          void loadInsuranceMeta(shipments);
          if (insuranceFilter === 'overdue') {
            void loadShipments();
          }
        }}
      />

      <AlertDialogPrimitive.Root
        open={Boolean(freezeConfirmState)}
        onOpenChange={(open) => {
          if (!open && !freezeSubmitting) {
            setFreezeConfirmState(null);
            setFreezeOverrideReason('');
          }
        }}
      >
        <AlertDialogPrimitive.Portal>
          <AlertDialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs" />
          <AlertDialogPrimitive.Content className="fixed top-1/2 left-1/2 z-50 grid w-[calc(100vw-2rem)] max-w-lg max-h-[calc(100vh-2rem)] overflow-y-auto -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border border-border bg-card p-5 sm:p-6 shadow-lg">
            {freezeConfirmState && (() => {
              const sh = freezeConfirmState.shipment;
              const { missingRequiredExpenses, criteriaWarnings } = freezeConfirmState.payload;
              const profile = `${deriveCargoCategory(sh.shipmentMode, sh.shipmentType) || 'Unknown'} · ${normalizeIncoterm(sh.incoterm) || '—'}`;
              return (
                <>
                  <div className="space-y-1.5">
                    <AlertDialogPrimitive.Title className="flex items-center gap-2 text-lg font-semibold tracking-tight text-destructive">
                      <AlertTriangle className="h-5 w-5 shrink-0" />
                      Confirm Shipment Freeze
                    </AlertDialogPrimitive.Title>
                    <AlertDialogPrimitive.Description className="text-sm text-muted-foreground">
                      {missingRequiredExpenses.length > 0
                        ? `${sh.id} (${profile}) is missing required expenses: ${missingRequiredExpenses.join(', ')}.`
                        : `${sh.id} (${profile}) has unresolved expense criteria warnings.`}
                    </AlertDialogPrimitive.Description>
                  </div>

                  {criteriaWarnings.length > 0 && (
                    <div className="rounded-md border border-amber-400/60 bg-amber-50/70 p-3 text-xs text-amber-900 dark:border-amber-700/60 dark:bg-amber-950/30 dark:text-amber-200 space-y-1">
                      {criteriaWarnings.map((warning) => (
                        <div key={warning}>{warning}</div>
                      ))}
                    </div>
                  )}

                  <div className="space-y-1.5">
                    <Label htmlFor="shipments-freeze-reason">Reason (Optional)</Label>
                    <Textarea
                      id="shipments-freeze-reason"
                      rows={2}
                      value={freezeOverrideReason}
                      onChange={(e) => setFreezeOverrideReason(e.target.value)}
                      placeholder="Optional override reason for audit log"
                    />
                  </div>

                  <div className="flex flex-wrap justify-end gap-2 pt-2">
                    <AlertDialogPrimitive.Cancel asChild>
                      <Button type="button" variant="outline" disabled={freezeSubmitting}>
                        Cancel — record expenses
                      </Button>
                    </AlertDialogPrimitive.Cancel>
                    <Button
                      type="button"
                      variant="destructive"
                      disabled={freezeSubmitting}
                      onClick={() => void handleConfirmFreezeAnyway()}
                    >
                      <Lock className="h-3.5 w-3.5" />
                      <span>{freezeSubmitting ? 'Freezing...' : 'Freeze anyway'}</span>
                    </Button>
                  </div>
                </>
              );
            })()}
          </AlertDialogPrimitive.Content>
        </AlertDialogPrimitive.Portal>
      </AlertDialogPrimitive.Root>
    </div>
  );
}
