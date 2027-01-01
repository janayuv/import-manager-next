import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { toast } from 'sonner';
import { NotificationSettingsCard } from '@/components/settings/NotificationSettingsCard';
import * as NotificationContextModule from '@/contexts/NotificationContext';
import * as SoundModule from '@/lib/notification-sound';
import {
  DEFAULT_NOTIFICATION_PREFERENCES,
  NOTIFICATION_PREVIEW_TOAST_CLASS,
  NOTIFICATION_PREVIEW_TOAST_ID,
} from '@/lib/notifications';

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
  },
}));

describe('NotificationSettingsCard', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('updates preferences immediately, fires Preview Toast & Test Chime, and toggles category mutes', () => {
    const updatePreferences = vi.fn().mockResolvedValue(undefined);
    const toggleMutedCategory = vi.fn().mockResolvedValue(undefined);
    const playSpy = vi.spyOn(SoundModule, 'playNotificationChime').mockReturnValue(true);

    vi.spyOn(NotificationContextModule, 'useOptionalNotifications').mockReturnValue({
      open: false,
      setOpen: vi.fn(),
      loadingFeed: false,
      feed: { generatedAt: '', criticalCount: 0, totalCount: 0, items: [] },
      visibleAlerts: [],
      readFingerprints: {},
      activity: [],
      preferences: DEFAULT_NOTIFICATION_PREFERENCES,
      unreadAlertCount: 0,
      criticalUnreadCount: 0,
      unreadActivityAlertCount: 0,
      totalUnreadCount: 0,
      refreshFeed: vi.fn().mockResolvedValue(undefined),
      markAlertRead: vi.fn(),
      acknowledgeOperationalAlert: vi.fn().mockResolvedValue(undefined),
      markActivityRead: vi.fn(),
      markAllRead: vi.fn(),
      clearActivity: vi.fn(),
      updatePreferences,
      toggleQuietMode: vi.fn().mockResolvedValue(undefined),
      toggleMutedCategory,
    });

    render(<NotificationSettingsCard canWrite={true} />);

    fireEvent.click(screen.getByRole('switch', { name: 'Quiet Mode' }));
    expect(updatePreferences).toHaveBeenCalledWith({ quietMode: true });

    fireEvent.click(screen.getByRole('switch', { name: 'Alert Sound Chime' }));
    expect(updatePreferences).toHaveBeenCalledWith({ soundEnabled: true });

    fireEvent.click(screen.getByRole('button', { name: /Test Chime/i }));
    expect(playSpy).toHaveBeenCalledWith('test', { bypassThrottle: true });

    fireEvent.click(screen.getByRole('button', { name: /Preview Toast/i }));
    expect(toast.success).toHaveBeenCalledWith(
      'Notification preview',
      expect.objectContaining({
        id: NOTIFICATION_PREVIEW_TOAST_ID,
        className: NOTIFICATION_PREVIEW_TOAST_CLASS,
      }),
    );

    const tallyChip = screen.getByRole('button', { name: 'Tally Prime' });
    expect(tallyChip).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(tallyChip);
    expect(toggleMutedCategory).toHaveBeenCalledWith('tally');
  });

  it('shows read-only device-local notice when canWrite is false', () => {
    vi.spyOn(NotificationContextModule, 'useOptionalNotifications').mockReturnValue(null);
    render(<NotificationSettingsCard canWrite={false} />);
    expect(screen.getByText(/read-only database access/i)).toBeInTheDocument();
  });
});
