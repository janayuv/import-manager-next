import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { toast } from 'sonner';
import { AppShell } from '@/components/layout/AppShell';
import { TallyMappingPage } from '@/pages/TallyMappingPage';
import { tallyService } from '@/services/tally-service';
import { expenseService } from '@/services/expense-service';
import { optionsService, supplierService } from '@/services/master-service';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';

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

vi.mock('@/services/tally-service', () => ({
  tallyService: {
    getSettings: vi.fn(),
    saveSettings: vi.fn(),
    getMappings: vi.fn(),
    saveMappings: vi.fn(),
    getCachedMasters: vi.fn(),
    testConnection: vi.fn(),
    syncFromTally: vi.fn(),
    listPushLogs: vi.fn(),
    verifyPushStatus: vi.fn(),
    resetPushLock: vi.fn(),
    undoManualEntryDone: vi.fn(),
    isPushInProgress: vi.fn(),
    getExpenseMappings: vi.fn(),
    saveExpenseMappings: vi.fn(),
    listExpensePushLogs: vi.fn(),
    verifyExpensePushStatus: vi.fn(),
    resetExpensePushLock: vi.fn(),
    undoExpenseManualDone: vi.fn(),
  },
}));

vi.mock('@/services/expense-service', () => ({
  expenseService: {
    listServiceProviders: vi.fn(),
    listExpenseTypes: vi.fn(),
  },
}));

vi.mock('@/services/master-service', () => ({
  supplierService: {
    list: vi.fn(),
  },
  optionsService: {
    listAll: vi.fn(),
  },
}));

const defaultSettings = {
  id: 1,
  serverUrl: 'http://localhost:9000',
  tallyCompanyName: '',
  tallyCompanyGuid: '',
  tallyLockDate: '2026-03-31',
  invoiceVoucherType: 'Purchase',
  boeVoucherType: 'Import Purchases',
  defaultPurchaseLedger: 'Raw Materials - Imported',
  igstLedger: 'IGST Receivable (IMPORT)',
  customsDutyLedger: 'Customs Duty Paid(Raw Matl)',
  customsAdvanceLedger: 'Customs Duty Advance',
  boeRefPrefix: 'BOE-',
  invoiceSupplierRefType: 'New Ref',
  boeAdvanceRefType: 'New Ref',
  readTimeoutSec: 10,
  writeTimeoutSec: 15,
  livePushEnabled: false,
  requireDeliveryForPush: true,
  aiFirewallStrictBlock: false,
  liveDuplicateCheckEnabled: true,
  aiFirewallEnabled: true,
  expenseVoucherType: 'Expenses Journal',
  expenseCgstLedger: 'CGST Receivable',
  expenseSgstLedger: 'SGST Receivable',
  expenseIgstLedger: 'IGST Receivable',
  expenseTdsLedger: 'TDS - Contract',
  expenseRoundOffLedger: 'Round Off',
  expenseDefaultVoucherDate: 'TODAY',
  expenseLineRefSource: 'AUTO',
  expenseNarrationTemplate:
    '{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]',
  expenseGoLiveDate: '',
  paymentVoucherType: 'Payment',
  forexGainLedger: 'Foreign Exchange Gain',
  forexLossLedger: 'Foreign Exchange Loss',
  bankChargesLedger: 'Bank Charges',
  lastSyncedAt: '2026-12-16T10:00:00Z',
  updatedAt: '2026-12-16T10:00:00Z',
  updatedBy: 'admin',
};

const defaultMasters = {
  ledgers: [
    { name: 'Acme Overseas Ltd', parentGroup: 'Sundry Creditors', isBillwiseOn: false, syncedAt: '2026-12-16T10:00:00Z' },
    { name: 'Beta Trading Corp', parentGroup: 'Sundry Creditors', isBillwiseOn: true, syncedAt: '2026-12-16T10:00:00Z' },
    { name: 'Raw Materials - Imported', parentGroup: 'Purchase Accounts', isBillwiseOn: false, syncedAt: '2026-12-16T10:00:00Z' },
    { name: 'Electronics Purchases - Imported', parentGroup: 'Purchase Accounts', isBillwiseOn: false, syncedAt: '2026-12-16T10:00:00Z' },
    { name: 'IGST Receivable (IMPORT)', parentGroup: 'Duties & Taxes', isBillwiseOn: false, syncedAt: '2026-12-16T10:00:00Z' },
    { name: 'Customs Duty Paid(Raw Matl)', parentGroup: 'Direct Expenses', isBillwiseOn: false, syncedAt: '2026-12-16T10:00:00Z' },
    { name: 'Customs Duty Advance', parentGroup: 'Current Assets', isBillwiseOn: false, syncedAt: '2026-12-16T10:00:00Z' },
  ],
  voucherTypes: [
    { name: 'Purchase', parentType: 'Purchase', numberingMethod: 'Automatic', syncedAt: '2026-12-16T10:00:00Z' },
    { name: 'Import Purchases', parentType: 'Purchase', numberingMethod: 'Manual', syncedAt: '2026-12-16T10:00:00Z' },
  ],
  lastSyncedAt: '2026-12-16T10:00:00Z',
};

const defaultMappings = {
  supplierMappings: [
    {
      id: 'sm-1',
      supplierId: 'sup-1',
      supplierName: 'Acme Overseas Ltd',
      supplierShortName: 'ACME',
      tallyLedgerName: 'Acme Overseas Ltd',
      isBillwiseOn: false,
      updatedAt: '2026-12-16T10:00:00Z',
      updatedBy: 'admin',
    },
  ],
  categoryMappings: [
    {
      id: 'cm-1',
      goodsCategory: 'Raw Materials',
      tallyPurchaseLedger: 'Raw Materials - Imported',
      updatedAt: '2026-12-16T10:00:00Z',
      updatedBy: 'admin',
    },
  ],
};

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

  vi.mocked(tallyService.getSettings).mockResolvedValue({ ...defaultSettings });
  vi.mocked(tallyService.saveSettings).mockImplementation(async (input) => ({
    ...defaultSettings,
    ...input,
  }));
  vi.mocked(tallyService.getMappings).mockResolvedValue({ ...defaultMappings });
  vi.mocked(tallyService.saveMappings).mockImplementation(async (input) => ({
    supplierMappings: input.supplierMappings.map((s, idx) => ({
      id: `sm-${idx + 1}`,
      supplierId: s.supplierId,
      tallyLedgerName: s.tallyLedgerName,
      updatedAt: '2026-12-16T12:00:00Z',
      updatedBy: 'admin',
    })),
    categoryMappings: input.categoryMappings.map((c, idx) => ({
      id: `cm-${idx + 1}`,
      goodsCategory: c.goodsCategory,
      tallyPurchaseLedger: c.tallyPurchaseLedger,
      updatedAt: '2026-12-16T12:00:00Z',
      updatedBy: 'admin',
    })),
  }));
  vi.mocked(tallyService.getCachedMasters).mockResolvedValue({ ...defaultMasters });
  vi.mocked(tallyService.testConnection).mockResolvedValue({
    connected: true,
    serverUrl: 'http://localhost:9000',
    loadedCompanies: [
      {
        name: 'Acme Imports Pvt Ltd - Tally',
        guid: 'guid-tally-999',
        booksFrom: '2026-04-01',
        startingFrom: '2026-04-01',
        endingAt: '2027-03-31',
        companyNumber: '10001',
      },
    ],
    message: 'Connected to Tally Prime (1 loaded company/companies)',
  });
  vi.mocked(tallyService.syncFromTally).mockResolvedValue({
    ledgerCount: 7,
    voucherTypeCount: 2,
    loadedCompanies: [
      {
        name: 'Acme Imports Pvt Ltd - Tally',
        guid: 'guid-tally-999',
        booksFrom: '2026-04-01',
        startingFrom: '2026-04-01',
        endingAt: '2027-03-31',
        companyNumber: '10001',
      },
    ],
    syncedAt: '2026-12-16T11:00:00Z',
    message: 'Synced 7 ledgers and 2 voucher types',
  });
  vi.mocked(tallyService.listPushLogs).mockResolvedValue([]);
  vi.mocked(tallyService.undoManualEntryDone).mockResolvedValue(undefined);
  vi.mocked(tallyService.isPushInProgress).mockResolvedValue(false);
  vi.mocked(tallyService.getExpenseMappings).mockResolvedValue({
    serviceProviderMappings: [],
    expenseTypeMappings: [],
  });
  vi.mocked(tallyService.saveExpenseMappings).mockImplementation(async (input) => ({
    serviceProviderMappings: (input.serviceProviderMappings ?? []).map((sp, idx) => ({
      id: `spm-${idx + 1}`,
      serviceProviderId: sp.serviceProviderId,
      tallyLedgerName: sp.tallyLedgerName,
      lineRefSource: sp.lineRefSource || 'INHERIT',
      tdsLedger: sp.tdsLedger || '',
      narrationTemplate: sp.narrationTemplate || '',
      updatedAt: '2026-12-18T12:00:00Z',
      updatedBy: 'admin',
    })),
    expenseTypeMappings: (input.expenseTypeMappings ?? [])
      .filter((et) => et.tallyExpenseLedger.trim() !== '')
      .map((et, idx) => ({
        id: `etm-${idx + 1}`,
        expenseTypeId: et.expenseTypeId,
        shipmentMode: et.shipmentMode || '',
        tallyExpenseLedger: et.tallyExpenseLedger,
        narrationLabel: et.narrationLabel || '',
        updatedAt: '2026-12-18T12:00:00Z',
        updatedBy: 'admin',
      })),
  }));
  vi.mocked(tallyService.listExpensePushLogs).mockResolvedValue([]);
  vi.mocked(tallyService.verifyExpensePushStatus).mockResolvedValue({
    logId: '',
    remoteId: '',
    previousStatus: 'UNKNOWN',
    currentStatus: 'PUSHED',
    foundInTally: true,
    tallyMasterId: '',
    tallyVoucherNumber: '',
    message: 'Verified',
  });
  vi.mocked(tallyService.resetExpensePushLock).mockResolvedValue(undefined);
  vi.mocked(tallyService.undoExpenseManualDone).mockResolvedValue(undefined);

  vi.mocked(expenseService.listServiceProviders).mockResolvedValue([]);
  vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([]);

  vi.mocked(supplierService.list).mockResolvedValue({
    items: [
      { id: 'sup-1', supplierName: 'Acme Overseas Ltd', shortName: 'ACME' } as never,
      { id: 'sup-2', supplierName: 'Beta Trading Corp', shortName: 'BETA' } as never,
    ],
    totalCount: 2,
    page: 1,
    pageSize: 500,
  });

  vi.mocked(optionsService.listAll).mockResolvedValue({
    categories: [
      { value: 'Raw Materials', label: 'Raw Materials' },
      { value: 'Electronics', label: 'Electronics' },
    ],
  });
}

