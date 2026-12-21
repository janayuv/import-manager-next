import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { TallyBatchExpensePreviewDialog } from '@/components/tally/TallyBatchExpensePreviewDialog';
import type { SelectedBatchExpenseItem } from '@/components/tally/TallyShipmentExpensesPanel';
import { downloadXmlText, groupExpenseRowsByShipment } from '@/components/tally/tally-expense-helpers';
import { useAuth } from '@/contexts/AuthContext';
import {
  baseSettings,
  makeExpensePreviewsFixture,
  queueFixtures,
} from '@/pages/__fixtures__/tally-expense-fixtures';
import {
  tallyService,
  type TallyExpenseLog,
  type TallyExpensePreviews,
  type TallyExpenseQueueRow,
  type TallyPushResult,
  type TallySafetyReport,
  type TallySettings,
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
}));

vi.mock('@/components/tally/tally-expense-helpers', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/components/tally/tally-expense-helpers')>();
  return {
    ...actual,
    downloadXmlText: vi.fn(),
  };
});

vi.mock('@/services/tally-service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/services/tally-service')>();
  return {
    ...actual,
    tallyService: {
      getSettings: vi.fn(),
      previewExpenseVouchers: vi.fn(),
      runExpenseSafetyCheck: vi.fn(),
      exportExpenseVoucherXml: vi.fn(),
      pushExpenseVoucher: vi.fn(),
      pushBothExpenseVouchers: vi.fn(),
    },
  };
});

function createDeferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeReport(
  entryKind: string,
  options: { canPush?: boolean; canExportXml?: boolean; status?: 'PASS' | 'WARN' | 'BLOCK'; message?: string } = {},
): TallySafetyReport {
  const status = options.status ?? 'PASS';
  const canPush = options.canPush ?? status !== 'BLOCK';
  const canExportXml = options.canExportXml ?? status !== 'BLOCK';
  return {
    shipmentId: 'SHP-102',
    entryKind,
    canPush,
    canExportXml,
    livePushEnabled: true,
    booksPeriodVerified: true,
    checks: [
      {
        id: 'local_lock_and_eligibility',
        name: 'Local Lock & Eligibility',
        status,
        passed: status !== 'BLOCK',
        message: options.message ?? `Check ${status} for ${entryKind}`,
      },
    ],
    blockingReasons: status === 'BLOCK' ? [options.message ?? 'Blocked'] : [],
    warnings: status === 'WARN' ? [options.message ?? 'Warning'] : [],
  };
}

function makePushResult(
  entryKind: string,
  status: string,
  overrides: Partial<TallyPushResult> = {},
): TallyPushResult {
  return {
    logId: `log-${entryKind}-${status}`,
    entryKind,
    status,
    adopted: false,
    remoteId: `REMOTE-${entryKind}`,
    tallyMasterId: status === 'PUSHED' ? 'MID-100' : '',
    tallyVoucherNumber: status === 'PUSHED' ? '100' : '',
    alteredCount: 0,
    message: `${entryKind}: ${status}`,
    safetyReport: makeReport(entryKind, { canPush: status !== 'BLOCKED' }),
    ...overrides,
  };
}

const rowById = (id: string): TallyExpenseQueueRow => {
  const found = queueFixtures.find((r) => r.expenseInvoiceId === id);
  if (!found) throw new Error(`Missing fixture ${id}`);
  return found;
};

const liveSettings: TallySettings = {
  ...baseSettings,
  livePushEnabled: true,
};

const shipmentGroup = groupExpenseRowsByShipment(queueFixtures).find((g) => g.shipmentId === 'SHP-102')!;

function makeDirectPreviews(expenseInvoiceId = 'EXP-DIRECT-1', invoiceNo = '2026-27/TI00671'): TallyExpensePreviews {
  const base = makeExpensePreviewsFixture();
  return {
    ...base,
    expenseInvoiceId,
    shipmentId: 'SHP-101',
    isPaidByClearingAgent: false,
    chaRefAutoReason: '',
    bill: {
      ...base.bill!,
      expenseInvoiceId,
      shipmentId: 'SHP-101',
      partyLedgerName: 'CU Global Logistics',
      invoiceNumber: invoiceNo,
      totalAmountInr: 34350,
      totalDrInr: 34350,
      totalCrInr: 34350,
      remoteId: `IMPMGR-EXP-comp-1-${expenseInvoiceId}-BILL`,
      sourceHash: `hash-${expenseInvoiceId}-bill`,
    },
    cha: null,
    logs: [],
  };
}

function makeExpenseLog(overrides: Partial<TallyExpenseLog>): TallyExpenseLog {
  return {
    id: 'log-1',
    expenseInvoiceId: 'EXP-CHA-1',
    shipmentId: 'SHP-102',
    clearingAgentId: 'sp-manthra',
    entryKind: 'EXPENSE_BILL',
    voucherType: 'Expenses Journal',
    voucherDate: '2026-10-16',
    totalAmountInr: 50808,
    primaryRefNo: '',
    vendorRefNo: '',
    chaRefNo: '',
    chaRefTypeUsed: '',
    partyLedgerName: '',
    narration: '',
    remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
    status: 'PUSHED',
    tallyMasterId: 'MID-1',
    tallyVoucherNumber: '1',
    tallyCompanyGuid: 'guid-ici-1',
    alteredCount: 0,
    sourceHash: 's1',
    sourceSnapshotJson: '',
    requestXml: '',
    responseXml: '',
    errorMessage: '',
    pushedBy: 'admin',
    pushedAt: '2026-10-16T10:00:00Z',
    resetReason: '',
    resetBy: '',
    resetAt: '',
    ...overrides,
  };
}

