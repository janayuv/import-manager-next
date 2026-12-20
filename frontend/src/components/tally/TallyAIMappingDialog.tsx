import * as React from 'react';
import { CheckCircle2, Loader2, Sparkles, XCircle } from 'lucide-react';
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
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { tallyService, type TallyAIMappingSuggestion } from '@/services/tally-service';

interface TallyAIMappingDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onApplied: () => void;
}

const KIND_LABELS: Record<string, string> = {
  SUPPLIER: 'Supplier',
  CATEGORY: 'Category',
  SERVICE_PROVIDER: 'Service Provider',
  EXPENSE_TYPE: 'Expense Type',
};

export function TallyAIMappingDialog({
  open,
  onOpenChange,
  onApplied,
}: TallyAIMappingDialogProps) {
  const [loading, setLoading] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const [suggestions, setSuggestions] = React.useState<TallyAIMappingSuggestion[]>([]);
  const [selectedIds, setSelectedIds] = React.useState<Set<string>>(new Set());
  const [errorText, setErrorText] = React.useState('');

  const runSuggestions = React.useCallback(async () => {
    if (typeof tallyService?.suggestUnmappedMappings !== 'function') return;
    setLoading(true);
    setErrorText('');
    try {
      const list = await tallyService.suggestUnmappedMappings('ALL');
      const items = list ?? [];
      setSuggestions(items);
      setSelectedIds(new Set(items.filter((s) => s.confidence >= 0.9).map((s) => s.id)));
      if (items.length === 0) {
        toast.info('No unmapped entities matched cached Tally ledgers.');
      }
    } catch (err) {
      setErrorText(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    if (open) {
      void runSuggestions();
    }
  }, [open, runSuggestions]);

  const toggleId = (id: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) {
        next.delete(id);
      } else {
        next.add(id);
      }
      return next;
    });
  };

  const handleApply = async (ids: string[]) => {
    if (ids.length === 0) return;
    setBusy(true);
    try {
      const count = await tallyService.applyMappingSuggestions(ids);
      toast.success(`Applied ${count} Tally mapping(s).`);
      onApplied();
      onOpenChange(false);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const handleReject = async (ids: string[]) => {
    if (ids.length === 0) return;
    setBusy(true);
    try {
      const count = await tallyService.rejectMappingSuggestions(ids);
      toast.success(`Rejected ${count} suggestion(s).`);
      setSuggestions((prev) => prev.filter((s) => !ids.includes(s.id)));
      setSelectedIds((prev) => {
        const next = new Set(prev);
        for (const id of ids) next.delete(id);
        return next;
      });
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const highConfidenceIds = suggestions.filter((s) => s.confidence >= 0.9).map((s) => s.id);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Sparkles className="h-4 w-4 text-primary" />
            AI Auto-Map Unmapped Tally Ledgers
          </DialogTitle>
          <DialogDescription>
            Suggestions are strictly validated against your synced Tally ledger cache before you approve them.
          </DialogDescription>
        </DialogHeader>

        {errorText && (
          <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            {errorText}
          </div>
        )}

        {loading ? (
          <div className="flex items-center justify-center gap-2 py-10 text-sm text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" />
            Matching unmapped entities against cached Tally ledgers...
          </div>
        ) : suggestions.length === 0 ? (
          <div className="py-8 text-center text-sm text-muted-foreground">
            No pending mapping suggestions found. Ensure masters are synced from Tally Prime.
          </div>
        ) : (
          <div className="max-h-[420px] overflow-auto rounded-md border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="w-9" />
                  <TableHead className="text-xs">Type</TableHead>
                  <TableHead className="text-xs">ERP Entity</TableHead>
                  <TableHead className="text-xs">Suggested Tally Ledger</TableHead>
                  <TableHead className="text-xs">Confidence</TableHead>
                  <TableHead className="text-xs">Engine</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {suggestions.map((sug) => {
                  const pct = Math.round(sug.confidence * 100);
                  const checked = selectedIds.has(sug.id);
                  return (
                    <TableRow key={sug.id}>
                      <TableCell>
                        <input
                          type="checkbox"
                          checked={checked}
                          aria-label={`Select ${sug.sourceEntityName}`}
                          onChange={() => toggleId(sug.id)}
                          className="h-4 w-4 rounded border-input accent-primary"
                        />
                      </TableCell>
                      <TableCell className="text-xs">
                        <Badge variant="outline">{KIND_LABELS[sug.mappingKind] ?? sug.mappingKind}</Badge>
                      </TableCell>
                      <TableCell className="text-xs">
                        <div className="font-medium">{sug.sourceEntityName}</div>
                        <div className="text-[11px] text-muted-foreground">{sug.rationale}</div>
                      </TableCell>
                      <TableCell className="text-xs">
                        <div className="font-mono font-medium">{sug.suggestedLedger}</div>
                        {sug.suggestedTdsLedger && (
                          <div className="text-[11px] text-muted-foreground">
                            TDS: {sug.suggestedTdsLedger}
                          </div>
                        )}
                      </TableCell>
                      <TableCell className="text-xs">
                        <Badge variant={pct >= 90 ? 'success' : pct >= 75 ? 'secondary' : 'outline'}>
                          {pct}%
                        </Badge>
                      </TableCell>
                      <TableCell className="text-xs">
                        <Badge variant={sug.sourceEngine === 'AI' ? 'default' : 'outline'}>
                          {sug.sourceEngine === 'AI' ? 'AI' : 'Exact'}
                        </Badge>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        )}

        <DialogFooter className="flex flex-wrap items-center justify-between gap-2 sm:justify-between">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={loading || busy}
              onClick={() => void runSuggestions()}
            >
              Re-scan
            </Button>
            {selectedIds.size > 0 && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={busy}
                onClick={() => void handleReject(Array.from(selectedIds))}
                className="gap-1.5"
              >
                <XCircle className="h-3.5 w-3.5 text-destructive" />
                Reject Selected ({selectedIds.size})
              </Button>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {highConfidenceIds.length > 0 && (
              <Button
                type="button"
                variant="secondary"
                size="sm"
                disabled={busy}
                onClick={() => void handleApply(highConfidenceIds)}
              >
                Accept ≥90% ({highConfidenceIds.length})
              </Button>
            )}
            <Button
              type="button"
              size="sm"
              disabled={busy || selectedIds.size === 0}
              onClick={() => void handleApply(Array.from(selectedIds))}
              className="gap-1.5"
            >
              {busy ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <CheckCircle2 className="h-3.5 w-3.5" />
              )}
              Apply Selected ({selectedIds.size})
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
