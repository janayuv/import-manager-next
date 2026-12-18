import * as React from 'react';
import { AlertTriangle, CheckCircle2, Loader2, Save, Search, Sparkles } from 'lucide-react';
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
  findCachedLedger,
  normalizeName,
  toLedgerComboboxOptions,
} from '@/components/tally/tally-mapping-helpers';
import type { ServiceProvider } from '@/services/expense-service';
import type { TallyCachedMasters, TallyServiceProviderMapping } from '@/services/tally-service';

export interface ServiceProviderDraft {
  tallyLedgerName: string;
  lineRefSource: string;
  tdsLedger: string;
  narrationTemplate: string;
}

export interface ServiceProviderRowView {
  serviceProviderId: string;
  name: string;
  gstin: string;
  state: string;
  savedLedger: string;
  savedLineRefSource: string;
  savedTdsLedger: string;
  savedNarrationTemplate: string;
  savedIsBillwiseOn?: boolean | null;
  updatedAt: string;
  updatedBy: string;
}

export function buildServiceProviderRows(
  serviceProviders: ServiceProvider[],
  savedMappings: TallyServiceProviderMapping[],
): ServiceProviderRowView[] {
  const map = new Map<string, ServiceProviderRowView>();

  for (const sp of serviceProviders) {
    map.set(sp.id, {
      serviceProviderId: sp.id,
      name: sp.name || sp.id,
      gstin: sp.gstin || '',
      state: sp.state || '',
      savedLedger: '',
      savedLineRefSource: 'INHERIT',
      savedTdsLedger: '',
      savedNarrationTemplate: '',
      updatedAt: '',
      updatedBy: '',
    });
  }

  for (const m of savedMappings) {
    const existing = map.get(m.serviceProviderId);
    map.set(m.serviceProviderId, {
      serviceProviderId: m.serviceProviderId,
      name: existing?.name || m.serviceProviderName || m.serviceProviderId,
      gstin: existing?.gstin || m.gstin || '',
      state: existing?.state || '',
      savedLedger: m.tallyLedgerName || '',
      savedLineRefSource: m.lineRefSource || 'INHERIT',
      savedTdsLedger: m.tdsLedger || '',
      savedNarrationTemplate: m.narrationTemplate || '',
      savedIsBillwiseOn: m.isBillwiseOn,
      updatedAt: m.updatedAt || '',
      updatedBy: m.updatedBy || '',
    });
  }

  return Array.from(map.values()).sort((a, b) =>
    a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }),
  );
}

export interface TallyServiceProvidersTabProps {
  rows: ServiceProviderRowView[];
  draft: Record<string, ServiceProviderDraft>;
  setDraft: React.Dispatch<React.SetStateAction<Record<string, ServiceProviderDraft>>>;
  cachedMasters: TallyCachedMasters;
  defaultTdsLedger: string;
  canEdit: boolean;
  canSave?: boolean;
  saving: boolean;
  dirty: boolean;
  onAutoSuggest: () => void;
  onSave: () => void;
}

