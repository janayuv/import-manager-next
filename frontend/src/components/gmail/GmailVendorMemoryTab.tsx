import * as React from 'react';
import { Plus, Sparkles, Trash2 } from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import {
  aiService,
  type AIVendorProfile,
  type AIVendorRule,
} from '@/services/ai-service';

interface GmailVendorMemoryTabProps {
  canWrite: boolean;
}

const RULE_TYPES = [
  'EXPENSE_TYPE_ALIAS',
  'PART_COLUMN_HINT',
  'CURRENCY_DEFAULT',
  'INCOTERM_DEFAULT',
  'FIELD_HINT',
  'CUSTOM_INSTRUCTION',
] as const;

export function GmailVendorMemoryTab({ canWrite }: GmailVendorMemoryTabProps) {
  const [profiles, setProfiles] = React.useState<AIVendorProfile[]>([]);
  const [rules, setRules] = React.useState<AIVendorRule[]>([]);
  const [selectedProfileId, setSelectedProfileId] = React.useState('');
  const [newType, setNewType] = React.useState<string>('EXPENSE_TYPE_ALIAS');
  const [newPattern, setNewPattern] = React.useState('');
  const [newTarget, setNewTarget] = React.useState('');

  const loadAll = React.useCallback(async () => {
    if (typeof aiService?.listVendorProfiles !== 'function') return;
    try {
      const pPromise = aiService.listVendorProfiles();
      const rPromise = aiService.listVendorRules(selectedProfileId);
      const [pList, rList] = await Promise.all([
        pPromise && typeof pPromise.then === 'function' ? pPromise : [],
        rPromise && typeof rPromise.then === 'function' ? rPromise : [],
      ]);
      setProfiles(Array.isArray(pList) ? pList : []);
      setRules(Array.isArray(rList) ? rList : []);
    } catch {
      // Ignore if unmocked or unauthorized.
    }
  }, [selectedProfileId]);

  React.useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const handleToggle = async (rule: AIVendorRule) => {
    if (typeof aiService?.toggleVendorRule !== 'function') return;
    try {
      await aiService.toggleVendorRule(rule.id, !rule.isEnabled);
      void loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to toggle rule');
    }
  };

  const handleDelete = async (ruleId: string) => {
    if (typeof aiService?.deleteVendorRule !== 'function') return;
    try {
      await aiService.deleteVendorRule(ruleId);
      toast.success('Vendor rule deleted');
      void loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to delete rule');
    }
  };

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedProfileId || !newTarget.trim()) {
      toast.error('Select a vendor profile and enter a target value');
      return;
    }
    try {
      await aiService.saveVendorRule({
        vendorProfileId: selectedProfileId,
        ruleType: newType,
        sourcePattern: newPattern.trim() || newType,
        targetValue: newTarget.trim(),
        isEnabled: true,
      });
      setNewPattern('');
      setNewTarget('');
      toast.success('Vendor rule saved');
      void loadAll();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save rule');
    }
  };

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader className="pb-3">
          <div className="flex items-center justify-between gap-2">
            <div>
              <CardTitle className="flex items-center gap-2 text-base">
                <Sparkles className="h-4 w-4 text-primary" />
                Self-Learning Vendor Memory
              </CardTitle>
              <CardDescription className="text-xs">
                EXPENSE_TYPE_ALIAS rules run deterministically in Go (never injected into prompts). Structural rules require 2 consistent edits or explicit confirmation.
              </CardDescription>
            </div>
            <select
              value={selectedProfileId}
              onChange={(e) => setSelectedProfileId(e.target.value)}
              className="h-8 rounded-md border border-input bg-background px-2 text-xs"
            >
              <option value="">All Vendor Profiles ({profiles.length})</option>
              {profiles.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.displayName} ({p.ruleCount})
                </option>
              ))}
            </select>
          </div>
        </CardHeader>
        <CardContent className="space-y-4">
          {canWrite && selectedProfileId && (
            <form onSubmit={(e) => void handleAddRule(e)} className="grid grid-cols-1 gap-2 rounded-md border border-border bg-muted/20 p-3 sm:grid-cols-4 sm:items-end">
              <div>
                <Label className="text-xs">Rule Type</Label>
                <select
                  value={newType}
                  onChange={(e) => setNewType(e.target.value)}
                  className="mt-1 h-8 w-full rounded-md border border-input bg-background px-2 text-xs"
                >
                  {RULE_TYPES.map((t) => (
                    <option key={t} value={t}>{t}</option>
                  ))}
                </select>
              </div>
              <div>
                <Label className="text-xs">Source Pattern</Label>
                <Input className="mt-1 h-8 text-xs" value={newPattern} onChange={(e) => setNewPattern(e.target.value)} placeholder="e.g. Agcy Chgs" />
              </div>
              <div>
                <Label className="text-xs">Target Value</Label>
                <Input className="mt-1 h-8 text-xs" value={newTarget} onChange={(e) => setNewTarget(e.target.value)} placeholder="e.g. CHA Clearing" />
              </div>
              <Button type="submit" size="sm" className="h-8 gap-1 text-xs">
                <Plus className="h-3.5 w-3.5" /> Add Rule
              </Button>
            </form>
          )}

          <div className="overflow-auto rounded-md border border-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="text-xs">Rule Type</TableHead>
                  <TableHead className="text-xs">Pattern → Target</TableHead>
                  <TableHead className="text-xs">Confidence</TableHead>
                  <TableHead className="text-xs">Source</TableHead>
                  <TableHead className="text-xs">Enabled</TableHead>
                  <TableHead className="text-right text-xs">Action</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rules.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className="py-6 text-center text-xs text-muted-foreground">
                      No learned or manual vendor rules yet. Edits during proposal review automatically build vendor memory.
                    </TableCell>
                  </TableRow>
                ) : (
                  rules.map((r) => (
                    <TableRow key={r.id}>
                      <TableCell className="text-xs font-mono">{r.ruleType}</TableCell>
                      <TableCell className="text-xs">
                        <span className="text-muted-foreground">{r.sourcePattern}</span> → <span className="font-medium">{r.targetValue}</span>
                      </TableCell>
                      <TableCell className="text-xs">
                        <Badge variant={r.confidence >= 0.7 ? 'default' : 'outline'} className="text-[10px]">
                          {Math.round(r.confidence * 100)}% · {r.hitCount} hit{r.hitCount === 1 ? '' : 's'}
                        </Badge>
                      </TableCell>
                      <TableCell className="text-xs">{r.sourceKind}</TableCell>
                      <TableCell>
                        <Switch
                          checked={r.isEnabled}
                          disabled={!canWrite}
                          onCheckedChange={() => void handleToggle(r)}
                        />
                      </TableCell>
                      <TableCell className="text-right">
                        {canWrite && (
                          <Button type="button" variant="ghost" size="icon" className="h-7 w-7 text-destructive" onClick={() => void handleDelete(r.id)}>
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        )}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
