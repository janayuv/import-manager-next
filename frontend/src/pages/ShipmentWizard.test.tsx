import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { ShipmentWizardPage } from '@/pages/ShipmentWizardPage';
import { securityService } from '@/services/security-service';
import {
  shipmentWizardService,
  type ShipmentWizardState,
  type ShipmentWizardSummary,
} from '@/services/shipment-wizard-service';

vi.mock('../../bindings/github.com/janayuv/import-manager-next/backend/services/shipment_wizard/service.js', () => ({}));

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn(),
    getMySession: vi.fn(),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  optionsService: {
    listAll: vi.fn().mockResolvedValue({ currencies: [], incoterms: [] }),
  },
  supplierService: {
    list: vi.fn().mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 }),
  },
}));

vi.mock('@/services/expense-service', () => ({
  expenseService: {
    listServiceProviders: vi.fn().mockResolvedValue([]),
    listExpenseTypes: vi.fn().mockResolvedValue([]),
    listExpenseInvoices: vi.fn().mockResolvedValue([]),
  },
}));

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
      saveStepFreightAndDO: vi.fn(),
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
      totalMilestones: 7,
      beNumber: '',
      boeStage: '',
      doStatus: 'HOLD_CHARGES',
      freightLinerChargeStatus: 'PENDING',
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
      completedCount: 11,
      optionalCount: 0,
      blockedCount: 0,
      pendingCount: 0,
      inProgressCount: 0,
      totalTrackedCount: 11,
      completionPercent: 100,
      completedMilestones: 7,
      totalMilestones: 7,
      beNumber: '9876543',
      boeStage: 'FINAL_COPY',
      doStatus: 'RELEASED',
      freightLinerChargeStatus: 'PAID',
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
      completedCount: 10,
      optionalCount: 0,
      blockedCount: 0,
      pendingCount: 1,
      inProgressCount: 0,
      totalTrackedCount: 11,
      completionPercent: 91,
      completedMilestones: 6,
      totalMilestones: 7,
      beNumber: '7654321',
      boeStage: 'FINAL_COPY',
      doStatus: 'RELEASED',
      freightLinerChargeStatus: 'PAID',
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
      doStatus: 'HOLD_CHARGES',
      freightLinerChargeStatus: 'PENDING',
      isFrozen: false,
      createdAt: '2026-11-10 09:00:00',
    },
    currentStepKey: 'boe_first_copy',
    overallStatus: 'IN_PROGRESS',
    freezeOverrideConfirmed: false,
    lastSyncedAt: '2026-11-28 10:00:00',
    completionPercent: 9,
    milestones: [
      { milestoneKey: 'received_invoice', title: 'Received Invoice', stepNumber: 1, status: 'COMPLETED', completedCount: 2, totalCount: 2 },
      { milestoneKey: 'bl_awb', title: 'BL / AWB Details', stepNumber: 2, status: 'PENDING', completedCount: 0, totalCount: 1 },
      { milestoneKey: 'boe_first_copy', title: 'BOE First Copy', stepNumber: 3, status: 'PENDING', completedCount: 0, totalCount: 2 },
      { milestoneKey: 'boe_final_copy', title: 'BOE Final Copy & DO', stepNumber: 4, status: 'PENDING', completedCount: 0, totalCount: 3 },
      { milestoneKey: 'delivery_warehouse', title: 'Delivery / Warehouse', stepNumber: 5, status: 'PENDING', completedCount: 0, totalCount: 1 },
      { milestoneKey: 'expenses', title: 'Expenses Entry', stepNumber: 6, status: 'PENDING', completedCount: 0, totalCount: 1 },
      { milestoneKey: 'freeze', title: 'All Done — Freeze', stepNumber: 7, status: 'PENDING', completedCount: 0, totalCount: 1 },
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
        id: 'SCA-3',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'received_invoice',
        activityCode: 'SUPPLIER_PAYMENT',
        label: 'Supplier Payment',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: true,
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
        id: 'SCA-8',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'boe_final_copy',
        activityCode: 'FREIGHT_LINER_CHARGES',
        label: 'Freight & Liner Charges',
        status: 'PENDING',
        derivedStatus: 'PENDING',
        isStatusPinned: false,
        isInformational: false,
      },
      {
        id: 'SCA-9',
        workflowId: 'SCW-001',
        shipmentId: 'SHP-001',
        milestoneKey: 'boe_final_copy',
        activityCode: 'DELIVERY_ORDER',
        label: 'Delivery Order (DO)',
        status: 'BLOCKED',
        derivedStatus: 'BLOCKED',
        isStatusPinned: false,
        isInformational: false,
        blockerReason: 'DO held pending liner charges',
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
    payments: [],
    supplierPaymentPaid: 0,
    supplierPaymentPending: 25400,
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
      excludedInformational: ['SUPPLIER_PAYMENT'],
      supplierPaymentStatus: 'PENDING',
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
    });
    vi.mocked(securityService.getMySession).mockResolvedValue({
      sessionId: 'sess-1',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write', 'role.write'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });
    vi.mocked(shipmentWizardService.listShipments).mockResolvedValue(buildQueueFixtures());
    vi.mocked(shipmentWizardService.getWizardState).mockResolvedValue(buildWizardStateSHP001());
    vi.mocked(shipmentWizardService.setActiveStep).mockResolvedValue();
    vi.mocked(shipmentWizardService.setActivityStatus).mockResolvedValue(buildWizardStateSHP001());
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
    expect(within(shp1Card).getByText('DO Hold')).toBeInTheDocument();

    const shp2Card = within(queue).getByRole('button', { name: /SHP-002/i });
    expect(within(shp2Card).getByText('100%')).toBeInTheDocument();
    expect(within(shp2Card).getByText('Frozen')).toBeInTheDocument();

    const shp3Card = within(queue).getByRole('button', { name: /SHP-003/i });
    expect(within(shp3Card).getByText('91%')).toBeInTheDocument();
    expect(within(shp3Card).getByText('Ready to Freeze')).toBeInTheDocument();

    const filterGroup = within(queue).getByRole('group', { name: /Queue status filters/i });
    const expectedTabs: Array<[string, string]> = [
      ['In Progress', 'in_progress'],
      ['In Warehouse', 'in_warehouse'],
      ['DO Hold', 'do_hold'],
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
