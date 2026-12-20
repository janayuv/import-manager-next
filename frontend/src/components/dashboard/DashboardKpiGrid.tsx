import { useNavigate } from 'react-router-dom';
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  FileCheck2,
  Landmark,
  Package,
  Send,
  Ship,
  Users,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { formatCurrencyAmount } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { DashboardOverview } from '@/services/dashboard-settings-service';
import type { DashboardDerivedMetrics } from './dashboard-utils';

interface DashboardKpiGridProps {
  overview: DashboardOverview;
  derived: DashboardDerivedMetrics;
  canWrite?: boolean;
  canSystemHealth?: boolean;
  tallyPendingCount?: number;
  gmailPendingCount?: number;
}

export function DashboardKpiGrid({
  overview,
  derived,
  canWrite = true,
  canSystemHealth = false,
  tallyPendingCount = 0,
  gmailPendingCount = 0,
}: DashboardKpiGridProps) {
  const navigate = useNavigate();
  const k = overview.kpis;
  const missingDocsTotal = k.shipmentsMissingBoe + k.shipmentsMissingExpense;

  return (
    <div className="ui-grid-cards">
      {/* 1. Suppliers */}
      <button
        type="button"
        onClick={() => navigate('/suppliers')}
        className="group block w-full text-left cursor-pointer rounded-lg focus-visible:outline-none"
      >
        <Card className="h-full transition-all hover:border-primary/40 hover:shadow-md">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">Suppliers (Active / Total)</CardDescription>
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Users className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex items-baseline justify-between gap-2">
              <div className="ui-kpi-value">
                {k.activeSuppliers} / {k.totalSuppliers}
              </div>
              <ArrowUpRight className="h-3.5 w-3.5 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className="h-full rounded-full bg-primary transition-all"
                style={{ width: `${Math.min(100, derived.supplierActivePct)}%` }}
              />
            </div>
            <p className="text-xs text-muted-foreground tabular-nums">
              {k.totalInvoices} commercial invoices · {derived.supplierActivePct.toFixed(0)}% active
            </p>
          </CardContent>
        </Card>
      </button>

      {/* 2. Shipments */}
      <button
        type="button"
        onClick={() => navigate('/shipments')}
        className="group block w-full text-left cursor-pointer rounded-lg focus-visible:outline-none"
      >
        <Card className="h-full transition-all hover:border-primary/40 hover:shadow-md">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">Shipments Pipeline</CardDescription>
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-info-subtle text-info">
              <Ship className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex items-baseline justify-between gap-2">
              <div className="ui-kpi-value">{k.totalShipments}</div>
              {k.overdueEtaCount > 0 ? (
                <Badge variant="destructive" className="text-[10px]">
                  {k.overdueEtaCount} overdue ETA
                </Badge>
              ) : (
                <Badge variant="success" className="text-[10px]">
                  On Track
                </Badge>
              )}
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className="h-full rounded-full bg-info transition-all"
                style={{ width: `${Math.min(100, derived.shipmentCompletionPct)}%` }}
              />
            </div>
            <p className="text-xs text-muted-foreground tabular-nums">
              {k.pendingShipments} pending · {k.completedShipments} completed · {k.overdueEtaCount} overdue ETA
            </p>
          </CardContent>
        </Card>
      </button>

      {/* 3. BOE Reconciliation */}
      <button
        type="button"
        onClick={() => navigate('/boe')}
        className="group block w-full text-left cursor-pointer rounded-lg focus-visible:outline-none"
      >
        <Card className="h-full transition-all hover:border-primary/40 hover:shadow-md">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">BOE Reconciliation</CardDescription>
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-success-subtle text-success">
              <FileCheck2 className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex items-baseline justify-between gap-2">
              <div className="ui-kpi-value">{k.reconciledBoes} Reconciled</div>
              <span className="font-mono text-xs font-medium text-muted-foreground tabular-nums">
                {derived.boeCompletionPct.toFixed(0)}%
              </span>
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
              <div
                className="h-full rounded-full bg-success transition-all"
                style={{ width: `${Math.min(100, derived.boeCompletionPct)}%` }}
              />
            </div>
            <p className="text-xs text-muted-foreground tabular-nums">
              {k.pendingBoes} pending BOEs · {k.shipmentsMissingBoe} missing calc
            </p>
          </CardContent>
        </Card>
      </button>

      {/* 4. Import Value & Customs Duty */}
      <button
        type="button"
        onClick={() => navigate('/reports/landed-cost')}
        className="group block w-full text-left cursor-pointer rounded-lg focus-visible:outline-none"
      >
        <Card className="h-full transition-all hover:border-primary/40 hover:shadow-md">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">Import Value &amp; Duty</CardDescription>
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Landmark className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex items-baseline justify-between gap-2">
              <div className="text-xl font-bold tracking-tight text-foreground tabular-nums sm:text-2xl">
                {formatCurrencyAmount(k.totalImportValueInr, 'INR', {
                  minimumFractionDigits: 0,
                  maximumFractionDigits: 0,
                })}
              </div>
            </div>
            <div className="flex items-center justify-between text-xs text-muted-foreground tabular-nums">
              <span>
                Customs Duty:{' '}
                {formatCurrencyAmount(k.totalCustomsDutyInr, 'INR', {
                  minimumFractionDigits: 0,
                  maximumFractionDigits: 0,
                })}
              </span>
              <Badge variant="outline" className="text-[10px] tabular-nums">
                {derived.effectiveDutyRatePct.toFixed(1)}%
              </Badge>
            </div>
          </CardContent>
        </Card>
      </button>

      {/* 5. Import Expenses */}
      <button
        type="button"
        onClick={() => navigate('/expense-reports')}
        className="group block w-full text-left cursor-pointer rounded-lg focus-visible:outline-none"
      >
        <Card className="h-full transition-all hover:border-primary/40 hover:shadow-md">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">Import Expenses (Basic / Gross)</CardDescription>
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-warning-subtle text-warning">
              <Package className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-1.5">
            <div className="text-xl font-bold tracking-tight text-foreground tabular-nums">
              {formatCurrencyAmount(k.totalBasicExpensesInr, 'INR', {
                minimumFractionDigits: 0,
                maximumFractionDigits: 0,
              })}
            </div>
            <p className="text-xs text-muted-foreground tabular-nums">
              Gross (incl. GST):{' '}
              {formatCurrencyAmount(k.totalGrossExpensesInr, 'INR', {
                minimumFractionDigits: 0,
                maximumFractionDigits: 0,
              })}
            </p>
            <p className="text-[11px] font-medium text-muted-foreground tabular-nums">
              GST Input Pool:{' '}
              {formatCurrencyAmount(derived.expenseGstInr, 'INR', {
                minimumFractionDigits: 0,
                maximumFractionDigits: 0,
              })}{' '}
              ·{' '}
              {derived.expenseToImportPct.toFixed(1)}% of AV
            </p>
          </CardContent>
        </Card>
      </button>

      {/* 6. Tally & Email AI Queue */}
      <button
        type="button"
        onClick={() => navigate('/tally-push')}
        className="group block w-full text-left cursor-pointer rounded-lg focus-visible:outline-none"
      >
        <Card className="h-full transition-all hover:border-primary/40 hover:shadow-md">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">Tally &amp; Email AI Queue</CardDescription>
            <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Send className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex items-baseline justify-between gap-2">
              <div className="ui-kpi-value">{tallyPendingCount + gmailPendingCount}</div>
              <Badge
                variant={tallyPendingCount + gmailPendingCount > 0 ? 'info' : 'success'}
                className="text-[10px]"
              >
                {tallyPendingCount + gmailPendingCount > 0 ? 'Pending' : 'Clear'}
              </Badge>
            </div>
            <p className="text-xs text-muted-foreground tabular-nums">
              {tallyPendingCount} Tally push · {gmailPendingCount} AI emails
            </p>
          </CardContent>
        </Card>
      </button>

      {/* 7. Missing Documentation */}
      <button
        type="button"
        onClick={() =>
          navigate(k.shipmentsMissingBoe > 0 ? (canWrite ? '/boe-entry' : '/boe') : '/expenses')
        }
        className="group block w-full text-left cursor-pointer rounded-lg focus-visible:outline-none"
      >
        <Card
          className={cn(
            'h-full transition-all hover:border-primary/40 hover:shadow-md',
            missingDocsTotal > 0 && 'border-warning-border/80',
          )}
        >
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">Missing Documentation</CardDescription>
            <div
              className={cn(
                'flex h-8 w-8 items-center justify-center rounded-lg',
                missingDocsTotal > 0
                  ? 'bg-warning-subtle text-warning'
                  : 'bg-success-subtle text-success',
              )}
            >
              <AlertTriangle className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex items-baseline justify-between gap-2">
              <div className="ui-kpi-value">{missingDocsTotal}</div>
              <Badge variant={missingDocsTotal > 0 ? 'warning' : 'success'} className="text-[10px]">
                {missingDocsTotal > 0 ? 'Needs Filing' : 'Complete'}
              </Badge>
            </div>
            <p className="text-xs text-muted-foreground tabular-nums">
              {k.shipmentsMissingBoe} no BOE · {k.shipmentsMissingExpense} no Expenses
            </p>
          </CardContent>
        </Card>
      </button>

      {/* 8. Active System Incidents */}
      <button
        type="button"
        onClick={() => {
          if (canSystemHealth) navigate('/admin/system-health');
        }}
        disabled={!canSystemHealth}
        className={cn(
          'group block w-full text-left rounded-lg focus-visible:outline-none',
          canSystemHealth ? 'cursor-pointer' : 'cursor-default',
        )}
      >
        <Card className="h-full transition-all hover:border-primary/40 hover:shadow-md">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <CardDescription className="font-medium">Active System Incidents</CardDescription>
            <div
              className={cn(
                'flex h-8 w-8 items-center justify-center rounded-lg',
                k.openIncidentCount > 0
                  ? 'bg-destructive-subtle text-destructive'
                  : 'bg-muted text-muted-foreground',
              )}
            >
              <Activity className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </div>
          </CardHeader>
          <CardContent className="space-y-2">
            <div className="flex items-baseline justify-between gap-2">
              <div className="ui-kpi-value">{k.openIncidentCount}</div>
              <Badge variant={k.openIncidentCount > 0 ? 'destructive' : 'success'} className="text-[10px]">
                {k.openIncidentCount > 0 ? 'Investigating' : 'Nominal'}
              </Badge>
            </div>
            <p className="text-xs text-muted-foreground">Monitored runtime &amp; job alerts</p>
          </CardContent>
        </Card>
      </button>
    </div>
  );
}
