import * as React from 'react';
import { CheckCircle2, Copy, Sparkles, XCircle } from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { aiService } from '@/services/ai-service';
import {
  gmailAgentService,
  type GmailProposalDetail,
} from '@/services/gmail-agent-service';

export const V2_SUB_PROPOSAL_ACTIONS = new Set([
  'STAGE_BOE',
  'STAGE_EXPENSE_BILL',
  'DRAFT_CUSTOMS_REPLY',
  'STAGE_PAYMENT',
  'ATTACH_COMPLIANCE_DOC',
]);

interface GmailV2SubProposalEditorProps {
  detail: GmailProposalDetail;
  canWrite: boolean;
  onUpdated: (nextDetail: GmailProposalDetail) => void;
  onReject: () => void;
  onIgnore: () => void;
}

export function GmailV2SubProposalEditor({
  detail,
  canWrite,
  onUpdated,
  onReject,
  onIgnore,
}: GmailV2SubProposalEditorProps) {
  const action = detail.summary.proposalAction;
  const isTerminal = ['APPROVED', 'REJECTED', 'IGNORED', 'OBSOLETE'].includes(
    detail.summary.approvalStatus,
  );
  const [saving, setSaving] = React.useState(false);
  const [payloadObj, setPayloadObj] = React.useState<Record<string, any>>({});
  const [candidateRules, setCandidateRules] = React.useState<
    Array<{ id: string; label: string; ruleType: string; sourcePattern: string; targetValue: string }>
  >([]);

  React.useEffect(() => {
    try {
      setPayloadObj(JSON.parse(detail.subPayloadJson || '{}'));
    } catch {
      setPayloadObj({});
    }
    setCandidateRules([]);
  }, [detail.summary.id, detail.subPayloadJson]);

  const appliedRules = detail.appliedVendorRules || [];

  const handleApprove = async () => {
    if (typeof gmailAgentService?.approveSubProposal !== 'function') return;
    setSaving(true);
    try {
      const res = await gmailAgentService.approveSubProposal({
        proposalId: detail.summary.id,
        subPayloadJson: JSON.stringify(payloadObj),
      });
      toast.success(`Approved (${res.approvedEntityType || action})`);
      if (Array.isArray(res.correctionOutcomes)) {
        const nextCands = res.correctionOutcomes
          .filter((o) => o.canSaveAsRule && o.candidateRuleId)
          .map((o) => ({
            id: o.candidateRuleId!,
            label: `${o.sourcePattern} → ${o.targetValue}`,
            ruleType: o.ruleType,
            sourcePattern: o.sourcePattern,
            targetValue: o.targetValue,
          }));
        if (nextCands.length > 0) setCandidateRules(nextCands);
        const promoted = res.correctionOutcomes.filter((o) => o.autoPromoted).length;
        if (promoted > 0) {
          toast.info(`Auto-learned ${promoted} vendor memory rule(s) for future bills`);
        }
      }
      if (res.detail) onUpdated(res.detail);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Approval failed');
    } finally {
      setSaving(false);
    }
  };

  const handleConfirmRule = async (cand: {
    id: string;
    ruleType: string;
    sourcePattern: string;
    targetValue: string;
  }) => {
    if (typeof aiService?.saveVendorRule !== 'function') return;
    try {
      await aiService.saveVendorRule({
        id: cand.id,
        vendorProfileId: String(payloadObj.vendorProfileId || ''),
        ruleType: cand.ruleType,
        sourcePattern: cand.sourcePattern,
        targetValue: cand.targetValue,
        isEnabled: true,
        promoteConfirm: true,
      });
      toast.success('Saved as confirmed vendor rule');
      setCandidateRules((prev) => prev.filter((c) => c.id !== cand.id));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save rule');
    }
  };

  const updateField = (key: string, value: any) => {
    setPayloadObj((prev) => ({ ...prev, [key]: value }));
  };

  const actionTitle: Record<string, string> = {
    STAGE_BOE: 'Stage Bill of Entry (ICEGATE)',
    STAGE_EXPENSE_BILL: 'Stage CHA / Freight Expense Bill',
    DRAFT_CUSTOMS_REPLY: 'Draft Customs Query Reply',
    STAGE_PAYMENT: 'Stage Payment Advice (TT / Wire)',
    ATTACH_COMPLIANCE_DOC: 'Attach Compliance Certificate',
  };

  return (
    <Card>
      <CardHeader className="pb-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <CardTitle className="text-base">{actionTitle[action] || action}</CardTitle>
            <CardDescription className="text-xs">
              {detail.summary.docCategory}
              {detail.summary.siblingCount > 1
                ? ` · Proposal #${detail.summary.proposalSeq} of ${detail.summary.siblingCount} from this email`
                : ''}
            </CardDescription>
          </div>
          <div className="flex items-center gap-1.5">
            {appliedRules.length > 0 && (
              <Badge variant="outline" className="gap-1 border-emerald-500/40 text-emerald-700 dark:text-emerald-300 text-[10px]">
                <Sparkles className="h-3 w-3" />
                {appliedRules.length} Vendor Rule{appliedRules.length > 1 ? 's' : ''} Applied
              </Badge>
            )}
            <Badge variant="outline">{detail.summary.approvalStatus}</Badge>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {action === 'STAGE_BOE' && (
          <div className="grid grid-cols-2 gap-3 text-xs">
            <div>
              <Label className="text-xs">BE Number</Label>
              <Input value={payloadObj.beNumber || ''} disabled={isTerminal} onChange={(e) => updateField('beNumber', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">BE Date</Label>
              <Input type="date" value={payloadObj.beDate || ''} disabled={isTerminal} onChange={(e) => updateField('beDate', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Port Code</Label>
              <Input value={payloadObj.portCode || ''} disabled={isTerminal} onChange={(e) => updateField('portCode', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Challan Number</Label>
              <Input value={payloadObj.challanNumber || ''} disabled={isTerminal} onChange={(e) => updateField('challanNumber', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Assessable Value (INR)</Label>
              <Input type="number" value={payloadObj.assessableValue ?? 0} disabled={isTerminal} onChange={(e) => updateField('assessableValue', Number(e.target.value))} />
            </div>
            <div>
              <Label className="text-xs">Total Duty (INR)</Label>
              <Input type="number" value={payloadObj.totalDuty ?? 0} disabled={isTerminal} onChange={(e) => updateField('totalDuty', Number(e.target.value))} />
            </div>
            <label className="col-span-2 flex items-center gap-2 text-xs text-muted-foreground">
              <input
                type="checkbox"
                className="h-4 w-4 rounded border-input accent-primary"
                checked={Boolean(payloadObj.allowLinkExisting)}
                disabled={isTerminal}
                onChange={(e) => updateField('allowLinkExisting', e.target.checked)}
              />
              Allow linking to an existing active BOE without overwriting its values
            </label>
          </div>
        )}

        {action === 'STAGE_EXPENSE_BILL' && (
          <div className="space-y-3 text-xs">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <Label className="text-xs">Provider ID</Label>
                <Input value={payloadObj.providerId || ''} disabled={isTerminal} onChange={(e) => updateField('providerId', e.target.value)} />
              </div>
              <div>
                <Label className="text-xs">Matched Shipment ID</Label>
                <Input value={payloadObj.matchedShipmentId || ''} disabled={isTerminal} onChange={(e) => updateField('matchedShipmentId', e.target.value)} />
              </div>
              <div>
                <Label className="text-xs">Vendor Invoice No</Label>
                <Input value={payloadObj.vendorInvoiceNo || ''} disabled={isTerminal} onChange={(e) => updateField('vendorInvoiceNo', e.target.value)} />
              </div>
              <div>
                <Label className="text-xs">Invoice Date</Label>
                <Input type="date" value={payloadObj.vendorInvoiceDate || ''} disabled={isTerminal} onChange={(e) => updateField('vendorInvoiceDate', e.target.value)} />
              </div>
              <div>
                <Label className="text-xs">Billed Total Gross (INR)</Label>
                <Input
                  type="number"
                  step="0.01"
                  value={payloadObj.totalGrossInr ?? 0}
                  disabled={isTerminal}
                  onChange={(e) => updateField('totalGrossInr', Number(e.target.value))}
                />
              </div>
              <label className="flex items-center gap-2 pt-5 text-xs text-muted-foreground">
                <input
                  type="checkbox"
                  className="h-4 w-4 rounded border-input accent-primary"
                  checked={Boolean(payloadObj.confirmTotalMismatch)}
                  disabled={isTerminal}
                  onChange={(e) => updateField('confirmTotalMismatch', e.target.checked)}
                />
                Confirm total mismatch (&gt; ₹1 vs server GST)
              </label>
            </div>
            <div className="space-y-2 rounded-md border border-border p-2.5">
              <div className="flex items-center justify-between">
                <span className="font-medium">Extracted Expense Lines</span>
                <span className="text-[10px] text-muted-foreground">GST/TDS recomputed server-side from masters</span>
              </div>
              {(Array.isArray(payloadObj.lines) ? payloadObj.lines : []).map((ln: any, idx: number) => (
                <div key={idx} className="grid grid-cols-4 gap-2 items-center">
                  <Input value={ln.rawLabel || ''} disabled placeholder="Raw Label" />
                  <Input
                    value={ln.expenseTypeName || ''}
                    disabled={isTerminal}
                    placeholder="Expense Type"
                    onChange={(e) => {
                      const next = [...(payloadObj.lines || [])];
                      next[idx] = { ...next[idx], expenseTypeName: e.target.value };
                      updateField('lines', next);
                    }}
                  />
                  <Input
                    type="number"
                    value={ln.amountInr ?? 0}
                    disabled={isTerminal}
                    onChange={(e) => {
                      const next = [...(payloadObj.lines || [])];
                      next[idx] = { ...next[idx], amountInr: Number(e.target.value) };
                      updateField('lines', next);
                    }}
                  />
                  <span className="text-[11px] text-muted-foreground">
                    {ln.aliasApplied ? 'Alias Auto-Applied' : `GST ${(ln.cgstRate || 0) + (ln.sgstRate || 0) + (ln.igstRate || 0)}%`}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}

        {action === 'DRAFT_CUSTOMS_REPLY' && (
          <div className="space-y-2 text-xs">
            <div className="flex items-center justify-between">
              <Label className="text-xs">Draft Reply (review & copy — never auto-sent)</Label>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 gap-1 text-xs"
                onClick={() => {
                  void navigator.clipboard?.writeText(payloadObj.draftReplyText || '');
                  toast.success('Draft reply copied');
                }}
              >
                <Copy className="h-3 w-3" /> Copy Reply
              </Button>
            </div>
            <Textarea
              rows={8}
              value={payloadObj.draftReplyText || ''}
              disabled={isTerminal}
              onChange={(e) => updateField('draftReplyText', e.target.value)}
            />
          </div>
        )}

        {action === 'STAGE_PAYMENT' && (
          <div className="grid grid-cols-2 gap-3 text-xs">
            <div>
              <Label className="text-xs">Supplier ID</Label>
              <Input value={payloadObj.supplierId || ''} disabled={isTerminal} onChange={(e) => updateField('supplierId', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Reference / UTR</Label>
              <Input value={payloadObj.referenceNumber || ''} disabled={isTerminal} onChange={(e) => updateField('referenceNumber', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Currency</Label>
              <Input value={payloadObj.currency || 'USD'} disabled={isTerminal} onChange={(e) => updateField('currency', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Exchange Rate (to INR)</Label>
              <Input type="number" step="0.0001" value={payloadObj.exchangeRate ?? ''} placeholder="Required for non-INR" disabled={isTerminal} onChange={(e) => updateField('exchangeRate', Number(e.target.value))} />
            </div>
            <div>
              <Label className="text-xs">Amount</Label>
              <Input type="number" value={payloadObj.amount ?? 0} disabled={isTerminal} onChange={(e) => updateField('amount', Number(e.target.value))} />
            </div>
            <div>
              <Label className="text-xs">Payment Date</Label>
              <Input type="date" value={payloadObj.paymentDate || ''} disabled={isTerminal} onChange={(e) => updateField('paymentDate', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Matched PO ID</Label>
              <Input value={payloadObj.matchedPoId || ''} disabled={isTerminal} placeholder="PO ID (for PO_ADVANCE)" onChange={(e) => updateField('matchedPoId', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Matched Invoice ID</Label>
              <Input value={payloadObj.matchedInvoiceId || ''} disabled={isTerminal} placeholder="Invoice ID (optional)" onChange={(e) => updateField('matchedInvoiceId', e.target.value)} />
            </div>
          </div>
        )}

        {action === 'ATTACH_COMPLIANCE_DOC' && (
          <div className="grid grid-cols-2 gap-3 text-xs">
            <div>
              <Label className="text-xs">Document Kind</Label>
              <Input value={payloadObj.documentKind || 'OTHER'} disabled={isTerminal} onChange={(e) => updateField('documentKind', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Document Number</Label>
              <Input value={payloadObj.documentNumber || ''} disabled={isTerminal} onChange={(e) => updateField('documentNumber', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Document Date</Label>
              <Input type="date" value={payloadObj.documentDate || ''} disabled={isTerminal} onChange={(e) => updateField('documentDate', e.target.value)} />
            </div>
            <div>
              <Label className="text-xs">Matched Shipment ID</Label>
              <Input value={payloadObj.matchedShipmentId || ''} disabled={isTerminal} onChange={(e) => updateField('matchedShipmentId', e.target.value)} />
            </div>
          </div>
        )}

        {candidateRules.length > 0 && (
          <div className="flex flex-wrap items-center gap-2 rounded-md border border-primary/30 bg-primary/5 p-2.5 text-xs">
            <span className="font-medium text-primary">Save as Vendor Rule?</span>
            {candidateRules.map((c) => (
              <Button
                key={c.id}
                type="button"
                variant="outline"
                size="sm"
                className="h-6 gap-1 text-[11px]"
                onClick={() => void handleConfirmRule(c)}
              >
                <Sparkles className="h-3 w-3" /> {c.label}
              </Button>
            ))}
          </div>
        )}

        {!isTerminal && canWrite && (
          <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border pt-3">
            <Button type="button" variant="outline" size="sm" onClick={onIgnore}>
              Ignore
            </Button>
            <Button type="button" variant="outline" size="sm" className="gap-1 text-destructive" onClick={onReject}>
              <XCircle className="h-3.5 w-3.5" /> Reject
            </Button>
            <Button type="button" size="sm" className="gap-1.5" disabled={saving} onClick={() => void handleApprove()}>
              <CheckCircle2 className="h-3.5 w-3.5" />
              {saving ? 'Approving...' : 'Approve & Stage'}
            </Button>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
