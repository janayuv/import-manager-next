import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ExpenseConditionsTab } from '@/components/expenses/ExpenseConditionsTab';
import { Tabs } from '@/components/ui/tabs';
import {
  expenseService,
  type ExpenseConditionRule,
  type ExpenseType,
  type ServiceProvider,
} from '@/services/expense-service';
import { optionsService } from '@/services/master-service';
import type { Shipment } from '@/services/shipment-invoice-service';

vi.mock('@/services/master-service', () => ({
  optionsService: {
    listAll: vi.fn(),
  },
}));

vi.mock('@/services/expense-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/expense-service')>();
  return {
    ...actual,
    expenseService: {
      ...actual.expenseService,
      listExpenseConditionRules: vi.fn(),
      createExpenseConditionRule: vi.fn(),
      updateExpenseConditionRule: vi.fn(),
      deleteExpenseConditionRule: vi.fn(),
      listExpenseCheckExemptIncoterms: vi.fn(),
      setExpenseCheckExemptIncoterms: vi.fn(),
      previewStandardExpenseConditionRules: vi.fn(),
      seedStandardExpenseConditionRules: vi.fn(),
      previewExpenseConditions: vi.fn(),
    },
  };
});

const PROVIDERS: ServiceProvider[] = [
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
];

const EXPENSE_TYPES: ExpenseType[] = [
  {
    id: 'ET-LCL-CF',
    name: 'Clearing & Forwarding LCL',
    defaultCgstRateBp: 900,
    defaultSgstRateBp: 900,
    defaultIgstRateBp: 0,
    defaultTdsRateBp: 200,
    isActive: true,
    createdAt: '',
  },
  {
    id: 'ET-LCL-WH',
    name: 'Warehouse Charges-LCL',
    defaultCgstRateBp: 900,
    defaultSgstRateBp: 900,
    defaultIgstRateBp: 0,
    defaultTdsRateBp: 200,
    isActive: true,
    createdAt: '',
  },
  {
    id: 'ET-FCL-CFS',
    name: 'CFS Charges-FCL',
    defaultCgstRateBp: 900,
    defaultSgstRateBp: 900,
    defaultIgstRateBp: 0,
    defaultTdsRateBp: 200,
    isActive: true,
    createdAt: '',
  },
  {
    id: 'ET-AIR-CF',
    name: 'Clearing&Forwarding-Air',
    defaultCgstRateBp: 900,
    defaultSgstRateBp: 900,
    defaultIgstRateBp: 0,
    defaultTdsRateBp: 200,
    isActive: true,
    createdAt: '',
  },
  {
    id: 'ET-SEA-FRT',
    name: 'Freight & Transport - Import SEA',
    defaultCgstRateBp: 0,
    defaultSgstRateBp: 0,
    defaultIgstRateBp: 1800,
    defaultTdsRateBp: 200,
    isActive: true,
    createdAt: '',
  },
  {
    id: 'ET-OLD',
    name: 'Legacy Inactive Fee',
    defaultCgstRateBp: 900,
    defaultSgstRateBp: 900,
    defaultIgstRateBp: 0,
    defaultTdsRateBp: 0,
    isActive: false,
    createdAt: '',
  },
];

