import * as React from 'react';
import { Loader2, Receipt, Save } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import type { ComboboxOption } from '@/components/ui/searchable-combobox';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import {
  MasterSelectorField,
  findCachedVoucherType,
  normalizeName,
} from '@/components/tally/tally-mapping-helpers';
import type { TallyCachedMasters, TallySettingsInput } from '@/services/tally-service';

export interface TallyExpenseSettingsCardProps {
  settingsForm: TallySettingsInput;
  setSettingsForm: React.Dispatch<React.SetStateAction<TallySettingsInput>>;
  cachedMasters: TallyCachedMasters;
  ledgerOptions: ComboboxOption[];
  canEdit: boolean;
  savingSettings: boolean;
  onSaveSettings: () => void;
}

export function TallyExpenseSettingsCard({
  settingsForm,
  setSettingsForm,
  cachedMasters,
  ledgerOptions,
  canEdit,
  savingSettings,
  onSaveSettings,
}: TallyExpenseSettingsCardProps) {
  const journalVoucherTypes = React.useMemo(
    () =>
      cachedMasters.voucherTypes.filter((vt) => {
        const parent = normalizeName(vt.parentType);
        const name = normalizeName(vt.name);
        return parent === 'journal' || name === 'journal';
      }),
    [cachedMasters.voucherTypes],
  );

  const journalVoucherTypeOptions = React.useMemo<ComboboxOption[]>(
    () =>
      journalVoucherTypes.map((vt) => ({
        value: vt.name,
        label: vt.name,
        sublabel: `${vt.parentType || 'Journal'} • ${vt.numberingMethod || 'Automatic'} numbering`,
        keywords: `${vt.name} ${vt.parentType} ${vt.numberingMethod}`,
      })),
    [journalVoucherTypes],
  );

  const expenseVtMaster = React.useMemo(
    () => findCachedVoucherType(cachedMasters.voucherTypes, settingsForm.expenseVoucherType),
    [cachedMasters.voucherTypes, settingsForm.expenseVoucherType],
  );

  return (
    <Card data-testid="expense-voucher-settings-card">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Receipt className="h-4 w-4 text-primary" />
          Expense Voucher Settings
        </CardTitle>
        <CardDescription>
          Configure Tally Prime Journal voucher type, GST/TDS/Round-Off ledgers, default posting dates, line reference rules, narration template, and go-live cutoff for expense invoices.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="tally-expense-vtype">Expense Voucher Type</Label>
              {expenseVtMaster?.numberingMethod?.trim().toLowerCase() === 'manual' && (
                <Badge variant="warning">Manual Numbering</Badge>
              )}
            </div>
            <MasterSelectorField
              id="tally-expense-vtype"
              ariaLabel="Expense Voucher Type"
              value={settingsForm.expenseVoucherType}
              onChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseVoucherType: v }))
              }
              options={journalVoucherTypeOptions}
              placeholder="Expenses Journal"
              disabled={!canEdit}
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-tds-ledger">Expense TDS Ledger</Label>
            <MasterSelectorField
              id="tally-expense-tds-ledger"
              ariaLabel="Expense TDS Ledger"
              value={settingsForm.expenseTdsLedger}
              onChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseTdsLedger: v }))
              }
              options={ledgerOptions}
              placeholder="TDS - Contract"
              disabled={!canEdit}
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-cgst-ledger">Expense CGST Ledger</Label>
            <MasterSelectorField
              id="tally-expense-cgst-ledger"
              ariaLabel="Expense CGST Ledger"
              value={settingsForm.expenseCgstLedger}
              onChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseCgstLedger: v }))
              }
              options={ledgerOptions}
              placeholder="CGST Receivable"
              disabled={!canEdit}
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-sgst-ledger">Expense SGST Ledger</Label>
            <MasterSelectorField
              id="tally-expense-sgst-ledger"
              ariaLabel="Expense SGST Ledger"
              value={settingsForm.expenseSgstLedger}
              onChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseSgstLedger: v }))
              }
              options={ledgerOptions}
              placeholder="SGST Receivable"
              disabled={!canEdit}
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-igst-ledger">Expense IGST Ledger</Label>
            <MasterSelectorField
              id="tally-expense-igst-ledger"
              ariaLabel="Expense IGST Ledger"
              value={settingsForm.expenseIgstLedger}
              onChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseIgstLedger: v }))
              }
              options={ledgerOptions}
              placeholder="IGST Receivable"
              disabled={!canEdit}
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-roundoff-ledger">Expense Round-Off Ledger</Label>
            <MasterSelectorField
              id="tally-expense-roundoff-ledger"
              ariaLabel="Expense Round-Off Ledger"
              value={settingsForm.expenseRoundOffLedger}
              onChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseRoundOffLedger: v }))
              }
              options={ledgerOptions}
              placeholder="Round Off"
              disabled={!canEdit}
            />
          </div>
        </div>

        <div className="grid gap-4 md:grid-cols-3">
          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-default-vch-date">Expense Default Voucher Date</Label>
            <Select
              value={settingsForm.expenseDefaultVoucherDate}
              onValueChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseDefaultVoucherDate: v }))
              }
              disabled={!canEdit}
            >
              <SelectTrigger
                id="tally-expense-default-vch-date"
                aria-label="Expense Default Voucher Date"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="TODAY">Today (Booking Date)</SelectItem>
                <SelectItem value="VENDOR_INVOICE">Vendor Invoice Date</SelectItem>
                <SelectItem value="CHA_INVOICE">CHA Invoice Date</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-line-ref-source">Expense Line Ref Source</Label>
            <Select
              value={settingsForm.expenseLineRefSource}
              onValueChange={(v) =>
                setSettingsForm((prev) => ({ ...prev, expenseLineRefSource: v }))
              }
              disabled={!canEdit}
            >
              <SelectTrigger
                id="tally-expense-line-ref-source"
                aria-label="Expense Line Ref Source"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="AUTO">Auto (Air -&gt; Vendor, Others -&gt; Shipment)</SelectItem>
                <SelectItem value="SHIPMENT_INVOICE">Shipment Invoice</SelectItem>
                <SelectItem value="VENDOR_INVOICE">Vendor Invoice</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="tally-expense-go-live-date">Expense Go-Live Date (YYYY-MM-DD)</Label>
            <Input
              id="tally-expense-go-live-date"
              type="date"
              aria-label="Expense Go-Live Date"
              value={settingsForm.expenseGoLiveDate}
              onChange={(e) =>
                setSettingsForm((prev) => ({ ...prev, expenseGoLiveDate: e.target.value }))
              }
              disabled={!canEdit}
            />
            <p className="text-[11px] text-muted-foreground">
              Invoices dated earlier are treated as legacy and hidden by default in Expense Vouchers.
            </p>
          </div>
        </div>

        <div className="space-y-1.5">
          <Label htmlFor="tally-expense-narration-template">Expense Narration Template</Label>
          <Textarea
            id="tally-expense-narration-template"
            aria-label="Expense Narration Template"
            rows={2}
            value={settingsForm.expenseNarrationTemplate}
            onChange={(e) =>
              setSettingsForm((prev) => ({ ...prev, expenseNarrationTemplate: e.target.value }))
            }
            placeholder="{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]"
            disabled={!canEdit}
          />
          <p className="text-[11px] text-muted-foreground">
            Tokens:{' '}
            <span className="font-mono">
              {'{ExpenseLabel} {Supplier} {ShipInvRef} {BOERef} {BaseINR} {GrossINR} {TDSRate} {TDSINR}'}
            </span>
            . Bracketed <span className="font-mono">[...]</span> clauses are omitted when any token inside them is empty or 0.
          </p>
        </div>

        <div className="flex justify-end">
          <Button
            type="button"
            onClick={onSaveSettings}
            disabled={!canEdit || savingSettings}
            className="gap-1.5"
          >
            {savingSettings ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Save className="h-4 w-4" />
            )}
            Save Settings
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
