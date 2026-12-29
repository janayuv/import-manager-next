import * as React from 'react';
import * as AlertDialogPrimitive from '@radix-ui/react-alert-dialog';
import {
  Banknote,
  CheckCircle2,
  DollarSign,
  Download,
  FileCheck2,
  FileSpreadsheet,
  FileText,
  Landmark,
  Layers,
  Plus,
  Printer,
  RefreshCw,
  Search,
  Trash2,
  XCircle,
} from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { FEMAAgingTab } from '@/components/payments/FEMAAgingTab';
import { ForexGainLossTab } from '@/components/payments/ForexGainLossTab';
import { PaymentDetailDrawer } from '@/components/payments/PaymentDetailDrawer';
import { ProcessPaymentDialog } from '@/components/payments/ProcessPaymentDialog';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { useModuleSettings } from '@/contexts/ThemeContext';
import { useDebounce } from '@/hooks/useDebounce';
import { formatCurrencyAmount, formatINR } from '@/lib/format';
import {
  exportApprovalBatchExcel,
  exportApprovalBatchPdf,
  exportPaymentAnnexureExcel,
  exportPaymentAnnexurePdf,
  exportPaymentRegisterExcel,
  type RegisterForexEntry,
} from '@/lib/payment-annexure-export';
import { cbicRatesService } from '@/services/cbic-rates-service';
import { supplierService, type Supplier } from '@/services/master-service';
import {
  paymentPOService,
  type ApprovalBatch,
  type ApprovalBatchAnnexure,
  type CompanyBankAccount,
  type Payment,
  type PaymentAnnexure,
  type PaymentSummary,
} from '@/services/payment-po-service';

