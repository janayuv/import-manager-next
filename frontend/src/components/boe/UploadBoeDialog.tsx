import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  FileText,
  FileUp,
  Loader2,
  Sparkles,
  Upload,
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
import { prepareDocumentForAI } from '@/lib/document-ai';
import { formatCurrencyAmount } from '@/lib/format';
import {
  applyRodtepMethodToLines,
  mapLicenceDebitsToEntries,
  totalRodtepDebit,
} from '@/lib/boe-rodtep';
import { rodtepService } from '@/services/rodtep-service';
import type { RoDTEPScrip } from '@/types/rodtep';
import {
  boeEntryService,
  boeService,
  type BOECalcParams,
  type BOECalculationItemInput,
  type ParsedBOEDocument,
  type ParsedBOEInvoiceSection,
  type ParsedBOEItem,
} from '@/services/boe-service';

export interface UploadBoeDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  params: BOECalcParams;
  onApply: (nextParams: BOECalcParams, options: { saveImmediately: boolean; attachment?: { fileName: string; base64Data: string; docCategory: string } }) => Promise<void>;
}

interface MatchedItemPreview {
  calcIndex: number;
  calcItem: BOECalculationItemInput;
  parsedItem: ParsedBOEItem | null;
  matchType: 'exact' | 'desc' | 'positional' | 'unmatched';
}

function cleanAlnum(raw: string): string {
  return (raw || '').toUpperCase().replace(/[^A-Z0-9]/g, '');
}

function readFileAsBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result ?? ''));
    reader.onerror = () => reject(new Error('Failed to read file for attachment'));
    reader.readAsDataURL(file);
  });
}

function matchBoeItemsToCalc(
  calcItems: BOECalculationItemInput[],
  parsedItems: ParsedBOEItem[],
): MatchedItemPreview[] {
  const usedParsed = new Set<number>();

  // Pass 1: exact / alphanumeric part number match
  const matched: (ParsedBOEItem | null)[] = calcItems.map(() => null);
  const matchTypes: MatchedItemPreview['matchType'][] = calcItems.map(() => 'unmatched');

  calcItems.forEach((ci, cIdx) => {
    const targetClean = cleanAlnum(ci.partNumber);
    if (!targetClean) return;
    const foundIdx = parsedItems.findIndex((pi, pIdx) => {
      if (usedParsed.has(pIdx)) return false;
      const pClean = cleanAlnum(pi.partNumber);
      const dClean = cleanAlnum(pi.description);
      return (pClean && pClean === targetClean) || (dClean && dClean.includes(targetClean));
    });
    if (foundIdx >= 0) {
      usedParsed.add(foundIdx);
      matched[cIdx] = parsedItems[foundIdx] ?? null;
      matchTypes[cIdx] =
        cleanAlnum(parsedItems[foundIdx]?.partNumber ?? '') === targetClean ? 'exact' : 'desc';
    }
  });

  // Pass 1b: allow container-split / consolidated rows with matching part numbers to share parsed BOE item rates
  calcItems.forEach((ci, cIdx) => {
    if (matched[cIdx] !== null) return;
    const targetClean = cleanAlnum(ci.partNumber);
    if (!targetClean) return;
    const foundIdx = parsedItems.findIndex((pi) => {
      const pClean = cleanAlnum(pi.partNumber);
      const dClean = cleanAlnum(pi.description);
      return (pClean && pClean === targetClean) || (dClean && dClean.includes(targetClean));
    });
    if (foundIdx >= 0) {
      usedParsed.add(foundIdx);
      matched[cIdx] = parsedItems[foundIdx] ?? null;
      matchTypes[cIdx] =
        cleanAlnum(parsedItems[foundIdx]?.partNumber ?? '') === targetClean ? 'exact' : 'desc';
    }
  });

  // Pass 2: positional fallback for any remaining unmatched items when counts match
  const unmatchedCalcIndices = matched
    .map((m, idx) => (m === null ? idx : -1))
    .filter((idx) => idx >= 0);
  const unusedParsedIndices = parsedItems
    .map((_, idx) => (!usedParsed.has(idx) ? idx : -1))
    .filter((idx) => idx >= 0);

  if (unmatchedCalcIndices.length > 0 && unmatchedCalcIndices.length === unusedParsedIndices.length) {
    unmatchedCalcIndices.forEach((cIdx, pos) => {
      const pIdx = unusedParsedIndices[pos]!;
      matched[cIdx] = parsedItems[pIdx] ?? null;
      matchTypes[cIdx] = 'positional';
      usedParsed.add(pIdx);
    });
  }

  return calcItems.map((ci, idx) => ({
    calcIndex: idx,
    calcItem: ci,
    parsedItem: matched[idx] ?? null,
    matchType: matchTypes[idx] ?? 'unmatched',
  }));
}

