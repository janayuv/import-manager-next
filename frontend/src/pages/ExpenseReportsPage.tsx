import * as React from 'react';
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { BarChart3, FileDown, FileSpreadsheet, Search, Settings2 } from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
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
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { ManageExpenseTypesDialog } from '@/components/master/ManageExpenseTypesDialog';
import { ManageServiceProvidersDialog } from '@/components/master/ManageServiceProvidersDialog';
import { useDateFormat, useModuleSettings } from '@/contexts/ThemeContext';
import { downloadTextFile } from '@/lib/download';
import { formatDateSetting } from '@/lib/format';
import { exportExpenseReportExcel } from '@/lib/expense-export';
import {
  expenseReportsService,
  expenseService,
  formatPaiseINR,
  type ExpenseReportFilter,
  type ExpenseReportResult,
  type ExpenseType,
  type ServiceProvider,
} from '@/services/expense-service';

const REPORT_VIEWS: Array<{ id: ExpenseReportFilter['viewMode']; label: string }> = [
  { id: 'detailed', label: 'Detailed Lines' },
  { id: 'summary-by-type', label: 'By Expense Type' },
  { id: 'summary-by-provider', label: 'By Provider' },
  { id: 'summary-by-shipment', label: 'By Shipment' },
  { id: 'summary-by-month', label: 'By Month' },
  { id: 'summary-by-clearing-agent', label: 'By Clearing Agent (CHA)' },
];

