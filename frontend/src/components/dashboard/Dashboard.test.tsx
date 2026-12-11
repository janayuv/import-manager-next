import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthProvider } from '@/contexts/AuthContext';
import { emitAppAction, subscribeAppActions, type AppActionEvent } from '@/lib/app-events';
import { DashboardPage } from '@/pages/DashboardPage';
import { aiService } from '@/services/ai-service';
import { cepaService } from '@/services/cepa-service';
import { dashboardService, type DashboardOverview } from '@/services/dashboard-settings-service';
import { backupService } from '@/services/data-ops-service';
import { rodtepService } from '@/services/rodtep-service';
import { shipmentService } from '@/services/shipment-invoice-service';
import {
  buildDashboardSuggestions,
  computeDerivedMetrics,
  formatCompactINR,
  resolveAlertTarget,
} from './dashboard-utils';
import { SuggestionsPanel } from './SuggestionsPanel';

vi.mock('@/services/ai-service', () => ({
  aiService: {
    generateExecutiveBriefing: vi.fn(),
  },
}));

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
      permissions: ['data.read', 'data.write', 'backup.create', 'admin.activity_log'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    }),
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

vi.mock('@/services/data-ops-service', () => ({
  backupService: {
    getBackupHealth: vi.fn(),
  },
}));

vi.mock('@/services/shipment-invoice-service', () => ({
  shipmentService: {
    getTransitShipmentReport: vi.fn(),
  },
}));

vi.mock('@/services/rodtep-service', () => ({
  rodtepService: {
    listScrips: vi.fn(),
  },
}));

vi.mock('@/services/cepa-service', () => ({
  cepaService: {
    getSavingsReport: vi.fn(),
  },
}));

function makeOverview(overrides: Partial<DashboardOverview> = {}): DashboardOverview {
  return {
    financialYear: 'all',
    startDate: '',
    endDate: '',
    availableFys: ['2026-27'],
    kpis: {
      totalSuppliers: 10,
      activeSuppliers: 8,
      totalShipments: 5,
      pendingShipments: 3,
      completedShipments: 2,
      overdueEtaCount: 1,
      shipmentsMissingBoe: 2,
      shipmentsMissingExpense: 1,
      totalInvoices: 5,
      pendingBoes: 1,
      reconciledBoes: 2,
      totalImportValueInr: 1000000,
      totalCustomsDutyInr: 250000,
      totalBasicExpensesInr: 50000,
      totalGrossExpensesInr: 59000,
      openExceptionCount: 1,
      slaBreachCount: 1,
      openIncidentCount: 0,
      overdueInsurancePolicyCount: 0,
      workflowHealthScore: 95.5,
    },
    monthlyTrends: [
      {
        period: '2026-10',
        shipments: 3,
        importValueInr: 1000000,
        customsDutyInr: 250000,
        basicExpensesInr: 50000,
      },
    ],
    supplierBreakdown: [
      {
        supplierId: 'sup-1',
        supplierName: 'Bosch GmbH',
        shipmentCount: 3,
        totalAssessableInr: 1000000,
        totalDutyInr: 250000,
      },
    ],
    statusBreakdown: [{ status: 'in-transit', count: 3 }],
    recentActivity: [],
    alerts: [],
    cacheHit: false,
    generatedAt: '2026-11-29T08:00:00Z',
    lastSnapshotDate: '2026-11-29',
    ...overrides,
  };
}

