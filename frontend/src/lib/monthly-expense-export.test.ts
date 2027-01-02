import { describe, expect, it } from 'vitest';
import type { MonthlyExpenseReport } from '@/services/expense-service';
import {
  buildMonthlyExpenseWorkbook,
  sanitizeExcelSheetName,
} from './monthly-expense-export';

function makeSampleReport(overrides: Partial<MonthlyExpenseReport> = {}): MonthlyExpenseReport {
  return {
    year: 2026,
    month: 11,
    monthLabel: 'November-2026',
    monthsCount: 2,
    amountBasis: 'gross',
    dateBasis: 'invoice_date',
    attributionMode: 'billing_party',
    periods: [
      {
        year: 2026,
        month: 10,
        key: '2026-10',
        label: 'Oct-26',
        salesPaise: 51216323600,
        totalPaise: 1180000,
        hasSales: true,
        expensePctOfSales: 0.0023,
      },
      {
        year: 2026,
        month: 11,
        key: '2026-11',
        label: 'Nov-26',
        salesPaise: 0,
        totalPaise: 11641600,
        hasSales: false,
        expensePctOfSales: null,
      },
    ],
    analysisRows: [
      {
        ledgerKey: 'AIR_FREIGHT',
        ledgerLabel: 'AIR Freight',
        valuesByMonth: { '2026-10': 0, '2026-11': 7583300 },
        selectedMonthPaise: 7583300,
        remark: 'WTCA rush',
      },
      {
        ledgerKey: 'SEA_FREIGHT',
        ledgerLabel: 'SEA Freight',
        valuesByMonth: { '2026-10': 0, '2026-11': 0 },
        selectedMonthPaise: 0,
        remark: '',
      },
      {
        ledgerKey: 'CLEARING',
        ledgerLabel: 'Clearing Charges',
        valuesByMonth: { '2026-10': 0, '2026-11': 20080 },
        selectedMonthPaise: 20080,
        remark: '',
      },
      {
        ledgerKey: 'LINER',
        ledgerLabel: 'Liner Charges',
        valuesByMonth: { '2026-10': 0, '2026-11': 0 },
        selectedMonthPaise: 0,
        remark: '',
      },
      {
        ledgerKey: 'CFS',
        ledgerLabel: 'CFS Charges',
        valuesByMonth: { '2026-10': 1180000, '2026-11': 2832000 },
        selectedMonthPaise: 2832000,
        remark: '',
      },
      {
        ledgerKey: 'WAREHOUSE',
        ledgerLabel: 'Warehouse Charges',
        valuesByMonth: { '2026-10': 0, '2026-11': 0 },
        selectedMonthPaise: 0,
        remark: '',
      },
      {
        ledgerKey: 'TRANSPORTATION',
        ledgerLabel: 'Transportation',
        valuesByMonth: { '2026-10': 0, '2026-11': 0 },
        selectedMonthPaise: 0,
        remark: '',
      },
      {
        ledgerKey: 'EXPORT_CLEARANCE',
        ledgerLabel: 'Export Clearance',
        valuesByMonth: { '2026-10': 0, '2026-11': 1206220 },
        selectedMonthPaise: 1206220,
        remark: 'R&D samples',
      },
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
            invoiceNo: '00261030',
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
      {
        providerId: 'SP-DPW',
        providerName: 'DP World / Global*Logistics:VeryLongProviderName',
        sheetName: 'DP World',
        activeLedgers: ['CLEARING', 'CFS'],
        rows: [
          {
            shipmentId: 'SHP-1',
            supplierName: 'CNF Co Ltd',
            invoiceNo: 'CNF-1',
            material: 'Non Woven',
            cargoType: '40 FTx2',
            forwarderName: '',
            chargesByLedger: { CLEARING: 10040, CFS: 1416000 },
            lineTotalPaise: 1426040,
            remarks: '',
            expenseInvoiceNos: ['DPW-1'],
          },
          {
            shipmentId: 'SHP-2',
            supplierName: 'CNF Co Ltd',
            invoiceNo: 'CNF-2',
            material: 'Non Woven',
            cargoType: '20 FT',
            forwarderName: '',
            chargesByLedger: { CLEARING: 10040, CFS: 1416000 },
            lineTotalPaise: 1426040,
            remarks: '',
            expenseInvoiceNos: ['DPW-2'],
          },
        ],
        totalsByLedger: { CLEARING: 20080, CFS: 2832000 },
        importTotalPaise: 2852080,
        exportRows: [],
        exportTotalPaise: 0,
      },
    ],
    unmappedTypes: [],
    selectedMonthImportTotalPaise: 10435380,
    selectedMonthExportTotalPaise: 1206220,
    selectedMonthGrandTotalPaise: 11641600,
    reconciled: true,
    ...overrides,
  };
}

