import * as React from 'react';
import { useNavigate } from 'react-router-dom';
import { Events } from '@wailsio/runtime';
import DOMPurify from 'dompurify';
import {
  Bot,
  Check,
  Loader2,
  Maximize2,
  Minimize2,
  MessageSquarePlus,
  PanelLeft,
  Pencil,
  Pin,
  PinOff,
  Send,
  Square,
  Trash2,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { useCompany } from '@/contexts/CompanyContext';
import {
  copilotService,
  type CopilotConversation,
  type CopilotMessage,
  type CopilotToolTrace,
  type CopilotUIBlock,
} from '@/services/copilot-service';
import { CopilotRichBlocks } from './CopilotRichBlocks';
import { cn } from '@/lib/utils';

interface CopilotLaunchRequest {
  id: number;
  prompt: string;
  autoSend?: boolean;
}

interface CopilotDrawerProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  launchRequest?: CopilotLaunchRequest | null;
  onLaunchRequestHandled?: () => void;
}

const STARTER_PROMPTS = [
  'Give me a FY 2026-27 dashboard overview with overdue shipments',
  'Which RoDTEP scrips are expiring in the next 90 days?',
  'Check our CEPA duty savings and missing COO alerts',
  'Indha month CHA & freight expenses breakdown sollu',
  'Simulate landed cost for USD 25,000 at FX 86.5 vs +2 INR',
];

