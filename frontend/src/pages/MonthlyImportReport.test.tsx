import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MonthlyImportReportPage } from '@/pages/MonthlyImportReportPage';
import { reportsService, type MonthlyImportReport } from '@/services/expense-service';
import { exportMonthlyImportExcel } from '@/lib/monthly-import-export';
import { paymentPOService } from '@/services/payment-po-service';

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

vi.mock('@/services/expense-service', () => ({
  reportsService: {
    getMonthlyImportReport: vi.fn(),
    updateShipmentReportDescription: vi.fn(),
    setShipmentPaymentReportExclusion: vi.fn(),
    setMonthlyImportExcludedCategories: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  optionsService: {
    listAll: vi.fn().mockResolvedValue({
      categories: [
        { value: 'General', label: 'General' },
        { value: 'Raw Materials', label: 'Raw Materials' },
        { value: 'Sample', label: 'Sample' },
      ],
    }),
  },
}));

vi.mock('@/lib/monthly-import-export', () => ({
  exportMonthlyImportExcel: vi.fn().mockResolvedValue(undefined),
}));

vi.mock('@/services/payment-po-service', () => ({
  paymentPOService: {
    listCompanyBankAccounts: vi.fn().mockResolvedValue([]),
    createApprovalBatch: vi.fn().mockResolvedValue({
      id: 'batch-1',
      batchNumber: 'MAB/26-27/0001',
      voucherCount: 2,
      skippedInvoices: [],
    }),
  },
}));

const sampleReport: MonthlyImportReport = {
  year: 2026,
  month: 11,
  monthLabel: 'November-2026',
  totalInvoices: 3,
  unconfirmedCount: 1,
  excludedCount: 1,
  excludedCategories: ['Sample', 'FOC'],
  rows: [
    {
      srNo: 1,
      shipmentId: 'SHP-1',
      supplierId: 'SUP-1',
      supplierName: 'Effbe france',
      goodsCategory: 'Raw Materials',
      description: 'Membranes Moulees',
      suggestedDescription: '',
      descriptionConfirmed: true,
      exclusionMode: 'auto',
      invoiceNumber: '462868',
      invoiceDate: '2026-11-05',
      fcValue: 7168,
      currency: 'EUR',
      arrivalDate: '2026-11-20',
      isFrozen: true,
    },
    {
      srNo: 2,
      shipmentId: 'SHP-2',
      supplierId: 'SUP-2',
      supplierName: 'Korea wecosta',
      goodsCategory: 'Raw Materials',
      description: '',
      suggestedDescription: 'Acoustic Assy',
      descriptionConfirmed: false,
      exclusionMode: 'auto',
      invoiceNumber: 'KWC-1',
      invoiceDate: '2026-11-08',
      fcValue: 45685560,
      currency: 'KRW',
      arrivalDate: '2026-11-22',
      isFrozen: true,
    },
    {
      srNo: 3,
      shipmentId: 'SHP-3',
      supplierId: 'SUP-2',
      supplierName: 'Korea wecosta',
      goodsCategory: 'Raw Materials',
      description: 'hose Assy',
      suggestedDescription: '',
      descriptionConfirmed: true,
      exclusionMode: 'auto',
      invoiceNumber: 'KWC-2',
      invoiceDate: '2026-11-12',
      fcValue: 19680,
      currency: 'USD',
      arrivalDate: '2026-11-25',
      isFrozen: false,
    },
  ],
  excluded: [
    {
      shipmentId: 'SHP-SMP-1',
      supplierId: 'SUP-1',
      supplierName: 'Effbe france',
      goodsCategory: 'Sample',
      description: 'Sample Gasket',
      invoiceNumber: 'SMP-001',
      invoiceDate: '2026-11-04',
      fcValue: 500,
      currency: 'EUR',
      arrivalDate: '2026-11-15',
      exclusionSource: 'category',
      exclusionReason: 'Category: Sample',
      isFrozen: true,
    },
  ],
  summary: [
    { supplierName: 'Effbe france', currency: 'EUR', invoiceCount: 1, totalFcValue: 7168 },
    { supplierName: 'Korea wecosta', currency: 'KRW', invoiceCount: 1, totalFcValue: 45685560 },
    { supplierName: 'Korea wecosta', currency: 'USD', invoiceCount: 1, totalFcValue: 19680 },
  ],
  grandTotals: [
    { currency: 'KRW', invoiceCount: 1, totalFcValue: 45685560 },
    { currency: 'USD', invoiceCount: 1, totalFcValue: 19680 },
    { currency: 'EUR', invoiceCount: 1, totalFcValue: 7168 },
  ],
  missingDate: [
    {
      shipmentId: 'SHP-99',
      supplierId: 'SUP-99',
      supplierName: 'Pending Date Sup',
      invoiceNumber: 'INV-MISS-1',
      invoiceDate: '2026-11-02',
      status: 'delivered',
      reason: 'Arrived shipment has no valid delivery date',
    },
  ],
};

describe('MonthlyImportReportPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockHasPermission.mockImplementation((perm: string) => perm === 'data.read' || perm === 'data.write');
    vi.mocked(reportsService.getMonthlyImportReport).mockResolvedValue(structuredClone(sampleReport));
    vi.mocked(reportsService.updateShipmentReportDescription).mockResolvedValue({
      shipmentId: 'SHP-2',
      description: 'Confirmed Acoustic Assy',
      descriptionConfirmed: true,
    });
    vi.mocked(reportsService.setShipmentPaymentReportExclusion).mockResolvedValue({
      shipmentId: 'SHP-1',
      mode: 'exclude',
      excluded: true,
    });
    vi.mocked(reportsService.setMonthlyImportExcludedCategories).mockResolvedValue(['Sample', 'FOC', 'Warranty']);
  });

  it('defaults to the previous month, renders MissingDate warning, EUR in UI, and has no CSV button', async () => {
    const now = new Date();
    const expectedPrev = new Date(now.getFullYear(), now.getMonth() - 1, 1);
    render(<MonthlyImportReportPage />);

    await waitFor(() => {
      expect(reportsService.getMonthlyImportReport).toHaveBeenCalledWith({
        year: expectedPrev.getFullYear(),
        month: expectedPrev.getMonth() + 1,
      });
    });

    // MissingDate warning visible
    expect(await screen.findByText(/INV-MISS-1/)).toBeInTheDocument();
    // EUR shown in UI (not EURO)
    expect(screen.getAllByText('EUR').length).toBeGreaterThan(0);
    expect(screen.queryByText('EURO')).not.toBeInTheDocument();
    // No CSV export button
    expect(screen.queryByRole('button', { name: /csv/i })).not.toBeInTheDocument();
    // Unconfirmed badge shown for SHP-2
    expect(screen.getByText('Not confirmed')).toBeInTheDocument();
  });

  it('supports inline description editing even on frozen shipments and warns before exporting unconfirmed rows', async () => {
    render(<MonthlyImportReportPage />);
    await screen.findByText('KWC-1');

    // Screen filter narrows view, but Export Excel must still receive the FULL unfiltered month
    const searchInput = screen.getByPlaceholderText(/Search supplier, invoice, description/i);
    fireEvent.change(searchInput, { target: { value: 'Effbe' } });
    expect(screen.queryByText('KWC-1')).not.toBeInTheDocument();
    expect(screen.getByText('462868')).toBeInTheDocument();

    // Clicking Export Excel when unconfirmedCount > 0 opens warning dialog
    fireEvent.click(screen.getByRole('button', { name: /Export Excel/i }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(/1 description.*not confirmed/i)).toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole('button', { name: /Export Anyway/i }));
    await waitFor(() => {
      expect(exportMonthlyImportExcel).toHaveBeenCalledWith(
        expect.objectContaining({ totalInvoices: 3, rows: expect.arrayContaining([expect.objectContaining({ invoiceNumber: 'KWC-1' })]) }),
      );
    });

    // Clear search and edit frozen SHP-2 description inline
    fireEvent.change(searchInput, { target: { value: '' } });
    const editBtn = await screen.findByRole('button', { name: /Edit description for KWC-1/i });
    fireEvent.click(editBtn);

    const input = screen.getByLabelText(/Description for KWC-1/i);
    fireEvent.change(input, { target: { value: 'Confirmed Acoustic Assy' } });
    fireEvent.click(screen.getByRole('button', { name: /Save description/i }));

    await waitFor(() => {
      expect(reportsService.updateShipmentReportDescription).toHaveBeenCalledWith({
        shipmentId: 'SHP-2',
        description: 'Confirmed Acoustic Assy',
      });
    });
  });

  it('supports manual exclude, Excluded tab restore, and Excluded Categories configuration without including samples in Excel', async () => {
    render(<MonthlyImportReportPage />);
    await screen.findByText('462868');

    // Manual exclude on Annexure row SHP-1
    fireEvent.click(screen.getByRole('button', { name: /Exclude 462868 from report/i }));
    await waitFor(() => {
      expect(reportsService.setShipmentPaymentReportExclusion).toHaveBeenCalledWith({
        shipmentId: 'SHP-1',
        mode: 'exclude',
      });
    });

    // Switch to Excluded tab and restore SMP-001
    const excludedTab = screen.getByRole('tab', { name: /Excluded \(1\)/i });
    fireEvent.mouseDown(excludedTab);
    fireEvent.click(excludedTab);
    expect(await screen.findByText('SMP-001')).toBeInTheDocument();
    expect(screen.getByText('Category: Sample')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Restore SMP-001/i }));
    await waitFor(() => {
      expect(reportsService.setShipmentPaymentReportExclusion).toHaveBeenCalledWith({
        shipmentId: 'SHP-SMP-1',
        mode: 'include',
      });
    });

    // Open Excluded Categories dialog, add Warranty, and save
    fireEvent.click(screen.getByRole('button', { name: /Excluded Categories/i }));
    const catDialog = await screen.findByRole('dialog');
    const catInput = within(catDialog).getByPlaceholderText(/Add category name/i);
    fireEvent.change(catInput, { target: { value: 'Warranty' } });
    fireEvent.click(within(catDialog).getByRole('button', { name: /^Add$/i }));
    fireEvent.click(within(catDialog).getByRole('button', { name: /Save Categories/i }));

    await waitFor(() => {
      expect(reportsService.setMonthlyImportExcludedCategories).toHaveBeenCalledWith(['Sample', 'FOC', 'Warranty']);
    });
  });

  it('creates a Monthly Payment Approval Batch from the report rows', async () => {
    render(<MonthlyImportReportPage />);

    const batchBtn = await screen.findByRole('button', { name: /Create Payment Batch/i });
    fireEvent.click(batchBtn);

    expect(await screen.findByText('Create Monthly Payment Approval Batch')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Create Draft Batch/i }));

    await waitFor(() => {
      expect(paymentPOService.createApprovalBatch).toHaveBeenCalledWith(
        expect.objectContaining({
          batchMonth: 'November-2026',
          shipmentIds: ['SHP-1', 'SHP-2', 'SHP-3'],
        }),
      );
    });
  });
});
