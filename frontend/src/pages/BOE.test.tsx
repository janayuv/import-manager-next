import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { BOEEntryPage } from '@/pages/BOEEntryPage';
import { BOERegistryPage } from '@/pages/BOERegistryPage';
import {
  boeEntryService,
  boeService,
  boeSummaryService,
  type BOECalcLineResult,
  type BOECalcParams,
  type BOECalculationResult,
} from '@/services/boe-service';
import { securityService } from '@/services/security-service';
import { shipmentService } from '@/services/shipment-invoice-service';
import { prepareDocumentForAI, groupPdfItemsByLayout } from '@/lib/document-ai';

vi.mock('@/lib/document-ai', async () => {
  const actual = await vi.importActual<typeof import('@/lib/document-ai')>('@/lib/document-ai');
  return {
    ...actual,
    prepareDocumentForAI: vi.fn(),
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
      permissions: ['data.read', 'data.write', 'data.delete', 'boe.view', 'boe.create'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    }),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/boe-service', () => ({
  boeService: {
    list: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    delete: vi.fn(),
    importCsv: vi.fn(),
    upsertFromParsedBOE: vi.fn(),
    saveAttachmentBase64: vi.fn(),
  },
  boeSummaryService: {
    list: vi.fn(),
    updateStatus: vi.fn(),
  },
  boeEntryService: {
    loadShipmentContext: vi.fn(),
    loadCalculationContext: vi.fn(),
    previewCalculation: vi.fn(),
    parseOverrideCsv: vi.fn(),
    parseRateOverrideCsv: vi.fn(),
    parseBOEDocument: vi.fn(),
    saveCalculation: vi.fn(),
    listAttachments: vi.fn(),
    uploadAttachment: vi.fn(),
    deleteAttachment: vi.fn(),
  },
}));

vi.mock('@/services/shipment-invoice-service', () => ({
  shipmentService: {
    list: vi.fn(),
  },
}));