describe('Executive Dashboard Intelligence & Communication', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('formats Indian currency compactly and resolves legacy /data-ops route', () => {
    expect(formatCompactINR(15000000)).toBe('₹1.50 Cr');
    expect(formatCompactINR(450000)).toBe('₹4.50 L');
    expect(formatCompactINR(32000)).toBe('₹32.0 K');
    expect(formatCompactINR(850)).toBe('₹850');
    expect(resolveAlertTarget('/data-ops')).toBe('/database');
    expect(resolveAlertTarget('/shipments')).toBe('/shipments');
  });

  it('generates prioritized suggestions from real ERP operational gaps', () => {
    const overview = makeOverview();
    const derived = computeDerivedMetrics(overview, [
      {
        id: 'sc-1',
        scripNumber: 'ROD-01',
        scripPortCode: 'INMAA1',
        acquisitionType: 'DIRECT_GENERATION',
        issueDate: '2026-01-01',
        expiryDate: '2026-12-15',
        originalValuePaise: 5000000,
        openingBalancePaise: 5000000,
        preErpUtilizedPaise: 0,
        confirmedUtilizedPaise: 0,
        reversalRecreditPaise: 0,
        confirmedBalancePaise: 5000000,
        pendingAllocatedPaise: 0,
        netAvailablePaise: 5000000,
        status: 'ACTIVE',
        createdAt: '',
        updatedAt: '',
        originalValueInr: 50000,
        confirmedBalInr: 50000,
        pendingAllocInr: 0,
        netAvailableInr: 50000,
        daysToExpiry: 15,
      },
    ]);

    const suggestions = buildDashboardSuggestions({
      overview,
      derived,
      backupHealth: {
        status: 'CRITICAL',
        message: 'No verified backups found',
        lastBackupTime: '',
        hoursSinceLast: 0,
        totalBackups: 0,
        verifiedBackups: 0,
        failedBackups: 0,
      },
      transitReport: null,
      cepaReport: null,
      opsOverview: null,
      systemHealth: null,
      currentCompany: null,
      canWrite: true,
      canBackup: true,
      canOpsCenter: true,
    });

    const ids = suggestions.map((s) => s.id);
    expect(ids).toContain('backup-posture');
    expect(ids).toContain('overdue-eta');
    expect(ids).toContain('ops-exceptions');
    expect(ids).toContain('missing-boe');
    expect(ids).toContain('rodtep-expiring');
  });

  it('generates an urgent overdue-insurance-policy suggestion when overdueInsurancePolicyCount > 0', () => {
    const overviewWithOverdue = makeOverview({
      kpis: {
        ...makeOverview().kpis,
        overdueInsurancePolicyCount: 2,
      },
    });
    const derivedWithOverdue = computeDerivedMetrics(overviewWithOverdue);
    const suggestionsWithOverdue = buildDashboardSuggestions({
      overview: overviewWithOverdue,
      derived: derivedWithOverdue,
      backupHealth: null,
      transitReport: null,
      cepaReport: null,
      opsOverview: null,
      systemHealth: null,
      currentCompany: null,
      canWrite: true,
      canBackup: true,
      canOpsCenter: true,
    });

    const overdueSuggestion = suggestionsWithOverdue.find(
      (s) => s.id === 'overdue-insurance-policy',
    );
    expect(overdueSuggestion).toBeDefined();
    expect(overdueSuggestion?.priority).toBe('urgent');
    expect(overdueSuggestion?.action).toEqual({
      kind: 'navigate',
      path: '/shipments?insuranceFilter=overdue',
    });

    const overviewZero = makeOverview();
    const suggestionsZero = buildDashboardSuggestions({
      overview: overviewZero,
      derived: computeDerivedMetrics(overviewZero),
      backupHealth: null,
      transitReport: null,
      cepaReport: null,
      opsOverview: null,
      systemHealth: null,
      currentCompany: null,
      canWrite: true,
      canBackup: true,
      canOpsCenter: true,
    });
    expect(
      suggestionsZero.find((s) => s.id === 'overdue-insurance-policy'),
    ).toBeUndefined();
  });

  it('supports filtering and dismissing suggestions in SuggestionsPanel', () => {
    const overview = makeOverview();
    const derived = computeDerivedMetrics(overview);
    const suggestions = buildDashboardSuggestions({
      overview,
      derived,
      backupHealth: {
        status: 'CRITICAL',
        message: 'No verified backups found',
        lastBackupTime: '',
        hoursSinceLast: 0,
        totalBackups: 0,
        verifiedBackups: 0,
        failedBackups: 0,
      },
      transitReport: null,
      cepaReport: null,
      opsOverview: null,
      systemHealth: null,
      currentCompany: null,
      canWrite: true,
      canBackup: true,
      canOpsCenter: true,
    });

    const onExec = vi.fn();
    render(
      <MemoryRouter>
        <SuggestionsPanel
          suggestions={suggestions}
          busyActionId={null}
          onExecuteAction={onExec}
        />
      </MemoryRouter>,
    );

    expect(screen.getByText(/Follow up on 1 shipment past ETA/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Priority \(/i }));
    expect(screen.getByText(/Create your first verified encrypted backup/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Run Verified Backup/i }));
    expect(onExec).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole('button', { name: /Dismiss Create your first verified/i }));
    expect(screen.queryByText(/Create your first verified encrypted backup/i)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Restore dismissed/i }));
    expect(screen.getByText(/Create your first verified encrypted backup/i)).toBeInTheDocument();
  });

  it('communicates with AppShell via cross-app action bus from Dashboard triggers', async () => {
    const received: AppActionEvent[] = [];
    const unsub = subscribeAppActions((ev) => received.push(ev));

    vi.mocked(dashboardService.getOverview).mockResolvedValue(makeOverview());
    vi.mocked(backupService.getBackupHealth).mockResolvedValue({
      status: 'HEALTHY',
      message: 'Verified backup active',
      lastBackupTime: '2026-11-29 06:00',
      hoursSinceLast: 2,
      totalBackups: 3,
      verifiedBackups: 3,
      failedBackups: 0,
    });
    vi.mocked(shipmentService.getTransitShipmentReport).mockResolvedValue({
      summary: {
        totalShipments: 5,
        inTransit: 2,
        arrived: 2,
        delayed: 1,
        pending: 0,
        averagePlannedTransit: 18,
      },
      statusBreakdown: [],
      items: [],
    } as any);
    vi.mocked(rodtepService.listScrips).mockResolvedValue([]);
    vi.mocked(cepaService.getSavingsReport).mockResolvedValue({
      kpis: {
        totalCepaBoes: 2,
        totalCepaLines: 4,
        totalAssessableValue: 500000,
        standardBcdTotal: 50000,
        standardSwsTotal: 5000,
        standardDutyTotal: 55000,
        cepaBcdTotal: 0,
        cepaSwsTotal: 0,
        cepaDutyTotal: 0,
        bcdSavings: 50000,
        swsSavings: 5000,
        totalSavings: 55000,
        effectiveStandardBcdRate: 10,
        effectiveCepaBcdRate: 0,
        cooDocumentedBoes: 2,
        cooMissingBoes: 0,
        cooCompliancePercent: 100,
        complianceIssueCount: 0,
        missedOpportunityCount: 0,
        missedOpportunityValueInr: 0,
      },
    } as any);

    render(
      <MemoryRouter>
        <AuthProvider>
          <DashboardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => expect(screen.getByText('8 / 10')).toBeInTheDocument());
    expect(screen.getByText(/Effective Duty/i)).toBeInTheDocument();
    expect(screen.getAllByText('25.0%').length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText(/HEALTHY BACKUPS/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Commands \(Ctrl\+K\)/i }));
    emitAppAction({ type: 'open-shortcuts' });

    expect(received.map((r) => r.type)).toEqual([
      'open-command-palette',
      'open-shortcuts',
    ]);
    unsub();

    vi.mocked(aiService.generateExecutiveBriefing).mockResolvedValue({
      title: 'Daily Import Digest',
      summary: '5 shipments active with 2 pending BOEs.',
      bullets: ['1 shipment past ETA needs follow-up.'],
      focusAction: 'Clear pending BOE filings.',
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
      cached: false,
    });

    fireEvent.click(screen.getByRole('button', { name: /AI Briefing/i }));
    await waitFor(() =>
      expect(screen.getByText('Daily Import Digest')).toBeInTheDocument(),
    );
    expect(screen.getByText(/Clear pending BOE filings\./)).toBeInTheDocument();
  });
});
