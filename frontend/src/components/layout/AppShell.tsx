import * as React from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { Events } from '@wailsio/runtime';
import { useActivityHeartbeat } from '@/hooks/useActivityHeartbeat';
import { gmailAgentService } from '@/services/gmail-agent-service';
import { insuranceService } from '@/services/insurance-service';
import { GmailAgentBridge } from '@/components/gmail/GmailAgentBridge';
import {
  ArrowUpCircle,
  Bot,
  ChevronDown,
  ChevronRight,
  HelpCircle,
  LogOut,
  Menu,
  Rows3,
  Search,
  User,
  X,
} from 'lucide-react';
import { ThemeModeToggle } from '@/components/layout/ThemeModeToggle';
import { TopMenuBar } from '@/components/layout/TopMenuBar';
import { AppStatusBar } from '@/components/layout/AppStatusBar';
import {
  isNavItemActive,
  NAV_GROUPS,
  PINNED_NAV_ITEMS,
  type NavItem,
} from '@/components/layout/nav-config';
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

type UiDensity = 'comfortable' | 'compact';

const DENSITY_STORAGE_KEY = 'im_ui_density';
const MOBILE_GROUPS_STORAGE_KEY = 'im_mobile_expanded_groups';

function readInitialDensity(): UiDensity {
  try {
    const stored = window.localStorage.getItem(DENSITY_STORAGE_KEY);
    if (stored === 'compact' || stored === 'comfortable') {
      return stored;
    }
  } catch {
    // Ignore storage errors in restricted WebViews.
  }
  if (typeof window !== 'undefined' && window.innerWidth <= 1440) {
    return 'compact';
  }
  return 'comfortable';
}

