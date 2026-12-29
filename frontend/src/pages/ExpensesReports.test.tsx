import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { toast } from 'sonner';
import { AuthProvider } from '@/contexts/AuthContext';
import {
  EXPENSE_DRAFT_STORAGE_BASE,
  getUserScopedStorageKey,
} from '@/lib/session-cleanup';
import { ExpenseReportsPage } from '@/pages/ExpenseReportsPage';
import { ExpensesPage } from '@/pages/ExpensesPage';
import { LandedCostReportPage } from '@/pages/LandedCostReportPage';
import {
  expenseReportsService,
  expenseService,
  reportsService,
} from '@/services/expense-service';
import { supplierService } from '@/services/master-service';
import { shipmentService } from '@/services/shipment-invoice-service';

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
      permissions: ['data.read', 'data.write', 'data.delete'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    }),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/expense-service', async (importOriginal) => {
  const mod = await importOriginal<typeof import('@/services/expense-service')>();
  return {
    ...mod,
    expenseService: {
      listServiceProviders: vi.fn(),
      createServiceProvider: vi.fn(),
      updateServiceProvider: vi.fn(),
      deleteServiceProvider: vi.fn(),
      listExpenseTypes: vi.fn(),
      createExpenseType: vi.fn(),
      updateExpenseType: vi.fn(),
      deleteExpenseType: vi.fn(),
      previewCalculation: vi.fn(),
      mergeDuplicateLines: vi.fn(),
      listExpenseInvoices: vi.fn(),
      getExpenseInvoice: vi.fn(),
      createExpenseInvoice: vi.fn(),
      createExpenseInvoicesBatch: vi.fn(),
      updateExpenseInvoice: vi.fn(),
      deleteExpenseInvoice: vi.fn(),
      downloadBulkTemplateCsv: vi.fn(),
      importBulkCsv: vi.fn(),
      getShipmentExpenseChecklist: vi.fn().mockResolvedValue(null),
    },
    expenseReportsService: {
      getReport: vi.fn(),
    },
    reportsService: {
      getLandedCostReport: vi.fn(),
      exportLandedCostCsv: vi.fn(),
    },
  };
});

vi.mock('@/services/shipment-invoice-service', () => ({
  shipmentService: {
    list: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  supplierService: {
    list: vi.fn().mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 }),
  },
}));

