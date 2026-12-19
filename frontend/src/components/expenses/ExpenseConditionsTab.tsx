import * as React from 'react';
import { Link } from 'react-router-dom';
import {
  AlertTriangle,
  CheckCircle2,
  FlaskConical,
  Pencil,
  Plus,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table';
import { TabsContent } from '@/components/ui/tabs';
import { deriveCargoCategory, normalizeIncoterm } from '@/lib/expense-conditions';
import {
  expenseService,
  type ExpenseConditionRule,
  type ExpenseConditionRuleInput,
  type ExpenseType,
  type ServiceProvider,
  type ShipmentExpenseChecklist,
  type StandardRulesPreview,
} from '@/services/expense-service';
import { optionsService } from '@/services/master-service';
import type { Shipment } from '@/services/shipment-invoice-service';

const RULE_CATEGORY_GROUPS: Array<{ key: string; label: string }> = [
  { key: 'LCL', label: 'LCL' },
  { key: 'FCL', label: 'FCL' },
  { key: 'AIR', label: 'AIR' },
  { key: '*', label: 'All Categories (*)' },
];

const FALLBACK_INCOTERMS = ['CIF', 'EXW', 'FOB', 'FCA', 'CFR', 'CPT', 'CIP', 'DAP', 'DDP'];

const SELECT_CLASS =
  'flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50';

function expenseTypeMatchesCategory(name: string, cargoCategory: string): boolean {
  if (!cargoCategory || cargoCategory === '*') {
    return true;
  }
  const upperName = name.toUpperCase();
  if (cargoCategory === 'LCL') {
    return upperName.includes('LCL');
  }
  if (cargoCategory === 'FCL') {
    return upperName.includes('FCL');
  }
  if (cargoCategory === 'AIR') {
    return upperName.includes('AIR');
  }
  return true;
}

export interface ExpenseConditionsTabProps {
  canWrite: boolean;
  canDelete: boolean;
  providers: ServiceProvider[];
  types: ExpenseType[];
  shipments: Shipment[];
}

export function ExpenseConditionsTab({
  canWrite,
  canDelete,
  providers,
  types,
  shipments,
}: ExpenseConditionsTabProps) {
  const [rules, setRules] = React.useState<ExpenseConditionRule[]>([]);
  const [exemptIncoterms, setExemptIncoterms] = React.useState<string[]>([]);
  const [incotermOptions, setIncotermOptions] = React.useState<string[]>(FALLBACK_INCOTERMS);
  const [loading, setLoading] = React.useState(true);

  const [newExemptInput, setNewExemptInput] = React.useState('');
  const [savingExempt, setSavingExempt] = React.useState(false);

  // Test bar state
  const [testCategory, setTestCategory] = React.useState('LCL');
  const [testIncoterm, setTestIncoterm] = React.useState('EXW');
  const [testResult, setTestResult] = React.useState<ShipmentExpenseChecklist | null>(null);
  const [testing, setTesting] = React.useState(false);

  // Add/Edit rule modal state
  const [ruleDialogOpen, setRuleDialogOpen] = React.useState(false);
  const [editingRule, setEditingRule] = React.useState<ExpenseConditionRule | null>(null);
  const [showAllTypes, setShowAllTypes] = React.useState(false);
  const [savingRule, setSavingRule] = React.useState(false);
  const [ruleForm, setRuleForm] = React.useState<ExpenseConditionRuleInput>({
    cargoCategory: 'LCL',
    incoterm: '*',
    expenseTypeId: '',
    defaultServiceProviderId: '',
    isRequired: true,
    sortOrder: 100,
    isActive: true,
    remarks: '',
  });

  // Load standard rules preview/confirm dialog state
  const [presetOpen, setPresetOpen] = React.useState(false);
  const [presetLoading, setPresetLoading] = React.useState(false);
  const [presetApplying, setPresetApplying] = React.useState(false);
  const [presetPreview, setPresetPreview] = React.useState<StandardRulesPreview | null>(null);

  const loadData = React.useCallback(async () => {
    setLoading(true);
    try {
      const [rulesData, exemptData, optMap] = await Promise.all([
        expenseService.listExpenseConditionRules(),
        expenseService.listExpenseCheckExemptIncoterms(),
        typeof optionsService.listAll === 'function'
          ? optionsService.listAll().catch(() => ({} as Record<string, Array<{ value: string }>>))
          : Promise.resolve({} as Record<string, Array<{ value: string }>>),
      ]);
      setRules(rulesData ?? []);
      setExemptIncoterms(exemptData ?? []);
      const fromOpts = (optMap?.['incoterms'] ?? [])
        .map((o) => normalizeIncoterm(o.value))
        .filter((code) => code && code !== '*');
      const merged = Array.from(new Set(fromOpts.length > 0 ? fromOpts : FALLBACK_INCOTERMS)).sort();
      setIncotermOptions(merged);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void loadData();
  }, [loadData]);

  const seaMissingCategoryCount = React.useMemo(
    () =>
      shipments.filter(
        (sh) =>
          (sh.shipmentMode ?? '').toUpperCase().includes('SEA') &&
          deriveCargoCategory(sh.shipmentMode, sh.shipmentType) === '',
      ).length,
    [shipments],
  );

  const groupedRules = React.useMemo(() => {
    const groups: Record<string, ExpenseConditionRule[]> = {
      LCL: [],
      FCL: [],
      AIR: [],
      '*': [],
    };
    for (const rule of rules) {
      const bucket = groups[rule.cargoCategory] ? rule.cargoCategory : '*';
      groups[bucket]!.push(rule);
    }
    return groups;
  }, [rules]);

  const filteredModalTypes = React.useMemo(() => {
    const activePool = types.filter((t) => t.isActive || t.id === ruleForm.expenseTypeId);
    if (showAllTypes || ruleForm.cargoCategory === '*') {
      return activePool;
    }
    const matching = activePool.filter(
      (t) =>
        expenseTypeMatchesCategory(t.name, ruleForm.cargoCategory) ||
        t.id === ruleForm.expenseTypeId,
    );
    return matching.length > 0 ? matching : activePool;
  }, [types, showAllTypes, ruleForm.cargoCategory, ruleForm.expenseTypeId]);

  const modalIncotermOptions = React.useMemo(() => {
    const set = new Set<string>(incotermOptions);
    if (ruleForm.incoterm && ruleForm.incoterm !== '*') {
      set.add(normalizeIncoterm(ruleForm.incoterm));
    }
    return Array.from(set).sort();
  }, [incotermOptions, ruleForm.incoterm]);

  const openAddRule = () => {
    setEditingRule(null);
    setShowAllTypes(false);
    setRuleForm({
      cargoCategory: 'LCL',
      incoterm: '*',
      expenseTypeId: '',
      defaultServiceProviderId: '',
      isRequired: true,
      sortOrder: 100,
      isActive: true,
      remarks: '',
    });
    setRuleDialogOpen(true);
  };

  const openEditRule = (rule: ExpenseConditionRule) => {
    setEditingRule(rule);
    setShowAllTypes(
      rule.cargoCategory === '*' ||
        !expenseTypeMatchesCategory(rule.expenseTypeName, rule.cargoCategory),
    );
    setRuleForm({
      cargoCategory: rule.cargoCategory,
      incoterm: rule.incoterm || '*',
      expenseTypeId: rule.expenseTypeId,
      defaultServiceProviderId: rule.defaultServiceProviderId || '',
      isRequired: rule.isRequired,
      sortOrder: rule.sortOrder,
      isActive: rule.isActive,
      remarks: rule.remarks || '',
    });
    setRuleDialogOpen(true);
  };

  const handleSaveRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!ruleForm.expenseTypeId) {
      toast.error('Please select an expense type.');
      return;
    }
    const payload: ExpenseConditionRuleInput = {
      ...ruleForm,
      cargoCategory: ruleForm.cargoCategory,
      incoterm: ruleForm.incoterm === '*' ? '*' : normalizeIncoterm(ruleForm.incoterm) || '*',
      sortOrder: Math.max(0, Number.isFinite(ruleForm.sortOrder) ? Math.trunc(ruleForm.sortOrder) : 0),
      remarks: ruleForm.remarks.trim(),
    };
    setSavingRule(true);
    try {
      if (editingRule) {
        await expenseService.updateExpenseConditionRule(editingRule.id, payload);
        toast.success('Expense condition rule updated');
      } else {
        await expenseService.createExpenseConditionRule(payload);
        toast.success('Expense condition rule added');
      }
      setRuleDialogOpen(false);
      await loadData();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingRule(false);
    }
  };

  const handleDeleteRule = async (rule: ExpenseConditionRule) => {
    try {
      await expenseService.deleteExpenseConditionRule(rule.id);
      toast.success(`Removed rule for ${rule.expenseTypeName}`);
      await loadData();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    }
  };

  const handleAddExemptIncoterm = async () => {
    const normalized = normalizeIncoterm(newExemptInput);
    if (!normalized || normalized === '*') {
      toast.error('Enter a valid incoterm code (e.g. DDP, DAP).');
      return;
    }
    if (exemptIncoterms.includes(normalized)) {
      setNewExemptInput('');
      return;
    }
    const next = [...exemptIncoterms, normalized].sort();
    setSavingExempt(true);
    try {
      const saved = await expenseService.setExpenseCheckExemptIncoterms(next);
      setExemptIncoterms(saved ?? next);
      setNewExemptInput('');
      toast.success(`Marked ${normalized} as no-expense incoterm`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingExempt(false);
    }
  };

  const handleRemoveExemptIncoterm = async (code: string) => {
    const next = exemptIncoterms.filter((item) => item !== code);
    setSavingExempt(true);
    try {
      const saved = await expenseService.setExpenseCheckExemptIncoterms(next);
      setExemptIncoterms(saved ?? next);
      toast.success(`Removed ${code} from no-expense incoterms`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSavingExempt(false);
    }
  };

  const handleRunTest = async () => {
    setTesting(true);
    try {
      const result = await expenseService.previewExpenseConditions(testCategory, testIncoterm);
      setTestResult(result);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setTesting(false);
    }
  };

  const handleOpenPresetPreview = async () => {
    setPresetOpen(true);
    setPresetLoading(true);
    setPresetPreview(null);
    try {
      const preview = await expenseService.previewStandardExpenseConditionRules();
      setPresetPreview(preview);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
      setPresetOpen(false);
    } finally {
      setPresetLoading(false);
    }
  };

  const handleConfirmPresetSeed = async () => {
    setPresetApplying(true);
    try {
      const res = await expenseService.seedStandardExpenseConditionRules();
      toast.success(
        `Created ${res.createdCount} rule(s), skipped ${res.skippedCount} already present`,
      );
      setPresetOpen(false);
      await loadData();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setPresetApplying(false);
    }
  };

  return (
    <TabsContent value="conditions" className="space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold tracking-tight">Expense Conditions</h2>
          <p className="text-xs text-muted-foreground">
            Define expected expense heads per Cargo Category (LCL / FCL / AIR / *) and Incoterm.
            Matching is additive — incoterm rules stack on top of category base rules.
          </p>
        </div>
        {canWrite && (
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="outline" onClick={() => void handleOpenPresetPreview()}>
              <Sparkles className="h-4 w-4" />
              <span>Load Standard Rules</span>
            </Button>
            <Button size="sm" onClick={openAddRule}>
              <Plus className="h-4 w-4" />
              <span>Add Rule</span>
            </Button>
          </div>
        )}
      </div>

      {/* Data Check & Exempt Incoterms */}
      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-semibold">No-Expense (Exempt) Incoterms</CardTitle>
            <CardDescription className="text-xs">
              Shipments using these incoterms expect no local expenses and never warn at freeze.
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            <div className="flex flex-wrap items-center gap-1.5">
              {exemptIncoterms.length === 0 ? (
                <span className="text-xs text-muted-foreground">No exempt incoterms configured.</span>
              ) : (
                exemptIncoterms.map((code) => (
                  <Badge key={code} variant="secondary" className="gap-1 font-mono text-xs">
                    <span>{code}</span>
                    {canWrite && (
                      <button
                        type="button"
                        aria-label={`Remove exempt incoterm ${code}`}
                        disabled={savingExempt}
                        className="ml-0.5 rounded-full hover:text-destructive cursor-pointer"
                        onClick={() => void handleRemoveExemptIncoterm(code)}
                      >
                        <X className="h-3 w-3" />
                      </button>
                    )}
                  </Badge>
                ))
              )}
            </div>
            {canWrite && (
              <div className="flex items-center gap-2">
                <Input
                  aria-label="Add exempt incoterm"
                  placeholder="e.g. CIP"
                  className="h-8 max-w-[160px] font-mono text-xs uppercase"
                  value={newExemptInput}
                  onChange={(e) => setNewExemptInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      void handleAddExemptIncoterm();
                    }
                  }}
                />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 text-xs"
                  disabled={savingExempt}
                  onClick={() => void handleAddExemptIncoterm()}
                >
                  Add
                </Button>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-2">
            <CardTitle className="text-sm font-semibold">Shipment Data Check</CardTitle>
            <CardDescription className="text-xs">
              Sea shipments require LCL or FCL in Shipment Type to match expense rules.
            </CardDescription>
          </CardHeader>
          <CardContent>
            {seaMissingCategoryCount > 0 ? (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-400/50 bg-amber-500/10 px-3 py-2.5 text-xs text-amber-900 dark:text-amber-200">
                <span className="flex items-center gap-2 font-medium">
                  <AlertTriangle className="h-4 w-4 shrink-0 text-amber-600" />
                  <span>
                    {seaMissingCategoryCount} Sea shipment(s) missing LCL/FCL type — expected
                    expenses can&apos;t be checked
                  </span>
                </span>
                <Button size="sm" variant="outline" className="h-7 text-xs" asChild>
                  <Link to="/shipments">Fix in Shipments</Link>
                </Button>
              </div>
            ) : (
              <div className="flex items-center gap-2 rounded-md border border-emerald-400/40 bg-emerald-500/10 px-3 py-2.5 text-xs text-emerald-800 dark:text-emerald-300">
                <CheckCircle2 className="h-4 w-4 shrink-0" />
                <span>All Sea shipments have LCL/FCL cargo category set.</span>
              </div>
            )}
          </CardContent>
        </Card>
      </div>

      {/* Test Bar */}
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="flex items-center gap-2 text-sm font-semibold">
            <FlaskConical className="h-4 w-4 text-primary" />
            Test Condition Matching
          </CardTitle>
          <CardDescription className="text-xs">
            Preview the exact expected expense checklist using the live backend matcher.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          <div className="flex flex-wrap items-end gap-3">
            <div className="space-y-1">
              <Label htmlFor="ecr-test-cat" className="text-xs">
                Test Cargo Category
              </Label>
              <select
                id="ecr-test-cat"
                aria-label="Test Cargo Category"
                className={`${SELECT_CLASS} h-8 w-36 text-xs`}
                value={testCategory}
                onChange={(e) => setTestCategory(e.target.value)}
              >
                <option value="LCL">LCL</option>
                <option value="FCL">FCL</option>
                <option value="AIR">AIR</option>
                <option value="*">All (*)</option>
              </select>
            </div>
            <div className="space-y-1">
              <Label htmlFor="ecr-test-inc" className="text-xs">
                Test Incoterm
              </Label>
              <select
                id="ecr-test-inc"
                aria-label="Test Incoterm"
                className={`${SELECT_CLASS} h-8 w-36 text-xs`}
                value={testIncoterm}
                onChange={(e) => setTestIncoterm(e.target.value)}
              >
                <option value="*">All (*)</option>
                {incotermOptions.map((inc) => (
                  <option key={inc} value={inc}>
                    {inc}
                  </option>
                ))}
              </select>
            </div>
            <Button
              type="button"
              size="sm"
              className="h-8 text-xs"
              disabled={testing}
              onClick={() => void handleRunTest()}
            >
              {testing ? 'Testing...' : 'Test Rules'}
            </Button>
          </div>

          {testResult && (
            <div className="rounded-md border border-border bg-muted/20 p-3 text-xs space-y-2">
              {testResult.exemptReason ? (
                <div className="font-medium text-emerald-700 dark:text-emerald-300">
                  {testResult.exemptReason}
                </div>
              ) : testResult.criteriaWarnings.length > 0 ? (
                <div className="space-y-1 text-amber-800 dark:text-amber-200">
                  {testResult.criteriaWarnings.map((w) => (
                    <div key={w}>{w}</div>
                  ))}
                </div>
              ) : testResult.items.length === 0 ? (
                <div className="text-muted-foreground">
                  No expected expenses match {testResult.cargoCategory || '*'} ·{' '}
                  {testResult.incoterm || '*'}.
                </div>
              ) : (
                <div className="flex flex-wrap gap-2">
                  {testResult.items.map((item) => (
                    <Badge
                      key={item.expenseTypeId}
                      variant={item.isRequired ? 'warning' : 'outline'}
                      className="gap-1.5 py-1 text-xs"
                    >
                      <span>{item.expenseTypeName}</span>
                      <span className="opacity-75">
                        ({item.isRequired ? 'Required' : 'Optional'}
                        {item.defaultServiceProviderName ? ` · ${item.defaultServiceProviderName}` : ''})
                      </span>
                    </Badge>
                  ))}
                </div>
              )}
            </div>
          )}
        </CardContent>
      </Card>

      {/* Grouped Rules Tables */}
      {loading ? (
        <Card>
          <CardContent className="py-8 text-center text-xs text-muted-foreground">
            Loading expense condition rules...
          </CardContent>
        </Card>
      ) : (
        <div className="space-y-4">
          {RULE_CATEGORY_GROUPS.map(({ key, label }) => {
            const rows = groupedRules[key] ?? [];
            return (
              <section key={key} aria-label={`${label} rules`}>
                <Card>
                  <CardHeader className="py-3 px-4 border-b">
                    <div className="flex items-center justify-between gap-2">
                      <CardTitle className="text-sm font-semibold">
                        {label}{' '}
                        <span className="text-xs font-normal text-muted-foreground">
                          ({rows.length} rule{rows.length === 1 ? '' : 's'})
                        </span>
                      </CardTitle>
                    </div>
                  </CardHeader>
                  <CardContent className="p-0">
                    {rows.length === 0 ? (
                      <div className="px-4 py-4 text-xs text-muted-foreground">
                        No rules configured for {label}.
                      </div>
                    ) : (
                      <Table>
                        <TableHeader>
                          <TableRow className="text-xs">
                            <TableHead>Incoterm</TableHead>
                            <TableHead>Expense Type</TableHead>
                            <TableHead>Default Provider</TableHead>
                            <TableHead>Required</TableHead>
                            <TableHead className="text-right">Sort Order</TableHead>
                            <TableHead>Active</TableHead>
                            <TableHead stickyActions className="text-right">
                              Actions
                            </TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {rows.map((rule) => (
                            <TableRow key={rule.id} className="text-xs">
                              <TableCell className="font-mono font-semibold">
                                {rule.incoterm === '*' ? 'All (*)' : rule.incoterm}
                              </TableCell>
                              <TableCell>
                                <div className="flex flex-wrap items-center gap-1.5">
                                  <span className="font-medium">
                                    {rule.expenseTypeName || rule.expenseTypeId}
                                  </span>
                                  {!rule.expenseTypeActive && (
                                    <Badge
                                      variant="destructive"
                                      className="text-[10px] py-0 px-1.5"
                                    >
                                      Inactive / Deleted
                                    </Badge>
                                  )}
                                </div>
                                {rule.remarks && (
                                  <div className="text-[11px] text-muted-foreground">
                                    {rule.remarks}
                                  </div>
                                )}
                              </TableCell>
                              <TableCell className="text-muted-foreground">
                                {rule.defaultServiceProviderName || '—'}
                              </TableCell>
                              <TableCell>
                                <Badge variant={rule.isRequired ? 'warning' : 'outline'} className="text-[10px]">
                                  {rule.isRequired ? 'Required' : 'Optional'}
                                </Badge>
                              </TableCell>
                              <TableCell className="text-right font-mono tabular-nums">
                                {rule.sortOrder}
                              </TableCell>
                              <TableCell>
                                <Badge
                                  variant={rule.isActive ? 'success' : 'secondary'}
                                  className="text-[10px]"
                                >
                                  {rule.isActive ? 'Active' : 'Disabled'}
                                </Badge>
                              </TableCell>
                              <TableCell className="text-right">
                                <div className="flex justify-end gap-1">
                                  {canWrite && (
                                    <Button
                                      size="sm"
                                      variant="ghost"
                                      aria-label={`Edit rule ${rule.expenseTypeName}`}
                                      onClick={() => openEditRule(rule)}
                                    >
                                      <Pencil className="h-3.5 w-3.5" />
                                    </Button>
                                  )}
                                  {canDelete && (
                                    <Button
                                      size="sm"
                                      variant="ghost"
                                      aria-label={`Delete rule ${rule.expenseTypeName}`}
                                      onClick={() => void handleDeleteRule(rule)}
                                    >
                                      <Trash2 className="h-3.5 w-3.5 text-destructive" />
                                    </Button>
                                  )}
                                </div>
                              </TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    )}
                  </CardContent>
                </Card>
              </section>
            );
          })}
        </div>
      )}

      {/* Add / Edit Rule Modal */}
      <Dialog open={ruleDialogOpen} onOpenChange={setRuleDialogOpen}>
        <DialogContent className="max-w-lg">
          <form onSubmit={(e) => void handleSaveRule(e)} className="space-y-4">
            <DialogHeader>
              <DialogTitle>
                {editingRule ? 'Edit Expense Condition Rule' : 'Add Expense Condition Rule'}
              </DialogTitle>
              <DialogDescription>
                Map a Cargo Category and Incoterm to an expected expense type.
              </DialogDescription>
            </DialogHeader>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="ecr-cat">Cargo Category *</Label>
                <select
                  id="ecr-cat"
                  aria-label="Cargo Category"
                  className={SELECT_CLASS}
                  value={ruleForm.cargoCategory}
                  onChange={(e) =>
                    setRuleForm((prev) => ({
                      ...prev,
                      cargoCategory: e.target.value,
                    }))
                  }
                >
                  <option value="*">All (*)</option>
                  <option value="LCL">LCL</option>
                  <option value="FCL">FCL</option>
                  <option value="AIR">AIR</option>
                </select>
              </div>
              <div className="space-y-1">
                <Label htmlFor="ecr-inc">Incoterm *</Label>
                <select
                  id="ecr-inc"
                  aria-label="Incoterm"
                  className={SELECT_CLASS}
                  value={ruleForm.incoterm}
                  onChange={(e) =>
                    setRuleForm((prev) => ({
                      ...prev,
                      incoterm: e.target.value,
                    }))
                  }
                >
                  <option value="*">All (*)</option>
                  {modalIncotermOptions.map((inc) => (
                    <option key={inc} value={inc}>
                      {inc}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <Label htmlFor="ecr-type">Expense Type *</Label>
                {ruleForm.cargoCategory !== '*' && (
                  <label className="inline-flex items-center gap-1.5 text-xs text-muted-foreground cursor-pointer">
                    <input
                      type="checkbox"
                      checked={showAllTypes}
                      onChange={(e) => setShowAllTypes(e.target.checked)}
                    />
                    <span>Show all expense types</span>
                  </label>
                )}
              </div>
              <select
                id="ecr-type"
                aria-label="Expense Type"
                className={SELECT_CLASS}
                value={ruleForm.expenseTypeId}
                onChange={(e) =>
                  setRuleForm((prev) => ({ ...prev, expenseTypeId: e.target.value }))
                }
              >
                <option value="">Select expense type...</option>
                {filteredModalTypes.map((et) => (
                  <option key={et.id} value={et.id}>
                    {et.name}
                    {!et.isActive ? ' (Inactive)' : ''}
                  </option>
                ))}
              </select>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="ecr-provider">Default Provider</Label>
                <select
                  id="ecr-provider"
                  aria-label="Default Provider"
                  className={SELECT_CLASS}
                  value={ruleForm.defaultServiceProviderId}
                  onChange={(e) =>
                    setRuleForm((prev) => ({
                      ...prev,
                      defaultServiceProviderId: e.target.value,
                    }))
                  }
                >
                  <option value="">None (match any provider)</option>
                  {providers.map((sp) => (
                    <option key={sp.id} value={sp.id}>
                      {sp.name}
                    </option>
                  ))}
                </select>
              </div>
              <div className="space-y-1">
                <Label htmlFor="ecr-sort">Sort Order</Label>
                <Input
                  id="ecr-sort"
                  type="number"
                  min={0}
                  value={ruleForm.sortOrder}
                  onChange={(e) =>
                    setRuleForm((prev) => ({
                      ...prev,
                      sortOrder: Number.parseInt(e.target.value, 10) || 0,
                    }))
                  }
                />
              </div>
            </div>

            <div className="space-y-1">
              <Label htmlFor="ecr-remarks">Remarks</Label>
              <Input
                id="ecr-remarks"
                value={ruleForm.remarks}
                placeholder="Optional notes"
                onChange={(e) =>
                  setRuleForm((prev) => ({ ...prev, remarks: e.target.value }))
                }
              />
            </div>

            <div className="flex flex-wrap items-center gap-6 pt-1">
              <label className="inline-flex items-center gap-2 text-xs font-medium cursor-pointer">
                <Switch
                  checked={ruleForm.isRequired}
                  onCheckedChange={(checked) =>
                    setRuleForm((prev) => ({ ...prev, isRequired: checked }))
                  }
                />
                <span>Required for Freeze Check</span>
              </label>
              <label className="inline-flex items-center gap-2 text-xs font-medium cursor-pointer">
                <Switch
                  checked={ruleForm.isActive}
                  onCheckedChange={(checked) =>
                    setRuleForm((prev) => ({ ...prev, isActive: checked }))
                  }
                />
                <span>Active</span>
              </label>
            </div>

            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => setRuleDialogOpen(false)}
              >
                Cancel
              </Button>
              <Button type="submit" disabled={savingRule}>
                {savingRule ? 'Saving...' : 'Save Rule'}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Load Standard Rules Preview & Confirm Dialog */}
      <Dialog open={presetOpen} onOpenChange={setPresetOpen}>
        <DialogContent className="max-w-xl max-h-[80vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>Load Standard Expense Condition Rules</DialogTitle>
            <DialogDescription>
              Links existing expense types by name for LCL, FCL, AIR, and EXW/FOB/FCA freight. No
              new expense types are created automatically.
            </DialogDescription>
          </DialogHeader>

          {presetLoading || !presetPreview ? (
            <div className="py-6 text-center text-xs text-muted-foreground">
              Previewing standard rules against your catalog...
            </div>
          ) : (
            <div className="space-y-3 text-xs">
              <div className="space-y-1.5">
                <div className="font-semibold text-emerald-700 dark:text-emerald-300">
                  Rules to Create ({presetPreview.toCreate.length})
                </div>
                {presetPreview.toCreate.length === 0 ? (
                  <p className="text-muted-foreground">All matching standard rules already exist.</p>
                ) : (
                  <ul className="space-y-1 rounded-md border border-border bg-muted/20 p-2.5">
                    {presetPreview.toCreate.map((item) => (
                      <li
                        key={`${item.cargoCategory}-${item.incoterm}-${item.expenseTypeName}`}
                        className="flex items-center justify-between gap-2"
                      >
                        <span className="font-medium">{item.expenseTypeName}</span>
                        <Badge variant="outline" className="font-mono text-[10px]">
                          {item.cargoCategory} · {item.incoterm}
                        </Badge>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              {presetPreview.alreadyPresent.length > 0 && (
                <div className="space-y-1">
                  <div className="font-semibold text-muted-foreground">
                    Already Present ({presetPreview.alreadyPresent.length}) — skipped
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {presetPreview.alreadyPresent.map((item) => (
                      <Badge
                        key={`${item.cargoCategory}-${item.incoterm}-${item.expenseTypeName}`}
                        variant="secondary"
                        className="text-[10px]"
                      >
                        {item.cargoCategory} · {item.incoterm} · {item.expenseTypeName}
                      </Badge>
                    ))}
                  </div>
                </div>
              )}

              {presetPreview.missingExpenseTypes.length > 0 && (
                <div className="rounded-md border border-amber-400/50 bg-amber-500/10 p-3 space-y-1.5 text-amber-900 dark:text-amber-200">
                  <div className="font-semibold">
                    Expense Types Not Found ({presetPreview.missingExpenseTypes.length})
                  </div>
                  <p className="text-[11px]">
                    These standard names were not found in your Expense Types catalog and will be
                    skipped:
                  </p>
                  <div className="flex flex-wrap gap-1">
                    {presetPreview.missingExpenseTypes.map((name) => (
                      <Badge key={name} variant="warning" className="text-[10px]">
                        {name}
                      </Badge>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setPresetOpen(false)}>
              Cancel
            </Button>
            <Button
              type="button"
              disabled={
                presetLoading ||
                presetApplying ||
                !presetPreview ||
                presetPreview.toCreate.length === 0
              }
              onClick={() => void handleConfirmPresetSeed()}
            >
              {presetApplying ? 'Creating...' : 'Confirm & Create Rules'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </TabsContent>
  );
}