function readInitialMobileExpandedGroups(): Record<string, boolean> {
  try {
    const raw = window.localStorage.getItem(MOBILE_GROUPS_STORAGE_KEY);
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

export function AppShell() {
  const location = useLocation();
  const { session, setupStatus, hasPermission, logout } = useAuth();
  const { isSwitching } = useCompany();
  const [tallyPushWaiting, setTallyPushWaiting] = React.useState(false);
  const [density, setDensity] = React.useState<UiDensity>(() => readInitialDensity());
  const [expandedGroups, setExpandedGroups] = React.useState<Record<string, boolean>>(() =>
    readInitialMobileExpandedGroups(),
  );
  const [mobileNavOpen, setMobileNavOpen] = React.useState(false);
  const [accountMenuOpen, setAccountMenuOpen] = React.useState(false);
  const accountMenuRef = React.useRef<HTMLDivElement>(null);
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

  const toggleDensity = React.useCallback((next?: UiDensity) => {
    setDensity((prev) => {
      const resolved = next ?? (prev === 'compact' ? 'comfortable' : 'compact');
      try {
        window.localStorage.setItem(DENSITY_STORAGE_KEY, resolved);
      } catch {
        // Ignore storage errors in restricted WebViews.
      }
      return resolved;
    });
  }, []);

  React.useEffect(() => {
    document.documentElement.setAttribute('data-density', density);
  }, [density]);

  const persistExpandedGroups = React.useCallback((next: Record<string, boolean>) => {
    try {
      window.localStorage.setItem(MOBILE_GROUPS_STORAGE_KEY, JSON.stringify(next));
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
    setAccountMenuOpen(false);
    setMobileNavOpen(false);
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
    if (!accountMenuOpen) return;
    const handlePointerDown = (event: MouseEvent) => {
      if (accountMenuRef.current && !accountMenuRef.current.contains(event.target as Node)) {
        setAccountMenuOpen(false);
      }
    };
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setAccountMenuOpen(false);
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    window.addEventListener('keydown', handleEscape);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      window.removeEventListener('keydown', handleEscape);
    };
  }, [accountMenuOpen]);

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
        toggleDensity();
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
  }, [toggleDensity]);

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

  const renderMobileNavLink = (item: NavItem, onNavigate: () => void) => {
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
            'ui-touch-target flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm font-medium transition-colors',
            isActive
              ? 'bg-primary text-primary-foreground shadow-2xs'
              : 'text-muted-foreground hover:bg-accent hover:text-accent-foreground',
          )
        }
      >
        <Icon className="h-4 w-4 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
        <span className="truncate">{item.label}</span>
        {item.badgeKey === 'gmailPending' && gmailPendingCount > 0 && (
          <Badge
            variant="secondary"
            className="ml-auto h-5 min-w-5 justify-center px-1.5 text-[10px] font-semibold"
            aria-label={`${gmailPendingCount} pending email proposals`}
          >
            {gmailPendingCount}
          </Badge>
        )}
        {item.badgeKey === 'insuranceOverdue' && insuranceOverdueCount > 0 && (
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

  const renderMobileNavGroups = (onNavigate: () => void) => {
    const visiblePinned = PINNED_NAV_ITEMS.filter(
      (item) => !item.permission || hasPermission(item.permission),
    );

    return (
      <>
        {visiblePinned.length > 0 && (
          <div className="space-y-1">
            {visiblePinned.map((item) => renderMobileNavLink(item, onNavigate))}
          </div>
        )}
        {NAV_GROUPS.map((group) => {
          if (group.desktopOnly) return null;
          const visibleItems = group.items.filter(
            (item) => !item.permission || hasPermission(item.permission),
          );
          if (visibleItems.length === 0) return null;

          const isOpen = Boolean(expandedGroups[group.id]);
          const panelId = `nav-group-mobile-${group.id}`;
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
                  {visibleItems.map((item) => renderMobileNavLink(item, onNavigate))}
                </div>
              )}
            </div>
          );
        })}
      </>
    );
  };

  return (
    <div className="flex min-h-screen md:h-screen md:overflow-hidden flex-col bg-background text-foreground">
      <GmailAgentBridge />
      {mobileNavOpen && (
        <div
          className="fixed inset-0 z-50 flex md:hidden"
          role="dialog"
          aria-modal="true"
          aria-label="Mobile navigation"
        >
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
              {renderMobileNavGroups(() => setMobileNavOpen(false))}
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
              {session && (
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
              )}
            </div>
          </div>
        </div>
      )}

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

      {/* Classic Desktop 2-Row Top Menu Header */}
      <header className="relative z-30 shrink-0 border-b border-border bg-card/95 backdrop-blur-xs">
        {/* Row 1: Utility & Workspace Bar */}
        <div className="flex h-10 items-center justify-between gap-2 px-3">
          <div className="flex min-w-0 items-center gap-2">
            <Button
              variant="ghost"
              size="icon"
              className="md:hidden h-7 w-7 shrink-0 text-muted-foreground hover:text-foreground"
              onClick={() => setMobileNavOpen(true)}
              aria-label="Open navigation menu"
            >
              <Menu className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
            </Button>

            <NavLink
              to="/"
              end
              className="hidden sm:inline-flex items-center gap-1.5 shrink-0 text-sm font-bold tracking-tight text-foreground hover:text-primary transition-colors"
            >
              <span>Import Manager</span>
              <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                Next
              </Badge>
            </NavLink>

            <span className="hidden sm:inline h-4 w-px bg-border" aria-hidden="true" />

            <CompanySwitcher />

            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setCommandPaletteOpen(true)}
              aria-label="Open command palette"
              className="h-7 gap-1.5 bg-background/80 px-2 sm:px-2.5 text-xs font-normal text-muted-foreground hover:text-foreground"
            >
              <Search className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
              <span className="hidden lg:inline">Search commands, shipments, parts...</span>
              <span className="hidden sm:inline lg:hidden">Search...</span>
              <kbd className="hidden sm:inline-flex h-4 items-center rounded border border-border bg-muted px-1 font-mono text-[10px]">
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
                className="h-7 gap-1.5 border-primary/30 bg-primary/5 px-2 text-xs font-medium text-primary hover:bg-primary/10"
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
              type="button"
              variant={density === 'compact' ? 'secondary' : 'ghost'}
              size="sm"
              className="hidden md:inline-flex h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
              onClick={() => toggleDensity()}
              aria-label="Toggle compact density"
              aria-pressed={density === 'compact'}
              title={`Display density: ${density === 'compact' ? 'Compact' : 'Comfortable'} (Ctrl+B)`}
            >
              <Rows3 className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
              <span className="hidden xl:inline">
                {density === 'compact' ? 'Compact' : 'Comfortable'}
              </span>
            </Button>

            <div className="hidden sm:block">
              <ThemeModeToggle compact />
            </div>

            {session ? (
              <div ref={accountMenuRef} className="relative">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-7 gap-1.5 px-2 text-xs font-medium"
                  onClick={() => setAccountMenuOpen((prev) => !prev)}
                  aria-label="Account menu"
                  aria-expanded={accountMenuOpen}
                  aria-haspopup="menu"
                >
                  <User className="h-3.5 w-3.5 text-muted-foreground" strokeWidth={ICON_STROKE_WIDTH} />
                  <span className="max-w-[100px] truncate">{session.username}</span>
                  <ChevronDown
                    className={cn(
                      'h-3 w-3 text-muted-foreground transition-transform duration-150',
                      accountMenuOpen && 'rotate-180',
                    )}
                    strokeWidth={ICON_STROKE_WIDTH}
                  />
                </Button>

                {accountMenuOpen && (
                  <div
                    role="menu"
                    aria-label="Account options"
                    className="absolute right-0 top-full mt-1 z-50 w-56 rounded-md border border-border bg-card p-1.5 text-card-foreground shadow-lg"
                  >
                    <div className="border-b border-border/60 px-2.5 py-2 mb-1">
                      <p className="truncate text-xs font-semibold text-foreground">
                        {session.username}
                      </p>
                      <p className="truncate text-[11px] text-muted-foreground capitalize">
                        {session.role}
                      </p>
                    </div>
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setAccountMenuOpen(false);
                        setUpdateOpen(true);
                      }}
                      className="flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-xs font-medium text-foreground/85 hover:bg-accent hover:text-accent-foreground transition-colors cursor-pointer"
                    >
                      <ArrowUpCircle
                        className="h-3.5 w-3.5 shrink-0 text-primary"
                        strokeWidth={ICON_STROKE_WIDTH}
                      />
                      <span>Check for Updates</span>
                    </button>
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setAccountMenuOpen(false);
                        setShortcutsOpen(true);
                      }}
                      className="flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-xs font-medium text-foreground/85 hover:bg-accent hover:text-accent-foreground transition-colors cursor-pointer"
                    >
                      <HelpCircle
                        className="h-3.5 w-3.5 shrink-0 text-muted-foreground"
                        strokeWidth={ICON_STROKE_WIDTH}
                      />
                      <span>Keyboard Shortcuts (?)</span>
                    </button>
                    <div className="my-1 h-px bg-border/60" />
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setAccountMenuOpen(false);
                        void logout();
                      }}
                      className="flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-xs font-medium text-destructive hover:bg-destructive/10 transition-colors cursor-pointer"
                    >
                      <LogOut className="h-3.5 w-3.5 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
                      <span>Sign Out</span>
                    </button>
                  </div>
                )}
              </div>
            ) : (
              <>
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-7 w-7 text-muted-foreground hover:text-foreground"
                  onClick={() => setUpdateOpen(true)}
                  title="Check for updates from GitHub"
                  aria-label="Check for updates"
                >
                  <ArrowUpCircle className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  className="h-7 w-7 text-muted-foreground hover:text-foreground"
                  onClick={() => setShortcutsOpen(true)}
                  title="Keyboard Shortcuts (?)"
                  aria-label="Keyboard Shortcuts"
                >
                  <HelpCircle className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
                </Button>
              </>
            )}
          </div>
        </div>

        {/* Row 2: Desktop Module Menu Bar */}
        <TopMenuBar
          hasPermission={hasPermission}
          gmailPendingCount={gmailPendingCount}
          insuranceOverdueCount={insuranceOverdueCount}
        />
      </header>

      <main className="@container flex-1 overflow-y-auto [scrollbar-gutter:stable] px-3 py-3 sm:px-4 sm:py-3.5">
        <React.Suspense fallback={<LoadingState label="Loading workspace module..." />}>
          <Outlet />
        </React.Suspense>
      </main>

      <AppStatusBar
        onOpenCommandPalette={() => setCommandPaletteOpen(true)}
        onOpenShortcuts={() => setShortcutsOpen(true)}
      />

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
