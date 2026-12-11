import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { subscribeAppActions } from '@/lib/app-events';
import { SettingsPage } from '@/pages/SettingsPage';
import { settingsService } from '@/services/dashboard-settings-service';
import { insuranceService, type OpenCoverConfig } from '@/services/insurance-service';
import { securityService } from '@/services/security-service';

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn().mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
    }),
    getMySession: vi.fn(),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/dashboard-settings-service', () => ({
  dashboardService: {
    getOverview: vi.fn(),
    invalidateCache: vi.fn(),
    rebuildDailySnapshot: vi.fn(),
  },
  settingsService: {
    getProfile: vi.fn(),
    saveProfile: vi.fn(),
    resetModuleDefaults: vi.fn(),
  },
  applyThemeProfile: vi.fn(),
}));

vi.mock('@/services/insurance-service', () => ({
  insuranceService: {
    getConfig: vi.fn(),
    saveConfig: vi.fn(),
  },
}));

const mockProfile = {
  schemaVersion: 1,
  theme: 'default',
  mode: 'light',
  lineTotalDecimals: 2,
  invoiceTotalDecimals: 2,
  numberFormat: 'en-IN',
  dateFormat: 'DD/MM/YYYY',
  textFormat: 'preserve',
  modules: {
    shipment: {
      visibleFields: [],
      itemsPerPage: 10,
      decimalPrecision: 2,
      dateFormat: 'DD/MM/YYYY',
      fieldCases: { shipmentType: 'uppercase' },
    },
  },
  updatedAt: '2026-12-11T08:00:00Z',
};

const defaultOpenCoverConfig: OpenCoverConfig = {
  openCoverPolicyNumber: '',
  agentName: '',
  agentEmail: '',
  agentCc: '',
  defaultLocationTo: '',
  defaultPortOfDischarge: '',
  defaultPackaging: '',
  policyReminderDays: 7,
};

