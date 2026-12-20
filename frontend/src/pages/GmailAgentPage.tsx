import * as React from 'react';
import { Link } from 'react-router-dom';
import { Events } from '@wailsio/runtime';
import {
  AlertTriangle,
  CheckCircle2,
  Copy,
  ExternalLink,
  Eye,
  FileSpreadsheet,
  FileText,
  Info,
  Loader2,
  Lock,
  Mail,
  PanelLeftClose,
  PanelLeftOpen,
  Paperclip,
  Plus,
  RefreshCw,
  Settings2,
  ShieldAlert,
  Sparkles,
  Trash2,
  X,
  XCircle,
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
import { SearchableCombobox, type ComboboxOption } from '@/components/ui/searchable-combobox';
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
import { Textarea } from '@/components/ui/textarea';
import { useAuth } from '@/contexts/AuthContext';
import {
  PROVIDER_META,
  PROVIDER_ORDER,
  normalizeOptionalProviderId,
  normalizeProviderId,
  type AIProviderId,
} from '@/lib/ai-providers';
import { aiService, type AISettings } from '@/services/ai-service';
import { openExternalURL } from '@/services/app-service';
import {
  GmailV2SubProposalEditor,
  V2_SUB_PROPOSAL_ACTIONS,
} from '@/components/gmail/GmailV2SubProposalEditor';
import { GmailVendorMemoryTab } from '@/components/gmail/GmailVendorMemoryTab';
import {
  gmailAgentService,
  type ApproveGmailInvoiceLineInput,
  type GmailAgentConfig,
  type GmailAttachmentPayload,
  type GmailEmailAttachmentInfo,
  type GmailExtractedContainer,
  type GmailExtractedLine,
  type GmailOAuthStatus,
  type GmailProposalDetail,
  type GmailProposalSummary,
  type GmailSyncCounts,
} from '@/services/gmail-agent-service';
import { optionsService, supplierService, type LookupOption, type Supplier } from '@/services/master-service';

type QueueFilter = 'NEEDS_ACTION' | 'APPROVED' | 'REJECTED_IGNORED';

const CONTAINER_SIZES = ['20FT', '40FT', '40FT_HC', '45FT', 'LCL', 'AIR'] as const;

const SHIPMENT_MODES = ['Sea', 'Air', 'Road', 'Rail', 'Courier'] as const;
const SHIPMENT_TYPES = ['FCL', 'LCL', 'Air Cargo', 'Courier', 'Breakbulk'] as const;
const DEFAULT_INCOTERMS = ['CIF', 'FOB', 'CFR', 'EXW', 'DAP', 'DDP', 'FCA', 'CPT', 'CIP'];
const DEFAULT_CATEGORIES = [
  'General',
  'Raw Materials',
  'Capital Goods',
  'Spares & Components',
  'Consumables',
  'Finished Goods',
  'Electronics',
  'Machinery',
];
const SHIPMENT_STATUSES = [
  'docs-rcvd',
  'in-transit',
  'customs-clearance',
  'ready-dly',
  'in-warehouse',
  'partially-delivered',
  'delivered',
  'cancelled',
  'finalized',
  'closed',
  'completed',
];
const DO_STATUSES = ['PENDING', 'HOLD_CHARGES', 'RELEASED', 'NOT_REQUIRED'] as const;

const POLLING_OPTIONS = [
  { value: 0, label: 'Manual Only' },
  { value: 5, label: 'Every 5 mins' },
  { value: 15, label: 'Every 15 mins' },
  { value: 30, label: 'Every 30 mins' },
  { value: 60, label: 'Every 60 mins' },
];

interface EditableProposalLine extends Omit<GmailExtractedLine, 'quantity' | 'unitPrice'> {
  quantity: string;
  unitPrice: string;
}

interface EditableProposalForm {
  supplierId: string;
  goodsCategory: string;
  incoterm: string;
  shipmentMode: string;
  shipmentType: string;
  status: string;
  invoiceNumber: string;
  invoiceDate: string;
  currency: string;
  invoiceValue: string;
  blAwbNumber: string;
  blAwbDate: string;
  vesselName: string;
  forwarderName: string;
  chaName: string;
  doNumber: string;
  doReleaseDate: string;
  doStatus: string;
  etd: string;
  eta: string;
  revisedEta: string;
  actualEtd: string;
  actualEta: string;
  grossWeightKg: string;
  containers: GmailExtractedContainer[];
  lines: EditableProposalLine[];
  selectedDiffFields: string[];
  createDraftInvoice: boolean;
}

function formatDateTime(iso?: string): string {
  if (!iso) return 'Never';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString();
}

function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function extractOAuthState(url: string): string {
  try {
    return new URL(url).searchParams.get('state') || '';
  } catch {
    return '';
  }
}

function decodeBase64Utf8(base64: string): string {
  try {
    const bin = atob(base64.replace(/\s+/g, ''));
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) {
      bytes[i] = bin.charCodeAt(i);
    }
    return new TextDecoder().decode(bytes);
  } catch {
    return '';
  }
}

function normalizeShipmentMode(raw?: string): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return 'Sea';
  const key = trimmed.toLowerCase().replace(/[_-]+/g, ' ').replace(/\s+/g, ' ');
  switch (key) {
    case 'sea':
    case 'ocean':
    case 'sea freight':
    case 'maritime':
    case 'vessel':
      return 'Sea';
    case 'air':
    case 'air freight':
    case 'airfreight':
    case 'air cargo':
    case 'flight':
      return 'Air';
    case 'road':
    case 'road transport':
    case 'truck':
    case 'surface':
      return 'Road';
    case 'rail':
    case 'rail freight':
    case 'train':
      return 'Rail';
    case 'courier':
    case 'express':
    case 'express courier':
    case 'parcel':
      return 'Courier';
    default:
      return trimmed;
  }
}

function normalizeShipmentType(raw?: string): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return 'FCL';
  const key = trimmed.toLowerCase().replace(/[_-]+/g, ' ').replace(/\s+/g, ' ');
  switch (key) {
    case 'fcl':
    case 'full container':
    case 'full container load':
      return 'FCL';
    case 'lcl':
    case 'less than container':
    case 'less than container load':
    case 'consolidation':
      return 'LCL';
    case 'air':
    case 'air cargo':
    case 'aircargo':
    case 'air freight':
      return 'Air Cargo';
    case 'courier':
    case 'courier parcel':
    case 'express':
      return 'Courier';
    case 'breakbulk':
    case 'break bulk':
      return 'Breakbulk';
    default:
      return trimmed;
  }
}

function normalizeShipmentStatus(raw?: string): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return 'docs-rcvd';
  const key = trimmed.toLowerCase().replace(/[_-]+/g, ' ').replace(/\s+/g, ' ');
  switch (key) {
    case 'docs rcvd':
    case 'docu received':
    case 'documents received':
    case 'docs received':
    case 'document received':
      return 'docs-rcvd';
    case 'in transit':
    case 'intransit':
    case 'transit':
    case 'shipped':
    case 'departed':
    case 'on water':
    case 'sailing':
      return 'in-transit';
    case 'customs clearance':
    case 'customs':
    case 'under clearance':
    case 'clearance':
      return 'customs-clearance';
    case 'ready dly':
    case 'ready for delivery':
    case 'ready delivery':
    case 'do released':
      return 'ready-dly';
    case 'in warehouse':
    case 'warehouse':
    case 'warehoused':
      return 'in-warehouse';
    case 'partially delivered':
    case 'partial delivery':
      return 'partially-delivered';
    case 'delivered':
      return 'delivered';
    case 'cancelled':
    case 'canceled':
      return 'cancelled';
    case 'finalized':
    case 'finalised':
      return 'finalized';
    case 'closed':
      return 'closed';
    case 'completed':
      return 'completed';
    default:
      return trimmed;
  }
}

