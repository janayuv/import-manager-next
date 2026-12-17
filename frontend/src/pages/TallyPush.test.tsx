import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AppShell } from '@/components/layout/AppShell';
import { ReconciledBOEPage } from '@/pages/ReconciledBOEPage';
import { TallyPushPage } from '@/pages/TallyPushPage';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import { boeSummaryService } from '@/services/boe-service';
import {
  tallyService,
  type TallyPushQueueRow,
  type TallySafetyReport,
  type TallySettings,
  type TallyShipmentPreviews,
} from '@/services/tally-service';

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
  },
}));

vi.mock('@/contexts/AuthContext', () => ({
  useAuth: vi.fn(),
  useOptionalAuth: () => null,
}));

vi.mock('@/components/gmail/GmailAgentBridge', () => ({
  GmailAgentBridge: () => null,
}));

vi.mock('@/services/gmail-agent-service', () => ({
  gmailAgentService: {
    getPendingCount: vi.fn().mockResolvedValue({ needsActionTotal: 0 }),
  },
}));

vi.mock('@/services/insurance-service', () => ({
  insuranceService: {
    getOverdueCount: vi.fn().mockResolvedValue(0),
  },
}));

vi.mock('@/services/company-service', () => ({
  companyService: {
    listCompanies: vi.fn().mockResolvedValue([]),
    getActiveCompany: vi.fn().mockResolvedValue(null),
  },
}));

vi.mock('@/contexts/CompanyContext', () => ({
  useCompany: vi.fn(),
}));

vi.mock('@/services/boe-service', () => ({
  boeService: {
    list: vi.fn().mockResolvedValue([]),
  },
  boeSummaryService: {
    list: vi.fn().mockResolvedValue([]),
    getById: vi.fn(),
    updateStatus: vi.fn(),
    delete: vi.fn(),
  },
  boeEntryService: {
    loadShipmentContext: vi.fn(),
    loadCalculationContext: vi.fn(),
    previewCalculation: vi.fn(),
    saveCalculation: vi.fn(),
  },
}));

vi.mock('@/services/tally-service', () => ({
  tallyService: {
    getSettings: vi.fn(),
    listEligibleShipments: vi.fn(),
    previewShipmentVouchers: vi.fn(),
    runSafetyCheck: vi.fn(),
    exportVoucherXml: vi.fn(),
    pushVoucher: vi.fn(),
    pushBothVouchers: vi.fn(),
    verifyPushStatus: vi.fn(),
    resetPushLock: vi.fn(),
    listPushLogs: vi.fn(),
    isPushInProgress: vi.fn(),
  },
}));

const baseSettings: TallySettings = {
  id: 1,
  serverUrl: 'http://localhost:9000',
  tallyCompanyName: 'Acme Imports Pvt Ltd - Tally',
  tallyCompanyGuid: 'guid-tally-999',
  tallyLockDate: '2026-03-31',
  invoiceVoucherType: 'Purchase',
  boeVoucherType: 'Import Purchases',
  defaultPurchaseLedger: 'Raw Materials - Imported',
  igstLedger: 'IGST Receivable (IMPORT)',
  customsDutyLedger: 'Customs Duty Paid(Raw Matl)',
  customsAdvanceLedger: 'Customs Duty Advance',
  boeRefPrefix: '',
  invoiceSupplierRefType: 'New Ref',
  boeAdvanceRefType: 'New Ref',
  readTimeoutSec: 10,
  writeTimeoutSec: 15,
  livePushEnabled: false,
  lastSyncedAt: '2026-12-16T10:00:00Z',
  updatedAt: '2026-12-16T10:00:00Z',
  updatedBy: 'admin',
};

