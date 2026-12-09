import * as React from 'react';
import { toast } from 'sonner';
import { subscribeAppActions } from '@/lib/app-events';
import {
  parseAuthError,
  registerAuthSessionBridge,
  type AuthReason,
} from '@/lib/rpc';
import { clearClientSessionCaches } from '@/lib/session-cleanup';
import {
  securityService,
  type AuthSetupStatus,
  type SessionInfo,
  type SessionStatus,
} from '@/services/security-service';

export type EndSessionReason = AuthReason | 'USER_LOGOUT';

export interface LogoutNotice {
  reason: AuthReason;
  message: string;
}

const DEFAULT_IDLE_TIMEOUT_MINUTES = 30;
const MAX_LEAD_MS = 60_000;
const TRANSIENT_VERIFY_RETRY_MS = 5_000;

const AUTH_REASON_MESSAGES: Record<AuthReason, string> = {
  IDLE_TIMEOUT: 'Your session timed out due to inactivity. Please sign in again.',
  SESSION_REVOKED: 'Your session was terminated by an administrator. Please sign in again.',
  SESSION_EXPIRED: 'Your session expired. Please sign in again.',
  NOT_AUTHENTICATED: 'Authentication required. Please sign in.',
};

function computeLeadMs(idleTimeoutMs: number): number {
  if (idleTimeoutMs <= 0) return 0;
  return Math.min(MAX_LEAD_MS, Math.floor(idleTimeoutMs / 4));
}

function normalizeTimeoutMs(idleTimeoutMinutes?: number): number {
  const mins =
    typeof idleTimeoutMinutes === 'number' && idleTimeoutMinutes > 0
      ? idleTimeoutMinutes
      : DEFAULT_IDLE_TIMEOUT_MINUTES;
  return mins * 60_000;
}

interface AuthContextValue {
  loading: boolean;
  setupStatus: AuthSetupStatus | null;
  session: SessionInfo | null;
  permissions: string[];
  warningRemainingSeconds: number | null;
  logoutNotice: LogoutNotice | null;
  clearLogoutNotice: () => void;
  staySignedIn: () => Promise<void>;
  hasPermission: (perm: string) => boolean;
  refreshAuth: () => Promise<void>;
  login: (username: string, password: string, rememberMe: boolean) => Promise<SessionInfo>;
  completeSetup: (username: string, password: string) => Promise<SessionInfo>;
  logout: () => Promise<void>;
}

