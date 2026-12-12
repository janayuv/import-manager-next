import type {
  BOECalcLineResult,
  BOECalculationItemInput,
  BOERoDTEPDebitEntry,
  BOERoDTEPScripCheck,
  ParsedBOELicenceDebit,
} from '@/services/boe-service';
import type { RoDTEPScrip } from '@/types/rodtep';

/** Canonical part-number key used by the backend engine to match scrip debits to line items. */
export function rodtepPartKey(part: string | undefined | null): string {
  return (part ?? '').trim().toUpperCase();
}

export function newRodtepEntryId(): string {
  const rand = Math.random().toString(36).slice(2, 8).toUpperCase();
  return `RD-${Date.now().toString(36).toUpperCase()}-${rand}`;
}

export function roundPaise(n: number): number {
  return Math.round((Number.isFinite(n) ? n : 0) * 100) / 100;
}

export function totalRodtepDebit(entries: BOERoDTEPDebitEntry[] | undefined): number {
  return roundPaise((entries ?? []).reduce((sum, e) => sum + (e.debitAmountInr > 0 ? e.debitAmountInr : 0), 0));
}

/** Marks Standard lines whose part carries a scrip debit as Rodtep (CEPA keeps precedence). */
export function applyRodtepMethodToLines(
  lineItems: BOECalculationItemInput[],
  entries: BOERoDTEPDebitEntry[],
): BOECalculationItemInput[] {
  const debited = new Set(
    entries.filter((e) => e.debitAmountInr > 0).map((e) => rodtepPartKey(e.partNumber)),
  );
  return lineItems.map((it) => {
    const method = it.calculationMethod || 'Standard';
    if (debited.has(rodtepPartKey(it.partNumber)) && method === 'Standard') {
      return { ...it, calculationMethod: 'Rodtep' };
    }
    return it;
  });
}

export interface RodtepPartCoverage {
  partKey: string;
  partNumber: string;
  description: string;
  itemId: string;
  grossBcd: number;
  debited: number;
  overrun: boolean;
}

/** Per-part Gross BCD vs scrip debit coverage (container-split rows of one part are combined). */
export function summarizePartCoverage(
  lineItems: BOECalculationItemInput[],
  resultItems: BOECalcLineResult[] | undefined,
  entries: BOERoDTEPDebitEntry[],
): RodtepPartCoverage[] {
  const byPart = new Map<string, RodtepPartCoverage>();
  lineItems.forEach((it, idx) => {
    const key = rodtepPartKey(it.partNumber);
    if (!key) return;
    const res = resultItems?.[idx];
    const existing = byPart.get(key);
    if (existing) {
      existing.grossBcd = roundPaise(existing.grossBcd + (res?.grossBcd ?? 0));
      existing.overrun = existing.overrun || Boolean(res?.rodtepDebitDiscrepancy);
      return;
    }
    byPart.set(key, {
      partKey: key,
      partNumber: it.partNumber,
      description: it.description,
      itemId: it.itemId,
      grossBcd: roundPaise(res?.grossBcd ?? 0),
      debited: 0,
      overrun: Boolean(res?.rodtepDebitDiscrepancy),
    });
  });
  for (const e of entries) {
    const cov = byPart.get(rodtepPartKey(e.partNumber));
    if (cov && e.debitAmountInr > 0) cov.debited = roundPaise(cov.debited + e.debitAmountInr);
  }
  return [...byPart.values()];
}

export interface RodtepScripUsage {
  scripId: string;
  scripNumber: string;
  debited: number;
  available?: number;
  blocking: boolean;
  message?: string;
}

/** Per-scrip totals, enriched with the server's edit-safe balance checks when available. */
export function summarizeScripUsage(
  entries: BOERoDTEPDebitEntry[],
  checks: BOERoDTEPScripCheck[] | undefined,
): RodtepScripUsage[] {
  const byScrip = new Map<string, RodtepScripUsage>();
  for (const e of entries) {
    if (!e.scripId || !(e.debitAmountInr > 0)) continue;
    const u = byScrip.get(e.scripId) ?? {
      scripId: e.scripId,
      scripNumber: e.scripNumber,
      debited: 0,
      blocking: false,
    };
    u.debited = roundPaise(u.debited + e.debitAmountInr);
    byScrip.set(e.scripId, u);
  }
  for (const c of checks ?? []) {
    const u = byScrip.get(c.scripId);
    if (!u) continue;
    u.available = c.availableInr;
    u.blocking = c.blocking;
    u.message = c.message;
    u.scripNumber = c.scripNumber || u.scripNumber;
  }
  return [...byScrip.values()];
}

