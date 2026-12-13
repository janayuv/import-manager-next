import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  ArchiveRestore,
  CheckCircle2,
  Clock,
  Copy,
  Database,
  Download,
  Eye,
  GitBranch,
  History,
  Layers,
  Loader2,
  RefreshCw,
  RotateCcw,
  Search,
  Settings2,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  User,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { PageHeader } from '@/components/ui/page-header';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { EmptyState, ErrorState, StatusBanner } from '@/components/ui/state-view';
import { Switch } from '@/components/ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useOptionalAuth } from '@/contexts/AuthContext';
import { useDebounce } from '@/hooks/useDebounce';
import { cn } from '@/lib/utils';
import {
  recycleBinService,
  type DependencyCount,
  type MissingParentGroup,
  type RecycleBinAuditEntry,
  type RecycleBinBatchResult,
  type RecycleBinConflict,
  type RecycleBinInspectResult,
  type RecycleBinItemRef,
  type RecycleBinListResponse,
  type RecycleBinOverview,
  type RecycleBinRecord,
} from '@/services/data-ops-service';

const DEFAULT_PAGE_SIZE = 50;

const TABLE_LABELS: Record<string, { label: string; group: string }> = {
  suppliers: { label: 'Suppliers', group: 'Master Data' },
  items: { label: 'Item Master', group: 'Master Data' },
  shipments: { label: 'Shipments', group: 'Logistics' },
  invoices: { label: 'Commercial Invoices', group: 'Logistics' },
  invoice_line_items: { label: 'Invoice Line Items', group: 'Logistics' },
  boe_details: { label: 'BOE Details', group: 'Customs' },
  boe_calculations: { label: 'BOE Calculations', group: 'Customs' },
  service_providers: { label: 'Service Providers', group: 'Expenses' },
  expense_types: { label: 'Expense Types', group: 'Expenses' },
  expense_invoices: { label: 'Expense Invoices', group: 'Expenses' },
  expenses: { label: 'Expense Line Items', group: 'Expenses' },
};

function getTableDisplayName(tableName: string): string {
  return TABLE_LABELS[tableName]?.label ?? tableName;
}

function makeSelectionKey(tableName: string, recordId: string): string {
  return `${tableName}::${recordId}`;
}

function parseSelectionKey(key: string): RecycleBinItemRef {
  const idx = key.indexOf('::');
  if (idx < 0) return { tableName: '', recordId: key };
  return { tableName: key.slice(0, idx), recordId: key.slice(idx + 2) };
}

function formatDateTime(raw?: string): string {
  if (!raw) return '—';
  const normalized = raw.includes('T') ? raw : `${raw.replace(' ', 'T')}Z`;
  const d = new Date(normalized);
  if (Number.isNaN(d.getTime())) return raw;
  return d.toLocaleString();
}

function escapeCsvCell(value: string | number | boolean | null | undefined): string {
  const raw = value == null ? '' : String(value);
  const safe = /^[=+\-@\t\r]/.test(raw) ? `'${raw}` : raw;
  return `"${safe.replace(/"/g, '""')}"`;
}

interface BlockerState {
  type: 'missing_parent' | 'DEPENDENCY' | 'unique_conflict';
  tableName: string;
  recordIds: string[];
  message: string;
  missingParents?: MissingParentGroup[];
  dependencies?: DependencyCount[];
  conflicts?: RecycleBinConflict[];
}

interface PurgeDialogState {
  mode: 'single' | 'batch' | 'expired';
  items: RecycleBinItemRef[];
  title: string;
  description: string;
  cascadeAvailable?: boolean;
  cascadeChildren: boolean;
}

