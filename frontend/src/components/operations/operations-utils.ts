export type HealthBand = {
  label: string;
  variant: 'success' | 'info' | 'warning' | 'destructive';
  strokeClass: string;
  textClass: string;
};

export function getHealthBand(score: number): HealthBand {
  if (score >= 90) {
    return {
      label: 'Optimal',
      variant: 'success',
      strokeClass: 'stroke-success',
      textClass: 'text-success',
    };
  }
  if (score >= 75) {
    return {
      label: 'Healthy',
      variant: 'info',
      strokeClass: 'stroke-info',
      textClass: 'text-info',
    };
  }
  if (score >= 50) {
    return {
      label: 'Degraded',
      variant: 'warning',
      strokeClass: 'stroke-warning',
      textClass: 'text-warning',
    };
  }
  return {
    label: 'Critical',
    variant: 'destructive',
    strokeClass: 'stroke-destructive',
    textClass: 'text-destructive',
  };
}

export function formatExceptionLabel(exceptionType: string): string {
  switch (exceptionType) {
    case 'OVERDUE_ETA':
      return 'Overdue ETA';
    case 'MISSING_BOE':
      return 'Missing BOE (>7d)';
    case 'MISSING_EXPENSE':
      return 'Missing Expense';
    default:
      return exceptionType.replace(/_/g, ' ');
  }
}

export function priorityBadgeVariant(
  priority: string,
): 'destructive' | 'warning' | 'info' | 'secondary' {
  switch (priority.toUpperCase()) {
    case 'CRITICAL':
      return 'destructive';
    case 'HIGH':
      return 'warning';
    case 'MEDIUM':
      return 'info';
    default:
      return 'secondary';
  }
}

export function exceptionStatusBadgeVariant(
  status: string,
): 'destructive' | 'warning' | 'info' | 'success' | 'secondary' | 'outline' {
  switch (status.toUpperCase()) {
    case 'OPEN':
      return 'warning';
    case 'IN_PROGRESS':
      return 'info';
    case 'RESOLVED':
      return 'success';
    case 'IGNORED':
      return 'secondary';
    default:
      return 'outline';
  }
}

export function incidentSeverityBadgeVariant(
  severity: string,
): 'destructive' | 'warning' | 'info' | 'secondary' {
  switch (severity.toUpperCase()) {
    case 'FATAL':
    case 'CRITICAL':
      return 'destructive';
    case 'HIGH':
      return 'warning';
    case 'WARNING':
      return 'info';
    default:
      return 'secondary';
  }
}

export function incidentBorderAccentClass(severity: string): string {
  switch (severity.toUpperCase()) {
    case 'FATAL':
    case 'CRITICAL':
      return 'border-l-4 border-l-destructive';
    case 'HIGH':
      return 'border-l-4 border-l-warning';
    case 'WARNING':
      return 'border-l-4 border-l-info';
    default:
      return 'border-l-4 border-l-border';
  }
}

export function parseUtcDateTime(value?: string): Date | null {
  if (!value) return null;
  const trimmed = value.trim();
  if (!trimmed) return null;
  const iso = trimmed.includes('T') ? trimmed : `${trimmed.replace(' ', 'T')}Z`;
  const parsed = new Date(iso);
  return Number.isNaN(parsed.getTime()) ? null : parsed;
}

export function formatSlaCountdown(slaDeadline?: string, status?: string): {
  label: string;
  isOverdue: boolean;
} {
  if (status === 'RESOLVED' || status === 'IGNORED') {
    return { label: 'Closed', isOverdue: false };
  }
  const target = parseUtcDateTime(slaDeadline);
  if (!target) {
    return { label: slaDeadline || 'No deadline', isOverdue: false };
  }
  const diffMs = target.getTime() - Date.now();
  const absMins = Math.round(Math.abs(diffMs) / 60000);
  const hours = Math.floor(absMins / 60);
  const mins = absMins % 60;
  const duration = hours >= 24
    ? `${Math.floor(hours / 24)}d ${hours % 24}h`
    : hours > 0
      ? `${hours}h ${mins}m`
      : `${mins}m`;

  if (diffMs < 0) {
    return { label: `Overdue ${duration}`, isOverdue: true };
  }
  return { label: `${duration} left`, isOverdue: false };
}

export interface ForecastDetails {
  recentAlerts30m?: number;
  openIncidents?: number;
  horizonMinutes?: number;
}

export function parseForecastDetails(detailsJson?: string): ForecastDetails {
  if (!detailsJson) return {};
  try {
    const parsed = JSON.parse(detailsJson) as Record<string, unknown>;
    return {
      recentAlerts30m: typeof parsed.recentAlerts30m === 'number' ? parsed.recentAlerts30m : undefined,
      openIncidents: typeof parsed.openIncidents === 'number' ? parsed.openIncidents : undefined,
      horizonMinutes: typeof parsed.horizonMinutes === 'number' ? parsed.horizonMinutes : undefined,
    };
  } catch {
    return {};
  }
}
