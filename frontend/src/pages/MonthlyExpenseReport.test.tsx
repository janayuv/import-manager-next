import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MonthlyExpenseReportPage } from '@/pages/MonthlyExpenseReportPage';
import {
  reportsService,
  type MonthlyExpenseLedgerMapping,
  type MonthlyExpenseReport,
} from '@/services/expense-service';
import { exportMonthlyExpenseExcel } from '@/lib/monthly-expense-export';

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
  },
}));

const mockHasPermission = vi.fn((perm: string) => perm === 'data.read' || perm === 'data.write');
vi.mock('@/contexts/AuthContext', () => ({
  useAuth: () => ({
    hasPermission: mockHasPermission,
    session: { username: 'admin', role: 'administrator' },
  }),
}));

vi.mock('recharts', () => ({
  ResponsiveContainer: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="recharts-container">{children}</div>
  ),
  BarChart: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Bar: () => <div />,
  CartesianGrid: () => null,
  Tooltip: () => null,
  XAxis: () => null,
  YAxis: () => null,
}));

vi.mock('@/services/expense-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/expense-service')>();
  return {
    ...actual,
    reportsService: {
      getMonthlyExpenseReport: vi.fn(),
      listMonthlyExpenseLedgerMappings: vi.fn(),
      saveMonthlyExpenseLedgerMappings: vi.fn(),
      saveMonthlyExpensePeriodMeta: vi.fn(),
      upsertMonthlyExpenseExportEntry: vi.fn(),
      deleteMonthlyExpenseExportEntry: vi.fn(),
    },
  };
});

vi.mock('@/lib/monthly-expense-export', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/monthly-expense-export')>();
  return {
    ...actual,
    exportMonthlyExpenseExcel: vi.fn().mockResolvedValue(undefined),
  };
});

function makeReport(overrides: Partial<MonthlyExpenseReport> = {}): MonthlyExpenseReport {
  return {
    year: 2026,
    month: 11,
    monthLabel: 'November-2026',
    monthsCount: 4,
    amountBasis: 'gross',
    dateBasis: 'invoice_date',
    attributionMode: 'billing_party',
    periods: [
      { year: 2026, month: 8, key: '2026-08', label: 'Aug-26', salesPaise: 0, totalPaise: 4000000, hasSales: false, expensePctOfSales: null },
      { year: 2026, month: 9, key: '2026-09', label: 'Sep-26', salesPaise: 0, totalPaise: 5000000, hasSales: false, expensePctOfSales: null },
      { year: 2026, month: 10, key: '2026-10', label: 'Oct-26', salesPaise: 0, totalPaise: 3000000, hasSales: false, expensePctOfSales: null },
      { year: 2026, month: 11, key: '2026-11', label: 'Nov-26', salesPaise: 0, totalPaise: 8789520, hasSales: false, expensePctOfSales: null },
    ],
    analysisRows: [
      { ledgerKey: 'AIR_FREIGHT', ledgerLabel: 'AIR Freight', valuesByMonth: { '2026-08': 4000000, '2026-09': 5000000, '2026-10': 3000000, '2026-11': 7583300 }, selectedMonthPaise: 7583300, remark: 'WTCA rush' },
      { ledgerKey: 'SEA_FREIGHT', ledgerLabel: 'SEA Freight', valuesByMonth: { '2026-08': 0, '2026-09': 0, '2026-10': 0, '2026-11': 0 }, selectedMonthPaise: 0, remark: '' },
      { ledgerKey: 'CLEARING', ledgerLabel: 'Clearing Charges', valuesByMonth: { '2026-08': 0, '2026-09': 0, '2026-10': 0, '2026-11': 0 }, selectedMonthPaise: 0, remark: '' },
      { ledgerKey: 'LINER', ledgerLabel: 'Liner Charges', valuesByMonth: { '2026-08': 0, '2026-09': 0, '2026-10': 0, '2026-11': 0 }, selectedMonthPaise: 0, remark: '' },
      { ledgerKey: 'CFS', ledgerLabel: 'CFS Charges', valuesByMonth: { '2026-08': 0, '2026-09': 0, '2026-10': 0, '2026-11': 0 }, selectedMonthPaise: 0, remark: '' },
      { ledgerKey: 'WAREHOUSE', ledgerLabel: 'Warehouse Charges', valuesByMonth: { '2026-08': 0, '2026-09': 0, '2026-10': 0, '2026-11': 0 }, selectedMonthPaise: 0, remark: '' },
      { ledgerKey: 'TRANSPORTATION', ledgerLabel: 'Transportation', valuesByMonth: { '2026-08': 0, '2026-09': 0, '2026-10': 0, '2026-11': 0 }, selectedMonthPaise: 0, remark: '' },
      { ledgerKey: 'EXPORT_CLEARANCE', ledgerLabel: 'Export Clearance', valuesByMonth: { '2026-08': 0, '2026-09': 0, '2026-10': 0, '2026-11': 1206220 }, selectedMonthPaise: 1206220, remark: '' },
    ],
    providerSheets: [
      {
        providerId: 'SP-MOVEMAX',
        providerName: 'Movemax',
        sheetName: 'Movemax',
        activeLedgers: ['AIR_FREIGHT'],
        rows: [
          {
            shipmentId: 'SHP-3',
            supplierName: 'Inzi controls korea',
            invoiceNo: 'ICK-ICI261030AIM',
            material: 'Manifold inlet',
            cargoType: 'AIR',
            forwarderName: 'Movemax',
            chargesByLedger: { AIR_FREIGHT: 7583300 },
            lineTotalPaise: 7583300,
            remarks: '',
            expenseInvoiceNos: ['MM-1'],
          },
        ],
        totalsByLedger: { AIR_FREIGHT: 7583300 },
        importTotalPaise: 7583300,
        exportRows: [
          {
            id: 'EXP-1',
            year: 2026,
            month: 11,
            supplierName: 'INZI Controls - Korea',
            invoiceNo: 'INZI-R&D-049',
            material: 'CHC Gasket',
            forwarderName: 'Movemax',
            amountPaise: 1206220,
            remarks: '',
            updatedAt: '2026-11-20',
          },
        ],
        exportTotalPaise: 1206220,
      },
    ],
    unmappedTypes: [],
    selectedMonthImportTotalPaise: 7583300,
    selectedMonthExportTotalPaise: 1206220,
    selectedMonthGrandTotalPaise: 8789520,
    reconciled: true,
    ...overrides,
  };
}

