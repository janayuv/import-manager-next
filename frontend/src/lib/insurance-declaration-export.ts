import type ExcelJS from 'exceljs';
import { downloadBuffer } from '@/lib/download';
import type { OpenCoverConfig, ShipmentInsuranceDetail } from '@/services/insurance-service';

export interface OpenCoverDeclarationRow {
  slNo?: number;
  invoiceNumber: string;
  invoiceDate: string;
  descriptionOfGoods: string;
  packaging: string;
  invoiceValueInr: number;
  finalSumInsuredInr?: number;
  transitMode: string;
  locationFrom: string;
  locationTo: string;
  portOfLoading: string;
  portOfDischarge: string;
  blAwbLrGrNo: string;
  blAwbLrGrDate: string;
}

export interface InsuranceIntimationEmailDraft {
  to: string;
  cc: string;
  subject: string;
  body: string;
  mailtoUrl: string;
}

const SHEET_NAME = 'Open Cover _ Declaration Format';
const MAX_MAILTO_URL_LENGTH = 1800;

const HEADERS = [
  'Sl No',
  'Invoice No.',
  'Invoice Date',
  'Description of goods',
  'Packaging',
  'Invoice Value',
  'invoice Value+10%',
  'Final Sum Insured',
  'Transit Mode',
  'Location From',
  'Location To',
  'Port of Loading',
  'Port of Discharge',
  'Awb\\Bl\\LR\\GR No',
  'Awb\\Bl\\LR\\GR Date',
] as const;

const COLUMN_WIDTHS = [8, 18, 14, 34, 22, 16, 18, 18, 14, 22, 22, 18, 18, 20, 16];

const THIN_BORDER: Partial<ExcelJS.Borders> = {
  top: { style: 'thin', color: { argb: 'FFD9E1F2' } },
  bottom: { style: 'thin', color: { argb: 'FFD9E1F2' } },
  left: { style: 'thin', color: { argb: 'FFD9E1F2' } },
  right: { style: 'thin', color: { argb: 'FFD9E1F2' } },
};

function round2(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.round(value * 100) / 100;
}

