import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { UnsavedChangesProvider, useOptionalUnsavedChanges } from '@/contexts/UnsavedChangesContext';
import { InvoicesPage } from '@/pages/InvoicesPage';
import { InvoiceWizardPage } from '@/pages/InvoiceWizardPage';
import { itemService, optionsService, supplierService } from '@/services/master-service';
import { securityService } from '@/services/security-service';
import {
  invoiceService,
  invoiceWizardService,
  shipmentService,
  type ShipmentContainer,
} from '@/services/shipment-invoice-service';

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
  itemService: {
    list: vi.fn().mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 }),
  },
}));

vi.mock('@/services/shipment-invoice-service', () => ({
  shipmentService: {
    list: vi.fn(),
    getById: vi.fn(),
    getDetail: vi.fn(),
    checkDuplicate: vi.fn(),
    listContainers: vi.fn(),
  },
  invoiceService: {
    list: vi.fn(),
    getDetail: vi.fn(),
    delete: vi.fn(),
    listActiveShipments: vi.fn(),
  },
  invoiceWizardService: {
    parseMultiLinePaste: vi.fn(),
    saveInvoice: vi.fn(),
  },
}));

function makeContainer(overrides: Partial<ShipmentContainer>): ShipmentContainer {
  return {
    id: 'CONT-1',
    shipmentId: 'SHP-1',
    containerNumber: 'WHLU5837201',
    containerSizeType: '40FT',
    sealNumber: '',
    routeType: 'DIRECT',
    warehouseName: '',
    gateInDate: '',
    gateOutDate: '',
    freeDaysAllowed: 3,
    storageRatePerDay: 500,
    portDemurrageFreeDays: 3,
    portDemurrageRatePerDay: 500,
    portDemurrageAmount: 0,
    cfsGroundRentFreeDays: 3,
    cfsGroundRentRatePerDay: 300,
    cfsGroundRentAmount: 0,
    shippingLineDetentionFreeDays: 14,
    shippingLineDetentionRatePerDay: 1000,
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
    items: [],
    createdAt: '',
    updatedAt: '',
    ...overrides,
  };
}

