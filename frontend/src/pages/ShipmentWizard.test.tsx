import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { toast } from 'sonner';
import { AuthProvider } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { ShipmentWizardPage } from '@/pages/ShipmentWizardPage';
import { securityService } from '@/services/security-service';
import { expenseService } from '@/services/expense-service';
import { optionsService, supplierService } from '@/services/master-service';
import { tallyService } from '@/services/tally-service';
import {
  shipmentWizardService,
  type ShipmentWizardState,
  type ShipmentWizardSummary,
} from '@/services/shipment-wizard-service';

vi.mock('../../bindings/github.com/janayuv/import-manager-next/backend/services/shipment_wizard/service.js', () => ({}));
vi.mock('../../bindings/github.com/janayuv/import-manager-next/backend/services/tally/controlservice.js', () => ({}));

vi.mock('@/components/tally/TallyVoucherPreviewDialog', () => ({
  TallyVoucherPreviewDialog: ({
    open,
    shipmentId,
    onMutated,
  }: {
    open: boolean;
    shipmentId: string | null;
    onMutated?: () => void;
  }) =>
    open ? (
      <div data-testid="mock-tally-voucher-dialog">
        <span>VoucherDialog:{shipmentId}</span>
        <button type="button" onClick={() => onMutated?.()}>
          Trigger Voucher Mutated
        </button>
      </div>
    ) : null,
}));

vi.mock('@/components/tally/TallyExpensePreviewDialog', () => ({
  TallyExpensePreviewDialog: ({
    open,
    expenseInvoiceId,
    onMutated,
  }: {
    open: boolean;
    expenseInvoiceId: string | null;
    onMutated?: () => void;
  }) =>
    open ? (
      <div data-testid="mock-tally-expense-dialog">
        <span>ExpenseDialog:{expenseInvoiceId}</span>
        <button type="button" onClick={() => onMutated?.()}>
          Trigger Expense Mutated
        </button>
      </div>
    ) : null,
}));

vi.mock('@/components/tally/TallyBatchExpensePreviewDialog', () => ({
  TallyBatchExpensePreviewDialog: ({
    open,
    items,
    onMutated,
  }: {
    open: boolean;
    items: Array<{ row: { expenseInvoiceId: string } }>;
    onMutated?: () => void;
  }) =>
    open ? (
      <div data-testid="mock-tally-batch-dialog">
        <span>BatchDialog:{items.map((i) => i.row.expenseInvoiceId).join(',')}</span>
        <button type="button" onClick={() => onMutated?.()}>
          Trigger Batch Mutated
        </button>
      </div>
    ) : null,
}));

vi.mock('@/contexts/CompanyContext', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/contexts/CompanyContext')>();
  return {
    ...actual,
    useCompany: vi.fn(),
  };
});

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn(),
    getMySession: vi.fn(),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  optionsService: {
    listAll: vi.fn().mockResolvedValue({
      currencies: [{ value: 'USD', label: 'US Dollar (USD)' }],
      incoterms: [{ value: 'CIF', label: 'CIF' }],
      categories: [{ value: 'Electronics', label: 'Electronics' }],
      shipment_modes: [{ value: 'Sea', label: 'Sea Freight' }],
      shipment_types: [{ value: 'FCL', label: 'FCL' }],
    }),
  },
  supplierService: {
    list: vi.fn().mockResolvedValue({
      items: [
        { id: 'SUP-001', supplierName: 'Acme Precision Ltd', shortName: 'Acme', isActive: true },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    }),
  },
}));

vi.mock('@/services/expense-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/expense-service')>();
  return {
    ...actual,
    expenseService: {
      listServiceProviders: vi.fn().mockResolvedValue([]),
      listExpenseTypes: vi.fn().mockResolvedValue([]),
      listExpenseInvoices: vi.fn().mockResolvedValue([]),
      createExpenseInvoice: vi.fn(),
      previewCalculation: vi.fn(),
      mergeDuplicateLines: vi.fn(),
      getShipmentExpenseChecklist: vi.fn().mockResolvedValue(null),
      waiveShipmentExpense: vi.fn(),
      unwaiveShipmentExpense: vi.fn(),
    },
  };
});

vi.mock('@/services/tally-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/tally-service')>();
  return {
    ...actual,
    tallyService: {
      ...actual.tallyService,
      getSettings: vi.fn().mockResolvedValue({
        livePushEnabled: true,
        tallyCompanyName: 'Acme Imports Pvt Ltd',
      }),
      listEligibleShipments: vi.fn().mockResolvedValue([]),
      listEligibleExpenseInvoices: vi.fn().mockResolvedValue([]),
    },
  };
});

vi.mock('@/services/shipment-wizard-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/shipment-wizard-service')>();
  return {
    ...actual,
    shipmentWizardService: {
      listShipments: vi.fn(),
      getWizardState: vi.fn(),
      setActiveStep: vi.fn(),
      setActivityStatus: vi.fn(),
      saveStepInvoiceHeader: vi.fn(),
      saveStepBLAWB: vi.fn(),
      saveStepBOEFirstCopy: vi.fn(),
      unlinkBOE: vi.fn(),
      saveStepDutyPayment: vi.fn(),
      saveStepBOEFinalCopy: vi.fn(),
      saveStepDeliveryOrWarehouse: vi.fn(),
      uploadBOEStageAttachment: vi.fn(),
      getFreezeReadiness: vi.fn(),
      freezeShipment: vi.fn(),
      unfreezeShipment: vi.fn(),
    },
  };
});

function buildQueueFixtures(): ShipmentWizardSummary[] {
  return [
    {
      shipmentId: 'SHP-001',
      workflowId: 'SCW-001',
      supplierId: 'SUP-001',
      supplierName: 'Acme Precision Ltd',
      invoiceNumber: 'INV-2026-001',
      invoiceDate: '2026-11-10',
      invoiceValue: 25400,
      invoiceCurrency: 'USD',
      shipmentStatus: 'in-transit',
      currentStepKey: 'boe_first_copy',
      overallStatus: 'IN_PROGRESS',
      completedCount: 1,
      optionalCount: 0,
      blockedCount: 0,
      pendingCount: 9,
      inProgressCount: 1,
      totalTrackedCount: 11,
      completionPercent: 9,
      completedMilestones: 1,
      totalMilestones: 8,
      beNumber: '',
      boeStage: '',
      inWarehouse: true,
      isFrozen: false,
      lastSyncedAt: '2026-11-28 10:00:00',
    },
    {
      shipmentId: 'SHP-002',
      workflowId: 'SCW-002',
      supplierId: 'SUP-002',
      supplierName: 'Seoul Microtech Co',
      invoiceNumber: 'INV-2026-002',
      invoiceDate: '2026-11-01',
      invoiceValue: 18900,
      invoiceCurrency: 'USD',
      shipmentStatus: 'delivered',
      currentStepKey: 'freeze',
      overallStatus: 'FROZEN',
      completedCount: 9,
      optionalCount: 0,
      blockedCount: 0,
      pendingCount: 0,
      inProgressCount: 0,
      totalTrackedCount: 9,
      completionPercent: 100,
      completedMilestones: 8,
      totalMilestones: 8,
      beNumber: '9876543',
      boeStage: 'FINAL_COPY',
      inWarehouse: false,
      isFrozen: true,
      lastSyncedAt: '2026-11-28 09:00:00',
    },
    {
      shipmentId: 'SHP-003',
      workflowId: 'SCW-003',
      supplierId: 'SUP-003',
      supplierName: 'Osaka Fasteners KK',
      invoiceNumber: 'INV-2026-003',
      invoiceDate: '2026-11-05',
      invoiceValue: 12000,
      invoiceCurrency: 'USD',
      shipmentStatus: 'delivered',
      currentStepKey: 'freeze',
      overallStatus: 'READY_TO_FREEZE',
      completedCount: 8,
      optionalCount: 0,
      blockedCount: 0,
      pendingCount: 1,
      inProgressCount: 0,
      totalTrackedCount: 9,
      completionPercent: 89,
      completedMilestones: 7,
      totalMilestones: 8,
      beNumber: '7654321',
      boeStage: 'FINAL_COPY',
      inWarehouse: false,
      isFrozen: false,
      lastSyncedAt: '2026-11-28 11:00:00',
    },
  ];
}

