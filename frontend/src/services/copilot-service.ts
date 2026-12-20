import * as RawCopilotBindings from '../../bindings/github.com/janayuv/import-manager-next/backend/services/ai_copilot/controlservice.js';
import { wrapServiceBindings } from '@/lib/rpc';
import type {
  CopilotConversation,
  CopilotMessage,
  CopilotSendInput,
  CopilotSendResult,
  CopilotToolTrace,
  CopilotUIBlock,
  CopilotKPIItem,
  CopilotTableBlock,
  CopilotChartBlock,
  CopilotEntityLink,
} from '../../bindings/github.com/janayuv/import-manager-next/backend/models/models.js';

export type {
  CopilotConversation,
  CopilotMessage,
  CopilotSendInput,
  CopilotSendResult,
  CopilotToolTrace,
  CopilotUIBlock,
  CopilotKPIItem,
  CopilotTableBlock,
  CopilotChartBlock,
  CopilotEntityLink,
};

const CopilotAPI = wrapServiceBindings(RawCopilotBindings);

export const copilotService = {
  listConversations: (): Promise<CopilotConversation[]> => CopilotAPI.ListConversations(),
  getConversationMessages: (conversationId: string): Promise<CopilotMessage[]> =>
    CopilotAPI.GetConversationMessages(conversationId),
  sendMessage: (input: CopilotSendInput): Promise<CopilotSendResult> =>
    CopilotAPI.SendMessage(input),
  cancelRun: (runId: string): Promise<boolean> => CopilotAPI.CancelRun(runId),
  renameConversation: (conversationId: string, title: string): Promise<CopilotConversation> =>
    CopilotAPI.RenameConversation(conversationId, title),
  togglePinConversation: (conversationId: string, pinned: boolean): Promise<CopilotConversation> =>
    CopilotAPI.TogglePinConversation(conversationId, pinned),
  deleteConversation: (conversationId: string): Promise<void> =>
    CopilotAPI.DeleteConversation(conversationId),
};
