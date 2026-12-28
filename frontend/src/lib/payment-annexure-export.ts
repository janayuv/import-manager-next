import type ExcelJS from 'exceljs';
import { getCurrencyLocale } from '@/lib/format';
import type { ApprovalBatchAnnexure, Payment, PaymentAnnexure } from '@/services/payment-po-service';

export interface AnnexureExportOptions {
  includeInr?: boolean;
  preparedBy?: string;
  checkedBy?: string;
  approvedBy?: string;
  includeCoveringLetter?: boolean;
  rbiPurposeCode?: string;
  bankChargesBearer?: string;
}

export interface RegisterForexEntry {
  bookedInr: number;
  realizedForexDiff: number;
  missingBoeRateCount: number;
}

const HEADER_FILL = 'FF1F4E78';
const SUBHEADER_FILL = 'FFD9E1F2';
const DRAFT_FILL = 'FFFEE2E2';
const DRAFT_TEXT = 'FF991B1B';
const WHITE = 'FFFFFFFF';

const THIN_BORDER: Partial<ExcelJS.Borders> = {
  top: { style: 'thin' },
  bottom: { style: 'thin' },
  left: { style: 'thin' },
  right: { style: 'thin' },
};

function currencyNumFmt(currency?: string): string {
  const c = (currency ?? '').trim().toUpperCase();
  if (c === 'KRW' || c === 'JPY') return '#,##0';
  return '#,##0.00';
}

function currencyDecimals(currency?: string): number {
  const c = (currency ?? '').trim().toUpperCase();
  return c === 'KRW' || c === 'JPY' ? 0 : 2;
}

function formatMoney(val: number, currency?: string): string {
  const dec = currencyDecimals(currency);
  return Number(val || 0).toLocaleString(getCurrencyLocale(currency), {
    minimumFractionDigits: dec,
    maximumFractionDigits: dec,
  });
}

