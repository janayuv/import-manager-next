import * as React from 'react';
import { useNavigate } from 'react-router-dom';
import {
  AlertCircle,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  Award,
  Bell,
  BellOff,
  Check,
  CheckCheck,
  CheckCircle2,
  Copy,
  Database,
  FileCheck2,
  Inbox,
  Info,
  Mail,
  RefreshCw,
  Send,
  ShieldAlert,
  Ship,
  SlidersHorizontal,
  Trash2,
  Volume2,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { useOptionalNotifications } from '@/contexts/NotificationContext';
import { playNotificationChime } from '@/lib/notification-sound';
import {
  formatRelativeNotificationTime,
  getCategoryLabel,
  NOTIFICATION_CATEGORIES,
  VALID_TOAST_POSITIONS,
  type ActivityNotification,
  type ToastPosition,
} from '@/lib/notifications';
import { cn } from '@/lib/utils';
import type { NotificationFeedItem } from '@/services/dashboard-settings-service';

type MainTab = 'alerts' | 'activity';
type AlertFilter = 'all' | 'unread' | 'critical' | 'warning';
type ActivityFilter = 'all' | 'error' | 'warning' | 'success';

function getCategoryIcon(category: string) {
  switch (category) {
    case 'shipments':
      return Ship;
    case 'insurance':
      return ShieldAlert;
    case 'tally':
      return Send;
    case 'gmail':
      return Mail;
    case 'rodtep':
      return Award;
    case 'customs':
      return FileCheck2;
    case 'backup':
      return Database;
    case 'operations':
    default:
      return AlertTriangle;
  }
}

function getSeverityBadgeClass(severity: string): string {
  switch (severity) {
    case 'critical':
    case 'error':
      return 'bg-destructive-subtle text-destructive';
    case 'warning':
      return 'bg-warning-subtle text-warning';
    case 'success':
      return 'bg-success-subtle text-success';
    default:
      return 'bg-info-subtle text-info';
  }
}

function getActivityIcon(type: ActivityNotification['type']) {
  switch (type) {
    case 'error':
      return AlertCircle;
    case 'warning':
      return AlertTriangle;
    case 'success':
      return CheckCircle2;
    default:
      return Info;
  }
}

export function NotificationCenter() {
  const ctx = useOptionalNotifications();
  const navigate = useNavigate();
  const [tab, setTab] = React.useState<MainTab>('alerts');
  const [showQuickSettings, setShowQuickSettings] = React.useState(false);
  const [alertFilter, setAlertFilter] = React.useState<AlertFilter>('all');
  const [activityFilter, setActivityFilter] = React.useState<ActivityFilter>('all');
  const [ackingId, setAckingId] = React.useState<string | null>(null);
  const [copiedId, setCopiedId] = React.useState<string | null>(null);

  if (!ctx) {
    return (
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="relative h-8 w-8 text-muted-foreground"
        aria-label="Notifications"
        title="Notifications"
        disabled
      >
        <Bell className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
      </Button>
    );
  }

  const {
    open,
    setOpen,
    loadingFeed,
    feed,
    visibleAlerts,
    readFingerprints,
    activity,
    preferences,
    criticalUnreadCount,
    totalUnreadCount,
    refreshFeed,
    markAlertRead,
    acknowledgeOperationalAlert,
    markActivityRead,
    markAllRead,
    clearActivity,
    updatePreferences,
    toggleQuietMode,
    toggleMutedCategory,
  } = ctx;

  const filteredAlerts = visibleAlerts.filter((item) => {
    const isUnread = !readFingerprints[item.fingerprint];
    if (alertFilter === 'unread') return isUnread;
    if (alertFilter === 'critical') return item.severity === 'critical';
    if (alertFilter === 'warning') return item.severity === 'warning';
    return true;
  });

  const filteredActivity = activity.filter((entry) => {
    if (activityFilter === 'all') return true;
    return entry.type === activityFilter;
  });

  const handleAlertClick = (item: NotificationFeedItem) => {
    markAlertRead(item);
    setOpen(false);
    if (item.navigationTarget) {
      navigate(item.navigationTarget);
    }
  };

  const handleAcknowledge = async (e: React.MouseEvent, item: NotificationFeedItem) => {
    e.stopPropagation();
    if (!item.alertId || ackingId === item.alertId) return;
    setAckingId(item.alertId);
    try {
      await acknowledgeOperationalAlert(item);
    } finally {
      setAckingId(null);
    }
  };

  const handleCopyError = async (e: React.MouseEvent, entry: ActivityNotification) => {
    e.stopPropagation();
    const text = entry.description ? `${entry.title}\n${entry.description}` : entry.title;
    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        await navigator.clipboard.writeText(text);
        setCopiedId(entry.id);
        setTimeout(() => {
          setCopiedId((cur) => (cur === entry.id ? null : cur));
        }, 2000);
      }
    } catch {
      // Ignore clipboard failures in restricted environments.
    }
  };

  const badgeLabel = totalUnreadCount > 99 ? '99+' : String(totalUnreadCount);
  const triggerAria =
    totalUnreadCount > 0
      ? `Notifications (${totalUnreadCount} unread)`
      : preferences.quietMode
        ? 'Notifications (Quiet Mode)'
        : 'Notifications';

  return (
    <Popover
      open={open}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen);
        if (!nextOpen) setShowQuickSettings(false);
      }}
    >
      <PopoverTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={triggerAria}
          title={
            preferences.quietMode
              ? 'Notifications (Quiet Mode active · Alt+Shift+N)'
              : 'Notifications & Alerts (Alt+Shift+N)'
          }
          className={cn(
            'relative h-8 w-8 text-muted-foreground hover:text-foreground',
            preferences.quietMode && 'text-warning',
          )}
        >
          {preferences.quietMode ? (
            <BellOff className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
          ) : (
            <Bell className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
          )}
          {totalUnreadCount > 0 && (
            <span
              className={cn(
                'absolute -right-0.5 -top-0.5 flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] font-bold leading-none shadow-2xs',
                criticalUnreadCount > 0
                  ? 'bg-destructive text-destructive-foreground'
                  : 'bg-primary text-primary-foreground',
              )}
            >
              {criticalUnreadCount > 0 && (
                <span
                  aria-hidden="true"
                  className="absolute inset-0 animate-ping rounded-full bg-destructive opacity-45"
                />
              )}
              <span className="relative">{badgeLabel}</span>
            </span>
          )}
        </Button>
      </PopoverTrigger>

      <PopoverContent
        align="end"
        sideOffset={8}
        className="w-[400px] sm:w-[440px] max-w-[calc(100vw-1.5rem)] overflow-hidden p-0 shadow-xl"
      >
        {/* Header Bar */}
        <div className="flex items-center justify-between border-b border-border bg-card px-3.5 py-2.5">
          <div className="flex items-center gap-2">
            <span className="text-sm font-semibold text-foreground">Notifications</span>
            {totalUnreadCount > 0 && (
              <Badge
                variant={criticalUnreadCount > 0 ? 'destructive' : 'secondary'}
                className="h-5 px-1.5 text-[10px]"
              >
                {totalUnreadCount} unread
              </Badge>
            )}
            {preferences.quietMode && (
              <Badge variant="warning" className="h-5 px-1.5 text-[10px]">
                Quiet
              </Badge>
            )}
          </div>

          <div className="flex items-center gap-1">
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className={cn('h-7 w-7', preferences.quietMode && 'bg-warning-subtle text-warning')}
              onClick={() => void toggleQuietMode()}
              title={preferences.quietMode ? 'Disable Quiet Mode' : 'Enable Quiet Mode'}
              aria-label={preferences.quietMode ? 'Disable Quiet Mode' : 'Enable Quiet Mode'}
            >
              {preferences.quietMode ? (
                <BellOff className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
              ) : (
                <Bell className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
              )}
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={() => void refreshFeed()}
              disabled={loadingFeed}
              title="Refresh live ERP alerts"
              aria-label="Refresh live ERP alerts"
            >
              <RefreshCw
                className={cn('h-3.5 w-3.5', loadingFeed && 'animate-spin')}
                strokeWidth={ICON_STROKE_WIDTH}
              />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={markAllRead}
              disabled={totalUnreadCount === 0}
              title="Mark all as read"
              aria-label="Mark all as read"
            >
              <CheckCheck className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className={cn('h-7 w-7', showQuickSettings && 'bg-accent text-accent-foreground')}
              onClick={() => setShowQuickSettings((prev) => !prev)}
              title="Quick notification settings"
              aria-label="Quick notification settings"
            >
              <SlidersHorizontal className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
            </Button>
          </div>
        </div>

        {showQuickSettings ? (
          <div className="max-h-[420px] space-y-3.5 overflow-y-auto p-3.5 text-xs">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-foreground">Quick Notification Settings</span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 gap-1 px-2 text-xs"
                onClick={() => setShowQuickSettings(false)}
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                Back
              </Button>
            </div>

            <div className="space-y-2.5 rounded-lg border border-border bg-surface-elevated/40 p-3">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <div className="font-medium text-foreground">Quiet Mode (Do Not Disturb)</div>
                  <div className="text-[11px] text-muted-foreground">
                    Suppresses routine info/success popups; errors still appear
                  </div>
                </div>
                <Switch
                  aria-label="Quick Quiet Mode"
                  checked={preferences.quietMode}
                  onCheckedChange={(checked) => void updatePreferences({ quietMode: checked })}
                />
              </div>

              <div className="flex items-center justify-between gap-2">
                <div>
                  <div className="font-medium text-foreground">Alert Sound Chime</div>
                  <div className="text-[11px] text-muted-foreground">
                    Play soft chime on errors and new critical alerts
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    className="h-6 px-2 text-[11px]"
                    onClick={() => playNotificationChime('test', { bypassThrottle: true })}
                  >
                    <Volume2 className="mr-1 h-3 w-3" />
                    Test
                  </Button>
                  <Switch
                    aria-label="Quick Sound Chime"
                    checked={preferences.soundEnabled}
                    onCheckedChange={(checked) => void updatePreferences({ soundEnabled: checked })}
                  />
                </div>
              </div>

              <div className="flex items-center justify-between gap-2">
                <div className="font-medium text-foreground">Toast Position</div>
                <Select
                  value={preferences.position}
                  onValueChange={(v) => void updatePreferences({ position: v as ToastPosition })}
                >
                  <SelectTrigger aria-label="Quick Toast Position" className="h-7 w-36 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {VALID_TOAST_POSITIONS.map((pos) => (
                      <SelectItem key={pos.value} value={pos.value}>
                        {pos.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <div className="flex items-center justify-between gap-2">
                <div className="font-medium text-foreground">Toast Progress Bar</div>
                <Switch
                  aria-label="Quick Progress Bar"
                  checked={preferences.showProgressBar}
                  onCheckedChange={(checked) =>
                    void updatePreferences({ showProgressBar: checked })
                  }
                />
              </div>

              <div className="flex items-center justify-between gap-2">
                <div className="font-medium text-foreground">Compact Density</div>
                <Switch
                  aria-label="Quick Compact Density"
                  checked={preferences.compactMode}
                  onCheckedChange={(checked) => void updatePreferences({ compactMode: checked })}
                />
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="font-medium text-foreground">Visible Alert Categories</div>
              <div className="flex flex-wrap gap-1.5">
                {NOTIFICATION_CATEGORIES.map((cat) => {
                  const muted = preferences.mutedCategories.includes(cat.id);
                  return (
                    <button
                      key={cat.id}
                      type="button"
                      aria-pressed={!muted}
                      onClick={() => void toggleMutedCategory(cat.id)}
                      className={cn(
                        'cursor-pointer rounded-full border px-2.5 py-1 text-[11px] font-medium transition-colors',
                        muted
                          ? 'border-border bg-muted/40 text-muted-foreground line-through'
                          : 'border-primary/30 bg-primary/10 text-primary hover:bg-primary/15',
                      )}
                    >
                      {cat.label}
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        ) : (
          <>
            {/* Segmented Tabs */}
            <div className="grid grid-cols-2 border-b border-border bg-muted/30 p-1">
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'alerts'}
                onClick={() => setTab('alerts')}
                className={cn(
                  'cursor-pointer rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                  tab === 'alerts'
                    ? 'bg-card text-foreground shadow-2xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                Action Alerts ({visibleAlerts.length})
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'activity'}
                onClick={() => setTab('activity')}
                className={cn(
                  'cursor-pointer rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                  tab === 'activity'
                    ? 'bg-card text-foreground shadow-2xs'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                Activity ({activity.length})
              </button>
            </div>

            {/* Filter Chips */}
            <div className="flex items-center justify-between gap-2 border-b border-border/70 bg-card px-3 py-2">
              {tab === 'alerts' ? (
                <div className="flex flex-wrap items-center gap-1">
                  {(
                    [
                      { id: 'all', label: 'All' },
                      { id: 'unread', label: 'Unread' },
                      { id: 'critical', label: 'Critical' },
                      { id: 'warning', label: 'Warnings' },
                    ] as const
                  ).map((chip) => (
                    <button
                      key={chip.id}
                      type="button"
                      onClick={() => setAlertFilter(chip.id)}
                      className={cn(
                        'cursor-pointer rounded-full px-2.5 py-0.5 text-[11px] font-medium transition-colors',
                        alertFilter === chip.id
                          ? 'bg-primary text-primary-foreground'
                          : 'bg-muted/60 text-muted-foreground hover:text-foreground',
                      )}
                    >
                      {chip.label}
                    </button>
                  ))}
                </div>
              ) : (
                <>
                  <div className="flex flex-wrap items-center gap-1">
                    {(
                      [
                        { id: 'all', label: 'All' },
                        { id: 'error', label: 'Errors' },
                        { id: 'warning', label: 'Warnings' },
                        { id: 'success', label: 'Success' },
                      ] as const
                    ).map((chip) => (
                      <button
                        key={chip.id}
                        type="button"
                        onClick={() => setActivityFilter(chip.id)}
                        className={cn(
                          'cursor-pointer rounded-full px-2.5 py-0.5 text-[11px] font-medium transition-colors',
                          activityFilter === chip.id
                            ? 'bg-primary text-primary-foreground'
                            : 'bg-muted/60 text-muted-foreground hover:text-foreground',
                        )}
                      >
                        {chip.label}
                      </button>
                    ))}
                  </div>
                  {activity.length > 0 && (
                    <button
                      type="button"
                      onClick={clearActivity}
                      className="inline-flex cursor-pointer items-center gap-1 text-[11px] text-muted-foreground hover:text-destructive"
                      title="Clear activity history"
                    >
                      <Trash2 className="h-3 w-3" />
                      Clear
                    </button>
                  )}
                </>
              )}
            </div>

            {/* Scrollable Body */}
            <div className="max-h-[400px] divide-y divide-border/60 overflow-y-auto">
              {tab === 'alerts' ? (
                filteredAlerts.length === 0 ? (
                  <div className="flex flex-col items-center justify-center gap-2 px-6 py-10 text-center">
                    <div className="flex h-10 w-10 items-center justify-center rounded-full bg-success-subtle text-success">
                      <CheckCircle2 className="h-5 w-5" strokeWidth={ICON_STROKE_WIDTH} />
                    </div>
                    <p className="text-xs font-semibold text-foreground">
                      {visibleAlerts.length === 0
                        ? 'All operational alerts clear'
                        : 'No alerts match this filter'}
                    </p>
                    <p className="max-w-xs text-[11px] text-muted-foreground">
                      {visibleAlerts.length === 0
                        ? 'Shipments, Tally pushes, RoDTEP scrips, and backups look healthy.'
                        : 'Try switching back to All to inspect other notifications.'}
                    </p>
                  </div>
                ) : (
                  filteredAlerts.map((item) => {
                    const Icon = getCategoryIcon(item.category);
                    const isUnread = !readFingerprints[item.fingerprint];
                    const isAcking = Boolean(item.alertId && ackingId === item.alertId);
                    return (
                      <div
                        key={item.id}
                        role="button"
                        tabIndex={0}
                        onClick={() => handleAlertClick(item)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter' || e.key === ' ') {
                            e.preventDefault();
                            handleAlertClick(item);
                          }
                        }}
                        className={cn(
                          'group flex cursor-pointer items-start gap-3 px-3.5 py-3 text-left transition-colors hover:bg-accent/60',
                          !isUnread && 'opacity-70',
                        )}
                      >
                        <div className="relative mt-0.5 shrink-0">
                          <div
                            className={cn(
                              'flex h-8 w-8 items-center justify-center rounded-lg',
                              getSeverityBadgeClass(item.severity),
                            )}
                          >
                            <Icon className="h-4 w-4" strokeWidth={ICON_STROKE_WIDTH} />
                          </div>
                          {isUnread && (
                            <span
                              aria-label="Unread alert"
                              className="absolute -left-1 -top-1 h-2.5 w-2.5 rounded-full border-2 border-card bg-primary"
                            />
                          )}
                        </div>

                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex items-center justify-between gap-2">
                            <span className="truncate text-xs font-semibold text-foreground">
                              {item.title}
                            </span>
                            <Badge
                              variant={
                                item.severity === 'critical'
                                  ? 'destructive'
                                  : item.severity === 'warning'
                                    ? 'warning'
                                    : 'info'
                              }
                              className="h-4 shrink-0 px-1.5 text-[10px] tabular-nums"
                            >
                              {item.count}
                            </Badge>
                          </div>

                          <p className="line-clamp-2 text-[11px] leading-relaxed text-muted-foreground">
                            {item.subtitle}
                          </p>

                          <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                            <span className="text-[10px] font-medium text-muted-foreground">
                              {getCategoryLabel(item.category)}
                            </span>

                            <div className="flex items-center gap-1.5">
                              {isUnread && (
                                <button
                                  type="button"
                                  onClick={(e) => {
                                    e.stopPropagation();
                                    markAlertRead(item);
                                  }}
                                  className="inline-flex cursor-pointer items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground"
                                  title="Mark alert as read"
                                >
                                  <Check className="h-3 w-3" />
                                  Read
                                </button>
                              )}
                              {item.acknowledgeable && item.alertId && (
                                <button
                                  type="button"
                                  disabled={isAcking}
                                  onClick={(e) => void handleAcknowledge(e, item)}
                                  className="inline-flex cursor-pointer items-center gap-1 rounded border border-border bg-card px-1.5 py-0.5 text-[10px] font-medium text-foreground hover:bg-accent disabled:opacity-50"
                                >
                                  {isAcking ? 'Acking...' : 'Acknowledge'}
                                </button>
                              )}
                              <ArrowRight className="h-3 w-3 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
                            </div>
                          </div>
                        </div>
                      </div>
                    );
                  })
                )
              ) : filteredActivity.length === 0 ? (
                <div className="flex flex-col items-center justify-center gap-2 px-6 py-10 text-center">
                  <div className="flex h-10 w-10 items-center justify-center rounded-full bg-muted text-muted-foreground">
                    <Inbox className="h-5 w-5" strokeWidth={ICON_STROKE_WIDTH} />
                  </div>
                  <p className="text-xs font-semibold text-foreground">
                    {activity.length === 0 ? 'No recent toast activity' : 'No activity matches filter'}
                  </p>
                  <p className="max-w-xs text-[11px] text-muted-foreground">
                    Save confirmations, warnings, and error messages from this session appear here automatically.
                  </p>
                </div>
              ) : (
                filteredActivity.map((entry) => {
                  const Icon = getActivityIcon(entry.type);
                  return (
                    <div
                      key={entry.id}
                      onClick={() => markActivityRead(entry.id)}
                      className={cn(
                        'flex items-start gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-accent/40',
                        entry.read && 'opacity-80',
                      )}
                    >
                      <div className="relative mt-0.5 shrink-0">
                        <div
                          className={cn(
                            'flex h-7 w-7 items-center justify-center rounded-md',
                            getSeverityBadgeClass(entry.type),
                          )}
                        >
                          <Icon className="h-3.5 w-3.5" strokeWidth={ICON_STROKE_WIDTH} />
                        </div>
                        {!entry.read && (
                          <span className="absolute -left-1 -top-1 h-2 w-2 rounded-full bg-primary" />
                        )}
                      </div>

                      <div className="min-w-0 flex-1 space-y-0.5">
                        <div className="flex items-start justify-between gap-2">
                          <span className="text-xs font-medium text-foreground break-words">
                            {entry.title}
                          </span>
                          <span className="shrink-0 text-[10px] text-muted-foreground whitespace-nowrap">
                            {formatRelativeNotificationTime(entry.createdAt)}
                          </span>
                        </div>
                        {entry.description && (
                          <p className="text-[11px] leading-relaxed text-muted-foreground break-words">
                            {entry.description}
                          </p>
                        )}
                        <div className="flex items-center justify-between gap-2 pt-0.5">
                          <span className="rounded bg-muted/70 px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
                            {entry.routeLabel}
                          </span>
                          {entry.type === 'error' && (
                            <button
                              type="button"
                              onClick={(e) => void handleCopyError(e, entry)}
                              className="inline-flex cursor-pointer items-center gap-1 rounded px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground"
                            >
                              {copiedId === entry.id ? (
                                <>
                                  <Check className="h-3 w-3 text-success" />
                                  Copied
                                </>
                              ) : (
                                <>
                                  <Copy className="h-3 w-3" />
                                  Copy
                                </>
                              )}
                            </button>
                          )}
                        </div>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </>
        )}

        {/* Footer Bar */}
        <div className="flex items-center justify-between border-t border-border bg-muted/30 px-3.5 py-2 text-[11px] text-muted-foreground">
          <div className="flex items-center gap-2">
            <span>
              {feed.generatedAt
                ? `Updated ${formatRelativeNotificationTime(feed.generatedAt)}`
                : 'Live alerts'}
            </span>
            {preferences.mutedCategories.length > 0 && (
              <button
                type="button"
                onClick={() => setShowQuickSettings(true)}
                className="cursor-pointer rounded bg-muted px-1.5 py-0.5 text-[10px] font-medium text-foreground hover:bg-accent"
              >
                {preferences.mutedCategories.length} muted
              </button>
            )}
          </div>
          <button
            type="button"
            onClick={() => {
              setOpen(false);
              navigate('/settings');
            }}
            className="inline-flex cursor-pointer items-center gap-1 font-medium text-primary hover:underline"
          >
            Settings
            <ArrowRight className="h-3 w-3" />
          </button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