/** Scrips selectable for NEW rows: not suspended/deleted and with free balance. */
export function isScripSelectableForNewDebit(s: RoDTEPScrip): boolean {
  return (s.status === 'ACTIVE' || s.status === 'EXPIRED') && (s.netAvailableInr ?? 0) > 0;
}

export interface LicenceMappingInput {
  debits: ParsedBOELicenceDebit[];
  /** Invoice section of the BOE being applied; null applies all rows (single-invoice BOE). */
  invoiceSrNo: number | null;
  /** (invoiceSrNo,itemSrNo) of parsed BOE items matched to calculator line items. */
  itemMatches: Array<{ invoiceSrNo: number; itemSrNo: number; lineItem: BOECalculationItemInput }>;
  scrips: RoDTEPScrip[];
  /** Edit-safe available INR per scrip id from the server (adds back this BOE's own holds). */
  availableByScripId?: Map<string, number>;
}

export interface LicenceMappingRow {
  debit: ParsedBOELicenceDebit;
  scrip: RoDTEPScrip | null;
  lineItem: BOECalculationItemInput | null;
  status: 'ok' | 'not_in_master' | 'unmatched_item' | 'inactive' | 'insufficient';
  required: number;
}

export interface LicenceMappingResult {
  rows: LicenceMappingRow[];
  entries: BOERoDTEPDebitEntry[];
  missingScrips: string[];
  unmatchedItems: string[];
  scripCount: number;
  hasBlockingIssues: boolean;
}

/**
 * Maps ICEGATE F. LICENCE DETAILS rows (CODE RD) to calculator scrip-part entries, matching LIC NO
 * against the RoDTEP Scrips master and (INVSNO, ITMSNO) against matched calculator line items.
 */
export function mapLicenceDebitsToEntries(input: LicenceMappingInput): LicenceMappingResult {
  const scripByNumber = new Map(
    input.scrips.map((s) => [s.scripNumber.trim().toUpperCase(), s] as const),
  );
  const relevant = input.debits.filter((d) => {
    const code = (d.schemeCode || '').trim().toUpperCase();
    const isRodtep = code === '' || code === 'RD' || code === 'RODTEP';
    const sameInvoice = input.invoiceSrNo === null || d.invoiceSrNo === input.invoiceSrNo;
    return isRodtep && sameInvoice && d.debitDutyInr > 0;
  });

  const requiredByScrip = new Map<string, number>();
  for (const d of relevant) {
    const key = d.licNo.trim().toUpperCase();
    requiredByScrip.set(key, roundPaise((requiredByScrip.get(key) ?? 0) + d.debitDutyInr));
  }

  const rows: LicenceMappingRow[] = relevant.map((d) => {
    const key = d.licNo.trim().toUpperCase();
    const scrip = scripByNumber.get(key) ?? null;
    const match = input.itemMatches.find(
      (m) => m.itemSrNo === d.itemSrNo && (input.invoiceSrNo === null || m.invoiceSrNo === d.invoiceSrNo || m.invoiceSrNo === 0),
    );
    const required = requiredByScrip.get(key) ?? d.debitDutyInr;
    let status: LicenceMappingRow['status'] = 'ok';
    if (!scrip) status = 'not_in_master';
    else if (!match) status = 'unmatched_item';
    else if (scrip.status === 'SUSPENDED') status = 'inactive';
    else if ((input.availableByScripId?.get(scrip.id) ?? scrip.netAvailableInr ?? 0) + 0.001 < required) {
      status = 'insufficient';
    }
    return { debit: d, scrip, lineItem: match?.lineItem ?? null, status, required };
  });

  const entries: BOERoDTEPDebitEntry[] = rows
    .filter((r) => r.scrip && r.lineItem)
    .map((r) => ({
      id: newRodtepEntryId(),
      scripId: r.scrip!.id,
      scripNumber: r.scrip!.scripNumber,
      scripPortCode: r.debit.portCode || r.scrip!.scripPortCode,
      licDate: r.debit.licDate,
      itemId: r.lineItem!.itemId,
      partNumber: r.lineItem!.partNumber,
      debitValueInr: r.debit.debitValueInr,
      debitAmountInr: roundPaise(r.debit.debitDutyInr),
    }));

  const missingScrips = [...new Set(rows.filter((r) => r.status === 'not_in_master').map((r) => r.debit.licNo))];
  const unmatchedItems = [
    ...new Set(
      rows.filter((r) => r.status === 'unmatched_item').map((r) => `Inv ${r.debit.invoiceSrNo} / Item ${r.debit.itemSrNo}`),
    ),
  ];
  return {
    rows,
    entries,
    missingScrips,
    unmatchedItems,
    scripCount: new Set(relevant.map((d) => d.licNo.trim().toUpperCase())).size,
    hasBlockingIssues: rows.some((r) => r.status !== 'ok'),
  };
}
