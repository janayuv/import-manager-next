import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SecurityCenterPage } from '@/pages/admin/SecurityCenterPage';
import { securityService } from '@/services/security-service';

vi.mock('qrcode', () => ({
  default: {
    toDataURL: vi.fn().mockResolvedValue('data:image/png;base64,MOCKQR'),
  },
}));

vi.mock('@/contexts/AuthContext', () => ({
  useAuth: () => ({
    session: {
      sessionId: 'sess-1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['security.session_read', 'security.change_password', 'security.lockout_manage'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    },
  }),
}));

vi.mock('@/services/security-service', () => ({
  securityService: {
    getSecurityDashboardMetrics: vi.fn(),
    getSecurityTrendSeries: vi.fn(),
    getSecuritySettings: vi.fn(),
    getActiveSessions: vi.fn(),
    getLockoutStatus: vi.fn(),
    getAllLockoutStatuses: vi.fn(),
    resetAccountLockout: vi.fn(),
    getRecentAuthEvents: vi.fn(),
    updateSecuritySettings: vi.fn(),
    terminateSessionForAdmin: vi.fn(),
    changePassword: vi.fn(),
    getTOTPStatus: vi.fn(),
    beginTOTPSetup: vi.fn(),
    confirmTOTPSetup: vi.fn(),
    regenerateRecoveryCodes: vi.fn(),
    disableTOTP: vi.fn(),
  },
}));

describe('SecurityCenterPage Google Authenticator & Labeled Lockouts', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(securityService.getSecurityDashboardMetrics).mockResolvedValue({
      activeSessions: 1,
      lockedAccounts: 0,
      resetLockedAccounts: 1,
      failedLogins24h: 2,
      totalUsersWithRoles: 1,
      policyVersion: 1,
    });
    vi.mocked(securityService.getSecurityTrendSeries).mockResolvedValue([]);
    vi.mocked(securityService.getSecuritySettings).mockResolvedValue({
      idleTimeoutMinutes: 30,
      lockoutThreshold: 5,
      lockoutWindowMinutes: 15,
      lockoutDurationMinutes: 30,
      passwordHistoryDepth: 5,
      policyVersion: 1,
    });
    vi.mocked(securityService.getActiveSessions).mockResolvedValue([]);
    vi.mocked(securityService.getLockoutStatus).mockResolvedValue({
      userId: 'admin',
      isLocked: false,
      failureCount: 0,
      threshold: 5,
      remainingSecs: 0,
    });
    vi.mocked(securityService.getAllLockoutStatuses).mockResolvedValue([
      {
        scope: 'login',
        label: 'admin (Sign-in)',
        status: {
          userId: 'admin',
          isLocked: false,
          failureCount: 0,
          threshold: 5,
          remainingSecs: 0,
        },
      },
      {
        scope: 'password_reset',
        label: 'admin (Password Reset)',
        status: {
          userId: 'totp_reset:admin',
          isLocked: true,
          failureCount: 5,
          threshold: 5,
          lockedUntil: '2026-12-08T16:00:00Z',
          remainingSecs: 600,
        },
      },
    ]);
    vi.mocked(securityService.getRecentAuthEvents).mockResolvedValue([]);
  });

  it('requires current password, verifies TOTP, and blocks finishing until recovery codes checkbox is ticked', async () => {
    vi.mocked(securityService.getTOTPStatus).mockResolvedValue({
      enabled: false,
      remainingRecoveryCodes: 0,
    });
    vi.mocked(securityService.beginTOTPSetup).mockResolvedValue({
      secret: 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP',
      otpauthUrl: 'otpauth://totp/Import%20Manager:admin?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP',
      expiresAt: '2026-12-08T15:10:00Z',
    });
    vi.mocked(securityService.confirmTOTPSetup).mockResolvedValue([
      'ABCD-EFGH-IJKL',
      'MNOP-QRST-UVWX',
      '1111-2222-3333',
      '4444-5555-6666',
      '7777-8888-9999',
      'AAAA-BBBB-CCCC',
      'DDDD-EEEE-FFFF',
      'GGGG-HHHH-JJJJ',
    ]);

    render(<SecurityCenterPage />);

    await waitFor(() => {
      expect(screen.getByText(/Password Recovery \(Google Authenticator\)/i)).toBeInTheDocument();
    });

    // Labeled lockouts are displayed clearly
    expect(screen.getByText('admin (Sign-in)')).toBeInTheDocument();
    expect(screen.getByText('admin (Password Reset)')).toBeInTheDocument();

    // Start setup with current password
    fireEvent.click(screen.getByRole('button', { name: /Setup Google Authenticator/i }));
    fireEvent.change(screen.getByLabelText(/Verify Current Password/i), { target: { value: 'Admin!Pass#2026' } });
    fireEvent.click(screen.getByRole('button', { name: /Generate QR Code/i }));

    await waitFor(() => {
      expect(securityService.beginTOTPSetup).toHaveBeenCalledWith('Admin!Pass#2026');
      expect(screen.getByAltText(/Google Authenticator QR Code/i)).toBeInTheDocument();
      expect(screen.getByText('JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP')).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText(/6-Digit Verification Code/i), { target: { value: '123456' } });
    fireEvent.click(screen.getByRole('button', { name: /Verify & Enable/i }));

    await waitFor(() => {
      expect(securityService.confirmTOTPSetup).toHaveBeenCalledWith('123456');
      expect(screen.getByText('ABCD-EFGH-IJKL')).toBeInTheDocument();
    });

    // Done button MUST remain disabled until "I have saved my recovery codes" is checked
    const doneBtn = screen.getByRole('button', { name: /Done/i });
    expect(doneBtn).toBeDisabled();

    fireEvent.click(screen.getByLabelText(/I have saved my recovery codes/i));
    expect(doneBtn).toBeEnabled();
  });

  it('shows low recovery codes warning when 2 or fewer codes remain', async () => {
    vi.mocked(securityService.getTOTPStatus).mockResolvedValue({
      enabled: true,
      confirmedAt: '2026-12-08T10:00:00Z',
      remainingRecoveryCodes: 2,
    });

    render(<SecurityCenterPage />);

    await waitFor(() => {
      expect(screen.getByText(/Only 2 recovery codes remaining/i)).toBeInTheDocument();
    });
  });

  it('emits security-policy-updated after updateSecuritySettings succeeds', async () => {
    vi.mocked(securityService.getTOTPStatus).mockResolvedValue({
      enabled: false,
      remainingRecoveryCodes: 0,
    });
    vi.mocked(securityService.updateSecuritySettings).mockResolvedValue({
      idleTimeoutMinutes: 5,
      lockoutThreshold: 5,
      lockoutWindowMinutes: 15,
      lockoutDurationMinutes: 30,
      passwordHistoryDepth: 5,
      policyVersion: 2,
    });

    const { subscribeAppActions } = await import('@/lib/app-events');
    const received: string[] = [];
    const unsub = subscribeAppActions((action) => {
      received.push(action.type);
    });

    render(<SecurityCenterPage />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Save Security Policy/i })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Save Security Policy/i }));

    await waitFor(() => {
      expect(securityService.updateSecuritySettings).toHaveBeenCalled();
      expect(received).toContain('security-policy-updated');
    });
    unsub();
  });
});
