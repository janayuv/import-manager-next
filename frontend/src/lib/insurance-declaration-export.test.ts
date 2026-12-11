import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  buildInsuranceIntimationEmailDraft,
  buildOpenCoverDeclarationWorkbook,
  exportOpenCoverDeclarationExcel,
  type OpenCoverDeclarationRow,
} from './insurance-declaration-export';
import type { OpenCoverConfig, ShipmentInsuranceDetail } from '@/services/insurance-service';

const EXPECTED_HEADERS = [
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
];

describe('insurance-declaration-export', () => {
  let createdBlob: Blob | null = null;
  let clickedFilename = '';

  beforeEach(() => {
    createdBlob = null;
    clickedFilename = '';

    window.URL.createObjectURL = vi.fn().mockImplementation((blob: Blob) => {
      createdBlob = blob;
      return 'blob:mock-url';
    });
    window.URL.revokeObjectURL = vi.fn();

    HTMLAnchorElement.prototype.click = vi.fn();

    const originalAppendChild = document.body.appendChild.bind(document.body);
    vi.spyOn(document.body, 'appendChild').mockImplementation((node) => {
      if (node instanceof HTMLAnchorElement) {
        clickedFilename = node.download;
      }
      return originalAppendChild(node);
    });
  });

  const sampleRow: OpenCoverDeclarationRow = {
    invoiceNumber: '0045/26-27',
    invoiceDate: '2026-12-10',
    descriptionOfGoods: 'CNC Spindle Bearings & Precision Valves',
    packaging: 'Wooden Crates (4 Boxes)',
    invoiceValueInr: 123456.78,
    finalSumInsuredInr: 135802.46,
    transitMode: 'SEA',
    locationFrom: 'Hamburg, Germany',
    locationTo: 'Chennai, India',
    portOfLoading: 'DEHAM',
    portOfDischarge: 'INMAA',
    blAwbLrGrNo: 'MAEU987654321',
    blAwbLrGrDate: '2026-12-11',
  };

  it('builds 15-column Open Cover declaration worksheet with exact sheet name, frozen header row, and formulas', async () => {
    const wb = await buildOpenCoverDeclarationWorkbook([sampleRow]);

    expect(wb.worksheets.map((ws) => ws.name)).toEqual(['Open Cover _ Declaration Format']);

    const ws = wb.getWorksheet('Open Cover _ Declaration Format')!;
    expect(ws).toBeDefined();
    expect(ws.views[0]).toMatchObject({ state: 'frozen', ySplit: 1 });

    const actualHeaders = EXPECTED_HEADERS.map((_, index) => ws.getRow(1).getCell(index + 1).value);
    expect(actualHeaders).toEqual(EXPECTED_HEADERS);

    // Row 2: data assertions
    expect(ws.getCell('A2').value).toBe(1);

    const invoiceNoCell = ws.getCell('B2');
    expect(invoiceNoCell.value).toBe('0045/26-27');
    expect(typeof invoiceNoCell.value).toBe('string');
    expect(invoiceNoCell.numFmt).toBe('@');

    const invoiceDateCell = ws.getCell('C2');
    expect(invoiceDateCell.value).toBe('2026-12-10');
    expect(invoiceDateCell.numFmt).toBe('@');

    const descCell = ws.getCell('D2');
    expect(descCell.value).toBe('CNC Spindle Bearings & Precision Valves');
    expect(descCell.numFmt).toBe('@');

    expect(ws.getCell('E2').value).toBe('Wooden Crates (4 Boxes)');

    const invValCell = ws.getCell('F2');
    expect(invValCell.value).toBe(123456.78);
    expect(invValCell.numFmt).toBe('#,##0.00');

    const plus10Cell = ws.getCell('G2');
    const expectedPlus10 = Math.round(123456.78 * 1.1 * 100) / 100;
    expect(plus10Cell.value).toEqual({
      formula: 'ROUND(F2*1.1,2)',
      result: expectedPlus10,
    });
    expect(plus10Cell.numFmt).toBe('#,##0.00');

    const finalSumCell = ws.getCell('H2');
    expect(finalSumCell.value).toBe(135802.46);
    expect(finalSumCell.numFmt).toBe('#,##0.00');

    expect(ws.getCell('I2').value).toBe('SEA');
    expect(ws.getCell('J2').value).toBe('Hamburg, Germany');
    expect(ws.getCell('K2').value).toBe('Chennai, India');
    expect(ws.getCell('L2').value).toBe('DEHAM');
    expect(ws.getCell('M2').value).toBe('INMAA');
    expect(ws.getCell('N2').value).toBe('MAEU987654321');
    expect(ws.getCell('O2').value).toBe('2026-12-11');
  });

  it('supports exporting multiple rows with sequential Sl No and per-row ROUND(F{row}*1.1,2) formulas', async () => {
    const secondRow: OpenCoverDeclarationRow = {
      ...sampleRow,
      invoiceNumber: '0046/26-27',
      invoiceValueInr: 50000,
      finalSumInsuredInr: undefined,
    };
    const wb = await buildOpenCoverDeclarationWorkbook([sampleRow, secondRow]);
    const ws = wb.getWorksheet('Open Cover _ Declaration Format')!;

    expect(ws.getCell('A2').value).toBe(1);
    expect(ws.getCell('A3').value).toBe(2);
    expect(ws.getCell('B3').value).toBe('0046/26-27');
    expect(ws.getCell('G3').value).toEqual({
      formula: 'ROUND(F3*1.1,2)',
      result: 55000,
    });
    expect(ws.getCell('H3').value).toBe(55000);
  });

  it('triggers .xlsx download with default and custom file names', async () => {
    await exportOpenCoverDeclarationExcel([sampleRow], 'Open_Cover_0045.xlsx');
    expect(createdBlob).not.toBeNull();
    expect(createdBlob?.type).toBe(
      'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    );
    expect(clickedFilename).toBe('Open_Cover_0045.xlsx');
  });

  it('builds intimation email draft with Open Cover Policy No., Invoice No., Final Sum Insured, and valid mailto URL', () => {
    const detail: ShipmentInsuranceDetail = {
      id: 'sii-1',
      shipmentId: 'shp-1',
      supplierName: 'Bosch GmbH',
      invoiceNumber: '0045/26-27',
      invoiceDate: '2026-12-10',
      incoterm: 'FOB',
      isBuyerScope: true,
      decision: 'APPLY',
      decisionReason: '',
      decidedBy: 'admin',
      decidedAt: '2026-12-11T08:00:00Z',
      descriptionOfGoods: 'CNC Spindle Bearings',
      packaging: 'Wooden Crates',
      invoiceCurrency: 'EUR',
      invoiceValueFc: 1350,
      cbicRateDate: '2026-12-11',
      cbicExchangeRate: 91.45,
      cbicNotificationNo: '98/2026-Cus',
      liveCbicRate: 91.45,
      liveCbicDate: '2026-12-11',
      liveCbicNotificationNo: '98/2026-Cus',
      cbicRateMissing: false,
      invoiceValueInr: 123457.5,
      invoiceValuePlus10Inr: 135803.25,
      finalSumInsuredInr: 135803.25,
      transitMode: 'SEA',
      locationFrom: 'Germany',
      locationTo: 'Chennai, India',
      portOfLoading: 'DEHAM',
      portOfDischarge: 'INMAA',
      blAwbLrGrNo: 'MAEU987654321',
      blAwbLrGrDate: '2026-12-11',
      emailSentAt: '',
      emailSentTo: '',
      emailSubject: '',
      policyNumber: '',
      policyDate: '',
      policyEnteredAt: '',
      policyEnteredBy: '',
      remarks: '',
      derivedStatus: 'APPLY_DRAFT',
      daysSinceEmailSent: 0,
      isOverdue: false,
      reminderDays: 7,
      isFrozen: false,
      createdAt: '',
      updatedAt: '',
    };

    const config: OpenCoverConfig = {
      openCoverPolicyNumber: 'OC-2026-889900',
      agentName: 'Ramesh Kumar',
      agentEmail: 'marine.desk@insurer.example',
      agentCc: 'ops@company.example',
      defaultLocationTo: 'Chennai, India',
      defaultPortOfDischarge: 'INMAA',
      defaultPackaging: 'Wooden Crates',
      policyReminderDays: 7,
    };

    const draft = buildInsuranceIntimationEmailDraft(detail, config);

    expect(draft.to).toBe('marine.desk@insurer.example');
    expect(draft.cc).toBe('ops@company.example');
    expect(draft.subject).toContain('0045/26-27');
    expect(draft.subject).toContain('OC-2026-889900');
    expect(draft.body).toContain('OC-2026-889900');
    expect(draft.body).toContain('0045/26-27');
    expect(draft.body).toContain('1,35,803.25');
    expect(draft.body).toContain('Ramesh Kumar');

    expect(draft.mailtoUrl.startsWith('mailto:marine.desk%40insurer.example?')).toBe(true);
    const parsedUrl = new URL(draft.mailtoUrl);
    expect(parsedUrl.protocol).toBe('mailto:');
    expect(parsedUrl.searchParams.get('cc')).toBe('ops@company.example');
    expect(parsedUrl.searchParams.get('subject')).toBe(draft.subject);
    expect(parsedUrl.searchParams.get('body')).toContain('0045/26-27');

    const longDraft = buildInsuranceIntimationEmailDraft(
      { ...detail, descriptionOfGoods: 'Precision Bearing Unit '.repeat(200) },
      config,
    );
    expect(longDraft.body).toContain('Precision Bearing Unit');
    expect(longDraft.mailtoUrl.length).toBeLessThanOrEqual(1800);
    expect(longDraft.mailtoUrl).toContain(encodeURIComponent('see attached declaration Excel'));
  });

  it('truncates long non-BMP (surrogate pair) email bodies without splitting UTF-16 pairs or throwing URIError', () => {
    const detail: ShipmentInsuranceDetail = {
      id: 'sii-emoji',
      shipmentId: 'shp-emoji',
      supplierName: 'Emoji Logistics',
      invoiceNumber: 'INV-EMOJI-1',
      invoiceDate: '2026-12-10',
      incoterm: 'FOB',
      isBuyerScope: true,
      decision: 'APPLY',
      decisionReason: '',
      decidedBy: 'admin',
      decidedAt: '2026-12-11T08:00:00Z',
      descriptionOfGoods: '📦'.repeat(900),
      packaging: 'Wooden Crates',
      invoiceCurrency: 'USD',
      invoiceValueFc: 1000,
      cbicRateDate: '2026-12-11',
      cbicExchangeRate: 85,
      cbicNotificationNo: '98/2026-Cus',
      liveCbicRate: 85,
      liveCbicDate: '2026-12-11',
      liveCbicNotificationNo: '98/2026-Cus',
      cbicRateMissing: false,
      invoiceValueInr: 85000,
      invoiceValuePlus10Inr: 93500,
      finalSumInsuredInr: 93500,
      transitMode: 'SEA',
      locationFrom: 'Germany',
      locationTo: 'Chennai, India',
      portOfLoading: 'DEHAM',
      portOfDischarge: 'INMAA',
      blAwbLrGrNo: 'MAEU123',
      blAwbLrGrDate: '2026-12-11',
      emailSentAt: '',
      emailSentTo: '',
      emailSubject: '',
      policyNumber: '',
      policyDate: '',
      policyEnteredAt: '',
      policyEnteredBy: '',
      remarks: '',
      derivedStatus: 'APPLY_DRAFT',
      daysSinceEmailSent: 0,
      isOverdue: false,
      reminderDays: 7,
      isFrozen: false,
      createdAt: '',
      updatedAt: '',
    };

    const config: OpenCoverConfig = {
      openCoverPolicyNumber: 'OC-2026-889900',
      agentName: 'Ramesh Kumar',
      agentEmail: 'marine.desk@insurer.example',
      agentCc: 'ops@company.example',
      defaultLocationTo: 'Chennai, India',
      defaultPortOfDischarge: 'INMAA',
      defaultPackaging: 'Wooden Crates',
      policyReminderDays: 7,
    };

    for (const prefix of ['', 'A', 'AB']) {
      const draft = buildInsuranceIntimationEmailDraft(
        { ...detail, descriptionOfGoods: `${prefix}${'📦'.repeat(900)}` },
        config,
      );
      expect(draft.mailtoUrl.length).toBeLessThanOrEqual(1800);
      expect(draft.mailtoUrl).toContain(encodeURIComponent('see attached declaration Excel'));
      const parsed = new URL(draft.mailtoUrl);
      expect(parsed.protocol).toBe('mailto:');
      expect(() => decodeURIComponent(draft.mailtoUrl)).not.toThrow();
    }
  });
});
