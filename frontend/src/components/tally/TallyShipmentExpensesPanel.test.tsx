import { fireEvent, render, screen, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { queueFixtures } from '@/pages/__fixtures__/tally-expense-fixtures';
import type { TallyExpenseQueueRow } from '@/services/tally-service';
import { TallyShipmentExpensesPanel } from './TallyShipmentExpensesPanel';

describe('TallyShipmentExpensesPanel', () => {
  beforeEach(() => {
    if (typeof Element !== 'undefined' && !Element.prototype.scrollIntoView) {
      Element.prototype.scrollIntoView = vi.fn();
    }
  });
  it('renders shipment picker quick-select buttons when no shipment is selected, and renders rows for SHP-102 and disabled checkbox for SHP-105', () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    const { rerender } = render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId=""
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByRole('combobox', { name: 'Select shipment' })).toBeInTheDocument();
    // Actionable shipments appear as one-click quick buttons (SHP-101, SHP-104, SHP-102)
    const shp102QuickBtn = screen.getByRole('button', { name: /DEVP\/INZI260730-01/i });
    fireEvent.click(shp102QuickBtn);
    expect(onSelectShipmentId).toHaveBeenCalledWith('SHP-102');

    // Rerender with SHP-102 selected -> EXP-CHA-1 and EXP-CHA-2 render
    rerender(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByText('KINVLCL262715765')).toBeInTheDocument();
    expect(screen.getByText('MAAGILI260900290')).toBeInTheDocument();
    expect(screen.getByText('CHA 377A · 1 of 2')).toBeInTheDocument();
    expect(screen.getByText('CHA 377A · 2 of 2')).toBeInTheDocument();

    // Rerender with SHP-105 selected -> EXP-FIN-5 renders with a disabled checkbox
    rerender(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-105"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByText('FIN-INV-005')).toBeInTheDocument();
    const finCheckbox = screen.getByRole('checkbox', { name: 'Select FIN-INV-005' });
    expect(finCheckbox).toBeDisabled();
    expect(finCheckbox).toHaveAttribute('title');
  });

  it('disables checkbox for needs-mapping row EXP-MAP-3 and excludes legacy row EXP-LEGACY-4 from Select All Ready while allowing individual tick', () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    const { rerender } = render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-103"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByText('UNMAP-003')).toBeInTheDocument();
    const mapCheckbox = screen.getByRole('checkbox', { name: 'Select UNMAP-003' });
    expect(mapCheckbox).toBeDisabled();
    expect(mapCheckbox.getAttribute('title')).toMatch(/Service provider ledger not mapped/i);

    rerender(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-104"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    const legacyCheckbox = screen.getByRole('checkbox', {
      name: 'Select LEGACY-INV-004',
    }) as HTMLInputElement;
    expect(legacyCheckbox).toBeEnabled();
    expect(legacyCheckbox.checked).toBe(false);

    // Select All Ready should NOT tick legacy row
    const selectAllReadyBtn = screen.getByRole('button', { name: /Select All Ready/i });
    fireEvent.click(selectAllReadyBtn);
    expect(legacyCheckbox.checked).toBe(false);

    // Legacy row can still be ticked individually
    fireEvent.click(legacyCheckbox);
    expect(legacyCheckbox.checked).toBe(true);
    expect(screen.getByText(/1 invoice\(s\) • 1 voucher\(s\)/i)).toBeInTheDocument();
  });

  it('shows group-order warning when ticking EXP-CHA-2 alone, adds EXP-CHA-1 via Add, and calls onOpenBatchPreview in CHA order', () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    const cha1Checkbox = screen.getByRole('checkbox', {
      name: 'Select KINVLCL262715765',
    }) as HTMLInputElement;
    const cha2Checkbox = screen.getByRole('checkbox', {
      name: 'Select MAAGILI260900290',
    }) as HTMLInputElement;

    fireEvent.click(cha2Checkbox);
    expect(cha2Checkbox.checked).toBe(true);
    expect(cha1Checkbox.checked).toBe(false);

    expect(
      screen.getByText(
        /Earlier invoice in CHA 377A \(1 of 2\) is not selected — push the group in order\./i,
      ),
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    expect(cha1Checkbox.checked).toBe(true);
    expect(
      screen.queryByText(/Earlier invoice in CHA 377A/i),
    ).not.toBeInTheDocument();

    expect(screen.getByText(/2 invoice\(s\) • 3 voucher\(s\)/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Preview & Push Selected' }));
    expect(onOpenBatchPreview).toHaveBeenCalledTimes(1);
    const [shipmentArg, itemsArg] = onOpenBatchPreview.mock.calls[0]!;
    expect(shipmentArg.shipmentId).toBe('SHP-102');
    expect(
      itemsArg.map((item: { row: TallyExpenseQueueRow; scope: string }) => ({
        id: item.row.expenseInvoiceId,
        scope: item.scope,
      })),
    ).toEqual([
      { id: 'EXP-CHA-1', scope: 'BILL_AND_CHA' },
      { id: 'EXP-CHA-2', scope: 'CHA_ONLY' },
    ]);
  });

  it('warns when an earlier CHA group member is selected as Bill Only and Add switches it back to Bill + CHA', async () => {
    render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={vi.fn()}
        onOpenSinglePreview={vi.fn()}
        onOpenBatchPreview={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Select All Ready/i }));
    expect(screen.queryByText(/Earlier invoice in CHA 377A/i)).not.toBeInTheDocument();

    const scopeSelect = screen.getByRole('combobox', {
      name: /Push scope for KINVLCL262715765/i,
    });
    fireEvent.keyDown(scopeSelect, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: 'Bill Only' }));

    expect(
      screen.getByText(
        /Earlier invoice in CHA 377A \(1 of 2\) is selected as Bill Only — its CHA entry will not be pushed first\./i,
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(/2 invoice\(s\) • 2 voucher\(s\)/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    expect(screen.queryByText(/Earlier invoice in CHA 377A/i)).not.toBeInTheDocument();
    expect(screen.getByText(/2 invoice\(s\) • 3 voucher\(s\)/i)).toBeInTheDocument();
  });

  it('warns about an earlier CHA group member in another shipment and offers to open that shipment', () => {
    const onSelectShipmentId = vi.fn();
    const rows: TallyExpenseQueueRow[] = queueFixtures.map((r) =>
      r.expenseInvoiceId === 'EXP-CHA-1'
        ? { ...r, shipmentId: 'SHP-201', shipmentInvoiceNo: 'OTHER/INV-01' }
        : r,
    );

    render(
      <TallyShipmentExpensesPanel
        rows={rows}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={vi.fn()}
        onOpenBatchPreview={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByRole('checkbox', { name: 'Select MAAGILI260900290' }));

    expect(
      screen.getByText(
        /Earlier invoice in CHA 377A \(1 of 2\) belongs to shipment OTHER\/INV-01 — push it from that shipment first\./i,
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Add' })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Open OTHER/INV-01' }));
    expect(onSelectShipmentId).toHaveBeenCalledWith('SHP-201');
  });

  it('updates voucher count from 3 to 2 when changing EXP-CHA-1 scope to Bill Only', async () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Select All Ready/i }));
    expect(screen.getByText(/2 invoice\(s\) • 3 voucher\(s\)/i)).toBeInTheDocument();

    const scopeSelect = screen.getByRole('combobox', {
      name: /Push scope for KINVLCL262715765/i,
    });
    fireEvent.keyDown(scopeSelect, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: 'Bill Only' }));

    expect(screen.getByText(/2 invoice\(s\) • 2 voucher\(s\)/i)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Preview & Push Selected' }));
    const [, itemsArg] = onOpenBatchPreview.mock.calls[0]!;
    expect(
      itemsArg.map((item: { row: TallyExpenseQueueRow; scope: string }) => ({
        id: item.row.expenseInvoiceId,
        scope: item.scope,
      })),
    ).toEqual([
      { id: 'EXP-CHA-1', scope: 'BILL_ONLY' },
      { id: 'EXP-CHA-2', scope: 'CHA_ONLY' },
    ]);
  });

  it('prunes unselectable rows when rows prop updates and clears selection when selectedShipmentId changes', () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    const { rerender } = render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Select All Ready/i }));
    expect(screen.getByText(/2 invoice\(s\) • 3 voucher\(s\)/i)).toBeInTheDocument();

    // Update EXP-CHA-1 to PUSHED / PUSHED -> should be pruned from selection
    const updatedRows = queueFixtures.map((r) =>
      r.expenseInvoiceId === 'EXP-CHA-1'
        ? { ...r, billStatus: 'PUSHED', chaStatus: 'PUSHED' }
        : r,
    );

    rerender(
      <TallyShipmentExpensesPanel
        rows={updatedRows}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByText(/1 invoice\(s\) • 1 voucher\(s\)/i)).toBeInTheDocument();
    expect(
      (screen.getByRole('checkbox', { name: 'Select KINVLCL262715765' }) as HTMLInputElement)
        .checked,
    ).toBe(false);
    expect(
      (screen.getByRole('checkbox', { name: 'Select MAAGILI260900290' }) as HTMLInputElement)
        .checked,
    ).toBe(true);

    // Changing selectedShipmentId clears selection
    rerender(
      <TallyShipmentExpensesPanel
        rows={updatedRows}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-101"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByText(/0 invoice\(s\) • 0 voucher\(s\)/i)).toBeInTheDocument();
    expect(
      (screen.getByRole('checkbox', { name: 'Select 2026-27/TI00671' }) as HTMLInputElement)
        .checked,
    ).toBe(false);
  });

  it('disables all checkboxes when canPush=false while keeping Single Preview enabled, and uses Preview & Export Selected in XML mode', () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={false}
        mode="XML"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByRole('checkbox', { name: 'Select all ready invoices' })).toBeDisabled();
    expect(screen.getByRole('checkbox', { name: 'Select KINVLCL262715765' })).toBeDisabled();
    expect(screen.getByRole('checkbox', { name: 'Select MAAGILI260900290' })).toBeDisabled();
    expect(screen.getByRole('button', { name: /Select All Ready/i })).toBeDisabled();

    const previewButtons = screen.getAllByRole('button', { name: /Single Preview/i });
    expect(previewButtons).toHaveLength(2);
    const firstPreviewBtn = previewButtons[0]!;
    expect(firstPreviewBtn).toBeEnabled();
    fireEvent.click(firstPreviewBtn);
    expect(onOpenSinglePreview).toHaveBeenCalledWith('EXP-CHA-1');

    const exportBtn = screen.getByRole('button', { name: 'Preview & Export Selected' });
    expect(exportBtn).toBeDisabled();
  });

  it('supports All Invoices / Pushable Only filter toggle and SearchableCombobox sublabel formatting', () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    const mixedRows: TallyExpenseQueueRow[] = [
      ...queueFixtures.filter((r) => r.shipmentId === 'SHP-102'),
      {
        ...queueFixtures.find((r) => r.expenseInvoiceId === 'EXP-FIN-5')!,
        expenseInvoiceId: 'EXP-SHP102-DONE',
        shipmentId: 'SHP-102',
        shipmentInvoiceNo: 'DEVP/INZI260730-01',
        invoiceNo: 'DONE-102-INV',
      },
      ...queueFixtures.filter((r) => r.shipmentId === 'SHP-103'),
    ];

    render(
      <TallyShipmentExpensesPanel
        rows={mixedRows}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    const allToggle = screen.getByRole('button', { name: 'All Invoices (3)' });
    const pushableToggle = screen.getByRole('button', { name: 'Pushable Only (2)' });
    expect(allToggle).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('DONE-102-INV')).toBeInTheDocument();

    fireEvent.click(pushableToggle);
    expect(pushableToggle).toHaveAttribute('aria-pressed', 'true');
    expect(screen.queryByText('DONE-102-INV')).not.toBeInTheDocument();
    expect(screen.getByText('KINVLCL262715765')).toBeInTheDocument();

    // Open SearchableCombobox and verify sublabel for BOE and No BOE
    fireEvent.click(screen.getByRole('combobox', { name: 'Select shipment' }));
    const listboxArea = screen.getByPlaceholderText(/Search shipment/i).closest('div')?.parentElement;
    expect(listboxArea).toBeTruthy();
    expect(
      within(listboxArea!).getByText(/BOE 5511223 · LCL · INZI KOREA · 2 ready \/ 1 done/i),
    ).toBeInTheDocument();
    expect(
      within(listboxArea!).getByText(/No BOE · Air · BS TECH · 0 ready \/ 0 done/i),
    ).toBeInTheDocument();
  });

  it('resets invalid scope overrides back to default when rows update', async () => {
    const onSelectShipmentId = vi.fn();
    const onOpenSinglePreview = vi.fn();
    const onOpenBatchPreview = vi.fn();

    const { rerender } = render(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Select All Ready/i }));
    const scopeSelect = screen.getByRole('combobox', {
      name: /Push scope for KINVLCL262715765/i,
    });
    fireEvent.keyDown(scopeSelect, { key: 'Enter' });
    fireEvent.click(await screen.findByRole('option', { name: 'Bill Only' }));
    expect(screen.getByText(/2 invoice\(s\) • 2 voucher\(s\)/i)).toBeInTheDocument();

    // Now EXP-CHA-1 has billStatus = PUSHED, chaStatus = '' -> only CHA_ONLY is available (override BILL_ONLY is invalid)
    const rowsWithBillPushed = queueFixtures.map((r) =>
      r.expenseInvoiceId === 'EXP-CHA-1' ? { ...r, billStatus: 'PUSHED', chaStatus: '' } : r,
    );
    rerender(
      <TallyShipmentExpensesPanel
        rows={rowsWithBillPushed}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: 'Preview & Push Selected' }));
    const [, itemsAfterBillPushed] = onOpenBatchPreview.mock.calls[0]!;
    expect(
      itemsAfterBillPushed.map((item: { row: TallyExpenseQueueRow; scope: string }) => ({
        id: item.row.expenseInvoiceId,
        scope: item.scope,
      })),
    ).toEqual([
      { id: 'EXP-CHA-1', scope: 'CHA_ONLY' },
      { id: 'EXP-CHA-2', scope: 'CHA_ONLY' },
    ]);

    // If EXP-CHA-1 later becomes open again for both, stale BILL_ONLY override was cleared -> default BILL_AND_CHA
    rerender(
      <TallyShipmentExpensesPanel
        rows={queueFixtures}
        canPush={true}
        mode="LIVE"
        selectedShipmentId="SHP-102"
        onSelectShipmentId={onSelectShipmentId}
        onOpenSinglePreview={onOpenSinglePreview}
        onOpenBatchPreview={onOpenBatchPreview}
      />,
    );

    expect(screen.getByText(/2 invoice\(s\) • 3 voucher\(s\)/i)).toBeInTheDocument();
  });
});
