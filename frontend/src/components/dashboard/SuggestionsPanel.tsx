import * as React from 'react';
import {
  ArrowRight,
  CheckCircle2,
  Lightbulb,
  ShieldAlert,
  Sparkles,
  TrendingUp,
  X,
} from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { cn } from '@/lib/utils';
import type { DashboardSuggestion, SuggestionPriority } from './dashboard-utils';

interface SuggestionsPanelProps {
  suggestions: DashboardSuggestion[];
  busyActionId: string | null;
  onExecuteAction: (suggestion: DashboardSuggestion) => void;
}

const PRIORITY_STYLE: Record<
  SuggestionPriority,
  {
    label: string;
    badge: 'destructive' | 'warning' | 'info' | 'secondary';
    accent: string;
    icon: React.ComponentType<{ className?: string; strokeWidth?: number }>;
  }
> = {
  urgent: {
    label: 'Action Required',
    badge: 'destructive',
    accent: 'border-l-destructive',
    icon: ShieldAlert,
  },
  recommended: {
    label: 'Recommended',
    badge: 'warning',
    accent: 'border-l-warning',
    icon: Lightbulb,
  },
  onboarding: {
    label: 'Setup',
    badge: 'info',
    accent: 'border-l-info',
    icon: Sparkles,
  },
  optimization: {
    label: 'Optimization',
    badge: 'secondary',
    accent: 'border-l-primary',
    icon: TrendingUp,
  },
};

