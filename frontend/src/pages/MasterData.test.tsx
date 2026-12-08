import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { ItemMasterPage } from '@/pages/ItemMasterPage';
import { SuppliersPage } from '@/pages/SuppliersPage';
import { itemService, optionsService, supplierService } from '@/services/master-service';
import { securityService } from '@/services/security-service';
import { aiService } from '@/services/ai-service';

vi.mock('@/services/ai-service', () => ({
  aiService: {
    suggestHSN: vi.fn(),
    generateTechnicalWriteUp: vi.fn(),
  },
}));

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn().mockResolvedValue({ needsSetup: false, adminUsername: 'admin', recoveryMode: false }),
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

vi.mock('@/services/master-service', () => ({
  optionsService: {
    list: vi.fn().mockResolvedValue([{ value: 'Germany', label: 'Germany' }]),
    listAll: vi.fn().mockResolvedValue({
      units: [{ value: 'PCS', label: 'Pieces' }],
      currencies: [{ value: 'USD', label: 'USD' }],
      bcd_rates: [{ value: '7.5', label: '7.5%' }],
      sws_rates: [{ value: '10', label: '10%' }],
      igst_rates: [{ value: '18', label: '18%' }],
      categories: [],
      end_uses: [],
    }),
    upsert: vi.fn(),
    delete: vi.fn(),
  },
  supplierService: {
    list: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    delete: vi.fn(),
    checkDuplicate: vi.fn().mockResolvedValue(null),
    getHistory: vi.fn(),
    exportCsv: vi.fn(),
    downloadTemplateCsv: vi.fn(),
    importCsv: vi.fn(),
  },
  itemService: {
    list: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    delete: vi.fn(),
    checkPartNumber: vi.fn().mockResolvedValue(null),
    exportCsv: vi.fn(),
    downloadTemplateCsv: vi.fn(),
    importCsv: vi.fn(),
  },
}));