function colLetter(colIdx1Based: number): string {
  let n = colIdx1Based;
  let out = '';
  while (n > 0) {
    const rem = (n - 1) % 26;
    out = String.fromCharCode(65 + rem) + out;
    n = Math.floor((n - 1) / 26);
  }
  return out;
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

function styleBorderedRow(row: ExcelJS.Row, colCount: number) {
  for (let c = 1; c <= colCount; c++) {
    row.getCell(c).border = THIN_BORDER;
  }
}

export async function buildPaymentAnnexureWorkbook(
  annexure: PaymentAnnexure,
  opts: AnnexureExportOptions = {},
): Promise<ExcelJS.Workbook> {
  const { default: ExcelJS } = await import('exceljs');
  const wb = new ExcelJS.Workbook();
  wb.creator = 'Import Manager Next';
  wb.created = new Date();

  const includeInr = Boolean(opts.includeInr && annexure.inrEquivalent != null && annexure.exchangeRate > 0);
  const isDraft = annexure.status === 'DRAFT';
  const isCancelled = annexure.status === 'CANCELLED';

  const ws = wb.addWorksheet('Payment Annexure', {
    views: [{ state: 'frozen', xSplit: 0, ySplit: 12, topLeftCell: 'A13', showGridLines: true }],
    pageSetup: {
      paperSize: 9,
      orientation: 'landscape',
      fitToPage: true,
      fitToWidth: 1,
      fitToHeight: 0,
    },
  });

  const baseWidths = [6, 18, 18, 12, 16, 14, 15, 14, 13, 16];
  if (includeInr) baseWidths.push(16);
  baseWidths.push(24, 24);
  ws.columns = baseWidths.map((width) => ({ width }));
  const colCount = baseWidths.length;
  const lastCol = colLetter(colCount);

  // Row 1: Title
  ws.mergeCells(`A1:${lastCol}1`);
  const titleCell = ws.getCell('A1');
  titleCell.value = `${annexure.remitterCompany || 'Company'} — PAYMENT APPROVAL ANNEXURE`;
  titleCell.font = { name: 'Calibri', size: 14, bold: true, color: { argb: WHITE } };
  titleCell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
  titleCell.alignment = { vertical: 'middle', horizontal: 'center' };
  ws.getRow(1).height = 26;

  // Row 2: Statutory Subtitle
  const statParts = [
    annexure.remitterAddress,
    annexure.remitterIec ? `IEC: ${annexure.remitterIec}` : '',
    annexure.remitterGstin ? `GSTIN: ${annexure.remitterGstin}` : '',
    annexure.remitterPan ? `PAN: ${annexure.remitterPan}` : '',
  ].filter(Boolean);
  ws.mergeCells(`A2:${lastCol}2`);
  const subCell = ws.getCell('A2');
  subCell.value = statParts.join(' | ') || `Generated on ${annexure.generatedDate}`;
  subCell.font = { name: 'Calibri', size: 9, italic: true };
  subCell.alignment = { vertical: 'middle', horizontal: 'center' };

  // Row 3: Status Banner
  ws.mergeCells(`A3:${lastCol}3`);
  const statusCell = ws.getCell('A3');
  if (isDraft) {
    statusCell.value = 'DRAFT — FOR APPROVAL ONLY (UTR / BANK EXECUTION PENDING)';
    statusCell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: DRAFT_FILL } };
    statusCell.font = { name: 'Calibri', size: 10, bold: true, color: { argb: DRAFT_TEXT } };
  } else if (isCancelled) {
    statusCell.value = 'CANCELLED VOUCHER — DO NOT REMIT';
    statusCell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: DRAFT_FILL } };
    statusCell.font = { name: 'Calibri', size: 10, bold: true, color: { argb: DRAFT_TEXT } };
  } else {
    statusCell.value = `PROCESSED REMITTANCE | Annexure: ${annexure.annexureNumber} | Voucher: ${annexure.paymentVoucherNumber}`;
    statusCell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };
    statusCell.font = { name: 'Calibri', size: 10, bold: true };
  }
  statusCell.alignment = { vertical: 'middle', horizontal: 'center' };

  // Rows 5-10: Remitter & Beneficiary Grid
  const midCol = Math.max(4, Math.floor(colCount / 2));
  const midLetter = colLetter(midCol);
  const rightStartLetter = colLetter(midCol + 1);

  ws.mergeCells(`A5:${midLetter}5`);
  ws.getCell('A5').value = 'REMITTANCE METADATA';
  ws.getCell('A5').font = { name: 'Calibri', size: 10, bold: true };
  ws.getCell('A5').fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };

  ws.mergeCells(`${rightStartLetter}5:${lastCol}5`);
  ws.getCell(`${rightStartLetter}5`).value = 'BENEFICIARY DETAILS';
  ws.getCell(`${rightStartLetter}5`).font = { name: 'Calibri', size: 10, bold: true };
  ws.getCell(`${rightStartLetter}5`).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };

  const metaPairs: Array<[string, string]> = [
    [`Annexure No: ${annexure.annexureNumber} | Voucher: ${annexure.paymentVoucherNumber}`, `Supplier: ${annexure.supplierName} (${annexure.supplierCountry || '-'})`],
    [`Payment Date: ${annexure.paymentDate} | Mode: ${annexure.paymentMode}`, `Beneficiary: ${annexure.beneficiaryName || annexure.supplierName}`],
    [`Remitting AD Bank: ${annexure.remitterBank || '-'} (${annexure.remitterBranch || '-'})`, `Beneficiary Bank: ${annexure.beneficiaryBank || '-'}`],
    [`AD Account: ${annexure.remitterAccount || '-'} | IFSC: ${annexure.remitterIfsc || '-'}`, `Account / IBAN: ${annexure.beneficiaryAccount || annexure.beneficiaryIban || '-'}`],
    [`UTR / Ref: ${annexure.referenceNumber || 'PENDING'} | Currency: ${annexure.currency}`, `SWIFT / BIC: ${annexure.beneficiarySwift || 'MISSING SWIFT'}`],
  ];
  metaPairs.forEach(([left, right], i) => {
    const r = 6 + i;
    ws.mergeCells(`A${r}:${midLetter}${r}`);
    ws.getCell(`A${r}`).value = left;
    ws.getCell(`A${r}`).font = { name: 'Calibri', size: 9.5 };
    ws.mergeCells(`${rightStartLetter}${r}:${lastCol}${r}`);
    ws.getCell(`${rightStartLetter}${r}`).value = right;
    ws.getCell(`${rightStartLetter}${r}`).font = { name: 'Calibri', size: 9.5 };
    styleBorderedRow(ws.getRow(r), colCount);
  });

  // Row 12: Table Header
  const headerRowIdx = 12;
  const headers = [
    'S.No',
    'Doc Type',
    'Doc Number',
    'Doc Date',
    'BL / AWB No.',
    'BOE No.',
    `Gross (${annexure.currency})`,
    `Adv Adj (${annexure.currency})`,
    `Deduct (${annexure.currency})`,
    `Net Payable (${annexure.currency})`,
  ];
  if (includeInr) headers.push('INR Equivalent');
  headers.push('Terms / Milestone', 'Remarks');

  const hdrRow = ws.getRow(headerRowIdx);
  headers.forEach((h, idx) => {
    const c = hdrRow.getCell(idx + 1);
    c.value = h;
    c.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
    c.font = { name: 'Calibri', size: 10, bold: true, color: { argb: WHITE } };
    c.alignment = { vertical: 'middle', horizontal: idx >= 6 && idx <= (includeInr ? 10 : 9) ? 'right' : 'left', wrapText: true };
    c.border = THIN_BORDER;
  });
  hdrRow.height = 22;

  const numFmt = currencyNumFmt(annexure.currency);
  const firstDataRow = headerRowIdx + 1;

  annexure.items.forEach((item, idx) => {
    const rIdx = firstDataRow + idx;
    const row = ws.getRow(rIdx);
    const vals: Array<string | number> = [
      item.slNo,
      item.documentType,
      item.documentNumber,
      item.documentDate,
      item.blAwbNumber || '—',
      item.boeNumber || '—',
      item.grossAmount,
      item.advanceAdjusted,
      item.deductions,
      item.netAmount,
    ];
    if (includeInr) {
      vals.push(Math.round(item.netAmount * annexure.exchangeRate * 100) / 100);
    }
    vals.push(item.paymentTermMilestone || '', item.remarks || '');

    vals.forEach((v, cIdx) => {
      const cell = row.getCell(cIdx + 1);
      cell.value = v;
      cell.font = { name: 'Calibri', size: 9.5 };
      cell.border = THIN_BORDER;
      if (cIdx >= 6 && cIdx <= 9) {
        cell.numFmt = numFmt;
        cell.alignment = { horizontal: 'right' };
      } else if (includeInr && cIdx === 10) {
        cell.numFmt = '#,##0.00';
        cell.alignment = { horizontal: 'right' };
      }
    });
  });

  const lastDataRow = Math.max(firstDataRow, firstDataRow + annexure.items.length - 1);
  const totalRowIdx = firstDataRow + annexure.items.length;
  const totalRow = ws.getRow(totalRowIdx);
  totalRow.getCell(3).value = 'GRAND TOTAL';
  totalRow.getCell(7).value = { formula: `SUM(G${firstDataRow}:G${lastDataRow})`, result: annexure.totalGrossAmount };
  totalRow.getCell(8).value = { formula: `SUM(H${firstDataRow}:H${lastDataRow})`, result: annexure.totalAdvanceAdjusted };
  totalRow.getCell(9).value = { formula: `SUM(I${firstDataRow}:I${lastDataRow})`, result: annexure.totalDeductions };
  totalRow.getCell(10).value = { formula: `SUM(J${firstDataRow}:J${lastDataRow})`, result: annexure.totalNetAmount };
  for (let c = 7; c <= 10; c++) {
    totalRow.getCell(c).numFmt = numFmt;
    totalRow.getCell(c).alignment = { horizontal: 'right' };
  }
  if (includeInr) {
    totalRow.getCell(11).value = {
      formula: `SUM(K${firstDataRow}:K${lastDataRow})`,
      result: annexure.inrEquivalent ?? 0,
    };
    totalRow.getCell(11).numFmt = '#,##0.00';
    totalRow.getCell(11).alignment = { horizontal: 'right' };
  }
  for (let c = 1; c <= colCount; c++) {
    const cell = totalRow.getCell(c);
    cell.font = { name: 'Calibri', size: 10, bold: true };
    cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };
    cell.border = THIN_BORDER;
  }

  // Amount in words
  const wordsRowIdx = totalRowIdx + 2;
  ws.mergeCells(`A${wordsRowIdx}:${lastCol}${wordsRowIdx}`);
  const wordsCell = ws.getCell(`A${wordsRowIdx}`);
  wordsCell.value = `Amount in Words: ${annexure.netAmountInWords}`;
  wordsCell.font = { name: 'Calibri', size: 10, bold: true };

  // Signatories
  const sigRowIdx = wordsRowIdx + 3;
  const prep = opts.preparedBy || annexure.preparedBy || 'Accounts Executive';
  const chk = opts.checkedBy || annexure.checkedBy || 'Finance Manager';
  const app = opts.approvedBy || annexure.approvedBy || 'Authorized Signatory';
  ws.getCell(`B${sigRowIdx}`).value = `Prepared By: ${prep}`;
  ws.getCell(`F${sigRowIdx}`).value = `Checked By: ${chk}`;
  ws.getCell(`${colLetter(colCount - 1)}${sigRowIdx}`).value = `Approved By: ${app}`;
  ws.getRow(sigRowIdx).font = { name: 'Calibri', size: 9.5, bold: true };

  return wb;
}

