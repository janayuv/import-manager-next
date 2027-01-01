import { act, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import * as sonner from 'sonner';
import { AuthProvider } from '@/contexts/AuthContext';
import { CompanyProvider } from '@/contexts/CompanyContext';
import {
  NotificationProvider,
  useNotifications,
} from '@/contexts/NotificationContext';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { NOTIFICATION_PREVIEW_TOAST_ID } from '@/lib/notifications';
import { clearClientSessionCaches } from '@/lib/session-cleanup';
import { dashboardService, settingsService } from '@/services/dashboard-settings-service';
import { securityService } from '@/services/security-service';

const mockSonnerToasts: sonner.ToastT[] = [];

vi.mock('sonner', () => ({
  Toaster: () => null,
  useSonner: () => ({ toasts: [...mockSonnerToasts] }),
  toast: Object.assign(vi.fn(), {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
    loading: vi.fn(),
    dismiss: vi.fn(),
    getToasts: vi.fn(() => []),
  }),
}));

vi.mock('@wailsio/runtime', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@wailsio/runtime')>();
  return {
    ...actual,
    Events: {
      ...actual.Events,
      On: vi.fn(() => () => {}),
    },
  };
});

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn().mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
      totpEnabled: false,
    }),
    getMySession: vi.fn(),
    logout: vi.fn(),
    logoutWithReason: vi.fn(),
  },
}));

vi.mock('@/services/company-service', () => ({
  companyService: {
    listCompanies: vi.fn().mockResolvedValue([]),
    getActiveCompany: vi.fn().mockResolvedValue({
      id: 'comp_test',
      name: 'Test Co',
      shortCode: 'TST',
    }),
  },
}));

vi.mock('@/services/dashboard-settings-service', () => ({
  applyThemeProfile: vi.fn(),
  dashboardService: {
    getNotificationFeed: vi.fn(),
  },
  settingsService: {
    getProfile: vi.fn(),
    saveProfile: vi.fn(),
  },
}));

vi.mock('@/services/workflow-service', () => ({
  workflowService: {
    acknowledgeOperationalAlert: vi.fn().mockResolvedValue(undefined),
  },
}));

function TestProbe({ onReady }: { onReady: (ctx: ReturnType<typeof useNotifications>) => void }) {
  const ctx = useNotifications();
  onReady(ctx);
  return (
    <div>
      <span data-testid="total-unread">{ctx.totalUnreadCount}</span>
      <span data-testid="visible-alerts">{ctx.visibleAlerts.length}</span>
      <span data-testid="activity-count">{ctx.activity.length}</span>
      <span data-testid="quiet-mode">{String(ctx.preferences.quietMode)}</span>
      <span data-testid="position">{ctx.preferences.position}</span>
    </div>
  );
}

const baseProfile = {
  schemaVersion: 1,
  theme: 'default',
  mode: 'system',
  lineTotalDecimals: 2,
  invoiceTotalDecimals: 2,
  numberFormat: 'en-IN',
  dateFormat: 'DD/MM/YYYY',
  textFormat: 'preserve',
  modules: {},
  notifications: {
    position: 'top-right',
    quietMode: false,
    soundEnabled: false,
    showProgressBar: true,
    compactMode: false,
    mutedCategories: [] as string[],
  },
  updatedAt: '',
};

function renderWithProviders(onReady: (ctx: ReturnType<typeof useNotifications>) => void) {
  return render(
    <AuthProvider>
      <ThemeProvider>
        <CompanyProvider>
          <NotificationProvider>
            <TestProbe onReady={onReady} />
          </NotificationProvider>
        </CompanyProvider>
      </ThemeProvider>
    </AuthProvider>,
  );
}