function normalizeContainerSizeType(raw?: string): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return '40FT';
  const key = trimmed.toLowerCase().replace(/['"`_\-\s]+/g, '');
  switch (key) {
    case '20':
    case '20ft':
    case '20gp':
    case '20dv':
    case '20dc':
    case '20st':
    case '20standard':
      return '20FT';
    case '40':
    case '40ft':
    case '40gp':
    case '40dv':
    case '40dc':
    case '40st':
    case '40standard':
      return '40FT';
    case '40hc':
    case '40hq':
    case '40fthc':
    case '40highcube':
    case '40fthighcube':
      return '40FT_HC';
    case '45':
    case '45ft':
    case '45hc':
    case '45hq':
    case '45gp':
      return '45FT';
    case 'lcl':
      return 'LCL';
    case 'air':
      return 'AIR';
    default:
      return trimmed.toUpperCase();
  }
}

function withCurrentOption(baseOptions: readonly string[], current?: string): string[] {
  const clean = (current ?? '').trim();
  if (!clean || baseOptions.includes(clean)) {
    return [...baseOptions];
  }
  return [clean, ...baseOptions];
}

function buildInitialForm(detail: GmailProposalDetail): EditableProposalForm {
  const ext = detail.extracted;
  const diff = detail.diff;
  const selectedFields = (diff.fields ?? []).filter((f) => f.selected).map((f) => f.field);

  const rawContainers: GmailExtractedContainer[] =
    ext.containers && ext.containers.length > 0
      ? ext.containers
      : diff.addContainers ?? [];
  const containers: GmailExtractedContainer[] = rawContainers.map((c) => ({
    ...c,
    containerSizeType: normalizeContainerSizeType(c.containerSizeType),
  }));

  const lines: EditableProposalLine[] = (ext.lines ?? []).map((ln) => ({
    ...ln,
    quantity: ln.quantity !== undefined && ln.quantity !== null ? String(ln.quantity) : '0',
    unitPrice: ln.unitPrice !== undefined && ln.unitPrice !== null ? String(ln.unitPrice) : '0',
  }));

  const shouldCreateInvoice =
    !diff.invoiceAlreadyExists &&
    (diff.invoiceAction === 'ADD_INVOICE' ||
      (detail.summary.proposalAction === 'CREATE_SHIPMENT' && lines.length > 0));

  return {
    supplierId: detail.summary.resolvedSupplierId || diff.matchedSupplierId || '',
    goodsCategory: (ext.goodsCategory || '').trim() || 'General',
    incoterm: (ext.incoterm || '').trim() || 'CIF',
    shipmentMode: normalizeShipmentMode(ext.shipmentMode),
    shipmentType: normalizeShipmentType(ext.shipmentType),
    status: normalizeShipmentStatus(ext.status),
    invoiceNumber: ext.invoiceNumber || '',
    invoiceDate: ext.invoiceDate || '',
    currency: ext.currency || 'USD',
    invoiceValue: ext.totalValue ? String(ext.totalValue) : '0',
    blAwbNumber: ext.blAwbNumber || '',
    blAwbDate: ext.blAwbDate || '',
    vesselName: ext.vesselName || '',
    forwarderName: ext.forwarderName || '',
    chaName: ext.chaName || '',
    doNumber: ext.doNumber || '',
    doReleaseDate: ext.doReleaseDate || '',
    doStatus: ext.doStatus || 'PENDING',
    etd: ext.etd || '',
    eta: ext.eta || '',
    revisedEta: ext.revisedEta || '',
    actualEtd: ext.actualEtd || '',
    actualEta: ext.actualEta || '',
    grossWeightKg: ext.grossWeightKg ? String(ext.grossWeightKg) : '0',
    containers,
    lines,
    selectedDiffFields: selectedFields,
    createDraftInvoice: shouldCreateInvoice,
  };
}

function approvalBadgeVariant(status: string): 'default' | 'secondary' | 'destructive' | 'outline' {
  switch (status) {
    case 'APPROVED':
      return 'default';
    case 'NEEDS_MASTER_DATA':
    case 'REJECTED':
      return 'destructive';
    case 'PENDING_REVIEW':
      return 'secondary';
    default:
      return 'outline';
  }
}

export function GmailAgentPage() {
  const { hasPermission } = useAuth();
  const canWrite = hasPermission('data.write');
  const canManageSettings = hasPermission('backup.settings');

  const [oauthStatus, setOauthStatus] = React.useState<GmailOAuthStatus | null>(null);
  const [config, setConfig] = React.useState<GmailAgentConfig | null>(null);
  const [aiSettings, setAiSettings] = React.useState<AISettings | null>(null);
  const [savingAiProvider, setSavingAiProvider] = React.useState(false);
  const [counts, setCounts] = React.useState<GmailSyncCounts>({
    pendingReview: 0,
    needsMasterData: 0,
    needsActionTotal: 0,
    pendingPrepEmails: 0,
    approvedCount: 0,
    rejectedCount: 0,
    ignoredCount: 0,
    obsoleteCount: 0,
  });

  const [queueFilter, setQueueFilter] = React.useState<QueueFilter>('NEEDS_ACTION');
  const [actionFilter, setActionFilter] = React.useState<string>('ALL');
  const [vendorMemoryOpen, setVendorMemoryOpen] = React.useState(false);
  const [queueOpen, setQueueOpen] = React.useState(true);
  const [proposals, setProposals] = React.useState<GmailProposalSummary[]>([]);
  const [loadingList, setLoadingList] = React.useState(true);
  const [selectedProposalId, setSelectedProposalId] = React.useState<string>('');
  const selectedProposalIdRef = React.useRef<string>('');
  selectedProposalIdRef.current = selectedProposalId;
  const [detail, setDetail] = React.useState<GmailProposalDetail | null>(null);
  const [loadingDetail, setLoadingDetail] = React.useState(false);
  const [form, setForm] = React.useState<EditableProposalForm | null>(null);
  const [bulkLineContainer, setBulkLineContainer] = React.useState('');
  const [linesEdited, setLinesEdited] = React.useState(false);
  const [aiInstruction, setAiInstruction] = React.useState('');

  const [suppliers, setSuppliers] = React.useState<Supplier[]>([]);
  const [lookupOptions, setLookupOptions] = React.useState<Record<string, LookupOption[]>>({});

  const [syncing, setSyncing] = React.useState(false);
  const [rechecking, setRechecking] = React.useState(false);
  const [reanalyzing, setReanalyzing] = React.useState(false);
  const [approving, setApproving] = React.useState(false);
  const [ignoring, setIgnoring] = React.useState(false);
  const [rejectOpen, setRejectOpen] = React.useState(false);
  const [rejectReason, setRejectReason] = React.useState('');
  const [rejecting, setRejecting] = React.useState(false);

  const [previewAttachment, setPreviewAttachment] = React.useState<GmailAttachmentPayload | null>(null);
  const [previewLoadingId, setPreviewLoadingId] = React.useState<string>('');

  // Settings drawer state
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [cfgEnabled, setCfgEnabled] = React.useState(true);
  const [cfgReuseDrive, setCfgReuseDrive] = React.useState(true);
  const [cfgAllowedSenders, setCfgAllowedSenders] = React.useState<string[]>([]);
  const [newSenderInput, setNewSenderInput] = React.useState('');
  const [cfgPollingInterval, setCfgPollingInterval] = React.useState(15);
  const [cfgLookbackDays, setCfgLookbackDays] = React.useState(7);
  const [cfgAiProvider, setCfgAiProvider] = React.useState<string>('');
  const [cfgAiModel, setCfgAiModel] = React.useState('');
  const [clientIdInput, setClientIdInput] = React.useState('');
  const [clientSecretInput, setClientSecretInput] = React.useState('');
  const [savingClient, setSavingClient] = React.useState(false);
  const [savingSettings, setSavingSettings] = React.useState(false);
  const [testingOAuth, setTestingOAuth] = React.useState(false);
  const [oauthUrl, setOauthUrl] = React.useState('');
  const [oauthManualCode, setOauthManualCode] = React.useState('');

  const syncSettingsDraftFromConfig = React.useCallback((cfg: GmailAgentConfig) => {
    setCfgEnabled(cfg.enabled);
    setCfgReuseDrive(cfg.reuseDriveOAuthClient);
    setCfgAllowedSenders(cfg.allowedSenders ?? []);
    setCfgPollingInterval(cfg.pollingIntervalMinutes);
    setCfgLookbackDays(cfg.lookbackDays || 7);
    setCfgAiProvider(normalizeOptionalProviderId(cfg.aiProvider));
    setCfgAiModel(cfg.aiModel ?? '');
  }, []);

  const loadHeaderAndCounts = React.useCallback(async () => {
    const [statusRes, cfgRes, countsRes, aiRes] = await Promise.allSettled([
      gmailAgentService.getOAuthStatus(),
      gmailAgentService.getConfig(),
      gmailAgentService.getPendingCount(),
      typeof aiService?.getSettings === 'function' ? aiService.getSettings() : Promise.resolve(null),
    ]);
    if (statusRes.status === 'fulfilled') {
      setOauthStatus(statusRes.value);
    }
    if (cfgRes.status === 'fulfilled') {
      setConfig(cfgRes.value);
    }
    if (countsRes.status === 'fulfilled') {
      setCounts(countsRes.value);
    }
    if (aiRes.status === 'fulfilled' && aiRes.value) {
      setAiSettings(aiRes.value);
    }
  }, []);

  const loadProposals = React.useCallback(
    async (filter: QueueFilter, preserveSelection = true) => {
      setLoadingList(true);
      try {
        const list = (await gmailAgentService.listProposals(filter)) ?? [];
        setProposals(list);
        setSelectedProposalId((prev) => {
          if (preserveSelection && prev && list.some((p) => p.id === prev)) {
            return prev;
          }
          return list[0]?.id ?? '';
        });
      } catch (err) {
        toast.error(err instanceof Error ? err.message : String(err));
      } finally {
        setLoadingList(false);
      }
    },
    [],
  );

  const loadDetail = React.useCallback(async (proposalId: string) => {
    if (!proposalId) {
      setDetail(null);
      setForm(null);
      return;
    }
    setLoadingDetail(true);
    try {
      const next = await gmailAgentService.getProposalDetail(proposalId);
      setDetail(next);
      setForm(buildInitialForm(next));
      setLinesEdited(false);
      setPreviewAttachment(null);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoadingDetail(false);
    }
  }, []);

  React.useEffect(() => {
    void loadHeaderAndCounts();
    void supplierService
      .list({
        search: '',
        status: 'active',
        sortBy: 'supplier_name',
        sortDir: 'asc',
        page: 1,
        pageSize: 500,
      })
      .then((res) => setSuppliers(res.items ?? []))
      .catch(() => {});
    void optionsService
      .listAll()
      .then((opts) => setLookupOptions(opts ?? {}))
      .catch(() => {});
  }, [loadHeaderAndCounts]);

  React.useEffect(() => {
    void loadProposals(queueFilter, false);
  }, [queueFilter, loadProposals]);

  React.useEffect(() => {
    setAiInstruction('');
    setLinesEdited(false);
    void loadDetail(selectedProposalId);
  }, [selectedProposalId, loadDetail]);

  React.useEffect(() => {
    const offProposals = Events.On('gmail:proposals_updated', (ev) => {
      void loadHeaderAndCounts();
      void loadProposals(queueFilter, true);
      const rawData = (ev as { data?: unknown } | undefined)?.data ?? ev;
      const payload = (Array.isArray(rawData) ? rawData[0] : rawData) as
        | { proposalId?: string; action?: string }
        | undefined;
      const activeId = selectedProposalIdRef.current;
      if (
        activeId &&
        payload?.action !== 'reanalyze_queued' &&
        (!payload?.proposalId || payload.proposalId === activeId)
      ) {
        void loadDetail(activeId);
      }
    });
    const offSync = Events.On('gmail:sync_updated', () => {
      void loadHeaderAndCounts();
      void loadProposals(queueFilter, true);
    });
    return () => {
      offProposals();
      offSync();
    };
  }, [queueFilter, loadHeaderAndCounts, loadProposals, loadDetail]);

  // Poll OAuth status while browser sign-in flow is pending inside Settings drawer
  React.useEffect(() => {
    if (!settingsOpen || !oauthUrl) return;
    const timer = window.setInterval(() => {
      void gmailAgentService
        .getOAuthStatus()
        .then((st) => {
          setOauthStatus(st);
          if (st.connected) {
            setOauthUrl('');
            setOauthManualCode('');
            toast.success(`Connected Gmail: ${st.accountEmail || 'Authorized'}`);
          }
        })
        .catch(() => {});
    }, 2500);
    return () => window.clearInterval(timer);
  }, [settingsOpen, oauthUrl]);

  const handleOpenSettings = () => {
    if (config) {
      syncSettingsDraftFromConfig(config);
    }
    setSettingsOpen(true);
  };

  const handleSyncNow = async () => {
    if (!canWrite) return;
    setSyncing(true);
    try {
      const res = await gmailAgentService.syncNow();
      toast.success(
        `Gmail sync complete: ${res.fetchedCount} fetched, ${res.newEmailsCount} new, ${res.processedCount} processed`,
      );
      await Promise.all([loadHeaderAndCounts(), loadProposals(queueFilter, true)]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
      await loadHeaderAndCounts();
    } finally {
      setSyncing(false);
    }
  };

  const handleAddSenderChip = () => {
    const cleaned = newSenderInput.trim().toLowerCase();
    if (!cleaned) return;
    if (!cfgAllowedSenders.includes(cleaned)) {
      setCfgAllowedSenders((prev) => [...prev, cleaned]);
    }
    setNewSenderInput('');
  };

  const handleRemoveSenderChip = (sender: string) => {
    setCfgAllowedSenders((prev) => prev.filter((s) => s !== sender));
  };

  const handleSaveClient = async () => {
    if (!canManageSettings) return;
    setSavingClient(true);
    try {
      await gmailAgentService.saveClientConfig({
        clientId: clientIdInput.trim(),
        clientSecret: clientSecretInput.trim(),
      });
      setClientIdInput('');
      setClientSecretInput('');
      const st = await gmailAgentService.getOAuthStatus();
      setOauthStatus(st);
      toast.success('Gmail OAuth client credentials saved');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingClient(false);
    }
  };

  const handleStartOAuth = async () => {
    if (!canManageSettings) return;
    try {
      const url = await gmailAgentService.startOAuthFlow();
      setOauthUrl(url);
      try {
        await openExternalURL(url);
        toast.info('Opened Google sign-in in your browser');
      } catch {
        toast.info('OAuth listener ready. Use Open in Browser or manual fallback below.');
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleCompleteManualOAuth = async () => {
    if (!canManageSettings || !oauthManualCode.trim()) return;
    try {
      const st = await gmailAgentService.completeOAuthCode(
        oauthManualCode.trim(),
        extractOAuthState(oauthUrl),
      );
      setOauthStatus(st);
      setOauthUrl('');
      setOauthManualCode('');
      toast.success(`Connected Gmail: ${st.accountEmail || 'Authorized'}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleTestConnection = async () => {
    if (!canManageSettings) return;
    setTestingOAuth(true);
    try {
      const st = await gmailAgentService.testConnection();
      setOauthStatus(st);
      toast.success(st.message || `Gmail connection healthy (${st.accountEmail || 'OK'})`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setTestingOAuth(false);
    }
  };

  const handleDisconnect = async () => {
    if (!canManageSettings) return;
    try {
      await gmailAgentService.disconnect();
      setOauthUrl('');
      setOauthManualCode('');
      const st = await gmailAgentService.getOAuthStatus();
      setOauthStatus(st);
      toast.success('Disconnected Gmail account');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleSaveSettings = async () => {
    if (!canManageSettings) return;
    setSavingSettings(true);
    try {
      const boundedLookback = Math.min(90, Math.max(1, Number(cfgLookbackDays) || 7));
      const nextAiProvider = normalizeOptionalProviderId(cfgAiProvider);
      const nextAiModel = cfgAiModel.trim();
      const prevAiProvider = normalizeOptionalProviderId(config?.aiProvider);
      const prevAiModel = (config?.aiModel ?? '').trim();
      const includeAiOverrides = Boolean(
        nextAiProvider || nextAiModel || prevAiProvider || prevAiModel,
      );
      const saved = await gmailAgentService.saveConfig({
        enabled: cfgEnabled,
        reuseDriveOAuthClient: cfgReuseDrive,
        allowedSenders: cfgAllowedSenders,
        pollingIntervalMinutes: cfgPollingInterval,
        lookbackDays: boundedLookback,
        ...(includeAiOverrides ? { aiProvider: nextAiProvider, aiModel: nextAiModel } : {}),
      });
      setConfig(saved);
      syncSettingsDraftFromConfig(saved);
      const st = await gmailAgentService.getOAuthStatus();
      setOauthStatus(st);
      toast.success('Gmail AI Agent settings saved');
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingSettings(false);
    }
  };

  const handleQuickChangeAIProvider = async (nextValue: string) => {
    if (!canManageSettings) return;
    const nextProvider = nextValue === 'global' ? '' : normalizeOptionalProviderId(nextValue);
    setSavingAiProvider(true);
    try {
      const saved = await gmailAgentService.saveConfig({
        enabled: config?.enabled ?? true,
        reuseDriveOAuthClient: config?.reuseDriveOAuthClient ?? true,
        allowedSenders: config?.allowedSenders ?? [],
        pollingIntervalMinutes: config?.pollingIntervalMinutes ?? 15,
        lookbackDays: config?.lookbackDays || 7,
        aiProvider: nextProvider,
        aiModel: '',
      });
      setConfig(saved);
      syncSettingsDraftFromConfig(saved);
      const label = nextProvider ? PROVIDER_META[nextProvider].shortLabel : 'Global AI Settings';
      toast.success(`Email AI Inbox provider set to ${label}`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingAiProvider(false);
    }
  };

  const handleRecheckMasters = async () => {
    if (!detail || !canWrite) return;
    setRechecking(true);
    try {
      const selectedSupplierId = (form?.supplierId ?? '').trim();
      let updated: GmailProposalDetail;
      if (
        linesEdited &&
        form &&
        typeof gmailAgentService.recheckMastersWithOverrides === 'function'
      ) {
        const editedLines: ApproveGmailInvoiceLineInput[] = form.lines.map((ln) => ({
          itemId: ln.itemId || '',
          partNumber: ln.partNumber.trim(),
          description: ln.masterItemDescription || ln.description,
          unit: ln.masterUnit || ln.unit,
          quantity: Number(ln.quantity) || 0,
          unitPrice: Number(ln.unitPrice) || 0,
          containerNumber: ln.containerNumber || '',
        }));
        updated = await gmailAgentService.recheckMastersWithOverrides(
          detail.summary.id,
          selectedSupplierId,
          editedLines,
        );
      } else if (
        selectedSupplierId &&
        typeof gmailAgentService.recheckMastersWithSupplier === 'function'
      ) {
        updated = await gmailAgentService.recheckMastersWithSupplier(
          detail.summary.id,
          selectedSupplierId,
        );
      } else {
        updated = await gmailAgentService.recheckMasters(detail.summary.id);
      }
      setDetail(updated);
      setForm(buildInitialForm(updated));
      setLinesEdited(false);
      await Promise.all([loadHeaderAndCounts(), loadProposals(queueFilter, true)]);
      if (updated.missingMasters.hasMissing) {
        toast.warning('Some masters are still missing.');
      } else {
        toast.success('All Supplier & Item Masters matched!');
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setRechecking(false);
    }
  };

  const handleReAnalyze = async () => {
    if (!detail || !canWrite || isTerminalProposal) return;
    setReanalyzing(true);
    try {
      const trimmedInstruction = aiInstruction.trim();
      const updated =
        trimmedInstruction && typeof gmailAgentService.reAnalyzeProposalWithInstruction === 'function'
          ? await gmailAgentService.reAnalyzeProposalWithInstruction(detail.summary.id, trimmedInstruction)
          : await gmailAgentService.reAnalyzeProposal(detail.summary.id);
      setDetail(updated);
      setForm(buildInitialForm(updated));
      setLinesEdited(false);
      await Promise.all([loadHeaderAndCounts(), loadProposals(queueFilter, true)]);
      if (updated.attachments?.some((a) => a.prepStatus === 'PENDING')) {
        toast.info('Re-extracting attachments & AI details...');
      } else {
        toast.success('AI extraction refreshed!');
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setReanalyzing(false);
    }
  };

  const handleApprove = async () => {
    if (!detail || !form || !canWrite) return;
    setApproving(true);
    try {
      const invoiceLines: ApproveGmailInvoiceLineInput[] = form.lines.map((ln) => ({
        itemId: ln.itemId || '',
        partNumber: ln.partNumber.trim(),
        description: ln.masterItemDescription || ln.description,
        unit: ln.masterUnit || ln.unit,
        quantity: Number(ln.quantity) || 0,
        unitPrice: Number(ln.unitPrice) || 0,
        containerNumber: ln.containerNumber || '',
      }));

      const updated = await gmailAgentService.approveProposal({
        proposalId: detail.summary.id,
        supplierId: form.supplierId,
        selectedDiffFields: form.selectedDiffFields,
        createDraftInvoice: form.createDraftInvoice,
        goodsCategory: form.goodsCategory,
        incoterm: form.incoterm,
        shipmentMode: form.shipmentMode,
        shipmentType: form.shipmentType,
        status: form.status,
        invoiceNumber: form.invoiceNumber,
        invoiceDate: form.invoiceDate,
        currency: form.currency,
        invoiceValue: Number(form.invoiceValue) || 0,
        blAwbNumber: form.blAwbNumber,
        blAwbDate: form.blAwbDate,
        vesselName: form.vesselName,
        forwarderName: form.forwarderName,
        chaName: form.chaName,
        doNumber: form.doNumber,
        doReleaseDate: form.doReleaseDate,
        doStatus: form.doStatus,
        etd: form.etd,
        eta: form.eta,
        revisedEta: form.revisedEta,
        actualEtd: form.actualEtd,
        actualEta: form.actualEta,
        grossWeightKg: Number(form.grossWeightKg) || 0,
        containers: form.containers.filter((c) => c.containerNumber.trim() !== ''),
        invoiceLines,
      });

      setDetail(updated);
      setForm(buildInitialForm(updated));
      setLinesEdited(false);
      toast.success(
        updated.approvedInvoiceId
          ? `Approved! Shipment ${updated.approvedShipmentId} & Draft Invoice ${updated.approvedInvoiceId} saved.`
          : `Approved! Shipment ${updated.approvedShipmentId} updated.`,
      );
      await Promise.all([loadHeaderAndCounts(), loadProposals(queueFilter, false)]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setApproving(false);
    }
  };

  const handleIgnore = async () => {
    if (!detail || !canWrite) return;
    setIgnoring(true);
    try {
      await gmailAgentService.ignoreProposal(detail.summary.id);
      toast.success('Proposal ignored');
      await Promise.all([loadHeaderAndCounts(), loadProposals(queueFilter, false)]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setIgnoring(false);
    }
  };

  const handleConfirmReject = async () => {
    if (!detail || !canWrite) return;
    setRejecting(true);
    try {
      await gmailAgentService.rejectProposal(detail.summary.id, rejectReason.trim());
      setRejectOpen(false);
      setRejectReason('');
      toast.success('Proposal rejected');
      await Promise.all([loadHeaderAndCounts(), loadProposals(queueFilter, false)]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setRejecting(false);
    }
  };

  const handlePreviewAttachment = async (att: GmailEmailAttachmentInfo) => {
    setPreviewLoadingId(att.id);
    try {
      const payload = await gmailAgentService.getAttachmentPayload(att.id);
      setPreviewAttachment(payload);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setPreviewLoadingId('');
    }
  };

  const supplierOptions = React.useMemo<ComboboxOption[]>(
    () =>
      suppliers.map((s) => ({
        value: s.id,
        label: s.supplierName,
        sublabel: [s.shortName, s.country].filter(Boolean).join(' · '),
        keywords: `${s.supplierName} ${s.shortName} ${s.id}`,
      })),
    [suppliers],
  );

  const modeChoices = React.useMemo(() => {
    const opts = lookupOptions.shipment_modes;
    const base = opts && opts.length > 0 ? opts.map((o) => o.value) : SHIPMENT_MODES;
    return withCurrentOption(base, form?.shipmentMode);
  }, [lookupOptions, form?.shipmentMode]);

  const typeChoices = React.useMemo(() => {
    const opts = lookupOptions.shipment_types;
    const base = opts && opts.length > 0 ? opts.map((o) => o.value) : SHIPMENT_TYPES;
    return withCurrentOption(base, form?.shipmentType);
  }, [lookupOptions, form?.shipmentType]);

  const incotermChoices = React.useMemo(() => {
    const opts = lookupOptions.incoterms;
    const base = opts && opts.length > 0 ? opts.map((o) => o.value) : DEFAULT_INCOTERMS;
    return withCurrentOption(base, form?.incoterm);
  }, [lookupOptions, form?.incoterm]);

  const categoryChoices = React.useMemo(() => {
    const opts =
      lookupOptions.categories && lookupOptions.categories.length > 0
        ? lookupOptions.categories
        : lookupOptions.goods_categories;
    const base = opts && opts.length > 0 ? opts.map((o) => o.value) : DEFAULT_CATEGORIES;
    return withCurrentOption(base, form?.goodsCategory);
  }, [lookupOptions, form?.goodsCategory]);

  const statusChoices = React.useMemo(
    () => withCurrentOption(SHIPMENT_STATUSES, form?.status),
    [form?.status],
  );

  const doStatusChoices = React.useMemo(
    () => withCurrentOption(DO_STATUSES, form?.doStatus),
    [form?.doStatus],
  );

  const isTerminalProposal =
    detail?.summary.approvalStatus === 'APPROVED' ||
    detail?.summary.approvalStatus === 'REJECTED' ||
    detail?.summary.approvalStatus === 'IGNORED';

  const hasMissingMasters = Boolean(
    detail?.summary.approvalStatus === 'NEEDS_MASTER_DATA' || detail?.missingMasters?.hasMissing,
  );
  const blockedReason = detail?.diff?.blockedReason || detail?.summary.blockedReason || '';
  const isReadOnlyForm = !canWrite || isTerminalProposal;
  const approveDisabled =
    !canWrite ||
    approving ||
    isTerminalProposal ||
    hasMissingMasters ||
    Boolean(blockedReason) ||
    detail?.summary.proposalAction === 'NO_ACTION' ||
    !form?.supplierId;

  const globalProviderId = normalizeProviderId(aiSettings?.provider);
  const globalProviderMeta = PROVIDER_META[globalProviderId];
  const globalModel = aiSettings?.primaryModel || globalProviderMeta.defaultModel;
  const inboxOverrideProvider = normalizeOptionalProviderId(config?.aiProvider);
  const effectiveProviderId: AIProviderId = inboxOverrideProvider || globalProviderId;
  const effectiveProviderMeta = PROVIDER_META[effectiveProviderId];
  const effectiveModel =
    (config?.aiModel || '').trim() ||
    (effectiveProviderId === globalProviderId ? globalModel : effectiveProviderMeta.defaultModel);
  const effectiveHasKey = aiSettings
    ? Boolean(
        aiSettings.configuredProviders?.[effectiveProviderId] ||
          (effectiveProviderId === globalProviderId && aiSettings.hasApiKey),
      )
    : true;
  const draftProviderId: AIProviderId = normalizeOptionalProviderId(cfgAiProvider) || globalProviderId;
  const draftDefaultModel =
    draftProviderId === globalProviderId ? globalModel : PROVIDER_META[draftProviderId].defaultModel;

  const validProposalContainers = React.useMemo(
    () =>
      (form?.containers ?? [])
        .map((c) => c.containerNumber.trim().toUpperCase())
        .filter(Boolean),
    [form?.containers],
  );
  const effectiveBulkLineContainer =
    bulkLineContainer && validProposalContainers.includes(bulkLineContainer)
      ? bulkLineContainer
      : validProposalContainers.length === 1
        ? validProposalContainers[0]
        : '';

  return (
    <div className="space-y-4">
      {/* Header Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-card p-4 shadow-xs">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="flex items-center gap-2 text-xl font-bold tracking-tight">
              <Mail className="h-5 w-5 text-primary" />
              Email AI Inbox
            </h1>
            {oauthStatus?.connected ? (
              <Badge
                variant={oauthStatus.tokenStatus === 'expired' ? 'destructive' : 'secondary'}
                className="gap-1.5 font-medium"
              >
                <span
                  className={`h-2 w-2 rounded-full ${
                    oauthStatus.tokenStatus === 'expired' ? 'bg-destructive-foreground' : 'bg-emerald-500'
                  }`}
                />
                Connected: {oauthStatus.accountEmail || 'Authorized'}
              </Badge>
            ) : (
              <Badge variant="outline" className="gap-1.5 text-muted-foreground">
                <span className="h-2 w-2 rounded-full bg-muted-foreground/60" />
                Not Connected
              </Badge>
            )}
            {counts.pendingPrepEmails > 0 && (
              <Badge variant="outline" className="gap-1 text-xs">
                <Loader2 className="h-3 w-3 animate-spin" />
                Preparing {counts.pendingPrepEmails} email(s)
              </Badge>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span>Last sync: {formatDateTime(config?.lastSyncAt)}</span>
            {config?.lastSyncStatus && (
              <Badge variant="outline" className="text-[10px] uppercase">
                {config.lastSyncStatus}
              </Badge>
            )}
            {config?.lastSyncError && (
              <span className="text-destructive">({config.lastSyncError})</span>
            )}
            {aiSettings && (
              <Badge
                variant={aiSettings.enabled && effectiveHasKey ? 'outline' : 'destructive'}
                className="gap-1 text-[11px] font-normal"
              >
                <Sparkles className="h-3 w-3 text-primary" />
                <span>
                  AI: {effectiveProviderMeta.shortLabel}
                  {!inboxOverrideProvider ? ' (Global)' : ''} · {effectiveModel}
                </span>
                {!aiSettings.enabled && <span className="font-semibold">(Disabled)</span>}
                {aiSettings.enabled && !effectiveHasKey && (
                  <span className="font-semibold">(No API Key)</span>
                )}
              </Badge>
            )}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="flex items-center gap-1.5">
            <Label htmlFor="gmail-header-ai-provider" className="text-xs text-muted-foreground whitespace-nowrap">
              AI Provider
            </Label>
            <select
              id="gmail-header-ai-provider"
              aria-label="Email AI Inbox Provider"
              disabled={!canManageSettings || savingAiProvider}
              value={inboxOverrideProvider || 'global'}
              onChange={(e) => void handleQuickChangeAIProvider(e.target.value)}
              title={
                canManageSettings
                  ? 'Select which AI provider Email AI Inbox uses for extraction and Re-Analyze'
                  : 'Manager+ permission (backup.settings) required to change AI provider'
              }
              className="flex h-8 rounded-md border border-input bg-background px-2.5 py-1 text-xs shadow-xs disabled:opacity-50"
            >
              <option value="global">Global ({globalProviderMeta.shortLabel})</option>
              {PROVIDER_ORDER.map((pid) => {
                const pMeta = PROVIDER_META[pid];
                const hasKey = aiSettings
                  ? Boolean(
                      aiSettings.configuredProviders?.[pid] ||
                        (pid === globalProviderId && aiSettings.hasApiKey),
                    )
                  : true;
                return (
                  <option key={pid} value={pid}>
                    {pMeta.shortLabel}
                    {aiSettings && !hasKey ? ' (No Key)' : ''}
                  </option>
                );
              })}
            </select>
          </div>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setQueueOpen((prev) => !prev)}
          >
            {queueOpen ? (
              <PanelLeftClose className="h-4 w-4" />
            ) : (
              <PanelLeftOpen className="h-4 w-4" />
            )}
            <span>{queueOpen ? 'Hide Queue' : `Show Queue (${proposals.length})`}</span>
          </Button>
          <Button
            size="sm"
            onClick={() => void handleSyncNow()}
            disabled={!canWrite || syncing || !oauthStatus?.connected}
            title={!canWrite ? 'Requires data.write permission' : undefined}
          >
            <RefreshCw className={`h-4 w-4 ${syncing ? 'animate-spin' : ''}`} />
            {syncing ? 'Syncing...' : 'Sync Now'}
          </Button>
          <Button size="sm" variant="outline" onClick={() => setVendorMemoryOpen(true)}>
            <Sparkles className="h-4 w-4 text-primary" />
            Vendor Memory
          </Button>
          <Button size="sm" variant="outline" onClick={handleOpenSettings}>
            <Settings2 className="h-4 w-4" />
            Settings
          </Button>
        </div>
      </div>

      {/* Split Review Queue */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
        {/* Left Queue Pane */}
        {queueOpen && (
          <Card aria-label="Review Queue" className="lg:col-span-4 xl:col-span-4 flex flex-col min-w-0">
          <CardHeader className="pb-3">
            <CardTitle className="text-base">Review Queue</CardTitle>
            <Tabs
              value={queueFilter}
              onValueChange={(v) => setQueueFilter(v as QueueFilter)}
              className="w-full"
            >
              <TabsList className="flex h-auto w-full flex-wrap items-center gap-1 p-1">
                <TabsTrigger value="NEEDS_ACTION" className="flex-1 min-w-fit text-xs px-2 py-1">
                  Needs Action ({counts.needsActionTotal})
                </TabsTrigger>
                <TabsTrigger value="APPROVED" className="flex-1 min-w-fit text-xs px-2 py-1">
                  Approved ({counts.approvedCount})
                </TabsTrigger>
                <TabsTrigger value="REJECTED_IGNORED" className="flex-1 min-w-fit text-xs px-2 py-1">
                  Rejected / Ignored ({counts.rejectedCount + counts.ignoredCount})
                </TabsTrigger>
              </TabsList>
            </Tabs>
            <div className="mt-2 flex flex-wrap gap-1">
              {[
                { key: 'ALL', label: 'All' },
                { key: 'SHIPMENTS', label: 'Shipments' },
                { key: 'STAGE_BOE', label: 'BOE' },
                { key: 'STAGE_EXPENSE_BILL', label: 'Expenses' },
                { key: 'DRAFT_CUSTOMS_REPLY', label: 'Queries' },
                { key: 'STAGE_PAYMENT', label: 'Payments' },
                { key: 'ATTACH_COMPLIANCE_DOC', label: 'Compliance' },
              ].map((pill) => (
                <button
                  key={pill.key}
                  type="button"
                  onClick={() => setActionFilter(pill.key)}
                  className={`rounded-full border px-2 py-0.5 text-[10px] transition ${
                    actionFilter === pill.key
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-border bg-muted/40 text-muted-foreground hover:text-foreground'
                  }`}
                >
                  {pill.label}
                </button>
              ))}
            </div>
          </CardHeader>
          <CardContent className="flex-1 space-y-2 overflow-y-auto max-h-[calc(100vh-260px)]">
            {loadingList ? (
              <div className="flex items-center gap-2 py-8 justify-center text-xs text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" />
                Loading proposals...
              </div>
            ) : proposals.length === 0 ? (
              <div className="rounded-md border border-dashed p-6 text-center text-xs text-muted-foreground">
                No proposals in this tab. Click <strong>Sync Now</strong> to poll Gmail for logistics emails.
              </div>
            ) : (
              proposals
                .filter((p) => {
                  if (actionFilter === 'ALL') return true;
                  if (actionFilter === 'SHIPMENTS') {
                    return p.proposalAction === 'CREATE_SHIPMENT' || p.proposalAction === 'UPDATE_SHIPMENT';
                  }
                  return p.proposalAction === actionFilter;
                })
                .map((p) => {
                const isSelected = p.id === selectedProposalId;
                return (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => setSelectedProposalId(p.id)}
                    className={`w-full rounded-lg border p-3 text-left transition-colors ${
                      isSelected
                        ? 'border-primary bg-primary/5 shadow-xs'
                        : 'border-border bg-card hover:bg-accent/40'
                    }`}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <span className="font-medium text-sm line-clamp-1">
                        {p.subject || '(No Subject)'}
                      </span>
                      <Badge variant={approvalBadgeVariant(p.approvalStatus)} className="shrink-0 text-[10px]">
                        {p.approvalStatus}
                      </Badge>
                    </div>
                    <div className="mt-1 text-xs text-muted-foreground truncate">
                      {p.resolvedSupplierName || p.extractedSupplier || 'Unknown Supplier'}
                    </div>
                    <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px]">
                      <Badge variant="outline" className="text-[10px]">
                        {p.proposalAction}
                      </Badge>
                      {p.siblingCount > 1 && (
                        <Badge variant="secondary" className="text-[10px]">
                          #{p.proposalSeq} of {p.siblingCount}
                        </Badge>
                      )}
                      {p.appliedRuleCount > 0 && (
                        <Badge variant="outline" className="border-emerald-500/40 text-emerald-700 dark:text-emerald-300 text-[10px]">
                          <Sparkles className="h-2.5 w-2.5 mr-0.5" />
                          {p.appliedRuleCount} rule{p.appliedRuleCount > 1 ? 's' : ''}
                        </Badge>
                      )}
                      {p.duplicateWarning && (
                        <Badge
                          variant="outline"
                          title={p.duplicateWarning}
                          className="border-amber-500/60 bg-amber-500/10 text-amber-700 dark:text-amber-300 text-[10px]"
                        >
                          Duplicate
                        </Badge>
                      )}
                      {p.invoiceNumber && (
                        <span className="font-mono text-muted-foreground">INV: {p.invoiceNumber}</span>
                      )}
                      {p.blAwbNumber && (
                        <span className="font-mono text-muted-foreground">BL: {p.blAwbNumber}</span>
                      )}
                      {p.attachmentCount > 0 && (
                        <span className="inline-flex items-center gap-0.5 text-muted-foreground ml-auto">
                          <Paperclip className="h-3 w-3" />
                          {p.attachmentCount}
                        </span>
                      )}
                    </div>
                  </button>
                );
              })
            )}
          </CardContent>
          </Card>
        )}

        {/* Right Detail Pane */}
        <div
          className={`min-w-0 space-y-4 ${
            queueOpen ? 'lg:col-span-8 xl:col-span-8' : 'lg:col-span-12'
          }`}
        >
          {!selectedProposalId ? (
            <Card>
              <CardContent className="py-12 text-center text-sm text-muted-foreground">
                Select a staged email proposal from the queue on the left to review, edit, and verify before saving.
              </CardContent>
            </Card>
          ) : loadingDetail || !detail || !form ? (
            <Card>
              <CardContent className="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground">
                <Loader2 className="h-4 w-4 animate-spin" />
                Loading proposal details...
              </CardContent>
            </Card>
          ) : (
            <>
              {/* Proposal Overview Header */}
              <Card>
                <CardHeader className="pb-3">
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="space-y-1">
                      <CardTitle className="text-base">{detail.summary.subject || '(No Subject)'}</CardTitle>
                      <CardDescription className="text-xs">
                        From: {detail.summary.fromHeader}
                        {detail.summary.forwardedFrom && ` · Forwarded from: ${detail.summary.forwardedFrom}`}
                        {detail.summary.receivedAt && ` · ${formatDateTime(detail.summary.receivedAt)}`}
                      </CardDescription>
                    </div>
                    <div className="flex flex-wrap items-center gap-1.5">
                      <Badge variant="outline">{detail.summary.docCategory}</Badge>
                      <Badge variant="secondary">{detail.summary.proposalAction}</Badge>
                      <Badge variant={approvalBadgeVariant(detail.summary.approvalStatus)}>
                        {detail.summary.approvalStatus}
                      </Badge>
                      {detail.extracted.confidence && (
                        <Badge variant="outline" className="text-[10px]">
                          Confidence: {detail.extracted.confidence}
                        </Badge>
                      )}
                      {detail.summary.modelUsed && (
                        <Badge variant="outline" className="font-mono text-[10px]">
                          Model: {detail.summary.modelUsed}
                        </Badge>
                      )}
                    </div>
                  </div>
                </CardHeader>
                {(detail.approvedShipmentId || detail.rejectionReason || detail.errorMessage) && (
                  <CardContent className="pt-0 space-y-1 text-xs">
                    {detail.approvedShipmentId && (
                      <div className="flex items-center gap-2 text-emerald-600 dark:text-emerald-400">
                        <CheckCircle2 className="h-4 w-4" />
                        Approved Shipment: <strong className="font-mono">{detail.approvedShipmentId}</strong>
                        {detail.approvedInvoiceId && (
                          <>
                            {' '}· Draft Invoice: <strong className="font-mono">{detail.approvedInvoiceId}</strong>
                          </>
                        )}
                      </div>
                    )}
                    {detail.rejectionReason && (
                      <div className="text-destructive">Rejection Reason: {detail.rejectionReason}</div>
                    )}
                    {detail.errorMessage && (
                      <div className="text-destructive">Extraction Note: {detail.errorMessage}</div>
                    )}
                  </CardContent>
                )}
              </Card>

              {/* Gmail Agent 2.0 Sub-Proposal Editor (BOE, Expenses, Customs Reply, Payment, Compliance) */}
              {V2_SUB_PROPOSAL_ACTIONS.has(detail.summary.proposalAction) && (
                <GmailV2SubProposalEditor
                  detail={detail}
                  canWrite={canWrite}
                  onUpdated={(next) => {
                    setDetail(next);
                    void Promise.all([loadHeaderAndCounts(), loadProposals(queueFilter, true)]);
                  }}
                  onReject={() => setRejectOpen(true)}
                  onIgnore={() => void handleIgnore()}
                />
              )}

              {/* Missing Master Alert Banner */}
              {hasMissingMasters && (
                <div
                  role="alert"
                  className="rounded-lg border border-amber-500/50 bg-amber-500/10 p-4 space-y-2.5"
                >
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="flex items-start gap-2.5">
                      <AlertTriangle className="h-5 w-5 shrink-0 text-amber-500 mt-0.5" />
                      <div className="space-y-1 text-xs">
                        <div className="font-semibold text-sm text-foreground">
                          Missing Master Data — Approval Blocked
                        </div>
                        <p className="text-muted-foreground">
                          Invoice{' '}
                          <strong className="font-mono text-foreground">
                            {detail.missingMasters.invoiceNumber || form.invoiceNumber || '(Unnumbered)'}
                          </strong>{' '}
                          references master records not yet present in Supplier Master or Item Master:
                        </p>
                        {detail.missingMasters.missingSupplier && (
                          <div className="space-y-0.5">
                            <div>
                              • Missing Supplier:{' '}
                              <strong className="text-foreground">
                                {detail.missingMasters.missingSupplierName ||
                                  detail.extracted.supplierName ||
                                  'Unknown Supplier'}
                              </strong>
                            </div>
                            <div className="text-[11px] text-muted-foreground">
                              Select an existing supplier in the Supplier field below and click Recheck Masters, or create it in Suppliers.
                            </div>
                          </div>
                        )}
                        {detail.missingMasters.missingParts.length > 0 && (
                          <div className="space-y-0.5">
                            <div>• Missing Part Number(s) in Item Master:</div>
                            <ul className="list-disc pl-5 font-mono">
                              {detail.missingMasters.missingParts.map((mp) => (
                                <li key={`${mp.partNumber}-${mp.invoiceNumber}`}>
                                  {mp.partNumber}
                                  {mp.description ? ` — ${mp.description}` : ''}
                                </li>
                              ))}
                            </ul>
                          </div>
                        )}
                      </div>
                    </div>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={!canWrite || rechecking}
                      onClick={() => void handleRecheckMasters()}
                    >
                      <RefreshCw className={`h-3.5 w-3.5 ${rechecking ? 'animate-spin' : ''}`} />
                      Recheck Masters
                    </Button>
                  </div>
                  <div className="flex flex-wrap items-center gap-3 pl-7 text-xs">
                    <Link
                      to="/suppliers"
                      className="inline-flex items-center gap-1 font-medium text-primary underline underline-offset-4"
                    >
                      Open Suppliers
                      <ExternalLink className="h-3 w-3" />
                    </Link>
                    <Link
                      to="/items"
                      className="inline-flex items-center gap-1 font-medium text-primary underline underline-offset-4"
                    >
                      Open Item Master
                      <ExternalLink className="h-3 w-3" />
                    </Link>
                  </div>
                </div>
              )}

              {/* Frozen / Reconciled BOE Warning Banner */}
              {blockedReason && (
                <div
                  role="alert"
                  className="flex items-start gap-2.5 rounded-lg border border-destructive/50 bg-destructive/10 p-4 text-xs"
                >
                  <ShieldAlert className="h-5 w-5 shrink-0 text-destructive mt-0.5" />
                  <div className="space-y-1">
                    <div className="font-semibold text-sm text-destructive">
                      Shipment Protected (Frozen / Reconciled BOE)
                    </div>
                    <p className="text-foreground">{blockedReason}</p>
                  </div>
                </div>
              )}

              {/* Duplicate / Overlapping Proposal Warning Banner */}
              {detail.summary.duplicateWarning && (
                <div
                  role="alert"
                  className="flex items-start gap-2.5 rounded-lg border border-amber-500/50 bg-amber-500/10 p-4 text-xs"
                >
                  <AlertTriangle className="h-5 w-5 shrink-0 text-amber-500 mt-0.5" />
                  <div className="space-y-1">
                    <div className="font-semibold text-sm text-foreground">
                      Overlapping / Duplicate Proposal Detected
                    </div>
                    <p className="text-muted-foreground">{detail.summary.duplicateWarning}</p>
                  </div>
                </div>
              )}

              {/* Match & Diff Card for UPDATE_SHIPMENT */}
              {detail.summary.proposalAction === 'UPDATE_SHIPMENT' && (
                <Card>
                  <CardHeader className="pb-2">
                    <CardTitle className="text-sm">
                      Matched Shipment: {detail.diff.matchedShipmentId || detail.summary.matchedShipmentId}
                    </CardTitle>
                    <CardDescription className="text-xs">
                      {detail.summary.matchReason || 'Matched existing shipment'}
                      {detail.diff.matchedInvoiceNumber && ` · Invoice: ${detail.diff.matchedInvoiceNumber}`}
                      {detail.diff.matchedBlAwbNumber && ` · BL/AWB: ${detail.diff.matchedBlAwbNumber}`}
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-3 text-xs">
                    {detail.diff.fields.length === 0 ? (
                      <div className="text-muted-foreground">No scalar shipment field changes detected.</div>
                    ) : (
                      <div className="space-y-2">
                        <div className="font-medium text-muted-foreground">
                          Select fields to update on shipment:
                        </div>
                        <div className="grid gap-1.5">
                          {detail.diff.fields.map((df) => {
                            const checked = form.selectedDiffFields.includes(df.field);
                            return (
                              <label
                                key={df.field}
                                className="flex items-center justify-between gap-3 rounded border border-border/70 px-3 py-2 cursor-pointer hover:bg-muted/30"
                              >
                                <span className="flex items-center gap-2 font-medium">
                                  <input
                                    type="checkbox"
                                    aria-label={df.label}
                                    disabled={isReadOnlyForm}
                                    checked={checked}
                                    onChange={(e) => {
                                      const on = e.target.checked;
                                      setForm((prev) =>
                                        prev
                                          ? {
                                              ...prev,
                                              selectedDiffFields: on
                                                ? [...prev.selectedDiffFields, df.field]
                                                : prev.selectedDiffFields.filter((f) => f !== df.field),
                                            }
                                          : prev,
                                      );
                                    }}
                                  />
                                  {df.label}
                                </span>
                                <span className="font-mono text-[11px] text-muted-foreground">
                                  {df.oldValue || '(empty)'} →{' '}
                                  <strong className="text-foreground">{df.newValue}</strong>
                                </span>
                              </label>
                            );
                          })}
                        </div>
                      </div>
                    )}

                    {detail.diff.addContainers.length > 0 && (
                      <div className="rounded border border-border/70 bg-muted/20 p-2.5">
                        <span className="font-medium">New Containers to Add: </span>
                        <span className="font-mono">
                          {detail.diff.addContainers
                            .map((c) => `${c.containerNumber} (${c.containerSizeType || '40FT'})`)
                            .join(', ')}
                        </span>
                      </div>
                    )}

                    {detail.diff.invoiceAlreadyExists ? (
                      <div className="flex items-center gap-2 rounded border border-border bg-muted/30 p-2.5 text-muted-foreground">
                        <Info className="h-4 w-4 shrink-0" />
                        Active invoice ({detail.diff.existingInvoiceId} · {detail.diff.existingInvoiceStatus}) already
                        exists on this shipment.
                      </div>
                    ) : (
                      <label className="flex items-center gap-2 font-medium cursor-pointer">
                        <input
                          type="checkbox"
                          aria-label="Create Draft Invoice"
                          disabled={isReadOnlyForm || form.lines.length === 0}
                          checked={form.createDraftInvoice}
                          onChange={(e) =>
                            setForm((prev) =>
                              prev ? { ...prev, createDraftInvoice: e.target.checked } : prev,
                            )
                          }
                        />
                        Create Draft Invoice from line items (saves as Draft by default)
                      </label>
                    )}
                  </CardContent>
                </Card>
              )}

              {/* Editable Shipment & BL Form */}
              <Card>
                <CardHeader className="pb-3">
                  <CardTitle className="text-sm">Shipment &amp; BL / AWB Details</CardTitle>
                  <CardDescription className="text-xs">
                    Review and adjust extracted fields before committing to SQLCipher.
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
                    <div className="space-y-1 sm:col-span-2 xl:col-span-1">
                      <Label htmlFor="proposal-supplier">Supplier *</Label>
                      <SearchableCombobox
                        triggerId="proposal-supplier"
                        ariaLabel="Supplier"
                        disabled={isReadOnlyForm}
                        value={form.supplierId}
                        onValueChange={(v) =>
                          setForm((prev) => (prev ? { ...prev, supplierId: v } : prev))
                        }
                        options={supplierOptions}
                        placeholder="Select supplier..."
                      />
                      {detail.extracted.supplierName && (
                        <p className="text-[11px] text-muted-foreground">
                          Extracted: {detail.extracted.supplierName}
                        </p>
                      )}
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-mode">Mode</Label>
                      <select
                        id="proposal-mode"
                        disabled={isReadOnlyForm}
                        value={form.shipmentMode}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, shipmentMode: e.target.value } : prev))
                        }
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs"
                      >
                        {modeChoices.map((m) => (
                          <option key={m} value={m}>
                            {m}
                          </option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-type">Type</Label>
                      <select
                        id="proposal-type"
                        disabled={isReadOnlyForm}
                        value={form.shipmentType}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, shipmentType: e.target.value } : prev))
                        }
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs"
                      >
                        {typeChoices.map((t) => (
                          <option key={t} value={t}>
                            {t}
                          </option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-incoterm">Incoterm</Label>
                      <select
                        id="proposal-incoterm"
                        disabled={isReadOnlyForm}
                        value={form.incoterm}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, incoterm: e.target.value } : prev))
                        }
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs"
                      >
                        {incotermChoices.map((inc) => (
                          <option key={inc} value={inc}>
                            {inc}
                          </option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-category">Category</Label>
                      <select
                        id="proposal-category"
                        disabled={isReadOnlyForm}
                        value={form.goodsCategory}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, goodsCategory: e.target.value } : prev))
                        }
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs"
                      >
                        {categoryChoices.map((cat) => (
                          <option key={cat} value={cat}>
                            {cat}
                          </option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-status">Status</Label>
                      <select
                        id="proposal-status"
                        disabled={isReadOnlyForm}
                        value={form.status}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, status: e.target.value } : prev))
                        }
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs"
                      >
                        {statusChoices.map((st) => (
                          <option key={st} value={st}>
                            {st}
                          </option>
                        ))}
                      </select>
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-inv-no">Invoice #</Label>
                      <Input
                        id="proposal-inv-no"
                        disabled={isReadOnlyForm}
                        value={form.invoiceNumber}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, invoiceNumber: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-inv-date">Invoice Date</Label>
                      <Input
                        id="proposal-inv-date"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.invoiceDate}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, invoiceDate: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-currency">Currency</Label>
                      <Input
                        id="proposal-currency"
                        disabled={isReadOnlyForm}
                        value={form.currency}
                        onChange={(e) =>
                          setForm((prev) =>
                            prev ? { ...prev, currency: e.target.value.toUpperCase() } : prev,
                          )
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-inv-value">Invoice Value</Label>
                      <Input
                        id="proposal-inv-value"
                        type="number"
                        step="0.01"
                        disabled={isReadOnlyForm}
                        value={form.invoiceValue}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, invoiceValue: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-bl-no">BL / AWB #</Label>
                      <Input
                        id="proposal-bl-no"
                        disabled={isReadOnlyForm}
                        value={form.blAwbNumber}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, blAwbNumber: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-bl-date">BL / AWB Date</Label>
                      <Input
                        id="proposal-bl-date"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.blAwbDate}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, blAwbDate: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-vessel">Vessel</Label>
                      <Input
                        id="proposal-vessel"
                        disabled={isReadOnlyForm}
                        value={form.vesselName}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, vesselName: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-etd">ETD</Label>
                      <Input
                        id="proposal-etd"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.etd}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, etd: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-eta">ETA</Label>
                      <Input
                        id="proposal-eta"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.eta}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, eta: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-revised-eta">Revised ETA</Label>
                      <Input
                        id="proposal-revised-eta"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.revisedEta}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, revisedEta: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-actual-etd">Actual ETD</Label>
                      <Input
                        id="proposal-actual-etd"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.actualEtd}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, actualEtd: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-actual-eta">Actual ETA</Label>
                      <Input
                        id="proposal-actual-eta"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.actualEta}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, actualEta: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-forwarder">Forwarder</Label>
                      <Input
                        id="proposal-forwarder"
                        disabled={isReadOnlyForm}
                        value={form.forwarderName}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, forwarderName: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-cha">CHA</Label>
                      <Input
                        id="proposal-cha"
                        disabled={isReadOnlyForm}
                        value={form.chaName}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, chaName: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-weight">Gross Weight (kg)</Label>
                      <Input
                        id="proposal-weight"
                        type="number"
                        step="0.01"
                        disabled={isReadOnlyForm}
                        value={form.grossWeightKg}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, grossWeightKg: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-do-no">DO Number</Label>
                      <Input
                        id="proposal-do-no"
                        disabled={isReadOnlyForm}
                        value={form.doNumber}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, doNumber: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-do-date">DO Release Date</Label>
                      <Input
                        id="proposal-do-date"
                        type="date"
                        disabled={isReadOnlyForm}
                        value={form.doReleaseDate}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, doReleaseDate: e.target.value } : prev))
                        }
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="proposal-do-status">DO Status</Label>
                      <select
                        id="proposal-do-status"
                        disabled={isReadOnlyForm}
                        value={form.doStatus}
                        onChange={(e) =>
                          setForm((prev) => (prev ? { ...prev, doStatus: e.target.value } : prev))
                        }
                        className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs"
                      >
                        {doStatusChoices.map((ds) => (
                          <option key={ds} value={ds}>
                            {ds}
                          </option>
                        ))}
                      </select>
                    </div>
                  </div>

                  {/* Containers List */}
                  <div className="space-y-2 pt-2 border-t">
                    <div className="flex items-center justify-between">
                      <Label className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                        Containers ({form.containers.length})
                      </Label>
                      {!isReadOnlyForm && (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          onClick={() =>
                            setForm((prev) =>
                              prev
                                ? {
                                    ...prev,
                                    containers: [
                                      ...prev.containers,
                                      { containerNumber: '', containerSizeType: '40FT' },
                                    ],
                                  }
                                : prev,
                            )
                          }
                        >
                          <Plus className="h-3.5 w-3.5" />
                          Add Container
                        </Button>
                      )}
                    </div>
                    {form.containers.length === 0 ? (
                      <div className="text-xs text-muted-foreground">No containers extracted.</div>
                    ) : (
                      <div className="grid gap-2 sm:grid-cols-2">
                        {form.containers.map((c, idx) => (
                          <div key={idx} className="flex items-center gap-2">
                            <Input
                              aria-label={`Container Number ${idx + 1}`}
                              placeholder="Container No"
                              disabled={isReadOnlyForm}
                              value={c.containerNumber}
                              onChange={(e) =>
                                setForm((prev) =>
                                  prev
                                    ? {
                                        ...prev,
                                        containers: prev.containers.map((item, i) =>
                                          i === idx
                                            ? { ...item, containerNumber: e.target.value.toUpperCase() }
                                            : item,
                                        ),
                                      }
                                    : prev,
                                )
                              }
                            />
                            <select
                              aria-label={`Container Size ${idx + 1}`}
                              disabled={isReadOnlyForm}
                              value={c.containerSizeType || '40FT'}
                              onChange={(e) =>
                                setForm((prev) =>
                                  prev
                                    ? {
                                        ...prev,
                                        containers: prev.containers.map((item, i) =>
                                          i === idx ? { ...item, containerSizeType: e.target.value } : item,
                                        ),
                                      }
                                    : prev,
                                )
                              }
                              className="h-9 rounded-md border border-input bg-background px-2 text-xs"
                            >
                              {withCurrentOption(CONTAINER_SIZES, c.containerSizeType || '40FT').map((sz) => (
                                <option key={sz} value={sz}>
                                  {sz}
                                </option>
                              ))}
                            </select>
                            {!isReadOnlyForm && (
                              <Button
                                type="button"
                                size="icon"
                                variant="ghost"
                                onClick={() =>
                                  setForm((prev) =>
                                    prev
                                      ? {
                                          ...prev,
                                          containers: prev.containers.filter((_, i) => i !== idx),
                                        }
                                      : prev,
                                  )
                                }
                              >
                                <Trash2 className="h-3.5 w-3.5 text-muted-foreground" />
                              </Button>
                            )}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                </CardContent>
              </Card>

              {/* Editable Invoice Line Items Table */}
              <Card>
                <CardHeader className="pb-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <CardTitle className="text-sm">Invoice Line Items ({form.lines.length})</CardTitle>
                      <CardDescription className="text-xs">
                        Created invoice saves as Draft by default. From Item Master — Invoice HSN ignored.
                      </CardDescription>
                    </div>
                    <div className="flex flex-wrap items-center gap-3">
                      {!isReadOnlyForm &&
                        form.lines.length > 0 &&
                        validProposalContainers.length > 0 && (
                          <div className="flex items-center gap-1.5">
                            <select
                              aria-label="Bulk Line Container"
                              value={effectiveBulkLineContainer}
                              onChange={(e) => setBulkLineContainer(e.target.value)}
                              className="h-7 rounded-md border border-input bg-background px-2 text-xs font-mono shadow-xs"
                            >
                              {validProposalContainers.length > 1 && (
                                <option value="">Select container...</option>
                              )}
                              {validProposalContainers.map((cn) => (
                                <option key={cn} value={cn}>
                                  {cn}
                                </option>
                              ))}
                            </select>
                            <Button
                              type="button"
                              size="sm"
                              variant="outline"
                              disabled={!effectiveBulkLineContainer}
                              onClick={() => {
                                if (!effectiveBulkLineContainer) return;
                                setLinesEdited(true);
                                setForm((prev) =>
                                  prev
                                    ? {
                                        ...prev,
                                        lines: prev.lines.map((row) => ({
                                          ...row,
                                          containerNumber: effectiveBulkLineContainer,
                                        })),
                                      }
                                    : prev,
                                );
                                toast.success(
                                  `Assigned ${form.lines.length} line(s) to ${effectiveBulkLineContainer}`,
                                );
                              }}
                              className="h-7 text-xs"
                            >
                              Assign All Lines
                            </Button>
                          </div>
                        )}
                      {detail.summary.proposalAction === 'CREATE_SHIPMENT' && form.lines.length > 0 && (
                        <label className="flex items-center gap-2 text-xs font-medium cursor-pointer">
                          <input
                            type="checkbox"
                            aria-label="Create Draft Invoice"
                            disabled={isReadOnlyForm}
                            checked={form.createDraftInvoice}
                            onChange={(e) =>
                              setForm((prev) =>
                                prev ? { ...prev, createDraftInvoice: e.target.checked } : prev,
                              )
                            }
                          />
                          Create Draft Invoice
                        </label>
                      )}
                    </div>
                  </div>
                </CardHeader>
                <CardContent>
                  {form.lines.length === 0 ? (
                    <div className="text-xs text-muted-foreground py-3">
                      No invoice line items extracted for this email.
                    </div>
                  ) : (
                    <div className="overflow-x-auto">
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>Part Number</TableHead>
                            <TableHead>Description</TableHead>
                            <TableHead className="min-w-[130px]">
                              <div>Master HSN</div>
                              <div className="text-[10px] font-normal text-muted-foreground">
                                From Item Master — Invoice HSN ignored
                              </div>
                            </TableHead>
                            <TableHead>Unit</TableHead>
                            <TableHead className="w-28 min-w-[96px]">Qty</TableHead>
                            <TableHead className="w-32 min-w-[112px]">Unit Price</TableHead>
                            <TableHead className="text-right whitespace-nowrap">Line Total</TableHead>
                            <TableHead className="w-36 min-w-[128px]">Container No</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {form.lines.map((ln, idx) => {
                            const lineTotal = (Number(ln.quantity) || 0) * (Number(ln.unitPrice) || 0);
                            return (
                              <TableRow key={idx}>
                                <TableCell>
                                  <Input
                                    aria-label={`Part Number line ${idx + 1}`}
                                    placeholder="Part No"
                                    disabled={isReadOnlyForm}
                                    value={ln.partNumber}
                                    onChange={(e) => {
                                      const val = e.target.value;
                                      setLinesEdited(true);
                                      setForm((prev) =>
                                        prev
                                          ? {
                                              ...prev,
                                              lines: prev.lines.map((row, i) =>
                                                i === idx
                                                  ? {
                                                      ...row,
                                                      partNumber: val,
                                                      matched: false,
                                                      itemId: '',
                                                      hsnCode: '',
                                                      masterItemDescription: '',
                                                      masterUnit: '',
                                                      dutyPercent: 0,
                                                      swsPercent: 0,
                                                      igstPercent: 0,
                                                    }
                                                  : row,
                                              ),
                                            }
                                          : prev,
                                      );
                                    }}
                                    className="h-8 min-w-[130px] font-mono text-xs"
                                  />
                                  <Badge
                                    variant={ln.matched ? 'secondary' : 'destructive'}
                                    className="mt-1 text-[10px]"
                                  >
                                    {ln.matched ? 'Master Matched' : 'Unmatched'}
                                  </Badge>
                                </TableCell>
                                <TableCell className="text-xs max-w-[200px]">
                                  <div className="truncate">{ln.masterItemDescription || ln.description}</div>
                                  {ln.priceDiverged && (
                                    <div className="text-[10px] text-amber-500">
                                      Master Price: {ln.masterUnitPrice}
                                    </div>
                                  )}
                                </TableCell>
                                <TableCell className="font-mono text-xs">
                                  <div>{ln.hsnCode || '—'}</div>
                                  {ln.matched && (
                                    <div className="text-[10px] text-muted-foreground">
                                      BCD {ln.dutyPercent ?? 0}% · IGST {ln.igstPercent ?? 0}%
                                    </div>
                                  )}
                                </TableCell>
                                <TableCell className="text-xs">{ln.masterUnit || ln.unit || '—'}</TableCell>
                                <TableCell>
                                  <Input
                                    type="number"
                                    step="0.01"
                                    aria-label={`Quantity line ${idx + 1}`}
                                    disabled={isReadOnlyForm}
                                    value={ln.quantity}
                                    onChange={(e) => {
                                      const val = e.target.value;
                                      setForm((prev) =>
                                        prev
                                          ? {
                                              ...prev,
                                              lines: prev.lines.map((row, i) =>
                                                i === idx ? { ...row, quantity: val } : row,
                                              ),
                                            }
                                          : prev,
                                      );
                                    }}
                                    className="h-8 min-w-[84px] text-xs"
                                  />
                                </TableCell>
                                <TableCell>
                                  <Input
                                    type="number"
                                    step="0.0001"
                                    aria-label={`Unit Price line ${idx + 1}`}
                                    disabled={isReadOnlyForm}
                                    value={ln.unitPrice}
                                    onChange={(e) => {
                                      const val = e.target.value;
                                      setForm((prev) =>
                                        prev
                                          ? {
                                              ...prev,
                                              lines: prev.lines.map((row, i) =>
                                                i === idx ? { ...row, unitPrice: val } : row,
                                              ),
                                            }
                                          : prev,
                                      );
                                    }}
                                    className="h-8 min-w-[100px] text-xs"
                                  />
                                </TableCell>
                                <TableCell className="text-right font-mono text-xs whitespace-nowrap">
                                  {lineTotal.toFixed(2)}
                                </TableCell>
                                <TableCell>
                                  <Input
                                    aria-label={`Container line ${idx + 1}`}
                                    disabled={isReadOnlyForm}
                                    value={ln.containerNumber ?? ''}
                                    onChange={(e) => {
                                      const val = e.target.value.toUpperCase();
                                      setForm((prev) =>
                                        prev
                                          ? {
                                              ...prev,
                                              lines: prev.lines.map((row, i) =>
                                                i === idx ? { ...row, containerNumber: val } : row,
                                              ),
                                            }
                                          : prev,
                                      );
                                    }}
                                    className="h-8 min-w-[112px] text-xs font-mono"
                                  />
                                </TableCell>
                              </TableRow>
                            );
                          })}
                        </TableBody>
                      </Table>
                    </div>
                  )}
                </CardContent>
              </Card>

              {/* Original Email & Attachments Tabs */}
              <Card>
                <CardContent className="pt-4">
                  <Tabs defaultValue="email">
                    <TabsList>
                      <TabsTrigger value="email" className="text-xs">
                        <FileText className="mr-1.5 h-3.5 w-3.5" />
                        Original Email
                      </TabsTrigger>
                      <TabsTrigger value="attachments" className="text-xs">
                        <Paperclip className="mr-1.5 h-3.5 w-3.5" />
                        Attachments ({detail.attachments.length})
                      </TabsTrigger>
                    </TabsList>

                    <TabsContent value="email" className="space-y-2 text-xs">
                      <div className="rounded border bg-muted/20 p-3 space-y-1">
                        <div>
                          <span className="text-muted-foreground">Forwarded From: </span>
                          <strong>{detail.summary.forwardedFrom || '—'}</strong>
                        </div>
                        <div>
                          <span className="text-muted-foreground">Subject: </span>
                          <strong>{detail.summary.subject || '—'}</strong>
                        </div>
                      </div>
                      <pre className="max-h-64 overflow-y-auto whitespace-pre-wrap rounded border bg-background p-3 font-sans text-xs leading-relaxed">
                        {detail.bodyText || detail.snippet || '(No email body text)'}
                      </pre>
                    </TabsContent>

                    <TabsContent value="attachments" className="space-y-3 text-xs">
                      {detail.attachments.length === 0 ? (
                        <div className="text-muted-foreground py-2">No attachments on this email.</div>
                      ) : (
                        <div className="space-y-2">
                          {detail.attachments.map((att) => (
                            <div
                              key={att.id}
                              className="flex flex-wrap items-center justify-between gap-2 rounded border p-2.5"
                            >
                              <div className="space-y-0.5">
                                <div className="flex items-center gap-2 font-medium">
                                  <FileSpreadsheet className="h-3.5 w-3.5 text-muted-foreground" />
                                  {att.filename}
                                  <Badge
                                    variant={
                                      att.prepStatus === 'UNSUPPORTED' || att.prepStatus === 'FAILED'
                                        ? 'destructive'
                                        : 'outline'
                                    }
                                    className="text-[10px]"
                                  >
                                    {att.prepStatus}
                                  </Badge>
                                </div>
                                <div className="text-[11px] text-muted-foreground">
                                  {att.mimeType} · {formatBytes(att.sizeBytes)}
                                  {att.prepError && ` · ${att.prepError}`}
                                </div>
                              </div>
                              <Button
                                type="button"
                                size="sm"
                                variant="outline"
                                disabled={!att.hasPayload || previewLoadingId === att.id}
                                onClick={() => void handlePreviewAttachment(att)}
                              >
                                {previewLoadingId === att.id ? (
                                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                                ) : (
                                  <Eye className="h-3.5 w-3.5" />
                                )}
                                Preview
                              </Button>
                            </div>
                          ))}
                        </div>
                      )}

                      {previewAttachment && (
                        <div className="rounded-lg border bg-muted/20 p-3 space-y-2">
                          <div className="flex items-center justify-between">
                            <span className="font-medium">Preview: {previewAttachment.filename}</span>
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              onClick={() => setPreviewAttachment(null)}
                            >
                              <X className="h-3.5 w-3.5" />
                              Close
                            </Button>
                          </div>

                          {previewAttachment.prepStatus === 'UNSUPPORTED' ? (
                            <div className="rounded border border-amber-500/40 bg-amber-500/10 p-3 text-xs">
                              <strong>UNSUPPORTED:</strong>{' '}
                              {previewAttachment.prepError ||
                                'Legacy or binary attachment format cannot be previewed inline.'}
                            </div>
                          ) : previewAttachment.mimeType.startsWith('image/') ? (
                            <img
                              src={`data:${previewAttachment.mimeType};base64,${previewAttachment.base64Data}`}
                              alt={previewAttachment.filename}
                              className="max-h-96 rounded border object-contain"
                            />
                          ) : previewAttachment.mimeType === 'application/pdf' ||
                            previewAttachment.filename.toLowerCase().endsWith('.pdf') ? (
                            <div className="space-y-2">
                              <iframe
                                title={previewAttachment.filename}
                                src={`data:application/pdf;base64,${previewAttachment.base64Data}`}
                                className="h-80 w-full rounded border bg-white"
                              />
                              {previewAttachment.extractedText && (
                                <pre className="max-h-40 overflow-y-auto whitespace-pre-wrap rounded border bg-background p-2 text-[11px]">
                                  {previewAttachment.extractedText}
                                </pre>
                              )}
                            </div>
                          ) : (
                            <pre className="max-h-64 overflow-y-auto whitespace-pre-wrap rounded border bg-background p-2 text-[11px]">
                              {previewAttachment.extractedText ||
                                decodeBase64Utf8(previewAttachment.base64Data) ||
                                '(No text content available)'}
                            </pre>
                          )}
                        </div>
                      )}
                    </TabsContent>
                  </Tabs>
                </CardContent>
              </Card>

              {/* Footer Actions */}
              <div className="space-y-3 rounded-lg border border-border bg-card p-3 shadow-xs">
                {!isTerminalProposal && (
                  <div className="flex flex-col gap-1.5 sm:flex-row sm:items-center">
                    <Label
                      htmlFor="ai-reanalyze-instruction"
                      className="whitespace-nowrap text-xs font-medium text-muted-foreground"
                    >
                      AI Instructions (optional)
                    </Label>
                    <Input
                      id="ai-reanalyze-instruction"
                      aria-label="AI Re-Analyze Instructions"
                      placeholder="e.g. Currency is USD not KRW, extract part numbers from column B, ignore freight charges"
                      disabled={!canWrite || reanalyzing}
                      value={aiInstruction}
                      onChange={(e) => setAiInstruction(e.target.value)}
                      className="h-8 flex-1 text-xs"
                    />
                  </div>
                )}
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={!canWrite || isTerminalProposal || ignoring}
                      onClick={() => void handleIgnore()}
                    >
                      {ignoring && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                      Ignore
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={!canWrite || isTerminalProposal}
                      onClick={() => setRejectOpen(true)}
                    >
                      <XCircle className="h-3.5 w-3.5 text-destructive" />
                      Reject
                    </Button>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={!canWrite || isTerminalProposal || reanalyzing}
                      onClick={() => void handleReAnalyze()}
                    >
                      {reanalyzing ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <Sparkles className="h-3.5 w-3.5" />
                      )}
                      Re-Analyze AI
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={!canWrite || isTerminalProposal || rechecking}
                      onClick={() => void handleRecheckMasters()}
                    >
                      <RefreshCw className={`h-3.5 w-3.5 ${rechecking ? 'animate-spin' : ''}`} />
                      Recheck Masters
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      disabled={approveDisabled}
                      onClick={() => void handleApprove()}
                    >
                      {approving ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <CheckCircle2 className="h-3.5 w-3.5" />
                      )}
                      Verify &amp; Approve
                    </Button>
                  </div>
                </div>
              </div>
            </>
          )}
        </div>
      </div>

      {/* Reject Reason Dialog */}
      <Dialog open={rejectOpen} onOpenChange={setRejectOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Reject Proposal</DialogTitle>
            <DialogDescription>
              Optionally provide a reason for rejecting this extracted email proposal.
            </DialogDescription>
          </DialogHeader>
          <Textarea
            placeholder="Optional rejection reason..."
            value={rejectReason}
            onChange={(e) => setRejectReason(e.target.value)}
            rows={3}
          />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setRejectOpen(false)}>
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={rejecting}
              onClick={() => void handleConfirmReject()}
            >
              {rejecting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
              Confirm Reject
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Settings Drawer / Dialog */}
      <Dialog open={settingsOpen} onOpenChange={setSettingsOpen}>
        <DialogContent className="max-w-2xl max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              <Settings2 className="h-5 w-5 text-primary" />
              Gmail AI Agent Settings
            </DialogTitle>
            <DialogDescription>
              Read-only Gmail OAuth2 connection, allowed sender filters, and background polling schedule.
            </DialogDescription>
          </DialogHeader>

          {!canManageSettings && (
            <div className="flex items-center gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 p-3 text-xs">
              <Lock className="h-4 w-4 shrink-0 text-amber-500" />
              <span>
                Manager+ permission (backup.settings) required to edit OAuth credentials, allowed
                senders, or polling schedule.
              </span>
            </div>
          )}

          <div className="space-y-5 text-sm">
            {/* Enable Toggle */}
            <div className="flex items-center justify-between rounded-lg border p-3">
              <div>
                <Label htmlFor="gmail-agent-enabled" className="font-medium">
                  Enable Gmail AI Agent
                </Label>
                <p className="text-xs text-muted-foreground">
                  Allow manual and scheduled background Gmail inbox polling.
                </p>
              </div>
              <Switch
                id="gmail-agent-enabled"
                disabled={!canManageSettings}
                checked={cfgEnabled}
                onCheckedChange={setCfgEnabled}
              />
            </div>

            {/* OAuth2 Configuration */}
            <div className="space-y-3 rounded-lg border p-3.5">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <Label htmlFor="gmail-reuse-drive-oauth" className="font-medium">
                    Reuse Google Drive OAuth Client ID &amp; Secret
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    Use existing Google Drive desktop OAuth credentials when available.
                  </p>
                </div>
                <Switch
                  id="gmail-reuse-drive-oauth"
                  disabled={!canManageSettings}
                  checked={cfgReuseDrive}
                  onCheckedChange={setCfgReuseDrive}
                />
              </div>

              {!cfgReuseDrive && (
                <div className="grid gap-2 sm:grid-cols-3 pt-2 border-t">
                  <Input
                    aria-label="Gmail OAuth Client ID"
                    placeholder="Gmail OAuth Client ID"
                    disabled={!canManageSettings}
                    value={clientIdInput}
                    onChange={(e) => setClientIdInput(e.target.value)}
                  />
                  <Input
                    type="password"
                    aria-label="Gmail OAuth Client Secret"
                    placeholder="Gmail OAuth Client Secret"
                    disabled={!canManageSettings}
                    value={clientSecretInput}
                    onChange={(e) => setClientSecretInput(e.target.value)}
                  />
                  <Button
                    type="button"
                    variant="outline"
                    disabled={!canManageSettings || savingClient || !clientIdInput.trim() || !clientSecretInput.trim()}
                    onClick={() => void handleSaveClient()}
                  >
                    {savingClient && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                    Save Client
                  </Button>
                </div>
              )}

              <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t text-xs">
                <div>
                  {oauthStatus?.connected ? (
                    <span>
                      Connected as <strong>{oauthStatus.accountEmail || 'Authorized Account'}</strong>
                    </span>
                  ) : (
                    <span className="text-muted-foreground">
                      {oauthStatus?.hasClientConfig
                        ? 'OAuth client ready — click Connect Gmail to sign in.'
                        : 'Configure OAuth Client ID & Secret (or enable Reuse Google Drive OAuth Client).'}
                    </span>
                  )}
                </div>
                <div className="flex flex-wrap gap-2">
                  {!oauthStatus?.connected ? (
                    <Button
                      type="button"
                      size="sm"
                      disabled={!canManageSettings}
                      onClick={() => void handleStartOAuth()}
                    >
                      Connect Gmail
                    </Button>
                  ) : (
                    <>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={!canManageSettings || testingOAuth}
                        onClick={() => void handleTestConnection()}
                      >
                        {testingOAuth && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                        Test Connection
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={!canManageSettings}
                        onClick={() => void handleDisconnect()}
                      >
                        Disconnect
                      </Button>
                    </>
                  )}
                </div>
              </div>

              {oauthUrl && (
                <div className="space-y-2 rounded border bg-muted/30 p-3 text-xs">
                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      size="sm"
                      disabled={!canManageSettings}
                      onClick={() => void openExternalURL(oauthUrl)}
                    >
                      <ExternalLink className="h-3.5 w-3.5" />
                      Open in Browser
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        void navigator.clipboard?.writeText(oauthUrl);
                        toast.success('OAuth URL copied');
                      }}
                    >
                      <Copy className="h-3.5 w-3.5" />
                      Copy Auth Link
                    </Button>
                  </div>
                  <div className="flex gap-2">
                    <Input
                      aria-label="Authorization code (manual fallback)"
                      placeholder="Paste authorization code (manual fallback)"
                      disabled={!canManageSettings}
                      value={oauthManualCode}
                      onChange={(e) => setOauthManualCode(e.target.value)}
                      className="text-xs"
                    />
                    <Button
                      type="button"
                      size="sm"
                      disabled={!canManageSettings || !oauthManualCode.trim()}
                      onClick={() => void handleCompleteManualOAuth()}
                    >
                      Exchange Code
                    </Button>
                  </div>
                </div>
              )}
            </div>

            {/* Allowed Sender Emails */}
            <div className="space-y-2 rounded-lg border p-3.5">
              <Label htmlFor="gmail-allowed-sender-input" className="font-medium">
                Allowed Sender Emails
              </Label>
              <p className="text-xs text-muted-foreground">
                Restrict sync to specific sender emails or domains (e.g. <code>ops@company.com</code> or{' '}
                <code>@forwarder.com</code>).
              </p>
              <div className="flex gap-2">
                <Input
                  id="gmail-allowed-sender-input"
                  placeholder="Add sender email or @domain.com"
                  disabled={!canManageSettings}
                  value={newSenderInput}
                  onChange={(e) => setNewSenderInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      handleAddSenderChip();
                    }
                  }}
                />
                <Button
                  type="button"
                  variant="outline"
                  disabled={!canManageSettings || !newSenderInput.trim()}
                  onClick={handleAddSenderChip}
                >
                  Add
                </Button>
              </div>
              {cfgAllowedSenders.length > 0 && (
                <div className="flex flex-wrap gap-1.5 pt-1">
                  {cfgAllowedSenders.map((sender) => (
                    <Badge key={sender} variant="secondary" className="gap-1 pr-1">
                      <span>{sender}</span>
                      <button
                        type="button"
                        aria-label={`Remove ${sender}`}
                        disabled={!canManageSettings}
                        onClick={() => handleRemoveSenderChip(sender)}
                        className="rounded-full p-0.5 hover:bg-muted disabled:opacity-50"
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </Badge>
                  ))}
                </div>
              )}
            </div>

            {/* AI Provider Override for Email AI Inbox */}
            <div className="space-y-3 rounded-lg border p-3.5">
              <div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <Label htmlFor="gmail-ai-provider" className="font-medium">
                    AI Provider for Email AI Inbox
                  </Label>
                  <Badge variant="outline" className="text-[11px] font-normal">
                    Global: {globalProviderMeta.shortLabel} · {globalModel}
                  </Badge>
                </div>
                <p className="mt-0.5 text-xs text-muted-foreground">
                  Choose whether Email AI Inbox follows global Application Settings or uses a dedicated AI provider and model.
                </p>
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor="gmail-ai-provider" className="text-xs">
                    Provider
                  </Label>
                  <select
                    id="gmail-ai-provider"
                    aria-label="Email AI Provider"
                    disabled={!canManageSettings}
                    value={cfgAiProvider || 'global'}
                    onChange={(e) => {
                      const v = e.target.value;
                      setCfgAiProvider(v === 'global' ? '' : v);
                      setCfgAiModel('');
                    }}
                    className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs disabled:opacity-50"
                  >
                    <option value="global">
                      Use Global Default ({globalProviderMeta.shortLabel})
                    </option>
                    {PROVIDER_ORDER.map((pid) => {
                      const pMeta = PROVIDER_META[pid];
                      const hasKey = aiSettings
                        ? Boolean(
                            aiSettings.configuredProviders?.[pid] ||
                              (pid === globalProviderId && aiSettings.hasApiKey),
                          )
                        : false;
                      return (
                        <option key={pid} value={pid}>
                          {pMeta.shortLabel}
                          {aiSettings ? (hasKey ? ' (Key saved)' : ' (Not configured)') : ''}
                        </option>
                      );
                    })}
                  </select>
                </div>
                <div className="space-y-1">
                  <Label htmlFor="gmail-ai-model" className="text-xs">
                    Model Override (optional)
                  </Label>
                  <Input
                    id="gmail-ai-model"
                    aria-label="Email AI Model Override"
                    disabled={!canManageSettings}
                    value={cfgAiModel}
                    onChange={(e) => setCfgAiModel(e.target.value)}
                    placeholder={`Default: ${draftDefaultModel}`}
                    className="font-mono text-xs"
                  />
                </div>
              </div>
            </div>

            {/* Polling & Lookback */}
            <div className="grid gap-3 sm:grid-cols-2 rounded-lg border p-3.5">
              <div className="space-y-1">
                <Label htmlFor="gmail-polling-interval">Background Polling Interval</Label>
                <select
                  id="gmail-polling-interval"
                  disabled={!canManageSettings}
                  value={cfgPollingInterval}
                  onChange={(e) => setCfgPollingInterval(Number(e.target.value))}
                  className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs disabled:opacity-50"
                >
                  {POLLING_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {opt.label}
                    </option>
                  ))}
                </select>
              </div>
              <div className="space-y-1">
                <Label htmlFor="gmail-lookback-days">Lookback Days</Label>
                <Input
                  id="gmail-lookback-days"
                  type="number"
                  min={1}
                  max={90}
                  disabled={!canManageSettings}
                  value={cfgLookbackDays}
                  onChange={(e) => setCfgLookbackDays(Number(e.target.value))}
                />
              </div>
            </div>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setSettingsOpen(false)}>
              Close
            </Button>
            <Button
              type="button"
              disabled={!canManageSettings || savingSettings}
              onClick={() => void handleSaveSettings()}
            >
              {savingSettings && <Loader2 className="h-4 w-4 animate-spin" />}
              Save Settings
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={vendorMemoryOpen} onOpenChange={setVendorMemoryOpen}>
        <DialogContent className="max-w-4xl max-h-[85vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>Vendor Memory Rules</DialogTitle>
            <DialogDescription>
              Inspect, toggle, confirm, or delete learned extraction rules and expense-type aliases.
            </DialogDescription>
          </DialogHeader>
          <GmailVendorMemoryTab canWrite={canWrite} />
        </DialogContent>
      </Dialog>
    </div>
  );
}
