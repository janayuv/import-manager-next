import * as React from 'react';
import { CornerDownRight, Loader2, Plus, Save, Search, Sparkles, Trash2 } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import {
  MasterSelectorField,
  normalizeName,
  toLedgerComboboxOptions,
} from '@/components/tally/tally-mapping-helpers';
import type { ExpenseType } from '@/services/expense-service';
import type { TallyCachedMasters, TallyExpenseTypeMapping } from '@/services/tally-service';

export const DEFAULT_EXPENSE_SHIPMENT_MODES = [
  'Air',
  'FCL',
  'LCL',
  'Sea',
  'DHL',
  'Road',
  'Courier',
];

export interface ExpenseTypeModeOverrideDraft {
  key: string;
  shipmentMode: string;
  tallyExpenseLedger: string;
  narrationLabel: string;
}

export interface ExpenseTypeDraftGroup {
  defaultLedger: string;
  defaultNarrationLabel: string;
  overrides: ExpenseTypeModeOverrideDraft[];
}

export interface ExpenseTypeRowView {
  expenseTypeId: string;
  name: string;
  isActive: boolean;
}

let overrideKeySeq = 0;
function nextOverrideKey(prefix = 'ov'): string {
  overrideKeySeq += 1;
  return `${prefix}-${overrideKeySeq}`;
}

export function buildExpenseTypeRows(
  expenseTypes: ExpenseType[],
  savedMappings: TallyExpenseTypeMapping[],
): ExpenseTypeRowView[] {
  const map = new Map<string, ExpenseTypeRowView>();
  for (const et of expenseTypes) {
    map.set(et.id, {
      expenseTypeId: et.id,
      name: et.name || et.id,
      isActive: et.isActive,
    });
  }
  for (const m of savedMappings) {
    if (!map.has(m.expenseTypeId)) {
      map.set(m.expenseTypeId, {
        expenseTypeId: m.expenseTypeId,
        name: m.expenseTypeName || m.expenseTypeId,
        isActive: true,
      });
    }
  }
  return Array.from(map.values()).sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }),
  );
}

export function buildAvailableExpenseModes(
  shipmentModeChoices: string[],
  extraModes: string[] = [],
): string[] {
  const map = new Map<string, string>();
  const addMode = (raw: string) => {
    const trimmed = raw.trim();
    if (!trimmed) return;
    const key = normalizeName(trimmed);
    if (!map.has(key)) {
      map.set(key, trimmed);
    }
  };
  for (const m of DEFAULT_EXPENSE_SHIPMENT_MODES) addMode(m);
  for (const m of shipmentModeChoices) addMode(m);
  for (const m of extraModes) addMode(m);
  return Array.from(map.values());
}

export function canonicalizeShipmentMode(
  rawMode: string,
  canonicalModes: string[],
): string {
  const trimmed = rawMode.trim();
  if (!trimmed) return '';
  const target = normalizeName(trimmed);
  const match = canonicalModes.find((m) => normalizeName(m) === target);
  return match ?? trimmed;
}

export function buildExpenseTypeDraft(
  rows: ExpenseTypeRowView[],
  savedMappings: TallyExpenseTypeMapping[],
  canonicalModes: string[] = DEFAULT_EXPENSE_SHIPMENT_MODES,
): Record<string, ExpenseTypeDraftGroup> {
  const next: Record<string, ExpenseTypeDraftGroup> = {};
  for (const r of rows) {
    next[r.expenseTypeId] = {
      defaultLedger: '',
      defaultNarrationLabel: '',
      overrides: [],
    };
  }
  for (const m of savedMappings) {
    const group = next[m.expenseTypeId] ?? {
      defaultLedger: '',
      defaultNarrationLabel: '',
      overrides: [],
    };
    const mode = canonicalizeShipmentMode(m.shipmentMode ?? '', canonicalModes);
    if (mode === '') {
      group.defaultLedger = m.tallyExpenseLedger || '';
      group.defaultNarrationLabel = m.narrationLabel || '';
    } else {
      group.overrides.push({
        key: m.id || nextOverrideKey('saved'),
        shipmentMode: mode,
        tallyExpenseLedger: m.tallyExpenseLedger || '',
        narrationLabel: m.narrationLabel || '',
      });
    }
    next[m.expenseTypeId] = group;
  }
  return next;
}

export interface TallyExpenseTypesTabProps {
  rows: ExpenseTypeRowView[];
  draft: Record<string, ExpenseTypeDraftGroup>;
  setDraft: React.Dispatch<React.SetStateAction<Record<string, ExpenseTypeDraftGroup>>>;
  cachedMasters: TallyCachedMasters;
  shipmentModeChoices: string[];
  canEdit: boolean;
  canSave?: boolean;
  saving: boolean;
  dirty: boolean;
  onAutoSuggest: () => void;
  onSave: () => void;
}

