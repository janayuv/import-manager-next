import * as React from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { BarChart3, DatabaseBackup, LayoutList, Loader2, RefreshCw, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import { AIInsightBriefCard } from '@/components/ai/AIInsightBriefCard';
import { CommunicationHubRow } from '@/components/dashboard/CommunicationHubRow';
import { DailyActionDesk } from '@/components/dashboard/DailyActionDesk';
import { DashboardAnalyticsCharts } from '@/components/dashboard/DashboardAnalyticsCharts';
import { DashboardKpiGrid } from '@/components/dashboard/DashboardKpiGrid';
import { ExecutiveHeroBanner } from '@/components/dashboard/ExecutiveHeroBanner';
import { PipelineAndOpsRow } from '@/components/dashboard/PipelineAndOpsRow';
import { SuggestionsPanel } from '@/components/dashboard/SuggestionsPanel';
import {
  buildDashboardSuggestions,
  computeDerivedMetrics,
  getCurrentIndianFY,
  getPendingTallyExpenseRows,
  getPendingTallyShipmentRows,
  isTallyBOEVoucherPending,
  isTallyPurchaseInvoicePending,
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { aiService, type AIInsightBriefResult, type AISettings } from '@/services/ai-service';
import { cepaService } from '@/services/cepa-service';
import {
  dashboardService,
  type DashboardActionQueues,
  type DashboardOverview,
} from '@/services/dashboard-settings-service';
import { backupService, type BackupHealthStatus } from '@/services/data-ops-service';
import { gmailAgentService } from '@/services/gmail-agent-service';
import {
  fetchSystemHealthSummary,
  runVerifiedBackup,
  type SystemHealthSummary,
} from '@/services/health-service';
import { rodtepService } from '@/services/rodtep-service';
import { shipmentService, type TransitShipmentReport } from '@/services/shipment-invoice-service';
import {
  tallyService,
  type TallyExpenseQueueRow,
  type TallyPushQueueRow,
} from '@/services/tally-service';
import { workflowService, type OperationsOverview } from '@/services/workflow-service';
import type { CEPASavingsReport } from '@/types/cepa';
import type { RoDTEPScrip } from '@/types/rodtep';

type DashboardTab = 'action-desk' | 'analytics';

export function DashboardPage() {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const { session, hasPermission } = useAuth();
  const { currentCompany } = useCompany();

  const canRebuild = hasPermission('data.write');
  const canViewAudit = hasPermission('admin.activity_log');
  const canBackup = hasPermission('backup.create');
  const canOpsCenter = hasPermission('automation.ops_center');
  const canSystemHealth = hasPermission('admin.system_health');

  const initialTab: DashboardTab =
    searchParams.get('tab') === 'analytics' ? 'analytics' : 'action-desk';
  const [activeTab, setActiveTab] = React.useState<DashboardTab>(initialTab);
  const [financialYear, setFinancialYear] = React.useState('all');

  const [overview, setOverview] = React.useState<DashboardOverview | null>(null);
  const [actionQueues, setActionQueues] = React.useState<DashboardActionQueues | null>(null);
  const [tallyShipments, setTallyShipments] = React.useState<TallyPushQueueRow[]>([]);
  const [tallyExpenses, setTallyExpenses] = React.useState<TallyExpenseQueueRow[]>([]);
  const [gmailPendingCount, setGmailPendingCount] = React.useState(0);
  const [aiSettings, setAiSettings] = React.useState<AISettings | null>(null);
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

  // Sync tab changes from URL query params if user navigates directly.
  React.useEffect(() => {
    const param = searchParams.get('tab');
    if (param === 'analytics' && activeTab !== 'analytics') {
      setActiveTab('analytics');
    } else if (param !== 'analytics' && activeTab !== 'action-desk' && param !== null) {
      setActiveTab('action-desk');
    }
  }, [searchParams, activeTab]);

  // Clear stale AI briefing whenever financial year filter changes.
  React.useEffect(() => {
    setAiBrief(null);
  }, [financialYear]);

  const handleTabChange = (nextTab: string) => {
    const resolved: DashboardTab = nextTab === 'analytics' ? 'analytics' : 'action-desk';
    setActiveTab(resolved);
    const next = new URLSearchParams(searchParams);
    if (resolved === 'analytics') {
      next.set('tab', 'analytics');
    } else {
      next.delete('tab');
    }
    setSearchParams(next, { replace: true });
  };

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
          typeof backupService?.getBackupHealth === 'function'
            ? Promise.resolve(backupService.getBackupHealth()).catch(() => null)
            : Promise.resolve(null),
        ]);
        setOverview(data);
        if (bh) setBackupHealth(bh);

        // Non-blocking enrichment for the 5 Action Desk queues, AI status, and analytics modules.
        const [
          queuesRes,
          tallyShipRes,
          tallyExpRes,
          gmailRes,
          aiCfgRes,
          transitRes,
          rodtepRes,
          cepaRes,
          opsRes,
          healthRes,
        ] = await Promise.allSettled([
          typeof dashboardService?.getActionQueues === 'function'
            ? dashboardService.getActionQueues()
            : Promise.resolve(null),
          typeof tallyService?.listEligibleShipments === 'function'
            ? tallyService.listEligibleShipments('')
            : Promise.resolve([]),
          typeof tallyService?.listEligibleExpenseInvoices === 'function'
            ? tallyService.listEligibleExpenseInvoices('')
            : Promise.resolve([]),
          typeof gmailAgentService?.getPendingCount === 'function'
            ? gmailAgentService.getPendingCount()
            : Promise.resolve(null),
          typeof aiService?.getSettings === 'function'
            ? aiService.getSettings()
            : Promise.resolve(null),
          typeof shipmentService?.getTransitShipmentReport === 'function'
            ? shipmentService.getTransitShipmentReport({})
            : Promise.resolve(null),
          typeof rodtepService?.listScrips === 'function'
            ? rodtepService.listScrips('ALL', 'ACTIVE', '')
            : Promise.resolve([]),
          typeof cepaService?.getSavingsReport === 'function'
            ? cepaService.getSavingsReport({
                startDate: data.startDate || '',
                endDate: data.endDate || '',
                tradeAgreement: '',
                supplierId: '',
                countryOfOrigin: '',
                onlyReconciled: false,
                search: '',
              })
            : Promise.resolve(null),
          canOpsCenter && typeof workflowService?.getOperationsOverview === 'function'
            ? workflowService.getOperationsOverview()
            : Promise.resolve(null),
          canSystemHealth && typeof fetchSystemHealthSummary === 'function'
            ? fetchSystemHealthSummary()
            : Promise.resolve(null),
        ]);

        if (queuesRes.status === 'fulfilled' && queuesRes.value) {
          setActionQueues(queuesRes.value);
        }
        if (tallyShipRes.status === 'fulfilled' && Array.isArray(tallyShipRes.value)) {
          setTallyShipments(tallyShipRes.value);
        }
        if (tallyExpRes.status === 'fulfilled' && Array.isArray(tallyExpRes.value)) {
          setTallyExpenses(tallyExpRes.value);
        }
        if (gmailRes.status === 'fulfilled' && gmailRes.value) {
          setGmailPendingCount(gmailRes.value.needsActionTotal ?? 0);
        }
        if (aiCfgRes.status === 'fulfilled' && aiCfgRes.value) {
          setAiSettings(aiCfgRes.value);
        }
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

  const pendingExpenseRows = React.useMemo(
    () => getPendingTallyExpenseRows(tallyExpenses),
    [tallyExpenses],
  );
  const pendingTallyShipments = React.useMemo(
    () => getPendingTallyShipmentRows(tallyShipments, 'all'),
    [tallyShipments],
  );
  const boeVoucherPendingCount = React.useMemo(
    () => pendingTallyShipments.filter(isTallyBOEVoucherPending).length,
    [pendingTallyShipments],
  );
  const purchaseInvPendingCount = React.useMemo(
    () => pendingTallyShipments.filter(isTallyPurchaseInvoicePending).length,
    [pendingTallyShipments],
  );

  const currentFY = React.useMemo(() => getCurrentIndianFY(), []);
  const scopedTransitReport =
    financialYear === 'all' || financialYear === currentFY ? transitReport : null;

  const derived = React.useMemo(
    () => (overview ? computeDerivedMetrics(overview, rodtepScrips) : null),
    [overview, rodtepScrips],
  );

  const handleGenerateAIBrief = async () => {
    if (!overview || !derived) return;
    if (aiSettings && !aiSettings.enabled) {
      toast.info('AI assistance is disabled. Enable a provider in Settings to generate briefings.', {
        action: {
          label: 'Open Settings',
          onClick: () => navigate('/settings'),
        },
      });
      return;
    }
    setGeneratingBrief(true);
    try {
      const payload = {
        financialYear: overview.financialYear || 'all',
        kpis: overview.kpis,
        actionQueues: {
          arrivingThisWeekCount: actionQueues?.arrivingThisWeek.length ?? 0,
          overdueEtaCount: actionQueues?.overdueEtaCount ?? overview.kpis.overdueEtaCount,
          deliveredMissingExpensesCount: actionQueues?.deliveredMissingExpenses.length ?? 0,
          tallyExpenseBillsPendingCount: pendingExpenseRows.length,
          tallyBoeAndInvoicePendingCount: pendingTallyShipments.length,
          tallyBoeVoucherPendingCount: boeVoucherPendingCount,
          tallyPurchaseInvoicePendingCount: purchaseInvPendingCount,
          boeDoneDeliveryPendingCount: actionQueues?.boeDoneDeliveryPending.length ?? 0,
          topArriving: (actionQueues?.arrivingThisWeek ?? []).slice(0, 3).map((s) => ({
            invoiceNumber: s.invoiceNumber,
            eta: s.eta,
            daysUntilEta: s.daysUntilEta,
            isOverdue: s.isOverdue,
          })),
          oldestDeliveredNoExpense: (actionQueues?.deliveredMissingExpenses ?? [])
            .slice(0, 3)
            .map((s) => ({
              invoiceNumber: s.invoiceNumber,
              daysSinceDelivery: s.daysSinceDelivery,
            })),
          oldestBoeNoDelivery: (actionQueues?.boeDoneDeliveryPending ?? []).slice(0, 3).map((s) => ({
            invoiceNumber: s.invoiceNumber,
            beNumber: s.beNumber,
            daysSinceBoe: s.daysSinceBoe,
          })),
        },
        gmailPendingCount,
        alerts: overview.alerts.map((a) => ({
          kind: a.kind,
          severity: a.severity,
          title: a.title,
          count: a.count,
        })),
        topSuppliers: overview.supplierBreakdown.slice(0, 5),
        activeRodtepScrips: rodtepScrips.length,
        rodtepAvailableInr: derived.rodtepAvailableInr,
        rodtepExpiringSoonCount: derived.rodtepExpiringSoonCount,
        cepaSavingsInr: cepaReport?.kpis?.totalSavings ?? 0,
        cepaMissedSavingsInr: cepaReport?.kpis?.missedOpportunityValueInr ?? 0,
        backupStatus: backupHealth?.status ?? overview.kpis.backupHealthStatus ?? 'UNKNOWN',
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

  const suggestions = React.useMemo(() => {
    if (!overview || !derived) return [];
    return buildDashboardSuggestions({
      overview,
      derived,
      backupHealth,
      transitReport: scopedTransitReport,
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
    scopedTransitReport,
    cepaReport,
    opsOverview,
    systemHealth,
    currentCompany,
    canRebuild,
    canBackup,
    canOpsCenter,
  ]);

  const totalActionItems =
    (actionQueues?.arrivingThisWeek.length ?? 0) +
    (actionQueues?.deliveredMissingExpenses.length ?? 0) +
    pendingExpenseRows.length +
    pendingTallyShipments.length +
    (actionQueues?.boeDoneDeliveryPending.length ?? 0);

  return (
    <div className="ui-page-stack">
      <PageHeader
        title="ERP Executive Dashboard"
        description="Daily action queues, AI-assisted prioritization, and real-time FY analytics sourced from encrypted SQLite records."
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
        <Tabs value={activeTab} onValueChange={handleTabChange} className="space-y-4">
          <TabsList className="grid w-full max-w-md grid-cols-2">
            <TabsTrigger value="action-desk" className="gap-1.5 text-xs sm:text-sm">
              <LayoutList className="h-3.5 w-3.5" />
              Daily Action Desk
              {totalActionItems > 0 && (
                <span className="ml-1 rounded-full bg-primary/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-primary tabular-nums">
                  {totalActionItems}
                </span>
              )}
            </TabsTrigger>
            <TabsTrigger value="analytics" className="gap-1.5 text-xs sm:text-sm">
              <BarChart3 className="h-3.5 w-3.5" />
              Executive Analytics
            </TabsTrigger>
          </TabsList>

          <TabsContent value="action-desk" className="mt-0 space-y-4">
            <DailyActionDesk
              username={session?.username}
              currentCompany={currentCompany}
              overview={overview}
              derived={derived}
              actionQueues={actionQueues}
              tallyShipments={tallyShipments}
              tallyExpenses={tallyExpenses}
              gmailPendingCount={gmailPendingCount}
              backupHealth={backupHealth}
              aiSettings={aiSettings}
              aiBrief={aiBrief}
              generatingBrief={generatingBrief}
              canBackup={canBackup}
              canWrite={canRebuild}
              runningBackup={runningBackup}
              onGenerateBrief={() => void handleGenerateAIBrief()}
              onDismissBrief={() => setAiBrief(null)}
              onRunBackup={() => void handleRunBackup()}
              onSwitchToAnalytics={() => handleTabChange('analytics')}
            />
          </TabsContent>

          <TabsContent value="analytics" className="mt-0 space-y-6">
            <ExecutiveHeroBanner
              username={session?.username}
              currentCompany={currentCompany}
              overview={overview}
              derived={derived}
              backupHealth={backupHealth}
              transitReport={scopedTransitReport}
              canWrite={canRebuild}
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

            <DashboardKpiGrid
              overview={overview}
              derived={derived}
              canWrite={canRebuild}
              canSystemHealth={canSystemHealth}
              tallyPendingCount={pendingExpenseRows.length + pendingTallyShipments.length}
              gmailPendingCount={gmailPendingCount}
            />

            <DashboardAnalyticsCharts overview={overview} />

            <PipelineAndOpsRow
              overview={overview}
              derived={derived}
              backupHealth={backupHealth}
              transitReport={scopedTransitReport}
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
              canWrite={canRebuild}
              scanningExceptions={scanningExceptions}
              onScanExceptions={() => void handleScanExceptions()}
            />
          </TabsContent>
        </Tabs>
      )}
    </div>
  );
}
