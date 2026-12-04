import * as React from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  KeyRound,
  Loader2,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Trash2,
  Wifi,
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
import { Switch } from '@/components/ui/switch';
import { useAuth } from '@/contexts/AuthContext';
import {
  aiService,
  type AIConnectionTestResult,
  type AIFreeModelOption,
  type AISettings,
} from '@/services/ai-service';

type AIProviderId = 'openrouter' | 'openai' | 'google' | 'deepseek' | 'anthropic';

interface AIProviderMeta {
  id: AIProviderId;
  shortLabel: string;
  title: string;
  subtitle: string;
  keyLabel: string;
  placeholder: string;
  defaultModel: string;
  guardrail: string;
  fetchLabel: string;
  catalogTitle: string;
  dailyLimitHint: string;
  presets: AIFreeModelOption[];
}

const DEFAULT_FREE_MODEL_PRESETS: AIFreeModelOption[] = [
  { id: 'openrouter/free', name: 'openrouter/free (Auto Free Router)', contextLength: 0, modality: 'text->text' },
  { id: 'meta-llama/llama-3.3-70b-instruct:free', name: 'Llama 3.3 70B Instruct (:free)', contextLength: 131072, modality: 'text->text' },
  { id: 'qwen/qwen-2.5-72b-instruct:free', name: 'Qwen 2.5 72B Instruct (:free)', contextLength: 32768, modality: 'text->text' },
  { id: 'google/gemma-3-27b-it:free', name: 'Gemma 3 27B IT (:free)', contextLength: 96000, modality: 'text+image->text' },
];