describe('Stage 4 Master Data UI', () => {
  beforeEach(() => {
    vi.clearAllMocks();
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
    vi.mocked(optionsService.list).mockResolvedValue([{ value: 'Germany', label: 'Germany' }]);
    vi.mocked(optionsService.listAll).mockResolvedValue({
      units: [{ value: 'PCS', label: 'Pieces' }],
      currencies: [
        { value: 'USD', label: 'US Dollar (USD)' },
        { value: 'KRW', label: 'Korean Won (KRW)' },
      ],
      countries: [{ value: 'Germany', label: 'Germany' }],
      bcd_rates: [{ value: '7.5', label: '7.5%' }],
      sws_rates: [{ value: '10', label: '10%' }],
      igst_rates: [{ value: '18', label: '18%' }],
      categories: [{ value: 'Electronics', label: 'Electronics' }],
      end_uses: [{ value: 'Industrial', label: 'Industrial' }],
      purchase_uoms: [{ value: 'PCS', label: 'Pieces' }],
    });
  });

  it('renders suppliers table and submits new supplier creation', async () => {
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [
        {
          id: 'Sup-001',
          supplierName: 'Bosch GmbH',
          shortName: 'BOSCH',
          country: 'Germany',
          email: 'de@bosch.example',
          phone: '+49-1234',
          beneficiaryName: '',
          bankName: '',
          branch: '',
          bankAddress: '',
          accountNo: '',
          iban: '',
          swiftCode: '',
          isActive: true,
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(supplierService.create).mockResolvedValue({
      id: 'Sup-002',
      supplierName: 'Kuka Robotics',
      shortName: 'KUKA',
      country: 'Germany',
      email: 'info@kuka.example',
      phone: '',
      beneficiaryName: '',
      bankName: '',
      branch: '',
      bankAddress: '',
      accountNo: '',
      iban: '',
      swiftCode: '',
      isActive: true,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <SuppliersPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('Bosch GmbH')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Add Supplier/i }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getByText('Add New Supplier')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Manage/i }));
    await waitFor(() => {
      expect(screen.getByRole('dialog')).toBeInTheDocument();
      expect(screen.getByText('Manage Countries')).toBeInTheDocument();
      expect(screen.getAllByPlaceholderText('e.g. India').length).toBeGreaterThan(0);
      expect(screen.queryByPlaceholderText('e.g. PCS')).not.toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText(/Supplier Name/i), { target: { value: 'Kuka Robotics' } });
    fireEvent.change(screen.getByLabelText(/Country/i), { target: { value: 'Germany' } });
    fireEvent.click(screen.getByRole('button', { name: /Create Supplier/i }));

    await waitFor(() => {
      expect(supplierService.create).toHaveBeenCalledWith(
        expect.objectContaining({ supplierName: 'Kuka Robotics', country: 'Germany' }),
      );
    });
  });

  it('renders item master table cleanly', async () => {
    vi.mocked(supplierService.list).mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 });
    vi.mocked(itemService.list).mockResolvedValue({
      items: [
        {
          id: 'ITM-001',
          partNumber: 'PN-900',
          itemDescription: 'Servo Drive',
          unit: 'PCS',
          currency: 'USD',
          unitPrice: 250,
          hsnCode: '85044090',
          supplierId: 'Sup-001',
          supplierName: 'Bosch GmbH',
          isActive: true,
          countryOfOrigin: 'Germany',
          bcd: '7.5',
          sws: '10',
          igst: '18',
          technicalWriteUp: '',
          category: 'Electronics',
          endUse: 'Industrial',
          netWeightKg: 2.5,
          purchaseUom: 'PCS',
          grossWeightPerUomKg: 2.8,
          photoPath: '',
        },
      ],
      totalCount: 1,
      page: 1,
      pageSize: 10,
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ItemMasterPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText('PN-900')).toBeInTheDocument();
      expect(screen.getByText('Servo Drive')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Add Item/i }));
    await waitFor(() => {
      expect(screen.getByText('Create Item Master Entry')).toBeInTheDocument();
    });
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /^Manage$/i }).length).toBe(9);
    expect(screen.getByRole('combobox', { name: /Currency/i })).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: /Unit/i })).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Cancel/i }));
    await waitFor(() => {
      expect(screen.queryByText('Create Item Master Entry')).not.toBeInTheDocument();
    });
  });

  it('renders Unit dropdown with options and allows managing units', async () => {
    vi.mocked(supplierService.list).mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 500 });
    vi.mocked(itemService.list).mockResolvedValue({ items: [], totalCount: 0, page: 1, pageSize: 10 });
    vi.mocked(itemService.create).mockResolvedValue({
      id: 'ITM-002',
      partNumber: 'PN-NEW',
      itemDescription: 'Test Part',
      unit: 'PCS',
      currency: 'USD',
      unitPrice: 10,
      hsnCode: '',
      supplierId: '',
      supplierName: '',
      isActive: true,
      countryOfOrigin: '',
      bcd: '',
      sws: '',
      igst: '',
      technicalWriteUp: '',
      category: '',
      endUse: '',
      netWeightKg: 0,
      purchaseUom: '',
      grossWeightPerUomKg: 0,
      photoPath: '',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ItemMasterPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Add Item/i })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: /Add Item/i }));
    await waitFor(() => {
      expect(screen.getByText('Create Item Master Entry')).toBeInTheDocument();
    });

    const unitCombobox = screen.getByRole('combobox', { name: /Unit/i });
    expect(unitCombobox).toBeInTheDocument();
    expect(unitCombobox).toHaveTextContent('PCS');

    // Test clicking manage units button
    const manageButtons = screen.getAllByRole('button', { name: /^Manage$/i });
    // First manage button in form is Unit
    fireEvent.click(manageButtons[0]!);
    await waitFor(() => {
      expect(screen.getByRole('dialog')).toBeInTheDocument();
      expect(screen.getByText('Manage Units')).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
  });

  it('suggests HSN codes via AI and applies selected HSN to Item Master form', async () => {
    vi.mocked(supplierService.list).mockResolvedValue({
      items: [],
      totalCount: 0,
      page: 1,
      pageSize: 500,
    });
    vi.mocked(itemService.list).mockResolvedValue({
      items: [],
      totalCount: 0,
      page: 1,
      pageSize: 10,
    });
    vi.mocked(aiService.suggestHSN).mockResolvedValue({
      candidates: [
        {
          hsnCode: '85423100',
          description: 'Electronic integrated circuits: Processors and controllers',
          rationale: '32-bit MCU IC',
        },
      ],
      suggestedCategory: 'Electronics',
      suggestedEndUse: 'Industrial Control',
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
      cached: false,
      notes: 'Verify against CBIC Customs Tariff.',
    });

    render(
      <MemoryRouter>
        <AuthProvider>
          <ItemMasterPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Add Item/i })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole('button', { name: /Add Item/i }));
    await waitFor(() => {
      expect(screen.getByLabelText(/Item Description/i)).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText(/Item Description/i), {
      target: { value: 'Industrial 32-bit MCU microcontroller' },
    });
    fireEvent.click(screen.getByRole('button', { name: /AI Suggest/i }));

    await waitFor(() => {
      expect(aiService.suggestHSN).toHaveBeenCalledWith(
        'Industrial 32-bit MCU microcontroller',
        '',
        '',
        ['Electronics'],
      );
    });
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Use 85423100/i })).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Use 85423100/i }));
    expect(screen.getByLabelText(/HSN Code/i)).toHaveValue('85423100');

    fireEvent.click(screen.getByRole('button', { name: /\+ Category: Electronics/i }));
    expect(screen.getByLabelText(/^Category$/i)).toHaveValue('Electronics');

    vi.mocked(aiService.generateTechnicalWriteUp).mockResolvedValue({
      writeUp: '32-bit industrial microcontroller IC used in PLC automation boards under HSN 85423100.',
      modelUsed: 'nvidia/nemotron-3.5-super-vl:free',
      cached: false,
    });

    fireEvent.click(screen.getByRole('button', { name: /AI Generate Write-Up/i }));
    await waitFor(() => {
      expect(aiService.generateTechnicalWriteUp).toHaveBeenCalledWith(
        expect.objectContaining({
          itemDescription: 'Industrial 32-bit MCU microcontroller',
          hsnCode: '85423100',
          category: 'Electronics',
        }),
      );
    });
    await waitFor(() => {
      expect(screen.getByLabelText(/Technical Write-Up/i)).toHaveValue(
        '32-bit industrial microcontroller IC used in PLC automation boards under HSN 85423100.',
      );
    });
  });
});