export function SuggestionsPanel({
  suggestions,
  busyActionId,
  onExecuteAction,
}: SuggestionsPanelProps) {
  const [filter, setFilter] = React.useState<'all' | 'urgent' | 'optimization'>('all');
  const [dismissedIds, setDismissedIds] = React.useState<Record<string, boolean>>({});
  const [expanded, setExpanded] = React.useState(false);

  const activeSuggestions = React.useMemo(
    () => suggestions.filter((s) => !dismissedIds[s.id]),
    [suggestions, dismissedIds],
  );

  const visible = React.useMemo(() => {
    if (filter === 'urgent') {
      return activeSuggestions.filter((s) => s.priority === 'urgent' || s.priority === 'recommended');
    }
    if (filter === 'optimization') {
      return activeSuggestions.filter((s) => s.priority === 'optimization' || s.priority === 'onboarding');
    }
    return activeSuggestions;
  }, [activeSuggestions, filter]);

  const urgentCount = activeSuggestions.filter(
    (s) => s.priority === 'urgent' || s.priority === 'recommended',
  ).length;
  const dismissedCount = Object.keys(dismissedIds).length;

  const renderCta = (suggestion: DashboardSuggestion) => (
    <Button
      type="button"
      size="sm"
      variant={suggestion.priority === 'urgent' ? 'default' : 'outline'}
      className="h-7 gap-1 text-xs"
      disabled={busyActionId === suggestion.id}
      onClick={() => onExecuteAction(suggestion)}
    >
      {busyActionId === suggestion.id ? 'Running...' : suggestion.actionLabel}
      <ArrowRight className="h-3 w-3" strokeWidth={ICON_STROKE_WIDTH} />
    </Button>
  );

  return (
    <Card className="border-border bg-card shadow-sm">
      <CardHeader className="flex flex-col gap-3 pb-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <div className="flex items-center gap-2">
            <Lightbulb className="h-4 w-4 text-primary" strokeWidth={ICON_STROKE_WIDTH} />
            <CardTitle className="text-base">Smart Suggestions &amp; Next Actions</CardTitle>
            {activeSuggestions.length > 0 && (
              <Badge variant={urgentCount > 0 ? 'warning' : 'secondary'} className="text-[11px]">
                {activeSuggestions.length} insight{activeSuggestions.length === 1 ? '' : 's'}
              </Badge>
            )}
          </div>
          <CardDescription className="mt-0.5">
            Live guidance generated from shipment milestones, BOE gaps, RoDTEP credits, and backup health.
          </CardDescription>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {dismissedCount > 0 && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 text-xs text-muted-foreground hover:text-foreground"
              onClick={() => setDismissedIds({})}
            >
              Restore dismissed ({dismissedCount})
            </Button>
          )}
          <div className="flex items-center gap-1 rounded-lg border border-border bg-surface-elevated/60 p-1">
          {(
            [
              { id: 'all', label: `All (${activeSuggestions.length})` },
              { id: 'urgent', label: `Priority (${urgentCount})` },
              {
                id: 'optimization',
                label: `Optimize (${activeSuggestions.length - urgentCount})`,
              },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => setFilter(tab.id)}
              className={cn(
                'rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer',
                filter === tab.id
                  ? 'bg-card text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {tab.label}
            </button>
          ))}
          </div>
        </div>
      </CardHeader>

      <CardContent>
        {visible.length === 0 ? (
          <div className="flex flex-col items-center justify-center rounded-lg border border-dashed border-border bg-surface-elevated/30 py-7 text-center">
            <CheckCircle2 className="h-6 w-6 text-success" strokeWidth={ICON_STROKE_WIDTH} />
            <p className="mt-2 text-sm font-medium text-foreground">
              All prioritized actions are clear
            </p>
            <p className="mt-0.5 text-xs text-muted-foreground">
              No pending recommendations match the selected filter.
            </p>
            {Object.keys(dismissedIds).length > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="mt-2 h-7 text-xs"
                onClick={() => setDismissedIds({})}
              >
                Restore dismissed suggestions
              </Button>
            )}
          </div>
        ) : (
          <div className="space-y-3">
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
              {(expanded ? visible : visible.slice(0, 6)).map((item) => {
                const style = PRIORITY_STYLE[item.priority];
                const Icon = style.icon;
                return (
                  <div
                    key={item.id}
                    className={cn(
                      'group relative flex flex-col justify-between gap-3 rounded-lg border border-border border-l-4 bg-surface-elevated/40 p-3.5 transition-colors hover:bg-surface-elevated/80',
                      style.accent,
                    )}
                  >
                    <div className="space-y-1.5">
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <Badge variant={style.badge} className="text-[10px]">
                            <Icon className="h-3 w-3" strokeWidth={ICON_STROKE_WIDTH} />
                            {style.label}
                          </Badge>
                          <span className="text-[11px] font-medium text-muted-foreground">
                            {item.category}
                          </span>
                        </div>
                        <button
                          type="button"
                          onClick={() =>
                            setDismissedIds((prev) => ({ ...prev, [item.id]: true }))
                          }
                          title="Dismiss for this session"
                          aria-label={`Dismiss ${item.title}`}
                          className="rounded p-0.5 text-muted-foreground/70 opacity-70 transition-opacity hover:bg-muted hover:text-foreground group-hover:opacity-100 cursor-pointer"
                        >
                          <X className="h-3.5 w-3.5" />
                        </button>
                      </div>

                      <h4 className="text-sm font-semibold leading-snug text-foreground">
                        {item.title}
                      </h4>
                      <p className="text-xs leading-relaxed text-muted-foreground">
                        {item.description}
                      </p>
                    </div>

                    <div className="flex items-center justify-between gap-2 border-t border-border/60 pt-2.5">
                      {item.metricBadge ? (
                        <span className="rounded bg-muted px-2 py-0.5 font-mono text-[11px] font-medium text-foreground tabular-nums">
                          {item.metricBadge}
                        </span>
                      ) : (
                        <span />
                      )}
                      {renderCta(item)}
                    </div>
                  </div>
                );
              })}
            </div>
            {visible.length > 6 && (
              <div className="flex justify-center pt-1">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 text-xs text-muted-foreground hover:text-foreground"
                  onClick={() => setExpanded((prev) => !prev)}
                >
                  {expanded ? 'Show fewer' : `Show all ${visible.length} suggestions`}
                </Button>
              </div>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
