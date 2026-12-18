import { Info, Loader2, RotateCcw, ShieldCheck } from 'lucide-react';
import { formatWholeINR, type ExpenseEntryKind } from '@/components/tally/tally-expense-helpers';
import {
  allocOverrideKey,
  CHECK_STATUS_VARIANT,
  PURPOSE_BADGE_VARIANT,
  type EditableExpenseVoucherFields,
} from '@/components/tally/tally-expense-preview-utils';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { StatusBanner } from '@/components/ui/state-view';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Textarea } from '@/components/ui/textarea';
import type { TallySafetyReport, TallyVoucherPreview } from '@/services/tally-service';

export interface TallyExpenseVoucherEditorProps {
  kind: ExpenseEntryKind;
  preview: TallyVoucherPreview | null;
  errorText?: string;
  fieldEdits: EditableExpenseVoucherFields;
  safetyReport: TallySafetyReport | null;
  autoReasonText?: string;
  canPushPerm: boolean;
  isKindLocked: boolean;
  checkingSafety: boolean;
  hideSafetyCheckButton?: boolean;
  safetyPanelNote?: string;
  idPrefix?: string;
  refTypeLocked?: boolean;
  refTypeLockedNote?: string;
  fieldErrors?: Partial<Record<'voucherDate' | 'voucherNumber', string>>;
  onUpdateField: (
    kind: ExpenseEntryKind,
    field: 'voucherDate' | 'voucherNumber' | 'primaryRefNo' | 'narration',
    value: string,
  ) => void;
  onUpdateAllocationRefType: (
    kind: ExpenseEntryKind,
    ledger: string,
    refNo: string,
    originalRefType: string,
    nextRefType: string,
  ) => void;
  onResetToDefault: (kind: ExpenseEntryKind) => void;
  onRunSafetyCheck?: () => void;
}