describe('Invoice Container Assignment UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    if (typeof Element !== 'undefined' && !Element.prototype.scrollIntoView) {
      Element.prototype.scrollIntoView = vi.fn();
    }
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
      permissions: ['data.read', 'data.write', 'data.delete', 'role.write'],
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
    vi.mocked(invoiceService.list).mockResolvedValue([]);
  });

  it('assigns distinct containers to split-container lines for the same part in InvoiceWizardPage and sends containerId on save', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-500',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-SPLIT-500',
        invoiceDate: '2026-11-10',
        goodsCategory: 'Auto Parts',
        invoiceValue: 200,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
        blAwbNumber: '',
        blAwbDate: '',
        vesselName: '',
        containerNumber: 'WHLU5837201, WHSU5683966',
        grossWeightKg: 0,
        etd: '',
        eta: '',
        status: 'docs-rcvd',
        dateOfDelivery: '',
        isFrozen: false,
        createdAt: '',
      },
    ]);

    vi.mocked(shipmentService.listContainers).mockResolvedValue([
      makeContainer({
        id: 'CONT-A',
        shipmentId: 'SHP-500',
        containerNumber: 'WHLU5837201',
        containerSizeType: '40FT',
      }),
      makeContainer({
        id: 'CONT-B',
        shipmentId: 'SHP-500',
        containerNumber: 'WHSU5683966',
        containerSizeType: '40FT',
      }),
    ]);

    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-001',
          partNumber: '53297471',
          itemDescription: 'Steel Coil',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 100,
          hsnCode: '85371000',
          supplierId: 'SUP-1',
          supplierName: 'Acme Corp',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '7.5',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 1,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 1,
          photoPath: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      invoice: {
        id: 'INV-500',
        shipmentId: 'SHP-500',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-SPLIT-500',
        invoiceDate: '2026-11-10',
        currency: 'USD',
        shipmentInvoiceValue: 200,
        computedTotal: 200,
        lineCount: 2,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [],
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoiceWizardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Continue to Line Items/i })).not.toBeDisabled();
      expect(shipmentService.listContainers).toHaveBeenCalledWith('SHP-500');
    });

    fireEvent.click(screen.getByRole('button', { name: /Continue to Line Items/i }));

    // Add the same part twice
    fireEvent.click(screen.getByRole('button', { name: /Add Line/i }));
    fireEvent.click(screen.getByRole('button', { name: /Add Line/i }));

    // Select WHLU5837201 on line 1
    fireEvent.click(screen.getByRole('combobox', { name: /Container for line 1/i }));
    const opt1 = await screen.findByRole('option', { name: 'WHLU5837201 (40FT)' });
    fireEvent.click(opt1);

    // Select WHSU5683966 on line 2
    fireEvent.click(screen.getByRole('combobox', { name: /Container for line 2/i }));
    const opt2 = await screen.findByRole('option', { name: 'WHSU5683966 (40FT)' });
    fireEvent.click(opt2);

    fireEvent.click(screen.getByRole('button', { name: /Review & Save/i }));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Finalize Invoice/i })).not.toBeDisabled();
    });

    fireEvent.click(screen.getByRole('button', { name: /Finalize Invoice/i }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-500',
          finalize: true,
          lines: [
            expect.objectContaining({
              itemId: 'ITM-001',
              containerId: 'CONT-A',
              quantity: 1,
              unitPrice: 100,
            }),
            expect.objectContaining({
              itemId: 'ITM-001',
              containerId: 'CONT-B',
              quantity: 1,
              unitPrice: 100,
            }),
          ],
        }),
      );
    });
  });

  it('displays container badges in InvoicesPage, preserves untouched line containerId on edit, and allows changing container', async () => {
    const mockDetail = {
      invoice: {
        id: 'INV-600',
        shipmentId: 'SHP-600',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-ACME-600',
        invoiceDate: '2026-11-11',
        currency: 'USD',
        shipmentInvoiceValue: 200,
        computedTotal: 200,
        lineCount: 2,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-1',
          invoiceId: 'INV-600',
          itemId: 'ITM-1',
          containerId: 'CONT-A',
          containerNumber: 'WHLU5837201',
          containerSizeType: '40FT',
          partNumber: 'PART-A',
          itemDescription: 'Part A Description',
          unit: 'PCS',
          hsnCode: '8501',
          quantity: 2,
          unitPrice: 50,
          masterUnitPrice: 50,
          lineTotal: 100,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
        {
          id: 'IL-2',
          invoiceId: 'INV-600',
          itemId: 'ITM-2',
          containerId: 'CONT-B',
          containerNumber: 'WHSU5683966',
          containerSizeType: '40FT',
          partNumber: 'PART-B',
          itemDescription: 'Part B Description',
          unit: 'PCS',
          hsnCode: '8502',
          quantity: 2,
          unitPrice: 50,
          masterUnitPrice: 50,
          lineTotal: 100,
          dutyPercent: 5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    };

    vi.mocked(invoiceService.list).mockResolvedValue([mockDetail.invoice]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue(mockDetail);
    vi.mocked(shipmentService.listContainers).mockResolvedValue([
      makeContainer({
        id: 'CONT-A',
        shipmentId: 'SHP-600',
        containerNumber: 'WHLU5837201',
        containerSizeType: '40FT',
      }),
      makeContainer({
        id: 'CONT-B',
        shipmentId: 'SHP-600',
        containerNumber: 'WHSU5683966',
        containerSizeType: '40FT',
      }),
    ]);
    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      ...mockDetail,
      lines: [
        {
          ...mockDetail.lines[0]!,
          quantity: 3,
          lineTotal: 150,
          containerId: 'CONT-B',
          containerNumber: 'WHSU5683966',
        },
        mockDetail.lines[1]!,
      ],
      invoice: { ...mockDetail.invoice, computedTotal: 250, status: 'Draft' },
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-600')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByTitle('View Details'));

    await waitFor(() => {
      expect(screen.getByText('WHLU5837201 (40FT)')).toBeInTheDocument();
      expect(screen.getByText('WHSU5683966 (40FT)')).toBeInTheDocument();
      expect(shipmentService.listContainers).toHaveBeenCalledWith('SHP-600');
    });

    // Open Edit Line dialog on Line 1
    const editLineBtns = screen.getAllByTitle('Edit line item');
    fireEvent.click(editLineBtns[0]!);

    const dialog = await screen.findByRole('dialog', { name: /Edit Line Item: PART-A/i });
    const qtyInput = within(dialog).getByLabelText(/Quantity \*/i);
    fireEvent.change(qtyInput, { target: { value: '3' } });

    // Change Line 1's container from CONT-A to CONT-B
    fireEvent.click(within(dialog).getByRole('combobox', { name: /Container/i }));
    const optB = await screen.findByRole('option', { name: 'WHSU5683966 (40FT)' });
    fireEvent.click(optB);

    fireEvent.click(within(dialog).getByRole('button', { name: 'Save Changes' }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-600',
          shipmentId: 'SHP-600',
          lines: [
            expect.objectContaining({
              itemId: 'ITM-1',
              quantity: 3,
              containerId: 'CONT-B',
            }),
            expect.objectContaining({
              itemId: 'ITM-2',
              quantity: 2,
              containerId: 'CONT-B',
            }),
          ],
        }),
      );
    });
  });

  it('preserves containerId on remaining lines when removing or adding a line item in InvoicesPage', async () => {
    const mockDetail = {
      invoice: {
        id: 'INV-700',
        shipmentId: 'SHP-700',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-ACME-700',
        invoiceDate: '2026-11-12',
        currency: 'USD',
        shipmentInvoiceValue: 200,
        computedTotal: 200,
        lineCount: 2,
        status: 'Draft',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-1',
          invoiceId: 'INV-700',
          itemId: 'ITM-1',
          containerId: 'CONT-A',
          containerNumber: 'WHLU5837201',
          containerSizeType: '40FT',
          partNumber: 'PART-A',
          itemDescription: 'Part A Description',
          unit: 'PCS',
          hsnCode: '8501',
          quantity: 2,
          unitPrice: 50,
          masterUnitPrice: 50,
          lineTotal: 100,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
        {
          id: 'IL-2',
          invoiceId: 'INV-700',
          itemId: 'ITM-2',
          containerId: 'CONT-B',
          containerNumber: 'WHSU5683966',
          containerSizeType: '40FT',
          partNumber: 'PART-B',
          itemDescription: 'Part B Description',
          unit: 'PCS',
          hsnCode: '8502',
          quantity: 2,
          unitPrice: 50,
          masterUnitPrice: 50,
          lineTotal: 100,
          dutyPercent: 5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    };

    vi.mocked(invoiceService.list).mockResolvedValue([mockDetail.invoice]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue(mockDetail);
    vi.mocked(shipmentService.listContainers).mockResolvedValue([
      makeContainer({
        id: 'CONT-A',
        shipmentId: 'SHP-700',
        containerNumber: 'WHLU5837201',
        containerSizeType: '40FT',
      }),
      makeContainer({
        id: 'CONT-B',
        shipmentId: 'SHP-700',
        containerNumber: 'WHSU5683966',
        containerSizeType: '40FT',
      }),
    ]);
    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-3',
          partNumber: 'PART-C',
          itemDescription: 'Part C Description',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 25,
          hsnCode: '8503',
          supplierId: 'SUP-1',
          supplierName: 'Acme Corp',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '7.5',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 1,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 1,
          photoPath: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(invoiceWizardService.saveInvoice)
      .mockResolvedValueOnce({
        ...mockDetail,
        lines: [
          ...mockDetail.lines,
          {
            id: 'IL-3',
            invoiceId: 'INV-700',
            itemId: 'ITM-3',
            containerId: 'CONT-B',
            containerNumber: 'WHSU5683966',
            containerSizeType: '40FT',
            partNumber: 'PART-C',
            itemDescription: 'Part C Description',
            unit: 'PCS',
            hsnCode: '8503',
            quantity: 1,
            unitPrice: 25,
            masterUnitPrice: 25,
            lineTotal: 25,
            dutyPercent: 7.5,
            swsPercent: 10,
            igstPercent: 18,
            priceDiverged: false,
          },
        ],
        invoice: { ...mockDetail.invoice, lineCount: 3, computedTotal: 225 },
      })
      .mockResolvedValueOnce({
        ...mockDetail,
        lines: [mockDetail.lines[1]!],
        invoice: { ...mockDetail.invoice, lineCount: 1, computedTotal: 100 },
      });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-700')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByTitle('View Details'));

    await waitFor(() => {
      expect(screen.getByText('WHLU5837201 (40FT)')).toBeInTheDocument();
    });

    // Add a new line item assigned to CONT-B and check existing lines keep their containerId
    fireEvent.click(screen.getByRole('button', { name: /Add Line Item/i }));
    const addDialog = await screen.findByRole('dialog', { name: /Add Line Item to Invoice INV-700/i });
    await waitFor(() => {
      expect(within(addDialog).getByText('PART-C')).toBeInTheDocument();
    });
    fireEvent.click(within(addDialog).getByRole('combobox', { name: /Container/i }));
    const optB = await screen.findByRole('option', { name: 'WHSU5683966 (40FT)' });
    fireEvent.click(optB);
    fireEvent.click(within(addDialog).getByRole('button', { name: 'Add Line Item' }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-700',
          lines: [
            expect.objectContaining({ itemId: 'ITM-1', containerId: 'CONT-A' }),
            expect.objectContaining({ itemId: 'ITM-2', containerId: 'CONT-B' }),
            expect.objectContaining({ itemId: 'ITM-3', containerId: 'CONT-B' }),
          ],
        }),
      );
    });

    // Remove line 3 and verify lines 1 & 2 keep their containerIds
    vi.mocked(invoiceWizardService.saveInvoice).mockClear();
    const removeBtns = screen.getAllByTitle('Remove line item');
    fireEvent.click(removeBtns[2]!);
    const removeDialog = await screen.findByRole('dialog', { name: /Remove Line Item/i });
    fireEvent.click(within(removeDialog).getByRole('button', { name: 'Remove Line Item' }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-700',
          lines: [
            expect.objectContaining({ itemId: 'ITM-1', containerId: 'CONT-A' }),
            expect.objectContaining({ itemId: 'ITM-2', containerId: 'CONT-B' }),
          ],
        }),
      );
    });
  });

  it('clears stale line containerId when switching target shipment and shows helper note when shipment has no containers', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-A',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-A',
        invoiceDate: '2026-11-10',
        goodsCategory: 'Auto Parts',
        invoiceValue: 100,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
        blAwbNumber: '',
        blAwbDate: '',
        vesselName: '',
        containerNumber: 'CONT-A-NUM',
        grossWeightKg: 0,
        etd: '',
        eta: '',
        status: 'docs-rcvd',
        dateOfDelivery: '',
        isFrozen: false,
        createdAt: '',
      },
      {
        id: 'SHP-B',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-B',
        invoiceDate: '2026-11-11',
        goodsCategory: 'Auto Parts',
        invoiceValue: 100,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
        blAwbNumber: '',
        blAwbDate: '',
        vesselName: '',
        containerNumber: '',
        grossWeightKg: 0,
        etd: '',
        eta: '',
        status: 'docs-rcvd',
        dateOfDelivery: '',
        isFrozen: false,
        createdAt: '',
      },
    ]);

    vi.mocked(shipmentService.listContainers).mockImplementation(async (shipmentId: string) => {
      if (shipmentId === 'SHP-A') {
        return [
          makeContainer({
            id: 'CONT-A',
            shipmentId: 'SHP-A',
            containerNumber: 'CONT-A-NUM',
            containerSizeType: '40FT',
          }),
        ];
      }
      return [];
    });

    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-001',
          partNumber: '53297471',
          itemDescription: 'Steel Coil',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 100,
          hsnCode: '85371000',
          supplierId: 'SUP-1',
          supplierName: 'Acme Corp',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '7.5',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 1,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 1,
          photoPath: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      invoice: {
        id: 'INV-SAVED',
        shipmentId: 'SHP-B',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-B',
        invoiceDate: '2026-11-11',
        currency: 'USD',
        shipmentInvoiceValue: 100,
        computedTotal: 100,
        lineCount: 1,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [],
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoiceWizardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(shipmentService.listContainers).toHaveBeenCalledWith('SHP-A');
    });

    // Go to Step 2 and add a line assigned to CONT-A
    fireEvent.click(screen.getByRole('button', { name: /Continue to Line Items/i }));
    fireEvent.click(screen.getByRole('button', { name: /Add Line/i }));

    fireEvent.click(screen.getByRole('combobox', { name: /Container for line 1/i }));
    fireEvent.click(await screen.findByRole('option', { name: 'CONT-A-NUM (40FT)' }));
    expect(screen.getByRole('combobox', { name: /Container for line 1/i })).toHaveTextContent(
      'CONT-A-NUM (40FT)',
    );

    // Return to Step 1 and switch to SHP-B (which has no containers)
    fireEvent.click(screen.getByRole('button', { name: /1\. Shipment & Precision/i }));
    fireEvent.click(screen.getByRole('combobox', { name: /Target Shipment/i }));
    fireEvent.click(await screen.findByRole('option', { name: /INV-B/i }));

    await waitFor(() => {
      expect(shipmentService.listContainers).toHaveBeenCalledWith('SHP-B');
    });

    fireEvent.click(screen.getByRole('button', { name: /Continue to Line Items/i }));

    // Stale containerId was cleared to Unassigned and empty-container helper note is visible
    expect(screen.getByRole('combobox', { name: /Container for line 1/i })).toHaveTextContent('Unassigned');
    expect(
      screen.getByText(/No containers registered for this shipment yet/i),
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Review & Save/i }));
    fireEvent.click(await screen.findByRole('button', { name: /Finalize Invoice/i }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-B',
          lines: [
            expect.objectContaining({
              itemId: 'ITM-001',
              containerId: '',
            }),
          ],
        }),
      );
    });
  });

  it('renders readable fallback label for unmatched containerId in InvoiceWizardPage and InvoicesPage', async () => {
    const mockDetail = {
      invoice: {
        id: 'INV-UNK',
        shipmentId: 'SHP-UNK',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-ACME-UNK',
        invoiceDate: '2026-11-12',
        currency: 'USD',
        shipmentInvoiceValue: 100,
        computedTotal: 100,
        lineCount: 1,
        status: 'Draft',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-UNK',
          invoiceId: 'INV-UNK',
          itemId: 'ITM-1',
          containerId: 'CONT-MISSING',
          containerNumber: '',
          containerSizeType: '',
          partNumber: 'PART-UNK',
          itemDescription: 'Unknown Container Item',
          unit: 'PCS',
          hsnCode: '8501',
          quantity: 1,
          unitPrice: 100,
          masterUnitPrice: 100,
          lineTotal: 100,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    };

    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([]);
    vi.mocked(invoiceService.list).mockResolvedValue([mockDetail.invoice]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue(mockDetail);
    vi.mocked(shipmentService.listContainers).mockResolvedValue([
      makeContainer({
        id: 'CONT-REAL',
        shipmentId: 'SHP-UNK',
        containerNumber: 'REAL1234567',
        containerSizeType: '40FT',
      }),
    ]);

    // 1. InvoiceWizardPage editing ?id=INV-UNK preserves and labels unknown containerId
    const wizardRender = render(
      <MemoryRouter initialEntries={['/invoice-wizard?id=INV-UNK']}>
        <AuthProvider>
          <InvoiceWizardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: /Container for line 1 \(PART-UNK\)/i })).toHaveTextContent(
        'Unknown container (CONT-MISSING)',
      );
    });

    wizardRender.unmount();

    // 2. InvoicesPage ContainerSelectField labels unknown containerId
    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-UNK')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByTitle('View Details'));
    const editLineBtn = await screen.findByTitle('Edit line item');
    fireEvent.click(editLineBtn);

    const dialog = await screen.findByRole('dialog', { name: /Edit Line Item: PART-UNK/i });
    expect(within(dialog).getByRole('combobox', { name: /Container/i })).toHaveTextContent(
      'Unknown container (CONT-MISSING)',
    );
  });

  it('auto-defaults single-container shipments in InvoiceWizardPage and assigns all or unassigned lines in one shot', async () => {
    const mockDetail = {
      invoice: {
        id: 'INV-BULK-1',
        shipmentId: 'SHP-SINGLE',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-SINGLE-1',
        invoiceDate: '2026-12-05',
        currency: 'USD',
        shipmentInvoiceValue: 200,
        computedTotal: 200,
        lineCount: 2,
        status: 'Draft',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-B1',
          invoiceId: 'INV-BULK-1',
          itemId: 'ITM-1',
          containerId: '',
          containerNumber: '',
          containerSizeType: '',
          partNumber: 'PART-1',
          itemDescription: 'Part 1',
          unit: 'PCS',
          hsnCode: '8501',
          quantity: 1,
          unitPrice: 100,
          masterUnitPrice: 100,
          lineTotal: 100,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
        {
          id: 'IL-B2',
          invoiceId: 'INV-BULK-1',
          itemId: 'ITM-2',
          containerId: '',
          containerNumber: '',
          containerSizeType: '',
          partNumber: 'PART-2',
          itemDescription: 'Part 2',
          unit: 'PCS',
          hsnCode: '8502',
          quantity: 1,
          unitPrice: 100,
          masterUnitPrice: 100,
          lineTotal: 100,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    };

    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([]);
    vi.mocked(invoiceService.list).mockResolvedValue([mockDetail.invoice]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue(mockDetail);
    vi.mocked(shipmentService.listContainers).mockResolvedValue([
      makeContainer({
        id: 'CONT-SINGLE',
        shipmentId: 'SHP-SINGLE',
        containerNumber: 'MSCU1234567',
        containerSizeType: '40FT',
      }),
    ]);

    render(
      <MemoryRouter initialEntries={['/invoice-wizard?id=INV-BULK-1']}>
        <AuthProvider>
          <InvoiceWizardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: /Default Container/i })).toHaveTextContent(
        'MSCU1234567 (40FT)',
      );
    });

    const assignAllBtn = screen.getByRole('button', { name: /Assign to All \(2\)/i });
    fireEvent.click(assignAllBtn);

    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: /Container for line 1/i })).toHaveTextContent(
        'MSCU1234567 (40FT)',
      );
      expect(screen.getByRole('combobox', { name: /Container for line 2/i })).toHaveTextContent(
        'MSCU1234567 (40FT)',
      );
    });
  });

  it('supports single-shot Assign All Lines inside InvoicesPage detail dialog', async () => {
    const mockDetail = {
      invoice: {
        id: 'INV-LIST-BULK',
        shipmentId: 'SHP-LIST-BULK',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-LB-1',
        invoiceDate: '2026-12-05',
        currency: 'USD',
        shipmentInvoiceValue: 200,
        computedTotal: 200,
        lineCount: 2,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-LB1',
          invoiceId: 'INV-LIST-BULK',
          itemId: 'ITM-1',
          containerId: '',
          containerNumber: '',
          containerSizeType: '',
          partNumber: 'PART-A',
          itemDescription: 'Part A',
          unit: 'PCS',
          hsnCode: '8501',
          quantity: 2,
          unitPrice: 50,
          masterUnitPrice: 50,
          lineTotal: 100,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
        {
          id: 'IL-LB2',
          invoiceId: 'INV-LIST-BULK',
          itemId: 'ITM-2',
          containerId: '',
          containerNumber: '',
          containerSizeType: '',
          partNumber: 'PART-B',
          itemDescription: 'Part B',
          unit: 'PCS',
          hsnCode: '8502',
          quantity: 2,
          unitPrice: 50,
          masterUnitPrice: 50,
          lineTotal: 100,
          dutyPercent: 5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    };

    vi.mocked(invoiceService.list).mockResolvedValue([mockDetail.invoice]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue(mockDetail);
    vi.mocked(shipmentService.listContainers).mockResolvedValue([
      makeContainer({
        id: 'CONT-SINGLE-L',
        shipmentId: 'SHP-LIST-BULK',
        containerNumber: 'WHLU5837201',
        containerSizeType: '40FT',
      }),
    ]);
    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      ...mockDetail,
      lines: mockDetail.lines.map((l) => ({
        ...l,
        containerId: 'CONT-SINGLE-L',
        containerNumber: 'WHLU5837201',
        containerSizeType: '40FT',
      })),
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-LIST-BULK')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByTitle('View Details'));

    const assignBtn = await screen.findByRole('button', { name: /Assign All Lines/i });
    fireEvent.click(assignBtn);

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-LIST-BULK',
          shipmentId: 'SHP-LIST-BULK',
          finalize: true,
          lines: [
            expect.objectContaining({ itemId: 'ITM-1', containerId: 'CONT-SINGLE-L' }),
            expect.objectContaining({ itemId: 'ITM-2', containerId: 'CONT-SINGLE-L' }),
          ],
        }),
      );
    });
  });

  it('reports unsaved Invoice Wizard state when adding lines via buttons and clears on New Invoice', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-DIRTY-1',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-D1',
        invoiceDate: '2026-11-11',
        goodsCategory: 'Electronics',
        invoiceValue: 100,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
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
    ]);
    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-D1',
          supplierId: 'SUP-1',
          supplierName: 'Acme Corp',
          partNumber: 'PART-D1',
          itemDescription: 'Dirty Item',
          unit: 'PCS',
          hsnCode: '8501',
          unitPrice: 100,
          currency: 'USD',
          bcd: '5',
          sws: '10',
          igst: '18',
          status: 'active',
        } as any,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(invoiceService.list).mockResolvedValue([]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue({
      invoice: {
        id: 'INV-EDIT-1',
        shipmentId: 'SHP-DIRTY-1',
        supplierId: 'SUP-1',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-D1',
        invoiceDate: '2026-11-11',
        currency: 'USD',
        shipmentInvoiceValue: 100,
        computedTotal: 0,
        lineCount: 0,
        status: 'Draft',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [],
    });
    vi.mocked(shipmentService.listContainers).mockResolvedValue([]);

    function DirtyReadout() {
      const ctx = useOptionalUnsavedChanges();
      return <div data-testid="dirty-flag">{ctx?.hasUnsavedChanges ? 'dirty' : 'clean'}</div>;
    }

    render(
      <MemoryRouter initialEntries={['/invoice-wizard?invoiceId=INV-EDIT-1']}>
        <AuthProvider>
          <UnsavedChangesProvider>
            <DirtyReadout />
            <InvoiceWizardPage />
          </UnsavedChangesProvider>
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Add Line/i })).toBeInTheDocument();
    });
    expect(screen.getByTestId('dirty-flag')).toHaveTextContent('clean');

    fireEvent.click(screen.getByRole('button', { name: /Add Line/i }));

    await waitFor(() => {
      expect(screen.getByTestId('dirty-flag')).toHaveTextContent('dirty');
    });

    fireEvent.click(screen.getByRole('button', { name: /New Invoice/i }));
    await waitFor(() => {
      expect(screen.getByTestId('dirty-flag')).toHaveTextContent('clean');
    });
  });
});