function makeCha2Previews(billLogDate = '2026-10-16'): TallyExpensePreviews {
  const base = makeExpensePreviewsFixture();
  return {
    ...base,
    expenseInvoiceId: 'EXP-CHA-2',
    isPaidByClearingAgent: true,
    bill: {
      ...base.bill!,
      expenseInvoiceId: 'EXP-CHA-2',
      invoiceNumber: 'MAAGILI260900290',
      voucherDate: billLogDate,
      remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-2-BILL',
    },
    cha: {
      ...base.cha!,
      expenseInvoiceId: 'EXP-CHA-2',
      invoiceNumber: 'MAAGILI260900290',
      voucherDate: '2026-10-16',
      remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-2-CHA',
    },
    logs: [
      makeExpenseLog({
        id: 'log-cha2-bill',
        expenseInvoiceId: 'EXP-CHA-2',
        entryKind: 'EXPENSE_BILL',
        status: 'PUSHED',
        remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-2-BILL',
        tallyMasterId: 'MID-232',
        tallyVoucherNumber: '232',
        voucherDate: billLogDate,
      }),
    ],
  };
}

function setupAuth(permissions = ['data.read', 'data.write', 'tally.push']) {
  vi.mocked(useAuth).mockReturnValue({
    loading: false,
    setupStatus: null,
    session: null,
    permissions,
    warningRemainingSeconds: null,
    logoutNotice: null,
    clearLogoutNotice: vi.fn(),
    staySignedIn: vi.fn(),
    hasPermission: (p: string) => permissions.includes(p),
    refreshAuth: vi.fn(),
    login: vi.fn(),
    completeSetup: vi.fn(),
    logout: vi.fn(),
  });
}

describe('TallyBatchExpensePreviewDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setupAuth();
    vi.mocked(tallyService.getSettings).mockResolvedValue({ ...liveSettings });
    vi.mocked(tallyService.previewExpenseVouchers).mockImplementation(async (id) => {
      if (id === 'EXP-CHA-1') return makeExpensePreviewsFixture();
      if (id === 'EXP-CHA-2') return makeCha2Previews();
      return makeDirectPreviews(id);
    });
    vi.mocked(tallyService.runExpenseSafetyCheck).mockImplementation(async (req) =>
      makeReport(req.entryKind),
    );
    vi.mocked(tallyService.exportExpenseVoucherXml).mockImplementation(async (req) => ({
      logId: `log-xml-${req.expenseInvoiceId}-${req.entryKind}`,
      entryKind: req.entryKind,
      fileName: `tally-${req.entryKind.toLowerCase()}-${req.expenseInvoiceId}.xml`,
      remoteId: `REMOTE-${req.expenseInvoiceId}-${req.entryKind}`,
      tallyCompanyName: 'INZI Controls - ICI',
      booksPeriodVerified: false,
      notice: 'Books period not verified (offline XML export)',
      xmlContent: `<ENVELOPE>${req.expenseInvoiceId}-${req.entryKind}</ENVELOPE>`,
      safetyReport: makeReport(req.entryKind, { canPush: false, canExportXml: true }),
    }));
    vi.mocked(tallyService.pushExpenseVoucher).mockImplementation(async (req) =>
      makePushResult(req.entryKind, 'PUSHED'),
    );
    vi.mocked(tallyService.pushBothExpenseVouchers).mockResolvedValue({
      bill: makePushResult('EXPENSE_BILL', 'PUSHED'),
      cha: makePushResult('EXPENSE_CHA_REIMB', 'PUSHED'),
      allSucceeded: true,
      summary: 'Bill: PUSHED; CHA: PUSHED',
    });
  });

  it('1. opening fetches previews for all items and lists both with their scope labels', async () => {
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await waitFor(() => {
      expect(tallyService.previewExpenseVouchers).toHaveBeenCalledTimes(2);
    });
    expect(tallyService.previewExpenseVouchers).toHaveBeenCalledWith('EXP-CHA-1');
    expect(tallyService.previewExpenseVouchers).toHaveBeenCalledWith('EXP-DIRECT-1');

    const queue = await screen.findByRole('region', { name: /Batch queue/i });
    expect(within(queue).getByText('KINVLCL262715765')).toBeInTheDocument();
    expect(within(queue).getByText('2026-27/TI00671')).toBeInTheDocument();
    expect(within(queue).getByText('Bill + CHA')).toBeInTheDocument();
    expect(within(queue).getByText('Bill Only')).toBeInTheDocument();

    // CHA tab on BILL_AND_CHA hides safety check button and shows verbatim deferred note
    const chaTab = screen.getByRole('tab', { name: /2\. CHA Reimbursement/i });
    fireEvent.mouseDown(chaTab, { button: 0 });
    fireEvent.click(chaTab);
    expect(
      await screen.findByText(
        'CHA Reimbursement will be safety-checked and pushed automatically right after Expense Bill succeeds.',
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Run Safety Check$/i })).not.toBeInTheDocument();
  });

  it('2. Apply Date to All sets open Bill dates, skips CHA_ONLY with later Bill log date, and displays skip message', async () => {
    vi.mocked(tallyService.previewExpenseVouchers).mockImplementation(async (id) => {
      if (id === 'EXP-CHA-1') return makeExpensePreviewsFixture();
      if (id === 'EXP-CHA-2') return makeCha2Previews('2026-12-05');
      return makeDirectPreviews(id);
    });

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
      { row: rowById('EXP-CHA-2'), scope: 'CHA_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    const batchDateInput = screen.getByLabelText('Batch voucher date');
    fireEvent.change(batchDateInput, { target: { value: '2026-12-01' } });
    fireEvent.click(screen.getByRole('button', { name: /Apply Date to All/i }));

    expect(
      screen.getByText(/Skipped 1 CHA entry: date before Expense Bill date/i),
    ).toBeInTheDocument();

    // EXP-CHA-1 Bill date updated
    expect((screen.getByLabelText('Voucher Date') as HTMLInputElement).value).toBe('2026-12-01');

    // Switch to EXP-DIRECT-1 -> Bill date updated
    fireEvent.click(screen.getByText('2026-27/TI00671'));
    expect((screen.getByLabelText('Voucher Date') as HTMLInputElement).value).toBe('2026-12-01');

    // Switch to EXP-CHA-2 -> CHA date left unchanged at 2026-10-16
    fireEvent.click(screen.getByText('MAAGILI260900290'));
    expect((screen.getByLabelText('Voucher Date') as HTMLInputElement).value).toBe('2026-10-16');
  });

  it('3. Run Safety Checks (All) runs sequentially one call at a time and keeps Push disabled until all pass', async () => {
    const firstCheck = createDeferred<TallySafetyReport>();
    const secondCheck = createDeferred<TallySafetyReport>();
    vi.mocked(tallyService.runExpenseSafetyCheck)
      .mockReturnValueOnce(firstCheck.promise)
      .mockReturnValueOnce(secondCheck.promise);

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-CHA-2'), scope: 'CHA_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    expect(pushBtn).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));

    await waitFor(() => {
      expect(tallyService.runExpenseSafetyCheck).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.runExpenseSafetyCheck).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-1', entryKind: 'EXPENSE_BILL' }),
    );
    expect(pushBtn).toBeDisabled();

    firstCheck.resolve(makeReport('EXPENSE_BILL', { canPush: true }));

    await waitFor(() => {
      expect(tallyService.runExpenseSafetyCheck).toHaveBeenCalledTimes(2);
    });
    expect(tallyService.runExpenseSafetyCheck).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-2', entryKind: 'EXPENSE_CHA_REIMB' }),
    );
    expect(pushBtn).toBeDisabled();

    secondCheck.resolve(makeReport('EXPENSE_CHA_REIMB', { canPush: true }));

    await waitFor(() => {
      expect(pushBtn).toBeEnabled();
    });

    // If a subsequent check returns BLOCK, Push stays disabled until the blocked item is un-included
    vi.mocked(tallyService.runExpenseSafetyCheck)
      .mockResolvedValueOnce(makeReport('EXPENSE_BILL', { canPush: true, status: 'PASS' }))
      .mockResolvedValueOnce(
        makeReport('EXPENSE_CHA_REIMB', { canPush: false, status: 'BLOCK', message: 'Blocked' }),
      );

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const queue = screen.getByRole('region', { name: /Batch queue/i });
    await waitFor(() => {
      expect(within(queue).getByText('BLOCK')).toBeInTheDocument();
    });
    expect(pushBtn).toBeDisabled();

    fireEvent.click(screen.getByRole('checkbox', { name: 'Include MAAGILI260900290' }));
    await waitFor(() => {
      expect(pushBtn).toBeEnabled();
    });
  });

  it('4. happy push goes through confirmation dialog, pushes sequentially in order, and calls onMutated once', async () => {
    const callOrder: string[] = [];
    vi.mocked(tallyService.pushBothExpenseVouchers).mockImplementation(async (billReq) => {
      callOrder.push(`both:${billReq.expenseInvoiceId}`);
      return {
        bill: makePushResult('EXPENSE_BILL', 'PUSHED'),
        cha: makePushResult('EXPENSE_CHA_REIMB', 'PUSHED'),
        allSucceeded: true,
        summary: 'Bill: PUSHED; CHA: PUSHED',
      };
    });
    vi.mocked(tallyService.pushExpenseVoucher).mockImplementation(async (req) => {
      callOrder.push(`single:${req.expenseInvoiceId}`);
      return makePushResult(req.entryKind, 'PUSHED');
    });

    const onMutated = vi.fn();
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
        onMutated={onMutated}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);

    const confirmText = await screen.findByText(
      /Push 3 voucher\(s\) for 2 invoice\(s\), Net ₹84,576, to Tally company "INZI Controls - ICI"\?/i,
    );
    expect(confirmText).toBeInTheDocument();
    const confirmDialog = confirmText.closest('[role="dialog"]') as HTMLElement;
    fireEvent.click(within(confirmDialog).getByRole('button', { name: /^Push$/i }));

    await waitFor(() => {
      expect(callOrder).toEqual(['both:EXP-CHA-1', 'single:EXP-DIRECT-1']);
    });
    expect(onMutated).toHaveBeenCalledTimes(1);
  });

  it('releases the run lock and still calls onMutated when the dialog reloads during a push', async () => {
    const pending = createDeferred<Awaited<ReturnType<typeof tallyService.pushBothExpenseVouchers>>>();
    vi.mocked(tallyService.pushBothExpenseVouchers).mockReturnValue(pending.promise);

    const onMutated = vi.fn();
    const firstItems: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
    ];

    const { rerender } = render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={firstItems}
        settings={liveSettings}
        onMutated={onMutated}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());
    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Confirm Batch Tally Push/i);
    const confirmDialog = confirmText.closest('[role="dialog"]') as HTMLElement;
    fireEvent.click(within(confirmDialog).getByRole('button', { name: /^Push$/i }));

    await waitFor(() => expect(tallyService.pushBothExpenseVouchers).toHaveBeenCalledTimes(1));
    // The footer Close button (the dialog's corner X also has the accessible name "Close")
    const footerClose = () =>
      screen
        .getAllByRole('button', { name: /^Close$/i })
        .find((b) => !b.querySelector('.sr-only')) as HTMLButtonElement;
    expect(footerClose()).toBeDisabled();

    // Items change while the push is in flight -> the dialog reloads (new load sequence)
    rerender(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={[{ row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' }]}
        settings={liveSettings}
        onMutated={onMutated}
      />,
    );

    pending.resolve({
      bill: makePushResult('EXPENSE_BILL', 'PUSHED'),
      cha: makePushResult('EXPENSE_CHA_REIMB', 'PUSHED'),
      allSucceeded: true,
      summary: 'Bill: PUSHED; CHA: PUSHED',
    });

    await waitFor(() => expect(onMutated).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(footerClose()).toBeEnabled());
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i })).toBeEnabled(),
    );
  });

  it('5. CHA group guard skips later group member when earlier member ends PARTIAL, while pushing unrelated later invoice', async () => {
    vi.mocked(tallyService.pushBothExpenseVouchers).mockResolvedValue({
      bill: makePushResult('EXPENSE_BILL', 'PUSHED'),
      cha: makePushResult('EXPENSE_CHA_REIMB', 'FAILED', { message: 'CHA date invalid' }),
      allSucceeded: false,
      summary: 'Bill: PUSHED; CHA: FAILED',
    });

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-CHA-2'), scope: 'CHA_ONLY' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 4 voucher\(s\) for 3 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(tallyService.pushExpenseVoucher).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.pushExpenseVoucher).toHaveBeenCalledWith(
      expect.objectContaining({ expenseInvoiceId: 'EXP-DIRECT-1', entryKind: 'EXPENSE_BILL' }),
    );
    expect(tallyService.pushExpenseVoucher).not.toHaveBeenCalledWith(
      expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-2' }),
    );
    const queue = screen.getByRole('region', { name: /Batch queue/i });
    expect(within(queue).getByText('Partial')).toBeInTheDocument();
    expect(within(queue).getByText('Skipped')).toBeInTheDocument();
    expect(within(queue).getByText('Pushed')).toBeInTheDocument();
    expect(
      screen.getByText(/1 pushed, 1 partial, 0 failed\/blocked, 1 skipped, 0 not run/i),
    ).toBeInTheDocument();
  });

  it('6. UNKNOWN stops the batch, excludes UNKNOWN item, disables Push until Retry Failed + safety checks, and advises Verify in Tally', async () => {
    vi.mocked(tallyService.pushExpenseVoucher).mockResolvedValueOnce(
      makePushResult('EXPENSE_BILL', 'UNKNOWN', { message: 'Tally timed out during create' }),
    );

    const direct2Row: TallyExpenseQueueRow = {
      ...rowById('EXP-DIRECT-1'),
      expenseInvoiceId: 'EXP-DIRECT-2',
      invoiceNo: '2026-27/TI00672',
    };

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: direct2Row, scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
        onOpenSinglePreview={vi.fn()}
      />,
    );

    const queue = await screen.findByRole('region', { name: /Batch queue/i });
    expect(within(queue).getByText('2026-27/TI00671')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 4 voucher\(s\) for 3 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(tallyService.pushExpenseVoucher).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.pushBothExpenseVouchers).not.toHaveBeenCalled();

    expect(screen.getAllByText('Not Run')).toHaveLength(2);
    expect(screen.getByText(/Verify in Tally/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Open Single Preview/i })).toBeInTheDocument();

    // Even though backend returned safetyReport.canPush=true on UNKNOWN and NOT_RUN items had pre-run safety,
    // Push stays disabled and the UNKNOWN item is unchecked & excluded from Retry Failed.
    expect(pushBtn).toBeDisabled();
    const unknownCheckbox = screen.getByRole('checkbox', {
      name: 'Include 2026-27/TI00671',
    }) as HTMLInputElement;
    expect(unknownCheckbox.checked).toBe(false);
    expect(unknownCheckbox).toBeDisabled();

    vi.mocked(tallyService.previewExpenseVouchers).mockClear();
    vi.mocked(tallyService.runExpenseSafetyCheck).mockClear();

    fireEvent.click(screen.getByRole('button', { name: /Retry Failed/i }));

    await waitFor(() => {
      expect(tallyService.previewExpenseVouchers).toHaveBeenCalledTimes(2);
    });
    expect(tallyService.previewExpenseVouchers).not.toHaveBeenCalledWith('EXP-DIRECT-1');
    expect(pushBtn).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    await waitFor(() => expect(pushBtn).toBeEnabled());
    expect(tallyService.runExpenseSafetyCheck).toHaveBeenCalledTimes(2);
    expect(tallyService.runExpenseSafetyCheck).not.toHaveBeenCalledWith(
      expect.objectContaining({ expenseInvoiceId: 'EXP-DIRECT-1' }),
    );
  });

  it('7. Retry Failed after partial re-fetches EXP-CHA-1, updates scope to CHA Only, and pushes CHA Only after safety check', async () => {
    vi.mocked(tallyService.pushBothExpenseVouchers).mockResolvedValueOnce({
      bill: makePushResult('EXPENSE_BILL', 'PUSHED'),
      cha: makePushResult('EXPENSE_CHA_REIMB', 'FAILED', { message: 'CHA failed' }),
      allSucceeded: false,
      summary: 'Bill: PUSHED; CHA: FAILED',
    });

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-CHA-2'), scope: 'CHA_ONLY' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 4 voucher\(s\) for 3 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Retry Failed/i })).toBeInTheDocument();
    });
    expect(tallyService.pushBothExpenseVouchers).toHaveBeenCalledTimes(1);
    expect(pushBtn).toBeDisabled();

    // Next previewExpenseVouchers for EXP-CHA-1 returns logs with Bill PUSHED
    const baseCha1 = makeExpensePreviewsFixture();
    vi.mocked(tallyService.previewExpenseVouchers).mockImplementation(async (id) => {
      if (id === 'EXP-CHA-1') {
        return {
          ...baseCha1,
          logs: [
            makeExpenseLog({
              id: 'log-cha1-bill',
              expenseInvoiceId: 'EXP-CHA-1',
              entryKind: 'EXPENSE_BILL',
              status: 'PUSHED',
              remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
              tallyMasterId: 'MID-230',
              tallyVoucherNumber: '230',
              voucherDate: '2026-10-16',
            }),
          ],
        };
      }
      if (id === 'EXP-CHA-2') return makeCha2Previews();
      return makeDirectPreviews(id);
    });

    vi.mocked(tallyService.pushExpenseVoucher).mockClear();
    vi.mocked(tallyService.runExpenseSafetyCheck).mockClear();

    const queue = screen.getByRole('region', { name: /Batch queue/i });
    fireEvent.click(screen.getByRole('button', { name: /Retry Failed/i }));

    await waitFor(() => {
      // EXP-CHA-1 and EXP-CHA-2 both show CHA Only
      expect(within(queue).getAllByText('CHA Only')).toHaveLength(2);
    });
    expect(pushBtn).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmRetryText = await screen.findByText(/Push 2 voucher\(s\) for 2 invoice\(s\)/i);
    fireEvent.click(
      within(confirmRetryText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(tallyService.pushExpenseVoucher).toHaveBeenCalledTimes(2);
    });
    expect(tallyService.pushExpenseVoucher).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-1', entryKind: 'EXPENSE_CHA_REIMB' }),
    );
    expect(tallyService.pushExpenseVoucher).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-2', entryKind: 'EXPENSE_CHA_REIMB' }),
    );
    expect(tallyService.pushBothExpenseVouchers).toHaveBeenCalledTimes(1);
  });

  it('8. duplicate manual voucher numbers show Duplicate voucher number in this batch twice and disable safety checks and Push', async () => {
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    fireEvent.change(screen.getByLabelText(/^Voucher Number/i), { target: { value: '640' } });
    fireEvent.click(screen.getByText('2026-27/TI00671'));
    fireEvent.change(screen.getByLabelText(/^Voucher Number/i), { target: { value: '640' } });

    expect(screen.getAllByText('Duplicate voucher number in this batch')).toHaveLength(2);
    expect(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i })).toBeDisabled();
    expect(screen.getByRole('button', { name: /Push to Tally/i })).toBeDisabled();
  });

  it('9. close guard ignores Escape while running and Stop after current stops before next item', async () => {
    const pendingBoth = createDeferred<Awaited<ReturnType<typeof tallyService.pushBothExpenseVouchers>>>();
    vi.mocked(tallyService.pushBothExpenseVouchers).mockReturnValueOnce(pendingBoth.promise);

    const onOpenChange = vi.fn();
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={onOpenChange}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 3 voucher\(s\) for 2 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    const stopBtn = await screen.findByRole('button', { name: /Stop after current/i });
    expect(stopBtn).toBeInTheDocument();
    const closeButtons = screen.getAllByRole('button', { name: /^Close$/i });
    expect(closeButtons.some((btn) => (btn as HTMLButtonElement).disabled)).toBe(true);

    const dialog = screen.getByRole('dialog');
    fireEvent.keyDown(dialog, { key: 'Escape', code: 'Escape' });
    expect(onOpenChange).not.toHaveBeenCalledWith(false);

    fireEvent.click(stopBtn);

    pendingBoth.resolve({
      bill: makePushResult('EXPENSE_BILL', 'PUSHED'),
      cha: makePushResult('EXPENSE_CHA_REIMB', 'PUSHED'),
      allSucceeded: true,
      summary: 'Bill: PUSHED; CHA: PUSHED',
    });

    await waitFor(() => {
      expect(screen.getByText('Not Run')).toBeInTheDocument();
    });
    expect(tallyService.pushExpenseVoucher).not.toHaveBeenCalled();
  });

  it('10. provisional CHA ref locks RefType with verbatim note on second group member and omits billAllocationOverrides', async () => {
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-CHA-2'), scope: 'BILL_AND_CHA' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    // Select second member EXP-CHA-2 and open its CHA tab
    fireEvent.click(screen.getByText('MAAGILI260900290'));
    const chaTab = screen.getByRole('tab', { name: /2\. CHA Reimbursement/i });
    fireEvent.mouseDown(chaTab, { button: 0 });
    fireEvent.click(chaTab);

    expect(
      await screen.findByText(
        'Ref type for this CHA entry is resolved at push time, after the earlier invoice in this CHA group is pushed.',
      ),
    ).toBeInTheDocument();

    const refTypeSelects = screen.getAllByRole('combobox', {
      name: /Ref Type for MANTHRA SHIPPING/i,
    });
    expect(refTypeSelects.length).toBeGreaterThanOrEqual(1);
    for (const select of refTypeSelects) {
      expect(select).toBeDisabled();
    }

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 4 voucher\(s\) for 2 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(tallyService.pushBothExpenseVouchers).toHaveBeenCalledTimes(2);
    });
    const secondChaReq = vi.mocked(tallyService.pushBothExpenseVouchers).mock.calls[1]![1];
    expect(secondChaReq.expenseInvoiceId).toBe('EXP-CHA-2');
    expect(secondChaReq.billAllocationOverrides).toBeUndefined();
  });

  it('11. Phase 1a shows Phase 1a banner, hides/disables Push, and Export Selected XMLs exports Bill then CHA then next Bill in order', async () => {
    const phase1aSettings: TallySettings = {
      ...baseSettings,
      livePushEnabled: false,
    };

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={phase1aSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    expect(screen.getByText(/Phase 1a: Live Push Disabled/i)).toBeInTheDocument();
    const pushBtn = screen.queryByRole('button', { name: /Push to Tally/i });
    if (pushBtn) {
      expect(pushBtn).toBeDisabled();
    }

    fireEvent.click(screen.getByRole('button', { name: /Export Selected XMLs/i }));

    await waitFor(() => {
      expect(tallyService.exportExpenseVoucherXml).toHaveBeenCalledTimes(3);
    });
    expect(tallyService.exportExpenseVoucherXml).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-1', entryKind: 'EXPENSE_BILL' }),
    );
    expect(tallyService.exportExpenseVoucherXml).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ expenseInvoiceId: 'EXP-CHA-1', entryKind: 'EXPENSE_CHA_REIMB' }),
    );
    expect(tallyService.exportExpenseVoucherXml).toHaveBeenNthCalledWith(
      3,
      expect.objectContaining({ expenseInvoiceId: 'EXP-DIRECT-1', entryKind: 'EXPENSE_BILL' }),
    );
    expect(downloadXmlText).toHaveBeenCalledTimes(3);
  });

  it('12. thrown isWaitingForCompanySwitchError calls onCompanySwitchWaitDetected and stops the run', async () => {
    vi.mocked(tallyService.pushBothExpenseVouchers).mockRejectedValueOnce(
      new Error('Waiting for company switch to finish'),
    );

    const onCompanySwitchWaitDetected = vi.fn();
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
        onCompanySwitchWaitDetected={onCompanySwitchWaitDetected}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 3 voucher\(s\) for 2 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(onCompanySwitchWaitDetected).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.pushExpenseVoucher).not.toHaveBeenCalled();
    const queue = screen.getByRole('region', { name: /Batch queue/i });
    expect(within(queue).getByText('Failed')).toBeInTheDocument();
    expect(within(queue).getByText('Not Run')).toBeInTheDocument();
  });

  it('13. thrown error during exportExpenseVoucherXml stops the XML run and marks remaining items NOT_RUN', async () => {
    vi.mocked(tallyService.exportExpenseVoucherXml).mockRejectedValueOnce(
      new Error('XML generation failed'),
    );

    const phase1aSettings: TallySettings = {
      ...baseSettings,
      livePushEnabled: false,
    };
    const onCompanySwitchWaitDetected = vi.fn();
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={phase1aSettings}
        onCompanySwitchWaitDetected={onCompanySwitchWaitDetected}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    fireEvent.click(screen.getByRole('button', { name: /Export Selected XMLs/i }));

    await waitFor(() => {
      expect(tallyService.exportExpenseVoucherXml).toHaveBeenCalledTimes(1);
    });
    expect(downloadXmlText).not.toHaveBeenCalled();
    expect(onCompanySwitchWaitDetected).not.toHaveBeenCalled();

    const queue = screen.getByRole('region', { name: /Batch queue/i });
    expect(within(queue).getByText('Failed')).toBeInTheDocument();
    expect(within(queue).getByText('Not Run')).toBeInTheDocument();
  });

  it('14. FAILED live push with pre-HTTP safetyReport keeps Push disabled until Retry Failed and fresh safety checks', async () => {
    vi.mocked(tallyService.pushExpenseVoucher).mockResolvedValueOnce(
      makePushResult('EXPENSE_BILL', 'FAILED', { message: 'Tally rejected voucher' }),
    );

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 1 voucher\(s\) for 1 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Retry Failed/i })).toBeInTheDocument();
    });
    expect(pushBtn).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: /Retry Failed/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i })).toBeEnabled();
    });
    expect(pushBtn).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    await waitFor(() => expect(pushBtn).toBeEnabled());
  });

  it('15. INCIDENT stops batch, marks remaining NOT_RUN, shows Open Single Preview, and excludes INCIDENT from Retry Failed', async () => {
    vi.mocked(tallyService.pushExpenseVoucher).mockResolvedValueOnce(
      makePushResult('EXPENSE_BILL', 'INCIDENT', {
        alteredCount: 1,
        message: 'Unexpected ALTERED=1 on Create',
      }),
    );

    const onOpenSinglePreview = vi.fn();
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
        onOpenSinglePreview={onOpenSinglePreview}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 3 voucher\(s\) for 2 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(tallyService.pushExpenseVoucher).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.pushBothExpenseVouchers).not.toHaveBeenCalled();

    const queue = screen.getByRole('region', { name: /Batch queue/i });
    expect(within(queue).getByText('Incident')).toBeInTheDocument();
    expect(within(queue).getByText('Not Run')).toBeInTheDocument();
    expect(screen.getByText(/Batch push stopped on INCIDENT outcome/i)).toBeInTheDocument();
    expect(screen.getByText(/Verify in Tally/i)).toBeInTheDocument();
    expect(screen.getByText(/Reset Push Lock/i)).toBeInTheDocument();
    expect(pushBtn).toBeDisabled();

    const incidentCheckbox = screen.getByRole('checkbox', {
      name: 'Include 2026-27/TI00671',
    }) as HTMLInputElement;
    expect(incidentCheckbox.checked).toBe(false);
    expect(incidentCheckbox).toBeDisabled();

    const singlePreviewBtn = screen.getByRole('button', { name: /Open Single Preview/i });
    expect(singlePreviewBtn).toBeInTheDocument();
    fireEvent.click(singlePreviewBtn);
    expect(onOpenSinglePreview).toHaveBeenCalledWith('EXP-DIRECT-1');

    // Retry Failed only refreshes EXP-CHA-1 (NOT_RUN), never the INCIDENT item
    vi.mocked(tallyService.previewExpenseVouchers).mockClear();
    fireEvent.click(screen.getByRole('button', { name: /Retry Failed/i }));
    await waitFor(() => {
      expect(tallyService.previewExpenseVouchers).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.previewExpenseVouchers).toHaveBeenCalledWith('EXP-CHA-1');
    expect(tallyService.previewExpenseVouchers).not.toHaveBeenCalledWith('EXP-DIRECT-1');
    expect(incidentCheckbox.checked).toBe(false);
  });

  it('16. edits, Apply Date to All, link switch, and Include checkboxes are disabled while runExpenseSafetyCheck is pending', async () => {
    const pendingCheck = createDeferred<TallySafetyReport>();
    vi.mocked(tallyService.runExpenseSafetyCheck).mockReturnValueOnce(pendingCheck.promise);

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');

    const batchDateInput = screen.getByLabelText('Batch voucher date');
    fireEvent.change(batchDateInput, { target: { value: '2026-12-01' } });

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));

    await waitFor(() => {
      expect(tallyService.runExpenseSafetyCheck).toHaveBeenCalledTimes(1);
    });

    expect(screen.getByLabelText('Voucher Date')).toBeDisabled();
    expect(screen.getByLabelText(/Primary Ref No/i)).toBeDisabled();
    expect(screen.getByLabelText('Narration')).toBeDisabled();
    expect(screen.getByRole('button', { name: /Reset to Default/i })).toBeDisabled();
    expect(screen.getByRole('switch')).toBeDisabled();
    expect(batchDateInput).toBeDisabled();
    expect(screen.getByRole('button', { name: /Apply Date to All/i })).toBeDisabled();
    expect(screen.getByRole('checkbox', { name: 'Include KINVLCL262715765' })).toBeDisabled();
    expect(screen.getByRole('checkbox', { name: 'Include 2026-27/TI00671' })).toBeDisabled();

    pendingCheck.resolve(makeReport('EXPENSE_BILL', { canPush: true }));

    await waitFor(() => {
      expect(screen.getByLabelText('Voucher Date')).toBeEnabled();
    });
    expect(batchDateInput).toBeEnabled();
    expect(screen.getByRole('button', { name: /Apply Date to All/i })).toBeEnabled();
    expect(screen.getByRole('switch')).toBeEnabled();
    expect(screen.getByRole('checkbox', { name: 'Include KINVLCL262715765' })).toBeEnabled();
  });

  it('17. clearing Voucher Date disables Export Selected XMLs in Phase 1a', async () => {
    const phase1aSettings: TallySettings = {
      ...baseSettings,
      livePushEnabled: false,
    };
    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={phase1aSettings}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    const exportBtn = screen.getByRole('button', { name: /Export Selected XMLs/i });
    expect(exportBtn).toBeEnabled();

    fireEvent.change(screen.getByLabelText('Voucher Date'), { target: { value: '' } });
    expect(exportBtn).toBeDisabled();
  });

  it('18. BILL_AND_CHA with CHA INCIDENT stops batch, marks remaining NOT_RUN, shows Open Single Preview, and excludes from Retry Failed', async () => {
    vi.mocked(tallyService.pushBothExpenseVouchers).mockResolvedValueOnce({
      bill: makePushResult('EXPENSE_BILL', 'PUSHED'),
      cha: makePushResult('EXPENSE_CHA_REIMB', 'INCIDENT', {
        alteredCount: 1,
        message: 'Unexpected ALTERED=1 on CHA Create',
      }),
      allSucceeded: false,
      summary: 'Bill: PUSHED; CHA: INCIDENT',
    });

    const items: SelectedBatchExpenseItem[] = [
      { row: rowById('EXP-CHA-1'), scope: 'BILL_AND_CHA' },
      { row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' },
    ];

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={items}
        settings={liveSettings}
        onOpenSinglePreview={vi.fn()}
      />,
    );

    await screen.findByDisplayValue('DEVP/INZI260730-01/30.07.26');
    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));
    const pushBtn = screen.getByRole('button', { name: /Push to Tally/i });
    await waitFor(() => expect(pushBtn).toBeEnabled());

    fireEvent.click(pushBtn);
    const confirmText = await screen.findByText(/Push 3 voucher\(s\) for 2 invoice\(s\)/i);
    fireEvent.click(
      within(confirmText.closest('[role="dialog"]') as HTMLElement).getByRole('button', {
        name: /^Push$/i,
      }),
    );

    await waitFor(() => {
      expect(tallyService.pushBothExpenseVouchers).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.pushExpenseVoucher).not.toHaveBeenCalled();

    const queue = screen.getByRole('region', { name: /Batch queue/i });
    expect(within(queue).getByText('Partial')).toBeInTheDocument();
    expect(within(queue).getByText('Not Run')).toBeInTheDocument();
    expect(screen.getByText(/Batch push stopped on INCIDENT outcome/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Open Single Preview/i })).toBeInTheDocument();
    expect(pushBtn).toBeDisabled();

    const cha1Checkbox = screen.getByRole('checkbox', {
      name: 'Include KINVLCL262715765',
    }) as HTMLInputElement;
    expect(cha1Checkbox.checked).toBe(false);
    expect(cha1Checkbox).toBeDisabled();

    vi.mocked(tallyService.previewExpenseVouchers).mockClear();
    fireEvent.click(screen.getByRole('button', { name: /Retry Failed/i }));
    await waitFor(() => {
      expect(tallyService.previewExpenseVouchers).toHaveBeenCalledTimes(1);
    });
    expect(tallyService.previewExpenseVouchers).toHaveBeenCalledWith('EXP-DIRECT-1');
    expect(tallyService.previewExpenseVouchers).not.toHaveBeenCalledWith('EXP-CHA-1');
  });

  it('19. batch safety check silently refreshes offline preview warnings when booksPeriodVerified is true', async () => {
    const baseDirect = makeExpensePreviewsFixture({
      expenseInvoiceId: 'EXP-DIRECT-1',
      isPaidByClearingAgent: false,
      cha: null,
      partyRefAutoReason: 'Offline preview (Tally Prime is offline or unreachable) -> New Ref',
      bill: {
        ...makeExpensePreviewsFixture().bill!,
        expenseInvoiceId: 'EXP-DIRECT-1',
        autoRefReason: 'Offline preview (Tally Prime is offline or unreachable) -> New Ref',
        warnings: [
          'Tally live bill check unavailable (Tally Prime is offline or unreachable) — defaulting to New Ref. Check the vendor ledger for advances against this ref.',
        ],
      },
    });
    const refreshedDirect = makeExpensePreviewsFixture({
      expenseInvoiceId: 'EXP-DIRECT-1',
      isPaidByClearingAgent: false,
      cha: null,
      partyRefAutoReason: 'No pending Dr advance for KINVLCL262715765/09.10.26 in Tally -> New Ref',
      bill: {
        ...makeExpensePreviewsFixture().bill!,
        expenseInvoiceId: 'EXP-DIRECT-1',
        autoRefReason: 'No pending Dr advance for KINVLCL262715765/09.10.26 in Tally -> New Ref',
        warnings: [],
      },
    });

    vi.mocked(tallyService.previewExpenseVouchers)
      .mockResolvedValueOnce(baseDirect)
      .mockResolvedValueOnce(refreshedDirect);

    render(
      <TallyBatchExpensePreviewDialog
        open={true}
        onOpenChange={vi.fn()}
        shipment={shipmentGroup}
        items={[{ row: rowById('EXP-DIRECT-1'), scope: 'BILL_ONLY' }]}
        settings={liveSettings}
      />,
    );

    expect(
      await screen.findByText(/Check the vendor ledger for advances against this ref/i),
    ).toBeInTheDocument();

    const narrationInput = screen.getByLabelText(/Narration/i) as HTMLTextAreaElement;
    fireEvent.change(narrationInput, { target: { value: 'Batch custom narration' } });

    fireEvent.click(screen.getByRole('button', { name: /Run Safety Checks \(All\)/i }));

    await waitFor(() => {
      expect(tallyService.previewExpenseVouchers).toHaveBeenCalledTimes(2);
    });
    await waitFor(() => {
      expect(
        screen.queryByText(/Check the vendor ledger for advances against this ref/i),
      ).not.toBeInTheDocument();
    });
    expect((screen.getByLabelText(/Narration/i) as HTMLTextAreaElement).value).toBe(
      'Batch custom narration',
    );
  });
});