const PROVIDER_META: Record<AIProviderId, AIProviderMeta> = {
  openrouter: {
    id: 'openrouter',
    shortLabel: 'OpenRouter (Free)',
    title: 'OpenRouter AI Assistant (Free Models)',
    subtitle:
      'Opt-in helper for Error Center explanations, unstructured CHA expense text parsing, and follow-up drafts using OpenRouter :free models.',
    keyLabel: 'OpenRouter API Key',
    placeholder: 'sk-or-v1-...',
    defaultModel: 'openrouter/free',
    guardrail:
      'Your API key is stored only in Windows Credential Manager (never in SQLite). OpenRouter :free models are rate-limited (20 RPM, 50/day or 1,000/day with $10+ lifetime credits), and external providers may retain free prompts — keep redaction enabled and verify all AI drafts before saving.',
    fetchLabel: 'Fetch Live :free Models',
    catalogTitle: 'Live OpenRouter Text :free Catalog',
    dailyLimitHint: 'Recommended: 45 for standard free accounts (50/day limit), or up to 1000 if $10+ credits added.',
    presets: DEFAULT_FREE_MODEL_PRESETS,
  },
  openai: {
    id: 'openai',
    shortLabel: 'ChatGPT (OpenAI)',
    title: 'ChatGPT (OpenAI) AI Assistant',
    subtitle:
      'Direct OpenAI API supporting GPT-4o & GPT-4.1 with built-in Vision for scanned PDFs, Excel workbooks, and invoices.',
    keyLabel: 'OpenAI API Key',
    placeholder: 'sk-proj-...',
    defaultModel: 'gpt-4o-mini',
    guardrail:
      'Your OpenAI API key is stored only in Windows Credential Manager (never in SQLite). Requests go directly to api.openai.com using your API quota — keep Redact Sensitive Data enabled and set a Daily Call Budget.',
    fetchLabel: 'Fetch Live OpenAI Models',
    catalogTitle: 'Live OpenAI Chat Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) across your OpenAI account.',
    presets: [
      { id: 'gpt-4o-mini', name: 'GPT-4o mini (Fast + Vision)', contextLength: 128000, modality: 'text+image->text' },
      { id: 'gpt-4o', name: 'GPT-4o (High Accuracy + Vision)', contextLength: 128000, modality: 'text+image->text' },
      { id: 'gpt-4.1-mini', name: 'GPT-4.1 mini (1M Context + Vision)', contextLength: 1000000, modality: 'text+image->text' },
      { id: 'gpt-4.1', name: 'GPT-4.1 (Flagship + Vision)', contextLength: 1000000, modality: 'text+image->text' },
      { id: 'o4-mini', name: 'o4-mini (Reasoning + Vision)', contextLength: 200000, modality: 'text+image->text' },
    ],
  },
  google: {
    id: 'google',
    shortLabel: 'Google Gemini',
    title: 'Google Gemini AI Assistant',
    subtitle:
      'Direct Google Gemini API (generateContent) with 1M context window and native scanned PDF / image understanding.',
    keyLabel: 'Google Gemini API Key',
    placeholder: 'AIza...',
    defaultModel: 'gemini-2.5-flash',
    guardrail:
      'Your Google Gemini API key is stored only in Windows Credential Manager (never in SQLite). Supports both Google AI Studio free tier and billed API projects — keep Redact Sensitive Data enabled.',
    fetchLabel: 'Fetch Live Gemini Models',
    catalogTitle: 'Live Google Gemini Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) for your Gemini API key.',
    presets: [
      { id: 'gemini-2.5-flash', name: 'Gemini 2.5 Flash (Recommended + Vision)', contextLength: 1048576, modality: 'text+image->text' },
      { id: 'gemini-2.5-pro', name: 'Gemini 2.5 Pro (Complex Invoices + Vision)', contextLength: 1048576, modality: 'text+image->text' },
      { id: 'gemini-2.0-flash', name: 'Gemini 2.0 Flash (Vision)', contextLength: 1048576, modality: 'text+image->text' },
    ],
  },
  deepseek: {
    id: 'deepseek',
    shortLabel: 'DeepSeek',
    title: 'DeepSeek AI Assistant',
    subtitle:
      'Cost-effective DeepSeek V3/R1 API for structured Excel, CSV, and email text extraction (text-only).',
    keyLabel: 'DeepSeek API Key',
    placeholder: 'sk-...',
    defaultModel: 'deepseek-chat',
    guardrail:
      'Your DeepSeek API key is stored only in Windows Credential Manager (never in SQLite). Note: DeepSeek chat endpoints accept text/spreadsheet data only; scanned image pages are automatically omitted.',
    fetchLabel: 'Fetch Live DeepSeek Models',
    catalogTitle: 'Live DeepSeek Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) for your DeepSeek API key.',
    presets: [
      { id: 'deepseek-chat', name: 'DeepSeek Chat (V3 — Excel & Text)', contextLength: 65536, modality: 'text->text' },
      { id: 'deepseek-reasoner', name: 'DeepSeek Reasoner (R1 — Complex Text)', contextLength: 65536, modality: 'text->text' },
    ],
  },
  anthropic: {
    id: 'anthropic',
    shortLabel: 'Claude (Anthropic)',
    title: 'Anthropic Claude AI Assistant',
    subtitle:
      'Direct Anthropic Messages API supporting Claude Sonnet & Haiku with Vision and high-accuracy invoice parsing.',
    keyLabel: 'Anthropic Claude API Key',
    placeholder: 'sk-ant-...',
    defaultModel: 'claude-sonnet-4-20250514',
    guardrail:
      'Your Anthropic API key is stored only in Windows Credential Manager (never in SQLite). Supports scanned invoice/BL images and complex multi-page logistics PDFs.',
    fetchLabel: 'Fetch Live Claude Models',
    catalogTitle: 'Live Anthropic Claude Catalog',
    dailyLimitHint: 'Daily call limit (1–5000 UTC) for your Anthropic API key.',
    presets: [
      { id: 'claude-sonnet-4-20250514', name: 'Claude Sonnet 4 (Recommended + Vision)', contextLength: 200000, modality: 'text+image->text' },
      { id: 'claude-3-7-sonnet-latest', name: 'Claude 3.7 Sonnet (Vision)', contextLength: 200000, modality: 'text+image->text' },
      { id: 'claude-3-5-haiku-latest', name: 'Claude 3.5 Haiku (Fast + Vision)', contextLength: 200000, modality: 'text+image->text' },
    ],
  },
};

const PROVIDER_ORDER: AIProviderId[] = ['openrouter', 'openai', 'google', 'deepseek', 'anthropic'];

function normalizeProviderId(raw?: string): AIProviderId {
  switch ((raw ?? '').trim().toLowerCase()) {
    case 'openai':
    case 'chatgpt':
      return 'openai';
    case 'google':
    case 'gemini':
      return 'google';
    case 'deepseek':
      return 'deepseek';
    case 'anthropic':
    case 'claude':
      return 'anthropic';
    default:
      return 'openrouter';
  }
}

