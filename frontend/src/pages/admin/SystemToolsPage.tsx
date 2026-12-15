import * as React from 'react';
import { toast } from 'sonner';
import { Archive, ArrowUpCircle, Cpu, Play, RefreshCw, Sparkles } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { UpdateDialog } from '@/components/system/UpdateDialog';
import { workflowService, type DiagnosticsExportResult } from '@/services/workflow-service';
import { getMemoryStats, trimMemory, type MemoryStats } from '@/services/app-service';

export function SystemToolsPage() {
  const [exportPath, setExportPath] = React.useState('');
  const [retentionDays, setRetentionDays] = React.useState('30');
  const [lastExport, setLastExport] = React.useState<DiagnosticsExportResult | null>(null);
  const [busy, setBusy] = React.useState(false);
  const [updateOpen, setUpdateOpen] = React.useState(false);
  const [memStats, setMemStats] = React.useState<MemoryStats | null>(null);

  const loadMemory = React.useCallback(async () => {
    try {
      const stats = await getMemoryStats();
      setMemStats(stats);
    } catch {
      // fallback if unavailable
    }
  }, []);

  React.useEffect(() => {
    let intervalId: number | undefined;
    const start = () => {
      void loadMemory();
      if (intervalId !== undefined) window.clearInterval(intervalId);
      intervalId = window.setInterval(() => {
        void loadMemory();
      }, 5000);
    };
    const stop = () => {
      if (intervalId !== undefined) {
        window.clearInterval(intervalId);
        intervalId = undefined;
      }
    };
    const handleVisibility = () => {
      if (document.hidden) {
        stop();
      } else {
        start();
      }
    };

    if (!document.hidden) {
      start();
    }
    document.addEventListener('visibilitychange', handleVisibility);
    return () => {
      stop();
      document.removeEventListener('visibilitychange', handleVisibility);
    };
  }, [loadMemory]);

  const handleOptimizeMemory = async () => {
    setBusy(true);
    try {
      const res = await trimMemory(true);
      const wsMB = (res.workingSetReclaimed / (1024 * 1024)).toFixed(1);
      const privMB = (res.privateReclaimed / (1024 * 1024)).toFixed(1);
      toast.success(`Backend working set −${wsMB} MB, private −${privMB} MB in ${res.durationMs}ms`);
      await loadMemory();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Memory optimization failed');
    } finally {
      setBusy(false);
    }
  };

  const handleExportDiagnostics = async () => {
    setBusy(true);
    try {
      const res = await workflowService.exportDiagnosticsBundle(exportPath);
      setLastExport(res);
      toast.success(`Diagnostics bundle saved (${res.sizeBytes} bytes)`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Diagnostics export failed');
    } finally {
      setBusy(false);
    }
  };

  const handleRunOperationsTick = async () => {
    setBusy(true);
    try {
      await workflowService.runOperationsTick();
      toast.success('Daily operations, burst & forecast tick completed');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Operations tick failed');
    } finally {
      setBusy(false);
    }
  };

  const handlePruneErrors = async () => {
    setBusy(true);
    try {
      const count = await workflowService.pruneResolvedErrors(Number(retentionDays) || 30);
      toast.success(`Pruned ${count} resolved error group(s)`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Prune failed');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">System Tools</h1>
        <p className="text-sm text-muted-foreground">
          Generate redacted diagnostics ZIP bundles, run workflow operations cycles, and prune resolved telemetry.
        </p>
      </div>

      <div className="grid gap-4 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Diagnostics ZIP Exporter</CardTitle>
            <CardDescription>
              Exports redacted runtime logs, jobs, incidents, error memory, and bug notes into a ZIP archive.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="space-y-2">
              <Label htmlFor="diag-path">Optional Custom Output Path</Label>
              <Input
                id="diag-path"
                value={exportPath}
                onChange={(e) => setExportPath(e.target.value)}
                placeholder="Leave blank to save under Exports directory"
              />
            </div>
            <Button onClick={() => void handleExportDiagnostics()} disabled={busy}>
              <Archive className="mr-2 h-4 w-4" />
              Export Diagnostics Bundle (.zip)
            </Button>
            {lastExport && (
              <div className="rounded border bg-muted p-3 text-xs space-y-1">
                <div className="font-mono break-all">{lastExport.filePath}</div>
                <div>
                  Size: {lastExport.sizeBytes} bytes • Sections: {lastExport.includedSections.join(', ')}
                </div>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Maintenance & Scheduler Operations</CardTitle>
            <CardDescription>Trigger operational sweeps and telemetry cleanup manually.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" onClick={() => void handleRunOperationsTick()} disabled={busy}>
                <Play className="mr-2 h-4 w-4" />
                Run Operations Tick
              </Button>
              <Button
                variant="outline"
                onClick={() => void workflowService.runBackgroundJobNow('maintenance_cleanup').then(() => toast.success('Maintenance cleanup executed'))}
                disabled={busy}
              >
                <RefreshCw className="mr-2 h-4 w-4" />
                Run Maintenance Job
              </Button>
            </div>
            <div className="flex items-end gap-2 pt-2">
              <div className="flex-1 space-y-1">
                <Label htmlFor="prune-days">Error Memory Prune Retention (days)</Label>
                <Input
                  id="prune-days"
                  type="number"
                  min={0}
                  value={retentionDays}
                  onChange={(e) => setRetentionDays(e.target.value)}
                />
              </div>
              <Button variant="secondary" onClick={() => void handlePruneErrors()} disabled={busy}>
                <Sparkles className="mr-2 h-4 w-4" />
                Prune Resolved
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card className="md:col-span-2">
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Cpu className="h-5 w-5 text-primary" />
              Desktop Memory &amp; Resource Optimization
            </CardTitle>
            <CardDescription>
              Real-time Windows working set metrics, SQLite page cache health, Go heap management, and background trim policies.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            {(() => {
              const toMB = (bytes: number) => (bytes / (1024 * 1024)).toFixed(1);
              const appTree = memStats?.app;
              const usePrivateWS = (appTree?.totalPrivateWorkingSetBytes ?? 0) > 0;
              const totalAppBytes = usePrivateWS
                ? (appTree?.totalPrivateWorkingSetBytes ?? 0)
                : (appTree?.totalPrivateBytes ?? 0) || (memStats?.privateUsageBytes ?? 0);
              const webViewBytes = usePrivateWS
                ? (appTree?.webViewPrivateWorkingSetBytes ?? 0)
                : (appTree?.webViewPrivateBytes ?? 0);
              const backendAppBytes =
                totalAppBytes > webViewBytes
                  ? totalAppBytes - webViewBytes
                  : (memStats?.privateUsageBytes ?? 0);
              const backendLabel = backendAppBytes > 0 ? `${toMB(backendAppBytes)} MB` : '—';
              const processCount = appTree?.processCount ?? 0;
              const unreadableCount = appTree?.unreadableCount ?? 0;
              const unreadableSuffix = unreadableCount > 0 ? ` · ${unreadableCount} unreadable` : '';
              const autoTrimEnabled = memStats?.autoTrimEnabled !== false;
              const hasLastTrim =
                Boolean(memStats?.lastTrimTime) && !memStats!.lastTrimTime.startsWith('0001-01-01');
              const lastTrimLabel = hasLastTrim
                ? `Last: ${new Date(memStats!.lastTrimTime).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })} · −${toMB(memStats?.lastTrimReclaimed ?? 0)} MB`
                : 'Minimize & 3-min idle';

              return (
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 text-sm">
                  <div className="rounded-lg border bg-muted/40 p-3">
                    <span className="text-xs text-muted-foreground block">Total App Memory</span>
                    <span className="text-lg font-semibold font-mono">
                      {totalAppBytes > 0 ? `${toMB(totalAppBytes)} MB` : 'Active'}
                    </span>
                    <span className="text-[11px] text-muted-foreground block mt-0.5">
                      {processCount > 0
                        ? `Backend ${backendLabel} · WebView2 ${toMB(webViewBytes)} MB (${processCount} proc${unreadableSuffix})`
                        : `Backend + WebView2 tree${unreadableSuffix}`}
                    </span>
                  </div>
                  <div className="rounded-lg border bg-muted/40 p-3">
                    <span className="text-xs text-muted-foreground block">Backend Working Set</span>
                    <span className="text-lg font-semibold font-mono">
                      {memStats?.workingSetBytes ? `${toMB(memStats.workingSetBytes)} MB` : 'Active'}
                    </span>
                    <span className="text-[11px] text-muted-foreground block mt-0.5">
                      Peak: {memStats?.peakWorkingSetBytes ? `${toMB(memStats.peakWorkingSetBytes)} MB` : '—'}
                    </span>
                  </div>
                  <div className="rounded-lg border bg-muted/40 p-3">
                    <span className="text-xs text-muted-foreground block">Go Runtime Heap</span>
                    <span className="text-lg font-semibold font-mono">
                      {memStats?.heapAlloc ? `${toMB(memStats.heapAlloc)} MB` : 'Active'}
                    </span>
                    <span className="text-[11px] text-muted-foreground block mt-0.5">
                      Limit: {memStats?.memoryLimitBytes ? (memStats.memoryLimitBytes / (1024 * 1024)).toFixed(0) + ' MB' : '512 MB'} · {memStats?.numGC ?? 0} GCs
                    </span>
                  </div>
                  <div className="rounded-lg border bg-muted/40 p-3">
                    <span className="text-xs text-muted-foreground block">Auto-Trim Policy</span>
                    <span
                      className={
                        autoTrimEnabled
                          ? 'text-lg font-semibold text-emerald-600 dark:text-emerald-400'
                          : 'text-lg font-semibold text-amber-600 dark:text-amber-400'
                      }
                    >
                      {autoTrimEnabled ? 'Enabled' : 'Paused'}
                    </span>
                    <span className="text-[11px] text-muted-foreground block mt-0.5">
                      {lastTrimLabel}
                    </span>
                  </div>
                </div>
              );
            })()}

            <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 pt-2">
              <p className="text-xs text-muted-foreground">
                Optimizing executes SQLite <code className="font-mono text-foreground">PRAGMA shrink_memory</code>, sweeps runtime heap via Go GC, returns unmapped pages to Windows, and trims the Go backend working set; WebView2 (UI) memory is managed by Microsoft Edge.
              </p>
              <Button onClick={() => void handleOptimizeMemory()} disabled={busy} variant="default" className="shrink-0">
                <Sparkles className="mr-2 h-4 w-4" />
                Optimize Memory Now
              </Button>
            </div>
          </CardContent>
        </Card>

        <Card className="md:col-span-2">
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <ArrowUpCircle className="h-5 w-5 text-primary" />
              Software Updates (GitHub Releases)
            </CardTitle>
            <CardDescription>
              Check for new client releases, view release notes, and install in-app updates directly from GitHub.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
            <p className="text-sm text-muted-foreground">
              Sync with official GitHub releases from repository <code className="rounded bg-muted px-1.5 py-0.5 text-xs font-mono">janayuv/import-manager-next</code>.
            </p>
            <Button onClick={() => setUpdateOpen(true)}>
              <ArrowUpCircle className="mr-2 h-4 w-4" />
              Check &amp; Install Updates
            </Button>
          </CardContent>
        </Card>
      </div>

      <UpdateDialog open={updateOpen} onOpenChange={setUpdateOpen} />
    </div>
  );
}
