import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Circle,
  Clock,
  History,
  Loader2,
  MessageSquarePlus,
  ShieldAlert,
  UserCheck,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { NativeSelect } from '@/components/ui/native-select';
import { EmptyState, StatusBanner } from '@/components/ui/state-view';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { cn } from '@/lib/utils';
import {
  workflowService,
  type IncidentDetails,
  type WorkflowIncident,
} from '@/services/workflow-service';
import {
  formatSlaCountdown,
  incidentBorderAccentClass,
  incidentSeverityBadgeVariant,
} from './operations-utils';

interface IncidentResolvePanelProps {
  incidents: WorkflowIncident[];
  defaultAssignee: string;
  canMutate: boolean;
  restoreLocked: boolean;
  recentSignals10m?: number;
  quietWindowEndsAt?: string;
  onAssign: (incidentId: string, assignee: string) => Promise<void>;
  onAddNote: (incidentId: string, noteText: string) => Promise<void>;
  onResolve: (input: {
    incidentId: string;
    resolutionNotes: string;
    skipQuietWindowCheck: boolean;
  }) => Promise<void>;
}

function parseErrorContext(raw?: string): { entityId?: string; message?: string } {
  if (!raw) return {};
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    return {
      entityId: typeof parsed.entityId === 'string' ? parsed.entityId : undefined,
      message: typeof parsed.message === 'string' ? parsed.message : undefined,
    };
  } catch {
    return {};
  }
}

