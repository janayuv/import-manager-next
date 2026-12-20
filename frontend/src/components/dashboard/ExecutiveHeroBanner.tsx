import { useNavigate } from 'react-router-dom';
import {
  Activity,
  Building2,
  FileCheck2,
  PackageSearch,
  ShieldCheck,
  Sparkles,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { cn } from '@/lib/utils';
import type { DashboardOverview } from '@/services/dashboard-settings-service';
import type { BackupHealthStatus } from '@/services/data-ops-service';
import type { TransitShipmentReport } from '@/services/shipment-invoice-service';
import type { Company } from '@/types/company';
import {
  buildExecutiveBriefing,
  formatCompactINR,
  formatWholeINR,
  getTimeGreeting,
  type DashboardDerivedMetrics,
} from './dashboard-utils';

interface ExecutiveHeroBannerProps {
  username?: string;
  currentCompany: Company | null;
  overview: DashboardOverview;
  derived: DashboardDerivedMetrics;
  backupHealth: BackupHealthStatus | null;
  transitReport: TransitShipmentReport | null;
  canWrite?: boolean;
}

export function ExecutiveHeroBanner({
  username,
  currentCompany,
  overview,
  derived,
  backupHealth,
  transitReport,
  canWrite = true,
}: ExecutiveHeroBannerProps) {
  const navigate = useNavigate();
  const k = overview.kpis;
  const greeting = getTimeGreeting();
  const briefing = buildExecutiveBriefing(overview, derived, backupHealth, transitReport);

  const healthTone =
    k.workflowHealthScore >= 90
      ? { label: 'Optimal', badge: 'success' as const, bar: 'bg-success', text: 'text-success' }
      : k.workflowHealthScore >= 70
      ? { label: 'Attention Needed', badge: 'warning' as const, bar: 'bg-warning', text: 'text-warning' }
      : { label: 'At Risk', badge: 'destructive' as const, bar: 'bg-destructive', text: 'text-destructive' };

  return (
    <Card className="overflow-hidden border-border bg-card shadow-sm">
      <div className="grid grid-cols-1 divide-y divide-border lg:grid-cols-12 lg:divide-x lg:divide-y-0">
        {/* Left: Executive Briefing & App Communication */}
        <div className="flex flex-col justify-between gap-4 p-5 lg:col-span-7">
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="info" className="font-medium">
                <Sparkles className="h-3 w-3" strokeWidth={ICON_STROKE_WIDTH} />
                Executive Briefing
              </Badge>
              {currentCompany && (
                <Badge
                  variant="outline"
                  className="gap-1.5 bg-surface-elevated/60"
                  title={currentCompany.name}
                >
                  <Building2 className="h-3 w-3 text-muted-foreground" strokeWidth={ICON_STROKE_WIDTH} />
                  <span className="font-mono text-[11px]">{currentCompany.shortCode}</span>
                  {currentCompany.iecCode && (
                    <span className="text-[10px] text-muted-foreground">IEC {currentCompany.iecCode}</span>
                  )}
                </Badge>
              )}
              <Badge variant={overview.cacheHit ? 'secondary' : 'success'}>
                {overview.cacheHit ? '180s Cache Hit' : 'Live SQL Aggregation'}
              </Badge>
            </div>

            <div>
              <h2 className="text-lg font-semibold tracking-tight text-foreground sm:text-xl">
                {greeting}
                {username ? `, ${username}` : ''}.
              </h2>
              <p className="mt-1 text-sm leading-relaxed text-muted-foreground">{briefing}</p>
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/70 pt-3">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
              <span>
                Window:{' '}
                <strong className="font-medium text-foreground">
                  {overview.financialYear === 'all'
                    ? 'All Financial Years'
                    : `FY ${overview.financialYear} (${overview.startDate} to ${overview.endDate})`}
                </strong>
              </span>
              {overview.lastSnapshotDate && (
                <span>
                  Snapshot: <strong className="font-mono text-foreground">{overview.lastSnapshotDate}</strong>
                </span>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1.5 text-xs"
                onClick={() => navigate(canWrite ? '/boe-entry' : '/boe')}
              >
                <FileCheck2 className="h-3.5 w-3.5 text-success" strokeWidth={ICON_STROKE_WIDTH} />
                {canWrite ? 'BOE Entry' : 'BOE Registry'}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1.5 text-xs"
                onClick={() => navigate('/reports/landed-cost')}
              >
                <PackageSearch className="h-3.5 w-3.5 text-info" strokeWidth={ICON_STROKE_WIDTH} />
                Landed Cost
              </Button>
              <Button
                type="button"
                size="sm"
                variant="default"
                className="h-7 text-xs"
                onClick={() => navigate('/shipment-wizard')}
              >
                New Shipment
              </Button>
            </div>
          </div>
        </div>

        {/* Right: Landed Cost Exposure & Workflow Health Meter */}
        <CardContent className="flex flex-col justify-between gap-4 bg-surface-elevated/45 p-5 lg:col-span-5">
          <div className="grid grid-cols-2 gap-3">
            <div className="rounded-lg border border-border/80 bg-card p-3">
              <div className="ui-overline">Total Landed Exposure</div>
              <div
                className="mt-1 text-xl font-bold tracking-tight text-foreground tabular-nums"
                title={formatWholeINR(derived.totalLandedExposureInr)}
              >
                {formatCompactINR(derived.totalLandedExposureInr)}
              </div>
              <p className="mt-0.5 text-[11px] text-muted-foreground tabular-nums">
                Assessable + Duty + Basic Exp
              </p>
            </div>

            <div className="rounded-lg border border-border/80 bg-card p-3">
              <div className="flex items-center justify-between gap-1">
                <span className="ui-overline">Effective Duty</span>
                <Activity className="h-3.5 w-3.5 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              </div>
              <div className="mt-1 text-xl font-bold tracking-tight text-foreground tabular-nums">
                {derived.effectiveDutyRatePct.toFixed(1)}%
              </div>
              <p className="mt-0.5 text-[11px] text-muted-foreground tabular-nums">
                {formatCompactINR(k.totalCustomsDutyInr)} customs duty
              </p>
            </div>
          </div>

          <div className="rounded-lg border border-border/80 bg-card p-3.5">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <ShieldCheck className={cn('h-4 w-4', healthTone.text)} strokeWidth={ICON_STROKE_WIDTH} />
                <span className="text-xs font-semibold text-foreground">Workflow Health Score</span>
              </div>
              <div className="flex items-center gap-2">
                <Badge variant={healthTone.badge} className="text-[10px]">
                  {healthTone.label}
                </Badge>
                <span className="font-mono text-sm font-bold text-primary tabular-nums">
                  {k.workflowHealthScore.toFixed(1)} / 100
                </span>
              </div>
            </div>
            <div className="mt-2.5 h-2 w-full overflow-hidden rounded-full bg-muted">
              <div
                className={cn('h-full rounded-full transition-all duration-500', healthTone.bar)}
                style={{ width: `${Math.max(0, Math.min(100, k.workflowHealthScore))}%` }}
              />
            </div>
            <div className="mt-2 flex items-center justify-between text-[11px] text-muted-foreground tabular-nums">
              <span>{k.openExceptionCount} open exceptions</span>
              <span>{k.slaBreachCount} SLA breaches</span>
              <span>{k.openIncidentCount} incidents</span>
            </div>
          </div>
        </CardContent>
      </div>
    </Card>
  );
}
