import { describe, expect, it } from 'vitest';
import {
  buildApprovalBatchWorkbook,
  buildPaymentAnnexureWorkbook,
  buildPaymentRegisterWorkbook,
  formatCoveringLetterSummary,
} from '@/lib/payment-annexure-export';
import type { ApprovalBatchAnnexure, Payment, PaymentAnnexure } from '@/services/payment-po-service';

describe('payment-annexure-export ExcelJS builders', () => {
  const sampleSingle: PaymentAnnexure = {
    annexureNumber: 'ANNX-PAY/26-27/0001',
    paymentVoucherNumber: 'PAY/26-27/0001',
    status: 'DRAFT',
    generatedDate: '2026-12-28',
    paymentDate: '2026-12-28',
    paymentMode: 'TT',
    bankChargesAmount: 0,
    remitterCompany: 'INZI Controls - ICI',
    remitterAddress: 'Sriperumbudur, Tamil Nadu, India',
    remitterIec: 'IEC1234567',
    remitterGstin: '33AAACI1234A1Z5',
    remitterPan: 'AAACI1234A',
    remitterBank: 'Shinhan Bank',
    remitterAccount: 'SHIN-001',
    remitterIfsc: 'SHBK0000001',
    remitterSwift: 'SHBKINBB',
    remitterBranch: 'Chennai',
    referenceNumber: '',
    supplierId: 'sup-1',
    supplierName: 'Korea Wecosta',
    supplierAddress: 'Seoul',
    supplierCountry: 'South Korea',
    beneficiaryName: 'Korea Wecosta Co., Ltd.',
    beneficiaryBank: 'KEB Hana Bank',
    beneficiaryAccount: '123-456-789',
    beneficiarySwift: 'KOEXKRSE',
    beneficiaryIban: '',
    currency: 'KRW',
    exchangeRate: 0.062,
    inrEquivalent: 62000,
    items: [
      {
        slNo: 1,
        documentType: 'Commercial Invoice',
        documentNumber: 'KWC-260904-001',
        documentDate: '2026-09-04',
        blAwbNumber: 'BL-1122',
        boeNumber: 'BE-9901',
        grossAmount: 1000000,
        advanceAdjusted: 0,
        deductions: 0,
        netAmount: 1000000,
        paymentTermMilestone: 'Net 30 Days',
        remarks: 'Batch payment',
      },
    ],
    totalGrossAmount: 1000000,
    totalAdvanceAdjusted: 0,
    totalDeductions: 0,
    totalNetAmount: 1000000,
    netAmountInWords: 'KRW One Million Only',
    notes: '',
    preparedBy: 'admin',
    checkedBy: 'Finance Manager',
    approvedBy: 'Authorized Signatory',
  };

  it('builds single-voucher workbook with DRAFT banner, real Doc Date, SUM formulas, and KRW format', async () => {
    const wb = await buildPaymentAnnexureWorkbook(sampleSingle, {
      includeInr: true,
      approvedBy: 'CFO Jane',
    });
    const ws = wb.getWorksheet('Payment Annexure');
    expect(ws).toBeDefined();
    expect(String(ws!.getCell('A1').value)).toContain('INZI Controls - ICI');
    expect(String(ws!.getCell('A2').value)).toContain('IEC: IEC1234567');
    expect(String(ws!.getCell('A3').value)).toContain('DRAFT — FOR APPROVAL ONLY');

    // Row 13 is first data row -> DocumentDate = 2026-09-04, BL = BL-1122, BOE = BE-9901
    expect(ws!.getCell('D13').value).toBe('2026-09-04');
    expect(ws!.getCell('E13').value).toBe('BL-1122');
    expect(ws!.getCell('F13').value).toBe('BE-9901');
    expect(ws!.getCell('J13').numFmt).toBe('#,##0');

    // Row 14 is GRAND TOTAL with live SUM formulas
    expect(ws!.getCell('C14').value).toBe('GRAND TOTAL');
    expect((ws!.getCell('J14').value as { formula: string }).formula).toBe('SUM(J13:J13)');
    expect((ws!.getCell('K14').value as { formula: string }).formula).toBe('SUM(K13:K13)');

    // Custom signatory override
    expect(ws!.getCell('L19').value).toBe('Approved By: CFO Jane');
  });

  it('builds multi-supplier Approval Batch workbook with Consolidated & Supplier Summary sheets', async () => {
    const batch: ApprovalBatchAnnexure = {
      batchId: 'b-1',
      batchNumber: 'MAB/26-27/0001',
      batchMonth: 'November-2026',
      title: 'Monthly Import Payment Approval - November-2026',
      status: 'DRAFT',
      generatedDate: '2026-12-28',
      remitterCompany: 'INZI Controls - ICI',
      rows: [
        {
          slNo: 1,
          voucherNumber: 'PAY/26-27/0001',
          voucherStatus: 'DRAFT',
          supplierName: 'Korea Wecosta',
          description: 'Acoustic Assy',
          invoiceNumber: 'KWC-1',
          invoiceDate: '2026-11-01',
          blAwbNumber: 'BL-1',
          boeNumber: 'BE-1',
          currency: 'KRW',
          grossAmount: 500000,
          advanceAdjusted: 0,
          deductions: 0,
          netAmount: 500000,
          missingSwiftWarning: false,
        },
        {
          slNo: 2,
          voucherNumber: 'PAY/26-27/0002',
          voucherStatus: 'DRAFT',
          supplierName: 'Effbe France',
          description: 'Membranes',
          invoiceNumber: 'EF-1',
          invoiceDate: '2026-11-02',
          currency: 'EUR',
          grossAmount: 3000,
          advanceAdjusted: 0,
          deductions: 0,
          netAmount: 3000,
          missingSwiftWarning: true,
        },
      ],
      supplierSubtotals: [
        {
          voucherId: 'v1',
          voucherNumber: 'PAY/26-27/0001',
          voucherStatus: 'DRAFT',
          supplierId: 'sup-1',
          supplierName: 'Korea Wecosta',
          currency: 'KRW',
          invoiceCount: 1,
          totalGrossAmount: 500000,
          totalNetAmount: 500000,
          beneficiaryBank: 'KEB Hana',
          beneficiarySwift: 'KOEXKRSE',
          missingSwiftWarning: false,
        },
        {
          voucherId: 'v2',
          voucherNumber: 'PAY/26-27/0002',
          voucherStatus: 'DRAFT',
          supplierId: 'sup-2',
          supplierName: 'Effbe France',
          currency: 'EUR',
          invoiceCount: 1,
          totalGrossAmount: 3000,
          totalNetAmount: 3000,
          beneficiaryBank: '',
          beneficiarySwift: '',
          missingSwiftWarning: true,
        },
      ],
      currencyTotals: [
        { currency: 'KRW', count: 1, totalAmount: 500000, ratedInrEquivalent: 0, unratedCount: 1 },
        { currency: 'EUR', count: 1, totalAmount: 3000, ratedInrEquivalent: 0, unratedCount: 1 },
      ],
      preparedBy: 'admin',
      checkedBy: 'Finance Manager',
      approvedBy: 'Authorized Signatory',
    };

    const wb = await buildApprovalBatchWorkbook(batch);
    const ws1 = wb.getWorksheet('Approval Annexure');
    const ws2 = wb.getWorksheet('Supplier Summary');
    expect(ws1).toBeDefined();
    expect(ws2).toBeDefined();
    expect(ws1!.getCell('L6').numFmt).toBe('#,##0');
    expect(ws1!.getCell('L7').numFmt).toBe('#,##0.00');
    expect(ws2!.getCell('I6').value).toBe('WARNING: Missing Beneficiary SWIFT');
  });

  it('builds Payment Register workbook with KRW/USD formats, unrated dash, and active-only currency summary', async () => {
    const rows: Payment[] = [
      {
        id: 'p1',
        voucherNumber: 'PAY/26-27/0001',
        paymentDate: '2026-11-10',
        supplierId: 's1',
        supplierName: 'Korea Wecosta',
        paymentType: 'SINGLE_INVOICE',
        paymentMode: 'TT',
        currency: 'KRW',
        exchangeRate: 1,
        inrEquivalent: undefined,
        totalAmount: 1000000,
        bankName: 'Shinhan Bank',
        bankAccountNo: 'SHIN-001',
        referenceNumber: '',
        bankChargesAmount: 0,
        beneficiaryName: 'Korea Wecosta',
        beneficiaryBank: '',
        beneficiaryAccount: '',
        beneficiarySwift: '',
        beneficiaryIban: '',
        status: 'DRAFT',
        createdAt: '',
        updatedAt: '',
      },
      {
        id: 'p2',
        voucherNumber: 'PAY/26-27/0002',
        paymentDate: '2026-11-12',
        supplierId: 's1',
        supplierName: 'Korea Wecosta',
        paymentType: 'SINGLE_INVOICE',
        paymentMode: 'TT',
        currency: 'USD',
        exchangeRate: 85,
        inrEquivalent: 85000,
        totalAmount: 1000,
        bankName: 'Citi Bank',
        bankAccountNo: 'CITI-001',
        referenceNumber: 'UTR-2',
        bankChargesAmount: 0,
        beneficiaryName: 'Korea Wecosta',
        beneficiaryBank: '',
        beneficiaryAccount: '',
        beneficiarySwift: '',
        beneficiaryIban: '',
        status: 'CANCELLED',
        createdAt: '',
        updatedAt: '',
      },
    ];

    const wb = await buildPaymentRegisterWorkbook(rows, 'Nov 2026');
    const ws = wb.getWorksheet('Payment Register');
    expect(ws).toBeDefined();
    expect(ws!.getCell('J5').numFmt).toBe('#,##0');
    expect(ws!.getCell('L5').value).toBe('—');
    // Row 9 is summary (1 header at row 4, 2 data rows 5-6, blank 7, summary header 8, first summary row 9)
    expect(ws!.getCell('I9').value).toBe('KRW');
    expect(ws!.getCell('I10').value).toBeNull();
    expect(ws!.getCell('N4').value).toBeNull();
  });

  it('appends BOE Booked INR and Realized FX Gain/Loss columns when forex map is supplied', async () => {
    const rows: Payment[] = [
      {
        id: 'p-fx',
        voucherNumber: 'PAY/26-27/0010',
        paymentDate: '2026-11-15',
        supplierId: 's1',
        supplierName: 'Korea Wecosta',
        paymentType: 'SINGLE_INVOICE',
        paymentMode: 'TT',
        currency: 'USD',
        exchangeRate: 83,
        inrEquivalent: 83000,
        totalAmount: 1000,
        bankName: 'Shinhan Bank',
        bankAccountNo: 'SHIN-001',
        referenceNumber: 'UTR-FX',
        bankChargesAmount: 0,
        beneficiaryName: 'Korea Wecosta',
        beneficiaryBank: '',
        beneficiaryAccount: '',
        beneficiarySwift: '',
        beneficiaryIban: '',
        status: 'PROCESSED',
        createdAt: '',
        updatedAt: '',
      },
    ];
    const wb = await buildPaymentRegisterWorkbook(rows, 'Nov 2026', {
      'p-fx': { bookedInr: 84000, realizedForexDiff: 1000, missingBoeRateCount: 0 },
    });
    const ws = wb.getWorksheet('Payment Register');
    expect(ws!.getCell('N4').value).toBe('BOE Booked INR');
    expect(ws!.getCell('O4').value).toBe('Realized FX Gain/Loss');
    expect(ws!.getCell('N5').value).toBe(84000);
    expect(ws!.getCell('O5').value).toBe(1000);
  });

  it('formats AD Bank Remittance Covering Sheet with AD Code, RBI Purpose Code, SWIFT, and zero Form A1', () => {
    const summary = formatCoveringLetterSummary(
      { ...sampleSingle, remitterAdCode: '6390001' },
      { rbiPurposeCode: 'S0102', bankChargesBearer: 'OUR' },
    );
    expect(summary.addressee).toContain('Shinhan Bank');
    expect(summary.addressee).toContain('AD Code: 6390001');
    expect(summary.rbiPurposeCode).toBe('S0102');
    expect(summary.chargesBearer).toBe('OUR');
    expect(summary.underlyingDocs).toContain('KWC-260904-001');
    const combined = `${summary.addressee} ${summary.subject} ${summary.declaration}`;
    expect(combined).not.toMatch(/Form\s*A1/i);
  });
});
