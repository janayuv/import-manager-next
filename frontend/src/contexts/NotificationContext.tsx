import * as React from 'react';
import { Events } from '@wailsio/runtime';
import * as sonner from 'sonner';
import { toast } from 'sonner';
import { useOptionalAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { useOptionalTheme } from '@/contexts/ThemeContext';
import { emitAppAction, subscribeAppActions } from '@/lib/app-events';
import { playNotificationChime } from '@/lib/notification-sound';
import {
  DEFAULT_NOTIFICATION_PREFERENCES,
  extractToastText,
  normalizeActivityToastType,
  normalizeNotificationPreferences,
  NOTIFICATION_PREVIEW_TOAST_ID,
  resolveRouteLabel,
  type ActivityNotification,
} from '@/lib/notifications';
import { registerSessionCleanupCallback } from '@/lib/session-cleanup';
import {
  dashboardService,
  settingsService,
  type NotificationFeed,
  type NotificationFeedItem,
  type NotificationPreferences,
} from '@/services/dashboard-settings-service';
import { workflowService } from '@/services/workflow-service';

const MAX_ACTIVITY_ITEMS = 60;
const DEDUPE_WINDOW_MS = 1500;
const FOCUS_REFRESH_THROTTLE_MS = 30_000;
const POLL_REFRESH_INTERVAL_MS = 90_000;

const ACTIVITY_STORAGE_BASE = 'im_notif_activity_v1';
const SEEN_STORAGE_BASE = 'im_notif_seen_v1';
const PREFS_STORAGE_BASE = 'im_notif_prefs_v1';

const EMPTY_FEED: NotificationFeed = {
  generatedAt: '',
  criticalCount: 0,
  totalCount: 0,
  items: [],
};

const HAS_USE_SONNER =
  Object.keys(sonner).includes('useSonner') &&
  typeof (sonner as Record<string, unknown>).useSonner === 'function';

function useSafeSonnerToasts(): sonner.ToastT[] {
  if (HAS_USE_SONNER) {
    return sonner.useSonner().toasts ?? [];
  }
  return [];
}

function getCurrentRoutePath(): string {
  if (typeof window === 'undefined') return '/';
  const hash = window.location.hash;
  if (hash && hash.startsWith('#')) {
    return hash.slice(1) || '/';
  }
  return window.location.pathname || '/';
}

function readJsonStorage<T>(key: string | null, fallback: T): T {
  if (!key || typeof window === 'undefined') return fallback;
  try {
    const raw = window.localStorage.getItem(key);
    if (!raw) return fallback;
    return JSON.parse(raw) as T;
  } catch {
    return fallback;
  }
}

function writeJsonStorage(key: string | null, value: unknown): void {
  if (!key || typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Ignore storage quota errors in restricted WebViews.
  }
}

function removeStorageKey(key: string | null): void {
  if (!key || typeof window === 'undefined') return;
  try {
    window.localStorage.removeItem(key);
  } catch {
    // Ignore storage errors.
  }
}

export interface NotificationContextValue {
  open: boolean;
  setOpen: (open: boolean) => void;
  loadingFeed: boolean;
  feed: NotificationFeed;
  visibleAlerts: NotificationFeedItem[];
  readFingerprints: Record<string, true>;
  activity: ActivityNotification[];
  preferences: NotificationPreferences;
  unreadAlertCount: number;
  criticalUnreadCount: number;
  unreadActivityAlertCount: number;
  totalUnreadCount: number;
  refreshFeed: () => Promise<void>;
  markAlertRead: (item: NotificationFeedItem) => void;
  acknowledgeOperationalAlert: (item: NotificationFeedItem) => Promise<void>;
  markActivityRead: (id: string) => void;
  markAllRead: () => void;
  clearActivity: () => void;
  updatePreferences: (patch: Partial<NotificationPreferences>) => Promise<void>;
  toggleQuietMode: () => Promise<void>;
  toggleMutedCategory: (category: string) => Promise<void>;
}

const NotificationContext = React.createContext<NotificationContextValue | null>(null);

export function NotificationProvider({ children }: { children: React.ReactNode }) {
  const auth = useOptionalAuth();
  const themeCtx = useOptionalTheme();
  const company = useCompany();

  const session = auth?.session ?? null;
  const userId = session?.userId?.trim() || '';
  const companyId = company?.currentCompany?.id?.trim() || 'default';
  const canReadData = Boolean(session && auth?.hasPermission('data.read'));
  const canWrite = Boolean(session && auth?.hasPermission('data.write'));

  const activityKey = userId ? `${ACTIVITY_STORAGE_BASE}:${userId}:${companyId}` : null;
  const seenKey = userId ? `${SEEN_STORAGE_BASE}:${userId}:${companyId}` : null;
  const prefsKey = userId ? `${PREFS_STORAGE_BASE}:${userId}` : null;

  const [open, setOpen] = React.useState(false);
  const [loadingFeed, setLoadingFeed] = React.useState(false);
  const [feed, setFeed] = React.useState<NotificationFeed>(EMPTY_FEED);
  const [activity, setActivity] = React.useState<ActivityNotification[]>(() =>
    readJsonStorage<ActivityNotification[]>(activityKey, []),
  );
  const [readFingerprints, setReadFingerprints] = React.useState<Record<string, true>>(() =>
    readJsonStorage<Record<string, true>>(seenKey, {}),
  );
  const [preferences, setPreferences] = React.useState<NotificationPreferences>(() => {
    const local = readJsonStorage<Partial<NotificationPreferences> | null>(prefsKey, null);
    return local ? normalizeNotificationPreferences(local) : DEFAULT_NOTIFICATION_PREFERENCES;
  });

  const activityKeyRef = React.useRef<string | null>(activityKey);
  activityKeyRef.current = activityKey;
  const prefsKeyRef = React.useRef<string | null>(prefsKey);
  prefsKeyRef.current = prefsKey;
  const themeCtxRef = React.useRef(themeCtx);
  themeCtxRef.current = themeCtx;
  const prevPrefsKeyRef = React.useRef<string | null>(prefsKey);
  const pendingSaveCountRef = React.useRef(0);
  const saveSeqRef = React.useRef(0);
  const saveChainRef = React.useRef<Promise<void>>(Promise.resolve());
  const localPrefsDirtyRef = React.useRef(false);

  const seenFingerprintsRef = React.useRef<Set<string>>(new Set());
  const feedLoadedOnceRef = React.useRef(false);
  const lastFocusRefreshRef = React.useRef(0);
  const processedToastSigRef = React.useRef<Map<string, string>>(new Map());
  const recentTitleSigRef = React.useRef<Map<string, number>>(new Map());

  // Re-hydrate scoped stores when user or company changes
  React.useEffect(() => {
    setActivity(readJsonStorage<ActivityNotification[]>(activityKey, []));
    setReadFingerprints(readJsonStorage<Record<string, true>>(seenKey, {}));
    feedLoadedOnceRef.current = false;
    seenFingerprintsRef.current.clear();
  }, [activityKey, seenKey]);

  // Hydrate preferences from local cache first, then reconcile with SQLCipher profile
  React.useEffect(() => {
    if (prevPrefsKeyRef.current !== null && prevPrefsKeyRef.current !== prefsKey) {
      localPrefsDirtyRef.current = false;
      pendingSaveCountRef.current = 0;
    }
    prevPrefsKeyRef.current = prefsKey;

    if (pendingSaveCountRef.current > 0) {
      return;
    }

    if (localPrefsDirtyRef.current && !canWrite) {
      if (prefsKey) {
        writeJsonStorage(prefsKey, prefsRef.current);
      }
      return;
    }

    const localRaw = readJsonStorage<Partial<NotificationPreferences> | null>(prefsKey, null);
    const dbNotif = themeCtx?.profile?.notifications;

    if (canWrite && dbNotif) {
      const normalized = normalizeNotificationPreferences(dbNotif);
      prefsRef.current = normalized;
      setPreferences(normalized);
      writeJsonStorage(prefsKey, normalized);
      return;
    }

    if (localRaw) {
      const normalized = normalizeNotificationPreferences(localRaw);
      prefsRef.current = normalized;
      setPreferences(normalized);
      return;
    }

    if (dbNotif) {
      const normalized = normalizeNotificationPreferences(dbNotif);
      prefsRef.current = normalized;
      setPreferences(normalized);
      return;
    }

    prefsRef.current = DEFAULT_NOTIFICATION_PREFERENCES;
    setPreferences(DEFAULT_NOTIFICATION_PREFERENCES);
  }, [prefsKey, canWrite, themeCtx?.profile?.notifications]);

  // Sync DOM attributes for CSS progress bar, compact mode, and zero-flicker Quiet Mode
  React.useEffect(() => {
    if (typeof document === 'undefined') return;
    const root = document.documentElement;
    root.setAttribute('data-im-quiet-mode', preferences.quietMode ? 'true' : 'false');
    root.setAttribute('data-im-toast-progress', preferences.showProgressBar ? 'true' : 'false');
    root.setAttribute('data-im-toast-compact', preferences.compactMode ? 'true' : 'false');
    return () => {
      root.removeAttribute('data-im-quiet-mode');
      root.removeAttribute('data-im-toast-progress');
      root.removeAttribute('data-im-toast-compact');
    };
  }, [preferences.quietMode, preferences.showProgressBar, preferences.compactMode]);

  // Clear volatile session Activity on logout / idle timeout while preserving user-scoped prefs & seen fingerprints
  React.useEffect(() => {
    return registerSessionCleanupCallback(() => {
      removeStorageKey(activityKeyRef.current);
      setActivity([]);
      setFeed(EMPTY_FEED);
      setOpen(false);
      processedToastSigRef.current.clear();
      recentTitleSigRef.current.clear();
      feedLoadedOnceRef.current = false;
      seenFingerprintsRef.current.clear();
      pendingSaveCountRef.current = 0;
      saveSeqRef.current += 1;
      localPrefsDirtyRef.current = false;
      prefsRef.current = DEFAULT_NOTIFICATION_PREFERENCES;
      setPreferences(DEFAULT_NOTIFICATION_PREFERENCES);
    });
  }, []);

  // Capture all Sonner toasts into Activity & enforce Quiet Mode
  const sonnerToasts = useSafeSonnerToasts();
  const prefsRef = React.useRef(preferences);
  prefsRef.current = preferences;
  const readFingerprintsRef = React.useRef(readFingerprints);
  readFingerprintsRef.current = readFingerprints;

  React.useEffect(() => {
    if (!Array.isArray(sonnerToasts) || sonnerToasts.length === 0) return;
    const activePrefs = prefsRef.current;
    const newEntries: ActivityNotification[] = [];
    const updates = new Map<string, Partial<ActivityNotification>>();
    let shouldPlayErrorChime = false;

    for (const t of sonnerToasts) {
      if (!t || t.delete) continue;
      if (t.type === 'loading') continue;

      const toastIdStr = String(t.id);
      const normType = normalizeActivityToastType(t.type);
      const title = extractToastText(t.title) || 'Notification';
      const description = extractToastText(t.description) || undefined;
      const sig = `${normType}|${title}|${description ?? ''}`;

      // Quiet Mode suppresses non-critical popups (except Preview Toast)
      if (
        activePrefs.quietMode &&
        (normType === 'info' || normType === 'success' || normType === 'default') &&
        toastIdStr !== NOTIFICATION_PREVIEW_TOAST_ID
      ) {
        if (typeof toast.dismiss === 'function') {
          toast.dismiss(t.id);
        }
      }

      const prevSig = processedToastSigRef.current.get(toastIdStr);
      if (prevSig === sig) {
        continue;
      }

      // If same toastId previously logged (e.g. updated via toast.success(..., { id })), update in place
      if (prevSig !== undefined) {
        processedToastSigRef.current.set(toastIdStr, sig);
        updates.set(toastIdStr, {
          type: normType,
          title,
          description,
          read: normType === 'success' || normType === 'info' || normType === 'default',
        });
        if (normType === 'error' && activePrefs.soundEnabled && !activePrefs.quietMode) {
          shouldPlayErrorChime = true;
        }
        continue;
      }

      // Deduplicate identical toast payloads fired rapidly back-to-back
      const nowMs = Date.now();
      const dedupeKey = sig;
      const lastLoggedAt = recentTitleSigRef.current.get(dedupeKey);
      processedToastSigRef.current.set(toastIdStr, sig);
      if (lastLoggedAt !== undefined && nowMs - lastLoggedAt < DEDUPE_WINDOW_MS) {
        continue;
      }
      recentTitleSigRef.current.set(dedupeKey, nowMs);

      const route = getCurrentRoutePath();
      newEntries.push({
        id: `${toastIdStr}-${nowMs}-${Math.random().toString(36).slice(2, 6)}`,
        toastId: toastIdStr,
        type: normType,
        title,
        description,
        createdAt: new Date(nowMs).toISOString(),
        route,
        routeLabel: resolveRouteLabel(route),
        read: normType === 'success' || normType === 'info' || normType === 'default',
      });

      if (normType === 'error' && activePrefs.soundEnabled && !activePrefs.quietMode) {
        shouldPlayErrorChime = true;
      }
    }

    if (shouldPlayErrorChime) {
      playNotificationChime('error');
    }

    if (newEntries.length > 0 || updates.size > 0) {
      setActivity((prev) => {
        let next = prev.map((entry) => {
          const patch = updates.get(entry.toastId);
          return patch ? { ...entry, ...patch } : entry;
        });
        if (newEntries.length > 0) {
          next = [...newEntries.reverse(), ...next].slice(0, MAX_ACTIVITY_ITEMS);
        }
        writeJsonStorage(activityKeyRef.current, next);
        return next;
      });
    }
  }, [sonnerToasts]);

  const refreshFeed = React.useCallback(async () => {
    if (!canReadData || typeof dashboardService?.getNotificationFeed !== 'function') {
      return;
    }
    setLoadingFeed(true);
    try {
      const next = await dashboardService.getNotificationFeed();
      const safeFeed: NotificationFeed = {
        generatedAt: next?.generatedAt || new Date().toISOString(),
        criticalCount: next?.criticalCount ?? 0,
        totalCount: next?.totalCount ?? (Array.isArray(next?.items) ? next.items.length : 0),
        items: Array.isArray(next?.items) ? next.items : [],
      };
      setFeed(safeFeed);

      const currentPrefs = prefsRef.current;
      const mutedSet = new Set(currentPrefs.mutedCategories);
      const readMap = readFingerprintsRef.current;
      let hasNewCritical = false;

      for (const item of safeFeed.items) {
        const seenAlready = seenFingerprintsRef.current.has(item.fingerprint);
        seenFingerprintsRef.current.add(item.fingerprint);
        if (
          feedLoadedOnceRef.current &&
          !seenAlready &&
          item.severity === 'critical' &&
          !mutedSet.has(item.category) &&
          !readMap[item.fingerprint]
        ) {
          hasNewCritical = true;
        }
      }
      feedLoadedOnceRef.current = true;

      if (hasNewCritical && currentPrefs.soundEnabled && !currentPrefs.quietMode) {
        playNotificationChime('critical');
      }
    } catch {
      // Keep last known feed on transient RPC error
    } finally {
      setLoadingFeed(false);
    }
  }, [canReadData]);

  // Initial feed fetch & event-driven refresh triggers
  React.useEffect(() => {
    if (!canReadData) {
      setFeed(EMPTY_FEED);
      return;
    }

    void refreshFeed();

    let unlistenProposals: (() => void) | undefined;
    let unlistenSync: (() => void) | undefined;
    try {
      unlistenProposals = Events.On('gmail:proposals_updated', () => {
        void refreshFeed();
      });
      unlistenSync = Events.On('gmail:sync_updated', () => {
        void refreshFeed();
      });
    } catch {
      // Ignore if Wails event runtime is unavailable.
    }

    const unsubActions = subscribeAppActions((action) => {
      if (action.type === 'insurance-updated' || action.type === 'notifications-refresh') {
        void refreshFeed();
      } else if (action.type === 'toggle-notifications') {
        setOpen((prev) => !prev);
      }
    });

    const handleFocus = () => {
      const nowMs = Date.now();
      if (nowMs - lastFocusRefreshRef.current >= FOCUS_REFRESH_THROTTLE_MS) {
        lastFocusRefreshRef.current = nowMs;
        void refreshFeed();
      }
    };
    window.addEventListener('focus', handleFocus);

    const intervalId = window.setInterval(() => {
      if (typeof document === 'undefined' || !document.hidden) {
        void refreshFeed();
      }
    }, POLL_REFRESH_INTERVAL_MS);

    return () => {
      unsubActions();
      window.removeEventListener('focus', handleFocus);
      window.clearInterval(intervalId);
      try {
        unlistenProposals?.();
        unlistenSync?.();
      } catch {
        // Ignore cleanup errors.
      }
    };
  }, [canReadData, companyId, refreshFeed]);

  const markAlertRead = React.useCallback(
    (item: NotificationFeedItem) => {
      setReadFingerprints((prev) => {
        if (prev[item.fingerprint]) return prev;
        const next: Record<string, true> = { ...prev, [item.fingerprint]: true };
        writeJsonStorage(seenKey, next);
        return next;
      });
    },
    [seenKey],
  );

  const acknowledgeOperationalAlert = React.useCallback(
    async (item: NotificationFeedItem) => {
      if (!item.alertId) return;
      await workflowService.acknowledgeOperationalAlert(item.alertId);
      markAlertRead(item);
      await refreshFeed();
    },
    [markAlertRead, refreshFeed],
  );

  const markActivityRead = React.useCallback((id: string) => {
    setActivity((prev) => {
      let changed = false;
      const next = prev.map((entry) => {
        if (entry.id === id && !entry.read) {
          changed = true;
          return { ...entry, read: true };
        }
        return entry;
      });
      if (!changed) return prev;
      writeJsonStorage(activityKeyRef.current, next);
      return next;
    });
  }, []);

  const visibleAlerts = React.useMemo(() => {
    const mutedSet = new Set(preferences.mutedCategories);
    return feed.items.filter((item) => !mutedSet.has(item.category));
  }, [feed.items, preferences.mutedCategories]);

  const unreadAlertCount = React.useMemo(
    () => visibleAlerts.filter((item) => !readFingerprints[item.fingerprint]).length,
    [visibleAlerts, readFingerprints],
  );

  const criticalUnreadCount = React.useMemo(
    () =>
      visibleAlerts.filter(
        (item) => item.severity === 'critical' && !readFingerprints[item.fingerprint],
      ).length,
    [visibleAlerts, readFingerprints],
  );

  const unreadActivityAlertCount = React.useMemo(
    () =>
      activity.filter(
        (entry) => !entry.read && (entry.type === 'error' || entry.type === 'warning'),
      ).length,
    [activity],
  );

  const totalUnreadCount = unreadAlertCount + unreadActivityAlertCount;

  const markAllRead = React.useCallback(() => {
    setReadFingerprints((prev) => {
      const next: Record<string, true> = { ...prev };
      let changed = false;
      for (const item of visibleAlerts) {
        if (!next[item.fingerprint]) {
          next[item.fingerprint] = true;
          changed = true;
        }
      }
      if (!changed) return prev;
      writeJsonStorage(seenKey, next);
      return next;
    });

    setActivity((prev) => {
      let changed = false;
      const next = prev.map((entry) => {
        if (!entry.read) {
          changed = true;
          return { ...entry, read: true };
        }
        return entry;
      });
      if (!changed) return prev;
      writeJsonStorage(activityKeyRef.current, next);
      return next;
    });
  }, [visibleAlerts, seenKey]);

  const clearActivity = React.useCallback(() => {
    setActivity([]);
    removeStorageKey(activityKeyRef.current);
  }, []);

  const updatePreferences = React.useCallback(
    async (patch: Partial<NotificationPreferences>) => {
      const next = normalizeNotificationPreferences({
        ...prefsRef.current,
        ...patch,
      });
      prefsRef.current = next;
      localPrefsDirtyRef.current = true;
      setPreferences(next);
      writeJsonStorage(prefsKeyRef.current, next);

      if (canWrite && themeCtxRef.current?.profile) {
        themeCtxRef.current.syncTheme({ notifications: next });
      }

      if (!session || !canWrite || typeof settingsService?.saveProfile !== 'function') {
        return;
      }

      pendingSaveCountRef.current += 1;
      const mySeq = ++saveSeqRef.current;

      const runSave = async () => {
        try {
          if (mySeq !== saveSeqRef.current) {
            return;
          }

          const latestToPersist = prefsRef.current;
          const baseProfile =
            themeCtxRef.current?.profile ??
            (typeof settingsService.getProfile === 'function'
              ? await settingsService.getProfile()
              : null);
          if (!baseProfile) return;

          const payload = {
            schemaVersion: baseProfile.schemaVersion || 1,
            theme: baseProfile.theme === 'steel' ? 'steel' : 'default',
            mode:
              baseProfile.mode === 'light' ||
              baseProfile.mode === 'dark' ||
              baseProfile.mode === 'system'
                ? baseProfile.mode
                : 'system',
            lineTotalDecimals: baseProfile.lineTotalDecimals === 0 ? 0 : 2,
            invoiceTotalDecimals: baseProfile.invoiceTotalDecimals === 0 ? 0 : 2,
            numberFormat: baseProfile.numberFormat || 'en-IN',
            dateFormat: baseProfile.dateFormat || 'DD/MM/YYYY',
            textFormat: baseProfile.textFormat || 'preserve',
            modules: baseProfile.modules ?? {},
            updatedAt: baseProfile.updatedAt ?? '',
            notifications: latestToPersist,
          };

          const saved = await settingsService.saveProfile(payload);
          if (mySeq === saveSeqRef.current && saved && saved.theme && saved.mode) {
            themeCtxRef.current?.syncTheme(saved);
          }
        } catch (err) {
          console.warn('Failed to persist notification preferences:', err);
        } finally {
          pendingSaveCountRef.current = Math.max(0, pendingSaveCountRef.current - 1);
          if (pendingSaveCountRef.current === 0) {
            localPrefsDirtyRef.current = false;
          }
        }
      };

      const queued = saveChainRef.current.then(runSave, runSave);
      saveChainRef.current = queued;
      await queued;
    },
    [session, canWrite],
  );

  const toggleQuietMode = React.useCallback(async () => {
    await updatePreferences({ quietMode: !prefsRef.current.quietMode });
  }, [updatePreferences]);

  const toggleMutedCategory = React.useCallback(
    async (category: string) => {
      const current = prefsRef.current.mutedCategories;
      const exists = current.includes(category);
      const nextMuted = exists
        ? current.filter((c) => c !== category)
        : [...current, category];
      await updatePreferences({ mutedCategories: nextMuted });
    },
    [updatePreferences],
  );

  const value = React.useMemo<NotificationContextValue>(
    () => ({
      open,
      setOpen,
      loadingFeed,
      feed,
      visibleAlerts,
      readFingerprints,
      activity,
      preferences,
      unreadAlertCount,
      criticalUnreadCount,
      unreadActivityAlertCount,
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
    }),
    [
      open,
      loadingFeed,
      feed,
      visibleAlerts,
      readFingerprints,
      activity,
      preferences,
      unreadAlertCount,
      criticalUnreadCount,
      unreadActivityAlertCount,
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
    ],
  );

  return <NotificationContext.Provider value={value}>{children}</NotificationContext.Provider>;
}

export function useNotifications(): NotificationContextValue {
  const ctx = React.useContext(NotificationContext);
  if (!ctx) {
    throw new Error('useNotifications must be used within NotificationProvider');
  }
  return ctx;
}

export function useOptionalNotifications(): NotificationContextValue | null {
  return React.useContext(NotificationContext);
}

export function triggerNotificationsRefresh(): void {
  emitAppAction({ type: 'notifications-refresh' });
}
