import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  FileSpreadsheet,
  Lock,
  Mail,
  RefreshCw,
  Send,
  Shield,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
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
import { emitAppAction } from '@/lib/app-events';
import {
  buildInsuranceIntimationEmailDraft,
  exportOpenCoverDeclarationExcel,
} from '@/lib/insurance-declaration-export';
import { openExternalURL } from '@/services/app-service';
import {
  insuranceService,
  type OpenCoverConfig,
  type SaveShipmentInsuranceInput,
  type ShipmentInsuranceDetail,
} from '@/services/insurance-service';

export interface ShipmentInsuranceDialogProps {
  open: boolean;
  shipmentId: string | null;
  canWrite: boolean;
  onClose: () => void;
  onSaved?: () => void;
}

interface InsuranceFormState {
  decision: string;
  decisionReason: string;
  descriptionOfGoods: string;
  packaging: string;
  cbicRateDate: string;
  cbicExchangeRate: number;
  cbicNotificationNo: string;
  invoiceValueInr: number;
  invoiceValuePlus10Inr: number;
  finalSumInsuredInr: number;
  transitMode: string;
  locationFrom: string;
  locationTo: string;
  portOfLoading: string;
  portOfDischarge: string;
  blAwbLrGrNo: string;
  blAwbLrGrDate: string;
  emailSentAt: string;
  policyNumber: string;
  policyDate: string;
  remarks: string;
}

function round2(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.round(value * 100) / 100;
}

