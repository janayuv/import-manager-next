import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { InvoicesPage } from '@/pages/InvoicesPage';
import { InvoiceWizardPage } from '@/pages/InvoiceWizardPage';
import { ShipmentsPage } from '@/pages/ShipmentsPage';
import { itemService, optionsService, supplierService } from '@/services/master-service';
import { securityService } from '@/services/security-service';
import {
  invoiceService,
  invoiceWizardService,
  shipmentService,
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

vi.mock('@/services/shipment-invoice-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/shipment-invoice-service')>();
  return {
    ...actual,
    shipmentService: {
      list: vi.fn(),
      getDetail: vi.fn(),
      checkDuplicate: vi.fn(),
      create: vi.fn(),
      update: vi.fn(),
      freeze: vi.fn(),
      freezeWithConfirmation: vi.fn(),
      unfreeze: vi.fn(),
      resetDelivery: vi.fn(),
      delete: vi.fn(),
      checkReadyForDelivery: vi.fn(),
      downloadTemplateCsv: vi.fn(),
      importCsv: vi.fn(),
      listContainers: vi.fn().mockResolvedValue([]),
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
  };
});

describe('Stage 5 Shipments & Invoice Wizard UI', () => {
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
    vi.mocked(supplierService.list).mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 });
    vi.mocked(shipmentService.checkDuplicate).mockResolvedValue(null);
  });

  it('renders shipments table and triggers 7-day ready-dly sweep', async () => {
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SHP-001',
          supplierId: 'Sup-001',
          supplierName: 'Acme Corp',
          invoiceNumber: 'CI-500',
          invoiceDate: '2026-11-01',
          goodsCategory: 'Electronics',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'CIF',
          shipmentMode: 'Sea',
          shipmentType: 'FCL',
          blAwbNumber: 'BL-1',
          blAwbDate: '2026-11-02',
          vesselName: 'Horizon',
          containerNumber: 'CONT1',
          grossWeightKg: 500,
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
      pageSize: 10,
    });
    vi.mocked(shipmentService.checkReadyForDelivery).mockResolvedValue(1);

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('CI-500')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /New Shipment/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Create Shipment' })).toBeInTheDocument();
    });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    // Verify dropdown lists for Currency, Incoterm, Category, Mode, and Type are rendered as comboboxes
    expect(screen.getByRole('combobox', { name: 'Currency' })).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Incoterm' })).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Goods Category' })).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Shipment Mode' })).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'Shipment Type' })).toBeInTheDocument();

    const manageButtons = screen.getAllByRole('button', { name: /^Manage$/i });
    expect(manageButtons.length).toBe(5);
    fireEvent.click(manageButtons[0]!);
    await waitFor(() => {
      expect(screen.getByText('Manage Currencies')).toBeInTheDocument();
      expect(screen.getByPlaceholderText('e.g. USD')).toBeInTheDocument();
      expect(screen.getByPlaceholderText('e.g. US Dollar')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Cancel/i }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Create Shipment' })).not.toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Check Ready-Dly/i }));
    await waitFor(() => {
      expect(shipmentService.checkReadyForDelivery).toHaveBeenCalled();
    });
  });

  it('blocks creating a shipment with duplicate supplier and invoiceNumber', async () => {
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SHP-011',
          supplierId: 'Sup-001',
          supplierName: 'CNF Co LTD',
          invoiceNumber: 'CNF-2608-06',
          invoiceDate: '2026-08-25',
          goodsCategory: 'Electronics',
          invoiceValue: 57819456,
          invoiceCurrency: 'KRW',
          incoterm: 'EXW',
          shipmentMode: 'Sea',
          shipmentType: 'FCL',
          blAwbNumber: '',
          blAwbDate: '',
          vesselName: '',
          containerNumber: '',
          grossWeightKg: 0,
          etd: '',
          eta: '',
          status: 'ready-dly',
          dateOfDelivery: '',
          isFrozen: false,
          createdAt: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [
        {
          id: 'Sup-001',
          supplierName: 'CNF Co LTD',
          shortName: 'CNF',
          country: 'South Korea',
          email: '',
          phone: '',
          beneficiaryName: '',
          bankName: '',
          branch: '',
          bankAddress: '',
          accountNo: '',
          swiftCode: '',
          iban: '',
          isActive: true,
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('CNF-2608-06')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /New Shipment/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Create Shipment' })).toBeInTheDocument();
    });

    // Fill in the exact duplicate invoice number for the same supplier
    fireEvent.change(screen.getByLabelText(/Invoice Number \*/i), {
      target: { value: 'cnf-2608-06' },
    });
    fireEvent.change(screen.getByLabelText(/Invoice Value \*/i), {
      target: { value: '57819456' },
    });

    fireEvent.click(screen.getByRole('button', { name: 'Create Shipment' }));

    // Verify shipmentService.create was NOT called due to duplicate detection
    await waitFor(() => {
      expect(shipmentService.create).not.toHaveBeenCalled();
    });
  });

  it('detects duplicate invoice number live while typing in Create Shipment and clears when changed', async () => {
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [],
      totalCount: 0,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [
        {
          id: 'Sup-001',
          supplierName: 'CNF Co LTD',
          shortName: 'CNF',
          country: 'South Korea',
          email: '',
          phone: '',
          beneficiaryName: '',
          bankName: '',
          branch: '',
          bankAddress: '',
          accountNo: '',
          swiftCode: '',
          iban: '',
          isActive: true,
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(shipmentService.checkDuplicate).mockImplementation(async (supplierId, invoiceNumber) => {
      if (supplierId === 'Sup-001' && invoiceNumber.trim().toUpperCase() === 'INV-EXIST-99') {
        return {
          id: 'SHP-099',
          supplierId: 'Sup-001',
          supplierName: 'CNF Co LTD',
          invoiceNumber: 'INV-EXIST-99',
          invoiceDate: '2026-09-10',
          goodsCategory: 'Electronics',
          invoiceValue: 12000,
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
        };
      }
      return null;
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /New Shipment/i })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /New Shipment/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Create Shipment' })).toBeInTheDocument();
    });

    const invoiceInput = screen.getByLabelText(/Invoice Number \*/i);
    fireEvent.change(invoiceInput, { target: { value: 'inv-exist-99' } });

    await waitFor(() => {
      expect(shipmentService.checkDuplicate).toHaveBeenCalledWith('Sup-001', 'inv-exist-99', '');
      expect(screen.getByRole('alert')).toHaveTextContent(
        /Duplicate invoice: INV-EXIST-99 already exists for CNF Co LTD \(SHP-099, 2026-09-10\)/i,
      );
      expect(invoiceInput).toHaveAttribute('aria-invalid', 'true');
    });

    // Changing to a unique invoice number clears the duplicate alert
    fireEvent.change(invoiceInput, { target: { value: 'INV-UNIQUE-100' } });

    await waitFor(() => {
      expect(shipmentService.checkDuplicate).toHaveBeenCalledWith('Sup-001', 'INV-UNIQUE-100', '');
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
      expect(invoiceInput).toHaveAttribute('aria-invalid', 'false');
    });
  });

  it('adds multiple containers with sizes in Create Shipment and derives containerNumber', async () => {
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [],
      totalCount: 0,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [
        {
          id: 'Sup-001',
          supplierName: 'CNF Co LTD',
          shortName: 'CNF',
          country: 'South Korea',
          email: '',
          phone: '',
          beneficiaryName: '',
          bankName: '',
          branch: '',
          bankAddress: '',
          accountNo: '',
          swiftCode: '',
          iban: '',
          isActive: true,
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(shipmentService.create).mockResolvedValue({
      id: 'SHP-101',
      supplierId: 'Sup-001',
      supplierName: 'CNF Co LTD',
      invoiceNumber: 'INV-MULTI-01',
      invoiceDate: '2026-11-01',
      goodsCategory: 'General',
      invoiceValue: 15000,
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
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /New Shipment/i })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /New Shipment/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Create Shipment' })).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText(/Invoice Number \*/i), {
      target: { value: 'INV-MULTI-01' },
    });
    fireEvent.change(screen.getByLabelText(/Invoice Value \*/i), {
      target: { value: '15000' },
    });

    const addContainerBtn = screen.getByRole('button', { name: /\+ Add Container/i });
    fireEvent.click(addContainerBtn);
    fireEvent.click(addContainerBtn);

    fireEvent.change(screen.getByLabelText('Container Number 1'), {
      target: { value: 'WHLU5837201' },
    });
    fireEvent.change(screen.getByLabelText('Container Number 2'), {
      target: { value: 'WHSU5683966' },
    });

    // Change second container size from default 40FT to 20FT
    fireEvent.click(screen.getByRole('combobox', { name: 'Container Size 2' }));
    const option20ft = await screen.findByRole('option', { name: '20FT' });
    fireEvent.click(option20ft);

    fireEvent.click(screen.getByRole('button', { name: 'Create Shipment' }));

    await waitFor(() => {
      expect(shipmentService.create).toHaveBeenCalledWith(
        expect.objectContaining({
          containerNumber: 'WHLU5837201, WHSU5683966',
          syncContainers: true,
          containers: [
            expect.objectContaining({
              containerNumber: 'WHLU5837201',
              containerSizeType: '40FT',
            }),
            expect.objectContaining({
              containerNumber: 'WHSU5683966',
              containerSizeType: '20FT',
            }),
          ],
        }),
      );
    });
  });

  it('loads existing containers on Edit, confirms before removing a stuffed container, and submits syncContainers: true', async () => {
    const mockShipment = {
      id: 'SHP-201',
      supplierId: 'Sup-001',
      supplierName: 'CNF Co LTD',
      invoiceNumber: 'INV-EDIT-01',
      invoiceDate: '2026-11-01',
      goodsCategory: 'General',
      invoiceValue: 22000,
      invoiceCurrency: 'USD',
      incoterm: 'CIF',
      shipmentMode: 'Sea',
      shipmentType: 'FCL',
      blAwbNumber: '',
      blAwbDate: '',
      vesselName: '',
      containerNumber: 'CONT-A, CONT-B',
      grossWeightKg: 0,
      etd: '',
      eta: '',
      status: 'in-transit',
      dateOfDelivery: '',
      isFrozen: false,
      createdAt: '',
    };

    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [mockShipment],
      totalCount: 1,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [
        {
          id: 'Sup-001',
          supplierName: 'CNF Co LTD',
          shortName: 'CNF',
          country: 'South Korea',
          email: '',
          phone: '',
          beneficiaryName: '',
          bankName: '',
          branch: '',
          bankAddress: '',
          accountNo: '',
          swiftCode: '',
          iban: '',
          isActive: true,
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(shipmentService.getDetail).mockResolvedValue({
      shipment: mockShipment,
      invoices: [],
      boes: [],
      expenses: [],
      containers: [
        {
          id: 'C-1',
          shipmentId: 'SHP-201',
          containerNumber: 'CONT-A',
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
          items: [
            {
              itemId: 'ITM-1',
              partNumber: '53297471',
              itemDescription: 'Steel Coil',
              unit: 'KG',
              quantity: 3456,
              invoiceId: 'INV-1',
              invoiceStatus: 'Finalized',
            },
          ],
          createdAt: '',
          updatedAt: '',
        },
        {
          id: 'C-2',
          shipmentId: 'SHP-201',
          containerNumber: 'CONT-B',
          containerSizeType: '20FT',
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
        },
      ],
    });
    vi.mocked(shipmentService.update).mockResolvedValue({
      ...mockShipment,
      containerNumber: 'CONT-B',
    });

    const confirmSpy = vi.spyOn(window, 'confirm');

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Edit SHP-201' })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Edit SHP-201' }));

    await waitFor(() => {
      expect(shipmentService.getDetail).toHaveBeenCalledWith('SHP-201');
      expect(screen.getByLabelText('Container Number 1')).toHaveValue('CONT-A');
      expect(screen.getByLabelText('Container Number 2')).toHaveValue('CONT-B');
      expect(screen.getByText(/1 stuffed item/i)).toBeInTheDocument();
    });

    // Cancel first removal confirmation on stuffed container
    confirmSpy.mockReturnValueOnce(false);
    fireEvent.click(screen.getByRole('button', { name: 'Remove container 1' }));
    expect(confirmSpy).toHaveBeenCalledTimes(1);
    expect(screen.getByLabelText('Container Number 1')).toHaveValue('CONT-A');

    // Confirm second removal on stuffed container
    confirmSpy.mockReturnValueOnce(true);
    fireEvent.click(screen.getByRole('button', { name: 'Remove container 1' }));
    expect(confirmSpy).toHaveBeenCalledTimes(2);

    await waitFor(() => {
      expect(screen.getByLabelText('Container Number 1')).toHaveValue('CONT-B');
      expect(screen.queryByLabelText('Container Number 2')).not.toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Save Shipment' }));

    await waitFor(() => {
      expect(shipmentService.update).toHaveBeenCalledWith(
        'SHP-201',
        expect.objectContaining({
          syncContainers: true,
          containerNumber: 'CONT-B',
          containers: [
            expect.objectContaining({
              id: 'C-2',
              containerNumber: 'CONT-B',
              containerSizeType: '20FT',
            }),
          ],
        }),
      );
    });

    confirmSpy.mockRestore();
  });

  it('disables container controls and Save Shipment while containersLoading, and clears fallback rows when getDetail returns empty containers', async () => {
    const mockShipment = {
      id: 'SHP-202',
      supplierId: 'Sup-001',
      supplierName: 'CNF Co LTD',
      invoiceNumber: 'INV-EDIT-02',
      invoiceDate: '2026-11-02',
      goodsCategory: 'General',
      invoiceValue: 15000,
      invoiceCurrency: 'USD',
      incoterm: 'CIF',
      shipmentMode: 'Sea',
      shipmentType: 'FCL',
      blAwbNumber: '',
      blAwbDate: '',
      vesselName: '',
      containerNumber: 'STALE-CONT-1',
      grossWeightKg: 0,
      etd: '',
      eta: '',
      status: 'in-transit',
      dateOfDelivery: '',
      isFrozen: false,
      createdAt: '',
    };

    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [mockShipment],
      totalCount: 1,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [
        {
          id: 'Sup-001',
          supplierName: 'CNF Co LTD',
          shortName: 'CNF',
          country: 'South Korea',
          email: '',
          phone: '',
          beneficiaryName: '',
          bankName: '',
          branch: '',
          bankAddress: '',
          accountNo: '',
          swiftCode: '',
          iban: '',
          isActive: true,
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    let resolveDetail!: (val: Awaited<ReturnType<typeof shipmentService.getDetail>>) => void;
    vi.mocked(shipmentService.getDetail).mockReturnValue(
      new Promise((res) => {
        resolveDetail = res;
      }),
    );

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Edit SHP-202' })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Edit SHP-202' }));

    // While containersLoading is true, inputs, remove button, and Save Shipment must be disabled
    expect(screen.getByLabelText('Container Number 1')).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Remove container 1' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Save Shipment' })).toBeDisabled();

    // Resolve getDetail with empty containers -> fallback STALE-CONT-1 must be cleared
    resolveDetail({
      shipment: mockShipment,
      invoices: [],
      boes: [],
      expenses: [],
      containers: [],
    });

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save Shipment' })).not.toBeDisabled();
      expect(screen.queryByLabelText('Container Number 1')).not.toBeInTheDocument();
    });
  });

  it('renders stuffed items in Shipment Detail containers table', async () => {
    const mockShipment = {
      id: 'SHP-301',
      supplierId: 'Sup-001',
      supplierName: 'CNF Co LTD',
      invoiceNumber: 'INV-DET-01',
      invoiceDate: '2026-11-01',
      goodsCategory: 'General',
      invoiceValue: 22000,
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
      status: 'in-transit',
      dateOfDelivery: '',
      isFrozen: false,
      createdAt: '',
    };

    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [mockShipment],
      totalCount: 1,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(shipmentService.getDetail).mockResolvedValue({
      shipment: mockShipment,
      invoices: [],
      boes: [],
      expenses: [],
      containers: [
        {
          id: 'C-1',
          shipmentId: 'SHP-301',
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
          items: [
            {
              itemId: 'ITM-1',
              partNumber: '53297471',
              itemDescription: 'Steel Coil',
              unit: 'KG',
              quantity: 3456,
              invoiceId: 'INV-1',
              invoiceStatus: 'Finalized',
            },
          ],
          createdAt: '',
          updatedAt: '',
        },
        {
          id: 'C-2',
          shipmentId: 'SHP-301',
          containerNumber: 'WHSU5683966',
          containerSizeType: '20FT',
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
        },
      ],
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Inspect SHP-301' })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Inspect SHP-301' }));

    await waitFor(() => {
      expect(screen.getByText('Items Stuffed')).toBeInTheDocument();
      expect(screen.getByText('53297471 × 3456 KG')).toBeInTheDocument();
    });
  });

  it('walks through 3-step Invoice Wizard and disables Finalize when line sum mismatches', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-001',
        supplierId: 'Sup-001',
        supplierName: 'Acme Corp',
        invoiceNumber: 'CI-500',
        invoiceDate: '2026-11-01',
        goodsCategory: 'Electronics',
        invoiceValue: 200,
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
    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-001',
          partNumber: 'PN-1',
          itemDescription: 'Control Unit',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 100,
          hsnCode: '85371000',
          supplierId: 'Sup-001',
          isActive: true,
          countryOfOrigin: 'Germany',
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

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoiceWizardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Continue to Line Items/i })).not.toBeDisabled();
    });

    fireEvent.click(screen.getByRole('button', { name: /Continue to Line Items/i }));
    fireEvent.click(screen.getByRole('button', { name: /Add Line/i }));
    fireEvent.click(screen.getByRole('button', { name: /Review & Save/i }));

    await waitFor(() => {
      expect(screen.getByText(/Delta -100\.00 \(Draft Only\)/i)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Finalize Invoice/i })).toBeDisabled();
      expect(screen.getByRole('button', { name: /Save Draft/i })).not.toBeDisabled();
    });
  });

  it('filters Add Catalog Item in Invoice Wizard to shipment supplier by default and supports toggling', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-001',
        supplierId: 'SUP-001',
        supplierName: 'DY ELACEN CO LTD',
        invoiceNumber: 'INV-100',
        invoiceDate: '2026-11-01',
        goodsCategory: 'Gaskets',
        invoiceValue: 500,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
        blAwbNumber: '',
        blAwbDate: '',
        vesselName: '',
        containerNumber: '',
        grossWeightKg: 10,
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
          id: 'ITM-DY-1',
          partNumber: 'DY-557144',
          itemDescription: 'AIM Gasket ETC',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 10,
          hsnCode: '84849000',
          supplierId: 'SUP-001',
          supplierName: 'DY ELACEN CO LTD',
          isActive: true,
          countryOfOrigin: 'Vietnam',
          bcd: '10',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 0.1,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 0.1,
          photoPath: '',
        },
        {
          id: 'ITM-WEC-1',
          partNumber: 'WEC-548143',
          itemDescription: 'Acoustic Assy - AIR',
          unit: 'PCS',
          currency: 'KRW',
          unitPrice: 3576,
          hsnCode: '85182900',
          supplierId: 'SUP-002',
          supplierName: 'Wecosta Co Ltd',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '10',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 0.2,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 0.2,
          photoPath: '',
        },
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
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
    });

    fireEvent.click(screen.getByRole('button', { name: /Continue to Line Items/i }));

    // In Step 2, "Supplier items only" switch should be rendered and checked by default
    const supplierOnlySwitch = screen.getByRole('switch', { name: /Supplier items only/i });
    expect(supplierOnlySwitch).toBeChecked();

    // Default selected item in the dropdown should be the DY ELACEN item, not Wecosta
    expect(screen.getByText(/DY-557144/i)).toBeInTheDocument();
    expect(screen.queryByText(/WEC-548143/i)).not.toBeInTheDocument();

    // Toggle off "Supplier items only" to show all items
    fireEvent.click(supplierOnlySwitch);
    expect(supplierOnlySwitch).not.toBeChecked();

    // Toggle back on to re-filter
    fireEvent.click(supplierOnlySwitch);
    expect(supplierOnlySwitch).toBeChecked();
    expect(screen.queryByText(/WEC-548143/i)).not.toBeInTheDocument();
  });

  it('allows searching and filtering catalog items by part number or description in Invoice Wizard', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-001',
        supplierId: 'SUP-001',
        supplierName: 'INZI Controls Co Limited',
        invoiceNumber: 'ICK-ICI261027NON',
        invoiceDate: '2026-11-01',
        goodsCategory: 'Electronics',
        invoiceValue: 29008.80,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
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
    ]);
    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-1',
          partNumber: '10101462',
          itemDescription: 'DUAL S/S(3PIN)_39220-38030',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 1.337,
          hsnCode: '84849000',
          supplierId: 'SUP-001',
          supplierName: 'INZI Controls Co Limited',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '7.5',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 0.1,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 0.1,
          photoPath: '',
        },
        {
          id: 'ITM-2',
          partNumber: '40189050',
          itemDescription: 'HOSE ASSY INTAKE',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 9.0,
          hsnCode: '40093100',
          supplierId: 'SUP-001',
          supplierName: 'INZI Controls Co Limited',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '10',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 0.5,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 0.5,
          photoPath: '',
        },
        {
          id: 'ITM-3',
          partNumber: '50490871',
          itemDescription: 'Gasket : TMM Housing(kappa MV)',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 0.46,
          hsnCode: '84841090',
          supplierId: 'SUP-001',
          supplierName: 'INZI Controls Co Limited',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '10',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 0.05,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 0.05,
          photoPath: '',
        },
      ],
      totalCount: 3,
      page: 1,
      pageSize: 500,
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
    });

    fireEvent.click(screen.getByRole('button', { name: /Continue to Line Items/i }));

    // Open combobox
    const comboboxTrigger = screen.getByRole('combobox', { name: /Add Catalog Item/i });
    expect(comboboxTrigger).toBeInTheDocument();
    fireEvent.click(comboboxTrigger);

    // Search input should appear
    const searchInput = screen.getByPlaceholderText(/Type part number, description, or HSN to search/i);
    expect(searchInput).toBeInTheDocument();

    // Type "HOSE" to search
    fireEvent.change(searchInput, { target: { value: 'HOSE' } });

    // 40189050 should be visible in the dropdown listbox, others filtered out
    const listbox = screen.getByRole('listbox');
    expect(within(listbox).getByText('40189050')).toBeInTheDocument();
    expect(within(listbox).queryByText('10101462')).not.toBeInTheDocument();
    expect(within(listbox).queryByText('50490871')).not.toBeInTheDocument();

    // Select the filtered item
    fireEvent.click(within(listbox).getByText('40189050'));

    // Selected item is now 40189050 in trigger
    expect(screen.getByText(/40189050/)).toBeInTheDocument();

    // Click Add Line and verify it was added to table
    fireEvent.click(screen.getByRole('button', { name: /Add Line/i }));
    expect(screen.getAllByText('40189050').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('HOSE ASSY INTAKE').length).toBeGreaterThanOrEqual(1);
  });

  it('supports direct quick add and clearing search in catalog item combobox', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-001',
        supplierId: 'SUP-001',
        supplierName: 'INZI Controls Co Limited',
        invoiceNumber: 'ICK-ICI261027NON',
        invoiceDate: '2026-11-01',
        goodsCategory: 'Electronics',
        invoiceValue: 29008.80,
        invoiceCurrency: 'USD',
        incoterm: 'CIF',
        shipmentMode: 'Sea',
        shipmentType: 'FCL',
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
    ]);
    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-1',
          partNumber: '10101462',
          itemDescription: 'DUAL S/S(3PIN)_39220-38030',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 1.337,
          hsnCode: '84849000',
          supplierId: 'SUP-001',
          supplierName: 'INZI Controls Co Limited',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '7.5',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 0.1,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 0.1,
          photoPath: '',
        },
        {
          id: 'ITM-2',
          partNumber: '50490871',
          itemDescription: 'Gasket : TMM Housing(kappa MV)',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 0.46,
          hsnCode: '84841090',
          supplierId: 'SUP-001',
          supplierName: 'INZI Controls Co Limited',
          isActive: true,
          countryOfOrigin: 'Korea',
          bcd: '10',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: '',
          endUse: '',
          netWeightKg: 0.05,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 0.05,
          photoPath: '',
        },
      ],
      totalCount: 2,
      page: 1,
      pageSize: 500,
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
    });

    fireEvent.click(screen.getByRole('button', { name: /Continue to Line Items/i }));

    // Open combobox
    fireEvent.click(screen.getByRole('combobox', { name: /Add Catalog Item/i }));

    const searchInput = screen.getByPlaceholderText(/Type part number, description, or HSN to search/i);
    fireEvent.change(searchInput, { target: { value: 'Gasket' } });

    // Click direct Add button on Gasket item
    const quickAddBtn = screen.getByRole('button', { name: /Add 50490871 directly to lines/i });
    fireEvent.click(quickAddBtn);

    // Verify Gasket line was added directly to the table
    expect(screen.getAllByText('50490871').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('Gasket : TMM Housing(kappa MV)').length).toBeGreaterThanOrEqual(1);
  });

  it('renders InvoicesPage with Edit Draft and Quick Finalize actions', async () => {
    vi.mocked(invoiceService.list).mockResolvedValue([
      {
        id: 'INV-002',
        shipmentId: 'SHP-002',
        supplierId: 'SUP-001',
        supplierName: 'DY ELACEN CO LTD - VIETNAM',
        invoiceNumber: 'DEVP/INZI260827-01',
        invoiceDate: '2026-08-27',
        currency: 'USD',
        shipmentInvoiceValue: 47379.40,
        computedTotal: 47379.40,
        lineCount: 6,
        status: 'Draft',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
    ]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue({
      invoice: {
        id: 'INV-002',
        shipmentId: 'SHP-002',
        supplierId: 'SUP-001',
        supplierName: 'DY ELACEN CO LTD - VIETNAM',
        invoiceNumber: 'DEVP/INZI260827-01',
        invoiceDate: '2026-08-27',
        currency: 'USD',
        shipmentInvoiceValue: 47379.40,
        computedTotal: 47379.40,
        lineCount: 1,
        status: 'Draft',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-1',
          invoiceId: 'INV-002',
          itemId: 'ITM-001',
          partNumber: 'PN-1',
          itemDescription: 'Control Unit',
          unit: 'PCS',
          hsnCode: '85371000',
          quantity: 473.794,
          unitPrice: 100,
          masterUnitPrice: 100,
          lineTotal: 47379.40,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    });
    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      invoice: {
        id: 'INV-002',
        shipmentId: 'SHP-002',
        supplierId: 'SUP-001',
        supplierName: 'DY ELACEN CO LTD - VIETNAM',
        invoiceNumber: 'DEVP/INZI260827-01',
        invoiceDate: '2026-08-27',
        currency: 'USD',
        shipmentInvoiceValue: 47379.40,
        computedTotal: 47379.40,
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
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-002')).toBeInTheDocument();
      expect(screen.getByText('Draft')).toBeInTheDocument();
    });

    // Check Edit Draft button exists with correct link
    const editLink = screen.getByTitle('Edit Draft in Wizard');
    expect(editLink).toBeInTheDocument();
    expect(editLink.closest('a')).toHaveAttribute('href', '/invoice-wizard?id=INV-002');

    // Check Quick Finalize button exists and triggers saveInvoice with finalize: true
    const finalizeBtn = screen.getByTitle('Finalize Invoice (Exact Cent Match)');
    expect(finalizeBtn).toBeInTheDocument();
    fireEvent.click(finalizeBtn);

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-002',
          finalize: true,
          shipmentId: 'SHP-002',
        }),
      );
    });
  });

  it('loads draft invoice into InvoiceWizardPage when ?id= query param is provided', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([]);
    vi.mocked(invoiceService.list).mockResolvedValue([]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue({
      invoice: {
        id: 'INV-002',
        shipmentId: 'SHP-002',
        supplierId: 'SUP-001',
        supplierName: 'DY ELACEN CO LTD - VIETNAM',
        invoiceNumber: 'DEVP/INZI260827-01',
        invoiceDate: '2026-08-27',
        currency: 'USD',
        shipmentInvoiceValue: 200,
        computedTotal: 200,
        lineCount: 1,
        status: 'Draft',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-1',
          invoiceId: 'INV-002',
          itemId: 'ITM-001',
          partNumber: 'PN-1',
          itemDescription: 'Control Unit',
          unit: 'PCS',
          hsnCode: '85371000',
          quantity: 2,
          unitPrice: 100,
          masterUnitPrice: 100,
          lineTotal: 200,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    });
    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      invoice: {
        id: 'INV-002',
        shipmentId: 'SHP-002',
        supplierId: 'SUP-001',
        supplierName: 'DY ELACEN CO LTD - VIETNAM',
        invoiceNumber: 'DEVP/INZI260827-01',
        invoiceDate: '2026-08-27',
        currency: 'USD',
        shipmentInvoiceValue: 200,
        computedTotal: 200,
        lineCount: 1,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [],
    });

    render(
      <MemoryRouter initialEntries={['/invoice-wizard?id=INV-002']}>
        <AuthProvider>
          <InvoiceWizardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    // Should load the draft and automatically jump to Step 2 (lines)
    await waitFor(() => {
      expect(screen.getByText(/Editing Draft: INV-002/i)).toBeInTheDocument();
      expect(screen.getByText('Control Unit')).toBeInTheDocument();
    });

    // Navigate to Step 3
    fireEvent.click(screen.getByRole('button', { name: /Review & Save/i }));

    await waitFor(() => {
      expect(screen.getByText(/Exact Cent Match/i)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Finalize Invoice/i })).not.toBeDisabled();
      expect(screen.getByRole('button', { name: /Update Draft/i })).not.toBeDisabled();
    });

    // Finalize invoice
    fireEvent.click(screen.getByRole('button', { name: /Finalize Invoice/i }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-002',
          finalize: true,
          shipmentId: 'SHP-002',
        }),
      );
    });
  });

  it('excludes shipments with finalized invoices from the Commercial Invoice Wizard active shipment list', async () => {
    vi.mocked(invoiceService.listActiveShipments).mockResolvedValue([
      {
        id: 'SHP-FINAL',
        supplierId: 'SUP-001',
        supplierName: 'DY ELACEN CO LTD - VIETNAM',
        invoiceNumber: 'DEVP/INZI260827-01',
        invoiceDate: '2026-08-27',
        goodsCategory: 'General',
        invoiceValue: 47379.4,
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
      {
        id: 'SHP-PENDING',
        supplierId: 'SUP-002',
        supplierName: 'Pending Supplier',
        invoiceNumber: 'INV-PENDING',
        invoiceDate: '2026-11-01',
        goodsCategory: 'General',
        invoiceValue: 1000,
        invoiceCurrency: 'USD',
        incoterm: 'FOB',
        shipmentMode: 'Air',
        shipmentType: 'LCL',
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

    vi.mocked(invoiceService.list).mockImplementation(async (_search, status) => {
      if (status === 'Draft') return [];
      return [
        {
          id: 'INV-FINAL',
          shipmentId: 'SHP-FINAL',
          supplierId: 'SUP-001',
          supplierName: 'DY ELACEN CO LTD - VIETNAM',
          invoiceNumber: 'DEVP/INZI260827-01',
          invoiceDate: '2026-08-27',
          currency: 'USD',
          shipmentInvoiceValue: 47379.4,
          computedTotal: 47379.4,
          lineCount: 6,
          status: 'Finalized',
          lineTotalDecimals: 2,
          invoiceTotalDecimals: 2,
          shipmentFrozen: false,
        },
      ];
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoiceWizardPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText(/INV-PENDING/i)).toBeInTheDocument();
      expect(screen.queryByText(/DEVP\/INZI260827-01/i)).not.toBeInTheDocument();
    });
  });

  it('allows inspecting invoice, editing a line item, and saving changes', async () => {
    const mockDetail = {
      invoice: {
        id: 'INV-100',
        shipmentId: 'SHP-100',
        supplierId: 'SUP-001',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-ACME-01',
        invoiceDate: '2026-11-01',
        currency: 'USD',
        shipmentInvoiceValue: 200.0,
        computedTotal: 200.0,
        lineCount: 2,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-1',
          invoiceId: 'INV-100',
          itemId: 'ITM-1',
          partNumber: 'PART-A',
          itemDescription: 'Part A Description',
          unit: 'PCS',
          hsnCode: '8501',
          quantity: 2,
          unitPrice: 50.0,
          masterUnitPrice: 50.0,
          lineTotal: 100.0,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
        {
          id: 'IL-2',
          invoiceId: 'INV-100',
          itemId: 'ITM-2',
          partNumber: 'PART-B',
          itemDescription: 'Part B Description',
          unit: 'PCS',
          hsnCode: '8502',
          quantity: 2,
          unitPrice: 50.0,
          masterUnitPrice: 50.0,
          lineTotal: 100.0,
          dutyPercent: 5.0,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    };

    vi.mocked(invoiceService.list).mockResolvedValue([mockDetail.invoice]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue(mockDetail);
    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      ...mockDetail,
      lines: [
        { ...mockDetail.lines[0]!, quantity: 3, lineTotal: 150.0 },
        mockDetail.lines[1]!,
      ],
      invoice: { ...mockDetail.invoice, computedTotal: 250.0, status: 'Draft' },
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-100')).toBeInTheDocument();
    });

    // Inspect the invoice to view line items
    fireEvent.click(screen.getByTitle('View Details'));

    await waitFor(() => {
      expect(screen.getByText('Part A Description')).toBeInTheDocument();
      expect(screen.getByText('Part B Description')).toBeInTheDocument();
    });

    // Click Edit on the first line item
    const editLineBtns = screen.getAllByTitle('Edit line item');
    expect(editLineBtns.length).toBe(2);
    fireEvent.click(editLineBtns[0]!);

    await waitFor(() => {
      expect(screen.getByText(/Edit Line Item: PART-A/i)).toBeInTheDocument();
    });

    // Change quantity to 3
    const qtyInput = screen.getByLabelText(/Quantity \*/i);
    fireEvent.change(qtyInput, { target: { value: '3' } });

    // Save changes
    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-100',
          shipmentId: 'SHP-100',
          lines: expect.arrayContaining([
            expect.objectContaining({ itemId: 'ITM-1', quantity: 3, unitPrice: 50.0 }),
          ]),
        }),
      );
    });
  });

  it('allows removing a line item with confirmation, and blocks removing the only line item', async () => {
    const mockDetailMulti = {
      invoice: {
        id: 'INV-200',
        shipmentId: 'SHP-200',
        supplierId: 'SUP-001',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-ACME-02',
        invoiceDate: '2026-11-02',
        currency: 'USD',
        shipmentInvoiceValue: 200.0,
        computedTotal: 200.0,
        lineCount: 2,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
      lines: [
        {
          id: 'IL-1',
          invoiceId: 'INV-200',
          itemId: 'ITM-1',
          partNumber: 'PART-A',
          itemDescription: 'Part A Description',
          unit: 'PCS',
          hsnCode: '8501',
          quantity: 2,
          unitPrice: 50.0,
          masterUnitPrice: 50.0,
          lineTotal: 100.0,
          dutyPercent: 7.5,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
        {
          id: 'IL-2',
          invoiceId: 'INV-200',
          itemId: 'ITM-2',
          partNumber: 'PART-B',
          itemDescription: 'Part B Description',
          unit: 'PCS',
          hsnCode: '8502',
          quantity: 2,
          unitPrice: 50.0,
          masterUnitPrice: 50.0,
          lineTotal: 100.0,
          dutyPercent: 5.0,
          swsPercent: 10,
          igstPercent: 18,
          priceDiverged: false,
        },
      ],
    };

    vi.mocked(invoiceService.list).mockResolvedValue([mockDetailMulti.invoice]);
    vi.mocked(invoiceService.getDetail).mockResolvedValue(mockDetailMulti);
    vi.mocked(invoiceWizardService.saveInvoice).mockResolvedValue({
      ...mockDetailMulti,
      lines: [mockDetailMulti.lines[0]!],
      invoice: { ...mockDetailMulti.invoice, lineCount: 1, computedTotal: 100.0, status: 'Draft' },
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-200')).toBeInTheDocument();
    });

    // Inspect
    fireEvent.click(screen.getByTitle('View Details'));

    await waitFor(() => {
      expect(screen.getByText('Part A Description')).toBeInTheDocument();
    });

    // Remove the second line item
    const removeLineBtns = screen.getAllByTitle('Remove line item');
    expect(removeLineBtns.length).toBe(2);
    fireEvent.click(removeLineBtns[1]!);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Remove Line Item' })).toBeInTheDocument();
      expect(screen.getByText(/Are you sure you want to remove line item/i)).toBeInTheDocument();
    });

    // Confirm removal
    fireEvent.click(screen.getByRole('button', { name: 'Remove Line Item' }));

    await waitFor(() => {
      expect(invoiceWizardService.saveInvoice).toHaveBeenCalledWith(
        expect.objectContaining({
          invoiceId: 'INV-200',
          lines: [expect.objectContaining({ itemId: 'ITM-1' })],
        }),
      );
    });
  });

  it('renders Edit Invoice in Wizard for Finalized invoices', async () => {
    vi.mocked(invoiceService.list).mockResolvedValue([
      {
        id: 'INV-300',
        shipmentId: 'SHP-300',
        supplierId: 'SUP-001',
        supplierName: 'Acme Corp',
        invoiceNumber: 'INV-300-FINAL',
        invoiceDate: '2026-11-03',
        currency: 'USD',
        shipmentInvoiceValue: 500.0,
        computedTotal: 500.0,
        lineCount: 3,
        status: 'Finalized',
        lineTotalDecimals: 2,
        invoiceTotalDecimals: 2,
        shipmentFrozen: false,
      },
    ]);

    render(
      <MemoryRouter>
        <AuthProvider>
          <InvoicesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('INV-300')).toBeInTheDocument();
      expect(screen.getByText('Finalized')).toBeInTheDocument();
    });

    // Verify Edit Invoice in Wizard action link exists for finalized invoice
    const editBtn = screen.getByTitle('Edit Invoice in Wizard');
    expect(editBtn).toBeInTheDocument();
    expect(editBtn.closest('a')).toHaveAttribute('href', '/invoice-wizard?id=INV-300');
  });

  it('catches CONFIRMATION_REQUIRED on ShipmentsPage Freeze, opens dialog listing missing expenses, and retries with freezeWithConfirmation(id, true, reason)', async () => {
    const sh = {
      id: 'SHP-001',
      supplierId: 'Sup-001',
      supplierName: 'Acme Corp',
      invoiceNumber: 'CI-500',
      invoiceDate: '2026-11-01',
      goodsCategory: 'Electronics',
      invoiceValue: 1000,
      invoiceCurrency: 'USD',
      incoterm: 'EXW',
      shipmentMode: 'Sea',
      shipmentType: 'LCL',
      blAwbNumber: 'BL-1',
      blAwbDate: '2026-11-02',
      vesselName: 'Horizon',
      containerNumber: '',
      grossWeightKg: 500,
      etd: '',
      eta: '',
      status: 'delivered',
      dateOfDelivery: '2026-11-10',
      isFrozen: false,
      createdAt: '',
    };
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [sh],
      totalCount: 1,
      page: 1,
      pageSize: 10,
    });
    const confirmError = Object.assign(new Error('confirmation required to freeze shipment SHP-001'), {
      cause: {
        code: 'CONFIRMATION_REQUIRED',
        message: 'confirmation required to freeze shipment SHP-001',
        shipmentId: 'SHP-001',
        missingRequiredExpenses: ['Warehouse Charges-LCL', 'Freight & Transport - Import SEA'],
        criteriaWarnings: [],
      },
    });
    vi.mocked(shipmentService.freezeWithConfirmation)
      .mockRejectedValueOnce(confirmError)
      .mockResolvedValueOnce({ ...sh, isFrozen: true });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    const freezeBtn = await screen.findByRole('button', { name: 'Freeze SHP-001' });
    fireEvent.click(freezeBtn);

    const dialog = await screen.findByRole('alertdialog');
    expect(shipmentService.freezeWithConfirmation).toHaveBeenCalledWith('SHP-001', false, '');
    expect(
      within(dialog).getByText(
        /SHP-001 \(LCL · EXW\) is missing required expenses: Warehouse Charges-LCL, Freight & Transport - Import SEA/i,
      ),
    ).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: /Cancel — record expenses/i })).toBeInTheDocument();

    fireEvent.change(within(dialog).getByLabelText(/Reason/i), {
      target: { value: 'Finance approved provisional lock' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: /Freeze anyway/i }));

    await waitFor(() => {
      expect(shipmentService.freezeWithConfirmation).toHaveBeenCalledWith(
        'SHP-001',
        true,
        'Finance approved provisional lock',
      );
    });
  });

  it('disables Quick Delivery when BOE is not finalized and allows Reset to In-Transit on wrongly delivered shipments', async () => {
    const inTransitNoBoe = {
      id: 'SHP-NOBOE',
      supplierId: 'Sup-001',
      supplierName: 'Acme Corp',
      invoiceNumber: 'CI-600',
      invoiceDate: '2026-11-01',
      goodsCategory: 'Electronics',
      invoiceValue: 1000,
      invoiceCurrency: 'USD',
      incoterm: 'CIF',
      shipmentMode: 'Sea',
      shipmentType: 'FCL',
      blAwbNumber: 'BL-600',
      blAwbDate: '2026-11-02',
      vesselName: 'Horizon',
      containerNumber: 'CONT-600',
      grossWeightKg: 500,
      etd: '',
      eta: '',
      status: 'in-transit',
      dateOfDelivery: '',
      isFrozen: false,
      isBoeFinalized: false,
      createdAt: '',
    };
    const wronglyDelivered = {
      ...inTransitNoBoe,
      id: 'SHP-WRONG',
      invoiceNumber: 'CI-601',
      status: 'delivered',
      dateOfDelivery: '2026-12-21',
    };
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [inTransitNoBoe, wronglyDelivered],
      totalCount: 2,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(shipmentService.resetDelivery).mockResolvedValue({
      ...wronglyDelivered,
      status: 'in-transit',
      dateOfDelivery: '',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ShipmentsPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    const disabledBtn = await screen.findByRole('button', { name: 'Record delivery for SHP-NOBOE' });
    expect(disabledBtn).toBeDisabled();

    const wrongBtn = screen.getByRole('button', { name: 'Record delivery for SHP-WRONG' });
    expect(wrongBtn).toBeEnabled();
    fireEvent.click(wrongBtn);

    expect(await screen.findByText(/BOE must be finalized before setting or updating the delivery date/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/Delivery Date/i)).toBeDisabled();
    expect(screen.getByRole('button', { name: /Mark as Delivered/i })).toBeDisabled();

    const resetBtn = screen.getByRole('button', { name: /Reset to In-Transit/i });
    expect(resetBtn).toBeEnabled();
    fireEvent.click(resetBtn);

    await waitFor(() => {
      expect(shipmentService.resetDelivery).toHaveBeenCalledWith('SHP-WRONG');
    });
  });
});