describe('SettingsPage — Open Cover Insurance Policy & Agent card', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 's1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write', 'data.delete'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });
    vi.mocked(settingsService.getProfile).mockResolvedValue(mockProfile);
    vi.mocked(insuranceService.getConfig).mockResolvedValue(defaultOpenCoverConfig);
    vi.mocked(insuranceService.saveConfig).mockImplementation(async (cfg) => cfg);
  });

  it('loads Open Cover defaults and saves updated insurance settings', async () => {
    const events: string[] = [];
    const unsubscribe = subscribeAppActions((action) => {
      events.push(action.type);
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <SettingsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() =>
      expect(screen.getByText(/Open Cover Insurance Policy & Agent/i)).toBeInTheDocument(),
    );

    const policyInput = screen.getByLabelText(/Open Cover Policy No\./i);
    const agentNameInput = screen.getByLabelText(/Agent Name/i);
    const agentEmailInput = screen.getByLabelText(/Agent Email/i);
    const agentCcInput = screen.getByLabelText(/Agent CC/i);
    const packagingInput = screen.getByLabelText(/Default Packaging/i);
    const locationToInput = screen.getByLabelText(/Default Location To/i);
    const portInput = screen.getByLabelText(/Default Port of Discharge/i);
    const reminderInput = screen.getByLabelText(/Policy Reminder Days/i);

    expect(reminderInput).toHaveValue(7);

    fireEvent.change(policyInput, { target: { value: 'OC-2026-001' } });
    fireEvent.change(agentNameInput, { target: { value: 'Asha Marine Brokers' } });
    fireEvent.change(agentEmailInput, { target: { value: 'marine@ashabrokers.in' } });
    fireEvent.change(agentCcInput, { target: { value: 'ops@company.in' } });
    fireEvent.change(packagingInput, { target: { value: 'Sea Worthy Wooden Boxes' } });
    fireEvent.change(locationToInput, { target: { value: 'Chennai Plant' } });
    fireEvent.change(portInput, { target: { value: 'Chennai Sea Port' } });
    fireEvent.change(reminderInput, { target: { value: '10' } });

    fireEvent.click(screen.getByRole('button', { name: /Save Insurance Settings/i }));

    await waitFor(() =>
      expect(insuranceService.saveConfig).toHaveBeenCalledWith({
        openCoverPolicyNumber: 'OC-2026-001',
        agentName: 'Asha Marine Brokers',
        agentEmail: 'marine@ashabrokers.in',
        agentCc: 'ops@company.in',
        defaultPackaging: 'Sea Worthy Wooden Boxes',
        defaultLocationTo: 'Chennai Plant',
        defaultPortOfDischarge: 'Chennai Sea Port',
        policyReminderDays: 10,
      }),
    );
    expect(events).toContain('insurance-updated');
    unsubscribe();
  });

  it('normalizes policyReminderDays to 7 if set below 1', async () => {
    render(
      <MemoryRouter>
        <AuthProvider>
          <SettingsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() =>
      expect(screen.getByText(/Open Cover Insurance Policy & Agent/i)).toBeInTheDocument(),
    );

    const reminderInput = screen.getByLabelText(/Policy Reminder Days/i);
    fireEvent.change(reminderInput, { target: { value: '0' } });
    fireEvent.blur(reminderInput);
    expect(reminderInput).toHaveValue(7);

    fireEvent.change(reminderInput, { target: { value: '-2' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Insurance Settings/i }));

    await waitFor(() =>
      expect(insuranceService.saveConfig).toHaveBeenCalledWith(
        expect.objectContaining({ policyReminderDays: 7 }),
      ),
    );
  });

  it('disables Open Cover fields and hides Save Insurance Settings for read-only users', async () => {
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 's2',
      userId: 'viewer',
      username: 'viewer',
      role: 'viewer',
      permissions: ['data.read'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <SettingsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() =>
      expect(screen.getByText(/Open Cover Insurance Policy & Agent/i)).toBeInTheDocument(),
    );

    expect(screen.getByLabelText(/Open Cover Policy No\./i)).toBeDisabled();
    expect(screen.getByLabelText(/Agent Name/i)).toBeDisabled();
    expect(screen.getByLabelText(/Agent Email/i)).toBeDisabled();
    expect(screen.getByLabelText(/Policy Reminder Days/i)).toBeDisabled();
    expect(
      screen.queryByRole('button', { name: /Save Insurance Settings/i }),
    ).not.toBeInTheDocument();
  });

  it('shows error banner, blocks inputs/save when getConfig fails, and recovers on Retry', async () => {
    vi.mocked(insuranceService.getConfig)
      .mockRejectedValueOnce(new Error('database connection failed'))
      .mockResolvedValueOnce({
        ...defaultOpenCoverConfig,
        openCoverPolicyNumber: 'OC-RETRY-001',
        agentName: 'Recovered Broker',
      });

    render(
      <MemoryRouter>
        <AuthProvider>
          <SettingsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() =>
      expect(screen.getByRole('alert')).toHaveTextContent(/database connection failed/i),
    );

    expect(screen.getByLabelText(/Open Cover Policy No\./i)).toBeDisabled();
    expect(screen.getByLabelText(/Agent Name/i)).toBeDisabled();
    expect(screen.getByLabelText(/Policy Reminder Days/i)).toBeDisabled();
    expect(screen.getByRole('button', { name: /Save Insurance Settings/i })).toBeDisabled();
    expect(insuranceService.saveConfig).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: /Retry/i }));

    await waitFor(() =>
      expect(screen.getByLabelText(/Open Cover Policy No\./i)).toHaveValue('OC-RETRY-001'),
    );
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(screen.getByLabelText(/Open Cover Policy No\./i)).toBeEnabled();
    expect(screen.getByRole('button', { name: /Save Insurance Settings/i })).toBeEnabled();
  });
});
