import * as React from 'react';
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { BarChart3, TrendingUp } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { cn } from '@/lib/utils';
import type { DashboardOverview } from '@/services/dashboard-settings-service';
import { formatCompactINR, formatWholeINR } from './dashboard-utils';

interface DashboardAnalyticsChartsProps {
  overview: DashboardOverview;
}

interface CustomTooltipPayloadItem {
  name?: string;
  value?: number;
  color?: string;
  dataKey?: string;
  payload?: Record<string, unknown>;
}

function ChartTooltip({
  active,
  payload,
  label,
  isVolumeMode = false,
}: {
  active?: boolean;
  payload?: CustomTooltipPayloadItem[];
  label?: string;
  isVolumeMode?: boolean;
}) {
  if (!active || !payload || payload.length === 0) return null;

  const extra = payload[0]?.payload as
    | {
        supplierName?: string;
        shipments?: number;
        shipmentCount?: number;
        importValueInr?: number;
        customsDutyInr?: number;
      }
    | undefined;

  return (
    <div className="rounded-lg border border-border bg-card/95 p-3 text-xs shadow-lg backdrop-blur-md">
      <div className="mb-1.5 flex items-center justify-between gap-4 border-b border-border/60 pb-1 font-semibold text-foreground">
        <span>{String(extra?.supplierName ?? label ?? '')}</span>
        {typeof extra?.shipments === 'number' && (
          <span className="font-mono text-[11px] font-normal text-muted-foreground">
            {extra.shipments} shipment{extra.shipments === 1 ? '' : 's'}
          </span>
        )}
        {typeof extra?.shipmentCount === 'number' && (
          <span className="font-mono text-[11px] font-normal text-muted-foreground">
            {extra.shipmentCount} shipment{extra.shipmentCount === 1 ? '' : 's'}
          </span>
        )}
      </div>
      <div className="space-y-1">
        {payload.map((entry) => {
          const val = Number(entry.value ?? 0);
          const isCount = isVolumeMode && entry.dataKey === 'shipments';
          return (
            <div key={String(entry.name)} className="flex items-center justify-between gap-4">
              <span className="flex items-center gap-1.5 text-muted-foreground">
                <span
                  className="inline-block h-2 w-2 rounded-full"
                  style={{ backgroundColor: entry.color || 'var(--primary)' }}
                />
                {entry.name}
              </span>
              <span className="font-mono font-medium text-foreground tabular-nums">
                {isCount ? `${val} shipments` : formatWholeINR(val)}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

function truncateAxisLabel(value: string, maxLen = 15): string {
  const clean = value.trim();
  if (clean.length <= maxLen) return clean;
  return `${clean.slice(0, maxLen - 1)}…`;
}

export function DashboardAnalyticsCharts({ overview }: DashboardAnalyticsChartsProps) {
  const [trendMode, setTrendMode] = React.useState<'value_duty' | 'expenses'>('value_duty');

  const topSuppliers = overview.supplierBreakdown.slice(0, 5);
  const totalSupplierValue = overview.supplierBreakdown.reduce(
    (sum, s) => sum + (s.totalAssessableInr || 0),
    0,
  );
  const supplierShareDenominator =
    overview.kpis.totalImportValueInr > 0
      ? overview.kpis.totalImportValueInr
      : totalSupplierValue;

  return (
    <div className="grid gap-4 lg:grid-cols-2">
      {/* Monthly Trends Chart */}
      <Card className="border-border bg-card shadow-sm">
        <CardHeader className="flex flex-col gap-2 pb-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <div className="flex items-center gap-2">
              <TrendingUp className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              <CardTitle className="text-base">Monthly Import &amp; Customs Duty Trends</CardTitle>
            </div>
            <CardDescription>
              {trendMode === 'value_duty'
                ? 'Assessable import value vs customs duty liability (INR)'
                : 'Basic import expenses vs monthly shipment throughput'}
            </CardDescription>
          </div>
          <div className="flex items-center gap-1 rounded-lg border border-border bg-surface-elevated/60 p-1">
            <button
              type="button"
              onClick={() => setTrendMode('value_duty')}
              className={cn(
                'rounded-md px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer',
                trendMode === 'value_duty'
                  ? 'bg-card text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              Value &amp; Duty
            </button>
            <button
              type="button"
              onClick={() => setTrendMode('expenses')}
              className={cn(
                'rounded-md px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer',
                trendMode === 'expenses'
                  ? 'bg-card text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              Expenses &amp; Vol
            </button>
          </div>
        </CardHeader>

        <CardContent className="h-72 pt-1">
          {overview.monthlyTrends.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center rounded-lg border border-dashed border-border/80 bg-surface-elevated/30 text-center">
              <p className="text-sm font-medium text-muted-foreground">
                No shipment activity in selected period.
              </p>
              <p className="mt-1 text-xs text-muted-foreground">
                Monthly trends will appear automatically as shipments and BOEs are recorded.
              </p>
            </div>
          ) : (
            <ResponsiveContainer width="100%" height="100%">
              {trendMode === 'value_duty' ? (
                <AreaChart data={overview.monthlyTrends} margin={{ top: 8, right: 10, left: 0, bottom: 0 }}>
                  <defs>
                    <linearGradient id="dashAssessableGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="var(--primary)" stopOpacity={0.28} />
                      <stop offset="95%" stopColor="var(--primary)" stopOpacity={0.02} />
                    </linearGradient>
                    <linearGradient id="dashDutyGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="var(--warning)" stopOpacity={0.28} />
                      <stop offset="95%" stopColor="var(--warning)" stopOpacity={0.02} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                  <XAxis
                    dataKey="period"
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                  />
                  <YAxis
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                    width={68}
                    tickFormatter={(val) => formatCompactINR(Number(val))}
                  />
                  <Tooltip content={<ChartTooltip />} />
                  <Area
                    key="importValueInr"
                    type="monotone"
                    dataKey="importValueInr"
                    name="Assessable Value"
                    stroke="var(--primary)"
                    strokeWidth={2}
                    fill="url(#dashAssessableGrad)"
                    isAnimationActive={false}
                  />
                  <Area
                    key="customsDutyInr"
                    type="monotone"
                    dataKey="customsDutyInr"
                    name="Customs Duty"
                    stroke="var(--warning)"
                    strokeWidth={2}
                    fill="url(#dashDutyGrad)"
                    isAnimationActive={false}
                  />
                </AreaChart>
              ) : (
                <ComposedChart data={overview.monthlyTrends} margin={{ top: 8, right: 8, left: 0, bottom: 0 }}>
                  <defs>
                    <linearGradient id="dashExpenseGrad" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="5%" stopColor="var(--info)" stopOpacity={0.28} />
                      <stop offset="95%" stopColor="var(--info)" stopOpacity={0.02} />
                    </linearGradient>
                  </defs>
                  <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                  <XAxis
                    dataKey="period"
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                  />
                  <YAxis
                    yAxisId="inr"
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                    width={68}
                    tickFormatter={(val) => formatCompactINR(Number(val))}
                  />
                  <YAxis
                    yAxisId="count"
                    orientation="right"
                    allowDecimals={false}
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                    width={36}
                  />
                  <Tooltip content={<ChartTooltip isVolumeMode />} />
                  <Area
                    key="basicExpensesInr"
                    yAxisId="inr"
                    type="monotone"
                    dataKey="basicExpensesInr"
                    name="Basic Expenses"
                    stroke="var(--info)"
                    strokeWidth={2}
                    fill="url(#dashExpenseGrad)"
                    isAnimationActive={false}
                  />
                  <Line
                    key="shipments"
                    yAxisId="count"
                    type="monotone"
                    dataKey="shipments"
                    name="Shipments"
                    stroke="var(--success)"
                    strokeWidth={2}
                    dot={{ r: 3, fill: 'var(--success)' }}
                    isAnimationActive={false}
                  />
                </ComposedChart>
              )}
            </ResponsiveContainer>
          )}
        </CardContent>
      </Card>

      {/* Top Suppliers Chart & Concentration Breakdown */}
      <Card className="border-border bg-card shadow-sm">
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <BarChart3 className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              <CardTitle className="text-base">Top Suppliers by Assessable Import Value</CardTitle>
            </div>
            {overview.supplierBreakdown.length > 0 && (
              <Badge variant="outline" className="font-mono text-[11px]">
                Top {overview.supplierBreakdown.length}
              </Badge>
            )}
          </div>
          <CardDescription>
            Cumulative customs valuation, duty liability &amp; share of total imports
          </CardDescription>
        </CardHeader>

        <CardContent className="space-y-4 pt-1">
          <div className="h-60">
            {overview.supplierBreakdown.length === 0 ? (
              <div className="flex h-full flex-col items-center justify-center rounded-lg border border-dashed border-border/80 bg-surface-elevated/30 text-center">
                <p className="text-sm font-medium text-muted-foreground">
                  No supplier valuation data recorded yet.
                </p>
                <p className="mt-1 text-xs text-muted-foreground">
                  Complete a BOE calculation to rank vendors by assessable import exposure.
                </p>
              </div>
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <BarChart
                  data={overview.supplierBreakdown}
                  margin={{ top: 8, right: 12, left: 0, bottom: 18 }}
                >
                  <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                  <XAxis
                    dataKey="supplierName"
                    interval={0}
                    angle={-18}
                    textAnchor="end"
                    height={54}
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    tickFormatter={(val) => truncateAxisLabel(String(val ?? ''), 15)}
                    axisLine={false}
                    tickLine={false}
                  />
                  <YAxis
                    tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                    axisLine={false}
                    tickLine={false}
                    width={68}
                    tickFormatter={(val) => formatCompactINR(Number(val))}
                  />
                  <Tooltip content={<ChartTooltip />} />
                  <Bar
                    dataKey="totalAssessableInr"
                    name="Assessable INR"
                    fill="var(--primary)"
                    radius={[4, 4, 0, 0]}
                  />
                  <Bar
                    dataKey="totalDutyInr"
                    name="Duty INR"
                    fill="var(--success)"
                    radius={[4, 4, 0, 0]}
                  />
                </BarChart>
              </ResponsiveContainer>
            )}
          </div>

          {topSuppliers.length > 0 && (
            <div className="space-y-1.5 border-t border-border/70 pt-3">
              {topSuppliers.slice(0, 3).map((sup) => {
                const share =
                  supplierShareDenominator > 0
                    ? (sup.totalAssessableInr / supplierShareDenominator) * 100
                    : 0;
                return (
                  <div
                    key={sup.supplierId || sup.supplierName}
                    className="flex items-center justify-between gap-2 text-xs"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="truncate font-medium text-foreground">{sup.supplierName}</span>
                      <span className="text-[11px] text-muted-foreground tabular-nums">
                        ({sup.shipmentCount} ship{sup.shipmentCount === 1 ? '' : 's'})
                      </span>
                    </div>
                    <div className="flex items-center gap-2 font-mono tabular-nums">
                      <span className="text-foreground">{formatCompactINR(sup.totalAssessableInr)}</span>
                      <Badge variant="secondary" className="text-[10px]">
                        {share.toFixed(0)}%
                      </Badge>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
