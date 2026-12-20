import * as React from 'react';
import { CheckCircle2, Loader2, ShieldAlert, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import {
  tallyService,
  type TallyAIAuditReport,
} from '@/services/tally-service';

interface TallyAIFirewallPanelProps {
  targetKind: 'SHIPMENT_VOUCHER' | 'EXPENSE_VOUCHER';
  targetId: string;
  entryKind: string;
  sourceHash: string;
  canPushPerm: boolean;
  onChanged?: () => void;
}

const RISK_BADGE_VARIANT: Record<string, 'success' | 'secondary' | 'warning' | 'destructive' | 'outline'> = {
  CLEAN: 'success',
  INFO: 'secondary',
  WARN: 'warning',
  HIGH_RISK: 'destructive',
};

export function TallyAIFirewallPanel({
  targetKind,
  targetId,
  entryKind,
  sourceHash,
  canPushPerm,
  onChanged,
}: TallyAIFirewallPanelProps) {
  const [report, setReport] = React.useState<TallyAIAuditReport | null>(null);
  const [running, setRunning] = React.useState(false);
  const [ackReasons, setAckReasons] = React.useState<Record<string, string>>({});
  const [ackingId, setAckingId] = React.useState<string | null>(null);

  React.useEffect(() => {
    let active = true;
    setReport(null);
    if (
      !targetId ||
      !entryKind ||
      typeof tallyService?.getLatestPrePushAudit !== 'function'
    ) {
      return;
    }
    const maybePromise = tallyService.getLatestPrePushAudit(
      targetKind,
      targetId,
      entryKind,
      sourceHash,
    );
    if (maybePromise && typeof maybePromise.then === 'function') {
      void maybePromise
        .then((res) => {
          if (active && res) {
            setReport(res);
          }
        })
        .catch(() => {
          // Optional in isolated mocks.
        });
    }
    return () => {
      active = false;
    };
  }, [targetKind, targetId, entryKind, sourceHash]);

  if (typeof tallyService?.runPrePushAudit !== 'function') {
    return null;
  }

  const handleRunAudit = async () => {
    setRunning(true);
    try {
      const res = await tallyService.runPrePushAudit(targetKind, targetId, entryKind);
      setReport(res);
      if (res.riskLevel === 'CLEAN') {
        toast.success('Compliance & AI Firewall audit clean.');
      } else if (res.riskLevel === 'HIGH_RISK') {
        toast.warning('Compliance audit flagged HIGH_RISK finding(s).');
      } else {
        toast.info(`Compliance audit completed (${res.riskLevel}).`);
      }
      onChanged?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setRunning(false);
    }
  };

  const handleAcknowledge = async (findingId: string) => {
    const reason = (ackReasons[findingId] || '').trim();
    if (!reason) {
      toast.error('Enter an acknowledge reason first.');
      return;
    }
    setAckingId(findingId);
    try {
      const updated = await tallyService.acknowledgeAuditFinding(findingId, reason);
      setReport((prev) =>
        prev
          ? {
              ...prev,
              findings: (prev.findings ?? []).map((f) =>
                f.id === updated.id ? updated : f,
              ),
            }
          : prev,
      );
      setAckReasons((prev) => ({ ...prev, [findingId]: '' }));
      toast.success('Finding acknowledged.');
      onChanged?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err));
    } finally {
      setAckingId(null);
    }
  };

  return (
    <div className="rounded-md border border-border bg-muted/20 p-3 space-y-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="space-y-0.5">
          <div className="flex items-center gap-2">
            <h4 className="flex items-center gap-1.5 text-xs font-semibold">
              <Sparkles className="h-3.5 w-3.5 text-primary" />
              Compliance &amp; AI Firewall (Check 6)
            </h4>
            {report && (
              <Badge variant={RISK_BADGE_VARIANT[report.riskLevel] ?? 'outline'} className="text-[10px]">
                {report.riskLevel}
              </Badge>
            )}
            {report?.cached && (
              <Badge variant="outline" className="text-[10px]">
                Cached
              </Badge>
            )}
          </div>
          <p className="text-[11px] text-muted-foreground">
            Checks fuzzy duplicates, TDS drift, round-off anomalies, pure-agent splits, and RCM treatment before push.
          </p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!canPushPerm || running}
          onClick={() => void handleRunAudit()}
          className="gap-1.5"
        >
          {running ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
          ) : (
            <ShieldAlert className="h-3.5 w-3.5" />
          )}
          Run AI Compliance Audit
        </Button>
      </div>

      {report && (
        <div className="space-y-1.5 pt-1">
          {report.summary && (
            <p className="text-[11px] text-muted-foreground">{report.summary}</p>
          )}
          {(report.findings ?? []).map((f) => {
            const isAcked = Boolean(f.acknowledgedAt);
            const canAck =
              canPushPerm &&
              !isAcked &&
              (f.severity === 'WARN' || f.severity === 'HIGH_RISK');
            return (
              <div
                key={f.id}
                className="rounded border border-border bg-card px-2.5 py-2 text-xs space-y-1.5"
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-medium">{f.title}</span>
                      <Badge variant="outline" className="font-mono text-[10px]">
                        {f.ruleCode}
                      </Badge>
                      <Badge variant="secondary" className="text-[10px]">
                        {f.sourceEngine}
                      </Badge>
                    </div>
                    <p className="mt-0.5 text-[11px] text-muted-foreground break-words">
                      {f.detail}
                    </p>
                    {f.recommendedFix && (
                      <p className="mt-0.5 text-[11px] text-foreground/80">
                        Fix: {f.recommendedFix}
                      </p>
                    )}
                  </div>
                  <Badge
                    variant={
                      isAcked
                        ? 'success'
                        : RISK_BADGE_VARIANT[f.severity] ?? 'outline'
                    }
                    className="shrink-0 text-[10px]"
                  >
                    {isAcked ? 'ACKNOWLEDGED' : f.severity}
                  </Badge>
                </div>
                {isAcked && (
                  <div className="flex items-center gap-1 text-[11px] text-emerald-700 dark:text-emerald-300">
                    <CheckCircle2 className="h-3 w-3" />
                    <span>
                      Acknowledged by {f.acknowledgedBy}: {f.acknowledgeReason}
                    </span>
                  </div>
                )}
                {canAck && (
                  <div className="flex flex-wrap items-center gap-2 pt-0.5">
                    <Input
                      value={ackReasons[f.id] || ''}
                      onChange={(e) =>
                        setAckReasons((prev) => ({
                          ...prev,
                          [f.id]: e.target.value,
                        }))
                      }
                      placeholder="Reason to acknowledge..."
                      className="h-7 flex-1 min-w-[180px] text-xs"
                    />
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      className="h-7 px-2.5 text-xs"
                      disabled={ackingId === f.id || !(ackReasons[f.id] || '').trim()}
                      onClick={() => void handleAcknowledge(f.id)}
                    >
                      {ackingId === f.id ? (
                        <Loader2 className="mr-1 h-3 w-3 animate-spin" />
                      ) : null}
                      Acknowledge
                    </Button>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
