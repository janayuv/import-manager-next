import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { ShipmentsPage } from '@/pages/ShipmentsPage';
import { subscribeAppActions } from '@/lib/app-events';
import {
  buildInsuranceIntimationEmailDraft,
  exportOpenCoverDeclarationExcel,
} from '@/lib/insurance-declaration-export';
import { openExternalURL } from '@/services/app-service';
import {
  insuranceService,
  type OpenCoverConfig,
  type ShipmentInsuranceDetail,
} from '@/services/insurance-service';
import { optionsService, supplierService } from '@/services/master-service';
import { securityService } from '@/services/security-service';
import { shipmentService, type Shipment } from '@/services/shipment-invoice-service';

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn(),
    getMySession: vi.fn(),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  optionsService: {
    listAll: vi.fn().mockResolvedValue({}),
  },
  supplierService: {
    list: vi.fn().mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 }),
  },
}));

vi.mock('@/services/shipment-invoice-service', () => ({
  shipmentService: {
    list: vi.fn(),
    getById: vi.fn(),
    getDetail: vi.fn(),
    checkDuplicate: vi.fn().mockResolvedValue(null),
    create: vi.fn(),
    update: vi.fn(),
    freeze: vi.fn(),
    unfreeze: vi.fn(),
    delete: vi.fn(),
    checkReadyForDelivery: vi.fn().mockResolvedValue(0),
    downloadTemplateCsv: vi.fn(),
    importCsv: vi.fn(),
    listContainers: vi.fn().mockResolvedValue([]),
  },
}));

vi.mock('@/services/insurance-service', () => ({
  insuranceService: {
    getConfig: vi.fn(),
    saveConfig: vi.fn(),
    getForShipment: vi.fn(),
    listStatusesForShipments: vi.fn(),
    saveIntimation: vi.fn(),
    markEmailSent: vi.fn(),
    recordPolicyNumber: vi.fn(),
    listOverdue: vi.fn(),
    getOverdueCount: vi.fn(),
  },
}));

vi.mock('@/lib/insurance-declaration-export', () => ({
  exportOpenCoverDeclarationExcel: vi.fn().mockResolvedValue(undefined),
  buildInsuranceIntimationEmailDraft: vi.fn().mockReturnValue({
    to: 'agent@insurer.com',
    cc: 'ops@company.com',
    subject: 'Open Cover Insurance Intimation - Invoice INV-101',
    body: 'Dear Agent,\nPlease issue policy.',
    mailtoUrl: 'mailto:agent@insurer.com?subject=Open%20Cover',
  }),
}));

vi.mock('@/services/app-service', () => ({
  openExternalURL: vi.fn().mockResolvedValue(undefined),
}));

const MOCK_SHIPMENT_FOB: Shipment = {
  id: 'SHP-1',
  supplierId: 'SUP-1',
  supplierName: 'Korea Steel Co',
  invoiceNumber: 'INV-101',
  invoiceDate: '2026-12-01',
  goodsCategory: 'Steel Coils',
  invoiceValue: 10000,
  invoiceCurrency: 'USD',
  incoterm: 'FOB',
  shipmentMode: 'Sea',
  shipmentType: 'FCL',
  blAwbNumber: 'BL-101',
  blAwbDate: '2026-12-02',
  vesselName: 'MV Horizon',
  containerNumber: 'CONT-1',
  grossWeightKg: 12000,
  etd: '2026-12-02',
  eta: '2026-12-20',
  status: 'in-transit',
  dateOfDelivery: '',
  isFrozen: false,
  createdAt: '2026-12-01',
};

const MOCK_SHIPMENT_CIF_FROZEN: Shipment = {
  id: 'SHP-2',
  supplierId: 'SUP-2',
  supplierName: 'Euro Tech GmbH',
  invoiceNumber: 'INV-202',
  invoiceDate: '2026-12-03',
  goodsCategory: 'Valves',
  invoiceValue: 5000,
  invoiceCurrency: 'EUR',
  incoterm: 'CIF',
  shipmentMode: 'Air',
  shipmentType: 'Air Cargo',
  blAwbNumber: 'AWB-202',
  blAwbDate: '2026-12-04',
  vesselName: 'LH-760',
  containerNumber: '',
  grossWeightKg: 400,
  etd: '2026-12-04',
  eta: '2026-12-07',
  status: 'delivered',
  dateOfDelivery: '2026-12-08',
  isFrozen: true,
  createdAt: '2026-12-03',
};

