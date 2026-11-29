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

const DEFAULT_FREE_MODEL_PRESETS: AIFreeModelOption[] = [
  { id: 'openrouter/free', name: 'openrouter/free (Auto Free Router)', contextLength: 0, modality: 'text->text' },
  { id: 'meta-llama/llama-3.3-70b-instruct:free', name: 'Llama 3.3 70B Instruct (:free)', contextLength: 131072, modality: 'text->text' },
  { id: 'qwen/qwen-2.5-72b-instruct:free', name: 'Qwen 2.5 72B Instruct (:free)', contextLength: 32768, modality: 'text->text' },
  { id: 'google/gemma-3-27b-it:free', name: 'Gemma 3 27B IT (:free)', contextLength: 96000, modality: 'text+image->text' },
];

export function OpenRouterAISettingsCard() {
  const { hasPermission } = useAuth();
  const canManageAI =
    hasPermission('admin.system_tools') ||
    hasPermission('automation.system_agent') ||
    hasPermission('backup.settings');

  const [settings, setSettings] = React.useState<AISettings | null>(null);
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
    setSettings(loaded);
    setEnabled(loaded.enabled);
    setPrimaryModel(loaded.primaryModel || 'openrouter/free');
    setFallbackModelsText((loaded.fallbackModels || []).join(', '));
    setDailyLimit(String(loaded.dailyCallLimit || 45));
    setRedactSensitive(loaded.redactSensitiveData);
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

  const handleSaveKey = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!apiKeyInput.trim()) {
      toast.error('Enter an OpenRouter API key first');
      return;
    }
    setSavingKey(true);
    setTestResult(null);
    try {
      const updated = await aiService.saveAPIKey(apiKeyInput.trim());
      applyLoadedSettings(updated);
      setApiKeyInput('');
      toast.success('OpenRouter API key saved securely in Windows Credential Manager');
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
      const updated = await aiService.deleteAPIKey();
      applyLoadedSettings(updated);
      toast.success('OpenRouter API key removed from Credential Manager');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingKey(false);
    }
  };

  const handleSaveConfig = async () => {
    setSavingConfig(true);
    try {
      const parsedLimit = Number.parseInt(dailyLimit, 10);
      const fallbacks = fallbackModelsText
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);

      const updated = await aiService.saveSettings({
        enabled,
        primaryModel: primaryModel.trim() || 'openrouter/free',
        fallbackModels: fallbacks,
        dailyCallLimit: Number.isFinite(parsedLimit) && parsedLimit > 0 ? parsedLimit : 45,
        redactSensitiveData: redactSensitive,
      });
      applyLoadedSettings(updated);
      toast.success('OpenRouter AI settings saved');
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
      const res = await aiService.testConnection();
      setTestResult(res);
      if (res.success) {
        toast.success(`OpenRouter connected (${res.modelUsed || primaryModel})`);
        const refreshed = await aiService.getSettings();
        applyLoadedSettings(refreshed);
      } else {
        toast.error(res.message || 'OpenRouter connection test failed');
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
      const live = await aiService.listFreeModels();
      if (live.length > 0) {
        setFreeModels(live);
        setModelsLoadedFromLive(true);
        toast.success(`Loaded ${live.length} live :free text chat models from OpenRouter`);
      } else {
        toast.warning('No :free text models returned by OpenRouter');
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
              OpenRouter AI Assistant (Free Models)
            </CardTitle>
            <CardDescription className="text-xs">
              Opt-in helper for Error Center explanations, unstructured CHA expense text parsing, and follow-up drafts using OpenRouter :free models.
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
        <div className="flex items-start gap-2.5 rounded-lg border border-border/80 bg-muted/30 p-3 text-xs text-muted-foreground">
          <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
          <div>
            <p className="font-medium text-foreground">Security &amp; Free-Tier Guardrails</p>
            <p className="mt-0.5">
              Your API key is stored only in Windows Credential Manager (never in SQLite). OpenRouter :free models are rate-limited (20 RPM, 50/day or 1,000/day with $10+ lifetime credits), and external providers may retain free prompts — keep redaction enabled and verify all AI drafts before saving.
            </p>
          </div>
        </div>

        {/* API Key Section */}
        <form onSubmit={(e) => void handleSaveKey(e)} className="space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Label htmlFor="openrouter-api-key" className="flex items-center gap-1.5">
              <KeyRound className="h-3.5 w-3.5 text-muted-foreground" />
              OpenRouter API Key
            </Label>
            {settings.hasApiKey ? (
              <Badge variant="outline" className="font-mono text-xs text-emerald-700 dark:text-emerald-300">
                Saved: {settings.apiKeyHint}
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
              placeholder={settings.hasApiKey ? 'Enter new key to replace saved key (sk-or-v1-...)' : 'sk-or-v1-...'}
              disabled={!canManageAI || savingKey}
              className="flex-1 min-w-[240px] font-mono text-xs"
            />
            {canManageAI && (
              <>
                <Button type="submit" size="sm" disabled={savingKey || !apiKeyInput.trim()}>
                  {savingKey ? <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" /> : null}
                  Save Key
                </Button>
                {settings.hasApiKey && (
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
                Allow Error Explainer and Expense AI Text Parser.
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
              <Label htmlFor="ai-primary-model">Primary :free Model</Label>
              {canManageAI && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 px-2 text-xs"
                  disabled={loadingModels}
                  onClick={() => void handleRefreshFreeModels()}
                >
                  {loadingModels ? (
                    <Loader2 className="mr-1 h-3 w-3 animate-spin" />
                  ) : (
                    <RefreshCw className="mr-1 h-3 w-3" />
                  )}
                  Fetch Live :free Models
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
                <SelectValue placeholder="Choose OpenRouter :free model" />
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
              placeholder="openrouter/free"
              disabled={!canManageAI}
              className="font-mono text-xs"
            />
            {embedModelSelected && (
              <p className="flex items-center gap-1 text-[11px] text-amber-600 dark:text-amber-400">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                Embedding models (*-embed-*) only generate vectors and cannot run chat completions. Pick a text :free model instead.
              </p>
            )}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="ai-daily-limit">Daily Call Budget (UTC)</Label>
            <Input
              id="ai-daily-limit"
              type="number"
              min={1}
              max={1000}
              value={dailyLimit}
              onChange={(e) => setDailyLimit(e.target.value)}
              disabled={!canManageAI}
            />
            <p className="text-[11px] text-muted-foreground">
              Recommended: 45 for standard free accounts (50/day limit), or up to 1000 if $10+ credits added.
            </p>
          </div>
        </div>

        {modelsLoadedFromLive && (
          <div className="space-y-2 rounded-lg border border-border/80 bg-muted/20 p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-medium">
                Live OpenRouter Text :free Catalog ({filteredCatalog.length})
              </span>
              <Input
                value={modelFilter}
                onChange={(e) => setModelFilter(e.target.value)}
                placeholder="Search model (e.g. llama, qwen, nemotron, gemma)..."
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
          <Label htmlFor="ai-fallback-models">Fallback :free Models (comma-separated)</Label>
          <Input
            id="ai-fallback-models"
            value={fallbackModelsText}
            onChange={(e) => setFallbackModelsText(e.target.value)}
            placeholder="meta-llama/llama-3.3-70b-instruct:free, qwen/qwen-2.5-72b-instruct:free"
            disabled={!canManageAI}
            className="font-mono text-xs"
          />
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
          {canManageAI ? (
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" onClick={() => void handleSaveConfig()} disabled={savingConfig}>
                {savingConfig ? <Loader2 className="mr-1.5 h-4 w-4 animate-spin" /> : null}
                Save AI Settings
              </Button>
              <Button
                type="button"
                variant="outline"
                onClick={() => void handleTestConnection()}
                disabled={testing || !settings.hasApiKey}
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
