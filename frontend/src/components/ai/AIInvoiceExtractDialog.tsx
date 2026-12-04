import * as React from 'react';
import { FileUp, Image as ImageIcon, Loader2, Sparkles, X } from 'lucide-react';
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
import { prepareDocumentForAI } from '@/lib/document-ai';
import { aiService, type AIExtractedInvoiceResult } from '@/services/ai-service';

interface AIInvoiceExtractDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onApplyExtracted: (result: AIExtractedInvoiceResult) => void;
}

export function AIInvoiceExtractDialog({
  open,
  onOpenChange,
  onApplyExtracted,
}: AIInvoiceExtractDialogProps) {
  const fileRef = React.useRef<HTMLInputElement | null>(null);
  const [rawText, setRawText] = React.useState('');
  const [imageDataUrls, setImageDataUrls] = React.useState<string[]>([]);
  const [attachedFileName, setAttachedFileName] = React.useState('');
  const [includeVision, setIncludeVision] = React.useState(true);
  const [extracting, setExtracting] = React.useState(false);
  const [result, setResult] = React.useState<AIExtractedInvoiceResult | null>(null);

  React.useEffect(() => {
    if (!open) {
      setExtracting(false);
    }
  }, [open]);

  const handleFileSelected = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const prepared = await prepareDocumentForAI(file, { includePdfVision: includeVision });
      setAttachedFileName(prepared.fileName);
      if (prepared.text) {
        setRawText(prepared.text);
      }
      setImageDataUrls(prepared.imageDataUrls);
      setResult(null);
      toast.success(
        `Loaded ${prepared.fileName}${
          prepared.imageDataUrls.length > 0
            ? ` (${prepared.imageDataUrls.length} page image${prepared.imageDataUrls.length > 1 ? 's' : ''} ready for vision)`
            : ''
        }`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load document');
    } finally {
      if (fileRef.current) fileRef.current.value = '';
    }
  };

  const handleExtract = async () => {
    if (!rawText.trim() && imageDataUrls.length === 0) {
      toast.error('Upload an invoice PDF/image or paste commercial invoice text first');
      return;
    }
    setExtracting(true);
    try {
      const res = await aiService.extractCommercialInvoice(rawText, imageDataUrls);
      setResult(res);
      toast.success(
        res.cached
          ? 'Loaded cached invoice extraction'
          : `Extracted invoice ${res.invoiceNumber || 'draft'} (${res.modelUsed || 'OpenRouter'})`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Invoice extraction failed');
    } finally {
      setExtracting(false);
    }
  };

  const handleClearAttachment = () => {
    setImageDataUrls([]);
    setAttachedFileName('');
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-3xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Sparkles className="h-4 w-4 text-primary" />
            AI Commercial Invoice Extractor (PDF / Excel / Image / Text)
          </DialogTitle>
          <DialogDescription>
            Upload a supplier commercial invoice PDF, Excel (.xlsx/.csv), or image, or paste text to pre-fill header fields for review. Nothing is saved until you submit the form.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-3 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <input
                ref={fileRef}
                type="file"
                accept=".pdf,.xlsx,.xlsm,.csv,image/png,image/jpeg,image/webp"
                className="hidden"
                onChange={(e) => void handleFileSelected(e)}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => fileRef.current?.click()}
                disabled={extracting}
              >
                <FileUp className="mr-1.5 h-3.5 w-3.5" />
                Upload PDF / Excel / Image
              </Button>
              {attachedFileName && (
                <Badge variant="secondary" className="gap-1.5 font-normal">
                  <ImageIcon className="h-3 w-3" />
                  {attachedFileName}
                  {imageDataUrls.length > 0 ? ` • ${imageDataUrls.length} img` : ''}
                  <button
                    type="button"
                    aria-label="Clear attached document"
                    onClick={handleClearAttachment}
                    className="ml-1 hover:text-destructive"
                  >
                    <X className="h-3 w-3" />
                  </button>
                </Badge>
              )}
            </div>

            <div className="flex items-center gap-2">
              <Switch
                id="invoice-ai-vision"
                checked={includeVision}
                onCheckedChange={setIncludeVision}
              />
              <Label htmlFor="invoice-ai-vision" className="text-xs">
                Use Vision on PDFs
              </Label>
            </div>
          </div>

          <div className="space-y-1">
            <Label htmlFor="invoice-ai-text">Extracted or Pasted Invoice Text</Label>
            <Textarea
              id="invoice-ai-text"
              rows={5}
              value={rawText}
              onChange={(e) => setRawText(e.target.value)}
              placeholder="Paste commercial invoice text here, or upload a PDF/image above..."
              className="font-mono text-xs"
            />
          </div>

          <div className="flex justify-end">
            <Button
              type="button"
              size="sm"
              onClick={() => void handleExtract()}
              disabled={extracting || (!rawText.trim() && imageDataUrls.length === 0)}
            >
              {extracting ? (
                <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />
              ) : (
                <Sparkles className="mr-1.5 h-3.5 w-3.5" />
              )}
              {extracting ? 'Extracting...' : 'Extract Invoice Data'}
            </Button>
          </div>

          {result && (
            <div className="space-y-3 rounded-lg border border-primary/25 bg-primary/5 p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-semibold text-foreground">
                  Extracted Preview — Verify Before Applying
                </span>
                <Badge variant="outline" className="font-mono text-[11px]">
                  {result.cached ? 'Cached' : result.modelUsed || 'OpenRouter'}
                </Badge>
              </div>

              <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                <div>
                  <span className="text-muted-foreground">Supplier:</span>
                  <div className="font-medium">{result.supplierName || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">Invoice No:</span>
                  <div className="font-mono font-medium">{result.invoiceNumber || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">Date:</span>
                  <div className="font-mono font-medium">{result.invoiceDate || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">Total Value:</span>
                  <div className="font-mono font-medium">
                    {result.currency || 'USD'} {Number(result.totalValue || 0).toFixed(2)}
                  </div>
                </div>
                <div>
                  <span className="text-muted-foreground">Incoterm:</span>
                  <div className="font-medium">{result.incoterm || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">BL / AWB:</span>
                  <div className="font-mono font-medium">{result.blAwbNumber || '—'}</div>
                </div>
              </div>

              {result.lines && result.lines.length > 0 && (
                <div className="max-h-40 overflow-y-auto rounded border bg-background">
                  <Table>
                    <TableHeader className="text-[11px]">
                      <TableRow>
                        <TableHead>Part No</TableHead>
                        <TableHead>Description</TableHead>
                        <TableHead>HSN</TableHead>
                        <TableHead className="text-right">Qty</TableHead>
                        <TableHead className="text-right">Unit Price</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {result.lines.map((ln, idx) => (
                        <TableRow key={`${ln.partNumber}-${idx}`}>
                          <TableCell className="font-mono">{ln.partNumber || '—'}</TableCell>
                          <TableCell className="max-w-[180px] truncate">{ln.description || '—'}</TableCell>
                          <TableCell className="font-mono">{ln.hsnCode || '—'}</TableCell>
                          <TableCell className="text-right font-mono">
                            {ln.quantity} {ln.unit}
                          </TableCell>
                          <TableCell className="text-right font-mono">
                            {Number(ln.unitPrice || 0).toFixed(2)}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </div>
              )}

              {result.notes && (
                <p className="text-[11px] text-muted-foreground">Note: {result.notes}</p>
              )}
            </div>
          )}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            type="button"
            disabled={!result}
            onClick={() => {
              if (!result) return;
              onApplyExtracted(result);
              onOpenChange(false);
            }}
          >
            Apply to Invoice Header
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