describe('Stage 7: Import Expenses, 5-View Expense Reports & Landed Cost Report', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    if (typeof Element !== 'undefined' && !Element.prototype.scrollIntoView) {
      Element.prototype.scrollIntoView = vi.fn();
    }
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [],
      totalCount: 0,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.getShipmentExpenseChecklist).mockResolvedValue(null as never);
  });

  it('renders expense ledger and handles duplicate line merge in multi-line invoice dialog', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([
      {
        id: 'EINV-1',
        shipmentId: 'SH-1',
        shipmentInvoiceNo: 'INV-SH-1',
        serviceProviderId: 'SP-1',
        serviceProviderName: 'DHL Express',
        invoiceNo: 'DHL-101',
        invoiceDate: '2026-04-15',
        currency: 'INR',
        isPaidByClearingAgent: false,
        clearingAgentId: '',
        clearingAgentName: '',
        chaReimburseInvoiceNo: '',
        chaReimburseInvoiceDate: '',
        baseAmountPaise: 100000,
        totalCgstPaise: 9000,
        totalSgstPaise: 9000,
        totalIgstPaise: 0,
        totalTdsPaise: 2000,
        totalAmountPaise: 118000,
        roundOffPaise: 0,
        netAmountPaise: 116000,
        remarks: '',
        idempotencyKey: 'k1',
        version: 1,
        createdAt: '',
        updatedAt: '',
        lines: [],
      },
    ]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'DHL Express',
        gstin: '29AAACD1234F1Z5',
        state: 'Karnataka',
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
        name: 'Clearance',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-SH-1',
          invoiceDate: '2026-04-10',
          goodsCategory: 'Machinery',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'Active',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.mergeDuplicateLines).mockResolvedValue([
      {
        expenseTypeId: 'ET-1',
        amountPaise: 50000,
        isManualGst: false,
        roundOff: false,
        cgstRateBp: 900,
        sgstRateBp: 900,
        igstRateBp: 0,
        tdsRateBp: 200,
        cgstPaise: 4500,
        sgstPaise: 4500,
        igstPaise: 0,
        remarks: 'Combined',
      },
    ]);
    vi.mocked(expenseService.previewCalculation).mockResolvedValue({
      lines: [],
      baseAmountPaise: 50000,
      totalCgstPaise: 4500,
      totalSgstPaise: 4500,
      totalIgstPaise: 0,
      totalTdsPaise: 1000,
      totalAmountPaise: 59000,
      roundOffPaise: 0,
      netAmountPaise: 58000,
      totalAmountInr: 590,
      netAmountInr: 580,
      hasDuplicateType: false,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('DHL-101')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument()
    );

    // Add a second line with same default expenseTypeId -> triggers duplicate warning + 1-click combine
    fireEvent.click(screen.getByRole('button', { name: /Add Line/i }));
    await waitFor(() =>
      expect(screen.getByText(/Duplicate expense type detected across lines/i)).toBeInTheDocument()
    );

    fireEvent.click(screen.getByRole('button', { name: /Combine Duplicate Lines/i }));
    await waitFor(() => expect(expenseService.mergeDuplicateLines).toHaveBeenCalled());
  });

  it('supports toggling to manual GST amount entry for partial or non-eligible values', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([
      {
        id: 'EINV-1',
        shipmentId: 'SH-1',
        shipmentInvoiceNo: 'INV-SH-1',
        serviceProviderId: 'SP-1',
        serviceProviderName: 'Express CHA Services',
        invoiceNo: 'CHA-101',
        invoiceDate: '2026-04-18',
        currency: 'INR',
        isPaidByClearingAgent: false,
        clearingAgentId: '',
        clearingAgentName: '',
        chaReimburseInvoiceNo: '',
        chaReimburseInvoiceDate: '',
        baseAmountPaise: 900000,
        totalCgstPaise: 81000,
        totalSgstPaise: 81000,
        totalIgstPaise: 0,
        totalTdsPaise: 18000,
        totalAmountPaise: 1062000,
        roundOffPaise: 0,
        netAmountPaise: 1044000,
        remarks: 'Sample invoice',
        idempotencyKey: 'idem-1',
        version: 1,
        createdAt: '2026-04-18T00:00:00Z',
        updatedAt: '2026-04-18T00:00:00Z',
        lines: [],
      },
    ]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'Express CHA Services',
        gstin: '33AABCE1234F1Z5',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: 'Ramesh',
        contactEmail: 'ramesh@cha.in',
        contactPhone: '9876543210',
        createdAt: '2026-04-01T00:00:00Z',
      },
    ]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'ET-1',
        name: 'Customs Clearance',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '2026-04-01T00:00:00Z',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          invoiceNumber: 'INV-SH-1',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          status: 'In Transit',
          isFrozen: false,
        } as any,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(expenseService.previewCalculation).mockResolvedValue({
      lines: [
        {
          expenseTypeId: 'ET-1',
          amountPaise: 5000000,
          isManualGst: true,
          cgstRateBp: 180,
          sgstRateBp: 180,
          igstRateBp: 0,
          tdsRateBp: 200,
          cgstPaise: 90000,
          sgstPaise: 90000,
          igstPaise: 0,
          tdsPaise: 100000,
          totalPaise: 5180000,
          netPaise: 5080000,
          amountInr: 50000,
          totalInr: 51800,
          netInr: 50800,
          remarks: 'Partial GST',
        },
      ],
      baseAmountPaise: 5000000,
      totalCgstPaise: 90000,
      totalSgstPaise: 90000,
      totalIgstPaise: 0,
      totalTdsPaise: 100000,
      totalAmountPaise: 5180000,
      roundOffPaise: 0,
      netAmountPaise: 5080000,
      totalAmountInr: 51800,
      netAmountInr: 50800,
      hasDuplicateType: false,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('CHA-101')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument()
    );

    // Initial mode is Automatic (% Rate)
    expect(screen.getByRole('button', { name: /Automatic \(% Rate\)/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Manual GST Amount \(₹\)/i })).toBeInTheDocument();
    expect(screen.getByText('CGST%')).toBeInTheDocument();

    // Set basic amount so amountPaise > 0
    fireEvent.change(screen.getByLabelText('Basic (INR)'), { target: { value: '50000.00' } });

    // Switch to Manual GST Amount mode
    fireEvent.click(screen.getByRole('button', { name: /Manual GST Amount \(₹\)/i }));

    // Verify manual mode labels and active banner
    await waitFor(() => {
      expect(screen.getByText(/Manual GST Mode active/i)).toBeInTheDocument();
      expect(screen.getByText(/CGST \(₹\)/i)).toBeInTheDocument();
      expect(screen.getByText(/SGST \(₹\)/i)).toBeInTheDocument();
      expect(screen.getByText(/IGST \(₹\)/i)).toBeInTheDocument();
    });

    // Enter manual CGST
    fireEvent.change(screen.getByLabelText('CGST Amount (INR)'), { target: { value: '900.00' } });

    await waitFor(() => {
      expect(expenseService.previewCalculation).toHaveBeenCalledWith(
        expect.arrayContaining([
          expect.objectContaining({
            isManualGst: true,
            cgstPaise: 90000,
          }),
        ])
      );
    });
  });

  it('switches Expense Reports across views and renders Landed Cost rows excluding IGST', async () => {
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([]);
    vi.mocked(expenseReportsService.getReport).mockResolvedValue({
      viewMode: 'detailed',
      detailedRows: [
        {
          expenseId: 'EXP-1',
          expenseInvoiceId: 'EINV-1',
          shipmentId: 'SH-1',
          shipmentInvoiceNo: 'INV-100',
          serviceProviderId: 'SP-1',
          serviceProviderName: 'DHL Express',
          expenseTypeId: 'ET-1',
          expenseTypeName: 'Clearance',
          invoiceNo: 'DHL-101',
          invoiceDate: '2026-04-15',
          isPaidByClearingAgent: false,
          clearingAgentId: '',
          clearingAgentName: '',
          chaReimburseInvoiceNo: '',
          chaReimburseInvoiceDate: '',
          amountPaise: 100000,
          cgstPaise: 9000,
          sgstPaise: 9000,
          igstPaise: 0,
          tdsPaise: 2000,
          totalPaise: 118000,
          netPaise: 116000,
          remarks: '',
        },
      ],
      groupedRows: [],
      totalLines: 1,
      totalBasePaise: 100000,
      totalTaxPaise: 18000,
      totalTdsPaise: 2000,
      totalGrossPaise: 118000,
      totalNetPaise: 116000,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpenseReportsPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('DHL-101')).toBeInTheDocument());
    expect(screen.getByText('Invoice Total')).toBeInTheDocument();
    expect(screen.getByText('INR 1,180')).toBeInTheDocument();

    const byTypeTab = screen.getByRole('tab', { name: /By Expense Type/i });
    fireEvent.mouseDown(byTypeTab);
    fireEvent.click(byTypeTab);

    await waitFor(() =>
      expect(expenseReportsService.getReport).toHaveBeenCalledWith(
        expect.objectContaining({ viewMode: 'summary-by-type' })
      )
    );

    vi.mocked(reportsService.getLandedCostReport).mockResolvedValue({
      rows: [
        {
          supplier: 'Bosch GmbH',
          supplierId: 'SUP-1',
          invoiceNo: 'INV-LDC-1',
          invoiceDate: '2026-04-15',
          partNo: 'PN-100',
          description: 'High Pressure Pump',
          unit: 'PCS',
          qty: 2,
          unitPrice: 100,
          materialValue: 16000,
          assessableValue: 18000,
          bcdAmount: 1350,
          swsAmount: 135,
          igstAmount: 3507.3,
          boeInterest: 0,
          expensesTotal: 6000,
          ldcPerQty: 11742.5,
        },
      ],
      summary: {
        totalRows: 1,
        totalQuantity: 2,
        totalMaterialValue: 16000,
        totalAssessableValue: 18000,
        totalBasicDuties: 1485,
        totalIgst: 3507.3,
        totalBoeInterest: 0,
        totalBasicExpenses: 6000,
        totalLandedCostExIgst: 23485,
      },
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <LandedCostReportPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('PN-100')).toBeInTheDocument());
    expect(screen.getByText('11742.5000')).toBeInTheDocument();
    expect(screen.getAllByText('BOE Interest').length).toBeGreaterThan(0);
  });

  it('opens Manage Service Providers and Manage Expense Types dialogs from the multi-line invoice modal', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'DHL Express',
        gstin: '27AAAAA0000A1Z5',
        state: 'Maharashtra',
        gstTreatment: 'AUTO',
        contactPerson: 'Rahul',
        contactEmail: 'rahul@dhl.com',
        contactPhone: '9876543210',
        createdAt: '2026-04-01',
      },
    ]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'ET-1',
        name: 'Customs Clearance',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '2026-04-01',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          supplierId: 'SUP-1',
          supplierName: 'Overseas Supplier Ltd',
          invoiceNumber: 'INV-SH-1',
          invoiceDate: '2026-04-10',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'FOB',
          shipmentMode: 'Air',
          shipmentType: 'Air Cargo',
          goodsCategory: 'Electronics',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 0,
          etd: '',
          eta: '',
          status: 'in-transit',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '2026-04-10',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.createServiceProvider).mockResolvedValue({
      id: 'SP-2',
      name: 'FedEx Trade Networks',
      gstin: '27BBBBB1111B1Z6',
      state: 'Maharashtra',
      gstTreatment: 'AUTO',
      contactPerson: 'Amit',
      contactEmail: 'amit@fedex.com',
      contactPhone: '9123456789',
      createdAt: '2026-04-15',
    });
    vi.mocked(expenseService.createExpenseType).mockResolvedValue({
      id: 'ET-2',
      name: 'Ocean Freight Surcharge',
      defaultCgstRateBp: 0,
      defaultSgstRateBp: 0,
      defaultIgstRateBp: 1800,
      defaultTdsRateBp: 200,
      isActive: true,
      createdAt: '2026-04-15',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /New Expense Invoice/i })).toBeInTheDocument()
    );

    // Open invoice dialog
    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument()
    );

    // Click "Manage" next to Service Provider *
    const manageButtons = screen.getAllByRole('button', { name: /Manage/i });
    expect(manageButtons.length).toBeGreaterThanOrEqual(2);

    // Open Manage Service Providers dialog
    fireEvent.click(manageButtons[0]!);
    await waitFor(() =>
      expect(screen.getByText('Manage Service Providers')).toBeInTheDocument()
    );

    // Add new provider
    fireEvent.change(screen.getByPlaceholderText(/DHL Global Forwarding/i), {
      target: { value: 'FedEx Trade Networks' },
    });
    fireEvent.change(screen.getByPlaceholderText(/15-digit GSTIN/i), {
      target: { value: '07AAJCC7180M1Z5' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Add Provider/i }));
    await waitFor(() => expect(expenseService.createServiceProvider).toHaveBeenCalled());

    // Close the Manage Service Providers dialog
    fireEvent.click(screen.getByRole('button', { name: /Close/i }));

    // Open Manage Expense Types dialog from invoice modal
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Manage Types/i })).toBeInTheDocument()
    );
    fireEvent.click(screen.getByRole('button', { name: /Manage Types/i }));
    await waitFor(() =>
      expect(screen.getByText('Manage Expense Types')).toBeInTheDocument()
    );

    // Add new expense type
    fireEvent.change(screen.getByPlaceholderText(/Ocean Freight \/ Customs Clearance/i), {
      target: { value: 'Ocean Freight Surcharge' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Add Expense Type/i }));
    await waitFor(() => expect(expenseService.createExpenseType).toHaveBeenCalled());
  });

  it('expands invoice row in ledger to show added expense line details and switches to itemized tab', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([
      {
        id: 'EINV-101',
        shipmentId: 'SH-1',
        shipmentInvoiceNo: 'INV-SH-1',
        serviceProviderId: 'SP-1',
        serviceProviderName: 'DHL Express',
        invoiceNo: 'EXP-INV-999',
        invoiceDate: '2026-04-15',
        currency: 'INR',
        isPaidByClearingAgent: false,
        clearingAgentId: '',
        clearingAgentName: '',
        chaReimburseInvoiceNo: '',
        chaReimburseInvoiceDate: '',
        baseAmountPaise: 5000000,
        totalCgstPaise: 450000,
        totalSgstPaise: 450000,
        totalIgstPaise: 0,
        totalTdsPaise: 100000,
        totalAmountPaise: 5900000,
        roundOffPaise: 0,
        netAmountPaise: 5800000,
        remarks: 'Air shipment customs clearance',
        idempotencyKey: 'k999',
        version: 1,
        createdAt: '2026-04-15',
        updatedAt: '2026-04-15',
        lines: [
          {
            id: 'LINE-1',
            expenseInvoiceId: 'EINV-101',
            shipmentId: 'SH-1',
            serviceProviderId: 'SP-1',
            expenseTypeId: 'ET-1',
            expenseTypeName: 'Customs Duty Clearance',
            amountPaise: 5000000,
            isManualGst: false,
            cgstRateBp: 900,
            sgstRateBp: 900,
            igstRateBp: 0,
            tdsRateBp: 200,
            cgstPaise: 450000,
            sgstPaise: 450000,
            igstPaise: 0,
            tdsPaise: 100000,
            totalPaise: 5900000,
            netPaise: 5800000,
            remarks: 'Port duty pass',
          },
        ],
      },
    ]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'DHL Express',
        gstin: '29AAACD1234F1Z5',
        state: 'Karnataka',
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
        name: 'Customs Duty Clearance',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-SH-1',
          invoiceDate: '2026-04-10',
          goodsCategory: 'Machinery',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'Active',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    // Initial table view displays the invoice
    await waitFor(() => expect(screen.getByText('EXP-INV-999')).toBeInTheDocument());

    // Expand details via button
    const expandBtn = screen.getByRole('button', { name: /Expand details for EXP-INV-999/i });
    fireEvent.click(expandBtn);

    // Verify added expense line details are clearly visible
    await waitFor(() => {
      expect(screen.getByText(/Expense Line Details for Invoice EXP-INV-999/i)).toBeInTheDocument();
      expect(screen.getByText('Customs Duty Clearance')).toBeInTheDocument();
      expect(screen.getByText('Port duty pass')).toBeInTheDocument();
    });

    // Switch to the Itemized Expense Details tab
    const itemizedTab = screen.getByRole('tab', { name: /Itemized Expense Details/i });
    fireEvent.click(itemizedTab);

    // Verify itemized ledger view shows line row and summary
    await waitFor(() => {
      expect(screen.getByText('Total Line Items')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Export CSV/i })).toBeInTheDocument();
    });
  });

  it('supports multi-service invoice entry with roundoff and existing invoice helper', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([
      {
        id: 'EINV-377',
        shipmentId: 'SH-1',
        shipmentInvoiceNo: 'INV-SH-1',
        serviceProviderId: 'SP-1',
        serviceProviderName: 'MANTHRA SHIPPING',
        invoiceNo: '377',
        invoiceDate: '2026-10-14',
        currency: 'INR',
        isPaidByClearingAgent: false,
        clearingAgentId: '',
        clearingAgentName: '',
        chaReimburseInvoiceNo: '',
        chaReimburseInvoiceDate: '',
        baseAmountPaise: 625000,
        totalCgstPaise: 56300,
        totalSgstPaise: 56300,
        totalIgstPaise: 0,
        totalTdsPaise: 0,
        totalAmountPaise: 737600,
        netAmountPaise: 737600,
        roundOffPaise: 0,
        remarks: 'Transport',
        idempotencyKey: 'idem-377',
        version: 1,
        createdAt: '2026-10-14T00:00:00Z',
        updatedAt: '2026-10-14T00:00:00Z',
        lines: [
          {
            id: 'line-1',
            expenseInvoiceId: 'EINV-377',
            shipmentId: 'SH-1',
            serviceProviderId: 'SP-1',
            expenseTypeId: 'ET-1',
            expenseTypeName: 'Transport Charges-LCL',
            amountPaise: 625000,
            cgstRateBp: 900,
            sgstRateBp: 900,
            igstRateBp: 0,
            tdsRateBp: 0,
            cgstPaise: 56300,
            sgstPaise: 56300,
            igstPaise: 0,
            tdsPaise: 0,
            totalPaise: 737600,
            netPaise: 737600,
            isManualGst: false,
            remarks: 'Transport only',
          },
        ],
      },
    ]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'MANTHRA SHIPPING',
        gstin: '33AABCE1234F1Z5',
        state: 'Tamil Nadu',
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
        name: 'Transport Charges-LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 0,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-2',
        name: 'Clearing & Forwarding LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 0,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          supplierId: 'SUP-1',
          supplierName: 'DY ELACEN CO LTD',
          invoiceNumber: 'INV-SH-1',
          invoiceDate: '2026-04-10',
          goodsCategory: 'Goods',
          invoiceValue: 5000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Sea',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 100,
          etd: '',
          eta: '',
          status: 'Active',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.previewCalculation).mockResolvedValue({
      lines: [],
      baseAmountPaise: 964900,
      totalCgstPaise: 86900,
      totalSgstPaise: 86900,
      totalIgstPaise: 0,
      totalTdsPaise: 0,
      totalAmountPaise: 1138700,
      netAmountPaise: 1138700,
      roundOffPaise: 0,
      totalAmountInr: 11387,
      netAmountInr: 11387,
      hasDuplicateType: false,
    });
    vi.mocked(expenseService.updateExpenseInvoice).mockResolvedValue({} as any);

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('377')).toBeInTheDocument());

    // Click New Expense Invoice
    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument()
    );

    // Type invoice number "377"
    const invInput = screen.getByLabelText(/Invoice No/i);
    fireEvent.change(invInput, { target: { value: '377' } });

    // Expect friendly helper indicating invoice 377 already exists and prompting to edit it
    await waitFor(() =>
      expect(
        screen.getByText(/Invoice “377” already exists for this service provider/i)
      ).toBeInTheDocument()
    );

    // Click "Edit Existing Invoice #377"
    const editBtn = screen.getByRole('button', { name: /Edit Existing Invoice #377/i });
    fireEvent.click(editBtn);

    // Verify it switched to edit mode for 377
    await waitFor(() =>
      expect(screen.getByText(/Edit Expense Invoice \(377\)/i)).toBeInTheDocument()
    );

    // Adjust Round Off field
    const roundOffInput = screen.getByLabelText(/Round Off \(INR\)/i);
    fireEvent.change(roundOffInput, { target: { value: '-1' } });

    // Click Save Expense Invoice
    const saveButtons = screen.getAllByRole('button', { name: /Save Expense Invoice/i });
    expect(saveButtons.length).toBeGreaterThan(0);
    fireEvent.click(saveButtons[0]!);

    await waitFor(() => {
      expect(expenseService.updateExpenseInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceNo: '377',
          roundOffPaise: -100,
          lines: expect.arrayContaining([
            expect.objectContaining({
              roundOff: true,
            }),
          ]),
        })
      );
    });
  });

  it('supports marking expense invoice as paid by clearing agent and displays CHA reimbursement details', async () => {
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      { id: 'SP-LINER', name: 'Maersk Line India', gstin: '27AABCM1234F1Z1', state: 'MH', gstTreatment: 'AUTO', contactPerson: '', contactEmail: '', contactPhone: '', createdAt: '' },
      { id: 'SP-CHA', name: 'Express Clearing & Forwarding', gstin: '27AABCE9876F1Z2', state: 'MH', gstTreatment: 'AUTO', contactPerson: '', contactEmail: '', contactPhone: '', createdAt: '' },
    ]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      { id: 'ET-LINER', name: 'Liner Charges', defaultCgstRateBp: 900, defaultSgstRateBp: 900, defaultIgstRateBp: 0, defaultTdsRateBp: 0, isActive: true, createdAt: '' },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-SH-1',
          invoiceDate: '2026-04-15',
          goodsCategory: 'Machinery',
          invoiceValue: 50000,
          invoiceCurrency: 'USD',
          incoterm: 'FOB',
          isFrozen: false,
        } as any,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([
      {
        id: 'EINV-CHA-1',
        shipmentId: 'SH-1',
        shipmentInvoiceNo: 'INV-SH-1',
        serviceProviderId: 'SP-LINER',
        serviceProviderName: 'Maersk Line India',
        invoiceNo: 'MSK-9901',
        invoiceDate: '2026-11-20',
        currency: 'INR',
        isPaidByClearingAgent: true,
        clearingAgentId: 'SP-CHA',
        clearingAgentName: 'Express Clearing & Forwarding',
        chaReimburseInvoiceNo: 'CHA-REIMB-0088',
        chaReimburseInvoiceDate: '2026-11-22',
        baseAmountPaise: 2500000,
        totalCgstPaise: 225000,
        totalSgstPaise: 225000,
        totalIgstPaise: 0,
        totalTdsPaise: 0,
        totalAmountPaise: 2950000,
        netAmountPaise: 2950000,
        roundOffPaise: 0,
        remarks: 'Liner charges disbursed by CHA',
        idempotencyKey: 'k-cha-1',
        version: 1,
        createdAt: '2026-11-20T00:00:00Z',
        updatedAt: '2026-11-20T00:00:00Z',
        lines: [
          {
            id: 'line-liner-1',
            expenseInvoiceId: 'EINV-CHA-1',
            shipmentId: 'SH-1',
            serviceProviderId: 'SP-LINER',
            expenseTypeId: 'ET-LINER',
            expenseTypeName: 'Liner Charges',
            amountPaise: 2500000,
            cgstRateBp: 900,
            sgstRateBp: 900,
            igstRateBp: 0,
            tdsRateBp: 0,
            cgstPaise: 225000,
            sgstPaise: 225000,
            igstPaise: 0,
            tdsPaise: 0,
            totalPaise: 2950000,
            netPaise: 2950000,
            remarks: 'Liner charges',
            isManualGst: false,
          },
        ],
      },
    ]);

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    // Verify invoice MSK-9901 and Clearing Agent badge appear
    await waitFor(() => {
      expect(screen.getByText('MSK-9901')).toBeInTheDocument();
      expect(screen.getAllByText(/Paid by CHA: Express Clearing & Forwarding/i).length).toBeGreaterThan(0);
      expect(screen.getAllByText(/CHA-REIMB-0088/i).length).toBeGreaterThan(0);
      expect(screen.getByText('CHA Reimbursement Bill')).toBeInTheDocument();
    });

    // Switch to Itemized Expense Details tab
    const itemizedTab = screen.getByRole('tab', { name: /Itemized Expense Details/i });
    fireEvent.click(itemizedTab);

    // Verify line item and CHA reimbursement badge are present
    await waitFor(() => {
      expect(screen.getByText('Liner Charges')).toBeInTheDocument();
      expect(screen.getAllByText(/Paid by CHA: Express Clearing & Forwarding/i).length).toBeGreaterThan(0);
    });
  });

  it('blocks mixed CGST/SGST and IGST on a line, supports Paste Lines, and supports Save & New', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'Fast Logistics',
        gstin: '33AAACF1234F1Z5',
        state: 'Tamil Nadu',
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
        name: 'Customs Clearance',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-2',
        name: 'Transport Charges',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-FAST-1',
          invoiceDate: '2026-06-10',
          isFrozen: false,
        } as any,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.createExpenseInvoice).mockResolvedValue({ id: 'EINV-NEW' } as any);

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /New Expense Invoice/i })).toBeInTheDocument()
    );
    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument()
    );

    // Fill Invoice No and Basic amount
    fireEvent.change(screen.getByLabelText(/Invoice No/i), { target: { value: 'FL-2026-01' } });
    fireEvent.change(screen.getByLabelText('Basic (INR)'), { target: { value: '10000' } });

    // Mixing IGST% with existing CGST%/SGST% triggers inline error and disables Save
    fireEvent.change(screen.getByLabelText('IGST % line 1'), { target: { value: '18' } });
    await waitFor(() =>
      expect(screen.getAllByText(/Cannot mix CGST\/SGST and IGST/i).length).toBeGreaterThan(0)
    );
    const saveButtons = screen.getAllByRole('button', { name: /^Save Expense Invoice$/i });
    expect(saveButtons[0]).toBeDisabled();

    // Clear IGST% -> valid again
    fireEvent.change(screen.getByLabelText('IGST % line 1'), { target: { value: '0' } });
    await waitFor(() => expect(saveButtons[0]).not.toBeDisabled());

    // Test Paste Lines dialog
    fireEvent.click(screen.getByRole('button', { name: /Paste Lines/i }));
    await waitFor(() =>
      expect(screen.getByText(/Paste Expense Lines from Excel \/ Tally/i)).toBeInTheDocument()
    );
    const textarea = screen.getByPlaceholderText(/Customs Clearance/i);
    fireEvent.change(textarea, {
      target: { value: 'Transport Charges\t5000\tLocal cartage' },
    });
    fireEvent.click(screen.getByRole('button', { name: /Import Pasted Lines/i }));
    await waitFor(() => expect(screen.getByText('Expense Lines (2)')).toBeInTheDocument());

    // Click Save & New -> calls createExpenseInvoice and stays open with cleared invoiceNo
    const saveAndNewButtons = screen.getAllByRole('button', { name: /Save & New/i });
    fireEvent.click(saveAndNewButtons[0]!);
    await waitFor(() => expect(expenseService.createExpenseInvoice).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect((screen.getByLabelText(/Invoice No/i) as HTMLInputElement).value).toBe('')
    );
    expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument();
  });

  it('supports Multi-Provider Shipment Batch entry with Shared CHA Reimbursement', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-LINER',
        name: 'MSC Shipping',
        gstin: '33AAACM1234F1Z5',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '',
      },
      {
        id: 'SP-CFS',
        name: 'Chennai CFS',
        gstin: '33AAACC1234F1Z5',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '',
      },
      {
        id: 'SP-CHA',
        name: 'Apex CHA Services',
        gstin: '33AAACA1234F1Z5',
        state: 'Tamil Nadu',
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
        name: 'DO Charges',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 0,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-2',
        name: 'CFS Storage',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 0,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-BATCH-1',
          supplierId: 'SUP-1',
          supplierName: 'Global Imports Ltd',
          invoiceNumber: 'INV-BATCH-1',
          invoiceDate: '2026-07-01',
          isFrozen: false,
        } as any,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.createExpenseInvoicesBatch).mockResolvedValue([]);

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /New Expense Invoice/i })).toBeInTheDocument()
    );
    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument()
    );

    // Click "Add Provider Bill" to switch seamlessly into Multi-Provider Shipment Batch mode with 2 provider bills
    fireEvent.click(screen.getByRole('button', { name: /Add Provider Bill/i }));
    await waitFor(() =>
      expect(screen.getByText('Multi-Provider Shipment Expense Batch')).toBeInTheDocument()
    );
    expect(screen.getByText('Bill #1')).toBeInTheDocument();
    expect(screen.getByText('Bill #2')).toBeInTheDocument();

    // Configure Shared CHA Reimbursement details at the top
    fireEvent.click(screen.getByRole('combobox', { name: 'Shared Clearing Agent' }));
    await waitFor(() => expect(screen.getByText('Apex CHA Services')).toBeInTheDocument());
    fireEvent.click(screen.getByText('Apex CHA Services'));

    fireEvent.change(screen.getByLabelText(/Shared CHA Reimburse Invoice No/i), {
      target: { value: 'CHA-REIMB-9001' },
    });

    // Fill Bill #1 (MSC Shipping) and Bill #2 (Chennai CFS)
    fireEvent.change(screen.getByLabelText('Bill 1 Invoice No'), { target: { value: 'MSC-101' } });
    fireEvent.change(screen.getByLabelText('Bill 1 Basic (INR)'), { target: { value: '10000' } });

    fireEvent.change(screen.getByLabelText('Bill 2 Invoice No'), { target: { value: 'CFS-202' } });
    fireEvent.change(screen.getByLabelText('Bill 2 Basic (INR)'), { target: { value: '6000' } });

    // Apply shared CHA to all eligible third-party bills in 1 click
    fireEvent.click(screen.getByRole('button', { name: /Apply CHA to All Other Bills/i }));

    await waitFor(() =>
      expect(screen.getByText(/CHA Reimbursable \(2\)/i)).toBeInTheDocument()
    );

    // Save batch atomically
    const saveAllBtns = screen.getAllByRole('button', { name: /Save All 2 Invoices/i });
    fireEvent.click(saveAllBtns[0]!);

    await waitFor(() => {
      expect(expenseService.createExpenseInvoicesBatch).toHaveBeenCalledWith(
        expect.arrayContaining([
          expect.objectContaining({
            shipmentId: 'SH-BATCH-1',
            serviceProviderId: 'SP-LINER',
            invoiceNo: 'MSC-101',
            isPaidByClearingAgent: true,
            clearingAgentId: 'SP-CHA',
            chaReimburseInvoiceNo: 'CHA-REIMB-9001',
          }),
          expect.objectContaining({
            shipmentId: 'SH-BATCH-1',
            serviceProviderId: 'SP-CFS',
            invoiceNo: 'CFS-202',
            isPaidByClearingAgent: true,
            clearingAgentId: 'SP-CHA',
            chaReimburseInvoiceNo: 'CHA-REIMB-9001',
          }),
        ])
      );
    });
  });

  it('filters expense invoices via searchable shipment combobox', async () => {
    const allInvoices = [
      {
        id: 'EINV-A',
        shipmentId: 'SH-A',
        shipmentInvoiceNo: 'INV-ALPHA-1',
        serviceProviderId: 'SP-1',
        serviceProviderName: 'DHL Express',
        invoiceNo: 'EXP-ALPHA',
        invoiceDate: '2026-04-15',
        currency: 'INR',
        isPaidByClearingAgent: false,
        clearingAgentId: '',
        clearingAgentName: '',
        chaReimburseInvoiceNo: '',
        chaReimburseInvoiceDate: '',
        baseAmountPaise: 100000,
        totalCgstPaise: 0,
        totalSgstPaise: 0,
        totalIgstPaise: 18000,
        totalTdsPaise: 0,
        totalAmountPaise: 118000,
        roundOffPaise: 0,
        netAmountPaise: 118000,
        remarks: '',
        idempotencyKey: 'ka',
        version: 1,
        createdAt: '',
        updatedAt: '',
        lines: [],
      },
      {
        id: 'EINV-B',
        shipmentId: 'SH-B',
        shipmentInvoiceNo: 'INV-BETA-2',
        serviceProviderId: 'SP-1',
        serviceProviderName: 'DHL Express',
        invoiceNo: 'EXP-BETA',
        invoiceDate: '2026-04-16',
        currency: 'INR',
        isPaidByClearingAgent: false,
        clearingAgentId: '',
        clearingAgentName: '',
        chaReimburseInvoiceNo: '',
        chaReimburseInvoiceDate: '',
        baseAmountPaise: 200000,
        totalCgstPaise: 0,
        totalSgstPaise: 0,
        totalIgstPaise: 36000,
        totalTdsPaise: 0,
        totalAmountPaise: 236000,
        roundOffPaise: 0,
        netAmountPaise: 236000,
        remarks: '',
        idempotencyKey: 'kb',
        version: 1,
        createdAt: '',
        updatedAt: '',
        lines: [],
      },
    ];
    vi.mocked(expenseService.listExpenseInvoices).mockImplementation(async (shipFilter) =>
      shipFilter ? allInvoices.filter((inv) => inv.shipmentId === shipFilter) : allInvoices,
    );
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-A',
          supplierId: 'SUP-A',
          supplierName: 'Alpha Controls',
          invoiceNumber: 'INV-ALPHA-1',
          invoiceDate: '2026-04-10',
          isFrozen: false,
        } as any,
        {
          id: 'SH-B',
          supplierId: 'SUP-B',
          supplierName: 'Beta Motors',
          invoiceNumber: 'INV-BETA-2',
          invoiceDate: '2026-04-11',
          isFrozen: false,
        } as any,
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>
    );

    expect(await screen.findByText('EXP-ALPHA')).toBeInTheDocument();
    expect(screen.getByText('EXP-BETA')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('combobox', { name: 'Filter by shipment' }));
    const searchInput = await screen.findByLabelText('Search shipment invoice or supplier...');
    fireEvent.change(searchInput, { target: { value: 'Beta Motors' } });

    expect(screen.queryByText(/INV-ALPHA-1 — Alpha Controls/i)).not.toBeInTheDocument();
    fireEvent.click(screen.getByText(/INV-BETA-2 — Beta Motors/i));

    await waitFor(() => {
      expect(screen.queryByText('EXP-ALPHA')).not.toBeInTheDocument();
      expect(screen.getByText('EXP-BETA')).toBeInTheDocument();
    });
  });

  it('refreshes editorChecklist after Save & New without re-populating just-recorded expense types from stale state', async () => {
    const initialChecklist = {
      shipmentId: 'SH-AUTO-1',
      cargoCategory: 'LCL',
      incoterm: 'EXW',
      exemptReason: '',
      criteriaWarnings: [],
      items: [
        {
          expenseTypeId: 'ET-CF',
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
          expenseTypeId: 'ET-WH',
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
      ],
      requiredMissing: 2,
      missingRequiredNames: ['Clearing & Forwarding LCL', 'Warehouse Charges-LCL'],
      recordedCount: 0,
      missingCount: 2,
      waivedCount: 0,
      isComplete: false,
    };
    const refreshedChecklist = {
      ...initialChecklist,
      items: [
        {
          ...initialChecklist.items[0]!,
          status: 'RECORDED',
          recordedInvoiceCount: 1,
          recordedAmountPaise: 500000,
        },
        initialChecklist.items[1]!,
      ],
      requiredMissing: 1,
      missingRequiredNames: ['Warehouse Charges-LCL'],
      recordedCount: 1,
      missingCount: 1,
      isComplete: false,
    };

    let resolveRefreshed!: (val: typeof refreshedChecklist) => void;
    vi.mocked(expenseService.getShipmentExpenseChecklist)
      .mockResolvedValueOnce(initialChecklist)
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveRefreshed = resolve;
          }),
      );
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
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
    ]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'ET-CF',
        name: 'Clearing & Forwarding LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-WH',
        name: 'Warehouse Charges-LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-AUTO-1',
          supplierId: 'SUP-1',
          supplierName: 'Acme Corp',
          invoiceNumber: 'INV-AUTO-1',
          invoiceDate: '2026-11-10',
          goodsCategory: 'Electronics',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'EXW',
          shipmentMode: 'Sea',
          shipmentType: 'LCL',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 0,
          etd: '',
          eta: '',
          status: 'in-transit',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(expenseService.createExpenseInvoice).mockResolvedValue({ id: 'EINV-1' } as never);
    const toastInfoSpy = vi.spyOn(toast, 'info');

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    fireEvent.click(await screen.findByRole('button', { name: /New Expense Invoice/i }));

    await waitFor(() => {
      expect(screen.getByText(/LCL · EXW — Recorded: 0 · Missing: 2 · Waived: 0/i)).toBeInTheDocument();
      expect(screen.getAllByText('Suggested')).toHaveLength(2);
    });

    fireEvent.change(screen.getByLabelText(/Invoice No \*/i), { target: { value: 'CHA-001' } });
    fireEvent.change(screen.getAllByLabelText(/Basic \(INR\)/i)[0]!, { target: { value: '5000' } });

    fireEvent.click(screen.getAllByRole('button', { name: /^Save & New$/i })[0]!);

    await waitFor(() => {
      expect(expenseService.createExpenseInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SH-AUTO-1',
          invoiceNo: 'CHA-001',
          lines: [expect.objectContaining({ expenseTypeId: 'ET-CF', amountPaise: 500000 })],
        }),
      );
      expect(expenseService.getShipmentExpenseChecklist).toHaveBeenCalledTimes(2);
    });
    expect(toastInfoSpy).toHaveBeenCalledWith('1 unused suggested line(s) removed');

    // While refreshed checklist is still pending, stale checklist must NOT re-populate Suggested lines
    expect(screen.queryByText('Suggested')).not.toBeInTheDocument();

    resolveRefreshed(refreshedChecklist);

    await waitFor(() => {
      expect(screen.getByText(/LCL · EXW — Recorded: 1 · Missing: 1 · Waived: 0/i)).toBeInTheDocument();
      expect(screen.getAllByText('Suggested')).toHaveLength(1);
    });
    expect(screen.getByRole('combobox', { name: /Expense Type line 1/i })).toHaveTextContent(
      'Warehouse Charges-LCL',
    );
    toastInfoSpy.mockRestore();
  });

  it('groups missing expenses by defaultServiceProviderId into batch bill cards on "Build bills from missing expenses"', async () => {
    vi.mocked(expenseService.getShipmentExpenseChecklist).mockResolvedValue({
      shipmentId: 'SH-GRP-1',
      cargoCategory: 'LCL',
      incoterm: 'EXW',
      exemptReason: '',
      criteriaWarnings: [],
      items: [
        {
          expenseTypeId: 'ET-CF',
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
          expenseTypeId: 'ET-LCL',
          expenseTypeName: 'LCL Charges',
          isRequired: true,
          sortOrder: 20,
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
          expenseTypeId: 'ET-FRT',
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
      ],
      requiredMissing: 4,
      missingRequiredNames: [
        'Clearing & Forwarding LCL',
        'LCL Charges',
        'Freight & Transport - Import SEA',
        'Warehouse Charges-LCL',
      ],
      recordedCount: 0,
      missingCount: 4,
      waivedCount: 0,
      isComplete: false,
    });
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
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
        id: 'ET-CF',
        name: 'Clearing & Forwarding LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-LCL',
        name: 'LCL Charges',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-FRT',
        name: 'Freight & Transport - Import SEA',
        defaultCgstRateBp: 0,
        defaultSgstRateBp: 0,
        defaultIgstRateBp: 1800,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
      {
        id: 'ET-WH',
        name: 'Warehouse Charges-LCL',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-GRP-1',
          supplierId: 'SUP-1',
          supplierName: 'Acme Corp',
          invoiceNumber: 'INV-GRP-1',
          invoiceDate: '2026-11-10',
          goodsCategory: 'Electronics',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'EXW',
          shipmentMode: 'Sea',
          shipmentType: 'LCL',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 0,
          etd: '',
          eta: '',
          status: 'in-transit',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    fireEvent.click(await screen.findByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() => expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: /Multi-Provider Batch/i }));
    const buildBtn = await screen.findByRole('button', {
      name: /Build bills from missing expenses/i,
    });
    fireEvent.click(buildBtn);

    await waitFor(() => {
      expect(screen.getByText('Bill #1')).toBeInTheDocument();
      expect(screen.getByText('Bill #2')).toBeInTheDocument();
      expect(screen.getByText('Bill #3')).toBeInTheDocument();
      expect(screen.queryByText('Bill #4')).not.toBeInTheDocument();
    });

    expect(screen.getAllByText('Suggested')).toHaveLength(4);
    expect(screen.getAllByLabelText('Bill 1 Basic (INR)')).toHaveLength(2);
    expect(screen.getAllByLabelText('Bill 2 Basic (INR)')).toHaveLength(1);
    expect(screen.getAllByLabelText('Bill 3 Basic (INR)')).toHaveLength(1);

    expect(screen.getByRole('combobox', { name: 'Bill 1 Service Provider' })).toHaveTextContent(
      'MANTHRA SHIPPING',
    );
    expect(screen.getByRole('combobox', { name: 'Bill 2 Service Provider' })).toHaveTextContent(
      'CU Global Logistics',
    );
    expect(within(screen.getByText('Bill #3').closest('div')!).getByText('Select Service Provider')).toBeInTheDocument();
  });

  it('excludes frozen shipments from Single Invoice and Multi-Provider Batch entry while keeping them in ledger filter', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'DHL Express',
        gstin: '29AAACD1234F1Z5',
        state: 'Karnataka',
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
        name: 'Clearance',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-ACTIVE',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-ACTIVE-1',
          invoiceDate: '2026-11-10',
          goodsCategory: 'Machinery',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'Active',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
        {
          id: 'SH-FROZEN',
          supplierId: 'SUP-2',
          supplierName: 'Siemens AG',
          invoiceNumber: 'INV-FROZEN-1',
          invoiceDate: '2026-10-01',
          goodsCategory: 'Machinery',
          invoiceValue: 2000,
          invoiceCurrency: 'EUR',
          incoterm: 'FOB',
          shipmentMode: 'Sea',
          shipmentType: 'FCL',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 20,
          etd: '',
          eta: '',
          status: 'Delivered',
          dateOfDelivery: '2026-10-20',
          isFrozen: true,
          createdAt: '',
        },
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    const filterTrigger = await screen.findByRole('combobox', { name: 'Filter by shipment' });
    fireEvent.click(filterTrigger);
    await waitFor(() => {
      expect(screen.getByText(/INV-FROZEN-1/)).toBeInTheDocument();
      expect(screen.getByText(/INV-ACTIVE-1/)).toBeInTheDocument();
    });
    fireEvent.click(filterTrigger);

    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() => expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument());

    const singleShipmentTrigger = screen.getByRole('combobox', { name: 'Shipment' });
    expect(singleShipmentTrigger).toHaveTextContent('INV-ACTIVE-1');
    fireEvent.click(singleShipmentTrigger);
    await waitFor(() => {
      expect(screen.getAllByText(/INV-ACTIVE-1/).length).toBeGreaterThanOrEqual(1);
    });
    expect(screen.queryByText(/INV-FROZEN-1/)).not.toBeInTheDocument();
    fireEvent.click(singleShipmentTrigger);

    fireEvent.click(screen.getByRole('button', { name: /Multi-Provider Batch/i }));
    const batchShipmentTrigger = await screen.findByRole('combobox', { name: 'Batch Shipment' });
    expect(batchShipmentTrigger).toHaveTextContent('INV-ACTIVE-1');
    fireEvent.click(batchShipmentTrigger);
    await waitFor(() => {
      expect(screen.getAllByText(/INV-ACTIVE-1/).length).toBeGreaterThanOrEqual(1);
    });
    expect(screen.queryByText(/INV-FROZEN-1/)).not.toBeInTheDocument();
  });

  it('ignores frozen shipmentId URL param and warns when restoring a draft whose shipment is frozen', async () => {
    const warnSpy = vi.spyOn(toast, 'warning');
    const draftKey = getUserScopedStorageKey(EXPENSE_DRAFT_STORAGE_BASE, 'admin')!;
    window.localStorage.setItem(
      draftKey,
      JSON.stringify({
        savedAt: Date.now(),
        shipmentId: 'SH-FROZEN',
        serviceProviderId: 'SP-1',
        invoiceNo: 'DRAFT-99',
        invoiceDate: '2026-11-12',
        isPaidByClearingAgent: false,
        clearingAgentId: '',
        chaReimburseInvoiceNo: '',
        chaReimburseInvoiceDate: '',
        remarks: 'Draft note',
        roundOffInr: '0',
        draftLines: [
          {
            key: 'line-1',
            expenseTypeId: 'ET-1',
            amountInr: '1000',
            isManualGst: false,
            cgstPct: '9.00',
            sgstPct: '9.00',
            igstPct: '0.00',
            manualCgstInr: '0',
            manualSgstInr: '0',
            manualIgstInr: '0',
            tdsPct: '2.00',
            remarks: '',
          },
        ],
      }),
    );

    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'SP-1',
        name: 'DHL Express',
        gstin: '29AAACD1234F1Z5',
        state: 'Karnataka',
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
        name: 'Clearance',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 0,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-FROZEN',
          supplierId: 'SUP-2',
          supplierName: 'Siemens AG',
          invoiceNumber: 'INV-FROZEN-1',
          invoiceDate: '2026-10-01',
          goodsCategory: 'Machinery',
          invoiceValue: 2000,
          invoiceCurrency: 'EUR',
          incoterm: 'FOB',
          shipmentMode: 'Sea',
          shipmentType: 'FCL',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 20,
          etd: '',
          eta: '',
          status: 'Delivered',
          dateOfDelivery: '2026-10-20',
          isFrozen: true,
          createdAt: '',
        },
        {
          id: 'SH-ACTIVE',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-ACTIVE-1',
          invoiceDate: '2026-11-10',
          goodsCategory: 'Machinery',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'Active',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
    });

    render(
      <MemoryRouter initialEntries={['/expenses?shipmentId=SH-FROZEN']}>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    fireEvent.click(await screen.findByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() => expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument());

    const shipmentTrigger = screen.getByRole('combobox', { name: 'Shipment' });
    expect(shipmentTrigger).toHaveTextContent('INV-ACTIVE-1');
    expect(shipmentTrigger).not.toHaveTextContent('INV-FROZEN-1');

    fireEvent.click(screen.getByRole('button', { name: /Restore Draft/i }));
    await waitFor(() => {
      expect(warnSpy).toHaveBeenCalledWith(expect.stringContaining('INV-FROZEN-1'));
    });
    expect(shipmentTrigger).toHaveTextContent('INV-ACTIVE-1');
    expect(shipmentTrigger).not.toHaveTextContent('INV-FROZEN-1');
  });

  it('excludes frozen shipments from Bulk CSV Import target shipment dropdown', async () => {
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([]);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-ACTIVE',
          supplierId: 'SUP-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-ACTIVE-1',
          invoiceDate: '2026-11-10',
          goodsCategory: 'Machinery',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'Active',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
        {
          id: 'SH-FROZEN',
          supplierId: 'SUP-2',
          supplierName: 'Siemens AG',
          invoiceNumber: 'INV-FROZEN-1',
          invoiceDate: '2026-10-01',
          goodsCategory: 'Machinery',
          invoiceValue: 2000,
          invoiceCurrency: 'EUR',
          incoterm: 'FOB',
          shipmentMode: 'Sea',
          shipmentType: 'FCL',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 20,
          etd: '',
          eta: '',
          status: 'Delivered',
          dateOfDelivery: '2026-10-20',
          isFrozen: true,
          createdAt: '',
        },
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    fireEvent.click(await screen.findByRole('button', { name: /Bulk CSV Import/i }));
    await waitFor(() => expect(screen.getByText('Bulk Expense CSV Import')).toBeInTheDocument());

    const targetSelect = screen.getByRole('combobox', { name: /Target Shipment for Uploaded Expenses/i });
    fireEvent.click(targetSelect);

    await waitFor(() => {
      expect(screen.getByText(/INV-ACTIVE-1/)).toBeInTheDocument();
    });
    expect(screen.queryByText(/INV-FROZEN-1/)).not.toBeInTheDocument();
  });
});
