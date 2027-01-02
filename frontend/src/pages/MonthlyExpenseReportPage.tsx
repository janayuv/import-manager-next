import * as React from 'react';
import {
  AlertTriangle,
  BarChart3,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  FileSpreadsheet,
  Plus,
  RefreshCw,
  Settings2,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react';
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { SkeletonTable } from '@/components/ui/skeleton';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useAuth } from '@/contexts/AuthContext';
import {
  exportMonthlyExpenseExcel,
  ledgerColumnHeader,
} from '@/lib/monthly-expense-export';
import {
  formatPaiseINR,
  reportsService,
  type MonthlyExpenseExportEntry,
  type MonthlyExpenseLedgerMapping,
  type MonthlyExpenseReport,
} from '@/services/expense-service';

const MONTH_NAMES = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
];

const LEDGER_OPTIONS: Array<{ key: string; label: string }> = [
  { key: 'AIR_FREIGHT', label: 'AIR Freight' },
  { key: 'SEA_FREIGHT', label: 'SEA Freight' },
  { key: 'CLEARING', label: 'Clearing Charges' },
  { key: 'LINER', label: 'Liner Charges' },
  { key: 'CFS', label: 'CFS Charges' },
  { key: 'WAREHOUSE', label: 'Warehouse Charges' },
  { key: 'TRANSPORTATION', label: 'Transportation' },
  { key: 'EXPORT_CLEARANCE', label: 'Export Clearance' },
  { key: 'OTHER', label: 'Other / Unmapped' },
];

function getPreviousMonth(): { year: number; month: number } {
  const now = new Date();
  const prev = new Date(now.getFullYear(), now.getMonth() - 1, 1);
  return { year: prev.getFullYear(), month: prev.getMonth() + 1 };
}

async function captureChartSvgToPngBase64(container: HTMLElement | null): Promise<string | undefined> {
  if (!container) return undefined;
  const svg = container.querySelector('svg');
  if (!svg) return undefined;
  try {
    const serializer = new XMLSerializer();
    const svgStr = serializer.serializeToString(svg);
    const svgBlob = new Blob([svgStr], { type: 'image/svg+xml;charset=utf-8' });
    const url = URL.createObjectURL(svgBlob);
    const img = new Image();
    const rect = svg.getBoundingClientRect();
    const width = Math.max(600, Math.round(rect.width || 720));
    const height = Math.max(260, Math.round(rect.height || 300));
    const dataUrl = await new Promise<string | undefined>((resolve) => {
      img.onload = () => {
        const canvas = document.createElement('canvas');
        canvas.width = width * 2;
        canvas.height = height * 2;
        const ctx = canvas.getContext('2d');
        if (!ctx) {
          URL.revokeObjectURL(url);
          resolve(undefined);
          return;
        }
        ctx.fillStyle = '#ffffff';
        ctx.fillRect(0, 0, canvas.width, canvas.height);
        ctx.scale(2, 2);
        ctx.drawImage(img, 0, 0, width, height);
        URL.revokeObjectURL(url);
        resolve(canvas.toDataURL('image/png'));
      };
      img.onerror = () => {
        URL.revokeObjectURL(url);
        resolve(undefined);
      };
      img.src = url;
    });
    return dataUrl;
  } catch {
    return undefined;
  }
}