describe('NotificationContext', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    mockSonnerToasts.length = 0;

    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 's1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });
    vi.mocked(settingsService.getProfile).mockResolvedValue(baseProfile);
    vi.mocked(settingsService.saveProfile).mockImplementation(async (p) => p);
    vi.mocked(dashboardService.getNotificationFeed).mockResolvedValue({
      generatedAt: '2027-01-01T18:00:00Z',
      criticalCount: 1,
      totalCount: 2,
      items: [
        {
          id: 'OVERDUE_ETA',
          category: 'shipments',
          severity: 'critical',
          title: 'Shipments Past ETA',
          subtitle: '2 consignments overdue',
          count: 2,
          navigationTarget: '/transit-shipments',
          fingerprint: 'OVERDUE_ETA:2:2027-01-01',
          acknowledgeable: false,
          alertId: '',
          updatedAt: '2027-01-01',
        },
        {
          id: 'MISSING_BOE',
          category: 'customs',
          severity: 'warning',
          title: 'Missing BOE',
          subtitle: '1 shipment missing BOE',
          count: 1,
          navigationTarget: '/boe-entry',
          fingerprint: 'MISSING_BOE:1',
          acknowledgeable: false,
          alertId: '',
          updatedAt: '',
        },
      ],
    });
  });

  it('captures toasts, ignores loading, deduplicates, and computes unread badge math accurately', async () => {
    let latestCtx!: ReturnType<typeof useNotifications>;
    const view = renderWithProviders((ctx) => {
      latestCtx = ctx;
    });

    await waitFor(() => {
      expect(screen.getByTestId('visible-alerts')).toHaveTextContent('2');
      expect(screen.getByTestId('total-unread')).toHaveTextContent('2');
    });

    // Add loading (ignored), success (logged, read=true so badge unchanged), plain toast (type=undefined -> default), and error (badge +1)
    mockSonnerToasts.push(
      { id: 'l1', type: 'loading', title: 'Working...' },
      { id: 's1', type: 'success', title: 'Saved shipment' },
      { id: 's1-dup', type: 'success', title: 'Saved shipment' },
      { id: 'd1', title: 'Plain message' },
      { id: 'e1', type: 'error', title: 'Tally connection refused', description: 'Port 9000' },
    );

    view.rerender(
      <AuthProvider>
        <ThemeProvider>
          <CompanyProvider>
            <NotificationProvider>
              <TestProbe onReady={(ctx) => { latestCtx = ctx; }} />
            </NotificationProvider>
          </CompanyProvider>
        </ThemeProvider>
      </AuthProvider>,
    );

    await waitFor(() => {
      expect(screen.getByTestId('activity-count')).toHaveTextContent('3');
      // 2 live alerts + 1 error activity = 3 unread
      expect(screen.getByTestId('total-unread')).toHaveTextContent('3');
    });
    expect(latestCtx.activity.some((a) => a.type === 'default' && a.title === 'Plain message')).toBe(true);
    expect(latestCtx.activity.some((a) => a.title === 'Working...')).toBe(false);

    // Mark first alert read -> unread becomes 2; changing fingerprint resurfaces it -> 3
    act(() => {
      latestCtx.markAlertRead(latestCtx.visibleAlerts[0]!);
    });
    await waitFor(() => {
      expect(screen.getByTestId('total-unread')).toHaveTextContent('2');
    });

    vi.mocked(dashboardService.getNotificationFeed).mockResolvedValueOnce({
      generatedAt: '2027-01-01T18:05:00Z',
      criticalCount: 1,
      totalCount: 2,
      items: [
        {
          id: 'OVERDUE_ETA',
          category: 'shipments',
          severity: 'critical',
          title: 'Shipments Past ETA',
          subtitle: '3 consignments overdue',
          count: 3,
          navigationTarget: '/transit-shipments',
          fingerprint: 'OVERDUE_ETA:3:2027-01-01',
          acknowledgeable: false,
          alertId: '',
          updatedAt: '2027-01-01',
        },
        {
          id: 'MISSING_BOE',
          category: 'customs',
          severity: 'warning',
          title: 'Missing BOE',
          subtitle: '1 shipment missing BOE',
          count: 1,
          navigationTarget: '/boe-entry',
          fingerprint: 'MISSING_BOE:1',
          acknowledgeable: false,
          alertId: '',
          updatedAt: '',
        },
      ],
    });

    await act(async () => {
      await latestCtx.refreshFeed();
    });
    await waitFor(() => {
      expect(screen.getByTestId('total-unread')).toHaveTextContent('3');
    });

    // Logout cleanup clears activity but preserves seen fingerprints & preferences
    mockSonnerToasts.length = 0;
    act(() => {
      clearClientSessionCaches();
    });
    await waitFor(() => {
      expect(screen.getByTestId('activity-count')).toHaveTextContent('0');
    });
    expect(window.localStorage.getItem('im_notif_activity_v1:admin:comp_test')).toBeNull();
    expect(window.localStorage.getItem('im_notif_seen_v1:admin:comp_test')).not.toBeNull();
    expect(window.localStorage.getItem('im_notif_prefs_v1:admin')).not.toBeNull();
  });

  it('enforces Quiet Mode without dismissing error, warning, loading, or preview toasts', async () => {
    vi.mocked(settingsService.getProfile).mockResolvedValue({
      ...baseProfile,
      notifications: { ...baseProfile.notifications, quietMode: true },
    });

    let latestCtx!: ReturnType<typeof useNotifications>;
    const view = renderWithProviders((ctx) => {
      latestCtx = ctx;
    });

    await waitFor(() => {
      expect(screen.getByTestId('quiet-mode')).toHaveTextContent('true');
    });

    mockSonnerToasts.push(
      { id: 'info-1', type: 'info', title: 'Synced' },
      { id: 'ok-1', type: 'success', title: 'Saved' },
      { id: 'def-1', title: 'Default notice' },
      { id: 'warn-1', type: 'warning', title: 'Low balance' },
      { id: 'err-1', type: 'error', title: 'Failed' },
      { id: 'load-1', type: 'loading', title: 'Loading' },
      { id: NOTIFICATION_PREVIEW_TOAST_ID, type: 'success', title: 'Notification preview' },
    );

    view.rerender(
      <AuthProvider>
        <ThemeProvider>
          <CompanyProvider>
            <NotificationProvider>
              <TestProbe onReady={(ctx) => { latestCtx = ctx; }} />
            </NotificationProvider>
          </CompanyProvider>
        </ThemeProvider>
      </AuthProvider>,
    );

    await waitFor(() => {
      expect(sonner.toast.dismiss).toHaveBeenCalledWith('info-1');
      expect(sonner.toast.dismiss).toHaveBeenCalledWith('ok-1');
      expect(sonner.toast.dismiss).toHaveBeenCalledWith('def-1');
    });
    expect(sonner.toast.dismiss).not.toHaveBeenCalledWith('warn-1');
    expect(sonner.toast.dismiss).not.toHaveBeenCalledWith('err-1');
    expect(sonner.toast.dismiss).not.toHaveBeenCalledWith('load-1');
    expect(sonner.toast.dismiss).not.toHaveBeenCalledWith(NOTIFICATION_PREVIEW_TOAST_ID);
    expect(latestCtx.activity.length).toBeGreaterThanOrEqual(6);
  });

  it('persists preferences to SQLCipher for data.write users and stays local-only for viewer users', async () => {
    let latestCtx!: ReturnType<typeof useNotifications>;
    const adminView = renderWithProviders((ctx) => {
      latestCtx = ctx;
    });

    await waitFor(() => {
      expect(screen.getByTestId('visible-alerts')).toHaveTextContent('2');
    });

    await act(async () => {
      await latestCtx.updatePreferences({ position: 'bottom-right' });
    });
    expect(settingsService.saveProfile).toHaveBeenCalledWith(
      expect.objectContaining({
        notifications: expect.objectContaining({ position: 'bottom-right' }),
      }),
    );

    adminView.unmount();

    // Viewer user: local-only
    vi.clearAllMocks();
    window.localStorage.clear();
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 's2',
      userId: 'viewer1',
      username: 'viewer1',
      role: 'viewer',
      permissions: ['data.read'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });
    vi.mocked(settingsService.getProfile).mockResolvedValue(baseProfile);

    let viewerCtx!: ReturnType<typeof useNotifications>;
    renderWithProviders((ctx) => {
      viewerCtx = ctx;
    });

    await waitFor(() => {
      expect(screen.getByTestId('position')).toHaveTextContent('top-right');
    });

    await act(async () => {
      await viewerCtx.updatePreferences({ compactMode: true });
    });
    expect(settingsService.saveProfile).not.toHaveBeenCalled();
    expect(viewerCtx.preferences.compactMode).toBe(true);
  });
});
