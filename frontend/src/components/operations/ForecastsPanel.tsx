import * as React from 'react';
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { TrendingUp } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { EmptyState } from '@/components/ui/state-view';
import { cn } from '@/lib/utils';
import type { FailureForecast } from '@/services/workflow-service';
import { parseForecastDetails } from './operations-utils';

interface ForecastsPanelProps {
  forecasts: FailureForecast[];
}

export function ForecastsPanel({ forecasts }: ForecastsPanelProps) {
  const chartData = React.useMemo(() => {
    return [...forecasts]
      .reverse()
      .map((f) => ({
        time: f.forecastTime.slice(11, 16) || f.forecastTime,
        fullTime: f.forecastTime,
        riskPct: Math.round(f.predictedProbability * 100),
        confidencePct: Math.round(f.confidenceScore * 100),
      }));
  }, [forecasts]);

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <div className="flex items-center gap-2">
            <TrendingUp className="h-4 w-4 text-primary" />
            <CardTitle>30-Minute Predictive Failure Trajectory</CardTitle>
          </div>
          <CardDescription>
            Predicted failure probability vs model confidence across recent operations ticks.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {forecasts.length === 0 ? (
            <EmptyState
              title="No forecasts generated yet"
              description="Run an Operations Tick to compute system stability and 30-minute predictive failure probability."
            />
          ) : (
            <div className="h-[220px] w-full">
              <ResponsiveContainer width="100%" height="100%" minWidth={220} minHeight={180}>
                <AreaChart data={chartData} margin={{ top: 10, right: 16, left: -16, bottom: 0 }}>
                  <defs>
                    <linearGradient id="opsRiskFill" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="var(--destructive)" stopOpacity={0.28} />
                      <stop offset="95%" stopColor="var(--destructive)" stopOpacity={0.02} />
                    </linearGradient>
                    <linearGradient id="opsConfFill" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="var(--primary)" stopOpacity={0.24} />
                      <stop offset="95%" stopColor="var(--primary)" stopOpacity={0.02} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                  <XAxis
                    dataKey="time"
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                  />
                  <YAxis
                    domain={[0, 100]}
                    unit="%"
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                  />
                  <Tooltip
                    contentStyle={{
                      backgroundColor: 'var(--card)',
                      borderColor: 'var(--border)',
                      borderRadius: '0.5rem',
                      fontSize: '12px',
                    }}
                  />
                  <Area
                    type="monotone"
                    dataKey="riskPct"
                    name="Failure Risk (%)"
                    stroke="var(--destructive)"
                    fill="url(#opsRiskFill)"
                    strokeWidth={2}
                  />
                  <Area
                    type="monotone"
                    dataKey="confidencePct"
                    name="Confidence (%)"
                    stroke="var(--primary)"
                    fill="url(#opsConfFill)"
                    strokeWidth={2}
                  />
                </AreaChart>
              </ResponsiveContainer>
            </div>
          )}
        </CardContent>
      </Card>

      {forecasts.length > 0 && (
        <div className="grid gap-3 md:grid-cols-2">
          {forecasts.map((f) => {
            const details = parseForecastDetails(f.detailsJson);
            const riskPct = Math.round(f.predictedProbability * 100);
            const confPct = Math.round(f.confidenceScore * 100);
            const riskVariant =
              riskPct >= 50 ? 'destructive' : riskPct >= 25 ? 'warning' : 'success';

            return (
              <Card key={f.forecastId}>
                <CardContent className="space-y-3 pt-4 text-sm">
                  <div className="flex items-start justify-between gap-2">
                    <div>
                      <div className="font-semibold text-foreground">
                        {f.sourceModule} / {f.eventType}
                      </div>
                      <div className="text-xs text-muted-foreground">
                        {f.forecastTime} &bull; {f.horizonMinutes || details.horizonMinutes || 30}m horizon
                      </div>
                    </div>
                    <Badge variant={riskVariant}>Risk {riskPct}%</Badge>
                  </div>

                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between text-xs text-muted-foreground">
                      <span>Failure Probability</span>
                      <span className="font-mono font-medium text-foreground tabular-nums">{riskPct}%</span>
                    </div>
                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                      <div
                        className={cn(
                          'h-full rounded-full transition-all',
                          riskPct >= 50 ? 'bg-destructive' : riskPct >= 25 ? 'bg-warning' : 'bg-success',
                        )}
                        style={{ width: `${riskPct}%` }}
                      />
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-2 text-xs text-muted-foreground">
                    <span>Confidence: <strong className="text-foreground">{confPct}%</strong></span>
                    {details.recentAlerts30m !== undefined && (
                      <span>30m Signals: <strong className="text-foreground">{details.recentAlerts30m}</strong></span>
                    )}
                    {details.openIncidents !== undefined && (
                      <span>Open Incidents: <strong className="text-foreground">{details.openIncidents}</strong></span>
                    )}
                  </div>
                  {(f.primaryTrigger || f.trendSummary) && (
                    <div className="rounded bg-muted/60 px-2.5 py-1.5 text-[11px] text-muted-foreground">
                      {f.primaryTrigger && (
                        <div>Trigger: <span className="font-mono text-foreground">{f.primaryTrigger}</span></div>
                      )}
                      {f.trendSummary && <div>{f.trendSummary}</div>}
                    </div>
                  )}
                </CardContent>
              </Card>
            );
          })}
        </div>
      )}
    </div>
  );
}
