import * as React from 'react';
import { Input } from '@/components/ui/input';
import { SearchableCombobox, type ComboboxOption } from '@/components/ui/searchable-combobox';
import type { TallyLedger, TallyVoucherType } from '@/services/tally-service';

export function isWaitingForCompanySwitchError(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err ?? '');
  return msg.toLowerCase().includes('waiting for company switch to finish');
}

export function normalizeName(v: string): string {
  return v.trim().toLowerCase();
}

function collapseAlnum(v: string): string {
  return v.toLowerCase().replace(/[^a-z0-9]+/g, '');
}

export function findCachedLedger(ledgers: TallyLedger[], name: string): TallyLedger | undefined {
  const target = normalizeName(name);
  if (!target) return undefined;
  return ledgers.find((l) => normalizeName(l.name) === target);
}

export function findCachedVoucherType(
  voucherTypes: TallyVoucherType[],
  name: string,
): TallyVoucherType | undefined {
  const target = normalizeName(name);
  if (!target) return undefined;
  return voucherTypes.find((vt) => normalizeName(vt.name) === target);
}

/**
 * Matches candidate names against cached Tally ledgers using exact match,
 * normalized substring containment, and alphanumeric-collapsed containment.
 */
export function suggestLedgerMatch(candidates: string[], ledgers: TallyLedger[]): string {
  if (ledgers.length === 0) return '';
  const cleanedCandidates = candidates.map((c) => normalizeName(c)).filter(Boolean);
  if (cleanedCandidates.length === 0) return '';

  // Pass 1: exact case-insensitive match
  for (const cand of cleanedCandidates) {
    const exact = ledgers.find((l) => normalizeName(l.name) === cand);
    if (exact) return exact.name;
  }

  // Pass 2: substring containment (either direction, >= 3 chars)
  for (const cand of cleanedCandidates) {
    if (cand.length < 3) continue;
    const partial = ledgers.find((l) => {
      const lname = normalizeName(l.name);
      return lname.includes(cand) || cand.includes(lname);
    });
    if (partial) return partial.name;
  }

  // Pass 3: punctuation/whitespace-collapsed containment (>= 4 chars)
  for (const cand of cleanedCandidates) {
    const collapsedCand = collapseAlnum(cand);
    if (collapsedCand.length < 4) continue;
    const fuzzy = ledgers.find((l) => {
      const collapsedLedger = collapseAlnum(l.name);
      return (
        collapsedLedger.length >= 4 &&
        (collapsedLedger.includes(collapsedCand) || collapsedCand.includes(collapsedLedger))
      );
    });
    if (fuzzy) return fuzzy.name;
  }

  return '';
}

export function toLedgerComboboxOptions(
  ledgers: TallyLedger[],
  priorityMatcher?: (ledger: TallyLedger) => boolean,
): ComboboxOption[] {
  const ordered = priorityMatcher
    ? [
        ...ledgers.filter(priorityMatcher),
        ...ledgers.filter((l) => !priorityMatcher(l)),
      ]
    : ledgers;

  return ordered.map((l) => ({
    value: l.name,
    label: l.name,
    sublabel: `${l.parentGroup || 'Uncategorized'} • ${l.isBillwiseOn ? 'Bill-wise On' : 'Bill-wise Off'}`,
    keywords: `${l.name} ${l.parentGroup}`,
  }));
}

export interface MasterSelectorFieldProps {
  id?: string;
  ariaLabel: string;
  value: string;
  onChange: (value: string) => void;
  options: ComboboxOption[];
  placeholder?: string;
  disabled?: boolean;
  allowClear?: boolean;
  clearLabel?: string;
}

export function MasterSelectorField({
  id,
  ariaLabel,
  value,
  onChange,
  options,
  placeholder = 'Select or enter name...',
  disabled,
  allowClear = false,
  clearLabel = '(Unmapped / Use Default)',
}: MasterSelectorFieldProps) {
  const effectiveOptions = React.useMemo(() => {
    const list: ComboboxOption[] = [];
    if (allowClear) {
      list.push({ value: '', label: clearLabel });
    }
    const hasCurrent =
      !value || options.some((o) => normalizeName(o.value) === normalizeName(value));
    if (value && !hasCurrent) {
      list.push({ value, label: value, sublabel: 'Configured (not in synced cache)' });
    }
    list.push(...options);
    return list;
  }, [allowClear, clearLabel, options, value]);

  if (options.length === 0) {
    return (
      <Input
        id={id}
        aria-label={ariaLabel}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        disabled={disabled}
      />
    );
  }

  return (
    <SearchableCombobox
      triggerId={id}
      ariaLabel={ariaLabel}
      value={value}
      onValueChange={onChange}
      options={effectiveOptions}
      placeholder={placeholder}
      searchPlaceholder={`Search ${ariaLabel.toLowerCase()}...`}
      disabled={disabled}
    />
  );
}