export async function exportPaymentAnnexureExcel(
  annexure: PaymentAnnexure,
  opts: AnnexureExportOptions = {},
): Promise<void> {
  const wb = await buildPaymentAnnexureWorkbook(annexure, opts);
  const buffer = await wb.xlsx.writeBuffer();
  triggerDownload(
    new Blob([buffer], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }),
    `${annexure.annexureNumber}.xlsx`,
  );
}

export function formatCoveringLetterSummary(
  annexure: PaymentAnnexure,
  opts: AnnexureExportOptions = {},
): {
  subject: string;
  addressee: string;
  rbiPurposeCode: string;
  chargesBearer: string;
  underlyingDocs: string;
  declaration: string;
} {
  const allAdvance =
    annexure.items.length > 0 &&
    annexure.items.every((it) => it.documentType.toLowerCase().includes('advance'));
  const rbiPurposeCode =
    (opts.rbiPurposeCode || annexure.rbiPurposeCode || '').trim() ||
    (allAdvance ? 'S0101' : 'S0102');
  const chargesBearer =
    (opts.bankChargesBearer || annexure.bankChargesBearer || '').trim() || 'OUR';
  const underlyingDocs = annexure.items
    .map((it) => {
      const parts = [it.documentNumber];
      if (it.blAwbNumber) parts.push(`BL/AWB ${it.blAwbNumber}`);
      if (it.boeNumber) parts.push(`BOE ${it.boeNumber}`);
      return parts.join(' / ');
    })
    .join('; ');
  const adCodeText = annexure.remitterAdCode ? ` (AD Code: ${annexure.remitterAdCode})` : '';

  return {
    addressee: `The Branch Manager, ${annexure.remitterBank || 'Authorized Dealer Bank'}${annexure.remitterBranch ? `, ${annexure.remitterBranch}` : ''}${adCodeText}`,
    subject: `Request for Outward Foreign Remittance — ${annexure.currency} ${formatMoney(annexure.totalNetAmount, annexure.currency)} (${annexure.paymentVoucherNumber})`,
    rbiPurposeCode,
    chargesBearer,
    underlyingDocs: underlyingDocs || annexure.paymentVoucherNumber,
    declaration:
      'We hereby declare that the goods imported / to be imported are permissible under the prevailing Foreign Trade Policy and that this outward remittance complies with the Foreign Exchange Management Act (FEMA), 1999 and RBI Master Directions for Imports.',
  };
}

function renderBankCoveringLetterPage(
  doc: any,
  annexure: PaymentAnnexure,
  opts: AnnexureExportOptions,
): void {
  const summary = formatCoveringLetterSummary(annexure, opts);
  doc.setFontSize(13);
  doc.setTextColor(15, 23, 42);
  doc.text(annexure.remitterCompany || 'Company', 14, 16);

  doc.setFontSize(8.5);
  doc.setTextColor(71, 85, 105);
  const statLine = [
    annexure.remitterAddress,
    annexure.remitterIec ? `IEC: ${annexure.remitterIec}` : '',
    annexure.remitterGstin ? `GSTIN: ${annexure.remitterGstin}` : '',
    annexure.remitterPan ? `PAN: ${annexure.remitterPan}` : '',
  ]
    .filter(Boolean)
    .join(' | ');
  if (statLine) {
    doc.text(doc.splitTextToSize(statLine, 265), 14, 21.5);
  }

  doc.setDrawColor(203, 213, 225);
  doc.line(14, 28, 283, 28);

  doc.setFontSize(9.5);
  doc.setTextColor(15, 23, 42);
  doc.text(`Ref: ${annexure.annexureNumber} | Date: ${annexure.paymentDate || annexure.generatedDate}`, 14, 34);
  doc.text('To,', 14, 41);
  doc.text(summary.addressee, 14, 46);

  doc.setFont('helvetica', 'bold');
  doc.text(`Subject: ${summary.subject}`, 14, 54);
  doc.setFont('helvetica', 'normal');

  doc.setFillColor(248, 250, 252);
  doc.roundedRect(14, 59, 269, 62, 2, 2, 'F');
  doc.setFontSize(8.5);
  doc.setTextColor(30, 41, 59);
  const detailsLeft = doc.splitTextToSize(
    `Debit Account No.: ${annexure.remitterAccount || '—'}\n` +
      `IFSC / SWIFT: ${annexure.remitterIfsc || '—'} / ${annexure.remitterSwift || '—'}\n` +
      `Remittance Currency & Amount: ${annexure.currency} ${formatMoney(annexure.totalNetAmount, annexure.currency)}\n` +
      `Amount in Words: ${annexure.netAmountInWords}\n` +
      `RBI Purpose Code: ${summary.rbiPurposeCode}   |   Foreign Bank Charges: ${summary.chargesBearer}`,
    130,
  );
  const detailsRight = doc.splitTextToSize(
    `Beneficiary Name: ${annexure.beneficiaryName || annexure.supplierName}\n` +
      `Beneficiary Bank: ${annexure.beneficiaryBank || '—'}\n` +
      `Beneficiary Account / IBAN: ${annexure.beneficiaryAccount || annexure.beneficiaryIban || '—'}\n` +
      `Beneficiary SWIFT / BIC: ${annexure.beneficiarySwift || 'MISSING SWIFT'}\n` +
      `Underlying Docs: ${summary.underlyingDocs}`,
    126,
  );
  doc.text(detailsLeft, 18, 66);
  doc.text(detailsRight, 154, 66);

  doc.setFontSize(8.5);
  doc.setTextColor(51, 65, 85);
  doc.text('FEMA Declaration:', 14, 130);
  doc.text(doc.splitTextToSize(summary.declaration, 269), 14, 135);

  doc.setDrawColor(148, 163, 184);
  doc.line(14, 170, 84, 170);
  doc.setFontSize(8.5);
  doc.text(`For ${annexure.remitterCompany || 'Company'}`, 14, 163);
  doc.text(`Authorized Signatory (${opts.approvedBy || annexure.approvedBy || 'Authorized Signatory'})`, 14, 175);
}

