import type ExcelJS from 'exceljs';
import type { MonthlyImportReport } from '@/services/expense-service';

const HEADER_FILL = 'FF1F4E78';
const GRAND_TOTAL_FILL = 'FFD9E1F2';
const WHITE = 'FFFFFFFF';

const THIN_BORDER: Partial<ExcelJS.Borders> = {
  top: { style: 'thin' },
  bottom: { style: 'thin' },
  left: { style: 'thin' },
  right: { style: 'thin' },
};

const DATE_NUM_FMT = '[$-14009]dd\\-mm\\-yyyy;@';
const VALUE_NUM_FMT = '#,##0.00';

export function toExcelCurrency(raw: string): string {
  const upper = (raw ?? '').trim().toUpperCase();
  if (upper === 'EUR') return 'EURO';
  return upper;
}

export function currencyDisplayOrderRank(raw: string): number {
  const upper = (raw ?? '').trim().toUpperCase();
  if (upper === 'KRW') return 0;
  if (upper === 'USD') return 1;
  if (upper === 'EUR' || upper === 'EURO') return 2;
  return 3;
}

export function parseIsoDateToUtcExcelDate(raw: string): Date | string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return '';
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(trimmed);
  if (match) {
    const year = Number(match[1]);
    const month = Number(match[2]);
    const day = Number(match[3]);
    const utc = new Date(Date.UTC(year, month - 1, day, 0, 0, 0, 0));
    if (!Number.isNaN(utc.getTime())) {
      return utc;
    }
  }
  return trimmed;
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

