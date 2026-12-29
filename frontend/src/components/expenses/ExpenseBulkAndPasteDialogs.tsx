import * as React from 'react';
import { FileUp, Loader2, Sparkles, X } from 'lucide-react';
import { toast } from 'sonner';
import { CsvImportDialog } from '@/components/master/CsvImportDialog';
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
import { Textarea } from '@/components/ui/textarea';
import { prepareDocumentForAI } from '@/lib/document-ai';
import { aiService } from '@/services/ai-service';
import { expenseService } from '@/services/expense-service';
import type { Shipment } from '@/services/shipment-invoice-service';

interface PasteLinesDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  pasteText: string;
  setPasteText: (text: string) => void;
  onApplyPaste: () => void;
}

export function ExpensePasteLinesDialog({
  open,
  onOpenChange,
  pasteText,
  setPasteText,
  onApplyPaste,
}: PasteLinesDialogProps) {
  const billFileId = React.useId();
  const pasteTextareaId = React.useId();
  const [aiParsing, setAiParsing] = React.useState(false);
  const [aiNote, setAiNote] = React.useState<string | null>(null);
  const [imageDataUrls, setImageDataUrls] = React.useState<string[]>([]);
  const [attachedFileName, setAttachedFileName] = React.useState('');
  const billFileRef = React.useRef<HTMLInputElement | null>(null);

  React.useEffect(() => {
    if (!open) {
      setAiNote(null);
      setAiParsing(false);
      setImageDataUrls([]);
      setAttachedFileName('');
    }
  }, [open]);

  const handleBillFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const prepared = await prepareDocumentForAI(file, { includePdfVision: true });
      setAttachedFileName(prepared.fileName);
      setImageDataUrls(prepared.imageDataUrls);
      if (prepared.text && !pasteText.trim()) {
        setPasteText(prepared.text);
      }
      setAiNote(null);
      toast.success(`Attached ${prepared.fileName} — click AI Parse Bill / Text to extract lines`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load bill file');
    } finally {
      if (billFileRef.current) billFileRef.current.value = '';
    }
  };

  const handleAIParse = async () => {
    if (!pasteText.trim() && imageDataUrls.length === 0) {
      toast.error('Paste unstructured invoice/CHA text or upload a bill PDF/image first');
      return;
    }
    setAiParsing(true);
    setAiNote(null);
    try {
      const res =
        imageDataUrls.length > 0
          ? await aiService.parseExpenseDocument(pasteText, imageDataUrls)
          : await aiService.parseExpenseLines(pasteText);
      setPasteText(res.formattedPasteText);
      const modelLabel = res.cached ? 'cached' : res.modelUsed || 'OpenRouter';
      setAiNote(
        `AI extracted ${res.lines.length} line(s) (${modelLabel}). Review the lines above before clicking Import Pasted Lines.${
          res.notes ? ` Note: ${res.notes}` : ''
        }`,
      );
      toast.success(`Extracted ${res.lines.length} expense line(s) — please verify before importing`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'AI parsing failed');
    } finally {
      setAiParsing(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>Paste Expense Lines from Excel / Tally</DialogTitle>
          <DialogDescription>
            Paste tab- or comma-separated lines, or upload a CHA/forwarder bill (PDF/image) or unstructured text and click <span className="font-medium">AI Parse Text</span>. Format: <span className="font-mono">Expense Type, Basic Amount, [Remarks]</span> or <span className="font-mono">Expense Type, Basic, CGST%, SGST%, IGST%, TDS%, [Remarks]</span>.
          </DialogDescription>
        </DialogHeader>
        <div className="flex flex-wrap items-center gap-2">
          <input
            id={billFileId}
            ref={billFileRef}
            type="file"
            accept=".pdf,image/png,image/jpeg,image/webp"
            aria-label="Upload bill PDF or image"
            className="hidden"
            onChange={(e) => void handleBillFileChange(e)}
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => billFileRef.current?.click()}
            disabled={aiParsing}
          >
            <FileUp className="mr-1.5 h-3.5 w-3.5" />
            Upload Bill (PDF / Image)
          </Button>
          {attachedFileName && (
            <Badge variant="secondary" className="gap-1.5 text-xs font-normal">
              {attachedFileName}
              {imageDataUrls.length > 0 ? ` • ${imageDataUrls.length} img` : ''}
              <button
                type="button"
                aria-label="Remove attached bill"
                onClick={() => {
                  setAttachedFileName('');
                  setImageDataUrls([]);
                }}
                className="ml-1 hover:text-destructive"
              >
                <X className="h-3 w-3" />
              </button>
            </Badge>
          )}
        </div>
        <Textarea
          id={pasteTextareaId}
          rows={7}
          aria-label="Expense lines text"
          className="font-mono text-xs"
          placeholder={"Customs Clearance\t15000\tBOE processing\nTransport Charges\t6250\tLocal cartage"}
          value={pasteText}
          onChange={(e) => setPasteText(e.target.value)}
        />
        {aiNote && (
          <div className="rounded-md border border-primary/25 bg-primary/5 px-3 py-2 text-xs text-foreground">
            {aiNote}
          </div>
        )}
        <DialogFooter className="flex-wrap justify-between gap-2 sm:justify-between">
          <Button
            type="button"
            variant="secondary"
            onClick={() => void handleAIParse()}
            disabled={aiParsing || (!pasteText.trim() && imageDataUrls.length === 0)}
          >
            {aiParsing ? (
              <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />
            ) : (
              <Sparkles className="mr-1.5 h-3.5 w-3.5" />
            )}
            {aiParsing ? 'Parsing...' : 'AI Parse Text'}
          </Button>
          <div className="flex items-center gap-2">
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button onClick={onApplyPaste} disabled={!pasteText.trim() || aiParsing}>
              Import Pasted Lines
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

interface BulkExpenseImportDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  bulkShipmentId: string;
  setBulkShipmentId: (id: string) => void;
  shipments: Shipment[];
  onCompleted: () => Promise<void>;
}

export function ExpenseBulkImportDialog({
  open,
  onOpenChange,
  bulkShipmentId,
  setBulkShipmentId,
  shipments,
  onCompleted,
}: BulkExpenseImportDialogProps) {
  const targetShipmentId = React.useId();
  const activeShipments = React.useMemo(
    () => shipments.filter((s) => !s.isFrozen),
    [shipments],
  );

  React.useEffect(() => {
    if (!open || !bulkShipmentId || bulkShipmentId === '__MULTIPLE__') return;
    if (shipments.some((s) => s.id === bulkShipmentId && s.isFrozen)) {
      setBulkShipmentId('__MULTIPLE__');
    }
  }, [open, bulkShipmentId, shipments, setBulkShipmentId]);

  return (
    <CsvImportDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Bulk Expense CSV Import"
      description="Import expenses across multiple shipments via CSV or select a default target shipment."
      templateFilename="expenses_bulk_template.csv"
      onDownloadTemplate={() => expenseService.downloadBulkTemplateCsv()}
      onImport={(content) => {
        if (bulkShipmentId && bulkShipmentId !== '__MULTIPLE__') {
          const selectedShipment = shipments.find((s) => s.id === bulkShipmentId);
          if (selectedShipment?.isFrozen) {
            toast.error('The selected default shipment is frozen and cannot accept new expense entries.');
            return Promise.reject(new Error('The selected default shipment is frozen and cannot accept new expense entries.'));
          }
        }
        const targetId = bulkShipmentId === '__MULTIPLE__' ? '' : bulkShipmentId;
        return expenseService.importBulkCsv(targetId, content);
      }}
      onCompleted={onCompleted}
    >
      <div className="space-y-1.5 rounded-lg border border-border/80 bg-muted/40 p-3">
        <Label htmlFor={targetShipmentId} className="text-xs font-semibold flex items-center justify-between">
          <span>Target Shipment for Uploaded Expenses</span>
          {bulkShipmentId && bulkShipmentId !== '__MULTIPLE__' ? (
            <span className="text-[11px] font-normal text-muted-foreground">
              {shipments.find((s) => s.id === bulkShipmentId)?.isFrozen
                ? '⚠️ Selected shipment is frozen (Locked)'
                : '✓ Active shipment ready'}
            </span>
          ) : (
            <span className="text-[11px] font-medium text-emerald-600 dark:text-emerald-400">
              ✓ Multi-Shipment Mode (Specified per CSV row)
            </span>
          )}
        </Label>
        <Select value={bulkShipmentId} onValueChange={setBulkShipmentId}>
          <SelectTrigger id={targetShipmentId} className="w-full bg-background h-9 text-xs">
            <SelectValue placeholder="Select target shipment or choose Multi-Shipment..." />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="__MULTIPLE__">
              🌐 Multiple Shipments (Specified via &apos;Shipment Invoice No&apos; in CSV)
            </SelectItem>
            {activeShipments.map((s) => (
              <SelectItem key={s.id} value={s.id}>
                {s.invoiceNumber} — {s.supplierName || 'No Supplier'}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <p className="text-[11px] text-muted-foreground">
          {bulkShipmentId === '__MULTIPLE__'
            ? 'Each row in the CSV file must specify its target shipment in the "Shipment Invoice No" column.'
            : 'Expenses without a "Shipment Invoice No" in the CSV will be assigned to this shipment. Rows specifying their own shipment will route to their designated shipment.'}
        </p>
      </div>
    </CsvImportDialog>
  );
}