function buildWizardStateSHP001(overrides: Partial<ShipmentWizardState> = {}): ShipmentWizardState {
  return {
    workflowId: 'SCW-001',
    shipment: {
      id: 'SHP-001',
      supplierId: 'SUP-001',
      supplierName: 'Acme Precision Ltd',
      invoiceNumber: 'INV-2026-001',
      invoiceDate: '2026-11-10',
      goodsCategory: 'Electronics',
      invoiceValue: 25400,
      invoiceCurrency: 'USD',
      incoterm: 'CIF',
      shipmentMode: 'Sea',
      shipmentType: 'FCL',
      blAwbNumber: '',
      blAwbDate: '',
      vesselName: '',
      containerNumber: '',
      grossWeightKg: 420,
      etd: '2026-11-12',
      eta: '2026-11-25',
      status: 'in-transit',
      dateOfDelivery: '',
      isFrozen: false,
      createdAt: '2026-11-10 09:00:00',
    },
    currentStepKey: 'boe_first_copy',
    overallStatus: 'IN_PROGRESS',
    freezeOverrideConfirmed: false,
    lastSyncedAt: '2026-11-28 10:00:00',
    completionPercent: 22,
    milestones: [
      { milestoneKey: 'received_invoice', title: 'Received Invoice', stepNumber: 1, status: 'COMPLETED', completedCount: 2, totalCount: 2 },
      { milestoneKey: 'bl_awb', title: 'BL / AWB Details', stepNumber: 2, status: 'PENDING', completedCount: 0, totalCount: 1 },
      { milestoneKey: 'boe_first_copy', title: 'BOE First Copy', stepNumber: 3, status: 'PENDING', completedCount: 0, totalCount: 2 },
      { milestoneKey: 'boe_final_copy', title: 'BOE Final Copy', stepNumber: 4, status: 'PENDING', completedCount: 0, totalCount: 1 },
      { milestoneKey: 'delivery_warehouse', title: 'Delivery / Warehouse', stepNumber: 5, status: 'PENDING', completedCount: 0, totalCount: 1 },
      { milestoneKey: 'expenses', title: 'Expenses Entry', stepNumber: 6, status: 'PENDING', completedCount: 0, totalCount: 1 },
      { milestoneKey: 'tally_prime', title: 'Tally Prime Push', stepNumber: 7, status: 'PENDING', completedCount: 0, totalCount: 2 },
      { milestoneKey: 'freeze', title: 'All Done — Freeze', stepNumber: 8, status: 'PENDING', completedCount: 0, totalCount: 1 },
    ],
    activities: [
      {
        id: 'SCA-1',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'received_invoice',
        activityCode: 'SUPPLIER_INVOICE',
        label: 'Supplier Invoice Header',
        status: 'COMPLETED',
        derivedStatus: 'COMPLETED',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-2',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'received_invoice',
        activityCode: 'COMMERCIAL_INVOICE_LINES',
        label: 'Commercial Invoice Lines',
        status: 'COMPLETED',
        derivedStatus: 'COMPLETED',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-4',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'bl_awb',
        activityCode: 'BL_AWB_DETAILS',
        label: 'BL / AWB & Transit Details',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-5',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'boe_first_copy',
        activityCode: 'BOE_FIRST_COPY',
        label: 'BOE First Copy Filing',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-6',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'boe_first_copy',
        activityCode: 'CUSTOMS_DUTY_PAYMENT',
        label: 'Customs Duty Payment',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-7',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'boe_final_copy',
        activityCode: 'BOE_FINAL_COPY',
        label: 'BOE Final Copy & Duty Calculation',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-10',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'delivery_warehouse',
        activityCode: 'CARGO_ROUTING_AND_DELIVERY',
        label: 'Cargo Routing & Delivery',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-11',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'expenses',
        activityCode: 'EXPENSES_ENTRY',
        label: 'Expenses Entry',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-13',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'tally_prime',
        activityCode: 'TALLY_SHIPMENT_VOUCHERS',
        label: 'Tally Shipment Vouchers',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-14',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'tally_prime',
        activityCode: 'TALLY_EXPENSE_VOUCHERS',
        label: 'Tally Expense Vouchers',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-12',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'freeze',
        activityCode: 'SHIPMENT_FREEZE',
        label: 'Freeze Shipment',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
    ],
    invoices: [],
    boe: null,
    boeAttachments: [],
    containers: [],
    expenses: [],
    totalExpensesPaise: 0,
    freezeReadiness: {
      shipmentId: 'SHP-001',
      isFrozen: false,
      canFreezeWithoutWarning: false,
      requiresOverride: true,
      completedCount: 2,
      optionalCount: 0,
      pendingCount: 7,
      blockedCount: 1,
      pendingItems: [],
      blockedItems: [],
      excludedInformational: [],
      missingRequiredExpenses: [],
      expenseCriteriaWarnings: [],
    },
    ...overrides,
  };
}

function renderWizard(initialUrl = '/shipment-wizard') {
  return render(
    <MemoryRouter initialEntries={[initialUrl]}>
      <AuthProvider>
        <Routes>
          <Route path="/shipment-wizard" element={<ShipmentWizardPage />} />
        </Routes>
      </AuthProvider>
    </MemoryRouter>,
  );
}

describe('ShipmentWizardPage Shell, Queue & Non-Sequential Stepper', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
      totpEnabled: false,
    });
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 'sess-1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write', 'role.write', 'tally.push'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });
    vi.mocked(shipmentWizardService.listShipments).mockResolvedValue(buildQueueFixtures());
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(buildWizardStateSHP001());
    vi.mocked(shipmentWizardService.setActiveStep).mockResolvedValue();
    vi.mocked(shipmentWizardService.setActivityStatus).mockResolvedValue(buildWizardStateSHP001());
    vi.mocked(useCompany).mockReturnValue({
      loading: false,
      isSwitching: false,
      currentCompany: {
        id: 'comp_default',
        name: 'Primary Company',
        shortCode: 'PRIMARY',
        iecCode: '',
        gstin: '',
        pan: '',
        addressLine1: '',
        addressLine2: '',
        city: '',
        state: '',
        postalCode: '',
        country: 'India',
        phone: '',
        email: '',
        website: '',
        beneficiaryName: '',
        bankName: '',
        accountNumber: '',
        ifscCode: '',
        swiftCode: '',
        bankBranch: '',
        bankAddress: '',
        logoData: '',
        baseCurrency: 'INR',
        financialYearFrom: '04-01',
        financialYearTo: '03-31',
        isDefault: true,
        isActive: true,
      },
      companies: [],
      switchCompany: vi.fn(),
      createCompany: vi.fn(),
      updateCompany: vi.fn(),
      deleteCompany: vi.fn(),
      refreshCompanies: vi.fn(),
    });
  });

  it('renders resumable shipment queue with progress badges, search, all filter tabs, and + New Shipment', async () => {
    renderWizard('/shipment-wizard');

    await waitFor(() => {
      expect(shipmentWizardService.listShipments).toHaveBeenCalled();
    });

    const queue = screen.getByRole('region', { name: /Resumable Shipment Queue/i });
    const shp1Card = within(queue).getByRole('button', { name: /SHP-001/i });
    expect(within(shp1Card).getByText('Acme Precision Ltd')).toBeInTheDocument();
    expect(within(shp1Card).getByText('9%')).toBeInTheDocument();
    expect(within(shp1Card).getByText('Step 3: BOE First Copy')).toBeInTheDocument();
    expect(within(shp1Card).getByText('In Warehouse')).toBeInTheDocument();
    expect(within(shp1Card).queryByText('DO Hold')).not.toBeInTheDocument();

    const shp2Card = within(queue).getByRole('button', { name: /SHP-002/i });
    expect(within(shp2Card).getByText('100%')).toBeInTheDocument();
    expect(within(shp2Card).getByText('Frozen')).toBeInTheDocument();

    const shp3Card = within(queue).getByRole('button', { name: /SHP-003/i });
    expect(within(shp3Card).getByText('89%')).toBeInTheDocument();
    expect(within(shp3Card).getByText('Ready to Freeze')).toBeInTheDocument();

    const filterGroup = within(queue).getByRole('group', { name: /Queue status filters/i });
    const expectedTabs: Array<[string, string]> = [
      ['In Progress', 'in_progress'],
      ['In Warehouse', 'in_warehouse'],
      ['Ready to Freeze', 'ready_to_freeze'],
      ['Frozen', 'frozen'],
      ['All', 'all'],
    ];
    for (const [label, statusKey] of expectedTabs) {
      const tabBtn = within(filterGroup).getByRole('button', { name: label });
      fireEvent.click(tabBtn);
      await waitFor(() => {
        expect(shipmentWizardService.listShipments).toHaveBeenCalledWith(
          expect.objectContaining({ status: statusKey }),
        );
      });
    }

    const searchInput = within(queue).getByLabelText(/Search shipments in queue/i);
    fireEvent.change(searchInput, { target: { value: 'Acme' } });
    await waitFor(() => {
      expect(shipmentWizardService.listShipments).toHaveBeenCalledWith(
        expect.objectContaining({ search: 'Acme', status: 'all' }),
      );
    });

    const newButtons = screen.getAllByRole('button', { name: /\+ New Shipment/i });
    expect(newButtons.length).toBeGreaterThanOrEqual(1);
    fireEvent.click(newButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText(/1\. Received Invoice — New Shipment/i)).toBeInTheDocument();
    });
  });

  it('opens ?shipmentId=SHP-001 directly onto its saved currentStepKey and allows clicking Milestone 5 non-sequentially', async () => {
    renderWizard('/shipment-wizard?shipmentId=SHP-001');

    await waitFor(() => {
      expect(shipmentWizardService.getWizardState).toHaveBeenCalledWith('SHP-001');
    });

    const header = screen.getByRole('region', { name: /Active Shipment Header/i });
    expect(within(header).getByText('SHP-001')).toBeInTheDocument();
    expect(within(header).getByText('Acme Precision Ltd')).toBeInTheDocument();
    expect(within(header).getByText(/INV-2026-001/)).toBeInTheDocument();

    // Milestone 3 (BOE First Copy) should be the saved active milestone
    const step3Btn = screen.getByRole('button', { name: /3\.\s*BOE First Copy/i });
    expect(step3Btn).toHaveAttribute('aria-current', 'step');

    // Milestones 2-4 have PENDING status pills, yet Milestone 5 is directly clickable
    const step5Btn = screen.getByRole('button', { name: /5\.\s*Delivery \/ Warehouse/i });
    expect(step5Btn).not.toBeDisabled();
    fireEvent.click(step5Btn);

    await waitFor(() => {
      expect(shipmentWizardService.setActiveStep).toHaveBeenCalledWith('SHP-001', 'delivery_warehouse');
    });
    expect(step5Btn).toHaveAttribute('aria-current', 'step');
    expect(screen.getByRole('heading', { name: /5\.\s*Delivery \/ Warehouse/i })).toBeInTheDocument();
  });

  it('supports pinning activity status (Mark Completed, Mark Optional, Mark Blocked with reason, Reset Pin)', async () => {
    const pinnedOptionalState = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      activities: buildWizardStateSHP001().activities.map((a) =>
        a.activityCode === 'CARGO_ROUTING_AND_DELIVERY'
          ? { ...a, status: 'OPTIONAL', isStatusPinned: true }
          : a,
      ),
    });
    const pinnedBlockedState = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      activities: buildWizardStateSHP001().activities.map((a) =>
        a.activityCode === 'CARGO_ROUTING_AND_DELIVERY'
          ? {
              ...a,
              status: 'BLOCKED',
              isStatusPinned: true,
              blockerReason: 'Awaiting factory bay confirmation',
            }
          : a,
      ),
    });
    const pinnedCompletedState = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      activities: buildWizardStateSHP001().activities.map((a) =>
        a.activityCode === 'CARGO_ROUTING_AND_DELIVERY'
          ? { ...a, status: 'COMPLETED', isStatusPinned: true }
          : a,
      ),
    });
    vi.mocked(shipmentWizardService.setActivityStatus)
      .mockResolvedValueOnce(pinnedOptionalState)
      .mockResolvedValueOnce(buildWizardStateSHP001({ currentStepKey: 'delivery_warehouse' }))
      .mockResolvedValueOnce(pinnedBlockedState)
      .mockResolvedValueOnce(pinnedCompletedState);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');

    await waitFor(() => {
      expect(shipmentWizardService.getWizardState).toHaveBeenCalledWith('SHP-001');
    });

    fireEvent.click(screen.getByRole('button', { name: /5\.\s*Delivery \/ Warehouse/i }));
    await waitFor(() => {
      expect(screen.getByText('Cargo Routing & Delivery')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Mark Optional/i }));
    await waitFor(() => {
      expect(shipmentWizardService.setActivityStatus).toHaveBeenCalledWith({
        shipmentId: 'SHP-001',
        activityCode: 'CARGO_ROUTING_AND_DELIVERY',
        status: 'OPTIONAL',
      });
    });

    // Reset Pin button should now appear because isStatusPinned is true
    const resetBtn = await screen.findByRole('button', { name: /Reset Pin/i });
    fireEvent.click(resetBtn);
    await waitFor(() => {
      expect(shipmentWizardService.setActivityStatus).toHaveBeenCalledWith({
        shipmentId: 'SHP-001',
        activityCode: 'CARGO_ROUTING_AND_DELIVERY',
        status: 'PENDING',
        unpin: true,
      });
    });

    // Mark Blocked opens reason prompt and submits reason
    fireEvent.click(screen.getByRole('button', { name: /Mark Blocked/i }));
    const reasonInput = await screen.findByLabelText(/Blocker Reason/i);
    fireEvent.change(reasonInput, { target: { value: 'Awaiting factory bay confirmation' } });
    fireEvent.click(screen.getByRole('button', { name: /Confirm Blocked/i }));

    await waitFor(() => {
      expect(shipmentWizardService.setActivityStatus).toHaveBeenCalledWith({
        shipmentId: 'SHP-001',
        activityCode: 'CARGO_ROUTING_AND_DELIVERY',
        status: 'BLOCKED',
        blockerReason: 'Awaiting factory bay confirmation',
      });
    });
    expect(await screen.findByText(/Blocker: Awaiting factory bay confirmation/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Mark Completed/i }));
    await waitFor(() => {
      expect(shipmentWizardService.setActivityStatus).toHaveBeenCalledWith({
        shipmentId: 'SHP-001',
        activityCode: 'CARGO_ROUTING_AND_DELIVERY',
        status: 'COMPLETED',
      });
    });
  });

  it('locks activity pinning controls when shipment is frozen and supports switching shipments from queue', async () => {
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(
      buildWizardStateSHP001({
        shipment: {
          ...buildWizardStateSHP001().shipment,
          id: 'SHP-002',
          supplierName: 'Seoul Microtech Co',
          isFrozen: true,
        },
        currentStepKey: 'freeze',
        overallStatus: 'FROZEN',
        completionPercent: 100,
      }),
    );

    renderWizard('/shipment-wizard');

    const queue = await screen.findByRole('region', { name: /Resumable Shipment Queue/i });
    const shp2Card = await within(queue).findByRole('button', { name: /SHP-002/i });
    fireEvent.click(shp2Card);

    await waitFor(() => {
      expect(shipmentWizardService.getWizardState).toHaveBeenCalledWith('SHP-002');
      expect(screen.getByText(/Ledger Frozen — Read-Only Mode/i)).toBeInTheDocument();
    });

    expect(screen.queryByRole('button', { name: /Mark Optional/i })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Unfreeze/i })).toBeInTheDocument();

    const [newBtn] = screen.getAllByRole('button', { name: /\+ New Shipment/i });
    fireEvent.click(newBtn!);
    await waitFor(() => {
      expect(screen.getByText(/1\. Received Invoice — New Shipment/i)).toBeInTheDocument();
    });
  });
});

