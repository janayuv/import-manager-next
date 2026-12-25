import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  buildMonthlyImportWorkbook,
  exportMonthlyImportExcel,
  parseIsoDateToUtcExcelDate,
  toExcelCurrency,
} from '@/lib/monthly-import-export';
import type { MonthlyImportReport } from '@/services/expense-service';

describe('monthly-import-export ExcelJS workbook builder', () => {
  let clickedFilename = '';

  beforeEach(() => {
    clickedFilename = '';
    window.URL.createObjectURL = vi.fn().mockReturnValue('blob:mock-monthly-url');
    window.URL.revokeObjectURL = vi.fn();
    HTMLAnchorElement.prototype.click = vi.fn();
    const origAppend = document.body.appendChild.bind(document.body);
    vi.spyOn(document.body, 'appendChild').mockImplementation((node) => {
      if (node instanceof HTMLAnchorElement) {
        clickedFilename = node.download;
      }
      return origAppend(node);
    });
  });

  const sampleReport: MonthlyImportReport = {
    year: 2026,
    month: 9,
    monthLabel: 'September-2026',
    totalInvoices: 5,
    unconfirmedCount: 1,
    excludedCount: 0,
    excludedCategories: ['Sample', 'FOC'],
    missingDate: [],
    excluded: [],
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
        invoiceDate: '2026-09-01',
        fcValue: 7168,
        currency: 'EUR',
        arrivalDate: '2026-09-18',
        isFrozen: true,
      },
      {
        srNo: 2,
        shipmentId: 'SHP-2',
        supplierId: 'SUP-2',
        supplierName: 'Korea wecosta',
        goodsCategory: 'Raw Materials',
        description: 'Acoustic Assy',
        suggestedDescription: '',
        descriptionConfirmed: true,
        exclusionMode: 'auto',
        invoiceNumber: 'KWC-260904-001',
        invoiceDate: '2026-09-04',
        fcValue: 45685560,
        currency: 'KRW',
        arrivalDate: '2026-09-20',
        isFrozen: false,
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
        invoiceNumber: 'KWC-260918-003',
        invoiceDate: '2026-09-18',
        fcValue: 19680,
        currency: 'USD',
        arrivalDate: '2026-09-25',
        isFrozen: false,
      },
      {
        srNo: 4,
        shipmentId: 'SHP-4',
        supplierId: 'SUP-3',
        supplierName: 'Tokyo Precision',
        goodsCategory: 'Raw Materials',
        description: '',
        suggestedDescription: 'Precision Gears',
        descriptionConfirmed: false,
        exclusionMode: 'auto',
        invoiceNumber: 'TP-900',
        invoiceDate: '2026-09-20',
        fcValue: 250000,
        currency: 'JPY',
        arrivalDate: '2026-09-28',
        isFrozen: false,
      },
      {
        srNo: 5,
        shipmentId: 'SHP-5',
        supplierId: 'SUP-4',
        supplierName: 'London Valves',
        goodsCategory: 'Raw Materials',
        description: 'Check Valve',
        suggestedDescription: '',
        descriptionConfirmed: true,
        exclusionMode: 'auto',
        invoiceNumber: 'LV-100',
        invoiceDate: '2026-09-21',
        fcValue: 1200,
        currency: 'GBP',
        arrivalDate: '2026-09-29',
        isFrozen: false,
      },
    ],
    summary: [
      { supplierName: 'Effbe france', currency: 'EUR', invoiceCount: 1, totalFcValue: 7168 },
      { supplierName: 'Korea wecosta', currency: 'KRW', invoiceCount: 1, totalFcValue: 45685560 },
      { supplierName: 'Korea wecosta', currency: 'USD', invoiceCount: 1, totalFcValue: 19680 },
      { supplierName: 'London Valves', currency: 'GBP', invoiceCount: 1, totalFcValue: 1200 },
      { supplierName: 'Tokyo Precision', currency: 'JPY', invoiceCount: 1, totalFcValue: 250000 },
    ],
    grandTotals: [
      { currency: 'KRW', invoiceCount: 1, totalFcValue: 45685560 },
      { currency: 'USD', invoiceCount: 1, totalFcValue: 19680 },
      { currency: 'EUR', invoiceCount: 1, totalFcValue: 7168 },
      { currency: 'GBP', invoiceCount: 1, totalFcValue: 1200 },
      { currency: 'JPY', invoiceCount: 1, totalFcValue: 250000 },
    ],
  };

  it('converts EUR to EURO and parses ISO date strictly as UTC midnight', () => {
    expect(toExcelCurrency('eur')).toBe('EURO');
    expect(toExcelCurrency('  USD ')).toBe('USD');

    const dt = parseIsoDateToUtcExcelDate('2026-09-01');
    expect(dt).toBeInstanceOf(Date);
    if (dt instanceof Date) {
      expect(dt.getUTCFullYear()).toBe(2026);
      expect(dt.getUTCMonth()).toBe(8);
      expect(dt.getUTCDate()).toBe(1);
      expect(dt.getUTCHours()).toBe(0);
    }
  });

  it('builds Annexure & Summary sheets matching exact formatting, widths, formulas, EUR->EURO, and currency order', async () => {
    const wb = await buildMonthlyImportWorkbook(sampleReport);
    expect(wb.worksheets.map((s) => s.name)).toEqual(['Annexure', 'Summary']);

    const wsAnn = wb.getWorksheet('Annexure')!;
    const wsSum = wb.getWorksheet('Summary')!;

    // Frozen panes & print setup
    expect(wsAnn.views[0]).toMatchObject({ state: 'frozen', ySplit: 4, topLeftCell: 'A5' });
    expect(wsSum.views[0]).toMatchObject({ state: 'frozen', ySplit: 4, topLeftCell: 'A5' });
    expect(wsAnn.pageSetup).toMatchObject({ paperSize: 9, fitToPage: true, fitToWidth: 1, printTitlesRow: '1:4' });
    expect(wsSum.pageSetup).toMatchObject({ paperSize: 9, fitToPage: true, fitToWidth: 1, printTitlesRow: '1:4' });

    // Column widths
    expect([1, 2, 3, 4, 5, 6, 7].map((c) => wsAnn.getColumn(c).width)).toEqual([7, 26, 38, 22, 14, 20, 14.3]);
    expect([1, 2, 3].map((c) => wsSum.getColumn(c).width)).toEqual([30, 12, 22]);

    // Title & subtitle styling (no fill)
    expect(wsAnn.getCell('A1').value).toBe('ANNEXURE - INVOICE WISE PAYMENT DETAILS');
    expect(wsAnn.getCell('A1').font).toMatchObject({ name: 'Calibri', size: 14, bold: true });
    expect(wsAnn.getCell('A1').fill).toBeUndefined();
    expect(wsAnn.getCell('A2').font).toMatchObject({ name: 'Calibri', size: 10 });

    // Header styling
    expect(wsAnn.getCell('A4').fill).toMatchObject({ type: 'pattern', pattern: 'solid', fgColor: { argb: 'FF1F4E78' } });
    expect(wsAnn.getCell('A4').font).toMatchObject({ name: 'Calibri', size: 11, bold: true, color: { argb: 'FFFFFFFF' } });

    // Invoice No always text ("462868"), date UTC + numFmt, currency bold + EURO
    expect(wsAnn.getCell('D5').value).toBe('462868');
    expect(typeof wsAnn.getCell('D5').value).toBe('string');
    expect(wsAnn.getCell('D5').numFmt).toBe('@');
    expect(wsAnn.getCell('E5').numFmt).toBe('[$-14009]dd\\-mm\\-yyyy;@');
    expect(wsAnn.getCell('F5').numFmt).toBe('#,##0.00');
    expect(wsAnn.getCell('G5').value).toBe('EURO');
    expect(wsAnn.getCell('G5').font).toMatchObject({ bold: true });
    expect(wsAnn.getCell('C8').value).toBe('Precision Gears'); // unconfirmed falls back to suggestion if exported

    // Summary subtitle & live SUMIFS formulas
    expect(wsSum.getCell('A2').value).toBe('Total Invoices: 5 | Imported in September-2026');
    expect(wsSum.getCell('B5').value).toBe('EURO');
    expect(wsSum.getCell('C5').value).toEqual({
      formula: 'SUMIFS(Annexure!$F$5:$F$9,Annexure!$B$5:$B$9,Summary!A5,Annexure!$G$5:$G$9,Summary!B5)',
      result: 7168,
    });
    expect(wsSum.getCell('B6').value).toBe('KRW');
    expect(wsSum.getCell('B7').value).toBe('USD');

    // Two blank rows after row 9 (rows 10, 11), GRAND TOTAL at row 12
    expect(wsSum.getCell('A12').value).toBe('GRAND TOTAL');

    // Currency grand totals order: KRW (row 13), USD (14), EURO (15), GBP (16), JPY (17)
    expect(wsSum.getCell('A13').value).toBe('Grand Total (KRW)');
    expect(wsSum.getCell('B13').value).toBe('KRW');
    expect(wsSum.getCell('C13').value).toEqual({ formula: 'SUMIF(B5:B9,B13,C5:C9)', result: 45685560 });
    expect(wsSum.getCell('A13').fill).toMatchObject({ type: 'pattern', pattern: 'solid', fgColor: { argb: 'FFD9E1F2' } });

    expect(wsSum.getCell('B14').value).toBe('USD');
    expect(wsSum.getCell('B15').value).toBe('EURO');
    expect(wsSum.getCell('C15').value).toEqual({ formula: 'SUMIF(B5:B9,B15,C5:C9)', result: 7168 });
    expect(wsSum.getCell('B16').value).toBe('GBP');
    expect(wsSum.getCell('B17').value).toBe('JPY');

    // Buffer writes cleanly
    const buf = await wb.xlsx.writeBuffer();
    expect(buf.byteLength).toBeGreaterThan(0);

    await exportMonthlyImportExcel(sampleReport);
    expect(clickedFilename).toBe('Monthly_Import_Report_September-2026.xlsx');
  });

  it('produces a valid workbook with no broken formulas for an empty month', async () => {
    const empty: MonthlyImportReport = {
      year: 2026,
      month: 11,
      monthLabel: 'November-2026',
      totalInvoices: 0,
      unconfirmedCount: 0,
      excludedCount: 0,
      excludedCategories: [],
      rows: [],
      summary: [],
      grandTotals: [],
      missingDate: [],
      excluded: [],
    };
    const wb = await buildMonthlyImportWorkbook(empty);
    const wsSum = wb.getWorksheet('Summary')!;
    expect(wsSum.getCell('A2').value).toBe('Total Invoices: 0 | Imported in November-2026');
    expect(wsSum.getCell('A7').value).toBe('GRAND TOTAL');
    const buf = await wb.xlsx.writeBuffer();
    expect(buf.byteLength).toBeGreaterThan(0);
  });
});
