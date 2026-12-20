import * as RawGmailAgentBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/gmail_agent/service.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  ApproveGmailInvoiceLineInput,
  ApproveGmailProposalInput,
  ApproveGmailSubProposalInput,
  ApproveGmailSubProposalResult,
  GmailAgentConfig,
  GmailAttachmentPayload,
  GmailDiffField,
  GmailEmailAttachmentInfo,
  GmailExtractedContainer,
  GmailExtractedLine,
  GmailExtractedPayload,
  GmailMissingMastersAlert,
  GmailMissingPartInfo,
  GmailOAuthClientInput,
  GmailOAuthStatus,
  GmailPendingAttachment,
  GmailPreparedAttachmentInput,
  GmailProposalDetail,
  GmailProposalDiff,
  GmailProposalSummary,
  GmailSyncCounts,
  GmailSyncResult,
  SaveGmailAgentConfigInput,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  ApproveGmailInvoiceLineInput,
  ApproveGmailProposalInput,
  ApproveGmailSubProposalInput,
  ApproveGmailSubProposalResult,
  GmailAgentConfig,
  GmailAttachmentPayload,
  GmailDiffField,
  GmailEmailAttachmentInfo,
  GmailExtractedContainer,
  GmailExtractedLine,
  GmailExtractedPayload,
  GmailMissingMastersAlert,
  GmailMissingPartInfo,
  GmailOAuthClientInput,
  GmailOAuthStatus,
  GmailPendingAttachment,
  GmailPreparedAttachmentInput,
  GmailProposalDetail,
  GmailProposalDiff,
  GmailProposalSummary,
  GmailSyncCounts,
  GmailSyncResult,
  SaveGmailAgentConfigInput,
};

const GmailAgentBindings = wrapServiceBindings(RawGmailAgentBindings);

export const gmailAgentService = {
  getOAuthStatus: (): Promise<GmailOAuthStatus> => GmailAgentBindings.GetOAuthStatus(),
  saveClientConfig: (input: GmailOAuthClientInput): Promise<void> =>
    GmailAgentBindings.SaveClientConfig(input),
  startOAuthFlow: (): Promise<string> => GmailAgentBindings.StartOAuthFlow(),
  completeOAuthCode: (code: string, state: string): Promise<GmailOAuthStatus> =>
    GmailAgentBindings.CompleteOAuthCode(code, state),
  testConnection: (): Promise<GmailOAuthStatus> => GmailAgentBindings.TestConnection(),
  disconnect: (): Promise<void> => GmailAgentBindings.Disconnect(),
  getConfig: (): Promise<GmailAgentConfig> => GmailAgentBindings.GetConfig(),
  saveConfig: (input: SaveGmailAgentConfigInput): Promise<GmailAgentConfig> =>
    GmailAgentBindings.SaveConfig(input),
  syncNow: (): Promise<GmailSyncResult> => GmailAgentBindings.SyncNow(),
  listPendingAttachmentPreps: (): Promise<GmailPendingAttachment[]> =>
    GmailAgentBindings.ListPendingAttachmentPreps(),
  getAttachmentPayload: (attachmentId: string): Promise<GmailAttachmentPayload> =>
    GmailAgentBindings.GetAttachmentPayload(attachmentId),
  submitPreparedEmail: (
    emailId: string,
    prepared: GmailPreparedAttachmentInput[],
    imageDataUrls: string[],
  ): Promise<GmailProposalDetail> =>
    GmailAgentBindings.SubmitPreparedEmail(emailId, prepared, imageDataUrls),
  processPendingAIEmails: (): Promise<void> => GmailAgentBindings.ProcessPendingAIEmails(),
  listProposals: (statusFilter: string): Promise<GmailProposalSummary[]> =>
    GmailAgentBindings.ListProposals(statusFilter),
  getProposalDetail: (proposalId: string): Promise<GmailProposalDetail> =>
    GmailAgentBindings.GetProposalDetail(proposalId),
  getPendingCount: (): Promise<GmailSyncCounts> => GmailAgentBindings.GetPendingCount(),
  recheckMasters: (proposalId: string): Promise<GmailProposalDetail> =>
    GmailAgentBindings.RecheckMasters(proposalId),
  recheckMastersWithSupplier: (proposalId: string, supplierId: string): Promise<GmailProposalDetail> =>
    GmailAgentBindings.RecheckMastersWithSupplier(proposalId, supplierId),
  recheckMastersWithOverrides: (
    proposalId: string,
    supplierId: string,
    editedLines: ApproveGmailInvoiceLineInput[]
  ): Promise<GmailProposalDetail> =>
    GmailAgentBindings.RecheckMastersWithOverrides(proposalId, supplierId, editedLines),
  reAnalyzeProposal: (proposalId: string): Promise<GmailProposalDetail> =>
    GmailAgentBindings.ReAnalyzeProposal(proposalId),
  reAnalyzeProposalWithInstruction: (proposalId: string, instruction: string): Promise<GmailProposalDetail> =>
    GmailAgentBindings.ReAnalyzeProposalWithInstruction(proposalId, instruction),
  approveProposal: (input: ApproveGmailProposalInput): Promise<GmailProposalDetail> =>
    GmailAgentBindings.ApproveProposal(input),
  approveSubProposal: (
    input: ApproveGmailSubProposalInput,
  ): Promise<ApproveGmailSubProposalResult> => GmailAgentBindings.ApproveSubProposal(input),
  rejectProposal: (proposalId: string, reason: string): Promise<GmailProposalDetail> =>
    GmailAgentBindings.RejectProposal(proposalId, reason),
  ignoreProposal: (proposalId: string): Promise<GmailProposalDetail> =>
    GmailAgentBindings.IgnoreProposal(proposalId),
};
