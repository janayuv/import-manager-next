import * as React from 'react';
import { ChevronDown, ChevronRight, History, RefreshCw } from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { useDateFormat } from '@/contexts/ThemeContext';
import { maskAuditSnapshot } from '@/lib/audit-mask';
import { formatDateTimeIST } from '@/lib/format';
import { auditService, type AuditEntry } from '@/services/audit-service';

export function ActivityLogPage() {
  const dateFormat = useDateFormat();
  const [tableFilter, setTableFilter] = React.useState('');
  const [actionFilter, setActionFilter] = React.useState('ALL');
  const [entries, setEntries] = React.useState<AuditEntry[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [pageSize, setPageSize] = React.useState(5);
  const [currentPage, setCurrentPage] = React.useState(1);
  const [expandedRows, setExpandedRows] = React.useState<Record<number, boolean>>({});

  const formatJsonPretty = (raw: string): string => {
    if (!raw) return '-';
    try {
      return JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
      return raw;
    }
  };

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const action = actionFilter === 'ALL' ? '' : actionFilter;
      const rows = await auditService.queryAuditLogs(tableFilter.trim(), action, 100);
      setEntries(rows);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [tableFilter, actionFilter]);

  React.useEffect(() => {
    void load();
  }, [load]);

  React.useEffect(() => {
    setCurrentPage(1);
  }, [tableFilter, actionFilter, pageSize]);

  const totalPages = Math.max(1, Math.ceil(entries.length / pageSize));
  const safePage = Math.min(currentPage, totalPages);
  const pagedEntries = React.useMemo(() => {
    const start = (safePage - 1) * pageSize;
    return entries.slice(start, start + pageSize);
  }, [entries, safePage, pageSize]);

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">Database Audit Trail</h1>
          <p className="text-sm text-muted-foreground">
            Immutable table mutation history with sensitive credential/key redaction.
          </p>
        </div>
        <Button variant="outline" onClick={() => void load()} disabled={loading}>
          <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
          Refresh
        </Button>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-base">
            <History className="h-4 w-4 text-primary" />
            Filter Audit Entries
          </CardTitle>
          <CardDescription>Filter by table name or SQL mutation action.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-wrap items-end gap-3">
            <div className="w-60 space-y-1">
              <Label htmlFor="audit-table">Table Name</Label>
              <Input
                id="audit-table"
                placeholder="e.g. suppliers, user_roles"
                value={tableFilter}
                onChange={(e) => setTableFilter(e.target.value)}
              />
            </div>
            <div className="w-44 space-y-1">
              <Label>Action</Label>
              <Select value={actionFilter} onValueChange={setActionFilter}>
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="ALL">All Actions</SelectItem>
                  <SelectItem value="INSERT">INSERT</SelectItem>
                  <SelectItem value="UPDATE">UPDATE</SelectItem>
                  <SelectItem value="DELETE">DELETE</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <Button onClick={() => void load()}>Apply Filter</Button>
          </div>

          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Timestamp</TableHead>
                <TableHead>Table</TableHead>
                <TableHead>Row ID</TableHead>
                <TableHead>Action</TableHead>
                <TableHead>User</TableHead>
                <TableHead>After Snapshot</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {entries.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-center text-muted-foreground">
                    No matching audit records found.
                  </TableCell>
                </TableRow>
              ) : (
                pagedEntries.map((entry) => {
                  const rawSnapshot = entry.afterJson || entry.beforeJson || '-';
                  const snapshot = maskAuditSnapshot(rawSnapshot, {
                    tableName: entry.tableName,
                    rowId: entry.rowId,
                  });
                  const isExpanded = Boolean(expandedRows[entry.id]);
                  return (
                    <React.Fragment key={entry.id}>
                      <TableRow>
                        <TableCell className="font-mono text-xs whitespace-nowrap">
                          {formatDateTimeIST(entry.createdAt, dateFormat)}
                        </TableCell>
                        <TableCell className="font-mono text-xs">{entry.tableName}</TableCell>
                        <TableCell className="font-mono text-xs">{entry.rowId}</TableCell>
                        <TableCell>
                          <Badge variant="outline">{entry.action}</Badge>
                        </TableCell>
                        <TableCell>{entry.userId}</TableCell>
                        <TableCell className="max-w-xs font-mono text-xs text-muted-foreground">
                          <button
                            type="button"
                            onClick={() =>
                              setExpandedRows((prev) => ({ ...prev, [entry.id]: !prev[entry.id] }))
                            }
                            title={snapshot}
                            aria-expanded={isExpanded}
                            className="flex w-full items-center gap-1 text-left hover:text-foreground cursor-pointer"
                          >
                            {isExpanded ? (
                              <ChevronDown className="h-3.5 w-3.5 shrink-0" />
                            ) : (
                              <ChevronRight className="h-3.5 w-3.5 shrink-0" />
                            )}
                            <span className="truncate">{snapshot}</span>
                          </button>
                        </TableCell>
                      </TableRow>
                      {isExpanded && (
                        <TableRow className="bg-muted/30">
                          <TableCell colSpan={6} className="p-3">
                            <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all rounded border border-border bg-card p-2.5 font-mono text-xs text-foreground">
                              {formatJsonPretty(snapshot)}
                            </pre>
                          </TableCell>
                        </TableRow>
                      )}
                    </React.Fragment>
                  );
                })
              )}
            </TableBody>
          </Table>

          {/* Pagination Controls */}
          <div className="flex flex-col sm:flex-row items-center justify-between gap-3 text-xs text-muted-foreground pt-4 border-t">
            <div className="flex items-center gap-2">
              <span>Rows per page:</span>
              <Select
                value={String(pageSize)}
                onValueChange={(val) => {
                  setPageSize(Number(val));
                  setCurrentPage(1);
                }}
              >
                <SelectTrigger className="h-8 w-[72px] text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="5">5</SelectItem>
                  <SelectItem value="10">10</SelectItem>
                  <SelectItem value="20">20</SelectItem>
                  <SelectItem value="50">50</SelectItem>
                  <SelectItem value="100">100</SelectItem>
                </SelectContent>
              </Select>
              <span>
                Showing {entries.length === 0 ? 0 : (safePage - 1) * pageSize + 1} to{' '}
                {Math.min(safePage * pageSize, entries.length)} of {entries.length} entries
              </span>
            </div>
            <div className="flex items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={safePage <= 1}
                onClick={() => setCurrentPage((p) => Math.max(1, p - 1))}
              >
                Previous
              </Button>
              <span className="text-xs font-medium">
                Page {safePage} of {totalPages}
              </span>
              <Button
                variant="outline"
                size="sm"
                disabled={safePage >= totalPages}
                onClick={() => setCurrentPage((p) => Math.min(totalPages, p + 1))}
              >
                Next
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