const MOCK_CONFIG: OpenCoverConfig = {
  openCoverPolicyNumber: 'OC-2026-999',
  agentName: 'Rahul Sharma',
  agentEmail: 'agent@insurer.com',
  agentCc: 'ops@company.com',
  defaultLocationTo: 'Pune Plant',
  defaultPortOfDischarge: 'Nhava Sheva',
  defaultPackaging: 'Wooden Crates',
  policyReminderDays: 7,
};

function makeDetail(overrides: Partial<ShipmentInsuranceDetail> = {}): ShipmentInsuranceDetail {
  return {
    id: '',
    shipmentId: 'SHP-1',
    supplierName: 'Korea Steel Co',
    invoiceNumber: 'INV-101',
    invoiceDate: '2026-12-01',
    incoterm: 'FOB',
    isBuyerScope: true,
    decision: 'PENDING',
    decisionReason: '',
    decidedBy: '',
    decidedAt: '',
    descriptionOfGoods: 'Steel Coils',
    packaging: 'Wooden Crates',
    invoiceCurrency: 'USD',
    invoiceValueFc: 10000,
    cbicRateDate: '2026-12-11',
    cbicExchangeRate: 85.5,
    cbicNotificationNo: 'CBIC-88/2026',
    liveCbicRate: 85.5,
    liveCbicDate: '2026-12-11',
    liveCbicNotificationNo: 'CBIC-88/2026',
    cbicRateMissing: false,
    invoiceValueInr: 855000,
    invoiceValuePlus10Inr: 940500,
    finalSumInsuredInr: 940500,
    transitMode: 'Sea',
    locationFrom: 'South Korea',
    locationTo: 'Pune Plant',
    portOfLoading: 'Busan',
    portOfDischarge: 'Nhava Sheva',
    blAwbLrGrNo: 'BL-101',
    blAwbLrGrDate: '2026-12-02',
    emailSentAt: '',
    emailSentTo: '',
    emailSubject: '',
    policyNumber: '',
    policyDate: '',
    policyEnteredAt: '',
    policyEnteredBy: '',
    remarks: '',
    derivedStatus: 'PENDING_DECISION',
    daysSinceEmailSent: 0,
    isOverdue: false,
    reminderDays: 7,
    isFrozen: false,
    createdAt: '',
    updatedAt: '',
    ...overrides,
  };
}