describe('ShipmentWizardPage Step Panels (Steps 1–7)', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
      totpEnabled: false,
    });
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 'sess-1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write', 'role.write', 'tally.push'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });
    vi.mocked(shipmentWizardService.listShipments).mockResolvedValue(buildQueueFixtures());
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(buildWizardStateSHP001());
    vi.mocked(shipmentWizardService.setActiveStep).mockResolvedValue();
  });

  it('Step 1: creates a new shipment invoice header and shows commercial invoice card without supplier payment', async () => {
    const createdState = buildWizardStateSHP001({
      shipment: {
        ...buildWizardStateSHP001().shipment,
        id: 'SHP-NEW',
        invoiceNumber: 'INV-NEW-99',
      },
      currentStepKey: 'received_invoice',
      invoices: [
        {
          id: 'INV-ROW-1',
          shipmentId: 'SHP-NEW',
          status: 'Finalized',
          lineCount: 4,
          computedTotal: 25400,
          lineTotalDecimals: 2,
          invoiceTotalDecimals: 2,
        },
      ],
    });
    vi.mocked(shipmentWizardService.saveStepInvoiceHeader).mockResolvedValueOnce(createdState);

    renderWizard('/shipment-wizard');
    await waitFor(() => expect(shipmentWizardService.listShipments).toHaveBeenCalled());

    fireEvent.click(screen.getAllByRole('button', { name: /\+ New Shipment/i })[0]!);
    await waitFor(() => {
      expect(screen.getByLabelText(/Invoice Number/i)).toBeEnabled();
    });

    fireEvent.change(screen.getByLabelText(/Supplier/i), { target: { value: 'SUP-001' } });
    fireEvent.change(screen.getByLabelText(/Invoice Number/i), { target: { value: 'INV-NEW-99' } });
    fireEvent.change(screen.getByLabelText(/Invoice Date/i), { target: { value: '2026-11-20' } });
    fireEvent.change(screen.getByLabelText(/Invoice Value/i), { target: { value: '25400' } });

    fireEvent.click(screen.getByRole('button', { name: /Create Shipment/i }));

    await waitFor(() => {
      expect(shipmentWizardService.saveStepInvoiceHeader).toHaveBeenCalledWith(
        expect.objectContaining({
          supplierId: 'SUP-001',
          invoiceNumber: 'INV-NEW-99',
          invoiceDate: '2026-11-20',
          invoiceValue: 25400,
        }),
      );
    });

    const invLink = await screen.findByRole('link', { name: /Open Commercial Invoice Wizard/i });
    expect(invLink).toHaveAttribute('href', '/invoice-wizard?shipmentId=SHP-NEW');
    expect(screen.queryByText(/Supplier Payment \(Informational\)/i)).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /View Payments & Annexures/i })).not.toBeInTheDocument();
  });

  it('Step 2: saves BL/AWB details and container rows via saveStepBLAWB', async () => {
    const step2State = buildWizardStateSHP001({ currentStepKey: 'bl_awb' });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(step2State);
    vi.mocked(shipmentWizardService.saveStepBLAWB).mockResolvedValueOnce(step2State);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() => expect(screen.getByLabelText(/BL \/ AWB Number/i)).toBeEnabled());

    fireEvent.change(screen.getByLabelText(/BL \/ AWB Number/i), { target: { value: 'MAEU123456' } });
    fireEvent.change(screen.getByLabelText(/BL \/ AWB Date/i), { target: { value: '2026-11-15' } });
    fireEvent.change(screen.getByLabelText(/Forwarder Name/i), { target: { value: 'DHL Global' } });
    fireEvent.change(screen.getByLabelText(/Vessel \/ Flight Name/i), { target: { value: 'MV Horizon' } });

    fireEvent.click(screen.getByRole('button', { name: /\+ Add Container/i }));
    const contInput = screen.getByLabelText(/Container Number 1/i);
    fireEvent.change(contInput, { target: { value: 'MSCU1234567' } });

    fireEvent.click(screen.getByRole('button', { name: /Save BL \/ AWB & Containers/i }));

    await waitFor(() => {
      expect(shipmentWizardService.saveStepBLAWB).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          blAwbNumber: 'MAEU123456',
          blAwbDate: '2026-11-15',
          forwarderName: 'DHL Global',
          vesselName: 'MV Horizon',
          containers: expect.arrayContaining([
            expect.objectContaining({ containerNumber: 'MSCU1234567' }),
          ]),
        }),
      );
    });
  });

  it('Step 3: captures ONLY BE Number, BE Date, Port Location, First Copy upload, Unlink BOE, and separate Duty Payment', async () => {
    const linkedBoeState = buildWizardStateSHP001({
      currentStepKey: 'boe_first_copy',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        boeId: 'BOE-001',
      },
      boe: {
        boeId: 'BOE-001',
        beNumber: '7788990',
        beDate: '2026-11-18',
        location: 'INMAA4',
        boeStage: 'FIRST_COPY',
        firstCopyDate: '2026-11-18',
        totalAssessmentValue: 0,
        dutyAmount: 0,
        dutyPaid: 0,
        hasCalculation: false,
        exchangeRate: 0,
        freightCost: 0,
        exwCost: 0,
        interest: 0,
        assessableTotal: 0,
        customsDutyTotal: 0,
        cashCustomsDutyTotal: 0,
      },
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(linkedBoeState);
    vi.mocked(shipmentWizardService.saveStepBOEFirstCopy).mockResolvedValueOnce(linkedBoeState);
    vi.mocked(shipmentWizardService.saveStepDutyPayment).mockResolvedValueOnce(linkedBoeState);
    vi.mocked(shipmentWizardService.unlinkBOE).mockResolvedValueOnce(buildWizardStateSHP001());

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() => expect(screen.getByLabelText(/BE Number/i)).toBeEnabled());

    // Step 3 MUST NOT have duplicate CHA Name / First Copy Date or Step 4 duty calc fields
    expect(screen.queryByLabelText(/CHA Name/i)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/First Copy Date/i)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Exchange Rate/i)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/EXW Cost/i)).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Interest/i)).not.toBeInTheDocument();

    fireEvent.change(screen.getByLabelText(/BE Number/i), { target: { value: '7788991' } });
    fireEvent.change(screen.getByLabelText(/BE Date/i), { target: { value: '2026-11-19' } });
    fireEvent.change(screen.getByLabelText(/Port Location/i), { target: { value: 'INMAA4' } });

    fireEvent.click(screen.getByRole('button', { name: /Save BOE First Copy/i }));
    await waitFor(() => {
      expect(shipmentWizardService.saveStepBOEFirstCopy).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          beNumber: '7788991',
          beDate: '2026-11-19',
          location: 'INMAA4',
          firstCopyDate: '2026-11-19',
        }),
      );
    });

    // First Copy upload control present
    expect(screen.getByLabelText(/Upload First Copy/i)).toBeInTheDocument();

    // Duty Payment form
    fireEvent.change(screen.getByLabelText(/Duty Paid \(INR\)/i), { target: { value: '145000' } });
    fireEvent.change(screen.getByLabelText(/Challan Number/i), { target: { value: 'CH-9090' } });
    fireEvent.change(screen.getByLabelText(/Payment Date/i), { target: { value: '2026-11-20' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Duty Payment/i }));
    await waitFor(() => {
      expect(shipmentWizardService.saveStepDutyPayment).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          dutyPaid: 145000,
          challanNumber: 'CH-9090',
          paymentDate: '2026-11-20',
        }),
      );
    });

    // Unlink BOE button
    fireEvent.click(screen.getByRole('button', { name: /Unlink BOE/i }));
    await waitFor(() => {
      expect(shipmentWizardService.unlinkBOE).toHaveBeenCalledWith('SHP-001');
    });
  });

  it('Step 4: renders Final Copy & OOC and BOE Duty Calculation summary + /boe-entry link without Freight/DO panels', async () => {
    const step4State = buildWizardStateSHP001({
      currentStepKey: 'boe_final_copy',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        boeId: 'BOE-001',
        customsOocDate: '2026-11-22',
      },
      boe: {
        boeId: 'BOE-001',
        beNumber: '7788990',
        beDate: '2026-11-18',
        location: 'INMAA4',
        boeStage: 'FINAL_COPY',
        finalCopyDate: '2026-11-21',
        oocDate: '2026-11-22',
        totalAssessmentValue: 2150000,
        dutyAmount: 420000,
        dutyPaid: 420000,
        hasCalculation: true,
        calculationStatus: 'Reconciled',
        exchangeRate: 84.5,
        freightCost: 45000,
        exwCost: 12000,
        interest: 1500,
        assessableTotal: 2150000,
        customsDutyTotal: 420000,
        cashCustomsDutyTotal: 420000,
      },
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(step4State);
    vi.mocked(shipmentWizardService.saveStepBOEFinalCopy).mockResolvedValueOnce(step4State);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() => expect(screen.getByLabelText(/OOC Date/i)).toBeEnabled());
    expect(screen.queryByLabelText(/Final Copy Date/i)).not.toBeInTheDocument();

    // Final Copy & OOC upload + save (syncs finalCopyDate with oocDate)
    expect(screen.getByLabelText(/Upload Final BOE Copy/i)).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(/OOC Date/i), { target: { value: '2026-11-23' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Final BOE & OOC/i }));
    await waitFor(() => {
      expect(shipmentWizardService.saveStepBOEFinalCopy).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          finalCopyDate: '2026-11-23',
          oocDate: '2026-11-23',
        }),
      );
    });

    // BOE Duty Calculation summary + link to /boe-entry
    expect(screen.getByText('84.50')).toBeInTheDocument();
    const boeLink = screen.getByRole('link', { name: /Open BOE Duty Calculation/i });
    expect(boeLink).toHaveAttribute('href', '/boe-entry?shipmentId=SHP-001');

    // Freight & Liner Charges and Delivery Order (DO) panels are removed
    expect(screen.queryByText(/Freight & Liner Charges/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/Delivery Order \(DO\)/i)).not.toBeInTheDocument();
  });

  it('Step 5: switches between Direct Delivery, Move to Warehouse, and Dispatch from Warehouse when containers are IN_WAREHOUSE', async () => {
    const step5State = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        isBoeFinalized: true,
        customsOocDate: '2026-11-20',
      },
      containers: [
        {
          id: 'CNT-1',
          shipmentId: 'SHP-001',
          containerNumber: 'MSCU9988771',
          containerSizeType: '40FT',
          sealNumber: '',
          routeType: 'WAREHOUSE',
          warehouseName: 'Central CFS',
          gateInDate: '2026-11-21',
          gateOutDate: '',
          freeDaysAllowed: 7,
          storageRatePerDay: 650,
          portDemurrageFreeDays: 0,
          portDemurrageRatePerDay: 0,
          portDemurrageAmount: 0,
          cfsGroundRentFreeDays: 0,
          cfsGroundRentRatePerDay: 0,
          cfsGroundRentAmount: 0,
          shippingLineDetentionFreeDays: 0,
          shippingLineDetentionRatePerDay: 0,
          shippingLineDetentionAmount: 0,
          warehouseStorageDays: 0,
          warehouseStorageRatePerDay: 650,
          warehouseStorageAmount: 0,
          deliveryStatus: 'IN_WAREHOUSE',
          dateOfDelivery: '',
          transporterName: '',
          vehicleNumber: '',
          lrNumber: '',
          emptyReturnDate: '',
          remarks: '',
          dwellDays: 0,
          billableDays: 0,
          storageCost: 0,
          createdAt: '',
          updatedAt: '',
        },
      ],
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(step5State);
    vi.mocked(shipmentWizardService.saveStepDeliveryOrWarehouse).mockResolvedValue(step5State);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() => expect(screen.getByRole('button', { name: /Move to Warehouse/i })).toBeInTheDocument());
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Confirm (Direct Delivery|Dispatch from Warehouse)/i })).toBeEnabled(),
    );

    // Switch to Move to Warehouse
    fireEvent.click(screen.getByRole('button', { name: /Move to Warehouse/i }));
    fireEvent.change(screen.getByLabelText(/Warehouse Name/i), { target: { value: 'North CFS Hub' } });
    fireEvent.change(screen.getByLabelText(/Gate-In Date/i), { target: { value: '2026-11-22' } });
    fireEvent.change(screen.getByLabelText(/Free Days Allowed/i), { target: { value: '10' } });
    fireEvent.change(screen.getByLabelText(/Storage Rate \/ Day/i), { target: { value: '750' } });
    fireEvent.click(screen.getByRole('button', { name: /Confirm Move to Warehouse/i }));

    await waitFor(() => {
      expect(shipmentWizardService.saveStepDeliveryOrWarehouse).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          actionType: 'MOVE_TO_WAREHOUSE',
          warehouseName: 'North CFS Hub',
          gateInDate: '2026-11-22',
          freeDaysAllowed: 10,
          storageRatePerDay: 750,
        }),
      );
    });

    // Dispatch from Warehouse mode is available because container CNT-1 is IN_WAREHOUSE
    fireEvent.click(screen.getByRole('button', { name: /Dispatch from Warehouse/i }));
    expect(screen.queryByLabelText(/Factory Delivery Date/i)).not.toBeInTheDocument();
    fireEvent.change(screen.getByLabelText(/Gate-Out Date/i), { target: { value: '2026-11-25' } });
    fireEvent.change(screen.getByLabelText(/^Delivery Date/i), { target: { value: '2026-11-26' } });
    fireEvent.click(screen.getByRole('button', { name: /Confirm Dispatch from Warehouse/i }));

    await waitFor(() => {
      expect(shipmentWizardService.saveStepDeliveryOrWarehouse).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          actionType: 'DISPATCH_FROM_WAREHOUSE',
          gateOutDate: '2026-11-25',
          dateOfDelivery: '2026-11-26',
          factoryDeliveryDate: '2026-11-26',
        }),
      );
    });
  });

  it('Step 5: preserves edited delivery date across mode toggles and blocks submission when all containers are unchecked', async () => {
    const step5State = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        dateOfDelivery: '2026-11-18',
        isBoeFinalized: true,
        customsOocDate: '2026-11-17',
      },
      containers: [
        {
          id: 'CNT-1',
          shipmentId: 'SHP-001',
          containerNumber: 'MSCU9988771',
          containerSizeType: '40FT',
          sealNumber: '',
          routeType: 'DIRECT',
          warehouseName: '',
          gateInDate: '',
          gateOutDate: '',
          freeDaysAllowed: 3,
          storageRatePerDay: 500,
          portDemurrageFreeDays: 0,
          portDemurrageRatePerDay: 0,
          portDemurrageAmount: 0,
          cfsGroundRentFreeDays: 0,
          cfsGroundRentRatePerDay: 0,
          cfsGroundRentAmount: 0,
          shippingLineDetentionFreeDays: 0,
          shippingLineDetentionRatePerDay: 0,
          shippingLineDetentionAmount: 0,
          warehouseStorageDays: 0,
          warehouseStorageRatePerDay: 500,
          warehouseStorageAmount: 0,
          deliveryStatus: 'PENDING',
          dateOfDelivery: '',
          transporterName: '',
          vehicleNumber: '',
          lrNumber: '',
          emptyReturnDate: '',
          remarks: '',
          dwellDays: 0,
          billableDays: 0,
          storageCost: 0,
          createdAt: '',
          updatedAt: '',
        },
      ],
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(step5State);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const delDateInput = await screen.findByLabelText(/^Delivery Date/i);
    await waitFor(() => expect(delDateInput).toBeEnabled());
    expect(delDateInput).toHaveValue('2026-11-18');

    // Edit delivery date, switch to Move to Warehouse, and switch back
    fireEvent.change(delDateInput, { target: { value: '2026-12-01' } });
    fireEvent.click(screen.getByRole('button', { name: /Move to Warehouse/i }));
    fireEvent.click(screen.getByRole('button', { name: /Direct Delivery/i }));
    expect(screen.getByLabelText(/^Delivery Date/i)).toHaveValue('2026-12-01');

    // Uncheck the container checkbox and verify submit is blocked without calling backend
    const checkbox = screen.getByRole('checkbox');
    expect(checkbox).toBeChecked();
    fireEvent.click(checkbox);
    expect(checkbox).not.toBeChecked();

    const toastErrorSpy = vi.spyOn(toast, 'error');
    fireEvent.click(screen.getByRole('button', { name: /Confirm Direct Delivery/i }));
    await waitFor(() => {
      expect(toastErrorSpy).toHaveBeenCalledWith('Please select at least one container.');
    });
    expect(shipmentWizardService.saveStepDeliveryOrWarehouse).not.toHaveBeenCalled();
    expect(screen.getByLabelText(/^Delivery Date/i)).toHaveValue('2026-12-01');
    toastErrorSpy.mockRestore();
  });

  it('Step 5: locks delivery date when BOE is not finalized and allows Reset to In-Transit', async () => {
    const wronglyDeliveredState = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        status: 'delivered',
        dateOfDelivery: '2026-12-21',
        factoryDeliveryDate: '2026-12-21',
        isBoeFinalized: false,
      },
      containers: [
        {
          id: 'CNT-1',
          shipmentId: 'SHP-001',
          containerNumber: 'CCEU8149478',
          containerSizeType: '40FT',
          sealNumber: '',
          routeType: 'DIRECT',
          warehouseName: '',
          gateInDate: '',
          gateOutDate: '',
          freeDaysAllowed: 3,
          storageRatePerDay: 500,
          portDemurrageFreeDays: 0,
          portDemurrageRatePerDay: 0,
          portDemurrageAmount: 0,
          cfsGroundRentFreeDays: 0,
          cfsGroundRentRatePerDay: 0,
          cfsGroundRentAmount: 0,
          shippingLineDetentionFreeDays: 0,
          shippingLineDetentionRatePerDay: 0,
          shippingLineDetentionAmount: 0,
          warehouseStorageDays: 0,
          warehouseStorageRatePerDay: 500,
          warehouseStorageAmount: 0,
          deliveryStatus: 'DELIVERED',
          dateOfDelivery: '2026-12-21',
          transporterName: '',
          vehicleNumber: '',
          lrNumber: '',
          emptyReturnDate: '',
          remarks: '',
          dwellDays: 0,
          billableDays: 0,
          storageCost: 0,
          createdAt: '',
          updatedAt: '',
        },
      ],
    });
    const resetState = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        status: 'in-transit',
        dateOfDelivery: '',
        factoryDeliveryDate: '',
        isBoeFinalized: false,
      },
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(wronglyDeliveredState);
    vi.mocked(shipmentWizardService.saveStepDeliveryOrWarehouse).mockResolvedValueOnce(resetState);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    expect(await screen.findByText(/BOE Not Finalized:/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/^Delivery Date/i)).toBeDisabled();
    expect(screen.getByRole('button', { name: /Save Delivery Date/i })).toBeDisabled();

    // Reset to In-Transit button is enabled even though BOE is not finalized
    const resetBtn = screen.getByRole('button', { name: /Reset to In-Transit/i });
    expect(resetBtn).toBeEnabled();
    fireEvent.click(resetBtn);

    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: /Confirm Reset/i }));

    await waitFor(() => {
      expect(shipmentWizardService.saveStepDeliveryOrWarehouse).toHaveBeenCalledWith({
        shipmentId: 'SHP-001',
        actionType: 'RESET_DELIVERY',
      });
    });
  });

  it('Step 5: supports Update Delivery Date when BOE is finalized and delivery is recorded', async () => {
    const deliveredState = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        status: 'delivered',
        dateOfDelivery: '2026-12-10',
        factoryDeliveryDate: '2026-12-10',
        isBoeFinalized: true,
        customsOocDate: '2026-12-08',
      },
      boe: {
        boeId: 'BOE-1',
        beNumber: 'BE-100',
        beDate: '2026-12-05',
        boeStage: 'FINAL_COPY',
        oocDate: '2026-12-08',
        totalAssessmentValue: 100000,
        dutyAmount: 10000,
        dutyPaid: 10000,
        hasCalculation: true,
        exchangeRate: 84,
        freightCost: 0,
        exwCost: 0,
        interest: 0,
        assessableTotal: 100000,
        customsDutyTotal: 10000,
        cashCustomsDutyTotal: 10000,
      },
      containers: [
        {
          id: 'CNT-1',
          shipmentId: 'SHP-001',
          containerNumber: 'CCEU8149478',
          containerSizeType: '40FT',
          sealNumber: '',
          routeType: 'DIRECT',
          warehouseName: '',
          gateInDate: '',
          gateOutDate: '',
          freeDaysAllowed: 3,
          storageRatePerDay: 500,
          portDemurrageFreeDays: 0,
          portDemurrageRatePerDay: 0,
          portDemurrageAmount: 0,
          cfsGroundRentFreeDays: 0,
          cfsGroundRentRatePerDay: 0,
          cfsGroundRentAmount: 0,
          shippingLineDetentionFreeDays: 0,
          shippingLineDetentionRatePerDay: 0,
          shippingLineDetentionAmount: 0,
          warehouseStorageDays: 0,
          warehouseStorageRatePerDay: 500,
          warehouseStorageAmount: 0,
          deliveryStatus: 'DELIVERED',
          dateOfDelivery: '2026-12-10',
          transporterName: '',
          vehicleNumber: '',
          lrNumber: '',
          emptyReturnDate: '',
          remarks: '',
          dwellDays: 0,
          billableDays: 0,
          storageCost: 0,
          createdAt: '',
          updatedAt: '',
        },
      ],
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(deliveredState);
    vi.mocked(shipmentWizardService.saveStepDeliveryOrWarehouse).mockResolvedValueOnce(deliveredState);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const delDateInput = await screen.findByLabelText(/^Delivery Date/i);
    await waitFor(() => expect(delDateInput).toBeEnabled());
    expect(delDateInput).toHaveValue('2026-12-10');

    fireEvent.change(delDateInput, { target: { value: '2026-12-15' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Delivery Date/i }));

    await waitFor(() => {
      expect(shipmentWizardService.saveStepDeliveryOrWarehouse).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          actionType: 'UPDATE_DELIVERY_DATE',
          dateOfDelivery: '2026-12-15',
          factoryDeliveryDate: '2026-12-15',
        }),
      );
    });
  });

  it('Step 6: displays linked expenses table with formatPaiseINR and adds an expense bill via expenseService.createExpenseInvoice', async () => {
    const step6State = buildWizardStateSHP001({
      currentStepKey: 'expenses',
      expenses: [
        {
          id: 'EXP-1',
          shipmentId: 'SHP-001',
          serviceProviderId: 'SP-1',
          serviceProviderName: 'Prime CHA Services',
          invoiceNo: 'BILL-101',
          invoiceDate: '2026-11-21',
          currency: 'INR',
          isPaidByClearingAgent: false,
          totalAmountPaise: 1180000,
          netAmountPaise: 1160000,
          totalAmountInr: 11800,
          netAmountInr: 11600,
          lineCount: 1,
        },
      ],
      totalExpensesPaise: 1180000,
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(step6State);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'Prime CHA Services',
        gstin: '',
        state: '',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '',
      },
    ]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'ET-1',
        name: 'Agency Charges',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(expenseService.createExpenseInvoice).mockResolvedValue({
      id: 'EXP-2',
    } as never);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() => expect(screen.getByText('Prime CHA Services')).toBeInTheDocument());
    expect(screen.getAllByText(/11,800/).length).toBeGreaterThanOrEqual(1);
    expect(screen.getByRole('link', { name: /Open in Expenses Module/i })).toHaveAttribute(
      'href',
      '/expenses?shipmentId=SHP-001',
    );

    fireEvent.click(screen.getByRole('button', { name: /\+ Add Expense Bill/i }));
    await waitFor(() => {
      expect(screen.getByLabelText(/Expense Invoice No/i)).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText(/Expense Invoice No/i), { target: { value: 'BILL-202' } });
    fireEvent.change(screen.getByLabelText(/Basic \(INR\)/i), { target: { value: '5000' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Expense Bill/i }));

    await waitFor(() => {
      expect(expenseService.createExpenseInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          serviceProviderId: 'SP-1',
          invoiceNo: 'BILL-202',
          lines: expect.arrayContaining([
            expect.objectContaining({
              expenseTypeId: 'ET-1',
              amountPaise: 500000,
            }),
          ]),
        }),
      );
    });
  });

  it('Step 6: + Add Expense Bill with company GSTIN 33... and provider GSTIN 07... populates IGST (not unknown CGST+SGST)', async () => {
    vi.mocked(useCompany).mockReturnValue({
      loading: false,
      isSwitching: false,
      currentCompany: {
        id: 'comp_tn',
        name: 'Inzi Controls India',
        shortCode: 'INZI',
        iecCode: '',
        gstin: '33AAACI1234F1Z9',
        pan: '',
        addressLine1: '',
        addressLine2: '',
        city: 'Chennai',
        state: 'Tamil Nadu',
        postalCode: '',
        country: 'India',
        phone: '',
        email: '',
        website: '',
        beneficiaryName: '',
        bankName: '',
        accountNumber: '',
        ifscCode: '',
        swiftCode: '',
        bankBranch: '',
        bankAddress: '',
        logoData: '',
        baseCurrency: 'INR',
        financialYearFrom: '04-01',
        financialYearTo: '03-31',
        isDefault: true,
        isActive: true,
      },
      companies: [],
      switchCompany: vi.fn(),
      createCompany: vi.fn(),
      updateCompany: vi.fn(),
      deleteCompany: vi.fn(),
      refreshCompanies: vi.fn(),
    });

    const step6State = buildWizardStateSHP001({
      currentStepKey: 'expenses',
      expenses: [],
      totalExpensesPaise: 0,
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(step6State);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-DL',
        name: 'CU Global Logistics',
        gstin: '07AAJCC7180M1Z5',
        state: 'Delhi',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '',
      },
    ]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'ET-1',
        name: 'Clearing & Forwarding',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(expenseService.createExpenseInvoice).mockResolvedValue({
      id: 'EXP-IGST-1',
    } as never);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /\+ Add Expense Bill/i })).toBeInTheDocument(),
    );

    fireEvent.click(screen.getByRole('button', { name: /\+ Add Expense Bill/i }));
    await waitFor(() => {
      expect(screen.getByLabelText(/Expense Invoice No/i)).toBeInTheDocument();
    });

    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(18);

    fireEvent.change(screen.getByLabelText(/Expense Invoice No/i), { target: { value: 'BILL-IGST-01' } });
    fireEvent.change(screen.getByLabelText(/Basic \(INR\)/i), { target: { value: '5000' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Expense Bill/i }));

    await waitFor(() => {
      expect(expenseService.createExpenseInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          serviceProviderId: 'SP-DL',
          invoiceNo: 'BILL-IGST-01',
          lines: expect.arrayContaining([
            expect.objectContaining({
              expenseTypeId: 'ET-1',
              amountPaise: 500000,
              cgstRateBp: 0,
              sgstRateBp: 0,
              igstRateBp: 1800,
            }),
          ]),
        }),
      );
    });
  });

  it('Step 7: displays readiness summary and opens Confirmation Warning Dialog before freezeShipment with overrideReason', async () => {
    const step7State = buildWizardStateSHP001({
      currentStepKey: 'freeze',
      freezeReadiness: {
        shipmentId: 'SHP-001',
        isFrozen: false,
        canFreezeWithoutWarning: false,
        requiresOverride: true,
        completedCount: 4,
        optionalCount: 1,
        pendingCount: 1,
        blockedCount: 1,
        pendingItems: [
          {
            id: 'SCA-11',
            workflowId: 'SCW-001',
            shipmentId: 'SHP-001',
            milestoneKey: 'expenses',
            activityCode: 'EXPENSES_ENTRY',
            label: 'Expenses Entry',
            status: 'PENDING',
            derivedStatus: 'PENDING',
            isStatusPinned: false,
            isInformational: false,
          },
        ],
        blockedItems: [
          {
            id: 'SCA-10',
            workflowId: 'SCW-001',
            shipmentId: 'SHP-001',
            milestoneKey: 'delivery_warehouse',
            activityCode: 'CARGO_ROUTING_AND_DELIVERY',
            label: 'Cargo Routing & Delivery',
            status: 'BLOCKED',
            derivedStatus: 'BLOCKED',
            isStatusPinned: true,
            isInformational: false,
            blockerReason: 'Awaiting transporter dispatch slot',
          },
        ],
        excludedInformational: [],
        missingRequiredExpenses: [],
        expenseCriteriaWarnings: [],
      },
    });
    const frozenState = buildWizardStateSHP001({
      currentStepKey: 'freeze',
      overallStatus: 'FROZEN',
      freezeOverrideConfirmed: true,
      freezeOverrideReason: 'Director approved provisional closure',
      shipment: { ...buildWizardStateSHP001().shipment, isFrozen: true },
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(step7State);
    vi.mocked(shipmentWizardService.freezeShipment).mockResolvedValueOnce(frozenState);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const workspace = await screen.findByRole('region', { name: /Active Milestone Workspace/i });
    const freezeBtn = await within(workspace).findByRole('button', { name: /^Freeze Shipment$/i });

    expect(
      screen.getByText(/Review operational, customs, expense, and Tally Prime readiness/i),
    ).toBeInTheDocument();
    expect(screen.getAllByText('Expenses Entry').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('Cargo Routing & Delivery').length).toBeGreaterThanOrEqual(1);

    fireEvent.click(freezeBtn);

    // Confirmation warning alertdialog appears listing unresolved items
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText(/Incomplete Clearance Items Detected/i)).toBeInTheDocument();
    expect(within(dialog).getByText('Expenses Entry')).toBeInTheDocument();
    expect(within(dialog).getByText(/Awaiting transporter dispatch slot/i)).toBeInTheDocument();

    fireEvent.change(within(dialog).getByLabelText(/Override Reason/i), {
      target: { value: 'Director approved provisional closure' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: /Confirm Incomplete Freeze/i }));

    await waitFor(() => {
      expect(shipmentWizardService.freezeShipment).toHaveBeenCalledWith({
        shipmentId: 'SHP-001',
        confirmIncompleteFreeze: true,
        overrideReason: 'Director approved provisional closure',
      });
    });
  });

  it('Step 3: silent refreshActiveState after First Copy upload preserves unsaved Duty Payment inputs and active tab', async () => {
    const baseBoeState = buildWizardStateSHP001({
      currentStepKey: 'received_invoice',
      shipment: {
        ...buildWizardStateSHP001().shipment,
        boeId: 'BOE-001',
      },
      boe: {
        boeId: 'BOE-001',
        beNumber: '7788990',
        beDate: '2026-11-18',
        location: 'INMAA4',
        boeStage: 'FIRST_COPY',
        firstCopyDate: '2026-11-18',
        totalAssessmentValue: 0,
        dutyAmount: 0,
        dutyPaid: 0,
        hasCalculation: false,
        exchangeRate: 0,
        freightCost: 0,
        exwCost: 0,
        interest: 0,
        assessableTotal: 0,
        customsDutyTotal: 0,
        cashCustomsDutyTotal: 0,
      },
    });
    const refreshedState = {
      ...baseBoeState,
      boeAttachments: [
        {
          id: 'ATT-1',
          boeCalculationId: '',
          boeId: 'BOE-001',
          docCategory: 'FIRST_COPY',
          fileName: 'first_copy.pdf',
          filePath: '/tmp/first_copy.pdf',
          uploadedAt: '2026-11-28 12:00:00',
        },
      ],
    };

    vi.mocked(shipmentWizardService.getWizardState)
      .mockResolvedValueOnce(baseBoeState)
      .mockResolvedValueOnce(refreshedState);
    vi.mocked(shipmentWizardService.uploadBOEStageAttachment).mockResolvedValueOnce(
      refreshedState.boeAttachments[0]!,
    );

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() => {
      expect(shipmentWizardService.getWizardState).toHaveBeenCalledWith('SHP-001');
    });

    // Navigate to Step 3 even though backend currentStepKey is received_invoice
    const step3Btn = screen.getByRole('button', { name: /3\.\s*BOE First Copy/i });
    fireEvent.click(step3Btn);
    await waitFor(() => expect(screen.getByLabelText(/Duty Paid \(INR\)/i)).toBeInTheDocument());

    // Enter unsaved Duty Payment values in sibling card
    fireEvent.change(screen.getByLabelText(/Duty Paid \(INR\)/i), { target: { value: '145000' } });
    fireEvent.change(screen.getByLabelText(/Challan Number/i), { target: { value: 'CH-9090' } });
    fireEvent.change(screen.getByLabelText(/Payment Date/i), { target: { value: '2026-11-20' } });

    // Upload First Copy file -> triggers silent refreshActiveState()
    const fileInput = screen.getByLabelText(/Upload First Copy/i) as HTMLInputElement;
    const pdfFile = new File(['%PDF-1.4 sample'], 'first_copy.pdf', { type: 'application/pdf' });
    fireEvent.change(fileInput, { target: { files: [pdfFile] } });

    await waitFor(() => {
      expect(shipmentWizardService.uploadBOEStageAttachment).toHaveBeenCalledWith(
        'SHP-001',
        'FIRST_COPY',
        'first_copy.pdf',
        expect.any(String),
      );
      expect(screen.getByText('first_copy.pdf')).toBeInTheDocument();
    });

    // Unsaved Duty Payment inputs and active Step 3 tab must be preserved
    expect(screen.getByLabelText(/Duty Paid \(INR\)/i)).toHaveValue(145000);
    expect(screen.getByLabelText(/Challan Number/i)).toHaveValue('CH-9090');
    expect(screen.getByLabelText(/Payment Date/i)).toHaveValue('2026-11-20');
    expect(screen.getByRole('button', { name: /3\.\s*BOE First Copy/i })).toHaveAttribute(
      'aria-current',
      'step',
    );
  });

  it('opens Unfreeze confirmation AlertDialog and calls unfreezeShipment only after confirming', async () => {
    const frozenState = buildWizardStateSHP001({
      shipment: {
        ...buildWizardStateSHP001().shipment,
        id: 'SHP-002',
        supplierName: 'Seoul Microtech Co',
        isFrozen: true,
      },
      currentStepKey: 'freeze',
      overallStatus: 'FROZEN',
      completionPercent: 100,
    });
    const unfrozenState = buildWizardStateSHP001({
      shipment: {
        ...frozenState.shipment,
        isFrozen: false,
      },
      currentStepKey: 'freeze',
      overallStatus: 'IN_PROGRESS',
      completionPercent: 91,
    });

    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(frozenState);
    vi.mocked(shipmentWizardService.unfreezeShipment).mockResolvedValueOnce(unfrozenState);

    renderWizard('/shipment-wizard?shipmentId=SHP-002');
    const unfreezeBtn = await screen.findByRole('button', { name: /^Unfreeze$/i });

    fireEvent.click(unfreezeBtn);
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText(/Confirm Unfreeze Shipment/i)).toBeInTheDocument();
    expect(within(dialog).getByText('SHP-002')).toBeInTheDocument();
    expect(shipmentWizardService.unfreezeShipment).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole('button', { name: /Confirm Unfreeze/i }));

    await waitFor(() => {
      expect(shipmentWizardService.unfreezeShipment).toHaveBeenCalledWith('SHP-002');
    });
    await waitFor(() => {
      expect(screen.queryByText(/Ledger Frozen — Read-Only Mode/i)).not.toBeInTheDocument();
    });
  });

  it('Step 1: fetches suppliers & lookup options once on mount without refetching on state updates', async () => {
    const initialState = buildWizardStateSHP001({ currentStepKey: 'received_invoice' });
    const updatedState = buildWizardStateSHP001({
      currentStepKey: 'received_invoice',
      shipment: { ...initialState.shipment, invoiceValue: 26000 },
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(initialState);
    vi.mocked(shipmentWizardService.saveStepInvoiceHeader).mockResolvedValueOnce(updatedState);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    await waitFor(() => expect(screen.getByLabelText(/Invoice Number/i)).toHaveValue('INV-2026-001'));

    expect(supplierService.list).toHaveBeenCalledTimes(1);
    expect(optionsService.listAll).toHaveBeenCalledTimes(1);

    fireEvent.change(screen.getByLabelText(/Invoice Value/i), { target: { value: '26000' } });
    fireEvent.click(screen.getByRole('button', { name: /Save Invoice Header/i }));

    await waitFor(() => {
      expect(shipmentWizardService.saveStepInvoiceHeader).toHaveBeenCalled();
    });
    expect(supplierService.list).toHaveBeenCalledTimes(1);
    expect(optionsService.listAll).toHaveBeenCalledTimes(1);
  });

  it('Step 4: preserves edited OOC date across unrelated state updates and loads new values when switching shipment', async () => {
    const baseState = buildWizardStateSHP001();
    const step4SHP001 = buildWizardStateSHP001({
      currentStepKey: 'boe_final_copy',
      shipment: { ...baseState.shipment, boeId: 'BOE-001', customsOocDate: '2026-11-22' },
      boe: {
        boeId: 'BOE-001',
        beNumber: '7788990',
        beDate: '2026-11-18',
        location: 'INMAA4',
        boeStage: 'FINAL_COPY',
        finalCopyDate: '2026-11-22',
        oocDate: '2026-11-22',
        totalAssessmentValue: 2150000,
        dutyAmount: 420000,
        dutyPaid: 420000,
        hasCalculation: true,
        calculationStatus: 'Reconciled',
        exchangeRate: 84.5,
        freightCost: 45000,
        exwCost: 12000,
        interest: 1500,
        assessableTotal: 2150000,
        customsDutyTotal: 420000,
        cashCustomsDutyTotal: 420000,
      },
    });
    const pinnedSHP001 = buildWizardStateSHP001({
      ...step4SHP001,
      activities: step4SHP001.activities.map((a) =>
        a.activityCode === 'BOE_FINAL_COPY' ? { ...a, status: 'OPTIONAL', isStatusPinned: true } : a,
      ),
    });
    const step4SHP003 = buildWizardStateSHP001({
      workflowId: 'SCW-003',
      currentStepKey: 'boe_final_copy',
      shipment: {
        ...baseState.shipment,
        id: 'SHP-003',
        supplierId: 'SUP-003',
        supplierName: 'Osaka Fasteners KK',
        invoiceNumber: 'INV-2026-003',
        boeId: 'BOE-003',
        customsOocDate: '2026-12-08',
      },
      boe: {
        ...step4SHP001.boe!,
        boeId: 'BOE-003',
        beNumber: '7654321',
        finalCopyDate: '2026-12-08',
        oocDate: '2026-12-08',
      },
    });

    vi.mocked(shipmentWizardService.getWizardState).mockImplementation(async (id: string) =>
      id === 'SHP-003' ? step4SHP003 : step4SHP001,
    );
    vi.mocked(shipmentWizardService.setActivityStatus).mockResolvedValueOnce(pinnedSHP001);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const oocInput = await screen.findByLabelText(/OOC Date/i);
    await waitFor(() => expect(oocInput).toBeEnabled());
    expect(oocInput).toHaveValue('2026-11-22');

    // Edit OOC date, then trigger an unrelated state update (activity status pin)
    fireEvent.change(oocInput, { target: { value: '2026-11-29' } });
    fireEvent.click(screen.getByRole('button', { name: /Mark Optional/i }));

    await waitFor(() => {
      expect(shipmentWizardService.setActivityStatus).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          activityCode: 'BOE_FINAL_COPY',
          status: 'OPTIONAL',
        }),
      );
    });
    expect(screen.getByLabelText(/OOC Date/i)).toHaveValue('2026-11-29');

    // Switching shipment must load the new shipment's OOC date
    const queue = screen.getByRole('region', { name: /Resumable Shipment Queue/i });
    fireEvent.click(within(queue).getByRole('button', { name: /SHP-003/i }));

    await waitFor(() => {
      expect(screen.getByLabelText(/OOC Date/i)).toHaveValue('2026-12-08');
    });
  });

  it('Step 5: preserves edited delivery date and warehouse across unrelated state updates and loads new values when switching shipment', async () => {
    const baseState = buildWizardStateSHP001();
    const makeContainer = (shipmentId: string, id: string, warehouseName: string) => ({
      id,
      shipmentId,
      containerNumber: `MSCU-${id}`,
      containerSizeType: '40FT',
      sealNumber: '',
      routeType: 'DIRECT',
      warehouseName,
      gateInDate: '',
      gateOutDate: '',
      freeDaysAllowed: 7,
      storageRatePerDay: 500,
      portDemurrageFreeDays: 0,
      portDemurrageRatePerDay: 0,
      portDemurrageAmount: 0,
      cfsGroundRentFreeDays: 0,
      cfsGroundRentRatePerDay: 0,
      cfsGroundRentAmount: 0,
      shippingLineDetentionFreeDays: 0,
      shippingLineDetentionRatePerDay: 0,
      shippingLineDetentionAmount: 0,
      warehouseStorageDays: 0,
      warehouseStorageRatePerDay: 500,
      warehouseStorageAmount: 0,
      deliveryStatus: 'PENDING',
      dateOfDelivery: '',
      transporterName: '',
      vehicleNumber: '',
      lrNumber: '',
      emptyReturnDate: '',
      remarks: '',
      dwellDays: 0,
      billableDays: 0,
      storageCost: 0,
      createdAt: '',
      updatedAt: '',
    });

    const step5SHP001 = buildWizardStateSHP001({
      currentStepKey: 'delivery_warehouse',
      shipment: { ...baseState.shipment, dateOfDelivery: '2026-11-18', isBoeFinalized: true },
      containers: [makeContainer('SHP-001', 'CNT-1', 'Old CFS Hub')],
    });
    const pinnedSHP001 = buildWizardStateSHP001({
      ...step5SHP001,
      activities: step5SHP001.activities.map((a) =>
        a.activityCode === 'CARGO_ROUTING_AND_DELIVERY'
          ? { ...a, status: 'OPTIONAL', isStatusPinned: true }
          : a,
      ),
    });
    const step5SHP003 = buildWizardStateSHP001({
      workflowId: 'SCW-003',
      currentStepKey: 'delivery_warehouse',
      shipment: {
        ...baseState.shipment,
        id: 'SHP-003',
        supplierId: 'SUP-003',
        supplierName: 'Osaka Fasteners KK',
        invoiceNumber: 'INV-2026-003',
        dateOfDelivery: '2026-12-10',
        isBoeFinalized: true,
      },
      containers: [makeContainer('SHP-003', 'CNT-3', 'Chennai South CFS')],
    });

    vi.mocked(shipmentWizardService.getWizardState).mockImplementation(async (id: string) =>
      id === 'SHP-003' ? step5SHP003 : step5SHP001,
    );
    vi.mocked(shipmentWizardService.setActivityStatus).mockResolvedValueOnce(pinnedSHP001);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const delDateInput = await screen.findByLabelText(/^Delivery Date/i);
    await waitFor(() => expect(delDateInput).toBeEnabled());
    expect(delDateInput).toHaveValue('2026-11-18');

    // Edit delivery date & warehouse name, then trigger an unrelated state update
    fireEvent.change(delDateInput, { target: { value: '2026-12-03' } });
    fireEvent.click(screen.getByRole('button', { name: /Move to Warehouse/i }));
    fireEvent.change(screen.getByLabelText(/Warehouse Name/i), {
      target: { value: 'Edited Express CFS' },
    });

    fireEvent.click(screen.getByRole('button', { name: /Mark Optional/i }));
    await waitFor(() => {
      expect(shipmentWizardService.setActivityStatus).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-001',
          activityCode: 'CARGO_ROUTING_AND_DELIVERY',
          status: 'OPTIONAL',
        }),
      );
    });

    expect(screen.getByLabelText(/Warehouse Name/i)).toHaveValue('Edited Express CFS');
    fireEvent.click(screen.getByRole('button', { name: /Direct Delivery/i }));
    expect(screen.getByLabelText(/^Delivery Date/i)).toHaveValue('2026-12-03');

    // Switching shipment resets and loads the new shipment's delivery date & warehouse
    const queue = screen.getByRole('region', { name: /Resumable Shipment Queue/i });
    fireEvent.click(within(queue).getByRole('button', { name: /SHP-003/i }));

    await waitFor(() => {
      expect(screen.getByLabelText(/^Delivery Date/i)).toHaveValue('2026-12-10');
    });
    fireEvent.click(screen.getByRole('button', { name: /Move to Warehouse/i }));
    expect(screen.getByLabelText(/Warehouse Name/i)).toHaveValue('Chennai South CFS');
  });

  it('Step 6: renders ShipmentExpenseChecklistCard with Waive and Undo controls', async () => {
    const initialChecklist = {
      shipmentId: 'SHP-001',
      cargoCategory: 'LCL',
      incoterm: 'EXW',
      exemptReason: '',
      criteriaWarnings: [],
      items: [
        {
          expenseTypeId: 'ET-WH',
          expenseTypeName: 'Warehouse Charges-LCL',
          isRequired: true,
          sortOrder: 40,
          defaultServiceProviderId: '',
          defaultServiceProviderName: '',
          status: 'MISSING',
          waiveReason: '',
          waivedBy: '',
          waivedAt: '',
          recordedInvoiceCount: 0,
          recordedAmountPaise: 0,
        },
        {
          expenseTypeId: 'ET-TR',
          expenseTypeName: 'Transport Charges-LCL',
          isRequired: true,
          sortOrder: 30,
          defaultServiceProviderId: '',
          defaultServiceProviderName: '',
          status: 'WAIVED',
          waiveReason: 'Direct delivery',
          waivedBy: 'admin',
          waivedAt: '2026-12-19',
          recordedInvoiceCount: 0,
          recordedAmountPaise: 0,
        },
      ],
      requiredMissing: 1,
      missingRequiredNames: ['Warehouse Charges-LCL'],
      recordedCount: 0,
      missingCount: 1,
      waivedCount: 1,
      isComplete: false,
    };
    const waivedChecklist = {
      ...initialChecklist,
      items: [
        { ...initialChecklist.items[0]!, status: 'WAIVED', waiveReason: 'No warehouse used' },
        initialChecklist.items[1]!,
      ],
      requiredMissing: 0,
      missingRequiredNames: [],
      missingCount: 0,
      waivedCount: 2,
      isComplete: true,
    };
    const step6State = buildWizardStateSHP001({
      currentStepKey: 'expenses',
      shipment: { ...buildWizardStateSHP001().shipment, shipmentMode: 'Sea', shipmentType: 'LCL', incoterm: 'EXW' },
      expenseChecklist: initialChecklist,
    });

    vi.mocked(shipmentWizardService.getWizardState)
      .mockResolvedValueOnce(step6State)
      .mockResolvedValueOnce({ ...step6State, expenseChecklist: waivedChecklist })
      .mockResolvedValueOnce(step6State);
    vi.mocked(expenseService.waiveShipmentExpense).mockResolvedValueOnce(waivedChecklist);
    vi.mocked(expenseService.unwaiveShipmentExpense).mockResolvedValueOnce(initialChecklist);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const card = await screen.findByRole('region', { name: /Expected Expense Checklist/i });
    expect(within(card).getByText('Warehouse Charges-LCL')).toBeInTheDocument();
    expect(within(card).getByText('Direct delivery')).toBeInTheDocument();

    fireEvent.click(within(card).getByRole('button', { name: /Waive Warehouse Charges-LCL/i }));
    const waiveDialog = await screen.findByRole('dialog');
    fireEvent.change(within(waiveDialog).getByLabelText(/Waive Reason/i), {
      target: { value: 'No warehouse used' },
    });
    fireEvent.click(within(waiveDialog).getByRole('button', { name: /Confirm Waive/i }));

    await waitFor(() => {
      expect(expenseService.waiveShipmentExpense).toHaveBeenCalledWith(
        'SHP-001',
        'ET-WH',
        'No warehouse used',
      );
    });

    fireEvent.click(within(card).getByRole('button', { name: /Undo waive Transport Charges-LCL/i }));
    await waitFor(() => {
      expect(expenseService.unwaiveShipmentExpense).toHaveBeenCalledWith('SHP-001', 'ET-TR');
    });
  });

  it('Step 6: auto-populates missing lines matching provider or empty default, tags Suggested, appends remaining, and drops unused on save', async () => {
    vi.mocked(useCompany).mockReturnValue({
      loading: false,
      isSwitching: false,
      currentCompany: {
        id: 'comp_tn',
        name: 'Inzi Controls India',
        shortCode: 'INZI',
        iecCode: '',
        gstin: '33AAACI1234F1Z9',
        pan: '',
        addressLine1: '',
        addressLine2: '',
        city: 'Chennai',
        state: 'Tamil Nadu',
        postalCode: '',
        country: 'India',
        phone: '',
        email: '',
        website: '',
        beneficiaryName: '',
        bankName: '',
        accountNumber: '',
        ifscCode: '',
        swiftCode: '',
        bankBranch: '',
        bankAddress: '',
        logoData: '',
        baseCurrency: 'INR',
        financialYearFrom: '04-01',
        financialYearTo: '03-31',
        isDefault: true,
        isActive: true,
      },
      companies: [],
      switchCompany: vi.fn(),
      createCompany: vi.fn(),
      updateCompany: vi.fn(),
      deleteCompany: vi.fn(),
      refreshCompanies: vi.fn(),
    });
    const checklist = {
      shipmentId: 'SHP-001',
      cargoCategory: 'LCL',
      incoterm: 'EXW',
      exemptReason: '',
      criteriaWarnings: [],
      items: [
        {
          expenseTypeId: 'ET-CHA',
          expenseTypeName: 'Clearing & Forwarding LCL',
          isRequired: true,
          sortOrder: 10,
          defaultServiceProviderId: 'SP-CHA',
          defaultServiceProviderName: 'MANTHRA SHIPPING',
          status: 'MISSING',
          waiveReason: '',
          waivedBy: '',
          waivedAt: '',
          recordedInvoiceCount: 0,
          recordedAmountPaise: 0,
        },
        {
          expenseTypeId: 'ET-ANY',
          expenseTypeName: 'Warehouse Charges-LCL',
          isRequired: true,
          sortOrder: 20,
          defaultServiceProviderId: '',
          defaultServiceProviderName: '',
          status: 'MISSING',
          waiveReason: '',
          waivedBy: '',
          waivedAt: '',
          recordedInvoiceCount: 0,
          recordedAmountPaise: 0,
        },
        {
          expenseTypeId: 'ET-OTHER',
          expenseTypeName: 'Freight & Transport - Import SEA',
          isRequired: true,
          sortOrder: 30,
          defaultServiceProviderId: 'SP-FRT',
          defaultServiceProviderName: 'CU Global Logistics',
          status: 'MISSING',
          waiveReason: '',
          waivedBy: '',
          waivedAt: '',
          recordedInvoiceCount: 0,
          recordedAmountPaise: 0,
        },
      ],
      requiredMissing: 3,
      missingRequiredNames: [
        'Clearing & Forwarding LCL',
        'Warehouse Charges-LCL',
        'Freight & Transport - Import SEA',
      ],
      recordedCount: 0,
      missingCount: 3,
      waivedCount: 0,
      isComplete: false,
    };
    const step6State = buildWizardStateSHP001({
      currentStepKey: 'expenses',
      shipment: { ...buildWizardStateSHP001().shipment, shipmentMode: 'Sea', shipmentType: 'LCL', incoterm: 'EXW' },
      expenseChecklist: checklist,
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(step6State);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-CHA',
        name: 'MANTHRA SHIPPING',
        gstin: '33ANGPK4730Q1ZP',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '',
      },
      {
        id: 'SP-FRT',
        name: 'CU Global Logistics',
        gstin: '07AAJCC7180M1Z5',
        state: 'Delhi',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '',
      },
    ]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'ET-CHA',
        name: 'Clearing & Forwarding LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-ANY',
        name: 'Warehouse Charges-LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-OTHER',
        name: 'Freight & Transport - Import SEA',
        defaultCgstRateBp: 0,
        defaultSgstRateBp: 0,
        defaultIgstRateBp: 1800,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(expenseService.createExpenseInvoice).mockResolvedValue({ id: 'EXP-SUGG-1' } as never);
    const toastInfoSpy = vi.spyOn(toast, 'info');

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    fireEvent.click(await screen.findByRole('button', { name: /\+ Add Expense Bill/i }));

    const dialog = await screen.findByRole('dialog');
    await waitFor(() => {
      expect(within(dialog).getByText(/LCL · EXW — Recorded: 0 · Missing: 3 · Waived: 0/i)).toBeInTheDocument();
      expect(within(dialog).getAllByText('Suggested').length).toBe(2);
    });

    // Only ET-CHA (matches SP-CHA) and ET-ANY (empty default) should be auto-populated; ET-OTHER belongs to SP-FRT
    expect(within(dialog).getAllByLabelText(/Basic \(INR\)/i)).toHaveLength(2);
    expect(within(dialog).getAllByLabelText(/Basic \(INR\)/i)[0]).toHaveValue('');

    // Load missing expected lines appends the 3rd item (ET-OTHER) without duplicating the first 2
    fireEvent.click(within(dialog).getByRole('button', { name: /Load missing expected lines/i }));
    await waitFor(() => {
      expect(within(dialog).getAllByLabelText(/Basic \(INR\)/i)).toHaveLength(3);
    });

    // Fill only line 1 and leave lines 2 & 3 empty -> unused suggested lines dropped on save
    fireEvent.change(within(dialog).getByLabelText(/Expense Invoice No/i), { target: { value: 'BILL-AUTO-1' } });
    fireEvent.change(within(dialog).getAllByLabelText(/Basic \(INR\)/i)[0]!, { target: { value: '12000' } });
    fireEvent.click(within(dialog).getByRole('button', { name: /Save Expense Bill/i }));

    await waitFor(() => {
      expect(expenseService.createExpenseInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          lines: [
            expect.objectContaining({
              expenseTypeId: 'ET-CHA',
              amountPaise: 1200000,
            }),
          ],
        }),
      );
      expect(toastInfoSpy).toHaveBeenCalledWith('2 unused suggested line(s) removed');
    });
    toastInfoSpy.mockRestore();
  });

  it('Step 7: lists missingRequiredExpenses and expenseCriteriaWarnings in summary and freeze AlertDialog', async () => {
    const step7State = buildWizardStateSHP001({
      currentStepKey: 'freeze',
      shipment: { ...buildWizardStateSHP001().shipment, shipmentMode: 'Sea', shipmentType: 'LCL', incoterm: 'EXW' },
      freezeReadiness: {
        shipmentId: 'SHP-001',
        isFrozen: false,
        canFreezeWithoutWarning: false,
        requiresOverride: true,
        completedCount: 5,
        optionalCount: 0,
        pendingCount: 0,
        blockedCount: 0,
        pendingItems: [],
        blockedItems: [],
        excludedInformational: [],
        missingRequiredExpenses: ['Warehouse Charges-LCL', 'Freight & Transport - Import SEA'],
        expenseCriteriaWarnings: ["Shipment Type (LCL/FCL) not set — expected expenses can't be checked"],
      },
    });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(step7State);
    vi.mocked(shipmentWizardService.freezeShipment).mockResolvedValueOnce({
      ...step7State,
      shipment: { ...step7State.shipment, isFrozen: true },
    });

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const workspace = await screen.findByRole('region', { name: /Active Milestone Workspace/i });
    expect(within(workspace).getByText('Warehouse Charges-LCL')).toBeInTheDocument();
    expect(within(workspace).getByText('Freight & Transport - Import SEA')).toBeInTheDocument();
    expect(within(workspace).getByText(/Shipment Type \(LCL\/FCL\) not set/i)).toBeInTheDocument();

    fireEvent.click(within(workspace).getByRole('button', { name: /^Freeze Shipment$/i }));
    const dialog = await screen.findByRole('alertdialog');
    expect(
      within(dialog).getByText(
        /SHP-001 \(LCL · EXW\) is missing required expenses: Warehouse Charges-LCL, Freight & Transport - Import SEA/i,
      ),
    ).toBeInTheDocument();
    expect(within(dialog).getByText(/Shipment Type \(LCL\/FCL\) not set/i)).toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole('button', { name: /Freeze anyway/i }));
    await waitFor(() => {
      expect(shipmentWizardService.freezeShipment).toHaveBeenCalledWith({
        shipmentId: 'SHP-001',
        confirmIncompleteFreeze: true,
        overrideReason: undefined,
      });
    });
  });

  it('Step 7 (Tally Prime): renders shipment & expense vouchers, opens preview/batch dialogs, and refreshes wizard state', async () => {
    const step7TallyState = buildWizardStateSHP001({ currentStepKey: 'tally_prime' });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(step7TallyState);
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      livePushEnabled: true,
      tallyCompanyName: 'Acme Imports Pvt Ltd',
    } as never);
    vi.mocked(tallyService.listEligibleShipments).mockResolvedValue([
      {
        shipmentId: 'SHP-001',
        invoiceNumber: 'INV-2026-001',
        supplierName: 'Acme Precision Ltd',
        beNumber: '7788990',
        deliveryDate: '2026-11-28',
        invoiceAmountInr: 2100000,
        customsDutyTotalInr: 450000,
        eligible: true,
        eligibilityBadge: 'Ready',
        invoiceStatus: 'PUSHED',
        invoiceVoucherNumber: '104',
        boeStatus: '',
        boeVoucherNumber: '',
        changedAfterPush: false,
      } as never,
    ]);
    vi.mocked(tallyService.listEligibleExpenseInvoices).mockResolvedValue([
      {
        expenseInvoiceId: 'EXP-1',
        shipmentId: 'SHP-001',
        invoiceNo: 'BILL-01',
        invoiceDate: '2026-11-20',
        serviceProviderName: 'Swift CHA',
        isPaidByClearingAgent: false,
        netPayableInr: 11800,
        eligible: true,
        needsMapping: false,
        eligibilityBadge: 'Ready',
        billStatus: '',
        billVoucherNumber: '',
        chaStatus: '',
        chaVoucherNumber: '',
        changedAfterPush: false,
      } as never,
    ]);

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const workspace = await screen.findByRole('region', { name: /Active Milestone Workspace/i });

    expect(await within(workspace).findByText('Pushed (Vch #104)')).toBeInTheDocument();
    expect(within(workspace).getByText('BILL-01')).toBeInTheDocument();
    expect(within(workspace).queryByText(/Payment Voucher/i)).not.toBeInTheDocument();

    // Open Shipment Voucher Preview Dialog & trigger mutation
    fireEvent.click(within(workspace).getByRole('button', { name: /Preview & Push Vouchers/i }));
    const vchDialog = await screen.findByTestId('mock-tally-voucher-dialog');
    expect(within(vchDialog).getByText('VoucherDialog:SHP-001')).toBeInTheDocument();
    fireEvent.click(within(vchDialog).getByRole('button', { name: /Trigger Voucher Mutated/i }));
    await waitFor(() => expect(shipmentWizardService.getWizardState).toHaveBeenCalledTimes(2));

    // Open Single Expense Preview Dialog
    fireEvent.click(within(workspace).getByRole('button', { name: /^Preview$/i }));
    const expDialog = await screen.findByTestId('mock-tally-expense-dialog');
    expect(within(expDialog).getByText('ExpenseDialog:EXP-1')).toBeInTheDocument();

    // Select ready expense and open Batch Expense Preview Dialog
    fireEvent.click(within(workspace).getByRole('checkbox', { name: /Select BILL-01/i }));
    fireEvent.click(within(workspace).getByRole('button', { name: /Preview & Push Selected/i }));
    const batchDialog = await screen.findByTestId('mock-tally-batch-dialog');
    expect(within(batchDialog).getByText('BatchDialog:EXP-1')).toBeInTheDocument();
  });

  it('Step 7 (Tally Prime): shows guidance links to Step 4 & Step 6 when empty, and enforces tally.push RBAC', async () => {
    vi.mocked(securityService.getMySession).mockResolvedValueOnce({
      userId: 'USR-OP',
      username: 'operator',
      role: 'operator',
      permissions: ['data.read', 'data.write'],
    } as never);
    const step7TallyState = buildWizardStateSHP001({ currentStepKey: 'tally_prime' });
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValueOnce(step7TallyState);
    vi.mocked(tallyService.getSettings).mockResolvedValueOnce({
      livePushEnabled: true,
      tallyCompanyName: 'Acme Imports Pvt Ltd',
    } as never);
    vi.mocked(tallyService.listEligibleShipments).mockResolvedValueOnce([]);
    vi.mocked(tallyService.listEligibleExpenseInvoices).mockResolvedValueOnce([]);
    vi.mocked(shipmentWizardService.setActiveStep).mockResolvedValue();

    renderWizard('/shipment-wizard?shipmentId=SHP-001');
    const workspace = await screen.findByRole('region', { name: /Active Milestone Workspace/i });

    expect(await within(workspace).findByText(/Read-only Tally access/i)).toBeInTheDocument();
    expect(
      within(workspace).getByText(/Shipment not yet eligible for Tally Purchase\/BOE vouchers/i),
    ).toBeInTheDocument();
    expect(
      within(workspace).getByText(/No expense bills recorded for this shipment/i),
    ).toBeInTheDocument();

    fireEvent.click(within(workspace).getByRole('button', { name: /Go to BOE Final Copy/i }));
    await waitFor(() =>
      expect(shipmentWizardService.setActiveStep).toHaveBeenCalledWith('SHP-001', 'boe_final_copy'),
    );
  });
});
