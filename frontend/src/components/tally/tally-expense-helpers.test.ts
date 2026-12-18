import { describe, expect, it } from 'vitest';
import { queueFixtures } from '@/pages/__fixtures__/tally-expense-fixtures';
import type { TallyExpenseQueueRow } from '@/services/tally-service';
import {
  countBatchVouchers,
  findUnselectedEarlierChaMembers,
  getAvailableBatchScopes,
  getDefaultBatchScope,
  groupExpenseRowsByShipment,
  isRowBulkSelectable,
  isRowSelectableForBatch,
} from './tally-expense-helpers';

const byId = (id: string): TallyExpenseQueueRow => {
  const row = queueFixtures.find((r) => r.expenseInvoiceId === id);
  if (!row) {
    throw new Error(`Missing fixture row: ${id}`);
  }
  return row;
};

describe('tally-expense-helpers (shipment grouping & batch scopes)', () => {
  describe('groupExpenseRowsByShipment', () => {
    it('groups rows by shipmentId, orders CHA members contiguously, sorts actionable groups first then date desc, and skips blank shipmentId', () => {
      const blankRow: TallyExpenseQueueRow = {
        ...byId('EXP-DIRECT-1'),
        expenseInvoiceId: 'EXP-BLANK-SHP',
        shipmentId: '   ',
      };
      // Reverse CHA order in input to verify groupExpenseRowsByCha ordering inside the shipment group
      const input: TallyExpenseQueueRow[] = [
        byId('EXP-FIN-5'),
        byId('EXP-CHA-2'),
        byId('EXP-DIRECT-1'),
        byId('EXP-CHA-1'),
        byId('EXP-MAP-3'),
        byId('EXP-LEGACY-4'),
        blankRow,
      ];

      const groups = groupExpenseRowsByShipment(input);

      // Blank shipmentId row appears in no group
      expect(groups.some((g) => g.rows.some((r) => r.expenseInvoiceId === 'EXP-BLANK-SHP'))).toBe(
        false,
      );

      // SHP-102 has EXP-CHA-1 then EXP-CHA-2 in chaGroupIndex order
      const shp102 = groups.find((g) => g.shipmentId === 'SHP-102');
      expect(shp102).toBeDefined();
      expect(shp102?.rows.map((r) => r.expenseInvoiceId)).toEqual(['EXP-CHA-1', 'EXP-CHA-2']);
      expect(shp102?.actionableCount).toBe(2);
      expect(shp102?.totalNetPayableInr).toBe(50808 + 19518);

      // Groups with actionableCount > 0 come before SHP-105 (actionableCount === 0, finishedCount === 1)
      // Actionable groups: SHP-101 (2026-08-27), SHP-104 (2026-08-10), SHP-102 (2026-07-30)
      // Non-actionable groups: SHP-103 (2026-11-01, needsMapping=1), SHP-105 (2026-10-20, finished=1)
      expect(groups.map((g) => g.shipmentId)).toEqual([
        'SHP-101',
        'SHP-104',
        'SHP-102',
        'SHP-103',
        'SHP-105',
      ]);

      const shp105 = groups.find((g) => g.shipmentId === 'SHP-105');
      expect(shp105?.actionableCount).toBe(0);
      expect(shp105?.finishedCount).toBe(1);

      const shp103 = groups.find((g) => g.shipmentId === 'SHP-103');
      expect(shp103?.actionableCount).toBe(0);
      expect(shp103?.needsMappingCount).toBe(1);
    });

    it('breaks ties on equal actionableCount and shipmentInvoiceDate by shipmentInvoiceNo ascending and counts blocked rows', () => {
      const a: TallyExpenseQueueRow = {
        ...byId('EXP-DIRECT-1'),
        expenseInvoiceId: 'EXP-TIE-B',
        shipmentId: 'SHP-TIE-B',
        shipmentInvoiceNo: 'INV-B',
        shipmentInvoiceDate: '2026-09-01',
        billStatus: 'UNKNOWN',
      };
      const b: TallyExpenseQueueRow = {
        ...byId('EXP-DIRECT-1'),
        expenseInvoiceId: 'EXP-TIE-A',
        shipmentId: 'SHP-TIE-A',
        shipmentInvoiceNo: 'INV-A',
        shipmentInvoiceDate: '2026-09-01',
        billStatus: 'INCIDENT',
      };

      const groups = groupExpenseRowsByShipment([a, b]);
      expect(groups.map((g) => g.shipmentId)).toEqual(['SHP-TIE-A', 'SHP-TIE-B']);
      expect(groups[0]?.blockedCount).toBe(1);
      expect(groups[1]?.blockedCount).toBe(1);
    });
  });

  describe('getAvailableBatchScopes & getDefaultBatchScope', () => {
    it('computes expected scopes for standard queue fixtures in LIVE mode', () => {
      expect(getAvailableBatchScopes(byId('EXP-DIRECT-1'), 'LIVE')).toEqual(['BILL_ONLY']);
      expect(getDefaultBatchScope(byId('EXP-DIRECT-1'), 'LIVE')).toBe('BILL_ONLY');

      expect(getAvailableBatchScopes(byId('EXP-CHA-1'), 'LIVE')).toEqual([
        'BILL_AND_CHA',
        'BILL_ONLY',
      ]);
      expect(getDefaultBatchScope(byId('EXP-CHA-1'), 'LIVE')).toBe('BILL_AND_CHA');

      expect(getAvailableBatchScopes(byId('EXP-CHA-2'), 'LIVE')).toEqual(['CHA_ONLY']);
      expect(getDefaultBatchScope(byId('EXP-CHA-2'), 'LIVE')).toBe('CHA_ONLY');

      expect(getAvailableBatchScopes(byId('EXP-MAP-3'), 'LIVE')).toEqual([]);
      expect(getDefaultBatchScope(byId('EXP-MAP-3'), 'LIVE')).toBe('NONE');

      expect(getAvailableBatchScopes(byId('EXP-FIN-5'), 'LIVE')).toEqual([]);
      expect(getDefaultBatchScope(byId('EXP-FIN-5'), 'LIVE')).toBe('NONE');
    });

    it('treats XML_EXPORTED as open in LIVE mode and done in XML mode', () => {
      const directXmlExported: TallyExpenseQueueRow = {
        ...byId('EXP-DIRECT-1'),
        billStatus: 'XML_EXPORTED',
      };
      expect(getAvailableBatchScopes(directXmlExported, 'LIVE')).toEqual(['BILL_ONLY']);
      expect(getAvailableBatchScopes(directXmlExported, 'XML')).toEqual([]);

      const chaBillXmlExported: TallyExpenseQueueRow = {
        ...byId('EXP-CHA-1'),
        billStatus: 'XML_EXPORTED',
        chaStatus: '',
      };
      expect(getAvailableBatchScopes(chaBillXmlExported, 'LIVE')).toEqual([
        'BILL_AND_CHA',
        'BILL_ONLY',
      ]);
      expect(getAvailableBatchScopes(chaBillXmlExported, 'XML')).toEqual(['CHA_ONLY']);
    });

    it('blocks all scopes when Bill or (for CHA rows) CHA status is in ACTIVE_BLOCKING_STATUSES', () => {
      const chaUnknown: TallyExpenseQueueRow = {
        ...byId('EXP-CHA-1'),
        billStatus: '',
        chaStatus: 'UNKNOWN',
      };
      expect(getAvailableBatchScopes(chaUnknown, 'LIVE')).toEqual([]);
      expect(getAvailableBatchScopes(chaUnknown, 'XML')).toEqual([]);

      const billIncident: TallyExpenseQueueRow = {
        ...byId('EXP-DIRECT-1'),
        billStatus: 'INCIDENT',
      };
      expect(getAvailableBatchScopes(billIncident, 'LIVE')).toEqual([]);
      expect(getAvailableBatchScopes(billIncident, 'XML')).toEqual([]);

      const chaPushing: TallyExpenseQueueRow = {
        ...byId('EXP-CHA-1'),
        billStatus: '',
        chaStatus: 'PUSHING',
      };
      expect(getAvailableBatchScopes(chaPushing, 'LIVE')).toEqual([]);
    });

    it('returns BILL_ONLY for CHA row when Bill is FAILED and CHA is MANUAL_DONE', () => {
      const row: TallyExpenseQueueRow = {
        ...byId('EXP-CHA-1'),
        billStatus: 'FAILED',
        chaStatus: 'MANUAL_DONE',
      };
      expect(getAvailableBatchScopes(row, 'LIVE')).toEqual(['BILL_ONLY']);
      expect(getAvailableBatchScopes(row, 'XML')).toEqual(['BILL_ONLY']);
    });

    it('returns [] when row is not eligible', () => {
      const ineligible: TallyExpenseQueueRow = {
        ...byId('EXP-DIRECT-1'),
        eligible: false,
      };
      expect(getAvailableBatchScopes(ineligible, 'LIVE')).toEqual([]);
    });
  });

  describe('isRowSelectableForBatch & isRowBulkSelectable', () => {
    it('allows legacy rows for manual batch selection but excludes them from bulk select-all', () => {
      const legacy = byId('EXP-LEGACY-4');
      expect(isRowSelectableForBatch(legacy, 'LIVE')).toBe(true);
      expect(isRowBulkSelectable(legacy, 'LIVE')).toBe(false);

      const direct = byId('EXP-DIRECT-1');
      expect(isRowSelectableForBatch(direct, 'LIVE')).toBe(true);
      expect(isRowBulkSelectable(direct, 'LIVE')).toBe(true);

      const finished = byId('EXP-FIN-5');
      expect(isRowSelectableForBatch(finished, 'LIVE')).toBe(false);
      expect(isRowBulkSelectable(finished, 'LIVE')).toBe(false);
    });
  });

  describe('countBatchVouchers', () => {
    it('sums voucher counts across scopes', () => {
      expect(
        countBatchVouchers([
          { scope: 'BILL_AND_CHA' },
          { scope: 'BILL_ONLY' },
          { scope: 'CHA_ONLY' },
          { scope: 'NONE' },
        ]),
      ).toBe(4);
    });
  });

  describe('findUnselectedEarlierChaMembers', () => {
    it('returns earlier unfinished CHA group members not in selectedIds', () => {
      const cha1 = byId('EXP-CHA-1');
      const cha2 = byId('EXP-CHA-2');
      const shp102Rows = [cha1, cha2];

      expect(findUnselectedEarlierChaMembers(cha2, shp102Rows, new Set(['EXP-CHA-2']))).toEqual([
        cha1,
      ]);
      expect(
        findUnselectedEarlierChaMembers(cha2, shp102Rows, new Set(['EXP-CHA-1', 'EXP-CHA-2'])),
      ).toEqual([]);
    });

    it('finds earlier members in other shipments when given the full queue', () => {
      const cha1Elsewhere: TallyExpenseQueueRow = {
        ...byId('EXP-CHA-1'),
        shipmentId: 'SHP-201',
        shipmentInvoiceNo: 'OTHER/INV-01',
      };
      const cha2 = byId('EXP-CHA-2');
      expect(
        findUnselectedEarlierChaMembers(cha2, [cha1Elsewhere, cha2], new Set(['EXP-CHA-2'])),
      ).toEqual([cha1Elsewhere]);
    });

    it('treats an earlier member outside chaCoveredIds (e.g. selected as Bill Only) as uncovered', () => {
      const cha1 = byId('EXP-CHA-1');
      const cha2 = byId('EXP-CHA-2');
      // EXP-CHA-1 is selected but as BILL_ONLY, so only EXP-CHA-2 covers its CHA entry
      expect(findUnselectedEarlierChaMembers(cha2, [cha1, cha2], new Set(['EXP-CHA-2']))).toEqual([
        cha1,
      ]);
    });

    it('excludes earlier CHA members whose CHA entry is already finished', () => {
      const cha1Finished: TallyExpenseQueueRow = {
        ...byId('EXP-CHA-1'),
        chaStatus: 'PUSHED',
      };
      const cha2 = byId('EXP-CHA-2');

      expect(
        findUnselectedEarlierChaMembers(cha2, [cha1Finished, cha2], new Set(['EXP-CHA-2'])),
      ).toEqual([]);
    });
  });
});
