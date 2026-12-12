import { describe, expect, it } from 'vitest';
import {
  applyRodtepMethodToLines,
  mapLicenceDebitsToEntries,
  summarizePartCoverage,
  summarizeScripUsage,
  totalRodtepDebit,
} from '@/lib/boe-rodtep';
import type {
  BOECalcLineResult,
  BOECalculationItemInput,
  ParsedBOELicenceDebit,
} from '@/services/boe-service';
import type { RoDTEPScrip } from '@/types/rodtep';

const line = (partNumber: string, method = 'Standard', itemId = `it-${partNumber}`): BOECalculationItemInput => ({
  itemId,
  partNumber,
  description: `Desc ${partNumber}`,
  hsnCode: '87089900',
  unit: 'PCS',
  quantity: 1,
  unitPrice: 1,
  actualBcdRate: 10,
  actualSwsRate: 10,
  actualIgstRate: 18,
  calculationMethod: method,
  boeBcdRate: 10,
  boeSwsRate: 10,
  boeIgstRate: 18,
});

const scrip = (id: string, scripNumber: string, netAvailableInr: number, status = 'ACTIVE'): RoDTEPScrip =>
  ({ id, scripNumber, scripPortCode: 'INMAA4', status, netAvailableInr, expiryDate: '2027-12-31' }) as RoDTEPScrip;

const debit = (p: Partial<ParsedBOELicenceDebit>): ParsedBOELicenceDebit => ({
  invoiceSrNo: 1,
  itemSrNo: 1,
  licSrNo: 1,
  licNo: '2504034151',
  licDate: '2025-11-12',
  schemeCode: 'RD',
  portCode: 'INMAA4',
  debitValueInr: 0,
  quantity: 0,
  unit: '',
  debitDutyInr: 100,
  ...p,
});

describe('boe-rodtep helpers', () => {
  it('maps F. LICENCE DETAILS rows to scrip-part entries and flags unregistered scrips', () => {
    const lines = [line('53130471'), line('40193750')];
    const res = mapLicenceDebitsToEntries({
      debits: [
        debit({ itemSrNo: 1, licNo: '2504034151', debitDutyInr: 3389 }),
        debit({ itemSrNo: 2, licSrNo: 1, licNo: '2504034151', debitDutyInr: 1.01 }),
        debit({ itemSrNo: 2, licSrNo: 2, licNo: '9999999999', debitDutyInr: 50 }),
        debit({ itemSrNo: 2, licSrNo: 3, licNo: '2504034152', schemeCode: 'EP', debitDutyInr: 70 }),
      ],
      invoiceSrNo: null,
      itemMatches: [
        { invoiceSrNo: 1, itemSrNo: 1, lineItem: lines[0]! },
        { invoiceSrNo: 1, itemSrNo: 2, lineItem: lines[1]! },
      ],
      scrips: [scrip('S1', '2504034151', 10000)],
    });
    expect(res.rows).toHaveLength(3); // non-RD (EPCG) row ignored
    expect(res.entries).toHaveLength(2);
    expect(res.entries[0]).toMatchObject({ scripId: 'S1', partNumber: '53130471', debitAmountInr: 3389, licDate: '2025-11-12' });
    expect(res.entries[1]).toMatchObject({ scripId: 'S1', partNumber: '40193750', debitAmountInr: 1.01 });
    expect(res.missingScrips).toEqual(['9999999999']);
    expect(res.scripCount).toBe(2);
    expect(res.hasBlockingIssues).toBe(true);
  });

  it('uses edit-safe server balances and the selected invoice section', () => {
    const lines = [line('P1')];
    const base = {
      debits: [debit({ invoiceSrNo: 2, debitDutyInr: 500 }), debit({ invoiceSrNo: 1, debitDutyInr: 9 })],
      invoiceSrNo: 2,
      itemMatches: [{ invoiceSrNo: 2, itemSrNo: 1, lineItem: lines[0]! }],
      scrips: [scrip('S1', '2504034151', 0, 'EXHAUSTED')],
    };
    expect(mapLicenceDebitsToEntries(base).rows[0]?.status).toBe('insufficient');
    const editSafe = mapLicenceDebitsToEntries({ ...base, availableByScripId: new Map([['S1', 500]]) });
    expect(editSafe.rows).toHaveLength(1);
    expect(editSafe.rows[0]?.status).toBe('ok');
    expect(editSafe.hasBlockingIssues).toBe(false);
  });

  it('marks debited Standard lines as Rodtep but keeps CEPA precedence', () => {
    const out = applyRodtepMethodToLines(
      [line('A'), line('B', 'CEPA'), line('C')],
      [
        { id: '1', scripId: 'S1', scripNumber: 'X', itemId: '', partNumber: 'a ', debitAmountInr: 5 },
        { id: '2', scripId: 'S1', scripNumber: 'X', itemId: '', partNumber: 'B', debitAmountInr: 5 },
        { id: '3', scripId: 'S1', scripNumber: 'X', itemId: '', partNumber: 'C', debitAmountInr: 0 },
      ],
    );
    expect(out.map((l) => l.calculationMethod)).toEqual(['Rodtep', 'CEPA', 'Standard']);
  });

  it('combines container-split rows per part and totals scrip usage', () => {
    const lines = [line('P1'), line('P1'), line('P2')];
    const results = [{ grossBcd: 600 }, { grossBcd: 400 }, { grossBcd: 50, rodtepDebitDiscrepancy: true }] as BOECalcLineResult[];
    const entries = [
      { id: '1', scripId: 'S1', scripNumber: 'SC1', itemId: '', partNumber: 'P1', debitAmountInr: 999.99 },
      { id: '2', scripId: 'S2', scripNumber: 'SC2', itemId: '', partNumber: 'P2', debitAmountInr: 60 },
      { id: '3', scripId: 'S1', scripNumber: 'SC1', itemId: '', partNumber: 'P2', debitAmountInr: 0.01 },
    ];
    const cov = summarizePartCoverage(lines, results, entries);
    expect(cov).toHaveLength(2);
    expect(cov[0]).toMatchObject({ partNumber: 'P1', grossBcd: 1000, debited: 999.99, overrun: false });
    expect(cov[1]).toMatchObject({ partNumber: 'P2', grossBcd: 50, debited: 60.01, overrun: true });

    const usage = summarizeScripUsage(entries, [
      { scripId: 'S2', scripNumber: 'SC2', debitedInr: 60, availableInr: 10, heldByThisBoeInr: 0, blocking: true, message: 'too much' },
    ]);
    expect(usage.find((u) => u.scripId === 'S1')?.debited).toBe(1000);
    expect(usage.find((u) => u.scripId === 'S2')).toMatchObject({ available: 10, blocking: true });
    expect(totalRodtepDebit(entries)).toBe(1060);
  });
});
