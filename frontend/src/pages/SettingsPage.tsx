import * as React from 'react';
import {
  AlertCircle,
  ArrowUpCircle,
  Building2,
  CheckCircle2,
  Download,
  ExternalLink,
  Loader2,
  Palette,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Settings2,
  ShieldCheck,
  Sparkles,
} from 'lucide-react';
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
import { useAuth } from '@/contexts/AuthContext';
import { useOptionalNotifications } from '@/contexts/NotificationContext';
import { useOptionalTheme } from '@/contexts/ThemeContext';
import { useCompany } from '@/contexts/CompanyContext';
import { CreateCompanyModal } from '@/components/company/CreateCompanyModal';
import { CompanyProfileModal } from '@/components/company/CompanyProfileModal';
import { NotificationSettingsCard } from '@/components/settings/NotificationSettingsCard';
import { OpenRouterAISettingsCard } from '@/components/settings/OpenRouterAISettingsCard';
import { emitAppAction } from '@/lib/app-events';
import { insuranceService, type OpenCoverConfig } from '@/services/insurance-service';
import {
  applyThemeProfile,
  settingsService,
  type AppSettingsProfile,
  type ModuleDisplaySettings,
} from '@/services/dashboard-settings-service';
import {
  applyUpdate,
  checkForUpdate,
  downloadUpdate,
  fetchBootstrapInfo,
  openExternalURL,
  type UpdateCheckResult,
} from '@/services/app-service';

const MODULE_LABELS: Record<string, string> = {
  shipment: 'Shipments',
  transitTracker: 'Transit Tracker',
  invoice: 'Invoices',
  purchaseOrders: 'Purchase Orders',
  payments: 'Payments & Annexures',
  advanceRecon: 'Advance & Material Tracker',
  boe: 'BOE Registry',
  reconciledBoe: 'Reconciled BOE',
  supplier: 'Suppliers',
  itemMaster: 'Item Master',
  expenses: 'Expenses',
  expenseReports: 'Expense Reports',
  cbicRates: 'CBIC Rates',
  landedCost: 'Landed Cost Report',
  partPeriodAnalysis: 'Part Period Analysis',
  operationsCenter: 'Operations Center',
};

const DEFAULT_OPEN_COVER_CONFIG: OpenCoverConfig = {
  openCoverPolicyNumber: '',
  agentName: '',
  agentEmail: '',
  agentCc: '',
  defaultLocationTo: '',
  defaultPortOfDischarge: '',
  defaultPackaging: '',
  policyReminderDays: 7,
};

function normalizeOpenCoverConfig(cfg?: Partial<OpenCoverConfig> | null): OpenCoverConfig {
  const reminderDays =
    typeof cfg?.policyReminderDays === 'number' &&
    Number.isFinite(cfg.policyReminderDays) &&
    cfg.policyReminderDays >= 1
      ? Math.floor(cfg.policyReminderDays)
      : 7;
  return {
    openCoverPolicyNumber: cfg?.openCoverPolicyNumber ?? '',
    agentName: cfg?.agentName ?? '',
    agentEmail: cfg?.agentEmail ?? '',
    agentCc: cfg?.agentCc ?? '',
    defaultLocationTo: cfg?.defaultLocationTo ?? '',
    defaultPortOfDischarge: cfg?.defaultPortOfDischarge ?? '',
    defaultPackaging: cfg?.defaultPackaging ?? '',
    policyReminderDays: reminderDays,
  };
}