const queueFixtures: TallyPushQueueRow[] = [
  {
    shipmentId: 'SHP-READY-1',
    boeId: 'boe-1',
    boeCalcId: 'calc-1',
    supplierId: 'sup-1',
    supplierName: 'Korea Steel Co., Ltd.',
    supplierShortName: 'KOREA STEEL',
    invoiceNumber: 'CNF-2610-03',
    invoiceDate: '2026-10-08',
    invoiceCurrency: 'KRW',
    invoiceValue: 20791296,
    goodsCategory: 'Raw Materials',
    beNumber: '4808561',
    beDate: '2026-11-02',
    deliveryDate: '2026-11-05',
    invoiceAmountInr: 1507369,
    customsDutyTotalInr: 325293,
    eligible: true,
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    invoiceStatus: '',
    invoiceVoucherNumber: '',
    invoiceLogId: '',
    boeStatus: '',
    boeVoucherNumber: '',
    boeLogId: '',
    changedAfterPush: false,
    invoiceChangedAfterPush: false,
    boeChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    shipmentId: 'SHP-AWAIT-2',
    boeId: '',
    boeCalcId: '',
    supplierId: 'sup-2',
    supplierName: 'Beta Trading',
    supplierShortName: 'BETA',
    invoiceNumber: 'INV-AWAIT-2',
    invoiceDate: '2026-10-12',
    invoiceCurrency: 'USD',
    invoiceValue: 5000,
    goodsCategory: 'Spares',
    beNumber: '',
    beDate: '',
    deliveryDate: '',
    invoiceAmountInr: 0,
    customsDutyTotalInr: 0,
    eligible: false,
    eligibilityBadge: 'Awaiting BOE Data',
    ineligibleReason: 'Awaiting BOE Data',
    invoiceStatus: '',
    invoiceVoucherNumber: '',
    invoiceLogId: '',
    boeStatus: '',
    boeVoucherNumber: '',
    boeLogId: '',
    changedAfterPush: false,
    invoiceChangedAfterPush: false,
    boeChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    shipmentId: 'SHP-BCD-3',
    boeId: 'boe-3',
    boeCalcId: 'calc-3',
    supplierId: 'sup-3',
    supplierName: 'Gamma Exports',
    supplierShortName: 'GAMMA',
    invoiceNumber: 'INV-BCD-3',
    invoiceDate: '2026-10-15',
    invoiceCurrency: 'USD',
    invoiceValue: 10000,
    goodsCategory: 'Raw Materials',
    beNumber: '9911223',
    beDate: '2026-11-01',
    deliveryDate: '2026-11-04',
    invoiceAmountInr: 850000,
    customsDutyTotalInr: 120000,
    eligible: false,
    eligibilityBadge: 'BCD override',
    ineligibleReason: 'BCD override',
    invoiceStatus: '',
    invoiceVoucherNumber: '',
    invoiceLogId: '',
    boeStatus: '',
    boeVoucherNumber: '',
    boeLogId: '',
    changedAfterPush: false,
    invoiceChangedAfterPush: false,
    boeChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    shipmentId: 'SHP-PENDING-XML-4',
    boeId: 'boe-4',
    boeCalcId: 'calc-4',
    supplierId: 'sup-1',
    supplierName: 'Korea Steel Co., Ltd.',
    supplierShortName: 'KOREA STEEL',
    invoiceNumber: 'INV-XML-4',
    invoiceDate: '2026-10-18',
    invoiceCurrency: 'USD',
    invoiceValue: 8000,
    goodsCategory: 'Raw Materials',
    beNumber: '5511223',
    beDate: '2026-11-02',
    deliveryDate: '2026-11-06',
    invoiceAmountInr: 680000,
    customsDutyTotalInr: 95000,
    eligible: true,
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    invoiceStatus: 'XML_EXPORTED',
    invoiceVoucherNumber: '',
    invoiceLogId: 'log-xml-4',
    boeStatus: '',
    boeVoucherNumber: '',
    boeLogId: '',
    changedAfterPush: false,
    invoiceChangedAfterPush: false,
    boeChangedAfterPush: false,
    driftDiffs: [],
  },
  {
    shipmentId: 'SHP-PUSHED-5',
    boeId: 'boe-5',
    boeCalcId: 'calc-5',
    supplierId: 'sup-1',
    supplierName: 'Korea Steel Co., Ltd.',
    supplierShortName: 'KOREA STEEL',
    invoiceNumber: 'INV-PUSH-5',
    invoiceDate: '2026-10-20',
    invoiceCurrency: 'USD',
    invoiceValue: 12000,
    goodsCategory: 'Raw Materials',
    beNumber: '6611223',
    beDate: '2026-11-03',
    deliveryDate: '2026-11-07',
    invoiceAmountInr: 1020000,
    customsDutyTotalInr: 180000,
    eligible: true,
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    invoiceStatus: 'PUSHED',
    invoiceVoucherNumber: 'PUR-401',
    invoiceLogId: 'log-push-5-inv',
    boeStatus: 'UNKNOWN',
    boeVoucherNumber: '',
    boeLogId: 'log-unk-5-boe',
    changedAfterPush: true,
    invoiceChangedAfterPush: true,
    boeChangedAfterPush: false,
    driftDiffs: [
      {
        entryKind: 'INVOICE',
        field: 'invoiceAmountInr',
        pushedValue: '1000000',
        currentValue: '1020000',
      },
    ],
  },
  {
    shipmentId: 'SHP-INCIDENT-6',
    boeId: 'boe-6',
    boeCalcId: 'calc-6',
    supplierId: 'sup-1',
    supplierName: 'Korea Steel Co., Ltd.',
    supplierShortName: 'KOREA STEEL',
    invoiceNumber: 'INV-INC-6',
    invoiceDate: '2026-10-22',
    invoiceCurrency: 'USD',
    invoiceValue: 9000,
    goodsCategory: 'Raw Materials',
    beNumber: '7711223',
    beDate: '2026-11-04',
    deliveryDate: '2026-11-08',
    invoiceAmountInr: 765000,
    customsDutyTotalInr: 110000,
    eligible: true,
    eligibilityBadge: 'Ready',
    ineligibleReason: '',
    invoiceStatus: 'INCIDENT',
    invoiceVoucherNumber: 'PUR-999',
    invoiceLogId: 'log-inc-6-inv',
    boeStatus: 'FAILED',
    boeVoucherNumber: '',
    boeLogId: 'log-fail-6-boe',
    changedAfterPush: false,
    invoiceChangedAfterPush: false,
    boeChangedAfterPush: false,
    driftDiffs: [],
  },
];