export async function exportPaymentAnnexurePdf(
  annexure: PaymentAnnexure,
  opts: AnnexureExportOptions = {},
): Promise<void> {
  const [{ jsPDF }, { default: autoTable }] = await Promise.all([
    import('jspdf'),
    import('jspdf-autotable'),
  ]);
  const doc = new jsPDF({ orientation: 'landscape', unit: 'mm', format: 'a4' });
  if (opts.includeCoveringLetter) {
    renderBankCoveringLetterPage(doc, annexure, opts);
    doc.addPage();
  }
  const includeInr = Boolean(opts.includeInr && annexure.inrEquivalent != null && annexure.exchangeRate > 0);
  const isDraft = annexure.status === 'DRAFT';
  const isCancelled = annexure.status === 'CANCELLED';

  let headerX = 14;
  if (annexure.remitterLogoData && annexure.remitterLogoData.startsWith('data:image/')) {
    try {
      const fmt = annexure.remitterLogoData.includes('image/png') ? 'PNG' : 'JPEG';
      doc.addImage(annexure.remitterLogoData, fmt, 14, 10, 14, 14);
      headerX = 31;
    } catch {
      // Ignore invalid logo data URI
    }
  }

  doc.setFontSize(14);
  doc.setTextColor(15, 23, 42);
  doc.text(`${annexure.remitterCompany || 'Company'} — PAYMENT APPROVAL ANNEXURE`, headerX, 15);

  doc.setFontSize(8);
  doc.setTextColor(71, 85, 105);
  const statLine = [
    annexure.remitterAddress,
    annexure.remitterIec ? `IEC: ${annexure.remitterIec}` : '',
    annexure.remitterGstin ? `GSTIN: ${annexure.remitterGstin}` : '',
    annexure.remitterPan ? `PAN: ${annexure.remitterPan}` : '',
  ]
    .filter(Boolean)
    .join(' | ');
  if (statLine) {
    doc.text(doc.splitTextToSize(statLine, 250), headerX, 20);
  }

  if (isDraft || isCancelled) {
    doc.setFillColor(254, 226, 226);
    doc.roundedRect(14, 25, 269, 7, 1.5, 1.5, 'F');
    doc.setFontSize(9);
    doc.setTextColor(153, 27, 27);
    doc.text(
      isDraft
        ? 'DRAFT — FOR INTERNAL APPROVAL ONLY (BANK UTR / EXECUTION PENDING)'
        : 'CANCELLED VOUCHER — DO NOT REMIT',
      148.5,
      29.8,
      { align: 'center' },
    );
  }

  const boxTop = isDraft || isCancelled ? 35 : 27;
  doc.setFillColor(248, 250, 252);
  doc.roundedRect(14, boxTop, 132, 34, 2, 2, 'F');
  doc.roundedRect(151, boxTop, 132, 34, 2, 2, 'F');

  doc.setFontSize(9);
  doc.setTextColor(15, 23, 42);
  doc.text('REMITTANCE METADATA', 18, boxTop + 5);
  doc.text('BENEFICIARY DETAILS', 155, boxTop + 5);

  doc.setFontSize(8);
  doc.setTextColor(71, 85, 105);
  const leftLines = doc.splitTextToSize(
    `Annexure: ${annexure.annexureNumber} | Voucher: ${annexure.paymentVoucherNumber}\n` +
      `Date: ${annexure.paymentDate} | Mode: ${annexure.paymentMode}\n` +
      `AD Bank: ${annexure.remitterBank || '-'} (${annexure.remitterAccount || '-'})\n` +
      `UTR / Ref: ${annexure.referenceNumber || 'PENDING'} | Currency: ${annexure.currency}`,
    124,
  );
  const rightLines = doc.splitTextToSize(
    `Supplier: ${annexure.supplierName} (${annexure.supplierCountry || '-'})\n` +
      `Beneficiary: ${annexure.beneficiaryName || annexure.supplierName}\n` +
      `Bank: ${annexure.beneficiaryBank || '-'}\n` +
      `Acct/IBAN: ${annexure.beneficiaryAccount || annexure.beneficiaryIban || '-'} | SWIFT: ${annexure.beneficiarySwift || 'MISSING'}`,
    124,
  );
  doc.text(leftLines, 18, boxTop + 10);
  doc.text(rightLines, 155, boxTop + 10);

  const headRow = [
    '#',
    'Doc Type',
    'Doc Number',
    'Doc Date',
    'BL / AWB',
    'BOE No.',
    `Gross (${annexure.currency})`,
    `Adv Adj (${annexure.currency})`,
    `Deduct (${annexure.currency})`,
    `Net (${annexure.currency})`,
  ];
  if (includeInr) headRow.push('INR Eq.');
  headRow.push('Terms / Milestone');

  const bodyRows = annexure.items.map((it) => {
    const row: Array<string | number> = [
      it.slNo,
      it.documentType,
      it.documentNumber,
      it.documentDate,
      it.blAwbNumber || '—',
      it.boeNumber || '—',
      formatMoney(it.grossAmount, annexure.currency),
      formatMoney(it.advanceAdjusted, annexure.currency),
      formatMoney(it.deductions, annexure.currency),
      formatMoney(it.netAmount, annexure.currency),
    ];
    if (includeInr) {
      row.push(formatMoney(it.netAmount * annexure.exchangeRate, 'INR'));
    }
    row.push(it.paymentTermMilestone || '');
    return row;
  });

  const footRow: Array<string | number> = [
    '',
    '',
    'TOTAL',
    '',
    '',
    '',
    formatMoney(annexure.totalGrossAmount, annexure.currency),
    formatMoney(annexure.totalAdvanceAdjusted, annexure.currency),
    formatMoney(annexure.totalDeductions, annexure.currency),
    formatMoney(annexure.totalNetAmount, annexure.currency),
  ];
  if (includeInr) {
    footRow.push(formatMoney(annexure.inrEquivalent ?? 0, 'INR'));
  }
  footRow.push('');

  autoTable(doc, {
    startY: boxTop + 38,
    head: [headRow],
    body: bodyRows,
    foot: [footRow],
    theme: 'grid',
    headStyles: { fillColor: [31, 78, 120], textColor: [255, 255, 255], fontSize: 8 },
    footStyles: { fillColor: [217, 225, 242], textColor: [15, 23, 42], fontStyle: 'bold', fontSize: 8 },
    styles: { fontSize: 7.5, cellPadding: 2 },
    columnStyles: {
      0: { cellWidth: 8 },
      6: { halign: 'right' },
      7: { halign: 'right' },
      8: { halign: 'right' },
      9: { halign: 'right', fontStyle: 'bold' },
      ...(includeInr ? { 10: { halign: 'right' } } : {}),
    },
  });

  let finalY = ((doc as any).lastAutoTable?.finalY ?? boxTop + 55) + 8;
  const pageHeight = doc.internal.pageSize.getHeight();
  if (finalY + 32 > pageHeight - 12) {
    doc.addPage();
    finalY = 20;
  }

  doc.setFontSize(9);
  doc.setTextColor(30, 41, 59);
  doc.text(doc.splitTextToSize(`Amount in Words: ${annexure.netAmountInWords}`, 265), 14, finalY);

  const sigY = finalY + 18;
  doc.setDrawColor(148, 163, 184);
  doc.line(14, sigY, 75, sigY);
  doc.line(115, sigY, 180, sigY);
  doc.line(215, sigY, 280, sigY);

  doc.setFontSize(8);
  doc.setTextColor(71, 85, 105);
  doc.text(`Prepared By: ${opts.preparedBy || annexure.preparedBy || 'Accounts Executive'}`, 14, sigY + 4.5);
  doc.text(`Checked By: ${opts.checkedBy || annexure.checkedBy || 'Finance Manager'}`, 115, sigY + 4.5);
  doc.text(`Approved By: ${opts.approvedBy || annexure.approvedBy || 'Authorized Signatory'}`, 215, sigY + 4.5);

  const totalPages = doc.getNumberOfPages();
  for (let p = 1; p <= totalPages; p++) {
    doc.setPage(p);
    doc.setFontSize(7.5);
    doc.setTextColor(100, 116, 139);
    doc.text(`Generated ${annexure.generatedDate} | Import Manager ERP`, 14, pageHeight - 6);
    doc.text(`Page ${p} of ${totalPages}`, 283, pageHeight - 6, { align: 'right' });
  }

  doc.save(`${annexure.annexureNumber}.pdf`);
}