export function RecycleBinPage() {
  const auth = useOptionalAuth();
  const canRestore = auth ? auth.hasPermission('recycle_bin.restore') : true;
  const canPurge = auth ? auth.hasPermission('recycle_bin.purge') : true;

  const [activeTab, setActiveTab] = useState<'records' | 'history'>('records');
  const [tables, setTables] = useState<string[]>([]);
  const [selectedTable, setSelectedTable] = useState<string>('all');
  const [searchInput, setSearchInput] = useState<string>('');
  const debouncedSearch = useDebounce(searchInput);
  const [deletedByFilter, setDeletedByFilter] = useState<string>('all');
  const [ageFilter, setAgeFilter] = useState<string>('all');
  const [sortBy, setSortBy] = useState<string>('deleted_at_desc');
  const [page, setPage] = useState<number>(1);
  const [pageSize, setPageSize] = useState<number>(DEFAULT_PAGE_SIZE);

  const [data, setData] = useState<RecycleBinListResponse | null>(null);
  const [overview, setOverview] = useState<RecycleBinOverview | null>(null);
  const [history, setHistory] = useState<RecycleBinAuditEntry[]>([]);
  const [historyLoading, setHistoryLoading] = useState<boolean>(false);

  const [selectedKeys, setSelectedKeys] = useState<string[]>([]);
  const [loading, setLoading] = useState<boolean>(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [working, setWorking] = useState<boolean>(false);

  const [blocker, setBlocker] = useState<BlockerState | null>(null);
  const [batchResult, setBatchResult] = useState<RecycleBinBatchResult | null>(null);

  // Record Inspector state
  const [inspectTarget, setInspectTarget] = useState<RecycleBinItemRef | null>(null);
  const [inspectData, setInspectData] = useState<RecycleBinInspectResult | null>(null);
  const [inspectLoading, setInspectLoading] = useState<boolean>(false);

  // Purge Confirmation Dialog state
  const [purgeDialog, setPurgeDialog] = useState<PurgeDialogState | null>(null);

  // Retention Policy Dialog state
  const [policyOpen, setPolicyOpen] = useState<boolean>(false);
  const [retentionDaysInput, setRetentionDaysInput] = useState<string>('30');
  const [autoPurgeInput, setAutoPurgeInput] = useState<boolean>(false);
  const [savingPolicy, setSavingPolicy] = useState<boolean>(false);

  const loadWorkspace = useCallback(
    async (opts?: {
      table?: string;
      search?: string;
      deletedBy?: string;
      age?: string;
      sort?: string;
      pg?: number;
      size?: number;
    }) => {
      const tbl = opts?.table ?? selectedTable;
      const q = opts?.search ?? debouncedSearch;
      const actor = opts?.deletedBy ?? deletedByFilter;
      const age = opts?.age ?? ageFilter;
      const sort = opts?.sort ?? sortBy;
      const pg = opts?.pg ?? page;
      const sz = opts?.size ?? pageSize;

      setLoading(true);
      setLoadError(null);
      try {
        const listPromise =
          typeof recycleBinService.queryDeletedRecords === 'function'
            ? recycleBinService.queryDeletedRecords({
                tableName: tbl,
                search: q,
                deletedBy: actor,
                ageFilter: age,
                sortBy: sort,
                page: pg,
                pageSize: sz,
              })
            : recycleBinService.getDeletedRecords(tbl, q, pg, sz);

        const overviewPromise =
          typeof recycleBinService.getOverview === 'function'
            ? recycleBinService.getOverview().catch(() => null)
            : Promise.resolve(null);

        const [tblList, resp, ov] = await Promise.all([
          recycleBinService.getSoftDeleteTables(),
          listPromise,
          overviewPromise,
        ]);

        setTables(tblList ?? []);
        setData(resp);
        if (ov) {
          setOverview(ov);
          setRetentionDaysInput(String(ov.policy.retentionDays || 30));
          setAutoPurgeInput(Boolean(ov.policy.autoPurgeEnabled));
        }
        setSelectedKeys([]);
      } catch (err) {
        const msg = err instanceof Error ? err.message : 'Failed to load recycle bin';
        setLoadError(msg);
        toast.error(msg);
      } finally {
        setLoading(false);
      }
    },
    [selectedTable, debouncedSearch, deletedByFilter, ageFilter, sortBy, page, pageSize],
  );

  const loadHistory = useCallback(async () => {
    if (typeof recycleBinService.getHistory !== 'function') return;
    setHistoryLoading(true);
    try {
      const entries = await recycleBinService.getHistory(60);
      setHistory(entries ?? []);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load recycle bin audit log');
    } finally {
      setHistoryLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadWorkspace();
  }, [loadWorkspace]);

  useEffect(() => {
    if (activeTab === 'history') {
      void loadHistory();
    }
  }, [activeTab, loadHistory]);

  const rows = data?.rows ?? [];
  const totalPages = Math.max(1, Math.ceil((data?.total ?? 0) / pageSize));
  const retentionDays = overview?.policy.retentionDays ?? (Number(retentionDaysInput) || 30);

  const pageSelectionKeys = useMemo(
    () => rows.map((r) => makeSelectionKey(r.tableName, r.recordId)),
    [rows],
  );
  const allOnPageSelected =
    pageSelectionKeys.length > 0 && pageSelectionKeys.every((k) => selectedKeys.includes(k));

  const selectedRefs = useMemo(() => selectedKeys.map(parseSelectionKey), [selectedKeys]);
  const selectedDistinctTables = useMemo(
    () => Array.from(new Set(selectedRefs.map((r) => r.tableName).filter(Boolean))),
    [selectedRefs],
  );

  const toggleSelectRow = (row: RecycleBinRecord) => {
    const key = makeSelectionKey(row.tableName, row.recordId);
    setSelectedKeys((prev) =>
      prev.includes(key) ? prev.filter((x) => x !== key) : [...prev, key],
    );
  };

  const toggleSelectAllOnPage = () => {
    if (allOnPageSelected) {
      setSelectedKeys((prev) => prev.filter((k) => !pageSelectionKeys.includes(k)));
    } else {
      setSelectedKeys((prev) => Array.from(new Set([...prev, ...pageSelectionKeys])));
    }
  };

  const openInspector = async (tableName: string, recordId: string) => {
    if (typeof recycleBinService.inspectRecord !== 'function') return;
    setInspectTarget({ tableName, recordId });
    setInspectData(null);
    setInspectLoading(true);
    try {
      const res = await recycleBinService.inspectRecord(tableName, recordId);
      setInspectData(res);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to inspect record');
      setInspectTarget(null);
    } finally {
      setInspectLoading(false);
    }
  };

  const handleRestore = async (tableName: string, ids: string[], cascadeParents = false) => {
    setWorking(true);
    setBlocker(null);
    setBatchResult(null);
    try {
      const res =
        cascadeParents && typeof recycleBinService.restoreWithParents === 'function'
          ? await recycleBinService.restoreWithParents(tableName, ids)
          : await recycleBinService.restoreRecords(tableName, ids);

      if (res.blocked) {
        if (res.errorCode === 'missing_parent') {
          setBlocker({
            type: 'missing_parent',
            tableName,
            recordIds: ids,
            message: res.message,
            missingParents: res.missingParents ?? [],
          });
          toast.error('Restore blocked: parent record(s) must be restored first.');
          return;
        }
        if (res.errorCode === 'unique_conflict') {
          setBlocker({
            type: 'unique_conflict',
            tableName,
            recordIds: ids,
            message: res.message,
            conflicts: res.conflicts ?? [],
          });
          toast.error('Restore blocked due to an active unique constraint conflict.');
          return;
        }
      }

      toast.success(res.message);
      setInspectTarget(null);
      await loadWorkspace();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Restore failed');
    } finally {
      setWorking(false);
    }
  };

  const handleBatchRestore = async (includeParents = false) => {
    if (selectedRefs.length === 0) return;
    if (selectedDistinctTables.length === 1 && selectedDistinctTables[0]) {
      const tbl = selectedDistinctTables[0];
      await handleRestore(
        tbl,
        selectedRefs.map((r) => r.recordId),
        includeParents,
      );
      return;
    }

    if (typeof recycleBinService.restoreBatch !== 'function') {
      toast.error('Please select records from a single table filter when restoring in bulk.');
      return;
    }

    setWorking(true);
    setBlocker(null);
    setBatchResult(null);
    try {
      const res = await recycleBinService.restoreBatch(selectedRefs, includeParents);
      setBatchResult(res);
      if (res.blockedCount > 0) {
        toast.warning(res.message);
      } else {
        toast.success(res.message);
      }
      await loadWorkspace();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Batch restore failed');
    } finally {
      setWorking(false);
    }
  };

  const openSinglePurgeConfirm = (row: RecycleBinRecord, cascadeChildren = false) => {
    setPurgeDialog({
      mode: 'single',
      items: [{ tableName: row.tableName, recordId: row.recordId }],
      title: cascadeChildren
        ? 'Confirm Cascade Permanent Purge'
        : 'Confirm Permanent Deletion',
      description: cascadeChildren
        ? `Permanently delete "${row.label || row.recordId}" from ${getTableDisplayName(row.tableName)} along with any soft-deleted child records? This action cannot be undone.`
        : `Permanently erase "${row.label || row.recordId}" (${row.recordId}) from ${getTableDisplayName(row.tableName)}? This bypasses soft-delete recovery and cannot be undone.`,
      cascadeAvailable: true,
      cascadeChildren,
    });
  };

  const openBulkPurgeConfirm = () => {
    if (selectedRefs.length === 0) return;
    setPurgeDialog({
      mode: 'batch',
      items: selectedRefs,
      title: `Permanently Purge ${selectedRefs.length} Selected Record(s)`,
      description: `You are about to permanently erase ${selectedRefs.length} record(s) across ${selectedDistinctTables.length} table(s). Active child dependencies will still be protected.`,
      cascadeAvailable: true,
      cascadeChildren: false,
    });
  };

  const openExpiredPurgeConfirm = () => {
    setPurgeDialog({
      mode: 'expired',
      items: [],
      title: `Purge Expired Records (>${retentionDays} Days)`,
      description: `Permanently delete all soft-deleted records older than ${retentionDays} days that have no blocking child dependencies.`,
      cascadeAvailable: false,
      cascadeChildren: false,
    });
  };

  const executeConfirmedPurge = async () => {
    if (!purgeDialog) return;
    setWorking(true);
    setBlocker(null);
    setBatchResult(null);

    try {
      if (purgeDialog.mode === 'expired') {
        const res = await recycleBinService.purgeExpired(retentionDays);
        toast.success(res.message);
        setPurgeDialog(null);
        await loadWorkspace();
        return;
      }

      const targetTables = Array.from(new Set(purgeDialog.items.map((i) => i.tableName)));
      if (targetTables.length === 1 && targetTables[0]) {
        const tbl = targetTables[0];
        const ids = purgeDialog.items.map((i) => i.recordId);
        const res =
          purgeDialog.cascadeChildren && typeof recycleBinService.purgeWithDeletedChildren === 'function'
            ? await recycleBinService.purgeWithDeletedChildren(tbl, ids)
            : await recycleBinService.permanentlyDeleteRecords(tbl, ids);

        if (res.blocked && res.errorCode === 'DEPENDENCY') {
          setBlocker({
            type: 'DEPENDENCY',
            tableName: tbl,
            recordIds: ids,
            message: res.message,
            dependencies: res.dependencies ?? [],
          });
          setPurgeDialog(null);
          toast.error('Permanent purge blocked due to linked child dependencies.');
          return;
        }
        toast.success(res.message);
        setPurgeDialog(null);
        setInspectTarget(null);
        await loadWorkspace();
        return;
      }

      if (typeof recycleBinService.purgeBatch !== 'function') {
        toast.error('Please select records from a single table filter when purging in bulk.');
        setPurgeDialog(null);
        return;
      }

      const res = await recycleBinService.purgeBatch(purgeDialog.items, purgeDialog.cascadeChildren);
      setBatchResult(res);
      if (res.blockedCount > 0) {
        toast.warning(res.message);
      } else {
        toast.success(res.message);
      }
      setPurgeDialog(null);
      await loadWorkspace();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Purge failed');
    } finally {
      setWorking(false);
    }
  };

  const handleSavePolicy = async () => {
    if (typeof recycleBinService.saveRetentionPolicy !== 'function') return;
    const days = Number(retentionDaysInput);
    if (!Number.isInteger(days) || days < 1 || days > 3650) {
      toast.error('Retention period must be a whole number between 1 and 3650 days.');
      return;
    }
    setSavingPolicy(true);
    try {
      const saved = await recycleBinService.saveRetentionPolicy(days, autoPurgeInput);
      setOverview((prev) => (prev ? { ...prev, policy: saved } : prev));
      setPolicyOpen(false);
      toast.success(
        `Retention policy saved (${saved.retentionDays} days, ${saved.autoPurgeEnabled ? 'auto-purge enabled' : 'manual purge only'}).`,
      );
      await loadWorkspace();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save retention policy');
    } finally {
      setSavingPolicy(false);
    }
  };

  const copyMissingParents = async () => {
    if (!blocker?.missingParents) return;
    const text = blocker.missingParents
      .map((g) => `${g.tableName}: ${g.parentIds.join(', ')}`)
      .join('\n');
    try {
      await navigator.clipboard.writeText(text);
      toast.success('Copied missing parent IDs to clipboard');
    } catch {
      toast.info(text);
    }
  };

  const copyRecordId = async (id: string) => {
    try {
      await navigator.clipboard.writeText(id);
      toast.success('Record ID copied');
    } catch {
      toast.info(id);
    }
  };

  const handleExportCsv = () => {
    if (rows.length === 0) {
      toast.info('No records on the current view to export.');
      return;
    }
    const headers = ['Table', 'Entity Label', 'Record ID', 'Display Label', 'Summary', 'Deleted At', 'Deleted By', 'Age (Days)', 'Expired'];
    const lines = [
      headers.map(escapeCsvCell).join(','),
      ...rows.map((r) =>
        [
          r.tableName,
          getTableDisplayName(r.tableName),
          r.recordId,
          r.label,
          r.summary,
          r.deletedAt,
          r.deletedBy || 'system',
          r.ageDays ?? 0,
          r.isExpired ? 'Yes' : 'No',
        ]
          .map(escapeCsvCell)
          .join(','),
      ),
    ];
    const blob = new Blob([lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `recycle-bin-${selectedTable}-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
    toast.success(`Exported ${rows.length} recycle bin record(s) to CSV.`);
  };

  const resetFilters = () => {
    setSelectedTable('all');
    setSearchInput('');
    setDeletedByFilter('all');
    setAgeFilter('all');
    setSortBy('deleted_at_desc');
    setPage(1);
    void loadWorkspace({
      table: 'all',
      search: '',
      deletedBy: 'all',
      age: 'all',
      sort: 'deleted_at_desc',
      pg: 1,
    });
  };

  const aggregateDeleted = overview?.totalDeleted ?? data?.aggregateDeleted ?? 0;
  const tablesAffected =
    overview?.tablesAffected ??
    Object.values(data?.perTableCounts ?? {}).filter((c) => (c ?? 0) > 0).length;
  const expiredCount = overview?.expiredCount ?? 0;
  const expiringSoonCount = overview?.expiringSoonCount ?? 0;
  const actors = overview?.actors ?? [];

  const nonZeroTables = useMemo(
    () => tables.filter((t) => (data?.perTableCounts?.[t] ?? 0) > 0),
    [tables, data?.perTableCounts],
  );

  const canCascadeFromBlocker = useMemo(() => {
    if (!blocker?.dependencies || blocker.dependencies.length === 0) return false;
    return blocker.dependencies.every((d) => d.activeCount === 0);
  }, [blocker]);

  const hasActiveFilters =
    selectedTable !== 'all' ||
    searchInput.trim() !== '' ||
    deletedByFilter !== 'all' ||
    ageFilter !== 'all';

  return (
    <div className="ui-page-stack">
      <PageHeader
        title="Recycle Bin & Soft-Delete Recovery"
        badge={
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge variant={aggregateDeleted > 0 ? 'warning' : 'success'}>
              {aggregateDeleted} deleted
            </Badge>
            <Badge variant={overview?.policy.autoPurgeEnabled ? 'info' : 'outline'}>
              {overview?.policy.autoPurgeEnabled
                ? `Auto-purge ${retentionDays}d`
                : `Manual retention ${retentionDays}d`}
            </Badge>
          </div>
        }
        description="Recover soft-deleted ERP records across all 11 core tables with ancestor integrity verification, dependency-gated purging, and audit traceability."
        actions={
          <>
            <Button variant="outline" size="sm" onClick={handleExportCsv} disabled={rows.length === 0}>
              <Download className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
              Export CSV
            </Button>
            {canPurge && (
              <>
                <Button variant="outline" size="sm" onClick={() => setPolicyOpen(true)}>
                  <Settings2 className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
                  Retention Policy
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={working}
                  onClick={openExpiredPurgeConfirm}
                >
                  <Trash2 className="h-4 w-4 text-destructive" strokeWidth={ICON_STROKE_WIDTH} />
                  Purge Expired (&gt;{retentionDays}d)
                </Button>
              </>
            )}
            <Button variant="outline" size="sm" disabled={loading} onClick={() => void loadWorkspace()}>
              <RefreshCw
                className={cn('h-4 w-4', loading && 'animate-spin')}
                strokeWidth={ICON_STROKE_WIDTH}
              />
              Refresh
            </Button>
          </>
        }
      />

      {/* KPI Summary Strip */}
      <div className="ui-grid-cards">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="ui-overline">Vault Inventory</CardTitle>
            <Database className="h-4 w-4 text-muted-foreground" strokeWidth={ICON_STROKE_WIDTH} />
          </CardHeader>
          <CardContent>
            {loading && !data ? (
              <Skeleton className="h-8 w-24" />
            ) : (
              <>
                <div className="ui-kpi-value">{aggregateDeleted}</div>
                <p className="mt-1 text-xs text-muted-foreground">
                  Across {tablesAffected} of {tables.length || 11} core tables
                </p>
              </>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="ui-overline">Expiry Pressure</CardTitle>
            <Clock
              className={cn(
                'h-4 w-4',
                expiredCount > 0 ? 'text-destructive' : 'text-muted-foreground',
              )}
              strokeWidth={ICON_STROKE_WIDTH}
            />
          </CardHeader>
          <CardContent>
            {loading && !data ? (
              <Skeleton className="h-8 w-24" />
            ) : (
              <>
                <div className="ui-kpi-value">{expiredCount}</div>
                <p className="mt-1 text-xs text-muted-foreground">
                  {expiredCount > 0 ? 'Eligible for purge' : 'None past cutoff'} · {expiringSoonCount}{' '}
                  expiring within 7d
                </p>
              </>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="ui-overline">Retention Governance</CardTitle>
            <ShieldCheck className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
          </CardHeader>
          <CardContent>
            <div className="ui-kpi-value">{retentionDays}d</div>
            <p className="mt-1 text-xs text-muted-foreground">
              {overview?.policy.autoPurgeEnabled ? 'Auto-cleanup active' : 'Manual purge only'}
              {overview?.policy.lastPurgeAt
                ? ` · Last: ${formatDateTime(overview.policy.lastPurgeAt)}`
                : ''}
            </p>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="ui-overline">Deletion Timeline</CardTitle>
            <User className="h-4 w-4 text-muted-foreground" strokeWidth={ICON_STROKE_WIDTH} />
          </CardHeader>
          <CardContent>
            <div className="text-sm font-semibold text-foreground truncate">
              {overview?.newestDeletedAt ? formatDateTime(overview.newestDeletedAt) : 'Vault Empty'}
            </div>
            <p className="mt-1 text-xs text-muted-foreground">
              {actors.length > 0
                ? `${actors.length} actor(s): ${actors.slice(0, 2).join(', ')}${actors.length > 2 ? '…' : ''}`
                : 'No deletion actors recorded'}
            </p>
          </CardContent>
        </Card>
      </div>

      {data?.countMismatch && (
        <StatusBanner
          variant="warning"
          title="Count reconciliation mismatch detected"
          description={`Aggregate deleted (${data.aggregateDeleted}) differs from per-table sum (${data.tableSumDeleted}). Refresh or run database integrity check.`}
        />
      )}

      {!canRestore && (
        <StatusBanner
          variant="info"
          title="Read-only Recycle Bin access"
          description="Your role permits inspecting soft-deleted records. Contact an Administrator or Manager to restore or permanently purge records."
        />
      )}

      {/* Blocker Diagnostics Card */}
      {blocker && (
        <Card className="border-destructive-border bg-destructive-subtle/40">
          <CardHeader className="pb-2">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div className="space-y-1">
                <CardTitle className="flex items-center gap-2 text-base text-destructive">
                  <ShieldAlert className="h-4 w-4 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
                  <span>
                    Operation Blocked (
                    {blocker.type === 'missing_parent'
                      ? 'Missing Parent Records'
                      : blocker.type === 'unique_conflict'
                        ? 'Unique Constraint Conflict'
                        : 'DEPENDENCY Blocker'}
                    )
                  </span>
                </CardTitle>
                <CardDescription className="text-foreground/80">{blocker.message}</CardDescription>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {blocker.missingParents && (
                  <>
                    <Button size="sm" variant="outline" onClick={copyMissingParents}>
                      <Copy className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                      Copy Missing IDs
                    </Button>
                    {canRestore && typeof recycleBinService.restoreWithParents === 'function' && (
                      <Button
                        size="sm"
                        disabled={working}
                        onClick={() => void handleRestore(blocker.tableName, blocker.recordIds, true)}
                      >
                        <GitBranch className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                        Restore with Parents
                      </Button>
                    )}
                  </>
                )}
                {blocker.dependencies && canPurge && canCascadeFromBlocker && (
                  <Button
                    size="sm"
                    variant="destructive"
                    disabled={working}
                    onClick={() =>
                      setPurgeDialog({
                        mode: 'batch',
                        items: blocker.recordIds.map((id) => ({
                          tableName: blocker.tableName,
                          recordId: id,
                        })),
                        title: 'Cascade Purge Soft-Deleted Children',
                        description: `All referencing children in ${blocker.dependencies?.map((d) => d.childTable).join(', ')} are already soft-deleted. Permanently purge both the parent record(s) and their soft-deleted children?`,
                        cascadeAvailable: false,
                        cascadeChildren: true,
                      })
                    }
                  >
                    <Trash2 className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                    Cascade Purge Soft-Deleted Children
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="ghost"
                  aria-label="Dismiss blocker alert"
                  onClick={() => setBlocker(null)}
                >
                  <X className="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            {blocker.missingParents?.map((grp) => (
              <div
                key={grp.tableName}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-card px-3 py-2"
              >
                <div>
                  <span className="font-semibold">{getTableDisplayName(grp.tableName)}</span>{' '}
                  <span className="text-xs text-muted-foreground">({grp.tableName})</span>:{' '}
                  <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">
                    {grp.parentIds.join(', ')}
                  </code>
                </div>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    setSelectedTable(grp.tableName);
                    setSearchInput(grp.parentIds[0] ?? '');
                    setPage(1);
                    void loadWorkspace({
                      table: grp.tableName,
                      search: grp.parentIds[0] ?? '',
                      pg: 1,
                    });
                  }}
                >
                  Locate Parent
                </Button>
              </div>
            ))}
            {blocker.dependencies?.map((dep) => (
              <div
                key={`${dep.childTable}.${dep.foreignKey}`}
                className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-card px-3 py-2"
              >
                <div>
                  <span className="font-semibold">{dep.childTable}</span>
                  <span className="text-muted-foreground">.{dep.foreignKey}</span>
                </div>
                <div className="flex items-center gap-2 text-xs">
                  <Badge variant={dep.activeCount > 0 ? 'destructive' : 'secondary'}>
                    {dep.activeCount} active
                  </Badge>
                  <Badge variant="outline">
                    {dep.totalCount - dep.activeCount} soft-deleted
                  </Badge>
                </div>
              </div>
            ))}
            {blocker.conflicts?.map((c) => (
              <div
                key={`${c.tableName}:${c.recordId}:${c.constraint}`}
                className="rounded-md border border-border bg-card px-3 py-2 text-xs"
              >
                <span className="font-semibold">{c.tableName}</span> ({c.constraint}) conflicts with
                active record <code className="rounded bg-muted px-1 font-mono">{c.conflictingId}</code>{' '}
                — {c.conflictingSummary}
              </div>
            ))}
          </CardContent>
        </Card>
      )}

      {/* Batch Operation Summary */}
      {batchResult && (
        <StatusBanner
          variant={batchResult.blockedCount > 0 ? 'warning' : 'success'}
          title={batchResult.message}
          description={batchResult.outcomes
            .map((o) => `${getTableDisplayName(o.tableName)}: ${o.message}`)
            .join(' | ')}
          action={
            <Button size="sm" variant="ghost" onClick={() => setBatchResult(null)}>
              Dismiss
            </Button>
          }
        />
      )}

      {/* Table Distribution Quick Filter Chips */}
      {nonZeroTables.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5" aria-label="Quick table filters">
          <Button
            size="sm"
            variant={selectedTable === 'all' ? 'default' : 'outline'}
            className="h-7 rounded-full px-3 text-xs"
            onClick={() => {
              setSelectedTable('all');
              setPage(1);
              void loadWorkspace({ table: 'all', pg: 1 });
            }}
          >
            All Tables ({aggregateDeleted})
          </Button>
          {nonZeroTables.map((tbl) => (
            <Button
              key={tbl}
              size="sm"
              variant={selectedTable === tbl ? 'default' : 'outline'}
              className="h-7 rounded-full px-3 text-xs"
              onClick={() => {
                setSelectedTable(tbl);
                setPage(1);
                void loadWorkspace({ table: tbl, pg: 1 });
              }}
            >
              {getTableDisplayName(tbl)} ({data?.perTableCounts?.[tbl] ?? 0})
            </Button>
          ))}
        </div>
      )}

      <Tabs value={activeTab} onValueChange={(v) => setActiveTab(v as 'records' | 'history')}>
        <TabsList>
          <TabsTrigger value="records" className="gap-1.5">
            <Layers className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
            Deleted Records ({data?.total ?? 0})
          </TabsTrigger>
          <TabsTrigger value="history" className="gap-1.5">
            <History className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
            Recovery &amp; Purge Log
          </TabsTrigger>
        </TabsList>

        <TabsContent value="records" className="space-y-4">
          {loadError ? (
            <ErrorState message={loadError} onRetry={() => void loadWorkspace()} />
          ) : (
            <Card>
              <CardHeader className="space-y-3 pb-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <Select
                      value={selectedTable}
                      onValueChange={(v) => {
                        setSelectedTable(v);
                        setPage(1);
                        void loadWorkspace({ table: v, pg: 1 });
                      }}
                    >
                      <SelectTrigger className="w-56" aria-label="Filter by Table">
                        <SelectValue placeholder="All 11 Tables" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="all">All Tables ({aggregateDeleted})</SelectItem>
                        {tables.map((t) => (
                          <SelectItem key={t} value={t}>
                            {getTableDisplayName(t)} ({data?.perTableCounts?.[t] ?? 0})
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>

                    <div className="relative w-64">
                      <Search className="pointer-events-none absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
                      <Input
                        aria-label="Search deleted records"
                        className="pl-8 pr-8"
                        placeholder="Search ID, name, invoice, actor..."
                        value={searchInput}
                        onChange={(e) => {
                          setSearchInput(e.target.value);
                          setPage(1);
                        }}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') {
                            setPage(1);
                            void loadWorkspace({ search: searchInput, pg: 1 });
                          }
                        }}
                      />
                      {searchInput && (
                        <button
                          type="button"
                          aria-label="Clear search"
                          className="absolute top-2.5 right-2 text-muted-foreground hover:text-foreground"
                          onClick={() => {
                            setSearchInput('');
                            setPage(1);
                          }}
                        >
                          <X className="h-4 w-4" />
                        </button>
                      )}
                    </div>

                    <Select
                      value={deletedByFilter}
                      onValueChange={(v) => {
                        setDeletedByFilter(v);
                        setPage(1);
                      }}
                    >
                      <SelectTrigger className="w-40" aria-label="Filter by Actor">
                        <SelectValue placeholder="All Actors" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="all">All Actors</SelectItem>
                        {actors.map((a) => (
                          <SelectItem key={a} value={a}>
                            {a}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>

                    <Select
                      value={ageFilter}
                      onValueChange={(v) => {
                        setAgeFilter(v);
                        setPage(1);
                      }}
                    >
                      <SelectTrigger className="w-44" aria-label="Filter by Age">
                        <SelectValue placeholder="All Ages" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="all">All Ages</SelectItem>
                        <SelectItem value="last_24h">Last 24 Hours</SelectItem>
                        <SelectItem value="last_7d">Last 7 Days</SelectItem>
                        <SelectItem value="expiring_soon">Expiring Soon (&le;7d)</SelectItem>
                        <SelectItem value="expired">Expired (&gt;{retentionDays}d)</SelectItem>
                      </SelectContent>
                    </Select>

                    <Select
                      value={sortBy}
                      onValueChange={(v) => {
                        setSortBy(v);
                        setPage(1);
                      }}
                    >
                      <SelectTrigger className="w-44" aria-label="Sort Order">
                        <SelectValue placeholder="Newest Deleted" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="deleted_at_desc">Newest Deleted</SelectItem>
                        <SelectItem value="deleted_at_asc">Oldest Deleted</SelectItem>
                        <SelectItem value="table_asc">Entity Table (A–Z)</SelectItem>
                        <SelectItem value="label_asc">Record Label (A–Z)</SelectItem>
                      </SelectContent>
                    </Select>

                    {hasActiveFilters && (
                      <Button variant="ghost" size="sm" onClick={resetFilters}>
                        Reset
                      </Button>
                    )}
                  </div>
                </div>

                {/* Selection Bulk Action Bar */}
                {selectedKeys.length > 0 && (
                  <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-primary/30 bg-primary/5 px-3 py-2">
                    <div className="flex items-center gap-2 text-sm">
                      <Badge variant="default">{selectedKeys.length} selected</Badge>
                      <span className="text-muted-foreground">
                        across {selectedDistinctTables.length} table(s)
                      </span>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-7 px-2 text-xs"
                        onClick={() => setSelectedKeys([])}
                      >
                        Clear
                      </Button>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      {canRestore && (
                        <>
                          <Button
                            size="sm"
                            disabled={working}
                            onClick={() => void handleBatchRestore(false)}
                          >
                            <RotateCcw className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                            Restore Selected
                          </Button>
                          {typeof recycleBinService.restoreWithParents === 'function' && (
                            <Button
                              size="sm"
                              variant="outline"
                              disabled={working}
                              onClick={() => void handleBatchRestore(true)}
                            >
                              <GitBranch className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                              Restore + Parents
                            </Button>
                          )}
                        </>
                      )}
                      {canPurge && (
                        <Button
                          size="sm"
                          variant="destructive"
                          disabled={working}
                          onClick={openBulkPurgeConfirm}
                        >
                          <Trash2 className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                          Purge Selected
                        </Button>
                      )}
                    </div>
                  </div>
                )}
              </CardHeader>

              <CardContent className="space-y-4">
                {loading && rows.length === 0 ? (
                  <div className="space-y-2 py-4">
                    <Skeleton className="h-10 w-full" />
                    <Skeleton className="h-12 w-full" />
                    <Skeleton className="h-12 w-full" />
                    <Skeleton className="h-12 w-full" />
                  </div>
                ) : rows.length === 0 ? (
                  <EmptyState
                    icon={ArchiveRestore}
                    title={
                      hasActiveFilters
                        ? 'No deleted records match your filters'
                        : 'Recycle Bin is empty'
                    }
                    description={
                      hasActiveFilters
                        ? 'Try clearing the search query, actor filter, or age window to inspect other soft-deleted items.'
                        : 'Soft-deleted ERP records from all 11 core tables will appear here for safe recovery or retention purging.'
                    }
                    action={
                      hasActiveFilters ? (
                        <Button variant="outline" size="sm" onClick={resetFilters}>
                          Clear All Filters
                        </Button>
                      ) : undefined
                    }
                  />
                ) : (
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead className="w-10">
                          <input
                            type="checkbox"
                            className="h-4 w-4 rounded border-border accent-primary"
                            aria-label="Select all records on page"
                            checked={allOnPageSelected}
                            onChange={toggleSelectAllOnPage}
                          />
                        </TableHead>
                        <TableHead>Entity</TableHead>
                        <TableHead>Record &amp; Summary</TableHead>
                        <TableHead>Retention</TableHead>
                        <TableHead>Deleted At / By</TableHead>
                        <TableHead stickyActions className="text-right">Actions</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {rows.map((r) => {
                        const key = makeSelectionKey(r.tableName, r.recordId);
                        const checked = selectedKeys.includes(key);
                        const daysLeft = retentionDays - (r.ageDays ?? 0);
                        return (
                          <TableRow key={key} data-state={checked ? 'selected' : undefined}>
                            <TableCell>
                              <input
                                type="checkbox"
                                className="h-4 w-4 rounded border-border accent-primary"
                                aria-label={`Select ${r.recordId}`}
                                checked={checked}
                                onChange={() => toggleSelectRow(r)}
                              />
                            </TableCell>
                            <TableCell>
                              <div className="flex flex-col gap-0.5">
                                <Badge variant="outline" className="w-fit">
                                  {getTableDisplayName(r.tableName)}
                                </Badge>
                                <span className="font-mono text-[11px] text-muted-foreground">
                                  {r.tableName}
                                </span>
                              </div>
                            </TableCell>
                            <TableCell>
                              <div className="font-medium text-foreground">
                                {r.label || r.recordId}
                              </div>
                              <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                                <code className="rounded bg-muted px-1 py-0.5 font-mono text-[11px]">
                                  {r.recordId}
                                </code>
                                {r.summary && <span>· {r.summary}</span>}
                              </div>
                            </TableCell>
                            <TableCell>
                              {r.isExpired ? (
                                <Badge variant="destructive">Expired ({r.ageDays}d old)</Badge>
                              ) : daysLeft <= 7 ? (
                                <Badge variant="warning">{daysLeft}d left</Badge>
                              ) : (
                                <Badge variant="secondary">{r.ageDays ?? 0}d in bin</Badge>
                              )}
                            </TableCell>
                            <TableCell className="text-xs text-muted-foreground">
                              <div className="font-medium text-foreground/90">
                                {formatDateTime(r.deletedAt)}
                              </div>
                              <div>by {r.deletedBy || 'system'}</div>
                            </TableCell>
                            <TableCell className="text-right">
                              <div className="flex justify-end gap-1.5">
                                {typeof recycleBinService.inspectRecord === 'function' && (
                                  <Button
                                    size="sm"
                                    variant="ghost"
                                    aria-label={`Inspect ${r.recordId}`}
                                    disabled={working}
                                    onClick={() => void openInspector(r.tableName, r.recordId)}
                                  >
                                    <Eye className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                                    Inspect
                                  </Button>
                                )}
                                {canRestore && (
                                  <Button
                                    size="sm"
                                    variant="outline"
                                    disabled={working}
                                    onClick={() => void handleRestore(r.tableName, [r.recordId])}
                                  >
                                    <RotateCcw className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                                    Restore
                                  </Button>
                                )}
                                {canPurge && (
                                  <Button
                                    size="sm"
                                    variant="destructive"
                                    disabled={working}
                                    onClick={() => openSinglePurgeConfirm(r)}
                                  >
                                    <Trash2 className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                                    Purge
                                  </Button>
                                )}
                              </div>
                            </TableCell>
                          </TableRow>
                        );
                      })}
                    </TableBody>
                  </Table>
                )}

                {/* Pagination Footer */}
                <div className="flex flex-wrap items-center justify-between gap-3 pt-1 text-xs text-muted-foreground">
                  <div className="flex items-center gap-2">
                    <span>
                      Page {page} of {totalPages} ({data?.total ?? 0} matching deleted row(s))
                    </span>
                    <Select
                      value={String(pageSize)}
                      onValueChange={(v) => {
                        const nextSize = Number(v) || DEFAULT_PAGE_SIZE;
                        setPageSize(nextSize);
                        setPage(1);
                      }}
                    >
                      <SelectTrigger className="h-8 w-24 text-xs" aria-label="Rows per page">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="25">25 / page</SelectItem>
                        <SelectItem value="50">50 / page</SelectItem>
                        <SelectItem value="100">100 / page</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="flex gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={page <= 1 || loading}
                      onClick={() => {
                        const next = page - 1;
                        setPage(next);
                        void loadWorkspace({ pg: next });
                      }}
                    >
                      Previous
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={page >= totalPages || loading}
                      onClick={() => {
                        const next = page + 1;
                        setPage(next);
                        void loadWorkspace({ pg: next });
                      }}
                    >
                      Next
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>
          )}
        </TabsContent>

        <TabsContent value="history">
          <Card>
            <CardHeader className="flex flex-row items-center justify-between pb-3">
              <div>
                <CardTitle className="text-base">Recovery &amp; Purge Audit Trail</CardTitle>
                <CardDescription>
                  Immutable history of record restorations, cascade recoveries, permanent purges, and retention policy changes.
                </CardDescription>
              </div>
              <Button variant="outline" size="sm" onClick={() => void loadHistory()} disabled={historyLoading}>
                <RefreshCw
                  className={cn('h-3.5 w-3.5', historyLoading && 'animate-spin')}
                  strokeWidth={ICON_STROKE_WIDTH}
                />
                Refresh Log
              </Button>
            </CardHeader>
            <CardContent>
              {historyLoading ? (
                <div className="space-y-2 py-4">
                  <Skeleton className="h-10 w-full" />
                  <Skeleton className="h-10 w-full" />
                </div>
              ) : history.length === 0 ? (
                <EmptyState
                  icon={History}
                  title="No Recycle Bin events recorded yet"
                  description="Restore, permanent purge, and retention cleanup actions are automatically logged here."
                />
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Timestamp</TableHead>
                      <TableHead>Action</TableHead>
                      <TableHead>Table</TableHead>
                      <TableHead>Target ID(s)</TableHead>
                      <TableHead>Actor</TableHead>
                      <TableHead>Outcome Details</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {history.map((entry) => (
                      <TableRow key={entry.id}>
                        <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                          {formatDateTime(entry.createdAt)}
                        </TableCell>
                        <TableCell>
                          <Badge
                            variant={
                              entry.action.includes('RESTORE')
                                ? 'success'
                                : entry.action.includes('PURGE')
                                  ? 'destructive'
                                  : 'info'
                            }
                          >
                            {entry.action}
                          </Badge>
                        </TableCell>
                        <TableCell className="font-mono text-xs">{entry.tableName}</TableCell>
                        <TableCell className="max-w-48 truncate font-mono text-xs" title={entry.rowId}>
                          {entry.rowId}
                        </TableCell>
                        <TableCell className="text-xs">{entry.userId || 'system'}</TableCell>
                        <TableCell className="max-w-72 truncate font-mono text-[11px] text-muted-foreground" title={entry.afterJson}>
                          {entry.afterJson || '—'}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      {/* Record Inspector Dialog */}
      <Dialog
        open={Boolean(inspectTarget)}
        onOpenChange={(open) => {
          if (!open) {
            setInspectTarget(null);
            setInspectData(null);
          }
        }}
      >
        <DialogContent className="max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex flex-wrap items-center gap-2">
              <span>Soft-Deleted Record Inspector</span>
              {inspectData && (
                <Badge variant="outline">{getTableDisplayName(inspectData.record.tableName)}</Badge>
              )}
            </DialogTitle>
            <DialogDescription>
              Review full field values, ancestor integrity status, and child dependencies before restoring or purging.
            </DialogDescription>
          </DialogHeader>

          {inspectLoading || !inspectData ? (
            <div className="flex min-h-[200px] items-center justify-center gap-2 text-sm text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              Loading record snapshot &amp; dependency graph...
            </div>
          ) : (
            <div className="space-y-4">
              {/* Record Summary Header */}
              <div className="rounded-lg border border-border bg-muted/30 p-3 text-sm">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <div className="font-semibold text-foreground">
                      {inspectData.record.label || inspectData.record.recordId}
                    </div>
                    <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                      <code className="rounded bg-background px-1.5 py-0.5 font-mono">
                        {inspectData.record.recordId}
                      </code>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-6 px-1.5 text-xs"
                        onClick={() => void copyRecordId(inspectData.record.recordId)}
                      >
                        <Copy className="h-3 w-3" />
                        Copy ID
                      </Button>
                    </div>
                  </div>
                  <div className="text-right text-xs text-muted-foreground">
                    <div>Deleted {formatDateTime(inspectData.record.deletedAt)}</div>
                    <div>by {inspectData.record.deletedBy || 'system'}</div>
                  </div>
                </div>
              </div>

              {/* Unique Conflicts Warning */}
              {inspectData.conflicts.length > 0 && (
                <StatusBanner
                  variant="destructive"
                  title="Unique constraint conflict prevents restoration"
                  description={inspectData.conflicts
                    .map(
                      (c) =>
                        `${c.tableName}.${c.constraint} is already used by active record ${c.conflictingId} (${c.conflictingSummary}).`,
                    )
                    .join(' ')}
                />
              )}

              {/* Parent Integrity Chain */}
              <div className="space-y-2">
                <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                  Parent Integrity Chain ({inspectData.parentChain.length})
                </h4>
                {inspectData.parentChain.length === 0 ? (
                  <div className="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs text-muted-foreground">
                    <CheckCircle2 className="h-4 w-4 text-success" />
                    Root entity — no parent foreign keys required for restoration.
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    {inspectData.parentChain.map((p) => (
                      <div
                        key={`${p.childTable}:${p.foreignKey}:${p.tableName}:${p.recordId}`}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs"
                      >
                        <div>
                          <span className="font-semibold">{getTableDisplayName(p.tableName)}</span>{' '}
                          <span className="text-muted-foreground">
                            (via {p.childTable}.{p.foreignKey})
                          </span>
                          <div className="mt-0.5 text-muted-foreground">
                            {p.label || p.recordId} ·{' '}
                            <code className="font-mono">{p.recordId}</code>
                          </div>
                        </div>
                        <Badge
                          variant={
                            p.status === 'active'
                              ? 'success'
                              : p.status === 'soft_deleted'
                                ? 'warning'
                                : 'destructive'
                          }
                        >
                          {p.status === 'active'
                            ? 'Active'
                            : p.status === 'soft_deleted'
                              ? 'Soft-Deleted'
                              : 'Permanently Missing'}
                        </Badge>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Child Dependencies */}
              <div className="space-y-2">
                <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                  Child References ({inspectData.dependencies.length} table(s))
                </h4>
                {inspectData.dependencies.length === 0 ? (
                  <div className="flex items-center gap-2 rounded-md border border-border bg-card px-3 py-2 text-xs text-muted-foreground">
                    <CheckCircle2 className="h-4 w-4 text-success" />
                    No dependent child records — safe for direct permanent purge.
                  </div>
                ) : (
                  <div className="space-y-1.5">
                    {inspectData.dependencies.map((d) => (
                      <div
                        key={`${d.childTable}.${d.foreignKey}`}
                        className="flex items-center justify-between rounded-md border border-border bg-card px-3 py-2 text-xs"
                      >
                        <span>
                          <span className="font-semibold">{d.childTable}</span>.{d.foreignKey}
                        </span>
                        <div className="flex gap-1.5">
                          <Badge variant={d.activeCount > 0 ? 'destructive' : 'secondary'}>
                            {d.activeCount} active
                          </Badge>
                          <Badge variant="outline">
                            {d.totalCount - d.activeCount} soft-deleted
                          </Badge>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              {/* Full Persisted Fields */}
              <div className="space-y-2">
                <h4 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                  Persisted Column Snapshot ({inspectData.fields.length} columns)
                </h4>
                <div className="max-h-60 overflow-y-auto rounded-md border border-border">
                  <table className="w-full text-xs">
                    <thead className="sticky top-0 bg-muted text-left">
                      <tr>
                        <th className="px-3 py-2 font-semibold">Column</th>
                        <th className="px-3 py-2 font-semibold">Value</th>
                      </tr>
                    </thead>
                    <tbody>
                      {inspectData.fields.map((f) => (
                        <tr key={f.name} className="border-t border-border">
                          <td className="w-48 px-3 py-1.5 font-mono text-muted-foreground">
                            {f.name}
                          </td>
                          <td className="px-3 py-1.5 break-all">
                            {f.isNull ? (
                              <span className="italic text-muted-foreground">NULL</span>
                            ) : (
                              f.value
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </div>
            </div>
          )}

          <DialogFooter>
            <Button variant="outline" onClick={() => setInspectTarget(null)}>
              Close
            </Button>
            {inspectData && canRestore && inspectData.canRestoreDirect && (
              <Button
                disabled={working}
                onClick={() =>
                  void handleRestore(inspectData.record.tableName, [inspectData.record.recordId])
                }
              >
                <RotateCcw className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                Restore Record
              </Button>
            )}
            {inspectData && canRestore && inspectData.canRestoreWithParents && (
              <Button
                disabled={working}
                onClick={() =>
                  void handleRestore(
                    inspectData.record.tableName,
                    [inspectData.record.recordId],
                    true,
                  )
                }
              >
                <GitBranch className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                Restore with Parent Chain
              </Button>
            )}
            {inspectData && canPurge && inspectData.canPurgeDirect && (
              <Button
                variant="destructive"
                disabled={working}
                onClick={() => openSinglePurgeConfirm(inspectData.record, false)}
              >
                <Trash2 className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                Purge Permanently
              </Button>
            )}
            {inspectData && canPurge && inspectData.canPurgeCascade && (
              <Button
                variant="destructive"
                disabled={working}
                onClick={() => openSinglePurgeConfirm(inspectData.record, true)}
              >
                <Trash2 className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                Cascade Purge ({inspectData.softDeletedChildCount} children)
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Purge Confirmation Dialog */}
      <Dialog open={Boolean(purgeDialog)} onOpenChange={(open) => !open && setPurgeDialog(null)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <AlertTriangle className="h-5 w-5 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
              <span>{purgeDialog?.title}</span>
            </DialogTitle>
            <DialogDescription>{purgeDialog?.description}</DialogDescription>
          </DialogHeader>

          {purgeDialog?.cascadeAvailable &&
            typeof recycleBinService.purgeWithDeletedChildren === 'function' && (
              <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-muted/30 p-3">
                <div className="space-y-0.5">
                  <Label htmlFor="cascade-purge-switch" className="text-sm font-medium">
                    Also purge soft-deleted child records
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    Automatically deletes soft-deleted descendants bottom-up. Active children still block purge.
                  </p>
                </div>
                <Switch
                  id="cascade-purge-switch"
                  checked={purgeDialog.cascadeChildren}
                  onCheckedChange={(checked) =>
                    setPurgeDialog((prev) =>
                      prev ? { ...prev, cascadeChildren: checked } : prev,
                    )
                  }
                />
              </div>
            )}

          <DialogFooter>
            <Button variant="outline" disabled={working} onClick={() => setPurgeDialog(null)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              disabled={working}
              onClick={() => void executeConfirmedPurge()}
            >
              {working && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              Confirm Permanent Purge
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Retention Policy Settings Dialog */}
      <Dialog open={policyOpen} onOpenChange={setPolicyOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Recycle Bin Retention Policy</DialogTitle>
            <DialogDescription>
              Configure the retention window and optional background auto-purge schedule stored in encrypted app settings.
            </DialogDescription>
          </DialogHeader>

          <div className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="retention-days-input">Retention Period (Days)</Label>
              <Input
                id="retention-days-input"
                type="number"
                min={1}
                max={3650}
                value={retentionDaysInput}
                onChange={(e) => setRetentionDaysInput(e.target.value)}
              />
              <p className="text-xs text-muted-foreground">
                Records soft-deleted longer than this threshold are marked Expired (1 to 3,650 days).
              </p>
            </div>

            <div className="flex items-center justify-between gap-3 rounded-lg border border-border bg-muted/30 p-3">
              <div className="space-y-0.5">
                <Label htmlFor="auto-purge-switch" className="text-sm font-medium">
                  Enable scheduled automatic purge
                </Label>
                <p className="text-xs text-muted-foreground">
                  When enabled, dependency-free expired records are cleaned up automatically once every 24 hours.
                </p>
              </div>
              <Switch
                id="auto-purge-switch"
                checked={autoPurgeInput}
                onCheckedChange={setAutoPurgeInput}
              />
            </div>
          </div>

          <DialogFooter>
            <Button variant="outline" disabled={savingPolicy} onClick={() => setPolicyOpen(false)}>
              Cancel
            </Button>
            <Button disabled={savingPolicy} onClick={() => void handleSavePolicy()}>
              {savingPolicy && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              Save Policy
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