function makePreviewFixture(overrides: Partial<TallyShipmentPreviews> = {}): TallyShipmentPreviews {
  return {
    shipmentId: 'SHP-READY-1',
    eligible: true,
    ineligibleReason: '',
    invoice: {
      entryKind: 'INVOICE',
      shipmentId: 'SHP-READY-1',
      boeId: 'boe-1',
      boeCalcId: 'calc-1',
      voucherType: 'Purchase',
      voucherDate: '2026-11-05',
      missingDeliveryDate: false,
      primaryRefNo: 'CNF-2610-03/08.10.26',
      boeRefNo: '4808561/02.11.26',
      refType: 'New Ref',
      partyLedgerName: 'Korea Steel Co., Ltd.',
      invoiceNumber: 'CNF-2610-03',
      invoiceDateNormalized: '2026-10-08',
      beNumber: '4808561',
      beDateNormalized: '2026-11-02',
      portCode: 'INMAA1',
      totalAmountInr: 1507369,
      totalDrInr: 1507369,
      totalCrInr: 1507369,
      narration:
        'Being Raw Materials Cleared KOREA STEEL Inv No: CNF-2610-03/08.10.26 KRW :20791296 Exch Rate:7.25/100 Bill of Entry No: 4808561/02.11.26 Customs Duty Paid: Rs.325293',
      remoteId: 'IMPMGR-comp-1-SHP-READY-1-INVOICE',
      sourceHash: 'hash-inv-1',
      sourceInputs: {
        invoiceAmountInr: 1507369,
        igstInr: 325293,
        customsDutyPaidInr: 0,
        grandTotalInr: 325293,
        invoiceNumber: 'CNF-2610-03',
        normalizedInvoiceDate: '2026-10-08',
        beNumber: '4808561',
        normalizedBeDate: '2026-11-02',
        boeCalcId: 'calc-1',
      },
      lines: [
        {
          ledger: 'Korea Steel Co., Ltd.',
          refNo: 'CNF-2610-03/08.10.26',
          refType: 'New Ref',
          drCr: 'Cr',
          amountInr: 1507369,
          amountLabel: '1507369',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: true,
        },
        {
          ledger: 'Raw Materials - Imported',
          refNo: 'CNF-2610-03/08.10.26',
          refType: '',
          drCr: 'Dr',
          amountInr: 1507369,
          amountLabel: '1507369',
          omittedInXml: false,
          isBillwiseOn: false,
          isPartyLedger: false,
        },
      ],
      invoiceValueMismatchWarning:
        'Shipment invoice value (20791296.00) differs from customs-assessed invoice total (20790000.00)',
      warnings: [
        'Shipment invoice value (20791296.00) differs from customs-assessed invoice total (20790000.00)',
      ],
    },
    boe: {
      entryKind: 'BOE',
      shipmentId: 'SHP-READY-1',
      boeId: 'boe-1',
      boeCalcId: 'calc-1',
      voucherType: 'Import Purchases',
      voucherDate: '2026-11-05',
      missingDeliveryDate: false,
      primaryRefNo: 'CNF-2610-03/08.10.26',
      boeRefNo: '4808561/02.11.26',
      refType: 'New Ref',
      partyLedgerName: '',
      invoiceNumber: 'CNF-2610-03',
      invoiceDateNormalized: '2026-10-08',
      beNumber: '4808561',
      beDateNormalized: '2026-11-02',
      portCode: 'INMAA1',
      totalAmountInr: 325293,
      totalDrInr: 325293,
      totalCrInr: 325293,
      narration:
        'Being Custom Duty Paid KOREA STEEL Inv No:CNF-2610-03/08.10.26 Bill of Entry No 4808561/02.11.26 Rs.325293',
      remoteId: 'IMPMGR-comp-1-SHP-READY-1-BOE',
      sourceHash: 'hash-boe-1',
      sourceInputs: {
        invoiceAmountInr: 1507369,
        igstInr: 325293,
        customsDutyPaidInr: 0,
        grandTotalInr: 325293,
        invoiceNumber: 'CNF-2610-03',
        normalizedInvoiceDate: '2026-10-08',
        beNumber: '4808561',
        normalizedBeDate: '2026-11-02',
        boeCalcId: 'calc-1',
      },
      lines: [
        {
          ledger: 'IGST Receivable (IMPORT)',
          refNo: 'CNF-2610-03/08.10.26',
          refType: '',
          drCr: 'Dr',
          amountInr: 325293,
          amountLabel: '325293',
          omittedInXml: false,
          isBillwiseOn: false,
          isPartyLedger: false,
        },
        {
          ledger: 'Customs Duty Paid(Raw Matl)',
          refNo: 'CNF-2610-03/08.10.26',
          refType: '',
          drCr: 'Dr',
          amountInr: 0,
          amountLabel: '0 (omitted in XML)',
          omittedInXml: true,
          isBillwiseOn: false,
          isPartyLedger: false,
        },
        {
          ledger: 'Customs Duty Advance',
          refNo: '4808561/02.11.26',
          refType: 'New Ref',
          drCr: 'Cr',
          amountInr: 325293,
          amountLabel: '325293',
          omittedInXml: false,
          isBillwiseOn: true,
          isPartyLedger: false,
        },
      ],
      invoiceValueMismatchWarning: '',
      warnings: [],
    },
    invoiceError: '',
    boeError: '',
    logs: [],
    ...overrides,
  };
}

