import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Call } from '@wailsio/runtime';
import { AuthProvider, useAuth } from '@/contexts/AuthContext';
import { IdleTimeoutWarningDialog } from '@/components/auth/IdleTimeoutWarningDialog';
import { emitAppAction } from '@/lib/app-events';
import { wrapServiceBindings } from '@/lib/rpc';
import { registerSessionCleanupCallback } from '@/lib/session-cleanup';
import { securityService, type SessionInfo, type SessionStatus } from '@/services/security-service';

vi.mock('sonner', () => ({
  toast: {
    dismiss: vi.fn(),
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    loading: vi.fn(),
  },
}));

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn(),
    getMySession: vi.fn(),
    getSessionStatus: vi.fn(),
    touchSession: vi.fn(),
    authenticate: vi.fn(),
    completeAdminSetup: vi.fn(),
    logout: vi.fn(),
    logoutWithReason: vi.fn(),
  },
}));

function makeRuntimeAuthError(
  reason: 'IDLE_TIMEOUT' | 'SESSION_EXPIRED' | 'SESSION_REVOKED' | 'NOT_AUTHENTICATED',
  message = 'authentication required',
): Error {
  const err = new Call.RuntimeError(message);
  (err as Error & { cause?: unknown }).cause = {
    code: 'UNAUTHENTICATED',
    reason,
    message,
  };
  return err;
}

function makeSession(userId = 'admin'): SessionInfo {
  return {
    sessionId: `sess-${userId}`,
    userId,
    username: userId,
    role: 'administrator',
    permissions: ['data.read', 'data.write', 'security.session_read'],
    rememberMe: false,
    createdAt: '2026-12-09T07:00:00Z',
    lastActive: '2026-12-09T07:00:00Z',
    expiresAt: '2026-12-09T19:00:00Z',
  };
}

function makeStatus(idleTimeoutMinutes = 30, remainingSeconds = idleTimeoutMinutes * 60, userId = 'admin'): SessionStatus {
  return {
    session: makeSession(userId),
    remainingSeconds,
    idleTimeoutMinutes,
  };
}

function AuthProbe({ onRender }: { onRender?: () => void }) {
  onRender?.();
  const auth = useAuth();
  return (
    <div>
      <div data-testid="loading">{String(auth.loading)}</div>
      <div data-testid="user">{auth.session?.userId ?? 'none'}</div>
      <div data-testid="warning">{auth.warningRemainingSeconds ?? 'none'}</div>
      <div data-testid="notice-reason">{auth.logoutNotice?.reason ?? 'none'}</div>
      <div data-testid="notice-msg">{auth.logoutNotice?.message ?? 'none'}</div>
      <button type="button" onClick={() => void auth.login('admin', 'Pass123!', false)}>
        Do Login
      </button>
      <button type="button" onClick={() => void auth.logout()}>
        Do Logout
      </button>
      <button type="button" onClick={() => auth.clearLogoutNotice()}>
        Clear Notice
      </button>
    </div>
  );
}

async function flushMicrotasks(turns = 6) {
  for (let i = 0; i < turns; i += 1) {
    await Promise.resolve();
  }
}

