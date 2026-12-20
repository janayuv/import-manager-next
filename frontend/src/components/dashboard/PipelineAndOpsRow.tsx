import { Link } from 'react-router-dom';
import {
  Award,
  BadgePercent,
  Compass,
  DatabaseBackup,
  HardDrive,
  RefreshCw,
  Ship,
  Smartphone,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { useDateFormat } from '@/contexts/ThemeContext';
import { formatDateTimeIST } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { DashboardOverview } from '@/services/dashboard-settings-service';
import type { BackupHealthStatus } from '@/services/data-ops-service';
import type { SystemHealthSummary } from '@/services/health-service';
import type { TransitShipmentReport } from '@/services/shipment-invoice-service';
import type { CEPASavingsReport } from '@/types/cepa';
import { formatCompactINR, type DashboardDerivedMetrics } from './dashboard-utils';

interface PipelineAndOpsRowProps {
  overview: DashboardOverview;
  derived: DashboardDerivedMetrics;
  backupHealth: BackupHealthStatus | null;
  transitReport: TransitShipmentReport | null;
  cepaReport: CEPASavingsReport | null;
  systemHealth: SystemHealthSummary | null;
  canBackup: boolean;
  runningBackup: boolean;
  onRunBackup: () => void;
}

export function PipelineAndOpsRow({
  overview,
  derived,
  backupHealth,
  transitReport,
  cepaReport,
  systemHealth,
  canBackup,
  runningBackup,
  onRunBackup,
}: PipelineAndOpsRowProps) {
  const dateFormat = useDateFormat();
  const totalStatusCount = overview.statusBreakdown.reduce((acc, s) => acc + s.count, 0);
  const transitSummary = transitReport?.summary;

  return (
    <div className="grid gap-4 lg:grid-cols-3">
      {/* 1. Shipment Statuses & Live Transit Pulse */}
      <Card className="border-border bg-card shadow-sm">
        <CardHeader className="flex flex-row items-start justify-between pb-3">
          <div>
            <div className="flex items-center gap-2">
              <Ship className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              <CardTitle className="text-base">Shipment Statuses</CardTitle>
            </div>
            <CardDescription className="mt-0.5">Lifecycle stages &amp; transit velocity</CardDescription>
          </div>
          <Button size="sm" variant="ghost" className="h-7 px-2 text-xs" asChild>
            <Link to="/transit-shipments">
              <Compass className="mr-1 h-3.5 w-3.5" />
              Tracker
            </Link>
          </Button>
        </CardHeader>

        <CardContent className="space-y-4">
          {overview.statusBreakdown.length === 0 ? (
            <p className="text-sm text-muted-foreground">No shipments recorded.</p>
          ) : (
            <div className="space-y-2.5">
              {overview.statusBreakdown.map((st) => {
                const pct = totalStatusCount > 0 ? (st.count / totalStatusCount) * 100 : 0;
                return (
                  <div key={st.status} className="space-y-1">
                    <div className="flex items-center justify-between text-xs">
                      <span className="font-mono uppercase text-foreground">{st.status}</span>
                      <span className="font-mono text-muted-foreground tabular-nums">
                        {st.count} ({pct.toFixed(0)}%)
                      </span>
                    </div>
                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                      <div
                        className="h-full rounded-full bg-primary/80 transition-all"
                        style={{ width: `${Math.min(100, pct)}%` }}
                      />
                    </div>
                  </div>
                );
              })}
            </div>
          )}

          {transitSummary && transitSummary.totalShipments > 0 && (
            <div className="grid grid-cols-3 gap-2 rounded-lg border border-border/70 bg-surface-elevated/50 p-2.5 text-center">
              <div>
                <div className="text-[10px] uppercase text-muted-foreground">In Transit</div>
                <div className="font-mono text-sm font-bold text-info tabular-nums">
                  {transitSummary.inTransit}
                </div>
              </div>
              <div>
                <div className="text-[10px] uppercase text-muted-foreground">Delayed</div>
                <div
                  className={cn(
                    'font-mono text-sm font-bold tabular-nums',
                    transitSummary.delayed > 0 ? 'text-destructive' : 'text-success',
                  )}
                >
                  {transitSummary.delayed}
                </div>
              </div>
              <div>
                <div className="text-[10px] uppercase text-muted-foreground">Avg Transit</div>
                <div className="font-mono text-sm font-bold text-foreground tabular-nums">
                  {transitSummary.averagePlannedTransit > 0
                    ? `${Math.round(transitSummary.averagePlannedTransit)}d`
                    : '—'}
                </div>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* 2. RoDTEP Credits & CEPA FTA Savings Intelligence */}
      <Card className="border-border bg-card shadow-sm">
        <CardHeader className="pb-3">
          <div className="flex items-center gap-2">
            <BadgePercent className="h-4 w-4 text-success" strokeWidth={ICON_STROKE_WIDTH} />
            <CardTitle className="text-base">Duty Credits &amp; FTA Savings</CardTitle>
          </div>
          <CardDescription>RoDTEP e-scrip pool &amp; CEPA preferential benefit posture</CardDescription>
        </CardHeader>

        <CardContent className="space-y-3">
          <div className="rounded-lg border border-border/80 bg-surface-elevated/50 p-3">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
                <Award className="h-3.5 w-3.5 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
                RoDTEP Available Pool
              </div>
              <Link to="/rodtep" className="text-[11px] font-medium text-primary hover:underline">
                Open Scrips
              </Link>
            </div>
            <div className="mt-1.5 flex items-baseline justify-between gap-2">
              <span className="text-lg font-bold text-foreground tabular-nums">
                {formatCompactINR(derived.rodtepAvailableInr)}
              </span>
              <span className="text-[11px] text-muted-foreground tabular-nums">
                {derived.rodtepActiveCount} active scrip{derived.rodtepActiveCount === 1 ? '' : 's'}
                {derived.rodtepExpiringSoonCount > 0 && (
                  <span className="ml-1 font-medium text-warning">
                    · {derived.rodtepExpiringSoonCount} expiring
                  </span>
                )}
              </span>
            </div>
          </div>

          <div className="rounded-lg border border-border/80 bg-surface-elevated/50 p-3">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-1.5 text-xs font-medium text-foreground">
                <BadgePercent className="h-3.5 w-3.5 text-success" strokeWidth={ICON_STROKE_WIDTH} />
                CEPA Duty Savings
              </div>
              <Link to="/cepa-savings" className="text-[11px] font-medium text-primary hover:underline">
                Audit FTA
              </Link>
            </div>
            {cepaReport?.kpis ? (
              <div className="mt-1.5 flex items-baseline justify-between gap-2">
                <span className="text-lg font-bold text-success tabular-nums">
                  {formatCompactINR(cepaReport.kpis.totalSavings)}
                </span>
                <span className="text-[11px] text-muted-foreground tabular-nums">
                  {cepaReport.kpis.totalCepaBoes} BOEs · {cepaReport.kpis.cooCompliancePercent.toFixed(0)}% COO
                </span>
              </div>
            ) : (
              <p className="mt-1.5 text-xs text-muted-foreground">
                Track preferential BCD &amp; SWS savings and Certificate of Origin compliance.
              </p>
            )}
          </div>
        </CardContent>
      </Card>

      {/* 3. Backup Reliability & Infrastructure Posture */}
      <Card className="border-border bg-card shadow-sm">
        <CardHeader className="flex flex-row items-start justify-between pb-3">
          <div>
            <div className="flex items-center gap-2">
              <DatabaseBackup className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              <CardTitle className="text-base">Vault &amp; Resilience</CardTitle>
            </div>
            <CardDescription className="mt-0.5">
              SQLCipher disaster recovery &amp; sync status
            </CardDescription>
          </div>
          {backupHealth && (
            <Badge
              variant={
                backupHealth.status === 'HEALTHY'
                  ? 'success'
                  : backupHealth.status === 'WARNING'
                  ? 'warning'
                  : 'destructive'
              }
              className="text-[10px] uppercase"
            >
              {backupHealth.status} BACKUPS
            </Badge>
          )}
        </CardHeader>

        <CardContent className="space-y-3">
          {backupHealth ? (
            <div className="space-y-2 rounded-lg border border-border/80 bg-surface-elevated/50 p-3 text-xs">
              <p className="font-medium text-foreground">{backupHealth.message}</p>
              <div className="flex items-center justify-between text-muted-foreground tabular-nums">
                <span>Verified Restore Points</span>
                <span className="font-mono font-semibold text-foreground">
                  {backupHealth.verifiedBackups} / {backupHealth.totalBackups}
                </span>
              </div>
              <div className="flex items-center justify-between text-muted-foreground">
                <span>Latest Verified</span>
                <span className="font-mono text-foreground whitespace-nowrap">
                  {backupHealth.lastBackupTime
                    ? formatDateTimeIST(backupHealth.lastBackupTime, dateFormat)
                    : 'None recorded'}
                </span>
              </div>
            </div>
          ) : (
            <div className="rounded-lg border border-border/80 bg-surface-elevated/50 p-3 text-xs text-muted-foreground">
              SQLCipher AES-256 encryption active. Open Backups Console to manage `.imbk2` restore points.
            </div>
          )}

          {systemHealth && (
            <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
              <Badge variant={systemHealth.googleDriveConnected ? 'success' : 'outline'} className="gap-1 text-[10px]">
                <HardDrive className="h-3 w-3" />
                {systemHealth.googleDriveConnected ? 'Drive Synced' : 'Drive Offline'}
              </Badge>
              <Badge variant={systemHealth.mobileSyncRunning ? 'info' : 'outline'} className="gap-1 text-[10px]">
                <Smartphone className="h-3 w-3" />
                {systemHealth.mobileSyncRunning
                  ? `LAN Sync (${systemHealth.mobileConnectedDevices})`
                  : 'LAN Sync Off'}
              </Badge>
            </div>
          )}

          {canBackup && (
            <div className="flex flex-wrap items-center gap-2 pt-1">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 flex-1 gap-1.5 text-xs"
                disabled={runningBackup}
                onClick={onRunBackup}
              >
                <RefreshCw className={cn('h-3 w-3', runningBackup && 'animate-spin')} />
                {runningBackup ? 'Creating Backup...' : 'Run Verified Backup'}
              </Button>
              <Button size="sm" variant="outline" className="h-7 flex-1 text-xs" asChild>
                <Link to="/database">Backups Console</Link>
              </Button>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