function formatInrAmount(value: number): string {
  const safe = Number.isFinite(value) ? value : 0;
  return `INR ${safe.toLocaleString('en-IN', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

function sanitizeFilePart(value: string): string {
  return value.replace(/[^a-zA-Z0-9_-]+/g, '_').replace(/^_+|_+$/g, '');
}

function buildMailtoUrl(to: string, cc: string, subject: string, body: string): string {
  const buildWithBody = (textBody: string): string => {
    const queryParts: string[] = [];
    if (cc) {
      queryParts.push(`cc=${encodeURIComponent(cc)}`);
    }
    queryParts.push(`subject=${encodeURIComponent(subject)}`);
    queryParts.push(`body=${encodeURIComponent(textBody)}`);
    return `mailto:${encodeURIComponent(to)}?${queryParts.join('&')}`;
  };

  const fullUrl = buildWithBody(body);
  if (fullUrl.length <= MAX_MAILTO_URL_LENGTH) {
    return fullUrl;
  }

  const suffix = '\n... (see attached declaration Excel)';
  let low = 0;
  let high = body.length;
  let best = buildWithBody(suffix.trimStart());

  while (low <= high) {
    const rawMid = Math.floor((low + high) / 2);
    let mid = rawMid;
    if (mid > 0) {
      const prevCode = body.charCodeAt(mid - 1);
      if (prevCode >= 0xd800 && prevCode <= 0xdbff) {
        mid -= 1;
      }
    }
    const candidate = buildWithBody(`${body.slice(0, mid).trimEnd()}${suffix}`);
    if (candidate.length <= MAX_MAILTO_URL_LENGTH) {
      best = candidate;
      // Advance past rawMid so [low, high] always shrinks even if mid was decremented to avoid splitting a surrogate pair.
      low = rawMid + 1;
    } else {
      high = mid - 1;
    }
  }

  return best;
}

/**
 * Builds the 15-column Open Cover marine insurance declaration Excel workbook.
 */
export async function buildOpenCoverDeclarationWorkbook(
  rows: OpenCoverDeclarationRow[],
): Promise<ExcelJS.Workbook> {
  const { default: ExcelJSModule } = await import('exceljs');
  const wb = new ExcelJSModule.Workbook();
  wb.creator = 'Import Manager';
  wb.created = new Date();

  const ws = wb.addWorksheet(SHEET_NAME, {
    views: [{ state: 'frozen', ySplit: 1 }],
  });

  ws.columns = HEADERS.map((header, idx) => ({
    header,
    width: COLUMN_WIDTHS[idx],
  }));

  const headerRow = ws.getRow(1);
  headerRow.height = 28;
  HEADERS.forEach((header, idx) => {
    const cell = headerRow.getCell(idx + 1);
    cell.value = header;
    cell.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: 'FF0F6B78' } };
    cell.font = { name: 'Calibri', size: 11, bold: true, color: { argb: 'FFFFFFFF' } };
    cell.alignment = { vertical: 'middle', horizontal: 'center', wrapText: true };
    cell.border = THIN_BORDER;
  });

  rows.forEach((item, index) => {
    const rowNumber = index + 2;
    const row = ws.getRow(rowNumber);
    row.height = 22;

    const invoiceValue = round2(item.invoiceValueInr);
    const plus10 = round2(invoiceValue * 1.1);
    const finalSumInsured = round2(item.finalSumInsuredInr ?? plus10);

    const cellValues: Array<string | number | ExcelJS.CellFormulaValue> = [
      item.slNo ?? index + 1,
      String(item.invoiceNumber ?? ''),
      String(item.invoiceDate ?? ''),
      String(item.descriptionOfGoods ?? ''),
      String(item.packaging ?? ''),
      invoiceValue,
      { formula: `ROUND(F${rowNumber}*1.1,2)`, result: plus10 },
      finalSumInsured,
      String(item.transitMode ?? ''),
      String(item.locationFrom ?? ''),
      String(item.locationTo ?? ''),
      String(item.portOfLoading ?? ''),
      String(item.portOfDischarge ?? ''),
      String(item.blAwbLrGrNo ?? ''),
      String(item.blAwbLrGrDate ?? ''),
    ];

    cellValues.forEach((val, colIdx) => {
      const colNumber = colIdx + 1;
      const cell = row.getCell(colNumber);
      cell.value = val;
      cell.font = { name: 'Calibri', size: 10, color: { argb: 'FF222222' } };
      cell.border = THIN_BORDER;

      if (colNumber === 1) {
        cell.alignment = { vertical: 'middle', horizontal: 'center' };
      } else if (colNumber === 6 || colNumber === 7 || colNumber === 8) {
        cell.numFmt = '#,##0.00';
        cell.alignment = { vertical: 'middle', horizontal: 'right' };
      } else {
        cell.numFmt = '@';
        cell.alignment = { vertical: 'middle', horizontal: 'left' };
      }
    });
  });

  return wb;
}

/**
 * Generates and downloads the 15-column Open Cover declaration `.xlsx` file.
 */
export async function exportOpenCoverDeclarationExcel(
  rows: OpenCoverDeclarationRow[],
  fileName?: string,
): Promise<void> {
  const wb = await buildOpenCoverDeclarationWorkbook(rows);
  const buffer = await wb.xlsx.writeBuffer();

  let resolvedName = fileName?.trim();
  if (!resolvedName) {
    const firstRow = rows.length === 1 ? rows[0] : undefined;
    if (firstRow && firstRow.invoiceNumber.trim()) {
      const safeInv = sanitizeFilePart(firstRow.invoiceNumber);
      resolvedName = `Open_Cover_Declaration_${safeInv || 'Shipment'}.xlsx`;
    } else {
      resolvedName = 'Open_Cover_Declaration_Format.xlsx';
    }
  }

  downloadBuffer(resolvedName, buffer);
}

/**
 * Builds a concise intimation email draft and mailto URL for the configured Open Cover agent.
 */
export function buildInsuranceIntimationEmailDraft(
  detail: ShipmentInsuranceDetail,
  config: OpenCoverConfig,
): InsuranceIntimationEmailDraft {
  const to = (config.agentEmail || '').trim();
  const cc = (config.agentCc || '').trim();
  const policyNo = (config.openCoverPolicyNumber || '').trim();
  const invoiceNo = (detail.invoiceNumber || detail.shipmentId || '').trim();
  const agentGreeting = (config.agentName || '').trim() || 'Insurance Team';

  const subject = policyNo
    ? `Open Cover Insurance Intimation - Invoice ${invoiceNo} (Policy ${policyNo})`
    : `Open Cover Insurance Intimation - Invoice ${invoiceNo}`;

  const lines = [
    `Dear ${agentGreeting},`,
    '',
    'Please find below the shipment details for transit insurance intimation under our Marine Open Cover policy:',
    '',
    `Open Cover Policy No.: ${policyNo || 'N/A'}`,
    `Supplier: ${detail.supplierName || '-'}`,
    `Invoice No.: ${invoiceNo || '-'}`,
    `Invoice Date: ${detail.invoiceDate || '-'}`,
    `Description of Goods: ${detail.descriptionOfGoods || '-'}`,
    `Packaging: ${detail.packaging || '-'}`,
    `Transit Mode: ${detail.transitMode || '-'}`,
    `Location From / To: ${detail.locationFrom || '-'} -> ${detail.locationTo || '-'}`,
    `Port of Loading / Discharge: ${detail.portOfLoading || '-'} -> ${detail.portOfDischarge || '-'}`,
    `AWB / BL / LR / GR No.: ${detail.blAwbLrGrNo || '-'} (Date: ${detail.blAwbLrGrDate || '-'})`,
    `Invoice Value (INR): ${formatInrAmount(detail.invoiceValueInr)}`,
    `Final Sum Insured (INR): ${formatInrAmount(detail.finalSumInsuredInr)}`,
    '',
    'Kindly issue the individual insurance certificate/policy at the earliest. Please see the attached Open Cover Declaration Excel (.xlsx) for complete details.',
  ];

  const body = lines.join('\n');
  const mailtoUrl = buildMailtoUrl(to, cc, subject, body);

  return {
    to,
    cc,
    subject,
    body,
    mailtoUrl,
  };
}
