import * as React from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronsUpDown,
  ClipboardPaste,
  FileUp,
  Loader2,
  Pencil,
  Plus,
  Save,
  Search,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { prepareDocumentForAI } from '@/lib/document-ai';
import { aiService } from '@/services/ai-service';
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
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import { useOptionalAuth } from '@/contexts/AuthContext';
import {
  getUserScopedStorageKey,
  INVOICE_WIZARD_DRAFT_STORAGE_BASE,
} from '@/lib/session-cleanup';
import { useUnsavedChangesReporter } from '@/contexts/UnsavedChangesContext';
import { itemService, type Item } from '@/services/master-service';
import {
  invoiceService,
  invoiceWizardService,
  shipmentService,
  type InvoiceSummary,
  type Shipment,
  type ShipmentContainer,
} from '@/services/shipment-invoice-service';

interface WizardLine {
  key: string;
  itemId: string;
  containerId?: string;
  partNumber: string;
  itemDescription: string;
  unit: string;
  quantity: number;
  unitPrice: number;
  masterUnitPrice: number;
  dutyPercent: number;
  swsPercent: number;
  igstPercent: number;
}

const UNASSIGNED_CONTAINER = '__unassigned__';

interface StoredDraft {
  id: string;
  shipmentId: string;
  label: string;
  savedAt: number;
  lineTotalDecimals: number;
  invoiceTotalDecimals: number;
  lines: WizardLine[];
}

const MAX_DRAFTS = 20;
const DRAFT_TTL_MS = 30 * 24 * 60 * 60 * 1000;

function readStoredDrafts(storageKey: string | null): StoredDraft[] {
  if (!storageKey) return [];
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return [];
    const parsed = JSON.parse(raw) as StoredDraft[];
    const cutoff = Date.now() - DRAFT_TTL_MS;
    return parsed.filter((d) => d.savedAt >= cutoff).slice(0, MAX_DRAFTS);
  } catch {
    return [];
  }
}

function roundPrecision(val: number, decimals: number): number {
  if (decimals <= 0) return Math.round(val);
  const f = Math.pow(10, decimals);
  return Math.round(val * f) / f;
}

