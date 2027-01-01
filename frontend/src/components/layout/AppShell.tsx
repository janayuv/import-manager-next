import * as React from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { Events } from '@wailsio/runtime';
import { useActivityHeartbeat } from '@/hooks/useActivityHeartbeat';
import { gmailAgentService } from '@/services/gmail-agent-service';
import { insuranceService } from '@/services/insurance-service';
import { GmailAgentBridge } from '@/components/gmail/GmailAgentBridge';
import {
  Activity,
  AlertTriangle,
  ArrowUpCircle,
  Award,
  BadgePercent,
  BarChart3,
  Bot,
  Box,
  Calculator,
  ChevronDown,
  ChevronRight,
  Compass,
  CreditCard,
  Database,
  FileCheck2,
  FileSpreadsheet,
  FileText,
  HelpCircle,
  History,
  KeyRound,
  Landmark,
  LayoutDashboard,
  Link2,
  ListChecks,
  LogOut,
  Mail,
  Menu,
  PackageSearch,
  PanelLeftClose,
  PanelLeftOpen,
  Receipt,
  Scale,
  Search,
  Send,
  Settings,
  Shield,
  ShieldAlert,
  Ship,
  ShoppingBag,
  SlidersHorizontal,
  Trash2,
  Truck,
  Users,
  Wand2,
  Wrench,
  X,
} from 'lucide-react';
import { ThemeModeToggle } from '@/components/layout/ThemeModeToggle';
import { AppStatusBar } from '@/components/layout/AppStatusBar';
import { NotificationCenter } from '@/components/notifications/NotificationCenter';
import { CommandPaletteDialog } from '@/components/system/CommandPaletteDialog';
import { KeyboardShortcutsDialog } from '@/components/system/KeyboardShortcutsDialog';
import { DocumentPreviewDialog, type DocumentPreviewFile } from '@/components/system/DocumentPreviewDialog';
import { UpdateDialog } from '@/components/system/UpdateDialog';
import { CopilotDrawer } from '@/components/ai/copilot/CopilotDrawer';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { LoadingState, StatusBanner } from '@/components/ui/state-view';
import { CompanySwitcher } from '@/components/company/CompanySwitcher';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { emitAppAction, subscribeAppActions } from '@/lib/app-events';
import { tallyService } from '@/services/tally-service';
import { cn } from '@/lib/utils';

interface NavItem {
  to: string;
  label: string;
  icon: React.ComponentType<{ className?: string; strokeWidth?: number }>;
  permission?: string;
  badgeKey?: 'gmailPending' | 'insuranceOverdue';
}

interface NavGroup {
  id: string;
  title: string;
  desktopOnly?: boolean;
  items: NavItem[];
}

const PINNED_NAV_ITEMS: NavItem[] = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard },
];