describe('sanitizeExcelSheetName', () => {
  it('strips forbidden characters, trims trailing spaces, truncates to 31 chars, and deduplicates case-insensitively', () => {
    const used = new Set<string>(['analysis']);
    expect(sanitizeExcelSheetName('Tee em ', used)).toBe('Tee em');
    expect(sanitizeExcelSheetName('A/B:C*D?E[F]\\G', used)).toBe('A B C D E F G');
    expect(sanitizeExcelSheetName('Analysis', used)).toBe('Analysis_2');

    const long1 = sanitizeExcelSheetName('Global Freight Logistics India Pvt Ltd', used);
    const long2 = sanitizeExcelSheetName('global freight logistics india llp', used);
    expect(long1.length).toBeLessThanOrEqual(31);
    expect(long2.length).toBeLessThanOrEqual(31);
    expect(long1.toLowerCase()).not.toBe(long2.toLowerCase());
    expect(long2.endsWith('_2')).toBe(true);
  });
});

describe('buildMonthlyExpenseWorkbook', () => {
  it('creates Analysis + dynamic provider sheets with cross-sheet formulas, zero-sales IF guard, and exact paise values', async () => {
    const report = makeSampleReport();
    const wb = await buildMonthlyExpenseWorkbook(report);

    expect(wb.worksheets.map((s) => s.name)).toEqual([
      'Analysis',
      'Movemax',
      'DP World Global Logistics VeryL',
    ]);

    const wsAnalysis = wb.getWorksheet('Analysis')!;
    // Without chartPngBase64, header is at row 4, ledgers at rows 5..12, Total at row 13, Sales at 14, % of Sales at 15
    expect(wsAnalysis.getCell('A4').value).toBe('Ledger');
    expect(wsAnalysis.getCell('A5').value).toBe('AIR Freight');

    // Selected month column is C (col 3: A=Ledger, B=Oct-26, C=Nov-26)
    const airCell = wsAnalysis.getCell('C5').value as { formula?: string; result?: number };
    expect(airCell.formula).toContain("'Movemax'!");
    expect(airCell.result).toBe(75833);

    const clearingCell = wsAnalysis.getCell('C7').value as { formula?: string; result?: number };
    expect(clearingCell.formula).toContain("'DP World Global Logistics VeryL'!");
    expect(clearingCell.result).toBe(200.8);

    const exportCell = wsAnalysis.getCell('C12').value as { formula?: string; result?: number };
    expect(exportCell.formula).toContain("'Movemax'!");
    expect(exportCell.result).toBe(12062.2);

    // Total row (row 13) & % of Sales (row 15)
    const totalVal = wsAnalysis.getCell('C13').value as { formula?: string; result?: number };
    expect(totalVal.formula).toBe('SUM(C5:C12)');
    expect(totalVal.result).toBe(116416);

    const pctVal = wsAnalysis.getCell('C15').value as { formula?: string; result?: number };
    expect(pctVal.formula).toBe('IF(C14>0,C13/C14,0)');
    expect(pctVal.result ?? 0).toBe(0);

    // Provider sheet Movemax: Export Shipments sub-table + text invoice no
    const wsMovemax = wb.getWorksheet('Movemax')!;
    expect(wsMovemax.getCell('B2').value).toBe('00261030');
    expect(wsMovemax.getCell('B2').numFmt).toBe('@');
    expect(wsMovemax.getCell('A5').value).toBe('Export Shipments');
    expect(wsMovemax.getCell('D7').value).toBe('Export');

    // Provider sheet DP World: sub-rupee paise values (10040 -> 100.4) preserved for exact SUM
    const wsDPW = wb.getWorksheet('DP World Global Logistics VeryL')!;
    expect(wsDPW.getCell('E2').value).toBe(100.4);
    expect(wsDPW.getCell('E3').value).toBe(100.4);
    const dpwClearingTotal = wsDPW.getCell('E4').value as { formula?: string; result?: number };
    expect(dpwClearingTotal.formula).toBe('SUM(E2:E3)');
    expect(dpwClearingTotal.result).toBe(200.8);
  });
});
