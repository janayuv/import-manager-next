import * as React from 'react';
import { Link, useNavigate } from 'react-router-dom';
import {
  ArrowRight,
  Award,
  BarChart3,
  Bot,
  Building2,
  CheckCircle2,
  DatabaseBackup,
  FileCheck2,
  Loader2,
  Mail,
  Receipt,
  RefreshCw,
  Search,
  Send,
  ShieldAlert,
  Ship,
  Sparkles,
  Truck,
} from 'lucide-react';
import { AIInsightBriefCard } from '@/components/ai/AIInsightBriefCard';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { Input } from '@/components/ui/input';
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
import { formatDateSetting, formatDateTimeIST } from '@/lib/format';
import { cn } from '@/lib/utils';
import type { AIInsightBriefResult, AISettings } from '@/services/ai-service';
import type {
  DashboardActionQueues,
  DashboardOverview,
} from '@/services/dashboard-settings-service';
import type { BackupHealthStatus } from '@/services/data-ops-service';
import {
  FINISHED_ENTRY_STATUSES,
  type TallyExpenseQueueRow,
  type TallyPushQueueRow,
} from '@/services/tally-service';
import type { Company } from '@/types/company';
import {
  formatCompactINR,
  formatWholeINR,
  getPendingTallyExpenseRows,
  getPendingTallyShipmentRows,
  getTimeGreeting,
  isTallyBOEVoucherPending,
  isTallyPurchaseInvoicePending,
  type DashboardDerivedMetrics,
} from './dashboard-utils';

export type ActionQueueId =
  | 'arriving'
  | 'delivered-no-expense'
  | 'tally-expenses'
  | 'tally-boe-inv'
  | 'boe-no-delivery';

interface DailyActionDeskProps {
  username?: string;
  currentCompany: Company | null;
  overview: DashboardOverview;
  derived: DashboardDerivedMetrics;
  actionQueues: DashboardActionQueues | null;
  tallyShipments: TallyPushQueueRow[];
  tallyExpenses: TallyExpenseQueueRow[];
  gmailPendingCount: number;
  backupHealth: BackupHealthStatus | null;
  aiSettings: AISettings | null;
  aiBrief: AIInsightBriefResult | null;
  generatingBrief: boolean;
  canBackup: boolean;
  canWrite: boolean;
  runningBackup: boolean;
  onGenerateBrief: () => void;
  onDismissBrief: () => void;
  onRunBackup: () => void;
  onSwitchToAnalytics: () => void;
}

const QUICK_AI_CHIPS = [
  "Summarize this week's arriving shipments & any overdue ETAs",
  'Which BOE vouchers and expense bills are pending Tally push?',
  'Check BOE-completed shipments awaiting delivery & demurrage risk',
];

function renderTallyEntryBadge(label: string, status: string, changedAfterPush: boolean) {
  if (changedAfterPush) {
    return (
      <Badge variant="destructive" className="whitespace-nowrap text-[10px]">
        {label}: Drift
      </Badge>
    );
  }
  if (FINISHED_ENTRY_STATUSES.has(status)) {
    return (
      <Badge variant="success" className="whitespace-nowrap text-[10px]">
        {label}: {status === 'MANUAL_DONE' ? 'Manual' : 'Pushed'}
      </Badge>
    );
  }
  if (status === 'XML_EXPORTED') {
    return (
      <Badge variant="secondary" className="whitespace-nowrap text-[10px]">
        {label}: XML Pending
      </Badge>
    );
  }
  if (status === 'FAILED' || status === 'INCIDENT') {
    return (
      <Badge variant="destructive" className="whitespace-nowrap text-[10px]">
        {label}: {status}
      </Badge>
    );
  }
  if (status === 'UNKNOWN' || status === 'PUSHING') {
    return (
      <Badge variant="warning" className="whitespace-nowrap text-[10px]">
        {label}: {status}
      </Badge>
    );
  }
  return (
    <Badge variant="warning" className="whitespace-nowrap text-[10px]">
      {label}: Pending
    </Badge>
  );
}