const INITIAL_RULES: ExpenseConditionRule[] = [
  {
    id: 'ECR-1',
    cargoCategory: 'LCL',
    incoterm: '*',
    expenseTypeId: 'ET-LCL-CF',
    expenseTypeName: 'Clearing & Forwarding LCL',
    expenseTypeActive: true,
    defaultServiceProviderId: 'SP-CHA',
    defaultServiceProviderName: 'MANTHRA SHIPPING',
    isRequired: true,
    sortOrder: 10,
    isActive: true,
    remarks: '',
    createdAt: '',
    updatedAt: '',
  },
  {
    id: 'ECR-2',
    cargoCategory: 'FCL',
    incoterm: '*',
    expenseTypeId: 'ET-FCL-CFS',
    expenseTypeName: 'CFS Charges-FCL',
    expenseTypeActive: true,
    defaultServiceProviderId: '',
    defaultServiceProviderName: '',
    isRequired: true,
    sortOrder: 10,
    isActive: true,
    remarks: '',
    createdAt: '',
    updatedAt: '',
  },
  {
    id: 'ECR-3',
    cargoCategory: 'AIR',
    incoterm: '*',
    expenseTypeId: 'ET-AIR-CF',
    expenseTypeName: 'Clearing&Forwarding-Air',
    expenseTypeActive: true,
    defaultServiceProviderId: '',
    defaultServiceProviderName: '',
    isRequired: true,
    sortOrder: 10,
    isActive: true,
    remarks: '',
    createdAt: '',
    updatedAt: '',
  },
  {
    id: 'ECR-4',
    cargoCategory: '*',
    incoterm: '*',
    expenseTypeId: 'ET-OLD',
    expenseTypeName: 'Legacy Inactive Fee',
    expenseTypeActive: false,
    defaultServiceProviderId: '',
    defaultServiceProviderName: '',
    isRequired: false,
    sortOrder: 90,
    isActive: true,
    remarks: 'Old rule',
    createdAt: '',
    updatedAt: '',
  },
];

