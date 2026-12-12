import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { RoDTEPScripDebitCard } from '@/components/boe/RoDTEPScripDebitCard';
import type { BOECalcParams, BOECalculationResult } from '@/services/boe-service';
import { rodtepService } from '@/services/rodtep-service';

vi.mock('@/services/rodtep-service', () => ({
  rodtepService: { listScrips: vi.fn() },
}));

const baseParams = (): BOECalcParams =>
  ({
    shipmentId: 'sh-1',
    boeId: 'BOE-1',
    rodtepScripBalance: 0,
    lineItems: [
      {
        itemId: 'it-1',
        partNumber: '53130471',
        description: 'ACOUSTIC ASSY',
        calculationMethod: 'Rodtep',
      },
      {
        itemId: 'it-2',
        partNumber: '40193750',
        description: 'HOSE AIR INTAKE',
        calculationMethod: 'Standard',
      },
    ],
  }) as unknown as BOECalcParams;

const baseResult = (): BOECalculationResult =>
  ({
    items: [
      { grossBcd: 260842.5, rodtepDebitDiscrepancy: false },
      { grossBcd: 54244.5, rodtepDebitDiscrepancy: false },
    ],
    bcdCashTotal: 0,
    swsTotal: 31509,
    igstTotal: 623526,
  }) as unknown as BOECalculationResult;

describe('RoDTEPScripDebitCard', () => {
  beforeEach(() => {
    vi.mocked(rodtepService.listScrips).mockResolvedValue([
      { id: 'S1', scripNumber: '2504034151', scripPortCode: 'INMAA4', status: 'ACTIVE', netAvailableInr: 50000, expiryDate: '2027-11-11' },
    ] as never);
  });

  it('adds a scrip debit row for the RoDTEP part', async () => {
    const onChange = vi.fn();
    render(<RoDTEPScripDebitCard params={baseParams()} result={baseResult()} onChange={onChange} />);
    await waitFor(() => expect(rodtepService.listScrips).toHaveBeenCalledWith('ALL', 'ALL', ''));
    expect(screen.getByText(/Line items are marked RoDTEP/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Add Scrip Debit/i }));
    const next = onChange.mock.calls[0]?.[0] as BOECalcParams;
    expect(next.rodtepEntries).toHaveLength(1);
    expect(next.rodtepEntries?.[0]).toMatchObject({ partNumber: '53130471', itemId: 'it-1', scripId: '', debitAmountInr: 0 });
  });

  it('shows per-scrip and per-part summaries, blockers and recomputes on debit edit', async () => {
    const onChange = vi.fn();
    const params = {
      ...baseParams(),
      rodtepEntries: [
        { id: 'R1', scripId: 'S1', scripNumber: '2504034151', itemId: 'it-1', partNumber: '53130471', debitAmountInr: 3389 },
        { id: 'R2', scripId: 'S1', scripNumber: '2504034151', itemId: 'it-2', partNumber: '40193750', debitAmountInr: 60000 },
      ],
    } as BOECalcParams;
    const result = {
      ...baseResult(),
      hasBlockingRodtepOverrun: true,
      rodtepValidationErrors: ['Part 40193750: RoDTEP debited (₹60000.00) exceeds Gross BCD (₹54244.50)'],
      items: [
        { grossBcd: 260842.5, rodtepDebitDiscrepancy: false },
        { grossBcd: 54244.5, rodtepDebitDiscrepancy: true },
      ],
      rodtepScripChecks: [
        { scripId: 'S1', scripNumber: '2504034151', debitedInr: 63389, availableInr: 50000, heldByThisBoeInr: 0, blocking: true, message: 'Scrip 2504034151 debit (₹63389.00) exceeds available balance (₹50000.00)' },
      ],
    } as unknown as BOECalculationResult;
    render(<RoDTEPScripDebitCard params={params} result={result} onChange={onChange} />);

    expect(screen.getByText('Save blocked')).toBeInTheDocument();
    expect(screen.getByText(/RoDTEP save blockers/i)).toBeInTheDocument();
    expect(screen.getByText(/Scrip 2504034151: ₹63,389.00 \/ Avail ₹50,000.00/)).toBeInTheDocument();
    expect(screen.getByText(/Part 40193750: ₹60,000.00 \/ Gross BCD ₹54,244.50/)).toBeInTheDocument();

    const dutyInputs = screen.getAllByLabelText('Debited duty');
    fireEvent.change(dutyInputs[1]!, { target: { value: '54244.48' } });
    const next = onChange.mock.calls.at(-1)?.[0] as BOECalcParams;
    expect(next.rodtepEntries?.[1]?.debitAmountInr).toBe(54244.48);
    expect(next.rodtepScripBalance).toBe(57633.48);
    expect(next.lineItems?.[1]?.calculationMethod).toBe('Rodtep');
  });

  it('keeps the legacy aggregate balance editable with a notice', () => {
    render(
      <RoDTEPScripDebitCard
        params={{ ...baseParams(), rodtepScripBalance: 5000 } as BOECalcParams}
        result={baseResult()}
        onChange={vi.fn()}
      />,
    );
    expect(screen.getByText(/legacy aggregate RoDTEP balance/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/Legacy balance/i)).toHaveValue(5000);
  });
});
