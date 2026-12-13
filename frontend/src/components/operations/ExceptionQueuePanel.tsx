import * as React from 'react';
import { Link } from 'react-router-dom';
import {
  CheckCircle2,
  Clock,
  ExternalLink,
  FilterX,
  Loader2,
  PlayCircle,
  Search,
  Slash,
} from 'lucide-react';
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
import { NativeSelect } from '@/components/ui/native-select';
import { EmptyState, StatusBanner } from '@/components/ui/state-view';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import { useModuleSettings } from '@/contexts/ThemeContext';
import type { ExceptionCase } from '@/services/workflow-service';
import {
  exceptionStatusBadgeVariant,
  formatExceptionLabel,
  formatSlaCountdown,
  priorityBadgeVariant,
} from './operations-utils';

interface ExceptionQueuePanelProps {
  exceptions: ExceptionCase[];
  canMutate: boolean;
  restoreLocked: boolean;
  onTransition: (caseId: string, newStatus: string, noteText: string) => Promise<void>;
  onSelectCase?: (ex: ExceptionCase) => void;
}

export function ExceptionQueuePanel({
  exceptions,
  canMutate,
  restoreLocked,
  onTransition,
  onSelectCase,
}: ExceptionQueuePanelProps) {
  const { itemsPerPage: pageSize } = useModuleSettings('operationsCenter');
  const [page, setPage] = React.useState(1);
  const [searchQuery, setSearchQuery] = React.useState('');
  const [statusFilter, setStatusFilter] = React.useState<'ACTIVE' | 'ALL' | string>('ACTIVE');
  const [priorityFilter, setPriorityFilter] = React.useState('ALL');
  const [typeFilter, setTypeFilter] = React.useState('ALL');
  const [slaFilter, setSlaFilter] = React.useState('ALL');

  const [busyCaseId, setBusyCaseId] = React.useState<string | null>(null);
  const [dialogTarget, setDialogTarget] = React.useState<{
    ex: ExceptionCase;
    targetStatus: 'RESOLVED' | 'IGNORED';
  } | null>(null);
  const [transitionNote, setTransitionNote] = React.useState('');

  const filtered = React.useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return exceptions.filter((ex) => {
      if (statusFilter === 'ACTIVE') {
        if (ex.status !== 'OPEN' && ex.status !== 'IN_PROGRESS') return false;
      } else if (statusFilter !== 'ALL' && ex.status !== statusFilter) {
        return false;
      }
      if (priorityFilter !== 'ALL' && ex.priority !== priorityFilter) return false;
      if (typeFilter !== 'ALL' && ex.exceptionType !== typeFilter) return false;
      if (slaFilter !== 'ALL' && ex.slaStatus !== slaFilter) return false;
      if (q) {
        const hay = `${ex.entityId} ${ex.invoiceNumber ?? ''} ${ex.supplierName ?? ''} ${ex.exceptionType} ${ex.assignedTo} ${ex.id}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [exceptions, searchQuery, statusFilter, priorityFilter, typeFilter, slaFilter]);

  React.useEffect(() => {
    setPage(1);
  }, [pageSize, searchQuery, statusFilter, priorityFilter, typeFilter, slaFilter]);

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const safePage = Math.min(page, totalPages);
  const paged = React.useMemo(() => {
    const start = (safePage - 1) * pageSize;
    return filtered.slice(start, start + pageSize);
  }, [filtered, safePage, pageSize]);

  const hasFilters =
    searchQuery.trim() !== '' ||
    statusFilter !== 'ACTIVE' ||
    priorityFilter !== 'ALL' ||
    typeFilter !== 'ALL' ||
    slaFilter !== 'ALL';

  const handleStart = async (ex: ExceptionCase) => {
    setBusyCaseId(ex.id);
    try {
      await onTransition(ex.id, 'IN_PROGRESS', 'Investigation started via Operations Center');
    } finally {
      setBusyCaseId(null);
    }
  };

  const openTerminalDialog = (ex: ExceptionCase, targetStatus: 'RESOLVED' | 'IGNORED') => {
    setDialogTarget({ ex, targetStatus });
    setTransitionNote(
      targetStatus === 'RESOLVED'
        ? 'Verified shipment & customs records and cleared exception.'
        : 'Marked ignored after operational review.',
    );
  };

  const handleConfirmTerminal = async () => {
    if (!dialogTarget) return;
    const { ex, targetStatus } = dialogTarget;
    setBusyCaseId(ex.id);
    try {
      await onTransition(ex.id, targetStatus, transitionNote.trim());
      setDialogTarget(null);
      setTransitionNote('');
    } finally {
      setBusyCaseId(null);
    }
  };

  return (
    <>
      <Card>
        <CardHeader className="space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <CardTitle>Shipment &amp; Customs Exception Queue</CardTitle>
              <CardDescription>
                Adaptive SLAs (4h Critical, 12h High, 24h Medium, 72h Low) across ETA, BOE, and Expense checks.
              </CardDescription>
            </div>
            <Badge variant="outline" className="tabular-nums">
              Showing {filtered.length} of {exceptions.length}
            </Badge>
          </div>

          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-6">
            <div className="relative lg:col-span-2">
              <Search className="pointer-events-none absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
              <Input
                aria-label="Search exceptions"
                className="pl-8"
                placeholder="Search shipment ID, assignee, case..."
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
              />
            </div>
            <NativeSelect
              aria-label="Filter by exception status"
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
            >
              <option value="ACTIVE">Active (Open &amp; In Progress)</option>
              <option value="ALL">All Statuses</option>
              <option value="OPEN">Open</option>
              <option value="IN_PROGRESS">In Progress</option>
              <option value="RESOLVED">Resolved</option>
              <option value="IGNORED">Ignored</option>
            </NativeSelect>
            <NativeSelect
              aria-label="Filter by priority"
              value={priorityFilter}
              onChange={(e) => setPriorityFilter(e.target.value)}
            >
              <option value="ALL">All Priorities</option>
              <option value="CRITICAL">Critical</option>
              <option value="HIGH">High</option>
              <option value="MEDIUM">Medium</option>
              <option value="LOW">Low</option>
            </NativeSelect>
            <NativeSelect
              aria-label="Filter by exception type"
              value={typeFilter}
              onChange={(e) => setTypeFilter(e.target.value)}
            >
              <option value="ALL">All Types</option>
              <option value="OVERDUE_ETA">Overdue ETA</option>
              <option value="MISSING_BOE">Missing BOE</option>
              <option value="MISSING_EXPENSE">Missing Expense</option>
            </NativeSelect>
            <div className="flex gap-2">
              <NativeSelect
                aria-label="Filter by SLA status"
                value={slaFilter}
                onChange={(e) => setSlaFilter(e.target.value)}
              >
                <option value="ALL">All SLAs</option>
                <option value="BREACHED">Breached</option>
                <option value="ON_TIME">On Time</option>
              </NativeSelect>
              {hasFilters && (
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  title="Clear filters"
                  aria-label="Clear exception filters"
                  onClick={() => {
                    setSearchQuery('');
                    setStatusFilter('ACTIVE');
                    setPriorityFilter('ALL');
                    setTypeFilter('ALL');
                    setSlaFilter('ALL');
                  }}
                >
                  <FilterX className="h-4 w-4" />
                </Button>
              )}
            </div>
          </div>
        </CardHeader>

        <CardContent>
          {filtered.length === 0 ? (
            <EmptyState
              title="No matching exception cases"
              description={
                exceptions.length === 0
                  ? 'Run an Exception Scan to check active shipments for overdue ETAs, missing BOEs, or missing expenses.'
                  : 'Adjust your status, priority, or SLA filters to view other exception cases.'
              }
              action={
                hasFilters ? (
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setSearchQuery('');
                      setStatusFilter('ALL');
                      setPriorityFilter('ALL');
                      setTypeFilter('ALL');
                      setSlaFilter('ALL');
                    }}
                  >
                    Show All Exceptions
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Exception</TableHead>
                  <TableHead>Entity</TableHead>
                  <TableHead>Priority</TableHead>
                  <TableHead>Assignee</TableHead>
                  <TableHead>SLA Window</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead stickyActions className="text-right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {paged.map((ex) => {
                  const countdown = formatSlaCountdown(ex.slaDeadline, ex.status);
                  const isClosed = ex.status === 'RESOLVED' || ex.status === 'IGNORED';
                  const isBusy = busyCaseId === ex.id;

                  return (
                    <TableRow key={ex.id}>
                      <TableCell>
                        <div className="font-medium text-foreground">
                          {formatExceptionLabel(ex.exceptionType)}
                        </div>
                        <div className="font-mono text-[11px] text-muted-foreground">
                          {ex.exceptionType}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="space-y-0.5">
                          <div className="flex items-center gap-1.5">
                            <span className="font-medium text-foreground">
                              {ex.invoiceNumber || ex.entityId}
                            </span>
                            <Link
                              to="/shipments"
                              className="text-muted-foreground hover:text-primary"
                              title="Open Shipments Registry"
                              aria-label={`Open shipments for ${ex.entityId}`}
                            >
                              <ExternalLink className="h-3.5 w-3.5" />
                            </Link>
                          </div>
                          <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                            {ex.invoiceNumber && <span className="font-mono">{ex.entityId}</span>}
                            {ex.supplierName && <span>&bull; {ex.supplierName}</span>}
                            {ex.shipmentStatus && <span>&bull; {ex.shipmentStatus}</span>}
                          </div>
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge variant={priorityBadgeVariant(ex.priority)}>{ex.priority}</Badge>
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {ex.assignedTo || 'Unassigned'}
                      </TableCell>
                      <TableCell>
                        <div className="flex flex-col gap-1">
                          <Badge variant={ex.slaStatus === 'BREACHED' ? 'destructive' : 'outline'}>
                            {ex.slaStatus}
                          </Badge>
                          <span
                            className={`flex items-center gap-1 text-[11px] tabular-nums ${
                              countdown.isOverdue || ex.slaStatus === 'BREACHED'
                                ? 'font-medium text-destructive'
                                : 'text-muted-foreground'
                            }`}
                          >
                            <Clock className="h-3 w-3" />
                            {countdown.label}
                          </span>
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge variant={exceptionStatusBadgeVariant(ex.status)}>{ex.status}</Badge>
                      </TableCell>
                      <TableCell className="text-right">
                        <div className="flex justify-end gap-1.5">
                          {onSelectCase && (
                            <Button
                              size="sm"
                              variant="ghost"
                              onClick={() => onSelectCase(ex)}
                            >
                              Details
                            </Button>
                          )}
                          {!isClosed && ex.status === 'OPEN' && (
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={!canMutate || restoreLocked || isBusy}
                              onClick={() => void handleStart(ex)}
                            >
                              {isBusy ? (
                                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                              ) : (
                                <PlayCircle className="h-3.5 w-3.5" />
                              )}
                              Start
                            </Button>
                          )}
                          {!isClosed && (
                            <>
                              <Button
                                size="sm"
                                variant="outline"
                                disabled={!canMutate || restoreLocked || isBusy}
                                onClick={() => openTerminalDialog(ex, 'RESOLVED')}
                              >
                                <CheckCircle2 className="h-3.5 w-3.5 text-success" />
                                Resolve
                              </Button>
                              <Button
                                size="sm"
                                variant="ghost"
                                disabled={!canMutate || restoreLocked || isBusy}
                                onClick={() => openTerminalDialog(ex, 'IGNORED')}
                              >
                                <Slash className="h-3.5 w-3.5" />
                                Ignore
                              </Button>
                            </>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          )}

          {filtered.length > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-2 text-sm text-muted-foreground pt-4">
              <span>
                Showing {(safePage - 1) * pageSize + 1} to {Math.min(safePage * pageSize, filtered.length)} of{' '}
                {filtered.length} exceptions (Page {safePage} of {totalPages})
              </span>
              <div className="flex gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={safePage <= 1}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  Previous
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={safePage >= totalPages}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  Next
                </Button>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <Dialog open={Boolean(dialogTarget)} onOpenChange={(open) => !open && setDialogTarget(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {dialogTarget?.targetStatus === 'RESOLVED'
                ? 'Resolve Exception Case'
                : 'Ignore Exception Case'}
            </DialogTitle>
            <DialogDescription>
              {dialogTarget
                ? `${formatExceptionLabel(dialogTarget.ex.exceptionType)} on ${dialogTarget.ex.entityId}`
                : ''}
            </DialogDescription>
          </DialogHeader>

          <StatusBanner
            variant="warning"
            title="Terminal state transition"
            description="Resolved and Ignored exception cases cannot be reopened back to Open or In Progress."
          />

          <div className="space-y-2">
            <Label htmlFor="exception-transition-note">Resolution / Audit Note</Label>
            <Textarea
              id="exception-transition-note"
              rows={3}
              value={transitionNote}
              onChange={(e) => setTransitionNote(e.target.value)}
              placeholder="Document verification details or reason for ignoring..."
            />
          </div>

          <DialogFooter>
            <Button variant="outline" onClick={() => setDialogTarget(null)}>
              Cancel
            </Button>
            <Button
              variant={dialogTarget?.targetStatus === 'IGNORED' ? 'destructive' : 'default'}
              disabled={busyCaseId !== null || transitionNote.trim().length < 5}
              onClick={() => void handleConfirmTerminal()}
            >
              {busyCaseId !== null && <Loader2 className="h-4 w-4 animate-spin" />}
              Confirm {dialogTarget?.targetStatus === 'RESOLVED' ? 'Resolve' : 'Ignore'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
