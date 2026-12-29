import * as React from 'react';
import {
  AlertTriangle,
  Banknote,
  CreditCard,
  FileSpreadsheet,
  Search,
  Sparkles,
  Wallet,
} from 'lucide-react';
import { toast } from 'sonner';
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
import { formatCurrencyAmount, formatINR } from '@/lib/format';
import { cbicRatesService } from '@/services/cbic-rates-service';
import type { Supplier } from '@/services/master-service';
import {
  paymentPOService,
  type BankMismatchWarning,
  type CompanyBankAccount,
  type InvoicePaymentCandidate,
  type PaymentAllocationInput,
  type PaymentInput,
  type PurchaseOrder,
} from '@/services/payment-po-service';

type AllocationStrategy = 'due_date' | 'fifo' | 'smallest' | 'pro_rata';

interface ProcessPaymentDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  suppliers: Supplier[];
  bankAccounts: CompanyBankAccount[];
  defaultBankName?: string;
  defaultBankAccountNo?: string;
  canWrite: boolean;
  canApprove: boolean;
  onOpenManageBanks: () => void;
  onCreated: () => void;
}

export function ProcessPaymentDialog({
  open,
  onOpenChange,
  suppliers,
  bankAccounts,
  defaultBankName = '',
  defaultBankAccountNo = '',
  canWrite,
  canApprove,
  onOpenManageBanks,
  onCreated,
}: ProcessPaymentDialogProps) {
  const [submitting, setSubmitting] = React.useState(false);
  const [paymentWorkflow, setPaymentWorkflow] = React.useState<'multi_invoice' | 'single_invoice' | 'po_advance'>('multi_invoice');

  // Common header
  const [paymentDate, setPaymentDate] = React.useState(new Date().toISOString().slice(0, 10));
  const [selectedSupplierId, setSelectedSupplierId] = React.useState('');
  const [paymentMode, setPaymentMode] = React.useState('WIRE_TRANSFER');
  const [currency, setCurrency] = React.useState('USD');
  const [exchangeRateInput, setExchangeRateInput] = React.useState('');
  const [cbicRateHint, setCbicRateHint] = React.useState<number | null>(null);
  const [selectedBankAccountId, setSelectedBankAccountId] = React.useState('');
  const [bankName, setBankName] = React.useState('');
  const [bankAccountNo, setBankAccountNo] = React.useState('');
  const [referenceNumber, setReferenceNumber] = React.useState('');
  const [paymentNotes, setPaymentNotes] = React.useState('');
  const [bankMismatchWarnings, setBankMismatchWarnings] = React.useState<BankMismatchWarning[]>([]);

  // Candidates & POs
  const [candidateInvoices, setCandidateInvoices] = React.useState<InvoicePaymentCandidate[]>([]);
  const [supplierPOs, setSupplierPOs] = React.useState<PurchaseOrder[]>([]);
  const [showExcludedSamples, setShowExcludedSamples] = React.useState(false);

  // Multi-invoice state
  const [availableFunds, setAvailableFunds] = React.useState<number>(50000);
  const [allocationStrategy, setAllocationStrategy] = React.useState<AllocationStrategy>('due_date');
  const [invoiceSearch, setInvoiceSearch] = React.useState('');
  const [invoiceAllocations, setInvoiceAllocations] = React.useState<Record<string, number>>({});
  const [invoiceAdvAdj, setInvoiceAdvAdj] = React.useState<Record<string, number>>({});
  const [invoiceDeduct, setInvoiceDeduct] = React.useState<Record<string, number>>({});
  const [selectedInvoices, setSelectedInvoices] = React.useState<Record<string, boolean>>({});

  // Single invoice state
  const [singleInvoiceId, setSingleInvoiceId] = React.useState('');
  const [singleGross, setSingleGross] = React.useState<number>(0);
  const [singleAdvAdj, setSingleAdvAdj] = React.useState<number>(0);
  const [singleDeduct, setSingleDeduct] = React.useState<number>(0);

  // PO advance state
  const [selectedPOId, setSelectedPOId] = React.useState('');
  const [selectedMilestoneId, setSelectedMilestoneId] = React.useState('');
  const [advanceAmount, setAdvanceAmount] = React.useState<number>(0);

  // Initialize on open
  React.useEffect(() => {
    if (!open) return;
    const defBank = bankAccounts.find((b) => b.isDefault) || bankAccounts[0];
    setSelectedSupplierId((prev) => prev || suppliers[0]?.id || '');
    setPaymentDate(new Date().toISOString().slice(0, 10));
    setPaymentMode('WIRE_TRANSFER');
    setExchangeRateInput('');
    setSelectedBankAccountId(defBank?.id || '');
    setBankName(defBank?.bankName || defaultBankName);
    setBankAccountNo(defBank?.accountNumber || defaultBankAccountNo);
    setReferenceNumber('');
    setPaymentNotes('');
    setInvoiceSearch('');
    setAvailableFunds(50000);
    setBankMismatchWarnings([]);
    setShowExcludedSamples(false);
  }, [open, bankAccounts, suppliers, defaultBankName, defaultBankAccountNo]);

  // CBIC hint
  React.useEffect(() => {
    const norm = currency.trim().toUpperCase();
    if (!open || !norm || norm === 'INR' || typeof cbicRatesService?.getEffectiveRate !== 'function') {
      setCbicRateHint(null);
      return;
    }
    Promise.resolve(cbicRatesService.getEffectiveRate(norm, paymentDate))
      .then((res) => setCbicRateHint(res?.exchangeRate && res.exchangeRate > 0 ? res.exchangeRate : null))
      .catch(() => setCbicRateHint(null));
  }, [open, currency, paymentDate]);

  // Reset selections and load POs on supplier change
  React.useEffect(() => {
    setSingleInvoiceId('');
    setSingleGross(0);
    setSingleAdvAdj(0);
    setSingleDeduct(0);
    setSelectedPOId('');
    setSelectedMilestoneId('');
    setAdvanceAmount(0);
    setInvoiceAllocations({});
    setInvoiceAdvAdj({});
    setInvoiceDeduct({});
    setSelectedInvoices({});
    setBankMismatchWarnings([]);

    if (!selectedSupplierId) {
      setCandidateInvoices([]);
      setSupplierPOs([]);
      return;
    }

    paymentPOService
      .listPurchaseOrders({ supplierId: selectedSupplierId, page: 1, pageSize: 100 })
      .then((res) => setSupplierPOs(res.items || []))
      .catch(() => {});
  }, [selectedSupplierId]);

  // Load invoice candidates on supplier or excluded-samples toggle change
  React.useEffect(() => {
    if (!selectedSupplierId) {
      setCandidateInvoices([]);
      return;
    }

    let cancelled = false;
    paymentPOService
      .listInvoiceCandidates(selectedSupplierId, showExcludedSamples)
      .then((candidates) => {
        if (cancelled) return;
        const list = candidates || [];
        const validIds = new Set(list.map((inv) => inv.invoiceId));
        setCandidateInvoices(list);

        setSelectedInvoices((prev) => {
          let changed = false;
          const next: Record<string, boolean> = {};
          for (const [id, val] of Object.entries(prev)) {
            if (validIds.has(id)) next[id] = val;
            else changed = true;
          }
          return changed ? next : prev;
        });
        setInvoiceAllocations((prev) => {
          let changed = false;
          const next: Record<string, number> = {};
          for (const [id, val] of Object.entries(prev)) {
            if (validIds.has(id)) next[id] = val;
            else changed = true;
          }
          return changed ? next : prev;
        });
        setInvoiceAdvAdj((prev) => {
          let changed = false;
          const next: Record<string, number> = {};
          for (const [id, val] of Object.entries(prev)) {
            if (validIds.has(id)) next[id] = val;
            else changed = true;
          }
          return changed ? next : prev;
        });
        setInvoiceDeduct((prev) => {
          let changed = false;
          const next: Record<string, number> = {};
          for (const [id, val] of Object.entries(prev)) {
            if (validIds.has(id)) next[id] = val;
            else changed = true;
          }
          return changed ? next : prev;
        });
        setSingleInvoiceId((prev) => {
          if (prev && !validIds.has(prev)) {
            setSingleGross(0);
            setSingleAdvAdj(0);
            setSingleDeduct(0);
            return '';
          }
          return prev;
        });

        setCurrency((prevCurr) => {
          if (list.length === 0) return prevCurr;
          const norm = prevCurr.trim().toUpperCase();
          const hasMatch = list.some((inv) => (inv.currency || 'USD').toUpperCase() === norm);
          return hasMatch ? prevCurr : list[0]?.currency || prevCurr;
        });
      })
      .catch(() => {});

    return () => {
      cancelled = true;
    };
  }, [selectedSupplierId, showExcludedSamples]);

  // FEMA Same-AD-Bank check
  React.useEffect(() => {
    if (!open || typeof paymentPOService.checkPOSameBankWarning !== 'function') {
      setBankMismatchWarnings([]);
      return;
    }
    const poIds = new Set<string>();
    if (paymentWorkflow === 'multi_invoice') {
      for (const inv of candidateInvoices) {
        if (selectedInvoices[inv.invoiceId] && inv.linkedPoId) poIds.add(inv.linkedPoId);
      }
    } else if (paymentWorkflow === 'single_invoice') {
      const inv = candidateInvoices.find((x) => x.invoiceId === singleInvoiceId);
      if (inv?.linkedPoId) poIds.add(inv.linkedPoId);
    } else if (paymentWorkflow === 'po_advance' && selectedPOId) {
      poIds.add(selectedPOId);
    }
    if (poIds.size === 0 || (!selectedBankAccountId && !bankName.trim())) {
      setBankMismatchWarnings([]);
      return;
    }
    paymentPOService
      .checkPOSameBankWarning(Array.from(poIds), selectedBankAccountId, bankName)
      .then((w) => setBankMismatchWarnings(w || []))
      .catch(() => setBankMismatchWarnings([]));
  }, [open, paymentWorkflow, candidateInvoices, selectedInvoices, singleInvoiceId, selectedPOId, selectedBankAccountId, bankName]);

  const selectedSupplier = React.useMemo(
    () => suppliers.find((s) => s.id === selectedSupplierId) || null,
    [suppliers, selectedSupplierId],
  );
  const missingSupplierBankWarning = React.useMemo(() => {
    if (!selectedSupplier) return false;
    const hasSwift = Boolean(selectedSupplier.swiftCode?.trim());
    const hasAcct = Boolean(selectedSupplier.accountNo?.trim() || selectedSupplier.iban?.trim());
    return !hasSwift || !hasAcct;
  }, [selectedSupplier]);

  // Distinct normalized currencies in candidateInvoices for currency-locked batching
  const currencyCounts = React.useMemo(() => {
    const map = new Map<string, number>();
    for (const inv of candidateInvoices) {
      const c = (inv.currency || 'USD').toUpperCase();
      map.set(c, (map.get(c) || 0) + 1);
    }
    return Array.from(map.entries());
  }, [candidateInvoices]);

  const activeCurrencyCandidates = React.useMemo(() => {
    const target = currency.trim().toUpperCase();
    const q = invoiceSearch.trim().toLowerCase();
    return candidateInvoices.filter((inv) => {
      if ((inv.currency || 'USD').toUpperCase() !== target) return false;
      if (!q) return true;
      return (
        inv.invoiceNumber.toLowerCase().includes(q) ||
        (inv.blAwbNumber || '').toLowerCase().includes(q) ||
        (inv.boeNumber || '').toLowerCase().includes(q) ||
        (inv.linkedPoNumber || '').toLowerCase().includes(q)
      );
    });
  }, [candidateInvoices, currency, invoiceSearch]);

  const handleCurrencySwitch = (nextCurr: string) => {
    setCurrency(nextCurr);
    setInvoiceAllocations({});
    setInvoiceAdvAdj({});
    setInvoiceDeduct({});
    setSelectedInvoices({});
  };

  const handleAutoAllocate = () => {
    let budget = Number(availableFunds) || 0;
    const newAlloc: Record<string, number> = {};
    const newSel: Record<string, boolean> = {};
    const pool = activeCurrencyCandidates.filter((inv) => !inv.isPaymentExcluded);

    if (allocationStrategy === 'due_date') {
      pool.sort((a, b) => (b.daysOverdue || 0) - (a.daysOverdue || 0) || a.invoiceDate.localeCompare(b.invoiceDate));
    } else if (allocationStrategy === 'fifo') {
      pool.sort((a, b) => a.invoiceDate.localeCompare(b.invoiceDate));
    } else if (allocationStrategy === 'smallest') {
      pool.sort((a, b) => a.pendingBalance - b.pendingBalance);
    }

    if (allocationStrategy === 'pro_rata') {
      const targets = pool.filter((inv) => selectedInvoices[inv.invoiceId]);
      const list = targets.length > 0 ? targets : pool;
      const sumPending = list.reduce((acc, inv) => acc + inv.pendingBalance, 0);
      if (sumPending > 0 && budget > 0) {
        const ratio = Math.min(1, budget / sumPending);
        for (const inv of list) {
          const amt = Math.round(inv.pendingBalance * ratio * 100) / 100;
          if (amt > 0) {
            newAlloc[inv.invoiceId] = amt;
            newSel[inv.invoiceId] = true;
          }
        }
      }
    } else {
      for (const inv of pool) {
        if (budget <= 0) break;
        const allocate = Math.min(budget, inv.pendingBalance);
        if (allocate > 0) {
          newAlloc[inv.invoiceId] = Math.round(allocate * 100) / 100;
          newSel[inv.invoiceId] = true;
          budget -= allocate;
        }
      }
    }

    setInvoiceAllocations(newAlloc);
    setSelectedInvoices(newSel);
    toast.success(`Allocated funds using ${allocationStrategy.replace('_', ' ')} strategy`);
  };

  const totalAllocatedBatch = React.useMemo(() => {
    return activeCurrencyCandidates.reduce((acc, inv) => {
      if (!selectedInvoices[inv.invoiceId]) return acc;
      const gross = Number(invoiceAllocations[inv.invoiceId]) || 0;
      const adv = Number(invoiceAdvAdj[inv.invoiceId]) || 0;
      const ded = Number(invoiceDeduct[inv.invoiceId]) || 0;
      return acc + Math.max(0, gross - adv - ded);
    }, 0);
  }, [activeCurrencyCandidates, selectedInvoices, invoiceAllocations, invoiceAdvAdj, invoiceDeduct]);

  const remainingBudget = (Number(availableFunds) || 0) - totalAllocatedBatch;

  const modalTotalNet = React.useMemo(() => {
    if (paymentWorkflow === 'multi_invoice') return totalAllocatedBatch;
    if (paymentWorkflow === 'single_invoice') return Math.max(0, singleGross - singleAdvAdj - singleDeduct);
    return Number(advanceAmount) || 0;
  }, [paymentWorkflow, totalAllocatedBatch, singleGross, singleAdvAdj, singleDeduct, advanceAmount]);

  const parsedModalRate = currency.trim().toUpperCase() === 'INR' ? 1.0 : Number(exchangeRateInput) || 0;
  const modalInrPreview =
    currency.trim().toUpperCase() === 'INR'
      ? modalTotalNet
      : parsedModalRate > 0 && parsedModalRate !== 1.0
      ? Math.round(modalTotalNet * parsedModalRate * 100) / 100
      : null;

  const handleSelectBankAccount = (acctId: string) => {
    setSelectedBankAccountId(acctId);
    const found = bankAccounts.find((b) => b.id === acctId);
    if (found) {
      setBankName(found.bankName);
      setBankAccountNo(found.accountNumber);
    }
  };

  const handleSelectPO = (poId: string) => {
    setSelectedPOId(poId);
    const po = supplierPOs.find((p) => p.id === poId);
    if (!po) return;
    setCurrency(po.currency || 'USD');
    const pendingMs = po.milestones?.find((m) => m.stageType === 'ADVANCE' && m.status !== 'PAID') || po.milestones?.[0];
    if (pendingMs) {
      setSelectedMilestoneId(pendingMs.id);
      setAdvanceAmount(pendingMs.balanceAmount || pendingMs.amount);
    } else {
      setSelectedMilestoneId('');
      setAdvanceAmount(po.advanceBalance || 0);
    }
  };

  const handleSubmitPayment = async (targetStatus: 'DRAFT' | 'PROCESSED') => {
    if (!selectedSupplierId) {
      toast.error('Please select a supplier');
      return;
    }

    const normCurr = currency.trim().toUpperCase();
    const isZeroCashSingle =
      paymentWorkflow === 'single_invoice' &&
      singleGross > 0 &&
      Math.max(0, singleGross - singleAdvAdj - singleDeduct) <= 0.01 &&
      singleAdvAdj > 0;

    if (targetStatus === 'PROCESSED' && !isZeroCashSingle) {
      if (!referenceNumber.trim()) {
        toast.error('Bank UTR / Reference Number is required to confirm payment. Use "Save as Draft" if UTR is pending.');
        return;
      }
      if (normCurr !== 'INR' && (parsedModalRate <= 0 || parsedModalRate === 1.0)) {
        toast.error(`Please enter the actual bank exchange rate for ${normCurr} (or save as Draft).`);
        return;
      }
    }

    setSubmitting(true);
    try {
      const allocations: PaymentAllocationInput[] = [];
      let totalAmount = 0;
      let payType = 'MULTI_INVOICE_BATCH';

      if (paymentWorkflow === 'multi_invoice') {
        payType = 'MULTI_INVOICE_BATCH';
        for (const inv of activeCurrencyCandidates) {
          const gross = Number(invoiceAllocations[inv.invoiceId]) || 0;
          const adv = Number(invoiceAdvAdj[inv.invoiceId]) || 0;
          const ded = Number(invoiceDeduct[inv.invoiceId]) || 0;
          if (selectedInvoices[inv.invoiceId] && gross > 0) {
            allocations.push({
              invoiceId: inv.invoiceId,
              shipmentId: inv.shipmentId,
              grossAmount: gross,
              advanceAdjusted: adv,
              deductions: ded,
              notes: `Batch payment as per ${inv.paymentTerm}`,
            });
            totalAmount += Math.max(0, gross - adv - ded);
          }
        }
        if (allocations.length === 0) {
          toast.error('Please select at least one invoice and allocate funds');
          setSubmitting(false);
          return;
        }
      } else if (paymentWorkflow === 'single_invoice') {
        const inv = candidateInvoices.find((x) => x.invoiceId === singleInvoiceId);
        if (!inv) {
          toast.error('Please select an invoice');
          setSubmitting(false);
          return;
        }
        const netAmt = Math.max(0, singleGross - singleAdvAdj - singleDeduct);
        payType = netAmt <= 0.01 && singleAdvAdj > 0 ? 'ADVANCE_ADJUSTMENT' : 'SINGLE_INVOICE';
        allocations.push({
          invoiceId: inv.invoiceId,
          shipmentId: inv.shipmentId,
          grossAmount: singleGross,
          advanceAdjusted: singleAdvAdj,
          deductions: singleDeduct,
          notes: payType === 'ADVANCE_ADJUSTMENT' ? 'PO advance adjustment' : 'Single invoice payment',
        });
        totalAmount = netAmt;
      } else {
        payType = 'PO_ADVANCE';
        if (!selectedPOId) {
          toast.error('Please select a purchase order');
          setSubmitting(false);
          return;
        }
        if (advanceAmount <= 0) {
          toast.error('Advance amount must be greater than zero');
          setSubmitting(false);
          return;
        }
        allocations.push({
          poId: selectedPOId,
          poMilestoneId: selectedMilestoneId,
          grossAmount: advanceAmount,
          advanceAdjusted: 0,
          deductions: 0,
          notes: 'Advance payment for PO',
        });
        totalAmount = advanceAmount;
      }

      const payload: PaymentInput = {
        paymentDate,
        supplierId: selectedSupplierId,
        paymentType: payType,
        paymentMode,
        currency,
        exchangeRate: normCurr === 'INR' ? 1.0 : parsedModalRate > 0 ? parsedModalRate : 1.0,
        totalAmount: Math.round(totalAmount * 100) / 100,
        status: targetStatus,
        bankAccountId: selectedBankAccountId,
        bankName,
        bankAccountNo,
        referenceNumber: referenceNumber.trim(),
        notes: paymentNotes,
        allocations,
      };

      const created = await paymentPOService.createPayment(payload);
      toast.success(`Payment voucher ${created.voucherNumber} (${created.status}) created`);
      onOpenChange(false);
      onCreated();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex flex-col max-w-5xl max-h-[90vh] overflow-hidden">
        <DialogHeader className="shrink-0">
          <DialogTitle>Process Supplier Payment &amp; Remittance</DialogTitle>
          <DialogDescription>
            Select payment workflow: Multi-Invoice Batch (with fund availability), Individual Invoice, or PO Advance milestone.
          </DialogDescription>
        </DialogHeader>

        <div className="flex-1 min-h-0 overflow-y-auto pr-1">
        <Tabs value={paymentWorkflow} onValueChange={(v) => setPaymentWorkflow(v as any)} className="w-full">
          <TabsList className="grid grid-cols-3 w-full">
            <TabsTrigger value="multi_invoice" className="text-xs gap-1.5">
              <FileSpreadsheet className="h-3.5 w-3.5" /> Multi-Invoice (Fund Budget)
            </TabsTrigger>
            <TabsTrigger value="single_invoice" className="text-xs gap-1.5">
              <CreditCard className="h-3.5 w-3.5" /> Individual Invoice
            </TabsTrigger>
            <TabsTrigger value="po_advance" className="text-xs gap-1.5">
              <Banknote className="h-3.5 w-3.5" /> PO Advance Payment
            </TabsTrigger>
          </TabsList>

          {/* Common Header */}
          <div className="grid grid-cols-1 md:grid-cols-4 gap-3 py-2 border-b mt-2">
            <div>
              <Label htmlFor="pay-supplier" className="text-xs">Supplier *</Label>
              <Select
                value={selectedSupplierId}
                onValueChange={(val) => {
                  setShowExcludedSamples(false);
                  setSelectedSupplierId(val);
                }}
              >
                <SelectTrigger id="pay-supplier" className="text-xs mt-1">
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
            <div>
              <Label htmlFor="pay-date" className="text-xs">Payment Date *</Label>
              <Input id="pay-date" type="date" value={paymentDate} onChange={(e) => setPaymentDate(e.target.value)} className="text-xs mt-1" />
            </div>
            <div>
              <Label htmlFor="pay-mode" className="text-xs">Payment Mode *</Label>
              <Select value={paymentMode} onValueChange={setPaymentMode}>
                <SelectTrigger id="pay-mode" className="text-xs mt-1">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="WIRE_TRANSFER">Wire Transfer / TT</SelectItem>
                  <SelectItem value="RTGS">RTGS</SelectItem>
                  <SelectItem value="NEFT">NEFT</SelectItem>
                  <SelectItem value="LC">Letter of Credit (LC)</SelectItem>
                  <SelectItem value="CHEQUE">Cheque</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div>
              <Label htmlFor="pay-utr" className="text-xs">Bank UTR / Ref Number</Label>
              <Input
                id="pay-utr"
                value={referenceNumber}
                onChange={(e) => setReferenceNumber(e.target.value)}
                placeholder="Optional for Draft"
                className="text-xs mt-1 font-mono"
              />
            </div>
          </div>

          {/* AD Bank, FX Rate & Notes */}
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3 py-2 border-b">
            <div>
              <div className="flex items-center justify-between">
                <Label htmlFor="pay-ad-bank" className="text-xs">Remitting AD Bank</Label>
                <button type="button" className="text-[11px] text-primary hover:underline" onClick={onOpenManageBanks}>
                  Manage AD Banks
                </button>
              </div>
              {bankAccounts.length > 0 ? (
                <Select value={selectedBankAccountId} onValueChange={handleSelectBankAccount}>
                  <SelectTrigger id="pay-ad-bank" className="text-xs mt-1">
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
              ) : (
                <Input id="pay-ad-bank" value={bankName} onChange={(e) => setBankName(e.target.value)} placeholder="e.g. Shinhan Bank" className="text-xs mt-1" />
              )}
            </div>
            <div>
              <Label htmlFor="pay-fx-rate" className="text-xs">Bank Exchange Rate ({currency} → INR)</Label>
              <Input
                id="pay-fx-rate"
                type="number"
                step="0.0001"
                disabled={currency.trim().toUpperCase() === 'INR'}
                value={currency.trim().toUpperCase() === 'INR' ? '1.0' : exchangeRateInput}
                onChange={(e) => setExchangeRateInput(e.target.value)}
                placeholder={cbicRateHint ? `CBIC ref: ${cbicRateHint}` : 'Enter bank TT rate'}
                className="text-xs mt-1"
              />
              <div className="mt-1 flex items-center justify-between text-[10px] text-muted-foreground">
                <span>{cbicRateHint ? `CBIC customs hint: ₹${cbicRateHint.toFixed(2)}` : 'Use actual bank rate'}</span>
                {modalInrPreview != null && <span className="font-semibold text-success">≈ {formatINR(modalInrPreview)}</span>}
              </div>
            </div>
            <div>
              <Label htmlFor="pay-notes" className="text-xs">Payment Notes / Remarks</Label>
              <Input
                id="pay-notes"
                value={paymentNotes}
                onChange={(e) => setPaymentNotes(e.target.value)}
                placeholder="Remittance purpose / remarks..."
                className="text-xs mt-1"
              />
            </div>
          </div>

          {/* Beneficiary Bank Verification Card */}
          {selectedSupplier && (
            <div
              className={`mt-3 rounded-md border p-2.5 text-xs flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2 ${
                missingSupplierBankWarning ? 'border-warning-border bg-warning-subtle text-warning' : 'bg-muted/20'
              }`}
            >
              <div>
                <span className="font-semibold">Beneficiary Bank:</span>{' '}
                {selectedSupplier.beneficiaryName || selectedSupplier.supplierName} · {selectedSupplier.bankName || 'No Bank'} · Acct/IBAN:{' '}
                <span className="font-mono">{selectedSupplier.accountNo || selectedSupplier.iban || 'MISSING'}</span> · SWIFT:{' '}
                <span className="font-mono">{selectedSupplier.swiftCode || 'MISSING'}</span>
              </div>
              {missingSupplierBankWarning && (
                <Badge variant="warning" className="shrink-0">
                  <AlertTriangle className="mr-1 h-3 w-3" /> Missing SWIFT / Account
                </Badge>
              )}
            </div>
          )}

          {/* FEMA Same-AD-Bank Warning */}
          {bankMismatchWarnings.length > 0 && (
            <div className="mt-2 rounded-md border border-warning-border bg-warning-subtle p-3 text-xs text-warning flex items-start gap-2">
              <AlertTriangle className="h-4 w-4 text-warning shrink-0 mt-0.5" />
              <div className="space-y-1">
                <div className="font-semibold">AD Bank Mismatch Warning (FEMA Compliance)</div>
                {bankMismatchWarnings.map((w) => (
                  <div key={w.poId}>{w.message}</div>
                ))}
              </div>
            </div>
          )}

          {/* TAB 1: Multi-Invoice Batch */}
          <TabsContent value="multi_invoice" className="space-y-3 pt-2">
            {/* Currency Lock Pills */}
            {currencyCounts.length > 0 && (
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <span className="text-muted-foreground font-medium">Currency Lock:</span>
                {currencyCounts.map(([curr, cnt]) => (
                  <Button
                    key={curr}
                    type="button"
                    size="sm"
                    variant={currency.toUpperCase() === curr ? 'default' : 'outline'}
                    className="h-7 text-xs"
                    onClick={() => handleCurrencySwitch(curr)}
                  >
                    {curr} ({cnt})
                  </Button>
                ))}
              </div>
            )}

            <div className="rounded-lg border bg-info-subtle p-2.5 border-info-border">
              <div className="flex flex-col lg:flex-row lg:items-center lg:justify-between gap-3">
                <div>
                  <h4 className="text-xs font-bold text-foreground flex items-center gap-1.5">
                    <Wallet className="h-4 w-4 text-info" /> Fund Availability Budget Engine
                  </h4>
                  <p className="text-[11px] text-muted-foreground mt-0.5">
                    Distribute treasury funds across {currency} invoices using your chosen strategy.
                  </p>
                </div>
                <div className="flex flex-wrap items-end gap-2">
                  <div className="w-32">
                    <Label htmlFor="pay-budget" className="text-[10px] text-foreground font-semibold">Budget ({currency})</Label>
                    <Input
                      id="pay-budget"
                      type="number"
                      value={availableFunds}
                      onChange={(e) => setAvailableFunds(Number(e.target.value))}
                      className="h-8 text-xs font-bold bg-background"
                    />
                  </div>
                  <div className="w-44">
                    <Label htmlFor="pay-strategy" className="text-[10px] text-foreground font-semibold">Strategy</Label>
                    <Select value={allocationStrategy} onValueChange={(v) => setAllocationStrategy(v as AllocationStrategy)}>
                      <SelectTrigger id="pay-strategy" className="h-8 text-xs bg-background">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="due_date">Due Date / Overdue First</SelectItem>
                        <SelectItem value="fifo">Oldest Invoice (FIFO)</SelectItem>
                        <SelectItem value="smallest">Smallest Balance First</SelectItem>
                        <SelectItem value="pro_rata">Pro-Rata (Selected)</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <Button type="button" size="sm" onClick={handleAutoAllocate} className="h-8 text-xs">
                    <Sparkles className="mr-1 h-3.5 w-3.5" /> Auto-Allocate
                  </Button>
                </div>
              </div>
              <div className="mt-2.5 flex items-center justify-between text-xs font-medium pt-2 border-t border-info-border">
                <div className="flex flex-wrap gap-4">
                  <span>Budget: <strong>{formatCurrencyAmount(availableFunds, currency)}</strong></span>
                  <span className="text-success">Net Payable: <strong>{formatCurrencyAmount(totalAllocatedBatch, currency)}</strong></span>
                  <span className={remainingBudget < 0 ? 'text-destructive font-bold' : 'text-info'}>
                    Remaining: <strong>{formatCurrencyAmount(remainingBudget, currency)}</strong>
                  </span>
                </div>
              </div>
            </div>

            {/* Search + Show Excluded + Select All / Clear */}
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-3">
                <div className="relative w-64">
                  <Search className="absolute left-2.5 top-2 h-3.5 w-3.5 text-muted-foreground" />
                  <Input
                    aria-label="Filter invoices by number, BL, BOE, or PO"
                    value={invoiceSearch}
                    onChange={(e) => setInvoiceSearch(e.target.value)}
                    placeholder="Filter invoice, BL, BOE, PO..."
                    className="h-8 pl-8 text-xs"
                  />
                </div>
                <label
                  htmlFor="pay-show-excluded"
                  className="flex items-center gap-1.5 text-xs text-muted-foreground cursor-pointer select-none"
                >
                  <input
                    id="pay-show-excluded"
                    type="checkbox"
                    checked={showExcludedSamples}
                    onChange={(e) => setShowExcludedSamples(e.target.checked)}
                    className="h-3.5 w-3.5 rounded border-input"
                  />
                  Show excluded / Sample shipments
                </label>
              </div>
              <div className="flex gap-1.5">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 text-xs"
                  onClick={() => {
                    const sel: Record<string, boolean> = {};
                    const alloc: Record<string, number> = { ...invoiceAllocations };
                    for (const inv of activeCurrencyCandidates) {
                      if (inv.isPaymentExcluded) continue;
                      sel[inv.invoiceId] = true;
                      if (!alloc[inv.invoiceId]) alloc[inv.invoiceId] = inv.pendingBalance;
                    }
                    setSelectedInvoices(sel);
                    setInvoiceAllocations(alloc);
                  }}
                >
                  Select All
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-8 text-xs"
                  onClick={() => {
                    setSelectedInvoices({});
                    setInvoiceAllocations({});
                    setInvoiceAdvAdj({});
                    setInvoiceDeduct({});
                  }}
                >
                  Clear
                </Button>
              </div>
            </div>

            <div className="border rounded-md overflow-x-auto max-h-[220px] overflow-y-auto">
              <Table>
                <TableHeader className="bg-muted/50 text-[11px]">
                  <TableRow>
                    <TableHead className="w-[36px]"></TableHead>
                    <TableHead>Invoice #</TableHead>
                    <TableHead>Context</TableHead>
                    <TableHead>Due Date</TableHead>
                    <TableHead className="text-right">Pending</TableHead>
                    <TableHead className="w-[115px] text-right">Gross</TableHead>
                    <TableHead className="w-[110px] text-right">Adv Adj</TableHead>
                    <TableHead className="w-[100px] text-right">Deduct</TableHead>
                    <TableHead className="text-right">Net</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {activeCurrencyCandidates.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={9} className="h-20 text-center text-xs text-muted-foreground">
                        No outstanding {currency} invoices found for this supplier.
                      </TableCell>
                    </TableRow>
                  ) : (
                    activeCurrencyCandidates.map((inv) => {
                      const isSel = !!selectedInvoices[inv.invoiceId];
                      const gross = invoiceAllocations[inv.invoiceId] || 0;
                      const adv = invoiceAdvAdj[inv.invoiceId] || 0;
                      const ded = invoiceDeduct[inv.invoiceId] || 0;
                      const net = Math.max(0, gross - adv - ded);
                      return (
                        <TableRow
                          key={inv.invoiceId}
                          className={
                            isSel
                              ? 'bg-primary/5'
                              : inv.isPaymentExcluded
                              ? 'bg-warning-subtle/40'
                              : ''
                          }
                        >
                          <TableCell className="p-2 text-center">
                            <input
                              type="checkbox"
                              aria-label={`Select invoice ${inv.invoiceNumber}`}
                              checked={isSel}
                              onChange={(e) => {
                                const checked = e.target.checked;
                                setSelectedInvoices((p) => ({ ...p, [inv.invoiceId]: checked }));
                                if (checked && !invoiceAllocations[inv.invoiceId]) {
                                  setInvoiceAllocations((p) => ({ ...p, [inv.invoiceId]: inv.pendingBalance }));
                                }
                              }}
                              className="h-4 w-4 rounded border-input"
                            />
                          </TableCell>
                          <TableCell className="text-xs">
                            <div className="font-semibold text-primary">{inv.invoiceNumber}</div>
                            <div className="text-[10px] text-muted-foreground">{inv.invoiceDate}</div>
                          </TableCell>
                          <TableCell className="text-[10px] space-y-0.5">
                            <div className="flex flex-wrap gap-1">
                              {inv.goodsCategory && <Badge variant="secondary" className="text-[10px]">{inv.goodsCategory}</Badge>}
                              {inv.isPaymentExcluded && (
                                <Badge variant="warning" className="text-[10px]">
                                  {inv.exclusionReason || 'Excluded (Sample/FOC)'}
                                </Badge>
                              )}
                              {inv.shipmentStatus && <Badge variant="outline" className="text-[10px]">{inv.shipmentStatus}</Badge>}
                              {inv.boeNumber && <Badge variant="outline" className="text-[10px] font-mono">BOE {inv.boeNumber}</Badge>}
                            </div>
                            {inv.blAwbNumber && <div className="text-muted-foreground font-mono">BL: {inv.blAwbNumber}</div>}
                          </TableCell>
                          <TableCell className="text-xs">
                            {inv.dueDate}
                            {inv.isOverdue && (
                              <Badge variant="destructive" className="ml-1 text-[10px]">{inv.daysOverdue}d overdue</Badge>
                            )}
                          </TableCell>
                          <TableCell className="text-right text-xs font-semibold whitespace-nowrap">
                            {formatCurrencyAmount(inv.pendingBalance, inv.currency)}
                          </TableCell>
                          <TableCell className="p-1 text-right">
                            <Input
                              type="number"
                              step="0.01"
                              min="0"
                              max={inv.pendingBalance}
                              aria-label={`Gross amount for ${inv.invoiceNumber}`}
                              value={gross || ''}
                              placeholder="0.00"
                              onChange={(e) => {
                                const val = Number(e.target.value) || 0;
                                setInvoiceAllocations((p) => ({ ...p, [inv.invoiceId]: val }));
                                if (val > 0) setSelectedInvoices((p) => ({ ...p, [inv.invoiceId]: true }));
                              }}
                              className="h-7 text-xs text-right"
                            />
                          </TableCell>
                          <TableCell className="p-1 text-right">
                            <Input
                              type="number"
                              step="0.01"
                              min="0"
                              aria-label={`Advance adjusted for ${inv.invoiceNumber}`}
                              value={adv || ''}
                              placeholder="0.00"
                              onChange={(e) => setInvoiceAdvAdj((p) => ({ ...p, [inv.invoiceId]: Number(e.target.value) || 0 }))}
                              className="h-7 text-xs text-right"
                            />
                            {(inv.availablePoAdvance || 0) > 0 && (
                              <button
                                type="button"
                                className="text-[10px] text-info hover:underline"
                                onClick={() => {
                                  const apply = Math.min(gross || inv.pendingBalance, inv.availablePoAdvance || 0);
                                  setInvoiceAdvAdj((p) => ({ ...p, [inv.invoiceId]: apply }));
                                }}
                              >
                                Apply PO Adv ({inv.availablePoAdvance?.toFixed(0)})
                              </button>
                            )}
                          </TableCell>
                          <TableCell className="p-1 text-right">
                            <Input
                              type="number"
                              step="0.01"
                              min="0"
                              aria-label={`Deductions for ${inv.invoiceNumber}`}
                              value={ded || ''}
                              placeholder="0.00"
                              onChange={(e) => setInvoiceDeduct((p) => ({ ...p, [inv.invoiceId]: Number(e.target.value) || 0 }))}
                              className="h-7 text-xs text-right"
                            />
                          </TableCell>
                          <TableCell className="text-right text-xs font-bold text-success whitespace-nowrap">
                            {formatCurrencyAmount(net, inv.currency)}
                          </TableCell>
                        </TableRow>
                      );
                    })
                  )}
                </TableBody>
              </Table>
            </div>
          </TabsContent>

          {/* TAB 2: Single Invoice */}
          <TabsContent value="single_invoice" className="space-y-4 pt-2">
            <div className="flex items-center justify-end">
              <label
                htmlFor="pay-single-show-excluded"
                className="flex items-center gap-1.5 text-xs text-muted-foreground cursor-pointer select-none"
              >
                <input
                  id="pay-single-show-excluded"
                  type="checkbox"
                  checked={showExcludedSamples}
                  onChange={(e) => setShowExcludedSamples(e.target.checked)}
                  className="h-3.5 w-3.5 rounded border-input"
                />
                Show excluded / Sample shipments
              </label>
            </div>
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <Label htmlFor="pay-single-invoice" className="text-xs">Select Commercial Invoice *</Label>
                <Select
                  value={singleInvoiceId}
                  onValueChange={(val) => {
                    setSingleInvoiceId(val);
                    const inv = candidateInvoices.find((x) => x.invoiceId === val);
                    if (inv) {
                      setCurrency(inv.currency || 'USD');
                      setSingleGross(inv.pendingBalance);
                      setSingleAdvAdj(Math.min(inv.pendingBalance, inv.availablePoAdvance || 0));
                      setSingleDeduct(0);
                    }
                  }}
                >
                  <SelectTrigger id="pay-single-invoice" className="text-xs mt-1">
                    <SelectValue placeholder="Choose invoice to pay..." />
                  </SelectTrigger>
                  <SelectContent>
                    {candidateInvoices.map((inv) => (
                      <SelectItem key={inv.invoiceId} value={inv.invoiceId}>
                        {inv.invoiceNumber} - Balance: {inv.currency} {inv.pendingBalance.toFixed(2)} (Due: {inv.dueDate})
                        {inv.isPaymentExcluded ? ` [Excluded: ${inv.exclusionReason || inv.goodsCategory || 'Sample/FOC'}]` : ''}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {(() => {
                  const selInv = candidateInvoices.find((x) => x.invoiceId === singleInvoiceId);
                  if (!selInv?.isPaymentExcluded) return null;
                  return (
                    <div className="mt-1.5 flex items-center gap-1.5 rounded-md border border-warning-border bg-warning-subtle px-2 py-1 text-[11px] text-warning">
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                      <span>
                        Excluded non-payment shipment ({selInv.exclusionReason || selInv.goodsCategory || 'Sample/FOC'}). Confirm this is a billed sample before recording payment.
                      </span>
                    </div>
                  );
                })()}
              </div>
              <div>
                <Label htmlFor="pay-single-gross" className="text-xs">Gross Payable Amount ({currency}) *</Label>
                <Input id="pay-single-gross" type="number" step="0.01" value={singleGross} onChange={(e) => setSingleGross(Number(e.target.value))} className="text-xs mt-1" />
              </div>
              <div>
                <Label htmlFor="pay-single-adv" className="text-xs">Advance Adjusted from PO ({currency})</Label>
                <Input id="pay-single-adv" type="number" step="0.01" value={singleAdvAdj} onChange={(e) => setSingleAdvAdj(Number(e.target.value))} className="text-xs mt-1" />
              </div>
              <div>
                <Label htmlFor="pay-single-deduct" className="text-xs">Statutory Deductions / TDS ({currency})</Label>
                <Input id="pay-single-deduct" type="number" step="0.01" value={singleDeduct} onChange={(e) => setSingleDeduct(Number(e.target.value))} className="text-xs mt-1" />
              </div>
            </div>
            <div className="rounded-lg bg-muted/40 p-3 flex justify-between items-center text-sm font-semibold">
              <span>Net Remittance Payable:</span>
              <span className="text-base text-success font-bold">
                {currency} {Math.max(0, singleGross - singleAdvAdj - singleDeduct).toFixed(2)}
              </span>
            </div>
          </TabsContent>

          {/* TAB 3: PO Advance */}
          <TabsContent value="po_advance" className="space-y-4 pt-2">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <Label htmlFor="pay-po-select" className="text-xs">Select Purchase Order *</Label>
                <Select value={selectedPOId} onValueChange={handleSelectPO}>
                  <SelectTrigger id="pay-po-select" className="text-xs mt-1">
                    <SelectValue placeholder="Choose Purchase Order..." />
                  </SelectTrigger>
                  <SelectContent>
                    {supplierPOs.map((po) => (
                      <SelectItem key={po.id} value={po.id}>
                        {po.poNumber} - Total: {po.currency} {po.totalAmount.toFixed(2)} | Adv Bal: {po.advanceBalance.toFixed(2)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <Label htmlFor="pay-po-milestone" className="text-xs">PO Milestone Stage</Label>
                <Select value={selectedMilestoneId} onValueChange={setSelectedMilestoneId}>
                  <SelectTrigger id="pay-po-milestone" className="text-xs mt-1">
                    <SelectValue placeholder="Select milestone stage" />
                  </SelectTrigger>
                  <SelectContent>
                    {supplierPOs
                      .find((p) => p.id === selectedPOId)
                      ?.milestones?.map((ms) => (
                        <SelectItem key={ms.id} value={ms.id}>
                          {ms.milestoneName} ({ms.percentage}%) - Due: {currency} {ms.balanceAmount.toFixed(2)}
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <Label htmlFor="pay-po-advance" className="text-xs">Advance Amount to Disburse ({currency}) *</Label>
                <Input
                  id="pay-po-advance"
                  type="number"
                  step="0.01"
                  value={advanceAmount}
                  onChange={(e) => setAdvanceAmount(Number(e.target.value))}
                  className="text-xs mt-1 font-bold text-primary"
                />
              </div>
            </div>
          </TabsContent>
        </Tabs>
        </div>

        <DialogFooter className="mt-2 pt-2 border-t gap-2 shrink-0">
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          {canWrite && (
            <Button variant="outline" onClick={() => void handleSubmitPayment('DRAFT')} disabled={submitting}>
              {submitting ? 'Saving...' : 'Save as Draft'}
            </Button>
          )}
          {canApprove && (
            <Button onClick={() => void handleSubmitPayment('PROCESSED')} disabled={submitting}>
              {submitting ? 'Processing...' : 'Confirm & Record Payment'}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
