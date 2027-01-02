import { useCallback, useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import {
  AlertTriangle,
  ArrowLeftRight,
  Building2,
  CalendarClock,
  CheckCircle2,
  Cloud,
  Copy,
  Database,
  ExternalLink,
  FileKey2,
  FolderOpen,
  HardDriveDownload,
  History,
  KeyRound,
  Loader2,
  Pencil,
  Play,
  RefreshCw,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  Smartphone,
  Trash2,
  Upload,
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
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { useCompany } from '@/contexts/CompanyContext';
import { openExternalURL } from '@/services/app-service';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
  backupService,
  databaseAdminService,
  googleDriveService,
  mobileSyncService,
  type BackupCompanyIdentity,
  type BackupHealthStatus,
  type BackupRecord,
  type BackupSchedule,
  type BrowseTableResponse,
  type BulkDeleteResult,
  type DatabaseOverviewStats,
  type GoogleDriveRemoteFile,
  type GoogleDriveStatus,
  type LegacyInspectResult,
  type LegacyMigrationReport,
  type MobileSyncServerInfo,
  type RestoreVerificationSummary,
} from '@/services/data-ops-service';

const CRON_PRESETS = [
  { label: 'Daily at 2:00 AM', value: '0 2 * * *' },
  { label: 'Daily at 11:00 PM', value: '0 23 * * *' },
  { label: 'Every 6 Hours', value: '0 */6 * * *' },
  { label: 'Every 12 Hours', value: '0 */12 * * *' },
  { label: 'Hourly', value: '0 * * * *' },
  { label: 'Weekly (Sun 2:00 AM)', value: '0 2 * * 0' },
  { label: 'Monthly (1st at 2:00 AM)', value: '0 2 1 * *' },
];

const COMMON_TIMEZONES = [
  'Asia/Kolkata',
  'UTC',
  'Asia/Dubai',
  'Asia/Singapore',
  'Europe/London',
  'America/New_York',
  'America/Los_Angeles',
];

function detectDefaultTimezone(): string {
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    if (!tz) return 'Asia/Kolkata';
    if (tz.toLowerCase() === 'asia/calcutta') return 'Asia/Kolkata';
    return tz;
  } catch {
    return 'UTC';
  }
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 KB';
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  return `${(bytes / 1024).toFixed(1)} KB`;
}

function formatDateTime(raw?: string): string {
  if (!raw) return '—';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw;
  return d.toLocaleString();
}

function describeCronPreset(cronExpr: string): string {
  const found = CRON_PRESETS.find((p) => p.value === cronExpr.trim());
  return found ? found.label : `Custom (${cronExpr})`;
}

function getFileBasename(path?: string): string {
  if (!path) return '';
  const parts = path.split(/[/\\]/);
  return parts[parts.length - 1] || path;
}

