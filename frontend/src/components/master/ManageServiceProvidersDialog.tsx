import * as React from 'react';
import { Building2, Pencil, Plus, Search, Trash2, X } from 'lucide-react';
import { toast } from 'sonner';
import { getSupplyTypeBadgeInfo } from '@/components/expenses/ExpenseLinesGrid';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { useCompany } from '@/contexts/CompanyContext';
import {
  GST_STATE_CODES,
  normalizeStateName,
  resolveSupplyType,
  stateFromGstin,
  validateGstinCheckDigit,
} from '@/lib/expense-calculator';
import {
  expenseService,
  type ServiceProvider,
  type ServiceProviderInput,
} from '@/services/expense-service';

export const GST_TREATMENT_OPTIONS = [
  { value: 'AUTO', label: 'Registered (Auto CGST/SGST vs IGST)' },
  { value: 'UNREGISTERED', label: 'Unregistered (0% GST)' },
  { value: 'EXEMPT', label: 'Exempt / Composition (0% GST)' },
  { value: 'OVERSEAS', label: 'Overseas / Foreign Agent (0% on bill)' },
  { value: 'RCM', label: 'Reverse Charge / RCM (0% on bill)' },
] as const;

export const CANONICAL_INDIAN_STATES: string[] = Array.from(
  new Set(Object.values(GST_STATE_CODES)),
).sort((a, b) => a.localeCompare(b));

const GSTIN_FORMAT_REGEX = /^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$/;

export function matchCanonicalState(rawState?: string): string {
  const norm = normalizeStateName(rawState);
  if (!norm) return '';
  return CANONICAL_INDIAN_STATES.find((s) => normalizeStateName(s) === norm) ?? rawState?.trim() ?? '';
}

export function validateServiceProviderTaxFields(
  gstin: string,
  gstTreatment: string,
): { gstinError: string | null; derivedState: string } {
  const clean = (gstin || '').trim().toUpperCase();
  const treatment = (gstTreatment || 'AUTO').trim().toUpperCase();

  if (!clean) {
    if (treatment !== 'UNREGISTERED' && treatment !== 'OVERSEAS') {
      return {
        gstinError: 'GSTIN is required for AUTO, EXEMPT, and RCM providers',
        derivedState: '',
      };
    }
    return { gstinError: null, derivedState: '' };
  }

  const derivedState = stateFromGstin(clean);
  if (!GSTIN_FORMAT_REGEX.test(clean)) {
    return {
      gstinError: 'Invalid GSTIN format (expected 15-character GSTIN, e.g. 33ANGPK4730Q1ZP)',
      derivedState,
    };
  }
  if (!derivedState) {
    return {
      gstinError: 'Invalid GSTIN 2-digit state code prefix',
      derivedState: '',
    };
  }
  if (!validateGstinCheckDigit(clean)) {
    return {
      gstinError: 'Invalid GSTIN check digit',
      derivedState,
    };
  }
  return { gstinError: null, derivedState };
}

interface ServiceProviderGstFieldsProps {
  idPrefix: string;
  gstTreatment: string;
  gstin: string;
  state: string;
  showBlankRequiredError?: boolean;
  onChangeTreatment: (treatment: string) => void;
  onChangeGstin: (gstin: string, derivedState: string) => void;
  onChangeState: (state: string) => void;
}

