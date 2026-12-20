import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { TallyAIMappingDialog } from '@/components/tally/TallyAIMappingDialog';
import { TallyAIFirewallPanel } from '@/components/tally/TallyAIFirewallPanel';
import { TallyAIDiagnosisDialog } from '@/components/tally/TallyAIDiagnosisDialog';
import { tallyService } from '@/services/tally-service';

vi.mock('@/services/tally-service', () => ({
  tallyService: {
    suggestUnmappedMappings: vi.fn(),
    applyMappingSuggestions: vi.fn(),
    rejectMappingSuggestions: vi.fn(),
    runPrePushAudit: vi.fn(),
    getLatestPrePushAudit: vi.fn(),
    acknowledgeAuditFinding: vi.fn(),
    diagnoseLogError: vi.fn(),
  },
}));

describe('Tally AI Autopilot components', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('TallyAIMappingDialog loads suggestions and applies selected', async () => {
    const onApplied = vi.fn();
    const onOpenChange = vi.fn();
    vi.mocked(tallyService.suggestUnmappedMappings).mockResolvedValue([
      {
        id: 'tam-1',
        mappingKind: 'SUPPLIER',
        sourceEntityId: 'SUP-1',
        sourceEntityName: 'Kuehne Nagel',
        shipmentMode: '',
        suggestedLedger: 'Kuehne Nagel India Pvt Ltd',
        suggestedTdsLedger: '',
        suggestedLineRefSource: '',
        suggestedNarrationLabel: '',
        confidence: 0.95,
        rationale: 'Exact normalized match',
        sourceEngine: 'DETERMINISTIC',
        status: 'PENDING',
        modelUsed: '',
        reviewedBy: '',
        reviewedAt: '',
        createdAt: '',
      },
    ]);
    vi.mocked(tallyService.applyMappingSuggestions).mockResolvedValue(1);

    render(
      <TallyAIMappingDialog open={true} onOpenChange={onOpenChange} onApplied={onApplied} />,
    );

    await waitFor(() => expect(screen.getByText('Kuehne Nagel India Pvt Ltd')).toBeInTheDocument());
    expect(screen.getByText('95%')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /Apply Selected \(1\)/i }));
    await waitFor(() =>
      expect(tallyService.applyMappingSuggestions).toHaveBeenCalledWith(['tam-1']),
    );
    expect(onApplied).toHaveBeenCalled();
  });

  it('TallyAIFirewallPanel runs audit and acknowledges HIGH_RISK finding', async () => {
    const onChanged = vi.fn();
    vi.mocked(tallyService.getLatestPrePushAudit).mockResolvedValue(null);
    vi.mocked(tallyService.runPrePushAudit).mockResolvedValue({
      id: 'tar-1',
      targetKind: 'EXPENSE_VOUCHER',
      targetId: 'EINV-1',
      entryKind: 'EXPENSE_BILL',
      cacheKey: 'ck',
      sourceHash: 'sh1',
      ruleSetVersion: 'v1',
      riskLevel: 'HIGH_RISK',
      summary: 'Flagged pure-agent split',
      modelUsed: 'gpt-4o-mini',
      cached: false,
      createdBy: 'admin',
      createdAt: '',
      findings: [
        {
          id: 'taf-1',
          auditRunId: 'tar-1',
          ruleCode: 'PURE_AGENT_SPLIT',
          severity: 'HIGH_RISK',
          sourceEngine: 'AI',
          title: 'Mixed pass-through charge',
          detail: 'Customs duty inside taxable bill',
          recommendedFix: 'Split reimbursement',
          acknowledgedBy: '',
          acknowledgedAt: '',
          acknowledgeReason: '',
        },
      ],
    });
    vi.mocked(tallyService.acknowledgeAuditFinding).mockResolvedValue({
      id: 'taf-1',
      auditRunId: 'tar-1',
      ruleCode: 'PURE_AGENT_SPLIT',
      severity: 'HIGH_RISK',
      sourceEngine: 'AI',
      title: 'Mixed pass-through charge',
      detail: 'Customs duty inside taxable bill',
      recommendedFix: 'Split reimbursement',
      acknowledgedBy: 'admin',
      acknowledgedAt: '2026-12-20T12:00:00Z',
      acknowledgeReason: 'Confirmed agency service',
    });

    render(
      <TallyAIFirewallPanel
        targetKind="EXPENSE_VOUCHER"
        targetId="EINV-1"
        entryKind="EXPENSE_BILL"
        sourceHash="sh1"
        canPushPerm={true}
        onChanged={onChanged}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /Run AI Compliance Audit/i }));
    await waitFor(() => expect(screen.getByText('Mixed pass-through charge')).toBeInTheDocument());

    fireEvent.change(screen.getByPlaceholderText(/Reason to acknowledge/i), {
      target: { value: 'Confirmed agency service' },
    });
    fireEvent.click(screen.getByRole('button', { name: /^Acknowledge$/i }));

    await waitFor(() =>
      expect(tallyService.acknowledgeAuditFinding).toHaveBeenCalledWith(
        'taf-1',
        'Confirmed agency service',
      ),
    );
    await waitFor(() => expect(screen.getByText('ACKNOWLEDGED')).toBeInTheDocument());
  });

  it('TallyAIDiagnosisDialog renders deterministic error diagnosis', async () => {
    vi.mocked(tallyService.diagnoseLogError).mockResolvedValue({
      logKind: 'SHIPMENT',
      logId: 'log-1',
      status: 'FAILED',
      rootCause: 'Missing Tally ledger',
      explanation: 'Ledger does not exist in Tally',
      recommendedAction: 'SYNC_MASTERS',
      actionSteps: ['Run Sync from Tally', 'Remap ledger'],
      sourceEngine: 'DETERMINISTIC',
      modelUsed: '',
    });

    render(
      <TallyAIDiagnosisDialog open={true} onOpenChange={vi.fn()} logKind="SHIPMENT" logId="log-1" />,
    );

    await waitFor(() => expect(screen.getByText('Missing Tally ledger')).toBeInTheDocument());
    expect(screen.getByText('SYNC_MASTERS')).toBeInTheDocument();
    expect(screen.getByText('Run Sync from Tally')).toBeInTheDocument();
  });
});