describe('Stage 6: BOE Registry & Duty Calculation Engine', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('switches between Duty Calculations and BE Challan Registry tabs in BOERegistryPage', async () => {
    vi.mocked(boeService.list).mockResolvedValue([
      {
        id: 'boe-1',
        beNumber: 'BE-2026-001',
        beDate: '2026-04-10',
        location: 'INMAA4',
        totalAssessmentValue: 100000,
        dutyAmount: 29800,
        paymentDate: '2026-04-11',
        dutyPaid: 29800,
        challanNumber: 'CH-7788',
        refId: '',
        transactionId: '',
      },
    ]);
    vi.mocked(boeSummaryService.list).mockResolvedValue([
      {
        id: 'calc-1',
        shipmentId: 'sh-1',
        boeId: 'boe-1',
        beNumber: 'BE-2026-001',
        beDate: '2026-04-10',
        supplierName: 'Bosch GmbH',
        invoiceNumber: 'INV-100',
        status: 'Reconciled',
        customsDutyTotal: 29800,
        dutyPaid: 29800,
        assessableTotal: 100000,
        createdAt: '2026-04-12T10:00:00Z',
      },
    ]);

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOERegistryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('INV-100')).toBeInTheDocument());
    expect(screen.getByText('Bosch GmbH')).toBeInTheDocument();

    // Verify View, Edit, and Delete options exist for calculation rows
    expect(screen.getByTitle('View Reconciled BOE Dossier')).toBeInTheDocument();
    expect(screen.getByTitle('Edit Reconciled BOE')).toBeInTheDocument();
    expect(screen.getByTitle('Delete BOE Calculation')).toBeInTheDocument();

    // Open Delete confirmation
    fireEvent.click(screen.getByTitle('Delete BOE Calculation'));
    expect(await screen.findByText(/Delete BOE Calculation\?/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    const registryTab = screen.getByRole('tab', { name: /BE Challan Registry/i });
    fireEvent.mouseDown(registryTab);
    fireEvent.click(registryTab);

    await waitFor(() => expect(screen.getByText('CH-7788')).toBeInTheDocument());
    expect(screen.getByText('INMAA4')).toBeInTheDocument();
  });

  it('shows CIF Zero-Locked state and disables Save when BCD override or dutyPaid mismatch blocks saving', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);

    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-1',
          supplierId: 'sup-1',
          supplierName: 'Siemens AG',
          invoiceNumber: 'INV-CIF-1',
          invoiceDate: '2026-04-15',
          goodsCategory: 'Electronics',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: 'AWB1',
          blAwbDate: '2026-04-15',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'Documents Pending',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(boeService.list).mockResolvedValue([
      {
        id: 'boe-1',
        beNumber: 'BE-99',
        beDate: '2026-04-16',
        location: 'INMAA4',
        totalAssessmentValue: 85000,
        dutyAmount: 25000,
        paymentDate: '2026-04-16',
        dutyPaid: 10000,
        challanNumber: 'CH-99',
        refId: '',
        transactionId: '',
      },
    ]);

    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: {
        id: 'sh-1',
        supplierId: 'sup-1',
        supplierName: 'Siemens AG',
        invoiceNumber: 'INV-CIF-1',
        invoiceDate: '2026-04-15',
        goodsCategory: 'Electronics',
        invoiceValue: 1000,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Air',
        shipmentType: 'Dutiable',
        blAwbNumber: 'AWB1',
        blAwbDate: '2026-04-15',
        vesselName: '',
        containerNumber: '',
        grossWeightKg: 10,
        etd: '',
        eta: '',
        status: 'Documents Pending',
        dateOfDelivery: '',
        isFrozen: false,
        createdAt: '',
      },
      params: {
        shipmentId: 'sh-1',
        boeId: 'boe-1',
        supplierName: 'Siemens AG',
        invoiceNumber: 'INV-CIF-1',
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        status: 'Awaiting BOE Data',
        exchangeRate: 85,
        freightCost: 0,
        exwCost: 0,
        insuranceRate: 0,
        interest: 0,
        lineItems: [],
      } as unknown as BOECalcParams,
      result: {
        items: [],
        totalInvoiceValue: 1000,
        totalValueInr: 85000,
        totalFreight: 0,
        totalExw: 0,
        totalInsurance: 0,
        totalAssessableValue: 85000,
        bcdTotal: 6375,
        swsTotal: 638,
        igstTotal: 16562,
        interest: 0,
        customsDutyTotal: 23575,
        hasBlockingBcdOverride: true,
        cifZeroLocked: true,
        payloadBytes: 512,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: true,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('CIF Zero-Locked')).toBeInTheDocument());

    expect(screen.getByLabelText('Freight (INR)')).toBeDisabled();
    expect(screen.getByLabelText('EXW (INR)')).toBeDisabled();
    expect(screen.getByLabelText('Insurance (%)')).toBeDisabled();

    expect(
      screen.getByText(/Save blocked: One or more line items have BOE BCD rate higher than Item Master Actual BCD rate/i)
    ).toBeInTheDocument();
    expect(
      screen.getByText(/Save blocked: Linked BOE duty paid \(INR 10,000\) does not match computed Customs Duty Total \(INR 23,575\)/i)
    ).toBeInTheDocument();

    expect(screen.getByRole('button', { name: /Save Calculation/i })).toBeDisabled();
    expect(securityService.getMySession).toHaveBeenCalled();
  });

  it('excludes finalized shipments and linked BOEs from BOE Duty Calculation Engine dropdowns', async () => {
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-pending',
          supplierId: 'sup-1',
          supplierName: 'Pending Supplier',
          invoiceNumber: 'INV-PENDING',
          invoiceDate: '2026-04-18',
          goodsCategory: 'Parts',
          invoiceValue: 500,
          invoiceCurrency: 'USD',
          incoterm: 'FOB',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 5,
          etd: '',
          eta: '',
          status: 'in-transit',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
        {
          id: 'sh-finalized',
          supplierId: 'sup-2',
          supplierName: 'Finalized Supplier',
          invoiceNumber: 'INV-FINALIZED',
          invoiceDate: '2026-04-10',
          goodsCategory: 'Parts',
          invoiceValue: 1200,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Sea',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'customs-clearance',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(boeService.list).mockResolvedValue([
      {
        id: 'boe-available',
        beNumber: 'BE-AVAIL-1',
        beDate: '2026-04-18',
        location: 'INMAA4',
        totalAssessmentValue: 50000,
        dutyAmount: 15000,
        paymentDate: '2026-04-18',
        dutyPaid: 15000,
        challanNumber: 'CH-AVAIL',
        refId: '',
        transactionId: '',
      },
      {
        id: 'boe-linked-final',
        beNumber: 'BE-FINAL-1',
        beDate: '2026-04-10',
        location: 'INMAA4',
        totalAssessmentValue: 100000,
        dutyAmount: 32460,
        paymentDate: '2026-04-10',
        dutyPaid: 32460,
        challanNumber: 'CH-FINAL',
        refId: '',
        transactionId: '',
      },
    ]);

    vi.mocked(boeSummaryService.list).mockResolvedValue([
      {
        id: 'calc-fin',
        shipmentId: 'sh-finalized',
        boeId: 'boe-linked-final',
        beNumber: 'BE-FINAL-1',
        beDate: '2026-04-10',
        supplierName: 'Finalized Supplier',
        invoiceNumber: 'INV-FINALIZED',
        status: 'Reconciled',
        customsDutyTotal: 32460,
        dutyPaid: 32460,
        assessableTotal: 100000,
        createdAt: '2026-04-10T10:00:00Z',
      },
    ]);

    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: {
        id: 'sh-pending',
        supplierId: 'sup-1',
        supplierName: 'Pending Supplier',
        invoiceNumber: 'INV-PENDING',
        invoiceDate: '2026-04-18',
        goodsCategory: 'Parts',
        invoiceValue: 500,
        invoiceCurrency: 'USD',
        incoterm: 'FOB',
        shipmentMode: 'Air',
        shipmentType: 'Dutiable',
        blAwbNumber: '',
        blAwbDate: '',
        vesselName: '',
        containerNumber: '',
        grossWeightKg: 5,
        etd: '',
        eta: '',
        status: 'in-transit',
        dateOfDelivery: '',
        isFrozen: false,
        createdAt: '',
      },
      params: {
        shipmentId: 'sh-pending',
        boeId: '',
        supplierName: 'Pending Supplier',
        invoiceNumber: 'INV-PENDING',
        invoiceCurrency: 'USD',
        incoterm: 'FOB',
        status: 'Awaiting BOE Data',
        exchangeRate: 83.5,
        freightCost: 0,
        exwCost: 0,
        insuranceRate: 0.015,
        interest: 0,
        lineItems: [
          {
            itemId: 'ITM-1',
            partNumber: 'PN-101',
            description: 'Item 1',
            hsnCode: '8471',
            unit: 'PCS',
            quantity: 1,
            unitPrice: 104776,
            actualBcdRate: 10,
            actualSwsRate: 10,
            actualIgstRate: 18,
            calculationMethod: 'Standard',
            boeBcdRate: 10,
            boeSwsRate: 10,
            boeIgstRate: 18,
          },
        ],
      } as unknown as BOECalcParams,
      result: {
        items: [
          {
            itemId: 'ITM-1',
            partNumber: 'PN-101',
            description: 'Item 1',
            hsnCode: '8471',
            unit: 'PCS',
            quantity: 1,
            unitPrice: 104776,
            itemForexValue: 104776,
            itemValueInr: 104776,
            itemFreight: 0,
            itemExw: 0,
            itemInsurance: 0,
            assessableValue: 104776,
            calculationMethod: 'Standard',
            actualBcdRate: 10,
            actualSwsRate: 10,
            actualIgstRate: 18,
            boeBcdRate: 10,
            boeSwsRate: 10,
            boeIgstRate: 18,
            bcdValue: 10477.6,
            swsValue: 1047.8,
            igstValue: 20934.3,
            totalLineDuty: 32459.7,
            bcdDiscrepancy: false,
          } as unknown as BOECalcLineResult,
        ],
        totalInvoiceValue: 104776,
        totalValueInr: 104776,
        totalFreight: 0,
        totalExw: 0,
        totalInsurance: 0,
        totalAssessableValue: 104776,
        bcdTotal: 10478,
        swsTotal: 1048,
        igstTotal: 20934,
        interest: 0,
        customsDutyTotal: 32460,
        hasBlockingBcdOverride: false,
        cifZeroLocked: false,
        payloadBytes: 256,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: false,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText(/INV-PENDING/i)).toBeInTheDocument());
    expect(screen.queryByText(/INV-FINALIZED/i)).not.toBeInTheDocument();

    // Verify 1 decimal place for line items and 0 decimal places for totals
    await waitFor(() => expect(screen.getByText('10477.6 / 1047.8 / 20934.3')).toBeInTheDocument());
    expect(screen.getByText('10,478')).toBeInTheDocument();
    expect(screen.getByText('1,048')).toBeInTheDocument();
    expect(screen.getByText('20,934')).toBeInTheDocument();
    expect(screen.getByText('INR 32,460')).toBeInTheDocument();
  });

  it('renders 11 Incoterm valuation rules, statutory insurance basis, and RoDTEP scrip debiting cleanly', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-exw',
          supplierId: 'sup-exw',
          supplierName: 'Origin Supplier Co',
          invoiceNumber: 'INV-EXW-01',
          invoiceDate: '2026-04-20',
          goodsCategory: 'Raw Materials',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'EXW',
          shipmentMode: 'Sea',
          shipmentType: 'Dutiable',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 100,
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
    vi.mocked(boeService.list).mockResolvedValue([]);
    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: {
        id: 'sh-exw',
        supplierId: 'sup-exw',
        supplierName: 'Origin Supplier Co',
        invoiceNumber: 'INV-EXW-01',
        invoiceDate: '2026-04-20',
        goodsCategory: 'Raw Materials',
        invoiceValue: 1000,
        invoiceCurrency: 'USD',
        incoterm: 'EXW',
        shipmentMode: 'Sea',
        shipmentType: 'Dutiable',
        blAwbNumber: '',
        blAwbDate: '',
        vesselName: '',
        containerNumber: '',
        grossWeightKg: 100,
        etd: '',
        eta: '',
        status: 'in-transit',
        dateOfDelivery: '',
        isFrozen: false,
        createdAt: '',
      },
      params: {
        shipmentId: 'sh-exw',
        boeId: '',
        supplierName: 'Origin Supplier Co',
        invoiceNumber: 'INV-EXW-01',
        invoiceCurrency: 'USD',
        incoterm: 'EXW',
        status: 'Awaiting BOE Data',
        exchangeRate: 80,
        freightCost: 4000,
        exwCost: 1500,
        originInlandFreight: 1000,
        exportHandling: 500,
        insuranceMode: 'deemed_1.125',
        insuranceRate: 1.125,
        rodtepScripBalance: 5000,
        interest: 0,
        lineItems: [
          {
            itemId: 'itm-1',
            partNumber: 'RM-101',
            description: 'Raw Polymer',
            hsnCode: '3901',
            unit: 'KG',
            quantity: 1000,
            unitPrice: 1,
            actualBcdRate: 10,
            actualSwsRate: 10,
            actualIgstRate: 18,
            calculationMethod: 'Standard',
            boeBcdRate: 10,
            boeSwsRate: 10,
            boeIgstRate: 18,
          },
        ],
      } as unknown as BOECalcParams,
      result: {
        items: [
          {
            itemId: 'itm-1',
            partNumber: 'RM-101',
            description: 'Raw Polymer',
            hsnCode: '3901',
            unit: 'KG',
            quantity: 1000,
            unitPrice: 1,
            itemForexValue: 1000,
            itemValueInr: 80000,
            itemFreight: 4000,
            itemExw: 1500,
            itemInsurance: 916.9,
            itemOriginCharges: 1500,
            assessableValue: 86416.9,
            calculationMethod: 'Standard',
            actualBcdRate: 10,
            actualSwsRate: 10,
            actualIgstRate: 18,
            boeBcdRate: 10,
            boeSwsRate: 10,
            boeIgstRate: 18,
            grossBcd: 8641.7,
            rodtepUtilized: 5000.0,
            bcdCashPayable: 3641.7,
            bcdValue: 3641.7,
            swsValue: 864.2,
            igstValue: 17266.1,
            totalLineDuty: 26772.0,
            totalLineCashDuty: 21772.0,
            bcdDiscrepancy: false,
          } as unknown as BOECalcLineResult,
        ],
        totalInvoiceValue: 1000,
        totalValueInr: 80000,
        totalFreight: 4000,
        totalExw: 1500,
        totalInsurance: 916.9,
        totalOriginCharges: 1500,
        totalAssessableValue: 86416.9,
        grossBcdTotal: 8642,
        rodtepScripUtilized: 5000,
        bcdCashTotal: 3642,
        bcdTotal: 8642,
        swsTotal: 864,
        igstTotal: 17266,
        interest: 0,
        customsDutyTotal: 26772,
        cashCustomsDutyTotal: 21772,
        hasBlockingBcdOverride: false,
        cifZeroLocked: false,
        incotermRule: {
          code: 'EXW',
          name: 'Ex Works',
          freightIncluded: false,
          insuranceIncluded: false,
          originChargesExpected: true,
          description: 'Origin inland transport, export handling, international freight and insurance must be added.',
        },
        payloadBytes: 512,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: false,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    await waitFor(() => expect(screen.getByText('Incoterm: EXW')).toBeInTheDocument());
    expect(screen.getByLabelText('Freight (INR)')).not.toBeDisabled();
    expect(screen.getByLabelText('EXW (INR)')).not.toBeDisabled();

    // Verify RoDTEP debit card and cash challan total display
    expect(screen.getByText(/RoDTEP Electronic Scrip Debited \(from BCD\)/i)).toBeInTheDocument();
    expect(screen.getByText(/- INR 5,000/i)).toBeInTheDocument();
    expect(screen.getByText(/Net Cash Challan Payable/i)).toBeInTheDocument();
    expect(screen.getByText('INR 21,772')).toBeInTheDocument();

    // Verify gross assessed duty is also visible
    expect(screen.getByText('INR 26,772')).toBeInTheDocument();

    // Verify + Manage Rates button opens insurance rates modal
    expect(screen.getByText('+ Manage Rates')).toBeInTheDocument();
    fireEvent.click(screen.getByText('+ Manage Rates'));
    await waitFor(() => expect(screen.getByText('Manage Insurance Rates')).toBeInTheDocument());
  });

  it('filters Line-by-Line Duty Breakdown items by part number or description and preserves correct line updates', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-multi',
          supplierId: 'sup-multi',
          supplierName: 'Global Electronics Ltd',
          invoiceNumber: 'INV-GE-888',
          invoiceDate: '2026-05-15',
          goodsCategory: 'Electronics',
          invoiceValue: 5000,
          invoiceCurrency: 'USD',
          incoterm: 'FOB',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: 'AWB-12345',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 50,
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
    vi.mocked(boeService.list).mockResolvedValue([]);

    const mockParams: BOECalcParams = {
      shipmentId: 'sh-multi',
      boeId: '',
      supplierName: 'Global Electronics Ltd',
      invoiceNumber: 'INV-GE-888',
      invoiceCurrency: 'USD',
      incoterm: 'FOB',
      status: 'Awaiting BOE Data',
      exchangeRate: 85,
      freightCost: 15000,
      exwCost: 0,
      originInlandFreight: 0,
      exportHandling: 0,
      insuranceMode: 'open_cover',
      insuranceRate: 0.015,
      rodtepScripBalance: 0,
      interest: 0,
      lineItems: [
        {
          itemId: 'item-01',
          partNumber: 'RM-101',
          description: 'Raw Polymer Resin',
          hsnCode: '39011000',
          unit: 'KG',
          quantity: 500,
          unitPrice: 2,
          actualBcdRate: 10,
          actualSwsRate: 10,
          actualIgstRate: 18,
          calculationMethod: 'Standard',
          boeBcdRate: 10,
          boeSwsRate: 10,
          boeIgstRate: 18,
        },
        {
          itemId: 'item-02',
          partNumber: 'ELEC-500',
          description: 'Integrated Microcontroller IC',
          hsnCode: '85423100',
          unit: 'PCS',
          quantity: 200,
          unitPrice: 15,
          actualBcdRate: 7.5,
          actualSwsRate: 10,
          actualIgstRate: 18,
          calculationMethod: 'Standard',
          boeBcdRate: 7.5,
          boeSwsRate: 10,
          boeIgstRate: 18,
        },
        {
          itemId: 'item-03',
          partNumber: 'MECH-700',
          description: 'Stainless Steel Bracket',
          hsnCode: '73269099',
          unit: 'SET',
          quantity: 100,
          unitPrice: 10,
          actualBcdRate: 15,
          actualSwsRate: 10,
          actualIgstRate: 18,
          calculationMethod: 'Standard',
          boeBcdRate: 15,
          boeSwsRate: 10,
          boeIgstRate: 18,
        },
      ],
    } as unknown as BOECalcParams;

    const mockResult: BOECalculationResult = {
      items: [
        {
          itemId: 'item-01',
          partNumber: 'RM-101',
          description: 'Raw Polymer Resin',
          hsnCode: '39011000',
          unit: 'KG',
          quantity: 500,
          unitPrice: 2,
          itemForexValue: 1000,
          itemValueInr: 85000,
          itemFreight: 3000,
          itemExw: 0,
          itemInsurance: 13.2,
          itemOriginCharges: 0,
          assessableValue: 88013.2,
          calculationMethod: 'Standard',
          actualBcdRate: 10,
          actualSwsRate: 10,
          actualIgstRate: 18,
          boeBcdRate: 10,
          boeSwsRate: 10,
          boeIgstRate: 18,
          grossBcd: 8801.3,
          rodtepUtilized: 0,
          bcdCashPayable: 8801.3,
          bcdValue: 8801.3,
          swsValue: 880.1,
          igstValue: 17585.1,
          totalLineDuty: 27266.5,
          totalLineCashDuty: 27266.5,
          bcdDiscrepancy: false,
        } as unknown as BOECalcLineResult,
        {
          itemId: 'item-02',
          partNumber: 'ELEC-500',
          description: 'Integrated Microcontroller IC',
          hsnCode: '85423100',
          unit: 'PCS',
          quantity: 200,
          unitPrice: 15,
          itemForexValue: 3000,
          itemValueInr: 255000,
          itemFreight: 9000,
          itemExw: 0,
          itemInsurance: 39.6,
          itemOriginCharges: 0,
          assessableValue: 264039.6,
          calculationMethod: 'Standard',
          actualBcdRate: 7.5,
          actualSwsRate: 10,
          actualIgstRate: 18,
          boeBcdRate: 7.5,
          boeSwsRate: 10,
          boeIgstRate: 18,
          grossBcd: 19803.0,
          rodtepUtilized: 0,
          bcdCashPayable: 19803.0,
          bcdValue: 19803.0,
          swsValue: 1980.3,
          igstValue: 51448.1,
          totalLineDuty: 73231.4,
          totalLineCashDuty: 73231.4,
          bcdDiscrepancy: false,
        } as unknown as BOECalcLineResult,
        {
          itemId: 'item-03',
          partNumber: 'MECH-700',
          description: 'Stainless Steel Bracket',
          hsnCode: '73269099',
          unit: 'SET',
          quantity: 100,
          unitPrice: 10,
          itemForexValue: 1000,
          itemValueInr: 85000,
          itemFreight: 3000,
          itemExw: 0,
          itemInsurance: 13.2,
          itemOriginCharges: 0,
          assessableValue: 88013.2,
          calculationMethod: 'Standard',
          actualBcdRate: 15,
          actualSwsRate: 10,
          actualIgstRate: 18,
          boeBcdRate: 15,
          boeSwsRate: 10,
          boeIgstRate: 18,
          grossBcd: 13202.0,
          rodtepUtilized: 0,
          bcdCashPayable: 13202.0,
          bcdValue: 13202.0,
          swsValue: 1320.2,
          igstValue: 18456.2,
          totalLineDuty: 32978.4,
          totalLineCashDuty: 32978.4,
          bcdDiscrepancy: false,
        } as unknown as BOECalcLineResult,
      ],
      totalInvoiceValue: 5000,
      totalValueInr: 425000,
      totalFreight: 15000,
      totalExw: 0,
      totalInsurance: 66,
      totalOriginCharges: 0,
      totalAssessableValue: 440066,
      grossBcdTotal: 41806,
      rodtepScripUtilized: 0,
      bcdCashTotal: 41806,
      bcdTotal: 41806,
      swsTotal: 4181,
      igstTotal: 87490,
      interest: 0,
      customsDutyTotal: 133477,
      cashCustomsDutyTotal: 133477,
      hasBlockingBcdOverride: false,
      cifZeroLocked: false,
      incotermRule: {
        code: 'FOB',
        name: 'Free on Board',
        freightIncluded: false,
        insuranceIncluded: false,
        originChargesExpected: false,
        description: 'International freight and statutory insurance must be added.',
      },
      payloadBytes: 1024,
      payloadWarning: false,
    } as unknown as BOECalculationResult;

    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: {
        id: 'sh-multi',
        supplierId: 'sup-multi',
        supplierName: 'Global Electronics Ltd',
        invoiceNumber: 'INV-GE-888',
        invoiceDate: '2026-05-15',
        goodsCategory: 'Electronics',
        invoiceValue: 5000,
        invoiceCurrency: 'USD',
        incoterm: 'FOB',
        shipmentMode: 'Air',
        shipmentType: 'Dutiable',
        blAwbNumber: 'AWB-12345',
        blAwbDate: '',
        vesselName: '',
        containerNumber: '',
        grossWeightKg: 50,
        etd: '',
        eta: '',
        status: 'in-transit',
        dateOfDelivery: '',
        isFrozen: false,
        createdAt: '',
      },
      params: mockParams,
      result: mockResult,
      hasSaved: false,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    // Initial check: all 3 items visible
    await waitFor(() => expect(screen.getByText('Line-by-Line Duty Breakdown (3)')).toBeInTheDocument());
    expect(screen.getByText('RM-101')).toBeInTheDocument();
    expect(screen.getByText('ELEC-500')).toBeInTheDocument();
    expect(screen.getByText('MECH-700')).toBeInTheDocument();

    const searchInput = screen.getByPlaceholderText('Search part no or description...');
    expect(searchInput).toBeInTheDocument();

    // 1. Search by part number: 'elec'
    fireEvent.change(searchInput, { target: { value: 'elec' } });
    expect(screen.getByText('1 matching')).toBeInTheDocument();
    expect(screen.getByText('ELEC-500')).toBeInTheDocument();
    expect(screen.getByText('Integrated Microcontroller IC')).toBeInTheDocument();
    expect(screen.queryByText('RM-101')).not.toBeInTheDocument();
    expect(screen.queryByText('MECH-700')).not.toBeInTheDocument();

    // 2. Edit BCD rate on the filtered item (ELEC-500, which was at original index 1)
    const bcdInput = screen.getByDisplayValue('7.5');
    fireEvent.change(bcdInput, { target: { value: '12.5' } });
    expect(boeEntryService.previewCalculation).toHaveBeenCalled();
    const calledParams = vi.mocked(boeEntryService.previewCalculation).mock.calls.at(-1)?.[0];
    expect(calledParams?.lineItems?.[1]?.boeBcdRate).toBe(12.5);
    expect(calledParams?.lineItems?.[0]?.boeBcdRate).toBe(10); // Untouched
    expect(calledParams?.lineItems?.[2]?.boeBcdRate).toBe(15); // Untouched

    // 3. Search by description: 'Polymer'
    fireEvent.change(searchInput, { target: { value: 'Polymer' } });
    expect(screen.getByText('1 matching')).toBeInTheDocument();
    expect(screen.getByText('RM-101')).toBeInTheDocument();
    expect(screen.getByText('Raw Polymer Resin')).toBeInTheDocument();
    expect(screen.queryByText('ELEC-500')).not.toBeInTheDocument();
    expect(screen.queryByText('MECH-700')).not.toBeInTheDocument();

    // 4. Search with no matches
    fireEvent.change(searchInput, { target: { value: 'NonExistentItem99' } });
    expect(screen.getByText(/No line items matching “NonExistentItem99”/i)).toBeInTheDocument();
    expect(screen.queryByText('RM-101')).not.toBeInTheDocument();
    expect(screen.queryByText('ELEC-500')).not.toBeInTheDocument();

    // 5. Clear search using clear button in empty state
    fireEvent.click(screen.getByRole('button', { name: /clear filter/i }));
    expect(searchInput).toHaveValue('');
    expect(screen.getByText('RM-101')).toBeInTheDocument();
    expect(screen.getByText('ELEC-500')).toBeInTheDocument();
    expect(screen.getByText('MECH-700')).toBeInTheDocument();

    // 6. Test the inline clear icon button
    fireEvent.change(searchInput, { target: { value: 'bracket' } });
    expect(screen.getByText('MECH-700')).toBeInTheDocument();
    const clearIconBtn = screen.getByTitle('Clear search');
    fireEvent.click(clearIconBtn);
    expect(searchInput).toHaveValue('');
    expect(screen.getByText('RM-101')).toBeInTheDocument();
  });

  it('detects ±1 round-off difference, does not block save, and auto-adjusts to match duty paid value', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-roundoff',
          supplierId: 'sup-1',
          supplierName: 'Test Supplier',
          invoiceNumber: 'INV-RO-1',
          invoiceDate: '2026-04-18',
          goodsCategory: 'Parts',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          status: 'in-transit',
          isFrozen: false,
        } as any,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 50,
    });

    vi.mocked(boeService.list).mockResolvedValue([
      {
        id: 'boe-ro-1',
        beNumber: 'BE-RO-99',
        beDate: '2026-04-18',
        location: 'INMAA4',
        totalAssessmentValue: 85000,
        dutyAmount: 23576,
        paymentDate: '2026-04-19',
        dutyPaid: 23576,
        challanNumber: 'CH-RO-99',
        refId: '',
        transactionId: '',
      },
    ]);

    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: {
        id: 'sh-roundoff',
        supplierName: 'Test Supplier',
        invoiceNumber: 'INV-RO-1',
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        status: 'in-transit',
      } as any,
      params: {
        shipmentId: 'sh-roundoff',
        boeId: 'boe-ro-1',
        supplierName: 'Test Supplier',
        invoiceNumber: 'INV-RO-1',
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        exchangeRate: 85.0,
        freightCost: 0,
        exwCost: 0,
        insuranceMode: 'included',
        insuranceRate: 0,
        interest: 0,
        roundOffAdjustment: 0,
        lineItems: [
          {
            itemId: 'item-1',
            partNumber: 'RO-100',
            description: 'Round-off Test Part',
            hsnCode: '8504.40',
            unit: 'PCS',
            quantity: 10,
            unitPrice: 100,
            actualBcdRate: 7.5,
            actualSwsRate: 10,
            actualIgstRate: 18,
            calculationMethod: 'Standard',
            boeBcdRate: 7.5,
            boeSwsRate: 10,
            boeIgstRate: 18,
          },
        ],
      } as unknown as BOECalcParams,
      result: {
        items: [],
        totalInvoiceValue: 1000,
        totalValueInr: 85000,
        totalFreight: 0,
        totalExw: 0,
        totalInsurance: 0,
        totalOriginCharges: 0,
        totalAssessableValue: 85000,
        grossBcdTotal: 6375,
        bcdTotal: 6375,
        swsTotal: 638,
        igstTotal: 16562,
        interest: 0,
        roundOffAdjustment: 0,
        customsDutyTotal: 23575,
        cashCustomsDutyTotal: 23575,
        hasBlockingBcdOverride: false,
        cifZeroLocked: true,
        payloadBytes: 512,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: false,
    });

    vi.mocked(boeEntryService.previewCalculation).mockResolvedValue({
      items: [],
      totalInvoiceValue: 1000,
      totalValueInr: 85000,
      totalFreight: 0,
      totalExw: 0,
      totalInsurance: 0,
      totalOriginCharges: 0,
      totalAssessableValue: 85000,
      grossBcdTotal: 6375,
      bcdTotal: 6375,
      swsTotal: 638,
      igstTotal: 16562,
      interest: 0,
      roundOffAdjustment: 1,
      customsDutyTotal: 23576,
      cashCustomsDutyTotal: 23576,
      hasBlockingBcdOverride: false,
      cifZeroLocked: true,
      payloadBytes: 512,
      payloadWarning: false,
    } as unknown as BOECalculationResult);

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    // Wait for page to load
    await waitFor(() => expect(screen.getByText(/Round-off difference:/i)).toBeInTheDocument());

    // Verify it explains the difference and does NOT show the hard save blocker
    expect(screen.getByText(/differs by \+₹1 from computed Customs Duty/i)).toBeInTheDocument();
    expect(screen.queryByText(/Save blocked: Linked BOE duty paid/i)).not.toBeInTheDocument();

    // Verify Save button is NOT disabled for ±1 difference
    expect(screen.getByRole('button', { name: /Save Calculation/i })).not.toBeDisabled();

    // Verify Round-off input exists
    expect(screen.getByLabelText(/Round-off \(INR\)/i)).toBeInTheDocument();

    // Click Auto-Adjust button
    const autoAdjustBtn = screen.getByRole('button', { name: /Auto-Adjust \(\+₹1\) to Match Duty Paid/i });
    fireEvent.click(autoAdjustBtn);

    // Verify previewCalculation was invoked with roundOffAdjustment: 1
    await waitFor(() => {
      expect(boeEntryService.previewCalculation).toHaveBeenCalled();
      const called = vi.mocked(boeEntryService.previewCalculation).mock.calls.at(-1)?.[0];
      expect(called?.roundOffAdjustment).toBe(1);
    });
  });

  it('uploads a BOE PDF, parses multi-invoice BOE sections, applies & saves calculation + attachment', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);
    vi.mocked(boeService.list).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-krw',
          supplierId: 'sup-kr',
          supplierName: 'KOREA WECOSTA CO LTD',
          invoiceNumber: 'KWC-261014-001',
          invoiceDate: '2026-10-14',
          goodsCategory: 'Auto Parts',
          invoiceValue: 50518800,
          invoiceCurrency: 'KRW',
          incoterm: 'FOB',
          shipmentMode: 'Sea',
          shipmentType: 'Dutiable',
          blAwbNumber: 'MBL1',
          blAwbDate: '2026-10-21',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 2500,
          etd: '',
          eta: '',
          status: 'docs-rcvd',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: { id: 'sh-krw', invoiceNumber: 'KWC-261014-001', invoiceCurrency: 'KRW', incoterm: 'FOB' } as never,
      params: {
        shipmentId: 'sh-krw',
        boeId: '',
        supplierName: 'KOREA WECOSTA CO LTD',
        invoiceNumber: 'KWC-261014-001',
        invoiceCurrency: 'KRW',
        incoterm: 'FOB',
        status: 'Awaiting BOE Data',
        exchangeRate: 1,
        freightCost: 0,
        exwCost: 0,
        originInlandFreight: 0,
        exportHandling: 0,
        loadingCharges: 0,
        packingCharges: 0,
        otherRule10Additions: 0,
        insuranceMode: 'rate',
        actualInsurance: 0,
        insuranceRate: 0.015,
        rodtepScripBalance: 0,
        interest: 0,
        roundOffAdjustment: 0,
        lineItems: [
          {
            itemId: 'it-1',
            partNumber: '53130471',
            description: 'ACOUSTIC ASSY- AIR',
            hsnCode: '87089900',
            unit: 'PCS',
            quantity: 2520,
            unitPrice: 2678,
            actualBcdRate: 15,
            actualSwsRate: 10,
            actualIgstRate: 18,
            calculationMethod: 'Standard',
            boeBcdRate: 15,
            boeSwsRate: 10,
            boeIgstRate: 18,
          },
        ],
      },
      result: {
        items: [
          {
            itemId: 'it-1',
            partNumber: '53130471',
            description: 'ACOUSTIC ASSY- AIR',
            hsnCode: '87089900',
            unit: 'PCS',
            quantity: 2520,
            unitPrice: 2678,
            itemForexValue: 6748560,
            itemValueInr: 6748560,
            itemFreight: 0,
            itemExw: 0,
            itemInsurance: 0,
            itemOriginCharges: 0,
            assessableValue: 6748560,
            calculationMethod: 'Standard',
            actualBcdRate: 15,
            actualSwsRate: 10,
            actualIgstRate: 18,
            boeBcdRate: 15,
            boeSwsRate: 10,
            boeIgstRate: 18,
            grossBcd: 1012284,
            rodtepUtilized: 0,
            bcdCashPayable: 1012284,
            bcdValue: 1012284,
            swsValue: 101228.4,
            igstValue: 1415173,
            totalLineDuty: 2528685,
            totalLineCashDuty: 2528685,
            bcdDiscrepancy: false,
          } as unknown as BOECalcLineResult,
        ],
        totalInvoiceValue: 6748560,
        totalValueInr: 6748560,
        totalFreight: 0,
        totalExw: 0,
        totalInsurance: 0,
        totalOriginCharges: 0,
        totalAssessableValue: 6748560,
        grossBcdTotal: 1012284,
        bcdTotal: 1012284,
        swsTotal: 101228,
        igstTotal: 1415173,
        interest: 0,
        roundOffAdjustment: 0,
        customsDutyTotal: 2528685,
        cashCustomsDutyTotal: 2528685,
        hasBlockingBcdOverride: false,
        cifZeroLocked: false,
        payloadBytes: 512,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: false,
    });

    vi.mocked(prepareDocumentForAI).mockResolvedValue({
      text: 'INDIAN CUSTOMS INMAA1 4858782 04/11/2026',
      imageDataUrls: [],
      fileName: 'boe_4858782.pdf',
    });

    vi.mocked(boeEntryService.parseBOEDocument).mockResolvedValue({
      beNumber: '4858782',
      beDate: '2026-11-04',
      location: 'INMAA1',
      beType: 'H',
      beStatus: 'OOC COPY',
      oocDate: '2026-11-11',
      totalAssessableValue: 7145025,
      totalDuty: 1749816,
      interestInr: 4315,
      totalAmountInr: 1754131,
      challanNumber: '2064086969',
      paymentDate: '2026-11-11',
      dutyPaid: 1749816,
      exchangeRates: { KRW: 0.0725, USD: 95.9 },
      source: 'icegate_deterministic',
      invoices: [
        {
          invoiceSrNo: 1,
          invoiceNumber: 'KWC-261014-001',
          invoiceDate: '2026-10-14',
          currency: 'KRW',
          incoterm: 'FOB',
          invoiceValue: 50518800,
          exchangeRate: 0.0725,
          freightCostInr: 314197,
          miscChargesInr: 166142,
          insuranceRate: 0.015,
          actualInsuranceInr: 0,
          assessableValueInr: 4143526.31,
          tradeAgreement: 'India-Korea CEPA (Comprehensive Economic Partnership Agreement)',
          certificateOfOriginNo: 'K032-26-0623402',
          certificateOfOriginDate: '2025-11-02',
          items: [
            {
              invoiceSrNo: 1,
              itemSrNo: 1,
              cth: '87089900',
              description: 'ACOUSTIC ASSY- AIR ( BA K1.0)INDIA-53130471',
              partNumber: '53130471',
              quantity: 2520,
              unit: 'PCS',
              unitPrice: 2678,
              assessableValueInr: 553513.46,
              bcdRate: 5,
              swsRate: 10,
              igstRate: 18,
              bcdAmountInr: 27675.7,
              swsAmountInr: 2767.6,
              igstAmountInr: 105112.2,
              totalDutyInr: 135555.5,
              notificationNo: '152/2009',
              notificationSrNo: '896',
              calculationMethod: 'CEPA',
            },
          ],
        },
        {
          invoiceSrNo: 2,
          invoiceNumber: 'KWC-261014-002',
          invoiceDate: '2026-10-14',
          currency: 'USD',
          incoterm: 'FOB',
          invoiceValue: 27420,
          exchangeRate: 95.9,
          freightCostInr: 288443,
          miscChargesInr: 83071,
          insuranceRate: 0.015,
          actualInsuranceInr: 0,
          assessableValueInr: 3001498.9,
          tradeAgreement: '',
          certificateOfOriginNo: '',
          certificateOfOriginDate: '',
          items: [],
        },
      ],
    } as never);

    vi.mocked(boeEntryService.previewCalculation).mockResolvedValue({
      items: [],
      totalInvoiceValue: 6748560,
      totalValueInr: 489270.6,
      totalFreight: 314197,
      totalExw: 166142,
      totalInsurance: 98,
      totalOriginCharges: 166142,
      totalAssessableValue: 969707.6,
      grossBcdTotal: 48485,
      bcdTotal: 48485,
      swsTotal: 4849,
      igstTotal: 184148,
      interest: 0,
      roundOffAdjustment: 0,
      customsDutyTotal: 237482,
      cashCustomsDutyTotal: 237482,
      hasBlockingBcdOverride: false,
      cifZeroLocked: false,
      payloadBytes: 512,
      payloadWarning: false,
    } as unknown as BOECalculationResult);

    vi.mocked(boeEntryService.saveCalculation).mockResolvedValue({
      id: 'BOEC-NEW1',
      shipmentId: 'sh-krw',
      boeId: '',
      beNumber: '',
      beDate: '',
      supplierName: 'KOREA WECOSTA CO LTD',
      invoiceNumber: 'KWC-261014-001',
      status: 'Awaiting BOE Data',
      customsDutyTotal: 237482,
      dutyPaid: 0,
      assessableTotal: 969707.6,
      createdAt: '',
    });

    vi.mocked(boeService.saveAttachmentBase64).mockResolvedValue({
      id: 'ATT-1',
      boeCalculationId: 'BOEC-NEW1',
      boeId: '',
      docCategory: 'FINAL_COPY',
      fileName: 'boe_4858782.pdf',
      filePath: 'boe/BOEC-NEW1/boe_4858782.pdf',
      uploadedAt: '',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    const uploadBtn = await screen.findByRole('button', { name: /Upload BOE PDF/i });
    fireEvent.click(uploadBtn);

    expect(await screen.findByText(/Upload BOE PDF & Update Calculation/i)).toBeInTheDocument();

    const fileInput = document.querySelector('input[type="file"][accept*=".pdf"]') as HTMLInputElement;
    expect(fileInput).toBeTruthy();

    const pdfFile = new File(['%PDF-1.4 sample'], 'boe_4858782.pdf', { type: 'application/pdf' });
    fireEvent.change(fileInput, { target: { files: [pdfFile] } });

    await waitFor(() => expect(boeEntryService.parseBOEDocument).toHaveBeenCalled());
    expect(await screen.findByText(/Multi-Invoice BOE Detected \(2 invoices\)/i)).toBeInTheDocument();
    expect(screen.getByText(/Exact Part/i)).toBeInTheDocument();

    const applySaveBtn = screen.getByRole('button', { name: /Apply & Save Calculation/i });
    fireEvent.click(applySaveBtn);

    await waitFor(() => expect(boeEntryService.saveCalculation).toHaveBeenCalled());
    const savedPayload = vi.mocked(boeEntryService.saveCalculation).mock.calls[0]?.[0];
    expect(savedPayload?.exchangeRate).toBe(0.0725);
    expect(savedPayload?.freightCost).toBe(314197);
    expect(savedPayload?.otherRule10Additions).toBe(166142);
    expect(savedPayload?.certificateOfOriginNo).toBe('K032-26-0623402');
    expect(savedPayload?.lineItems?.[0]?.calculationMethod).toBe('CEPA');
    expect(savedPayload?.lineItems?.[0]?.boeBcdRate).toBe(5);
    await waitFor(() =>
      expect(boeService.saveAttachmentBase64).toHaveBeenCalledWith(
        'BOEC-NEW1',
        '',
        'FINAL_COPY',
        'boe_4858782.pdf',
        expect.any(String),
      ),
    );
  });

  it('includes saved/reconciled shipments when toggled and shows Update Calculation', async () => {
    vi.mocked(boeService.list).mockResolvedValue([]);
    vi.mocked(boeSummaryService.list).mockResolvedValue([
      {
        id: 'calc-saved-1',
        shipmentId: 'sh-saved-1',
        boeId: 'boe-1',
        beNumber: 'BE-900',
        beDate: '2026-10-01',
        supplierName: 'Bosch GmbH',
        invoiceNumber: 'INV-SAVED',
        status: 'Reconciled',
        customsDutyTotal: 25000,
        dutyPaid: 25000,
        assessableTotal: 100000,
        createdAt: '2026-10-02T10:00:00Z',
      },
    ]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-saved-1',
          supplierId: 'sup-1',
          supplierName: 'Bosch GmbH',
          invoiceNumber: 'INV-SAVED',
          invoiceDate: '2026-10-01',
          goodsCategory: 'Parts',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: 'AWB1',
          blAwbDate: '2026-10-01',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'customs-clearance',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: { id: 'sh-saved-1', invoiceNumber: 'INV-SAVED', invoiceCurrency: 'USD', incoterm: 'CIF' } as never,
      params: {
        id: 'calc-saved-1',
        shipmentId: 'sh-saved-1',
        boeId: '',
        supplierName: 'Bosch GmbH',
        invoiceNumber: 'INV-SAVED',
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        status: 'Reconciled',
        exchangeRate: 85,
        freightCost: 0,
        exwCost: 0,
        originInlandFreight: 0,
        exportHandling: 0,
        loadingCharges: 0,
        packingCharges: 0,
        otherRule10Additions: 0,
        insuranceMode: 'included',
        actualInsurance: 0,
        insuranceRate: 0,
        rodtepScripBalance: 0,
        interest: 0,
        roundOffAdjustment: 0,
        lineItems: [],
      },
      result: {
        items: [],
        totalInvoiceValue: 1000,
        totalValueInr: 85000,
        totalFreight: 0,
        totalExw: 0,
        totalInsurance: 0,
        totalOriginCharges: 0,
        totalAssessableValue: 85000,
        grossBcdTotal: 6375,
        bcdTotal: 6375,
        swsTotal: 638,
        igstTotal: 16562,
        interest: 0,
        roundOffAdjustment: 0,
        customsDutyTotal: 23575,
        cashCustomsDutyTotal: 23575,
        hasBlockingBcdOverride: false,
        cifZeroLocked: true,
        payloadBytes: 512,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: true,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    const toggle = await screen.findByLabelText(/Include Saved \/ Reconciled/i);
    expect(screen.queryByRole('button', { name: /Update Calculation/i })).not.toBeInTheDocument();

    fireEvent.click(toggle);

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Update Calculation/i })).toBeInTheDocument(),
    );
  });

  it('sorts scrambled PDF stream text spans into visual top-to-bottom left-to-right rows and drops rotated margin labels', () => {
    const scrambledSpans = [
      // Rotated vertical sidebar label (should be ignored)
      { str: 'B. ITEM DUTY', transform: [0, 1, -1, 0, 12, 420] },
      // Second visual row emitted out of order in PDF stream
      { str: '18', transform: [1, 0, 0, 1, 350, 400] },
      { str: 'Rate', transform: [1, 0, 0, 1, 40, 400] },
      { str: '10', transform: [1, 0, 0, 1, 200, 400] },
      { str: '7.5', transform: [1, 0, 0, 1, 120, 400] },
      // First visual row emitted AFTER second row in stream
      { str: '56132711(PART OF', transform: [1, 0, 0, 1, 250, 500] },
      { str: '1 1 84819090 NOEXCISE', transform: [1, 0, 0, 1, 40, 500] },
    ];
    const layoutText = groupPdfItemsByLayout(scrambledSpans);
    expect(layoutText).toBe('1 1 84819090 NOEXCISE 56132711(PART OF\nRate 7.5 10 18');
  });

  it('combines Interest + Penalty + Fine into Interest and enables Air 20% FOB freight basis on Air BOE upload', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);
    vi.mocked(boeService.list).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-air',
          supplierId: 'sup-kr',
          supplierName: 'INZI Controls Co Limited',
          invoiceNumber: 'ICK-ICI261103NON',
          invoiceDate: '2026-11-03',
          goodsCategory: 'Auto Parts',
          invoiceValue: 420,
          invoiceCurrency: 'USD',
          incoterm: 'FOB',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: '61592173782',
          blAwbDate: '2026-11-04',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 71.9,
          etd: '',
          eta: '',
          status: 'docs-rcvd',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: { id: 'sh-air', invoiceNumber: 'ICK-ICI261103NON', invoiceCurrency: 'USD', incoterm: 'FOB', shipmentMode: 'Air' } as never,
      params: {
        shipmentId: 'sh-air',
        boeId: '',
        supplierName: 'INZI Controls Co Limited',
        invoiceNumber: 'ICK-ICI261103NON',
        invoiceCurrency: 'USD',
        incoterm: 'FOB',
        status: 'Awaiting BOE Data',
        shipmentMode: 'Air',
        airFreightBasis: 'actual_capped',
        exchangeRate: 95.35,
        freightCost: 0,
        exwCost: 0,
        originInlandFreight: 0,
        exportHandling: 0,
        loadingCharges: 0,
        packingCharges: 0,
        otherRule10Additions: 0,
        insuranceMode: 'rate',
        actualInsurance: 0,
        insuranceRate: 1.125,
        rodtepScripBalance: 0,
        interest: 0,
        roundOffAdjustment: 0,
        lineItems: [],
      },
      result: {
        items: [],
        totalInvoiceValue: 420,
        totalValueInr: 40047,
        totalFreight: 8009,
        actualFreightInput: 12000,
        maxAirFreight20Pct: 8009.4,
        freightCappedAt20Pct: true,
        totalExw: 0,
        totalInsurance: 450.5,
        totalOriginCharges: 0,
        totalAssessableValue: 48507,
        grossBcdTotal: 7276,
        bcdTotal: 7276,
        swsTotal: 728,
        igstTotal: 10172,
        interest: 5022,
        roundOffAdjustment: 0,
        customsDutyTotal: 23198,
        cashCustomsDutyTotal: 23198,
        hasBlockingBcdOverride: false,
        cifZeroLocked: false,
        payloadBytes: 512,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: false,
    });

    vi.mocked(prepareDocumentForAI).mockResolvedValue({
      text: 'INMAA4 4955840 08/11/2026 H\nOOC COPY Air',
      imageDataUrls: [],
      fileName: 'boe_4955840.pdf',
    });

    vi.mocked(boeEntryService.parseBOEDocument).mockResolvedValue({
      beNumber: '4955840',
      beDate: '2026-11-08',
      location: 'INMAA4',
      beType: 'H',
      beStatus: 'OOC COPY',
      shipmentMode: 'Air',
      oocDate: '2026-11-09',
      totalAssessableValue: 48507,
      totalDuty: 18176,
      interestInr: 22,
      penaltyInr: 0,
      fineInr: 5000,
      totalAmountInr: 23198,
      challanNumber: '2064112233',
      paymentDate: '2026-11-09',
      dutyPaid: 23198,
      exchangeRates: { USD: 95.35 },
      source: 'icegate_deterministic',
      invoices: [
        {
          invoiceSrNo: 1,
          invoiceNumber: 'ICK-ICI261103NON',
          invoiceDate: '2026-11-03',
          currency: 'USD',
          incoterm: 'FOB',
          invoiceValue: 420,
          exchangeRate: 95.35,
          freightCostInr: 8009,
          miscChargesInr: 0,
          insuranceRate: 1.125,
          actualInsuranceInr: 0,
          assessableValueInr: 48507,
          tradeAgreement: '',
          certificateOfOriginNo: '',
          certificateOfOriginDate: '',
          items: [],
        },
      ],
    } as never);

    vi.mocked(boeService.upsertFromParsedBOE).mockResolvedValue({
      id: 'BOE-AIR-1',
      beNumber: '4955840',
      beDate: '2026-11-08',
      location: 'INMAA4',
      totalAssessmentValue: 48507,
      dutyAmount: 23198,
      paymentDate: '2026-11-09',
      dutyPaid: 23198,
      challanNumber: '2064112233',
      refId: '',
      transactionId: '',
    });
    vi.mocked(boeEntryService.previewCalculation).mockResolvedValue({
      items: [],
      totalInvoiceValue: 420,
      totalValueInr: 40047,
      totalFreight: 8009,
      actualFreightInput: 8009,
      maxAirFreight20Pct: 8009.4,
      freightCappedAt20Pct: false,
      totalExw: 0,
      totalInsurance: 450.5,
      totalOriginCharges: 0,
      totalAssessableValue: 48507,
      grossBcdTotal: 7276,
      bcdTotal: 7276,
      swsTotal: 728,
      igstTotal: 10172,
      interest: 5022,
      roundOffAdjustment: 0,
      customsDutyTotal: 23198,
      cashCustomsDutyTotal: 23198,
      hasBlockingBcdOverride: false,
      cifZeroLocked: false,
      payloadBytes: 512,
      payloadWarning: false,
    } as unknown as BOECalculationResult);
    vi.mocked(boeEntryService.saveCalculation).mockResolvedValue({
      id: 'BOEC-AIR-1',
      shipmentId: 'sh-air',
      boeId: 'BOE-AIR-1',
      beNumber: '4955840',
      beDate: '2026-11-08',
      supplierName: 'INZI Controls Co Limited',
      invoiceNumber: 'ICK-ICI261103NON',
      status: 'Reconciled',
      customsDutyTotal: 23198,
      dutyPaid: 23198,
      assessableTotal: 48507,
      createdAt: '',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    const uploadBtn = await screen.findByRole('button', { name: /Upload BOE PDF/i });
    fireEvent.click(uploadBtn);

    const fileInput = document.querySelector('input[type="file"][accept*=".pdf"]') as HTMLInputElement;
    const pdfFile = new File(['%PDF-1.4 sample'], 'boe_4955840.pdf', { type: 'application/pdf' });
    fireEvent.change(fileInput, { target: { files: [pdfFile] } });

    expect(await screen.findByText(/Int 22 \+ Pnlty 0 \+ Fine 5,000/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Apply & Save Calculation/i }));

    await waitFor(() => expect(boeEntryService.saveCalculation).toHaveBeenCalled());
    const savedPayload = vi.mocked(boeEntryService.saveCalculation).mock.calls[0]?.[0];
    expect(savedPayload?.interest).toBe(5022);
    expect(savedPayload?.shipmentMode).toBe('Air');
    expect(savedPayload?.airFreightBasis).toBe('actual_capped');
  });

  it('allows searching and selecting a shipment in BOEEntryPage shipment combobox', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);
    vi.mocked(boeService.list).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'sh-1',
          supplierId: 'sup-1',
          supplierName: 'INZI Controls Co Limited',
          invoiceNumber: 'ICKK-1001',
          invoiceDate: '2026-11-01',
          goodsCategory: 'Parts',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Sea',
          shipmentType: 'Dutiable',
          blAwbNumber: 'BL-1',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 10,
          etd: '',
          eta: '',
          status: 'In Transit',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
        {
          id: 'sh-2',
          supplierId: 'sup-2',
          supplierName: 'Korea Wecosta Co Ltd',
          invoiceNumber: 'KWC-2002',
          invoiceDate: '2026-11-02',
          goodsCategory: 'Parts',
          invoiceValue: 2000,
          invoiceCurrency: 'USD',
          incoterm: 'EXW',
          shipmentMode: 'Air',
          shipmentType: 'Dutiable',
          blAwbNumber: 'AWB-2',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 5,
          etd: '',
          eta: '',
          status: 'In Transit',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(boeEntryService.loadShipmentContext).mockImplementation(async (shipmentId) => ({
      shipment: {
        id: shipmentId,
        invoiceNumber: shipmentId === 'sh-2' ? 'KWC-2002' : 'ICKK-1001',
        invoiceCurrency: 'USD',
        incoterm: shipmentId === 'sh-2' ? 'EXW' : 'CIF',
      } as never,
      params: {
        shipmentId,
        boeId: '',
        supplierName: shipmentId === 'sh-2' ? 'Korea Wecosta Co Ltd' : 'INZI Controls Co Limited',
        invoiceNumber: shipmentId === 'sh-2' ? 'KWC-2002' : 'ICKK-1001',
        incoterm: shipmentId === 'sh-2' ? 'EXW' : 'CIF',
        invoiceCurrency: 'USD',
        status: 'Awaiting BOE Data',
        exchangeRate: 84,
        freightBasis: 'included',
        airFreightBasis: 'actual_uncapped',
        freightCost: 0,
        exwCost: 0,
        insuranceBasis: 'included',
        insuranceRate: 0,
        insuranceActual: 0,
        interest: 0,
        tradeAgreement: '',
        lineItems: [],
      } as unknown as BOECalcParams,
      result: {
        items: [],
        totalInvoiceValue: 1000,
        totalValueInr: 84000,
        totalFreight: 0,
        totalExw: 0,
        totalInsurance: 0,
        totalAssessableValue: 84000,
        bcdTotal: 0,
        swsTotal: 0,
        igstTotal: 0,
        interest: 0,
        customsDutyTotal: 0,
        hasBlockingBcdOverride: false,
        cifZeroLocked: false,
        payloadBytes: 128,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: false,
    }));

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    const shipmentCombobox = await screen.findByRole('combobox', { name: 'Shipment' });
    await waitFor(() => expect(shipmentCombobox).toHaveTextContent(/ICKK-1001/i));

    fireEvent.click(shipmentCombobox);
    const popover = await screen.findByRole('dialog', { name: 'Shipment' });
    const searchInput = within(popover).getByLabelText('Search shipment invoice, supplier, incoterm...');
    fireEvent.change(searchInput, { target: { value: 'Wecosta' } });

    expect(within(popover).queryByText(/ICKK-1001 — INZI Controls/i)).not.toBeInTheDocument();
    fireEvent.click(within(popover).getByText(/KWC-2002 — Korea Wecosta/i));

    await waitFor(() => {
      expect(boeEntryService.loadShipmentContext).toHaveBeenCalledWith('sh-2');
      expect(shipmentCombobox).toHaveTextContent(/KWC-2002/i);
    });
  });

  it('syncs returned calculation id after first Save Calculation so second click updates instead of creating duplicate', async () => {
    vi.mocked(boeService.list).mockResolvedValue([]);
    vi.mocked(boeSummaryService.list).mockResolvedValue([]);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SHP-010',
          supplierId: 'sup-1',
          supplierName: 'INZI Controls Co Limited',
          invoiceNumber: 'ICKK-ICAN261117',
          invoiceDate: '2026-12-10',
          goodsCategory: 'Parts',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Sea',
          shipmentType: 'FCL',
          status: 'in-transit',
          isFrozen: false,
        } as never,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(boeEntryService.loadShipmentContext).mockResolvedValue({
      shipment: {
        id: 'SHP-010',
        supplierId: 'sup-1',
        supplierName: 'INZI Controls Co Limited',
        invoiceNumber: 'ICKK-ICAN261117',
        invoiceDate: '2026-12-10',
        goodsCategory: 'Parts',
        invoiceValue: 1000,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
        status: 'in-transit',
        isFrozen: false,
      } as never,
      params: {
        id: '',
        shipmentId: 'SHP-010',
        boeId: '',
        supplierName: 'INZI Controls Co Limited',
        invoiceNumber: 'ICKK-ICAN261117',
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        status: 'Awaiting BOE Data',
        exchangeRate: 84,
        freightCost: 0,
        exwCost: 0,
        insuranceMode: 'included',
        insuranceRate: 0,
        actualInsurance: 0,
        interest: 0,
        tradeAgreement: '',
        lineItems: [],
      } as unknown as BOECalcParams,
      result: {
        items: [],
        totalInvoiceValue: 1000,
        totalValueInr: 84000,
        totalFreight: 0,
        totalExw: 0,
        totalInsurance: 0,
        totalAssessableValue: 84000,
        bcdTotal: 0,
        swsTotal: 0,
        igstTotal: 0,
        interest: 0,
        customsDutyTotal: 0,
        hasBlockingBcdOverride: false,
        cifZeroLocked: false,
        payloadBytes: 128,
        payloadWarning: false,
      } as unknown as BOECalculationResult,
      hasSaved: false,
    });

    vi.mocked(boeEntryService.saveCalculation).mockResolvedValue({
      id: 'BOEC-SHP10',
      shipmentId: 'SHP-010',
      boeId: '',
      beNumber: '',
      beDate: '',
      supplierName: 'INZI Controls Co Limited',
      invoiceNumber: 'ICKK-ICAN261117',
      status: 'Awaiting BOE Data',
      customsDutyTotal: 0,
      dutyPaid: 0,
      assessableTotal: 84000,
      createdAt: '',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <BOEEntryPage />
        </AuthProvider>
      </MemoryRouter>
    );

    const saveBtn = await screen.findByRole('button', { name: /Save Calculation/i });
    fireEvent.click(saveBtn);

    await waitFor(() => expect(boeEntryService.saveCalculation).toHaveBeenCalledTimes(1));
    expect(vi.mocked(boeEntryService.saveCalculation).mock.calls[0]?.[0]?.id).toBe('');

    const updateBtn = await screen.findByRole('button', { name: /Update Calculation/i });
    fireEvent.click(updateBtn);

    await waitFor(() => expect(boeEntryService.saveCalculation).toHaveBeenCalledTimes(2));
    expect(vi.mocked(boeEntryService.saveCalculation).mock.calls[1]?.[0]?.id).toBe('BOEC-SHP10');
  });
});
