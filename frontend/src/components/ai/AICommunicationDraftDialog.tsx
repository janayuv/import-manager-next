import * as React from 'react';
import { Check, Copy, Loader2, Sparkles } from 'lucide-react';
import { toast } from 'sonner';
import { Button } from '@/components/ui/button';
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { aiService } from '@/services/ai-service';

export interface CommunicationDraftSeed {
  purpose: 'po_followup' | 'missing_docs' | 'cha_dwell' | 'custom';
  recipientName: string;
  referenceNo: string;
  contextSummary: string;
  defaultChannel?: 'email' | 'whatsapp';
}

interface AICommunicationDraftDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title?: string;
  seed: CommunicationDraftSeed | null;
}

export function AICommunicationDraftDialog({
  open,
  onOpenChange,
  title = 'AI Follow-Up Message Drafter',
  seed,
}: AICommunicationDraftDialogProps) {
  const [channel, setChannel] = React.useState<'email' | 'whatsapp'>('email');
  const [recipientName, setRecipientName] = React.useState('');
  const [referenceNo, setReferenceNo] = React.useState('');
  const [contextSummary, setContextSummary] = React.useState('');
  const [subject, setSubject] = React.useState('');
  const [body, setBody] = React.useState('');
  const [modelUsed, setModelUsed] = React.useState('');
  const [generating, setGenerating] = React.useState(false);
  const [copied, setCopied] = React.useState(false);

  React.useEffect(() => {
    if (open && seed) {
      setChannel(seed.defaultChannel ?? 'email');
      setRecipientName(seed.recipientName);
      setReferenceNo(seed.referenceNo);
      setContextSummary(seed.contextSummary);
      setSubject('');
      setBody('');
      setModelUsed('');
      setCopied(false);
    }
  }, [open, seed]);

  const handleGenerate = async () => {
    if (!contextSummary.trim()) {
      toast.error('Context summary is required to draft a message');
      return;
    }
    setGenerating(true);
    setCopied(false);
    try {
      const res = await aiService.draftCommunication({
        purpose: seed?.purpose ?? 'custom',
        recipientName: recipientName.trim(),
        referenceNo: referenceNo.trim(),
        contextSummary: contextSummary.trim(),
        channel,
      });
      setSubject(res.subject);
      setBody(res.body);
      setModelUsed(res.modelUsed);
      toast.success(`Draft generated (${res.modelUsed || 'OpenRouter'})`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to generate AI draft');
    } finally {
      setGenerating(false);
    }
  };

  const handleCopy = async () => {
    const textToCopy =
      channel === 'email' && subject.trim()
        ? `Subject: ${subject.trim()}\n\n${body.trim()}`
        : body.trim();
    if (!textToCopy) {
      toast.error('Generate or enter a message first');
      return;
    }
    try {
      await navigator.clipboard.writeText(textToCopy);
      setCopied(true);
      toast.success('Draft copied to clipboard');
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast.error('Clipboard copy unavailable; select and copy the text manually');
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Sparkles className="h-4 w-4 text-primary" />
            {title}
          </DialogTitle>
          <DialogDescription>
            Generate an editable Email or WhatsApp follow-up draft for your supplier or clearing agent. Review carefully before sending.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-3 text-xs">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="space-y-1">
              <Label htmlFor="draft-channel">Channel</Label>
              <Select
                value={channel}
                onValueChange={(v) => setChannel(v === 'whatsapp' ? 'whatsapp' : 'email')}
              >
                <SelectTrigger id="draft-channel" className="h-8 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="email">Email</SelectItem>
                  <SelectItem value="whatsapp">WhatsApp (Short)</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1">
              <Label htmlFor="draft-recipient">Recipient</Label>
              <Input
                id="draft-recipient"
                value={recipientName}
                onChange={(e) => setRecipientName(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="draft-reference">Reference No.</Label>
              <Input
                id="draft-reference"
                value={referenceNo}
                onChange={(e) => setReferenceNo(e.target.value)}
                className="h-8 text-xs font-mono"
              />
            </div>
          </div>

          <div className="space-y-1">
            <Label htmlFor="draft-context">Context / Key Points</Label>
            <Textarea
              id="draft-context"
              rows={3}
              value={contextSummary}
              onChange={(e) => setContextSummary(e.target.value)}
              className="text-xs"
            />
          </div>

          <div className="flex items-center justify-between gap-2">
            <Button
              type="button"
              size="sm"
              onClick={() => void handleGenerate()}
              disabled={generating || !contextSummary.trim()}
            >
              {generating ? (
                <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" />
              ) : (
                <Sparkles className="mr-1.5 h-3.5 w-3.5" />
              )}
              {generating ? 'Drafting...' : body ? 'Regenerate Draft' : 'Generate Draft'}
            </Button>
            {modelUsed && (
              <span className="font-mono text-[11px] text-muted-foreground">
                Model: {modelUsed}
              </span>
            )}
          </div>

          {channel === 'email' && (
            <div className="space-y-1">
              <Label htmlFor="draft-subject">Subject</Label>
              <Input
                id="draft-subject"
                value={subject}
                onChange={(e) => setSubject(e.target.value)}
                placeholder="Generated email subject..."
                className="h-8 text-xs"
              />
            </div>
          )}

          <div className="space-y-1">
            <Label htmlFor="draft-body">Message Body (Editable)</Label>
            <Textarea
              id="draft-body"
              rows={6}
              value={body}
              onChange={(e) => setBody(e.target.value)}
              placeholder="Click Generate Draft above to create an editable message..."
              className="text-xs leading-relaxed"
            />
          </div>
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Close
          </Button>
          <Button type="button" onClick={() => void handleCopy()} disabled={!body.trim()}>
            {copied ? <Check className="mr-1.5 h-3.5 w-3.5" /> : <Copy className="mr-1.5 h-3.5 w-3.5" />}
            {copied ? 'Copied' : 'Copy Draft'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