const AuthContext = React.createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [loading, setLoading] = React.useState(true);
  const [setupStatus, setSetupStatus] = React.useState<AuthSetupStatus | null>(null);
  const [session, setSession] = React.useState<SessionInfo | null>(null);
  const [permissions, setPermissions] = React.useState<string[]>([]);
  const [warningRemainingSeconds, setWarningRemainingSeconds] = React.useState<number | null>(null);
  const [logoutNotice, setLogoutNotice] = React.useState<LogoutNotice | null>(null);

  const sessionGenerationRef = React.useRef(0);
  const endedGenerationRef = React.useRef(0);
  const sessionActiveRef = React.useRef(false);

  const lastActivityRef = React.useRef(0);
  const lastHeartbeatSentRef = React.useRef(0);
  const lastHeartbeatActivityRef = React.useRef(0);
  const heartbeatInFlightRef = React.useRef(false);
  const inFlightHeartbeatRef = React.useRef<Promise<void> | null>(null);
  const deadlineRef = React.useRef(0);
  const idleTimeoutMsRef = React.useRef(DEFAULT_IDLE_TIMEOUT_MINUTES * 60_000);
  const warningShownRef = React.useRef(false);

  const timerIdRef = React.useRef<ReturnType<typeof setTimeout> | null>(null);
  const countdownIntervalRef = React.useRef<ReturnType<typeof setInterval> | null>(null);
  const verifyingExpiryRef = React.useRef(false);

  const clearTimers = React.useCallback(() => {
    if (timerIdRef.current !== null) {
      clearTimeout(timerIdRef.current);
      timerIdRef.current = null;
    }
    if (countdownIntervalRef.current !== null) {
      clearInterval(countdownIntervalRef.current);
      countdownIntervalRef.current = null;
    }
  }, []);

  React.useEffect(() => clearTimers, [clearTimers]);

  const endSession = React.useCallback(
    (reason: EndSessionReason, callGen?: number) => {
      if (callGen !== undefined && callGen !== sessionGenerationRef.current) {
        return;
      }
      if (!sessionActiveRef.current || endedGenerationRef.current === sessionGenerationRef.current) {
        return;
      }

      sessionGenerationRef.current += 1;
      endedGenerationRef.current = sessionGenerationRef.current;
      sessionActiveRef.current = false;

      clearTimers();
      warningShownRef.current = false;
      setWarningRemainingSeconds(null);
      setSession(null);
      setPermissions([]);
      setLogoutNotice(
        reason === 'USER_LOGOUT'
          ? null
          : {
              reason,
              message: AUTH_REASON_MESSAGES[reason] ?? AUTH_REASON_MESSAGES.NOT_AUTHENTICATED,
            },
      );

      clearClientSessionCaches();
      queueMicrotask(() => {
        toast.dismiss();
      });
    },
    [clearTimers],
  );

  React.useEffect(() => {
    return registerAuthSessionBridge({
      getSessionGeneration: () => sessionGenerationRef.current,
      onUnauthenticated: (reason, callGen) => {
        endSession(reason, callGen);
      },
    });
  }, [endSession]);

  const sendHeartbeatRef = React.useRef<(idleMsOverride?: number) => Promise<void>>(async () => {});
  const scheduleMonitorRef = React.useRef<() => void>(() => {});
  const verifyAndExpireRef = React.useRef<(allowFlush?: boolean) => Promise<void>>(async () => {});

  const activateWarning = React.useCallback(
    (remainingMs: number) => {
      if (!sessionActiveRef.current) return;
      clearTimers();
      warningShownRef.current = true;
      setWarningRemainingSeconds(Math.max(1, Math.ceil(remainingMs / 1000)));

      countdownIntervalRef.current = setInterval(() => {
        if (!sessionActiveRef.current || !warningShownRef.current) return;
        const leftMs = deadlineRef.current - Date.now();
        if (leftMs <= 0) {
          if (countdownIntervalRef.current !== null) {
            clearInterval(countdownIntervalRef.current);
            countdownIntervalRef.current = null;
          }
          setWarningRemainingSeconds(0);
          void verifyAndExpireRef.current(true);
          return;
        }
        setWarningRemainingSeconds(Math.max(1, Math.ceil(leftMs / 1000)));
      }, 1000);

      timerIdRef.current = setTimeout(() => {
        void verifyAndExpireRef.current(true);
      }, Math.max(0, remainingMs));
    },
    [clearTimers],
  );

  const enterWarningOrVerify = React.useCallback(async () => {
    if (!sessionActiveRef.current) return;

    if (lastActivityRef.current > lastHeartbeatActivityRef.current) {
      await sendHeartbeatRef.current();
      if (!sessionActiveRef.current) return;
    }

    const remainingMs = deadlineRef.current - Date.now();
    if (remainingMs <= 0) {
      await verifyAndExpireRef.current(false);
      return;
    }

    const leadMs = computeLeadMs(idleTimeoutMsRef.current);
    if (remainingMs > leadMs) {
      scheduleMonitorRef.current();
      return;
    }

    activateWarning(remainingMs);
  }, [activateWarning]);

  const verifyAndExpireIfNeeded = React.useCallback(
    async (allowFlush = true) => {
      if (!sessionActiveRef.current || verifyingExpiryRef.current) {
        return;
      }
      verifyingExpiryRef.current = true;
      const callGen = sessionGenerationRef.current;

      try {
        if (allowFlush && lastActivityRef.current > lastHeartbeatActivityRef.current) {
          await sendHeartbeatRef.current();
          if (!sessionActiveRef.current || callGen !== sessionGenerationRef.current) {
            return;
          }
          if (deadlineRef.current > Date.now()) {
            scheduleMonitorRef.current();
            return;
          }
        }

        if (typeof securityService.getSessionStatus === 'function') {
          const status = await securityService.getSessionStatus();
          if (!sessionActiveRef.current || callGen !== sessionGenerationRef.current) {
            return;
          }
          if (status && status.remainingSeconds > 0) {
            idleTimeoutMsRef.current = normalizeTimeoutMs(status.idleTimeoutMinutes);
            deadlineRef.current = Date.now() + status.remainingSeconds * 1000;
            warningShownRef.current = false;
            setWarningRemainingSeconds(null);
            scheduleMonitorRef.current();
            return;
          }
          if (status === undefined && Date.now() < deadlineRef.current) {
            scheduleMonitorRef.current();
            return;
          }
        }

        if (typeof securityService.logoutWithReason === 'function') {
          await securityService.logoutWithReason('idle_timeout').catch(() => {});
        } else if (typeof securityService.logout === 'function') {
          await securityService.logout().catch(() => {});
        }
        endSession('IDLE_TIMEOUT', callGen);
      } catch (err) {
        if (!sessionActiveRef.current || callGen !== sessionGenerationRef.current) {
          return;
        }
        const authErr = parseAuthError(err);
        if (authErr) {
          if (typeof securityService.logoutWithReason === 'function') {
            await securityService.logoutWithReason('idle_timeout').catch(() => {});
          }
          endSession(authErr.reason || 'IDLE_TIMEOUT', callGen);
          return;
        }
        // Transient error on status check: retry shortly without losing session
        clearTimers();
        timerIdRef.current = setTimeout(() => {
          void verifyAndExpireRef.current(false);
        }, TRANSIENT_VERIFY_RETRY_MS);
      } finally {
        verifyingExpiryRef.current = false;
      }
    },
    [clearTimers, endSession],
  );

  const scheduleMonitor = React.useCallback(() => {
    clearTimers();
    if (!sessionActiveRef.current) return;

    const now = Date.now();
    const remainingMs = deadlineRef.current - now;
    if (remainingMs <= 0) {
      void verifyAndExpireRef.current(true);
      return;
    }

    const leadMs = computeLeadMs(idleTimeoutMsRef.current);
    const msUntilWarning = remainingMs - leadMs;

    if (msUntilWarning > 0) {
      if (warningShownRef.current) {
        warningShownRef.current = false;
        setWarningRemainingSeconds(null);
      }
      timerIdRef.current = setTimeout(() => {
        void enterWarningOrVerify();
      }, msUntilWarning);
      return;
    }

    if (lastActivityRef.current > lastHeartbeatActivityRef.current) {
      void enterWarningOrVerify();
      return;
    }

    activateWarning(remainingMs);
  }, [activateWarning, clearTimers, enterWarningOrVerify]);

  const sendHeartbeat = React.useCallback(
    async (idleMsOverride?: number): Promise<void> => {
      if (!sessionActiveRef.current) return;

      if (heartbeatInFlightRef.current) {
        if (idleMsOverride === undefined) {
          return;
        }
        if (inFlightHeartbeatRef.current) {
          await inFlightHeartbeatRef.current.catch(() => {});
        }
        if (!sessionActiveRef.current) return;
      }

      if (typeof securityService.touchSession !== 'function') {
        return;
      }

      const run = async () => {
        const now = Date.now();
        const sentActivity =
          idleMsOverride !== undefined ? Math.max(0, now - idleMsOverride) : lastActivityRef.current;
        const idleMs =
          idleMsOverride !== undefined ? Math.max(0, idleMsOverride) : Math.max(0, now - sentActivity);
        const callGen = sessionGenerationRef.current;

        lastHeartbeatSentRef.current = now;
        heartbeatInFlightRef.current = true;

        try {
          const res = await securityService.touchSession(idleMs);
          if (!sessionActiveRef.current || callGen !== sessionGenerationRef.current) {
            return;
          }
          if (!res) {
            return;
          }

          lastHeartbeatActivityRef.current = Math.max(lastHeartbeatActivityRef.current, sentActivity);
          if (idleMsOverride === 0) {
            lastActivityRef.current = Math.max(lastActivityRef.current, sentActivity);
          }
          idleTimeoutMsRef.current = normalizeTimeoutMs(res.idleTimeoutMinutes);
          deadlineRef.current = Date.now() + Math.max(0, res.remainingSeconds) * 1000;

          if (deadlineRef.current - Date.now() > computeLeadMs(idleTimeoutMsRef.current)) {
            warningShownRef.current = false;
            setWarningRemainingSeconds(null);
          }
          scheduleMonitorRef.current();
        } catch (err) {
          if (!sessionActiveRef.current || callGen !== sessionGenerationRef.current) {
            return;
          }
          const authErr = parseAuthError(err);
          if (authErr) {
            endSession(authErr.reason || 'IDLE_TIMEOUT', callGen);
          }
          // Non-UNAUTHENTICATED errors do NOT log out; leave lastHeartbeatActivityRef unchanged for retry.
        } finally {
          heartbeatInFlightRef.current = false;
          inFlightHeartbeatRef.current = null;
        }
      };

      const promise = run();
      inFlightHeartbeatRef.current = promise;
      await promise;
    },
    [endSession],
  );

  sendHeartbeatRef.current = sendHeartbeat;
  scheduleMonitorRef.current = scheduleMonitor;
  verifyAndExpireRef.current = verifyAndExpireIfNeeded;

  const startSession = React.useCallback(
    (nextSession: SessionInfo, idleTimeoutMinutes?: number, remainingSeconds?: number) => {
      const now = Date.now();
      const timeoutMs = normalizeTimeoutMs(idleTimeoutMinutes);
      const effectiveRemainingMs =
        typeof remainingSeconds === 'number' && remainingSeconds > 0
          ? remainingSeconds * 1000
          : timeoutMs;

      sessionGenerationRef.current += 1;
      sessionActiveRef.current = true;
      lastActivityRef.current = now;
      lastHeartbeatSentRef.current = now;
      lastHeartbeatActivityRef.current = now;
      heartbeatInFlightRef.current = false;
      inFlightHeartbeatRef.current = null;
      idleTimeoutMsRef.current = timeoutMs;
      deadlineRef.current = now + effectiveRemainingMs;
      warningShownRef.current = false;

      setWarningRemainingSeconds(null);
      setLogoutNotice(null);
      setSession(nextSession);
      setPermissions(nextSession.permissions ?? []);
      scheduleMonitor();
    },
    [scheduleMonitor],
  );

  const fetchSessionStatusSafe = React.useCallback(async (): Promise<SessionStatus | null> => {
    if (typeof securityService.getSessionStatus === 'function') {
      const status = await securityService.getSessionStatus();
      if (status !== undefined) {
        return status ?? null;
      }
    }
    if (typeof securityService.getMySession === 'function') {
      const current = await securityService.getMySession();
      return {
        session: current,
        remainingSeconds: DEFAULT_IDLE_TIMEOUT_MINUTES * 60,
        idleTimeoutMinutes: DEFAULT_IDLE_TIMEOUT_MINUTES,
      };
    }
    return null;
  }, []);

  const refreshPolicyDeadline = React.useCallback(async () => {
    if (!sessionActiveRef.current) return;
    const callGen = sessionGenerationRef.current;
    try {
      if (typeof securityService.getSessionStatus !== 'function') {
        return;
      }
      const status = await securityService.getSessionStatus();
      if (!sessionActiveRef.current || callGen !== sessionGenerationRef.current || !status) {
        return;
      }
      if (status.remainingSeconds <= 0) {
        if (typeof securityService.logoutWithReason === 'function') {
          await securityService.logoutWithReason('idle_timeout').catch(() => {});
        }
        endSession('IDLE_TIMEOUT', callGen);
        return;
      }
      idleTimeoutMsRef.current = normalizeTimeoutMs(status.idleTimeoutMinutes);
      deadlineRef.current = Date.now() + status.remainingSeconds * 1000;
      scheduleMonitor();
    } catch (err) {
      if (!sessionActiveRef.current || callGen !== sessionGenerationRef.current) {
        return;
      }
      const authErr = parseAuthError(err);
      if (authErr) {
        endSession(authErr.reason || 'IDLE_TIMEOUT', callGen);
      }
    }
  }, [endSession, scheduleMonitor]);

  React.useEffect(() => {
    return subscribeAppActions((action) => {
      if (action.type === 'security-policy-updated' && sessionActiveRef.current) {
        void refreshPolicyDeadline();
      }
    });
  }, [refreshPolicyDeadline]);

  const refreshAuth = React.useCallback(async () => {
    setLoading(true);
    try {
      const status = await securityService.getAuthSetupStatus();
      setSetupStatus(status);
      if (status.needsSetup) {
        clearTimers();
        sessionActiveRef.current = false;
        setSession(null);
        setPermissions([]);
        setWarningRemainingSeconds(null);
        return;
      }
      try {
        const sessionStatus = await fetchSessionStatusSafe();
        if (sessionStatus && sessionStatus.session && sessionStatus.remainingSeconds > 0) {
          startSession(
            sessionStatus.session,
            sessionStatus.idleTimeoutMinutes,
            sessionStatus.remainingSeconds,
          );
        } else {
          clearTimers();
          sessionActiveRef.current = false;
          setSession(null);
          setPermissions([]);
          setWarningRemainingSeconds(null);
        }
      } catch (err) {
        if (sessionActiveRef.current) {
          const authErr = parseAuthError(err);
          endSession(authErr?.reason ?? 'NOT_AUTHENTICATED');
        } else {
          setSession(null);
          setPermissions([]);
        }
      }
    } finally {
      setLoading(false);
    }
  }, [clearTimers, endSession, fetchSessionStatusSafe, startSession]);

  React.useEffect(() => {
    void refreshAuth();
  }, [refreshAuth]);

  const resolvePostAuthTiming = React.useCallback(async (): Promise<{
    idleTimeoutMinutes?: number;
    remainingSeconds?: number;
  }> => {
    if (typeof securityService.getSessionStatus !== 'function') {
      return {};
    }
    try {
      const status = await securityService.getSessionStatus();
      if (status && status.idleTimeoutMinutes > 0) {
        return {
          idleTimeoutMinutes: status.idleTimeoutMinutes,
          remainingSeconds: status.remainingSeconds,
        };
      }
    } catch {
      // Fall back to default 30m window when status helper is mocked without return value.
    }
    return {};
  }, []);

  const login = React.useCallback(
    async (username: string, password: string, rememberMe: boolean): Promise<SessionInfo> => {
      const nextSession = await securityService.authenticate(username, password, rememberMe);
      const timing = await resolvePostAuthTiming();
      startSession(nextSession, timing.idleTimeoutMinutes, timing.remainingSeconds);
      setSetupStatus((prev) =>
        prev ? { ...prev, needsSetup: false, adminUsername: nextSession.username } : prev,
      );
      return nextSession;
    },
    [resolvePostAuthTiming, startSession],
  );

  const completeSetup = React.useCallback(
    async (username: string, password: string): Promise<SessionInfo> => {
      const nextSession = await securityService.completeAdminSetup(username, password);
      const timing = await resolvePostAuthTiming();
      startSession(nextSession, timing.idleTimeoutMinutes, timing.remainingSeconds);
      setSetupStatus({
        needsSetup: false,
        adminUsername: nextSession.username,
        recoveryMode: setupStatus?.recoveryMode ?? false,
        totpEnabled: setupStatus?.totpEnabled ?? false,
      });
      return nextSession;
    },
    [resolvePostAuthTiming, setupStatus?.recoveryMode, setupStatus?.totpEnabled, startSession],
  );

  const logout = React.useCallback(async () => {
    if (typeof securityService.logoutWithReason === 'function') {
      await securityService.logoutWithReason('user_logout').catch(() => {});
    } else if (typeof securityService.logout === 'function') {
      await securityService.logout().catch(() => {});
    }
    endSession('USER_LOGOUT');
  }, [endSession]);

  const staySignedIn = React.useCallback(async () => {
    await sendHeartbeat(0);
  }, [sendHeartbeat]);

  const clearLogoutNotice = React.useCallback(() => {
    setLogoutNotice(null);
  }, []);

  const hasPermission = React.useCallback(
    (perm: string) => permissions.includes(perm),
    [permissions],
  );

  const isAuthenticated = Boolean(session);

  React.useEffect(() => {
    if (!isAuthenticated || typeof window === 'undefined' || typeof document === 'undefined') {
      return;
    }

    const recordActivity = () => {
      if (!sessionActiveRef.current) return;
      const now = Date.now();
      if (now >= deadlineRef.current) {
        void verifyAndExpireRef.current(true);
        return;
      }
      if (warningShownRef.current) {
        return;
      }
      lastActivityRef.current = now;
      const throttleMs = computeLeadMs(idleTimeoutMsRef.current);
      if (!heartbeatInFlightRef.current && now - lastHeartbeatSentRef.current >= throttleMs) {
        void sendHeartbeatRef.current();
      }
    };

    const handleVisibilityChange = () => {
      if (document.hidden) {
        return;
      }
      recordActivity();
    };

    const handleFocus = () => {
      if (document.hidden) {
        return;
      }
      recordActivity();
    };

    const activityEvents: ReadonlyArray<keyof WindowEventMap> = [
      'mousemove',
      'keydown',
      'mousedown',
      'scroll',
      'touchstart',
    ];
    const listenerOpts: AddEventListenerOptions = { passive: true, capture: true };

    for (const eventName of activityEvents) {
      window.addEventListener(eventName, recordActivity, listenerOpts);
    }
    document.addEventListener('visibilitychange', handleVisibilityChange);
    window.addEventListener('focus', handleFocus);

    return () => {
      for (const eventName of activityEvents) {
        window.removeEventListener(eventName, recordActivity, listenerOpts);
      }
      document.removeEventListener('visibilitychange', handleVisibilityChange);
      window.removeEventListener('focus', handleFocus);
    };
  }, [isAuthenticated]);

  const value = React.useMemo<AuthContextValue>(
    () => ({
      loading,
      setupStatus,
      session,
      permissions,
      warningRemainingSeconds,
      logoutNotice,
      clearLogoutNotice,
      staySignedIn,
      hasPermission,
      refreshAuth,
      login,
      completeSetup,
      logout,
    }),
    [
      loading,
      setupStatus,
      session,
      permissions,
      warningRemainingSeconds,
      logoutNotice,
      clearLogoutNotice,
      staySignedIn,
      hasPermission,
      refreshAuth,
      login,
      completeSetup,
      logout,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = React.useContext(AuthContext);
  if (!ctx) {
    throw new Error('useAuth must be used inside AuthProvider');
  }
  return ctx;
}

export function useOptionalAuth(): AuthContextValue | null {
  return React.useContext(AuthContext);
}