export function PaymentsPage() {
  const { hasPermission } = useAuth();
  const { currentCompany } = useCompany();
  const canWrite = hasPermission('data.write');
  const canApprove = hasPermission('payment.approve');
  const canDelete = hasPermission('data.delete');
  const canTallyPush = hasPermission('tally.push');

  const [payments, setPayments] = React.useState<Payment[]>([]);
  const [summary, setSummary] = React.useState<PaymentSummary | null>(null);
  const [bankAccounts, setBankAccounts] = React.useState<CompanyBankAccount[]>([]);
  const [batches, setBatches] = React.useState<ApprovalBatch[]>([]);
  const [pageView, setPageView] = React.useState<'vouchers' | 'batches' | 'fema' | 'forex'>('vouchers');
  const [batchFilterId, setBatchFilterId] = React.useState('');
  const [suppliers, setSuppliers] = React.useState<Supplier[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [search, setSearch] = React.useState('');
  const debouncedSearch = useDebounce(search, 250);
  const [supplierFilter, setSupplierFilter] = React.useState('all');
  const [typeFilter, setTypeFilter] = React.useState('all');
  const [statusFilter, setStatusFilter] = React.useState('all');
  const [currencyFilter, setCurrencyFilter] = React.useState('all');
  const [startDate, setStartDate] = React.useState('');
  const [endDate, setEndDate] = React.useState('');
  const [exportingRegister, setExportingRegister] = React.useState(false);
  const { itemsPerPage: pageSize } = useModuleSettings('payments');
  const [page, setPage] = React.useState(1);
  const [totalCount, setTotalCount] = React.useState(0);

  React.useEffect(() => {
    setPage(1);
  }, [pageSize, debouncedSearch, supplierFilter, typeFilter, statusFilter, currencyFilter, startDate, endDate]);

  // Modals & Drawers
  const [createModalOpen, setCreateModalOpen] = React.useState(false);
  const [detailDrawerOpen, setDetailDrawerOpen] = React.useState(false);
  const [detailPaymentId, setDetailPaymentId] = React.useState<string | null>(null);
  const [annexureModalOpen, setAnnexureModalOpen] = React.useState(false);
  const [currentAnnexure, setCurrentAnnexure] = React.useState<PaymentAnnexure | null>(null);
  const [includeInrInAnnexure, setIncludeInrInAnnexure] = React.useState(true);
  const [sigPreparedBy, setSigPreparedBy] = React.useState(() => localStorage.getItem('annx_sig_prepared') || '');
  const [sigCheckedBy, setSigCheckedBy] = React.useState(() => localStorage.getItem('annx_sig_checked') || 'Finance Manager');
  const [sigApprovedBy, setSigApprovedBy] = React.useState(() => localStorage.getItem('annx_sig_approved') || 'Authorized Signatory');
  const [batchAnnexureModalOpen, setBatchAnnexureModalOpen] = React.useState(false);
  const [currentBatchAnnexure, setCurrentBatchAnnexure] = React.useState<ApprovalBatchAnnexure | null>(null);
  const [cancelBatchTarget, setCancelBatchTarget] = React.useState<ApprovalBatch | null>(null);
  const [cancelBatchReason, setCancelBatchReason] = React.useState('');
  const [cancellingBatch, setCancellingBatch] = React.useState(false);

  // Confirm Draft Modal
  const [confirmModalOpen, setConfirmModalOpen] = React.useState(false);
  const [confirmTarget, setConfirmTarget] = React.useState<Payment | null>(null);
  const [confirmUTR, setConfirmUTR] = React.useState('');
  const [confirmRate, setConfirmRate] = React.useState<string>('');
  const [confirmValueDate, setConfirmValueDate] = React.useState('');
  const [confirmBankAccountId, setConfirmBankAccountId] = React.useState('');
  const [confirmCbicHint, setConfirmCbicHint] = React.useState<number | null>(null);
  const [confirming, setConfirming] = React.useState(false);

  // Cancel Modal
  const [cancelModalOpen, setCancelModalOpen] = React.useState(false);
  const [cancelTarget, setCancelTarget] = React.useState<Payment | null>(null);
  const [cancelReason, setCancelReason] = React.useState('');
  const [cancelling, setCancelling] = React.useState(false);

  // AD Bank Accounts Manager Modal
  const [banksModalOpen, setBanksModalOpen] = React.useState(false);
  const [editingBankId, setEditingBankId] = React.useState('');
  const [bankFormName, setBankFormName] = React.useState('');
  const [bankFormAcct, setBankFormAcct] = React.useState('');
  const [bankFormBranch, setBankFormBranch] = React.useState('');
  const [bankFormIFSC, setBankFormIFSC] = React.useState('');
  const [bankFormSWIFT, setBankFormSWIFT] = React.useState('');
  const [bankFormADCode, setBankFormADCode] = React.useState('');
  const [bankFormTallyLedger, setBankFormTallyLedger] = React.useState('');
  const [bankFormCurrencies, setBankFormCurrencies] = React.useState('USD,EUR,KRW,INR');
  const [bankFormDefault, setBankFormDefault] = React.useState(false);
  const [savingBank, setSavingBank] = React.useState(false);
  const [deleteBankTarget, setDeleteBankTarget] = React.useState<CompanyBankAccount | null>(null);
  const [deletingBank, setDeletingBank] = React.useState(false);

  const [annxIncludeCoveringLetter, setAnnxIncludeCoveringLetter] = React.useState(false);
  const [annxPurposeCode, setAnnxPurposeCode] = React.useState('S0102');
  const [annxChargesBearer, setAnnxChargesBearer] = React.useState('OUR');

  const buildFilterRequest = React.useCallback(
    () => ({
      search: debouncedSearch.trim(),
      supplierId: supplierFilter === 'all' ? '' : supplierFilter,
      paymentType: typeFilter === 'all' ? '' : typeFilter,
      status: statusFilter === 'all' ? '' : statusFilter,
      currency: currencyFilter === 'all' ? '' : currencyFilter,
      startDate,
      endDate,
      page,
      pageSize,
    }),
    [debouncedSearch, supplierFilter, typeFilter, statusFilter, currencyFilter, startDate, endDate, page, pageSize],
  );

  const loadPayments = React.useCallback(async () => {
    setLoading(true);
    try {
      const req = buildFilterRequest();
      const [res, sumRes] = await Promise.all([
        paymentPOService.listPayments(req),
        typeof paymentPOService.getPaymentSummary === 'function'
          ? paymentPOService.getPaymentSummary(req).catch(() => null)
          : Promise.resolve(null),
      ]);
      setPayments(res.items || []);
      setTotalCount(res.totalCount || 0);
      setSummary(sumRes);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [buildFilterRequest]);

  const loadBankAccounts = React.useCallback(async () => {
    if (typeof paymentPOService.listCompanyBankAccounts !== 'function') return;
    try {
      const accts = await paymentPOService.listCompanyBankAccounts(false);
      setBankAccounts(accts || []);
    } catch {
      setBankAccounts([]);
    }
  }, []);

  const loadBatches = React.useCallback(async () => {
    if (typeof paymentPOService.listApprovalBatches !== 'function') return;
    try {
      const rows = await paymentPOService.listApprovalBatches();
      setBatches(rows || []);
    } catch {
      setBatches([]);
    }
  }, []);

  React.useEffect(() => {
    loadPayments();
  }, [loadPayments]);

  React.useEffect(() => {
    loadBankAccounts();
    loadBatches();
    supplierService.list({ page: 1, pageSize: 200, search: '', status: '', sortBy: '', sortDir: '' }).then((res) => {
      setSuppliers(res.items || []);
    }).catch(() => {});
  }, [loadBankAccounts, loadBatches]);

  const applyDatePreset = (preset: 'this_month' | 'last_month' | 'this_fy' | 'clear') => {
    const now = new Date();
    if (preset === 'clear') {
      setStartDate('');
      setEndDate('');
      return;
    }
    if (preset === 'this_month') {
      const s = new Date(Date.UTC(now.getFullYear(), now.getMonth(), 1));
      const e = new Date(Date.UTC(now.getFullYear(), now.getMonth() + 1, 0));
      setStartDate(s.toISOString().slice(0, 10));
      setEndDate(e.toISOString().slice(0, 10));
      return;
    }
    if (preset === 'last_month') {
      const s = new Date(Date.UTC(now.getFullYear(), now.getMonth() - 1, 1));
      const e = new Date(Date.UTC(now.getFullYear(), now.getMonth(), 0));
      setStartDate(s.toISOString().slice(0, 10));
      setEndDate(e.toISOString().slice(0, 10));
      return;
    }
    const fyStartYear = now.getMonth() >= 3 ? now.getFullYear() : now.getFullYear() - 1;
    setStartDate(`${fyStartYear}-04-01`);
    setEndDate(`${fyStartYear + 1}-03-31`);
  };

  const handleExportRegister = async () => {
    setExportingRegister(true);
    try {
      const req = buildFilterRequest();
      const [rows, fxReport] = await Promise.all([
        typeof paymentPOService.listAllPaymentsForRegister === 'function'
          ? paymentPOService.listAllPaymentsForRegister(req)
          : Promise.resolve(payments),
        typeof paymentPOService.getForexGainLossReport === 'function'
          ? paymentPOService.getForexGainLossReport(req).catch(() => null)
          : Promise.resolve(null),
      ]);
      const forexMap: Record<string, RegisterForexEntry> = {};
      if (fxReport?.vouchers) {
        for (const v of fxReport.vouchers) {
          forexMap[v.paymentId] = {
            bookedInr: v.totalBookedInr,
            realizedForexDiff: v.netForexDiff,
            missingBoeRateCount: v.missingBoeRateCount,
          };
        }
      }
      const label = [
        statusFilter !== 'all' ? statusFilter : 'All Statuses',
        currencyFilter !== 'all' ? currencyFilter : 'All Currencies',
        startDate || endDate ? `${startDate || '...'} to ${endDate || '...'}` : 'All Dates',
      ].join(' | ');
      await exportPaymentRegisterExcel(rows, label, Object.keys(forexMap).length > 0 ? forexMap : undefined);
      toast.success(`Exported ${rows.length} voucher(s) to Payment Register`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setExportingRegister(false);
    }
  };

  const handleOpenConfirmModal = (pay: Payment) => {
    setConfirmTarget(pay);
    setConfirmUTR(pay.referenceNumber || '');
    setConfirmRate(pay.currency === 'INR' ? '1' : pay.exchangeRate && pay.exchangeRate !== 1 ? String(pay.exchangeRate) : '');
    setConfirmValueDate(pay.valueDate || pay.paymentDate || new Date().toISOString().slice(0, 10));
    setConfirmBankAccountId(pay.bankAccountId || '');
    setConfirmCbicHint(null);
    if (pay.currency && pay.currency !== 'INR') {
      cbicRatesService
        .getEffectiveRate(pay.currency, pay.paymentDate)
        .then((res) => setConfirmCbicHint(res?.exchangeRate && res.exchangeRate > 0 ? res.exchangeRate : null))
        .catch(() => setConfirmCbicHint(null));
    }
    setConfirmModalOpen(true);
  };

  const handleConfirmSubmit = async () => {
    if (!confirmTarget) return;
    const rate = confirmTarget.currency === 'INR' ? 1.0 : Number(confirmRate) || 0;
    setConfirming(true);
    try {
      const updated = await paymentPOService.confirmPayment({
        paymentId: confirmTarget.id,
        referenceNumber: confirmUTR.trim(),
        exchangeRate: rate,
        valueDate: confirmValueDate,
        bankAccountId: confirmBankAccountId,
      });
      toast.success(`Payment ${updated.voucherNumber} confirmed`);
      setConfirmModalOpen(false);
      setConfirmTarget(null);
      loadPayments();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setConfirming(false);
    }
  };

  const handleOpenCancelModal = (pay: Payment) => {
    setCancelTarget(pay);
    setCancelReason('');
    setCancelModalOpen(true);
  };

  const handleCancelSubmit = async () => {
    if (!cancelTarget) return;
    setCancelling(true);
    try {
      const res = await paymentPOService.cancelPayment(cancelTarget.id, cancelReason.trim());
      toast.success(`Payment ${res.voucherNumber} cancelled`);
      setCancelModalOpen(false);
      setCancelTarget(null);
      loadPayments();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setCancelling(false);
    }
  };

  const resetBankForm = () => {
    setEditingBankId('');
    setBankFormName('');
    setBankFormAcct('');
    setBankFormBranch('');
    setBankFormIFSC('');
    setBankFormSWIFT('');
    setBankFormADCode('');
    setBankFormTallyLedger('');
    setBankFormCurrencies('USD,EUR,KRW,INR');
    setBankFormDefault(bankAccounts.length === 0);
  };

  const handleSaveBankAccount = async () => {
    setSavingBank(true);
    try {
      await paymentPOService.saveCompanyBankAccount({
        id: editingBankId || undefined,
        bankName: bankFormName,
        accountNumber: bankFormAcct,
        branchName: bankFormBranch,
        ifscCode: bankFormIFSC,
        swiftCode: bankFormSWIFT,
        adCode: bankFormADCode,
        tallyLedgerName: bankFormTallyLedger,
        supportedCurrencies: bankFormCurrencies,
        isDefault: bankFormDefault,
      });
      toast.success('AD bank account saved');
      resetBankForm();
      loadBankAccounts();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingBank(false);
    }
  };

  const handleDeleteBankAccount = async () => {
    if (!deleteBankTarget || deletingBank) return;
    setDeletingBank(true);
    try {
      await paymentPOService.deleteCompanyBankAccount(deleteBankTarget.id);
      toast.success('AD bank account removed');
      if (editingBankId === deleteBankTarget.id) {
        resetBankForm();
      }
      setDeleteBankTarget(null);
      loadBankAccounts();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setDeletingBank(false);
    }
  };

  const handleOpenAnnexure = async (paymentId: string) => {
    try {
      const annx = await paymentPOService.generatePaymentAnnexure(paymentId, currentCompany?.name || '');
      setCurrentAnnexure(annx);
      if (annx.preparedBy && !sigPreparedBy) setSigPreparedBy(annx.preparedBy);
      setAnnexureModalOpen(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleOpenBatchAnnexure = async (batchId: string) => {
    try {
      const annx = await paymentPOService.getApprovalBatchAnnexure(batchId);
      setCurrentBatchAnnexure(annx);
      setBatchAnnexureModalOpen(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleApproveBatch = async (batchId: string) => {
    try {
      const res = await paymentPOService.approveApprovalBatch(batchId);
      toast.success(`Batch ${res.batchNumber} approved`);
      loadBatches();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleCancelBatchSubmit = async () => {
    if (!cancelBatchTarget) return;
    setCancellingBatch(true);
    try {
      const res = await paymentPOService.cancelApprovalBatch(cancelBatchTarget.id, cancelBatchReason.trim());
      toast.success(`Batch ${res.batchNumber} cancelled`);
      setCancelBatchTarget(null);
      setCancelBatchReason('');
      loadBatches();
      loadPayments();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setCancellingBatch(false);
    }
  };

  const persistSignatories = (prep: string, chk: string, app: string) => {
    setSigPreparedBy(prep);
    setSigCheckedBy(chk);
    setSigApprovedBy(app);
    localStorage.setItem('annx_sig_prepared', prep);
    localStorage.setItem('annx_sig_checked', chk);
    localStorage.setItem('annx_sig_approved', app);
  };

  return (
    <div className="space-y-6 p-6">
      {/* Header */}
      <div className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-foreground">Payments & Annexure Generator</h1>
          <p className="text-sm text-muted-foreground">
            Execute batch multi-invoice payments based on fund availability, pay individual invoices, disburse PO advances, and create audit-ready payment annexures.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => { resetBankForm(); setBanksModalOpen(true); }}>
            <Landmark className="mr-2 h-4 w-4" /> AD Banks ({bankAccounts.length})
          </Button>
          <Button variant="outline" size="sm" disabled={exportingRegister} onClick={() => void handleExportRegister()}>
            <FileSpreadsheet className="mr-2 h-4 w-4 text-success" /> {exportingRegister ? 'Exporting...' : 'Export Register'}
          </Button>
          <Button variant="outline" size="sm" onClick={loadPayments}>
            <RefreshCw className="mr-2 h-4 w-4" /> Refresh
          </Button>
          {canWrite && (
            <Button size="sm" onClick={() => setCreateModalOpen(true)}>
              <Plus className="mr-2 h-4 w-4" /> Process Payment
            </Button>
          )}
        </div>
      </div>

      {/* Overview Cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Card className="border-border/50">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardTitle className="text-xs font-semibold uppercase text-muted-foreground">Payment Vouchers</CardTitle>
            <ReceiptIcon className="h-4 w-4 text-primary" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">{summary ? summary.totalVouchers : totalCount}</div>
            <p className="text-xs text-muted-foreground">
              {summary
                ? `${summary.processedCount} Processed · ${summary.draftCount} Draft · ${summary.cancelledCount} Cancelled`
                : 'Processed & draft vouchers'}
            </p>
          </CardContent>
        </Card>

        <Card className="border-border/50">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardTitle className="text-xs font-semibold uppercase text-muted-foreground">By Workflow</CardTitle>
            <Banknote className="h-4 w-4 text-info" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-info">
              {summary ? summary.poAdvanceCount : payments.filter((p) => p.paymentType === 'PO_ADVANCE').length}
              <span className="ml-1.5 text-xs font-normal text-muted-foreground">PO Adv</span>
            </div>
            <p className="text-xs text-muted-foreground">
              {summary
                ? `Batch: ${summary.multiBatchCount} · Single: ${summary.singleInvoiceCount} · Adj: ${summary.advanceAdjCount}`
                : 'Active payment allocations'}
            </p>
          </CardContent>
        </Card>

        <Card className="border-border/50">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardTitle className="text-xs font-semibold uppercase text-muted-foreground">Disbursed by Currency</CardTitle>
            <FileSpreadsheet className="h-4 w-4 text-primary" />
          </CardHeader>
          <CardContent>
            {summary && summary.byCurrency && summary.byCurrency.length > 0 ? (
              <div className="space-y-0.5">
                {summary.byCurrency.map((ct) => (
                  <div key={ct.currency} className="flex items-center justify-between text-xs font-semibold">
                    <span className="text-muted-foreground">{ct.currency} ({ct.count})</span>
                    <span className="text-primary">{formatCurrencyAmount(ct.totalAmount, ct.currency)}</span>
                  </div>
                ))}
              </div>
            ) : (
              <div className="text-sm font-medium text-muted-foreground">No active disbursements</div>
            )}
          </CardContent>
        </Card>

        <Card className="border-border/50">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardTitle className="text-xs font-semibold uppercase text-muted-foreground">INR Equivalent (Rated)</CardTitle>
            <DollarSign className="h-4 w-4 text-success" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-success">
              {summary ? formatINR(summary.totalInrEquivalent) : '—'}
            </div>
            <p className="text-xs text-muted-foreground">
              {summary && summary.unratedNonInrCount > 0
                ? `${summary.unratedNonInrCount} non-INR voucher(s) awaiting bank FX rate`
                : 'Confirmed bank FX rate totals'}
            </p>
          </CardContent>
        </Card>
      </div>

      {/* View Switcher: Vouchers, Batches, FEMA Aging, Forex Gain/Loss */}
      <Tabs value={pageView} onValueChange={(v) => setPageView(v as 'vouchers' | 'batches' | 'fema' | 'forex')} className="w-full">
        <TabsList>
          <TabsTrigger value="vouchers" className="text-xs gap-1.5">
            <FileText className="h-3.5 w-3.5" /> Payment Vouchers ({totalCount})
          </TabsTrigger>
          <TabsTrigger value="batches" className="text-xs gap-1.5">
            <Layers className="h-3.5 w-3.5" /> Monthly Approval Batches ({batches.length})
          </TabsTrigger>
          <TabsTrigger value="fema" className="text-xs gap-1.5">
            FEMA / Due-Date Aging
          </TabsTrigger>
          <TabsTrigger value="forex" className="text-xs gap-1.5">
            Forex Gain / Loss
          </TabsTrigger>
        </TabsList>

        <TabsContent value="vouchers" className="space-y-4 mt-4">
      {/* Filter Toolbar */}
      <Card>
        <CardContent className="p-4">
          <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex flex-1 flex-wrap items-center gap-2">
              {batchFilterId && (
                <Badge variant="info" className="gap-1.5 text-xs">
                  Batch Filter Active
                  <button type="button" className="underline ml-1" onClick={() => setBatchFilterId('')}>Clear</button>
                </Badge>
              )}
              <div className="relative min-w-[240px] flex-1 sm:max-w-xs">
                <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  aria-label="Search payments"
                  placeholder="Search voucher, ref#, bank, notes..."
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  className="pl-9 text-xs"
                />
              </div>

              <Select value={supplierFilter} onValueChange={setSupplierFilter}>
                <SelectTrigger aria-label="Filter by supplier" className="w-[180px] text-xs">
                  <SelectValue placeholder="All Suppliers" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All Suppliers</SelectItem>
                  {suppliers.map((s) => (
                    <SelectItem key={s.id} value={s.id}>{s.supplierName}</SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <Select value={typeFilter} onValueChange={setTypeFilter}>
                <SelectTrigger aria-label="Filter by payment type" className="w-[165px] text-xs">
                  <SelectValue placeholder="All Payment Types" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All Types</SelectItem>
                  <SelectItem value="PO_ADVANCE">PO Advance</SelectItem>
                  <SelectItem value="SINGLE_INVOICE">Single Invoice</SelectItem>
                  <SelectItem value="MULTI_INVOICE_BATCH">Multi-Invoice Batch</SelectItem>
                  <SelectItem value="ADVANCE_ADJUSTMENT">Advance Adjustment</SelectItem>
                </SelectContent>
              </Select>

              <Select value={statusFilter} onValueChange={setStatusFilter}>
                <SelectTrigger aria-label="Filter by status" className="w-[135px] text-xs">
                  <SelectValue placeholder="All Statuses" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All Statuses</SelectItem>
                  <SelectItem value="DRAFT">Draft</SelectItem>
                  <SelectItem value="PROCESSED">Processed</SelectItem>
                  <SelectItem value="CANCELLED">Cancelled</SelectItem>
                </SelectContent>
              </Select>

              <Select value={currencyFilter} onValueChange={setCurrencyFilter}>
                <SelectTrigger aria-label="Filter by currency" className="w-[130px] text-xs">
                  <SelectValue placeholder="All Currencies" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">All Currencies</SelectItem>
                  <SelectItem value="KRW">KRW</SelectItem>
                  <SelectItem value="USD">USD</SelectItem>
                  <SelectItem value="EUR">EUR</SelectItem>
                  <SelectItem value="INR">INR</SelectItem>
                </SelectContent>
              </Select>

              <Input
                type="date"
                aria-label="Start date"
                value={startDate}
                onChange={(e) => setStartDate(e.target.value)}
                className="w-[135px] text-xs"
              />
              <Input
                type="date"
                aria-label="End date"
                value={endDate}
                onChange={(e) => setEndDate(e.target.value)}
                className="w-[135px] text-xs"
              />
            </div>
            <div className="flex flex-wrap items-center gap-1">
              <Button type="button" size="sm" variant="ghost" className="h-7 text-[11px]" onClick={() => applyDatePreset('this_month')}>This Month</Button>
              <Button type="button" size="sm" variant="ghost" className="h-7 text-[11px]" onClick={() => applyDatePreset('last_month')}>Last Month</Button>
              <Button type="button" size="sm" variant="ghost" className="h-7 text-[11px]" onClick={() => applyDatePreset('this_fy')}>This FY</Button>
              {(startDate || endDate) && (
                <Button type="button" size="sm" variant="ghost" className="h-7 text-[11px] text-muted-foreground" onClick={() => applyDatePreset('clear')}>Clear</Button>
              )}
            </div>
          </div>
        </CardContent>
      </Card>

      {/* Payments Table */}
      <Card>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-[140px]">Voucher No.</TableHead>
                <TableHead>Payment Date</TableHead>
                <TableHead>Supplier</TableHead>
                <TableHead>Payment Type</TableHead>
                <TableHead>Mode / Ref</TableHead>
                <TableHead>Remitting Bank</TableHead>
                <TableHead className="text-right">Total Amount</TableHead>
                <TableHead>Status</TableHead>
                <TableHead stickyActions className="text-right">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={9} className="h-32 text-center text-sm text-muted-foreground">
                    Loading Payments...
                  </TableCell>
                </TableRow>
              ) : payments.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={9} className="h-32 text-center text-sm text-muted-foreground">
                    No payment records found matching your filters.
                  </TableCell>
                </TableRow>
              ) : (
                payments
                  .filter((pay) => !batchFilterId || pay.approvalBatchId === batchFilterId)
                  .map((pay) => (
                  <TableRow key={pay.id} className="hover:bg-muted/40">
                    <TableCell className="font-semibold text-primary whitespace-nowrap">
                      <button
                        type="button"
                        className="hover:underline text-left"
                        onClick={() => {
                          setDetailPaymentId(pay.id);
                          setDetailDrawerOpen(true);
                        }}
                      >
                        {pay.voucherNumber}
                      </button>
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground whitespace-nowrap">{pay.paymentDate}</TableCell>
                    <TableCell className="font-medium max-w-[220px] truncate" title={pay.supplierName}>
                      {pay.supplierName}
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant={
                          pay.paymentType === 'PO_ADVANCE'
                            ? 'info'
                            : pay.paymentType === 'MULTI_INVOICE_BATCH'
                            ? 'secondary'
                            : pay.paymentType === 'ADVANCE_ADJUSTMENT'
                            ? 'warning'
                            : 'success'
                        }
                        className="whitespace-nowrap"
                      >
                        {pay.paymentType.replace(/_/g, ' ')}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-xs">
                      <div className="font-medium">{pay.paymentMode.replace(/_/g, ' ')}</div>
                      <div className="text-[11px] text-muted-foreground font-mono">{pay.referenceNumber || 'No Ref'}</div>
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">{pay.bankName || 'Treasury'}</TableCell>
                    <TableCell className="text-right whitespace-nowrap">
                      <div className="font-bold text-success">
                        {formatCurrencyAmount(pay.totalAmount, pay.currency)}
                      </div>
                      <div className="text-[11px] text-muted-foreground">
                        {pay.inrEquivalent != null
                          ? formatINR(pay.inrEquivalent)
                          : pay.currency !== 'INR'
                          ? 'FX rate pending'
                          : ''}
                      </div>
                    </TableCell>
                    <TableCell>
                      {pay.status === 'DRAFT' ? (
                        <Badge variant="warning">Draft</Badge>
                      ) : pay.status === 'CANCELLED' ? (
                        <Badge variant="destructive" title={pay.cancelReason || 'Cancelled'}>
                          Cancelled
                        </Badge>
                      ) : (
                        <Badge variant="success">Processed</Badge>
                      )}
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex items-center justify-end gap-1.5">
                        {pay.status === 'DRAFT' && canApprove && (
                          <Button
                            variant="outline"
                            size="sm"
                            className="h-8 gap-1 text-xs border-success-border text-success hover:bg-success-subtle"
                            onClick={() => handleOpenConfirmModal(pay)}
                          >
                            <CheckCircle2 className="h-3.5 w-3.5" /> Confirm
                          </Button>
                        )}
                        {pay.status !== 'CANCELLED' && canApprove && (
                          <Button
                            variant="ghost"
                            size="sm"
                            className="h-8 gap-1 text-xs text-destructive hover:bg-destructive-subtle"
                            onClick={() => handleOpenCancelModal(pay)}
                          >
                            <XCircle className="h-3.5 w-3.5" /> Cancel
                          </Button>
                        )}
                        <Button
                          variant="outline"
                          size="sm"
                          className="h-8 gap-1 text-xs"
                          onClick={() => handleOpenAnnexure(pay.id)}
                        >
                          <FileText className="h-3.5 w-3.5 text-primary" /> Annexure
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>

          <div className="flex items-center justify-between text-sm text-muted-foreground pt-4">
            <span>
              Page {page} of {Math.max(1, Math.ceil(totalCount / pageSize))}
            </span>
            <div className="flex gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                Previous
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={page >= Math.max(1, Math.ceil(totalCount / pageSize))}
                onClick={() => setPage((p) => Math.min(Math.max(1, Math.ceil(totalCount / pageSize)), p + 1))}
              >
                Next
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
        </TabsContent>

        <TabsContent value="batches" className="mt-4">
          <Card>
            <CardContent className="p-0">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Batch No.</TableHead>
                    <TableHead>Month / Title</TableHead>
                    <TableHead>Suppliers</TableHead>
                    <TableHead>Vouchers</TableHead>
                    <TableHead>Currency Totals</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead className="text-right">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {batches.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={7} className="h-28 text-center text-sm text-muted-foreground">
                        No Monthly Approval Batches yet. Create one from the Monthly Import Report page.
                      </TableCell>
                    </TableRow>
                  ) : (
                    batches.map((b) => (
                      <TableRow key={b.id} className="hover:bg-muted/40">
                        <TableCell className="font-semibold text-primary">
                          <button
                            type="button"
                            className="hover:underline"
                            onClick={() => {
                              setBatchFilterId(b.id);
                              setPageView('vouchers');
                            }}
                          >
                            {b.batchNumber}
                          </button>
                        </TableCell>
                        <TableCell className="text-xs">
                          <div className="font-medium">{b.title}</div>
                          <div className="text-muted-foreground">{b.batchMonth} · {b.invoiceCount} invoice(s)</div>
                        </TableCell>
                        <TableCell className="text-xs">{b.supplierCount}</TableCell>
                        <TableCell className="text-xs">
                          {b.processedCount}/{b.voucherCount} processed
                        </TableCell>
                        <TableCell className="text-xs">
                          <div className="space-y-0.5">
                            {(b.currencyTotals || []).map((ct) => (
                              <div key={ct.currency} className="font-semibold">
                                {formatCurrencyAmount(ct.totalAmount, ct.currency)}
                              </div>
                            ))}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge
                            variant={
                              b.status === 'COMPLETED' || b.status === 'APPROVED'
                                ? 'success'
                                : b.status === 'CANCELLED'
                                ? 'destructive'
                                : 'warning'
                            }
                          >
                            {b.status}
                          </Badge>
                        </TableCell>
                        <TableCell className="text-right">
                          <div className="flex items-center justify-end gap-1.5">
                            {b.status === 'DRAFT' && canApprove && (
                              <Button
                                variant="outline"
                                size="sm"
                                className="h-8 text-xs border-success-border text-success hover:bg-success-subtle"
                                onClick={() => void handleApproveBatch(b.id)}
                              >
                                <CheckCircle2 className="mr-1 h-3.5 w-3.5" /> Approve
                              </Button>
                            )}
                            {b.status !== 'CANCELLED' && b.status !== 'COMPLETED' && canApprove && (
                              <Button
                                variant="ghost"
                                size="sm"
                                className="h-8 text-xs text-destructive hover:bg-destructive-subtle"
                                onClick={() => { setCancelBatchTarget(b); setCancelBatchReason(''); }}
                              >
                                <XCircle className="mr-1 h-3.5 w-3.5" /> Cancel
                              </Button>
                            )}
                            <Button
                              variant="outline"
                              size="sm"
                              className="h-8 text-xs gap-1"
                              onClick={() => void handleOpenBatchAnnexure(b.id)}
                            >
                              <FileText className="h-3.5 w-3.5 text-primary" /> Batch Annexure
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="fema" className="mt-4">
          <FEMAAgingTab canWrite={canWrite} />
        </TabsContent>

        <TabsContent value="forex" className="mt-4">
          <ForexGainLossTab
            supplierId={supplierFilter}
            currency={currencyFilter}
            startDate={startDate}
            endDate={endDate}
            onInspectPayment={(id) => {
              setDetailPaymentId(id);
              setDetailDrawerOpen(true);
            }}
          />
        </TabsContent>
      </Tabs>

      <ProcessPaymentDialog
        open={createModalOpen}
        onOpenChange={setCreateModalOpen}
        suppliers={suppliers}
        bankAccounts={bankAccounts}
        defaultBankName={currentCompany?.bankName || ''}
        defaultBankAccountNo={currentCompany?.accountNumber || ''}
        canWrite={canWrite}
        canApprove={canApprove}
        onOpenManageBanks={() => {
          resetBankForm();
          setBanksModalOpen(true);
        }}
        onCreated={loadPayments}
      />

      <PaymentDetailDrawer
        open={detailDrawerOpen}
        onOpenChange={setDetailDrawerOpen}
        paymentId={detailPaymentId}
        canWrite={canWrite}
        canApprove={canApprove}
        canDelete={canDelete}
        canTallyPush={canTallyPush}
        onOpenAnnexure={(id) => void handleOpenAnnexure(id)}
        onConfirm={handleOpenConfirmModal}
        onCancel={handleOpenCancelModal}
      />

      {/* Confirm Draft Payment Dialog */}
      {confirmTarget && (
        <Dialog open={confirmModalOpen} onOpenChange={setConfirmModalOpen}>
          <DialogContent className="max-w-lg">
            <DialogHeader>
              <DialogTitle>Confirm Payment {confirmTarget.voucherNumber}</DialogTitle>
              <DialogDescription>
                {confirmTarget.supplierName} — {formatCurrencyAmount(confirmTarget.totalAmount, confirmTarget.currency)}
              </DialogDescription>
            </DialogHeader>
            <div className="space-y-3 text-xs">
              <div>
                <Label htmlFor="confirm-utr" className="text-xs">Bank UTR / SWIFT Reference *</Label>
                <Input
                  id="confirm-utr"
                  value={confirmUTR}
                  onChange={(e) => setConfirmUTR(e.target.value)}
                  placeholder="Enter bank UTR / SWIFT reference"
                  className="mt-1 text-xs font-mono"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <Label htmlFor="confirm-fx-rate" className="text-xs">Actual Bank FX Rate ({confirmTarget.currency} → INR) *</Label>
                  <Input
                    id="confirm-fx-rate"
                    type="number"
                    step="0.0001"
                    disabled={confirmTarget.currency === 'INR'}
                    value={confirmTarget.currency === 'INR' ? '1.0' : confirmRate}
                    onChange={(e) => setConfirmRate(e.target.value)}
                    placeholder="Enter bank TT rate"
                    className="mt-1 text-xs"
                  />
                  {confirmCbicHint && (
                    <p className="text-[10px] text-muted-foreground mt-1">CBIC customs hint: ₹{confirmCbicHint.toFixed(2)}</p>
                  )}
                </div>
                <div>
                  <Label htmlFor="confirm-value-date" className="text-xs">Value Date</Label>
                  <Input
                    id="confirm-value-date"
                    type="date"
                    value={confirmValueDate}
                    onChange={(e) => setConfirmValueDate(e.target.value)}
                    className="mt-1 text-xs"
                  />
                </div>
              </div>
              {bankAccounts.length > 0 && (
                <div>
                  <Label htmlFor="confirm-ad-bank" className="text-xs">Remitting AD Bank</Label>
                  <Select value={confirmBankAccountId} onValueChange={setConfirmBankAccountId}>
                    <SelectTrigger id="confirm-ad-bank" className="mt-1 text-xs">
                      <SelectValue placeholder="Select AD bank account" />
                    </SelectTrigger>
                    <SelectContent>
                      {bankAccounts.map((b) => (
                        <SelectItem key={b.id} value={b.id}>
                          {b.bankName} {b.accountNumber ? `(${b.accountNumber})` : ''}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              )}
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={() => setConfirmModalOpen(false)}>Close</Button>
              <Button onClick={() => void handleConfirmSubmit()} disabled={confirming}>
                {confirming ? 'Confirming...' : 'Confirm Payment'}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}

      {/* Cancel Payment Dialog */}
      {cancelTarget && (
        <Dialog open={cancelModalOpen} onOpenChange={setCancelModalOpen}>
          <DialogContent className="max-w-md">
            <DialogHeader>
              <DialogTitle>Cancel Payment {cancelTarget.voucherNumber}?</DialogTitle>
              <DialogDescription>
                Cancelling releases all allocated invoice and PO milestone balances. This action is audited.
              </DialogDescription>
            </DialogHeader>
            <div>
              <Label htmlFor="cancel-payment-reason" className="text-xs">Cancellation Reason *</Label>
              <Input
                id="cancel-payment-reason"
                value={cancelReason}
                onChange={(e) => setCancelReason(e.target.value)}
                placeholder="Reason for cancellation..."
                className="mt-1 text-xs"
              />
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={() => setCancelModalOpen(false)}>Keep Voucher</Button>
              <Button
                variant="destructive"
                disabled={!cancelReason.trim() || cancelling}
                onClick={() => void handleCancelSubmit()}
              >
                {cancelling ? 'Cancelling...' : 'Cancel Voucher'}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}

      {/* AD Bank Accounts Manager Dialog */}
      <Dialog open={banksModalOpen} onOpenChange={setBanksModalOpen}>
        <DialogContent className="max-w-2xl max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Landmark className="h-4 w-4 text-primary" /> Corporate AD Bank Accounts
            </DialogTitle>
            <DialogDescription>
              Configure Authorised Dealer (AD) banks (e.g. Shinhan Bank, KEB Hana Bank, Citi Bank) for import remittances.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4 text-xs">
            {bankAccounts.length > 0 && (
              <div className="border rounded-md divide-y">
                {bankAccounts.map((b) => (
                  <div key={b.id} className="p-2.5 flex items-center justify-between gap-2">
                    <div>
                      <div className="font-semibold flex items-center gap-1.5">
                        {b.bankName}
                        {b.isDefault && <Badge className="bg-primary/15 text-primary text-[10px]">Default</Badge>}
                      </div>
                      <div className="text-muted-foreground font-mono text-[11px]">
                        Acct: {b.accountNumber || '—'} · SWIFT: {b.swiftCode || '—'} · AD: {b.adCode || '—'}
                        {b.tallyLedgerName ? ` · Tally: ${b.tallyLedgerName}` : ''} · {b.supportedCurrencies}
                      </div>
                    </div>
                    <div className="flex items-center gap-1">
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-7 text-xs"
                        onClick={() => {
                          setEditingBankId(b.id);
                          setBankFormName(b.bankName);
                          setBankFormAcct(b.accountNumber);
                          setBankFormBranch(b.branchName);
                          setBankFormIFSC(b.ifscCode);
                          setBankFormSWIFT(b.swiftCode);
                          setBankFormADCode(b.adCode);
                          setBankFormTallyLedger(b.tallyLedgerName || '');
                          setBankFormCurrencies(b.supportedCurrencies);
                          setBankFormDefault(b.isDefault);
                        }}
                      >
                        Edit
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        aria-label={`Delete ${b.bankName}`}
                        className="h-7 text-destructive hover:bg-destructive-subtle"
                        onClick={() => setDeleteBankTarget(b)}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}

            <div className="rounded-md border p-3 space-y-3 bg-muted/20">
              <div className="font-semibold">{editingBankId ? 'Edit AD Bank Account' : 'Add AD Bank Account'}</div>
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <Label htmlFor="ad-bank-name" className="text-[11px]">Bank Name *</Label>
                  <Input id="ad-bank-name" value={bankFormName} onChange={(e) => setBankFormName(e.target.value)} placeholder="Shinhan Bank" className="mt-1 h-8 text-xs" />
                </div>
                <div>
                  <Label htmlFor="ad-bank-acct" className="text-[11px]">Account Number</Label>
                  <Input id="ad-bank-acct" value={bankFormAcct} onChange={(e) => setBankFormAcct(e.target.value)} placeholder="Account No." className="mt-1 h-8 text-xs font-mono" />
                </div>
                <div>
                  <Label htmlFor="ad-bank-branch" className="text-[11px]">Branch</Label>
                  <Input id="ad-bank-branch" value={bankFormBranch} onChange={(e) => setBankFormBranch(e.target.value)} placeholder="Branch" className="mt-1 h-8 text-xs" />
                </div>
                <div>
                  <Label htmlFor="ad-bank-ifsc" className="text-[11px]">IFSC Code</Label>
                  <Input id="ad-bank-ifsc" value={bankFormIFSC} onChange={(e) => setBankFormIFSC(e.target.value)} placeholder="IFSC" className="mt-1 h-8 text-xs font-mono" />
                </div>
                <div>
                  <Label htmlFor="ad-bank-swift" className="text-[11px]">SWIFT Code</Label>
                  <Input id="ad-bank-swift" value={bankFormSWIFT} onChange={(e) => setBankFormSWIFT(e.target.value)} placeholder="SWIFT / BIC" className="mt-1 h-8 text-xs font-mono" />
                </div>
                <div>
                  <Label htmlFor="ad-bank-adcode" className="text-[11px]">AD Code</Label>
                  <Input id="ad-bank-adcode" value={bankFormADCode} onChange={(e) => setBankFormADCode(e.target.value)} placeholder="RBI AD Code" className="mt-1 h-8 text-xs font-mono" />
                </div>
                <div>
                  <Label htmlFor="ad-bank-tally-ledger" className="text-[11px]">Tally Bank Ledger</Label>
                  <Input id="ad-bank-tally-ledger" value={bankFormTallyLedger} onChange={(e) => setBankFormTallyLedger(e.target.value)} placeholder="e.g. Shinhan Bank - Current A/c" className="mt-1 h-8 text-xs" />
                </div>
                <div>
                  <Label htmlFor="ad-bank-currencies" className="text-[11px]">Supported Currencies</Label>
                  <Input id="ad-bank-currencies" value={bankFormCurrencies} onChange={(e) => setBankFormCurrencies(e.target.value)} className="mt-1 h-8 text-xs" />
                </div>
                <div className="col-span-2 flex items-center justify-end">
                  <label className="flex items-center gap-1.5 cursor-pointer">
                    <input type="checkbox" checked={bankFormDefault} onChange={(e) => setBankFormDefault(e.target.checked)} />
                    <span>Set as Default</span>
                  </label>
                </div>
              </div>
              <div className="flex justify-end gap-2">
                {editingBankId && (
                  <Button size="sm" variant="outline" onClick={resetBankForm}>Cancel Edit</Button>
                )}
                <Button size="sm" disabled={!bankFormName.trim() || savingBank} onClick={() => void handleSaveBankAccount()}>
                  {savingBank ? 'Saving...' : editingBankId ? 'Update Bank' : 'Add Bank'}
                </Button>
              </div>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setBanksModalOpen(false)}>Close</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Payment Annexure View & Export Dialog */}
      {currentAnnexure && (
        <Dialog open={annexureModalOpen} onOpenChange={setAnnexureModalOpen}>
          <DialogContent className="max-w-5xl max-h-[92vh] overflow-y-auto">
            <DialogHeader>
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <DialogTitle className="text-lg flex items-center gap-2">
                    <FileCheck2 className="h-5 w-5 text-success" />
                    Payment Approval Annexure
                  </DialogTitle>
                  <DialogDescription>
                    Annexure Ref: {currentAnnexure.annexureNumber} | Voucher: {currentAnnexure.paymentVoucherNumber}
                    {currentAnnexure.remitterIec ? ` | IEC: ${currentAnnexure.remitterIec}` : ''}
                    {currentAnnexure.remitterGstin ? ` | GSTIN: ${currentAnnexure.remitterGstin}` : ''}
                  </DialogDescription>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <label className="flex items-center gap-1.5 text-xs mr-2 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={includeInrInAnnexure}
                      onChange={(e) => setIncludeInrInAnnexure(e.target.checked)}
                    />
                    Include INR
                  </label>
                  <label className="flex items-center gap-1.5 text-xs mr-2 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={annxIncludeCoveringLetter}
                      onChange={(e) => setAnnxIncludeCoveringLetter(e.target.checked)}
                    />
                    AD Bank Covering Sheet (PDF)
                  </label>
                  {annxIncludeCoveringLetter && (
                    <>
                      <Select value={annxPurposeCode} onValueChange={setAnnxPurposeCode}>
                        <SelectTrigger aria-label="RBI Purpose Code" className="h-8 w-[205px] text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="S0102">S0102 — Import of Goods</SelectItem>
                          <SelectItem value="S0101">S0101 — Advance for Import</SelectItem>
                          <SelectItem value="S0103">S0103 — Other Imports</SelectItem>
                        </SelectContent>
                      </Select>
                      <Select value={annxChargesBearer} onValueChange={setAnnxChargesBearer}>
                        <SelectTrigger aria-label="Bank Charges Bearer" className="h-8 w-[90px] text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="OUR">OUR</SelectItem>
                          <SelectItem value="SHA">SHA</SelectItem>
                          <SelectItem value="BEN">BEN</SelectItem>
                        </SelectContent>
                      </Select>
                    </>
                  )}
                  <Button size="sm" variant="outline" onClick={() => window.print()}>
                    <Printer className="mr-1.5 h-3.5 w-3.5" /> Print
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() =>
                      void exportPaymentAnnexureExcel(currentAnnexure, {
                        includeInr: includeInrInAnnexure,
                        preparedBy: sigPreparedBy,
                        checkedBy: sigCheckedBy,
                        approvedBy: sigApprovedBy,
                      })
                    }
                  >
                    <FileSpreadsheet className="mr-1.5 h-3.5 w-3.5 text-success" /> Excel
                  </Button>
                  <Button
                    size="sm"
                    onClick={() =>
                      void exportPaymentAnnexurePdf(currentAnnexure, {
                        includeInr: includeInrInAnnexure,
                        preparedBy: sigPreparedBy,
                        checkedBy: sigCheckedBy,
                        approvedBy: sigApprovedBy,
                        includeCoveringLetter: annxIncludeCoveringLetter,
                        rbiPurposeCode: annxPurposeCode,
                        bankChargesBearer: annxChargesBearer,
                      })
                    }
                  >
                    <Download className="mr-1.5 h-3.5 w-3.5" /> PDF
                  </Button>
                </div>
              </div>
            </DialogHeader>

            <div className="min-w-0 space-y-4 py-2 text-xs">
              {currentAnnexure.status === 'DRAFT' && (
                <div className="rounded-md border border-destructive-border bg-destructive-subtle px-3 py-2 text-center font-bold text-destructive">
                  DRAFT — FOR INTERNAL APPROVAL ONLY (BANK UTR / EXECUTION PENDING)
                </div>
              )}

              {/* Remitter & Beneficiary Cards */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div className="rounded-lg border p-3 bg-muted/30">
                  <span className="font-bold text-[11px] text-muted-foreground uppercase">Remitter Details</span>
                  <div className="mt-1 font-semibold text-sm">{currentAnnexure.remitterCompany}</div>
                  {currentAnnexure.remitterAddress && (
                    <div className="text-muted-foreground">{currentAnnexure.remitterAddress}</div>
                  )}
                  <div className="text-muted-foreground">
                    AD Bank: {currentAnnexure.remitterBank || '—'} ({currentAnnexure.remitterBranch || 'Primary'})
                  </div>
                  <div className="text-muted-foreground font-mono">
                    Acct: {currentAnnexure.remitterAccount || '—'} | IFSC: {currentAnnexure.remitterIfsc || '—'}
                  </div>
                  <div className="text-muted-foreground font-mono">
                    Bank Ref / UTR: {currentAnnexure.referenceNumber || 'PENDING'}
                  </div>
                </div>

                <div className="rounded-lg border p-3 bg-muted/30">
                  <span className="font-bold text-[11px] text-muted-foreground uppercase">Beneficiary Details</span>
                  <div className="mt-1 font-semibold text-sm">{currentAnnexure.beneficiaryName || currentAnnexure.supplierName}</div>
                  <div className="text-muted-foreground">Country: {currentAnnexure.supplierCountry}</div>
                  <div className="text-muted-foreground">Bank: {currentAnnexure.beneficiaryBank || 'N/A'}</div>
                  <div className="text-muted-foreground font-mono">Account / IBAN: {currentAnnexure.beneficiaryAccount || currentAnnexure.beneficiaryIban || 'N/A'}</div>
                  <div className="text-muted-foreground font-mono">SWIFT: {currentAnnexure.beneficiarySwift || 'MISSING SWIFT'}</div>
                </div>
              </div>

              {/* Items Table */}
              <div className="border rounded-md overflow-x-auto">
                <Table>
                  <TableHeader className="bg-muted/50 text-[11px]">
                    <TableRow>
                      <TableHead className="w-[30px]">#</TableHead>
                      <TableHead>Doc Type</TableHead>
                      <TableHead>Doc Number</TableHead>
                      <TableHead>Doc Date</TableHead>
                      <TableHead>BL / AWB</TableHead>
                      <TableHead>BOE No.</TableHead>
                      <TableHead className="text-right">Gross ({currentAnnexure.currency})</TableHead>
                      <TableHead className="text-right">Adv. Adjusted</TableHead>
                      <TableHead className="text-right">Deductions</TableHead>
                      <TableHead className="text-right font-bold">Net Remittance</TableHead>
                      <TableHead>Terms / Milestone</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {currentAnnexure.items.map((it) => (
                      <TableRow key={it.slNo}>
                        <TableCell className="font-medium">{it.slNo}</TableCell>
                        <TableCell><Badge variant="outline">{it.documentType}</Badge></TableCell>
                        <TableCell className="font-semibold text-primary whitespace-nowrap">{it.documentNumber}</TableCell>
                        <TableCell className="text-muted-foreground whitespace-nowrap">{it.documentDate}</TableCell>
                        <TableCell className="text-muted-foreground font-mono">{it.blAwbNumber || '—'}</TableCell>
                        <TableCell className="text-muted-foreground font-mono">{it.boeNumber || '—'}</TableCell>
                        <TableCell className="text-right">{it.grossAmount.toFixed(2)}</TableCell>
                        <TableCell className="text-right text-warning">
                          {it.advanceAdjusted > 0 ? `-${it.advanceAdjusted.toFixed(2)}` : '0.00'}
                        </TableCell>
                        <TableCell className="text-right text-destructive">
                          {it.deductions > 0 ? `-${it.deductions.toFixed(2)}` : '0.00'}
                        </TableCell>
                        <TableCell className="text-right font-bold text-success">{it.netAmount.toFixed(2)}</TableCell>
                        <TableCell className="text-xs text-muted-foreground">{it.paymentTermMilestone}</TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>

              {/* Summary & Amount in Words */}
              <div className="rounded-lg bg-success-subtle border border-success-border p-3 space-y-1">
                <div className="flex justify-between text-sm font-bold text-foreground">
                  <span>Total Net Remittance:</span>
                  <span className="text-success">
                    {formatCurrencyAmount(currentAnnexure.totalNetAmount, currentAnnexure.currency)}
                    {includeInrInAnnexure && currentAnnexure.inrEquivalent != null
                      ? ` (${formatINR(currentAnnexure.inrEquivalent)})`
                      : ''}
                  </span>
                </div>
                <div className="text-xs text-muted-foreground font-medium">
                  <strong className="text-foreground">Amount in Words:</strong> {currentAnnexure.netAmountInWords}
                </div>
              </div>

              {/* Editable Signatory Overrides */}
              <div className="grid grid-cols-3 gap-4 pt-3 border-t">
                <div>
                  <Label htmlFor="annx-sig-prepared" className="text-[11px] text-muted-foreground">Prepared By</Label>
                  <Input
                    id="annx-sig-prepared"
                    value={sigPreparedBy}
                    onChange={(e) => persistSignatories(e.target.value, sigCheckedBy, sigApprovedBy)}
                    className="mt-1 h-8 text-xs"
                  />
                </div>
                <div>
                  <Label htmlFor="annx-sig-checked" className="text-[11px] text-muted-foreground">Checked By</Label>
                  <Input
                    id="annx-sig-checked"
                    value={sigCheckedBy}
                    onChange={(e) => persistSignatories(sigPreparedBy, e.target.value, sigApprovedBy)}
                    className="mt-1 h-8 text-xs"
                  />
                </div>
                <div>
                  <Label htmlFor="annx-sig-approved" className="text-[11px] text-muted-foreground">Approved By</Label>
                  <Input
                    id="annx-sig-approved"
                    value={sigApprovedBy}
                    onChange={(e) => persistSignatories(sigPreparedBy, sigCheckedBy, e.target.value)}
                    className="mt-1 h-8 text-xs"
                  />
                </div>
              </div>
            </div>

            <DialogFooter>
              <Button onClick={() => setAnnexureModalOpen(false)}>Close</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}

      {/* Multi-Supplier Monthly Approval Batch Annexure Dialog */}
      {currentBatchAnnexure && (
        <Dialog open={batchAnnexureModalOpen} onOpenChange={setBatchAnnexureModalOpen}>
          <DialogContent className="max-w-5xl max-h-[92vh] overflow-y-auto">
            <DialogHeader>
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <div>
                  <DialogTitle className="text-lg flex items-center gap-2">
                    <Layers className="h-5 w-5 text-primary" />
                    Monthly Payment Approval Batch — {currentBatchAnnexure.batchNumber}
                  </DialogTitle>
                  <DialogDescription>
                    {currentBatchAnnexure.title} | Status: {currentBatchAnnexure.status}
                  </DialogDescription>
                </div>
                <div className="flex gap-2">
                  <Button size="sm" variant="outline" onClick={() => window.print()}>
                    <Printer className="mr-1.5 h-3.5 w-3.5" /> Print
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() =>
                      void exportApprovalBatchExcel(currentBatchAnnexure, {
                        preparedBy: sigPreparedBy,
                        checkedBy: sigCheckedBy,
                        approvedBy: sigApprovedBy,
                      })
                    }
                  >
                    <FileSpreadsheet className="mr-1.5 h-3.5 w-3.5 text-success" /> Excel
                  </Button>
                  <Button
                    size="sm"
                    onClick={() =>
                      void exportApprovalBatchPdf(currentBatchAnnexure, {
                        preparedBy: sigPreparedBy,
                        checkedBy: sigCheckedBy,
                        approvedBy: sigApprovedBy,
                      })
                    }
                  >
                    <Download className="mr-1.5 h-3.5 w-3.5" /> PDF
                  </Button>
                </div>
              </div>
            </DialogHeader>

            <div className="min-w-0 space-y-4 py-2 text-xs">
              <div className="border rounded-md overflow-x-auto">
                <Table>
                  <TableHeader className="bg-muted/50 text-[11px]">
                    <TableRow>
                      <TableHead>Voucher #</TableHead>
                      <TableHead>Supplier</TableHead>
                      <TableHead>Invoices</TableHead>
                      <TableHead>Currency</TableHead>
                      <TableHead className="text-right">Net Payable</TableHead>
                      <TableHead>Beneficiary SWIFT</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(currentBatchAnnexure.supplierSubtotals || []).map((s) => (
                      <TableRow key={s.voucherId}>
                        <TableCell className="font-semibold text-primary">{s.voucherNumber}</TableCell>
                        <TableCell className="font-medium">{s.supplierName}</TableCell>
                        <TableCell>{s.invoiceCount}</TableCell>
                        <TableCell>{s.currency}</TableCell>
                        <TableCell className="text-right font-bold">
                          {formatCurrencyAmount(s.totalNetAmount, s.currency)}
                        </TableCell>
                        <TableCell>
                          {s.missingSwiftWarning ? (
                            <Badge variant="warning">
                              Missing SWIFT
                            </Badge>
                          ) : (
                            <span className="font-mono text-muted-foreground">{s.beneficiarySwift}</span>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>

              <div className="rounded-lg bg-success-subtle border border-success-border p-3 flex flex-wrap gap-4">
                <span className="font-bold text-foreground">Currency Totals:</span>
                {(currentBatchAnnexure.currencyTotals || []).map((ct) => (
                  <span key={ct.currency} className="font-semibold text-success">
                    {formatCurrencyAmount(ct.totalAmount, ct.currency)} ({ct.count} voucher{ct.count === 1 ? '' : 's'})
                  </span>
                ))}
              </div>
            </div>

            <DialogFooter>
              <Button onClick={() => setBatchAnnexureModalOpen(false)}>Close</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}

      {/* Cancel Approval Batch Dialog */}
      {cancelBatchTarget && (
        <Dialog open={!!cancelBatchTarget} onOpenChange={(open) => { if (!open) setCancelBatchTarget(null); }}>
          <DialogContent className="max-w-md">
            <DialogHeader>
              <DialogTitle>Cancel Batch {cancelBatchTarget.batchNumber}?</DialogTitle>
              <DialogDescription>
                Cancelling releases all draft vouchers and invoice reservations in this batch.
              </DialogDescription>
            </DialogHeader>
            <div>
              <Label htmlFor="cancel-batch-reason" className="text-xs">Cancellation Reason *</Label>
              <Input
                id="cancel-batch-reason"
                value={cancelBatchReason}
                onChange={(e) => setCancelBatchReason(e.target.value)}
                placeholder="Reason for cancellation..."
                className="mt-1 text-xs"
              />
            </div>
            <DialogFooter>
              <Button variant="outline" onClick={() => setCancelBatchTarget(null)}>Keep Batch</Button>
              <Button
                variant="destructive"
                disabled={!cancelBatchReason.trim() || cancellingBatch}
                onClick={() => void handleCancelBatchSubmit()}
              >
                {cancellingBatch ? 'Cancelling...' : 'Cancel Batch'}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}

      {/* Delete AD Bank Confirmation */}
      <AlertDialogPrimitive.Root
        open={Boolean(deleteBankTarget)}
        onOpenChange={(o) => {
          if (!o && !deletingBank) setDeleteBankTarget(null);
        }}
      >
        <AlertDialogPrimitive.Portal>
          <AlertDialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs" />
          <AlertDialogPrimitive.Content className="fixed top-1/2 left-1/2 z-50 grid w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border border-border bg-card p-5 sm:p-6 shadow-lg">
            <div className="space-y-1.5">
              <AlertDialogPrimitive.Title className="flex items-center gap-2 text-lg font-semibold tracking-tight">
                <Trash2 className="h-5 w-5 text-destructive" />
                Remove Corporate AD Bank Account?
              </AlertDialogPrimitive.Title>
              <AlertDialogPrimitive.Description className="text-sm text-muted-foreground">
                This will remove or deactivate{' '}
                <strong>{deleteBankTarget?.bankName}</strong>
                {deleteBankTarget?.accountNumber ? ` (${deleteBankTarget.accountNumber})` : ''} from corporate AD bank accounts.
              </AlertDialogPrimitive.Description>
            </div>
            <div className="flex flex-wrap justify-end gap-2 pt-2">
              <AlertDialogPrimitive.Cancel asChild>
                <Button type="button" variant="outline" disabled={deletingBank}>
                  Cancel
                </Button>
              </AlertDialogPrimitive.Cancel>
              <Button
                type="button"
                variant="destructive"
                disabled={deletingBank}
                onClick={() => void handleDeleteBankAccount()}
              >
                {deletingBank ? 'Removing...' : 'Remove Bank'}
              </Button>
            </div>
          </AlertDialogPrimitive.Content>
        </AlertDialogPrimitive.Portal>
      </AlertDialogPrimitive.Root>
    </div>
  );
}

function ReceiptIcon(props: React.SVGProps<SVGSVGElement>) {
  return (
    <svg
      {...props}
      xmlns="http://www.w3.org/2000/svg"
      width="24"
      height="24"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M4 2v20l2-1 2 1 2-1 2 1 2-1 2 1 2-1 2 1V2l-2 1-2-1-2 1-2-1-2 1-2-1-2 1Z" />
      <path d="M16 8h-6a2 2 0 1 0 0 4h4a2 2 0 1 1 0 4H8" />
      <path d="M12 17.5v-11" />
    </svg>
  );
}
