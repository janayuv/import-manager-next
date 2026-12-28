import * as React from 'react';
import {
  AlertTriangle,
  Check,
  ChevronLeft,
  ChevronRight,
  EyeOff,
  FileSpreadsheet,
  Filter,
  Layers,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Label } from '@/components/ui/label';
import { Input } from '@/components/ui/input';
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
import { exportMonthlyImportExcel } from '@/lib/monthly-import-export';
import {
  reportsService,
  type MonthlyImportAnnexureRow,
  type MonthlyImportReport,
} from '@/services/expense-service';
import { optionsService } from '@/services/master-service';
import { paymentPOService, type CompanyBankAccount } from '@/services/payment-po-service';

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

function getPreviousMonth(): { year: number; month: number } {
  const now = new Date();
  const prev = new Date(now.getFullYear(), now.getMonth() - 1, 1);
  return { year: prev.getFullYear(), month: prev.getMonth() + 1 };
}

function formatAmount(val: number): string {
  return Number(val || 0).toLocaleString('en-US', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

function formatInvoiceDate(raw: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec((raw ?? '').trim());
  return m ? `${m[3]}-${m[2]}-${m[1]}` : raw || '—';
}

export function MonthlyImportReportPage() {
  const { hasPermission } = useAuth();
  const canWrite = hasPermission('data.write');

  const initialPeriod = React.useMemo(() => getPreviousMonth(), []);
  const [year, setYear] = React.useState(initialPeriod.year);
  const [month, setMonth] = React.useState(initialPeriod.month);

  const [loading, setLoading] = React.useState(false);
  const [exporting, setExporting] = React.useState(false);
  const [confirmExportOpen, setConfirmExportOpen] = React.useState(false);
  const [report, setReport] = React.useState<MonthlyImportReport>({
    year: initialPeriod.year,
    month: initialPeriod.month,
    monthLabel: `${MONTH_NAMES[initialPeriod.month - 1]}-${initialPeriod.year}`,
    totalInvoices: 0,
    unconfirmedCount: 0,
    excludedCount: 0,
    excludedCategories: [],
    rows: [],
    summary: [],
    grandTotals: [],
    missingDate: [],
    excluded: [],
  });

  // Excluded categories dialog state
  const [catDialogOpen, setCatDialogOpen] = React.useState(false);
  const [batchModalOpen, setBatchModalOpen] = React.useState(false);
  const [batchTitle, setBatchTitle] = React.useState('');
  const [batchNotes, setBatchNotes] = React.useState('');
  const [batchBankId, setBatchBankId] = React.useState('');
  const [batchBanks, setBatchBanks] = React.useState<CompanyBankAccount[]>([]);
  const [creatingBatch, setCreatingBatch] = React.useState(false);
  const [draftExcludedCats, setDraftExcludedCats] = React.useState<string[]>([]);
  const [newCatInput, setNewCatInput] = React.useState('');
  const [knownCategories, setKnownCategories] = React.useState<string[]>([]);
  const [savingCats, setSavingCats] = React.useState(false);
  const [togglingExclusionId, setTogglingExclusionId] = React.useState<string | null>(null);

  // Client-side screen filters (never affect Excel export)
  const [search, setSearch] = React.useState('');
  const [supplierFilter, setSupplierFilter] = React.useState('all');
  const [currencyFilter, setCurrencyFilter] = React.useState('all');

  // Inline description editing state
  const [editingShipmentId, setEditingShipmentId] = React.useState<string | null>(null);
  const [editingText, setEditingText] = React.useState('');
  const [savingDesc, setSavingDesc] = React.useState(false);

  const loadReport = React.useCallback(async () => {
    setLoading(true);
    try {
      const data = await reportsService.getMonthlyImportReport({ year, month });
      setReport({
        ...data,
        excludedCount: data.excludedCount ?? 0,
        excludedCategories: data.excludedCategories ?? [],
        rows: data.rows ?? [],
        summary: data.summary ?? [],
        grandTotals: data.grandTotals ?? [],
        missingDate: data.missingDate ?? [],
        excluded: data.excluded ?? [],
      });
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load monthly import report');
    } finally {
      setLoading(false);
    }
  }, [year, month]);

  React.useEffect(() => {
    setEditingShipmentId(null);
    void loadReport();
  }, [loadReport]);

  const shiftMonth = (delta: number) => {
    const next = new Date(year, month - 1 + delta, 1);
    setYear(next.getFullYear());
    setMonth(next.getMonth() + 1);
  };

  const supplierOptions = React.useMemo(() => {
    const set = new Set<string>();
    for (const r of report.rows) {
      if (r.supplierName) set.add(r.supplierName);
    }
    return Array.from(set).sort((a, b) => a.localeCompare(b));
  }, [report.rows]);

  const currencyOptions = React.useMemo(() => {
    const set = new Set<string>();
    for (const r of report.rows) {
      if (r.currency) set.add(r.currency);
    }
    return Array.from(set).sort();
  }, [report.rows]);

  const filteredRows = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return report.rows.filter((r) => {
      if (supplierFilter !== 'all' && r.supplierName !== supplierFilter) return false;
      if (currencyFilter !== 'all' && r.currency !== currencyFilter) return false;
      if (q) {
        const desc = (r.descriptionConfirmed ? r.description : r.suggestedDescription || '').toLowerCase();
        const hit =
          r.supplierName.toLowerCase().includes(q) ||
          r.invoiceNumber.toLowerCase().includes(q) ||
          desc.includes(q);
        if (!hit) return false;
      }
      return true;
    });
  }, [report.rows, search, supplierFilter, currencyFilter]);

  const filteredSummary = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return report.summary.filter((s) => {
      if (supplierFilter !== 'all' && s.supplierName !== supplierFilter) return false;
      if (currencyFilter !== 'all' && s.currency !== currencyFilter) return false;
      if (q && !s.supplierName.toLowerCase().includes(q) && !s.currency.toLowerCase().includes(q)) {
        return false;
      }
      return true;
    });
  }, [report.summary, search, supplierFilter, currencyFilter]);

  const filteredExcluded = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return report.excluded.filter((ex) => {
      if (supplierFilter !== 'all' && ex.supplierName !== supplierFilter) return false;
      if (currencyFilter !== 'all' && ex.currency !== currencyFilter) return false;
      if (q) {
        const hit =
          ex.supplierName.toLowerCase().includes(q) ||
          ex.invoiceNumber.toLowerCase().includes(q) ||
          ex.goodsCategory.toLowerCase().includes(q) ||
          ex.description.toLowerCase().includes(q);
        if (!hit) return false;
      }
      return true;
    });
  }, [report.excluded, search, supplierFilter, currencyFilter]);

  const openCategoriesDialog = async () => {
    setDraftExcludedCats([...(report.excludedCategories ?? [])]);
    setNewCatInput('');
    setCatDialogOpen(true);
    try {
      const opts = await optionsService.listAll();
      const catOpts = (opts?.categories ?? []).map((o) => o.value).filter(Boolean);
      setKnownCategories(catOpts);
    } catch {
      // Ignore if options fetch fails; user can still type custom categories
    }
  };

  const addDraftCategory = (raw: string) => {
    const trimmed = raw.trim();
    if (!trimmed) return;
    if (draftExcludedCats.some((c) => c.toLowerCase() === trimmed.toLowerCase())) {
      setNewCatInput('');
      return;
    }
    setDraftExcludedCats((prev) => [...prev, trimmed]);
    setNewCatInput('');
  };

  const removeDraftCategory = (cat: string) => {
    setDraftExcludedCats((prev) => prev.filter((c) => c.toLowerCase() !== cat.toLowerCase()));
  };

  const saveExcludedCategories = async () => {
    setSavingCats(true);
    try {
      await reportsService.setMonthlyImportExcludedCategories(draftExcludedCats);
      toast.success('Excluded categories updated');
      setCatDialogOpen(false);
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to update excluded categories');
    } finally {
      setSavingCats(false);
    }
  };

  const handleExclusionChange = async (shipmentId: string, mode: 'exclude' | 'include') => {
    setTogglingExclusionId(shipmentId);
    try {
      await reportsService.setShipmentPaymentReportExclusion({ shipmentId, mode });
      toast.success(mode === 'exclude' ? 'Shipment excluded from payment report' : 'Shipment restored to payment report');
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to update shipment exclusion');
    } finally {
      setTogglingExclusionId(null);
    }
  };

  const startEditing = (row: MonthlyImportAnnexureRow) => {
    setEditingShipmentId(row.shipmentId);
    setEditingText(row.descriptionConfirmed ? row.description : row.suggestedDescription || '');
  };

  const cancelEditing = () => {
    setEditingShipmentId(null);
    setEditingText('');
  };

  const saveDescription = async (shipmentId: string) => {
    setSavingDesc(true);
    try {
      await reportsService.updateShipmentReportDescription({
        shipmentId,
        description: editingText,
      });
      toast.success('Report description saved');
      setEditingShipmentId(null);
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save description');
    } finally {
      setSavingDesc(false);
    }
  };

  const runExcelExport = async () => {
    setExporting(true);
    try {
      await exportMonthlyImportExcel(report);
      toast.success(`Exported ${report.monthLabel} report to Excel`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to export Excel');
    } finally {
      setExporting(false);
    }
  };

  const handleExportClick = () => {
    if (report.unconfirmedCount > 0) {
      setConfirmExportOpen(true);
      return;
    }
    void runExcelExport();
  };

  const handleOpenBatchModal = async () => {
    setBatchTitle(`Monthly Import Payment Approval - ${report.monthLabel}`);
    setBatchNotes('');
    setBatchModalOpen(true);
    if (typeof paymentPOService.listCompanyBankAccounts === 'function') {
      try {
        const list = await paymentPOService.listCompanyBankAccounts(false);
        setBatchBanks(list || []);
        const def = (list || []).find((b) => b.isDefault) || list?.[0];
        setBatchBankId(def?.id || '');
      } catch {
        setBatchBanks([]);
      }
    }
  };

  const handleCreateBatch = async () => {
    setCreatingBatch(true);
    try {
      const res = await paymentPOService.createApprovalBatch({
        batchMonth: report.monthLabel,
        title: batchTitle.trim(),
        bankAccountId: batchBankId,
        notes: batchNotes.trim(),
        shipmentIds: report.rows.map((r) => r.shipmentId),
      });
      const skipMsg =
        res.skippedInvoices && res.skippedInvoices.length > 0
          ? ` (${res.skippedInvoices.length} already paid/reserved skipped)`
          : '';
      toast.success(`Created batch ${res.batchNumber} with ${res.voucherCount} draft voucher(s)${skipMsg}`);
      setBatchModalOpen(false);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setCreatingBatch(false);
    }
  };

  const yearOptions = React.useMemo(() => {
    const current = new Date().getFullYear();
    const list: number[] = [];
    for (let y = current - 4; y <= current + 2; y++) {
      list.push(y);
    }
    return list;
  }, []);

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Monthly Import Report</h1>
          <p className="text-sm text-muted-foreground">
            Premises-received import shipments (direct factory deliveries &amp; warehouse receipts) for{' '}
            <span className="font-medium text-foreground">{report.monthLabel}</span>
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-1 rounded-md border border-border bg-card p-1">
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-8 w-8"
              onClick={() => shiftMonth(-1)}
              aria-label="Previous month"
            >
              <ChevronLeft className="h-4 w-4" />
            </Button>
            <Select value={String(month)} onValueChange={(v) => setMonth(Number(v))}>
              <SelectTrigger className="h-8 w-[130px] border-0 shadow-none" aria-label="Select month">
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
              <SelectTrigger className="h-8 w-[90px] border-0 shadow-none" aria-label="Select year">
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
              className="h-8 w-8"
              onClick={() => shiftMonth(1)}
              aria-label="Next month"
            >
              <ChevronRight className="h-4 w-4" />
            </Button>
          </div>

          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void openCategoriesDialog()}
          >
            <Filter className="mr-1.5 h-4 w-4" />
            Excluded Categories ({report.excludedCategories.length})
          </Button>

          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void loadReport()}
            disabled={loading}
          >
            <RefreshCw className={`mr-1.5 h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
            Refresh
          </Button>

          {canWrite && report.rows.length > 0 && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void handleOpenBatchModal()}
            >
              <Layers className="mr-1.5 h-4 w-4" />
              Create Payment Batch
            </Button>
          )}

          <Button
            type="button"
            size="sm"
            onClick={handleExportClick}
            disabled={loading || exporting}
          >
            <FileSpreadsheet className="mr-1.5 h-4 w-4" />
            {exporting ? 'Exporting...' : 'Export Excel'}
          </Button>
        </div>
      </div>

      {report.missingDate.length > 0 && (
        <Card className="border-amber-500/40 bg-amber-500/5">
          <CardHeader className="pb-2">
            <CardTitle className="flex items-center gap-2 text-sm font-semibold text-amber-700 dark:text-amber-400">
              <AlertTriangle className="h-4 w-4 shrink-0" />
              {report.missingDate.length} arrived shipment{report.missingDate.length === 1 ? '' : 's'} excluded due to missing arrival date
            </CardTitle>
            <CardDescription className="text-xs">
              These shipments are marked arrived/delivered or warehoused but do not have a usable receipt date.
            </CardDescription>
          </CardHeader>
          <CardContent className="pt-0">
            <div className="space-y-1 text-xs">
              {report.missingDate.map((m) => (
                <div key={m.shipmentId} className="flex flex-wrap items-center gap-2 text-muted-foreground">
                  <span className="font-medium text-foreground">{m.supplierName}</span>
                  <span>·</span>
                  <span className="font-mono">{m.invoiceNumber}</span>
                  <span>·</span>
                  <span>{m.reason}</span>
                </div>
              ))}
            </div>
          </CardContent>
        </Card>
      )}

      {/* KPI Strip */}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Card>
          <CardHeader className="pb-1">
            <CardDescription className="text-xs">Total Invoices ({report.monthLabel})</CardDescription>
            <CardTitle className="text-2xl">{report.totalInvoices}</CardTitle>
          </CardHeader>
          <CardContent className="pt-0 text-xs text-muted-foreground">
            {report.unconfirmedCount > 0 ? (
              <span className="text-amber-600 dark:text-amber-400">
                {report.unconfirmedCount} description{report.unconfirmedCount === 1 ? '' : 's'} not confirmed
              </span>
            ) : (
              <span>All descriptions confirmed</span>
            )}
          </CardContent>
        </Card>

        {report.grandTotals.map((gt) => (
          <Card key={gt.currency}>
            <CardHeader className="pb-1">
              <CardDescription className="text-xs">Total ({gt.currency})</CardDescription>
              <CardTitle className="text-2xl font-mono">{formatAmount(gt.totalFcValue)}</CardTitle>
            </CardHeader>
            <CardContent className="pt-0 text-xs text-muted-foreground">
              {gt.invoiceCount} invoice{gt.invoiceCount === 1 ? '' : 's'} · {gt.currency}
            </CardContent>
          </Card>
        ))}
      </div>

      {/* Screen-only Filter Bar */}
      <Card>
        <CardContent className="pt-4">
          <div className="flex flex-col gap-3 md:flex-row md:items-center">
            <div className="relative flex-1">
              <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Search supplier, invoice, description..."
                className="pl-8"
              />
            </div>
            <Select value={supplierFilter} onValueChange={setSupplierFilter}>
              <SelectTrigger className="w-full md:w-[220px]" aria-label="Filter by supplier">
                <SelectValue placeholder="All Suppliers" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Suppliers</SelectItem>
                {supplierOptions.map((sup) => (
                  <SelectItem key={sup} value={sup}>
                    {sup}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Select value={currencyFilter} onValueChange={setCurrencyFilter}>
              <SelectTrigger className="w-full md:w-[150px]" aria-label="Filter by currency">
                <SelectValue placeholder="All Currencies" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Currencies</SelectItem>
                {currencyOptions.map((cur) => (
                  <SelectItem key={cur} value={cur}>
                    {cur}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <p className="mt-2 text-xs text-muted-foreground">
            Filters apply to the screen view only. Excel export always includes the full {report.monthLabel} dataset.
          </p>
        </CardContent>
      </Card>

      <Tabs defaultValue="annexure">
        <TabsList>
          <TabsTrigger value="annexure">Annexure ({filteredRows.length})</TabsTrigger>
          <TabsTrigger value="summary">Summary ({filteredSummary.length})</TabsTrigger>
          <TabsTrigger value="excluded">Excluded ({filteredExcluded.length})</TabsTrigger>
        </TabsList>

        <TabsContent value="annexure" className="mt-4">
          <Card>
            <CardContent className="p-0">
              {loading ? (
                <div className="p-4">
                  <SkeletonTable rows={6} cols={7} />
                </div>
              ) : filteredRows.length === 0 ? (
                <div className="py-12 text-center text-sm text-muted-foreground">
                  No arrived import shipments found for {report.monthLabel}.
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="w-16 text-center">Sr No</TableHead>
                        <TableHead>Supplier Name</TableHead>
                        <TableHead className="min-w-[280px]">Description</TableHead>
                        <TableHead>Invoice No</TableHead>
                        <TableHead className="text-center">Invoice Date</TableHead>
                        <TableHead className="text-right">FC Value</TableHead>
                        <TableHead className="text-center">Currency</TableHead>
                        {canWrite && <TableHead className="w-16 text-center">Action</TableHead>}
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {filteredRows.map((row, idx) => {
                        const isEditing = editingShipmentId === row.shipmentId;
                        const displayDesc = row.descriptionConfirmed
                          ? row.description
                          : row.suggestedDescription || '';
                        return (
                          <TableRow key={row.shipmentId}>
                            <TableCell className="text-center font-mono text-xs">{idx + 1}</TableCell>
                            <TableCell className="font-medium">{row.supplierName}</TableCell>
                            <TableCell>
                              {isEditing ? (
                                <div className="flex items-center gap-1.5">
                                  <Input
                                    value={editingText}
                                    onChange={(e) => setEditingText(e.target.value)}
                                    aria-label={`Description for ${row.invoiceNumber}`}
                                    className="h-8 text-xs"
                                    disabled={savingDesc}
                                  />
                                  <Button
                                    type="button"
                                    size="icon"
                                    variant="ghost"
                                    className="h-8 w-8 text-emerald-600"
                                    aria-label="Save description"
                                    disabled={savingDesc}
                                    onClick={() => void saveDescription(row.shipmentId)}
                                  >
                                    <Check className="h-4 w-4" />
                                  </Button>
                                  <Button
                                    type="button"
                                    size="icon"
                                    variant="ghost"
                                    className="h-8 w-8 text-muted-foreground"
                                    aria-label="Cancel edit"
                                    disabled={savingDesc}
                                    onClick={cancelEditing}
                                  >
                                    <X className="h-4 w-4" />
                                  </Button>
                                </div>
                              ) : (
                                <div className="flex items-center justify-between gap-2">
                                  <div className="flex flex-wrap items-center gap-2">
                                    <span className={row.descriptionConfirmed ? '' : 'italic text-muted-foreground'}>
                                      {displayDesc || '—'}
                                    </span>
                                    {!row.descriptionConfirmed && (
                                      <Badge variant="outline" className="border-amber-500/50 text-[10px] text-amber-700 dark:text-amber-400">
                                        Not confirmed
                                      </Badge>
                                    )}
                                  </div>
                                  {canWrite && (
                                    <Button
                                      type="button"
                                      size="icon"
                                      variant="ghost"
                                      className="h-7 w-7 shrink-0 text-muted-foreground hover:text-foreground"
                                      aria-label={`Edit description for ${row.invoiceNumber}`}
                                      onClick={() => startEditing(row)}
                                    >
                                      <Pencil className="h-3.5 w-3.5" />
                                    </Button>
                                  )}
                                </div>
                              )}
                            </TableCell>
                            <TableCell className="font-mono text-xs">{row.invoiceNumber}</TableCell>
                            <TableCell className="text-center text-xs">{formatInvoiceDate(row.invoiceDate)}</TableCell>
                            <TableCell className="text-right font-mono">{formatAmount(row.fcValue)}</TableCell>
                            <TableCell className="text-center font-semibold">{row.currency}</TableCell>
                            {canWrite && (
                              <TableCell className="text-center">
                                <Button
                                  type="button"
                                  size="icon"
                                  variant="ghost"
                                  className="h-7 w-7 text-muted-foreground hover:text-destructive"
                                  aria-label={`Exclude ${row.invoiceNumber} from report`}
                                  title="Exclude from payment approval report (e.g. Sample / FOC)"
                                  disabled={togglingExclusionId === row.shipmentId}
                                  onClick={() => void handleExclusionChange(row.shipmentId, 'exclude')}
                                >
                                  <EyeOff className="h-3.5 w-3.5" />
                                </Button>
                              </TableCell>
                            )}
                          </TableRow>
                        );
                      })}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="summary" className="mt-4 space-y-4">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">Summary of Payment Approval</CardTitle>
              <CardDescription>
                Total Invoices: {report.totalInvoices} | Imported in {report.monthLabel}
              </CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              {filteredSummary.length === 0 ? (
                <div className="py-10 text-center text-sm text-muted-foreground">
                  No summary rows for {report.monthLabel}.
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Supplier Name</TableHead>
                        <TableHead className="text-center">Currency</TableHead>
                        <TableHead className="text-right">Total FC Value</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {filteredSummary.map((s) => (
                        <TableRow key={`${s.supplierName}::${s.currency}`}>
                          <TableCell className="font-medium">{s.supplierName}</TableCell>
                          <TableCell className="text-center font-semibold">{s.currency}</TableCell>
                          <TableCell className="text-right font-mono">{formatAmount(s.totalFcValue)}</TableCell>
                        </TableRow>
                      ))}
                      {report.grandTotals.length > 0 && (
                        <>
                          <TableRow className="bg-muted/30">
                            <TableCell colSpan={3} className="font-bold">
                              GRAND TOTAL (Full Month)
                            </TableCell>
                          </TableRow>
                          {report.grandTotals.map((gt) => (
                            <TableRow key={`gt-${gt.currency}`} className="bg-primary/5 font-bold">
                              <TableCell>Grand Total ({gt.currency})</TableCell>
                              <TableCell className="text-center">{gt.currency}</TableCell>
                              <TableCell className="text-right font-mono">{formatAmount(gt.totalFcValue)}</TableCell>
                            </TableRow>
                          ))}
                        </>
                      )}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="excluded" className="mt-4">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">Excluded Shipments (Sample / Non-Payment)</CardTitle>
              <CardDescription>
                These shipments arrived in {report.monthLabel} but are excluded from Summary totals and Excel export.
              </CardDescription>
            </CardHeader>
            <CardContent className="p-0">
              {filteredExcluded.length === 0 ? (
                <div className="py-10 text-center text-sm text-muted-foreground">
                  No excluded shipments for {report.monthLabel}.
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Supplier Name</TableHead>
                        <TableHead>Category</TableHead>
                        <TableHead>Description</TableHead>
                        <TableHead>Invoice No</TableHead>
                        <TableHead className="text-center">Invoice Date</TableHead>
                        <TableHead className="text-right">FC Value</TableHead>
                        <TableHead className="text-center">Currency</TableHead>
                        <TableHead>Reason</TableHead>
                        {canWrite && <TableHead className="text-center">Action</TableHead>}
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {filteredExcluded.map((ex) => (
                        <TableRow key={ex.shipmentId}>
                          <TableCell className="font-medium">{ex.supplierName}</TableCell>
                          <TableCell className="text-xs">{ex.goodsCategory || '—'}</TableCell>
                          <TableCell className="text-xs text-muted-foreground">{ex.description || '—'}</TableCell>
                          <TableCell className="font-mono text-xs">{ex.invoiceNumber}</TableCell>
                          <TableCell className="text-center text-xs">{formatInvoiceDate(ex.invoiceDate)}</TableCell>
                          <TableCell className="text-right font-mono">{formatAmount(ex.fcValue)}</TableCell>
                          <TableCell className="text-center font-semibold">{ex.currency}</TableCell>
                          <TableCell>
                            <Badge variant="outline" className="text-[10px]">
                              {ex.exclusionReason}
                            </Badge>
                          </TableCell>
                          {canWrite && (
                            <TableCell className="text-center">
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                className="h-7 px-2 text-xs"
                                aria-label={`Restore ${ex.invoiceNumber}`}
                                disabled={togglingExclusionId === ex.shipmentId}
                                onClick={() => void handleExclusionChange(ex.shipmentId, 'include')}
                              >
                                <RotateCcw className="mr-1 h-3 w-3" />
                                Restore
                              </Button>
                            </TableCell>
                          )}
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <Dialog open={catDialogOpen} onOpenChange={setCatDialogOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>Excluded Goods Categories</DialogTitle>
            <DialogDescription>
              Shipments in these categories (e.g. Sample, FOC) are automatically excluded from Payment Approval Totals and Excel export unless manually restored.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4">
            <div className="flex flex-wrap gap-1.5">
              {draftExcludedCats.length === 0 ? (
                <span className="text-xs text-muted-foreground">No categories excluded automatically.</span>
              ) : (
                draftExcludedCats.map((cat) => (
                  <Badge key={cat} variant="secondary" className="gap-1 pr-1">
                    <span>{cat}</span>
                    {canWrite && (
                      <button
                        type="button"
                        aria-label={`Remove ${cat}`}
                        onClick={() => removeDraftCategory(cat)}
                        className="rounded-full p-0.5 hover:bg-muted"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    )}
                  </Badge>
                ))
              )}
            </div>

            {canWrite && (
              <>
                <div className="flex gap-2">
                  <Input
                    value={newCatInput}
                    onChange={(e) => setNewCatInput(e.target.value)}
                    placeholder="Add category name (e.g. Sample, FOC)"
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        addDraftCategory(newCatInput);
                      }
                    }}
                  />
                  <Button type="button" variant="outline" onClick={() => addDraftCategory(newCatInput)}>
                    <Plus className="mr-1 h-4 w-4" />
                    Add
                  </Button>
                </div>

                {knownCategories.length > 0 && (
                  <div className="space-y-1.5">
                    <p className="text-xs font-medium text-muted-foreground">Quick-add from Shipment Categories:</p>
                    <div className="flex flex-wrap gap-1.5">
                      {knownCategories
                        .filter((kc) => !draftExcludedCats.some((d) => d.toLowerCase() === kc.toLowerCase()))
                        .map((kc) => (
                          <Button
                            key={kc}
                            type="button"
                            size="sm"
                            variant="ghost"
                            className="h-7 border border-dashed border-border px-2 text-xs"
                            onClick={() => addDraftCategory(kc)}
                          >
                            + {kc}
                          </Button>
                        ))}
                    </div>
                  </div>
                )}
              </>
            )}
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setCatDialogOpen(false)}>
              Close
            </Button>
            {canWrite && (
              <Button type="button" disabled={savingCats} onClick={() => void saveExcludedCategories()}>
                {savingCats ? 'Saving...' : 'Save Categories'}
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={confirmExportOpen} onOpenChange={setConfirmExportOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Unconfirmed Descriptions Present</DialogTitle>
            <DialogDescription>
              {report.unconfirmedCount} description{report.unconfirmedCount === 1 ? ' is' : 's are'} not confirmed yet and will export using suggested values. Do you want to export the full {report.monthLabel} Excel workbook anyway?
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setConfirmExportOpen(false)}>
              Cancel
            </Button>
            <Button
              type="button"
              onClick={() => {
                setConfirmExportOpen(false);
                void runExcelExport();
              }}
            >
              Export Anyway
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={batchModalOpen} onOpenChange={setBatchModalOpen}>
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle>Create Monthly Payment Approval Batch</DialogTitle>
            <DialogDescription>
              Generates one consolidated approval annexure and one draft payment voucher per supplier &amp; currency for{' '}
              {report.monthLabel}.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 text-xs">
            <div className="rounded-md border bg-muted/30 p-3 space-y-1">
              <div className="font-semibold">Included Invoices: {report.rows.length}</div>
              <div className="flex flex-wrap gap-3 text-muted-foreground">
                {(report.grandTotals || []).map((g) => (
                  <span key={g.currency} className="font-medium text-foreground">
                    {g.currency} {Number(g.totalFcValue || 0).toLocaleString('en-US', { minimumFractionDigits: 2 })} ({g.invoiceCount})
                  </span>
                ))}
              </div>
            </div>
            <div>
              <Label className="text-xs">Batch Title</Label>
              <Input
                value={batchTitle}
                onChange={(e) => setBatchTitle(e.target.value)}
                className="mt-1 text-xs"
              />
            </div>
            {batchBanks.length > 0 && (
              <div>
                <Label className="text-xs">Default Remitting AD Bank</Label>
                <Select value={batchBankId} onValueChange={setBatchBankId}>
                  <SelectTrigger className="mt-1 text-xs">
                    <SelectValue placeholder="Select AD bank account" />
                  </SelectTrigger>
                  <SelectContent>
                    {batchBanks.map((b) => (
                      <SelectItem key={b.id} value={b.id}>
                        {b.bankName} {b.accountNumber ? `(${b.accountNumber})` : ''}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}
            <div>
              <Label className="text-xs">Notes</Label>
              <Input
                value={batchNotes}
                onChange={(e) => setBatchNotes(e.target.value)}
                placeholder="Optional approval batch notes..."
                className="mt-1 text-xs"
              />
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setBatchModalOpen(false)}>
              Cancel
            </Button>
            <Button type="button" disabled={creatingBatch} onClick={() => void handleCreateBatch()}>
              {creatingBatch ? 'Creating Batch...' : 'Create Draft Batch'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