function renderPage() {
  return render(
    <MemoryRouter>
      <TallyMappingPage />
    </MemoryRouter>,
  );
}

describe('TallyMappingPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    if (typeof Element !== 'undefined' && !Element.prototype.scrollIntoView) {
      Element.prototype.scrollIntoView = vi.fn();
    }
    setupDefaultMocks();
  });

  it('renders Connection & Company Lock card with port 9000 help text, Test & Sync from Tally, and Use Currently Open Tally Company', async () => {
    renderPage();

    expect(
      await screen.findByText(
        /In TallyPrime, enable the server on port 9000 under Help \(F1\) > Settings > Connectivity\. If Tally runs on another PC, use that PC's LAN IP and allow port 9000 in its firewall\./i,
      ),
    ).toBeInTheDocument();

    const syncBtn = screen.getByRole('button', { name: /Test & Sync from Tally/i });
    fireEvent.click(syncBtn);

    await waitFor(() => {
      expect(tallyService.testConnection).toHaveBeenCalledWith('http://localhost:9000', 10);
      expect(tallyService.syncFromTally).toHaveBeenCalledTimes(1);
    });

    const useOpenBtn = screen.getByRole('button', { name: /Use Currently Open Tally Company/i });
    fireEvent.click(useOpenBtn);

    await waitFor(() => {
      expect(screen.getByDisplayValue('Acme Imports Pvt Ltd - Tally')).toBeInTheDocument();
      expect(screen.getByDisplayValue('guid-tally-999')).toBeInTheDocument();
    });
  });

  it('persists modified serverUrl before invoking syncFromTally when clicking Test & Sync from Tally, and skips saving if testConnection fails', async () => {
    const callOrder: string[] = [];
    vi.mocked(tallyService.testConnection).mockImplementation(async (serverUrl = '') => {
      callOrder.push(`test:${serverUrl}`);
      return {
        connected: true,
        serverUrl,
        loadedCompanies: [],
        message: 'Connected',
      };
    });
    vi.mocked(tallyService.saveSettings).mockImplementation(async (input) => {
      callOrder.push(`save:${input.serverUrl}`);
      return { ...defaultSettings, ...input };
    });
    vi.mocked(tallyService.syncFromTally).mockImplementation(async () => {
      callOrder.push('sync');
      return {
        ledgerCount: 7,
        voucherTypeCount: 2,
        loadedCompanies: [],
        syncedAt: '2026-12-16T11:00:00Z',
        message: 'Synced',
      };
    });

    renderPage();

    const serverUrlInput = await screen.findByLabelText(/Tally Server URL/i);
    fireEvent.change(serverUrlInput, { target: { value: 'http://192.168.1.50:9000' } });

    fireEvent.click(screen.getByRole('button', { name: /Test & Sync from Tally/i }));

    await waitFor(() => {
      expect(tallyService.syncFromTally).toHaveBeenCalledTimes(1);
    });

    expect(tallyService.saveSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        serverUrl: 'http://192.168.1.50:9000',
      }),
    );
    expect(callOrder).toEqual([
      'test:http://192.168.1.50:9000',
      'save:http://192.168.1.50:9000',
      'sync',
    ]);

    // If testConnection fails for a new URL, do not overwrite saved settings or sync
    vi.clearAllMocks();
    vi.mocked(tallyService.testConnection).mockResolvedValue({
      connected: false,
      serverUrl: 'http://192.168.1.99:9000',
      loadedCompanies: [],
      message: 'Connection refused',
    });

    fireEvent.change(serverUrlInput, { target: { value: 'http://192.168.1.99:9000' } });
    fireEvent.click(screen.getByRole('button', { name: /Test & Sync from Tally/i }));

    await waitFor(() => {
      expect(tallyService.testConnection).toHaveBeenCalledWith('http://192.168.1.99:9000', 10);
    });
    expect(tallyService.saveSettings).not.toHaveBeenCalled();
    expect(tallyService.syncFromTally).not.toHaveBeenCalled();
  });

  it('does not persist an unsaved livePushEnabled toggle when clicking Test & Sync from Tally', async () => {
    renderPage();

    const liveToggle = await screen.findByRole('switch', { name: /Enable Live Push \(Phase 1b\)/i });
    expect(liveToggle).not.toBeChecked();

    // Admin toggles Enable Live Push in draft WITHOUT clicking Save Settings
    fireEvent.click(liveToggle);
    expect(liveToggle).toBeChecked();

    // Also modify serverUrl so handleTestAndSync triggers auto-persist of connection fields
    const serverUrlInput = screen.getByLabelText(/Tally Server URL/i);
    fireEvent.change(serverUrlInput, { target: { value: 'http://192.168.1.75:9000' } });

    fireEvent.click(screen.getByRole('button', { name: /Test & Sync from Tally/i }));

    await waitFor(() => {
      expect(tallyService.syncFromTally).toHaveBeenCalledTimes(1);
    });

    expect(tallyService.saveSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        serverUrl: 'http://192.168.1.75:9000',
        livePushEnabled: false,
      }),
    );
  });

  it('displays bill-wise warning badges when mapped Supplier or Customs Duty Advance has isBillwiseOn === false (with no manual override toggle) and warns on Manual voucher numbering', async () => {
    renderPage();

    // Wait for data load
    await screen.findByDisplayValue('http://localhost:9000');

    // Warning for Customs Duty Advance non-billwise
    expect(screen.getAllByText(/Bill-wise Off in Tally/i).length).toBeGreaterThanOrEqual(1);
    // Warning for Supplier mapped to non-bill-wise ledger
    expect(screen.getAllByText(/Non-Bill-Wise in Tally/i).length).toBeGreaterThanOrEqual(1);
    // No manual override toggle for bill-wise should exist
    expect(screen.queryByRole('switch', { name: /override bill-wise|bill-wise override/i })).not.toBeInTheDocument();
    // Warning for Manual numbering method on selected Import Purchases voucher type
    expect(screen.getByText(/Manual voucher numbering/i)).toBeInTheDocument();
  });

  it('disables Enable Live Push (Phase 1b) toggle for non-Administrator roles (Manager / Operator)', async () => {
    vi.mocked(useAuth).mockReturnValue({
      loading: false,
      setupStatus: null,
      session: {
        sessionId: 'sess-mgr',
        userId: 'u-mgr',
        username: 'manager1',
        role: 'manager',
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

    renderPage();

    const liveToggle = await screen.findByRole('switch', { name: /Enable Live Push \(Phase 1b\)/i });
    expect(liveToggle).toBeDisabled();
    expect(screen.getByText(/Only an Administrator can enable or disable live Tally push/i)).toBeInTheDocument();
  });

  it('requires clicking Save Mappings to persist Supplier & Category mapping edits and auto-suggest does not auto-save', async () => {
    renderPage();

    await screen.findByText('Beta Trading Corp');

    const autoSuggestBtn = screen.getByRole('button', { name: /Auto-Suggest Matches/i });
    fireEvent.click(autoSuggestBtn);

    // Must populate draft without calling saveMappings
    await waitFor(() => {
      expect(screen.getByText(/Unsaved mapping changes/i)).toBeInTheDocument();
    });
    expect(tallyService.saveMappings).not.toHaveBeenCalled();

    const saveMappingsBtn = screen.getByRole('button', { name: /Save Mappings/i });
    fireEvent.click(saveMappingsBtn);

    await waitFor(() => {
      expect(tallyService.saveMappings).toHaveBeenCalledWith(
        expect.objectContaining({
          supplierMappings: expect.arrayContaining([
            expect.objectContaining({ supplierId: 'sup-2', tallyLedgerName: 'Beta Trading Corp' }),
          ]),
        }),
      );
    });
  });

  it('displays Audit Log Tab with UNKNOWN (Verify in Tally) and INCIDENT (Reset Push Lock requiring reason) actions', async () => {
    vi.mocked(tallyService.listPushLogs).mockResolvedValue([
      {
        id: 'log-unk',
        shipmentId: 'sh-1',
        boeId: 'boe-1',
        boeCalcId: 'calc-1',
        entryKind: 'INVOICE',
        voucherType: 'Purchase',
        voucherDate: '2026-11-10',
        totalAmountInr: 150000,
        primaryRefNo: 'INV-001/10.11.26',
        boeRefNo: '',
        refType: 'New Ref',
        narration: 'Being Raw Materials Cleared',
        remoteId: 'IMPMGR-comp1-sh1-INVOICE',
        status: 'UNKNOWN',
        tallyMasterId: '',
        tallyVoucherNumber: '',
        tallyCompanyGuid: 'guid-tally-999',
        alteredCount: 0,
        sourceHash: 'abc',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE><BODY>test-unk</BODY></ENVELOPE>',
        responseXml: '',
        errorMessage: 'HTTP timeout awaiting Tally response',
        pushedBy: 'admin',
        pushedAt: '2026-12-16T09:00:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
      {
        id: 'log-inc',
        shipmentId: 'sh-2',
        boeId: 'boe-2',
        boeCalcId: 'calc-2',
        entryKind: 'BOE',
        voucherType: 'Import Purchases',
        voucherDate: '2026-11-11',
        totalAmountInr: 45000,
        primaryRefNo: 'INV-002/11.11.26',
        boeRefNo: 'BOE-991/11.11.26',
        refType: 'New Ref',
        narration: 'Being Custom Duty Paid',
        remoteId: 'IMPMGR-comp1-sh2-BOE',
        status: 'INCIDENT',
        tallyMasterId: 'MID-88',
        tallyVoucherNumber: 'IMP-12',
        tallyCompanyGuid: 'guid-tally-999',
        alteredCount: 1,
        sourceHash: 'def',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE><BODY>test-inc</BODY></ENVELOPE>',
        responseXml: '<RESPONSE><ALTERED>1</ALTERED></RESPONSE>',
        errorMessage: 'Tally reported ALTERED=1',
        pushedBy: 'admin',
        pushedAt: '2026-12-16T09:30:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
    ]);
    vi.mocked(tallyService.verifyPushStatus).mockResolvedValue({
      logId: 'log-unk',
      remoteId: 'IMPMGR-comp1-sh1-INVOICE',
      previousStatus: 'UNKNOWN',
      currentStatus: 'PUSHED',
      foundInTally: true,
      tallyMasterId: 'MID-101',
      tallyVoucherNumber: 'PUR-44',
      message: 'Verified in Tally: voucher exists',
    });
    vi.mocked(tallyService.resetPushLock).mockResolvedValue(undefined);

    renderPage();

    const auditTab = await screen.findByRole('tab', { name: /Push History|Audit Log/i });
    fireEvent.mouseDown(auditTab, { button: 0 });
    fireEvent.click(auditTab);

    expect(await screen.findByText('IMPMGR-comp1-sh1-INVOICE')).toBeInTheDocument();
    expect(screen.getByText('UNKNOWN')).toBeInTheDocument();
    expect(screen.getByText('INCIDENT')).toBeInTheDocument();

    const verifyBtns = screen.getAllByRole('button', { name: /Verify in Tally/i });
    expect(verifyBtns.length).toBe(2); // UNKNOWN and INCIDENT both allow Verify in Tally
    fireEvent.click(verifyBtns[0]!);

    await waitFor(() => {
      expect(tallyService.verifyPushStatus).toHaveBeenCalledWith('log-unk');
    });

    const resetBtn = screen.getByRole('button', { name: /Reset Push Lock/i });
    fireEvent.click(resetBtn);

    const dialog = await screen.findByRole('dialog');
    const confirmResetBtn = within(dialog).getByRole('button', { name: /Confirm Reset/i });
    expect(confirmResetBtn).toBeDisabled();

    const reasonInput = within(dialog).getByLabelText(/Reason/i);
    fireEvent.change(reasonInput, { target: { value: 'Confirmed voucher deleted in Tally test copy' } });
    expect(confirmResetBtn).not.toBeDisabled();

    fireEvent.click(confirmResetBtn);

    await waitFor(() => {
      expect(tallyService.resetPushLock).toHaveBeenCalledWith(
        'log-inc',
        'Confirmed voucher deleted in Tally test copy',
      );
    });
  });

  it('shows "Waiting for Tally push to finish" banner when company switch waits on IsPushInProgress', async () => {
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

    renderPage();

    expect(await screen.findByText(/Waiting for Tally push to finish/i)).toBeInTheDocument();
  });

  it('shows "Waiting for Tally push to finish" banner when a Tally call rejects with Waiting for company switch to finish', async () => {
    vi.mocked(tallyService.getSettings).mockRejectedValue(
      new Error('Waiting for company switch to finish'),
    );

    renderPage();

    expect(await screen.findByText(/Waiting for Tally push to finish/i)).toBeInTheDocument();
  });

  it('opens XML viewer dialog from Audit Log Tab', async () => {
    vi.mocked(tallyService.listPushLogs).mockResolvedValue([
      {
        id: 'log-xml',
        shipmentId: 'sh-3',
        boeId: 'boe-3',
        boeCalcId: 'calc-3',
        entryKind: 'INVOICE',
        voucherType: 'Purchase',
        voucherDate: '2026-11-12',
        totalAmountInr: 99000,
        primaryRefNo: 'INV-003/12.11.26',
        boeRefNo: '',
        refType: 'New Ref',
        narration: 'Being Raw Materials Cleared',
        remoteId: 'IMPMGR-comp1-sh3-INVOICE',
        status: 'XML_EXPORTED',
        tallyMasterId: '',
        tallyVoucherNumber: '',
        tallyCompanyGuid: '',
        alteredCount: 0,
        sourceHash: 'ghi',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE><VOUCHER REMOTEID="IMPMGR-comp1-sh3-INVOICE" /></ENVELOPE>',
        responseXml: '',
        errorMessage: '',
        pushedBy: 'admin',
        pushedAt: '2026-12-16T10:00:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
    ]);

    renderPage();

    const auditTab = await screen.findByRole('tab', { name: /Push History|Audit Log/i });
    fireEvent.mouseDown(auditTab, { button: 0 });
    fireEvent.click(auditTab);

    const viewXmlBtn = await screen.findByRole('button', { name: /View XML/i });
    fireEvent.click(viewXmlBtn);

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(/Voucher XML Payload/i)).toBeInTheDocument();
    expect(within(dialog).getByText(/Books period not verified/i)).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: /Download XML/i })).toBeInTheDocument();
  });

  it('renders Tally Prime sidebar group with Tally Name Mapping in AppShell desktop sidebar only', async () => {
    render(
      <MemoryRouter initialEntries={['/tally-mapping']}>
        <AppShell />
      </MemoryRouter>,
    );

    const desktopNav = screen.getByRole('navigation', { name: 'Primary navigation' });
    const tallyBtn = within(desktopNav).getByRole('button', { name: /Tally Prime/i });
    expect(tallyBtn).toBeInTheDocument();
    fireEvent.click(tallyBtn);
    expect(within(desktopNav).getByRole('menuitem', { name: /Tally Name Mapping/i })).toHaveAttribute(
      'href',
      '/tally-mapping',
    );

    // Open mobile navigation drawer and verify Tally Prime group is desktop-only
    fireEvent.click(screen.getByRole('button', { name: /Open navigation menu/i }));
    const mobileDialog = await screen.findByRole('dialog', { name: /Mobile navigation/i });
    expect(within(mobileDialog).queryByRole('button', { name: /Tally Prime/i })).not.toBeInTheDocument();
  });

  it('re-queries Tally on Use Currently Open Tally Company instead of reusing stale loadedCompanies', async () => {
    vi.mocked(tallyService.testConnection)
      .mockResolvedValueOnce({
        connected: true,
        serverUrl: 'http://localhost:9000',
        loadedCompanies: [
          {
            name: 'Company A',
            guid: 'guid-company-a',
            booksFrom: '2026-04-01',
            startingFrom: '2026-04-01',
            endingAt: '2027-03-31',
            companyNumber: '10001',
          },
        ],
        message: 'Connected (1 company)',
      })
      .mockResolvedValueOnce({
        connected: true,
        serverUrl: 'http://localhost:9000',
        loadedCompanies: [
          {
            name: 'Company B',
            guid: 'guid-company-b',
            booksFrom: '2026-04-01',
            startingFrom: '2026-04-01',
            endingAt: '2027-03-31',
            companyNumber: '10002',
          },
        ],
        message: 'Connected (1 company)',
      });

    renderPage();
    await screen.findByDisplayValue('http://localhost:9000');

    fireEvent.click(screen.getByRole('button', { name: /Test & Sync from Tally/i }));
    await waitFor(() => {
      expect(tallyService.syncFromTally).toHaveBeenCalledTimes(1);
    });

    fireEvent.click(screen.getByRole('button', { name: /Use Currently Open Tally Company/i }));

    await waitFor(() => {
      expect(tallyService.testConnection).toHaveBeenCalledTimes(2);
      expect(screen.getByDisplayValue('Company B')).toBeInTheDocument();
      expect(screen.getByDisplayValue('guid-company-b')).toBeInTheDocument();
    });
  });

  it('shows all loaded Tally companies for selection when multiple companies are open, and shows loaded company picker on GUID mismatch', async () => {
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      ...defaultSettings,
      tallyCompanyName: 'Inzi Controls India Ltd (24-26)',
      tallyCompanyGuid: 'f1f3b485-828b-4a5a-85ad-c4d62db5ae79-001fb8c0',
    });
    vi.mocked(tallyService.testConnection).mockResolvedValueOnce({
      connected: true,
      serverUrl: 'http://localhost:9000',
      loadedCompanies: [
        {
          name: 'Inzi Controls India Limited Pune Plant',
          guid: '24cf3c2d-31a2-4554-ab6e-3c86f3d753ff',
          booksFrom: '2026-04-01',
          startingFrom: '2026-04-01',
          endingAt: '2027-03-31',
          companyNumber: '010009',
        },
      ],
      message: 'Connected (1 company)',
    });
    vi.mocked(tallyService.syncFromTally).mockRejectedValueOnce(
      new Error(
        'configured Tally company GUID "f1f3b485-828b-4a5a-85ad-c4d62db5ae79-001fb8c0" is not loaded in Tally Prime (loaded: Inzi Controls India Limited Pune Plant (24cf3c2d-31a2-4554-ab6e-3c86f3d753ff))',
      ),
    );

    renderPage();
    await screen.findByDisplayValue('Inzi Controls India Ltd (24-26)');

    fireEvent.click(screen.getByRole('button', { name: /Test & Sync from Tally/i }));

    const loadedBtn = await screen.findByRole('button', {
      name: /Inzi Controls India Limited Pune Plant/i,
    });
    expect(
      screen.getByText(/Configured company is not currently open in Tally/i),
    ).toBeInTheDocument();

    fireEvent.click(loadedBtn);
    expect(screen.getByDisplayValue('Inzi Controls India Limited Pune Plant')).toBeInTheDocument();
    expect(
      screen.getByDisplayValue('24cf3c2d-31a2-4554-ab6e-3c86f3d753ff'),
    ).toBeInTheDocument();

    // When multiple companies are open, Use Currently Open Tally Company lets user pick instead of overwriting
    vi.mocked(tallyService.testConnection).mockResolvedValueOnce({
      connected: true,
      serverUrl: 'http://localhost:9000',
      loadedCompanies: [
        {
          name: 'Inzi Controls India Limited Pune Plant',
          guid: '24cf3c2d-31a2-4554-ab6e-3c86f3d753ff',
          booksFrom: '2026-04-01',
          startingFrom: '2026-04-01',
          endingAt: '2027-03-31',
          companyNumber: '010009',
        },
        {
          name: 'Inzi Controls India Ltd (24-26)',
          guid: 'f1f3b485-828b-4a5a-85ad-c4d62db5ae79-001fb8c0',
          booksFrom: '2026-04-01',
          startingFrom: '2026-04-01',
          endingAt: '2027-03-31',
          companyNumber: '102425',
        },
      ],
      message: 'Connected (2 companies)',
    });

    fireEvent.click(screen.getByRole('button', { name: /Use Currently Open Tally Company/i }));

    const desiredBtn = await screen.findByRole('button', {
      name: /Inzi Controls India Ltd \(24-26\)/i,
    });
    // Should not blindly overwrite the form until user clicks desired company
    expect(screen.getByDisplayValue('Inzi Controls India Limited Pune Plant')).toBeInTheDocument();

    fireEvent.click(desiredBtn);
    expect(screen.getByDisplayValue('Inzi Controls India Ltd (24-26)')).toBeInTheDocument();
    expect(
      screen.getByDisplayValue('f1f3b485-828b-4a5a-85ad-c4d62db5ae79-001fb8c0'),
    ).toBeInTheDocument();
  });

  it('renders Require delivery done before Ready / Push switch, preserves explicit false, and saves toggled value', async () => {
    const { unmount } = renderPage();

    const deliveryToggle = await screen.findByRole('switch', {
      name: /Require delivery done before Ready \/ Push/i,
    });
    expect(deliveryToggle).toBeChecked();

    fireEvent.click(deliveryToggle);
    expect(deliveryToggle).not.toBeChecked();

    const saveButtons = screen.getAllByRole('button', { name: /Save Settings/i });
    fireEvent.click(saveButtons[0]!);

    await waitFor(() => {
      expect(tallyService.saveSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          requireDeliveryForPush: false,
        }),
      );
    });

    unmount();
    vi.clearAllMocks();
    setupDefaultMocks();
    vi.mocked(tallyService.getSettings).mockResolvedValue({
      ...defaultSettings,
      requireDeliveryForPush: false,
    });

    renderPage();

    const reloadedToggle = await screen.findByRole('switch', {
      name: /Require delivery done before Ready \/ Push/i,
    });
    expect(reloadedToggle).not.toBeChecked();

    fireEvent.click(reloadedToggle);
    expect(reloadedToggle).toBeChecked();

    const saveButtons2 = screen.getAllByRole('button', { name: /Save Settings/i });
    fireEvent.click(saveButtons2[0]!);

    await waitFor(() => {
      expect(tallyService.saveSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          requireDeliveryForPush: true,
        }),
      );
    });
  });

  it('toggles Check 5 (Live Duplicate Check) and Check 6 (Compliance & AI Firewall), disables strict-block when Check 6 is off, and persists via saveSettings', async () => {
    renderPage();

    const check5Switch = await screen.findByRole('switch', {
      name: /Enable Live Tally Duplicate Check \(Check 5\)/i,
    });
    const check6Switch = screen.getByRole('switch', {
      name: /Enable Compliance & AI Firewall \(Check 6\)/i,
    });
    const strictBlockSwitch = screen.getByRole('switch', {
      name: /Strict-block HIGH_RISK AI Firewall findings/i,
    });

    expect(check5Switch).toBeChecked();
    expect(check6Switch).toBeChecked();
    expect(strictBlockSwitch).toBeEnabled();

    fireEvent.click(check5Switch);
    fireEvent.click(check6Switch);

    expect(check5Switch).not.toBeChecked();
    expect(check6Switch).not.toBeChecked();
    expect(strictBlockSwitch).toBeDisabled();

    const saveButtons = screen.getAllByRole('button', { name: /Save Settings/i });
    fireEvent.click(saveButtons[0]!);

    await waitFor(() => {
      expect(tallyService.saveSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          liveDuplicateCheckEnabled: false,
          aiFirewallEnabled: false,
        }),
      );
    });
  });

  it('displays MANUAL_DONE audit log with badge, status filter, Undo Manual reason dialog, and hides Verify/Reset Push Lock', async () => {
    vi.mocked(tallyService.listPushLogs).mockResolvedValue([
      {
        id: 'log-pushed',
        shipmentId: 'sh-10',
        boeId: 'boe-10',
        boeCalcId: 'calc-10',
        entryKind: 'INVOICE',
        voucherType: 'Purchase',
        voucherDate: '2026-11-10',
        totalAmountInr: 100000,
        primaryRefNo: 'INV-010/10.11.26',
        boeRefNo: '',
        refType: 'New Ref',
        narration: 'Being Raw Materials Cleared',
        remoteId: 'IMPMGR-comp1-sh10-INVOICE',
        status: 'PUSHED',
        tallyMasterId: 'MID-10',
        tallyVoucherNumber: 'PUR-10',
        tallyCompanyGuid: 'guid-tally-999',
        alteredCount: 0,
        sourceHash: 'hash10',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE />',
        responseXml: '<RESPONSE />',
        errorMessage: '',
        pushedBy: 'admin',
        pushedAt: '2026-12-16T09:00:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
      {
        id: 'log-manual',
        shipmentId: 'sh-11',
        boeId: 'boe-11',
        boeCalcId: 'calc-11',
        entryKind: 'BOE',
        voucherType: 'Import Purchases',
        voucherDate: '2026-11-11',
        totalAmountInr: 55000,
        primaryRefNo: 'INV-011/11.11.26',
        boeRefNo: 'BOE-011/11.11.26',
        refType: 'New Ref',
        narration: 'Entered manually in Tally',
        remoteId: 'IMPMGR-comp1-sh11-BOE',
        status: 'MANUAL_DONE',
        tallyMasterId: '',
        tallyVoucherNumber: 'MAN-011',
        tallyCompanyGuid: '',
        alteredCount: 0,
        sourceHash: 'hash11',
        sourceSnapshotJson: '{}',
        requestXml: '',
        responseXml: '',
        errorMessage: '',
        pushedBy: 'admin',
        pushedAt: '2026-12-16T09:30:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
    ]);

    renderPage();

    const auditTab = await screen.findByRole('tab', { name: /Push History|Audit Log/i });
    fireEvent.mouseDown(auditTab, { button: 0 });
    fireEvent.click(auditTab);

    const manualRemoteEl = await screen.findByText('IMPMGR-comp1-sh11-BOE');
    const manualRow = manualRemoteEl.closest('tr')!;
    expect(within(manualRow).getByText('MANUAL_DONE')).toBeInTheDocument();
    expect(within(manualRow).queryByRole('button', { name: /Verify in Tally/i })).not.toBeInTheDocument();
    expect(within(manualRow).queryByRole('button', { name: /Reset Push Lock/i })).not.toBeInTheDocument();

    const undoBtn = within(manualRow).getByRole('button', { name: /Undo Manual/i });
    expect(undoBtn).toBeInTheDocument();

    // Filter by MANUAL_DONE status
    const statusFilterTrigger = screen.getByRole('combobox', { name: /Filter by status/i });
    fireEvent.keyDown(statusFilterTrigger, { key: 'Enter' });
    const manualDoneOption = await screen.findByRole('option', { name: 'MANUAL_DONE' });
    fireEvent.click(manualDoneOption);

    await waitFor(() => {
      expect(screen.queryByText('IMPMGR-comp1-sh10-INVOICE')).not.toBeInTheDocument();
    });
    expect(screen.getByText('IMPMGR-comp1-sh11-BOE')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Verify in Tally/i })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Reset Push Lock/i })).not.toBeInTheDocument();

    // Open Undo Manual dialog and require a non-blank reason
    fireEvent.click(screen.getByRole('button', { name: /Undo Manual/i }));
    const dialog = await screen.findByRole('dialog');
    const confirmBtn = within(dialog).getByRole('button', { name: /Confirm Undo|Undo Manual/i });
    expect(confirmBtn).toBeDisabled();

    const reasonInput = within(dialog).getByLabelText(/Reason/i);
    fireEvent.change(reasonInput, { target: { value: '   ' } });
    expect(confirmBtn).toBeDisabled();

    fireEvent.change(reasonInput, { target: { value: 'Entered in wrong Tally period' } });
    expect(confirmBtn).not.toBeDisabled();

    fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(tallyService.undoManualEntryDone).toHaveBeenCalledWith(
        'log-manual',
        'Entered in wrong Tally period',
      );
    });
    await waitFor(() => {
      expect(tallyService.listPushLogs).toHaveBeenCalledTimes(2);
    });
  });

  it('renders Expense Voucher Settings card with Journal-filtered voucher types, saves expense fields, and falls back when Journal cache is empty', async () => {
    vi.mocked(tallyService.getCachedMasters).mockResolvedValue({
      ledgers: [
        ...defaultMasters.ledgers,
        { name: 'CGST Receivable', parentGroup: 'Duties & Taxes', isBillwiseOn: true, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'SGST Receivable', parentGroup: 'Duties & Taxes', isBillwiseOn: true, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'IGST Receivable', parentGroup: 'Duties & Taxes', isBillwiseOn: true, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'TDS - Contract', parentGroup: 'Duties & Taxes', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Round Off', parentGroup: 'Indirect Expenses', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
      ],
      voucherTypes: [
        { name: 'Purchase', parentType: 'Purchase', numberingMethod: 'Automatic', syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Expenses Journal', parentType: 'Journal', numberingMethod: 'Automatic (Manual Override)', syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Journal', parentType: 'Journal', numberingMethod: 'Automatic', syncedAt: '2026-12-18T10:00:00Z' },
      ],
      lastSyncedAt: '2026-12-18T10:00:00Z',
    });

    renderPage();

    const heading = await screen.findByText(/Expense Voucher Settings/i);
    const card = heading.closest('[data-testid="expense-voucher-settings-card"]') ?? heading.closest('.rounded-xl, .rounded-lg') ?? heading.parentElement!.parentElement!.parentElement!;

    // Token hint should be visible
    expect(
      within(card as HTMLElement).getByText(
        /\{ExpenseLabel\} \{Supplier\} \{ShipInvRef\} \{BOERef\} \{BaseINR\} \{GrossINR\} \{TDSRate\} \{TDSINR\}/,
      ),
    ).toBeInTheDocument();

    // Expense Voucher Type combobox should list only Journal-parent voucher types
    const vtypeTrigger = within(card as HTMLElement).getByRole('combobox', { name: /Expense Voucher Type/i });
    fireEvent.click(vtypeTrigger);
    expect(await screen.findByText('Journal')).toBeInTheDocument();
    // Popover should NOT list 'Purchase' as an option inside the voucher type popover
    const popover = screen.getByRole('dialog', { name: /Expense Voucher Type/i });
    expect(within(popover).getByText('Expenses Journal')).toBeInTheDocument();
    expect(within(popover).getByText('Journal')).toBeInTheDocument();
    expect(within(popover).queryByText('Purchase')).not.toBeInTheDocument();
    fireEvent.click(within(popover).getByText('Expenses Journal'));

    // Change Default Voucher Date to VENDOR_INVOICE and back to TODAY
    const defaultDateTrigger = within(card as HTMLElement).getByRole('combobox', { name: /Expense Default Voucher Date/i });
    fireEvent.keyDown(defaultDateTrigger, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Vendor Invoice Date/i }));
    fireEvent.keyDown(defaultDateTrigger, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Today/i }));

    // Set Expense Line Ref Source to AUTO (via VENDOR_INVOICE -> AUTO)
    const refSourceTrigger = within(card as HTMLElement).getByRole('combobox', { name: /Expense Line Ref Source/i });
    fireEvent.keyDown(refSourceTrigger, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Vendor Invoice/i }));
    fireEvent.keyDown(refSourceTrigger, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Auto/i }));

    // Set Expense Go-Live Date
    const goLiveInput = within(card as HTMLElement).getByLabelText(/Expense Go-Live Date/i);
    fireEvent.change(goLiveInput, { target: { value: '2026-10-01' } });

    const saveBtn = within(card as HTMLElement).getByRole('button', { name: /Save Settings/i });
    fireEvent.click(saveBtn);

    await waitFor(() => {
      expect(tallyService.saveSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          expenseVoucherType: 'Expenses Journal',
          expenseCgstLedger: 'CGST Receivable',
          expenseSgstLedger: 'SGST Receivable',
          expenseIgstLedger: 'IGST Receivable',
          expenseTdsLedger: 'TDS - Contract',
          expenseRoundOffLedger: 'Round Off',
          expenseDefaultVoucherDate: 'TODAY',
          expenseLineRefSource: 'AUTO',
          expenseGoLiveDate: '2026-10-01',
        }),
      );
    });
  });

  it('maps Service Providers with creditor auto-suggest, Bill-wise OFF warning, and per-vendor lineRefSource / tdsLedger / narrationTemplate overrides', async () => {
    vi.mocked(tallyService.getCachedMasters).mockResolvedValue({
      ledgers: [
        { name: 'MANTHRA SHIPPING', parentGroup: 'Creditors- Expenses', isBillwiseOn: true, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Ennore Cargo Services', parentGroup: 'Sundry Creditors', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Manthra Direct Expense', parentGroup: 'Direct Expenses', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'TDS - Contract', parentGroup: 'Duties & Taxes', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'TDS - 194J', parentGroup: 'Duties & Taxes', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
      ],
      voucherTypes: [],
      lastSyncedAt: '2026-12-18T10:00:00Z',
    });

    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'sp-1',
        name: 'MANTHRA SHIPPING',
        gstin: '33AAACM1234A1Z5',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '2026-01-01T00:00:00Z',
      },
      {
        id: 'sp-2',
        name: 'Ennore Cargo',
        gstin: '33AAACE5678B1Z2',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '2026-01-01T00:00:00Z',
      },
    ]);

    renderPage();

    const spTab = await screen.findByRole('tab', { name: /Service Providers/i });
    fireEvent.mouseDown(spTab, { button: 0 });
    fireEvent.click(spTab);

    expect(await screen.findByText('MANTHRA SHIPPING')).toBeInTheDocument();
    expect(screen.getByText('Ennore Cargo')).toBeInTheDocument();

    // Auto-suggest matches Creditors- Expenses / Sundry Creditors ledgers
    const autoBtn = screen.getByRole('button', { name: /Auto-Suggest Matches/i });
    fireEvent.click(autoBtn);

    await waitFor(() => {
      expect(screen.getByText(/Unsaved mapping changes/i)).toBeInTheDocument();
    });
    expect(tallyService.saveExpenseMappings).not.toHaveBeenCalled();

    // Ennore Cargo mapped to Ennore Cargo Services (isBillwiseOn: false) shows Bill-wise OFF warning
    const ennoreRow = screen.getByText('Ennore Cargo').closest('tr')!;
    expect(within(ennoreRow).getByText(/Bill-wise Off in Tally/i)).toBeInTheDocument();

    // Set per-vendor lineRefSource, tdsLedger, and narrationTemplate on MANTHRA SHIPPING
    const manthraRow = screen
      .getByRole('combobox', { name: /Tally ledger for MANTHRA SHIPPING/i })
      .closest('tr')!;
    const refSelect = within(manthraRow).getByRole('combobox', { name: /Line ref source for MANTHRA SHIPPING/i });
    fireEvent.keyDown(refSelect, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Vendor Invoice/i }));

    const tdsCombo = within(manthraRow).getByRole('combobox', { name: /TDS ledger override for MANTHRA SHIPPING/i });
    fireEvent.click(tdsCombo);
    const tdsPopover = screen.getByRole('dialog', { name: /TDS ledger override for MANTHRA SHIPPING/i });
    fireEvent.click(within(tdsPopover).getByText('TDS - 194J'));

    const narrInput = within(manthraRow).getByLabelText(/Narration template override for MANTHRA SHIPPING/i);
    fireEvent.change(narrInput, { target: { value: 'Air Bill {ExpenseLabel} for {Supplier}' } });

    const saveBtn = screen.getByRole('button', { name: /Save Service Provider Mappings/i });
    fireEvent.click(saveBtn);

    await waitFor(() => {
      expect(tallyService.saveExpenseMappings).toHaveBeenCalledWith(
        expect.objectContaining({
          serviceProviderMappings: expect.arrayContaining([
            expect.objectContaining({
              serviceProviderId: 'sp-1',
              tallyLedgerName: 'MANTHRA SHIPPING',
              lineRefSource: 'VENDOR_INVOICE',
              tdsLedger: 'TDS - 194J',
              narrationTemplate: 'Air Bill {ExpenseLabel} for {Supplier}',
            }),
            expect.objectContaining({
              serviceProviderId: 'sp-2',
              tallyLedgerName: 'Ennore Cargo Services',
              lineRefSource: 'INHERIT',
            }),
          ]),
        }),
      );
    });
  });

  it('maps Expense Types with default fallback, narrationLabel, and + Mode Override sub-rows (Air -> Clearing&Forwarding-Air)', async () => {
    vi.mocked(tallyService.getCachedMasters).mockResolvedValue({
      ledgers: [
        { name: 'Clearing & Forwarding Charges', parentGroup: 'Direct Expenses', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Clearing&Forwarding-Air', parentGroup: 'Direct Expenses', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Warehouse Charges-LCL', parentGroup: 'Direct Expenses', isBillwiseOn: true, syncedAt: '2026-12-18T10:00:00Z' },
      ],
      voucherTypes: [],
      lastSyncedAt: '2026-12-18T10:00:00Z',
    });

    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'et-cf',
        name: 'Clearing & Forwarding',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 1800,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '2026-01-01T00:00:00Z',
      },
    ]);

    vi.mocked(optionsService.listAll).mockResolvedValue({
      categories: [{ value: 'Raw Materials', label: 'Raw Materials' }],
      shipment_modes: [
        { value: 'Air', label: 'Air' },
        { value: 'LCL', label: 'LCL' },
        { value: 'FCL', label: 'FCL' },
      ],
    });

    renderPage();

    const etTab = await screen.findByRole('tab', { name: /Expense Types/i });
    fireEvent.mouseDown(etTab, { button: 0 });
    fireEvent.click(etTab);

    expect(await screen.findByText('Clearing & Forwarding')).toBeInTheDocument();

    // Map default row ledger and narrationLabel
    const defaultLedgerCombo = screen.getByRole('combobox', { name: /Tally expense ledger for Clearing & Forwarding$/i });
    fireEvent.click(defaultLedgerCombo);
    const defaultPopover = screen.getByRole('dialog', { name: /Tally expense ledger for Clearing & Forwarding$/i });
    fireEvent.click(within(defaultPopover).getByText('Clearing & Forwarding Charges'));

    const defaultNarrLabel = screen.getByLabelText(/Narration label for Clearing & Forwarding$/i);
    fireEvent.change(defaultNarrLabel, { target: { value: 'C&F Charges' } });

    // Click + Mode Override to add Air sub-row
    const addOverrideBtn = screen.getByRole('button', { name: /\+ Mode Override/i });
    fireEvent.click(addOverrideBtn);

    // Ensure mode selector defaults to or allows selecting Air
    const modeTrigger = await screen.findByRole('combobox', { name: /Shipment mode override for Clearing & Forwarding/i });
    fireEvent.keyDown(modeTrigger, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /^Air$/i }));

    // Map Air override to Clearing&Forwarding-Air and set narrationLabel
    const airLedgerCombo = screen.getByRole('combobox', { name: /Tally expense ledger for Clearing & Forwarding \(Air\)/i });
    fireEvent.click(airLedgerCombo);
    const airPopover = screen.getByRole('dialog', { name: /Tally expense ledger for Clearing & Forwarding \(Air\)/i });
    fireEvent.click(within(airPopover).getByText('Clearing&Forwarding-Air'));

    const airNarrLabel = screen.getByLabelText(/Narration label for Clearing & Forwarding \(Air\)/i);
    fireEvent.change(airNarrLabel, { target: { value: 'Air Clearing & Forwarding' } });

    const saveBtn = screen.getByRole('button', { name: /Save Expense Type Mappings/i });
    fireEvent.click(saveBtn);

    await waitFor(() => {
      expect(tallyService.saveExpenseMappings).toHaveBeenCalledWith(
        expect.objectContaining({
          expenseTypeMappings: expect.arrayContaining([
            expect.objectContaining({
              expenseTypeId: 'et-cf',
              shipmentMode: '',
              tallyExpenseLedger: 'Clearing & Forwarding Charges',
              narrationLabel: 'C&F Charges',
            }),
            expect.objectContaining({
              expenseTypeId: 'et-cf',
              shipmentMode: 'Air',
              tallyExpenseLedger: 'Clearing&Forwarding-Air',
              narrationLabel: 'Air Clearing & Forwarding',
            }),
          ]),
        }),
      );
    });
  });

  it('switches TallyAuditLogTab between Shipment Logs and Expense Logs and invokes verifyExpensePushStatus, undoExpenseManualDone, and resetExpensePushLock', async () => {
    vi.mocked(tallyService.listPushLogs).mockResolvedValue([
      {
        id: 'ship-log-1',
        shipmentId: 'sh-1',
        boeId: '',
        boeCalcId: '',
        entryKind: 'INVOICE',
        voucherType: 'Purchase',
        voucherDate: '2026-11-10',
        totalAmountInr: 100000,
        primaryRefNo: 'SH-INV-001',
        boeRefNo: '',
        refType: 'New Ref',
        narration: 'Shipment voucher',
        remoteId: 'IMPMGR-comp1-sh1-INVOICE',
        status: 'PUSHED',
        tallyMasterId: 'MID-1',
        tallyVoucherNumber: 'PUR-1',
        tallyCompanyGuid: 'guid-1',
        alteredCount: 0,
        sourceHash: 'h1',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE />',
        responseXml: '',
        errorMessage: '',
        pushedBy: 'admin',
        pushedAt: '2026-12-16T09:00:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
    ]);

    vi.mocked(tallyService.listExpensePushLogs).mockResolvedValue([
      {
        id: 'exp-log-unk',
        expenseInvoiceId: 'einv-1',
        shipmentId: 'sh-1',
        clearingAgentId: '',
        entryKind: 'EXPENSE_BILL',
        voucherType: 'Expenses Journal',
        voucherDate: '2026-11-15',
        totalAmountInr: 34350,
        primaryRefNo: 'ICKK-CHEN260827/27.08.26',
        vendorRefNo: '2026-27/TI00671/29.09.26',
        chaRefNo: '',
        chaRefTypeUsed: '',
        partyLedgerName: 'CU Global Logistics',
        narration: 'Container Charges',
        remoteId: 'IMPMGR-EXP-comp1-einv1-BILL',
        status: 'UNKNOWN',
        tallyMasterId: '',
        tallyVoucherNumber: '',
        tallyCompanyGuid: 'guid-1',
        alteredCount: 0,
        sourceHash: 'eh1',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE><EXPENSE /></ENVELOPE>',
        responseXml: '',
        errorMessage: 'Timeout',
        pushedBy: 'admin',
        pushedAt: '2026-12-18T09:00:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
      {
        id: 'exp-log-manual',
        expenseInvoiceId: 'einv-2',
        shipmentId: 'sh-2',
        clearingAgentId: 'cha-1',
        entryKind: 'EXPENSE_CHA_REIMB',
        voucherType: 'Expenses Journal',
        voucherDate: '2026-11-25',
        totalAmountInr: 52978,
        primaryRefNo: 'I24SL1126/071705/19.11.26/TDS',
        vendorRefNo: 'I24SL1126/071705/19.11.26',
        chaRefNo: '482A/23.11.26',
        chaRefTypeUsed: 'New Ref',
        partyLedgerName: 'MANTHRA SHIPPING',
        narration: 'Warehouse Charges',
        remoteId: 'MANUAL-einv2-CHA',
        status: 'MANUAL_DONE',
        tallyMasterId: 'MID-432',
        tallyVoucherNumber: '432',
        tallyCompanyGuid: 'guid-1',
        alteredCount: 0,
        sourceHash: 'eh2',
        sourceSnapshotJson: '{}',
        requestXml: '',
        responseXml: '',
        errorMessage: '',
        pushedBy: 'admin',
        pushedAt: '2026-12-18T09:30:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
    ]);

    vi.mocked(tallyService.verifyExpensePushStatus).mockResolvedValue({
      logId: 'exp-log-unk',
      remoteId: 'IMPMGR-EXP-comp1-einv1-BILL',
      previousStatus: 'UNKNOWN',
      currentStatus: 'PUSHED',
      foundInTally: true,
      tallyMasterId: 'MID-630',
      tallyVoucherNumber: '630',
      message: 'Verified in Tally: #630',
    });

    renderPage();

    const auditTab = await screen.findByRole('tab', { name: /Push History|Audit Log/i });
    fireEvent.mouseDown(auditTab, { button: 0 });
    fireEvent.click(auditTab);

    // Defaults to Shipment Logs
    expect(await screen.findByText('IMPMGR-comp1-sh1-INVOICE')).toBeInTheDocument();

    // Switch to Expense Logs
    const expenseLogsBtn = screen.getByRole('button', { name: /Expense Logs/i });
    fireEvent.click(expenseLogsBtn);

    await waitFor(() => {
      expect(tallyService.listExpensePushLogs).toHaveBeenCalledWith('');
    });
    expect(await screen.findByText('IMPMGR-EXP-comp1-einv1-BILL')).toBeInTheDocument();
    expect(screen.getByText('MANUAL-einv2-CHA')).toBeInTheDocument();
    expect(screen.queryByText('IMPMGR-comp1-sh1-INVOICE')).not.toBeInTheDocument();

    // Verify in Tally on UNKNOWN expense log
    const unkRow = screen.getByText('IMPMGR-EXP-comp1-einv1-BILL').closest('tr')!;
    fireEvent.click(within(unkRow).getByRole('button', { name: /Verify in Tally/i }));

    await waitFor(() => {
      expect(tallyService.verifyExpensePushStatus).toHaveBeenCalledWith('exp-log-unk');
    });

    // Undo Manual on MANUAL_DONE expense log
    const manualRow = screen.getByText('MANUAL-einv2-CHA').closest('tr')!;
    fireEvent.click(within(manualRow).getByRole('button', { name: /Undo Manual/i }));

    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText(/Reason/i), {
      target: { value: 'Booked under wrong voucher' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: /Confirm Undo/i }));

    await waitFor(() => {
      expect(tallyService.undoExpenseManualDone).toHaveBeenCalledWith(
        'exp-log-manual',
        'Booked under wrong voucher',
      );
    });

    // Switch back to Shipment Logs
    fireEvent.click(screen.getByRole('button', { name: /Shipment Logs/i }));
    expect(await screen.findByText('IMPMGR-comp1-sh1-INVOICE')).toBeInTheDocument();
  });

  it('falls back to text input for Expense Voucher Type when Journal cache is empty', async () => {
    vi.mocked(tallyService.getCachedMasters).mockResolvedValue({
      ledgers: [],
      voucherTypes: [
        { name: 'Purchase', parentType: 'Purchase', numberingMethod: 'Automatic', syncedAt: '2026-12-18T10:00:00Z' },
      ],
      lastSyncedAt: '2026-12-18T10:00:00Z',
    });

    renderPage();

    const card = await screen.findByTestId('expense-voucher-settings-card');
    const vtypeInput = within(card).getByLabelText(/Expense Voucher Type/i);
    expect(vtypeInput.tagName).toBe('INPUT');
    fireEvent.change(vtypeInput, { target: { value: 'Custom Expense Journal' } });
    fireEvent.click(within(card).getByRole('button', { name: /Save Settings/i }));

    await waitFor(() => {
      expect(tallyService.saveSettings).toHaveBeenCalledWith(
        expect.objectContaining({
          expenseVoucherType: 'Custom Expense Journal',
        }),
      );
    });
  });

  it('removes a saved Expense Type mode override and emits an empty-ledger delete entry, and auto-suggests Direct Expenses ledgers', async () => {
    vi.mocked(tallyService.getCachedMasters).mockResolvedValue({
      ledgers: [
        { name: 'Warehouse Charges', parentGroup: 'Direct Expenses', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Warehouse Charges-LCL', parentGroup: 'Direct Expenses', isBillwiseOn: true, syncedAt: '2026-12-18T10:00:00Z' },
      ],
      voucherTypes: [],
      lastSyncedAt: '2026-12-18T10:00:00Z',
    });
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'et-wh',
        name: 'Warehouse Charges',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 1800,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '2026-01-01T00:00:00Z',
      },
    ]);
    vi.mocked(tallyService.getExpenseMappings).mockResolvedValue({
      serviceProviderMappings: [],
      expenseTypeMappings: [
        {
          id: 'etm-1',
          expenseTypeId: 'et-wh',
          expenseTypeName: 'Warehouse Charges',
          shipmentMode: 'LCL',
          tallyExpenseLedger: 'Warehouse Charges-LCL',
          narrationLabel: 'LCL Warehouse',
          updatedAt: '2026-12-18T10:00:00Z',
          updatedBy: 'admin',
        },
      ],
    });

    renderPage();

    const etTab = await screen.findByRole('tab', { name: /Expense Types/i });
    fireEvent.mouseDown(etTab, { button: 0 });
    fireEvent.click(etTab);

    expect(await screen.findByDisplayValue('LCL Warehouse')).toBeInTheDocument();

    // Auto-suggest populates unmapped default row from Direct Expenses
    fireEvent.click(screen.getByRole('button', { name: /Auto-Suggest Matches/i }));
    await waitFor(() => {
      expect(screen.getByText(/Unsaved mapping changes/i)).toBeInTheDocument();
    });
    expect(tallyService.saveExpenseMappings).not.toHaveBeenCalled();

    // Remove the saved LCL override
    fireEvent.click(screen.getByRole('button', { name: /Remove LCL override for Warehouse Charges/i }));
    fireEvent.click(screen.getByRole('button', { name: /Save Expense Type Mappings/i }));

    await waitFor(() => {
      expect(tallyService.saveExpenseMappings).toHaveBeenCalledWith(
        expect.objectContaining({
          expenseTypeMappings: expect.arrayContaining([
            expect.objectContaining({
              expenseTypeId: 'et-wh',
              shipmentMode: '',
              tallyExpenseLedger: 'Warehouse Charges',
            }),
            expect.objectContaining({
              expenseTypeId: 'et-wh',
              shipmentMode: 'LCL',
              tallyExpenseLedger: '',
            }),
          ]),
        }),
      );
    });
  });

  it('supports View XML / Download XML and Reset Push Lock on Expense Logs, and enforces tally.push permission', async () => {
    vi.mocked(useAuth).mockReturnValue({
      loading: false,
      setupStatus: null,
      session: {
        sessionId: 'sess-viewer',
        userId: 'u-viewer',
        username: 'viewer1',
        role: 'viewer',
        permissions: ['data.read'],
        rememberMe: false,
        createdAt: '',
        lastActive: '',
        expiresAt: '',
      },
      permissions: ['data.read'],
      warningRemainingSeconds: null,
      logoutNotice: null,
      clearLogoutNotice: vi.fn(),
      staySignedIn: vi.fn(),
      hasPermission: (perm: string) => perm === 'data.read',
      refreshAuth: vi.fn(),
      login: vi.fn(),
      completeSetup: vi.fn(),
      logout: vi.fn(),
    });

    vi.mocked(tallyService.listExpensePushLogs).mockResolvedValue([
      {
        id: 'exp-log-inc',
        expenseInvoiceId: 'einv-9',
        shipmentId: 'sh-9',
        clearingAgentId: '',
        entryKind: 'EXPENSE_BILL',
        voucherType: 'Expenses Journal',
        voucherDate: '2026-11-20',
        totalAmountInr: 19506,
        primaryRefNo: 'DEVP/INZI260827-01/27.08.26',
        vendorRefNo: 'YLLIS102602591/16.09.26',
        chaRefNo: '',
        chaRefTypeUsed: '',
        partyLedgerName: 'YASUDA LOGISTICS',
        narration: 'LCL Charges',
        remoteId: 'IMPMGR-EXP-comp1-einv9-BILL',
        status: 'INCIDENT',
        tallyMasterId: 'MID-253',
        tallyVoucherNumber: '253',
        tallyCompanyGuid: 'guid-1',
        alteredCount: 1,
        sourceHash: 'eh9',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE><VOUCHER REMOTEID="IMPMGR-EXP-comp1-einv9-BILL" /></ENVELOPE>',
        responseXml: '<RESPONSE><ALTERED>1</ALTERED></RESPONSE>',
        errorMessage: 'Altered voucher',
        pushedBy: 'admin',
        pushedAt: '2026-12-18T10:00:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
    ]);

    const { unmount } = renderPage();

    // Expense Voucher Settings Save button must be disabled without tally.push
    const expCard = await screen.findByTestId('expense-voucher-settings-card');
    expect(within(expCard).getByRole('button', { name: /Save Settings/i })).toBeDisabled();

    // Service Providers & Expense Types tabs also disable mutations without tally.push
    const spTabRo = screen.getByRole('tab', { name: /Service Providers/i });
    fireEvent.mouseDown(spTabRo, { button: 0 });
    fireEvent.click(spTabRo);
    expect(
      await screen.findByRole('button', { name: /Save Service Provider Mappings/i }),
    ).toBeDisabled();

    const etTabRo = screen.getByRole('tab', { name: /Expense Types/i });
    fireEvent.mouseDown(etTabRo, { button: 0 });
    fireEvent.click(etTabRo);
    expect(
      await screen.findByRole('button', { name: /Save Expense Type Mappings/i }),
    ).toBeDisabled();

    // Audit Log Expense scope allows View XML / Download XML, but disables Verify & Reset without tally.push
    const auditTab = await screen.findByRole('tab', { name: /Push History|Audit Log/i });
    fireEvent.mouseDown(auditTab, { button: 0 });
    fireEvent.click(auditTab);

    fireEvent.click(screen.getByRole('button', { name: /Expense Logs/i }));
    const incRemote = await screen.findByText('IMPMGR-EXP-comp1-einv9-BILL');
    const incRow = incRemote.closest('tr')!;
    expect(within(incRow).getByRole('button', { name: /Verify in Tally/i })).toBeDisabled();
    expect(within(incRow).getByRole('button', { name: /Reset Push Lock/i })).toBeDisabled();

    fireEvent.click(within(incRow).getByRole('button', { name: /View XML/i }));
    const xmlDialog = await screen.findByRole('dialog');
    const origCreateObjectUrl = URL.createObjectURL;
    const origRevokeObjectUrl = URL.revokeObjectURL;
    const createUrlSpy = vi.fn().mockReturnValue('blob:mock-xml');
    const revokeUrlSpy = vi.fn();
    const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
    URL.createObjectURL = createUrlSpy;
    URL.revokeObjectURL = revokeUrlSpy;
    try {
      const downloadBtn = within(xmlDialog).getByRole('button', { name: /Download XML/i });
      fireEvent.click(downloadBtn);
      expect(createUrlSpy).toHaveBeenCalledTimes(1);
      expect(anchorClickSpy).toHaveBeenCalledTimes(1);
      expect(revokeUrlSpy).toHaveBeenCalledWith('blob:mock-xml');
    } finally {
      anchorClickSpy.mockRestore();
      URL.createObjectURL = origCreateObjectUrl;
      URL.revokeObjectURL = origRevokeObjectUrl;
    }
    fireEvent.click(within(xmlDialog).getAllByRole('button', { name: /Close/i })[0]!);

    unmount();

    // Re-render with tally.push permission and execute Reset Push Lock on Expense Logs
    setupDefaultMocks();
    vi.mocked(tallyService.listExpensePushLogs).mockResolvedValue([
      {
        id: 'exp-log-inc',
        expenseInvoiceId: 'einv-9',
        shipmentId: 'sh-9',
        clearingAgentId: '',
        entryKind: 'EXPENSE_BILL',
        voucherType: 'Expenses Journal',
        voucherDate: '2026-11-20',
        totalAmountInr: 19506,
        primaryRefNo: 'DEVP/INZI260827-01/27.08.26',
        vendorRefNo: 'YLLIS102602591/16.09.26',
        chaRefNo: '',
        chaRefTypeUsed: '',
        partyLedgerName: 'YASUDA LOGISTICS',
        narration: 'LCL Charges',
        remoteId: 'IMPMGR-EXP-comp1-einv9-BILL',
        status: 'INCIDENT',
        tallyMasterId: 'MID-253',
        tallyVoucherNumber: '253',
        tallyCompanyGuid: 'guid-1',
        alteredCount: 1,
        sourceHash: 'eh9',
        sourceSnapshotJson: '{}',
        requestXml: '<ENVELOPE><VOUCHER REMOTEID="IMPMGR-EXP-comp1-einv9-BILL" /></ENVELOPE>',
        responseXml: '',
        errorMessage: 'Altered voucher',
        pushedBy: 'admin',
        pushedAt: '2026-12-18T10:00:00Z',
        resetReason: '',
        resetBy: '',
        resetAt: '',
      },
    ]);

    renderPage();

    const auditTab2 = await screen.findByRole('tab', { name: /Push History|Audit Log/i });
    fireEvent.mouseDown(auditTab2, { button: 0 });
    fireEvent.click(auditTab2);
    fireEvent.click(screen.getByRole('button', { name: /Expense Logs/i }));

    await screen.findByText('IMPMGR-EXP-comp1-einv9-BILL');
    fireEvent.click(screen.getByRole('button', { name: /Reset Push Lock/i }));

    const resetDialog = await screen.findByRole('dialog');
    fireEvent.change(within(resetDialog).getByLabelText(/Reason/i), {
      target: { value: 'Deleted duplicate in Tally' },
    });
    fireEvent.click(within(resetDialog).getByRole('button', { name: /Confirm Reset/i }));

    await waitFor(() => {
      expect(tallyService.resetExpensePushLock).toHaveBeenCalledWith(
        'exp-log-inc',
        'Deleted duplicate in Tally',
      );
    });
  });

  it('canonicalizes saved Expense Type shipmentMode casing (AIR/air -> Air) in Select without marking dirty', async () => {
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'et-cf',
        name: 'Clearing & Forwarding',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 1800,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '2026-01-01T00:00:00Z',
      },
      {
        id: 'et-wh',
        name: 'Warehouse Charges',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 1800,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '2026-01-01T00:00:00Z',
      },
    ]);
    vi.mocked(tallyService.getExpenseMappings).mockResolvedValue({
      serviceProviderMappings: [],
      expenseTypeMappings: [
        {
          id: 'etm-air',
          expenseTypeId: 'et-cf',
          expenseTypeName: 'Clearing & Forwarding',
          shipmentMode: 'AIR',
          tallyExpenseLedger: 'Clearing&Forwarding-Air',
          narrationLabel: 'Air C&F',
          updatedAt: '2026-12-18T10:00:00Z',
          updatedBy: 'admin',
        },
        {
          id: 'etm-air-lower',
          expenseTypeId: 'et-wh',
          expenseTypeName: 'Warehouse Charges',
          shipmentMode: 'air',
          tallyExpenseLedger: 'Warehouse Charges-Air',
          narrationLabel: 'Air Warehouse',
          updatedAt: '2026-12-18T10:00:00Z',
          updatedBy: 'admin',
        },
      ],
    });
    vi.mocked(optionsService.listAll).mockResolvedValue({
      categories: [{ value: 'Raw Materials', label: 'Raw Materials' }],
      shipment_modes: [{ value: 'air', label: 'Air Freight' }],
    });

    renderPage();

    const etTab = await screen.findByRole('tab', { name: /Expense Types/i });
    fireEvent.mouseDown(etTab, { button: 0 });
    fireEvent.click(etTab);

    const cfModeTrigger = await screen.findByRole('combobox', {
      name: /Shipment mode override for Clearing & Forwarding/i,
    });
    const whModeTrigger = screen.getByRole('combobox', {
      name: /Shipment mode override for Warehouse Charges/i,
    });
    expect(cfModeTrigger).toHaveTextContent('Air');
    expect(cfModeTrigger).not.toHaveTextContent('Select mode...');
    expect(whModeTrigger).toHaveTextContent('Air');
    expect(screen.queryByText(/Unsaved mapping changes/i)).not.toBeInTheDocument();
  });

  it('auto-suggests mode-specific Direct Expenses ledger (Clearing&Forwarding-Air) for mode overrides without falling back to generic row name', async () => {
    vi.mocked(tallyService.getCachedMasters).mockResolvedValue({
      ledgers: [
        { name: 'Clearing & Forwarding Charges', parentGroup: 'Direct Expenses', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
        { name: 'Clearing&Forwarding-Air', parentGroup: 'Direct Expenses', isBillwiseOn: false, syncedAt: '2026-12-18T10:00:00Z' },
      ],
      voucherTypes: [],
      lastSyncedAt: '2026-12-18T10:00:00Z',
    });
    vi.mocked(expenseService.listExpenseTypes).mockResolvedValue([
      {
        id: 'et-cf',
        name: 'Clearing & Forwarding',
        defaultCgstRateBp: 900,
        defaultSgstRateBp: 900,
        defaultIgstRateBp: 1800,
        defaultTdsRateBp: 200,
        isActive: true,
        createdAt: '2026-01-01T00:00:00Z',
      },
    ]);

    renderPage();

    const etTab = await screen.findByRole('tab', { name: /Expense Types/i });
    fireEvent.mouseDown(etTab, { button: 0 });
    fireEvent.click(etTab);

    // Add two mode overrides: Air (first unused) and FCL (second unused, no FCL ledger in cache)
    const addOverrideBtn = await screen.findByRole('button', {
      name: /\+ Mode Override for Clearing & Forwarding/i,
    });
    fireEvent.click(addOverrideBtn);
    fireEvent.click(addOverrideBtn);

    // Auto-suggest should match default -> Clearing & Forwarding Charges,
    // Air override -> Clearing&Forwarding-Air (Pass 3), and leave FCL unmapped
    fireEvent.click(screen.getByRole('button', { name: /Auto-Suggest Matches/i }));

    await waitFor(() => {
      expect(
        screen.getByRole('combobox', {
          name: /Tally expense ledger for Clearing & Forwarding \(Air\)/i,
        }),
      ).toHaveTextContent('Clearing&Forwarding-Air');
    });

    expect(
      screen.getByRole('combobox', {
        name: /Tally expense ledger for Clearing & Forwarding$/i,
      }),
    ).toHaveTextContent('Clearing & Forwarding Charges');

    const fclCombo = screen.getByRole('combobox', {
      name: /Tally expense ledger for Clearing & Forwarding \(FCL\)/i,
    });
    expect(fclCombo).toHaveTextContent('(Unmapped / Use Default)');
    expect(fclCombo).not.toHaveTextContent('Clearing & Forwarding Charges');
  });

  it('surfaces load error and prevents saving expense mappings when getExpenseMappings rejects', async () => {
    vi.mocked(tallyService.getExpenseMappings).mockRejectedValue(
      new Error('Failed to query tally_service_provider_mappings'),
    );
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'sp-1',
        name: 'MANTHRA SHIPPING',
        gstin: '33AAACM1234A1Z5',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '2026-01-01T00:00:00Z',
      },
    ]);

    renderPage();

    expect(await screen.findByText(/Failed to load Tally configuration/i)).toBeInTheDocument();
    expect(
      screen.getByText(/Failed to query tally_service_provider_mappings/i),
    ).toBeInTheDocument();

    const spTab = screen.getByRole('tab', { name: /Service Providers/i });
    fireEvent.mouseDown(spTab, { button: 0 });
    fireEvent.click(spTab);

    const saveSpBtn = await screen.findByRole('button', {
      name: /Save Service Provider Mappings/i,
    });
    expect(saveSpBtn).toBeDisabled();
    fireEvent.click(saveSpBtn);
    expect(tallyService.saveExpenseMappings).not.toHaveBeenCalled();

    const etTab = screen.getByRole('tab', { name: /Expense Types/i });
    fireEvent.mouseDown(etTab, { button: 0 });
    fireEvent.click(etTab);
    expect(
      await screen.findByRole('button', { name: /Save Expense Type Mappings/i }),
    ).toBeDisabled();
  });

  it('blocks saving Service Provider overrides without a Tally Ledger and surfaces toast.error', async () => {
    vi.mocked(expenseService.listServiceProviders).mockResolvedValue([
      {
        id: 'sp-1',
        name: 'MANTHRA SHIPPING',
        gstin: '33AAACM1234A1Z5',
        state: 'Tamil Nadu',
        gstTreatment: 'AUTO',
        contactPerson: '',
        contactEmail: '',
        contactPhone: '',
        createdAt: '2026-01-01T00:00:00Z',
      },
    ]);

    renderPage();

    const spTab = await screen.findByRole('tab', { name: /Service Providers/i });
    fireEvent.mouseDown(spTab, { button: 0 });
    fireEvent.click(spTab);

    const manthraRow = (
      await screen.findByRole('combobox', { name: /Tally ledger for MANTHRA SHIPPING/i })
    ).closest('tr')!;

    // Set Line Ref Source override without selecting a Tally Ledger
    const refSelect = within(manthraRow).getByRole('combobox', {
      name: /Line ref source for MANTHRA SHIPPING/i,
    });
    fireEvent.keyDown(refSelect, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Vendor Invoice/i }));

    fireEvent.click(screen.getByRole('button', { name: /Save Service Provider Mappings/i }));

    expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('MANTHRA SHIPPING'));
    expect(tallyService.saveExpenseMappings).not.toHaveBeenCalled();

    // Reset Line Ref Source back to Inherit, then set Narration override without Tally Ledger
    vi.mocked(toast.error).mockClear();
    fireEvent.keyDown(refSelect, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: /Inherit/i }));
    fireEvent.change(
      within(manthraRow).getByLabelText(/Narration template override for MANTHRA SHIPPING/i),
      { target: { value: 'Custom {ExpenseLabel}' } },
    );

    fireEvent.click(screen.getByRole('button', { name: /Save Service Provider Mappings/i }));

    expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('MANTHRA SHIPPING'));
    expect(tallyService.saveExpenseMappings).not.toHaveBeenCalled();
  });
});
