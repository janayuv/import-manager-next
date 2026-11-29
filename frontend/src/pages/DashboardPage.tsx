import * as React from 'react';
import { useNavigate } from 'react-router-dom';
import { DatabaseBackup, Loader2, RefreshCw, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import { AIInsightBriefCard } from '@/components/ai/AIInsightBriefCard';
import { CommunicationHubRow } from '@/components/dashboard/CommunicationHubRow';
import { DashboardAnalyticsCharts } from '@/components/dashboard/DashboardAnalyticsCharts';
import { DashboardKpiGrid } from '@/components/dashboard/DashboardKpiGrid';
import { ExecutiveHeroBanner } from '@/components/dashboard/ExecutiveHeroBanner';
import { PipelineAndOpsRow } from '@/components/dashboard/PipelineAndOpsRow';
import { SuggestionsPanel } from '@/components/dashboard/SuggestionsPanel';
import {
  buildDashboardSuggestions,
  computeDerivedMetrics,
  type DashboardSuggestion,
} from '@/components/dashboard/dashboard-utils';
import { Button } from '@/components/ui/button';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { PageHeader } from '@/components/ui/page-header';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { SkeletonCard, SkeletonChart } from '@/components/ui/skeleton';
import { ErrorState } from '@/components/ui/state-view';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { aiService, type AIInsightBriefResult } from '@/services/ai-service';
import { cepaService } from '@/services/cepa-service';
import {
  dashboardService,
  type DashboardOverview,
} from '@/services/dashboard-settings-service';
import { backupService, type BackupHealthStatus } from '@/services/data-ops-service';
import { fetchSystemHealthSummary, runVerifiedBackup, type SystemHealthSummary } from '@/services/health-service';
import { rodtepService } from '@/services/rodtep-service';
import { shipmentService, type TransitShipmentReport } from '@/services/shipment-invoice-service';
import { workflowService, type OperationsOverview } from '@/services/workflow-service';
import type { CEPASavingsReport } from '@/types/cepa';
import type { RoDTEPScrip } from '@/types/rodtep';

export function DashboardPage() {
  const navigate = useNavigate();
  const { session, hasPermission } = useAuth();
  const { currentCompany } = useCompany();

  const canRebuild = hasPermission('data.write');
  const canViewAudit = hasPermission('admin.activity_log');
  const canBackup = hasPermission('backup.create');
  const canOpsCenter = hasPermission('automation.ops_center');
  const canSystemHealth = hasPermission('admin.system_health');

  const [financialYear, setFinancialYear] = React.useState('all');
  const [overview, setOverview] = React.useState<DashboardOverview | null>(null);
  const [backupHealth, setBackupHealth] = React.useState<BackupHealthStatus | null>(null);
  const [transitReport, setTransitReport] = React.useState<TransitShipmentReport | null>(null);
  const [rodtepScrips, setRodtepScrips] = React.useState<RoDTEPScrip[]>([]);
  const [cepaReport, setCepaReport] = React.useState<CEPASavingsReport | null>(null);
  const [opsOverview, setOpsOverview] = React.useState<OperationsOverview | null>(null);
  const [systemHealth, setSystemHealth] = React.useState<SystemHealthSummary | null>(null);

  const [loading, setLoading] = React.useState(true);
  const [error, setError] = React.useState<string | null>(null);
  const [busyActionId, setBusyActionId] = React.useState<string | null>(null);
  const [runningBackup, setRunningBackup] = React.useState(false);
  const [scanningExceptions, setScanningExceptions] = React.useState(false);
  const [aiBrief, setAiBrief] = React.useState<AIInsightBriefResult | null>(null);
  const [generatingBrief, setGeneratingBrief] = React.useState(false);

  const load = React.useCallback(
    async (forceRefresh = false) => {
      setLoading(true);
      setError(null);
      try {
        const [data, bh] = await Promise.all([
          dashboardService.getOverview({
            financialYear,
            startDate: '',
            endDate: '',
            forceRefresh,
          }),
          backupService.getBackupHealth().catch(() => null),
        ]);
        setOverview(data);
        if (bh) setBackupHealth(bh);

        // Non-blocking cross-module enrichment for deeper insights and smart suggestions
        const [transitRes, rodtepRes, cepaRes, opsRes, healthRes] = await Promise.allSettled([
          shipmentService.getTransitShipmentReport({}),
          rodtepService.listScrips('ALL', 'ACTIVE', ''),
          cepaService.getSavingsReport({
            startDate: data.startDate || '',
            endDate: data.endDate || '',
            tradeAgreement: '',
            supplierId: '',
            countryOfOrigin: '',
            onlyReconciled: false,
            search: '',
          }),
          canOpsCenter ? workflowService.getOperationsOverview() : Promise.resolve(null),
          canSystemHealth ? fetchSystemHealthSummary() : Promise.resolve(null),
        ]);

        if (transitRes.status === 'fulfilled' && transitRes.value) {
          setTransitReport(transitRes.value);
        }
        if (rodtepRes.status === 'fulfilled' && Array.isArray(rodtepRes.value)) {
          setRodtepScrips(rodtepRes.value);
        }
        if (cepaRes.status === 'fulfilled' && cepaRes.value) {
          setCepaReport(cepaRes.value);
        }
        if (opsRes.status === 'fulfilled' && opsRes.value) {
          setOpsOverview(opsRes.value);
        }
        if (healthRes.status === 'fulfilled' && healthRes.value) {
          setSystemHealth(healthRes.value);
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoading(false);
      }
    },
    [financialYear, canOpsCenter, canSystemHealth],
  );

  React.useEffect(() => {
    void load(false);
  }, [load]);

  const handleRebuildSnapshot = React.useCallback(async () => {
    try {
      const snapDate = await dashboardService.rebuildDailySnapshot();
      toast.success(`Daily KPI snapshot saved (${snapDate})`);
      await load(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  }, [load]);

  const handleRunBackup = React.useCallback(async () => {
    setRunningBackup(true);
    try {
      const rec = await runVerifiedBackup();
      toast.success(`Verified backup created (${rec.filename})`);
      await load(true);
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      toast.error(msg, {
        description: 'Open Backups Console to configure or enter your backup passphrase.',
      });
    } finally {
      setRunningBackup(false);
    }
  }, [load]);

  const handleScanExceptions = React.useCallback(async () => {
    setScanningExceptions(true);
    try {
      const res = await workflowService.detectExceptions();
      toast.success(
        `Exception scan finished: ${res.createdCount} created, ${res.escalatedCount} escalated, ${res.selfHealedCount} self-healed`,
      );
      await load(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setScanningExceptions(false);
    }
  }, [load]);

  const handleExecuteSuggestion = React.useCallback(
    async (suggestion: DashboardSuggestion) => {
      const { action } = suggestion;
      if (action.kind === 'navigate') {
        navigate(action.path);
        return;
      }

      setBusyActionId(suggestion.id);
      try {
        if (action.kind === 'run-backup') {
          await handleRunBackup();
        } else if (action.kind === 'detect-exceptions') {
          await handleScanExceptions();
        } else if (action.kind === 'rebuild-snapshot') {
          await handleRebuildSnapshot();
        }
      } finally {
        setBusyActionId(null);
      }
    },
    [navigate, handleRunBackup, handleScanExceptions, handleRebuildSnapshot],
  );

  const handleGenerateAIBrief = async () => {
    if (!overview) return;
    setGeneratingBrief(true);
    try {
      const payload = {
        financialYear: overview.financialYear || 'all',
        kpis: overview.kpis,
        alerts: overview.alerts.map((a) => ({ kind: a.kind, severity: a.severity, title: a.title, count: a.count })),
        topSuppliers: overview.supplierBreakdown.slice(0, 5),
        activeRodtepScrips: rodtepScrips.length,
        cepaSavingsInr: cepaReport?.kpis?.totalSavings ?? 0,
      };
      const res = await aiService.generateExecutiveBriefing(JSON.stringify(payload));
      setAiBrief(res);
      toast.success(
        res.cached
          ? 'Loaded cached AI executive briefing'
          : `Executive briefing generated (${res.modelUsed || 'OpenRouter'})`,
      );
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to generate AI briefing');
    } finally {
      setGeneratingBrief(false);
    }
  };

  const derived = React.useMemo(
    () => (overview ? computeDerivedMetrics(overview, rodtepScrips) : null),
    [overview, rodtepScrips],
  );

  const suggestions = React.useMemo(() => {
    if (!overview || !derived) return [];
    return buildDashboardSuggestions({
      overview,
      derived,
      backupHealth,
      transitReport,
      cepaReport,
      opsOverview,
      systemHealth,
      currentCompany,
      canWrite: canRebuild,
      canBackup,
      canOpsCenter,
    });
  }, [
    overview,
    derived,
    backupHealth,
    transitReport,
    cepaReport,
    opsOverview,
    systemHealth,
    currentCompany,
    canRebuild,
    canBackup,
    canOpsCenter,
  ]);

  return (
    <div className="ui-page-stack">
      <PageHeader
        title="ERP Executive Dashboard"
        description="Real-time operational analytics, intelligent recommendations, and cross-module telemetry sourced from encrypted SQLite records."
        actions={
          <>
            <Select value={financialYear} onValueChange={setFinancialYear}>
              <SelectTrigger className="w-44" aria-label="Financial Year">
                <SelectValue placeholder="All FYs" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Financial Years</SelectItem>
                {(overview?.availableFys ?? []).map((fy) => (
                  <SelectItem key={fy} value={fy}>
                    FY {fy}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button variant="outline" onClick={() => void load(true)} disabled={loading}>
              <RefreshCw
                strokeWidth={ICON_STROKE_WIDTH}
                className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`}
              />
              Refresh Live
            </Button>
            {canRebuild && (
              <Button variant="outline" onClick={() => void handleRebuildSnapshot()}>
                <DatabaseBackup strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4" />
                Rebuild Snapshot
              </Button>
            )}
            {overview && (
              <Button
                variant="outline"
                onClick={() => void handleGenerateAIBrief()}
                disabled={generatingBrief}
              >
                {generatingBrief ? (
                  <Loader2 strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4 animate-spin" />
                ) : (
                  <Sparkles strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4" />
                )}
                {generatingBrief ? 'Briefing...' : 'AI Briefing'}
              </Button>
            )}
          </>
        }
      />

      {error && (
        <ErrorState
          title="Dashboard Query Error"
          message={error}
          onRetry={() => void load(true)}
        />
      )}

      {loading && !overview && (
        <div className="space-y-6">
          <div className="ui-grid-cards">
            <SkeletonCard />
            <SkeletonCard />
            <SkeletonCard />
            <SkeletonCard />
          </div>
          <div className="ui-grid-panels">
            <SkeletonChart />
            <SkeletonChart />
          </div>
        </div>
      )}

      {overview && derived && (
        <>
          <ExecutiveHeroBanner
            username={session?.username}
            currentCompany={currentCompany}
            overview={overview}
            derived={derived}
            backupHealth={backupHealth}
            transitReport={transitReport}
          />

          {aiBrief && (
            <AIInsightBriefCard
              brief={aiBrief}
              fallbackTitle="AI Executive Briefing"
              onDismiss={() => setAiBrief(null)}
            />
          )}

          <SuggestionsPanel
            suggestions={suggestions}
            busyActionId={busyActionId}
            onExecuteAction={(s) => void handleExecuteSuggestion(s)}
          />

          <DashboardKpiGrid overview={overview} derived={derived} />

          <DashboardAnalyticsCharts overview={overview} />

          <PipelineAndOpsRow
            overview={overview}
            derived={derived}
            backupHealth={backupHealth}
            transitReport={transitReport}
            cepaReport={cepaReport}
            systemHealth={systemHealth}
            canBackup={canBackup}
            runningBackup={runningBackup}
            onRunBackup={() => void handleRunBackup()}
          />

          <CommunicationHubRow
            overview={overview}
            canViewAudit={canViewAudit}
            canOpsCenter={canOpsCenter}
            scanningExceptions={scanningExceptions}
            onScanExceptions={() => void handleScanExceptions()}
          />
        </>
      )}
    </div>
  );
}
