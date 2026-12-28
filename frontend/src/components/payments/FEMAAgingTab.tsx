import * as React from 'react';
import { Calendar, Clock, RefreshCw, ShieldAlert } from 'lucide-react';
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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { formatCurrencyAmount } from '@/lib/format';
import {
  paymentPOService,
  type FEMAAgingMonitorReport,
  type FEMAInvoiceAgingItem,
} from '@/services/payment-po-service';

interface FEMAAgingTabProps {
  canWrite: boolean;
}

export function FEMAAgingTab({ canWrite }: FEMAAgingTabProps) {
  const [report, setReport] = React.useState<FEMAAgingMonitorReport | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [bucketFilter, setBucketFilter] = React.useState<'ALL' | 'OVERDUE' | 'DUE_SOON' | 'ON_TRACK'>('ALL');
  const [editTarget, setEditTarget] = React.useState<FEMAInvoiceAgingItem | null>(null);
  const [contractDueDate, setContractDueDate] = React.useState('');
  const [bankExtendedDueDate, setBankExtendedDueDate] = React.useState('');
  const [remarks, setRemarks] = React.useState('');
  const [saving, setSaving] = React.useState(false);

  const loadReport = React.useCallback(async () => {
    if (typeof paymentPOService.getFEMAPaymentAgingMonitor !== 'function') return;
    setLoading(true);
    try {
      const data = await paymentPOService.getFEMAPaymentAgingMonitor();
      setReport(data);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void loadReport();
  }, [loadReport]);

  const openEditModal = (inv: FEMAInvoiceAgingItem) => {
    setEditTarget(inv);
    setContractDueDate(inv.contractDueDate || '');
    setBankExtendedDueDate(inv.bankExtendedDueDate || '');
    setRemarks(inv.femaExtensionRemarks || '');
  };

  const handleSaveDueDates = async () => {
    if (!editTarget) return;
    setSaving(true);
    try {
      await paymentPOService.updateShipmentContractDueDate({
        shipmentId: editTarget.shipmentId,
        contractDueDate: contractDueDate.trim(),
        bankExtendedDueDate: bankExtendedDueDate.trim(),
        femaExtensionRemarks: remarks.trim(),
      });
      toast.success(`Updated FEMA due dates for ${editTarget.invoiceNumber}`);
      setEditTarget(null);
      await loadReport();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const filteredInvoices = React.useMemo(() => {
    const list = report?.invoices || [];
    if (bucketFilter === 'ALL') return list;
    return list.filter((i) => i.agingBucket === bucketFilter);
  }, [report, bucketFilter]);

  return (
    <div className="space-y-4">
      <div className="rounded-md border border-blue-200 bg-blue-50/70 p-3 text-xs text-blue-900 flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-start gap-2">
          <ShieldAlert className="h-4 w-4 text-blue-700 shrink-0 mt-0.5" />
          <div>
            <strong>Oct 2026 RBI FEMA Import Rules:</strong> Import payments are tracked against each supplier&apos;s{' '}
            <strong>contract due date</strong> (or <strong>AD bank extended due date</strong>) rather than a fixed 6-month limit.
          </div>
        </div>
        <Button size="sm" variant="outline" className="h-7 text-xs shrink-0" onClick={() => void loadReport()} disabled={loading}>
          <RefreshCw className="mr-1 h-3.5 w-3.5" /> Refresh
        </Button>
      </div>

      <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
        <Card className="border-rose-200/70">
          <CardHeader className="pb-1 pt-3 px-4">
            <CardTitle className="text-[11px] uppercase text-rose-700">Overdue (Past Due Date)</CardTitle>
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-2xl font-bold text-rose-700">{report?.overdueInvoiceCount ?? 0}</div>
          </CardContent>
        </Card>
        <Card className="border-amber-200/70">
          <CardHeader className="pb-1 pt-3 px-4">
            <CardTitle className="text-[11px] uppercase text-amber-700">Due Within 15 Days</CardTitle>
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-2xl font-bold text-amber-700">{report?.dueSoonInvoiceCount ?? 0}</div>
          </CardContent>
        </Card>
        <Card className="border-emerald-200/70">
          <CardHeader className="pb-1 pt-3 px-4">
            <CardTitle className="text-[11px] uppercase text-emerald-700">Within Contract Terms</CardTitle>
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-2xl font-bold text-emerald-700">{report?.onTrackInvoiceCount ?? 0}</div>
          </CardContent>
        </Card>
        <Card className="border-blue-200/70">
          <CardHeader className="pb-1 pt-3 px-4">
            <CardTitle className="text-[11px] uppercase text-blue-700">Open PO Advances</CardTitle>
          </CardHeader>
          <CardContent className="px-4 pb-3">
            <div className="text-2xl font-bold text-blue-700">{report?.openAdvanceCount ?? 0}</div>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="pb-2">
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <CardTitle className="text-base">Unpaid Import Invoices — Contract Due-Date Aging</CardTitle>
              <CardDescription className="text-xs">As of {report?.asOfDate || 'today'}</CardDescription>
            </div>
            <div className="flex flex-wrap gap-1">
              {(['ALL', 'OVERDUE', 'DUE_SOON', 'ON_TRACK'] as const).map((b) => (
                <Button
                  key={b}
                  size="sm"
                  variant={bucketFilter === b ? 'default' : 'outline'}
                  className="h-7 text-xs"
                  onClick={() => setBucketFilter(b)}
                >
                  {b === 'ALL' ? 'All' : b === 'OVERDUE' ? 'Overdue' : b === 'DUE_SOON' ? 'Due <= 15d' : 'On Track'}
                </Button>
              ))}
            </div>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Invoice #</TableHead>
                <TableHead>Supplier</TableHead>
                <TableHead>Invoice Date</TableHead>
                <TableHead className="text-right">Pending FC</TableHead>
                <TableHead>BOE / BL</TableHead>
                <TableHead>Effective Due Date</TableHead>
                <TableHead>Status</TableHead>
                {canWrite && <TableHead className="text-right">Action</TableHead>}
              </TableRow>
            </TableHeader>
            <TableBody>
              {loading ? (
                <TableRow>
                  <TableCell colSpan={canWrite ? 8 : 7} className="py-8 text-center text-xs text-muted-foreground">
                    Loading FEMA aging monitor...
                  </TableCell>
                </TableRow>
              ) : filteredInvoices.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={canWrite ? 8 : 7} className="py-8 text-center text-xs text-muted-foreground">
                    No unpaid import invoices in this bucket.
                  </TableCell>
                </TableRow>
              ) : (
                filteredInvoices.map((inv) => (
                  <TableRow key={inv.shipmentId}>
                    <TableCell className="text-xs font-medium">{inv.invoiceNumber}</TableCell>
                    <TableCell className="text-xs">{inv.supplierName}</TableCell>
                    <TableCell className="text-xs">{inv.invoiceDate}</TableCell>
                    <TableCell className="text-right font-mono text-xs font-semibold">
                      {formatCurrencyAmount(inv.pendingAmount, inv.currency)}
                    </TableCell>
                    <TableCell className="text-xs text-muted-foreground">
                      {[inv.boeNumber && `BOE ${inv.boeNumber}`, inv.blAwbNumber && `BL ${inv.blAwbNumber}`]
                        .filter(Boolean)
                        .join(' · ') || '—'}
                    </TableCell>
                    <TableCell className="text-xs">
                      <div className="flex items-center gap-1.5">
                        <Calendar className="h-3 w-3 text-muted-foreground" />
                        <span>{inv.effectiveDueDate}</span>
                        <Badge variant="outline" className="text-[10px]">
                          {inv.dueDateSource === 'BANK_EXTENSION'
                            ? 'AD Bank Ext.'
                            : inv.dueDateSource === 'CONTRACT'
                            ? 'Contract'
                            : `Terms (${inv.defaultTermsDays}d)`}
                        </Badge>
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge
                        variant="outline"
                        className={
                          inv.agingBucket === 'OVERDUE'
                            ? 'border-rose-300 bg-rose-50 text-rose-800 text-[10px]'
                            : inv.agingBucket === 'DUE_SOON'
                            ? 'border-amber-300 bg-amber-50 text-amber-800 text-[10px]'
                            : 'border-emerald-300 bg-emerald-50 text-emerald-800 text-[10px]'
                        }
                      >
                        {inv.daysUntilDue < 0
                          ? `${Math.abs(inv.daysUntilDue)}d overdue`
                          : `${inv.daysUntilDue}d left`}
                      </Badge>
                    </TableCell>
                    {canWrite && (
                      <TableCell className="text-right">
                        <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => openEditModal(inv)}>
                          Set / Extend Due Date
                        </Button>
                      </TableCell>
                    )}
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-base flex items-center gap-2">
            <Clock className="h-4 w-4 text-blue-600" /> Open PO Advances Awaiting Invoice / BOE
          </CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Voucher #</TableHead>
                <TableHead>PO #</TableHead>
                <TableHead>Supplier</TableHead>
                <TableHead>AD Bank</TableHead>
                <TableHead className="text-right">Unadjusted Advance</TableHead>
                <TableHead className="text-right">Days Elapsed</TableHead>
                <TableHead>Import Status</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(report?.openAdvances || []).length === 0 ? (
                <TableRow>
                  <TableCell colSpan={7} className="py-6 text-center text-xs text-muted-foreground">
                    No open unadjusted PO advances.
                  </TableCell>
                </TableRow>
              ) : (
                (report?.openAdvances || []).map((adv) => (
                  <TableRow key={`${adv.paymentId}-${adv.poId}`}>
                    <TableCell className="text-xs font-mono">{adv.voucherNumber}</TableCell>
                    <TableCell className="text-xs font-medium">{adv.poNumber}</TableCell>
                    <TableCell className="text-xs">{adv.supplierName}</TableCell>
                    <TableCell className="text-xs">{adv.adBankName || '—'}</TableCell>
                    <TableCell className="text-right font-mono text-xs font-semibold">
                      {formatCurrencyAmount(adv.unadjustedAdvance, adv.currency)}
                    </TableCell>
                    <TableCell className="text-right text-xs">{adv.daysSinceAdvance}d</TableCell>
                    <TableCell className="text-xs">
                      {adv.hasBoe ? (
                        <Badge variant="outline" className="border-emerald-300 bg-emerald-50 text-emerald-700 text-[10px]">
                          BOE Filed
                        </Badge>
                      ) : adv.hasLinkedShipment ? (
                        <Badge variant="outline" className="border-blue-300 bg-blue-50 text-blue-700 text-[10px]">
                          Shipment Linked
                        </Badge>
                      ) : (
                        <Badge variant="outline" className="border-amber-300 bg-amber-50 text-amber-800 text-[10px]">
                          Awaiting Shipment
                        </Badge>
                      )}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </CardContent>
      </Card>

      <Dialog open={Boolean(editTarget)} onOpenChange={(o) => !o && setEditTarget(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>FEMA Contract &amp; AD Bank Due Date</DialogTitle>
            <DialogDescription>
              {editTarget ? `${editTarget.invoiceNumber} — ${editTarget.supplierName}` : ''}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3 py-2 text-xs">
            <div className="space-y-1">
              <Label className="text-xs">Supplier Contract Due Date (YYYY-MM-DD)</Label>
              <Input type="date" value={contractDueDate} onChange={(e) => setContractDueDate(e.target.value)} />
            </div>
            <div className="space-y-1">
              <Label className="text-xs">AD Bank Extended Due Date (YYYY-MM-DD)</Label>
              <Input type="date" value={bankExtendedDueDate} onChange={(e) => setBankExtendedDueDate(e.target.value)} />
            </div>
            <div className="space-y-1">
              <Label className="text-xs">Extension / AD Bank Reference Remarks</Label>
              <Input
                value={remarks}
                onChange={(e) => setRemarks(e.target.value)}
                placeholder="e.g. Shinhan Bank extension ref EXT-2026-11"
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setEditTarget(null)}>Cancel</Button>
            <Button onClick={() => void handleSaveDueDates()} disabled={saving}>
              {saving ? 'Saving...' : 'Save Due Dates'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
