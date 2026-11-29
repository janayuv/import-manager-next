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
import { Textarea } from '@/components/ui/textarea';
import { prepareDocumentForAI } from '@/lib/document-ai';
import { aiService, type AIExtractedBOEResult } from '@/services/ai-service';

interface AIBoeExtractDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onApplyExtracted: (result: AIExtractedBOEResult) => void;
}

export function AIBoeExtractDialog({
  open,
  onOpenChange,
  onApplyExtracted,
}: AIBoeExtractDialogProps) {
  const fileRef = React.useRef<HTMLInputElement | null>(null);
  const [rawText, setRawText] = React.useState('');
  const [imageDataUrls, setImageDataUrls] = React.useState<string[]>([]);
  const [attachedFileName, setAttachedFileName] = React.useState('');
  const [includeVision, setIncludeVision] = React.useState(true);
  const [extracting, setExtracting] = React.useState(false);
  const [result, setResult] = React.useState<AIExtractedBOEResult | null>(null);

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
      if (prepared.text) setRawText(prepared.text);
      setImageDataUrls(prepared.imageDataUrls);
      setResult(null);
      toast.success(`Loaded ${prepared.fileName}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load BOE file');
    } finally {
      if (fileRef.current) fileRef.current.value = '';
    }
  };

  const handleExtract = async () => {
    if (!rawText.trim() && imageDataUrls.length === 0) {
      toast.error('Upload a BOE PDF/image or paste BOE/challan text first');
      return;
    }
    setExtracting(true);
    try {
      const res = await aiService.extractBOE(rawText, imageDataUrls);
      setResult(res);
      toast.success(
        res.cached
          ? 'Loaded cached BOE extraction'
          : `Extracted BE ${res.beNumber || 'fields'} (${res.modelUsed || 'OpenRouter'})`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'BOE extraction failed');
    } finally {
      setExtracting(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Sparkles className="h-4 w-4 text-primary" />
            AI Bill of Entry &amp; Challan Extractor
          </DialogTitle>
          <DialogDescription>
            Upload a First Copy / Final Copy BOE or ICEGATE challan (PDF/image) or paste text to pre-fill BE Number, Date, Port, and Duty Challan fields for review.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-3 text-xs">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <input
                ref={fileRef}
                type="file"
                accept=".pdf,image/png,image/jpeg,image/webp"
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
                Upload BOE PDF / Image
              </Button>
              {attachedFileName && (
                <Badge variant="secondary" className="gap-1.5 font-normal">
                  <ImageIcon className="h-3 w-3" />
                  {attachedFileName}
                  {imageDataUrls.length > 0 ? ` • ${imageDataUrls.length} img` : ''}
                  <button
                    type="button"
                    aria-label="Clear attached BOE document"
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

            <div className="flex items-center gap-2">
              <Switch
                id="boe-ai-vision"
                checked={includeVision}
                onCheckedChange={setIncludeVision}
              />
              <Label htmlFor="boe-ai-vision" className="text-xs">
                Use Vision on PDFs
              </Label>
            </div>
          </div>

          <div className="space-y-1">
            <Label htmlFor="boe-ai-text">BOE / Challan Text</Label>
            <Textarea
              id="boe-ai-text"
              rows={5}
              value={rawText}
              onChange={(e) => setRawText(e.target.value)}
              placeholder="Paste BOE First Copy or ICEGATE challan text here, or upload a PDF/image above..."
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
              {extracting ? 'Extracting...' : 'Extract BOE Fields'}
            </Button>
          </div>

          {result && (
            <div className="space-y-2 rounded-lg border border-primary/25 bg-primary/5 p-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-semibold">Extracted BOE Preview — Verify Before Saving</span>
                <Badge variant="outline" className="font-mono text-[10px]">
                  {result.cached ? 'Cached' : result.modelUsed || 'OpenRouter'}
                </Badge>
              </div>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                <div>
                  <span className="text-muted-foreground">BE Number:</span>
                  <div className="font-mono font-medium">{result.beNumber || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">BE Date:</span>
                  <div className="font-mono font-medium">{result.beDate || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">Port Location:</span>
                  <div className="font-mono font-medium">{result.location || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">Duty Paid:</span>
                  <div className="font-mono font-medium">
                    {result.dutyPaid > 0 ? `INR ${result.dutyPaid.toFixed(2)}` : '—'}
                  </div>
                </div>
                <div>
                  <span className="text-muted-foreground">Challan No:</span>
                  <div className="font-mono font-medium">{result.challanNumber || '—'}</div>
                </div>
                <div>
                  <span className="text-muted-foreground">Payment Date:</span>
                  <div className="font-mono font-medium">{result.paymentDate || '—'}</div>
                </div>
              </div>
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
            Apply to BOE Form
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