function todayIso(): string {
  const now = new Date();
  const year = now.getFullYear();
  const month = String(now.getMonth() + 1).padStart(2, '0');
  const day = String(now.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

function formatInr(value: number): string {
  const safe = Number.isFinite(value) ? value : 0;
  return `INR ${safe.toLocaleString('en-IN', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

function recalcValues(
  invoiceValueFc: number,
  rate: number,
  preserveFinalSum: boolean,
  currentFinalSum: number,
) {
  const safeRate = Number.isFinite(rate) && rate > 0 ? rate : 0;
  const invoiceValueInr = round2(invoiceValueFc * safeRate);
  const invoiceValuePlus10Inr = round2(invoiceValueInr * 1.1);
  const finalSumInsuredInr = preserveFinalSum ? currentFinalSum : invoiceValuePlus10Inr;
  return {
    invoiceValueInr,
    invoiceValuePlus10Inr,
    finalSumInsuredInr,
  };
}

function buildInitialFormState(detail: ShipmentInsuranceDetail): {
  form: InsuranceFormState;
  manuallyEditedSum: boolean;
} {
  const initialRate =
    detail.cbicExchangeRate > 0
      ? detail.cbicExchangeRate
      : !detail.cbicRateMissing && detail.liveCbicRate > 0
        ? detail.liveCbicRate
        : 0;
  const initialRateDate =
    detail.cbicExchangeRate > 0
      ? detail.cbicRateDate
      : !detail.cbicRateMissing && detail.liveCbicRate > 0
        ? detail.liveCbicDate
        : detail.cbicRateDate || detail.liveCbicDate || todayIso();
  const initialNotif =
    detail.cbicExchangeRate > 0
      ? detail.cbicNotificationNo
      : !detail.cbicRateMissing && detail.liveCbicRate > 0
        ? detail.liveCbicNotificationNo
        : detail.cbicNotificationNo || '';

  const invoiceValueInr = round2(detail.invoiceValueFc * initialRate);
  const invoiceValuePlus10Inr = round2(invoiceValueInr * 1.1);
  const finalSumInsuredInr =
    detail.finalSumInsuredInr > 0 ? round2(detail.finalSumInsuredInr) : invoiceValuePlus10Inr;
  const manuallyEditedSum =
    detail.finalSumInsuredInr > 0 &&
    Math.abs(detail.finalSumInsuredInr - invoiceValuePlus10Inr) > 0.01;

  return {
    manuallyEditedSum,
    form: {
      decision: detail.decision || 'PENDING',
      decisionReason: detail.decisionReason || '',
      descriptionOfGoods: detail.descriptionOfGoods || '',
      packaging: detail.packaging || '',
      cbicRateDate: initialRateDate,
      cbicExchangeRate: initialRate,
      cbicNotificationNo: initialNotif,
      invoiceValueInr,
      invoiceValuePlus10Inr,
      finalSumInsuredInr,
      transitMode: detail.transitMode || '',
      locationFrom: detail.locationFrom || '',
      locationTo: detail.locationTo || '',
      portOfLoading: detail.portOfLoading || '',
      portOfDischarge: detail.portOfDischarge || '',
      blAwbLrGrNo: detail.blAwbLrGrNo || '',
      blAwbLrGrDate: detail.blAwbLrGrDate || '',
      emailSentAt: detail.emailSentAt ? detail.emailSentAt.slice(0, 10) : todayIso(),
      policyNumber: detail.policyNumber || '',
      policyDate: detail.policyDate || '',
      remarks: detail.remarks || '',
    },
  };
}

function getDerivedStatusBadge(detail: ShipmentInsuranceDetail) {
  switch (detail.derivedStatus) {
    case 'OVERDUE_POLICY':
      return (
        <Badge variant="destructive" className="gap-1">
          <ShieldAlert className="h-3 w-3" />
          OVERDUE_POLICY ({detail.daysSinceEmailSent}d)
        </Badge>
      );
    case 'POLICY_RECEIVED':
      return (
        <Badge variant="success" className="gap-1">
          <ShieldCheck className="h-3 w-3" />
          POLICY_RECEIVED
        </Badge>
      );
    case 'EMAIL_SENT_AWAITING_POLICY':
      return (
        <Badge variant="info" className="gap-1">
          <Shield className="h-3 w-3" />
          EMAIL_SENT_AWAITING_POLICY
        </Badge>
      );
    case 'APPLY_DRAFT':
      return (
        <Badge variant="info" className="gap-1">
          <Shield className="h-3 w-3" />
          APPLY_DRAFT
        </Badge>
      );
    case 'NOT_REQUIRED':
      return (
        <Badge variant="secondary" className="gap-1">
          <ShieldOff className="h-3 w-3" />
          NOT_REQUIRED
        </Badge>
      );
    default:
      return (
        <Badge variant="warning" className="gap-1">
          <Shield className="h-3 w-3" />
          PENDING_DECISION
        </Badge>
      );
  }
}

export function ShipmentInsuranceDialog({
  open,
  shipmentId,
  canWrite,
  onClose,
  onSaved,
}: ShipmentInsuranceDialogProps) {
  const [loading, setLoading] = React.useState(false);
  const [savingDecision, setSavingDecision] = React.useState(false);
  const [markingSent, setMarkingSent] = React.useState(false);
  const [savingPolicy, setSavingPolicy] = React.useState(false);
  const [exporting, setExporting] = React.useState(false);
  const [refreshingRate, setRefreshingRate] = React.useState(false);

  const [detail, setDetail] = React.useState<ShipmentInsuranceDetail | null>(null);
  const [config, setConfig] = React.useState<OpenCoverConfig>({
    openCoverPolicyNumber: '',
    agentName: '',
    agentEmail: '',
    agentCc: '',
    defaultLocationTo: '',
    defaultPortOfDischarge: '',
    defaultPackaging: '',
    policyReminderDays: 7,
  });
  const [form, setForm] = React.useState<InsuranceFormState | null>(null);
  const [finalSumManuallyEdited, setFinalSumManuallyEdited] = React.useState(false);

  const loadData = React.useCallback(async (id: string) => {
    setLoading(true);
    try {
      const [loadedDetail, loadedConfig] = await Promise.all([
        insuranceService.getForShipment(id),
        insuranceService.getConfig().catch(() => ({
          openCoverPolicyNumber: '',
          agentName: '',
          agentEmail: '',
          agentCc: '',
          defaultLocationTo: '',
          defaultPortOfDischarge: '',
          defaultPackaging: '',
          policyReminderDays: 7,
        })),
      ]);
      setDetail(loadedDetail);
      setConfig(loadedConfig);
      const init = buildInitialFormState(loadedDetail);
      setForm(init.form);
      setFinalSumManuallyEdited(init.manuallyEditedSum);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    if (open && shipmentId) {
      void loadData(shipmentId);
    } else if (!open) {
      setDetail(null);
      setForm(null);
      setFinalSumManuallyEdited(false);
    }
  }, [open, shipmentId, loadData]);

  const handleRateChange = (rawValue: string) => {
    if (!detail || !form) return;
    const parsed = Number(rawValue);
    const rate = Number.isFinite(parsed) && parsed >= 0 ? parsed : 0;
    const calc = recalcValues(
      detail.invoiceValueFc,
      rate,
      finalSumManuallyEdited,
      form.finalSumInsuredInr,
    );
    setForm({
      ...form,
      cbicExchangeRate: rate,
      ...calc,
    });
  };

  const handleRefreshLiveRate = async () => {
    if (!shipmentId || !form) return;
    setRefreshingRate(true);
    try {
      const latest = await insuranceService.getForShipment(shipmentId);
      setDetail(latest);
      if (!latest.cbicRateMissing && latest.liveCbicRate > 0) {
        const calc = recalcValues(
          latest.invoiceValueFc,
          latest.liveCbicRate,
          finalSumManuallyEdited,
          form.finalSumInsuredInr,
        );
        setForm({
          ...form,
          cbicExchangeRate: latest.liveCbicRate,
          cbicRateDate: latest.liveCbicDate,
          cbicNotificationNo: latest.liveCbicNotificationNo,
          ...calc,
        });
        toast.success(
          `Applied today's CBIC rate (${latest.liveCbicRate} on ${latest.liveCbicDate})`,
        );
      } else {
        toast.warning(
          `Today's CBIC rate is not available for ${latest.invoiceCurrency}. Enter a manual rate override.`,
        );
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setRefreshingRate(false);
    }
  };

  const buildSaveInput = (overrideDecision?: string): SaveShipmentInsuranceInput => {
    if (!detail || !form) {
      throw new Error('Insurance form is not ready');
    }
    return {
      shipmentId: detail.shipmentId,
      decision: overrideDecision ?? form.decision,
      decisionReason: form.decisionReason,
      descriptionOfGoods: form.descriptionOfGoods,
      packaging: form.packaging,
      cbicRateDate: form.cbicRateDate,
      cbicExchangeRate: form.cbicExchangeRate,
      cbicNotificationNo: form.cbicNotificationNo,
      finalSumInsuredInr: form.finalSumInsuredInr,
      transitMode: form.transitMode,
      locationFrom: form.locationFrom,
      locationTo: form.locationTo,
      portOfLoading: form.portOfLoading,
      portOfDischarge: form.portOfDischarge,
      blAwbLrGrNo: form.blAwbLrGrNo,
      blAwbLrGrDate: form.blAwbLrGrDate,
      remarks: form.remarks,
    };
  };

  const buildDetailSnapshot = (): ShipmentInsuranceDetail => {
    if (!detail || !form) {
      throw new Error('Insurance form is not ready');
    }
    return {
      ...detail,
      decision: form.decision,
      decisionReason: form.decisionReason,
      descriptionOfGoods: form.descriptionOfGoods,
      packaging: form.packaging,
      cbicRateDate: form.cbicRateDate,
      cbicExchangeRate: form.cbicExchangeRate,
      cbicNotificationNo: form.cbicNotificationNo,
      invoiceValueInr: form.invoiceValueInr,
      invoiceValuePlus10Inr: form.invoiceValuePlus10Inr,
      finalSumInsuredInr: form.finalSumInsuredInr,
      transitMode: form.transitMode,
      locationFrom: form.locationFrom,
      locationTo: form.locationTo,
      portOfLoading: form.portOfLoading,
      portOfDischarge: form.portOfDischarge,
      blAwbLrGrNo: form.blAwbLrGrNo,
      blAwbLrGrDate: form.blAwbLrGrDate,
      policyNumber: form.policyNumber,
      policyDate: form.policyDate,
      remarks: form.remarks,
    };
  };

  const applySavedDetail = (saved: ShipmentInsuranceDetail) => {
    setDetail(saved);
    const next = buildInitialFormState(saved);
    setForm(next.form);
    setFinalSumManuallyEdited(next.manuallyEditedSum);
    emitAppAction({ type: 'insurance-updated' });
    onSaved?.();
  };

  const handleSaveDecision = async () => {
    if (!detail || !form) return;
    if (form.decision === 'APPLY') {
      if (form.cbicExchangeRate <= 0) {
        toast.error('Enter a valid CBIC exchange rate (> 0) before applying insurance.');
        return;
      }
      if (form.finalSumInsuredInr <= 0) {
        toast.error('Final Sum Insured (INR) must be greater than 0.');
        return;
      }
    }
    setSavingDecision(true);
    try {
      const saved = await insuranceService.saveIntimation(buildSaveInput());
      applySavedDetail(saved);
      toast.success(`Saved insurance declaration for ${detail.shipmentId}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingDecision(false);
    }
  };

  const handleExportExcel = async () => {
    if (!detail || !form) return;
    setExporting(true);
    try {
      await exportOpenCoverDeclarationExcel([
        {
          slNo: 1,
          invoiceNumber: detail.invoiceNumber,
          invoiceDate: detail.invoiceDate,
          descriptionOfGoods: form.descriptionOfGoods,
          packaging: form.packaging,
          invoiceValueInr: form.invoiceValueInr,
          finalSumInsuredInr: form.finalSumInsuredInr,
          transitMode: form.transitMode,
          locationFrom: form.locationFrom,
          locationTo: form.locationTo,
          portOfLoading: form.portOfLoading,
          portOfDischarge: form.portOfDischarge,
          blAwbLrGrNo: form.blAwbLrGrNo,
          blAwbLrGrDate: form.blAwbLrGrDate,
        },
      ]);
      toast.success(`Exported Open Cover declaration for ${detail.invoiceNumber}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setExporting(false);
    }
  };

  const handleCopyEmailDraft = async () => {
    if (!detail || !form) return;
    const draft = buildInsuranceIntimationEmailDraft(buildDetailSnapshot(), config);
    const fullText = `To: ${draft.to}\n${draft.cc ? `CC: ${draft.cc}\n` : ''}Subject: ${draft.subject}\n\n${draft.body}`;
    try {
      await navigator.clipboard.writeText(fullText);
      toast.success('Email draft copied to clipboard');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Unable to copy email draft');
    }
  };

  const handleOpenMailApp = async () => {
    if (!detail || !form) return;
    const draft = buildInsuranceIntimationEmailDraft(buildDetailSnapshot(), config);
    try {
      await openExternalURL(draft.mailtoUrl);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleMarkEmailSent = async () => {
    if (!detail || !form) return;
    if (form.cbicExchangeRate <= 0) {
      toast.error('Enter a valid CBIC exchange rate (> 0) before marking email sent.');
      return;
    }
    if (form.finalSumInsuredInr <= 0) {
      toast.error('Final Sum Insured (INR) must be greater than 0.');
      return;
    }
    const draft = buildInsuranceIntimationEmailDraft(buildDetailSnapshot(), config);
    setMarkingSent(true);
    try {
      const saved = await insuranceService.markEmailSent({
        shipmentId: detail.shipmentId,
        emailSentAt: form.emailSentAt.trim() || todayIso(),
        emailSentTo: draft.to,
        emailSubject: draft.subject,
        declaration: buildSaveInput('APPLY'),
      });
      applySavedDetail(saved);
      toast.success(`Marked intimation email sent for ${detail.shipmentId}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setMarkingSent(false);
    }
  };

  const handleSavePolicyNumber = async () => {
    if (!detail || !form) return;
    const trimmedPolicy = form.policyNumber.trim();
    const isClearingExisting = Boolean(detail.policyNumber && !trimmedPolicy);
    if (!trimmedPolicy && !isClearingExisting) {
      toast.error('Enter the received Policy No. before saving.');
      return;
    }
    setSavingPolicy(true);
    try {
      const saved = await insuranceService.recordPolicyNumber({
        shipmentId: detail.shipmentId,
        policyNumber: trimmedPolicy,
        policyDate: form.policyDate.trim(),
        remarks: form.remarks.trim(),
        ...(isClearingExisting ? { allowClear: true } : {}),
      });
      applySavedDetail(saved);
      toast.success(
        trimmedPolicy
          ? `Recorded Policy No. ${trimmedPolicy} for ${detail.shipmentId}`
          : `Cleared Policy No. for ${detail.shipmentId}`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingPolicy(false);
    }
  };

  const updateField = <K extends keyof InsuranceFormState>(
    key: K,
    value: InsuranceFormState[K],
  ) => {
    setForm((prev) => (prev ? { ...prev, [key]: value } : prev));
  };

  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-4xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <DialogTitle className="flex items-center gap-2">
                <Shield className="h-5 w-5 text-primary" />
                Open Cover Insurance Intimation {detail ? `— ${detail.shipmentId}` : ''}
              </DialogTitle>
              {detail && (
                <DialogDescription className="mt-1">
                  {detail.supplierName} • Invoice {detail.invoiceNumber} ({detail.invoiceDate}) •{' '}
                  {detail.incoterm} • {detail.invoiceCurrency}{' '}
                  {detail.invoiceValueFc.toLocaleString(undefined, {
                    minimumFractionDigits: 2,
                    maximumFractionDigits: 2,
                  })}
                </DialogDescription>
              )}
            </div>
            {detail && (
              <div className="flex flex-wrap items-center gap-2">
                {detail.isBuyerScope ? (
                  <Badge variant="info">Buyer Scope — Open Cover Applicable</Badge>
                ) : (
                  <Badge variant="secondary">Seller Scope — Insurance Included by Seller</Badge>
                )}
                {getDerivedStatusBadge(detail)}
                {detail.isFrozen && (
                  <Badge variant="outline" className="gap-1 border-amber-400 text-amber-700">
                    <Lock className="h-3 w-3" />
                    Shipment Frozen (Policy Entry Allowed)
                  </Badge>
                )}
              </div>
            )}
          </div>
        </DialogHeader>

        {loading || !detail || !form ? (
          <div className="py-10 text-center text-sm text-muted-foreground">
            Loading insurance intimation details...
          </div>
        ) : (
          <div className="space-y-5 text-sm">
            {/* 1. Manual Decision */}
            <div className="rounded-lg border border-border bg-muted/20 p-3 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="font-semibold">Insurance Decision</div>
                  <p className="text-xs text-muted-foreground">
                    Default scope is derived from Incoterm ({detail.incoterm}). Override manually if
                    needed.
                  </p>
                </div>
                <div className="flex items-center gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant={form.decision === 'APPLY' ? 'default' : 'outline'}
                    disabled={!canWrite}
                    onClick={() => updateField('decision', 'APPLY')}
                  >
                    <CheckCircle2 className="h-4 w-4" />
                    Apply Insurance
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant={form.decision === 'NOT_REQUIRED' ? 'secondary' : 'outline'}
                    disabled={!canWrite}
                    onClick={() => updateField('decision', 'NOT_REQUIRED')}
                  >
                    <ShieldOff className="h-4 w-4" />
                    Not Required
                  </Button>
                </div>
              </div>
              <div className="space-y-1">
                <Label htmlFor="insuranceDecisionReason" className="text-xs">
                  Decision Reason (Optional)
                </Label>
                <Input
                  id="insuranceDecisionReason"
                  value={form.decisionReason}
                  disabled={!canWrite}
                  placeholder="e.g. Seller covered under CIF / Special Open Cover exception"
                  onChange={(e) => updateField('decisionReason', e.target.value)}
                />
              </div>
            </div>

            {/* 2. Today's CBIC Rate Panel */}
            <div className="rounded-lg border border-border p-3 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="font-semibold">Today&apos;s CBIC Statutory Exchange Rate</div>
                  <p className="text-xs text-muted-foreground">
                    Currency: <strong>{detail.invoiceCurrency}</strong> • Invoice Value (FC):{' '}
                    <strong>
                      {detail.invoiceValueFc.toLocaleString(undefined, {
                        minimumFractionDigits: 2,
                        maximumFractionDigits: 2,
                      })}
                    </strong>
                  </p>
                </div>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={refreshingRate}
                  onClick={() => void handleRefreshLiveRate()}
                >
                  <RefreshCw className={`h-3.5 w-3.5 ${refreshingRate ? 'animate-spin' : ''}`} />
                  Refresh Today&apos;s CBIC Rate
                </Button>
              </div>

              {(detail.cbicRateMissing || form.cbicExchangeRate <= 0) && (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-md border border-amber-300 bg-amber-50 px-3 py-2 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
                >
                  <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5" />
                  <span>
                    Today&apos;s verified CBIC rate is missing or not available for{' '}
                    <strong>{detail.invoiceCurrency}</strong>. Enter an override exchange rate below
                    before saving an Apply decision.
                  </span>
                </div>
              )}

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div className="space-y-1">
                  <Label htmlFor="cbicRateDate" className="text-xs">
                    CBIC Rate Date
                  </Label>
                  <Input
                    id="cbicRateDate"
                    type="date"
                    value={form.cbicRateDate}
                    disabled={!canWrite}
                    onChange={(e) => updateField('cbicRateDate', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="cbicExchangeRate" className="text-xs">
                    CBIC Exchange Rate (INR)
                  </Label>
                  <Input
                    id="cbicExchangeRate"
                    type="number"
                    step="0.0001"
                    min="0"
                    value={form.cbicExchangeRate}
                    disabled={!canWrite}
                    onChange={(e) => handleRateChange(e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="cbicNotificationNo" className="text-xs">
                    CBIC Notification No.
                  </Label>
                  <Input
                    id="cbicNotificationNo"
                    value={form.cbicNotificationNo}
                    disabled={!canWrite}
                    onChange={(e) => updateField('cbicNotificationNo', e.target.value)}
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 rounded bg-muted/40 p-2.5 text-xs">
                <div>
                  <span className="text-muted-foreground block">Invoice Value (INR)</span>
                  <span className="font-mono font-semibold text-sm">
                    {formatInr(form.invoiceValueInr)}
                  </span>
                </div>
                <div>
                  <span className="text-muted-foreground block">Invoice Value + 10% (INR)</span>
                  <span className="font-mono font-semibold text-sm">
                    {formatInr(form.invoiceValuePlus10Inr)}
                  </span>
                </div>
              </div>
            </div>

            {/* 3. 15-Column Declaration Fields */}
            <div className="rounded-lg border border-border p-3 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="font-semibold">
                  Open Cover Declaration Fields (15-Column Excel Format)
                </div>
                {finalSumManuallyEdited && (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="h-7 text-xs"
                    disabled={!canWrite}
                    onClick={() => {
                      setFinalSumManuallyEdited(false);
                      updateField('finalSumInsuredInr', form.invoiceValuePlus10Inr);
                    }}
                  >
                    Sync Final Sum to +10%
                  </Button>
                )}
              </div>

              <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                <div className="space-y-1 md:col-span-2">
                  <Label htmlFor="descriptionOfGoods" className="text-xs">
                    Description of Goods
                  </Label>
                  <Input
                    id="descriptionOfGoods"
                    value={form.descriptionOfGoods}
                    disabled={!canWrite}
                    onChange={(e) => updateField('descriptionOfGoods', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="packaging" className="text-xs">
                    Packaging
                  </Label>
                  <Input
                    id="packaging"
                    value={form.packaging}
                    disabled={!canWrite}
                    onChange={(e) => updateField('packaging', e.target.value)}
                  />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="finalSumInsuredInr" className="text-xs">
                    Final Sum Insured (INR)
                  </Label>
                  <Input
                    id="finalSumInsuredInr"
                    type="number"
                    step="0.01"
                    min="0"
                    value={form.finalSumInsuredInr}
                    disabled={!canWrite}
                    onChange={(e) => {
                      const val = Number(e.target.value);
                      setFinalSumManuallyEdited(true);
                      updateField('finalSumInsuredInr', Number.isFinite(val) ? val : 0);
                    }}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="transitMode" className="text-xs">
                    Transit Mode
                  </Label>
                  <Input
                    id="transitMode"
                    value={form.transitMode}
                    disabled={!canWrite}
                    onChange={(e) => updateField('transitMode', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="locationFrom" className="text-xs">
                    Location From
                  </Label>
                  <Input
                    id="locationFrom"
                    value={form.locationFrom}
                    disabled={!canWrite}
                    onChange={(e) => updateField('locationFrom', e.target.value)}
                  />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="locationTo" className="text-xs">
                    Location To
                  </Label>
                  <Input
                    id="locationTo"
                    value={form.locationTo}
                    disabled={!canWrite}
                    onChange={(e) => updateField('locationTo', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="portOfLoading" className="text-xs">
                    Port of Loading
                  </Label>
                  <Input
                    id="portOfLoading"
                    value={form.portOfLoading}
                    disabled={!canWrite}
                    onChange={(e) => updateField('portOfLoading', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="portOfDischarge" className="text-xs">
                    Port of Discharge
                  </Label>
                  <Input
                    id="portOfDischarge"
                    value={form.portOfDischarge}
                    disabled={!canWrite}
                    onChange={(e) => updateField('portOfDischarge', e.target.value)}
                  />
                </div>

                <div className="space-y-1">
                  <Label htmlFor="blAwbLrGrNo" className="text-xs">
                    AWB / BL / LR / GR No
                  </Label>
                  <Input
                    id="blAwbLrGrNo"
                    value={form.blAwbLrGrNo}
                    disabled={!canWrite}
                    onChange={(e) => updateField('blAwbLrGrNo', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="blAwbLrGrDate" className="text-xs">
                    AWB / BL / LR / GR Date
                  </Label>
                  <Input
                    id="blAwbLrGrDate"
                    type="date"
                    value={form.blAwbLrGrDate}
                    disabled={!canWrite}
                    onChange={(e) => updateField('blAwbLrGrDate', e.target.value)}
                  />
                </div>
              </div>

              <div className="flex flex-wrap items-center justify-end gap-2 pt-2 border-t border-border">
                <Button
                  type="button"
                  variant="outline"
                  disabled={exporting}
                  onClick={() => void handleExportExcel()}
                >
                  <FileSpreadsheet className="h-4 w-4 text-emerald-600" />
                  {exporting ? 'Exporting...' : 'Export Declaration (.xlsx)'}
                </Button>
                {canWrite && (
                  <Button
                    type="button"
                    disabled={savingDecision}
                    onClick={() => void handleSaveDecision()}
                  >
                    {savingDecision ? 'Saving...' : 'Save Decision & Details'}
                  </Button>
                )}
              </div>
            </div>

            {/* 4. Email Intimation Dispatch */}
            <div className="rounded-lg border border-border p-3 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="font-semibold">Agent Intimation Email</div>
                  <p className="text-xs text-muted-foreground">
                    Agent: {config.agentName || 'Not configured'} (
                    {config.agentEmail || 'Configure agent email in Settings'})
                    {detail.emailSentAt ? ` • Last sent: ${detail.emailSentAt}` : ''}
                  </p>
                </div>
              </div>

              <div className="flex flex-wrap items-end gap-2">
                <Button type="button" variant="outline" onClick={() => void handleCopyEmailDraft()}>
                  <Copy className="h-4 w-4" />
                  Copy Email Draft
                </Button>
                <Button type="button" variant="outline" onClick={() => void handleOpenMailApp()}>
                  <Mail className="h-4 w-4" />
                  Open Mail App
                </Button>
                {canWrite && (
                  <>
                    <div className="space-y-1">
                      <Label htmlFor="emailSentAt" className="text-xs">
                        Email Sent Date
                      </Label>
                      <Input
                        id="emailSentAt"
                        type="date"
                        className="w-40"
                        value={form.emailSentAt}
                        onChange={(e) => updateField('emailSentAt', e.target.value)}
                      />
                    </div>
                    <Button
                      type="button"
                      variant="secondary"
                      disabled={markingSent}
                      onClick={() => void handleMarkEmailSent()}
                    >
                      <Send className="h-4 w-4" />
                      {markingSent ? 'Marking...' : 'Mark Email Sent'}
                    </Button>
                  </>
                )}
              </div>
            </div>

            {/* 5. Policy Receipt */}
            <div className="rounded-lg border border-border p-3 space-y-3">
              <div>
                <div className="font-semibold">Policy Receipt</div>
                <p className="text-xs text-muted-foreground">
                  Record the returned insurance policy number to clear the 7-day overdue reminder.
                </p>
              </div>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div className="space-y-1">
                  <Label htmlFor="insurancePolicyNumber" className="text-xs">
                    Policy No.
                  </Label>
                  <Input
                    id="insurancePolicyNumber"
                    value={form.policyNumber}
                    disabled={!canWrite}
                    placeholder="e.g. POL-2026-001"
                    onChange={(e) => updateField('policyNumber', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="insurancePolicyDate" className="text-xs">
                    Policy Date
                  </Label>
                  <Input
                    id="insurancePolicyDate"
                    type="date"
                    value={form.policyDate}
                    disabled={!canWrite}
                    onChange={(e) => updateField('policyDate', e.target.value)}
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="insuranceRemarks" className="text-xs">
                    Remarks
                  </Label>
                  <Input
                    id="insuranceRemarks"
                    value={form.remarks}
                    disabled={!canWrite}
                    onChange={(e) => updateField('remarks', e.target.value)}
                  />
                </div>
              </div>
              {canWrite && (
                <div className="flex justify-end">
                  <Button
                    type="button"
                    disabled={savingPolicy}
                    onClick={() => void handleSavePolicyNumber()}
                  >
                    <ShieldCheck className="h-4 w-4" />
                    {savingPolicy ? 'Saving...' : 'Save Policy No.'}
                  </Button>
                </div>
              )}
            </div>
          </div>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
