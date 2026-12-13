import {
  AlertOctagon,
  CheckCircle2,
  Circle,
  Clock,
  SkipForward,
} from 'lucide-react';
import { Badge, type BadgeProps } from '@/components/ui/badge';
import { cn } from '@/lib/utils';
import {
  WIZARD_MILESTONES,
  type WizardMilestoneKey,
  type WizardMilestoneSummary,
} from '@/services/shipment-wizard-service';

export interface WizardMilestoneStepperProps {
  milestones?: WizardMilestoneSummary[];
  activeStepKey: string;
  onSelectStep: (stepKey: WizardMilestoneKey) => void;
  disabled?: boolean;
  className?: string;
}

const STATUS_META: Record<
  string,
  {
    label: string;
    badgeVariant: BadgeProps['variant'];
    badgeClass?: string;
    cardClass: string;
    iconClass: string;
  }
> = {
  COMPLETED: {
    label: 'Done',
    badgeVariant: 'success',
    cardClass:
      'border-emerald-300/70 bg-emerald-50/50 hover:border-emerald-500 dark:border-emerald-800/60 dark:bg-emerald-950/20',
    iconClass: 'bg-emerald-600 text-white',
  },
  IN_PROGRESS: {
    label: 'In Progress',
    badgeVariant: 'secondary',
    badgeClass:
      'border-sky-300 bg-sky-50 text-sky-800 dark:border-sky-800 dark:bg-sky-950/60 dark:text-sky-300',
    cardClass:
      'border-sky-300/70 bg-sky-50/40 hover:border-sky-500 dark:border-sky-800/60 dark:bg-sky-950/20',
    iconClass: 'bg-sky-600 text-white',
  },
  BLOCKED: {
    label: 'Blocked',
    badgeVariant: 'destructive',
    cardClass: 'border-destructive/60 bg-destructive/5 hover:border-destructive',
    iconClass: 'bg-destructive text-destructive-foreground',
  },
  OPTIONAL: {
    label: 'Optional',
    badgeVariant: 'secondary',
    cardClass: 'border-border bg-secondary/45 hover:border-primary/50',
    iconClass: 'bg-secondary text-secondary-foreground',
  },
  PENDING: {
    label: 'Pending',
    badgeVariant: 'outline',
    cardClass: 'border-border bg-card hover:border-primary/50 hover:bg-accent/40',
    iconClass: 'bg-muted text-muted-foreground',
  },
};

function renderStatusIcon(status: string) {
  switch (status) {
    case 'COMPLETED':
      return <CheckCircle2 className="h-3 w-3" />;
    case 'BLOCKED':
      return <AlertOctagon className="h-3 w-3" />;
    case 'IN_PROGRESS':
      return <Clock className="h-3 w-3" />;
    case 'OPTIONAL':
      return <SkipForward className="h-3 w-3" />;
    default:
      return <Circle className="h-3 w-3" />;
  }
}

export function WizardMilestoneStepper({
  milestones = [],
  activeStepKey,
  onSelectStep,
  disabled = false,
  className,
}: WizardMilestoneStepperProps) {
  const byKey = new Map<string, WizardMilestoneSummary>();
  for (const ms of milestones) {
    byKey.set(ms.milestoneKey.toLowerCase(), ms);
  }

  return (
    <nav
      aria-label="Clearance milestones"
      className={cn(
        '@container rounded-lg border border-border bg-card p-3 sm:p-4 shadow-2xs',
        className,
      )}
    >
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div>
          <span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
            Non-Sequential Clearance Stepper
          </span>
          <p className="text-xs text-muted-foreground">
            Jump to any milestone in any order — all progress auto-saves per shipment.
          </p>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 @lg:grid-cols-3 @3xl:grid-cols-4 @6xl:grid-cols-7">
        {WIZARD_MILESTONES.map((meta) => {
          const summary = byKey.get(meta.key);
          const status = (summary?.status || 'PENDING').toUpperCase();
          const style = STATUS_META[status] ?? STATUS_META.PENDING!;
          const isActive = activeStepKey.toLowerCase() === meta.key;

          return (
            <button
              key={meta.key}
              type="button"
              disabled={disabled}
              data-milestone-key={meta.key}
              data-status={status}
              aria-current={isActive ? 'step' : undefined}
              onClick={() => onSelectStep(meta.key)}
              className={cn(
                'group flex flex-col justify-between rounded-md border p-2.5 text-left transition-all cursor-pointer disabled:cursor-not-allowed disabled:opacity-60',
                style.cardClass,
                isActive && 'border-primary bg-primary/8 ring-2 ring-primary/30 shadow-xs',
              )}
            >
              <div className="flex flex-wrap items-center justify-between gap-1.5">
                <span
                  className={cn(
                    'inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold',
                    isActive ? 'bg-primary text-primary-foreground' : style.iconClass,
                  )}
                >
                  {status === 'COMPLETED' && !isActive ? (
                    <CheckCircle2 className="h-3.5 w-3.5" />
                  ) : (
                    meta.stepNumber
                  )}
                </span>
                <Badge
                  variant={style.badgeVariant}
                  className={cn('shrink-0 whitespace-nowrap gap-1 px-1.5 py-0 text-[10px]', style.badgeClass)}
                >
                  {renderStatusIcon(status)}
                  <span>{style.label}</span>
                </Badge>
              </div>

              <div className="mt-2">
                <div
                  className={cn(
                    'text-xs font-semibold leading-snug',
                    isActive ? 'text-primary' : 'text-foreground',
                  )}
                >
                  {meta.stepNumber}. {meta.title}
                </div>
                {summary && summary.totalCount > 0 && (
                  <div className="mt-0.5 text-[11px] text-muted-foreground tabular-nums">
                    {summary.completedCount}/{summary.totalCount} activities
                  </div>
                )}
              </div>
            </button>
          );
        })}
      </div>
    </nav>
  );
}
