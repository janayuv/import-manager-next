import * as React from 'react';
import {
  AlertTriangle,
  Calculator,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  FileDown,
  FileSpreadsheet,
  FileUp,
  Info,
  RefreshCw,
  Save,
  Search,
  ShieldCheck,
  Upload,
  Wand2,
  X,
} from 'lucide-react';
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
import { SearchableCombobox, type ComboboxOption } from '@/components/ui/searchable-combobox';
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
import { Textarea } from '@/components/ui/textarea';
import { exportBOEExcel, exportBOEPdf } from '@/lib/boe-export';
import { useSearchParams } from 'react-router-dom';
import { QuickOptionDialog } from '@/components/master/QuickOptionDialog';
import { LinkedBoeSelector } from '@/components/boe/LinkedBoeSelector';
import { UploadBoeDialog } from '@/components/boe/UploadBoeDialog';
import { RoDTEPScripDebitCard } from '@/components/boe/RoDTEPScripDebitCard';
import { optionsService, type LookupOption } from '@/services/master-service';
import { cbicRatesService } from '@/services/cbic-rates-service';
import {
  boeEntryService,
  boeService,
  boeSummaryService,
  type BOECalcParams,
  type BOECalculationResult,
  type BOEDetail,
} from '@/services/boe-service';
import { shipmentService, type Shipment } from '@/services/shipment-invoice-service';

const INCOTERMS = [
  'EXW',
  'FCA',
  'FAS',
  'FOB',
  'CFR',
  'CIF',
  'CPT',
  'CIP',
  'DAP',
  'DPU',
  'DDP',
] as const;

const TRADE_AGREEMENTS = [
  'India-Japan CEPA (Comprehensive Economic Partnership Agreement)',
  'India-Korea CEPA (Comprehensive Economic Partnership Agreement)',
  'India-ASEAN AIFTA (Free Trade Agreement)',
  'India-UAE CEPA (Comprehensive Economic Partnership Agreement)',
  'India-Australia ECTA (Economic Cooperation and Trade Agreement)',
  'India-Singapore CECA (Comprehensive Economic Cooperation Agreement)',
  'SAFTA (South Asian Free Trade Area)',
  'Other Preferential Trade Agreement',
] as const;