export async function buildMonthlyImportWorkbook(
  report: MonthlyImportReport,
): Promise<ExcelJS.Workbook> {
  const { default: ExcelJS } = await import('exceljs');
  const wb = new ExcelJS.Workbook();
  wb.creator = 'Import Manager Next';
  wb.created = new Date();

  const rows = report.rows ?? [];
  const summaryRows = report.summary ?? [];
  const grandTotals = [...(report.grandTotals ?? [])].sort((a, b) => {
    const ra = currencyDisplayOrderRank(a.currency);
    const rb = currencyDisplayOrderRank(b.currency);
    if (ra !== rb) return ra - rb;
    return toExcelCurrency(a.currency).localeCompare(toExcelCurrency(b.currency));
  });

  // =========================================================================
  // SHEET 1: Annexure
  // =========================================================================
  const wsAnn = wb.addWorksheet('Annexure', {
    views: [{ state: 'frozen', xSplit: 0, ySplit: 4, topLeftCell: 'A5', showGridLines: true }],
    pageSetup: {
      paperSize: 9, // A4
      orientation: 'portrait',
      fitToPage: true,
      fitToWidth: 1,
      fitToHeight: 0,
      printTitlesRow: '1:4',
    },
  });

  const annWidths = [7, 26, 38, 22, 14, 20, 14.3];
  wsAnn.columns = annWidths.map((width) => ({ width }));

  wsAnn.mergeCells('A1:G1');
  const annTitle = wsAnn.getCell('A1');
  annTitle.value = 'ANNEXURE - INVOICE WISE PAYMENT DETAILS';
  annTitle.font = { name: 'Calibri', size: 14, bold: true };
  annTitle.alignment = { vertical: 'middle', horizontal: 'center' };

  wsAnn.mergeCells('A2:G2');
  const annSub = wsAnn.getCell('A2');
  annSub.value = 'Payment Approval Request - Import Invoices';
  annSub.font = { name: 'Calibri', size: 10 };
  annSub.alignment = { vertical: 'middle', horizontal: 'center' };

  const annHeaders = [
    'Sr No',
    'Supplier Name',
    'Description',
    'Invoice No',
    'Invoice Date',
    'FC Value',
    'Currency',
  ];
  const annHeaderRow = wsAnn.getRow(4);
  annHeaders.forEach((h, idx) => {
    const cell = annHeaderRow.getCell(idx + 1);
    cell.value = h;
    cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
    cell.font = { name: 'Calibri', size: 11, bold: true, color: { argb: WHITE } };
    cell.alignment = { vertical: 'middle', horizontal: 'center', wrapText: true };
    cell.border = THIN_BORDER;
  });

  rows.forEach((r, idx) => {
    const rowNum = 5 + idx;
    const row = wsAnn.getRow(rowNum);
    const excelCurr = toExcelCurrency(r.currency);
    const descText = r.descriptionConfirmed
      ? r.description
      : r.description || r.suggestedDescription || '';

    const cSr = row.getCell(1);
    cSr.value = r.srNo || idx + 1;
    cSr.font = { name: 'Calibri', size: 11 };
    cSr.alignment = { vertical: 'middle', horizontal: 'center' };
    cSr.border = THIN_BORDER;

    const cSup = row.getCell(2);
    cSup.value = r.supplierName || '';
    cSup.font = { name: 'Calibri', size: 11 };
    cSup.alignment = { vertical: 'middle', horizontal: 'left' };
    cSup.border = THIN_BORDER;

    const cDesc = row.getCell(3);
    cDesc.value = descText;
    cDesc.font = { name: 'Calibri', size: 11 };
    cDesc.alignment = { vertical: 'middle', horizontal: 'left' };
    cDesc.border = THIN_BORDER;

    const cInvNo = row.getCell(4);
    cInvNo.value = String(r.invoiceNumber ?? '');
    cInvNo.font = { name: 'Calibri', size: 11 };
    cInvNo.alignment = { vertical: 'middle', horizontal: 'left' };
    cInvNo.numFmt = '@';
    cInvNo.border = THIN_BORDER;

    const cDate = row.getCell(5);
    cDate.value = parseIsoDateToUtcExcelDate(r.invoiceDate);
    cDate.font = { name: 'Calibri', size: 11 };
    cDate.alignment = { vertical: 'middle', horizontal: 'center' };
    cDate.numFmt = DATE_NUM_FMT;
    cDate.border = THIN_BORDER;

    const cVal = row.getCell(6);
    cVal.value = Number(r.fcValue || 0);
    cVal.font = { name: 'Calibri', size: 11 };
    cVal.alignment = { vertical: 'middle', horizontal: 'right' };
    cVal.numFmt = VALUE_NUM_FMT;
    cVal.border = THIN_BORDER;

    const cCurr = row.getCell(7);
    cCurr.value = excelCurr;
    cCurr.font = { name: 'Calibri', size: 11, bold: true };
    cCurr.alignment = { vertical: 'middle', horizontal: 'center' };
    cCurr.border = THIN_BORDER;
  });

  // =========================================================================
  // SHEET 2: Summary
  // =========================================================================
  const wsSum = wb.addWorksheet('Summary', {
    views: [{ state: 'frozen', xSplit: 0, ySplit: 4, topLeftCell: 'A5', showGridLines: true }],
    pageSetup: {
      paperSize: 9, // A4
      orientation: 'portrait',
      fitToPage: true,
      fitToWidth: 1,
      fitToHeight: 0,
      printTitlesRow: '1:4',
    },
  });

  wsSum.columns = [{ width: 30 }, { width: 12 }, { width: 22 }];

  wsSum.mergeCells('A1:C1');
  const sumTitle = wsSum.getCell('A1');
  sumTitle.value = 'SUMMARY OF PAYMENT APPROVAL';
  sumTitle.font = { name: 'Calibri', size: 14, bold: true };
  sumTitle.alignment = { vertical: 'middle', horizontal: 'center' };

  wsSum.mergeCells('A2:C2');
  const sumSub = wsSum.getCell('A2');
  sumSub.value = `Total Invoices: ${rows.length} | Imported in ${report.monthLabel}`;
  sumSub.font = { name: 'Calibri', size: 10 };
  sumSub.alignment = { vertical: 'middle', horizontal: 'center' };

  const sumHeaders = ['Supplier Name', 'Currency', 'Total FC Value'];
  const sumHeaderRow = wsSum.getRow(4);
  sumHeaders.forEach((h, idx) => {
    const cell = sumHeaderRow.getCell(idx + 1);
    cell.value = h;
    cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
    cell.font = { name: 'Calibri', size: 11, bold: true, color: { argb: WHITE } };
    cell.alignment = { vertical: 'middle', horizontal: 'center', wrapText: true };
    cell.border = THIN_BORDER;
  });

  const lastAnnRow = 4 + rows.length;
  const lastSumRow = 4 + summaryRows.length;

  summaryRows.forEach((s, idx) => {
    const rowNum = 5 + idx;
    const row = wsSum.getRow(rowNum);
    const excelCurr = toExcelCurrency(s.currency);

    const cSup = row.getCell(1);
    cSup.value = s.supplierName || '';
    cSup.font = { name: 'Calibri', size: 11 };
    cSup.alignment = { vertical: 'middle', horizontal: 'left' };
    cSup.border = THIN_BORDER;

    const cCurr = row.getCell(2);
    cCurr.value = excelCurr;
    cCurr.font = { name: 'Calibri', size: 11 };
    cCurr.alignment = { vertical: 'middle', horizontal: 'center' };
    cCurr.border = THIN_BORDER;

    const cTotal = row.getCell(3);
    if (lastAnnRow >= 5) {
      cTotal.value = {
        formula: `SUMIFS(Annexure!$F$5:$F$${lastAnnRow},Annexure!$B$5:$B$${lastAnnRow},Summary!A${rowNum},Annexure!$G$5:$G$${lastAnnRow},Summary!B${rowNum})`,
        result: Number(s.totalFcValue || 0),
      };
    } else {
      cTotal.value = 0;
    }
    cTotal.font = { name: 'Calibri', size: 11 };
    cTotal.alignment = { vertical: 'middle', horizontal: 'right' };
    cTotal.numFmt = VALUE_NUM_FMT;
    cTotal.border = THIN_BORDER;
  });

  // Two blank rows, then GRAND TOTAL
  const gtHeaderRowNum = lastSumRow + 3;
  const gtHeaderCell = wsSum.getRow(gtHeaderRowNum).getCell(1);
  gtHeaderCell.value = 'GRAND TOTAL';
  gtHeaderCell.font = { name: 'Calibri', size: 11, bold: true };
  gtHeaderCell.alignment = { vertical: 'middle', horizontal: 'left' };

  grandTotals.forEach((gt, idx) => {
    const rowNum = gtHeaderRowNum + 1 + idx;
    const row = wsSum.getRow(rowNum);
    const excelCurr = toExcelCurrency(gt.currency);

    const cLabel = row.getCell(1);
    cLabel.value = `Grand Total (${excelCurr})`;
    cLabel.font = { name: 'Calibri', size: 11, bold: true };
    cLabel.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: GRAND_TOTAL_FILL } };
    cLabel.alignment = { vertical: 'middle', horizontal: 'left' };
    cLabel.border = THIN_BORDER;

    const cCurr = row.getCell(2);
    cCurr.value = excelCurr;
    cCurr.font = { name: 'Calibri', size: 11, bold: true };
    cCurr.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: GRAND_TOTAL_FILL } };
    cCurr.alignment = { vertical: 'middle', horizontal: 'center' };
    cCurr.border = THIN_BORDER;

    const cVal = row.getCell(3);
    if (lastSumRow >= 5) {
      cVal.value = {
        formula: `SUMIF(B5:B${lastSumRow},B${rowNum},C5:C${lastSumRow})`,
        result: Number(gt.totalFcValue || 0),
      };
    } else {
      cVal.value = 0;
    }
    cVal.font = { name: 'Calibri', size: 11, bold: true };
    cVal.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: GRAND_TOTAL_FILL } };
    cVal.alignment = { vertical: 'middle', horizontal: 'right' };
    cVal.numFmt = VALUE_NUM_FMT;
    cVal.border = THIN_BORDER;
  });

  return wb;
}

export async function exportMonthlyImportExcel(
  report: MonthlyImportReport,
  filename?: string,
): Promise<void> {
  const wb = await buildMonthlyImportWorkbook(report);
  const buffer = await wb.xlsx.writeBuffer();
  const safeLabel = (report.monthLabel || `${report.year}-${report.month}`).replace(/[^a-zA-Z0-9_-]/g, '_');
  const outName = filename || `Monthly_Import_Report_${safeLabel}.xlsx`;
  const blob = new Blob([buffer], {
    type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  });
  triggerDownload(blob, outName);
}
