import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Code2,
  Download,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldCheck,
  Stethoscope,
} from 'lucide-react';
import { toast } from 'sonner';
import { TallyAIDiagnosisDialog } from '@/components/tally/TallyAIDiagnosisDialog';
import { Badge, type BadgeProps } from '@/components/ui/badge';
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { EmptyState, LoadingState, StatusBanner } from '@/components/ui/state-view';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import { useAuth } from '@/contexts/AuthContext';
import { isWaitingForCompanySwitchError } from '@/components/tally/tally-mapping-helpers';
import {
  tallyService,
  type TallyExpenseLog,
  type TallyVoucherLog,
} from '@/services/tally-service';

export type TallyAuditLogScope = 'shipment' | 'expense';

type AuditLogEntry =
  | { scope: 'shipment'; data: TallyVoucherLog }
  | { scope: 'expense'; data: TallyExpenseLog };

const LOG_STATUS_VARIANTS: Record<string, BadgeProps['variant']> = {
  PUSHED: 'success',
  MANUAL_DONE: 'info',
  PUSHING: 'info',
  UNKNOWN: 'warning',
  INCIDENT: 'destructive',
  FAILED: 'destructive',
  XML_EXPORTED: 'secondary',
  RESET: 'outline',
};

const ALL_STATUSES = [
  'ALL',
  'PUSHED',
  'MANUAL_DONE',
  'PUSHING',
  'UNKNOWN',
  'INCIDENT',
  'FAILED',
  'XML_EXPORTED',
  'RESET',
] as const;