export function ExpenseReportsPage() {
  const dateFormat = useDateFormat('expenses');
  const { itemsPerPage: pageSize } = useModuleSettings('expenseReports');
  const [page, setPage] = React.useState(1);
  const [viewMode, setViewMode] = React.useState<string>('detailed');
  const [startDate, setStartDate] = React.useState('');
  const [endDate, setEndDate] = React.useState('');
  const [serviceProviderId, setServiceProviderId] = React.useState('');
  const [expenseTypeId, setExpenseTypeId] = React.useState('');
  const [clearingAgentId, setClearingAgentId] = React.useState('');
  const [chaReimburseInvoiceNo, setChaReimburseInvoiceNo] = React.useState('');
  const [paidByClearingAgentFilter, setPaidByClearingAgentFilter] = React.useState<string>('all');
  const [minAmountInr, setMinAmountInr] = React.useState('');
  const [maxAmountInr, setMaxAmountInr] = React.useState('');
  const [search, setSearch] = React.useState('');

  const [providers, setProviders] = React.useState<ServiceProvider[]>([]);
  const [types, setTypes] = React.useState<ExpenseType[]>([]);
  const [report, setReport] = React.useState<ExpenseReportResult | null>(null);

  const [manageSpOpen, setManageSpOpen] = React.useState(false);
  const [manageEtOpen, setManageEtOpen] = React.useState(false);

  const loadFilterOptions = React.useCallback(async () => {
    try {
      const [sps, ets] = await Promise.all([
        expenseService.listServiceProviders(''),
        expenseService.listExpenseTypes(false),
      ]);
      setProviders(sps);
      setTypes(ets);
    } catch (err) {
      toast.error(String(err));
    }
  }, []);

  React.useEffect(() => {
    void loadFilterOptions();
  }, [loadFilterOptions]);

  const loadReport = React.useCallback(async () => {
    try {
      const minPaise = minAmountInr ? Math.round(Number.parseFloat(minAmountInr) * 100) : 0;
      const maxPaise = maxAmountInr ? Math.round(Number.parseFloat(maxAmountInr) * 100) : 0;
      const isPaidByCA =
        paidByClearingAgentFilter === 'yes'
          ? true
          : paidByClearingAgentFilter === 'no'
          ? false
          : undefined;

      const data = await expenseReportsService.getReport({
        viewMode,
        startDate,
        endDate,
        shipmentId: '',
        serviceProviderId,
        expenseTypeId,
        clearingAgentId: clearingAgentId || '',
        chaReimburseInvoiceNo: chaReimburseInvoiceNo || '',
        isPaidByClearingAgent: isPaidByCA,
        minAmountPaise: Number.isFinite(minPaise) ? minPaise : 0,
        maxAmountPaise: Number.isFinite(maxPaise) ? maxPaise : 0,
        search,
      });
      setReport(data);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  }, [viewMode, startDate, endDate, serviceProviderId, expenseTypeId, clearingAgentId, chaReimburseInvoiceNo, paidByClearingAgentFilter, minAmountInr, maxAmountInr, search]);

  React.useEffect(() => {
    void loadReport();
  }, [loadReport]);

  React.useEffect(() => {
    setPage(1);
  }, [
    viewMode,
    pageSize,
    startDate,
    endDate,
    serviceProviderId,
    expenseTypeId,
    clearingAgentId,
    chaReimburseInvoiceNo,
    paidByClearingAgentFilter,
    minAmountInr,
    maxAmountInr,
    search,
  ]);

  const activeTotalCount =
    viewMode === 'detailed'
      ? (report?.detailedRows ?? []).length
      : (report?.groupedRows ?? []).length;
  const totalPages = Math.max(1, Math.ceil(activeTotalCount / pageSize));
  const safePage = Math.min(page, totalPages);
  const pagedDetailedRows = React.useMemo(() => {
    const rows = report?.detailedRows ?? [];
    const start = (safePage - 1) * pageSize;
    return rows.slice(start, start + pageSize);
  }, [report?.detailedRows, safePage, pageSize]);
  const pagedGroupedRows = React.useMemo(() => {
    const rows = report?.groupedRows ?? [];
    const start = (safePage - 1) * pageSize;
    return rows.slice(start, start + pageSize);
  }, [report?.groupedRows, safePage, pageSize]);

  const exportCsv = () => {
    if (!report) return;
    const header =
      viewMode === 'detailed'
        ? 'Date,Invoice No,Shipment,Service Provider,Expense Type,Paid by CHA,CHA Reimburse Ref,Basic (INR),GST (INR),TDS (INR),Gross (INR),Net (INR)'
        : 'Group,Lines,Basic (INR),CGST (INR),SGST (INR),IGST (INR),TDS (INR),Gross (INR),Net (INR)';
    const rows =
      viewMode === 'detailed'
        ? report.detailedRows.map((r) =>
            [
              r.invoiceDate,
              r.invoiceNo,
              r.shipmentInvoiceNo,
              `"${r.serviceProviderName.replaceAll('"', '""')}"`,
              `"${r.expenseTypeName.replaceAll('"', '""')}"`,
              r.isPaidByClearingAgent ? `"${(r.clearingAgentName || 'Yes').replaceAll('"', '""')}"` : '"Direct"',
              `"${(r.chaReimburseInvoiceNo || '').replaceAll('"', '""')}"`,
              (r.amountPaise / 100).toFixed(2),
              ((r.cgstPaise + r.sgstPaise + r.igstPaise) / 100).toFixed(2),
              (r.tdsPaise / 100).toFixed(2),
              (r.totalPaise / 100).toFixed(2),
              (r.netPaise / 100).toFixed(2),
            ].join(','),
          )
        : report.groupedRows.map((g) =>
            [
              `"${g.groupLabel.replaceAll('"', '""')}"`,
              g.lineCount,
              (g.amountPaise / 100).toFixed(2),
              (g.cgstPaise / 100).toFixed(2),
              (g.sgstPaise / 100).toFixed(2),
              (g.igstPaise / 100).toFixed(2),
              (g.tdsPaise / 100).toFixed(2),
              (g.totalPaise / 100).toFixed(2),
              (g.netPaise / 100).toFixed(2),
            ].join(','),
          );
    downloadTextFile(`expense_report_${viewMode}.csv`, [header, ...rows].join('\r\n'));
  };

  const chartData = React.useMemo(
    () =>
      (report?.groupedRows ?? []).map((g) => ({
        name: g.groupLabel,
        basic: g.amountPaise / 100,
        net: g.netPaise / 100,
      })),
    [report],
  );

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Expense Reports &amp; Analytics</h1>
          <p className="text-sm text-muted-foreground">
            5 analytical views powered by integer-paise expense accounting.
          </p>
        </div>
        {report && (
          <div className="flex gap-2">
            <Button variant="outline" onClick={exportCsv}>
              <FileDown className="h-4 w-4" />
              Export CSV
            </Button>
            <Button onClick={() => void exportExpenseReportExcel(report)}>
              <FileSpreadsheet className="h-4 w-4" />
              Export Excel (.xlsx)
            </Button>
          </div>
        )}
      </div>

      <Card>
        <CardContent className="grid gap-3 pt-6 md:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-6">
          <div className="space-y-1">
            <Label htmlFor="exp-rep-from-date">From Date</Label>
            <Input id="exp-rep-from-date" type="date" value={startDate} onChange={(e) => setStartDate(e.target.value)} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="exp-rep-to-date">To Date</Label>
            <Input id="exp-rep-to-date" type="date" value={endDate} onChange={(e) => setEndDate(e.target.value)} />
          </div>
          <div className="space-y-1">
            <div className="flex items-center justify-between">
              <Label htmlFor="exp-rep-provider">Service Provider</Label>
              <button
                type="button"
                className="inline-flex items-center gap-1 text-[11px] text-primary hover:underline cursor-pointer"
                onClick={() => setManageSpOpen(true)}
              >
                <Settings2 className="h-2.5 w-2.5" />
                Manage
              </button>
            </div>
            <Select
              value={serviceProviderId || 'all'}
              onValueChange={(v) => setServiceProviderId(v === 'all' ? '' : v)}
            >
              <SelectTrigger id="exp-rep-provider">
                <SelectValue placeholder="All" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Providers</SelectItem>
                {providers.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <div className="flex items-center justify-between">
              <Label htmlFor="exp-rep-type">Expense Type</Label>
              <button
                type="button"
                className="inline-flex items-center gap-1 text-[11px] text-primary hover:underline cursor-pointer"
                onClick={() => setManageEtOpen(true)}
              >
                <Settings2 className="h-2.5 w-2.5" />
                Manage
              </button>
            </div>
            <Select
              value={expenseTypeId || 'all'}
              onValueChange={(v) => setExpenseTypeId(v === 'all' ? '' : v)}
            >
              <SelectTrigger id="exp-rep-type">
                <SelectValue placeholder="All" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Types</SelectItem>
                {types.map((t) => (
                  <SelectItem key={t.id} value={t.id}>
                    {t.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="exp-rep-min-basic">Min Basic (INR)</Label>
            <Input
              id="exp-rep-min-basic"
              type="number"
              placeholder="0"
              value={minAmountInr}
              onChange={(e) => setMinAmountInr(e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="exp-rep-max-basic">Max Basic (INR)</Label>
            <Input
              id="exp-rep-max-basic"
              type="number"
              placeholder="Any"
              value={maxAmountInr}
              onChange={(e) => setMaxAmountInr(e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="exp-rep-paid-cha">Paid by CHA</Label>
            <Select
              value={paidByClearingAgentFilter}
              onValueChange={setPaidByClearingAgentFilter}
            >
              <SelectTrigger id="exp-rep-paid-cha">
                <SelectValue placeholder="All Payments" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Payments</SelectItem>
                <SelectItem value="yes">Paid by CHA</SelectItem>
                <SelectItem value="no">Direct Company</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="exp-rep-clearing-agent">Clearing Agent (CHA)</Label>
            <Select
              value={clearingAgentId || 'all'}
              onValueChange={(v) => setClearingAgentId(v === 'all' ? '' : v)}
            >
              <SelectTrigger id="exp-rep-clearing-agent">
                <SelectValue placeholder="All Clearing Agents" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Clearing Agents</SelectItem>
                {providers.map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1">
            <Label htmlFor="exp-rep-cha-inv">CHA Reimburse Inv #</Label>
            <Input
              id="exp-rep-cha-inv"
              placeholder="e.g. CHA-001"
              value={chaReimburseInvoiceNo}
              onChange={(e) => setChaReimburseInvoiceNo(e.target.value)}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="exp-rep-search">Search</Label>
            <div className="relative">
              <Search className="absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
              <Input
                id="exp-rep-search"
                className="pl-8"
                placeholder="Invoice, remarks, CHA..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
          </div>
        </CardContent>
      </Card>

      {report && (
        <div className="grid gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-5">
          <Card>
            <CardHeader className="pb-2">
              <CardDescription>Total Basic Spend</CardDescription>
              <CardTitle className="text-xl">INR {formatPaiseINR(report.totalBasePaise)}</CardTitle>
            </CardHeader>
          </Card>
          <Card>
            <CardHeader className="pb-2">
              <CardDescription>Total GST Taxes</CardDescription>
              <CardTitle className="text-xl">INR {formatPaiseINR(report.totalTaxPaise)}</CardTitle>
            </CardHeader>
          </Card>
          <Card>
            <CardHeader className="pb-2">
              <CardDescription>Invoice Total</CardDescription>
              <CardTitle className="text-xl">
                INR {formatPaiseINR(report.totalGrossPaise || (report.totalBasePaise + report.totalTaxPaise))}
              </CardTitle>
            </CardHeader>
          </Card>
          <Card>
            <CardHeader className="pb-2">
              <CardDescription>Total TDS Deducted</CardDescription>
              <CardTitle className="text-xl">INR {formatPaiseINR(report.totalTdsPaise)}</CardTitle>
            </CardHeader>
          </Card>
          <Card>
            <CardHeader className="pb-2">
              <CardDescription>Total Net Payable ({report.totalLines} lines)</CardDescription>
              <CardTitle className="text-xl text-primary">
                INR {formatPaiseINR(report.totalNetPaise)}
              </CardTitle>
            </CardHeader>
          </Card>
        </div>
      )}

      <Tabs value={viewMode} onValueChange={setViewMode}>
        <TabsList className="flex-wrap">
          {REPORT_VIEWS.map((v) => (
            <TabsTrigger key={v.id} value={v.id}>
              {v.label}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {viewMode !== 'detailed' && chartData.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <BarChart3 className="h-4 w-4 text-primary" />
              Spend Distribution ({viewMode})
            </CardTitle>
          </CardHeader>
          <CardContent className="h-64">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={chartData}>
                <CartesianGrid strokeDasharray="3 3" />
                <XAxis dataKey="name" tick={{ fontSize: 11 }} />
                <YAxis tick={{ fontSize: 11 }} />
                <Tooltip />
                <Bar dataKey="basic" name="Basic (INR)" fill="#2563eb" radius={[4, 4, 0, 0]} />
                <Bar dataKey="net" name="Net Payable (INR)" fill="#0f766e" radius={[4, 4, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>
      )}

      <Card>
        <CardContent className="pt-6">
          {viewMode === 'detailed' ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Date</TableHead>
                  <TableHead>Invoice No</TableHead>
                  <TableHead>Shipment</TableHead>
                  <TableHead>Provider</TableHead>
                  <TableHead>Expense Type</TableHead>
                  <TableHead className="text-right">Basic</TableHead>
                  <TableHead className="text-right">GST</TableHead>
                  <TableHead className="text-right">TDS</TableHead>
                  <TableHead className="text-right">Net Payable</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(report?.detailedRows ?? []).length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={9} className="text-center text-muted-foreground">
                      No matching expense lines found.
                    </TableCell>
                  </TableRow>
                ) : (
                  pagedDetailedRows.map((r) => (
                    <TableRow key={r.expenseId}>
                      <TableCell className="font-mono text-xs whitespace-nowrap">
                        {formatDateSetting(r.invoiceDate, dateFormat, '—')}
                      </TableCell>
                      <TableCell className="font-medium">{r.invoiceNo}</TableCell>
                      <TableCell className="font-mono text-xs">{r.shipmentInvoiceNo}</TableCell>
                      <TableCell>
                        <div>{r.serviceProviderName}</div>
                        {r.isPaidByClearingAgent && (
                          <div className="mt-0.5">
                            <Badge variant="outline" className="text-[10px] bg-blue-50 text-blue-700 border-blue-200 dark:bg-blue-950/50 dark:text-blue-300">
                              Paid by CHA: {r.clearingAgentName || 'Clearing Agent'}
                              {r.chaReimburseInvoiceNo ? ` (Ref: ${r.chaReimburseInvoiceNo})` : ''}
                            </Badge>
                          </div>
                        )}
                      </TableCell>
                      <TableCell>{r.expenseTypeName}</TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(r.amountPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(r.cgstPaise + r.sgstPaise + r.igstPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(r.tdsPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono font-semibold">
                        {formatPaiseINR(r.netPaise)}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Group</TableHead>
                  <TableHead className="text-right">Lines</TableHead>
                  <TableHead className="text-right">Basic (INR)</TableHead>
                  <TableHead className="text-right">CGST</TableHead>
                  <TableHead className="text-right">SGST</TableHead>
                  <TableHead className="text-right">IGST</TableHead>
                  <TableHead className="text-right">TDS</TableHead>
                  <TableHead className="text-right">Net Payable (INR)</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(report?.groupedRows ?? []).length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={8} className="text-center text-muted-foreground">
                      No grouped expense records found.
                    </TableCell>
                  </TableRow>
                ) : (
                  pagedGroupedRows.map((g) => (
                    <TableRow key={g.groupKey}>
                      <TableCell className="font-medium">{g.groupLabel}</TableCell>
                      <TableCell className="text-right">{g.lineCount}</TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(g.amountPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(g.cgstPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(g.sgstPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(g.igstPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono">
                        {formatPaiseINR(g.tdsPaise)}
                      </TableCell>
                      <TableCell className="text-right font-mono font-semibold">
                        {formatPaiseINR(g.netPaise)}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          )}

          {activeTotalCount > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted-foreground pt-4">
              <span>
                Showing {(safePage - 1) * pageSize + 1} to {Math.min(safePage * pageSize, activeTotalCount)} of{' '}
                {activeTotalCount} entries (Page {safePage} of {totalPages})
              </span>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={safePage <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  Previous
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={safePage >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  Next
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <ManageServiceProvidersDialog
        open={manageSpOpen}
        onOpenChange={setManageSpOpen}
        providers={providers}
        selectedId={serviceProviderId}
        onUpdated={loadFilterOptions}
        onSelect={(id) => {
          setServiceProviderId(id);
          toast.success('Selected service provider');
        }}
      />

      <ManageExpenseTypesDialog
        open={manageEtOpen}
        onOpenChange={setManageEtOpen}
        types={types}
        selectedId={expenseTypeId}
        onUpdated={loadFilterOptions}
        onSelect={(et) => {
          setExpenseTypeId(et.id);
          toast.success(`Selected expense type "${et.name}"`);
        }}
      />
    </div>
  );
}
