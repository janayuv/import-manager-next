import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { UploadBoeDialog } from '@/components/boe/UploadBoeDialog';
import { prepareDocumentForAI } from '@/lib/document-ai';
import { boeEntryService, type BOECalcParams } from '@/services/boe-service';
import { rodtepService } from '@/services/rodtep-service';

vi.mock('@/lib/document-ai', () => ({ prepareDocumentForAI: vi.fn() }));
vi.mock('@/services/rodtep-service', () => ({ rodtepService: { listScrips: vi.fn() } }));
vi.mock('@/services/boe-service', () => ({
  boeService: { upsertFromParsedBOE: vi.fn() },
  boeEntryService: { parseBOEDocument: vi.fn(), previewCalculation: vi.fn() },
}));

const params = {
  shipmentId: 'sh-1',
  boeId: '',
  invoiceNumber: 'KWC-261120-001',
  invoiceCurrency: 'USD',
  rodtepScripBalance: 0,
  lineItems: [
    { itemId: 'it-1', partNumber: '53130471', description: 'ACOUSTIC ASSY', calculationMethod: 'Standard', boeBcdRate: 10, boeSwsRate: 10, boeIgstRate: 18 },
    { itemId: 'it-2', partNumber: '40193750', description: 'HOSE AIR INTAKE', calculationMethod: 'Standard', boeBcdRate: 10, boeSwsRate: 10, boeIgstRate: 18 },
  ],
} as unknown as BOECalcParams;

const parsedItem = (itemSrNo: number, partNumber: string) => ({
  invoiceSrNo: 1, itemSrNo, cth: '87089900', description: partNumber, partNumber, quantity: 1, unit: 'PCS', unitPrice: 1,
  assessableValueInr: 0, bcdRate: 10, swsRate: 10, igstRate: 18, bcdAmountInr: 0, swsAmountInr: 0, igstAmountInr: 0,
  totalDutyInr: 0, notificationNo: '', notificationSrNo: '', calculationMethod: 'Rodtep',
});

const lic = (itemSrNo: number, licSrNo: number, licNo: string, debitDutyInr: number) => ({
  invoiceSrNo: 1, itemSrNo, licSrNo, licNo, licDate: '2025-11-12', schemeCode: 'RD', portCode: 'INMAA4',
  debitValueInr: debitDutyInr * 10, quantity: 0, unit: '', debitDutyInr,
});

describe('UploadBoeDialog — F. LICENCE DETAILS RoDTEP extraction', () => {
  beforeEach(() => {
    vi.mocked(prepareDocumentForAI).mockResolvedValue({ text: 'BOE', imageDataUrls: [], fileName: 'boe.pdf' } as never);
    vi.mocked(rodtepService.listScrips).mockResolvedValue([
      { id: 'S1', scripNumber: '2504034151', scripPortCode: 'INMAA4', status: 'ACTIVE', netAvailableInr: 50000 },
    ] as never);
    vi.mocked(boeEntryService.parseBOEDocument).mockResolvedValue({
      beNumber: '7012345', beDate: '2026-12-02', location: 'INMAA4', beType: 'H', beStatus: 'FIRST COPY', shipmentMode: '', oocDate: '',
      totalAssessableValue: 3150869.8, totalDuty: 0, interestInr: 0, penaltyInr: 0, fineInr: 0, totalAmountInr: 0,
      challanNumber: '', paymentDate: '', dutyPaid: 0, source: 'icegate_deterministic', exchangeRates: {},
      invoices: [{
        invoiceSrNo: 1, invoiceNumber: 'KWC-261120-001', invoiceDate: '2026-11-20', currency: 'USD', incoterm: 'CIF', exchangeRate: 88.5,
        invoiceValue: 50000, freightCostInr: 0, miscChargesInr: 0, insuranceRate: 0, actualInsuranceInr: 0, assessableValueInr: 3150869.8,
        tradeAgreement: '', certificateOfOriginNo: '', certificateOfOriginDate: '', items: [parsedItem(1, '53130471'), parsedItem(2, '40193750')],
      }],
      rodtepDebits: [lic(1, 1, '2504034151', 3389), lic(2, 1, '2504034151', 1.01), lic(2, 2, '9999999999', 500)],
    } as never);
  });

  it('previews extracted debits, flags unregistered scrips, and applies matched rows', async () => {
    const onApply = vi.fn().mockResolvedValue(undefined);
    render(<UploadBoeDialog open onOpenChange={vi.fn()} params={params} onApply={onApply} />);

    const fileInput = document.querySelector('input[type="file"]') as HTMLInputElement;
    fireEvent.change(fileInput, { target: { files: [new File(['%PDF'], 'boe.pdf', { type: 'application/pdf' })] } });

    expect(await screen.findByText(/3 debit rows across 2 scrips/i)).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByText(/Avail ₹50,000/).length).toBeGreaterThan(0));
    expect(screen.getByText('Not in RoDTEP Master')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Apply & Save Calculation/i })).toBeDisabled();

    // Uncheck registry sync to keep the test offline.
    fireEvent.click(screen.getByLabelText(/Create \/ Update & Link BOE Registry/i));
    fireEvent.click(screen.getByRole('button', { name: /Apply to Calculator/i }));

    await waitFor(() => expect(onApply).toHaveBeenCalled());
    const next = onApply.mock.calls[0]?.[0] as BOECalcParams;
    expect(next.rodtepEntries).toHaveLength(2);
    expect(next.rodtepEntries?.map((e) => [e.scripId, e.partNumber, e.debitAmountInr])).toEqual([
      ['S1', '53130471', 3389],
      ['S1', '40193750', 1.01],
    ]);
    expect(next.rodtepScripBalance).toBe(3390.01);
    expect(next.lineItems.map((l) => l.calculationMethod)).toEqual(['Rodtep', 'Rodtep']);
  });
});