const SHIPMENTS: Shipment[] = [
  {
    id: 'SHP-SEA-BAD',
    supplierId: 'SUP-1',
    supplierName: 'Acme',
    invoiceNumber: 'INV-BAD',
    invoiceDate: '2026-11-01',
    goodsCategory: 'General',
    invoiceValue: 1000,
    invoiceCurrency: 'USD',
    incoterm: 'CIF',
    shipmentMode: 'Sea',
    shipmentType: '',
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
    id: 'SHP-SEA-OK',
    supplierId: 'SUP-1',
    supplierName: 'Acme',
    invoiceNumber: 'INV-OK',
    invoiceDate: '2026-11-02',
    goodsCategory: 'General',
    invoiceValue: 2000,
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
];

function renderTab() {
  return render(
    <MemoryRouter>
      <Tabs value="conditions">
        <ExpenseConditionsTab
          canWrite={true}
          canDelete={true}
          providers={PROVIDERS}
          types={EXPENSE_TYPES}
          shipments={SHIPMENTS}
        />
      </Tabs>
    </MemoryRouter>,
  );
}

describe('ExpenseConditionsTab', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(optionsService.listAll).mockResolvedValue({
      incoterms: [
        { value: 'CIF', label: 'CIF' },
        { value: 'EXW', label: 'EXW' },
        { value: 'FOB', label: 'FOB' },
        { value: 'DDP', label: 'DDP' },
        { value: 'DAP', label: 'DAP' },
      ],
    });
    vi.mocked(expenseService.listExpenseConditionRules).mockResolvedValue(INITIAL_RULES);
    vi.mocked(expenseService.listExpenseCheckExemptIncoterms).mockResolvedValue(['DAP', 'DDP']);
    vi.mocked(expenseService.createExpenseConditionRule).mockResolvedValue({
      ...INITIAL_RULES[0]!,
      id: 'ECR-NEW',
      cargoCategory: 'LCL',
      incoterm: 'EXW',
      expenseTypeId: 'ET-LCL-WH',
      expenseTypeName: 'Warehouse Charges-LCL',
    });
    vi.mocked(expenseService.updateExpenseConditionRule).mockResolvedValue({
      ...INITIAL_RULES[0]!,
      isRequired: false,
      sortOrder: 25,
    });
    vi.mocked(expenseService.deleteExpenseConditionRule).mockResolvedValue();
    vi.mocked(expenseService.setExpenseCheckExemptIncoterms).mockResolvedValue(['DAP', 'DDP', 'CIP']);
    vi.mocked(expenseService.previewExpenseConditions).mockResolvedValue({
      shipmentId: '',
      cargoCategory: 'LCL',
      incoterm: 'EXW',
      exemptReason: '',
      criteriaWarnings: [],
      items: [
        {
          expenseTypeId: 'ET-LCL-CF',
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
          expenseTypeId: 'ET-SEA-FRT',
          expenseTypeName: 'Freight & Transport - Import SEA',
          isRequired: true,
          sortOrder: 50,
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
      missingRequiredNames: ['Clearing & Forwarding LCL', 'Freight & Transport - Import SEA'],
      recordedCount: 0,
      missingCount: 2,
      waivedCount: 0,
      isComplete: false,
    });
    vi.mocked(expenseService.previewStandardExpenseConditionRules).mockResolvedValue({
      toCreate: [
        {
          cargoCategory: 'LCL',
          incoterm: 'EXW',
          expenseTypeName: 'Freight & Transport - Import SEA',
          expenseTypeId: 'ET-SEA-FRT',
          isRequired: true,
          sortOrder: 50,
        },
      ],
      alreadyPresent: [
        {
          cargoCategory: 'LCL',
          incoterm: '*',
          expenseTypeName: 'Clearing & Forwarding LCL',
          expenseTypeId: 'ET-LCL-CF',
          isRequired: true,
          sortOrder: 10,
        },
      ],
      missingExpenseTypes: ['LCL Charges'],
    });
    vi.mocked(expenseService.seedStandardExpenseConditionRules).mockResolvedValue({
      createdCount: 1,
      skippedCount: 1,
      createdRules: [],
      missingExpenseTypes: ['LCL Charges'],
    });
  });

  it('renders rules grouped by LCL / FCL / AIR / *, flags inactive expense types, and shows Sea shipment data check count', async () => {
    renderTab();

    await waitFor(() => {
      expect(expenseService.listExpenseConditionRules).toHaveBeenCalled();
    });

    expect(screen.getByRole('region', { name: /LCL rules/i })).toBeInTheDocument();
    expect(screen.getByRole('region', { name: /FCL rules/i })).toBeInTheDocument();
    expect(screen.getByRole('region', { name: /AIR rules/i })).toBeInTheDocument();
    const allGroup = screen.getByRole('region', { name: /All Categories \(\*\) rules/i });
    expect(within(allGroup).getByText('Legacy Inactive Fee')).toBeInTheDocument();
    expect(within(allGroup).getByText(/Inactive \/ Deleted/i)).toBeInTheDocument();

    expect(screen.getByText(/1 Sea shipment\(s\) missing LCL\/FCL/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove exempt incoterm DDP' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove exempt incoterm DAP' })).toBeInTheDocument();
  });

  it('supports Add, Edit, and Delete rule including category-suffix filtering with Show all toggle', async () => {
    renderTab();
    await waitFor(() => expect(screen.getByText('Clearing & Forwarding LCL')).toBeInTheDocument());

    // Add Rule
    fireEvent.click(screen.getByRole('button', { name: /Add Rule/i }));
    const dialog = await screen.findByRole('dialog');

    fireEvent.change(within(dialog).getByLabelText(/Cargo Category/i), { target: { value: 'LCL' } });
    fireEvent.change(within(dialog).getByLabelText(/Incoterm/i), { target: { value: 'EXW' } });

    const typeSelect = within(dialog).getByLabelText(/^Expense Type/i) as HTMLSelectElement;
    const initialOptionLabels = Array.from(typeSelect.options).map((o) => o.textContent || '');
    expect(initialOptionLabels.some((t) => t.includes('Warehouse Charges-LCL'))).toBe(true);
    expect(initialOptionLabels.some((t) => t.includes('CFS Charges-FCL'))).toBe(false);

    fireEvent.click(within(dialog).getByLabelText(/Show all expense types/i));
    const expandedOptionLabels = Array.from(typeSelect.options).map((o) => o.textContent || '');
    expect(expandedOptionLabels.some((t) => t.includes('CFS Charges-FCL'))).toBe(true);

    fireEvent.change(typeSelect, { target: { value: 'ET-LCL-WH' } });
    fireEvent.change(within(dialog).getByLabelText(/Default Provider/i), { target: { value: 'SP-CHA' } });
    fireEvent.change(within(dialog).getByLabelText(/Sort Order/i), { target: { value: '40' } });
    fireEvent.click(within(dialog).getByRole('button', { name: /Save Rule/i }));

    await waitFor(() => {
      expect(expenseService.createExpenseConditionRule).toHaveBeenCalledWith(
        expect.objectContaining({
          cargoCategory: 'LCL',
          incoterm: 'EXW',
          expenseTypeId: 'ET-LCL-WH',
          defaultServiceProviderId: 'SP-CHA',
          isRequired: true,
          sortOrder: 40,
          isActive: true,
        }),
      );
    });

    // Edit existing rule
    fireEvent.click(screen.getByRole('button', { name: /Edit rule Clearing & Forwarding LCL/i }));
    const editDialog = await screen.findByRole('dialog');
    fireEvent.change(within(editDialog).getByLabelText(/Sort Order/i), { target: { value: '25' } });
    fireEvent.click(within(editDialog).getByRole('button', { name: /Save Rule/i }));

    await waitFor(() => {
      expect(expenseService.updateExpenseConditionRule).toHaveBeenCalledWith(
        'ECR-1',
        expect.objectContaining({
          cargoCategory: 'LCL',
          incoterm: '*',
          expenseTypeId: 'ET-LCL-CF',
          sortOrder: 25,
        }),
      );
    });

    // Delete existing rule
    fireEvent.click(screen.getByRole('button', { name: /Delete rule CFS Charges-FCL/i }));
    await waitFor(() => {
      expect(expenseService.deleteExpenseConditionRule).toHaveBeenCalledWith('ECR-2');
    });
  });

  it('supports Test bar preview, exempt incoterm update, and Load Standard Rules preview/confirm', async () => {
    renderTab();
    await waitFor(() => expect(screen.getByText('Clearing & Forwarding LCL')).toBeInTheDocument());

    // Exempt incoterm chip add
    fireEvent.change(screen.getByLabelText(/Add exempt incoterm/i), { target: { value: 'cip' } });
    fireEvent.click(screen.getByRole('button', { name: /^Add$/i }));
    await waitFor(() => {
      expect(expenseService.setExpenseCheckExemptIncoterms).toHaveBeenCalledWith(['CIP', 'DAP', 'DDP']);
    });

    // Test bar
    fireEvent.change(screen.getByLabelText(/Test Cargo Category/i), { target: { value: 'LCL' } });
    fireEvent.change(screen.getByLabelText(/Test Incoterm/i), { target: { value: 'EXW' } });
    fireEvent.click(screen.getByRole('button', { name: /Test Rules/i }));

    await waitFor(() => {
      expect(expenseService.previewExpenseConditions).toHaveBeenCalledWith('LCL', 'EXW');
      expect(screen.getByText('Freight & Transport - Import SEA')).toBeInTheDocument();
    });

    // Load Standard Rules preview & confirm
    fireEvent.click(screen.getByRole('button', { name: /Load Standard Rules/i }));
    const previewDialog = await screen.findByRole('dialog');
    await waitFor(() => {
      expect(expenseService.previewStandardExpenseConditionRules).toHaveBeenCalled();
      expect(within(previewDialog).getByText('Freight & Transport - Import SEA')).toBeInTheDocument();
      expect(within(previewDialog).getByText('LCL Charges')).toBeInTheDocument();
    });

    fireEvent.click(within(previewDialog).getByRole('button', { name: /Confirm & Create/i }));
    await waitFor(() => {
      expect(expenseService.seedStandardExpenseConditionRules).toHaveBeenCalled();
    });
  });
});
