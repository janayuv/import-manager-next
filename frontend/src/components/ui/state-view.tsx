import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { AlertTriangle, CheckCircle2, Inbox, Info, RefreshCw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { cn } from '@/lib/utils';

const statusBannerVariants = cva(
  'flex flex-wrap items-start justify-between gap-3 rounded-lg border px-4 py-3 text-sm transition-colors',
  {
    variants: {
      variant: {
        info: 'border-info-border bg-info-subtle text-foreground',
        success: 'border-success-border bg-success-subtle text-foreground',
        warning: 'border-warning-border bg-warning-subtle text-foreground',
        destructive: 'border-destructive-border bg-destructive-subtle text-foreground',
      },
    },
    defaultVariants: {
      variant: 'info',
    },
  },
);

const BANNER_ICON_COLOR = {
  info: 'text-info',
  success: 'text-success',
  warning: 'text-warning',
  destructive: 'text-destructive',
} as const;

const DEFAULT_BANNER_ICON = {
  info: Info,
  success: CheckCircle2,
  warning: AlertTriangle,
  destructive: AlertTriangle,
} as const;

export interface StatusBannerProps
  extends Omit<React.HTMLAttributes<HTMLDivElement>, 'title'>,
    VariantProps<typeof statusBannerVariants> {
  title?: React.ReactNode;
  description?: React.ReactNode;
  icon?: React.ComponentType<{ className?: string; strokeWidth?: number }>;
  action?: React.ReactNode;
}

export function StatusBanner({
  variant = 'info',
  title,
  description,
  icon,
  action,
  className,
  children,
  ...props
}: StatusBannerProps) {
  const resolvedVariant = variant ?? 'info';
  const Icon = icon ?? DEFAULT_BANNER_ICON[resolvedVariant];
  return (
    <div
      role={resolvedVariant === 'destructive' || resolvedVariant === 'warning' ? 'alert' : 'status'}
      className={cn(statusBannerVariants({ variant }), className)}
      {...props}
    >
      <div className="flex min-w-0 flex-1 items-start gap-3">
        <Icon
          strokeWidth={ICON_STROKE_WIDTH}
          className={cn('mt-0.5 h-4 w-4 shrink-0', BANNER_ICON_COLOR[resolvedVariant])}
        />
        <div className="min-w-0 space-y-0.5">
          {title && <div className="font-semibold leading-snug">{title}</div>}
          {description && <div className="text-xs text-muted-foreground leading-relaxed">{description}</div>}
          {children}
        </div>
      </div>
      {action && <div className="flex shrink-0 items-center gap-2">{action}</div>}
    </div>
  );
}

export interface EmptyStateProps {
  icon?: React.ComponentType<{ className?: string; strokeWidth?: number }>;
  title: React.ReactNode;
  description?: React.ReactNode;
  action?: React.ReactNode;
  className?: string;
}

export function EmptyState({
  icon: Icon = Inbox,
  title,
  description,
  action,
  className,
}: EmptyStateProps) {
  return (
    <div
      className={cn(
        'flex flex-col items-center justify-center rounded-lg border border-dashed border-border bg-card/50 px-6 py-10 text-center',
        className,
      )}
    >
      <div className="mb-3 flex h-11 w-11 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <Icon strokeWidth={ICON_STROKE_WIDTH} className="h-5 w-5" />
      </div>
      <h3 className="text-sm font-semibold text-foreground">{title}</h3>
      {description && (
        <p className="mt-1 max-w-md text-xs text-muted-foreground leading-relaxed">{description}</p>
      )}
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

export interface ErrorStateProps {
  title?: React.ReactNode;
  message: React.ReactNode;
  onRetry?: () => void;
  retryLabel?: string;
  className?: string;
}

export function ErrorState({
  title = 'Unable to load data',
  message,
  onRetry,
  retryLabel = 'Try Again',
  className,
}: ErrorStateProps) {
  return (
    <StatusBanner
      variant="destructive"
      title={title}
      description={message}
      className={className}
      action={
        onRetry ? (
          <Button type="button" variant="outline" size="sm" onClick={onRetry}>
            <RefreshCw strokeWidth={ICON_STROKE_WIDTH} className="h-3.5 w-3.5" />
            {retryLabel}
          </Button>
        ) : undefined
      }
    />
  );
}

export function LoadingState({
  label = 'Loading workspace data...',
  className,
}: {
  label?: string;
  className?: string;
}) {
  return (
    <div
      role="status"
      aria-live="polite"
      className={cn('flex min-h-[240px] w-full flex-col items-center justify-center gap-2.5 p-6', className)}
    >
      <div className="h-6 w-6 animate-spin rounded-full border-2 border-primary border-t-transparent" />
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
    </div>
  );
}