function getExpenseStatusBadge(row: TallyExpenseQueueRow): {
  label: string;
  variant: 'default' | 'secondary' | 'destructive' | 'warning' | 'success' | 'info' | 'outline';
} {
  if (row.changedAfterPush) return { label: 'Drift', variant: 'destructive' };
  if (row.needsMapping) return { label: 'Needs Mapping', variant: 'warning' };
  if (row.billStatus === 'FAILED' || row.chaStatus === 'FAILED') {
    return { label: 'Failed', variant: 'destructive' };
  }
  if (row.billStatus === 'INCIDENT' || row.chaStatus === 'INCIDENT') {
    return { label: 'Incident', variant: 'destructive' };
  }
  if (row.billStatus === 'UNKNOWN' || row.chaStatus === 'UNKNOWN') {
    return { label: 'Verify in Tally', variant: 'warning' };
  }
  if (row.billStatus === 'XML_EXPORTED' || row.chaStatus === 'XML_EXPORTED') {
    return { label: 'XML Pending', variant: 'secondary' };
  }
  if (
    row.isPaidByClearingAgent &&
    FINISHED_ENTRY_STATUSES.has(row.billStatus) &&
    !FINISHED_ENTRY_STATUSES.has(row.chaStatus)
  ) {
    return { label: 'CHA Reimb Pending', variant: 'info' };
  }
  if (!row.eligible) {
    return { label: row.eligibilityBadge || 'Blocked', variant: 'outline' };
  }
  return { label: 'Ready', variant: 'info' };
}