function passingSafetyReport(entryKind = 'INVOICE', livePushEnabled = true): TallySafetyReport {
  return {
    shipmentId: 'SHP-READY-1',
    entryKind,
    canPush: livePushEnabled,
    canExportXml: true,
    livePushEnabled,
    booksPeriodVerified: true,
    checks: [
      {
        id: 'local_lock_and_eligibility',
        name: 'Local Lock & Eligibility',
        status: 'PASS',
        passed: true,
        message: 'Shipment eligible and no active push lock',
      },
      {
        id: 'math_inputs_and_books_period',
        name: 'Math, Inputs & Books Period',
        status: 'PASS',
        passed: true,
        message: 'Math, dates, lock date, and BooksFrom period verified',
      },
      {
        id: 'loaded_company_guid',
        name: 'Loaded Tally Company Match',
        status: 'PASS',
        passed: true,
        message: 'Matched loaded company by GUID',
      },
      {
        id: 'live_masters_and_billwise',
        name: 'Live Masters & Bill-wise Check',
        status: 'PASS',
        passed: true,
        message: 'Verified ledgers and voucher type in Tally',
      },
      {
        id: 'live_duplicate_check',
        name: 'Live Tally Duplicate Check',
        status: 'PASS',
        passed: true,
        message: 'No duplicate voucher found in Tally',
      },
    ],
    blockingReasons: livePushEnabled
      ? []
      : ['Live Tally push is disabled (Phase 1a mode)'],
    warnings: [],
  };
}

function setupDefaultMocks() {
  vi.mocked(useAuth).mockReturnValue({
    loading: false,
    setupStatus: null,
    session: {
      sessionId: 'sess-1',
      userId: 'u-admin',
      username: 'admin',
      role: 'administrator',
      permissions: ['data.read', 'data.write', 'tally.push'],
      rememberMe: false,
      createdAt: '',
      lastActive: '',
      expiresAt: '',
    },
    permissions: ['data.read', 'data.write', 'tally.push'],
    warningRemainingSeconds: null,
    logoutNotice: null,
    clearLogoutNotice: vi.fn(),
    staySignedIn: vi.fn(),
    hasPermission: (perm: string) => ['data.read', 'data.write', 'tally.push'].includes(perm),
    refreshAuth: vi.fn(),
    login: vi.fn(),
    completeSetup: vi.fn(),
    logout: vi.fn(),
  });

  vi.mocked(useCompany).mockReturnValue({
    loading: false,
    isSwitching: false,
    currentCompany: {
      id: 'comp-1',
      name: 'Acme Imports Pvt Ltd',
      shortCode: 'ACME',
    } as never,
    companies: [],
    switchCompany: vi.fn(),
    createCompany: vi.fn(),
    updateCompany: vi.fn(),
    deleteCompany: vi.fn(),
    refreshCompanies: vi.fn(),
  });

  vi.mocked(tallyService.getSettings).mockResolvedValue({ ...baseSettings });
  vi.mocked(tallyService.listEligibleShipments).mockResolvedValue([...queueFixtures]);
  vi.mocked(tallyService.previewShipmentVouchers).mockResolvedValue(makePreviewFixture());
  vi.mocked(tallyService.runSafetyCheck).mockResolvedValue(passingSafetyReport('INVOICE', false));
  vi.mocked(tallyService.exportVoucherXml).mockResolvedValue({
    logId: 'log-exp-1',
    entryKind: 'INVOICE',
    fileName: 'tally-invoice-SHP-READY-1.xml',
    remoteId: 'IMPMGR-comp-1-SHP-READY-1-INVOICE',
    tallyCompanyName: 'Acme Imports Pvt Ltd - Tally',
    booksPeriodVerified: false,
    notice: 'Books period not verified (offline XML export)',
    xmlContent: '<ENVELOPE><BODY></BODY></ENVELOPE>',
    safetyReport: passingSafetyReport('INVOICE', false),
  });
  vi.mocked(tallyService.pushVoucher).mockResolvedValue({
    logId: 'log-push-1',
    entryKind: 'INVOICE',
    status: 'PUSHED',
    adopted: false,
    remoteId: 'IMPMGR-comp-1-SHP-READY-1-INVOICE',
    tallyMasterId: 'MID-100',
    tallyVoucherNumber: 'PUR-100',
    alteredCount: 0,
    message: 'Pushed INVOICE voucher to Tally (MasterID MID-100, Voucher #PUR-100)',
    safetyReport: passingSafetyReport('INVOICE', true),
  });
  vi.mocked(tallyService.pushBothVouchers).mockResolvedValue({
    invoice: {
      logId: 'log-inv-both',
      entryKind: 'INVOICE',
      status: 'PUSHED',
      adopted: false,
      remoteId: 'IMPMGR-comp-1-SHP-READY-1-INVOICE',
      tallyMasterId: 'MID-201',
      tallyVoucherNumber: 'PUR-201',
      alteredCount: 0,
      message: 'Pushed INVOICE voucher to Tally (#PUR-201)',
      safetyReport: passingSafetyReport('INVOICE', true),
    },
    boe: {
      logId: 'log-boe-both',
      entryKind: 'BOE',
      status: 'FAILED',
      adopted: false,
      remoteId: 'IMPMGR-comp-1-SHP-READY-1-BOE',
      tallyMasterId: '',
      tallyVoucherNumber: '',
      alteredCount: 0,
      message: 'Tally rejected voucher: Customs Duty Advance ledger missing',
      safetyReport: passingSafetyReport('BOE', true),
    },
    allSucceeded: false,
    summary: 'Invoice: PUSHED; BOE: FAILED',
  });
  vi.mocked(tallyService.verifyPushStatus).mockResolvedValue({
    logId: 'log-unk-5-boe',
    remoteId: 'IMPMGR-comp-1-SHP-PUSHED-5-BOE',
    previousStatus: 'UNKNOWN',
    currentStatus: 'PUSHED',
    foundInTally: true,
    tallyMasterId: 'MID-555',
    tallyVoucherNumber: 'IMP-555',
    message: 'Verified in Tally: found voucher #IMP-555',
  });
  vi.mocked(tallyService.resetPushLock).mockResolvedValue(undefined);
  vi.mocked(tallyService.isPushInProgress).mockResolvedValue(false);
}

