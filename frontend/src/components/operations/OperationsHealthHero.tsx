import * as React from 'react';
import { Link } from 'react-router-dom';
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  Cpu,
  Flame,
  ShieldAlert,
  ShieldCheck,
  Zap,
} from 'lucide-react';
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { cn } from '@/lib/utils';
import type { ExceptionCase, OperationsOverview } from '@/services/workflow-service';
import { formatExceptionLabel, getHealthBand } from './operations-utils';

interface OperationsHealthHeroProps {
  overview: OperationsOverview | null;
  exceptions: ExceptionCase[];
  onSelectBurstsTab?: () => void;
}

function RadialScoreGauge({
  label,
  score,
  subtitle,
}: {
  label: string;
  score: number | null;
  subtitle: string;
}) {
  const clamped = score === null ? 0 : Math.max(0, Math.min(100, score));
  const band = getHealthBand(clamped);
  const radius = 38;
  const circumference = 2 * Math.PI * radius;
  const dashOffset = circumference - (clamped / 100) * circumference;

  return (
    <div className="flex items-center gap-3.5 rounded-lg border border-border/70 bg-surface-elevated/60 p-3">
      <div className="relative flex h-24 w-24 shrink-0 items-center justify-center">
        <svg viewBox="0 0 96 96" className="h-24 w-24 -rotate-90" aria-hidden="true">
          <circle
            cx="48"
            cy="48"
            r={radius}
            fill="none"
            strokeWidth="8"
            className="stroke-muted"
          />
          <circle
            cx="48"
            cy="48"
            r={radius}
            fill="none"
            strokeWidth="8"
            strokeLinecap="round"
            strokeDasharray={circumference}
            strokeDashoffset={score === null ? circumference : dashOffset}
            className={cn('transition-all duration-500', band.strokeClass)}
          />
        </svg>
        <div className="absolute inset-0 flex flex-col items-center justify-center text-center">
          <span className={cn('text-lg font-bold tabular-nums leading-none', band.textClass)}>
            {score === null ? '—' : `${score.toFixed(0)}%`}
          </span>
          <span className="mt-1 text-[10px] font-medium uppercase tracking-wider text-muted-foreground">
            {score === null ? 'Pending' : band.label}
          </span>
        </div>
      </div>
      <div className="min-w-0 space-y-1">
        <div className="text-xs font-semibold text-foreground">{label}</div>
        <p className="text-[11px] leading-relaxed text-muted-foreground">{subtitle}</p>
        {score !== null && (
          <Badge variant={band.variant} className="text-[10px]">
            {band.label}
          </Badge>
        )}
      </div>
    </div>
  );
}

