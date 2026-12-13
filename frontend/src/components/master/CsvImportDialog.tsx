import * as React from 'react';
import { Download, Loader2, Sparkles, Upload } from 'lucide-react';
import Papa from 'papaparse';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Textarea } from '@/components/ui/textarea';
import { downloadTextFile } from '@/lib/download';
import { aiService } from '@/services/ai-service';
import type { CSVImportResult } from '@/services/master-service';

interface CsvImportDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description: string;
  templateFilename: string;
  onDownloadTemplate: () => Promise<string>;
  onImport: (csvContent: string) => Promise<CSVImportResult>;
  onCompleted: () => Promise<void>;
  children?: React.ReactNode;
}

export function CsvImportDialog({
  open,
  onOpenChange,
  title,
  description,
  templateFilename,
  onDownloadTemplate,
  onImport,
  onCompleted,
  children,
}: CsvImportDialogProps) {
  const fileInputId = React.useId();
  const csvTextareaId = React.useId();
  const [csvText, setCsvText] = React.useState('');
  const [submitting, setSubmitting] = React.useState(false);
  const [mappingAI, setMappingAI] = React.useState(false);
  const [mappingNote, setMappingNote] = React.useState<string | null>(null);
  const [result, setResult] = React.useState<CSVImportResult | null>(null);
  const fileRef = React.useRef<HTMLInputElement | null>(null);

  React.useEffect(() => {
    if (!open) {
      setMappingNote(null);
      setMappingAI(false);
    }
  }, [open]);

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (file.size > 10 * 1024 * 1024) {
      toast.error('CSV file exceeds 10 MB limit');
      return;
    }
    const text = await file.text();
    setCsvText(text);
    setResult(null);
    setMappingNote(null);
  };

  const handleAIMapColumns = async () => {
    if (!csvText.trim()) {
      toast.error('Select a CSV file or paste CSV rows first');
      return;
    }
    setMappingAI(true);
    setMappingNote(null);
    try {
      const templateRaw = await onDownloadTemplate();
      const templateParsed = Papa.parse<string[]>(templateRaw, { skipEmptyLines: true });
      const templateHeaders = (templateParsed.data[0] ?? [])
        .map((h) => String(h ?? '').trim())
        .filter(Boolean);
      if (templateHeaders.length === 0) {
        throw new Error('Could not read template headers for mapping');
      }

      const uploadedParsed = Papa.parse<string[]>(csvText, { skipEmptyLines: true });
      const uploadedRows = uploadedParsed.data ?? [];
      if (uploadedRows.length < 2) {
        throw new Error('CSV must contain a header row and at least one data row');
      }
      const sourceHeaders = (uploadedRows[0] ?? []).map((h) => String(h ?? '').trim());
      const sampleCsv = Papa.unparse(uploadedRows.slice(0, 3));

      const mapRes = await aiService.mapCsvHeaders(templateHeaders, sampleCsv);
      const sourceIndexByName = new Map<string, number>();
      sourceHeaders.forEach((h, idx) => {
        if (h && !sourceIndexByName.has(h.toLowerCase())) {
          sourceIndexByName.set(h.toLowerCase(), idx);
        }
      });

      const targetIndices = templateHeaders.map((th) => {
        const mappedSource = mapRes.targetToSource?.[th]?.trim();
        if (!mappedSource) return -1;
        return sourceIndexByName.get(mappedSource.toLowerCase()) ?? -1;
      });

      const mappedDataRows = uploadedRows.slice(1).map((row) =>
        targetIndices.map((srcIdx) => (srcIdx >= 0 ? (row[srcIdx] ?? '') : '')),
      );
      const remappedCsv = Papa.unparse([templateHeaders, ...mappedDataRows]);
      setCsvText(remappedCsv);
      setResult(null);

      const mappedCount = targetIndices.filter((idx) => idx >= 0).length;
      const modelLabel = mapRes.cached ? 'cached' : mapRes.modelUsed || 'OpenRouter';
      setMappingNote(
        `Mapped ${mappedCount} of ${templateHeaders.length} template columns (${modelLabel}). Review the CSV below before clicking Run Import.${
          mapRes.notes ? ` Note: ${mapRes.notes}` : ''
        }`,
      );
      toast.success(`Mapped ${mappedCount}/${templateHeaders.length} CSV columns`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'AI CSV column mapping failed');
    } finally {
      setMappingAI(false);
    }
  };

  const handleDownloadTemplate = async () => {
    try {
      const content = await onDownloadTemplate();
      downloadTextFile(templateFilename, content);
      toast.success('CSV template downloaded');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleRunImport = async () => {
    if (!csvText.trim()) {
      toast.error('Select a CSV file or paste CSV rows first');
      return;
    }
    setSubmitting(true);
    try {
      const res = await onImport(csvText);
      setResult(res);
      await onCompleted();
      toast.success(`Imported ${res.importedRows} rows (${res.skippedRows} skipped)`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>

        <div className="space-y-3">
          {children}
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={() => void handleDownloadTemplate()}>
              <Download className="h-4 w-4" />
              Download Template
            </Button>
            <input
              id={fileInputId}
              ref={fileRef}
              type="file"
              accept=".csv,text/csv"
              aria-label={`Choose CSV file for ${title}`}
              className="hidden"
              onChange={(e) => void handleFileChange(e)}
            />
            <Button type="button" variant="outline" size="sm" onClick={() => fileRef.current?.click()}>
              <Upload className="h-4 w-4" />
              Choose CSV File
            </Button>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={mappingAI || !csvText.trim()}
              onClick={() => void handleAIMapColumns()}
            >
              {mappingAI ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Sparkles className="h-4 w-4" />
              )}
              {mappingAI ? 'Mapping...' : 'AI Map Columns'}
            </Button>
          </div>

          <Textarea
            id={csvTextareaId}
            rows={7}
            aria-label="CSV content"
            placeholder="Or paste RFC 4180 CSV content including header row..."
            value={csvText}
            onChange={(e) => setCsvText(e.target.value)}
            className="font-mono text-xs"
          />

          {mappingNote && (
            <div className="rounded-md border border-primary/25 bg-primary/5 px-3 py-2 text-xs text-foreground">
              {mappingNote}
            </div>
          )}

          {result && (
            <div className="space-y-2 rounded-md border border-border bg-muted/40 p-3 text-xs">
              <div className="font-medium">
                Total: {result.totalRows} • Imported: {result.importedRows} • Skipped: {result.skippedRows}
              </div>
              {result.errors && result.errors.length > 0 && (
                <div className="max-h-28 space-y-1 overflow-y-auto text-destructive">
                  {result.errors.map((e, i) => (
                    <div key={`${e.row}-${i}`}>
                      Row {e.row}: {e.message}
                    </div>
                  ))}
                </div>
              )}
              {result.warnings && result.warnings.length > 0 && (
                <div className="max-h-24 space-y-1 overflow-y-auto text-amber-700 dark:text-amber-300">
                  {result.warnings.map((w, i) => (
                    <div key={`${w.row}-${i}`}>
                      Warning (Row {w.row}): {w.message}
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Close
          </Button>
          <Button type="button" onClick={() => void handleRunImport()} disabled={submitting}>
            {submitting ? 'Importing...' : 'Run Import'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