export function DailyActionDesk({
  username,
  currentCompany,
  overview,
  derived,
  actionQueues,
  tallyShipments,
  tallyExpenses,
  gmailPendingCount,
  backupHealth,
  aiSettings,
  aiBrief,
  generatingBrief,
  canBackup,
  runningBackup,
  onGenerateBrief,
  onDismissBrief,
  onRunBackup,
  onSwitchToAnalytics,
}: DailyActionDeskProps) {
  const navigate = useNavigate();
  const dateFormat = useDateFormat();
  const [activeQueue, setActiveQueue] = React.useState<ActionQueueId>('arriving');
  const [tallySubFilter, setTallySubFilter] = React.useState<'all' | 'boe' | 'invoice'>('all');
  const [search, setSearch] = React.useState('');
  const [askPrompt, setAskPrompt] = React.useState('');

  const arrivingItems = actionQueues?.arrivingThisWeek ?? [];
  const overdueArrivingCount = actionQueues?.overdueEtaCount ?? 0;
  const deliveredNoExpItems = actionQueues?.deliveredMissingExpenses ?? [];
  const boeNoDelItems = actionQueues?.boeDoneDeliveryPending ?? [];

  const pendingExpenseRows = React.useMemo(
    () => getPendingTallyExpenseRows(tallyExpenses),
    [tallyExpenses],
  );
  const pendingExpenseTotal = React.useMemo(
    () => pendingExpenseRows.reduce((sum, r) => sum + (r.grossAmountInr || 0), 0),
    [pendingExpenseRows],
  );
  const expenseNeedsMappingCount = React.useMemo(
    () => pendingExpenseRows.filter((r) => r.needsMapping).length,
    [pendingExpenseRows],
  );

  const pendingTallyAll = React.useMemo(
    () => getPendingTallyShipmentRows(tallyShipments, 'all'),
    [tallyShipments],
  );
  const boeVoucherPendingCount = React.useMemo(
    () => pendingTallyAll.filter(isTallyBOEVoucherPending).length,
    [pendingTallyAll],
  );
  const purchaseInvPendingCount = React.useMemo(
    () => pendingTallyAll.filter(isTallyPurchaseInvoicePending).length,
    [pendingTallyAll],
  );
  const filteredTallyShipments = React.useMemo(
    () => getPendingTallyShipmentRows(tallyShipments, tallySubFilter),
    [tallyShipments, tallySubFilter],
  );

  const oldestDeliveredDays = deliveredNoExpItems.reduce(
    (max, it) => Math.max(max, it.daysSinceDelivery || 0),
    0,
  );
  const oldestBoeDays = boeNoDelItems.reduce((max, it) => Math.max(max, it.daysSinceBoe || 0), 0);

  const q = search.trim().toLowerCase();

  const visibleArriving = React.useMemo(
    () =>
      !q
        ? arrivingItems
        : arrivingItems.filter((it) =>
            `${it.invoiceNumber} ${it.supplierName} ${it.blAwbNumber} ${it.shipmentMode} ${it.status}`
              .toLowerCase()
              .includes(q),
          ),
    [arrivingItems, q],
  );
  const visibleDelNoExp = React.useMemo(
    () =>
      !q
        ? deliveredNoExpItems
        : deliveredNoExpItems.filter((it) =>
            `${it.invoiceNumber} ${it.supplierName} ${it.beNumber} ${it.status}`
              .toLowerCase()
              .includes(q),
          ),
    [deliveredNoExpItems, q],
  );
  const visibleExpenses = React.useMemo(
    () =>
      !q
        ? pendingExpenseRows
        : pendingExpenseRows.filter((r) =>
            `${r.serviceProviderName} ${r.invoiceNo} ${r.shipmentInvoiceNo} ${r.beNumber} ${r.supplierName}`
              .toLowerCase()
              .includes(q),
          ),
    [pendingExpenseRows, q],
  );
  const visibleTallyShipments = React.useMemo(
    () =>
      !q
        ? filteredTallyShipments
        : filteredTallyShipments.filter((r) =>
            `${r.invoiceNumber} ${r.supplierName} ${r.beNumber} ${r.shipmentStatus}`
              .toLowerCase()
              .includes(q),
          ),
    [filteredTallyShipments, q],
  );
  const visibleBoeNoDel = React.useMemo(
    () =>
      !q
        ? boeNoDelItems
        : boeNoDelItems.filter((it) =>
            `${it.invoiceNumber} ${it.supplierName} ${it.beNumber} ${it.status}`
              .toLowerCase()
              .includes(q),
          ),
    [boeNoDelItems, q],
  );

  const launchCopilot = React.useCallback((prompt: string) => {
    const clean = prompt.trim();
    if (!clean) return;
    emitAppAction({ type: 'open-copilot', prompt: clean, autoSend: true });
  }, []);

  const handleAskSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!askPrompt.trim()) {
      emitAppAction({ type: 'open-copilot' });
      return;
    }
    launchCopilot(askPrompt);
    setAskPrompt('');
  };

  const activeQueueMeta = React.useMemo(() => {
    switch (activeQueue) {
      case 'arriving':
        return {
          title: 'Arriving This Week & Overdue ETAs',
          description: 'Active shipments with ETA within 7 days (overdue items pinned first).',
          count: visibleArriving.length,
          modulePath: '/transit-shipments',
          moduleLabel: 'Open Transit Tracker',
          aiPrompt: `Analyze our ${arrivingItems.length} arriving/overdue shipments (${overdueArrivingCount} overdue) and highlight urgent follow-ups.`,
        };
      case 'delivered-no-expense':
        return {
          title: 'Delivered · Missing Expense Bills',
          description: 'Delivered shipments with zero recorded CHA, freight, or clearing invoices.',
          count: visibleDelNoExp.length,
          modulePath: '/expenses',
          moduleLabel: 'Open Expenses Ledger',
          aiPrompt: `We have ${deliveredNoExpItems.length} delivered shipments missing expense bills (oldest ${oldestDeliveredDays} days ago). What should we prioritize?`,
        };
      case 'tally-expenses':
        return {
          title: 'Expense Bills Pending Tally Push',
          description: 'Active expense invoices not yet pushed or marked manual-done in Tally Prime.',
          count: visibleExpenses.length,
          modulePath: '/tally-expenses',
          moduleLabel: 'Open Tally Expenses',
          aiPrompt: `Review ${pendingExpenseRows.length} expense bills pending Tally push (total ${formatCompactINR(pendingExpenseTotal)}, ${expenseNeedsMappingCount} needing mapping).`,
        };
      case 'tally-boe-inv':
        return {
          title: 'BOE Voucher & Purchase Invoice Pending Tally Push',
          description:
            'Shipments awaiting either BOE duty voucher push or Import Purchase Invoice push to Tally.',
          count: visibleTallyShipments.length,
          modulePath: '/tally-push',
          moduleLabel: 'Open Tally BOE Push',
          aiPrompt: `Summarize ${pendingTallyAll.length} shipments pending Tally push (${boeVoucherPendingCount} BOE voucher pending, ${purchaseInvPendingCount} purchase invoice pending).`,
        };
      case 'boe-no-delivery':
        return {
          title: 'BOE Completed · Delivery Pending',
          description:
            'Shipments with finalized/reconciled BOE or OOC still awaiting factory delivery (demurrage watch).',
          count: visibleBoeNoDel.length,
          modulePath: '/shipments',
          moduleLabel: 'Open Shipments',
          aiPrompt: `We have ${boeNoDelItems.length} shipments where BOE is done but delivery is pending (oldest ${oldestBoeDays} days since BOE). Check demurrage risk.`,
        };
    }
  }, [
    activeQueue,
    visibleArriving.length,
    arrivingItems.length,
    overdueArrivingCount,
    visibleDelNoExp.length,
    deliveredNoExpItems.length,
    oldestDeliveredDays,
    visibleExpenses.length,
    pendingExpenseRows.length,
    pendingExpenseTotal,
    expenseNeedsMappingCount,
    visibleTallyShipments.length,
    pendingTallyAll.length,
    boeVoucherPendingCount,
    purchaseInvPendingCount,
    visibleBoeNoDel.length,
    boeNoDelItems.length,
    oldestBoeDays,
  ]);

  const queueCards: Array<{
    id: ActionQueueId;
    title: string;
    count: number;
    icon: React.ComponentType<{ className?: string; strokeWidth?: number }>;
    subLabel: string;
    tone: 'destructive' | 'warning' | 'info' | 'primary' | 'success';
  }> = [
    {
      id: 'arriving',
      title: 'Arriving This Week',
      count: arrivingItems.length,
      icon: Ship,
      subLabel:
        overdueArrivingCount > 0
          ? `${overdueArrivingCount} overdue ETA`
          : arrivingItems.length > 0
          ? 'All within 7 days'
          : 'No arrivals due',
      tone: overdueArrivingCount > 0 ? 'destructive' : arrivingItems.length > 0 ? 'info' : 'success',
    },
    {
      id: 'delivered-no-expense',
      title: 'Delivered · No Expenses',
      count: deliveredNoExpItems.length,
      icon: Receipt,
      subLabel:
        deliveredNoExpItems.length > 0
          ? oldestDeliveredDays > 0
            ? `Oldest ${oldestDeliveredDays}d ago`
            : 'Needs expense bills'
          : 'All billed',
      tone: deliveredNoExpItems.length > 0 ? 'warning' : 'success',
    },
    {
      id: 'tally-expenses',
      title: 'Expenses → Tally',
      count: pendingExpenseRows.length,
      icon: Send,
      subLabel:
        pendingExpenseRows.length > 0
          ? `${formatCompactINR(pendingExpenseTotal)}${expenseNeedsMappingCount > 0 ? ` · ${expenseNeedsMappingCount} map` : ''}`
          : 'All synced',
      tone:
        expenseNeedsMappingCount > 0
          ? 'destructive'
          : pendingExpenseRows.length > 0
          ? 'warning'
          : 'success',
    },
    {
      id: 'tally-boe-inv',
      title: 'BOE + Inv → Tally',
      count: pendingTallyAll.length,
      icon: FileCheck2,
      subLabel: `BOE: ${boeVoucherPendingCount} · Inv: ${purchaseInvPendingCount}`,
      tone: pendingTallyAll.length > 0 ? 'primary' : 'success',
    },
    {
      id: 'boe-no-delivery',
      title: 'BOE Done · No Delivery',
      count: boeNoDelItems.length,
      icon: Truck,
      subLabel:
        boeNoDelItems.length > 0
          ? oldestBoeDays > 0
            ? `Oldest ${oldestBoeDays}d since BOE`
            : 'Awaiting dispatch'
          : 'All delivered',
      tone: boeNoDelItems.length > 0 && oldestBoeDays >= 5 ? 'destructive' : boeNoDelItems.length > 0 ? 'warning' : 'success',
    },
  ];

  const toneBarClass = (tone: (typeof queueCards)[number]['tone']) => {
    switch (tone) {
      case 'destructive':
        return 'bg-destructive-subtle text-destructive';
      case 'warning':
        return 'bg-warning-subtle text-warning';
      case 'info':
        return 'bg-info-subtle text-info';
      case 'success':
        return 'bg-success-subtle text-success';
      default:
        return 'bg-primary/10 text-primary';
    }
  };

  return (
    <div className="space-y-4">
      {/* Slim Greeting + Ask AI Command Bar */}
      <Card className="border-border bg-card shadow-sm">
        <CardContent className="space-y-3 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-base font-semibold tracking-tight text-foreground sm:text-lg">
                {getTimeGreeting()}
                {username ? `, ${username}` : ''}.
              </h2>
              {currentCompany && (
                <Badge
                  variant="outline"
                  className="gap-1 bg-surface-elevated/60 text-[11px]"
                  title={currentCompany.name}
                >
                  <Building2 className="h-3 w-3 text-muted-foreground" strokeWidth={ICON_STROKE_WIDTH} />
                  <span className="font-mono">{currentCompany.shortCode}</span>
                  {currentCompany.iecCode && (
                    <span className="text-muted-foreground">IEC {currentCompany.iecCode}</span>
                  )}
                </Badge>
              )}
              <Badge variant={overview.cacheHit ? 'secondary' : 'success'} className="text-[10px]">
                {overview.cacheHit ? '180s Cache Hit' : 'Live SQL Aggregation'}
              </Badge>
              {aiSettings && aiSettings.enabled ? (
                <Badge variant="success" className="gap-1 text-[10px]">
                  <Sparkles className="h-3 w-3" />
                  AI Ready
                </Badge>
              ) : aiSettings && !aiSettings.enabled ? (
                <Link to="/settings">
                  <Badge variant="warning" className="cursor-pointer gap-1 text-[10px] hover:opacity-85">
                    <Sparkles className="h-3 w-3" />
                    Enable AI in Settings
                  </Badge>
                </Link>
              ) : null}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1.5 text-xs"
                onClick={onGenerateBrief}
                disabled={generatingBrief}
              >
                {generatingBrief ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Sparkles className="h-3.5 w-3.5 text-primary" />
                )}
                {generatingBrief ? 'Analyzing...' : 'AI Daily Digest'}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 gap-1 text-xs text-muted-foreground hover:text-foreground"
                onClick={onSwitchToAnalytics}
              >
                <BarChart3 className="h-3.5 w-3.5" />
                Analytics
              </Button>
            </div>
          </div>

          <form onSubmit={handleAskSubmit} className="flex flex-col gap-2 sm:flex-row">
            <div className="relative flex-1">
              <Bot className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-primary" />
              <Input
                value={askPrompt}
                onChange={(e) => setAskPrompt(e.target.value)}
                placeholder="Ask AI in English or Tamil about today's arrivals, pending expenses, or Tally push..."
                className="h-9 bg-surface-elevated/40 pl-9 text-sm"
                aria-label="Ask AI Copilot"
              />
            </div>
            <Button type="submit" size="sm" className="h-9 gap-1.5 px-4 text-xs">
              <Sparkles className="h-3.5 w-3.5" />
              Ask Copilot
            </Button>
          </form>

          <div className="flex flex-wrap items-center gap-1.5">
            {QUICK_AI_CHIPS.map((chip) => (
              <button
                key={chip}
                type="button"
                onClick={() => launchCopilot(chip)}
                className="cursor-pointer rounded-full border border-border bg-surface-elevated/50 px-2.5 py-1 text-[11px] text-muted-foreground transition-colors hover:border-primary/40 hover:bg-primary/5 hover:text-foreground"
              >
                {chip}
              </button>
            ))}
          </div>
        </CardContent>
      </Card>

      {/* AI Daily Priority Digest */}
      {aiBrief && (
        <div className="space-y-2">
          <AIInsightBriefCard
            brief={aiBrief}
            fallbackTitle="AI Daily Priority Digest"
            onDismiss={onDismissBrief}
          />
          <div className="flex justify-end">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 gap-1.5 text-xs text-primary"
              onClick={() =>
                launchCopilot(
                  `Let's dive deeper into this executive briefing and plan action steps: ${aiBrief.focusAction || aiBrief.summary || aiBrief.title}`,
                )
              }
            >
              <Bot className="h-3.5 w-3.5" />
              Discuss in AI Copilot
            </Button>
          </div>
        </div>
      )}

      {/* 5 Daily Action Queue Summary Cards */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5">
        {queueCards.map((card) => {
          const Icon = card.icon;
          const active = activeQueue === card.id;
          return (
            <button
              key={card.id}
              type="button"
              aria-pressed={active}
              onClick={() => {
                setActiveQueue(card.id);
                setSearch('');
              }}
              className={cn(
                'group cursor-pointer rounded-lg border bg-card p-3.5 text-left transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
                active
                  ? 'border-primary ring-1 ring-primary/30 shadow-md'
                  : 'border-border shadow-xs hover:border-primary/40 hover:shadow-sm',
              )}
            >
              <div className="flex items-start justify-between gap-2">
                <span className="text-xs font-medium text-muted-foreground">{card.title}</span>
                <span className={cn('flex h-7 w-7 shrink-0 items-center justify-center rounded-md', toneBarClass(card.tone))}>
                  <Icon className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                </span>
              </div>
              <div className="mt-2 flex items-baseline justify-between gap-2">
                <span className="text-2xl font-bold tracking-tight text-foreground tabular-nums">
                  {card.count}
                </span>
                {active && (
                  <Badge variant="default" className="text-[10px]">
                    Viewing
                  </Badge>
                )}
              </div>
              <p className="mt-1 truncate text-[11px] font-medium text-muted-foreground tabular-nums">
                {card.subLabel}
              </p>
            </button>
          );
        })}
      </div>

      {/* Active Queue Detail Table */}
      <Card className="border-border bg-card shadow-sm">
        <CardHeader className="flex flex-col gap-3 pb-3 lg:flex-row lg:items-center lg:justify-between">
          <div className="space-y-0.5">
            <div className="flex flex-wrap items-center gap-2">
              <CardTitle className="text-base">{activeQueueMeta.title}</CardTitle>
              <Badge variant="secondary" className="font-mono text-[11px] tabular-nums">
                {activeQueueMeta.count}
              </Badge>
            </div>
            <CardDescription>{activeQueueMeta.description}</CardDescription>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {activeQueue === 'tally-boe-inv' && (
              <div className="flex items-center gap-1 rounded-lg border border-border bg-surface-elevated/60 p-1">
                {(
                  [
                    { id: 'all', label: `All (${pendingTallyAll.length})` },
                    { id: 'boe', label: `BOE Voucher (${boeVoucherPendingCount})` },
                    { id: 'invoice', label: `Purchase Invoice (${purchaseInvPendingCount})` },
                  ] as const
                ).map((tab) => (
                  <button
                    key={tab.id}
                    type="button"
                    onClick={() => setTallySubFilter(tab.id)}
                    className={cn(
                      'cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium transition-colors',
                      tallySubFilter === tab.id
                        ? 'bg-card text-foreground shadow-2xs'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>
            )}

            <div className="relative w-full sm:w-52">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter queue..."
                className="h-8 pl-8 text-xs"
                aria-label="Filter active queue"
              />
            </div>

            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 gap-1.5 text-xs"
              onClick={() => launchCopilot(activeQueueMeta.aiPrompt)}
            >
              <Sparkles className="h-3.5 w-3.5 text-primary" />
              Ask AI
            </Button>

            <Button
              type="button"
              variant="secondary"
              size="sm"
              className="h-8 gap-1 text-xs"
              onClick={() => navigate(activeQueueMeta.modulePath)}
            >
              {activeQueueMeta.moduleLabel}
              <ArrowRight className="h-3.5 w-3.5" />
            </Button>
          </div>
        </CardHeader>

        <CardContent>
          {activeQueue === 'arriving' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Invoice #</TableHead>
                    <TableHead>Supplier</TableHead>
                    <TableHead>Mode / BL-AWB</TableHead>
                    <TableHead>ETA</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead className="text-right">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleArriving.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className="py-8 text-center">
                        <div className="inline-flex items-center gap-2 text-xs text-muted-foreground">
                          <CheckCircle2 className="h-4 w-4 text-success" />
                          All caught up — no pending items in this queue.
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : (
                    visibleArriving.map((item) => (
                      <TableRow key={item.shipmentId}>
                        <TableCell className="font-mono text-xs font-semibold">
                          {item.invoiceNumber || item.shipmentId}
                        </TableCell>
                        <TableCell className="text-xs">{item.supplierName || '—'}</TableCell>
                        <TableCell className="text-xs">
                          <span className="font-mono uppercase">{item.shipmentMode || '—'}</span>
                          {item.blAwbNumber && (
                            <span className="ml-1.5 text-muted-foreground">· {item.blAwbNumber}</span>
                          )}
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-xs">
                          <div className="flex items-center gap-2">
                            <span className="font-mono">
                              {formatDateSetting(item.eta, dateFormat)}
                            </span>
                            {item.isOverdue ? (
                              <Badge variant="destructive" className="text-[10px]">
                                {Math.abs(item.daysUntilEta)}d overdue
                              </Badge>
                            ) : item.daysUntilEta === 0 ? (
                              <Badge variant="warning" className="text-[10px]">
                                Today
                              </Badge>
                            ) : (
                              <Badge variant="info" className="text-[10px]">
                                In {item.daysUntilEta}d
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant="outline" className="font-mono text-[10px] uppercase">
                            {item.status}
                          </Badge>
                        </TableCell>
                        <TableCell className="text-right">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 text-xs"
                            onClick={() => navigate('/transit-shipments')}
                          >
                            Track
                            <ArrowRight className="h-3 w-3" />
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          )}

          {activeQueue === 'delivered-no-expense' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Invoice #</TableHead>
                    <TableHead>Supplier</TableHead>
                    <TableHead>BE #</TableHead>
                    <TableHead>Delivery Date</TableHead>
                    <TableHead>Aging</TableHead>
                    <TableHead className="text-right">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleDelNoExp.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className="py-8 text-center">
                        <div className="inline-flex items-center gap-2 text-xs text-muted-foreground">
                          <CheckCircle2 className="h-4 w-4 text-success" />
                          All caught up — no pending items in this queue.
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : (
                    visibleDelNoExp.map((item) => (
                      <TableRow key={item.shipmentId}>
                        <TableCell className="font-mono text-xs font-semibold">
                          {item.invoiceNumber || item.shipmentId}
                        </TableCell>
                        <TableCell className="text-xs">{item.supplierName || '—'}</TableCell>
                        <TableCell className="font-mono text-xs">{item.beNumber || '—'}</TableCell>
                        <TableCell className="whitespace-nowrap font-mono text-xs">
                          {item.deliveryDate ? formatDateSetting(item.deliveryDate, dateFormat) : '—'}
                        </TableCell>
                        <TableCell>
                          <Badge
                            variant={item.daysSinceDelivery >= 7 ? 'destructive' : 'warning'}
                            className="text-[10px] tabular-nums"
                          >
                            {item.daysSinceDelivery}d ago
                          </Badge>
                        </TableCell>
                        <TableCell className="text-right">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 text-xs"
                            onClick={() => navigate(`/expenses?shipmentId=${encodeURIComponent(item.shipmentId)}`)}
                          >
                            Add Expense
                            <ArrowRight className="h-3 w-3" />
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          )}

          {activeQueue === 'tally-expenses' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Service Provider</TableHead>
                    <TableHead>Bill #</TableHead>
                    <TableHead>Shipment Inv #</TableHead>
                    <TableHead className="text-right">Gross INR</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead className="text-right">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleExpenses.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className="py-8 text-center">
                        <div className="inline-flex items-center gap-2 text-xs text-muted-foreground">
                          <CheckCircle2 className="h-4 w-4 text-success" />
                          All caught up — no pending items in this queue.
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : (
                    visibleExpenses.map((row) => {
                      const badge = getExpenseStatusBadge(row);
                      return (
                        <TableRow key={row.expenseInvoiceId}>
                          <TableCell className="text-xs font-medium">
                            {row.serviceProviderName || '—'}
                          </TableCell>
                          <TableCell className="font-mono text-xs">{row.invoiceNo || '—'}</TableCell>
                          <TableCell className="font-mono text-xs">
                            {row.shipmentInvoiceNo || row.shipmentId}
                          </TableCell>
                          <TableCell className="whitespace-nowrap text-right font-mono text-xs font-medium tabular-nums">
                            {formatWholeINR(row.grossAmountInr)}
                          </TableCell>
                          <TableCell>
                            <Badge variant={badge.variant} className="whitespace-nowrap text-[10px]">
                              {badge.label}
                            </Badge>
                          </TableCell>
                          <TableCell className="text-right">
                            <Button
                              size="sm"
                              variant="outline"
                              className="h-7 gap-1 text-xs"
                              onClick={() =>
                                navigate(
                                  `/tally-expenses?expenseInvoiceId=${encodeURIComponent(row.expenseInvoiceId)}&shipmentId=${encodeURIComponent(row.shipmentId)}`,
                                )
                              }
                            >
                              Push in Tally
                              <ArrowRight className="h-3 w-3" />
                            </Button>
                          </TableCell>
                        </TableRow>
                      );
                    })
                  )}
                </TableBody>
              </Table>
            </div>
          )}

          {activeQueue === 'tally-boe-inv' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Invoice #</TableHead>
                    <TableHead>BE # &amp; Date</TableHead>
                    <TableHead>Supplier</TableHead>
                    <TableHead className="text-right">Invoice / Duty INR</TableHead>
                    <TableHead>Pending Vouchers</TableHead>
                    <TableHead className="text-right">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleTallyShipments.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className="py-8 text-center">
                        <div className="inline-flex items-center gap-2 text-xs text-muted-foreground">
                          <CheckCircle2 className="h-4 w-4 text-success" />
                          All caught up — no pending items in this queue.
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : (
                    visibleTallyShipments.map((row) => (
                      <TableRow key={row.shipmentId}>
                        <TableCell className="font-mono text-xs font-semibold">
                          {row.invoiceNumber || row.shipmentId}
                        </TableCell>
                        <TableCell className="whitespace-nowrap text-xs">
                          <div className="font-mono">{row.beNumber || '—'}</div>
                          {row.beDate && (
                            <div className="text-[11px] text-muted-foreground">
                              {formatDateSetting(row.beDate, dateFormat)}
                            </div>
                          )}
                        </TableCell>
                        <TableCell className="text-xs">{row.supplierName || '—'}</TableCell>
                        <TableCell className="whitespace-nowrap text-right font-mono text-xs tabular-nums">
                          <div>{row.invoiceAmountInr > 0 ? formatWholeINR(row.invoiceAmountInr) : '—'}</div>
                          <div className="text-[11px] text-muted-foreground">
                            Duty: {row.customsDutyTotalInr > 0 ? formatWholeINR(row.customsDutyTotalInr) : '—'}
                          </div>
                        </TableCell>
                        <TableCell>
                          <div className="flex flex-wrap items-center gap-1.5">
                            {renderTallyEntryBadge('BOE', row.boeStatus, row.boeChangedAfterPush)}
                            {renderTallyEntryBadge('Inv', row.invoiceStatus, row.invoiceChangedAfterPush)}
                            {!row.eligible && row.eligibilityBadge && (
                              <Badge variant="outline" className="text-[10px]">
                                {row.eligibilityBadge}
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="text-right">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 text-xs"
                            onClick={() =>
                              navigate(`/tally-push?shipmentId=${encodeURIComponent(row.shipmentId)}`)
                            }
                          >
                            Open Tally Push
                            <ArrowRight className="h-3 w-3" />
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          )}

          {activeQueue === 'boe-no-delivery' && (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Invoice #</TableHead>
                    <TableHead>Supplier</TableHead>
                    <TableHead>BE #</TableHead>
                    <TableHead>OOC / BOE Date</TableHead>
                    <TableHead>Aging &amp; Status</TableHead>
                    <TableHead className="text-right">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {visibleBoeNoDel.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6} className="py-8 text-center">
                        <div className="inline-flex items-center gap-2 text-xs text-muted-foreground">
                          <CheckCircle2 className="h-4 w-4 text-success" />
                          All caught up — no pending items in this queue.
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : (
                    visibleBoeNoDel.map((item) => (
                      <TableRow key={item.shipmentId}>
                        <TableCell className="font-mono text-xs font-semibold">
                          {item.invoiceNumber || item.shipmentId}
                        </TableCell>
                        <TableCell className="text-xs">{item.supplierName || '—'}</TableCell>
                        <TableCell className="font-mono text-xs">{item.beNumber || '—'}</TableCell>
                        <TableCell className="whitespace-nowrap font-mono text-xs">
                          {item.boeCompletedDate
                            ? formatDateSetting(item.boeCompletedDate, dateFormat)
                            : '—'}
                        </TableCell>
                        <TableCell>
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge
                              variant={item.daysSinceBoe >= 5 ? 'destructive' : 'warning'}
                              className="text-[10px] tabular-nums"
                            >
                              {item.daysSinceBoe}d since BOE
                            </Badge>
                            <Badge variant="outline" className="font-mono text-[10px] uppercase">
                              {item.status}
                            </Badge>
                          </div>
                        </TableCell>
                        <TableCell className="text-right">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 gap-1 text-xs"
                            onClick={() => navigate('/shipments')}
                          >
                            Update Delivery
                            <ArrowRight className="h-3 w-3" />
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Operational Pulse Strip */}
      <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
        <Card className="border-border bg-card shadow-xs">
          <CardContent className="flex items-center justify-between gap-3 p-4">
            <div className="space-y-0.5">
              <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
                <Mail className="h-3.5 w-3.5 text-primary" />
                Email AI Inbox
              </div>
              <div className="text-lg font-bold text-foreground tabular-nums">
                {gmailPendingCount} pending
              </div>
              <p className="text-[11px] text-muted-foreground">Proposals waiting for review</p>
            </div>
            <Button size="sm" variant="outline" className="h-7 text-xs" asChild>
              <Link to="/gmail-agent">Review</Link>
            </Button>
          </CardContent>
        </Card>

        <Card className="border-border bg-card shadow-xs">
          <CardContent className="flex items-center justify-between gap-3 p-4">
            <div className="space-y-0.5">
              <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
                {overview.kpis.overdueInsurancePolicyCount > 0 ? (
                  <ShieldAlert className="h-3.5 w-3.5 text-destructive" />
                ) : (
                  <Award className="h-3.5 w-3.5 text-success" />
                )}
                Compliance &amp; Credits
              </div>
              <div className="text-sm font-semibold text-foreground tabular-nums">
                {overview.kpis.overdueInsurancePolicyCount > 0
                  ? `${overview.kpis.overdueInsurancePolicyCount} insurance overdue`
                  : `${formatCompactINR(derived.rodtepAvailableInr)} RoDTEP pool`}
              </div>
              <p className="text-[11px] text-muted-foreground tabular-nums">
                {derived.rodtepExpiringSoonCount > 0
                  ? `${derived.rodtepExpiringSoonCount} scrip expiring ≤30d`
                  : `${derived.rodtepActiveCount} active RoDTEP scrips`}
              </p>
            </div>
            <Button size="sm" variant="outline" className="h-7 text-xs" asChild>
              <Link
                to={
                  overview.kpis.overdueInsurancePolicyCount > 0
                    ? '/shipments?insuranceFilter=overdue'
                    : '/rodtep'
                }
              >
                {overview.kpis.overdueInsurancePolicyCount > 0 ? 'Fix' : 'Scrips'}
              </Link>
            </Button>
          </CardContent>
        </Card>

        <Card className="border-border bg-card shadow-xs">
          <CardContent className="flex items-center justify-between gap-3 p-4">
            <div className="min-w-0 space-y-0.5">
              <div className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
                <DatabaseBackup className="h-3.5 w-3.5 text-primary" />
                Vault &amp; Backups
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
                    {backupHealth.status}
                  </Badge>
                )}
              </div>
              <div className="text-sm font-semibold text-foreground tabular-nums">
                {backupHealth
                  ? `${backupHealth.verifiedBackups}/${backupHealth.totalBackups} verified`
                  : 'SQLCipher Encrypted'}
              </div>
              <p className="truncate text-[11px] text-muted-foreground">
                {backupHealth?.lastBackupTime
                  ? formatDateTimeIST(backupHealth.lastBackupTime, dateFormat)
                  : 'No recent restore point'}
              </p>
            </div>
            {canBackup && (
              <div className="flex shrink-0 items-center gap-1.5">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-7 gap-1 px-2 text-xs"
                  disabled={runningBackup}
                  onClick={onRunBackup}
                  title="Run Verified Backup"
                >
                  <RefreshCw className={cn('h-3 w-3', runningBackup && 'animate-spin')} />
                  {runningBackup ? '...' : 'Backup'}
                </Button>
                <Button size="sm" variant="ghost" className="h-7 px-2 text-xs" asChild>
                  <Link to="/database">Console</Link>
                </Button>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