export function IncidentResolvePanel({
  incidents,
  defaultAssignee,
  canMutate,
  restoreLocked,
  recentSignals10m,
  quietWindowEndsAt,
  onAssign,
  onAddNote,
  onResolve,
}: IncidentResolvePanelProps) {
  const [selectedIncidentId, setSelectedIncidentId] = React.useState<string | null>(null);
  const [incidentDetails, setIncidentDetails] = React.useState<IncidentDetails | null>(null);
  const [detailsLoading, setDetailsLoading] = React.useState(false);

  const [statusFilter, setStatusFilter] = React.useState<'ACTIVE' | 'ALL' | string>('ALL');
  const [severityFilter, setSeverityFilter] = React.useState('ALL');

  const [assignee, setAssignee] = React.useState(defaultAssignee || 'ops-lead');
  const [noteText, setNoteText] = React.useState('');
  const [resolutionSummary, setResolutionSummary] = React.useState('');
  const [skipQuietCheck, setSkipQuietCheck] = React.useState(false);
  const [notedIncidentIds, setNotedIncidentIds] = React.useState<Record<string, boolean>>({});
  const [busyAction, setBusyAction] = React.useState<'assign' | 'note' | 'resolve' | null>(null);

  const selectedIncident = React.useMemo(
    () => incidents.find((inc) => inc.incidentId === selectedIncidentId) ?? null,
    [incidents, selectedIncidentId],
  );

  const fetchDetails = React.useCallback(async (incidentId: string) => {
    setDetailsLoading(true);
    try {
      const data = await workflowService.getIncidentDetails(incidentId);
      setIncidentDetails(data ?? null);
    } catch {
      setIncidentDetails(null);
    } finally {
      setDetailsLoading(false);
    }
  }, []);

  React.useEffect(() => {
    if (!selectedIncident) {
      setIncidentDetails(null);
      return;
    }
    setAssignee(
      selectedIncident.assignedTo && selectedIncident.assignedTo !== 'unassigned'
        ? selectedIncident.assignedTo
        : defaultAssignee || 'ops-lead',
    );
    setSkipQuietCheck(false);
    void fetchDetails(selectedIncident.incidentId);
  }, [selectedIncident?.incidentId, selectedIncident?.assignedTo, defaultAssignee, fetchDetails]);

  const filteredIncidents = React.useMemo(() => {
    return incidents.filter((inc) => {
      if (statusFilter === 'ACTIVE' && inc.status === 'RESOLVED') return false;
      if (statusFilter !== 'ACTIVE' && statusFilter !== 'ALL' && inc.status !== statusFilter) {
        return false;
      }
      if (severityFilter !== 'ALL' && inc.severity !== severityFilter) return false;
      return true;
    });
  }, [incidents, statusFilter, severityFilter]);

  const summaryLength = resolutionSummary.trim().length;
  const noteLength = noteText.trim().length;
  const hasRecordedNote = selectedIncident
    ? Boolean(incidentDetails?.hasValidNote || notedIncidentIds[selectedIncident.incidentId])
    : false;
  const effectiveSignals = incidentDetails?.recentSignals10m ?? recentSignals10m;
  const effectiveQuietEnds = incidentDetails?.quietWindowEndsAt || quietWindowEndsAt;
  const quietCountdown = effectiveQuietEnds ? formatSlaCountdown(effectiveQuietEnds, 'OPEN') : null;
  const summaryReady = summaryLength >= 50;
  const quietReady = skipQuietCheck || effectiveSignals === 0;
  const parsedContext = parseErrorContext(incidentDetails?.errorContextJson);

  const handleAssignClick = async () => {
    if (!selectedIncident || !assignee.trim()) return;
    setBusyAction('assign');
    try {
      await onAssign(selectedIncident.incidentId, assignee.trim());
      await fetchDetails(selectedIncident.incidentId);
    } finally {
      setBusyAction(null);
    }
  };

  const handleAddNoteClick = async () => {
    if (!selectedIncident || noteLength === 0) return;
    setBusyAction('note');
    try {
      await onAddNote(selectedIncident.incidentId, noteText.trim());
      if (noteLength >= 10) {
        setNotedIncidentIds((prev) => ({ ...prev, [selectedIncident.incidentId]: true }));
      }
      setNoteText('');
      await fetchDetails(selectedIncident.incidentId);
    } finally {
      setBusyAction(null);
    }
  };

  const handleResolveClick = async () => {
    if (!selectedIncident) return;
    setBusyAction('resolve');
    try {
      await onResolve({
        incidentId: selectedIncident.incidentId,
        resolutionNotes: resolutionSummary.trim(),
        skipQuietWindowCheck: skipQuietCheck,
      });
      setResolutionSummary('');
      setSkipQuietCheck(false);
      setSelectedIncidentId(null);
      setIncidentDetails(null);
    } finally {
      setBusyAction(null);
    }
  };

  return (
    <div className="grid gap-4 lg:grid-cols-12">
      {/* Left: Correlated Incidents List */}
      <Card className="lg:col-span-6">
        <CardHeader className="space-y-3">
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div>
              <CardTitle>Correlated Incidents</CardTitle>
              <CardDescription>
                Select an incident to assign, log root-cause findings, or pass the Resolve Gate.
              </CardDescription>
            </div>
            <Badge variant="outline" className="tabular-nums">
              {filteredIncidents.length} shown
            </Badge>
          </div>
          <div className="grid gap-2 sm:grid-cols-2">
            <NativeSelect
              aria-label="Filter incidents by status"
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
            >
              <option value="ALL">All Statuses</option>
              <option value="ACTIVE">Active (Open / Acknowledged)</option>
              <option value="OPEN">Open</option>
              <option value="ACKNOWLEDGED">Acknowledged</option>
              <option value="RESOLVED">Resolved</option>
            </NativeSelect>
            <NativeSelect
              aria-label="Filter incidents by severity"
              value={severityFilter}
              onChange={(e) => setSeverityFilter(e.target.value)}
            >
              <option value="ALL">All Severities</option>
              <option value="FATAL">Fatal</option>
              <option value="CRITICAL">Critical</option>
              <option value="HIGH">High</option>
              <option value="WARNING">Warning</option>
            </NativeSelect>
          </div>
        </CardHeader>
        <CardContent className="space-y-2.5">
          {filteredIncidents.length === 0 ? (
            <EmptyState
              title="No incidents match current filters"
              description="Alert signals promoted outside suppression windows appear here for coordinated triage."
            />
          ) : (
            filteredIncidents.map((inc) => {
              const isSelected = inc.incidentId === selectedIncidentId;
              return (
                <div
                  key={inc.incidentId}
                  className={cn(
                    'flex items-center justify-between gap-3 rounded-lg border p-3 text-sm transition-colors',
                    incidentBorderAccentClass(inc.severity),
                    isSelected ? 'border-primary bg-accent/50' : 'bg-card hover:bg-accent/25',
                  )}
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2 font-medium">
                      <AlertTriangle className="h-4 w-4 shrink-0 text-warning" />
                      <span className="truncate">{inc.incidentType}</span>
                      <Badge variant={incidentSeverityBadgeVariant(inc.severity)} className="text-[10px]">
                        {inc.severity}
                      </Badge>
                      <Badge variant={inc.status === 'RESOLVED' ? 'success' : 'outline'} className="text-[10px]">
                        {inc.status}
                      </Badge>
                    </div>
                    <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
                      <span>Correlated: {inc.escalationCount}</span>
                      <span>Assignee: {inc.assignedTo || 'unassigned'}</span>
                      <span>Updated: {inc.updatedAt}</span>
                    </div>
                  </div>
                  <Button
                    size="sm"
                    variant={isSelected ? 'default' : 'outline'}
                    onClick={() => setSelectedIncidentId(inc.incidentId)}
                  >
                    {isSelected ? 'Selected' : 'Manage'}
                  </Button>
                </div>
              );
            })
          )}
        </CardContent>
      </Card>

      {/* Right: Incident Resolve Gate & Timeline */}
      <Card className="lg:col-span-6">
        <CardHeader>
          <CardTitle>Incident Resolve Gate</CardTitle>
          <CardDescription>
            Enforces investigation note (&ge;10 chars), resolution summary (&ge;50 chars), and 10m quiet window.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {!selectedIncident ? (
            <EmptyState
              icon={ShieldAlert}
              title="No incident selected"
              description="Choose an incident on the left to assign an operator, add root-cause notes, or verify resolve gates."
            />
          ) : (
            <>
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-elevated p-3 text-xs">
                <div className="space-y-0.5">
                  <div className="font-mono font-semibold text-foreground">
                    {selectedIncident.incidentId}
                  </div>
                  <div className="text-muted-foreground">
                    {selectedIncident.incidentType} &bull; Correlated {selectedIncident.escalationCount} signal(s)
                    {incidentDetails?.sourceModule ? ` • Module: ${incidentDetails.sourceModule}` : ''}
                  </div>
                  {parsedContext.message && (
                    <div className="text-foreground">{parsedContext.message}</div>
                  )}
                </div>
                <div className="flex items-center gap-1.5">
                  <Badge variant={incidentSeverityBadgeVariant(selectedIncident.severity)}>
                    {selectedIncident.severity}
                  </Badge>
                  <Badge variant={selectedIncident.status === 'RESOLVED' ? 'success' : 'warning'}>
                    {selectedIncident.status}
                  </Badge>
                </div>
              </div>

              {selectedIncident.status === 'RESOLVED' ? (
                <StatusBanner
                  variant="success"
                  title={`Resolved at ${selectedIncident.resolvedAt || selectedIncident.updatedAt}`}
                  description={selectedIncident.resolutionNotes || 'Resolution summary recorded.'}
                />
              ) : (
                <>
                  {/* Resolve Gate Readiness Checklist */}
                  <div className="space-y-2 rounded-lg border border-border/80 bg-card p-3">
                    <div className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                      Gate Readiness Checklist
                    </div>
                    <div className="space-y-1.5 text-xs">
                      <div className="flex items-center justify-between">
                        <span className="flex items-center gap-1.5">
                          {hasRecordedNote ? (
                            <CheckCircle2 className="h-3.5 w-3.5 text-success" />
                          ) : (
                            <Circle className="h-3.5 w-3.5 text-muted-foreground" />
                          )}
                          Investigation note (&ge;10 chars)
                        </span>
                        <span className={hasRecordedNote ? 'font-medium text-success' : 'text-muted-foreground'}>
                          {hasRecordedNote ? 'Verified in log' : 'Attach note below'}
                        </span>
                      </div>
                      <div className="flex items-center justify-between">
                        <span className="flex items-center gap-1.5">
                          {summaryReady ? (
                            <CheckCircle2 className="h-3.5 w-3.5 text-success" />
                          ) : (
                            <Circle className="h-3.5 w-3.5 text-muted-foreground" />
                          )}
                          Resolution summary (&ge;50 chars)
                        </span>
                        <span className={summaryReady ? 'font-medium text-success tabular-nums' : 'text-muted-foreground tabular-nums'}>
                          {summaryLength} / 50
                        </span>
                      </div>
                      <div className="flex items-center justify-between">
                        <span className="flex items-center gap-1.5">
                          {quietReady ? (
                            <CheckCircle2 className="h-3.5 w-3.5 text-success" />
                          ) : (
                            <Clock className="h-3.5 w-3.5 text-warning" />
                          )}
                          10-minute quiet signal window
                        </span>
                        <span className={quietReady ? 'font-medium text-success' : 'text-warning'}>
                          {skipQuietCheck
                            ? 'Admin override active'
                            : effectiveSignals !== undefined
                              ? effectiveSignals === 0
                                ? 'Clear (0 signals)'
                                : `${effectiveSignals} signal(s) • ${quietCountdown?.label || 'active'}`
                              : 'Checked on resolve'}
                        </span>
                      </div>
                    </div>
                  </div>

                  {/* Assign Operator */}
                  <div className="space-y-1.5">
                    <Label htmlFor="incident-assignee">Operator Assignment</Label>
                    <div className="flex gap-2">
                      <Input
                        id="incident-assignee"
                        value={assignee}
                        onChange={(e) => setAssignee(e.target.value)}
                        placeholder="Assignee username"
                      />
                      <Button
                        variant="outline"
                        disabled={!canMutate || restoreLocked || busyAction !== null || !assignee.trim()}
                        onClick={() => void handleAssignClick()}
                      >
                        {busyAction === 'assign' ? (
                          <Loader2 className="h-4 w-4 animate-spin" />
                        ) : (
                          <UserCheck className="h-4 w-4" />
                        )}
                        Assign
                      </Button>
                    </div>
                  </div>

                  {/* Investigation Note */}
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <Label htmlFor="incident-note">Attach Investigation Note (&ge;10 chars)</Label>
                      <span
                        className={cn(
                          'text-[11px] tabular-nums',
                          noteLength >= 10 ? 'text-success' : 'text-muted-foreground',
                        )}
                      >
                        {noteLength} / 10 min
                      </span>
                    </div>
                    <div className="flex gap-2">
                      <Input
                        id="incident-note"
                        value={noteText}
                        onChange={(e) => setNoteText(e.target.value)}
                        placeholder="Root cause findings..."
                      />
                      <Button
                        variant="secondary"
                        disabled={!canMutate || restoreLocked || busyAction !== null || noteLength === 0}
                        onClick={() => void handleAddNoteClick()}
                      >
                        {busyAction === 'note' ? (
                          <Loader2 className="h-4 w-4 animate-spin" />
                        ) : (
                          <MessageSquarePlus className="h-4 w-4" />
                        )}
                        Add Note
                      </Button>
                    </div>
                  </div>

                  {/* Resolution Summary */}
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between">
                      <Label htmlFor="resolution-summary">Resolution Summary (&ge;50 chars)</Label>
                      <span
                        className={cn(
                          'text-[11px] font-medium tabular-nums',
                          summaryReady ? 'text-success' : 'text-muted-foreground',
                        )}
                      >
                        {summaryLength} / 50 chars
                      </span>
                    </div>
                    <Textarea
                      id="resolution-summary"
                      value={resolutionSummary}
                      onChange={(e) => setResolutionSummary(e.target.value)}
                      rows={3}
                      placeholder="Document permanent corrective action and verification evidence..."
                    />
                    <div className="h-1 w-full overflow-hidden rounded-full bg-muted">
                      <div
                        className={cn(
                          'h-full transition-all',
                          summaryReady ? 'bg-success' : 'bg-primary',
                        )}
                        style={{ width: `${Math.min(100, (summaryLength / 50) * 100)}%` }}
                      />
                    </div>
                  </div>

                  {/* Quiet Window Override Switch */}
                  <div className="flex items-center justify-between rounded-md border border-border/70 bg-muted/40 px-3 py-2">
                    <label
                      htmlFor="skip-quiet-check"
                      className="cursor-pointer text-xs text-muted-foreground"
                    >
                      Admin override: skip 10-minute quiet signal window check
                    </label>
                    <Switch
                      id="skip-quiet-check"
                      checked={skipQuietCheck}
                      onCheckedChange={setSkipQuietCheck}
                    />
                  </div>

                  <Button
                    className="w-full"
                    disabled={!canMutate || restoreLocked || busyAction !== null || !summaryReady}
                    onClick={() => void handleResolveClick()}
                  >
                    {busyAction === 'resolve' ? (
                      <Loader2 className="h-4 w-4 animate-spin" />
                    ) : (
                      <ShieldAlert className="h-4 w-4" />
                    )}
                    Resolve Incident
                  </Button>
                </>
              )}

              {/* Investigation Timeline */}
              <div className="space-y-2 border-t border-border/70 pt-3">
                <div className="flex items-center justify-between text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                  <span className="flex items-center gap-1.5">
                    <History className="h-3.5 w-3.5" />
                    Investigation Timeline ({incidentDetails?.history?.length ?? 0})
                  </span>
                  {detailsLoading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                </div>
                {(incidentDetails?.history?.length ?? 0) === 0 ? (
                  <p className="text-xs text-muted-foreground">
                    No assignment or investigation notes logged yet.
                  </p>
                ) : (
                  <div className="max-h-48 space-y-2 overflow-y-auto border-l-2 border-border pl-3">
                    {incidentDetails!.history.map((ev) => (
                      <div key={ev.historyId} className="space-y-0.5 text-xs">
                        <div className="flex items-center justify-between gap-2">
                          <Badge variant="outline" className="text-[10px]">
                            {ev.eventType}
                          </Badge>
                          <span className="text-muted-foreground tabular-nums">{ev.eventTimestamp}</span>
                        </div>
                        {ev.notes && <p className="text-foreground">{ev.notes}</p>}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
