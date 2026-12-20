import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { CopilotDrawer } from './CopilotDrawer';

const mockListConversations = vi.fn();
const mockGetConversationMessages = vi.fn();
const mockSendMessage = vi.fn();
const mockCancelRun = vi.fn();

vi.mock('@/services/copilot-service', () => ({
  copilotService: {
    listConversations: () => mockListConversations(),
    getConversationMessages: (id: string) => mockGetConversationMessages(id),
    sendMessage: (input: unknown) => mockSendMessage(input),
    cancelRun: (id: string) => mockCancelRun(id),
    renameConversation: vi.fn(),
    togglePinConversation: vi.fn(),
    deleteConversation: vi.fn(),
  },
}));

vi.mock('@/contexts/CompanyContext', () => ({
  useCompany: () => ({ currentCompany: { id: 'comp-1', name: 'Demo Imports' } }),
}));

vi.mock('@wailsio/runtime', () => ({
  Events: {
    On: vi.fn(() => () => {}),
  },
}));

describe('CopilotDrawer', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockListConversations.mockResolvedValue([]);
    mockGetConversationMessages.mockResolvedValue([]);
    Element.prototype.scrollIntoView = vi.fn();
  });

  it('does not fetch conversations when closed', () => {
    render(
      <MemoryRouter>
        <CopilotDrawer open={false} onOpenChange={() => {}} />
      </MemoryRouter>,
    );
    expect(mockListConversations).not.toHaveBeenCalled();
  });

  it('loads starter prompts and sends a message with rich KPI blocks', async () => {
    mockSendMessage.mockResolvedValue({
      runId: 'run_1',
      conversation: {
        id: 'conv_1',
        userId: 'u1',
        title: 'Dashboard overview',
        pinned: false,
        createdAt: '',
        updatedAt: '',
      },
      userMessage: {
        id: 'm1',
        conversationId: 'conv_1',
        role: 'user',
        contentMarkdown: 'Overview',
        toolCalls: [],
        blocks: [],
        modelUsed: '',
        promptTokens: 0,
        completionTokens: 0,
        createdAt: '',
      },
      assistantMessage: {
        id: 'm2',
        conversationId: 'conv_1',
        role: 'assistant',
        contentMarkdown: 'All **good**.',
        toolCalls: [{ id: 't1', name: 'get_dashboard_overview', argsJson: '{}', summary: 'ok', durationMs: 5, status: 'OK' }],
        blocks: [{ kind: 'kpi_strip', title: 'Summary', kpis: [{ label: 'Total Shipments', value: '12' }] }],
        modelUsed: 'qwen2.5:14b',
        promptTokens: 100,
        completionTokens: 20,
        createdAt: '',
      },
      usedFallback: false,
      toolCallsCount: 1,
    });

    render(
      <MemoryRouter>
        <CopilotDrawer open={true} onOpenChange={() => {}} />
      </MemoryRouter>,
    );

    await waitFor(() => expect(mockListConversations).toHaveBeenCalledTimes(1));
    expect(screen.getAllByText('Ask Import Manager').length).toBeGreaterThanOrEqual(1);

    const textarea = screen.getByPlaceholderText(/Ask about shipments/i);
    fireEvent.change(textarea, { target: { value: 'Overview' } });
    fireEvent.click(screen.getByRole('button', { name: /Send/i }));

    await waitFor(() => expect(mockSendMessage).toHaveBeenCalledTimes(1));
    expect(await screen.findByText('Total Shipments')).toBeInTheDocument();
    expect(screen.getByText('12')).toBeInTheDocument();
    expect(screen.getByText('get_dashboard_overview')).toBeInTheDocument();
  });

  it('auto-sends prompt from launchRequest when opened and calls onLaunchRequestHandled', async () => {
    const onHandled = vi.fn();
    mockSendMessage.mockResolvedValue({
      runId: 'run_launch',
      conversation: {
        id: 'conv_launch',
        userId: 'u1',
        title: 'Arrivals check',
        pinned: false,
        createdAt: '',
        updatedAt: '',
      },
      userMessage: {
        id: 'm1',
        conversationId: 'conv_launch',
        role: 'user',
        contentMarkdown: 'Check this week arrivals',
        toolCalls: [],
        blocks: [],
        modelUsed: '',
        promptTokens: 0,
        completionTokens: 0,
        createdAt: '',
      },
      assistantMessage: {
        id: 'm2',
        conversationId: 'conv_launch',
        role: 'assistant',
        contentMarkdown: '2 shipments arriving this week.',
        toolCalls: [],
        blocks: [],
        modelUsed: 'qwen2.5:14b',
        promptTokens: 50,
        completionTokens: 12,
        createdAt: '',
      },
      usedFallback: false,
      toolCallsCount: 0,
    });

    render(
      <MemoryRouter>
        <CopilotDrawer
          open={true}
          onOpenChange={() => {}}
          launchRequest={{ id: 42, prompt: 'Check this week arrivals', autoSend: true }}
          onLaunchRequestHandled={onHandled}
        />
      </MemoryRouter>,
    );

    await waitFor(() => expect(mockSendMessage).toHaveBeenCalledTimes(1));
    expect(mockSendMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        conversationId: '',
        message: 'Check this week arrivals',
      }),
    );
    expect(onHandled).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(screen.getByText('2 shipments arriving this week.')).toBeInTheDocument(),
    );
  });
});