export function MonthlyExpenseReportPage() {
  const { hasPermission } = useAuth();
  const canWrite = hasPermission('data.write');

  const initialPeriod = React.useMemo(() => getPreviousMonth(), []);
  const [year, setYear] = React.useState(initialPeriod.year);
  const [month, setMonth] = React.useState(initialPeriod.month);
  const [monthsCount, setMonthsCount] = React.useState(4);
  const [amountBasis, setAmountBasis] = React.useState<'gross' | 'basic' | 'net'>('gross');
  const [dateBasis, setDateBasis] = React.useState<'invoice_date' | 'delivery_date'>('invoice_date');
  const [attributionMode, setAttributionMode] = React.useState<'billing_party' | 'service_provider'>('billing_party');

  const [loading, setLoading] = React.useState(false);
  const [exporting, setExporting] = React.useState(false);
  const [activeTab, setActiveTab] = React.useState('analysis');
  const chartContainerRef = React.useRef<HTMLDivElement | null>(null);

  const [report, setReport] = React.useState<MonthlyExpenseReport>({
    year: initialPeriod.year,
    month: initialPeriod.month,
    monthLabel: `${MONTH_NAMES[initialPeriod.month - 1]}-${initialPeriod.year}`,
    monthsCount: 4,
    amountBasis: 'gross',
    dateBasis: 'invoice_date',
    attributionMode: 'billing_party',
    periods: [],
    analysisRows: [],
    providerSheets: [],
    unmappedTypes: [],
    selectedMonthImportTotalPaise: 0,
    selectedMonthExportTotalPaise: 0,
    selectedMonthGrandTotalPaise: 0,
    reconciled: true,
  });

  // Ledger Mapping Dialog
  const [mappingOpen, setMappingOpen] = React.useState(false);
  const [mappings, setMappings] = React.useState<MonthlyExpenseLedgerMapping[]>([]);
  const [draftMappings, setDraftMappings] = React.useState<Record<string, string>>({});
  const [savingMappings, setSavingMappings] = React.useState(false);

  // Optional Monthly Inputs Dialog (Sales, Remarks, Export Clearance)
  const [optionalOpen, setOptionalOpen] = React.useState(false);
  const [draftSalesInr, setDraftSalesInr] = React.useState('');
  const [draftRemarks, setDraftRemarks] = React.useState<Record<string, string>>({});
  const [savingMeta, setSavingMeta] = React.useState(false);
  const [exportForm, setExportForm] = React.useState({
    id: '',
    supplierName: '',
    invoiceNo: '',
    material: '',
    forwarderName: '',
    amountInr: '',
    remarks: '',
  });
  const [savingExport, setSavingExport] = React.useState(false);

  const loadReport = React.useCallback(async () => {
    setLoading(true);
    try {
      const data = await reportsService.getMonthlyExpenseReport({
        year,
        month,
        monthsCount,
        amountBasis,
        dateBasis,
        attributionMode,
      });
      setReport(data);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [year, month, monthsCount, amountBasis, dateBasis, attributionMode]);

  React.useEffect(() => {
    void loadReport();
  }, [loadReport]);

  React.useEffect(() => {
    if (
      activeTab !== 'analysis' &&
      !report.providerSheets.some((ps) => ps.providerId === activeTab)
    ) {
      setActiveTab('analysis');
    }
  }, [activeTab, report.providerSheets]);

  const shiftMonth = (delta: number) => {
    const d = new Date(year, month - 1 + delta, 1);
    setYear(d.getFullYear());
    setMonth(d.getMonth() + 1);
  };

  const openMappingDialog = async () => {
    try {
      const list = await reportsService.listMonthlyExpenseLedgerMappings();
      setMappings(list);
      const nextDraft: Record<string, string> = {};
      for (const m of list) {
        nextDraft[m.expenseTypeId] = m.ledgerKey || '';
      }
      setDraftMappings(nextDraft);
      setMappingOpen(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const saveMappings = async () => {
    setSavingMappings(true);
    try {
      await reportsService.saveMonthlyExpenseLedgerMappings({
        mappings: mappings.map((m) => ({
          expenseTypeId: m.expenseTypeId,
          ledgerKey: draftMappings[m.expenseTypeId] ?? '',
        })),
      });
      toast.success('Ledger mappings saved');
      setMappingOpen(false);
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingMappings(false);
    }
  };

  const openOptionalDialog = () => {
    const selPeriod = report.periods[report.periods.length - 1];
    setDraftSalesInr(
      selPeriod && selPeriod.hasSales ? String(Math.round(selPeriod.salesPaise / 100)) : '',
    );
    const rem: Record<string, string> = {};
    for (const r of report.analysisRows) {
      if (r.remark) rem[r.ledgerKey] = r.remark;
    }
    setDraftRemarks(rem);
    setExportForm({
      id: '',
      supplierName: '',
      invoiceNo: '',
      material: '',
      forwarderName: '',
      amountInr: '',
      remarks: '',
    });
    setOptionalOpen(true);
  };

  const savePeriodMeta = async () => {
    const parsedSales = draftSalesInr.trim() ? Number.parseFloat(draftSalesInr) : 0;
    if (!Number.isFinite(parsedSales) || parsedSales < 0) {
      toast.error('Enter a valid non-negative Sales amount');
      return;
    }
    setSavingMeta(true);
    try {
      await reportsService.saveMonthlyExpensePeriodMeta({
        year,
        month,
        salesPaise: Math.round(parsedSales * 100),
        remarks: draftRemarks,
      });
      toast.success('Monthly Sales & remarks saved');
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingMeta(false);
    }
  };

  const handleSaveExportEntry = async () => {
    const amt = Number.parseFloat(exportForm.amountInr);
    if (!Number.isFinite(amt) || amt <= 0) {
      toast.error('Freight Value must be greater than zero');
      return;
    }
    setSavingExport(true);
    try {
      await reportsService.upsertMonthlyExpenseExportEntry({
        id: exportForm.id || undefined,
        year,
        month,
        supplierName: exportForm.supplierName,
        invoiceNo: exportForm.invoiceNo,
        material: exportForm.material,
        forwarderName: exportForm.forwarderName,
        amountPaise: Math.round(amt * 100),
        remarks: exportForm.remarks,
      });
      toast.success(exportForm.id ? 'Export entry updated' : 'Export entry added');
      setExportForm({
        id: '',
        supplierName: '',
        invoiceNo: '',
        material: '',
        forwarderName: '',
        amountInr: '',
        remarks: '',
      });
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingExport(false);
    }
  };

  const handleDeleteExportEntry = async (id: string) => {
    try {
      await reportsService.deleteMonthlyExpenseExportEntry(id);
      toast.success('Export entry removed');
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleExportExcel = async () => {
    setExporting(true);
    try {
      const chartPngBase64 = await captureChartSvgToPngBase64(chartContainerRef.current);
      await exportMonthlyExpenseExcel(report, { chartPngBase64 });
      toast.success('Monthly Expense Report exported (.xlsx)');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setExporting(false);
    }
  };

  const selectedPeriod = report.periods[report.periods.length - 1];
  const prevPeriod = report.periods.length >= 2 ? report.periods[report.periods.length - 2] : undefined;
  const momDeltaPct =
    prevPeriod && prevPeriod.totalPaise > 0
      ? ((report.selectedMonthGrandTotalPaise - prevPeriod.totalPaise) / prevPeriod.totalPaise) * 100
      : null;

  const allSelectedExportEntries = React.useMemo(() => {
    const list: MonthlyExpenseExportEntry[] = [];
    for (const ps of report.providerSheets) {
      for (const er of ps.exportRows ?? []) {
        list.push(er);
      }
    }
    return list;
  }, [report.providerSheets]);

  const chartData = React.useMemo(
    () =>
      (report.periods ?? []).map((p) => ({
        name: p.label,
        total: Math.round((p.totalPaise ?? 0) / 100),
      })),
    [report.periods],
  );

  const yearOptions = React.useMemo(() => {
    const cur = new Date().getFullYear();
    return Array.from({ length: 7 }, (_, i) => cur - 3 + i);
  }, []);

  return (
    <div className="space-y-5">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="text-2xl font-bold tracking-tight">Monthly Expense Report</h1>
            {report.reconciled && (
              <Badge variant="outline" className="gap-1 border-emerald-300 bg-emerald-50 text-emerald-700 dark:bg-emerald-950/40 dark:text-emerald-300">
                <CheckCircle2 className="h-3 w-3" />
                Reconciled
              </Badge>
            )}
          </div>
          <p className="text-sm text-muted-foreground">
            {report.monthLabel} · Basis: <span className="font-medium uppercase">{amountBasis}</span> ·{' '}
            {dateBasis === 'invoice_date' ? 'Expense Invoice Date' : 'Shipment Delivery Date'} ·{' '}
            {attributionMode === 'billing_party' ? 'By Billing Party (CHA)' : 'By Original Provider'}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center rounded-md border bg-background">
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label="Previous month"
              onClick={() => shiftMonth(-1)}
            >
              <ChevronLeft className="h-4 w-4" />
            </Button>
            <Select value={String(month)} onValueChange={(v) => setMonth(Number(v))}>
              <SelectTrigger className="w-[130px] border-0 shadow-none" aria-label="Select month">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {MONTH_NAMES.map((name, idx) => (
                  <SelectItem key={name} value={String(idx + 1)}>
                    {name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select value={String(year)} onValueChange={(v) => setYear(Number(v))}>
              <SelectTrigger className="w-[86px] border-0 shadow-none" aria-label="Select year">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {yearOptions.map((y) => (
                  <SelectItem key={y} value={String(y)}>
                    {y}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label="Next month"
              onClick={() => shiftMonth(1)}
            >
              <ChevronRight className="h-4 w-4" />
            </Button>
          </div>

          <Button type="button" variant="outline" onClick={() => void loadReport()} disabled={loading}>
            <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            Refresh
          </Button>

          <Button type="button" variant="outline" onClick={() => void openMappingDialog()}>
            <Settings2 className="h-4 w-4" />
            Ledger Mapping
            {report.unmappedTypes.length > 0 && (
              <Badge variant="destructive" className="ml-1 px-1.5 py-0 text-[10px]">
                {report.unmappedTypes.length}
              </Badge>
            )}
          </Button>

          {canWrite && (
            <Button type="button" variant="outline" onClick={openOptionalDialog}>
              <SlidersHorizontal className="h-4 w-4" />
              Optional Inputs
            </Button>
          )}

          <Button type="button" onClick={() => void handleExportExcel()} disabled={exporting || loading}>
            <FileSpreadsheet className="h-4 w-4" />
            {exporting ? 'Exporting...' : 'Export Excel (.xlsx)'}
          </Button>
        </div>
      </div>

      {/* Controls Strip */}
      <Card>
        <CardContent className="grid gap-3 pt-4 sm:grid-cols-2 lg:grid-cols-4">
          <div className="space-y-1">
            <Label htmlFor="mer-window">Trend Window</Label>
            <Select value={String(monthsCount)} onValueChange={(v) => setMonthsCount(Number(v))}>
              <SelectTrigger id="mer-window">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="3">3 Months</SelectItem>
                <SelectItem value="4">4 Months (Default)</SelectItem>
                <SelectItem value="6">6 Months</SelectItem>
                <SelectItem value="12">12 Months</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="mer-amount-basis">Amount Basis</Label>
            <Select
              value={amountBasis}
              onValueChange={(v) => setAmountBasis(v as 'gross' | 'basic' | 'net')}
            >
              <SelectTrigger id="mer-amount-basis">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="gross">Gross (Incl. GST)</SelectItem>
                <SelectItem value="basic">Basic (Excl. GST)</SelectItem>
                <SelectItem value="net">Net Payable (After TDS)</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="mer-date-basis">Month Date Basis</Label>
            <Select
              value={dateBasis}
              onValueChange={(v) => setDateBasis(v as 'invoice_date' | 'delivery_date')}
            >
              <SelectTrigger id="mer-date-basis">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="invoice_date">Expense Invoice Date</SelectItem>
                <SelectItem value="delivery_date">Shipment Delivery Date</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="mer-attribution">CHA Attribution</Label>
            <Select
              value={attributionMode}
              onValueChange={(v) => setAttributionMode(v as 'billing_party' | 'service_provider')}
            >
              <SelectTrigger id="mer-attribution">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="billing_party">By Billing Party (CHA)</SelectItem>
                <SelectItem value="service_provider">By Original Provider</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </CardContent>
      </Card>

      {/* Unmapped Expense Types Warning */}
      {report.unmappedTypes.length > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
          <div className="flex items-center gap-2">
            <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600" />
            <span>
              <strong>{report.unmappedTypes.length} unmapped expense type{report.unmappedTypes.length === 1 ? '' : 's'}</strong>{' '}
              ({report.unmappedTypes.map((u) => u.expenseTypeName).join(', ')}) grouped under{' '}
              <strong>Other / Unmapped</strong>.
            </span>
          </div>
          {canWrite && (
            <Button type="button" size="sm" variant="outline" onClick={() => void openMappingDialog()}>
              Configure Mapping
            </Button>
          )}
        </div>
      )}

      {/* KPI Strip */}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="text-xs">Total Spend ({selectedPeriod?.label ?? report.monthLabel})</CardDescription>
            <CardTitle className="text-2xl font-mono">
              ₹{formatPaiseINR(report.selectedMonthGrandTotalPaise)}
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            {momDeltaPct !== null ? (
              <span>
                {momDeltaPct >= 0 ? '+' : ''}
                {momDeltaPct.toFixed(1)}% vs {prevPeriod?.label}
              </span>
            ) : (
              <span>No prior month baseline</span>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="text-xs">Import Expenses</CardDescription>
            <CardTitle className="text-2xl font-mono">
              ₹{formatPaiseINR(report.selectedMonthImportTotalPaise)}
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            {report.providerSheets.length} active provider{report.providerSheets.length === 1 ? '' : 's'}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="text-xs">Export Clearance</CardDescription>
            <CardTitle className="text-2xl font-mono">
              ₹{formatPaiseINR(report.selectedMonthExportTotalPaise)}
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            {allSelectedExportEntries.length > 0
              ? `${allSelectedExportEntries.length} export entr${allSelectedExportEntries.length === 1 ? 'y' : 'ies'}`
              : 'Optional'}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="text-xs">Expense % of Sales</CardDescription>
            <CardTitle className="text-2xl font-mono">
              {selectedPeriod?.hasSales && selectedPeriod.expensePctOfSales !== null
                ? `${selectedPeriod.expensePctOfSales.toFixed(1)}%`
                : '—'}
            </CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            {selectedPeriod?.hasSales ? (
              <span>Sales: ₹{formatPaiseINR(selectedPeriod.salesPaise)}</span>
            ) : canWrite ? (
              <button
                type="button"
                className="text-primary hover:underline cursor-pointer"
                onClick={openOptionalDialog}
              >
                Add monthly Sales (optional)
              </button>
            ) : (
              <span>Sales not entered</span>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Tabbed Report Workspace */}
      <Tabs value={activeTab} onValueChange={setActiveTab}>
        <TabsList className="flex-wrap h-auto gap-1">
          <TabsTrigger value="analysis">Analysis</TabsTrigger>
          {report.providerSheets.map((ps) => (
            <TabsTrigger key={ps.providerId} value={ps.providerId} className="gap-1.5">
              <span>{ps.providerName}</span>
              <span className="text-[10px] font-mono text-muted-foreground">
                ₹{formatPaiseINR(ps.importTotalPaise + ps.exportTotalPaise)}
              </span>
            </TabsTrigger>
          ))}
        </TabsList>

        <TabsContent value="analysis" className="mt-4 space-y-4">
          {chartData.length > 0 && (
            <Card>
              <CardHeader className="pb-2">
                <CardTitle className="flex items-center gap-2 text-base">
                  <BarChart3 className="h-4 w-4 text-primary" />
                  Monthly Logistics Spend Trend
                </CardTitle>
              </CardHeader>
              <CardContent>
                <div className="h-64 w-full" ref={chartContainerRef}>
                  <ResponsiveContainer width="100%" height="100%">
                    <BarChart data={chartData}>
                      <CartesianGrid strokeDasharray="3 3" />
                      <XAxis dataKey="name" tick={{ fontSize: 12 }} />
                      <YAxis tick={{ fontSize: 11 }} />
                      <Tooltip formatter={(val: number) => [`₹${val.toLocaleString('en-IN')}`, 'Total']} />
                      <Bar dataKey="total" name="Total Spend (₹)" fill="#1f4e78" radius={[4, 4, 0, 0]} />
                    </BarChart>
                  </ResponsiveContainer>
                </div>
              </CardContent>
            </Card>
          )}

          <Card>
            <CardContent className="p-0">
              {loading ? (
                <div className="p-4">
                  <SkeletonTable rows={8} cols={6} />
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="min-w-[180px]">Ledger</TableHead>
                        {report.periods.map((p) => (
                          <TableHead key={p.key} className="text-right min-w-[115px]">
                            {p.label}
                          </TableHead>
                        ))}
                        <TableHead className="min-w-[220px]">Remarks</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {report.analysisRows.map((row) => (
                        <TableRow key={row.ledgerKey}>
                          <TableCell className="font-medium">{row.ledgerLabel}</TableCell>
                          {report.periods.map((p) => (
                            <TableCell key={p.key} className="text-right font-mono">
                              {formatPaiseINR(row.valuesByMonth?.[p.key] ?? 0)}
                            </TableCell>
                          ))}
                          <TableCell className="text-xs text-muted-foreground">{row.remark || '—'}</TableCell>
                        </TableRow>
                      ))}
                      <TableRow className="bg-muted/60 font-bold">
                        <TableCell>Total</TableCell>
                        {report.periods.map((p) => (
                          <TableCell key={p.key} className="text-right font-mono">
                            {formatPaiseINR(p.totalPaise)}
                          </TableCell>
                        ))}
                        <TableCell />
                      </TableRow>
                      <TableRow className="bg-muted/30">
                        <TableCell className="font-medium">Sales</TableCell>
                        {report.periods.map((p) => (
                          <TableCell key={p.key} className="text-right font-mono">
                            {p.hasSales ? formatPaiseINR(p.salesPaise) : '—'}
                          </TableCell>
                        ))}
                        <TableCell />
                      </TableRow>
                      <TableRow>
                        <TableCell className="font-medium">% of Sales</TableCell>
                        {report.periods.map((p) => (
                          <TableCell key={p.key} className="text-right font-mono font-semibold">
                            {p.hasSales && p.expensePctOfSales !== null
                              ? `${p.expensePctOfSales.toFixed(1)}%`
                              : '—'}
                          </TableCell>
                        ))}
                        <TableCell />
                      </TableRow>
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {report.providerSheets.map((ps) => {
          const showLineTotal = (ps.activeLedgers?.length ?? 0) >= 2;
          return (
            <TabsContent key={ps.providerId} value={ps.providerId} className="mt-4 space-y-4">
              {ps.rows.length > 0 && (
                <Card>
                  <CardHeader className="pb-2">
                    <CardTitle className="text-base">{ps.providerName} — Import Shipments</CardTitle>
                  </CardHeader>
                  <CardContent className="p-0">
                    <div className="overflow-x-auto">
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>Supplier</TableHead>
                            <TableHead>Invoice No</TableHead>
                            <TableHead>Material</TableHead>
                            <TableHead className="text-center">Type</TableHead>
                            {ps.activeLedgers.map((lk) => (
                              <TableHead key={lk} className="text-right">
                                {ledgerColumnHeader(lk)}
                              </TableHead>
                            ))}
                            {showLineTotal && <TableHead className="text-right">Line Total (₹)</TableHead>}
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {ps.rows.map((r) => (
                            <TableRow key={`${ps.providerId}-${r.shipmentId}`}>
                              <TableCell className="font-medium">{r.supplierName}</TableCell>
                              <TableCell className="font-mono text-xs">{r.invoiceNo}</TableCell>
                              <TableCell>{r.material}</TableCell>
                              <TableCell className="text-center">
                                <Badge variant="secondary" className="font-mono text-[11px]">
                                  {r.cargoType}
                                </Badge>
                              </TableCell>
                              {ps.activeLedgers.map((lk) => {
                                const val = r.chargesByLedger?.[lk] ?? 0;
                                return (
                                  <TableCell key={lk} className="text-right font-mono">
                                    {val !== 0 ? formatPaiseINR(val) : ''}
                                  </TableCell>
                                );
                              })}
                              {showLineTotal && (
                                <TableCell className="text-right font-mono font-semibold">
                                  {formatPaiseINR(r.lineTotalPaise)}
                                </TableCell>
                              )}
                            </TableRow>
                          ))}
                          <TableRow className="bg-muted/60 font-bold">
                            <TableCell colSpan={4}>TOTALS</TableCell>
                            {ps.activeLedgers.map((lk) => (
                              <TableCell key={lk} className="text-right font-mono">
                                {formatPaiseINR(ps.totalsByLedger?.[lk] ?? 0)}
                              </TableCell>
                            ))}
                            {showLineTotal && (
                              <TableCell className="text-right font-mono">
                                {formatPaiseINR(ps.importTotalPaise)}
                              </TableCell>
                            )}
                          </TableRow>
                        </TableBody>
                      </Table>
                    </div>
                  </CardContent>
                </Card>
              )}

              {(ps.exportRows?.length ?? 0) > 0 && (
                <Card>
                  <CardHeader className="pb-2">
                    <CardTitle className="text-base">Export Shipments</CardTitle>
                  </CardHeader>
                  <CardContent className="p-0">
                    <div className="overflow-x-auto">
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>Supplier</TableHead>
                            <TableHead>Invoice No</TableHead>
                            <TableHead>Material</TableHead>
                            <TableHead className="text-center">Type</TableHead>
                            <TableHead>Forwarder</TableHead>
                            <TableHead className="text-right">Freight Value (₹)</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {ps.exportRows.map((er) => (
                            <TableRow key={er.id}>
                              <TableCell className="font-medium">{er.supplierName}</TableCell>
                              <TableCell className="font-mono text-xs">{er.invoiceNo}</TableCell>
                              <TableCell>{er.material}</TableCell>
                              <TableCell className="text-center">
                                <Badge variant="outline">Export</Badge>
                              </TableCell>
                              <TableCell>{er.forwarderName}</TableCell>
                              <TableCell className="text-right font-mono">
                                {formatPaiseINR(er.amountPaise)}
                              </TableCell>
                            </TableRow>
                          ))}
                          <TableRow className="bg-muted/60 font-bold">
                            <TableCell colSpan={5} className="text-right">
                              Total
                            </TableCell>
                            <TableCell className="text-right font-mono">
                              {formatPaiseINR(ps.exportTotalPaise)}
                            </TableCell>
                          </TableRow>
                        </TableBody>
                      </Table>
                    </div>
                  </CardContent>
                </Card>
              )}
            </TabsContent>
          );
        })}
      </Tabs>

      {/* Ledger Mapping Dialog */}
      <Dialog open={mappingOpen} onOpenChange={setMappingOpen}>
        <DialogContent className="max-w-2xl max-h-[85vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>Expense Type to Analysis Ledger Mapping</DialogTitle>
            <DialogDescription>
              Override how expense types roll up into the 8 Analysis ledgers. Leave on Auto to use keyword matching.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2 py-2">
            {mappings.map((m) => (
              <div
                key={m.expenseTypeId}
                className="flex items-center justify-between gap-3 rounded-md border px-3 py-2"
              >
                <div className="min-w-0">
                  <div className="font-medium text-sm truncate">{m.expenseTypeName}</div>
                  <div className="text-xs text-muted-foreground">
                    Auto-detected:{' '}
                    <span className="font-mono">
                      {LEDGER_OPTIONS.find((o) => o.key === m.autoLedgerKey)?.label ?? m.autoLedgerKey}
                    </span>
                  </div>
                </div>
                <Select
                  value={draftMappings[m.expenseTypeId] || 'AUTO'}
                  onValueChange={(v) =>
                    setDraftMappings((prev) => ({
                      ...prev,
                      [m.expenseTypeId]: v === 'AUTO' ? '' : v,
                    }))
                  }
                >
                  <SelectTrigger className="w-[210px]">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="AUTO">Auto ({m.autoLedgerKey})</SelectItem>
                    {LEDGER_OPTIONS.map((opt) => (
                      <SelectItem key={opt.key} value={opt.key}>
                        {opt.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            ))}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setMappingOpen(false)}>
              Cancel
            </Button>
            <Button type="button" onClick={() => void saveMappings()} disabled={savingMappings || !canWrite}>
              {savingMappings ? 'Saving...' : 'Save Mappings'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Optional Monthly Inputs Dialog */}
      <Dialog open={optionalOpen} onOpenChange={setOptionalOpen}>
        <DialogContent className="max-w-2xl max-h-[85vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>Optional Monthly Inputs ({report.monthLabel})</DialogTitle>
            <DialogDescription>
              Optionally enter monthly Sales, Analysis remarks, or Export Clearance shipments for this period.
            </DialogDescription>
          </DialogHeader>
          <Tabs defaultValue="meta">
            <TabsList>
              <TabsTrigger value="meta">Sales &amp; Remarks</TabsTrigger>
              <TabsTrigger value="exports">Export Clearance ({allSelectedExportEntries.length})</TabsTrigger>
            </TabsList>

            <TabsContent value="meta" className="space-y-4 pt-3">
              <div className="space-y-1.5">
                <Label htmlFor="mer-opt-sales">Monthly Sales (INR)</Label>
                <Input
                  id="mer-opt-sales"
                  type="number"
                  min="0"
                  placeholder="Leave blank if not tracked"
                  value={draftSalesInr}
                  onChange={(e) => setDraftSalesInr(e.target.value)}
                />
              </div>
              <div className="space-y-2">
                <Label>Analysis Remarks (per Ledger)</Label>
                {LEDGER_OPTIONS.filter((o) => o.key !== 'OTHER').map((opt) => (
                  <div key={opt.key} className="grid grid-cols-3 items-center gap-2">
                    <span className="text-xs font-medium">{opt.label}</span>
                    <Input
                      className="col-span-2 h-8 text-xs"
                      placeholder="Optional note..."
                      value={draftRemarks[opt.key] ?? ''}
                      onChange={(e) =>
                        setDraftRemarks((prev) => ({ ...prev, [opt.key]: e.target.value }))
                      }
                    />
                  </div>
                ))}
              </div>
              <DialogFooter>
                <Button type="button" onClick={() => void savePeriodMeta()} disabled={savingMeta}>
                  {savingMeta ? 'Saving...' : 'Save Sales & Remarks'}
                </Button>
              </DialogFooter>
            </TabsContent>

            <TabsContent value="exports" className="space-y-4 pt-3">
              <div className="grid gap-2 sm:grid-cols-2">
                <Input
                  placeholder="Supplier (e.g. INZI Controls - Korea)"
                  value={exportForm.supplierName}
                  onChange={(e) => setExportForm((p) => ({ ...p, supplierName: e.target.value }))}
                />
                <Input
                  placeholder="Invoice No"
                  value={exportForm.invoiceNo}
                  onChange={(e) => setExportForm((p) => ({ ...p, invoiceNo: e.target.value }))}
                />
                <Input
                  placeholder="Material / Description"
                  value={exportForm.material}
                  onChange={(e) => setExportForm((p) => ({ ...p, material: e.target.value }))}
                />
                <Input
                  placeholder="Forwarder (e.g. Movemax)"
                  value={exportForm.forwarderName}
                  onChange={(e) => setExportForm((p) => ({ ...p, forwarderName: e.target.value }))}
                />
                <Input
                  type="number"
                  min="0"
                  placeholder="Freight Value (INR)"
                  value={exportForm.amountInr}
                  onChange={(e) => setExportForm((p) => ({ ...p, amountInr: e.target.value }))}
                />
                <Button type="button" onClick={() => void handleSaveExportEntry()} disabled={savingExport}>
                  <Plus className="h-4 w-4" />
                  {exportForm.id ? 'Update Entry' : 'Add Export Entry'}
                </Button>
              </div>

              {allSelectedExportEntries.length > 0 && (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Invoice No</TableHead>
                      <TableHead>Forwarder</TableHead>
                      <TableHead className="text-right">Value (₹)</TableHead>
                      <TableHead className="w-16" />
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {allSelectedExportEntries.map((er) => (
                      <TableRow key={er.id}>
                        <TableCell className="font-mono text-xs">{er.invoiceNo}</TableCell>
                        <TableCell>{er.forwarderName || 'Export Clearance'}</TableCell>
                        <TableCell className="text-right font-mono">
                          {formatPaiseINR(er.amountPaise)}
                        </TableCell>
                        <TableCell>
                          <Button
                            type="button"
                            size="icon"
                            variant="ghost"
                            aria-label={`Delete ${er.invoiceNo}`}
                            onClick={() => void handleDeleteExportEntry(er.id)}
                          >
                            <Trash2 className="h-4 w-4 text-destructive" />
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </TabsContent>
          </Tabs>
        </DialogContent>
      </Dialog>
    </div>
  );
}