describe('Shipments Open Cover Insurance Intimation UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: {
        writeText: vi.fn().mockResolvedValue(undefined),
      },
    });
    vi.mocked(securityService.getAuthSetupStatus).mockResolvedValue({
      needsSetup: false,
      adminUsername: 'admin',
      recoveryMode: false,
      totpEnabled: false,
    });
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
    vi.mocked(optionsService.listAll).mockResolvedValue({});
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [],
      totalCount: 0,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [MOCK_SHIPMENT_FOB, MOCK_SHIPMENT_CIF_FROZEN],
      totalCount: 2,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(insuranceService.getConfig).mockResolvedValue(MOCK_CONFIG);
    vi.mocked(insuranceService.getOverdueCount).mockResolvedValue(2);
    vi.mocked(insuranceService.listStatusesForShipments).mockResolvedValue({
      'SHP-1': {
        shipmentId: 'SHP-1',
        incoterm: 'FOB',
        isBuyerScope: true,
        decision: 'APPLY',
        emailSentAt: '2026-12-01',
        policyNumber: '',
        derivedStatus: 'OVERDUE_POLICY',
        daysSinceEmailSent: 10,
        isOverdue: true,
      },
      'SHP-2': {
        shipmentId: 'SHP-2',
        incoterm: 'CIF',
        isBuyerScope: false,
        decision: 'PENDING',
        emailSentAt: '',
        policyNumber: '',
        derivedStatus: 'PENDING_DECISION',
        daysSinceEmailSent: 0,
        isOverdue: false,
      },
    });
  });

  it('fetches batch statuses & overdue count, renders overdue banner, and shows insurance action button on frozen & non-frozen rows', async () => {
    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-101')).toBeInTheDocument();
      expect(screen.getByText('INV-202')).toBeInTheDocument();
    });

    await waitFor(() => {
      expect(insuranceService.listStatusesForShipments).toHaveBeenCalledWith(['SHP-1', 'SHP-2']);
      expect(insuranceService.getOverdueCount).toHaveBeenCalled();
    });

    expect(screen.getByText(/2 shipment/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Show Overdue Only/i })).toBeInTheDocument();

    const shp1Btn = screen.getByRole('button', { name: 'Insurance intimation for SHP-1' });
    const shp2FrozenBtn = screen.getByRole('button', { name: 'Insurance intimation for SHP-2' });
    expect(shp1Btn).toBeEnabled();
    expect(shp2FrozenBtn).toBeEnabled();
  });

  it('loads overdue shipments via listOverdue + getById regardless of pagination when Show Overdue Only or ?insuranceFilter=overdue is active', async () => {
    const overdueLaterPageShipment: Shipment = {
      ...MOCK_SHIPMENT_FOB,
      id: 'SHP-99',
      invoiceNumber: 'INV-LATE-99',
    };
    vi.mocked(insuranceService.listOverdue).mockResolvedValue([
      {
        shipmentId: 'SHP-99',
        supplierId: 'SUP-1',
        supplierName: 'Korea Steel Co',
        invoiceNumber: 'INV-LATE-99',
        invoiceDate: '2026-11-20',
        incoterm: 'FOB',
        emailSentAt: '2026-11-25',
        emailSentTo: 'agent@insurer.com',
        daysElapsed: 16,
        reminderDays: 7,
        finalSumInsuredInr: 940500,
      },
    ]);
    vi.mocked(shipmentService.getById).mockResolvedValue(overdueLaterPageShipment);

    render(
      <MemoryRouter initialEntries={['/shipments?insuranceFilter=overdue']}>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(insuranceService.listOverdue).toHaveBeenCalled();
      expect(shipmentService.getById).toHaveBeenCalledWith('SHP-99');
      expect(screen.getByText('INV-LATE-99')).toBeInTheDocument();
    });
  });

  it('opens ShipmentInsuranceDialog for FOB, auto-recalculates INR + 10%, saves decision, exports xlsx, copies/opens email, marks sent, and records policy number', async () => {
    const initialDetail = makeDetail();
    const savedApplyDetail = makeDetail({
      id: 'SII-1',
      decision: 'APPLY',
      cbicExchangeRate: 86,
      invoiceValueInr: 860000,
      invoiceValuePlus10Inr: 946000,
      finalSumInsuredInr: 946000,
      derivedStatus: 'APPLY_DRAFT',
    });
    const emailSentDetail = makeDetail({
      ...savedApplyDetail,
      emailSentAt: '2026-12-11',
      emailSentTo: 'agent@insurer.com',
      derivedStatus: 'EMAIL_SENT_AWAITING_POLICY',
    });
    const policySavedDetail = makeDetail({
      ...emailSentDetail,
      policyNumber: 'POL-2026-001',
      policyDate: '2026-12-12',
      remarks: 'Issued cleanly',
      derivedStatus: 'POLICY_RECEIVED',
    });

    vi.mocked(insuranceService.getForShipment).mockResolvedValue(initialDetail);
    vi.mocked(insuranceService.saveIntimation).mockResolvedValue(savedApplyDetail);
    vi.mocked(insuranceService.markEmailSent).mockResolvedValue(emailSentDetail);
    vi.mocked(insuranceService.recordPolicyNumber).mockResolvedValue(policySavedDetail);

    const emittedActions: string[] = [];
    const unsubscribe = subscribeAppActions((action) => {
      emittedActions.push(action.type);
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Insurance intimation for SHP-1' })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Insurance intimation for SHP-1' }));

    await waitFor(() => {
      expect(insuranceService.getForShipment).toHaveBeenCalledWith('SHP-1');
      expect(screen.getByText(/Buyer Scope — Open Cover Applicable/i)).toBeInTheDocument();
    });

    // Live rate and +10% auto-populated
    const rateInput = screen.getByLabelText(/CBIC Exchange Rate/i);
    expect(rateInput).toHaveValue(85.5);
    const sumInsuredInput = screen.getByLabelText(/Final Sum Insured/i);
    expect(sumInsuredInput).toHaveValue(940500);

    // Edit CBIC rate -> auto-recalculates Invoice Value INR, +10%, and Final Sum Insured
    fireEvent.change(rateInput, { target: { value: '86' } });
    await waitFor(() => {
      expect(sumInsuredInput).toHaveValue(946000);
    });

    // Choose Apply Insurance and save
    fireEvent.click(screen.getByRole('button', { name: /Apply Insurance/i }));
    fireEvent.click(screen.getByRole('button', { name: /Save Decision & Details/i }));

    await waitFor(() => {
      expect(insuranceService.saveIntimation).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-1',
          decision: 'APPLY',
          cbicExchangeRate: 86,
          finalSumInsuredInr: 946000,
        }),
      );
    });

    // Export Excel
    fireEvent.click(screen.getByRole('button', { name: /Export Declaration/i }));
    await waitFor(() => {
      expect(exportOpenCoverDeclarationExcel).toHaveBeenCalledWith(
        [
          expect.objectContaining({
            slNo: 1,
            invoiceNumber: 'INV-101',
            invoiceValueInr: 860000,
            finalSumInsuredInr: 946000,
          }),
        ],
      );
    });

    // Copy Email Draft & Open Mail App
    fireEvent.click(screen.getByRole('button', { name: /Copy Email Draft/i }));
    await waitFor(() => {
      expect(buildInsuranceIntimationEmailDraft).toHaveBeenCalled();
      expect(navigator.clipboard.writeText).toHaveBeenCalled();
    });

    fireEvent.click(screen.getByRole('button', { name: /Open Mail App/i }));
    await waitFor(() => {
      expect(openExternalURL).toHaveBeenCalledWith('mailto:agent@insurer.com?subject=Open%20Cover');
    });

    // Mark Email Sent
    fireEvent.click(screen.getByRole('button', { name: /Mark Email Sent/i }));
    await waitFor(() => {
      expect(insuranceService.markEmailSent).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-1',
          emailSentTo: 'agent@insurer.com',
        }),
      );
    });

    // Record Policy No.
    fireEvent.change(screen.getByLabelText(/Policy No\./i), {
      target: { value: 'POL-2026-001' },
    });
    fireEvent.change(screen.getByLabelText(/Policy Date/i), {
      target: { value: '2026-12-12' },
    });
    fireEvent.change(screen.getByLabelText(/Remarks/i), {
      target: { value: 'Issued cleanly' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Save Policy No\./i }));

    await waitFor(() => {
      expect(insuranceService.recordPolicyNumber).toHaveBeenCalledWith({
        shipmentId: 'SHP-1',
        policyNumber: 'POL-2026-001',
        policyDate: '2026-12-12',
        remarks: 'Issued cleanly',
      });
    });

    expect(emittedActions.filter((t) => t === 'insurance-updated').length).toBeGreaterThanOrEqual(3);
    unsubscribe();
  });

  it('shows Seller Scope badge, missing CBIC rate warning, Not Required decision option, and allows Policy No. entry on frozen shipments', async () => {
    const cifDetail = makeDetail({
      shipmentId: 'SHP-2',
      supplierName: 'Euro Tech GmbH',
      invoiceNumber: 'INV-202',
      incoterm: 'CIF',
      isBuyerScope: false,
      invoiceCurrency: 'EUR',
      invoiceValueFc: 5000,
      cbicExchangeRate: 0,
      liveCbicRate: 0,
      cbicRateMissing: true,
      invoiceValueInr: 0,
      invoiceValuePlus10Inr: 0,
      finalSumInsuredInr: 0,
      isFrozen: true,
    });

    vi.mocked(insuranceService.getForShipment).mockResolvedValue(cifDetail);
    vi.mocked(insuranceService.saveIntimation).mockResolvedValue({
      ...cifDetail,
      decision: 'NOT_REQUIRED',
      decisionReason: 'Covered by seller CIF',
      derivedStatus: 'NOT_REQUIRED',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Insurance intimation for SHP-2' })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Insurance intimation for SHP-2' }));

    await waitFor(() => {
      expect(screen.getByText(/Seller Scope — Insurance Included by Seller/i)).toBeInTheDocument();
      expect(screen.getByText(/CBIC rate.*missing|not available/i)).toBeInTheDocument();
    });

    // Frozen shipment still allows Policy No. input
    expect(screen.getByLabelText(/Policy No\./i)).toBeEnabled();
    expect(screen.getByRole('button', { name: /Save Policy No\./i })).toBeEnabled();

    // Choose Not Required & save
    fireEvent.click(screen.getByRole('button', { name: /Not Required/i }));
    fireEvent.change(screen.getByLabelText(/Decision Reason/i), {
      target: { value: 'Covered by seller CIF' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Save Decision & Details/i }));

    await waitFor(() => {
      expect(insuranceService.saveIntimation).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-2',
          decision: 'NOT_REQUIRED',
          decisionReason: 'Covered by seller CIF',
        }),
      );
    });
  });

  it('paginates overdue shipments by pageSize across pages when overdue filter is active', async () => {
    const overdueShipments: Shipment[] = Array.from({ length: 12 }, (_, idx) => {
      const num = String(idx + 1).padStart(2, '0');
      return {
        ...MOCK_SHIPMENT_FOB,
        id: `SHP-OVR-${num}`,
        invoiceNumber: `INV-OVR-${num}`,
      };
    });

    vi.mocked(insuranceService.listOverdue).mockResolvedValue(
      overdueShipments.map((s) => ({
        shipmentId: s.id,
        supplierId: s.supplierId,
        supplierName: s.supplierName ?? 'Korea Steel Co',
        invoiceNumber: s.invoiceNumber,
        invoiceDate: s.invoiceDate,
        incoterm: s.incoterm,
        emailSentAt: '2026-11-25',
        emailSentTo: 'agent@insurer.com',
        daysElapsed: 16,
        reminderDays: 7,
        finalSumInsuredInr: 940500,
      })),
    );
    vi.mocked(shipmentService.getById).mockImplementation(async (id: string) => {
      const found = overdueShipments.find((s) => s.id === id);
      if (!found) throw new Error(`Not found: ${id}`);
      return found;
    });

    render(
      <MemoryRouter initialEntries={['/shipments?insuranceFilter=overdue']}>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-OVR-01')).toBeInTheDocument();
      expect(screen.getByText('INV-OVR-10')).toBeInTheDocument();
    });

    expect(screen.queryByText('INV-OVR-11')).not.toBeInTheDocument();
    expect(screen.queryByText('INV-OVR-12')).not.toBeInTheDocument();
    expect(screen.getByText('Page 1 of 2')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Next' }));

    await waitFor(() => {
      expect(screen.getByText('INV-OVR-11')).toBeInTheDocument();
      expect(screen.getByText('INV-OVR-12')).toBeInTheDocument();
    });

    expect(screen.queryByText('INV-OVR-01')).not.toBeInTheDocument();
    expect(screen.getByText('Page 2 of 2')).toBeInTheDocument();
  });

  it('uses local calendar date rather than UTC date for default emailSentAt and missing CBIC rate date', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(2026, 11, 11, 0, 30, 0));
    const toIsoSpy = vi
      .spyOn(Date.prototype, 'toISOString')
      .mockReturnValue('2026-12-10T19:00:00.000Z');

    try {
      const missingRateDetail = makeDetail({
        shipmentId: 'SHP-1',
        cbicRateDate: '',
        cbicExchangeRate: 0,
        liveCbicRate: 0,
        liveCbicDate: '',
        cbicRateMissing: true,
        emailSentAt: '',
      });
      vi.mocked(insuranceService.getForShipment).mockResolvedValue(missingRateDetail);

      render(
        <MemoryRouter>
          <AuthProvider>
            <ShipmentsPage />
          </AuthProvider>
        </MemoryRouter>,
      );

      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Insurance intimation for SHP-1' })).toBeInTheDocument();
      });

      fireEvent.click(screen.getByRole('button', { name: 'Insurance intimation for SHP-1' }));

      await waitFor(() => {
        expect(screen.getByLabelText(/CBIC Rate Date/i)).toBeInTheDocument();
      });

      expect(screen.getByLabelText(/CBIC Rate Date/i)).toHaveValue('2026-12-11');
      expect(screen.getByLabelText(/Email Sent Date/i)).toHaveValue('2026-12-11');
    } finally {
      toIsoSpy.mockRestore();
      vi.useRealTimers();
    }
  });
});