export function ServiceProviderGstFields({
  idPrefix,
  gstTreatment,
  gstin,
  state,
  showBlankRequiredError = false,
  onChangeTreatment,
  onChangeGstin,
  onChangeState,
}: ServiceProviderGstFieldsProps) {
  const { currentCompany } = useCompany();
  const cleanGstin = gstin.trim().toUpperCase();
  const hasGstin = cleanGstin.length > 0;
  const { gstinError, derivedState } = validateServiceProviderTaxFields(cleanGstin, gstTreatment);
  const effectiveState = hasGstin ? derivedState : state;

  const supplyType = React.useMemo(
    () =>
      resolveSupplyType(
        currentCompany?.gstin,
        currentCompany?.state,
        cleanGstin,
        effectiveState,
        gstTreatment,
      ),
    [currentCompany?.gstin, currentCompany?.state, cleanGstin, effectiveState, gstTreatment],
  );
  const badge = React.useMemo(
    () => getSupplyTypeBadgeInfo(supplyType, gstTreatment),
    [supplyType, gstTreatment],
  );

  const showLiveBadge =
    supplyType !== 'unknown' ||
    (hasGstin && !gstinError && !currentCompany?.gstin?.trim() && !currentCompany?.state?.trim());
  const badgeLabel =
    supplyType === 'unknown' && hasGstin && !gstinError
      ? 'Set company GSTIN to detect Intra/Inter'
      : badge.label;

  const displayInlineError = hasGstin ? gstinError : showBlankRequiredError ? gstinError : null;
  const canonicalMatchedState = React.useMemo(() => matchCanonicalState(state), [state]);
  const stateOptions = React.useMemo(() => {
    if (canonicalMatchedState && !CANONICAL_INDIAN_STATES.includes(canonicalMatchedState)) {
      return [canonicalMatchedState, ...CANONICAL_INDIAN_STATES];
    }
    return CANONICAL_INDIAN_STATES;
  }, [canonicalMatchedState]);

  return (
    <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
      <div className="space-y-1">
        <Label htmlFor={`${idPrefix}-treatment`} className="text-xs">
          GST Treatment
        </Label>
        <select
          id={`${idPrefix}-treatment`}
          value={gstTreatment || 'AUTO'}
          onChange={(e) => onChangeTreatment(e.target.value)}
          className="flex h-8 w-full rounded-md border border-input bg-background px-2 py-1 text-xs text-foreground shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {GST_TREATMENT_OPTIONS.map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label}
            </option>
          ))}
        </select>
      </div>

      <div className="space-y-1">
        <div className="flex items-center justify-between gap-1">
          <Label htmlFor={`${idPrefix}-gstin`} className="text-xs">
            GSTIN {gstTreatment !== 'UNREGISTERED' && gstTreatment !== 'OVERSEAS' ? '*' : ''}
          </Label>
          {showLiveBadge && (
            <Badge variant="outline" className={`text-[10px] py-0 px-1.5 ${badge.className}`}>
              {badgeLabel}
            </Badge>
          )}
        </div>
        <Input
          id={`${idPrefix}-gstin`}
          value={gstin}
          onChange={(e) => {
            const nextVal = e.target.value.toUpperCase();
            const nextDerived = stateFromGstin(nextVal);
            onChangeGstin(nextVal, nextDerived);
          }}
          placeholder="15-digit GSTIN"
          className={`h-8 text-xs font-mono uppercase ${
            displayInlineError ? 'border-destructive focus-visible:ring-destructive' : ''
          }`}
          maxLength={15}
        />
        {displayInlineError ? (
          <p className="text-[11px] text-destructive font-medium">{displayInlineError}</p>
        ) : !hasGstin && gstTreatment !== 'UNREGISTERED' && gstTreatment !== 'OVERSEAS' ? (
          <p className="text-[10px] text-muted-foreground">
            Required unless Unregistered or Overseas
          </p>
        ) : null}
      </div>

      <div className="space-y-1">
        <Label htmlFor={`${idPrefix}-state`} className="text-xs">
          State {hasGstin ? '(Derived)' : ''}
        </Label>
        {hasGstin ? (
          <Input
            id={`${idPrefix}-state`}
            value={derivedState}
            readOnly
            placeholder="Derived from GSTIN"
            className="h-8 text-xs bg-muted/50 text-muted-foreground cursor-not-allowed"
          />
        ) : (
          <select
            id={`${idPrefix}-state`}
            value={canonicalMatchedState}
            onChange={(e) => onChangeState(e.target.value)}
            className="flex h-8 w-full rounded-md border border-input bg-background px-2 py-1 text-xs text-foreground shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <option value="">Select state...</option>
            {stateOptions.map((st) => (
              <option key={st} value={st}>
                {st}
              </option>
            ))}
          </select>
        )}
      </div>
    </div>
  );
}

interface ManageServiceProvidersDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  providers: ServiceProvider[];
  onUpdated: () => Promise<void>;
  onSelect?: (providerId: string) => void;
  selectedId?: string;
}

