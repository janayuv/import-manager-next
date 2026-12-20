import * as React from 'react';
import { Loader2, Sparkles, Stethoscope } from 'lucide-react';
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
  tallyService,
  type TallyAIDiagnosisResult,
} from '@/services/tally-service';

interface TallyAIDiagnosisDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  logKind: 'SHIPMENT' | 'EXPENSE';
  logId: string;
}

export function TallyAIDiagnosisDialog({
  open,
  onOpenChange,
  logKind,
  logId,
}: TallyAIDiagnosisDialogProps) {
  const [loading, setLoading] = React.useState(false);
  const [diagnosis, setDiagnosis] = React.useState<TallyAIDiagnosisResult | null>(null);
  const [errorText, setErrorText] = React.useState('');

  React.useEffect(() => {
    let active = true;
    if (!open || !logId) return;
    if (typeof tallyService?.diagnoseLogError !== 'function') return;
    setLoading(true);
    setErrorText('');
    setDiagnosis(null);
    const maybePromise = tallyService.diagnoseLogError(logKind, logId);
    if (maybePromise && typeof maybePromise.then === 'function') {
      void maybePromise
        .then((res) => {
          if (active) setDiagnosis(res);
        })
        .catch((err) => {
          if (active) {
            setErrorText(err instanceof Error ? err.message : String(err));
          }
        })
        .finally(() => {
          if (active) setLoading(false);
        });
    } else {
      setLoading(false);
    }
    return () => {
      active = false;
    };
  }, [open, logKind, logId]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Stethoscope className="h-4 w-4 text-primary" />
            Tally Error &amp; Incident Doctor
          </DialogTitle>
          <DialogDescription>
            Deterministic XML diagnostics with optional AI troubleshooting guidance.
          </DialogDescription>
        </DialogHeader>

        {loading && (
          <div className="flex items-center justify-center gap-2 py-8 text-sm text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" />
            Analyzing Tally response XML...
          </div>
        )}

        {errorText && (
          <div className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            {errorText}
          </div>
        )}

        {diagnosis && (
          <div className="space-y-3 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="destructive">{diagnosis.status}</Badge>
              <Badge variant="outline">{diagnosis.recommendedAction}</Badge>
              <Badge variant="secondary" className="gap-1">
                {diagnosis.sourceEngine === 'AI' && <Sparkles className="h-3 w-3" />}
                {diagnosis.sourceEngine}
              </Badge>
            </div>
            <div>
              <div className="font-semibold">{diagnosis.rootCause}</div>
              <p className="mt-1 text-xs text-muted-foreground leading-relaxed">
                {diagnosis.explanation}
              </p>
            </div>
            {diagnosis.actionSteps && diagnosis.actionSteps.length > 0 && (
              <div className="rounded-md border bg-muted/30 p-3">
                <div className="mb-1.5 text-xs font-semibold">Recommended Steps</div>
                <ol className="list-decimal space-y-1 pl-4 text-xs text-muted-foreground">
                  {diagnosis.actionSteps.map((step, i) => (
                    <li key={i}>{step}</li>
                  ))}
                </ol>
              </div>
            )}
            {diagnosis.modelUsed && (
              <div className="font-mono text-[11px] text-muted-foreground">
                Model: {diagnosis.modelUsed}
              </div>
            )}
          </div>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