export async function buildApprovalBatchWorkbook(
  annexure: ApprovalBatchAnnexure,
  opts: AnnexureExportOptions = {},
): Promise<ExcelJS.Workbook> {
  const { default: ExcelJS } = await import('exceljs');
  const wb = new ExcelJS.Workbook();
  wb.creator = 'Import Manager Next';
  wb.created = new Date();

  // Sheet 1: Consolidated Invoice Approval Annexure
  const ws1 = wb.addWorksheet('Approval Annexure', {
    views: [{ state: 'frozen', xSplit: 0, ySplit: 5, topLeftCell: 'A6', showGridLines: true }],
    pageSetup: { paperSize: 9, orientation: 'landscape', fitToPage: true, fitToWidth: 1, fitToHeight: 0 },
  });
  ws1.columns = [
    { width: 6 },
    { width: 17 },
    { width: 11 },
    { width: 24 },
    { width: 26 },
    { width: 18 },
    { width: 12 },
    { width: 16 },
    { width: 14 },
    { width: 10 },
    { width: 16 },
    { width: 15 },
  ];

  ws1.mergeCells('A1:L1');
  const t1 = ws1.getCell('A1');
  t1.value = `${annexure.remitterCompany || 'Company'} — MONTHLY PAYMENT APPROVAL BATCH (${annexure.batchNumber})`;
  t1.font = { name: 'Calibri', size: 13, bold: true, color: { argb: WHITE } };
  t1.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
  t1.alignment = { horizontal: 'center', vertical: 'middle' };
  ws1.getRow(1).height = 24;

  ws1.mergeCells('A2:L2');
  const s1 = ws1.getCell('A2');
  s1.value = `${annexure.title} | Month: ${annexure.batchMonth || '-'} | Status: ${annexure.status} | Generated: ${annexure.generatedDate}`;
  s1.font = { name: 'Calibri', size: 9.5, italic: true };
  s1.alignment = { horizontal: 'center' };

  const headers1 = [
    'Sr No',
    'Voucher #',
    'Status',
    'Supplier Name',
    'Description',
    'Invoice No',
    'Invoice Date',
    'BL / AWB',
    'BOE No.',
    'Currency',
    'Gross Amount',
    'Net Payable',
  ];
  const hr1 = ws1.getRow(5);
  headers1.forEach((h, i) => {
    const c = hr1.getCell(i + 1);
    c.value = h;
    c.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
    c.font = { name: 'Calibri', size: 10, bold: true, color: { argb: WHITE } };
    c.alignment = { horizontal: i >= 10 ? 'right' : 'left', vertical: 'middle' };
    c.border = THIN_BORDER;
  });

  (annexure.rows || []).forEach((r, idx) => {
    const row = ws1.getRow(6 + idx);
    const vals: Array<string | number> = [
      r.slNo,
      r.voucherNumber,
      r.voucherStatus,
      r.supplierName,
      r.description || '—',
      r.invoiceNumber,
      r.invoiceDate,
      r.blAwbNumber || '—',
      r.boeNumber || '—',
      r.currency,
      r.grossAmount,
      r.netAmount,
    ];
    vals.forEach((v, ci) => {
      const c = row.getCell(ci + 1);
      c.value = v;
      c.font = { name: 'Calibri', size: 9.5 };
      c.border = THIN_BORDER;
      if (ci >= 10) {
        c.numFmt = currencyNumFmt(r.currency);
        c.alignment = { horizontal: 'right' };
      }
    });
  });

  // Currency Grand Totals block on Sheet 1
  let curRow = 7 + (annexure.rows?.length || 0);
  ws1.getCell(`I${curRow}`).value = 'CURRENCY GRAND TOTALS';
  ws1.getCell(`I${curRow}`).font = { name: 'Calibri', size: 10, bold: true };
  curRow++;
  (annexure.currencyTotals || []).forEach((ct) => {
    const r = ws1.getRow(curRow++);
    r.getCell(10).value = ct.currency;
    r.getCell(11).value = `${ct.count} voucher(s)`;
    r.getCell(12).value = ct.totalAmount;
    r.getCell(12).numFmt = currencyNumFmt(ct.currency);
    r.getCell(12).alignment = { horizontal: 'right' };
    for (let c = 10; c <= 12; c++) {
      r.getCell(c).font = { name: 'Calibri', size: 10, bold: true };
      r.getCell(c).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };
      r.getCell(c).border = THIN_BORDER;
    }
  });

  const sigRow = curRow + 2;
  ws1.getCell(`B${sigRow}`).value = `Prepared By: ${opts.preparedBy || annexure.preparedBy || 'Accounts Executive'}`;
  ws1.getCell(`E${sigRow}`).value = `Checked By: ${opts.checkedBy || annexure.checkedBy || 'Finance Manager'}`;
  ws1.getCell(`I${sigRow}`).value = `Approved By: ${opts.approvedBy || annexure.approvedBy || 'Authorized Signatory'}`;
  ws1.getRow(sigRow).font = { name: 'Calibri', size: 9.5, bold: true };

  // Sheet 2: Supplier Summary (one row per DRAFT voucher)
  const ws2 = wb.addWorksheet('Supplier Summary', {
    views: [{ state: 'frozen', xSplit: 0, ySplit: 4, topLeftCell: 'A5', showGridLines: true }],
    pageSetup: { paperSize: 9, orientation: 'landscape', fitToPage: true, fitToWidth: 1, fitToHeight: 0 },
  });
  ws2.columns = [
    { width: 18 },
    { width: 12 },
    { width: 26 },
    { width: 10 },
    { width: 10 },
    { width: 16 },
    { width: 24 },
    { width: 16 },
    { width: 26 },
  ];
  ws2.mergeCells('A1:I1');
  const t2 = ws2.getCell('A1');
  t2.value = `SUPPLIER REMITTANCE SUMMARY — ${annexure.batchNumber}`;
  t2.font = { name: 'Calibri', size: 13, bold: true, color: { argb: WHITE } };
  t2.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
  t2.alignment = { horizontal: 'center', vertical: 'middle' };

  const headers2 = [
    'Voucher #',
    'Status',
    'Supplier',
    'Invoices',
    'Currency',
    'Net Payable',
    'Beneficiary Bank',
    'SWIFT / BIC',
    'Compliance Note',
  ];
  const hr2 = ws2.getRow(4);
  headers2.forEach((h, i) => {
    const c = hr2.getCell(i + 1);
    c.value = h;
    c.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
    c.font = { name: 'Calibri', size: 10, bold: true, color: { argb: WHITE } };
    c.alignment = { horizontal: i === 5 || i === 3 ? 'right' : 'left' };
    c.border = THIN_BORDER;
  });

  (annexure.supplierSubtotals || []).forEach((s, idx) => {
    const row = ws2.getRow(5 + idx);
    const vals: Array<string | number> = [
      s.voucherNumber,
      s.voucherStatus,
      s.supplierName,
      s.invoiceCount,
      s.currency,
      s.totalNetAmount,
      s.beneficiaryBank || '—',
      s.beneficiarySwift || 'MISSING',
      s.missingSwiftWarning ? 'WARNING: Missing Beneficiary SWIFT' : 'OK',
    ];
    vals.forEach((v, ci) => {
      const c = row.getCell(ci + 1);
      c.value = v;
      c.font = {
        name: 'Calibri',
        size: 9.5,
        color: s.missingSwiftWarning && ci >= 7 ? { argb: DRAFT_TEXT } : undefined,
      };
      c.border = THIN_BORDER;
      if (ci === 5) {
        c.numFmt = currencyNumFmt(s.currency);
        c.alignment = { horizontal: 'right' };
      } else if (ci === 3) {
        c.alignment = { horizontal: 'right' };
      }
    });
  });

  return wb;
}

