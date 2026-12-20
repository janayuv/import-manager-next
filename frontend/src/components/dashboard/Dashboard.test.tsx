import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthProvider } from '@/contexts/AuthContext';
import { emitAppAction, subscribeAppActions, type AppActionEvent } from '@/lib/app-events';
import { DashboardPage } from '@/pages/DashboardPage';
import { aiService } from '@/services/ai-service';
import { cepaService } from '@/services/cepa-service';
import { dashboardService, type DashboardActionQueues, type DashboardOverview } from '@/services/dashboard-settings-service';
import { backupService } from '@/services/data-ops-service';
import { gmailAgentService } from '@/services/gmail-agent-service';
import { rodtepService } from '@/services/rodtep-service';
import { shipmentService } from '@/services/shipment-invoice-service';
import { tallyService } from '@/services/tally-service';
import {
  buildDashboardSuggestions,
  computeDerivedMetrics,
  formatCompactINR,
  getPendingTallyExpenseRows,
  getPendingTallyShipmentRows,
  resolveAlertTarget,
} from './dashboard-utils';
import { SuggestionsPanel } from './SuggestionsPanel';

vi.mock('@/services/ai-service', () => ({
  aiService: {
    getSettings: vi.fn(),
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
    getActionQueues: vi.fn(),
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

vi.mock('@/services/tally-service', () => ({
  FINISHED_ENTRY_STATUSES: new Set(['PUSHED', 'MANUAL_DONE']),
  tallyService: {
    listEligibleShipments: vi.fn(),
    listEligibleExpenseInvoices: vi.fn(),
  },
}));

vi.mock('@/services/gmail-agent-service', () => ({
  gmailAgentService: {
    getPendingCount: vi.fn(),
  },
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

function makeActionQueues(): DashboardActionQueues {
  return {
    generatedAt: '2026-12-20T08:00:00Z',
    overdueEtaCount: 1,
    arrivingThisWeek: [
      {
        shipmentId: 'sh-arr-1',
        invoiceNumber: 'INV-OVD-1',
        supplierName: 'Bosch GmbH',
        shipmentMode: 'SEA',
        blAwbNumber: 'BL-999',
        eta: '2026-12-18',
        daysUntilEta: -2,
        isOverdue: true,
        status: 'in-transit',
      },
      {
        shipmentId: 'sh-arr-2',
        invoiceNumber: 'INV-WK-2',
        supplierName: 'Festo AG',
        shipmentMode: 'AIR',
        blAwbNumber: 'AWB-123',
        eta: '2026-12-23',
        daysUntilEta: 3,
        isOverdue: false,
        status: 'in-transit',
      },
    ],
    deliveredMissingExpenses: [
      {
        shipmentId: 'sh-del-1',
        invoiceNumber: 'INV-NOEXP-1',
        supplierName: 'SMC Corp',
        deliveryDate: '2026-12-12',
        daysSinceDelivery: 8,
        beNumber: '4455667',
        status: 'delivered',
      },
    ],
    boeDoneDeliveryPending: [
      {
        shipmentId: 'sh-boe-1',
        invoiceNumber: 'INV-BOEDONE-1',
        supplierName: 'OMRON Corp',
        beNumber: '7788990',
        boeCompletedDate: '2026-12-14',
        daysSinceBoe: 6,
        status: 'in-warehouse',
        eta: '2026-12-10',
      },
    ],
  };
}

describe('Executive Dashboard Intelligence & Communication', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(dashboardService.getActionQueues).mockResolvedValue(makeActionQueues());
    vi.mocked(tallyService.listEligibleShipments).mockResolvedValue([]);
    vi.mocked(tallyService.listEligibleExpenseInvoices).mockResolvedValue([]);
    vi.mocked(gmailAgentService.getPendingCount).mockResolvedValue({
      needsActionTotal: 3,
    } as any);
    vi.mocked(aiService.getSettings).mockResolvedValue({ enabled: true } as any);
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

  it('expands SuggestionsPanel when more than 6 suggestions exist', () => {
    const overview = makeOverview({
      kpis: {
        ...makeOverview().kpis,
        overdueInsurancePolicyCount: 2,
      },
    });
    const derived = computeDerivedMetrics(overview, [
      {
        id: 'sc-1',
        scripNumber: 'ROD-01',
        scripPortCode: 'INMAA1',
        acquisitionType: 'DIRECT_GENERATION',
        issueDate: '2026-01-01',
        expiryDate: '2026-12-30',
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
        daysToExpiry: 10,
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
    expect(suggestions.length).toBeGreaterThan(6);

    render(
      <MemoryRouter>
        <SuggestionsPanel
          suggestions={suggestions}
          busyActionId={null}
          onExecuteAction={vi.fn()}
        />
      </MemoryRouter>,
    );

    const expandBtn = screen.getByRole('button', {
      name: new RegExp(`Show all ${suggestions.length} suggestions`, 'i'),
    });
    expect(expandBtn).toBeInTheDocument();
    fireEvent.click(expandBtn);
    expect(screen.getByRole('button', { name: /Show fewer/i })).toBeInTheDocument();
  });

  it('filters Tally BOE voucher and Purchase Invoice pending rows accurately', () => {
    const expRows = getPendingTallyExpenseRows([
      {
        expenseInvoiceId: 'e1',
        isLegacy: false,
        billStatus: 'PUSHED',
        isPaidByClearingAgent: false,
        chaStatus: '',
        changedAfterPush: false,
      } as any,
      {
        expenseInvoiceId: 'e2',
        isLegacy: false,
        billStatus: '',
        isPaidByClearingAgent: false,
        chaStatus: '',
        changedAfterPush: false,
      } as any,
      {
        expenseInvoiceId: 'e3',
        isLegacy: true,
        billStatus: '',
        isPaidByClearingAgent: false,
        chaStatus: '',
        changedAfterPush: false,
      } as any,
    ]);
    expect(expRows.map((r) => r.expenseInvoiceId)).toEqual(['e2']);

    const shipRows = [
      {
        shipmentId: 's1',
        boeStatus: 'PUSHED',
        invoiceStatus: '',
        boeChangedAfterPush: false,
        invoiceChangedAfterPush: false,
        changedAfterPush: false,
      } as any,
      {
        shipmentId: 's2',
        boeStatus: '',
        invoiceStatus: 'MANUAL_DONE',
        boeChangedAfterPush: false,
        invoiceChangedAfterPush: false,
        changedAfterPush: false,
      } as any,
      {
        shipmentId: 's3',
        boeStatus: 'PUSHED',
        invoiceStatus: 'PUSHED',
        boeChangedAfterPush: false,
        invoiceChangedAfterPush: false,
        changedAfterPush: false,
      } as any,
    ];
    expect(getPendingTallyShipmentRows(shipRows, 'all').map((r) => r.shipmentId)).toEqual(['s1', 's2']);
    expect(getPendingTallyShipmentRows(shipRows, 'boe').map((r) => r.shipmentId)).toEqual(['s2']);
    expect(getPendingTallyShipmentRows(shipRows, 'invoice').map((r) => r.shipmentId)).toEqual(['s1']);
  });

  it('renders 5 Daily Action Desk queues, sub-filters BOE/Invoice, and launches AI Copilot', async () => {
    const received: AppActionEvent[] = [];
    const unsub = subscribeAppActions((ev) => received.push(ev));

    vi.mocked(dashboardService.getOverview).mockResolvedValue(makeOverview());
    vi.mocked(tallyService.listEligibleExpenseInvoices).mockResolvedValue([
      {
        expenseInvoiceId: 'exp-1',
        shipmentId: 'sh-1',
        shipmentInvoiceNo: 'INV-EXP-1',
        serviceProviderName: 'DHL Logistics',
        invoiceNo: 'DHL-100',
        grossAmountInr: 45000,
        isLegacy: false,
        eligible: true,
        needsMapping: true,
        billStatus: '',
        chaStatus: '',
        isPaidByClearingAgent: false,
        changedAfterPush: false,
      } as any,
    ]);
    vi.mocked(tallyService.listEligibleShipments).mockResolvedValue([
      {
        shipmentId: 'sh-boe-only',
        invoiceNumber: 'INV-TALLY-BOE',
        supplierName: 'Bosch GmbH',
        beNumber: '1112223',
        beDate: '2026-12-10',
        invoiceAmountInr: 200000,
        customsDutyTotalInr: 40000,
        boeStatus: '',
        invoiceStatus: 'PUSHED',
        boeChangedAfterPush: false,
        invoiceChangedAfterPush: false,
        changedAfterPush: false,
        eligible: true,
      } as any,
      {
        shipmentId: 'sh-inv-only',
        invoiceNumber: 'INV-TALLY-INV',
        supplierName: 'Festo AG',
        beNumber: '4445556',
        beDate: '2026-12-11',
        invoiceAmountInr: 300000,
        customsDutyTotalInr: 60000,
        boeStatus: 'PUSHED',
        invoiceStatus: '',
        boeChangedAfterPush: false,
        invoiceChangedAfterPush: false,
        changedAfterPush: false,
        eligible: true,
      } as any,
    ]);

    render(
      <MemoryRouter>
        <AuthProvider>
          <DashboardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    // Queue 1 default visible
    await waitFor(() => expect(screen.getByText('INV-OVD-1')).toBeInTheDocument());
    expect(screen.getByText('INV-WK-2')).toBeInTheDocument();

    // Queue 2
    fireEvent.click(screen.getByRole('button', { name: /Delivered · No Expenses/i }));
    expect(screen.getByText('INV-NOEXP-1')).toBeInTheDocument();

    // Queue 3
    fireEvent.click(screen.getByRole('button', { name: /Expenses → Tally/i }));
    expect(screen.getByText('DHL Logistics')).toBeInTheDocument();
    expect(screen.getByText('Needs Mapping')).toBeInTheDocument();

    // Queue 4 with BOE Voucher & Purchase Invoice sub-filters
    fireEvent.click(screen.getByRole('button', { name: /BOE \+ Inv → Tally/i }));
    expect(screen.getByText('INV-TALLY-BOE')).toBeInTheDocument();
    expect(screen.getByText('INV-TALLY-INV')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /BOE Voucher \(1\)/i }));
    expect(screen.getByText('INV-TALLY-BOE')).toBeInTheDocument();
    expect(screen.queryByText('INV-TALLY-INV')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Purchase Invoice \(1\)/i }));
    expect(screen.getByText('INV-TALLY-INV')).toBeInTheDocument();
    expect(screen.queryByText('INV-TALLY-BOE')).not.toBeInTheDocument();

    // Queue 5
    fireEvent.click(screen.getByRole('button', { name: /BOE Done · No Delivery/i }));
    expect(screen.getByText('INV-BOEDONE-1')).toBeInTheDocument();

    // Inline Ask AI Copilot bar emits open-copilot event
    const askInput = screen.getByLabelText('Ask AI Copilot');
    fireEvent.change(askInput, { target: { value: 'Indha vaaram varra shipments enna?' } });
    fireEvent.click(screen.getByRole('button', { name: /Ask Copilot/i }));

    expect(received).toEqual([
      {
        type: 'open-copilot',
        prompt: 'Indha vaaram varra shipments enna?',
        autoSend: true,
      },
    ]);
    unsub();
  });

  it('communicates with AppShell via cross-app action bus from Executive Analytics tab', async () => {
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
      <MemoryRouter initialEntries={['/?tab=analytics']}>
        <AuthProvider>
          <DashboardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => expect(screen.getByText('8 / 10')).toBeInTheDocument());
    expect(screen.getByText(/Effective Duty/i)).toBeInTheDocument();
    expect(screen.getAllByText('25.0%').length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText(/HEALTHY BACKUPS/i)).toBeInTheDocument();

    // Switch chart mode to Expenses & Vol (dual-axis ComposedChart)
    fireEvent.click(screen.getByRole('button', { name: /Expenses & Vol/i }));
    expect(screen.getByText(/Basic import expenses vs monthly shipment throughput/i)).toBeInTheDocument();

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
