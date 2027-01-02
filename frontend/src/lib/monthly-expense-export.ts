import type ExcelJS from 'exceljs';
import type { MonthlyExpenseReport } from '@/services/expense-service';

const HEADER_FILL = 'FF1F4E78';
const TOTAL_FILL = 'FFD9E1F2';
const SUBHEADER_FILL = 'FFE9EDF4';
const WHITE = 'FFFFFFFF';

const THIN_BORDER: Partial<ExcelJS.Borders> = {
  top: { style: 'thin' },
  bottom: { style: 'thin' },
  left: { style: 'thin' },
  right: { style: 'thin' },
};

const TOTAL_BORDER: Partial<ExcelJS.Borders> = {
  top: { style: 'thin' },
  bottom: { style: 'double' },
  left: { style: 'thin' },
  right: { style: 'thin' },
};

const AMOUNT_NUM_FMT = '#,##0';
const PCT_NUM_FMT = '0.0%';

export function ledgerColumnHeader(ledgerKey: string): string {
  switch (ledgerKey) {
    case 'AIR_FREIGHT':
    case 'SEA_FREIGHT':
      return 'Freight Value (₹)';
    case 'LINER':
      return 'Liner Charges (₹)';
    case 'CFS':
      return 'CFS Charges (₹)';
    case 'WAREHOUSE':
      return 'Warehouse Charges (₹)';
    case 'TRANSPORTATION':
      return 'Trans Total (₹)';
    case 'CLEARING':
      return 'CHA Total (₹)';
    case 'EXPORT_CLEARANCE':
      return 'Export Clearance (₹)';
    default:
      return 'Other Charges (₹)';
  }
}

