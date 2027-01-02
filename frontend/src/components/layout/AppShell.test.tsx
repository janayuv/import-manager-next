import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AppShell } from '@/components/layout/AppShell';
import { AuthProvider } from '@/contexts/AuthContext';
import { emitAppAction } from '@/lib/app-events';
import { gmailAgentService } from '@/services/gmail-agent-service';
import { insuranceService } from '@/services/insurance-service';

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
    }),
    getMySession: vi.fn().mockResolvedValue({
      sessionId: 's1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    }),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/app-service', () => ({
  reportActivity: vi.fn().mockResolvedValue(undefined),
  trimMemory: vi.fn().mockResolvedValue(undefined),
  openExternalURL: vi.fn().mockResolvedValue(undefined),
  getAppStatusInfo: vi.fn().mockResolvedValue({
    appVersion: '2.9.1',
    dbPath: '',
    dbSizeBytes: 0,
    isEncrypted: true,
    companyId: 'comp_default',
  }),
  listCompanies: vi.fn().mockResolvedValue([]),
}));

vi.mock('@/services/company-service', () => ({
  companyService: {
    listCompanies: vi.fn().mockResolvedValue([]),
    getActiveCompany: vi.fn().mockResolvedValue(null),
  },
}));

vi.mock('@/services/gmail-agent-service', () => ({
  gmailAgentService: {
    getPendingCount: vi.fn(),
    listPendingAttachmentPreps: vi.fn().mockResolvedValue([]),
  },
}));

vi.mock('@/services/insurance-service', () => ({
  insuranceService: {
    getOverdueCount: vi.fn(),
  },
}));

describe('AppShell overdue insurance badge', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    vi.mocked(gmailAgentService.getPendingCount).mockResolvedValue({
      pendingReview: 0,
      needsMasterData: 0,
      needsActionTotal: 0,
      pendingPrepEmails: 0,
      approvedCount: 0,
      rejectedCount: 0,
      ignoredCount: 0,
      obsoleteCount: 0,
    });
  });

  it('fetches insuranceService.getOverdueCount(), renders badge on Shipments, and refreshes on insurance-updated', async () => {
    vi.mocked(insuranceService.getOverdueCount)
      .mockResolvedValueOnce(2)
      .mockResolvedValueOnce(4)
      .mockResolvedValueOnce(0);

    render(
      <MemoryRouter>
        <AuthProvider>
          <AppShell />
        </AuthProvider>
      </MemoryRouter>,
    );

    const importShipmentBtn = await screen.findByRole('button', { name: /Import Shipment/i });
    expect(importShipmentBtn).toHaveAttribute('aria-expanded', 'false');

    await waitFor(() => {
      expect(insuranceService.getOverdueCount).toHaveBeenCalledTimes(1);
      expect(screen.getByLabelText(/2 overdue insurance polic/i)).toHaveTextContent('2');
    });

    fireEvent.click(importShipmentBtn);
    await waitFor(() => {
      expect(screen.getByRole('menuitem', { name: /Shipments/i })).toBeInTheDocument();
      expect(screen.getByLabelText(/2 overdue insurance polic/i)).toHaveTextContent('2');
    });

    act(() => {
      emitAppAction({ type: 'insurance-updated' });
    });

    await waitFor(() => {
      expect(insuranceService.getOverdueCount).toHaveBeenCalledTimes(2);
      expect(screen.getByLabelText(/4 overdue insurance polic/i)).toHaveTextContent('4');
    });

    act(() => {
      emitAppAction({ type: 'insurance-updated' });
    });

    await waitFor(() => {
      expect(insuranceService.getOverdueCount).toHaveBeenCalledTimes(3);
      expect(screen.queryByLabelText(/overdue insurance polic/i)).not.toBeInTheDocument();
    });
  });

  it('shows Monthly Import Report link under Expenses & Reports pointing to /reports/monthly-imports', async () => {
    vi.mocked(insuranceService.getOverdueCount).mockResolvedValue(0);
    render(
      <MemoryRouter>
        <AuthProvider>
          <AppShell />
        </AuthProvider>
      </MemoryRouter>,
    );

    const groupBtn = await screen.findByRole('button', { name: /Expenses & Reports/i });
    fireEvent.click(groupBtn);

    const link = await screen.findByRole('menuitem', { name: /Monthly Import Report/i });
    expect(link).toHaveAttribute('href', '/reports/monthly-imports');
  });

  it('shows Monthly Expense Report link under Expenses & Reports pointing to /reports/monthly-expenses', async () => {
    vi.mocked(insuranceService.getOverdueCount).mockResolvedValue(0);
    render(
      <MemoryRouter>
        <AuthProvider>
          <AppShell />
        </AuthProvider>
      </MemoryRouter>,
    );

    const groupBtn = await screen.findByRole('button', { name: /Expenses & Reports/i });
    fireEvent.click(groupBtn);

    const link = await screen.findByRole('menuitem', { name: /Monthly Expense Report/i });
    expect(link).toHaveAttribute('href', '/reports/monthly-expenses');
  });

  it('renders top menu bar without sidebar, supports hover-switch & Escape, Admin grouped sections, density toggle, and account menu', async () => {
    vi.mocked(insuranceService.getOverdueCount).mockResolvedValue(0);
    render(
      <MemoryRouter>
        <AuthProvider>
          <AppShell />
        </AuthProvider>
      </MemoryRouter>,
    );

    expect(screen.queryByRole('complementary', { name: 'Sidebar' })).not.toBeInTheDocument();
    const nav = await screen.findByRole('navigation', { name: 'Primary navigation' });
    expect(within(nav).getByRole('link', { name: 'Dashboard' })).toBeInTheDocument();

    for (const menuLabel of [
      'Import Shipment',
      'Procurement',
      'Customs',
      'Expenses & Reports',
      'Master Data',
      'Tally Prime',
      'Admin',
    ]) {
      expect(within(nav).getByRole('button', { name: new RegExp(menuLabel, 'i') })).toBeInTheDocument();
    }

    // Click Customs -> hover-switch to Master Data -> Escape closes
    const customsBtn = within(nav).getByRole('button', { name: /Customs/i });
    const masterDataBtn = within(nav).getByRole('button', { name: /Master Data/i });
    fireEvent.click(customsBtn);
    expect(customsBtn).toHaveAttribute('aria-expanded', 'true');
    expect(within(nav).getByRole('menuitem', { name: /BOE Entry/i })).toBeInTheDocument();

    fireEvent.mouseEnter(masterDataBtn);
    expect(masterDataBtn).toHaveAttribute('aria-expanded', 'true');
    expect(customsBtn).toHaveAttribute('aria-expanded', 'false');
    expect(within(nav).getByRole('menuitem', { name: /Suppliers/i })).toBeInTheDocument();

    fireEvent.keyDown(masterDataBtn, { key: 'Escape' });
    expect(masterDataBtn).toHaveAttribute('aria-expanded', 'false');

    // Admin dropdown shows Data & System items (Settings is always visible)
    const adminBtn = within(nav).getByRole('button', { name: /Admin/i });
    fireEvent.click(adminBtn);
    expect(within(nav).getByRole('menuitem', { name: /Settings/i })).toBeInTheDocument();

    // Density toggle button & Ctrl+B
    const densityBtn = screen.getByRole('button', { name: /Toggle compact density/i });
    const initialDensity = document.documentElement.getAttribute('data-density');
    fireEvent.click(densityBtn);
    const toggledDensity = initialDensity === 'compact' ? 'comfortable' : 'compact';
    expect(document.documentElement.getAttribute('data-density')).toBe(toggledDensity);
    expect(window.localStorage.getItem('im_ui_density')).toBe(toggledDensity);

    fireEvent.keyDown(window, { key: 'b', ctrlKey: true });
    expect(document.documentElement.getAttribute('data-density')).toBe(initialDensity);

    // Account menu opens with Updates, Shortcuts, and Sign Out
    const accountBtn = screen.getByRole('button', { name: /Account menu/i });
    fireEvent.click(accountBtn);
    expect(screen.getByRole('menuitem', { name: /Check for Updates/i })).toBeInTheDocument();
    expect(screen.getByRole('menuitem', { name: /Keyboard Shortcuts/i })).toBeInTheDocument();
    expect(screen.getByRole('menuitem', { name: /Sign Out/i })).toBeInTheDocument();
  });
});
