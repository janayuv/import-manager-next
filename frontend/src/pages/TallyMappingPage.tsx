import * as React from 'react';
import {
  AlertTriangle,
  Building2,
  CheckCircle2,
  Link2,
  Loader2,
  Plus,
  RefreshCw,
  Save,
  Sparkles,
  Wifi,
} from 'lucide-react';
import { toast } from 'sonner';
import { TallyAuditLogTab } from '@/components/tally/TallyAuditLogTab';
import { TallyAIMappingDialog } from '@/components/tally/TallyAIMappingDialog';
import { TallyExpenseSettingsCard } from '@/components/tally/TallyExpenseSettingsCard';
import {
  TallyExpenseTypesTab,
  buildAvailableExpenseModes,
  buildExpenseTypeDraft,
  buildExpenseTypeRows,
  type ExpenseTypeDraftGroup,
} from '@/components/tally/TallyExpenseTypesTab';
import {
  TallyServiceProvidersTab,
  buildServiceProviderRows,
  type ServiceProviderDraft,
} from '@/components/tally/TallyServiceProvidersTab';
import {
  MasterSelectorField,
  findCachedLedger,
  findCachedVoucherType,
  isWaitingForCompanySwitchError,
  normalizeName,
  suggestLedgerMatch,
} from '@/components/tally/tally-mapping-helpers';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { PageHeader } from '@/components/ui/page-header';
import { type ComboboxOption } from '@/components/ui/searchable-combobox';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { LoadingState, StatusBanner } from '@/components/ui/state-view';
import { Switch } from '@/components/ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { useAuth } from '@/contexts/AuthContext';
import { useCompany } from '@/contexts/CompanyContext';
import {
  expenseService,
  type ExpenseType,
  type ServiceProvider,
} from '@/services/expense-service';
import { optionsService, supplierService, type Supplier } from '@/services/master-service';
import {
  tallyService,
  type TallyCachedMasters,
  type TallyExpenseMappingsBundle,
  type TallyExpenseTypeMappingInput,
  type TallyLoadedCompany,
  type TallyMappingsBundle,
  type TallySettings,
  type TallySettingsInput,
} from '@/services/tally-service';

const DEFAULT_CATEGORIES = [
  'General',
  'Raw Materials',
  'Capital Goods',
  'Spares & Components',
  'Consumables',
  'Finished Goods',
  'Electronics',
  'Machinery',
];

const DEFAULT_SETTINGS_INPUT: TallySettingsInput = {
  serverUrl: 'http://localhost:9000',
  tallyCompanyName: '',
  tallyCompanyGuid: '',
  tallyLockDate: '',
  invoiceVoucherType: 'Purchase',
  boeVoucherType: 'Import Purchases',
  defaultPurchaseLedger: 'Raw Materials - Imported',
  igstLedger: 'IGST Receivable (IMPORT)',
  customsDutyLedger: 'Customs Duty Paid(Raw Matl)',
  customsAdvanceLedger: 'Customs Duty Advance',
  boeRefPrefix: '',
  invoiceSupplierRefType: 'New Ref',
  boeAdvanceRefType: 'New Ref',
  readTimeoutSec: 10,
  writeTimeoutSec: 15,
  livePushEnabled: false,
  requireDeliveryForPush: true,
  aiFirewallStrictBlock: false,
  liveDuplicateCheckEnabled: true,
  aiFirewallEnabled: true,
  expenseVoucherType: 'Expenses Journal',
  expenseCgstLedger: 'CGST Receivable',
  expenseSgstLedger: 'SGST Receivable',
  expenseIgstLedger: 'IGST Receivable',
  expenseTdsLedger: 'TDS - Contract',
  expenseRoundOffLedger: 'Round Off',
  expenseDefaultVoucherDate: 'TODAY',
  expenseLineRefSource: 'AUTO',
  expenseNarrationTemplate:
    '{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]',
  expenseGoLiveDate: '',
  paymentVoucherType: 'Payment',
  forexGainLedger: 'Foreign Exchange Gain',
  forexLossLedger: 'Foreign Exchange Loss',
  bankChargesLedger: 'Bank Charges',
};

function settingsToInput(s: TallySettings): TallySettingsInput {
  return {
    serverUrl: s.serverUrl || 'http://localhost:9000',
    tallyCompanyName: s.tallyCompanyName || '',
    tallyCompanyGuid: s.tallyCompanyGuid || '',
    tallyLockDate: s.tallyLockDate || '',
    invoiceVoucherType: s.invoiceVoucherType || 'Purchase',
    boeVoucherType: s.boeVoucherType || 'Import Purchases',
    defaultPurchaseLedger: s.defaultPurchaseLedger || 'Raw Materials - Imported',
    igstLedger: s.igstLedger || 'IGST Receivable (IMPORT)',
    customsDutyLedger: s.customsDutyLedger || 'Customs Duty Paid(Raw Matl)',
    customsAdvanceLedger: s.customsAdvanceLedger || 'Customs Duty Advance',
    boeRefPrefix: s.boeRefPrefix || '',
    invoiceSupplierRefType: s.invoiceSupplierRefType || 'New Ref',
    boeAdvanceRefType: s.boeAdvanceRefType || 'New Ref',
    readTimeoutSec: s.readTimeoutSec > 0 ? s.readTimeoutSec : 10,
    writeTimeoutSec: s.writeTimeoutSec > 0 ? s.writeTimeoutSec : 15,
    livePushEnabled: Boolean(s.livePushEnabled),
    requireDeliveryForPush: Boolean(s.requireDeliveryForPush),
    aiFirewallStrictBlock: Boolean(s.aiFirewallStrictBlock),
    liveDuplicateCheckEnabled: s.liveDuplicateCheckEnabled ?? true,
    aiFirewallEnabled: s.aiFirewallEnabled ?? true,
    expenseVoucherType: s.expenseVoucherType || 'Expenses Journal',
    expenseCgstLedger: s.expenseCgstLedger || 'CGST Receivable',
    expenseSgstLedger: s.expenseSgstLedger || 'SGST Receivable',
    expenseIgstLedger: s.expenseIgstLedger || 'IGST Receivable',
    expenseTdsLedger: s.expenseTdsLedger || 'TDS - Contract',
    expenseRoundOffLedger: s.expenseRoundOffLedger || 'Round Off',
    expenseDefaultVoucherDate: s.expenseDefaultVoucherDate || 'TODAY',
    expenseLineRefSource: s.expenseLineRefSource || 'AUTO',
    expenseNarrationTemplate:
      s.expenseNarrationTemplate ||
      '{ExpenseLabel} for {Supplier} INVOICE NO {ShipInvRef}[ BOE No {BOERef}][ and TDS deducted @ {TDSRate}% on Rs {BaseINR} Rs {TDSINR}]',
    expenseGoLiveDate: s.expenseGoLiveDate || '',
    paymentVoucherType: s.paymentVoucherType || 'Payment',
    forexGainLedger: s.forexGainLedger || 'Foreign Exchange Gain',
    forexLossLedger: s.forexLossLedger || 'Foreign Exchange Loss',
    bankChargesLedger: s.bankChargesLedger || 'Bank Charges',
  };
}

