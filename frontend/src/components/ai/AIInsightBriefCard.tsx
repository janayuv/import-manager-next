import { Sparkles, Target, X } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import type { AIInsightBriefResult } from '@/services/ai-service';

interface AIInsightBriefCardProps {
  brief: AIInsightBriefResult;
  fallbackTitle: string;
  onDismiss: () => void;
}

export function AIInsightBriefCard({
  brief,
  fallbackTitle,
  onDismiss,
}: AIInsightBriefCardProps) {
  return (
    <Card className="border-primary/30 bg-primary/5 shadow-xs print:hidden">
      <CardHeader className="pb-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <CardTitle className="flex items-center gap-2 text-sm font-semibold">
            <Sparkles className="h-4 w-4 text-primary" />
            {brief.title || fallbackTitle}
          </CardTitle>
          <div className="flex items-center gap-2">
            <Badge variant="outline" className="font-mono text-[10px]">
              {brief.cached ? 'Cached' : brief.modelUsed || 'OpenRouter'}
            </Badge>
            <button
              type="button"
              onClick={onDismiss}
              aria-label="Dismiss AI briefing"
              className="text-muted-foreground hover:text-foreground"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-2.5 text-xs">
        {brief.summary && <p className="leading-relaxed text-foreground">{brief.summary}</p>}
        {brief.bullets && brief.bullets.length > 0 && (
          <ul className="list-disc space-y-1 pl-4 text-muted-foreground">
            {brief.bullets.map((bullet, idx) => (
              <li key={idx} className="text-foreground/90">
                {bullet}
              </li>
            ))}
          </ul>
        )}
        {brief.focusAction && (
          <div className="flex items-start gap-1.5 rounded-md border border-primary/20 bg-background/80 px-2.5 py-2 text-xs">
            <Target className="mt-0.5 h-3.5 w-3.5 shrink-0 text-primary" />
            <span>
              <strong className="text-foreground">Recommended Focus:</strong> {brief.focusAction}
            </span>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
