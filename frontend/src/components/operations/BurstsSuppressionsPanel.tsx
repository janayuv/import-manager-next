import * as React from 'react';
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { BellOff, Flame } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { EmptyState } from '@/components/ui/state-view';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import type {
  FailureBurstRecord,
  IncidentSuppressionRecord,
} from '@/services/workflow-service';
import { incidentSeverityBadgeVariant } from './operations-utils';

interface BurstsSuppressionsPanelProps {
  bursts: FailureBurstRecord[];
  suppressions: IncidentSuppressionRecord[];
}

export function BurstsSuppressionsPanel({
  bursts,
  suppressions,
}: BurstsSuppressionsPanelProps) {
  const burstChartData = React.useMemo(() => {
    return [...bursts]
      .slice(0, 8)
      .reverse()
      .map((b) => ({
        name: `${b.sourceModule}:${b.eventType}`,
        baselineRate: Number(b.baselineRate.toFixed(2)),
        currentRate: Number(b.currentRate.toFixed(2)),
        events: b.eventCount,
      }));
  }, [bursts]);

  return (
    <div className="space-y-4">
      {/* Burst Rate Comparison Chart */}
      <Card>
        <CardHeader>
          <div className="flex items-center gap-2">
            <Flame className="h-4 w-4 text-warning" />
            <CardTitle>Signal Burst Rate vs Baseline</CardTitle>
          </div>
          <CardDescription>
            Detects repeated alert signal spikes (&ge;3 signals within 15 minutes) and engages bounded suppression windows.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {bursts.length === 0 ? (
            <EmptyState
              icon={Flame}
              title="No signal bursts recorded"
              description="System signal rates are operating within baseline thresholds."
            />
          ) : (
            <div className="space-y-4">
              <div className="h-[210px] w-full">
                <ResponsiveContainer width="100%" height="100%" minWidth={220} minHeight={180}>
                  <BarChart data={burstChartData} margin={{ top: 8, right: 16, left: -16, bottom: 0 }}>
                    <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                    <XAxis
                      dataKey="name"
                      tick={{ fontSize: 10, fill: 'var(--muted-foreground)' }}
                      axisLine={false}
                      tickLine={false}
                    />
                    <YAxis
                      tick={{ fontSize: 10, fill: 'var(--muted-foreground)' }}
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
                    <Bar dataKey="baselineRate" name="Baseline (sig/min)" fill="var(--info)" radius={[4, 4, 0, 0]} />
                    <Bar dataKey="currentRate" name="Burst Rate (sig/min)" fill="var(--warning)" radius={[4, 4, 0, 0]} />
                  </BarChart>
                </ResponsiveContainer>
              </div>

              <div className="grid gap-3 md:grid-cols-2">
                {bursts.map((b) => (
                  <div key={b.burstId} className="rounded-lg border border-border bg-card p-3 text-xs">
                    <div className="flex items-start justify-between gap-2">
                      <div>
                        <div className="font-semibold text-foreground">
                          {b.sourceModule} / {b.eventType}
                        </div>
                        <div className="text-muted-foreground">
                          {b.burstStartTime} &rarr; {b.burstEndTime}
                        </div>
                      </div>
                      <Badge variant={incidentSeverityBadgeVariant(b.severity)}>{b.severity}</Badge>
                    </div>
                    <div className="mt-2 flex flex-wrap items-center gap-3 text-muted-foreground">
                      <span>Events: <strong className="text-foreground">{b.eventCount}</strong></span>
                      <span>Rate: <strong className="text-foreground">{b.currentRate.toFixed(2)}/m</strong> (base {b.baselineRate.toFixed(2)}/m)</span>
                      <span>Confidence: <strong className="text-foreground">{Math.round(b.confidenceScore * 100)}%</strong></span>
                    </div>
                    {b.rootCauseHint && (
                      <p className="mt-1.5 text-muted-foreground">{b.rootCauseHint}</p>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Suppression Windows */}
      <Card>
        <CardHeader>
          <div className="flex items-center gap-2">
            <BellOff className="h-4 w-4 text-info" />
            <CardTitle>Alert Suppression Windows ({suppressions.length})</CardTitle>
          </div>
          <CardDescription>
            Bounded 15-minute dampening windows preventing incident storms during burst recovery.
          </CardDescription>
        </CardHeader>
        <CardContent>
          {suppressions.length === 0 ? (
            <EmptyState
              icon={BellOff}
              title="No suppression windows"
              description="Active and historical noise-dampening windows appear here after signal bursts."
            />
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Source / Event</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Suppressed</TableHead>
                  <TableHead>Reason</TableHead>
                  <TableHead>Window</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {suppressions.map((sup) => (
                  <TableRow key={sup.suppressionId}>
                    <TableCell>
                      <div className="font-medium text-foreground">{sup.sourceModule}</div>
                      <div className="font-mono text-[11px] text-muted-foreground">{sup.eventType}</div>
                    </TableCell>
                    <TableCell>
                      <Badge variant={sup.active ? 'info' : 'secondary'}>
                        {sup.active ? 'ACTIVE' : 'EXPIRED'}
                      </Badge>
                    </TableCell>
                    <TableCell className="tabular-nums">{sup.suppressedEventCount}</TableCell>
                    <TableCell className="text-xs text-muted-foreground">{sup.reason || '—'}</TableCell>
                    <TableCell className="text-xs text-muted-foreground tabular-nums">
                      {sup.suppressionStart} &rarr; {sup.suppressionEnd}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
