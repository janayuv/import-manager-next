import * as React from 'react';
import type { NotificationPreferences } from '@/services/dashboard-settings-service';

export type ToastPosition = 'top-right' | 'bottom-right' | 'top-center' | 'bottom-center';

export type NotificationCategoryId =
  | 'shipments'
  | 'insurance'
  | 'tally'
  | 'gmail'
  | 'rodtep'
  | 'customs'
  | 'backup'
  | 'operations';

export interface NotificationCategoryMeta {
  id: NotificationCategoryId;
  label: string;
  description: string;
}

export const NOTIFICATION_CATEGORIES: NotificationCategoryMeta[] = [
  { id: 'shipments', label: 'Shipments & ETA', description: 'Overdue vessel/air ETAs and arrival tracking' },
  { id: 'insurance', label: 'Marine Insurance', description: 'Overdue Open Cover policy numbers' },
  { id: 'tally', label: 'Tally Prime', description: 'Failed, incident, or unverified voucher/expense/payment pushes' },
  { id: 'gmail', label: 'Email AI Inbox', description: 'Staged supplier email proposals awaiting review' },
  { id: 'rodtep', label: 'RoDTEP Scrips', description: 'Active scrips expiring within 30 days' },
  { id: 'customs', label: 'Customs & Expenses', description: 'Missing BOE calculations and unbilled deliveries' },
  { id: 'backup', label: 'Database Backups', description: 'Backup freshness, cloud sync, and schedule failures' },
  { id: 'operations', label: 'Workflow & Ops', description: 'SLA breaches and automation stability alerts' },
];

export const VALID_TOAST_POSITIONS: ReadonlyArray<{ value: ToastPosition; label: string }> = [
  { value: 'top-right', label: 'Top Right' },
  { value: 'bottom-right', label: 'Bottom Right' },
  { value: 'top-center', label: 'Top Center' },
  { value: 'bottom-center', label: 'Bottom Center' },
];

export const NOTIFICATION_PREVIEW_TOAST_ID = 'im-settings-preview-toast';
export const NOTIFICATION_PREVIEW_TOAST_CLASS = 'im-preview-toast';

const VALID_CATEGORY_SET = new Set<string>(NOTIFICATION_CATEGORIES.map((c) => c.id));
const VALID_POSITION_SET = new Set<string>(VALID_TOAST_POSITIONS.map((p) => p.value));

export const DEFAULT_NOTIFICATION_PREFERENCES: NotificationPreferences = {
  position: 'top-right',
  quietMode: false,
  soundEnabled: false,
  showProgressBar: true,
  compactMode: false,
  mutedCategories: [],
};

export function normalizeNotificationPreferences(
  raw?: Partial<NotificationPreferences> | null,
): NotificationPreferences {
  const pos = raw?.position && VALID_POSITION_SET.has(raw.position) ? raw.position : 'top-right';
  const seen = new Set<string>();
  const mutedCategories: string[] = [];
  if (Array.isArray(raw?.mutedCategories)) {
    for (const cat of raw.mutedCategories) {
      if (typeof cat === 'string' && VALID_CATEGORY_SET.has(cat) && !seen.has(cat)) {
        seen.add(cat);
        mutedCategories.push(cat);
      }
    }
  }
  return {
    position: pos,
    quietMode: Boolean(raw?.quietMode),
    soundEnabled: Boolean(raw?.soundEnabled),
    showProgressBar: raw?.showProgressBar === undefined ? true : Boolean(raw.showProgressBar),
    compactMode: Boolean(raw?.compactMode),
    mutedCategories,
  };
}

export type ActivityNotificationType = 'success' | 'error' | 'warning' | 'info' | 'default';

export interface ActivityNotification {
  id: string;
  toastId: string;
  type: ActivityNotificationType;
  title: string;
  description?: string;
  createdAt: string;
  route: string;
  routeLabel: string;
  read: boolean;
}

export function normalizeActivityToastType(rawType?: string): ActivityNotificationType {
  switch (rawType) {
    case 'success':
    case 'error':
    case 'warning':
    case 'info':
      return rawType;
    default:
      return 'default';
  }
}