export function BOEEntryPage() {
  const [searchParams] = useSearchParams();
  const urlShipmentId = searchParams.get('shipmentId') || '';
  const urlCalcId = searchParams.get('calcId') || '';

  const [shipments, setShipments] = React.useState<Shipment[]>([]);
  const [boes, setBoes] = React.useState<BOEDetail[]>([]);
  const [allBoes, setAllBoes] = React.useState<BOEDetail[]>([]);
  const [selectedShipmentId, setSelectedShipmentId] = React.useState(urlShipmentId);
  const [params, setParams] = React.useState<BOECalcParams | null>(null);
  const [result, setResult] = React.useState<BOECalculationResult | null>(null);

  const [overrideOpen, setOverrideOpen] = React.useState(false);
  const [uploadBoeOpen, setUploadBoeOpen] = React.useState(false);
  const [includeSaved, setIncludeSaved] = React.useState(Boolean(urlCalcId));
  const [savedShipmentIds, setSavedShipmentIds] = React.useState<Set<string>>(new Set());
  const [pendingAttachment, setPendingAttachment] = React.useState<{
    fileName: string;
    base64Data: string;
    docCategory: string;
  } | null>(null);
  const [overrideCsv, setOverrideCsv] = React.useState('');
  const overrideFileInputRef = React.useRef<HTMLInputElement | null>(null);
  const [saving, setSaving] = React.useState(false);
  const savingRef = React.useRef(false);
  const [showOriginBreakdown, setShowOriginBreakdown] = React.useState(false);
  const [itemSearch, setItemSearch] = React.useState('');
  const [insuranceRateOptions, setInsuranceRateOptions] = React.useState<LookupOption[]>([
    { value: '0.015', label: '0.015% (Open Cover Policy)' },
    { value: '1.125', label: '1.125% (Statutory Deemed Rule 10(2))' },
  ]);
  const [optionEditor, setOptionEditor] = React.useState<{ table: string; title: string } | null>(null);

  const loadInsuranceRates = React.useCallback(async () => {
    try {
      const opts = await optionsService.list('insurance_rates');
      if (opts && opts.length > 0) {
        setInsuranceRateOptions(opts);
      }
    } catch {
      // Keep canonical fallback
    }
  }, []);

  React.useEffect(() => {
    void loadInsuranceRates();
  }, [loadInsuranceRates]);

  const loadData = React.useCallback(async (keepSelectedShipmentId?: string) => {
    try {
      const [shPage, boeList, summaries] = await Promise.all([
        shipmentService.list({
          search: '',
          supplierId: '',
          status: '',
          frozenOnly: false,
          sortBy: 'invoiceDate',
          sortDir: 'desc',
          page: 1,
          pageSize: 500,
        }),
        boeService.list(''),
        boeSummaryService.list('', '').catch(() => []),
      ]);

      const sumList = summaries ?? [];
      const finalizedShipmentIds = new Set(
        sumList
          .filter((s) => s.status === 'Reconciled' || s.status === 'Closed' || s.status === 'Finalized')
          .map((s) => s.shipmentId),
      );
      const anySavedIds = new Set(sumList.map((s) => s.shipmentId));
      setSavedShipmentIds(anySavedIds);
      const linkedBoeIds = new Set(
        sumList
          .filter((s) => s.boeId && (s.status === 'Reconciled' || s.status === 'Closed' || s.status === 'Finalized'))
          .map((s) => s.boeId),
      );

      const terminalStatuses = new Set(['delivered', 'cancelled', 'closed', 'completed', 'finalized']);

      const eligibleShipments = (shPage.items ?? []).filter((sh) => {
        if (keepSelectedShipmentId && sh.id === keepSelectedShipmentId) return true;
        if (includeSaved) {
          return !sh.isFrozen;
        }
        if (finalizedShipmentIds.has(sh.id)) return false;
        if (terminalStatuses.has((sh.status || '').toLowerCase())) return false;
        return true;
      });

      const eligibleBoes = (boeList ?? []).filter((b) => {
        return !linkedBoeIds.has(b.id);
      });

      setShipments(eligibleShipments);
      setBoes(eligibleBoes);
      setAllBoes(boeList ?? []);

      setSelectedShipmentId((prev) => {
        if (keepSelectedShipmentId && eligibleShipments.some((s) => s.id === keepSelectedShipmentId)) {
          return keepSelectedShipmentId;
        }
        if (prev && eligibleShipments.some((s) => s.id === prev)) {
          return prev;
        }
        return eligibleShipments[0]?.id ?? '';
      });
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  }, [includeSaved]);

  React.useEffect(() => {
    void loadData(urlShipmentId);
  }, [loadData, urlShipmentId]);

  React.useEffect(() => {
    if (!selectedShipmentId && !urlCalcId) {
      setParams(null);
      setResult(null);
      return;
    }
    void (async () => {
      try {
        let ctx;
        if (urlCalcId) {
          ctx = await boeEntryService.loadCalculationContext(urlCalcId);
          if (ctx.params?.shipmentId && ctx.params.shipmentId !== selectedShipmentId) {
            setSelectedShipmentId(ctx.params.shipmentId);
          }
        } else {
          ctx = await boeEntryService.loadShipmentContext(selectedShipmentId);
        }
        setParams(ctx.params);
        setResult(ctx.result);
      } catch (err) {
        setParams(null);
        setResult(null);
        toast.error(err instanceof Error ? err.message : String(err));
      }
    })();
  }, [selectedShipmentId, urlCalcId]);

  const recompute = React.useCallback(async (nextParams: BOECalcParams) => {
    setParams(nextParams);
    try {
      const nextRes = await boeEntryService.previewCalculation(nextParams);
      setResult(nextRes);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  }, [includeSaved]);

  const shipmentOptions = React.useMemo<ComboboxOption[]>(
    () =>
      shipments.map((sh) => ({
        value: sh.id,
        label: `${sh.invoiceNumber} — ${sh.supplierName} (${sh.incoterm})${savedShipmentIds.has(sh.id) ? ' [Saved]' : ''}`,
        sublabel: [sh.invoiceDate, sh.blAwbNumber ? `BL/AWB: ${sh.blAwbNumber}` : '', sh.status]
          .filter(Boolean)
          .join(' · ') || undefined,
        keywords: `${sh.invoiceNumber} ${sh.supplierName} ${sh.incoterm} ${sh.blAwbNumber || ''}`,
      })),
    [shipments, savedShipmentIds],
  );

  const displayBoes = React.useMemo(() => {
    if (params?.boeId && !boes.some((b) => b.id === params.boeId)) {
      const current = allBoes.find((b) => b.id === params.boeId);
      if (current) return [current, ...boes];
    }
    return boes;
  }, [boes, params?.boeId, allBoes]);

  const linkedBoe = React.useMemo(
    () => displayBoes.find((b) => b.id === params?.boeId) ?? null,
    [displayBoes, params?.boeId],
  );

  const targetDuty = React.useMemo(() => {
    if (!result) return 0;
    if (result.cashCustomsDutyTotal && result.cashCustomsDutyTotal > 0 && (result.rodtepScripUtilized ?? 0) > 0) {
      return result.cashCustomsDutyTotal;
    }
    return result.customsDutyTotal;
  }, [result]);

  const dutyPaidDiff = React.useMemo(() => {
    if (!linkedBoe || !result) return 0;
    const paid = Math.round(linkedBoe.dutyPaid);
    const gross = Math.round(result.customsDutyTotal);
    const cash = Math.round(result.cashCustomsDutyTotal ?? result.customsDutyTotal);
    const diffGross = paid - gross;
    const diffCash = paid - cash;
    if (result.cashCustomsDutyTotal && result.cashCustomsDutyTotal > 0 && (result.rodtepScripUtilized ?? 0) > 0) {
      return diffCash;
    }
    return Math.abs(diffCash) < Math.abs(diffGross) ? diffCash : diffGross;
  }, [linkedBoe, result]);

  const hasRoundOffVariance = React.useMemo(() => {
    if (!linkedBoe || !result) return false;
    const paid = Math.round(linkedBoe.dutyPaid);
    const gross = Math.round(result.customsDutyTotal);
    const cash = Math.round(result.cashCustomsDutyTotal ?? result.customsDutyTotal);
    const isExact = paid === gross || paid === cash;
    return !isExact && (Math.abs(paid - gross) <= 1 || Math.abs(paid - cash) <= 1);
  }, [linkedBoe, result]);

  const dutyPaidMismatch = React.useMemo(() => {
    if (!linkedBoe || !result) return false;
    const paid = Math.round(linkedBoe.dutyPaid);
    const gross = Math.round(result.customsDutyTotal);
    const cash = Math.round(result.cashCustomsDutyTotal ?? result.customsDutyTotal);
    return Math.abs(paid - gross) > 1 && Math.abs(paid - cash) > 1;
  }, [linkedBoe, result]);

  const handleAutoAdjustRoundOff = React.useCallback(async () => {
    if (!params || !linkedBoe || !result) return;
    const nextAdj = (params.roundOffAdjustment || 0) + dutyPaidDiff;
    const next = { ...params, roundOffAdjustment: nextAdj };
    await recompute(next);
    toast.success(
      `Adjusted round-off by ${dutyPaidDiff > 0 ? `+₹${dutyPaidDiff}` : `-₹${Math.abs(dutyPaidDiff)}`} to match linked BOE duty paid (INR ${Math.round(linkedBoe.dutyPaid).toLocaleString()})`,
    );
  }, [params, linkedBoe, result, dutyPaidDiff, recompute]);

  const syncCbicRate = React.useCallback(
    async (targetDate?: string, silent = false) => {
      if (!params || !params.invoiceCurrency) return;
      const curr = params.invoiceCurrency.trim().toUpperCase();
      const dateToUse = targetDate || linkedBoe?.beDate || new Date().toISOString().slice(0, 10);
      try {
        const rate = await cbicRatesService.getEffectiveRate(curr, dateToUse);
        if (rate && rate.exchangeRate > 0) {
          const next = {
            ...params,
            exchangeRate: rate.exchangeRate,
            cbicNotificationNumber: rate.notificationNumber,
          };
          await recompute(next);
          if (!silent) {
            toast.success(
              `Auto-populated statutory CBIC rate ₹${rate.exchangeRate.toFixed(4)} (${rate.notificationNumber}) for ${curr} on ${dateToUse}`,
            );
          }
        }
      } catch (err) {
        if (!silent) {
          toast.error(
            `No statutory CBIC rate for ${curr} on ${dateToUse}: ${err instanceof Error ? err.message : String(err)}`,
          );
        }
      }
    },
    [params, linkedBoe, recompute],
  );

  React.useEffect(() => {
    setItemSearch('');
    setPendingAttachment(null);
  }, [selectedShipmentId, urlCalcId]);

  const lineItemsWithIndex = React.useMemo(() => {
    return (result?.items ?? []).map((item, originalIndex) => ({
      item,
      originalIndex,
    }));
  }, [result?.items]);

  const filteredLineItems = React.useMemo(() => {
    const q = itemSearch.trim().toLowerCase();
    if (!q) return lineItemsWithIndex;
    return lineItemsWithIndex.filter(
      ({ item }) =>
        (item.partNumber && item.partNumber.toLowerCase().includes(q)) ||
        (item.description && item.description.toLowerCase().includes(q)) ||
        (item.hsnCode && item.hsnCode.toLowerCase().includes(q)),
    );
  }, [lineItemsWithIndex, itemSearch]);

  const handleCopyOverrideTemplate = () => {
    const items = params?.lineItems ?? [];
    if (items.length === 0) {
      toast.info('No line items available in current shipment');
      return;
    }
    const header = 'partNo\tcalculationMethod\tboeBcdRate\tboeSwsRate\tboeIgstRate';
    const rows = items.map(
      (it) =>
        `${it.partNumber}\t${it.calculationMethod || 'Standard'}\t${it.boeBcdRate ?? it.actualBcdRate ?? 7.5}\t${it.boeSwsRate ?? it.actualSwsRate ?? 10}\t${it.actualIgstRate ?? 18}`,
    );
    const tsv = [header, ...rows].join('\n');
    void navigator.clipboard.writeText(tsv);
    toast.success(`Copied template with ${items.length} shipment line items to clipboard`);
  };

  const handleDownloadOverrideTemplate = () => {
    const items = params?.lineItems ?? [];
    const header = 'partNo,calculationMethod,boeBcdRate,boeSwsRate,boeIgstRate';
    const rows =
      items.length > 0
        ? items.map(
            (it) =>
              `${it.partNumber},${it.calculationMethod || 'Standard'},${it.boeBcdRate ?? it.actualBcdRate ?? 7.5},${it.boeSwsRate ?? it.actualSwsRate ?? 10},${it.actualIgstRate ?? 18}`,
          )
        : ['56132711,Standard,15,10,18'];
    const csv = [header, ...rows].join('\n');
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `BOE_Rate_Overrides_Template.csv`;
    a.click();
    URL.revokeObjectURL(url);
    toast.success('Downloaded BOE rate override CSV template');
  };

  const handleOverrideFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = (evt) => {
      const text = evt.target?.result;
      if (typeof text === 'string') {
        setOverrideCsv(text);
        toast.info(`Loaded ${file.name}`);
      }
    };
    reader.readAsText(file);
    e.target.value = '';
  };

  const handleApplyOverride = async () => {
    if (!params || !overrideCsv.trim()) return;
    try {
      const res = await boeEntryService.parseOverrideCsv(overrideCsv, params.lineItems ?? []);
      const next = { ...params, lineItems: res.items ?? [] };
      await recompute(next);
      setOverrideOpen(false);
      setOverrideCsv('');
      if (res.skippedCount > 0) {
        toast.warning(
          `Applied ${res.appliedCount} overrides; skipped ${res.skippedCount} (${res.warnings?.[0]?.message ?? ''})`,
        );
      } else {
        toast.success(`Applied all ${res.appliedCount} rate overrides successfully`);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleSave = async () => {
    if (!params || savingRef.current) return;
    savingRef.current = true;
    setSaving(true);
    const wasUpdate = Boolean(params.id);
    try {
      const saved = await boeEntryService.saveCalculation(params);
      setParams((prev) =>
        prev && prev.shipmentId === params.shipmentId
          ? { ...prev, id: saved.id, status: saved.status, boeId: saved.boeId ?? '' }
          : prev,
      );
      if (pendingAttachment) {
        try {
          await boeService.saveAttachmentBase64(
            saved.id,
            saved.boeId || params.boeId || '',
            pendingAttachment.docCategory,
            pendingAttachment.fileName,
            pendingAttachment.base64Data,
          );
        } catch (attErr) {
          toast.warning(`Calculation saved, but attachment upload failed: ${attErr instanceof Error ? attErr.message : String(attErr)}`);
        }
        setPendingAttachment(null);
      }
      toast.success(`${wasUpdate ? 'Updated' : 'Saved'} BOE calculation (${saved.status})`);
      await loadData(params.shipmentId);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  const handleApplyUploadedBoe = async (
    nextParams: BOECalcParams,
    options: {
      saveImmediately: boolean;
      attachment?: { fileName: string; base64Data: string; docCategory: string };
    },
  ) => {
    await recompute(nextParams);
    if (options.saveImmediately) {
      if (savingRef.current) return;
      savingRef.current = true;
      setSaving(true);
      const wasUpdate = Boolean(nextParams.id);
      try {
        const saved = await boeEntryService.saveCalculation(nextParams);
        setParams((prev) =>
          prev && prev.shipmentId === nextParams.shipmentId
            ? { ...prev, id: saved.id, status: saved.status, boeId: saved.boeId ?? '' }
            : prev,
        );
        if (options.attachment) {
          try {
            await boeService.saveAttachmentBase64(
              saved.id,
              saved.boeId || nextParams.boeId || '',
              options.attachment.docCategory,
              options.attachment.fileName,
              options.attachment.base64Data,
            );
          } catch (attErr) {
            toast.warning(`Calculation saved, but attachment upload failed: ${attErr instanceof Error ? attErr.message : String(attErr)}`);
          }
        }
        setPendingAttachment(null);
        toast.success(`BOE PDF applied and calculation ${wasUpdate ? 'updated' : 'saved'} (${saved.status})`);
        await loadData(nextParams.shipmentId);
      } finally {
        savingRef.current = false;
        setSaving(false);
      }
    } else {
      setPendingAttachment(options.attachment ?? null);
      await loadData(nextParams.shipmentId);
      toast.success('BOE PDF values applied to calculator. Review and click Save to persist.');
    }
  };

  const incotermCode = (params?.incoterm || '').toUpperCase();
  const cifLocked = incotermCode === 'CIF';
  const freightIncluded = Boolean(cifLocked || result?.incotermRule?.freightIncluded);
  const insuranceIncluded = Boolean(cifLocked || result?.incotermRule?.insuranceIncluded);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">BOE Duty Calculation Engine</h1>
          <p className="text-sm text-muted-foreground">
            Statutory 11-Incoterm Valuation (Rule 10), Standard / CEPA / RoDTEP E-Scrip customs duties in INR.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {params && result && (
            <>
              <Button variant="outline" onClick={() => setUploadBoeOpen(true)}>
                <FileUp className="h-4 w-4" />
                Upload BOE PDF
              </Button>
              <Button variant="outline" onClick={() => setOverrideOpen(true)}>
                <Upload className="h-4 w-4" />
                Import Override CSV
              </Button>
              <Button variant="outline" onClick={() => void exportBOEExcel(params, result)}>
                <FileSpreadsheet className="h-4 w-4" />
                Excel (.xlsx)
              </Button>
              <Button variant="outline" onClick={() => void exportBOEPdf(params, result)}>
                <FileDown className="h-4 w-4" />
                ICEGATE PDF
              </Button>
              <Button
                disabled={saving || result.hasBlockingBcdOverride || Boolean(result.hasBlockingRodtepOverrun) || dutyPaidMismatch}
                onClick={() => void handleSave()}
              >
                <Save className="h-4 w-4" />
                {saving ? 'Saving...' : params.id ? 'Update Calculation' : 'Save Calculation'}
              </Button>
            </>
          )}
        </div>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <Calculator className="h-4 w-4 text-primary" />
            Shipment &amp; Valuation Parameters
          </CardTitle>
          <CardDescription>
            Customs Valuation (Determination of Value of Imported Goods) Rules, 2007 under Section 14.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid gap-4 md:grid-cols-3">
            <div className="space-y-1">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="boe-entry-shipment">Shipment *</Label>
                <label className="flex items-center gap-1.5 text-[11px] text-muted-foreground cursor-pointer select-none">
                  <input
                    type="checkbox"
                    className="h-3.5 w-3.5 rounded border-input accent-primary"
                    checked={includeSaved}
                    onChange={(e) => setIncludeSaved(e.target.checked)}
                  />
                  <span>Include Saved / Reconciled</span>
                </label>
              </div>
              <SearchableCombobox
                triggerId="boe-entry-shipment"
                ariaLabel="Shipment"
                value={selectedShipmentId}
                onValueChange={setSelectedShipmentId}
                options={shipmentOptions}
                placeholder={shipments.length === 0 ? 'No pending shipments' : 'Choose shipment'}
                searchPlaceholder="Search shipment invoice, supplier, incoterm..."
                emptyText={shipments.length === 0 ? 'No pending shipments to calculate' : 'No matching shipments.'}
                disabled={shipments.length === 0}
              />
            </div>

            <LinkedBoeSelector
              value={params?.boeId || ''}
              onChange={async (newBoeId) => {
                if (!params) return;
                const next = { ...params, boeId: newBoeId };
                const chosenBoe = displayBoes.find((b) => b.id === newBoeId);
                if (chosenBoe?.beDate && params.invoiceCurrency) {
                  try {
                    const rate = await cbicRatesService.getEffectiveRate(
                      params.invoiceCurrency,
                      chosenBoe.beDate,
                    );
                    if (rate && rate.exchangeRate > 0) {
                      next.exchangeRate = rate.exchangeRate;
                      next.cbicNotificationNumber = rate.notificationNumber;
                      toast.success(
                        `Auto-populated statutory CBIC rate ₹${rate.exchangeRate.toFixed(4)} (${rate.notificationNumber}) for BOE Date ${chosenBoe.beDate}`,
                      );
                    }
                  } catch {
                    // Retain current rate if not found
                  }
                }
                void recompute(next);
              }}
              boes={displayBoes}
              expectedDuty={result?.customsDutyTotal}
              cashDuty={result?.cashCustomsDutyTotal}
              disabled={!params}
            />

            <div className="flex flex-wrap items-end gap-2 pb-1">
              {cifLocked && <Badge variant="warning">CIF Zero-Locked</Badge>}
              {!cifLocked && incotermCode && (
                <Badge variant="outline">Incoterm: {incotermCode}</Badge>
              )}
              {result?.payloadWarning && <Badge variant="destructive">Large Payload (&gt;768 KB)</Badge>}
            </div>
          </div>

          {params && (
            <>
              {/* Core valuation grid */}
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-6">
                <div className="min-w-0 space-y-1">
                  <div className="flex flex-wrap items-center justify-between gap-1">
                    <Label htmlFor="exRate" className="leading-snug">
                      {params.invoiceCurrency?.trim()
                        ? `Exchange Rate (INR per ${params.invoiceCurrency.trim()})`
                        : 'Exchange Rate (INR)'}
                    </Label>
                    <div className="flex flex-wrap items-center gap-1">
                      {params.cbicNotificationNumber && (
                        <Badge
                          variant="outline"
                          className="shrink-0 whitespace-nowrap text-[9px] px-1 py-0 text-primary border-primary/30 font-mono"
                          title={`Statutory CBIC Notification: ${params.cbicNotificationNumber}`}
                        >
                          CBIC Statutory
                        </Badge>
                      )}
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="h-5 shrink-0 whitespace-nowrap px-1 text-[10px] text-muted-foreground hover:text-primary"
                        onClick={() => void syncCbicRate(linkedBoe?.beDate)}
                        title={`Sync CBIC statutory exchange rate${
                          params.invoiceCurrency?.trim() ? ` for ${params.invoiceCurrency.trim()}` : ''
                        } on BOE date (${linkedBoe?.beDate || 'today'})`}
                      >
                        <RefreshCw className="h-3 w-3 mr-0.5" />
                        Sync CBIC
                      </Button>
                    </div>
                  </div>
                  <Input
                    id="exRate"
                    type="number"
                    step="0.0001"
                    min="0.0001"
                    className="font-mono text-sm"
                    value={params.exchangeRate}
                    onChange={(e) =>
                      void recompute({ ...params, exchangeRate: Number.parseFloat(e.target.value) || 0 })
                    }
                  />
                  <div className="flex items-center justify-between text-[10px] text-muted-foreground">
                    {params.cbicNotificationNumber ? (
                      <span className="truncate" title={params.cbicNotificationNumber}>
                        Notif: {params.cbicNotificationNumber}
                      </span>
                    ) : (
                      <span>Manual override / Default rate</span>
                    )}
                    {linkedBoe?.beDate && (
                      <span className="font-mono text-primary/80">BOE: {linkedBoe.beDate}</span>
                    )}
                  </div>
                </div>
                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="freightCost">Freight (INR)</Label>
                    {freightIncluded ? (
                      <span className="text-[10px] text-muted-foreground">(Included)</span>
                    ) : params.airFreightBasis === 'deemed_20' ? (
                      <Badge variant="outline" className="text-[9px] px-1 py-0 text-primary border-primary/30">
                        20% FOB
                      </Badge>
                    ) : result?.freightCappedAt20Pct ? (
                      <Badge variant="warning" className="text-[9px] px-1 py-0">
                        Capped 20%
                      </Badge>
                    ) : null}
                  </div>
                  <Input
                    id="freightCost"
                    type="number"
                    step="0.01"
                    disabled={freightIncluded || params.airFreightBasis === 'deemed_20'}
                    value={
                      params.airFreightBasis === 'deemed_20' && !freightIncluded
                        ? (result?.totalFreight ?? 0)
                        : params.freightCost
                    }
                    onChange={(e) =>
                      void recompute({ ...params, freightCost: Number.parseFloat(e.target.value) || 0 })
                    }
                  />
                  {!freightIncluded &&
                    (params.airFreightBasis === 'actual_capped' || params.airFreightBasis === 'deemed_20') &&
                    result && (
                      <div className="text-[10px] text-muted-foreground font-mono">
                        {result.freightCappedAt20Pct && params.airFreightBasis === 'actual_capped'
                          ? `Capped at 20% FOB: ₹${result.totalFreight.toLocaleString()} (Actual ₹${result.actualFreightInput.toLocaleString()})`
                          : `20% FOB Limit: ₹${(result.maxAirFreight20Pct ?? 0).toLocaleString()}`}
                      </div>
                    )}
                </div>
                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="exwCost">EXW (INR)</Label>
                    {cifLocked && <span className="text-[10px] text-muted-foreground">(Locked)</span>}
                  </div>
                  <Input
                    id="exwCost"
                    type="number"
                    step="0.01"
                    disabled={cifLocked}
                    value={params.exwCost}
                    onChange={(e) => {
                      const val = Number.parseFloat(e.target.value) || 0;
                      void recompute({ ...params, exwCost: val });
                    }}
                  />
                </div>
                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="insuranceRate">Insurance (%)</Label>
                    {insuranceIncluded && <span className="text-[10px] text-muted-foreground">(Included)</span>}
                  </div>
                  <Input
                    id="insuranceRate"
                    type="number"
                    step="0.001"
                    disabled={insuranceIncluded || params.insuranceMode === 'actual'}
                    value={params.insuranceRate}
                    onChange={(e) =>
                      void recompute({
                        ...params,
                        insuranceRate: Number.parseFloat(e.target.value) || 0,
                        insuranceMode: 'rate',
                      })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor="interest" title="Sum of BOE 15.INT + 16.PNLTY + 17.FINE">
                    Interest / Fine / Penalty (INR)
                  </Label>
                  <Input
                    id="interest"
                    type="number"
                    step="0.01"
                    value={params.interest}
                    onChange={(e) =>
                      void recompute({ ...params, interest: Number.parseFloat(e.target.value) || 0 })
                    }
                  />
                </div>
                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="roundOffAdjustment">Round-off (INR)</Label>
                    {hasRoundOffVariance && (
                      <span className="text-[10px] text-amber-600 dark:text-amber-400 font-medium">
                        Diff: {dutyPaidDiff > 0 ? `+₹${dutyPaidDiff}` : `-₹${Math.abs(dutyPaidDiff)}`}
                      </span>
                    )}
                  </div>
                  <Input
                    id="roundOffAdjustment"
                    type="number"
                    step="1"
                    placeholder="±1 to match BOE"
                    value={params.roundOffAdjustment ?? 0}
                    onChange={(e) =>
                      void recompute({
                        ...params,
                        roundOffAdjustment: Number.parseFloat(e.target.value) || 0,
                      })
                    }
                  />
                </div>
              </div>

              {/* Incoterm & Statutory Insurance Rules Bar */}
              <div className="grid gap-4 rounded-lg border border-border/40 bg-muted/20 p-3 md:grid-cols-4">
                <div className="space-y-1">
                  <Label htmlFor="boe-entry-incoterm" className="text-xs font-semibold">Incoterm (Incoterms 2020)</Label>
                  <Select
                    value={params.incoterm || 'CIF'}
                    onValueChange={(val) => void recompute({ ...params, incoterm: val })}
                  >
                    <SelectTrigger id="boe-entry-incoterm" className="h-8 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {INCOTERMS.map((term) => (
                        <SelectItem key={term} value={term} className="text-xs">
                          {term}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <Label className="text-xs font-semibold">Freight Basis (Air Rule 10(2))</Label>
                  <Select
                    value={freightIncluded ? 'included' : params.airFreightBasis || 'actual_uncapped'}
                    disabled={freightIncluded}
                    onValueChange={(val) => {
                      if (val === 'included') return;
                      void recompute({
                        ...params,
                        shipmentMode: val === 'actual_uncapped' ? params.shipmentMode : 'Air',
                        airFreightBasis: val,
                      });
                    }}
                  >
                    <SelectTrigger className="h-8 text-xs" aria-label="Freight Basis">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="included" disabled={!freightIncluded} className="text-xs">
                        Included in Invoice ({params.incoterm})
                      </SelectItem>
                      <SelectItem value="actual_uncapped" className="text-xs">
                        Actual Freight (Sea / Uncapped)
                      </SelectItem>
                      <SelectItem value="actual_capped" className="text-xs">
                        Air — Actual (Capped at 20% FOB)
                      </SelectItem>
                      <SelectItem value="deemed_20" className="text-xs">
                        Air — Not Ascertainable (20% FOB)
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1">
                  <div className="flex items-center justify-between">
                    <Label htmlFor="boe-entry-insurance-basis" className="text-xs font-semibold">Insurance Basis (Rule 10(2))</Label>
                    <button
                      type="button"
                      onClick={() => setOptionEditor({ table: 'insurance_rates', title: 'Manage Insurance Rates' })}
                      className="text-[11px] font-medium text-primary hover:underline"
                    >
                      + Manage Rates
                    </button>
                  </div>
                  <Select
                    value={
                      insuranceIncluded
                        ? 'included'
                        : params.insuranceMode === 'actual'
                        ? 'actual'
                        : String(params.insuranceRate ?? '0.015')
                    }
                    disabled={insuranceIncluded}
                    onValueChange={(val) => {
                      if (val === 'included') {
                        void recompute({ ...params, insuranceMode: 'included', insuranceRate: 0 });
                      } else if (val === 'actual') {
                        void recompute({ ...params, insuranceMode: 'actual' });
                      } else {
                        const numRate = Number.parseFloat(val) || 0.015;
                        void recompute({ ...params, insuranceMode: 'rate', insuranceRate: numRate });
                      }
                    }}
                  >
                    <SelectTrigger
                      id="boe-entry-insurance-basis"
                      aria-label="Insurance Basis (Rule 10(2))"
                      className="h-8 text-xs"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="included" disabled={!insuranceIncluded} className="text-xs">
                        Included in Invoice ({params.incoterm})
                      </SelectItem>
                      {insuranceRateOptions.map((opt) => (
                        <SelectItem key={opt.value} value={opt.value} className="text-xs">
                          {opt.label}
                        </SelectItem>
                      ))}
                      {!insuranceRateOptions.some((opt) => opt.value === String(params.insuranceRate)) &&
                        params.insuranceRate > 0 &&
                        params.insuranceMode !== 'actual' && (
                          <SelectItem value={String(params.insuranceRate)} className="text-xs">
                            {params.insuranceRate}% (Custom Rate)
                          </SelectItem>
                        )}
                      <SelectItem value="actual" className="text-xs">
                        Actual Marine Premium (INR)
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                {params.insuranceMode === 'actual' && !insuranceIncluded ? (
                  <div className="space-y-1">
                    <Label htmlFor="actualInsurance" className="text-xs font-semibold">
                      Actual Policy Premium (INR)
                    </Label>
                    <Input
                      id="actualInsurance"
                      type="number"
                      step="0.01"
                      className="h-8 text-xs"
                      placeholder="e.g. 3500"
                      value={params.actualInsurance || 0}
                      onChange={(e) =>
                        void recompute({
                          ...params,
                          actualInsurance: Number.parseFloat(e.target.value) || 0,
                        })
                      }
                    />
                  </div>
                ) : (
                  <div className="flex items-center pt-5 text-xs text-muted-foreground">
                    <Info className="mr-1.5 h-3.5 w-3.5 shrink-0" />
                    {result?.incotermRule?.description || 'Statutory Customs Valuation Rules apply.'}
                  </div>
                )}
              </div>

              {/* Origin & Rule 10 Additions Section */}
              <div className="rounded-lg border border-border/40 p-3">
                <div
                  className="flex cursor-pointer items-center justify-between"
                  onClick={() => setShowOriginBreakdown((prev) => !prev)}
                >
                  <div className="flex items-center gap-2 text-xs font-semibold">
                    {showOriginBreakdown ? (
                      <ChevronDown className="h-4 w-4" />
                    ) : (
                      <ChevronRight className="h-4 w-4" />
                    )}
                    Origin &amp; Rule 10(1) Additions (Inland Freight, Handling, Packing, Assists)
                  </div>
                  <div className="text-xs text-muted-foreground">
                    Total Origin: INR {(result?.totalOriginCharges ?? params.exwCost).toLocaleString()}
                  </div>
                </div>

                {showOriginBreakdown && (
                  <div className="mt-3 grid gap-3 border-t border-border/30 pt-3 md:grid-cols-5">
                    <div className="space-y-1">
                      <Label htmlFor="originFreight" className="text-[11px]">
                        Origin Inland Freight (INR)
                      </Label>
                      <Input
                        id="originFreight"
                        type="number"
                        step="0.01"
                        className="h-8 text-xs"
                        disabled={cifLocked}
                        value={params.originInlandFreight || 0}
                        onChange={(e) => {
                          const val = Number.parseFloat(e.target.value) || 0;
                          const total =
                            val +
                            (params.exportHandling || 0) +
                            (params.loadingCharges || 0) +
                            (params.packingCharges || 0) +
                            (params.otherRule10Additions || 0);
                          void recompute({ ...params, originInlandFreight: val, exwCost: total });
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="exportHandling" className="text-[11px]">
                        Export Handling (INR)
                      </Label>
                      <Input
                        id="exportHandling"
                        type="number"
                        step="0.01"
                        className="h-8 text-xs"
                        disabled={cifLocked}
                        value={params.exportHandling || 0}
                        onChange={(e) => {
                          const val = Number.parseFloat(e.target.value) || 0;
                          const total =
                            (params.originInlandFreight || 0) +
                            val +
                            (params.loadingCharges || 0) +
                            (params.packingCharges || 0) +
                            (params.otherRule10Additions || 0);
                          void recompute({ ...params, exportHandling: val, exwCost: total });
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="loadingCharges" className="text-[11px]">
                        Loading Charges (INR)
                      </Label>
                      <Input
                        id="loadingCharges"
                        type="number"
                        step="0.01"
                        className="h-8 text-xs"
                        disabled={cifLocked}
                        value={params.loadingCharges || 0}
                        onChange={(e) => {
                          const val = Number.parseFloat(e.target.value) || 0;
                          const total =
                            (params.originInlandFreight || 0) +
                            (params.exportHandling || 0) +
                            val +
                            (params.packingCharges || 0) +
                            (params.otherRule10Additions || 0);
                          void recompute({ ...params, loadingCharges: val, exwCost: total });
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="packingCharges" className="text-[11px]">
                        Packing Charges (INR)
                      </Label>
                      <Input
                        id="packingCharges"
                        type="number"
                        step="0.01"
                        className="h-8 text-xs"
                        disabled={cifLocked}
                        value={params.packingCharges || 0}
                        onChange={(e) => {
                          const val = Number.parseFloat(e.target.value) || 0;
                          const total =
                            (params.originInlandFreight || 0) +
                            (params.exportHandling || 0) +
                            (params.loadingCharges || 0) +
                            val +
                            (params.otherRule10Additions || 0);
                          void recompute({ ...params, packingCharges: val, exwCost: total });
                        }}
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="otherRule10" className="text-[11px]">
                        Other Rule 10 Additions (INR)
                      </Label>
                      <Input
                        id="otherRule10"
                        type="number"
                        step="0.01"
                        className="h-8 text-xs"
                        value={params.otherRule10Additions || 0}
                        onChange={(e) => {
                          const val = Number.parseFloat(e.target.value) || 0;
                          const total =
                            (params.originInlandFreight || 0) +
                            (params.exportHandling || 0) +
                            (params.loadingCharges || 0) +
                            (params.packingCharges || 0) +
                            val;
                          void recompute({ ...params, otherRule10Additions: val, exwCost: total });
                        }}
                      />
                    </div>
                  </div>
                )}
              </div>

              {/* RoDTEP Electronic Scrip Debit Details (scrip ↔ part, F. LICENCE DETAILS CODE RD) */}
              <RoDTEPScripDebitCard params={params} result={result} onChange={(next) => void recompute(next)} />

              {/* CEPA Preferential Eligibility Details (if any CEPA line exists) */}
              {params.lineItems?.some((it) => it.calculationMethod === 'CEPA') && (
                <div className="rounded-lg border border-blue-500/30 bg-blue-500/5 p-3">
                  <div className="flex items-center justify-between pb-2">
                    <div className="flex items-center gap-1.5 text-xs font-semibold text-blue-400">
                      <ShieldCheck className="h-4 w-4" />
                      CEPA Preferential Duty Eligibility &amp; Certificate of Origin
                    </div>
                    {params.certificateOfOriginNo ? (
                      <Badge variant="outline" className="border-emerald-500 text-emerald-400">
                        CEPA Documented &amp; Eligible
                      </Badge>
                    ) : (
                      <Badge variant="warning">COO Number Required</Badge>
                    )}
                  </div>
                  <div className="grid gap-3 md:grid-cols-3">
                    <div className="space-y-1">
                      <Label htmlFor="boe-entry-trade-agreement" className="text-[11px]">Trade Agreement</Label>
                      <Select
                        value={params.tradeAgreement || TRADE_AGREEMENTS[0]}
                        onValueChange={(val) => void recompute({ ...params, tradeAgreement: val })}
                      >
                        <SelectTrigger id="boe-entry-trade-agreement" className="h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {TRADE_AGREEMENTS.map((ta) => (
                            <SelectItem key={ta} value={ta} className="text-xs">
                              {ta}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="cooNo" className="text-[11px]">
                        Certificate of Origin (COO) Number *
                      </Label>
                      <Input
                        id="cooNo"
                        className="h-8 text-xs"
                        placeholder="e.g. 260827-01-COO-JPN"
                        value={params.certificateOfOriginNo || ''}
                        onChange={(e) => void recompute({ ...params, certificateOfOriginNo: e.target.value })}
                      />
                    </div>
                    <div className="space-y-1">
                      <Label htmlFor="cooDate" className="text-[11px]">
                        COO Issuance Date
                      </Label>
                      <Input
                        id="cooDate"
                        type="date"
                        className="h-8 text-xs"
                        value={params.certificateOfOriginDate || ''}
                        onChange={(e) =>
                          void recompute({ ...params, certificateOfOriginDate: e.target.value })
                        }
                      />
                    </div>
                  </div>
                </div>
              )}
            </>
          )}

          {result?.hasBlockingBcdOverride && (
            <div className="flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-xs text-destructive">
              <AlertTriangle className="h-4 w-4 shrink-0" />
              Save blocked: One or more line items have BOE BCD rate higher than Item Master Actual BCD rate.
            </div>
          )}

          {result?.hasBlockingRodtepOverrun && (
            <div className="flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-xs text-destructive">
              <AlertTriangle className="h-4 w-4 shrink-0" />
              Save blocked: RoDTEP scrip debits exceed a part&apos;s Gross BCD, reference an unknown part, or exceed a
              scrip&apos;s available balance. See RoDTEP Electronic Scrip Debit Details.
            </div>
          )}

          {hasRoundOffVariance && linkedBoe && result && (
            <div className="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 rounded-md border border-amber-300 bg-amber-50/80 px-3 py-2.5 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
              <div className="flex items-center gap-2">
                <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
                <span>
                  <strong>Round-off difference:</strong> Linked BOE duty paid (INR {Math.round(linkedBoe.dutyPaid).toLocaleString()}) differs by {dutyPaidDiff > 0 ? `+₹${dutyPaidDiff}` : `-₹${Math.abs(dutyPaidDiff)}`} from computed Customs Duty (INR {Math.round(targetDuty).toLocaleString()}) due to Customs Act Sec. 154 rounding.
                </span>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 text-xs bg-amber-100 hover:bg-amber-200 border-amber-400 text-amber-900 dark:bg-amber-900/60 dark:text-amber-100 dark:border-amber-700 shrink-0 font-medium"
                onClick={() => void handleAutoAdjustRoundOff()}
              >
                <Wand2 className="h-3.5 w-3.5 mr-1" />
                Auto-Adjust ({dutyPaidDiff > 0 ? `+₹${dutyPaidDiff}` : `-₹${Math.abs(dutyPaidDiff)}`}) to Match Duty Paid
              </Button>
            </div>
          )}

          {dutyPaidMismatch && linkedBoe && result && (
            <div className="flex items-center gap-2 rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-xs text-destructive">
              <AlertTriangle className="h-4 w-4 shrink-0" />
              Save blocked: Linked BOE duty paid (INR {Math.round(linkedBoe.dutyPaid).toLocaleString()}) does
              not match computed Customs Duty Total (INR {Math.round(result.customsDutyTotal).toLocaleString()}).
            </div>
          )}

          {linkedBoe && result && !dutyPaidMismatch && !hasRoundOffVariance && Math.round(linkedBoe.dutyPaid) === Math.round(targetDuty) && (
            <div className="flex items-center gap-2 rounded-md border border-emerald-300 bg-emerald-50/70 px-3 py-1.5 text-xs text-emerald-900 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-200">
              <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
              <span>
                <strong>100% Reconciled:</strong> Computed Customs Duty matches Linked ICEGATE BOE duty paid (INR {Math.round(linkedBoe.dutyPaid).toLocaleString()}) exactly.
              </span>
            </div>
          )}
        </CardContent>
      </Card>

      {result && params && (
        <>
          <div className="grid gap-4 md:grid-cols-5">
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>Assessable Value (INR)</CardDescription>
                <CardTitle className="text-xl">
                  {result.totalAssessableValue.toLocaleString(undefined, {
                    minimumFractionDigits: 1,
                    maximumFractionDigits: 1,
                  })}
                </CardTitle>
              </CardHeader>
            </Card>
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>BCD Total (INR)</CardDescription>
                <CardTitle className="text-xl">
                  {result.bcdTotal.toLocaleString(undefined, {
                    minimumFractionDigits: 0,
                    maximumFractionDigits: 0,
                  })}
                </CardTitle>
              </CardHeader>
            </Card>
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>SWS Total (INR)</CardDescription>
                <CardTitle className="text-xl">
                  {result.swsTotal.toLocaleString(undefined, {
                    minimumFractionDigits: 0,
                    maximumFractionDigits: 0,
                  })}
                </CardTitle>
              </CardHeader>
            </Card>
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>IGST Total (INR)</CardDescription>
                <CardTitle className="text-xl">
                  {result.igstTotal.toLocaleString(undefined, {
                    minimumFractionDigits: 0,
                    maximumFractionDigits: 0,
                  })}
                </CardTitle>
              </CardHeader>
            </Card>
            <Card className="border-primary/40">
              <CardHeader className="pb-2">
                <CardDescription>Customs Duty Grand Total</CardDescription>
                <CardTitle className="text-xl text-primary">
                  INR{' '}
                  {result.customsDutyTotal.toLocaleString(undefined, {
                    minimumFractionDigits: 0,
                    maximumFractionDigits: 0,
                  })}
                </CardTitle>
                {Boolean(result.roundOffAdjustment) && (
                  <div className="text-[10px] text-muted-foreground font-mono">
                    Round-off:{' '}
                    {(result.roundOffAdjustment || 0) > 0
                      ? `+₹${result.roundOffAdjustment}`
                      : `-₹${Math.abs(result.roundOffAdjustment || 0)}`}
                  </div>
                )}
              </CardHeader>
            </Card>
          </div>

          {(result.rodtepScripUtilized ?? 0) > 0 && (
            <div className="grid gap-4 md:grid-cols-2">
              <Card className="border-emerald-500/40 bg-emerald-500/5">
                <CardHeader className="pb-2">
                  <CardDescription className="text-emerald-400">
                    RoDTEP Electronic Scrip Debited (from BCD)
                  </CardDescription>
                  <CardTitle className="text-xl text-emerald-400">
                    - INR{' '}
                    {(result.rodtepScripUtilized ?? 0).toLocaleString(undefined, {
                      minimumFractionDigits: 0,
                      maximumFractionDigits: 0,
                    })}
                  </CardTitle>
                </CardHeader>
              </Card>
              <Card className="border-primary/60 bg-primary/5">
                <CardHeader className="pb-2">
                  <CardDescription>Net Cash Challan Payable (Duty Paid)</CardDescription>
                  <CardTitle className="text-xl text-primary">
                    INR{' '}
                    {(result.cashCustomsDutyTotal ?? result.customsDutyTotal).toLocaleString(undefined, {
                      minimumFractionDigits: 0,
                      maximumFractionDigits: 0,
                    })}
                  </CardTitle>
                </CardHeader>
              </Card>
            </div>
          )}

          <Card>
            <CardHeader className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 pb-3">
              <div>
                <CardTitle className="text-base flex items-center gap-2">
                  <span>Line-by-Line Duty Breakdown ({result.items?.length ?? 0})</span>
                  {itemSearch.trim() && (
                    <Badge variant="secondary" className="font-normal text-xs">
                      {filteredLineItems.length} matching
                    </Badge>
                  )}
                </CardTitle>
                <CardDescription>
                  Customs tariff assessable valuation, BCD/SWS overrides, and item duty calculations.
                </CardDescription>
              </div>
              <div className="flex items-center gap-2">
                <div className="relative w-full sm:w-72">
                  <Search className="absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
                  <Input
                    className="pl-8 pr-8 h-9 text-xs"
                    placeholder="Search part no or description..."
                    value={itemSearch}
                    onChange={(e) => setItemSearch(e.target.value)}
                    aria-label="Search line items by part no or description"
                  />
                  {itemSearch && (
                    <button
                      type="button"
                      onClick={() => setItemSearch('')}
                      className="absolute top-2.5 right-2.5 text-muted-foreground hover:text-foreground focus:outline-none"
                      title="Clear search"
                      aria-label="Clear search"
                    >
                      <X className="h-4 w-4" />
                    </button>
                  )}
                </div>
              </div>
            </CardHeader>
            <CardContent>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Part No</TableHead>
                    <TableHead>Method</TableHead>
                    <TableHead>Forex</TableHead>
                    <TableHead>Assessable (INR)</TableHead>
                    <TableHead>BOE BCD %</TableHead>
                    <TableHead>BOE SWS %</TableHead>
                    <TableHead>IGST % (Readonly)</TableHead>
                    <TableHead>BCD / SWS / IGST (INR)</TableHead>
                    <TableHead className="text-right">Line Duty (INR)</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredLineItems.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={9} className="h-28 text-center text-muted-foreground">
                        {itemSearch.trim() ? (
                          <div className="flex flex-col items-center justify-center gap-1">
                            <p>No line items matching &ldquo;{itemSearch.trim()}&rdquo;</p>
                            <Button
                              variant="ghost"
                              size="sm"
                              className="text-xs h-7 text-primary"
                              onClick={() => setItemSearch('')}
                            >
                              Clear filter
                            </Button>
                          </div>
                        ) : (
                          'No line items found.'
                        )}
                      </TableCell>
                    </TableRow>
                  ) : (
                    filteredLineItems.map(({ item: ln, originalIndex }) => (
                      <TableRow key={ln.itemId || `${ln.partNumber}-${originalIndex}`}>
                        <TableCell>
                          <div className="font-mono text-xs font-semibold">{ln.partNumber}</div>
                          <div className="text-xs text-muted-foreground">{ln.description}</div>
                        </TableCell>
                        <TableCell className="w-36">
                          <Select
                            value={ln.calculationMethod}
                            onValueChange={(method) => {
                              const updated = (params.lineItems ?? []).map((it, i) =>
                                i === originalIndex ? { ...it, calculationMethod: method } : it,
                              );
                              void recompute({ ...params, lineItems: updated });
                            }}
                          >
                            <SelectTrigger aria-label={`Duty calculation method for ${ln.partNumber || `line ${originalIndex + 1}`}`}>
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="Standard">Standard</SelectItem>
                              <SelectItem value="CEPA">CEPA</SelectItem>
                              <SelectItem value="Rodtep">Rodtep</SelectItem>
                            </SelectContent>
                          </Select>
                        </TableCell>
                        <TableCell className="font-mono text-xs">{ln.itemForexValue.toFixed(2)}</TableCell>
                        <TableCell className="font-mono text-xs">{ln.assessableValue.toFixed(1)}</TableCell>
                        <TableCell className="w-28">
                          <Input
                            type="number"
                            step="0.01"
                            value={params.lineItems?.[originalIndex]?.boeBcdRate ?? ln.boeBcdRate}
                            onChange={(e) => {
                              const rate = Number.parseFloat(e.target.value) || 0;
                              const updated = (params.lineItems ?? []).map((it, i) =>
                                i === originalIndex ? { ...it, boeBcdRate: rate } : it,
                              );
                              void recompute({ ...params, lineItems: updated });
                            }}
                          />
                          {ln.bcdDiscrepancy && (
                            <Badge variant="destructive" className="mt-1">
                              Actual {ln.actualBcdRate}%
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell className="w-24">
                          <Input
                            type="number"
                            step="0.01"
                            value={params.lineItems?.[originalIndex]?.boeSwsRate ?? ln.boeSwsRate}
                            onChange={(e) => {
                              const rate = Number.parseFloat(e.target.value) || 0;
                              const updated = (params.lineItems ?? []).map((it, i) =>
                                i === originalIndex ? { ...it, boeSwsRate: rate } : it,
                              );
                              void recompute({ ...params, lineItems: updated });
                            }}
                          />
                        </TableCell>
                        <TableCell className="font-mono text-xs">{ln.boeIgstRate}%</TableCell>
                        <TableCell className="font-mono text-xs">
                          {ln.bcdValue.toFixed(1)} / {ln.swsValue.toFixed(1)} / {ln.igstValue.toFixed(1)}
                          {(ln.rodtepUtilized ?? 0) > 0 && (
                            <div className={`text-[10px] ${ln.rodtepDebitDiscrepancy ? 'text-destructive' : 'text-emerald-400'}`}>
                              Scrip: -{ln.rodtepUtilized.toFixed(2)}
                            </div>
                          )}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs font-semibold">
                          {ln.totalLineDuty.toFixed(1)}
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </CardContent>
          </Card>
        </>
      )}

      <Dialog open={overrideOpen} onOpenChange={setOverrideOpen}>
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Upload className="h-5 w-5 text-primary" />
              Import BOE Rate Override CSV / Excel Paste
            </DialogTitle>
            <DialogDescription>
              Paste tab-separated data copied directly from Excel, or comma-separated CSV. Headers are optional: [partNo, calculationMethod, boeBcdRate, boeSwsRate, boeIgstRate].
            </DialogDescription>
          </DialogHeader>

          <input
            ref={overrideFileInputRef}
            type="file"
            accept=".csv,.tsv,.txt"
            aria-label="Upload BOE rate override CSV or TSV file"
            className="hidden"
            onChange={handleOverrideFileChange}
          />

          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="text-muted-foreground">
              Columns: Part Number | Method | BCD % | SWS % | IGST %
            </span>
            <div className="flex items-center gap-1.5">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 text-xs gap-1"
                onClick={handleCopyOverrideTemplate}
                title="Copy TSV template pre-filled with this shipment's line items"
              >
                <Copy className="h-3.5 w-3.5" />
                Copy Template
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 text-xs gap-1"
                onClick={handleDownloadOverrideTemplate}
                title="Download CSV template"
              >
                <Download className="h-3.5 w-3.5" />
                Template CSV
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 text-xs gap-1"
                onClick={() => overrideFileInputRef.current?.click()}
                title="Upload CSV or TSV file"
              >
                <FileUp className="h-3.5 w-3.5" />
                Upload File
              </Button>
            </div>
          </div>

          <Textarea
            rows={8}
            aria-label="BOE rate override CSV or tab-separated data"
            className="font-mono text-xs"
            placeholder={
              '56132711\tStandard\t15\t10\t18\n56277372\tStandard\t7.5\t10\t18\n\nOr with headers:\npartNo,calculationMethod,boeBcdRate,boeSwsRate,boeIgstRate\n56132711,Standard,15,10,18'
            }
            value={overrideCsv}
            onChange={(e) => setOverrideCsv(e.target.value)}
          />

          <DialogFooter className="flex items-center justify-between sm:justify-between">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="text-xs"
              onClick={() => setOverrideCsv('')}
              disabled={!overrideCsv}
            >
              Clear
            </Button>
            <div className="flex gap-2">
              <Button variant="outline" onClick={() => setOverrideOpen(false)}>
                Cancel
              </Button>
              <Button onClick={() => void handleApplyOverride()}>Apply Overrides</Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {params && (
        <UploadBoeDialog
          open={uploadBoeOpen}
          onOpenChange={setUploadBoeOpen}
          params={params}
          onApply={handleApplyUploadedBoe}
        />
      )}

      {optionEditor && (
        <QuickOptionDialog
          open={Boolean(optionEditor)}
          onOpenChange={(o) => !o && setOptionEditor(null)}
          table={optionEditor.table}
          title={optionEditor.title}
          options={insuranceRateOptions}
          onUpdated={loadInsuranceRates}
        />
      )}
    </div>
  );
}
