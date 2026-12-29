import * as React from 'react';
import * as AlertDialogPrimitive from '@radix-ui/react-alert-dialog';
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  FileCode2,
  FileText,
  Landmark,
  Paperclip,
  Send,
  Trash2,
  TrendingUp,
  Upload,
  XCircle,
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
import { formatCurrencyAmount, formatINR } from '@/lib/format';
import {
  paymentPOService,
  type Payment,
  type PaymentAttachment,
  type PaymentForexAnalysis,
} from '@/services/payment-po-service';
import {
  tallyService,
  type TallyPaymentPreviewBundle,
} from '@/services/tally-service';

interface PaymentDetailDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  paymentId: string | null;
  canWrite: boolean;
  canApprove: boolean;
  canDelete: boolean;
  canTallyPush?: boolean;
  onOpenAnnexure: (paymentId: string) => void;
  onConfirm: (payment: Payment) => void;
  onCancel: (payment: Payment) => void;
}

const DOC_TYPE_LABELS: Record<string, string> = {
  SWIFT_MT103: 'SWIFT MT103',
  BANK_DEBIT_ADVICE: 'Bank Debit Advice',
  SIGNED_ANNEXURE: 'Signed Annexure',
  FORM_145_146: 'Form 145 / 146',
  OTHER: 'Other',
};

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function PaymentDetailDrawer({
  open,
  onOpenChange,
  paymentId,
  canWrite,
  canApprove,
  canDelete,
  canTallyPush = false,
  onOpenAnnexure,
  onConfirm,
  onCancel,
}: PaymentDetailDrawerProps) {
  const [payment, setPayment] = React.useState<Payment | null>(null);
  const [attachments, setAttachments] = React.useState<PaymentAttachment[]>([]);
  const [forexAnalysis, setForexAnalysis] = React.useState<PaymentForexAnalysis | null>(null);
  const [tallyBundle, setTallyBundle] = React.useState<TallyPaymentPreviewBundle | null>(null);
  const [loadingTally, setLoadingTally] = React.useState(false);
  const [exportingTally, setExportingTally] = React.useState(false);
  const [pushingTally, setPushingTally] = React.useState(false);
  const [loading, setLoading] = React.useState(false);
  const [docType, setDocType] = React.useState('SWIFT_MT103');
  const [uploading, setUploading] = React.useState(false);
  const [deleteAttachmentTarget, setDeleteAttachmentTarget] = React.useState<PaymentAttachment | null>(null);
  const [deletingAttachment, setDeletingAttachment] = React.useState(false);
  const fileInputRef = React.useRef<HTMLInputElement | null>(null);

  const loadDetail = React.useCallback(async () => {
    if (!open || !paymentId) return;
    setLoading(true);
    setTallyBundle(null);
    try {
      const [pay, atts, fx] = await Promise.all([
        paymentPOService.getPayment(paymentId),
        typeof paymentPOService.listPaymentAttachments === 'function'
          ? paymentPOService.listPaymentAttachments(paymentId).catch(() => [])
          : Promise.resolve([]),
        typeof paymentPOService.getPaymentForexAnalysis === 'function'
          ? paymentPOService.getPaymentForexAnalysis(paymentId).catch(() => null)
          : Promise.resolve(null),
      ]);
      setPayment(pay);
      setAttachments(atts || []);
      setForexAnalysis(fx);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [open, paymentId]);

  const handlePreviewTally = async () => {
    if (!payment || typeof tallyService.previewPaymentVoucher !== 'function') return;
    setLoadingTally(true);
    try {
      const b = await tallyService.previewPaymentVoucher(payment.id);
      setTallyBundle(b);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoadingTally(false);
    }
  };

  const handleExportTallyXml = async () => {
    if (!payment || !tallyBundle?.preview) return;
    setExportingTally(true);
    try {
      const res = await tallyService.exportPaymentVoucherXml({
        paymentId: payment.id,
        expectedSourceHash: tallyBundle.preview.sourceHash,
      });
      const blob = new Blob([res.xmlContent], { type: 'application/xml' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = res.fileName || `Tally-Payment-${payment.voucherNumber}.xml`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      toast.success(`Exported ${res.fileName}`);
      await handlePreviewTally();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setExportingTally(false);
    }
  };

  const handlePushTally = async () => {
    if (!payment || !tallyBundle?.preview) return;
    setPushingTally(true);
    try {
      const res = await tallyService.pushPaymentVoucher({
        paymentId: payment.id,
        expectedSourceHash: tallyBundle.preview.sourceHash,
      });
      if (res.status === 'PUSHED') {
        toast.success(res.message || 'Payment voucher pushed to Tally');
      } else {
        toast.warning(res.message || `Tally push ended with status ${res.status}`);
      }
      await handlePreviewTally();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setPushingTally(false);
    }
  };

  React.useEffect(() => {
    void loadDetail();
  }, [loadDetail]);

  const handleFileSelected = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file || !payment) return;
    setUploading(true);
    try {
      const b64 = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve(String(reader.result || ''));
        reader.onerror = () => reject(new Error('Failed to read file'));
        reader.readAsDataURL(file);
      });
      await paymentPOService.savePaymentAttachmentBase64(
        payment.id,
        docType,
        file.name,
        file.type || 'application/octet-stream',
        b64,
      );
      toast.success(`Attached ${file.name}`);
      await loadDetail();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
    }
  };

  const handleDownloadAttachment = async (att: PaymentAttachment) => {
    try {
      const b64 = await paymentPOService.readPaymentAttachmentBase64(att.id);
      const bin = atob(b64);
      const arr = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i);
      const blob = new Blob([arr], { type: att.mimeType || 'application/octet-stream' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = att.fileName;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleDeleteAttachment = async () => {
    if (!deleteAttachmentTarget || deletingAttachment) return;
    setDeletingAttachment(true);
    try {
      await paymentPOService.deletePaymentAttachment(deleteAttachmentTarget.id);
      toast.success('Attachment deleted');
      setDeleteAttachmentTarget(null);
      await loadDetail();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setDeletingAttachment(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl max-h-[92vh] overflow-y-auto">
        <DialogHeader>
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <DialogTitle className="flex items-center gap-2">
                  <FileText className="h-5 w-5 text-primary" />
                  {payment ? `Voucher ${payment.voucherNumber}` : 'Payment Voucher Details'}
                </DialogTitle>
                {payment && (
                  <Badge
                    variant={
                      payment.status === 'DRAFT'
                        ? 'warning'
                        : payment.status === 'CANCELLED'
                        ? 'destructive'
                        : 'success'
                    }
                  >
                    {payment.status}
                  </Badge>
                )}
              </div>
              <DialogDescription>
                {payment
                  ? `${payment.supplierName} · ${payment.paymentType.replace(/_/g, ' ')} · ${payment.paymentDate}`
                  : 'Loading voucher details...'}
              </DialogDescription>
            </div>
            {payment && (
              <div className="flex flex-wrap gap-1.5">
                {payment.status === 'DRAFT' && canApprove && (
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-8 text-xs border-success-border text-success hover:bg-success-subtle"
                    onClick={() => {
                      onOpenChange(false);
                      onConfirm(payment);
                    }}
                  >
                    <CheckCircle2 className="mr-1 h-3.5 w-3.5" /> Confirm
                  </Button>
                )}
                {payment.status !== 'CANCELLED' && canApprove && (
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-8 text-xs text-destructive hover:bg-destructive-subtle"
                    onClick={() => {
                      onOpenChange(false);
                      onCancel(payment);
                    }}
                  >
                    <XCircle className="mr-1 h-3.5 w-3.5" /> Cancel
                  </Button>
                )}
                <Button size="sm" variant="outline" className="h-8 text-xs" onClick={() => onOpenAnnexure(payment.id)}>
                  <FileText className="mr-1 h-3.5 w-3.5" /> Annexure
                </Button>
              </div>
            )}
          </div>
        </DialogHeader>

        {loading || !payment ? (
          <div className="py-12 text-center text-xs text-muted-foreground">Loading voucher details...</div>
        ) : (
          <div className="space-y-4 text-xs">
            {payment.status === 'CANCELLED' && payment.cancelReason && (
              <div className="rounded-md border border-destructive-border bg-destructive-subtle p-3 text-destructive">
                <strong>Cancelled:</strong> {payment.cancelReason} ({payment.cancelledBy} · {payment.cancelledAt})
              </div>
            )}

            <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
              <div className="rounded-md border p-3 bg-muted/20 space-y-1">
                <div className="font-semibold text-[11px] uppercase text-muted-foreground">Remittance &amp; FX</div>
                <div>
                  <strong>Amount:</strong> {formatCurrencyAmount(payment.totalAmount, payment.currency)}
                </div>
                <div>
                  <strong>INR Equivalent:</strong>{' '}
                  {payment.inrEquivalent != null
                    ? `${formatINR(payment.inrEquivalent)} (@ ${payment.exchangeRate})`
                    : payment.currency === 'INR'
                    ? formatINR(payment.totalAmount)
                    : 'FX rate pending'}
                </div>
                <div>
                  <strong>AD Bank:</strong> {payment.bankName || '—'} {payment.bankAccountNo ? `(${payment.bankAccountNo})` : ''}
                </div>
                <div className="font-mono">
                  <strong>UTR / Ref:</strong> {payment.referenceNumber || 'PENDING'}
                </div>
                {payment.notes && (
                  <div>
                    <strong>Notes:</strong> {payment.notes}
                  </div>
                )}
              </div>

              <div className="rounded-md border p-3 bg-muted/20 space-y-1">
                <div className="font-semibold text-[11px] uppercase text-muted-foreground">Beneficiary Details</div>
                <div>
                  <strong>Beneficiary:</strong> {payment.beneficiaryName || payment.supplierName}
                </div>
                <div>
                  <strong>Bank:</strong> {payment.beneficiaryBank || '—'}
                </div>
                <div className="font-mono">
                  <strong>Account / IBAN:</strong> {payment.beneficiaryAccount || payment.beneficiaryIban || '—'}
                </div>
                <div className="font-mono flex items-center gap-2">
                  <strong>SWIFT:</strong> {payment.beneficiarySwift || '—'}
                  {!payment.beneficiarySwift && (
                    <span className="inline-flex items-center gap-1 text-warning font-sans">
                      <AlertTriangle className="h-3 w-3" /> Missing SWIFT
                    </span>
                  )}
                </div>
                <div className="text-muted-foreground pt-1">
                  Prepared: {payment.preparedBy || payment.createdBy || '—'} · Approved: {payment.approvedBy || '—'}
                </div>
              </div>
            </div>

            {/* Allocations Table */}
            <div className="border rounded-md overflow-x-auto">
              <Table>
                <TableHeader className="bg-muted/50 text-[11px]">
                  <TableRow>
                    <TableHead>Document</TableHead>
                    <TableHead className="text-right">Gross</TableHead>
                    <TableHead className="text-right">Adv Adjusted</TableHead>
                    <TableHead className="text-right">Deductions</TableHead>
                    <TableHead className="text-right">Net Paid</TableHead>
                    <TableHead>Notes</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {(payment.allocations || []).map((a) => (
                    <TableRow key={a.id}>
                      <TableCell className="font-medium">
                        {a.invoiceNumber ? `INV ${a.invoiceNumber}` : `PO ${a.poNumber}`}
                        {a.milestoneName ? ` (${a.milestoneName})` : ''}
                      </TableCell>
                      <TableCell className="text-right">{formatCurrencyAmount(a.grossAmount, payment.currency)}</TableCell>
                      <TableCell className="text-right text-warning">{a.advanceAdjusted.toFixed(2)}</TableCell>
                      <TableCell className="text-right text-destructive">{a.deductions.toFixed(2)}</TableCell>
                      <TableCell className="text-right font-bold text-success">
                        {formatCurrencyAmount(a.netPaidAmount, payment.currency)}
                      </TableCell>
                      <TableCell className="text-muted-foreground">{a.notes || '—'}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>

            {/* Realized Forex Gain / Loss */}
            {payment.status === 'PROCESSED' && payment.currency !== 'INR' && forexAnalysis && forexAnalysis.allocations.some((a) => a.status !== 'NOT_APPLICABLE') && (
              <div className="rounded-md border p-3 bg-muted/10 space-y-2">
                <div className="flex items-center justify-between">
                  <div className="font-semibold flex items-center gap-1.5">
                    <TrendingUp className="h-4 w-4 text-primary" /> Realized Forex Gain / Loss (vs BOE Booking Rate)
                  </div>
                  {forexAnalysis.totalBookedInr > 0 && (
                    <Badge
                      variant={forexAnalysis.netForexDiff >= 0 ? 'success' : 'destructive'}
                    >
                      {forexAnalysis.netForexDiff >= 0 ? 'Net Gain +' : 'Net Loss '}
                      {formatINR(forexAnalysis.netForexDiff)}
                    </Badge>
                  )}
                </div>
                <div className="space-y-1">
                  {forexAnalysis.allocations
                    .filter((a) => a.status !== 'NOT_APPLICABLE')
                    .map((a) => (
                      <div key={a.allocationId} className="flex flex-wrap items-center justify-between gap-2 border-t pt-1 text-[11px]">
                        <span>
                          <strong>{a.documentNumber}</strong>
                          {a.boeNumber ? ` (BOE ${a.boeNumber})` : ''}
                        </span>
                        {a.status === 'NO_BOE_RATE' ? (
                          <span className="text-warning">BOE Rate Unavailable</span>
                        ) : a.status === 'UNRATED' ? (
                          <span className="text-muted-foreground">Bank FX rate pending</span>
                        ) : (
                          <span className="font-mono">
                            BOE @{a.boeBookingRate.toFixed(4)} ({formatINR(a.bookedInr)}) vs Bank @{a.paymentBankRate.toFixed(4)} ({formatINR(a.paidInr)}){' '}
                            <strong className={a.realizedForexDiff >= 0 ? 'text-success' : 'text-destructive'}>
                              ({a.realizedForexDiff >= 0 ? '+' : ''}{formatINR(a.realizedForexDiff)})
                            </strong>
                          </span>
                        )}
                      </div>
                    ))}
                </div>
              </div>
            )}

            {/* Tally Prime Payment Voucher */}
            {payment.status === 'PROCESSED' && payment.paymentType !== 'ADVANCE_ADJUSTMENT' && payment.totalAmount > 0 && (
              <div className="rounded-md border p-3 space-y-3">
                <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                  <div className="font-semibold flex items-center gap-1.5">
                    <Landmark className="h-4 w-4 text-primary" /> Tally Prime Payment Voucher
                    {tallyBundle?.logs && tallyBundle.logs.length > 0 && (
                      <Badge variant="outline" className="text-[10px]">
                        Latest: {tallyBundle.logs[0]?.status}
                      </Badge>
                    )}
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    <Button
                      size="sm"
                      variant="outline"
                      className="h-7 text-xs"
                      disabled={loadingTally}
                      onClick={() => void handlePreviewTally()}
                    >
                      {loadingTally ? 'Loading...' : tallyBundle ? 'Refresh Tally Preview' : 'Preview Tally Payment'}
                    </Button>
                    {canTallyPush && tallyBundle?.eligible && tallyBundle.preview && (
                      <>
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-7 text-xs"
                          disabled={exportingTally}
                          onClick={() => void handleExportTallyXml()}
                        >
                          <FileCode2 className="mr-1 h-3.5 w-3.5" /> {exportingTally ? 'Exporting...' : 'Export Tally XML'}
                        </Button>
                        <Button
                          size="sm"
                          className="h-7 text-xs"
                          disabled={pushingTally}
                          onClick={() => void handlePushTally()}
                        >
                          <Send className="mr-1 h-3.5 w-3.5" /> {pushingTally ? 'Pushing...' : 'Push to Tally'}
                        </Button>
                      </>
                    )}
                  </div>
                </div>

                {tallyBundle && !tallyBundle.eligible && (
                  <div className="rounded border border-warning-border bg-warning-subtle p-2 text-warning text-[11px]">
                    {tallyBundle.ineligibleReason}
                  </div>
                )}

                {tallyBundle?.preview && (
                  <div className="border rounded overflow-x-auto">
                    <Table>
                      <TableHeader className="bg-muted/40 text-[11px]">
                        <TableRow>
                          <TableHead>Dr / Cr</TableHead>
                          <TableHead>Ledger</TableHead>
                          <TableHead>Bill Ref</TableHead>
                          <TableHead className="text-right">Amount (INR)</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {tallyBundle.preview.lines.map((ln, idx) => (
                          <TableRow key={`${ln.ledger}-${idx}`} className="text-[11px]">
                            <TableCell className="font-semibold">{ln.drCr}</TableCell>
                            <TableCell>{ln.ledger}</TableCell>
                            <TableCell className="text-muted-foreground">
                              {ln.billAllocations?.map((b) => `${b.refType}: ${b.refNo}`).join(', ') || '—'}
                            </TableCell>
                            <TableCell className="text-right font-mono">{formatINR(ln.amountInr)}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </div>
            )}

            {/* Remittance Attachments */}
            <div className="rounded-md border p-3 space-y-3">
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <div className="font-semibold flex items-center gap-1.5">
                  <Paperclip className="h-4 w-4 text-primary" /> Remittance Documents ({attachments.length})
                </div>
                {canWrite && (
                  <div className="flex items-center gap-2">
                    <Select value={docType} onValueChange={setDocType}>
                      <SelectTrigger aria-label="Attachment document type" className="h-8 w-[170px] text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="SWIFT_MT103">SWIFT MT103</SelectItem>
                        <SelectItem value="BANK_DEBIT_ADVICE">Bank Debit Advice</SelectItem>
                        <SelectItem value="SIGNED_ANNEXURE">Signed Annexure</SelectItem>
                        <SelectItem value="FORM_145_146">Form 145 / 146</SelectItem>
                        <SelectItem value="OTHER">Other</SelectItem>
                      </SelectContent>
                    </Select>
                    <input
                      ref={fileInputRef}
                      type="file"
                      className="hidden"
                      onChange={(e) => void handleFileSelected(e)}
                    />
                    <Button
                      size="sm"
                      variant="outline"
                      className="h-8 text-xs"
                      disabled={uploading}
                      onClick={() => fileInputRef.current?.click()}
                    >
                      <Upload className="mr-1.5 h-3.5 w-3.5" /> {uploading ? 'Uploading...' : 'Attach File'}
                    </Button>
                  </div>
                )}
              </div>

              {attachments.length === 0 ? (
                <div className="text-muted-foreground text-center py-3">
                  No attachments uploaded yet (SWIFT MT103, Bank Debit Advice, Signed Annexure, Form 145 / 146).
                </div>
              ) : (
                <div className="divide-y border rounded-md">
                  {attachments.map((att) => (
                    <div key={att.id} className="p-2 flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2 min-w-0">
                        <Badge variant="outline" className="text-[10px] shrink-0">
                          {DOC_TYPE_LABELS[att.docType] || att.docType}
                        </Badge>
                        <span className="font-medium truncate">{att.fileName}</span>
                        <span className="text-muted-foreground shrink-0">{formatBytes(att.fileSize)}</span>
                      </div>
                      <div className="flex items-center gap-1 shrink-0">
                        <Button
                          size="sm"
                          variant="ghost"
                          aria-label={`Download ${att.fileName}`}
                          className="h-7 text-xs"
                          onClick={() => void handleDownloadAttachment(att)}
                        >
                          <Download className="h-3.5 w-3.5" />
                        </Button>
                        {canDelete && (
                          <Button
                            size="sm"
                            variant="ghost"
                            aria-label={`Delete ${att.fileName}`}
                            className="h-7 text-xs text-destructive hover:bg-destructive-subtle"
                            onClick={() => setDeleteAttachmentTarget(att)}
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>

      <AlertDialogPrimitive.Root
        open={Boolean(deleteAttachmentTarget)}
        onOpenChange={(o) => {
          if (!o && !deletingAttachment) setDeleteAttachmentTarget(null);
        }}
      >
        <AlertDialogPrimitive.Portal>
          <AlertDialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs" />
          <AlertDialogPrimitive.Content className="fixed top-1/2 left-1/2 z-50 grid w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border border-border bg-card p-5 sm:p-6 shadow-lg">
            <div className="space-y-1.5">
              <AlertDialogPrimitive.Title className="flex items-center gap-2 text-lg font-semibold tracking-tight">
                <Trash2 className="h-5 w-5 text-destructive" />
                Delete Remittance Attachment?
              </AlertDialogPrimitive.Title>
              <AlertDialogPrimitive.Description className="text-sm text-muted-foreground">
                This will permanently delete{' '}
                <strong>{deleteAttachmentTarget?.fileName}</strong>{' '}
                {deleteAttachmentTarget
                  ? `(${DOC_TYPE_LABELS[deleteAttachmentTarget.docType] || deleteAttachmentTarget.docType})`
                  : ''}{' '}
                from disk. This action cannot be undone.
              </AlertDialogPrimitive.Description>
            </div>
            <div className="flex flex-wrap justify-end gap-2 pt-2">
              <AlertDialogPrimitive.Cancel asChild>
                <Button type="button" variant="outline" disabled={deletingAttachment}>
                  Cancel
                </Button>
              </AlertDialogPrimitive.Cancel>
              <Button
                type="button"
                variant="destructive"
                disabled={deletingAttachment}
                onClick={() => void handleDeleteAttachment()}
              >
                {deletingAttachment ? 'Deleting...' : 'Delete Attachment'}
              </Button>
            </div>
          </AlertDialogPrimitive.Content>
        </AlertDialogPrimitive.Portal>
      </AlertDialogPrimitive.Root>
    </Dialog>
  );
}
