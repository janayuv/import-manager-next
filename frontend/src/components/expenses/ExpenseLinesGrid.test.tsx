import * as React from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ExpenseLinesGrid, makeEmptyDraftLine, type DraftLine } from '@/components/expenses/ExpenseLinesGrid';
import type { ExpenseType } from '@/services/expense-service';

const sampleTypes: ExpenseType[] = [
  {
    id: 'ET-1',
    name: 'Clearing & Forwarding LCL',
    defaultCgstRateBp: 900,
    defaultSgstRateBp: 900,
    defaultIgstRateBp: 0,
    defaultTdsRateBp: 200,
    isActive: true,
    createdAt: '',
  },
];

function GridHarness({ onSubmitForm }: { onSubmitForm?: () => void }) {
  const [lines, setLines] = React.useState<DraftLine[]>([
    makeEmptyDraftLine(sampleTypes[0], false, 'intra'),
  ]);

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        onSubmitForm?.();
      }}
    >
      <ExpenseLinesGrid
        lines={lines}
        types={sampleTypes}
        supplyType="intra"
        onChangeLines={setLines}
        onAddLine={() => setLines((prev) => [...prev, makeEmptyDraftLine(sampleTypes[0], false, 'intra')])}
        onDuplicateLine={() => {}}
      />
    </form>
  );
}

describe('ExpenseLinesGrid inline math & calculator popover', () => {
  it('evaluates inline math in Basic (INR) on Enter without submitting the form', () => {
    const onSubmit = vi.fn();
    render(<GridHarness onSubmitForm={onSubmit} />);

    const basicInput = screen.getByLabelText('Basic (INR)') as HTMLInputElement;
    fireEvent.change(basicInput, { target: { value: '150+1750+350+1500' } });
    fireEvent.keyDown(basicInput, { key: 'Enter' });

    expect(basicInput.value).toBe('3750');
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it('evaluates comma-grouped inline math in Basic (INR) on blur', () => {
    render(<GridHarness />);

    const basicInput = screen.getByLabelText('Basic (INR)') as HTMLInputElement;
    fireEvent.change(basicInput, { target: { value: '1,750+350' } });
    fireEvent.blur(basicInput);

    expect(basicInput.value).toBe('2100');
  });

  it('applies calculated total from the per-row calculator popover', () => {
    render(<GridHarness />);

    fireEvent.click(screen.getByRole('button', { name: /Split charge calculator line 1/i }));

    const exprInput = screen.getByLabelText('Calculator expression') as HTMLInputElement;
    fireEvent.change(exprInput, { target: { value: '150+1500' } });

    fireEvent.click(screen.getByRole('button', { name: /^Apply$/i }));

    const basicInput = screen.getByLabelText('Basic (INR)') as HTMLInputElement;
    expect(basicInput.value).toBe('1650');
    expect(screen.queryByLabelText('Calculator expression')).not.toBeInTheDocument();
  });

  it('applies calculated total and records breakdown in Remarks with Apply + Note', () => {
    render(<GridHarness />);

    fireEvent.click(screen.getByRole('button', { name: /Split charge calculator line 1/i }));

    const exprInput = screen.getByLabelText('Calculator expression') as HTMLInputElement;
    fireEvent.change(exprInput, { target: { value: '150+1500' } });

    fireEvent.click(screen.getByRole('button', { name: /Apply \+ Note/i }));

    const basicInput = screen.getByLabelText('Basic (INR)') as HTMLInputElement;
    const remarksInput = screen.getByPlaceholderText('Line remarks (Enter adds row)') as HTMLInputElement;
    expect(basicInput.value).toBe('1650');
    expect(remarksInput.value).toBe('150+1500');
  });
});
