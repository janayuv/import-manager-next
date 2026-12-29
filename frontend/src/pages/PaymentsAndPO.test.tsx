import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { AuthProvider } from '@/contexts/AuthContext';
import { securityService } from '@/services/security-service';
import { AdvanceReconciliationPage } from '@/pages/AdvanceReconciliationPage';
import { PaymentsPage } from '@/pages/PaymentsPage';
import { PurchaseOrdersPage } from '@/pages/PurchaseOrdersPage';
import { paymentPOService } from '@/services/payment-po-service';

vi.mock('@/services/security-service', () => ({
  securityService: {
    getAuthSetupStatus: vi.fn().mockResolvedValue({ needsSetup: false, adminUsername: 'admin', recoveryMode: false }),
    getMySession: vi.fn().mockResolvedValue({
      sessionId: 's-test',
      userId: 'admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write', 'data.delete', 'payment.approve'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    }),
    logout: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  supplierService: {
    list: vi.fn().mockResolvedValue({
      items: [
        { id: 'sup-1', supplierName: 'Precision Engineering Ltd', country: 'Germany' },
        { id: 'sup-2', supplierName: 'Tokyo Micro Electronics', country: 'Japan' },
      ],
      totalCount: 2,
    }),
  },
  itemService: {
    list: vi.fn().mockResolvedValue({
      items: [
        { id: 'it-1', partNumber: 'MCU-X86', itemDescription: 'Industrial MCU', unitPrice: 45.0, unit: 'NOS' },
      ],
      totalCount: 1,
    }),
  },
}));

vi.mock('@/services/shipment-invoice-service', () => ({
  invoiceService: {
    list: vi.fn().mockResolvedValue([
      { id: 'inv-1', invoiceNumber: 'INV-2026-001', shipmentInvoiceValue: 4800, currency: 'USD', supplierName: 'Precision Engineering Ltd' },
    ]),
  },
}));

vi.mock('@/services/cbic-rates-service', () => ({
  cbicRatesService: {
    getEffectiveRate: vi.fn().mockResolvedValue({ currencyCode: 'USD', exchangeRate: 84.15 }),
  },
}));

vi.mock('@/services/payment-po-service', () => ({
  paymentPOService: {
    listPurchaseOrders: vi.fn().mockResolvedValue({
      items: [
        {
          id: 'po-1',
          poNumber: 'PO-2026-001',
          poDate: '2026-11-20',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          currency: 'USD',
          paymentTermsPreset: '40_40_20',
          totalAmount: 10000.0,
          advanceRequired: 4000.0,
          advancePaid: 4000.0,
          advanceBalance: 0.0,
          status: 'PARTIALLY_PAID',
        },
      ],
      totalCount: 1,
    }),
    getPurchaseOrder: vi.fn().mockResolvedValue({
      id: 'po-1',
      poNumber: 'PO-2026-001',
      poDate: '2026-11-20',
      supplierName: 'Precision Engineering Ltd',
      currency: 'USD',
      paymentTermsPreset: '40_40_20',
      totalAmount: 10000.0,
      advanceRequired: 4000.0,
      advancePaid: 4000.0,
      advanceBalance: 0.0,
      milestones: [
        { id: 'm1', sequence: 1, milestoneName: '40% Advance', percentage: 40, amount: 4000, paidAmount: 4000, balanceAmount: 0, status: 'PAID' },
        { id: 'm2', sequence: 2, milestoneName: '40% on BL', percentage: 40, amount: 4000, paidAmount: 0, balanceAmount: 4000, status: 'PENDING' },
        { id: 'm3', sequence: 3, milestoneName: '20% on Delivery', percentage: 20, amount: 2000, paidAmount: 0, balanceAmount: 2000, status: 'PENDING' },
      ],
      lineItems: [
        { id: 'l1', partNumber: 'MCU-X86', itemDescription: 'Industrial MCU', quantity: 200, unit: 'NOS', receivedQuantity: 80, pendingQuantity: 120, advanceCoveredQuantity: 80, fulfillmentStatus: 'PARTIALLY_RECEIVED' },
      ],
    }),
    createPurchaseOrder: vi.fn(),
    deletePurchaseOrder: vi.fn(),
    listPayments: vi.fn().mockResolvedValue({
      items: [
        {
          id: 'pay-1',
          voucherNumber: 'PAY/26-27/0001',
          paymentDate: '2026-11-20',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          paymentType: 'PO_ADVANCE',
          paymentMode: 'WIRE_TRANSFER',
          currency: 'USD',
          exchangeRate: 85.0,
          inrEquivalent: 340000,
          totalAmount: 4000.0,
          status: 'PROCESSED',
          referenceNumber: 'UTR-TEST-123',
          bankName: 'Shinhan Bank',
        },
      ],
      totalCount: 1,
    }),
    getPaymentSummary: vi.fn().mockResolvedValue({
      totalVouchers: 1,
      draftCount: 0,
      processedCount: 1,
      cancelledCount: 0,
      poAdvanceCount: 1,
      singleInvoiceCount: 0,
      multiBatchCount: 0,
      advanceAdjCount: 0,
      totalInrEquivalent: 340000,
      unratedNonInrCount: 0,
      byCurrency: [{ currency: 'USD', count: 1, totalAmount: 4000, ratedInrEquivalent: 340000, unratedCount: 0 }],
    }),
    listCompanyBankAccounts: vi.fn().mockResolvedValue([
      {
        id: 'bank-1',
        bankName: 'Shinhan Bank',
        accountNumber: 'SHIN-001',
        branchName: 'Chennai',
        ifscCode: 'SHBK0000001',
        swiftCode: 'SHBKINBB',
        adCode: 'AD001',
        supportedCurrencies: 'USD,KRW',
        isDefault: true,
        isActive: true,
      },
    ]),
    saveCompanyBankAccount: vi.fn(),
    deleteCompanyBankAccount: vi.fn(),
    checkPOSameBankWarning: vi.fn().mockResolvedValue([]),
    confirmPayment: vi.fn(),
    cancelPayment: vi.fn(),
    updatePayment: vi.fn(),
    listApprovalBatches: vi.fn().mockResolvedValue([
      {
        id: 'batch-1',
        batchNumber: 'MAB/26-27/0001',
        batchMonth: 'November-2026',
        title: 'Monthly Import Payment Approval - November-2026',
        status: 'DRAFT',
        voucherCount: 2,
        processedCount: 0,
        draftCount: 2,
        invoiceCount: 3,
        supplierCount: 2,
        currencyTotals: [{ currency: 'USD', count: 1, totalAmount: 4000, ratedInrEquivalent: 0, unratedCount: 1 }],
      },
    ]),
    getApprovalBatchAnnexure: vi.fn().mockResolvedValue({
      batchId: 'batch-1',
      batchNumber: 'MAB/26-27/0001',
      batchMonth: 'November-2026',
      title: 'Monthly Import Payment Approval - November-2026',
      status: 'DRAFT',
      generatedDate: '2026-12-28',
      remitterCompany: 'INZI Controls - ICI',
      rows: [],
      supplierSubtotals: [
        {
          voucherId: 'v-1',
          voucherNumber: 'PAY/26-27/0001',
          voucherStatus: 'DRAFT',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          currency: 'USD',
          invoiceCount: 2,
          totalGrossAmount: 4000,
          totalNetAmount: 4000,
          beneficiarySwift: '',
          missingSwiftWarning: true,
        },
      ],
      currencyTotals: [{ currency: 'USD', count: 1, totalAmount: 4000, ratedInrEquivalent: 0, unratedCount: 1 }],
      preparedBy: 'admin',
      checkedBy: 'Finance Manager',
      approvedBy: 'Authorized Signatory',
    }),
    approveApprovalBatch: vi.fn(),
    cancelApprovalBatch: vi.fn(),
    createApprovalBatch: vi.fn(),
    listInvoiceCandidates: vi.fn().mockResolvedValue([
      {
        invoiceId: 'inv-1',
        shipmentId: 'ship-1',
        supplierId: 'sup-1',
        supplierName: 'Precision Engineering Ltd',
        invoiceNumber: 'INV-2026-001',
        invoiceDate: '2026-11-15',
        currency: 'USD',
        grossAmount: 5000.0,
        alreadyPaid: 0.0,
        pendingBalance: 5000.0,
        paymentTerm: 'Net 30 Days',
        dueDate: '2026-12-15',
        daysOverdue: 0,
        isOverdue: false,
      },
    ]),
    createPayment: vi.fn(),
    getPayment: vi.fn().mockResolvedValue({
      id: 'pay-1',
      voucherNumber: 'PAY/26-27/0001',
      paymentDate: '2026-11-20',
      supplierId: 'sup-1',
      supplierName: 'Precision Engineering Ltd',
      paymentType: 'PO_ADVANCE',
      paymentMode: 'WIRE_TRANSFER',
      currency: 'USD',
      exchangeRate: 85.0,
      inrEquivalent: 340000,
      totalAmount: 4000.0,
      status: 'PROCESSED',
      referenceNumber: 'UTR-TEST-123',
      bankName: 'Shinhan Bank',
      bankChargesAmount: 0,
      beneficiaryName: 'Precision Engineering Ltd',
      beneficiaryBank: 'Deutsche Bank',
      beneficiaryAccount: 'DE89-001',
      beneficiarySwift: '',
      beneficiaryIban: '',
      allocations: [
        {
          id: 'al-1',
          paymentId: 'pay-1',
          poNumber: 'PO-2026-001',
          milestoneName: '40% Advance',
          grossAmount: 4000,
          advanceAdjusted: 0,
          deductions: 0,
          netPaidAmount: 4000,
        },
      ],
    }),
    listAllPaymentsForRegister: vi.fn().mockResolvedValue([]),
    listPaymentAttachments: vi.fn().mockResolvedValue([]),
    savePaymentAttachmentBase64: vi.fn(),
    readPaymentAttachmentBase64: vi.fn(),
    deletePaymentAttachment: vi.fn(),
    getAdvanceReconciliation: vi.fn().mockResolvedValue([
      {
        poId: 'po-1',
        poNumber: 'PO-2026-001',
        poDate: '2026-11-20',
        supplierId: 'sup-1',
        supplierName: 'Precision Engineering Ltd',
        currency: 'USD',
        poTotalAmount: 10000.0,
        advancePaidAmount: 4000.0,
        totalInvoicedAmount: 4800.0,
        varianceAmount: -800.0,
        varianceType: 'OVER_INVOICED',
        reconciliationStatus: 'PARTIALLY_RECONCILED',
        invoices: [
          {
            invoiceId: 'inv-1',
            invoiceNumber: 'INV-2026-001',
            invoiceDate: '2026-11-15',
            invoiceValue: 4800.0,
            currency: 'USD',
            advanceAllocated: 4000.0,
            directPaid: 0.0,
            balanceRemaining: 800.0,
            status: 'PENDING_BALANCE',
          },
        ],
      },
    ]),
    linkInvoiceToPO: vi.fn(),
    getMaterialTracking: vi.fn().mockResolvedValue({
      items: [
        {
          poLineItemId: 'pli-1',
          poId: 'po-1',
          poNumber: 'PO-2026-001',
          poDate: '2026-11-20',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          currency: 'USD',
          partNumber: 'MCU-X86',
          itemDescription: 'Industrial MCU',
          unit: 'NOS',
          unitPrice: 50.0,
          orderedQuantity: 100.0,
          orderedAmount: 5000.0,
          advancePaidPercentage: 40.0,
          advancePaidQuantity: 40.0,
          receivedQuantity: 30.0,
          pendingQuantity: 70.0,
          advancePaidPendingQuantity: 10.0,
          advanceLockedCapital: 500.0,
          fulfillmentStatus: 'PARTIALLY_RECEIVED',
        },
      ],
      summary: {
        totalPoTracked: 1,
        totalItemsTracked: 1,
        totalAdvanceCapitalLocked: 500.0,
        totalPendingQuantity: 70.0,
        totalAdvancePendingQuantity: 10.0,
        delayedItemsCount: 0,
      },
    }),
    recordMaterialReceipt: vi.fn(),
    generatePaymentAnnexure: vi.fn(),
    getFEMAPaymentAgingMonitor: vi.fn().mockResolvedValue({
      asOfDate: '2026-12-28',
      overdueInvoiceCount: 1,
      dueSoonInvoiceCount: 0,
      onTrackInvoiceCount: 1,
      openAdvanceCount: 1,
      invoices: [
        {
          shipmentId: 'shp-fema-1',
          invoiceNumber: 'INV-FEMA-001',
          invoiceDate: '2026-10-01',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          currency: 'USD',
          invoiceValue: 2000,
          paidAmount: 0,
          pendingAmount: 2000,
          shipmentStatus: 'delivered',
          defaultTermsDays: 30,
          contractDueDate: '2026-11-01',
          effectiveDueDate: '2026-11-01',
          dueDateSource: 'CONTRACT',
          daysUntilDue: -57,
          agingBucket: 'OVERDUE',
        },
      ],
      openAdvances: [
        {
          paymentId: 'pay-1',
          voucherNumber: 'PAY/26-27/0001',
          paymentDate: '2026-11-20',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          poId: 'po-1',
          poNumber: 'PO-2026-001',
          currency: 'USD',
          advancePaid: 4000,
          advanceAdjusted: 0,
          unadjustedAdvance: 4000,
          daysSinceAdvance: 38,
          adBankName: 'Shinhan Bank',
          hasLinkedShipment: false,
          hasBoe: false,
        },
      ],
    }),
    getForexGainLossReport: vi.fn().mockResolvedValue({
      voucherCount: 1,
      ratedWithBoeCount: 1,
      missingBoeRateCount: 0,
      totalBookedInr: 84000,
      totalPaidInr: 83000,
      totalGainInr: 1000,
      totalLossInr: 0,
      netForexDiff: 1000,
      vouchers: [
        {
          paymentId: 'pay-fx-1',
          voucherNumber: 'PAY/26-27/0009',
          paymentDate: '2026-12-10',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          currency: 'USD',
          status: 'PROCESSED',
          paymentBankRate: 83,
          totalPaidFc: 1000,
          totalBookedInr: 84000,
          totalPaidInr: 83000,
          netForexDiff: 1000,
          gainInr: 1000,
          lossInr: 0,
          missingBoeRateCount: 0,
          allocations: [],
        },
      ],
    }),
  },
}));

describe('Purchase Orders, Payments & Advance Tracking Module', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders PurchaseOrdersPage with PO listing and advance terms indicators', async () => {
    render(
      <AuthProvider>
        <MemoryRouter>
          <PurchaseOrdersPage />
        </MemoryRouter>
      </AuthProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Purchase Orders & Advance Terms')).toBeInTheDocument();
      expect(screen.getByText('PO-2026-001')).toBeInTheDocument();
      expect(screen.getByText('Precision Engineering Ltd')).toBeInTheDocument();
      expect(screen.getAllByText('40-40-20').length).toBeGreaterThan(0);
    });
  });

  it('renders PaymentsPage with vouchers and Process Payment trigger', async () => {
    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Payments & Annexure Generator')).toBeInTheDocument();
      expect(screen.getByText('PAY/26-27/0001')).toBeInTheDocument();
      expect(screen.getByText('PO ADVANCE')).toBeInTheDocument();
      expect(screen.getByText('Shinhan Bank')).toBeInTheDocument();
    });
  });

  it('renders real Draft/Cancelled statuses, hides Confirm/Cancel without payment.approve, and avoids fake UTR', async () => {
    vi.mocked(paymentPOService.listPayments).mockResolvedValueOnce({
      items: [
        {
          id: 'pay-d1',
          voucherNumber: 'PAY/26-27/0002',
          paymentDate: '2026-11-21',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          paymentType: 'SINGLE_INVOICE',
          paymentMode: 'TT',
          currency: 'USD',
          exchangeRate: 1.0,
          totalAmount: 1500,
          status: 'DRAFT',
          referenceNumber: '',
          bankName: 'Citi Bank',
        } as never,
        {
          id: 'pay-c1',
          voucherNumber: 'PAY/26-27/0003',
          paymentDate: '2026-11-22',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          paymentType: 'SINGLE_INVOICE',
          paymentMode: 'TT',
          currency: 'USD',
          exchangeRate: 85.0,
          inrEquivalent: 85000,
          totalAmount: 1000,
          status: 'CANCELLED',
          cancelReason: 'Wrong amount',
          referenceNumber: 'UTR-CXL',
          bankName: 'Citi Bank',
        } as never,
      ],
      totalCount: 2,
      page: 1,
      pageSize: 25,
    });

    vi.mocked(securityService.getMySession).mockResolvedValueOnce({
      sessionId: 's-op',
      userId: 'op1',
      username: 'operator1',
      role: 'operator',
      permissions: ['data.read', 'data.write'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    });

    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Draft')).toBeInTheDocument();
      expect(screen.getByText('Cancelled')).toBeInTheDocument();
      expect(screen.getByText('FX rate pending')).toBeInTheDocument();
    });

    // Operator without payment.approve must NOT see Confirm or Cancel buttons
    expect(screen.queryByRole('button', { name: /^Confirm$/i })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Cancel$/i })).not.toBeInTheDocument();

    // Open Process Payment modal: UTR must be empty (not UTR-...), Save as Draft visible, Confirm & Record hidden
    fireEvent.click(screen.getByRole('button', { name: /Process Payment/i }));
    await waitFor(() => {
      expect(screen.getByText('Save as Draft')).toBeInTheDocument();
    });
    expect(screen.queryByText('Confirm & Record Payment')).not.toBeInTheDocument();
    expect(screen.getByPlaceholderText('Optional for Draft')).toHaveValue('');
  });

  it('switches to Monthly Approval Batches tab and opens Batch Annexure with Missing SWIFT badge', async () => {
    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    const batchesTab = await screen.findByRole('tab', { name: /Monthly Approval Batches/i });
    fireEvent.mouseDown(batchesTab);
    fireEvent.click(batchesTab);

    await waitFor(() => {
      expect(screen.getByText('MAB/26-27/0001')).toBeInTheDocument();
    });

    fireEvent.click(screen.getByRole('button', { name: /Batch Annexure/i }));

    await waitFor(() => {
      expect(screen.getByText(/Monthly Payment Approval Batch — MAB\/26-27\/0001/i)).toBeInTheDocument();
      expect(screen.getByText('Missing SWIFT')).toBeInTheDocument();
    });
  });

  it('opens PaymentDetailDrawer on voucher click and shows Beneficiary Missing SWIFT warning + Currency Lock in ProcessPaymentDialog', async () => {
    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    const voucherBtn = await screen.findByRole('button', { name: 'PAY/26-27/0001' });
    fireEvent.click(voucherBtn);

    await waitFor(() => {
      expect(screen.getByText('Voucher PAY/26-27/0001')).toBeInTheDocument();
      expect(screen.getByText(/Remittance Documents \(0\)/i)).toBeInTheDocument();
    });
    fireEvent.click(screen.getAllByRole('button', { name: /^Close$/i })[0]!);

    fireEvent.click(screen.getByRole('button', { name: /Process Payment/i }));
    await waitFor(() => {
      expect(screen.getByText(/Missing SWIFT \/ Account/i)).toBeInTheDocument();
      expect(screen.getByText('Currency Lock:')).toBeInTheDocument();
    });
  });

  it('renders AdvanceReconciliationPage with variance highlighting and material tracking', async () => {
    render(
      <AuthProvider>
        <MemoryRouter>
          <AdvanceReconciliationPage />
        </MemoryRouter>
      </AuthProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Advance Reconciliation & Material Tracker')).toBeInTheDocument();
      expect(screen.getByText('PO-2026-001')).toBeInTheDocument();
      expect(screen.getByText(/Balance Due: -USD 800.00/)).toBeInTheDocument();
    });
  });

  it('opens PurchaseOrdersPage delete confirmation dialog: Cancel does not delete, Confirm deletes once', async () => {
    vi.mocked(paymentPOService.listPurchaseOrders).mockResolvedValue({
      items: [
        {
          id: 'po-del-1',
          poNumber: 'PO-2026-DEL',
          poDate: '2026-11-25',
          supplierId: 'sup-1',
          supplierName: 'Precision Engineering Ltd',
          currency: 'USD',
          paymentTermsPreset: '100_ADVANCE',
          totalAmount: 2500,
          totalPaid: 0,
          advanceRequired: 2500,
          advancePaid: 0,
          advanceBalance: 2500,
          status: 'OPEN',
        } as never,
      ],
      totalCount: 1,
      page: 1,
      pageSize: 20,
    });
    vi.mocked(paymentPOService.deletePurchaseOrder).mockResolvedValue(undefined as never);

    render(
      <AuthProvider>
        <MemoryRouter>
          <PurchaseOrdersPage />
        </MemoryRouter>
      </AuthProvider>
    );

    const delBtn = await screen.findByRole('button', { name: /Delete purchase order PO-2026-DEL/i });
    expect(delBtn).toHaveAttribute('title', 'Delete PO-2026-DEL');

    // Open dialog and click Cancel -> deletePurchaseOrder must NOT be called
    fireEvent.click(delBtn);
    expect(await screen.findByText('Delete Purchase Order?')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => {
      expect(screen.queryByText('Delete Purchase Order?')).not.toBeInTheDocument();
    });
    expect(paymentPOService.deletePurchaseOrder).not.toHaveBeenCalled();

    // Reopen dialog and click Delete Purchase Order -> deletePurchaseOrder called once
    fireEvent.click(screen.getByRole('button', { name: /Delete purchase order PO-2026-DEL/i }));
    expect(await screen.findByText('Delete Purchase Order?')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Delete Purchase Order' }));

    await waitFor(() => {
      expect(paymentPOService.deletePurchaseOrder).toHaveBeenCalledTimes(1);
      expect(paymentPOService.deletePurchaseOrder).toHaveBeenCalledWith('po-del-1');
    });
  });

  it('switches to FEMA / Due-Date Aging and Forex Gain / Loss tabs and shows Phase 4 data', async () => {
    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    const femaTab = await screen.findByRole('tab', { name: /FEMA \/ Due-Date Aging/i });
    fireEvent.mouseDown(femaTab);
    fireEvent.click(femaTab);

    await waitFor(() => {
      expect(screen.getByText(/Oct 2026 RBI FEMA Import Rules/i)).toBeInTheDocument();
      expect(screen.getByText('INV-FEMA-001')).toBeInTheDocument();
      expect(screen.getByText('PO-2026-001')).toBeInTheDocument();
    });

    const forexTab = screen.getByRole('tab', { name: /Forex Gain \/ Loss/i });
    fireEvent.mouseDown(forexTab);
    fireEvent.click(forexTab);

    await waitFor(() => {
      expect(screen.getByText('PAY/26-27/0009')).toBeInTheDocument();
      expect(screen.getByText(/Gain \+/)).toBeInTheDocument();
    });
  });

  it('requires confirmation before deleting an AD bank account', async () => {
    vi.mocked(paymentPOService.deleteCompanyBankAccount).mockResolvedValue(undefined as never);

    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    const banksBtn = await screen.findByRole('button', { name: /AD Banks/i });
    fireEvent.click(banksBtn);

    const delBankBtn = await screen.findByRole('button', { name: 'Delete Shinhan Bank' });
    fireEvent.click(delBankBtn);

    expect(await screen.findByText('Remove Corporate AD Bank Account?')).toBeInTheDocument();
    expect(paymentPOService.deleteCompanyBankAccount).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => {
      expect(screen.queryByText('Remove Corporate AD Bank Account?')).not.toBeInTheDocument();
    });
    expect(paymentPOService.deleteCompanyBankAccount).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Delete Shinhan Bank' }));
    expect(await screen.findByText('Remove Corporate AD Bank Account?')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Remove Bank' }));

    await waitFor(() => {
      expect(paymentPOService.deleteCompanyBankAccount).toHaveBeenCalledTimes(1);
      expect(paymentPOService.deleteCompanyBankAccount).toHaveBeenCalledWith('bank-1');
    });
  });

  it('requires confirmation before deleting a remittance attachment in PaymentDetailDrawer', async () => {
    vi.mocked(paymentPOService.listPaymentAttachments).mockResolvedValueOnce([
      {
        id: 'att-1',
        paymentId: 'pay-1',
        docType: 'SWIFT_MT103',
        fileName: 'MT103_TEST.pdf',
        filePath: 'payments/pay-1/MT103_TEST.pdf',
        mimeType: 'application/pdf',
        fileSize: 2048,
        uploadedBy: 'admin',
        uploadedAt: '2026-11-20T10:00:00Z',
      },
    ]);
    vi.mocked(paymentPOService.deletePaymentAttachment).mockResolvedValue(undefined as never);

    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    const voucherBtn = await screen.findByRole('button', { name: 'PAY/26-27/0001' });
    fireEvent.click(voucherBtn);

    const delAttBtn = await screen.findByRole('button', { name: 'Delete MT103_TEST.pdf' });
    fireEvent.click(delAttBtn);

    expect(await screen.findByText('Delete Remittance Attachment?')).toBeInTheDocument();
    expect(paymentPOService.deletePaymentAttachment).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => {
      expect(screen.queryByText('Delete Remittance Attachment?')).not.toBeInTheDocument();
    });
    expect(paymentPOService.deletePaymentAttachment).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Delete MT103_TEST.pdf' }));
    expect(await screen.findByText('Delete Remittance Attachment?')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Delete Attachment' }));

    await waitFor(() => {
      expect(paymentPOService.deletePaymentAttachment).toHaveBeenCalledTimes(1);
      expect(paymentPOService.deletePaymentAttachment).toHaveBeenCalledWith('att-1');
    });
  });

  it('excludes Sample shipments by default in ProcessPaymentDialog and guards Select All when toggled on', async () => {
    const normalInv = {
      invoiceId: 'inv-normal',
      shipmentId: 'ship-normal',
      supplierId: 'sup-1',
      supplierName: 'Precision Engineering Ltd',
      invoiceNumber: 'INV-NORMAL-01',
      invoiceDate: '2026-11-15',
      currency: 'USD',
      grossAmount: 5000,
      alreadyPaid: 0,
      draftReserved: 0,
      advanceAdjusted: 0,
      pendingBalance: 5000,
      paymentTerm: 'Net 30 Days',
      dueDate: '2026-12-15',
      daysOverdue: 0,
      isOverdue: false,
      goodsCategory: 'Parts',
      isPaymentExcluded: false,
    };
    const sampleInv = {
      invoiceId: 'inv-sample',
      shipmentId: 'ship-sample',
      supplierId: 'sup-1',
      supplierName: 'Precision Engineering Ltd',
      invoiceNumber: 'INV-SAMPLE-01',
      invoiceDate: '2026-11-16',
      currency: 'USD',
      grossAmount: 250,
      alreadyPaid: 0,
      draftReserved: 0,
      advanceAdjusted: 0,
      pendingBalance: 250,
      paymentTerm: 'Net 30 Days',
      dueDate: '2026-12-16',
      daysOverdue: 0,
      isOverdue: false,
      goodsCategory: 'Sample',
      isPaymentExcluded: true,
      exclusionReason: 'Category: Sample',
    };

    vi.mocked(paymentPOService.listInvoiceCandidates).mockImplementation(async (_supId, includeExcluded) =>
      includeExcluded ? [normalInv, sampleInv] : [normalInv],
    );

    render(
      <AuthProvider>
        <MemoryRouter>
          <PaymentsPage />
        </MemoryRouter>
      </AuthProvider>
    );

    fireEvent.click(await screen.findByRole('button', { name: /Process Payment/i }));

    await waitFor(() => {
      expect(paymentPOService.listInvoiceCandidates).toHaveBeenCalledWith('sup-1', false);
    });
    expect(await screen.findByText('INV-NORMAL-01')).toBeInTheDocument();
    expect(screen.queryByText('INV-SAMPLE-01')).not.toBeInTheDocument();

    // Toggle on "Show excluded / Sample shipments"
    const toggle = screen.getByLabelText(/Show excluded \/ Sample shipments/i);
    fireEvent.click(toggle);

    await waitFor(() => {
      expect(paymentPOService.listInvoiceCandidates).toHaveBeenCalledWith('sup-1', true);
    });
    expect(await screen.findByText('INV-SAMPLE-01')).toBeInTheDocument();
    expect(screen.getByText('Category: Sample')).toBeInTheDocument();

    // Select All must skip excluded sample shipments
    fireEvent.click(screen.getByRole('button', { name: 'Select All' }));
    const normalCheckbox = screen.getByLabelText('Select invoice INV-NORMAL-01') as HTMLInputElement;
    const sampleCheckbox = screen.getByLabelText('Select invoice INV-SAMPLE-01') as HTMLInputElement;
    expect(normalCheckbox.checked).toBe(true);
    expect(sampleCheckbox.checked).toBe(false);

    // Operator can manually select the sample invoice
    fireEvent.click(sampleCheckbox);
    expect(sampleCheckbox.checked).toBe(true);

    // Toggling off hides and clears the sample invoice while keeping the normal invoice selected
    fireEvent.click(toggle);
    await waitFor(() => {
      expect(screen.queryByText('INV-SAMPLE-01')).not.toBeInTheDocument();
    });
    expect((screen.getByLabelText('Select invoice INV-NORMAL-01') as HTMLInputElement).checked).toBe(true);
  });
});