const NAV_GROUPS: NavGroup[] = [
  {
    id: 'import-shipment',
    title: 'Import Shipment',
    items: [
      {
        to: '/gmail-agent',
        label: 'Email AI Inbox',
        icon: Mail,
        permission: 'data.read',
        badgeKey: 'gmailPending',
      },
      { to: '/shipments', label: 'Shipments', icon: Ship, badgeKey: 'insuranceOverdue' },
      { to: '/shipment-wizard', label: 'Shipment Wizard', icon: ListChecks, permission: 'data.read' },
      { to: '/transit-shipments', label: 'Transit Tracker', icon: Compass },
      { to: '/invoices', label: 'Invoices', icon: FileText },
      { to: '/invoice-wizard', label: 'Invoice Wizard', icon: Wand2 },
    ],
  },
  {
    id: 'procurement-payments',
    title: 'Procurement & Payments',
    items: [
      { to: '/purchase-orders', label: 'Purchase Orders', icon: ShoppingBag },
      { to: '/payments', label: 'Payments & Annexures', icon: CreditCard },
      { to: '/advance-reconciliation', label: 'Advance & Material Tracker', icon: Scale },
    ],
  },
  {
    id: 'customs',
    title: 'Customs',
    items: [
      { to: '/boe-entry', label: 'BOE Entry', icon: Calculator },
      { to: '/boe', label: 'BOE Registry', icon: FileSpreadsheet },
      { to: '/reconciled-boe', label: 'Reconciled BOEs', icon: FileCheck2 },
      { to: '/cbic-rates', label: 'CBIC Rates', icon: Landmark },
      { to: '/rodtep', label: 'RoDTEP Scrips', icon: Award },
      { to: '/cepa-savings', label: 'CEPA Savings Details', icon: BadgePercent, permission: 'data.read' },
    ],
  },
  {
    id: 'expenses-reports',
    title: 'Expenses & Reports',
    items: [
      { to: '/expenses', label: 'Expenses', icon: Receipt },
      { to: '/expense-reports', label: 'Expense Reports', icon: BarChart3 },
      { to: '/reports/landed-cost', label: 'Landed Cost Report', icon: PackageSearch },
      { to: '/part-analysis', label: 'Part Period Analysis', icon: History },
      { to: '/reports/monthly-imports', label: 'Monthly Import Report', icon: FileSpreadsheet, permission: 'data.read' },
    ],
  },
  {
    id: 'master-data',
    title: 'Master Data',
    items: [
      { to: '/suppliers', label: 'Suppliers', icon: Users },
      { to: '/items', label: 'Item Master', icon: Box },
    ],
  },
  {
    id: 'tally-prime',
    title: 'Tally Prime',
    desktopOnly: true,
    items: [
      { to: '/tally-push', label: 'Tally Voucher Push', icon: Send, permission: 'data.read' },
      { to: '/tally-expenses', label: 'Expense Vouchers', icon: Receipt, permission: 'data.read' },
      { to: '/tally-mapping', label: 'Tally Name Mapping', icon: Link2, permission: 'data.read' },
    ],
  },
  {
    id: 'data-system',
    title: 'Data & System',
    items: [
      { to: '/database', label: 'Database & Backups', icon: Database, permission: 'backup.create' },
      { to: '/recycle-bin', label: 'Recycle Bin', icon: Trash2, permission: 'recycle_bin.view' },
      { to: '/settings', label: 'Settings', icon: Settings },
    ],
  },
  {
    id: 'automation-ops',
    title: 'Automation & Ops',
    items: [
      { to: '/admin/operations-center', label: 'Operations Center', icon: Truck, permission: 'automation.ops_center' },
      { to: '/admin/automation-center', label: 'Automation Center', icon: Bot, permission: 'automation.view' },
      { to: '/admin/automation-rules', label: 'Automation Rules', icon: SlidersHorizontal, permission: 'automation.view' },
    ],
  },
  {
    id: 'security-diagnostics',
    title: 'Security & Diagnostics',
    items: [
      { to: '/admin/security-center', label: 'Security Center', icon: Shield, permission: 'security.session_read' },
      { to: '/admin/roles-permissions', label: 'Roles & Permissions', icon: KeyRound, permission: 'role.read' },
      { to: '/admin/activity-log', label: 'Audit Trail', icon: History, permission: 'admin.activity_log' },
      { to: '/admin/user-activity', label: 'User Activity', icon: Activity, permission: 'admin.user_activity' },
      { to: '/admin/system-health', label: 'System Health', icon: ShieldAlert, permission: 'admin.system_health' },
      { to: '/admin/system-tools', label: 'System Tools', icon: Wrench, permission: 'admin.system_tools' },
      { to: '/admin/error-center', label: 'Error Center', icon: AlertTriangle, permission: 'admin.system_health' },
    ],
  },
];

const SIDEBAR_STORAGE_KEY = 'im_sidebar_hidden';
const SIDEBAR_GROUPS_STORAGE_KEY = 'im_sidebar_expanded_groups';

function readInitialSidebarHidden(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_STORAGE_KEY) === 'true';
  } catch {
    return false;
  }
}

function readInitialExpandedGroups(): Record<string, boolean> {
  try {
    const raw = window.localStorage.getItem(SIDEBAR_GROUPS_STORAGE_KEY);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return {};
    }
    const result: Record<string, boolean> = {};
    for (const [key, value] of Object.entries(parsed)) {
      if (typeof value === 'boolean') {
        result[key] = value;
      }
    }
    return result;
  } catch {
    return {};
  }
}

function isNavItemActive(pathname: string, to: string): boolean {
  if (to === '/') return pathname === '/';
  return pathname === to || pathname.startsWith(`${to}/`);
}