export function OperationsHealthHero({
  overview,
  exceptions,
  onSelectBurstsTab,
}: OperationsHealthHeroProps) {
  const jobs = overview?.jobs ?? [];
  const enabledJobs = jobs.filter((j) => j.isEnabled).length;
  const guardStoppedJobs = jobs.filter((j) => j.guardStopped).length;

  const activeExceptions = React.useMemo(
    () => exceptions.filter((e) => e.status === 'OPEN' || e.status === 'IN_PROGRESS'),
    [exceptions],
  );

  const slaCompliancePct = React.useMemo(() => {
    if (activeExceptions.length === 0) return 100;
    const breached = activeExceptions.filter((e) => e.slaStatus === 'BREACHED').length;
    return Math.round(((activeExceptions.length - breached) / activeExceptions.length) * 100);
  }, [activeExceptions]);

  const chartData = React.useMemo(() => {
    const types = ['OVERDUE_ETA', 'MISSING_BOE', 'MISSING_EXPENSE'];
    const map = new Map<string, { type: string; onTime: number; breached: number }>();
    for (const t of types) {
      map.set(t, { type: formatExceptionLabel(t), onTime: 0, breached: 0 });
    }
    for (const ex of activeExceptions) {
      const key = ex.exceptionType;
      if (!map.has(key)) {
        map.set(key, { type: formatExceptionLabel(key), onTime: 0, breached: 0 });
      }
      const entry = map.get(key)!;
      if (ex.slaStatus === 'BREACHED') {
        entry.breached += 1;
      } else {
        entry.onTime += 1;
      }
    }
    return Array.from(map.values());
  }, [activeExceptions]);

  return (
    <div className="grid gap-4 xl:grid-cols-12">
      {/* Left: Dual Radial Health & Stability Gauges */}
      <Card className="xl:col-span-12 @[1380px]:col-span-5">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Activity strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4 text-primary" />
              <CardTitle className="text-base">Operational Readiness</CardTitle>
            </div>
            <Badge variant={overview?.restoreLocked ? 'warning' : 'success'}>
              {overview?.restoreLocked ? 'Restore Lock Active' : 'Scheduler Active'}
            </Badge>
          </div>
          <CardDescription>
            Live workflow SLA posture and incident correlation stability.
          </CardDescription>
        </CardHeader>
        <CardContent className="grid gap-3 sm:grid-cols-2">
          <RadialScoreGauge
            label="Workflow Health"
            score={overview ? overview.workflowHealthScore : null}
            subtitle="Weighted by breached SLAs (-5) & open incidents (-10)."
          />
          <RadialScoreGauge
            label="System Stability"
            score={overview ? overview.systemStability : null}
            subtitle="Computed from 30m alert velocity & active incidents."
          />
        </CardContent>
      </Card>

      {/* Center: 2x2 Actionable KPI Grid */}
      <div className="grid gap-4 sm:grid-cols-2 xl:col-span-7 @[1380px]:col-span-4">
        <Card>
          <CardHeader className="pb-2">
            <div className="flex items-center justify-between gap-2">
              <CardDescription>Open Exceptions</CardDescription>
              <AlertTriangle strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4 shrink-0 text-warning" />
            </div>
            <div className="flex items-baseline justify-between gap-2">
              <CardTitle className="text-2xl tabular-nums">{overview?.openExceptions ?? 0}</CardTitle>
              <span className="text-xs font-medium text-muted-foreground tabular-nums">
                {slaCompliancePct}% within SLA
              </span>
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className={cn(
                  'h-full rounded-full transition-all',
                  (overview?.breachedSlaCount ?? 0) > 0 ? 'bg-destructive' : 'bg-success',
                )}
                style={{ width: `${slaCompliancePct}%` }}
              />
            </div>
            <div className="flex items-center justify-between text-xs">
              <span className={(overview?.breachedSlaCount ?? 0) > 0 ? 'font-medium text-destructive' : 'text-muted-foreground'}>
                {overview?.breachedSlaCount ?? 0} SLA breached
              </span>
              <span className="text-muted-foreground">{exceptions.length} total loaded</span>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <div className="flex items-center justify-between gap-2">
              <CardDescription>Open Incidents</CardDescription>
              <ShieldAlert strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4 shrink-0 text-destructive" />
            </div>
            <div className="flex items-baseline justify-between gap-2">
              <CardTitle className="text-2xl tabular-nums">{overview?.openIncidents ?? 0}</CardTitle>
              <Badge variant={(overview?.activeSuppressions ?? 0) > 0 ? 'info' : 'outline'} className="text-[10px]">
                {overview?.activeSuppressions ?? 0} suppressed
              </Badge>
            </div>
          </CardHeader>
          <CardContent className="text-xs text-muted-foreground">
            {(overview?.openIncidents ?? 0) === 0
              ? 'All correlated incidents resolved'
              : 'Requires Resolve Gate verification'}
          </CardContent>
        </Card>

        <Card
          className={cn(onSelectBurstsTab && 'cursor-pointer transition-colors hover:border-primary/40')}
          onClick={onSelectBurstsTab}
        >
          <CardHeader className="pb-2">
            <div className="flex items-center justify-between gap-2">
              <CardDescription>Failure Bursts (24h)</CardDescription>
              <Flame
                strokeWidth={ICON_STROKE_WIDTH}
                className={cn('h-4 w-4 shrink-0', (overview?.recentBursts ?? 0) > 0 ? 'text-warning' : 'text-muted-foreground')}
              />
            </div>
            <CardTitle className="text-2xl tabular-nums">{overview?.recentBursts ?? 0}</CardTitle>
          </CardHeader>
          <CardContent className="text-xs text-muted-foreground">
            {(overview?.recentBursts ?? 0) > 0
              ? '15m spike dampeners engaged'
              : 'No anomalous signal spikes'}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <div className="flex items-center justify-between gap-2">
              <CardDescription>Background Jobs</CardDescription>
              {guardStoppedJobs > 0 ? (
                <Zap strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4 shrink-0 text-destructive" />
              ) : (
                <Cpu strokeWidth={ICON_STROKE_WIDTH} className="h-4 w-4 shrink-0 text-success" />
              )}
            </div>
            <div className="flex items-baseline justify-between gap-2">
              <CardTitle className="text-2xl tabular-nums">
                {jobs.length > 0 ? `${enabledJobs}/${jobs.length}` : '—'}
              </CardTitle>
              <Link
                to="/admin/automation-center"
                className="inline-flex items-center gap-0.5 text-xs font-medium text-primary hover:underline"
              >
                Manage
                <ArrowUpRight className="h-3 w-3" />
              </Link>
            </div>
          </CardHeader>
          <CardContent className="text-xs">
            {guardStoppedJobs > 0 ? (
              <span className="font-medium text-destructive">
                {guardStoppedJobs} halted by circuit breaker
              </span>
            ) : (
              <span className="flex items-center gap-1 text-muted-foreground">
                <ShieldCheck className="h-3.5 w-3.5 text-success" />
                All job guards clear
              </span>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Right: Exception & SLA Breakdown Chart */}
      <Card className="xl:col-span-5 @[1380px]:col-span-3">
        <CardHeader className="pb-2">
          <CardTitle className="text-base">Active SLA Mix</CardTitle>
          <CardDescription>Open &amp; in-progress cases by SLA health.</CardDescription>
        </CardHeader>
        <CardContent>
          <div className="h-[146px] w-full">
            <ResponsiveContainer width="100%" height="100%" minWidth={180} minHeight={120}>
              <BarChart data={chartData} margin={{ top: 6, right: 8, left: -24, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                <XAxis
                  dataKey="type"
                  tick={{ fontSize: 10, fill: 'var(--muted-foreground)' }}
                  axisLine={false}
                  tickLine={false}
                />
                <YAxis
                  allowDecimals={false}
                  tick={{ fontSize: 10, fill: 'var(--muted-foreground)' }}
                  axisLine={false}
                  tickLine={false}
                />
                <Tooltip
                  cursor={{ fill: 'var(--muted)', opacity: 0.35 }}
                  contentStyle={{
                    backgroundColor: 'var(--card)',
                    borderColor: 'var(--border)',
                    borderRadius: '0.5rem',
                    fontSize: '12px',
                  }}
                />
                <Bar dataKey="onTime" name="On Time" stackId="a" fill="var(--info)" radius={[0, 0, 0, 0]} />
                <Bar dataKey="breached" name="Breached" stackId="a" fill="var(--destructive)" radius={[4, 4, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
