import type * as React from 'react';
import {
  Activity,
  AlertTriangle,
  Award,
  BadgePercent,
  BarChart3,
  Bot,
  Box,
  Calculator,
  Compass,
  CreditCard,
  Database,
  FileCheck2,
  FileSpreadsheet,
  FileText,
  History,
  KeyRound,
  Landmark,
  LayoutDashboard,
  Link2,
  ListChecks,
  Mail,
  PackageSearch,
  Receipt,
  Scale,
  Send,
  Settings,
  Shield,
  ShieldAlert,
  Ship,
  ShoppingBag,
  SlidersHorizontal,
  Trash2,
  Truck,
  Users,
  Wand2,
  Wrench,
} from 'lucide-react';

export interface NavItem {
  to: string;
  label: string;
  icon: React.ComponentType<{ className?: string; strokeWidth?: number }>;
  permission?: string;
  badgeKey?: 'gmailPending' | 'insuranceOverdue';
}

export interface NavGroup {
  id: string;
  title: string;
  desktopOnly?: boolean;
  items: NavItem[];
}

export interface TopMenuEntry {
  id: string;
  label: string;
  groupIds: string[];
  desktopOnly?: boolean;
  align?: 'left' | 'right';
}

export const PINNED_NAV_ITEMS: NavItem[] = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard },
];

export const NAV_GROUPS: NavGroup[] = [
  {
    id: 'import-shipment',
    title: 'Import Shipment',
    items: [
      {
        to: '/gmail-agent',
        label: 'Email AI Inbox',
        icon: Mail,
        permission: 'data.read',
        badgeKey: 'gmailPending',
      },
      { to: '/shipments', label: 'Shipments', icon: Ship, badgeKey: 'insuranceOverdue' },
      { to: '/shipment-wizard', label: 'Shipment Wizard', icon: ListChecks, permission: 'data.read' },
      { to: '/transit-shipments', label: 'Transit Tracker', icon: Compass },
      { to: '/invoices', label: 'Invoices', icon: FileText },
      { to: '/invoice-wizard', label: 'Invoice Wizard', icon: Wand2 },
    ],
  },
  {
    id: 'procurement-payments',
    title: 'Procurement & Payments',
    items: [
      { to: '/purchase-orders', label: 'Purchase Orders', icon: ShoppingBag },
      { to: '/payments', label: 'Payments & Annexures', icon: CreditCard },
      { to: '/advance-reconciliation', label: 'Advance & Material Tracker', icon: Scale },
    ],
  },
  {
    id: 'customs',
    title: 'Customs',
    items: [
      { to: '/boe-entry', label: 'BOE Entry', icon: Calculator },
      { to: '/boe', label: 'BOE Registry', icon: FileSpreadsheet },
      { to: '/reconciled-boe', label: 'Reconciled BOEs', icon: FileCheck2 },
      { to: '/cbic-rates', label: 'CBIC Rates', icon: Landmark },
      { to: '/rodtep', label: 'RoDTEP Scrips', icon: Award },
      { to: '/cepa-savings', label: 'CEPA Savings Details', icon: BadgePercent, permission: 'data.read' },
    ],
  },
  {
    id: 'expenses-reports',
    title: 'Expenses & Reports',
    items: [
      { to: '/expenses', label: 'Expenses', icon: Receipt },
      { to: '/expense-reports', label: 'Expense Reports', icon: BarChart3 },
      { to: '/reports/landed-cost', label: 'Landed Cost Report', icon: PackageSearch },
      { to: '/part-analysis', label: 'Part Period Analysis', icon: History },
      { to: '/reports/monthly-imports', label: 'Monthly Import Report', icon: FileSpreadsheet, permission: 'data.read' },
      { to: '/reports/monthly-expenses', label: 'Monthly Expense Report', icon: BarChart3, permission: 'data.read' },
    ],
  },
  {
    id: 'master-data',
    title: 'Master Data',
    items: [
      { to: '/suppliers', label: 'Suppliers', icon: Users },
      { to: '/items', label: 'Item Master', icon: Box },
    ],
  },
  {
    id: 'tally-prime',
    title: 'Tally Prime',
    desktopOnly: true,
    items: [
      { to: '/tally-push', label: 'Tally Voucher Push', icon: Send, permission: 'data.read' },
      { to: '/tally-expenses', label: 'Expense Vouchers', icon: Receipt, permission: 'data.read' },
      { to: '/tally-mapping', label: 'Tally Name Mapping', icon: Link2, permission: 'data.read' },
    ],
  },
  {
    id: 'data-system',
    title: 'Data & System',
    items: [
      { to: '/database', label: 'Database & Backups', icon: Database, permission: 'backup.create' },
      { to: '/recycle-bin', label: 'Recycle Bin', icon: Trash2, permission: 'recycle_bin.view' },
      { to: '/settings', label: 'Settings', icon: Settings },
    ],
  },
  {
    id: 'automation-ops',
    title: 'Automation & Ops',
    items: [
      { to: '/admin/operations-center', label: 'Operations Center', icon: Truck, permission: 'automation.ops_center' },
      { to: '/admin/automation-center', label: 'Automation Center', icon: Bot, permission: 'automation.view' },
      { to: '/admin/automation-rules', label: 'Automation Rules', icon: SlidersHorizontal, permission: 'automation.view' },
    ],
  },
  {
    id: 'security-diagnostics',
    title: 'Security & Diagnostics',
    items: [
      { to: '/admin/security-center', label: 'Security Center', icon: Shield, permission: 'security.session_read' },
      { to: '/admin/roles-permissions', label: 'Roles & Permissions', icon: KeyRound, permission: 'role.read' },
      { to: '/admin/activity-log', label: 'Audit Trail', icon: History, permission: 'admin.activity_log' },
      { to: '/admin/user-activity', label: 'User Activity', icon: Activity, permission: 'admin.user_activity' },
      { to: '/admin/system-health', label: 'System Health', icon: ShieldAlert, permission: 'admin.system_health' },
      { to: '/admin/system-tools', label: 'System Tools', icon: Wrench, permission: 'admin.system_tools' },
      { to: '/admin/error-center', label: 'Error Center', icon: AlertTriangle, permission: 'admin.system_health' },
    ],
  },
];

export const TOP_MENU_ENTRIES: TopMenuEntry[] = [
  { id: 'import-shipment', label: 'Import Shipment', groupIds: ['import-shipment'], align: 'left' },
  { id: 'procurement', label: 'Procurement', groupIds: ['procurement-payments'], align: 'left' },
  { id: 'customs', label: 'Customs', groupIds: ['customs'], align: 'left' },
  { id: 'expenses-reports', label: 'Expenses & Reports', groupIds: ['expenses-reports'], align: 'left' },
  { id: 'master-data', label: 'Master Data', groupIds: ['master-data'], align: 'left' },
  { id: 'tally-prime', label: 'Tally Prime', groupIds: ['tally-prime'], desktopOnly: true, align: 'right' },
  {
    id: 'admin',
    label: 'Admin',
    groupIds: ['data-system', 'automation-ops', 'security-diagnostics'],
    align: 'right',
  },
];

export function isNavItemActive(pathname: string, to: string): boolean {
  if (to === '/') return pathname === '/';
  return pathname === to || pathname.startsWith(`${to}/`);
}