describe('MonthlyExpenseReportPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockHasPermission.mockImplementation((p: string) => p === 'data.read' || p === 'data.write');
    vi.mocked(reportsService.getMonthlyExpenseReport).mockResolvedValue(makeReport());
    vi.mocked(reportsService.listMonthlyExpenseLedgerMappings).mockResolvedValue([]);
  });

  it('renders Analysis tab with multi-month columns, 8 ledgers, and dash when hasSales is false', async () => {
    render(<MonthlyExpenseReportPage />);
    expect(await screen.findByText('Monthly Expense Report')).toBeInTheDocument();
    expect(await screen.findByText('AIR Freight')).toBeInTheDocument();
    expect(screen.getAllByText('Export Clearance').length).toBeGreaterThan(0);
    expect(screen.getByText('Aug-26')).toBeInTheDocument();
    expect(screen.getByText('Nov-26')).toBeInTheDocument();
    expect(screen.getAllByText('—').length).toBeGreaterThan(0);
  });

  it('shows unmapped warning banner and opens Ledger Mapping dialog to save overrides', async () => {
    const mappings: MonthlyExpenseLedgerMapping[] = [
      {
        expenseTypeId: 'ET-CUSTOM',
        expenseTypeName: 'Port Handling Misc',
        ledgerKey: '',
        autoLedgerKey: 'OTHER',
        updatedAt: '',
        updatedBy: '',
      },
    ];
    vi.mocked(reportsService.getMonthlyExpenseReport).mockResolvedValue(
      makeReport({
        unmappedTypes: [{ expenseTypeId: 'ET-CUSTOM', expenseTypeName: 'Port Handling Misc', lineCount: 1, totalPaise: 100000 }],
      }),
    );
    vi.mocked(reportsService.listMonthlyExpenseLedgerMappings).mockResolvedValue(mappings);
    vi.mocked(reportsService.saveMonthlyExpenseLedgerMappings).mockResolvedValue(mappings);

    render(<MonthlyExpenseReportPage />);
    expect(await screen.findByText(/1 unmapped expense type/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Configure Mapping/i }));
    expect(await screen.findByText('Port Handling Misc')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Save Mappings/i }));
    await waitFor(() => {
      expect(reportsService.saveMonthlyExpenseLedgerMappings).toHaveBeenCalledTimes(1);
    });
  });

  it('switches to provider tab and renders shipment rows + Export Shipments sub-table, and triggers Excel export', async () => {
    render(<MonthlyExpenseReportPage />);
    const movemaxTab = await screen.findByRole('tab', { name: /Movemax/i });
    fireEvent.mouseDown(movemaxTab);
    fireEvent.click(movemaxTab);

    expect(await screen.findByText('ICK-ICI261030AIM')).toBeInTheDocument();
    expect(screen.getByText('Export Shipments')).toBeInTheDocument();
    expect(screen.getByText('INZI-R&D-049')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Export Excel/i }));
    await waitFor(() => {
      expect(exportMonthlyExpenseExcel).toHaveBeenCalledTimes(1);
    });
  });
});