export function DatabaseBackupsPage() {
  const { currentCompany, companies, switchCompany, refreshCompanies } = useCompany();
  const [activeTab, setActiveTab] = useState<string>('overview');
  const [stats, setStats] = useState<DatabaseOverviewStats | null>(null);
  const [tables, setTables] = useState<string[]>([]);
  const [backups, setBackups] = useState<BackupRecord[]>([]);
  const [schedules, setSchedules] = useState<BackupSchedule[]>([]);
  const [driveStatus, setDriveStatus] = useState<GoogleDriveStatus | null>(null);
  const [driveFiles, setDriveFiles] = useState<GoogleDriveRemoteFile[]>([]);
  const [mobileSyncInfo, setMobileSyncInfo] = useState<MobileSyncServerInfo | null>(null);
  const [togglingMobileSync, setTogglingMobileSync] = useState<boolean>(false);
  const [hasSavedPass, setHasSavedPass] = useState<boolean>(false);
  const [loading, setLoading] = useState<boolean>(true);

  // Browse / Inline Edit state
  const [browseTable, setBrowseTable] = useState<string>('suppliers');
  const [browseSearch, setBrowseSearch] = useState<string>('');
  const [includeDeleted, setIncludeDeleted] = useState<boolean>(false);
  const [browsePage, setBrowsePage] = useState<number>(1);
  const [browseData, setBrowseData] = useState<BrowseTableResponse | null>(null);
  const [editRowId, setEditRowId] = useState<string>('');
  const [editCol, setEditCol] = useState<string>('');
  const [editVal, setEditVal] = useState<string>('');

  // Bulk Delete + Undo state
  const [bulkTable, setBulkTable] = useState<string>('suppliers');
  const [bulkIdsRaw, setBulkIdsRaw] = useState<string>('');
  const [bulkHard, setBulkHard] = useState<boolean>(false);
  const [bulkPin, setBulkPin] = useState<string>('');
  const [bulkHighConfirm, setBulkHighConfirm] = useState<string>('');
  const [lastBulkResult, setLastBulkResult] = useState<BulkDeleteResult | null>(null);
  const [undoSecondsLeft, setUndoSecondsLeft] = useState<number>(0);

  // Backup / Restore / IMKey state
  const [backupHealth, setBackupHealth] = useState<BackupHealthStatus | null>(null);
  const [backupsDir, setBackupsDir] = useState<string>('');
  const [backupPass, setBackupPass] = useState<string>('');
  const [backupNotes, setBackupNotes] = useState<string>('');
  const [backupDest, setBackupDest] = useState<string>('local');
  const [savePassToKeyring, setSavePassToKeyring] = useState<boolean>(true);
  const [creatingBackup, setCreatingBackup] = useState<boolean>(false);
  const [uploadingBackupId, setUploadingBackupId] = useState<number | null>(null);
  const [verifyingBackupId, setVerifyingBackupId] = useState<number | null>(null);
  const [restorePath, setRestorePath] = useState<string>('');
  const [restorePass, setRestorePass] = useState<string>('');
  const [verifySidecar, setVerifySidecar] = useState<boolean>(true);
  const [restoreSummary, setRestoreSummary] = useState<RestoreVerificationSummary | null>(null);
  const [restoreDialogOpen, setRestoreDialogOpen] = useState<boolean>(false);
  const [restoreVerifying, setRestoreVerifying] = useState<boolean>(false);
  const [restoreExecuting, setRestoreExecuting] = useState<boolean>(false);
  const [overrideChecked, setOverrideChecked] = useState<boolean>(false);
  const [overrideCode, setOverrideCode] = useState<string>('');
  const [imkeyPath, setImkeyPath] = useState<string>('');
  const [imkeyTransportPass, setImkeyTransportPass] = useState<string>('');

  // Google Drive state
  const [gdriveClientId, setGdriveClientId] = useState<string>('');
  const [gdriveClientSecret, setGdriveClientSecret] = useState<string>('');
  const [gdriveAuthUrl, setGdriveAuthUrl] = useState<string>('');
  const [gdriveAuthCode, setGdriveAuthCode] = useState<string>('');
  const [loadingDriveFiles, setLoadingDriveFiles] = useState<boolean>(false);
  const [driveError, setDriveError] = useState<string | null>(null);
  const driveFilesLoadedRef = useRef<boolean>(false);
  const [testingDrive, setTestingDrive] = useState<boolean>(false);
  const [downloadingDriveId, setDownloadingDriveId] = useState<string | null>(null);

  // Delete backup state
  const [deleteLocalTarget, setDeleteLocalTarget] = useState<BackupRecord | null>(null);
  const [deleteLocalAlsoDisk, setDeleteLocalAlsoDisk] = useState<boolean>(true);
  const [deletingLocal, setDeletingLocal] = useState<boolean>(false);
  const [deleteDriveTarget, setDeleteDriveTarget] = useState<GoogleDriveRemoteFile | null>(null);
  const [deletingDrive, setDeletingDrive] = useState<boolean>(false);

  // Schedule state
  const [editingScheduleId, setEditingScheduleId] = useState<number | null>(null);
  const [schedName, setSchedName] = useState<string>('Nightly Vault Backup');
  const [schedCron, setSchedCron] = useState<string>('0 2 * * *');
  const [schedPreset, setSchedPreset] = useState<string>('0 2 * * *');
  const [schedTimeZone, setSchedTimeZone] = useState<string>(() => detectDefaultTimezone());
  const [schedDest, setSchedDest] = useState<string>('local');
  const [schedRetCount, setSchedRetCount] = useState<string>('7');
  const [schedRetDays, setSchedRetDays] = useState<string>('30');
  const [schedEnabled, setSchedEnabled] = useState<boolean>(true);
  const [schedNotes, setSchedNotes] = useState<string>('');
  const [savingSchedule, setSavingSchedule] = useState<boolean>(false);
  const [runningScheduleId, setRunningScheduleId] = useState<number | null>(null);

  // Legacy Migration Wizard state
  const [legacyPath, setLegacyPath] = useState<string>('');
  const [legacyKey, setLegacyKey] = useState<string>('');
  const [legacyInspect, setLegacyInspect] = useState<LegacyInspectResult | null>(null);
  const [legacyReport, setLegacyReport] = useState<LegacyMigrationReport | null>(null);

  const refreshDriveFiles = useCallback(async () => {
    setLoadingDriveFiles(true);
    setDriveError(null);
    try {
      const files = await googleDriveService.listBackups();
      setDriveFiles(files ?? []);
      driveFilesLoadedRef.current = true;
    } catch (err) {
      setDriveFiles([]);
      driveFilesLoadedRef.current = true;
      const msg = err instanceof Error ? err.message : String(err);
      if (msg.includes('permission missing') || msg.includes('insufficient') || msg.includes('403')) {
        setDriveError(
          'Google Drive permission missing. Please Disconnect and re-connect, ensuring Drive access is checked.',
        );
      } else {
        setDriveError(msg || 'Failed to list Google Drive backups (check your internet connection).');
      }
    } finally {
      setLoadingDriveFiles(false);
    }
  }, []);

  const loadAll = async () => {
    setLoading(true);
    try {
      const [ov, tbls, bkList, schList, drvStat, savedPass, syncInfo, bkHealth, bkDir] = await Promise.all([
        databaseAdminService.getOverviewStats(),
        databaseAdminService.listBrowseableTables(),
        backupService.listBackups(),
        backupService.listSchedules().catch(() => [] as BackupSchedule[]),
        googleDriveService.getStatus().catch(() => null),
        backupService.hasSavedBackupPassphrase().catch(() => false),
        mobileSyncService?.getServerInfo
          ? mobileSyncService.getServerInfo().catch(() => null)
          : Promise.resolve(null),
        backupService.getBackupHealth ? backupService.getBackupHealth().catch(() => null) : Promise.resolve(null),
        backupService.getBackupsDirectory ? backupService.getBackupsDirectory().catch(() => '') : Promise.resolve(''),
      ]);
      setStats(ov);
      setTables(tbls ?? []);
      setBackups(bkList ?? []);
      setSchedules(schList ?? []);
      setDriveStatus(drvStat);
      setHasSavedPass(savedPass);
      setMobileSyncInfo(syncInfo);
      setBackupHealth(bkHealth);
      setBackupsDir(bkDir || '');
      if (drvStat?.connected && drvStat?.hasClientConfig !== false) {
        if (activeTab === 'backup') {
          void refreshDriveFiles();
        } else {
          driveFilesLoadedRef.current = false;
        }
      } else {
        driveFilesLoadedRef.current = false;
        setDriveFiles([]);
        setDriveError(null);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load database console');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    setRestorePath('');
    setRestoreSummary(null);
    setRestoreDialogOpen(false);
    setOverrideChecked(false);
    setOverrideCode('');
    driveFilesLoadedRef.current = false;
    void loadAll();
  }, [currentCompany?.id]);

  useEffect(() => {
    if (
      activeTab === 'backup' &&
      driveStatus?.connected &&
      driveStatus?.hasClientConfig !== false &&
      !driveFilesLoadedRef.current
    ) {
      void refreshDriveFiles();
    }
  }, [activeTab, driveStatus?.connected, driveStatus?.hasClientConfig, refreshDriveFiles]);

  // Auto-poll when Google OAuth flow is initiated in browser
  useEffect(() => {
    if (!gdriveAuthUrl || driveStatus?.connected) return;
    const interval = window.setInterval(async () => {
      try {
        const stat = await googleDriveService.getStatus();
        if (stat.connected) {
          setDriveStatus(stat);
          setGdriveAuthUrl('');
          setGdriveAuthCode('');
          toast.success(`Google Drive connected as ${stat.accountEmail || 'Authorized Account'}`);
          void loadAll();
        }
      } catch {
        // still waiting for user consent in browser
      }
    }, 1500);
    return () => window.clearInterval(interval);
  }, [gdriveAuthUrl, driveStatus?.connected]);

  useEffect(() => {
    if (!lastBulkResult?.undoExpiresAt || !lastBulkResult.undoToken) {
      setUndoSecondsLeft(0);
      return;
    }
    const tick = () => {
      const ms = new Date(lastBulkResult.undoExpiresAt!).getTime() - Date.now();
      setUndoSecondsLeft(Math.max(0, Math.floor(ms / 1000)));
    };
    tick();
    const timer = window.setInterval(tick, 1000);
    return () => window.clearInterval(timer);
  }, [lastBulkResult]);

  const loadBrowse = async (tbl = browseTable, q = browseSearch, del = includeDeleted, pg = browsePage) => {
    try {
      const resp = await databaseAdminService.browseTable({
        tableName: tbl,
        search: q,
        includeDeleted: del,
        page: pg,
        pageSize: 25,
      });
      setBrowseData(resp);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Browse failed');
    }
  };

  const handleSaveCell = async () => {
    try {
      await databaseAdminService.updateTableCell({
        tableName: browseTable,
        rowId: editRowId,
        column: editCol,
        value: editVal,
        isNull: false,
      });
      toast.success(`Updated ${browseTable}.${editCol} for ${editRowId}`);
      setEditRowId('');
      await loadBrowse();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Cell update failed');
    }
  };

  const handleBulkDelete = async () => {
    const ids = bulkIdsRaw
      .split(/[\s,;]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (ids.length === 0) {
      toast.error('Enter at least one record ID');
      return;
    }
    try {
      const res = await databaseAdminService.bulkDelete({
        tableName: bulkTable,
        recordIds: ids,
        hardDelete: bulkHard,
        pin: bulkHard ? bulkPin : undefined,
        highImpactConfirm: bulkHard ? bulkHighConfirm : undefined,
      });
      setLastBulkResult(res);
      toast.success(`Processed ${res.processedCount} row(s) across ${res.chunkCount} batch(es).`);
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Bulk operation failed');
    }
  };

  const handleUndoBulk = async () => {
    if (!lastBulkResult?.undoToken) return;
    try {
      const count = await databaseAdminService.undoBulkSoftDelete(lastBulkResult.undoToken);
      toast.success(`Undid bulk delete: restored ${count} record(s).`);
      setLastBulkResult(null);
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Undo failed');
    }
  };

  const handleCreateBackup = async () => {
    setCreatingBackup(true);
    try {
      const rec = await backupService.createBackup({
        passphrase: backupPass || undefined,
        savePassToKey: savePassToKeyring,
        destination: backupDest,
        notes: backupNotes,
      });
      toast.success(
        backupDest === 'gdrive'
          ? `Backup created & uploaded to Google Drive: ${rec.filename}`
          : `Encrypted IMBK2 backup created: ${rec.filename}`
      );
      setRestorePath(rec.path);
      setBackupNotes('');
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Backup creation failed');
      await loadAll();
    } finally {
      setCreatingBackup(false);
    }
  };

  const handleSavePassphraseOnly = async () => {
    if (!backupPass.trim()) {
      toast.error('Enter a passphrase to save in Windows Credential Manager');
      return;
    }
    try {
      await backupService.saveBackupPassphrase(backupPass);
      setHasSavedPass(true);
      toast.success('Backup passphrase saved in Credential Manager');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save passphrase');
    }
  };

  const handleClearPassphrase = async () => {
    try {
      await backupService.clearBackupPassphrase();
      setHasSavedPass(false);
      toast.success('Cleared saved backup passphrase from Credential Manager');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to clear passphrase');
    }
  };

  const handleRestore = async (dryRun: boolean, overridePath?: string) => {
    const target = overridePath ?? restorePath;
    try {
      const summary = await backupService.restoreBackup({
        backupPath: target,
        passphrase: restorePass || undefined,
        dryRun,
        verifySidecar,
      });
      setRestoreSummary(summary);
      toast.success(dryRun ? 'Dry-run verification passed!' : 'Backup restored safely!');
      if (!dryRun) {
        await Promise.all([loadAll(), refreshCompanies()]);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Restore failed');
    }
  };

  const handleInitiateLiveRestore = async () => {
    if (!restorePath.trim()) {
      toast.error('Enter or select a backup file path first');
      return;
    }
    setRestoreVerifying(true);
    try {
      const summary = await backupService.restoreBackup({
        backupPath: restorePath,
        passphrase: restorePass || undefined,
        dryRun: true,
        verifySidecar,
      });
      setRestoreSummary(summary);
      setOverrideChecked(false);
      setOverrideCode('');
      setRestoreDialogOpen(true);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Pre-restore verification failed');
    } finally {
      setRestoreVerifying(false);
    }
  };

  const handleConfirmLiveRestore = async () => {
    if (!restoreSummary) return;
    const isMismatch =
      restoreSummary.companyMatchStatus === 'MISMATCH' ||
      restoreSummary.companyMatchStatus === 'LEGACY_UNTAGGED';
    setRestoreExecuting(true);
    try {
      const summary = await backupService.restoreBackup({
        backupPath: restorePath,
        passphrase: restorePass || undefined,
        dryRun: false,
        verifySidecar,
        allowCompanyMismatch: isMismatch,
        confirmTargetCompanyCode: isMismatch ? overrideCode.trim() : undefined,
      });
      setRestoreSummary(summary);
      setRestoreDialogOpen(false);
      setOverrideChecked(false);
      setOverrideCode('');
      toast.success('Backup restored safely!');
      await Promise.all([loadAll(), refreshCompanies()]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Restore failed');
    } finally {
      setRestoreExecuting(false);
    }
  };

  const findMatchingSwitchCompany = (backupComp?: BackupCompanyIdentity | null) => {
    if (!backupComp) return undefined;
    const byId = companies.find(
      (c) => backupComp.companyId && c.id === backupComp.companyId && c.id !== currentCompany?.id,
    );
    if (byId) return byId;
    if (!backupComp.shortCode) return undefined;
    return companies.find(
      (c) =>
        c.shortCode.toLowerCase() === backupComp.shortCode.toLowerCase() &&
        c.id !== currentCompany?.id,
    );
  };

  const handleVerifyLocalBackup = async (b: BackupRecord) => {
    setVerifyingBackupId(b.id);
    setRestorePath(b.path);
    try {
      await handleRestore(true, b.path);
    } finally {
      setVerifyingBackupId(null);
    }
  };

  const handleUploadLocalToDrive = async (b: BackupRecord) => {
    setUploadingBackupId(b.id);
    try {
      await googleDriveService.uploadBackup(b.path);
      toast.success(`Uploaded "${b.filename}" to Google Drive`);
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Google Drive upload failed');
    } finally {
      setUploadingBackupId(null);
    }
  };

  const handleTestDriveConnection = async () => {
    setTestingDrive(true);
    try {
      const st = await googleDriveService.testConnection();
      setDriveStatus(st);
      toast.success(`Google Drive connection healthy (${st.accountEmail || 'Authorized'})`);
      await refreshDriveFiles();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Drive connection test failed');
    } finally {
      setTestingDrive(false);
    }
  };

  const handleDownloadDriveBackup = async (f: GoogleDriveRemoteFile, verifyAfter: boolean) => {
    setDownloadingDriveId(f.id);
    try {
      const p = await googleDriveService.downloadBackup(f.locator, f.name);
      setRestorePath(p);
      toast.success(`Downloaded to ${p}`);
      if (verifyAfter) {
        await handleRestore(true, p);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Drive download failed');
    } finally {
      setDownloadingDriveId(null);
    }
  };

  const resetScheduleForm = () => {
    setEditingScheduleId(null);
    setSchedName('Nightly Vault Backup');
    setSchedCron('0 2 * * *');
    setSchedPreset('0 2 * * *');
    setSchedTimeZone(detectDefaultTimezone());
    setSchedDest('local');
    setSchedRetCount('7');
    setSchedRetDays('30');
    setSchedEnabled(true);
    setSchedNotes('');
  };

  const handleEditSchedule = (sc: BackupSchedule) => {
    setEditingScheduleId(sc.id);
    setSchedName(sc.name);
    setSchedCron(sc.cronExpr || '0 2 * * *');
    const matched = CRON_PRESETS.find((p) => p.value === (sc.cronExpr || '').trim());
    setSchedPreset(matched ? matched.value : '__custom__');
    setSchedTimeZone(sc.timeZone || detectDefaultTimezone());
    setSchedDest(sc.destination || 'local');
    setSchedRetCount(String(sc.retentionCount || 7));
    setSchedRetDays(String(sc.retentionDays || 30));
    setSchedEnabled(Boolean(sc.enabled));
    setSchedNotes(sc.notes || '');
  };

  const handleSaveSchedule = async () => {
    setSavingSchedule(true);
    try {
      await backupService.saveSchedule({
        id: editingScheduleId ?? undefined,
        name: schedName,
        cronExpr: schedCron,
        timeZone: schedTimeZone,
        destination: schedDest,
        retentionCount: Number(schedRetCount) || 7,
        retentionDays: Number(schedRetDays) || 30,
        enabled: schedEnabled,
        notes: schedNotes,
      });
      toast.success(editingScheduleId ? 'Backup schedule updated' : 'Backup schedule saved');
      resetScheduleForm();
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save schedule');
    } finally {
      setSavingSchedule(false);
    }
  };

  const handleToggleSchedule = async (sc: BackupSchedule, enabled: boolean) => {
    try {
      await backupService.toggleSchedule(sc.id, enabled);
      toast.success(enabled ? `Schedule "${sc.name}" enabled` : `Schedule "${sc.name}" paused`);
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to update schedule');
    }
  };

  const handleRunScheduleNow = async (sc: BackupSchedule) => {
    setRunningScheduleId(sc.id);
    try {
      const rec = await backupService.runScheduleNow(sc.id);
      if (rec.cloudStatus === 'failed') {
        toast.warning(`Local backup ${rec.filename} verified, but Google Drive upload failed: ${rec.cloudError}`);
      } else {
        toast.success(`Schedule "${sc.name}" ran successfully (${rec.filename})`);
      }
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Scheduled backup run failed');
      await loadAll();
    } finally {
      setRunningScheduleId(null);
    }
  };

  const handleConfirmDeleteLocal = async () => {
    if (!deleteLocalTarget) return;
    setDeletingLocal(true);
    try {
      await backupService.deleteBackupRecord(deleteLocalTarget.id, deleteLocalAlsoDisk);
      toast.success(`Deleted local backup "${deleteLocalTarget.filename}"`);
      setDeleteLocalTarget(null);
      await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to delete local backup');
    } finally {
      setDeletingLocal(false);
    }
  };

  const handleConfirmDeleteDrive = async () => {
    if (!deleteDriveTarget) return;
    setDeletingDrive(true);
    try {
      await googleDriveService.deleteBackup(deleteDriveTarget.locator);
      toast.success(`Deleted "${deleteDriveTarget.name}" from Google Drive`);
      setDeleteDriveTarget(null);
      if (driveStatus?.connected) {
        await refreshDriveFiles();
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to delete Google Drive backup');
    } finally {
      setDeletingDrive(false);
    }
  };

  const handleInspectLegacy = async () => {
    try {
      const res = await databaseAdminService.inspectLegacyDatabase({
        sourcePath: legacyPath,
        sourceKey: legacyKey || undefined,
      });
      setLegacyInspect(res);
      setLegacyReport(null);
      toast.success(res.keyValid ? 'Legacy database inspected cleanly' : 'Legacy inspection completed with warnings');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Legacy inspect failed');
    }
  };

  const handleMigrateLegacy = async (dryRun: boolean) => {
    try {
      const rep = await databaseAdminService.runLegacyMigration({
        sourcePath: legacyPath,
        sourceKey: legacyKey || undefined,
        dryRun,
      });
      setLegacyReport(rep);
      toast.success(dryRun ? 'Legacy dry-run parity verified' : 'Legacy migration committed cleanly');
      if (!dryRun) await loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Legacy migration failed');
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Database, Encrypted Backups &amp; Migration Console</h1>
          <p className="text-sm text-muted-foreground">
            SQLCipher administration, IMBK2 backups, Google Drive sync, chunked bulk ops, and legacy database migration.
          </p>
        </div>
        <div className="flex gap-2">
          <Button
            variant="outline"
            onClick={() =>
              databaseAdminService
                .runIntegrityAndVacuum()
                .then((msg) => toast.success(msg))
                .catch((e) => toast.error(e.message))
            }
          >
            Run Integrity &amp; VACUUM
          </Button>
          <Button variant="outline" disabled={loading} onClick={() => void loadAll()}>
            <RefreshCw className="mr-2 h-4 w-4" />
            Refresh
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-primary/25 bg-primary/5 px-3.5 py-2.5 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          <Building2 className="h-4 w-4 text-primary shrink-0" />
          <span className="font-semibold text-foreground">
            Active Company: {currentCompany?.name || 'Primary Company'}
          </span>
          <Badge variant="secondary">{currentCompany?.shortCode || 'PRIMARY'}</Badge>
          {currentCompany?.gstin && (
            <Badge variant="outline">GSTIN: {currentCompany.gstin}</Badge>
          )}
          {(stats?.databasePath || currentCompany?.databasePath) && (
            <span className="font-mono text-[11px] text-muted-foreground">
              DB: {getFileBasename(stats?.databasePath || currentCompany?.databasePath)}
            </span>
          )}
        </div>
        <span className="text-muted-foreground">
          Backups, Google Drive sync, and restores on this screen apply only to this company.
        </span>
      </div>

      {stats?.restoreLocked && (
        <div className="flex items-center gap-2 rounded-md border border-destructive bg-destructive/10 p-3 text-sm text-destructive">
          <ShieldAlert className="h-4 w-4" />
          <span>Global restore lock active: background jobs and mutating writes are paused.</span>
        </div>
      )}

      <Tabs
        value={activeTab}
        onValueChange={(v) => {
          setActiveTab(v);
          if (v === 'browse' && !browseData) {
            void loadBrowse();
          }
        }}
      >
        <TabsList className="flex flex-wrap">
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="browse">Browse / Edit</TabsTrigger>
          <TabsTrigger value="bulk">Bulk Operations</TabsTrigger>
          <TabsTrigger value="backup">Backups &amp; Drive</TabsTrigger>
          <TabsTrigger value="schedules">Schedules</TabsTrigger>
          <TabsTrigger value="legacy">Legacy Migration</TabsTrigger>
          <TabsTrigger value="roles">Roles</TabsTrigger>
          <TabsTrigger value="settings">Audit &amp; Settings</TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="space-y-4">
          <div className="grid gap-4 md:grid-cols-4">
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>SQLCipher Engine</CardDescription>
                <CardTitle className="text-lg">{stats?.cipherVersion || 'Checking...'}</CardTitle>
              </CardHeader>
              <CardContent className="text-xs text-muted-foreground">
                Journal: {stats?.journalMode?.toUpperCase() || 'WAL'} · FK: {stats?.foreignKeysOn ? 'ON' : 'OFF'}
              </CardContent>
            </Card>
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>Integrity Check</CardDescription>
                <CardTitle className="text-lg uppercase">{stats?.integrityCheck || '—'}</CardTitle>
              </CardHeader>
              <CardContent className="text-xs text-muted-foreground">
                Schema v{stats?.schemaVersion ?? 0}
              </CardContent>
            </Card>
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>Database Footprint</CardDescription>
                <CardTitle className="text-lg">
                  {stats ? `${(stats.fileSizeBytes / 1024).toFixed(1)} KB` : '—'}
                </CardTitle>
              </CardHeader>
              <CardContent className="text-xs text-muted-foreground">
                {stats?.pageCount ?? 0} pages ({stats?.pageSize ?? 4096} B/page)
              </CardContent>
            </Card>
            <Card>
              <CardHeader className="pb-2">
                <CardDescription>Credential Vault</CardDescription>
                <CardTitle className="text-lg">{hasSavedPass ? 'Passphrase Saved' : 'Manual Key'}</CardTitle>
              </CardHeader>
              <CardContent className="text-xs text-muted-foreground">
                Drive: {driveStatus?.connected ? driveStatus.accountEmail || 'Connected' : 'Disconnected'}
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardHeader>
              <CardTitle className="text-base">Live Table Inventory</CardTitle>
              <CardDescription>{stats?.databasePath}</CardDescription>
            </CardHeader>
            <CardContent>
              <div className="grid gap-2 sm:grid-cols-3 lg:grid-cols-4">
                {stats &&
                  Object.entries(stats.tableCounts).map(([tbl, count]) => (
                    <div key={tbl} className="flex items-center justify-between rounded-md border p-2.5 text-sm">
                      <span className="font-medium">{tbl}</span>
                      <div className="flex items-center gap-1.5">
                        <Badge variant="secondary">{count}</Badge>
                        {(stats.deletedCounts?.[tbl] ?? 0) > 0 && (
                          <Badge variant="outline">-{stats.deletedCounts[tbl]}</Badge>
                        )}
                      </div>
                    </div>
                  ))}
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="browse" className="space-y-4">
          <Card>
            <CardHeader className="pb-3">
              <div className="flex flex-wrap items-center gap-3">
                <Select
                  value={browseTable}
                  onValueChange={(v) => {
                    setBrowseTable(v);
                    setBrowsePage(1);
                    void loadBrowse(v, browseSearch, includeDeleted, 1);
                  }}
                >
                  <SelectTrigger className="w-56" aria-label="Select Table">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {tables.map((t) => (
                      <SelectItem key={t} value={t}>
                        {t}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Input
                  className="w-64"
                  placeholder="Filter rows..."
                  value={browseSearch}
                  onChange={(e) => setBrowseSearch(e.target.value)}
                />
                <div className="flex items-center gap-2 text-sm">
                  <Switch
                    checked={includeDeleted}
                    onCheckedChange={(v) => {
                      setIncludeDeleted(v);
                      void loadBrowse(browseTable, browseSearch, v, 1);
                    }}
                  />
                  <span>Include Deleted</span>
                </div>
                <Button onClick={() => void loadBrowse(browseTable, browseSearch, includeDeleted, 1)}>
                  Query
                </Button>
              </div>
            </CardHeader>
            <CardContent className="space-y-4">
              {browseData?.editable && (
                <div className="grid gap-2 rounded-md border bg-muted/30 p-3 md:grid-cols-4">
                  <Input
                    placeholder={`Row ${browseData.primaryKey}`}
                    value={editRowId}
                    onChange={(e) => setEditRowId(e.target.value)}
                  />
                  <Input
                    placeholder="Column name"
                    value={editCol}
                    onChange={(e) => setEditCol(e.target.value)}
                  />
                  <Input
                    placeholder="New value"
                    value={editVal}
                    onChange={(e) => setEditVal(e.target.value)}
                  />
                  <Button onClick={handleSaveCell}>Save Cell Edit</Button>
                </div>
              )}

              <div className="overflow-x-auto rounded-md border">
                <table className="w-full text-xs">
                  <thead className="bg-muted/50 text-left">
                    <tr>
                      {(browseData?.columns ?? []).slice(0, 8).map((c) => (
                        <th key={c} className="p-2 font-medium">
                          {c}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {(browseData?.rows ?? []).length === 0 ? (
                      <tr>
                        <td colSpan={8} className="p-4 text-center text-muted-foreground">
                          No rows found.
                        </td>
                      </tr>
                    ) : (
                      (browseData?.rows ?? []).map((row, idx) => (
                        <tr key={idx} className="border-t">
                          {(browseData?.columns ?? []).slice(0, 8).map((c) => (
                            <td key={c} className="max-w-[200px] truncate p-2">
                              {String(row[c] ?? '')}
                            </td>
                          ))}
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="bulk" className="space-y-4">
          {lastBulkResult?.undoToken && undoSecondsLeft > 0 && (
            <div className="flex items-center justify-between rounded-md border border-blue-500/40 bg-blue-50 p-3 text-sm dark:bg-blue-950/30">
              <span>
                Bulk soft-deleted {lastBulkResult.processedCount} row(s). Undo window expires in{' '}
                <strong>{undoSecondsLeft}s</strong>.
              </span>
              <Button size="sm" onClick={handleUndoBulk}>
                <RotateCcw className="mr-1.5 h-3.5 w-3.5" />
                Undo Bulk Delete
              </Button>
            </div>
          )}

          <Card>
            <CardHeader>
              <CardTitle className="text-base">Chunked Bulk Delete (Batch Size 500)</CardTitle>
              <CardDescription>
                Soft delete issues a 5-minute Undo Token; hard delete requires Security PIN &amp; DELETE confirmation if dependencies &gt; 5000.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              <div className="grid gap-3 md:grid-cols-2">
                <div className="space-y-1.5">
                  <Label>Target Table</Label>
                  <Select value={bulkTable} onValueChange={setBulkTable}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {['suppliers', 'items', 'shipments', 'invoices', 'boe_details', 'expenses'].map((t) => (
                        <SelectItem key={t} value={t}>
                          {t}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="flex items-end gap-2 pb-1">
                  <Switch checked={bulkHard} onCheckedChange={setBulkHard} />
                  <Label>Permanent Hard Delete (PIN required)</Label>
                </div>
              </div>

              <div className="space-y-1.5">
                <Label>Record IDs (comma or newline separated)</Label>
                <Input
                  placeholder="id-1, id-2, id-3"
                  value={bulkIdsRaw}
                  onChange={(e) => setBulkIdsRaw(e.target.value)}
                />
              </div>

              {bulkHard && (
                <div className="grid gap-3 md:grid-cols-2">
                  <Input
                    type="password"
                    placeholder="Security PIN / Admin Password"
                    value={bulkPin}
                    onChange={(e) => setBulkPin(e.target.value)}
                  />
                  <Input
                    placeholder="Type DELETE if dependencies > 5000"
                    value={bulkHighConfirm}
                    onChange={(e) => setBulkHighConfirm(e.target.value)}
                  />
                </div>
              )}

              <Button variant={bulkHard ? 'destructive' : 'default'} onClick={handleBulkDelete}>
                Execute Bulk {bulkHard ? 'Hard' : 'Soft'} Delete
              </Button>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="backup" className="space-y-4">
          {backupHealth && (
            <div
              className={`flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3.5 text-xs ${
                backupHealth.status === 'CRITICAL'
                  ? 'border-destructive/40 bg-destructive/10 text-destructive'
                  : backupHealth.status === 'WARNING'
                    ? 'border-amber-500/40 bg-amber-500/10 text-amber-200'
                    : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-200'
              }`}
            >
              <div className="flex items-start gap-2.5">
                {backupHealth.status === 'HEALTHY' ? (
                  <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" />
                ) : (
                  <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0" />
                )}
                <div className="space-y-0.5">
                  <div className="flex flex-wrap items-center gap-2 font-semibold">
                    <Badge
                      variant={
                        backupHealth.status === 'CRITICAL'
                          ? 'destructive'
                          : backupHealth.status === 'WARNING'
                            ? 'outline'
                            : 'secondary'
                      }
                    >
                      {backupHealth.status}
                    </Badge>
                    <span>{backupHealth.message}</span>
                  </div>
                  <div className="text-muted-foreground">
                    Verified: <strong>{backupHealth.verifiedBackups}</strong> · Failed:{' '}
                    <strong>{backupHealth.failedBackups}</strong>
                    {backupHealth.lastBackupTime && (
                      <>
                        {' '}
                        · Last: <strong>{backupHealth.lastBackupFilename}</strong> ({formatDateTime(backupHealth.lastBackupTime)})
                      </>
                    )}
                  </div>
                  {backupsDir && (
                    <div className="flex items-center gap-1.5 text-muted-foreground">
                      <FolderOpen className="h-3.5 w-3.5 shrink-0" />
                      <span className="truncate font-mono text-[11px]">{backupsDir}</span>
                      <Button
                        size="sm"
                        variant="ghost"
                        className="h-5 px-1.5 text-[11px]"
                        onClick={() => {
                          navigator.clipboard.writeText(backupsDir);
                          toast.success('Backups folder path copied');
                        }}
                      >
                        <Copy className="h-3 w-3" />
                      </Button>
                    </div>
                  )}
                </div>
              </div>
              {!hasSavedPass && schedules.some((s) => s.enabled) && (
                <div className="rounded border border-amber-500/40 bg-background/60 px-2.5 py-1.5 text-[11px] text-amber-200">
                  Scheduled backups are active without a saved passphrase (using machine DB key; save a passphrase + export <code>.imkey</code> for cross-PC recovery).
                </div>
              )}
            </div>
          )}

          <div className="grid gap-4 md:grid-cols-2">
            <Card>
              <CardHeader>
                <div className="flex items-center justify-between gap-2">
                  <CardTitle className="flex items-center gap-2 text-base">
                    <Database className="h-4 w-4" /> Create Encrypted IMBK2 Backup
                  </CardTitle>
                  <Badge variant={hasSavedPass ? 'secondary' : 'outline'}>
                    {hasSavedPass ? 'Vault Passphrase Saved' : 'Manual Passphrase'}
                  </Badge>
                </div>
                <CardDescription>
                  Hot VACUUM INTO snapshot for{' '}
                  <strong>
                    {currentCompany?.name || 'Primary Company'} ({currentCompany?.shortCode || 'PRIMARY'})
                  </strong>{' '}
                  encrypted with AES-256-GCM + .sha256 sidecar in its dedicated folder.
                </CardDescription>
              </CardHeader>
              <CardContent className="space-y-3">
                <Input
                  type="password"
                  placeholder={hasSavedPass ? 'Leave blank to use Credential Manager passphrase' : 'Encryption Passphrase'}
                  value={backupPass}
                  onChange={(e) => setBackupPass(e.target.value)}
                />
                <div className="grid gap-2 sm:grid-cols-2">
                  <Select value={backupDest} onValueChange={setBackupDest}>
                    <SelectTrigger aria-label="Backup Destination">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="local">Local Disk Only</SelectItem>
                      <SelectItem value="gdrive" disabled={!driveStatus?.connected}>
                        Local + Upload to Google Drive{!driveStatus?.connected ? ' (Connect Drive first)' : ''}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Input
                    placeholder="Backup notes (optional)"
                    value={backupNotes}
                    onChange={(e) => setBackupNotes(e.target.value)}
                  />
                </div>
                <div className="flex items-center gap-2 text-sm">
                  <Switch checked={savePassToKeyring} onCheckedChange={setSavePassToKeyring} />
                  <span>Remember passphrase in Windows Credential Manager</span>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Button disabled={creatingBackup} onClick={() => void handleCreateBackup()}>
                    {creatingBackup && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                    {creatingBackup
                      ? backupDest === 'gdrive'
                        ? 'Backing up & Uploading...'
                        : 'Creating Backup...'
                      : 'Create IMBK2 Backup'}
                  </Button>
                  {backupPass.trim() && (
                    <Button type="button" size="sm" variant="outline" onClick={() => void handleSavePassphraseOnly()}>
                      Save Passphrase
                    </Button>
                  )}
                  {hasSavedPass && (
                    <Button type="button" size="sm" variant="ghost" onClick={() => void handleClearPassphrase()}>
                      Clear Saved Key
                    </Button>
                  )}
                </div>
              </CardContent>
            </Card>

            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2 text-base">
                  <FileKey2 className="h-4 w-4" /> Restore Backup &amp; .imkey Vault
                </CardTitle>
                <CardDescription>Verify integrity &amp; foreign keys in dry-run before atomic live restore.</CardDescription>
              </CardHeader>
              <CardContent className="space-y-3">
                <Input
                  placeholder="Path to .imbk2 / .imbk1 archive (or click Use for Restore below)"
                  value={restorePath}
                  onChange={(e) => setRestorePath(e.target.value)}
                />
                <Input
                  type="password"
                  placeholder="Archive passphrase (optional if saved)"
                  value={restorePass}
                  onChange={(e) => setRestorePass(e.target.value)}
                />
                <div className="flex items-center gap-2 text-sm">
                  <Switch checked={verifySidecar} onCheckedChange={setVerifySidecar} />
                  <span>Enforce .sha256 sidecar checksum</span>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button variant="outline" onClick={() => void handleRestore(true)}>
                    Dry-Run Verify
                  </Button>
                  <Button
                    variant="destructive"
                    disabled={restoreVerifying}
                    onClick={() => void handleInitiateLiveRestore()}
                  >
                    {restoreVerifying && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                    Execute Live Restore
                  </Button>
                </div>

                {restoreSummary && (
                  <div className="space-y-2 rounded border bg-muted/40 p-2.5 text-xs">
                    <div>
                      Format: <strong>{restoreSummary.backupFormat}</strong> · Integrity:{' '}
                      <strong>{restoreSummary.integrityCheck}</strong> · FK:{' '}
                      <strong>{restoreSummary.foreignKeysOk ? 'OK' : 'FAIL'}</strong>
                    </div>
                    <div>Total Rows Verified: {restoreSummary.totalRows}</div>
                    {restoreSummary.companyMatchStatus && (
                      <div
                        className={`rounded border p-2 ${
                          restoreSummary.companyMatchStatus === 'MATCH'
                            ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200'
                            : restoreSummary.companyMatchStatus === 'MISMATCH'
                              ? 'border-destructive/50 bg-destructive/15 text-destructive'
                              : 'border-amber-500/40 bg-amber-500/10 text-amber-200'
                        }`}
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2 font-semibold">
                          <span>
                            Company Check:{' '}
                            {restoreSummary.companyMatchStatus === 'MATCH'
                              ? `Verified Match (${restoreSummary.backupCompany?.name || currentCompany?.name} · ${restoreSummary.backupCompany?.shortCode || currentCompany?.shortCode})`
                              : restoreSummary.companyMatchStatus === 'MISMATCH'
                                ? 'Company Mismatch Detected'
                                : 'Legacy Untagged Backup'}
                          </span>
                          {restoreSummary.companyMatchStatus !== 'MATCH' &&
                            (() => {
                              const matchComp = findMatchingSwitchCompany(restoreSummary.backupCompany);
                              if (!matchComp) return null;
                              return (
                                <Button
                                  size="sm"
                                  variant="outline"
                                  className="h-6 px-2 text-[11px]"
                                  onClick={() => void switchCompany(matchComp.id)}
                                >
                                  <ArrowLeftRight className="mr-1 h-3 w-3" />
                                  Switch to {matchComp.name}
                                </Button>
                              );
                            })()}
                        </div>
                        {restoreSummary.companyMismatchReason && (
                          <div className="mt-1 text-[11px]">{restoreSummary.companyMismatchReason}</div>
                        )}
                      </div>
                    )}
                    {restoreSummary.safetyBackupPath && (
                      <div className="truncate">Safety Backup: {restoreSummary.safetyBackupPath}</div>
                    )}
                  </div>
                )}

                <div className="border-t pt-3 space-y-2">
                  <div className="flex items-center gap-1.5 text-xs font-medium">
                    <KeyRound className="h-3.5 w-3.5" /> Key File (.imkey) Export / Import
                  </div>
                  <div className="grid gap-2 sm:grid-cols-2">
                    <Input
                      placeholder="Path for .imkey bundle"
                      value={imkeyPath}
                      onChange={(e) => setImkeyPath(e.target.value)}
                    />
                    <Input
                      type="password"
                      placeholder="Transport passphrase"
                      value={imkeyTransportPass}
                      onChange={(e) => setImkeyTransportPass(e.target.value)}
                    />
                  </div>
                  <div className="flex gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        backupService
                          .exportIMKey(imkeyPath, backupPass, imkeyTransportPass)
                          .then((r) => {
                            setImkeyPath(r.filePath);
                            toast.success(`Exported ${r.filePath}`);
                          })
                          .catch((e) => toast.error(e.message))
                      }
                    >
                      Export .imkey
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        backupService
                          .importIMKey(imkeyPath, imkeyTransportPass)
                          .then(() => {
                            toast.success('Imported backup passphrase into Credential Manager');
                            void loadAll();
                          })
                          .catch((e) => toast.error(e.message))
                      }
                    >
                      Import .imkey
                    </Button>
                  </div>
                </div>
              </CardContent>
            </Card>
          </div>

          <Card>
            <CardHeader>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <CardTitle className="flex items-center gap-2 text-base">
                    <Cloud className="h-4 w-4" /> Google Drive Cloud Sync ({driveStatus?.folderName || 'ImportManagerBackups'})
                  </CardTitle>
                  <CardDescription>
                    Loopback OAuth2 (<code>127.0.0.1:8765</code>) · Retains up to {driveStatus?.retentionLimit ?? 30} encrypted cloud archives.
                  </CardDescription>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <Badge variant="outline">Scoped to {currentCompany?.shortCode || 'PRIMARY'}</Badge>
                  <Badge variant={driveStatus?.hasClientConfig ? 'secondary' : 'outline'}>
                    {driveStatus?.hasClientConfig ? 'OAuth Client Saved' : 'Client Config Needed'}
                  </Badge>
                  {driveStatus?.connected && (
                    <Badge
                      variant={driveStatus.tokenStatus === 'expired' ? 'destructive' : 'secondary'}
                    >
                      {driveStatus.tokenStatus === 'expired'
                        ? 'Session Expired'
                        : driveStatus.tokenStatus === 'refreshable'
                          ? 'Auto-Refresh Ready'
                          : 'Token Active'}
                    </Badge>
                  )}
                </div>
              </div>
            </CardHeader>
            <CardContent className="space-y-3">
              {!driveStatus?.connected ? (
                <div className="space-y-2">
                  <div className="grid gap-2 md:grid-cols-3">
                    <Input
                      placeholder={
                        driveStatus?.hasClientConfig
                          ? 'Client ID saved (enter new to replace)'
                          : 'Google OAuth Client ID'
                      }
                      value={gdriveClientId}
                      onChange={(e) => setGdriveClientId(e.target.value)}
                    />
                    <Input
                      type="password"
                      placeholder={
                        driveStatus?.hasClientConfig
                          ? 'Client Secret saved (enter new to replace)'
                          : 'Google OAuth Client Secret'
                      }
                      value={gdriveClientSecret}
                      onChange={(e) => setGdriveClientSecret(e.target.value)}
                    />
                    <div className="flex gap-2">
                      <Button
                        variant="outline"
                        onClick={() =>
                          googleDriveService
                            .saveClientConfig({ clientId: gdriveClientId, clientSecret: gdriveClientSecret })
                            .then(() => {
                              toast.success('OAuth client saved');
                              void loadAll();
                            })
                            .catch((e) => toast.error(e.message))
                        }
                      >
                        Save Client
                      </Button>
                      <Button
                        onClick={() =>
                          googleDriveService
                            .startOAuthFlow()
                            .then((url) => {
                              setGdriveAuthUrl(url);
                              openExternalURL(url)
                                .then(() => toast.info('Opened Google sign-in in your default browser'))
                                .catch(() => toast.info('OAuth listener ready. Click "Open in Browser" below.'));
                            })
                            .catch((e) => toast.error(e.message))
                        }
                      >
                        Connect Drive
                      </Button>
                    </div>
                  </div>
                </div>
              ) : (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded border p-2.5 text-sm">
                  <div className="space-y-0.5">
                    <div>
                      Connected as <strong>{driveStatus.accountEmail || 'Authorized Account'}</strong>
                    </div>
                    {driveStatus.tokenExpiry && (
                      <div className="text-xs text-muted-foreground">
                        Access token expiry: {formatDateTime(driveStatus.tokenExpiry)}
                      </div>
                    )}
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={testingDrive}
                      onClick={() => void handleTestDriveConnection()}
                    >
                      {testingDrive && <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />}
                      Test Connection
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={loadingDriveFiles}
                      onClick={() => void refreshDriveFiles()}
                    >
                      <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${loadingDriveFiles ? 'animate-spin' : ''}`} />
                      Refresh Files
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        googleDriveService
                          .disconnect()
                          .then(() => {
                            setDriveStatus(null);
                            setDriveFiles([]);
                            setDriveError(null);
                            driveFilesLoadedRef.current = false;
                            setGdriveAuthUrl('');
                            setGdriveAuthCode('');
                            toast.success('Disconnected from Google Drive');
                            void loadAll();
                          })
                          .catch((e) => toast.error(e.message))
                      }
                    >
                      Disconnect
                    </Button>
                  </div>
                </div>
              )}

              {gdriveAuthUrl && (
                <div className="space-y-3 rounded-lg border border-border/80 bg-muted/30 p-3.5 text-xs">
                  <div className="rounded-md border border-amber-500/40 bg-amber-500/10 p-2.5 text-xs text-amber-200">
                    <div className="flex items-start gap-2">
                      <AlertTriangle className="h-4 w-4 shrink-0 text-amber-400 mt-0.5" />
                      <div className="space-y-0.5">
                        <p className="font-semibold text-amber-300">Action Required on Google Consent Screen:</p>
                        <p className="text-slate-300">
                          Make sure to <strong>check the checkbox</strong> next to <strong>&quot;See, edit, create, and delete all your Google Drive files&quot;</strong> before clicking Continue, otherwise backups cannot be uploaded.
                        </p>
                      </div>
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      size="sm"
                      type="button"
                      onClick={() => openExternalURL(gdriveAuthUrl).catch((e) => toast.error(e.message))}
                    >
                      <ExternalLink className="mr-1.5 h-3.5 w-3.5" />
                      Open in Browser
                    </Button>
                    <Button
                      size="sm"
                      variant="outline"
                      type="button"
                      onClick={() => {
                        navigator.clipboard.writeText(gdriveAuthUrl);
                        toast.success('Auth URL copied to clipboard');
                      }}
                    >
                      <Copy className="mr-1.5 h-3.5 w-3.5" />
                      Copy Auth Link
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      type="button"
                      onClick={() => setGdriveAuthUrl('')}
                    >
                      Cancel
                    </Button>
                  </div>

                  <div className="space-y-1">
                    <Label className="text-[11px] text-muted-foreground">Full Authentication URL:</Label>
                    <Input
                      readOnly
                      value={gdriveAuthUrl}
                      className="font-mono text-[11px] select-all bg-background"
                      onClick={(e) => (e.target as HTMLInputElement).select()}
                    />
                  </div>

                  <div className="space-y-1.5 pt-1">
                    <Label className="text-[11px] text-muted-foreground">Manual Fallback (if browser does not auto-redirect):</Label>
                    <div className="flex gap-2">
                      <Input
                        placeholder="Paste auth code if manual fallback needed"
                        value={gdriveAuthCode}
                        onChange={(e) => setGdriveAuthCode(e.target.value)}
                        className="text-xs"
                      />
                      <Button
                        size="sm"
                        type="button"
                        onClick={() =>
                          googleDriveService
                            .completeOAuthCode(gdriveAuthCode, '')
                            .then((st) => {
                              setGdriveAuthUrl('');
                              setGdriveAuthCode('');
                              setDriveStatus(st);
                              toast.success('Connected to Google Drive');
                              void loadAll();
                            })
                            .catch((e) => toast.error(e.message))
                        }
                      >
                        Exchange Code
                      </Button>
                    </div>
                  </div>
                </div>
              )}

              {driveStatus?.connected && loadingDriveFiles && driveFiles.length === 0 && (
                <div className="flex items-center gap-2 rounded border p-3 text-xs text-muted-foreground">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" /> Loading backups from Google Drive...
                </div>
              )}

              {driveStatus?.connected && !loadingDriveFiles && driveError && (
                <div
                  role="alert"
                  className="flex flex-wrap items-center justify-between gap-2 rounded border border-destructive/40 bg-destructive/10 p-3 text-xs text-destructive"
                >
                  <div className="flex items-center gap-2">
                    <AlertTriangle className="h-4 w-4 shrink-0" />
                    <span>{driveError}</span>
                  </div>
                  <Button size="sm" variant="outline" onClick={() => void refreshDriveFiles()}>
                    <RefreshCw className="mr-1 h-3.5 w-3.5" />
                    Retry
                  </Button>
                </div>
              )}

              {driveStatus?.connected && !loadingDriveFiles && !driveError && driveFiles.length === 0 && (
                <div className="rounded border border-dashed p-3 text-xs text-muted-foreground">
                  No backups found in Google Drive folder &quot;{driveStatus.folderName}&quot; yet. Create a backup with Google Drive destination or click &quot;Sync Drive&quot; on any local backup below.
                </div>
              )}

              {driveFiles.length > 0 && (
                <div className="space-y-1.5">
                  {driveFiles.map((f) => (
                    <div key={f.id} className="flex flex-wrap items-center justify-between gap-2 rounded border px-2.5 py-2 text-xs">
                      <div className="space-y-0.5">
                        <div className="font-medium">{f.name}</div>
                        <div className="text-muted-foreground">
                          {formatBytes(f.sizeBytes)} · Uploaded: {formatDateTime(f.createdTime)} · <code>{f.locator}</code>
                        </div>
                      </div>
                      <div className="flex flex-wrap gap-1.5">
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={downloadingDriveId === f.id}
                          onClick={() => void handleDownloadDriveBackup(f, true)}
                        >
                          {downloadingDriveId === f.id ? (
                            <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <CheckCircle2 className="mr-1 h-3.5 w-3.5" />
                          )}
                          Download &amp; Verify
                        </Button>
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={downloadingDriveId === f.id}
                          onClick={() => void handleDownloadDriveBackup(f, false)}
                        >
                          <HardDriveDownload className="mr-1 h-3.5 w-3.5" />
                          Download
                        </Button>
                        <Button
                          size="sm"
                          variant="outline"
                          className="text-destructive hover:bg-destructive/10 hover:text-destructive border-destructive/30"
                          onClick={() => setDeleteDriveTarget(f)}
                        >
                          <Trash2 className="mr-1 h-3.5 w-3.5" />
                          Delete
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <div className="flex items-center justify-between gap-3">
                <div>
                  <CardTitle className="flex items-center gap-2 text-base">
                    <Smartphone className="h-4 w-4 text-emerald-400" /> Mobile Companion Sync Server (Opt-In)
                  </CardTitle>
                  <CardDescription>
                    Direct Wi-Fi synchronization for your Android companion app on port 8766. Off by default; enable only when syncing on a trusted LAN.
                  </CardDescription>
                </div>
                <div className="flex items-center gap-2">
                  <Label htmlFor="mobile-sync-toggle" className="text-xs text-muted-foreground">
                    {mobileSyncInfo?.isRunning ? 'Enabled' : 'Disabled'}
                  </Label>
                  <Switch
                    id="mobile-sync-toggle"
                    checked={Boolean(mobileSyncInfo?.isRunning)}
                    disabled={togglingMobileSync}
                    onCheckedChange={async (checked) => {
                      setTogglingMobileSync(true);
                      try {
                        const info = await mobileSyncService.setEnabled(checked);
                        setMobileSyncInfo(info);
                        toast.success(info.isRunning ? 'Mobile Companion Sync Server enabled' : 'Mobile Companion Sync Server disabled');
                      } catch (err) {
                        toast.error(err instanceof Error ? err.message : 'Failed to toggle Mobile Companion Sync');
                      } finally {
                        setTogglingMobileSync(false);
                      }
                    }}
                  />
                </div>
              </div>
            </CardHeader>
            <CardContent className="space-y-3">
              {mobileSyncInfo?.isRunning ? (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
                  <div className="space-y-1">
                    <div className="flex items-center gap-2 font-semibold text-emerald-300">
                      <span className="flex h-2 w-2 rounded-full bg-emerald-400 animate-pulse" />
                      Companion Sync Server Active:{' '}
                      <code className="rounded bg-black/40 px-1.5 py-0.5 font-mono text-emerald-200">
                        {mobileSyncInfo.addresses?.[0] || `http://<desktop-ip>:${mobileSyncInfo.port || 8766}`}
                      </code>
                    </div>
                    <p className="text-muted-foreground">
                      Connect on your Android device using your <strong>Desktop Username / Email</strong> and <strong>Password</strong>.
                    </p>
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    className="border-emerald-500/40 text-emerald-300 hover:bg-emerald-500/20"
                    onClick={() => {
                      const targetUrl = mobileSyncInfo.addresses?.[0] || `http://192.168.1.100:${mobileSyncInfo.port || 8766}`;
                      navigator.clipboard.writeText(targetUrl);
                      toast.success(`Sync address copied (${targetUrl})`);
                    }}
                  >
                    <Copy className="mr-1.5 h-3.5 w-3.5" /> Copy Sync URL
                  </Button>
                </div>
              ) : (
                <div className="rounded border border-border/60 bg-muted/30 p-3 text-xs text-muted-foreground">
                  Mobile Companion Sync Server is currently <strong>disabled</strong>. Turn on the switch above only while syncing over your local network.
                </div>
              )}

              <div className="rounded-md border p-3 text-xs text-muted-foreground space-y-1 bg-muted/20">
                <p className="font-medium text-foreground">How to sync with Android without Google Drive:</p>
                <ol className="list-decimal pl-4 space-y-0.5">
                  <li>Ensure your PC and phone are on the same trusted Wi-Fi network, and enable the switch above.</li>
                  <li>In the Android app, select <strong>&quot;Email &amp; Password&quot;</strong> in Sync &amp; Backup settings.</li>
                  <li>Enter your PC&apos;s IP address (e.g. <code>http://192.168.1.X:8766</code>), your username/email, and password.</li>
                  <li>Tap <strong>&quot;Connect &amp; Sync Live Data&quot;</strong> — then disable the switch when done.</li>
                </ol>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle className="text-base">Local Backup History</CardTitle>
              <CardDescription>Verified IMBK2 snapshots stored locally with SHA-256 sidecar checksums and cloud sync tracking.</CardDescription>
            </CardHeader>
            <CardContent className="space-y-2">
              {backups.length === 0 ? (
                <p className="text-sm text-muted-foreground">No backups recorded yet.</p>
              ) : (
                backups.map((b) => (
                  <div key={b.id} className="flex flex-wrap items-center justify-between gap-2 rounded border p-2.5 text-xs">
                    <div className="space-y-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium">{b.filename}</span>
                        <Badge variant={b.status === 'failed' ? 'destructive' : 'secondary'}>
                          {b.status || 'completed'}
                        </Badge>
                        {b.sidecarExists && <Badge variant="outline">.sha256</Badge>}
                        {b.cloudStatus === 'synced' && <Badge variant="secondary">Drive Synced</Badge>}
                        {b.cloudStatus === 'failed' && <Badge variant="destructive">Drive Failed</Badge>}
                        {b.scheduleId ? <Badge variant="outline">Scheduled #{b.scheduleId}</Badge> : null}
                      </div>
                      <div className="text-muted-foreground">
                        {formatBytes(b.sizeBytes)} · {formatDateTime(b.createdAt)} · by {b.createdBy || 'system'}
                        {b.sha256 ? ` · SHA256 ${b.sha256.slice(0, 12)}...` : ''}
                      </div>
                      {b.path && <div className="text-muted-foreground truncate max-w-2xl">{b.path}</div>}
                      {b.notes && <div className="text-muted-foreground italic">Note: {b.notes}</div>}
                      {b.errorMessage && <div className="text-destructive">Error: {b.errorMessage}</div>}
                      {b.cloudError && <div className="text-amber-300">Cloud sync error: {b.cloudError}</div>}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {b.path && b.status !== 'failed' && (
                        <>
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={verifyingBackupId === b.id}
                            onClick={() => void handleVerifyLocalBackup(b)}
                          >
                            {verifyingBackupId === b.id && <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />}
                            Verify
                          </Button>
                          <Button size="sm" variant="outline" onClick={() => setRestorePath(b.path)}>
                            Use for Restore
                          </Button>
                        </>
                      )}
                      {driveStatus?.connected && b.path && b.status !== 'failed' && (
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={uploadingBackupId === b.id}
                          onClick={() => void handleUploadLocalToDrive(b)}
                        >
                          {uploadingBackupId === b.id ? (
                            <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <Upload className="mr-1 h-3.5 w-3.5" />
                          )}
                          {b.cloudStatus === 'synced' ? 'Re-Sync Drive' : 'Sync Drive'}
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="outline"
                        className="text-destructive hover:bg-destructive/10 hover:text-destructive border-destructive/30"
                        onClick={() => {
                          setDeleteLocalAlsoDisk(true);
                          setDeleteLocalTarget(b);
                        }}
                      >
                        <Trash2 className="mr-1 h-3.5 w-3.5" />
                        Delete
                      </Button>
                    </div>
                  </div>
                ))
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="schedules" className="space-y-4">
          <div className="rounded-lg border border-primary/20 bg-primary/5 p-4 text-xs space-y-2">
            <div className="flex items-center gap-2 font-semibold text-primary">
              <ShieldAlert className="h-4 w-4" />
              <span>Disaster Recovery Safety Invariants</span>
            </div>
            <ul className="list-disc pl-5 space-y-1 text-muted-foreground">
              <li><strong>Offline Startup Catch-Up:</strong> If the computer was shut down when a schedule was due, the scheduler automatically detects the missed run and triggers it upon startup.</li>
              <li><strong>Zero-Data-Loss Pruning Guard:</strong> Retention pruning scopes to scheduled backups only (preserving manual backups) and <em>never</em> deletes the sole/latest verified recovery point.</li>
              <li><strong>SHA-256 + SQLite Header Validation:</strong> Scheduled backups verify sidecar checksums and decryptability before advancing schedule checkpoints or uploading to Google Drive.</li>
            </ul>
          </div>

          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2 text-base">
                <CalendarClock className="h-4 w-4" />
                {editingScheduleId ? 'Edit Automated Backup Schedule' : 'Automated Backup Schedules'}
              </CardTitle>
              <CardDescription>
                Configure cron frequency, timezone, destination (Local or Local + Google Drive), and count/day retention limits.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="grid gap-3 md:grid-cols-3">
                <div className="space-y-1.5">
                  <Label>Schedule Name</Label>
                  <Input placeholder="Schedule Name" value={schedName} onChange={(e) => setSchedName(e.target.value)} />
                </div>
                <div className="space-y-1.5">
                  <Label>Frequency Preset</Label>
                  <Select
                    value={schedPreset}
                    onValueChange={(val) => {
                      setSchedPreset(val);
                      if (val !== '__custom__') {
                        setSchedCron(val);
                      }
                    }}
                  >
                    <SelectTrigger aria-label="Schedule Frequency">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {CRON_PRESETS.map((p) => (
                        <SelectItem key={p.value} value={p.value}>
                          {p.label}
                        </SelectItem>
                      ))}
                      <SelectItem value="__custom__">Custom Cron Expression...</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label>Cron Expression (5-field)</Label>
                  <Input
                    placeholder="0 2 * * *"
                    value={schedCron}
                    onChange={(e) => {
                      const v = e.target.value;
                      setSchedCron(v);
                      const matched = CRON_PRESETS.find((p) => p.value === v.trim());
                      setSchedPreset(matched ? matched.value : '__custom__');
                    }}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label>Time Zone</Label>
                  <Select value={schedTimeZone} onValueChange={setSchedTimeZone}>
                    <SelectTrigger aria-label="Schedule Time Zone">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {Array.from(new Set([detectDefaultTimezone(), schedTimeZone, ...COMMON_TIMEZONES].filter(Boolean))).map((tz) => (
                        <SelectItem key={tz} value={tz}>
                          {tz}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label>Destination</Label>
                  <Select value={schedDest} onValueChange={setSchedDest}>
                    <SelectTrigger aria-label="Schedule Destination">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="local">Local Disk Only</SelectItem>
                      <SelectItem value="gdrive">Local + Google Drive Cloud</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div className="space-y-1.5">
                    <Label>Keep Count</Label>
                    <Input
                      type="number"
                      min={1}
                      placeholder="7"
                      value={schedRetCount}
                      onChange={(e) => setSchedRetCount(e.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label>Max Days</Label>
                    <Input
                      type="number"
                      min={1}
                      placeholder="30"
                      value={schedRetDays}
                      onChange={(e) => setSchedRetDays(e.target.value)}
                    />
                  </div>
                </div>
              </div>

              <div className="grid gap-3 md:grid-cols-3 items-end">
                <div className="md:col-span-2 space-y-1.5">
                  <Label>Notes (optional)</Label>
                  <Input
                    placeholder="e.g. Nightly encrypted vault sync"
                    value={schedNotes}
                    onChange={(e) => setSchedNotes(e.target.value)}
                  />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-sm">
                    <Switch checked={schedEnabled} onCheckedChange={setSchedEnabled} />
                    <span>Enabled</span>
                  </div>
                  <div className="flex gap-2">
                    {editingScheduleId && (
                      <Button type="button" variant="outline" onClick={resetScheduleForm}>
                        Cancel
                      </Button>
                    )}
                    <Button disabled={savingSchedule} onClick={() => void handleSaveSchedule()}>
                      {savingSchedule && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                      {editingScheduleId ? 'Update Schedule' : 'Add Schedule'}
                    </Button>
                  </div>
                </div>
              </div>

              {schedDest === 'gdrive' && !driveStatus?.connected && (
                <div className="rounded border border-amber-500/40 bg-amber-500/10 p-2.5 text-xs text-amber-200">
                  Google Drive is currently disconnected. Local backups will still succeed, but cloud uploads will fail until you connect Google Drive in the Backups &amp; Drive tab.
                </div>
              )}

              <div className="space-y-2 pt-2">
                {schedules.length === 0 ? (
                  <p className="text-sm text-muted-foreground">No automated backup schedules configured yet.</p>
                ) : (
                  schedules.map((sc) => (
                    <div key={sc.id} className="flex flex-wrap items-center justify-between gap-3 rounded border p-3 text-sm">
                      <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-medium">{sc.name}</span>
                          <Badge variant={sc.enabled ? 'secondary' : 'outline'}>
                            {sc.enabled ? 'Enabled' : 'Paused'}
                          </Badge>
                          <Badge variant="outline">
                            {sc.destination === 'gdrive' || sc.destination === 'both' ? 'Local + Google Drive' : 'Local Only'}
                          </Badge>
                          {sc.lastStatus && (
                            <Badge
                              variant={
                                sc.lastStatus === 'completed'
                                  ? 'secondary'
                                  : sc.lastStatus === 'partial'
                                    ? 'outline'
                                    : 'destructive'
                              }
                            >
                              Last: {sc.lastStatus}
                            </Badge>
                          )}
                        </div>
                        <div className="text-xs text-muted-foreground">
                          {describeCronPreset(sc.cronExpr)} · <code>{sc.cronExpr}</code> ({sc.timeZone || 'UTC'}) · Keep{' '}
                          {sc.retentionCount} backups / {sc.retentionDays} days
                        </div>
                        <div className="text-xs text-muted-foreground">
                          Last run: <strong>{formatDateTime(sc.lastRun)}</strong> · Next run:{' '}
                          <strong>{formatDateTime(sc.nextRun)}</strong>
                        </div>
                        {sc.lastError && (
                          <div className="text-xs text-destructive">
                            Last error ({sc.consecutiveFailures} failure{sc.consecutiveFailures === 1 ? '' : 's'}): {sc.lastError}
                          </div>
                        )}
                      </div>
                      <div className="flex flex-wrap items-center gap-2">
                        <Switch
                          checked={sc.enabled}
                          aria-label={`Toggle ${sc.name}`}
                          onCheckedChange={(checked) => void handleToggleSchedule(sc, checked)}
                        />
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={runningScheduleId === sc.id}
                          onClick={() => void handleRunScheduleNow(sc)}
                        >
                          {runningScheduleId === sc.id ? (
                            <Loader2 className="mr-1 h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <Play className="mr-1 h-3.5 w-3.5" />
                          )}
                          Run Now
                        </Button>
                        <Button size="sm" variant="outline" onClick={() => handleEditSchedule(sc)}>
                          <Pencil className="mr-1 h-3.5 w-3.5" />
                          Edit
                        </Button>
                        <Button
                          size="sm"
                          variant="destructive"
                          onClick={() =>
                            backupService
                              .deleteSchedule(sc.id)
                              .then(() => {
                                toast.success(`Removed schedule "${sc.name}"`);
                                void loadAll();
                              })
                              .catch((e) => toast.error(e.message))
                          }
                        >
                          Remove
                        </Button>
                      </div>
                    </div>
                  ))
                )}
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="legacy" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2 text-base">
                <History className="h-4 w-4" /> Non-Destructive Legacy Database Migration Utility
              </CardTitle>
              <CardDescription>
                Inspect legacy Tauri/SQLite databases read-only, validate schema &amp; financial parity in dry-run, and import safely without modifying the original .db file.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-3">
              <div className="grid gap-2 md:grid-cols-3">
                <Input
                  placeholder="Path to legacy import_manager.db"
                  value={legacyPath}
                  onChange={(e) => setLegacyPath(e.target.value)}
                />
                <Input
                  type="password"
                  placeholder="Legacy SQLCipher key (leave blank if plaintext)"
                  value={legacyKey}
                  onChange={(e) => setLegacyKey(e.target.value)}
                />
                <div className="flex gap-2">
                  <Button variant="outline" onClick={handleInspectLegacy}>
                    Inspect DB
                  </Button>
                  <Button variant="outline" onClick={() => void handleMigrateLegacy(true)}>
                    Dry-Run Parity
                  </Button>
                  <Button onClick={() => void handleMigrateLegacy(false)}>
                    Commit Import
                  </Button>
                </div>
              </div>

              {legacyInspect && (
                <div className="space-y-2 rounded-md border p-3 text-xs">
                  <div className="flex flex-wrap gap-2">
                    <Badge variant="outline">
                      Format: {legacyInspect.isPlaintextSqlite ? 'Plaintext SQLite' : 'SQLCipher'}
                    </Badge>
                    <Badge variant={legacyInspect.keyValid ? 'secondary' : 'destructive'}>
                      Key: {legacyInspect.keyValid ? 'Valid' : 'Invalid'}
                    </Badge>
                    <Badge variant="outline">Legacy Schema v{legacyInspect.migrationVersion || '?'}</Badge>
                  </div>
                  <div>
                    Source Financials — Invoice Sum: {legacyInspect.sourceFinancials.invoiceValueSum.toFixed(2)} ·
                    BOE Duty Paise: {legacyInspect.sourceFinancials.boeTotalDutyPaise} ·
                    Expenses Paise: {legacyInspect.sourceFinancials.expenseTotalPaise}
                  </div>
                  <div className="grid gap-1 sm:grid-cols-3">
                    {legacyInspect.tables?.filter((t) => t.sourceExists).map((t) => (
                      <div key={t.tableName} className="rounded border px-2 py-1">
                        {t.tableName}: {t.sourceRows} src → {t.targetRows} dst ({t.matchedCols.length} cols)
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {legacyReport && (
                <div className="space-y-1 rounded-md border bg-muted/40 p-3 text-xs">
                  <div className="font-medium">
                    {legacyReport.dryRun ? 'Dry-Run Simulation Report' : 'Committed Migration Report'}
                  </div>
                  <div>
                    Integrity: <strong>{legacyReport.integrityCheck}</strong> · FK OK:{' '}
                    <strong>{String(legacyReport.foreignKeysOk)}</strong> · Row Parity:{' '}
                    <strong>{String(legacyReport.rowParityOk)}</strong> · Financial Parity:{' '}
                    <strong>{String(legacyReport.financialParityOk)}</strong>
                  </div>
                  {legacyReport.safetyBackupPath && (
                    <div>Pre-Migration Safety Backup: {legacyReport.safetyBackupPath}</div>
                  )}
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="roles" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">Role Matrix &amp; Access Control</CardTitle>
              <CardDescription>Manage the 4x25 RBAC matrix from the dedicated Roles &amp; Permissions console.</CardDescription>
            </CardHeader>
            <CardContent>
              <Button asChild>
                <Link to="/admin/roles-permissions">Open Roles &amp; Permissions Matrix</Link>
              </Button>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="settings" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle className="text-base">Security, Audit Log &amp; Workspace Settings</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-wrap gap-2">
              <Button asChild variant="outline">
                <Link to="/admin/activity-log">Open Audit Activity Log</Link>
              </Button>
              <Button asChild variant="outline">
                <Link to="/admin/security-center">Open Security Center</Link>
              </Button>
              <Button asChild variant="outline">
                <Link to="/settings">Open Application Settings</Link>
              </Button>
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      {/* Confirm Live Restore Dialog */}
      <Dialog
        open={restoreDialogOpen}
        onOpenChange={(open) => {
          if (!restoreExecuting) {
            setRestoreDialogOpen(open);
            if (!open) {
              setOverrideChecked(false);
              setOverrideCode('');
            }
          }
        }}
      >
        <DialogContent className="max-w-lg">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              {restoreSummary?.companyMatchStatus === 'MATCH' ? (
                <ShieldCheck className="h-5 w-5 text-emerald-500" />
              ) : (
                <ShieldAlert className="h-5 w-5 text-destructive" />
              )}
              Confirm Live Database Restore
            </DialogTitle>
            <DialogDescription>
              Review the backup archive and target company details before overwriting the active database.
            </DialogDescription>
          </DialogHeader>

          {restoreSummary &&
            (() => {
              const activeShortCode =
                restoreSummary.activeCompany?.shortCode || currentCompany?.shortCode || 'PRIMARY';
              const activeName =
                restoreSummary.activeCompany?.name || currentCompany?.name || 'Primary Company';
              const isMismatch =
                restoreSummary.companyMatchStatus === 'MISMATCH' ||
                restoreSummary.companyMatchStatus === 'LEGACY_UNTAGGED';
              const matchComp = findMatchingSwitchCompany(restoreSummary.backupCompany);
              const canForceRestore =
                overrideChecked &&
                overrideCode.trim().toUpperCase() === activeShortCode.trim().toUpperCase();

              return (
                <div className="space-y-3 py-1 text-xs">
                  <div className="grid gap-2 sm:grid-cols-2">
                    <div className="rounded border bg-muted/30 p-2.5 space-y-1">
                      <div className="text-[11px] font-medium text-muted-foreground">Backup Archive Company</div>
                      <div className="font-semibold text-sm text-foreground">
                        {restoreSummary.backupCompany?.name || 'Unknown / Legacy Archive'}
                      </div>
                      {restoreSummary.backupCompany?.shortCode && (
                        <Badge variant="outline">{restoreSummary.backupCompany.shortCode}</Badge>
                      )}
                      {restoreSummary.backupCompany?.gstin && (
                        <div className="text-muted-foreground">GSTIN: {restoreSummary.backupCompany.gstin}</div>
                      )}
                    </div>
                    <div className="rounded border bg-muted/30 p-2.5 space-y-1">
                      <div className="text-[11px] font-medium text-muted-foreground">Active Target Company</div>
                      <div className="font-semibold text-sm text-foreground">{activeName}</div>
                      <Badge variant="secondary">{activeShortCode}</Badge>
                      {restoreSummary.activeCompany?.gstin && (
                        <div className="text-muted-foreground">GSTIN: {restoreSummary.activeCompany.gstin}</div>
                      )}
                    </div>
                  </div>

                  <div className="rounded border bg-muted/20 px-2.5 py-2 text-muted-foreground">
                    Format: <strong>{restoreSummary.backupFormat}</strong> · Integrity:{' '}
                    <strong>{restoreSummary.integrityCheck}</strong> · Foreign Keys:{' '}
                    <strong>{restoreSummary.foreignKeysOk ? 'OK' : 'FAIL'}</strong> · Rows:{' '}
                    <strong>{restoreSummary.totalRows}</strong>
                  </div>

                  {!isMismatch ? (
                    <div className="rounded border border-emerald-500/30 bg-emerald-500/10 p-2.5 text-emerald-200">
                      Company identity verified. An automatic pre-restore safety snapshot will be saved before replacing{' '}
                      <strong>{activeName}</strong> ({activeShortCode}).
                    </div>
                  ) : (
                    <div className="space-y-3 rounded border border-destructive/50 bg-destructive/10 p-3">
                      <div className="flex items-start gap-2 text-destructive">
                        <AlertTriangle className="h-4 w-4 shrink-0 mt-0.5" />
                        <div className="space-y-1">
                          <div className="font-semibold">Restore Blocked — Company Mismatch</div>
                          <div>{restoreSummary.companyMismatchReason}</div>
                        </div>
                      </div>

                      {matchComp && (
                        <Button
                          type="button"
                          variant="default"
                          size="sm"
                          className="w-full"
                          onClick={() => {
                            setRestoreDialogOpen(false);
                            void switchCompany(matchComp.id);
                          }}
                        >
                          <ArrowLeftRight className="mr-1.5 h-3.5 w-3.5" />
                          Switch to {matchComp.name} ({matchComp.shortCode})
                        </Button>
                      )}

                      <div className="border-t border-destructive/30 pt-2.5 space-y-2">
                        <div className="font-semibold text-foreground">
                          Admin Recovery Override (New PC / Legacy Archive)
                        </div>
                        <label
                          htmlFor="override-company-mismatch-checkbox"
                          className="flex items-start gap-2 cursor-pointer text-foreground"
                        >
                          <input
                            id="override-company-mismatch-checkbox"
                            type="checkbox"
                            className="mt-0.5 h-4 w-4 rounded border-input"
                            checked={overrideChecked}
                            onChange={(e) => setOverrideChecked(e.target.checked)}
                          />
                          <span>
                            I understand this will overwrite <strong>{activeName}</strong> ({activeShortCode}) with this
                            backup.
                          </span>
                        </label>
                        <div className="space-y-1">
                          <Label htmlFor="override-company-code-input" className="text-[11px]">
                            Type <code>{activeShortCode}</code> to confirm override
                          </Label>
                          <Input
                            id="override-company-code-input"
                            placeholder={`Type ${activeShortCode} to confirm override`}
                            value={overrideCode}
                            onChange={(e) => setOverrideCode(e.target.value)}
                          />
                        </div>
                      </div>
                    </div>
                  )}

                  <DialogFooter className="gap-2 sm:gap-0 pt-2">
                    <Button
                      type="button"
                      variant="outline"
                      disabled={restoreExecuting}
                      onClick={() => setRestoreDialogOpen(false)}
                    >
                      Cancel
                    </Button>
                    {!isMismatch ? (
                      <Button
                        type="button"
                        variant="destructive"
                        disabled={restoreExecuting}
                        onClick={() => void handleConfirmLiveRestore()}
                      >
                        {restoreExecuting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                        Confirm &amp; Restore Database
                      </Button>
                    ) : (
                      <Button
                        type="button"
                        variant="destructive"
                        disabled={!canForceRestore || restoreExecuting}
                        onClick={() => void handleConfirmLiveRestore()}
                      >
                        {restoreExecuting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
                        Force Restore (Override Company Check)
                      </Button>
                    )}
                  </DialogFooter>
                </div>
              );
            })()}
        </DialogContent>
      </Dialog>

      {/* Delete Local Backup Dialog */}
      <Dialog open={Boolean(deleteLocalTarget)} onOpenChange={(o) => !o && setDeleteLocalTarget(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <Trash2 className="h-5 w-5" /> Delete Local Backup
            </DialogTitle>
            <DialogDescription>
              Are you sure you want to remove this backup?
            </DialogDescription>
          </DialogHeader>
          {deleteLocalTarget && (
            <div className="space-y-3 py-2 text-sm">
              <div className="rounded border bg-muted/40 p-2.5 space-y-1 text-xs">
                <div className="font-semibold text-foreground">{deleteLocalTarget.filename}</div>
                <div className="text-muted-foreground truncate">{deleteLocalTarget.path}</div>
                <div className="text-muted-foreground">
                  Size: {(deleteLocalTarget.sizeBytes / 1024).toFixed(1)} KB · Created: {deleteLocalTarget.createdAt}
                </div>
              </div>
              <div className="flex items-center gap-2 text-xs">
                <Switch
                  checked={deleteLocalAlsoDisk}
                  onCheckedChange={setDeleteLocalAlsoDisk}
                  id="delete-disk-file-switch"
                />
                <Label htmlFor="delete-disk-file-switch" className="cursor-pointer text-xs">
                  Delete backup file (.imbk2) and checksum (.sha256) from disk
                </Label>
              </div>
            </div>
          )}
          <DialogFooter className="gap-2 sm:gap-0">
            <Button variant="outline" disabled={deletingLocal} onClick={() => setDeleteLocalTarget(null)}>
              Cancel
            </Button>
            <Button variant="destructive" disabled={deletingLocal} onClick={() => void handleConfirmDeleteLocal()}>
              {deletingLocal ? 'Deleting...' : 'Delete Backup'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Google Drive Backup Dialog */}
      <Dialog open={Boolean(deleteDriveTarget)} onOpenChange={(o) => !o && setDeleteDriveTarget(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-destructive">
              <Trash2 className="h-5 w-5" /> Delete Google Drive Backup
            </DialogTitle>
            <DialogDescription>
              Are you sure you want to delete this backup from Google Drive?
            </DialogDescription>
          </DialogHeader>
          {deleteDriveTarget && (
            <div className="space-y-3 py-2 text-sm">
              <div className="rounded border bg-muted/40 p-2.5 space-y-1 text-xs">
                <div className="font-semibold text-foreground">{deleteDriveTarget.name}</div>
                <div className="text-muted-foreground">ID: {deleteDriveTarget.id}</div>
                <div className="text-muted-foreground">
                  Size: {(deleteDriveTarget.sizeBytes / 1024).toFixed(1)} KB
                  {deleteDriveTarget.createdTime && ` · Created: ${deleteDriveTarget.createdTime}`}
                </div>
              </div>
              <p className="text-xs text-muted-foreground">
                This will permanently remove the encrypted backup file from your Google Drive folder &quot;{driveStatus?.folderName || 'ImportManagerBackups'}&quot;.
              </p>
            </div>
          )}
          <DialogFooter className="gap-2 sm:gap-0">
            <Button variant="outline" disabled={deletingDrive} onClick={() => setDeleteDriveTarget(null)}>
              Cancel
            </Button>
            <Button variant="destructive" disabled={deletingDrive} onClick={() => void handleConfirmDeleteDrive()}>
              {deletingDrive ? 'Deleting...' : 'Delete from Drive'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
