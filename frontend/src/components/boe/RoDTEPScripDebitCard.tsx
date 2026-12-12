import * as React from 'react';
import { AlertTriangle, Info, Plus, RefreshCw, Ticket, Trash2 } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { SearchableCombobox, type ComboboxOption } from '@/components/ui/searchable-combobox';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import {
  applyRodtepMethodToLines,
  isScripSelectableForNewDebit,
  newRodtepEntryId,
  rodtepPartKey,
  summarizePartCoverage,
  summarizeScripUsage,
  totalRodtepDebit,
} from '@/lib/boe-rodtep';
import type {
  BOECalcParams,
  BOECalculationResult,
  BOERoDTEPDebitEntry,
} from '@/services/boe-service';
import { rodtepService } from '@/services/rodtep-service';
import type { RoDTEPScrip } from '@/types/rodtep';

const inr = (n: number) =>
  n.toLocaleString('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });

export interface RoDTEPScripDebitCardProps {
  params: BOECalcParams;
  result: BOECalculationResult | null;
  onChange: (next: BOECalcParams) => void;
}

/**
 * RoDTEP Electronic Scrip Debit Details: many-to-many scrip ↔ part debits mirroring ICEGATE
 * "F. LICENCE DETAILS" (CODE RD). Scrips come strictly from the RoDTEP Scrips master.
 */
export function RoDTEPScripDebitCard({ params, result, onChange }: RoDTEPScripDebitCardProps) {
  const [scrips, setScrips] = React.useState<RoDTEPScrip[]>([]);
  const [loadingScrips, setLoadingScrips] = React.useState(false);

  const loadScrips = React.useCallback(async () => {
    setLoadingScrips(true);
    try {
      setScrips(await rodtepService.listScrips('ALL', 'ALL', ''));
    } catch {
      setScrips([]);
    } finally {
      setLoadingScrips(false);
    }
  }, []);

  React.useEffect(() => {
    void loadScrips();
  }, [loadScrips]);

  const entries = React.useMemo(() => params.rodtepEntries ?? [], [params.rodtepEntries]);
  const lineItems = React.useMemo(() => params.lineItems ?? [], [params.lineItems]);
  const referencedScripIds = React.useMemo(() => new Set(entries.map((e) => e.scripId)), [entries]);

  const scripOptions: ComboboxOption[] = React.useMemo(
    () =>
      scrips
        .filter((s) => referencedScripIds.has(s.id) || isScripSelectableForNewDebit(s))
        .map((s) => ({
          value: s.id,
          label: `${s.scripNumber} · ${s.scripPortCode}`,
          sublabel: `Avail ₹${inr(s.netAvailableInr)} · ${s.status} · exp ${s.expiryDate}`,
          keywords: `${s.scripNumber} ${s.scripPortCode} ${s.status}`,
        })),
    [scrips, referencedScripIds],
  );

  const coverage = React.useMemo(
    () => summarizePartCoverage(lineItems, result?.items, entries),
    [lineItems, result?.items, entries],
  );
  const partOptions: ComboboxOption[] = React.useMemo(
    () =>
      coverage.map((c) => ({
        value: c.partKey,
        label: c.partNumber,
        sublabel: `${c.description || ''} (Gross BCD ₹${inr(c.grossBcd)})`,
        keywords: `${c.partNumber} ${c.description}`,
      })),
    [coverage],
  );
  const scripUsage = React.useMemo(
    () => summarizeScripUsage(entries, result?.rodtepScripChecks),
    [entries, result?.rodtepScripChecks],
  );
  const usageByScrip = React.useMemo(() => new Map(scripUsage.map((u) => [u.scripId, u])), [scripUsage]);
  const coverageByPart = React.useMemo(() => new Map(coverage.map((c) => [c.partKey, c])), [coverage]);

  const total = totalRodtepDebit(entries);
  const hasRodtepLines = lineItems.some((it) => it.calculationMethod === 'Rodtep');
  const errors = result?.rodtepValidationErrors ?? [];
  const warnings = result?.rodtepValidationWarnings ?? [];
  const blocking = Boolean(result?.hasBlockingRodtepOverrun);
  const legacyBalance = entries.length === 0 && (params.rodtepScripBalance || 0) > 0;

  const commit = (nextEntries: BOERoDTEPDebitEntry[]) => {
    onChange({
      ...params,
      rodtepEntries: nextEntries,
      rodtepScripBalance: nextEntries.length > 0 ? totalRodtepDebit(nextEntries) : params.rodtepScripBalance,
      lineItems: applyRodtepMethodToLines(lineItems, nextEntries),
    });
  };

  const updateEntry = (id: string, patch: Partial<BOERoDTEPDebitEntry>) => {
    commit(entries.map((e) => (e.id === id ? { ...e, ...patch } : e)));
  };

  const addRow = () => {
    const firstUncovered = coverage.find((c) => c.debited + 0.05 < c.grossBcd && lineItems.some(
      (it) => rodtepPartKey(it.partNumber) === c.partKey && it.calculationMethod === 'Rodtep',
    )) ?? coverage[0];
    commit([
      ...entries,
      {
        id: newRodtepEntryId(),
        scripId: '',
        scripNumber: '',
        itemId: firstUncovered?.itemId ?? '',
        partNumber: firstUncovered?.partNumber ?? '',
        debitAmountInr: 0,
      },
    ]);
  };

  const statusBadge = () => {
    if (blocking) return <Badge variant="destructive">Save blocked</Badge>;
    if (entries.length === 0) return null;
    if (!params.boeId) return <Badge variant="warning">Unlinked BOE (syncs on link)</Badge>;
    if (warnings.length > 0) return <Badge variant="warning">Check warnings</Badge>;
    return <Badge variant="success">Balanced</Badge>;
  };

  return (
    <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/5 p-3" data-testid="rodtep-scrip-card">
      <div className="flex flex-wrap items-center justify-between gap-2 pb-2">
        <div className="flex items-center gap-1.5 text-xs font-semibold text-emerald-500">
          <Ticket className="h-4 w-4" />
          RoDTEP Electronic Scrip Debit Details (F. LICENCE DETAILS · CODE RD)
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {entries.length > 0 && (
            <>
              <Badge variant="outline" className="border-emerald-500/50 text-emerald-500">
                Debited ₹{inr(total)}
              </Badge>
              <Badge variant="outline">{scripUsage.length} scrip{scripUsage.length === 1 ? '' : 's'}</Badge>
            </>
          )}
          {statusBadge()}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-7 px-2"
            title="Reload RoDTEP Scrips master"
            onClick={() => void loadScrips()}
            disabled={loadingScrips}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loadingScrips ? 'animate-spin' : ''}`} />
          </Button>
          <Button type="button" size="sm" variant="outline" className="h-7" onClick={addRow}>
            <Plus className="h-3.5 w-3.5" />
            Add Scrip Debit
          </Button>
        </div>
      </div>

      {legacyBalance && (
        <div className="mb-2 flex items-start gap-2 rounded border border-amber-500/30 bg-amber-500/5 p-2 text-[11px] text-amber-600">
          <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <div className="flex-1 space-y-1">
            <div>
              This calculation uses the legacy aggregate RoDTEP balance (₹{inr(params.rodtepScripBalance)}) apportioned
              across RoDTEP lines. Add scrip debit rows to record exact scrip-part debits and sync the RoDTEP ledger.
            </div>
            <div className="flex items-center gap-2">
              <Label htmlFor="rodtepScrip" className="text-[11px]">Legacy balance (INR)</Label>
              <Input
                id="rodtepScrip"
                type="number"
                step="1"
                className="h-7 w-40 text-xs"
                value={params.rodtepScripBalance || 0}
                onChange={(e) =>
                  onChange({ ...params, rodtepScripBalance: Number.parseFloat(e.target.value) || 0 })
                }
              />
            </div>
          </div>
        </div>
      )}

      {entries.length === 0 ? (
        <div className="text-[11px] text-muted-foreground">
          {hasRodtepLines
            ? 'Line items are marked RoDTEP. Add the scrip debits shown in the BOE "F. LICENCE DETAILS" (CODE RD) — select the scrip from the RoDTEP Scrips master and the part it debits.'
            : 'Transferable RoDTEP electronic duty-credit scrips debit Basic Customs Duty (BCD) on ICEGATE. SWS and IGST stay on Gross BCD and are paid in cash. Register new scrips in RoDTEP Scrips before using them here.'}
        </div>
      ) : (
        <div className="overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="min-w-[220px] text-[11px]">RoDTEP Scrip No.</TableHead>
                <TableHead className="min-w-[200px] text-[11px]">Part No.</TableHead>
                <TableHead className="text-right text-[11px]">Debit Value (INR)</TableHead>
                <TableHead className="text-right text-[11px]">Debited Duty (INR) *</TableHead>
                <TableHead className="text-[11px]">Status</TableHead>
                <TableHead className="w-8" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {entries.map((e) => {
                const usage = usageByScrip.get(e.scripId);
                const cov = coverageByPart.get(rodtepPartKey(e.partNumber));
                const partOverrun = cov ? cov.overrun || cov.debited > cov.grossBcd + 0.05 : false;
                return (
                  <TableRow key={e.id}>
                    <TableCell className="py-1">
                      <SearchableCombobox
                        value={e.scripId}
                        ariaLabel="RoDTEP scrip"
                        options={scripOptions}
                        placeholder={e.scripNumber || 'Select master scrip…'}
                        searchPlaceholder="Search scrip number…"
                        emptyText="No registered scrip — add it in RoDTEP Scrips first."
                        className="h-8 text-xs"
                        onValueChange={(scripId) => {
                          const s = scrips.find((x) => x.id === scripId);
                          updateEntry(e.id, {
                            scripId,
                            scripNumber: s?.scripNumber ?? '',
                            scripPortCode: s?.scripPortCode ?? '',
                          });
                        }}
                      />
                    </TableCell>
                    <TableCell className="py-1">
                      <SearchableCombobox
                        value={rodtepPartKey(e.partNumber)}
                        ariaLabel="Part number"
                        options={partOptions}
                        placeholder="Select part…"
                        className="h-8 text-xs"
                        onValueChange={(partKey) => {
                          const c = coverageByPart.get(partKey);
                          updateEntry(e.id, { partNumber: c?.partNumber ?? partKey, itemId: c?.itemId ?? '' });
                        }}
                      />
                    </TableCell>
                    <TableCell className="py-1">
                      <Input
                        type="number"
                        step="0.01"
                        min="0"
                        aria-label="Debit value"
                        className="h-8 w-28 text-right text-xs"
                        value={e.debitValueInr ?? ''}
                        onChange={(ev) =>
                          updateEntry(e.id, { debitValueInr: Number.parseFloat(ev.target.value) || 0 })
                        }
                      />
                    </TableCell>
                    <TableCell className="py-1">
                      <Input
                        type="number"
                        step="0.01"
                        min="0"
                        aria-label="Debited duty"
                        className="h-8 w-32 text-right text-xs"
                        value={e.debitAmountInr || ''}
                        onChange={(ev) =>
                          updateEntry(e.id, {
                            debitAmountInr: Math.max(0, Number.parseFloat(ev.target.value) || 0),
                          })
                        }
                      />
                    </TableCell>
                    <TableCell className="py-1 text-[11px]">
                      {!e.scripId ? (
                        <span className="text-destructive">Select a master scrip</span>
                      ) : usage?.blocking ? (
                        <span className="text-destructive">{usage.message}</span>
                      ) : partOverrun ? (
                        <span className="text-destructive">Exceeds part Gross BCD</span>
                      ) : usage?.available !== undefined ? (
                        <span className="text-muted-foreground">
                          Left ₹{inr(Math.max(0, usage.available - usage.debited))}
                        </span>
                      ) : null}
                    </TableCell>
                    <TableCell className="py-1">
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-7 w-7 p-0"
                        aria-label="Remove scrip debit"
                        onClick={() => commit(entries.filter((x) => x.id !== e.id))}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      )}

      {errors.length > 0 && (
        <div className="mt-2 rounded border border-destructive/40 bg-destructive/5 p-2 text-[11px] text-destructive" role="alert">
          <div className="flex items-center gap-1 font-semibold">
            <AlertTriangle className="h-3.5 w-3.5" />
            RoDTEP save blockers
          </div>
          <ul className="ml-5 list-disc">
            {errors.map((msg) => (
              <li key={msg}>{msg}</li>
            ))}
          </ul>
        </div>
      )}
      {warnings.length > 0 && (
        <ul className="mt-2 ml-5 list-disc text-[11px] text-amber-600">
          {warnings.map((msg) => (
            <li key={msg}>{msg}</li>
          ))}
        </ul>
      )}

      {entries.length > 0 && (
        <div className="mt-2 space-y-1.5 border-t border-border/30 pt-2">
          <div className="flex flex-wrap gap-1.5">
            {scripUsage.map((u) => (
              <Badge
                key={u.scripId}
                variant={u.blocking ? 'destructive' : 'outline'}
                className="font-mono text-[10px]"
              >
                Scrip {u.scripNumber}: ₹{inr(u.debited)}
                {u.available !== undefined ? ` / Avail ₹${inr(u.available)}` : ''}
              </Badge>
            ))}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {coverage
              .filter((c) => c.debited > 0)
              .map((c) => (
                <Badge
                  key={c.partKey}
                  variant={c.overrun ? 'destructive' : 'secondary'}
                  className="font-mono text-[10px]"
                >
                  Part {c.partNumber}: ₹{inr(c.debited)} / Gross BCD ₹{inr(c.grossBcd)}
                </Badge>
              ))}
          </div>
          {result && (
            <div className="text-[11px] text-muted-foreground">
              Cash BCD after scrip debits: ₹{(result.bcdCashTotal ?? 0).toLocaleString()} · SWS (₹
              {result.swsTotal.toLocaleString()}) and IGST (₹{result.igstTotal.toLocaleString()}) remain on Gross BCD
              and are paid in cash.
              {params.boeId
                ? ' Saving reserves the scrip balance; it is confirmed in the RoDTEP ledger once the BOE is Final Copy / OOC / challan paid.'
                : ' Link a BOE to reserve the scrip balance in the RoDTEP ledger.'}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