export function extractToastText(node: unknown): string {
  if (node == null || typeof node === 'boolean') return '';
  if (typeof node === 'string') return node.trim();
  if (typeof node === 'number') return String(node);
  if (typeof node === 'function') {
    try {
      return extractToastText((node as () => unknown)());
    } catch {
      return '';
    }
  }
  if (Array.isArray(node)) {
    return node
      .map((part) => extractToastText(part))
      .filter(Boolean)
      .join(' ')
      .trim();
  }
  if (React.isValidElement(node)) {
    const props = node.props as { children?: unknown } | null;
    return extractToastText(props?.children);
  }
  return '';
}

export function formatRelativeNotificationTime(iso: string, nowMs: number = Date.now()): string {
  if (!iso) return 'Just now';
  const parsed = Date.parse(iso);
  if (!Number.isFinite(parsed)) {
    return iso;
  }
  const diffSec = Math.max(0, Math.floor((nowMs - parsed) / 1000));
  if (diffSec < 45) return 'Just now';
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDays = Math.floor(diffHr / 24);
  if (diffDays === 1) return 'Yesterday';
  if (diffDays < 7) return `${diffDays}d ago`;
  return new Date(parsed).toLocaleDateString('en-IN', { day: '2-digit', month: 'short' });
}

const ROUTE_LABELS: Array<[string, string]> = [
  ['/gmail-agent', 'Email AI Inbox'],
  ['/shipment-wizard', 'Shipment Wizard'],
  ['/transit-shipments', 'Transit Tracker'],
  ['/shipments', 'Shipments'],
  ['/invoice-wizard', 'Invoice Wizard'],
  ['/invoices', 'Invoices'],
  ['/purchase-orders', 'Purchase Orders'],
  ['/payments', 'Payments'],
  ['/advance-reconciliation', 'Advance Tracker'],
  ['/boe-entry', 'BOE Entry'],
  ['/reconciled-boe', 'Reconciled BOE'],
  ['/boe', 'BOE Registry'],
  ['/cbic-rates', 'CBIC Rates'],
  ['/rodtep', 'RoDTEP Scrips'],
  ['/cepa-savings', 'CEPA Savings'],
  ['/expense-reports', 'Expense Reports'],
  ['/expenses', 'Expenses'],
  ['/reports/landed-cost', 'Landed Cost'],
  ['/reports/monthly-imports', 'Monthly Imports'],
  ['/part-analysis', 'Part Analysis'],
  ['/suppliers', 'Suppliers'],
  ['/items', 'Item Master'],
  ['/tally-push', 'Tally Push'],
  ['/tally-expenses', 'Tally Expenses'],
  ['/tally-mapping', 'Tally Mapping'],
  ['/database', 'Database & Backups'],
  ['/recycle-bin', 'Recycle Bin'],
  ['/settings', 'Settings'],
  ['/admin/operations-center', 'Operations Center'],
  ['/admin/automation-center', 'Automation Center'],
  ['/admin/automation-rules', 'Automation Rules'],
  ['/admin/security-center', 'Security Center'],
  ['/admin/roles-permissions', 'Roles & Permissions'],
  ['/admin/activity-log', 'Audit Trail'],
  ['/admin/user-activity', 'User Activity'],
  ['/admin/system-health', 'System Health'],
  ['/admin/system-tools', 'System Tools'],
  ['/admin/error-center', 'Error Center'],
];

export function resolveRouteLabel(pathname: string): string {
  const clean = (pathname || '/').split('?')[0] || '/';
  if (clean === '/') return 'Dashboard';
  for (const [prefix, label] of ROUTE_LABELS) {
    if (clean === prefix || clean.startsWith(`${prefix}/`)) {
      return label;
    }
  }
  return 'Workspace';
}

export function getCategoryLabel(category: string): string {
  return NOTIFICATION_CATEGORIES.find((c) => c.id === category)?.label ?? 'System';
}
