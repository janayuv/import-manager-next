import { describe, expect, it } from 'vitest';
import { makeExpensePreviewsFixture } from '@/pages/__fixtures__/tally-expense-fixtures';
import type { TallyExpenseLog } from '@/services/tally-service';
import {
  allocOverrideKey,
  buildExpensePushRequest,
  editsFromVoucherPreview,
  emptyExpenseEdits,
  findDuplicateVoucherNumbers,
} from './tally-expense-preview-utils';

function makeBillLog(overrides: Partial<TallyExpenseLog> = {}): TallyExpenseLog {
  return {
    id: 'log-bill-1',
    expenseInvoiceId: 'EXP-CHA-1',
    shipmentId: 'SHP-102',
    clearingAgentId: 'sp-manthra',
    entryKind: 'EXPENSE_BILL',
    voucherType: 'Expenses Journal',
    voucherDate: '2026-10-14',
    totalAmountInr: 51684,
    primaryRefNo: 'DEVP/INZI260730-01/30.07.26',
    vendorRefNo: 'KINVLCL262715765/09.10.26',
    chaRefNo: '',
    chaRefTypeUsed: '',
    partyLedgerName: 'Kailash CFS',
    narration: 'Warehouse Charges',
    remoteId: 'IMPMGR-EXP-comp-1-EXP-CHA-1-BILL',
    status: 'PUSHED',
    tallyMasterId: 'MID-230',
    tallyVoucherNumber: '230',
    tallyCompanyGuid: 'guid-ici-1',
    alteredCount: 0,
    sourceHash: 'hash-exp-bill-1',
    sourceSnapshotJson: '{}',
    requestXml: '',
    responseXml: '',
    errorMessage: '',
    pushedBy: 'admin',
    pushedAt: '2026-12-18T11:00:00Z',
    resetReason: '',
    resetBy: '',
    resetAt: '',
    ...overrides,
  };
}

describe('tally-expense-preview-utils', () => {
  describe('buildExpensePushRequest', () => {
    it('uses persisted billLog.voucherDate for CHA when billLog is PUSHED or MANUAL_DONE', () => {
      const previews = makeExpensePreviewsFixture();
      const chaEdits = {
        ...editsFromVoucherPreview(previews.cha),
        voucherDate: '2026-10-20',
      };
      const billEdits = {
        ...editsFromVoucherPreview(previews.bill),
        voucherDate: '2026-10-20',
      };

      const pushedReq = buildExpensePushRequest({
        expenseInvoiceId: 'EXP-CHA-1',
        kind: 'EXPENSE_CHA_REIMB',
        preview: previews.cha,
        edits: chaEdits,
        billEdits,
        billLog: makeBillLog({ status: 'PUSHED', voucherDate: '2026-10-14' }),
      });

      expect(pushedReq.billVoucherDate).toBe('2026-10-14');
      expect(pushedReq.expectedSourceHash).toBe(previews.cha!.sourceHash);

      const manualReq = buildExpensePushRequest({
        expenseInvoiceId: 'EXP-CHA-1',
        kind: 'EXPENSE_CHA_REIMB',
        preview: previews.cha,
        edits: chaEdits,
        billEdits,
        billLog: makeBillLog({ status: 'MANUAL_DONE', voucherDate: '2026-10-12' }),
      });

      expect(manualReq.billVoucherDate).toBe('2026-10-12');
    });

    it('falls back to billEdits.voucherDate for CHA when there is no billLog and omits billVoucherDate for Bill', () => {
      const previews = makeExpensePreviewsFixture();
      const chaEdits = {
        ...editsFromVoucherPreview(previews.cha),
        voucherDate: '2026-10-20',
      };
      const billEdits = {
        ...editsFromVoucherPreview(previews.bill),
        voucherDate: ' 2026-10-20 ',
      };

      const chaReq = buildExpensePushRequest({
        expenseInvoiceId: 'EXP-CHA-1',
        kind: 'EXPENSE_CHA_REIMB',
        preview: previews.cha,
        edits: chaEdits,
        billEdits,
        billLog: null,
      });

      expect(chaReq.billVoucherDate).toBe('2026-10-20');

      const billReq = buildExpensePushRequest({
        expenseInvoiceId: 'EXP-CHA-1',
        kind: 'EXPENSE_BILL',
        preview: previews.bill,
        edits: billEdits,
        billLog: makeBillLog({ status: 'PUSHED', voucherDate: '2026-10-14' }),
      });

      expect(billReq.billVoucherDate).toBeUndefined();
      expect(billReq.voucherDate).toBe('2026-10-20');
    });

    it('includes allocOverrides by default and drops billAllocationOverrides when dropAllocOverrides is true', () => {
      const previews = makeExpensePreviewsFixture();
      const ovKey = allocOverrideKey('Kailash CFS', 'KINVLCL262715765/09.10.26');
      const edits = {
        ...editsFromVoucherPreview(previews.bill),
        allocOverrides: {
          [ovKey]: {
            ledger: 'Kailash CFS',
            refNo: 'KINVLCL262715765/09.10.26',
            refType: 'Agst Ref',
          },
        },
      };

      const withOverrides = buildExpensePushRequest({
        expenseInvoiceId: 'EXP-CHA-1',
        kind: 'EXPENSE_BILL',
        preview: previews.bill,
        edits,
      });
      expect(withOverrides.billAllocationOverrides).toEqual([
        {
          ledger: 'Kailash CFS',
          refNo: 'KINVLCL262715765/09.10.26',
          refType: 'Agst Ref',
        },
      ]);

      const dropped = buildExpensePushRequest({
        expenseInvoiceId: 'EXP-CHA-1',
        kind: 'EXPENSE_BILL',
        preview: previews.bill,
        edits,
        dropAllocOverrides: true,
      });
      expect(dropped.billAllocationOverrides).toBeUndefined();

      const empty = buildExpensePushRequest({
        expenseInvoiceId: 'EXP-CHA-1',
        kind: 'EXPENSE_BILL',
        preview: null,
        edits: emptyExpenseEdits(),
      });
      expect(empty.billAllocationOverrides).toBeUndefined();
      expect(empty.expectedSourceHash).toBe('');
    });
  });

  describe('findDuplicateVoucherNumbers', () => {
    it('returns keys with duplicate voucher numbers ignoring case, whitespace, and blanks', () => {
      const dupes = findDuplicateVoucherNumbers([
        { key: 'a', voucherNumber: '640' },
        { key: 'b', voucherNumber: ' 640 ' },
        { key: 'c', voucherNumber: '' },
      ]);
      expect(dupes).toEqual(new Set(['a', 'b']));

      const caseDupes = findDuplicateVoucherNumbers([
        { key: 'k1', voucherNumber: 'EXP/26-27/01' },
        { key: 'k2', voucherNumber: 'exp/26-27/01' },
        { key: 'k3', voucherNumber: '   ' },
        { key: 'k4', voucherNumber: 'EXP/26-27/02' },
      ]);
      expect(caseDupes).toEqual(new Set(['k1', 'k2']));

      const noDupes = findDuplicateVoucherNumbers([
        { key: 'x', voucherNumber: '101' },
        { key: 'y', voucherNumber: '102' },
        { key: 'z', voucherNumber: '' },
      ]);
      expect(noDupes.size).toBe(0);
    });
  });
});