export function TallyMappingPage() {
  const { session, hasPermission } = useAuth();
  const { isSwitching } = useCompany();
  const canEdit = hasPermission('tally.push');
  const isAdmin = ['administrator', 'admin'].includes((session?.role ?? '').trim().toLowerCase());

  const [loading, setLoading] = React.useState(true);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [waitingForCompanySwitch, setWaitingForCompanySwitch] = React.useState(false);
  const [aiMapDialogOpen, setAiMapDialogOpen] = React.useState(false);
  const [pushInProgressDuringSwitch, setPushInProgressDuringSwitch] = React.useState(false);

  const [settingsForm, setSettingsForm] = React.useState<TallySettingsInput>(DEFAULT_SETTINGS_INPUT);
  const [savedSettings, setSavedSettings] = React.useState<TallySettingsInput>(DEFAULT_SETTINGS_INPUT);
  const [lastSyncedAt, setLastSyncedAt] = React.useState('');
  const [cachedMasters, setCachedMasters] = React.useState<TallyCachedMasters>({
    ledgers: [],
    voucherTypes: [],
    lastSyncedAt: '',
  });
  const [loadedCompanies, setLoadedCompanies] = React.useState<TallyLoadedCompany[]>([]);

  const [suppliers, setSuppliers] = React.useState<Supplier[]>([]);
  const [categories, setCategories] = React.useState<string[]>(DEFAULT_CATEGORIES);
  const [savedMappings, setSavedMappings] = React.useState<TallyMappingsBundle>({
    supplierMappings: [],
    categoryMappings: [],
  });
  const [supplierDraft, setSupplierDraft] = React.useState<Record<string, string>>({});
  const [categoryDraft, setCategoryDraft] = React.useState<Record<string, string>>({});
  const [newCategoryName, setNewCategoryName] = React.useState('');

  const [serviceProviders, setServiceProviders] = React.useState<ServiceProvider[]>([]);
  const [expenseTypes, setExpenseTypes] = React.useState<ExpenseType[]>([]);
  const [shipmentModeChoices, setShipmentModeChoices] = React.useState<string[]>([]);
  const [savedExpenseMappings, setSavedExpenseMappings] =
    React.useState<TallyExpenseMappingsBundle>({
      serviceProviderMappings: [],
      expenseTypeMappings: [],
    });
  const [serviceProviderDraft, setServiceProviderDraft] = React.useState<
    Record<string, ServiceProviderDraft>
  >({});
  const [expenseTypeDraft, setExpenseTypeDraft] = React.useState<
    Record<string, ExpenseTypeDraftGroup>
  >({});
  const [expenseMappingsLoaded, setExpenseMappingsLoaded] = React.useState(false);

  const [savingSettings, setSavingSettings] = React.useState(false);
  const [savingMappings, setSavingMappings] = React.useState(false);
  const [savingServiceProviders, setSavingServiceProviders] = React.useState(false);
  const [savingExpenseTypes, setSavingExpenseTypes] = React.useState(false);
  const [syncingTally, setSyncingTally] = React.useState(false);
  const [pickingCompany, setPickingCompany] = React.useState(false);

  React.useEffect(() => {
    if (!isSwitching) {
      setPushInProgressDuringSwitch(false);
      return;
    }
    let active = true;
    void tallyService
      .isPushInProgress()
      .then((busy) => {
        if (active) setPushInProgressDuringSwitch(Boolean(busy));
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [isSwitching]);

  const applyMappingsBundle = React.useCallback((bundle: TallyMappingsBundle, knownCategories: string[]) => {
    setSavedMappings(bundle);
    const nextSup: Record<string, string> = {};
    for (const sm of bundle.supplierMappings ?? []) {
      nextSup[sm.supplierId] = sm.tallyLedgerName || '';
    }
    setSupplierDraft(nextSup);

    const catSet = new Map<string, string>();
    for (const c of knownCategories) {
      const trimmed = c.trim();
      if (trimmed && !catSet.has(trimmed.toLowerCase())) {
        catSet.set(trimmed.toLowerCase(), trimmed);
      }
    }
    const nextCat: Record<string, string> = {};
    for (const cm of bundle.categoryMappings ?? []) {
      const trimmed = cm.goodsCategory.trim();
      if (trimmed && !catSet.has(trimmed.toLowerCase())) {
        catSet.set(trimmed.toLowerCase(), trimmed);
      }
      if (trimmed) {
        nextCat[trimmed] = cm.tallyPurchaseLedger || '';
      }
    }
    setCategories(Array.from(catSet.values()));
    setCategoryDraft(nextCat);
  }, []);

  const applyServiceProviderMappings = React.useCallback(
    (
      providers: ServiceProvider[],
      mappings: TallyExpenseMappingsBundle['serviceProviderMappings'],
    ) => {
      const next: Record<string, ServiceProviderDraft> = {};
      for (const sp of providers) {
        next[sp.id] = {
          tallyLedgerName: '',
          lineRefSource: 'INHERIT',
          tdsLedger: '',
          narrationTemplate: '',
        };
      }
      for (const m of mappings ?? []) {
        next[m.serviceProviderId] = {
          tallyLedgerName: m.tallyLedgerName || '',
          lineRefSource: m.lineRefSource || 'INHERIT',
          tdsLedger: m.tdsLedger || '',
          narrationTemplate: m.narrationTemplate || '',
        };
      }
      setServiceProviderDraft(next);
    },
    [],
  );

  const applyExpenseTypeMappings = React.useCallback(
    (
      types: ExpenseType[],
      mappings: TallyExpenseMappingsBundle['expenseTypeMappings'],
      canonicalModes: string[],
    ) => {
      const rows = buildExpenseTypeRows(types, mappings ?? []);
      setExpenseTypeDraft(buildExpenseTypeDraft(rows, mappings ?? [], canonicalModes));
    },
    [],
  );

  const loadAll = React.useCallback(async () => {
    setLoading(true);
    setLoadError(null);
    try {
      const [
        settingsRes,
        mappingsRes,
        mastersRes,
        suppliersRes,
        optionsRes,
        expMappingsRes,
        spRes,
        etRes,
      ] = await Promise.allSettled([
        tallyService.getSettings(),
        tallyService.getMappings(),
        tallyService.getCachedMasters(),
        supplierService.list({
          search: '',
          status: 'all',
          sortBy: 'supplierName',
          sortDir: 'asc',
          page: 1,
          pageSize: 500,
        }),
        optionsService.listAll(),
        tallyService.getExpenseMappings(),
        expenseService.listServiceProviders(''),
        expenseService.listExpenseTypes(false),
      ]);

      if (expMappingsRes.status === 'rejected') {
        setExpenseMappingsLoaded(false);
      }

      const firstRejected = [settingsRes, mappingsRes, mastersRes, expMappingsRes].find(
        (r): r is PromiseRejectedResult => r.status === 'rejected',
      );
      if (firstRejected) {
        if (isWaitingForCompanySwitchError(firstRejected.reason)) {
          setWaitingForCompanySwitch(true);
        }
        throw firstRejected.reason;
      }

      if (settingsRes.status === 'fulfilled') {
        const normalized = settingsToInput(settingsRes.value);
        setSettingsForm(normalized);
        setSavedSettings(normalized);
        setLastSyncedAt(settingsRes.value.lastSyncedAt || '');
      }

      if (mastersRes.status === 'fulfilled') {
        setCachedMasters({
          ledgers: mastersRes.value.ledgers ?? [],
          voucherTypes: mastersRes.value.voucherTypes ?? [],
          lastSyncedAt: mastersRes.value.lastSyncedAt ?? '',
        });
        if (mastersRes.value.lastSyncedAt) {
          setLastSyncedAt(mastersRes.value.lastSyncedAt);
        }
      }

      if (suppliersRes.status === 'fulfilled') {
        setSuppliers(suppliersRes.value.items ?? []);
      }

      let baseCategories = DEFAULT_CATEGORIES;
      let canonicalModes = buildAvailableExpenseModes([]);
      if (optionsRes.status === 'fulfilled') {
        const apiCats = (optionsRes.value?.categories ?? [])
          .map((o) => (o.value || o.label || '').trim())
          .filter(Boolean);
        if (apiCats.length > 0) {
          baseCategories = apiCats;
        }
        const apiModes = (optionsRes.value?.shipment_modes ?? [])
          .map((o) => (o.value || o.label || '').trim())
          .filter(Boolean);
        canonicalModes = buildAvailableExpenseModes(apiModes);
        setShipmentModeChoices(canonicalModes);
      }

      if (mappingsRes.status === 'fulfilled') {
        applyMappingsBundle(mappingsRes.value, baseCategories);
      }

      const loadedProviders = spRes.status === 'fulfilled' ? (spRes.value ?? []) : [];
      const loadedExpenseTypes = etRes.status === 'fulfilled' ? (etRes.value ?? []) : [];
      const loadedExpBundle: TallyExpenseMappingsBundle =
        expMappingsRes.status === 'fulfilled' && expMappingsRes.value
          ? {
              serviceProviderMappings: expMappingsRes.value.serviceProviderMappings ?? [],
              expenseTypeMappings: expMappingsRes.value.expenseTypeMappings ?? [],
            }
          : { serviceProviderMappings: [], expenseTypeMappings: [] };

      setServiceProviders(loadedProviders);
      setExpenseTypes(loadedExpenseTypes);
      setSavedExpenseMappings(loadedExpBundle);
      setExpenseMappingsLoaded(true);
      applyServiceProviderMappings(loadedProviders, loadedExpBundle.serviceProviderMappings);
      applyExpenseTypeMappings(
        loadedExpenseTypes,
        loadedExpBundle.expenseTypeMappings,
        canonicalModes,
      );
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [applyExpenseTypeMappings, applyMappingsBundle, applyServiceProviderMappings]);

  React.useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const ledgerOptions = React.useMemo<ComboboxOption[]>(
    () =>
      cachedMasters.ledgers.map((l) => ({
        value: l.name,
        label: l.name,
        sublabel: `${l.parentGroup || 'Uncategorized'} • ${l.isBillwiseOn ? 'Bill-wise On' : 'Bill-wise Off'}`,
        keywords: `${l.name} ${l.parentGroup}`,
      })),
    [cachedMasters.ledgers],
  );

  const voucherTypeOptions = React.useMemo<ComboboxOption[]>(
    () =>
      cachedMasters.voucherTypes.map((vt) => ({
        value: vt.name,
        label: vt.name,
        sublabel: `${vt.parentType || 'Voucher Type'} • ${vt.numberingMethod || 'Automatic'} numbering`,
        keywords: `${vt.name} ${vt.parentType} ${vt.numberingMethod}`,
      })),
    [cachedMasters.voucherTypes],
  );

  const invoiceVtMaster = React.useMemo(
    () => findCachedVoucherType(cachedMasters.voucherTypes, settingsForm.invoiceVoucherType),
    [cachedMasters.voucherTypes, settingsForm.invoiceVoucherType],
  );
  const boeVtMaster = React.useMemo(
    () => findCachedVoucherType(cachedMasters.voucherTypes, settingsForm.boeVoucherType),
    [cachedMasters.voucherTypes, settingsForm.boeVoucherType],
  );
  const hasManualVoucherTypeWarning =
    invoiceVtMaster?.numberingMethod?.trim().toLowerCase() === 'manual' ||
    boeVtMaster?.numberingMethod?.trim().toLowerCase() === 'manual';

  const customsAdvanceLedgerMaster = React.useMemo(
    () => findCachedLedger(cachedMasters.ledgers, settingsForm.customsAdvanceLedger),
    [cachedMasters.ledgers, settingsForm.customsAdvanceLedger],
  );
  const customsAdvanceBillwiseOff = customsAdvanceLedgerMaster?.isBillwiseOn === false;

  const supplierRows = React.useMemo(() => {
    const map = new Map<
      string,
      {
        supplierId: string;
        supplierName: string;
        supplierShortName: string;
        savedLedger: string;
        savedIsBillwiseOn?: boolean | null;
        updatedAt: string;
        updatedBy: string;
      }
    >();

    for (const sup of suppliers) {
      map.set(sup.id, {
        supplierId: sup.id,
        supplierName: sup.supplierName || sup.id,
        supplierShortName: sup.shortName || '',
        savedLedger: '',
        updatedAt: '',
        updatedBy: '',
      });
    }

    for (const sm of savedMappings.supplierMappings ?? []) {
      const existing = map.get(sm.supplierId);
      map.set(sm.supplierId, {
        supplierId: sm.supplierId,
        supplierName: existing?.supplierName || sm.supplierName || sm.supplierId,
        supplierShortName: existing?.supplierShortName || sm.supplierShortName || '',
        savedLedger: sm.tallyLedgerName || '',
        savedIsBillwiseOn: sm.isBillwiseOn,
        updatedAt: sm.updatedAt || '',
        updatedBy: sm.updatedBy || '',
      });
    }

    return Array.from(map.values()).sort((a, b) =>
      a.supplierName.localeCompare(b.supplierName, undefined, { sensitivity: 'base' }),
    );
  }, [savedMappings.supplierMappings, suppliers]);

  const mappingsDirty = React.useMemo(() => {
    for (const row of supplierRows) {
      const draftVal = (supplierDraft[row.supplierId] ?? '').trim();
      const savedVal = (row.savedLedger ?? '').trim();
      if (draftVal !== savedVal) return true;
    }
    const savedCatMap = new Map<string, string>();
    for (const cm of savedMappings.categoryMappings ?? []) {
      savedCatMap.set(cm.goodsCategory.trim().toLowerCase(), (cm.tallyPurchaseLedger ?? '').trim());
    }
    for (const cat of categories) {
      const draftVal = (categoryDraft[cat] ?? '').trim();
      const savedVal = savedCatMap.get(cat.trim().toLowerCase()) ?? '';
      if (draftVal !== savedVal) return true;
    }
    return false;
  }, [categories, categoryDraft, savedMappings.categoryMappings, supplierDraft, supplierRows]);

  const serviceProviderRows = React.useMemo(
    () =>
      buildServiceProviderRows(
        serviceProviders,
        savedExpenseMappings.serviceProviderMappings ?? [],
      ),
    [savedExpenseMappings.serviceProviderMappings, serviceProviders],
  );

  const serviceProvidersDirty = React.useMemo(() => {
    for (const row of serviceProviderRows) {
      const d = serviceProviderDraft[row.serviceProviderId];
      if (!d) continue;
      if (d.tallyLedgerName.trim() !== row.savedLedger.trim()) return true;
      if ((d.lineRefSource || 'INHERIT') !== (row.savedLineRefSource || 'INHERIT')) return true;
      if (d.tdsLedger.trim() !== row.savedTdsLedger.trim()) return true;
      if (d.narrationTemplate.trim() !== row.savedNarrationTemplate.trim()) return true;
    }
    return false;
  }, [serviceProviderDraft, serviceProviderRows]);

  const expenseTypeRows = React.useMemo(
    () =>
      buildExpenseTypeRows(
        expenseTypes,
        savedExpenseMappings.expenseTypeMappings ?? [],
      ),
    [expenseTypes, savedExpenseMappings.expenseTypeMappings],
  );

  const expenseTypesDirty = React.useMemo(() => {
    const savedMap = new Map<string, { ledger: string; label: string }>();
    for (const m of savedExpenseMappings.expenseTypeMappings ?? []) {
      const key = `${m.expenseTypeId}::${normalizeName(m.shipmentMode)}`;
      savedMap.set(key, {
        ledger: (m.tallyExpenseLedger ?? '').trim(),
        label: (m.narrationLabel ?? '').trim(),
      });
    }
    const draftMap = new Map<string, { ledger: string; label: string }>();
    for (const row of expenseTypeRows) {
      const group = expenseTypeDraft[row.expenseTypeId];
      if (!group) continue;
      if (group.defaultLedger.trim() || group.defaultNarrationLabel.trim()) {
        draftMap.set(`${row.expenseTypeId}::`, {
          ledger: group.defaultLedger.trim(),
          label: group.defaultNarrationLabel.trim(),
        });
      }
      for (const ov of group.overrides) {
        const key = `${row.expenseTypeId}::${normalizeName(ov.shipmentMode)}`;
        if (draftMap.has(key)) return true;
        draftMap.set(key, {
          ledger: ov.tallyExpenseLedger.trim(),
          label: ov.narrationLabel.trim(),
        });
      }
    }
    if (draftMap.size !== savedMap.size) return true;
    for (const [k, dv] of draftMap.entries()) {
      const sv = savedMap.get(k);
      if (!sv) return true;
      if (dv.ledger !== sv.ledger || dv.label !== sv.label) return true;
    }
    return false;
  }, [expenseTypeDraft, expenseTypeRows, savedExpenseMappings.expenseTypeMappings]);

  const handleTestAndSync = async () => {
    if (!canEdit) return;
    setSyncingTally(true);
    try {
      const conn = await tallyService.testConnection(
        settingsForm.serverUrl,
        settingsForm.readTimeoutSec,
      );
      setLoadedCompanies(conn.loadedCompanies ?? []);
      if (!conn.connected) {
        toast.error(conn.message || 'Unable to connect to Tally Prime.');
        return;
      }
      const needsConnectionPersist =
        settingsForm.serverUrl.trim() !== savedSettings.serverUrl.trim() ||
        settingsForm.readTimeoutSec !== savedSettings.readTimeoutSec ||
        settingsForm.tallyCompanyName.trim() !== savedSettings.tallyCompanyName.trim() ||
        settingsForm.tallyCompanyGuid.trim() !== savedSettings.tallyCompanyGuid.trim();
      if (needsConnectionPersist) {
        const saved = await tallyService.saveSettings({
          ...savedSettings,
          serverUrl: settingsForm.serverUrl,
          readTimeoutSec: settingsForm.readTimeoutSec,
          tallyCompanyName: settingsForm.tallyCompanyName,
          tallyCompanyGuid: settingsForm.tallyCompanyGuid,
          livePushEnabled: savedSettings.livePushEnabled,
        });
        const normalized = settingsToInput(saved);
        setSavedSettings(normalized);
        setSettingsForm((prev) => ({
          ...prev,
          serverUrl: normalized.serverUrl,
          readTimeoutSec: normalized.readTimeoutSec,
          tallyCompanyName: normalized.tallyCompanyName,
          tallyCompanyGuid: normalized.tallyCompanyGuid,
        }));
      }
      const syncRes = await tallyService.syncFromTally();
      if (syncRes.loadedCompanies && syncRes.loadedCompanies.length > 0) {
        setLoadedCompanies(syncRes.loadedCompanies);
      }
      if (syncRes.syncedAt) {
        setLastSyncedAt(syncRes.syncedAt);
      }
      const [masters, mappings, expMappings] = await Promise.all([
        tallyService.getCachedMasters(),
        tallyService.getMappings(),
        tallyService.getExpenseMappings().catch(() => null),
      ]);
      setCachedMasters({
        ledgers: masters.ledgers ?? [],
        voucherTypes: masters.voucherTypes ?? [],
        lastSyncedAt: masters.lastSyncedAt ?? syncRes.syncedAt ?? '',
      });
      applyMappingsBundle(mappings, categories);
      if (expMappings) {
        const nextBundle: TallyExpenseMappingsBundle = {
          serviceProviderMappings: expMappings.serviceProviderMappings ?? [],
          expenseTypeMappings: expMappings.expenseTypeMappings ?? [],
        };
        setSavedExpenseMappings(nextBundle);
        if (!serviceProvidersDirty) {
          applyServiceProviderMappings(serviceProviders, nextBundle.serviceProviderMappings);
        }
        if (!expenseTypesDirty) {
          applyExpenseTypeMappings(
            expenseTypes,
            nextBundle.expenseTypeMappings,
            buildAvailableExpenseModes(shipmentModeChoices),
          );
        }
      }
      toast.success(
        syncRes.message ||
          `Synced ${syncRes.ledgerCount} ledgers and ${syncRes.voucherTypeCount} voucher types.`,
      );
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSyncingTally(false);
    }
  };

  const applyLoadedCompany = (company: TallyLoadedCompany) => {
    setSettingsForm((prev) => ({
      ...prev,
      tallyCompanyName: company.name,
      tallyCompanyGuid: company.guid,
    }));
    toast.info(`Selected Tally company "${company.name}". Click Save Settings to lock.`);
  };

  const handleUseCurrentlyOpenCompany = async () => {
    if (!canEdit) return;
    setPickingCompany(true);
    try {
      const conn = await tallyService.testConnection(
        settingsForm.serverUrl,
        settingsForm.readTimeoutSec,
      );
      const companiesList = conn.loadedCompanies ?? [];
      setLoadedCompanies(companiesList);
      if (!conn.connected || companiesList.length === 0) {
        toast.error(conn.message || 'No open company detected in Tally Prime.');
        return;
      }
      if (companiesList.length === 1) {
        applyLoadedCompany(companiesList[0]!);
      } else {
        toast.info(
          `Found ${companiesList.length} open companies in Tally. Click the desired company under "Loaded in Tally" below, then click Save Settings.`,
        );
      }
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setPickingCompany(false);
    }
  };

  const handleSaveSettings = async () => {
    if (!canEdit) return;
    setSavingSettings(true);
    try {
      const saved = await tallyService.saveSettings({
        ...settingsForm,
        livePushEnabled: isAdmin ? settingsForm.livePushEnabled : savedSettings.livePushEnabled,
      });
      const normalized = settingsToInput(saved);
      setSettingsForm(normalized);
      setSavedSettings(normalized);
      if (saved.lastSyncedAt) {
        setLastSyncedAt(saved.lastSyncedAt);
      }
      toast.success('Tally settings saved.');
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingSettings(false);
    }
  };

  const handleAutoSuggest = () => {
    if (!canEdit || cachedMasters.ledgers.length === 0) return;

    let suggestedCount = 0;
    const nextSup = { ...supplierDraft };
    for (const row of supplierRows) {
      if ((nextSup[row.supplierId] ?? '').trim() !== '') continue;
      const match = suggestLedgerMatch(
        [row.supplierName, row.supplierShortName],
        cachedMasters.ledgers,
      );
      if (match) {
        nextSup[row.supplierId] = match;
        suggestedCount += 1;
      }
    }

    const nextCat = { ...categoryDraft };
    for (const cat of categories) {
      if ((nextCat[cat] ?? '').trim() !== '') continue;
      const match = suggestLedgerMatch([cat], cachedMasters.ledgers);
      if (match) {
        nextCat[cat] = match;
        suggestedCount += 1;
      }
    }

    setSupplierDraft(nextSup);
    setCategoryDraft(nextCat);
    if (suggestedCount > 0) {
      toast.info(
        `Populated ${suggestedCount} draft match${suggestedCount === 1 ? '' : 'es'}. Review and click Save Mappings to persist.`,
      );
    } else {
      toast.info('No new unmapped ledger matches found in synced Tally cache.');
    }
  };

  const handleAddCategory = () => {
    const trimmed = newCategoryName.trim();
    if (!trimmed) return;
    const existing = categories.find((c) => c.toLowerCase() === trimmed.toLowerCase());
    if (existing) {
      setNewCategoryName('');
      return;
    }
    setCategories((prev) => [...prev, trimmed]);
    setCategoryDraft((prev) => ({ ...prev, [trimmed]: prev[trimmed] ?? '' }));
    setNewCategoryName('');
  };

  const handleSaveMappings = async () => {
    if (!canEdit) return;
    setSavingMappings(true);
    try {
      const payload = {
        supplierMappings: supplierRows.map((r) => ({
          supplierId: r.supplierId,
          tallyLedgerName: (supplierDraft[r.supplierId] ?? '').trim(),
        })),
        categoryMappings: categories.map((cat) => ({
          goodsCategory: cat,
          tallyPurchaseLedger: (categoryDraft[cat] ?? '').trim(),
        })),
      };
      const saved = await tallyService.saveMappings(payload);
      applyMappingsBundle(saved, categories);
      toast.success('Tally supplier & category mappings saved.');
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingMappings(false);
    }
  };

  const handleAutoSuggestServiceProviders = () => {
    if (!canEdit || cachedMasters.ledgers.length === 0) return;
    const creditorLedgers = cachedMasters.ledgers.filter((l) =>
      /creditor/i.test(l.parentGroup || ''),
    );
    const pool = creditorLedgers.length > 0 ? creditorLedgers : cachedMasters.ledgers;

    let suggestedCount = 0;
    const next = { ...serviceProviderDraft };
    for (const row of serviceProviderRows) {
      const current = next[row.serviceProviderId] ?? {
        tallyLedgerName: '',
        lineRefSource: 'INHERIT',
        tdsLedger: '',
        narrationTemplate: '',
      };
      if (current.tallyLedgerName.trim() !== '') continue;
      const match = suggestLedgerMatch([row.name], pool);
      if (match) {
        next[row.serviceProviderId] = {
          ...current,
          tallyLedgerName: match,
        };
        suggestedCount += 1;
      }
    }

    setServiceProviderDraft(next);
    if (suggestedCount > 0) {
      toast.info(
        `Populated ${suggestedCount} draft creditor match${suggestedCount === 1 ? '' : 'es'}. Review and click Save Service Provider Mappings to persist.`,
      );
    } else {
      toast.info('No new unmapped creditor matches found in synced Tally cache.');
    }
  };

  const handleSaveServiceProviderMappings = async () => {
    if (!canEdit || !expenseMappingsLoaded) return;
    for (const row of serviceProviderRows) {
      const d = serviceProviderDraft[row.serviceProviderId];
      if (!d) continue;
      const ledger = (d.tallyLedgerName ?? '').trim();
      const lineRefSource = d.lineRefSource || 'INHERIT';
      const tdsLedger = (d.tdsLedger ?? '').trim();
      const narrationTemplate = (d.narrationTemplate ?? '').trim();
      if (!ledger && (lineRefSource !== 'INHERIT' || tdsLedger !== '' || narrationTemplate !== '')) {
        toast.error(
          `Select a Tally Ledger for "${row.name}" before saving per-provider overrides.`,
        );
        return;
      }
    }
    setSavingServiceProviders(true);
    try {
      const payload = {
        serviceProviderMappings: serviceProviderRows.map((row) => {
          const d = serviceProviderDraft[row.serviceProviderId];
          return {
            serviceProviderId: row.serviceProviderId,
            tallyLedgerName: (d?.tallyLedgerName ?? '').trim(),
            lineRefSource: d?.lineRefSource || 'INHERIT',
            tdsLedger: (d?.tdsLedger ?? '').trim(),
            narrationTemplate: (d?.narrationTemplate ?? '').trim(),
          };
        }),
        expenseTypeMappings: [],
      };
      const saved = await tallyService.saveExpenseMappings(payload);
      const nextSpMappings = saved.serviceProviderMappings ?? [];
      setSavedExpenseMappings((prev) => ({
        ...prev,
        serviceProviderMappings: nextSpMappings,
      }));
      applyServiceProviderMappings(serviceProviders, nextSpMappings);
      toast.success('Service provider Tally mappings saved.');
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingServiceProviders(false);
    }
  };

  const handleAutoSuggestExpenseTypes = () => {
    if (!canEdit || cachedMasters.ledgers.length === 0) return;
    const directExpenseLedgers = cachedMasters.ledgers.filter((l) =>
      normalizeName(l.parentGroup).includes('direct expense'),
    );
    const anyExpenseLedgers = cachedMasters.ledgers.filter((l) =>
      normalizeName(l.parentGroup).includes('expense'),
    );
    const primaryPool =
      directExpenseLedgers.length > 0
        ? directExpenseLedgers
        : anyExpenseLedgers.length > 0
          ? anyExpenseLedgers
          : cachedMasters.ledgers;

    const findExpenseMatch = (candidates: string[]) => {
      const m = suggestLedgerMatch(candidates, primaryPool);
      if (m) return m;
      if (primaryPool === directExpenseLedgers && anyExpenseLedgers.length > 0) {
        return suggestLedgerMatch(candidates, anyExpenseLedgers);
      }
      return '';
    };

    const findModeExpenseMatch = (candidates: string[], shipmentMode: string) => {
      const escapedMode = shipmentMode.trim().replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
      const modePattern = new RegExp(`(?:^|[^a-z0-9])${escapedMode}(?:$|[^a-z0-9])`, 'i');
      const directModePool = directExpenseLedgers.filter((l) => modePattern.test(l.name));
      if (directModePool.length > 0) {
        const m = suggestLedgerMatch(candidates, directModePool);
        if (m) return m;
      }
      const anyModePool = anyExpenseLedgers.filter((l) => modePattern.test(l.name));
      if (anyModePool.length > 0) {
        const m = suggestLedgerMatch(candidates, anyModePool);
        if (m) return m;
      }
      if (directExpenseLedgers.length === 0 && anyExpenseLedgers.length === 0) {
        return suggestLedgerMatch(
          candidates,
          cachedMasters.ledgers.filter((l) => modePattern.test(l.name)),
        );
      }
      return '';
    };

    let suggestedCount = 0;
    const next = { ...expenseTypeDraft };
    for (const row of expenseTypeRows) {
      const group = next[row.expenseTypeId] ?? {
        defaultLedger: '',
        defaultNarrationLabel: '',
        overrides: [],
      };
      let defaultLedger = group.defaultLedger;
      if (!defaultLedger.trim()) {
        const match = findExpenseMatch([row.name]);
        if (match) {
          defaultLedger = match;
          suggestedCount += 1;
        }
      }
      const nextOverrides = group.overrides.map((ov) => {
        if (ov.tallyExpenseLedger.trim() || !ov.shipmentMode.trim()) return ov;
        const match = findModeExpenseMatch(
          [`${row.name}-${ov.shipmentMode}`, `${row.name} ${ov.shipmentMode}`],
          ov.shipmentMode,
        );
        if (match) {
          suggestedCount += 1;
          return { ...ov, tallyExpenseLedger: match };
        }
        return ov;
      });
      next[row.expenseTypeId] = {
        ...group,
        defaultLedger,
        overrides: nextOverrides,
      };
    }

    setExpenseTypeDraft(next);
    if (suggestedCount > 0) {
      toast.info(
        `Populated ${suggestedCount} draft expense ledger match${suggestedCount === 1 ? '' : 'es'}. Review and click Save Expense Type Mappings to persist.`,
      );
    } else {
      toast.info('No new unmapped Direct Expenses matches found in synced Tally cache.');
    }
  };

  const handleSaveExpenseTypeMappings = async () => {
    if (!canEdit || !expenseMappingsLoaded) return;
    const savedKeys = new Set(
      (savedExpenseMappings.expenseTypeMappings ?? []).map(
        (m) => `${m.expenseTypeId}::${normalizeName(m.shipmentMode)}`,
      ),
    );
    const activeEntries: TallyExpenseTypeMappingInput[] = [];
    const emittedKeys = new Set<string>();

    for (const row of expenseTypeRows) {
      const group = expenseTypeDraft[row.expenseTypeId];
      if (!group) continue;
      if (!group.defaultLedger.trim() && group.defaultNarrationLabel.trim()) {
        toast.error(
          `Select a Tally Expense Ledger for "${row.name}" before saving a narration label.`,
        );
        return;
      }
      if (group.defaultLedger.trim()) {
        const key = `${row.expenseTypeId}::`;
        emittedKeys.add(key);
        activeEntries.push({
          expenseTypeId: row.expenseTypeId,
          shipmentMode: '',
          tallyExpenseLedger: group.defaultLedger.trim(),
          narrationLabel: group.defaultNarrationLabel.trim(),
        });
      }
      for (const ov of group.overrides) {
        const mode = ov.shipmentMode.trim();
        if (!mode) {
          toast.error(`Select a shipment mode for the override on "${row.name}", or remove it.`);
          return;
        }
        const key = `${row.expenseTypeId}::${normalizeName(mode)}`;
        if (emittedKeys.has(key)) {
          toast.error(`Duplicate "${mode}" mode override on "${row.name}".`);
          return;
        }
        const ledger = ov.tallyExpenseLedger.trim();
        if (!ledger) {
          if (!savedKeys.has(key)) {
            toast.error(
              `Select a Tally Expense Ledger for the "${mode}" override on "${row.name}", or remove the override row before saving.`,
            );
            return;
          }
          continue;
        }
        emittedKeys.add(key);
        activeEntries.push({
          expenseTypeId: row.expenseTypeId,
          shipmentMode: mode,
          tallyExpenseLedger: ledger,
          narrationLabel: ov.narrationLabel.trim(),
        });
      }
    }

    // Emit explicit empty-ledger deletes for any previously saved mappings that were removed or cleared
    for (const saved of savedExpenseMappings.expenseTypeMappings ?? []) {
      const key = `${saved.expenseTypeId}::${normalizeName(saved.shipmentMode)}`;
      if (!emittedKeys.has(key)) {
        activeEntries.push({
          expenseTypeId: saved.expenseTypeId,
          shipmentMode: saved.shipmentMode,
          tallyExpenseLedger: '',
          narrationLabel: '',
        });
      }
    }

    setSavingExpenseTypes(true);
    try {
      const saved = await tallyService.saveExpenseMappings({
        serviceProviderMappings: [],
        expenseTypeMappings: activeEntries,
      });
      const nextEtMappings = saved.expenseTypeMappings ?? [];
      setSavedExpenseMappings((prev) => ({
        ...prev,
        expenseTypeMappings: nextEtMappings,
      }));
      applyExpenseTypeMappings(
        expenseTypes,
        nextEtMappings,
        buildAvailableExpenseModes(shipmentModeChoices),
      );
      toast.success('Expense type Tally mappings saved.');
    } catch (err) {
      if (isWaitingForCompanySwitchError(err)) {
        setWaitingForCompanySwitch(true);
      }
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingExpenseTypes(false);
    }
  };

  const showWaitingBanner =
    (isSwitching && pushInProgressDuringSwitch) || waitingForCompanySwitch;

  if (loading) {
    return <LoadingState label="Loading Tally Name Mapping & settings..." />;
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title="Tally Name Mapping & Settings"
        description="Configure Tally Prime connectivity, company GUID lock, default voucher/duty ledgers, and supplier/category mappings."
        badge={
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={settingsForm.livePushEnabled ? 'success' : 'secondary'}>
              {settingsForm.livePushEnabled
                ? 'Live Push Enabled (Phase 1b)'
                : 'XML Export Mode (Phase 1a)'}
            </Badge>
            {lastSyncedAt && (
              <Badge variant="outline" className="font-mono text-[11px]">
                Synced: {lastSyncedAt}
              </Badge>
            )}
          </div>
        }
      />

      {showWaitingBanner && (
        <StatusBanner
          variant="warning"
          title="Waiting for Tally push to finish"
          description="Company database switch is synchronized with active Tally push operations."
        />
      )}

      {loadError && (
        <StatusBanner
          variant="destructive"
          title="Failed to load Tally configuration"
          description={loadError}
          action={
            <Button type="button" size="sm" variant="outline" onClick={() => void loadAll()}>
              Retry
            </Button>
          }
        />
      )}

      {!canEdit && (
        <StatusBanner
          variant="info"
          title="Read-only view"
          description="Editing Tally settings, syncing masters, and saving mappings require the tally.push permission."
        />
      )}

      <Tabs defaultValue="mappings" className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <TabsList>
            <TabsTrigger value="mappings">Settings &amp; Mappings</TabsTrigger>
            <TabsTrigger value="service-providers">Service Providers</TabsTrigger>
            <TabsTrigger value="expense-types">Expense Types</TabsTrigger>
            <TabsTrigger value="audit-log">Push History / Audit Log</TabsTrigger>
          </TabsList>
          {canEdit && typeof tallyService?.suggestUnmappedMappings === 'function' && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setAiMapDialogOpen(true)}
              className="gap-1.5"
            >
              <Sparkles className="h-3.5 w-3.5 text-primary" />
              AI Auto-Map Unmapped
            </Button>
          )}
        </div>

        <TabsContent value="mappings" className="space-y-6">
          {/* Card 1: Connection & Company Lock */}
          <Card>
            <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
              <div>
                <CardTitle className="flex items-center gap-2">
                  <Wifi className="h-4 w-4 text-primary" />
                  Connection &amp; Company Lock
                </CardTitle>
                <CardDescription>
                  Connect to Tally Prime XML-over-HTTP on loopback or your private LAN and lock to a specific company GUID.
                </CardDescription>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => void handleTestAndSync()}
                  disabled={!canEdit || syncingTally}
                  className="gap-1.5"
                >
                  {syncingTally ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <RefreshCw className="h-4 w-4" />
                  )}
                  Test &amp; Sync from Tally
                </Button>
                <Button
                  type="button"
                  variant="secondary"
                  onClick={() => void handleUseCurrentlyOpenCompany()}
                  disabled={!canEdit || pickingCompany}
                  className="gap-1.5"
                >
                  {pickingCompany ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <Building2 className="h-4 w-4" />
                  )}
                  Use Currently Open Tally Company
                </Button>
              </div>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="grid gap-4 md:grid-cols-3">
                <div className="space-y-1.5 md:col-span-1">
                  <Label htmlFor="tally-server-url">Tally Server URL</Label>
                  <Input
                    id="tally-server-url"
                    value={settingsForm.serverUrl}
                    onChange={(e) =>
                      setSettingsForm((prev) => ({ ...prev, serverUrl: e.target.value }))
                    }
                    placeholder="http://localhost:9000"
                    disabled={!canEdit}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="tally-read-timeout">Read Timeout (sec)</Label>
                  <Input
                    id="tally-read-timeout"
                    type="number"
                    min={1}
                    max={120}
                    value={settingsForm.readTimeoutSec}
                    onChange={(e) =>
                      setSettingsForm((prev) => ({
                        ...prev,
                        readTimeoutSec: Number(e.target.value) || 10,
                      }))
                    }
                    disabled={!canEdit}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="tally-write-timeout">Write Timeout (sec)</Label>
                  <Input
                    id="tally-write-timeout"
                    type="number"
                    min={1}
                    max={120}
                    value={settingsForm.writeTimeoutSec}
                    onChange={(e) =>
                      setSettingsForm((prev) => ({
                        ...prev,
                        writeTimeoutSec: Number(e.target.value) || 15,
                      }))
                    }
                    disabled={!canEdit}
                  />
                </div>
              </div>

              <p className="text-xs text-muted-foreground">
                In TallyPrime, enable the server on port 9000 under Help (F1) &gt; Settings &gt; Connectivity. If Tally runs on another PC, use that PC&apos;s LAN IP and allow port 9000 in its firewall.
              </p>

              {loadedCompanies.length > 0 && (() => {
                const configuredGuid = normalizeName(settingsForm.tallyCompanyGuid);
                const configuredName = normalizeName(settingsForm.tallyCompanyName);
                const hasConfiguredCompany = configuredGuid !== '' || configuredName !== '';
                const matchesLoaded = loadedCompanies.some((co) =>
                  configuredGuid !== ''
                    ? normalizeName(co.guid) === configuredGuid
                    : normalizeName(co.name) === configuredName,
                );
                return (
                  <div className="space-y-2 rounded-md border border-border bg-muted/30 p-2.5 text-xs">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">Loaded in Tally:</span>
                      {loadedCompanies.map((co) => (
                        <Button
                          key={co.guid || co.name}
                          type="button"
                          size="sm"
                          variant={
                            configuredGuid !== '' && normalizeName(co.guid) === configuredGuid
                              ? 'default'
                              : 'outline'
                          }
                          onClick={() => applyLoadedCompany(co)}
                          disabled={!canEdit}
                          className="h-7 text-xs"
                        >
                          {co.name}
                        </Button>
                      ))}
                    </div>
                    {hasConfiguredCompany && !matchesLoaded && (
                      <p className="text-[11px] text-warning flex items-center gap-1">
                        <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                        Configured company is not currently open in Tally. Open it in TallyPrime, or click a loaded company above and click Save Settings.
                      </p>
                    )}
                  </div>
                );
              })()}

              <div className="grid gap-4 md:grid-cols-3">
                <div className="space-y-1.5">
                  <Label htmlFor="tally-company-name">Locked Tally Company Name</Label>
                  <Input
                    id="tally-company-name"
                    value={settingsForm.tallyCompanyName}
                    onChange={(e) =>
                      setSettingsForm((prev) => ({ ...prev, tallyCompanyName: e.target.value }))
                    }
                    placeholder="Select via Use Currently Open Tally Company"
                    disabled={!canEdit}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="tally-company-guid">Locked Tally Company GUID</Label>
                  <Input
                    id="tally-company-guid"
                    value={settingsForm.tallyCompanyGuid}
                    onChange={(e) =>
                      setSettingsForm((prev) => ({ ...prev, tallyCompanyGuid: e.target.value }))
                    }
                    placeholder="Company GUID"
                    className="font-mono text-xs"
                    disabled={!canEdit}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="tally-lock-date">Books Lock Date (YYYY-MM-DD)</Label>
                  <Input
                    id="tally-lock-date"
                    type="date"
                    value={settingsForm.tallyLockDate}
                    onChange={(e) =>
                      setSettingsForm((prev) => ({ ...prev, tallyLockDate: e.target.value }))
                    }
                    disabled={!canEdit}
                  />
                </div>
              </div>

              <div className="flex flex-col gap-3 rounded-md border border-border bg-muted/20 p-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="space-y-0.5">
                  <Label htmlFor="tally-live-push-toggle" className="text-sm font-medium">
                    Enable Live Push (Phase 1b)
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    {isAdmin
                      ? 'When disabled, only offline XML export (Phase 1a) is permitted.'
                      : 'Only an Administrator can enable or disable live Tally push.'}
                  </p>
                </div>
                <Switch
                  id="tally-live-push-toggle"
                  aria-label="Enable Live Push (Phase 1b)"
                  checked={settingsForm.livePushEnabled}
                  disabled={!canEdit || !isAdmin}
                  onCheckedChange={(checked) =>
                    setSettingsForm((prev) => ({ ...prev, livePushEnabled: checked }))
                  }
                />
              </div>

              <div className="flex flex-col gap-3 rounded-md border border-border bg-muted/20 p-3 sm:flex-row sm:items-center sm:justify-between">
                <div className="space-y-0.5">
                  <Label htmlFor="tally-require-delivery" className="text-sm font-medium">
                    Require delivery done before Ready / Push
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    When enabled, shipments must reach Delivered / Delivery Done before appearing as Ready in Tally Push.
                  </p>
                </div>
                <Switch
                  id="tally-require-delivery"
                  aria-label="Require delivery done before Ready / Push"
                  checked={settingsForm.requireDeliveryForPush}
                  disabled={!canEdit}
                  onCheckedChange={(checked) =>
                    setSettingsForm((prev) => ({ ...prev, requireDeliveryForPush: checked }))
                  }
                />
              </div>

              <div className="flex items-center justify-between gap-4 rounded-md border border-border bg-muted/20 p-3">
                <div className="space-y-0.5">
                  <Label htmlFor="tally-live-duplicate-check-toggle" className="text-sm font-medium">
                    Enable Live Tally Duplicate Check (Check 5)
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    When enabled, scans existing vouchers in Tally Prime for duplicates before pushing. Disable if full-FY voucher scans time out on large companies (local push lock and bill-wise checks remain active).
                  </p>
                </div>
                <Switch
                  id="tally-live-duplicate-check-toggle"
                  aria-label="Enable Live Tally Duplicate Check (Check 5)"
                  checked={settingsForm.liveDuplicateCheckEnabled}
                  disabled={!canEdit}
                  onCheckedChange={(checked) =>
                    setSettingsForm((prev) => ({ ...prev, liveDuplicateCheckEnabled: checked }))
                  }
                />
              </div>

              <div className="flex items-center justify-between gap-4 rounded-md border border-border bg-muted/20 p-3">
                <div className="space-y-0.5">
                  <Label htmlFor="tally-ai-firewall-toggle" className="text-sm font-medium">
                    Enable Compliance &amp; AI Firewall (Check 6)
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    When enabled, runs pre-push deterministic GST/TDS compliance checks and shows the AI Compliance Firewall panel in voucher previews.
                  </p>
                </div>
                <Switch
                  id="tally-ai-firewall-toggle"
                  aria-label="Enable Compliance & AI Firewall (Check 6)"
                  checked={settingsForm.aiFirewallEnabled}
                  disabled={!canEdit}
                  onCheckedChange={(checked) =>
                    setSettingsForm((prev) => ({ ...prev, aiFirewallEnabled: checked }))
                  }
                />
              </div>

              <div className="flex items-center justify-between gap-4 rounded-md border border-border bg-muted/20 p-3">
                <div className="space-y-0.5">
                  <Label htmlFor="tally-ai-strict-block" className="text-sm font-medium">
                    Strict-block HIGH_RISK AI Firewall findings (Check 6)
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    By default, Check 6 findings warn and allow push. Enable to block live push until unacknowledged HIGH_RISK findings are acknowledged with a reason.
                  </p>
                </div>
                <Switch
                  id="tally-ai-strict-block"
                  aria-label="Strict-block HIGH_RISK AI Firewall findings"
                  checked={settingsForm.aiFirewallStrictBlock}
                  disabled={!canEdit || !settingsForm.aiFirewallEnabled}
                  onCheckedChange={(checked) =>
                    setSettingsForm((prev) => ({ ...prev, aiFirewallStrictBlock: checked }))
                  }
                />
              </div>

              <div className="flex justify-end">
                <Button
                  type="button"
                  onClick={() => void handleSaveSettings()}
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

          {/* Card 2: Voucher Types, Ref Types & Default Ledgers */}
          <Card>
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Link2 className="h-4 w-4 text-primary" />
                Voucher Types, Ref Types &amp; Default Ledgers
              </CardTitle>
              <CardDescription>
                Map Tally voucher types, bill-wise reference types, and default accounting ledgers from the synced Tally cache.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              {hasManualVoucherTypeWarning && (
                <StatusBanner
                  variant="warning"
                  title="Manual voucher numbering detected"
                  description="One or more selected Voucher Types use Manual numbering in Tally. Enter a Voucher Number in the Voucher Preview dialog before pushing or exporting XML."
                />
              )}

              <div className="grid gap-4 md:grid-cols-2">
                <div className="space-y-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <Label htmlFor="tally-invoice-vtype">Invoice Entry Voucher Type</Label>
                    {invoiceVtMaster?.numberingMethod?.trim().toLowerCase() === 'manual' && (
                      <Badge variant="warning">Manual Numbering</Badge>
                    )}
                  </div>
                  <MasterSelectorField
                    id="tally-invoice-vtype"
                    ariaLabel="Invoice Entry Voucher Type"
                    value={settingsForm.invoiceVoucherType}
                    onChange={(v) =>
                      setSettingsForm((prev) => ({ ...prev, invoiceVoucherType: v }))
                    }
                    options={voucherTypeOptions}
                    placeholder="Purchase"
                    disabled={!canEdit}
                  />
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <Label htmlFor="tally-boe-vtype">BOE Entry Voucher Type</Label>
                    {boeVtMaster?.numberingMethod?.trim().toLowerCase() === 'manual' && (
                      <Badge variant="warning">Manual Numbering</Badge>
                    )}
                  </div>
                  <MasterSelectorField
                    id="tally-boe-vtype"
                    ariaLabel="BOE Entry Voucher Type"
                    value={settingsForm.boeVoucherType}
                    onChange={(v) =>
                      setSettingsForm((prev) => ({ ...prev, boeVoucherType: v }))
                    }
                    options={voucherTypeOptions}
                    placeholder="Import Purchases"
                    disabled={!canEdit}
                  />
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="tally-default-purchase-ledger">Default Purchase Ledger</Label>
                  <MasterSelectorField
                    id="tally-default-purchase-ledger"
                    ariaLabel="Default Purchase Ledger"
                    value={settingsForm.defaultPurchaseLedger}
                    onChange={(v) =>
                      setSettingsForm((prev) => ({ ...prev, defaultPurchaseLedger: v }))
                    }
                    options={ledgerOptions}
                    placeholder="Raw Materials - Imported"
                    disabled={!canEdit}
                  />
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="tally-igst-ledger">IGST Receivable Ledger</Label>
                  <MasterSelectorField
                    id="tally-igst-ledger"
                    ariaLabel="IGST Receivable Ledger"
                    value={settingsForm.igstLedger}
                    onChange={(v) => setSettingsForm((prev) => ({ ...prev, igstLedger: v }))}
                    options={ledgerOptions}
                    placeholder="IGST Receivable (IMPORT)"
                    disabled={!canEdit}
                  />
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="tally-customs-duty-ledger">Customs Duty Paid Ledger</Label>
                  <MasterSelectorField
                    id="tally-customs-duty-ledger"
                    ariaLabel="Customs Duty Paid Ledger"
                    value={settingsForm.customsDutyLedger}
                    onChange={(v) =>
                      setSettingsForm((prev) => ({ ...prev, customsDutyLedger: v }))
                    }
                    options={ledgerOptions}
                    placeholder="Customs Duty Paid(Raw Matl)"
                    disabled={!canEdit}
                  />
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <Label htmlFor="tally-customs-advance-ledger">Customs Duty Advance Ledger</Label>
                    {customsAdvanceBillwiseOff && (
                      <Badge variant="warning">Bill-wise Off in Tally</Badge>
                    )}
                  </div>
                  <MasterSelectorField
                    id="tally-customs-advance-ledger"
                    ariaLabel="Customs Duty Advance Ledger"
                    value={settingsForm.customsAdvanceLedger}
                    onChange={(v) =>
                      setSettingsForm((prev) => ({ ...prev, customsAdvanceLedger: v }))
                    }
                    options={ledgerOptions}
                    placeholder="Customs Duty Advance"
                    disabled={!canEdit}
                  />
                  {customsAdvanceBillwiseOff && (
                    <p className="text-[11px] text-warning flex items-center gap-1">
                      <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                      Bill-wise tracking is disabled in Tally for this ledger; BILLALLOCATIONS.LIST will not be emitted in XML.
                    </p>
                  )}
                </div>
              </div>

              <div className="grid gap-4 md:grid-cols-3">
                <div className="space-y-1.5">
                  <Label htmlFor="tally-invoice-ref-type">Invoice Supplier Ref Type</Label>
                  <Select
                    value={settingsForm.invoiceSupplierRefType}
                    onValueChange={(v) =>
                      setSettingsForm((prev) => ({ ...prev, invoiceSupplierRefType: v }))
                    }
                    disabled={!canEdit}
                  >
                    <SelectTrigger
                      id="tally-invoice-ref-type"
                      aria-label="Invoice Supplier Ref Type"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="New Ref">New Ref</SelectItem>
                      <SelectItem value="Agst Ref">Agst Ref</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="tally-boe-ref-type">BOE Advance Ref Type</Label>
                  <Select
                    value={settingsForm.boeAdvanceRefType}
                    onValueChange={(v) =>
                      setSettingsForm((prev) => ({ ...prev, boeAdvanceRefType: v }))
                    }
                    disabled={!canEdit}
                  >
                    <SelectTrigger id="tally-boe-ref-type" aria-label="BOE Advance Ref Type">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="New Ref">New Ref</SelectItem>
                      <SelectItem value="Agst Ref">Agst Ref</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="tally-boe-ref-prefix">BOE Ref Prefix</Label>
                  <Input
                    id="tally-boe-ref-prefix"
                    value={settingsForm.boeRefPrefix}
                    onChange={(e) =>
                      setSettingsForm((prev) => ({ ...prev, boeRefPrefix: e.target.value }))
                    }
                    placeholder="Optional prefix (e.g. BOE-)"
                    disabled={!canEdit}
                  />
                </div>
              </div>

              <div className="flex justify-end">
                <Button
                  type="button"
                  onClick={() => void handleSaveSettings()}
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

          {/* Card 3: Expense Voucher Settings */}
          <TallyExpenseSettingsCard
            settingsForm={settingsForm}
            setSettingsForm={setSettingsForm}
            cachedMasters={cachedMasters}
            ledgerOptions={ledgerOptions}
            canEdit={canEdit}
            savingSettings={savingSettings}
            onSaveSettings={() => void handleSaveSettings()}
          />

          {/* Card 4: Supplier & Goods Category Mapping Tables */}
          <Card>
            <CardHeader className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
              <div>
                <CardTitle>Supplier &amp; Goods Category Ledger Mappings</CardTitle>
                <CardDescription>
                  Map each Import Manager supplier to its exact Tally Party Ledger and each Goods Category to a Purchase Ledger.
                </CardDescription>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {mappingsDirty && (
                  <Badge variant="warning">Unsaved mapping changes</Badge>
                )}
                <Button
                  type="button"
                  variant="outline"
                  onClick={handleAutoSuggest}
                  disabled={!canEdit || cachedMasters.ledgers.length === 0}
                  className="gap-1.5"
                >
                  <Sparkles className="h-4 w-4" />
                  Auto-Suggest Matches
                </Button>
                <Button
                  type="button"
                  onClick={() => void handleSaveMappings()}
                  disabled={!canEdit || savingMappings}
                  className="gap-1.5"
                >
                  {savingMappings ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <Save className="h-4 w-4" />
                  )}
                  Save Mappings
                </Button>
              </div>
            </CardHeader>
            <CardContent className="space-y-6">
              {/* Supplier -> Tally Party Ledger Table */}
              <div className="space-y-2">
                <h3 className="text-sm font-semibold">Supplier &rarr; Tally Party Ledger</h3>
                <div className="rounded-md border border-border overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Supplier</TableHead>
                        <TableHead className="min-w-[260px]">Tally Party Ledger</TableHead>
                        <TableHead>Bill-wise Status</TableHead>
                        <TableHead>Last Updated</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {supplierRows.length === 0 ? (
                        <TableRow>
                          <TableCell colSpan={4} className="text-center text-xs text-muted-foreground py-6">
                            No suppliers registered yet.
                          </TableCell>
                        </TableRow>
                      ) : (
                        supplierRows.map((row) => {
                          const draftLedger = supplierDraft[row.supplierId] ?? '';
                          const cached = findCachedLedger(cachedMasters.ledgers, draftLedger);
                          const isBillwiseOn = cached
                            ? cached.isBillwiseOn
                            : normalizeName(draftLedger) === normalizeName(row.savedLedger)
                              ? row.savedIsBillwiseOn
                              : undefined;
                          return (
                            <TableRow key={row.supplierId}>
                              <TableCell>
                                <div className="font-medium text-sm">{row.supplierName}</div>
                                {row.supplierShortName && (
                                  <div className="text-xs text-muted-foreground">
                                    Short: {row.supplierShortName}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell>
                                <MasterSelectorField
                                  ariaLabel={`Tally ledger for ${row.supplierName}`}
                                  value={draftLedger}
                                  onChange={(val) =>
                                    setSupplierDraft((prev) => ({
                                      ...prev,
                                      [row.supplierId]: val,
                                    }))
                                  }
                                  options={ledgerOptions}
                                  placeholder="Select Tally Party Ledger..."
                                  disabled={!canEdit}
                                  allowClear
                                />
                              </TableCell>
                              <TableCell>
                                {!draftLedger.trim() ? (
                                  <Badge variant="outline">Unmapped</Badge>
                                ) : isBillwiseOn === false ? (
                                  <Badge variant="warning">Non-Bill-Wise in Tally</Badge>
                                ) : isBillwiseOn === true ? (
                                  <Badge variant="success" className="gap-1">
                                    <CheckCircle2 className="h-3 w-3" />
                                    Bill-wise On
                                  </Badge>
                                ) : (
                                  <Badge variant="outline">Not in synced cache</Badge>
                                )}
                              </TableCell>
                              <TableCell className="text-xs text-muted-foreground">
                                {row.updatedAt ? `${row.updatedAt} (${row.updatedBy})` : '—'}
                              </TableCell>
                            </TableRow>
                          );
                        })
                      )}
                    </TableBody>
                  </Table>
                </div>
              </div>

              {/* Goods Category -> Tally Purchase Ledger Table */}
              <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h3 className="text-sm font-semibold">
                    Goods Category &rarr; Tally Purchase Ledger
                  </h3>
                  <div className="flex items-center gap-2">
                    <Input
                      value={newCategoryName}
                      onChange={(e) => setNewCategoryName(e.target.value)}
                      placeholder="Add goods category..."
                      aria-label="New goods category"
                      className="h-8 w-48 text-xs"
                      disabled={!canEdit}
                    />
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={handleAddCategory}
                      disabled={!canEdit || !newCategoryName.trim()}
                      className="h-8 gap-1 text-xs"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      Add
                    </Button>
                  </div>
                </div>
                <div className="rounded-md border border-border overflow-x-auto">
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Goods Category</TableHead>
                        <TableHead className="min-w-[260px]">Tally Purchase Ledger</TableHead>
                        <TableHead>Fallback</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {categories.map((cat) => {
                        const val = categoryDraft[cat] ?? '';
                        return (
                          <TableRow key={cat}>
                            <TableCell className="font-medium text-sm">{cat}</TableCell>
                            <TableCell>
                              <MasterSelectorField
                                ariaLabel={`Tally purchase ledger for ${cat}`}
                                value={val}
                                onChange={(nextVal) =>
                                  setCategoryDraft((prev) => ({ ...prev, [cat]: nextVal }))
                                }
                                options={ledgerOptions}
                                placeholder={`Default (${settingsForm.defaultPurchaseLedger})`}
                                disabled={!canEdit}
                                allowClear
                              />
                            </TableCell>
                            <TableCell className="text-xs text-muted-foreground">
                              {val.trim()
                                ? 'Explicit category mapping'
                                : `Uses ${settingsForm.defaultPurchaseLedger || 'Default Purchase Ledger'}`}
                            </TableCell>
                          </TableRow>
                        );
                      })}
                    </TableBody>
                  </Table>
                </div>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="service-providers">
          <TallyServiceProvidersTab
            rows={serviceProviderRows}
            draft={serviceProviderDraft}
            setDraft={setServiceProviderDraft}
            cachedMasters={cachedMasters}
            defaultTdsLedger={settingsForm.expenseTdsLedger}
            canEdit={canEdit}
            canSave={expenseMappingsLoaded}
            saving={savingServiceProviders}
            dirty={serviceProvidersDirty}
            onAutoSuggest={handleAutoSuggestServiceProviders}
            onSave={() => void handleSaveServiceProviderMappings()}
          />
        </TabsContent>

        <TabsContent value="expense-types">
          <TallyExpenseTypesTab
            rows={expenseTypeRows}
            draft={expenseTypeDraft}
            setDraft={setExpenseTypeDraft}
            cachedMasters={cachedMasters}
            shipmentModeChoices={shipmentModeChoices}
            canEdit={canEdit}
            canSave={expenseMappingsLoaded}
            saving={savingExpenseTypes}
            dirty={expenseTypesDirty}
            onAutoSuggest={handleAutoSuggestExpenseTypes}
            onSave={() => void handleSaveExpenseTypeMappings()}
          />
        </TabsContent>

        <TabsContent value="audit-log">
          <TallyAuditLogTab
            onCompanySwitchWaitDetected={() => setWaitingForCompanySwitch(true)}
          />
        </TabsContent>
      </Tabs>

      <TallyAIMappingDialog
        open={aiMapDialogOpen}
        onOpenChange={setAiMapDialogOpen}
        onApplied={() => void loadAll()}
      />
    </div>
  );
}
