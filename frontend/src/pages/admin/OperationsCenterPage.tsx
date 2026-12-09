import * as React from 'react';
import { Link } from 'react-router-dom';
import { toast } from 'sonner';
import {
  Activity,
  ArrowUpRight,
  Clock,
  Loader2,
  Play,
  RefreshCw,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { PageHeader } from '@/components/ui/page-header';
import { ErrorState, LoadingState, StatusBanner } from '@/components/ui/state-view';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useOptionalAuth } from '@/contexts/AuthContext';
import { BurstsSuppressionsPanel } from '@/components/operations/BurstsSuppressionsPanel';
import { ExceptionDetailDialog } from '@/components/operations/ExceptionDetailDialog';
import { ExceptionQueuePanel } from '@/components/operations/ExceptionQueuePanel';
import { ForecastsPanel } from '@/components/operations/ForecastsPanel';
import { IncidentResolvePanel } from '@/components/operations/IncidentResolvePanel';
import { OperationsHealthHero } from '@/components/operations/OperationsHealthHero';
import {
  workflowService,
  type ExceptionCase,
  type OperationsOverview,
} from '@/services/workflow-service';

export function OperationsCenterPage() {
  const auth = useOptionalAuth();
  const canMutate = auth
    ? auth.hasPermission('automation.ops_center') || auth.hasPermission('automation.mutate')
    : true;
  const currentUsername = auth?.session?.username || 'ops-lead';

  const [overview, setOverview] = React.useState<OperationsOverview | null>(null);
  const [exceptions, setExceptions] = React.useState<ExceptionCase[]>([]);
  const [initialLoading, setInitialLoading] = React.useState(true);
  const [refreshing, setRefreshing] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [autoRefresh, setAutoRefresh] = React.useState(false);
  const [scanning, setScanning] = React.useState(false);
  const [ticking, setTicking] = React.useState(false);
  const [activeTab, setActiveTab] = React.useState('exceptions');
  const [selectedException, setSelectedException] = React.useState<ExceptionCase | null>(null);

  const refresh = React.useCallback(async (silent = false) => {
    if (!silent) setRefreshing(true);
    try {
      const [ov, ex] = await Promise.all([
        workflowService.getOperationsOverview(),
        workflowService.listExceptions('all', 'all'),
      ]);
      setOverview(ov);
      setExceptions(ex);
      setLoadError(null);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Failed to load operations overview';
      if (!silent) {
        toast.error(msg);
      }
      setLoadError(msg);
    } finally {
      setInitialLoading(false);
      setRefreshing(false);
    }
  }, []);

  React.useEffect(() => {
    void refresh();
  }, [refresh]);

  React.useEffect(() => {
    if (!autoRefresh) return;
    const timer = window.setInterval(() => {
      void refresh(true);
    }, 15000);
    return () => window.clearInterval(timer);
  }, [autoRefresh, refresh]);

  const handleDetectExceptions = async () => {
    setScanning(true);
    try {
      const res = await workflowService.detectExceptions();
      toast.success(
        `Scan complete: ${res.createdCount} created, ${res.escalatedCount} escalated, ${res.selfHealedCount} self-healed`,
      );
      await refresh(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Exception detection failed');
    } finally {
      setScanning(false);
    }
  };

  const handleRunOperationsTick = async () => {
    setTicking(true);
    try {
      await workflowService.runDailyOperationsTick(currentUsername);
      toast.success('Operations tick completed: recovery, correlation & 30m forecast updated');
      await refresh(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Operations tick failed');
    } finally {
      setTicking(false);
    }
  };

  const handleTransitionException = async (caseId: string, status: string, noteText: string) => {
    try {
      await workflowService.transitionException(caseId, status, noteText);
      toast.success(`Exception marked ${status}`);
      await refresh(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Transition failed');
    }
  };

  const handleAssignIncident = async (incId: string, assignee: string) => {
    try {
      await workflowService.assignIncident(incId, assignee);
      toast.success(`Incident assigned to ${assignee}`);
      await refresh(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Assignment failed');
    }
  };

  const handleAddNote = async (incId: string, noteText: string) => {
    try {
      await workflowService.addIncidentNote(incId, noteText);
      toast.success('Investigation note attached');
      await refresh(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to attach note');
      throw err;
    }
  };

  const handleResolveIncident = async (input: {
    incidentId: string;
    resolutionNotes: string;
    skipQuietWindowCheck: boolean;
  }) => {
    try {
      await workflowService.resolveIncident(input);
      toast.success('Incident resolved cleanly');
      await refresh(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Resolve gate blocked resolution');
      throw err;
    }
  };

  const openIncidentCount = (overview?.incidents ?? []).filter((i) => i.status !== 'RESOLVED').length;
  const activeExceptionCount = exceptions.filter(
    (e) => e.status === 'OPEN' || e.status === 'IN_PROGRESS',
  ).length;
  const jobs = overview?.jobs ?? [];

  return (
    <div className="space-y-6">
      <PageHeader
        title="Operations Center"
        description="Shipment exception SLAs, incident correlation & resolve gates, bursts, and 30-minute forecasts."
        badge={
          overview ? (
            <Badge variant={overview.restoreLocked ? 'warning' : 'outline'}>
              {overview.restoreLocked ? 'Restore Lock' : 'Live Telemetry'}
            </Badge>
          ) : undefined
        }
        actions={
          <>
            <Button
              variant={autoRefresh ? 'secondary' : 'outline'}
              size="sm"
              onClick={() => setAutoRefresh((prev) => !prev)}
            >
              <Clock className="h-4 w-4" />
              {autoRefresh ? 'Auto-Refresh: ON (15s)' : 'Auto-Refresh: OFF'}
            </Button>
            <Button
              variant="outline"
              onClick={() => void refresh()}
              disabled={refreshing}
            >
              <RefreshCw className={`h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} />
              Refresh
            </Button>
            <Button
              variant="outline"
              onClick={() => void handleRunOperationsTick()}
              disabled={!canMutate || ticking || Boolean(overview?.restoreLocked)}
            >
              {ticking ? <Loader2 className="h-4 w-4 animate-spin" /> : <Play className="h-4 w-4" />}
              Run Ops Tick
            </Button>
            <Button
              onClick={() => void handleDetectExceptions()}
              disabled={scanning || Boolean(overview?.restoreLocked)}
            >
              {scanning ? <Loader2 className="h-4 w-4 animate-spin" /> : <Activity className="h-4 w-4" />}
              Run Exception Scan
            </Button>
          </>
        }
      />

      {overview?.restoreLocked && (
        <StatusBanner
          variant="warning"
          title="Database Restore Lock Active"
          description="Mutating actions (exception scans, incident resolution, and operations ticks) are temporarily paused until restore completes."
        />
      )}

      {loadError && !overview && (
        <ErrorState
          title="Failed to load Operations Center"
          message={loadError}
          onRetry={() => void refresh()}
        />
      )}

      {initialLoading && !overview ? (
        <LoadingState label="Loading Operations Center telemetry..." />
      ) : (
        <>
          <OperationsHealthHero
            overview={overview}
            exceptions={exceptions}
            onSelectBurstsTab={() => setActiveTab('bursts')}
          />

          {jobs.length > 0 && (
            <Card>
              <CardHeader className="pb-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <CardTitle className="text-base">Canonical Background Jobs</CardTitle>
                    <CardDescription>
                      Live scheduler state across the 6 workflow automation and recovery jobs.
                    </CardDescription>
                  </div>
                  <div className="flex items-center gap-3 text-xs">
                    <Link
                      to="/admin/automation-center"
                      className="inline-flex items-center gap-1 font-medium text-primary hover:underline"
                    >
                      Automation Center
                      <ArrowUpRight className="h-3.5 w-3.5" />
                    </Link>
                    <Link
                      to="/admin/error-center"
                      className="inline-flex items-center gap-1 font-medium text-primary hover:underline"
                    >
                      Error Center
                      <ArrowUpRight className="h-3.5 w-3.5" />
                    </Link>
                  </div>
                </div>
              </CardHeader>
              <CardContent className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
                {jobs.map((job) => (
                  <div
                    key={job.jobId}
                    className="flex items-center justify-between gap-2 rounded-lg border border-border/70 bg-surface-elevated/50 px-3 py-2 text-xs"
                  >
                    <div className="min-w-0">
                      <div className="truncate font-medium text-foreground">{job.jobName}</div>
                      <div className="truncate font-mono text-[11px] text-muted-foreground">
                        {job.lastCompletedAt ? `Last: ${job.lastCompletedAt}` : job.nextExpectedAt || job.scheduleType}
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {job.guardStopped && <Badge variant="destructive">Halted</Badge>}
                      <Badge
                        variant={
                          job.lastStatus === 'FAILED' || job.lastStatus === 'TIMEOUT'
                            ? 'destructive'
                            : job.isEnabled
                              ? 'success'
                              : 'secondary'
                        }
                      >
                        {job.lastStatus || (job.isEnabled ? 'ENABLED' : 'PAUSED')}
                      </Badge>
                    </div>
                  </div>
                ))}
              </CardContent>
            </Card>
          )}

          <Tabs value={activeTab} onValueChange={setActiveTab}>
            <TabsList>
              <TabsTrigger value="exceptions">
                Exceptions ({activeExceptionCount}/{exceptions.length})
              </TabsTrigger>
              <TabsTrigger value="incidents">
                Incidents ({openIncidentCount}/{overview?.incidents.length ?? 0})
              </TabsTrigger>
              <TabsTrigger value="forecasts">
                30m Forecasts ({overview?.forecasts.length ?? 0})
              </TabsTrigger>
              <TabsTrigger value="bursts">
                Bursts &amp; Suppressions ({(overview?.bursts?.length ?? 0) + (overview?.suppressions?.length ?? 0)})
              </TabsTrigger>
            </TabsList>

            <TabsContent value="exceptions" className="space-y-4">
              <ExceptionQueuePanel
                exceptions={exceptions}
                canMutate={canMutate}
                restoreLocked={Boolean(overview?.restoreLocked)}
                onTransition={handleTransitionException}
                onSelectCase={setSelectedException}
              />
            </TabsContent>

            <TabsContent value="incidents" className="space-y-4">
              <IncidentResolvePanel
                incidents={overview?.incidents ?? []}
                defaultAssignee={currentUsername}
                canMutate={canMutate}
                restoreLocked={Boolean(overview?.restoreLocked)}
                recentSignals10m={overview?.recentSignals10m}
                quietWindowEndsAt={overview?.quietWindowEndsAt}
                onAssign={handleAssignIncident}
                onAddNote={handleAddNote}
                onResolve={handleResolveIncident}
              />
            </TabsContent>

            <TabsContent value="forecasts" className="space-y-4">
              <ForecastsPanel forecasts={overview?.forecasts ?? []} />
            </TabsContent>

            <TabsContent value="bursts" className="space-y-4">
              <BurstsSuppressionsPanel
                bursts={overview?.bursts ?? []}
                suppressions={overview?.suppressions ?? []}
              />
            </TabsContent>
          </Tabs>

          <ExceptionDetailDialog
            exceptionCase={selectedException}
            canMutate={canMutate}
            onClose={() => setSelectedException(null)}
            onUpdated={() => refresh(true)}
          />
        </>
      )}
    </div>
  );
}
