import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { NotificationCenter } from '@/components/notifications/NotificationCenter';
import * as NotificationContextModule from '@/contexts/NotificationContext';
import { DEFAULT_NOTIFICATION_PREFERENCES } from '@/lib/notifications';
import type { NotificationContextValue } from '@/contexts/NotificationContext';

function buildMockCtx(overrides: Partial<NotificationContextValue> = {}): NotificationContextValue {
  return {
    open: true,
    setOpen: vi.fn(),
    loadingFeed: false,
    feed: {
      generatedAt: '2027-01-01T18:00:00Z',
      criticalCount: 1,
      totalCount: 2,
      items: [],
    },
    visibleAlerts: [
      {
        id: 'OVERDUE_ETA',
        category: 'shipments',
        severity: 'critical',
        title: 'Shipments Past ETA',
        subtitle: '2 active consignments past ETA',
        count: 2,
        navigationTarget: '/transit-shipments',
        fingerprint: 'OVERDUE_ETA:2',
        acknowledgeable: false,
        alertId: '',
        updatedAt: '2027-01-01',
      },
      {
        id: 'OP_ALERT:a-1',
        category: 'operations',
        severity: 'warning',
        title: 'Canary Failure Threshold Exceeded',
        subtitle: 'Rule r1 failed 3 times',
        count: 1,
        navigationTarget: '/admin/automation-rules',
        fingerprint: 'OP_ALERT:a-1',
        acknowledgeable: true,
        alertId: 'a-1',
        updatedAt: '2027-01-01',
      },
    ],
    readFingerprints: {},
    activity: [
      {
        id: 'act-1',
        toastId: 't-1',
        type: 'error',
        title: 'Tally XML rejected',
        description: 'Ledger Customs Duty missing',
        createdAt: new Date().toISOString(),
        route: '/tally-push',
        routeLabel: 'Tally Push',
        read: false,
      },
      {
        id: 'act-2',
        toastId: 't-2',
        type: 'success',
        title: 'Invoice saved',
        createdAt: new Date().toISOString(),
        route: '/invoices',
        routeLabel: 'Invoices',
        read: true,
      },
    ],
    preferences: DEFAULT_NOTIFICATION_PREFERENCES,
    unreadAlertCount: 2,
    criticalUnreadCount: 1,
    unreadActivityAlertCount: 1,
    totalUnreadCount: 3,
    refreshFeed: vi.fn().mockResolvedValue(undefined),
    markAlertRead: vi.fn(),
    acknowledgeOperationalAlert: vi.fn().mockResolvedValue(undefined),
    markActivityRead: vi.fn(),
    markAllRead: vi.fn(),
    clearActivity: vi.fn(),
    updatePreferences: vi.fn().mockResolvedValue(undefined),
    toggleQuietMode: vi.fn().mockResolvedValue(undefined),
    toggleMutedCategory: vi.fn().mockResolvedValue(undefined),
    ...overrides,
  };
}

describe('NotificationCenter', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    Object.assign(navigator, {
      clipboard: {
        writeText: vi.fn().mockResolvedValue(undefined),
      },
    });
  });

  it('renders unread count, navigates & marks alert read on click, and triggers inline Acknowledge', async () => {
    const ctx = buildMockCtx();
    vi.spyOn(NotificationContextModule, 'useOptionalNotifications').mockReturnValue(ctx);

    render(
      <MemoryRouter initialEntries={['/']}>
        <Routes>
          <Route path="*" element={<NotificationCenter />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(screen.getByRole('button', { name: 'Notifications (3 unread)' })).toBeInTheDocument();
    expect(screen.getByText('Shipments Past ETA')).toBeInTheDocument();
    expect(screen.getByText('Canary Failure Threshold Exceeded')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Acknowledge' }));
    await waitFor(() => {
      expect(ctx.acknowledgeOperationalAlert).toHaveBeenCalledWith(ctx.visibleAlerts[1]);
    });

    fireEvent.click(screen.getByText('Shipments Past ETA'));
    expect(ctx.markAlertRead).toHaveBeenCalledWith(ctx.visibleAlerts[0]);
    expect(ctx.setOpen).toHaveBeenCalledWith(false);
  });

  it('switches to Activity tab, copies error text, and toggles Quick Settings', async () => {
    const ctx = buildMockCtx();
    vi.spyOn(NotificationContextModule, 'useOptionalNotifications').mockReturnValue(ctx);

    render(
      <MemoryRouter>
        <NotificationCenter />
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole('tab', { name: /Activity \(2\)/i }));
    expect(screen.getByText('Tally XML rejected')).toBeInTheDocument();
    expect(screen.getByText('Tally Push')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Copy/i }));
    await waitFor(() => {
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
        'Tally XML rejected\nLedger Customs Duty missing',
      );
    });

    fireEvent.click(screen.getByRole('button', { name: 'Quick notification settings' }));
    expect(screen.getByText('Quick Notification Settings')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('switch', { name: 'Quick Quiet Mode' }));
    expect(ctx.updatePreferences).toHaveBeenCalledWith({ quietMode: true });

    fireEvent.click(screen.getByRole('button', { name: 'Tally Prime' }));
    expect(ctx.toggleMutedCategory).toHaveBeenCalledWith('tally');
  });
});