export function InvoiceWizardPage() {
  const navigate = useNavigate();
  const auth = useOptionalAuth();
  const draftStorageKey = React.useMemo(() => {
    if (auth === null) {
      return `${INVOICE_WIZARD_DRAFT_STORAGE_BASE}:anonymous`;
    }
    return getUserScopedStorageKey(INVOICE_WIZARD_DRAFT_STORAGE_BASE, auth.session?.userId);
  }, [auth]);
  const [searchParams, setSearchParams] = useSearchParams();
  const editIdParam = searchParams.get('id') || searchParams.get('invoiceId') || '';
  const shipmentIdParam = (searchParams.get('shipmentId') || '').trim();

  const [step, setStep] = React.useState<1 | 2 | 3>(1);
  const [editingInvoiceId, setEditingInvoiceId] = React.useState<string>(editIdParam);
  const [dbDrafts, setDbDrafts] = React.useState<InvoiceSummary[]>([]);
  const [allInvoices, setAllInvoices] = React.useState<InvoiceSummary[]>([]);
  const [editingTaxLineIdx, setEditingTaxLineIdx] = React.useState<number | null>(null);
  const [taxBcd, setTaxBcd] = React.useState<number>(0);
  const [taxSws, setTaxSws] = React.useState<number>(0);
  const [taxIgst, setTaxIgst] = React.useState<number>(0);

  const [shipments, setShipments] = React.useState<Shipment[]>([]);
  const [containers, setContainers] = React.useState<ShipmentContainer[]>([]);
  const [defaultContainerId, setDefaultContainerId] = React.useState('');
  const [items, setItems] = React.useState<Item[]>([]);
  const [selectedShipmentId, setSelectedShipmentId] = React.useState('');
  const [hasUnsavedInputs, setHasUnsavedInputs] = React.useState(false);
  const [lineTotalDecimals, setLineTotalDecimals] = React.useState<0 | 2>(2);
  const [invoiceTotalDecimals, setInvoiceTotalDecimals] = React.useState<0 | 2>(2);
  const [freezeOnFinalize, setFreezeOnFinalize] = React.useState(false);

  const [lines, setLines] = React.useState<WizardLine[]>([]);
  const [addItemId, setAddItemId] = React.useState('');
  const [supplierOnly, setSupplierOnly] = React.useState(true);
  const lineKeySeqRef = React.useRef(0);
  const nextLineKey = React.useCallback((prefix: string) => {
    lineKeySeqRef.current += 1;
    return `${prefix}-${Date.now()}-${lineKeySeqRef.current}`;
  }, []);

  const [pasteOpen, setPasteOpen] = React.useState(false);
  const [pasteText, setPasteText] = React.useState('');
  const [pasteImageUrls, setPasteImageUrls] = React.useState<string[]>([]);
  const [pasteFileName, setPasteFileName] = React.useState('');
  const [aiExtractingLines, setAiExtractingLines] = React.useState(false);
  const pasteFileRef = React.useRef<HTMLInputElement | null>(null);
  const [saving, setSaving] = React.useState(false);

  const [drafts, setDrafts] = React.useState<StoredDraft[]>(() => readStoredDrafts(draftStorageKey));

  React.useEffect(() => {
    setDrafts(readStoredDrafts(draftStorageKey));
  }, [draftStorageKey]);

  const loadDraftForEdit = React.useCallback(async (invoiceId: string) => {
    try {
      const detail = await invoiceService.getDetail(invoiceId);
      if (!detail || !detail.invoice) return;
      setEditingInvoiceId(detail.invoice.id);
      setSelectedShipmentId(detail.invoice.shipmentId);
      setLineTotalDecimals(detail.invoice.lineTotalDecimals === 0 ? 0 : 2);
      setInvoiceTotalDecimals(detail.invoice.invoiceTotalDecimals === 0 ? 0 : 2);

      setShipments((prev) => {
        if (prev.some((s) => s.id === detail.invoice.shipmentId)) return prev;
        return [
          {
            id: detail.invoice.shipmentId,
            invoiceNumber: detail.invoice.invoiceNumber,
            invoiceDate: detail.invoice.invoiceDate,
            supplierName: detail.invoice.supplierName,
            supplierId: detail.invoice.supplierId,
            invoiceCurrency: detail.invoice.currency,
            invoiceValue: detail.invoice.shipmentInvoiceValue,
            isFrozen: detail.invoice.shipmentFrozen,
            status: 'in-transit',
          } as Shipment,
          ...prev,
        ];
      });

      const loadedLines: WizardLine[] = (detail.lines ?? []).map((ln) => ({
        key: nextLineKey(ln.id ? `${ln.itemId}-${ln.id}` : ln.itemId),
        itemId: ln.itemId,
        containerId: ln.containerId || '',
        partNumber: ln.partNumber,
        itemDescription: ln.itemDescription,
        unit: ln.unit,
        quantity: ln.quantity,
        unitPrice: ln.unitPrice,
        masterUnitPrice: ln.masterUnitPrice,
        dutyPercent: ln.dutyPercent,
        swsPercent: ln.swsPercent,
        igstPercent: ln.igstPercent,
      }));
      setLines(loadedLines);
      setHasUnsavedInputs(false);
      setStep(2);
      toast.info(`Loaded invoice ${detail.invoice.id} (${detail.invoice.status}) for editing`);
    } catch (err) {
      toast.error(`Failed to load invoice ${invoiceId}: ${err instanceof Error ? err.message : String(err)}`);
    }
  }, [nextLineKey]);

  React.useEffect(() => {
    if (!selectedShipmentId) {
      setContainers([]);
      setDefaultContainerId('');
      return;
    }
    let cancelled = false;
    void Promise.resolve(shipmentService.listContainers?.(selectedShipmentId))
      .then((rows) => {
        if (cancelled) return;
        const list = Array.isArray(rows) ? rows : [];
        setContainers(list);
        setDefaultContainerId((prev) => {
          if (prev && list.some((c) => c.id === prev)) return prev;
          return list.length === 1 ? (list[0]?.id ?? '') : '';
        });
      })
      .catch(() => {
        if (!cancelled) {
          setContainers([]);
          setDefaultContainerId('');
        }
      });
    return () => {
      cancelled = true;
    };
  }, [selectedShipmentId]);

  React.useEffect(() => {
    if (editingTaxLineIdx !== null && lines[editingTaxLineIdx]) {
      const l = lines[editingTaxLineIdx];
      setTaxBcd(l.dutyPercent);
      setTaxSws(l.swsPercent);
      setTaxIgst(l.igstPercent);
    }
  }, [editingTaxLineIdx, lines]);

  React.useEffect(() => {
    void (async () => {
      try {
        const [activeShips, catalog, draftList, allInvoices] = await Promise.all([
          invoiceService.listActiveShipments(),
          itemService.list({ search: '', supplierId: '', status: 'active', sortBy: 'partNumber', sortDir: 'asc', page: 1, pageSize: 500 }),
          Promise.resolve(invoiceService.list('', 'Draft')).catch(() => []),
          Promise.resolve(invoiceService.list('', '')).catch(() => []),
        ]);

        const sumList = Array.isArray(allInvoices) ? allInvoices : [];
        const finalizedShipmentIds = new Set(
          sumList
            .filter((inv) => (inv.status || '').toLowerCase() === 'finalized')
            .map((inv) => inv.shipmentId),
        );

        const eligibleShipments = (activeShips ?? []).filter((sh) => {
          if (editIdParam) return true;
          return !finalizedShipmentIds.has(sh.id);
        });

        setShipments(eligibleShipments);
        setItems(catalog?.items ?? []);
        setDbDrafts(Array.isArray(draftList) ? draftList : []);
        setAllInvoices(sumList);

        if (editIdParam) {
          await loadDraftForEdit(editIdParam);
        } else if (shipmentIdParam) {
          const inEligible = eligibleShipments.find((s) => s.id === shipmentIdParam);
          if (inEligible) {
            setSelectedShipmentId(inEligible.id);
          } else {
            const inActive = (activeShips ?? []).find((s) => s.id === shipmentIdParam);
            if (inActive) {
              setShipments([inActive, ...eligibleShipments]);
              setSelectedShipmentId(inActive.id);
            } else {
              const fetched = await shipmentService.getById(shipmentIdParam).catch(() => null);
              if (fetched) {
                setShipments([fetched, ...eligibleShipments]);
                setSelectedShipmentId(fetched.id);
              } else {
                setSelectedShipmentId(eligibleShipments[0]?.id ?? '');
              }
            }
          }
        } else if (eligibleShipments?.[0] && !selectedShipmentId) {
          setSelectedShipmentId(eligibleShipments[0].id);
        } else if (!eligibleShipments.some((s) => s.id === selectedShipmentId)) {
          setSelectedShipmentId(eligibleShipments[0]?.id ?? '');
        }

        // Item selection is automatically synchronized with available catalog items for the selected shipment.
      } catch (err) {
        toast.error(err instanceof Error ? err.message : String(err));
      }
    })();
  }, [editIdParam, shipmentIdParam, loadDraftForEdit]);

  const handleStartNew = () => {
    setEditingInvoiceId('');
    setLines([]);
    setDefaultContainerId('');
    setHasUnsavedInputs(false);
    setStep(1);
    setSearchParams({});
    if (shipments[0]) {
      setSelectedShipmentId(shipments[0].id);
    }
    toast.info('Cleared draft; started new invoice');
  };

  const selectedShipment = React.useMemo(
    () => shipments.find((s) => s.id === selectedShipmentId) ?? null,
    [shipments, selectedShipmentId],
  );

  const availableCatalogItems = React.useMemo(() => {
    if (!supplierOnly || !selectedShipment) {
      return items;
    }
    const supId = selectedShipment.supplierId?.trim().toLowerCase();
    const supName = selectedShipment.supplierName?.trim().toLowerCase();
    if (!supId && !supName) {
      return items;
    }
    return items.filter((it) => {
      const itSupId = it.supplierId?.trim().toLowerCase();
      const itSupName = it.supplierName?.trim().toLowerCase();
      if (supId && itSupId && itSupId === supId) return true;
      if (supName && itSupName && (itSupName === supName || itSupName.includes(supName) || supName.includes(itSupName))) return true;
      return false;
    });
  }, [items, selectedShipment, supplierOnly]);

  React.useEffect(() => {
    if (availableCatalogItems.length > 0) {
      if (!addItemId || !availableCatalogItems.some((it) => it.id === addItemId)) {
        setAddItemId(availableCatalogItems[0]?.id ?? '');
      }
    } else {
      setAddItemId('');
    }
  }, [availableCatalogItems, addItemId]);

  const selectedCatalogItem = React.useMemo(
    () => availableCatalogItems.find((it) => it.id === addItemId) ?? null,
    [availableCatalogItems, addItemId],
  );

  const [catalogSearch, setCatalogSearch] = React.useState('');
  const [catalogComboboxOpen, setCatalogComboboxOpen] = React.useState(false);
  const [highlightedIndex, setHighlightedIndex] = React.useState(0);
  const searchInputRef = React.useRef<HTMLInputElement>(null);
  const listRef = React.useRef<HTMLDivElement>(null);

  const filteredCatalogItems = React.useMemo(() => {
    const q = catalogSearch.trim().toLowerCase();
    if (!q) return availableCatalogItems;
    const tokens = q.split(/\s+/).filter(Boolean);
    return availableCatalogItems.filter((it) => {
      const pn = (it.partNumber || '').toLowerCase();
      const desc = (it.itemDescription || '').toLowerCase();
      const hsn = (it.hsnCode || '').toLowerCase();
      const sup = (it.supplierName || '').toLowerCase();
      const hay = `${pn} ${desc} ${hsn} ${sup}`;
      return tokens.every((tok) => hay.includes(tok));
    });
  }, [availableCatalogItems, catalogSearch]);

  React.useEffect(() => {
    setHighlightedIndex(0);
  }, [catalogSearch]);

  React.useEffect(() => {
    if (catalogComboboxOpen) {
      const idx = filteredCatalogItems.findIndex((it) => it.id === addItemId);
      setHighlightedIndex(idx >= 0 ? idx : 0);
      const timer = setTimeout(() => searchInputRef.current?.focus(), 50);
      return () => clearTimeout(timer);
    } else {
      setCatalogSearch('');
    }
  }, [catalogComboboxOpen]);

  React.useEffect(() => {
    if (catalogComboboxOpen && listRef.current) {
      const options = listRef.current.querySelectorAll<HTMLElement>('[role="option"]');
      const activeOption = options[highlightedIndex];
      if (activeOption) {
        activeOption.scrollIntoView({ block: 'nearest' });
      }
    }
  }, [highlightedIndex, catalogComboboxOpen]);

  const saveLocalDraft = React.useCallback(
    (nextLines: WizardLine[]) => {
      if (!selectedShipmentId || nextLines.length === 0 || !draftStorageKey) return;
      const sh = shipments.find((s) => s.id === selectedShipmentId);
      const entry: StoredDraft = {
        id: editingInvoiceId ? `draft-${editingInvoiceId}` : `draft-${selectedShipmentId}`,
        shipmentId: selectedShipmentId,
        label: editingInvoiceId
          ? `${editingInvoiceId} (${sh?.invoiceNumber || selectedShipmentId})`
          : sh
            ? `${sh.invoiceNumber} (${sh.id})`
            : selectedShipmentId,
        savedAt: Date.now(),
        lineTotalDecimals,
        invoiceTotalDecimals,
        lines: nextLines,
      };
      setDrafts((prev) => {
        const filtered = prev.filter((d) => d.id !== entry.id);
        const merged = [entry, ...filtered].slice(0, MAX_DRAFTS);
        try {
          localStorage.setItem(draftStorageKey, JSON.stringify(merged));
        } catch {
          // Ignore storage quota errors
        }
        return merged;
      });
    },
    [selectedShipmentId, shipments, lineTotalDecimals, invoiceTotalDecimals, editingInvoiceId, draftStorageKey],
  );

  const computedInvoiceTotal = React.useMemo(() => {
    const sum = lines.reduce(
      (acc, ln) => acc + roundPrecision(ln.quantity * ln.unitPrice, lineTotalDecimals),
      0,
    );
    return roundPrecision(sum, invoiceTotalDecimals);
  }, [lines, lineTotalDecimals, invoiceTotalDecimals]);

  const totalMatchesShipment = React.useMemo(() => {
    if (!selectedShipment) return false;
    return Math.round(computedInvoiceTotal * 100) === Math.round(selectedShipment.invoiceValue * 100);
  }, [computedInvoiceTotal, selectedShipment]);

  const bulkTargetContainerId =
    defaultContainerId || (containers.length === 1 ? (containers[0]?.id ?? '') : '');
  const unassignedLinesCount = React.useMemo(
    () => lines.filter((l) => !l.containerId).length,
    [lines],
  );

  const handleBulkAssignContainer = (onlyUnassigned: boolean) => {
    if (!bulkTargetContainerId) return;
    const targetContainer = containers.find((c) => c.id === bulkTargetContainerId);
    let updatedCount = 0;
    const next = lines.map((l) => {
      if (onlyUnassigned && l.containerId) return l;
      if (l.containerId !== bulkTargetContainerId) updatedCount++;
      return { ...l, containerId: bulkTargetContainerId };
    });
    setLines(next);
    setHasUnsavedInputs(true);
    saveLocalDraft(next);
    toast.success(
      `Assigned ${updatedCount || next.length} line(s) to ${targetContainer?.containerNumber ?? 'container'}`,
    );
  };

  const handleAddSpecificItem = React.useCallback(
    (item: Item) => {
      setAddItemId(item.id);
      const next: WizardLine = {
        key: nextLineKey(item.id),
        itemId: item.id,
        containerId: defaultContainerId || '',
        partNumber: item.partNumber,
        itemDescription: item.itemDescription,
        unit: item.unit,
        quantity: 1,
        unitPrice: item.unitPrice,
        masterUnitPrice: item.unitPrice,
        dutyPercent: Number.parseFloat(item.bcd || '0') || 0,
        swsPercent: Number.parseFloat(item.sws || '0') || 0,
        igstPercent: Number.parseFloat(item.igst || '0') || 0,
      };
      setLines((prev) => {
        const updated = [...prev, next];
        saveLocalDraft(updated);
        return updated;
      });
      setHasUnsavedInputs(true);
      toast.success(`Added ${item.partNumber}`);
    },
    [saveLocalDraft, defaultContainerId, nextLineKey],
  );

  const handleAddSelectedItem = () => {
    const item = items.find((it) => it.id === addItemId);
    if (!item) return;
    handleAddSpecificItem(item);
  };

  const handleMultiLinePaste = async () => {
    if (!pasteText.trim()) return;
    try {
      const parsed = await invoiceWizardService.parseMultiLinePaste(pasteText);
      const valid: WizardLine[] = [];
      const errors: string[] = [];
      for (const p of parsed) {
        if (!p.matched) {
          errors.push(`Row ${p.row}: ${p.error || 'unmatched item'}`);
          continue;
        }
        valid.push({
          key: nextLineKey(`${p.itemId}-${p.row}`),
          itemId: p.itemId,
          containerId: defaultContainerId || '',
          partNumber: p.partNumber,
          itemDescription: p.itemDescription,
          unit: p.unit,
          quantity: p.quantity,
          unitPrice: p.unitPrice,
          masterUnitPrice: p.masterUnitPrice,
          dutyPercent: p.dutyPercent,
          swsPercent: p.swsPercent,
          igstPercent: p.igstPercent,
        });
      }
      const updated = [...lines, ...valid];
      setLines(updated);
      setHasUnsavedInputs(true);
      saveLocalDraft(updated);
      setPasteOpen(false);
      setPasteText('');
      if (errors.length > 0) {
        toast.warning(`Added ${valid.length} lines; ${errors.length} skipped (${errors[0]})`);
      } else {
        toast.success(`Added ${valid.length} line items from clipboard`);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleSaveTaxRates = () => {
    if (editingTaxLineIdx === null) return;
    const next = lines.map((l, i) =>
      i === editingTaxLineIdx
        ? {
            ...l,
            dutyPercent: taxBcd,
            swsPercent: taxSws,
            igstPercent: taxIgst,
          }
        : l,
    );
    setLines(next);
    setHasUnsavedInputs(true);
    saveLocalDraft(next);
    setEditingTaxLineIdx(null);
    toast.success('Updated customs duty & tax rates');
  };

  const handleRemoveLine = (idx: number) => {
    const target = lines[idx];
    const next = lines.filter((_, i) => i !== idx);
    setLines(next);
    setHasUnsavedInputs(true);
    saveLocalDraft(next);
    if (target) {
      toast.info(`Removed ${target.partNumber} from lines`);
    }
  };

  const handleSubmit = async (finalize: boolean) => {
    if (!selectedShipmentId) {
      toast.error('Select a shipment first');
      return;
    }
    if (lines.length === 0) {
      toast.error('Add at least one line item');
      return;
    }
    setSaving(true);
    try {
      const saved = await invoiceWizardService.saveInvoice({
        invoiceId: editingInvoiceId || undefined,
        shipmentId: selectedShipmentId,
        finalize,
        freezeShipment: finalize && freezeOnFinalize,
        lineTotalDecimals,
        invoiceTotalDecimals,
        lines: lines.map((l) => ({
          itemId: l.itemId,
          containerId: l.containerId || '',
          quantity: l.quantity,
          unitPrice: l.unitPrice,
          dutyPercent: l.dutyPercent,
          swsPercent: l.swsPercent,
          igstPercent: l.igstPercent,
        })),
      });
      // Remove completed local draft
      const remaining = drafts.filter(
        (d) => d.shipmentId !== selectedShipmentId && d.id !== `draft-${editingInvoiceId}`,
      );
      setDrafts(remaining);
      if (draftStorageKey) {
        try {
          localStorage.setItem(draftStorageKey, JSON.stringify(remaining));
        } catch {
          // Ignore storage quota errors
        }
      }
      setHasUnsavedInputs(false);

      toast.success(
        finalize
          ? `Invoice ${saved.invoice.id} finalized successfully`
          : editingInvoiceId
            ? `Invoice ${saved.invoice.id} draft updated`
            : `Invoice ${saved.invoice.id} saved as Draft`,
      );
      navigate('/invoices');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  useUnsavedChangesReporter(
    'invoice-wizard',
    'Invoice Wizard',
    hasUnsavedInputs,
  );

  return (
    <div className="space-y-6" onChangeCapture={() => setHasUnsavedInputs(true)}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <h1 className="text-2xl font-bold tracking-tight">Commercial Invoice Wizard</h1>
            {editingInvoiceId && (
              <Badge variant="outline" className="border-amber-500/50 bg-amber-500/10 text-amber-600 dark:text-amber-400">
                Editing Draft: {editingInvoiceId}
              </Badge>
            )}
          </div>
          <p className="text-sm text-muted-foreground">
            3-step line-item builder with clipboard multi-line paste and integer-cent finalize gate.
          </p>
        </div>
        <div className="flex items-center gap-2">
          {editingInvoiceId && (
            <Button variant="ghost" size="sm" onClick={handleStartNew} title="Cancel editing and start a new invoice">
              <X className="mr-1 h-3.5 w-3.5" />
              New Invoice
            </Button>
          )}
          <Button variant={step === 1 ? 'default' : 'outline'} size="sm" onClick={() => setStep(1)}>
            1. Shipment &amp; Precision
          </Button>
          <Button
            variant={step === 2 ? 'default' : 'outline'}
            size="sm"
            disabled={!selectedShipment}
            onClick={() => setStep(2)}
          >
            2. Line Items ({lines.length})
          </Button>
          <Button
            variant={step === 3 ? 'default' : 'outline'}
            size="sm"
            disabled={!selectedShipment || lines.length === 0}
            onClick={() => setStep(3)}
          >
            3. Review &amp; Finalize
          </Button>
        </div>
      </div>

      {step === 1 && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">Step 1: Select Active Shipment &amp; Decimal Precision</CardTitle>
            <CardDescription>
              Only non-frozen, non-terminal shipments are eligible for invoice creation.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid gap-4 md:grid-cols-3">
              <div className="space-y-1">
                <Label htmlFor="wizard-target-shipment">Target Shipment *</Label>
                <Select
                  value={selectedShipmentId}
                  onValueChange={(nextShipmentId) => {
                    if (nextShipmentId !== selectedShipmentId) {
                      setLines((prev) =>
                        prev.map((l) => (l.containerId ? { ...l, containerId: '' } : l)),
                      );
                    }
                    setSelectedShipmentId(nextShipmentId);
                  }}
                >
                  <SelectTrigger id="wizard-target-shipment" aria-label="Target Shipment">
                    <SelectValue placeholder={shipments.length === 0 ? 'No pending shipments eligible for invoicing' : 'Choose active shipment'} />
                  </SelectTrigger>
                  <SelectContent>
                    {shipments.map((sh) => (
                      <SelectItem key={sh.id} value={sh.id}>
                        {sh.invoiceNumber} — {sh.supplierName} ({sh.invoiceCurrency} {sh.invoiceValue})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1">
                <Label>Line Total Decimals</Label>
                <Select
                  value={String(lineTotalDecimals)}
                  onValueChange={(v) => setLineTotalDecimals(v === '0' ? 0 : 2)}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="2">2 Decimals (0.01)</SelectItem>
                    <SelectItem value="0">0 Decimals (Rounded Integer)</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1">
                <Label>Invoice Total Decimals</Label>
                <Select
                  value={String(invoiceTotalDecimals)}
                  onValueChange={(v) => setInvoiceTotalDecimals(v === '0' ? 0 : 2)}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="2">2 Decimals (0.01)</SelectItem>
                    <SelectItem value="0">0 Decimals (Rounded Integer)</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            {dbDrafts.length > 0 && (
              <div className="space-y-2 rounded-md border border-amber-500/30 bg-amber-500/5 p-3">
                <p className="text-xs font-semibold uppercase tracking-wide text-amber-600 dark:text-amber-400">
                  Saved Database Drafts ({dbDrafts.length}) — Click to Edit &amp; Finalize
                </p>
                <div className="flex flex-wrap gap-2">
                  {dbDrafts.map((d) => (
                    <Button
                      key={d.id}
                      type="button"
                      variant={editingInvoiceId === d.id ? 'default' : 'outline'}
                      size="sm"
                      className={editingInvoiceId === d.id ? '' : 'border-amber-500/40 hover:bg-amber-500/10'}
                      onClick={() => void loadDraftForEdit(d.id)}
                    >
                      <Pencil className="mr-1.5 h-3.5 w-3.5" />
                      {d.id}: {d.invoiceNumber} ({d.lineCount} lines • {d.currency}{' '}
                      {d.computedTotal.toFixed(d.invoiceTotalDecimals)})
                    </Button>
                  ))}
                </div>
              </div>
            )}

            {drafts.length > 0 && (
              <div className="space-y-2 rounded-md border border-border bg-muted/30 p-3">
                <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  Saved Browser Drafts ({drafts.length} / {MAX_DRAFTS})
                </p>
                <div className="flex flex-wrap gap-2">
                  {drafts.map((d) => (
                    <Button
                      key={d.id}
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => {
                        setSelectedShipmentId(d.shipmentId);
                        setLineTotalDecimals(d.lineTotalDecimals === 0 ? 0 : 2);
                        setInvoiceTotalDecimals(d.invoiceTotalDecimals === 0 ? 0 : 2);
                        setLines(
                          (d.lines ?? []).map((l) => ({
                            ...l,
                            containerId: l.containerId || '',
                          })),
                        );
                        setHasUnsavedInputs(true);
                        setStep(2);
                        toast.info(`Restored draft for ${d.label}`);
                      }}
                    >
                      {d.label} ({d.lines.length} lines)
                    </Button>
                  ))}
                </div>
              </div>
            )}

            {allInvoices.length > 0 && (
              <div className="space-y-2 rounded-md border border-border bg-card p-3">
                <div className="flex items-center justify-between">
                  <p className="text-xs font-semibold uppercase tracking-wide text-foreground">
                    Or Edit an Existing Commercial Invoice ({allInvoices.length})
                  </p>
                  <span className="text-[11px] text-muted-foreground">Select an invoice to edit or remove its lines</span>
                </div>
                <Select
                  value={editingInvoiceId}
                  onValueChange={(val) => {
                    if (val) {
                      void loadDraftForEdit(val);
                    }
                  }}
                >
                  <SelectTrigger className="text-xs">
                    <SelectValue placeholder="Choose an existing invoice to edit lines..." />
                  </SelectTrigger>
                  <SelectContent>
                    {allInvoices.map((inv) => (
                      <SelectItem key={inv.id} value={inv.id}>
                        {inv.id}: {inv.invoiceNumber} — {inv.supplierName} ({inv.status}, {inv.lineCount} lines • {inv.currency} {inv.computedTotal.toFixed(inv.invoiceTotalDecimals)})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}

            <div className="flex justify-end">
              <Button disabled={!selectedShipment} onClick={() => setStep(2)}>
                Continue to Line Items
              </Button>
            </div>
          </CardContent>
        </Card>
      )}

      {step === 2 && (
        <Card>
          <CardHeader>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <CardTitle className="text-base">
                  Step 2: Invoice Lines — {selectedShipment?.invoiceNumber}
                  {editingInvoiceId && (
                    <span className="ml-2 text-xs font-normal text-amber-600 dark:text-amber-400">
                      (Editing {editingInvoiceId})
                    </span>
                  )}
                </CardTitle>
                <CardDescription>
                  Target Shipment Total: {selectedShipment?.invoiceCurrency}{' '}
                  {selectedShipment?.invoiceValue.toFixed(2)}
                  {selectedShipment?.supplierName && ` • Supplier: ${selectedShipment.supplierName}`}
                  {' • '}
                  Current Sum: {computedInvoiceTotal.toFixed(invoiceTotalDecimals)}
                </CardDescription>
              </div>
              <Button variant="outline" size="sm" onClick={() => setPasteOpen(true)}>
                <ClipboardPaste className="h-4 w-4" />
                Multi-Line Paste
              </Button>
            </div>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex flex-wrap items-end gap-3">
              <div className="w-full sm:w-96 md:w-[440px] space-y-1">
                <div className="flex items-center justify-between">
                  <Label id="add-catalog-item-label" className="flex items-center gap-1.5">
                    <span>Add Catalog Item</span>
                    <span className="text-[10px] font-normal text-muted-foreground bg-muted px-1.5 py-0.5 rounded">
                      Searchable
                    </span>
                  </Label>
                  {selectedShipment?.supplierName && (
                    <span
                      className="text-[11px] text-muted-foreground truncate max-w-[160px]"
                      title={selectedShipment.supplierName}
                    >
                      {selectedShipment.supplierName}
                    </span>
                  )}
                </div>

                <Popover
                  open={catalogComboboxOpen}
                  onOpenChange={(next) => {
                    if (availableCatalogItems.length === 0) return;
                    setCatalogComboboxOpen(next);
                  }}
                >
                  <PopoverTrigger asChild>
                    <button
                      type="button"
                      role="combobox"
                      aria-expanded={catalogComboboxOpen}
                      aria-haspopup="listbox"
                      aria-labelledby="add-catalog-item-label"
                      disabled={availableCatalogItems.length === 0}
                      onKeyDown={(e) => {
                        if (availableCatalogItems.length === 0) return;
                        if (e.key === 'ArrowDown' || e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault();
                          setCatalogComboboxOpen(true);
                        }
                      }}
                      className={cn(
                        'group flex h-9 w-full items-center justify-between rounded-md border border-input bg-card px-3 py-2 text-sm shadow-xs transition-colors cursor-pointer select-none text-left',
                        'focus:outline-none focus:ring-2 focus:ring-ring hover:bg-accent/30',
                        availableCatalogItems.length === 0 && 'cursor-not-allowed opacity-50 hover:bg-card',
                      )}
                    >
                      <div className="flex items-center gap-2 min-w-0 overflow-hidden pr-1">
                        <Search className="h-3.5 w-3.5 text-muted-foreground shrink-0 opacity-70 group-hover:opacity-100" />
                        {selectedCatalogItem ? (
                          <span className="truncate text-xs sm:text-sm">
                            <span className="font-mono font-medium text-foreground">
                              {selectedCatalogItem.partNumber}
                            </span>
                            <span className="text-muted-foreground mx-1.5">—</span>
                            <span className="text-foreground">
                              {selectedCatalogItem.itemDescription}
                            </span>
                            <span className="text-muted-foreground ml-1.5 text-xs">
                              ({selectedCatalogItem.currency} {selectedCatalogItem.unitPrice})
                            </span>
                          </span>
                        ) : (
                          <span className="text-muted-foreground truncate text-xs sm:text-sm">
                            {availableCatalogItems.length === 0
                              ? 'No items for this supplier'
                              : 'Search or select part number...'}
                          </span>
                        )}
                      </div>
                      <ChevronsUpDown className="h-4 w-4 shrink-0 opacity-50" />
                    </button>
                  </PopoverTrigger>

                  <PopoverContent
                    align="start"
                    className="w-[440px] sm:w-[500px] p-2 space-y-2 max-w-[95vw] shadow-xl"
                  >
                    {/* Search Bar */}
                    <div className="relative">
                      <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground pointer-events-none" />
                      <Input
                        ref={searchInputRef}
                        value={catalogSearch}
                        onChange={(e) => {
                          setCatalogSearch(e.target.value);
                        }}
                        onKeyDown={(e) => {
                          if (e.key === 'ArrowDown') {
                            e.preventDefault();
                            setHighlightedIndex((prev) =>
                              Math.min(prev + 1, Math.max(0, filteredCatalogItems.length - 1)),
                            );
                          } else if (e.key === 'ArrowUp') {
                            e.preventDefault();
                            setHighlightedIndex((prev) => Math.max(0, prev - 1));
                          } else if (e.key === 'Enter') {
                            e.preventDefault();
                            const highlighted = filteredCatalogItems[highlightedIndex];
                            if (highlighted) {
                              setAddItemId(highlighted.id);
                              setCatalogComboboxOpen(false);
                            }
                          } else if (e.key === 'Escape') {
                            e.preventDefault();
                            setCatalogComboboxOpen(false);
                          }
                        }}
                        placeholder="Type part number, description, or HSN to search..."
                        className="pl-8 pr-8 h-9 text-xs"
                      />
                      {catalogSearch && (
                        <button
                          type="button"
                          onClick={() => {
                            setCatalogSearch('');
                            searchInputRef.current?.focus();
                          }}
                          className="absolute right-2.5 top-2.5 p-0.5 text-muted-foreground hover:text-foreground"
                          title="Clear search"
                          aria-label="Clear search"
                        >
                          <X className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>

                    {/* Quick status bar */}
                    <div className="flex items-center justify-between px-1 text-[11px] text-muted-foreground border-b border-border/40 pb-1.5">
                      <span>
                        {filteredCatalogItems.length === availableCatalogItems.length ? (
                          <span>Showing all <strong>{availableCatalogItems.length}</strong> available parts</span>
                        ) : (
                          <span>
                            Found <strong className="text-foreground">{filteredCatalogItems.length}</strong> of{' '}
                            {availableCatalogItems.length} parts
                          </span>
                        )}
                      </span>
                      <span className="text-[10px] opacity-75 hidden sm:inline">
                        ↑↓ Navigate • Enter to select
                      </span>
                    </div>

                    {/* Scrollable List */}
                    <div ref={listRef} className="max-h-72 overflow-y-auto space-y-1 pr-1" role="listbox">
                      {filteredCatalogItems.length === 0 ? (
                        <div className="py-6 text-center text-xs text-muted-foreground">
                          <p className="font-medium text-foreground">No matching part numbers found</p>
                          {catalogSearch && (
                            <p className="mt-1 text-[11px]">No items match &quot;{catalogSearch}&quot;</p>
                          )}
                          {supplierOnly && (
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              onClick={() => {
                                setSupplierOnly(false);
                                setCatalogSearch('');
                              }}
                              className="mt-3 text-xs"
                            >
                              Search all suppliers instead
                            </Button>
                          )}
                        </div>
                      ) : (
                        filteredCatalogItems.map((item, idx) => {
                          const isSelected = addItemId === item.id;
                          const isHighlighted = highlightedIndex === idx;
                          return (
                            <div
                              key={item.id}
                              role="option"
                              aria-selected={isSelected}
                              tabIndex={-1}
                              onMouseEnter={() => setHighlightedIndex(idx)}
                              onClick={() => {
                                setAddItemId(item.id);
                                setCatalogComboboxOpen(false);
                              }}
                              className={cn(
                                'group flex items-center justify-between p-2 rounded-md cursor-pointer transition-colors text-xs border select-none',
                                isSelected
                                  ? 'bg-primary/10 font-medium border-primary/40 text-foreground'
                                  : isHighlighted
                                    ? 'bg-accent border-accent-foreground/20 text-foreground'
                                    : 'border-transparent hover:bg-accent/40 text-foreground',
                              )}
                            >
                              <div className="min-w-0 flex-1 pr-2">
                                <div className="flex items-center gap-1.5 flex-wrap">
                                  <span className="font-mono font-semibold text-xs text-primary">
                                    {item.partNumber}
                                  </span>
                                  <span className="text-[11px] font-medium text-foreground/80 bg-muted/60 px-1.5 py-0.5 rounded">
                                    {item.currency} {item.unitPrice}
                                  </span>
                                  {item.hsnCode && (
                                    <span className="text-[10px] text-muted-foreground font-mono">
                                      HSN: {item.hsnCode}
                                    </span>
                                  )}
                                  {!supplierOnly && item.supplierName && (
                                    <Badge
                                      variant="outline"
                                      className="text-[10px] px-1 py-0 h-4 border-border/50 max-w-[130px] truncate"
                                      title={item.supplierName}
                                    >
                                      {item.supplierName}
                                    </Badge>
                                  )}
                                </div>
                                <div
                                  className="text-[11px] text-muted-foreground truncate mt-0.5"
                                  title={item.itemDescription}
                                >
                                  {item.itemDescription}
                                </div>
                              </div>
                              <div className="flex items-center gap-1.5 shrink-0">
                                {isSelected && <Check className="h-4 w-4 text-primary shrink-0" />}
                                <Button
                                  type="button"
                                  size="sm"
                                  variant="ghost"
                                  className="h-6 px-1.5 text-[11px] opacity-0 group-hover:opacity-100 hover:bg-primary hover:text-primary-foreground transition-opacity"
                                  aria-label={`Add ${item.partNumber} directly to lines`}
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    handleAddSpecificItem(item);
                                  }}
                                  title={`Add ${item.partNumber} directly to lines`}
                                >
                                  <Plus className="h-3 w-3 mr-0.5" />
                                  Add
                                </Button>
                              </div>
                            </div>
                          );
                        })
                      )}
                    </div>
                  </PopoverContent>
                </Popover>
              </div>
              <Button
                type="button"
                onClick={handleAddSelectedItem}
                disabled={!addItemId || availableCatalogItems.length === 0}
              >
                <Plus className="h-4 w-4" />
                Add Line
              </Button>
              <div className="w-full sm:w-56 space-y-1">
                <Label htmlFor="wizard-default-container" className="text-xs">
                  Default Container
                </Label>
                <Select
                  value={defaultContainerId || UNASSIGNED_CONTAINER}
                  onValueChange={(v) => setDefaultContainerId(v === UNASSIGNED_CONTAINER ? '' : v)}
                >
                  <SelectTrigger id="wizard-default-container" aria-label="Default Container">
                    <SelectValue placeholder="Unassigned" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={UNASSIGNED_CONTAINER}>Unassigned</SelectItem>
                    {containers.map((c) => (
                      <SelectItem key={c.id} value={c.id}>
                        {c.containerNumber} ({c.containerSizeType})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              {containers.length > 0 && lines.length > 0 && (
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!bulkTargetContainerId}
                    onClick={() => handleBulkAssignContainer(false)}
                    title="Assign all line items in this invoice to the selected container"
                  >
                    Assign to All ({lines.length})
                  </Button>
                  {unassignedLinesCount > 0 && unassignedLinesCount < lines.length && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={!bulkTargetContainerId}
                      onClick={() => handleBulkAssignContainer(true)}
                      title="Assign only unassigned line items to the selected container"
                    >
                      Assign Unassigned ({unassignedLinesCount})
                    </Button>
                  )}
                </div>
              )}
              <div className="flex items-center space-x-2 pb-2">
                <Switch
                  id="supplier-items-only"
                  checked={supplierOnly}
                  onCheckedChange={setSupplierOnly}
                />
                <Label
                  htmlFor="supplier-items-only"
                  className="text-xs cursor-pointer select-none font-medium text-muted-foreground hover:text-foreground"
                >
                  Supplier items only
                </Label>
              </div>
            </div>
            {supplierOnly && selectedShipment && availableCatalogItems.length === 0 && (
              <p className="text-xs text-amber-500">
                No catalog items found for {selectedShipment.supplierName || 'this supplier'}. Uncheck
                &quot;Supplier items only&quot; to pick from all items or add parts in Item Master.
              </p>
            )}
            {selectedShipmentId && containers.length === 0 && (
              <p className="text-xs text-muted-foreground">
                No containers registered for this shipment yet — lines will be saved as Unassigned, or add containers in Shipments.
              </p>
            )}

            <div className="rounded-md border border-border/70 bg-muted/40 p-3 text-xs flex flex-wrap items-center justify-between gap-2">
              <div className="text-muted-foreground">
                <span className="font-semibold text-foreground">💡 How to edit or remove line items:</span> Edit <strong>Quantity</strong> and <strong>Unit Price</strong> directly in the table cells below. Click the <strong>Customs Rates</strong> button to customize BCD/SWS/IGST. Click the red <strong>trash button</strong> to remove any line item.
              </div>
              <div className="font-mono text-xs font-medium text-foreground bg-background px-2 py-1 rounded border">
                {lines.length} Line Item{lines.length === 1 ? '' : 's'}
              </div>
            </div>

            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Part No</TableHead>
                  <TableHead>Description</TableHead>
                  <TableHead>Container</TableHead>
                  <TableHead>Qty</TableHead>
                  <TableHead>Unit Price</TableHead>
                  <TableHead>Line Total</TableHead>
                  <TableHead>Customs Rates</TableHead>
                  <TableHead className="text-right">Remove</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {lines.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={8} className="text-center text-muted-foreground">
                      Add catalog items above or paste multi-line spreadsheet data.
                    </TableCell>
                  </TableRow>
                ) : (
                  lines.map((ln, idx) => {
                    const diverged =
                      ln.masterUnitPrice > 0 && Math.abs(ln.unitPrice - ln.masterUnitPrice) > 0.001;
                    const lineTotal = roundPrecision(ln.quantity * ln.unitPrice, lineTotalDecimals);
                    return (
                      <TableRow key={ln.key}>
                        <TableCell className="font-mono text-xs">{ln.partNumber}</TableCell>
                        <TableCell>{ln.itemDescription}</TableCell>
                        <TableCell className="w-48">
                          <Select
                            value={ln.containerId || UNASSIGNED_CONTAINER}
                            onValueChange={(v) => {
                              const nextContainerId = v === UNASSIGNED_CONTAINER ? '' : v;
                              const next = lines.map((x, i) =>
                                i === idx ? { ...x, containerId: nextContainerId } : x,
                              );
                              setLines(next);
                              saveLocalDraft(next);
                            }}
                          >
                            <SelectTrigger
                              className="h-8 text-xs"
                              aria-label={`Container for line ${idx + 1} (${ln.partNumber})`}
                            >
                              <SelectValue placeholder="Unassigned" />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value={UNASSIGNED_CONTAINER}>Unassigned</SelectItem>
                              {ln.containerId &&
                                !containers.some((c) => c.id === ln.containerId) && (
                                  <SelectItem value={ln.containerId}>
                                    Unknown container ({ln.containerId})
                                  </SelectItem>
                                )}
                              {containers.map((c) => (
                                <SelectItem key={c.id} value={c.id}>
                                  {c.containerNumber} ({c.containerSizeType})
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                        </TableCell>
                        <TableCell className="w-28">
                          <Input
                            type="number"
                            step="0.001"
                            value={ln.quantity}
                            onChange={(e) => {
                              const val = Number.parseFloat(e.target.value) || 0;
                              const next = lines.map((x, i) => (i === idx ? { ...x, quantity: val } : x));
                              setLines(next);
                              saveLocalDraft(next);
                            }}
                          />
                        </TableCell>
                        <TableCell className="w-40">
                          <Input
                            type="number"
                            step="0.0001"
                            value={ln.unitPrice}
                            onChange={(e) => {
                              const val = Number.parseFloat(e.target.value) || 0;
                              const next = lines.map((x, i) => (i === idx ? { ...x, unitPrice: val } : x));
                              setLines(next);
                              saveLocalDraft(next);
                            }}
                          />
                          {diverged && (
                            <Badge variant="warning" className="mt-1">
                              Master: {ln.masterUnitPrice.toFixed(2)}
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell className="font-mono text-xs">
                          {lineTotal.toFixed(lineTotalDecimals)}
                        </TableCell>
                        <TableCell className="text-xs">
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-7 text-[11px] font-mono px-2"
                            onClick={() => setEditingTaxLineIdx(idx)}
                            title="Customize BCD, SWS, IGST rates for this line"
                          >
                            {ln.dutyPercent}% / {ln.swsPercent}% / {ln.igstPercent}%
                          </Button>
                        </TableCell>
                        <TableCell className="text-right">
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => handleRemoveLine(idx)}
                            title="Remove line item"
                            aria-label={`Remove line item ${ln.partNumber}`}
                          >
                            <Trash2 className="h-4 w-4 text-destructive" />
                          </Button>
                        </TableCell>
                      </TableRow>
                    );
                  })
                )}
              </TableBody>
            </Table>

            <div className="flex justify-between">
              <Button variant="outline" onClick={() => setStep(1)}>
                Back
              </Button>
              <Button disabled={lines.length === 0} onClick={() => setStep(3)}>
                Review &amp; Save
              </Button>
            </div>
          </CardContent>
        </Card>
      )}

      {step === 3 && selectedShipment && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">
              Step 3: Total Reconciliation &amp; Finalization
              {editingInvoiceId && (
                <span className="ml-2 text-xs font-normal text-amber-600 dark:text-amber-400">
                  (Editing {editingInvoiceId})
                </span>
              )}
            </CardTitle>
            <CardDescription>
              Finalizing requires exact integer-cent agreement with shipment.invoice_value; Drafts bypass
              this check and transition shipment to in-transit.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="grid gap-4 md:grid-cols-3">
              <div className="rounded-md border border-border p-3">
                <div className="text-xs text-muted-foreground">Shipment Invoice Value</div>
                <div className="text-lg font-bold">
                  {selectedShipment.invoiceCurrency} {selectedShipment.invoiceValue.toFixed(2)}
                </div>
              </div>
              <div className="rounded-md border border-border p-3">
                <div className="text-xs text-muted-foreground">Computed Line Sum</div>
                <div className="text-lg font-bold">
                  {selectedShipment.invoiceCurrency} {computedInvoiceTotal.toFixed(invoiceTotalDecimals)}
                </div>
              </div>
              <div className="rounded-md border border-border p-3">
                <div className="text-xs text-muted-foreground">Reconciliation Gate</div>
                <div className="mt-1 flex items-center gap-1.5 text-sm font-medium">
                  {totalMatchesShipment ? (
                    <>
                      <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                      <span className="text-emerald-700">Exact Cent Match</span>
                    </>
                  ) : (
                    <>
                      <AlertTriangle className="h-4 w-4 text-amber-600" />
                      <span className="text-amber-700">
                        Delta {(computedInvoiceTotal - selectedShipment.invoiceValue).toFixed(2)} (Draft Only)
                      </span>
                    </>
                  )}
                </div>
              </div>
            </div>

            <div className="flex items-center justify-between rounded-md border border-border px-4 py-3">
              <div>
                <Label htmlFor="freeze-after-finalize">Freeze Shipment Upon Finalization</Label>
                <p className="text-xs text-muted-foreground">
                  Applies a commercial lock to shipment {selectedShipment.id} immediately after Finalize.
                </p>
              </div>
              <Switch
                id="freeze-after-finalize"
                checked={freezeOnFinalize}
                onCheckedChange={setFreezeOnFinalize}
              />
            </div>

            <div className="flex flex-wrap justify-between gap-2">
              <Button variant="outline" onClick={() => setStep(2)}>
                Back to Lines
              </Button>
              <div className="flex gap-2">
                <Button variant="outline" disabled={saving} onClick={() => void handleSubmit(false)}>
                  <Save className="h-4 w-4" />
                  {editingInvoiceId ? 'Update Draft' : 'Save Draft'}
                </Button>
                <Button
                  disabled={saving || !totalMatchesShipment}
                  onClick={() => void handleSubmit(true)}
                >
                  <CheckCircle2 className="h-4 w-4" />
                  Finalize Invoice
                </Button>
              </div>
            </div>
          </CardContent>
        </Card>
      )}

      <Dialog
        open={pasteOpen}
        onOpenChange={(open) => {
          setPasteOpen(open);
          if (!open) {
            setPasteImageUrls([]);
            setPasteFileName('');
            setAiExtractingLines(false);
          }
        }}
      >
        <DialogContent className="max-w-xl">
          <DialogHeader>
            <DialogTitle>Multi-Line Clipboard Paste</DialogTitle>
            <DialogDescription>
              Paste rows separated by tab, comma, semicolon, or pipe (Format A: PartNo, Qty, Price or
              Format B: PartNo, Desc, Unit, Qty, Price), or upload an invoice PDF/image for AI extraction.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-wrap items-center gap-2">
            <input
              ref={pasteFileRef}
              type="file"
              accept=".pdf,.xlsx,.xlsm,.csv,image/png,image/jpeg,image/webp"
              className="hidden"
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (!file) return;
                void prepareDocumentForAI(file, { includePdfVision: true })
                  .then((prep) => {
                    setPasteFileName(prep.fileName);
                    setPasteImageUrls(prep.imageDataUrls);
                    if (prep.text && !pasteText.trim()) {
                      setPasteText(prep.text);
                    }
                    toast.success(`Attached ${prep.fileName} for AI line extraction`);
                  })
                  .catch((err) => {
                    toast.error(err instanceof Error ? err.message : 'Failed to load document');
                  })
                  .finally(() => {
                    if (pasteFileRef.current) pasteFileRef.current.value = '';
                  });
              }}
            />
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => pasteFileRef.current?.click()}
              disabled={aiExtractingLines}
            >
              <FileUp className="mr-1.5 h-3.5 w-3.5" />
              Upload PDF / Excel / Image
            </Button>
            {pasteFileName && (
              <Badge variant="secondary" className="text-xs font-normal">
                {pasteFileName}
                {pasteImageUrls.length > 0 ? ` (${pasteImageUrls.length} img)` : ''}
              </Badge>
            )}
          </div>
          <Textarea
            rows={7}
            className="font-mono text-xs"
            placeholder={'OR-100\t4\t105.00\nPN-200\t10\t18.75'}
            value={pasteText}
            onChange={(e) => setPasteText(e.target.value)}
          />
          <DialogFooter className="flex-wrap justify-between gap-2 sm:justify-between">
            <Button
              type="button"
              variant="secondary"
              disabled={aiExtractingLines || (!pasteText.trim() && pasteImageUrls.length === 0)}
              onClick={() => {
                setAiExtractingLines(true);
                void aiService
                  .extractCommercialInvoice(pasteText, pasteImageUrls)
                  .then((res) => {
                    if (!res.formattedPasteText.trim()) {
                      toast.warning('AI extracted header info, but no SKU line items were found');
                      return;
                    }
                    setPasteText(res.formattedPasteText);
                    toast.success(
                      `Extracted ${res.lines.length} line(s) — verify before clicking Parse & Append`,
                    );
                  })
                  .catch((err) => {
                    toast.error(err instanceof Error ? err.message : 'AI line extraction failed');
                  })
                  .finally(() => setAiExtractingLines(false));
              }}
            >
              {aiExtractingLines ? (
                <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />
              ) : (
                <Sparkles className="mr-1.5 h-3.5 w-3.5" />
              )}
              {aiExtractingLines ? 'Extracting...' : 'AI Extract Lines'}
            </Button>
            <div className="flex items-center gap-2">
              <Button variant="outline" onClick={() => setPasteOpen(false)}>
                Cancel
              </Button>
              <Button
                onClick={() => void handleMultiLinePaste()}
                disabled={aiExtractingLines || !pasteText.trim()}
              >
                Parse &amp; Append
              </Button>
            </div>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Customize Customs Duty & Taxes Modal for Wizard Line */}
      <Dialog
        open={editingTaxLineIdx !== null}
        onOpenChange={(o) => !o && setEditingTaxLineIdx(null)}
      >
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle className="text-base">
              Customs Rates: {editingTaxLineIdx !== null ? lines[editingTaxLineIdx]?.partNumber : ''}
            </DialogTitle>
            <DialogDescription>
              Adjust customs duty (BCD), SWS, and IGST percentages for this line item.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-3 py-2">
            <div className="space-y-1.5">
              <Label htmlFor="tax-bcd" className="text-xs">BCD / Customs Duty (%)</Label>
              <Input
                id="tax-bcd"
                type="number"
                step="0.1"
                value={taxBcd}
                onChange={(e) => setTaxBcd(Number.parseFloat(e.target.value) || 0)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="tax-sws" className="text-xs">Social Welfare Surcharge - SWS (%)</Label>
              <Input
                id="tax-sws"
                type="number"
                step="0.1"
                value={taxSws}
                onChange={(e) => setTaxSws(Number.parseFloat(e.target.value) || 0)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="tax-igst" className="text-xs">Integrated GST - IGST (%)</Label>
              <Input
                id="tax-igst"
                type="number"
                step="0.1"
                value={taxIgst}
                onChange={(e) => setTaxIgst(Number.parseFloat(e.target.value) || 0)}
              />
            </div>
          </div>

          <DialogFooter className="gap-2 sm:gap-0">
            <Button variant="outline" onClick={() => setEditingTaxLineIdx(null)}>
              Cancel
            </Button>
            <Button onClick={handleSaveTaxRates}>
              Save Rates
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