describe('AuthContext idle timeout & session lifecycle', () => {
  const baseTime = new Date('2026-12-09T08:00:00.000Z').getTime();

  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(baseTime);
    vi.clearAllMocks();
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });

    vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
      totpEnabled: false,
    });
    vi.mocked(securityService.logoutWithReason).mockResolvedValue(undefined);
    vi.mocked(securityService.logout).mockResolvedValue(undefined);
  });

  afterEach(() => {
    vi.useRealTimers();
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
  });

  it('throttles touchSession at min(60_000, T/4) with zero React re-renders on mousemove/scroll', async () => {
    vi.mocked(securityService.getSessionStatus).mockResolvedValue(makeStatus(2, 120));
    vi.mocked(securityService.touchSession).mockResolvedValue(makeStatus(2, 120));

    let renderCount = 0;
    render(
      <AuthProvider>
        <AuthProbe onRender={() => { renderCount += 1; }} />
        <IdleTimeoutWarningDialog />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });

    expect(screen.getByTestId('user')).toHaveTextContent('admin');
    const settledRenderCount = renderCount;

    // T = 2m (120_000 ms) -> throttle = 30_000 ms.
    await act(async () => {
      vi.setSystemTime(baseTime + 10_000);
      fireEvent.mouseMove(window);
      vi.setSystemTime(baseTime + 20_000);
      fireEvent.scroll(window);
      await flushMicrotasks();
    });

    expect(securityService.touchSession).not.toHaveBeenCalled();
    expect(renderCount).toBe(settledRenderCount);

    await act(async () => {
      vi.setSystemTime(baseTime + 35_000);
      fireEvent.mouseMove(window);
      await flushMicrotasks();
    });

    expect(securityService.touchSession).toHaveBeenCalledTimes(1);
    expect(securityService.touchSession).toHaveBeenCalledWith(0);
    expect(renderCount).toBe(settledRenderCount);
  });

  it('does not treat hidden/restore as activity across sleep and logs out with IDLE_TIMEOUT when past deadline', async () => {
    vi.mocked(securityService.getSessionStatus)
      .mockResolvedValueOnce(makeStatus(30, 1800))
      .mockRejectedValueOnce(makeRuntimeAuthError('IDLE_TIMEOUT', 'idle timeout exceeded'));

    render(
      <AuthProvider>
        <AuthProbe />
        <IdleTimeoutWarningDialog />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });
    expect(screen.getByTestId('user')).toHaveTextContent('admin');

    // Tab hidden
    Object.defineProperty(document, 'hidden', { configurable: true, value: true });
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
      await flushMicrotasks();
    });
    expect(securityService.touchSession).not.toHaveBeenCalled();

    // Jump clock +40m without ticking timers (simulates OS sleep/suspend)
    vi.setSystemTime(baseTime + 40 * 60_000);
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });

    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
      fireEvent.mouseMove(window);
      await flushMicrotasks();
    });

    expect(securityService.touchSession).not.toHaveBeenCalled();
    expect(securityService.getSessionStatus).toHaveBeenCalledTimes(2);
    expect(securityService.logoutWithReason).toHaveBeenCalledWith('idle_timeout');
    expect(screen.getByTestId('user')).toHaveTextContent('none');
    expect(screen.getByTestId('notice-reason')).toHaveTextContent('IDLE_TIMEOUT');
  });

  it('shows accessible warning at warningLeadMs, ignores mousemove while open, and Stay signed in awaits touchSession(0)', async () => {
    vi.mocked(securityService.getSessionStatus).mockResolvedValue(makeStatus(1, 60));
    vi.mocked(securityService.touchSession).mockResolvedValue(makeStatus(1, 60));

    render(
      <AuthProvider>
        <AuthProbe />
        <IdleTimeoutWarningDialog />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });

    // T = 1m -> warningLeadMs = 15s (appears at 45s)
    await act(async () => {
      vi.advanceTimersByTime(45_000);
      await flushMicrotasks();
    });

    const dialog = screen.getByRole('alertdialog');
    expect(dialog).toBeInTheDocument();
    expect(dialog.querySelector('[aria-live="polite"]')).not.toBeNull();
    expect(screen.getByTestId('warning')).toHaveTextContent('15');

    // Passive mousemove must NOT dismiss warning or call touchSession
    await act(async () => {
      fireEvent.mouseMove(window);
      await flushMicrotasks();
    });
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
    expect(securityService.touchSession).not.toHaveBeenCalled();

    // Click Stay signed in -> awaits touchSession(0) and closes dialog
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: /Stay signed in/i }));
      await flushMicrotasks();
    });
    expect(securityService.touchSession).toHaveBeenCalledWith(0);
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(screen.getByTestId('user')).toHaveTextContent('admin');

    // Trigger warning again, then test Stay signed in failing with IDLE_TIMEOUT
    vi.mocked(securityService.touchSession).mockRejectedValueOnce(
      makeRuntimeAuthError('IDLE_TIMEOUT', 'idle timeout exceeded'),
    );
    await act(async () => {
      vi.advanceTimersByTime(45_000);
      await flushMicrotasks();
    });
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: /Stay signed in/i }));
      await flushMicrotasks();
    });
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(screen.getByTestId('user')).toHaveTextContent('none');
    expect(screen.getByTestId('notice-reason')).toHaveTextContent('IDLE_TIMEOUT');
  });

  it('flushes pending local activity with backdated idleMs before warning and ignores transient touchSession errors', async () => {
    vi.mocked(securityService.getSessionStatus).mockResolvedValue(makeStatus(1, 60));
    vi.mocked(securityService.touchSession)
      .mockRejectedValueOnce(new Error('sqlite busy'))
      .mockResolvedValueOnce(makeStatus(1, 20));

    render(
      <AuthProvider>
        <AuthProbe />
        <IdleTimeoutWarningDialog />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });

    // User types at t = 5s (< 15s throttle, so buffered locally)
    await act(async () => {
      vi.advanceTimersByTime(5_000);
      fireEvent.keyDown(window, { key: 'a' });
      await flushMicrotasks();
    });
    expect(securityService.touchSession).not.toHaveBeenCalled();

    // At t = 20s, another activity triggers throttled heartbeat which transiently fails -> must NOT log out
    await act(async () => {
      vi.advanceTimersByTime(15_000);
      fireEvent.keyDown(window, { key: 'b' });
      await flushMicrotasks();
    });
    expect(securityService.touchSession).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('user')).toHaveTextContent('admin');
    expect(screen.getByTestId('notice-reason')).toHaveTextContent('none');

    // User stops at t = 20s. At t = 45s (original warning point), pending activity at t = 20s flushes with idleMs = 25_000
    await act(async () => {
      vi.advanceTimersByTime(25_000);
      await flushMicrotasks();
    });
    expect(securityService.touchSession).toHaveBeenCalledTimes(2);
    expect(securityService.touchSession).toHaveBeenLastCalledWith(25_000);
    // Server returned remainingSeconds=20 (> 15s lead), so warning is rescheduled by 5s instead of showing early
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();

    await act(async () => {
      vi.advanceTimersByTime(5_000);
      await flushMicrotasks();
    });
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
  });

  it('calls getSessionStatus before proactive logout and reschedules if another window kept session alive', async () => {
    vi.mocked(securityService.getSessionStatus)
      .mockResolvedValueOnce(makeStatus(1, 60))
      .mockResolvedValueOnce(makeStatus(1, 45));

    render(
      <AuthProvider>
        <AuthProbe />
        <IdleTimeoutWarningDialog />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });

    // Advance past entire 60s deadline
    await act(async () => {
      vi.advanceTimersByTime(60_000);
      await flushMicrotasks();
    });

    expect(securityService.getSessionStatus).toHaveBeenCalledTimes(2);
    expect(securityService.logoutWithReason).not.toHaveBeenCalled();
    expect(screen.getByTestId('user')).toHaveTextContent('admin');
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  });

  it('enforces single idempotent endSession across concurrent RPC storms, ignores stale generations, and clears notices on manual logout', async () => {
    vi.mocked(securityService.getSessionStatus).mockResolvedValue(makeStatus(30, 1800));
    vi.mocked(securityService.authenticate).mockResolvedValue(makeSession('bob'));

    const cleanupSpy = vi.fn();
    const unsubCleanup = registerSessionCleanupCallback(cleanupSpy);

    let rejectOldGenCall!: (err: unknown) => void;
    const rpcBindings = wrapServiceBindings({
      FailRevoked: () => Promise.reject(makeRuntimeAuthError('SESSION_REVOKED', 'revoked')),
      SlowOldCall: () =>
        new Promise((_resolve, reject) => {
          rejectOldGenCall = reject;
        }),
    });

    render(
      <AuthProvider>
        <AuthProbe />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });

    const slowPromise = rpcBindings.SlowOldCall();

    // 5 concurrent RPC failures in gen 1 -> cleanup runs once, notice is SESSION_REVOKED
    await act(async () => {
      await Promise.allSettled([
        rpcBindings.FailRevoked(),
        rpcBindings.FailRevoked(),
        rpcBindings.FailRevoked(),
        rpcBindings.FailRevoked(),
        rpcBindings.FailRevoked(),
      ]);
      await flushMicrotasks();
    });

    expect(cleanupSpy).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('user')).toHaveTextContent('none');
    expect(screen.getByTestId('notice-reason')).toHaveTextContent('SESSION_REVOKED');

    // New login starts generation 3; old gen-1 slow RPC failing must be ignored
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Do Login' }));
      await flushMicrotasks();
    });
    expect(screen.getByTestId('user')).toHaveTextContent('bob');
    expect(screen.getByTestId('notice-reason')).toHaveTextContent('none');

    await act(async () => {
      rejectOldGenCall(makeRuntimeAuthError('IDLE_TIMEOUT', 'stale gen error'));
      await Promise.allSettled([slowPromise]);
      await flushMicrotasks();
    });
    expect(screen.getByTestId('user')).toHaveTextContent('bob');
    expect(cleanupSpy).toHaveBeenCalledTimes(1);

    // Manual logout clears session without setting a warning notice
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Do Logout' }));
      await flushMicrotasks();
    });
    expect(securityService.logoutWithReason).toHaveBeenCalledWith('user_logout');
    expect(screen.getByTestId('user')).toHaveTextContent('none');
    expect(screen.getByTestId('notice-reason')).toHaveTextContent('none');
    expect(cleanupSpy).toHaveBeenCalledTimes(2);

    unsubCleanup();
  });

  it('refreshes deadline immediately when security-policy-updated event is emitted', async () => {
    vi.mocked(securityService.getSessionStatus)
      .mockResolvedValueOnce(makeStatus(30, 1800))
      .mockResolvedValueOnce(makeStatus(1, 60));

    render(
      <AuthProvider>
        <AuthProbe />
        <IdleTimeoutWarningDialog />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });

    await act(async () => {
      emitAppAction({ type: 'security-policy-updated' });
      await flushMicrotasks();
    });

    expect(securityService.getSessionStatus).toHaveBeenCalledTimes(2);

    // With updated 1m policy, warning should appear at 45s (instead of 29m)
    await act(async () => {
      vi.advanceTimersByTime(45_000);
      await flushMicrotasks();
    });
    expect(screen.getByRole('alertdialog')).toBeInTheDocument();
  });

  it('Sign out now button inside warning dialog logs out cleanly with no notice', async () => {
    vi.mocked(securityService.getSessionStatus).mockResolvedValue(makeStatus(1, 60));

    render(
      <AuthProvider>
        <AuthProbe />
        <IdleTimeoutWarningDialog />
      </AuthProvider>,
    );

    await act(async () => {
      await flushMicrotasks();
    });

    await act(async () => {
      vi.advanceTimersByTime(45_000);
      await flushMicrotasks();
    });

    expect(screen.getByRole('alertdialog')).toBeInTheDocument();

    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: /Sign out now/i }));
      await flushMicrotasks();
    });

    expect(securityService.logoutWithReason).toHaveBeenCalledWith('user_logout');
    expect(screen.getByTestId('user')).toHaveTextContent('none');
    expect(screen.getByTestId('notice-reason')).toHaveTextContent('none');
  });
});