export async function exportApprovalBatchExcel(
  annexure: ApprovalBatchAnnexure,
  opts: AnnexureExportOptions = {},
): Promise<void> {
  const wb = await buildApprovalBatchWorkbook(annexure, opts);
  const buffer = await wb.xlsx.writeBuffer();
  triggerDownload(
    new Blob([buffer], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }),
    `${annexure.batchNumber.replace(/\//g, '-')}.xlsx`,
  );
}

export async function exportApprovalBatchPdf(
  annexure: ApprovalBatchAnnexure,
  opts: AnnexureExportOptions = {},
): Promise<void> {
  const [{ jsPDF }, { default: autoTable }] = await Promise.all([
    import('jspdf'),
    import('jspdf-autotable'),
  ]);
  const doc = new jsPDF({ orientation: 'landscape', unit: 'mm', format: 'a4' });

  doc.setFontSize(14);
  doc.setTextColor(15, 23, 42);
  doc.text(`${annexure.remitterCompany || 'Company'} — MONTHLY PAYMENT APPROVAL BATCH`, 14, 15);
  doc.setFontSize(8.5);
  doc.setTextColor(71, 85, 105);
  doc.text(
    `Batch: ${annexure.batchNumber} | Month: ${annexure.batchMonth || '-'} | Status: ${annexure.status} | Generated: ${annexure.generatedDate}`,
    14,
    21,
  );

  autoTable(doc, {
    startY: 26,
    head: [['#', 'Voucher #', 'Supplier', 'Description', 'Invoice No', 'Date', 'BL / AWB', 'BOE', 'Curr', 'Net Payable']],
    body: (annexure.rows || []).map((r) => [
      r.slNo,
      r.voucherNumber,
      r.supplierName,
      r.description || '—',
      r.invoiceNumber,
      r.invoiceDate,
      r.blAwbNumber || '—',
      r.boeNumber || '—',
      r.currency,
      formatMoney(r.netAmount, r.currency),
    ]),
    theme: 'grid',
    headStyles: { fillColor: [31, 78, 120], textColor: [255, 255, 255], fontSize: 8 },
    styles: { fontSize: 7.5, cellPadding: 1.8 },
    columnStyles: { 0: { cellWidth: 8 }, 9: { halign: 'right', fontStyle: 'bold' } },
  });

  const afterRowsY = ((doc as any).lastAutoTable?.finalY ?? 40) + 6;
  autoTable(doc, {
    startY: afterRowsY,
    head: [['Voucher #', 'Supplier', 'Invoices', 'Currency', 'Total Net Payable', 'Beneficiary Bank', 'SWIFT']],
    body: (annexure.supplierSubtotals || []).map((s) => [
      s.voucherNumber,
      s.supplierName,
      s.invoiceCount,
      s.currency,
      formatMoney(s.totalNetAmount, s.currency),
      s.beneficiaryBank || '—',
      s.missingSwiftWarning ? 'MISSING SWIFT' : (s.beneficiarySwift || '—'),
    ]),
    theme: 'grid',
    headStyles: { fillColor: [51, 65, 85], textColor: [255, 255, 255], fontSize: 8 },
    styles: { fontSize: 7.5, cellPadding: 1.8 },
    columnStyles: { 2: { halign: 'right' }, 4: { halign: 'right', fontStyle: 'bold' } },
  });

  let finalY = ((doc as any).lastAutoTable?.finalY ?? afterRowsY + 20) + 8;
  const pageHeight = doc.internal.pageSize.getHeight();
  if (finalY + 30 > pageHeight - 12) {
    doc.addPage();
    finalY = 20;
  }

  doc.setFontSize(9);
  doc.setTextColor(15, 23, 42);
  const totText = (annexure.currencyTotals || [])
    .map((ct) => `${ct.currency}: ${formatMoney(ct.totalAmount, ct.currency)} (${ct.count} voucher${ct.count === 1 ? '' : 's'})`)
    .join('   |   ');
  doc.text(`Currency Grand Totals: ${totText || '—'}`, 14, finalY);

  const sigY = finalY + 16;
  doc.setDrawColor(148, 163, 184);
  doc.line(14, sigY, 75, sigY);
  doc.line(115, sigY, 180, sigY);
  doc.line(215, sigY, 280, sigY);
  doc.setFontSize(8);
  doc.setTextColor(71, 85, 105);
  doc.text(`Prepared By: ${opts.preparedBy || annexure.preparedBy || 'Accounts Executive'}`, 14, sigY + 4.5);
  doc.text(`Checked By: ${opts.checkedBy || annexure.checkedBy || 'Finance Manager'}`, 115, sigY + 4.5);
  doc.text(`Approved By: ${opts.approvedBy || annexure.approvedBy || 'Authorized Signatory'}`, 215, sigY + 4.5);

  const totalPages = doc.getNumberOfPages();
  for (let p = 1; p <= totalPages; p++) {
    doc.setPage(p);
    doc.setFontSize(7.5);
    doc.setTextColor(100, 116, 139);
    doc.text(`Batch ${annexure.batchNumber} | Import Manager ERP`, 14, pageHeight - 6);
    doc.text(`Page ${p} of ${totalPages}`, 283, pageHeight - 6, { align: 'right' });
  }

  doc.save(`${annexure.batchNumber.replace(/\//g, '-')}.pdf`);
}