export function AppShell() {
  const location = useLocation();
  const { session, setupStatus, hasPermission, logout } = useAuth();
  const { isSwitching } = useCompany();
  const [tallyPushWaiting, setTallyPushWaiting] = React.useState(false);
  const [sidebarHidden, setSidebarHidden] = React.useState<boolean>(() => readInitialSidebarHidden());
  const [expandedGroups, setExpandedGroups] = React.useState<Record<string, boolean>>(() =>
    readInitialExpandedGroups(),
  );
  const [mobileNavOpen, setMobileNavOpen] = React.useState(false);
  const [updateOpen, setUpdateOpen] = React.useState(false);
  const [commandPaletteOpen, setCommandPaletteOpen] = React.useState(false);
  const [copilotOpen, setCopilotOpen] = React.useState(false);
  const [copilotLaunchRequest, setCopilotLaunchRequest] = React.useState<{
    id: number;
    prompt: string;
    autoSend: boolean;
  } | null>(null);
  const [shortcutsOpen, setShortcutsOpen] = React.useState(false);
  const [previewDoc, setPreviewDoc] = React.useState<DocumentPreviewFile | null>(null);
  const [gmailPendingCount, setGmailPendingCount] = React.useState(0);
  const [insuranceOverdueCount, setInsuranceOverdueCount] = React.useState(0);
  const canReadData = hasPermission('data.read');

  const toggleSidebar = React.useCallback((hidden: boolean) => {
    setSidebarHidden(hidden);
    try {
      window.localStorage.setItem(SIDEBAR_STORAGE_KEY, String(hidden));
    } catch {
      // Ignore storage errors in restricted WebViews.
    }
  }, []);

  const persistExpandedGroups = React.useCallback((next: Record<string, boolean>) => {
    try {
      window.localStorage.setItem(SIDEBAR_GROUPS_STORAGE_KEY, JSON.stringify(next));
    } catch {
      // Ignore storage errors in restricted WebViews.
    }
  }, []);

  const toggleGroup = React.useCallback(
    (groupId: string) => {
      setExpandedGroups((prev) => {
        const next = { ...prev, [groupId]: !prev[groupId] };
        persistExpandedGroups(next);
        return next;
      });
    },
    [persistExpandedGroups],
  );

  React.useEffect(() => {
    const activeGroup = NAV_GROUPS.find((group) =>
      group.items.some((item) => isNavItemActive(location.pathname, item.to)),
    );
    if (!activeGroup) return;
    setExpandedGroups((prev) => {
      if (prev[activeGroup.id]) return prev;
      const next = { ...prev, [activeGroup.id]: true };
      persistExpandedGroups(next);
      return next;
    });
  }, [location.pathname, persistExpandedGroups]);

  React.useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null;
      const activeTag = (document.activeElement?.tagName || '').toLowerCase();
      const isInput =
        activeTag === 'input' ||
        activeTag === 'textarea' ||
        activeTag === 'select' ||
        Boolean(target?.isContentEditable) ||
        Boolean((document.activeElement as HTMLElement | null)?.isContentEditable);

      if ((e.ctrlKey || e.metaKey) && e.shiftKey && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCopilotOpen((prev) => !prev);
      } else if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCommandPaletteOpen((prev) => !prev);
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'b') {
        e.preventDefault();
        toggleSidebar(!sidebarHidden);
      } else if (
        !e.defaultPrevented &&
        !isInput &&
        e.altKey &&
        e.shiftKey &&
        e.key.toLowerCase() === 'n'
      ) {
        e.preventDefault();
        emitAppAction({ type: 'toggle-notifications' });
      } else if (!isInput && (e.key === '?' || ((e.ctrlKey || e.metaKey) && e.key === '/'))) {
        e.preventDefault();
        setShortcutsOpen((prev) => !prev);
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [sidebarHidden, toggleSidebar]);

  React.useEffect(() => {
    return subscribeAppActions((action) => {
      switch (action.type) {
        case 'open-command-palette':
          setCommandPaletteOpen(true);
          break;
        case 'open-shortcuts':
          setShortcutsOpen(true);
          break;
        case 'open-updates':
          setUpdateOpen(true);
          break;
        case 'open-copilot':
          setCopilotOpen(true);
          if (action.prompt && action.prompt.trim()) {
            setCopilotLaunchRequest({
              id: Date.now() + Math.random(),
              prompt: action.prompt.trim(),
              autoSend: Boolean(action.autoSend),
            });
          }
          break;
      }
    });
  }, []);

  // Track user interactions for backend idle auto-trim without conflating background polling.
  useActivityHeartbeat();

  React.useEffect(() => {
    if (!isSwitching) {
      setTallyPushWaiting(false);
      return;
    }
    let active = true;
    void tallyService
      .isPushInProgress()
      .then((busy) => {
        if (active) setTallyPushWaiting(Boolean(busy));
      })
      .catch(() => {
        if (active) setTallyPushWaiting(false);
      });
    return () => {
      active = false;
    };
  }, [isSwitching]);

  React.useEffect(() => {
    if (!canReadData) {
      setGmailPendingCount(0);
      setInsuranceOverdueCount(0);
      return;
    }

    let active = true;
    const refreshPendingCount = async () => {
      try {
        const counts = await gmailAgentService.getPendingCount();
        if (active) {
          setGmailPendingCount(counts?.needsActionTotal ?? 0);
        }
      } catch {
        // Ignore transient badge fetch errors (e.g. before company DB mount).
      }
    };

    const refreshInsuranceOverdueCount = async () => {
      try {
        const count = await insuranceService.getOverdueCount();
        if (active) {
          setInsuranceOverdueCount(count ?? 0);
        }
      } catch {
        // Ignore transient badge fetch errors (e.g. before company DB mount).
      }
    };

    void refreshPendingCount();
    void refreshInsuranceOverdueCount();

    let unlistenProposals: (() => void) | undefined;
    let unlistenSync: (() => void) | undefined;
    try {
      unlistenProposals = Events.On('gmail:proposals_updated', () => {
        void refreshPendingCount();
      });
      unlistenSync = Events.On('gmail:sync_updated', () => {
        void refreshPendingCount();
      });
    } catch {
      // Ignore if Wails event runtime is unavailable.
    }

    const unsubAppActions = subscribeAppActions((action) => {
      if (action.type === 'insurance-updated') {
        void refreshInsuranceOverdueCount();
      }
    });

    return () => {
      active = false;
      unsubAppActions();
      try {
        unlistenProposals?.();
        unlistenSync?.();
      } catch {
        // Ignore cleanup errors.
      }
    };
  }, [canReadData]);

  const renderNavLink = (item: NavItem, collapsed: boolean, onNavigate?: () => void) => {
    const Icon = item.icon;
    return (
      <NavLink
        key={item.to}
        to={item.to}
        end={item.to === '/'}
        title={item.label}
        aria-label={item.label}
        onClick={onNavigate}
        className={({ isActive }) =>
          cn(
            'ui-touch-target flex items-center rounded-md text-sm font-medium transition-colors',
            collapsed ? 'justify-center px-2 py-2' : 'gap-2.5 px-2.5 py-1.5',
            isActive
              ? 'bg-primary text-primary-foreground shadow-2xs'
              : 'text-muted-foreground hover:bg-accent hover:text-accent-foreground',
          )
        }
      >
        <Icon className="h-4 w-4 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
        {!collapsed && <span className="truncate">{item.label}</span>}
        {!collapsed && item.badgeKey === 'gmailPending' && gmailPendingCount > 0 && (
          <Badge
            variant="secondary"
            className="ml-auto h-5 min-w-5 justify-center px-1.5 text-[10px] font-semibold"
            aria-label={`${gmailPendingCount} pending email proposals`}
          >
            {gmailPendingCount}
          </Badge>
        )}
        {!collapsed && item.badgeKey === 'insuranceOverdue' && insuranceOverdueCount > 0 && (
          <Badge
            variant="destructive"
            className="ml-auto h-5 min-w-5 justify-center px-1.5 text-[10px] font-semibold"
            title={`${insuranceOverdueCount} shipment${insuranceOverdueCount === 1 ? '' : 's'} with overdue Open Cover insurance policy`}
            aria-label={`${insuranceOverdueCount} overdue insurance ${insuranceOverdueCount === 1 ? 'policy' : 'policies'}`}
          >
            {insuranceOverdueCount}
          </Badge>
        )}
      </NavLink>
    );
  };

  const renderNavGroups = (collapsed: boolean, navScope: 'desktop' | 'mobile', onNavigate?: () => void) => {
    const visiblePinned = PINNED_NAV_ITEMS.filter(
      (item) => !item.permission || hasPermission(item.permission),
    );

    return (
      <>
        {visiblePinned.length > 0 && (
          <div className="space-y-1">
            {visiblePinned.map((item) => renderNavLink(item, collapsed, onNavigate))}
          </div>
        )}
        {NAV_GROUPS.map((group) => {
          if (group.desktopOnly && navScope === 'mobile') return null;
          const visibleItems = group.items.filter(
            (item) => !item.permission || hasPermission(item.permission),
          );
          if (visibleItems.length === 0) return null;

          if (collapsed) {
            return (
              <div key={group.id} className="space-y-1">
                <div className="mx-auto my-2 h-px w-8 bg-border" />
                {visibleItems.map((item) => renderNavLink(item, true, onNavigate))}
              </div>
            );
          }

          const isOpen = Boolean(expandedGroups[group.id]);
          const panelId = `nav-group-${navScope}-${group.id}`;
          const hasActiveItem = visibleItems.some((item) => isNavItemActive(location.pathname, item.to));
          const hasGmailPendingBadge =
            gmailPendingCount > 0 && visibleItems.some((item) => item.badgeKey === 'gmailPending');
          const hasInsuranceOverdueBadge =
            insuranceOverdueCount > 0 &&
            visibleItems.some((item) => item.badgeKey === 'insuranceOverdue');

          return (
            <div key={group.id} className="space-y-1">
              <button
                type="button"
                aria-expanded={isOpen}
                aria-controls={panelId}
                onClick={() => toggleGroup(group.id)}
                className={cn(
                  'ui-touch-target flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left transition-colors cursor-pointer',
                  'hover:bg-accent/60 hover:text-foreground',
                  hasActiveItem && !isOpen ? 'text-foreground' : 'text-muted-foreground',
                )}
              >
                <span className="ui-overline truncate text-inherit">{group.title}</span>
                <span className="flex shrink-0 items-center gap-1.5">
                  {!isOpen && hasGmailPendingBadge && (
                    <Badge
                      variant="secondary"
                      className="h-4 min-w-4 justify-center px-1 text-[10px] font-semibold"
                      aria-label={`${gmailPendingCount} pending email proposals`}
                    >
                      {gmailPendingCount}
                    </Badge>
                  )}
                  {!isOpen && hasInsuranceOverdueBadge && (
                    <Badge
                      variant="destructive"
                      className="h-4 min-w-4 justify-center px-1 text-[10px] font-semibold"
                      title={`${insuranceOverdueCount} shipment${insuranceOverdueCount === 1 ? '' : 's'} with overdue Open Cover insurance policy`}
                      aria-label={`${insuranceOverdueCount} overdue insurance ${insuranceOverdueCount === 1 ? 'policy' : 'policies'}`}
                    >
                      {insuranceOverdueCount}
                    </Badge>
                  )}
                  {isOpen ? (
                    <ChevronDown className="h-3.5 w-3.5 shrink-0 opacity-70" strokeWidth={ICON_STROKE_WIDTH} />
                  ) : (
                    <ChevronRight className="h-3.5 w-3.5 shrink-0 opacity-70" strokeWidth={ICON_STROKE_WIDTH} />
                  )}
                </span>
              </button>
              {isOpen && (
                <div id={panelId} className="space-y-0.5 pl-1">
                  {visibleItems.map((item) => renderNavLink(item, false, onNavigate))}
                </div>
              )}
            </div>
          );
        })}
      </>
    );
  };

  return (
    <div className="flex min-h-screen md:h-screen md:overflow-hidden bg-background text-foreground">
      <GmailAgentBridge />
      {mobileNavOpen && (
        <div className="fixed inset-0 z-50 flex md:hidden" role="dialog" aria-modal="true" aria-label="Mobile navigation">
          <div
            className="fixed inset-0 bg-black/50 backdrop-blur-xs"
            onClick={() => setMobileNavOpen(false)}
          />
          <div className="relative z-10 flex w-72 max-w-[85vw] flex-col border-r border-border bg-card shadow-xl">
            <div className="flex items-center justify-between border-b border-border px-4 py-4">
              <div>
                <div className="flex items-center gap-2">
                  <span className="text-base font-bold tracking-tight">Import Manager</span>
                  <Badge variant="outline">Next</Badge>
                </div>
                <p className="mt-0.5 text-xs text-muted-foreground">Desktop Customs &amp; ERP</p>
              </div>
              <Button
                variant="ghost"
                size="icon"
                className="h-8 w-8 text-muted-foreground hover:text-foreground"
                onClick={() => setMobileNavOpen(false)}
                aria-label="Close navigation menu"
              >
                <X className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
              </Button>
            </div>
            <nav className="flex-1 space-y-2 overflow-y-auto px-3 py-4" aria-label="Mobile navigation">
              {renderNavGroups(false, 'mobile', () => setMobileNavOpen(false))}
            </nav>
            <div className="space-y-2 border-t border-border p-3">
              <div className="flex items-center justify-between gap-2">
                <ThemeModeToggle />
                <Button
                  variant="outline"
                  size="sm"
                  className="h-8 justify-start gap-1.5 px-2.5 text-xs"
                  onClick={() => {
                    setMobileNavOpen(false);
                    setUpdateOpen(true);
                  }}
                >
                  <ArrowUpCircle className="h-4 w-4 shrink-0 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
                  <span>Updates</span>
                </Button>
              </div>
            </div>
          </div>
        </div>
      )}

      <aside
        aria-label="Sidebar"
        data-collapsed={sidebarHidden}
        className={cn(
          'hidden md:flex shrink-0 flex-col border-r border-border bg-card transition-[width] duration-200',
          sidebarHidden ? 'w-16' : 'w-64',
        )}
      >
        <div className={cn('border-b border-border py-4', sidebarHidden ? 'px-2' : 'px-4')}>
          {sidebarHidden ? (
            <div className="flex justify-center">
              <Button
                variant="ghost"
                size="sm"
                className="h-8 w-8 p-0 text-muted-foreground hover:text-foreground"
                onClick={() => toggleSidebar(false)}
                title="Show sidebar"
                aria-label="Show sidebar"
              >
                <PanelLeftOpen className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
              </Button>
            </div>
          ) : (
            <>
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span className="text-base font-bold tracking-tight">Import Manager</span>
                  <Badge variant="outline">Next</Badge>
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-8 w-8 shrink-0 p-0 text-muted-foreground hover:text-foreground"
                  onClick={() => toggleSidebar(true)}
                  title="Hide sidebar"
                  aria-label="Hide sidebar"
                >
                  <PanelLeftClose className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
                </Button>
              </div>
              <p className="mt-1 text-xs text-muted-foreground">Desktop Customs &amp; ERP</p>
            </>
          )}
        </div>

        <nav
          className={cn('flex-1 overflow-y-auto py-4 space-y-2', sidebarHidden ? 'px-2' : 'px-3')}
          aria-label="Primary navigation"
        >
          {renderNavGroups(sidebarHidden, 'desktop')}
        </nav>

        <div className={cn('space-y-2 border-t border-border', sidebarHidden ? 'p-2' : 'p-3')}>
          <div className="flex flex-col items-center gap-2">
            <ThemeModeToggle vertical={sidebarHidden} />
            <Button
              variant="outline"
              size="sm"
              className={sidebarHidden ? 'h-8 w-8 p-0' : 'h-8 w-full justify-center gap-1.5 px-2 text-xs'}
              onClick={() => setUpdateOpen(true)}
              title="Check for updates from GitHub"
              aria-label="Check for updates"
            >
              <ArrowUpCircle className="h-4 w-4 shrink-0 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
              {!sidebarHidden && <span>Updates</span>}
            </Button>
          </div>
          {session &&
            (sidebarHidden ? (
              <div className="flex justify-center">
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-8 w-8 p-0"
                  onClick={() => void logout()}
                  title={`Sign out (${session.username})`}
                  aria-label="Sign out"
                >
                  <LogOut className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
                </Button>
              </div>
            ) : (
              <div className="flex items-center justify-between gap-2 rounded-md bg-muted/50 px-2.5 py-2">
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium">{session.username}</p>
                  <p className="truncate text-xs text-muted-foreground">{session.role}</p>
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-8 w-8 p-0"
                  onClick={() => void logout()}
                  title="Sign out"
                  aria-label="Sign out"
                >
                  <LogOut className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
                </Button>
              </div>
            ))}
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        {setupStatus?.recoveryMode && (
          <StatusBanner
            variant="warning"
            className="rounded-none border-x-0 border-t-0 px-4 sm:px-6 py-2 text-xs"
            title="Emergency Recovery Mode Active (--recovery)"
            description="Use Sign-In Recovery Tools only for local administration recovery."
            action={<Badge variant="warning">Recovery</Badge>}
          />
        )}
        {isSwitching && tallyPushWaiting && (
          <StatusBanner
            variant="warning"
            className="rounded-none border-x-0 border-t-0 px-4 sm:px-6 py-2 text-xs"
            title="Waiting for Tally push to finish"
            description="A live Tally voucher push is completing before switching company databases."
          />
        )}

        {/* Desktop & Tablet Quick Header & Command Trigger */}
        <header className="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border bg-card/60 px-3 sm:px-4 backdrop-blur-xs">
          <div className="flex min-w-0 items-center gap-2 sm:gap-3">
            <Button
              variant="ghost"
              size="icon"
              className="md:hidden h-8 w-8 shrink-0 text-muted-foreground hover:text-foreground"
              onClick={() => setMobileNavOpen(true)}
              aria-label="Open navigation menu"
            >
              <Menu className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </Button>
            <CompanySwitcher />
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setCommandPaletteOpen(true)}
              aria-label="Open command palette"
              className="h-8 gap-2 bg-background/80 px-2.5 sm:px-3 text-xs font-normal text-muted-foreground hover:text-foreground"
            >
              <Search className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
              <span className="hidden sm:inline">Search commands, shipments, parts...</span>
              <span className="sm:hidden">Search...</span>
              <kbd className="hidden sm:inline-flex h-4 items-center rounded border border-border bg-muted px-1.5 font-mono text-[10px]">
                Ctrl+K
              </kbd>
            </Button>
          </div>

          <div className="flex items-center gap-1 sm:gap-1.5">
            {canReadData && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 border-primary/30 bg-primary/5 px-2.5 text-xs font-medium text-primary hover:bg-primary/10"
                onClick={() => setCopilotOpen(true)}
                title="Ask Import Manager AI Copilot (Ctrl+Shift+K)"
                aria-label="Ask AI Copilot"
              >
                <Bot className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                <span className="hidden sm:inline">Ask AI</span>
              </Button>
            )}
            <NotificationCenter />
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 text-muted-foreground hover:text-foreground"
              onClick={() => setShortcutsOpen(true)}
              title="Keyboard Shortcuts (?)"
              aria-label="Keyboard Shortcuts"
            >
              <HelpCircle className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </Button>
          </div>
        </header>

        <main className="@container flex-1 overflow-y-auto [scrollbar-gutter:stable] p-4 sm:p-6">
          <React.Suspense
            fallback={<LoadingState label="Loading workspace module..." />}
          >
            <Outlet />
          </React.Suspense>
        </main>

        <AppStatusBar
          onOpenCommandPalette={() => setCommandPaletteOpen(true)}
          onOpenShortcuts={() => setShortcutsOpen(true)}
        />
      </div>

      <CommandPaletteDialog
        open={commandPaletteOpen}
        onOpenChange={setCommandPaletteOpen}
        onOpenShortcuts={() => setShortcutsOpen(true)}
        onOpenUpdates={() => setUpdateOpen(true)}
      />
      <KeyboardShortcutsDialog open={shortcutsOpen} onOpenChange={setShortcutsOpen} />
      <DocumentPreviewDialog
        open={Boolean(previewDoc)}
        onOpenChange={(open) => !open && setPreviewDoc(null)}
        document={previewDoc}
      />
      <UpdateDialog open={updateOpen} onOpenChange={setUpdateOpen} />
      <CopilotDrawer
        open={copilotOpen}
        onOpenChange={setCopilotOpen}
        launchRequest={copilotLaunchRequest}
        onLaunchRequestHandled={() => setCopilotLaunchRequest(null)}
      />
    </div>
  );
}