function renderSafeMarkdown(raw: string): string {
  const escaped = raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
  const html = escaped
    .replace(/```([\s\S]*?)```/g, '<pre class="my-2 overflow-x-auto rounded bg-muted p-2 text-[11px]"><code>$1</code></pre>')
    .replace(/`([^`\n]+)`/g, '<code class="rounded bg-muted px-1 py-0.5 text-[11px]">$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
    .replace(/\*([^*\n]+)\*/g, '<em>$1</em>')
    .replace(/^### (.+)$/gm, '<h4 class="mt-2 mb-1 text-xs font-semibold">$1</h4>')
    .replace(/^## (.+)$/gm, '<h3 class="mt-2.5 mb-1 text-sm font-semibold">$1</h3>')
    .replace(/^[-*] (.+)$/gm, '<li class="ml-4 list-disc">$1</li>')
    .replace(/\n/g, '<br />');
  return DOMPurify.sanitize(html);
}

function makeRunId(): string {
  return `run_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`;
}

export function CopilotDrawer({
  open,
  onOpenChange,
  launchRequest,
  onLaunchRequestHandled,
}: CopilotDrawerProps) {
  const navigate = useNavigate();
  const { currentCompany } = useCompany();
  const companyId = currentCompany?.id ?? '';

  const [fullscreen, setFullscreen] = React.useState(false);
  const [sidebarOpen, setSidebarOpen] = React.useState(true);
  const [conversations, setConversations] = React.useState<CopilotConversation[]>([]);
  const [activeConvId, setActiveConvId] = React.useState<string>('');
  const [messages, setMessages] = React.useState<CopilotMessage[]>([]);
  const [draft, setDraft] = React.useState('');
  const [sending, setSending] = React.useState(false);
  const [activeRunId, setActiveRunId] = React.useState<string>('');
  const [streamingText, setStreamingText] = React.useState('');
  const [liveTraces, setLiveTraces] = React.useState<CopilotToolTrace[]>([]);
  const [liveBlocks, setLiveBlocks] = React.useState<CopilotUIBlock[]>([]);
  const [editingConvId, setEditingConvId] = React.useState<string | null>(null);
  const [editingTitle, setEditingTitle] = React.useState('');
  const scrollEndRef = React.useRef<HTMLDivElement | null>(null);
  const lastLaunchIdRef = React.useRef<number | null>(null);

  const loadConversations = React.useCallback(async () => {
    if (typeof copilotService?.listConversations !== 'function') return;
    try {
      const maybePromise = copilotService.listConversations();
      if (!maybePromise || typeof maybePromise.then !== 'function') return;
      const list = await maybePromise;
      setConversations(Array.isArray(list) ? list : []);
    } catch {
      // Quietly ignore if unauthenticated or unavailable while closed.
    }
  }, []);

  const loadMessages = React.useCallback(async (convId: string) => {
    if (!convId || typeof copilotService?.getConversationMessages !== 'function') {
      setMessages([]);
      return;
    }
    try {
      const maybePromise = copilotService.getConversationMessages(convId);
      if (!maybePromise || typeof maybePromise.then !== 'function') return;
      const msgs = await maybePromise;
      setMessages(Array.isArray(msgs) ? msgs : []);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to load conversation');
    }
  }, []);

  // Reset state whenever the active company switches so chats never leak across companies.
  const prevCompanyIdRef = React.useRef(companyId);
  React.useEffect(() => {
    if (prevCompanyIdRef.current === companyId) return;
    prevCompanyIdRef.current = companyId;
    setActiveConvId('');
    setMessages([]);
    setConversations([]);
    setStreamingText('');
    setLiveTraces([]);
    setLiveBlocks([]);
    setSending(false);
    setActiveRunId('');
    if (open) {
      void loadConversations();
    }
  }, [companyId, open, loadConversations]);

  // Load conversations ONLY when the drawer opens (keeps AppShell mount lightweight & tests green).
  React.useEffect(() => {
    if (open) {
      void loadConversations();
    }
  }, [open, loadConversations]);

  // Subscribe to streaming Wails events while open.
  React.useEffect(() => {
    if (!open || typeof Events?.On !== 'function') return;
    const unsubs: Array<() => void> = [];
    const safeOn = (name: string, cb: (payload: any) => void) => {
      const unsub = Events.On(name, (ev: any) => {
        const data = ev?.data ?? ev;
        cb(data);
      });
      if (typeof unsub === 'function') unsubs.push(unsub);
    };

    safeOn('copilot:run_started', (d) => {
      if (d?.runId && d.runId === activeRunId && d.conversationId) {
        setActiveConvId(d.conversationId);
      }
    });
    safeOn('copilot:tool_start', (d) => {
      if (!d || (activeRunId && d.runId !== activeRunId)) return;
      setLiveTraces((prev) => [
        ...prev,
        { id: d.toolId || String(prev.length + 1), name: d.toolName || 'tool', argsJson: '', summary: 'Running...', durationMs: 0, status: 'OK' },
      ]);
    });
    safeOn('copilot:tool_done', (d) => {
      if (!d?.trace || (activeRunId && d.runId !== activeRunId)) return;
      setLiveTraces((prev) => {
        const idx = prev.findIndex((t) => t.id === d.trace.id);
        if (idx === -1) return [...prev, d.trace];
        const next = [...prev];
        next[idx] = d.trace;
        return next;
      });
    });
    safeOn('copilot:delta', (d) => {
      if (!d || (activeRunId && d.runId !== activeRunId)) return;
      if (typeof d.delta === 'string') {
        setStreamingText((prev) => prev + d.delta);
      }
    });
    safeOn('copilot:blocks', (d) => {
      if (!d || (activeRunId && d.runId !== activeRunId)) return;
      if (Array.isArray(d.blocks)) {
        setLiveBlocks(d.blocks);
      }
    });
    safeOn('copilot:error', (d) => {
      if (!d || (activeRunId && d.runId !== activeRunId)) return;
      setSending(false);
    });

    return () => {
      for (const fn of unsubs) fn();
    };
  }, [open, activeRunId]);

  React.useEffect(() => {
    scrollEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, streamingText, liveTraces]);

  const handleSend = React.useCallback(
    async (textOverride?: string, forceNewConversation = false) => {
      const text = (textOverride ?? draft).trim();
      if (!text || sending) return;
      const runId = makeRunId();
      const targetConvId = forceNewConversation ? '' : activeConvId;
      setDraft('');
      setSending(true);
      setActiveRunId(runId);
      setStreamingText('');
      setLiveTraces([]);
      setLiveBlocks([]);

      const tempUserMsg: CopilotMessage = {
        id: `temp_${runId}`,
        conversationId: targetConvId,
        role: 'user',
        contentMarkdown: text,
        toolCalls: [],
        blocks: [],
        modelUsed: '',
        promptTokens: 0,
        completionTokens: 0,
        createdAt: new Date().toISOString(),
      };
      setMessages((prev) => (forceNewConversation ? [tempUserMsg] : [...prev, tempUserMsg]));

      try {
        const res = await copilotService.sendMessage({
          conversationId: targetConvId,
          message: text,
          runId,
        });
        if (res?.conversation?.id) {
          setActiveConvId(res.conversation.id);
        }
        setMessages((prev) => {
          const withoutTemp = prev.filter((m) => m.id !== tempUserMsg.id);
          const additions: CopilotMessage[] = [];
          if (res?.userMessage) additions.push(res.userMessage);
          if (res?.assistantMessage) additions.push(res.assistantMessage);
          return [...withoutTemp, ...additions];
        });
        setStreamingText('');
        setLiveTraces([]);
        setLiveBlocks([]);
        void loadConversations();
      } catch (err) {
        const msg = err instanceof Error ? err.message : 'Copilot request failed';
        toast.error(msg);
        setMessages((prev) => prev.filter((m) => m.id !== tempUserMsg.id));
        setDraft(text);
      } finally {
        setSending(false);
        setActiveRunId('');
      }
    },
    [activeConvId, draft, loadConversations, sending],
  );

  React.useEffect(() => {
    if (!open || !launchRequest || !launchRequest.prompt.trim()) return;
    if (lastLaunchIdRef.current === launchRequest.id) return;
    lastLaunchIdRef.current = launchRequest.id;

    const promptText = launchRequest.prompt.trim();
    setActiveConvId('');
    setMessages([]);
    setStreamingText('');
    setLiveTraces([]);
    setLiveBlocks([]);

    if (launchRequest.autoSend && !sending) {
      void handleSend(promptText, true);
    } else {
      setDraft(promptText);
    }
    onLaunchRequestHandled?.();
  }, [open, launchRequest, sending, handleSend, onLaunchRequestHandled]);

  const handleStop = React.useCallback(async () => {
    if (!activeRunId) return;
    try {
      await copilotService.cancelRun(activeRunId);
    } catch {
      // Ignore cancel errors.
    }
    setSending(false);
    setActiveRunId('');
  }, [activeRunId]);

  const handleNewChat = () => {
    setActiveConvId('');
    setMessages([]);
    setStreamingText('');
    setLiveTraces([]);
    setLiveBlocks([]);
  };

  const handleSelectConv = (conv: CopilotConversation) => {
    setActiveConvId(conv.id);
    setStreamingText('');
    setLiveTraces([]);
    setLiveBlocks([]);
    void loadMessages(conv.id);
  };

  const handleTogglePin = async (conv: CopilotConversation, e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      await copilotService.togglePinConversation(conv.id, !conv.pinned);
      void loadConversations();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to pin conversation');
    }
  };

  const handleDeleteConv = async (conv: CopilotConversation, e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      await copilotService.deleteConversation(conv.id);
      if (activeConvId === conv.id) handleNewChat();
      void loadConversations();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to delete conversation');
    }
  };

  const commitRename = async (convId: string) => {
    const clean = editingTitle.trim();
    setEditingConvId(null);
    if (!clean) return;
    try {
      await copilotService.renameConversation(convId, clean);
      void loadConversations();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to rename conversation');
    }
  };

  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end"
      role="dialog"
      aria-modal="true"
      aria-label="Ask Import Manager AI Copilot"
    >
      <div
        className="fixed inset-0 bg-black/40 backdrop-blur-xs"
        onClick={() => onOpenChange(false)}
      />
      <div
        className={cn(
          'relative z-10 flex h-full w-full flex-col border-l border-border bg-card shadow-2xl transition-all duration-200',
          fullscreen ? 'max-w-full' : 'max-w-3xl',
        )}
      >
        {/* Header */}
        <div className="flex h-12 shrink-0 items-center justify-between border-b border-border px-3">
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={() => setSidebarOpen((p) => !p)}
              aria-label="Toggle chat history"
            >
              <PanelLeft className="h-4 w-4" />
            </Button>
            <Bot className="h-4 w-4 text-primary" />
            <span className="text-sm font-semibold">Ask Import Manager</span>
            <Badge variant="outline" className="text-[10px]">
              Read-Only AI
            </Badge>
          </div>
          <div className="flex items-center gap-1">
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={handleNewChat}
              title="New conversation"
              aria-label="New conversation"
            >
              <MessageSquarePlus className="h-4 w-4" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={() => setFullscreen((p) => !p)}
              title={fullscreen ? 'Exit fullscreen' : 'Fullscreen'}
              aria-label={fullscreen ? 'Exit fullscreen' : 'Fullscreen'}
            >
              {fullscreen ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-7 w-7"
              onClick={() => onOpenChange(false)}
              aria-label="Close AI Copilot"
            >
              <X className="h-4 w-4" />
            </Button>
          </div>
        </div>

        {/* Body */}
        <div className="flex min-h-0 flex-1">
          {sidebarOpen && (
            <aside className="hidden w-56 shrink-0 flex-col border-r border-border bg-muted/20 sm:flex">
              <div className="p-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-8 w-full justify-start gap-1.5 text-xs"
                  onClick={handleNewChat}
                >
                  <MessageSquarePlus className="h-3.5 w-3.5" />
                  New Chat
                </Button>
              </div>
              <div className="flex-1 space-y-0.5 overflow-y-auto px-2 pb-2">
                {conversations.length === 0 && (
                  <p className="px-2 py-4 text-center text-[11px] text-muted-foreground">
                    No saved chats yet.
                  </p>
                )}
                {conversations.map((conv) => (
                  <div
                    key={conv.id}
                    onClick={() => handleSelectConv(conv)}
                    className={cn(
                      'group flex cursor-pointer items-center justify-between gap-1 rounded-md px-2 py-1.5 text-xs transition hover:bg-muted',
                      activeConvId === conv.id && 'bg-primary/10 text-primary font-medium',
                    )}
                  >
                    {editingConvId === conv.id ? (
                      <div className="flex flex-1 items-center gap-1" onClick={(e) => e.stopPropagation()}>
                        <input
                          value={editingTitle}
                          onChange={(e) => setEditingTitle(e.target.value)}
                          onKeyDown={(e) => e.key === 'Enter' && void commitRename(conv.id)}
                          className="h-6 min-w-0 flex-1 rounded border border-input bg-background px-1 text-[11px]"
                          autoFocus
                        />
                        <button type="button" onClick={() => void commitRename(conv.id)} aria-label="Save title">
                          <Check className="h-3 w-3 text-emerald-600" />
                        </button>
                      </div>
                    ) : (
                      <>
                        <span className="min-w-0 flex-1 truncate">{conv.title}</span>
                        <div className="hidden items-center gap-0.5 group-hover:flex">
                          <button
                            type="button"
                            onClick={(e) => void handleTogglePin(conv, e)}
                            title={conv.pinned ? 'Unpin' : 'Pin'}
                            aria-label={conv.pinned ? 'Unpin conversation' : 'Pin conversation'}
                          >
                            {conv.pinned ? <PinOff className="h-3 w-3" /> : <Pin className="h-3 w-3" />}
                          </button>
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation();
                              setEditingConvId(conv.id);
                              setEditingTitle(conv.title);
                            }}
                            title="Rename"
                            aria-label="Rename conversation"
                          >
                            <Pencil className="h-3 w-3" />
                          </button>
                          <button
                            type="button"
                            onClick={(e) => void handleDeleteConv(conv, e)}
                            title="Delete"
                            aria-label="Delete conversation"
                          >
                            <Trash2 className="h-3 w-3 text-destructive" />
                          </button>
                        </div>
                      </>
                    )}
                  </div>
                ))}
              </div>
            </aside>
          )}

          {/* Chat Pane */}
          <div className="flex min-w-0 flex-1 flex-col">
            <div className="flex-1 overflow-y-auto p-4 space-y-4">
              {messages.length === 0 && !sending && (
                <div className="flex h-full flex-col items-center justify-center text-center">
                  <div className="flex h-11 w-11 items-center justify-center rounded-full bg-primary/10 text-primary">
                    <Bot className="h-5 w-5" />
                  </div>
                  <h3 className="mt-3 text-sm font-semibold">Ask Import Manager</h3>
                  <p className="mt-1 max-w-sm text-xs text-muted-foreground">
                    Live, read-only ERP Copilot grounded in your shipments, BOEs, landed cost, RoDTEP, CEPA, and Tally logs. Ask in English, Tamil, or Tanglish.
                  </p>
                  <div className="mt-4 flex max-w-md flex-wrap justify-center gap-2">
                    {STARTER_PROMPTS.map((prompt) => (
                      <button
                        key={prompt}
                        type="button"
                        onClick={() => void handleSend(prompt)}
                        className="rounded-full border border-border bg-muted/40 px-3 py-1.5 text-left text-[11px] text-foreground transition hover:border-primary/50 hover:bg-primary/5"
                      >
                        {prompt}
                      </button>
                    ))}
                  </div>
                </div>
              )}

              {messages.map((msg) => (
                <div
                  key={msg.id}
                  className={cn(
                    'flex flex-col',
                    msg.role === 'user' ? 'items-end' : 'items-start',
                  )}
                >
                  <div
                    className={cn(
                      'max-w-[92%] rounded-xl px-3.5 py-2.5 text-xs leading-relaxed',
                      msg.role === 'user'
                        ? 'bg-primary text-primary-foreground'
                        : 'border border-border bg-muted/30 text-foreground',
                    )}
                  >
                    {msg.role === 'assistant' && msg.toolCalls && msg.toolCalls.length > 0 && (
                      <div className="mb-2 flex flex-wrap gap-1">
                        {msg.toolCalls.map((tc, i) => (
                          <span
                            key={`${tc.id}-${i}`}
                            title={tc.summary}
                            className={cn(
                              'inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-mono text-[10px]',
                              tc.status === 'ERROR'
                                ? 'bg-destructive/15 text-destructive'
                                : 'bg-background text-muted-foreground border border-border/60',
                            )}
                          >
                            {tc.name}
                          </span>
                        ))}
                      </div>
                    )}
                    {msg.role === 'user' ? (
                      <div className="whitespace-pre-wrap">{msg.contentMarkdown}</div>
                    ) : (
                      <div
                        className="prose-sm max-w-none space-y-1"
                        dangerouslySetInnerHTML={{ __html: renderSafeMarkdown(msg.contentMarkdown) }}
                      />
                    )}
                    {msg.role === 'assistant' && msg.blocks && msg.blocks.length > 0 && (
                      <CopilotRichBlocks
                        blocks={msg.blocks}
                        onNavigate={(route) => {
                          onOpenChange(false);
                          navigate(route);
                        }}
                      />
                    )}
                  </div>
                  {msg.role === 'assistant' && msg.modelUsed && (
                    <span className="mt-1 px-1 text-[10px] text-muted-foreground">
                      {msg.modelUsed}
                      {msg.promptTokens + msg.completionTokens > 0
                        ? ` · ${msg.promptTokens + msg.completionTokens} tok`
                        : ''}
                    </span>
                  )}
                </div>
              ))}

              {sending && (
                <div className="flex flex-col items-start">
                  <div className="max-w-[92%] rounded-xl border border-border bg-muted/30 px-3.5 py-2.5 text-xs">
                    {liveTraces.length > 0 && (
                      <div className="mb-2 flex flex-wrap gap-1">
                        {liveTraces.map((tc, i) => (
                          <span
                            key={`live-${tc.id}-${i}`}
                            className="inline-flex items-center gap-1 rounded border border-primary/30 bg-background px-1.5 py-0.5 font-mono text-[10px] text-primary"
                          >
                            {tc.summary === 'Running...' && <Loader2 className="h-2.5 w-2.5 animate-spin" />}
                            {tc.name}
                          </span>
                        ))}
                      </div>
                    )}
                    {streamingText ? (
                      <div
                        dangerouslySetInnerHTML={{ __html: renderSafeMarkdown(streamingText) }}
                      />
                    ) : (
                      <div className="flex items-center gap-2 text-muted-foreground">
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        <span>Querying live ERP records...</span>
                      </div>
                    )}
                    {liveBlocks.length > 0 && <CopilotRichBlocks blocks={liveBlocks} />}
                  </div>
                </div>
              )}
              <div ref={scrollEndRef} />
            </div>

            {/* Composer */}
            <div className="shrink-0 border-t border-border bg-background p-3">
              <div className="flex items-end gap-2">
                <textarea
                  value={draft}
                  onChange={(e) => setDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
                      e.preventDefault();
                      void handleSend();
                    }
                  }}
                  placeholder="Ask about shipments, landed cost, RoDTEP, CEPA, Tally... (Enter to send)"
                  rows={2}
                  disabled={sending}
                  className="min-h-[44px] max-h-32 flex-1 resize-none rounded-md border border-input bg-card px-3 py-2 text-xs focus:outline-none focus:ring-2 focus:ring-primary/40"
                />
                {sending ? (
                  <Button
                    type="button"
                    variant="destructive"
                    size="sm"
                    className="h-10 gap-1.5 px-3 text-xs"
                    onClick={() => void handleStop()}
                  >
                    <Square className="h-3.5 w-3.5" />
                    Stop
                  </Button>
                ) : (
                  <Button
                    type="button"
                    size="sm"
                    className="h-10 gap-1.5 px-3 text-xs"
                    disabled={!draft.trim()}
                    onClick={() => void handleSend()}
                  >
                    <Send className="h-3.5 w-3.5" />
                    Send
                  </Button>
                )}
              </div>
              <p className="mt-1.5 text-[10px] text-muted-foreground">
                Shortcut: <kbd className="rounded border border-border bg-muted px-1 font-mono">Ctrl+Shift+K</kbd> · Strictly read-only ERP queries with deterministic Go math.
              </p>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