export async function buildPaymentRegisterWorkbook(
  payments: Payment[],
  filterLabel = 'All Vouchers',
  forexByPaymentId?: Record<string, RegisterForexEntry>,
): Promise<ExcelJS.Workbook> {
  const { default: ExcelJS } = await import('exceljs');
  const wb = new ExcelJS.Workbook();
  wb.creator = 'Import Manager Next';
  wb.created = new Date();
  const hasForex = Boolean(forexByPaymentId && Object.keys(forexByPaymentId).length > 0);

  const ws = wb.addWorksheet('Payment Register', {
    views: [{ state: 'frozen', xSplit: 0, ySplit: 4, topLeftCell: 'A5', showGridLines: true }],
    pageSetup: { paperSize: 9, orientation: 'landscape', fitToPage: true, fitToWidth: 1, fitToHeight: 0 },
  });

  const cols: Array<{ width: number }> = [
    { width: 17 }, // Voucher #
    { width: 12 }, // Date
    { width: 12 }, // Status
    { width: 20 }, // Type
    { width: 26 }, // Supplier
    { width: 15 }, // Mode
    { width: 18 }, // UTR / Ref
    { width: 18 }, // AD Bank
    { width: 10 }, // Currency
    { width: 16 }, // Amount
    { width: 11 }, // FX Rate
    { width: 16 }, // INR Eq
    { width: 26 }, // Notes
  ];
  if (hasForex) {
    cols.push({ width: 16 }, { width: 18 });
  }
  ws.columns = cols;
  const lastCol = colLetter(cols.length);

  ws.mergeCells(`A1:${lastCol}1`);
  const t = ws.getCell('A1');
  t.value = 'PAYMENT REGISTER — IMPORT REMITTANCES';
  t.font = { name: 'Calibri', size: 13, bold: true, color: { argb: WHITE } };
  t.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
  t.alignment = { horizontal: 'center', vertical: 'middle' };
  ws.getRow(1).height = 24;

  ws.mergeCells(`A2:${lastCol}2`);
  const sub = ws.getCell('A2');
  sub.value = `Filter: ${filterLabel} | Records: ${payments.length}`;
  sub.font = { name: 'Calibri', size: 9.5, italic: true };
  sub.alignment = { horizontal: 'center' };

  const headers = [
    'Voucher #',
    'Date',
    'Status',
    'Type',
    'Supplier',
    'Mode',
    'UTR / Ref',
    'AD Bank',
    'Currency',
    'Amount',
    'FX Rate',
    'INR Equivalent',
    'Notes',
  ];
  if (hasForex) {
    headers.push('BOE Booked INR', 'Realized FX Gain/Loss');
  }
  const hr = ws.getRow(4);
  headers.forEach((h, i) => {
    const c = hr.getCell(i + 1);
    c.value = h;
    c.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: HEADER_FILL } };
    c.font = { name: 'Calibri', size: 10, bold: true, color: { argb: WHITE } };
    c.alignment = { horizontal: (i >= 9 && i <= 11) || i >= 13 ? 'right' : 'left', vertical: 'middle' };
    c.border = THIN_BORDER;
  });

  const currSummary = new Map<string, { count: number; total: number; inr: number }>();

  payments.forEach((p, idx) => {
    const row = ws.getRow(5 + idx);
    const hasInr = p.inrEquivalent != null;
    const vals: Array<string | number> = [
      p.voucherNumber,
      p.paymentDate,
      p.status,
      p.paymentType.replace(/_/g, ' '),
      p.supplierName || '',
      p.paymentMode.replace(/_/g, ' '),
      p.referenceNumber || '—',
      p.bankName || '—',
      p.currency,
      p.totalAmount,
      p.currency === 'INR' ? 1 : p.exchangeRate !== 1 ? p.exchangeRate : '—',
      hasInr ? Number(p.inrEquivalent) : '—',
      p.notes || '',
    ];
    if (hasForex) {
      const fx = forexByPaymentId?.[p.id];
      vals.push(
        fx && fx.bookedInr > 0 ? fx.bookedInr : '—',
        fx && fx.bookedInr > 0 ? fx.realizedForexDiff : '—',
      );
    }
    vals.forEach((v, ci) => {
      const c = row.getCell(ci + 1);
      c.value = v;
      c.font = { name: 'Calibri', size: 9.5 };
      c.border = THIN_BORDER;
      if (ci === 9) {
        c.numFmt = currencyNumFmt(p.currency);
        c.alignment = { horizontal: 'right' };
      } else if (ci === 10) {
        if (typeof v === 'number') c.numFmt = '0.0000';
        c.alignment = { horizontal: 'right' };
      } else if (ci === 11 || ci === 13 || ci === 14) {
        if (typeof v === 'number') c.numFmt = '₹#,##0.00';
        c.alignment = { horizontal: 'right' };
      }
    });

    if (p.status !== 'CANCELLED') {
      const cur = (p.currency || 'USD').toUpperCase();
      const prev = currSummary.get(cur) || { count: 0, total: 0, inr: 0 };
      prev.count += 1;
      prev.total = Math.round((prev.total + (p.totalAmount || 0)) * 100) / 100;
      if (hasInr) {
        prev.inr = Math.round((prev.inr + Number(p.inrEquivalent)) * 100) / 100;
      }
      currSummary.set(cur, prev);
    }
  });

  let sumRowIdx = 6 + payments.length;
  ws.getCell(`I${sumRowIdx}`).value = 'ACTIVE CURRENCY SUMMARY';
  ws.getCell(`I${sumRowIdx}`).font = { name: 'Calibri', size: 10, bold: true };
  sumRowIdx++;

  Array.from(currSummary.entries()).forEach(([cur, agg]) => {
    const r = ws.getRow(sumRowIdx++);
    r.getCell(9).value = cur;
    r.getCell(10).value = agg.total;
    r.getCell(10).numFmt = currencyNumFmt(cur);
    r.getCell(10).alignment = { horizontal: 'right' };
    r.getCell(11).value = `${agg.count} voucher(s)`;
    r.getCell(12).value = agg.inr;
    r.getCell(12).numFmt = '₹#,##0.00';
    r.getCell(12).alignment = { horizontal: 'right' };
    for (let c = 9; c <= 12; c++) {
      r.getCell(c).font = { name: 'Calibri', size: 10, bold: true };
      r.getCell(c).fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: SUBHEADER_FILL } };
      r.getCell(c).border = THIN_BORDER;
    }
  });

  return wb;
}

export async function exportPaymentRegisterExcel(
  payments: Payment[],
  filterLabel = 'All Vouchers',
  forexByPaymentId?: Record<string, RegisterForexEntry>,
): Promise<void> {
  const wb = await buildPaymentRegisterWorkbook(payments, filterLabel, forexByPaymentId);
  const buffer = await wb.xlsx.writeBuffer();
  triggerDownload(
    new Blob([buffer], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }),
    `Payment-Register-${new Date().toISOString().slice(0, 10)}.xlsx`,
  );
}