export function TallyExpenseVoucherEditor({
  kind,
  preview,
  errorText = '',
  fieldEdits,
  safetyReport,
  autoReasonText = '',
  canPushPerm,
  isKindLocked,
  checkingSafety,
  hideSafetyCheckButton = false,
  safetyPanelNote,
  idPrefix = 'exp',
  refTypeLocked = false,
  refTypeLockedNote,
  fieldErrors,
  onUpdateField,
  onUpdateAllocationRefType,
  onResetToDefault,
  onRunSafetyCheck,
}: TallyExpenseVoucherEditorProps) {
  const kindLabel = kind === 'EXPENSE_BILL' ? 'Expense Bill' : 'CHA Reimbursement';

  if (errorText && !preview) {
    return (
      <StatusBanner
        variant="destructive"
        title={`Cannot build ${kindLabel} preview`}
        description={errorText}
      />
    );
  }

  if (!preview) {
    return (
      <StatusBanner
        variant="info"
        title="No preview available"
        description="Voucher preview could not be loaded for this expense invoice."
      />
    );
  }

  const methodLower = (preview.numberingMethod ?? '').trim().toLowerCase();
  const isManualOverride = methodLower.includes('automatic') && methodLower.includes('manual');
  const isStrictManual =
    methodLower === 'manual' ||
    (methodLower.includes('manual') && !methodLower.includes('automatic')) ||
    Boolean(
      safetyReport?.checks?.some(
        (c) => c.status === 'BLOCK' && c.message.toLowerCase().includes('manual numbering'),
      ),
    );
  const showVoucherNumberField = isStrictManual || isManualOverride;

  return (
    <div className="space-y-4">
      {isStrictManual && fieldEdits.voucherNumber.trim() === '' && (
        <StatusBanner
          variant="warning"
          title="Manual Voucher Number Required"
          description={`Voucher type "${preview.voucherType}" uses Manual numbering in Tally. Enter a Voucher Number below before exporting XML or pushing to Tally.`}
        />
      )}

      {(preview.warnings ?? []).length > 0 && (
        <StatusBanner
          variant="warning"
          title="Preview Warnings"
          description={(preview.warnings ?? []).join(' • ')}
        />
      )}

      {/* Editable Operator Fields */}
      <div className="space-y-3 rounded-md border border-border bg-card p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
              Editable Voucher Header &amp; Narration
            </span>
            <Badge variant="outline" className="text-[10px]">
              {preview.voucherType || 'Expenses Journal'}
            </Badge>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={isKindLocked}
              onClick={() => onResetToDefault(kind)}
              className="h-7 gap-1 px-2 text-xs"
            >
              <RotateCcw className="h-3.5 w-3.5" />
              Reset to Default
            </Button>
          </div>
        </div>

        <div
          className={`grid gap-3 sm:grid-cols-2 ${showVoucherNumberField ? 'lg:grid-cols-3' : 'lg:grid-cols-2'}`}
        >
          <div className="space-y-1">
            <Label htmlFor={`${idPrefix}-voucher-date-${kind}`} className="text-xs">
              Voucher Date
            </Label>
            <Input
              id={`${idPrefix}-voucher-date-${kind}`}
              type="date"
              value={fieldEdits.voucherDate}
              onChange={(e) => onUpdateField(kind, 'voucherDate', e.target.value)}
              disabled={!canPushPerm || isKindLocked}
              aria-invalid={Boolean(fieldErrors?.voucherDate)}
              className={fieldErrors?.voucherDate ? 'border-destructive' : undefined}
            />
            {fieldErrors?.voucherDate && (
              <p className="text-[11px] text-destructive">{fieldErrors.voucherDate}</p>
            )}
          </div>

          <div className="space-y-1">
            <Label htmlFor={`${idPrefix}-primary-ref-${kind}`} className="text-xs">
              Primary Ref No (Header Reference)
            </Label>
            <Input
              id={`${idPrefix}-primary-ref-${kind}`}
              value={fieldEdits.primaryRefNo}
              onChange={(e) => onUpdateField(kind, 'primaryRefNo', e.target.value)}
              disabled={!canPushPerm || isKindLocked}
            />
          </div>

          {showVoucherNumberField && (
            <div className="space-y-1">
              <div className="flex items-center justify-between gap-1">
                <Label htmlFor={`${idPrefix}-voucher-number-${kind}`} className="text-xs">
                  {isStrictManual ? 'Voucher Number *' : 'Voucher Number'}
                </Label>
                <Badge
                  variant={isStrictManual ? 'warning' : 'secondary'}
                  className="px-1.5 py-0 text-[10px]"
                >
                  {isStrictManual ? 'Manual' : 'Manual Override'}
                </Badge>
              </div>
              <Input
                id={`${idPrefix}-voucher-number-${kind}`}
                value={fieldEdits.voucherNumber}
                onChange={(e) => onUpdateField(kind, 'voucherNumber', e.target.value)}
                placeholder={isStrictManual ? 'e.g. EXP/26-27/001' : 'Auto-numbered if blank'}
                disabled={!canPushPerm || isKindLocked}
                aria-invalid={Boolean(fieldErrors?.voucherNumber)}
                className={fieldErrors?.voucherNumber ? 'border-destructive' : undefined}
              />
              {fieldErrors?.voucherNumber && (
                <p className="text-[11px] text-destructive">{fieldErrors.voucherNumber}</p>
              )}
            </div>
          )}
        </div>

        <div className="space-y-1">
          <Label htmlFor={`${idPrefix}-narration-${kind}`} className="text-xs">
            Narration
          </Label>
          <Textarea
            id={`${idPrefix}-narration-${kind}`}
            rows={2}
            value={fieldEdits.narration}
            onChange={(e) => onUpdateField(kind, 'narration', e.target.value)}
            disabled={!canPushPerm || isKindLocked}
            className="font-mono text-xs"
          />
        </div>
      </div>

      {/* AUTO Ref Resolution Hint */}
      {autoReasonText && (
        <div className="flex items-center gap-2 rounded-md border border-info-border bg-info-subtle px-3 py-2 text-xs">
          <Info className="h-3.5 w-3.5 shrink-0 text-info" />
          <span>
            <span className="font-semibold">AUTO Ref Resolution:</span> {autoReasonText}
          </span>
        </div>
      )}

      {refTypeLocked && refTypeLockedNote && (
        <div className="flex items-center gap-2 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
          <Info className="h-3.5 w-3.5 shrink-0" />
          <span>{refTypeLockedNote}</span>
        </div>
      )}

      {/* Excel-style Dr/Cr Preview Grid */}
      <div className="overflow-x-auto rounded-md border border-border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Ledger Name</TableHead>
              <TableHead>Ref No</TableHead>
              <TableHead>Ref Type</TableHead>
              <TableHead className="text-right">Debit (INR)</TableHead>
              <TableHead className="text-right">Credit (INR)</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {preview.lines.flatMap((line, idx) => {
              const allocs = line.isBillwiseOn ? (line.billAllocations ?? []) : [];
              const hasMultipleAllocs = allocs.length > 1;
              const singleAlloc = allocs.length === 1 ? allocs[0] : undefined;
              const lineAutoTooltip = line.isPartyLedger ? autoReasonText : '';

              if (hasMultipleAllocs) {
                const primaryRow = (
                  <TableRow
                    key={`${kind}-${idx}-${line.ledger}-primary`}
                    className="bg-muted/20 font-medium"
                  >
                    <TableCell className="text-xs">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span>
                          {line.ledger || <span className="text-destructive">(Unmapped)</span>}
                        </span>
                        {line.isPartyLedger && (
                          <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                            Party
                          </Badge>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="font-mono text-xs text-muted-foreground">
                      {allocs.length} bill allocations
                    </TableCell>
                    <TableCell
                      className="text-xs text-muted-foreground"
                      title={lineAutoTooltip || undefined}
                    >
                      {line.refType || '—'}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                      {line.drCr === 'Dr' ? formatWholeINR(line.amountInr) : '—'}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                      {line.drCr === 'Cr' ? formatWholeINR(line.amountInr) : '—'}
                    </TableCell>
                  </TableRow>
                );

                const subRows = allocs.map((alloc, aIdx) => {
                  const ovKey = allocOverrideKey(line.ledger, alloc.refNo);
                  const effectiveRefType =
                    fieldEdits.allocOverrides[ovKey]?.refType ?? alloc.refType;

                  return (
                    <TableRow
                      key={`${kind}-${idx}-${line.ledger}-alloc-${aIdx}`}
                      className="bg-background"
                    >
                      <TableCell className="pl-8 text-xs text-muted-foreground">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span>↳ Bill Allocation</span>
                          {alloc.purpose && (
                            <Badge
                              variant={PURPOSE_BADGE_VARIANT[alloc.purpose] ?? 'outline'}
                              className="px-1.5 py-0 text-[10px]"
                            >
                              {alloc.purpose}
                            </Badge>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="whitespace-nowrap font-mono text-xs">
                        {alloc.refNo}
                      </TableCell>
                      <TableCell title={lineAutoTooltip || undefined}>
                        <Select
                          value={effectiveRefType}
                          disabled={!canPushPerm || isKindLocked || refTypeLocked}
                          onValueChange={(nextVal) =>
                            onUpdateAllocationRefType(
                              kind,
                              line.ledger,
                              alloc.refNo,
                              alloc.refType,
                              nextVal,
                            )
                          }
                        >
                          <SelectTrigger
                            className="h-7 w-28 text-xs"
                            aria-label={`Ref Type for ${line.ledger} ${alloc.refNo}`}
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="New Ref">New Ref</SelectItem>
                            <SelectItem value="Agst Ref">Agst Ref</SelectItem>
                          </SelectContent>
                        </Select>
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                        {alloc.drCr === 'Dr' ? formatWholeINR(alloc.amountInr) : '—'}
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                        {alloc.drCr === 'Cr' ? formatWholeINR(alloc.amountInr) : '—'}
                      </TableCell>
                    </TableRow>
                  );
                });

                return [primaryRow, ...subRows];
              }

              const ovKey = singleAlloc ? allocOverrideKey(line.ledger, singleAlloc.refNo) : '';
              const effectiveSingleRefType = singleAlloc
                ? (fieldEdits.allocOverrides[ovKey]?.refType ?? singleAlloc.refType)
                : line.refType;

              return [
                <TableRow
                  key={`${kind}-${idx}-${line.ledger}`}
                  className={line.omittedInXml ? 'bg-muted/30 text-muted-foreground' : undefined}
                >
                  <TableCell className="text-xs font-medium">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span>
                        {line.ledger || <span className="text-destructive">(Unmapped)</span>}
                      </span>
                      {line.isPartyLedger && (
                        <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                          Party
                        </Badge>
                      )}
                      {!line.isBillwiseOn && (
                        <Badge
                          variant="outline"
                          className="px-1.5 py-0 text-[10px] text-muted-foreground"
                        >
                          Bill-wise Off
                        </Badge>
                      )}
                    </div>
                  </TableCell>
                  <TableCell className="whitespace-nowrap font-mono text-xs">
                    {singleAlloc?.refNo || line.refNo || '—'}
                  </TableCell>
                  <TableCell title={lineAutoTooltip || undefined}>
                    {singleAlloc && line.isBillwiseOn ? (
                      <Select
                        value={effectiveSingleRefType}
                        disabled={!canPushPerm || isKindLocked || refTypeLocked}
                        onValueChange={(nextVal) =>
                          onUpdateAllocationRefType(
                            kind,
                            line.ledger,
                            singleAlloc.refNo,
                            singleAlloc.refType,
                            nextVal,
                          )
                        }
                      >
                        <SelectTrigger
                          className="h-7 w-28 text-xs"
                          aria-label={`Ref Type for ${line.ledger} ${singleAlloc.refNo}`}
                        >
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="New Ref">New Ref</SelectItem>
                          <SelectItem value="Agst Ref">Agst Ref</SelectItem>
                        </SelectContent>
                      </Select>
                    ) : (
                      <span className="text-xs text-muted-foreground">{line.refType || '—'}</span>
                    )}
                  </TableCell>
                  <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                    {line.drCr === 'Dr' ? formatWholeINR(line.amountInr) : '—'}
                  </TableCell>
                  <TableCell className="whitespace-nowrap text-right font-mono text-xs font-semibold">
                    {line.drCr === 'Cr' ? formatWholeINR(line.amountInr) : '—'}
                  </TableCell>
                </TableRow>,
              ];
            })}

            {/* Totals Row */}
            <TableRow className="bg-muted/50 font-semibold">
              <TableCell colSpan={2} className="text-xs">
                Totals (Whole INR, Dr == Cr)
              </TableCell>
              <TableCell className="text-xs">
                {preview.totalDrInr === preview.totalCrInr && preview.totalDrInr > 0 ? (
                  <Badge variant="success">Balanced</Badge>
                ) : (
                  <Badge variant="destructive">Imbalanced</Badge>
                )}
              </TableCell>
              <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                {formatWholeINR(preview.totalDrInr)}
              </TableCell>
              <TableCell className="whitespace-nowrap text-right font-mono text-xs">
                {formatWholeINR(preview.totalCrInr)}
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </div>

      {/* 5-Check Pre-Flight Safety Panel */}
      <div className="space-y-2.5 rounded-md border border-border bg-muted/20 p-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h4 className="text-xs font-semibold">Pre-Flight Safety Check (5-Point Gate)</h4>
            <p className="text-[11px] text-muted-foreground">
              {safetyPanelNote ??
                'Checks 1–5 are advisory here; the server re-runs Checks 1–5 immediately before transmitting to Tally.'}
            </p>
          </div>
          {!hideSafetyCheckButton && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={!canPushPerm || checkingSafety || !onRunSafetyCheck}
              onClick={() => onRunSafetyCheck?.()}
              className="gap-1.5"
            >
              {checkingSafety ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <ShieldCheck className="h-3.5 w-3.5" />
              )}
              Run Safety Check
            </Button>
          )}
        </div>

        {safetyReport && (
          <div className="space-y-1.5 pt-1">
            {safetyReport.checks.map((chk) => (
              <div
                key={chk.id}
                className="flex items-start justify-between gap-3 rounded border border-border bg-card px-2.5 py-1.5 text-xs"
              >
                <div className="min-w-0">
                  <div className="font-medium">{chk.name}</div>
                  <div className="break-words text-[11px] text-muted-foreground">{chk.message}</div>
                </div>
                <Badge
                  variant={CHECK_STATUS_VARIANT[chk.status] ?? 'outline'}
                  className="shrink-0"
                >
                  {chk.status}
                </Badge>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