function selectBestInvoiceIndex(
  invoices: ParsedBOEInvoiceSection[],
  params: BOECalcParams,
): number {
  if (invoices.length <= 1) return 0;
  const targetInvNo = (params.invoiceNumber || '').trim().toUpperCase();
  const targetCurr = (params.invoiceCurrency || '').trim().toUpperCase();

  if (targetInvNo) {
    const byNo = invoices.findIndex(
      (inv) => (inv.invoiceNumber || '').trim().toUpperCase() === targetInvNo,
    );
    if (byNo >= 0) return byNo;
  }
  if (targetCurr) {
    const byCurr = invoices.findIndex(
      (inv) => (inv.currency || '').trim().toUpperCase() === targetCurr,
    );
    if (byCurr >= 0) return byCurr;
  }
  return 0;
}

export function UploadBoeDialog({ open, onOpenChange, params, onApply }: UploadBoeDialogProps) {
  const fileInputRef = React.useRef<HTMLInputElement | null>(null);
  const [parsing, setParsing] = React.useState(false);
  const [applying, setApplying] = React.useState(false);
  const [fileName, setFileName] = React.useState('');
  const [fileBase64, setFileBase64] = React.useState('');
  const [parsedDoc, setParsedDoc] = React.useState<ParsedBOEDocument | null>(null);
  const [selectedInvoiceIdx, setSelectedInvoiceIdx] = React.useState(0);
  const [syncRegistry, setSyncRegistry] = React.useState(true);
  const [saveAttachment, setSaveAttachment] = React.useState(true);
  const [scrips, setScrips] = React.useState<RoDTEPScrip[]>([]);
  const [availableByScripId, setAvailableByScripId] = React.useState<Map<string, number> | undefined>(undefined);

  React.useEffect(() => {
    if (!open) {
      setScrips([]);
      setAvailableByScripId(undefined);
      setParsing(false);
      setApplying(false);
      setFileName('');
      setFileBase64('');
      setParsedDoc(null);
      setSelectedInvoiceIdx(0);
      setSyncRegistry(true);
      setSaveAttachment(true);
    }
  }, [open]);

  const selectedInvoice = React.useMemo(() => {
    if (!parsedDoc?.invoices?.length) return null;
    return parsedDoc.invoices[selectedInvoiceIdx] ?? parsedDoc.invoices[0] ?? null;
  }, [parsedDoc, selectedInvoiceIdx]);

  const itemMatches = React.useMemo(() => {
    return matchBoeItemsToCalc(params.lineItems ?? [], selectedInvoice?.items ?? []);
  }, [params.lineItems, selectedInvoice]);

  const matchedCount = itemMatches.filter((m) => m.parsedItem !== null).length;
  const isMultiInvoiceBoe = (parsedDoc?.invoices?.length ?? 0) > 1;

  // RoDTEP scrip debits from F. LICENCE DETAILS (CODE RD), matched to the RoDTEP Scrips master.
  const hasLicenceDebits = (parsedDoc?.rodtepDebits?.length ?? 0) > 0;
  React.useEffect(() => {
    if (!open || !hasLicenceDebits) return;
    let cancelled = false;
    rodtepService
      .listScrips('ALL', 'ALL', '')
      .then((list) => {
        if (!cancelled) setScrips(list);
      })
      .catch(() => {
        if (!cancelled) setScrips([]);
      });
    return () => {
      cancelled = true;
    };
  }, [open, hasLicenceDebits]);

  const licenceItemMatches = React.useMemo(
    () =>
      itemMatches
        .filter((m) => m.parsedItem)
        .map((m) => ({
          invoiceSrNo: m.parsedItem!.invoiceSrNo || selectedInvoice?.invoiceSrNo || 0,
          itemSrNo: m.parsedItem!.itemSrNo,
          lineItem: m.calcItem,
        })),
    [itemMatches, selectedInvoice],
  );
  const licenceInvoiceSrNo = isMultiInvoiceBoe ? (selectedInvoice?.invoiceSrNo ?? null) : null;
  const baseLicenceMapping = React.useMemo(
    () =>
      mapLicenceDebitsToEntries({
        debits: parsedDoc?.rodtepDebits ?? [],
        invoiceSrNo: licenceInvoiceSrNo,
        itemMatches: licenceItemMatches,
        scrips,
      }),
    [parsedDoc, licenceInvoiceSrNo, licenceItemMatches, scrips],
  );

  // Edit-safe balances: ask the server, so re-uploading a saved BOE counts its own existing holds.
  React.useEffect(() => {
    if (!open || baseLicenceMapping.entries.length === 0 || !params.boeId) {
      setAvailableByScripId(undefined);
      return;
    }
    let cancelled = false;
    boeEntryService
      .previewCalculation({ ...params, rodtepEntries: baseLicenceMapping.entries })
      .then((res) => {
        if (cancelled) return;
        setAvailableByScripId(new Map((res.rodtepScripChecks ?? []).map((c) => [c.scripId, c.availableInr])));
      })
      .catch(() => {
        if (!cancelled) setAvailableByScripId(undefined);
      });
    return () => {
      cancelled = true;
    };
  }, [open, baseLicenceMapping, params]);

  const licenceMapping = React.useMemo(
    () =>
      availableByScripId
        ? mapLicenceDebitsToEntries({
            debits: parsedDoc?.rodtepDebits ?? [],
            invoiceSrNo: licenceInvoiceSrNo,
            itemMatches: licenceItemMatches,
            scrips,
            availableByScripId,
          })
        : baseLicenceMapping,
    [availableByScripId, baseLicenceMapping, parsedDoc, licenceInvoiceSrNo, licenceItemMatches, scrips],
  );

  const handleFileSelected = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;

    setParsing(true);
    setFileName(file.name);
    setParsedDoc(null);

    try {
      const [prepared, base64] = await Promise.all([
        prepareDocumentForAI(file, { sortByLayout: true }),
        readFileAsBase64(file),
      ]);
      setFileBase64(base64);

      const doc = await boeEntryService.parseBOEDocument(
        prepared.text,
        prepared.imageDataUrls,
      );
      setParsedDoc(doc);
      const bestIdx = selectBestInvoiceIndex(doc.invoices ?? [], params);
      setSelectedInvoiceIdx(bestIdx);
      setSyncRegistry(Boolean(doc.beNumber && doc.beDate && (doc.invoices?.length ?? 0) <= 1));
      toast.success(
        `Parsed BOE ${doc.beNumber || file.name} (${doc.invoices?.length ?? 0} invoice section${(doc.invoices?.length ?? 0) === 1 ? '' : 's'})`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
      setFileName('');
      setFileBase64('');
    } finally {
      setParsing(false);
    }
  };

  const buildUpdatedParams = async (): Promise<{
    nextParams: BOECalcParams;
    attachment?: { fileName: string; base64Data: string; docCategory: string };
  }> => {
    if (!parsedDoc) {
      throw new Error('No parsed BOE document loaded');
    }

    const next: BOECalcParams = {
      ...params,
      lineItems: (params.lineItems ?? []).map((it) => ({ ...it })),
    };

    if (selectedInvoice) {
      if (selectedInvoice.exchangeRate > 0) {
        next.exchangeRate = selectedInvoice.exchangeRate;
        next.cbicNotificationNumber = '';
      } else if (
        params.invoiceCurrency &&
        parsedDoc.exchangeRates?.[params.invoiceCurrency.toUpperCase()]
      ) {
        next.exchangeRate = parsedDoc.exchangeRates[params.invoiceCurrency.toUpperCase()]!;
        next.cbicNotificationNumber = '';
      }

      if (selectedInvoice.incoterm) {
        next.incoterm = selectedInvoice.incoterm;
      }
      if (selectedInvoice.freightCostInr > 0) {
        next.freightCost = selectedInvoice.freightCostInr;
      }
      if (selectedInvoice.miscChargesInr > 0) {
        next.otherRule10Additions = selectedInvoice.miscChargesInr;
        next.exwCost =
          (next.originInlandFreight || 0) +
          (next.exportHandling || 0) +
          (next.loadingCharges || 0) +
          (next.packingCharges || 0) +
          selectedInvoice.miscChargesInr;
      }
      if (selectedInvoice.insuranceRate > 0) {
        next.insuranceMode = 'rate';
        next.insuranceRate = selectedInvoice.insuranceRate;
      } else if (selectedInvoice.actualInsuranceInr > 0) {
        next.insuranceMode = 'actual';
        next.actualInsurance = selectedInvoice.actualInsuranceInr;
      }

      if (selectedInvoice.tradeAgreement) {
        next.tradeAgreement = selectedInvoice.tradeAgreement;
      }
      if (selectedInvoice.certificateOfOriginNo) {
        next.certificateOfOriginNo = selectedInvoice.certificateOfOriginNo;
      }
      if (selectedInvoice.certificateOfOriginDate) {
        next.certificateOfOriginDate = selectedInvoice.certificateOfOriginDate;
      }
    }

    const totalExtras =
      (parsedDoc.interestInr || 0) + (parsedDoc.penaltyInr || 0) + (parsedDoc.fineInr || 0);
    if (totalExtras >= 0 && !isMultiInvoiceBoe) {
      next.interest = totalExtras;
    }
    if (parsedDoc.shipmentMode) {
      next.shipmentMode = parsedDoc.shipmentMode;
      if (parsedDoc.shipmentMode.toLowerCase() === 'air' && !next.airFreightBasis) {
        next.airFreightBasis = 'actual_capped';
      }
    }

    for (const m of itemMatches) {
      if (!m.parsedItem) continue;
      const target = next.lineItems[m.calcIndex];
      if (!target) continue;
      if (m.parsedItem.calculationMethod) {
        target.calculationMethod = m.parsedItem.calculationMethod;
      }
      target.boeBcdRate = m.parsedItem.bcdRate;
      target.boeSwsRate = m.parsedItem.swsRate;
      if (m.parsedItem.igstRate > 0) {
        target.boeIgstRate = m.parsedItem.igstRate;
      }
    }

    if (licenceMapping.rows.length > 0) {
      next.rodtepEntries = licenceMapping.entries;
      next.rodtepScripBalance = totalRodtepDebit(licenceMapping.entries);
      next.lineItems = applyRodtepMethodToLines(next.lineItems, licenceMapping.entries);
      if (licenceMapping.missingScrips.length > 0 || licenceMapping.unmatchedItems.length > 0) {
        toast.warning(
          `RoDTEP: ${licenceMapping.rows.length - licenceMapping.entries.length} licence row(s) omitted` +
            (licenceMapping.missingScrips.length > 0
              ? ` — not in RoDTEP Scrips master: ${licenceMapping.missingScrips.join(', ')}`
              : '') +
            (licenceMapping.unmatchedItems.length > 0
              ? ` — unmatched BOE items: ${licenceMapping.unmatchedItems.join(', ')}`
              : ''),
        );
      }
    }

    if (syncRegistry && parsedDoc.beNumber && parsedDoc.beDate) {
      const effectiveDutyPaid =
        parsedDoc.dutyPaid > 0 && parsedDoc.totalAmountInr > parsedDoc.dutyPaid
          ? parsedDoc.totalAmountInr
          : parsedDoc.dutyPaid;
      const effectiveDutyAmount =
        parsedDoc.totalAmountInr > 0 ? parsedDoc.totalAmountInr : parsedDoc.totalDuty;
      const hasFinalSignals = Boolean(parsedDoc.oocDate || effectiveDutyPaid > 0 || (parsedDoc.beStatus || '').includes('OOC'));
      const savedBoe = await boeService.upsertFromParsedBOE(
        {
          beNumber: parsedDoc.beNumber,
          beDate: parsedDoc.beDate,
          location: parsedDoc.location || 'INMAA1',
          totalAssessmentValue: isMultiInvoiceBoe && selectedInvoice
            ? selectedInvoice.assessableValueInr
            : parsedDoc.totalAssessableValue,
          dutyAmount: effectiveDutyAmount,
          paymentDate: parsedDoc.paymentDate,
          dutyPaid: effectiveDutyPaid,
          challanNumber: parsedDoc.challanNumber,
          refId: '',
          transactionId: '',
          boeStage: hasFinalSignals ? 'FINAL_COPY' : 'FIRST_COPY',
          firstCopyDate: !hasFinalSignals ? parsedDoc.beDate : '',
          finalCopyDate: hasFinalSignals ? (parsedDoc.oocDate || parsedDoc.beDate) : '',
          oocDate: parsedDoc.oocDate,
        },
        params.shipmentId,
      );
      next.boeId = savedBoe.id;
    }

    const docCategory =
      parsedDoc.oocDate || (parsedDoc.beStatus || '').includes('OOC') || (parsedDoc.beStatus || '').includes('FINAL')
        ? 'FINAL_COPY'
        : 'FIRST_COPY';

    return {
      nextParams: next,
      attachment:
        saveAttachment && fileBase64 && fileName
          ? { fileName, base64Data: fileBase64, docCategory }
          : undefined,
    };
  };

  const handleConfirm = async (saveImmediately: boolean) => {
    setApplying(true);
    try {
      const { nextParams, attachment } = await buildUpdatedParams();
      await onApply(nextParams, { saveImmediately, attachment });
      onOpenChange(false);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setApplying(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl max-h-[90vh] flex flex-col">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <FileUp className="h-5 w-5 text-primary" />
            Upload BOE PDF &amp; Update Calculation
          </DialogTitle>
          <DialogDescription>
            Upload an Indian Customs ICEGATE Bill of Entry PDF (or scanned image) to extract exchange rate, freight, misc charges, insurance, CEPA/COO, Part III item duty rates, and F. LICENCE DETAILS RoDTEP scrip debits.
          </DialogDescription>
        </DialogHeader>

        <input
          ref={fileInputRef}
          type="file"
          accept=".pdf,image/png,image/jpeg,image/webp"
          aria-label="Upload BOE PDF or image file"
          className="hidden"
          onChange={(e) => void handleFileSelected(e)}
        />

        <div className="flex-1 overflow-y-auto space-y-4 pr-1">
          {/* File Drop / Pick Area */}
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-dashed border-border bg-muted/20 p-4">
            <div className="flex items-center gap-3 min-w-0">
              <div className="rounded-md bg-primary/10 p-2 text-primary">
                <FileText className="h-5 w-5" />
              </div>
              <div className="min-w-0">
                <div className="text-sm font-medium truncate">
                  {fileName || 'Select ICEGATE Bill of Entry PDF or image'}
                </div>
                <div className="text-xs text-muted-foreground">
                  Supports digital ICEGATE PDFs (offline parser) &amp; scanned PDFs/images (AI fallback).
                </div>
              </div>
            </div>
            <Button
              type="button"
              variant="outline"
              disabled={parsing || applying}
              onClick={() => fileInputRef.current?.click()}
            >
              {parsing ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  Parsing BOE...
                </>
              ) : (
                <>
                  <Upload className="h-4 w-4" />
                  {parsedDoc ? 'Choose Different File' : 'Select BOE PDF'}
                </>
              )}
            </Button>
          </div>

          {parsedDoc && (
            <>
              {/* Parsed Summary Header */}
              <div className="rounded-lg border border-border/60 bg-card p-3 space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-xs font-semibold">
                    <CheckCircle2 className="h-4 w-4 text-emerald-500" />
                    <span>Extracted BOE Summary</span>
                    <Badge variant="outline" className="text-[10px] font-mono">
                      {parsedDoc.source === 'ai_fallback' ? (
                        <span className="inline-flex items-center gap-1">
                          <Sparkles className="h-2.5 w-2.5" /> AI ({parsedDoc.modelUsed || 'fallback'})
                        </span>
                      ) : (
                        'ICEGATE Parser'
                      )}
                    </Badge>
                    {parsedDoc.beStatus && (
                      <Badge variant="secondary" className="text-[10px]">
                        {parsedDoc.beStatus}
                      </Badge>
                    )}
                    {parsedDoc.shipmentMode && (
                      <Badge variant="outline" className="text-[10px]">
                        {parsedDoc.shipmentMode}
                      </Badge>
                    )}
                  </div>
                  <div className="text-xs text-muted-foreground font-mono">
                    {parsedDoc.location || '—'} • BE {parsedDoc.beNumber || '—'} ({parsedDoc.beDate || '—'})
                  </div>
                </div>

                <div className="grid gap-2 text-xs sm:grid-cols-4">
                  <div className="rounded bg-muted/40 p-2">
                    <div className="text-[10px] text-muted-foreground">Total Assessable Value</div>
                    <div className="font-mono font-semibold">
                      INR {Math.round(parsedDoc.totalAssessableValue || 0).toLocaleString()}
                    </div>
                  </div>
                  <div className="rounded bg-muted/40 p-2">
                    <div className="text-[10px] text-muted-foreground">Total BOE Duty (14.TOTAL DUTY)</div>
                    <div className="font-mono font-semibold">
                      INR {Math.round(parsedDoc.totalDuty || 0).toLocaleString()}
                    </div>
                  </div>
                  <div className="rounded bg-muted/40 p-2">
                    <div className="text-[10px] text-muted-foreground">Duty Paid (19.TOT. AMOUNT) / Challan</div>
                    <div className="font-mono font-semibold">
                      INR{' '}
                      {Math.round(
                        parsedDoc.dutyPaid > 0 && parsedDoc.totalAmountInr > parsedDoc.dutyPaid
                          ? parsedDoc.totalAmountInr
                          : parsedDoc.dutyPaid || 0,
                      ).toLocaleString()}
                      {parsedDoc.challanNumber ? ` (${parsedDoc.challanNumber})` : ''}
                    </div>
                  </div>
                  <div className="rounded bg-muted/40 p-2">
                    <div className="text-[10px] text-muted-foreground">Int / Penalty / Fine • OOC</div>
                    <div className="font-mono font-semibold">
                      INR{' '}
                      {Math.round(
                        (parsedDoc.interestInr || 0) +
                          (parsedDoc.penaltyInr || 0) +
                          (parsedDoc.fineInr || 0),
                      ).toLocaleString()}{' '}
                      • {parsedDoc.oocDate || '—'}
                    </div>
                    {((parsedDoc.penaltyInr || 0) > 0 || (parsedDoc.fineInr || 0) > 0) && (
                      <div className="text-[10px] text-muted-foreground font-mono">
                        Int {Math.round(parsedDoc.interestInr || 0).toLocaleString()} + Pnlty{' '}
                        {Math.round(parsedDoc.penaltyInr || 0).toLocaleString()} + Fine{' '}
                        {Math.round(parsedDoc.fineInr || 0).toLocaleString()}
                      </div>
                    )}
                  </div>
                </div>

                {isMultiInvoiceBoe && (
                  <div className="space-y-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-2.5 text-xs">
                    <div className="flex items-start gap-2">
                      <AlertTriangle className="h-4 w-4 text-amber-500 shrink-0 mt-0.5" />
                      <div>
                        <strong>Multi-Invoice BOE Detected ({parsedDoc.invoices.length} invoices):</strong>{' '}
                        Select which invoice section from this BOE should update the current shipment ({params.invoiceNumber} / {params.invoiceCurrency}).
                        BOE Registry linking is unchecked by default so combined challan duty does not block single-invoice saving.
                      </div>
                    </div>
                    <div className="max-w-md">
                      <Label className="text-[11px] font-semibold">Invoice Section to Apply</Label>
                      <Select
                        value={String(selectedInvoiceIdx)}
                        onValueChange={(v) => setSelectedInvoiceIdx(Number(v) || 0)}
                      >
                        <SelectTrigger className="h-8 text-xs mt-1 bg-background">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {parsedDoc.invoices.map((inv, idx) => (
                            <SelectItem key={`${inv.invoiceSrNo}-${inv.invoiceNumber}`} value={String(idx)} className="text-xs">
                              Inv #{inv.invoiceSrNo}: {inv.invoiceNumber || 'Invoice'} —{' '}
                              {formatCurrencyAmount(inv.invoiceValue, inv.currency)} ({inv.incoterm || '—'}, Rate {inv.exchangeRate})
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  </div>
                )}

                {/* Valuation Comparison Preview */}
                {selectedInvoice && (
                  <div className="grid gap-2 border-t border-border/40 pt-2.5 text-xs sm:grid-cols-3 md:grid-cols-6">
                    <div>
                      <div className="text-[10px] text-muted-foreground">Exchange Rate</div>
                      <div className="font-mono">
                        <span className="text-muted-foreground line-through mr-1">{params.exchangeRate}</span>
                        <span className="font-semibold text-primary">{selectedInvoice.exchangeRate || params.exchangeRate}</span>
                      </div>
                    </div>
                    <div>
                      <div className="text-[10px] text-muted-foreground">Incoterm</div>
                      <div className="font-mono font-semibold">{selectedInvoice.incoterm || params.incoterm}</div>
                    </div>
                    <div>
                      <div className="text-[10px] text-muted-foreground">Freight (INR)</div>
                      <div className="font-mono font-semibold">{selectedInvoice.freightCostInr.toLocaleString()}</div>
                    </div>
                    <div>
                      <div className="text-[10px] text-muted-foreground">Misc / Rule 10 (INR)</div>
                      <div className="font-mono font-semibold">{selectedInvoice.miscChargesInr.toLocaleString()}</div>
                    </div>
                    <div>
                      <div className="text-[10px] text-muted-foreground">Insurance (%)</div>
                      <div className="font-mono font-semibold">{selectedInvoice.insuranceRate || params.insuranceRate}%</div>
                    </div>
                    <div>
                      <div className="text-[10px] text-muted-foreground">COO / Agreement</div>
                      <div className="font-mono truncate" title={selectedInvoice.certificateOfOriginNo}>
                        {selectedInvoice.certificateOfOriginNo || '—'}
                      </div>
                    </div>
                  </div>
                )}
              </div>

              {/* Line Item Match Preview Table */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs">
                  <span className="font-semibold">
                    Line-Item Duty Rate Matches ({matchedCount} of {itemMatches.length} shipment items matched)
                  </span>
                  {selectedInvoice && (
                    <span className="text-muted-foreground font-mono">
                      BOE Section Assessable: INR {selectedInvoice.assessableValueInr.toLocaleString()}
                    </span>
                  )}
                </div>
                <div className="rounded-md border border-border/60 overflow-hidden">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="text-xs">Shipment Part</TableHead>
                        <TableHead className="text-xs">Matched BOE Item</TableHead>
                        <TableHead className="text-xs">Method</TableHead>
                        <TableHead className="text-xs">BCD %</TableHead>
                        <TableHead className="text-xs">SWS %</TableHead>
                        <TableHead className="text-xs">IGST %</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {itemMatches.map((m) => (
                        <TableRow key={m.calcItem.itemId || m.calcItem.partNumber}>
                          <TableCell className="text-xs">
                            <div className="font-mono font-semibold">{m.calcItem.partNumber}</div>
                            <div className="text-[11px] text-muted-foreground truncate max-w-[200px]">
                              {m.calcItem.description}
                            </div>
                          </TableCell>
                          <TableCell className="text-xs">
                            {m.parsedItem ? (
                              <div>
                                <div className="flex items-center gap-1">
                                  <Badge variant="outline" className="text-[10px] px-1 py-0">
                                    {m.matchType === 'exact'
                                      ? 'Exact Part'
                                      : m.matchType === 'desc'
                                        ? 'Desc Match'
                                        : 'Row Match'}
                                  </Badge>
                                  <span className="font-mono text-[11px]">Item #{m.parsedItem.itemSrNo}</span>
                                </div>
                                <div className="text-[11px] text-muted-foreground truncate max-w-[220px]">
                                  {m.parsedItem.description}
                                </div>
                              </div>
                            ) : (
                              <span className="text-muted-foreground">No match (kept current)</span>
                            )}
                          </TableCell>
                          <TableCell className="text-xs font-mono">
                            {m.parsedItem ? m.parsedItem.calculationMethod : m.calcItem.calculationMethod}
                          </TableCell>
                          <TableCell className="text-xs font-mono">
                            {m.parsedItem ? `${m.calcItem.boeBcdRate}% → ${m.parsedItem.bcdRate}%` : `${m.calcItem.boeBcdRate}%`}
                          </TableCell>
                          <TableCell className="text-xs font-mono">
                            {m.parsedItem ? `${m.calcItem.boeSwsRate}% → ${m.parsedItem.swsRate}%` : `${m.calcItem.boeSwsRate}%`}
                          </TableCell>
                          <TableCell className="text-xs font-mono">
                            {m.parsedItem && m.parsedItem.igstRate > 0
                              ? `${m.parsedItem.igstRate}%`
                              : `${m.calcItem.boeIgstRate}%`}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              </div>

              {/* Extracted RoDTEP Scrip Debits (F. LICENCE DETAILS) */}
              {licenceMapping.rows.length > 0 && (
                <div className="space-y-2" data-testid="extracted-rodtep-debits">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="text-xs font-semibold">
                      Extracted RoDTEP Scrip Debits ({licenceMapping.rows.length} debit row
                      {licenceMapping.rows.length === 1 ? '' : 's'} across {licenceMapping.scripCount} scrip
                      {licenceMapping.scripCount === 1 ? '' : 's'}) · ₹
                      {totalRodtepDebit(licenceMapping.entries).toLocaleString('en-IN', { minimumFractionDigits: 2 })}
                    </div>
                    {licenceMapping.hasBlockingIssues ? (
                      <Badge variant="destructive">Needs attention</Badge>
                    ) : (
                      <Badge variant="success">All scrips matched</Badge>
                    )}
                  </div>
                  {licenceMapping.missingScrips.length > 0 && (
                    <div className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/5 p-2 text-[11px] text-destructive" role="alert">
                      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                      <span>
                        Not in RoDTEP Scrips master: {licenceMapping.missingScrips.join(', ')}. Register them in RoDTEP
                        Scrips first; these rows are omitted and Apply &amp; Save is disabled.
                      </span>
                    </div>
                  )}
                  <div className="max-h-64 overflow-y-auto rounded-md border border-border/60">
                    <Table>
                      <TableHeader>
                        <TableRow>
                          <TableHead className="text-xs">Inv/Item</TableHead>
                          <TableHead className="text-xs">LIC NO</TableHead>
                          <TableHead className="text-xs">Lic Date</TableHead>
                          <TableHead className="text-xs">Port</TableHead>
                          <TableHead className="text-xs">Part</TableHead>
                          <TableHead className="text-right text-xs">Debit Duty (INR)</TableHead>
                          <TableHead className="text-xs">Master</TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {licenceMapping.rows.map((r) => (
                          <TableRow key={`${r.debit.invoiceSrNo}-${r.debit.itemSrNo}-${r.debit.licSrNo}-${r.debit.licNo}`}>
                            <TableCell className="text-xs font-mono">
                              {r.debit.invoiceSrNo}/{r.debit.itemSrNo}
                            </TableCell>
                            <TableCell className="text-xs font-mono">{r.debit.licNo}</TableCell>
                            <TableCell className="text-xs">{r.debit.licDate}</TableCell>
                            <TableCell className="text-xs">{r.debit.portCode}</TableCell>
                            <TableCell className="text-xs font-mono">{r.lineItem?.partNumber ?? '—'}</TableCell>
                            <TableCell className="text-right text-xs font-mono">
                              {r.debit.debitDutyInr.toLocaleString('en-IN', { minimumFractionDigits: 2 })}
                            </TableCell>
                            <TableCell className="text-xs">
                              {r.status === 'ok' && (
                                <Badge variant="success" className="text-[10px]">
                                  Avail ₹
                                  {(availableByScripId?.get(r.scrip!.id) ?? r.scrip!.netAvailableInr).toLocaleString('en-IN')}
                                </Badge>
                              )}
                              {r.status === 'not_in_master' && (
                                <Badge variant="destructive" className="text-[10px]">Not in RoDTEP Master</Badge>
                              )}
                              {r.status === 'unmatched_item' && (
                                <Badge variant="warning" className="text-[10px]">BOE item not matched</Badge>
                              )}
                              {r.status === 'inactive' && (
                                <Badge variant="destructive" className="text-[10px]">{r.scrip?.status}</Badge>
                              )}
                              {r.status === 'insufficient' && (
                                <Badge variant="warning" className="text-[10px]">
                                  Avail ₹
                                  {(availableByScripId?.get(r.scrip!.id) ?? r.scrip!.netAvailableInr).toLocaleString('en-IN')} &lt; ₹
                                  {r.required.toLocaleString('en-IN')}
                                </Badge>
                              )}
                            </TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                </div>
              )}

              {/* Registry & Attachment Options */}
              <div className="flex flex-wrap gap-6 rounded-md border border-border/50 bg-muted/20 p-3 text-xs">
                <label className="flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    className="h-4 w-4 rounded border-input accent-primary"
                    checked={syncRegistry}
                    onChange={(e) => setSyncRegistry(e.target.checked)}
                    disabled={!parsedDoc.beNumber || !parsedDoc.beDate}
                  />
                  <span>Create / Update &amp; Link BOE Registry record ({parsedDoc.beNumber || 'N/A'})</span>
                </label>
                <label className="flex items-center gap-2 cursor-pointer">
                  <input
                    type="checkbox"
                    className="h-4 w-4 rounded border-input accent-primary"
                    checked={saveAttachment}
                    onChange={(e) => setSaveAttachment(e.target.checked)}
                    disabled={!fileBase64}
                  />
                  <span>Save uploaded file as BOE Attachment</span>
                </label>
              </div>
            </>
          )}
        </div>

        <DialogFooter className="gap-2 pt-2 border-t border-border/40">
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={applying}>
            Cancel
          </Button>
          {parsedDoc && (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={applying}
                onClick={() => void handleConfirm(false)}
              >
                Apply to Calculator
              </Button>
              <Button
                type="button"
                disabled={applying || licenceMapping.hasBlockingIssues}
                title={
                  licenceMapping.hasBlockingIssues
                    ? 'Resolve RoDTEP scrip issues (unregistered scrip, unmatched item or insufficient balance) or use Apply to Calculator to review'
                    : undefined
                }
                onClick={() => void handleConfirm(true)}
              >
                {applying ? 'Applying & Saving...' : 'Apply & Save Calculation'}
              </Button>
            </>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