function downloadXmlText(fileName: string, content: string) {
  const blob = new Blob([content], { type: 'application/xml;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = fileName;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export interface TallyAuditLogTabProps {
  shipmentId?: string;
  initialScope?: TallyAuditLogScope;
  onCompanySwitchWaitDetected?: () => void;
}

export function TallyAuditLogTab({
  shipmentId = '',
  initialScope = 'shipment',
  onCompanySwitchWaitDetected,
}: TallyAuditLogTabProps) {
  const { hasPermission } = useAuth();
  const canEdit = hasPermission('tally.push');

  const [scope, setScope] = React.useState<TallyAuditLogScope>(
    shipmentId ? 'shipment' : initialScope,
  );
  const [logs, setLogs] = React.useState<AuditLogEntry[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [search, setSearch] = React.useState('');
  const [statusFilter, setStatusFilter] = React.useState<string>('ALL');
  const [busyLogId, setBusyLogId] = React.useState<string | null>(null);

  const [xmlLog, setXmlLog] = React.useState<AuditLogEntry | null>(null);
  const [resetTarget, setResetTarget] = React.useState<AuditLogEntry | null>(null);
  const [resetReason, setResetReason] = React.useState('');
  const [resetting, setResetting] = React.useState(false);
  const [diagTarget, setDiagTarget] = React.useState<{ logKind: 'SHIPMENT' | 'EXPENSE'; logId: string } | null>(null);
  const [undoTarget, setUndoTarget] = React.useState<AuditLogEntry | null>(null);
  const [undoReason, setUndoReason] = React.useState('');
  const [undoing, setUndoing] = React.useState(false);

  const loadSeqRef = React.useRef(0);

  const loadLogs = React.useCallback(async () => {
    const seq = ++loadSeqRef.current;
    setLoading(true);
    setLoadError(null);
    try {
      if (scope === 'expense') {
        const rows = await tallyService.listExpensePushLogs('');
        if (seq !== loadSeqRef.current) return;
        setLogs((rows ?? []).map((data) => ({ scope: 'expense', data })));
      } else {
        const rows = await tallyService.listPushLogs(shipmentId);
        if (seq !== loadSeqRef.current) return;
        setLogs((rows ?? []).map((data) => ({ scope: 'shipment', data })));
      }
    } catch (err) {
      if (seq !== loadSeqRef.current) return;
      const msg = err instanceof Error ? err.message : String(err);
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      setLoadError(msg);
    } finally {
      if (seq === loadSeqRef.current) {
        setLoading(false);
      }
    }
  }, [onCompanySwitchWaitDetected, scope, shipmentId]);

  React.useEffect(() => {
    void loadLogs();
  }, [loadLogs]);

  const handleScopeChange = (nextScope: TallyAuditLogScope) => {
    if (nextScope === scope) return;
    setXmlLog(null);
    setResetTarget(null);
    setResetReason('');
    setUndoTarget(null);
    setUndoReason('');
    setLogs([]);
    setScope(nextScope);
  };

  const filteredLogs = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    return logs.filter((entry) => {
      const row = entry.data;
      if (statusFilter !== 'ALL' && row.status !== statusFilter) {
        return false;
      }
      if (!q) return true;
      const extraFields =
        entry.scope === 'expense'
          ? [
              entry.data.expenseInvoiceId,
              entry.data.vendorRefNo,
              entry.data.chaRefNo,
              entry.data.partyLedgerName,
            ]
          : [entry.data.boeRefNo];
      const hay = [
        row.shipmentId,
        row.remoteId,
        row.primaryRefNo,
        row.voucherType,
        row.entryKind,
        row.tallyVoucherNumber,
        row.tallyMasterId,
        row.status,
        row.pushedBy,
        ...extraFields,
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [logs, search, statusFilter]);

  const handleVerify = async (entry: AuditLogEntry) => {
    if (!canEdit) return;
    setBusyLogId(entry.data.id);
    try {
      const res =
        entry.scope === 'expense'
          ? await tallyService.verifyExpensePushStatus(entry.data.id)
          : await tallyService.verifyPushStatus(entry.data.id);
      if (res.currentStatus === 'PUSHED') {
        toast.success(res.message || `Verified in Tally (${res.tallyVoucherNumber || res.remoteId})`);
      } else if (res.currentStatus === 'FAILED') {
        toast.info(res.message || 'Voucher not found in Tally; lock released.');
      } else {
        toast.warning(res.message || `Status: ${res.currentStatus}`);
      }
      await loadLogs();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyLogId(null);
    }
  };

  const openResetDialog = (entry: AuditLogEntry) => {
    setResetTarget(entry);
    setResetReason('');
  };

  const handleConfirmReset = async () => {
    if (!resetTarget || !canEdit) return;
    const trimmed = resetReason.trim();
    if (!trimmed) {
      toast.error('Reset reason is required.');
      return;
    }
    setResetting(true);
    try {
      if (resetTarget.scope === 'expense') {
        await tallyService.resetExpensePushLock(resetTarget.data.id, trimmed);
      } else {
        await tallyService.resetPushLock(resetTarget.data.id, trimmed);
      }
      toast.success('Push lock reset to RESET after verifying voucher absence in Tally.');
      setResetTarget(null);
      setResetReason('');
      await loadLogs();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setResetting(false);
    }
  };

  const openUndoDialog = (entry: AuditLogEntry) => {
    setUndoTarget(entry);
    setUndoReason('');
  };

  const handleConfirmUndo = async () => {
    if (!undoTarget || !canEdit) return;
    const trimmed = undoReason.trim();
    if (!trimmed) {
      toast.error('Undo reason is required.');
      return;
    }
    setUndoing(true);
    try {
      if (undoTarget.scope === 'expense') {
        await tallyService.undoExpenseManualDone(undoTarget.data.id, trimmed);
      } else {
        await tallyService.undoManualEntryDone(undoTarget.data.id, trimmed);
      }
      toast.success('Manual Tally entry mark undone.');
      setUndoTarget(null);
      setUndoReason('');
      await loadLogs();
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        onCompanySwitchWaitDetected?.();
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setUndoing(false);
    }
  };

  return (
    <Card>
      <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle>Tally Push History &amp; Audit Log</CardTitle>
          <CardDescription>
            Immutable audit trail of all XML exports, live Tally pushes, unresolved timeouts, and lock resets.
          </CardDescription>
        </div>
        <div className="flex flex-wrap items-center gap-2 self-start sm:self-auto">
          {!shipmentId && (
            <div
              className="inline-flex rounded-md border border-border bg-muted p-0.5"
              role="group"
              aria-label="Audit log scope"
            >
              <Button
                type="button"
                size="sm"
                variant={scope === 'shipment' ? 'default' : 'ghost'}
                aria-pressed={scope === 'shipment'}
                onClick={() => handleScopeChange('shipment')}
                className="h-7 px-3 text-xs"
              >
                Shipment Logs
              </Button>
              <Button
                type="button"
                size="sm"
                variant={scope === 'expense' ? 'default' : 'ghost'}
                aria-pressed={scope === 'expense'}
                onClick={() => handleScopeChange('expense')}
                className="h-7 px-3 text-xs"
              >
                Expense Logs
              </Button>
            </div>
          )}
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void loadLogs()}
            disabled={loading}
            className="gap-1.5"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            Refresh
          </Button>
        </div>
      </CardHeader>

      <CardContent className="space-y-4">
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div className="relative flex-1 max-w-sm">
            <Search className="pointer-events-none absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={
                scope === 'expense'
                  ? 'Filter by Ref No, Vendor/CHA Ref, Party, Remote ID, Voucher No...'
                  : 'Filter by Ref No, Remote ID, Voucher No, Shipment...'
              }
              aria-label="Filter push logs"
              className="pl-8"
            />
          </div>
          <div className="flex items-center gap-2">
            <Label htmlFor="tally-log-status-filter" className="text-xs text-muted-foreground">
              Status
            </Label>
            <Select value={statusFilter} onValueChange={setStatusFilter}>
              <SelectTrigger id="tally-log-status-filter" className="w-40" aria-label="Filter by status">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {ALL_STATUSES.map((st) => (
                  <SelectItem key={st} value={st}>
                    {st === 'ALL' ? 'All Statuses' : st}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        {loadError && (
          <StatusBanner
            variant="destructive"
            title="Failed to load Tally push logs"
            description={loadError}
          />
        )}

        {loading ? (
          <LoadingState label="Loading Tally audit logs..." />
        ) : filteredLogs.length === 0 ? (
          <EmptyState
            title={
              scope === 'expense'
                ? 'No Tally expense voucher logs found'
                : 'No Tally voucher logs found'
            }
            description="Exported XMLs and live voucher pushes will appear here with full status tracking."
          />
        ) : (
          <div className="rounded-md border border-border overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Kind / Voucher</TableHead>
                  <TableHead>Date &amp; Amount</TableHead>
                  <TableHead>References &amp; Remote ID</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Tally Vch No / MasterID</TableHead>
                  <TableHead>Pushed By</TableHead>
                  <TableHead className="text-right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {filteredLogs.map((entry) => {
                  const log = entry.data;
                  const canVerify =
                    log.status === 'UNKNOWN' ||
                    log.status === 'INCIDENT' ||
                    log.status === 'XML_EXPORTED';
                  const canReset = log.status === 'PUSHED' || log.status === 'INCIDENT';
                  const canUndoManual = log.status === 'MANUAL_DONE';
                  const isBusy = busyLogId === log.id;
                  return (
                    <TableRow key={`${entry.scope}-${log.id}`}>
                      <TableCell className="align-top">
                        <div className="font-medium text-xs">{log.entryKind}</div>
                        <div className="text-xs text-muted-foreground">{log.voucherType}</div>
                        {entry.scope === 'expense' && entry.data.partyLedgerName && (
                          <div className="text-[11px] text-muted-foreground">
                            Party: {entry.data.partyLedgerName}
                          </div>
                        )}
                      </TableCell>
                      <TableCell className="align-top whitespace-nowrap">
                        <div className="text-xs font-medium">{log.voucherDate || '—'}</div>
                        <div className="text-xs font-mono text-muted-foreground">
                          ₹{Number(log.totalAmountInr || 0).toLocaleString('en-IN')}
                        </div>
                      </TableCell>
                      <TableCell className="align-top">
                        <div className="text-xs font-medium">{log.primaryRefNo || '—'}</div>
                        {entry.scope === 'shipment' && entry.data.boeRefNo && (
                          <div className="text-[11px] text-muted-foreground">
                            BOE Ref: {entry.data.boeRefNo}
                          </div>
                        )}
                        {entry.scope === 'expense' && entry.data.vendorRefNo && (
                          <div className="text-[11px] text-muted-foreground">
                            Vendor Ref: {entry.data.vendorRefNo}
                          </div>
                        )}
                        {entry.scope === 'expense' && entry.data.chaRefNo && (
                          <div className="text-[11px] text-muted-foreground">
                            CHA Ref: {entry.data.chaRefNo}
                            {entry.data.chaRefTypeUsed ? ` (${entry.data.chaRefTypeUsed})` : ''}
                          </div>
                        )}
                        <div className="text-[11px] font-mono text-muted-foreground">{log.remoteId}</div>
                      </TableCell>
                      <TableCell className="align-top">
                        <Badge variant={LOG_STATUS_VARIANTS[log.status] ?? 'outline'}>
                          {log.status}
                        </Badge>
                        {log.errorMessage && (
                          <p className="mt-1 max-w-[240px] text-[11px] text-destructive break-words">
                            {log.errorMessage}
                          </p>
                        )}
                        {log.status === 'RESET' && log.resetReason && (
                          <p className="mt-1 max-w-[240px] text-[11px] text-muted-foreground break-words">
                            Reset: {log.resetReason}
                          </p>
                        )}
                      </TableCell>
                      <TableCell className="align-top text-xs font-mono">
                        <div>{log.tallyVoucherNumber || '—'}</div>
                        {log.tallyMasterId && (
                          <div className="text-[11px] text-muted-foreground">MID: {log.tallyMasterId}</div>
                        )}
                      </TableCell>
                      <TableCell className="align-top text-xs">
                        <div>{log.pushedBy || '—'}</div>
                        <div className="text-[11px] text-muted-foreground">{log.pushedAt || '—'}</div>
                      </TableCell>
                      <TableCell className="align-top text-right">
                        <div className="flex flex-wrap justify-end gap-1.5">
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            onClick={() => setXmlLog(entry)}
                            className="h-7 gap-1 px-2 text-xs"
                          >
                            <Code2 className="h-3.5 w-3.5" />
                            View XML
                          </Button>
                          {(log.status === 'FAILED' || log.status === 'INCIDENT' || log.status === 'UNKNOWN') &&
                            typeof tallyService?.diagnoseLogError === 'function' && (
                              <Button
                                type="button"
                                variant="outline"
                                size="sm"
                                onClick={() =>
                                  setDiagTarget({
                                    logKind: entry.scope === 'expense' ? 'EXPENSE' : 'SHIPMENT',
                                    logId: log.id,
                                  })
                                }
                                className="h-7 gap-1 px-2 text-xs"
                              >
                                <Stethoscope className="h-3.5 w-3.5 text-primary" />
                                Diagnose
                              </Button>
                            )}
                          {canVerify && (
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              disabled={!canEdit || isBusy}
                              onClick={() => void handleVerify(entry)}
                              className="h-7 gap-1 px-2 text-xs"
                            >
                              {isBusy ? (
                                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                              ) : (
                                <ShieldCheck className="h-3.5 w-3.5" />
                              )}
                              Verify in Tally
                            </Button>
                          )}
                          {canReset && (
                            <Button
                              type="button"
                              variant="destructive"
                              size="sm"
                              disabled={!canEdit || isBusy}
                              onClick={() => openResetDialog(entry)}
                              className="h-7 gap-1 px-2 text-xs"
                            >
                              <RotateCcw className="h-3.5 w-3.5" />
                              Reset Push Lock
                            </Button>
                          )}
                          {canUndoManual && (
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              disabled={!canEdit || isBusy}
                              onClick={() => openUndoDialog(entry)}
                              className="h-7 gap-1 px-2 text-xs"
                            >
                              <RotateCcw className="h-3.5 w-3.5" />
                              Undo Manual
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>

      {/* XML Viewer / Download Dialog */}
      <Dialog open={Boolean(xmlLog)} onOpenChange={(open) => !open && setXmlLog(null)}>
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Code2 className="h-4 w-4 text-primary" />
              Voucher XML Payload
            </DialogTitle>
            <DialogDescription>
              {xmlLog
                ? `${xmlLog.data.entryKind} • ${xmlLog.data.remoteId} • Status: ${xmlLog.data.status}`
                : ''}
            </DialogDescription>
          </DialogHeader>
          {xmlLog && (
            <div className="space-y-3">
              {xmlLog.data.status === 'XML_EXPORTED' && (
                <StatusBanner
                  variant="info"
                  title="Offline XML Export"
                  description="Books period not verified (offline XML export). Import into Tally Prime and run Verify in Tally afterward."
                />
              )}
              <div className="space-y-1">
                <Label className="text-xs">Request XML</Label>
                <pre className="max-h-72 overflow-auto rounded-md border border-border bg-muted/40 p-3 font-mono text-[11px] whitespace-pre-wrap break-all">
                  {xmlLog.data.requestXml || '(empty)'}
                </pre>
              </div>
              {xmlLog.data.responseXml && (
                <div className="space-y-1">
                  <Label className="text-xs">Tally Response XML</Label>
                  <pre className="max-h-40 overflow-auto rounded-md border border-border bg-muted/40 p-3 font-mono text-[11px] whitespace-pre-wrap break-all">
                    {xmlLog.data.responseXml}
                  </pre>
                </div>
              )}
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setXmlLog(null)}>
              Close
            </Button>
            {xmlLog?.data.requestXml && (
              <Button
                type="button"
                onClick={() =>
                  downloadXmlText(
                    `${xmlLog.data.remoteId || xmlLog.data.id}.xml`,
                    xmlLog.data.requestXml,
                  )
                }
                className="gap-1.5"
              >
                <Download className="h-4 w-4" />
                Download XML
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Guarded Reset Push Lock Dialog */}
      <Dialog
        open={Boolean(resetTarget)}
        onOpenChange={(open) => {
          if (!open && !resetting) {
            setResetTarget(null);
            setResetReason('');
          }
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <AlertTriangle className="h-4 w-4" />
              Reset Tally Push Lock
            </DialogTitle>
            <DialogDescription>
              This verifies live in Tally Prime that voucher{' '}
              <span className="font-mono font-semibold">{resetTarget?.data.remoteId}</span> is absent,
              then marks this log row as RESET while preserving audit history.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <Label htmlFor="tally-reset-reason">Reason *</Label>
            <Textarea
              id="tally-reset-reason"
              value={resetReason}
              onChange={(e) => setResetReason(e.target.value)}
              placeholder="Explain why the lock is being reset (e.g., deleted in Tally test copy)..."
              rows={3}
            />
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={resetting}
              onClick={() => {
                setResetTarget(null);
                setResetReason('');
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={resetting || resetReason.trim().length === 0}
              onClick={() => void handleConfirmReset()}
              className="gap-1.5"
            >
              {resetting ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <CheckCircle2 className="h-4 w-4" />
              )}
              Confirm Reset
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Undo Manual Entry Done Dialog */}
      <Dialog
        open={Boolean(undoTarget)}
        onOpenChange={(open) => {
          if (!open && !undoing) {
            setUndoTarget(null);
            setUndoReason('');
          }
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <RotateCcw className="h-4 w-4 text-primary" />
              Undo Manual Tally Entry
            </DialogTitle>
            <DialogDescription>
              Reverts the manual completion lock for{' '}
              <span className="font-mono font-semibold">{undoTarget?.data.remoteId}</span>{' '}
              and returns this entry to the Tally Push queue while preserving audit history.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <Label htmlFor="tally-undo-manual-reason">Reason *</Label>
            <Textarea
              id="tally-undo-manual-reason"
              value={undoReason}
              onChange={(e) => setUndoReason(e.target.value)}
              placeholder="Explain why the manual entry mark is being undone..."
              rows={3}
            />
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={undoing}
              onClick={() => {
                setUndoTarget(null);
                setUndoReason('');
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={undoing || undoReason.trim().length === 0}
              onClick={() => void handleConfirmUndo()}
              className="gap-1.5"
            >
              {undoing ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <CheckCircle2 className="h-4 w-4" />
              )}
              Confirm Undo
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <TallyAIDiagnosisDialog
        open={Boolean(diagTarget)}
        onOpenChange={(open) => {
          if (!open) setDiagTarget(null);
        }}
        logKind={diagTarget?.logKind ?? 'SHIPMENT'}
        logId={diagTarget?.logId ?? ''}
      />
    </Card>
  );
}
