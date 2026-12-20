import { Link, useNavigate } from 'react-router-dom';
import {
  AlertTriangle,
  ArrowRight,
  Bot,
  Command,
  FileCheck2,
  History,
  PackageSearch,
  Receipt,
  Ship,
  Wand2,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { useDateFormat } from '@/contexts/ThemeContext';
import { emitAppAction } from '@/lib/app-events';
import { formatDateTimeIST } from '@/lib/format';
import type { DashboardOverview } from '@/services/dashboard-settings-service';
import { formatAuditTableLabel, resolveAlertTarget } from './dashboard-utils';

interface CommunicationHubRowProps {
  overview: DashboardOverview;
  canViewAudit: boolean;
  canOpsCenter: boolean;
  canWrite?: boolean;
  scanningExceptions: boolean;
  onScanExceptions: () => void;
}

export function CommunicationHubRow({
  overview,
  canViewAudit,
  canOpsCenter,
  canWrite = true,
  scanningExceptions,
  onScanExceptions,
}: CommunicationHubRowProps) {
  const navigate = useNavigate();
  const dateFormat = useDateFormat();
  const recentFive = overview.recentActivity.slice(0, 5);

  return (
    <div className="space-y-4">
      <div className="grid gap-4 lg:grid-cols-3">
        {/* Alerts & Exceptions Communication Card */}
        <Card className="border-border bg-card shadow-sm">
          <CardHeader className="flex flex-row items-start justify-between pb-3">
            <div>
              <div className="flex items-center gap-2">
                <AlertTriangle className="h-4 w-4 text-warning" strokeWidth={ICON_STROKE_WIDTH} />
                <CardTitle className="text-base">Alerts &amp; Exceptions</CardTitle>
              </div>
              <CardDescription className="mt-0.5">
                Real-time operational flags across ERP modules
              </CardDescription>
            </div>
            {canOpsCenter && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 px-2 text-xs"
                disabled={scanningExceptions}
                onClick={onScanExceptions}
              >
                <Bot className="mr-1 h-3.5 w-3.5" />
                {scanningExceptions ? 'Scanning...' : 'Scan'}
              </Button>
            )}
          </CardHeader>

          <CardContent>
            {overview.alerts.length === 0 ? (
              <div className="rounded-lg border border-dashed border-border bg-surface-elevated/30 px-4 py-6 text-center text-xs text-muted-foreground">
                No active exceptions or overdue alerts detected.
              </div>
            ) : (
              <div className="space-y-2">
                {overview.alerts.map((al) => (
                  <Link
                    key={al.kind}
                    to={resolveAlertTarget(al.navigationTarget)}
                    className="group flex items-center justify-between gap-2 rounded-lg border border-border bg-surface-elevated/40 px-3 py-2 text-xs transition-colors hover:border-primary/40 hover:bg-accent"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <Badge variant={al.severity === 'critical' ? 'destructive' : 'warning'}>
                        {al.count}
                      </Badge>
                      <span className="truncate font-medium text-foreground">{al.title}</span>
                    </div>
                    <ArrowRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                  </Link>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        {/* Recent ERP Activity Table (preserves 5-row contract & tableName (rowId)) */}
        <Card className="border-border bg-card shadow-sm lg:col-span-2">
          <CardHeader className="flex flex-row items-center justify-between pb-2">
            <div>
              <div className="flex items-center gap-2">
                <History className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
                <CardTitle className="text-base">Recent ERP Activity</CardTitle>
              </div>
              <CardDescription className="mt-0.5">
                Latest encrypted audit log mutations across tables
              </CardDescription>
            </div>
            {canViewAudit && (
              <Link
                to="/admin/activity-log"
                className="text-xs font-medium text-primary underline-offset-4 hover:underline"
              >
                View all
              </Link>
            )}
          </CardHeader>
          <CardContent>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Action</TableHead>
                  <TableHead>Table / Record</TableHead>
                  <TableHead>User</TableHead>
                  <TableHead>Timestamp</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {recentFive.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={4} className="py-6 text-center text-muted-foreground">
                      No recent audit activity.
                    </TableCell>
                  </TableRow>
                ) : (
                  recentFive.map((act) => (
                    <TableRow key={act.id}>
                      <TableCell>
                        <Badge
                          variant={
                            act.action === 'DELETE'
                              ? 'destructive'
                              : act.action === 'INSERT'
                              ? 'success'
                              : 'outline'
                          }
                        >
                          {act.action}
                        </Badge>
                      </TableCell>
                      <TableCell className="text-xs">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Badge variant="secondary" className="text-[10px]">
                            {formatAuditTableLabel(act.tableName)}
                          </Badge>
                          <span className="font-mono text-[11px] text-muted-foreground">
                            {act.tableName} ({act.rowId})
                          </span>
                        </div>
                      </TableCell>
                      <TableCell className="text-xs">{act.userId}</TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground whitespace-nowrap">
                        {formatDateTimeIST(act.createdAt, dateFormat)}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
      </div>

      {/* Quick Command Dock: App-wide Navigation & Interactive Tool Launchers */}
      <Card className="border-border bg-surface-elevated/45 shadow-xs">
        <CardContent className="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="space-y-0.5">
            <div className="ui-overline">Workspace Quick Launch</div>
            <p className="text-xs text-muted-foreground">
              Jump directly into core import workflows or launch interactive customs tools.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 bg-card text-xs"
              onClick={() => navigate('/shipment-wizard')}
            >
              <Ship className="h-3.5 w-3.5 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              Shipment Wizard
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 bg-card text-xs"
              onClick={() => navigate('/invoice-wizard')}
            >
              <Wand2 className="h-3.5 w-3.5 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              Invoice Wizard
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 bg-card text-xs"
              onClick={() => navigate(canWrite ? '/boe-entry' : '/boe')}
            >
              <FileCheck2 className="h-3.5 w-3.5 text-success" strokeWidth={ICON_STROKE_WIDTH} />
              {canWrite ? 'BOE Entry' : 'BOE Registry'}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 bg-card text-xs"
              onClick={() => navigate('/expenses')}
            >
              <Receipt className="h-3.5 w-3.5 text-warning" strokeWidth={ICON_STROKE_WIDTH} />
              Expenses
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 bg-card text-xs"
              onClick={() => navigate('/reports/landed-cost')}
            >
              <PackageSearch className="h-3.5 w-3.5 text-info" strokeWidth={ICON_STROKE_WIDTH} />
              Landed Cost
            </Button>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              className="h-8 gap-1.5 text-xs"
              onClick={() => emitAppAction({ type: 'open-command-palette' })}
            >
              <Command className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
              Commands (Ctrl+K)
            </Button>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
