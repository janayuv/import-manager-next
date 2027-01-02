import * as React from 'react';
import { NavLink, useLocation } from 'react-router-dom';
import { ChevronDown } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import {
  isNavItemActive,
  NAV_GROUPS,
  PINNED_NAV_ITEMS,
  TOP_MENU_ENTRIES,
  type NavGroup,
  type NavItem,
} from '@/components/layout/nav-config';
import { cn } from '@/lib/utils';

interface TopMenuBarProps {
  hasPermission: (permission: string) => boolean;
  gmailPendingCount: number;
  insuranceOverdueCount: number;
}

interface ResolvedSection {
  group: NavGroup;
  items: NavItem[];
}

export function TopMenuBar({
  hasPermission,
  gmailPendingCount,
  insuranceOverdueCount,
}: TopMenuBarProps) {
  const location = useLocation();
  const navRef = React.useRef<HTMLElement>(null);
  const triggerRefs = React.useRef<Record<string, HTMLButtonElement | null>>({});
  const panelRefs = React.useRef<Record<string, HTMLDivElement | null>>({});
  const [openMenuId, setOpenMenuId] = React.useState<string | null>(null);

  React.useEffect(() => {
    setOpenMenuId(null);
  }, [location.pathname]);

  React.useEffect(() => {
    if (!openMenuId) return;
    const handlePointerDown = (event: MouseEvent) => {
      if (navRef.current && !navRef.current.contains(event.target as Node)) {
        setOpenMenuId(null);
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    return () => document.removeEventListener('mousedown', handlePointerDown);
  }, [openMenuId]);

  const visiblePinned = React.useMemo(
    () => PINNED_NAV_ITEMS.filter((item) => !item.permission || hasPermission(item.permission)),
    [hasPermission],
  );

  const visibleEntries = React.useMemo(() => {
    return TOP_MENU_ENTRIES.map((entry) => {
      const sections: ResolvedSection[] = [];
      for (const groupId of entry.groupIds) {
        const group = NAV_GROUPS.find((g) => g.id === groupId);
        if (!group) continue;
        const items = group.items.filter(
          (item) => !item.permission || hasPermission(item.permission),
        );
        if (items.length > 0) {
          sections.push({ group, items });
        }
      }
      return { entry, sections };
    }).filter((resolved) => resolved.sections.length > 0);
  }, [hasPermission]);

  const focusPanelLink = React.useCallback((menuId: string, index: number) => {
    requestAnimationFrame(() => {
      const panel = panelRefs.current[menuId];
      if (!panel) return;
      const links = Array.from(panel.querySelectorAll<HTMLAnchorElement>('a[href]'));
      if (links.length === 0) return;
      const clamped = ((index % links.length) + links.length) % links.length;
      links[clamped]?.focus();
    });
  }, []);

  const handleTriggerKeyDown = (
    e: React.KeyboardEvent<HTMLButtonElement>,
    entryId: string,
    entryIndex: number,
  ) => {
    if (e.key === 'Escape') {
      if (openMenuId) {
        e.preventDefault();
        setOpenMenuId(null);
      }
      return;
    }

    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault();
      const delta = e.key === 'ArrowRight' ? 1 : -1;
      const nextIndex = (entryIndex + delta + visibleEntries.length) % visibleEntries.length;
      const nextEntry = visibleEntries[nextIndex];
      if (!nextEntry) return;
      triggerRefs.current[nextEntry.entry.id]?.focus();
      if (openMenuId !== null) {
        setOpenMenuId(nextEntry.entry.id);
      }
      return;
    }

    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setOpenMenuId(entryId);
      focusPanelLink(entryId, 0);
    }
  };

  const handlePanelKeyDown = (
    e: React.KeyboardEvent<HTMLDivElement>,
    entryId: string,
    entryIndex: number,
  ) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      setOpenMenuId(null);
      triggerRefs.current[entryId]?.focus();
      return;
    }

    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      e.preventDefault();
      const delta = e.key === 'ArrowRight' ? 1 : -1;
      const nextIndex = (entryIndex + delta + visibleEntries.length) % visibleEntries.length;
      const nextEntry = visibleEntries[nextIndex];
      if (!nextEntry) return;
      setOpenMenuId(nextEntry.entry.id);
      triggerRefs.current[nextEntry.entry.id]?.focus();
      return;
    }

    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const panel = panelRefs.current[entryId];
      if (!panel) return;
      const links = Array.from(panel.querySelectorAll<HTMLAnchorElement>('a[href]'));
      if (links.length === 0) return;
      const currentIdx = links.indexOf(document.activeElement as HTMLAnchorElement);
      const delta = e.key === 'ArrowDown' ? 1 : -1;
      const nextIdx =
        currentIdx === -1
          ? delta > 0
            ? 0
            : links.length - 1
          : (currentIdx + delta + links.length) % links.length;
      links[nextIdx]?.focus();
    }
  };

  const renderBadge = (item: NavItem) => {
    if (item.badgeKey === 'gmailPending' && gmailPendingCount > 0) {
      return (
        <Badge
          variant="secondary"
          className="ml-auto h-4 min-w-4 justify-center px-1 text-[10px] font-semibold"
          aria-label={`${gmailPendingCount} pending email proposals`}
        >
          {gmailPendingCount}
        </Badge>
      );
    }
    if (item.badgeKey === 'insuranceOverdue' && insuranceOverdueCount > 0) {
      return (
        <Badge
          variant="destructive"
          className="ml-auto h-4 min-w-4 justify-center px-1 text-[10px] font-semibold"
          title={`${insuranceOverdueCount} shipment${insuranceOverdueCount === 1 ? '' : 's'} with overdue Open Cover insurance policy`}
          aria-label={`${insuranceOverdueCount} overdue insurance ${insuranceOverdueCount === 1 ? 'policy' : 'policies'}`}
        >
          {insuranceOverdueCount}
        </Badge>
      );
    }
    return null;
  };

  return (
    <nav
      ref={navRef}
      aria-label="Primary navigation"
      className="hidden md:flex h-9 items-center gap-0.5 border-t border-border/70 bg-card/90 px-3 select-none"
    >
      {visiblePinned.map((item) => {
        const Icon = item.icon;
        const active = isNavItemActive(location.pathname, item.to);
        return (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.to === '/'}
            onClick={() => setOpenMenuId(null)}
            className={cn(
              'relative inline-flex h-8 items-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs font-medium whitespace-nowrap transition-colors',
              active
                ? 'bg-primary/8 font-semibold text-primary'
                : 'text-muted-foreground hover:bg-accent hover:text-accent-foreground',
            )}
          >
            <Icon className="h-3.5 w-3.5 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
            <span>{item.label}</span>
            {active && (
              <span
                aria-hidden="true"
                className="absolute inset-x-2 -bottom-[2px] h-0.5 rounded-full bg-primary"
              />
            )}
          </NavLink>
        );
      })}

      {visibleEntries.map(({ entry, sections }, entryIndex) => {
        const isOpen = openMenuId === entry.id;
        const panelId = `top-menu-panel-${entry.id}`;
        const allItems = sections.flatMap((s) => s.items);
        const hasActiveItem = allItems.some((item) => isNavItemActive(location.pathname, item.to));
        const hasGmailPending =
          gmailPendingCount > 0 && allItems.some((item) => item.badgeKey === 'gmailPending');
        const hasInsuranceOverdue =
          insuranceOverdueCount > 0 &&
          allItems.some((item) => item.badgeKey === 'insuranceOverdue');

        return (
          <div key={entry.id} className="relative">
            <button
              ref={(el) => {
                triggerRefs.current[entry.id] = el;
              }}
              type="button"
              aria-expanded={isOpen}
              aria-haspopup="menu"
              aria-controls={panelId}
              data-active={hasActiveItem ? 'true' : 'false'}
              onClick={() => setOpenMenuId((prev) => (prev === entry.id ? null : entry.id))}
              onMouseEnter={() => {
                if (openMenuId !== null && openMenuId !== entry.id) {
                  setOpenMenuId(entry.id);
                }
              }}
              onKeyDown={(e) => handleTriggerKeyDown(e, entry.id, entryIndex)}
              className={cn(
                'relative inline-flex h-8 items-center gap-1 rounded-md px-2.5 py-1.5 text-xs font-medium whitespace-nowrap transition-colors cursor-pointer',
                hasActiveItem
                  ? 'bg-primary/8 font-semibold text-primary'
                  : isOpen
                    ? 'bg-accent text-accent-foreground'
                    : 'text-muted-foreground hover:bg-accent hover:text-accent-foreground',
              )}
            >
              <span>{entry.label}</span>
              {!isOpen && hasGmailPending && (
                <Badge
                  variant="secondary"
                  className="h-4 min-w-4 justify-center px-1 text-[10px] font-semibold"
                  aria-label={`${gmailPendingCount} pending email proposals`}
                >
                  {gmailPendingCount}
                </Badge>
              )}
              {!isOpen && hasInsuranceOverdue && (
                <Badge
                  variant="destructive"
                  className="h-4 min-w-4 justify-center px-1 text-[10px] font-semibold"
                  title={`${insuranceOverdueCount} shipment${insuranceOverdueCount === 1 ? '' : 's'} with overdue Open Cover insurance policy`}
                  aria-label={`${insuranceOverdueCount} overdue insurance ${insuranceOverdueCount === 1 ? 'policy' : 'policies'}`}
                >
                  {insuranceOverdueCount}
                </Badge>
              )}
              <ChevronDown
                className={cn(
                  'h-3 w-3 shrink-0 opacity-70 transition-transform duration-150',
                  isOpen && 'rotate-180',
                )}
                strokeWidth={ICON_STROKE_WIDTH}
              />
              {hasActiveItem && (
                <span
                  aria-hidden="true"
                  className="absolute inset-x-2 -bottom-[2px] h-0.5 rounded-full bg-primary"
                />
              )}
            </button>

            {isOpen && (
              <div
                ref={(el) => {
                  panelRefs.current[entry.id] = el;
                }}
                id={panelId}
                role="menu"
                aria-label={entry.label}
                onKeyDown={(e) => handlePanelKeyDown(e, entry.id, entryIndex)}
                className={cn(
                  'absolute top-full mt-1 z-50 rounded-md border border-border bg-card text-card-foreground shadow-lg',
                  entry.align === 'right' ? 'right-0' : 'left-0',
                  sections.length === 1 && 'min-w-[230px] p-1.5',
                  sections.length === 2 && 'grid grid-cols-2 gap-3 min-w-[460px] p-3',
                  sections.length >= 3 && 'grid grid-cols-3 gap-3 min-w-[640px] p-3',
                )}
              >
                {sections.length === 1 ? (
                  <div className="space-y-0.5">
                    {sections[0]!.items.map((item) => {
                      const Icon = item.icon;
                      return (
                        <NavLink
                          key={item.to}
                          to={item.to}
                          role="menuitem"
                          onClick={() => setOpenMenuId(null)}
                          className={({ isActive }) =>
                            cn(
                              'flex items-center gap-2 rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors',
                              isActive
                                ? 'bg-primary text-primary-foreground shadow-2xs'
                                : 'text-foreground/85 hover:bg-accent hover:text-accent-foreground',
                            )
                          }
                        >
                          <Icon className="h-3.5 w-3.5 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
                          <span className="truncate">{item.label}</span>
                          {renderBadge(item)}
                        </NavLink>
                      );
                    })}
                  </div>
                ) : (
                  sections.map((section) => (
                    <div key={section.group.id} className="space-y-1">
                      <div className="px-2 py-1 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground border-b border-border/60">
                        {section.group.title}
                      </div>
                      <div className="space-y-0.5">
                        {section.items.map((item) => {
                          const Icon = item.icon;
                          return (
                            <NavLink
                              key={item.to}
                              to={item.to}
                              role="menuitem"
                              onClick={() => setOpenMenuId(null)}
                              className={({ isActive }) =>
                                cn(
                                  'flex items-center gap-2 rounded-md px-2 py-1.5 text-xs font-medium transition-colors',
                                  isActive
                                    ? 'bg-primary text-primary-foreground shadow-2xs'
                                    : 'text-foreground/85 hover:bg-accent hover:text-accent-foreground',
                                )
                              }
                            >
                              <Icon className="h-3.5 w-3.5 shrink-0" strokeWidth={ICON_STROKE_WIDTH} />
                              <span className="truncate">{item.label}</span>
                              {renderBadge(item)}
                            </NavLink>
                          );
                        })}
                      </div>
                    </div>
                  ))
                )}
              </div>
            )}
          </div>
        );
      })}
    </nav>
  );
}
