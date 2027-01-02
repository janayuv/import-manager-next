import * as React from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { toast } from 'sonner';
import { ExpenseLinesGrid, makeEmptyDraftLine, type DraftLine } from '@/components/expenses/ExpenseLinesGrid';
import { ManageServiceProvidersDialog } from '@/components/master/ManageServiceProvidersDialog';
import { AuthProvider } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { resolveProviderTaxRates } from '@/lib/expense-calculator';
import { ExpensesPage } from '@/pages/ExpensesPage';
import { expenseService, type ExpenseType, type ServiceProvider } from '@/services/expense-service';
import { shipmentService } from '@/services/shipment-invoice-service';

vi.mock('@/contexts/CompanyContext', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/contexts/CompanyContext')>();
  return {
    ...actual,
    useCompany: vi.fn(),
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
  const actual = await importOriginal<typeof import('@/services/expense-service')>();
  return {
    ...actual,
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
      listAttachments: vi.fn().mockResolvedValue([]),
      listAllocationHistory: vi.fn().mockResolvedValue([]),
    },
  };
});

vi.mock('@/services/shipment-invoice-service', () => ({
  shipmentService: {
    list: vi.fn(),
  },
}));

const COMPANY_TN = {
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
};

const PROVIDERS: ServiceProvider[] = [
  {
    id: 'SP-TN',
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
  {
    id: 'SP-OV',
    name: 'Maersk Overseas',
    gstin: '',
    state: '',
    gstTreatment: 'OVERSEAS',
    contactPerson: '',
    contactEmail: '',
    contactPhone: '',
    createdAt: '',
  },
  {
    id: 'SP-RCM',
    name: 'Southern GTA Transport',
    gstin: '33ANGPK4730Q1ZP',
    state: 'Tamil Nadu',
    gstTreatment: 'RCM',
    contactPerson: '',
    contactEmail: '',
    contactPhone: '',
    createdAt: '',
  },
  {
    id: 'SP-UNREG',
    name: 'Local Unregistered Vendor',
    gstin: '',
    state: 'Tamil Nadu',
    gstTreatment: 'UNREGISTERED',
    contactPerson: '',
    contactEmail: '',
    contactPhone: '',
    createdAt: '',
  },
  {
    id: 'SP-MISSING',
    name: 'Missing GSTIN Vendor',
    gstin: '',
    state: '',
    gstTreatment: 'AUTO',
    contactPerson: '',
    contactEmail: '',
    contactPhone: '',
    createdAt: '',
  },
];

const EXPENSE_TYPES: ExpenseType[] = [
  {
    id: 'ET-CLR',
    name: 'Clearing & Forwarding',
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
];

function mockCompanyContext(company = COMPANY_TN) {
  vi.mocked(useCompany).mockReturnValue({
    loading: false,
    isSwitching: false,
    currentCompany: company,
    companies: [company],
    switchCompany: vi.fn(),
    createCompany: vi.fn(),
    updateCompany: vi.fn(),
    deleteCompany: vi.fn(),
    refreshCompanies: vi.fn(),
  });
}

function GridHarness({
  initialProvider,
  company = COMPANY_TN,
}: {
  initialProvider: ServiceProvider;
  company?: typeof COMPANY_TN;
}) {
  const [provider, setProvider] = React.useState<ServiceProvider>(initialProvider);
  const [lines, setLines] = React.useState<DraftLine[]>(() => [
    makeEmptyDraftLine(EXPENSE_TYPES[0], false, 'unknown'),
  ]);
  const resolved = resolveProviderTaxRates(EXPENSE_TYPES[0]!, provider, company);

  const handleProviderSwitch = (next: ServiceProvider) => {
    setProvider(next);
    setLines((prev) =>
      prev.map((l) => {
        if (l.isManualGst || !l.expenseTypeId) return l;
        const et = EXPENSE_TYPES.find((t) => t.id === l.expenseTypeId);
        if (!et) return l;
        const r = resolveProviderTaxRates(et, next, company);
        return {
          ...l,
          cgstPct: (r.cgstBp / 100).toFixed(2),
          sgstPct: (r.sgstBp / 100).toFixed(2),
          igstPct: (r.igstBp / 100).toFixed(2),
          tdsPct: (r.tdsBp / 100).toFixed(2),
        };
      }),
    );
  };

  return (
    <div>
      <select
        aria-label="Provider Switcher"
        value={provider.id}
        onChange={(e) => {
          const next = PROVIDERS.find((p) => p.id === e.target.value);
          if (next) handleProviderSwitch(next);
        }}
      >
        {PROVIDERS.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
      <ExpenseLinesGrid
        lines={lines}
        types={EXPENSE_TYPES}
        supplyType={resolved.supplyType}
        provider={provider}
        company={company}
        onChangeLines={setLines}
        onAddLine={() => {}}
        onDuplicateLine={() => {}}
      />
    </div>
  );
}

describe('ExpenseLinesGrid GSTIN & Tax Head Auto-Resolution', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockCompanyContext(COMPANY_TN);
  });

  it('resolves CGST+SGST for intra-state (33), IGST for inter-state (07), and 0% for OVERSEAS/RCM/UNREGISTERED on ExpenseType change', async () => {
    render(<GridHarness initialProvider={PROVIDERS[0]!} />);

    // Intra-state (33 vs 33): selecting IGST-default Freight type must still resolve CGST 9% + SGST 9%
    fireEvent.click(screen.getByRole('combobox', { name: /Expense Type line 1/i }));
    fireEvent.click(await screen.findByText('Freight & Transport - Import SEA'));

    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(9);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(9);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(0);

    // Switch provider to inter-state Delhi (07) and change ExpenseType to Clearing & Forwarding (900/900/0 default)
    fireEvent.change(screen.getByLabelText('Provider Switcher'), { target: { value: 'SP-DL' } });
    fireEvent.click(screen.getByRole('combobox', { name: /Expense Type line 1/i }));
    fireEvent.click(await screen.findByText('Clearing & Forwarding'));

    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(18);

    // Switch to OVERSEAS -> 0% + badge
    fireEvent.change(screen.getByLabelText('Provider Switcher'), { target: { value: 'SP-OV' } });
    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(0);
    expect(screen.getByText(/Import of service — IGST under RCM/i)).toBeInTheDocument();

    // Switch to RCM -> 0% + badge
    fireEvent.change(screen.getByLabelText('Provider Switcher'), { target: { value: 'SP-RCM' } });
    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(0);
    expect(screen.getByText(/RCM applicable/i)).toBeInTheDocument();

    // Switch to UNREGISTERED -> 0% + badge
    fireEvent.change(screen.getByLabelText('Provider Switcher'), { target: { value: 'SP-UNREG' } });
    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(0);
    expect(screen.getByText(/Unregistered · 0% GST/i)).toBeInTheDocument();

    // Switch to missing GSTIN AUTO provider -> amber hint
    fireEvent.change(screen.getByLabelText('Provider Switcher'), { target: { value: 'SP-MISSING' } });
    expect(screen.getByText(/Provider GSTIN missing — check tax heads/i)).toBeInTheDocument();
  });

  it('ExpensesPage re-resolves Auto (%) lines on ServiceProvider change, keeps Manual GST untouched, shows missing company GSTIN banner, and warns non-blockingly on mismatch save', async () => {
    mockCompanyContext({ ...COMPANY_TN, gstin: '', state: '' });
    vi.mocked(expenseService.listExpenseInvoices).mockResolvedValue([]);
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue(PROVIDERS);
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue(EXPENSE_TYPES);
    vi.mocked(expenseService.previewCalculation).mockResolvedValue({
      lines: [],
      baseAmountPaise: 100000,
      totalCgstPaise: 0,
      totalSgstPaise: 0,
      totalIgstPaise: 18000,
      totalTdsPaise: 2000,
      totalAmountPaise: 118000,
      roundOffPaise: 0,
      netAmountPaise: 116000,
      totalAmountInr: 1180,
      netAmountInr: 1160,
      hasDuplicateType: false,
    });
    vi.mocked(expenseService.createExpenseInvoice).mockResolvedValue({ id: 'EINV-NEW' } as never);
    vi.mocked(shipmentService.list).mockResolvedValue({
      items: [
        {
          id: 'SH-1',
          supplierId: 'SUP-1',
          supplierName: 'Overseas Co',
          invoiceNumber: 'INV-1',
          invoiceDate: '2026-11-10',
          goodsCategory: 'Electronics',
          invoiceValue: 1000,
          invoiceCurrency: 'USD',
          incoterm: 'EXW',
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
      ],
      totalCount: 1,
      page: 1,
      pageSize: 500,
    });

    // First verify banner when company has neither GSTIN nor state
    const { unmount } = render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /New Expense Invoice/i })).toBeInTheDocument(),
    );
    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(
        screen.getByText(/Set company GSTIN in Company Profile to auto-select CGST\/SGST vs IGST/i),
      ).toBeInTheDocument(),
    );
    // Provider SP-TN has a valid GSTIN, so "Provider GSTIN missing" must NOT appear when only company GSTIN is missing
    expect(screen.queryByText(/Provider GSTIN missing — check tax heads/i)).not.toBeInTheDocument();

    // Switching to SP-MISSING (blank GSTIN & state) must show "Provider GSTIN missing — check tax heads"
    fireEvent.click(screen.getByRole('combobox', { name: /^Service Provider$/i }));
    fireEvent.click(await screen.findByText('Missing GSTIN Vendor'));
    expect(screen.getAllByText(/Provider GSTIN missing — check tax heads/i).length).toBeGreaterThanOrEqual(1);
    unmount();

    // Now mount with TN company GSTIN 33...
    mockCompanyContext(COMPANY_TN);
    render(
      <MemoryRouter>
        <AuthProvider>
          <ExpensesPage />
        </AuthProvider>
      </MemoryRouter>,
    );

    await waitFor(() =>
      expect(screen.getByRole('button', { name: /New Expense Invoice/i })).toBeInTheDocument(),
    );
    fireEvent.click(screen.getByRole('button', { name: /New Expense Invoice/i }));
    await waitFor(() =>
      expect(screen.getByText('New Multi-Line Expense Invoice')).toBeInTheDocument(),
    );

    // Default provider SP-TN (33) -> CGST 9 + SGST 9
    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(9);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(9);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(0);

    // Add a second line in Manual GST mode
    fireEvent.click(screen.getByRole('button', { name: /^Add Line$/i }));
    const manualButtons = screen.getAllByRole('button', { name: /Auto %/i });
    fireEvent.click(manualButtons[1]!);
    fireEvent.change(screen.getAllByLabelText(/Basic \(INR\)/i)[1]!, { target: { value: '2000' } });
    fireEvent.change(screen.getByLabelText(/CGST Amount \(INR\)/i), { target: { value: '150' } });
    fireEvent.change(screen.getByLabelText(/SGST Amount \(INR\)/i), { target: { value: '150' } });

    // Switch Service Provider to Delhi (07) -> line 1 Auto (%) becomes IGST 18%, line 2 Manual keeps 150/150
    fireEvent.click(screen.getByRole('combobox', { name: /^Service Provider$/i }));
    fireEvent.click(await screen.findByText('CU Global Logistics'));

    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(18);
    expect(screen.getByLabelText(/CGST Amount \(INR\)/i)).toHaveValue(150);
    expect(screen.getByLabelText(/SGST Amount \(INR\)/i)).toHaveValue(150);

    // Switch to OVERSEAS -> line 1 Auto (%) becomes 0/0/0
    fireEvent.click(screen.getByRole('combobox', { name: /^Service Provider$/i }));
    fireEvent.click(await screen.findByText('Maersk Overseas'));
    expect(screen.getByLabelText(/CGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/SGST % line 1/i)).toHaveValue(0);
    expect(screen.getByLabelText(/IGST % line 1/i)).toHaveValue(0);

    // Switch back to SP-TN (33) and manually enter IGST 18% to trigger non-blocking mismatch warning on save
    fireEvent.click(screen.getByRole('combobox', { name: /^Service Provider$/i }));
    fireEvent.click(await screen.findByText('MANTHRA SHIPPING'));
    fireEvent.change(screen.getAllByLabelText(/Basic \(INR\)/i)[0]!, { target: { value: '1000' } });
    fireEvent.change(screen.getByLabelText(/CGST % line 1/i), { target: { value: '0' } });
    fireEvent.change(screen.getByLabelText(/SGST % line 1/i), { target: { value: '0' } });
    fireEvent.change(screen.getByLabelText(/IGST % line 1/i), { target: { value: '18' } });
    fireEvent.change(screen.getByLabelText(/Invoice No \*/i), { target: { value: 'MISMATCH-1' } });

    const toastWarnSpy = vi.spyOn(toast, 'warning');
    fireEvent.click(screen.getAllByRole('button', { name: /^Save Expense Invoice$/i })[0]!);

    await waitFor(() => {
      expect(expenseService.createExpenseInvoice).toHaveBeenCalled();
    });
    expect(toastWarnSpy).toHaveBeenCalled();
    toastWarnSpy.mockRestore();
  });

  it('ManageServiceProvidersDialog validates GSTIN check digit, derives read-only State, shows live badge, and allows blank GSTIN only for UNREGISTERED/OVERSEAS', async () => {
    vi.mocked(expenseService.createServiceProvider).mockResolvedValue({
      id: 'SP-CREATED',
      name: 'New Vendor',
      gstin: '07AAJCC7180M1Z5',
      state: 'Delhi',
      gstTreatment: 'AUTO',
      contactPerson: '',
      contactEmail: '',
      contactPhone: '',
      createdAt: '',
    });

    const onUpdated = vi.fn().mockResolvedValue(undefined);
    render(
      <ManageServiceProvidersDialog
        open={true}
        onOpenChange={() => {}}
        providers={PROVIDERS}
        onUpdated={onUpdated}
      />,
    );

    fireEvent.change(screen.getByLabelText(/Provider Name \*/i), {
      target: { value: 'Test Logistics' },
    });

    // Blank GSTIN with AUTO treatment must be blocked
    fireEvent.click(screen.getByRole('button', { name: /Add Provider/i }));
    expect(
      await screen.findByText(/GSTIN is required for AUTO, EXEMPT, and RCM providers/i),
    ).toBeInTheDocument();
    expect(expenseService.createServiceProvider).not.toHaveBeenCalled();

    // Invalid check digit GSTIN shows inline error and blocks save
    fireEvent.change(screen.getByLabelText(/^GSTIN/i), {
      target: { value: '33ANGPK4730Q1Z0' },
    });
    expect(screen.getByText(/Invalid GSTIN check digit/i)).toBeInTheDocument();
    const stateInput = screen.getByLabelText(/State/i) as HTMLInputElement;
    expect(stateInput).toHaveAttribute('readonly');
    expect(stateInput.value).toBe('Tamil Nadu');

    // Valid Delhi GSTIN (07) derives Delhi read-only and shows Inter-State · IGST badge
    fireEvent.change(screen.getByLabelText(/^GSTIN/i), {
      target: { value: '07AAJCC7180M1Z5' },
    });
    expect((screen.getByLabelText(/State/i) as HTMLInputElement).value).toBe('Delhi');
    expect(screen.getByText(/Inter-State · IGST/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Add Provider/i }));
    await waitFor(() => {
      expect(expenseService.createServiceProvider).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Test Logistics',
          gstin: '07AAJCC7180M1Z5',
          state: 'Delhi',
          gstTreatment: 'AUTO',
        }),
      );
    });

    // Switching to OVERSEAS with blank GSTIN renders canonical state dropdown and allows save
    fireEvent.change(screen.getByLabelText(/GST Treatment/i), {
      target: { value: 'OVERSEAS' },
    });
    fireEvent.change(screen.getByLabelText(/Provider Name \*/i), {
      target: { value: 'Maersk Line' },
    });
    const stateSelect = screen.getByLabelText(/^State/i) as HTMLSelectElement;
    expect(stateSelect.tagName).toBe('SELECT');
    fireEvent.change(stateSelect, { target: { value: 'Maharashtra' } });
    fireEvent.click(screen.getByRole('button', { name: /Add Provider/i }));

    await waitFor(() => {
      expect(expenseService.createServiceProvider).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Maersk Line',
          gstin: '',
          state: 'Maharashtra',
          gstTreatment: 'OVERSEAS',
        }),
      );
    });
  });
});