export function sanitizeExcelSheetName(raw: string, usedNames: Set<string>): string {
  let cleaned = (raw ?? '')
    .replace(/[\\/?*[\]:]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
  if (!cleaned) {
    cleaned = 'Provider';
  }

  let candidate = cleaned.slice(0, 31).trim();
  if (!candidate) {
    candidate = 'Provider';
  }

  if (!usedNames.has(candidate.toLowerCase())) {
    usedNames.add(candidate.toLowerCase());
    return candidate;
  }

  let idx = 2;
  while (true) {
    const suffix = `_${idx}`;
    const maxBase = 31 - suffix.length;
    const base = cleaned.slice(0, maxBase).trim() || 'Provider';
    const next = `${base}${suffix}`;
    if (!usedNames.has(next.toLowerCase())) {
      usedNames.add(next.toLowerCase());
      return next;
    }
    idx++;
  }
}

function colLetter(col1Based: number): string {
  let n = col1Based;
  let s = '';
  while (n > 0) {
    const rem = (n - 1) % 26;
    s = String.fromCharCode(65 + rem) + s;
    n = Math.floor((n - 1) / 26);
  }
  return s;
}

function quoteSheetName(name: string): string {
  return `'${name.replaceAll("'", "''")}'`;
}

function triggerDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export async function buildMonthlyExpenseWorkbook(
  report: MonthlyExpenseReport,
  options?: { chartPngBase64?: string },
): Promise<ExcelJS.Workbook> {
  const { default: ExcelJS } = await import('exceljs');
  const wb = new ExcelJS.Workbook();
  wb.creator = 'Import Manager Next';
  wb.created = new Date();

  const periods = report.periods ?? [];
  const analysisRows = report.analysisRows ?? [];
  const providerSheets = report.providerSheets ?? [];
  const hasChart = Boolean(options?.chartPngBase64);

  // Create Analysis first so it is always sheet #1
  const wsAnalysis = wb.addWorksheet('Analysis', {
    views: [{ showGridLines: true }],
    pageSetup: {
      paperSize: 9,
      orientation: 'landscape',
      fitToPage: true,
      fitToWidth: 1,
      fitToHeight: 0,
    },
  });

  // Track sanitized sheet names and cross-sheet total cell references for selected month
  const usedSheetNames = new Set<string>(['analysis']);
  const ledgerCellRefs = new Map<string, string[]>();

  // =========================================================================
  // SHEETS 2..N: Per-Provider Breakdown Sheets
  // =========================================================================
  for (const ps of providerSheets) {
    const sheetName = sanitizeExcelSheetName(ps.providerName || ps.sheetName, usedSheetNames);
    const quotedSheet = quoteSheetName(sheetName);
    const activeLedgers = ps.activeLedgers ?? [];
    const rows = ps.rows ?? [];
    const exportRows = ps.exportRows ?? [];
    const hasRemarks = rows.some((r) => Boolean((r.remarks ?? '').trim()));
    const showLineTotal = activeLedgers.length >= 2;

    const ws = wb.addWorksheet(sheetName, {
      views: [{ state: 'frozen', xSplit: 0, ySplit: 1, topLeftCell: 'A2', showGridLines: true }],
      pageSetup: {
        paperSize: 9,
        orientation: 'landscape',
        fitToPage: true,
        fitToWidth: 1,
        fitToHeight: 0,
        printTitlesRow: '1:1',
      },
    });

    const headers = ['Supplier', 'Invoice No', 'Material', 'Type'];
    const widths = [24, 20, 22, 14];
    for (const lk of activeLedgers) {
      headers.push(ledgerColumnHeader(lk));
      widths.push(18);
    }
    if (showLineTotal) {
      headers.push('Line Total (₹)');
      widths.push(18);
    }
    if (hasRemarks) {
      headers.push('Remarks');
      widths.push(26);
    }

    let exportStartRow = 1;
    if (rows.length > 0 || activeLedgers.length > 0) {
      ws.columns = widths.map((width) => ({ width }));
      const hdrRow = ws.getRow(1);
      headers.forEach((h, idx) => {
        const cell = hdrRow.getCell(idx + 1);
        cell.value = h;
        cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
        cell.font = { name: 'Calibri', size: 11, bold: true, color: { argb: WHITE } };
        cell.alignment = { vertical: 'middle', horizontal: 'center', wrapText: true };
        cell.border = THIN_BORDER;
      });

      const firstChargeCol = 5;
      const lastChargeCol = 4 + activeLedgers.length;

      rows.forEach((r, idx) => {
        const rowNum = 2 + idx;
        const row = ws.getRow(rowNum);

        const cSup = row.getCell(1);
        cSup.value = r.supplierName || '';
        cSup.font = { name: 'Calibri', size: 11 };
        cSup.alignment = { vertical: 'middle', horizontal: 'left' };
        cSup.border = THIN_BORDER;

        const cInv = row.getCell(2);
        cInv.value = String(r.invoiceNo ?? '');
        cInv.font = { name: 'Calibri', size: 11 };
        cInv.alignment = { vertical: 'middle', horizontal: 'left' };
        cInv.numFmt = '@';
        cInv.border = THIN_BORDER;

        const cMat = row.getCell(3);
        cMat.value = r.material || '';
        cMat.font = { name: 'Calibri', size: 11 };
        cMat.alignment = { vertical: 'middle', horizontal: 'left' };
        cMat.border = THIN_BORDER;

        const cType = row.getCell(4);
        cType.value = r.cargoType || '';
        cType.font = { name: 'Calibri', size: 11 };
        cType.alignment = { vertical: 'middle', horizontal: 'center' };
        cType.border = THIN_BORDER;

        activeLedgers.forEach((lk, lIdx) => {
          const c = row.getCell(firstChargeCol + lIdx);
          const paise = r.chargesByLedger?.[lk] ?? 0;
          c.value = paise !== 0 ? paise / 100 : null;
          c.font = { name: 'Calibri', size: 11 };
          c.alignment = { vertical: 'middle', horizontal: 'right' };
          c.numFmt = AMOUNT_NUM_FMT;
          c.border = THIN_BORDER;
        });

        let nextCol = lastChargeCol + 1;
        if (showLineTotal) {
          const cTot = row.getCell(nextCol);
          cTot.value = {
            formula: `SUM(${colLetter(firstChargeCol)}${rowNum}:${colLetter(lastChargeCol)}${rowNum})`,
            result: (r.lineTotalPaise ?? 0) / 100,
          };
          cTot.font = { name: 'Calibri', size: 11, bold: true };
          cTot.alignment = { vertical: 'middle', horizontal: 'right' };
          cTot.numFmt = AMOUNT_NUM_FMT;
          cTot.border = THIN_BORDER;
          nextCol++;
        }

        if (hasRemarks) {
          const cRem = row.getCell(nextCol);
          cRem.value = r.remarks || '';
          cRem.font = { name: 'Calibri', size: 10 };
          cRem.alignment = { vertical: 'middle', horizontal: 'left', wrapText: true };
          cRem.border = THIN_BORDER;
        }
      });

      const lastDataRow = 1 + rows.length;
      const totalRowNum = lastDataRow + 1;
      const totRow = ws.getRow(totalRowNum);

      for (let c = 1; c <= 4; c++) {
        const cell = totRow.getCell(c);
        cell.value = c === 1 ? 'TOTALS' : '';
        cell.font = { name: 'Calibri', size: 11, bold: true };
        cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
        cell.border = TOTAL_BORDER;
      }

      activeLedgers.forEach((lk, lIdx) => {
        const colIdx = firstChargeCol + lIdx;
        const letter = colLetter(colIdx);
        const cell = totRow.getCell(colIdx);
        const totalPaise = ps.totalsByLedger?.[lk] ?? 0;
        cell.value =
          rows.length > 0
            ? { formula: `SUM(${letter}2:${letter}${lastDataRow})`, result: totalPaise / 100 }
            : 0;
        cell.font = { name: 'Calibri', size: 11, bold: true };
        cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
        cell.alignment = { vertical: 'middle', horizontal: 'right' };
        cell.numFmt = AMOUNT_NUM_FMT;
        cell.border = TOTAL_BORDER;

        const existing = ledgerCellRefs.get(lk) ?? [];
        existing.push(`${quotedSheet}!${letter}${totalRowNum}`);
        ledgerCellRefs.set(lk, existing);
      });

      let nextCol = lastChargeCol + 1;
      if (showLineTotal) {
        const letter = colLetter(nextCol);
        const cell = totRow.getCell(nextCol);
        cell.value =
          rows.length > 0
            ? { formula: `SUM(${letter}2:${letter}${lastDataRow})`, result: (ps.importTotalPaise ?? 0) / 100 }
            : 0;
        cell.font = { name: 'Calibri', size: 11, bold: true };
        cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
        cell.alignment = { vertical: 'middle', horizontal: 'right' };
        cell.numFmt = AMOUNT_NUM_FMT;
        cell.border = TOTAL_BORDER;
        nextCol++;
      }
      if (hasRemarks) {
        const cell = totRow.getCell(nextCol);
        cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
        cell.border = TOTAL_BORDER;
      }

      exportStartRow = totalRowNum + 2;
    } else {
      ws.columns = [
        { width: 24 },
        { width: 20 },
        { width: 26 },
        { width: 12 },
        { width: 16 },
        { width: 18 },
      ];
    }

    // Optional Export Shipments sub-table
    if (exportRows.length > 0) {
      const titleCell = ws.getRow(exportStartRow).getCell(1);
      titleCell.value = 'Export Shipments';
      titleCell.font = { name: 'Calibri', size: 12, bold: true };

      const expHeaderRowNum = exportStartRow + 1;
      const expHeaders = ['Supplier', 'Invoice No', 'Material', 'Type', 'Forwarder', 'Freight Value (₹)'];
      const expHdrRow = ws.getRow(expHeaderRowNum);
      expHeaders.forEach((h, idx) => {
        const cell = expHdrRow.getCell(idx + 1);
        cell.value = h;
        cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
        cell.font = { name: 'Calibri', size: 11, bold: true, color: { argb: WHITE } };
        cell.alignment = { vertical: 'middle', horizontal: 'center' };
        cell.border = THIN_BORDER;
      });

      const firstExpRow = expHeaderRowNum + 1;
      exportRows.forEach((er, idx) => {
        const rowNum = firstExpRow + idx;
        const row = ws.getRow(rowNum);

        row.getCell(1).value = er.supplierName || '';
        row.getCell(1).border = THIN_BORDER;

        const cInv = row.getCell(2);
        cInv.value = String(er.invoiceNo ?? '');
        cInv.numFmt = '@';
        cInv.border = THIN_BORDER;

        row.getCell(3).value = er.material || '';
        row.getCell(3).border = THIN_BORDER;

        const cType = row.getCell(4);
        cType.value = 'Export';
        cType.alignment = { vertical: 'middle', horizontal: 'center' };
        cType.border = THIN_BORDER;

        row.getCell(5).value = er.forwarderName || '';
        row.getCell(5).border = THIN_BORDER;

        const cAmt = row.getCell(6);
        cAmt.value = (er.amountPaise ?? 0) / 100;
        cAmt.alignment = { vertical: 'middle', horizontal: 'right' };
        cAmt.numFmt = AMOUNT_NUM_FMT;
        cAmt.border = THIN_BORDER;
      });

      const lastExpRow = firstExpRow + exportRows.length - 1;
      const expTotRowNum = lastExpRow + 1;
      const expTotRow = ws.getRow(expTotRowNum);
      for (let c = 1; c <= 5; c++) {
        const cell = expTotRow.getCell(c);
        cell.value = c === 5 ? 'Total' : '';
        cell.font = { name: 'Calibri', size: 11, bold: true };
        cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
        cell.border = TOTAL_BORDER;
      }
      const cExpTot = expTotRow.getCell(6);
      cExpTot.value = {
        formula: `SUM(F${firstExpRow}:F${lastExpRow})`,
        result: (ps.exportTotalPaise ?? 0) / 100,
      };
      cExpTot.font = { name: 'Calibri', size: 11, bold: true };
      cExpTot.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
      cExpTot.alignment = { vertical: 'middle', horizontal: 'right' };
      cExpTot.numFmt = AMOUNT_NUM_FMT;
      cExpTot.border = TOTAL_BORDER;

      const existingExp = ledgerCellRefs.get('EXPORT_CLEARANCE') ?? [];
      existingExp.push(`${quotedSheet}!F${expTotRowNum}`);
      ledgerCellRefs.set('EXPORT_CLEARANCE', existingExp);
    }
  }

  // =========================================================================
  // SHEET 1: Analysis
  // =========================================================================
  const totalCols = 2 + periods.length; // Ledger + N periods + Remarks
  const analysisWidths = [24, ...periods.map(() => 16), 44];
  wsAnalysis.columns = analysisWidths.map((width) => ({ width }));

  let headerRowNum = 4;
  if (hasChart && options?.chartPngBase64) {
    const base64Clean = options.chartPngBase64.replace(/^data:image\/png;base64,/, '');
    const imgId = wb.addImage({ base64: base64Clean, extension: 'png' });
    wsAnalysis.addImage(imgId, 'A1:D16');
    headerRowNum = 18;
  } else {
    wsAnalysis.mergeCells(1, 1, 1, totalCols);
    const titleCell = wsAnalysis.getCell(1, 1);
    titleCell.value = `MONTHLY EXPENSE ANALYSIS — ${report.monthLabel || ''}`.trim();
    titleCell.font = { name: 'Calibri', size: 14, bold: true };
    titleCell.alignment = { vertical: 'middle', horizontal: 'center' };

    wsAnalysis.mergeCells(2, 1, 2, totalCols);
    const subCell = wsAnalysis.getCell(2, 1);
    subCell.value = `Basis: ${(report.amountBasis || 'gross').toUpperCase()} | Date: ${report.dateBasis || 'invoice_date'} | Attribution: ${report.attributionMode || 'billing_party'}`;
    subCell.font = { name: 'Calibri', size: 10 };
    subCell.alignment = { vertical: 'middle', horizontal: 'center' };
  }

  const hdrRow = wsAnalysis.getRow(headerRowNum);
  const cLedgerHdr = hdrRow.getCell(1);
  cLedgerHdr.value = 'Ledger';
  cLedgerHdr.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
  cLedgerHdr.font = { name: 'Calibri', size: 11, bold: true, color: { argb: WHITE } };
  cLedgerHdr.alignment = { vertical: 'middle', horizontal: 'left' };
  cLedgerHdr.border = THIN_BORDER;

  periods.forEach((p, idx) => {
    const cell = hdrRow.getCell(2 + idx);
    cell.value = new Date(Date.UTC(p.year, p.month - 1, 1, 0, 0, 0, 0));
    cell.numFmt = 'mmm-yy';
    cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
    cell.font = { name: 'Calibri', size: 11, bold: true, color: { argb: WHITE } };
    cell.alignment = { vertical: 'middle', horizontal: 'center' };
    cell.border = THIN_BORDER;
  });

  const cRemHdr = hdrRow.getCell(totalCols);
  cRemHdr.value = 'Remarks';
  cRemHdr.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
  cRemHdr.font = { name: 'Calibri', size: 11, bold: true, color: { argb: WHITE } };
  cRemHdr.alignment = { vertical: 'middle', horizontal: 'left' };
  cRemHdr.border = THIN_BORDER;

  const firstLedgerRow = headerRowNum + 1;
  const lastLedgerRow = firstLedgerRow + analysisRows.length - 1;
  const selectedPeriodIdx = periods.length - 1;

  analysisRows.forEach((ar, rIdx) => {
    const rowNum = firstLedgerRow + rIdx;
    const row = wsAnalysis.getRow(rowNum);

    const cLabel = row.getCell(1);
    cLabel.value = ar.ledgerLabel;
    cLabel.font = { name: 'Calibri', size: 11 };
    cLabel.alignment = { vertical: 'middle', horizontal: 'left' };
    cLabel.border = THIN_BORDER;

    periods.forEach((p, pIdx) => {
      const cell = row.getCell(2 + pIdx);
      const paise = ar.valuesByMonth?.[p.key] ?? 0;
      if (pIdx === selectedPeriodIdx) {
        const refs = ledgerCellRefs.get(ar.ledgerKey) ?? [];
        if (refs.length > 0) {
          cell.value = { formula: refs.join('+'), result: paise / 100 };
        } else {
          cell.value = paise / 100;
        }
      } else {
        cell.value = paise / 100;
      }
      cell.font = { name: 'Calibri', size: 11 };
      cell.alignment = { vertical: 'middle', horizontal: 'right' };
      cell.numFmt = AMOUNT_NUM_FMT;
      cell.border = THIN_BORDER;
    });

    const cRem = row.getCell(totalCols);
    cRem.value = ar.remark || '';
    cRem.font = { name: 'Calibri', size: 10 };
    cRem.alignment = { vertical: 'middle', horizontal: 'left', wrapText: true };
    cRem.border = THIN_BORDER;
  });

  // Total Row, Sales Row, % of Sales Row
  const totalRowNum = lastLedgerRow + 1;
  const salesRowNum = totalRowNum + 1;
  const pctRowNum = totalRowNum + 2;

  const totRow = wsAnalysis.getRow(totalRowNum);
  const cTotLabel = totRow.getCell(1);
  cTotLabel.value = 'Total';
  cTotLabel.font = { name: 'Calibri', size: 11, bold: true };
  cTotLabel.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
  cTotLabel.border = TOTAL_BORDER;

  const salesRow = wsAnalysis.getRow(salesRowNum);
  const cSalesLabel = salesRow.getCell(1);
  cSalesLabel.value = 'Sales';
  cSalesLabel.font = { name: 'Calibri', size: 11, bold: true };
  cSalesLabel.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };
  cSalesLabel.border = THIN_BORDER;

  const pctRow = wsAnalysis.getRow(pctRowNum);
  const cPctLabel = pctRow.getCell(1);
  cPctLabel.value = '% of Sales';
  cPctLabel.font = { name: 'Calibri', size: 11, bold: true };
  cPctLabel.border = THIN_BORDER;

  periods.forEach((p, pIdx) => {
    const colIdx = 2 + pIdx;
    const letter = colLetter(colIdx);

    const cTot = totRow.getCell(colIdx);
    cTot.value =
      analysisRows.length > 0
        ? {
            formula: `SUM(${letter}${firstLedgerRow}:${letter}${lastLedgerRow})`,
            result: (p.totalPaise ?? 0) / 100,
          }
        : 0;
    cTot.font = { name: 'Calibri', size: 11, bold: true };
    cTot.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
    cTot.alignment = { vertical: 'middle', horizontal: 'right' };
    cTot.numFmt = AMOUNT_NUM_FMT;
    cTot.border = TOTAL_BORDER;

    const cSales = salesRow.getCell(colIdx);
    cSales.value = p.hasSales ? (p.salesPaise ?? 0) / 100 : 0;
    cSales.font = { name: 'Calibri', size: 11 };
    cSales.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };
    cSales.alignment = { vertical: 'middle', horizontal: 'right' };
    cSales.numFmt = AMOUNT_NUM_FMT;
    cSales.border = THIN_BORDER;

    const cPct = pctRow.getCell(colIdx);
    const pctResult =
      p.hasSales && p.salesPaise > 0 ? (p.totalPaise ?? 0) / p.salesPaise : 0;
    cPct.value = {
      formula: `IF(${letter}${salesRowNum}>0,${letter}${totalRowNum}/${letter}${salesRowNum},0)`,
      result: pctResult,
    };
    cPct.font = { name: 'Calibri', size: 11, bold: true };
    cPct.alignment = { vertical: 'middle', horizontal: 'right' };
    cPct.numFmt = PCT_NUM_FMT;
    cPct.border = THIN_BORDER;
  });

  totRow.getCell(totalCols).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: TOTAL_FILL } };
  totRow.getCell(totalCols).border = TOTAL_BORDER;
  salesRow.getCell(totalCols).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };
  salesRow.getCell(totalCols).border = THIN_BORDER;
  pctRow.getCell(totalCols).border = THIN_BORDER;

  return wb;
}

export async function exportMonthlyExpenseExcel(
  report: MonthlyExpenseReport,
  options?: { chartPngBase64?: string; filename?: string },
): Promise<void> {
  const wb = await buildMonthlyExpenseWorkbook(report, options);
  const buffer = await wb.xlsx.writeBuffer();
  const safeLabel = (report.monthLabel || `${report.year}-${report.month}`).replace(/[^a-zA-Z0-9_-]/g, '_');
  const outName = options?.filename || `Monthly_Expense_Report_${safeLabel}.xlsx`;
  const blob = new Blob([buffer], {
    type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  });
  triggerDownload(blob, outName);
}