export function SettingsPage() {
  const { hasPermission } = useAuth();
  const notifCtx = useOptionalNotifications();
  const themeCtx = useOptionalTheme();
  const syncTheme = themeCtx?.syncTheme;
  const canWrite = hasPermission('data.write');
  const { currentCompany, companies, switchCompany } = useCompany();
  const [createCompanyOpen, setCreateCompanyOpen] = React.useState(false);
  const [editProfileOpen, setEditProfileOpen] = React.useState(false);

  const [profile, setProfile] = React.useState<AppSettingsProfile | null>(null);
  const [selectedModule, setSelectedModule] = React.useState('shipment');
  const [saving, setSaving] = React.useState(false);

  const [insuranceConfig, setInsuranceConfig] =
    React.useState<OpenCoverConfig>(DEFAULT_OPEN_COVER_CONFIG);
  const [loadingInsurance, setLoadingInsurance] = React.useState(true);
  const [insuranceLoadError, setInsuranceLoadError] = React.useState<string | null>(null);
  const [savingInsurance, setSavingInsurance] = React.useState(false);

  const [appVersion, setAppVersion] = React.useState('1.0.0');
  const [checkingUpdate, setCheckingUpdate] = React.useState(false);
  const [downloadingUpdate, setDownloadingUpdate] = React.useState(false);
  const [downloadedUpdatePath, setDownloadedUpdatePath] = React.useState<string | null>(null);
  const [updateResult, setUpdateResult] = React.useState<UpdateCheckResult | null>(null);

  React.useEffect(() => {
    void fetchBootstrapInfo()
      .then((info) => {
        if (info.appVersion) setAppVersion(info.appVersion);
      })
      .catch(() => {});
  }, []);

  const handleCheckUpdate = async () => {
    setCheckingUpdate(true);
    setDownloadedUpdatePath(null);
    try {
      const res = await checkForUpdate();
      setUpdateResult(res);
      if (res.error) {
        toast.error(`Update check: ${res.error}`);
      } else if (res.updateAvailable) {
        toast.info(`New version v${res.latestVersion} is available!`);
      } else {
        toast.success(`You are on the latest version (v${res.currentVersion}).`);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setCheckingUpdate(false);
    }
  };

  const handleApplyUpdate = async () => {
    if (!updateResult?.downloadURL) return;
    if (downloadedUpdatePath) {
      try {
        await applyUpdate(downloadedUpdatePath);
        toast.success('Update installer launched. Follow the installer prompts to complete update.');
      } catch (err) {
        toast.error(`Failed to launch installer: ${err instanceof Error ? err.message : String(err)}`);
      }
      return;
    }
    setDownloadingUpdate(true);
    try {
      toast.info(`Downloading update from GitHub (${updateResult.assetName})...`);
      const filePath = await downloadUpdate(updateResult.downloadURL, updateResult.assetName);
      setDownloadedUpdatePath(filePath);
      toast.success('Download complete! Launching installer...');
      await applyUpdate(filePath);
    } catch (err) {
      toast.error(`Download error: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setDownloadingUpdate(false);
    }
  };

  const handleOpenRelease = async () => {
    const url = updateResult?.releaseURL || 'https://github.com/janayuv/import-manager-next/releases';
    try {
      await openExternalURL(url);
    } catch {
      window.open(url, '_blank');
    }
  };

  React.useEffect(() => {
    let active = true;
    void settingsService
      .getProfile()
      .then((p) => {
        if (!active) return;
        setProfile(p);
        applyThemeProfile(p);
        syncTheme?.(p);
      })
      .catch((err) => {
        if (!active) return;
        toast.error(err instanceof Error ? err.message : String(err));
      });
    return () => {
      active = false;
    };
  }, [syncTheme]);

  const loadInsuranceConfig = React.useCallback(async (isMounted?: () => boolean) => {
    setLoadingInsurance(true);
    setInsuranceLoadError(null);
    try {
      const cfg = await insuranceService.getConfig();
      if (isMounted && !isMounted()) return;
      if (cfg) {
        setInsuranceConfig(normalizeOpenCoverConfig(cfg));
      }
    } catch (err) {
      if (isMounted && !isMounted()) return;
      const message = err instanceof Error ? err.message : String(err);
      const displayError = message || 'Failed to load Open Cover insurance settings';
      setInsuranceLoadError(displayError);
      toast.error(displayError);
    } finally {
      if (!isMounted || isMounted()) {
        setLoadingInsurance(false);
      }
    }
  }, []);

  React.useEffect(() => {
    let active = true;
    void loadInsuranceConfig(() => active);
    return () => {
      active = false;
    };
  }, [loadInsuranceConfig]);

  const handleSaveInsurance = async () => {
    if (!canWrite || loadingInsurance || insuranceLoadError) return;
    setSavingInsurance(true);
    try {
      const payload = normalizeOpenCoverConfig(insuranceConfig);
      const saved = await insuranceService.saveConfig(payload);
      setInsuranceConfig(normalizeOpenCoverConfig(saved));
      emitAppAction({ type: 'insurance-updated' });
      toast.success('Open Cover insurance settings saved');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingInsurance(false);
    }
  };

  const handleSave = async () => {
    if (!profile) return;
    setSaving(true);
    try {
      const sanitizedModules: Record<string, ModuleDisplaySettings> = {};
      for (const [key, m] of Object.entries(profile.modules ?? {})) {
        if (!m) continue;
        sanitizedModules[key] = {
          visibleFields: m.visibleFields ?? [],
          decimalPrecision: m.decimalPrecision ?? 2,
          dateFormat: m.dateFormat ?? profile.dateFormat,
          fieldCases: m.fieldCases ?? {},
          itemsPerPage: Math.min(200, Math.max(5, m.itemsPerPage || 10)),
        };
      }
      if (sanitizedModules.boe) {
        sanitizedModules.boeSummary = { ...sanitizedModules.boe };
      }
      const latestNotifications = notifCtx?.preferences ?? themeCtx?.profile?.notifications;
      const toSave: AppSettingsProfile = {
        ...profile,
        modules: sanitizedModules,
        ...(latestNotifications !== undefined ? { notifications: latestNotifications } : {}),
      };
      const saved = await settingsService.saveProfile(toSave);
      setProfile(saved);
      applyThemeProfile(saved);
      themeCtx?.syncTheme(saved);
      toast.success('Application settings saved');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const handleResetModule = async () => {
    try {
      let next = await settingsService.resetModuleDefaults(selectedModule);
      if (selectedModule === 'boe') {
        try {
          next = await settingsService.resetModuleDefaults('boeSummary');
        } catch {}
      }
      setProfile(next);
      themeCtx?.syncTheme(next);
      toast.success(`Reset ${MODULE_LABELS[selectedModule] ?? selectedModule} defaults`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  if (!profile) {
    return (
      <div className="text-sm text-muted-foreground">Loading application settings...</div>
    );
  }

  const modCfg = profile.modules[selectedModule] ?? {
    visibleFields: [],
    itemsPerPage: 10,
    decimalPrecision: 2,
    dateFormat: profile.dateFormat,
    fieldCases: {},
  };
  const insuranceInputsDisabled =
    !canWrite || loadingInsurance || Boolean(insuranceLoadError);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="flex items-center gap-2 text-2xl font-bold tracking-tight">
            <Settings2 className="h-6 w-6 text-primary" />
            Application Settings &amp; Formatting
          </h1>
          <p className="text-sm text-muted-foreground">
            Theme preset, dark/light mode, invoice precision, regional formatting, and module table preferences.
          </p>
        </div>
        {canWrite && (
          <Button disabled={saving} onClick={() => void handleSave()}>
            <Save className="h-4 w-4" />
            {saving ? 'Saving...' : 'Save Settings'}
          </Button>
        )}
      </div>

      {/* Multi-Company Management & Active Entity */}
      <Card className="border-primary/25 bg-card/80 shadow-xs">
        <CardHeader className="pb-3">
          <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
            <div className="space-y-1">
              <div className="flex items-center gap-2">
                <CardTitle className="flex items-center gap-2 text-base">
                  <Building2 className="h-4 w-4 text-primary" />
                  Corporate Identity &amp; Company Database
                </CardTitle>
                {currentCompany && (
                  <Badge variant="outline" className="font-mono text-xs">
                    {currentCompany.shortCode}
                  </Badge>
                )}
              </div>
              <CardDescription className="text-xs">
                Each company operates with its own encrypted SQLite database, customs credentials, and financial ledger.
              </CardDescription>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <Button
                variant="outline"
                size="sm"
                className="gap-1.5 text-xs"
                onClick={() => setEditProfileOpen(true)}
              >
                <Settings2 className="h-3.5 w-3.5" />
                <span>Edit Profile</span>
              </Button>
              <Button
                size="sm"
                className="gap-1.5 text-xs"
                onClick={() => setCreateCompanyOpen(true)}
              >
                <Plus className="h-3.5 w-3.5" />
                <span>Create Company</span>
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          {currentCompany && (
            <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 rounded-lg border border-border/80 bg-muted/30 p-3 text-xs">
              <div>
                <span className="text-[11px] text-muted-foreground block">Active Company</span>
                <span className="font-semibold text-foreground text-sm truncate block mt-0.5">
                  {currentCompany.name}
                </span>
              </div>
              <div>
                <span className="text-[11px] text-muted-foreground block">IEC Code</span>
                <span className="font-mono font-medium text-foreground block mt-0.5">
                  {currentCompany.iecCode || '—'}
                </span>
              </div>
              <div>
                <span className="text-[11px] text-muted-foreground block">GSTIN</span>
                <span className="font-mono font-medium text-foreground block mt-0.5">
                  {currentCompany.gstin || '—'}
                </span>
              </div>
              <div>
                <span className="text-[11px] text-muted-foreground block">PAN</span>
                <span className="font-mono font-medium text-foreground block mt-0.5">
                  {currentCompany.pan || '—'}
                </span>
              </div>
            </div>
          )}

          {companies.length > 1 && (
            <div className="space-y-2 pt-1">
              <span className="text-xs font-semibold text-muted-foreground uppercase tracking-wider block">
                Registered Companies ({companies.length})
              </span>
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {companies.map((c) => {
                  const isActive = c.id === currentCompany?.id;
                  return (
                    <div
                      key={c.id}
                      className={`flex items-center justify-between gap-2 rounded-md border p-2.5 text-xs transition-colors ${
                        isActive
                          ? 'border-primary bg-primary/5 text-primary'
                          : 'border-border bg-card hover:bg-accent'
                      }`}
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5">
                          <span className="font-semibold truncate">{c.name}</span>
                          <Badge variant="outline" className="text-[9px] px-1 py-0 font-mono">
                            {c.shortCode}
                          </Badge>
                        </div>
                        <span className="text-[10px] text-muted-foreground block mt-0.5">
                          {c.iecCode ? `IEC: ${c.iecCode}` : 'Isolated Database'}
                        </span>
                      </div>
                      {isActive ? (
                        <Badge variant="default" className="text-[10px] px-2 py-0.5">
                          Active
                        </Badge>
                      ) : (
                        <Button
                          variant="ghost"
                          size="sm"
                          className="h-7 px-2 text-xs"
                          onClick={() => void switchCompany(c.id)}
                        >
                          Switch
                        </Button>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      <div className="grid gap-4 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="flex items-center gap-2 text-base">
              <Palette className="h-4 w-4 text-primary" />
              Appearance &amp; Theme
            </CardTitle>
            <CardDescription>Schema v{profile.schemaVersion}</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1">
              <Label>Theme Preset</Label>
              <Select
                value={profile.theme}
                onValueChange={(v) => {
                  const next = { ...profile, theme: v };
                  setProfile(next);
                  applyThemeProfile(next);
                  themeCtx?.syncTheme({ theme: v });
                }}
              >
                <SelectTrigger aria-label="Theme Preset">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="default">Default ERP Slate</SelectItem>
                  <SelectItem value="steel">Industrial Steel</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1">
              <Label>Color Mode</Label>
              <Select
                value={profile.mode}
                onValueChange={(v) => {
                  const next = { ...profile, mode: v };
                  setProfile(next);
                  applyThemeProfile(next);
                  themeCtx?.syncTheme({ mode: v });
                }}
              >
                <SelectTrigger aria-label="Color Mode">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="system">System</SelectItem>
                  <SelectItem value="light">Light</SelectItem>
                  <SelectItem value="dark">Dark</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">Invoice Precision &amp; Formatting</CardTitle>
            <CardDescription>Decimal precision restricted to 0 or 2 places per business rules</CardDescription>
          </CardHeader>
          <CardContent className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1">
              <Label>Line Total Decimals</Label>
              <Select
                value={String(profile.lineTotalDecimals)}
                onValueChange={(v) =>
                  setProfile({ ...profile, lineTotalDecimals: Number.parseInt(v, 10) })
                }
              >
                <SelectTrigger aria-label="Line Total Decimals">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="2">2 Decimals (Standard)</SelectItem>
                  <SelectItem value="0">0 Decimals (Rounded)</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label>Invoice Total Decimals</Label>
              <Select
                value={String(profile.invoiceTotalDecimals)}
                onValueChange={(v) =>
                  setProfile({ ...profile, invoiceTotalDecimals: Number.parseInt(v, 10) })
                }
              >
                <SelectTrigger aria-label="Invoice Total Decimals">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="2">2 Decimals (Standard)</SelectItem>
                  <SelectItem value="0">0 Decimals (Rounded)</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label htmlFor="settings-date-format">Date Display Format</Label>
              <Select
                value={profile.dateFormat}
                onValueChange={(v) => setProfile({ ...profile, dateFormat: v })}
              >
                <SelectTrigger id="settings-date-format">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="DD/MM/YYYY">DD/MM/YYYY (Default)</SelectItem>
                  <SelectItem value="YYYY-MM-DD">YYYY-MM-DD (ISO)</SelectItem>
                  <SelectItem value="MM/DD/YYYY">MM/DD/YYYY</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label htmlFor="settings-number-format">Number Grouping</Label>
              <Select
                value={profile.numberFormat}
                onValueChange={(v) => setProfile({ ...profile, numberFormat: v })}
              >
                <SelectTrigger id="settings-number-format">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="en-IN">Indian (1,00,000.00)</SelectItem>
                  <SelectItem value="en-US">International (100,000.00)</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </CardContent>
        </Card>
      </div>

      <NotificationSettingsCard canWrite={canWrite} />

      <Card>
        <CardHeader className="flex flex-row items-center justify-between">
          <div>
            <CardTitle className="text-base">
              Per-Module Table Preferences ({Object.keys(MODULE_LABELS).length} Modules)
            </CardTitle>
            <CardDescription>
              Pagination size and formatting defaults per ERP view.
            </CardDescription>
          </div>
          {canWrite && (
            <Button variant="outline" size="sm" onClick={() => void handleResetModule()}>
              <RotateCcw className="h-3.5 w-3.5" />
              Reset Module Defaults
            </Button>
          )}
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid gap-4 md:grid-cols-3">
            <div className="space-y-1">
              <Label htmlFor="settings-module-select">Module</Label>
              <Select value={selectedModule} onValueChange={setSelectedModule}>
                <SelectTrigger id="settings-module-select">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {Object.entries(MODULE_LABELS).map(([k, lbl]) => (
                    <SelectItem key={k} value={k}>
                      {lbl}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className="space-y-1">
              <Label htmlFor="settings-rows-per-page">Rows Per Page (5–200)</Label>
              <Input
                id="settings-rows-per-page"
                type="number"
                min={5}
                max={200}
                value={modCfg.itemsPerPage || ''}
                onChange={(e) => {
                  const val = e.target.value;
                  const parsed = val === '' ? 0 : Number.parseInt(val, 10);
                  const nextVal = Number.isNaN(parsed) ? 10 : parsed;
                  setProfile({
                    ...profile,
                    modules: {
                      ...profile.modules,
                      [selectedModule]: { ...modCfg, itemsPerPage: nextVal },
                    },
                  });
                }}
                onBlur={() => {
                  const clamped = Math.min(200, Math.max(5, modCfg.itemsPerPage || 10));
                  setProfile({
                    ...profile,
                    modules: {
                      ...profile.modules,
                      [selectedModule]: { ...modCfg, itemsPerPage: clamped },
                    },
                  });
                }}
              />
            </div>

            <div className="flex items-end pb-2">
              {selectedModule === 'shipment' && (
                <Badge variant="outline">
                  shipmentType case locked: {modCfg.fieldCases?.shipmentType ?? 'uppercase'}
                </Badge>
              )}
            </div>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <CardTitle className="flex items-center gap-2 text-base">
              <ShieldCheck className="h-4 w-4 text-primary" />
              Open Cover Insurance Policy &amp; Agent
            </CardTitle>
            <CardDescription>
              Global Open Cover marine policy number, agent contact defaults, transit defaults, and overdue policy reminder threshold.
            </CardDescription>
          </div>
          {canWrite && (
            <Button
              size="sm"
              disabled={savingInsurance || loadingInsurance || Boolean(insuranceLoadError)}
              onClick={() => void handleSaveInsurance()}
              className="shrink-0"
            >
              <Save className="h-3.5 w-3.5" />
              {savingInsurance ? 'Saving...' : 'Save Insurance Settings'}
            </Button>
          )}
        </CardHeader>
        <CardContent className="space-y-4">
          {insuranceLoadError && (
            <div
              role="alert"
              className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
            >
              <div className="flex items-center gap-2">
                <AlertCircle className="h-4 w-4 shrink-0" />
                <span>Failed to load Open Cover insurance settings: {insuranceLoadError}</span>
              </div>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={loadingInsurance}
                onClick={() => void loadInsuranceConfig()}
                className="h-7 gap-1.5 text-xs"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${loadingInsurance ? 'animate-spin' : ''}`} />
                Retry
              </Button>
            </div>
          )}
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div className="space-y-1">
            <Label htmlFor="open-cover-policy-no">Open Cover Policy No.</Label>
            <Input
              id="open-cover-policy-no"
              value={insuranceConfig.openCoverPolicyNumber}
              disabled={insuranceInputsDisabled}
              placeholder="e.g. OC-2026-001"
              onChange={(e) =>
                setInsuranceConfig({ ...insuranceConfig, openCoverPolicyNumber: e.target.value })
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="insurance-agent-name">Agent Name</Label>
            <Input
              id="insurance-agent-name"
              value={insuranceConfig.agentName}
              disabled={insuranceInputsDisabled}
              placeholder="e.g. Marine Insurance Broker"
              onChange={(e) =>
                setInsuranceConfig({ ...insuranceConfig, agentName: e.target.value })
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="insurance-agent-email">Agent Email</Label>
            <Input
              id="insurance-agent-email"
              type="email"
              value={insuranceConfig.agentEmail}
              disabled={insuranceInputsDisabled}
              placeholder="agent@insurer.com"
              onChange={(e) =>
                setInsuranceConfig({ ...insuranceConfig, agentEmail: e.target.value })
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="insurance-agent-cc">Agent CC</Label>
            <Input
              id="insurance-agent-cc"
              value={insuranceConfig.agentCc}
              disabled={insuranceInputsDisabled}
              placeholder="ops@company.com, finance@company.com"
              onChange={(e) =>
                setInsuranceConfig({ ...insuranceConfig, agentCc: e.target.value })
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="insurance-default-packaging">Default Packaging</Label>
            <Input
              id="insurance-default-packaging"
              value={insuranceConfig.defaultPackaging}
              disabled={insuranceInputsDisabled}
              placeholder="e.g. Standard Export Packing"
              onChange={(e) =>
                setInsuranceConfig({ ...insuranceConfig, defaultPackaging: e.target.value })
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="insurance-default-location-to">Default Location To</Label>
            <Input
              id="insurance-default-location-to"
              value={insuranceConfig.defaultLocationTo}
              disabled={insuranceInputsDisabled}
              placeholder="e.g. Chennai Plant"
              onChange={(e) =>
                setInsuranceConfig({ ...insuranceConfig, defaultLocationTo: e.target.value })
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="insurance-default-pod">Default Port of Discharge</Label>
            <Input
              id="insurance-default-pod"
              value={insuranceConfig.defaultPortOfDischarge}
              disabled={insuranceInputsDisabled}
              placeholder="e.g. Chennai Sea Port"
              onChange={(e) =>
                setInsuranceConfig({
                  ...insuranceConfig,
                  defaultPortOfDischarge: e.target.value,
                })
              }
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="insurance-policy-reminder-days">Policy Reminder Days</Label>
            <Input
              id="insurance-policy-reminder-days"
              type="number"
              min={1}
              value={insuranceConfig.policyReminderDays || ''}
              disabled={insuranceInputsDisabled}
              onChange={(e) => {
                const val = e.target.value;
                const parsed = val === '' ? 0 : Number.parseInt(val, 10);
                setInsuranceConfig({
                  ...insuranceConfig,
                  policyReminderDays: Number.isNaN(parsed) ? 7 : parsed,
                });
              }}
              onBlur={() => {
                if (
                  !Number.isFinite(insuranceConfig.policyReminderDays) ||
                  insuranceConfig.policyReminderDays < 1
                ) {
                  setInsuranceConfig({ ...insuranceConfig, policyReminderDays: 7 });
                }
              }}
            />
          </div>
          </div>
        </CardContent>
      </Card>

      <OpenRouterAISettingsCard />

      <Card className="md:col-span-2">
        <CardHeader>
          <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <ArrowUpCircle className="h-5 w-5 text-primary" />
                In-App Updates (GitHub Releases)
              </CardTitle>
              <CardDescription>
                Check for new releases, view release notes, and install desktop updates directly from GitHub.
              </CardDescription>
            </div>
            <div className="flex items-center gap-2">
              <Badge variant="outline">Current: v{appVersion}</Badge>
              <Button
                variant="outline"
                size="sm"
                disabled={checkingUpdate || downloadingUpdate}
                onClick={() => void handleCheckUpdate()}
                className="gap-1.5"
              >
                <RefreshCw className={`h-3.5 w-3.5 ${checkingUpdate ? 'animate-spin' : ''}`} />
                {checkingUpdate ? 'Checking...' : 'Check for Updates'}
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          {checkingUpdate ? (
            <div className="flex items-center justify-center gap-2 py-6 text-sm text-muted-foreground">
              <Loader2 className="h-5 w-5 animate-spin text-primary" />
              <span>Querying GitHub Releases API...</span>
            </div>
          ) : updateResult?.updateAvailable ? (
            <div className="space-y-4 rounded-lg border border-primary/30 bg-primary/5 p-4">
              <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                <div className="flex items-center gap-2">
                  <Sparkles className="h-5 w-5 text-primary" />
                  <div>
                    <h3 className="font-semibold text-foreground">
                      New Release Available: v{updateResult.latestVersion}
                    </h3>
                    <p className="text-xs text-muted-foreground">
                      {updateResult.releaseName || `Release v${updateResult.latestVersion}`}
                      {updateResult.assetSize > 0 &&
                        ` • ${(updateResult.assetSize / (1024 * 1024)).toFixed(1)} MB`}
                    </p>
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => void handleOpenRelease()}
                    className="gap-1"
                  >
                    <ExternalLink className="h-3.5 w-3.5" />
                    GitHub Release
                  </Button>
                  <Button
                    size="sm"
                    disabled={downloadingUpdate}
                    onClick={() => void handleApplyUpdate()}
                    className="gap-1.5"
                  >
                    {downloadingUpdate ? (
                      <>
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        Downloading...
                      </>
                    ) : downloadedUpdatePath ? (
                      <>
                        <ArrowUpCircle className="h-3.5 w-3.5" />
                        Install Now
                      </>
                    ) : (
                      <>
                        <Download className="h-3.5 w-3.5" />
                        Update from GitHub
                      </>
                    )}
                  </Button>
                </div>
              </div>

              {updateResult.releaseNotes && (
                <div className="space-y-1">
                  <span className="text-xs font-medium text-muted-foreground">Release Notes:</span>
                  <div className="max-h-48 overflow-y-auto rounded border bg-card p-3 text-xs leading-relaxed">
                    <pre className="font-sans whitespace-pre-wrap">{updateResult.releaseNotes}</pre>
                  </div>
                </div>
              )}

              {downloadedUpdatePath && (
                <div className="flex items-center gap-2 text-xs text-emerald-600 dark:text-emerald-400">
                  <CheckCircle2 className="h-4 w-4" />
                  <span>Update downloaded to {downloadedUpdatePath}. Ready to launch installer.</span>
                </div>
              )}
            </div>
          ) : updateResult && !updateResult.error ? (
            <div className="flex items-center justify-between rounded-lg border bg-muted/30 p-3">
              <div className="flex items-center gap-2.5">
                <CheckCircle2 className="h-5 w-5 text-emerald-500" />
                <div>
                  <p className="text-sm font-medium">Application is up to date</p>
                  <p className="text-xs text-muted-foreground">
                    You are running the latest version of Import Manager (v{appVersion}).
                  </p>
                </div>
              </div>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => void handleOpenRelease()}
                className="gap-1 text-xs text-muted-foreground hover:text-foreground"
              >
                <ExternalLink className="h-3 w-3" />
                Releases
              </Button>
            </div>
          ) : updateResult?.error ? (
            <div className="flex items-start gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-900 dark:text-amber-200">
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
              <div>
                <p className="font-medium">GitHub Update Notice</p>
                <p className="mt-0.5">{updateResult.error}</p>
              </div>
            </div>
          ) : (
            <div className="flex items-center justify-between rounded-lg border bg-muted/20 p-3 text-xs text-muted-foreground">
              <span>Repository target: janayuv/import-manager-next</span>
              <span>Click "Check for Updates" to fetch the latest GitHub releases.</span>
            </div>
          )}
        </CardContent>
      </Card>

      <CreateCompanyModal open={createCompanyOpen} onOpenChange={setCreateCompanyOpen} />
      <CompanyProfileModal open={editProfileOpen} onOpenChange={setEditProfileOpen} />
    </div>
  );
}