const sampleTypes: ExpenseType[] = [
  {
    id: 'ET-1',
    name: 'Clearing & Forwarding LCL',
    defaultCgstRateBp: 900,
    defaultSgstRateBp: 900,
    defaultIgstRateBp: 0,
    defaultTdsRateBp: 200,
    isActive: true,
    createdAt: '',
  },
];

function CalculatorGridHarness({ onSubmitForm }: { onSubmitForm?: () => void }) {
  const [lines, setLines] = React.useState<DraftLine[]>([
    makeEmptyDraftLine(sampleTypes[0], false, 'intra'),
  ]);

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        onSubmitForm?.();
      }}
    >
      <ExpenseLinesGrid
        lines={lines}
        types={sampleTypes}
        supplyType="intra"
        onChangeLines={setLines}
        onAddLine={() => setLines((prev) => [...prev, makeEmptyDraftLine(sampleTypes[0], false, 'intra')])}
        onDuplicateLine={() => {}}
      />
    </form>
  );
}

describe('ExpenseLinesGrid inline math & calculator popover', () => {
  it('evaluates inline math in Basic (INR) on Enter without submitting the form', () => {
    const onSubmit = vi.fn();
    render(<CalculatorGridHarness onSubmitForm={onSubmit} />);

    const basicInput = screen.getByLabelText('Basic (INR)') as HTMLInputElement;
    fireEvent.change(basicInput, { target: { value: '150+1750+350+1500' } });
    fireEvent.keyDown(basicInput, { key: 'Enter' });

    expect(basicInput.value).toBe('3750');
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('evaluates comma-grouped inline math in Basic (INR) on blur', () => {
    render(<CalculatorGridHarness />);

    const basicInput = screen.getByLabelText('Basic (INR)') as HTMLInputElement;
    fireEvent.change(basicInput, { target: { value: '1,750+350' } });
    fireEvent.blur(basicInput);

    expect(basicInput.value).toBe('2100');
  });

  it('applies calculated total from the per-row calculator popover', () => {
    render(<CalculatorGridHarness />);

    fireEvent.click(screen.getByRole('button', { name: /Split charge calculator line 1/i }));

    const exprInput = screen.getByLabelText('Calculator expression') as HTMLInputElement;
    fireEvent.change(exprInput, { target: { value: '150+1500' } });

    fireEvent.click(screen.getByRole('button', { name: /^Apply$/i }));

    const basicInput = screen.getByLabelText('Basic (INR)') as HTMLInputElement;
    expect(basicInput.value).toBe('1650');
    expect(screen.queryByLabelText('Calculator expression')).not.toBeInTheDocument();
  });

  it('omits the Line remarks column and Apply + Note calculator button', () => {
    render(<CalculatorGridHarness />);

    expect(screen.queryByRole('columnheader', { name: /Remarks/i })).not.toBeInTheDocument();
    expect(screen.queryByPlaceholderText(/Line remarks/i)).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Split charge calculator line 1/i }));
    expect(screen.queryByRole('button', { name: /Apply \+ Note/i })).not.toBeInTheDocument();
  });

  it('adds a new line on Enter in the last row TDS % input without submitting the form', () => {
    const onSubmit = vi.fn();
    render(<CalculatorGridHarness onSubmitForm={onSubmit} />);

    const tdsInput = screen.getByLabelText(/TDS % line 1/i) as HTMLInputElement;
    fireEvent.keyDown(tdsInput, { key: 'Enter' });

    expect(screen.getByLabelText(/TDS % line 2/i)).toBeInTheDocument();
    expect(onSubmit).not.toHaveBeenCalled();
  });
});