export function OpenRouterAISettingsCard() {
  const { hasPermission } = useAuth();
  const canManageAI =
    hasPermission('admin.system_tools') ||
    hasPermission('automation.system_agent') ||
    hasPermission('backup.settings');

  const [settings, setSettings] = React.useState<AISettings | null>(null);
  const [provider, setProvider] = React.useState<AIProviderId>('openrouter');
  const [apiKeyInput, setApiKeyInput] = React.useState('');
  const [primaryModel, setPrimaryModel] = React.useState('openrouter/free');
  const [fallbackModelsText, setFallbackModelsText] = React.useState('');
  const [dailyLimit, setDailyLimit] = React.useState('45');
  const [enabled, setEnabled] = React.useState(false);
  const [redactSensitive, setRedactSensitive] = React.useState(true);

  const [freeModels, setFreeModels] = React.useState<AIFreeModelOption[]>(DEFAULT_FREE_MODEL_PRESETS);
  const [loadingModels, setLoadingModels] = React.useState(false);
  const [modelsLoadedFromLive, setModelsLoadedFromLive] = React.useState(false);
  const [modelFilter, setModelFilter] = React.useState('');

  const [savingKey, setSavingKey] = React.useState(false);
  const [savingConfig, setSavingConfig] = React.useState(false);
  const [testing, setTesting] = React.useState(false);
  const [testResult, setTestResult] = React.useState<AIConnectionTestResult | null>(null);

  const applyLoadedSettings = React.useCallback((loaded: AISettings) => {
    const nextProvider = normalizeProviderId(loaded.provider);
    setSettings(loaded);
    setProvider(nextProvider);
    setEnabled(loaded.enabled);
    setPrimaryModel(loaded.primaryModel || PROVIDER_META[nextProvider].defaultModel);
    setFallbackModelsText((loaded.fallbackModels || []).join(', '));
    setDailyLimit(String(loaded.dailyCallLimit || 45));
    setRedactSensitive(loaded.redactSensitiveData);
    setFreeModels(PROVIDER_META[nextProvider].presets);
    setModelsLoadedFromLive(false);
  }, []);

  React.useEffect(() => {
    let active = true;
    void aiService
      .getSettings()
      .then((loaded) => {
        if (active && loaded) {
          applyLoadedSettings(loaded);
        }
      })
      .catch(() => {
        // Optional service in isolated unit tests without AI mocks.
      });
    return () => {
      active = false;
    };
  }, [applyLoadedSettings]);

  if (!settings) {
    return null;
  }

  const meta = PROVIDER_META[provider];
  const configuredHintForProvider =
    settings.configuredProviders?.[provider] ??
    (provider === normalizeProviderId(settings.provider) ? settings.apiKeyHint : '');
  const activeHasKey =
    Boolean(configuredHintForProvider) ||
    (provider === normalizeProviderId(settings.provider) && settings.hasApiKey);

  const handleSelectProvider = (nextId: AIProviderId) => {
    if (nextId === provider) return;
    setProvider(nextId);
    setTestResult(null);
    setModelsLoadedFromLive(false);
    setModelFilter('');
    setFreeModels(PROVIDER_META[nextId].presets);
    setPrimaryModel(PROVIDER_META[nextId].defaultModel);
    if (nextId !== 'openrouter') {
      const nonFreeFallbacks = fallbackModelsText
        .split(',')
        .map((s) => s.trim())
        .filter((s) => s !== '' && !s.includes(':free') && s !== 'openrouter/free');
      setFallbackModelsText(nonFreeFallbacks.join(', '));
    }
  };

  const handleSaveKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!apiKeyInput.trim()) {
      toast.error(`Enter a ${meta.shortLabel} API key first`);
      return;
    }
    setSavingKey(true);
    setTestResult(null);
    try {
      const updated =
        provider === 'openrouter' || typeof aiService.saveProviderAPIKey !== 'function'
          ? await aiService.saveAPIKey(apiKeyInput.trim())
          : await aiService.saveProviderAPIKey(provider, apiKeyInput.trim());
      if (updated) {
        const merged: AISettings = {
          ...updated,
          provider,
          configuredProviders: {
            ...(updated.configuredProviders ?? {}),
            [provider]: updated.configuredProviders?.[provider] || updated.apiKeyHint || 'Saved',
          },
        };
        setSettings(merged);
      }
      setApiKeyInput('');
      toast.success(`${meta.shortLabel} API key saved securely in Windows Credential Manager`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingKey(false);
    }
  };

  const handleDeleteKey = async () => {
    setSavingKey(true);
    setTestResult(null);
    try {
      const updated =
        provider === 'openrouter' || typeof aiService.deleteProviderAPIKey !== 'function'
          ? await aiService.deleteAPIKey()
          : await aiService.deleteProviderAPIKey(provider);
      if (updated) {
        setSettings({ ...updated, provider });
      }
      toast.success(`${meta.shortLabel} API key removed from Credential Manager`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingKey(false);
    }
  };

  const handleSaveConfig = async (silent = false) => {
    setSavingConfig(true);
    try {
      const parsedLimit = Number.parseInt(dailyLimit, 10);
      const fallbacks = fallbackModelsText
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);

      const payload = {
        enabled,
        ...(provider !== 'openrouter' || settings.provider !== undefined ? { provider } : {}),
        primaryModel: primaryModel.trim() || meta.defaultModel,
        fallbackModels: fallbacks,
        dailyCallLimit: Number.isFinite(parsedLimit) && parsedLimit > 0 ? parsedLimit : 45,
        redactSensitiveData: redactSensitive,
      };
      const updated = await aiService.saveSettings(payload);
      applyLoadedSettings(updated);
      if (!silent) {
        toast.success(`${meta.shortLabel} AI settings saved`);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingConfig(false);
    }
  };

  const handleTestConnection = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const savedProvider = normalizeProviderId(settings.provider);
      const dirtyProviderOrModel =
        provider !== savedProvider || (primaryModel.trim() || meta.defaultModel) !== settings.primaryModel;
      if (canManageAI && dirtyProviderOrModel) {
        await handleSaveConfig(true);
      }
      const res = await aiService.testConnection();
      setTestResult(res);
      if (res.success) {
        toast.success(`${meta.shortLabel} connected (${res.modelUsed || primaryModel})`);
        const refreshed = await aiService.getSettings();
        applyLoadedSettings(refreshed);
      } else {
        toast.error(res.message || `${meta.shortLabel} connection test failed`);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setTesting(false);
    }
  };

  const handleRefreshFreeModels = async () => {
    setLoadingModels(true);
    try {
      const live =
        provider === 'openrouter' || typeof aiService.listProviderModels !== 'function'
          ? await aiService.listFreeModels()
          : await aiService.listProviderModels(provider);
      if (live.length > 0) {
        setFreeModels(live);
        setModelsLoadedFromLive(true);
        toast.success(`Loaded ${live.length} live models from ${meta.shortLabel}`);
      } else {
        toast.warning(`No models returned by ${meta.shortLabel}`);
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoadingModels(false);
    }
  };

  const handleAddFallbackModel = (modelId: string) => {
    const existing = fallbackModelsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    if (!existing.includes(modelId) && modelId !== primaryModel.trim()) {
      setFallbackModelsText([...existing, modelId].join(', '));
      toast.success(`Added ${modelId} to fallbacks`);
    }
  };

  const presetMatches = freeModels.some((p) => p.id === primaryModel);
  const embedModelSelected = primaryModel.toLowerCase().includes('embed');
  const filteredCatalog = freeModels.filter((m) => {
    const q = modelFilter.trim().toLowerCase();
    if (!q) return true;
    return m.id.toLowerCase().includes(q) || m.name.toLowerCase().includes(q);
  });

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <CardTitle className="flex items-center gap-2 text-base">
              <Sparkles className="h-4 w-4 text-primary" />
              {meta.title}
            </CardTitle>
            <CardDescription className="text-xs">
              {meta.subtitle}
            </CardDescription>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={settings.enabled ? 'default' : 'secondary'}>
              {settings.enabled ? 'Enabled' : 'Disabled'}
            </Badge>
            <Badge variant="outline" className="font-mono text-xs">
              Quota: {settings.callsUsedToday} / {settings.dailyCallLimit} today (UTC)
            </Badge>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-5">
        {/* Provider Selector */}
        <div className="space-y-2">
          <Label className="text-xs font-medium text-muted-foreground">
            AI Provider
          </Label>
          <div className="flex flex-wrap gap-2" role="radiogroup" aria-label="AI Provider">
            {PROVIDER_ORDER.map((pid) => {
              const pMeta = PROVIDER_META[pid];
              const isSelected = provider === pid;
              const isKeyConfigured = Boolean(
                settings.configuredProviders?.[pid] ||
                  (pid === normalizeProviderId(settings.provider) && settings.hasApiKey),
              );
              return (
                <Button
                  key={pid}
                  type="button"
                  size="sm"
                  variant={isSelected ? 'default' : 'outline'}
                  disabled={!canManageAI}
                  aria-pressed={isSelected}
                  onClick={() => handleSelectProvider(pid)}
                  className="h-8 text-xs"
                >
                  <span>{pMeta.shortLabel}</span>
                  {isKeyConfigured && (
                    <span
                      className={`ml-1.5 inline-block h-1.5 w-1.5 rounded-full ${
                        isSelected ? 'bg-primary-foreground' : 'bg-emerald-500'
                      }`}
                      title="API key saved"
                    />
                  )}
                </Button>
              );
            })}
          </div>
        </div>

        <div className="flex items-start gap-2.5 rounded-lg border border-border/80 bg-muted/30 p-3 text-xs text-muted-foreground">
          <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
          <div>
            <p className="font-medium text-foreground">Security &amp; Provider Guardrails</p>
            <p className="mt-0.5">{meta.guardrail}</p>
          </div>
        </div>

        {/* API Key Section */}
        <form onSubmit={(e) => void handleSaveKey(e)} className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Label htmlFor="openrouter-api-key" className="flex items-center gap-1.5">
              <KeyRound className="h-3.5 w-3.5 text-muted-foreground" />
              {meta.keyLabel}
            </Label>
            {activeHasKey ? (
              <Badge variant="outline" className="font-mono text-xs text-emerald-700 dark:text-emerald-300">
                Saved: {configuredHintForProvider || 'Configured'}
              </Badge>
            ) : (
              <Badge variant="outline" className="text-xs text-muted-foreground">
                Not configured
              </Badge>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              id="openrouter-api-key"
              type="password"
              value={apiKeyInput}
              onChange={(e) => setApiKeyInput(e.target.value)}
              placeholder={
                activeHasKey
                  ? `Enter new key to replace saved ${meta.shortLabel} key (${meta.placeholder})`
                  : meta.placeholder
              }
              disabled={!canManageAI || savingKey}
              className="flex-1 min-w-[240px] font-mono text-xs"
            />
            {canManageAI && (
              <>
                <Button type="submit" size="sm" disabled={savingKey || !apiKeyInput.trim()}>
                  {savingKey ? <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" /> : null}
                  Save Key
                </Button>
                {activeHasKey && (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={savingKey}
                    onClick={() => void handleDeleteKey()}
                  >
                    <Trash2 className="mr-1.5 h-3.5 w-3.5 text-destructive" />
                    Remove
                  </Button>
                )}
              </>
            )}
          </div>
        </form>

        {/* Toggles & Model Config */}
        <div className="grid gap-4 md:grid-cols-2">
          <div className="flex items-center justify-between rounded-lg border p-3">
            <div>
              <Label htmlFor="ai-enabled-switch" className="text-sm font-medium">
                Enable AI Tools
              </Label>
              <p className="text-xs text-muted-foreground">
                Allow Email AI Inbox, Error Explainer, and Expense AI Text Parser.
              </p>
            </div>
            <Switch
              id="ai-enabled-switch"
              checked={enabled}
              onCheckedChange={setEnabled}
              disabled={!canManageAI}
            />
          </div>

          <div className="flex items-center justify-between rounded-lg border p-3">
            <div>
              <Label htmlFor="ai-redact-switch" className="text-sm font-medium">
                Redact Sensitive Data
              </Label>
              <p className="text-xs text-muted-foreground">
                Mask GSTIN, PAN, IEC, emails, and 10+ digit numbers before sending.
              </p>
            </div>
            <Switch
              id="ai-redact-switch"
              checked={redactSensitive}
              onCheckedChange={setRedactSensitive}
              disabled={!canManageAI}
            />
          </div>
        </div>

        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="ai-primary-model">Primary Model</Label>
              {canManageAI && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 px-2 text-xs"
                  disabled={loadingModels || (provider !== 'openrouter' && !activeHasKey)}
                  onClick={() => void handleRefreshFreeModels()}
                >
                  {loadingModels ? (
                    <Loader2 className="mr-1 h-3 w-3 animate-spin" />
                  ) : (
                    <RefreshCw className="mr-1 h-3 w-3" />
                  )}
                  {meta.fetchLabel}
                </Button>
              )}
            </div>
            <Select
              value={presetMatches ? primaryModel : '__custom__'}
              onValueChange={(val) => {
                if (val !== '__custom__') setPrimaryModel(val);
              }}
              disabled={!canManageAI}
            >
              <SelectTrigger id="ai-primary-model">
                <SelectValue placeholder={`Choose ${meta.shortLabel} model`} />
              </SelectTrigger>
              <SelectContent>
                {freeModels.map((preset) => (
                  <SelectItem key={preset.id} value={preset.id}>
                    {preset.name}
                    {preset.contextLength > 0 ? ` (${Math.round(preset.contextLength / 1000)}k ctx)` : ''}
                  </SelectItem>
                ))}
                {!presetMatches && <SelectItem value="__custom__">Custom ({primaryModel})</SelectItem>}
              </SelectContent>
            </Select>
            <Input
              value={primaryModel}
              onChange={(e) => setPrimaryModel(e.target.value)}
              placeholder={meta.defaultModel}
              disabled={!canManageAI}
              className="font-mono text-xs"
            />
            {embedModelSelected && (
              <p className="flex items-center gap-1 text-[11px] text-amber-600 dark:text-amber-400">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                Embedding models (*-embed-*) only generate vectors and cannot run chat completions. Pick a chat model instead.
              </p>
            )}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="ai-daily-limit">Daily Call Budget (UTC)</Label>
            <Input
              id="ai-daily-limit"
              type="number"
              min={1}
              max={5000}
              value={dailyLimit}
              onChange={(e) => setDailyLimit(e.target.value)}
              disabled={!canManageAI}
            />
            <p className="text-[11px] text-muted-foreground">{meta.dailyLimitHint}</p>
          </div>
        </div>

        {modelsLoadedFromLive && (
          <div className="space-y-2 rounded-lg border border-border/80 bg-muted/20 p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-medium">
                {meta.catalogTitle} ({filteredCatalog.length})
              </span>
              <Input
                value={modelFilter}
                onChange={(e) => setModelFilter(e.target.value)}
                placeholder="Search model..."
                className="h-7 w-full sm:w-64 text-xs"
              />
            </div>
            <div className="max-h-44 space-y-1 overflow-y-auto pr-1">
              {filteredCatalog.map((m) => (
                <div
                  key={m.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded border bg-background px-2.5 py-1.5 text-xs"
                >
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-medium">{m.name}</div>
                    <div className="truncate font-mono text-[11px] text-muted-foreground">
                      {m.id}
                      {m.contextLength > 0 ? ` • ${Math.round(m.contextLength / 1000)}k ctx` : ''}
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <Button
                      type="button"
                      size="sm"
                      variant={primaryModel === m.id ? 'default' : 'outline'}
                      className="h-6 px-2 text-[11px]"
                      onClick={() => setPrimaryModel(m.id)}
                    >
                      {primaryModel === m.id ? 'Primary' : 'Set Primary'}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      className="h-6 px-2 text-[11px]"
                      onClick={() => handleAddFallbackModel(m.id)}
                    >
                      + Fallback
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}

        <div className="space-y-1.5">
          <Label htmlFor="ai-fallback-models">Fallback Models (comma-separated, optional)</Label>
          <Input
            id="ai-fallback-models"
            value={fallbackModelsText}
            onChange={(e) => setFallbackModelsText(e.target.value)}
            placeholder={
              provider === 'openrouter'
                ? 'meta-llama/llama-3.3-70b-instruct:free, qwen/qwen-2.5-72b-instruct:free'
                : 'Optional backup model IDs from the same provider'
            }
            disabled={!canManageAI}
            className="font-mono text-xs"
          />
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          {canManageAI ? (
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" onClick={() => void handleSaveConfig(false)} disabled={savingConfig}>
                {savingConfig ? <Loader2 className="mr-1.5 h-4 w-4 animate-spin" /> : null}
                Save AI Settings
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => void handleTestConnection()}
                disabled={testing || !activeHasKey}
              >
                {testing ? (
                  <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
                ) : (
                  <Wifi className="mr-1.5 h-4 w-4" />
                )}
                Test Connection
              </Button>
            </div>
          ) : (
            <span className="text-xs text-muted-foreground">
              Administrator or Manager permission is required to modify AI settings.
            </span>
          )}

          {testResult && (
            <div
              className={`flex items-center gap-1.5 text-xs ${
                testResult.success ? 'text-emerald-600 dark:text-emerald-400' : 'text-destructive'
              }`}
            >
              {testResult.success && <CheckCircle2 className="h-4 w-4" />}
              <span>
                {testResult.success
                  ? `${testResult.message} • ${testResult.modelUsed} (${testResult.latencyMs}ms)`
                  : testResult.message}
              </span>
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