export function TallyExpenseTypesTab({
  rows,
  draft,
  setDraft,
  cachedMasters,
  shipmentModeChoices,
  canEdit,
  canSave = true,
  saving,
  dirty,
  onAutoSuggest,
  onSave,
}: TallyExpenseTypesTabProps) {
  const [search, setSearch] = React.useState('');

  const availableModes = React.useMemo(() => {
    const extraModes = Object.values(draft).flatMap((g) =>
      g.overrides.map((ov) => ov.shipmentMode),
    );
    return buildAvailableExpenseModes(shipmentModeChoices, extraModes);
  }, [draft, shipmentModeChoices]);

  const expenseLedgerOptions = React.useMemo(
    () =>
      toLedgerComboboxOptions(cachedMasters.ledgers, (l) => {
        const grp = normalizeName(l.parentGroup);
        return grp.includes('direct expense') || grp.includes('expense');
      }),
    [cachedMasters.ledgers],
  );

  const filteredRows = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter((row) => {
      const group = draft[row.expenseTypeId];
      const parts = [
        row.name,
        group?.defaultLedger ?? '',
        group?.defaultNarrationLabel ?? '',
        ...(group?.overrides ?? []).flatMap((ov) => [
          ov.shipmentMode,
          ov.tallyExpenseLedger,
          ov.narrationLabel,
        ]),
      ];
      return parts.join(' ').toLowerCase().includes(q);
    });
  }, [draft, rows, search]);

  const updateGroup = (
    expenseTypeId: string,
    updater: (prev: ExpenseTypeDraftGroup) => ExpenseTypeDraftGroup,
  ) => {
    setDraft((prev) => {
      const existing = prev[expenseTypeId] ?? {
        defaultLedger: '',
        defaultNarrationLabel: '',
        overrides: [],
      };
      return {
        ...prev,
        [expenseTypeId]: updater(existing),
      };
    });
  };

  const handleAddOverride = (expenseTypeId: string) => {
    updateGroup(expenseTypeId, (group) => {
      const usedModes = new Set(group.overrides.map((o) => normalizeName(o.shipmentMode)));
      const nextMode = availableModes.find((m) => !usedModes.has(normalizeName(m))) ?? '';
      if (!nextMode) return group;
      return {
        ...group,
        overrides: [
          ...group.overrides,
          {
            key: nextOverrideKey('new'),
            shipmentMode: nextMode,
            tallyExpenseLedger: '',
            narrationLabel: '',
          },
        ],
      };
    });
  };

  const handleRemoveOverride = (expenseTypeId: string, key: string) => {
    updateGroup(expenseTypeId, (group) => ({
      ...group,
      overrides: group.overrides.filter((o) => o.key !== key),
    }));
  };

  const handleUpdateOverride = (
    expenseTypeId: string,
    key: string,
    patch: Partial<ExpenseTypeModeOverrideDraft>,
  ) => {
    updateGroup(expenseTypeId, (group) => ({
      ...group,
      overrides: group.overrides.map((o) => (o.key === key ? { ...o, ...patch } : o)),
    }));
  };

  return (
    <Card>
      <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle>Expense Type &rarr; Tally Expense Ledger Mappings</CardTitle>
          <CardDescription>
            Configure default expense ledger and narration labels for each Expense Type, plus optional shipment-mode overrides (e.g., Air, LCL, FCL).
          </CardDescription>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {dirty && <Badge variant="warning">Unsaved mapping changes</Badge>}
          <Button
            type="button"
            variant="outline"
            onClick={onAutoSuggest}
            disabled={!canEdit || cachedMasters.ledgers.length === 0}
            className="gap-1.5"
          >
            <Sparkles className="h-4 w-4" />
            Auto-Suggest Matches
          </Button>
          <Button
            type="button"
            onClick={onSave}
            disabled={!canEdit || !canSave || saving}
            className="gap-1.5"
          >
            {saving ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <Save className="h-4 w-4" />
            )}
            Save Expense Type Mappings
          </Button>
        </div>
      </CardHeader>

      <CardContent className="space-y-4">
        <div className="relative max-w-sm">
          <Search className="pointer-events-none absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter expense types by name, mode, or ledger..."
            aria-label="Filter expense types"
            className="pl-8"
          />
        </div>

        <div className="rounded-md border border-border overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="min-w-[210px]">Expense Type</TableHead>
                <TableHead className="min-w-[160px]">Shipment Mode</TableHead>
                <TableHead className="min-w-[260px]">Tally Expense Ledger</TableHead>
                <TableHead className="min-w-[220px]">Narration Label</TableHead>
                <TableHead className="text-right min-w-[150px]">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filteredRows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="py-6 text-center text-xs text-muted-foreground">
                    {rows.length === 0
                      ? 'No expense types registered yet.'
                      : 'No expense types match your filter.'}
                  </TableCell>
                </TableRow>
              ) : (
                filteredRows.map((row) => {
                  const group = draft[row.expenseTypeId] ?? {
                    defaultLedger: '',
                    defaultNarrationLabel: '',
                    overrides: [],
                  };
                  const usedModeKeys = new Set(
                    group.overrides.map((o) => normalizeName(o.shipmentMode)),
                  );
                  const hasUnusedModes = availableModes.some(
                    (m) => !usedModeKeys.has(normalizeName(m)),
                  );

                  return (
                    <React.Fragment key={row.expenseTypeId}>
                      {/* Default (Any Mode) mapping row */}
                      <TableRow>
                        <TableCell className="align-top">
                          <div className="flex items-center gap-2">
                            <span className="font-medium text-sm">{row.name}</span>
                            {!row.isActive && <Badge variant="outline">Inactive</Badge>}
                          </div>
                        </TableCell>

                        <TableCell className="align-top">
                          <Badge variant="secondary">Default (Any Mode)</Badge>
                        </TableCell>

                        <TableCell className="align-top">
                          <MasterSelectorField
                            ariaLabel={`Tally expense ledger for ${row.name}`}
                            value={group.defaultLedger}
                            onChange={(val) =>
                              updateGroup(row.expenseTypeId, (prev) => ({
                                ...prev,
                                defaultLedger: val,
                              }))
                            }
                            options={expenseLedgerOptions}
                            placeholder="Select Tally Expense Ledger..."
                            disabled={!canEdit}
                            allowClear
                          />
                        </TableCell>

                        <TableCell className="align-top">
                          <Input
                            aria-label={`Narration label for ${row.name}`}
                            value={group.defaultNarrationLabel}
                            onChange={(e) =>
                              updateGroup(row.expenseTypeId, (prev) => ({
                                ...prev,
                                defaultNarrationLabel: e.target.value,
                              }))
                            }
                            placeholder={group.defaultLedger || 'Defaults to ledger name'}
                            disabled={!canEdit}
                          />
                        </TableCell>

                        <TableCell className="align-top text-right">
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            onClick={() => handleAddOverride(row.expenseTypeId)}
                            disabled={!canEdit || !hasUnusedModes}
                            aria-label={`+ Mode Override for ${row.name}`}
                            className="h-8 gap-1 text-xs"
                          >
                            <Plus className="h-3.5 w-3.5" />
                            Mode Override
                          </Button>
                        </TableCell>
                      </TableRow>

                      {/* Mode-specific override sub-rows */}
                      {group.overrides.map((ov, ovIdx) => {
                        const canonicalMode = canonicalizeShipmentMode(
                          ov.shipmentMode,
                          availableModes,
                        );
                        const otherUsedModes = new Set(
                          group.overrides
                            .filter((o) => o.key !== ov.key)
                            .map((o) => normalizeName(o.shipmentMode)),
                        );
                        return (
                          <TableRow key={ov.key} className="bg-muted/20">
                            <TableCell className="align-top pl-6">
                              <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                                <CornerDownRight className="h-3.5 w-3.5 shrink-0" />
                                <span>{row.name} override</span>
                              </div>
                            </TableCell>

                            <TableCell className="align-top">
                              <Select
                                value={canonicalMode}
                                onValueChange={(val) =>
                                  handleUpdateOverride(row.expenseTypeId, ov.key, {
                                    shipmentMode: val,
                                  })
                                }
                                disabled={!canEdit}
                              >
                                <SelectTrigger
                                  aria-label={`Shipment mode override for ${row.name}${ovIdx > 0 ? ` #${ovIdx + 1}` : ''}`}
                                  className="h-9"
                                >
                                  <SelectValue placeholder="Select mode..." />
                                </SelectTrigger>
                                <SelectContent>
                                  {availableModes.map((mode) => (
                                    <SelectItem
                                      key={mode}
                                      value={mode}
                                      disabled={otherUsedModes.has(normalizeName(mode))}
                                    >
                                      {mode}
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                            </TableCell>

                            <TableCell className="align-top">
                              <MasterSelectorField
                                ariaLabel={`Tally expense ledger for ${row.name} (${canonicalMode || 'override'})`}
                                value={ov.tallyExpenseLedger}
                                onChange={(val) =>
                                  handleUpdateOverride(row.expenseTypeId, ov.key, {
                                    tallyExpenseLedger: val,
                                  })
                                }
                                options={expenseLedgerOptions}
                                placeholder="Select mode-specific ledger..."
                                disabled={!canEdit}
                                allowClear
                              />
                            </TableCell>

                            <TableCell className="align-top">
                              <Input
                                aria-label={`Narration label for ${row.name} (${canonicalMode || 'override'})`}
                                value={ov.narrationLabel}
                                onChange={(e) =>
                                  handleUpdateOverride(row.expenseTypeId, ov.key, {
                                    narrationLabel: e.target.value,
                                  })
                                }
                                placeholder={
                                  group.defaultNarrationLabel ||
                                  ov.tallyExpenseLedger ||
                                  'Optional mode label'
                                }
                                disabled={!canEdit}
                              />
                            </TableCell>

                            <TableCell className="align-top text-right">
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                onClick={() => handleRemoveOverride(row.expenseTypeId, ov.key)}
                                disabled={!canEdit}
                                aria-label={`Remove ${canonicalMode || 'mode'} override for ${row.name}`}
                                className="h-8 gap-1 text-xs text-destructive hover:text-destructive"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                                Remove
                              </Button>
                            </TableCell>
                          </TableRow>
                        );
                      })}
                    </React.Fragment>
                  );
                })
              )}
            </TableBody>
          </Table>
        </div>
      </CardContent>
    </Card>
  );
}