export function TallyServiceProvidersTab({
  rows,
  draft,
  setDraft,
  cachedMasters,
  defaultTdsLedger,
  canEdit,
  canSave = true,
  saving,
  dirty,
  onAutoSuggest,
  onSave,
}: TallyServiceProvidersTabProps) {
  const [search, setSearch] = React.useState('');

  const creditorLedgerOptions = React.useMemo(
    () =>
      toLedgerComboboxOptions(cachedMasters.ledgers, (l) =>
        /creditor/i.test(l.parentGroup || ''),
      ),
    [cachedMasters.ledgers],
  );

  const tdsLedgerOptions = React.useMemo(
    () =>
      toLedgerComboboxOptions(cachedMasters.ledgers, (l) =>
        /duties|tax|tds/i.test(`${l.parentGroup || ''} ${l.name}`),
      ),
    [cachedMasters.ledgers],
  );

  const filteredRows = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter((row) => {
      const d = draft[row.serviceProviderId];
      const hay = [
        row.name,
        row.gstin,
        row.state,
        d?.tallyLedgerName ?? row.savedLedger,
        d?.tdsLedger ?? row.savedTdsLedger,
      ]
        .join(' ')
        .toLowerCase();
      return hay.includes(q);
    });
  }, [draft, rows, search]);

  const updateRowDraft = (
    serviceProviderId: string,
    patch: Partial<ServiceProviderDraft>,
  ) => {
    setDraft((prev) => {
      const current = prev[serviceProviderId] ?? {
        tallyLedgerName: '',
        lineRefSource: 'INHERIT',
        tdsLedger: '',
        narrationTemplate: '',
      };
      return {
        ...prev,
        [serviceProviderId]: {
          ...current,
          ...patch,
        },
      };
    });
  };

  return (
    <Card>
      <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <CardTitle>Service Provider &rarr; Tally Creditor Ledger Mappings</CardTitle>
          <CardDescription>
            Map each Service Provider / CHA to its Tally Sundry Creditor ledger and configure optional line reference, TDS ledger, and narration overrides.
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
            Save Service Provider Mappings
          </Button>
        </div>
      </CardHeader>

      <CardContent className="space-y-4">
        <div className="relative max-w-sm">
          <Search className="pointer-events-none absolute top-2.5 left-2.5 h-4 w-4 text-muted-foreground" />
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Filter service providers by name, GSTIN, or ledger..."
            aria-label="Filter service providers"
            className="pl-8"
          />
        </div>

        <div className="rounded-md border border-border overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Service Provider</TableHead>
                <TableHead className="min-w-[240px]">Tally Creditor Ledger</TableHead>
                <TableHead className="min-w-[170px]">Bill-wise Status</TableHead>
                <TableHead className="min-w-[170px]">Line Ref Source</TableHead>
                <TableHead className="min-w-[220px]">TDS Ledger Override</TableHead>
                <TableHead className="min-w-[220px]">Narration Template Override</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filteredRows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="py-6 text-center text-xs text-muted-foreground">
                    {rows.length === 0
                      ? 'No service providers registered yet.'
                      : 'No service providers match your filter.'}
                  </TableCell>
                </TableRow>
              ) : (
                filteredRows.map((row) => {
                  const rowDraft = draft[row.serviceProviderId] ?? {
                    tallyLedgerName: '',
                    lineRefSource: 'INHERIT',
                    tdsLedger: '',
                    narrationTemplate: '',
                  };
                  const draftLedger = rowDraft.tallyLedgerName;
                  const cached = findCachedLedger(cachedMasters.ledgers, draftLedger);
                  const isBillwiseOn = cached
                    ? cached.isBillwiseOn
                    : normalizeName(draftLedger) === normalizeName(row.savedLedger)
                      ? row.savedIsBillwiseOn
                      : undefined;

                  return (
                    <TableRow key={row.serviceProviderId}>
                      <TableCell className="align-top">
                        <div className="font-medium text-sm">{row.name}</div>
                        {(row.gstin || row.state) && (
                          <div className="text-xs text-muted-foreground">
                            {[row.gstin ? `GSTIN: ${row.gstin}` : '', row.state]
                              .filter(Boolean)
                              .join(' • ')}
                          </div>
                        )}
                      </TableCell>

                      <TableCell className="align-top">
                        <MasterSelectorField
                          ariaLabel={`Tally ledger for ${row.name}`}
                          value={draftLedger}
                          onChange={(val) =>
                            updateRowDraft(row.serviceProviderId, { tallyLedgerName: val })
                          }
                          options={creditorLedgerOptions}
                          placeholder="Select Tally Creditor Ledger..."
                          disabled={!canEdit}
                          allowClear
                        />
                      </TableCell>

                      <TableCell className="align-top">
                        {!draftLedger.trim() ? (
                          <Badge variant="outline">Unmapped</Badge>
                        ) : isBillwiseOn === false ? (
                          <div className="space-y-1">
                            <Badge variant="warning">Bill-wise Off in Tally</Badge>
                            <p className="text-[11px] text-warning flex items-center gap-1">
                              <AlertTriangle className="h-3 w-3 shrink-0" />
                              Bill-wise tracking is OFF; party bill allocations will be omitted.
                            </p>
                          </div>
                        ) : isBillwiseOn === true ? (
                          <Badge variant="success" className="gap-1">
                            <CheckCircle2 className="h-3 w-3" />
                            Bill-wise On
                          </Badge>
                        ) : (
                          <Badge variant="outline">Not in synced cache</Badge>
                        )}
                      </TableCell>

                      <TableCell className="align-top">
                        <Select
                          value={rowDraft.lineRefSource || 'INHERIT'}
                          onValueChange={(val) =>
                            updateRowDraft(row.serviceProviderId, { lineRefSource: val })
                          }
                          disabled={!canEdit}
                        >
                          <SelectTrigger
                            aria-label={`Line ref source for ${row.name}`}
                            className="h-9"
                          >
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="INHERIT">Inherit Global</SelectItem>
                            <SelectItem value="SHIPMENT_INVOICE">Shipment Invoice</SelectItem>
                            <SelectItem value="VENDOR_INVOICE">Vendor Invoice</SelectItem>
                          </SelectContent>
                        </Select>
                      </TableCell>

                      <TableCell className="align-top">
                        <MasterSelectorField
                          ariaLabel={`TDS ledger override for ${row.name}`}
                          value={rowDraft.tdsLedger}
                          onChange={(val) =>
                            updateRowDraft(row.serviceProviderId, { tdsLedger: val })
                          }
                          options={tdsLedgerOptions}
                          placeholder={`Global (${defaultTdsLedger || 'TDS - Contract'})`}
                          disabled={!canEdit}
                          allowClear
                          clearLabel={`Inherit global (${defaultTdsLedger || 'TDS - Contract'})`}
                        />
                      </TableCell>

                      <TableCell className="align-top">
                        <Input
                          aria-label={`Narration template override for ${row.name}`}
                          value={rowDraft.narrationTemplate}
                          onChange={(e) =>
                            updateRowDraft(row.serviceProviderId, {
                              narrationTemplate: e.target.value,
                            })
                          }
                          placeholder="Inherit global template"
                          disabled={!canEdit}
                        />
                      </TableCell>
                    </TableRow>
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