export function ManageServiceProvidersDialog({
  open,
  onOpenChange,
  providers,
  onUpdated,
  onSelect,
  selectedId,
}: ManageServiceProvidersDialogProps) {
  const baseId = React.useId();
  const [search, setSearch] = React.useState('');
  const [editingId, setEditingId] = React.useState<string | null>(null);
  const [name, setName] = React.useState('');
  const [gstin, setGstin] = React.useState('');
  const [state, setState] = React.useState('');
  const [gstTreatment, setGstTreatment] = React.useState('AUTO');
  const [contactPerson, setContactPerson] = React.useState('');
  const [contactEmail, setContactEmail] = React.useState('');
  const [contactPhone, setContactPhone] = React.useState('');
  const [showValidation, setShowValidation] = React.useState(false);
  const [saving, setSaving] = React.useState(false);
  const [deletingId, setDeletingId] = React.useState<string | null>(null);

  const resetForm = () => {
    setEditingId(null);
    setName('');
    setGstin('');
    setState('');
    setGstTreatment('AUTO');
    setContactPerson('');
    setContactEmail('');
    setContactPhone('');
    setShowValidation(false);
  };

  React.useEffect(() => {
    if (!open) {
      resetForm();
      setSearch('');
    }
  }, [open]);

  const handleEdit = (p: ServiceProvider) => {
    const cleanGstin = (p.gstin || '').trim().toUpperCase();
    const derived = cleanGstin ? stateFromGstin(cleanGstin) : '';
    setEditingId(p.id);
    setName(p.name);
    setGstin(cleanGstin);
    setState(derived || matchCanonicalState(p.state || ''));
    setGstTreatment((p.gstTreatment || 'AUTO').toUpperCase());
    setContactPerson(p.contactPerson || '');
    setContactEmail(p.contactEmail || '');
    setContactPhone(p.contactPhone || '');
    setShowValidation(false);
  };

  const handleCancelEdit = () => {
    resetForm();
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedName = name.trim();
    if (!trimmedName) {
      toast.error('Service provider name is required');
      return;
    }

    const { gstinError, derivedState } = validateServiceProviderTaxFields(gstin, gstTreatment);
    if (gstinError) {
      setShowValidation(true);
      toast.error(gstinError);
      return;
    }

    const cleanGstin = gstin.trim().toUpperCase();
    const payload: ServiceProviderInput = {
      name: trimmedName,
      gstin: cleanGstin,
      state: cleanGstin ? derivedState : state.trim(),
      gstTreatment: (gstTreatment || 'AUTO').trim().toUpperCase(),
      contactPerson: contactPerson.trim(),
      contactEmail: contactEmail.trim(),
      contactPhone: contactPhone.trim(),
    };

    setSaving(true);
    try {
      if (editingId) {
        await expenseService.updateServiceProvider(editingId, payload);
        toast.success(`Updated service provider "${trimmedName}"`);
        resetForm();
        await onUpdated();
      } else {
        const created = await expenseService.createServiceProvider(payload);
        toast.success(`Added service provider "${created.name}"`);
        resetForm();
        await onUpdated();
        if (onSelect && created.id) {
          onSelect(created.id);
        }
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async (p: ServiceProvider) => {
    setDeletingId(p.id);
    try {
      await expenseService.deleteServiceProvider(p.id);
      toast.success(`Removed service provider "${p.name}"`);
      if (editingId === p.id) {
        resetForm();
      }
      await onUpdated();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setDeletingId(null);
    }
  };

  const filtered = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return providers;
    return providers.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.gstin?.toLowerCase().includes(q) ||
        p.state?.toLowerCase().includes(q) ||
        p.gstTreatment?.toLowerCase().includes(q) ||
        p.contactPerson?.toLowerCase().includes(q) ||
        p.contactEmail?.toLowerCase().includes(q) ||
        p.contactPhone?.toLowerCase().includes(q)
    );
  }, [providers, search]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl max-h-[90vh] overflow-y-auto z-[60]">
        <DialogHeader>
          <div className="flex items-center gap-2">
            <Building2 className="h-5 w-5 text-primary" />
            <DialogTitle>Manage Service Providers</DialogTitle>
          </div>
          <DialogDescription>
            Add, update, or remove CHA agents, freight forwarders, and shipping vendors.
          </DialogDescription>
        </DialogHeader>

        {/* Create / Edit Form */}
        <form
          onSubmit={(e) => void handleSave(e)}
          className="rounded-lg border border-border bg-muted/30 p-3 space-y-3"
        >
          <div className="flex items-center justify-between">
            <span className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
              {editingId ? 'Edit Service Provider' : 'Add New Service Provider'}
            </span>
            {editingId && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-6 text-xs text-muted-foreground hover:text-foreground"
                onClick={handleCancelEdit}
              >
                <X className="h-3 w-3 mr-1" />
                Cancel Edit
              </Button>
            )}
          </div>

          <div className="space-y-1">
            <Label htmlFor={`${baseId}-name`} className="text-xs">
              Provider Name *
            </Label>
            <Input
              id={`${baseId}-name`}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. DHL Global Forwarding / Apollo Logistics"
              className="h-8 text-xs"
            />
          </div>

          <ServiceProviderGstFields
            idPrefix={baseId}
            gstTreatment={gstTreatment}
            gstin={gstin}
            state={state}
            showBlankRequiredError={showValidation}
            onChangeTreatment={(t) => setGstTreatment(t)}
            onChangeGstin={(nextGstin, nextDerived) => {
              setGstin(nextGstin);
              if (nextGstin.trim()) {
                setState(nextDerived);
              }
            }}
            onChangeState={(s) => setState(s)}
          />

          <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor={`${baseId}-contact`} className="text-xs">
                Contact Person
              </Label>
              <Input
                id={`${baseId}-contact`}
                value={contactPerson}
                onChange={(e) => setContactPerson(e.target.value)}
                placeholder="Contact name"
                className="h-8 text-xs"
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor={`${baseId}-phone`} className="text-xs">
                Phone
              </Label>
              <Input
                id={`${baseId}-phone`}
                value={contactPhone}
                onChange={(e) => setContactPhone(e.target.value)}
                placeholder="Phone number"
                className="h-8 text-xs"
              />
            </div>
          </div>

          <div className="flex items-center justify-between pt-1">
            <div className="flex-1 mr-2">
              <Input
                id={`${baseId}-email`}
                aria-label="Contact Email (optional)"
                value={contactEmail}
                onChange={(e) => setContactEmail(e.target.value)}
                placeholder="Contact Email (optional)"
                type="email"
                className="h-8 text-xs"
              />
            </div>
            <Button type="submit" size="sm" disabled={saving} className="h-8 gap-1 text-xs">
              {editingId ? (
                <>
                  <Pencil className="h-3.5 w-3.5" />
                  Update Provider
                </>
              ) : (
                <>
                  <Plus className="h-3.5 w-3.5" />
                  Add Provider
                </>
              )}
            </Button>
          </div>
        </form>

        {/* Existing Providers List */}
        <div className="space-y-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs font-semibold text-muted-foreground">
              Configured Providers ({providers.length})
            </span>
            <div className="relative w-56">
              <Search className="absolute top-2 left-2 h-3.5 w-3.5 text-muted-foreground" />
              <Input
                aria-label="Filter service providers"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter providers..."
                className="h-7 pl-7 text-xs"
              />
            </div>
          </div>

          <div className="max-h-60 space-y-1.5 overflow-y-auto rounded-md border border-border p-2">
            {filtered.length === 0 ? (
              <p className="py-6 text-center text-xs text-muted-foreground">
                {search ? 'No matching service providers found.' : 'No service providers registered yet.'}
              </p>
            ) : (
              filtered.map((p) => {
                const isCurrent = selectedId === p.id;
                return (
                  <div
                    key={p.id}
                    className={`flex items-center justify-between rounded-md border p-2 transition-colors ${
                      isCurrent
                        ? 'border-primary/50 bg-primary/5'
                        : 'border-border/60 hover:bg-muted/40'
                    }`}
                  >
                    <div className="min-w-0 flex-1 space-y-0.5 pr-2">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium text-xs truncate">{p.name}</span>
                        {p.gstTreatment && p.gstTreatment !== 'AUTO' && (
                          <Badge variant="secondary" className="text-[10px] py-0 px-1">
                            {p.gstTreatment}
                          </Badge>
                        )}
                        {p.gstin && (
                          <Badge variant="outline" className="text-[10px] font-mono py-0 px-1">
                            {p.gstin}
                          </Badge>
                        )}
                        {p.state && (
                          <span className="text-[11px] text-muted-foreground">({p.state})</span>
                        )}
                      </div>
                      {(p.contactPerson || p.contactEmail || p.contactPhone) && (
                        <div className="text-[11px] text-muted-foreground truncate">
                          {[p.contactPerson, p.contactPhone, p.contactEmail]
                            .filter(Boolean)
                            .join(' · ')}
                        </div>
                      )}
                    </div>

                    <div className="flex items-center gap-1 shrink-0">
                      {onSelect && (
                        <Button
                          type="button"
                          size="sm"
                          variant={isCurrent ? 'default' : 'outline'}
                          className="h-7 text-xs px-2"
                          onClick={() => {
                            onSelect(p.id);
                            onOpenChange(false);
                          }}
                        >
                          {isCurrent ? 'Selected' : 'Select'}
                        </Button>
                      )}
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-7 w-7 p-0"
                        title={`Edit ${p.name}`}
                        onClick={() => handleEdit(p)}
                      >
                        <Pencil className="h-3.5 w-3.5 text-muted-foreground hover:text-foreground" />
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="h-7 w-7 p-0 text-destructive hover:bg-destructive/10"
                        title={`Delete ${p.name}`}
                        disabled={deletingId === p.id}
                        onClick={() => void handleDelete(p)}
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