function renderTallyPush(initialEntry = '/tally-push') {
  return render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <Routes>
        <Route path="/tally-push" element={<TallyPushPage />} />
      </Routes>
    </MemoryRouter>,
  );
}

describe('TallyPushPage & TallyVoucherPreviewDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setupDefaultMocks();
    if (!URL.createObjectURL) {
      URL.createObjectURL = vi.fn(() => 'blob:mock-url');
    } else {
      vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:mock-url');
    }
    if (!URL.revokeObjectURL) {
      URL.revokeObjectURL = vi.fn();
    } else {
      vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {});
    }
  });

  it('renders queue rows with Ready, ineligible, Pending import in Tally, Pushed, Unknown, Incident, Failed, and Changed after push with field diff', async () => {
    renderTallyPush();

    expect(await screen.findByText('CNF-2610-03')).toBeInTheDocument();

    // Eligibility badges
    expect(screen.getAllByText('Ready').length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText('Awaiting BOE Data')).toBeInTheDocument();
    expect(screen.getByText('BCD override')).toBeInTheDocument();

    // Voucher status badges
    expect(screen.getByText('Pending import in Tally')).toBeInTheDocument();
    expect(screen.getByText(/Pushed \(Vch #PUR-401\)/i)).toBeInTheDocument();
    expect(screen.getByText('Verify in Tally (Unknown)')).toBeInTheDocument();
    expect(screen.getByText('Incident (Altered in Tally)')).toBeInTheDocument();
    expect(screen.getByText('Failed')).toBeInTheDocument();

    // Changed after push + field-level drift diff inspection
    const changedBtn = screen.getByRole('button', { name: /Changed after push/i });
    expect(changedBtn).toBeInTheDocument();
    fireEvent.click(changedBtn);

    const diffDialog = await screen.findByRole('dialog');
    expect(within(diffDialog).getByText('invoiceAmountInr')).toBeInTheDocument();
    expect(within(diffDialog).getByText('1000000')).toBeInTheDocument();
    expect(within(diffDialog).getByText('1020000')).toBeInTheDocument();
  });

  it('opens Preview Dialog with independent Invoice & BOE tabs, exact columns, whole-INR amounts, CEPA 0 (omitted in XML), cross-check warning, and Reset to Default', async () => {
    renderTallyPush('/tally-push?shipmentId=SHP-READY-1');

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByRole('tab', { name: /1\. Invoice Entry/i })).toBeInTheDocument();
    expect(within(dialog).getByRole('tab', { name: /2\. BOE Entry/i })).toBeInTheDocument();

    // Cross-check non-blocking warning banner
    expect(
      within(dialog).getByText(/differs from customs-assessed invoice total/i),
    ).toBeInTheDocument();

    // Exact columns in Excel-style preview grid
    const headers = [
      'Voucher Type',
      'Date',
      'Ledger',
      'Ref No',
      'Ref Type',
      'Dr/Cr',
      'Amount (INR)',
      'Narration',
    ];
    for (const h of headers) {
      expect(within(dialog).getByRole('columnheader', { name: h })).toBeInTheDocument();
    }

    // Whole-INR amounts with NO decimals
    const table = within(dialog).getByRole('table');
    expect(within(table).getAllByText('15,07,369').length).toBeGreaterThanOrEqual(2);
    expect(within(table).queryByText(/15,07,369\.00/)).not.toBeInTheDocument();
    expect(within(dialog).getByText(/Total Dr/i)).toBeInTheDocument();
    expect(within(dialog).getByText(/Total Cr/i)).toBeInTheDocument();

    // Editable Voucher Date / Primary Ref No / Narration + Reset to Default
    const dateInput = within(dialog).getByLabelText(/Voucher Date/i) as HTMLInputElement;
    const refInput = within(dialog).getByLabelText(/Primary Ref No/i) as HTMLInputElement;
    const narrationInput = within(dialog).getByLabelText(/^Narration$/i) as HTMLTextAreaElement;

    expect(dateInput.value).toBe('2026-11-05');
    fireEvent.change(dateInput, { target: { value: '2026-11-10' } });
    fireEvent.change(refInput, { target: { value: 'CUSTOM-REF/10.11.26' } });
    fireEvent.change(narrationInput, { target: { value: 'Edited narration' } });

    expect(dateInput.value).toBe('2026-11-10');
    expect(refInput.value).toBe('CUSTOM-REF/10.11.26');
    expect(narrationInput.value).toBe('Edited narration');

    fireEvent.click(within(dialog).getByRole('button', { name: /Reset to Default/i }));
    expect(dateInput.value).toBe('2026-11-05');
    expect(refInput.value).toBe('CNF-2610-03/08.10.26');
    expect(narrationInput.value).toContain('Being Raw Materials Cleared KOREA STEEL');

    // Switch to 2. BOE Entry tab and check CEPA 0 (omitted in XML)
    const boeTab = within(dialog).getByRole('tab', { name: /2\. BOE Entry/i });
    fireEvent.mouseDown(boeTab, { button: 0 });
    fireEvent.click(boeTab);

    expect(await within(dialog).findByText('0 (omitted in XML)')).toBeInTheDocument();
    expect(within(dialog).getByText('IGST Receivable (IMPORT)')).toBeInTheDocument();
    expect(within(dialog).getByText('Customs Duty Paid(Raw Matl)')).toBeInTheDocument();
    expect(within(dialog).getByText('Customs Duty Advance')).toBeInTheDocument();
  });

  it('disables Confirm & Push to Tally when livePushEnabled === false or safety checks fail, and Download Tally XML displays offline notice + target company name', async () => {
    renderTallyPush('/tally-push?shipmentId=SHP-READY-1');

    const dialog = await screen.findByRole('dialog');
    const pushBtn = within(dialog).getByRole('button', { name: /Confirm & Push to Tally/i });
    expect(pushBtn).toBeDisabled();

    const downloadBtn = within(dialog).getByRole('button', { name: /Download Tally XML/i });
    expect(downloadBtn).not.toBeDisabled();
    fireEvent.click(downloadBtn);

    await waitFor(() => {
      expect(tallyService.exportVoucherXml).toHaveBeenCalledWith(
        expect.objectContaining({
          shipmentId: 'SHP-READY-1',
          entryKind: 'INVOICE',
          voucherDate: '2026-11-05',
        }),
      );
    });

    expect(
      await within(dialog).findByText(/Books period not verified \(offline XML export\)/i),
    ).toBeInTheDocument();
    expect(within(dialog).getByText(/Acme Imports Pvt Ltd - Tally/i)).toBeInTheDocument();

    // Now test livePushEnabled === true with failing safety check -> still disabled
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      ...baseSettings,
      livePushEnabled: true,
    });
    vi.mocked(tallyService.runSafetyCheck).mockResolvedValue({
      ...passingSafetyReport('INVOICE', true),
      canPush: false,
      blockingReasons: ['Configured Tally company is not loaded'],
      checks: [
        {
          id: 'loaded_company_guid',
          name: 'Loaded Tally Company Match',
          status: 'BLOCK',
          passed: false,
          message: 'Configured Tally company is not loaded',
        },
      ],
    });

    // Re-render with livePushEnabled = true
    renderTallyPush('/tally-push?shipmentId=SHP-READY-1');
    const dialogs = await screen.findAllByRole('dialog');
    const secondDialog = dialogs[dialogs.length - 1]!;

    fireEvent.click(within(secondDialog).getByRole('button', { name: /Run Safety Check/i }));
    await waitFor(() => {
      expect(within(secondDialog).getByText('BLOCK')).toBeInTheDocument();
    });
    expect(
      within(secondDialog).getByRole('button', { name: /Confirm & Push to Tally/i }),
    ).toBeDisabled();
  });

  it('calls pushBothVouchers on Push Both and displays independent per-voucher outcome banners', async () => {
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      ...baseSettings,
      livePushEnabled: true,
    });

    renderTallyPush('/tally-push?shipmentId=SHP-READY-1');
    const dialog = await screen.findByRole('dialog');

    const pushBothBtn = within(dialog).getByRole('button', { name: /Push Both/i });
    expect(pushBothBtn).not.toBeDisabled();
    fireEvent.click(pushBothBtn);

    await waitFor(() => {
      expect(tallyService.pushBothVouchers).toHaveBeenCalledWith(
        expect.objectContaining({ shipmentId: 'SHP-READY-1', entryKind: 'INVOICE' }),
        expect.objectContaining({ shipmentId: 'SHP-READY-1', entryKind: 'BOE' }),
      );
    });

    expect(await within(dialog).findByText(/Invoice Entry: PUSHED/i)).toBeInTheDocument();
    expect(within(dialog).getByText(/BOE Entry: FAILED/i)).toBeInTheDocument();
    expect(
      within(dialog).getByText(/Tally rejected voucher: Customs Duty Advance ledger missing/i),
    ).toBeInTheDocument();
  });

  it('surfaces INCIDENT alert banner, Verify in Tally, and Reset Push Lock inside Preview Dialog', async () => {
    vi.mocked(tallyService.previewShipmentVouchers).mockResolvedValue(
      makePreviewFixture({
        shipmentId: 'SHP-INCIDENT-6',
        logs: [
          {
            id: 'log-inc-6-inv',
            shipmentId: 'SHP-INCIDENT-6',
            boeId: 'boe-6',
            boeCalcId: 'calc-6',
            entryKind: 'INVOICE',
            voucherType: 'Purchase',
            voucherDate: '2026-11-08',
            totalAmountInr: 765000,
            primaryRefNo: 'INV-INC-6/22.10.26',
            boeRefNo: '',
            refType: 'New Ref',
            narration: 'Being Raw Materials Cleared',
            remoteId: 'IMPMGR-comp-1-SHP-INCIDENT-6-INVOICE',
            status: 'INCIDENT',
            tallyMasterId: 'MID-99',
            tallyVoucherNumber: 'PUR-999',
            tallyCompanyGuid: 'guid-tally-999',
            alteredCount: 1,
            sourceHash: 'abc',
            sourceSnapshotJson: '{}',
            requestXml: '<ENVELOPE />',
            responseXml: '<RESPONSE><ALTERED>1</ALTERED></RESPONSE>',
            errorMessage: 'CRITICAL: Tally reported ALTERED=1',
            pushedBy: 'admin',
            pushedAt: '2026-12-16T09:00:00Z',
            resetReason: '',
            resetBy: '',
            resetAt: '',
          },
        ],
      }),
    );

    renderTallyPush('/tally-push?shipmentId=SHP-INCIDENT-6');
    const dialog = await screen.findByRole('dialog');

    expect(await within(dialog).findByText(/CRITICAL INCIDENT/i)).toBeInTheDocument();
    expect(within(dialog).getAllByText(/ALTERED=1/i).length).toBeGreaterThanOrEqual(1);

    fireEvent.click(within(dialog).getAllByRole('button', { name: /Verify in Tally/i })[0]!);
    await waitFor(() => {
      expect(tallyService.verifyPushStatus).toHaveBeenCalledWith('log-inc-6-inv');
    });

    fireEvent.click(within(dialog).getAllByRole('button', { name: /Reset Push Lock/i })[0]!);
    const reasonInput = await within(dialog).findByLabelText(/Reset Reason/i);
    fireEvent.change(reasonInput, { target: { value: 'Deleted altered voucher in Tally' } });
    fireEvent.click(within(dialog).getByRole('button', { name: /Confirm Reset/i }));

    await waitFor(() => {
      expect(tallyService.resetPushLock).toHaveBeenCalledWith(
        'log-inc-6-inv',
        'Deleted altered voucher in Tally',
      );
    });
  });

  it('shows Waiting for Tally push to finish banner during company switch or on waiting error', async () => {
    vi.mocked(useCompany).mockReturnValue({
      loading: false,
      isSwitching: true,
      currentCompany: { id: 'comp-1', name: 'Acme Imports Pvt Ltd', shortCode: 'ACME' } as never,
      companies: [],
      switchCompany: vi.fn(),
      createCompany: vi.fn(),
      updateCompany: vi.fn(),
      deleteCompany: vi.fn(),
      refreshCompanies: vi.fn(),
    });
    vi.mocked(tallyService.isPushInProgress).mockResolvedValue(true);

    renderTallyPush();
    expect(await screen.findByText(/Waiting for Tally push to finish/i)).toBeInTheDocument();
  });

  it('renders Preview for Tally link on ReconciledBOEPage and Tally Voucher Push nav item in AppShell', async () => {
    vi.mocked(boeSummaryService.list).mockResolvedValue([
      {
        id: 'calc-rec-1',
        shipmentId: 'SHP-2026-001',
        boeId: 'boe-101',
        beNumber: '3965278',
        beDate: '2026-09-23',
        supplierName: 'Sony Corp Japan',
        invoiceNumber: 'INV-SONY-01',
        status: 'Reconciled',
        customsDutyTotal: 866103,
        dutyPaid: 866103,
        assessableTotal: 5233248,
        createdAt: '2026-09-24 10:00:00',
      },
    ]);

    render(
      <MemoryRouter initialEntries={['/tally-push']}>
        <AppShell />
      </MemoryRouter>,
    );

    const desktopSidebar = screen.getByRole('complementary', { name: 'Sidebar' });
    expect(
      within(desktopSidebar).getByRole('link', { name: /Tally Voucher Push/i }),
    ).toHaveAttribute('href', '/tally-push');

    render(
      <MemoryRouter>
        <ReconciledBOEPage />
      </MemoryRouter>,
    );

    const previewLink = await screen.findByRole('link', { name: /Preview for Tally/i });
    expect(previewLink).toHaveAttribute('href', '/tally-push?shipmentId=SHP-2026-001');
  });

  it('paginates Shipment Voucher Queue and supports Next/Previous and rows-per-page changes', async () => {
    const baseRow = queueFixtures[0]!;
    const manyRows: TallyPushQueueRow[] = Array.from({ length: 25 }, (_, i) => {
      const idx = String(i + 1).padStart(2, '0');
      return {
        ...baseRow,
        shipmentId: `SHP-PAGE-${idx}`,
        invoiceNumber: `INV-PAGE-${idx}`,
        beNumber: `4800${idx}`,
      };
    });
    vi.mocked(tallyService.listEligibleShipments).mockResolvedValue(manyRows);

    renderTallyPush();

    expect(
      await screen.findByText(/Showing 1–10 of 25 shipments \(Page 1 of 3\)/i),
    ).toBeInTheDocument();
    expect(screen.getByText('INV-PAGE-01')).toBeInTheDocument();
    expect(screen.getByText('INV-PAGE-10')).toBeInTheDocument();
    expect(screen.queryByText('INV-PAGE-11')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^Next$/i }));
    expect(
      await screen.findByText(/Showing 11–20 of 25 shipments \(Page 2 of 3\)/i),
    ).toBeInTheDocument();
    expect(screen.getByText('INV-PAGE-11')).toBeInTheDocument();
    expect(screen.queryByText('INV-PAGE-01')).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /^Previous$/i }));
    expect(
      await screen.findByText(/Showing 1–10 of 25 shipments \(Page 1 of 3\)/i),
    ).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText(/Rows per page/i), { target: { value: '20' } });
    expect(
      await screen.findByText(/Showing 1–20 of 25 shipments \(Page 1 of 2\)/i),
    ).toBeInTheDocument();
    expect(screen.getByText('INV-PAGE-20')).toBeInTheDocument();
    expect(screen.queryByText('INV-PAGE-21')).not.toBeInTheDocument();

    // Searching resets page back to 1 and filters across all 25 rows (not just current page).
    fireEvent.click(screen.getByRole('button', { name: /^Next$/i }));
    expect(screen.getByText(/Page 2 of 2/i)).toBeInTheDocument();
    fireEvent.change(screen.getByPlaceholderText(/Search invoice/i), {
      target: { value: 'INV-PAGE-05' },
    });
    expect(
      await screen.findByText(/Showing 1–1 of 1 shipments \(Page 1 of 1\)/i),
    ).toBeInTheDocument();
    expect(screen.getByText('INV-PAGE-05')).toBeInTheDocument();
  });

  it('prompts for Voucher Number when voucher type uses Manual numbering and forwards voucherNumber on safety check and push', async () => {
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      ...baseSettings,
      livePushEnabled: true,
    });
    const basePrev = makePreviewFixture();
    vi.mocked(tallyService.previewShipmentVouchers).mockResolvedValue({
      ...basePrev,
      boe: {
        ...basePrev.boe!,
        numberingMethod: 'Manual',
      },
    });
    vi.mocked(tallyService.runSafetyCheck).mockResolvedValue(passingSafetyReport('BOE', true));

    renderTallyPush();

    const previewBtns = await screen.findAllByRole('button', { name: /Preview & Push/i });
    fireEvent.click(previewBtns[0]!);

    const dialog = await screen.findByRole('dialog');
    const boeTab = await within(dialog).findByRole('tab', { name: /2\. BOE Entry/i });
    fireEvent.mouseDown(boeTab, { button: 0 });
    fireEvent.click(boeTab);

    expect(
      await within(dialog).findByText(/Manual Voucher Number Required/i),
    ).toBeInTheDocument();

    const vchNumInput = within(dialog).getByLabelText(/Voucher Number/i);
    fireEvent.change(vchNumInput, { target: { value: 'IMP/26-27/007' } });

    expect(
      within(dialog).queryByText(/Manual Voucher Number Required/i),
    ).not.toBeInTheDocument();
    expect(within(dialog).getAllByText(/Vch #IMP\/26-27\/007/i).length).toBeGreaterThanOrEqual(1);

    fireEvent.click(within(dialog).getByRole('button', { name: /Run Safety Check/i }));

    await waitFor(() => {
      expect(tallyService.runSafetyCheck).toHaveBeenCalledWith(
        expect.objectContaining({
          entryKind: 'BOE',
          voucherNumber: 'IMP/26-27/007',
        }),
      );
    });

    const pushBtn = within(dialog).getByRole('button', { name: /Confirm & Push to Tally/i });
    await waitFor(() => expect(pushBtn).not.toBeDisabled());
    fireEvent.click(pushBtn);

    await waitFor(() => {
      expect(tallyService.pushVoucher).toHaveBeenCalledWith(
        expect.objectContaining({
          entryKind: 'BOE',
          voucherNumber: 'IMP/26-27/007',
        }),
      );
    });
  });
});
