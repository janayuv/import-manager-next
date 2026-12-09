import * as React from 'react';
import { Link } from 'react-router-dom';
import { toast } from 'sonner';
import {
  AlertTriangle,
  Clock,
  ExternalLink,
  History,
  Loader2,
  MessageSquarePlus,
  Ship,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { EmptyState, ErrorState, LoadingState } from '@/components/ui/state-view';
import {
  workflowService,
  type ExceptionCase,
  type ExceptionCaseDetails,
} from '@/services/workflow-service';
import {
  exceptionStatusBadgeVariant,
  formatExceptionLabel,
  formatSlaCountdown,
  priorityBadgeVariant,
} from './operations-utils';

interface ExceptionDetailDialogProps {
  exceptionCase: ExceptionCase | null;
  canMutate: boolean;
  onClose: () => void;
  onUpdated: () => Promise<void>;
}

export function ExceptionDetailDialog({
  exceptionCase,
  canMutate,
  onClose,
  onUpdated,
}: ExceptionDetailDialogProps) {
  const [details, setDetails] = React.useState<ExceptionCaseDetails | null>(null);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [noteInput, setNoteInput] = React.useState('');
  const [savingNote, setSavingNote] = React.useState(false);

  const loadDetails = React.useCallback(async (caseId: string) => {
    setLoading(true);
    setError(null);
    try {
      const data = await workflowService.getExceptionDetails(caseId);
      setDetails(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load exception timeline');
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    if (!exceptionCase) {
      setDetails(null);
      setNoteInput('');
      return;
    }
    void loadDetails(exceptionCase.id);
  }, [exceptionCase, loadDetails]);

  const handleAddNote = async () => {
    if (!exceptionCase || !noteInput.trim()) return;
    setSavingNote(true);
    try {
      await workflowService.addExceptionNote(exceptionCase.id, noteInput.trim());
      setNoteInput('');
      toast.success('Exception note saved');
      await Promise.all([loadDetails(exceptionCase.id), onUpdated()]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save note');
    } finally {
      setSavingNote(false);
    }
  };

  const activeCase = details?.case ?? exceptionCase;
  const countdown = activeCase ? formatSlaCountdown(activeCase.slaDeadline, activeCase.status) : null;

  return (
    <Dialog open={Boolean(exceptionCase)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[85vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex flex-wrap items-center gap-2">
            <span>{activeCase ? formatExceptionLabel(activeCase.exceptionType) : 'Exception Details'}</span>
            {activeCase && (
              <>
                <Badge variant={priorityBadgeVariant(activeCase.priority)}>{activeCase.priority}</Badge>
                <Badge variant={exceptionStatusBadgeVariant(activeCase.status)}>{activeCase.status}</Badge>
              </>
            )}
          </DialogTitle>
          <DialogDescription>
            {activeCase
              ? `Case ${activeCase.id} • Entity ${activeCase.entityId}`
              : 'Lifecycle history, notes, and SLA escalations.'}
          </DialogDescription>
        </DialogHeader>

        {loading && !details ? (
          <LoadingState label="Loading exception case timeline..." className="min-h-[160px]" />
        ) : error ? (
          <ErrorState
            message={error}
            onRetry={exceptionCase ? () => void loadDetails(exceptionCase.id) : undefined}
          />
        ) : activeCase ? (
          <div className="space-y-4 text-sm">
            {/* Shipment & SLA Context Strip */}
            <div className="grid gap-3 rounded-lg border border-border bg-surface-elevated p-3 sm:grid-cols-2">
              <div className="space-y-1 text-xs">
                <div className="flex items-center gap-1.5 font-semibold text-foreground">
                  <Ship className="h-3.5 w-3.5 text-primary" />
                  Shipment Context
                </div>
                <div className="text-muted-foreground">
                  Invoice: <strong className="text-foreground">{activeCase.invoiceNumber || activeCase.entityId}</strong>
                </div>
                {activeCase.supplierName && (
                  <div className="text-muted-foreground">
                    Supplier: <strong className="text-foreground">{activeCase.supplierName}</strong>
                  </div>
                )}
                {activeCase.shipmentStatus && (
                  <div className="text-muted-foreground">
                    Stage: <span className="font-mono text-foreground">{activeCase.shipmentStatus}</span>
                    {activeCase.shipmentEta ? ` • ETA ${activeCase.shipmentEta}` : ''}
                  </div>
                )}
                <Link
                  to="/shipments"
                  className="inline-flex items-center gap-1 pt-0.5 font-medium text-primary hover:underline"
                >
                  Open Shipments Registry
                  <ExternalLink className="h-3 w-3" />
                </Link>
              </div>

              <div className="space-y-1 text-xs">
                <div className="flex items-center gap-1.5 font-semibold text-foreground">
                  <Clock className="h-3.5 w-3.5 text-warning" />
                  SLA &amp; Ownership
                </div>
                <div className="flex items-center gap-2">
                  <Badge variant={activeCase.slaStatus === 'BREACHED' ? 'destructive' : 'outline'}>
                    {activeCase.slaStatus}
                  </Badge>
                  {countdown && (
                    <span className={countdown.isOverdue ? 'font-medium text-destructive' : 'text-muted-foreground'}>
                      {countdown.label}
                    </span>
                  )}
                </div>
                <div className="text-muted-foreground">
                  Deadline: <span className="font-mono text-foreground">{activeCase.slaDeadline || '—'}</span>
                </div>
                <div className="text-muted-foreground">
                  Assigned: <strong className="text-foreground">{activeCase.assignedTo || 'Unassigned'}</strong>
                </div>
                {activeCase.resolvedBy && (
                  <div className="text-muted-foreground">
                    Closed by <strong className="text-foreground">{activeCase.resolvedBy}</strong> at {activeCase.resolvedAt}
                  </div>
                )}
              </div>
            </div>

            {/* Add Investigation Note */}
            {canMutate && (
              <div className="flex gap-2">
                <Input
                  aria-label="Add exception investigation note"
                  value={noteInput}
                  onChange={(e) => setNoteInput(e.target.value)}
                  placeholder="Attach an investigation note to this exception..."
                />
                <Button
                  variant="secondary"
                  disabled={savingNote || !noteInput.trim()}
                  onClick={() => void handleAddNote()}
                >
                  {savingNote ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <MessageSquarePlus className="h-4 w-4" />
                  )}
                  Add Note
                </Button>
              </div>
            )}

            {/* Notes */}
            <div className="space-y-2">
              <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                Investigation Notes ({details?.notes.length ?? 0})
              </h3>
              {(details?.notes.length ?? 0) === 0 ? (
                <EmptyState title="No notes recorded" description="Attach investigation findings above." className="py-5" />
              ) : (
                <div className="space-y-2">
                  {details!.notes.map((n) => (
                    <div key={n.noteId} className="rounded-md border border-border bg-card p-2.5 text-xs">
                      <div className="mb-1 flex items-center justify-between text-muted-foreground">
                        <span className="font-semibold text-foreground">{n.userId}</span>
                        <span>{n.createdAt}</span>
                      </div>
                      <p className="text-foreground">{n.noteText}</p>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {/* Escalations */}
            {(details?.escalations.length ?? 0) > 0 && (
              <div className="space-y-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  SLA Escalations ({details!.escalations.length})
                </h3>
                <div className="space-y-1.5">
                  {details!.escalations.map((esc) => (
                    <div
                      key={esc.id}
                      className="flex items-center justify-between rounded-md border border-destructive-border bg-destructive-subtle px-3 py-2 text-xs"
                    >
                      <div className="flex items-center gap-2">
                        <AlertTriangle className="h-3.5 w-3.5 text-destructive" />
                        <span className="font-medium text-foreground">
                          Level {esc.escalationLevel} &rarr; {esc.notifyRole}
                        </span>
                        <span className="text-muted-foreground">{esc.details}</span>
                      </div>
                      <span className="text-muted-foreground">{esc.createdAt}</span>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Lifecycle Timeline */}
            <div className="space-y-2">
              <h3 className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                <History className="h-3.5 w-3.5" />
                Lifecycle Events ({details?.lifecycle.length ?? 0})
              </h3>
              {(details?.lifecycle.length ?? 0) === 0 ? (
                <p className="text-xs text-muted-foreground">No lifecycle transitions logged yet.</p>
              ) : (
                <div className="space-y-1.5 border-l-2 border-border pl-3">
                  {details!.lifecycle.map((ev) => (
                    <div key={ev.id} className="flex flex-wrap items-center justify-between gap-2 text-xs">
                      <div>
                        <Badge variant="outline" className="mr-2 text-[10px]">
                          {ev.eventType}
                        </Badge>
                        <span className="text-foreground">{ev.details}</span>
                        {ev.userId && (
                          <span className="ml-1.5 text-muted-foreground">by {ev.userId}</span>
                        )}
                      </div>
                      <span className="text-muted-foreground tabular-nums">{ev.createdAt}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}
